// SPDX-License-Identifier: Apache-2.0

package codify

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/rooms"
)

const (
	defaultWatchInterval = 10 * time.Minute
	defaultRetryInterval = 10 * time.Second
)

// Broker reads lessons awaiting codify PR completion and reports PR outcomes back to the broker;
// *rooms.Client implements it.
type Broker interface {
	CodifyingLessons(ctx context.Context) ([]rooms.Lesson, error)
	FinishCodify(ctx context.Context, repository string, number int, merged bool) (rooms.Lesson, error)
}

// Watcher polls active lessons with open codify pull requests and updates the broker when those
// pull requests merge or close unmerged.
type Watcher struct {
	Broker     Broker
	Git        func(repository string) (promote.Git, bool)
	Every      time.Duration
	RetryEvery time.Duration
	Ticker     func(d time.Duration) (<-chan time.Time, func())
	After      func(d time.Duration) <-chan time.Time
	Log        *slog.Logger
}

// Run checks codifying lessons once at startup and then on every interval (10 minutes by default)
// until ctx is cancelled. When a poll encounters transient errors or unwired repositories, it
// schedules a short retry (10 seconds by default, capped at the poll interval).
func (w *Watcher) Run(ctx context.Context) error {
	every := w.Every
	if every <= 0 {
		every = defaultWatchInterval
	}
	retryEvery := w.RetryEvery
	if retryEvery <= 0 {
		retryEvery = defaultRetryInterval
	}
	retryEvery = min(every, retryEvery)

	tick, stop := w.tick(every)
	defer stop()

	var retryCh <-chan time.Time
	var retryTimer *time.Timer
	stopRetry := func() {
		if retryTimer != nil {
			retryTimer.Stop()
			retryTimer = nil
		}
		retryCh = nil
	}
	defer stopRetry()

	armRetry := func(retry bool) {
		stopRetry()
		if !retry {
			return
		}
		if w.After != nil {
			retryCh = w.After(retryEvery)
			return
		}
		retryTimer = time.NewTimer(retryEvery)
		retryCh = retryTimer.C
	}

	armRetry(w.poll(ctx))
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick:
			armRetry(w.poll(ctx))
		case <-retryCh:
			armRetry(w.poll(ctx))
		}
	}
}

func (w *Watcher) tick(d time.Duration) (<-chan time.Time, func()) {
	if w.Ticker != nil {
		return w.Ticker(d)
	}
	t := time.NewTicker(d)
	return t.C, t.Stop
}

func (w *Watcher) poll(ctx context.Context) bool {
	if w.Broker == nil || w.Git == nil {
		return false
	}
	ls, err := w.Broker.CodifyingLessons(ctx)
	if err != nil {
		if errors.Is(err, rooms.ErrLearningDisabled) {
			return false
		}
		if w.Log != nil {
			w.Log.WarnContext(ctx, "codify watcher: list codifying lessons failed", "err", err)
		}
		return true
	}
	retrySoon := false
	for _, l := range ls {
		if ctx.Err() != nil {
			return false
		}
		if l.CodifyPR == nil || *l.CodifyPR < 1 {
			continue
		}
		git, ok := w.Git(l.Repository)
		if !ok || git == nil {
			if w.Log != nil {
				w.Log.DebugContext(ctx, "codify watcher: repository connection not wired yet", "repository", l.Repository, "lesson", l.ID)
			}
			retrySoon = true
			continue
		}
		pr, err := git.PullRequest(ctx, *l.CodifyPR)
		if err != nil {
			if w.Log != nil {
				w.Log.WarnContext(ctx, "codify watcher: read pull request failed", "repository", l.Repository, "lesson", l.ID, "pr", *l.CodifyPR, "err", err)
			}
			retrySoon = true
			continue
		}
		var merged bool
		switch strings.ToUpper(pr.State) {
		case "MERGED":
			merged = true
		case "CLOSED":
			merged = false
		default:
			continue
		}
		if _, err := w.Broker.FinishCodify(ctx, l.Repository, l.Number, merged); err != nil {
			if w.Log != nil {
				w.Log.WarnContext(ctx, "codify watcher: finish codify failed", "repository", l.Repository, "lesson", l.ID, "pr", *l.CodifyPR, "merged", merged, "err", err)
			}
			retrySoon = true
		}
	}
	return retrySoon
}
