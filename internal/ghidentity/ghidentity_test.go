// SPDX-License-Identifier: Apache-2.0

package ghidentity_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/ghidentity"
)

func TestLoginFollowsTheGitHubLink(t *testing.T) {
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: 5 * time.Minute, Now: time.Now,
		Links: func(_ context.Context, user string) ([]ghidentity.Link, error) {
			if user == "u1" {
				return []ghidentity.Link{{IDPID: "google-idp", UserID: "1"}, {IDPID: "gh-idp", UserID: "583231"}}, nil
			}
			return []ghidentity.Link{{IDPID: "google-idp", UserID: "2"}}, nil
		},
		LoginOf: func(_ context.Context, repo string, id int64) (string, error) {
			if id != 583231 || repo != "Smana/x" {
				t.Fatalf("resolved id %d for %q", id, repo)
			}
			return "octocat", nil
		}}
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); err != nil || got != "octocat" {
		t.Fatalf("linked user: %q %v", got, err)
	}
	if got, err := r.Login(context.Background(), "u2", "Smana/x"); err != nil || got != "" {
		t.Fatalf("unlinked user: %q %v", got, err)
	}
}

func TestOnlyTheConfiguredIdPCounts(t *testing.T) {
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: time.Minute, Now: time.Now,
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			return []ghidentity.Link{{IDPID: "other-oauth-idp", UserID: "583231"}}, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) { return "octocat", nil }}
	if got, _ := r.Login(context.Background(), "u1", "Smana/x"); got != "" {
		t.Fatalf("a non-GitHub IdP's link was trusted: %q", got)
	}
}

func TestLoginFailsClosedPastTheCache(t *testing.T) {
	now := time.Unix(0, 0)
	fail := false
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: 5 * time.Minute, Now: func() time.Time { return now },
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			if fail {
				return nil, errors.New("zitadel down")
			}
			return []ghidentity.Link{{IDPID: "gh-idp", UserID: "583231"}}, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) { return "octocat", nil }}
	if got, _ := r.Login(context.Background(), "u1", "Smana/x"); got != "octocat" {
		t.Fatal("first resolve")
	}
	fail = true
	now = now.Add(4 * time.Minute)
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); got != "octocat" || err != nil {
		t.Fatalf("a fresh cache must stand: %q %v", got, err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := r.Login(context.Background(), "u1", "Smana/x"); err == nil {
		t.Fatal("must fail closed past the TTL")
	}
}

func TestAFailedGitHubLookupIsNotCached(t *testing.T) {
	calls, down := 0, true
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: time.Minute, Now: time.Now,
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			return []ghidentity.Link{{IDPID: "gh-idp", UserID: "583231"}}, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) {
			calls++
			if down {
				return "", errors.New("github down")
			}
			return "octocat", nil
		}}
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); err == nil || got != "" {
		t.Fatalf("a GitHub failure must be an error: %q %v", got, err)
	}
	down = false
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); err != nil || got != "octocat" || calls != 2 {
		t.Fatalf("the failure was cached: %q %v after %d calls", got, err, calls)
	}
}

func TestANonNumericLinkIdIsAnError(t *testing.T) {
	for _, id := range []string{"octocat", "", "0", "-5"} {
		r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: time.Minute, Now: time.Now,
			Links: func(context.Context, string) ([]ghidentity.Link, error) {
				return []ghidentity.Link{{IDPID: "gh-idp", UserID: id}}, nil
			},
			LoginOf: func(context.Context, string, int64) (string, error) { return "octocat", nil }}
		if got, err := r.Login(context.Background(), "u1", "Smana/x"); err == nil || got != "" {
			t.Fatalf("id %q: %q %v", id, got, err)
		}
	}
}

func TestTheCacheIsBoundedAndEvictsTheOldest(t *testing.T) {
	now := time.Unix(0, 0)
	calls := map[string]int{}
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: time.Hour, Now: func() time.Time { return now },
		Links: func(_ context.Context, u string) ([]ghidentity.Link, error) {
			calls[u]++
			return nil, nil
		}}
	ghidentity.SetMaxEntries(r, 3)
	for i := range 4 {
		now = now.Add(time.Second)
		if _, err := r.Login(context.Background(), "u"+strconv.Itoa(i), "Smana/x"); err != nil {
			t.Fatal(err)
		}
	}
	if n := ghidentity.Len(r); n != 3 {
		t.Fatalf("cache holds %d entries, cap is 3", n)
	}
	_, _ = r.Login(context.Background(), "u3", "Smana/x") // newest: still cached
	_, _ = r.Login(context.Background(), "u0", "Smana/x") // oldest: evicted, looked up again
	if calls["u3"] != 1 || calls["u0"] != 2 {
		t.Fatalf("lookups: %v", calls)
	}
}

func TestSeveralGitHubLinksFailClosed(t *testing.T) {
	links := []ghidentity.Link{{IDPID: "gh-idp", UserID: "1"}, {IDPID: "gh-idp", UserID: "2"}}
	r := &ghidentity.Resolver{IDPID: "gh-idp", TTL: time.Minute, Now: time.Now,
		Links:   func(context.Context, string) ([]ghidentity.Link, error) { return links, nil },
		LoginOf: func(context.Context, string, int64) (string, error) { return "octocat", nil }}
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); err == nil || got != "" {
		t.Fatalf("ambiguous links: %q %v", got, err)
	}
	if ghidentity.Len(r) != 0 {
		t.Fatal("an ambiguous answer was cached")
	}
	links = []ghidentity.Link{{IDPID: "gh-idp", UserID: "1"}, {IDPID: "gh-idp", UserID: "1"}}
	if got, err := r.Login(context.Background(), "u1", "Smana/x"); err != nil || got != "octocat" {
		t.Fatalf("a repeated identical link is not ambiguous: %q %v", got, err)
	}
}

func TestForgetDuringInFlightLoginDoesNotRecache(t *testing.T) {
	inFlight := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	r := &ghidentity.Resolver{
		IDPID: "gh-idp",
		TTL:   5 * time.Minute,
		Now:   time.Now,
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			if calls.Add(1) == 1 {
				close(inFlight)
				<-release
				return []ghidentity.Link{{IDPID: "gh-idp", UserID: "42"}}, nil
			}
			// Link was revoked before the second lookup.
			return nil, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) {
			return "octocat", nil
		},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if got, err := r.Login(context.Background(), "u1", "Smana/x"); err != nil || got != "octocat" {
			t.Errorf("in-flight Login: %q %v", got, err)
		}
	}()

	<-inFlight
	r.Forget("u1")
	close(release)
	wg.Wait()

	// The stale in-flight result must not have been cached; the next lookup sees the revocation.
	got, err := r.Login(context.Background(), "u1", "Smana/x")
	if err != nil || got != "" {
		t.Fatalf("after Forget, Login = %q, %v; want empty (revoked)", got, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("Links calls = %d, want 2", calls.Load())
	}
}

func TestSingleflightCoalescesConcurrentLoginsAndActive(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var activeCalls, linkCalls, loginCalls atomic.Int32
	r := &ghidentity.Resolver{
		IDPID: "gh-idp",
		TTL:   5 * time.Minute,
		Now:   time.Now,
		Active: func(context.Context, string) (bool, error) {
			activeCalls.Add(1)
			return true, nil
		},
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			if linkCalls.Add(1) == 1 {
				close(started)
			}
			<-release
			return []ghidentity.Link{{IDPID: "gh-idp", UserID: "42"}}, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) {
			loginCalls.Add(1)
			return "octocat", nil
		},
	}
	const n = 8
	var wg sync.WaitGroup
	wg.Add(n)
	for i := range n {
		go func(i int) {
			defer wg.Done()
			got, err := r.Login(context.Background(), "u1", "Smana/repo-"+strconv.Itoa(i))
			if err != nil || got != "octocat" {
				t.Errorf("Login = %q, %v; want octocat, nil", got, err)
			}
		}(i)
	}
	<-started
	time.Sleep(15 * time.Millisecond)
	close(release)
	wg.Wait()
	if linkCalls.Load() != 1 || loginCalls.Load() != 1 {
		t.Fatalf("linkCalls=%d loginCalls=%d, want 1 and 1", linkCalls.Load(), loginCalls.Load())
	}
	if activeCalls.Load() > 2 {
		t.Fatalf("activeCalls=%d, expected coalescing", activeCalls.Load())
	}
}

func TestResolverUserID(t *testing.T) {
	r := &ghidentity.Resolver{
		IDOf: func(_ context.Context, repo, login string) (int64, error) {
			if repo == "Smana/a" && login == "bob" {
				return 4242, nil
			}
			if login == "boom" {
				return 0, errors.New("github down")
			}
			return 0, nil
		},
	}
	if id, err := r.UserID(t.Context(), "Smana/a", "bob"); err != nil || id != 4242 {
		t.Fatalf("bob: %d %v", id, err)
	}
	if id, err := r.UserID(t.Context(), "Smana/a", "ghost"); err != nil || id != 0 {
		t.Fatalf("ghost: %d %v", id, err)
	}
	if id, err := r.UserID(t.Context(), "Smana/a", ""); err != nil || id != 0 {
		t.Fatalf("empty: %d %v", id, err)
	}
	if _, err := r.UserID(t.Context(), "Smana/a", "boom"); err == nil {
		t.Fatal("boom: expected error")
	}
	if id, err := (&ghidentity.Resolver{}).UserID(t.Context(), "Smana/a", "bob"); err != nil || id != 0 {
		t.Fatalf("nil IDOf: %d %v", id, err)
	}
}

func TestCachedLogin(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	var calls int
	r := &ghidentity.Resolver{
		IDPID: "github",
		TTL:   5 * time.Minute,
		Now:   func() time.Time { return now },
		Links: func(context.Context, string) ([]ghidentity.Link, error) {
			calls++
			return []ghidentity.Link{{IDPID: "github", UserID: "42"}}, nil
		},
		LoginOf: func(context.Context, string, int64) (string, error) { return "alice", nil },
	}
	if login, ok := r.CachedLogin("sub-1"); ok || login != "" || calls != 0 {
		t.Fatalf("uncached = (%q, %v) calls=%d, want empty false 0", login, ok, calls)
	}
	if login, err := r.Login(t.Context(), "sub-1", "Smana/a"); err != nil || login != "alice" {
		t.Fatalf("Login = (%q, %v), want alice", login, err)
	}
	before := calls
	if login, ok := r.CachedLogin("sub-1"); !ok || login != "alice" || calls != before {
		t.Fatalf("cached = (%q, %v) calls=%d (before %d), want alice true", login, ok, calls, before)
	}
	now = now.Add(5 * time.Minute)
	if login, ok := r.CachedLogin("sub-1"); ok || login != "" || calls != before {
		t.Fatalf("expired = (%q, %v) calls=%d, want empty false", login, ok, calls)
	}

	nilClock := &ghidentity.Resolver{IDPID: "github", TTL: time.Minute}
	if login, ok := nilClock.CachedLogin("sub-1"); ok || login != "" {
		t.Fatalf("nil Now uncached = (%q, %v), want empty false", login, ok)
	}
}

func TestUnlinkedAnswerExpiresQuickly(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	linked := false
	var unlinkedCalls, linkedCalls int
	r := &ghidentity.Resolver{
		IDPID: "gh-idp",
		TTL:   5 * time.Minute,
		Now:   func() time.Time { return now },
		Links: func(_ context.Context, sub string) ([]ghidentity.Link, error) {
			if sub == "linked" {
				linkedCalls++
				return []ghidentity.Link{{IDPID: "gh-idp", UserID: "42"}}, nil
			}
			unlinkedCalls++
			if linked {
				return []ghidentity.Link{{IDPID: "gh-idp", UserID: "99"}}, nil
			}
			return nil, nil
		},
		LoginOf: func(_ context.Context, _ string, id int64) (string, error) {
			if id == 42 {
				return "octocat", nil
			}
			return "alice", nil
		},
	}

	// Prime both users: one linked, one unlinked.
	if got, err := r.Login(t.Context(), "linked", "Smana/x"); err != nil || got != "octocat" {
		t.Fatalf("initial linked: %q %v", got, err)
	}
	if got, err := r.Login(t.Context(), "unlinked", "Smana/x"); err != nil || got != "" {
		t.Fatalf("initial unlinked: %q %v", got, err)
	}

	// User links GitHub in another process (broker), so factory's Forget was not called.
	linked = true

	// Within the 5s negative TTL, bursts are still coalesced from cache.
	now = now.Add(4 * time.Second)
	if got, err := r.Login(t.Context(), "unlinked", "Smana/x"); err != nil || got != "" || unlinkedCalls != 1 {
		t.Fatalf("within negative TTL: got=%q err=%v calls=%d, want empty nil 1", got, err, unlinkedCalls)
	}
	if got, ok := r.CachedLogin("unlinked"); !ok || got != "" {
		t.Fatalf("CachedLogin within negative TTL: (%q, %v), want (\"\", true)", got, ok)
	}

	// Once 5s elapses, the negative cache entry expires for both CachedLogin and Login.
	now = now.Add(time.Second)
	if got, ok := r.CachedLogin("unlinked"); ok || got != "" {
		t.Fatalf("CachedLogin past negative TTL: (%q, %v), want (\"\", false)", got, ok)
	}
	if got, err := r.Login(t.Context(), "unlinked", "Smana/x"); err != nil || got != "alice" || unlinkedCalls != 2 {
		t.Fatalf("past negative TTL: got=%q err=%v calls=%d, want alice nil 2", got, err, unlinkedCalls)
	}

	// Meanwhile the linked user stays cached for the full 5m TTL.
	now = now.Add(4 * time.Minute)
	if got, ok := r.CachedLogin("linked"); !ok || got != "octocat" {
		t.Fatalf("CachedLogin linked within TTL: (%q, %v), want (octocat, true)", got, ok)
	}
	if got, err := r.Login(t.Context(), "linked", "Smana/x"); err != nil || got != "octocat" || linkedCalls != 1 {
		t.Fatalf("linked within TTL: got=%q err=%v calls=%d, want octocat nil 1", got, err, linkedCalls)
	}

	// Custom NegativeTTL is respected and clamped by TTL when TTL is shorter.
	for _, tc := range []struct {
		name        string
		ttl         time.Duration
		negativeTTL time.Duration
		wantTTL     time.Duration
	}{
		{name: "custom NegativeTTL shorter than TTL", ttl: 5 * time.Minute, negativeTTL: 2 * time.Second, wantTTL: 2 * time.Second},
		{name: "NegativeTTL clamped to shorter TTL", ttl: 2 * time.Second, negativeTTL: 10 * time.Second, wantTTL: 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(0, 0)
			var calls int
			rc := &ghidentity.Resolver{
				IDPID:       "gh-idp",
				TTL:         tc.ttl,
				NegativeTTL: tc.negativeTTL,
				Now:         func() time.Time { return now },
				Links: func(context.Context, string) ([]ghidentity.Link, error) {
					calls++
					return nil, nil
				},
			}
			if _, err := rc.Login(t.Context(), "u", "Smana/x"); err != nil {
				t.Fatal(err)
			}
			now = now.Add(tc.wantTTL - time.Millisecond)
			if _, ok := rc.CachedLogin("u"); !ok {
				t.Fatalf("negative entry expired before %v", tc.wantTTL)
			}
			now = now.Add(time.Millisecond)
			if _, ok := rc.CachedLogin("u"); ok {
				t.Fatalf("negative entry still cached at %v", tc.wantTTL)
			}
			if _, err := rc.Login(t.Context(), "u", "Smana/x"); err != nil {
				t.Fatal(err)
			}
			if calls != 2 {
				t.Fatalf("calls = %d, want 2", calls)
			}
		})
	}
}
