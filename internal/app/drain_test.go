// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"testing"
)

// /readyz says "shutting down" from the process context ending (a signal) and from Begin, which
// the serve loops call when a listener or the manager dies: that cancels their own context, not
// the process's.
func TestDrainFlag(t *testing.T) {
	for name, c := range map[string]struct {
		act  func(cancel context.CancelFunc, d *drainFlag)
		want bool
	}{
		"nothing happened":          {func(context.CancelFunc, *drainFlag) {}, false},
		"the process was signalled": {func(cancel context.CancelFunc, _ *drainFlag) { cancel() }, true},
		"a serving loop began it":   {func(_ context.CancelFunc, d *drainFlag) { d.Begin() }, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			d := newDrainFlag(ctx)
			c.act(cancel, d)
			if got := d.Draining(); got != c.want {
				t.Fatalf("Draining = %v, want %v", got, c.want)
			}
		})
	}
}
