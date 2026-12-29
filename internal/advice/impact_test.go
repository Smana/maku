// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"strings"
	"testing"
	"time"
)

func TestHelped(t *testing.T) {
	for name, tc := range map[string]struct {
		bp, bt, ap, at int
		want           bool
	}{
		"improved rate":              {5, 14, 2, 11, true},
		"zero pain after":            {3, 10, 0, 5, true},
		"equal counts":               {3, 10, 3, 10, false},
		"equal rate different total": {2, 10, 4, 20, false},
		"worse rate":                 {2, 10, 4, 10, false},
		"zero before pain":           {0, 10, 0, 10, false},
		"zero after total":           {5, 14, 0, 0, false},
		"zero before total":          {3, 0, 1, 10, false},
		"negative after pain":        {3, 10, -1, 10, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Helped(tc.bp, tc.bt, tc.ap, tc.at); got != tc.want {
				t.Errorf("Helped(%d,%d,%d,%d) = %v, want %v", tc.bp, tc.bt, tc.ap, tc.at, got, tc.want)
			}
		})
	}
}

func TestFormatImpactUsesCountsNeverPercentages(t *testing.T) {
	got := FormatImpact(OffCourse, 5, 14, 2, 11)
	want := "Off course: 5 of 14 tasks before, 2 of 11 after."
	if got != want {
		t.Fatalf("FormatImpact improved = %q, want %q", got, want)
	}
	if strings.Contains(got, "%") {
		t.Errorf("FormatImpact must never use percentages: %q", got)
	}

	noChange := FormatImpact(OffCourse, 5, 14, 5, 14)
	if !strings.Contains(noChange, "no change") || !strings.Contains(noChange, "5 of 14") || strings.Contains(noChange, "%") {
		t.Fatalf("FormatImpact equal = %q", noChange)
	}

	worse := FormatImpact(HardToReview, 2, 10, 4, 10)
	if !strings.Contains(worse, "no change") || !strings.Contains(worse, "Hard to review: 2 of 10 tasks before, 4 of 10 after") || strings.Contains(worse, "%") {
		t.Fatalf("FormatImpact worse = %q", worse)
	}

	imp := MeasureImpact(NotDone, 4, 12, 1, 10)
	if !imp.Helped || imp.Summary != "Not really done: 4 of 12 tasks before, 1 of 10 after." {
		t.Fatalf("MeasureImpact = %+v", imp)
	}
}

func TestImpactReady(t *testing.T) {
	merged := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if ImpactReady(time.Time{}, merged.Add(40*24*time.Hour)) {
		t.Error("zero mergedAt should not be ready")
	}
	if ImpactReady(merged, merged.Add(29*24*time.Hour+23*time.Hour)) {
		t.Error("under 30 days should not be ready")
	}
	if !ImpactReady(merged, merged.Add(30*24*time.Hour)) {
		t.Error("at 30 days should be ready")
	}
}
