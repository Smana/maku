// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/maku"
)

func TestMakuRepoLint(t *testing.T) {
	writeFile := func(t *testing.T, dir, rel, body string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("clean directory exits 0", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, ".github/agent-factory.yaml", "factory: prod-0\n")
		writeFile(t, dir, ".github/agent-checks.yaml", "version: 1\nsteps:\n  - {name: build, run: go build ./..., ci: check}\n")

		var out bytes.Buffer
		err := (Maku{Out: &out}).Run(t.Context(), []string{"repo", "lint", dir})
		if err != nil {
			t.Fatalf("unexpected error: %v (out=%s)", err, out.String())
		}
		if !strings.Contains(out.String(), "ok: 2 factory file(s) clean") {
			t.Fatalf("out = %q, want clean summary", out.String())
		}
	})

	t.Run("invalid files exit 1 and json output", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, ".github/agent-factory.yaml", "factory: BAD_NAME\n")

		var out bytes.Buffer
		err := (Maku{Out: &out}).Run(t.Context(), []string{"repo", "lint", "--json", dir})
		var exitErr *maku.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("err = %v, want ExitError code 1", err)
		}
		var payload struct {
			Findings []repofiles.Finding `json:"findings"`
		}
		if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal json: %v (raw=%s)", err, out.String())
		}
		if len(payload.Findings) != 1 || payload.Findings[0].Code != repofiles.CodeFenceInvalid {
			t.Fatalf("findings = %+v, want 1 fence_invalid", payload.Findings)
		}
	})

	t.Run("usage errors exit 2", func(t *testing.T) {
		for name, args := range map[string][]string{
			"too many args":    {"repo", "lint", "a", "b"},
			"missing dir":      {"repo", "lint", filepath.Join(t.TempDir(), "nope")},
			"unknown flag":     {"repo", "lint", "--bogus"},
			"invalid base ref": {"repo", "lint", "--base", "does-not-exist", t.TempDir()},
		} {
			t.Run(name, func(t *testing.T) {
				var out bytes.Buffer
				err := (Maku{Out: &out}).Run(t.Context(), args)
				var exitErr *maku.ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != 2 {
					t.Fatalf("err = %v, want ExitError code 2", err)
				}
			})
		}
	})

	t.Run("base ref reports blast-radius changes", func(t *testing.T) {
		dir := t.TempDir()
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.test",
				"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.test",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		runGit("init", "-q")
		writeFile(t, dir, ".github/agent-factory.yaml", "factory: alpha\n")
		writeFile(t, dir, ".github/agent-checks.yaml", "version: 1\ndefinedBy: [mise.toml]\nsteps:\n  - {name: build, run: go build ./..., ci: check}\n  - {name: lint, run: task lint, ci: check}\n")
		writeFile(t, dir, ".github/agent-factory/steering/go.md", "## Verify\n- go test\n")
		runGit("add", ".")
		runGit("commit", "-q", "-m", "base")

		// Modify working tree: move ownership, remove lint step, widen definedBy, remove steering.
		writeFile(t, dir, ".github/agent-factory.yaml", "factory: beta\n")
		writeFile(t, dir, ".github/agent-checks.yaml", "version: 1\ndefinedBy: [mise.toml, go.mod]\nsteps:\n  - {name: build, run: go build ./..., ci: check}\n")
		if err := os.Remove(filepath.Join(dir, ".github/agent-factory/steering/go.md")); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		err := (Maku{Out: &out}).Run(t.Context(), []string{"repo", "lint", "--base", "HEAD", dir})
		if err != nil {
			t.Fatalf("unexpected error: %v (out=%s)", err, out.String())
		}
		text := out.String()
		for _, want := range []string{"ownership_moved", "steering_removed", "checks_step_removed", "defined_by_widened"} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q:\n%s", want, text)
			}
		}
	})
}
