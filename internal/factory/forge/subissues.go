// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/go-github/v92/github"
	"github.com/shurcooL/githubv4"
)

// maxSubIssueCache bounds the sub-issue ETag cache: past it the cache is dropped whole, and the
// next reads are plain 200s.
const maxSubIssueCache = 4096

// SubIssue is one direct sub-issue of an issue, as REST lists it.
type SubIssue struct {
	// Repository is the sub-issue's own owner/name, which may differ from its parent's.
	Repository string
	Number     int
	Title      string
	URL        string
	State      string // open | closed
	// StateReason is GitHub's state_reason (completed | not_planned | reopened | ""), lowercased.
	StateReason string
	Labels      []string
	// Children is how many sub-issues it has itself, -1 when GitHub did not say.
	Children int
	// UpdatedAt is GitHub's updated_at: the caller's cue that the issue changed.
	UpdatedAt time.Time
}

// LinkedPR is a pull request GitHub links to an issue as closing it.
type LinkedPR struct {
	Repository string // owner/name
	Number     int
	State      string // open | closed | merged
	URL        string
	MergedAt   time.Time // zero while it has not merged
}

type subCacheEntry struct {
	etag  string
	items []SubIssue
}

// SubIssues lists issue number's direct sub-issues: one page of 100, a pull request left out. It
// keeps the last ETag per issue and sends If-None-Match, so an unchanged list answers 304 and
// spends no primary rate-limit quota, as Labeled does.
func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error) {
	const doing = "list sub-issues"
	if number < 1 {
		return nil, fmt.Errorf("forge: %d is not an issue number", number)
	}
	g.subMu.Lock()
	cached, hasCache := g.subs[number]
	g.subMu.Unlock()

	u := fmt.Sprintf("repos/%s/%s/issues/%d/sub_issues?per_page=100", g.owner, g.name, number)
	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, wrap(doing, err)
	}
	if hasCache && cached.etag != "" {
		req.Header.Set("If-None-Match", cached.etag)
	}
	var iss []*github.Issue
	resp, err := g.rest.Do(req, &iss)
	if resp != nil && resp.StatusCode == http.StatusNotModified && hasCache {
		g.mark(nil)
		return cloneSubIssues(cached.items), nil
	}
	g.mark(err)
	if err != nil {
		g.subMu.Lock()
		delete(g.subs, number)
		g.subMu.Unlock()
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
			Title:       i.GetTitle(),
			URL:         i.GetHTMLURL(),
			State:       strings.ToLower(i.GetState()),
			StateReason: strings.ToLower(i.GetStateReason()),
			Children:    -1,
			UpdatedAt:   i.GetUpdatedAt().Time,
		}
		if i.SubIssuesSummary != nil {
			s.Children = i.SubIssuesSummary.GetTotal()
		}
		for _, l := range i.Labels {
			s.Labels = append(s.Labels, l.GetName())
		}
		out = append(out, s)
	}
	var etag string
	if resp != nil {
		etag = resp.Header.Get("ETag")
	}
	g.subMu.Lock()
	switch etag {
	case "":
		delete(g.subs, number)
	default:
		if g.subs == nil || len(g.subs) >= maxSubIssueCache {
			g.subs = make(map[int]subCacheEntry)
		}
		g.subs[number] = subCacheEntry{etag: etag, items: cloneSubIssues(out)}
	}
	g.subMu.Unlock()
	return out, nil
}

func cloneSubIssues(in []SubIssue) []SubIssue {
	out := make([]SubIssue, len(in))
	for i, s := range in {
		s.Labels = slices.Clone(s.Labels)
		out[i] = s
	}
	return out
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
							Number     int
							State      string
							URL        string `graphql:"url"`
							MergedAt   *githubv4.DateTime
							Repository struct {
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
		out = append(out, l)
	}
	return out, nil
}
