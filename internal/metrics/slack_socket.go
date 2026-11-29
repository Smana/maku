// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// SlackSocket is the Slack adapter's Socket Mode connection, slack_socket_state (served as
// maku_slack_socket_state by the adapter's own exporter): 1 while Slack's hello holds, 0 otherwise. It
// lives on the adapter's meter, never on the broker's Set (R10).
type SlackSocket struct {
	state metric.Int64Gauge
}

// NewSlackSocket makes the gauge on meter; nil means a no-op meter.
func NewSlackSocket(meter metric.Meter) (*SlackSocket, error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	g, err := meter.Int64Gauge("slack_socket_state",
		metric.WithDescription("Whether the Slack adapter's Socket Mode connection is up (1) or not (0)."))
	if err != nil {
		return nil, fmt.Errorf("metrics: slack_socket_state: %w", err)
	}
	return &SlackSocket{state: g}, nil
}

// State records whether the connection is up.
func (s *SlackSocket) State(ctx context.Context, up bool) {
	v := int64(0)
	if up {
		v = 1
	}
	s.state.Record(ctx, v)
}
