// SPDX-License-Identifier: Apache-2.0

// Package skillsource reads the trusted skill sources the factory's config names (skills design
// D48): each pinned to a commit when a draft starts, listed by name and description only, bounded.
// It never reads a public catalogue and never writes.
//
// What a source holds is untrusted text: a name must be skills.ValidName and match its directory, a
// description passes skills.Parse's text checks and its length bound, and the counts are capped at
// every level. A repository that is not public (I4) is never read: the factory's credentials are
// not a licence to hand a private repository's text to a run.
package skillsource

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/skills"
)

// The bounds on what a resolve returns and reads.
const (
	// MaxSources is how many configured sources one resolve reads.
	MaxSources = 8
	// MaxPerSource is how many skills one source lists.
	MaxPerSource = 64
	// MaxEntries is how many skills all the sources list together; the last source is cut.
	MaxEntries = 200
	// maxScanned bounds the directories one source reads a SKILL.md from.
	maxScanned = 4 * MaxPerSource
	// cacheCommits is how many (repository, commit, path) listings the cache keeps.
	cacheCommits = 16
)

// The reasons a source is unavailable.
const (
	// WhyNotPublic: GitHub reports the repository private or internal.
	WhyNotPublic = "not_public"
	// WhyVisibility: the repository's visibility could not be read (a failed read, or a rename that
	// redirected it): unavailable, not known to be private.
	WhyVisibility = "visibility_unread"
	// WhyRef: the ref did not resolve to a commit.
	WhyRef = "ref_unresolved"
	// WhyTree: the skills directory could not be listed.
	WhyTree = "tree_unreadable"
	// WhySkill: a skill's SKILL.md could not be read, so the listing is incomplete.
	WhySkill = "skill_unreadable"
)

// ErrPermanent marks a read a retry within the same brief would not change (not found, gone, an
// invalid ref, a renamed repository, a rate limit that resets in minutes): a Reader or Publicity
// wraps it so the source is not retried. Any other failed read is transient.
var ErrPermanent = errors.New("skillsource: a refusal a retry would repeat")

// Entry is one skill of a source: where it lives at the pinned commit, and what it says of itself.
type Entry struct{ Repo, SHA, Path, Name, Description string }

// Source is one configured source as resolved: its commit and its skills, or why it is not
// available. Transient is a failed read that is not ErrPermanent: the source is unavailable, or its
// listing is short a skill it could not read, and a retry may read it.
type Source struct {
	Repo, SHA   string
	Entries     []Entry
	Unavailable bool
	Why         string
	Transient   bool
}

// Reader is the read of another repository, at a commit: *forge.GitHub through Other implements it
// in the factory's wiring. Names it returns are untrusted.
type Reader interface {
	// ResolveRef is ref's commit, a 40-hex sha; an empty ref is the default branch.
	ResolveRef(ctx context.Context, repo, ref string) (string, error)
	// Tree is the names of the directories directly under dir at sha; "" is the root.
	Tree(ctx context.Context, repo, sha, dir string) ([]string, error)
	// File is the file at path at sha; false when absent.
	File(ctx context.Context, repo, sha, path string) ([]byte, bool, error)
}

// Publicity answers whether GitHub reports a repository public; intake.Publicity implements it.
type Publicity interface {
	Public(ctx context.Context, repo string) (bool, error)
}

// Resolver pins and lists trusted sources. Safe for concurrent use.
type Resolver struct {
	Reader Reader
	Public Publicity

	mu    sync.Mutex
	cache map[string][]Entry
	order []string
}

// Resolve reads each configured source, at most MaxSources, in order. A source that is not public, or
// whose visibility cannot be read, is reported unavailable and nothing of it is read. The ref is
// resolved once per source, and the commit pins the whole listing. A listing is kept per (repository, commit, path) for later drafts.
func (r *Resolver) Resolve(ctx context.Context, srcs []config.TrustedSource) []Source {
	srcs = srcs[:min(len(srcs), MaxSources)]
	out := make([]Source, 0, len(srcs))
	left := MaxEntries
	for _, s := range srcs {
		src := r.one(ctx, s)
		if len(src.Entries) > left {
			src.Entries = src.Entries[:left]
		}
		left -= len(src.Entries)
		out = append(out, src)
	}
	return out
}

func (r *Resolver) one(ctx context.Context, s config.TrustedSource) Source {
	out := Source{Repo: s.Repo}
	gone := func(why string) Source { out.Unavailable, out.Why = true, why; return out }
	failed := func(why string, err error) Source {
		out.Transient = err != nil && !errors.Is(err, ErrPermanent)
		return gone(why)
	}
	if r.Public == nil || r.Reader == nil {
		return gone(WhyNotPublic)
	}
	ok, err := r.Public.Public(ctx, s.Repo)
	if err != nil {
		return failed(WhyVisibility, err)
	}
	if !ok {
		return gone(WhyNotPublic)
	}
	sha, err := r.Reader.ResolveRef(ctx, s.Repo, s.Ref)
	if err != nil || !skills.ValidCommit(sha) {
		return failed(WhyRef, err) // a reply that is not a commit is no transient failure
	}
	out.SHA = sha
	key := s.Repo + "@" + sha + ":" + s.Path
	if es, ok := r.cached(key); ok {
		out.Entries = slices.Clone(es)
		return out
	}
	names, err := r.Reader.Tree(ctx, s.Repo, sha, s.Path)
	if err != nil {
		out.SHA = ""
		return failed(WhyTree, err)
	}
	names = names[:min(len(names), maxScanned)]
	slices.Sort(names)
	names = slices.Compact(names)
	partial := false
	for i, name := range names {
		if i >= maxScanned || len(out.Entries) >= MaxPerSource || ctx.Err() != nil {
			break
		}
		e, ok, failed := r.entry(ctx, s, sha, name)
		partial = partial || failed
		if ok {
			out.Entries = append(out.Entries, e)
		}
	}
	// A read that failed may have hidden a good skill: that listing is this call's only.
	out.Transient = partial
	if ctx.Err() == nil && !partial {
		r.put(key, out.Entries)
	}
	return out
}

// entry reads one skill's SKILL.md; ok is false for anything that is not a well-formed skill.
func (r *Resolver) entry(ctx context.Context, s config.TrustedSource, sha, name string) (e Entry, ok, failed bool) {
	if !skills.ValidName(name) {
		return Entry{}, false, false
	}
	dir := name
	if s.Path != "" {
		dir = s.Path + "/" + name
	}
	b, found, err := r.Reader.File(ctx, s.Repo, sha, dir+"/"+skills.SkillFile)
	if err != nil {
		return Entry{}, false, true
	}
	if !found || len(b) > skills.MaxSkillMD {
		return Entry{}, false, false
	}
	// A skill not marked for Maku's runs is still a source: ErrRoles is no reason to leave it out.
	fm, err := skills.Parse(string(b))
	if err != nil && !errors.Is(err, skills.ErrRoles) {
		return Entry{}, false, false
	}
	if fm.Name != name || fm.Description == "" || len(fm.Description) > skills.MaxDescription {
		return Entry{}, false, false
	}
	return Entry{Repo: s.Repo, SHA: sha, Path: dir, Name: fm.Name, Description: fm.Description}, true, false
}

func (r *Resolver) cached(key string) ([]Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	es, ok := r.cache[key]
	return es, ok
}

// put keeps a listing, forgetting the oldest past cacheCommits.
func (r *Resolver) put(key string, es []Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = map[string][]Entry{}
	}
	if _, ok := r.cache[key]; !ok {
		r.order = append(r.order, key)
		for len(r.order) > cacheCommits {
			delete(r.cache, r.order[0])
			r.order = r.order[1:]
		}
	}
	r.cache[key] = slices.Clone(es)
}
