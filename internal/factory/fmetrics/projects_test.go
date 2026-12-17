// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The project series are served under maku_factory_, with closed labels and no project,
// repository or issue among them.
func TestProjectsAreCountedWithClosedLabels(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return true })
	s.Projects(ctx, 3, 1)
	s.Projects(ctx, 2, 1) // a gauge: the last pass's count, never a sum
	for _, result := range []string{"ok", "ok", "error", "truncated", "refused", "acme/platform#412"} {
		s.ProjectSync(ctx, result)
	}

	body := scrape()
	for _, want := range []string{
		`maku_factory_projects{state="open"} 2`,
		`maku_factory_projects{state="closed"} 1`,
		`maku_factory_project_sync_total{result="ok"} 2`,
		`maku_factory_project_sync_total{result="error"} 1`,
		`maku_factory_project_sync_total{result="truncated"} 1`,
		`maku_factory_project_sync_total{result="refused"} 1`,
		`maku_factory_project_sync_total{result="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "agent_factory_project") || strings.Contains(body, "acme") {
		t.Fatal("an unrenamed series, or a label carrying a repository")
	}
}

func TestANilSetCountsNoProject(t *testing.T) {
	var s *Set
	s.Projects(t.Context(), 1, 0)
	s.ProjectSync(t.Context(), "ok")
}
