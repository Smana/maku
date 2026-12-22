// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/install"
	"github.com/Smana/maku/internal/maku"
)

// migrateBranch is the branch repo migrate opens its pull request from.
const migrateBranch = "maku/move-config"

// protectors are the files outside Maku's own that may name its paths to protect them. A line that
// names an old path protects nothing once the file has moved.
var protectors = []string{".policy.yml", "CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS"}

// oldName matches the old file or directory, plain or escaped in a regular expression.
var oldName = regexp.MustCompile(`\.github/agent-factory(/|\\?\.yaml|$)`)

// treeEntry is one entry of a GitHub git tree. SHA is nil to delete path in a tree being created.
type treeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
}

// repoMigrate runs `maku repo migrate owner/name`: one pull request, by the developer, of one commit
// that moves .github/agent-factory.yaml and .github/agent-factory/ to their current names. The
// commit points at the same blobs, so no content can change. A person merges it.
func (r Maku) repoMigrate(ctx context.Context, args []string) error {
	pos, err := flags(flag.NewFlagSet("repo migrate", flag.ContinueOnError), args)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: err}
	}
	if len(pos) != 1 || !install.ValidRepository(pos[0]) {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo migrate: one owner/name is required\n%s", makuUsage)}
	}
	repo := pos[0]
	g, err := r.readRepo(ctx, repo)
	if err != nil {
		return err
	}
	var tip struct {
		Commit struct {
			SHA    string `json:"sha"`
			Commit struct {
				Tree struct {
					SHA string `json:"sha"`
				} `json:"tree"`
			} `json:"commit"`
		} `json:"commit"`
	}
	if err := r.ghJSON(ctx, "repos/"+repo+"/branches/"+g.DefaultBranch, &tip); err != nil {
		return err
	}
	root := tip.Commit.Commit.Tree.SHA
	files, err := r.dotGitHub(ctx, repo, root)
	if err != nil {
		return err
	}
	moves, err := movesOf(files)
	if err != nil {
		return err
	}
	if len(moves) == 0 {
		_, err := fmt.Fprintf(r.Out, "%s has nothing under an old name: nothing to move\n", repo)
		return err
	}
	stale := r.staleProtection(ctx, repo, g.DefaultBranch)

	var made struct {
		SHA string `json:"sha"`
	}
	post := func(path string, body any) error {
		out, err := r.ghPost(ctx, "repos/"+repo+"/"+path, body)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(out), &made)
	}
	if err := post("git/trees", map[string]any{"base_tree": root, "tree": moves}); err != nil {
		return err
	}
	title := "chore: move Maku's configuration to .github/maku.yaml"
	if err := post("git/commits", map[string]any{"message": title, "tree": made.SHA, "parents": []string{tip.Commit.SHA}}); err != nil {
		return err
	}
	if _, err := r.ghPost(ctx, "repos/"+repo+"/git/refs", map[string]any{"ref": "refs/heads/" + migrateBranch, "sha": made.SHA}); err != nil {
		return fmt.Errorf("create the branch %s (delete a leftover one first): %w", migrateBranch, err)
	}
	url, err := r.capture(ctx, []string{"gh", "pr", "create", "--repo", repo, "--base", g.DefaultBranch,
		"--head", migrateBranch, "--title", title, "--body", migrateBody(moves, stale)})
	if err != nil {
		return err
	}
	for _, s := range stale {
		if _, err := fmt.Fprintf(r.Out, "WARN  %s\n", s); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(r.Out, strings.TrimSpace(url))
	return err
}

// dotGitHub is every file under .github/ in the tree root, by repository path. .github/ is read as
// its own tree: the listing of a whole repository may be truncated.
func (r Maku) dotGitHub(ctx context.Context, repo, root string) (map[string]treeEntry, error) {
	type tree struct {
		Tree      []treeEntry `json:"tree"`
		Truncated bool        `json:"truncated"`
	}
	var top, sub tree
	if err := r.ghJSON(ctx, "repos/"+repo+"/git/trees/"+root, &top); err != nil {
		return nil, err
	}
	files := map[string]treeEntry{}
	for _, e := range top.Tree {
		if e.Path != ".github" || e.Type != "tree" || e.SHA == nil {
			continue
		}
		if err := r.ghJSON(ctx, "repos/"+repo+"/git/trees/"+*e.SHA+"?recursive=1", &sub); err != nil {
			return nil, err
		}
	}
	if top.Truncated || sub.Truncated {
		return nil, errors.New("repo migrate: GitHub cut the listing of .github/ short: move the files with git mv")
	}
	for _, e := range sub.Tree {
		if e.Type != "tree" {
			e.Path = ".github/" + e.Path
			files[e.Path] = e
		}
	}
	return files, nil
}

// movesOf is the tree change that moves every file under an old name to its current one, the same
// blob and mode. A file already under both names is refused: a person decides which one is kept.
func movesOf(files map[string]treeEntry) ([]treeEntry, error) {
	var out []treeEntry
	for _, p := range slices.Sorted(maps.Keys(files)) {
		cur := repopath.Current(p)
		if cur == p {
			continue
		}
		if _, both := files[cur]; both {
			return nil, &maku.ExitError{Code: 1, Err: fmt.Errorf("repo migrate: %w", repopath.Both(cur))}
		}
		e := files[p]
		out = append(out, treeEntry{Path: cur, Mode: e.Mode, Type: e.Type, SHA: e.SHA}, treeEntry{Path: p, Mode: e.Mode, Type: e.Type})
	}
	return out, nil
}

// staleProtection are the lines outside the moved files' names that still name an old path: the
// repository's code owners, its policy-bot rules, and the ownership file's own patterns. Reading
// them is best effort; one not readable is said.
func (r Maku) staleProtection(ctx context.Context, repo, branch string) []string {
	var out []string
	for _, p := range append([]string{repopath.OldFile}, protectors...) {
		var f struct {
			Content string `json:"content"`
		}
		code, body, err := r.gh()(ctx, "repos/"+repo+"/contents/"+p+"?ref="+branch)
		if err == nil && code == 404 {
			continue
		}
		raw := []byte(nil)
		if err == nil && code == 200 && json.Unmarshal(body, &f) == nil {
			raw, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
		}
		if err != nil || code != 200 {
			out = append(out, p+" was not read: check it for .github/agent-factory by hand")
			continue
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if oldName.MatchString(line) {
				out = append(out, fmt.Sprintf("%s:%d names the old path: %s", p, i+1, maku.OneLine(line)))
			}
		}
	}
	return out
}

func migrateBody(moves []treeEntry, stale []string) string {
	var b strings.Builder
	b.WriteString("Maku reads its configuration under `.github/maku.yaml` and `.github/maku/`; the old names are read until v0.80.\n\nThis moves, without changing a byte:\n\n")
	for i := 0; i+1 < len(moves); i += 2 {
		fmt.Fprintf(&b, "- `%s` to `%s`\n", moves[i+1].Path, moves[i].Path)
	}
	if len(stale) > 0 {
		b.WriteString("\n**These lines name an old path and match nothing after the merge. Update them on this branch first:**\n\n")
		for _, s := range stale {
			fmt.Fprintf(&b, "- [ ] %s\n", s)
		}
	}
	b.WriteString("\nOpened by `maku repo migrate`. A maintainer merges it: no agent may.\n")
	return b.String()
}

// ghPost sends body as JSON with the developer's gh, through a file: a body is never on argv.
func (r Maku) ghPost(ctx context.Context, path string, body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "maku-*.json")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(raw); err != nil {
		return "", errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return r.capture(ctx, []string{"gh", "api", "--method", "POST", path, "--input", f.Name()})
}
