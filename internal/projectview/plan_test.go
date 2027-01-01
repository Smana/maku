// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

// spotNodes is a plan of seven issues in three repositories, $5.10 each: four in platform, two in web that need
// what two of the four bring, and one in lib that needs the first of web's. platform and web publish versions.
func spotNodes() (projectwire.Plan, []Planned) {
	issue := func(n int, repository, title string, after ...int) Planned {
		return Planned{PlanIssue: projectwire.PlanIssue{Index: n, Repository: repository, Title: title, Workflow: "standard", MicroUSD: 5_100_000}, After: after, ToStart: true}
	}
	return projectwire.Plan{
		Project: projectwire.PlanProject{Title: "Runs on spot nodes", Repository: platform},
		Repositories: []projectwire.PlanRepository{{Repository: platform, CanStart: true}, {Repository: web, CanStart: true},
			{Repository: lib, CanStart: true}},
	}, []Planned{
		issue(1, platform, "runs: the pool"), issue(2, platform, "factory: read the pool", 1), issue(3, platform, "page: show the node", 1),
		issue(4, platform, "cli: maku run --pool", 1), issue(5, web, "factory: light tasks", 2), issue(6, web, "dashboards: cost by pool", 3),
		issue(7, lib, "nodes: a spot pool", 5),
	}
}

func publishes(repository string) string {
	return map[string]string{platform: v1alpha1.ReleaseWaiting, web: v1alpha1.ReleaseUnseen}[repository]
}

// planText is a plan as its page reads: a line for each release, and for each issue with what it waits for.
func planText(p projectwire.Plan) string {
	var out []string
	for _, s := range p.Steps {
		for _, r := range s.Releases {
			out = append(out, fmt.Sprintf("%d %s %s: %s %s (%d)", s.Number, r.Repository, r.State, r.Title, r.Text, r.WaitedBy))
		}
		for _, is := range s.Issues {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%d #%d %s", s.Number, is.Index, is.Waits)))
		}
	}
	return strings.Join(out, "\n")
}

func TestAPlanHasTheStepsItsProjectWill(t *testing.T) {
	plan, issues := spotNodes()
	got := PlanOf(plan, issues, publishes)
	if want := strings.Join([]string{
		"1 #1",
		"2 #2 Waits for “runs: the pool”",
		"2 #3 Waits for “runs: the pool”",
		"2 #4 Waits for “runs: the pool”",
		"3 acme/platform waiting: You release platform once 2 of its 4 issues are merged. Maku sees the new version by itself. (2)",
		"3 #5 Waits for a platform release with “factory: read the pool”",
		"3 #6 Waits for a platform release with “page: show the node”",
		"4 acme/web unseen: You release web once 1 of its 2 issues is merged. (1)",
		"4 #7 Waits for a web release",
	}, "\n"); planText(got) != want {
		t.Errorf("got\n%s\nwant\n%s", planText(got), want)
	}
	if first := got.Steps[1].Issues[0]; first.Title != "factory: read the pool" || first.Workflow != "standard" || first.MicroUSD != 5_100_000 {
		t.Errorf("issue 2 = %+v", first)
	}

	// Without a version to wait for, a merge is enough, and no release stands between the steps.
	merged := PlanOf(plan, issues, func(string) string { return "" })
	for _, s := range merged.Steps {
		if len(s.Releases) != 0 {
			t.Errorf("step %d has a release: %+v", s.Number, s.Releases)
		}
	}
	if w := merged.Steps[3].Issues[0].Waits; w != "Waits for “factory: light tasks”" {
		t.Errorf("issue 7 %q", w)
	}
}

func TestAReleaseOfAPlanCountsWhatItNeeds(t *testing.T) {
	plan, issues := spotNodes()
	for name, tc := range map[string]struct {
		issues []Planned
		want   string
	}{
		"its only issue": {issues: []Planned{issues[0], {PlanIssue: projectwire.PlanIssue{Index: 2, Repository: web}, After: []int{1}}},
			want: "once its issue is merged. Maku sees the new version by itself."},
		"both of them": {issues: []Planned{issues[0], issues[1], {PlanIssue: projectwire.PlanIssue{Index: 3, Repository: web}, After: []int{1, 2}}},
			want: "once its 2 issues are merged. Maku sees the new version by itself."},
	} {
		got := PlanOf(plan, tc.issues, publishes)
		if r := got.Steps[len(got.Steps)-1].Releases[0]; r.Text != tc.want {
			t.Errorf("%s: %q, want %q", name, r.Text, tc.want)
		}
	}
}

// The words above the button, and the button's.
func TestWhatAStartDoes(t *testing.T) {
	const starts = ", links them in this order, and starts each one when its turn comes."
	others := func(repository string, starters ...string) projectwire.PlanRepository {
		return projectwire.PlanRepository{Repository: repository, CanStartWhy: projectwire.NotMaintainer, Starters: starters}
	}
	for name, tc := range map[string]struct {
		change func(p *projectwire.Plan, issues *[]Planned)
		label  string
		usd    float64
		does   []string
	}{
		"a new project": {label: "Start 7 issues, up to $35.70", usd: 35.7,
			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts}},
		"of one repository": {change: func(_ *projectwire.Plan, is *[]Planned) { *is = (*is)[:4] }, label: "Start 4 issues, up to $20.40", usd: 20.4,
			does: []string{"Maku files an umbrella issue and 4 issues in platform" + starts}},
		"of one issue": {change: func(_ *projectwire.Plan, is *[]Planned) { *is = (*is)[:1] }, label: "Start 1 issue, up to $5.10", usd: 5.1,
			does: []string{"Maku files an umbrella issue and 1 issue in platform" + starts}},
		"a project that exists": {change: func(p *projectwire.Plan, is *[]Planned) {
			p.Project.ID, p.Project.Issue, *is = "zrhrt6hq", 412, (*is)[4:]
		},
			label: "Start 3 issues, up to $15.30", usd: 15.3,
			does: []string{"Maku files 3 issues in 2 repositories under this project, links them in this order, adds $15.30 to the project's amount, and starts each one when its turn comes."}},
		"one repository is not theirs to start": {change: func(p *projectwire.Plan, _ *[]Planned) { p.Repositories[2] = others(lib, "sam", "kim") },
			label: "Start 6 issues, up to $30.60", usd: 30.6,
			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts,
				"You can't start tasks in lib: its issue waits until @sam or @kim starts it from the project's page."}},
		"two issues are not theirs, and nobody is named": {change: func(p *projectwire.Plan, _ *[]Planned) { p.Repositories[1] = others(web) },
			label: "Start 5 issues, up to $25.50", usd: 25.5,
			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts,
				"You can't start tasks in web: its 2 issues wait until a maintainer starts them from the project's page."}},
		"none is theirs to start": {change: func(p *projectwire.Plan, _ *[]Planned) {
			p.Repositories = []projectwire.PlanRepository{others(platform, "ann", "bo", "cy", "di", "ed"), others(web), others(lib, "sam")}
		}, does: []string{"You can't start tasks in platform: ask @ann, @bo, @cy or 2 more.", "You can't start tasks in web: ask a maintainer.",
			"You can't start tasks in lib: ask @sam."}},
		"their GitHub account is not linked": {change: func(p *projectwire.Plan, _ *[]Planned) {
			for i := range p.Repositories {
				p.Repositories[i].CanStart, p.Repositories[i].CanStartWhy = false, "not_linked"
			}
		}, does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts}},
		"a start that was cut": {change: func(p *projectwire.Plan, is *[]Planned) {
			p.Project.Issue = 1230
			for i := range 2 {
				(*is)[i].Filed = &projectwire.PlanFiled{Issue: 1231 + i}
			}
		}, label: "Start 7 issues, up to $35.70", usd: 35.7,
			does: []string{"3 of 8 are filed already. Start files the rest" + starts}},
		"a start that was cut before its end": {change: func(p *projectwire.Plan, is *[]Planned) {
			p.Project.Issue = 1230
			for i := range *is {
				(*is)[i].Filed = &projectwire.PlanFiled{Issue: 1231 + i}
			}
		}, label: "Start 7 issues, up to $35.70", usd: 35.7,
			does: []string{"All 8 are filed already. Start links them in this order, and starts each one when its turn comes."}},
		"one that the developer filed by hand": {change: func(p *projectwire.Plan, is *[]Planned) {
			p.Project.ID, p.Project.Issue, *is = "zrhrt6hq", 412, (*is)[:2]
			(*is)[0].ToStart, (*is)[0].Filed = false, &projectwire.PlanFiled{Issue: 42}
		}, label: "Start 1 issue, up to $5.10", usd: 5.1,
			does: []string{"1 of 2 is filed already. Start files the rest, links them in this order, adds $5.10 to the project's amount, and starts each one when its turn comes."}},
		"it is started": {change: func(p *projectwire.Plan, is *[]Planned) {
			p.Started = true
			for i := range *is {
				(*is)[i].ToStart = false
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			plan, issues := spotNodes()
			if tc.change != nil {
				tc.change(&plan, &issues)
			}
			got := PlanOf(plan, issues, publishes)
			if got.Label != tc.label || got.MicroUSD != int64(tc.usd*1e6+0.5) || !slices.Equal(got.Does, tc.does) {
				t.Errorf("label %q, $%d, does\n%s\nwant %q and\n%s", got.Label, got.MicroUSD, strings.Join(got.Does, "\n"), tc.label, strings.Join(tc.does, "\n"))
			}
		})
	}
}
