// SPDX-License-Identifier: Apache-2.0

package app

import (
	"testing"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/humanapi"
)

// human.chat.providers.slack reaches the proof as written: the principal as its system id, the
// transport and the secret's path (never its value), and nothing at all when the provider is off.
func TestChatProofFromConfig(t *testing.T) {
	sc := &config.ChatSlackConfig{Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC",
		Transport: config.ChatTransportEvents, SigningSecretFile: "/etc/slack/signing-secret", AllowUnsignedDecisions: true}
	cfg := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Providers: config.ChatProviders{Slack: sc}}}}
	p := chatProof(cfg, nil, nil, nil)
	if p == nil || len(p.Providers) != 1 {
		t.Fatalf("chatProof = %+v, want one provider", p)
	}
	want := humanapi.ProviderConfig{Name: "slack", Principal: "system:slack-app", WorkspaceID: "T01ABC",
		Transport: config.ChatTransportEvents, SigningSecretFile: "/etc/slack/signing-secret", AllowUnsignedDecisions: true}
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
