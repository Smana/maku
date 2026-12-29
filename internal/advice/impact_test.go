// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"testing"
	"time"
)

func TestImpactLineGivesCountsAndNoVerdict(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after Counts
		want          string
	}{
		"both counts":                    {Counts{5, 14}, Counts{4, 20}, "Off course: 5 of 14 finished tasks before, 4 of 20 after."},
		"a small count is not given":     {Counts{3, 10}, Counts{1, 20}, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after."},
		"none reads like one or two":     {Counts{3, 10}, Counts{0, 20}, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after."},
		"legacy small before is masked":  {Counts{2, 10}, Counts{4, 20}, "Off course: fewer than 3 of 10 finished tasks before, 4 of 20 after."},
		"zero legacy before is masked":   {Counts{0, 10}, Counts{1, 20}, "Off course: fewer than 3 of 10 finished tasks before, fewer than 3 of 20 after."},
		"too few tasks since":            {Counts{3, 10}, Counts{2, 2}, "Off course: 3 of 10 finished tasks before. Too few finished tasks since to compare."},
		"no count kept from the sending": {Counts{}, Counts{1, 20}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ImpactLine(OffCourse, tc.before, tc.after); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestImpactDue(t *testing.T) {
	merged := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	if ImpactDue(merged, merged.Add(ImpactWindow-time.Hour)) {
		t.Error("counted before its days are over")
	}
	if !ImpactDue(merged, merged.Add(ImpactWindow)) {
		t.Error("not counted once its days are over")
	}
}
