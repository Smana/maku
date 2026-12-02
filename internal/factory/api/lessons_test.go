// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/codify"
	"github.com/Smana/maku/internal/factory/config"
)

type fakeCodify struct {
	calls []struct {
		repo, class, lessonID, text string
		meta                        []codify.Meta
	}
	res codify.Result
	err error
}

func (f *fakeCodify) Open(_ context.Context, repository, class, lessonID, text string, meta ...codify.Meta) (codify.Result, error) {
	f.calls = append(f.calls, struct {
		repo, class, lessonID, text string
		meta                        []codify.Meta
	}{repo: repository, class: class, lessonID: lessonID, text: text, meta: meta})
	if f.err != nil {
		return codify.Result{}, f.err
	}
	if f.res.Number == 0 {
		return codify.Result{Number: 91, URL: "https://github.com/Smana/public-contracts/pull/91", Created: true}, nil
	}
	return f.res, nil
}

func codifyServer(promotionOn bool, svc CodifyService) (*Server, *fakeCodify) {
	s, _ := evidenceServer(promotionOn)
	if auth, ok := s.Auth.(byToken); ok {
		auth["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
	}
	s.Codify = svc
	fc, _ := svc.(*fakeCodify)
	return s, fc
}

func postCodify(h http.Handler, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/lessons/codify", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestCodifyNeedsWrite(t *testing.T) {
	validBody := `{"repository":"` + coordPrimary + `","class":"docs","lessonID":"L-12","text":"Run task docs.","source":"https://github.com/Smana/public-contracts/pull/5","recallCount":12}`

	s, fc := codifyServer(false, &fakeCodify{})
	h := s.Handler()

	// Reader with read access but no write access -> 403 not_a_maintainer.
	if w := postCodify(h, "onlyreader", validBody); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not_a_maintainer") {
		t.Fatalf("onlyreader: %d %s", w.Code, w.Body.String())
	}
	// User with no read access -> 404 not_found.
	if w := postCodify(h, "reader", validBody); w.Code != http.StatusNotFound {
		t.Fatalf("reader: %d %s", w.Code, w.Body.String())
	}
	if len(fc.calls) != 0 {
		t.Fatalf("codify called for unauthorized user: %+v", fc.calls)
	}

	// Maintainer with write access -> 200 even when policyManagement.promotion is off.
	w := postCodify(h, "human", validBody)
	if w.Code != http.StatusOK {
		t.Fatalf("human: %d %s", w.Code, w.Body.String())
	}
	var res codify.Result
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Number != 91 || !res.Created || res.URL == "" {
		t.Fatalf("res = %+v", res)
	}
	if len(fc.calls) != 1 || len(fc.calls[0].meta) != 1 || fc.calls[0].meta[0].RecallCount != 12 {
		t.Fatalf("calls = %+v", fc.calls)
	}
}

func TestCodifyRefusesSystemCaller(t *testing.T) {
	body := `{"repository":"` + coordPrimary + `","class":"docs","lessonID":"L-12","text":"Run checks."}`
	s, fc := codifyServer(true, &fakeCodify{})
	// Even if system:broker were listed in SystemRepositories, policyReader must refuse it.
	s.Cfg.(*config.Config).API.SystemRepositories = map[string][]string{"system:broker": {coordPrimary}}
	h := s.Handler()

	if w := postCodify(h, "", body); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated: %d %s", w.Code, w.Body.String())
	}
	for _, tok := range []string{"system", "slack", "internal"} {
		if w := postCodify(h, tok, body); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "human_only") {
			t.Fatalf("%s: %d %s", tok, w.Code, w.Body.String())
		}
	}
	if len(fc.calls) != 0 {
		t.Fatalf("codify called for non-human/sponsored/internal caller: %+v", fc.calls)
	}
}

func TestCodifyRefusesOverLimit(t *testing.T) {
	fc := &fakeCodify{err: codify.ErrTooLarge{Current: 1990, Resulting: 2071}}
	s, _ := codifyServer(false, fc)
	w := postCodify(s.Handler(), "human", `{"repository":"`+coordPrimary+`","class":"docs","lessonID":"L-12","text":"Run checks."}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("code = %d %s, want 422", w.Code, w.Body.String())
	}
	want := "The docs steering note would be 2071 bytes, over its 2048-byte limit."
	if !strings.Contains(w.Body.String(), want) {
		t.Fatalf("body = %s, want sentence %q", w.Body.String(), want)
	}
}

func TestCodifyRefusalsAndDisabledGate(t *testing.T) {
	t.Run("disabled when s.Codify is nil", func(t *testing.T) {
		s, _ := codifyServer(true, nil)
		w := postCodify(s.Handler(), "human", `{"repository":"`+coordPrimary+`","class":"docs","lessonID":"L-12","text":"Run checks."}`)
		if w.Code != http.StatusNotFound {
			t.Fatalf("code = %d %s, want 404", w.Code, w.Body.String())
		}
	})

	for _, tc := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"no class", codify.ErrNoClass, http.StatusUnprocessableEntity, "codify_no_class"},
		{"invalid note", codify.ErrInvalidNote, http.StatusUnprocessableEntity, "codify_invalid_note"},
		{"no connection", codify.ErrNoConnection, http.StatusServiceUnavailable, "codify_no_connection"},
		{"unexpected", errors.New("boom"), http.StatusServiceUnavailable, "codify_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := codifyServer(false, &fakeCodify{err: tc.err})
			w := postCodify(s.Handler(), "human", `{"repository":"`+coordPrimary+`","class":"docs","lessonID":"L-12","text":"Run checks."}`)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d %q", w.Code, w.Body.String(), tc.code, tc.want)
			}
		})
	}

	t.Run("bad inputs", func(t *testing.T) {
		s, _ := codifyServer(false, &fakeCodify{})
		h := s.Handler()
		for _, body := range []string{
			`{"repository":"` + coordPrimary + `","extra":1}`,
			`{"repository":"","class":"docs","lessonID":"L-12","text":"Run checks."}`,
			`{"repository":"` + coordPrimary + `","class":"docs","lessonID":"bad","text":"Run checks."}`,
			`{"repository":"` + coordPrimary + `","class":"docs","lessonID":"L-12","text":"   "}`,
		} {
			if w := postCodify(h, "human", body); w.Code != http.StatusBadRequest {
				t.Fatalf("body=%s -> %d %s, want 400", body, w.Code, w.Body.String())
			}
		}
	})
}
