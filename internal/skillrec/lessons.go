// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// LessonCards are the three lesson rules over ls (active, uncodified lessons): a class shared by
// MinGroupLessons or more, a connected set of as many joined by overlapping paths, and a lesson
// recalled MinRecalls times that is in neither. A set under both group rules shows once, as class.
func LessonCards(ls []Lesson) []Card {
	var out []Card
	grouped := map[int]bool{}
	seen := map[string]bool{}
	byClass := map[string][]Lesson{}
	for _, l := range ls {
		if l.Class != "" {
			byClass[l.Class] = append(byClass[l.Class], l)
		}
	}
	classes := make([]string, 0, len(byClass))
	for c := range byClass {
		classes = append(classes, c)
	}
	slices.Sort(classes)
	for _, class := range classes {
		g := byClass[class]
		if len(g) < MinGroupLessons {
			continue
		}
		seen[setKey(g)] = true
		mark(grouped, g)
		named := "one class"
		if safeClass.MatchString(class) {
			named = "class `" + class + "`"
		}
		shown := top(g)
		out = append(out, Card{Key: hashKey(RuleLessonsClass, class), Rule: RuleLessonsClass, Lessons: shown, Group: numbers(g),
			Suggestion: groupTitle(len(g), named, shown), Detail: groupDetail(g)})
	}
	for _, g := range pathGroups(ls) {
		if len(g) < MinGroupLessons || seen[setKey(g)] {
			continue
		}
		mark(grouped, g)
		low := slices.MinFunc(g, func(a, b Lesson) int { return cmp.Compare(a.Number, b.Number) }).Number
		shown := top(g)
		out = append(out, Card{Key: fmt.Sprintf("lessons_paths:L-%d", low), Rule: RuleLessonsPaths, Lessons: shown, Group: numbers(g),
			Suggestion: groupTitle(len(g), pathName(g), shown), Detail: groupDetail(g)})
	}
	for _, l := range ls {
		if l.RecallCount >= MinRecalls && !grouped[l.Number] {
			out = append(out, Card{Key: fmt.Sprintf("lesson_recalled:L-%d", l.Number), Rule: RuleLessonRecalled, Lessons: []Lesson{l},
				Suggestion: lessonTitle(l, maxLessonTitle),
				Detail:     fmt.Sprintf("Lesson L-%d · recalled in %d runs · make it a skill", l.Number, l.RecallCount)})
		}
	}
	return out
}

// top is g's most recalled lessons, then the lowest numbers, at most MaxEvidenceLessons.
func top(g []Lesson) []Lesson {
	s := slices.Clone(g)
	slices.SortFunc(s, func(a, b Lesson) int {
		return cmp.Or(cmp.Compare(b.RecallCount, a.RecallCount), cmp.Compare(a.Number, b.Number))
	})
	return s[:min(len(s), MaxEvidenceLessons)]
}

// numbers is g's lesson numbers, ascending, the highest maxGroupEvidence kept: a new lesson
// has the highest number, so it always enters the evidence.
func numbers(g []Lesson) []int {
	ns := make([]int, 0, len(g))
	for _, l := range g {
		ns = append(ns, l.Number)
	}
	slices.Sort(ns)
	return ns[max(0, len(ns)-maxGroupEvidence):]
}

func mark(m map[int]bool, g []Lesson) {
	for _, l := range g {
		m[l.Number] = true
	}
}

func setKey(g []Lesson) string {
	ns := make([]int, 0, len(g))
	for _, l := range g {
		ns = append(ns, l.Number)
	}
	slices.Sort(ns)
	return fmt.Sprint(ns)
}

// overlaps reports whether a and b are equal paths, or one is a whole-segment prefix of the other.
func overlaps(a, b string) bool {
	a, b = strings.Trim(a, "/"), strings.Trim(b, "/")
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

// pathGroups is ls's connected sets under overlapping paths, each in lesson order; lessons with
// no path are left out.
func pathGroups(ls []Lesson) [][]Lesson {
	parent := make([]int, len(ls))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i := range ls {
		for j := i + 1; j < len(ls); j++ {
			if anyOverlap(ls[i].Paths, ls[j].Paths) {
				parent[find(i)] = find(j)
			}
		}
	}
	byRoot := map[int][]Lesson{}
	var roots []int
	for i, l := range ls {
		if len(l.Paths) == 0 {
			continue
		}
		r := find(i)
		if _, ok := byRoot[r]; !ok {
			roots = append(roots, r)
		}
		byRoot[r] = append(byRoot[r], l)
	}
	out := make([][]Lesson, 0, len(roots))
	for _, r := range roots {
		out = append(out, byRoot[r])
	}
	return out
}

func anyOverlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if overlaps(x, y) {
				return true
			}
		}
	}
	return false
}
