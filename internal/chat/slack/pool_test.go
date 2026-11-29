// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// gatedSlack holds every Thread call until release closes, signalling each arrival on entered: it
// pins a worker on a mention before the mention's own thread read answers.
type gatedSlack struct {
	*fakeSlack
	entered chan struct{}
	release chan struct{}
}

func (g *gatedSlack) Thread(ctx context.Context, channel, ts string) ([]Message, error) {
	g.entered <- struct{}{}
	<-g.release
	return g.fakeSlack.Thread(ctx, channel, ts)
}

// gatedBroker holds every Handoff until release closes.
type gatedBroker struct {
	*stubBroker
	entered chan struct{}
	release chan struct{}
}

func (g *gatedBroker) Handoff(ctx context.Context, in HandoffRequest) (HandoffResult, error) {
	g.entered <- struct{}{}
	<-g.release
	return g.stubBroker.Handoff(ctx, in)
}

// mentionAt is a mention in its own thread at ts: each one takes its own thread's edit lock, so a
// worker held on one never holds another back (v5 R-B3b retired the ✅ these tests used to hold).
func mentionAt(ts string) string {
	return `{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"` + ts + `","text":"<@U0BOT> ` + mentionWords + `"}`
}

// F-10: 8 workers each hold an event and 64 wait; the next event answers 503, so Slack retries
// it, and its id is forgotten, so the retry is handled rather than read as a duplicate.
func TestAFullEventQueueAnswers503(t *testing.T) {
	rig, _ := withProposals(t)
	// The held mentions are the point, not their plans: a broker that does not plan answers each one
	// with its line, so the 72 released together share no stub plan.
	rig.broker.handoffErr = ErrUnknownTool
	gate := &gatedSlack{fakeSlack: rig.slack, entered: make(chan struct{}, eventWorkers+eventQueue+1), release: make(chan struct{})}
	rig.app.Slack, rig.app.Async = gate, nil
	n := 0
	react := func(id string) int {
		n++
		return rig.postEvents(rig.eventBody(id, mentionAt(fmt.Sprintf("1729.%04d", 5000+n))), true).Code
	}

	for i := range eventWorkers {
		if st := react(fmt.Sprintf("Ev-busy-%d", i)); st != http.StatusOK {
			t.Fatalf("event %d for a worker: %d", i, st)
		}
	}
	for range eventWorkers { // every worker now holds one event
		<-gate.entered
	}
	for i := range eventQueue {
		if st := react(fmt.Sprintf("Ev-queued-%d", i)); st != http.StatusOK {
			t.Fatalf("queued event %d: %d", i, st)
		}
	}
	if st := react("Ev-over"); st != http.StatusServiceUnavailable {
		t.Fatalf("the event past the queue: %d, want 503", st)
	}
	if n := rig.metrics.count("events", "busy"); n != 1 {
		t.Fatalf("busy counted %d times", n)
	}
	if !rig.app.events.add("Ev-over") {
		t.Fatal("the refused event's id is still marked seen: Slack's retry would be dropped as a duplicate")
	}
	close(gate.release)
	if err := rig.app.Wait(context.Background()); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if st := react("Ev-after-wait"); st != http.StatusServiceUnavailable {
		t.Fatalf("an event after Wait: %d, want 503", st)
	}
}

// F-10: an event in flight when shutdown starts finishes, its thread map Put and its reply
// included, before Wait returns; its request's context being cancelled changes nothing.
func TestWaitFinishesTheEventInFlight(t *testing.T) {
	rig, _ := withProposals(t)
	gate := &gatedBroker{stubBroker: rig.broker, entered: make(chan struct{}, 1), release: make(chan struct{})}
	rig.app.Broker, rig.app.Async = gate, nil

	ctx, cancel := context.WithCancel(context.Background())
	body := rig.eventBody("Ev-inflight", mentionAt(proposalThreadTS))
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/slack/events", strings.NewReader(body))
	ts := strconv.FormatInt(rig.now.Unix(), 10)
	req.Header.Set("X-Slack-Request-Timestamp", ts)
	req.Header.Set("X-Slack-Signature", slackSign(rigSecret, ts, body))
	w := httptest.NewRecorder()
	rig.app.Events().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("events: %d", w.Code)
	}
	<-gate.entered // Handoff has the event
	cancel()       // SIGTERM: the request's context goes

	waited := make(chan struct{})
	go func() { _ = rig.app.Wait(context.Background()); close(waited) }()
	select {
	case <-waited:
		t.Fatal("Wait returned with an event in flight")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate.release)
	<-waited
	posts := rig.posts()
	if len(posts) != 1 || posts[0].thread != proposalThreadTS {
		t.Fatalf("the proposal was not posted before Wait returned: %+v", posts)
	}
	if _, ok := posts[0].meta.proposalPayload(); !ok {
		t.Fatalf("the post is not the proposal: %+v", posts[0])
	}
}

// F-10: Wait is bounded by its context; past it, it names how many events are left.
func TestWaitReturnsAtItsDeadlineAndCountsTheUnfinished(t *testing.T) {
	rig, _ := withProposals(t)
	var logs syncBuffer
	rig.app.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	gate := &gatedSlack{fakeSlack: rig.slack, entered: make(chan struct{}, 2), release: make(chan struct{})}
	rig.app.Slack, rig.app.Async = gate, nil
	if st := rig.postEvents(rig.eventBody("Ev-stuck", mentionAt(proposalThreadTS)), true).Code; st != http.StatusOK {
		t.Fatalf("events: %d", st)
	}
	<-gate.entered
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := rig.app.Wait(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait: %v, want DeadlineExceeded", err)
	}
	if got := logs.String(); !strings.Contains(got, "events=1") {
		t.Fatalf("the unfinished count was not logged: %q", got)
	}
	close(gate.release)
	if err := rig.app.Wait(context.Background()); err != nil {
		t.Fatalf("Wait after release: %v", err)
	}
}

// syncBuffer is a log sink a worker and the test can both write.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
