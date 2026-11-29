// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
)

// A chat act's proof word reaches the room in the task's facts (v5 §3.1, I7), and moves the facts'
// key so it is posted; an annotation that is not one is dropped, never forwarded.
func TestFactsCarryTheChatActProof(t *testing.T) {
	for value, want := range map[string]*envelope.ChatActFact{
		"stop:signed":     {Kind: "stop", Proof: envelope.ProofSigned},
		"answer:unsigned": {Kind: "answer", Proof: envelope.ProofUnsigned},
		"retry:trusted":   nil,
		"merge:signed":    nil,
		"stop":            nil,
	} {
		tk := awaiting()
		before := factsKey(factsOf(tk))
		tk.Annotations = map[string]string{v1alpha1.AnnotationChatAct: value}
		f := factsOf(tk)
		if (f.ChatAct == nil) != (want == nil) || (want != nil && *f.ChatAct != *want) {
			t.Errorf("%q: chatAct %+v, want %+v", value, f.ChatAct, want)
		}
		if err := f.Validate(); err != nil {
			t.Errorf("%q: %v", value, err)
		}
		if moved := factsKey(f) != before; moved != (want != nil) {
			t.Errorf("%q: key moved %v", value, moved)
		}
	}
}
