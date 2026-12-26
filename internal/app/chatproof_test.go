// SPDX-License-Identifier: Apache-2.0

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/humanapi"
)

// human.chat.providers.slack reaches the proof as written: the principal as its system id, the
// transport and the secret's path (never its value), and nothing at all when the provider is off.
func TestChatProofFromConfig(t *testing.T) {
	sc := &config.ChatSlackConfig{Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC",
		Transport: config.ChatTransportEvents, SigningSecretFile: "/etc/slack/signing-secret", AllowUnsignedDecisions: true,
		AllowPrivateRepos: true}
	cfg := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Providers: config.ChatProviders{Slack: sc}}}}
	p := chatProof(cfg, nil, nil, nil)
	if p == nil || len(p.Providers) != 1 {
		t.Fatalf("chatProof = %+v, want one provider", p)
	}
	want := humanapi.ProviderConfig{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC",
		Transport: config.ChatTransportEvents, SigningSecretFile: "/etc/slack/signing-secret", AllowUnsignedDecisions: true,
		AllowPrivateRepos: true}
	if p.Providers[0] != want {
		t.Fatalf("provider = %+v, want %+v", p.Providers[0], want)
	}
	if v, ok := p.Verifiers["slack"]; !ok || v.Provider() != "slack" {
		t.Fatalf("verifiers = %v, want slack's", p.Verifiers)
	}

	sc.Enabled = false
	if p := chatProof(cfg, nil, nil, nil); p != nil {
		t.Fatalf("a disabled provider = %+v, want nil", p)
	}
	if p := chatProof(config.Config{}, nil, nil, nil); p != nil {
		t.Fatalf("no provider = %+v, want nil", p)
	}
}

// human.chat's enabled provider serves the chat routes, and without one each is the mux's 404. The
// unproofed /api/slack/* routes they replaced are gone either way.
func TestServer_ChatRoutesFollowTheProvider(t *testing.T) {
	status := func(cfg config.Config, path string) int {
		humans := &humanapi.Server{}
		chatRoutes(humans, cfg, nil, nil, "agent-system", nil, nil)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		humans.Routes().ServeHTTP(rec, req)
		return rec.Code
	}
	on := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Providers: config.ChatProviders{Slack: &config.ChatSlackConfig{
		Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC", Transport: config.ChatTransportEvents,
		SigningSecretFile: "/etc/slack/signing-secret"}}}}}
	for _, act := range []string{"decisions", "stops", "retries", "answers"} {
		for name, c := range map[string]struct {
			cfg  config.Config
			path string
			want int
		}{
			"a provider":             {on, "/api/chat/" + act, http.StatusForbidden}, // no bearer
			"no provider":            {config.Config{}, "/api/chat/" + act, http.StatusNotFound},
			"the old route":          {on, "/api/slack/" + act, http.StatusNotFound},
			"the old route, no chat": {config.Config{}, "/api/slack/" + act, http.StatusNotFound},
		} {
			if got := status(c.cfg, c.path); got != c.want {
				t.Errorf("%s: %s = %d, want %d", name, c.path, got, c.want)
			}
		}
	}
}
