// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/sponsored"
)

// The catalogue cache's bounds (P18): an answer is good for a minute, and at most 256 are kept.
const (
	catalogueTTL = 60 * time.Second
	catalogueCap = 256
)

// errCatalogueUnavailable is a catalogue read that failed for a reason the caller cannot fix: the
// factory did not answer, answered an error, or none is configured. A refusal the factory meant
// (not_found, human_only, not_linked) is not this error: it is a runrequest.ErrRefused.
var errCatalogueUnavailable = errors.New("catalogue unavailable")

// errCatalogueUnconfigured is a local-mode broker's served-list read (D33) that configuration, not
// time, will fix: no factory token is configured, or the factory does not admit system:broker. It
// is an errCatalogueUnavailable too.
var errCatalogueUnconfigured = fmt.Errorf("%w: the broker's factory token is not set up for the catalogue", errCatalogueUnavailable)

// CatalogueSource is the factory's catalogue route as the broker reads it, with the caller's own
// token; runrequest.Factory implements it.
type CatalogueSource interface {
	Catalogue(ctx context.Context, accessToken, repository, onBehalfOf string) (catalogue.Catalogue, error)
	Repositories(ctx context.Context, accessToken string) ([]string, error)
}

// CatalogueReads counts a read by outcome; *metrics.Set implements it.
type CatalogueReads interface {
	IntakeCatalogueRead(ctx context.Context, outcome string)
}

// CatalogueCache reads a repository's catalogue from the factory and keeps each answer for a
// minute, per repository and per caller: the answer carries the caller's own maintainer flag, so
// one caller's is never served to another (P18). It holds at most 256 answers, dropping the least
// recently used. An error is never cached.
type CatalogueCache struct {
	src     CatalogueSource
	reads   CatalogueReads
	now     func() time.Time
	mu      sync.Mutex
	sf      singleflight.Group
	entries map[string]*list.Element
	order   *list.List // front is the most recently used
}

type catalogueEntry struct {
	key     string
	until   time.Time
	catalog catalogue.Catalogue
	repos   []string
}

// NewCatalogueCache is a cache over src. reads and now may be nil: no counting, the wall clock.
func NewCatalogueCache(src CatalogueSource, reads CatalogueReads, now func() time.Time) *CatalogueCache {
	if now == nil {
		now = time.Now
	}
	return &CatalogueCache{src: src, reads: reads, now: now, entries: map[string]*list.Element{}, order: list.New()}
}

// canonicalOnBehalfOf normalizes Slack's legacy "slack:<team>/<user>" and canonical
// "chat:slack:<team>/<user>" spellings to one cache key so Slack handoff and filing share an entry.
func canonicalOnBehalfOf(onBehalfOf string) string {
	if id, err := sponsored.ParseChatIdentity(onBehalfOf); err == nil {
		return id.String()
	}
	if rest, ok := strings.CutPrefix(onBehalfOf, "slack:"); ok {
		return "chat:slack:" + rest
	}
	return onBehalfOf
}

// catalogueKey is (lowercase repository, caller, who the caller acts for): a sponsored principal's
// answer is the Slack user's, not the principal's.
func catalogueKey(p authn.Principal, repository, onBehalfOf string) string {
	return strings.ToLower(repository) + "\x00" + p.ID + "\x00" + canonicalOnBehalfOf(onBehalfOf)
}

// repositoriesKey is the cache key for the factory's served repository list, keyed by caller.
func repositoriesKey(p authn.Principal) string {
	return "\x00repos\x00" + p.ID
}

// Get is repository's catalogue for p. A factory refusal comes back as the runrequest.ErrRefused it
// is; every other failure is errCatalogueUnavailable.
func (c *CatalogueCache) Get(ctx context.Context, p authn.Principal, repository, onBehalfOf string) (catalogue.Catalogue, error) {
	if c == nil || c.src == nil {
		return catalogue.Catalogue{}, errCatalogueUnavailable
	}
	key := catalogueKey(p, repository, onBehalfOf)
	if e, ok := c.cached(key); ok {
		c.count(ctx, metrics.CatalogueHit)
		return e.catalog, nil
	}
	if err := ctx.Err(); err != nil {
		return catalogue.Catalogue{}, fmt.Errorf("%w: %w", errCatalogueUnavailable, err)
	}
	ch := c.sf.DoChan(key, func() (any, error) {
		if e, ok := c.cached(key); ok {
			c.count(ctx, metrics.CatalogueHit)
			return e.catalog, nil
		}
		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		cat, err := c.src.Catalogue(fctx, p.AccessToken, repository, onBehalfOf)
		if err != nil {
			c.count(fctx, metrics.CatalogueError)
			var ref runrequest.ErrRefused
			if errors.As(err, &ref) && ref.Status < http.StatusInternalServerError {
				return catalogue.Catalogue{}, err
			}
			return catalogue.Catalogue{}, fmt.Errorf("%w: %w", errCatalogueUnavailable, err)
		}
		c.count(fctx, metrics.CatalogueMiss)
		c.store(&catalogueEntry{key: key, catalog: cat})
		return cat, nil
	})
	select {
	case <-ctx.Done():
		return catalogue.Catalogue{}, fmt.Errorf("%w: %w", errCatalogueUnavailable, ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			return catalogue.Catalogue{}, res.Err
		}
		cat, _ := res.Val.(catalogue.Catalogue)
		return cat, nil
	}
}

// Repositories is the factory's served repository list for p, cached for catalogueTTL (WF12). No
// stale list older than the cache's lifetime is ever returned.
func (c *CatalogueCache) Repositories(ctx context.Context, p authn.Principal) ([]string, error) {
	if c == nil || c.src == nil {
		return nil, errCatalogueUnavailable
	}
	key := repositoriesKey(p)
	if e, ok := c.cached(key); ok {
		c.count(ctx, metrics.CatalogueHit)
		return slices.Clone(e.repos), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", errCatalogueUnavailable, err)
	}
	ch := c.sf.DoChan(key, func() (any, error) {
		if e, ok := c.cached(key); ok {
			c.count(ctx, metrics.CatalogueHit)
			return slices.Clone(e.repos), nil
		}
		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		repos, err := c.src.Repositories(fctx, p.AccessToken)
		if err != nil {
			c.count(fctx, metrics.CatalogueError)
			var ref runrequest.ErrRefused
			if errors.As(err, &ref) && ref.Status < http.StatusInternalServerError {
				return nil, err
			}
			return nil, fmt.Errorf("%w: %w", errCatalogueUnavailable, err)
		}
		c.count(fctx, metrics.CatalogueMiss)
		cloned := slices.Clone(repos)
		c.store(&catalogueEntry{key: key, repos: cloned})
		return cloned, nil
	})
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errCatalogueUnavailable, ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		repos, _ := res.Val.([]string)
		return slices.Clone(repos), nil
	}
}

func (c *CatalogueCache) count(ctx context.Context, outcome string) {
	if c.reads != nil {
		c.reads.IntakeCatalogueRead(ctx, outcome)
	}
}

func (c *CatalogueCache) cached(key string) (*catalogueEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	e, _ := el.Value.(*catalogueEntry)
	if !c.now().Before(e.until) {
		c.order.Remove(el)
		delete(c.entries, key)
		return nil, false
	}
	c.order.MoveToFront(el)
	return e, true
}

func (c *CatalogueCache) store(e *catalogueEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.until = c.now().Add(catalogueTTL)
	if el, ok := c.entries[e.key]; ok {
		el.Value = e
		c.order.MoveToFront(el)
		return
	}
	c.entries[e.key] = c.order.PushFront(e)
	for c.order.Len() > catalogueCap {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		if old, ok := oldest.Value.(*catalogueEntry); ok {
			delete(c.entries, old.key)
		}
	}
}
