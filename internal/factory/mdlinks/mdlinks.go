// SPDX-License-Identifier: Apache-2.0

// Package mdlinks reads Markdown link targets the way the merge gate's links-only shape does
// (R52): a target is a link's, an image's or a used definition's, as a Markdown parser finds it and
// as GitHub decodes it. The gate, the dead-links probe and the oracle read targets through it
// alone, so the three agree.
package mdlinks

import (
	"bytes"
	"cmp"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	render "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdownFile is what this package can read as its renderer does: MDX is not.
var markdownFile = regexp.MustCompile(`\.md$`)

// gfm parses and renders a page as GitHub does. Raw HTML is rendered, so a change in it is seen.
var gfm = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote), goldmark.WithRendererOptions(render.WithUnsafe()))

// linkPlaceholder stands for a target in the compared text.
const linkPlaceholder = "\x00"

// page is one file as a links-only diff compares it.
type page struct {
	// text is the file with each target replaced by the placeholder, front matter included.
	text    string
	targets []string // decoded, in the file's order
	doc     ast.Node // the parsed body, its targets emptied
	body    []byte
}

// read parses s. A target whose place in the file is unknown (the parser copied it), or that GitHub and
// Hugo decode differently, stays in the text: a diff that moves it is refused.
func read(s string) page {
	front, rest := cutFrontMatter(s)
	p := page{body: []byte(rest)}
	p.doc = gfm.Parser().Parse(text.NewReader(p.body))

	type found struct {
		at  int
		raw []byte
	}
	var links []found
	add := func(dest *[]byte) {
		if len(*dest) > 0 {
			links = append(links, found{offsetIn(p.body, *dest), *dest})
		}
		*dest = nil
	}
	var defs []*ast.LinkReferenceDefinition
	used := map[string]bool{}
	link := func(dest *[]byte, ref *ast.ReferenceLink) {
		if ref == nil {
			add(dest)
			return
		}
		used[util.ToLinkReference(ref.Value)], *dest = true, nil // the target is the definition's
	}
	_ = ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the walker returns no error
		if entering {
			switch n := n.(type) {
			case *ast.Link:
				link(&n.Destination, n.Reference)
			case *ast.Image:
				link(&n.Destination, n.Reference)
			case *ast.LinkReferenceDefinition:
				defs = append(defs, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, d := range defs { // the first definition of a label is the one its links use
		if label := util.ToLinkReference(d.Label); used[label] {
			used[label] = false
			add(&d.Destination)
		}
	}

	slices.SortStableFunc(links, func(a, b found) int { return cmp.Compare(a.at, b.at) })
	var b strings.Builder
	b.WriteString(front)
	last := 0
	for _, l := range links {
		target, agreed := decode(l.raw)
		p.targets = append(p.targets, target)
		if l.at < 0 || !agreed {
			continue
		}
		start, end := l.at, l.at+len(l.raw)
		if start > 0 && p.body[start-1] == '<' && end < len(p.body) && p.body[end] == '>' {
			start, end = start-1, end+1
		}
		b.Write(p.body[last:start])
		b.WriteString(linkPlaceholder)
		last = end
	}
	b.Write(p.body[last:])
	p.text = b.String()
	return p
}

// rendered is the page as a reader sees it, whatever its links open.
func (p page) rendered() string {
	var b bytes.Buffer
	if err := gfm.Renderer().Render(&b, p.body, p.doc); err != nil {
		return "" // a bytes.Buffer never fails, and the text compare has already held
	}
	return b.String()
}

// offsetIn is where part starts in src, or -1 when part is a copy. A slice of src keeps src's
// capacity from its own start, and the first byte's address proves it.
func offsetIn(src, part []byte) int {
	at := cap(src) - cap(part)
	if at < 0 || at+len(part) > len(src) || &src[at] != &part[0] {
		return -1
	}
	return at
}

// cutFrontMatter splits off a YAML or TOML block that opens on the first byte. A block nothing
// closes is body: GitHub and Hugo read it so.
func cutFrontMatter(s string) (front, body string) {
	end, closers := 0, []string(nil)
	for line := range strings.Lines(s) {
		l := strings.TrimRight(line, " \t\r\n")
		if end == 0 {
			switch strings.TrimPrefix(l, "\ufeff") {
			case "---":
				closers = []string{"---", "..."}
			case "+++":
				closers = []string{"+++"}
			default:
				return "", s
			}
		} else if slices.Contains(closers, l) {
			return s[:end+len(line)], s[end+len(line):]
		}
		end += len(line)
	}
	return "", s
}

var entity = regexp.MustCompile(`&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]*);`)

// decode is a target as GitHub opens it: each entity decoded once, then the backslash escapes. agreed
// is whether goldmark, which renders a Hugo site, opens the same: it decodes in another order, some
// entities twice, and reads &#047; as octal.
func decode(raw []byte) (target string, agreed bool) {
	github := util.UnescapePunctuations(entity.ReplaceAllFunc(raw, func(e []byte) []byte {
		if e[1] == '#' {
			return []byte(html.UnescapeString(string(e)))
		}
		return util.ResolveEntityNames(e)
	}))
	hugo := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(raw)))
	return string(github), bytes.Equal(github, hugo)
}

// Targets is the text with every link target replaced by a placeholder, and those targets, decoded,
// in order of appearance. Code, raw HTML, front matter, autolinks and a definition no link uses hold
// none.
func Targets(s string) (string, []string) {
	p := read(s)
	return p.text, p.targets
}

func hasSpaceOrControl(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f || unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// targetKind is a link target's scheme and host, with ("", "") only for a target relative to
// the current document. A schemeless one with a host is protocol-relative — host-absolute, and
// its non-empty host keeps it out of the relative clause. Backslashes, leading double slashes,
// whitespace, control characters, opaque URLs, userinfo and an absolute target's . or .. segment are
// rejected with ("!", "") so no browser URL-normalisation quirk (such as /\evil.com, ///evil.com or
// /org/../evil) can smuggle a host or an owner jump.
func targetKind(t string) (scheme, host string) {
	if strings.ContainsRune(t, '\\') || strings.HasPrefix(t, "//") || hasSpaceOrControl(t) {
		return "!", ""
	}
	u, err := url.Parse(t)
	if err != nil || u.Opaque != "" || u.User != nil {
		return "!", ""
	}
	if u.Scheme == "" && u.Host == "" {
		return "", "" // a path, a query, a fragment: relative
	}
	if u.Host == "" || slices.ContainsFunc(strings.Split(u.Path, "/"), func(s string) bool { return s == "." || s == ".." }) {
		return "!", ""
	}
	return strings.ToLower(u.Scheme), strings.ToLower(u.Host)
}

// move is what R52's rule says of one changed target.
type move int

const (
	refused    move = iota
	mechanical      // the check alone settles it
	external        // allowed, but only a reviewer can judge the new page
)

// retarget is R52's rule for a changed pair: relative to relative — hosts empty on both sides,
// so a protocol-relative //host is never "relative" — or an archive of exactly the old target, both
// mechanical; https staying on its host without crossing a user-owned path boundary is external.
// Never another scheme.
func retarget(from, to string) move {
	fs, fh := targetKind(from)
	ts, th := targetKind(to)
	switch {
	case fs == "" && fh == "" && ts == "" && th == "":
		return mechanical
	case fs != "https" || ts != "https" || fh == "":
		return refused
	case th == "web.archive.org":
		if archived, ok := archiveTarget(to); ok && archived == from {
			return mechanical
		}
	case fh == th && sameUserPath(from, to):
		return external
	}
	return refused
}

var userOwnedHosts = map[string]bool{
	"github.com": true, "gitlab.com": true, "raw.githubusercontent.com": true, "bitbucket.org": true,
}

func sameUserPath(from, to string) bool {
	u, err := url.Parse(from)
	if err != nil || !userOwnedHosts[strings.ToLower(u.Hostname())] {
		return true
	}
	v, err := url.Parse(to)
	if err != nil {
		return false
	}
	segment := func(u *url.URL) string {
		part, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		return part
	}
	return segment(u) != "" && segment(u) == segment(v)
}

func archiveTarget(raw string) (string, bool) {
	const prefix = "https://web.archive.org/web/"
	if !strings.HasPrefix(raw, prefix) {
		return "", false
	}
	_, target, ok := strings.Cut(raw[len(prefix):], "/")
	return target, ok && target != ""
}

// LinksOnly is R52's promise of the docs-links and revert classes: between two commits of the
// tree, every listed file is Markdown, reads differently on the two sides, and changed only its
// link targets: every other byte is the same, and so is the rendered page. Every retarget moves
// relatively, keeps its host and user-owned path boundary, or archives exactly the old URL. The bool
// decides; the string is the first violation.
func LinksOnly(base, head map[string]string) (bool, string) {
	paths := make([]string, 0, len(base)+len(head))
	for p := range base {
		paths = append(paths, p)
	}
	for p := range head {
		if _, ok := base[p]; !ok {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return false, "no changed files"
	}
	slices.Sort(paths)
	for _, p := range paths {
		if !markdownFile.MatchString(p) {
			return false, p + ": not a Markdown file"
		}
		b, h := base[p], head[p]
		if b == h {
			return false, p + ": file reads unchanged"
		}
		pb, ph := read(b), read(h)
		// The rendered pages are compared too: a target can break what holds it, as a pipe does a table.
		if pb.text != ph.text || len(pb.targets) != len(ph.targets) || pb.rendered() != ph.rendered() {
			return false, p + ": changed beyond link targets"
		}
		for i, from := range pb.targets {
			if to := ph.targets[i]; from != to && retarget(from, to) == refused {
				return false, p + ": retargeted " + from + " to " + to
			}
		}
	}
	return true, ""
}

// External is whether a links-only diff moves a target to another page of an external host, which only
// a reviewer can judge. A diff LinksOnly refuses may read either way.
func External(base, head map[string]string) bool {
	for p := range head {
		_, from := Targets(base[p])
		_, to := Targets(head[p])
		for i := range min(len(from), len(to)) {
			if from[i] != to[i] && retarget(from[i], to[i]) != mechanical {
				return true
			}
		}
	}
	return false
}
