// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/factory/codify"
)

func TestCodifyLessonForwardsTokenAndDecodesResult(t *testing.T) {
	var seenMethod, seenPath, seenAuth string
	var seenBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.RequestURI()
		seenAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"number":91,"url":"https://github.com/Smana/maku/pull/91","created":true}`))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.CodifyLesson(t.Context(), "", "Smana/maku", "docs", "L-12", "Run checks."); !errors.Is(err, ErrForbidden) {
		t.Fatalf("empty token: got %v, want ErrForbidden", err)
	}

	got, err := f.CodifyLesson(t.Context(), "tok-123", "Smana/maku", "docs", "L-12", "Run checks.", codify.Meta{
		Source:      "https://github.com/Smana/maku/pull/5",
		RecallCount: 14,
	})
	if err != nil {
		t.Fatalf("CodifyLesson: %v", err)
	}
	if seenMethod != http.MethodPost || seenPath != "/v1/lessons/codify" || seenAuth != "Bearer tok-123" {
		t.Fatalf("request = %s %s %s", seenMethod, seenPath, seenAuth)
	}
	if got.Number != 91 || got.URL != "https://github.com/Smana/maku/pull/91" || !got.Created {
		t.Fatalf("got = %+v", got)
	}
	if seenBody["repository"] != "Smana/maku" || seenBody["class"] != "docs" ||
		seenBody["lessonID"] != "L-12" || seenBody["text"] != "Run checks." ||
		seenBody["source"] != "https://github.com/Smana/maku/pull/5" || seenBody["recallCount"] != float64(14) {
		t.Fatalf("body = %+v", seenBody)
	}
}

func TestCodifyLessonMapsRefusals(t *testing.T) {
	var status int
	var resp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}

	t.Run("too large preserves sentence and unwraps ErrRefused", func(t *testing.T) {
		status = http.StatusUnprocessableEntity
		resp = `{"error":"codify_too_large","message":"The docs steering note would be 2071 bytes, over its 2048-byte limit.","current":1990,"resulting":2071}`
		_, err := f.CodifyLesson(t.Context(), "tok", "Smana/maku", "docs", "L-12", "Run checks.")
		var cref ErrCodifyRefused
		if !errors.As(err, &cref) {
			t.Fatalf("err = %v, want ErrCodifyRefused", err)
		}
		if cref.Status != 422 || cref.Reason != "codify_too_large" || cref.Current != 1990 || cref.Resulting != 2071 ||
			cref.Message != "The docs steering note would be 2071 bytes, over its 2048-byte limit." {
			t.Fatalf("cref = %+v", cref)
		}
		var ref ErrRefused
		if !errors.As(err, &ref) || ref.Status != 422 || ref.Reason != "codify_too_large" {
			t.Fatalf("ref = %+v (err=%v)", ref, err)
		}
	})

	t.Run("unbounded error code is clipped to refused", func(t *testing.T) {
		status = http.StatusForbidden
		resp = `{"error":"Not A Valid Code!"}`
		_, err := f.CodifyLesson(t.Context(), "tok", "Smana/maku", "docs", "L-12", "Run checks.")
		var ref ErrRefused
		if !errors.As(err, &ref) || ref.Status != 403 || ref.Reason != "refused" {
			t.Fatalf("ref = %+v (err=%v)", ref, err)
		}
	})
}
