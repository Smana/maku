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

// SkillFile is one UTF-8 text file written under .agents/skills/<name>/ by WriteFiles.
type SkillFile struct {
	Path       string
	Content    []byte
	Executable bool
}

// skillWriteFiles validates that every file is a clean, unique repository-relative path under one
// .agents/skills/<name>/ directory with valid text content within internal/skills limits.
func skillWriteFiles(files []SkillFile) error {
	if len(files) == 0 {
		return errors.New("forge: write files: no file")
	}
	if len(files) > skills.MaxFiles {
		return fmt.Errorf("forge: write files: %d files, over the cap of %d", len(files), skills.MaxFiles)
	}
	var (
		dir   string
		total int64
		seen  = make(map[string]bool, len(files))
	)
	for _, f := range files {
		rest, ok := strings.CutPrefix(f.Path, skillsRoot)
		if !ok || path.Clean(f.Path) != f.Path {
			return fmt.Errorf("forge: write files: %q is not under %s", f.Path, skillsRoot)
		}
		name, rel, ok := strings.Cut(rest, "/")
		if !ok || rel == "" || !skills.ValidName(name) {
			return fmt.Errorf("forge: write files: %q is not a file of a valid skill directory", f.Path)
		}
		if dir != "" && dir != name {
			return errors.New("forge: write files: paths span more than one skill")
		}
		dir = name
		if seen[f.Path] {
			return fmt.Errorf("forge: write files: duplicate path %q", f.Path)
		}
		seen[f.Path] = true
		if rel != skills.SkillFile && (!skills.CleanPath(rel) || skills.RefusedName(rel)) {
			return fmt.Errorf("forge: write files: %q is refused", f.Path)
		}
		if refusal := skills.CheckText(f.Content); refusal != "" {
			return fmt.Errorf("forge: write files: %q: %s", f.Path, refusal)
		}
		if rel == skills.SkillFile && len(f.Content) > skills.MaxSkillMD {
			return fmt.Errorf("forge: write files: %q exceeds %d bytes", f.Path, skills.MaxSkillMD)
		}
		if rel != skills.SkillFile && int64(len(f.Content)) > skills.MaxFileBytes {
			return fmt.Errorf("forge: write files: %q exceeds %d bytes", f.Path, skills.MaxFileBytes)
		}
		total += int64(len(f.Content))
		if total > skills.MaxSkillBytes {
			return fmt.Errorf("forge: write files: total size exceeds %d bytes", skills.MaxSkillBytes)
		}
	}
	return nil
}

// WriteFiles writes one commit on top of base (a 40-hex commit) adding or replacing files under one
// .agents/skills/<name>/ directory through the Git data API, and returns its commit sha. It moves
// no ref: the caller points a new branch at it, so a failure leaves nothing half-written on any branch.
func (g *GitHub) WriteFiles(ctx context.Context, base string, files []SkillFile, message string) (string, error) {
	if !commitSHA.MatchString(base) {
		return "", fmt.Errorf("forge: write files: %q is not a 40-hex commit", base)
	}
	if err := skillWriteFiles(files); err != nil {
		return "", err
	}
	parent, _, err := g.rest.Git.GetCommit(ctx, g.owner, g.name, base)
	g.mark(err)
	if err != nil {
		return "", wrap("read commit "+base, err)
	}
	entries := make([]*github.TreeEntry, 0, len(files))
	for _, f := range files {
		mode := "100644"
		if f.Executable {
			mode = "100755"
		}
		entries = append(entries, &github.TreeEntry{
			Path:    new(f.Path),
			Mode:    new(mode),
			Type:    new("blob"),
			Content: new(string(f.Content)),
		})
	}
	tree, _, err := g.rest.Git.CreateTree(ctx, g.owner, g.name, parent.GetTree().GetSHA(), entries)
	g.mark(err)
	if err != nil {
		return "", wrap("create tree", err)
	}
	c, _, err := g.rest.Git.CreateCommit(ctx, g.owner, g.name, github.Commit{
		Message: new(message),
		Tree:    tree,
		Parents: []*github.Commit{{SHA: new(base)}},
	}, nil)
	g.mark(err)
	if err != nil {
		return "", wrap("create commit", err)
	}
	return c.GetSHA(), nil
}
