// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

type fakeSkillCounter struct {
	mu  sync.Mutex
	got []string
}

func (f *fakeSkillCounter) SkillRequest(_ context.Context, kind, outcome string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, kind+"/"+outcome)
}

func TestAMaintainersSkillRequestBecomesASkillTask(t *testing.T) {
	f := forgetest.NewFake()
	labelled(f, 7, "Smana")
	f.SetIssue(forge.Issue{Number: 7, Title: "Skill request: chart changes",
		Body: "skill: generate How to change a chart safely\nlessons: L-3 L-7\n\nFiled from /learning."})
	p, c := poller(t, f)
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := tasks(t, c)
	if len(got) != 1 {
		t.Fatalf("%d tasks", len(got))
	}
	want := &v1alpha1.TaskSkillRequest{Kind: "generate", Sentence: "How to change a chart safely", Lessons: []int{3, 7}}
	if !reflect.DeepEqual(got[0].Spec.SkillRequest, want) {
		t.Fatalf("SkillRequest = %+v, want %+v", got[0].Spec.SkillRequest, want)
	}
}

func TestAMaintainersRemovalBecomesASkillTask(t *testing.T) {
	f := forgetest.NewFake()
	labelled(f, 7, "Smana")
	f.SetIssue(forge.Issue{Number: 7, Title: "Remove the idle skill", Body: "skill: remove idle\n\n## Evidence\n- x"})
	p, c := poller(t, f)
	counter := &fakeSkillCounter{}
	p.Skills = counter
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := tasks(t, c)
	if len(got) != 1 {
		t.Fatalf("%d tasks", len(got))
	}
	want := &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestRemove, Name: "idle"}
	if !reflect.DeepEqual(got[0].Spec.SkillRequest, want) {
		t.Fatalf("SkillRequest = %+v, want %+v", got[0].Spec.SkillRequest, want)
	}
	for _, g := range counter.got {
		if strings.HasSuffix(g, "/refused") {
			t.Fatalf("counted %q", counter.got)
		}
	}
}

func TestAnOrdinaryIssueHasNoSkillRequest(t *testing.T) {
	f := forgetest.NewFake()
	labelled(f, 7, "Smana")
	p, c := poller(t, f)
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := tasks(t, c); len(got) != 1 || got[0].Spec.SkillRequest != nil {
		t.Fatalf("%+v", got)
	}
}

func TestSkillRequestRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		body, labeller string
	}{
		"a broken grammar":        {"skill: generate", "Smana"},
		"an import, not yet on":   {"skill: import a/b skills/x\nroles: implementer", "Smana"},
		"a writer, no maintainer": {"skill: generate Release notes", "dev1"},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			labelled(f, 7, c.labeller)
			f.SetIssue(forge.Issue{Number: 7, Title: "Skill request", Body: c.body})
			p, cl := poller(t, f)
			if c.labeller == "dev1" { // a writer's label passes the door; the request still needs a maintainer
				cfg := p.Cfg.Current()
				cfg.Repositories[0].Access = config.RepositoryAccess{Start: config.AccessWrite}
				cfg.Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 20}}
			}
			counter := &fakeSkillCounter{}
			p.Skills = counter
			if err := p.Poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := len(tasks(t, cl)); n != 0 {
				t.Fatalf("%d tasks, want none", n)
			}
			if cs := f.Comments(7); len(cs) != 1 || !strings.Contains(cs[0], "skill") {
				t.Fatalf("comments %q, want one refusal naming the skill request", cs)
			}
			if len(counter.got) != 1 || !strings.HasSuffix(counter.got[0], "/refused") {
				t.Fatalf("counted %q", counter.got)
			}
		})
	}
}
