// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/wire"
)

type fakeActorRouter struct {
	mu       sync.Mutex
	statuses map[string]wire.HarnessStatus // "<atespace>/<actor>" -> status
	clients  map[string]*http.Client       // "<atespace>/<actor>" -> client
}

func (f *fakeActorRouter) setStatus(atespace, actor string, st wire.HarnessStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statuses == nil {
		f.statuses = map[string]wire.HarnessStatus{}
	}
	f.statuses[atespace+"/"+actor] = st
}

func (f *fakeActorRouter) HTTPClient(atespace, actorName string, _ time.Duration) (*http.Client, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.clients[atespace+"/"+actorName]; ok {
		return c, nil
	}
	return &http.Client{Timeout: 5 * time.Second}, nil
}

func (f *fakeActorRouter) Status(_ context.Context, atespace, actorName string) (wire.HarnessStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.statuses[atespace+"/"+actorName]; ok {
		return st, nil
	}
	return wire.HarnessStatus{Phase: wire.HarnessPhaseRunning}, nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

func newTestBrokerClient(t *testing.T, fb *fakeBroker) *Broker {
	t.Helper()
	srv, ca := fb.start(t)
	tok := writeToken(t, t.TempDir(), "bridge-token")
	b, err := NewBroker(srv.URL, tok, ca)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestManagerStartsSingleWorkerPerEligibleActorAndTracksGauge(t *testing.T) {
	fb := &fakeBroker{}
	broker := newTestBrokerClient(t, fb)
	router := &fakeActorRouter{}

	var (
		starts     atomic.Int32
		lastActive atomic.Int64
	)
	m := &Manager{
		Router:         router,
		Broker:         broker,
		PollInterval:   20 * time.Millisecond,
		StatusInterval: 50 * time.Millisecond,
		FlushGrace:     time.Second,
		SetActiveRuns:  func(_ context.Context, n int64) { lastActive.Store(n) },
		NewHarness: func(actor LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
			starts.Add(1)
			fs := &fakeAgentServer{status: statusRunning}
			srv := fs.start(t, actor.ConversationID)
			return NewHarness(srv.URL, actor.ConversationID), nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		m.Shutdown()
	}()

	// Ineligible actors (missing roomID or actorUID) start nothing.
	m.Sync(ctx, []LiveActor{
		{RunID: "noroom11", ClaimName: "run-noroom11", Atespace: "maku-public", ActorUID: "uid-1"},
		{RunID: "nouid111", ClaimName: "run-nouid111", RoomID: "rm-1", Atespace: "maku-public"},
	})
	if m.ActiveCount() != 0 || starts.Load() != 0 {
		t.Fatalf("ineligible actors started workers: active=%d starts=%d", m.ActiveCount(), starts.Load())
	}

	eligible := LiveActor{
		RunID:          "run11111",
		ClaimName:      "run-run11111",
		RoomID:         "rm-1",
		Atespace:       "maku-public",
		ActorUID:       "uid-1",
		ConversationID: "conv-1",
	}
	m.Sync(ctx, []LiveActor{eligible})
	m.Sync(ctx, []LiveActor{eligible})
	m.Sync(ctx, []LiveActor{eligible})

	waitUntil(t, 2*time.Second, func() bool {
		return m.ActiveCount() == 1 && lastActive.Load() == 1 && starts.Load() == 1
	}, "active worker count == 1 and started once")

	cancel()
	m.Shutdown()
	if m.ActiveCount() != 0 || lastActive.Load() != 0 {
		t.Fatalf("after shutdown: active=%d gauge=%d", m.ActiveCount(), lastActive.Load())
	}
}

func TestManagerEnforcesMaxRunsAndStartsDeferredWhenSlotFrees(t *testing.T) {
	fb := &fakeBroker{}
	broker := newTestBrokerClient(t, fb)
	router := &fakeActorRouter{}

	m := &Manager{
		Router:         router,
		Broker:         broker,
		MaxRuns:        2,
		PollInterval:   20 * time.Millisecond,
		StatusInterval: 50 * time.Millisecond,
		FlushGrace:     time.Second,
		NewHarness: func(actor LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
			fs := &fakeAgentServer{status: statusRunning}
			srv := fs.start(t, actor.ConversationID)
			return NewHarness(srv.URL, actor.ConversationID), nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		m.Shutdown()
	}()

	a1 := LiveActor{RunID: "run00001", ClaimName: "run-1", RoomID: "rm-1", Atespace: "maku-public", ActorUID: "u1", ConversationID: "c1"}
	a2 := LiveActor{RunID: "run00002", ClaimName: "run-2", RoomID: "rm-2", Atespace: "maku-public", ActorUID: "u2", ConversationID: "c2"}
	a3 := LiveActor{RunID: "run00003", ClaimName: "run-3", RoomID: "rm-3", Atespace: "maku-public", ActorUID: "u3", ConversationID: "c3"}

	m.Sync(ctx, []LiveActor{a1, a2, a3})
	if m.ActiveCount() != 2 {
		t.Fatalf("active = %d, want 2 (MaxRuns cap)", m.ActiveCount())
	}

	// Remove a1; once it exits, a3 must take the freed slot on the next Sync.
	m.Sync(ctx, []LiveActor{a2, a3})
	waitUntil(t, 2*time.Second, func() bool {
		m.Sync(ctx, []LiveActor{a2, a3})
		m.mu.Lock()
		_, has3 := m.workers["run00003"]
		_, has1 := m.workers["run00001"]
		m.mu.Unlock()
		return has3 && !has1 && m.ActiveCount() == 2
	}, "deferred run00003 starts once run00001 exits")
}

func TestManagerSuspendPausesPollingWithoutDroppingLease(t *testing.T) {
	fb := &fakeBroker{}
	broker := newTestBrokerClient(t, fb)
	router := &fakeActorRouter{}

	var polls atomic.Int32
	m := &Manager{
		Router:         router,
		Broker:         broker,
		PollInterval:   20 * time.Millisecond,
		StatusInterval: 50 * time.Millisecond,
		FlushGrace:     time.Second,
		NewHarness: func(actor LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
			fs := &fakeAgentServer{status: statusRunning}
			srv := fs.start(t, actor.ConversationID)
			inner := NewHarness(srv.URL, actor.ConversationID)
			return &countingHarness{HarnessAPI: inner, polls: &polls}, nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		m.Shutdown()
	}()

	actor := LiveActor{RunID: "runsusp1", ClaimName: "run-susp", RoomID: "rm-1", Atespace: "maku-public", ActorUID: "u1", ConversationID: "c1", OperatingMode: "Running"}
	m.Sync(ctx, []LiveActor{actor})

	waitUntil(t, 2*time.Second, func() bool { return polls.Load() >= 2 }, "initial polls while Running")

	// Switch to Suspended: worker stays active, but harness polls stop.
	actor.OperatingMode = OperatingModeSuspended
	m.Sync(ctx, []LiveActor{actor})
	time.Sleep(40 * time.Millisecond)
	snap := polls.Load()
	time.Sleep(80 * time.Millisecond)
	if got := polls.Load(); got != snap {
		t.Fatalf("harness polled while suspended: before=%d after=%d", snap, got)
	}
	if m.ActiveCount() != 1 {
		t.Fatalf("worker dropped during suspend: active=%d", m.ActiveCount())
	}

	// Switch back to Running: polls resume seamlessly.
	actor.OperatingMode = "Running"
	m.Sync(ctx, []LiveActor{actor})
	waitUntil(t, 2*time.Second, func() bool { return polls.Load() > snap }, "polls resume after unsuspend")
}

func TestManagerFinalReadOnTerminalHarnessPhase(t *testing.T) {
	fb := &fakeBroker{}
	broker := newTestBrokerClient(t, fb)
	router := &fakeActorRouter{}
	router.setStatus("maku-public", "run-fin", wire.HarnessStatus{Phase: wire.HarnessPhaseRunning})

	fs := &fakeAgentServer{status: statusRunning, pageSize: 100}
	fs.add(chatEvent("final-message"))
	srv := fs.start(t, "c1")

	m := &Manager{
		Router:         router,
		Broker:         broker,
		PollInterval:   30 * time.Millisecond,
		StatusInterval: 20 * time.Millisecond,
		FlushGrace:     time.Second,
		NewHarness: func(actor LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
			return NewHarness(srv.URL, actor.ConversationID), nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		m.Shutdown()
	}()

	actor := LiveActor{RunID: "runfin01", ClaimName: "run-fin", RoomID: "rm-1", Atespace: "maku-public", ActorUID: "u-fin", ConversationID: "c1"}
	m.Sync(ctx, []LiveActor{actor})

	waitUntil(t, 2*time.Second, func() bool {
		return slices.ContainsFunc(fb.stored(wire.StreamEvents), func(it wire.Item) bool { return payloadHas(it, `"final-message"`) })
	}, "initial event mirrored")

	// Transition /maku/status to finished with endReason; manager runs FinalRead and exits worker cleanly.
	router.setStatus("maku-public", "run-fin", wire.HarnessStatus{
		Phase:     wire.HarnessPhaseFinished,
		ExitCode:  0,
		EndReason: "stalled",
	})

	waitUntil(t, 2*time.Second, func() bool { return m.ActiveCount() == 0 }, "worker exits after finished")
	if !slices.ContainsFunc(fb.stored(wire.StreamStatus), func(it wire.Item) bool { return payloadHas(it, `"harness_end"`) }) {
		t.Fatalf("status stream missing harness_end after FinalRead: %+v", fb.stored(wire.StreamStatus))
	}

	// Subsequent Sync while AgentRun is still listed with same ActorUID must not restart the drained worker.
	m.Sync(ctx, []LiveActor{actor})
	if m.ActiveCount() != 0 {
		t.Fatalf("drained worker was restarted: active=%d", m.ActiveCount())
	}
}

func TestManagerFailoverResumesFromBrokerCursorWithoutDuplicates(t *testing.T) {
	fb := &fakeBroker{}
	broker := newTestBrokerClient(t, fb)
	router := &fakeActorRouter{}

	fs := &fakeAgentServer{status: statusRunning, pageSize: 100}
	fs.add(chatEvent("msg-1"))
	srv := fs.start(t, "c1")

	actor := LiveActor{RunID: "runfail1", ClaimName: "run-fail", RoomID: "rm-1", Atespace: "maku-public", ActorUID: "u1", ConversationID: "c1"}
	newMgr := func() *Manager {
		return &Manager{
			Router:         router,
			Broker:         broker,
			PollInterval:   20 * time.Millisecond,
			StatusInterval: 50 * time.Millisecond,
			FlushGrace:     time.Second,
			NewHarness: func(a LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
				return NewHarness(srv.URL, a.ConversationID), nil
			},
		}
	}

	// Leader 1 mirrors msg-1, then loses leadership and shuts down.
	m1 := newMgr()
	ctx1, cancel1 := context.WithCancel(t.Context())
	m1.Sync(ctx1, []LiveActor{actor})
	waitUntil(t, 2*time.Second, func() bool {
		return slices.ContainsFunc(fb.stored(wire.StreamEvents), func(it wire.Item) bool { return payloadHas(it, `"msg-1"`) })
	}, "leader 1 mirrors msg-1")
	cancel1()
	m1.Shutdown()

	// Broker remembers cursor up to msg-1's last seq; harness produces msg-2.
	stored := fb.stored(wire.StreamEvents)
	var maxSeq int64
	for _, it := range stored {
		if it.Seq > maxSeq {
			maxSeq = it.Seq
		}
	}
	fb.mu.Lock()
	fb.resume.AfterHarnessSeq = maxSeq
	fb.mu.Unlock()
	fs.add(chatEvent("msg-2"))

	// Leader 2 takes over, says hello, skips msg-1, and mirrors msg-2 with zero duplicates.
	m2 := newMgr()
	ctx2, cancel2 := context.WithCancel(t.Context())
	defer func() {
		cancel2()
		m2.Shutdown()
	}()
	m2.Sync(ctx2, []LiveActor{actor})
	waitUntil(t, 2*time.Second, func() bool {
		return slices.ContainsFunc(fb.stored(wire.StreamEvents), func(it wire.Item) bool { return payloadHas(it, `"msg-2"`) })
	}, "leader 2 mirrors msg-2")

	// Verify seqs are strictly unique.
	seqs(t, fb.stored(wire.StreamEvents))
}

func TestManagerWiresScreenshotsOverRouterClient(t *testing.T) {
	var (
		mu       sync.Mutex
		uploaded []string
	)
	brokerSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/bridge/hello":
			_ = json.NewEncoder(w).Encode(wire.Resume{})
		case "/v1/bridge/events":
			w.WriteHeader(http.StatusOK)
		case "/v1/bridge/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
		case "/v1/bridge/screenshots":
			mu.Lock()
			uploaded = append(uploaded, r.Header.Get("X-Maku-Run-ID")+":"+r.URL.Query().Get("n"))
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(brokerSrv.Close)

	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: brokerSrv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	broker, err := NewBroker(brokerSrv.URL, writeToken(t, dir, "tok"), caFile)
	if err != nil {
		t.Fatal(err)
	}

	gateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/shots/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("fake-png-bytes"))
		case r.URL.Path == "/shots":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"shots": []Shot{{N: 1, Mime: "image/png", Bytes: 14, Width: 100, Height: 100}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gateSrv.Close)

	// Custom RoundTripper redirecting 127.0.0.1:8086 to gateSrv (simulating atenet-router CONNECT).
	gateURL := strings.TrimPrefix(gateSrv.URL, "http://")
	routerClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			cp := req.Clone(req.Context())
			cp.URL.Host = gateURL
			return gateSrv.Client().Transport.RoundTrip(cp)
		}),
	}

	router := &fakeActorRouter{
		clients: map[string]*http.Client{"maku-public/run-shot": routerClient},
	}
	fs := &fakeAgentServer{status: statusRunning}
	harnessSrv := fs.start(t, "c1")

	m := &Manager{
		Router:         router,
		Broker:         broker,
		PollInterval:   20 * time.Millisecond,
		StatusInterval: 50 * time.Millisecond,
		FlushGrace:     time.Second,
		NewHarness: func(actor LiveActor, _ *http.Client, _ func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
			return NewHarness(harnessSrv.URL, actor.ConversationID), nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		m.Shutdown()
	}()

	actor := LiveActor{
		RunID:          "runshot1",
		ClaimName:      "run-shot",
		RoomID:         "rm-1",
		Atespace:       "maku-public",
		ActorUID:       "u-shot",
		ConversationID: "c1",
		Screenshots:    true,
	}
	m.Sync(ctx, []LiveActor{actor})

	waitUntil(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(uploaded, "runshot1:1")
	}, "screenshot 1 uploaded with X-Maku-Run-ID")
}

type countingHarness struct {
	HarnessAPI
	polls *atomic.Int32
}

func (c *countingHarness) next(ctx context.Context, cur Cursor) ([]RawEvent, Cursor, bool, error) {
	c.polls.Add(1)
	return c.HarnessAPI.next(ctx, cur)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
