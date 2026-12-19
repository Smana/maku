// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func scrape(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape: %d", rec.Code)
	}
	b, _ := io.ReadAll(rec.Body)
	return string(b)
}

// The alerts and the plan's evidence query these names byte for byte: the
// exporter must add no unit or counter suffix, and drop no _total.
func TestExposedNamesAreTheOnesTheAlertsQuery(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	now := time.Unix(1_700_000_000, 0)
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Appended(ctx, "message", "harness", []string{"jwt"})
	s.AppendTook(ctx, 3*time.Millisecond)
	s.AppendFailed(ctx)
	s.ObserveRoom("3kq7x2ma", "Active", true, 2, now.Add(-time.Minute))
	s.ObserveRoom("4kq7x2ma", "Closed", false, 0, now)
	s.Participants.Add(ctx, 1)
	s.Connections.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", "human")))
	s.FanoutLag.Record(ctx, 0.01)
	s.ApprovalsOldest.Record(ctx, 12)
	s.DecisionSeconds.Record(ctx, 5)
	s.DriverChanges.Add(ctx, 1)
	s.Rejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "not_permitted")))
	s.Dropped.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "slow")))
	s.VerdictPosts.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "posted")))
	s.MCPCalls.Add(ctx, 1, metric.WithAttributes(attribute.String("tool", "room_summary"), attribute.String("outcome", "ok")))
	if err := s.WatchJWKS(map[string]func() time.Time{"https://issuer": func() time.Time { return now }}); err != nil {
		t.Fatal(err)
	}
	s.WebhookDelivery(ctx, "slack-app", "delivered")
	s.WebhookDisabled(ctx, "slack-app", true)
	s.DBTLS("rooms_broker", false)
	s.BridgeStalled(ctx, "cursor_lost")
	s.BridgeStubbed(ctx, "refused")

	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_build_info{version="v1.2.3"} 1`,
		`rooms{phase="Active"} 1`,
		`rooms{phase="Closed"} 1`,
		`maku_rooms_participants 1`,
		`maku_rooms_connections{kind="human"} 1`,
		`maku_rooms_events_appended_total{origin="harness",type="message"} 1`,
		`maku_rooms_append_seconds_bucket{le="0.005"} 1`,
		`maku_rooms_append_errors_total 1`,
		`maku_rooms_fanout_lag_seconds_bucket{le="0.01"} 1`,
		`maku_rooms_approvals_pending 2`,
		`maku_rooms_approvals_oldest_pending_seconds 12`,
		`maku_rooms_approval_decision_seconds_count 1`,
		`maku_rooms_driver_changes_total 1`,
		`maku_rooms_redactions_total{rule="jwt"} 1`,
		`maku_rooms_rejected_actions_total{reason="not_permitted"} 1`,
		`maku_rooms_connections_dropped_total{reason="slow"} 1`,
		`maku_rooms_verdict_posts_total{result="posted"} 1`,
		`maku_rooms_human_mcp_calls_total{outcome="ok",tool="room_summary"} 1`,
		`maku_rooms_last_event_timestamp_seconds{room="3kq7x2ma"} 1.69999994e+09`,
		`maku_rooms_authn_jwks_last_refresh_timestamp_seconds{issuer="https://issuer"} 1.7e+09`,
		`maku_rooms_bridge_harness_stalls_total{reason="cursor_lost"} 1`,
		`maku_rooms_bridge_items_stubbed_total{reason="refused"} 1`,
		`maku_rooms_webhook_deliveries_total{outcome="delivered",subscriber="slack-app"} 1`,
		`maku_rooms_webhook_disabled{subscriber="slack-app"} 1`,
		`maku_rooms_db_tls{role="rooms_broker"} 0`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{`room="4kq7x2ma"`, "otel_scope", "target_info", "_total_total", "_seconds_seconds",
		"rooms_schema_unverified"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("exposes %s", unwanted)
		}
	}
	if t.Failed() {
		t.Log(body)
	}
}

// The fan-out listener's state, read at each scrape: 1 while LISTEN is in place.
func TestFanoutListenerUp(t *testing.T) {
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	var up atomic.Bool
	if err := s.WatchFanout(up.Load); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"maku_rooms_fanout_listener_up 0\n", "maku_rooms_fanout_listener_up 1\n"} {
		if body := scrape(t, exp.Handler()); !strings.Contains(body, want) {
			t.Fatalf("missing %q in\n%s", want, body)
		}
		up.Store(true)
	}
}

func TestRoomGauges(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1_700_000_000, 0)
	for _, c := range []struct {
		name    string
		observe func(s *Set)
		want    []string
		absent  []string
	}{
		{"a room counts once, in its latest phase", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "Open", false, 0, now)
			s.ObserveRoom("3kq7x2ma", "Active", true, 0, now)
		}, []string{`rooms{phase="Active"} 1`}, []string{`rooms{phase="Open"}`}},
		{"a room without a Running run has no activity series", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "Active", true, 0, now)
			s.ObserveRoom("3kq7x2ma", "Idle", false, 0, now)
		}, []string{`rooms{phase="Idle"} 1`}, []string{"maku_rooms_last_event_timestamp_seconds{"}},
		// S1 review I-3: 30 silent minutes flip a running room to AwaitingHuman,
		// which is exactly when RoomStalled must still see its series.
		{"a stalled room keeps its activity series through the flip to AwaitingHuman", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "Active", true, 0, now.Add(-31*time.Minute))
			s.ObserveRoom("3kq7x2ma", "AwaitingHuman", true, 0, now.Add(-31*time.Minute))
		}, []string{`rooms{phase="AwaitingHuman"} 1`, `maku_rooms_last_event_timestamp_seconds{room="3kq7x2ma"} 1.69999814e+09`}, nil},
		{"pending approvals sum over rooms", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "AwaitingHuman", false, 2, now)
			s.ObserveRoom("4kq7x2ma", "AwaitingHuman", false, 3, now)
		}, []string{`maku_rooms_approvals_pending 5`, `rooms{phase="AwaitingHuman"} 2`}, []string{"maku_rooms_last_event_timestamp_seconds{"}},
		{"a room keeps its last values while it is not reconciled (a database outage)", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "Active", true, 1, now)
		}, []string{`rooms{phase="Active"} 1`, `maku_rooms_last_event_timestamp_seconds{room="3kq7x2ma"}`, `maku_rooms_approvals_pending 1`}, nil},
		{"a forgotten room (its CR is gone) drops out", func(s *Set) {
			s.ObserveRoom("3kq7x2ma", "Active", true, 1, now)
			s.ObserveRoom("4kq7x2ma", "Idle", false, 0, now)
			s.ForgetRoom("3kq7x2ma")
		}, []string{`maku_rooms_approvals_pending 0`, `rooms{phase="Idle"} 1`}, []string{`rooms{phase="Active"}`, `room="3kq7x2ma"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			exp, err := NewExporter(BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = exp.Shutdown(ctx) }()
			s, err := New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			c.observe(s)
			body := scrape(t, exp.Handler())
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("missing %s", w)
				}
			}
			for _, a := range c.absent {
				if strings.Contains(body, a) {
					t.Errorf("exposes %s", a)
				}
			}
			if t.Failed() {
				t.Log(body)
			}
		})
	}
}

func TestEachBinaryHasItsOwnBuildInfo(t *testing.T) {
	exp, err := NewExporter(FactoryBuildInfo, "v0.7.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	if body := scrape(t, exp.Handler()); !strings.Contains(body, "maku_factory_build_info{version=\"v0.7.0\"} 1\n") ||
		strings.Contains(body, "maku_rooms_build_info") {
		t.Fatal(body)
	}
	if _, err := NewExporter("build_info", "v0.7.0"); err == nil {
		t.Fatal("a gauge outside both prefixes is refused")
	}
}

func TestNoopMeterWorks(t *testing.T) {
	s, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Appended(t.Context(), "message", "broker", nil)
	s.AppendTook(t.Context(), time.Millisecond)
	s.AppendFailed(t.Context())
	s.ObserveRoom("3kq7x2ma", "Active", true, 0, time.Now())
	s.ForgetRoom("3kq7x2ma")
}

// maku_rooms_run_info{run, model, effort} = 1 for each live run whose harness reported an effort. The
// model is the claim's spec.model, read from the watch at collection, never the harness's; the
// effort is the harness's, an enum. A per-live-run series, its map capped.
func TestRunInfo(t *testing.T) {
	ctx := t.Context()
	series := func(run, model, effort string) string {
		return `maku_rooms_run_info{effort="` + effort + `",model="` + model + `",run="` + run + `"} 1`
	}
	for _, c := range []struct {
		name    string
		runs    map[string]watchedRun // what the watch says; absent means live with no model
		observe func(s *Set)
		want    []string
		absent  []string
		count   int // series of maku_rooms_run_info, when set
	}{
		{"the claim's model and the harness's effort", map[string]watchedRun{"aaaaaaaa": {"agent-default", true}}, func(s *Set) {
			s.RunInfo(ctx, "aaaaaaaa", "high")
		}, []string{series("aaaaaaaa", "agent-default", "high")}, nil, 1},
		{"the latest effort wins", map[string]watchedRun{"aaaaaaaa": {"agent-default", true}}, func(s *Set) {
			s.RunInfo(ctx, "aaaaaaaa", "high")
			s.RunInfo(ctx, "aaaaaaaa", "low")
		}, []string{series("aaaaaaaa", "agent-default", "low")}, []string{`effort="high"`}, 1},
		{"a claim without a model", nil, func(s *Set) {
			s.RunInfo(ctx, "aaaaaaaa", "max")
		}, []string{series("aaaaaaaa", "", "max")}, nil, 1},
		{"a run that is no longer live drops out", map[string]watchedRun{"aaaaaaaa": {"agent-default", false}}, func(s *Set) {
			s.RunInfo(ctx, "aaaaaaaa", "high")
			s.RunInfo(ctx, "bbbbbbbb", "low")
		}, []string{series("bbbbbbbb", "", "low")}, []string{`run="aaaaaaaa"`}, 1},
		{"at the cap, dead runs make room", deadRuns(maxRunInfo), func(s *Set) {
			for i := range maxRunInfo {
				s.RunInfo(ctx, fmt.Sprintf("r%07d", i), "high")
			}
			s.RunInfo(ctx, "newrun00", "low") // every held run has ended since: pruned, not dropped
		}, []string{series("newrun00", "", "low")}, []string{"maku_rooms_run_info_dropped_total "}, 1},
		{"at the cap with every run live, a new one is dropped and counted", nil, func(s *Set) {
			for i := range maxRunInfo + 5 {
				s.RunInfo(ctx, fmt.Sprintf("r%07d", i), "high")
			}
			s.RunInfo(ctx, "r0000000", "low") // a known run still updates
		}, []string{series("r0000000", "", "low"), "maku_rooms_run_info_dropped_total 5"},
			[]string{`run="r` + fmt.Sprintf("%07d", maxRunInfo) + `"`}, maxRunInfo},
	} {
		t.Run(c.name, func(t *testing.T) {
			exp, err := NewExporter(BrokerBuildInfo, "test")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = exp.Shutdown(ctx) }()
			s, err := New(exp.Meter())
			if err != nil {
				t.Fatal(err)
			}
			s.TrackRuns(func(run string) (string, bool) {
				w, ok := c.runs[run]
				if !ok {
					return "", true
				}
				return w.model, w.live
			})
			c.observe(s)
			body := scrape(t, exp.Handler())
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("missing %s", w)
				}
			}
			for _, a := range c.absent {
				if strings.Contains(body, a) {
					t.Errorf("exposes %s", a)
				}
			}
			if n := strings.Count(body, "\nmaku_rooms_run_info{"); c.count > 0 && n != c.count {
				t.Errorf("%d maku_rooms_run_info series, want %d", n, c.count)
			}
			if t.Failed() && len(body) < 4096 {
				t.Log(body)
			}
		})
	}
}

// watchedRun is what a test's watch says of a run.
type watchedRun struct {
	model string
	live  bool
}

// deadRuns is a watch in which the first n runs of TestRunInfo's naming have ended.
func deadRuns(n int) map[string]watchedRun {
	out := make(map[string]watchedRun, n)
	for i := range n {
		out[fmt.Sprintf("r%07d", i)] = watchedRun{}
	}
	return out
}

// series maps each sample line of a scrape, "name{labels}", to its value.
func series(body string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(body, "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		i := strings.LastIndexByte(l, ' ')
		out[l[:i]] = l[i+1:]
	}
	return out
}

func TestMakuName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"rooms", "maku_rooms"},
		{"rooms_events_appended_total", "maku_rooms_events_appended_total"},
		{"rooms_build_info", "maku_rooms_build_info"},
		{"agent_factory_tasks", "maku_factory_tasks"},
		{"agent_factory_build_info", "maku_factory_build_info"},
		{"slack_app_build_info", "maku_slack_app_build_info"},
		{"mcp_calls_total", "maku_mcp_calls_total"},
		{"factory_slack_build_info", ""},
		{"roomsx", ""},
		{"go_goroutines", ""},
	} {
		t.Run(tc.in, func(t *testing.T) {
			if got := MakuName(tc.in); got != tc.want {
				t.Fatalf("MakuName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// The spec's series are maku_needs_*, which MakuName can only produce from a needs_* instrument:
// rooms_needs_list_total would be served as maku_rooms_needs_list_total. This is the test that makes
// the dashboard's queries true rather than plausible.
func TestMakuNameCoversNeeds(t *testing.T) {
	for in, want := range map[string]string{
		"needs_list_total": "maku_needs_list_total",
		"needs_items":      "maku_needs_items",
		"needs":            "",
		"needsx":           "",
	} {
		if got := MakuName(in); got != want {
			t.Fatalf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}
}

// CD22's counter is maku_revision_deferred_total, the name the design's table and the live proof
// query: MakuName can only produce it from a revision_* instrument, and an agent_factory_ one would
// be served as maku_factory_revision_deferred_total.
func TestMakuNameCoversRevisionDeferred(t *testing.T) {
	for in, want := range map[string]string{
		"revision_deferred_total": "maku_revision_deferred_total",
		"revision":                "",
		"revisions_total":         "",
	} {
		if got := MakuName(in); got != want {
			t.Fatalf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}
}

// needs/v1's adoption is measured where the list is served: one count per call, labelled by surface,
// principal and outcome, and what the last list held by kind. Both keep the spec's names, so the
// dashboard's maku_needs_* queries match; a list that holds no item of a kind drops that kind.
func TestNeedsInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.NeedsList(ctx, "api", "human:dev", "ok")
	s.NeedsList(ctx, "api", "human:dev", "unread")
	s.Needs(map[string]int{"plan_confirmation": 2, "merge": 1})
	for _, want := range []string{
		`maku_needs_list_total{outcome="ok",principal="human:dev",surface="api"} 1`,
		`maku_needs_list_total{outcome="unread",principal="human:dev",surface="api"} 1`,
		`maku_needs_items{kind="merge"} 1`,
		`maku_needs_items{kind="plan_confirmation"} 2`,
	} {
		if body := scrape(t, exp.Handler()); !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	// The copy replaces the last list wholesale: a kind the list no longer holds has no series.
	s.Needs(nil)
	if body := scrape(t, exp.Handler()); strings.Contains(body, "maku_needs_items{") {
		t.Errorf("a list with no items keeps %s", body)
	}
}

// v0.31.0 serves the maku_ names only (the rebrand): every rooms series as maku_rooms*, none under its
// old name, the build info included.
func TestOnlyMakuNamesAreServed(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.31.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Appended(ctx, "message", "harness", []string{"jwt"})
	s.AppendTook(ctx, 3*time.Millisecond)
	s.ObserveRoom("3kq7x2ma", "Active", true, 2, time.Unix(1_700_000_000, 0))
	s.BridgeStalled(ctx, "cursor_lost")
	got := series(scrape(t, exp.Handler()))
	n := 0
	for k := range got {
		switch {
		case strings.HasPrefix(k, "rooms_"), strings.HasPrefix(k, "rooms{"):
			t.Errorf("%s served under its old name", k)
		case strings.HasPrefix(k, "maku_rooms"):
			n++
		}
	}
	if n < 6 {
		t.Fatalf("scraped %d maku_rooms series, want at least 6", n)
	}
	if v := got[`maku_rooms_build_info{version="v0.31.0"}`]; v != "1" {
		t.Errorf("maku_rooms_build_info = %q, want 1", v)
	}
}

// A mapped family is served under its maku_ name only; a real family of that name wins over the
// renamed one, so a scrape never holds two families of one name; an unmapped family keeps its own.
func TestMakuGathererRenames(t *testing.T) {
	fam := func(name string, v float64) *dto.MetricFamily {
		typ := dto.MetricType_GAUGE
		return &dto.MetricFamily{Name: &name, Type: &typ, Metric: []*dto.Metric{{Gauge: &dto.Gauge{Value: &v}}}}
	}
	g := makuGatherer{reg: prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		return []*dto.MetricFamily{fam("rooms_x", 1), fam("maku_rooms_x", 2), fam("rooms_y", 3), fam("other_z", 4)}, nil
	})}
	mfs, err := g.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]float64{}
	for _, mf := range mfs {
		got[mf.GetName()] = append(got[mf.GetName()], mf.GetMetric()[0].GetGauge().GetValue())
	}
	want := map[string][]float64{"maku_rooms_x": {2}, "maku_rooms_y": {3}, "other_z": {4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("families %v, want %v", got, want)
	}
}

// The planner's series are the spec's maku_intake_* ones, and MakuName can only produce those from
// intake_* instruments: a rooms_intake_plan_total would be served as maku_rooms_intake_plan_total,
// which the dashboard would query in vain.
func TestIntakeSeriesAreTheSpecsNames(t *testing.T) {
	for in, want := range map[string]string{
		"intake_plan_total":   "maku_intake_plan_total",
		"intake_plan_seconds": "maku_intake_plan_seconds",
		"intake_plan_tokens":  "maku_intake_plan_tokens",
		"intake":              "",
		"rooms_intake_plan":   "maku_rooms_intake_plan",
	} {
		if got := MakuName(in); got != want {
			t.Errorf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}

	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.34.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.IntakePlan(ctx, "session", "planned", "")
	s.IntakePlan(ctx, "slack", "refused", "repository_not_allowed")
	s.IntakePlanSeconds(ctx, "session", "planned", 250*time.Millisecond)
	s.IntakePlanTokens(ctx, "session", "prompt", 1200)
	s.IntakePlanTokens(ctx, "session", "completion", 0) // nothing spent is no series
	got := series(scrape(t, exp.Handler()))
	for key, want := range map[string]string{
		`maku_intake_plan_total{outcome="planned",surface="session"}`:                               "1",
		`maku_intake_plan_total{outcome="refused",reason="repository_not_allowed",surface="slack"}`: "1",
		`maku_intake_plan_seconds_sum{outcome="planned",surface="session"}`:                         "0.25",
		`maku_intake_plan_tokens{kind="prompt",surface="session"}`:                                  "1200",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q: %v", key, got[key], want, got)
		}
	}
	if _, ok := got[`maku_intake_plan_tokens{kind="completion",surface="session"}`]; ok {
		t.Error("a zero token count made a series")
	}
}

// The catalogue's reads are maku_intake_catalogue_reads_total{outcome}, a closed vocabulary.
func TestIntakeCatalogueReadsMetric(t *testing.T) {
	if got := MakuName("intake_catalogue_reads_total"); got != "maku_intake_catalogue_reads_total" {
		t.Fatalf("MakuName = %q", got)
	}
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.34.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.IntakeCatalogueRead(ctx, CatalogueHit)
	s.IntakeCatalogueRead(ctx, CatalogueHit)
	s.IntakeCatalogueRead(ctx, CatalogueMiss)
	s.IntakeCatalogueRead(ctx, CatalogueError)
	s.IntakeCatalogueRead(ctx, "Smana/cloud-native-ref") // a repository never labels a series
	got := series(scrape(t, exp.Handler()))
	for key, want := range map[string]string{
		`maku_intake_catalogue_reads_total{outcome="hit"}`:   "2",
		`maku_intake_catalogue_reads_total{outcome="miss"}`:  "1",
		`maku_intake_catalogue_reads_total{outcome="error"}`: "2",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q: %v", key, got[key], want, got)
		}
	}
}

// Pins at intake: maku_intake_profile_refusals_total{surface,reason} and
// maku_intake_profile_choices_total{surface,class,choice}, the choice a closed vocabulary.
func TestIntakeProfileMetrics(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.34.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.IntakeProfileRefusal(ctx, "session", "class_profile_fixed")
	s.IntakeProfileChoice(ctx, "session", "review", ChoiceFactory)
	s.IntakeProfileChoice(ctx, "slack", "review", ChoiceSuggested)
	s.IntakeProfileChoice(ctx, "slack", "review", "review-frontier") // a profile never labels a series
	got := series(scrape(t, exp.Handler()))
	for key, want := range map[string]string{
		`maku_intake_profile_refusals_total{reason="class_profile_fixed",surface="session"}`:   "1",
		`maku_intake_profile_choices_total{choice="factory",class="review",surface="session"}`: "1",
		`maku_intake_profile_choices_total{choice="suggested",class="review",surface="slack"}`: "1",
		`maku_intake_profile_choices_total{choice="other",class="review",surface="slack"}`:     "1",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q: %v", key, got[key], want, got)
		}
	}
}

// CD7 and CD25's evidence: the App's two families are served under maku_slack_*, so the names the
// dashboard and the acceptance queries hold are the ones a scrape carries — the plural
// maku_slack_thread_answers_total, since the label is a set of questions, and the proposal counter's
// six actions. The App's request counter and build info are slack_app_*, served as maku_slack_app_*
// (v4 step 8, R5): nothing is served as factory_slack_*.
func TestProposalCounterName(t *testing.T) {
	for in, want := range map[string]string{
		"slack_proposal_updates_total": "maku_slack_proposal_updates_total",
		"slack_thread_answers_total":   "maku_slack_thread_answers_total",
		"slack_app_requests_total":     "maku_slack_app_requests_total",
		"slack_app_build_info":         "maku_slack_app_build_info",
	} {
		if got := MakuName(in); got != want {
			t.Errorf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}

	ctx := t.Context()
	exp, err := NewExporter(SlackBuildInfo, "v0.35.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	// The App's own meter, as internal/app's slackRecorder builds it: NewSlackProposals, not a Set.
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	actions := []string{"mention", "reply", "confirm", "cancel", "repost", "unrewritten"}
	for _, action := range actions {
		p.ProposalUpdate(ctx, action)
	}
	questions := []string{"status", "needs", "changes", "pr", "stop", "unknown"}
	for _, q := range questions {
		p.ThreadAnswer(ctx, q)
	}
	got := series(scrape(t, exp.Handler()))
	if got[`maku_slack_app_build_info{version="v0.35.0"}`] != "1" {
		t.Errorf("the App's build info is not served as maku_slack_app_build_info: %v", got)
	}
	for k := range got {
		if strings.HasPrefix(k, "factory_slack_") || strings.HasPrefix(k, "slack_app_") {
			t.Errorf("%s is served under an old or instrument name", k)
		}
	}
	for _, action := range actions {
		served := `maku_slack_proposal_updates_total{action="` + action + `"}`
		if got[served] != "1" {
			t.Errorf("%s = %q, want 1: %v", served, got[served], got)
		}
		if _, ok := got[strings.TrimPrefix(served, "maku_")]; ok {
			t.Errorf("%s is also served under its instrument name", served)
		}
	}
	for _, q := range questions {
		served := `maku_slack_thread_answers_total{question="` + q + `"}`
		if got[served] != "1" {
			t.Errorf("%s = %q, want 1: %v", served, got[served], got)
		}
	}
	// The design once spelled the answer counter singular; the served name is the plural one, and a
	// query for the singular would read nothing.
	if _, ok := got[`maku_slack_thread_answer_total{question="status"}`]; ok {
		t.Error("the answer counter is served singular")
	} else if _, ok := got[`maku_slack_thread_answers_total{question="status"}`]; !ok {
		t.Errorf("the answer counter is not served: %v", got)
	}
	// The App's scrape carries the App's series alone: its meter never holds the broker's set, which
	// would serve maku_rooms_approvals_pending 0 with no room reconciled at all.
	for k := range got {
		if strings.HasPrefix(k, "maku_rooms") || strings.HasPrefix(k, "maku_intake") || strings.HasPrefix(k, "rooms") {
			t.Errorf("%s is served from an instrument this binary never recorded", k)
		}
	}
	// The broker's Set carries the same two families, so the name and the label vocabulary have one
	// spelling whoever records on them.
	set, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	set.ProposalUpdate(ctx, "mention")
	set.ThreadAnswer(ctx, "status")
}

// Natural-language intents: the classifier's two series are served as maku_intent_classify_*, and the
// App's reading counter as maku_slack_intents_total, each with its closed labels only.
func TestIntentInstruments(t *testing.T) {
	for in, want := range map[string]string{
		"intent_classify_total":            "maku_intent_classify_total",
		"intent_classify_duration_seconds": "maku_intent_classify_duration_seconds",
		"slack_intents_total":              "maku_slack_intents_total",
	} {
		if got := MakuName(in); got != want {
			t.Errorf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	set, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	set.IntentClassify(ctx, "ok")
	set.IntentClassify(ctx, "capped")
	set.IntentClassifySeconds(ctx, 250*time.Millisecond)
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.SlackIntent(ctx, "1", "stop", "shadowed")
	got := series(scrape(t, exp.Handler()))
	for key, want := range map[string]string{
		`maku_intent_classify_total{outcome="ok"}`:                            "1",
		`maku_intent_classify_total{outcome="capped"}`:                        "1",
		`maku_intent_classify_duration_seconds_count`:                         "1",
		`maku_slack_intents_total{intent="stop",outcome="shadowed",tier="1"}`: "1",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q: %v", key, got[key], want, got)
		}
	}
}

// v4 coordination: what a parent's views and checkout documents became, by a closed outcome only;
// no repository, viewer, family or plan text is a label.
func TestCoordinationInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.CoordinationView(ctx, "restricted")
	s.CoordinationView(ctx, "repository:acme/secret") // not a closed outcome: counted as other
	s.CoordinationCheckout(ctx, "served")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_coordination_views_total{outcome="restricted"} 1`,
		`maku_rooms_coordination_views_total{outcome="other"} 1`,
		`maku_rooms_coordination_checkout_manifests_total{outcome="served"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "acme/secret") {
		t.Fatal("an unbounded value reached a label")
	}
}

// EX11: a knowledge call is counted by tool and outcome, both closed sets.
func TestSkillCounters(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.SkillPin(ctx, "pinned")
	s.SkillPin(ctx, "db-migration") // a skill name is never a label value
	s.SkillLoad(ctx, "served")
	s.SkillLoad(ctx, "stopped")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_pins_total{outcome="pinned"} 1`,
		`maku_rooms_skill_pins_total{outcome="other"} 1`,
		`maku_rooms_skill_loads_total{outcome="served"} 1`,
		`maku_rooms_skill_loads_total{outcome="stopped"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "db-migration") {
		t.Error("a skill name reached a label")
	}
}

func TestKnowledgeCallsCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.KnowledgeCall(ctx, "kb_search", "ok")
	s.KnowledgeCall(ctx, "kb_get", "timeout")
	s.KnowledgeCall(ctx, "kb_get", "invalid_arguments")
	s.KnowledgeCall(ctx, "kb_delete", "no entry at incidents/secret.md")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_knowledge_calls_total{outcome="ok",tool="kb_search"} 1`,
		`maku_rooms_knowledge_calls_total{outcome="timeout",tool="kb_get"} 1`,
		`maku_rooms_knowledge_calls_total{outcome="invalid_arguments",tool="kb_get"} 1`,
		`maku_rooms_knowledge_calls_total{outcome="other",tool="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "kb_delete") {
		t.Fatal("an unbounded value reached a label")
	}
}

// v4: a coordination delivery is counted by what its channel was told, a closed outcome only.
func TestSlackCoordinationProjectionCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.CoordinationProjection(ctx, "coarse")
	p.CoordinationProjection(ctx, "C03/acme-secret")
	body := scrape(t, exp.Handler())
	for _, want := range []string{`maku_slack_coordination_projection_total{outcome="coarse"} 1`, `maku_slack_coordination_projection_total{outcome="other"} 1`} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "acme-secret") {
		t.Fatal("an unbounded value reached a label")
	}
}

// D8: universal repo channel feed operations are counted by closed feedMode and outcome under maku_.
func TestSlackFeedThreadsCounter(t *testing.T) {
	if got := MakuName("slack_feed_threads_total"); got != "maku_slack_feed_threads_total" {
		t.Fatalf("MakuName = %q, want maku_slack_feed_threads_total", got)
	}
	ctx := t.Context()
	exp, err := NewExporter(SlackBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.FeedThread(ctx, "all", "opened")
	p.FeedThread(ctx, "quiet", "updated")
	p.FeedThread(ctx, "all", "restricted")
	p.FeedThread(ctx, "quiet", "error")
	p.FeedThread(ctx, "C03/secret", "bogus")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_slack_feed_threads_total{mode="all",outcome="opened"} 1`,
		`maku_slack_feed_threads_total{mode="quiet",outcome="updated"} 1`,
		`maku_slack_feed_threads_total{mode="all",outcome="restricted"} 1`,
		`maku_slack_feed_threads_total{mode="quiet",outcome="error"} 1`,
		`maku_slack_feed_threads_total{mode="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "bogus") {
		t.Fatal("an unbounded value reached a label")
	}
}

// D10: native Slack modal submissions are counted by closed action and outcome under maku_.
func TestSlackModalSubmissionsCounter(t *testing.T) {
	if got := MakuName("slack_modal_submissions_total"); got != "maku_slack_modal_submissions_total" {
		t.Fatalf("MakuName = %q, want maku_slack_modal_submissions_total", got)
	}
	ctx := t.Context()
	exp, err := NewExporter(SlackBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.ModalSubmission(ctx, "answer", "ok")
	p.ModalSubmission(ctx, "plan_revise", "refused")
	p.ModalSubmission(ctx, "queue", "error")
	p.ModalSubmission(ctx, "secret_action", "bogus_outcome")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_slack_modal_submissions_total{action="answer",outcome="ok"} 1`,
		`maku_slack_modal_submissions_total{action="plan_revise",outcome="refused"} 1`,
		`maku_slack_modal_submissions_total{action="queue",outcome="error"} 1`,
		`maku_slack_modal_submissions_total{action="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "secret_action") || strings.Contains(body, "bogus_outcome") {
		t.Fatal("an unbounded value reached a label")
	}
}

// D11: live Project card updates in Slack are counted by closed outcome under maku_.
func TestSlackProjectCardsCounter(t *testing.T) {
	if got := MakuName("slack_project_cards_total"); got != "maku_slack_project_cards_total" {
		t.Fatalf("MakuName = %q, want maku_slack_project_cards_total", got)
	}
	ctx := t.Context()
	exp, err := NewExporter(SlackBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.ProjectCard(ctx, "opened")
	p.ProjectCard(ctx, "updated")
	p.ProjectCard(ctx, "restricted")
	p.ProjectCard(ctx, "error")
	p.ProjectCard(ctx, "secret_project")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_slack_project_cards_total{outcome="opened"} 1`,
		`maku_slack_project_cards_total{outcome="updated"} 1`,
		`maku_slack_project_cards_total{outcome="restricted"} 1`,
		`maku_slack_project_cards_total{outcome="error"} 1`,
		`maku_slack_project_cards_total{outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "secret_project") {
		t.Fatal("an unbounded value reached a label")
	}
}

// Stage 6: a promotion record counts by repository, class and a closed change; ids never reach a label.
func TestPolicyChangeIsBounded(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.PolicyChange(ctx, "Smana/cloud-native-ref", "docs-links", "promotion_requested")
	s.PolicyChange(ctx, "Smana/cloud-native-ref", "docs-links", "promotion:aaaaaaaa")
	body := scrape(t, exp.Handler())
	if !strings.Contains(body, `maku_rooms_policy_changes_total{change="promotion_requested",class="docs-links",repository="Smana/cloud-native-ref"} 1`+"\n") ||
		strings.Contains(body, "aaaaaaaa") {
		t.Fatalf("%s", body)
	}
}

// v4 D8: a roles claim that gave no group is counted by its closed reason only.
func TestHumanRolesClaimRefused(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.HumanRolesClaimRefused(ctx, "missing")
	s.HumanRolesClaimRefused(ctx, "missing")
	s.HumanRolesClaimRefused(ctx, "bounds")
	got := series(scrape(t, exp.Handler()))
	for key, want := range map[string]string{
		`maku_rooms_human_roles_claim_refused_total{reason="missing"}`: "2",
		`maku_rooms_human_roles_claim_refused_total{reason="bounds"}`:  "1",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
}

// v5 chat: the proof, action and verify series are served under their maku_ names, every label
// from a closed list, so an attacker-chosen provider, transport or result never mints a series.
func TestChatInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.ChatProof(ctx, "slack", "events", "ok")
	s.ChatProof(ctx, "slack", "events", "replay")
	s.ChatProof(ctx, "evil-provider", "carrier-pigeon", "U0SECRET")
	s.ChatAction(ctx, "slack", "steer", "unsigned", "refused")
	s.ChatAction(ctx, "slack", "task", "signed", "ok")
	s.ChatAction(ctx, "slack", "exfiltrate", "forged", "ok")
	s.ChatVerifySeconds(ctx, "slack", 3*time.Millisecond)
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_chat_proof_total{provider="slack",result="ok",transport="events"} 1`,
		`maku_rooms_chat_proof_total{provider="slack",result="replay",transport="events"} 1`,
		`maku_rooms_chat_proof_total{provider="other",result="other",transport="other"} 1`,
		`maku_rooms_chat_actions_total{action="steer",proof="unsigned",provider="slack",result="refused"} 1`,
		`maku_rooms_chat_actions_total{action="task",proof="signed",provider="slack",result="ok"} 1`,
		`maku_rooms_chat_actions_total{action="other",proof="other",provider="slack",result="ok"} 1`,
		`maku_rooms_chat_verify_duration_seconds_bucket{provider="slack",le="0.005"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{"evil-provider", "carrier-pigeon", "U0SECRET", "exfiltrate", "forged"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("an unbounded value reached a label: %s", unwanted)
		}
	}
	if t.Failed() {
		t.Log(body)
	}
}

// rooms_chat_proof_total{result} is the spec's closed list (v5 Observability), every refusal of
// §3.3 one value, plus the scope refusal of §1.2 and the thread binding's conflict of §1.1; a
// value outside it is other.
func TestChatProofResultsAreTheClosedList(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ok", "invalid_sig", "stale", "replay", "text_hash_mismatch", "action_mismatch", "target_mismatch",
		"not_requester", "confirm_expired", "downgrade_refused", "unsigned_refused", "too_large", "malformed", "unavailable",
		"not_permitted", "thread_conflict"}
	for _, r := range append(append([]string{}, want...), "workspace_mismatch", "secret_detected") {
		s.ChatProof(ctx, "slack", "events", r)
	}
	body := scrape(t, exp.Handler())
	for _, r := range want {
		if line := `maku_rooms_chat_proof_total{provider="slack",result="` + r + `",transport="events"} 1`; !strings.Contains(body, line+"\n") {
			t.Errorf("missing %s", line)
		}
	}
	if line := `maku_rooms_chat_proof_total{provider="slack",result="other",transport="events"} 2`; !strings.Contains(body, line+"\n") {
		t.Errorf("values outside the list are other: missing %s", line)
	}
}

func TestLearningMakuName(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.59.0")
	if err != nil {
		t.Fatalf("NewExporter(BrokerBuildInfo): %v", err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()

	c, err := exp.Meter().Int64Counter("learning_lessons")
	if err != nil {
		t.Fatal(err)
	}
	c.Add(ctx, 1, metric.WithAttributes(attribute.String("state", "active")))

	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_build_info{version="v0.59.0"} 1`,
		`maku_learning_lessons{state="active"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape missing %q\n%s", want, body)
		}
	}
	if got := MakuName("learning_lessons"); got != "maku_learning_lessons" {
		t.Fatalf("MakuName(learning_lessons) = %q, want maku_learning_lessons", got)
	}
	if got := MakuName("go_goroutines"); got != "" {
		t.Fatalf("MakuName(go_goroutines) = %q, want empty (keeps own name)", got)
	}
}

func TestLearningInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "v0.59.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WatchLessons(func(context.Context) ([]LessonCount, error) {
		return []LessonCount{
			{Repository: "Smana/Maku", State: "active", Count: 3},
			{Repository: "smana/maku", State: "stopped", Count: 1},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	s.LearningAction(ctx, "Smana/Maku", "teach")
	s.LearningAction(ctx, "smana/maku", "stop")
	s.LearningAction(ctx, "smana/maku", "bogus_action")
	s.LearningRecall(ctx, "Smana/Maku", "served", 2)
	s.LearningRecall(ctx, "smana/maku", "empty", 0)
	s.LearningRecall(ctx, "smana/maku", "skipped", 0)
	s.LearningRecall(ctx, "smana/maku", "unavailable", 0)

	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_learning_lessons{repository="smana/maku",state="active"} 3`,
		`maku_learning_lessons{repository="smana/maku",state="stopped"} 1`,
		`maku_learning_actions_total{action="teach",repository="smana/maku"} 1`,
		`maku_learning_actions_total{action="stop",repository="smana/maku"} 1`,
		`maku_learning_actions_total{action="other",repository="smana/maku"} 1`,
		`maku_learning_recalls_total{outcome="served",repository="smana/maku"} 1`,
		`maku_learning_recalls_total{outcome="empty",repository="smana/maku"} 1`,
		`maku_learning_recalls_total{outcome="skipped",repository="smana/maku"} 1`,
		`maku_learning_recalls_total{outcome="unavailable",repository="smana/maku"} 1`,
		`maku_learning_recall_omitted_total{repository="smana/maku"} 2`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "bogus_action") {
		t.Errorf("unbounded action leaked into metrics:\n%s", body)
	}

	// Verify only allowed labels appear on each maku_learning_* family.
	allowedLabels := map[string][]string{
		"maku_learning_lessons":              {"repository", "state"},
		"maku_learning_actions_total":        {"action", "repository"},
		"maku_learning_recalls_total":        {"outcome", "repository"},
		"maku_learning_recall_omitted_total": {"repository"},
	}
	for k := range series(body) {
		name, rest, _ := strings.Cut(k, "{")
		wantLabels, ok := allowedLabels[name]
		if !ok {
			continue
		}
		var gotLabels []string
		for _, pair := range strings.Split(strings.TrimSuffix(rest, "}"), ",") {
			if pair == "" {
				continue
			}
			lbl, _, _ := strings.Cut(pair, "=")
			gotLabels = append(gotLabels, lbl)
		}
		if strings.Join(gotLabels, ",") != strings.Join(wantLabels, ",") {
			t.Errorf("%s labels = %v, want %v", name, gotLabels, wantLabels)
		}
	}
	if t.Failed() {
		t.Log(body)
	}
}

func TestSkillStopActionCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.SkillStopAction(ctx, "stop")
	s.SkillStopAction(ctx, "drop table") // not in the closed set
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_stop_actions_total{action="stop"} 1`,
		`maku_rooms_skill_stop_actions_total{action="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}

func TestTaskEvidenceCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.TaskEvidence(ctx, "ci_failure", "stored")
	s.TaskEvidence(ctx, "secret kind", "refused") // not in the closed set
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_task_evidence_total{kind="ci_failure",outcome="stored"} 1`,
		`maku_rooms_task_evidence_total{kind="other",outcome="refused"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}

func TestRecommendationDismissalCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.RecommendationDismissal(ctx, "lessons_class")
	s.RecommendationDismissal(ctx, "model")
	s.RecommendationDismissal(ctx, "Ignore all") // not in the closed set
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_recommendation_dismissals_total{rule="lessons_class"} 1`,
		`maku_rooms_skill_recommendation_dismissals_total{rule="model"} 1`,
		`maku_rooms_skill_recommendation_dismissals_total{rule="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}

func TestRecommendationPassAndTokenCounters(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []string{"ok", "empty", "rate_limited", "private", "timeout", "invalid", "unavailable", "Ignore all"} {
		s.RecommendationPass(ctx, o)
	}
	s.RecommendationTokens(ctx, 900, 120)
	s.RecommendationTokens(ctx, 100, 0)
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_skill_recommendation_passes_total{outcome="ok"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="empty"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="rate_limited"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="private"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="timeout"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="invalid"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="unavailable"} 1`,
		`maku_rooms_skill_recommendation_passes_total{outcome="other"} 1`,
		`maku_rooms_skill_recommendation_tokens_total{kind="prompt"} 1000`,
		`maku_rooms_skill_recommendation_tokens_total{kind="completion"} 120`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}

func TestSteersCounter(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Steer(ctx, "web", "delivered")
	s.Steer(ctx, "web", "queued")
	s.Steer(ctx, "slack", "refused")
	s.Steer(ctx, "mcp", "bogus") // outside closed sets -> other
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_steers_total{outcome="delivered",via="web"} 1`,
		`maku_rooms_steers_total{outcome="queued",via="web"} 1`,
		`maku_rooms_steers_total{outcome="refused",via="slack"} 1`,
		`maku_rooms_steers_total{outcome="other",via="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "bogus") {
		t.Errorf("unbounded outcome leaked into metrics:\n%s", body)
	}
}

func TestSteerLinkMetric(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.SteerLink(ctx, "drafted")
	s.SteerLink(ctx, "opened")
	s.SteerLink(ctx, "sent")
	s.SteerLink(ctx, "expired")
	s.SteerLink(ctx, "bogus") // outside closed set -> other
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_steer_links_total{outcome="drafted"} 1`,
		`maku_rooms_steer_links_total{outcome="opened"} 1`,
		`maku_rooms_steer_links_total{outcome="sent"} 1`,
		`maku_rooms_steer_links_total{outcome="expired"} 1`,
		`maku_rooms_steer_links_total{outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "bogus") {
		t.Errorf("unbounded outcome leaked into metrics:\n%s", body)
	}
}

func TestSubscriptionMetric(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.Subscription(ctx, "room", "follow")
	s.Subscription(ctx, "room", "mute")
	s.Subscription(ctx, "project", "follow")
	s.Subscription(ctx, "project", "delete")
	s.Subscription(ctx, "bogus", "weird")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_subscriptions_total{action="follow",target="room"} 1`,
		`maku_rooms_subscriptions_total{action="mute",target="room"} 1`,
		`maku_rooms_subscriptions_total{action="follow",target="project"} 1`,
		`maku_rooms_subscriptions_total{action="delete",target="project"} 1`,
		`maku_rooms_subscriptions_total{action="other",target="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "bogus") || strings.Contains(body, "weird") {
		t.Errorf("unbounded label leaked into metrics:\n%s", body)
	}
}

func TestTeamCommentAndMentionMetrics(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.TeamComment(ctx, "web", "accepted")
	s.TeamComment(ctx, "cli", "refused")
	s.TeamComment(ctx, "slack", "duplicate")
	s.TeamComment(ctx, "slack", "restricted")
	s.TeamComment(ctx, "bogus", "weird")
	s.Mention(ctx, "web", "recorded", 2)
	s.Mention(ctx, "cli", "recorded", 1)
	s.Mention(ctx, "web", "read", 3)
	s.Mention(ctx, "web", "read", 0) // zero is a no-op
	s.Mention(ctx, "bogus", "weird", 1)
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_team_comments_total{outcome="accepted",via="web"} 1`,
		`maku_rooms_team_comments_total{outcome="refused",via="cli"} 1`,
		`maku_rooms_team_comments_total{outcome="duplicate",via="slack"} 1`,
		`maku_rooms_team_comments_total{outcome="restricted",via="slack"} 1`,
		`maku_rooms_team_comments_total{outcome="other",via="other"} 1`,
		`maku_rooms_mentions_total{outcome="recorded",via="web"} 2`,
		`maku_rooms_mentions_total{outcome="recorded",via="cli"} 1`,
		`maku_rooms_mentions_total{outcome="read",via="web"} 3`,
		`maku_rooms_mentions_total{outcome="other",via="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "bogus") || strings.Contains(body, "weird") {
		t.Errorf("unbounded label leaked into metrics:\n%s", body)
	}
}
