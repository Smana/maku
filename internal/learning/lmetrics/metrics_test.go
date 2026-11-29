// SPDX-License-Identifier: Apache-2.0

package lmetrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/metrics"
)

func TestLearningMetricsScrapeAndBoundedLabels(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.LearningBuildInfo, "v0.59.0-test")
	if err != nil {
		t.Fatalf("NewExporter: %v", err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()

	set, err := New(exp.Meter(), []string{"Smana/maku"}, []string{"local-reflect", "agent-default"})
	if err != nil {
		t.Fatalf("lmetrics.New: %v", err)
	}
	ctx := t.Context()
	set.Lessons(ctx, "Smana/maku", "active", 3)
	set.Lessons(ctx, "unconfigured/repo", "quarantined", 1)
	set.Retrieval(ctx, "Smana/maku", "verify", "applied")
	set.Reflection(ctx, "Smana/maku", "created")
	set.Evaluation(ctx, "Smana/maku", "canary", "promote")
	set.Promotion(ctx, "Smana/maku", "promote")
	set.Rollback(ctx, "Smana/maku", "human_rollback")
	set.Dispute(ctx, "Smana/maku", "stop_lesson")
	set.CostUSD(ctx, "Smana/maku", "reflect", "local-reflect", 0.42)
	set.CostUSD(ctx, "Smana/maku", "evaluate", "unknown-secret-model", 0.10)
	set.BreakerState(ctx, "Smana/maku", "healthy", 1)
	set.HumanRescue(ctx, "Smana/maku", "candidate")
	set.FlowDuration(ctx, "Smana/maku", "candidate", 120)

	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape status = %d", rec.Code)
	}
	body := rec.Body.String()

	for _, family := range []string{
		"maku_learning_build_info",
		"maku_learning_lessons",
		"maku_learning_retrievals_total",
		"maku_learning_reflections_total",
		"maku_learning_evaluations_total",
		"maku_learning_promotions_total",
		"maku_learning_rollbacks_total",
		"maku_learning_disputes_total",
		"maku_learning_cost_usd_total",
		"maku_learning_breaker_state",
		"maku_learning_human_rescue_total",
		"maku_learning_flow_duration_seconds",
	} {
		if !strings.Contains(body, family) {
			t.Errorf("scrape missing expected metric family %s", family)
		}
	}
	// Unbounded repository and model names MUST be clamped to "other".
	if strings.Contains(body, "unconfigured/repo") || strings.Contains(body, "unknown-secret-model") {
		t.Fatalf("unbounded label leaked into Prometheus output:\n%s", body)
	}
}
