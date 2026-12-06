// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestLessonAndMarkCodifying(t *testing.T) {
	var marked int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/lessons/{owner}/{name}/{number}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("owner") != "Smana" || r.PathValue("name") != "maku" || r.PathValue("number") != "3" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"lesson":{"id":"L-3","number":3,"version":2,"text":"Run task chart:check","state":"active","codifyPR":7,"dataClass":"internal"}}`)
	})
	mux.HandleFunc("POST /v1/lessons/{owner}/{name}/{number}/codifying", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			PR int `json:"pr"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		marked = in.PR
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c := newLessonTestClient(t, mux)

	l, err := c.Lesson(t.Context(), "Smana/maku", 3)
	if err != nil || l.Number != 3 || l.State != "active" || l.DataClass != "internal" || l.CodifyPR == nil || *l.CodifyPR != 7 {
		t.Fatalf("Lesson = %+v, %v", l, err)
	}
	if err := c.MarkCodifying(t.Context(), "Smana/maku", 3, 42); err != nil || marked != 42 {
		t.Fatalf("MarkCodifying: %v, marked %d", err, marked)
	}
	if _, err := c.Lesson(t.Context(), "not a repo", 3); err == nil {
		t.Fatal("a malformed repository is refused before the call")
	}
	if err := c.MarkCodifying(t.Context(), "Smana/maku", 3, 0); err == nil {
		t.Fatal("pr 0 is refused before the call")
	}
}

// The skill request's two lesson calls map the broker's refusals as every lesson call does: 422
// lesson_refused is a *LessonRefusedError carrying its code (a stopped lesson, another codify pull
// request), 404 no_lesson is ErrNoLesson.
func TestLessonAndMarkCodifyingMapTheBrokersRefusals(t *testing.T) {
	refuse := func(status int, body string) *Client {
		return newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}))
	}
	refused := refuse(http.StatusUnprocessableEntity, `{"error":"lesson_refused","code":"bad_transition","detail":"already being codified by #7"}`)
	var ref *LessonRefusedError
	if err := refused.MarkCodifying(t.Context(), "Smana/maku", 3, 42); !errors.As(err, &ref) || ref.Code != "bad_transition" ||
		ref.Detail != "already being codified by #7" {
		t.Fatalf("MarkCodifying 422: %v, want *LessonRefusedError", err)
	}
	missing := refuse(http.StatusNotFound, `{"error":"no_lesson"}`)
	if err := missing.MarkCodifying(t.Context(), "Smana/maku", 3, 42); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("MarkCodifying 404: %v, want ErrNoLesson", err)
	}
	if _, err := missing.Lesson(t.Context(), "Smana/maku", 3); !errors.Is(err, ErrNoLesson) {
		t.Fatalf("Lesson 404: %v, want ErrNoLesson", err)
	}
}
