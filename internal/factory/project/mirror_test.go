// SPDX-License-Identifier: Apache-2.0

package project

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/releases"
)

var umbrellaIssue = forge.Issue{Number: 412, State: "OPEN", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412", Labels: []string{projectLabel}}

// justFiled is sso's rig when Start filed the umbrella a second ago: GitHub's list by label does not show it yet.
func justFiled(t *testing.T, objs ...client.Object) *rig {
	t.Helper()
	r := sso(t, objs...)
	r.gh["acme/platform"].SetLabeled(projectLabel)
	r.gh["acme/platform"].SetIssue(umbrellaIssue)
	return r
}

func TestMirrorReadsAnUmbrellaBeforeAnyPassDid(t *testing.T) {
	r := justFiled(t)
	pr, err := r.p.Mirror(t.Context(), "Acme/Platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	if pr.Name != id("acme/platform", 412) || pr.Spec.Repository != "acme/platform" || fmt.Sprint(issues(pr.Status.Members)) != "[acme/platform#413 acme/web#7]" ||
		pr.Status.Title != "SSO for tenants" || pr.Status.State != v1alpha1.ProjectOpen {
		t.Fatalf("project %s: %+v %+v", pr.Name, pr.Spec, pr.Status)
	}
	if got := r.must("acme/platform", 412); got.Status.Title != pr.Status.Title || len(got.Status.Members) != 2 {
		t.Fatalf("stored: %+v", got.Status)
	}
	r.poll()
	r.must("acme/platform", 412) // the label is on the issue, whatever the list says
	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN"})
	r.poll()
	if r.project("acme/platform", 412) != nil {
		t.Fatal("a project whose umbrella lost its label is kept")
	}
}

// The labels and the comment are the leader's to write, on its next pass.
func TestMirrorWritesNothingOnGitHub(t *testing.T) {
	r := startable(t)
	r.gh["acme/platform"].SetIssue(umbrellaIssue)
	r.press(issue("acme/platform", 413))
	if _, err := r.p.Mirror(t.Context(), "acme/platform", 412); err != nil {
		t.Fatal(err)
	}
	if got := r.wrote(); got != "" {
		t.Fatalf("GitHub took %s", got)
	}
	r.poll()
	if got := r.wrote(); !strings.Contains(got, "acme/platform: factory/ready") {
		t.Fatalf("the leader's pass wrote %q", got)
	}
}

// Mirror does not run release checks (ps.asked=true), so calling it on an existing project
// with a fresh Poller preserves ReleaseDone rather than downgrading it to ReleasePassed.
func TestMirrorPreservesReleaseDone(t *testing.T) {
	r := publishing(t)
	r.gh["acme/platform"].SetIssue(umbrellaIssue)
	r.tag("v1")
	r.after(time.Minute)
	r.after(releases.Settle)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (done v1)", "#8 to do, after acme/platform#413 done (done v1)")

	fresh := *r.p
	fresh.versions = releases.Reader{}
	if _, err := fresh.Mirror(t.Context(), "acme/platform", 412); err != nil {
		t.Fatal(err)
	}
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (done v1)", "#8 to do, after acme/platform#413 done (done v1)")
}

func TestMirrorRefuses(t *testing.T) {
	full := func(t *testing.T) *rig {
		objs := make([]client.Object, MaxOpenProjects)
		for i := range objs {
			objs[i] = existing("acme/web", 100+i, v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen})
		}
		return justFiled(t, objs...)
	}
	for name, tc := range map[string]struct {
		given func(t *testing.T) *rig
		repo  string
		want  error
	}{
		"an issue without the projects label": {func(t *testing.T) *rig {
			r := justFiled(t)
			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN", Labels: []string{"bug"}})
			return r
		}, "acme/platform", ErrNoUmbrella},
		"a closed umbrella": {func(t *testing.T) *rig {
			r := justFiled(t)
			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", Labels: []string{projectLabel}})
			return r
		}, "acme/platform", ErrUmbrellaClosed},
		"a repository that it does not serve": {func(t *testing.T) *rig { return justFiled(t) }, "acme/secret", ErrNoUmbrella},
		"another factory's repository": {func(t *testing.T) *rig {
			r := justFiled(t)
			r.unowned["acme/platform"] = true
			return r
		}, "acme/platform", ErrNoUmbrella},
		"as many open projects as it follows": {full, "acme/platform", ErrTooManyProjects},
		"a tree that GitHub does not give": {func(t *testing.T) *rig {
			r := justFiled(t)
			r.gh["acme/platform"].FailSubIssueLists(errors.New("down"))
			return r
		}, "acme/platform", ErrNotMirrored},
	} {
		t.Run(name, func(t *testing.T) {
			r := tc.given(t)
			if _, err := r.p.Mirror(t.Context(), tc.repo, 412); !errors.Is(err, tc.want) {
				t.Fatalf("%v, want %v", err, tc.want)
			}
		})
	}
	r := full(t)
	if err := r.c.Create(t.Context(), existing("acme/platform", 412, v1alpha1.ProjectStatus{})); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.Mirror(t.Context(), "acme/platform", 412); err != nil {
		t.Fatalf("a project that it follows already: %v", err)
	}
}

// The amount that a person approves for a plan comes from the catalogue, and a Start records the members' ceilings.
// The two are one rule, in a repository that picks its workflow and in one that caps its budget too.
func TestACeilingIsWhatTheCatalogueShows(t *testing.T) {
	workflows, templates, loops := config.ShippedWorkflows()
	cfg := &config.Config{HarnessProfiles: workflows, Templates: templates, Loops: loops,
		Tiers: map[string]config.Tier{"light": {TaskUSD: 2.55}, "standard": {TaskUSD: 5.1}, "frontier": {TaskUSD: 13.6}},
		Repositories: []config.Repository{{Name: "acme/app"}, {Name: "acme/docs", Workflow: config.RepositoryWorkflow{Default: "careful"}},
			{Name: "acme/web", Workflow: config.RepositoryWorkflow{Default: "careful", Budget: "standard"}}}}
	for _, rc := range cfg.Repositories {
		cat, _ := catalogue.Build(cfg, rc.Name, true)
		want := map[string]float64{"": cat.Profiles[cat.DefaultWorkflow].CeilingUSD}
		for _, w := range []string{"quick", "standard", "careful"} {
			want["workflow:"+w] = cat.Profiles[w].CeilingUSD
		}
		for label, usd := range want {
			if got := ceiling(cfg, rc.Name, []string{label}); usd == 0 || got != config.MicroUSD(usd) {
				t.Errorf("%s %q: a Start records %d, the page shows $%.2f", rc.Name, label, got, usd)
			}
		}
	}
}
