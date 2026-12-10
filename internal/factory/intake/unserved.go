// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// UnservedForge is the minimal forge contract intake.Unserved needs for one repository: listing
// open issues carrying a label and posting a PostOnce comment. *forge.GitHub satisfies it.
type UnservedForge interface {
	Labeled(ctx context.Context, label string) ([]forge.Item, error)
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	Comment(ctx context.Context, number int, body string) error
}

// InstallationLister lists repositories accessible to the factory App, stopping past limit.
// *forge.AppClient satisfies it.
type InstallationLister interface {
	InstallationRepositories(ctx context.Context, limit int) ([]string, error)
}

// UnservedMetrics counts intake.Unserved outcomes: replied, fence_missing, capped, error.
// *fmetrics.Set satisfies it.
type UnservedMetrics interface {
	UnservedReply(ctx context.Context, outcome string)
}

// Unserved is the leader-only runnable that answers factory/ready on repositories the factory App
// is installed on but does not serve, and on served repositories whose .github/agent-factory.yaml
// fence is absent (#784, D11). It posts one PostOnce comment per issue, creates no Task, removes
// no label, and turns itself off with one warning when the App sees more than
// unserved.maxRepositories repositories.
type Unserved struct {
	App          InstallationLister
	Open         func(ctx context.Context, repository string) (UnservedForge, error)
	FenceMissing func(repository string) bool
	Cfg          config.Source
	Metrics      UnservedMetrics
	Ticker       func(time.Duration) (<-chan time.Time, func())
	Log          *slog.Logger

	mu     sync.Mutex
	capped bool
}

// NeedLeaderElection makes Unserved leader-only so one replica answers each unserved issue.
func (*Unserved) NeedLeaderElection() bool { return true }

func (u *Unserved) log() *slog.Logger {
	if u.Log != nil {
		return u.Log
	}
	return slog.New(slog.DiscardHandler)
}

func (u *Unserved) record(ctx context.Context, outcome string) {
	if u.Metrics != nil {
		u.Metrics.UnservedReply(ctx, outcome)
	}
}

func (u *Unserved) isCapped() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.capped
}

// Start runs Poll immediately and then every poll.unserved until ctx is cancelled or the
// repository cap disables the poller. A zero poll.unserved disables it immediately.
func (u *Unserved) Start(ctx context.Context) error {
	every := u.Cfg.Current().Poll.UnservedInterval()
	if every <= 0 {
		return nil
	}
	tick := u.Ticker
	if tick == nil {
		tick = func(d time.Duration) (<-chan time.Time, func()) { t := time.NewTicker(d); return t.C, t.Stop }
	}
	c, stop := tick(every)
	defer stop()
	for {
		if err := u.Poll(ctx); err != nil {
			u.log().Warn("unserved poll failed", "err", err)
		}
		if u.isCapped() {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c:
		}
	}
}

// Poll runs one pass over unserved installation repositories and served repositories whose fence
// file is absent. Once the installation repository cap is exceeded, Poll turns itself off and
// subsequent calls are no-ops.
func (u *Unserved) Poll(ctx context.Context) error {
	if u.isCapped() {
		return nil
	}
	cfg := u.Cfg.Current()
	label := cfg.Unserved.Label
	if label == "" {
		label = "factory/ready"
	}
	maxRepos := cfg.Unserved.MaxRepositories
	if maxRepos <= 0 {
		maxRepos = 50
	}
	served := make(map[string]config.Repository, len(cfg.Repos()))
	for _, r := range cfg.Repos() {
		served[strings.ToLower(r.Name)] = r
	}

	var errs []error
	if u.App != nil {
		installed, err := u.App.InstallationRepositories(ctx, maxRepos)
		switch {
		case err != nil:
			u.record(ctx, "error")
			errs = append(errs, fmt.Errorf("unserved: list installation repositories: %w", err))
		case len(installed) > maxRepos:
			u.mu.Lock()
			u.capped = true
			u.mu.Unlock()
			u.log().Warn("unserved poller turned off: factory App sees more repositories than unserved.maxRepositories (org-wide install?)",
				"maxRepositories", maxRepos)
			u.record(ctx, "capped")
			return nil
		default:
			for _, repo := range installed {
				if _, ok := served[strings.ToLower(repo)]; ok {
					continue
				}
				if err := u.answerRepo(ctx, cfg, repo, label, "replied"); err != nil {
					errs = append(errs, fmt.Errorf("unserved %s: %w", repo, err))
				}
			}
		}
	}

	if u.FenceMissing != nil {
		for _, r := range cfg.Repos() {
			if !u.FenceMissing(r.Name) {
				continue
			}
			l := r.TriggerLabel
			if l == "" {
				l = label
			}
			if err := u.answerRepo(ctx, cfg, r.Name, l, "fence_missing"); err != nil {
				errs = append(errs, fmt.Errorf("unserved %s (fence missing): %w", r.Name, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (u *Unserved) answerRepo(ctx context.Context, cfg *config.Config, repo, label, outcome string) error {
	if u.Open == nil {
		return errors.New("no forge opener configured")
	}
	gh, err := u.Open(ctx, repo)
	if err != nil {
		u.record(ctx, "error")
		return err
	}
	items, err := gh.Labeled(ctx, label)
	if err != nil {
		u.record(ctx, "error")
		return err
	}
	body := fmt.Sprintf("This repository (`%s`) is not served by factory `%s`; ask the platform team to run `maku repo add %s`.",
		repo, cfg.Factory, repo)
	var errs []error
	for _, it := range items {
		if it.PullRequest {
			continue
		}
		spy := &unservedPostSpy{UnservedForge: gh}
		n := narrate.Narrator{Forge: spy, Login: cfg.FactoryLogin}
		scope := fmt.Sprintf("unserved-%d", it.Number)
		ev := narrate.Event{Key: "unserved", Class: narrate.ClassNeedsYou, Body: body}
		if err := n.PostOnce(ctx, it.Number, scope, ev); err != nil {
			u.record(ctx, "error")
			errs = append(errs, fmt.Errorf("#%d: %w", it.Number, err))
			continue
		}
		if spy.posted {
			u.record(ctx, outcome)
		}
	}
	return errors.Join(errs...)
}

type unservedPostSpy struct {
	UnservedForge
	posted bool
}

func (s *unservedPostSpy) Comment(ctx context.Context, number int, body string) error {
	if err := s.UnservedForge.Comment(ctx, number, body); err != nil {
		return err
	}
	s.posted = true
	return nil
}
