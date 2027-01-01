// SPDX-License-Identifier: Apache-2.0

// Package github is the broker's GitHub App client (SP2 design §3, ruling P28). It posts
// an agent's review verdict as one pull request comment, as SP3's factory App, and reads
// who a GitHub user is and what they may read, for room visibility (D7).
package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Smana/maku/internal/httpx"
)

const (
	// An App JWT lives at most ten minutes; it is backdated a minute for clock
	// drift and expires after nine, so the two stay inside GitHub's limit.
	jwtBackdate = time.Minute
	jwtLifetime = 9 * time.Minute
	// refreshBefore renews an installation token (one hour) while it still has this long to live.
	refreshBefore = 5 * time.Minute
	// maxRetryAfter caps a rate limit's pause: a larger value is a bad header,
	// and a verdict waits at most a day in any case.
	maxRetryAfter = time.Hour
	// perPage and maxPages bound the search for the App's comment: 3 000 comments.
	// A page of 30 comments of GitHub's 65 536 characters, JSON-escaped, stays under maxPage.
	perPage  = 30
	maxPages = 100
	maxPage  = 16 << 20
	maxReply = 64 << 10  // an App, installation, token or created-comment reply
	maxFile  = 256 << 10 // a single repository file or directory listing read via contents API
)

// ErrTooManyComments reports a pull request with more comments than the client
// searches, so it cannot know whether the App already posted, and does not post.
var ErrTooManyComments = errors.New("github: too many comments to search for the marker")

// ErrNotAPullRequest reports a URL that is not a GitHub pull request's.
var ErrNotAPullRequest = errors.New("github: not a GitHub pull request URL")

// ErrNoInstallation reports a repository GitHub knows no installation of the App on: it does
// not exist, or the App is not installed there. It wraps GitHub's 404, which stays permanent.
var ErrNoInstallation = errors.New("github: the App is not installed on the repository, or it does not exist")

// Permanent reports an error a retry cannot heal: GitHub's 4xx other than a
// rate limit or a 401, a URL that names no pull request, or one too long to
// search. A key that cannot be read, that is no App id's, or that GitHub
// rejects is not: the owner's Secret can still land or be fixed (ruling SZ).
func Permanent(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Permanent()
	}
	return errors.Is(err, ErrNotAPullRequest) || errors.Is(err, ErrTooManyComments)
}

var prURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)/pull/([1-9][0-9]*)$`)

var (
	ownerName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	repoName  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// validRepo reports whether owner/repo can be spliced into an API path: dot segments would be
// cleaned by JoinPath into another endpoint.
func validRepo(owner, repo string) bool {
	return ownerName.MatchString(owner) && repoName.MatchString(repo) && repo != "." && repo != ".."
}

// APIError is a GitHub answer outside 2xx. It names the status and path only:
// a reply body can quote a credential. RateLimited marks a 403 or 429 that is
// GitHub's primary or secondary rate limit, and RetryAfter is when it lifts,
// when GitHub says.
type APIError struct {
	Status      int
	Path        string
	RateLimited bool
	RetryAfter  time.Duration
}

func (e *APIError) Error() string { return fmt.Sprintf("github %s: HTTP %d", e.Path, e.Status) }

// Permanent reports a 4xx other than a rate limit or a 401, which a retry does
// not heal (the App is not installed, the pull request is gone, the comment is
// refused). A 401 that survives Comment's fresh-token retry is a key GitHub
// rejects, which the operator can fix (ruling SZ).
func (e *APIError) Permanent() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != http.StatusTooManyRequests &&
		e.Status != http.StatusUnauthorized && !e.RateLimited
}

// apiError reads a refusal's rate-limit headers: Retry-After (seconds or an
// HTTP date) for the secondary limit, X-RateLimit-Remaining 0 and its reset for
// the primary one. Only a 403 or a 429 can be a rate limit.
func apiError(resp *http.Response, path string, now time.Time) *APIError {
	e := &APIError{Status: resp.StatusCode, Path: path}
	h := resp.Header
	if v := h.Get("Retry-After"); v != "" {
		// Seconds are clamped before they are multiplied: a huge value would overflow.
		if s, err := strconv.ParseInt(v, 10, 64); err == nil {
			e.RetryAfter = time.Duration(min(max(s, 0), int64(maxRetryAfter/time.Second))) * time.Second
		} else if t, err := http.ParseTime(v); err == nil {
			e.RetryAfter = t.Sub(now)
		}
		e.RateLimited = true
	}
	if h.Get("X-Ratelimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(h.Get("X-Ratelimit-Reset"), 10, 64); err == nil && e.RetryAfter == 0 {
			e.RetryAfter = time.Unix(reset, 0).Sub(now)
		}
		e.RateLimited = true
	}
	e.RetryAfter = min(max(e.RetryAfter, 0), maxRetryAfter)
	e.RateLimited = e.RateLimited && (e.Status == http.StatusForbidden || e.Status == http.StatusTooManyRequests)
	return e
}

// App reads its id and key from Dir (app_id, private_key) at every mint. Dir is
// an optional Secret volume that kubelet fills once the owner has written the
// key (ruling P31), so the broker needs no restart and has no startup race. API
// is GitHub's https API base, HC the httpx egress client, Now the clock: all
// three are required.
type App struct {
	Dir string
	API string
	HC  *http.Client
	Now func() time.Time

	// mu guards slug, tokens and readTokens only, never a round trip: a mint holds its
	// repository's key in minting/readMinting, so one repository's callers wait for one mint
	// while another repository's mint runs alongside (B15).
	mu          sync.Mutex
	slug        string
	tokens      map[string]token // by owner/repo (pull_requests: write)
	readTokens  map[string]token // by owner/repo (contents: read only; zero write permissions)
	issueTokens map[string]token // by owner/repo (issues: write only; web handoff filing)

	minting      keyedLock // by owner/repo, while a write-scoped mint is held or awaited
	readMinting  keyedLock // by owner/repo, while a read-only mint is held or awaited
	issueMinting keyedLock // by owner/repo, while an issues-write mint is held or awaited
	posting      keyedLock // by pull request + marker, while held or awaited
}

// keyedLock serialises callers per key. An entry lives only while its key is
// held or awaited, so the map is bounded by the callers in flight, not by every
// key ever seen.
type keyedLock struct {
	mu sync.Mutex
	m  map[string]*keyEntry
}

// keyEntry is one key's lock; waiters counts its holder and those queued, so the
// last one out removes it.
type keyEntry struct {
	sem     chan struct{}
	waiters int
}

// lock holds key until unlock is called, or fails once ctx ends first.
func (k *keyedLock) lock(ctx context.Context, key string) (func(), error) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyEntry{}
	}
	l := k.m[key]
	if l == nil {
		l = &keyEntry{sem: make(chan struct{}, 1)}
		k.m[key] = l
	}
	l.waiters++
	k.mu.Unlock()
	release := func() {
		k.mu.Lock()
		if l.waiters--; l.waiters == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
	select {
	case l.sem <- struct{}{}:
		return func() { <-l.sem; release() }, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}

type token struct {
	value string
	exp   time.Time
}

// Enabled reports whether the App's key has landed in Dir.
func (a *App) Enabled() bool {
	_, err := os.Stat(filepath.Join(a.Dir, "private_key"))
	return err == nil
}

// api is the validated API base: https, a host, no credentials.
func (a *App) api() (*url.URL, error) {
	u, err := url.Parse(a.API)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("github: the API URL must be https://<host>/, without credentials")
	}
	if a.HC == nil || a.Now == nil {
		return nil, errors.New("github: an HTTP client and a clock are required")
	}
	return u, nil
}

// appJWT is the App JWT: RS256, issued by the App id.
func (a *App) appJWT() (string, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(a.Dir, "app_id")))
	if err != nil {
		return "", fmt.Errorf("github: app id: %w", err)
	}
	id, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || id < 1 {
		return "", errors.New("github: app id: not a positive integer")
	}
	pemKey, err := os.ReadFile(filepath.Clean(filepath.Join(a.Dir, "private_key")))
	if err != nil {
		return "", fmt.Errorf("github: private key: %w", err)
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pemKey)
	if err != nil {
		return "", errors.New("github: private key: not an RSA key in PEM") // never the parser's text: it may quote the file
	}
	now := a.Now()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer: strconv.FormatInt(id, 10), IssuedAt: jwt.NewNumericDate(now.Add(-jwtBackdate)),
		ExpiresAt: jwt.NewNumericDate(now.Add(jwtLifetime)),
	}).SignedString(key)
	if err != nil {
		return "", fmt.Errorf("github: sign the App JWT: %w", err)
	}
	return signed, nil
}

// do is one request to the API with bearer, decoding a 2xx reply of at most
// limit bytes into out.
func (a *App) do(ctx context.Context, api *url.URL, method, path, query, bearer string, in, out any, limit int64) error {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return fmt.Errorf("github: encode: %w", err)
		}
	}
	u := api.JoinPath(path)
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, method, u.String(), &body)
	if err != nil {
		return fmt.Errorf("github: request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "maku-broker")
	req.Header.Set("Authorization", "Bearer "+bearer)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.HC.Do(req)
	if err != nil {
		return fmt.Errorf("github %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return apiError(resp, path, a.Now())
	}
	if out == nil {
		return nil // a HEAD, or a call that reads only the status
	}
	raw, err := httpx.ReadBody(resp.Body, limit)
	if err != nil {
		return fmt.Errorf("github %s %s: %w", method, path, err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("github %s %s: the reply is not JSON", method, path)
	}
	return nil
}

// appSlug is the App's slug, read once: the bot login `<slug>[bot]` marks what the App wrote.
func (a *App) appSlug(ctx context.Context, api *url.URL) (string, error) {
	a.mu.Lock()
	slug := a.slug
	a.mu.Unlock()
	if slug != "" {
		return slug, nil
	}
	appJWT, err := a.appJWT()
	if err != nil {
		return "", err
	}
	// Two callers may both read it: the slug is the same.
	var app struct {
		Slug string `json:"slug"`
	}
	if err := a.do(ctx, api, http.MethodGet, "app", "", appJWT, nil, &app, maxReply); err != nil {
		return "", err
	}
	if app.Slug == "" {
		return "", errors.New("github: the App has no slug")
	}
	a.mu.Lock()
	a.slug = app.Slug
	a.mu.Unlock()
	return app.Slug, nil
}

// installation returns a token for one repository, scoped down to commenting,
// cached until refreshBefore its expiry, and the App's slug: the bot login
// `<slug>[bot]` marks the App's own comments.
func (a *App) installation(ctx context.Context, api *url.URL, owner, repo string) (string, string, error) {
	key := owner + "/" + repo
	unlock, err := a.minting.lock(ctx, key)
	if err != nil {
		return "", "", err
	}
	defer unlock()
	// Checked under the repository's key: a caller that waited for another's mint
	// finds its token here instead of minting again.
	a.mu.Lock()
	t, slug := a.tokens[key], a.slug
	a.mu.Unlock()
	if slug != "" && a.Now().Before(t.exp.Add(-refreshBefore)) {
		return t.value, slug, nil
	}
	appJWT, err := a.appJWT()
	if err != nil {
		return "", "", err
	}
	if slug, err = a.appSlug(ctx, api); err != nil {
		return "", "", err
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/installation", "", appJWT, nil, &inst, maxReply); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			err = fmt.Errorf("%w: %w", ErrNoInstallation, err)
		}
		return "", "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	// The App holds the factory's permissions (SP3); this token gets only what a
	// verdict comment needs, on one repository (ruling P34). GitHub adds metadata: read
	// to every installation token, which is all UserLogin and Permission read.
	scope := map[string]any{"repositories": []string{repo},
		"permissions": map[string]string{"pull_requests": "write"}}
	if err := a.do(ctx, api, http.MethodPost, "app/installations/"+strconv.FormatInt(inst.ID, 10)+"/access_tokens", "",
		appJWT, scope, &out, maxReply); err != nil {
		return "", "", err
	}
	if out.Token == "" || !out.ExpiresAt.After(a.Now()) {
		return "", "", errors.New("github: the token reply has no live token")
	}
	a.mu.Lock()
	if a.tokens == nil {
		a.tokens = map[string]token{}
	}
	a.tokens[key] = token{out.Token, out.ExpiresAt}
	a.mu.Unlock()
	return out.Token, slug, nil
}

// readOnlyInstallation returns a short-lived installation token for one repository scoped strictly
// to contents: read (plus GitHub's implicit metadata: read) and zero write permissions (v5 P0-T1).
// Used by the planner's visibility and path-grounding reads so private repositories are read without
// widening or reusing a pull_requests: write token.
func (a *App) readOnlyInstallation(ctx context.Context, api *url.URL, owner, repo string) (string, error) {
	key := owner + "/" + repo
	unlock, err := a.readMinting.lock(ctx, key)
	if err != nil {
		return "", err
	}
	defer unlock()
	a.mu.Lock()
	t := a.readTokens[key]
	a.mu.Unlock()
	if t.value != "" && a.Now().Before(t.exp.Add(-refreshBefore)) {
		return t.value, nil
	}
	appJWT, err := a.appJWT()
	if err != nil {
		return "", err
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/installation", "", appJWT, nil, &inst, maxReply); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			err = fmt.Errorf("%w: %w", ErrNoInstallation, err)
		}
		return "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	scope := map[string]any{"repositories": []string{repo},
		"permissions": map[string]string{"contents": "read"}}
	if err := a.do(ctx, api, http.MethodPost, "app/installations/"+strconv.FormatInt(inst.ID, 10)+"/access_tokens", "",
		appJWT, scope, &out, maxReply); err != nil {
		return "", err
	}
	if out.Token == "" || !out.ExpiresAt.After(a.Now()) {
		return "", errors.New("github: the token reply has no live token")
	}
	a.mu.Lock()
	if a.readTokens == nil {
		a.readTokens = map[string]token{}
	}
	a.readTokens[key] = token{out.Token, out.ExpiresAt}
	a.mu.Unlock()
	return out.Token, nil
}

// Comment posts body, then marker, on the pull request, once. The App's own
// comment that already ends with marker is returned instead: a retry after a
// crash, or a new leader. Another author's copy of the marker never counts.
// Calls for one marker run one at a time; other markers are not held up.
func (a *App) Comment(ctx context.Context, pr, marker, body string) (string, error) {
	m := prURL.FindStringSubmatch(pr)
	if m == nil || !validRepo(m[1], m[2]) {
		return "", ErrNotAPullRequest
	}
	api, err := a.api()
	if err != nil {
		return "", err
	}
	// Search then post is not atomic on GitHub, so two calls for one marker would
	// both find nothing and both post.
	unlock, err := a.posting.lock(ctx, pr+marker)
	if err != nil {
		return "", err
	}
	defer unlock()
	// The body never opens an HTML comment, so it cannot plant another verdict's marker.
	body = strings.ReplaceAll(body, "<!--", "&lt;!--")
	return a.retry401(m[1], m[2], func() (string, error) { return a.comment(ctx, api, m[1], m[2], m[3], marker, body) })
}

// retry401 runs call, and once more after a 401: a revoked token, or a rotated key, gets one
// fresh token and one retry. It is generic over what a call answers, so the replies that are a
// struct — the repository's visibility — retry exactly as a login or a permission does.
func retry401[T any](a *App, owner, repo string, call func() (T, error)) (T, error) {
	out, err := call()
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		a.evict(owner + "/" + repo)
		out, err = call()
	}
	return out, err
}

// retry401Read runs call, and once more after a 401 by evicting only the read-only token cache.
func retry401Read[T any](a *App, owner, repo string, call func() (T, error)) (T, error) {
	out, err := call()
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		a.evictRead(owner + "/" + repo)
		out, err = call()
	}
	return out, err
}

// retry401 is retry401's string-answering shape, which most reads have.
func (a *App) retry401(owner, repo string, call func() (string, error)) (string, error) {
	return retry401(a, owner, repo, call)
}

// UserLogin is the current login of the GitHub user with the numeric id, read with owner/repo's
// installation token. The id is stable across a rename; the login is not, so access decisions
// resolve the id each time they refresh.
func (a *App) UserLogin(ctx context.Context, owner, repo string, id int64) (string, error) {
	if id <= 0 {
		return "", errors.New("github: not a GitHub user id")
	}
	if !validRepo(owner, repo) {
		return "", ErrNotAPullRequest
	}
	api, err := a.api()
	if err != nil {
		return "", err
	}
	return a.retry401(owner, repo, func() (string, error) {
		tok, _, err := a.installation(ctx, api, owner, repo)
		if err != nil {
			return "", err
		}
		var out struct {
			Login string `json:"login"`
		}
		if err := a.do(ctx, api, http.MethodGet, "user/"+strconv.FormatInt(id, 10), "", tok, nil, &out, maxReply); err != nil {
			return "", err
		}
		if out.Login == "" {
			return "", errors.New("github: the user reply has no login")
		}
		return out.Login, nil
	})
}

// githubLogin is GitHub's login syntax; checked before a login is spliced into an API path.
var githubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// UserID is the numeric GitHub user id of login, read with owner/repo's installation token.
// GitHub's 404 (no such GitHub user) answers 0 with a nil error; any other refusal fails closed.
func (a *App) UserID(ctx context.Context, owner, repo, login string) (int64, error) {
	if !validRepo(owner, repo) {
		return 0, ErrNotAPullRequest
	}
	if !githubLogin.MatchString(login) {
		return 0, errors.New("github: not a GitHub login")
	}
	api, err := a.api()
	if err != nil {
		return 0, err
	}
	return retry401(a, owner, repo, func() (int64, error) {
		tok, _, err := a.installation(ctx, api, owner, repo)
		if err != nil {
			return 0, err
		}
		var out struct {
			ID int64 `json:"id"`
		}
		err = a.do(ctx, api, http.MethodGet, "users/"+url.PathEscape(login), "", tok, nil, &out, maxReply)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return 0, nil
		case err != nil:
			return 0, err
		case out.ID <= 0:
			return 0, errors.New("github: the user reply has no id")
		}
		return out.ID, nil
	})
}

// Repository is one repository as GitHub's repository API states it: Private whether GitHub reports
// it private, and Visibility GitHub's own word for it — "public", "private", or an enterprise's
// "internal", which is private to everyone outside it however much a token can see.
type Repository struct {
	Private    bool   `json:"private"`
	Visibility string `json:"visibility"`
}

// visibilityWords are the words GitHub's repository API may answer with; any other is not an answer.
var visibilityWords = []string{"public", "private", "internal"}

// Repository is owner/repo's visibility, read with a scoped read-only installation token
// (contents: read + metadata: read). It is the planner's visibility read (CD5, v5 P0-T1): decided
// once per repository by the caller's cache rather than by a model.
//
// A repository GitHub does not show the App — no installation, or a 404 for its scoped token — is
// ErrNoInstallation, and a reply with no visibility word is an error: neither is an answer, so the
// caller refuses rather than planning on a guess.
func (a *App) Repository(ctx context.Context, owner, repo string) (Repository, error) {
	if !validRepo(owner, repo) {
		return Repository{}, ErrNotAPullRequest
	}
	api, err := a.api()
	if err != nil {
		return Repository{}, err
	}
	return retry401Read(a, owner, repo, func() (Repository, error) {
		tok, err := a.readOnlyInstallation(ctx, api, owner, repo)
		if err != nil {
			return Repository{}, err
		}
		var out Repository
		err = a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo, "", tok, nil, &out, maxReply)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			// Installed, but its scoped token cannot read the repository: the App cannot see it.
			return Repository{}, fmt.Errorf("%w: %w", ErrNoInstallation, err)
		case err != nil:
			return Repository{}, err
		case !slices.Contains(visibilityWords, out.Visibility):
			return Repository{}, errors.New("github: the repository reply has no visibility")
		}
		return out, nil
	})
}

// repoPathSegment is one segment of a repository path. Dot-prefixed names like ".github" are
// allowed; "." and ".." are rejected by validRepoPath so no path can escape contents/.
var repoPathSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func validRepoPath(p string) bool {
	if p == "" || len(p) > 1024 {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." || !repoPathSegment.MatchString(seg) {
			return false
		}
	}
	return true
}

// PathExists is whether owner/repo's default branch holds path, as GitHub's contents API answers a
// HEAD with a short-lived read-only installation token (contents: read, zero write permissions;
// v5 P0-T1). Works on both public and private repositories. GitHub's 404 is false; any other
// refusal is an error.
func (a *App) PathExists(ctx context.Context, owner, repo, path string) (bool, error) {
	if !validRepo(owner, repo) {
		return false, ErrNotAPullRequest
	}
	if !validRepoPath(path) {
		return false, errors.New("github: not a repository path")
	}
	api, err := a.api()
	if err != nil {
		return false, err
	}
	return retry401Read(a, owner, repo, func() (bool, error) {
		tok, err := a.readOnlyInstallation(ctx, api, owner, repo)
		if err != nil {
			return false, err
		}
		err = a.do(ctx, api, http.MethodHead, "repos/"+owner+"/"+repo+"/contents/"+path, "", tok, nil, nil, 0)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return false, nil
		case err != nil:
			return false, err
		}
		return true, nil
	})
}

// ListDir returns the paths of regular files directly inside path on owner/repo's default branch,
// read with a short-lived read-only installation token (contents: read). GitHub's 404 or a
// non-directory path returns nil, nil.
func (a *App) ListDir(ctx context.Context, owner, repo, path string) ([]string, error) {
	if !validRepo(owner, repo) {
		return nil, ErrNotAPullRequest
	}
	if !validRepoPath(path) {
		return nil, errors.New("github: not a repository path")
	}
	api, err := a.api()
	if err != nil {
		return nil, err
	}
	return retry401Read(a, owner, repo, func() ([]string, error) {
		tok, err := a.readOnlyInstallation(ctx, api, owner, repo)
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		err = a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/contents/"+path, "", tok, nil, &raw, maxFile)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return nil, nil
		case err != nil:
			return nil, err
		}
		var entries []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &entries) != nil {
			return nil, nil
		}
		var out []string
		for _, e := range entries {
			if e.Type == "file" && e.Path != "" {
				out = append(out, e.Path)
			}
		}
		return out, nil
	})
}

// ReadFile returns the decoded bytes of a file at path on owner/repo's default branch, read with a
// short-lived read-only installation token (contents: read). GitHub's 404 or a non-file returns
// nil, false, nil.
func (a *App) ReadFile(ctx context.Context, owner, repo, path string) ([]byte, bool, error) {
	if !validRepo(owner, repo) {
		return nil, false, ErrNotAPullRequest
	}
	if !validRepoPath(path) {
		return nil, false, errors.New("github: not a repository path")
	}
	api, err := a.api()
	if err != nil {
		return nil, false, err
	}
	type fileRes struct {
		data []byte
		ok   bool
	}
	res, err := retry401Read(a, owner, repo, func() (fileRes, error) {
		tok, err := a.readOnlyInstallation(ctx, api, owner, repo)
		if err != nil {
			return fileRes{}, err
		}
		var raw json.RawMessage
		err = a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/contents/"+path, "", tok, nil, &raw, maxFile)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return fileRes{}, nil
		case err != nil:
			return fileRes{}, err
		}
		var f struct {
			Type     string `json:"type"`
			Encoding string `json:"encoding"`
			Content  string `json:"content"`
		}
		if json.Unmarshal(raw, &f) != nil || f.Encoding != "base64" || (f.Type != "" && f.Type != "file") {
			return fileRes{}, nil
		}
		data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
		if err != nil {
			return fileRes{}, fmt.Errorf("github: decode %s: %w", path, err)
		}
		return fileRes{data: data, ok: true}, nil
	})
	return res.data, res.ok, err
}

// Permission is login's permission on owner/repo as GitHub's collaborator API states it (admin,
// write, read or none), read with owner/repo's installation token, which metadata: read covers.
// GitHub's 404, a login it does not know or one with no access, is "none"; any other refusal
// is an error, never an answer, so the caller fails closed.
func (a *App) Permission(ctx context.Context, owner, repo, login string) (string, error) {
	if !validRepo(owner, repo) {
		return "", ErrNotAPullRequest
	}
	if !githubLogin.MatchString(login) {
		return "", errors.New("github: not a GitHub login")
	}
	api, err := a.api()
	if err != nil {
		return "", err
	}
	return a.retry401(owner, repo, func() (string, error) {
		tok, _, err := a.installation(ctx, api, owner, repo)
		if err != nil {
			return "", err
		}
		var out struct {
			Permission string `json:"permission"`
		}
		err = a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/collaborators/"+login+"/permission", "", tok, nil, &out, maxReply)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return "none", nil
		case err != nil:
			return "", err
		case out.Permission == "":
			return "", errors.New("github: the permission reply has no permission")
		}
		return out.Permission, nil
	})
}

// evict drops the cached write-scoped installation token of owner/repo.
func (a *App) evict(repo string) {
	a.mu.Lock()
	delete(a.tokens, repo)
	a.mu.Unlock()
}

// evictRead drops the cached read-only installation token of owner/repo.
func (a *App) evictRead(repo string) {
	a.mu.Lock()
	delete(a.readTokens, repo)
	a.mu.Unlock()
}

// evictIssue drops the cached issues-write installation token of owner/repo.
func (a *App) evictIssue(repo string) {
	a.mu.Lock()
	delete(a.issueTokens, repo)
	a.mu.Unlock()
}

// issueInstallation returns a short-lived installation token for one repository scoped strictly
// to issues: write, used by web handoff filing without widening tokens or readTokens.
func (a *App) issueInstallation(ctx context.Context, api *url.URL, owner, repo string) (string, error) {
	key := owner + "/" + repo
	unlock, err := a.issueMinting.lock(ctx, key)
	if err != nil {
		return "", err
	}
	defer unlock()
	a.mu.Lock()
	t := a.issueTokens[key]
	a.mu.Unlock()
	if t.value != "" && a.Now().Before(t.exp.Add(-refreshBefore)) {
		return t.value, nil
	}
	appJWT, err := a.appJWT()
	if err != nil {
		return "", err
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/installation", "", appJWT, nil, &inst, maxReply); err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			err = fmt.Errorf("%w: %w", ErrNoInstallation, err)
		}
		return "", err
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	scope := map[string]any{"repositories": []string{repo},
		"permissions": map[string]string{"issues": "write"}}
	if err := a.do(ctx, api, http.MethodPost, "app/installations/"+strconv.FormatInt(inst.ID, 10)+"/access_tokens", "",
		appJWT, scope, &out, maxReply); err != nil {
		return "", err
	}
	if out.Token == "" || !out.ExpiresAt.After(a.Now()) {
		return "", errors.New("github: the token reply has no live token")
	}
	a.mu.Lock()
	if a.issueTokens == nil {
		a.issueTokens = map[string]token{}
	}
	a.issueTokens[key] = token{out.Token, out.ExpiresAt}
	a.mu.Unlock()
	return out.Token, nil
}

// CreatedIssue is an issue the App opened on GitHub.
type CreatedIssue struct {
	Number    int       `json:"number"`
	HTMLURL   string    `json:"html_url"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateIssue opens an issue on owner/repo with labels and returns its number and URL.
func (a *App) CreateIssue(ctx context.Context, owner, repo, title, body string, labels []string) (CreatedIssue, error) {
	if !validRepo(owner, repo) {
		return CreatedIssue{}, ErrNotAPullRequest
	}
	if strings.TrimSpace(title) == "" {
		return CreatedIssue{}, errors.New("github: issue title is required")
	}
	api, err := a.api()
	if err != nil {
		return CreatedIssue{}, err
	}
	payload := map[string]any{"title": title, "body": body}
	if len(labels) > 0 {
		payload["labels"] = labels
	}
	var out CreatedIssue
	err = a.withIssueToken(ctx, api, owner, repo, func(tok string) error {
		return a.do(ctx, api, http.MethodPost, "repos/"+owner+"/"+repo+"/issues", "", tok, payload, &out, maxReply)
	})
	if err == nil && (out.Number <= 0 || out.HTMLURL == "") {
		err = errors.New("github: the issue reply has no number or url")
	}
	if err != nil {
		return CreatedIssue{}, err
	}
	return out, nil
}

// withIssueToken is one call with owner/repo's issues token, minted again once when GitHub refuses it.
func (a *App) withIssueToken(ctx context.Context, api *url.URL, owner, repo string, call func(tok string) error) error {
	tok, err := a.issueInstallation(ctx, api, owner, repo)
	if err != nil {
		return err
	}
	err = call(tok)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
		return err
	}
	a.evictIssue(owner + "/" + repo)
	if tok, err = a.issueInstallation(ctx, api, owner, repo); err != nil {
		return err
	}
	return call(tok)
}

// clockSkew is how far GitHub's clock may run behind this one, when a time of ours is compared with an
// issue's created_at.
const clockSkew = 30 * time.Second

// FindIssue is the newest issue titled title that the App itself opened on owner/repo since since; ok is
// false when there is none. It answers whether an issue whose creation got no reply was filed after all.
// It reads the App's newest perPage issues and pull requests, no more.
func (a *App) FindIssue(ctx context.Context, owner, repo, title string, since time.Time) (issue CreatedIssue, ok bool, err error) {
	if !validRepo(owner, repo) {
		return CreatedIssue{}, false, ErrNotAPullRequest
	}
	api, err := a.api()
	if err != nil {
		return CreatedIssue{}, false, err
	}
	slug, err := a.appSlug(ctx, api)
	if err != nil {
		return CreatedIssue{}, false, err
	}
	title, since = strings.TrimSpace(title), since.Add(-clockSkew).UTC()
	query := url.Values{"creator": {slug + "[bot]"}, "state": {"all"}, "sort": {"created"}, "direction": {"desc"},
		"since": {since.Format(time.RFC3339)}, "per_page": {strconv.Itoa(perPage)}}.Encode()
	var found []struct {
		CreatedIssue
		Title string `json:"title"`
		User  struct {
			Login string `json:"login"`
		} `json:"user"`
		PullRequest json.RawMessage `json:"pull_request"`
	}
	if err := a.withIssueToken(ctx, api, owner, repo, func(tok string) error {
		return a.do(ctx, api, http.MethodGet, "repos/"+owner+"/"+repo+"/issues", query, tok, nil, &found, maxPage)
	}); err != nil {
		return CreatedIssue{}, false, err
	}
	for _, f := range found {
		if strings.TrimSpace(f.Title) == title && f.User.Login == slug+"[bot]" && f.PullRequest == nil && !f.CreatedAt.Before(since) &&
			f.Number > 0 && f.HTMLURL != "" {
			return f.CreatedIssue, true, nil
		}
	}
	return CreatedIssue{}, false, nil
}

// comment is one attempt: a token, the search for the marker, then the post.
func (a *App) comment(ctx context.Context, api *url.URL, owner, repo, number, marker, body string) (string, error) {
	tok, slug, err := a.installation(ctx, api, owner, repo)
	if err != nil {
		return "", err
	}
	path := "repos/" + owner + "/" + repo + "/issues/" + number + "/comments"
	found, err := a.find(ctx, api, path, tok, slug+"[bot]", marker)
	if err != nil || found != "" {
		return found, err
	}
	var out struct {
		HTMLURL string `json:"html_url"`
	}
	if err := a.do(ctx, api, http.MethodPost, path, "", tok, map[string]string{"body": body + "\n\n" + marker}, &out, maxReply); err != nil {
		return "", err
	}
	return out.HTMLURL, nil
}

// find is the html_url of login's comment ending with marker, or "". GitHub
// lists an issue's comments oldest first, so every page up to maxPages is read.
func (a *App) find(ctx context.Context, api *url.URL, path, tok, login, marker string) (string, error) {
	for page := 1; page <= maxPages; page++ {
		var cs []struct {
			Body    string `json:"body"`
			HTMLURL string `json:"html_url"`
			User    struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		query := "per_page=" + strconv.Itoa(perPage) + "&page=" + strconv.Itoa(page)
		if err := a.do(ctx, api, http.MethodGet, path, query, tok, nil, &cs, maxPage); err != nil {
			return "", err
		}
		for _, c := range cs {
			// The marker ends the App's comment (review M6).
			if c.User.Login == login && strings.HasSuffix(strings.TrimSpace(c.Body), marker) {
				return c.HTMLURL, nil
			}
		}
		if len(cs) < perPage {
			return "", nil
		}
	}
	return "", ErrTooManyComments
}
