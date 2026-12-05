// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The skill request counter is served as maku_factory_skill_requests_total with two closed labels
// and no repository or skill name (skills design, Observability and Trust rules). No path ends a
// request on an internal error (its hydration and its pull request's hooks never block it), so
// "error" is no outcome: it reads "other", as any value outside the label's set does.
func TestSkillRequestsAreCountedWithClosedLabels(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	s.SkillRequest(ctx, "generate", "opened")
	s.SkillRequest(ctx, "generate", "refused")
	s.SkillRequest(ctx, "rewrite", "bogus")
	s.SkillRequest(ctx, "generate", "error")

	body := scrape()
	for _, want := range []string{
		`maku_factory_skill_requests_total{kind="generate",outcome="opened"} 1`,
		`maku_factory_skill_requests_total{kind="generate",outcome="refused"} 1`,
		`maku_factory_skill_requests_total{kind="other",outcome="other"} 1`,
		`maku_factory_skill_requests_total{kind="generate",outcome="other"} 1`,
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

// The skill scan counter has one closed label and no repository; a value outside it reads "other".
// The duration histogram sits on the scan's 3-minute ceiling (D46).
func TestSkillScansAreCountedWithAClosedOutcome(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	for _, o := range []string{"clean", "findings", "high", "failed", "overridden", "unwired", "not_run", "bogus"} {
		s.SkillScan(ctx, o)
	}
	s.SkillScanDuration(ctx, 42)

	body := scrape()
	for _, want := range []string{
		`maku_factory_skill_scans_total{outcome="clean"} 1`,
		`maku_factory_skill_scans_total{outcome="not_run"} 1`,
		`maku_factory_skill_scans_total{outcome="findings"} 1`,
		`maku_factory_skill_scans_total{outcome="high"} 1`,
		`maku_factory_skill_scans_total{outcome="failed"} 1`,
		`maku_factory_skill_scans_total{outcome="overridden"} 1`,
		`maku_factory_skill_scans_total{outcome="unwired"} 1`,
		`maku_factory_skill_scans_total{outcome="other"} 1`,
		`maku_factory_skill_scan_duration_seconds_bucket{le="60"} 1`,
		`maku_factory_skill_scan_duration_seconds_bucket{le="30"} 0`,
		`maku_factory_skill_scan_duration_seconds_bucket{le="180"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
}
