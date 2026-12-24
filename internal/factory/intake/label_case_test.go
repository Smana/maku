// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

func TestASkippedGapIsReadWithoutCase(t *testing.T) {
	iss := forge.Issue{Number: 1, State: "OPEN", Title: "knowledge-gap: apps/x", Author: "runlore[bot]"}
	if got := gapCandidates([]forge.Issue{iss}, "runlore[bot]", "knowledge-gap: ", nil); len(got) != 1 {
		t.Fatalf("control: %+v", got)
	}
	iss.Labels = []string{"Factory/Skip"}
	if got := gapCandidates([]forge.Issue{iss}, "runlore[bot]", "knowledge-gap: ", nil); len(got) != 0 {
		t.Fatalf("a skipped gap is taken: %+v", got)
	}
	if !classLabel([]string{"Factory/Class:docs"}) {
		t.Fatal("the class label is missed")
	}
}
