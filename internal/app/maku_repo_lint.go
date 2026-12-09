// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/factory/upkeep"
	"github.com/Smana/maku/internal/maku"
)

// repoLint runs `maku repo lint [--base REF] [--json] [DIR]`: offline validation of every factory
// file under DIR (default "."). Exit 0 when clean, 1 on findings, 2 on usage or I/O errors.
func (r Maku) repoLint(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("repo lint", flag.ContinueOnError)
	baseRef := fs.String("base", "", "git ref to compare against for blast-radius changes")
	asJSON := fs.Bool("json", false, "output findings and changes as JSON")
	pos, err := flags(fs, args)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: err}
	}
	if len(pos) > 1 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo lint: at most one DIR is accepted\n%s", makuUsage)}
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", dir)
		}
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo lint: %w", err)}
	}

	files, err := repofiles.CollectDir(dir)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo lint: %w", err)}
	}

	var baseFiles map[string][]byte
	if *baseRef != "" {
		baseFiles, err = collectGitRef(ctx, dir, *baseRef)
		if err != nil {
			return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo lint: --base %s: %w", *baseRef, err)}
		}
	}

	findings := repofiles.Lint(files, baseFiles)
	var changes []repofiles.Change
	if *baseRef != "" {
		changes = repofiles.Diff(baseFiles, files)
	}

	if *asJSON {
		out := struct {
			Findings []repofiles.Finding `json:"findings"`
			Changes  []repofiles.Change  `json:"changes,omitempty"`
		}{
			Findings: findings,
			Changes:  changes,
		}
		if out.Findings == nil {
			out.Findings = []repofiles.Finding{}
		}
		enc := json.NewEncoder(r.Out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		for _, f := range findings {
			loc := f.Path
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.Path, f.Line)
			}
			if _, err := fmt.Fprintf(r.Out, "%s: [%s] %s\n", loc, f.Code, f.Message); err != nil {
				return err
			}
		}
		for _, c := range changes {
			if _, err := fmt.Fprintf(r.Out, "change: %s: [%s] %s\n", c.Path, c.Kind, c.Message); err != nil {
				return err
			}
		}
		if len(findings) == 0 && len(changes) == 0 {
			if len(files) == 0 {
				if _, err := fmt.Fprintln(r.Out, "ok: no factory files found"); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(r.Out, "ok: %d factory file(s) clean\n", len(files)); err != nil {
					return err
				}
			}
		}
	}

	if len(findings) > 0 {
		return &maku.ExitError{Code: 1, Err: fmt.Errorf("repo lint: %d finding(s)", len(findings))}
	}
	return nil
}

// collectGitRef reads all factory files committed at ref in the git repository at dir.
func collectGitRef(ctx context.Context, dir, ref string) (map[string][]byte, error) {
	if _, err := gitOutput(ctx, dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}"); err != nil {
		return nil, fmt.Errorf("not a commit: %w", err)
	}
	ls, err := gitOutput(ctx, dir, "ls-tree", "-r", "--name-only", ref, "--",
		repofiles.FencePath,
		repofiles.ChecksPath,
		strings.TrimSuffix(steering.Dir, "/"),
		strings.TrimSuffix(upkeep.PromptDir, "/"),
	)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, line := range strings.Split(strings.TrimSpace(string(ls)), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || !repofiles.IsFactoryPath(p) {
			continue
		}
		body, err := gitOutput(ctx, dir, "show", ref+":"+p)
		if err != nil {
			return nil, fmt.Errorf("read %s at %s: %w", p, ref, err)
		}
		files[p] = body
	}
	return files, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", full...) //nolint:gosec // git args are validated repo paths and rev-parse'd ref
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, maku.OneLine(stderr.String()))
	}
	return stdout.Bytes(), nil
}
