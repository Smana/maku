// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/narrate"
)

// The trigger label on a project's umbrella starts nothing: the label is removed and the issue
// gets one comment, however many passes see it.
func TestProjectUmbrellaNeverBecomesATask(t *testing.T) {
	for name, tc := range map[string]struct {
		projects string   // projects.label
		labels   []string // the issue's
		refused  bool
	}{
		"an umbrella is refused, whatever the label's case": {"maku/project", []string{"factory/ready", "Maku/Project"}, true},
		"an ordinary issue becomes a task":                  {"maku/project", []string{"factory/ready", "bug"}, false},
		"with projects off, the label means nothing":        {"", []string{"factory/ready", "maku/project"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			labelled(f, 412, "Smana")
			f.SetIssue(forge.Issue{Number: 412, Title: "SSO for tenants", Body: "Tenants sign in with their own identity provider.", Labels: tc.labels})
			p, c := poller(t, f)
			p.Cfg.(*config.Config).Projects.Label = tc.projects
			for range 2 {
				if err := p.Poll(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			ts := tasks(t, c)
			if !tc.refused {
				if len(ts) != 1 {
					t.Fatalf("%d tasks, want the issue's", len(ts))
				}
				return
			}
			if len(ts) != 0 || !slices.Contains(f.Removed(412), "factory/ready") {
				t.Fatalf("%d tasks, removed %q: want no task and the trigger label gone", len(ts), f.Removed(412))
			}
			said := 0
			for _, body := range f.Comments(412) {
				if strings.Contains(body, narrate.Reason(reasonProjectUmbrella)) {
					said++
				}
			}
			if said != 1 {
				t.Fatalf("%d comments carry the reason, want one: %q", said, f.Comments(412))
			}
		})
	}
}
