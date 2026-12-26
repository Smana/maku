// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
)

// chatBase is what human.chat needs under it: the GitHub check and the adapter as a sponsored
// principal of an enabled /mcp.
const chatBase = access + "  roomctlClientIDFile: /etc/room-broker/oidc/roomctl\n  mcp:\n    enabled: true\n" +
	"    sponsored: [{name: slack-intake, clientIDFile: /etc/slack/client-id}]\n"

const chatFactory = "factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"

// chatSlack is a minimal provider block; extra lines are indented under providers.slack.
func chatSlack(extra string) string {
	return chatBase + "  chat:\n    providers:\n      slack:\n        enabled: true\n        principal: slack-intake\n        workspaceID: T01ABC\n" + extra
}

func TestConfig_HumanChat_DefaultsSafe(t *testing.T) {
	c, err := Load(write(t, valid+chatSlack("")+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Human.Chat.Providers.Slack
	if s == nil || s.Transport != ChatTransportSocket || s.AllowPrivateRepos || s.AllowUnsignedDecisions {
		t.Fatalf("safe defaults: %+v", s)
	}
	if got := c.EffectiveUnsafe(); len(got) != 0 {
		t.Fatalf("socket without allowUnsignedDecisions raises nothing: %v", got)
	}
	if _, ok := c.ChatIntents(); ok {
		t.Fatal("intents are off without a url")
	}
	body := chatSlack("") + "    intents:\n      url: http://maku-gateway.maku.svc.cluster.local:8080/clients/classifier/v1\n      apiKeyFile: /var/run/secrets/classifier/token\n"
	c, err = Load(write(t, valid+body+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	in, ok := c.ChatIntents()
	if !ok || in.Mode != ChatIntentsOn || in.MinConfidence != DefaultMinConfidence || in.DailyCalls != DefaultIntentDailyCalls {
		t.Fatalf("intents default to on with the legacy bounds: %+v %v", in, ok)
	}
}

func TestConfig_HumanChat_TransportValidation(t *testing.T) {
	for name, tc := range map[string]struct{ extra, want string }{
		"events needs a signing secret":   {"        transport: events\n", "human.chat.providers.slack.signingSecretFile"},
		"socket refuses a signing secret": {"        transport: socket\n        signingSecretFile: /etc/slack/signing\n", "human.chat.providers.slack.signingSecretFile"},
		"unknown transport":               {"        transport: carrier-pigeon\n", "human.chat.providers.slack.transport"},
		"bad workspace":                   {"        workspaceID: x\n", "workspaceID"},
		"undeclared principal":            {"        principal: other\n", "human.chat.providers.slack.principal"},
		"bad link repository":             {"        linkRepository: nope\n", "human.chat.providers.slack.linkRepository"},
	} {
		t.Run(name, func(t *testing.T) {
			body := chatSlack("")
			// A later duplicate key would be a decode error, so override in place.
			switch name {
			case "bad workspace":
				body = strings.Replace(body, "T01ABC", "x", 1)
			case "undeclared principal":
				body = strings.Replace(body, "principal: slack-intake", "principal: other", 1)
			default:
				body = chatSlack(tc.extra)
			}
			_, err := Load(write(t, valid+body+chatFactory))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	ok, err := Load(write(t, valid+chatSlack("        transport: events\n        signingSecretFile: /etc/slack/signing\n        allowUnsignedDecisions: true\n")+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	if got := ok.EffectiveUnsafe(); slices.Contains(got, UnsafeChatUnsignedDeputy) {
		t.Fatalf("events is signed: no banner, got %v", got)
	}
	sock, err := Load(write(t, valid+chatSlack("        allowUnsignedDecisions: true\n")+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	if got := sock.EffectiveUnsafe(); !slices.Equal(got, []string{UnsafeChatUnsignedDeputy}) {
		t.Fatalf("socket + allowUnsignedDecisions raises the banner, got %v", got)
	}
	// The chart's codes stay first, and the derived code is never listed twice.
	sock.Install.Unsafe = []string{UnsafeDBBackupsOff}
	if got := sock.EffectiveUnsafe(); !slices.Equal(got, []string{UnsafeDBBackupsOff, UnsafeChatUnsignedDeputy}) {
		t.Fatalf("merged: %v", got)
	}
	// The chart may not list the derived code itself.
	if _, err := Load(write(t, valid+"install:\n  unsafe: [chat_unsigned_deputy]\n")); err == nil || !strings.Contains(err.Error(), "install.unsafe") {
		t.Fatalf("the code is the broker's to derive: %v", err)
	}
}

// The six human.slack* blocks human.chat replaced are gone: each is an unknown key, so a file that
// still has one stops the broker at startup, with or without human.chat beside it.
func TestConfig_LegacySlackBlocksAreRefused(t *testing.T) {
	for _, key := range []string{"slackLink", "slackDecide", "slackStop", "slackRetry", "slackAnswer", "slackIntents"} {
		block := "  " + key + ":\n    principal: slack-intake\n    teamID: T01ABC\n"
		for name, body := range map[string]string{"alone": chatBase + block, "beside human.chat": chatSlack("") + block} {
			t.Run(key+" "+name, func(t *testing.T) {
				_, err := Load(write(t, valid+body+chatFactory))
				if err == nil || !strings.Contains(err.Error(), "unknown field") || !strings.Contains(err.Error(), key) {
					t.Fatalf("got %v, want an unknown field %s", err, key)
				}
			})
		}
	}
	// No block, no provider made up and no warning.
	c, err := Load(write(t, valid))
	if err != nil || c.Human.Chat.Providers.Slack != nil || len(c.Warnings) != 0 {
		t.Fatalf("%+v %v %v", c.Human.Chat, c.Warnings, err)
	}
}

func TestConfig_HumanChat_IntentsInternalURL(t *testing.T) {
	base := chatSlack("") + "    intents:\n      url: http://gw/clients/classifier/v1\n      apiKeyFile: /k\n"
	for name, tc := range map[string]struct{ extra, want string }{
		"url without key": {"      internalURL: http://internal-gw/v1\n", "human.chat.intents.internalAPIKeyFile"},
		"key without url": {"      internalAPIKeyFile: /ik\n", "human.chat.intents.internalURL"},
		"bad url":         {"      internalURL: ftp://x\n      internalAPIKeyFile: /ik\n", "human.chat.intents.internalURL"},
		"bad mode":        {"      mode: loud\n", "human.chat.intents.mode"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+base+tc.extra+chatFactory))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	c, err := Load(write(t, valid+base+"      internalURL: http://internal-gw/v1\n      internalAPIKeyFile: /ik\n      mode: shadow\n"+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	if in, _ := c.ChatIntents(); in.InternalURL != "http://internal-gw/v1" || in.Mode != ChatIntentsShadow {
		t.Fatalf("%+v", in)
	}
}

func TestConfig_HumanChat_ModeLocalRefused(t *testing.T) {
	_, err := Load(write(t, "publicURL: http://localhost:8080\nrunIssuers:\n  - issuer: https://i\n    jwksURL: https://i/k\n    subPattern: '^system:serviceaccount:agents:run-([a-z2-7]{8})$'\nhuman:\n  mode: local\n  chat:\n    providers:\n      slack: {enabled: true}\n"))
	if err == nil || !strings.Contains(err.Error(), "human.chat") {
		t.Fatalf("got %v", err)
	}
}

// A bare on or off is a YAML 1.1 boolean, decoded as "true" or "false": mode reads it back as the
// switch the operator wrote.
func TestConfig_HumanChat_IntentsModeYAMLBoolean(t *testing.T) {
	base := chatSlack("") + "    intents:\n      url: http://gw/clients/classifier/v1\n      apiKeyFile: /k\n"
	for raw, want := range map[string]string{
		"on": ChatIntentsOn, "off": ChatIntentsOff, "true": ChatIntentsOn, "false": ChatIntentsOff,
		`"on"`: ChatIntentsOn, "shadow": ChatIntentsShadow,
	} {
		t.Run(raw, func(t *testing.T) {
			c, err := Load(write(t, valid+base+"      mode: "+raw+"\n"+chatFactory))
			if err != nil {
				t.Fatal(err)
			}
			if in, _ := c.ChatIntents(); in.Mode != want {
				t.Fatalf("mode %s read as %q, want %q", raw, in.Mode, want)
			}
		})
	}
}

// One principal, one provider (v5 §1.2, §7.1): a provider key needs a registered verifier, so only
// slack decodes, and no two providers may share a principal.
func TestConfig_HumanChat_ProviderRules(t *testing.T) {
	t.Run("only slack is a provider key", func(t *testing.T) {
		for _, key := range []string{"teams", "matrix", "Slack"} {
			body := chatBase + "  chat:\n    providers:\n      " + key + ":\n        enabled: true\n        principal: slack-intake\n"
			_, err := Load(write(t, valid+body+chatFactory))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s: got %v", key, err)
			}
		}
	})
	t.Run("principals are unique across providers", func(t *testing.T) {
		errs := chatPrincipalsUnique([]chatProvider{{name: "slack", principal: "intake"}, {name: "teams", principal: "intake"}})
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "human.chat.providers.teams.principal") || !strings.Contains(errs[0].Error(), "slack") {
			t.Fatalf("got %v", errs)
		}
		if errs := chatPrincipalsUnique([]chatProvider{{name: "slack", principal: "a"}, {name: "teams", principal: "b"}}); len(errs) != 0 {
			t.Fatalf("distinct principals: %v", errs)
		}
	})
	t.Run("the enabled slack provider is listed", func(t *testing.T) {
		c, err := Load(write(t, valid+chatSlack("")+chatFactory))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.chatProviders(); !slices.Equal(got, []chatProvider{{name: "slack", principal: "slack-intake"}}) {
			t.Fatalf("%v", got)
		}
	})
}
