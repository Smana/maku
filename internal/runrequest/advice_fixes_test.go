// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestSendAdviceFix(t *testing.T) {
	var got AdviceFixRequest
	var auth string
	status, answer := http.StatusOK, `{"url":"https://github.com/o/r/issues/91","kind":"issue","number":91,"status":"opened"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}
	in := AdviceFixRequest{
		Repository:   "o/r",
		FixID:        "declared-checks",
		TaskCount:    3,
		RoomIDs:      []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"},
		ReplaceFirst: []string{"Old rule."},
	}
	if _, err := f.SendAdviceFix(t.Context(), "", in); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	res, err := f.SendAdviceFix(t.Context(), "tok", in)
	if err != nil || res.Kind != "issue" || res.URL != "https://github.com/o/r/issues/91" || auth != "POST /v1/advice/fixes Bearer tok" {
		t.Fatalf("res=%+v err=%v auth=%q", res, err, auth)
	}
	if got.Repository != in.Repository || got.FixID != in.FixID || got.TaskCount != in.TaskCount || !slices.Equal(got.RoomIDs, in.RoomIDs) || !slices.Equal(got.ReplaceFirst, in.ReplaceFirst) {
		t.Fatalf("body = %+v, want %+v", got, in)
	}

	status, answer = http.StatusServiceUnavailable, `{"error":"no_connection","message":"No write app."}`
	var refused *RuleRefusedError
	if _, err := f.SendAdviceFix(t.Context(), "tok", in); !errors.As(err, &refused) || refused.Status != 503 || refused.Reason != "no_connection" || refused.Message != "No write app." {
		t.Fatalf("err = %v", err)
	}
}
