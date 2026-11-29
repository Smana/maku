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

// A native human.chat file serves no legacy /api/slack/* route (v5 §1.2, C3): an events install
// must not keep an unproofed decision path. The legacy blocks still serve theirs, with no proof
// envelope asked for (R3), and the chat routes are served beside them.
func TestServer_NativeChatConfigServesNoLegacySlackRoutes(t *testing.T) {
	legacy := []string{"/api/slack/decisions", "/api/slack/stops", "/api/slack/retries", "/api/slack/answers"}
	chat := []string{"/api/chat/decisions", "/api/chat/stops", "/api/chat/retries", "/api/chat/answers"}
	status := func(t *testing.T, cfg config.Config, path string) int {
		t.Helper()
		humans := &humanapi.Server{}
		slackAndChatRoutes(humans, cfg, nil, nil, "agent-system", nil, nil)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		humans.Routes().ServeHTTP(rec, req)
		return rec.Code
	}

	native := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Providers: config.ChatProviders{Slack: &config.ChatSlackConfig{
		Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC", Transport: config.ChatTransportEvents,
		SigningSecretFile: "/etc/slack/signing-secret"}}}}}
	for _, path := range legacy {
		if got := status(t, native, path); got != http.StatusNotFound {
			t.Errorf("native human.chat: %s = %d, want 404", path, got)
		}
	}
	for _, path := range chat {
		if got := status(t, native, path); got == http.StatusNotFound {
			t.Errorf("native human.chat: %s is not served", path)
		}
	}

	l := config.SlackDecideConfig{Principal: "slack-app", TeamID: "T01ABC"}
	old := config.Config{Human: config.HumanConfig{SlackDecide: &l,
		SlackStop: &config.SlackDecideConfig{Principal: "slack-app", TeamID: "T01ABC"}}}
	for _, path := range legacy[:2] {
		// No bearer: the legacy route answers 403 before it reads a body, as it does today.
		if got := status(t, old, path); got != http.StatusForbidden {
			t.Errorf("legacy block: %s = %d, want 403", path, got)
		}
	}
}

// A provider the legacy shim synthesized serves an /api/chat/* act route only where its legacy
// block is set (final review I2): upgrading a slackLink-only install grants no new authority.
func TestServer_SynthesizedChatServesOnlyItsLegacyRoutes(t *testing.T) {
	status := func(t *testing.T, cfg config.Config, path string) int {
		t.Helper()
		humans := &humanapi.Server{}
		slackAndChatRoutes(humans, cfg, nil, nil, "agent-system", nil, nil)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		humans.Routes().ServeHTTP(rec, req)
		return rec.Code
	}
	block := func() *config.SlackDecideConfig {
		return &config.SlackDecideConfig{Principal: "slack-app", TeamID: "T01ABC"}
	}
	linkOnly := config.Config{Human: config.HumanConfig{SlackLink: &config.SlackLinkConfig{Principal: "slack-app", TeamID: "T01ABC"}}}
	linkOnly.ApplyDefaults()
	if !linkOnly.ChatSynthesized() {
		t.Fatal("a slackLink-only file synthesizes the provider")
	}
	for _, path := range []string{"/api/chat/decisions", "/api/chat/stops", "/api/chat/retries", "/api/chat/answers"} {
		if got := status(t, linkOnly, path); got != http.StatusNotFound {
			t.Errorf("slackLink only: %s = %d, want 404", path, got)
		}
	}
	stopOnly := config.Config{Human: config.HumanConfig{SlackStop: block()}}
	stopOnly.ApplyDefaults()
	if got := status(t, stopOnly, "/api/chat/stops"); got == http.StatusNotFound {
		t.Error("slackStop: /api/chat/stops is not served")
	}
	for _, path := range []string{"/api/chat/decisions", "/api/chat/retries", "/api/chat/answers"} {
		if got := status(t, stopOnly, path); got != http.StatusNotFound {
			t.Errorf("slackStop only: %s = %d, want 404", path, got)
		}
	}
	all := config.Config{Human: config.HumanConfig{SlackDecide: block(), SlackStop: block(), SlackRetry: block(), SlackAnswer: block()}}
	all.ApplyDefaults()
	for _, path := range []string{"/api/chat/decisions", "/api/chat/stops", "/api/chat/retries", "/api/chat/answers"} {
		if got := status(t, all, path); got == http.StatusNotFound {
			t.Errorf("every legacy block: %s is not served", path)
		}
	}
}
