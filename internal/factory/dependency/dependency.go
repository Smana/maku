// SPDX-License-Identifier: Apache-2.0

// Package dependency says whether the work on an issue is done, for whatever comes after it: its change was merged,
// or it was closed as completed, and nobody took that back since. It is one rule for both places that wait: a task,
// for an issue of its own repository (internal/factory/reconciler), and a project's issue, for one of another
// repository (internal/factory/project). It reads GitHub and the Tasks given to it, and writes nothing.
package dependency

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// Forge is what the issues of one repository are read with; *forge.GitHub is one.
type Forge interface {
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
	MergedReverts(ctx context.Context, since time.Time) ([]evidence.Revert, error)
}

// Issue is an issue that other work comes after, as it was read.
type Issue struct {
	Repository string // owner/name
	Number     int
	Why        string // v1alpha1.Wait*, "" once its work is done
	Open       bool   // the issue itself is open

	// What did the work, once it is done. Pull and Commit are the pull request and what it merged as: none when the
	// issue was closed without one that Maku knows of, and no Commit when no task of Maku's opened it.
	Pull   int
	Commit string
	At     time.Time // when it merged, or when the issue was closed
	Closed string    // who closed it as completed, in words, when no merge Maku knows of did the work
	// Version is the version of its repository that has it, when a project waited for one. Read does not set it.
	Version string

	merged   time.Time // when one of its pull requests last merged, zero for none known
	pull     int       // that one, and what it merged as
	commit   string
	reverted time.Time // when one of them was last reverted, zero for never
	begun    time.Time // when the last of its tasks without a merge began, zero for none
	pulls    []int     // its pull requests, as far as they are known
}

// Reader reads issues of one repository.
type Reader struct {
	Forge      Forge
	Repository string
	Tasks      []v1alpha1.Task // every task of the factory
	Now        time.Time
}

// Read is what became of the work on each of numbers, in their order, as far as tasks and the issues themselves say.
// It does not look for a person's revert: see Reverts.
func (r Reader) Read(ctx context.Context, numbers []int) ([]Issue, error) {
	out := make([]Issue, 0, len(numbers))
	for _, n := range numbers {
		i := Issue{Repository: r.Repository, Number: n, pulls: []int{n}} // the number may be a pull request's own
		for j := range r.Tasks {
			if t := &r.Tasks[j]; t.Spec.Issue == n && strings.EqualFold(t.Spec.Repository, r.Repository) {
				if err := r.readTask(ctx, t, &i); err != nil {
					return nil, err
				}
			}
		}
		if err := r.settle(ctx, &i); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

// readTask adds to i what t, a task on it, says: when its pull request merged, else when the task began, and when
// Maku reverted it.
func (r Reader) readTask(ctx context.Context, t *v1alpha1.Task, i *Issue) error {
	ref, merged := t.Status.PullRequest, v1alpha1.MergedAt(t, r.Now)
	i.reverted = latest(i.reverted, v1alpha1.RevertedAt(t, r.Now))
	pull, commit := 0, ""
	if ref != nil && ref.Number > 0 {
		i.pulls, pull, commit = append(i.pulls, ref.Number), ref.Number, ref.MergeCommitSHA
		if merged.IsZero() { // a person may merge it after its task ended
			pr, err := r.Forge.PullRequest(ctx, pull)
			if err != nil {
				return fmt.Errorf("read the pull request a task waits for: %w", err)
			}
			if pr.State == "MERGED" {
				merged, commit = pr.MergedAt, pr.MergeCommitSHA
			}
		}
	}
	if merged.IsZero() {
		i.begun = latest(i.begun, t.CreationTimestamp.Time)
		return nil
	}
	i.merge(pull, commit, merged)
	return nil
}

// merge notes that pull merged as commit at at, when it is the last of i's to merge.
func (i *Issue) merge(pull int, commit string, at time.Time) {
	if at.After(i.merged) {
		i.merged, i.pull, i.commit = at, pull, commit
	}
}

// settle says from what i holds, and from the issue itself unless a merge already settles it, whether its work is
// done. A revert comes first: Maku's own leaves the issue closed as completed. A merge with a later task settles
// nothing by itself: the issue may be open again.
func (r Reader) settle(ctx context.Context, i *Issue) error {
	i.Why, i.Closed, i.Open, i.Pull, i.Commit, i.At = "", "", false, i.pull, i.commit, i.merged
	stands := i.merged.After(i.reverted)
	if stands && !i.begun.After(i.merged) {
		return nil
	}
	st, err := r.Forge.IssueState(ctx, i.Number)
	if err != nil {
		return fmt.Errorf("read the issue a task waits for: %w", err)
	}
	i.Pull, i.Commit = 0, ""
	i.Open = !st.Closed && !st.Gone && !st.Moved
	switch work := v1alpha1.WorkOf(i.merged, i.reverted, i.begun, st.Closed, st.ClosedAt, st.Reason); {
	case st.Gone, st.Moved:
		i.Why = v1alpha1.WaitMissing
	case work == v1alpha1.WorkDone && stands && st.Reason != "completed": // what began since was dropped
		i.Pull, i.Commit = i.pull, i.commit
	case work == v1alpha1.WorkDone:
		i.At, i.Closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", i.Number)
		if st.ClosedBy != "" {
			i.Closed += " by @" + st.ClosedBy
		}
	case work == "":
		i.Why = v1alpha1.WaitOpen
	default: // dropped or reverted: the wait has the same word
		i.Why = work
	}
	return nil
}

// Reverts settles again each of issues that a merged revert took back: one a person made with GitHub's button too,
// which no task records. It asks GitHub only when one of them reads as done, and for an issue's linked pull requests
// only when some revert merged since.
func (r Reader) Reverts(ctx context.Context, issues []Issue) error {
	if !slices.ContainsFunc(issues, func(i Issue) bool { return i.Why == "" }) {
		return nil
	}
	since := r.Now
	for _, i := range issues {
		if !i.At.IsZero() && i.At.Before(since) {
			since = i.At
		}
	}
	rs, err := r.Forge.MergedReverts(ctx, since)
	if err != nil {
		return fmt.Errorf("look for a revert of what a task waits for: %w", err)
	}
	reverts := standing(rs, r.Repository)
	if len(reverts) == 0 {
		return nil
	}
	for j := range issues {
		i := &issues[j]
		if _, own := reverts[i.Number]; !own { // a pull request's number has no linked ones
			linked, err := r.Forge.LinkedPullRequests(ctx, i.Number)
			if err != nil {
				return fmt.Errorf("read the pull requests of an issue a task waits for: %w", err)
			}
			for _, l := range linked {
				if l.State == "merged" && strings.EqualFold(l.Repository, r.Repository) {
					i.pulls = append(i.pulls, l.Number)
					i.merge(l.Number, "", l.MergedAt)
				}
			}
		}
		for _, n := range i.pulls {
			i.reverted = latest(i.reverted, reverts[n])
		}
		if !i.reverted.IsZero() {
			if err := r.settle(ctx, i); err != nil {
				return err
			}
		}
	}
	return nil
}

// standing are the pull requests a merged revert took back, and when, by the merge gate's rule
// (evidence.Reverted). A revert that was itself reverted since takes nothing back.
func standing(rs []evidence.Revert, repository string) map[int]time.Time {
	slices.SortFunc(rs, func(a, b evidence.Revert) int { return b.MergedAt.Compare(a.MergedAt) }) // newest first
	out := map[int]time.Time{}
	for _, rv := range rs {
		if _, undone := out[rv.Number]; undone {
			continue
		}
		for n, at := range evidence.Reverted([]evidence.Revert{rv}, repository) {
			out[n] = latest(out[n], at)
		}
	}
	return out
}

// latest is the later of two times; the zero one is before every other.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
