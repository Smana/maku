// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"

	"github.com/shurcooL/githubv4"

	"github.com/Smana/maku/internal/factory/evidence"
)

// ErrRecordsTruncated is a promotion-evidence read past its bound: records past it are unread, so
// the evidence would be short and is refused instead (stage 6). It is evidence.ErrTruncated, which
// the evidence reads by splitting the search's merge dates.
var ErrRecordsTruncated = evidence.ErrTruncated

// ErrLabelsTruncated is a pull request with more labels than one record reads: splitting the
// search's dates cannot shorten it, so it is its own refusal.
var ErrLabelsTruncated = errors.New("forge: a pull request has more labels than the evidence reads")

// recordPages bounds the record reads: shadow-merge-tally.sh's --limit 500, in pages of 50 small
// enough that the newest 50 comments of each stay a bounded answer. The newest comment decides every count, so
// older ones are never needed.
const recordPages = 10

type recordNode struct {
	PullRequest struct {
		Number      int
		HeadRefOid  string
		BaseRefName string
		MergeCommit *struct{ Oid githubv4.GitObjectID }
		State       string
		Body        string
		MergedAt    *githubv4.DateTime
		MergedBy    *actor
		// The last edit of the body: a change of title is no edit.
		LastEditedAt *githubv4.DateTime
		Editor       *actor
		Labels       struct {
			Nodes    []struct{ Name string }
			PageInfo struct{ HasNextPage bool }
		} `graphql:"labels(first: 50)"`
		Comments struct {
			Nodes []struct {
				Author    *actor
				CreatedAt githubv4.DateTime
				Body      string
			}
		} `graphql:"comments(last: 50)"`
		Reviews struct {
			Nodes []struct {
				Author      *actor
				Commit      *struct{ Oid githubv4.GitObjectID }
				SubmittedAt *githubv4.DateTime
			}
		} `graphql:"reviews(last: 20, states: [APPROVED])"`
		// Requests are the reviews still standing: a dismissed one has another state.
		Requests struct {
			Nodes []struct {
				Author      *actor
				Commit      *struct{ Oid githubv4.GitObjectID }
				SubmittedAt *githubv4.DateTime
			}
		} `graphql:"requests: reviews(last: 50, states: [CHANGES_REQUESTED])"`
	} `graphql:"... on PullRequest"`
}

// search runs q over at most recordPages pages and returns every pull request node.
func (g *GitHub) search(ctx context.Context, q string) ([]recordNode, error) {
	var out []recordNode
	var after *githubv4.String
	for range recordPages {
		var r struct {
			Search struct {
				IssueCount int
				Nodes      []recordNode
				PageInfo   struct {
					HasNextPage bool
					EndCursor   githubv4.String
				}
			} `graphql:"search(type: ISSUE, first: 50, after: $after, query: $q)"`
		}
		err := g.v4.Query(ctx, &r, map[string]any{"q": githubv4.String(q), "after": after})
		g.mark(err)
		if err != nil {
			return nil, wrap("search pull request records", err)
		}
		if r.Search.IssueCount > recordPages*50 { // known on the first page: the rest is never read
			return nil, ErrRecordsTruncated
		}
		for _, n := range r.Search.Nodes {
			if n.PullRequest.Labels.PageInfo.HasNextPage {
				return nil, ErrLabelsTruncated
			}
		}
		out = append(out, r.Search.Nodes...)
		if !r.Search.PageInfo.HasNextPage {
			return out, nil
		}
		c := r.Search.PageInfo.EndCursor
		after = &c
	}
	return nil, ErrRecordsTruncated
}

func labels(n recordNode) []evidence.Label {
	var out []evidence.Label
	for _, l := range n.PullRequest.Labels.Nodes {
		out = append(out, evidence.Label{Name: l.Name})
	}
	return out
}

// MergedRecords are the merged pull requests matching filter (search qualifiers the caller builds
// from config, never from a request), in the shape shadow-merge-tally.sh reads from gh.
func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
	return g.records(ctx, "is:merged "+filter)
}

// UnmergedRecords are the open and closed pull requests matching filter, as MergedRecords reads the
// merged ones.
func (g *GitHub) UnmergedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
	return g.records(ctx, "is:unmerged "+filter)
}

func (g *GitHub) records(ctx context.Context, filter string) ([]evidence.PR, error) {
	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s is:pr %s", g.owner, g.name, filter))
	if err != nil {
		return nil, err
	}
	out := make([]evidence.PR, 0, len(nodes))
	for _, n := range nodes {
		p := n.PullRequest
		pr := evidence.PR{Number: p.Number, State: p.State, HeadRefOid: p.HeadRefOid, BaseRefName: p.BaseRefName, Labels: labels(n)}
		if p.MergeCommit != nil {
			pr.MergeCommitOid = string(p.MergeCommit.Oid)
		}
		if p.MergedAt != nil {
			pr.MergedAt = p.MergedAt.Time
		}
		if p.MergedBy != nil {
			pr.MergedBy = &evidence.Actor{Login: p.MergedBy.login()}
		}
		for _, c := range p.Comments.Nodes {
			pr.Comments = append(pr.Comments, evidence.Comment{Author: evidence.Actor{Login: c.Author.login()}, CreatedAt: c.CreatedAt.Time, Body: c.Body})
		}
		for _, r := range p.Reviews.Nodes {
			if r.Commit == nil {
				continue
			}
			a := evidence.Approval{Login: r.Author.login(), Commit: string(r.Commit.Oid)}
			if r.SubmittedAt != nil {
				a.SubmittedAt = r.SubmittedAt.Time
			}
			pr.Approvals = append(pr.Approvals, a)
		}
		for _, r := range p.Requests.Nodes {
			if r.Commit == nil {
				continue
			}
			q := evidence.Request{Login: r.Author.login(), Commit: string(r.Commit.Oid)}
			if r.SubmittedAt != nil {
				q.SubmittedAt = r.SubmittedAt.Time
			}
			pr.Requests = append(pr.Requests, q)
		}
		out = append(out, pr)
	}
	return out, nil
}

// RevertRecords are the pull requests titled Revert, any state: the script's reverts_of.
func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
	return g.reverts(ctx, "is:pr")
}

// MergedReverts are the merged pull requests titled Revert, which the breaker counts. RevertRecords'
// bound covers open and closed ones too, and anyone can add those.
func (g *GitHub) MergedReverts(ctx context.Context) ([]evidence.Revert, error) {
	return g.reverts(ctx, "is:pr is:merged")
}

func (g *GitHub) reverts(ctx context.Context, state string) ([]evidence.Revert, error) {
	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s %s Revert in:title", g.owner, g.name, state))
	if err != nil {
		return nil, err
	}
	out := make([]evidence.Revert, 0, len(nodes))
	for _, n := range nodes {
		p := n.PullRequest
		r := evidence.Revert{Number: p.Number, Body: p.Body, State: p.State, Labels: labels(n), Editor: p.Editor.login()}
		if p.MergedAt != nil {
			r.MergedAt = p.MergedAt.Time
		}
		if p.LastEditedAt != nil {
			r.EditedAt = p.LastEditedAt.Time
		}
		out = append(out, r)
	}
	return out, nil
}
