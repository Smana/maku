// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The skill request counter is served as maku_factory_skill_requests_total with two closed labels
// and no repository or skill name (skills design, Observability and Trust rules).
func TestSkillRequestsAreCountedWithClosedLabels(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	s.SkillRequest(ctx, "generate", "opened")
	s.SkillRequest(ctx, "generate", "refused")
	s.SkillRequest(ctx, "rewrite", "bogus")

	body := scrape()
	for _, want := range []string{
		`maku_factory_skill_requests_total{kind="generate",outcome="opened"} 1`,
		`maku_factory_skill_requests_total{kind="generate",outcome="refused"} 1`,
		`maku_factory_skill_requests_total{kind="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "agent_factory_skill_requests") {
		t.Fatal("unrenamed agent_factory_skill_requests exposed")
	}
}

func TestANilSetCountsNoSkillRequest(t *testing.T) {
	var s *Set
	s.SkillRequest(t.Context(), "generate", "opened") // must not panic
}
