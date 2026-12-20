// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

var substrateStartBuckets = []float64{0.1, 0.25, 0.5, 1, 2, 5, 10, 20, 30, 60, 120}

var (
	substrateAtespaceClasses = map[string]bool{"public": true, "internal": true}
	substrateOps             = map[string]bool{
		"create": true, "resume": true, "suspend": true, "delete": true,
		"egress_create": true, "egress_update": true, "egress_delete": true,
		"tag_create": true, "tag_delete": true,
		"bootstrap": true, "begin_agent": true, "stop": true,
	}
	substrateResults = map[string]bool{
		"ok": true, "already_exists": true, "not_found": true,
		"resource_exhausted": true, "permission_denied": true, "error": true,
	}
	substrateSources        = map[string]bool{"golden": true, "tag": true, "cold": true}
	substrateSandboxClasses = map[string]bool{"gvisor": true, "microvm": true}
)

// BridgeActiveRuns sets rooms_bridge_active_runs on s.
func (s *Set) BridgeActiveRuns(ctx context.Context, n int64) {
	s.bridgeActiveRuns.Record(ctx, n)
}

// NewBridgeActiveRuns registers the rooms_bridge_active_runs gauge on meter (nil means no-op)
// and returns a recorder function. Used by the external maku-bridge Deployment.
func NewBridgeActiveRuns(meter metric.Meter) (func(ctx context.Context, n int64), error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	g, err := meter.Int64Gauge("rooms_bridge_active_runs",
		metric.WithDescription("Live runs currently mirrored by the external bridge."))
	if err != nil {
		return nil, fmt.Errorf("metrics: rooms_bridge_active_runs: %w", err)
	}
	return func(ctx context.Context, n int64) { g.Record(ctx, n) }, nil
}

// Substrate holds the Agent Substrate runtime instruments (rooms_substrate_*, served as
// maku_rooms_substrate_*). Every label vocabulary is closed so runIDs, actorUIDs, and
// repository names never enter a series.
type Substrate struct {
	actorOps     metric.Int64Counter
	actorStart   metric.Float64Histogram
	activeActors metric.Int64Gauge
	activeTags   metric.Int64Gauge
}

// NewSubstrate registers the rooms_substrate_* instruments on meter; nil means a no-op meter.
func NewSubstrate(meter metric.Meter) (*Substrate, error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	s := &Substrate{}
	var errs []error
	check := func(err error) { errs = append(errs, err) }
	var err error
	s.actorOps, err = meter.Int64Counter("rooms_substrate_actor_ops_total",
		metric.WithDescription("Substrate Actor lifecycle operations, by atespace class, operation and result."))
	check(err)
	s.actorStart, err = meter.Float64Histogram("rooms_substrate_actor_start_seconds",
		metric.WithDescription("Time from Actor creation to running harness, by atespace class and snapshot source."),
		metric.WithExplicitBucketBoundaries(substrateStartBuckets...))
	check(err)
	s.activeActors, err = meter.Int64Gauge("rooms_substrate_active_actors",
		metric.WithDescription("Active Substrate Actors, by atespace class and sandbox class."))
	check(err)
	s.activeTags, err = meter.Int64Gauge("rooms_substrate_active_tags",
		metric.WithDescription("Active Substrate snapshot tags, by atespace class."))
	check(err)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("metrics: substrate: %w", err)
	}
	return s, nil
}

// ActorOp counts one Substrate operation with closed labels.
func (s *Substrate) ActorOp(ctx context.Context, atespaceClass, op, result string) {
	s.actorOps.Add(ctx, 1, metric.WithAttributes(
		attribute.String("atespace_class", closed(substrateAtespaceClasses, atespaceClass)),
		attribute.String("op", closed(substrateOps, op)),
		attribute.String("result", closed(substrateResults, result)),
	))
}

// ActorStart records how long an Actor took to start, by atespace class and source (golden, tag, cold).
func (s *Substrate) ActorStart(ctx context.Context, atespaceClass, source string, d time.Duration) {
	s.actorStart.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("atespace_class", closed(substrateAtespaceClasses, atespaceClass)),
		attribute.String("source", closed(substrateSources, source)),
	))
}

// ActiveActors sets the current active Actor count for atespaceClass and sandboxClass.
func (s *Substrate) ActiveActors(ctx context.Context, atespaceClass, sandboxClass string, n int64) {
	s.activeActors.Record(ctx, n, metric.WithAttributes(
		attribute.String("atespace_class", closed(substrateAtespaceClasses, atespaceClass)),
		attribute.String("sandbox_class", closed(substrateSandboxClasses, sandboxClass)),
	))
}

// ActiveTags sets the current active snapshot tag count for atespaceClass.
func (s *Substrate) ActiveTags(ctx context.Context, atespaceClass string, n int64) {
	s.activeTags.Record(ctx, n, metric.WithAttributes(
		attribute.String("atespace_class", closed(substrateAtespaceClasses, atespaceClass)),
	))
}
