// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/intake"
)

// maxSourceDirs bounds the directory names one trusted source's listing returns (skillsource reads
// at most this many SKILL.md files).
const maxSourceDirs = 256

// sourcePublicityTTL is how long a trusted source's visibility is believed: a repository made
// private is still read for at most this long.
const sourcePublicityTTL = 10 * time.Minute

// otherRepo is what a trusted source's read needs of *forge.GitHub pointed at that repository
// (forge.GitHub.Other: read-only).
type otherRepo interface {
	ResolveRef(ctx context.Context, ref string) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	FileAtCommit(ctx context.Context, sha, path string) (forge.FileContent, bool, error)
	Blob(ctx context.Context, sha string) ([]byte, error)
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
}

// skillSourceReader is skillsource.DirReader over a repository connection's Other clients.
type skillSourceReader struct {
	other func(repo string) (otherRepo, error)
}

var _ skillsource.DirReader = skillSourceReader{}

// ResolveRef is ref's commit in repo.
func (s skillSourceReader) ResolveRef(ctx context.Context, repo, ref string) (string, error) {
	o, err := s.other(repo)
	if err != nil {
		return "", refused(err)
	}
	sha, err := o.ResolveRef(ctx, ref)
	return sha, settled(err)
}

// Tree is the names of the directories directly under dir at commit sha, at most maxSourceDirs: one
// tree read, after one contents read of dir's parent when dir is not the root. A dir that is absent
// or not a directory is an error, so the source reads unavailable rather than empty.
func (s skillSourceReader) Tree(ctx context.Context, repo, sha, dir string) ([]string, error) {
	o, err := s.other(repo)
	if err != nil {
		return nil, refused(err)
	}
	tree := sha
	if dir != "" {
		sub, found, err := o.SubtreeSHA(ctx, sha, dir)
		if err != nil {
			return nil, settled(err)
		}
		if !found {
			return nil, fmt.Errorf("skill source %s: %s is not a directory at %s: %w", repo, dir, sha, skillsource.ErrPermanent)
		}
		tree = sub
	}
	entries, _, err := o.Tree(ctx, tree, false)
	if err != nil {
		return nil, settled(err)
	}
	var names []string
	for _, e := range entries {
		if e.Type != "tree" || strings.Contains(e.Path, "/") {
			continue
		}
		if len(names) == maxSourceDirs {
			break
		}
		names = append(names, e.Path)
	}
	return names, nil
}

// File is path at commit sha in repo; a path that is not a readable file is absent.
func (s skillSourceReader) File(ctx context.Context, repo, sha, path string) ([]byte, bool, error) {
	o, err := s.other(repo)
	if err != nil {
		return nil, false, err
	}
	fc, found, err := o.FileAtCommit(ctx, sha, path)
	if errors.Is(err, forge.ErrNotAFile) {
		return nil, false, nil
	}
	if err != nil || !found {
		return nil, false, err
	}
	return fc.Bytes, true, nil
}

// SkillTree reads every entry recursively under dir at commit sha in repo; found is false when dir
// does not exist or is not a directory.
func (s skillSourceReader) SkillTree(ctx context.Context, repo, sha, dir string) ([]skillsource.TreeFile, bool, bool, error) {
	o, err := s.other(repo)
	if err != nil {
		return nil, false, false, refused(err)
	}
	sub, found, err := o.SubtreeSHA(ctx, sha, dir)
	if err != nil {
		return nil, false, false, settled(err)
	}
	if !found {
		return nil, false, false, nil
	}
	entries, truncated, err := o.Tree(ctx, sub, true)
	if err != nil {
		return nil, false, false, settled(err)
	}
	out := make([]skillsource.TreeFile, 0, len(entries))
	for _, e := range entries {
		out = append(out, skillsource.TreeFile{
			Path: e.Path,
			Type: e.Type,
			Mode: e.Mode,
			Size: e.Size,
			SHA:  e.SHA,
		})
	}
	return out, true, truncated, nil
}

// Blob reads git blob sha in repo.
func (s skillSourceReader) Blob(ctx context.Context, repo, sha string) ([]byte, error) {
	o, err := s.other(repo)
	if err != nil {
		return nil, refused(err)
	}
	b, err := o.Blob(ctx, sha)
	return b, settled(err)
}

// public is whether GitHub reports repo public: a private flag or an internal visibility is not. A
// failed read is an error, and so is a reply naming another repository: GitHub follows a rename's
// redirect, and the configured name no longer is the source it read.
func (s skillSourceReader) public(ctx context.Context, repo string) (bool, error) {
	o, err := s.other(repo)
	if err != nil {
		return false, refused(err)
	}
	info, err := o.RepositoryInfo(ctx)
	if err != nil {
		return false, settled(err)
	}
	if !strings.EqualFold(info.FullName, repo) {
		return false, fmt.Errorf("skill source %s: GitHub answers as %q (renamed or moved): %w", repo, info.FullName, skillsource.ErrPermanent)
	}
	return !info.PrivateCode(), nil
}

// settled marks err skillsource.ErrPermanent when GitHub refuses the read for good (forge.Refused)
// or rate limits it (forge.RateLimited, reset in minutes): the brief does not try that source again.
func settled(err error) error {
	if err != nil && (forge.Refused(err) || forge.RateLimited(err)) {
		return refused(err)
	}
	return err
}

// refused is err marked skillsource.ErrPermanent.
func refused(err error) error { return fmt.Errorf("%w: %w", skillsource.ErrPermanent, err) }

// newSkillSourceResolver is a trusted source resolver reading through other, its visibility reads
// cached for sourcePublicityTTL.
func newSkillSourceResolver(other func(repo string) (otherRepo, error)) *skillsource.Resolver {
	rd := skillSourceReader{other: other}
	return &skillsource.Resolver{Reader: rd, Public: intake.NewPublicity(rd.public, sourcePublicityTTL, time.Now)}
}

// skillSourceResolvers keeps one resolver per served repository connection (D48), so a source's
// listing at a commit is read once across drafts. A new connection, after a config change, gets a
// new resolver.
type skillSourceResolvers struct {
	conn func(repo string) (*forge.GitHub, bool)

	mu sync.Mutex
	by map[string]skillSourceConn
}

type skillSourceConn struct {
	gh  *forge.GitHub
	res *skillsource.Resolver
}

// For is repo's resolver; nil when repo is not served.
func (s *skillSourceResolvers) For(_ context.Context, repo string) *skillsource.Resolver {
	gh, ok := s.conn(repo)
	if !ok || gh == nil {
		return nil
	}
	key := strings.ToLower(repo)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.by[key]; ok && c.gh == gh {
		return c.res
	}
	if s.by == nil {
		s.by = map[string]skillSourceConn{}
	}
	res := newSkillSourceResolver(otherOf(gh))
	s.by[key] = skillSourceConn{gh: gh, res: res}
	return res
}

// otherOf is gh's read-only client for another repository, one per repository: a resolve reads up
// to maxSourceDirs files from the same source.
func otherOf(gh *forge.GitHub) func(repo string) (otherRepo, error) {
	var mu sync.Mutex
	clients := map[string]*forge.GitHub{}
	return func(repo string) (otherRepo, error) {
		mu.Lock()
		defer mu.Unlock()
		if o, ok := clients[repo]; ok {
			return o, nil
		}
		o, err := gh.Other(repo)
		if err != nil {
			return nil, err // never a typed-nil *forge.GitHub
		}
		if len(clients) >= 4*skillsource.MaxSources { // the config names at most MaxSources: a bound, not a working set
			clear(clients)
		}
		clients[repo] = o
		return o, nil
	}
}
