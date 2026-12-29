// SPDX-License-Identifier: Apache-2.0

package rulebook

import (
	"slices"
	"strings"
	"testing"
)

func TestAdd(t *testing.T) {
	for name, tc := range map[string]struct {
		text, want string
		ref        int
	}{
		"a new file": {"", "## Rules taught in Maku\n\n- Run it. (#7)\n", 7},
		"no section yet: at the end": {
			"# Repo\n\nBuild with make.\n", "# Repo\n\nBuild with make.\n\n## Rules taught in Maku\n\n- Run it. (#7)\n", 7,
		},
		"a section in the middle: the rest stays": {
			"# Repo\n\n## Rules taught in Maku\n\n- Old. (#1)\n\n## Layout\n\ncmd/\n",
			"# Repo\n\n## Rules taught in Maku\n\n- Old. (#1)\n- Run it.\n\n## Layout\n\ncmd/\n", 0,
		},
		"a person's own lines stay": {
			"## Rules taught in Maku\n\nRead these first.\n\n- Old.\n  Because of X.\n",
			"## Rules taught in Maku\n\nRead these first.\n\n- Old.\n  Because of X.\n- Run it.\n", 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, removed := add(tc.text, "Run it.", tc.ref)
			if got != tc.want || len(removed) != 0 {
				t.Fatalf("add = %q, removed %v\nwant %q", got, removed, tc.want)
			}
		})
	}
}

func TestAddRemovesTheOldestToStayUnderTheLimit(t *testing.T) {
	text := "# Repo\n"
	for _, c := range "abcde" {
		text, _ = add(text, strings.Repeat(string(c), 380), 0)
	}
	got, removed := add(text, strings.Repeat("f", 380), 0)
	if !slices.Equal(removed, []string{strings.Repeat("a", 380)}) {
		t.Fatalf("removed %d rules: %.40v", len(removed), removed)
	}
	if size := len(strings.TrimPrefix(got, "# Repo\n\n")); size > MaxSectionBytes {
		t.Fatalf("the section is %d bytes", size)
	}
	if !strings.HasPrefix(got, "# Repo\n\n"+Heading) || has(got, strings.Repeat("a", 380)) || !has(got, strings.Repeat("f", 380)) {
		t.Fatalf("got %.80q", got)
	}
}

func TestHasIgnoresTheReference(t *testing.T) {
	text, _ := add("", "Run it.", 7)
	if !has(text, "Run it.") || has(text, "Run") || has("- Run it.\n", "Run it.") {
		t.Fatal("a rule is found by its text, in the section only")
	}
}

func TestAddWithPriorityReplacesUnhelpfulRuleFirst(t *testing.T) {
	text := "# Repo\n"
	rules := make([]string, 0, 5)
	for _, c := range "abcde" {
		r := strings.Repeat(string(c), 380)
		rules = append(rules, r)
		text, _ = add(text, r, 0)
	}
	// Mark the 4th rule ("d") as unhelpful: even though "a" is oldest, "d" must be evicted first.
	newRule := strings.Repeat("f", 380)
	got, removed := addWithPriority(text, newRule, 0, []string{rules[3]})
	if !slices.Equal(removed, []string{rules[3]}) {
		t.Fatalf("removed = %.20v, want unhelpful rule d", removed)
	}
	if !has(got, rules[0]) || has(got, rules[3]) || !has(got, newRule) {
		t.Fatalf("expected oldest rule a and new rule f to stay and unhelpful rule d to be removed")
	}
	// When multiple rules must be removed, unhelpful rules go first and oldest fills any remainder.
	huge := strings.Repeat("g", 500)
	got2, removed2 := addWithPriority(text, huge, 0, []string{rules[3]})
	if len(removed2) != 2 || removed2[0] != rules[3] || removed2[1] != rules[0] {
		t.Fatalf("removed2 len=%d, want [d, a]", len(removed2))
	}
	if has(got2, rules[3]) || has(got2, rules[0]) || !has(got2, rules[1]) || !has(got2, huge) {
		t.Fatal("unexpected section contents after removing unhelpful then oldest")
	}
}
