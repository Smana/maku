// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"
	"slices"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func credProviderFormats() []string { return []string{"bearer", "git_basic"} }
func credProviderRoles() []string {
	return []string{"implementer", "reviewer", "tester", "triager", "unknown"}
}
func credProviderResults() []string {
	return []string{"ok", "denied", "not_live", "scope_mismatch", "error"}
}

// CredProviderRequest counts one Substrate CredentialProvider FetchSecret call
// by format (bearer, git_basic, or other), role (implementer, reviewer, tester,
// triager, or unknown), and result (ok, denied, not_live, scope_mismatch, error,
// or other).
func (s *Set) CredProviderRequest(ctx context.Context, format, role, result string) {
	if s == nil || s.credProviderRequests == nil {
		return
	}
	if format == "git-basic" {
		format = "git_basic"
	}
	normRole := "unknown"
	if slices.Contains(credProviderRoles(), role) {
		normRole = role
	}
	s.credProviderRequests.Add(ctx, 1, metric.WithAttributes(
		attribute.String("format", oneOf(format, credProviderFormats())),
		attribute.String("role", normRole),
		attribute.String("result", oneOf(result, credProviderResults())),
	))
}
