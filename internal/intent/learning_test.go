// SPDX-License-Identifier: Apache-2.0

package intent

import "testing"

func TestParseLearningClosedIntentsAndConfirmationGate(t *testing.T) {
	// Valid confirm-gated stop intent.
	res, out := ParseLearning([]byte(`{"intent":"learning_stop_lesson","targetID":"les_1","confidence":0.92}`), 0.7)
	if out != OutcomeOK || res.Intent != LearningStopLesson || res.TargetID != "les_1" || !res.Intent.RequiresConfirmation() {
		t.Fatalf("got (%+v, %s)", res, out)
	}
	// Explain is read-only (no confirmation required).
	res2, out2 := ParseLearning([]byte(`{"intent":"learning_explain","targetID":"les_1","confidence":0.9}`), 0.7)
	if out2 != OutcomeOK || res2.Intent != LearningExplain || res2.Intent.RequiresConfirmation() {
		t.Fatalf("explain got (%+v, %s)", res2, out2)
	}
	// Raw claim edit intent or extra editedText field is refused.
	for _, raw := range []string{
		`{"intent":"edit_claim","targetID":"les_1","confidence":0.95}`,
		`{"intent":"learning_stop_lesson","targetID":"les_1","editedLesson":"new text","confidence":0.95}`,
	} {
		if r, o := ParseLearning([]byte(raw), 0.7); o != OutcomeInvalidOutput || r.Intent != LearningUnknown {
			t.Fatalf("raw=%s got (%+v, %s), want invalid_output", raw, r, o)
		}
	}
}
