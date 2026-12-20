// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSubstrateAndBridgeMetricsScrapeWithMakuPrefixAndClosedLabels(t *testing.T) {
	exp, err := NewExporter(BridgeBuildInfo, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exp.Shutdown(t.Context()) })

	setActive, err := NewBridgeActiveRuns(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	sub, err := NewSubstrate(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	setActive(ctx, 3)
	sub.ActorOp(ctx, "public", "create", "ok")
	sub.ActorOp(ctx, "attacker-controlled", "unknown-op", "secret-err")
	sub.ActorStart(ctx, "internal", "golden", 1500*time.Millisecond)
	sub.ActiveActors(ctx, "internal", "microvm", 2)
	sub.ActiveTags(ctx, "public", 5)

	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()

	for _, want := range []string{
		`maku_rooms_bridge_build_info{version="v1.2.3"} 1`,
		`maku_rooms_bridge_active_runs 3`,
		`maku_rooms_substrate_actor_ops_total{atespace_class="public",op="create",result="ok"} 1`,
		`maku_rooms_substrate_actor_ops_total{atespace_class="other",op="other",result="other"} 1`,
		`maku_rooms_substrate_actor_start_seconds_count{atespace_class="internal",source="golden"} 1`,
		`maku_rooms_substrate_active_actors{atespace_class="internal",sandbox_class="microvm"} 2`,
		`maku_rooms_substrate_active_tags{atespace_class="public"} 5`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape missing %q\nbody:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"attacker-controlled", "unknown-op", "secret-err"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("unbounded label leaked into scrape: %q", forbidden)
		}
	}
}
