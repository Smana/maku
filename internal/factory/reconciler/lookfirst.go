// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/issuebody"
	"github.com/Smana/maku/internal/factory/narrate"
)

// lookFirstFiles is how many files one line of the block names.
const lookFirstFiles = 5

// knownRootFiles are extensionless repository-root files treated as valid scope paths rather than prose.
var knownRootFiles = []string{
	"Makefile", "Dockerfile", "Taskfile", "Containerfile", "Jenkinsfile", "Vagrantfile",
	"Tiltfile", "Brewfile", "Procfile", "Justfile", "Gemfile", "Rakefile",
	"CODEOWNERS", "LICENSE", "README",
}

type lookFirstEntry struct {
	head  string
	lines []string
}

type lookFirstCache struct {
	mu    sync.Mutex
	items map[string]lookFirstEntry
}

func (c *lookFirstCache) get(task, head string) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[task]
	if !ok || e.head != head {
		return nil, false
	}
	return slices.Clone(e.lines), true
}

func (c *lookFirstCache) set(task, head string, lines []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]lookFirstEntry{}
	}
	c.items[task] = lookFirstEntry{head: head, lines: slices.Clone(lines)}
}

func (c *lookFirstCache) forget(task string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, task)
}

// lookFirst is what the hand-off of an agent's pull request says about its diff, nil when there
// is nothing to say. stats are the changed files; unread, they are listed here. It never fails a
// hand-off: a diff or a declaration that cannot be read says nothing.
func (r *Reconciler) lookFirst(ctx context.Context, t *v1alpha1.Task, number int, stats []forge.FileStat, read bool) []string {
	if !read {
		var err error
		if stats, err = r.listedFiles(ctx, number); err != nil {
			r.log().Warn("pull request files unreadable: the hand-off says nothing about them", "task.id", t.Name, "pr", number, "err", err)
			return nil
		}
	}
	tests, err := r.testPaths(ctx, t)
	if err != nil {
		tests = nil // the common names below still tell a test
	}
	return lookFirstLines(stats, issuebody.ParseScope(t.Spec.Text), tests)
}

// withLookFirst adds block under the hand-off's own words.
func withLookFirst(ev narrate.Event, block string) narrate.Event {
	if block != "" {
		ev.Body += "\n\n" + block
	}
	return ev
}

func formatLookFirst(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "**Where to look first**\n\n- " + strings.Join(lines, "\n- ")
}

func lookFirstBlock(stats []forge.FileStat, scope issuebody.IssueScope, tests []string) string {
	return formatLookFirst(lookFirstLines(stats, scope, tests))
}

// lookFirstLines is the bounded plain-text list for one diff: only what the file list proves, never a guess.
func lookFirstLines(stats []forge.FileStat, scope issuebody.IssueScope, tests []string) []string {
	var lines []string
	paths := make([]string, 0, len(stats))
	for _, f := range stats {
		paths = append(paths, f.Path)
	}
	if len(scope.Touches) > 0 && !slices.ContainsFunc(scope.Touches, func(s string) bool { return !scopePath(s) }) {
		outside := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return inScope(scope.Touches, p) })
		if len(outside) > 0 {
			lines = append(lines, fileListLine("Outside the issue's scope: ", outside))
		}
	}
	if left := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !inScope(scope.Leave, p) }); len(left) > 0 {
		lines = append(lines, fileListLine("In a path the issue says to leave alone: ", left))
	}
	isTest := func(p string) bool {
		if len(tests) > 0 {
			return underPath(p, tests)
		}
		return testName(p)
	}
	isCode := func(p string) bool { return !config.ProsePath(p) && codeName(p) && !isTest(p) }
	if slices.ContainsFunc(paths, isCode) && !slices.ContainsFunc(paths, isTest) {
		lines = append(lines, "Code changed and no test did")
	}
	own := slices.DeleteFunc(slices.Clone(stats), func(f forge.FileStat) bool { return machineWritten(f.Path) || f.Additions+f.Deletions == 0 })
	if len(own) > 1 {
		f := slices.MaxFunc(own, func(a, b forge.FileStat) int { return cmp.Compare(a.Additions+a.Deletions, b.Additions+b.Deletions) })
		lines = append(lines, clampLine(fmt.Sprintf("Largest change: %s (+%d −%d)", codeSpan(f.Path), f.Additions, f.Deletions)))
	}
	return lines
}

// scopePath: a scope entry is a path, a pattern, or a known extensionless root file — not words such as "the login page".
func scopePath(s string) bool {
	s = strings.Trim(s, "`")
	return s != "" && !strings.ContainsAny(s, " \t") &&
		(strings.ContainsAny(s, "/.*") || slices.Contains(knownRootFiles, s))
}

// inScope: file is one of the entries that are paths, or below one.
func inScope(entries []string, file string) bool {
	return slices.ContainsFunc(entries, func(s string) bool {
		s = strings.Trim(s, "`")
		return scopePath(s) && (globMatch(s, file) || globMatch(strings.TrimSuffix(s, "/")+"/**", file))
	})
}

// testName: the common names of a test file, for a repository that declares no tests.paths.
func testName(p string) bool {
	base := path.Base(p)
	stem := strings.TrimSuffix(base, path.Ext(base))
	for _, dir := range strings.Split(path.Dir(p), "/") {
		if slices.Contains([]string{"test", "tests", "__tests__", "testdata", "spec"}, dir) {
			return true
		}
	}
	return strings.HasPrefix(base, "test_") || slices.ContainsFunc([]string{"_test", ".test", ".spec", "_spec", "Test", "Tests"},
		func(s string) bool { return strings.HasSuffix(stem, s) })
}

// codeExts are the files a test is expected beside; configuration and manifests are not among them.
var codeExts = []string{".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".rs", ".java", ".kt", ".rb", ".php", ".cs", ".c", ".cc", ".cpp", ".swift", ".scala", ".sh"}

func codeName(p string) bool { return slices.Contains(codeExts, path.Ext(p)) && !machineWritten(p) }

// machineWritten: a lock file, vendored code, or a generated or built file by its usual name.
func machineWritten(p string) bool {
	base := path.Base(p)
	if slices.Contains([]string{"go.sum", "package-lock.json", "pnpm-lock.yaml", "npm-shrinkwrap.json", "bun.lockb"}, base) || strings.HasSuffix(base, ".lock") ||
		strings.HasPrefix(base, "zz_generated") || strings.Contains(base, ".pb.") || strings.Contains(base, ".gen.") || strings.Contains(base, ".min.") {
		return true
	}
	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(d string) bool { return slices.Contains([]string{"vendor", "node_modules", "dist"}, d) })
}

// fileListLine names at most lookFirstFiles files while staying within envelope.MaxLookFirstBytes,
// counting the rest as "and N more".
func fileListLine(prefix string, paths []string) string {
	limit := min(len(paths), lookFirstFiles)
	for n := limit; n >= 1; n-- {
		out := make([]string, 0, n)
		for _, p := range paths[:n] {
			out = append(out, codeSpan(p))
		}
		s := prefix + strings.Join(out, ", ")
		if more := len(paths) - n; more > 0 {
			s += fmt.Sprintf(" and %d more", more)
		}
		if len(s) <= envelope.MaxLookFirstBytes || n == 1 {
			return clampLine(s)
		}
	}
	return ""
}

func clampLine(s string) string {
	const ellipsis = "…"
	if len(s) <= envelope.MaxLookFirstBytes {
		return s
	}
	return strings.TrimRight(cut(s, envelope.MaxLookFirstBytes-len(ellipsis)), "` ") + ellipsis
}

// codeSpan is a file name as code: a name cannot close the span, so it cannot write Markdown.
func codeSpan(p string) string {
	return "`" + strings.Join(strings.Fields(strings.ReplaceAll(p, "`", "'")), " ") + "`"
}
