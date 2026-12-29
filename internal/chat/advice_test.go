// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestTheMessageOfTheDay(t *testing.T) {
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.URL.Query().Get("user")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/rooms/aaaaaaaa/advice/dm":
			switch user {
			case "U01DEV":
				_, _ = w.Write([]byte(`{"ask":true,"why":"closed"}`))
			case "U02HAD":
				_, _ = w.Write([]byte(`{"ask":false}`))
			case "U03DOWN":
				http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
			case "U04OFF":
				http.NotFound(w, r)
			default:
				http.Error(w, "not permitted", http.StatusForbidden)
			}
		case "PUT /api/advice/switches":
			body, _ := io.ReadAll(r.Body)
			puts = append(puts, user+" "+string(body))
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	b := Broker{URL: srv.URL, Tokens: staticTokens("tok-1"), HC: srv.Client()}
	for _, c := range []struct {
		name, user string
		want       RoomAdvice
		fails      bool
	}{
		{"it is theirs", "U01DEV", RoomAdvice{Ask: true, Why: "closed"}, false},
		{"they had one", "U02HAD", RoomAdvice{}, false},
		{"recommendations are off", "U04OFF", RoomAdvice{}, false},
		{"the user is not linked", "U05NEW", RoomAdvice{}, false},
		{"the broker is down", "U03DOWN", RoomAdvice{}, true},
	} {
		if got, err := b.ClaimAdviceDM(t.Context(), "aaaaaaaa", c.user); got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
	if err := b.StopAdvice(t.Context(), "U01DEV"); err != nil || !slices.Equal(puts, []string{`U01DEV {"ask":false}`}) {
		t.Errorf("Stop asking: %v, sent %q", err, puts)
	}
}

func TestBrokerAdviceMethods(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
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

	// POST answer
	answered, err := b.AnswerRoomAdvice(t.Context(), "aaaaaaaa", "U01DEV", "off_course")
	if err != nil || answered.Tip == nil || answered.Tip.Entry != "scope" {
		t.Fatalf("AnswerRoomAdvice: %+v, err=%v", answered, err)
	}
	if gotAuth != "Bearer tok-1" {
		t.Fatalf("auth = %q", gotAuth)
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
