// SPDX-License-Identifier: Apache-2.0

// Package lmetrics exposes the Prometheus/OpenTelemetry metric set for maku-learning.
// Instruments use the learning_* prefix and are served under maku_learning_* through
// metrics.MakuName. Every label is strictly bounded: repository is bounded to the configured
// repository allow-list, model to configured logical aliases, and lesson IDs, text, paths, and
// principals never appear as labels (PR 6 Task 13).
package lmetrics

import (
	"context"
	"slices"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

const scope = "github.com/Smana/maku/learning"

var flowBuckets = []float64{10, 30, 60, 120, 300, 600, 1200, 1800, 3600}

// Closed label vocabularies (unknown values clamp to "other").
var (
	lessonStatuses = []string{"quarantined", "evaluating", "active", "disputed", "suspended", "codified", "rejected", "dormant", "retired"}
	stages         = []string{"scope", "implement", "verify", "review", "handoff"}
	retOutcomes    = []string{"applied", "abstained", "without_recall", "fallback_baseline"}
	reflOutcomes   = []string{"created", "skipped", "rejected", "budget_paused", "error"}
	evalPhases     = []string{"replay", "shadow", "canary"}
	evalDecisions  = []string{"promote", "continue", "reject", "rollback", "pending_post_merge_window", "pending_independent_judge", "not_evaluable"}
	promoActions   = []string{"promote", "rollback", "codify"}
	disputeActions = []string{"not_relevant_here", "stop_lesson", "rollback_adaptation", "undo_dispute", "pause_learning", "resume_learning"}
	workers        = []string{"api", "reflect", "evaluate", "promote", "retention"}
	breakerStates  = []string{"healthy", "tripped"}
	arms           = []string{"candidate", "control", "baseline"}
)

// Set holds all maku_learning_* instruments with bounded repository and model label allow-lists.
type Set struct {
	repos  map[string]bool
	models map[string]bool

	lessons      metric.Int64Gauge
	retrievals   metric.Int64Counter
	reflections  metric.Int64Counter
	evaluations  metric.Int64Counter
	promotions   metric.Int64Counter
	rollbacks    metric.Int64Counter
	disputes     metric.Int64Counter
	costUSD      metric.Float64Counter
	breakerState metric.Int64Gauge
	humanRescue  metric.Int64Counter
	flowDuration metric.Float64Histogram
}

// New constructs a Set on m (falling back to a no-op meter when nil) bounded to the
// configured repositories and logical model aliases.
func New(m metric.Meter, configuredRepos, configuredModels []string) (*Set, error) {
	if m == nil {
		m = noop.NewMeterProvider().Meter(scope)
	}
	s := &Set{
		repos:  make(map[string]bool, len(configuredRepos)),
		models: make(map[string]bool, len(configuredModels)),
	}
	for _, r := range configuredRepos {
		s.repos[r] = true
	}
	for _, mod := range configuredModels {
		s.models[mod] = true
	}
	var err error
	if s.lessons, err = m.Int64Gauge("learning_lessons",
		metric.WithDescription("Learning lessons by repository and lifecycle status")); err != nil {
		return nil, err
	}
	if s.retrievals, err = m.Int64Counter("learning_retrievals_total",
		metric.WithDescription("Pinned recall manifest compilations and resolutions by outcome")); err != nil {
		return nil, err
	}
	if s.reflections, err = m.Int64Counter("learning_reflections_total",
		metric.WithDescription("Salience-triggered reflection passes by outcome")); err != nil {
		return nil, err
	}
	if s.evaluations, err = m.Int64Counter("learning_evaluations_total",
		metric.WithDescription("Independent learning evaluations by phase and frozen decision")); err != nil {
		return nil, err
	}
	if s.promotions, err = m.Int64Counter("learning_promotions_total",
		metric.WithDescription("Atomic variant and claim promotion actions")); err != nil {
		return nil, err
	}
	if s.rollbacks, err = m.Int64Counter("learning_rollbacks_total",
		metric.WithDescription("Previous-hash learning rollbacks by closed reason")); err != nil {
		return nil, err
	}
	if s.disputes, err = m.Int64Counter("learning_disputes_total",
		metric.WithDescription("Human learning dispute and containment actions")); err != nil {
		return nil, err
	}
	if s.costUSD, err = m.Float64Counter("learning_cost_usd_total",
		metric.WithDescription("Settled learning spend in USD by repository, worker, and model alias")); err != nil {
		return nil, err
	}
	if s.breakerState, err = m.Int64Gauge("learning_breaker_state",
		metric.WithDescription("Learning circuit breaker state per repository (1=active state)")); err != nil {
		return nil, err
	}
	if s.humanRescue, err = m.Int64Counter("learning_human_rescue_total",
		metric.WithDescription("Tasks requiring human rescue by repository and experiment arm")); err != nil {
		return nil, err
	}
	if s.flowDuration, err = m.Float64Histogram("learning_flow_duration_seconds",
		metric.WithDescription("Task flow duration in seconds by repository and experiment arm"),
		metric.WithExplicitBucketBoundaries(flowBuckets...)); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Set) boundRepo(repo string) string {
	if s.repos[repo] {
		return repo
	}
	return "other"
}

func (s *Set) boundModel(model string) string {
	if s.models[model] {
		return model
	}
	return "other"
}

func boundEnum(v string, allowed []string) string {
	if slices.Contains(allowed, v) {
		return v
	}
	return "other"
}

// Lessons sets the current lesson count gauge for (repository, status).
func (s *Set) Lessons(ctx context.Context, repo, status string, n int64) {
	s.lessons.Record(ctx, n, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("status", boundEnum(status, lessonStatuses)),
	))
}

// Retrieval counts one recall compilation or stage resolution.
func (s *Set) Retrieval(ctx context.Context, repo, stage, outcome string) {
	s.retrievals.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("stage", boundEnum(stage, stages)),
		attribute.String("outcome", boundEnum(outcome, retOutcomes)),
	))
}

// Reflection counts one salience-filtered reflection pass.
func (s *Set) Reflection(ctx context.Context, repo, outcome string) {
	s.reflections.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("outcome", boundEnum(outcome, reflOutcomes)),
	))
}

// Evaluation counts one independent evaluation verdict.
func (s *Set) Evaluation(ctx context.Context, repo, phase, decision string) {
	s.evaluations.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("phase", boundEnum(phase, evalPhases)),
		attribute.String("decision", boundEnum(decision, evalDecisions)),
	))
}

// Promotion counts one atomic promotion action.
func (s *Set) Promotion(ctx context.Context, repo, action string) {
	s.promotions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("action", boundEnum(action, promoActions)),
	))
}

// Rollback counts one previous-hash rollback by closed reason.
func (s *Set) Rollback(ctx context.Context, repo, reason string) {
	allowed := []string{"human_rollback", "rollback_threshold_breached", "security_containment", "breaker_tripped"}
	s.rollbacks.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("reason", boundEnum(reason, allowed)),
	))
}

// Dispute counts one scoped human dispute/control action.
func (s *Set) Dispute(ctx context.Context, repo, action string) {
	s.disputes.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("action", boundEnum(action, disputeActions)),
	))
}

// CostUSD adds settled USD spend separated from task budgets.
func (s *Set) CostUSD(ctx context.Context, repo, worker, model string, usd float64) {
	if usd <= 0 {
		return
	}
	s.costUSD.Add(ctx, usd, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("worker", boundEnum(worker, workers)),
		attribute.String("model", s.boundModel(model)),
	))
}

// BreakerState sets the repository breaker gauge (1 for active state).
func (s *Set) BreakerState(ctx context.Context, repo, state string, val int64) {
	s.breakerState.Record(ctx, val, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("state", boundEnum(state, breakerStates)),
	))
}

// HumanRescue counts a task requiring human rescue by experiment arm.
func (s *Set) HumanRescue(ctx context.Context, repo, arm string) {
	s.humanRescue.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("arm", boundEnum(arm, arms)),
	))
}

// FlowDuration observes task flow duration in seconds by experiment arm.
func (s *Set) FlowDuration(ctx context.Context, repo, arm string, seconds float64) {
	s.flowDuration.Record(ctx, seconds, metric.WithAttributes(
		attribute.String("repository", s.boundRepo(repo)),
		attribute.String("arm", boundEnum(arm, arms)),
	))
}
