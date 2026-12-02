// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/wire"
)

func newLessonTestClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	tok := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tok, []byte("sys-tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	c, err := New(srv.URL, tok, httpx.New(5*time.Second, roots), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTeachStopAndRecallLessons(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/lessons", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"lesson":{"id":"L-12","number":12,"version":1,"text":"Run task chart:check","class":"docs","paths":["charts/**"],"state":"active"}}`)
	})
	mux.HandleFunc("POST /v1/lessons/{owner}/{name}/{number}/actions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action string `json:"action"`
			Actor  string `json:"actor"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Action != "stop" || body.Actor != "alice" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"lesson":{"id":"L-12","number":12,"version":1,"text":"Run task chart:check","class":"docs","paths":["charts/**"],"state":"stopped"}}`)
	})
	mux.HandleFunc("POST /v1/lessons/recall", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"outcome":"served","lessons":[{"id":"L-12","version":1,"text":"Run task chart:check","class":"docs","paths":["charts/**"]}],"omitted":1}`)
	})

	c := newLessonTestClient(t, mux)
	ctx := t.Context()

	taught, err := c.Teach(ctx, TeachRequest{
		Repository: "Smana/maku",
		Text:       "Run task chart:check",
		Class:      "docs",
		Paths:      []string{"charts/**"},
		DataClass:  "public",
		Author:     "alice",
		SourceURL:  "https://github.com/Smana/maku/pull/1#issuecomment-1",
	})
	if err != nil {
		t.Fatalf("Teach: %v", err)
	}
	if taught.ID != "L-12" || taught.Number != 12 || taught.State != "active" {
		t.Fatalf("taught = %+v", taught)
	}

	stopped, err := c.StopLesson(ctx, "Smana/maku", 12, "alice")
	if err != nil {
		t.Fatalf("StopLesson: %v", err)
	}
	if stopped.ID != "L-12" || stopped.State != "stopped" {
		t.Fatalf("stopped = %+v", stopped)
	}

	rec, err := c.Recall(ctx, RecallRequest{
		Repository: "Smana/maku",
		DataClass:  "public",
		Class:      "docs",
		RoomID:     "3buqdlot",
		RunID:      "cf4ato2x",
	})
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	if rec.Outcome != "served" || rec.Omitted != 1 || len(rec.Lessons) != 1 || rec.Lessons[0].ID != "L-12" {
		t.Fatalf("recall = %+v", rec)
	}
}

func TestLessonErrorsAndSpanReasons(t *testing.T) {
	t.Run("404 learning_disabled", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(wire.Error{Reason: wire.ReasonLearningDisabled})
		}))
		_, err := c.Recall(t.Context(), RecallRequest{
			Repository: "Smana/maku",
			DataClass:  "public",
			RoomID:     "3buqdlot",
			RunID:      "cf4ato2x",
		})
		if !errors.Is(err, ErrLearningDisabled) {
			t.Fatalf("err = %v, want ErrLearningDisabled", err)
		}
	})

	t.Run("404 no_lesson", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(wire.Error{Reason: wire.ReasonNoLesson})
		}))
		_, err := c.StopLesson(t.Context(), "Smana/maku", 99, "alice")
		if !errors.Is(err, ErrNoLesson) {
			t.Fatalf("err = %v, want ErrNoLesson", err)
		}
	})

	t.Run("422 lesson_refused", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error":"lesson_refused","code":"text_too_long","detail":"600 bytes, at most 500"}`)
		}))
		_, err := c.Teach(t.Context(), TeachRequest{
			Repository: "Smana/maku",
			Text:       "long text",
			Author:     "alice",
		})
		var ref *LessonRefusedError
		if !errors.As(err, &ref) || ref.Code != "text_too_long" || ref.Detail != "600 bytes, at most 500" {
			t.Fatalf("err = %v, want *LessonRefusedError", err)
		}
	})

	t.Run("spanReason maps lesson reasons", func(t *testing.T) {
		for _, r := range []string{wire.ReasonLearningDisabled, wire.ReasonLessonRefused, wire.ReasonNoLesson} {
			if got := spanReason(r); got != r {
				t.Fatalf("spanReason(%q) = %q, want %q", r, got, r)
			}
		}
	})
}

func TestRecallTimesOutOnSlowServer(t *testing.T) {
	c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
			_, _ = io.WriteString(w, `{"outcome":"empty","lessons":[]}`)
		case <-r.Context().Done():
		}
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err := c.Recall(ctx, RecallRequest{
		Repository: "Smana/maku",
		DataClass:  "public",
		RoomID:     "3buqdlot",
		RunID:      "cf4ato2x",
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestHandoffStartDecodesWithoutLessons(t *testing.T) {
	c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"handoff":"h1","repository":"smana/maku","issue":514,"sub":"zsub1","labels":["factory/ready"],"withoutLessons":true,"startedAt":"2026-11-25T09:00:00Z"}`)
	}))
	h, found, err := c.HandoffStart(t.Context(), "Smana/maku", 514)
	if err != nil || !found || !h.WithoutLessons {
		t.Fatalf("HandoffStart = (%+v, %v, %v), want WithoutLessons=true", h, found, err)
	}
}

func TestCodifyingLessonsAndFinishCodify(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/lessons/codifying", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"lessons":[{"repository":"smana/maku","id":"L-12","number":12,"version":2,"text":"Run task chart:check","class":"docs","state":"active","codifyPR":91}]}`)
	})
	mux.HandleFunc("POST /v1/lessons/{owner}/{name}/{number}/codified", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Merged bool `json:"merged"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.Merged {
			_, _ = io.WriteString(w, `{"lesson":{"repository":"smana/maku","id":"L-12","number":12,"version":2,"text":"Run task chart:check","class":"docs","state":"codified","codifyPR":91}}`)
			return
		}
		_, _ = io.WriteString(w, `{"lesson":{"repository":"smana/maku","id":"L-12","number":12,"version":2,"text":"Run task chart:check","class":"docs","state":"active"}}`)
	})

	c := newLessonTestClient(t, mux)
	ctx := t.Context()

	ls, err := c.CodifyingLessons(ctx)
	if err != nil {
		t.Fatalf("CodifyingLessons: %v", err)
	}
	if len(ls) != 1 || ls[0].Repository != "smana/maku" || ls[0].Number != 12 || ls[0].CodifyPR == nil || *ls[0].CodifyPR != 91 {
		t.Fatalf("ls = %+v", ls)
	}

	codified, err := c.FinishCodify(ctx, "Smana/maku", 12, true)
	if err != nil {
		t.Fatalf("FinishCodify(true): %v", err)
	}
	if codified.State != "codified" {
		t.Fatalf("codified = %+v", codified)
	}

	reverted, err := c.FinishCodify(ctx, "Smana/maku", 12, false)
	if err != nil {
		t.Fatalf("FinishCodify(false): %v", err)
	}
	if reverted.State != "active" || reverted.CodifyPR != nil {
		t.Fatalf("reverted = %+v", reverted)
	}
}
