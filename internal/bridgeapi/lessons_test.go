// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

type fakeLessonStore struct {
	mu      sync.Mutex
	taught  []store.LessonInput
	actions []store.LessonActorAction
	recalls []store.LessonRecall

	teachOut  store.Lesson
	teachErr  error
	actOut    store.Lesson
	actErr    error
	recallOut store.LessonRecallResult
	recallErr error
}

func (f *fakeLessonStore) TeachLesson(_ context.Context, in store.LessonInput) (store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.taught = append(f.taught, in)
	if f.teachErr != nil {
		return store.Lesson{}, f.teachErr
	}
	out := f.teachOut
	if out.Number == 0 {
		out.Number = len(f.taught)
		out.Version = 1
		out.Repository = strings.ToLower(in.Repository)
		out.State = lessons.Active
		out.Text = in.Text
		out.Class = in.Class
		out.Paths = in.Paths
		out.DataClass = in.DataClass
		out.Origin = in.Origin
		out.TaughtBy = in.Author
		out.SourceURL = in.SourceURL
	}
	return out, nil
}

func (f *fakeLessonStore) ActOnLesson(_ context.Context, repository string, number int, a store.LessonActorAction) (store.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, a)
	if f.actErr != nil {
		return store.Lesson{}, f.actErr
	}
	out := f.actOut
	if out.Number == 0 {
		out.Repository = strings.ToLower(repository)
		out.Number = number
		out.Version = 1
		out.State = lessons.Stopped
		out.Text = "Run task chart:check."
	}
	return out, nil
}

func (f *fakeLessonStore) RecallLessons(_ context.Context, req store.LessonRecall) (store.LessonRecallResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recalls = append(f.recalls, req)
	if f.recallErr != nil {
		return store.LessonRecallResult{}, f.recallErr
	}
	return f.recallOut, nil
}

func TestLessonRoutesRefuseOtherSystemCallers(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	s.Lessons = &fakeLessonStore{}
	h := s.Routes()

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/v1/lessons", map[string]any{"repository": "Smana/maku", "text": "Run checks", "author": "alice"}},
		{http.MethodPost, "/v1/lessons/Smana/maku/1/actions", map[string]any{"action": "stop", "actor": "alice"}},
		{http.MethodPost, "/v1/lessons/recall", map[string]any{"repository": "Smana/maku", "dataClass": "public", "roomID": room, "runID": runA}},
	} {
		t.Run(tc.path+"/no-token", func(t *testing.T) {
			rec := call(t, h, tc.method, tc.path, "", tc.body)
			if rec.Code != http.StatusUnauthorized || reason(t, rec) != wire.ReasonUnauthenticated {
				t.Fatalf("got %d %s, want 401 %s", rec.Code, reason(t, rec), wire.ReasonUnauthenticated)
			}
		})
		t.Run(tc.path+"/other-system", func(t *testing.T) {
			rec := call(t, h, tc.method, tc.path, "sys:system:runlore", tc.body)
			if rec.Code != http.StatusForbidden || reason(t, rec) != wire.ReasonNotPermitted {
				t.Fatalf("got %d %s, want 403 %s", rec.Code, reason(t, rec), wire.ReasonNotPermitted)
			}
		})
	}
}

func TestLessonRoutesAnswerDisabled(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	// s.Lessons is nil
	h := s.Routes()

	for _, tc := range []struct {
		path string
		body any
	}{
		{"/v1/lessons", map[string]any{"repository": "Smana/maku", "text": "Run checks", "author": "alice"}},
		{"/v1/lessons/Smana/maku/1/actions", map[string]any{"action": "stop", "actor": "alice"}},
		{"/v1/lessons/recall", map[string]any{"repository": "Smana/maku", "dataClass": "public", "roomID": room, "runID": runA}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := call(t, h, http.MethodPost, tc.path, "sys:"+factory, tc.body)
			if rec.Code != http.StatusNotFound || reason(t, rec) != wire.ReasonLearningDisabled {
				t.Fatalf("got %d %s, want 404 %s", rec.Code, reason(t, rec), wire.ReasonLearningDisabled)
			}
		})
	}
}

func TestTeachRouteCleansAndRefuses(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	// 600-byte text is refused by CleanText without calling the store.
	rec := call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       strings.Repeat("a", 600),
		"author":     "alice",
		"dataClass":  "public",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversize text = %d %s, want 422", rec.Code, rec.Body.String())
	}
	var ref struct {
		Error  string `json:"error"`
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ref); err != nil || ref.Error != wire.ReasonLessonRefused || ref.Code != string(lessons.TextTooLong) || !strings.Contains(ref.Detail, "600") {
		t.Fatalf("refusal = %+v (err=%v)", ref, err)
	}
	if len(st.taught) != 0 {
		t.Fatalf("store called on refused text: %d", len(st.taught))
	}

	// Secret is refused without quoting it.
	secret := "ghp_aB3dE6fG9hI2jK5lM8nO1pQ4rS7tU0vW3xY6"
	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "Use token " + secret,
		"author":     "alice",
	})
	if rec.Code != http.StatusUnprocessableEntity || reason(t, rec) != wire.ReasonLessonRefused || strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("secret refusal = %d %s", rec.Code, rec.Body.String())
	}

	// Valid teach succeeds with 201 and cleaned text.
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Metrics = m

	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "  Run\n task   chart:check  ",
		"class":      "docs",
		"paths":      []string{"charts/**"},
		"dataClass":  "public",
		"author":     "alice",
		"sourceURL":  "https://github.com/Smana/maku/pull/1#issuecomment-2",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid teach = %d %s, want 201", rec.Code, rec.Body.String())
	}
	var out struct {
		Lesson struct {
			ID      string   `json:"id"`
			Number  int      `json:"number"`
			Version int      `json:"version"`
			Text    string   `json:"text"`
			Class   string   `json:"class"`
			Paths   []string `json:"paths"`
			State   string   `json:"state"`
		} `json:"lesson"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Lesson.ID != "L-1" || out.Lesson.Number != 1 || out.Lesson.Text != "Run task chart:check" || out.Lesson.Class != "docs" || out.Lesson.State != "active" {
		t.Fatalf("lesson = %+v", out.Lesson)
	}

	// LimitReached from store maps to 422 lesson_refused.
	st.teachErr = &lessons.RefusedError{Code: lessons.LimitReached, Detail: "200 open lessons (limit 200)"}
	rec = call(t, h, http.MethodPost, "/v1/lessons", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"text":       "One too many",
		"author":     "alice",
	})
	if rec.Code != http.StatusUnprocessableEntity || reason(t, rec) != wire.ReasonLessonRefused {
		t.Fatalf("limit reached = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStopLessonRoute(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	rec := call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/3/actions", "sys:"+factory, map[string]any{
		"action": "stop",
		"actor":  "alice",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if len(st.actions) != 1 || st.actions[0].Action != lessons.Stop || st.actions[0].Actor != "alice" {
		t.Fatalf("actions = %+v", st.actions)
	}

	st.actErr = store.ErrNoLesson
	rec = call(t, h, http.MethodPost, "/v1/lessons/Smana/maku/99/actions", "sys:"+factory, map[string]any{
		"action": "stop",
		"actor":  "alice",
	})
	if rec.Code != http.StatusNotFound || reason(t, rec) != wire.ReasonNoLesson {
		t.Fatalf("missing = %d %s, want 404 %s", rec.Code, rec.Body.String(), wire.ReasonNoLesson)
	}
}

func TestRecallRouteBounds(t *testing.T) {
	s, _, _ := newServer(t)
	st := &fakeLessonStore{
		recallOut: store.LessonRecallResult{
			Outcome: "served",
			Omitted: 1,
			Lessons: []store.Lesson{{
				Repository: "smana/maku",
				Number:     12,
				Version:    2,
				State:      lessons.Active,
				Text:       "Run checks",
				Class:      "docs",
				Paths:      []string{"charts/**"},
				UpdatedAt:  time.Now(),
			}},
		},
	}
	s.OutputClient = factory
	s.Lessons = st
	h := s.Routes()

	// Unknown field -> 400
	rec := call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"roomID":     room,
		"runID":      runA,
		"extraField": true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Body over 16 KiB -> 413
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"class":      strings.Repeat("x", 17<<10),
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d %s, want 413", rec.Code, rec.Body.String())
	}

	// Valid recall -> 200 {outcome, lessons, omitted}
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"class":      "docs",
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recall = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var out struct {
		Outcome string `json:"outcome"`
		Omitted int    `json:"omitted"`
		Lessons []struct {
			ID      string   `json:"id"`
			Version int      `json:"version"`
			Text    string   `json:"text"`
			Class   string   `json:"class"`
			Paths   []string `json:"paths"`
		} `json:"lessons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "served" || out.Omitted != 1 || len(out.Lessons) != 1 || out.Lessons[0].ID != "L-12" || out.Lessons[0].Version != 2 {
		t.Fatalf("recall reply = %+v", out)
	}

	// Store failure -> 503
	st.recallErr = errors.New("db down")
	rec = call(t, h, http.MethodPost, "/v1/lessons/recall", "sys:"+factory, map[string]any{
		"repository": "Smana/maku",
		"dataClass":  "public",
		"roomID":     room,
		"runID":      runA,
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("store error = %d %s, want 503", rec.Code, rec.Body.String())
	}
}
