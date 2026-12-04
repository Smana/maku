// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Smana/maku/internal/mcpobs"
	"github.com/Smana/maku/internal/metrics"
)

func TestBrokerTracing(t *testing.T) {
	t.Run("off without an endpoint", func(t *testing.T) {
		tp, stop, err := brokerTracing(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tp.(noop.TracerProvider); !ok {
			t.Fatalf("provider %T, want the no-op one", tp)
		}
		stop(t.Context())
	})
	t.Run("an endpoint builds a provider that dials lazily and stops in time", func(t *testing.T) {
		// Nothing listens there: the exporter dials on the first export, so the start succeeds.
		tp, stop, err := brokerTracing(t.Context(), "127.0.0.1:1")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tp.(*sdktrace.TracerProvider); !ok {
			t.Fatalf("provider %T, want the SDK's", tp)
		}
		_, span := tp.Tracer("test").Start(t.Context(), "mcp tools/list")
		span.End()
		done := make(chan struct{})
		go func() { stop(context.Background()); close(done) }()
		select {
		case <-done:
		case <-time.After(traceDrain + 5*time.Second):
			t.Fatal("stop never returned: an unreachable collector must not hold the drain")
		}
	})
}

func TestMCPObserver(t *testing.T) {
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	o := mcpObserver(mcpobs.ServerRun, noop.NewTracerProvider(), m)
	if o.Server != "run" || o.Tracer == nil || o.Calls == nil || o.Now == nil {
		t.Fatalf("observer %+v", o)
	}
}
