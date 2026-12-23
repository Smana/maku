// SPDX-License-Identifier: Apache-2.0

package config

import (
	"cmp"
	"path"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

// The rule of correctness signals CS2, here so the parse can apply it to the file's own classes;
// internal/factory/meaning re-exports it to the readers that resolve a binding.

// proseSuffixes is the closed list of CS2. ".txt" is not on it: requirements.txt, CMakeLists.txt.
var proseSuffixes = []string{".md", ".mdx", ".rst", ".adoc"}

// ProsePath reports whether one changed path is prose, by the extensions of proseSuffixes: the gate
// asks it of each file of a live unchecked merge, whatever the policy's patterns said.
func ProsePath(p string) bool { return slices.Contains(proseSuffixes, path.Ext(p)) }

// Prose reports whether every file the class admits is prose: a changed path must match both
// AllowedFiles and a binding's NarrowedFiles, so either list being all prose is enough, and a
// companion file is admitted beside them (filefence.AllowedFiles), so those must be prose too.
func (cl Class) Prose() bool {
	return (allProse(cl.AllowedFiles) || allProse(cl.NarrowedFiles)) &&
		(len(cl.CompanionFiles) == 0 || allProse(cl.CompanionFiles))
}

func allProse(patterns []string) bool {
	return len(patterns) > 0 && !slices.ContainsFunc(patterns, func(p string) bool { return !prosePattern(p) })
}

// prosePattern reports whether every path pattern p can match, anchored as the gate anchors it
// (^(?:p)$), ends in a prose suffix. It walks the compiled program, keeping of the text read only
// how far it is into a suffix. Assertions are walked through, which only adds ways to match, so
// what cannot be proven prose is not prose.
func prosePattern(p string) bool {
	// Alone first: an unbalanced pattern would escape the wrapper.
	if _, err := syntax.Parse(p, syntax.Perl); err != nil {
		return false
	}
	re, err := syntax.Parse("^(?:"+p+")$", syntax.Perl)
	if err != nil {
		return false
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return false
	}
	type state struct {
		pc   uint32
		tail string
	}
	seen, todo, matched := map[state]bool{}, []state{{pc: uint32(prog.Start)}}, false //nolint:gosec // an index of a program regexp/syntax compiled, whose size it bounds
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[s] {
			continue
		}
		seen[s] = true
		switch in := &prog.Inst[s.pc]; in.Op {
		case syntax.InstFail:
		case syntax.InstMatch:
			if !slices.Contains(proseSuffixes, s.tail) {
				return false
			}
			matched = true
		case syntax.InstAlt, syntax.InstAltMatch:
			todo = append(todo, state{in.Out, s.tail}, state{in.Arg, s.tail})
		case syntax.InstCapture, syntax.InstNop, syntax.InstEmptyWidth:
			todo = append(todo, state{in.Out, s.tail})
		default: // reads one rune
			named := 0
			for _, r := range suffixRunes {
				if in.MatchRune(r) {
					named++
					todo = append(todo, state{in.Out, step(s.tail, r)})
				}
			}
			if runes(in) > named { // any other rune starts no suffix
				todo = append(todo, state{pc: in.Out})
			}
		}
	}
	return matched
}

// suffixRunes are the runes of proseSuffixes, each once.
const suffixRunes = ".mdxrstaoc"

// step is how far into a prose suffix the text is after r: a suffix starts at its only dot.
func step(tail string, r rune) string {
	next := tail + string(r)
	switch {
	case slices.ContainsFunc(proseSuffixes, func(s string) bool { return strings.HasPrefix(s, next) }):
		return next
	case r == '.':
		return "."
	}
	return ""
}

// runes is how many runes the rune instruction in matches.
func runes(in *syntax.Inst) int {
	switch in.Op {
	case syntax.InstRune1:
		return 1
	case syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
		return unicode.MaxRune
	}
	if len(in.Rune) == 1 { // one rune, and its other cases under (?i)
		n := 1
		if syntax.Flags(in.Arg)&syntax.FoldCase != 0 { //nolint:gosec // a rune instruction's Arg holds its syntax.Flags
			for r := unicode.SimpleFold(in.Rune[0]); r != in.Rune[0]; r = unicode.SimpleFold(r) {
				n++
			}
		}
		return n
	}
	n := 0
	for i := 0; i+1 < len(in.Rune); i += 2 {
		n += int(in.Rune[i+1]-in.Rune[i]) + 1
	}
	return n
}

// Unchecked reports whether nothing judges what class name's changes mean: no oracle, no shape that
// gives every line one meaning, no plan with tests (Contracted). The factory's own reverts are never asked
// about (an adopted class of that name is): a revert restores content that was already on the branch.
func Unchecked(name string, cl Class) bool {
	if name == "revert" && !cl.Adopted() || cl.Oracle != nil {
		return false
	}
	switch cmp.Or(cl.DiffShape, BuiltInShape(name)) {
	case "links-only", "semver-patch", "semver-minor":
		return false
	}
	return !cl.Contracted()
}

// Contracted is whether a plan and tests written before the change say what it must do. An adopted pull
// request comes with its change already made: it runs neither, whatever its class requires.
func (cl Class) Contracted() bool {
	return !cl.Adopted() && slices.Contains(cl.Requires, "plan") && slices.Contains(cl.Requires, "tests")
}

// Serve is the class a resolved class is served as (CS2). A live class that nothing checks for
// meaning, and that is not prose, is served in shadow with the refusal its status shows: it keeps
// gathering agreed decisions and merges nothing alone. Every other class is cl itself.
func Serve(name string, cl Class) (Class, *BindingRefusal) {
	if !cl.Live || !Unchecked(name, cl) || cl.Prose() {
		return cl, nil
	}
	cl.Live, cl.Shadow = false, true
	way := "require a plan and tests, or a diffShape"
	if cl.Adopted() {
		way = "require a diffShape that checks them"
	}
	return cl, &BindingRefusal{Reason: ReasonUnchecked, Message: "class " + name +
		": nothing checks what these changes mean, so it is served in shadow; " + way + ", or keep every path to .md, .mdx, .adoc or .rst"}
}
