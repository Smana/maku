// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/triage"
)

// #797: a maintainer's model:<alias> and harness:<name> labels move the one run a review or a report
// task has, read on the pull request for a review and on the issue for a report. A refused label is
// narrated there and changes nothing, and a task without one keeps no profile, out of the evaluation.
func TestLabelsPinTheRunOfAReviewAndAReport(t *testing.T) {
	outcomes := map[string]struct {
		role   string
		number int
		rig    func(t *testing.T, labels []string) (*rig, *v1alpha1.Task)
	}{
		config.OutcomeReview: {"reviewer", 42, func(t *testing.T, labels []string) (*rig, *v1alpha1.Task) {
			pr := foreignPR()
			pr.Labels = labels
			return reviewOutcomeRig(t, pr)
		}},
		config.OutcomeReport: {"triager", 7, func(t *testing.T, labels []string) (*rig, *v1alpha1.Task) {
			g, tk := reportRig(t)
			g.f.SetIssue(forge.Issue{Number: 7, Labels: labels})
			return g, tk
		}},
	}
	for name, c := range map[string]struct {
		labels         []string
		actor, class   string
		model, harness string // the run's pin; "" when none is honoured
		said           string // the refusal
	}{
		"a maintainer's model":          {[]string{"model:gemini-standard"}, "smana", "public", "gemini-standard", "", ""},
		"a maintainer's harness":        {[]string{"harness:opencode"}, "smana", "public", "", "opencode", ""},
		"both":                          {[]string{"model:mistral-standard", "harness:opencode"}, "smana", "public", "mistral-standard", "opencode", ""},
		"an outsider's model":           {[]string{"model:gemini-standard"}, "outsider", "public", "", "", "Only a maintainer of this repository can choose the model"},
		"an outsider's harness":         {[]string{"harness:opencode"}, "outsider", "public", "", "", "Only a maintainer"},
		"an unknown alias":              {[]string{"model:nope"}, "smana", "public", "", "", "knows no such model alias"},
		"a provider's on internal work": {[]string{"model:gemini-standard"}, "smana", "internal", "", "", "serves public tasks only"},
		"a workflow label is no pin":    {[]string{"workflow:careful"}, "smana", "public", "", "", ""},
		"no label":                      {nil, "smana", "public", "", "", ""},
	} {
		for outcome, o := range outcomes {
			t.Run(outcome+"/"+name, func(t *testing.T) {
				g, tk := o.rig(t, c.labels)
				g.r.Triage = triage.Classify{Forge: g.f}
				var evs []forge.LabelEvent
				for _, l := range c.labels {
					evs = append(evs, forge.LabelEvent{Actor: c.actor, Label: l, At: now})
				}
				g.f.SetEvents(o.number, evs...)
				if c.class != tk.Spec.DataClass {
					cur := g.task(t)
					cur.Spec.DataClass = c.class
					if err := g.c.Update(t.Context(), cur); err != nil {
						t.Fatal(err)
					}
				}
				tk = g.reconcile(t, tk.Name, 3)
				spec, ok := g.runs.specs[rid(0)]
				if !ok || spec.Role != o.role || len(g.runs.specs) != 1 {
					t.Fatalf("runs %+v in %s/%s, want one %s", g.runs.specs, tk.Status.Phase, tk.Status.Reason, o.role)
				}
				p := tk.Status.Profile
				if c.model == "" && c.harness == "" {
					if p != nil {
						t.Fatalf("profile %+v, want none", p)
					}
				} else if p == nil || p.Cohort != triage.CohortLabeled {
					t.Fatalf("profile %+v, want one in cohort labeled", p)
				}
				if c.model != "" && (p.Model != c.model || !slices.Equal(p.ModelRoles, []string{o.role}) || spec.Model != c.model ||
					tk.Status.Runs[0].Provenance.ModelSource != v1alpha1.ModelSourceLabel) {
					t.Fatalf("profile %+v, run on %q from %q, want %s by the label", p, spec.Model, tk.Status.Runs[0].Provenance.ModelSource, c.model)
				}
				if c.model == "" && tk.Status.Runs[0].Provenance.ModelSource == v1alpha1.ModelSourceLabel {
					t.Fatalf("the run is on %q by a label, want its own model", spec.Model)
				}
				if c.harness != "" && (p.Harness != c.harness || p.HarnessSource != triage.HarnessSourceLabeled || spec.Harness != c.harness) {
					t.Fatalf("profile %+v, run on harness %q, want %s", p, spec.Harness, c.harness)
				}
				if all := strings.Join(g.f.Comments(o.number), "\n"); c.said != "" && !strings.Contains(all, c.said) {
					t.Fatalf("the refusal %q is not narrated on #%d: %s", c.said, o.number, all)
				}
			})
		}
	}
}
