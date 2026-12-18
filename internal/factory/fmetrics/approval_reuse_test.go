// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"
)

func TestApprovalReuseMetric(t *testing.T) {
	s, scrape := rig(t, nil, nil)
	s.ListRepositories("Smana/maku")
	ctx := WithRepository(t.Context(), "Smana/maku")

	// Nil receiver is safe.
	var nilSet *Set
	nilSet.ApprovalReuse(ctx, "same_files", "reused")

	s.ApprovalReuse(ctx, "same_files", "reused")
	s.ApprovalReuse(ctx, "ci_fix", "max_lines")
	s.ApprovalReuse(ctx, "unknown_rule", "unknown_outcome")

	body := scrape()
	for _, want := range []string{
		`maku_factory_approval_reuses_total{outcome="reused",repository="Smana/maku",rule="same_files"} 1`,
		`maku_factory_approval_reuses_total{outcome="max_lines",repository="Smana/maku",rule="ci_fix"} 1`,
		`maku_factory_approval_reuses_total{outcome="other",repository="Smana/maku",rule="other"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scrape missing %q\nbody:\n%s", want, body)
		}
	}
}
