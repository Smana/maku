// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Title bounds (T4-7), in bytes: a card's title says what was learnt, its Detail the counts.
const (
	maxLessonTitle = 120 // a recalled lesson's first line
	maxGroupTitle  = 160 // a group's title, its lessons included
	maxGroupQuote  = 40  // one lesson in a group's title
	groupQuotes    = 3   // lessons a group's title names
	maxCheckTitle  = 60  // a check's name in a title
	maxSummary     = 120 // a check's failure summary in a title
)

// cutBytes is s cut to n bytes at a rune boundary, "…" marking a cut.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

// firstLine is s up to its first non-empty line's end.
func firstLine(s string) string {
	for l := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(l) != "" {
			return l
		}
	}
	return ""
}

// lessonTitle is l's first line, inert and cut to n bytes; an internal lesson's text is never in it.
func lessonTitle(l Lesson, n int) string {
	if l.Internal {
		return fmt.Sprintf("Lesson L-%d (internal: text not quoted)", l.Number)
	}
	return quote(firstLine(l.Text), n)
}

// recalls is g's recall counts summed.
func recalls(g []Lesson) int {
	n := 0
	for _, l := range g {
		n += l.RecallCount
	}
	return n
}

// groupTitle is "<N> lessons on <named>: " and the first groupQuotes public lessons of shown, each
// cut to maxGroupQuote bytes, the whole cut to maxGroupTitle.
func groupTitle(n int, named string, shown []Lesson) string {
	var texts []string
	for _, l := range shown {
		if len(texts) == groupQuotes {
			break
		}
		if t := lessonTitle(l, maxGroupQuote); !l.Internal && t != "" {
			texts = append(texts, t)
		}
	}
	s := fmt.Sprintf("%d lessons on %s", n, named)
	if len(texts) > 0 {
		s += ": " + strings.Join(texts, ", ")
	}
	return cutBytes(s, maxGroupTitle)
}

// groupDetail is a group card's counts.
func groupDetail(g []Lesson) string {
	if r := recalls(g); r > 0 {
		return fmt.Sprintf("%d lessons · recalled in %d runs · make them a skill", len(g), r)
	}
	return fmt.Sprintf("%d lessons · make them a skill", len(g))
}

// pathName is the path a path group's title names: its lowest-numbered lesson's shortest path,
// inert, in a code span.
func pathName(g []Lesson) string {
	low := slices.MinFunc(g, func(a, b Lesson) int { return cmp.Compare(a.Number, b.Number) })
	var p string
	for _, x := range low.Paths {
		x = strings.Trim(x, "/")
		if x != "" && (p == "" || len(x) < len(p)) {
			p = x
		}
	}
	if p == "" {
		return "the same paths"
	}
	return "`" + quote(p, maxGroupQuote) + "`"
}

// commonSummary is runs' most frequent non-empty summary, the newest on a tie; "" when none has one.
func commonSummary(runs []CIRun) string {
	count := map[string]int{}
	best := ""
	for _, r := range runs {
		if r.Summary == "" {
			continue
		}
		count[r.Summary]++
		if best == "" || count[r.Summary] > count[best] {
			best = r.Summary
		}
	}
	return best
}

// checkTitle is f's title: the check, inert in a code span, and what keeps failing when a summary
// says so.
func checkTitle(f CIFailure) string {
	name := "`" + quote(f.Check, maxCheckTitle) + "`"
	if s := commonSummary(f.Runs); s != "" {
		return name + " keeps failing: " + quote(s, maxSummary)
	}
	return fmt.Sprintf("%s failed in %d tasks", name, f.Count)
}
