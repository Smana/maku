// SPDX-License-Identifier: Apache-2.0

package app

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
)

// nativeChat is a file with only human.chat: no human.slack* block at all.
func nativeChat(intents *config.ChatIntentsConfig) config.Config {
	cfg := config.Config{Human: config.HumanConfig{Chat: config.ChatConfig{Intents: intents,
		Providers: config.ChatProviders{Slack: &config.ChatSlackConfig{Enabled: true, Principal: "slack-app", WorkspaceID: "T01ABC",
			Transport: config.ChatTransportSocket, LinkRepository: "Smana/links"}}}}}
	cfg.ApplyDefaults()
	return cfg
}

// Final review I1: a native human.chat install serves the self-serve link from its provider (with
// linkRepository), so a linked user's onBehalfOf resolves on /v1/tasks and the act routes instead of
// answering not_linked, and intent_classify from human.chat.intents with its caps and mode. A
// legacy file keeps its blocks' wiring, and a provider the legacy shim synthesized grants no link
// the file did not have.
func TestBroker_NativeHumanChatServesLinksAndClassifier(t *testing.T) {
	t.Run("the link", func(t *testing.T) {
		l, ok := chatLink(nativeChat(nil))
		if !ok || l.principal != "slack-app" || l.team != "T01ABC" || l.repository != "Smana/links" {
			t.Fatalf("native link = %+v %v", l, ok)
		}
		legacy := config.Config{Human: config.HumanConfig{SlackLink: &config.SlackLinkConfig{Principal: "app", TeamID: "T02XYZ", Repository: "Smana/a"}}}
		legacy.ApplyDefaults()
		if l, ok := chatLink(legacy); !ok || l.principal != "app" || l.team != "T02XYZ" || l.repository != "Smana/a" {
			t.Fatalf("legacy link = %+v %v", l, ok)
		}
		stopOnly := config.Config{Human: config.HumanConfig{SlackStop: &config.SlackDecideConfig{Principal: "app", TeamID: "T02XYZ"}}}
		stopOnly.ApplyDefaults()
		if l, ok := chatLink(stopOnly); ok {
			t.Fatalf("a synthesized provider granted a link: %+v", l)
		}
		off := nativeChat(nil)
		off.Human.Chat.Providers.Slack.Enabled = false
		if _, ok := chatLink(off); ok {
			t.Fatal("a disabled provider serves a link")
		}
	})

	t.Run("the classifier", func(t *testing.T) {
		in := &config.ChatIntentsConfig{URL: "http://gw/v1", APIKeyFile: "/k", InternalURL: "http://internal-gw/v1",
			InternalAPIKeyFile: "/ik", Mode: config.ChatIntentsShadow, MinConfidence: 0.8, ConfirmTTL: config.Duration{Duration: 5 * time.Minute},
			MaxInputChars: 1000, DailyCalls: 100, PerUserPerHour: 7, RetentionDays: 9}
		ci, ok := chatIntents(nativeChat(in))
		if !ok {
			t.Fatal("native human.chat.intents reads as off")
		}
		c := ci.classifier(nil, nil)
		if c.Principal != "system:slack-app" || c.TeamID != "T01ABC" || c.Alias != config.ClassifyModel || c.Mode != config.ChatIntentsShadow ||
			c.MinConfidence != 0.8 || c.ConfirmTTL != 5*time.Minute || c.MaxInputChars != 1000 || c.DailyCalls != 100 ||
			c.PerUserPerHour != 7 || c.RetentionDays != 9 || c.Internal == nil {
			t.Fatalf("%+v", c)
		}
		in.Mode = config.ChatIntentsOff
		if _, ok := chatIntents(nativeChat(in)); ok {
			t.Fatal("mode off still lists intent_classify")
		}
		if _, ok := chatIntents(nativeChat(nil)); ok {
			t.Fatal("no human.chat.intents lists intent_classify")
		}
		legacy := config.Config{Human: config.HumanConfig{SlackIntents: &config.SlackIntentsConfig{Principal: "app", TeamID: "T02XYZ",
			URL: "http://gw/v1", APIKeyFile: "/k", PerUserPerHour: 3}}}
		legacy.ApplyDefaults()
		ci, ok = chatIntents(legacy)
		if c := ci.classifier(nil, nil); !ok || c.Principal != "system:app" || c.PerUserPerHour != 3 || c.Mode != config.ChatIntentsOn || c.Internal != nil {
			t.Fatalf("legacy = %+v %v", c, ok)
		}
	})
}
