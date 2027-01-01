// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/github"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/version"
)

// gitHubUsers is what D7 asks the factory App; *github.App has it.
type gitHubUsers interface {
	UserLogin(ctx context.Context, owner, repo string, id int64) (string, error)
	Permission(ctx context.Context, owner, repo, login string) (string, error)
}

// gitHubUserIDs resolves a GitHub login to its numeric user id for @github-login room invites (D16);
// *github.App has it.
type gitHubUserIDs interface {
	UserID(ctx context.Context, owner, repo, login string) (int64, error)
}

// gitHubVisibilities is what the planner's public-only guard asks the factory App (CD5): one
// repository's visibility. *github.App has it, and it is a second interface beside gitHubUsers so a
// consumer names the one method it reads.
type gitHubVisibilities interface {
	Repository(ctx context.Context, owner, repo string) (github.Repository, error)
}

// appDirs is where the factory App is mounted for the broker, by what it arms. full
// (ROOMS_GITHUB_APP_DIR) arms every App feature: D7's access reads, the web start's issue filing,
// the verdict poster and the visibility read. visibility is full when set, else
// ROOMS_VISIBILITY_GITHUB_APP_DIR, the mount Find more needs (trial 4 T4-5): with it alone the
// broker only reads, repository visibility and, with human.intake.plan on, the planner's
// file-existence check, so turning Find more on never arms the App's writers. Both variables mount
// the same App key: they separate code paths, not credentials, and an App granted read-only
// permissions is the stronger guarantee.
type appDirs struct {
	full, visibility string
}

// brokerAppDirs reads the two mounts from the environment.
func brokerAppDirs(getenv func(string) string) appDirs {
	d := appDirs{full: getenv("ROOMS_GITHUB_APP_DIR")}
	d.visibility = d.full
	if d.visibility == "" {
		d.visibility = getenv("ROOMS_VISIBILITY_GITHUB_APP_DIR")
	}
	return d
}

// factoryApp is the factory App mounted at dir (ROOMS_GITHUB_APP_DIR); nil when unset.
func factoryApp(dir string) *github.App {
	if dir == "" {
		return nil
	}
	return &github.App{Dir: dir, API: githubAPIURL(), HC: httpx.New(posterGitHubTimeout, nil), Now: time.Now}
}

// accessApp is the factory App D7 reads through, mounted at dir (ROOMS_GITHUB_APP_DIR); nil when
// unset. Its own instance: an access check never waits on the verdict poster's token mint.
func accessApp(dir string) gitHubUsers {
	if a := factoryApp(dir); a != nil {
		return a
	}
	return nil
}

// visibilityApp is the factory App the planner's public-only read and Find more go through, mounted
// at dir (appDirs.visibility); nil when unset. Its own instance too: a visibility read never waits behind
// a permission check's token mint.
func visibilityApp(dir string) gitHubVisibilities {
	if a := factoryApp(dir); a != nil {
		return a
	}
	return nil
}

// issueStarterApp files a web handoff's issue on GitHub through the factory App with an
// issues: write token scoped to that single repository, recording the viewer's linked GitHub login.
func issueStarterApp(dir string) humanapi.IssueStarter {
	a := factoryApp(dir)
	if a == nil {
		return nil
	}
	return githubIssueStarter{app: a}
}

type githubIssueStarter struct {
	app *github.App
}

func (g githubIssueStarter) StartIssue(ctx context.Context, req humanapi.StartIssueRequest) (humanapi.StartIssueResult, error) {
	owner, repo, ok := strings.Cut(req.Repository, "/")
	if !ok {
		return humanapi.StartIssueResult{}, fmt.Errorf("invalid repository %q", req.Repository)
	}
	body := req.Body
	if req.Viewer != "" {
		body = strings.TrimRight(body, "\n") + "\n\n---\nFiled from Maku by @" + req.Viewer + "."
	}
	iss, err := g.app.CreateIssue(ctx, owner, repo, req.Title, body, req.Labels)
	if err != nil {
		return humanapi.StartIssueResult{}, err
	}
	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL, CreatedAt: iss.CreatedAt}, nil
}

func (g githubIssueStarter) FindIssue(ctx context.Context, repository, title string, since time.Time) (humanapi.StartIssueResult, bool, error) {
	owner, repo, ok := strings.Cut(repository, "/")
	if !ok {
		return humanapi.StartIssueResult{}, false, fmt.Errorf("invalid repository %q", repository)
	}
	iss, found, err := g.app.FindIssue(ctx, owner, repo, title, since)
	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL, CreatedAt: iss.CreatedAt}, found, err
}

// LinkIssues links through one token over the repositories of umbrella and issues, minted for this call.
func (g githubIssueStarter) LinkIssues(ctx context.Context, umbrella humanapi.IssueRef, issues []humanapi.IssueLinks) error {
	repositories, children := []string{umbrella.Repository}, make([]forge.IssueRef, len(issues))
	for i, is := range issues {
		children[i] = forge.IssueRef(is.IssueRef)
		if !slices.ContainsFunc(repositories, func(r string) bool { return strings.EqualFold(r, is.Repository) }) {
			repositories = append(repositories, is.Repository)
		}
	}
	links, err := forge.ConnectLinks(ctx, g.options(), repositories)
	if err != nil {
		return err
	}
	if err := links.SubIssues(ctx, forge.IssueRef(umbrella), children); err != nil {
		return err
	}
	for i, is := range issues {
		blockers := make([]forge.IssueRef, len(is.BlockedBy))
		for j, b := range is.BlockedBy {
			blockers[j] = forge.IssueRef(b)
		}
		if err := links.BlockedBy(ctx, children[i], blockers); err != nil {
			return err
		}
	}
	return nil
}

// options is how the forge connects as the broker's App.
func (g githubIssueStarter) options() forge.Options {
	return forge.Options{AppIDFile: filepath.Join(g.app.Dir, "app_id"), PrivateKeyFile: filepath.Join(g.app.Dir, "private_key"),
		APIURL: g.app.API, UserAgent: "maku-broker/" + version.Version, HTTP: g.app.HC, Now: g.app.Now}
}

// editedReads is how many issues EditedIssue reads at a time.
const editedReads = 5

// EditedIssue reads each issue through a token of its own repository that only reads issues.
func (g githubIssueStarter) EditedIssue(ctx context.Context, issues []humanapi.IssueRef) (humanapi.IssueRef, bool, error) {
	forges := map[string]*forge.GitHub{}
	for _, is := range issues {
		key := strings.ToLower(is.Repository)
		if forges[key] != nil {
			continue
		}
		o := g.options()
		o.Repository, o.Permissions = is.Repository, map[string]string{"issues": "read", "metadata": "read"}
		f, err := forge.Connect(ctx, o)
		if err != nil {
			return humanapi.IssueRef{}, false, err
		}
		forges[key] = f
	}
	edited := make([]bool, len(issues))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(editedReads)
	for i, is := range issues {
		group.Go(func() error {
			got, err := forges[strings.ToLower(is.Repository)].Issue(ctx, is.Number)
			edited[i] = len(got.EditedSince(got.CreatedAt)) > 0
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return humanapi.IssueRef{}, false, err
	}
	if i := slices.Index(edited, true); i >= 0 {
		return issues[i], true, nil
	}
	return humanapi.IssueRef{}, false, nil
}

// accessTTL is the window a GitHub answer is trusted: human.access's TTL, which config.Load defaults
// to MaxAccessTTL. The planner's visibility cache reads through the same window, so a repository gone
// private and a permission revoked lapse together.
func accessTTL(h config.HumanConfig) time.Duration {
	if h.Access != nil && h.Access.TTL.Duration > 0 {
		return h.Access.TTL.Duration
	}
	return config.MaxAccessTTL
}

// gitHubPaths is the planner's path grounding read (#626): whether a repository holds a file.
// *github.App has it.
type gitHubPaths interface {
	PathExists(ctx context.Context, owner, repo, path string) (bool, error)
}

// gitHubReadiness is the read-only GitHub contents surface needed for R13 day-one readiness checks.
// *github.App implements it using a contents: read installation token.
type gitHubReadiness interface {
	PathExists(ctx context.Context, owner, repo, path string) (bool, error)
	ListDir(ctx context.Context, owner, repo, path string) ([]string, error)
	ReadFile(ctx context.Context, owner, repo, path string) ([]byte, bool, error)
}

// readinessTTL and readinessCap bound the broker's cache of GitHub readiness file checks (R13).
const (
	readinessTTL = 5 * time.Minute
	readinessCap = 256
)

type cachedReadiness struct {
	in    advice.ReadinessInput
	until time.Time
}

type readinessCache struct {
	gh      gitHubReadiness
	ttl     time.Duration
	now     func() time.Time
	mu      sync.Mutex
	sf      singleflight.Group
	entries map[string]cachedReadiness
}

func newReadinessInspector(gh gitHubReadiness, ttl time.Duration, now func() time.Time) humanapi.ReadinessInspector {
	if gh == nil {
		return nil
	}
	if now == nil {
		now = time.Now
	}
	return &readinessCache{gh: gh, ttl: ttl, now: now, entries: map[string]cachedReadiness{}}
}

// readinessInspector builds the broker's cached day-one readiness inspector over the factory App
// mounted at dir (ROOMS_GITHUB_APP_DIR or ROOMS_VISIBILITY_GITHUB_APP_DIR); nil when unset.
func readinessInspector(dir string) humanapi.ReadinessInspector {
	a := factoryApp(dir)
	if a == nil {
		return nil
	}
	return newReadinessInspector(a, readinessTTL, time.Now)
}

func (c *readinessCache) InspectReadiness(ctx context.Context, repository string) (advice.ReadinessInput, error) {
	key := strings.ToLower(repository)
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && c.now().Before(e.until) {
		c.mu.Unlock()
		return e.in, nil
	}
	c.mu.Unlock()

	ch := c.sf.DoChan(key, func() (any, error) {
		c.mu.Lock()
		if e, ok := c.entries[key]; ok && c.now().Before(e.until) {
			c.mu.Unlock()
			return e.in, nil
		}
		c.mu.Unlock()

		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		in, err := inspectReadinessFiles(fctx, c.gh, repository)
		if err != nil {
			return advice.ReadinessInput{}, err
		}
		c.mu.Lock()
		if len(c.entries) >= readinessCap {
			now := c.now()
			for k, v := range c.entries {
				if !now.Before(v.until) {
					delete(c.entries, k)
				}
			}
			if len(c.entries) >= readinessCap {
				clear(c.entries)
			}
		}
		c.entries[key] = cachedReadiness{in: in, until: c.now().Add(c.ttl)}
		c.mu.Unlock()
		return in, nil
	})
	select {
	case <-ctx.Done():
		return advice.ReadinessInput{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return advice.ReadinessInput{}, res.Err
		}
		in, _ := res.Val.(advice.ReadinessInput)
		return in, nil
	}
}

func inspectReadinessFiles(ctx context.Context, gh gitHubReadiness, repository string) (advice.ReadinessInput, error) {
	owner, name, ok := strings.Cut(repository, "/")
	if !ok {
		return advice.ReadinessInput{}, fmt.Errorf("invalid repository %q", repository)
	}
	hasAgents, err := gh.PathExists(ctx, owner, name, "AGENTS.md")
	if err != nil {
		return advice.ReadinessInput{}, err
	}
	hasChecks, err := gh.PathExists(ctx, owner, name, ".github/agent-checks.yaml")
	if err != nil {
		return advice.ReadinessInput{}, err
	}
	hasTemplate, err := hasAcceptanceTemplateGitHub(ctx, gh, owner, name)
	if err != nil {
		return advice.ReadinessInput{}, err
	}
	return advice.ReadinessInput{
		Repository:                 repository,
		HasAgentsMD:                hasAgents,
		HasDeclaredChecks:          hasChecks,
		HasAcceptanceIssueTemplate: hasTemplate,
	}, nil
}

func hasAcceptanceTemplateGitHub(ctx context.Context, gh gitHubReadiness, owner, name string) (bool, error) {
	paths, err := gh.ListDir(ctx, owner, name, ".github/ISSUE_TEMPLATE")
	if err != nil {
		return false, err
	}
	if len(paths) == 0 {
		raw, ok, err := gh.ReadFile(ctx, owner, name, ".github/ISSUE_TEMPLATE")
		if err != nil {
			return false, err
		}
		return ok && advice.TemplateHasAcceptanceCheck(string(raw)), nil
	}
	inspected := 0
	for _, p := range paths {
		if !advice.IsIssueTemplateFile(p) {
			continue
		}
		if inspected >= maxIssueTemplates {
			break
		}
		inspected++
		raw, ok, err := gh.ReadFile(ctx, owner, name, p)
		if err != nil {
			return false, err
		}
		if ok && advice.TemplateHasAcceptanceCheck(string(raw)) {
			return true, nil
		}
	}
	return false, nil
}

// intakePaths is the planner's path lookup over the factory App, nil when gh cannot read paths: the
// planner then grounds no quoted path.
func intakePaths(gh gitHubVisibilities) func(ctx context.Context, repository, path string) (bool, error) {
	pr, ok := gh.(gitHubPaths)
	if !ok {
		return nil
	}
	return func(ctx context.Context, repository, path string) (bool, error) {
		owner, repo, _ := strings.Cut(repository, "/")
		return pr.PathExists(ctx, owner, repo, path)
	}
}

// intakePublicity is the planner's public-only guard over the GitHub App (CD5, §security): one
// visibility read per repository per ttl, cached as repoaccess caches a permission, so the delay
// between a repository going private and the planner refusing it is the one already documented for
// a revoked permission. A repository the App cannot see, or a reply with no visibility word, is an
// error — never cached — and the guard then refuses rather than planning on a guess.
//
// Nil gh is no visibility read at all: the broker refuses to start a planner without it, since a
// guard that can verify nothing refuses every plan.
func intakePublicity(gh gitHubVisibilities, ttl time.Duration) intake.Publicity {
	if gh == nil {
		return nil
	}
	lookup := func(ctx context.Context, repository string) (bool, error) {
		// intake.CachedPublicity checks owner/name before it calls, so the split holds here.
		owner, repo, _ := strings.Cut(repository, "/")
		r, err := gh.Repository(ctx, owner, repo)
		if err != nil {
			return false, err
		}
		return !r.Private && r.Visibility == "public", nil
	}
	return intake.NewPublicity(lookup, ttl, time.Now)
}

// roomAccess is D7's check from human.access: the caller's GitHub login, then its permission on the
// room's repository, both through gh and cached for the config's TTL. The login comes from the
// caller's GitHub account link (human.githubLink, read through links), the only identity source (v4
// D8): a sub with no link resolves to no login, never through another source. Without human.access
// it returns nils, and the human API shows rooms to admins only.
func roomAccess(h config.HumanConfig, gh gitHubUsers, now func() time.Time, links ghidentity.LinkReader) (*ghidentity.Resolver, *repoaccess.Checker, error) {
	if h.Access == nil {
		return nil, nil, nil
	}
	if gh == nil {
		return nil, nil, errors.New("human.access needs the factory App: ROOMS_GITHUB_APP_DIR is not set")
	}
	l := h.GitHubLink
	if l == nil {
		return nil, nil, errors.New("human.access needs human.githubLink: the GitHub account link is the only identity source")
	}
	if links == nil {
		return nil, nil, errors.New("human.githubLink needs the rooms database to read the links from")
	}
	ttl := h.Access.TTL.Duration
	id := &ghidentity.Resolver{IDPID: githubIDP, TTL: ttl, Now: now,
		LoginOf: func(ctx context.Context, repo string, id int64) (string, error) {
			owner, name, _ := strings.Cut(repo, "/")
			login, err := gh.UserLogin(ctx, owner, name, id)
			return login, unseen(err)
		},
		Links:  ghidentity.StoreLinks(links, githubIDP),
		Active: ghidentity.StoreActive(links, l.ActiveWindow.Duration, now)}
	if ids, ok := gh.(gitHubUserIDs); ok {
		id.IDOf = func(ctx context.Context, repo, login string) (int64, error) {
			owner, name, _ := strings.Cut(repo, "/")
			uid, err := ids.UserID(ctx, owner, name, login)
			return uid, unseen(err)
		}
	}
	perm := func(ctx context.Context, owner, repo, login string) (string, error) {
		p, err := gh.Permission(ctx, owner, repo, login)
		return p, unseen(err)
	}
	return id, &repoaccess.Checker{Perm: perm, TTL: ttl, Now: now}, nil
}

// githubLinkStore is the part of the store the resolver reads the links from; *store.Store has it.
type githubLinkStore interface {
	GitHubLinkOf(ctx context.Context, sub string) (store.GitHubLink, bool, error)
}

// storeLinks reads the broker's github_links for the resolver: a sub's link.
func storeLinks(st githubLinkStore) ghidentity.LinkReader {
	return func(ctx context.Context, sub string) (ghidentity.LinkRecord, bool, error) {
		l, found, err := st.GitHubLinkOf(ctx, sub)
		return ghidentity.LinkRecord{GitHubID: l.GitHubID, LastSeenAt: l.LastSeenAt}, found, err
	}
}

// unseen marks a repository the App cannot see, or cannot name in a path, as one nobody reads
// through it (repoaccess.ErrNoRepository): a typo or an uninstalled repository is a 404, never a
// 503 that a retry would not heal.
func unseen(err error) error {
	if errors.Is(err, github.ErrNoInstallation) || errors.Is(err, github.ErrNotAPullRequest) {
		return fmt.Errorf("%w: %w", repoaccess.ErrNoRepository, err)
	}
	return err
}

// githubIDP labels the GitHub account link inside the resolver.
const githubIDP = "github"
