// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"errors"
	"strings"
	"testing"
)

const policyFile = `# the canary's policy
factory: aws-0

mergePolicies:
  - name: docs-links
    mode: shadow   # promoted after the drill
  - name: revert
    mode: shadow
`

// Promotion changes one token, the class's mode, and nothing else of the file: comments, order
// and the other classes stay, so the maintainer's pull request reviews as a one-line diff.
func TestProposeChangesOnlyTheClassMode(t *testing.T) {
	got, line, err := Propose([]byte(policyFile), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(policyFile, "    mode: shadow   # promoted", "    mode: live   # promoted", 1)
	if string(got) != want || line != 6 {
		t.Fatalf("line %d:\n%s", line, got)
	}
	if got, _, _ := Propose([]byte(policyFile), "revert"); !strings.Contains(string(got), "  - name: revert\n    mode: live\n") ||
		!strings.Contains(string(got), "docs-links\n    mode: shadow") {
		t.Fatalf("%s", got)
	}
}

func TestProposeRefusesWhatIsNotAShadowClass(t *testing.T) {
	live := strings.Replace(policyFile, "mode: shadow   #", "mode: live   #", 1)
	quoted := strings.Replace(policyFile, "mode: shadow   #", `mode: "shadow"   #`, 1)
	for name, tc := range map[string]struct {
		file, class string
		want        error
	}{
		"absent":          {policyFile, "deps-patch", ErrNoClass},
		"already live":    {live, "docs-links", ErrNotShadow},
		"not a policy":    {"factory: aws-0\nmergePolicies: [\n", "docs-links", ErrInvalidPolicy},
		"a quoted shadow": {quoted, "docs-links", nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := Propose([]byte(tc.file), tc.class)
			if !errors.Is(err, tc.want) {
				t.Fatalf("%v, want %v", err, tc.want)
			}
		})
	}
}

const boundFile = `# the canary's policy, in the binding shape
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: shadow, holdoutChecks: ['Check the documentation links 🔗']}
  - name: revert
    mode: shadow   # with docs-links
    holdoutChecks: ['Check the documentation links 🔗']
  - {name: docs, mode: disabled}
`

// B5, follow-up of #538: in the binding shape, promotion edits the binding's mode, one token.
func TestProposeEditsABindingsMode(t *testing.T) {
	got, line, err := Propose([]byte(boundFile), "revert")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(boundFile, "    mode: shadow   # with", "    mode: live   # with", 1); string(got) != want || line != 6 {
		t.Fatalf("line %d:\n%s", line, got)
	}
	got, line, err = Propose([]byte(boundFile), "docs-links")
	if err != nil || line != 4 || !strings.Contains(string(got), "{name: docs-links, mode: live, holdoutChecks") {
		t.Fatalf("flow binding: line %d, %v:\n%s", line, err, got)
	}
	for class, want := range map[string]error{"docs": ErrNotShadow, "dead-links": ErrNoClass} {
		if _, _, err := Propose([]byte(boundFile), class); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", class, err, want)
		}
	}
}

// YAML counts a column in characters, a file is edited in bytes: accents and emoji before the mode
// move neither edit. One policy written so once failed its whole repository's report.
func TestProposeAfterNonASCII(t *testing.T) {
	const shadow = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, holdoutChecks: ['Vérifier les liens 🔗'], mode: shadow}\n"
	live := strings.Replace(shadow, "mode: shadow", "mode: live", 1)
	got, line, err := Propose([]byte(shadow), "docs-links")
	if err != nil || string(got) != live || line != 3 {
		t.Fatalf("raise: line %d %v:\n%s", line, err, got)
	}
	got, _, err = ProposeLift([]byte(live), "docs-links", "0123456789abcdef")
	if want := strings.TrimSuffix(live, "\n") + "  # maku: live over relaxation 0123456789ab\n"; err != nil || string(got) != want {
		t.Fatalf("lift: %v:\n%s", err, got)
	}
}

// RP7: a lift changes only the trailing comment of the class's mode: live line, to the maku
// annotation; anything that would change more is refused.
func TestProposeLift(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	mark := "  # maku: live over relaxation 0123456789ab"
	live := strings.Replace(policyFile, "mode: shadow   # promoted", "mode: live   # promoted", 1)
	liveRevert := strings.Replace(policyFile, "name: revert\n    mode: shadow", "name: revert\n    mode: live", 1)
	liveBound := strings.Replace(boundFile, "{name: docs-links, mode: shadow", "{name: docs-links, mode: live", 1)
	unsafe := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, requiredLabel: \"a #b\"}\n"
	for name, tc := range map[string]struct {
		file, class string
		want        string
		line        int
		err         error
	}{
		"replaces the mode line's comment": {file: live, class: "docs-links", line: 6,
			want: strings.Replace(live, "    mode: live   # promoted after the drill\n", "    mode: live"+mark+"\n", 1)},
		"adds the comment to a bare mode line": {file: liveRevert, class: "revert", line: 8,
			want: strings.Replace(liveRevert, "name: revert\n    mode: live\n", "name: revert\n    mode: live"+mark+"\n", 1)},
		"ends a flow binding's line": {file: liveBound, class: "docs-links", line: 4,
			want: strings.Replace(liveBound, "documentation links 🔗']}\n", "documentation links 🔗']}"+mark+"\n", 1)},
		"replaces a tab-separated comment": {file: strings.Replace(live, "mode: live   # promoted after the drill", "mode: live\t# promoted", 1), class: "docs-links", line: 6,
			want: strings.Replace(live, "    mode: live   # promoted after the drill\n", "    mode: live"+mark+"\n", 1)},
		"refuses a shadow class":                    {file: policyFile, class: "docs-links", err: ErrNotLive},
		"refuses an unknown class":                  {file: live, class: "nope", err: ErrNoClass},
		"refuses a cut that would change a binding": {file: unsafe, class: "docs-links", err: ErrLiftUnsafe},
	} {
		t.Run(name, func(t *testing.T) {
			got, line, err := ProposeLift([]byte(tc.file), tc.class, hash)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil || string(got) != tc.want || line != tc.line {
				t.Fatalf("line %d err %v:\n%s", line, err, got)
			}
			if _, _, again := ProposeLift(got, tc.class, hash); !errors.Is(again, ErrLiftUnsafe) {
				t.Fatalf("an annotated line was proposed again: %v", again)
			}
		})
	}
}

// A lift with no relaxation hash would leave a dangling annotation: refused.
func TestProposeLiftRefusesAnEmptyHash(t *testing.T) {
	live := strings.Replace(policyFile, "mode: shadow   # promoted", "mode: live   # promoted", 1)
	if _, _, err := ProposeLift([]byte(live), "docs-links", "abc"); err != nil {
		t.Fatalf("the file is liftable with a hash: %v", err)
	}
	if _, _, err := ProposeLift([]byte(live), "docs-links", ""); !errors.Is(err, ErrLiftUnsafe) {
		t.Fatalf("%v", err)
	}
}

// ModeLine finds a class's mode as Propose does, in either shape and whatever the mode reads: the
// line a promotion's body cites from the committed file.
func TestModeLine(t *testing.T) {
	live := strings.Replace(policyFile, "mode: shadow   #", "mode: live   #", 1)
	for name, tc := range map[string]struct {
		file, class string
		line        int
		err         error
	}{
		"a shadow class":           {policyFile, "docs-links", 6, nil},
		"a live class":             {live, "docs-links", 6, nil},
		"the second class":         {policyFile, "revert", 8, nil},
		"a binding's flow mapping": {boundFile, "docs-links", 4, nil},
		"absent":                   {policyFile, "deps-patch", 0, ErrNoClass},
		"not yaml":                 {"factory: aws-0\nmergePolicies: [\n", "docs-links", 0, ErrInvalidPolicy},
	} {
		t.Run(name, func(t *testing.T) {
			line, err := ModeLine([]byte(tc.file), tc.class)
			if line != tc.line || !errors.Is(err, tc.err) {
				t.Fatalf("line %d err %v, want %d %v", line, err, tc.line, tc.err)
			}
		})
	}
}

// YAML ends a line at U+2028, U+2029, U+0085 and a lone carriage return too, an edit only at a line feed: a file that holds
// one is refused, since its lines are not the ones YAML counts and the edit would land on another
// policy.
func TestProposeRefusesAnotherLineBreak(t *testing.T) {
	for br, name := range map[string]string{"\u2028": "U+2028", "\u2029": "U+2029", "\u0085": "U+0085", "\r": "U+000D"} {
		for where, file := range map[string]string{
			"above two adjacent policies": "factory: aws-0\n# one" + br + "# two\nmergePolicies:\n  - {name: docs-a, mode: shadow}\n  - {name: docs-b, mode: shadow}\n",
			"past the last line":          "factory: aws-0\n# one" + br + "# two" + br + "# three\nmergePolicies:\n  - {name: docs-a, mode: shadow}\n",
			"below the policy":            "factory: aws-0\nmergePolicies: [{name: docs-a, mode: shadow}] # one" + br + "# two\n",
		} {
			refused := func(what string, out []byte, err error) {
				t.Helper()
				if !errors.Is(err, ErrLineBreak) || !strings.Contains(err.Error(), name+" on line 2") || out != nil {
					t.Errorf("%s %s: %s: %v\n%s", name, where, what, err, out)
				}
			}
			out, _, err := Propose([]byte(file), "docs-a")
			refused("raise", out, err)
			out, _, err = ProposeLift([]byte(strings.ReplaceAll(file, "mode: shadow", "mode: live")), "docs-a", "0123456789abcdef")
			refused("lift", out, err)
		}
	}
}

// A file with Windows line endings is an ordinary one.
func TestProposeKeepsWindowsLineEndings(t *testing.T) {
	file := strings.ReplaceAll(policyFile, "\n", "\r\n")
	got, line, err := Propose([]byte(file), "docs-links")
	if want := strings.Replace(file, "mode: shadow   #", "mode: live   #", 1); err != nil || string(got) != want || line != 6 {
		t.Fatalf("line %d %v: %q", line, err, got)
	}
}
