// SPDX-License-Identifier: Apache-2.0

// Package skillrequest is the grammar of a skill request (skills design D15): the first lines of a
// maintainer's issue, which the factory reads and nothing else does. A request generates a skill
// (plan 3), imports one from GitHub or removes one (plan 4). It is Kubernetes-free and pure.
package skillrequest

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is what a request asks for.
type Kind string

// The request kinds.
const (
	Generate Kind = "generate"
	Import   Kind = "import"
	Remove   Kind = "remove"
)

// Bounds of a request.
const (
	MaxSentence = 1024 // bytes of a generate request's sentence
	MaxLessons  = 8    // lessons one generate request may codify, the recall cap
	MaxName     = 64   // a skill name, the Agent Skills standard's bound
)

// Source is an import's GitHub source.
type Source struct{ Repository, Path, Ref string }

// Request is one parsed skill request; only the kind's own fields are set.
type Request struct {
	Kind     Kind
	Sentence string
	Lessons  []int
	Source   Source
	Roles    []string
	Name     string
}

// ErrInvalid reports a body that starts as a skill request and breaks the grammar.
var ErrInvalid = errors.New("skill request")

var (
	nameRE   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	repoRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
	refRE    = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,255}$`)
	lessonRE = regexp.MustCompile(`^L-([1-9][0-9]{0,8})$`)
	roles    = []string{"implementer", "tester", "reviewer"}
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Parse reads body's first non-blank line. isRequest is false when that line does not start with
// "skill:"; then the issue is an ordinary task. A request that breaks the grammar is isRequest
// with an error wrapping ErrInvalid, and the returned Request carries only its Kind once the kind
// is recognised, so a refusal can be counted under it.
func Parse(body string) (r Request, isRequest bool, err error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) != "" })
	if i < 0 {
		return Request{}, false, nil
	}
	head, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), "skill:")
	if !ok {
		return Request{}, false, nil
	}
	second := ""
	if i+1 < len(lines) {
		second = strings.TrimSpace(lines[i+1])
	}
	fields := strings.Fields(head)
	if len(fields) == 0 {
		return Request{}, true, invalid("the first line names no kind: generate, import or remove")
	}
	switch Kind(fields[0]) {
	case Generate:
		r, err = parseGenerate(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(head), fields[0])), second)
	case Import:
		r, err = parseImport(fields[1:], second)
	case Remove:
		r, err = parseRemove(fields[1:])
	default:
		return Request{}, true, invalid("unknown kind %q: generate, import or remove", fields[0])
	}
	if err != nil {
		// The kind is known, so a refusal still counts under it.
		return Request{Kind: Kind(fields[0])}, true, err
	}
	return r, true, nil
}

func parseGenerate(sentence, second string) (Request, error) {
	sentence = strings.Join(strings.Fields(sentence), " ")
	switch {
	case sentence == "":
		return Request{}, invalid("generate needs a sentence on the same line")
	case len(sentence) > MaxSentence || !utf8.ValidString(sentence):
		return Request{}, invalid("the sentence is at most %d bytes of UTF-8", MaxSentence)
	}
	r := Request{Kind: Generate, Sentence: sentence}
	rest, ok := strings.CutPrefix(second, "lessons:")
	if !ok {
		return r, nil
	}
	for _, f := range strings.Fields(rest) {
		m := lessonRE.FindStringSubmatch(f)
		if m == nil {
			return Request{}, invalid("%q is not a lesson id such as L-3", f)
		}
		n, _ := strconv.Atoi(m[1]) // at most nine digits: fits an int
		if !slices.Contains(r.Lessons, n) {
			r.Lessons = append(r.Lessons, n)
		}
	}
	if len(r.Lessons) == 0 || len(r.Lessons) > MaxLessons {
		return Request{}, invalid("lessons: names 1 to %d lessons", MaxLessons)
	}
	return r, nil
}

func parseImport(fields []string, second string) (Request, error) {
	if len(fields) < 2 || len(fields) > 3 {
		return Request{}, invalid("import takes owner/repository, a path and an optional ref")
	}
	src := Source{Repository: fields[0], Path: fields[1]}
	if len(fields) == 3 {
		src.Ref = fields[2]
	}
	clean := path.Clean(src.Path)
	switch {
	case !repoRE.MatchString(src.Repository):
		return Request{}, invalid("%q is not owner/repository", src.Repository)
	case strings.HasPrefix(src.Path, "/") || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != src.Path:
		return Request{}, invalid("the path is relative to the source repository's root, without . or ..")
	case src.Ref != "" && !refRE.MatchString(src.Ref):
		return Request{}, invalid("%q is not a ref", src.Ref)
	}
	rest, ok := strings.CutPrefix(second, "roles:")
	if !ok {
		return Request{}, invalid("an import needs a second line roles: naming implementer, tester or reviewer")
	}
	var rs []string
	for _, f := range strings.Fields(rest) {
		if !slices.Contains(roles, f) {
			return Request{}, invalid("role %q: only implementer, tester and reviewer get skills", f)
		}
		if !slices.Contains(rs, f) {
			rs = append(rs, f)
		}
	}
	if len(rs) == 0 {
		return Request{}, invalid("roles: names at least one role")
	}
	return Request{Kind: Import, Source: src, Roles: rs}, nil
}

func parseRemove(fields []string) (Request, error) {
	if len(fields) != 1 || len(fields[0]) > MaxName || !nameRE.MatchString(fields[0]) {
		return Request{}, invalid("remove takes one skill name: lowercase letters, digits and hyphens, at most %d", MaxName)
	}
	return Request{Kind: Remove, Name: fields[0]}, nil
}
