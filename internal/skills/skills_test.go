// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       Frontmatter
		err        error
	}{
		{"marked for two roles", "---\nname: db-migration\ndescription: How to add a migration.\nmetadata:\n  maku-roles: \"implementer tester\"\n---\nbody\n",
			Frontmatter{Name: "db-migration", Description: "How to add a migration.", Roles: []string{"implementer", "tester"}}, nil},
		{"unmarked is not an error", "---\nname: release\ndescription: Cut a release.\n---\n",
			Frontmatter{Name: "release", Description: "Cut a release."}, nil},
		{"description folded to one line", "---\nname: a\ndescription: |\n  two\n  lines\n---\n",
			Frontmatter{Name: "a", Description: "two lines"}, nil},
		{"unknown keys are allowed", "---\nname: a\ndescription: d\nlicense: MIT\nallowed-tools: Bash\n---\n",
			Frontmatter{Name: "a", Description: "d"}, nil},
		{"CRLF frontmatter", "---\r\nname: db-migration\r\ndescription: How to add a migration.\r\nmetadata:\r\n  maku-roles: \"implementer\"\r\n---\r\nbody\r\n",
			Frontmatter{Name: "db-migration", Description: "How to add a migration.", Roles: []string{"implementer"}}, nil},
		{"CRLF frontmatter without trailing newline", "---\r\nname: a\r\ndescription: d\r\n---",
			Frontmatter{Name: "a", Description: "d"}, nil},
		{"roles separated by commas", "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: \"implementer, reviewer,tester\"\n---\n",
			Frontmatter{Name: "a", Description: "d", Roles: []string{"implementer", "reviewer", "tester"}}, nil},
		{"no frontmatter", "# a skill\n", Frontmatter{}, ErrFrontmatter},
		{"unclosed frontmatter", "---\nname: a\n", Frontmatter{}, ErrFrontmatter},
		{"bad name", "---\nname: A_B\ndescription: d\n---\n", Frontmatter{}, ErrFrontmatter},
		{"consecutive hyphens in name", "---\nname: a--b\ndescription: d\n---\n", Frontmatter{}, ErrFrontmatter},
		{"bare CR in frontmatter", "---\nname: a\ndescription: x\ry\n---\n", Frontmatter{}, ErrFrontmatter},
		{"bare CR via YAML escape", "---\nname: a\ndescription: \"x\\ry\"\n---\n", Frontmatter{}, ErrFrontmatter},
		{"empty description", "---\nname: a\ndescription: \"\"\n---\n", Frontmatter{}, ErrFrontmatter},
		{"description over 512 bytes", "---\nname: a\ndescription: " + strings.Repeat("x", 513) + "\n---\n", Frontmatter{}, ErrFrontmatter},
		{"metadata is a map of strings", "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: [implementer]\n---\n", Frontmatter{}, ErrFrontmatter},
		{"RLO via YAML escape", "---\nname: a\ndescription: \"x\\u202ey\"\n---\n", Frontmatter{}, ErrFrontmatter},
		{"binary tag decoding to NUL", "---\nname: a\ndescription: !!binary AAEC\n---\n", Frontmatter{}, ErrFrontmatter},
		{"NUL via YAML escape", "---\nname: a\ndescription: \"x\\0y\"\n---\n", Frontmatter{}, ErrFrontmatter},
		{"unknown role", "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: \"implementer judge\"\n---\n", Frontmatter{}, ErrRoles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.text)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if tc.err == nil && (got.Name != tc.want.Name || got.Description != tc.want.Description || !slices.Equal(got.Roles, tc.want.Roles)) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCheckText(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []byte
		want string
	}{
		{"plain text with tab and newline", []byte("a\tb\nc"), ""},
		{"standard CRLF passes", []byte("a\r\nb\r\n"), ""},
		{"not UTF-8", []byte{0xff, 0xfe}, RefusedNotText},
		{"NUL byte", []byte("a\x00b"), RefusedInvisible},
		{"bare carriage return", []byte("a\rb"), RefusedInvisible},
		{"trailing bare carriage return", []byte("a\r"), RefusedInvisible},
		{"bare carriage return before CRLF", []byte("a\r\r\nb"), RefusedInvisible},
		{"zero-width joiner", []byte("a\u200db"), RefusedInvisible},
		{"variation selector", []byte("a\ufe01b"), RefusedInvisible},
		{"supplementary variation selector", []byte("a\U000e0100b"), RefusedInvisible},
		{"line separator", []byte("a\u2028b"), RefusedInvisible},
		{"paragraph separator", []byte("a\u2029b"), RefusedInvisible},
		{"private use BMP", []byte("a\ue000b"), RefusedInvisible},
		{"private use plane 15", []byte("a\U000f0000b"), RefusedInvisible},
		{"hangul choseong filler", []byte("a\u115fb"), RefusedInvisible},
		{"hangul jungseong filler", []byte("a\u1160b"), RefusedInvisible},
		{"hangul filler 3164", []byte("a\u3164b"), RefusedInvisible},
		{"halfwidth hangul filler", []byte("a\uffa0b"), RefusedInvisible},
		{"braille blank", []byte("a\u2800b"), RefusedInvisible},
		{"emoji presentation selector passes", []byte("\u2764\ufe0f"), ""},
		{"right-to-left override", []byte("a\u202eb"), RefusedInvisible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckText(tc.in); got != tc.want {
				t.Fatalf("CheckText = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestForRun(t *testing.T) {
	for _, tc := range []struct {
		role, persona string
		want          bool
	}{
		{"implementer", "implementer", true},
		{"tester", "", true},
		{"reviewer", "security-review", true}, // a custom read role
		{"triager", "scoper", false},
		{"reviewer", "judge", false},
		{"implementer", "publisher", false},
		{"triager", "", false},
	} {
		if got := ForRun(tc.role, tc.persona); got != tc.want {
			t.Errorf("ForRun(%q, %q) = %v", tc.role, tc.persona, got)
		}
	}
}

func TestCleanPathAndRefusedName(t *testing.T) {
	for p, want := range map[string]bool{"scripts/check.sh": true, "references/a.md": true, "SKILL.md": false,
		"/etc/passwd": false, "../x": false, "a//b": false, "a/./b": false, `a\b`: false, "": false, "a\nb": false, "a\tb": false, "a\u202eb": false} {
		if CleanPath(p) != want {
			t.Errorf("CleanPath(%q) = %v", p, !want)
		}
	}
	for p, want := range map[string]bool{"x.pyc": true, "a/B.ZIP": true, "doc.pdf": true, "run.sh": false, "notes.md": false} {
		if RefusedName(p) != want {
			t.Errorf("RefusedName(%q) = %v", p, !want)
		}
	}
}

func TestPinValidate(t *testing.T) {
	commit := strings.Repeat("a", 40)
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nbody\n"
	ok := Entry{Name: "a", Description: "d", Offered: true, Text: text, SHA256: SHA256Hex([]byte(text)),
		Files: []File{{Path: "scripts/run.sh", Size: 10, SHA256: strings.Repeat("b", 64), Executable: true}}}
	for _, tc := range []struct {
		name string
		pin  Pin
		ok   bool
	}{
		{"pinned", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{ok}}, true},
		{"empty with a commit", Pin{Commit: commit, Outcome: OutcomeEmpty}, true},
		{"empty with a refused entry", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "b", Refusal: RefusedOverLimit}}}, true},
		{"unavailable bare", Pin{Outcome: OutcomeUnavailable}, true},
		{"pinned with nothing offered", Pin{Commit: commit, Outcome: OutcomePinned}, false},
		{"pinned without a commit", Pin{Outcome: OutcomePinned, Entries: []Entry{ok}}, false},
		{"unavailable with entries", Pin{Outcome: OutcomeUnavailable, Entries: []Entry{ok}}, false},
		{"text does not match its hash", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{{Name: "a", Offered: true, Text: text, SHA256: strings.Repeat("c", 64)}}}, false},
		{"unknown refusal", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "a", Refusal: "nope"}}}, false},
		{"refused entry carries text", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "a", Refusal: RefusedFile, Text: "x"}}}, false},
		{"duplicate names", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{ok, ok}}, false},
		{"file path escapes", Pin{Commit: commit, Outcome: OutcomePinned, Entries: []Entry{{Name: "a", Offered: true, Text: text, SHA256: ok.SHA256, Files: []File{{Path: "../x", SHA256: strings.Repeat("b", 64)}}}}}, false},
		{"description with RLO", Pin{Commit: commit, Outcome: OutcomeEmpty, Entries: []Entry{{Name: "a", Refusal: RefusedFile, Description: "x\u202ey"}}}, false},
		{"bad outcome", Pin{Outcome: "served"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.pin.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
	over := Pin{Commit: commit, Outcome: OutcomePinned}
	for i := range MaxOffered + 1 {
		e := ok
		e.Name = "s" + strings.Repeat("x", i+1)
		over.Entries = append(over.Entries, e)
	}
	if over.Validate() == nil {
		t.Fatal("21 offered skills validated")
	}
}
func TestParseKeepsProvenanceKeys(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n  github-repo: acme/skills\n  github-tree-sha: 0123abc\n  other: x\n---\n"
	fm, err := Parse(text)
	if err != nil || len(fm.Source) != 2 || fm.Source["github-repo"] != "acme/skills" || fm.Source["github-tree-sha"] != "0123abc" {
		t.Fatalf("Parse = (%+v, %v), want the two github-* keys only", fm, err)
	}
	if fm, _ := Parse("---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\n"); fm.Source != nil {
		t.Fatalf("Source = %v, want nil without provenance", fm.Source)
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"a":                     true,
		"db-migration":          true,
		"a-1-b":                 true,
		strings.Repeat("a", 64): true,
		"":                      false,
		"-a":                    false,
		"a-":                    false,
		"a--b":                  false,
		"a---b":                 false,
		"A_B":                   false,
		strings.Repeat("a", 65): false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestMarkedIsScopedToFrontmatter(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"marked in closed frontmatter", "---\nname: broken\nmetadata:\n  maku-roles: [implementer]\n---\nbody\n", true},
		{"marked in CRLF frontmatter", "---\r\nname: broken\r\nmetadata:\r\n  maku-roles: [implementer]\r\n---\r\nbody\r\n", true},
		{"marked in unclosed frontmatter", "---\nname: broken\nmaku-roles: implementer\n", true},
		{"maku-roles only in markdown body after closed frontmatter", "---\nname: Bad_Name\ndescription: d\n---\nSet `metadata.maku-roles: \"implementer\"`.\n", false},
		{"maku-roles only in markdown body with CRLF", "---\r\nname: Bad_Name\r\ndescription: d\r\n---\r\nUse maku-roles: implementer.\r\n", false},
		{"maku-roles in prose with no frontmatter", "# Skill authoring\nAdd maku-roles: implementer.\n", false},
		{"maku-roles after empty frontmatter", "---\n---\nMention maku-roles: implementer.\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Marked(tc.text); got != tc.want {
				t.Fatalf("Marked = %v, want %v", got, tc.want)
			}
		})
	}
}
