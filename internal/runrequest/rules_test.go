// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProposeRule(t *testing.T) {
	var got RuleRequest
	var auth string
	status, answer := http.StatusOK, `{"status":"proposed","file":"AGENTS.md","text":"Run it.","number":57}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	in := RuleRequest{Repository: "o/r", Text: "Run it.", RoomID: "3buqdlot", Seq: 12, Ref: 7}

	if _, err := f.ProposeRule(t.Context(), "", in); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	res, err := f.ProposeRule(t.Context(), "tok", in)
	if err != nil || res.Number != 57 || got != in || auth != "POST /v1/rules Bearer tok" {
		t.Fatalf("res %+v, err %v, body %+v, %s", res, err, got, auth)
	}

	status, answer = http.StatusUnprocessableEntity, `{"error":"text_has_secret","message":"No."}`
	var refused *RuleRefusedError
	if _, err := f.ProposeRule(t.Context(), "tok", in); !errors.As(err, &refused) || refused.Status != 422 || refused.Reason != "text_has_secret" || refused.Message != "No." {
		t.Fatalf("err = %v", err)
	}
}
