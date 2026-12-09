// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

type fakeInstallations struct {
	mu    sync.Mutex
	repos []string
	err   error
	calls int
}

func (f *fakeInstallations) InstallationRepositories(_ context.Context, limit int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if limit > 0 && len(f.repos) > limit {
		return slices.Clone(f.repos[:limit+1]), nil
	}
	return slices.Clone(f.repos), nil
}

type fakeUnservedMetrics struct {
	mu       sync.Mutex
	outcomes []string
}

func (m *fakeUnservedMetrics) UnservedReply(_ context.Context, outcome string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outcomes = append(m.outcomes, outcome)
}

func unservedCfg(maxRepos int) *config.Config {
	d := config.Duration{Duration: 10 * time.Minute}
	return &config.Config{
		Factory:      "aws-0",
		FactoryLogin: "maku-factory[bot]",
		Poll:         config.Poll{Unserved: &d},
		Unserved:     config.Unserved{Label: "factory/ready", MaxRepositories: maxRepos},
		Repositories: []config.Repository{
			{Name: "Smana/served-owned", TriggerLabel: "factory/ready"},
			{Name: "Smana/served-other-factory", TriggerLabel: "factory/ready"},
			{Name: "Smana/served-no-fence", TriggerLabel: "factory/ready"},
		},
	}
}

// #784 (D11): Unserved answers open issues on unserved repos and served repos whose fence is
// missing, posts once per issue (idempotent on replay), skips PRs, and stays silent on served
// repos whose fence is owned or names another factory.
func TestUnservedAnswersOnceAndHandlesFenceMissing(t *testing.T) {
	forges := map[string]*forgetest.Fake{
		"smana/unserved":             forgetest.NewFake(),
		"smana/served-owned":         forgetest.NewFake(),
		"smana/served-other-factory": forgetest.NewFake(),
		"smana/served-no-fence":      forgetest.NewFake(),
	}
	for _, f := range forges {
		f.Author = "maku-factory[bot]"
	}
	// Unserved repo: one open issue + one PR carrying factory/ready.
	forges["smana/unserved"].SetLabeled("factory/ready",
		forge.Item{Number: 12},
		forge.Item{Number: 13, PullRequest: true},
	)
	// Served repos: each has an open issue with factory/ready.
	forges["smana/served-owned"].SetLabeled("factory/ready", forge.Item{Number: 1})
	forges["smana/served-other-factory"].SetLabeled("factory/ready", forge.Item{Number: 2})
	forges["smana/served-no-fence"].SetLabeled("factory/ready", forge.Item{Number: 3})

	app := &fakeInstallations{repos: []string{"Smana/served-owned", "Smana/unserved"}}
	met := &fakeUnservedMetrics{}
	u := &Unserved{
		App: app,
		Open: func(_ context.Context, repo string) (UnservedForge, error) {
			return forges[strings.ToLower(repo)], nil
		},
		FenceMissing: func(repo string) bool {
			return strings.EqualFold(repo, "Smana/served-no-fence")
		},
		Cfg:     unservedCfg(50),
		Metrics: met,
	}

	if err := u.Poll(t.Context()); err != nil {
		t.Fatalf("first Poll: %v", err)
	}
	// Second poll must be completely idempotent: no duplicate comments, no duplicate metrics.
	if err := u.Poll(t.Context()); err != nil {
		t.Fatalf("second Poll: %v", err)
	}

	// Unserved issue #12 gets one comment naming the factory and maku repo add; PR #13 gets none.
	cs := forges["smana/unserved"].Comments(12)
	if len(cs) != 1 {
		t.Fatalf("unserved #12 comments = %d (%q), want 1", len(cs), cs)
	}
	for _, want := range []string{"Smana/unserved", "aws-0", "maku repo add Smana/unserved", "scope=unserved-12"} {
		if !strings.Contains(cs[0], want) {
			t.Errorf("unserved #12 comment %q missing %q", cs[0], want)
		}
	}
	if prComments := forges["smana/unserved"].Comments(13); len(prComments) != 0 {
		t.Fatalf("PR #13 got comments %q, want 0", prComments)
	}

	// Served repo with missing fence gets one comment; owned and other-factory repos stay silent.
	if got := forges["smana/served-no-fence"].Comments(3); len(got) != 1 {
		t.Fatalf("served-no-fence #3 comments = %d, want 1", len(got))
	}
	if got := forges["smana/served-owned"].Comments(1); len(got) != 0 {
		t.Fatalf("served-owned #1 got comments %q, want 0", got)
	}
	if got := forges["smana/served-other-factory"].Comments(2); len(got) != 0 {
		t.Fatalf("served-other-factory #2 got comments %q, want 0", got)
	}

	if !slices.Equal(met.outcomes, []string{"replied", "fence_missing"}) {
		t.Fatalf("outcomes = %v, want [replied fence_missing]", met.outcomes)
	}
}

// #784 (D11): when the factory App sees more than unserved.maxRepositories repositories, Unserved
// turns itself off with one warning and makes zero further listing calls.
func TestUnservedTurnsOffAboveCap(t *testing.T) {
	app := &fakeInstallations{repos: []string{"o/1", "o/2", "o/3"}}
	met := &fakeUnservedMetrics{}
	u := &Unserved{
		App:     app,
		Cfg:     unservedCfg(2),
		Metrics: met,
	}
	if err := u.Poll(t.Context()); err != nil {
		t.Fatalf("first Poll: %v", err)
	}
	if err := u.Poll(t.Context()); err != nil {
		t.Fatalf("second Poll after cap: %v", err)
	}
	if app.calls != 1 {
		t.Fatalf("InstallationRepositories called %d times, want 1", app.calls)
	}
	if !slices.Equal(met.outcomes, []string{"capped"}) {
		t.Fatalf("outcomes = %v, want [capped]", met.outcomes)
	}
}

// #784 (D11): poll.unserved: 0 disables Start immediately without polling.
func TestUnservedZeroPollDisablesStart(t *testing.T) {
	c := unservedCfg(50)
	zero := config.Duration{Duration: 0}
	c.Poll.Unserved = &zero
	app := &fakeInstallations{repos: []string{"o/1"}}
	u := &Unserved{App: app, Cfg: c}
	if err := u.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if app.calls != 0 {
		t.Fatalf("InstallationRepositories called %d times with poll.unserved=0, want 0", app.calls)
	}
}
