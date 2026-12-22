// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Smana/maku/internal/wire"
)

const (
	// DefaultMaxRuns caps concurrent mirrored runs in one external maku-bridge replica.
	DefaultMaxRuns = 100
	// OperatingModeSuspended is the AgentRun operating-mode annotation value while an Actor is suspended.
	OperatingModeSuspended = "Suspended"

	defaultManagerStatusInterval = 2 * time.Second
	defaultActorHarnessURL       = "http://127.0.0.1:8000"
	defaultActorBrowserGateURL   = "http://127.0.0.1:8086"
	managerFinalReadTimeout      = 5 * time.Second
)

// LiveActor describes a live Substrate-backed AgentRun mirrored by the external bridge.
type LiveActor struct {
	RunID          string
	ClaimName      string
	RoomID         string
	Atespace       string
	ActorUID       string
	Harness        string
	ConversationID string
	Branch         string
	DataClass      string
	EgressProfiles []string
	Suspendable    bool
	OperatingMode  string
	SearchBuiltin  bool
	Screenshots    bool
}

// eligible reports whether the actor has the fields needed to mirror into a room.
func (a LiveActor) eligible() bool {
	return a.RunID != "" && a.RoomID != "" && a.ActorUID != "" && a.Atespace != "" && a.ClaimName != ""
}

// ActorRouter dials Actor loopback ports and reads /maku/status over atenet-router.
// *RouterClient implements it.
type ActorRouter interface {
	HTTPClient(atespace, actorName string, timeout time.Duration) (*http.Client, error)
	Status(ctx context.Context, atespace, actorName string) (wire.HarnessStatus, error)
}

// Manager supervises bounded per-run Bridge workers in the external maku-bridge Deployment.
// Each live Substrate AgentRun with a RoomID and ActorUID gets at most one worker, capped at MaxRuns.
type Manager struct {
	Router ActorRouter
	Broker *Broker

	// MaxRuns caps concurrent active workers; zero means DefaultMaxRuns.
	MaxRuns int
	// StatusInterval is how often each worker polls /maku/status; zero means 2 s.
	StatusInterval time.Duration
	// PollInterval is each Bridge's harness poll interval; zero means defaultInterval.
	PollInterval time.Duration
	// FlushGrace bounds each worker's shutdown drain; zero means defaultFlushGrace.
	FlushGrace time.Duration
	// ReadOnlyMCP and BareServer configure tool classification for every mirrored run.
	ReadOnlyMCP map[string]bool
	BareServer  string
	// SetActiveRuns records the rooms_bridge_active_runs gauge when active workers change.
	SetActiveRuns func(ctx context.Context, n int64)
	Logger        *slog.Logger
	Now           func() time.Time

	// NewHarness overrides harness construction in tests; nil uses the default OpenHands/OpenCode wiring.
	NewHarness func(actor LiveActor, hc *http.Client, statusFn func(context.Context) (string, string, bool, error)) (HarnessAPI, error)

	mu           sync.Mutex
	workers      map[string]*runWorker
	finishedUIDs map[string]string // runID -> actorUID already drained on finished/failed
	deferred     map[string]bool   // runIDs already logged as deferred due to MaxRuns
	wg           sync.WaitGroup
}

type runWorker struct {
	runID     string
	actorUID  string
	cancel    context.CancelFunc
	suspended atomic.Bool
	lastSt    atomic.Pointer[wire.HarnessStatus]
}

func (m *Manager) log() *slog.Logger {
	if m.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return m.Logger
}

func (m *Manager) maxRuns() int {
	if m.MaxRuns <= 0 {
		return DefaultMaxRuns
	}
	return m.MaxRuns
}

func (m *Manager) statusInterval() time.Duration {
	if m.StatusInterval <= 0 {
		return defaultManagerStatusInterval
	}
	return m.StatusInterval
}

func (m *Manager) ensureInitLocked() {
	if m.workers == nil {
		m.workers = map[string]*runWorker{}
	}
	if m.finishedUIDs == nil {
		m.finishedUIDs = map[string]string{}
	}
	if m.deferred == nil {
		m.deferred = map[string]bool{}
	}
}

func (m *Manager) recordActive(ctx context.Context, n int) {
	if m.SetActiveRuns != nil {
		m.SetActiveRuns(ctx, int64(n))
	}
}

// ActiveCount returns the number of currently active run workers.
func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.workers)
}

// Sync reconciles the set of active workers against actors. ctx must be the manager's
// long-lived lifecycle context; cancelling it stops every worker cleanly.
func (m *Manager) Sync(ctx context.Context, actors []LiveActor) {
	desired := make(map[string]LiveActor, len(actors))
	for _, a := range actors {
		if a.eligible() {
			desired[a.RunID] = a
		}
	}

	m.mu.Lock()
	m.ensureInitLocked()

	// Clear finished markers for runs no longer listed as live.
	for runID := range m.finishedUIDs {
		if a, ok := desired[runID]; !ok || a.ActorUID != m.finishedUIDs[runID] {
			delete(m.finishedUIDs, runID)
		}
	}
	// Clear deferred log flags for runs no longer listed.
	for runID := range m.deferred {
		if _, ok := desired[runID]; !ok {
			delete(m.deferred, runID)
		}
	}

	// Stop workers for runs that ended or whose ActorUID changed.
	for runID, w := range m.workers {
		a, ok := desired[runID]
		if !ok || a.ActorUID != w.actorUID {
			w.cancel()
		}
	}

	// Update or start workers for desired runs.
	for _, a := range desired {
		if w, ok := m.workers[a.RunID]; ok {
			if w.actorUID == a.ActorUID {
				w.suspended.Store(a.OperatingMode == OperatingModeSuspended)
			}
			continue
		}
		if m.finishedUIDs[a.RunID] == a.ActorUID {
			continue
		}
		if len(m.workers) >= m.maxRuns() {
			if !m.deferred[a.RunID] {
				m.deferred[a.RunID] = true
				m.log().Warn("external bridge at MaxRuns cap; deferring run until a slot frees",
					"run", a.RunID, "room", a.RoomID, "maxRuns", m.maxRuns())
			}
			continue
		}
		delete(m.deferred, a.RunID)
		m.startWorkerLocked(ctx, a)
	}
	active := len(m.workers)
	m.mu.Unlock()

	m.recordActive(ctx, active)
}

func (m *Manager) startWorkerLocked(parentCtx context.Context, actor LiveActor) {
	workerCtx, cancel := context.WithCancel(parentCtx)
	w := &runWorker{
		runID:    actor.RunID,
		actorUID: actor.ActorUID,
		cancel:   cancel,
	}
	w.suspended.Store(actor.OperatingMode == OperatingModeSuspended)
	m.workers[actor.RunID] = w

	m.wg.Go(func() {
		defer func() {
			cancel()
			m.mu.Lock()
			if cur, ok := m.workers[actor.RunID]; ok && cur == w {
				delete(m.workers, actor.RunID)
			}
			active := len(m.workers)
			m.mu.Unlock()
			m.recordActive(context.Background(), active)
		}()
		m.runOne(workerCtx, w, actor)
	})
}

// Shutdown cancels every active worker and waits for all goroutines to drain cleanly.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	for _, w := range m.workers {
		w.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.recordActive(context.Background(), 0)
}

func (m *Manager) runOne(ctx context.Context, w *runWorker, actor LiveActor) {
	wlog := m.log().With("run", actor.RunID, "room", actor.RoomID, "atespace", actor.Atespace, "actor", actor.ClaimName)

	hc, err := m.Router.HTTPClient(actor.Atespace, actor.ClaimName, harnessTimeout)
	if err != nil {
		wlog.Error("cannot build router HTTP client for actor", "err", err)
		return
	}

	statusFn := func(sctx context.Context) (string, string, bool, error) {
		if st := w.lastSt.Load(); st != nil && st.OpenCodeSessionID != "" {
			return st.OpenCodeSessionID, st.OpenCodePassword, st.OpenCodeTerminal, nil
		}
		st, err := m.Router.Status(sctx, actor.Atespace, actor.ClaimName)
		if err != nil {
			return "", "", false, err
		}
		w.lastSt.Store(&st)
		return st.OpenCodeSessionID, st.OpenCodePassword, st.OpenCodeTerminal, nil
	}

	buildHarness := m.NewHarness
	if buildHarness == nil {
		buildHarness = defaultActorHarness
	}
	rawHarness, err := buildHarness(actor, hc, statusFn)
	if err != nil {
		wlog.Error("cannot build harness adapter for actor", "err", err)
		return
	}
	harness := &pausableHarness{inner: rawHarness, suspended: &w.suspended}

	runBroker := m.Broker.ForRun(actor.RunID)
	b := &Bridge{
		Harness:    harness,
		Broker:     runBroker,
		RunID:      actor.RunID,
		Interval:   m.PollInterval,
		FlushGrace: m.FlushGrace,
		Logger:     wlog,
		Now:        m.Now,
	}
	if actor.Screenshots {
		shotsClient, err := m.Router.HTTPClient(actor.Atespace, actor.ClaimName, gateTimeout)
		if err != nil {
			wlog.Error("cannot build router HTTP client for browser gate", "err", err)
		} else {
			b.Shots = &ShotRelay{
				Gate:   defaultActorBrowserGateURL,
				Client: shotsClient,
				Broker: runBroker,
				RunID:  actor.RunID,
				Logger: wlog,
			}
		}
	}

	egress := make(map[string]bool, len(actor.EgressProfiles))
	for _, p := range actor.EgressProfiles {
		if p != "" {
			egress[p] = true
		}
	}
	confirm := &Confirmer{
		Harness: b.Harness,
		Broker:  runBroker,
		RunID:   b.RunID,
		Push:    b.Push,
		Logger:  wlog,
		Classifier: Classifier{
			Branch:        actor.Branch,
			Egress:        egress,
			ReadOnlyMCP:   m.ReadOnlyMCP,
			BareServer:    m.BareServer,
			SearchBuiltin: actor.SearchBuiltin,
		},
		PastCap:     b.PastCap,
		Suspendable: actor.Suspendable,
	}
	steer := &Steering{Harness: b.Harness, RunID: b.RunID, Push: b.Push, Gate: confirm.Gate}
	b.OnDeliver, b.OnInterrupt = steer.Deliver, steer.Interrupt
	b.OnResume = func(_ context.Context, r wire.Resume) { confirm.SetPolicy(r.Approvals) }
	b.OnReady, b.OnRaw, b.OnStatus, b.OnDecision = confirm.Ready, confirm.Observe, confirm.OnStatus, confirm.Decision
	b.Classify = confirm.ClassOf

	var subWG sync.WaitGroup
	subWG.Go(func() {
		m.watchStatus(ctx, w, actor, b, wlog)
	})
	if err := b.Run(ctx); err != nil {
		wlog.Error("external bridge worker failed", "err", err)
	}
	w.cancel()
	subWG.Wait()
}

func (m *Manager) watchStatus(ctx context.Context, w *runWorker, actor LiveActor, b *Bridge, wlog *slog.Logger) {
	t := time.NewTicker(m.statusInterval())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if w.suspended.Load() {
			continue
		}
		st, err := m.Router.Status(ctx, actor.Atespace, actor.ClaimName)
		if err != nil {
			if ctx.Err() == nil {
				wlog.Debug("poll /maku/status failed", "err", err)
			}
			continue
		}
		w.lastSt.Store(&st)
		if st.Phase == wire.HarnessPhaseFinished || st.Phase == wire.HarnessPhaseFailed {
			wlog.Info("actor reached terminal harness phase; running final read", "phase", st.Phase, "endReason", st.EndReason)
			m.mu.Lock()
			m.ensureInitLocked()
			m.finishedUIDs[actor.RunID] = actor.ActorUID
			m.mu.Unlock()

			finalCtx, cancel := context.WithTimeout(ctx, managerFinalReadTimeout)
			_, _ = b.FinalRead(finalCtx, st.EndReason)
			cancel()
			w.cancel()
			return
		}
	}
}

func defaultActorHarness(actor LiveActor, hc *http.Client, statusFn func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
	switch actor.Harness {
	case "", HarnessOpenHands, HarnessCodex:
		h := NewHarness(defaultActorHarnessURL, actor.ConversationID)
		h.hc = hc
		return h, nil
	case HarnessOpenCode:
		return NewOpenCodeHarnessWithStatus(defaultActorHarnessURL, hc, statusFn), nil
	default:
		return nil, fmt.Errorf("unsupported harness %q", actor.Harness)
	}
}

// pausableHarness suppresses harness polling while an Actor is Suspended so the
// worker holds its room lease and keeps heartbeating without dialling the paused Actor.
type pausableHarness struct {
	inner     HarnessAPI
	suspended *atomic.Bool
}

var _ HarnessAPI = (*pausableHarness)(nil)

func (p *pausableHarness) Ready(ctx context.Context) error {
	if p.suspended.Load() {
		return nil
	}
	return p.inner.Ready(ctx)
}

func (p *pausableHarness) Conversation(ctx context.Context) (Conversation, error) {
	if p.suspended.Load() {
		return Conversation{Status: statusPaused}, nil
	}
	return p.inner.Conversation(ctx)
}

func (p *pausableHarness) Next(ctx context.Context, c Cursor) ([]RawEvent, Cursor, error) {
	if p.suspended.Load() {
		return nil, c, nil
	}
	return p.inner.Next(ctx, c)
}

func (p *pausableHarness) next(ctx context.Context, c Cursor) ([]RawEvent, Cursor, bool, error) {
	if p.suspended.Load() {
		return nil, c, true, nil
	}
	return p.inner.next(ctx, c)
}

func (p *pausableHarness) Skip(ctx context.Context, n int64) (Cursor, error) {
	if p.suspended.Load() {
		return Cursor{}, nil
	}
	return p.inner.Skip(ctx, n)
}

func (p *pausableHarness) skip(ctx context.Context, n int64, take func(RawEvent)) (Cursor, error) {
	if p.suspended.Load() {
		return Cursor{}, nil
	}
	return p.inner.skip(ctx, n, take)
}

func (p *pausableHarness) Send(ctx context.Context, text string) error {
	return p.inner.Send(ctx, text)
}

func (p *pausableHarness) Message(ctx context.Context, text string, run bool) error {
	return p.inner.Message(ctx, text, run)
}

func (p *pausableHarness) Respond(ctx context.Context, accept bool, reason string) error {
	return p.inner.Respond(ctx, accept, reason)
}

func (p *pausableHarness) Run(ctx context.Context) error {
	return p.inner.Run(ctx)
}

func (p *pausableHarness) Interrupt(ctx context.Context) error {
	return p.inner.Interrupt(ctx)
}

func (p *pausableHarness) AlwaysConfirm(ctx context.Context) error {
	if p.suspended.Load() {
		return nil
	}
	return p.inner.AlwaysConfirm(ctx)
}
