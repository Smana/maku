// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/skills"

	"github.com/google/go-github/v92/github"
	"github.com/shurcooL/githubv4"
)

// freshFor is how recent a success must be for /readyz's "App token fresh" (§6.5).
const freshFor = 3 * time.Minute

var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// Options is how Connect reaches GitHub as the factory App.
type Options struct {
	Repository     string // owner/name: config.repository
	AppIDFile      string // config.github.appIDFile, read at each token mint
	PrivateKeyFile string // config.github.privateKeyFile, read at each token mint
	APIURL         string // https://api.github.com/ in the cluster; a test server in tests
	UserAgent      string
	HTTP           *http.Client // httpx.New: the one audited egress client
	Now            func() time.Time
	// Permissions is the installation token's scope (TW4). nil keeps the factory App's
	// permissions(); the merger connection passes MergerPermissions(), so no factory token
	// ever asks for checks:read the factory App does not hold — a mint beyond the App's
	// scope fails, which would break the factory with it.
	Permissions map[string]string
}

// labelKey identifies one conditional Labeled list query (D2).
type labelKey struct {
	label string
	state string
}

type labelCacheEntry struct {
	etag  string
	items []Item
}

// GitHub is the forge on one repository, as one App installation.
type GitHub struct {
	rest        *github.Client
	v4          *githubv4.Client
	tokens      TokenSource
	api         *url.URL
	plain       *http.Client // o.HTTP, never carrying the token: artifact downloads off the API host
	agent       string
	owner, name string
	now         func() time.Time
	last        atomic.Int64 // unix nanoseconds of the last successful call; 0 before any
	called      atomic.Bool  // a call was made, whatever it answered
	labeledMu   sync.Mutex
	labeled     map[labelKey]labelCacheEntry
	subMu       sync.Mutex
	subs        map[int]subCacheEntry // SubIssues' ETag cache, by issue number
}

// Connect authenticates as the App, finds its installation on the repository and mints the first
// installation token, so a key GitHub refuses or an App not installed fails startup. Every later
// call goes through o.HTTP, as that installation. It refuses anything but an https API URL.
func Connect(ctx context.Context, o Options) (*GitHub, error) {
	api, err := checkOptions(o)
	if err != nil {
		return nil, err
	}
	owner, name, _ := strings.Cut(o.Repository, "/")
	return connect(ctx, o, api, &tokens{api: api, hc: o.HTTP, owner: owner, name: name, agent: o.UserAgent,
		idFile: o.AppIDFile, keyFile: o.PrivateKeyFile, now: o.Now, perms: o.Permissions})
}

// ConnectTokens is Connect with every call's token from src instead of the App key: the
// publisher's connection, whose token the factory's minter mints from the agents App (hardening
// HR11, v4 D10). o's App files and Permissions are unused. The first token is asked at once,
// so a source that cannot mint fails the connect.
func ConnectTokens(ctx context.Context, o Options, src TokenSource) (*GitHub, error) {
	if src == nil {
		return nil, errors.New("forge: a token source is required")
	}
	api, err := checkOptions(o)
	if err != nil {
		return nil, err
	}
	return connect(ctx, o, api, src)
}

func checkOptions(o Options) (*url.URL, error) {
	api, err := url.Parse(o.APIURL)
	switch {
	case !repoRE.MatchString(o.Repository):
		return nil, fmt.Errorf("forge: repository %q is not owner/name", o.Repository)
	case err != nil || api.Scheme != "https" || api.Host == "" || api.User != nil:
		return nil, errors.New("forge: the API URL must be https://<host>/, without credentials")
	case o.HTTP == nil || o.HTTP.Transport == nil:
		return nil, errors.New("forge: an HTTP client from httpx.New is required")
	case o.Now == nil:
		return nil, errors.New("forge: a clock is required")
	case o.UserAgent == "":
		return nil, errors.New("forge: GitHub requires a user agent")
	}
	if !strings.HasSuffix(api.Path, "/") {
		api.Path += "/"
	}
	return api, nil
}

func connect(ctx context.Context, o Options, api *url.URL, src TokenSource) (*GitHub, error) {
	owner, name, _ := strings.Cut(o.Repository, "/")
	g := &GitHub{api: api, plain: o.HTTP, agent: o.UserAgent, owner: owner, name: name, now: o.Now, tokens: src}
	hc := g.authed(o.HTTP)
	base := api.String()
	var err error
	if g.rest, err = github.NewClient(github.WithHTTPClient(hc), github.WithURLs(&base, &base),
		github.WithUserAgent(o.UserAgent)); err != nil {
		return nil, fmt.Errorf("forge: %w", err)
	}
	v4hc := *hc
	v4hc.Transport = statusRT{base: hc.Transport}
	g.v4 = githubv4.NewEnterpriseClient(api.JoinPath("graphql").String(), &v4hc)
	if _, err := g.tokens.Token(ctx); err != nil {
		return nil, fmt.Errorf("forge: %w", err)
	}
	g.mark(nil)
	return g, nil
}

// authed is base with the installation token added on requests to the API host only.
func (g *GitHub) authed(base *http.Client) *http.Client {
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport // never in the binary: Connect requires httpx's transport
	}
	return &http.Client{Timeout: base.Timeout, CheckRedirect: base.CheckRedirect, Jar: base.Jar,
		Transport: &auth{base: rt, host: g.api.Host, agent: g.agent, tokens: g.tokens}}
}

func (g *GitHub) mark(err error) {
	g.called.Store(true)
	if err == nil {
		g.last.Store(g.now().UnixNano())
	}
}

// Healthy backs /readyz ("App token fresh", §6.5): a call succeeded in the freshFor before now.
func (g *GitHub) Healthy(now time.Time) bool {
	t := g.last.Load()
	if t == 0 {
		return false
	}
	d := now.Sub(time.Unix(0, t))
	return d >= 0 && d < freshFor
}

// Checked is whether any call was made yet: before the first, Healthy's false says nothing
// about GitHub.
func (g *GitHub) Checked() bool { return g.called.Load() }

// Ping runs on every replica every minute; the rate-limit endpoint costs no quota.
func (g *GitHub) Ping(ctx context.Context) error {
	_, _, err := g.rest.RateLimit.Get(ctx)
	g.mark(err)
	return wrap("ping", err)
}

// Labeled lists the issues and pull requests carrying label: one page of 100, since the
// factory removes the trigger label on every decision (R4). It caches the last ETag per
// (label, state) and sends If-None-Match so unchanged polls answer 304 without spending
// primary rate-limit quota.
func (g *GitHub) Labeled(ctx context.Context, label string) ([]Item, error) {
	state := "open"
	if label == "factory/revert" || label == "factory/wrong" { // both land on merged pull requests, which are closed (§6.4, CS6)
		state = "all"
	}
	key := labelKey{label: label, state: state}
	g.labeledMu.Lock()
	cached, hasCache := g.labeled[key]
	g.labeledMu.Unlock()

	q := url.Values{
		"state":    {state},
		"labels":   {label},
		"per_page": {"100"},
	}
	u := fmt.Sprintf("repos/%s/%s/issues?%s", g.owner, g.name, q.Encode())
	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, wrap("list labelled issues", err)
	}
	if hasCache && cached.etag != "" {
		req.Header.Set("If-None-Match", cached.etag)
	}

	var iss []*github.Issue
	resp, err := g.rest.Do(req, &iss)
	if resp != nil && resp.StatusCode == http.StatusNotModified && hasCache {
		g.mark(nil)
		out := make([]Item, len(cached.items))
		copy(out, cached.items)
		return out, nil
	}
	g.mark(err)
	if err != nil {
		g.labeledMu.Lock()
		delete(g.labeled, key)
		g.labeledMu.Unlock()
		return nil, wrap("list labelled issues", err)
	}
	var etag string
	if resp != nil {
		etag = resp.Header.Get("ETag")
	}
	// The wrong calls only ever grow, so they are read whole (CS6). A first page's ETag says nothing
	// of the others: such a listing is not cached.
	for page := 1; label == "factory/wrong" && resp != nil && resp.NextPage != 0; page++ {
		etag = ""
		if page == labelledPages {
			return nil, ErrPagesTruncated
		}
		q.Set("page", strconv.Itoa(resp.NextPage))
		req, err := g.rest.NewRequest(ctx, http.MethodGet, fmt.Sprintf("repos/%s/%s/issues?%s", g.owner, g.name, q.Encode()), nil)
		if err != nil {
			return nil, wrap("list labelled issues", err)
		}
		var more []*github.Issue
		resp, err = g.rest.Do(req, &more)
		g.mark(err)
		if err != nil {
			return nil, wrap("list labelled issues", err)
		}
		iss = append(iss, more...)
	}
	if label == "factory/wrong" && len(iss) >= 100 {
		etag = "" // a full page: the next label lands on a second one, and this one would not change
	}
	out := make([]Item, 0, len(iss))
	for _, i := range iss {
		out = append(out, Item{Number: i.GetNumber(), PullRequest: i.IsPullRequest(), Title: i.GetTitle(), URL: i.GetHTMLURL()})
	}
	g.labeledMu.Lock()
	if etag != "" {
		if g.labeled == nil {
			g.labeled = make(map[labelKey]labelCacheEntry)
		}
		g.labeled[key] = labelCacheEntry{etag: etag, items: slices.Clone(out)}
	} else {
		delete(g.labeled, key)
	}
	g.labeledMu.Unlock()
	return out, nil
}

// LabelEvents are the times label was added to an issue, oldest first; at most ten pages of 100.
// Past them it returns what it read and ErrEventsTruncated: GitHub lists events oldest first, so
// the unread ones are the newest.
func (g *GitHub) LabelEvents(ctx context.Context, number int, label string) ([]LabelEvent, error) {
	return g.labelEvents(ctx, number, func(e LabelEvent) bool { return strings.EqualFold(e.Label, label) }, false)
}

// LabelHistory is label's complete add/remove history, oldest first, capped as LabelEvents.
func (g *GitHub) LabelHistory(ctx context.Context, number int, label string) ([]LabelEvent, error) {
	return g.labelEvents(ctx, number, func(e LabelEvent) bool { return strings.EqualFold(e.Label, label) }, true)
}

// LabelEventsBy are every label actor added to an issue or pull request at or after since,
// whatever the label, oldest first (hardening HR1: the labels a run added); capped as LabelEvents.
func (g *GitHub) LabelEventsBy(ctx context.Context, number int, actor string, since time.Time) ([]LabelEvent, error) {
	return g.labelEvents(ctx, number, func(e LabelEvent) bool { return SameLogin(e.Actor, actor) && !e.At.Before(since) }, false)
}

// labelEvents are the label events of an issue that keep accepts, oldest first; at most ten pages
// of 100, then ErrEventsTruncated with what was read. removals includes unlabeled events beside
// labeled ones; otherwise removals are ignored.
func (g *GitHub) labelEvents(ctx context.Context, number int, keep func(LabelEvent) bool, removals bool) ([]LabelEvent, error) {
	var out []LabelEvent
	opt := &github.ListOptions{PerPage: 100}
	truncated := true
	for range 10 {
		evs, resp, err := g.rest.Issues.ListIssueEvents(ctx, g.owner, g.name, number, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list issue events", err)
		}
		for _, e := range evs {
			kind := e.GetEvent()
			if kind != "labeled" && (!removals || kind != "unlabeled") {
				continue
			}
			if le := (LabelEvent{Actor: e.GetActor().GetLogin(), Label: e.GetLabel().GetName(), At: e.GetCreatedAt().Time, Removed: kind == "unlabeled"}); keep(le) {
				out = append(out, le)
			}
		}
		if resp.NextPage == 0 {
			truncated = false
			break
		}
		opt.Page = resp.NextPage
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if truncated {
		return out, ErrEventsTruncated
	}
	return out, nil
}

// Comment posts body on an issue or pull request.
func (g *GitHub) Comment(ctx context.Context, number int, body string) error {
	_, err := g.CommentWithID(ctx, number, body)
	return err
}

// CommentWithID posts body on an issue or pull request and returns the created comment's stable id.
func (g *GitHub) CommentWithID(ctx context.Context, number int, body string) (int64, error) {
	c, _, err := g.rest.Issues.CreateComment(ctx, g.owner, g.name, number, github.IssueCommentRequest{Body: body})
	g.mark(err)
	if err != nil {
		return 0, permanent("comment", err)
	}
	return c.GetID(), nil
}

// EditComment replaces the body of the issue or pull request comment with id.
func (g *GitHub) EditComment(ctx context.Context, id int64, body string) error {
	_, _, err := g.rest.Issues.UpdateComment(ctx, g.owner, g.name, id, github.IssueCommentRequest{Body: body})
	g.mark(err)
	return permanent("edit comment", err)
}

// recentComments is how many of an issue's newest comments RecentComments returns.
const recentComments = 50

// RecentComments are the 50 newest comments, newest first (R22 searches them for its marker).
// GitHub lists an issue's comments by ascending id and ignores sort and direction there (review
// R1), so the newest are on the last page, and on the one before it when the last is short: one
// to three calls.
func (g *GitHub) RecentComments(ctx context.Context, number int) ([]Comment, error) {
	page := func(n int) ([]*github.IssueComment, *github.Response, error) {
		cs, resp, err := g.rest.Issues.ListComments(ctx, g.owner, g.name, number,
			&github.IssueListCommentsOptions{ListOptions: github.ListOptions{PerPage: 100, Page: n}})
		g.mark(err)
		if err != nil {
			return nil, nil, permanent("list comments", err)
		}
		return cs, resp, nil
	}
	cs, resp, err := page(1)
	if err != nil {
		return nil, err
	}
	if last := resp.LastPage; last > 1 {
		if cs, _, err = page(last); err != nil {
			return nil, err
		}
		if len(cs) < recentComments {
			prev, _, err := page(last - 1)
			if err != nil {
				return nil, err
			}
			cs = append(prev, cs...)
		}
	}
	cs = cs[max(len(cs)-recentComments, 0):]
	out := make([]Comment, 0, len(cs))
	for i := len(cs) - 1; i >= 0; i-- {
		out = append(out, restComment(cs[i]))
	}
	return out, nil
}

// maxCommentPages bounds AllComments: 2,000 comments on one issue or pull request.
const maxCommentPages = 20

// AllComments are every comment on an issue or pull request, newest first, up to maxCommentPages
// pages of 100.
func (g *GitHub) AllComments(ctx context.Context, number int) ([]Comment, error) {
	var out []Comment
	opt := &github.IssueListCommentsOptions{ListOptions: github.ListOptions{PerPage: 100}}
	for range maxCommentPages {
		cs, resp, err := g.rest.Issues.ListComments(ctx, g.owner, g.name, number, opt)
		g.mark(err)
		if err != nil {
			return nil, permanent("list comments", err)
		}
		for _, c := range cs {
			out = append(out, restComment(c))
		}
		if resp.NextPage == 0 {
			break
		}
		opt.Page = resp.NextPage
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// restComment is a REST issue comment as the forge reads one.
func restComment(c *github.IssueComment) Comment {
	return Comment{ID: c.GetID(), NodeID: c.GetNodeID(), Author: c.GetUser().GetLogin(), Association: c.GetAuthorAssociation(), Body: c.GetBody(),
		At: c.GetCreatedAt().Time, Edited: c.GetUpdatedAt().After(c.GetCreatedAt().Time)}
}

// AddLabels adds labels to an issue or pull request.
func (g *GitHub) AddLabels(ctx context.Context, number int, labels ...string) error {
	_, _, err := g.rest.Issues.AddLabelsToIssue(ctx, g.owner, g.name, number, labels)
	g.mark(err)
	return wrap("add labels", err)
}

// editPages is how many pages of 100 edits ContentEdits reads before it reports ErrEditsTruncated.
const editPages = 5

// ContentEdits are every recorded edit of node's body (a pull request, an issue or a comment, by
// its GraphQL id), in GitHub's order, each with its editor: REST names none, GraphQL's
// userContentEdits does. Past editPages pages it returns what it read and ErrEditsTruncated.
func (g *GitHub) ContentEdits(ctx context.Context, node string) ([]ContentEdit, error) {
	var q struct {
		Node struct {
			Comment struct {
				UserContentEdits struct {
					PageInfo struct {
						HasNextPage bool
						EndCursor   githubv4.String
					}
					Nodes []struct {
						EditedAt githubv4.DateTime
						Editor   *actor
					}
				} `graphql:"userContentEdits(first: 100, after: $after)"`
			} `graphql:"... on Comment"`
		} `graphql:"node(id: $id)"`
	}
	vars := map[string]any{"id": githubv4.ID(node), "after": (*githubv4.String)(nil)}
	var out []ContentEdit
	for range editPages {
		err := g.v4.Query(ctx, &q, vars)
		g.mark(err)
		if err != nil {
			return nil, wrap("read a body's edits", err)
		}
		es := q.Node.Comment.UserContentEdits
		for _, e := range es.Nodes {
			c := ContentEdit{Editor: e.Editor.login(), At: e.EditedAt.Time}
			if e.Editor != nil {
				c.EditorType = e.Editor.Typename
			}
			out = append(out, c)
		}
		if !es.PageInfo.HasNextPage {
			return out, nil
		}
		vars["after"] = githubv4.NewString(es.PageInfo.EndCursor)
	}
	return out, ErrEditsTruncated
}

// Repository is the owner/name this connection is bound to.
func (g *GitHub) Repository() string { return g.owner + "/" + g.name }

// githubLogin is GitHub's login syntax, checked before a login is spliced into a path.
var githubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// Permission is login's permission on the repository as GitHub's collaborator API states it
// (admin, maintain, write, triage, read or none); GitHub's 404 — a login it does not know, or one
// with no access — is "none" (v2 D4, D5). Any other failure is an error, never an answer.
func (g *GitHub) Permission(ctx context.Context, login string) (string, error) {
	if !githubLogin.MatchString(login) {
		return "", errors.New("forge: not a GitHub login")
	}
	p, resp, err := g.rest.Repositories.GetPermissionLevel(ctx, g.owner, g.name, login)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return "none", nil
	}
	g.mark(err)
	switch {
	case err != nil:
		return "", wrap("permission", err)
	case p.GetPermission() == "":
		return "", errors.New("forge: permission: the reply has no permission")
	}
	return p.GetPermission(), nil
}

// UserLogin is GitHub user id's current login. The id is stable across a rename, the login is
// not, so the D4 lookup resolves the id each time its cache expires.
func (g *GitHub) UserLogin(ctx context.Context, id int64) (string, error) {
	if id <= 0 {
		return "", errors.New("forge: not a GitHub user id")
	}
	u, _, err := g.rest.Users.GetByID(ctx, id)
	g.mark(err)
	if err != nil {
		return "", wrap("user", err)
	}
	if u.GetLogin() == "" {
		return "", errors.New("forge: user: the reply has no login")
	}
	return u.GetLogin(), nil
}

// RemoveLabel removes a label; one already gone (404) is not an error.
func (g *GitHub) RemoveLabel(ctx context.Context, number int, label string) error {
	resp, err := g.rest.Issues.RemoveLabelForIssue(ctx, g.owner, g.name, number, label)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return nil
	}
	g.mark(err)
	return wrap("remove a label", err)
}

// CreateIssue opens an issue with these labels and returns it, with its number and the numeric id
// the sub-issues API takes (FA-8: the RunLore intake proposes one per finding; splitter SL8: a split
// opens its parts). issues:write is in the factory App's scope already.
func (g *GitHub) CreateIssue(ctx context.Context, title, body string, labels []string) (Issue, error) {
	iss, _, err := g.rest.Issues.Create(ctx, g.owner, g.name, github.CreateIssueRequest{
		Title: title, Body: new(body), Labels: labels})
	g.mark(err)
	if err != nil {
		return Issue{}, wrap("create an issue", err)
	}
	return restIssue(iss), nil
}

// RenderMarkdown is text as GitHub would show it in an issue of this repository: mode gfm, the
// repository as context, so mentions and references resolve as they would once filed. It writes
// nothing and notifies nobody. A refusal, a rate limit among them, is an error.
func (g *GitHub) RenderMarkdown(ctx context.Context, text string) (string, error) {
	html, _, err := g.rest.Markdown.Render(ctx, text, &github.MarkdownOptions{Mode: "gfm", Context: g.owner + "/" + g.name})
	g.mark(err)
	if err != nil {
		return "", wrap("render markdown", err)
	}
	return html, nil
}

// restIssue is a REST issue as the forge reads one.
func restIssue(i *github.Issue) Issue {
	out := Issue{Number: i.GetNumber(), ID: i.GetID(), URL: i.GetHTMLURL(), Title: i.GetTitle(), Body: i.GetBody(),
		State: strings.ToUpper(i.GetState()), StateReason: strings.ToLower(i.GetStateReason()), Author: i.GetUser().GetLogin(), Association: i.GetAuthorAssociation(),
		CreatedAt: i.GetCreatedAt().Time, ClosedAt: i.GetClosedAt().Time}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.GetName())
	}
	return out
}

// IssuesLabelled are the issues carrying label, open or closed: one page of 100, since a split
// opens at most five parts under one label. Pull requests are left out.
func (g *GitHub) IssuesLabelled(ctx context.Context, label string) ([]Issue, error) {
	iss, resp, err := g.rest.Issues.ListByRepo(ctx, g.owner, g.name, &github.IssueListByRepoOptions{
		State: "all", Labels: []string{label}, ListOptions: github.ListOptions{PerPage: 100}})
	g.mark(err)
	if err != nil {
		return nil, wrap("list labelled issues", err)
	}
	if resp.NextPage != 0 { // a short list would read as a missing part, and open a duplicate
		return nil, fmt.Errorf("forge: more than 100 issues carry %q", label)
	}
	var out []Issue
	for _, i := range iss {
		if !i.IsPullRequest() {
			out = append(out, restIssue(i))
		}
	}
	return out, nil
}

// OpenIssuesLabelled returns open non-PR issues carrying every label in labels (capped at one page
// of 100).
func (g *GitHub) OpenIssuesLabelled(ctx context.Context, labels ...string) ([]Issue, error) {
	iss, resp, err := g.rest.Issues.ListByRepo(ctx, g.owner, g.name, &github.IssueListByRepoOptions{
		State: "open", Labels: labels, ListOptions: github.ListOptions{PerPage: 100}})
	g.mark(err)
	if err != nil {
		return nil, wrap("list open labelled issues", err)
	}
	if resp.NextPage != 0 {
		return nil, fmt.Errorf("forge: more than 100 open issues carry %v", labels)
	}
	var out []Issue
	for _, i := range iss {
		if !i.IsPullRequest() {
			out = append(out, restIssue(i))
		}
	}
	return out, nil
}

// issuesSincePages bounds IssuesLabelledSince: 500 issues updated since the cut-off is far past any
// window the factory looks back over, and an error beyond it is loud, never a short list.
const issuesSincePages = 5

// IssuesLabelledSince are the issues carrying label, open or closed, updated at or after since:
// up to issuesSincePages pages of 100, for a label that accumulates (factory/proposed). Beyond the
// cap it is an error, as IssuesLabelled's second page is. Pull requests are left out.
func (g *GitHub) IssuesLabelledSince(ctx context.Context, label string, since time.Time) ([]Issue, error) {
	var out []Issue
	opts := &github.IssueListByRepoOptions{State: "all", Labels: []string{label}, Since: since,
		ListOptions: github.ListOptions{PerPage: 100}}
	for range issuesSincePages {
		iss, resp, err := g.rest.Issues.ListByRepo(ctx, g.owner, g.name, opts)
		g.mark(err)
		if err != nil {
			return nil, wrap("list labelled issues", err)
		}
		for _, i := range iss {
			if !i.IsPullRequest() {
				out = append(out, restIssue(i))
			}
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opts.ListOptions.Page = resp.NextPage
	}
	return nil, fmt.Errorf("forge: more than %d issues carry %q since %s", issuesSincePages*100, label, since.Format(time.RFC3339))
}

// issuesByAuthorPages bounds IssuesByAuthorSince: 200 issues opened by one login inside one run's
// window is far past any run's cap of one.
const issuesByAuthorPages = 2

// IssuesByAuthorSince are the issues login opened at or after since, open or closed, oldest first
// (hardening HR1: the issues a run filed). Pull requests are left out. It reads newest-created
// first and stops at the first one opened before since; past issuesByAuthorPages pages it returns
// what it read and ErrIssuesTruncated.
func (g *GitHub) IssuesByAuthorSince(ctx context.Context, login string, since time.Time) ([]Issue, error) {
	if !githubLogin.MatchString(strings.TrimSuffix(login, "[bot]")) {
		return nil, errors.New("forge: not a GitHub login")
	}
	var out []Issue
	opts := &github.IssueListByRepoOptions{State: "all", Creator: login, Sort: "created", Direction: "desc", Since: since,
		ListOptions: github.ListOptions{PerPage: 100}}
	done := false
	for range issuesByAuthorPages {
		iss, resp, err := g.rest.Issues.ListByRepo(ctx, g.owner, g.name, opts)
		g.mark(err)
		if err != nil {
			return nil, wrap("list an author's issues", err)
		}
		for _, i := range iss {
			if i.GetCreatedAt().Before(since) {
				done = true
				break
			}
			if !i.IsPullRequest() {
				out = append(out, restIssue(i))
			}
		}
		if done || resp.NextPage == 0 {
			done = true
			break
		}
		opts.ListOptions.Page = resp.NextPage
	}
	slices.Reverse(out)
	if !done {
		return out, ErrIssuesTruncated
	}
	return out, nil
}

// openIssuesPages bounds OpenIssuesBy: past 300 open issues it returns the oldest it read and
// ErrIssuesTruncated, so a caller working oldest first still has the oldest.
const openIssuesPages = 3

// OpenIssuesBy are the repository's open issues, oldest created first, opened by creator (a
// login, a bot's with "[bot]") or by anyone when creator is "". Pull requests are left out. Past
// openIssuesPages pages it returns what it read and ErrIssuesTruncated.
func (g *GitHub) OpenIssuesBy(ctx context.Context, creator string) ([]Issue, error) {
	if creator != "" && !githubLogin.MatchString(strings.TrimSuffix(creator, "[bot]")) {
		return nil, errors.New("forge: not a GitHub login")
	}
	opts := &github.IssueListByRepoOptions{State: "open", Creator: creator, Sort: "created", Direction: "asc",
		ListOptions: github.ListOptions{PerPage: 100}}
	var out []Issue
	for range openIssuesPages {
		iss, resp, err := g.rest.Issues.ListByRepo(ctx, g.owner, g.name, opts)
		g.mark(err)
		if err != nil {
			return nil, wrap("list open issues", err)
		}
		for _, i := range iss {
			if !i.IsPullRequest() {
				out = append(out, restIssue(i))
			}
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opts.ListOptions.Page = resp.NextPage
	}
	return out, ErrIssuesTruncated
}

// AddSubIssue shows child under parent as a GitHub sub-issue, by the child's numeric id: a view for
// people (splitter SL8); the labels are the record.
func (g *GitHub) AddSubIssue(ctx context.Context, parent int, childID int64) error {
	_, _, err := g.rest.SubIssue.Add(ctx, g.owner, g.name, int64(parent), github.SubIssueRequest{SubIssueID: childID})
	g.mark(err)
	return wrap("add a sub-issue", err)
}

// CloseIssue closes an issue as completed (splitter SL12: a parent whose parts all merged).
func (g *GitHub) CloseIssue(ctx context.Context, number int) error {
	_, _, err := g.rest.Issues.Update(ctx, g.owner, g.name, number,
		github.UpdateIssueRequest{State: new("closed"), StateReason: new("completed")})
	g.mark(err)
	return wrap("close an issue", err)
}

// CloseIssueNotPlanned closes an issue as not planned (#644: a discarded task). A GitHub App
// cannot delete an issue, so a discard closes it instead. An issue gone is a *PermanentError.
func (g *GitHub) CloseIssueNotPlanned(ctx context.Context, number int) error {
	_, _, err := g.rest.Issues.Update(ctx, g.owner, g.name, number,
		github.UpdateIssueRequest{State: new("closed"), StateReason: new("not_planned")})
	g.mark(err)
	return permanent("close an issue as not planned", err)
}

// IssueStatus is the liveness and open/closed state of a GitHub issue (#644, #811).
type IssueStatus struct {
	Gone   bool // GitHub answered 404 or 410 (deleted or no longer visible)
	Moved  bool // GitHub answered with another number or repository: the issue was transferred to another repository
	Closed bool // issue state is "closed"
	// Reason is GitHub's state_reason (e.g. "completed", "not_planned"), lowercased. A pull request
	// has none: it reads "completed" once merged, and "not_planned" when closed without merging.
	Reason string
	// ClosedAt is GitHub's closed_at; zero while open or when GitHub gave none.
	ClosedAt time.Time
	// ClosedBy is who closed it, GitHub's closed_by; "" while open or when GitHub names nobody.
	ClosedBy string
}

// IssueState reports whether issue number is gone (404 or 410) or closed on GitHub (#644, #811).
// Any other failure is an error, never an answer.
func (g *GitHub) IssueState(ctx context.Context, number int) (IssueStatus, error) {
	iss, resp, err := g.rest.Issues.Get(ctx, g.owner, g.name, number)
	if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone) {
		g.mark(nil)
		return IssueStatus{Gone: true}, nil
	}
	g.mark(err)
	if err != nil {
		return IssueStatus{}, wrap("read an issue", err)
	}
	repo := g.owner + "/" + g.name
	moved := iss.GetNumber() != 0 && iss.GetNumber() != number ||
		!strings.EqualFold(repositoryOf(iss.GetRepositoryURL(), repo), repo)
	if !moved && resp != nil && resp.Request != nil {
		if path, _, ok := strings.Cut(resp.Request.URL.Path, "/issues/"); ok {
			moved = !strings.EqualFold(repositoryOf(path, repo), repo)
		}
	}
	st := IssueStatus{
		Moved:    moved, // GitHub's 301, followed
		Closed:   strings.EqualFold(iss.GetState(), "closed"),
		Reason:   strings.ToLower(iss.GetStateReason()),
		ClosedAt: iss.GetClosedAt().Time,
		ClosedBy: iss.GetClosedBy().GetLogin(),
	}
	if pr := iss.PullRequestLinks; pr != nil && st.Closed {
		st.Reason = "not_planned"
		if pr.MergedAt != nil {
			st.Reason = "completed"
		}
	}
	return st, nil
}

// IssueID is issue number's numeric id, which the sub-issues API takes (AddSubIssue): one REST
// read. An issue that is gone, or one GitHub answers without an id, is an error.
func (g *GitHub) IssueID(ctx context.Context, number int) (int64, error) {
	iss, _, err := g.rest.Issues.Get(ctx, g.owner, g.name, number)
	g.mark(err)
	if err != nil {
		return 0, wrap("read an issue's id", err)
	}
	if iss.GetID() == 0 {
		return 0, fmt.Errorf("forge: read an issue's id: issue %d has none", number)
	}
	return iss.GetID(), nil
}

// DeleteBranch deletes branch (#644: a discarded task's agent/<task>). A branch already gone,
// which GitHub answers 422 "Reference does not exist" or 404, is no error.
func (g *GitHub) DeleteBranch(ctx context.Context, branch string) error {
	resp, err := g.rest.Git.DeleteRef(ctx, g.owner, g.name, "heads/"+branch)
	if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnprocessableEntity) {
		g.mark(nil)
		return nil
	}
	g.mark(err)
	return wrap("delete a branch", err)
}

// EditIssueBody sets an issue's body, and nothing else (SI24: a Slack answer writes a decision
// record to ## Decisions).
func (g *GitHub) EditIssueBody(ctx context.Context, number int, body string) error {
	_, _, err := g.rest.Issues.Update(ctx, g.owner, g.name, number,
		github.UpdateIssueRequest{Body: new(body)})
	g.mark(err)
	return wrap("edit an issue", err)
}

// ClosePR closes a pull request without merging it (§6.3's stale close).
func (g *GitHub) ClosePR(ctx context.Context, number int) error {
	_, _, err := g.rest.PullRequests.Edit(ctx, g.owner, g.name, number, &github.PullRequest{State: new("closed")})
	g.mark(err)
	return wrap("close a pull request", err)
}

// ErrPRExists is GitHub's 422 "A pull request already exists" for the head: the task's pull
// request was opened by an earlier call whose answer was lost, or by someone else.
var ErrPRExists = errors.New("forge: a pull request already exists for the head")

// CreatePR opens a pull request from head into base. draft is honoured here only: GitHub's REST
// edit does not toggle it (hardening HR18).
func (g *GitHub) CreatePR(ctx context.Context, base, head, title, body string, draft bool) (PR, error) {
	if base == "" || head == "" {
		return PR{}, errors.New("forge: a pull request needs a base and a head")
	}
	p, _, err := g.rest.PullRequests.Create(ctx, g.owner, g.name, github.CreatePullRequest{
		Base: base, Head: head, Title: new(title), Body: new(body), Draft: new(draft)})
	g.mark(err)
	if prExists(err) {
		return PR{}, ErrPRExists
	}
	if err != nil {
		return PR{}, wrap("open a pull request", err)
	}
	return restPR(p), nil
}

// EditPR sets a pull request's title and body, and nothing else.
func (g *GitHub) EditPR(ctx context.Context, number int, title, body string) (PR, error) {
	p, _, err := g.rest.PullRequests.Edit(ctx, g.owner, g.name, number, &github.PullRequest{Title: new(title), Body: new(body)})
	g.mark(err)
	if err != nil {
		return PR{}, wrap("edit a pull request", err)
	}
	return restPR(p), nil
}

// prExists reads GitHub's one 422 that means the head already has an open pull request.
func prExists(err error) bool {
	var e *github.ErrorResponse
	if !errors.As(err, &e) || e.Response == nil || e.Response.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	for _, x := range e.Errors {
		if strings.HasPrefix(x.Message, "A pull request already exists") {
			return true
		}
	}
	return false
}

// restPR is the fields of a REST pull request that a write answers with.
func restPR(p *github.PullRequest) PR {
	state := strings.ToUpper(p.GetState())
	if p.GetMerged() {
		state = "MERGED"
	}
	return PR{Number: p.GetNumber(), NodeID: p.GetNodeID(), URL: p.GetHTMLURL(), Title: p.GetTitle(), Body: p.GetBody(),
		State: state, Draft: p.GetDraft(), Author: p.GetUser().GetLogin(), BaseRef: p.GetBase().GetRef(), HeadRef: p.GetHead().GetRef(), HeadSHA: p.GetHead().GetSHA()}
}

// PullRequestForBranch is the newest pull request from branch targeting main in the repository, 0
// when none.
func (g *GitHub) PullRequestForBranch(ctx context.Context, branch string) (int, error) {
	return g.PullRequestForBranchInto(ctx, branch, "main")
}

// PullRequestForBranchInto is the newest pull request from branch targeting base, 0 when none: a
// caller that opens its pull request into the repository's default branch looks it up there.
func (g *GitHub) PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error) {
	if branch == "" || base == "" {
		return 0, errors.New("forge: no branch") // an empty head filter would match every pull request
	}
	prs, _, err := g.rest.PullRequests.List(ctx, g.owner, g.name, &github.PullRequestListOptions{
		State: "all", Base: base, Head: g.owner + ":" + branch, ListOptions: github.ListOptions{PerPage: 10}})
	g.mark(err)
	if err != nil {
		return 0, wrap("list pull requests", err)
	}
	for _, pr := range prs {
		if pr.GetBase().GetRef() == base {
			return pr.GetNumber(), nil // newest first
		}
	}
	return 0, nil
}

// AgentPulls are the repository's open pull requests from `agent/` branches (R51's orphan scan),
// newest first, one page of 100: the head branch, its labels, and whether the head is this
// repository's own branch. GitHub's pullRequests connection does not accept headRefPrefix (it is
// a search argument; verified against the live API 2026-10-04), so the newest 100 open PRs of ANY
// prefix are fetched and filtered client-side to `agent/` heads. Tradeoff: an `agent/` PR pushed
// out of the newest-100 window by 100+ newer non-agent PRs is missed for that poll; the window
// slides every poll and labelling shrinks the set, so any backlog is walked, and this
// repository's volume makes the miss theoretical. The scan judges the rest.
func (g *GitHub) AgentPulls(ctx context.Context) ([]AgentPull, error) {
	var q struct {
		Repository struct {
			PullRequests struct {
				Nodes []struct {
					Number         int
					HeadRefName    string
					HeadRepository *struct {
						Owner struct{ Login string }
						Name  string
					} `graphql:"headRepository"`
					Labels struct{ Nodes []struct{ Name string } } `graphql:"labels(first: 30)"`
				}
			} `graphql:"pullRequests(states: [OPEN], first: 100, orderBy: {field: CREATED_AT, direction: DESC})"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars := map[string]any{"owner": githubv4.String(g.owner), "name": githubv4.String(g.name)}
	err := g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return nil, wrap("list agent pull requests", err)
	}
	out := make([]AgentPull, 0, len(q.Repository.PullRequests.Nodes))
	for _, p := range q.Repository.PullRequests.Nodes {
		if !strings.HasPrefix(p.HeadRefName, "agent/") { // the connection cannot filter heads; do it here
			continue
		}
		// A deleted head repository is nobody's branch: never the factory's.
		own := p.HeadRepository != nil && SameLogin(p.HeadRepository.Owner.Login, g.owner) && p.HeadRepository.Name == g.name
		ap := AgentPull{Number: p.Number, HeadRef: p.HeadRefName, Fork: !own}
		for _, l := range p.Labels.Nodes {
			ap.Labels = append(ap.Labels, l.Name)
		}
		out = append(out, ap)
	}
	return out, nil
}

// PullsWithLabel lists the newest 100 pull requests carrying label, by creation, in every state.
// The breaker reads a window of 10 merges, so a class's 100 newest labelled ones hold it.
func (g *GitHub) PullsWithLabel(ctx context.Context, label string) ([]LabelledPull, error) {
	var q struct {
		Repository struct {
			PullRequests struct {
				PageInfo struct {
					HasNextPage bool
					EndCursor   githubv4.String
				}
				Nodes []struct {
					Number    int
					State     string
					MergedAt  *githubv4.DateTime
					UpdatedAt *githubv4.DateTime
					Labels    struct {
						PageInfo struct{ HasNextPage bool }
						Nodes    []struct{ Name string }
					} `graphql:"labels(first: 30)"`
				}
			} `graphql:"pullRequests(labels: $labels, first: 100, after: $after, orderBy: {field: CREATED_AT, direction: DESC})"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars := map[string]any{"owner": githubv4.String(g.owner), "name": githubv4.String(g.name),
		"labels": []githubv4.String{githubv4.String(label)}, "after": (*githubv4.String)(nil)}
	var out []LabelledPull
	for page := 1; ; page++ {
		err := g.v4.Query(ctx, &q, vars)
		g.mark(err)
		if err != nil {
			return nil, wrap("list labelled pull requests", err)
		}
		for _, p := range q.Repository.PullRequests.Nodes {
			lp := LabelledPull{Number: p.Number, State: p.State, LabelsTruncated: p.Labels.PageInfo.HasNextPage}
			if p.MergedAt != nil {
				lp.MergedAt = p.MergedAt.Time
			}
			if p.UpdatedAt != nil {
				lp.UpdatedAt = p.UpdatedAt.Time
			}
			for _, l := range p.Labels.Nodes {
				lp.Labels = append(lp.Labels, l.Name)
			}
			out = append(out, lp)
		}
		// The ledger's labels are read one page, which it checks against its window itself; the
		// wrong calls only ever grow, so they are read whole (CS6).
		next := q.Repository.PullRequests.PageInfo
		if label != "factory/wrong" || !next.HasNextPage {
			return out, nil
		}
		if page == labelledPages {
			return nil, ErrPagesTruncated
		}
		vars["after"] = &next.EndCursor
	}
}

// labelledPages is how many pages of 100 the wrong calls are read before ErrPagesTruncated.
const labelledPages = 10

// mergedWindow is MergedSince's one page: a result of this size may be the first of more.
const mergedWindow = 100

// MergedSince lists the pull requests merged at or after since, in the order GitHub's search gives
// (it has no sort). A full window of 100, or a pull request with more labels than were read,
// returns ErrMergedTruncated: the caller narrows since and reads again. The search is eventually
// consistent, so a pull request merged moments ago may be missing: callers overlap their windows.
func (g *GitHub) MergedSince(ctx context.Context, since time.Time) ([]MergedPull, error) {
	return g.merged(ctx, ">="+since.UTC().Format(time.RFC3339))
}

// MergedBetween is MergedSince up to and including to: a past window, read long after it closed.
func (g *GitHub) MergedBetween(ctx context.Context, from, to time.Time) ([]MergedPull, error) {
	return g.merged(ctx, from.UTC().Format(time.RFC3339)+".."+to.UTC().Format(time.RFC3339))
}

// merged is one page of the pull requests the search's merged: qualifier matches.
func (g *GitHub) merged(ctx context.Context, when string) ([]MergedPull, error) {
	var q struct {
		Search struct {
			Nodes []struct {
				PullRequest struct {
					Number      int
					Author      *actor
					HeadRefName string
					Title       string
					MergedAt    *githubv4.DateTime
					MergeCommit *struct {
						Oid     string
						Parents struct {
							Nodes []struct {
								AssociatedPullRequests struct {
									Nodes []struct{ Number int }
								} `graphql:"associatedPullRequests(first: 5)"`
							}
						} `graphql:"parents(first: 1)"`
					}
					Commits struct{ TotalCount int }
					Labels  struct {
						Nodes    []struct{ Name string }
						PageInfo struct{ HasNextPage bool }
					} `graphql:"labels(first: 20)"`
				} `graphql:"... on PullRequest"`
			}
		} `graphql:"search(type: ISSUE, first: 100, query: $q)"`
	}
	search := fmt.Sprintf("repo:%s/%s is:pr is:merged merged:%s", g.owner, g.name, when)
	err := g.v4.Query(ctx, &q, map[string]any{"q": githubv4.String(search)})
	g.mark(err)
	if err != nil {
		return nil, wrap("search merged pull requests", err)
	}
	out := make([]MergedPull, 0, len(q.Search.Nodes))
	for _, n := range q.Search.Nodes {
		p := n.PullRequest
		if p.Labels.PageInfo.HasNextPage {
			return nil, ErrMergedTruncated
		}
		mp := MergedPull{Number: p.Number, Author: p.Author.login(), HeadRef: p.HeadRefName, Title: p.Title, Commits: p.Commits.TotalCount}
		if p.MergedAt != nil {
			mp.MergedAt = p.MergedAt.Time
		}
		if p.MergeCommit != nil {
			mp.MergeCommitSHA = p.MergeCommit.Oid
			for _, par := range p.MergeCommit.Parents.Nodes {
				for _, a := range par.AssociatedPullRequests.Nodes {
					mp.ParentPulls = append(mp.ParentPulls, a.Number)
				}
			}
		}
		for _, l := range p.Labels.Nodes {
			mp.Labels = append(mp.Labels, l.Name)
		}
		out = append(out, mp)
	}
	if len(q.Search.Nodes) >= mergedWindow {
		return nil, ErrMergedTruncated
	}
	return out, nil
}

// maxFilePages and filesCap bound PullFiles: GitHub lists a pull request's first 3,000 files.
const (
	maxFilePages = 30
	filesCap     = 3000
)

// PullFiles lists the files a pull request changed, with their patches. GitHub lists 3,000 at
// most, so a list that reaches it may be missing files and is ErrDiffTooLarge.
func (g *GitHub) PullFiles(ctx context.Context, number int) ([]FilePatch, error) {
	var out []FilePatch
	opt := &github.ListOptions{PerPage: 100}
	for range maxFilePages {
		fs, resp, err := g.rest.PullRequests.ListFiles(ctx, g.owner, g.name, number, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list pull request files", err)
		}
		for _, f := range fs {
			out = append(out, FilePatch{Path: f.GetFilename(), Previous: f.GetPreviousFilename(), Status: f.GetStatus(), Patch: f.GetPatch(),
				Additions: f.GetAdditions(), Deletions: f.GetDeletions(), PatchMissing: patchMissing(f)})
		}
		if len(out) >= filesCap {
			break
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opt.Page = resp.NextPage
	}
	return nil, fmt.Errorf("%w: pull request #%d lists %d files, GitHub's cap: files past it are unread", ErrDiffTooLarge, number, filesCap)
}

// patchMissing: GitHub gave no patch for a file whose lines may have changed. A rename, a copy or
// an added file with no changed lines legitimately has none; a binary or oversized modification
// (changes 0 or huge, status modified) cannot be told apart, so it counts as missing.
func patchMissing(f *github.CommitFile) bool {
	if f.GetPatch() != "" {
		return false
	}
	switch f.GetStatus() {
	case "renamed", "copied", "added":
		return f.GetChanges() > 0
	}
	return true
}

// BlameAtParent is who last changed each line of path as the first parent of mergeSHA had it:
// the file as the merged pull request found it (a squash merge's parent is the base; see Merger).
// A file the parent does not have, or a null blame, is ErrNoBlame; a commit without a parent, or
// any other failure, is an error too.
func (g *GitHub) BlameAtParent(ctx context.Context, mergeSHA, path string) ([]BlameRange, error) {
	var q struct {
		Repository struct {
			Object struct {
				Commit struct {
					Parents struct {
						Nodes []struct {
							Blame *struct {
								Ranges []struct {
									StartingLine int
									EndingLine   int
									Commit       struct{ Oid string }
								}
							} `graphql:"blame(path: $path)"`
						}
					} `graphql:"parents(first: 1)"`
				} `graphql:"... on Commit"`
			} `graphql:"object(oid: $sha)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars := map[string]any{"owner": githubv4.String(g.owner), "name": githubv4.String(g.name),
		"sha": githubv4.GitObjectID(mergeSHA), "path": githubv4.String(path)}
	err := g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		// A GraphQL error naming a missing path is a file the parent lacks; an HTTP failure is not.
		if msg := err.Error(); !strings.Contains(msg, "non-200") && strings.Contains(strings.ToLower(msg), "no such path") {
			return nil, fmt.Errorf("%w: %s", ErrNoBlame, path)
		}
		return nil, wrap("blame at the parent", err)
	}
	ps := q.Repository.Object.Commit.Parents.Nodes
	if len(ps) == 0 {
		return nil, fmt.Errorf("forge: %s has no first parent to blame at", mergeSHA)
	}
	if ps[0].Blame == nil {
		return nil, fmt.Errorf("%w: %s", ErrNoBlame, path)
	}
	out := make([]BlameRange, 0, len(ps[0].Blame.Ranges))
	for _, r := range ps[0].Blame.Ranges {
		out = append(out, BlameRange{Start: r.StartingLine, End: r.EndingLine, Commit: r.Commit.Oid})
	}
	return out, nil
}

// actor is GraphQL's Actor interface. A bot's login has no "[bot]" there; REST has it.
type actor struct {
	Typename string `graphql:"__typename"`
	Login    string
}

func (a *actor) login() string {
	if a == nil {
		return ""
	}
	if a.Typename == "Bot" {
		return a.Login + "[bot]"
	}
	return a.Login
}

func (g *GitHub) vars(number int) (map[string]any, error) {
	if number < 1 || number > math.MaxInt32 {
		return nil, fmt.Errorf("forge: %d is not an issue or pull request number", number)
	}
	return map[string]any{"owner": githubv4.String(g.owner), "name": githubv4.String(g.name),
		"number": githubv4.Int(int32(number))}, nil
}

// Issue is one GraphQL snapshot of an issue: text, labels, the body's last edit and the last
// title rename.
func (g *GitHub) Issue(ctx context.Context, number int) (Issue, error) {
	var q struct {
		Repository struct {
			Issue struct {
				Number            int
				URL               string `graphql:"url"`
				Title             string
				Body              string
				State             string
				StateReason       *string `graphql:"stateReason"`
				Author            *actor
				AuthorAssociation string `graphql:"authorAssociation"`
				CreatedAt         *githubv4.DateTime
				ClosedAt          *githubv4.DateTime
				LastEditedAt      *githubv4.DateTime
				Labels            struct{ Nodes []struct{ Name string } } `graphql:"labels(first: 50)"`
				Renames           struct {
					Nodes []struct {
						RenamedTitleEvent struct{ CreatedAt githubv4.DateTime } `graphql:"... on RenamedTitleEvent"`
					}
				} `graphql:"timelineItems(itemTypes: [RENAMED_TITLE_EVENT], last: 1)"`
			} `graphql:"issue(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars, err := g.vars(number)
	if err != nil {
		return Issue{}, err
	}
	err = g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return Issue{}, wrap("read an issue", err)
	}
	i := q.Repository.Issue
	out := Issue{Number: i.Number, URL: i.URL, Title: i.Title, Body: i.Body, State: i.State, Author: i.Author.login(),
		Association: i.AuthorAssociation}
	if i.StateReason != nil {
		out.StateReason = strings.ToLower(*i.StateReason)
	}
	if i.CreatedAt != nil {
		out.CreatedAt = i.CreatedAt.Time
	}
	if i.ClosedAt != nil {
		out.ClosedAt = i.ClosedAt.Time
	}
	if i.LastEditedAt != nil {
		out.LastEditedAt = i.LastEditedAt.Time
	}
	if n := i.Renames.Nodes; len(n) == 1 {
		out.TitleEditedAt = n[0].RenamedTitleEvent.CreatedAt.Time
	}
	for _, l := range i.Labels.Nodes {
		out.Labels = append(out.Labels, l.Name)
	}
	return out, nil
}

// PullRequest is one GraphQL query per PR per poll (§1: "each active PR every 30 s in one
// GraphQL query"): state, reviews, comments and the head commit's message.
func (g *GitHub) PullRequest(ctx context.Context, number int) (PR, error) {
	var q struct {
		Repository struct {
			PullRequest struct {
				ID               string
				Number           int
				URL              string `graphql:"url"`
				Title            string
				Body             string
				LastEditedAt     *githubv4.DateTime
				State            string
				IsDraft          bool `graphql:"isDraft"`
				Additions        int
				Deletions        int
				ChangedFiles     int
				BaseRefName      string
				HeadRefName      string
				HeadRefOid       string
				IsCrossRepo      bool `graphql:"isCrossRepository"`
				Author           *actor
				MergedBy         *actor
				MergedAt         *githubv4.DateTime
				ClosedAt         *githubv4.DateTime
				MergeCommit      *struct{ Oid string }
				AutoMergeRequest *struct{ EnabledAt githubv4.DateTime }
				Labels           struct {
					PageInfo struct{ HasNextPage bool }
					Nodes    []struct{ Name string }
				} `graphql:"labels(first: 30)"`
				Reviews struct {
					PageInfo struct{ HasPreviousPage bool }
					Nodes    []struct {
						DatabaseID  int64 `graphql:"databaseId"`
						State       string
						Body        string
						SubmittedAt *githubv4.DateTime
						Author      *actor
						// authorAssociation scopes an adopted pull request's veto to the repository's own.
						AuthorAssociation string                `graphql:"authorAssociation"`
						Commit            *struct{ Oid string } `graphql:"commit"`
						Comments          struct {
							Nodes []struct {
								Path string
								Line *int
								Body string
							}
						} `graphql:"comments(first: 30)"`
					}
				} `graphql:"reviews(last: 20)"`
				Comments struct {
					Nodes []struct {
						DatabaseID   int64 `graphql:"databaseId"`
						Body         string
						CreatedAt    githubv4.DateTime
						LastEditedAt *githubv4.DateTime
						Author       *actor
					}
				} `graphql:"comments(last: 30)"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							Message       string
							CommittedDate githubv4.DateTime
						}
					}
				} `graphql:"commits(last: 1)"`
			} `graphql:"pullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars, err := g.vars(number)
	if err != nil {
		return PR{}, err
	}
	err = g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return PR{}, wrap("read a pull request", err)
	}
	p := q.Repository.PullRequest
	out := PR{Number: p.Number, NodeID: p.ID, URL: p.URL, Title: p.Title, Body: p.Body, State: p.State, Draft: p.IsDraft, Author: p.Author.login(),
		BaseRef: p.BaseRefName, HeadRef: p.HeadRefName, HeadSHA: p.HeadRefOid, CrossRepository: p.IsCrossRepo,
		ReviewsTruncated: p.Reviews.PageInfo.HasPreviousPage, LabelsTruncated: p.Labels.PageInfo.HasNextPage,
		MergedBy: p.MergedBy.login(), AutoMerge: p.AutoMergeRequest != nil,
		Additions: p.Additions, Deletions: p.Deletions, ChangedFiles: p.ChangedFiles}
	if p.MergeCommit != nil {
		out.MergeCommitSHA = p.MergeCommit.Oid
	}
	if p.LastEditedAt != nil {
		out.BodyEditedAt = p.LastEditedAt.Time
	}
	if p.MergedAt != nil {
		out.MergedAt = p.MergedAt.Time
	}
	if p.ClosedAt != nil {
		out.ClosedAt = p.ClosedAt.Time
	}
	for _, l := range p.Labels.Nodes {
		out.Labels = append(out.Labels, l.Name)
	}
	for _, r := range p.Reviews.Nodes {
		rv := Review{ID: r.DatabaseID, Author: r.Author.login(), State: r.State, Body: r.Body, Association: r.AuthorAssociation}
		if r.Commit != nil {
			rv.Commit = r.Commit.Oid
		}
		if r.SubmittedAt != nil {
			rv.At = r.SubmittedAt.Time
		}
		for _, c := range r.Comments.Nodes {
			line := 0
			if c.Line != nil {
				line = *c.Line
			}
			rv.Comments = append(rv.Comments, ReviewComment{Path: c.Path, Line: line, Body: c.Body})
		}
		out.Reviews = append(out.Reviews, rv)
	}
	for _, c := range p.Comments.Nodes {
		out.Comments = append(out.Comments, Comment{ID: c.DatabaseID, Author: c.Author.login(), Body: c.Body, At: c.CreatedAt.Time,
			Edited: c.LastEditedAt != nil})
	}
	if len(p.Commits.Nodes) == 1 {
		out.HeadMessage, out.HeadCommittedAt = p.Commits.Nodes[0].Commit.Message, p.Commits.Nodes[0].Commit.CommittedDate.Time
	}
	return out, nil
}

// checkState maps a check run's status and conclusion to SUCCESS | FAILURE | CANCELLED | PENDING. Both the
// GraphQL rollup and the REST check runs use the same words; REST spells them lowercase.
func checkState(status, conclusion string) string {
	if status != "COMPLETED" {
		return "PENDING"
	}
	switch conclusion {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return "SUCCESS"
	case "CANCELLED":
		return "CANCELLED"
	}
	return "FAILURE"
}

// RerunCheck re-runs the Actions job whose id is the check run's. Re-running a job whose run is
// not complete is refused by GitHub (403), which the reconciler reads as a failed attempt.
func (g *GitHub) RerunCheck(ctx context.Context, id int64) error {
	_, err := g.rest.Actions.RerunJobByID(ctx, g.owner, g.name, id)
	g.mark(err)
	if err != nil {
		return wrap("re-run a check", err)
	}
	return nil
}

// SetStatus posts a commit status on sha. It needs statuses: write.
func (g *GitHub) SetStatus(ctx context.Context, sha, state, statusContext, description, targetURL string) error {
	status := github.RepoStatus{State: &state, Context: &statusContext, Description: &description}
	if targetURL != "" {
		status.TargetURL = &targetURL
	}
	_, _, err := g.rest.Repositories.CreateStatus(ctx, g.owner, g.name, sha, status)
	g.mark(err)
	if err != nil {
		return wrap("post a commit status", err)
	}
	return nil
}

// maxAnnotations bounds CheckAnnotations: one page of 50, more than a failing check reports in
// practice and still one read for a brief's evidence.
const maxAnnotations = 50

// maxAnnotationMessage bounds one annotation's message, in runes: a brief quotes it, and a check
// may write anything.
const maxAnnotationMessage = 500

// CheckAnnotations is what a check run annotated, in GitHub's order, at most maxAnnotations of
// them: the evidence of a failure that a revision brief quotes (CD12).
//
// It is evidence, never a gate, so the read is bounded rather than fail-closed: one page, and each
// message cut to maxAnnotationMessage runes on a rune boundary, marked with "…" so half a sentence
// never reads as the whole of what the check said. Annotations past the page and messages past the
// cut are unread, and the caller says the factory could not read a check rather than claiming it
// said nothing. The text itself stays as GitHub wrote it: making it inert is the renderer's one
// job (roomview, reconciler text), not this read's.
//
// The endpoint answers a bare array (GitHub's OpenAPI response for this operation), which is what
// go-github's Checks.ListCheckRunAnnotations decodes, so the typed call is the whole read.
func (g *GitHub) CheckAnnotations(ctx context.Context, id int64) ([]Annotation, error) {
	as, _, err := g.rest.Checks.ListCheckRunAnnotations(ctx, g.owner, g.name, id,
		&github.ListOptions{PerPage: maxAnnotations})
	g.mark(err)
	if err != nil {
		return nil, wrap("list a check run's annotations", err)
	}
	var out []Annotation
	for _, a := range as {
		if len(out) == maxAnnotations { // the page is the bound; a longer answer cannot widen it
			break
		}
		out = append(out, Annotation{Path: a.GetPath(), StartLine: a.GetStartLine(),
			Level: a.GetAnnotationLevel(), Message: annotationMessage(a.GetMessage())})
	}
	return out, nil
}

// CheckRunSummary reads one check run by id: its output title, else its summary's first line.
func (g *GitHub) CheckRunSummary(ctx context.Context, id int64) (string, error) {
	cr, _, err := g.rest.Checks.GetCheckRun(ctx, g.owner, g.name, id)
	g.mark(err)
	if err != nil {
		return "", wrap("read a check run", err)
	}
	return checkSummary(cr.GetOutput().GetTitle(), cr.GetOutput().GetSummary()), nil
}

// checkSummary is title, else summary's first non-empty line, its whitespace collapsed and cut to
// MaxCheckSummary bytes at a rune boundary.
func checkSummary(title, summary string) string {
	line := strings.Join(strings.Fields(title), " ")
	for l := range strings.SplitSeq(summary, "\n") {
		if line != "" {
			break
		}
		line = strings.Join(strings.Fields(l), " ")
	}
	if len(line) <= MaxCheckSummary {
		return line
	}
	cut := MaxCheckSummary
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut]
}

// annotationMessage is a check's message, cut to maxAnnotationMessage runes with the cut marked.
func annotationMessage(s string) string {
	r := []rune(s)
	if len(r) <= maxAnnotationMessage {
		return s
	}
	return string(r[:maxAnnotationMessage-1]) + "…"
}

// PullRequestChecks is the head commit's rollup, one GraphQL query. It needs checks: read and
// statuses: read (R16), hence the merger App's own method.
func (g *GitHub) PullRequestChecks(ctx context.Context, number int) (Checks, error) {
	var q struct {
		Repository struct {
			PullRequest struct {
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								Contexts struct {
									PageInfo struct{ HasNextPage bool }
									Nodes    []struct {
										Typename string `graphql:"__typename"`
										CheckRun struct {
											DatabaseID  int64
											Name        string
											Status      string
											Conclusion  string
											CompletedAt *githubv4.DateTime
											Title       string
											CheckSuite  struct {
												App *struct{ DatabaseID int64 }
											}
										} `graphql:"... on CheckRun"`
										StatusContext struct {
											Context     string
											State       string
											Description string
											Creator     *actor
										} `graphql:"... on StatusContext"`
									}
								} `graphql:"contexts(first: 100)"`
							}
						}
					}
				} `graphql:"commits(last: 1)"`
			} `graphql:"pullRequest(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	vars, err := g.vars(number)
	if err != nil {
		return Checks{}, err
	}
	err = g.v4.Query(ctx, &q, vars)
	g.mark(err)
	if err != nil {
		return Checks{}, wrap("read pull request checks", err)
	}
	var out Checks
	if len(q.Repository.PullRequest.Commits.Nodes) == 0 {
		return out, nil
	}
	rollup := q.Repository.PullRequest.Commits.Nodes[0].Commit.StatusCheckRollup
	if rollup == nil {
		return out, nil
	}
	out.Truncated = rollup.Contexts.PageInfo.HasNextPage || len(rollup.Contexts.Nodes) >= 100
	for _, n := range rollup.Contexts.Nodes {
		switch n.Typename {
		case "CheckRun":
			c := Check{ID: n.CheckRun.DatabaseID, Name: n.CheckRun.Name, State: checkState(n.CheckRun.Status, n.CheckRun.Conclusion), Conclusion: n.CheckRun.Conclusion,
				Summary: checkSummary(n.CheckRun.Title, "")}
			if a := n.CheckRun.CheckSuite.App; a != nil {
				c.App = a.DatabaseID
			}
			if at := n.CheckRun.CompletedAt; at != nil {
				c.CompletedAt = at.Time
			}
			out.Runs = append(out.Runs, c)
		case "StatusContext":
			out.Statuses = append(out.Statuses, Status{Context: n.StatusContext.Context, State: n.StatusContext.State, Description: n.StatusContext.Description, Creator: n.StatusContext.Creator.login()})
		}
	}
	return out, nil
}

// maxCheckPages bounds CommitChecks: ten pages of 100 check runs (D3).
const maxCheckPages = 10

// CheckListTruncated names the marker check CommitChecks appends, State "PENDING", when the
// listing reached maxCheckPages: checks past the cap were never read, so the commit cannot read
// green through MainState whatever names it watches.
const CheckListTruncated = "maku: check listing truncated"

// CommitChecks are the check runs on one commit: main's CI after a merge, where no pull request
// carries the verdict anymore. Every page is read, up to maxCheckPages (D3). A listing still going
// at the cap returns each run it read that is not FAILURE as PENDING, plus the CheckListTruncated
// marker: the commit reads as still running, never green, while a failure read stays a failure.
func (g *GitHub) CommitChecks(ctx context.Context, sha string) ([]Check, error) {
	var out []Check
	opt := &github.ListCheckRunsOptions{ListOptions: github.ListOptions{PerPage: 100}}
	for page := 1; ; page++ {
		res, resp, err := g.rest.Checks.ListCheckRunsForRef(ctx, g.owner, g.name, sha, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list check runs", err)
		}
		for _, cr := range res.CheckRuns {
			out = append(out, Check{ID: cr.GetID(), Name: cr.GetName(), State: checkState(strings.ToUpper(cr.GetStatus()), strings.ToUpper(cr.GetConclusion())),
				Conclusion: strings.ToUpper(cr.GetConclusion()), URL: cr.GetHTMLURL()})
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		if page == maxCheckPages {
			for i := range out {
				if out[i].State != "FAILURE" {
					out[i].State = "PENDING"
				}
			}
			return append(out, Check{Name: CheckListTruncated, State: "PENDING"}), nil
		}
		opt.Page = resp.NextPage
	}
}

// IsAncestor reports whether ancestor is sha or one of its ancestors: GitHub's compare of
// ancestor...sha is "ahead" when sha descends from it and "identical" when they are one commit.
// One file per page, since only the status is read; any other status is an error.
func (g *GitHub) IsAncestor(ctx context.Context, ancestor, sha string) (bool, error) {
	cmp, _, err := g.rest.Repositories.CompareCommits(ctx, g.owner, g.name, ancestor, sha, &github.ListOptions{PerPage: 1})
	g.mark(err)
	if err != nil {
		return false, wrap("compare commits", err)
	}
	switch st := cmp.GetStatus(); st {
	case "ahead", "identical":
		return true, nil
	case "behind", "diverged":
		return false, nil
	default:
		return false, fmt.Errorf("forge: compare %s...%s has status %q", ancestor, sha, st)
	}
}

// mergeRefusals are GitHub's own words for the refusals mergePullRequest answers 200 with errors[]
// (F-1), as recorded live in testdata/merge-*.json. The GraphQL client keeps only the first error's
// message; it is matched by prefix against these, never searched, so text a message happens to
// carry cannot pass for a refusal.
var mergeRefusals = []struct {
	message string
	err     error
}{
	{"Head branch was modified", ErrHeadMoved},
	{"Pull Request has merge conflicts", ErrMergeConflict},
}

// Merge merges the pull request now, at the decided head (external review R02, ruling R52):
// mergePullRequest with expectedHeadOid checks the head at merge time, so a push that lands
// after the decision refuses the merge instead of merging on the old decision — which is what
// enablePullRequestAutoMerge's enable-time-only check failed to guarantee. GitHub answers a
// moved head or a disallowed merge with 409 or 405, or with 200 and an errors[] message (F-1,
// testdata/merge-*.json); the sentinels are what the reconciler
// decides on. squash always: the factory's one commit per task is the history.
func (g *GitHub) Merge(ctx context.Context, nodeID, head string) error {
	if head == "" {
		return errors.New("forge: Merge needs the decided head: without expectedHeadOid any push since the decision merges")
	}
	var m struct {
		MergePullRequest struct{ ClientMutationID *string } `graphql:"mergePullRequest(input: $input)"`
	}
	squash := githubv4.PullRequestMergeMethodSquash
	oid := githubv4.GitObjectID(head)
	err := g.v4.Mutate(ctx, &m, githubv4.MergePullRequestInput{PullRequestID: githubv4.ID(nodeID), MergeMethod: &squash, ExpectedHeadOid: &oid}, nil)
	g.mark(err)
	if err == nil {
		return nil
	}
	// These two refusals are decisions, not transport failures, so they read as the sentinels
	// the reconciler branches on. The status comes from the response (statusRT), never from
	// the error text, which a GraphQL message can fill with anything.
	var se *statusError
	if errors.As(err, &se) {
		switch se.code {
		case http.StatusConflict:
			return fmt.Errorf("forge: merge: %w", ErrHeadMoved)
		case http.StatusMethodNotAllowed:
			return fmt.Errorf("forge: merge: %w", ErrNotMergeable)
		}
	}
	// F-1: most refusals come back 200 with errors[]. Only an error that is not the transport's
	// (*url.Error carries statusRT's status and any network failure) is GitHub's message.
	var ue *url.Error
	if !errors.As(err, &ue) {
		for _, m := range mergeRefusals {
			if strings.HasPrefix(err.Error(), m.message) {
				return fmt.Errorf("forge: merge: %w", m.err)
			}
		}
	}
	return wrap("merge", err)
}

// EnableAutoMerge arms GitHub's native auto-merge — for the revert PR alone (R52): it waits for
// every required check and merges even with the factory down, which for a revert of red main
// (§6.4) is the safety net, not the fail-open the decision path must not be. The revert branch
// is the merger App's own, so no later push can move the head it merges.
func (g *GitHub) EnableAutoMerge(ctx context.Context, nodeID, expectedHeadSHA string) error {
	var m struct {
		EnablePullRequestAutoMerge struct{ ClientMutationID *string } `graphql:"enablePullRequestAutoMerge(input: $input)"`
	}
	squash := githubv4.PullRequestMergeMethodSquash
	in := githubv4.EnablePullRequestAutoMergeInput{PullRequestID: githubv4.ID(nodeID), MergeMethod: &squash}
	if expectedHeadSHA != "" {
		oid := githubv4.GitObjectID(expectedHeadSHA)
		in.ExpectedHeadOid = &oid
	}
	err := g.v4.Mutate(ctx, &m, in, nil)
	g.mark(err)
	return wrap("arm auto-merge", err)
}

// DisableAutoMerge disarms a revert that never went green (§6.4): the stalled revert is handed
// to a maintainer rather than left armed indefinitely. The decision path never arms, so it never
// disarms (R52).
func (g *GitHub) DisableAutoMerge(ctx context.Context, nodeID string) error {
	var m struct {
		DisablePullRequestAutoMerge struct{ ClientMutationID *string } `graphql:"disablePullRequestAutoMerge(input: $input)"`
	}
	err := g.v4.Mutate(ctx, &m, githubv4.DisablePullRequestAutoMergeInput{PullRequestID: githubv4.ID(nodeID)}, nil)
	g.mark(err)
	return wrap("disarm auto-merge", err)
}

// RevertPR produces the revert PR GitHub's own button would (§6.4); its revert-<n>-<head> branch is
// created by the merger App, which is why only that App bypasses agent-merge (R16). A revert already
// open on such a branch by of.By is the one a previous call opened and lost the answer of (F-11):
// it is returned, never doubled, since a second revert would count twice against the breaker. The
// list is OpenPullRequests', newest first, where a revert just opened is.
func (g *GitHub) RevertPR(ctx context.Context, of RevertOf) (Revert, error) {
	open, err := g.OpenPullRequests(ctx)
	if err != nil {
		return Revert{}, err
	}
	branch := fmt.Sprintf("revert-%d-", of.Number)
	for _, p := range open {
		if strings.HasPrefix(p.HeadRef, branch) && !p.CrossRepository && p.BaseRef == "main" && SameLogin(p.Author, of.By) {
			return Revert{Number: p.Number, URL: p.URL, NodeID: p.NodeID, HeadSHA: p.HeadSHA}, nil
		}
	}
	var m struct {
		RevertPullRequest struct {
			RevertPullRequest struct {
				ID         string
				Number     int
				URL        string `graphql:"url"`
				HeadRefOid string
			}
		} `graphql:"revertPullRequest(input: $input)"`
	}
	t, b := githubv4.String(of.Title), githubv4.String(of.Body)
	err = g.v4.Mutate(ctx, &m, githubv4.RevertPullRequestInput{PullRequestID: githubv4.ID(of.NodeID), Title: &t, Body: &b}, nil)
	g.mark(err)
	r := m.RevertPullRequest.RevertPullRequest
	return Revert{Number: r.Number, URL: r.URL, NodeID: r.ID, HeadSHA: r.HeadRefOid}, wrap("open a revert", err)
}

// maxPRCommits is the most commits GitHub lists for a pull request.
const maxPRCommits = 250

// PullRequestCommits are the pull request's commits, oldest first: three pages of 100 at most.
// A list that reaches GitHub's 250 is returned with ErrCommitsTruncated — it may be all of them,
// or the first 250 of more, and GitHub does not say which.
func (g *GitHub) PullRequestCommits(ctx context.Context, number int) ([]Commit, error) {
	var out []Commit
	opt := &github.ListOptions{PerPage: 100}
	for {
		cs, resp, err := g.rest.PullRequests.ListCommits(ctx, g.owner, g.name, number, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list pull request commits", err)
		}
		for _, c := range cs {
			out = append(out, Commit{SHA: c.GetSHA(), Author: c.GetAuthor().GetLogin(), Message: c.GetCommit().GetMessage()})
		}
		if len(out) >= maxPRCommits {
			return out, ErrCommitsTruncated
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opt.Page = resp.NextPage
	}
}

// Commit is one commit by sha, with its message: the tester's contract commit (R14).
func (g *GitHub) Commit(ctx context.Context, sha string) (Commit, error) {
	c, _, err := g.rest.Repositories.GetCommit(ctx, g.owner, g.name, sha, &github.ListOptions{PerPage: maxChangedFiles})
	g.mark(err)
	if err != nil {
		return Commit{}, wrap("get commit", err)
	}
	out := Commit{SHA: c.GetSHA(), Author: c.GetAuthor().GetLogin(), Message: c.GetCommit().GetMessage(), FilesTruncated: len(c.Files) >= maxChangedFiles}
	for _, p := range c.Parents {
		out.Parents = append(out.Parents, p.GetSHA())
	}
	for _, f := range c.Files {
		out.Stats = append(out.Stats, FileStat{Path: f.GetFilename(), Previous: f.GetPreviousFilename(), Status: f.GetStatus(),
			Additions: f.GetAdditions(), Deletions: f.GetDeletions()})
	}
	return out, nil
}

// maxChangedFiles is the most files a compare or a commit lists: one listing this long may hold more.
const maxChangedFiles = 300

// comparePage is the commits a compare lists per page (GitHub's maximum). Its files come with the last
// page only, so a compare of more commits than this shows none of them on the first: the callers that
// need the files fail closed on it.
const comparePage = 100

// ChangedFiles lists the paths changed from base to head, never their contents (row 2c reads only
// the names). GitHub's compare is three-dot, so it names what changed since the merge base: only
// a head ahead of base makes that "since base". Behind or diverged (a rebase) is ErrNotDescendant.
func (g *GitHub) ChangedFiles(ctx context.Context, base, head string) ([]string, error) {
	stats, err := g.ChangedFileStats(ctx, base, head)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(stats))
	for _, f := range stats {
		out = append(out, f.Path)
		if f.Previous != "" {
			out = append(out, f.Previous)
		}
	}
	return out, nil
}

// ChangedFileStats lists the files changed from base to head with line counts and status, never
// their contents. Behind or diverged (a rebase) is ErrNotDescendant; a full page is ErrDiffTooLarge.
func (g *GitHub) ChangedFileStats(ctx context.Context, base, head string) ([]FileStat, error) {
	cmp, _, err := g.rest.Repositories.CompareCommits(ctx, g.owner, g.name, base, head, &github.ListOptions{PerPage: comparePage})
	g.mark(err)
	if err != nil {
		return nil, wrap("compare commits", err)
	}
	if cmp.GetTotalCommits() > comparePage { // the files are on a later page: an empty list would pass row 2c
		return nil, fmt.Errorf("%w: %d commits between %s and %s", ErrDiffTooLarge, cmp.GetTotalCommits(), base, head)
	}
	if st := cmp.GetStatus(); st != "ahead" && st != "identical" {
		return nil, fmt.Errorf("%w: %s is %q from %s", ErrNotDescendant, head, st, base)
	}
	if len(cmp.Files) >= maxChangedFiles {
		return nil, fmt.Errorf("%w: %d files differ between %s and %s", ErrDiffTooLarge, len(cmp.Files), base, head)
	}
	out := make([]FileStat, 0, len(cmp.Files))
	for _, f := range cmp.Files {
		out = append(out, FileStat{
			Path:      f.GetFilename(),
			Previous:  f.GetPreviousFilename(),
			Status:    f.GetStatus(),
			Additions: f.GetAdditions(),
			Deletions: f.GetDeletions(),
		})
	}
	return out, nil
}

// maxActivityPages bounds BranchActivity: 300 moves of one branch since its creation.
const maxActivityPages = 3

// BranchActivity is the branch's activity newest first, back to its latest creation and no
// further: what precedes it is an earlier branch of the same name. GitHub's repository activity
// API (contents: read) pages by cursor; a history whose creation is not reached within
// maxActivityPages returns ErrActivityTruncated.
func (g *GitHub) BranchActivity(ctx context.Context, branch string) ([]Push, error) {
	var out []Push
	opt := &github.ListRepositoryActivityOptions{Ref: "refs/heads/" + branch, PerPage: 100}
	for range maxActivityPages {
		as, resp, err := g.rest.Repositories.ListRepositoryActivities(ctx, g.owner, g.name, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list branch activity", err)
		}
		for _, a := range as {
			out = append(out, Push{Type: a.ActivityType, Actor: a.GetActor().GetLogin(), Before: a.Before, After: a.After,
				At: a.GetTimestamp().Time})
			if a.ActivityType == "branch_creation" {
				return out, nil
			}
		}
		if resp.After == "" {
			return out, nil // the branch's whole recorded history, its creation never recorded
		}
		opt.After = resp.After
	}
	return out, ErrActivityTruncated
}

// maxOpenPRPages bounds OpenPullRequests' read.
const maxOpenPRPages = 10

// MaxOpenPullRequests is the most pull requests OpenPullRequests returns: a list that long may
// have more behind it, and a caller that must see every one says so.
const MaxOpenPullRequests = maxOpenPRPages * 100

// OpenPullRequests are the repository's open pull requests, newest first, at most
// MaxOpenPullRequests of them (ten pages of 100): the factory App's read of the queue (the merger
// reads PR state through Merger, not here).
func (g *GitHub) OpenPullRequests(ctx context.Context) ([]PRSummary, error) {
	var prs []*github.PullRequest
	opt := &github.PullRequestListOptions{State: "open", ListOptions: github.ListOptions{PerPage: 100}}
	for range maxOpenPRPages {
		page, resp, err := g.rest.PullRequests.List(ctx, g.owner, g.name, opt)
		g.mark(err)
		if err != nil {
			return nil, wrap("list open pull requests", err)
		}
		prs = append(prs, page...)
		if resp.NextPage == 0 {
			break
		}
		opt.Page = resp.NextPage
	}
	out := make([]PRSummary, 0, len(prs))
	for _, p := range prs {
		var labels []string
		for _, l := range p.Labels {
			labels = append(labels, l.GetName())
		}
		out = append(out, PRSummary{Number: p.GetNumber(), Labels: labels, Author: p.GetUser().GetLogin(), Created: p.GetCreatedAt().Time,
			HeadRef: p.GetHead().GetRef(), HeadSHA: p.GetHead().GetSHA(), BaseRef: p.GetBase().GetRef(), BaseSHA: p.GetBase().GetSHA(),
			CrossRepository: p.GetHead().GetRepo() == nil || !strings.EqualFold(p.GetHead().GetRepo().GetFullName(), p.GetBase().GetRepo().GetFullName()),
			NodeID:          p.GetNodeID(), URL: p.GetHTMLURL()})
	}
	return out, nil
}

// Diff is the contents of every file head changes since it forked from base, read at their
// merge base and at head — what a squash merge applies, not head against base's tip: an added
// file's base side and a deleted file's head side read "", so the maps' union is the changed
// set. A rename reads as its delete beside its add — which is right: a rename is not a link
// retarget. §5.1's links-only test for the docs classes (R52) decides on these.
func (g *GitHub) Diff(ctx context.Context, base, head string) (Diff, error) {
	cmp, _, err := g.rest.Repositories.CompareCommits(ctx, g.owner, g.name, base, head, &github.ListOptions{PerPage: comparePage})
	g.mark(err)
	if err != nil {
		return Diff{}, wrap("compare commits", err)
	}
	if cmp.GetTotalCommits() > comparePage { // the files are on a later page: the diff cannot be judged
		return Diff{}, fmt.Errorf("%w: %d commits between %s and %s, the files are unread", ErrDiffTooLarge, cmp.GetTotalCommits(), base, head)
	}
	if len(cmp.Files) >= maxChangedFiles { // GitHub's cap: unseen files must not let a diff pass a class's checks
		return Diff{}, fmt.Errorf("%w: %d files differ between %s and %s, as many as a compare lists: the diff cannot be judged whole",
			ErrDiffTooLarge, len(cmp.Files), base, head)
	}
	// The file list is three-dot: changed since the merge base. Reading the base side at base's
	// tip instead would fold in whatever landed there since the branch was cut
	// (cloud-native-ref#2515), so both sides come from the commits the list compares.
	mergeBase := cmp.GetMergeBaseCommit().GetSHA()
	if mergeBase == "" {
		return Diff{}, fmt.Errorf("forge: comparing %s and %s returned no merge base: the links-only test cannot tell the PR's change from %s's", base, head, base)
	}
	d := Diff{Base: make(map[string]string, len(cmp.Files)), Head: make(map[string]string, len(cmp.Files))}
	for _, f := range cmp.Files {
		p := f.GetFilename()
		d.Files = append(d.Files, FileStat{Path: p, Previous: f.GetPreviousFilename(), Status: f.GetStatus(),
			Additions: f.GetAdditions(), Deletions: f.GetDeletions()})
		hc, err := g.fileAt(ctx, p, head)
		if err != nil {
			return Diff{}, err
		}
		bp := f.GetPreviousFilename()
		if bp == "" {
			bp = p
		}
		bc, err := g.fileAt(ctx, bp, mergeBase)
		if err != nil {
			return Diff{}, err
		}
		d.Head[p], d.Base[bp] = hc, bc
	}
	return d, nil
}

// fileAt is one file's content at one commit. Absent there — an added file's base, a deleted
// file's head — reads "". A non-regular file or one GitHub will not inline is ErrNotAFile: the
// links-only test must see every byte of the diff or refuse to decide it.
func (g *GitHub) fileAt(ctx context.Context, path, ref string) (string, error) {
	fc, found, err := g.file(ctx, path, &github.RepositoryContentGetOptions{Ref: ref})
	if err != nil || !found {
		return "", err
	}
	return string(fc.Bytes), nil
}

// FenceFile is the ownership fence (v2 D7) on the default branch and the name it has there, found
// false when the repository has none under either. Both names are read at one commit, so a pull
// request that moves the file is never seen as neither (which disowns the repository) or both.
// Found false is GitHub's word that the commit holds neither (holdsNoFence); any failure is an
// error, and the caller keeps its last answer.
func (g *GitHub) FenceFile(ctx context.Context) (string, []byte, bool, error) {
	head, err := g.DefaultBranchHead(ctx)
	if err != nil {
		return "", nil, false, err
	}
	used, fc, found, err := g.policyAt(ctx, head)
	if err == nil && !found {
		err = g.holdsNoFence(ctx, head)
	}
	return used, fc.Bytes, found, err
}

// DefaultBranchFile is path on the default branch, its text and git blob sha; found is false on
// GitHub's 404. A path that is never a readable file (a directory, over 1 MB, a symlink, a
// submodule) is ErrNotAFile, with the sha when GitHub gave one. Any other failure (5xx, 403,
// network) is a retryable error: triage retries rather than read "no note" (SC4).
func (g *GitHub) DefaultBranchFile(ctx context.Context, path string) (text, sha string, found bool, err error) {
	fc, found, err := g.file(ctx, path, nil)
	return string(fc.Bytes), fc.BlobSHA, found, err
}

// DefaultBranchDir lists dir on the default branch ("" is the root): one contents read, which
// GitHub caps at 1,000 entries. found is false on GitHub's 404; a path that is a file is an
// error, as is any other failure.
func (g *GitHub) DefaultBranchDir(ctx context.Context, dir string) ([]DirEntry, bool, error) {
	fc, dc, resp, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, dir, nil)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return nil, false, nil
	}
	g.mark(err)
	if err != nil {
		return nil, false, wrap("list "+dir, err)
	}
	if fc != nil {
		return nil, false, fmt.Errorf("forge: %s is a file, not a directory", dir)
	}
	out := make([]DirEntry, 0, len(dc))
	for _, c := range dc {
		out = append(out, DirEntry{Path: c.GetPath(), Type: c.GetType()})
	}
	return out, true, nil
}

// DefaultBranchHead is the default branch's head commit, one commits read of HEAD as a bare sha.
// Anything but a full lowercase sha is an error, so a caller keying a cache on it never keys on
// junk.
func (g *GitHub) DefaultBranchHead(ctx context.Context) (string, error) {
	sha, _, err := g.rest.Repositories.GetCommitSHA1(ctx, g.owner, g.name, "HEAD", "")
	g.mark(err)
	if err != nil {
		return "", wrap("read the default branch head", err)
	}
	if !commitSHA.MatchString(sha) {
		return "", errors.New("forge: the default branch head is not a commit sha")
	}
	return sha, nil
}

// ResolveRef is ref's commit as a bare sha, one commits read; an empty ref is the default branch's
// head. Anything but a full lowercase sha is an error, as DefaultBranchHead's.
func (g *GitHub) ResolveRef(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if !skills.ValidRef(ref) {
		return "", fmt.Errorf("forge: %q is not a ref name", ref)
	}
	sha, _, err := g.rest.Repositories.GetCommitSHA1(ctx, g.owner, g.name, ref, "")
	g.mark(err)
	if err != nil {
		return "", wrap("resolve "+ref, err)
	}
	if !commitSHA.MatchString(sha) {
		return "", errors.New("forge: the ref did not resolve to a commit sha")
	}
	return sha, nil
}

// readOnly refuses every request that is not a GET or HEAD before it leaves the process, so no
// write method of a client built over it can reach GitHub (REST writes and GraphQL are POST, PUT,
// PATCH or DELETE).
type readOnly struct{ base http.RoundTripper }

// errReadOnly is what a write through Other's client answers.
var errReadOnly = errors.New("forge: this client reads another repository and never writes")

func (r readOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return nil, errReadOnly
	}
	return r.base.RoundTrip(req)
}

// Other is the same authenticated REST client pointed at another owner/name, for reads of a
// repository the factory does not own: a trusted skill source (skills design D48). It carries the
// receiver's installation token, which GitHub honours on any public repository; plan 4 reads no
// private source, and the caller checks visibility first. No write method may be called on it, and
// none can succeed: its transport refuses every method but GET and HEAD. repo must be owner/name.
func (g *GitHub) Other(repo string) (*GitHub, error) {
	owner, name, _ := strings.Cut(repo, "/")
	if !repoRE.MatchString(repo) || name == "." || name == ".." {
		return nil, fmt.Errorf("forge: repository %q is not owner/name", repo)
	}
	o := &GitHub{api: g.api, plain: g.plain, agent: g.agent, owner: owner, name: name, now: g.now, tokens: g.tokens}
	hc := o.authed(g.plain)
	hc.Transport = readOnly{base: hc.Transport}
	base := o.api.String()
	var err error
	if o.rest, err = github.NewClient(github.WithHTTPClient(hc), github.WithURLs(&base, &base),
		github.WithUserAgent(o.agent)); err != nil {
		return nil, fmt.Errorf("forge: %w", err)
	}
	v4hc := *hc
	v4hc.Transport = statusRT{base: hc.Transport}
	o.v4 = githubv4.NewEnterpriseClient(o.api.JoinPath("graphql").String(), &v4hc)
	return o, nil
}

// commitSHA is a full lowercase commit id: the one ref FileAtCommit reads at.
var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// FileAtCommit is path at commit sha exactly (v4 MR7): the contents API's semantics as
// DefaultBranchFile's, ErrNotAFile included, but at a 40-hex commit only, so neither a branch
// name nor a short sha can stand in for a landed merge commit.
func (g *GitHub) FileAtCommit(ctx context.Context, sha, path string) (FileContent, bool, error) {
	if !commitSHA.MatchString(sha) {
		return FileContent{}, false, fmt.Errorf("forge: read %s: %q is not a 40-hex commit", path, sha)
	}
	return g.file(ctx, path, &github.RepositoryContentGetOptions{Ref: sha})
}

// SubtreeSHA is the tree sha of dir at commit (a 40-hex commit only), from one contents read of its
// parent; found is false when dir is absent or not a directory there.
func (g *GitHub) SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error) {
	if !commitSHA.MatchString(commit) {
		return "", false, fmt.Errorf("forge: read %s: %q is not a 40-hex commit", dir, commit)
	}
	parent, base := path.Split(strings.Trim(dir, "/"))
	_, dc, resp, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, strings.TrimSuffix(parent, "/"),
		&github.RepositoryContentGetOptions{Ref: commit})
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return "", false, nil
	}
	g.mark(err)
	if err != nil {
		return "", false, wrap("list "+parent, err)
	}
	for _, c := range dc {
		if c.GetName() == base && c.GetType() == "dir" {
			return c.GetSHA(), true, nil
		}
	}
	return "", false, nil
}

// Tree is the git tree sha's entries, recursive or one level; truncated is GitHub's flag that the
// answer stopped short (100,000 entries or 7 MB).
func (g *GitHub) Tree(ctx context.Context, sha string, recursive bool) ([]TreeEntry, bool, error) {
	t, _, err := g.rest.Git.GetTree(ctx, g.owner, g.name, sha, recursive)
	g.mark(err)
	if err != nil {
		return nil, false, wrap("read tree "+sha, err)
	}
	out := make([]TreeEntry, 0, len(t.Entries))
	for _, e := range t.Entries {
		out = append(out, TreeEntry{Path: e.GetPath(), Mode: e.GetMode(), Type: e.GetType(), SHA: e.GetSHA(), Size: int64(e.GetSize())})
	}
	return out, t.GetTruncated(), nil
}

// maxBlobBytes caps one blob read: 1 MiB is the whole-skill cap, so a larger blob is never a skill file.
const maxBlobBytes = 1 << 20

// errBlobTooLarge is a blob past maxBlobBytes.
var errBlobTooLarge = errors.New("blob exceeds the size cap")

// capWriter buffers at most max bytes and fails the write that would pass it.
type capWriter struct {
	buf bytes.Buffer
	max int
}

func (c *capWriter) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.max {
		return 0, errBlobTooLarge
	}
	return c.buf.Write(p)
}

// Blob is the git blob sha's raw bytes, at most maxBlobBytes; a larger blob is an error and is not
// buffered past the cap.
func (g *GitHub) Blob(ctx context.Context, sha string) ([]byte, error) {
	req, err := g.rest.NewRequest(ctx, http.MethodGet, fmt.Sprintf("repos/%s/%s/git/blobs/%s", g.owner, g.name, sha), nil)
	if err != nil {
		return nil, wrap("read blob "+sha, err)
	}
	req.Header.Set("Accept", "application/vnd.github.v3.raw")
	w := &capWriter{max: maxBlobBytes}
	_, err = g.rest.Do(req, w)
	g.mark(err)
	if err != nil {
		return nil, wrap("read blob "+sha, err)
	}
	return w.buf.Bytes(), nil
}

// file is path at opts' ref (the default branch when nil). The sha is set on ErrNotAFile when
// GitHub gave one.
func (g *GitHub) file(ctx context.Context, path string, opts *github.RepositoryContentGetOptions) (FileContent, bool, error) {
	fc, _, resp, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, path, opts)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		g.mark(nil)
		return FileContent{}, false, nil
	}
	g.mark(err)
	if err != nil {
		return FileContent{}, false, wrap("read "+path, err)
	}
	if fc == nil { // a directory listing
		return FileContent{}, false, fmt.Errorf("forge: %s is a directory: %w", path, ErrNotAFile)
	}
	withheld := FileContent{BlobSHA: fc.GetSHA()}
	if t := fc.GetType(); t != "file" {
		return withheld, false, fmt.Errorf("forge: %s is a %s: %w", path, t, ErrNotAFile)
	}
	if fc.GetPath() != path { // a symlink to a file: the API answers with the target, whose bytes are not this path's
		return withheld, false, fmt.Errorf("forge: %s resolves to %s: %w", path, fc.GetPath(), ErrNotAFile)
	}
	if fc.GetEncoding() == "none" { // the contents API withholds the body of a file over 1 MB
		return withheld, false, fmt.Errorf("forge: %s is %d bytes and not readable through the contents API: %w", path, fc.GetSize(), ErrNotAFile)
	}
	text, err := fc.GetContent()
	if err != nil {
		return FileContent{}, false, wrap("decode "+path, err)
	}
	if text == "" && fc.GetSize() > 0 {
		return withheld, false, fmt.Errorf("forge: %s is %d bytes and not readable through the contents API: %w", path, fc.GetSize(), ErrNotAFile)
	}
	if len(text) < fc.GetSize() {
		return FileContent{}, false, fmt.Errorf("forge: %s: GitHub gave %d of its %d bytes", path, len(text), fc.GetSize())
	}
	return FileContent{Path: fc.GetPath(), BlobSHA: fc.GetSHA(), Bytes: []byte(text), SizeBytes: int64(fc.GetSize())}, true, nil
}

// permanent is wrap, except that a refusal GitHub will repeat forever is a *PermanentError: the
// issue gone (404, 410) or locked (a 403 whose message says so; a rate limit's 403 is go-github's
// own RateLimitError or AbuseRateLimitError, never an ErrorResponse).
func permanent(what string, err error) error {
	var er *github.ErrorResponse
	if errors.As(err, &er) && er.Response != nil {
		switch code := er.Response.StatusCode; {
		case code == http.StatusNotFound, code == http.StatusGone,
			code == http.StatusForbidden && strings.Contains(strings.ToLower(er.Message), "locked"):
			return &PermanentError{Status: code, Err: wrap(what, err)}
		}
	}
	return wrap(what, err)
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("forge: %s: %w", what, err)
}
