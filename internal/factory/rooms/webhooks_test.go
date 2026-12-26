// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestWebhookSubscribers(t *testing.T) {
	serve := func(status int, body string) *http.ServeMux {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/webhooks", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		})
		return mux
	}
	got, err := newLessonTestClient(t, serve(200, `{"subscribers":[{"name":"runlore","events":["room.merged"],"repositories":["Smana/maku"]}]}`)).WebhookSubscribers(t.Context())
	if err != nil || len(got) != 1 || got[0].Name != "runlore" || got[0].Events[0] != "room.merged" || got[0].Repositories[0] != "Smana/maku" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := newLessonTestClient(t, serve(200, `{"subscribers":[]}`)).WebhookSubscribers(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("none configured: %+v %v", got, err)
	}
	if _, err := newLessonTestClient(t, serve(200, `{}`)).WebhookSubscribers(t.Context()); err == nil {
		t.Fatal("an answer with no list read as no subscriber")
	}
	if _, err := newLessonTestClient(t, http.NewServeMux()).WebhookSubscribers(t.Context()); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("an older broker: %v", err)
	}
}
