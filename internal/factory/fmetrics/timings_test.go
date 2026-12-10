// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/metrics"
)

func TestRunTimingsMetrics(t *testing.T) {
	ctx := t.Context()
	exp, err := metrics.NewExporter(metrics.FactoryBuildInfo, "v0.31.0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exp.Shutdown(context.Background()) })
	s, err := New(exp.Meter(), nil, "agent-system", func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}

	// Valid observations across all six families.
	s.RunDuration(ctx, "implementer", "initial", 125*time.Second)
	s.RunPhase(ctx, "implementer", "conversation", 90*time.Second)
	s.RunStep(ctx, "implementer", "claude-sonnet-4-6", 7.5)
	s.CheckRuns(ctx, "implementer", 2)
	s.ChecksSkipped(ctx, "undeclared", "change", 1)
	s.ChecksSkipped(ctx, "changed_by_branch", "change", 2)
	s.TimeToReady(ctx, "standard", "le50", 480*time.Second)
	s.TimeToMerge(ctx, "standard", "le50", "auto", 720*time.Second)

	// Out-of-vocabulary labels must coerce to "other".
	s.RunDuration(ctx, "evil-role", "bogus-trigger", 10*time.Second)
	s.RunPhase(ctx, "evil-role", "waiting", 5*time.Second)
	s.RunStep(ctx, "evil-role", "BAD MODEL!", 3.0)
	s.CheckRuns(ctx, "evil-role", 1)
	s.ChecksSkipped(ctx, "bogus-reason", "bogus-outcome", 1)
	s.TimeToReady(ctx, "BAD WORKFLOW!", "huge", 60*time.Second)
	s.TimeToMerge(ctx, "BAD WORKFLOW!", "huge", "magic", 60*time.Second)

	// Negative durations and non-positive CheckRuns / RunStep values must be ignored.
	s.RunDuration(ctx, "reviewer", "review", -5*time.Second)
	s.RunPhase(ctx, "reviewer", "boot", -1*time.Second)
	s.RunStep(ctx, "reviewer", "glm-5", 0)
	s.RunStep(ctx, "reviewer", "glm-5", -2.5)
	s.CheckRuns(ctx, "reviewer", 0)
	s.CheckRuns(ctx, "reviewer", -3)
	s.ChecksSkipped(ctx, "ci_only", "change", 0)
	s.TimeToReady(ctx, "careful", "le200", -10*time.Second)
	s.TimeToMerge(ctx, "careful", "le200", "human", -10*time.Second)

	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil))
	b, _ := io.ReadAll(rec.Body)
	body := string(b)

	for _, want := range []string{
		`maku_factory_run_duration_seconds_count{role="implementer",trigger="initial"} 1`,
		`maku_factory_run_duration_seconds_count{role="other",trigger="other"} 1`,
		`maku_factory_run_phase_seconds_count{phase="conversation",role="implementer"} 1`,
		`maku_factory_run_phase_seconds_count{phase="other",role="other"} 1`,
		`maku_factory_run_step_seconds_count{model="claude-sonnet-4-6",role="implementer"} 1`,
		`maku_factory_run_step_seconds_count{model="other",role="other"} 1`,
		`maku_factory_check_runs_total{role="implementer"} 2`,
		`maku_factory_check_runs_total{role="other"} 1`,
		`maku_factory_checks_skipped_total{outcome="change",reason="undeclared"} 1`,
		`maku_factory_checks_skipped_total{outcome="change",reason="changed_by_branch"} 2`,
		`maku_factory_checks_skipped_total{outcome="other",reason="other"} 1`,
		`maku_factory_time_to_ready_seconds_bucket{size="le50",workflow="standard",le="600"} 1`,
		`maku_factory_time_to_ready_seconds_bucket{size="le50",workflow="standard",le="1200"} 1`,
		`maku_factory_time_to_ready_seconds_count{size="other",workflow="other"} 1`,
		`maku_factory_time_to_merge_seconds_bucket{how="auto",size="le50",workflow="standard",le="600"} 0`,
		`maku_factory_time_to_merge_seconds_bucket{how="auto",size="le50",workflow="standard",le="1200"} 1`,
		`maku_factory_time_to_merge_seconds_count{how="other",size="other",workflow="other"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape lacks %q", want)
		}
	}
	for _, forbidden := range []string{
		`role="reviewer"`,
		`workflow="careful"`,
		`evil-role`,
		`bogus-trigger`,
		`BAD MODEL`,
		`BAD WORKFLOW`,
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("scrape unexpectedly contains %q", forbidden)
		}
	}
}
