// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBaselineEnv(t *testing.T) {
	got := baselineEnv([]string{
		"HOME=/h", "PATH=/p", "MISE_SHELL=bash", "LC_ALL=C",
		"CLAUDECODE=1", "GH_TOKEN=x", "EXA_API_KEY=x", "SSH_AUTH_SOCK=x",
		"OPENCODE_CONFIG=/x", "CODEX_HOME=/x", "ANTHROPIC_BASE_URL=http://x",
		"XDG_CONFIG_HOME=/x", "ROOMCTL_CONFIG=/x", "STEAMPIPE_DATABASE_URL=pg://x",
	})
	want := []string{
		"HOME=/h", "PATH=/p", "MISE_SHELL=bash", "LC_ALL=C",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "ENABLE_CLAUDEAI_MCP_SERVERS=false",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%v\nwant %v", got, want)
	}
}

// The allowlist sandbox hides every non-allowlisted file in home (real Maku tokens, private keys,
// backups, live SQLite DBs), keeps HOME unchanged, and isolates per-run auth.
func TestBaselineSandbox(t *testing.T) {
	requireBwrap(t)
	home, dir, state, runHome := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for p, body := range map[string]string{
		".config/maku/token":                    "secret",
		".config/alt-client/token.json":         "secret",
		"app.private-key.pem":                   "secret",
		".agents/skills/x/SKILL.md":             "secret",
		".codex/skills/x/SKILL.md":              "secret",
		".codex/state_5.sqlite":                 "secret",
		".claude/CLAUDE.md":                     "secret",
		".claude/settings.local.json":           "secret",
		".claude/backups/.claude.json.backup.1": "secret",
		".claude/.credentials.json":             `{"claudeAiOauth":{"t":"ok"},"mcpOAuth":{"linear":{"t":"secret"}}}`,
		".claude.json":                          `{"theme":"dark","mcpServers":{"maku":{"url":"secret"}},"projects":{"/x":{}},"claudeAiMcpEverConnected":["Gmail"],"githubRepoPaths":{"a":"b"},"remoteControlUrl":"secret"}`,
		".local/share/opencode/opencode.db":     "secret",
		".local/bin/tool":                       "ok-tool",
		"plain":                                 "secret",
	} {
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	claude := baselineAgent{Name: "claude"}
	if err := sandboxState(t.Context(), home, state, []baselineAgent{claude}); err != nil {
		t.Fatal(err)
	}
	if err := prepareRunHome(state, runHome, claude); err != nil {
		t.Fatal(err)
	}
	script := `cd "$1"
for f in .config/maku/token .config/alt-client/token.json app.private-key.pem \
         .agents/skills/x/SKILL.md .codex/skills/x/SKILL.md .codex/state_5.sqlite \
         .claude/CLAUDE.md .claude/settings.local.json .claude/backups/.claude.json.backup.1 \
         .local/share/opencode/opencode.db plain; do
  [ -e "$f" ] && echo "LEAK:$f"
done
cat .claude.json .claude/.credentials.json .local/bin/tool || exit 9
echo no > .local/bin/tool 2>/dev/null
echo yes > .claude/scratch
echo yes > "$2/w"
echo; echo "HOME=$HOME"`
	argv := sandboxed(home, dir, runHome, []string{"bash", "-c", script, "bash", home, dir})
	b, err := exec.CommandContext(t.Context(), argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	out := string(b)
	for _, bad := range []string{"LEAK:", "secret", "mcpServers", "projects", "claudeAiMcpEverConnected", "githubRepoPaths", "remoteControl", "mcpOAuth"} {
		if strings.Contains(out, bad) {
			t.Fatalf("sandbox leaked %q:\n%s", bad, out)
		}
	}
	for _, want := range []string{`{"theme":"dark"}`, `{"claudeAiOauth":{"t":"ok"}}`, "ok-tool", "HOME=" + os.Getenv("HOME")} {
		if !strings.Contains(out, want) {
			t.Fatalf("sandbox missing %q:\n%s", want, out)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(home, "plain")); string(got) != "secret" {
		t.Errorf("host plain modified: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(home, ".local/bin/tool")); string(got) != "ok-tool" {
		t.Errorf("host .local/bin/tool modified: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "w")); string(got) != "yes\n" {
		t.Errorf("workspace w: %q", got)
	}
	if fileExists(filepath.Join(home, ".claude/scratch")) {
		t.Error("host ~/.claude was mutated by sandbox run")
	}
}

func TestBaselineWorkspace(t *testing.T) {
	fixture := filepath.Join(baselineDir(), "fixture")
	codex := baselineAgent{Name: "codex", Skills: ".agents/skills", Commands: ".opencode/commands",
		Config: func(url string) (string, string) { return "cfg.json", `{"url":"` + url + `"}` }}

	fullDir := t.TempDir()
	if err := workspace(t.Context(), fixture, fullDir, codex, setupFull, "http://rec/mcp"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		".agents/skills/maku-handoff/SKILL.md",
		".opencode/commands/maku.md",
		"cfg.json",
		"internal/auth/login_test.go",
	} {
		if !fileExists(filepath.Join(fullDir, p)) {
			t.Errorf("setupFull missing %s", p)
		}
	}
	out, err := exec.CommandContext(t.Context(), "git", "-C", fullDir, "remote", "get-url", "origin").Output()
	if err != nil || strings.TrimSpace(string(out)) != "https://github.com/acme/shop.git" {
		t.Fatalf("origin remote: %v %q", err, out)
	}

	mcpDir := t.TempDir()
	if err := workspace(t.Context(), fixture, mcpDir, codex, setupMCP, "http://rec/mcp"); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(mcpDir, ".agents/skills/maku-handoff/SKILL.md")) || fileExists(filepath.Join(mcpDir, ".opencode/commands/maku.md")) {
		t.Error("setupMCP installed skill or command")
	}
}

func TestBaselineLaunch(t *testing.T) {
	openOut := func(t *testing.T) *os.File {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(t.TempDir(), "out.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	t.Run("exit zero", func(t *testing.T) {
		ended, err := launch(t.Context(), []string{"true"}, openOut(t), make(chan struct{}), 5*time.Second)
		if err != nil || !ended {
			t.Fatalf("ended=%v err=%v", ended, err)
		}
	})
	t.Run("exit non-zero", func(t *testing.T) {
		ended, err := launch(t.Context(), []string{"false"}, openOut(t), make(chan struct{}), 5*time.Second)
		if err != nil || ended {
			t.Fatalf("ended=%v err=%v", ended, err)
		}
	})
	t.Run("stop closes", func(t *testing.T) {
		stop := make(chan struct{})
		close(stop)
		start := time.Now()
		ended, err := launch(t.Context(), []string{"sleep", "30"}, openOut(t), stop, 10*time.Second)
		if err != nil || ended || time.Since(start) > 5*time.Second {
			t.Fatalf("ended=%v err=%v elapsed=%s", ended, err, time.Since(start))
		}
	})
	t.Run("limit timeout", func(t *testing.T) {
		ended, err := launch(t.Context(), []string{"sleep", "30"}, openOut(t), make(chan struct{}), 150*time.Millisecond)
		if err != nil || ended {
			t.Fatalf("ended=%v err=%v", ended, err)
		}
	})
	t.Run("parent ctx cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		go func() { time.Sleep(100 * time.Millisecond); cancel() }()
		ended, err := launch(ctx, []string{"sleep", "30"}, openOut(t), make(chan struct{}), 10*time.Second)
		if !errors.Is(err, context.Canceled) || ended {
			t.Fatalf("ended=%v err=%v, want context.Canceled", ended, err)
		}
	})
}
