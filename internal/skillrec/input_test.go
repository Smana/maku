// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"testing"
)

func TestBuildInputFitsAndCarriesOnlyItsIds(t *testing.T) {
	var in ModelInput
	for n := 1; n <= 150; n++ {
		in.Lessons = append(in.Lessons, Lesson{Number: n, Class: "c", RecallCount: 150 - n, Text: strings.Repeat("t", 400)})
	}
	for i := range 60 {
		in.Verdicts = append(in.Verdicts, ModelVerdict{Room: "k2m4p6q" + string(rune('a'+i%26)), Verdict: "changes", Text: strings.Repeat("v", 1000)})
	}
	in.Checks = []ModelCount{{Item: "lint", Count: 14, Rooms: []string{"3kq7x2ma"}}}
	body, ids := BuildInput(in)
	if len(body) > MaxInput {
		t.Fatalf("input %d bytes, over %d", len(body), MaxInput)
	}
	var got struct {
		Lessons  []struct{ ID, Text string } `json:"lessons"`
		Verdicts []struct{ Text string }     `json:"verdicts"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Lessons) == 0 || len(got.Lessons) > 100 || got.Lessons[0].ID != "L-1" {
		t.Fatalf("lessons %d, first %q: most recalled first, at most 100", len(got.Lessons), got.Lessons[0].ID)
	}
	for _, v := range got.Verdicts {
		if len(v.Text) > 280 {
			t.Fatalf("a verdict text of %d bytes", len(v.Text))
		}
	}
	inBody := map[string]bool{}
	for _, m := range regexp.MustCompile(`"(L-[0-9]+|room:[a-z2-7]{8})"`).FindAllStringSubmatch(string(body), -1) {
		inBody[m[1]] = true
	}
	if !maps.Equal(ids, inBody) || !ids["room:3kq7x2ma"] {
		t.Fatalf("ids %v, want exactly the ids in the body %v", ids, inBody)
	}
	if !strings.Contains(string(body), `"tasks":14`) {
		t.Fatal("a check's task count is not its Count")
	}
}

func TestBuildInputLeavesInternalLessonsOut(t *testing.T) {
	body, ids := BuildInput(ModelInput{Lessons: []Lesson{
		{Number: 3, Text: "public detail"},
		{Number: 4, Internal: true, RecallCount: 99, Text: "SECRET-INTERNAL"},
	}})
	if strings.Contains(string(body), "SECRET-INTERNAL") || strings.Contains(string(body), `"L-4"`) || ids["L-4"] {
		t.Fatalf("an internal lesson was sent: %s", body)
	}
	if !ids["L-3"] {
		t.Fatalf("ids %v, want L-3", ids)
	}
}

func TestBuildInputSendsOnlyRoomIdsOfTheirShape(t *testing.T) {
	body, ids := BuildInput(ModelInput{
		Verdicts: []ModelVerdict{{Room: "NOT-A-ROOM", Verdict: "changes", Text: "x"}, {Room: "3kq7x2ma", Verdict: "approve", Text: "y"}},
		Checks:   []ModelCount{{Item: "lint", Count: 2, Rooms: []string{"bad room", "k2m4p6qa"}}},
	})
	if strings.Contains(string(body), "NOT-A-ROOM") || strings.Contains(string(body), "bad room") {
		t.Fatalf("a malformed room id was sent: %s", body)
	}
	if len(ids) != 2 || !ids["room:3kq7x2ma"] || !ids["room:k2m4p6qa"] {
		t.Fatalf("ids %v", ids)
	}
}

func TestBuildInputCutsALessonsText(t *testing.T) {
	body, _ := BuildInput(ModelInput{Lessons: []Lesson{{Number: 3, Text: strings.Repeat("é", 2000)}}})
	var got struct {
		Lessons []struct{ Text string } `json:"lessons"`
	}
	if err := json.Unmarshal(body, &got); err != nil || len(got.Lessons) != 1 || len(got.Lessons[0].Text) > maxLessonText {
		t.Fatalf("lessons %#v, %v: want one text of at most %d bytes", got.Lessons, err, maxLessonText)
	}
}

// The wire is lowerCamel: the model reads existingSkills' name and description.
func TestBuildInputNamesSkillFieldsInLowerCamel(t *testing.T) {
	body, _ := BuildInput(ModelInput{Skills: []ModelSkill{{Name: "chart-check", Description: "Checks charts."}}})
	if !strings.Contains(string(body), `"existingSkills":[{"name":"chart-check","description":"Checks charts."}]`) {
		t.Fatalf("body %s", body)
	}
}
