// SPDX-License-Identifier: Apache-2.0

package stages

import (
	"encoding/json"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
)

// ranIn is a task of a public repository that ended in workflow, hours after the first one, with runs.
func ranIn(workflow string, hours int, runs ...v1alpha1.RunRecord) v1alpha1.Task {
	ended := metav1.NewTime(time.Date(2027, 1, 1, hours, 0, 0, 0, time.UTC))
	return v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: workflow + ended.Format("15")},
		Spec:       v1alpha1.TaskSpec{Repository: "acme/app", DataClass: "public", Template: "pair"},
		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseDone, EndedAt: &ended, Runs: runs,
			Profile: &v1alpha1.ProfileStatus{Name: workflow}},
	}
}

// used is a run of role that read this many thousand tokens.
func used(role string, thousands int64) v1alpha1.RunRecord {
	r := v1alpha1.RunRecord{Role: role, Tokens: thousands * 1000, TokensByKind: v1alpha1.TokenKinds{Input: thousands * 1000}}
	if role == "scoper" {
		r.Role, r.Persona = "triager", role
	}
	return r
}

// WP3: a change of model is priced on the tokens of the last tasks that ended in the workflow. What nobody can tell from
// past tokens is named, never guessed.
func TestAnEstimateOfAChange(t *testing.T) {
	// In micro-USD a token. tier-light has no price.
	perToken := map[string]int64{"gemini-standard": 3, "mistral-light": 1, "agent-default": 2, "kimi-frontier": 5}
	price := func(alias, _ string, tokens v1alpha1.TokenKinds) (int64, bool) {
		p, ok := perToken[alias]
		return p * tokens.Input, ok
	}
	stage := func(role, model, private string, rounds int32) offer.WorkflowStage {
		return offer.WorkflowStage{Stage: offer.Stage{Role: role, Model: model, Effort: "medium", Rounds: rounds}, PrivateModel: private}
	}
	workflow := func(change func(s map[string]*offer.WorkflowStage)) offer.Workflow {
		w := offer.Workflow{Name: "careful", Stages: []offer.WorkflowStage{
			stage("scoper", "gemini-standard", "agent-default", 0), stage("implementer", "agent-default", "", 0),
			stage("judge", "tier-light", "", 2), stage("reviewer", "gemini-standard", "agent-default", 2),
		}}
		by := map[string]*offer.WorkflowStage{}
		for i := range w.Stages {
			by[w.Stages[i].Role] = &w.Stages[i]
		}
		change(by)
		return w
	}
	model := func(role, model, private string) func(map[string]*offer.WorkflowStage) {
		return func(s map[string]*offer.WorkflowStage) { s[role].Model, s[role].PrivateModel = model, private }
	}

	two := []v1alpha1.Task{
		ranIn("careful", 1, used("scoper", 10), used("implementer", 500), used("reviewer", 40), used("reviewer", 20)),
		ranIn("careful", 2, used("scoper", 10), used("implementer", 500)), // it failed before anyone reviewed it
	}
	private := ranIn("careful", 3, used("scoper", 10), used("reviewer", 60))
	private.Spec.DataClass = "internal"
	steppedUp := ranIn("careful", 3, used("implementer", 500), used("reviewer", 1000), used("scoper", 10), used("reviewer", 60))
	steppedUp.Status.RunsBeforeStep = 2
	split := ranIn("careful", 3, used("scoper", 10))
	part := ranIn("careful", 2, used("implementer", 500), used("reviewer", 60))
	part.Spec.Parent, part.Status.Profile = &v1alpha1.Parent{Task: split.Name}, nil // a part runs its parent's workflow, and names none
	uncounted := ranIn("careful", 3, used("reviewer", 60))
	uncounted.Status.Runs[0].TokensByKind = v1alpha1.TokenKinds{}
	running := ranIn("careful", 3, used("reviewer", 60))
	running.Status.Phase = v1alpha1.PhaseReviewing
	review := ranIn("careful", 3, used("reviewer", 60))
	review.Spec.Template = "review"

	for name, tc := range map[string]struct {
		change func(map[string]*offer.WorkflowStage)
		tasks  []v1alpha1.Task
		want   string
	}{
		"a cheaper model, and a task its stage never ran in": {model("reviewer", "mistral-light", "agent-default"), two,
			`{"tasks":2,"usdPerTask":-0.06}`},
		"a dearer one":    {model("scoper", "kimi-frontier", "agent-default"), two, `{"tasks":2,"usdPerTask":0.02}`},
		"nothing changed": {func(map[string]*offer.WorkflowStage) {}, two, `{"tasks":2}`},
		"two stages": {func(s map[string]*offer.WorkflowStage) {
			s["reviewer"].Model, s["scoper"].Model = "mistral-light", "agent-default"
		}, two, `{"tasks":2,"usdPerTask":-0.07}`},
		"one of two models has no price": {func(s map[string]*offer.WorkflowStage) {
			s["reviewer"].Model, s["scoper"].Model = "tier-light", "agent-default"
		}, two, `{"tasks":2,"usdPerTask":-0.01,"unknown":[{"stage":"reviewer","name":"model","unpriced":"tier-light"}]}`},
		"only the last tasks": {model("reviewer", "mistral-light", "agent-default"), append([]v1alpha1.Task{
			ranIn("careful", 4, used("reviewer", 10)), ranIn("careful", 5, used("reviewer", 10))}, two...),
			`{"tasks":2,"usdPerTask":-0.02}`},
		"private code runs on another model": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{private},
			`{"tasks":1,"usdPerTask":0}`},
		"private code follows the change": {model("reviewer", "mistral-light", ""), []v1alpha1.Task{private},
			`{"tasks":1,"usdPerTask":-0.06}`},
		"a task that stepped up into it": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{steppedUp},
			`{"tasks":1,"usdPerTask":-0.12}`},
		"a split is one task": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{part, split},
			`{"tasks":1,"usdPerTask":-0.12}`},
		"not a task of another workflow, a running one or a review": {model("reviewer", "mistral-light", "agent-default"),
			append([]v1alpha1.Task{running, review, ranIn("standard", 9, used("reviewer", 60))}, two...), `{"tasks":2,"usdPerTask":-0.06}`},
		"not a task whose tokens are not told apart": {model("reviewer", "mistral-light", "agent-default"), append([]v1alpha1.Task{uncounted}, two...),
			`{"tasks":2,"usdPerTask":-0.06}`},
		"its stage never ran": {model("reviewer", "mistral-light", "agent-default"), two[1:],
			`{"tasks":1,"unknown":[{"stage":"reviewer","name":"model"}]}`},
		"no task yet": {model("reviewer", "mistral-light", "agent-default"), nil,
			`{"tasks":0,"unknown":[{"stage":"reviewer","name":"model"}]}`},
		"an effort, rounds and the rest": {func(s map[string]*offer.WorkflowStage) {
			s["scoper"].MaxParts, s["reviewer"].Effort, s["reviewer"].Rounds = 4, "high", 1
			s["implementer"].Checks, s["implementer"].Search, s["implementer"].StallSteps = true, true, 80
		}, two, `{"tasks":2,"unknown":[{"stage":"scoper","name":"split"},{"stage":"implementer","name":"checks"},{"stage":"implementer","name":"search"},` +
			`{"stage":"implementer","name":"stall"},{"stage":"reviewer","name":"effort"},{"stage":"reviewer","name":"maxRounds"}]}`},
		"the implementer's model and its judge's": {func(s map[string]*offer.WorkflowStage) {
			s["implementer"].Model, s["judge"].Model = "gemini-standard", "mistral-light"
		}, two, `{"tasks":2,"unknown":[{"stage":"implementer","name":"model","countedWith":"judge"},{"stage":"judge","name":"judge"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			before := workflow(func(map[string]*offer.WorkflowStage) {})
			got, err := json.Marshal(EstimateOf(dryRunTestConfig(), before, workflow(tc.change), tc.tasks, 2, price))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}

	t.Run("a stage more, and no judge", func(t *testing.T) {
		before, after := workflow(func(map[string]*offer.WorkflowStage) {}), workflow(func(map[string]*offer.WorkflowStage) {})
		after.Stages = append([]offer.WorkflowStage{stage("tester", "agent-default", "", 0)}, after.Stages[0], after.Stages[1], after.Stages[3])
		got, _ := json.Marshal(EstimateOf(dryRunTestConfig(), before, after, two, 2, price))
		if want := `{"tasks":2,"unknown":[{"stage":"tester","name":"stages"},{"stage":"judge","name":"judge"}]}`; string(got) != want {
			t.Fatalf("got  %s\nwant %s", got, want)
		}
	})
	t.Run("stages that triage chooses", func(t *testing.T) {
		if got := EstimateOf(dryRunTestConfig(), offer.Workflow{Name: "old"}, workflow(func(map[string]*offer.WorkflowStage) {}), two, 2, price); got != nil {
			t.Fatalf("got %+v, want none", got)
		}
	})
}

// Most of the money goes to the implementer. Its tokens are its own unless a judge or code search works inside its runs,
// on a model of its own.
func TestAnEstimateOfAnImplementersModel(t *testing.T) {
	perToken := map[string]int64{"agent-default": 3, "mistral-light": 1}
	price := func(alias, _ string, tokens v1alpha1.TokenKinds) (int64, bool) {
		p, ok := perToken[alias]
		return p * tokens.Input, ok
	}
	workflow := func(model string, search bool, judge ...string) offer.Workflow {
		w := offer.Workflow{Name: "standard", Stages: []offer.WorkflowStage{{Stage: offer.Stage{Role: "implementer", Model: model, Search: search}}}}
		for _, m := range judge {
			w.Stages = append(w.Stages, offer.WorkflowStage{Stage: offer.Stage{Role: "judge", Model: m}})
		}
		return w
	}
	judged := ranIn("standard", 3, used("implementer", 90))
	judged.Status.Runs[0].JudgeMicroUSD = 1
	mixed := ranIn("standard", 4, used("implementer", 90))
	mixed.Status.Runs[0].Provenance.ServedModels = []string{"glm-5.3", "mistral-small-2603"}
	tasks := []v1alpha1.Task{ranIn("standard", 1, used("implementer", 50), used("reviewer", 10)), ranIn("standard", 2, used("implementer", 30)), judged, mixed}

	for name, tc := range map[string]struct {
		before, after offer.Workflow
		want          string
	}{
		"its tokens are its own": {workflow("agent-default", false), workflow("mistral-light", false), `{"tasks":2,"usdPerTask":-0.08}`},
		"they are its judge's too": {workflow("agent-default", false, "tier-light"), workflow("mistral-light", false, "tier-light"),
			`{"tasks":4,"unknown":[{"stage":"implementer","name":"model","countedWith":"judge"}]}`},
		"they are code search's too": {workflow("agent-default", true), workflow("mistral-light", true),
			`{"tasks":4,"unknown":[{"stage":"implementer","name":"model","countedWith":"search"}]}`},
		"it gets a judge with the change": {workflow("agent-default", false), workflow("mistral-light", false, "tier-light"),
			`{"tasks":2,"usdPerTask":-0.08,"unknown":[{"stage":"judge","name":"judge"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(EstimateOf(dryRunTestConfig(), tc.before, tc.after, tasks, 20, price))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}
