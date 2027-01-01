// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/go-github/v92/github"
	"github.com/shurcooL/githubv4"
)

// SubIssue is one direct sub-issue of an issue, as REST lists it.
type SubIssue struct {
	// Repository is the sub-issue's own owner/name, which may differ from its parent's.
	Repository string
	Number     int
	// ID is its database id, which AddSubIssue takes.
	ID    int64
	Title string
	URL   string
	State string // open | closed
	// StateReason is GitHub's state_reason (completed | not_planned | reopened | ""), lowercased.
	StateReason string
	Labels      []string
	// Children is how many sub-issues it has itself, -1 when GitHub did not say.
	Children int
	// UpdatedAt is GitHub's updated_at: the caller's cue that the issue changed.
	UpdatedAt time.Time
	// ClosedAt is when it closed, zero while it is open.
	ClosedAt time.Time
	// NodeID is GitHub's id for it, what Blockers asks with.
	NodeID string
	// Blockers is how many issues block it as GitHub counts them: closed ones too, and those it does not
	// list to this factory.
	Blockers int
}

// Blocker is an issue that another one's "blocked by" link names.
type Blocker struct {
	Repository  string // owner/name
	Number      int
	State       string    // open | closed
	StateReason string    // as SubIssue's
	ClosedAt    time.Time // zero while it is open
}

// LinkedPR is a pull request GitHub links to an issue as closing it.
type LinkedPR struct {
	Repository string // owner/name
	Number     int
	State      string // open | closed | merged
	URL        string
	MergedAt   time.Time // zero while it has not merged
	// MergeCommitSHA is what it merged as, as PR's.
	MergeCommitSHA string
}

// SubIssues lists issue number's direct sub-issues: one page of 100, a pull request left out.
func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error) {
	const doing = "list sub-issues"
	if number < 1 {
		return nil, fmt.Errorf("forge: %d is not an issue number", number)
	}
	u := fmt.Sprintf("repos/%s/%s/issues/%d/sub_issues?per_page=100", g.owner, g.name, number)
	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, wrap(doing, err)
	}
	var iss []*github.Issue
	_, err = g.rest.Do(req, &iss)
	g.mark(err)
	if err != nil {
		return nil, wrap(doing, err)
	}
	out := make([]SubIssue, 0, len(iss))
	for _, i := range iss {
		if i.IsPullRequest() {
			continue
		}
		s := SubIssue{
			Repository:  repositoryOf(i.GetRepositoryURL(), g.owner+"/"+g.name),
			Number:      i.GetNumber(),
			ID:          i.GetID(),
			Title:       i.GetTitle(),
			URL:         i.GetHTMLURL(),
			State:       strings.ToLower(i.GetState()),
			StateReason: strings.ToLower(i.GetStateReason()),
			Children:    -1,
			UpdatedAt:   i.GetUpdatedAt().Time,
			ClosedAt:    i.GetClosedAt().Time,
			NodeID:      i.GetNodeID(),
			Blockers:    i.IssueDependenciesSummary.GetTotalBlockedBy(),
		}
		if i.SubIssuesSummary != nil {
			s.Children = i.SubIssuesSummary.GetTotal()
		}
		for _, l := range i.Labels {
			s.Labels = append(s.Labels, l.GetName())
		}
		out = append(out, s)
	}
	return out, nil
}

// Blockers are the issues that block each of ids (SubIssue.NodeID, 100 at most), by that id and in the links'
// order: one point of GitHub's hourly GraphQL allowance, however many there are. One this factory may not
// read is left out, and only SubIssue.Blockers tells.
func (g *GitHub) Blockers(ctx context.Context, ids []string) (map[string][]Blocker, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var q struct {
		Nodes []struct {
			Issue struct {
				ID        string `graphql:"id"`
				BlockedBy struct {
					Nodes []struct {
						Number      int
						State       string
						StateReason string `graphql:"stateReason"`
						ClosedAt    *githubv4.DateTime
						Repository  struct {
							NameWithOwner string `graphql:"nameWithOwner"`
						}
					}
				} `graphql:"blockedBy(first: 50)"`
			} `graphql:"... on Issue"`
		} `graphql:"nodes(ids: $ids)"`
	}
	nodes := make([]githubv4.ID, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, id)
	}
	err := g.v4.Query(ctx, &q, map[string]any{"ids": nodes})
	g.mark(err)
	if err != nil {
		return nil, wrap("read what blocks the issues", err)
	}
	out := map[string][]Blocker{}
	for _, n := range q.Nodes {
		for _, by := range n.Issue.BlockedBy.Nodes {
			b := Blocker{Repository: by.Repository.NameWithOwner, Number: by.Number, State: strings.ToLower(by.State), StateReason: strings.ToLower(by.StateReason)}
			if by.ClosedAt != nil {
				b.ClosedAt = by.ClosedAt.Time
			}
			out[n.Issue.ID] = append(out[n.Issue.ID], b)
		}
	}
	return out, nil
}

// repositoryOf is the owner/name at the end of a REST repository_url
// (https://api.github.com/repos/<owner>/<name>), or fallback when the URL is not one.
func repositoryOf(repositoryURL, fallback string) string {
	_, rest, ok := strings.Cut(repositoryURL, "/repos/")
	if !ok {
		return fallback
	}
	owner, name, ok := strings.Cut(strings.Trim(rest, "/"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return fallback
	}
	return owner + "/" + name
}

// LinkedPullRequests are the pull requests GitHub links to issue number as closing it, merged and
// closed ones included: the first five. A pull request's number has none.
func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR, error) {
	var q struct {
		Repository struct {
			Item struct {
				Issue struct {
					Linked struct {
						Nodes []struct {
							Number      int
							State       string
							URL         string `graphql:"url"`
							MergedAt    *githubv4.DateTime
							MergeCommit *struct{ Oid string }
							Repository  struct {
								NameWithOwner string `graphql:"nameWithOwner"`
							}
						}
					} `graphql:"closedByPullRequestsReferences(first: 5, includeClosedPrs: true)"`
				} `graphql:"... on Issue"`
			} `graphql:"issueOrPullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	v, err := g.vars(number)
	if err != nil {
		return nil, err
	}
	err = g.v4.Query(ctx, &q, v)
	g.mark(err)
	if err != nil {
		return nil, wrap("read linked pull requests", err)
	}
	nodes := q.Repository.Item.Issue.Linked.Nodes
	out := make([]LinkedPR, 0, len(nodes))
	for _, n := range nodes {
		l := LinkedPR{Repository: n.Repository.NameWithOwner, Number: n.Number, State: strings.ToLower(n.State), URL: n.URL}
		if n.MergedAt != nil {
			l.MergedAt = n.MergedAt.Time
		}
		if n.MergeCommit != nil {
			l.MergeCommitSHA = n.MergeCommit.Oid
		}
		out = append(out, l)
	}
	return out, nil
}
