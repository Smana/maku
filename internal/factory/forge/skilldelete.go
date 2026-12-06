// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/skills"
)

// skillsRoot is where a repository keeps its agent skills.
const skillsRoot = ".agents/skills/"

// maxSkillDeleteFiles caps how many files one skill removal may delete.
const maxSkillDeleteFiles = 500

// skillDeletePaths checks that every path is a clean, repository-relative file under one
// .agents/skills/<name>/ directory whose name passes skills.ValidName. The name is untrusted, so
// this runs before any request; a tree entry deleted by path never follows a symlink.
func skillDeletePaths(paths []string) error {
	if len(paths) == 0 {
		return errors.New("forge: delete files: no path")
	}
	if len(paths) > maxSkillDeleteFiles {
		return fmt.Errorf("forge: delete files: %d paths, over the cap of %d", len(paths), maxSkillDeleteFiles)
	}
	var dir string
	for _, p := range paths {
		rest, ok := strings.CutPrefix(p, skillsRoot)
		if !ok || path.Clean(p) != p {
			return fmt.Errorf("forge: delete files: %q is not under %s", p, skillsRoot)
		}
		name, file, ok := strings.Cut(rest, "/")
		if !ok || file == "" || !skills.ValidName(name) {
			return fmt.Errorf("forge: delete files: %q is not a file of a valid skill directory", p)
		}
		if dir != "" && dir != name {
			return errors.New("forge: delete files: paths span more than one skill")
		}
		dir = name
	}
	return nil
}

// DeleteFiles writes one commit on top of base (a 40-hex commit) whose tree is base's without
// paths, through the Git data API, and returns its sha. Every path must be a file under one
// .agents/skills/<name>/ directory (at most maxSkillDeleteFiles). It moves no ref: the caller
// points a new branch at it, so a failure leaves nothing half-written on any branch.
func (g *GitHub) DeleteFiles(ctx context.Context, base string, paths []string, message string) (string, error) {
	if !commitSHA.MatchString(base) {
		return "", fmt.Errorf("forge: delete files: %q is not a 40-hex commit", base)
	}
	if err := skillDeletePaths(paths); err != nil {
		return "", err
	}
	parent, _, err := g.rest.Git.GetCommit(ctx, g.owner, g.name, base)
	g.mark(err)
	if err != nil {
		return "", wrap("read commit "+base, err)
	}
	entries := make([]*github.TreeEntry, 0, len(paths))
	for _, p := range paths {
		// A nil SHA and nil Content is go-github's deletion: it sends "sha": null.
		entries = append(entries, &github.TreeEntry{Path: new(p), Mode: new("100644"), Type: new("blob")})
	}
	tree, _, err := g.rest.Git.CreateTree(ctx, g.owner, g.name, parent.GetTree().GetSHA(), entries)
	g.mark(err)
	if err != nil {
		return "", wrap("create tree", err)
	}
	c, _, err := g.rest.Git.CreateCommit(ctx, g.owner, g.name, github.Commit{Message: new(message), Tree: tree,
		Parents: []*github.Commit{{SHA: new(base)}}}, nil)
	g.mark(err)
	if err != nil {
		return "", wrap("create commit", err)
	}
	return c.GetSHA(), nil
}

// CreateBranchAt creates branch at sha; ErrBranchExists when it already exists.
func (g *GitHub) CreateBranchAt(ctx context.Context, branch, sha string) error {
	if !commitSHA.MatchString(sha) {
		return fmt.Errorf("forge: create branch: %q is not a 40-hex commit", sha)
	}
	_, _, err := g.rest.Git.CreateRef(ctx, g.owner, g.name, github.CreateRef{Ref: "refs/heads/" + branch, SHA: sha})
	g.mark(err)
	if err != nil {
		var ge *github.ErrorResponse
		if errors.As(err, &ge) && ge.Response != nil && ge.Response.StatusCode == 422 &&
			strings.Contains(strings.ToLower(ge.Message), "reference already exists") {
			return ErrBranchExists
		}
		return wrap("create branch "+branch, err)
	}
	return nil
}
