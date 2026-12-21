// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"testing"

	"go.opentelemetry.io/otel/metric/noop"
)

func TestCapabilityMetricsBounded(t *testing.T) {
	s, err := New(noop.NewMeterProvider().Meter("test"), nil, "maku", func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	s.CapabilityAction(t.Context(), "request", "ok")
	s.CapabilityAction(t.Context(), "unbounded-label", "unbounded")
	s.CapabilityOperation(t.Context(), "database.health", "completed")
	s.CapabilityOperation(t.Context(), "unknown-op", "weird")
}
