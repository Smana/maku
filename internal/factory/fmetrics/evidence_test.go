// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestPREvidenceSyncsAreCountedWithClosedLabels(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return true })
	for _, outcome := range []string{"posted", "posted", "updated", "unchanged", "stale", "error", "acme/api#42"} {
		s.PREvidenceSync(ctx, outcome)
	}

	body := scrape()
	for _, want := range []string{
		`maku_factory_pr_evidence_syncs_total{outcome="posted"} 2`,
		`maku_factory_pr_evidence_syncs_total{outcome="updated"} 1`,
		`maku_factory_pr_evidence_syncs_total{outcome="unchanged"} 1`,
		`maku_factory_pr_evidence_syncs_total{outcome="stale"} 1`,
		`maku_factory_pr_evidence_syncs_total{outcome="error"} 1`,
		`maku_factory_pr_evidence_syncs_total{outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "agent_factory_pr_evidence") || strings.Contains(body, "acme") {
		t.Fatal("an unrenamed series, or an unbounded label")
	}
}

func TestANilSetCountsNoPREvidenceSync(t *testing.T) {
	var s *Set
	s.PREvidenceSync(t.Context(), "posted")
}
