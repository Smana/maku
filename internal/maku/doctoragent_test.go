// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// agentRig is a doctor that passes its network checks, asked about one coding agent in a home and a
// repository of its own; gh is signed in unless a case says otherwise.
func agentRig(t *testing.T, agent string) (doctorRig, string, string) {
	t.Helper()
	r := newDoctorRig(t)
	*r.rooms, *r.draft = `[{"id":"aaaaaaa1","repository":"Smana/a"}]`, `{"canStart":true}`
	a := Agents[agent]
	home, dir := t.TempDir(), t.TempDir()
	r.d.Agent, r.d.Client, r.d.Home, r.d.Dir = &a, agent, home, dir
	r.d.GHAuth = func(context.Context) error { return nil }
	return r, home, dir
}

func writeConfig(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The doctor finds the maku server entry where maku setup registers it, in each agent's own shape,
// and names the one command that adds a missing one.
func TestDoctorChecksTheAgentsServerEntry(t *testing.T) {
	for name, c := range map[string]struct {
		agent, file, text string
		project           bool
		want              string
	}{
		"claude, user scope":           {"claude", ".claude.json", `{"mcpServers":{"maku":{"command":"maku","args":["mcp"]}}}`, false, "ok   server"},
		"claude, project scope":        {"claude", ".mcp.json", `{"mcpServers":{"maku":{"command":"maku","args":["mcp"]}}}`, true, "ok   server"},
		"opencode":                     {"opencode", ".config/opencode/opencode.json", `{"mcp":{"servers":{"maku":{"type":"local"}}}}`, false, "ok   server"},
		"codex":                        {"codex", ".codex/config.toml", "[mcp_servers.maku]\ncommand = \"maku\"\nargs = [\"mcp\"]\n", false, "ok   server"},
		"only another server":          {"claude", ".claude.json", `{"mcpServers":{"github":{}}}`, false, "FAIL server"},
		"only the pre-rename entry":    {"codex", ".codex/config.toml", "[mcp_servers.factory]\ncommand = \"maku\"\n", false, "FAIL server"},
		"no configuration file":        {"gemini", "", "", false, "FAIL server"},
		"a configuration with comment": {"opencode", ".config/opencode/opencode.jsonc", "{\n  // mine\n  \"mcp\": {}\n}\n", false, "warn server"},
	} {
		t.Run(name, func(t *testing.T) {
			r, home, dir := agentRig(t, c.agent)
			if c.file != "" {
				root := home
				if c.project {
					root = dir
				}
				writeConfig(t, filepath.Join(root, c.file), c.text)
			}
			var out strings.Builder
			err := r.d.Run(t.Context(), &out)
			if !strings.Contains(out.String(), c.want) {
				t.Fatalf("no %q in:\n%s", c.want, &out)
			}
			if failed := strings.HasPrefix(c.want, "FAIL"); failed != (err != nil) {
				t.Fatalf("err %v:\n%s", err, &out)
			}
			if strings.HasPrefix(c.want, "FAIL") && !strings.Contains(out.String(), "run maku setup "+c.agent) {
				t.Fatalf("the fix is not named:\n%s", &out)
			}
		})
	}
}

// gh is checked by `gh auth status` alone, for as long as start files issues through it.
func TestDoctorChecksGH(t *testing.T) {
	for name, c := range map[string]struct {
		gh   error
		want string
	}{
		"signed in":     {nil, "ok   gh: gh is signed in"},
		"not signed in": {errors.New("gh auth status: exit status 1"), "FAIL gh: gh is not signed in (or not installed), and start files issues through it: run gh auth login"},
	} {
		t.Run(name, func(t *testing.T) {
			r, home, _ := agentRig(t, "claude")
			writeConfig(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"maku":{}}}`)
			r.d.GHAuth = func(context.Context) error { return c.gh }
			var out strings.Builder
			if err := r.d.Run(t.Context(), &out); (err != nil) != (c.gh != nil) || !strings.Contains(out.String(), c.want) {
				t.Fatalf("%v, no %q in:\n%s", err, c.want, &out)
			}
		})
	}
}

// A skill or command left from before the rename fails, naming the setup that removes it; a
// factory-handoff skill that is not maku's is nobody's failure.
func TestDoctorChecksForALegacyInstall(t *testing.T) {
	for name, c := range map[string]struct {
		seed func(t *testing.T, home, dir string)
		want string
	}{
		"none": {func(*testing.T, string, string) {}, "ok   legacy: no skill or command from before maku's rename"},
		"in the user scope": {func(t *testing.T, home, _ string) {
			seedLegacy(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".claude", "commands"), "")
		}, "which removes them"},
		"in the project scope": {func(t *testing.T, _, dir string) {
			seedLegacy(t, filepath.Join(dir, ".claude", "skills"), "", "")
		}, "run maku setup claude --project, which removes them"},
		"a factory-handoff skill that is not maku's": {func(t *testing.T, home, _ string) {
			seedLegacy(t, filepath.Join(home, ".claude", "skills"), "", "---\nname: factory-handoff\n---\n")
		}, "ok   legacy"},
		"factory.md in a symlinked commands directory": {func(t *testing.T, home, _ string) {
			realCmds := t.TempDir()
			seedLegacy(t, t.TempDir(), realCmds, "")
			link := filepath.Join(home, ".claude", "commands")
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(realCmds, link); err != nil {
				t.Fatal(err)
			}
		}, "run maku setup claude, which removes them"},
	} {
		t.Run(name, func(t *testing.T) {
			r, home, dir := agentRig(t, "claude")
			writeConfig(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"maku":{}}}`)
			c.seed(t, home, dir)
			var out strings.Builder
			err := r.d.Run(t.Context(), &out)
			failed := !strings.HasPrefix(c.want, "ok")
			if failed != (err != nil) || !strings.Contains(out.String(), c.want) || failed != strings.Contains(out.String(), "FAIL legacy") {
				t.Fatalf("%v, no %q in:\n%s", err, c.want, &out)
			}
		})
	}
}

// Inside maku setup the same gaps are warnings: setup prints a snippet to paste for an agent with no
// CLI, and cleans only the scope it ran for.
func TestDoctorInsideSetupWarnsOnTheAgentsGaps(t *testing.T) {
	r, _, dir := agentRig(t, "cursor")
	r.d.SetupSkillDir = filepath.Join(dir, ".cursor", "skills")
	seedLegacy(t, filepath.Join(r.d.Home, ".cursor", "skills"), "", "")
	var out strings.Builder
	if err := r.d.Run(t.Context(), &out); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	for _, want := range []string{"warn server: no maku server entry in ", "warn legacy: "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, &out)
		}
	}
}

// Without --client, or with a client maku setup does not know, none of the three is checked.
func TestDoctorChecksNoAgentItWasNotAskedAbout(t *testing.T) {
	for name, c := range map[string]struct {
		client string
		want   string
	}{
		"no --client":       {"", ""},
		"an unknown client": {"zed", "skip server: zed is not a client maku setup knows (claude, codex, copilot, cursor, gemini, opencode)"},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _ := agentRig(t, "claude")
			r.d.Agent, r.d.Client = nil, c.client
			r.d.GHAuth = func(context.Context) error { t.Error("gh was run"); return nil }
			var out strings.Builder
			if err := r.d.Run(t.Context(), &out); err != nil || !strings.Contains(out.String(), c.want) {
				t.Fatalf("%v, no %q in:\n%s", err, c.want, &out)
			}
			for _, row := range []string{" gh:", " legacy:", "ok   server", "FAIL server"} {
				if strings.Contains(out.String(), row) {
					t.Errorf("%q in:\n%s", row, &out)
				}
			}
		})
	}
}

// --client takes a setup name or the name the client gives itself.
func TestAgentForClient(t *testing.T) {
	for client, want := range map[string]string{"claude": "claude", "claude-code": "claude", "cli": "opencode", "codex": "codex", "zed": ""} {
		if a, ok := AgentForClient(client); a.Name != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", client, a.Name, ok, want)
		}
	}
}
