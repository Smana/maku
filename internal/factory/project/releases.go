// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/releases"
)

// The bounds of a tag's and a check's name, the Project CRD's.
const (
	maxVersion = 256
	maxCheck   = 128
)

func (p *Poller) publishes(repo string) (config.Releases, bool) {
	if p.Publishes == nil {
		return "", false
	}
	return p.Publishes(repo)
}

func (p *Poller) versionsOf(repo string) (releases.Forge, bool) {
	if p.Versions == nil {
		return nil, false
	}
	return p.Versions(repo)
}

// toRelease marks each blocker in another repository that publishes releases: between two repositories, merged is
// not enough. Nobody has been asked yet, so it waits for a version, unless the last pass found one that counts. A
// repository whose key has a fault publishes too, and no tag is a version of its until the key is right.
func (p *Poller) toRelease(members, before []v1alpha1.ProjectMember) {
	for i := range members {
		m := &members[i]
		was, _ := find(before, keyOf(m.Repository, int(m.Issue)))
		for j := range m.BlockedBy {
			b := &m.BlockedBy[j]
			if _, publishes := p.publishes(b.Repository); !publishes || strings.EqualFold(b.Repository, m.Repository) {
				continue
			}
			b.Release = &v1alpha1.ProjectRelease{State: v1alpha1.ReleaseWaiting}
			if _, ok := p.versionsOf(b.Repository); !ok {
				b.Release.State = v1alpha1.ReleaseUnseen
			}
			for _, last := range was.BlockedBy {
				if b.Work == v1alpha1.WorkDone && last.Release != nil && last.Release.State == v1alpha1.ReleaseDone &&
					keyOf(last.Repository, int(last.Issue)) == keyOf(b.Repository, int(b.Issue)) {
					b.Release = last.Release
				}
			}
		}
	}
}

// released asks how far what each issue of done brought to repo is on its way into a version, and writes it on
// every row that waits for its release. f is repo's connection. A read that fails fails the pass, as one of a blocker
// does.
func (p *Poller) released(ctx context.Context, ps *pass, f Forge, members []v1alpha1.ProjectMember, repo string, done map[int]releases.Work) error {
	pattern, publishes := p.publishes(repo)
	merger, ok := p.versionsOf(repo)
	if !publishes || !ok {
		return nil
	}
	versions, err := p.versions.Versions(ctx, merger, repo, pattern, ps.now)
	if err != nil {
		return err
	}
	for _, n := range slices.Sorted(maps.Keys(done)) {
		w := done[n]
		if w.Commit == "" {
			if w, err = byHand(ctx, f, repo, n, w); err != nil {
				return err
			}
		}
		r, err := versions.Release(ctx, w)
		if err != nil {
			return err
		}
		r.Version, r.Check = clip(r.Version, maxVersion), clip(r.Check, maxCheck)
		for i := range members {
			for j := range members[i].BlockedBy {
				if b := &members[i].BlockedBy[j]; b.Release != nil && keyOf(b.Repository, int(b.Issue)) == keyOf(repo, n) {
					b.Release = &r
				}
			}
		}
	}
	return nil
}

// byHand is w, what issue n of repo brought by no task of Maku's, as the last pull request that closed it was merged.
// Without one, it stays as it is.
func byHand(ctx context.Context, f Forge, repo string, n int, w releases.Work) (releases.Work, error) {
	linked, err := f.LinkedPullRequests(ctx, n)
	if err != nil {
		return w, err
	}
	var last time.Time
	for _, l := range linked {
		if l.MergedAt.After(last) && strings.EqualFold(l.Repository, repo) {
			w, last = releases.Work{Commit: l.MergeCommitSHA, At: l.MergedAt}, l.MergedAt
		}
	}
	return w, nil
}
