// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestSendAdviceFix(t *testing.T) {
	var (
		got    AdviceFixRequest
		auth   string
		status = http.StatusOK
		reply  = `{"url":"https://github.com/o/r/issues/91","kind":"issue","number":91,"status":"opened"}`
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}
	in := AdviceFixRequest{
		Repository: "o/r",
		FixID:      "declared-checks",
		TaskCount:  3,
		RoomIDs:    []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"},
	}
	if _, err := f.SendAdviceFix(t.Context(), "", in); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	res, err := f.SendAdviceFix(t.Context(), "tok", in)
	if err != nil || res.Kind != "issue" || res.URL != "https://github.com/o/r/issues/91" || auth != "POST /v1/advice/fixes Bearer tok" {
		t.Fatalf("res=%+v err=%v auth=%q", res, err, auth)
	}
	if got.Repository != in.Repository || got.FixID != in.FixID || got.TaskCount != in.TaskCount || !slices.Equal(got.RoomIDs, in.RoomIDs) {
		t.Fatalf("body = %+v, want %+v", got, in)
	}

	status, reply = http.StatusServiceUnavailable, `{"error":"no_connection","message":"App cannot write."}`
	var refused *RuleRefusedError
	if _, err := f.SendAdviceFix(t.Context(), "tok", in); !errors.As(err, &refused) || refused.Status != http.StatusServiceUnavailable || refused.Reason != "no_connection" || refused.Message != "App cannot write." {
		t.Fatalf("err = %v", err)
	}
}

func TestAdviceFixState(t *testing.T) {
	var asked string
	status, answer := http.StatusOK, `{"state":"done","at":"2027-01-05T10:00:00Z"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	got, err := f.AdviceFixState(t.Context(), "tok", "o/r", "issue", 91)
	if err != nil || got.State != AdviceFixDone || !got.At.Equal(time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("state = %+v %v", got, err)
	}
	if asked != "GET /v1/advice/fixes/state?kind=issue&number=91&repository=o%2Fr Bearer tok" {
		t.Fatalf("asked %q", asked)
	}
	status, answer = http.StatusNotFound, `{"error":"not_found"}`
	var refused *RuleRefusedError
	if _, err := f.AdviceFixState(t.Context(), "tok", "o/r", "issue", 91); !errors.As(err, &refused) || refused.Status != http.StatusNotFound {
		t.Fatalf("err = %v", err)
	}
	if _, err := f.AdviceFixState(t.Context(), "", "o/r", "issue", 91); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
}
