// SPDX-License-Identifier: Apache-2.0

package codify

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/rooms"
)

type fakeWatcherBroker struct {
	mu          sync.Mutex
	lessons     []rooms.Lesson
	listErr     error
	listCalls   int
	listCh      chan struct{}
	finishCalls []struct {
		repo   string
		number int
		merged bool
	}
	finishErr error
}

func (f *fakeWatcherBroker) CodifyingLessons(context.Context) ([]rooms.Lesson, error) {
	f.mu.Lock()
	f.listCalls++
	out := append([]rooms.Lesson(nil), f.lessons...)
	err := f.listErr
	ch := f.listCh
	f.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return out, err
}

func (f *fakeWatcherBroker) FinishCodify(_ context.Context, repository string, number int, merged bool) (rooms.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishCalls = append(f.finishCalls, struct {
		repo   string
		number int
		merged bool
	}{repo: repository, number: number, merged: merged})
	if f.finishErr != nil {
		return rooms.Lesson{}, f.finishErr
	}
	return rooms.Lesson{Repository: repository, Number: number}, nil
}

func TestWatcherPollOutcomes(t *testing.T) {
	prMerged := 91
	prClosed := 92
	prOpen := 93
	prMissingRepo := 94

	broker := &fakeWatcherBroker{
		lessons: []rooms.Lesson{
			{Repository: "smana/maku", ID: "L-12", Number: 12, State: "active", CodifyPR: &prMerged},
			{Repository: "smana/maku", ID: "L-13", Number: 13, State: "active", CodifyPR: &prClosed},
			{Repository: "smana/maku", ID: "L-14", Number: 14, State: "active", CodifyPR: &prOpen},
			{Repository: "smana/other", ID: "L-15", Number: 15, State: "active", CodifyPR: &prMissingRepo},
		},
	}

	prs := map[int]forge.PR{
		91: {Number: 91, State: "MERGED"},
		92: {Number: 92, State: "CLOSED"},
		93: {Number: 93, State: "OPEN"},
	}
	git := &prMapGit{prs: prs}

	w := &Watcher{
		Broker: broker,
		Git: func(repo string) (promote.Git, bool) {
			if repo == "smana/maku" {
				return git, true
			}
			return nil, false
		},
	}
	if retrySoon := w.poll(t.Context()); !retrySoon {
		t.Fatal("poll with unwired repo returned retrySoon=false, want true")
	}

	if len(broker.finishCalls) != 2 {
		t.Fatalf("finishCalls = %+v, want 2 calls", broker.finishCalls)
	}
	if broker.finishCalls[0].number != 12 || !broker.finishCalls[0].merged {
		t.Fatalf("first call = %+v, want #12 merged=true", broker.finishCalls[0])
	}
	if broker.finishCalls[1].number != 13 || broker.finishCalls[1].merged {
		t.Fatalf("second call = %+v, want #13 merged=false", broker.finishCalls[1])
	}
}

func TestWatcherRunsAtStartupTicksAndStopsOnCancel(t *testing.T) {
	broker := &fakeWatcherBroker{
		listErr: rooms.ErrLearningDisabled,
		listCh:  make(chan struct{}, 8),
	}
	tickCh := make(chan time.Time, 1)
	var gotEvery time.Duration
	var stopped bool
	var mu sync.Mutex

	w := &Watcher{
		Broker: broker,
		Git:    func(string) (promote.Git, bool) { return nil, false },
		Ticker: func(d time.Duration) (<-chan time.Time, func()) {
			mu.Lock()
			gotEvery = d
			mu.Unlock()
			return tickCh, func() {
				mu.Lock()
				stopped = true
				mu.Unlock()
			}
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	// Startup poll runs immediately.
	select {
	case <-broker.listCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for startup poll")
	}

	// Send one tick and verify second poll runs.
	tickCh <- time.Now()
	select {
	case <-broker.listCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tick poll")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned err = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Run to stop on cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	if gotEvery != 10*time.Minute {
		t.Fatalf("ticker interval = %v, want 10m", gotEvery)
	}
	if !stopped {
		t.Fatal("ticker stop was not called")
	}
}

type prMapGit struct {
	fakeGit
	prs map[int]forge.PR
}

func (g *prMapGit) PullRequest(_ context.Context, number int) (forge.PR, error) {
	return g.prs[number], nil
}

func TestWatcherRetriesSoonWhenRepoNotWiredYet(t *testing.T) {
	prMerged := 91
	broker := &fakeWatcherBroker{
		lessons: []rooms.Lesson{
			{Repository: "owner/repo", ID: "L-1", Number: 1, State: "active", CodifyPR: &prMerged},
		},
		listCh: make(chan struct{}, 8),
	}
	git := &prMapGit{prs: map[int]forge.PR{
		91: {Number: 91, State: "MERGED"},
	}}

	var wired atomicBool
	finished := make(chan struct{})
	w := &Watcher{
		Broker: &notifyingFinishBroker{
			fakeWatcherBroker: broker,
			onFinish: func() {
				broker.mu.Lock()
				broker.lessons = nil
				broker.mu.Unlock()
				close(finished)
			},
		},
		Git: func(repo string) (promote.Git, bool) {
			if repo == "owner/repo" && wired.Load() {
				return git, true
			}
			return nil, false
		},
		Every:      10 * time.Minute,
		RetryEvery: 15 * time.Millisecond,
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	// Startup poll runs while repo is not wired yet.
	select {
	case <-broker.listCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for startup poll")
	}

	// Simulate retrier finishing repository wiring shortly after startup.
	wired.Store(true)

	// Watcher must retry within RetryEvery (not wait 10m) and call FinishCodify.
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watcher retry after repo wired")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run returned err = %v, want nil", err)
	}
	broker.mu.Lock()
	defer broker.mu.Unlock()
	if len(broker.finishCalls) != 1 || !broker.finishCalls[0].merged || broker.finishCalls[0].number != 1 {
		t.Fatalf("finishCalls = %+v, want 1 merged call for #1", broker.finishCalls)
	}
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (b *atomicBool) Load() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.v
}

func (b *atomicBool) Store(v bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.v = v
}

type notifyingFinishBroker struct {
	*fakeWatcherBroker
	onFinish func()
}

func (b *notifyingFinishBroker) FinishCodify(ctx context.Context, repository string, number int, merged bool) (rooms.Lesson, error) {
	l, err := b.fakeWatcherBroker.FinishCodify(ctx, repository, number, merged)
	if err == nil && b.onFinish != nil {
		b.onFinish()
	}
	return l, err
}
