// SPDX-License-Identifier: Apache-2.0

package triage

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// Skills design D15: a skill request is one implementer at tier standard, class skill, whatever the
// classifier would say, and never a review or a report.
func TestASkillRequestIsASoloSkillTask(t *testing.T) {
	task := issueTask()
	task.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: "generate", Sentence: "Release notes"}
	c := &fakeC7{resp: C7Response{Tier: "frontier", Classifier: "c7"}}
	d, err := Classify{C: c}.Triage(t.Context(), testCfg(), task)
	if err != nil {
		t.Fatal(err)
	}
	if d.Template != "solo" || d.PredictedClass != SkillClass || d.Outcome != config.OutcomeChange || !d.Declared ||
		d.Classification.Tier != "standard" || d.Classification.Classifier != "static" {
		t.Fatalf("%+v", d)
	}
	if c.got.Text != "" {
		t.Fatalf("the classifier was called: %+v", c.got)
	}
}
