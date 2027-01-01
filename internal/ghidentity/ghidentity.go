// SPDX-License-Identifier: Apache-2.0

// Package ghidentity resolves an identity provider's user (a token's sub) to the GitHub login they
// linked (spec D7). The source is the GitHub account link (v4 D8), never a token claim: a link is
// made only by authenticating at GitHub. It also says whether the user is still active (#126): the
// broker verifies bearers offline, so only this read refuses a user who stopped signing in after
// their token was minted.
package ghidentity

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Link is one of a user's links. UserID is the external id: for GitHub, the numeric user id. A
// login is deliberately absent; it is stale after a rename.
type Link struct{ IDPID, UserID string }

// ErrInactive is a user that is not active: their link was not seen within its window.
var ErrInactive = errors.New("ghidentity: the user is not active")

// Resolver maps a user to a GitHub login.
type Resolver struct {
	// Active reports whether the user is active; nil skips the check.
	Active  func(ctx context.Context, sub string) (bool, error)
	Links   func(ctx context.Context, sub string) ([]Link, error)
	LoginOf func(ctx context.Context, repo string, githubID int64) (string, error)
	IDOf    func(ctx context.Context, repo, login string) (int64, error)
	IDPID   string
	TTL     time.Duration
	// NegativeTTL caps how long an unlinked (empty login) answer stays cached; zero defaults
	// to 5s, and values above TTL are clamped to TTL so a link written by another process
	// takes effect promptly without waiting for the full TTL.
	NegativeTTL time.Duration
	Now         func() time.Time

	mu         sync.Mutex
	sfActive   singleflight.Group
	sfLogin    singleflight.Group
	cache      map[string]entry
	gen        uint64
	maxEntries int // 0 means defaultMaxEntries
}

// entry caches a user's answers, each with the time it was read; a zero time is not read yet.
type entry struct {
	login   string
	at      time.Time // of login
	active  bool
	stateAt time.Time
}

// defaultMaxEntries bounds the cache; when it is full the oldest entry is dropped.
const defaultMaxEntries = 10_000

// defaultNegativeTTL caps unlinked cache entries so linking GitHub in another process is visible
// quickly while still coalescing short bursts.
const defaultNegativeTTL = 5 * time.Second

func (r *Resolver) loginTTL(login string) time.Duration {
	if login != "" {
		return r.TTL
	}
	neg := r.NegativeTTL
	if neg <= 0 {
		neg = defaultNegativeTTL
	}
	if r.TTL < neg {
		return r.TTL
	}
	return neg
}

// CheckActive is nil when sub is an active user, ErrInactive when it is not, and another
// error when the source cannot say. Both answers are cached for TTL; a failure is not, so the caller
// fails closed.
func (r *Resolver) CheckActive(ctx context.Context, sub string) error {
	if r.Active == nil {
		return nil
	}
	if sub == "" {
		return ErrInactive
	}
	now := r.Now()
	r.mu.Lock()
	e := r.cache[sub]
	r.mu.Unlock()
	if !e.stateAt.IsZero() && now.Sub(e.stateAt) < r.TTL {
		if !e.active {
			return ErrInactive
		}
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("ghidentity: cannot read %s's state: %w", sub, err)
	}
	ch := r.sfActive.DoChan(sub, func() (any, error) {
		now := r.Now()
		r.mu.Lock()
		e := r.cache[sub]
		gen := r.gen
		r.mu.Unlock()
		if !e.stateAt.IsZero() && now.Sub(e.stateAt) < r.TTL {
			return e.active, nil
		}
		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		active, err := r.Active(fctx, sub)
		if err != nil {
			return false, fmt.Errorf("ghidentity: cannot read %s's state: %w", sub, err)
		}
		r.update(sub, gen, func(e *entry) { e.active, e.stateAt = active, now })
		return active, nil
	})
	select {
	case <-ctx.Done():
		return fmt.Errorf("ghidentity: cannot read %s's state: %w", sub, ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			return res.Err
		}
		if active, _ := res.Val.(bool); !active {
			return ErrInactive
		}
		return nil
	}
}

type loginFlightResult struct {
	login string
	repo  string
}

// CachedLogin returns sub's cached GitHub login when a fresh entry exists in memory, without
// consulting the link source or GitHub.
func (r *Resolver) CachedLogin(sub string) (string, bool) {
	if sub == "" || r.IDPID == "" {
		return "", false
	}
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	r.mu.Lock()
	e := r.cache[sub]
	r.mu.Unlock()
	if !e.at.IsZero() && now.Sub(e.at) < r.loginTTL(e.login) {
		return e.login, true
	}
	return "", false
}

// Login is sub's current GitHub login, "" when sub has no link to the GitHub IdP, or ErrInactive
// when sub is not an active user. A cached login stands for TTL (capped by NegativeTTL when
// unlinked); past it a failure is an error and nothing is cached, so the caller fails closed.
func (r *Resolver) Login(ctx context.Context, sub, repo string) (string, error) {
	if sub == "" || r.IDPID == "" {
		return "", nil
	}
	if err := r.CheckActive(ctx, sub); err != nil {
		return "", err
	}
	r.mu.Lock()
	e := r.cache[sub]
	r.mu.Unlock()
	if !e.at.IsZero() && r.Now().Sub(e.at) < r.loginTTL(e.login) {
		return e.login, nil
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("ghidentity: cannot read %s's links: %w", sub, err)
	}
	ch := r.sfLogin.DoChan(sub, func() (any, error) {
		r.mu.Lock()
		e := r.cache[sub]
		gen := r.gen
		r.mu.Unlock()
		if !e.at.IsZero() && r.Now().Sub(e.at) < r.loginTTL(e.login) {
			return loginFlightResult{login: e.login, repo: repo}, nil
		}
		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		login, err := r.resolveLogin(fctx, sub, repo, gen)
		return loginFlightResult{login: login, repo: repo}, err
	})
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("ghidentity: cannot read %s's links: %w", sub, ctx.Err())
	case res := <-ch:
		out, _ := res.Val.(loginFlightResult)
		if res.Err != nil {
			// If a shared flight failed while resolving through a different repository (e.g., an
			// uninstalled repo), retry once using this caller's repository before failing closed.
			if res.Shared && !strings.EqualFold(out.repo, repo) {
				r.mu.Lock()
				gen := r.gen
				r.mu.Unlock()
				return r.resolveLogin(ctx, sub, repo, gen)
			}
			return "", res.Err
		}
		return out.login, nil
	}
}

func (r *Resolver) resolveLogin(ctx context.Context, sub, repo string, gen uint64) (string, error) {
	links, err := r.Links(ctx, sub)
	if err != nil {
		return "", fmt.Errorf("ghidentity: cannot read %s's links: %w", sub, err)
	}
	// Every match counts and two distinct ids are ambiguous: fail closed rather than pick one.
	var id int64
	for _, l := range links {
		if l.IDPID != r.IDPID {
			continue
		}
		n, err := strconv.ParseInt(l.UserID, 10, 64)
		if err != nil || n <= 0 {
			return "", fmt.Errorf("ghidentity: GitHub link of %s holds %q, not a numeric id", sub, l.UserID)
		}
		if id != 0 && n != id {
			return "", fmt.Errorf("ghidentity: %s has several GitHub links", sub)
		}
		id = n
	}
	login := ""
	if id != 0 {
		if login, err = r.LoginOf(ctx, repo, id); err != nil {
			return "", fmt.Errorf("ghidentity: cannot resolve GitHub id %d: %w", id, err)
		}
	}
	at := r.Now()
	r.update(sub, gen, func(e *entry) { e.login, e.at = login, at })
	return login, nil
}

// update applies fn to sub's entry unless Forget ran since gen was read, first dropping the oldest
// entry if sub would grow a full cache.
func (r *Resolver) update(sub string, gen uint64, fn func(*entry)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gen != gen {
		return
	}
	if r.cache == nil {
		r.cache = map[string]entry{}
	}
	limit := r.maxEntries
	if limit == 0 {
		limit = defaultMaxEntries
	}
	if _, known := r.cache[sub]; !known && len(r.cache) >= limit {
		oldest, first := "", true
		var at time.Time
		for k, v := range r.cache {
			if t := v.read(); first || t.Before(at) {
				oldest, at, first = k, t, false
			}
		}
		delete(r.cache, oldest)
	}
	e := r.cache[sub]
	fn(&e)
	r.cache[sub] = e
}

// read is when the entry's latest answer was read.
func (e entry) read() time.Time {
	if e.stateAt.After(e.at) {
		return e.stateAt
	}
	return e.at
}

// UserID resolves a GitHub login to its numeric GitHub user id through IDOf. It returns 0 with a
// nil error when login is empty, IDOf is unset, or GitHub knows no such user.
func (r *Resolver) UserID(ctx context.Context, repo, login string) (int64, error) {
	if login == "" || r.IDOf == nil {
		return 0, nil
	}
	id, err := r.IDOf(ctx, repo, login)
	if err != nil {
		return 0, fmt.Errorf("ghidentity: cannot resolve GitHub login %q: %w", login, err)
	}
	return id, nil
}

// Forget drops sub's cached answers: its link was just written or removed, so the next read asks
// again instead of serving the old login for TTL.
func (r *Resolver) Forget(sub string) {
	r.mu.Lock()
	r.gen++
	delete(r.cache, sub)
	r.mu.Unlock()
	r.sfActive.Forget(sub)
	r.sfLogin.Forget(sub)
}
