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

func TestConfig_HumanChat_LegacyDeprecationShim(t *testing.T) {
	t.Run("slackLink and the lifecycle blocks synthesize the provider", func(t *testing.T) {
		body := chatBase + "  slackLink:\n    principal: slack-intake\n    teamID: T01ABC\n    repository: Smana/ai-native-ref\n" +
			"  slackDecide:\n    principal: slack-intake\n    teamID: T01ABC\n" +
			"  slackStop:\n    principal: slack-intake\n    teamID: T01ABC\n" +
			"  slackRetry:\n    principal: slack-intake\n    teamID: T01ABC\n" +
			"  slackAnswer:\n    principal: slack-intake\n    teamID: T01ABC\n" +
			"  slackIntents:\n    principal: slack-intake\n    teamID: T01ABC\n    url: http://gw/clients/classifier/v1\n    apiKeyFile: /k\n    dailyCalls: 7\n"
		c, err := Load(write(t, valid+body+chatFactory))
		if err != nil {
			t.Fatal(err)
		}
		s := c.Human.Chat.Providers.Slack
		if s == nil || !s.Enabled || s.Principal != "slack-intake" || s.WorkspaceID != "T01ABC" || s.LinkRepository != "Smana/ai-native-ref" ||
			s.Transport != ChatTransportSocket || s.AllowPrivateRepos || s.AllowUnsignedDecisions {
			t.Fatalf("synthesized: %+v", s)
		}
		if in, ok := c.ChatIntents(); !ok || in.URL != "http://gw/clients/classifier/v1" || in.DailyCalls != 7 {
			t.Fatalf("intents: %+v %v", in, ok)
		}
		if !slices.Contains(c.Warnings, legacyChatWarning) {
			t.Fatalf("a deprecation warning, got %v", c.Warnings)
		}
		// Native human.chat is served in full now: the warning says when to move (with an App that
		// calls /api/chat/*, since a human.chat file serves no /api/slack/* route), and that the
		// legacy blocks keep working until then.
		for _, want := range []string{"move to human.chat", "/api/chat/*", "keep working"} {
			if !strings.Contains(legacyChatWarning, want) {
				t.Fatalf("the warning does not say %q: %q", want, legacyChatWarning)
			}
		}
		if slices.Contains(c.EffectiveUnsafe(), UnsafeChatUnsignedDeputy) {
			t.Fatal("legacy routes never consult the synthesized provider: a legacy slackDecide install raises no banner")
		}
		if c.Human.SlackDecide == nil || c.Human.SlackLink == nil {
			t.Fatal("the legacy blocks stay: the legacy routes keep working as today")
		}
	})
	t.Run("no slackDecide, no unsigned decisions", func(t *testing.T) {
		c, err := Load(write(t, valid+slackLink+chatFactory))
		if err != nil {
			t.Fatal(err)
		}
		if s := c.Human.Chat.Providers.Slack; s == nil || s.AllowUnsignedDecisions {
			t.Fatalf("%+v", s)
		}
		if len(c.EffectiveUnsafe()) != 0 {
			t.Fatalf("%v", c.EffectiveUnsafe())
		}
	})
	t.Run("nothing legacy, nothing synthesized, no warning", func(t *testing.T) {
		c, err := Load(write(t, valid))
		if err != nil || c.Human.Chat.Providers.Slack != nil || len(c.Warnings) != 0 {
			t.Fatalf("%+v %v %v", c.Human.Chat, c.Warnings, err)
		}
	})
	t.Run("both is a conflict", func(t *testing.T) {
		body := chatSlack("") + "  slackStop:\n    principal: slack-intake\n    teamID: T01ABC\n"
		_, err := Load(write(t, valid+body+chatFactory))
		if err == nil || !strings.Contains(err.Error(), "human.chat.providers.slack") || !strings.Contains(err.Error(), "human.slackStop") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("validating twice is stable", func(t *testing.T) {
		c, err := Load(write(t, valid+slackLink+chatFactory))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(); err != nil {
			t.Fatalf("a synthesized provider is not a declared one: %v", err)
		}
	})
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

// The deprecation warning is the load's, appended once by ApplyDefaults when it synthesizes the
// provider: validating again, or defaulting again, adds no second copy.
func TestConfig_HumanChat_LegacyWarningOncePerLoad(t *testing.T) {
	c, err := Load(write(t, valid+slackLink+chatFactory))
	if err != nil {
		t.Fatal(err)
	}
	count := func() int {
		n := 0
		for _, w := range c.Warnings {
			if w == legacyChatWarning {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("after Load: %v", c.Warnings)
	}
	for range 2 {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		c.ApplyDefaults()
	}
	if count() != 1 {
		t.Fatalf("after Validate and ApplyDefaults again: %v", c.Warnings)
	}
	// Defaulting is what warns, with no Validate behind it.
	c.Warnings, c.chatSynthesized, c.Human.Chat = nil, false, ChatConfig{}
	c.ApplyDefaults()
	if count() != 1 {
		t.Fatalf("ApplyDefaults alone: %v", c.Warnings)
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
