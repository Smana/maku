// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"fmt"
	"strings"
	"testing"
)

func TestFixCatalogueCoversAllFourPains(t *testing.T) {
	all := FixCatalogue()
	if len(all) != 4 {
		t.Fatalf("FixCatalogue len = %d, want 4", len(all))
	}
	wantKind := map[string]string{
		OffCourse:    FixKindRule,
		NotDone:      FixKindIssue,
		HardToReview: FixKindRule,
		Stopped:      FixKindIssue,
	}
	seenIDs := map[string]bool{}
	for pain, kind := range wantKind {
		f, ok := FixForPain(pain)
		if !ok {
			t.Fatalf("missing fix for pain %q", pain)
		}
		if f.Kind != kind {
			t.Errorf("%s: kind = %q, want %q", pain, f.Kind, kind)
		}
		if !entryID.MatchString(f.ID) {
			t.Errorf("%s: invalid id %q", pain, f.ID)
		}
		if seenIDs[f.ID] {
			t.Errorf("duplicate fix id %q", f.ID)
		}
		seenIDs[f.ID] = true
		byID, ok := FixByID(f.ID)
		if !ok || byID != f {
			t.Errorf("FixByID(%q) = %+v, %v", f.ID, byID, ok)
		}
		if f.Kind == FixKindRule && (f.RuleText == "" || !plain(f.RuleText)) {
			t.Errorf("%s: rule fix must have plain RuleText, got %q", pain, f.RuleText)
		}
		if f.Kind == FixKindIssue && f.IssueBody == "" {
			t.Errorf("%s: issue fix must have IssueBody", pain)
		}
	}
	if _, ok := FixForPain(Other); ok {
		t.Error("other should have no fix")
	}
	if _, ok := FixByID("nonexistent"); ok {
		t.Error("unknown id should not match")
	}
}

func TestIsRecurring(t *testing.T) {
	for _, tc := range []struct {
		count int
		want  bool
	}{
		{0, false},
		{1, false},
		{2, false},
		{3, true},
		{5, true},
	} {
		if got := IsRecurring(tc.count); got != tc.want {
			t.Errorf("IsRecurring(%d) = %v, want %v", tc.count, got, tc.want)
		}
	}
}

func TestAnonymousFixPayloads(t *testing.T) {
	urls := []string{
		"https://rooms.example.com/r/aaaaaaaa",
		"https://rooms.example.com/r/bbbbbbbb",
		"https://rooms.example.com/r/cccccccc",
		"javascript:alert(1)",
		"https://rooms.example.com/r/aaaaaaaa", // duplicate
	}

	ruleFix, _ := FixForPain(OffCourse)
	evidence := FormatRuleFixEvidence(ruleFix, 3, urls)
	for _, want := range []string{
		"3 tasks in the last 30 days went off course.",
		"https://rooms.example.com/r/aaaaaaaa",
		"https://rooms.example.com/r/bbbbbbbb",
		"https://rooms.example.com/r/cccccccc",
	} {
		if !strings.Contains(evidence, want) {
			t.Errorf("rule evidence missing %q:\n%s", want, evidence)
		}
	}
	if strings.Count(evidence, "https://rooms.example.com/r/aaaaaaaa") != 1 {
		t.Errorf("duplicate URL not deduplicated:\n%s", evidence)
	}
	for _, forbidden := range []string{"javascript:", "filed by", "Filed by", "@", "human:"} {
		if strings.Contains(evidence, forbidden) {
			t.Errorf("rule evidence leaked %q:\n%s", forbidden, evidence)
		}
	}

	issueFix, _ := FixForPain(NotDone)
	title, body := BuildFixIssue(issueFix, 3, urls)
	if title == "" {
		t.Fatal("empty issue title")
	}
	for _, want := range []string{
		"3 tasks in this repository were not really done over the last 30 days.",
		"### Affected tasks",
		FixMarker("declared-checks"),
		".github/agent-checks.yaml",
		"https://rooms.example.com/r/aaaaaaaa",
		"without a `factory/ready` label",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("issue body missing %q:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"javascript:", "filed by", "Filed by", "@", "human:"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("issue body leaked %q:\n%s", forbidden, body)
		}
	}
}

func TestAFixLinksTheLatestTasksAndCountsThemAll(t *testing.T) {
	urls := make([]string, 0, MaxFixTasks+5)
	for i := range MaxFixTasks + 5 {
		urls = append(urls, fmt.Sprintf("https://rooms.example.com/r/%08d", i))
	}
	fix, _ := FixForPain(OffCourse)
	got := FormatRuleFixEvidence(fix, len(urls), urls)
	if !strings.HasPrefix(got, "25 tasks in the last 30 days went off course. The latest 20:") || strings.Count(got, "/r/") != MaxFixTasks || !strings.Contains(got, urls[0]) {
		t.Fatalf("evidence:\n%s", got)
	}
}
