// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/wire"
)

// maku#886: the factory reads who the broker's webhooks reach, so its preflight can say that a
// merged fix never starts RunLore's verification. The route is the factory's alone.
func TestWebhookSubscribersRoute(t *testing.T) {
	subs := []wire.WebhookSubscriber{{Name: "runlore", Events: []string{"room.merged"}, Repositories: []string{"Smana/maku"}}}
	for name, c := range map[string]struct {
		subs  []wire.WebhookSubscriber
		token string
		code  int
		want  string
	}{
		"the factory reads them":       {subs: subs, token: "sys:" + factory, code: http.StatusOK, want: `{"subscribers":[{"name":"runlore","events":["room.merged"],"repositories":["Smana/maku"]}]}`},
		"none configured is empty":     {token: "sys:" + factory, code: http.StatusOK, want: `{"subscribers":[]}`},
		"another system is refused":    {subs: subs, token: "sys:system:triage", code: http.StatusForbidden},
		"a run is refused":             {subs: subs, token: "run:" + runA, code: http.StatusUnauthorized},
		"a call with no token refused": {subs: subs, code: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newServer(t)
			s.OutputClient, s.WebhookSubscribers = factory, c.subs
			rec := call(t, s.Routes(), http.MethodGet, "/v1/webhooks", c.token, nil)
			if rec.Code != c.code || (c.want != "" && strings.TrimSpace(rec.Body.String()) != c.want) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if c.code != http.StatusOK && strings.Contains(rec.Body.String(), "runlore") {
				t.Fatalf("a refusal names a subscriber: %s", rec.Body)
			}
		})
	}
}
