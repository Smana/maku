// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"time"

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
// enough that the newest 50 comments of each stay a bounded answer. The few pull requests with more have
// them read apart (whole).
const recordPages = 10

type recordNode struct {
	PullRequest pullRecord `graphql:"... on PullRequest"`
}

type pullRecord struct {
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
	Comments commentPage `graphql:"comments(last: 50)"`
	Reviews  struct {
		Nodes []struct {
			Author      *actor
			Commit      *struct{ Oid githubv4.GitObjectID }
			SubmittedAt *githubv4.DateTime
		}
	} `graphql:"reviews(last: 20, states: [APPROVED])"`
	// Requests are the reviews still standing: a dismissed one has another state, and is in Timeline.
	Requests struct {
		Nodes []struct {
			Author      *actor
			Commit      *struct{ Oid githubv4.GitObjectID }
			SubmittedAt *githubv4.DateTime
		}
		PageInfo struct{ HasPreviousPage bool }
	} `graphql:"requests: reviews(last: 50, states: [CHANGES_REQUESTED])"`
	// Timeline is who labelled it, and who dismissed a request for changes.
	Timeline struct {
		Nodes []struct {
			Typename  string     `graphql:"__typename"`
			Labeled   labelEvent `graphql:"... on LabeledEvent"`
			Unlabeled labelEvent `graphql:"... on UnlabeledEvent"`
			Dismissed struct {
				Actor               *actor
				PreviousReviewState string
				Review              *struct {
					Author      *actor
					Commit      *struct{ Oid githubv4.GitObjectID }
					SubmittedAt *githubv4.DateTime
				}
			} `graphql:"... on ReviewDismissedEvent"`
		}
		PageInfo struct{ HasPreviousPage bool }
	} `graphql:"timeline: timelineItems(last: 100, itemTypes: [LABELED_EVENT, UNLABELED_EVENT, REVIEW_DISMISSED_EVENT])"`
}

type commentPage struct {
	Nodes []struct {
		ID        string
		Author    *actor
		CreatedAt githubv4.DateTime
		Body      string
		// The last edit, nil when nobody edited it.
		LastEditedAt *githubv4.DateTime
		Editor       *actor
	}
	PageInfo struct {
		HasPreviousPage bool
		StartCursor     githubv4.String
	}
}

func (p commentPage) comments() []evidence.Comment {
	var out []evidence.Comment
	for _, c := range p.Nodes {
		e := evidence.Comment{Node: c.ID, Author: evidence.Actor{Login: c.Author.login()}, CreatedAt: c.CreatedAt.Time, Body: c.Body}
		if c.LastEditedAt != nil {
			e.EditedAt, e.Editor = c.LastEditedAt.Time, c.Editor.login()
		}
		out = append(out, e)
	}
	return out
}

type labelEvent struct {
	CreatedAt githubv4.DateTime
	Actor     *actor
	Label     struct{ Name string }
}

// events are n's label events, oldest first, and whether older ones are unread.
func events(n recordNode) ([]evidence.LabelEvent, bool) {
	var out []evidence.LabelEvent
	add := func(e labelEvent, removed bool) {
		out = append(out, evidence.LabelEvent{Actor: e.Actor.login(), Label: e.Label.Name, At: e.CreatedAt.Time, Removed: removed})
	}
	for _, e := range n.PullRequest.Timeline.Nodes {
		switch e.Typename {
		case "LabeledEvent":
			add(e.Labeled, false)
		case "UnlabeledEvent":
			add(e.Unlabeled, true)
		}
	}
	return out, n.PullRequest.Timeline.PageInfo.HasPreviousPage
}

// search runs q over at most recordPages pages and returns every pull request node.
func (g *GitHub) search(ctx context.Context, kind githubv4.SearchType, q string) ([]recordNode, error) {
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
			} `graphql:"search(type: $type, first: 50, after: $after, query: $q)"`
		}
		err := g.v4.Query(ctx, &r, map[string]any{"type": kind, "q": githubv4.String(q), "after": after})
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
	nodes, err := g.search(ctx, githubv4.SearchTypeIssue, fmt.Sprintf("repo:%s/%s is:pr %s", g.owner, g.name, filter))
	if err != nil {
		return nil, err
	}
	out := make([]evidence.PR, 0, len(nodes))
	for _, n := range nodes {
		pr, err := g.whole(ctx, n)
		if err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, nil
}

// whole is n's record with every comment: anyone can write enough of them to push the factory's own past
// the 50 a search returns. Past maxCommentPages more pages it keeps those 50, and CommentsCut. Each page
// starts at a comment, not at a count: one deleted meanwhile hides no other.
func (g *GitHub) whole(ctx context.Context, n recordNode) (evidence.PR, error) {
	pr := record(n)
	page, all := n.PullRequest.Comments.PageInfo, pr.Comments
	for range maxCommentPages {
		if !page.HasPreviousPage {
			break
		}
		vars, err := g.vars(pr.Number)
		if err != nil {
			return evidence.PR{}, err
		}
		vars["before"] = page.StartCursor
		var q struct {
			Repository struct {
				PullRequest struct {
					Comments commentPage `graphql:"comments(last: 100, before: $before)"`
				} `graphql:"pullRequest(number: $number)"`
			} `graphql:"repository(owner: $owner, name: $name)"`
		}
		err = g.v4.Query(ctx, &q, vars)
		g.mark(err)
		if err != nil {
			return evidence.PR{}, wrap("read a pull request's comments", err)
		}
		older := q.Repository.PullRequest.Comments
		all, page = append(older.comments(), all...), older.PageInfo
	}
	if page.HasPreviousPage {
		pr.CommentsCut = true
		return pr, nil
	}
	pr.Comments = all
	return pr, nil
}

func record(n recordNode) evidence.PR {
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
	pr.Comments = p.Comments.comments()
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
	cut := p.Requests.PageInfo.HasPreviousPage
	for _, r := range p.Requests.Nodes {
		if r.Commit == nil { // what it was made on is unread: it may be a wrong call
			cut = true
			continue
		}
		q := evidence.Request{Login: r.Author.login(), Commit: string(r.Commit.Oid)}
		if r.SubmittedAt != nil {
			q.SubmittedAt = r.SubmittedAt.Time
		}
		pr.Requests = append(pr.Requests, q)
	}
	var older bool
	pr.LabelEvents, older = events(n)
	pr.EventsCut = cut || older
	for _, e := range p.Timeline.Nodes {
		d := e.Dismissed
		if e.Typename != "ReviewDismissedEvent" || d.PreviousReviewState != "CHANGES_REQUESTED" {
			continue
		}
		if d.Review == nil || d.Review.Commit == nil { // whose request, or on what, is unread
			pr.EventsCut = true
			continue
		}
		q := evidence.Request{Login: d.Review.Author.login(), Commit: string(d.Review.Commit.Oid), Dismissed: true, DismissedBy: d.Actor.login()}
		if d.Review.SubmittedAt != nil {
			q.SubmittedAt = d.Review.SubmittedAt.Time
		}
		pr.Requests = append(pr.Requests, q)
	}
	return pr
}

// Record is pull request number as MergedRecords reads it, for one no search finds any more.
func (g *GitHub) Record(ctx context.Context, number int) (evidence.PR, error) {
	vars, err := g.vars(number)
	if err != nil {
		return evidence.PR{}, err
	}
	var q struct {
		Repository struct {
			PullRequest pullRecord `graphql:"pullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	err = g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return evidence.PR{}, wrap("read a pull request's record", err)
	}
	n := recordNode{PullRequest: q.Repository.PullRequest}
	if n.PullRequest.Labels.PageInfo.HasNextPage {
		return evidence.PR{}, ErrLabelsTruncated
	}
	return g.whole(ctx, n)
}

// RevertRecords are the pull requests that may be reverts, any state: see reverts.
func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
	return g.reverts(ctx, "is:pr")
}

// MergedReverts are the ones merged on since's day or later, which the breaker counts. RevertRecords'
// bound covers open and closed ones too, and anyone can add those.
func (g *GitHub) MergedReverts(ctx context.Context, since time.Time) ([]evidence.Revert, error) {
	return g.reverts(ctx, "is:pr is:merged merged:>="+since.UTC().Format(time.DateOnly))
}

// searchAdvanced is the only search that knows OR. githubv4 has no constant for it yet.
const searchAdvanced githubv4.SearchType = "ISSUE_ADVANCED"

// reverts are found by any one of title, branch and text: anyone who can write changes the title and the
// text after the merge, but not the branch, which GitHub's Revert button starts with "revert-".
func (g *GitHub) reverts(ctx context.Context, state string) ([]evidence.Revert, error) {
	nodes, err := g.search(ctx, searchAdvanced, fmt.Sprintf(`repo:%s/%s %s ((Revert in:title) OR head:revert OR ("Reverts %s/%s" in:body))`,
		g.owner, g.name, state, g.owner, g.name))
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
		r.LabelEvents, r.EventsCut = events(n)
		if p.LastEditedAt != nil {
			r.EditedAt = p.LastEditedAt.Time
		}
		out = append(out, r)
	}
	return out, nil
}

// BodyVersions are the newest 100 texts of pull request number, one per edit. GitHub calls each whole
// text a diff, and forgets it when somebody deletes that edit.
func (g *GitHub) BodyVersions(ctx context.Context, number int) ([]evidence.BodyVersion, error) {
	vars, err := g.vars(number)
	if err != nil {
		return nil, err
	}
	var q struct {
		Repository struct {
			PullRequest struct {
				UserContentEdits bodyEdits `graphql:"userContentEdits(first: 100)"`
			} `graphql:"pullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	err = g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return nil, wrap("read a pull request's edits", err)
	}
	return q.Repository.PullRequest.UserContentEdits.versions(), nil
}

// CommentVersions are a comment's newest 100 texts by its GraphQL id, as BodyVersions; the first is what
// its author posted.
func (g *GitHub) CommentVersions(ctx context.Context, node string) ([]evidence.BodyVersion, error) {
	var q struct {
		Node struct {
			Comment struct {
				UserContentEdits bodyEdits `graphql:"userContentEdits(first: 100)"`
			} `graphql:"... on IssueComment"`
		} `graphql:"node(id: $id)"`
	}
	err := g.v4.Query(ctx, &q, map[string]any{"id": githubv4.ID(node)})
	g.mark(err)
	if err != nil {
		return nil, wrap("read a comment's edits", err)
	}
	return q.Node.Comment.UserContentEdits.versions(), nil
}

// CommentEditor is who edited a comment last and when, by its GraphQL id: a zero time when nobody did, and
// "" for an account that is gone.
func (g *GitHub) CommentEditor(ctx context.Context, node string) (login string, at time.Time, err error) {
	var q struct {
		Node struct {
			Comment struct {
				LastEditedAt *githubv4.DateTime
				Editor       *actor
			} `graphql:"... on IssueComment"`
		} `graphql:"node(id: $id)"`
	}
	err = g.v4.Query(ctx, &q, map[string]any{"id": githubv4.ID(node)})
	g.mark(err)
	if err != nil {
		return "", time.Time{}, wrap("read a comment's editor", err)
	}
	if c := q.Node.Comment; c.LastEditedAt != nil {
		return c.Editor.login(), c.LastEditedAt.Time, nil
	}
	return "", time.Time{}, nil
}

type bodyEdits struct {
	Nodes []struct {
		EditedAt githubv4.DateTime
		Editor   *actor
		Diff     *string
	}
}

func (es bodyEdits) versions() []evidence.BodyVersion {
	var out []evidence.BodyVersion
	for _, e := range es.Nodes {
		v := evidence.BodyVersion{At: e.EditedAt.Time, Editor: e.Editor.login(), Gone: e.Diff == nil}
		if e.Diff != nil {
			v.Text = *e.Diff
		}
		out = append(out, v)
	}
	return out
}

// ClosedBy is who closed pull request number, and when: what an ended audit needs (evidence.AuditSource).
func (g *GitHub) ClosedBy(ctx context.Context, number int) (string, time.Time, error) {
	st, err := g.IssueState(ctx, number)
	return st.ClosedBy, st.ClosedAt, err
}

// Change is the fingerprint of pull request number's change, "" when GitHub will never show it whole.
func (g *GitHub) Change(ctx context.Context, number int) (string, error) {
	fs, err := g.PullFiles(ctx, number)
	if errors.Is(err, ErrDiffTooLarge) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return Fingerprint(fs), nil
}
