// SPDX-License-Identifier: Apache-2.0

// Package releases says when work done in one repository is released to the others of a project: once a version has
// it, and the checks of that version have passed. Inside one repository a merge is enough, and none of this applies.
//
// A version is a tag that matches the pattern its repository gives in its own .github/maku.yaml (config.Releases).
// Maku reads the tags, not GitHub's releases.
package releases

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// Settle is how long the checks of a version must have been seen passed before it counts. A tag is most often on a
// commit of the default branch, whose own checks have passed, and the release's begin some seconds after it: for
// that time, every check of a release that has not begun has passed. So it is between two workflows, when one
// publishes the GitHub release that starts the other.
const Settle = 5 * time.Minute

// clocks is how much older than a merge a commit that has it may be dated: a merge queue makes the commit first.
const clocks = 24 * time.Hour

// Work is what an issue brought to its repository.
type Work struct {
	// Commit is what its pull request was merged as. An issue closed without one has none: it is in the first
	// version tagged after it closed.
	Commit string
	// At is when it was merged, or closed.
	At time.Time
}

// version is a version that has a piece of work, as it was last read.
type version struct {
	name   string
	checks forge.TagChecks
	passed time.Time // since when every read has seen its checks passed
}

// release is what v makes of the work it has.
func (v version) release(now time.Time) v1alpha1.ProjectRelease {
	out := v1alpha1.ProjectRelease{State: v1alpha1.ReleaseRunning, Version: v.name}
	switch v.checks.State {
	case "FAILURE", "CANCELLED":
		out.State, out.Check = v1alpha1.ReleaseFailed, v.checks.Check
	case "SUCCESS":
		out.State = v1alpha1.ReleasePassed
		if now.Sub(v.passed) >= Settle {
			out.State = v1alpha1.ReleaseDone
		}
	}
	return out
}

// newer is where the work stands when v has it too: r is what the versions before v make of it. It is done in the
// first version that counts. Until then the one that is the closest to counting is, and of two the newer one.
func newer(r v1alpha1.ProjectRelease, v version, now time.Time) v1alpha1.ProjectRelease {
	order := []string{v1alpha1.ReleaseWaiting, v1alpha1.ReleaseFailed, v1alpha1.ReleaseRunning, v1alpha1.ReleasePassed, v1alpha1.ReleaseDone}
	next := v.release(now)
	if r.State == v1alpha1.ReleaseDone || slices.Index(order, next.State) < slices.Index(order, r.State) {
		return r
	}
	return next
}

// Forge is what a repository's versions are read with; *forge.GitHub is one.
type Forge interface {
	Tags(ctx context.Context) ([]forge.Tag, error)
	IsAncestor(ctx context.Context, ancestor, sha string) (bool, error)
	TagChecks(ctx context.Context, tag, sha string) (forge.TagChecks, error)
}

// Reader reads what repositories publish. What it has seen of each version it keeps in memory: after a restart a
// version waits its Settle again, and none counts early. One goroutine uses it.
type Reader struct {
	seen map[string]memory // by lowercased repository
}

type memory struct {
	at       time.Time // the last read
	versions map[sight]*record
}

// sight is a version as it was seen: a tag that moves to another commit is another release.
type sight struct{ tag, commit string }

type record struct {
	tag     forge.Tag
	missed  time.Time // the last read that did not find it, zero when the first one did
	checks  forge.TagChecks
	passed  time.Time       // since when every read has seen them passed
	counted bool            // it counts for good: what fails on its commit later is not its release
	has     map[string]bool // by commit, each asked once: neither side of the question ever changes
}

// taggedAt is rec's effective tag time, used to order matching versions when an issue has no merge commit.
func (rec *record) taggedAt() time.Time {
	if !rec.tag.Made.IsZero() {
		return rec.tag.Made
	}
	t := rec.tag.Committed
	if rec.checks.Queued.After(t) {
		t = rec.checks.Queued
	}
	if rec.missed.After(t) {
		t = rec.missed
	}
	return t
}

// Versions are the versions of one repository at one read.
type Versions struct {
	forge   Forge
	now     time.Time
	all     []*record // the newest commit first
	checked map[*record]bool
}

// Versions reads repository's versions through f at now: those of its 100 newest tags that match pattern.
func (r *Reader) Versions(ctx context.Context, f Forge, repository string, pattern config.Releases, now time.Time) (*Versions, error) {
	tags, err := f.Tags(ctx)
	if err != nil {
		return nil, err
	}
	out := &Versions{forge: f, now: now, checked: map[*record]bool{}}
	was, seen := r.seen[strings.ToLower(repository)], memory{at: now, versions: map[sight]*record{}}
	for _, t := range tags {
		if !pattern.Has(t.Name) {
			continue
		}
		at := sight{t.Name, t.Commit}
		rec := was.versions[at]
		if rec == nil {
			rec = &record{tag: t, missed: was.at, has: map[string]bool{}}
		}
		seen.versions[at] = rec
		out.all = append(out.all, rec)
	}
	slices.SortStableFunc(out.all, func(a, b *record) int { // two tags of one commit: the newer tag first
		return cmp.Or(b.tag.Committed.Compare(a.tag.Committed), b.tag.Made.Compare(a.tag.Made))
	})
	if r.seen == nil {
		r.seen = map[string]memory{}
	}
	r.seen[strings.ToLower(repository)] = seen
	return out, nil
}

// Release is where w stands. An error is a read that failed: it says nothing of w.
func (v *Versions) Release(ctx context.Context, w Work) (v1alpha1.ProjectRelease, error) {
	since, err := v.since(ctx, w)
	if err != nil {
		return v1alpha1.ProjectRelease{}, err
	}
	out := v1alpha1.ProjectRelease{State: v1alpha1.ReleaseWaiting}
	for _, rec := range since {
		has, err := v.has(ctx, rec, w)
		if err != nil {
			return v1alpha1.ProjectRelease{}, err
		}
		if !has {
			continue
		}
		if err := v.check(ctx, rec); err != nil {
			return v1alpha1.ProjectRelease{}, err
		}
		out = newer(out, version{rec.tag.Name, rec.checks, rec.passed}, v.now)
		if out.State == v1alpha1.ReleaseDone {
			rec.counted = true
			break
		}
	}
	return out, nil
}

// since are the versions that may have w, the oldest first.
func (v *Versions) since(ctx context.Context, w Work) ([]*record, error) {
	var out []*record
	for _, rec := range v.all {
		if w.Commit == "" {
			after, err := v.taggedAfter(ctx, rec, w.At)
			if err != nil {
				return nil, err
			}
			if !after {
				continue // v.all is sorted by commit time, not tag-creation time
			}
		} else if rec.tag.Committed.Before(w.At.Add(-clocks)) {
			break
		}
		out = append(out, rec)
	}
	if w.Commit == "" {
		slices.SortStableFunc(out, func(a, b *record) int {
			return cmp.Or(a.taggedAt().Compare(b.taggedAt()), a.tag.Committed.Compare(b.tag.Committed))
		})
		return out, nil
	}
	slices.Reverse(out)
	return out, nil
}

// taggedAfter reports whether rec was tagged after at. A lightweight tag has no date of its own: it was, when its
// commit was made since, when a read since did not find it, or when its own first check was queued since. Otherwise
// it is taken for older, and the issue waits for the next version: nothing starts early.
func (v *Versions) taggedAfter(ctx context.Context, rec *record, at time.Time) (bool, error) {
	switch {
	case !rec.tag.Made.IsZero():
		return rec.tag.Made.After(at), nil
	case rec.tag.Committed.After(at), rec.missed.After(at):
		return true, nil
	}
	err := v.check(ctx, rec)
	return err == nil && rec.checks.Queued.After(at), err
}

func (v *Versions) has(ctx context.Context, rec *record, w Work) (bool, error) {
	if w.Commit == "" {
		return true, nil // it was tagged after the issue closed
	}
	has, asked := rec.has[w.Commit]
	if asked {
		return has, nil
	}
	has, err := v.forge.IsAncestor(ctx, w.Commit, rec.tag.Commit)
	if err == nil {
		rec.has[w.Commit] = has
	}
	return has, err
}

// check reads rec's checks, once in v and no more once it has counted.
func (v *Versions) check(ctx context.Context, rec *record) error {
	if rec.counted || v.checked[rec] {
		return nil
	}
	checks, err := v.forge.TagChecks(ctx, rec.tag.Name, rec.tag.Commit)
	if err != nil {
		return err
	}
	v.checked[rec], rec.checks = true, checks
	if checks.State != "SUCCESS" {
		rec.passed = time.Time{}
	} else if rec.passed.IsZero() {
		rec.passed = v.now
	}
	return nil
}
