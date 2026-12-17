// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Projects sets how many Project objects the last pass left, by state. The project poller calls
// it on the leader after every pass; no label names a project or a repository.
func (s *Set) Projects(ctx context.Context, open, closed int) {
	if s == nil {
		return
	}
	s.projects.Record(ctx, int64(open), metric.WithAttributes(attribute.String("state", "open")))
	s.projects.Record(ctx, int64(closed), metric.WithAttributes(attribute.String("state", "closed")))
}

// ProjectSync counts one project's result in a pass: ok, error, truncated (members past the
// bound) or refused (past the open-project bound). A value outside the set reads "other".
func (s *Set) ProjectSync(ctx context.Context, result string) {
	if s == nil {
		return
	}
	s.projectSyncs.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", oneOf(result, []string{"ok", "error", "truncated", "refused"}))))
}
