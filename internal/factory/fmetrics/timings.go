// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"
	"errors"
	"math"
	"regexp"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Smana/maku/internal/envelope"
)

var (
	// workflowRE bounds the workflow label to a config workflow name.
	workflowRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

	runDurationBuckets = []float64{30, 60, 120, 300, 600, 900, 1200, 1800, 2700, 3600}
	runPhaseBuckets    = []float64{5, 15, 30, 60, 120, 300, 600, 900, 1800}
	runStepBuckets     = []float64{1, 2, 5, 10, 20, 30, 60, 120, 300}
	// Exact 600s and 1200s bounds so latency-objective alerts read exact bucket shares, not interpolation.
	taskLatencyBuckets = []float64{120, 300, 600, 900, 1200, 1800, 3600, 7200}
)

func runTriggers() []string {
	return []string{"initial", "review", "human", "ci", "retry", "resume", "escalation", "plan_revise"}
}

func sizeBuckets() []string { return []string{"le50", "le200", "gt200"} }
func mergeHows() []string   { return []string{"auto", "approved", "human"} }

// D8: closed skipped-check reasons and task outcomes.
func skipReasons() []string {
	return []string{"tool_missing", "host_unreachable", "changed_by_branch", "undeclared", "ci_only"}
}
func checkSkipOutcomes() []string { return []string{"change", "plan-first", "review", "report"} }

func boundWorkflow(w string) string {
	if !workflowRE.MatchString(w) {
		return other
	}
	return w
}

type timingsInstruments struct {
	runDuration   metric.Float64Histogram
	runPhase      metric.Float64Histogram
	runStep       metric.Float64Histogram
	checkRuns     metric.Int64Counter
	checksSkipped metric.Int64Counter
	timeToReady   metric.Float64Histogram
	timeToMerge   metric.Float64Histogram
}

func (s *Set) registerTimings(meter metric.Meter) error {
	var errs []error
	check := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	var err error
	s.timings.runDuration, err = meter.Float64Histogram("agent_factory_run_duration_seconds",
		metric.WithUnit("s"),
		metric.WithDescription("End-to-end wall-clock duration of a finished run (claim creation to finish), by role and trigger."),
		metric.WithExplicitBucketBoundaries(runDurationBuckets...))
	check(err)
	s.timings.runPhase, err = meter.Float64Histogram("agent_factory_run_phase_seconds",
		metric.WithUnit("s"),
		metric.WithDescription("In-container harness phase duration reported at a run's end, by role and phase."),
		metric.WithExplicitBucketBoundaries(runPhaseBuckets...))
	check(err)
	s.timings.runStep, err = meter.Float64Histogram("agent_factory_run_step_seconds",
		metric.WithUnit("s"),
		metric.WithDescription("Average conversation seconds per step for a finished run, by role and model alias."),
		metric.WithExplicitBucketBoundaries(runStepBuckets...))
	check(err)
	s.timings.checkRuns, err = meter.Int64Counter("agent_factory_check_runs_total",
		metric.WithDescription("Harness-executed agent-checks runs reported at a run's end, by role."))
	check(err)
	s.timings.checksSkipped, err = meter.Int64Counter("agent_factory_checks_skipped_total",
		metric.WithDescription("Skipped sandbox checks by closed reason and task outcome (toolchain egress design D8)."))
	check(err)
	s.timings.timeToReady, err = meter.Float64Histogram("agent_factory_time_to_ready_seconds",
		metric.WithUnit("s"),
		metric.WithDescription("Task creation to ready for its human (first reviewer approve or PR-bearing hand-off), by workflow and diff size bucket."),
		metric.WithExplicitBucketBoundaries(taskLatencyBuckets...))
	check(err)
	s.timings.timeToMerge, err = meter.Float64Histogram("agent_factory_time_to_merge_seconds",
		metric.WithUnit("s"),
		metric.WithDescription("Task creation to pull request merge, by workflow, diff size bucket, and merge path."),
		metric.WithExplicitBucketBoundaries(taskLatencyBuckets...))
	check(err)
	return errors.Join(errs...)
}

// RunDuration records a finished run's wall-clock duration (finish minus claim start).
func (s *Set) RunDuration(ctx context.Context, role, trigger string, d time.Duration) {
	if s == nil || d < 0 {
		return
	}
	s.timings.runDuration.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("role", oneOf(role, costRoles())),
		attribute.String("trigger", oneOf(trigger, runTriggers())),
	))
}

// RunPhase records one in-container harness phase duration from a finished run's timings summary.
func (s *Set) RunPhase(ctx context.Context, role, phase string, d time.Duration) {
	if s == nil || d < 0 {
		return
	}
	s.timings.runPhase.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("role", oneOf(role, costRoles())),
		attribute.String("phase", oneOf(phase, envelope.TimingPhases())),
	))
}

// RunStep records average conversation seconds per step for a finished run.
func (s *Set) RunStep(ctx context.Context, role, model string, seconds float64) {
	if s == nil || seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return
	}
	s.timings.runStep.Record(ctx, seconds, metric.WithAttributes(
		attribute.String("role", oneOf(role, costRoles())),
		attribute.String("model", boundModel(model)),
	))
}

// CheckRuns counts harness-executed agent-checks runs reported at a run's end.
func (s *Set) CheckRuns(ctx context.Context, role string, n int) {
	if s == nil || n <= 0 {
		return
	}
	s.timings.checkRuns.Add(ctx, int64(n), metric.WithAttributes(
		attribute.String("role", oneOf(role, costRoles())),
	))
}

// ChecksSkipped counts skipped sandbox checks by closed reason and task outcome (D8).
func (s *Set) ChecksSkipped(ctx context.Context, reason, outcome string, n int) {
	if s == nil || n <= 0 {
		return
	}
	s.timings.checksSkipped.Add(ctx, int64(n), metric.WithAttributes(
		attribute.String("reason", oneOf(reason, skipReasons())),
		attribute.String("outcome", oneOf(outcome, checkSkipOutcomes())),
	))
}

// TimeToReady records task creation to ready for its human, latched once per task.
func (s *Set) TimeToReady(ctx context.Context, workflow, size string, d time.Duration) {
	if s == nil || d < 0 {
		return
	}
	s.timings.timeToReady.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("workflow", boundWorkflow(workflow)),
		attribute.String("size", oneOf(size, sizeBuckets())),
	))
}

// TimeToMerge records task creation to pull request merge, once per merged task.
func (s *Set) TimeToMerge(ctx context.Context, workflow, size, how string, d time.Duration) {
	if s == nil || d < 0 {
		return
	}
	s.timings.timeToMerge.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("workflow", boundWorkflow(workflow)),
		attribute.String("size", oneOf(size, sizeBuckets())),
		attribute.String("how", oneOf(how, mergeHows())),
	))
}
