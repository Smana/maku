// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBrokerAdviceMethods(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/rooms/aaaaaaaa/advice":
			if r.URL.Query().Get("user") == "U_DISABLED" {
				http.NotFound(w, r)
				return
			}
			if r.URL.Query().Get("user") != "U01DEV" {
				http.Error(w, "not permitted", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"ask":true,"why":"closed"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/rooms/aaaaaaaa/advice":
			var body struct {
				Answer string `json:"answer"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Answer != "off_course" {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"ask":false,"answer":"off_course","tip":{"repository":"acme/web","entry":"scope","pain":"off_course","line":"Next time, say what to leave alone."}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/advice/tips":
			var body AdviceTipAction
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Act != "kept" || body.Entry != "scope" {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/advice/digest":
			if r.URL.Query().Get("repository") != "acme/web" || r.URL.Query().Get("days") != "7" {
				http.Error(w, "bad query", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"repository":"acme/web","days":7,"answers":{"off_course":2},"tipsOffered":2,"tipsUsed":1,"tipsKept":1,"tipsDismissed":0,"fixesSent":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	b := Broker{URL: srv.URL, Tokens: staticTokens("tok-1"), HC: srv.Client()}

	// GET room advice
	adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U01DEV")
	if err != nil || !adv.Ask || adv.Why != "closed" {
		t.Fatalf("RoomAdvice: %+v, err=%v", adv, err)
	}
	if gotAuth != "Bearer tok-1" {
		t.Fatalf("auth = %q", gotAuth)
	}

	// 404 (disabled) and 403 (unlinked) return ask=false with nil error.
	if adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U_DISABLED"); err != nil || adv.Ask {
		t.Fatalf("disabled RoomAdvice: %+v, err=%v", adv, err)
	}
	if adv, err := b.RoomAdvice(t.Context(), "aaaaaaaa", "U_OTHER"); err != nil || adv.Ask {
		t.Fatalf("forbidden RoomAdvice: %+v, err=%v", adv, err)
	}

	// POST answer
	answered, err := b.AnswerRoomAdvice(t.Context(), "aaaaaaaa", "U01DEV", "off_course")
	if err != nil || answered.Tip == nil || answered.Tip.Entry != "scope" {
		t.Fatalf("AnswerRoomAdvice: %+v, err=%v", answered, err)
	}

	// POST tip action
	if err := b.ActOnAdviceTip(t.Context(), "U01DEV", AdviceTipAction{Repository: "acme/web", Entry: "scope", Act: "kept", Room: "aaaaaaaa"}); err != nil {
		t.Fatalf("ActOnAdviceTip: %v", err)
	}

	// GET digest
	dig, err := b.AdviceDigest(t.Context(), "acme/web", 7)
	if err != nil || dig.Repository != "acme/web" || dig.Days != 7 || dig.Answers["off_course"] != 2 || dig.TipsUsed != 1 {
		t.Fatalf("AdviceDigest: %+v, err=%v", dig, err)
	}
}
