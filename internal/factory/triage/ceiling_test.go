// SPDX-License-Identifier: Apache-2.0

package triage

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// I-2: a ceiling too small for the integer division never turns a cap off (0 reads as unset): every
// capped value is at least 1, and never above the class's.
func TestCeilingFloorsEveryCapAtOne(t *testing.T) {
	class := v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMicroUSD: 2_550_000, TaskMicroUSD: 5_100_000}
	for _, max := range []int64{1, 2, 5} {
		b := Ceiling(class, max)
		if b.TaskMicroUSD != max || b.RunMicroUSD < 1 || b.RunMicroUSD > max || b.TaskTokens < 1 || b.RunTokens < 1 ||
			b.RunTokens > b.TaskTokens || b.TaskTokens > class.TaskTokens {
			t.Errorf("ceiling %d: %+v", max, b)
		}
	}
	b := Ceiling(v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000}, 1) // an unpriced class too
	if b.RunMicroUSD != 1 || b.TaskMicroUSD != 1 || b.RunTokens != 1 || b.TaskTokens != 1 {
		t.Errorf("unpriced class: %+v", b)
	}
}

// What a project has left cuts the task's cap and no run's: a run then fits, or the task waits for more.
func TestShareCutsTheTaskAndNoRun(t *testing.T) {
	own := v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMicroUSD: 2_550_000, TaskMicroUSD: 5_100_000}
	cut := func(tokens, microUSD int64) v1alpha1.Budget {
		b := own
		b.TaskTokens, b.TaskMicroUSD = tokens, microUSD
		return b
	}
	for left, want := range map[int64]v1alpha1.Budget{
		9_000_000: own,
		5_100_000: own,
		3_400_000: cut(2_000_000, 3_400_000),
		0:         cut(1, 1), // 0 reads as unset
		-50_000:   cut(1, 1),
	} {
		if got := Share(own, left); got != want {
			t.Errorf("%d left: %+v, want %+v", left, got, want)
		}
	}
}
