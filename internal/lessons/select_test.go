// SPDX-License-Identifier: Apache-2.0

package lessons

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSelect(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	t.Run("filters internal for public run and keeps public for internal run", func(t *testing.T) {
		c := []Candidate{
			{Number: 1, Text: "public rule", DataClass: "public", UpdatedAt: base},
			{Number: 2, Text: "internal rule", DataClass: "internal", UpdatedAt: base.Add(time.Minute)},
		}
		pubChosen, pubOmitted := Select(c, RunContext{DataClass: "public"})
		if pubOmitted != 0 || len(pubChosen) != 1 || pubChosen[0].Number != 1 {
			t.Fatalf("public run: chosen=%+v omitted=%d", pubChosen, pubOmitted)
		}
		intChosen, intOmitted := Select(c, RunContext{DataClass: "internal"})
		if intOmitted != 0 || len(intChosen) != 2 || intChosen[0].Number != 2 || intChosen[1].Number != 1 {
			t.Fatalf("internal run: chosen=%+v omitted=%d", intChosen, intOmitted)
		}
	})

	t.Run("filters class and ranks class-specific before general then newest first", func(t *testing.T) {
		c := []Candidate{
			{Number: 1, Text: "general old", Class: "", DataClass: "public", UpdatedAt: base},
			{Number: 2, Text: "general new", Class: "", DataClass: "public", UpdatedAt: base.Add(10 * time.Minute)},
			{Number: 3, Text: "docs old", Class: "docs", DataClass: "public", UpdatedAt: base.Add(time.Minute)},
			{Number: 4, Text: "docs new", Class: "docs", DataClass: "public", UpdatedAt: base.Add(2 * time.Minute)},
			{Number: 5, Text: "other class", Class: "charts", DataClass: "public", UpdatedAt: base.Add(time.Hour)},
		}
		chosen, omitted := Select(c, RunContext{DataClass: "public", Class: "docs"})
		if omitted != 0 {
			t.Fatalf("omitted = %d, want 0", omitted)
		}
		var got []int
		for _, item := range chosen {
			got = append(got, item.Number)
		}
		want := []int{4, 3, 2, 1}
		if !slices.Equal(got, want) {
			t.Fatalf("order = %v, want %v", got, want)
		}
	})

	t.Run("tie-breaks equal UpdatedAt by Number descending", func(t *testing.T) {
		c := []Candidate{
			{Number: 3, Text: "a", DataClass: "public", UpdatedAt: base},
			{Number: 7, Text: "b", DataClass: "public", UpdatedAt: base},
			{Number: 5, Text: "c", DataClass: "public", UpdatedAt: base},
		}
		chosen, _ := Select(c, RunContext{DataClass: "public"})
		got := []int{chosen[0].Number, chosen[1].Number, chosen[2].Number}
		if !slices.Equal(got, []int{7, 5, 3}) {
			t.Fatalf("order = %v, want [7 5 3]", got)
		}
	})

	t.Run("caps at 8 lessons and counts remaining as omitted", func(t *testing.T) {
		var c []Candidate
		for i := 1; i <= 9; i++ {
			c = append(c, Candidate{
				Number:    i,
				Text:      "short rule",
				DataClass: "public",
				UpdatedAt: base.Add(time.Duration(i) * time.Minute),
			})
		}
		chosen, omitted := Select(c, RunContext{DataClass: "public"})
		if len(chosen) != MaxRecallLessons || omitted != 1 {
			t.Fatalf("len=%d omitted=%d, want %d and 1", len(chosen), omitted, MaxRecallLessons)
		}
		if chosen[0].Number != 9 || chosen[7].Number != 2 {
			t.Fatalf("first=%d last=%d, want 9 and 2", chosen[0].Number, chosen[7].Number)
		}
	})

	t.Run("skips oversized candidate whole while smaller later candidate fits", func(t *testing.T) {
		c := []Candidate{
			{Number: 1, Text: strings.Repeat("a", 500), DataClass: "public", UpdatedAt: base.Add(6 * time.Minute)},
			{Number: 2, Text: strings.Repeat("b", 500), DataClass: "public", UpdatedAt: base.Add(5 * time.Minute)},
			{Number: 3, Text: strings.Repeat("c", 500), DataClass: "public", UpdatedAt: base.Add(4 * time.Minute)},
			{Number: 4, Text: strings.Repeat("d", 500), DataClass: "public", UpdatedAt: base.Add(3 * time.Minute)}, // total 2000
			{Number: 5, Text: strings.Repeat("e", 100), DataClass: "public", UpdatedAt: base.Add(2 * time.Minute)}, // would make 2100 -> skipped
			{Number: 6, Text: strings.Repeat("f", 48), DataClass: "public", UpdatedAt: base.Add(1 * time.Minute)},  // fits 2048!
		}
		chosen, omitted := Select(c, RunContext{DataClass: "public"})
		if omitted != 1 {
			t.Fatalf("omitted = %d, want 1", omitted)
		}
		var got []int
		for _, item := range chosen {
			got = append(got, item.Number)
		}
		if !slices.Equal(got, []int{1, 2, 3, 4, 6}) {
			t.Fatalf("chosen = %v, want [1 2 3 4 6]", got)
		}
	})
}
