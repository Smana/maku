// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientLessons(t *testing.T) {
	var lastMethod, lastPath, lastQuery, lastBody string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastMethod, lastPath, lastQuery, lastBody = r.Method, r.URL.Path, r.URL.RawQuery, string(raw)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/lessons":
			_, _ = w.Write([]byte(`{"enabled":true,"repository":"o/n","viewer":{"canTeach":true,"canStop":true,"canResume":true},"lessons":[{"id":"L-1","number":1,"version":1,"state":"active","text":"Run checks.","class":"docs","paths":["docs/**"],"taughtBy":"bob","source":"","recallCount":2,"lastRecalledAt":null,"notRelevantCount":0,"createdAt":"2026-12-01T08:00:00Z","updatedAt":"2026-12-01T08:00:00Z"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/lessons":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"lesson":{"id":"L-2","number":2,"version":1,"state":"active","text":"Test rule.","class":"","paths":[],"taughtBy":"bob","source":"","recallCount":0,"lastRecalledAt":null,"notRelevantCount":0,"createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-01T09:00:00Z"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/lessons/o/n/2/actions":
			if strings.Contains(lastBody, `"codify"`) {
				_, _ = w.Write([]byte(`{"lesson":{"id":"L-2","number":2,"version":1,"state":"active","text":"Test rule.","class":"docs","paths":[],"taughtBy":"bob","source":"","recallCount":12,"lastRecalledAt":null,"notRelevantCount":0,"readyToCodify":true,"codifyPR":42,"createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-01T09:00:00Z"},"pullRequest":{"number":42,"url":"https://github.com/o/n/pull/42","created":true}}`))
				return
			}
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"not_permitted","message":"You need write access to o/n to stop a lesson."}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/lessons/o/n/1":
			_, _ = w.Write([]byte(`{"lesson":{"id":"L-1","number":1,"version":2,"state":"active","text":"Updated rule.","class":"helm","paths":["charts/**"],"taughtBy":"bob","source":"","recallCount":2,"lastRecalledAt":null,"notRelevantCount":0,"createdAt":"2026-12-01T08:00:00Z","updatedAt":"2026-12-01T10:00:00Z"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := Client{
		URL:   srv.URL,
		HC:    srv.Client(),
		Token: func(context.Context) (string, error) { return "tok", nil },
	}

	got, err := c.ListLessons(t.Context(), "o/n", "active")
	if err != nil {
		t.Fatalf("ListLessons: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/api/lessons" || lastQuery != "repo=o%2Fn&state=active" {
		t.Fatalf("request = %s %s?%s", lastMethod, lastPath, lastQuery)
	}
	if !got.Enabled || len(got.Lessons) != 1 || got.Lessons[0].ID != "L-1" {
		t.Fatalf("got = %+v", got)
	}

	taught, err := c.TeachLesson(t.Context(), TeachLessonRequest{
		Repository: "o/n",
		Text:       "Test rule.",
		Class:      "docs",
		Paths:      []string{"docs/**"},
	})
	if err != nil {
		t.Fatalf("TeachLesson: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/lessons" || taught.Lesson.ID != "L-2" {
		t.Fatalf("teach = %s %s %+v", lastMethod, lastPath, taught)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(lastBody), &sent); err != nil || sent["repository"] != "o/n" {
		t.Fatalf("sent body = %s", lastBody)
	}

	_, err = c.ActOnLesson(t.Context(), "o/n", 2, "stop")
	var lerr *LessonError
	if !errors.As(err, &lerr) || lerr.Status != http.StatusForbidden || lerr.Message != "You need write access to o/n to stop a lesson." {
		t.Fatalf("ActOnLesson error = %v", err)
	}

	newText := "Updated rule."
	newClass := "helm"
	newPaths := []string{"charts/**"}
	edited, err := c.EditLesson(t.Context(), "o/n", 1, EditLessonRequest{
		Version: 1,
		Text:    &newText,
		Class:   &newClass,
		Paths:   &newPaths,
	})
	if err != nil {
		t.Fatalf("EditLesson: %v", err)
	}
	if lastMethod != http.MethodPatch || lastPath != "/api/lessons/o/n/1" || edited.Lesson.Version != 2 || edited.Lesson.Text != "Updated rule." {
		t.Fatalf("edited = %s %s %+v", lastMethod, lastPath, edited)
	}

	codified, err := c.CodifyLesson(t.Context(), "o/n", 2)
	if err != nil {
		t.Fatalf("CodifyLesson: %v", err)
	}
	if codified.PullRequest.Number != 42 || codified.PullRequest.URL != "https://github.com/o/n/pull/42" ||
		codified.Lesson.CodifyPR == nil || *codified.Lesson.CodifyPR != 42 {
		t.Fatalf("codified = %+v", codified)
	}
}
