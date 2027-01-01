// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/projectstart"
)

// startable is sso's rig with what a Start needs of the config, and three open issues: two of acme/platform, one of
// acme/web.
func startable(t *testing.T) *rig {
	t.Helper()
	r := sso(t)
	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel}, FactoryLogin: "maku-factory[bot]", RoomsURL: "https://maku.example",
		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}},
		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}},
		Repositories:    []config.Repository{{Name: "acme/platform", TriggerLabel: "factory/ready"}, {Name: "acme/web", TriggerLabel: "maku/go"}}}
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0), sub("acme/web", 7, 0))
	for _, f := range r.gh {
		f.Author = "maku-factory[bot]"
		f.SetPublic(true)
	}
	r.poll()
	return r
}

// press is a Start of issues by sam, for $15.
func (r *rig) press(issues ...v1alpha1.ProjectStartIssue) v1alpha1.ProjectStart {
	r.t.Helper()
	var start v1alpha1.ProjectStart
	if err := Change(r.t.Context(), r.c, r.must("acme/platform", 412), func(p *v1alpha1.Project) error {
		start = *projectstart.Begin(p, "sam", r.now, issues, 15*usd)
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	return start
}

func issue(repo string, n int32) v1alpha1.ProjectStartIssue {
	return v1alpha1.ProjectStartIssue{Repository: repo, Issue: n}
}

// wrote is what the pass left on GitHub: the labels of each issue, then the umbrella's comments, markers off.
func (r *rig) wrote() string {
	var out []string
	for _, i := range []v1alpha1.ProjectStartIssue{issue("acme/platform", 413), issue("acme/platform", 414), issue("acme/web", 7)} {
		if l := r.gh[i.Repository].Added(int(i.Issue)); len(l) > 0 {
			out = append(out, i.Repository+": "+strings.Join(l, " "))
		}
	}
	for _, c := range r.gh["acme/platform"].Comments(412) {
		text, _, _ := strings.Cut(c, "\n\n<!--")
		out = append(out, text)
	}
	return strings.Join(out, "; ")
}

const pageLink = "[The project page](https://maku.example/projects/"

func TestAStartReachesGitHubOnce(t *testing.T) {
	r := startable(t)
	r.press(issue("acme/platform", 413), issue("acme/web", 7))
	r.after(time.Minute)
	want := "acme/platform: factory/ready; acme/web: maku/go; @sam started #413 and acme/web#7, with up to $15.00. Each one runs once everything " +
		"it waits for is done. " + pageLink + id("acme/platform", 412) + ") says what that is."
	if got := r.wrote(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	st := r.must("acme/platform", 412).Status.Record.Starts[0]
	if !st.Said || st.Issues[0].LabelledAt == nil || st.Issues[1].LabelledAt == nil {
		t.Fatalf("the record does not say so: %+v", st)
	}
	version := r.must("acme/platform", 412).ResourceVersion
	r.after(time.Second)
	if got := r.wrote(); got != want || r.must("acme/platform", 412).ResourceVersion != version {
		t.Fatalf("a second pass wrote again: %s", got)
	}

	// An amount added later is said too, and labels nothing: an issue added since needs its own Start.
	r.press()
	r.after(time.Minute)
	if got := strings.TrimPrefix(r.wrote(), want+"; "); got != "@sam added $15.00 to this project's amount. "+pageLink+id("acme/platform", 412)+") says what is left." {
		t.Fatalf("an added amount: %s", got)
	}
}

// halfway is a GitHub that refuses the comments or the labels of one repository.
type halfway struct {
	Forge
	comments, labels bool
}

func (h *halfway) Comment(ctx context.Context, n int, body string) error {
	if h.comments {
		return errors.New("502")
	}
	return h.Forge.Comment(ctx, n, body)
}

func (h *halfway) AddLabels(ctx context.Context, n int, labels ...string) error {
	if h.labels {
		return errors.New("502")
	}
	return h.Forge.AddLabels(ctx, n, labels...)
}

// GitHub fails halfway: the next pass does what is missing, and nothing twice. The labels come last, since they
// start the work.
func TestAStartThatGitHubFailsHalfway(t *testing.T) {
	r := startable(t)
	h := map[string]*halfway{}
	forges := r.p.Forges
	for repo := range r.gh {
		f, _ := forges(repo)
		h[repo] = &halfway{Forge: f}
	}
	r.p.Forges = func(repo string) (Forge, bool) { f, ok := h[repo]; return f, ok }
	r.press(issue("acme/platform", 413), issue("acme/web", 7))

	h["acme/platform"].comments = true
	r.after(time.Minute)
	if got := r.wrote(); got != "" || r.m.results[resultError] != 1 {
		t.Fatalf("no comment yet, so no label: %q, %v", got, r.m.results)
	}
	h["acme/platform"].comments, h["acme/web"].labels = false, true
	r.after(time.Minute)
	if got := r.wrote(); !strings.HasPrefix(got, "acme/platform: factory/ready; @sam started ") {
		t.Fatalf("one repository refuses its label: %q", got)
	}
	h["acme/web"].labels = false
	r.after(time.Minute)
	if got := r.wrote(); !strings.HasPrefix(got, "acme/platform: factory/ready; acme/web: maku/go; @sam started ") || strings.Count(got, "@sam") != 1 {
		t.Fatalf("the rest: %q", got)
	}
}

func TestWhatAStartDoesNotLabel(t *testing.T) {
	for name, given := range map[string]func(r *rig){
		"while every start is stopped": func(r *rig) { r.p.Stopped = func(context.Context) bool { return true } },
		"once its umbrella is closed": func(r *rig) {
			r.gh["acme/platform"].SetLabeled(projectLabel)
			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: r.now})
		},
		"once it was stopped": func(r *rig) {
			if err := Change(r.t.Context(), r.c, r.must("acme/platform", 412), func(p *v1alpha1.Project) error { projectstart.Stop(p, "sam", r.now); return nil }); err != nil {
				r.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := startable(t)
			r.press(issue("acme/platform", 413))
			given(r)
			r.after(time.Minute)
			if got := r.wrote(); got != "" {
				t.Fatalf("wrote %q", got)
			}
		})
	}
}

// Whoever reads the umbrella issue may not be able to read the other repositories.
func TestTheCommentNamesNoPrivateIssue(t *testing.T) {
	r := startable(t)
	r.gh["acme/web"].SetPublic(false)
	r.press(issue("acme/platform", 413), issue("acme/web", 7))
	r.press()
	r.press(issue("acme/platform", 414))
	r.after(time.Minute)
	comments := r.gh["acme/platform"].Comments(412)
	page := pageLink + id("acme/platform", 412)
	for i, want := range []string{
		"@sam started #413 and 1 issue in another repository. Each one runs once everything it waits for is done. " + page + ") says what that is, and the amount.",
		"@sam added to this project's amount. " + page + ") says what is left.",
		"@sam started #414, with up to $15.00. It runs once everything it waits for is done. " + page + ") says what that is.",
	} {
		if len(comments) <= i || !strings.HasPrefix(comments[i], want+"\n\n<!--") {
			t.Fatalf("comment %d of %q\nwant %s", i, comments, want)
		}
	}
	if slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "acme/web") }) {
		t.Fatalf("a private repository is named: %q", comments)
	}
}
