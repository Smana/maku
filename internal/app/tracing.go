// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Smana/maku/internal/mcpobs"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/version"
)

// brokerTraceExport bounds one batch's export: a collector that never answers costs a batch, not
// the exporter's queue.
const brokerTraceExport = 5 * time.Second

// brokerTracing is the broker's tracer provider: the MCP servers' spans, batched over OTLP/gRPC to
// endpoint (host:port), plaintext, as the factory's (the collector's platform port is in-cluster).
// An empty endpoint is the no-op provider: spans cost nothing and nothing leaves. The exporter
// dials lazily, so an unreachable collector loses spans, never the broker's start. The returned
// stop flushes within traceDrain.
func brokerTracing(ctx context.Context, endpoint string) (trace.TracerProvider, func(context.Context), error) {
	if endpoint == "" {
		return noop.NewTracerProvider(), func(context.Context) {}, nil
	}
	exp, err := otlptracegrpc.New(ctx, otlptracegrpc.WithEndpoint(endpoint), otlptracegrpc.WithInsecure())
	if err != nil {
		return nil, nil, fmt.Errorf("otlp trace exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp, sdktrace.WithExportTimeout(brokerTraceExport)),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "maku-broker"),
			attribute.String("service.version", version.Version))))
	return tp, func(ctx context.Context) {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), traceDrain)
		defer cancel()
		_ = tp.Shutdown(dctx) // flushes, then closes the exporter
	}, nil
}

// mcpObserver is server's observer over the broker's tracer provider and metric set: human for
// POST /mcp, run for :8090.
func mcpObserver(server string, tp trace.TracerProvider, m *metrics.Set) *mcpobs.Observer {
	return &mcpobs.Observer{Server: server, Tracer: tp.Tracer("github.com/Smana/maku/internal/mcpobs"), Calls: m, Now: time.Now}
}
