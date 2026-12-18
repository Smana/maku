// SPDX-License-Identifier: Apache-2.0

package skill

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The files maku setup wrote before the rename, as they sit on a developer's machine.
const (
	legacySkillMD = "---\nname: factory-handoff\ndescription: >-\n  Hand a side task to the agent factory and follow it.\nmetadata:\n  maku-version: \"v0.44.0\"\n---\n\n# Hand side tasks to the agent factory\n"
	legacyCmdMD   = "---\ndescription: \"The agent factory: /factory handoff <what> | status [room] | resume [room] | inbox\"\n---\n\nYou were asked: `/factory $ARGUMENTS`.\n"
)

func write(t *testing.T, p, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// legacyInstall writes the pre-rename skill and command, and returns their three files.
func legacyInstall(t *testing.T, skills, commands, skillMD string) (md, tpl, cmd string) {
	t.Helper()
	md = write(t, filepath.Join(skills, "factory-handoff", "SKILL.md"), skillMD)
	tpl = write(t, filepath.Join(skills, "factory-handoff", "references", "issue-template.md"), "## What is wrong\n")
	cmd = write(t, filepath.Join(commands, "factory.md"), legacyCmdMD)
	return md, tpl, cmd
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// RemoveLegacy removes maku's own pre-rename files and nothing else: a file that fails its marker,
// any other file in the tree and a symlink are left, and named.
func TestRemoveLegacy(t *testing.T) {
	t.Run("a marked skill and command are removed, with the directories they leave empty", func(t *testing.T) {
		skills, commands := t.TempDir(), t.TempDir()
		md, tpl, cmd := legacyInstall(t, skills, commands, legacySkillMD)
		current := write(t, filepath.Join(skills, "maku-handoff", "SKILL.md"), "current")
		other := write(t, filepath.Join(commands, "maku.md"), "current")
		removed, kept, err := RemoveLegacy(skills, commands)
		if err != nil || !slices.Equal(removed, []string{md, tpl, cmd}) || len(kept) != 0 {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
		if exists(filepath.Join(skills, "factory-handoff")) || exists(cmd) || !exists(current) || !exists(other) {
			t.Fatal("the legacy directory is still there, or a current file is gone")
		}
	})
	t.Run("the older version key marks it too", func(t *testing.T) {
		skills := t.TempDir()
		md, tpl, _ := legacyInstall(t, skills, t.TempDir(),
			"---\nname: factory-handoff\nmetadata:\n  roomctl-version: \"v0.20.0\"\n---\n")
		if removed, _, err := RemoveLegacy(skills, ""); err != nil || !slices.Equal(removed, []string{md, tpl}) {
			t.Fatalf("removed %v, %v", removed, err)
		}
	})
	t.Run("a SKILL.md without maku's marker is kept", func(t *testing.T) {
		for name, text := range map[string]string{
			"no version key":  "---\nname: factory-handoff\ndescription: mine\n---\n",
			"another name":    "---\nname: my-factory\nmetadata:\n  maku-version: \"v1\"\n---\n",
			"no front matter": "# factory-handoff\n",
		} {
			t.Run(name, func(t *testing.T) {
				skills := t.TempDir()
				md, tpl, _ := legacyInstall(t, skills, t.TempDir(), text)
				removed, kept, err := RemoveLegacy(skills, "")
				if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{md}) || !exists(md) || !exists(tpl) {
					t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
				}
			})
		}
	})
	t.Run("an extra file is kept, with the directory that holds it", func(t *testing.T) {
		skills := t.TempDir()
		md, tpl, _ := legacyInstall(t, skills, t.TempDir(), legacySkillMD)
		notes := write(t, filepath.Join(skills, "factory-handoff", "notes.md"), "mine")
		removed, kept, err := RemoveLegacy(skills, "")
		if err != nil || !slices.Equal(removed, []string{md, tpl}) || !slices.Equal(kept, []string{notes}) {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
		if !exists(notes) || exists(filepath.Join(skills, "factory-handoff", "references")) {
			t.Fatal("the extra file is gone, or the emptied references directory is left")
		}
	})
	t.Run("a symlink is never followed or removed", func(t *testing.T) {
		outside, skills, commands := t.TempDir(), t.TempDir(), t.TempDir()
		md, _, cmd := legacyInstall(t, outside, outside, legacySkillMD)
		link := filepath.Join(skills, "factory-handoff")
		cmdLink := filepath.Join(commands, "factory.md")
		if err := os.Symlink(filepath.Join(outside, "factory-handoff"), link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(cmd, cmdLink); err != nil {
			t.Fatal(err)
		}
		removed, kept, err := RemoveLegacy(skills, commands)
		if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{link, cmdLink}) {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
		if !exists(md) || !exists(cmd) || !exists(link) || !exists(cmdLink) {
			t.Fatal("removed through, or removed, a symlink")
		}
	})
	t.Run("a symlinked SKILL.md is kept", func(t *testing.T) {
		outside, skills := t.TempDir(), t.TempDir()
		target := write(t, filepath.Join(outside, "SKILL.md"), legacySkillMD)
		md := filepath.Join(skills, "factory-handoff", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(md), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, md); err != nil {
			t.Fatal(err)
		}
		removed, kept, err := RemoveLegacy(skills, "")
		if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{md}) || !exists(target) {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
	})
	t.Run("a factory.md that is not maku's is kept", func(t *testing.T) {
		commands := t.TempDir()
		cmd := write(t, filepath.Join(commands, "factory.md"), "---\ndescription: my own factory command\n---\n")
		removed, kept, err := RemoveLegacy(t.TempDir(), commands)
		if err != nil || len(removed) != 0 || !slices.Equal(kept, []string{cmd}) || !exists(cmd) {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
	})
	t.Run("nothing installed is nothing to do", func(t *testing.T) {
		removed, kept, err := RemoveLegacy(filepath.Join(t.TempDir(), "absent"), filepath.Join(t.TempDir(), "absent"))
		if err != nil || len(removed) != 0 || len(kept) != 0 {
			t.Fatalf("removed %v, kept %v, %v", removed, kept, err)
		}
	})
}

// FindLegacy names what RemoveLegacy would remove, and removes nothing.
func TestFindLegacyRemovesNothing(t *testing.T) {
	skills, commands := t.TempDir(), t.TempDir()
	md, tpl, cmd := legacyInstall(t, skills, commands, legacySkillMD)
	ours, kept, err := FindLegacy(skills, commands)
	if err != nil || !slices.Equal(ours, []string{md, tpl, cmd}) || len(kept) != 0 {
		t.Fatalf("ours %v, kept %v, %v", ours, kept, err)
	}
	if !exists(md) || !exists(tpl) || !exists(cmd) {
		t.Fatal("FindLegacy removed a file")
	}
}

// A symlinked commands directory (common with dotfiles managers) is still inspected for maku's
// legacy factory.md, while user-owned files, symlinked files, and the directory symlink itself are
// never removed.
func TestLegacyInSymlinkedCommandDir(t *testing.T) {
	for name, tc := range map[string]struct {
		setup    func(t *testing.T, link string) (target string)
		wantOur  bool
		wantKept bool
	}{
		"marked factory.md in symlinked commands dir": {
			setup: func(t *testing.T, link string) string {
				realDir := t.TempDir()
				target := write(t, filepath.Join(realDir, "factory.md"), legacyCmdMD)
				if err := os.Symlink(realDir, link); err != nil {
					t.Fatal(err)
				}
				return target
			},
			wantOur: true,
		},
		"user-owned factory.md in symlinked commands dir": {
			setup: func(t *testing.T, link string) string {
				realDir := t.TempDir()
				target := write(t, filepath.Join(realDir, "factory.md"), "---\ndescription: my own factory command\n---\n")
				if err := os.Symlink(realDir, link); err != nil {
					t.Fatal(err)
				}
				return target
			},
			wantKept: true,
		},
		"symlinked factory.md in symlinked commands dir": {
			setup: func(t *testing.T, link string) string {
				realDir, outside := t.TempDir(), t.TempDir()
				target := write(t, filepath.Join(outside, "factory.md"), legacyCmdMD)
				if err := os.Symlink(target, filepath.Join(realDir, "factory.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(realDir, link); err != nil {
					t.Fatal(err)
				}
				return target
			},
			wantKept: true,
		},
		"empty symlinked commands dir": {
			setup: func(t *testing.T, link string) string {
				realDir := t.TempDir()
				if err := os.Symlink(realDir, link); err != nil {
					t.Fatal(err)
				}
				return ""
			},
		},
		"dangling commands dir symlink": {
			setup: func(t *testing.T, link string) string {
				if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), link); err != nil {
					t.Fatal(err)
				}
				return ""
			},
		},
		"commands dir symlink to regular file": {
			setup: func(t *testing.T, link string) string {
				f := write(t, filepath.Join(t.TempDir(), "not-a-dir"), "hello")
				if err := os.Symlink(f, link); err != nil {
					t.Fatal(err)
				}
				return f
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			skills := t.TempDir()
			commands := filepath.Join(t.TempDir(), "commands")
			cmdPath := filepath.Join(commands, "factory.md")
			target := tc.setup(t, commands)

			ours, kept, err := FindLegacy(skills, commands)
			if err != nil {
				t.Fatalf("FindLegacy: %v", err)
			}
			var wantOurs, wantKept []string
			if tc.wantOur {
				wantOurs = []string{cmdPath}
			}
			if tc.wantKept {
				wantKept = []string{cmdPath}
			}
			if !slices.Equal(ours, wantOurs) || !slices.Equal(kept, wantKept) {
				t.Fatalf("FindLegacy = (ours %v, kept %v), want (ours %v, kept %v)", ours, kept, wantOurs, wantKept)
			}

			removed, kept, err := RemoveLegacy(skills, commands)
			if err != nil {
				t.Fatalf("RemoveLegacy: %v", err)
			}
			if !slices.Equal(removed, wantOurs) || !slices.Equal(kept, wantKept) {
				t.Fatalf("RemoveLegacy = (removed %v, kept %v), want (removed %v, kept %v)", removed, kept, wantOurs, wantKept)
			}
			if !exists(commands) {
				t.Fatal("RemoveLegacy removed the commands symlink itself")
			}
			if tc.wantOur && exists(target) {
				t.Fatal("RemoveLegacy did not remove maku's factory.md")
			}
			if !tc.wantOur && target != "" && !exists(target) {
				t.Fatal("RemoveLegacy removed a non-maku target")
			}
		})
	}
}
