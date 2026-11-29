// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"testing"
)

// The adapter's Socket Mode connection is one gauge, served as maku_slack_socket_state: 1 while Slack's
// hello holds, 0 before it and once the connection ends.
func TestSlackSocketState(t *testing.T) {
	exp, err := NewExporter(SlackBuildInfo, "v0.35.0")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSlackSocket(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, c := range []struct {
		up   bool
		want string
	}{{false, "0"}, {true, "1"}, {false, "0"}} {
		s.State(ctx, c.up)
		got := series(scrape(t, exp.Handler()))
		if got["maku_slack_socket_state"] != c.want {
			t.Fatalf("after State(%v): maku_slack_socket_state = %q, want %s: %v", c.up, got["maku_slack_socket_state"], c.want, got)
		}
		if _, ok := got["slack_socket_state"]; ok {
			t.Fatal("served under its instrument name")
		}
	}
	if _, err := NewSlackSocket(nil); err != nil {
		t.Fatalf("a nil meter: %v", err)
	}
}

// A coordination parent the App could not bind is one count of
// maku_slack_coordination_bind_abandoned_total, on the App's own meter.
func TestSlackCoordinationBindAbandoned(t *testing.T) {
	exp, err := NewExporter(SlackBuildInfo, "v0.35.0")
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewSlackProposals(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	p.CoordinationBindAbandoned(context.Background())
	if got := series(scrape(t, exp.Handler())); got["maku_slack_coordination_bind_abandoned_total"] != "1" {
		t.Fatalf("%v", got)
	}
}
