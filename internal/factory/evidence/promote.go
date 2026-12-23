// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/resources"
)

// Propose's refusals.
var (
	ErrInvalidPolicy = errors.New("the repository's policy file does not parse")
	ErrNoClass       = errors.New("the repository's policy file declares no such class")
	ErrNotShadow     = errors.New("the class is not in shadow")
	ErrNotLive       = errors.New("the class is not live in the file")
	ErrLiftUnsafe    = errors.New("the annotation would change more than the mode line's comment, or nothing")
)

// ErrLineBreak is a file with a character that ends a line for YAML and not for git: an edit made on
// the line YAML counts would land on another policy.
var ErrLineBreak = errors.New("the policy file holds a line break other than a line feed")

var otherBreak = regexp.MustCompile(`\r(?:[^\n]|$)|[\x{85}\x{2028}\x{2029}]`)

// lineBreaks refuses such a file, naming the first character and its line.
func lineBreaks(file []byte) error {
	at := otherBreak.FindIndex(file)
	if at == nil {
		return nil
	}
	c, _ := utf8.DecodeRune(file[at[0]:])
	return fmt.Errorf("%w: %U on line %d", ErrLineBreak, c, 1+bytes.Count(file[:at[0]], []byte("\n")))
}

// Propose is file with class's mode changed from shadow to live and nothing else: the one-line
// change a maintainer submits as their own pull request (MP1, MP14). The mode is the binding's
// (B5). line is the 1-based line it changes. The result is parsed again, so
// a proposal is always a valid file whose class is live.
func Propose(file []byte, class string) (out []byte, line int, err error) {
	if err := lineBreaks(file); err != nil {
		return nil, 0, err
	}
	f, err := mergepolicy.Parse(file)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrInvalidPolicy, err)
	}
	if mode, ok := modeOf(f, class); !ok {
		return nil, 0, ErrNoClass
	} else if mode != string(mergepolicy.ModeShadow) {
		return nil, 0, ErrNotShadow
	}
	mode, err := modeNode(file, class)
	if err != nil {
		return nil, 0, err
	}
	out, err = toLive(file, mode)
	if err != nil {
		return nil, 0, err
	}
	if g, err := mergepolicy.Parse(out); err != nil {
		return nil, 0, fmt.Errorf("%w: the proposal does not read back as live", ErrInvalidPolicy)
	} else if m, _ := modeOf(g, class); m != string(mergepolicy.ModeLive) {
		return nil, 0, fmt.Errorf("%w: the proposal does not read back as live", ErrInvalidPolicy)
	}
	return out, mode.Line, nil
}

// ModeLine is the 1-based line of class's binding mode in a repository's policy file, in either
// shape and whatever the mode reads: the line Propose changes, found by the same walk. It is
// ErrInvalidPolicy when the file is not one YAML document, ErrNoClass when no binding of class
// carries a mode.
func ModeLine(file []byte, class string) (int, error) {
	mode, err := modeNode(file, class)
	if err != nil {
		return 0, err
	}
	return mode.Line, nil
}

// modeNode is class's binding mode in a repository's policy file: the one walk to the node Propose
// and ProposeLift edit and ModeLine reads.
func modeNode(file []byte, class string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(file, &doc); err != nil || len(doc.Content) != 1 {
		return nil, ErrInvalidPolicy
	}
	mode := child(binding(child(doc.Content[0], "mergePolicies"), class), "mode")
	if mode == nil {
		return nil, ErrNoClass
	}
	return mode, nil
}

// ProposeInManifest is a Repository manifest with class's binding mode changed from shadow to live
// and nothing else (B5, central authority): the one-line change of repository-<name>.yaml.
func ProposeInManifest(manifest []byte, class string) (out []byte, line int, err error) {
	if err := lineBreaks(manifest); err != nil {
		return nil, 0, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(manifest, &doc); err != nil || len(doc.Content) != 1 {
		return nil, 0, ErrInvalidPolicy
	}
	mode := child(binding(child(child(doc.Content[0], "spec"), "mergePolicies"), class), "mode")
	if mode == nil {
		return nil, 0, ErrNoClass
	}
	if out, err = toLive(manifest, mode); err != nil {
		return nil, 0, err
	}
	objs, err := resources.Decode(out)
	if err != nil || len(objs) != 1 {
		return nil, 0, fmt.Errorf("%w: the proposal does not read back", ErrInvalidPolicy)
	}
	list, _ := objs[0].Spec["mergePolicies"].([]any)
	if !slices.ContainsFunc(list, func(b any) bool {
		m, _ := b.(map[string]any)
		return m["name"] == class && m["mode"] == string(mergepolicy.ModeLive)
	}) {
		return nil, 0, fmt.Errorf("%w: the proposal does not read back as live", ErrInvalidPolicy)
	}
	return out, mode.Line, nil
}

// toLive is raw with the scalar mode, shadow, replaced by live: one token, its comments, quoting and
// the rest of the line kept.
func toLive(raw []byte, mode *yaml.Node) ([]byte, error) {
	if mode == nil || mode.Kind != yaml.ScalarNode {
		return nil, ErrNoClass
	}
	lines := bytes.SplitAfter(raw, []byte("\n"))
	l := lines[mode.Line-1]
	col := offset(l, mode)
	token := []byte("shadow")
	if mode.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		col++ // the scalar's column is its opening quote's
	}
	if col+len(token) > len(l) || !bytes.Equal(l[col:col+len(token)], token) {
		return nil, ErrNotShadow
	}
	lines[mode.Line-1] = slices.Concat(l[:col], []byte("live"), l[col+len(token):])
	return bytes.Join(lines, nil), nil
}

// offset is where n starts in its line l, in bytes: YAML counts a column in characters.
func offset(l []byte, n *yaml.Node) int {
	at := 0
	for range n.Column - 1 {
		_, size := utf8.DecodeRune(l[at:])
		at += size
	}
	return at
}

// modeOf is class's binding mode in f, and whether f binds it.
func modeOf(f *mergepolicy.File, class string) (string, bool) {
	for _, b := range f.MergePolicies {
		if b.Name == class {
			return b.Mode, true
		}
	}
	return "", false
}

// binding is sequence node n's binding named name, nil when there is none.
func binding(n *yaml.Node, name string) *yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	for _, b := range n.Content {
		if v := child(b, "name"); v != nil && v.Value == name {
			return b
		}
	}
	return nil
}

// child is mapping node n's value under key, nil when n is no mapping or has no such key.
func child(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// liftMark begins the comment a lift leaves on the class's mode line (RP7): a human-readable trace
// of the relaxation served live, never read as proof.
const liftMark = "  # maku: live over relaxation "

// ProposeLift is file with the trailing comment of class's `mode: live` line replaced by the maku
// annotation naming demotedHash's first twelve characters, and nothing else (RP7): a lift's
// one-line change. The result must parse to the very bindings file does, and differ from it, or it
// is refused with ErrLiftUnsafe. line is the 1-based line it changes.
func ProposeLift(file []byte, class, demotedHash string) (out []byte, line int, err error) {
	if err := lineBreaks(file); err != nil {
		return nil, 0, err
	}
	f, err := mergepolicy.Parse(file)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrInvalidPolicy, err)
	}
	if demotedHash == "" {
		return nil, 0, ErrLiftUnsafe
	}
	if mode, ok := modeOf(f, class); !ok {
		return nil, 0, ErrNoClass
	} else if mode != string(mergepolicy.ModeLive) {
		return nil, 0, ErrNotLive
	}
	mode, err := modeNode(file, class)
	if err != nil {
		return nil, 0, err
	}
	if mode.Kind != yaml.ScalarNode {
		return nil, 0, ErrNoClass
	}
	lines := bytes.SplitAfter(file, []byte("\n"))
	l := lines[mode.Line-1]
	text := bytes.TrimRight(l, "\r\n")
	eol := l[len(text):]
	end := offset(l, mode) + len("live")
	if mode.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		end += 2 // the scalar's column is its opening quote's
	}
	if end > len(text) || !bytes.HasSuffix(bytes.TrimRight(text[:end], `"'`), []byte("live")) {
		return nil, 0, ErrLiftUnsafe
	}
	code := text
	if i := bytes.IndexAny(text[end:], "#"); i >= 0 && (i == 0 || text[end+i-1] == ' ' || text[end+i-1] == '\t') {
		code = text[:end+i]
	}
	mark := demotedHash
	if len(mark) > 12 {
		mark = mark[:12]
	}
	lines[mode.Line-1] = slices.Concat(bytes.TrimRight(code, " \t"), []byte(liftMark+mark), eol)
	out = bytes.Join(lines, nil)
	if bytes.Equal(out, file) {
		return nil, 0, ErrLiftUnsafe // already annotated: nothing to merge
	}
	if g, err := mergepolicy.Parse(out); err != nil || !reflect.DeepEqual(*f, *g) {
		return nil, 0, ErrLiftUnsafe
	}
	return out, mode.Line, nil
}
