// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func capabilityActions() []string {
	return []string{"list", "request", "approve", "reject", "stop", "event"}
}

func capabilityActionOutcomes() []string {
	return []string{"ok", "refused", "conflict", "error"}
}

func capabilityOperations() []string {
	return []string{"database.health", "logs.read", "infra.plan", "integration.test"}
}

func capabilityOperationStates() []string {
	return []string{"reserved", "completed", "failed", "unknown", "held", "cancelled"}
}

// CapabilityAction counts one capability API or event-intake action by bounded action and outcome.
func (s *Set) CapabilityAction(ctx context.Context, action, outcome string) {
	if s == nil || s.capabilityActions == nil {
		return
	}
	s.capabilityActions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("action", oneOf(action, capabilityActions())),
		attribute.String("outcome", oneOf(outcome, capabilityActionOutcomes())),
	))
}

// CapabilityOperation counts one settled or reserved capability provider operation by bounded
// operation name and outcome state.
func (s *Set) CapabilityOperation(ctx context.Context, operation, state string) {
	if s == nil || s.capabilityOperations == nil {
		return
	}
	s.capabilityOperations.Add(ctx, 1, metric.WithAttributes(
		attribute.String("operation", oneOf(operation, capabilityOperations())),
		attribute.String("state", oneOf(state, capabilityOperationStates())),
	))
}
