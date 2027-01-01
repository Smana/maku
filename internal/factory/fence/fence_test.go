// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/repopath"
)

func TestParse(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
		ok       bool
	}{
		"one factory":               {"factory: aws-0\n", "aws-0", true},
		"a comment":                 {"# owner: platform\nfactory: gcp-0\n", "gcp-0", true},
		"empty":                     {"", "", false},
		"no factory key":            {"owner: aws-0\n", "", false},
		"an unknown key":            {"factory: aws-0\nalso: gcp-0\n", "", false},
		"a list":                    {"factory: [aws-0, gcp-0]\n", "", false},
		"not a name":                {"factory: AWS 0\n", "", false},
		"an empty name":             {"factory: \"\"\n", "", false},
		"not yaml":                  {"factory: [\n", "", false},
		"classes beside factory":    {"factory: aws-0\nclasses: {docs-links: {mode: live}}\n", "aws-0", true},
		"invalid classes still own": {"factory: aws-0\nclasses: [not, a, map]\n", "aws-0", true},
		"classes without factory":   {"classes: {}\n", "", false},
		// B15: the binding shape never decides ownership either (found by PR H: it read as not owned).
		"bindings beside factory":    {"factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n", "aws-0", true},
		"invalid bindings still own": {"factory: aws-0\nmergePolicies: {not: a list}\n", "aws-0", true},
		"a workflow beside factory":  {"factory: aws-0\nworkflow: {default: careful}\n", "aws-0", true},
		"an invalid one still owns":  {"factory: aws-0\nworkflow: [careful]\n", "aws-0", true},
		"releases beside factory":    {"factory: aws-0\nreleases: v*\n", "aws-0", true},
		"invalid ones still own":     {"factory: aws-0\nreleases: [v*]\n", "aws-0", true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Parse([]byte(tc.in))
			if (err == nil) != tc.ok || got != tc.want {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
}

// file is one repository's fence file as GitHub would answer it.
type file struct {
	body  string
	found bool
	err   error
}

type files struct {
	mu    sync.Mutex
	by    map[string]file
	paths map[string]string
}

func (f *files) set(repo string, v file) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.by[repo] = v
}

func (f *files) read(_ context.Context, repo string) (string, []byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.by[repo]
	if !ok {
		return "", nil, false, errors.New("no connection")
	}
	return cmp.Or(f.paths[repo], repopath.OldFile), []byte(v.body), v.found, v.err
}

// D7: a repository is this factory's only when its default branch names this factory. Absent,
// unreadable or naming another, it is not; a read that fails keeps the last answer until it is
// Stale, then it is not either.
func TestOwnership(t *testing.T) {
	now := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
	fs := &files{by: map[string]file{
		"Smana/mine":    {"factory: aws-0\n", true, nil},
		"Smana/theirs":  {"factory: gcp-0\n", true, nil},
		"Smana/absent":  {"", false, nil},
		"Smana/garbled": {"factory: [\n", true, nil},
	}}
	var recorded sync.Map
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: listed("Smana/mine", "Smana/theirs", "Smana/absent", "Smana/garbled", "Smana/unwired"),
		Stale: 15 * time.Minute, Now: func() time.Time { return now },
		OnState: func(_ context.Context, repo string, owned bool) { recorded.Store(repo, owned) }}
	if f.Owned("Smana/mine") {
		t.Fatal("owned before the first read")
	}
	_ = f.Refresh(t.Context())
	for repo, want := range map[string]bool{"Smana/mine": true, "smana/MINE": true, "Smana/theirs": false, "Smana/absent": false,
		"Smana/garbled": false, "Smana/unwired": false, "Smana/unlisted": false} {
		if got := f.Owned(repo); got != want {
			t.Errorf("%s: owned %v, want %v", repo, got, want)
		}
	}
	if v, _ := recorded.Load("Smana/mine"); v != true {
		t.Fatal("the gauge hears the state")
	}
	if v, _ := recorded.Load("Smana/theirs"); v != false {
		t.Fatal("the gauge hears an unowned repository")
	}
	fs.set("Smana/mine", file{err: errors.New("github down")})
	now = now.Add(10 * time.Minute)
	_ = f.Refresh(t.Context())
	if !f.Owned("Smana/mine") {
		t.Fatal("a failed read keeps a fresh answer")
	}
	now = now.Add(6 * time.Minute)
	if f.Owned("Smana/mine") {
		t.Fatal("past Stale with no fresh read, the repository is not owned")
	}
	fs.set("Smana/mine", file{"factory: gcp-0\n", true, nil})
	_ = f.Refresh(t.Context())
	if f.Owned("Smana/mine") {
		t.Fatal("the fence moved to another factory")
	}
}

// The fence decides ownership alone (MP13): a class policy it cannot read is the observer's
// problem, and it reaches the observer only from a repository this factory owns.
func TestRefreshHandsTheOwnedFileToOnFile(t *testing.T) {
	fs := &files{by: map[string]file{
		"o/mine":   {body: "factory: aws-0\nclasses: {}\n", found: true},
		"o/theirs": {body: "factory: gcp-0\n", found: true},
		"o/broken": {err: errors.New("github down")},
	}}
	var got []string
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: listed("o/mine", "o/theirs", "o/broken"),
		Stale: time.Hour, Now: time.Now,
		OnFile: func(_ context.Context, repo string, body []byte) { got = append(got, repo+"="+string(body)) }}
	if err := f.Refresh(t.Context()); err == nil {
		t.Fatal("the failed read is reported")
	}
	if want := []string{"o/mine=factory: aws-0\nclasses: {}\n"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A hardening block extends a repository's protected paths (hardening design, Protected paths) and
// never decides ownership: one that does not parse is hardening's to read closed, not the fence's.
func TestParseAcceptsHardening(t *testing.T) {
	for name, in := range map[string]string{
		"a hardening map":    "factory: gcp-0\nhardening:\n  protectedPaths: [{path: scripts/ci/**, on: blocked}]\n  minAuthorTrust: merged\n",
		"a hardening scalar": "factory: gcp-0\nhardening: 3\n",
		"beside classes":     "factory: gcp-0\nclasses: {}\nhardening: {}\n",
		"an unknown sub-key": "factory: gcp-0\nhardening: {slack: true}\n",
		"an empty hardening": "factory: gcp-0\nhardening:\n",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Parse([]byte(in))
			if err != nil || got != "gcp-0" {
				t.Fatalf("%q %v, want gcp-0", got, err)
			}
		})
	}
	if _, err := Parse([]byte("hardening: {}\n")); err == nil {
		t.Fatal("a hardening block without factory is not owned")
	}
}

func listed(names ...string) func() []string { return func() []string { return names } }

// Factory resources D12: the list is read per pass, so a repository a publish adds is read on the
// next pass, and one it removes is no longer owned, its state dropped.
func TestRefreshFollowsTheListedRepositories(t *testing.T) {
	fs := &files{by: map[string]file{
		"o/a": {body: "factory: aws-0\n", found: true},
		"o/b": {body: "factory: aws-0\n", found: true},
	}}
	names := []string{"o/a"}
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: func() []string { return names },
		Stale: time.Hour, Now: time.Now}
	_ = f.Refresh(t.Context())
	if !f.Owned("o/a") || f.Owned("o/b") {
		t.Fatalf("first pass: a %v, b %v", f.Owned("o/a"), f.Owned("o/b"))
	}
	names = []string{"o/b"}
	_ = f.Refresh(t.Context())
	if f.Owned("o/a") || !f.Owned("o/b") {
		t.Fatalf("after the publish: a %v, b %v", f.Owned("o/a"), f.Owned("o/b"))
	}
	f.mu.RLock()
	_, kept := f.state["o/a"]
	f.mu.RUnlock()
	if kept {
		t.Fatal("a removed repository's state lingers")
	}
}

// A Kick refreshes at once, between periods; kicks coalesce and never block.
func TestKickRefreshesBetweenPeriods(t *testing.T) {
	fs := &files{by: map[string]file{"o/a": {body: "factory: aws-0\n", found: true}}}
	var mu sync.Mutex
	names, passes := []string{"o/none"}, 0
	read := func(ctx context.Context, repo string) (string, []byte, bool, error) {
		mu.Lock()
		passes++
		mu.Unlock()
		return fs.read(ctx, repo)
	}
	f := &Fence{Name: "aws-0", Read: read, Repositories: func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(names) },
		Every: time.Hour, Stale: time.Hour, Now: time.Now}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _ = f.Start(ctx) }()
	wait := func(what string, ok func() bool) {
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("no first pass", func() bool { mu.Lock(); defer mu.Unlock(); return passes > 0 })
	mu.Lock()
	names = []string{"o/a"}
	mu.Unlock()
	f.Kick()
	f.Kick()
	wait("a kick did not refresh before the hour", func() bool { return f.Owned("o/a") })
}

// Review of #540: a repository dropped from the list is heard once, so its gauges and its
// visibility go with it.
func TestRefreshForgetsADroppedRepository(t *testing.T) {
	repos := []string{"Smana/a", "Smana/b"}
	var forgotten []string
	f := &Fence{Name: "aws-0", Repositories: func() []string { return repos }, Every: time.Minute, Stale: time.Hour, Now: time.Now,
		Read: func(context.Context, string) (string, []byte, bool, error) {
			return repopath.OldFile, []byte("factory: aws-0\n"), true, nil
		},
		OnForget: func(_ context.Context, repo string) { forgotten = append(forgotten, repo) }}
	_ = f.Refresh(t.Context())
	repos = []string{"Smana/a"}
	_ = f.Refresh(t.Context())
	_ = f.Refresh(t.Context())
	if !slices.Equal(forgotten, []string{"smana/b"}) {
		t.Fatalf("forgotten %v, want [smana/b] once", forgotten)
	}
}

// #784 (D11): FenceMissing distinguishes a missing fence file from one naming another factory.
func TestFenceMissing(t *testing.T) {
	clock := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	fs := &files{by: map[string]file{
		"o/owned":   {body: "factory: aws-0\n", found: true},
		"o/other":   {body: "factory: gcp-0\n", found: true},
		"o/absent":  {found: false},
		"o/invalid": {body: "not: [yaml", found: true},
	}}
	f := &Fence{
		Name:         "aws-0",
		Read:         fs.read,
		Repositories: func() []string { return []string{"o/owned", "o/other", "o/absent", "o/invalid"} },
		Stale:        time.Hour,
		Now:          func() time.Time { return clock },
	}
	if f.FenceMissing("o/absent") {
		t.Fatal("unread repo reported FenceMissing=true")
	}
	if err := f.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !f.FenceMissing("o/absent") {
		t.Fatal("absent fence reported FenceMissing=false")
	}
	for _, repo := range []string{"o/owned", "o/other", "o/invalid"} {
		if f.FenceMissing(repo) {
			t.Errorf("%s reported FenceMissing=true, want false", repo)
		}
	}
	clock = clock.Add(2 * time.Hour)
	if f.FenceMissing("o/absent") {
		t.Fatal("stale entry reported FenceMissing=true")
	}
}

// A fresh read says whose a repository is, this factory's or not.
func TestUnread(t *testing.T) {
	clock := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	repos := []string{"O/Owned", "o/other", "o/absent", "o/invalid"}
	fs := &files{by: map[string]file{
		"O/Owned": {body: "factory: aws-0\n", found: true}, "o/other": {body: "factory: gcp-0\n", found: true},
		"o/absent": {found: false}, "o/invalid": {body: "not: [yaml", found: true},
	}}
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: func() []string { return append(repos, "o/unreachable") }, Stale: time.Hour,
		Now: func() time.Time { return clock }}
	all := func(want bool, when string) {
		t.Helper()
		for _, repo := range repos {
			if got := f.Unread(repo); got != want {
				t.Errorf("%s: Unread(%s) = %v", when, repo, got)
			}
		}
		if !f.Unread("o/unreachable") || !f.Unread("o/not-listed") {
			t.Errorf("%s: one that no read answered for is unread", when)
		}
	}
	all(true, "before the first read")
	_ = f.Refresh(t.Context())
	all(false, "after it")
	clock = clock.Add(time.Hour)
	all(true, "once it is stale")
}

// D6a + A2: an invalid fence file keeps the last valid owner indefinitely while reads succeed;
// removing the file or naming another factory disowns at once.
func TestLastValidOwnerStandsOnInvalidFence(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fs := &files{by: map[string]file{
		"Smana/mine": {"factory: aws-0\n", true, nil},
	}}
	var (
		validCalls    int
		invalidCalls  int
		lastFallback  bool
		disownedCalls int
		onFileCalls   int
	)
	f := &Fence{
		Name:         "aws-0",
		Read:         fs.read,
		Repositories: listed("Smana/mine"),
		Stale:        15 * time.Minute,
		Now:          func() time.Time { return now },
		OnValid:      func(_ context.Context, _ string, _ []byte) { validCalls++ },
		OnInvalid: func(_ context.Context, _ string, _ []byte, _ error, fallback bool) {
			invalidCalls++
			lastFallback = fallback
		},
		OnDisowned: func(_ context.Context, _ string) { disownedCalls++ },
		OnFile:     func(_ context.Context, _ string, _ []byte) { onFileCalls++ },
	}
	if err := f.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh valid: %v", err)
	}
	if !f.Owned("Smana/mine") || validCalls != 1 || onFileCalls != 1 {
		t.Fatalf("after valid: owned=%v valid=%d onFile=%d", f.Owned("Smana/mine"), validCalls, onFileCalls)
	}

	// Corrupt the fence file: ownership stands via fallback, and OnFile still runs so mergepolicy pauses live merges.
	fs.set("Smana/mine", file{"factory: [\n", true, nil})
	now = now.Add(30 * time.Minute) // past Stale from the valid read, but read itself succeeds (A2)
	if err := f.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh invalid: %v", err)
	}
	if !f.Owned("Smana/mine") {
		t.Fatal("invalid fence must keep last valid owner")
	}
	if invalidCalls != 1 || !lastFallback || onFileCalls != 2 {
		t.Fatalf("after invalid: invalidCalls=%d fallback=%v onFile=%d", invalidCalls, lastFallback, onFileCalls)
	}

	// Naming another factory disowns at once.
	fs.set("Smana/mine", file{"factory: gcp-0\n", true, nil})
	now = now.Add(5 * time.Minute)
	_ = f.Refresh(t.Context())
	if f.Owned("Smana/mine") || disownedCalls != 1 {
		t.Fatalf("after other factory: owned=%v disowned=%d", f.Owned("Smana/mine"), disownedCalls)
	}

	// Re-own, then delete the file: removing the file disowns at once.
	fs.set("Smana/mine", file{"factory: aws-0\n", true, nil})
	now = now.Add(5 * time.Minute)
	_ = f.Refresh(t.Context())
	if !f.Owned("Smana/mine") {
		t.Fatal("expected re-owned")
	}
	fs.set("Smana/mine", file{"", false, nil})
	now = now.Add(5 * time.Minute)
	_ = f.Refresh(t.Context())
	if f.Owned("Smana/mine") || disownedCalls != 2 {
		t.Fatalf("after absent: owned=%v disowned=%d", f.Owned("Smana/mine"), disownedCalls)
	}
}

// D6a: SeedLastValid restores ownership from Repository.status.config.lastValid[] after a restart.
func TestSeedLastValidRestoresAfterRestart(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fs := &files{by: map[string]file{
		"Smana/mine": {"factory: [\n", true, nil},
	}}
	var fallbackSeen bool
	f := &Fence{
		Name:         "aws-0",
		Read:         fs.read,
		Repositories: listed("Smana/mine"),
		Stale:        15 * time.Minute,
		Now:          func() time.Time { return now },
		OnInvalid: func(_ context.Context, _ string, _ []byte, _ error, fallback bool) {
			fallbackSeen = fallback
		},
	}
	f.SeedLastValid("Smana/mine")
	if f.Owned("Smana/mine") {
		t.Fatal("should not be owned before the first refresh")
	}
	if err := f.Refresh(t.Context()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !f.Owned("Smana/mine") || !fallbackSeen {
		t.Fatalf("after restart with invalid fence: owned=%v fallback=%v, want true/true", f.Owned("Smana/mine"), fallbackSeen)
	}
}
