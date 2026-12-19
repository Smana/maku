// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/humanapi"
)

// D7: human.slackIntents stays decodable for one release cycle (with confirmTTL still readable by
// ChatProof), emits a structured deprecation warning at startup, and leaves humans.Intents nil.
func TestRetiredSlackIntentsConfigIsNoOpWithWarning(t *testing.T) {
	sc := config.SlackIntentsConfig{Principal: "slack-app", TeamID: "T01ABC", URL: "http://gw/v1", APIKeyFile: "/k"}
	cfg := config.Config{Human: config.HumanConfig{SlackIntents: &sc}}
	cfg.ApplyDefaults()
	got, on := cfg.SlackIntents()
	if !on || got.ConfirmTTL.Duration != 10*time.Minute {
		t.Fatalf("SlackIntents() = (%+v, %v)", got, on)
	}
	var buf bytes.Buffer
	humans := &humanapi.Server{}
	wireChatIntents(cfg, humans, slog.New(slog.NewJSONHandler(&buf, nil)))
	if humans.Intents != nil {
		t.Fatalf("humans.Intents = %+v, want nil", humans.Intents)
	}
	if !strings.Contains(buf.String(), "human.slackIntents") || !strings.Contains(buf.String(), "deprecated") {
		t.Fatalf("expected deprecation warning, got %q", buf.String())
	}
}
