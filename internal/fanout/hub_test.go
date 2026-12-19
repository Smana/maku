// SPDX-License-Identifier: Apache-2.0

package fanout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
)

const roomID = "3kq7x2ma"

var discard = slog.New(slog.DiscardHandler)

// memLog is the store's read side. gate, when set, holds every Range until it
// closes; while fails is above zero, each Range fails and counts it down.
type memLog struct {
	mu     sync.Mutex
	evs    []envelope.Event
	ranges atomic.Int32
	gate   chan struct{}
	fails  atomic.Int32
	// started, when set, gets a tick as each read begins (before the gate).
	started chan struct{}
	// reads records the room of each read.
	readMu sync.Mutex
	reads  []string
}

// readsOf counts the reads that targeted room.
func (m *memLog) readsOf(room string) (n int) {
	m.readMu.Lock()
	defer m.readMu.Unlock()
	for _, r := range m.reads {
		if r == room {
			n++
		}
	}
	return n
}

func (m *memLog) add(n int) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	for range n {
		m.evs = append(m.evs, envelope.Event{Seq: int64(len(m.evs) + 1), RoomID: roomID, Payload: []byte(`{"k":1}`), TS: time.Now()})
	}
	return int64(len(m.evs))
}

func (m *memLog) Range(ctx context.Context, room string, after int64, limit int) ([]envelope.Event, error) {
	m.ranges.Add(1)
	m.readMu.Lock()
	m.reads = append(m.reads, room)
	m.readMu.Unlock()
	if m.started != nil {
		select {
		case m.started <- struct{}{}:
		default:
		}
	}
	if n := m.fails.Load(); n > 0 && m.fails.CompareAndSwap(n, n-1) {
		return nil, errors.New("connection reset by peer")
	}
	if m.gate != nil {
		select {
		case <-m.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []envelope.Event
	for _, e := range m.evs {
		if e.Seq > after && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *memLog) Room(_ context.Context, id string) (store.RoomState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return store.RoomState{ID: id, LastSeq: int64(len(m.evs))}, nil
}

// bus stands in for PostgreSQL's NOTIFY: every live Listen session, on every
// replica, hears every publish.
type bus struct {
	mu       sync.Mutex
	sessions map[*session]struct{}
	opened   chan struct{} // one tick per Listen that reached ready
}

type session struct {
	notify func(string, int64)
	kill   chan error
}

func newBus() *bus { return &bus{sessions: map[*session]struct{}{}, opened: make(chan struct{}, 16)} }

func (b *bus) Listen(ctx context.Context, ready func(), notify func(string, int64)) error {
	s := &session{notify: notify, kill: make(chan error, 1)}
	b.mu.Lock()
	b.sessions[s] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.sessions, s)
		b.mu.Unlock()
	}()
	ready()
	b.opened <- struct{}{}
	select {
	case <-ctx.Done():
		return nil
	case err := <-s.kill:
		return err
	}
}

func (b *bus) publish(room string, seq int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.sessions {
		s.notify(room, seq)
	}
}

// killAll drops every session, as pg_terminate_backend does.
func (b *bus) killAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.sessions {
		s.kill <- errors.New("terminating connection due to administrator command")
	}
}

// run starts h until the test ends; every loop test is bounded at 5 s.
func run(t *testing.T, h *Hub) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("run: %v", err)
		}
	})
	return ctx
}

func waitOpened(t *testing.T, b *bus) {
	t.Helper()
	select {
	case <-b.opened:
	case <-time.After(5 * time.Second):
		t.Fatal("the hub never listened")
	}
}

// drain reads n events, acknowledging each, and fails on a gap or a duplicate.
func drain(t *testing.T, s *Sub, from int64, n int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for want := from; want < from+int64(n); want++ {
		select {
		case e := <-s.C:
			s.Sent(e)
			if e.Seq != want {
				t.Fatalf("got seq %d, want %d: a gap or a duplicate", e.Seq, want)
			}
		case <-deadline:
			t.Fatalf("stuck before seq %d", want)
		}
	}
}

func expectQuiet(t *testing.T, s *Sub) {
	t.Helper()
	select {
	case e := <-s.C:
		t.Fatalf("delivered seq %d, want nothing yet", e.Seq)
	case <-time.After(200 * time.Millisecond):
	}
}

// Any replica appends; every replica's viewers hear it, and a new subscriber
// gets only what is new.
func TestNotifyReachesEveryReplica(t *testing.T) {
	log, b := &memLog{}, newBus()
	log.add(3)
	a, c := New(log, b, discard), New(log, b, discard)
	ctxA, ctxC := run(t, a), run(t, c)
	waitOpened(t, b)
	waitOpened(t, b)
	subA, err := a.Subscribe(ctxA, roomID)
	if err != nil {
		t.Fatal(err)
	}
	subC, err := c.Subscribe(ctxC, roomID)
	if err != nil {
		t.Fatal(err)
	}
	b.publish(roomID, log.add(2))
	drain(t, subA, 4, 2)
	drain(t, subC, 4, 2)
}

// Ruling AT: notifications coalesce per room. 100 appends while a read is in
// flight cost at most a few reads, and the subscriber still sees every seq once.
func TestNotificationsCoalesce(t *testing.T) {
	log, b := &memLog{gate: make(chan struct{})}, newBus()
	h := New(log, b, discard)
	ctx := run(t, h)
	waitOpened(t, b)
	sub, err := h.Subscribe(ctx, roomID) // its catch-up read is the first held Range
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		b.publish(roomID, log.add(1))
	}
	close(log.gate)
	drain(t, sub, 1, 100)
	if n := log.ranges.Load(); n > 4 {
		t.Fatalf("%d reads for 100 appends, want a few", n)
	}
}

// With no listener at all, the hub polls every subscribed room.
func TestPollsWithoutAListener(t *testing.T) {
	log := &memLog{}
	h := New(log, nil, discard)
	h.PollEvery = 20 * time.Millisecond
	ctx := run(t, h)
	sub, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	log.add(3) // appended elsewhere, never notified
	drain(t, sub, 1, 3)
}

// While the listener is down the hub polls; the reconnect catches every
// subscribed room up from its last delivered seq, with no gap and no duplicate.
func TestListenerLoss(t *testing.T) {
	t.Run("polling takes over", func(t *testing.T) {
		log, b := &memLog{}, newBus()
		h := New(log, b, discard)
		h.PollEvery = 20 * time.Millisecond
		h.After = func(d time.Duration) <-chan time.Time {
			if d == h.PollEvery {
				return time.After(d)
			}
			return nil // the reconnect never comes
		}
		ctx := run(t, h)
		waitOpened(t, b)
		sub, err := h.Subscribe(ctx, roomID)
		if err != nil {
			t.Fatal(err)
		}
		b.publish(roomID, log.add(2))
		drain(t, sub, 1, 2)
		b.killAll()
		waitUnhealthy(t, h)
		log.add(3)
		drain(t, sub, 3, 3)
	})
	t.Run("the reconnect catches up", func(t *testing.T) {
		log, b := &memLog{}, newBus()
		h := New(log, b, discard)
		h.PollEvery = time.Hour // isolate the catch-up from the poll
		backoff := make(chan time.Time)
		h.After = func(d time.Duration) <-chan time.Time {
			if d == h.PollEvery {
				return nil
			}
			return backoff
		}
		ctx := run(t, h)
		waitOpened(t, b)
		sub, err := h.Subscribe(ctx, roomID)
		if err != nil {
			t.Fatal(err)
		}
		b.publish(roomID, log.add(2))
		drain(t, sub, 1, 2)
		b.killAll()
		waitUnhealthy(t, h)
		log.add(3) // notified to nobody
		expectQuiet(t, sub)
		backoff <- time.Now()
		waitOpened(t, b)
		drain(t, sub, 3, 3)
		b.publish(roomID, log.add(1))
		drain(t, sub, 6, 1)
		expectQuiet(t, sub)
	})
}

func waitUnhealthy(t *testing.T, h *Hub) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.Healthy() {
		if time.Now().After(deadline) {
			t.Fatal("still healthy after the listener died")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Reconnects back off 1 s, doubling, capped at 30 s, plus up to a quarter of
// jitter, on the injected clock; a session that reached LISTEN resets it.
func TestReconnectBackoff(t *testing.T) {
	var calls atomic.Int32
	failing := listenFunc(func(_ context.Context, ready func(), _ func(string, int64)) error {
		if calls.Add(1) == 7 {
			ready() // the seventh session reaches LISTEN, then drops
		}
		return errors.New("connection refused")
	})
	h := New(&memLog{}, failing, discard)
	h.PollEvery = time.Hour
	waits := make(chan time.Duration, 16)
	h.After = func(d time.Duration) <-chan time.Time {
		if d == h.PollEvery {
			return nil
		}
		// Never block the hub: past the waits the test reads, it keeps
		// reconnecting, and a blocked send would hang Run past the test's end.
		select {
		case waits <- d:
		default:
		}
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	run(t, h)
	for i, base := range []time.Duration{1, 2, 4, 8, 16, 30, 1} {
		base *= time.Second
		select {
		case d := <-waits:
			if d < base || d >= base+base/4 {
				t.Fatalf("wait %d: %s, want %s plus under a quarter", i, d, base)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("wait %d never came", i)
		}
	}
}

type listenFunc func(ctx context.Context, ready func(), notify func(string, int64)) error

func (f listenFunc) Listen(ctx context.Context, ready func(), notify func(string, int64)) error {
	return f(ctx, ready, notify)
}

// §4: a connection over its pending budget is dropped; it resumes from afterSeq.
func TestSlowConsumerIsDropped(t *testing.T) {
	log, b := &memLog{}, newBus()
	h := New(log, b, discard)
	h.Budget = 20 // two tiny events
	ctx := run(t, h)
	waitOpened(t, b)
	slow, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	fast, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		b.publish(roomID, log.add(1))
		drain(t, fast, log.add(0), 1) // the other viewer keeps up, unaffected
	}
	select {
	case <-slow.Dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("not dropped")
	}
}

// A viewer that stops reading fills its channel long before a big budget: it is
// dropped there, and the worker never waits on it. Every other viewer of the
// room keeps every seq (review I1).
func TestAStalledViewerIsDroppedAtItsChannelCap(t *testing.T) {
	log, b := &memLog{}, newBus()
	h := New(log, b, discard)
	h.Budget = 1 << 30
	ctx := run(t, h)
	waitOpened(t, b)
	stalled, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	live, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	// Runs before run's cleanup: were the offer to block, the worker would hang on
	// stalled for good and the test would die on go test's timeout, not its own.
	t.Cleanup(func() {
		for {
			select {
			case <-stalled.C:
			case <-time.After(200 * time.Millisecond):
				return
			}
		}
	})
	const batch = 1000
	for i := range 5 { // 5000 events: past the 1024-slot channel
		b.publish(roomID, log.add(batch))
		drain(t, live, int64(i*batch+1), batch)
	}
	select {
	case <-stalled.Dropped:
	case <-time.After(5 * time.Second):
		t.Fatal("the stalled viewer was never dropped")
	}
}

// A read that started before its room was forgotten and subscribed again must
// not offer the new viewer what it already holds from the log (review M7, F6).
func TestAReadForAForgottenRoomIsDiscarded(t *testing.T) {
	log, b := &memLog{gate: make(chan struct{}), started: make(chan struct{}, 1)}, newBus()
	h := New(log, b, discard)
	ctx := run(t, h)
	waitOpened(t, b)
	first, err := h.Subscribe(ctx, roomID) // its read (after 0) is held on the gate
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-log.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the first read never started")
	}
	log.add(5)
	h.Unsubscribe(first)
	second, err := h.Subscribe(ctx, roomID) // starts after seq 5
	if err != nil {
		t.Fatal(err)
	}
	close(log.gate) // the stale read now returns 1..5
	expectQuiet(t, second)
	b.publish(roomID, log.add(1))
	drain(t, second, 6, 1)
}

// A failed read is logged and retried by the next poll with the listener still
// up: the notification that prompted it is not repeated.
func TestFailedReadIsRetried(t *testing.T) {
	log, b := &rangedLog{memLog: &memLog{}, ranged: make(chan struct{}, 1)}, newBus()
	var logs syncBuffer
	h := New(log, b, slog.New(slog.NewTextHandler(&logs, nil)))
	h.PollEvery = 20 * time.Millisecond
	ctx := run(t, h)
	waitOpened(t, b)
	sub, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	select { // the subscribe's own read has run
	case <-log.ranged:
	case <-time.After(2 * time.Second):
		t.Fatal("the subscribe never read the log")
	}
	log.fails.Store(1)
	b.publish(roomID, log.add(2))
	drain(t, sub, 1, 2)
	if !h.Healthy() {
		t.Fatal("the retry must not need the listener down")
	}
	if !bytes.Contains(logs.Bytes(), []byte("fan-out read failed")) {
		t.Fatalf("the failed read was not logged: %q", logs.Bytes())
	}
}

// syncBuffer is a log sink the hub's goroutines and the test share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.b.Bytes())
}

// The last viewer leaving forgets the room: its notifications cost nothing.
func TestUnsubscribeForgetsTheRoom(t *testing.T) {
	const probeRoom = "probe123"
	log, b := &memLog{}, newBus()
	h := New(log, b, discard)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	waitOpened(t, b)
	sub, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := h.Subscribe(ctx, probeRoom) // the barrier: it stays subscribed
	if err != nil {
		t.Fatal(err)
	}
	b.publish(roomID, log.add(1))
	b.publish(probeRoom, 1)
	drain(t, sub, 1, 1)
	drain(t, probe, 1, 1)
	// The first pass may still be reading the room under test; a pass that only
	// the probe is dirty for ends the settling.
	b.publish(probeRoom, log.add(1))
	drain(t, probe, 2, 1)
	h.Unsubscribe(sub)
	before := log.readsOf(roomID)
	b.publish(roomID, log.add(1)) // dirties nothing: nobody watches the room
	b.publish(probeRoom, 3)
	drain(t, probe, 3, 1) // the one worker has run a pass that saw the first publish
	cancel()              // and the pass is over once the hub has stopped
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the hub did not stop")
	}
	if n := log.readsOf(roomID) - before; n != 0 {
		t.Fatalf("%d reads for a room nobody watches", n)
	}
}

func TestSubscriberChannelIsSmall(t *testing.T) {
	log, b := &memLog{}, newBus()
	h := New(log, b, discard)
	ctx := run(t, h)
	waitOpened(t, b)
	sub, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if got := cap(sub.C); pageSize > got || got > 1024 {
		t.Fatalf("cap(sub.C) = %d, want a page (%d) at least and 1024 at most", got, pageSize)
	}
}

// The worker offers a page outside the hub's lock (B15): a viewer whose offer is
// held up, its own lock taken here as a slow Sent would, never stalls the
// listener's notify for any other room.
func TestASlowOfferDoesNotStallNotify(t *testing.T) {
	log := &rangedLog{memLog: &memLog{gate: make(chan struct{})}, ranged: make(chan struct{}, 1)}
	h := New(log, nil, discard)
	ctx := run(t, h)
	slow, err := h.Subscribe(ctx, roomID) // its read (after 0) is held on the gate
	if err != nil {
		t.Fatal(err)
	}
	slow.mu.Lock() // the offer of seq 1 waits here
	t.Cleanup(slow.mu.Unlock)
	log.add(1)
	close(log.gate)
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Notify keeps arriving until well after the read returned and the worker
		// went on to the offer: under the old lock scope one of these waits on it
		// for good, so the select below fails instead of the test passing early.
		var since time.Time
		for since.IsZero() || time.Since(since) < 50*time.Millisecond {
			h.notify(roomID, 2)
			h.notify("other", 1)
			select {
			case <-log.ranged:
				since = time.Now()
			default:
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("notify blocked behind a viewer's offer")
	}
}

// rangedLog signals each read of the log once it returned.
type rangedLog struct {
	*memLog
	ranged chan struct{}
}

func (l *rangedLog) Range(ctx context.Context, room string, after int64, limit int) ([]envelope.Event, error) {
	evs, err := l.memLog.Range(ctx, room, after, limit)
	select {
	case l.ranged <- struct{}{}:
	default:
	}
	return evs, err
}

// PERF-M5: a room with many pages of backlog yields after maxPagesPerTurn so another dirty room is
// served in the same round, and still drains every event on subsequent turns via re-enqueue.
func TestFetchYieldsAfterMaxPagesPerTurn(t *testing.T) {
	const busyRoom = "busyroom"
	const quietRoom = "quietroo"
	var mu sync.Mutex
	var order []string
	var hadDeadline bool
	totalBusy := maxPagesPerTurn*pageSize + 10
	initDone := make(chan string, 4)
	var ready atomic.Bool
	log := &multiRoomLog{
		rooms: map[string]int{},
		onRange: func(ctx context.Context, room string, _ int64) {
			if !ready.Load() {
				initDone <- room
				return
			}
			mu.Lock()
			if _, ok := ctx.Deadline(); ok {
				hadDeadline = true
			}
			order = append(order, room)
			mu.Unlock()
		},
	}
	b := newBus()
	h := New(log, b, discard)
	h.Budget = 1 << 30
	ctx := run(t, h)
	waitOpened(t, b)
	subBusy, err := h.Subscribe(ctx, busyRoom)
	if err != nil {
		t.Fatal(err)
	}
	subQuiet, err := h.Subscribe(ctx, quietRoom)
	if err != nil {
		t.Fatal(err)
	}
	// Wait for both initial Subscribe reads (at seq 0) to complete before seeding events.
	seenInit := map[string]bool{}
	for len(seenInit) < 2 {
		select {
		case rm := <-initDone:
			seenInit[rm] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for initial subscribe reads: %v", seenInit)
		}
	}
	log.setCount(busyRoom, totalBusy)
	log.setCount(quietRoom, 1)
	ready.Store(true)
	// Mark both dirty at once before waking work.
	h.mu.Lock()
	h.rooms[busyRoom].dirty = true
	h.rooms[quietRoom].dirty = true
	h.mu.Unlock()
	h.kick()

	// Both rooms must eventually receive all their events.
	drain(t, subQuiet, 1, 1)
	drain(t, subBusy, 1, totalBusy)

	mu.Lock()
	defer mu.Unlock()
	if !hadDeadline {
		t.Fatal("Range called without per-query timeout deadline")
	}
	// Busy room must not run more than maxPagesPerTurn consecutive Range calls before yielding
	// while quietRoom is still waiting (when busyRoom was picked first).
	consec := 0
	seenQuiet := false
	for _, rm := range order {
		if rm == quietRoom {
			seenQuiet = true
			consec = 0
			continue
		}
		consec++
		if !seenQuiet && consec > maxPagesPerTurn {
			t.Fatalf("busy room ran %d consecutive pages before yielding to quiet room: %v", consec, order)
		}
	}
}

type multiRoomLog struct {
	mu      sync.Mutex
	rooms   map[string]int
	onRange func(ctx context.Context, room string, after int64)
}

func (l *multiRoomLog) setCount(room string, n int) {
	l.mu.Lock()
	l.rooms[room] = n
	l.mu.Unlock()
}

func (l *multiRoomLog) Room(_ context.Context, id string) (store.RoomState, error) {
	return store.RoomState{ID: id, LastSeq: 0}, nil
}

func (l *multiRoomLog) Range(ctx context.Context, room string, after int64, limit int) ([]envelope.Event, error) {
	if l.onRange != nil {
		l.onRange(ctx, room, after)
	}
	l.mu.Lock()
	total := l.rooms[room]
	l.mu.Unlock()
	var out []envelope.Event
	for seq := after + 1; seq <= int64(total) && len(out) < limit; seq++ {
		out = append(out, envelope.Event{RoomID: room, Seq: seq, Payload: []byte(`{}`)})
	}
	return out, nil
}

func waitPresence(t *testing.T, sub *Sub) []Viewer {
	t.Helper()
	select {
	case got := <-sub.Presence:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for presence update")
		return nil
	}
}

func assertNoPresence(t *testing.T, sub *Sub) {
	t.Helper()
	select {
	case got := <-sub.Presence:
		t.Fatalf("unexpected presence update: %+v", got)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestPresenceJoinDedupeLeaveAndForget(t *testing.T) {
	log := &memLog{}
	h := New(log, nil, discard)
	ctx := t.Context()

	// Zero-viewer Subscribe does not appear in presence.
	bridgeSub, err := h.Subscribe(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Presence(roomID); len(got) != 0 {
		t.Fatalf("bridge-only presence = %+v, want empty", got)
	}

	alice := Viewer{Principal: "human:a", Login: "alice"}
	bob := Viewer{Principal: "human:b", Login: "bob"}

	sA1, err := h.SubscribeWithViewer(ctx, roomID, alice)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Presence(roomID); !slices.Equal(got, []Viewer{alice}) {
		t.Fatalf("after alice join: %+v, want [%+v]", got, alice)
	}

	// Second tab for Alice deduplicates and sends no redundant update to Tab 1.
	sA2, err := h.SubscribeWithViewer(ctx, roomID, alice)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Presence(roomID); !slices.Equal(got, []Viewer{alice}) {
		t.Fatalf("after alice 2nd tab: %+v, want [%+v]", got, alice)
	}
	assertNoPresence(t, sA1)

	// Bob joins: both Alice tabs receive sorted [alice, bob].
	sB, err := h.SubscribeWithViewer(ctx, roomID, bob)
	if err != nil {
		t.Fatal(err)
	}
	wantBoth := []Viewer{alice, bob}
	if got := h.Presence(roomID); !slices.Equal(got, wantBoth) {
		t.Fatalf("after bob join: %+v, want %+v", got, wantBoth)
	}
	if got := waitPresence(t, sA1); !slices.Equal(got, wantBoth) {
		t.Fatalf("sA1 presence = %+v, want %+v", got, wantBoth)
	}
	if got := waitPresence(t, sA2); !slices.Equal(got, wantBoth) {
		t.Fatalf("sA2 presence = %+v, want %+v", got, wantBoth)
	}

	// Closing 1 of 2 Alice tabs keeps Alice present and sends no leave broadcast.
	h.Unsubscribe(sA1)
	if got := h.Presence(roomID); !slices.Equal(got, wantBoth) {
		t.Fatalf("after alice 1st tab close: %+v, want %+v", got, wantBoth)
	}
	assertNoPresence(t, sB)

	// Closing Alice's remaining tab notifies Bob that only Bob remains.
	h.Unsubscribe(sA2)
	if got := waitPresence(t, sB); !slices.Equal(got, []Viewer{bob}) {
		t.Fatalf("sB presence after alice left = %+v, want [%+v]", got, bob)
	}

	// Double unsubscribe is safe; closing last subscriber forgets the room.
	h.Unsubscribe(sA2)
	h.Unsubscribe(sB)
	h.Unsubscribe(bridgeSub)
	if got := h.Presence(roomID); len(got) != 0 {
		t.Fatalf("after all left: %+v, want empty", got)
	}
	h.mu.Lock()
	_, exists := h.rooms[roomID]
	h.mu.Unlock()
	if exists {
		t.Fatal("room entry not forgotten after last subscriber unsubscribed")
	}
}

func TestPresenceCapAndCoalescing(t *testing.T) {
	log := &memLog{}
	h := New(log, nil, discard)
	ctx := t.Context()

	// Slow observer never drains Presence while 25 distinct viewers join.
	slow, err := h.SubscribeWithViewer(ctx, roomID, Viewer{Principal: "human:00", Login: "user00"})
	if err != nil {
		t.Fatal(err)
	}
	subs := []*Sub{slow}
	for i := 1; i <= 24; i++ {
		id := fmt.Sprintf("user%02d", i)
		s, err := h.SubscribeWithViewer(ctx, roomID, Viewer{Principal: "human:" + id, Login: id})
		if err != nil {
			t.Fatal(err)
		}
		subs = append(subs, s)
	}
	got := h.Presence(roomID)
	if len(got) != MaxPresenceViewers {
		t.Fatalf("len(Presence) = %d, want cap %d", len(got), MaxPresenceViewers)
	}
	if got[0].Login != "user00" || got[len(got)-1].Login != "user19" {
		t.Fatalf("sorted cap = [%s .. %s], want [user00 .. user19]", got[0].Login, got[len(got)-1].Login)
	}
	// Coalesced channel on slow subscriber holds the latest capped snapshot without blocking.
	latest := waitPresence(t, slow)
	if !slices.Equal(latest, got) {
		t.Fatalf("slow coalesced presence = %+v, want %+v", latest, got)
	}
	for _, s := range subs {
		h.Unsubscribe(s)
	}
}

func TestPresenceConcurrentRace(t *testing.T) {
	log := &memLog{}
	h := New(log, nil, discard)
	ctx := t.Context()

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			v := Viewer{Principal: fmt.Sprintf("human:u%d", i%6), Login: fmt.Sprintf("u%d", i%6)}
			for range 10 {
				sub, err := h.SubscribeWithViewer(ctx, roomID, v)
				if err != nil {
					t.Errorf("subscribe: %v", err)
					return
				}
				_ = h.Presence(roomID)
				select {
				case <-sub.Presence:
				default:
				}
				h.Unsubscribe(sub)
			}
		})
	}
	wg.Wait()
	if got := h.Presence(roomID); len(got) != 0 {
		t.Fatalf("leftover presence after concurrent test: %+v", got)
	}
}

func TestPresenceBroadcastClonesPerSubscriber(t *testing.T) {
	log := &memLog{}
	h := New(log, nil, discard)
	ctx := t.Context()

	sA, err := h.SubscribeWithViewer(ctx, roomID, Viewer{Principal: "human:a", Login: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	sB, err := h.SubscribeWithViewer(ctx, roomID, Viewer{Principal: "human:b", Login: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	_ = waitPresence(t, sA) // bob joined

	sC, err := h.SubscribeWithViewer(ctx, roomID, Viewer{Principal: "human:c", Login: "carol"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		h.Unsubscribe(sA)
		h.Unsubscribe(sB)
		h.Unsubscribe(sC)
	}()

	gotA := waitPresence(t, sA)
	gotB := waitPresence(t, sB)
	gotA[0].Login = "tampered"
	if gotB[0].Login != "alice" {
		t.Fatalf("mutating sA's presence slice mutated sB's slice: got %q, want alice", gotB[0].Login)
	}
	if cur := h.Presence(roomID); len(cur) == 0 || cur[0].Login != "alice" {
		t.Fatalf("mutating sA's presence slice mutated hub presence: %+v", cur)
	}
}

func TestPresenceDeterministicLoginTieBreak(t *testing.T) {
	rm := &room{
		subs: map[*Sub]struct{}{
			{viewer: Viewer{Principal: "human:dup", Login: ""}}:    {},
			{viewer: Viewer{Principal: "human:dup", Login: "zoe"}}: {},
			{viewer: Viewer{Principal: "human:dup", Login: "amy"}}: {},
			{viewer: Viewer{Principal: "human:dup", Login: "mia"}}: {},
		},
	}
	want := []Viewer{{Principal: "human:dup", Login: "amy"}}
	for i := range 100 {
		if got := rm.snapshotPresence(); !slices.Equal(got, want) {
			t.Fatalf("iteration %d: snapshotPresence() = %+v, want %+v", i, got, want)
		}
	}
}

func TestOfferPresenceIgnoresDuplicateOrStaleSeq(t *testing.T) {
	p := make(chan []Viewer, 1)
	s := &Sub{Presence: p, presence: p}
	alice := []Viewer{{Principal: "human:a", Login: "alice"}}
	bob := []Viewer{{Principal: "human:b", Login: "bob"}}
	carol := []Viewer{{Principal: "human:c", Login: "carol"}}

	s.offerPresence(5, alice)
	if got := waitPresence(t, s); !slices.Equal(got, alice) {
		t.Fatalf("seq 5 = %+v, want %+v", got, alice)
	}
	s.offerPresence(5, bob)
	assertNoPresence(t, s)
	s.offerPresence(4, carol)
	assertNoPresence(t, s)
	s.offerPresence(6, bob)
	if got := waitPresence(t, s); !slices.Equal(got, bob) {
		t.Fatalf("seq 6 = %+v, want %+v", got, bob)
	}
}
