// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache/informertest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllertest"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/intake"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/reconciler"
	"github.com/Smana/maku/internal/factory/statuswriter"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// fakeWiring connects every repository but those in refuse, and counts the connections.
type fakeWiring struct {
	mu      sync.Mutex
	refuse  map[string]bool
	flaky   map[string]bool // the merger connect fails, transiently
	gh      map[string]int
	mergers map[string]int
	failed  []string
}

func newFakeWiring() *fakeWiring {
	return &fakeWiring{refuse: map[string]bool{}, flaky: map[string]bool{}, gh: map[string]int{}, mergers: map[string]int{}}
}

func (w *fakeWiring) conns() *repoConns {
	c := newRepoConns(slog.New(slog.DiscardHandler))
	c.connectGH = func(_ context.Context, _ *config.Config, name string) (*forge.GitHub, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.refuse[name] {
			return nil, errors.New("the App is not installed")
		}
		w.gh[name]++
		return &forge.GitHub{}, nil
	}
	c.connectMerger = func(_ context.Context, _ *config.Config, name string) (forge.Merger, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.mergers[name]++
		if w.flaky[name] {
			return nil, errors.New("GitHub answered 502")
		}
		return forge.Absent{}, nil
	}
	c.failed = func(_ context.Context, name string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.failed = append(w.failed, name)
	}
	return c
}

func repos(names ...string) *config.Config {
	c := &config.Config{}
	for _, n := range names {
		c.Repositories = append(c.Repositories, config.Repository{Name: n})
	}
	return c
}

// Factory resources D12: sync connects a repository a publish adds, keeps the connections it had,
// drops one it removes, and leaves out one it cannot wire, naming it in its error.
func TestRepoConnsSyncAddsDropsAndLeavesOutAFailure(t *testing.T) {
	w := newFakeWiring()
	c := w.conns()
	if err := c.sync(t.Context(), repos("o/a", "o/b")); err != nil {
		t.Fatal(err)
	}
	a, _ := c.get("o/a")
	if !slices.Equal(c.names(), []string{"o/a", "o/b"}) {
		t.Fatalf("names %v", c.names())
	}
	w.refuse["o/new"] = true
	err := c.sync(t.Context(), repos("o/a", "o/new", "o/c"))
	if err == nil || !strings.Contains(err.Error(), "o/new") {
		t.Fatalf("err = %v, want one naming o/new", err)
	}
	if !slices.Equal(c.names(), []string{"o/a", "o/c"}) {
		t.Fatalf("names %v, want the wired ones in the config's order", c.names())
	}
	if _, ok := c.get("o/b"); ok {
		t.Fatal("a removed repository keeps its connection")
	}
	if _, ok := c.get("o/new"); ok {
		t.Fatal("a repository that failed to wire is served")
	}
	if again, _ := c.get("o/a"); again.gh != a.gh || w.gh["o/a"] != 1 || w.mergers["o/a"] != 1 {
		t.Fatalf("o/a reconnected: %d, %d", w.gh["o/a"], w.mergers["o/a"])
	}
	if !slices.Equal(w.failed, []string{"o/new"}) {
		t.Fatalf("failed %v", w.failed)
	}
	delete(w.refuse, "o/new")
	if err := c.sync(t.Context(), repos("o/a", "o/new", "o/c")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.names(), []string{"o/a", "o/new", "o/c"}) {
		t.Fatalf("names %v: the next publish wires it", c.names())
	}
}

// A class that turns live needs the merger, so its repository's merger is connected again with
// the new scope; the others keep theirs when the scope bits do not move.
func TestRepoConnsSyncReconnectsTheMergerWhenItsNeedChanges(t *testing.T) {
	w := newFakeWiring()
	c := w.conns()
	if err := c.sync(t.Context(), repos("o/a", "o/b")); err != nil {
		t.Fatal(err)
	}
	next := repos("o/a", "o/b")
	next.Repositories[0].Classes = map[string]config.Class{"docs": {Shadow: true}}
	if err := c.sync(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	if w.mergers["o/a"] != 2 || w.mergers["o/b"] != 1 || w.gh["o/a"] != 1 {
		t.Fatalf("mergers %v, apps %v", w.mergers, w.gh)
	}
}

// fakePublishMetrics records what a publish re-derives.
type fakePublishMetrics struct {
	repos         []string
	routines      map[string][]string
	routinePaused map[string]bool
	people        bool
	budgets       map[string]float64
	holdouts      []string
	cleared       []string
	wireErrs      []string
}

func (m *fakePublishMetrics) SetRoutines(byRepo map[string][]string) {
	m.routines = maps.Clone(byRepo)
}

func (m *fakePublishMetrics) RoutinePaused(_ context.Context, repository, routine string, paused bool) {
	if m.routinePaused == nil {
		m.routinePaused = map[string]bool{}
	}
	m.routinePaused[repository+"/"+routine] = paused
}

func (m *fakePublishMetrics) ClassWithHoldout(_ context.Context, repo, class string) {
	m.cleared = append(m.cleared, repo+"/"+class)
}
func (m *fakePublishMetrics) ConfigWireError(_ context.Context, repo string) {
	m.wireErrs = append(m.wireErrs, repo)
}

func (m *fakePublishMetrics) ListRepositories(names ...string) { m.repos = slices.Clone(names) }
func (m *fakePublishMetrics) ChargePeople(on bool)             { m.people = on }
func (m *fakePublishMetrics) RunBudgetUSD(_ context.Context, tier string, usd float64) {
	m.budgets[tier] = usd
}
func (m *fakePublishMetrics) ClassWithoutHoldout(_ context.Context, repo, class string) {
	m.holdouts = append(m.holdouts, repo+"/"+class)
}

type fakePollers struct {
	synced [][]string
	panics bool
}

func (p *fakePollers) Sync(repos []string) {
	if p.panics {
		panic("poller wiring bug")
	}
	p.synced = append(p.synced, slices.Clone(repos))
}

func newWiring(conns *repoConns, p *fakePollers, m *fakePublishMetrics, logs *bytes.Buffer, kicks *int) *wiring {
	return &wiring{log: slog.New(slog.NewTextHandler(logs, nil)), conns: conns, pollers: p, m: m, kick: func() { *kicks++ }}
}

// D12: a publish re-wires the repositories, re-syncs the pollers and the repository list, and
// re-derives the startup's gauges: per-person charging, each tier's run budget (0 for a tier the
// publish removed), and a live class without holdoutChecks. A failure is logged, never fatal.
func TestOnPublishRederivesWhatTheStartupDerived(t *testing.T) {
	w := newFakeWiring()
	conns := w.conns()
	prev := repos("o/a", "o/gone")
	prev.Repositories[0].Classes = map[string]config.Class{"fixed": {Live: true}, "off": {Live: true}}
	prev.Repositories[1].Classes = map[string]config.Class{"docs": {Live: true}}
	prev.Tiers = map[string]config.Tier{"standard": {RunUSD: 2.55}, "gone": {RunUSD: 1}}
	if err := conns.sync(t.Context(), prev); err != nil {
		t.Fatal(err)
	}
	next := repos("o/a", "o/bad", "o/b")
	next.Tiers = map[string]config.Tier{"standard": {RunUSD: 3}, "free": {}}
	next.Budgets.PerPerson.Enabled = true
	next.Repositories[0].Classes = map[string]config.Class{"fixed": {Live: true, HoldoutChecks: []string{"e2e"}}, "off": {}}
	next.Repositories[2].Classes = map[string]config.Class{"docs": {Live: true}}
	next.Warnings = []string{"a sentence"}
	w.refuse["o/bad"] = true
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	p := &fakePollers{}
	var logs bytes.Buffer
	kicks := 0
	onPublish(t.Context(), newWiring(conns, p, m, &logs, &kicks))(prev, next)

	want := []string{"o/a", "o/b"}
	if !slices.Equal(m.repos, want) || len(p.synced) != 1 || !slices.Equal(p.synced[0], want) {
		t.Fatalf("listed %v, pollers %v, want %v", m.repos, p.synced, want)
	}
	if !m.people {
		t.Fatal("per-person charging not re-derived")
	}
	if wantB := map[string]float64{"standard": 3, "gone": 0}; !maps.Equal(m.budgets, wantB) {
		t.Fatalf("run budgets %v, want %v", m.budgets, wantB)
	}
	if !slices.Equal(m.holdouts, []string{"o/b/docs"}) {
		t.Fatalf("holdout gauge %v", m.holdouts)
	}
	// M1: a class the publish made stale reads 0, recorded while the old list still names it. A
	// removed repository's repository_owned keeps its last value (fakePublishMetrics has no setter).
	if want := []string{"o/a/fixed", "o/a/off", "o/gone/docs"}; !slices.Equal(m.cleared, want) {
		t.Fatalf("holdout gauges cleared %v, want %v", m.cleared, want)
	}
	if kicks != 1 {
		t.Fatalf("the fence was kicked %d times, want once", kicks)
	}
	for _, s := range []string{"level=ERROR", "o/bad", "a sentence"} {
		if !strings.Contains(logs.String(), s) {
			t.Errorf("log lacks %q:\n%s", s, logs.String())
		}
	}
}

// I1: a served repository whose merger reconnect fails transiently keeps its connections and
// stays served; the failure is counted, and a retry reconnects it once GitHub answers.
func TestARepositoryKeepsItsConnectionsWhenAReconnectFails(t *testing.T) {
	w := newFakeWiring()
	conns := w.conns()
	cfg := repos("o/a", "o/b")
	if err := conns.sync(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	old, _ := conns.get("o/a")
	if ran, err := conns.retry(t.Context(), func() *config.Config { return cfg }); ran || err != nil {
		t.Fatalf("a retry with nothing pending ran: %v %v", ran, err)
	}
	live := repos("o/a", "o/b")
	live.Repositories[1].Classes = map[string]config.Class{"docs": {Live: true}} // every merger's scope moves
	w.flaky["o/a"] = true
	if err := conns.sync(t.Context(), live); err == nil || !strings.Contains(err.Error(), "o/a") {
		t.Fatalf("err = %v", err)
	}
	if !slices.Equal(conns.names(), []string{"o/a", "o/b"}) {
		t.Fatalf("names %v: a transient failure dropped a served repository", conns.names())
	}
	if kept, _ := conns.get("o/a"); kept.gh != old.gh || kept.merger != old.merger {
		t.Fatal("the served repository lost its connections")
	}
	if !slices.Equal(w.failed, []string{"o/a"}) {
		t.Fatalf("failed %v", w.failed)
	}
	delete(w.flaky, "o/a")
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	var logs bytes.Buffer
	kicks := 0
	newWiring(conns, &fakePollers{}, m, &logs, &kicks).retry(t.Context(), func() *config.Config { return live })
	if w.mergers["o/a"] != 3 || !strings.Contains(logs.String(), "every repository is wired") {
		t.Fatalf("mergers %v, log %s", w.mergers, logs.String())
	}
	if rc, _ := conns.get("o/a"); rc.scope != mergerScopeFor(live, "o/a") {
		t.Fatal("the retry did not reconnect the merger at its new scope")
	}
	if ran, _ := conns.retry(t.Context(), func() *config.Config { return live }); ran {
		t.Fatal("a retry ran with nothing pending")
	}
}

// A merger key a class needs and the pod does not mount leaves the repository out, served or not.
func TestAMissingMergerKeyLeavesAServedRepositoryOut(t *testing.T) {
	c := newRepoConns(slog.New(slog.DiscardHandler))
	c.connectGH = func(context.Context, *config.Config, string) (*forge.GitHub, error) { return &forge.GitHub{}, nil }
	missing := filepath.Join(t.TempDir(), "app_id")
	cfg := repos("o/a")
	cfg.GitHub = config.GitHub{MergerAppIDFile: missing, MergerKeyFile: missing}
	if err := c.sync(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	next := repos("o/a")
	next.GitHub = cfg.GitHub
	next.Repositories[0].Classes = map[string]config.Class{"docs": {Shadow: true}}
	if err := c.sync(t.Context(), next); !errors.Is(err, errMergerKeyMissing) {
		t.Fatalf("err = %v", err)
	}
	if len(c.names()) != 0 {
		t.Fatalf("served %v without the merger key its class needs", c.names())
	}
}

// M4: in demo mode one App installation serves one account, so a repository of another owner
// than the first is never wired.
func TestTheDemoRefusesARepositoryOfAnotherOwner(t *testing.T) {
	c := newRepoConns(slog.New(slog.DiscardHandler))
	cfg := repos("o/a", "x/b")
	cfg.Demo = true
	if _, err := c.connectGH(t.Context(), cfg, "x/b"); err == nil || !strings.Contains(err.Error(), "different owners") {
		t.Fatalf("err = %v", err)
	}
}

// M5: a panic in a subscriber is logged and counted, never a crash.
func TestOnPublishRecoversAPanic(t *testing.T) {
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	var logs bytes.Buffer
	kicks := 0
	onPublish(t.Context(), newWiring(newFakeWiring().conns(), &fakePollers{panics: true}, m, &logs, &kicks))(repos("o/a"), repos("o/a"))
	if !slices.Equal(m.wireErrs, []string{"*"}) || !strings.Contains(logs.String(), "panicked") {
		t.Fatalf("wire errors %v, log %s", m.wireErrs, logs.String())
	}
}

// Plan 3's Connected condition reads each repository's last wiring error: set by a failed sync,
// cleared by one that wires it, and none for a repository that wired or was dropped.
func TestWireErrIsPerRepositoryAndClearedOnSuccess(t *testing.T) {
	w := newFakeWiring()
	conns := w.conns()
	w.refuse["o/bad"] = true
	cfg := repos("o/a", "o/bad")
	if err := conns.sync(t.Context(), cfg); err == nil {
		t.Fatal("o/bad must fail")
	}
	if conns.wireErr("o/a") != nil || conns.wireErr("O/BAD") == nil {
		t.Fatalf("o/a %v, o/bad %v", conns.wireErr("o/a"), conns.wireErr("o/bad"))
	}
	delete(w.refuse, "o/bad")
	if ran, err := conns.retry(t.Context(), func() *config.Config { return cfg }); !ran || err != nil {
		t.Fatalf("retry %v %v", ran, err)
	}
	if conns.wireErr("o/bad") != nil {
		t.Fatalf("a wired repository keeps its error: %v", conns.wireErr("o/bad"))
	}
	w.refuse["o/gone"] = true
	if err := conns.sync(t.Context(), repos("o/a", "o/gone")); err == nil {
		t.Fatal("o/gone must fail")
	}
	if err := conns.sync(t.Context(), repos("o/a")); err != nil {
		t.Fatal(err)
	}
	if conns.wireErr("o/gone") != nil {
		t.Fatal("a dropped repository keeps its error")
	}
	if ran, _ := conns.retry(t.Context(), func() *config.Config { return repos("o/a") }); ran {
		t.Fatal("a retry ran with nothing pending")
	}
}

// orderedPollers blocks the first Sync until released, so a test can interleave two served() calls.
type orderedPollers struct {
	mu      sync.Mutex
	synced  [][]string
	entered chan struct{}
	release chan struct{}
	first   bool
}

func (p *orderedPollers) Sync(repos []string) {
	p.mu.Lock()
	block := !p.first
	p.first = true
	p.mu.Unlock()
	if block {
		close(p.entered)
		<-p.release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.synced = append(p.synced, slices.Clone(repos))
}

// A retry's served() that read the set before a publish changed it must not apply that stale set
// after the publish's: names are read and applied under one lock, so the last applied is the latest.
func TestServedNeverAppliesAStaleSetAfterAPublish(t *testing.T) {
	w := newFakeWiring()
	conns := w.conns()
	if err := conns.sync(t.Context(), repos("o/a")); err != nil {
		t.Fatal(err)
	}
	p := &orderedPollers{entered: make(chan struct{}), release: make(chan struct{})}
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	wr := &wiring{log: slog.New(slog.DiscardHandler), conns: conns, pollers: p, m: m}
	done := make(chan struct{})
	go func() { defer close(done); wr.served() }() // the retry: reads ["o/a"], then blocks applying it
	<-p.entered
	if err := conns.sync(t.Context(), repos("o/a", "o/b")); err != nil {
		t.Fatal(err)
	}
	second := make(chan struct{})
	go func() { defer close(second); wr.served() }() // the publish's
	// Unlocked, the publish's applies its set now; locked, it waits for the retry's. Give it the
	// chance either way, so the stale order shows every time it is possible.
	for deadline := time.Now().Add(200 * time.Millisecond); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		p.mu.Lock()
		n := len(p.synced)
		p.mu.Unlock()
		if n > 0 {
			break
		}
	}
	close(p.release)
	<-done
	<-second
	p.mu.Lock()
	defer p.mu.Unlock()
	if last := p.synced[len(p.synced)-1]; !slices.Equal(last, []string{"o/a", "o/b"}) {
		t.Fatalf("the pollers end on %v, a stale set: %v", last, p.synced)
	}
}

// #447: at startup a repository the App cannot reach is that repository's refusal. The factory
// starts, serves the others, and the periodic retry wires it once the App is installed.
func TestStartupWireServesTheReachableRepositories(t *testing.T) {
	w := newFakeWiring()
	conns := w.conns()
	w.refuse["o/bad"] = true
	cfg := repos("o/a", "o/bad", "o/c")
	var logs bytes.Buffer
	startupWire(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), conns, cfg)
	if !slices.Equal(conns.names(), []string{"o/a", "o/c"}) {
		t.Fatalf("served %v", conns.names())
	}
	if conns.wireErr("o/bad") == nil || !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "o/bad") {
		t.Fatalf("wire error %v, log %s", conns.wireErr("o/bad"), logs.String())
	}
	delete(w.refuse, "o/bad")
	if ran, err := conns.retry(t.Context(), func() *config.Config { return cfg }); !ran || err != nil {
		t.Fatalf("retry %v %v", ran, err)
	}
	if !slices.Equal(conns.names(), []string{"o/a", "o/bad", "o/c"}) {
		t.Fatalf("served after the App is installed %v", conns.names())
	}
}

func TestRoutinesByRepoAndOnPublish(t *testing.T) {
	cfg := repos("Acme/App", "Acme/Empty")
	cfg.Repositories[0].Routines = []config.RoutineBinding{
		{Name: "disabled-routine", Mode: config.RoutineModeDisabled, Cron: "0 * * * *"},
		{Name: "dead-code", Mode: config.RoutineModePR, Cron: "0 * * * *"},
	}
	cfg.Repositories[0].ResolvedRoutines = map[string]config.ResolvedRoutine{
		"dead-code": {Name: "dead-code"},
		"doc-drift": {Name: "doc-drift"},
	}
	got := routinesByRepo(cfg)
	want := map[string][]string{
		"acme/app": {"dead-code", "disabled-routine", "doc-drift"},
	}
	if len(got) != 1 || !slices.Equal(got["acme/app"], want["acme/app"]) {
		t.Fatalf("routinesByRepo = %v, want %v", got, want)
	}
	if _, ok := got["acme/empty"]; ok {
		t.Fatalf("expected repo without routines to be omitted: %v", got)
	}

	w := newFakeWiring()
	conns := w.conns()
	prev := repos("Acme/App")
	if err := conns.sync(t.Context(), prev); err != nil {
		t.Fatal(err)
	}
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	var logs bytes.Buffer
	kicks := 0
	onPublish(t.Context(), newWiring(conns, &fakePollers{}, m, &logs, &kicks))(prev, cfg)
	if !slices.Equal(m.routines["acme/app"], want["acme/app"]) {
		t.Fatalf("onPublish routines = %v, want %v", m.routines, want)
	}
}

func TestRoutineSchedulerAndReconcilerWiring(t *testing.T) {
	m, err := fmetrics.New(nil, nil, "agent-system", func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	cached := fake.NewClientBuilder().Build()
	apiReader := fake.NewClientBuilder().Build()
	ledgers := fake.NewClientBuilder().Build()
	log := slog.New(slog.DiscardHandler)
	live := config.NewLive(&config.Config{})

	sched := newRoutineScheduler(nil, cached, apiReader, ledgers, "agent-system", live, func(string) bool { return true }, func(context.Context) bool { return false }, m, log)
	if sched.Client != cached {
		t.Fatal("Scheduler.Client mismatch")
	}
	if sched.APIReader != apiReader {
		t.Fatal("Scheduler.APIReader must be the uncached APIReader")
	}
	if sched.Ledger != ledgers {
		t.Fatal("Scheduler.Ledger must be the uncached ledgers client")
	}
	st, ok := sched.State.(*upkeep.StateStore)
	if !ok || st == nil {
		t.Fatalf("Scheduler.State = %T, want *upkeep.StateStore", sched.State)
	}
	if st.Client != ledgers || st.Reader != ledgers || st.Namespace != "agent-system" {
		t.Fatalf("StateStore must use uncached ledgers client: %+v", st)
	}
	if sched.RoutineMetrics != intake.RoutineSkipMetrics(m) {
		t.Fatal("Scheduler.RoutineMetrics must be wired to *fmetrics.Set")
	}
	if sched.Nonce == nil || sched.Nonce() == "" {
		t.Fatal("Scheduler.Nonce must be wired")
	}

	rec := &reconciler.Reconciler{Metrics: m, RoutineMetrics: m}
	if rec.RoutineMetrics == nil {
		t.Fatal("Reconciler.RoutineMetrics must accept *fmetrics.Set")
	}
}

func TestRoutineTriggerSentinelMapping(t *testing.T) {
	wantPairs := []struct {
		intakeErr error
		apiErr    error
	}{
		{intake.ErrKillSwitch, api.ErrRoutineKillSwitch},
		{intake.ErrRepoNotFound, api.ErrRoutineRepoNotFound},
		{intake.ErrRoutineNotFound, api.ErrRoutineNotFound},
		{intake.ErrRepoNotOwned, api.ErrRoutineRepoNotOwned},
		{intake.ErrRoutineDisabled, api.ErrRoutineDisabled},
		{intake.ErrInvalidMode, api.ErrRoutineInvalidMode},
		{intake.ErrModeWidening, api.ErrRoutineModeWidening},
		{intake.ErrInvalidIdempotencyKey, api.ErrRoutineBadIdempotencyKey},
		{intake.ErrIdempotencyConflict, api.ErrRoutineIdempotencyConflict},
		{intake.ErrOpenCap, api.ErrRoutineOpenCap},
		{intake.ErrBudgetExhausted, api.ErrRoutineBudgetExhausted},
		{intake.ErrProbeEmpty, api.ErrRoutineProbeEmpty},
		{intake.ErrProbeRefused, api.ErrRoutineProbeRefused},
		{intake.ErrPromptInvalid, api.ErrRoutinePromptInvalid},
		{intake.ErrSkillMissing, api.ErrRoutineSkillMissing},
		{intake.ErrSkillInvalid, api.ErrRoutineSkillInvalid},
	}
	if len(routineErrorMap) != len(wantPairs) {
		t.Fatalf("routineErrorMap has %d entries, want %d", len(routineErrorMap), len(wantPairs))
	}
	for _, tc := range wantPairs {
		got := mapRoutineTriggerError(errors.Join(tc.intakeErr))
		if !errors.Is(got, tc.apiErr) {
			t.Fatalf("mapRoutineTriggerError(%v) = %v, want %v", tc.intakeErr, got, tc.apiErr)
		}
	}
	other := errors.New("unexpected")
	if got := mapRoutineTriggerError(other); !errors.Is(got, other) {
		t.Fatalf("non-sentinel error altered: %v", got)
	}
}

func TestSyncRoutinePausedOnPublishAndStartup(t *testing.T) {
	sch := runtime.NewScheme()
	_ = corev1.AddToScheme(sch)
	ledgers := fake.NewClientBuilder().WithScheme(sch).Build()
	st := &upkeep.StateStore{Client: ledgers, Reader: ledgers, Namespace: "agent-system", Now: time.Now}
	if err := st.SetPaused(t.Context(), "acme/app", "op-paused", true, "manual", "github:alice"); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Repositories: []config.Repository{{
			Name: "acme/app",
			Routines: []config.RoutineBinding{
				{Name: "disabled-paused", Mode: config.RoutineModeDisabled, Paused: true},
			},
			ResolvedRoutines: map[string]config.ResolvedRoutine{
				"decl-paused": {Name: "decl-paused", Mode: config.RoutineModePR, Paused: true},
				"op-paused":   {Name: "op-paused", Mode: config.RoutineModePR},
				"active":      {Name: "active", Mode: config.RoutineModePR},
			},
		}},
	}
	m := &fakePublishMetrics{budgets: map[string]float64{}}
	syncRoutinePaused(t.Context(), cfg, st, m)
	if !m.routinePaused["acme/app/decl-paused"] || !m.routinePaused["acme/app/op-paused"] ||
		!m.routinePaused["acme/app/disabled-paused"] || m.routinePaused["acme/app/active"] {
		t.Fatalf("syncRoutinePaused = %+v", m.routinePaused)
	}

	// Verify onPublish calls syncRoutinePaused with wiring.routineState.
	w := newFakeWiring()
	conns := w.conns()
	prev := &config.Config{}
	m2 := &fakePublishMetrics{budgets: map[string]float64{}}
	var logs bytes.Buffer
	kicks := 0
	wr := newWiring(conns, &fakePollers{}, m2, &logs, &kicks)
	wr.routineState = st
	onPublish(t.Context(), wr)(prev, cfg)
	if !m2.routinePaused["acme/app/decl-paused"] || !m2.routinePaused["acme/app/op-paused"] || m2.routinePaused["acme/app/active"] {
		t.Fatalf("onPublish routinePaused = %+v", m2.routinePaused)
	}
}

func TestRepoConnsWriteGitPrefersMergerAndFallsBackToFactory(t *testing.T) {
	factoryGH := &forge.GitHub{}
	mergerGH := &forge.GitHub{}
	var typedNilGH *forge.GitHub

	c := &repoConns{
		by: map[string]repoConn{
			"o/separate":  {gh: factoryGH, merger: mergerGH},
			"o/absent":    {gh: factoryGH, merger: forge.Absent{}},
			"o/nilmerger": {gh: factoryGH, merger: nil},
			"o/typednil":  {gh: factoryGH, merger: typedNilGH},
			"o/empty":     {gh: nil, merger: forge.Absent{}},
		},
	}

	got, ok := c.writeGit("O/Separate")
	if !ok || got != mergerGH {
		t.Fatalf("separate merger: got (%p, %v), want merger (%p, true)", got, ok, mergerGH)
	}
	for _, repo := range []string{"o/absent", "o/nilmerger", "o/typednil"} {
		got, ok := c.writeGit(repo)
		if !ok || got != factoryGH {
			t.Fatalf("%s: got (%p, %v), want factory fallback (%p, true)", repo, got, ok, factoryGH)
		}
	}
	if got, ok := c.writeGit("o/empty"); ok || got != nil {
		t.Fatalf("empty conn: got (%v, %v), want (nil, false)", got, ok)
	}
	if got, ok := c.writeGit("o/unknown"); ok || got != nil {
		t.Fatalf("unknown repo: got (%v, %v), want (nil, false)", got, ok)
	}
}

// RP1: a Repository whose promotions changed kicks the recognizer on every replica, so a follower
// lifts a recognised promotion without waiting for a pass; any other change does not.
func TestPromotionKicksHearOnlyAPromotionsChange(t *testing.T) {
	repo := func(state string) *factoryv1.Repository {
		r := &factoryv1.Repository{}
		r.Status.Authority = "repository"
		if state != "" {
			r.Status.Promotions = []factoryv1.PromotionIntent{{Class: "docs-links", State: state, PullRequest: 93}}
		}
		return r
	}
	moved := repo(factoryv1.PromotionOpen)
	moved.Generation, moved.ResourceVersion = 2, "7"
	for _, tc := range []struct {
		name       string
		prev, next any
		kicks      bool
	}{
		{"an intent recognized", repo(factoryv1.PromotionOpen), repo(factoryv1.PromotionRecognized), true},
		{"an intent written", repo(""), repo(factoryv1.PromotionOpen), true},
		{"an intent dropped", repo(factoryv1.PromotionOpen), repo(""), true},
		{"the same promotions", repo(factoryv1.PromotionOpen), moved, false},
		{"not a Repository", &corev1.ConfigMap{}, &corev1.ConfigMap{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kicks := 0
			promotionKicks(func() { kicks++ }).OnUpdate(tc.prev, tc.next)
			if (kicks == 1) != tc.kicks {
				t.Fatalf("kicks %d, want kick %v", kicks, tc.kicks)
			}
		})
	}
	kicks := 0
	h := promotionKicks(func() { kicks++ })
	h.OnAdd(repo(factoryv1.PromotionRecognized), true)
	h.OnAdd(repo(""), true)
	if kicks != 1 {
		t.Fatalf("adds kicked %d times, want once, for the Repository holding promotions", kicks)
	}
	h.OnDelete(repo(factoryv1.PromotionRecognized))
	h.OnDelete(toolscache.DeletedFinalStateUnknown{Obj: repo(factoryv1.PromotionOpen)})
	if kicks != 1 {
		t.Fatal("a deleted Repository kicked: its intents went with it")
	}
}

// watchPromotions hangs promotionKicks on the cached Repository informer, and starts no informer
// when the cache was not configured for the kind (the API server does not serve it).
func TestWatchPromotionsUsesTheCachedRepositoryInformer(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := factoryv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	inf := controllertest.NewFakeInformer()
	informers := &informertest.FakeInformers{Scheme: scheme,
		InformersByGVK: map[schema.GroupVersionKind]toolscache.SharedIndexInformer{factoryv1.GroupVersion.WithKind("Repository"): inf}}
	kicks := 0
	if err := watchPromotions(t.Context(), informers, []client.Object{&factoryv1.MergePolicy{}}, func() { kicks++ }); err != nil {
		t.Fatal(err)
	}
	if err := watchPromotions(t.Context(), &informertest.FakeInformers{Error: errors.New("started")}, []client.Object{&factoryv1.Factory{}}, func() { kicks++ }); err != nil {
		t.Fatalf("started an informer the cache was not configured for: %v", err)
	}
	if err := watchPromotions(t.Context(), informers, []client.Object{&factoryv1.MergePolicy{}, &factoryv1.Repository{}}, func() { kicks++ }); err != nil {
		t.Fatal(err)
	}
	prev := &factoryv1.Repository{}
	next := prev.DeepCopy()
	next.Status.Promotions = []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionRecognized, PullRequest: 93}}
	inf.Update(prev, next)
	if kicks != 1 {
		t.Fatalf("kicks %d, want one for the promotions change", kicks)
	}
}

// RP1: the recognizer is a runnable every replica starts (it needs no leader election; it asks
// Leader itself), and building it hooks its kicks into the watcher and the evidence service.
func TestNewRecognizerRunsOnEveryReplica(t *testing.T) {
	w, ev := &mergepolicy.Watch{}, &evidence.Service{}
	leads := false
	var r manager.Runnable = newRecognizer(nil, &statuswriter.Writer{}, w, ev, nil, (&repoConns{}).promotionForge, func() bool { return leads }, slog.New(slog.DiscardHandler))
	le, ok := r.(manager.LeaderElectionRunnable)
	if !ok || le.NeedLeaderElection() {
		t.Fatal("the recognizer would start on the leader only: followers must reapply lifts")
	}
	rec := r.(*promote.Recognizer)
	if rec.Leader == nil || rec.Leader() {
		t.Fatal("Leader does not read the manager's election")
	}
	leads = true
	if !rec.Leader() {
		t.Fatal("Leader does not follow the election")
	}
	if w.OnDemotionChange == nil || ev.OnRead == nil || rec.Evidence == nil || rec.Forge == nil {
		t.Fatalf("kicks or reads not wired: demotion %v, read %v, evidence %v, forge %v", w.OnDemotionChange != nil, ev.OnRead != nil, rec.Evidence != nil, rec.Forge != nil)
	}
	w.OnDemotionChange() // never blocks: both kicks coalesce
	w.OnDemotionChange()
	ev.OnRead("o/r")
}
