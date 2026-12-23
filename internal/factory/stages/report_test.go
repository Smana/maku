// SPDX-License-Identifier: Apache-2.0

package stages

import (
	"fmt"
	"maps"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

func stage(name string, micro int64, effect string) v1alpha1.StageRecord {
	return v1alpha1.StageRecord{Stage: name, Runs: 1, MicroUSD: micro, Effect: effect}
}

func ended(class, outcome string, st ...v1alpha1.StageRecord) v1alpha1.Task {
	phase := v1alpha1.PhaseDone
	switch outcome {
	case "escalated", "failed":
		phase = v1alpha1.PhaseStopped
	case "closed":
		phase = v1alpha1.PhaseClosed
	}
	var total int64
	for _, s := range st {
		total += s.MicroUSD
	}
	now := metav1.Now()
	return v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "aaaaaaaa"},
		Spec:       v1alpha1.TaskSpec{Repository: "owner/repo", PredictedClass: class},
		Status: v1alpha1.TaskStatus{
			Phase:   phase,
			EndedAt: &now,
			Outcome: outcome,
			Usage:   v1alpha1.Usage{CostMicroUSD: total},
			Stages:  st,
		},
	}
}

func TestTheReportFoldsStagesByClass(t *testing.T) {
	tasks := []v1alpha1.Task{
		ended("docs", "accepted", stage("implement", 400_000, ""), stage("review", 90_000, "approve_agreed")),
		ended("docs", "failed", stage("implement", 2_550_000, ""), v1alpha1.StageRecord{Stage: "plan", Result: "passed"}), // a part's
	}
	rep := Fold("owner/repo", tasks, 500)
	if got := rep.Classes[0].Stage("plan"); got.Tasks != 0 {
		t.Fatalf("a plan no run of the task made: %+v", got)
	}
	if rep.Repository != "owner/repo" || rep.Tasks != 2 || rep.Merged != 1 || len(rep.Classes) != 1 {
		t.Fatalf("rep = %+v", rep)
	}
	c := rep.Classes[0]
	if c.Class != "docs" || c.Tasks != 2 || c.Merged != 1 || c.TypicalUSD != 0 {
		t.Fatalf("%+v", c)
	}
	if got := c.Stage("review").Effects["approve_agreed"]; got != 1 {
		t.Fatalf("review effects %+v", c.Stage("review").Effects)
	}
	if got := c.Stage("implement").USD; got != 2.95 {
		t.Fatalf("implement usd = %v, want 2.95", got)
	}
}

func TestATypicalCostNeedsThirtyMergedTasks(t *testing.T) {
	makeTasks := func(n int) []v1alpha1.Task {
		out := make([]v1alpha1.Task, 0, n)
		for i := range n {
			micro := int64(300_000 + i*10_000) // $0.30 .. $0.59 for n=30
			tk := ended("docs", "accepted", stage("implement", micro, ""))
			tk.Name = fmt.Sprintf("a%07d", i)
			out = append(out, tk)
		}
		return out
	}

	rep29 := Fold("owner/repo", makeTasks(29), 500)
	if rep29.Classes[0].TypicalUSD != 0 {
		t.Fatalf("29 merged gave TypicalUSD = %v, want 0", rep29.Classes[0].TypicalUSD)
	}

	rep30 := Fold("owner/repo", makeTasks(30), 500)
	// Sorted $0.30..$0.59: middle two are $0.44 and $0.45 -> median $0.445 -> rounded to $0.45.
	if got := rep30.Classes[0].TypicalUSD; got != 0.45 {
		t.Fatalf("30 merged TypicalUSD = %v, want 0.45", got)
	}
	if got := rep30.Classes[0].P90USD; got != 0.56 {
		t.Fatalf("30 merged P90USD = %v, want 0.56", got)
	}
}

func TestCacheColdReturnsZeroAndWarmReturnsTypical(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	c := NewCache(func() time.Time { return now })
	if usd, of, ok := c.Typical("owner/repo", "docs"); ok || usd != 0 || of != 0 {
		t.Fatalf("cold cache returned (%v, %d, %v)", usd, of, ok)
	}
	c.Store("owner/repo", Report{
		Repository: "owner/repo",
		Classes:    []ClassReport{{Class: "docs", Merged: 35, TypicalUSD: 0.41}},
	})
	if usd, of, ok := c.Typical("owner/repo", "docs"); !ok || usd != 0.41 || of != 35 {
		t.Fatalf("warm cache returned (%v, %d, %v), want (0.41, 35, true)", usd, of, ok)
	}
	now = now.Add(CacheTTL + time.Second)
	if _, _, ok := c.Typical("owner/repo", "docs"); ok {
		t.Fatal("expired cache still returned ok")
	}
}

// The model fold (Gemini plan A9): each task counts under its implementer's model, each stage under
// the model of the role that ran it. A run's served model wins, then the profile's frozen model for
// its roles (a model:<alias> label, the evaluation's treatment), then the budget's alias.
func TestTheReportFoldsByModel(t *testing.T) {
	onGemini := func(tk v1alpha1.Task, roles ...string) v1alpha1.Task {
		tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "standard", Model: "gemini-standard", ModelRoles: roles, ModelSource: "label"}
		return tk
	}
	glm := func(tk v1alpha1.Task) v1alpha1.Task { tk.Spec.Budget.Model = "agent-default"; return tk }
	tasks := []v1alpha1.Task{
		glm(ended("docs", "accepted", stage("implement", 400_000, ""), stage("review", 100_000, "approve_agreed"))),
		glm(ended("docs", "accepted", stage("implement", 600_000, ""), stage("review", 100_000, "approve_agreed"))),
		glm(ended("docs", "failed", stage("implement", 1_000_000, ""))),
		onGemini(glm(ended("docs", "accepted", stage("implement", 900_000, ""), stage("review", 300_000, "changes_requested"))), "implementer", "reviewer"),
		onGemini(glm(ended("docs", "closed", stage("implement", 1_500_000, ""))), "implementer", "reviewer"),
		// The implementer on Gemini, the reviewer on agent-default: each stage under its own model.
		onGemini(glm(ended("docs", "merged_human", stage("implement", 600_000, ""), stage("review", 200_000, "approve_agreed"))), "implementer"),
	}
	rep := Fold("owner/repo", tasks, 500)
	by := map[string]ModelReport{}
	for _, m := range rep.Models {
		by[m.Model] = m
	}
	d, g := by["agent-default"], by["gemini-standard"]
	if len(rep.Models) != 2 || d.Tasks != 3 || d.Merged != 2 || g.Tasks != 3 || g.Merged != 2 {
		t.Fatalf("models %+v", rep.Models)
	}
	if d.USD != 2.2 || d.USDPerMerged != 1.1 || g.USD != 3.5 || g.USDPerMerged != 1.75 {
		t.Fatalf("usd: default %v/%v, gemini %v/%v", d.USD, d.USDPerMerged, g.USD, g.USDPerMerged)
	}
	if got := d.Stage("review"); got.Tasks != 3 || got.USD != 0.4 || got.Effects["approve_agreed"] != 3 {
		t.Fatalf("agent-default's review takes the sixth task's reviewer too: %+v", got)
	}
	if got := g.Stage("review"); got.Tasks != 1 || got.Effects["changes_requested"] != 1 {
		t.Fatalf("gemini's review: %+v", got)
	}
	if got := g.Stage("implement"); got.Tasks != 3 || got.USD != 3 {
		t.Fatalf("gemini's implement: %+v", got)
	}
	served := glm(ended("docs", "accepted", stage("implement", 100_000, "")))
	served.Status.Runs = []v1alpha1.RunRecord{{ID: "r", Role: "implementer", Provenance: v1alpha1.RunProvenance{ServedModels: []string{"gemini-4-neon"}}}}
	if rep := Fold("owner/repo", []v1alpha1.Task{served}, 500); len(rep.Models) != 1 || rep.Models[0].Model != "gemini-4-neon" {
		t.Fatalf("a run's served model wins: %+v", rep.Models)
	}
}

// D23: the report counts merged tasks by their merge path and the share of spend on tasks that never merged.
func TestTheReportCountsMergesByPathAndTheUnmergedShare(t *testing.T) {
	merged := func(path string, micro int64) v1alpha1.Task {
		tk := ended("docs", "accepted", stage("implement", micro, ""))
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 1, MergePath: path}
		return tk
	}
	tasks := []v1alpha1.Task{merged("approved", 1_000_000), merged("bypass", 1_000_000), merged("", 500_000),
		ended("docs", "failed", stage("implement", 2_500_000, ""))}
	for i := range tasks {
		tasks[i].Name = fmt.Sprintf("a%07d", i)
	}
	rep := Fold("owner/repo", tasks, 500)
	if want := map[string]int{"approved": 1, "bypass": 1, "unrecorded": 1}; !maps.Equal(rep.MergesByPath, want) {
		t.Fatalf("merges by path %v, want %v", rep.MergesByPath, want)
	}
	if rep.USD != 5 || rep.UnmergedUSD != 2.5 {
		t.Fatalf("usd %v unmerged %v, want 5 and 2.5", rep.USD, rep.UnmergedUSD)
	}
}

// A pull request no policy decided is reported under the class triage predicted, never under the mark.
func TestAPullRequestNoPolicyDecidedKeepsItsClass(t *testing.T) {
	tk := ended("docs", "accepted")
	for policy, want := range map[string]string{"": "docs", "docs-links": "docs-links", v1alpha1.PolicyNone: "docs"} {
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 1, Policy: policy}
		if got := classOf(&tk); got != want {
			t.Errorf("policy %q reports under %q, want %q", policy, got, want)
		}
	}
}
