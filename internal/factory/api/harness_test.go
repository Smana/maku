// SPDX-License-Identifier: Apache-2.0

package api

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

func TestRunRequestHarnessValidation(t *testing.T) {
	base := RunRequest{Role: "implementer", DataClass: "public"}
	base.Task.Text = "fix it"

	for _, h := range []string{"", "openhands", "opencode"} {
		in := base
		in.Harness = h
		if got := validate(in); got != "" {
			t.Errorf("harness %q: validate = %q, want empty", h, got)
		}
	}
	bad := base
	bad.Harness = "other"
	if got := validate(bad); got != "bad_harness" {
		t.Fatalf("invalid harness: validate = %q, want bad_harness", got)
	}
}

func TestRunRequestHarnessNeedsItsImageAndItsProvider(t *testing.T) {
	cfg := &config.Config{Runs: config.Runs{Harnesses: []string{"openhands", "codex"},
		AliasPresets: map[string]map[string]string{"public": {"tier-standard": "openai"}}}}
	for name, c := range map[string]struct{ harness, model, want string }{
		"codex on an openai alias":       {"codex", "tier-standard", ""},
		"codex on another":               {"codex", "tier-light", "harness_cannot_use_model"},
		"a harness without its image":    {"opencode", "tier-standard", "harness_not_configured"},
		"openhands calls every provider": {"openhands", "tier-light", ""},
	} {
		t.Run(name, func(t *testing.T) {
			in := RunRequest{Role: "implementer", DataClass: "public", Harness: c.harness, Model: c.model}
			in.Task.Text = "fix it"
			if got := validateWith(in, cfg); got != c.want {
				t.Fatalf("validate = %q, want %q", got, c.want)
			}
		})
	}
}
