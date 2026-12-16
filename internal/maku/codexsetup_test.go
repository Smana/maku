// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSetCodexTimeout(t *testing.T) {
	t.Run("inserts after header and preserves comments and other tables", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		src := "# top comment\nmodel = \"o3\"\n\n[mcp_servers.maku]\ncommand = \"maku\"\nargs = [\"mcp\"]\n\n[mcp_servers.other]\n# keep me\ncommand = \"other\"\n"
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, found, err := setCodexTimeout(path)
		if err != nil || !changed || !found {
			t.Fatalf("changed=%v found=%v err=%v", changed, found, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := "# top comment\nmodel = \"o3\"\n\n[mcp_servers.maku]\ntool_timeout_sec = 900\ncommand = \"maku\"\nargs = [\"mcp\"]\n\n[mcp_servers.other]\n# keep me\ncommand = \"other\"\n"
		if string(got) != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("replaces existing value", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		src := "[mcp_servers.maku]\ncommand = \"maku\"\ntool_timeout_sec = 60\nargs = [\"mcp\"]\n"
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, found, err := setCodexTimeout(path)
		if err != nil || !changed || !found {
			t.Fatalf("changed=%v found=%v err=%v", changed, found, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := "[mcp_servers.maku]\ncommand = \"maku\"\ntool_timeout_sec = 900\nargs = [\"mcp\"]\n"
		if string(got) != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("no-op when already 900", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		src := "[mcp_servers.maku]\ntool_timeout_sec = 900\ncommand = \"maku\"\n"
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, found, err := setCodexTimeout(path)
		if err != nil || changed || !found {
			t.Fatalf("changed=%v found=%v err=%v", changed, found, err)
		}
	})
	t.Run("does nothing for inline table or missing table", func(t *testing.T) {
		for name, src := range map[string]string{
			"missing":      "[mcp_servers.other]\ncommand = \"other\"\n",
			"inline table": "mcp_servers = { maku = { command = \"maku\" } }\n",
		} {
			t.Run(name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "config.toml")
				if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
				changed, found, err := setCodexTimeout(path)
				if err != nil || changed || found {
					t.Fatalf("changed=%v found=%v err=%v", changed, found, err)
				}
				got, _ := os.ReadFile(path)
				if string(got) != src {
					t.Fatalf("modified file: %q", got)
				}
			})
		}
	})
	t.Run("refuses a symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "real.toml")
		src := "[mcp_servers.maku]\ncommand = \"maku\"\n"
		if err := os.WriteFile(target, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "config.toml")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		changed, found, err := setCodexTimeout(link)
		if !errors.Is(err, errConfigSymlink) || changed || found {
			t.Fatalf("changed=%v found=%v err=%v", changed, found, err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != src {
			t.Fatalf("wrote through symlink: %q", got)
		}
	})
}

func TestSetupCodexXDGConfigHome(t *testing.T) {
	for name, c := range map[string]struct {
		xdg      string
		wantEnv  bool
		wantArgv []string
	}{
		"absolute XDG_CONFIG_HOME is passed": {"/custom/xdg", true, []string{"codex", "mcp", "add", "maku", "--env", "XDG_CONFIG_HOME=/custom/xdg", "--", "maku", "mcp"}},
		"empty XDG_CONFIG_HOME is omitted":   {"", false, []string{"codex", "mcp", "add", "maku", "--", "maku", "mcp"}},
		"relative XDG_CONFIG_HOME refused":   {"rel/xdg", false, []string{"codex", "mcp", "add", "maku", "--", "maku", "mcp"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			var gotArgv []string
			var out bytes.Buffer
			s := Setup{
				Agent:         Agents["codex"],
				Home:          home,
				Dir:           t.TempDir(),
				Cmd:           "maku",
				Version:       "v1",
				XDGConfigHome: c.xdg,
				LookPath:      found,
				Run: func(_ context.Context, argv []string) error {
					gotArgv = slices.Clone(argv)
					cfg := filepath.Join(home, ".codex", "config.toml")
					if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
						return err
					}
					return os.WriteFile(cfg, []byte("[mcp_servers.maku]\ncommand = \"maku\"\nargs = [\"mcp\"]\n"), 0o600)
				},
				Out: &out,
			}
			if err := s.Do(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(gotArgv, c.wantArgv) {
				t.Fatalf("argv = %v, want %v", gotArgv, c.wantArgv)
			}
			cfg, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
			if err != nil || !strings.Contains(string(cfg), "tool_timeout_sec = 900") {
				t.Fatalf("config.toml = %q, err = %v", cfg, err)
			}
			// Check snippet under --print for project scope.
			out.Reset()
			s.Project, s.Print = true, true
			if err := s.Do(t.Context()); err != nil {
				t.Fatal(err)
			}
			hasEnv := strings.Contains(out.String(), `env = { XDG_CONFIG_HOME = "/custom/xdg" }`)
			if hasEnv != c.wantEnv {
				t.Fatalf("snippet hasEnv=%v, want %v:\n%s", hasEnv, c.wantEnv, &out)
			}
		})
	}
}

func TestDoctorReadsCodexDeclaredNameAndWarnsOnSignIn(t *testing.T) {
	r := newDoctorRig(t)
	*r.rooms, *r.draft = `[{"id":"aaaaaaa1","repository":"Smana/a"}]`, `{"canStart":true}`
	r.d.Caps = CapsStore{Path: filepath.Join(t.TempDir(), "capabilities.json")}
	if err := r.d.Caps.Put(Caps{Client: "codex-mcp-client", Version: "0.42.0", Protocol: "2025-06-18", Forms: true, URLs: false}); err != nil {
		t.Fatal(err)
	}
	r.d.Client = "codex"
	var out strings.Builder
	if err := r.d.Run(t.Context(), &out); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	for _, want := range []string{
		"ok   factory capabilities (codex-mcp-client 0.42.0, MCP 2025-06-18)",
		"warn codex sign-in: sign-in from the agent is not available in this Codex: run maku login in a terminal when asked",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, &out)
		}
	}
}
