// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
)

func ffacts(seq int64, f envelope.TaskFacts) envelope.Event {
	return fev(seq, "", envelope.StateChanged, fSys, envelope.TaskStatePayload(f))
}

func fat(seq int64) time.Time { return time.Unix(1_760_000_000+seq, 0).UTC() }

func frun(id, role, persona string, seq int64) envelope.RunFact {
	return envelope.RunFact{ID: id, Role: role, Persona: persona, StartedAt: fat(seq)}
}

// fruns joins one run per role, in order, at seq 1, 11, 21…, and the facts listing them last.
func fruns(f envelope.TaskFacts, runs ...envelope.RunFact) []envelope.Event {
	var evs []envelope.Event
	for i, r := range runs {
		seq := int64(i*10 + 1)
		runs[i].StartedAt = fat(seq)
		evs = append(evs, fjoin(seq, r.ID, r.Role))
	}
	f.Runs = runs
	return append(evs, ffacts(int64(len(runs)*10+1), f))
}

func personas(fl *Flow) []string {
	var out []string
	for _, n := range fl.Nodes {
		out = append(out, n.Persona)
	}
	return out
}

func TestTheStripNamesDoneRunningAndPlanned(t *testing.T) {
	f := &Flow{Plan: []string{"scoper", "implementer", "reviewer"}, Nodes: []FlowNode{
		{Persona: "scoper", Outcome: "succeeded"},
		{Persona: "implementer"},
	}}
	if got, want := Strip(f), "scoper ✓ · implementer ● · reviewer ○"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTheStripUsesThePersonaNotTheRole(t *testing.T) {
	f := &Flow{Nodes: []FlowNode{{Persona: "scoper", Role: "triager", Outcome: "succeeded"}}}
	if got := Strip(f); strings.Contains(got, "triager") || got != "scoper ✓" {
		t.Fatalf("got %q", got)
	}
}

func TestMostSteered(t *testing.T) {
	steer := func(seq int64) envelope.Event {
		return envelope.Event{
			V: 1, Seq: seq, Type: envelope.Message, TS: fat(seq),
			Actor:   envelope.Actor{Kind: envelope.ActorHuman, ID: "human:dev1"},
			Payload: []byte(`{"text":"try again","delivery":"steering"}`),
		}
	}
	st := Fold([]envelope.Event{
		fjoin(1, "a", "implementer"),
		steer(2),
		steer(3),
		fleft(4, "a"),
		fjoin(5, "b", "reviewer"),
		steer(6),
		fleft(7, "b"),
	})
	if got := st.MostSteered(); got != 2 {
		t.Fatalf("MostSteered = %d, want 2", got)
	}
}

func TestFlowView(t *testing.T) {
	plan := []string{"scoper", "tester", "implementer", "reviewer"}
	many := make([]envelope.Event, 0, 22)
	manyFacts := make([]envelope.RunFact, 0, 20)
	for i := range 21 {
		id := fmt.Sprintf("run%05d", i)
		many = append(many, fjoin(int64(i+1), id, "implementer"))
		if i > 0 {
			manyFacts = append(manyFacts, envelope.RunFact{ID: id, Role: "implementer", Persona: "fixer", StartedAt: fat(int64(i + 1))})
		}
	}
	many = append(many, ffacts(30, envelope.TaskFacts{Phase: "Implementing", Runs: manyFacts}))

	tests := []struct {
		name  string
		evs   []envelope.Event
		check func(t *testing.T, fl *Flow)
	}{
		{"no task, one run", []envelope.Event{fjoin(1, "a", "implementer")},
			func(t *testing.T, fl *Flow) {
				if fl != nil {
					t.Fatalf("flow = %+v", fl)
				}
			}},
		{"no task, two runs", []envelope.Event{fjoin(1, "a", "implementer"), fleft(2, "a"), fjoin(3, "b", "reviewer")},
			func(t *testing.T, fl *Flow) {
				if fl == nil || !slices.Equal(personas(fl), []string{"implementer", "reviewer"}) || fl.Plan != nil || fl.Ghosts != nil {
					t.Fatalf("flow = %+v", fl)
				}
			}},
		{"no task, a run that left has ended at its leaving", []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "reviewer"), fleft(3, "a")},
			func(t *testing.T, fl *Flow) {
				if a := fl.Nodes[0]; a.ToSeq != 3 || !a.EndedAt.Equal(fat(3)) {
					t.Fatalf("a = %+v", a)
				}
				if b := fl.Nodes[1]; b.ToSeq != 0 || !b.EndedAt.IsZero() {
					t.Fatalf("b = %+v", b)
				}
			}},
		{"a run that left before its facts say so has ended; the facts' end wins once they do", func() []envelope.Event {
			told := frun("b", "reviewer", "reviewer", 2)
			told.EndedAt = fat(9)
			evs := []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "reviewer"), fleft(5, "a"), fleft(6, "b")}
			return append(evs, ffacts(7, envelope.TaskFacts{Phase: "Reviewing", Runs: []envelope.RunFact{frun("a", "implementer", "implementer", 1), told}}))
		}(), func(t *testing.T, fl *Flow) {
			if !fl.Nodes[0].EndedAt.Equal(fat(5)) || !fl.Nodes[1].EndedAt.Equal(fat(9)) {
				t.Fatalf("nodes = %+v", fl.Nodes)
			}
		}},
		{"a task with no run yet", []envelope.Event{ffacts(1, envelope.TaskFacts{Phase: "Triaged", Plan: plan})},
			func(t *testing.T, fl *Flow) {
				if fl == nil || len(fl.Nodes) != 0 || fl.Nodes == nil || !slices.Equal(fl.Ghosts, plan) {
					t.Fatalf("flow = %+v", fl)
				}
			}},
		{"persona from the facts", fruns(envelope.TaskFacts{Phase: "Reviewing"}, frun("a", "reviewer", "security-reviewer", 0)),
			func(t *testing.T, fl *Flow) {
				if !slices.Equal(personas(fl), []string{"security-reviewer"}) || fl.Nodes[0].Role != "reviewer" {
					t.Fatalf("nodes = %+v", fl.Nodes)
				}
			}},
		{"an old scoper", append(fruns(envelope.TaskFacts{Phase: "Implementing"}, frun("a", "triager", "", 0)),
			fhandoff(50, "a", envelope.HandoffPayload{Summary: "s", Scope: &envelope.Scope{}})),
			func(t *testing.T, fl *Flow) {
				if !slices.Equal(personas(fl), []string{"scoper"}) {
					t.Fatalf("personas = %v", personas(fl))
				}
			}},
		{"ghosts", fruns(envelope.TaskFacts{Phase: "Implementing", Plan: plan}, frun("a", "triager", "scoper", 0), frun("b", "tester", "tester", 0)),
			func(t *testing.T, fl *Flow) {
				if !slices.Equal(fl.Ghosts, []string{"implementer", "reviewer"}) || !slices.Equal(fl.Plan, plan) {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"a skipped step", fruns(envelope.TaskFacts{Phase: "Implementing", Plan: plan}, frun("a", "triager", "scoper", 0), frun("b", "implementer", "implementer", 0)),
			func(t *testing.T, fl *Flow) {
				if !slices.Equal(fl.Ghosts, []string{"reviewer"}) {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"no ghosts once terminal", fruns(envelope.TaskFacts{Phase: "Done", Plan: plan}, frun("a", "triager", "scoper", 0)),
			func(t *testing.T, fl *Flow) {
				if len(fl.Ghosts) != 0 {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"no ghosts once merged and verifying, the auto-merge's path to Done", fruns(envelope.TaskFacts{Phase: "Verifying", Plan: plan}, frun("a", "implementer", "implementer", 0)),
			func(t *testing.T, fl *Flow) {
				if len(fl.Ghosts) != 0 {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"ghosts stay while the merge can still fail back", fruns(envelope.TaskFacts{Phase: "AutoMerging", Plan: plan}, frun("a", "implementer", "implementer", 0)),
			func(t *testing.T, fl *Flow) {
				if !slices.Equal(fl.Ghosts, []string{"reviewer"}) {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"no ghosts under an approved split: the parts do the work", fruns(envelope.TaskFacts{Phase: "Split", Plan: plan, Split: &envelope.SplitFact{Of: 2}}, frun("a", "triager", "scoper", 0)),
			func(t *testing.T, fl *Flow) {
				if len(fl.Ghosts) != 0 {
					t.Fatalf("ghosts = %v", fl.Ghosts)
				}
			}},
		{"rounds", func() []envelope.Event {
			rev := frun("b", "reviewer", "reviewer", 0)
			rev.Verdict = "changes"
			return fruns(envelope.TaskFacts{Phase: "Reviewing"}, frun("a", "implementer", "implementer", 0), rev,
				frun("c", "implementer", "implementer", 0), frun("d", "reviewer", "reviewer", 0))
		}(), func(t *testing.T, fl *Flow) {
			var rounds []int
			for _, n := range fl.Nodes {
				rounds = append(rounds, n.Round)
			}
			if !slices.Equal(rounds, []int{1, 1, 2, 2}) {
				t.Fatalf("rounds = %v", rounds)
			}
		}},
		{"edges", func() []envelope.Event {
			ci := frun("e", "implementer", "implementer", 0)
			ci.Trigger = "ci"
			evs := fruns(envelope.TaskFacts{Phase: "Implementing", PR: &envelope.PRFact{Number: 41}},
				frun("a", "triager", "scoper", 0), frun("b", "tester", "tester", 0), frun("c", "implementer", "implementer", 0),
				frun("d", "reviewer", "reviewer", 0), ci)
			return append(evs, fhandoff(60, "a", envelope.HandoffPayload{Summary: "s", Scope: &envelope.Scope{}}))
		}(), func(t *testing.T, fl *Flow) {
			var edges []string
			for _, n := range fl.Nodes {
				edges = append(edges, n.Edge)
			}
			if want := []string{"", "plan", "failing test", "PR #41", "CI red"}; !slices.Equal(edges, want) {
				t.Fatalf("edges = %q, want %q", edges, want)
			}
		}},
		{"edges by trigger", func() []envelope.Event {
			human := frun("b", "implementer", "implementer", 0)
			human.Trigger = "human"
			rev := frun("c", "reviewer", "reviewer", 0)
			rev.Verdict = "changes"
			retry := frun("e", "implementer", "implementer", 0)
			retry.Trigger = "retry"
			resume := frun("f", "implementer", "implementer", 0)
			resume.Trigger = "resume"
			return fruns(envelope.TaskFacts{Phase: "Implementing"}, frun("a", "implementer", "implementer", 0), human, rev,
				frun("d", "implementer", "implementer", 0), retry, resume)
		}(), func(t *testing.T, fl *Flow) {
			var edges []string
			for _, n := range fl.Nodes {
				edges = append(edges, n.Edge)
			}
			if want := []string{"", "changes requested", "", "changes", "retry", "resumed"}; !slices.Equal(edges, want) {
				t.Fatalf("edges = %q, want %q", edges, want)
			}
		}},
		{"a lost run", func() []envelope.Event {
			lost := frun("a", "implementer", "implementer", 0)
			lost.EndedAt, lost.Outcome = fat(40), envelope.OutcomeLost
			return append([]envelope.Event{fjoin(1, "a", "implementer"), ftool(7, "a", "ok")},
				ffacts(9, envelope.TaskFacts{Phase: "Implementing", Runs: []envelope.RunFact{lost}}))
		}(), func(t *testing.T, fl *Flow) {
			if n := fl.Nodes[0]; n.FromSeq != 1 || n.ToSeq != 7 {
				t.Fatalf("node = %+v", n)
			}
		}},
		{"a superseded run with an outcome and no end time closes its range", func() []envelope.Event {
			over := frun("a", "implementer", "implementer", 0)
			over.Outcome = envelope.OutcomeEnded
			return []envelope.Event{fjoin(1, "a", "implementer"), ftool(7, "a", "ok"), fjoin(8, "b", "implementer"), ftool(9, "b", "ok"),
				ffacts(10, envelope.TaskFacts{Phase: "Implementing", Runs: []envelope.RunFact{over, frun("b", "implementer", "implementer", 8)}})}
		}(), func(t *testing.T, fl *Flow) {
			if a := fl.Nodes[0]; a.Run != "a" || a.ToSeq != 7 {
				t.Fatalf("a = %+v", a)
			}
			if b := fl.Nodes[1]; b.ToSeq != 0 {
				t.Fatalf("b = %+v", b)
			}
		}},
		{"a run rotated out", many, func(t *testing.T, fl *Flow) {
			if len(fl.Nodes) != 20 || fl.Nodes[0].Run != "run00001" {
				t.Fatalf("nodes = %d, first %+v", len(fl.Nodes), fl.Nodes[0])
			}
			for _, n := range fl.Nodes {
				if n.Persona != "fixer" {
					t.Fatalf("node %s persona = %q", n.Run, n.Persona)
				}
			}
		}},
		{"split and parent", []envelope.Event{ffacts(1, envelope.TaskFacts{Phase: "Split",
			Split:  &envelope.SplitFact{Of: 3, Parts: []envelope.PartFact{{Index: 1, Issue: 52, Room: "k2mqx7ba", Outcome: "landed"}}},
			Parent: &envelope.ParentFact{Room: "p4zt6wce", Issue: 40, Index: 2, Of: 3}})},
			func(t *testing.T, fl *Flow) {
				if !reflect.DeepEqual(fl.Split, &envelope.SplitFact{Of: 3, Parts: []envelope.PartFact{{Index: 1, Issue: 52, Room: "k2mqx7ba", Outcome: "landed"}}}) ||
					!reflect.DeepEqual(fl.Parent, &envelope.ParentFact{Room: "p4zt6wce", Issue: 40, Index: 2, Of: 3}) {
					t.Fatalf("split = %+v, parent = %+v", fl.Split, fl.Parent)
				}
			}},
		{"cost and outcome", func() []envelope.Event {
			a := frun("a", "implementer", "implementer", 0)
			a.EndedAt, a.Outcome, a.MicroUSD = fat(5), envelope.OutcomeSucceeded, 820000
			a.Provenance = &envelope.ProvenanceFact{ServedModels: []string{"glm-5.3", "other"}}
			b := frun("b", "reviewer", "reviewer", 0)
			b.Verdict = "approve"
			evs := fruns(envelope.TaskFacts{Phase: "Reviewing"}, a, b)
			return append(evs, fphase(50, "b", map[string]any{"phase": "Running", "model": "kimi-k3"}))
		}(), func(t *testing.T, fl *Flow) {
			a, b := fl.Nodes[0], fl.Nodes[1]
			if a.Outcome != "succeeded" || a.MicroUSD != 820000 || !a.EndedAt.Equal(fat(5)) || a.Model != "" || !slices.Equal(a.Models, []string{"glm-5.3", "other"}) {
				t.Fatalf("a = %+v", a)
			}
			if b.Verdict != "approve" || b.Model != "kimi-k3" {
				t.Fatalf("b = %+v", b)
			}
		}},
		{"model is what the log says was asked, a model name, and never the served one", func() []envelope.Event {
			a := frun("a", "implementer", "implementer", 0)
			a.Provenance = &envelope.ProvenanceFact{ServedModels: []string{"glm-5.3"}}
			b := frun("b", "reviewer", "reviewer", 0)
			b.Provenance = &envelope.ProvenanceFact{ServedModels: []string{"<b>served</b>"}}
			c := frun("c", "reviewer", "reviewer", 0)
			c.Provenance = &envelope.ProvenanceFact{ServedModels: []string{"glm-5.3"}}
			evs := fruns(envelope.TaskFacts{Phase: "Implementing"}, a, b, c)
			return append(evs,
				fphase(50, "a", map[string]any{"phase": "Running", "model": "<img src=x>"}),
				fphase(51, "b", map[string]any{"phase": "Running", "model": "bad model\n"}),
				fphase(52, "c", map[string]any{"phase": "Running", "model": "agent-default"}))
		}(), func(t *testing.T, fl *Flow) {
			if a, b, c := fl.Nodes[0], fl.Nodes[1], fl.Nodes[2]; a.Model != "" || !slices.Equal(a.Models, []string{"glm-5.3"}) || b.Model != "" || c.Model != "agent-default" {
				t.Fatalf("nodes = %+v", fl.Nodes)
			}
		}},
		{"a node names every served model that is a model name, and its effort", func() []envelope.Event {
			a := frun("a", "implementer", "implementer", 0)
			a.Provenance = &envelope.ProvenanceFact{ServedModels: []string{"glm-5.3", "<b>x</b>", "kimi-k3", "m4", "m5", "m6", "m7", "m8", "m9", "m10"}}
			b := frun("b", "reviewer", "reviewer", 0)
			evs := fruns(envelope.TaskFacts{Phase: "Implementing"}, a, b)
			return append(evs, fstatus(50, "a", "xhigh", envelope.OriginHarness))
		}(), func(t *testing.T, fl *Flow) {
			if got := fl.Nodes[0].Models; !slices.Equal(got, []string{"glm-5.3", "kimi-k3", "m4", "m5", "m6", "m7", "m8", "m9"}) {
				t.Fatalf("models = %q", got)
			}
			if fl.Nodes[0].Effort != "xhigh" {
				t.Fatalf("effort = %q", fl.Nodes[0].Effort)
			}
			if b := fl.Nodes[1]; b.Models != nil || b.Effort != "" {
				t.Fatalf("a run with no provenance or status: %+v", b)
			}
		}},
		{"a role that is no persona name draws as unknown",
			fruns(envelope.TaskFacts{Phase: "Implementing"}, frun("a", "impl`[x](https://evil.example) <b>", "", 0)),
			func(t *testing.T, fl *Flow) {
				if fl.Nodes[0].Persona != "unknown" {
					t.Fatalf("persona = %q", fl.Nodes[0].Persona)
				}
			}},
		{"a judge's last verdict is one of three", []envelope.Event{fjoin(1, "a", "implementer"), fjudge(2, "a", "met"),
			fjoin(3, "b", "implementer"), fjudge(4, "b", "<script>")},
			func(t *testing.T, fl *Flow) {
				if j := fl.Nodes[0].Judge; j == nil || *j != (JudgeMark{Count: 1, Last: "met"}) {
					t.Fatalf("a judge = %+v", j)
				}
				if j := fl.Nodes[1].Judge; j == nil || *j != (JudgeMark{Count: 1, Last: ""}) {
					t.Fatalf("b judge = %+v", j)
				}
			}},
		{"no judge, no mark", []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "implementer")},
			func(t *testing.T, fl *Flow) {
				if fl.Nodes[0].Judge != nil {
					t.Fatalf("judge = %+v", fl.Nodes[0].Judge)
				}
			}},
		{"reason and handoff", func() []envelope.Event {
			return append(fruns(envelope.TaskFacts{Phase: "Reviewing"}, frun("a", "implementer", "implementer", 0)),
				fhandoff(50, "a", envelope.HandoffPayload{Summary: "Fixed it\nmore"}),
				fphase(51, "a", map[string]any{"phase": "Failed", "reason": "stalled"}))
		}(), func(t *testing.T, fl *Flow) {
			if n := fl.Nodes[0]; n.Reason != "stalled" || n.Handoff != "Fixed it" {
				t.Fatalf("node = %+v", n)
			}
		}},
		{"a reason is 64 bytes of plain text", []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "implementer"),
			fphase(3, "a", map[string]any{"phase": "Failed", "reason": "a\x1b[31m\u202ered\nline" + strings.Repeat("é", 40)})},
			func(t *testing.T, fl *Flow) {
				got := fl.Nodes[0].Reason
				if len(got) > 64 || strings.ContainsFunc(got, func(r rune) bool { return envelope.Control(r) || r == '\n' || r == '\t' }) ||
					!strings.HasPrefix(got, "a[31mred line") || !strings.HasSuffix(got, "é") {
					t.Fatalf("reason = %q (%d bytes)", got, len(got))
				}
			}},
		{"a handoff is one line of plain text, whatever room_handoff let through", []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "implementer"),
			fhandoff(3, "a", envelope.HandoffPayload{Summary: "\u202eok\u200b\tdone\u2066" + strings.Repeat("é", 200) + "\nsecond"}),
			fhandoff(4, "b", envelope.HandoffPayload{Summary: "one\u2028two\r\nthree"})},
			func(t *testing.T, fl *Flow) {
				got := fl.Nodes[0].Handoff
				if !strings.HasPrefix(got, "ok done") || len([]rune(got)) != 120 || strings.ContainsFunc(got, envelope.Control) {
					t.Fatalf("handoff = %q", got)
				}
				if got := fl.Nodes[1].Handoff; got != "one" {
					t.Fatalf("a line separator ends the line: %q", got)
				}
			}},
		{"every free-text field of a node is plain text", func() []envelope.Event {
			const evil = "x\u202e\u200b\x1b[2J\n"
			a := envelope.RunFact{ID: "a", Role: "impl" + evil, Verdict: "ok" + evil, Outcome: "ended" + evil, StartedAt: fat(1)}
			return []envelope.Event{
				fev(1, "", envelope.StateChanged, envelope.Actor{Kind: envelope.ActorHuman, ID: "github:ana" + evil},
					envelope.StatePayload("run_requested", map[string]any{"runId": "a"})),
				fjoin(2, "a", "implementer"),
				ffacts(3, envelope.TaskFacts{Phase: "Implementing", Runs: []envelope.RunFact{a}}),
			}
		}(), func(t *testing.T, fl *Flow) {
			n := fl.Nodes[0]
			for name, v := range map[string]string{"role": n.Role, "verdict": n.Verdict, "outcome": n.Outcome, "startedBy": n.StartedBy} {
				if strings.ContainsFunc(v, func(r rune) bool { return envelope.Control(r) || r == '\n' }) {
					t.Errorf("%s = %q", name, v)
				}
			}
		}},
		{"the flow is marked untrusted, as the notes are", []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "implementer")},
			func(t *testing.T, fl *Flow) {
				if !fl.Untrusted {
					t.Fatal("flow not marked untrusted")
				}
			}},
		{"a person's run", []envelope.Event{
			fev(1, "", envelope.StateChanged, envelope.Actor{Kind: envelope.ActorHuman, ID: "github:ana"},
				envelope.StatePayload("run_requested", map[string]any{"runId": "b"})),
			fjoin(2, "a", "implementer"), fjoin(3, "b", "implementer")},
			func(t *testing.T, fl *Flow) {
				if fl.Nodes[1].StartedBy != "github:ana" || fl.Nodes[0].StartedBy != "" {
					t.Fatalf("nodes = %+v", fl.Nodes)
				}
			}},
		{"ordered by start, the log's when the facts have none", func() []envelope.Event {
			late := frun("a", "implementer", "implementer", 0)
			return []envelope.Event{fjoin(1, "a", "implementer"), fjoin(2, "b", "reviewer"),
				ffacts(3, envelope.TaskFacts{Phase: "Implementing", Runs: []envelope.RunFact{{ID: late.ID, Role: late.Role, StartedAt: fat(9)}}})}
		}(), func(t *testing.T, fl *Flow) {
			if fl.Nodes[0].Run != "b" || fl.Nodes[1].Run != "a" || !fl.Nodes[0].StartedAt.Equal(fat(2)) {
				t.Fatalf("nodes = %+v", fl.Nodes)
			}
		}},
		{"a split scoper's edge is split, though its handoff also scopes", append(
			fruns(envelope.TaskFacts{Phase: "Split"}, frun("a", "triager", "scoper", 0), frun("b", "implementer", "implementer", 0)),
			fhandoff(60, "a", envelope.HandoffPayload{Summary: "s", Scope: &envelope.Scope{}, Split: &envelope.Split{}})),
			func(t *testing.T, fl *Flow) {
				if fl.Nodes[1].Edge != "split" {
					t.Fatalf("edge = %q", fl.Nodes[1].Edge)
				}
			}},
		{"milestones", fruns(envelope.TaskFacts{Phase: "AwaitingCI"}, frun("a", "implementer", "implementer", 0)),
			func(t *testing.T, fl *Flow) {
				if len(fl.Milestones) != 1 || fl.Milestones[0].Phase != "AwaitingCI" {
					t.Fatalf("milestones = %+v", fl.Milestones)
				}
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := View(Fold(tt.evs), "r", "https://rooms.example/r/r", policy.Subject{Kind: envelope.ActorHuman}, GitHubStanding{}, 0, fat(100))
			tt.check(t, s.Flow)
		})
	}
}

func TestARoomSealedMidRunHasNoGhosts(t *testing.T) {
	plan := []string{"implementer", "reviewer"}
	for name, seal := range map[string]envelope.Event{
		"closed": fev(90, "", envelope.StateChanged, fSys, envelope.StatePayload("room_phase", map[string]any{"phase": "Closed"})),
		"full":   fev(90, "", envelope.StateChanged, fSys, envelope.StatePayload("limit", map[string]any{"events": 1000})),
	} {
		t.Run(name, func(t *testing.T) {
			evs := append(fruns(envelope.TaskFacts{Phase: "Implementing", Plan: plan}, frun("a", "implementer", "implementer", 0)), seal)
			s := View(Fold(evs), "r", "u", policy.Subject{Kind: envelope.ActorHuman}, GitHubStanding{}, 0, fat(100))
			if s.Flow == nil || len(s.Flow.Nodes) != 1 || len(s.Flow.Ghosts) != 0 {
				t.Fatalf("flow = %+v", s.Flow)
			}
		})
	}
}

func TestASealedRoomKeepsItsFlow(t *testing.T) {
	evs := append(fruns(envelope.TaskFacts{Phase: "Done"}, frun("a", "implementer", "implementer", 0)),
		fev(90, "", envelope.StateChanged, fSys, envelope.StatePayload("room_phase", map[string]any{"phase": "Closed"})))
	s := View(Fold(evs), "r", "u", policy.Subject{Kind: envelope.ActorHuman}, GitHubStanding{}, 0, fat(100))
	if s.Flow == nil || len(s.Flow.Nodes) != 1 {
		t.Fatalf("flow = %+v", s.Flow)
	}
}

func TestAParentsStripSummarisesItsParts(t *testing.T) {
	split := &envelope.SplitFact{
		Of: 3,
		Parts: []envelope.PartFact{
			{
				Index: 1, Issue: 11, Room: "aaaaaaaa", Outcome: "landed",
				State: "merged", Phase: "Done", CostMicroUSD: 420_000,
				Strip: "implementer ✓ · reviewer ✓",
				Runs: []envelope.PartRunFact{
					{ID: "r1", Role: "implementer", Persona: "implementer", Outcome: envelope.OutcomeSucceeded, MicroUSD: 300_000},
					{ID: "r2", Role: "reviewer", Persona: "reviewer", Outcome: envelope.OutcomeSucceeded, Verdict: "approve", MicroUSD: 120_000},
				},
			},
			{
				Index: 2, Issue: 12, Room: "bbbbbbbb",
				State: "working", Phase: "Implementing", CostMicroUSD: 180_000,
				Strip: "implementer ● · reviewer ○",
				Runs:  []envelope.PartRunFact{{ID: "r3", Role: "implementer", Persona: "implementer"}},
			},
			{
				Index: 3, Issue: 13, Room: "cccccccc",
				State: "waiting", Phase: "Triaged", DependsOn: []int{12},
			},
		},
	}
	sc := frun("s1", "triager", "scoper", 0)
	sc.Outcome = envelope.OutcomeSucceeded
	evs := fruns(envelope.TaskFacts{Phase: "Split", Split: split}, sc)
	s := View(Fold(evs), "parent01", "https://rooms.example/r/parent01", policy.Subject{Kind: envelope.ActorHuman}, GitHubStanding{}, 0, fat(100))
	if s.Flow == nil || s.Flow.Split == nil || len(s.Flow.Split.Parts) != 3 {
		t.Fatalf("flow = %+v", s.Flow)
	}
	if p0 := s.Flow.Split.Parts[0]; p0.State != "merged" || p0.CostMicroUSD != 420_000 || p0.Strip != "implementer ✓ · reviewer ✓" || len(p0.Runs) != 2 {
		t.Fatalf("part 0 = %+v", p0)
	}
	if p2 := s.Flow.Split.Parts[2]; !slices.Equal(p2.DependsOn, []int{12}) {
		t.Fatalf("part 2 = %+v", p2)
	}
	if got, want := SplitSummary(s.Flow.Split), "3 parts: 1 merged · 1 working · 1 waiting for #12"; got != want {
		t.Fatalf("SplitSummary = %q, want %q", got, want)
	}
	if got, want := Strip(s.Flow), "scoper ✓ · 3 parts: 1 merged · 1 working · 1 waiting for #12"; got != want {
		t.Fatalf("Strip = %q, want %q", got, want)
	}
	// Hostile fields in unvalidated room log events are scrubbed when folded into Flow.Split.
	evil := &envelope.SplitFact{
		Of: 2,
		Parts: []envelope.PartFact{{
			Index: 1, Issue: 11, Room: "aaaaaaaa",
			State: "working\u202e\n", Strip: "impl \x1b[31m✓\nnext",
			Runs: []envelope.PartRunFact{{ID: "r1", Role: "implementer", Persona: "Bad Persona"}},
		}},
	}
	es := View(Fold([]envelope.Event{ffacts(1, envelope.TaskFacts{Phase: "Split", Split: evil})}), "r", "u", policy.Subject{Kind: envelope.ActorHuman}, GitHubStanding{}, 0, fat(100))
	if got := es.Flow.Split.Parts[0]; strings.ContainsAny(got.Strip, "\x1b\n") || got.Runs[0].Persona != "unknown" {
		t.Fatalf("unscrubbed part = %+v", got)
	}
}

func TestStripWithDurations(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	fl := &Flow{
		Nodes: []FlowNode{
			{Role: "implementer", Outcome: envelope.OutcomeSucceeded, StartedAt: t0, EndedAt: t0.Add(28 * time.Minute)},
			{Role: "triager", Persona: "scoper", Outcome: envelope.OutcomeSucceeded, StartedAt: t0.Add(28 * time.Minute), EndedAt: t0.Add(31 * time.Minute)},
			{Role: "implementer", Outcome: envelope.OutcomeSucceeded, StartedAt: t0.Add(31 * time.Minute), EndedAt: t0.Add(47 * time.Minute)},
			{Role: "reviewer", Outcome: envelope.OutcomeSucceeded, StartedAt: t0.Add(47 * time.Minute), EndedAt: t0.Add(69 * time.Minute)},
		},
	}
	if got, want := StripWithDurations(fl), "implementer ✓ 28m · scoper ✓ 3m · implementer ✓ 16m · reviewer ✓ 22m"; got != want {
		t.Fatalf("StripWithDurations = %q, want %q", got, want)
	}
	if got, want := Strip(fl), "implementer ✓ · scoper ✓ · implementer ✓ · reviewer ✓"; got != want {
		t.Fatalf("Strip must remain unchanged: %q, want %q", got, want)
	}

	// Sub-minute, running, untimed legacy node, and planned ghosts.
	mixed := &Flow{
		Nodes: []FlowNode{
			{Persona: "scoper", Outcome: envelope.OutcomeSucceeded, StartedAt: t0, EndedAt: t0.Add(25 * time.Second)},
			{Role: "implementer", Outcome: envelope.OutcomeSucceeded},
			{Role: "implementer", StartedAt: t0.Add(time.Minute)},
		},
		Ghosts: []string{"reviewer"},
	}
	if got, want := StripWithDurations(mixed), "scoper ✓ <1m · implementer ✓ · implementer ● · reviewer ○"; got != want {
		t.Fatalf("mixed StripWithDurations = %q, want %q", got, want)
	}
}

// D4: team_comment messages never increment FlowNode.Chat and never consume maxHumanMsgs slots.
func TestFoldFlowIgnoresTeamComments(t *testing.T) {
	const a = "aaaa1111"
	human := envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"}
	var st State
	foldFlow(&st, fjoin(1, a, "implementer"))
	// Record one real steering message at seq 2.
	foldFlow(&st, fev(2, "", envelope.Message, human, envelope.MessagePayload{
		Kind: envelope.KindChat, Text: "focus on tests", Delivery: envelope.DeliverySteering,
	}))
	// Flood with more than maxHumanMsgs team_comment events while the run is open.
	for i := range maxHumanMsgs + 10 {
		foldFlow(&st, fev(int64(3+i), "", envelope.Message, human, envelope.MessagePayload{
			Kind: envelope.KindTeamComment, Text: "side chat", Delivery: envelope.DeliveryNone, Via: "web",
		}))
	}
	foldFlow(&st, fleft(int64(3+maxHumanMsgs+10), a))

	n := joinRun(&st.flow, nil, &st.flow.runs[0]).node
	if n.Steered != 1 || n.Chat != 0 {
		t.Fatalf("node steered=%d chat=%d, want steered=1 chat=0 (team_comment must not count or evict human msgs)", n.Steered, n.Chat)
	}
	if len(st.flow.human) != 1 {
		t.Fatalf("flow.human len = %d, want 1", len(st.flow.human))
	}
}
