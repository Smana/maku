// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaselineOnlyRecorder(t *testing.T) {
	for name, c := range map[string]struct {
		agent, out string
		ok         bool
	}{
		"codex, the recorder":      {"codex", `[{"name":"maku"}]`, true},
		"codex, one more":          {"codex", `[{"name":"maku"},{"name":"linear"}]`, false},
		"codex, none":              {"codex", `[]`, false},
		"codex, corrupt json":      {"codex", `not-json`, false},
		"opencode, the recorder":   {"opencode", `[{"type":"directory"},{"info":{"mcp":{"servers":{"maku":{}}}}}]`, true},
		"opencode, a global Maku":  {"opencode", `[{"info":{"mcp":{"servers":{"maku":{}}}}},{"info":{"mcp":{"servers":{"maku":{}}}}}]`, false},
		"opencode, two servers":    {"opencode", `[{"info":{"mcp":{"servers":{"zeta":{},"maku":{}}}}}]`, false},
		"claude, the recorder":     {"claude", "{\"type\":\"system\",\"subtype\":\"init\",\"mcp_servers\":[{\"name\":\"maku\"}]}\n{\"type\":\"result\"}\n", true},
		"claude, noise then init":  {"claude", "starting...\n{\"type\":\"system\",\"subtype\":\"init\",\"mcp_servers\":[{\"name\":\"maku\"}]}\n", true},
		"claude, a connector":      {"claude", "{\"type\":\"system\",\"subtype\":\"init\",\"mcp_servers\":[{\"name\":\"maku\"},{\"name\":\"claude.ai Gmail\"}]}\n", false},
		"claude, nothing readable": {"claude", "Not logged in", false},
		"unknown agent":            {"gemini", `[]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := onlyRecorder(c.agent, []byte(c.out)); (err == nil) != c.ok {
				t.Fatalf("%v", err)
			}
		})
	}
	if err := onlyRecorder("opencode", []byte(`[{"info":{"mcp":{"servers":{"zeta":{},"maku":{}}}}}]`)); err == nil || !strings.Contains(err.Error(), "[maku zeta]") {
		t.Fatalf("opencode error not sorted deterministically: %v", err)
	}
}

// TestBaselineProbe probes the installed agents as the baseline does before it starts.
func TestBaselineProbe(t *testing.T) {
	if os.Getenv("BASELINE_PROBE") != "1" {
		t.Skip("set BASELINE_PROBE=1: it needs the coding agents installed")
	}
	requireBwrap(t)
	rec, base := newRecorder(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	agents := baselineAgents()
	state := t.TempDir()
	if err := sandboxState(t.Context(), home, state, agents); err != nil {
		t.Fatal(err)
	}
	c := campaign{home: home, fixture: filepath.Join(baselineDir(), "fixture"), rec: rec, base: base}
	for _, a := range agents {
		t.Run(a.Name, func(t *testing.T) {
			t.Parallel()
			if err := c.probe(t.Context(), a, state); err != nil {
				t.Fatal(err)
			}
		})
	}
}
