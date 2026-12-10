// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func sizeLaneModes() []string { return []string{"shadow", "live"} }

func sizeLaneReasons() []string {
	return []string{
		"small",
		"pinned",
		"source",
		"no_files",
		"too_many_files",
		"no_acceptance",
		"requires",
		"protected",
		"reviewer_earned",
	}
}

func sizeLaneChecks() []string  { return []string{"diff", "budget"} }
func sizeLaneResults() []string { return []string{"held", "outgrew", "fits", "exceeds"} }

type sizeLaneInstruments struct {
	decisions metric.Int64Counter
	outcomes  metric.Int64Counter
}

func (s *Set) registerSizeLane(meter metric.Meter) error {
	var errs []error
	check := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	var err error
	s.sizeLane.decisions, err = meter.Int64Counter("agent_factory_size_lane_decisions_total",
		metric.WithDescription("Size-rule triage verdicts by mode (shadow, live) and closed-set reason."))
	check(err)
	s.sizeLane.outcomes, err = meter.Int64Counter("agent_factory_size_lane_outcomes_total",
		metric.WithDescription("Size-lane follow-up outcomes by mode, check (diff, budget), and result (held, outgrew, fits, exceeds)."))
	check(err)
	return errors.Join(errs...)
}

// SizeLaneDecision counts a triage size-rule verdict by mode and reason (D4, D6).
func (s *Set) SizeLaneDecision(ctx context.Context, mode, reason string) {
	if s == nil {
		return
	}
	s.sizeLane.decisions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("mode", oneOf(mode, sizeLaneModes())),
		attribute.String("reason", oneOf(reason, sizeLaneReasons())),
	))
}

// SizeLaneOutcome counts a small-lane diff or budget outcome by mode, check and result (D5, D6).
func (s *Set) SizeLaneOutcome(ctx context.Context, mode, check, result string) {
	if s == nil {
		return
	}
	s.sizeLane.outcomes.Add(ctx, 1, metric.WithAttributes(
		attribute.String("mode", oneOf(mode, sizeLaneModes())),
		attribute.String("check", oneOf(check, sizeLaneChecks())),
		attribute.String("result", oneOf(result, sizeLaneResults())),
	))
}
