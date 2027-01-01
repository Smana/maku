// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/version"
)

// baselineAgent is one coding agent as the baseline runs it.
type baselineAgent struct {
	Name, Model string
	// Skills and Commands are the project directories maku setup writes the skill and the /maku
	// command to; "" for none. Claude Code reads the skill over MCP, as a direct setup leaves it.
	Skills, Commands string
	// Config is the project file that registers the recorder; "" when Argv does it.
	Config func(url string) (name, body string)
	Argv   func(model, url, prompt string) []string
	// Probe lists the MCP servers the agent sees, without a model call; nil for none.
	Probe func(url string) []string
}

func baselineAgents() []baselineAgent {
	codexMCP := func(url string) []string { return []string{"-c", fmt.Sprintf("mcp_servers.maku.url=%q", url)} }
	return []baselineAgent{
		{Name: "claude", Model: "claude-sonnet-5-6", Skills: ".claude/skills", Commands: ".claude/commands",
			Config: func(url string) (string, string) {
				return "mcp.json", fmt.Sprintf(`{"mcpServers":{"maku":{"type":"http","url":%q}}}`, url)
			},
			Argv: func(model, _, prompt string) []string {
				return []string{"claude", "-p", prompt, "--model", model, "--mcp-config", "mcp.json", "--strict-mcp-config",
					"--setting-sources", "project", "--permission-mode", "acceptEdits",
					"--allowedTools", "Skill,mcp__maku,Bash(git remote:*),Bash(git status:*),Bash(git log:*),Bash(git diff:*)",
					"--output-format", "stream-json", "--verbose", "--no-session-persistence"}
			}},
		{Name: "codex", Model: os.Getenv("BASELINE_CODEX_MODEL"), Skills: ".agents/skills",
			Argv: func(model, url, prompt string) []string {
				// The outer sandbox is the boundary: Codex's own cannot nest in it.
				return slices.Concat([]string{"codex", "exec", "--json", "--ephemeral", "--ignore-user-config",
					"--dangerously-bypass-approvals-and-sandbox", "-m", model}, codexMCP(url), []string{prompt})
			},
			Probe: func(url string) []string {
				return slices.Concat([]string{"codex", "mcp", "list", "--json"}, codexMCP(url))
			}},
		{Name: "opencode", Model: "kimi-code-plan-global/k3.1-pro#high", Skills: ".agents/skills", Commands: ".opencode/commands",
			Config: func(url string) (string, string) {
				return "opencode.json", fmt.Sprintf(`{"mcp":{"servers":{"maku":{"type":"remote","url":%q,"codemode":false}}}}`, url)
			},
			Argv: func(model, _, prompt string) []string {
				return []string{"opencode", "run", "--standalone", "--auto", "--archived", "--format", "json", "--model", model, prompt}
			},
			// opencode mcp list leaves a project's servers out; debug config names every source it read.
			Probe: func(string) []string { return []string{"opencode", "debug", "config", "--standalone"} }},
	}
}

// allowedHomeDirs are the only host directories under home bound read-only into a run's private
// home: the mise toolchains and local binaries the agents run from. Everything else in home (real
// Maku tokens, SSH/GitHub/cloud keys, skills, plugins, live SQLite databases) is absent.
var allowedHomeDirs = []string{
	".local/share/mise",
	".local/state/mise",
	".config/mise",
	".cache/mise",
	".local/bin",
}

// sandboxed is argv in a private view of this machine: the root is read-only, home is replaced by
// runHome (an ephemeral per-run directory containing only that agent's stripped auth), only the
// allowlisted runtime directories are bound read-only back into home, and dir is writable. HOME
// keeps its real value so mise shims resolve normally.
func sandboxed(home, dir, runHome string, argv []string) []string {
	out := []string{"bwrap", "--die-with-parent", "--unshare-pid", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/tmp", "--tmpfs", "/run/user", "--bind", runHome, home}
	for _, rel := range allowedHomeDirs {
		if p := filepath.Join(home, rel); dirExists(p) {
			out = append(out, "--ro-bind", p, p)
		}
	}
	return slices.Concat(out, []string{"--bind", dir, dir, "--chdir", dir, "--"}, argv)
}

func dirExists(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && !fi.IsDir() }

// requireBwrap skips t when bwrap is missing or unprivileged user namespaces are blocked (e.g.
// restricted containers or Ubuntu AppArmor profiles in CI).
func requireBwrap(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed")
	}
	if out, err := exec.CommandContext(t.Context(), "bwrap", "--unshare-pid", "--ro-bind", "/", "/", "--", "true").CombinedOutput(); err != nil {
		t.Skipf("bwrap cannot run in this environment: %v (%s)", err, strings.TrimSpace(string(out)))
	}
}

// baselineEnv keeps only the non-secret runtime environment an agent needs, and disables global
// git config and claude.ai remote MCP connectors.
func baselineEnv(env []string) []string {
	out := make([]string, 0, len(env)+4)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "HOME", k == "PATH", k == "USER", k == "LOGNAME", k == "SHELL", k == "TERM", k == "LANG",
			k == "GOPATH", k == "GOBIN", k == "GOROOT", k == "GOCACHE", k == "GOMODCACHE", k == "XDG_DATA_DIRS",
			strings.HasPrefix(k, "LC_"), strings.HasPrefix(k, "MISE_"):
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"ENABLE_CLAUDEAI_MCP_SERVERS=false",
	)
}

// sandboxState prepares read-only stripped auth templates in state once per campaign so each run
// gets a clean copy without ever reading live host configs, backups, or other MCP credentials.
func sandboxState(ctx context.Context, home, state string, agents []baselineAgent) error {
	if err := stripJSONFile(filepath.Join(home, ".claude.json"), filepath.Join(state, "claude.json"), func(k string) bool {
		return k == "mcpServers" || k == "projects" || k == "claudeAiMcpEverConnected" ||
			k == "githubRepoPaths" || strings.HasPrefix(k, "remoteControl")
	}); err != nil {
		return err
	}
	if err := stripJSONFile(filepath.Join(home, ".claude", ".credentials.json"), filepath.Join(state, "claude-credentials.json"), func(k string) bool {
		return k == "mcpOAuth"
	}); err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json")); err == nil {
		if err := os.WriteFile(filepath.Join(state, "codex-auth.json"), b, 0o600); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, a := range agents {
		if a.Name == "opencode" {
			if err := seedOpencodeAuth(ctx, home, state, a.Model); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

// stripJSONFile copies a JSON object from src to dst without keys for which drop returns true.
// Missing src is ignored.
func stripJSONFile(src, dst string, drop func(key string) bool) error {
	b, err := os.ReadFile(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	for k := range m {
		if drop(k) {
			delete(m, k)
		}
	}
	b, err = json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}

// seedOpencodeAuth exports only OpenCode's configured model provider from the host store and
// imports it into a clean isolated opencode.db under state/opencode-share, leaving real MCP OAuth
// credentials and session history behind.
func seedOpencodeAuth(ctx context.Context, home, state, model string) error {
	if !fileExists(filepath.Join(home, ".local", "share", "opencode", "opencode.db")) {
		return nil
	}
	provider, _, ok := strings.Cut(model, "/")
	if !ok || provider == "" {
		return nil
	}
	if _, err := exec.LookPath("opencode"); err != nil {
		return nil
	}
	expCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	expCmd := exec.CommandContext(expCtx, "opencode", "auth", "export", "--standalone", provider)
	exported, err := expCmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("opencode auth export %s: %w: %s", provider, err, bytesTrim(ee.Stderr))
		}
		return fmt.Errorf("opencode auth export %s: %w", provider, err)
	}
	tmpFile := filepath.Join(state, "opencode-export.json")
	if err := os.WriteFile(tmpFile, exported, 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmpFile) }()

	seedHome, err := os.MkdirTemp(state, "opencode-seed-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(seedHome) }()
	for _, rel := range []string{".local/share/opencode", ".local/state/opencode", ".cache/opencode"} {
		if err := os.MkdirAll(filepath.Join(seedHome, rel), 0o700); err != nil {
			return err
		}
	}
	impDir := filepath.Join(state, "opencode-imp")
	if err := os.MkdirAll(impDir, 0o700); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(impDir) }()
	impFile := filepath.Join(impDir, "export.json")
	if err := os.WriteFile(impFile, exported, 0o600); err != nil {
		return err
	}
	argv := sandboxed(home, impDir, seedHome, []string{"opencode", "auth", "import", "--standalone", impFile})
	impCmd := exec.CommandContext(expCtx, argv[0], argv[1:]...)
	impCmd.Env = baselineEnv(os.Environ())
	if out, err := impCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("opencode auth import %s: %w: %s", provider, err, bytesTrim(out))
	}
	return os.Rename(filepath.Join(seedHome, ".local", "share", "opencode"), filepath.Join(state, "opencode-share"))
}

func bytesTrim(b []byte) string { return strings.TrimSpace(string(b)) }

// prepareRunHome populates a fresh per-run home directory with only the stripped auth needed by a.
func prepareRunHome(state, runHome string, a baselineAgent) error {
	copyFile := func(src, dst string) error {
		b, err := os.ReadFile(src)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	}
	switch a.Name {
	case "claude":
		if err := copyFile(filepath.Join(state, "claude.json"), filepath.Join(runHome, ".claude.json")); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(state, "claude-credentials.json"), filepath.Join(runHome, ".claude", ".credentials.json")); err != nil {
			return err
		}
	case "codex":
		if err := os.MkdirAll(filepath.Join(runHome, ".codex"), 0o700); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(state, "codex-auth.json"), filepath.Join(runHome, ".codex", "auth.json")); err != nil {
			return err
		}
	case "opencode":
		for _, rel := range []string{".local/share/opencode", ".local/state/opencode", ".cache/opencode"} {
			if err := os.MkdirAll(filepath.Join(runHome, rel), 0o700); err != nil {
				return err
			}
		}
		if src := filepath.Join(state, "opencode-share"); dirExists(src) {
			if err := os.CopyFS(filepath.Join(runHome, ".local", "share", "opencode"), os.DirFS(src)); err != nil {
				return err
			}
		}
	}
	return nil
}

// workspace makes dir the repository a run works in: the fixture, committed, with what maku setup
// would have written for the agent.
func workspace(ctx context.Context, fixture, dir string, a baselineAgent, setup, url string) error {
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		return err
	}
	if setup == setupFull && a.Skills != "" {
		if _, err := skill.Install(filepath.Join(dir, a.Skills), version.Version); err != nil {
			return err
		}
	}
	if setup == setupFull && a.Commands != "" {
		if _, err := skill.InstallCommand(filepath.Join(dir, a.Commands)); err != nil {
			return err
		}
	}
	if a.Config != nil {
		name, body := a.Config(url)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"remote", "add", "origin", "https://github.com/acme/shop.git"}, {"add", "-A"},
		{"-c", "user.name=Dev", "-c", "user.email=dev@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "shop"}} {
		if out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}
	return nil
}

// launch runs argv sandboxed until it ends, stop closes or limit passes. ended is whether it exited
// 0 by itself. On stop, it allows a brief grace window for stdout to flush before sending SIGTERM.
func launch(ctx context.Context, argv []string, out *os.File, stop <-chan struct{}, limit time.Duration) (ended bool, err error) {
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = baselineEnv(os.Environ()), out, out, 3*time.Second
	if err := cmd.Start(); err != nil {
		return false, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return err == nil, nil
	case <-stop:
		grace := time.NewTimer(300 * time.Millisecond)
		select {
		case err := <-done:
			grace.Stop()
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return err == nil, nil
		case <-grace.C:
		}
		cancel() // terminating bwrap ends every process of the run (--die-with-parent, --unshare-pid)
		<-done
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, nil
	}
}
