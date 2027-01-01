// SPDX-License-Identifier: Apache-2.0

package sanitize

import (
	"strings"
	"testing"
)

const goodBody = "## What is wrong\nx\n## What it should be\ny\n## Acceptance check\nz"

const goodFeatureBody = "## Goal\nAdd default spec.\n## Requirements\n- The broker MUST validate drafts.\n## Scope\nTouches: internal/intake/\nLeave alone: internal/store/\n## Checklist\n- [ ] Add headings\n## Acceptance check\n`go test ./internal/intake/...` exits 0"

func TestCheckDraft(t *testing.T) {
	for name, c := range map[string]struct {
		title, body string
		want        string // error prefix, "" for none
	}{
		"good":                      {"docs(agents): the link is dead", goodBody, ""},
		"good feature":              {"intake: add default spec", goodFeatureBody, ""},
		"feature minimal":           {"intake: add default spec", "## Goal\nx\n## Requirements\ny\n## Acceptance check\nz", ""},
		"per-slot mix":              {"intake: fix and extend", "## What is wrong\nx\n## Requirements\ny\n## Acceptance check\nz", ""},
		"with decisions":            {"intake: add default spec", goodFeatureBody + "\n## Decisions\nD1: keep simple", ""},
		"no area":                   {"the link is dead", goodBody, "invalid_draft: the title"},
		"flag-like":                 {"-x: y", goodBody, "invalid_draft: the title"},
		"two lines":                 {"docs: a\nb", goodBody, "invalid_draft: the title"},
		"long title":                {"docs: " + strings.Repeat("a", 260), goodBody, "invalid_draft: the title"},
		"long body":                 {"docs: a", goodBody + strings.Repeat("a", 15<<10), "invalid_draft: the body is at most"},
		"combined title+body > 14K": {"docs: " + strings.Repeat("t", 100), goodBody + strings.Repeat("a", MaxDraftText-len(goodBody)-50), "invalid_draft: the body is at most"},
		"missing section":           {"docs: a", "## What is wrong\nx\n## What it should be\ny", "invalid_draft: the body needs"},
		"sections reorder":          {"docs: a", "## What it should be\ny\n## What is wrong\nx\n## Acceptance check\nz", "invalid_draft: the body needs"},
		"scope after acceptance":    {"docs: a", goodBody + "\n## Scope\nTouches: a.go", "invalid_draft:"},
		"checklist before scope":    {"docs: a", "## Goal\nx\n## Requirements\ny\n## Checklist\n- [ ] a\n## Scope\nTouches: a.go\n## Acceptance check\nz", "invalid_draft:"},
		"duplicate slot 1":          {"docs: a", "## Goal\nx\n## What is wrong\nx2\n## Requirements\ny\n## Acceptance check\nz", "invalid_draft:"},
		"duplicate scope":           {"docs: a", "## Goal\nx\n## Requirements\ny\n## Scope\nTouches: a.go\n## Scope\nTouches: b.go\n## Acceptance check\nz", "invalid_draft:"},
		"heading in code fence":     {"docs: a", "## Goal\n```md\n## Acceptance check\n```\n## Requirements\ny\n## Acceptance check\nz", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CheckDraft(c.title, c.body)
			if (c.want == "") != (err == nil) || (err != nil && !strings.HasPrefix(err.Error(), c.want)) {
				t.Fatalf("%v, want %q", err, c.want)
			}
		})
	}
}

func TestCheckDraftStripped(t *testing.T) {
	d, err := CheckDraft("docs(a\u200b): b\u200b", strings.Replace(goodBody, "x", "x\u200b\u0007", 1))
	if err != nil || d.Stripped != 4 || d.Title != "docs(a): b" || strings.ContainsAny(d.Body, "\u200b\u0007") {
		t.Fatalf("%+v %v", d, err)
	}
}

// A new project's umbrella issue follows no template, and is held to the same bounds as a draft.
func TestCheckProject(t *testing.T) {
	d, err := CheckProject(" Ship the\u200b importer ", "One importer.\u0007\n")
	if err != nil || d != (Draft{Title: "Ship the importer", Body: "One importer.", Stripped: 2}) {
		t.Fatalf("%+v %v", d, err)
	}
	for name, c := range map[string]struct{ title, body string }{
		"no title":   {" ", "x"},
		"two lines":  {"a\nb", "x"},
		"long title": {strings.Repeat("a", maxDraftTitle+1), "x"},
		"no body":    {"a", "\u200b"},
		"long body":  {"a", strings.Repeat("a", MaxDraftText)},
	} {
		if _, err := CheckProject(c.title, c.body); err == nil || !strings.HasPrefix(err.Error(), "invalid_draft: newProject needs") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
