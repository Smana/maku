// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/metrics"
)

func TestSizeLaneMetrics(t *testing.T) {
	ctx := t.Context()
	exp, err := metrics.NewExporter(metrics.FactoryBuildInfo, "v0.61.0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exp.Shutdown(context.Background()) })
	s, err := New(exp.Meter(), nil, "agent-system", func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}

	s.SizeLaneDecision(ctx, "shadow", "small")
	s.SizeLaneDecision(ctx, "live", "protected")
	s.SizeLaneDecision(ctx, "invented", "free-text-issue")

	s.SizeLaneOutcome(ctx, "shadow", "diff", "held")
	s.SizeLaneOutcome(ctx, "shadow", "diff", "outgrew")
	s.SizeLaneOutcome(ctx, "shadow", "budget", "fits")
	s.SizeLaneOutcome(ctx, "live", "budget", "exceeds")
	s.SizeLaneOutcome(ctx, "bogus", "unknown", "weird")

	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil))
	b, _ := io.ReadAll(rec.Body)
	body := string(b)

	for _, want := range []string{
		`maku_factory_size_lane_decisions_total{mode="shadow",reason="small"} 1`,
		`maku_factory_size_lane_decisions_total{mode="live",reason="protected"} 1`,
		`maku_factory_size_lane_decisions_total{mode="other",reason="other"} 1`,
		`maku_factory_size_lane_outcomes_total{check="diff",mode="shadow",result="held"} 1`,
		`maku_factory_size_lane_outcomes_total{check="diff",mode="shadow",result="outgrew"} 1`,
		`maku_factory_size_lane_outcomes_total{check="budget",mode="shadow",result="fits"} 1`,
		`maku_factory_size_lane_outcomes_total{check="budget",mode="live",result="exceeds"} 1`,
		`maku_factory_size_lane_outcomes_total{check="other",mode="other",result="other"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape missing %q\n%s", want, body)
		}
	}
}
