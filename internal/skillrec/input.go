// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

// Find more's bounds (D40).
const (
	MaxInput        = 24 << 10
	maxInputLessons = 100
	maxInputVerdict = 50
	maxVerdictText  = 280
	maxLessonText   = 500 // lessons.MaxTextBytes: a stored lesson is never longer
	maxInputChecks  = 50
	maxInputPaths   = 100
)

// ModelVerdict is one review verdict as Find more reads it: its room, its word and the first
// maxVerdictText bytes of the reviewer's text.
type ModelVerdict struct{ Room, Verdict, Text string }

// ModelCount is a check name or a directory and the rooms that recorded it.
type ModelCount struct {
	Item  string
	Count int
	Rooms []string
}

// ModelSkill is an existing skill's name and description, so no pass suggests it twice.
type ModelSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ModelInput is every summary a pass may read; BuildInput bounds it.
type ModelInput struct {
	Lessons  []Lesson
	Verdicts []ModelVerdict
	Checks   []ModelCount
	Paths    []ModelCount
	Skills   []ModelSkill
}

// roomIDRE is a room id's shape; any other is never sent, so every id the model can cite is one
// Suggest's own check accepts.
var roomIDRE = regexp.MustCompile(`^[a-z2-7]{8}$`)

type inLesson struct {
	ID    string   `json:"id"`
	Class string   `json:"class,omitempty"`
	Paths []string `json:"paths,omitempty"`
	Text  string   `json:"text"`
}

type inVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Text    string `json:"text"`
}

type inCount struct {
	Item  string   `json:"item"`
	Tasks int      `json:"tasks"`
	Rooms []string `json:"rooms"`
}

type inBody struct {
	Lessons  []inLesson   `json:"lessons"`
	Verdicts []inVerdict  `json:"verdicts"`
	Checks   []inCount    `json:"failingChecks"`
	Paths    []inCount    `json:"changedDirectories"`
	Skills   []ModelSkill `json:"existingSkills"`
}

// BuildInput is in as the pass's user message, each list cut to its bound, then the oldest
// verdicts, the least recalled lessons, the rarest directories and checks dropped, in that order,
// until it fits MaxInput; and the evidence ids it carries. Internal lessons and malformed room ids
// are never sent. Its caller has already passed every string through the redactor.
func BuildInput(in ModelInput) ([]byte, map[string]bool) {
	// C1: an internal lesson never leaves, on either route.
	ls := slices.DeleteFunc(slices.Clone(in.Lessons), func(l Lesson) bool { return l.Internal })
	slices.SortStableFunc(ls, func(a, b Lesson) int {
		return cmp.Or(cmp.Compare(b.RecallCount, a.RecallCount), cmp.Compare(a.Number, b.Number))
	})
	var b inBody
	for _, l := range ls[:min(len(ls), maxInputLessons)] {
		b.Lessons = append(b.Lessons, inLesson{ID: fmt.Sprintf("L-%d", l.Number), Class: l.Class, Paths: l.Paths, Text: cut(l.Text, maxLessonText)})
	}
	for _, v := range in.Verdicts[:min(len(in.Verdicts), maxInputVerdict)] {
		if !roomIDRE.MatchString(v.Room) {
			continue
		}
		b.Verdicts = append(b.Verdicts, inVerdict{ID: "room:" + v.Room, Verdict: v.Verdict, Text: cut(v.Text, maxVerdictText)})
	}
	count := func(cs []ModelCount, n int) []inCount {
		var out []inCount
		for _, c := range cs[:min(len(cs), n)] {
			rs := c.Rooms[:min(len(c.Rooms), 5)]
			ids := make([]string, 0, len(rs))
			for _, r := range rs {
				if !roomIDRE.MatchString(r) {
					continue
				}
				ids = append(ids, "room:"+r)
			}
			out = append(out, inCount{Item: c.Item, Tasks: c.Count, Rooms: ids})
		}
		return out
	}
	b.Checks, b.Paths, b.Skills = count(in.Checks, maxInputChecks), count(in.Paths, maxInputPaths), in.Skills
	body, _ := json.Marshal(b)
	for len(body) > MaxInput {
		switch {
		case len(b.Verdicts) > 0:
			b.Verdicts = b.Verdicts[:len(b.Verdicts)-1]
		case len(b.Lessons) > 0:
			b.Lessons = b.Lessons[:len(b.Lessons)-1]
		case len(b.Paths) > 0:
			b.Paths = b.Paths[:len(b.Paths)-1]
		case len(b.Checks) > 0:
			b.Checks = b.Checks[:len(b.Checks)-1]
		default:
			b.Skills = b.Skills[:max(0, len(b.Skills)-1)]
		}
		body, _ = json.Marshal(b)
	}
	ids := map[string]bool{}
	for _, l := range b.Lessons {
		ids[l.ID] = true
	}
	for _, v := range b.Verdicts {
		ids[v.ID] = true
	}
	for _, c := range append(slices.Clone(b.Checks), b.Paths...) {
		for _, r := range c.Rooms {
			ids[r] = true
		}
	}
	return body, ids
}

// cut is s cut to n bytes at a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
