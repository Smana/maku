// SPDX-License-Identifier: Apache-2.0

package harness_test

import (
	"testing"

	"github.com/Smana/maku/internal/harness"
)

func TestValid(t *testing.T) {
	for name, want := range map[string]bool{"openhands": true, "opencode": true, "codex": true, "": false, "OpenHands": false} {
		if got := harness.Valid(name); got != want {
			t.Errorf("Valid(%q) = %v", name, got)
		}
	}
}

func TestOneOf(t *testing.T) {
	if got := harness.OneOf(); got != "openhands, opencode or codex" {
		t.Errorf("OneOf() = %q", got)
	}
}

func TestCanCall(t *testing.T) {
	only := harness.Harness{Only: []string{"openai"}}
	never := harness.Harness{Never: []string{"vertex"}}
	for name, c := range map[string]struct {
		h        harness.Harness
		provider string
		want     bool
	}{
		"any provider":                          {harness.Harness{}, "vertex", true},
		"any provider, unknown":                 {harness.Harness{}, "", true},
		"only openai, openai":                   {only, "openai", true},
		"only openai, another":                  {only, "anthropic", false},
		"only openai, unknown fails closed":     {only, "", false},
		"never vertex, vertex":                  {never, "vertex", false},
		"never vertex, unknown stays permitted": {never, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.h.CanCall(c.provider); got != c.want {
				t.Fatalf("CanCall(%q) = %v", c.provider, got)
			}
		})
	}
}
