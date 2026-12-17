// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/coordinationview"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/envelope"
	fconfig "github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/coordination"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/github"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/roomctrl"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/suspend"
)

func TestRunBrokerRefuses(t *testing.T) {
	dir := t.TempDir()
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		name   string
		args   []string
		getenv func(string) string
		want   string
	}{
		{"an unknown subcommand", []string{"serve-all"}, env(), "unknown subcommand"},
		{"serve without its environment names every missing variable", nil, env(),
			"ROOMS_CONFIG is not set\nROOMS_DATABASE_URL is not set\nPOD_NAMESPACE is not set"},
		{"serve with a config it cannot read", []string{"serve"},
			env("ROOMS_CONFIG", filepath.Join(dir, "absent.yaml"), "ROOMS_DATABASE_URL", "postgres://x", "POD_NAMESPACE", "agent-system"),
			"config"},
		{"retention without a database", []string{"retention"}, env(), "ROOMS_DATABASE_URL is not set"},
		{"intent-samples without a database", []string{"intent-samples"}, env(), "ROOMS_DATABASE_URL is not set"},
		{"intent-samples with no days", []string{"intent-samples", "--days", "0"}, env(), "--days is at least 1"},
		{"intent-samples with an argument", []string{"intent-samples", "extra"}, env(), `unexpected argument "extra"`},
		{"retention with a database that does not answer", []string{"retention"},
			env("ROOMS_DATABASE_URL", "postgres://rooms_retention@127.0.0.1:1/rooms?connect_timeout=1"), "room-broker retention: store: database check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := RunBroker(ctx, slog.New(slog.DiscardHandler), c.args, c.getenv)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("RunBroker = %v, want an error naming %q", err, c.want)
			}
		})
	}
}

// The retention job retries a database it cannot reach, until its wait ends, and names the last
// failure: a new pod's first connections can be refused while the CNI admits its address.
func TestOpenRetrying(t *testing.T) {
	var buf strings.Builder
	start := time.Now()
	_, err := openRetrying(t.Context(), slog.New(slog.NewTextHandler(&buf, nil)),
		"postgres://rooms_retention@127.0.0.1:1/rooms?connect_timeout=1", store.RoleRetention, 6*time.Second)
	if !errors.Is(err, store.ErrUnavailable) {
		t.Fatalf("openRetrying = %v, want store.ErrUnavailable", err)
	}
	if n := strings.Count(buf.String(), "database unavailable, retrying"); n < 1 || time.Since(start) < 5*time.Second {
		t.Fatalf("retried %d times in %s, want at least once over the wait", n, time.Since(start))
	}
}

// A plain database connection is said once and set on rooms_db_tls{role}, never refused: the demo's
// in-cluster hop is plain. An encrypted one says nothing.
func TestWarnPlainDB(t *testing.T) {
	for _, tls := range []bool{false, true} {
		var buf strings.Builder
		log := slog.New(slog.NewTextHandler(&buf, nil))
		var got []string
		warnPlainDB(log, store.Server{User: "rooms_broker", TLS: tls}, func(role string, on bool) { got = append(got, fmt.Sprint(role, on)) })
		if want := fmt.Sprint("rooms_broker", tls); len(got) != 1 || got[0] != want {
			t.Fatalf("tls %v: gauge set %v, want once to %q", tls, got, want)
		}
		if n := strings.Count(buf.String(), "not encrypted"); n != map[bool]int{false: 1, true: 0}[tls] {
			t.Fatalf("tls %v: warned %d times:\n%s", tls, n, buf.String())
		}
	}
	// the retention job has no metrics: it logs only
	var buf strings.Builder
	warnPlainDB(slog.New(slog.NewTextHandler(&buf, nil)), store.Server{User: "rooms_retention"}, nil)
	if !strings.Contains(buf.String(), "role=rooms_retention") {
		t.Fatalf("no warning for the retention job: %s", buf.String())
	}
}

func TestRunBrokerMigrateEnvironment(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		name   string
		args   []string
		getenv func(string) string
		want   string
	}{
		// The owner's DSN only: a broker DSN present is not a migration credential.
		{"migrate without a migration database", []string{"migrate"},
			env("ROOMS_DATABASE_URL", "postgres://rooms_broker@127.0.0.1:1/rooms"), "ROOMS_MIGRATION_DATABASE_URL is not set"},
		{"migrate with a database that does not answer", []string{"migrate"},
			env("ROOMS_MIGRATION_DATABASE_URL", "postgres://rooms_owner@127.0.0.1:1/rooms?connect_timeout=1"),
			"room-broker migrate:"},
		{"the unknown-subcommand help lists migrate", []string{"serve-all"}, env(),
			"serve, retention, migrate"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := RunBroker(ctx, slog.New(slog.DiscardHandler), c.args, c.getenv)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("RunBroker = %v, want an error naming %q", err, c.want)
			}
		})
	}
}

type fakeAppends struct {
	ev  envelope.Event
	dup bool
	err error
}

func (f fakeAppends) Append(context.Context, envelope.Draft) (envelope.Event, bool, error) {
	return f.ev, f.dup, f.err
}

func (f fakeAppends) AppendAsBridge(context.Context, string, envelope.Draft) (envelope.Event, bool, error) {
	return f.ev, f.dup, f.err
}

func scrape(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	return rec.Body.String()
}

// RoomLogAppendErrors pages on a failing database, never on an append refused
// for what it is; maku_rooms_events_appended_total counts every new event, whoever wrote it.
func TestMeteredLog(t *testing.T) {
	valid := envelope.Draft{RoomID: "3kq7x2ma", Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"},
		Type: envelope.StateChanged, Origin: envelope.OriginBroker, OriginClient: "broker:room", OriginSeq: 1,
		Payload: []byte(`{"kind":"room_phase"}`)}
	stored := envelope.Event{Type: envelope.Message, Origin: envelope.OriginHarness, Redactions: []string{"jwt", "github-pat"}}
	wrapped := func(err error) error { return fmt.Errorf("store: append to room 3kq7x2ma: %w", err) }
	for _, c := range []struct {
		name   string
		draft  envelope.Draft
		fake   fakeAppends
		want   []string
		absent []string
	}{
		{"a new event is counted with its redactions", valid, fakeAppends{ev: stored},
			[]string{`maku_rooms_events_appended_total{origin="harness",type="message"} 1`, `maku_rooms_redactions_total{rule="jwt"} 1`,
				`maku_rooms_redactions_total{rule="github-pat"} 1`, `maku_rooms_append_seconds_count 1`},
			[]string{"maku_rooms_append_errors_total"}},
		{"a replayed key is not a new event", valid, fakeAppends{ev: stored, dup: true},
			[]string{`maku_rooms_append_seconds_count 1`}, []string{"maku_rooms_events_appended_total", "maku_rooms_redactions_total"}},
		{"a failing database is an append error", valid, fakeAppends{err: wrapped(errors.New("conn reset"))},
			[]string{`maku_rooms_append_errors_total 1`, `maku_rooms_append_seconds_count 1`}, []string{"maku_rooms_events_appended_total"}},
		{"a database timeout is an append error", valid, fakeAppends{err: wrapped(context.DeadlineExceeded)},
			[]string{`maku_rooms_append_errors_total 1`}, nil},
		{"a missing room is not", valid, fakeAppends{err: wrapped(store.ErrNoRoom)}, nil, []string{"maku_rooms_append_errors_total"}},
		{"a sealed room is not", valid, fakeAppends{err: wrapped(store.ErrSealed)}, nil, []string{"maku_rooms_append_errors_total"}},
		{"a lost lease is not", valid, fakeAppends{err: wrapped(store.ErrLeaseLost)}, nil, []string{"maku_rooms_append_errors_total"}},
		{"a value PostgreSQL refuses is not", valid, fakeAppends{err: wrapped(&pgconn.PgError{Code: "22P05"})}, nil,
			[]string{"maku_rooms_append_errors_total"}},
		{"a caller that went away is not", valid, fakeAppends{err: wrapped(context.Canceled)}, nil, []string{"maku_rooms_append_errors_total"}},
		{"an invalid draft is not", envelope.Draft{RoomID: "3kq7x2ma"}, fakeAppends{err: errors.New("the actor is stamped by the broker")},
			nil, []string{"maku_rooms_append_errors_total"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			m, err := metrics.New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			l := &meteredLog{appends: c.fake, m: m, now: time.Now}
			for i, appendOnce := range []func() error{
				func() error { _, _, err := l.Append(t.Context(), c.draft); return err },
				func() error { _, _, err := l.AppendAsBridge(t.Context(), "7f3cq2xz", c.draft); return err },
			} {
				if err := appendOnce(); !errors.Is(err, c.fake.err) {
					t.Fatalf("append %d returned %v, want the store's %v", i, err, c.fake.err)
				}
			}
			// Both writes count the same way: each want line holds once per write.
			body := scrape(t, exp.Handler())
			for _, w := range c.want {
				w = strings.Replace(w, "} 1", "} 2", 1)
				w = strings.Replace(w, "_count 1", "_count 2", 1)
				w = strings.Replace(w, "_total 1", "_total 2", 1)
				if !strings.Contains(body, w+"\n") {
					t.Errorf("missing %s", w)
				}
			}
			for _, a := range c.absent {
				if strings.Contains(body, a+" ") || strings.Contains(body, a+"{") {
					t.Errorf("exposes %s", a)
				}
			}
			if t.Failed() {
				t.Log(body)
			}
		})
	}
}

// Ruling AP: nothing scrapes a sandbox, so the broker counts the stalls and stubs
// its bridges tell the rooms, as it appends them. Labels stay bounded: the
// harness's own error codes and kinds are not counted.
func TestBridgeSignals(t *testing.T) {
	state := func(fields string) json.RawMessage { return json.RawMessage(`{"kind":` + fields + `}`) }
	for _, c := range []struct {
		name    string
		typ     envelope.Type
		origin  envelope.Origin
		payload json.RawMessage
		want    string // "" means neither counter moves
	}{
		{"a stall notice counts its code", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_error","code":"cursor_lost","detail":"the bridge cannot read past this point"`),
			`maku_rooms_bridge_harness_stalls_total{reason="cursor_lost"} 1`},
		{"every stall reason", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_error","code":"next_page_unreadable"`), `maku_rooms_bridge_harness_stalls_total{reason="next_page_unreadable"} 1`},
		{"the harness's own error is not a stall", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_error","code":"LLMRateLimit","detail":"429"`), ""},
		{"a refused item's stub", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_event","harnessKind":"refused","detail":"message","bytes":12,"reason":"bad_payload"`),
			`maku_rooms_bridge_items_stubbed_total{reason="refused"} 1`},
		{"an oversize item's stub", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_event","harnessKind":"oversize","detail":"message","bytes":3000000`),
			`maku_rooms_bridge_items_stubbed_total{reason="oversize"} 1`},
		{"an oversize tool result, stubbed by the bridge or the store", envelope.ToolResult, envelope.OriginHarness,
			json.RawMessage(`{"oversize":true,"bytes":70000,"type":"tool_result"}`), `maku_rooms_bridge_items_stubbed_total{reason="oversize"} 1`},
		// S1 review I-4: each stub says why, in a bounded set of reasons.
		{"the broker's stub for a value the store rejected", envelope.Message, envelope.OriginHarness,
			json.RawMessage(`{"reason":"invalid_value","refused":true,"type":"message"}`), `maku_rooms_bridge_items_stubbed_total{reason="invalid_value"} 1`},
		{"the broker's stub for keys that collide once redacted", envelope.ToolResult, envelope.OriginHarness,
			json.RawMessage(`{"reason":"key_collision","refused":true,"type":"tool_result"}`), `maku_rooms_bridge_items_stubbed_total{reason="key_collision"} 1`},
		{"a stub with a reason outside the set is not counted", envelope.Message, envelope.OriginHarness,
			json.RawMessage(`{"reason":"whatever","refused":true,"type":"message"}`), ""},
		{"an unknown harness kind is not a stub", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_event","harnessKind":"CondensationEvent"`), ""},
		{"a malformed harness event is not a stub", envelope.StateChanged, envelope.OriginHarness,
			state(`"harness_event","harnessKind":"malformed"`), ""},
		{"only bridges' events count", envelope.StateChanged, envelope.OriginBroker,
			state(`"harness_error","code":"cursor_lost"`), ""},
		{"an ordinary event", envelope.Message, envelope.OriginHarness,
			json.RawMessage(`{"kind":"chat","text":"\"oversize\":true","delivery":"none"}`), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			m, err := metrics.New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			ev := envelope.Event{Type: c.typ, Origin: c.origin, Payload: c.payload}
			l := &meteredLog{appends: fakeAppends{ev: ev}, m: m, now: time.Now}
			if _, _, err := l.AppendAsBridge(t.Context(), "7f3cq2xz", envelope.Draft{}); err != nil {
				t.Fatal(err)
			}
			// A replay of the same key is not a second stall.
			l.appends = fakeAppends{ev: ev, dup: true}
			if _, _, err := l.AppendAsBridge(t.Context(), "7f3cq2xz", envelope.Draft{}); err != nil {
				t.Fatal(err)
			}
			body := scrape(t, exp.Handler())
			for _, name := range []string{"maku_rooms_bridge_harness_stalls_total", "maku_rooms_bridge_items_stubbed_total"} {
				if (c.want == "" || !strings.HasPrefix(c.want, name)) && strings.Contains(body, name+"{") {
					t.Errorf("counts %s:\n%s", name, body)
				}
			}
			if c.want != "" && !strings.Contains(body, c.want+"\n") {
				t.Errorf("missing %s:\n%s", c.want, body)
			}
		})
	}
}

// A bridge's harness_status names the effort its run told: the broker records it for
// maku_rooms_run_info. A model in it is never a label: the claim's, from the watch, is. The watch here
// knows the run as live with the model agent-default.
func TestRunInfoFromTheRoom(t *testing.T) {
	for _, c := range []struct {
		name    string
		origin  envelope.Origin
		payload string
		want    string // "" means no series
	}{
		{"a harness_status with an effort", envelope.OriginHarness,
			`{"kind":"harness_status","status":"running","previous":"","effort":"high"}`,
			`maku_rooms_run_info{effort="high",model="agent-default",run="7f3cq2xz"} 1`},
		{"a model the harness names is not the label", envelope.OriginHarness,
			`{"kind":"harness_status","status":"running","model":"forged","effort":"low"}`,
			`maku_rooms_run_info{effort="low",model="agent-default",run="7f3cq2xz"} 1`},
		{"an older harness tells no effort", envelope.OriginHarness, `{"kind":"harness_status","status":"running","previous":""}`, ""},
		{"an effort outside the set is never a label", envelope.OriginHarness,
			`{"kind":"harness_status","status":"running","effort":"turbo"}`, ""},
		{"another kind", envelope.OriginHarness, `{"kind":"harness_error","code":"x","effort":"high"}`, ""},
		{"only bridges' events count", envelope.OriginBroker, `{"kind":"harness_status","status":"running","effort":"high"}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			m, err := metrics.New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			m.TrackRuns(func(string) (string, bool) { return "agent-default", true })
			ev := envelope.Event{Type: envelope.StateChanged, Origin: c.origin, RunID: "7f3cq2xz", Payload: json.RawMessage(c.payload)}
			l := &meteredLog{appends: fakeAppends{ev: ev}, m: m, now: time.Now}
			if _, _, err := l.AppendAsBridge(t.Context(), "7f3cq2xz", envelope.Draft{}); err != nil {
				t.Fatal(err)
			}
			body := scrape(t, exp.Handler())
			if c.want == "" && strings.Contains(body, "maku_rooms_run_info{") {
				t.Errorf("a series from %s:\n%s", c.payload, body)
			}
			if c.want != "" && !strings.Contains(body, c.want+"\n") {
				t.Errorf("missing %s:\n%s", c.want, body)
			}
		})
	}
}

func TestLeader(t *testing.T) {
	for _, c := range []struct {
		name   string
		synced bool
		ticks  int
		sweeps int
		replay int
	}{
		{"it replays once and sweeps at once and on every tick", true, 2, 3, 1},
		{"it waits for the watch: an unsynced one is never swept", false, 0, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var active atomic.Bool
			var mu sync.Mutex
			var replays, sweeps int
			var activeWhile []bool
			swept := make(chan struct{}, 10)
			tick := make(chan time.Time)
			l := &leader{active: &active, every: time.Hour,
				// Review M5: marked leader before the wait, so what the informer
				// delivers during the sync is appended by its callback.
				synced: func(context.Context) bool {
					mu.Lock()
					defer mu.Unlock()
					activeWhile = append(activeWhile, active.Load())
					return c.synced
				},
				replay: func(context.Context) {
					mu.Lock()
					defer mu.Unlock()
					replays++
					activeWhile = append(activeWhile, active.Load())
				},
				sweep: func(context.Context) {
					mu.Lock()
					sweeps++
					activeWhile = append(activeWhile, active.Load())
					mu.Unlock()
					swept <- struct{}{}
				},
				ticker: func(d time.Duration) (<-chan time.Time, func()) {
					if d != time.Hour {
						t.Errorf("ticker period %s", d)
					}
					return tick, func() {}
				}}
			if !l.NeedLeaderElection() {
				t.Fatal("only the leader appends run lifecycles")
			}
			runCtx, stop := context.WithCancel(ctx)
			done := make(chan error, 1)
			go func() { done <- l.Start(runCtx) }()
			if c.synced {
				<-swept
				for range c.ticks {
					tick <- time.Now()
					<-swept
				}
			}
			stop()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("Start did not return when leadership ended")
			}
			mu.Lock()
			defer mu.Unlock()
			if replays != c.replay || sweeps != c.sweeps {
				t.Fatalf("replays=%d sweeps=%d, want %d and %d", replays, sweeps, c.replay, c.sweeps)
			}
			if len(activeWhile) != 1+c.replay+c.sweeps {
				t.Fatalf("%d calls recorded, want the sync wait and every replay and sweep", len(activeWhile))
			}
			for i, a := range activeWhile {
				if !a {
					t.Fatalf("call %d (0 is the sync wait) ran while not marked leader", i)
				}
			}
			if active.Load() {
				t.Fatal("still marked leader after Start returned")
			}
		})
	}
}

// Ledger 1.7 (a): a stalled database must not freeze the watch's handler. The
// parent has no deadline (review I2), so only bounded's own can be the one seen.
func TestBounded(t *testing.T) {
	run := runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma"}
	for _, c := range []struct {
		name    string
		leading bool
		called  bool
	}{
		{"a follower appends nothing", false, false},
		{"the leader's append is bounded", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var leading atomic.Bool
			leading.Store(c.leading)
			called := false
			var deadline time.Time
			f := bounded(&leading, slog.New(slog.DiscardHandler), "test", func(ctx context.Context, r runwatch.Run) error {
				called = true
				deadline, _ = ctx.Deadline()
				if r.ID != run.ID || r.Room != run.Room {
					t.Errorf("got run %+v", r)
				}
				return errors.New("stalled")
			})
			if _, has := t.Context().Deadline(); has {
				t.Fatal("the parent must have no deadline, or the test proves nothing")
			}
			f(t.Context(), run)
			if called != c.called {
				t.Fatalf("called=%v want %v", called, c.called)
			}
			if !c.called {
				return
			}
			if left := time.Until(deadline); deadline.IsZero() || left <= observeTimeout-time.Second || left > observeTimeout {
				t.Fatalf("the append's deadline is %v away, want about %s", left, observeTimeout)
			}
		})
	}
}

func TestOps(t *testing.T) {
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("refused") }
	migrated := func(context.Context) (bool, error) { return true, nil }
	unmigrated := func(context.Context) (bool, error) { return false, nil }
	broken := func(context.Context) (bool, error) { return false, errors.New("refused") }
	metricsH := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("maku_rooms_build_info 1")) })
	for _, c := range []struct {
		name     string
		path     string
		ping     func(context.Context) error
		schema   func(context.Context) (bool, error)
		synced   bool
		draining bool
		want     int
	}{
		{"healthz answers while the process does", "/healthz", down, broken, false, true, http.StatusOK},
		{"ready once the database answers and the watch synced", "/readyz", up, migrated, true, false, http.StatusOK},
		{"not ready while the database does not answer", "/readyz", down, migrated, true, false, http.StatusServiceUnavailable},
		{"not ready before the watch synced", "/readyz", up, migrated, false, false, http.StatusServiceUnavailable},
		{"not ready while draining, so no new work is routed here", "/readyz", up, migrated, true, true, http.StatusServiceUnavailable},
		{"started once the schema is migrated", "/startupz", up, migrated, true, false, http.StatusOK},
		{"not started before Atlas ran", "/startupz", up, unmigrated, true, false, http.StatusServiceUnavailable},
		{"not started while the schema cannot be read", "/startupz", up, broken, true, false, http.StatusServiceUnavailable},
		{"metrics are served, while draining too", "/metrics", down, broken, false, true, http.StatusOK},
		{"nothing else", "/debug/pprof/", up, migrated, true, false, http.StatusNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			synced := boundedSync(func(ctx context.Context) bool {
				if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > syncCheck {
					t.Error("readiness must bound its wait on the run watch")
				}
				return c.synced
			})
			h := opsHandler(c.ping, c.schema, synced, func() bool { return c.draining }, metricsH)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil))
			if rec.Code != c.want {
				t.Fatalf("GET %s = %d, want %d", c.path, rec.Code, c.want)
			}
		})
	}
	srv := opsServer(http.NotFoundHandler(), slog.New(slog.DiscardHandler))
	if srv.ReadHeaderTimeout == 0 || srv.ReadTimeout == 0 || srv.WriteTimeout == 0 || srv.IdleTimeout == 0 || srv.MaxHeaderBytes == 0 {
		t.Fatalf(":9090 streams nothing, so every bound is set: %+v", srv)
	}
}

func TestServeHTTPStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- serveHTTP(runCtx, srv.Config, srv.Listener, time.Second) }()
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("serveHTTP did not return when its context ended")
	}
}

type fakeRoomLog struct{}

func (fakeRoomLog) Range(context.Context, string, int64, int) ([]envelope.Event, error) {
	return nil, nil
}

func (fakeRoomLog) Room(context.Context, string) (store.RoomState, error) {
	return store.RoomState{}, nil
}

func (fakeRoomLog) Queue(context.Context, string) ([]store.Queued, error) { return nil, nil }

func (fakeRoomLog) OpenApprovals(context.Context, string) ([]store.Approval, error) { return nil, nil }

func (fakeRoomLog) SealedSince(context.Context, time.Time, int) ([]store.RoomState, error) {
	return nil, nil
}

func (fakeRoomLog) LastEventAt(context.Context, []string) (map[string]time.Time, error) {
	return nil, nil
}

func (fakeRoomLog) TaskReasons(context.Context, map[string]int64) (map[string]string, error) {
	return nil, nil
}

func (fakeRoomLog) LastTaskState(context.Context, string, int64) (json.RawMessage, error) {
	return nil, nil
}

func (fakeRoomLog) TaskStateAt(context.Context, string, int64, int64) (json.RawMessage, error) {
	return nil, nil
}

type fakeRuns struct{}

func (fakeRuns) InRoom(string) []runwatch.Run { return nil }

// :8080 gets the config's groups, the web client read at use (Ruling AS-a), the
// embedded UI, the metrics, and every part Serve requires.
func TestHumanServer(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	clientFile := filepath.Join(t.TempDir(), "client-id")
	writeID(t, clientFile, "web-1")
	roomctlFile := filepath.Join(t.TempDir(), "maku-client-id")
	writeID(t, roomctlFile, "cli-1")
	projectFile := filepath.Join(t.TempDir(), "project-id")
	writeID(t, projectFile, "proj-1")
	cfg := config.Config{PublicURL: "https://rooms.example.test", Human: config.HumanConfig{Issuer: humanIssuer,
		ClientIDFile: clientFile, RoomctlClientIDFile: roomctlFile, ProjectIDFile: projectFile, Groups: config.GroupsConfig{Admin: "agents-admin", Member: "agents-member"},
		Dashboards: []config.DashboardConfig{{Label: "Room", URL: "https://grafana.example.com/d/r?var-room={room}"}}}}
	humans := zitadelHumans("https://rooms.example.test")
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := &humanapi.Actor{}
	s, err := humanServer(cfg, humans, fake.NewClientBuilder().Build(), "agent-system", fakeRoomLog{},
		fanout.New(fakeRoomLog{}, nil, log), fakeRuns{}, actor, nil, m, log)
	if err != nil {
		t.Fatal(err)
	}
	if s.Groups != (policy.Groups{Admin: "agents-admin", Member: "agents-member"}) || s.Namespace != "agent-system" || s.Metrics != m ||
		s.Actor != actor {
		t.Fatalf("groups %+v, namespace %q, metrics %p, actor %p", s.Groups, s.Namespace, s.Metrics, s.Actor)
	}
	if want := []humanapi.Dashboard{{Label: "Room", URL: "https://grafana.example.com/d/r?var-room={room}"}}; !slices.Equal(s.Dashboards, want) {
		t.Fatalf("dashboards %+v, want the config's", s.Dashboards)
	}
	// CD28: the door follows the decoded switch, which is on while the file says nothing.
	if !s.Needs {
		t.Fatal("human.needs.enabled: an absent block serves /api/needs")
	}
	off := false
	cfg.Human.Needs.Enabled = &off
	// Upstream's error is the intake planner's preconditions, which this config does not switch on.
	offServer, err := humanServer(cfg, humans, fake.NewClientBuilder().Build(), "agent-system", fakeRoomLog{},
		fanout.New(fakeRoomLog{}, nil, log), fakeRuns{}, actor, nil, m, log)
	if err != nil {
		t.Fatal(err)
	}
	if offServer.Needs {
		t.Fatal("human.needs.enabled: false is the opt-out")
	}
	writeID(t, clientFile, "web-2")
	if got := s.WebClient(); got != "web-2" {
		t.Fatalf("web client %q, want the file's current id", got)
	}
	writeID(t, roomctlFile, "cli-2")
	if got := s.RoomctlClient(); got != "cli-2" || s.PublicURL != cfg.PublicURL || s.Issuer != humanIssuer || s.ProjectID() != "proj-1" {
		t.Fatalf("maku setup %q %q %q, want the file's current id, the public URL and the issuer", got, s.PublicURL, s.Issuer)
	}
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("GET / = %d, want the UI's index.html", rec.Code)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Serve(ctx, ln, time.Second); err != nil {
		t.Fatalf("Serve refused its parts: %v", err)
	}
}

// The hub's listener gauge is exported from the start (FORWARD 2.6).
func TestFanoutHub(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fanoutHub(fakeRoomLog{}, nil, m, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if body := scrape(t, exp.Handler()); !strings.Contains(body, "maku_rooms_fanout_listener_up 0\n") {
		t.Fatalf("no listener gauge in\n%s", body)
	}
}

// The pod's 30 s grace holds the parallel drains, then :9090's and the metrics
// flush. :8080's covers a write blocked for WriteWait (10 s) plus coder/websocket's
// 5 s close handshake (review M11).
func TestDrainsFitTheGrace(t *testing.T) {
	const podGrace = 30 * time.Second
	if humanDrain < 15*time.Second {
		t.Fatalf(":8080 drains for %s, want at least 15 s", humanDrain)
	}
	if d := max(bridgeDrain, managerDrain, humanDrain, mcpDrain) + opsDrain + metricsDrain; d >= podGrace {
		t.Fatalf("the drains take %s, want under the %s grace", d, podGrace)
	}
}

// v2 suspend: the trigger exists only when the config turns it on.
func TestWithSuspend(t *testing.T) {
	native := runwatch.Kind{Group: "maku.ogenki.io", Namespace: "runs", NamePrefix: "run-"}
	rc := &roomctrl.Reconciler{Kind: native}
	withSuspend(rc, config.SuspendConfig{After: config.Duration{Duration: 5 * time.Minute}}, nil, &meteredLog{}, slog.New(slog.DiscardHandler))
	if rc.Suspend != nil {
		t.Fatalf("off: %v", rc.Suspend)
	}
	withSuspend(rc, config.SuspendConfig{Enabled: true, After: config.Duration{Duration: 7 * time.Minute}}, nil, &meteredLog{},
		slog.New(slog.DiscardHandler))
	if s, ok := rc.Suspend.(*suspend.Suspender); !ok || s.After != 7*time.Minute || s.Kind != native {
		t.Fatalf("on: %#v", rc.Suspend)
	}
}

// intakeVisibility is the factory App's visibility read in these tests: the repositories listed are
// public, every other one private, and one named in failed cannot be read at all.
type intakeVisibility struct {
	mu     sync.Mutex
	public map[string]bool
	failed map[string]bool
	reads  map[string]int
}

func (v *intakeVisibility) Repository(_ context.Context, owner, repo string) (github.Repository, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := strings.ToLower(owner + "/" + repo)
	if v.reads == nil {
		v.reads = map[string]int{}
	}
	v.reads[key]++
	switch {
	case v.failed[key]:
		return github.Repository{}, errors.New("github: HTTP 502")
	case v.public[key]:
		return github.Repository{Visibility: "public"}, nil
	}
	return github.Repository{Private: true, Visibility: "private"}, nil
}

// read is how many times repository was asked about.
func (v *intakeVisibility) read(repository string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.reads[strings.ToLower(repository)]
}

// plannerConfig is a broker config with human.intake.plan on, shaped as ai-native-ref's copy will
// carry it: the route, the key file, one allowlist entry and one class, beside the /mcp listener and
// the human.access block the tools and the guard both need.
func plannerConfig() config.Config {
	return config.Config{Human: config.HumanConfig{
		Issuer: humanIssuer, Groups: config.GroupsConfig{Admin: "agents-admin", Member: "agents-member"},
		RoomctlClientIDFile: "/etc/room-broker/maku/client-id",
		MCP:                 config.MCPConfig{Enabled: true},
		Access:              &config.AccessConfig{TTL: config.Duration{Duration: 90 * time.Second}},
		GitHubLink:          &config.GitHubLinkConfig{ActiveWindow: config.Duration{Duration: 168 * time.Hour}},
		Intake: config.IntakeConfig{Plan: config.PlanConfig{
			Enabled: true, URL: "http://model-gateway.maku.svc:8082/clients/planner/v1",
			APIKeyFile: "/etc/room-broker/planner/api-key", DailyPlans: 7, MaxRounds: 4, Fallback: "composer",
			ReasoningEffort: "low",
			Repositories:    []string{"Smana/AI-Native-Ref"},
		}},
	}}
}

// buildHumans is the server serveBroker builds, through the constructor it builds it with
// (humanSide): the planner a config asks for and the planner the server gets cannot drift.
func buildHumans(t *testing.T, cfg config.Config, vis gitHubVisibilities) (*humanapi.Server, error) {
	t.Helper()
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	_, m := newMetrics(t)
	log := slog.New(slog.DiscardHandler)
	humans := zitadelHumans("https://rooms.example.test")
	return humanSide(cfg, humans, fake.NewClientBuilder().Build(), "agent-system", &fakeActLog{}, red,
		fanout.New(fakeRoomLog{}, nil, log), fakeRuns{}, &fakeGitHubUsers{}, vis, func(manager.Runnable) error { return nil }, m, log)
}

// The switch builds nothing when it is off: no model, no tool, no metric, no route (CD18). The
// listener both tools are reachable on is on, so their absence is the switch's own.
func TestIntakeIsOffByDefault(t *testing.T) {
	cfg := plannerConfig()
	cfg.Human.Intake = config.IntakeConfig{}
	s, err := buildHumans(t, cfg, &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Intake != nil {
		t.Fatalf("a config with no human.intake.plan block served %+v", s.Intake)
	}
	if !s.MCP {
		t.Fatal("/mcp must be on here, so the planner's absence is its own switch")
	}
}

// The switch, wired (CD5, CD17, CD18, CD27): the class table and the allowlist from config, the one
// bounded call through the audited egress client, GitHub's visibility for the public-only guard, the
// daily cap, the composer's switch, and the redactor plan_check runs.
func TestIntakeIsWiredFromConfig(t *testing.T) {
	vis := &intakeVisibility{
		public: map[string]bool{"smana/ai-native-ref": true},
		failed: map[string]bool{"smana/flaky": true},
	}
	s, err := buildHumans(t, plannerConfig(), vis)
	if err != nil {
		t.Fatal(err)
	}
	in := s.Intake
	if in == nil {
		t.Fatal("human.intake.plan.enabled served no planner")
	}
	// The allowlist is lowercased as sessionStart is: GitHub's names are case-insensitive, and the
	// candidate set is a map of keys.
	if !in.Allow["smana/ai-native-ref"] || in.Allow["Smana/AI-Native-Ref"] {
		t.Fatalf("allow = %v", in.Allow)
	}
	if !s.StartDefault {
		t.Fatal("StartDefault = false with planner enabled, want true")
	}
	if len(in.Classes) != 0 { // a plan's classes are the factory's catalog's (WF13)
		t.Fatalf("classes = %+v", in.Classes)
	}
	if in.Model == nil || in.Model.URL != "http://model-gateway.maku.svc:8082/clients/planner/v1" ||
		in.Model.Alias != config.PlanModel || in.Model.APIKeyFile != "/etc/room-broker/planner/api-key" ||
		in.Model.Deadline != config.DefaultPlanDeadline || in.Model.HC == nil || in.Model.ReasoningEffort != "low" {
		t.Fatalf("model = %+v", in.Model)
	}
	if in.Daily != 7 || in.MaxRounds != 4 || in.Fallback != "composer" || in.Now == nil {
		t.Fatalf("cap %d, rounds %d, fallback %q, now set %v", in.Daily, in.MaxRounds, in.Fallback, in.Now != nil)
	}
	// plan_check runs the redactor issue_draft does, so a server whose actor has none would refuse
	// every plan it was shown.
	if s.Actor == nil || s.Actor.Redactor == nil {
		t.Fatal("the planner's re-validation door needs Actor.Redactor")
	}
	// The public-only read is the App's, cached as the access check caches a permission: one read per
	// repository inside human.access's window, and an error that is never cached.
	if in.Public == nil {
		t.Fatal("no visibility read: the guard would refuse every plan")
	}
	for range 2 {
		if public, err := in.Public.Public(t.Context(), "Smana/AI-Native-Ref"); err != nil || !public {
			t.Fatalf("a public repository: %v, %v", public, err)
		}
	}
	if n := vis.read("smana/ai-native-ref"); n != 1 {
		t.Fatalf("%d reads of one repository inside the TTL", n)
	}
	if public, err := in.Public.Public(t.Context(), "Smana/private"); err != nil || public {
		t.Fatalf("a private repository: %v, %v", public, err)
	}
	// GitHub cannot answer: refused, and asked again rather than remembered as public.
	for range 2 {
		if _, err := in.Public.Public(t.Context(), "Smana/flaky"); err == nil {
			t.Fatal("a repository GitHub cannot answer for must not be an answer")
		}
	}
	if n := vis.read("smana/flaky"); n != 2 {
		t.Fatalf("%d reads of an unanswerable repository: a failure is never cached", n)
	}
}

// The planner's visibility cache is human.access's window: a repository that went private lapses
// where a revoked permission does, and with no human.access it is the access default.
func TestThePlannerReadsOnTheAccessWindow(t *testing.T) {
	if got := accessTTL(config.HumanConfig{}); got != config.MaxAccessTTL {
		t.Fatalf("no human.access: %s", got)
	}
	h := config.HumanConfig{Access: &config.AccessConfig{TTL: config.Duration{Duration: 90 * time.Second}}}
	if got := accessTTL(h); got != 90*time.Second {
		t.Fatalf("human.access's TTL: %s", got)
	}
}

// The visibility cache is the access one: a repository is asked about once per TTL, and one GitHub
// cannot answer for is never cached as public.
func TestIntakePublicityCachesLikeAccess(t *testing.T) {
	vis := &intakeVisibility{
		public: map[string]bool{"smana/ai-native-ref": true},
		failed: map[string]bool{"smana/flaky": true},
	}
	public := intakePublicity(vis, 5*time.Minute)
	if public == nil {
		t.Fatal("no GitHub App, no visibility read")
	}
	for range 2 {
		if ok, err := public.Public(t.Context(), "Smana/ai-native-ref"); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	if n := vis.read("smana/ai-native-ref"); n != 1 {
		t.Fatalf("%d lookups, want one", n)
	}
	if ok, err := public.Public(t.Context(), "Smana/hidden"); err != nil || ok {
		t.Fatalf("an unlisted repository: %v %v", ok, err)
	}
	for range 2 {
		if _, err := public.Public(t.Context(), "Smana/flaky"); err == nil {
			t.Fatal("an error must not be an answer")
		}
	}
	if n := vis.read("smana/flaky"); n != 2 {
		t.Fatalf("%d lookups of an unanswerable repository", n)
	}
	if intakePublicity(nil, time.Minute) != nil {
		t.Fatal("no App must be no visibility read, never one that answers nothing")
	}
}

// A planner with no visibility read or no redactor is a switch that reads as on and answers every
// call with a refusal: the broker refuses to start half-wired instead (review 4.4 M2's rule).
func TestIntakeRefusesToStartHalfWired(t *testing.T) {
	if _, err := buildHumans(t, plannerConfig(), nil); err == nil || !strings.Contains(err.Error(), "ROOMS_GITHUB_APP_DIR") {
		t.Fatalf("no App: %v", err)
	}
	_, m := newMetrics(t)
	log := slog.New(slog.DiscardHandler)
	humans := zitadelHumans("https://rooms.example.test")
	// humanServer is where the parts meet: an actor with no redactor is the one part no config can
	// supply, and every plan_check would run it.
	if _, err := humanServer(plannerConfig(), humans, fake.NewClientBuilder().Build(), "agent-system", &fakeActLog{},
		fanout.New(fakeRoomLog{}, nil, log), fakeRuns{}, &humanapi.Actor{}, &intakeVisibility{}, m, log); err == nil ||
		!strings.Contains(err.Error(), "Actor.Redactor") {
		t.Fatalf("no redactor: %v", err)
	}
}

// v4 MR16: coordination_plan is wired beside the planner with the config's mode, and not at all
// without the planner, so no switch reaches a tool with no route.
func TestCoordinationPlannerWiredBesideIntake(t *testing.T) {
	vis := &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}}
	cfg := plannerConfig()
	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
	s, err := buildHumans(t, cfg, vis)
	if err != nil {
		t.Fatal(err)
	}
	if s.Coordination == nil || s.Coordination.Mode != fconfig.CoordinationPlan || s.Coordination.Resolve == nil {
		t.Fatalf("%+v", s.Coordination)
	}
	// No class table (WF13): without the factory's catalog, every class is unknown.
	if _, err := s.Coordination.Resolve(t.Context(), "smana/ai-native-ref", "docs-links", "standard"); !errors.Is(err, coordination.ErrUnknownClass) {
		t.Fatalf("%v", err)
	}
	cfg.Human.Intake = config.IntakeConfig{}
	if s, err := buildHumans(t, cfg, vis); err != nil || s.Coordination != nil {
		t.Fatalf("%+v %v", s.Coordination, err)
	}
}

// A sponsored principal's configured repositories reach the human API whenever sponsored
// principals are declared, even while coordination is off (for e.g. /api/routines/digest).
func TestSponsoredRepositoriesWiredWhenDeclared(t *testing.T) {
	vis := &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}}
	cfg := plannerConfig()
	cfg.Human.MCP.Sponsored = []config.SponsoredConfig{{Name: "slack-app", ClientIDFile: "/x", Repositories: []string{"acme/api"}}}
	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
	s, err := buildHumans(t, cfg, vis)
	if err != nil || !s.SponsoredRepositories["system:slack-app"]["acme/api"] {
		t.Fatalf("%v %v", s.SponsoredRepositories, err)
	}
	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationOff}
	if s, err := buildHumans(t, cfg, vis); err != nil || !s.SponsoredRepositories["system:slack-app"]["acme/api"] || s.CoordinationViews != nil {
		t.Fatalf("%v %v %v", s.SponsoredRepositories, s.CoordinationViews, err)
	}
	cfg.Human.MCP.Sponsored = nil
	if s, err := buildHumans(t, cfg, vis); err != nil || s.SponsoredRepositories != nil {
		t.Fatalf("%v %v", s.SponsoredRepositories, err)
	}
}

// v4 MR13: the coordination reader exists only while the switch is on, reading live in the broker's
// namespace.
func TestCoordinationViewsOnlyWhileOn(t *testing.T) {
	cfg := plannerConfig()
	if coordinationViews(cfg, nil, "agents") != nil {
		t.Fatal("a reader while off")
	}
	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
	src, ok := coordinationViews(cfg, nil, "agents").(coordinationview.Source)
	if !ok || src.Namespace != "agents" {
		t.Fatalf("%#v", src)
	}
}

// The coordination gateway exists only while the switch is on and a factory is configured.
func TestCoordinationWritesOnlyWithAFactory(t *testing.T) {
	cfg := plannerConfig()
	cfg.FactoryURL = "https://agent-factory.agents.svc:8082"
	if coordinationWrites(cfg) != nil {
		t.Fatal("a gateway while off")
	}
	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
	if f, ok := coordinationWrites(cfg).(runrequest.Factory); !ok || f.URL != cfg.FactoryURL {
		t.Fatalf("%#v", f)
	}
	cfg.FactoryURL = ""
	if coordinationWrites(cfg) != nil {
		t.Fatal("a gateway without a factory")
	}
}

// Stage 6: the workflow exists only with policyManagement.promotion on and a factory to read from.
func TestPolicyWorkflowOnlyWhenOn(t *testing.T) {
	cfg := plannerConfig()
	cfg.FactoryURL = "https://agent-factory.agents.svc:8082"
	cfg.PolicyManagement.Stage = fconfig.StageRead
	if policyWorkflow(cfg, nil) != nil {
		t.Fatal("a workflow while off")
	}
	cfg.PolicyManagement = fconfig.PolicyManagement{Stage: fconfig.StageManage, Operators: []string{"Smana"}}
	p := policyWorkflow(cfg, nil)
	if f, ok := p.Factory.(runrequest.Factory); !ok || f.URL != cfg.FactoryURL || !p.Operator("smana") || p.Operator("other") ||
		len(p.NewID()) != 8 {
		t.Fatalf("%#v", p)
	}
	cfg.FactoryURL = ""
	if policyWorkflow(cfg, nil) != nil {
		t.Fatal("a workflow without a factory")
	}
}

func TestFactoryRoutinesOnlyWithAFactory(t *testing.T) {
	cfg := plannerConfig()
	if factoryRoutines(cfg) != nil {
		t.Fatal("routines gateway without a factory")
	}
	cfg.FactoryURL = "https://agent-factory.agents.svc:8082"
	cfg.FactoryCAFile = "/etc/ca.crt"
	f, ok := factoryRoutines(cfg).(runrequest.Factory)
	if !ok || f.URL != cfg.FactoryURL || f.CAFile != cfg.FactoryCAFile {
		t.Fatalf("%#v", f)
	}
	s, err := buildHumans(t, cfg, &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Routines == nil {
		t.Fatal("humanServer must wire Routines when FactoryURL is set")
	}
	cfg.FactoryURL = ""
	s2, err := buildHumans(t, cfg, &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}})
	if err != nil {
		t.Fatal(err)
	}
	if s2.Routines != nil {
		t.Fatal("humanServer must leave Routines nil when FactoryURL is empty")
	}
}

type fakeLessonLister map[string][]store.Lesson

func (f fakeLessonLister) ListLessons(_ context.Context, repo string, _ []lessons.State) ([]store.Lesson, error) {
	return f[strings.ToLower(repo)], nil
}

func TestLessonCountsBoundedToConfiguredRepositories(t *testing.T) {
	cfg := plannerConfig()
	cfg.Human.Intake.Plan.Repositories = []string{"Smana/Maku", "owner/repo"}
	cfg.Webhooks = []config.WebhookConfig{{Repositories: []string{"owner/repo", "Other/Repo"}}}
	repos := configuredRepositories(cfg)
	if !slices.Equal(repos, []string{"other/repo", "owner/repo", "smana/maku"}) {
		t.Fatalf("configuredRepositories = %v", repos)
	}
	lister := fakeLessonLister{
		"smana/maku": {
			{State: lessons.Active},
			{State: lessons.Active},
			{State: lessons.Stopped},
		},
		"unconfigured/secret": {
			{State: lessons.Active},
		},
	}
	got, err := lessonCounts(lister, repos)(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []metrics.LessonCount{
		{Repository: "smana/maku", State: "active", Count: 2},
		{Repository: "smana/maku", State: "stopped", Count: 1},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("lessonCounts = %+v, want %+v", got, want)
	}
}

// The project reader exists only while human.projects.enabled, reading live in the broker's
// namespace.
func TestProjectViewsOnlyWhileOn(t *testing.T) {
	cfg := plannerConfig()
	if projectViews(cfg, nil, "agents") != nil {
		t.Fatal("a reader while off")
	}
	cfg.Human.Projects.Enabled = true
	src, ok := projectViews(cfg, nil, "agents").(projectview.Source)
	if !ok || src.Namespace != "agents" {
		t.Fatalf("%#v", src)
	}
}
