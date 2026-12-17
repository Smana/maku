// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedLegacy writes, under skills and commands, the factory-handoff skill and the /factory command
// maku setup installed before the rename; an empty commands writes no command. skillMD replaces the
// skill's SKILL.md when set.
func seedLegacy(t *testing.T, skills, commands, skillMD string) []string {
	t.Helper()
	if skillMD == "" {
		skillMD = "---\nname: factory-handoff\ndescription: Hand a side task to the agent factory.\nmetadata:\n  maku-version: \"v0.44.0\"\n---\n"
	}
	files := map[string]string{
		filepath.Join(skills, "factory-handoff", "SKILL.md"):                        skillMD,
		filepath.Join(skills, "factory-handoff", "references", "issue-template.md"): "## What is wrong\n",
	}
	if commands != "" {
		files[filepath.Join(commands, "factory.md")] = "---\ndescription: \"The agent factory: /factory handoff <what> | status [room] | resume [room] | inbox\"\n---\n"
	}
	paths := make([]string, 0, len(files))
	for p, text := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// maku setup leaves one generation installed: it removes the factory-handoff skill and the /factory
// command it wrote before the rename, in the scope it runs for, one line per removal.
func TestSetupRemovesTheLegacyInstall(t *testing.T) {
	for name, project := range map[string]bool{"for the user": false, "for the project": true} {
		t.Run(name, func(t *testing.T) {
			home, dir := t.TempDir(), t.TempDir()
			mine, other := home, dir
			if project {
				mine, other = dir, home
			}
			gone := seedLegacy(t, filepath.Join(mine, ".claude", "skills"), filepath.Join(mine, ".claude", "commands"), "")
			stays := seedLegacy(t, filepath.Join(other, ".claude", "skills"), filepath.Join(other, ".claude", "commands"), "")
			var out bytes.Buffer
			s := Setup{Agent: Agents["claude"], Project: project, Home: home, Dir: dir, Cmd: "maku", Version: "v1",
				LookPath: absent, Run: noRun(t), Out: &out}
			if err := s.Do(context.Background()); err != nil {
				t.Fatal(err)
			}
			for _, p := range gone {
				if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s is still there", p)
				}
				if !strings.Contains(out.String(), "removed "+p+"\n") {
					t.Errorf("no line for %s in:\n%s", p, &out)
				}
			}
			if _, err := os.Lstat(filepath.Join(mine, ".claude", "skills", "factory-handoff")); !errors.Is(err, os.ErrNotExist) {
				t.Error("the emptied factory-handoff directory is left")
			}
			for _, p := range stays {
				if _, err := os.Lstat(p); err != nil {
					t.Errorf("the other scope's %s was removed", p)
				}
			}
			if _, err := os.Stat(filepath.Join(mine, ".claude", "skills", "maku-handoff", "SKILL.md")); err != nil {
				t.Errorf("the current skill is not installed: %v", err)
			}
		})
	}
}

// A factory-handoff skill maku did not write is left, and setup says so.
func TestSetupLeavesASkillItDidNotWrite(t *testing.T) {
	home := t.TempDir()
	skills := filepath.Join(home, ".agents", "skills")
	seedLegacy(t, skills, "", "---\nname: factory-handoff\ndescription: my own\n---\n")
	md := filepath.Join(skills, "factory-handoff", "SKILL.md")
	var out bytes.Buffer
	s := Setup{Agent: Agents["codex"], Home: home, Dir: t.TempDir(), Cmd: "maku", Version: "v1", LookPath: absent, Run: noRun(t), Out: &out}
	if err := s.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(md); err != nil || !strings.Contains(out.String(), "left "+md+": not written by maku\n") ||
		strings.Contains(out.String(), "removed ") {
		t.Fatalf("%v\n%s", err, &out)
	}
}

// --print names what setup would remove, and removes nothing.
func TestSetupPrintNamesTheLegacyInstallAndRemovesNothing(t *testing.T) {
	home := t.TempDir()
	paths := seedLegacy(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".claude", "commands"), "")
	var out bytes.Buffer
	s := Setup{Agent: Agents["claude"], Print: true, Home: home, Dir: t.TempDir(), Cmd: "maku", LookPath: found, Run: noRun(t), Out: &out}
	if err := s.Do(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("--print removed %s", p)
		}
		if !strings.Contains(out.String(), "setup removes "+p+" (installed before maku's rename)\n") {
			t.Errorf("no line for %s in:\n%s", p, &out)
		}
	}
}
