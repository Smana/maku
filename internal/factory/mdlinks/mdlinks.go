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

// found is one target in the page's body.
type found struct {
	open int // where its link starts, -1 for a definition's
	at   int // where the target does, -1 when unknown
	raw  []byte
}

// read parses s. A target whose place in the file is unknown (the parser copied it), or that GitHub and
// Hugo may read differently, stays in the text: a diff that moves it is refused.
func read(s string) page {
	front, rest := cutFrontMatter(s)
	p := page{body: []byte(rest)}
	p.doc = gfm.Parser().Parse(text.NewReader(p.body))

	var links []found
	add := func(open int, dest *[]byte) {
		if len(*dest) > 0 {
			links = append(links, found{open, offsetIn(p.body, *dest), *dest})
		}
		*dest = nil
	}
	var defs []*ast.LinkReferenceDefinition
	used := map[string]bool{}
	link := func(n ast.Node, dest *[]byte, ref *ast.ReferenceLink) {
		if ref == nil {
			add(n.Pos(), dest)
			return
		}
		used[util.ToLinkReference(ref.Value)], *dest = true, nil // the target is the definition's
	}
	_ = ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the walker returns no error
		if entering {
			switch n := n.(type) {
			case *ast.Link:
				link(n, &n.Destination, n.Reference)
			case *ast.Image:
				link(n, &n.Destination, n.Reference)
			case *ast.LinkReferenceDefinition:
				defs = append(defs, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, d := range defs { // the first definition of a label is the one its links use
		if label := util.ToLinkReference(d.Label); used[label] {
			used[label] = false
			add(-1, &d.Destination)
		}
	}

	inURL := bareURLs(p, links)
	slices.SortStableFunc(links, func(a, b found) int { return cmp.Compare(a.at, b.at) })
	var b strings.Builder
	b.WriteString(front)
	last := 0
	for _, l := range links {
		target, agreed := decode(l.raw)
		p.targets = append(p.targets, target)
		if l.at < 0 || !agreed || l.open >= 0 && inURL[l.open] {
			continue
		}
		start, end := l.at, l.at+len(l.raw)
		if start > 0 && p.body[start-1] == '<' && end < len(p.body) && p.body[end] == '>' {
			start, end = start-1, end+1
		}
		// At the start of its own line, <source> or ---| opens a block for GitHub and is a target for Hugo.
		if before := bytes.TrimRight(p.body[:start], " \t"); !bytes.HasSuffix(before, []byte("(")) && !bytes.HasSuffix(before, []byte(":")) {
			continue
		}
		b.Write(p.body[last:start])
		b.WriteString(linkPlaceholder)
		last = end
	}
	b.Write(p.body[last:])
	p.text = b.String()
	return p
}

// bareURL is a URL GitHub links by itself in the text, up to a space or a <: it takes a link's brackets
// right after the URL for a part of it, so https://a.example[b](@c.example) opens c.example.
var bareURL = regexp.MustCompile(`(?i)(?:(?:https?|ftp)://|www\.)[^ \t\r\n<]*`)

// bareURLs is which bytes of the page a bare URL takes. One in a target, a tag or a code span is not bare.
func bareURLs(p page, links []found) []bool {
	prose := bytes.Clone(p.body)
	hide := func(from, to int) { copy(prose[from:to], bytes.Repeat([]byte("x"), to-from)) }
	for _, l := range links {
		if l.at >= 0 {
			hide(l.at, l.at+len(l.raw))
		}
	}
	_ = ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the walker returns no error
		if tag, ok := n.(*ast.RawHTML); ok && entering {
			for i := range tag.Segments.Len() {
				hide(tag.Segments.At(i).Start, tag.Segments.At(i).Stop)
			}
		}
		if code, ok := n.(*ast.Text); ok && entering && n.Parent().Kind() == ast.KindCodeSpan {
			hide(code.Segment.Start, code.Segment.Stop)
		}
		return ast.WalkContinue, nil
	})
	taken := make([]bool, len(prose))
	for _, url := range bareURL.FindAllIndex(prose, -1) {
		for i := url[0]; i < url[1]; i++ {
			taken[i] = true
		}
	}
	return taken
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

// cutFrontMatter splits off what Hugo reads as front matter: after blank lines, a YAML or TOML block from
// a line that starts with its delimiter to the next that does, or to the "..." GitHub also ends YAML at.
// A block nothing closes is body: GitHub and Hugo read it so. A page that opens in JSON or Org, which Hugo
// reads too, is front matter to its end, and so is one with a lone CR, a line's end to GitHub and not to
// goldmark: both rare, and no target in them may move.
func cutFrontMatter(s string) (front, body string) {
	block := strings.TrimLeft(strings.TrimPrefix(s, "\ufeff"), " \t\r\n\v\f")
	switch {
	case strings.HasPrefix(block, "{"), strings.HasPrefix(block, "#+"), strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\r"):
		return s, ""
	case !strings.HasPrefix(block, "---") && !strings.HasPrefix(block, "+++"):
		return "", s
	}
	start, end, dots := len(s)-len(block), len(s)-len(block), 0
	for line := range strings.Lines(block) {
		opener := end == start
		end += len(line)
		switch {
		case opener:
		case strings.HasPrefix(line, block[:3]):
			return s[:end], s[end:]
		case dots == 0 && block[0] == '-' && strings.TrimRight(line, " \t\r\n") == "...":
			dots = end
		}
	}
	return s[:dots], s[dots:]
}

// entity takes a number of any length: GitHub decodes eight digits, goldmark seven.
var entity = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)

// maxParens is how many parentheses GitHub's parser opens in a target before it takes the link for text.
const maxParens = 32

// templateTag opens a tag that a site's builder runs wherever it stands: Hugo's {{, Jekyll's {{ and {%.
var templateTag = regexp.MustCompile(`\{[{%]`)

// decode is a target as GitHub opens it: each entity decoded once, then the backslash escapes. agreed
// is whether goldmark, which renders a Hugo site, opens the same: it decodes in another order, some
// entities twice, and reads &#047; as octal. They also disagree on what is a target at all: GitHub shows
// one with a < or too many parentheses as text and links the URL in it, and Hugo runs a {{ first, as Jekyll
// does a {% on GitHub Pages.
func decode(raw []byte) (target string, agreed bool) {
	github := util.UnescapePunctuations(entity.ReplaceAllFunc(raw, func(e []byte) []byte {
		if e[1] == '#' {
			return []byte(html.UnescapeString(string(e)))
		}
		return util.ResolveEntityNames(e)
	}))
	hugo := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(raw)))
	agreed = bytes.Equal(github, hugo) && !bytes.ContainsRune(raw, '<') && bytes.Count(raw, []byte("(")) <= maxParens &&
		!templateTag.Match(raw) && !templateTag.Match(github)
	return string(github), agreed
}

// Targets is the text with every link target replaced by a placeholder, and those targets, decoded,
// in order of appearance. Code, raw HTML, front matter, autolinks and a definition no link uses hold
// none. It reads a page of any cost: a pull request's go through Judge.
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
// whitespace, control characters, opaque URLs, userinfo, a host that is not ASCII and an absolute target's
// . or .. segment are rejected with ("!", "") so no browser URL-normalisation quirk (such as /\evil.com,
// ///evil.com or /org/../evil) can smuggle a host or an owner jump.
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
	if u.Host == "" || strings.ContainsFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }) ||
		slices.ContainsFunc(strings.Split(u.Path, "/"), func(s string) bool { return s == "." || s == ".." }) {
		return "!", ""
	}
	return strings.ToLower(u.Scheme), strings.ToLower(u.Host)
}

var percentEscape = regexp.MustCompile(`%[0-9a-fA-F]{2}`)

// linksItself is what makes a link where a target is read as text: a URL, a host or an address, which GitHub
// links by itself, a link or an image, and, in a tag nothing closes, an attribute.
var linksItself = regexp.MustCompile(`(?i)//|www\.|@|\]\(|(?:^|/)(?:href|src|on[a-z]+)=|["'].*=`)

// inRepository is whether a relative target opens something in the repository from file's page: its path,
// walked name by name, never climbs above the root, where GitHub serves other repositories. A name that a
// browser and a server can split or decode differently (%2f, %5c, %252e, a control character) is refused.
// So is one that would make another link where GitHub takes this one for text (linksItself), which it does on
// a page with an odd construct: a <source> before the link, a table's delimiter row under a definition. A
// known limit: what may still move there changes literal text, or opens the target judged here.
func inRepository(file, target string) bool {
	if linksItself.MatchString(target) {
		return false
	}
	path := target // not url.URL's, which can lose a %2f
	if end := strings.IndexAny(target, "?#"); end >= 0 {
		path = target[:end]
	}
	depth := strings.Count(file, "/")
	if strings.HasPrefix(path, "/") {
		depth = 0
	}
	for _, escaped := range strings.Split(path, "/") {
		name, err := url.PathUnescape(escaped)
		if err != nil || strings.ContainsAny(name, `/\`) || percentEscape.MatchString(name) || strings.ContainsFunc(name, unicode.IsControl) {
			return false
		}
		switch name {
		case "", ".":
		case "..":
			depth--
		default:
			depth++
		}
		if depth < 0 {
			return false
		}
	}
	return true
}

// move is what R52's rule says of one changed target.
type move int

const (
	refused    move = iota
	mechanical      // the check alone settles it
	external        // allowed, but only a reviewer can judge the new page
)

// archiveCopy is a Wayback copy: its time, then the page it holds. Anything but digits in the time's place
// would be a page of its own, or a list of copies.
var archiveCopy = regexp.MustCompile(`^https://web\.archive\.org/web/[0-9]{4,14}/(.+)$`)

// retarget is R52's rule for a changed pair in file: relative to relative — hosts empty on both sides,
// so a protocol-relative //host is never "relative" — inside the repository, or an archive of exactly the
// old target, both mechanical; https staying on its host without crossing a user-owned path boundary is
// external. Never another scheme.
func retarget(file, from, to string) move {
	fs, fh := targetKind(from)
	ts, th := targetKind(to)
	switch {
	case fs == "" && fh == "" && ts == "" && th == "" && inRepository(file, to):
		return mechanical
	case fs != "https" || ts != "https" || fh == "":
		return refused
	case th == "web.archive.org":
		if copied := archiveCopy.FindStringSubmatch(to); copied != nil && copied[1] == from {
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
	if err != nil || !userOwnedHosts[strings.TrimRight(strings.ToLower(u.Hostname()), ".")] {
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

// maxWork bounds what one diff may cost to read, both sides of all its pages together, before any is parsed:
// the parser takes a minute on some pages of 100 KB and gigabytes on some of 10 KB, and the gate decides one
// pull request at a time. A unit is under a nanosecond, and a byte and a cell are priced for the memory they
// take: the worst diff takes some 2 s and 300 MB. The largest pages of maku's own site take nine tenths of it.
const (
	maxWork    = 4_000_000_000
	byteWork   = 4_000
	spreadWork = 10_000
)

// blankLines ends a run of lines the parser may read as one paragraph.
var blankLines = regexp.MustCompile(`\n[ \t\r\n]*\n`)

// work is the most s costs to parse and render. A run of lines costs the square of its bytes: from each *
// or [ of a paragraph, or > of a line, the parser may look through the rest again. So do the page's footnote
// marks: each looks through the footnotes. Beside its bytes, the page costs its spread, what a few of them
// make many times over: a cell for each column in every row of a table, and a step in each open list for
// every blank line.
func work(s string) int {
	notes := 2 * strings.Count(s, "[^")
	square, spread := notes*notes, 0
	for rest := s; rest != ""; {
		run := rest
		if end := blankLines.FindStringIndex(rest); end != nil {
			run = rest[:end[1]]
		}
		rest = rest[len(run):]
		var lines, columns, widest, blanks int
		for line := range strings.Lines(run) {
			lines++
			columns = max(columns, strings.Count(line, "|"))
			widest = max(widest, len(line))
			if strings.Trim(line, "> \t\r\n\v\f") == "" { // blank in a list, or in a list in a quote
				blanks++
			}
		}
		square += len(run) * len(run)
		spread += lines*columns + max(0, blanks-1)*widest // one blank line is paid by the bytes before it
	}
	return square + byteWork*len(s) + spreadWork*spread
}

// Moves is what a diff does to its pages' links, from one read of each page.
type Moves struct {
	// Violation is the first thing in the diff that is not a link move R52 allows, "" for a links-only diff.
	Violation string
	// External is whether a target moves to another page of an external host, which only a reviewer can
	// judge. It is true of a diff that is not links-only.
	External bool
	// Base and Head are each page's targets, in order. A diff that is not links-only has none.
	Base, Head map[string][]string
}

// Judge is R52's promise of the docs-links and revert classes: between two commits of the
// tree, every listed file is Markdown, reads differently on the two sides, and changed only its
// link targets: every other byte is the same, and so is the rendered page. Every retarget moves
// relatively inside the repository, keeps its host and user-owned path boundary, or archives exactly the
// old URL. A diff that costs too much to read is refused unread (maxWork).
func Judge(base, head map[string]string) Moves {
	refuse := func(violation string) Moves { return Moves{Violation: violation, External: true} }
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
		return refuse("no changed files")
	}
	slices.Sort(paths)
	cost := 0
	for _, p := range paths {
		if !markdownFile.MatchString(p) {
			return refuse(p + ": not a Markdown file")
		}
		if base[p] == head[p] {
			return refuse(p + ": file reads unchanged")
		}
		if cost += work(base[p]) + work(head[p]); cost > maxWork {
			return refuse(p + ": too much to read: the changed pages are too large, or hold too long a block with no blank line")
		}
	}
	m := Moves{Base: map[string][]string{}, Head: map[string][]string{}}
	for _, p := range paths {
		pb, ph := read(base[p]), read(head[p])
		// The rendered pages are compared too: a target can break what holds it, as a pipe does a table.
		if pb.text != ph.text || len(pb.targets) != len(ph.targets) || pb.rendered() != ph.rendered() {
			return refuse(p + ": changed beyond link targets")
		}
		for i, from := range pb.targets {
			to := ph.targets[i]
			if from == to {
				continue
			}
			switch retarget(p, from, to) {
			case refused:
				return refuse(p + ": retargeted " + from + " to " + to)
			case external:
				m.External = true
			}
		}
		m.Base[p], m.Head[p] = pb.targets, ph.targets
	}
	return m
}
