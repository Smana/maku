// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// maku doctor --client checks what that coding agent sees: its maku server entry, the developer's
// gh, and nothing left from before the rename; each failure names its fix.
func TestMakuDoctorChecksTheAgent(t *testing.T) {
	b := newLocalBroker(t)
	r, out := configuredLocal(t, b)
	r.GHAuth = func(context.Context) error { return errors.New("gh auth status: exit status 1") }
	err := r.Run(t.Context(), []string{"doctor", "--client", "claude"})
	for _, want := range []string{"FAIL server: no maku server entry in " + filepath.Join(r.Home, ".claude.json"), "run maku setup claude",
		"FAIL gh: ", "run gh auth login", "ok   legacy: "} {
		if err == nil || !strings.Contains(out.String(), want) {
			t.Fatalf("%v, no %q in:\n%s", err, want, out)
		}
	}
	if err := os.WriteFile(filepath.Join(r.Home, ".claude.json"), []byte(`{"mcpServers":{"maku":{"command":"maku","args":["mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.GHAuth = func(context.Context) error { return nil }
	out.Reset()
	if err := r.Run(t.Context(), []string{"doctor", "--client", "claude-code"}); err != nil ||
		!strings.Contains(out.String(), "ok   server: ") || !strings.Contains(out.String(), "ok   gh: gh is signed in") {
		t.Fatalf("%v\n%s", err, out)
	}
}
