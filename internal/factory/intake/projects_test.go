// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/projectstart"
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

// begun is project zrhrt6hq, in which sam started issues of this repository at t0.
func begun(issues ...int32) *v1alpha1.Project {
	p := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "zrhrt6hq", Namespace: "agent-system"},
		Spec: v1alpha1.ProjectSpec{Repository: "Smana/cloud-native-ref", Issue: 412}}
	var is []v1alpha1.ProjectStartIssue
	for _, n := range issues {
		is = append(is, v1alpha1.ProjectStartIssue{Repository: "smana/cloud-native-ref", Issue: n})
	}
	projectstart.Begin(p, "Smana", t0, is, 15_000_000)
	return p
}

// The factory App's label starts nothing by itself. On an issue that a project's Start covers, it is the label of
// whoever pressed Start: the record in the Project says so, and nothing on GitHub does.
func TestAProjectsStartBeginsATask(t *testing.T) {
	for name, tc := range map[string]struct {
		given func(p *IssuePoller, f *forgetest.Fake, pr *v1alpha1.Project)
		want  string // the task, or why there is none
	}{
		"a covered issue": {nil, "github:Smana in zrhrt6hq, may step up"},
		"with a workflow chosen for it": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Labels: []string{"factory/ready", "workflow:careful"}})
		}, "github:Smana in zrhrt6hq, may step up, under careful"},
		"with a mixed-case workflow chosen for it (last valid wins)": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Labels: []string{"factory/ready", "workflow:standard", "Workflow:careful", "workflow:unknown"}})
		}, "github:Smana in zrhrt6hq, may step up, under careful"},
		"edited before the Start": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(-time.Minute)})
		}, "github:Smana in zrhrt6hq, may step up"},
		"edited since by someone who may start tasks": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "Smana"})
		}, "github:Smana in zrhrt6hq, may step up"},
		"edited since by someone who may not": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "someone"})
		}, "edited_after_start"},
		"renamed since by someone who may not, then edited by someone who may": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", TitleEditedAt: t0.Add(time.Minute), TitleEditedBy: "someone",
				LastEditedAt: t0.Add(2 * time.Minute), EditedBy: "Smana"})
		}, "edited_after_start"},
		"made a skill request since by someone who may start tasks and maintains nothing": {func(p *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			cfg := p.Cfg.(*config.Config)
			cfg.Repositories[0].Access = config.RepositoryAccess{Start: config.AccessWrite}
			cfg.Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 20}}
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Body: "skill: generate Release notes", LastEditedAt: t0.Add(time.Minute), EditedBy: "dev1"})
		}, "skill_request_not_maintainer"},
		"edited since by an account that is gone": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute)})
		}, "edited_after_start"},
		"an issue the Start does not name": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
			pr.Status.Record.Starts[0].Issues[0].Issue = 414
		}, "unauthorised_labeller"},
		"another repository's issue 413": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
			pr.Status.Record.Starts[0].Issues[0].Repository = "Smana/maku"
		}, "unauthorised_labeller"},
		"a stopped project":               {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) { projectstart.Stop(pr, "Smana", t0) }, "unauthorised_labeller"},
		"after a rebuild, with no record": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) { pr.Status.Record = nil }, "unauthorised_labeller"},
		"someone who may not start tasks here": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
			pr.Status.Record.Starts[0].By = "someone"
		}, "unauthorised_labeller"},
		"someone who cannot write here any more": {func(p *IssuePoller, _ *forgetest.Fake, _ *v1alpha1.Project) {
			p.CanWrite = func(context.Context, string) (bool, error) { return false, nil }
		}, "unauthorised_labeller"},
		"the label of someone else": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
			f.SetEvents(413, forge.LabelEvent{Actor: "someone", Label: "factory/ready", At: t0.Add(time.Minute)})
		}, "unauthorised_labeller"},
		"with projects off": {func(p *IssuePoller, _ *forgetest.Fake, _ *v1alpha1.Project) {
			p.Cfg.(*config.Config).Projects.Label = ""
		}, "unauthorised_labeller"},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetEvents(413, forge.LabelEvent{Actor: factoryBot, Label: "factory/ready", At: t0.Add(2 * time.Minute)})
			f.SetLabeled("factory/ready", forge.Item{Number: 413})
			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim"})
			pr := begun(413)
			p, c := poller(t, f)
			cfg := p.Cfg.(*config.Config)
			cfg.Projects.Label = "maku/project"
			cfg.HarnessProfiles = map[string]config.HarnessProfile{"standard": {}, "careful": {}}
			p.Projects, p.Now = c, func() time.Time { return t0.Add(time.Hour) }
			if tc.given != nil {
				tc.given(p, f, pr)
			}
			if err := c.Create(t.Context(), pr); err != nil {
				t.Fatal(err)
			}
			if err := p.Poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			got := strings.Join(f.Comments(413), "; ")
			for _, tk := range tasks(t, c) {
				got = tk.Spec.Source.RequestedBy
				if by := tk.Spec.Project; by != nil && by.Start.Time.Equal(t0) && tk.Labels[v1alpha1.LabelProject] == by.Name {
					got += " in " + by.Name
				}
				if in := tk.Spec.Intake; in != nil && in.Login == "Smana" && in.StepUpShown {
					got += ", may step up"
					if in.Profile != "" {
						got += ", under " + in.Profile
					}
				}
			}
			want := tc.want
			if !strings.HasPrefix(want, "github:") {
				want = narrate.Refused(413, tc.want, t0.Add(2*time.Minute)).Body
				got, _, _ = strings.Cut(got, "\n\n<!--")
			}
			if got != want || !slices.Equal(f.Removed(413), []string{"factory/ready"}) {
				t.Fatalf("got  %s\nwant %s, and the label gone: %q", got, want, f.Removed(413))
			}
		})
	}
}

// A Start can be days old. Past the day of whoever pressed it, its issues still get their tasks, which wait for the
// next day.
func TestAProjectsStartOutlivesItsPersonsDay(t *testing.T) {
	l := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: ledger.Prefix + t0.Format(ledger.DayLayout), Namespace: "agent-system"}}
	if err := ledger.SetSpentColumn(l, map[string]int64{"github:smana": 5_000_000}); err != nil {
		t.Fatal(err)
	}
	f := forgetest.NewFake()
	labelled(f, 413, factoryBot)
	p, c := poller(t, f, l, begun(413))
	p.Cfg.(*config.Config).Projects.Label = "maku/project"
	p.Cfg.(*config.Config).Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 5}}
	p.Projects, p.Ledger, p.Now = c, c, func() time.Time { return t0 }
	if err := p.Poll(t.Context()); err != nil || len(tasks(t, c)) != 1 {
		t.Fatalf("err %v, %d tasks, said %q", err, len(tasks(t, c)), f.Comments(413))
	}
}

// No answer is no refusal: the label waits while the Projects or the person's access cannot be read.
func TestAProjectsStartWaitsForAnAnswer(t *testing.T) {
	f := forgetest.NewFake()
	labelled(f, 413, factoryBot)
	p, c := poller(t, f, begun(413))
	p.Cfg.(*config.Config).Projects.Label = "maku/project"
	p.Projects, p.CanWrite = c, func(context.Context, string) (bool, error) { return false, errors.New("502") }
	if err := p.Poll(t.Context()); err == nil || len(tasks(t, c)) != 0 || len(f.Removed(413)) != 0 {
		t.Fatalf("err %v, %d tasks, removed %q", err, len(tasks(t, c)), f.Removed(413))
	}
}
