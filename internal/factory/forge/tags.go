// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"strings"
	"time"

	"github.com/google/go-github/v92/github"
	"github.com/shurcooL/githubv4"
)

// Tag is a tag of the repository and the commit it ends on.
type Tag struct {
	Name   string
	Commit string
	// Made is when an annotated tag was made. A lightweight one has no date of its own: zero.
	Made time.Time
	// Committed is the commit's date, and no tag is older than its commit.
	Committed time.Time
}

// TagChecks is what a tag's checks say of its release.
type TagChecks struct {
	// State is SUCCESS, PENDING, FAILURE or CANCELLED, as a Check's. A tag with no check at all is a SUCCESS.
	State string
	// Check names the check that failed or was cancelled.
	Check string
	// Queued is when the tag's own checks were queued, right after its push: zero for a tag that started none.
	Queued time.Time
}

// taggedCommit has no OID when the tag is on something else.
type taggedCommit struct {
	OID           string `graphql:"oid"`
	CommittedDate githubv4.DateTime
}

// Tags are the repository's newest tags, one page of 100, the newest commit first: one point of GitHub's hourly
// GraphQL allowance. A tag of anything but a commit is left out.
func (g *GitHub) Tags(ctx context.Context) ([]Tag, error) {
	var q struct {
		Repository struct {
			Refs struct {
				Nodes []struct {
					Name   string
					Target struct {
						Commit    taggedCommit `graphql:"... on Commit"`
						Annotated struct {
							Tagger *struct{ Date githubv4.GitTimestamp }
							Target struct {
								Commit taggedCommit `graphql:"... on Commit"`
							}
						} `graphql:"... on Tag"`
					}
				}
			} `graphql:"refs(refPrefix: \"refs/tags/\", first: 100, orderBy: {field: TAG_COMMIT_DATE, direction: DESC})"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	err := g.v4.Query(ctx, &q, map[string]any{"owner": githubv4.String(g.owner), "name": githubv4.String(g.name)})
	g.mark(err)
	if err != nil {
		return nil, wrap("list tags", err)
	}
	out := make([]Tag, 0, len(q.Repository.Refs.Nodes))
	for _, n := range q.Repository.Refs.Nodes {
		t, commit := Tag{Name: n.Name}, n.Target.Commit
		if commit.OID == "" {
			commit = n.Target.Annotated.Target.Commit
			if by := n.Target.Annotated.Tagger; by != nil {
				t.Made = by.Date.Time
			}
		}
		if commit.OID == "" {
			continue
		}
		t.Commit, t.Committed = commit.OID, commit.CommittedDate.Time
		out = append(out, t)
	}
	return out, nil
}

// actionsApp is the App that GitHub Actions answers as.
const actionsApp = "github-actions"

// TagChecks are the checks of tag, which ends on sha: those its push started, as a release workflow's are. The
// commit carries others: its branch's CI, another tag's release, and every scheduled workflow that has run on it
// since, whose failure is not this release's. They count for a tag that started none, as one made at the end of a
// release from the branch.
//
// It reads check suites, one for each workflow GitHub started, and not the check runs in them: a workflow that
// waits for its turn has no run yet, and one that is going has none for the jobs that come after its first. It
// needs checks: read.
func (g *GitHub) TagChecks(ctx context.Context, tag, sha string) (TagChecks, error) {
	suites, whole, err := g.checkSuites(ctx, sha)
	if err != nil {
		return TagChecks{}, err
	}
	out := TagChecks{State: "SUCCESS"}
	if !whole {
		out.State = "PENDING"
	}
	var own, others []*github.CheckSuite
	for _, s := range suites {
		switch empty := s.GetLatestCheckRunsCount() == 0; {
		case empty && s.GetApp().GetSlug() != actionsApp: // GitHub opens one for each App that may write checks: most never answer
		case s.GetHeadBranch() == tag:
			own = append(own, s)
			if at := s.GetCreatedAt().Time; out.Queued.IsZero() || at.Before(out.Queued) {
				out.Queued = at
			}
		case !empty || s.GetStatus() != "completed": // one that ended before it began checked nothing
			others = append(others, s)
		}
	}
	if len(own) == 0 {
		own = others
	}
	for _, s := range own {
		switch state := checkState(strings.ToUpper(s.GetStatus()), strings.ToUpper(s.GetConclusion())); state {
		case "SUCCESS":
		case "PENDING":
			out.State = state
		default:
			out.State = state
			out.Check, err = g.failedCheck(ctx, s, state)
			return out, err
		}
	}
	return out, nil
}

// checkSuites are the check suites of sha, at most maxCheckPages of 100: whole is false when there are more.
func (g *GitHub) checkSuites(ctx context.Context, sha string) (suites []*github.CheckSuite, whole bool, err error) {
	opt := &github.ListCheckSuiteOptions{ListOptions: github.ListOptions{PerPage: 100}}
	for range maxCheckPages {
		res, resp, err := g.rest.Checks.ListCheckSuitesForRef(ctx, g.owner, g.name, sha, opt)
		g.mark(err)
		if err != nil {
			return nil, false, wrap("list check suites", err)
		}
		suites = append(suites, res.CheckSuites...)
		if resp.NextPage == 0 {
			return suites, true, nil
		}
		opt.Page = resp.NextPage
	}
	return suites, false, nil
}

// failedCheck names the check that gave s its state: the first of them to end so, or the App itself when none
// did, as for a workflow GitHub could not start.
func (g *GitHub) failedCheck(ctx context.Context, s *github.CheckSuite, state string) (string, error) {
	res, _, err := g.rest.Checks.ListCheckRunsCheckSuite(ctx, g.owner, g.name, s.GetID(),
		&github.ListCheckRunsOptions{ListOptions: github.ListOptions{PerPage: 100}})
	g.mark(err)
	if err != nil {
		return "", wrap("list a suite's check runs", err)
	}
	var first *github.CheckRun
	for _, r := range res.CheckRuns {
		if checkState(strings.ToUpper(r.GetStatus()), strings.ToUpper(r.GetConclusion())) == state &&
			(first == nil || r.GetCompletedAt().Before(first.GetCompletedAt().Time)) {
			first = r
		}
	}
	if first == nil {
		return s.GetApp().GetName(), nil
	}
	return first.GetName(), nil
}
