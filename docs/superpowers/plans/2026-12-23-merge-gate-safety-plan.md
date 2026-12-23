# Merge gate safety: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every merge policy judges the diff itself, the paths a maintainer guards stay guarded, and `links-only` accepts nothing but a link that moves where it says it does.

**Architecture:** `mdlinks` reads both versions of a page with goldmark and compares every byte outside a target, then the rendered page. In the reconciler, `judge` holds all of a policy's own rows in one order, and `awaitingCI` reads the diff as soon as a policy is judged, whatever the verdict. A small cache keeps the diff of a head whose task waits.

**Tech Stack:** Go (standard library `testing`), goldmark v1.8.7 (already a direct requirement), GitHub GraphQL through `githubv4`, Hugo pages.

**Spec:** [`docs/superpowers/specs/2026-12-23-merge-gate-safety-design.md`](../specs/2026-12-23-merge-gate-safety-design.md). Decisions MS1 to MS7 are fixed there. Reader pages never cite them.

## Global Constraints

- **Three pull requests, in order, each a patch release:** links (Tasks 1, 2), decision order (Tasks 3 to 5), waiting (Tasks 6, 7). Task 5 never ships before Task 4: with `resolved=` on every line, records of an unread diff would count toward promotion.
- Conventional Commits, in English, squash-merged. **No `Co-Authored-By` trailer and no "Generated with" line.**
- No new setting, reason code, CRD field or dependency.
- TDD with the standard library only. Tests of one package: `go test ./internal/factory/reconciler -run TestX -count=1`. `task check` exits 0 before each pull request (it needs Docker).
- `hack/docs.sh` rewrites the reason table and `web/src/reasons.ts` from Go: commit what it changes.
- Never run a command with `HOME=...` or `env -i`.
- Reader pages: internal links through `{{< relref >}}` or an anchor, no design ids, no cluster names.
- The diffs are cut to one line of context (none for the pages). Apply them by content, not by line number.

**Tasks 1 and 2 changed in review.** An independent review of the first pull request found more inputs that two Markdown parsers read differently, and a relative target that left the repository. The merged code and the design's MS1 hold the final rules: where they differ from the diffs below, they win.

## Verified before planning

Every task is a commit in a scratch clone, on `9fe288c3`. The diffs below are those commits.

| Question | Answer |
|---|---|
| Does each commit stand alone? | Yes: `go build ./...`, `go vet` on the touched packages and the `internal/factory/reconciler` suite pass on each of the seven. Every red step below was run too: the task's tests on the commit before it |
| Can goldmark say where a target is? | Not directly, but a destination is a slice of the source: its offset is the difference of the two capacities, and the first byte's address proves it. A target it copied stays in the text, so moving it is refused |
| Does that hold on real pages? | 66,314 Markdown files on disk, 1,041,193 targets: every one was placed. On the 924 files outside worktrees, the new reader and the old one differ on 29, all explained: `relref` targets that were never links, nested lists and parentheses the pattern missed, and unused definitions |
| Does goldmark decode a target once? | Not always: it reads `&#047;` as octal and decodes some entities twice. `decode` follows the CommonMark rule, each entity once, and a target the two read differently may not move |
| Do the spec's bypasses fail now? | The reproduction's 21 variants were run on the last commit: 16 are refused. The other five are the accepted lists, parentheses and CRLF, and a package or a gist owner on one host, which now need a reviewer |
| Which moment is "the required checks are green"? | GitHub's `completedAt` on the check runs, in the query the gate already makes. No CRD field |
| Does the UI bundle change? | One line of `app.js`, the text of `reviewer_verdict_missing`: `npm ci` and `npm run build` ran in `web/` |
| Which suites passed at the end? | `mdlinks`, `reconciler`, `forge`, `intake`, `evidence`, `narrate`, `reasons` and `policyview` under `internal/factory`, `internal/summary` and `internal/app`, on the last commit, without `-race`. `hack/docs.sh`, `spdx.sh`, `names.sh`, `vocabulary.sh` and `claims.sh` pass too |
| Does the diagram of the order still tell the truth? | It did not. Task 3 redraws it; the export ran, and the site builds |
| Is a target decoded as GitHub decodes it? | 26 tricky targets were sent to GitHub's Markdown API: 23 read the same. GitHub shows the other three without a link (`javascript:`, a leading tab, an unknown scheme) |
| Lint and UI tests? | `hack/lint.sh` on `internal/factory`, `internal/summary` and `internal/app`: 0 issues. vitest: 2178 passed, 9 skipped |
| **Not run** | `task check` as a whole, `-race`, the envtest cases of `reconciler` (skipped without `KUBEBUILDER_ASSETS`), the other packages' tests, any cluster, any live pull request. `completedAt` was read from a fake GraphQL answer only |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| MS1 rules 3 and 4: equal trees, and every differing line holds a moved target | Every byte outside a target is equal, and so is the page rendered with its targets emptied | Stronger and simpler than lines: an edit beside a moved link is refused too. Rendering compares kinds, order, titles and text in one step |
| MS1 rule 5: targets compared as GitHub reads them | Also: a target GitHub and Hugo decode differently may not move | Otherwise the published site opens another page than the one judged |
| MS1: a definition nobody uses | It holds no target, for the dead-links probe and the oracle too | One reader of links. A dead link nobody can click is no finding |
| Acceptance 1: every variant that changes an owner is refused | `gist.github.com/org/…` to `/evil/…` passes the shape, and needs a reviewer | Rule 7 keeps the four hosts, and MS2 covers every other one |
| MS3: one diff read per head | One while the task waits, and one more in the pass that merges | A head's three-dot diff can change when main takes one of its commits. A merge never rests on a kept diff |
| MS3: an unreadable or oversized diff keeps its reasons | It does, but names no policy when the diff picks the policy | A maintainer's merge of it would otherwise lift that policy's breaker, the fault MS3 removes |
| MS3 is silent on the by-hand paths | They are now checked on a diff that was read, not only on an unread one | Without it, a paused policy's hand-off would ask for an approval that cannot merge a gate path |
| MS5: each policy's own version | And its own reason | Every companion was recorded `shadow_would_arm`, even when it would have asked for an approval (`merge.go:574` at `9fe288c3`): with `resolved=` that would count |
| MS6: "a check of its own" | `holdoutChecks` only. A release age keeps its bound | It is a stability window that runs for days, and an adopted shadow policy would never earn evidence |
| Acceptance 6: `ci_wait_expired` names the shadow policy's check | It does when the task has one policy. Where the diff picks, the pull request ends under what decides without it, with `considered=docs:holdout_pending` | MS6's own text says so: after 30 minutes the wait is over, not expired |

One consequence to know: a shadow policy whose holdout takes more than 30 minutes after the required checks earns no evidence until that check is faster.

---

# Pull request 1: links

Branch `fix/links-only-parser`, title `fix(gate): read links-only diffs with a Markdown parser`. Needs nothing. It closes the exposure, so it goes first.

### Task 1: `links-only` compares two parsed pages (MS1)

**Files:**
- Modify: `internal/factory/mdlinks/mdlinks.go` (most of it)
- Test: `internal/factory/mdlinks/mdlinks_test.go`
- Docs: `website/content/docs/reference/merge-policies.md`, `website/content/docs/operate/upgrading.md`

**Interfaces:**
- Produces, signatures unchanged: `func LinksOnly(base, head map[string]string) (bool, string)` and `func Targets(s string) (string, []string)`, whose targets are now decoded. Their callers (`gate.go`, `intake/deadlinks.go`) do not change.

- [ ] **Step 1: Write the failing tests**

`TestFencesOf` goes with the helper it tested. Every other existing case stays as it is.

`````diff
--- a/internal/factory/mdlinks/mdlinks_test.go
+++ b/internal/factory/mdlinks/mdlinks_test.go
@@ -11,26 +11,2 @@ const testFile = "website/content/docs/a.md"

-// A closing fence ends its block: each block is its own range, and only an unclosed one runs
-// to the end of the text (cloud-native-ref#2517).
-func TestFencesOf(t *testing.T) {
-	for name, c := range map[string]struct {
-		s    string
-		want [][2]int
-	}{
-		"two blocks":            {"```\nx\n```\ntext\n```\ny\n```\n", [][2]int{{0, 9}, {15, 24}}},
-		"indented blocks":       {"- a\n  ```\n  x\n  ```\n- b\n\t```\n\t```", [][2]int{{4, 19}, {24, 33}}},
-		"unclosed at EOF":       {"a\n```\nb", [][2]int{{2, 7}}},
-		"closed, then unclosed": {"```\n```\nt\n```\nu", [][2]int{{0, 7}, {10, 15}}},
-		"tilde fence":           {"~~~\nx\n~~~\ntext\n", [][2]int{{0, 9}}},
-		"four-backtick outer":   {"````md\n```\nx\n```\n````\ntext\n", [][2]int{{0, 21}}},
-		"closer with info":      {"```\nx\n```sh\ny\n```\n", [][2]int{{0, 17}}},
-		"inline triple tick":    {"```code```\n[a](x.md)\n", nil},
-	} {
-		t.Run(name, func(t *testing.T) {
-			if got := fencesOf(c.s); !slices.Equal(got, c.want) {
-				t.Fatalf("fencesOf = %v, want %v", got, c.want)
-			}
-		})
-	}
-}
-
 // R52's LinksOnly: a docs-links or revert diff may move link targets and nothing else.
@@ -103,2 +79,5 @@ func TestLinksOnly(t *testing.T) {
 	t.Run("files", func(t *testing.T) {
+		if ok, _ := LinksOnly(map[string]string{"a.mdx": "[x](old.md)"}, map[string]string{"a.mdx": "[x](new.md)"}); ok {
+			t.Fatal("no parser here reads MDX as its renderer does")
+		}
 		if ok, _ := LinksOnly(map[string]string{"a.md": "keep", "b.md": "[x](old.md)"},
@@ -143 +122,81 @@ func TestLinksOnly(t *testing.T) {
 }
+
+// A disguised target, and an edit that only looks like a link's: each passed while links were read
+// with a pattern. GitHub decodes entities and escapes before it reads a target, so the gate does.
+func TestLinksOnlyReadsAPageAsGitHubDoes(t *testing.T) {
+	for name, c := range map[string]struct {
+		base, head string
+		ok         bool
+	}{
+		// Another host, another owner.
+		"an entity in the scheme":        {"[a](docs/x.md)", "[a](&#104;ttps://evil.com/x)", false},
+		"an entity for the colon":        {"[a](docs/x.md)", "[a](https&colon;//evil.com/x)", false},
+		"entities for the slashes":       {"[a](docs/x.md)", "[a](&sol;&sol;evil.com/x)", false},
+		"an entity in a javascript link": {"[a](docs/x.md)", "[a](javascript&colon;alert%281%29)", false},
+		"an entity for a backslash":      {"[a](docs/x.md)", "[a](/&#92;evil.com/x)", false},
+		"an escaped slash":               {"[a](docs/x.md)", `[a](\/\/evil.com/x)`, false},
+		"a zero-padded entity":           {"[a](docs/x.md)", "[a](&#047;&#047;evil.com/x)", false},
+		"an entity Hugo reads as octal":  {"[a](docs/x.md)", "[a](&#057;&#057;evil.com/x)", false},
+		"an entity Hugo decodes twice":   {"[a](docs/x.md)", "[a](&#38;sol;&#38;sol;evil.com/x)", false},
+		"an entity decoded once":         {"[a](https://example.com/x)", "[a](https://example.com&#38;sol;.evil.com/x)", false},
+		"an owner left by ..":            {"[a](https://github.com/org/tool)", "[a](https://github.com/org/../evil/tool)", false},
+		"an owner left by an encoded ..": {"[a](https://github.com/org/tool)", "[a](https://github.com/org/%2e%2e/evil/tool)", false},
+		"an owner behind a double slash": {"[a](https://github.com//x)", "[a](https://github.com//evil/x)", false},
+		"another port":                   {"[a](https://example.com/x)", "[a](https://example.com:8443/x)", false},
+		// Prose, code and metadata.
+		"a sentence after a label":        {"[WARNING]: never run this in production", "[WARNING]: always run this in production", false},
+		"a sentence in parentheses":       {"Delete it [see note](never do this on prod)", "Delete it [see note](always do this on prod)", false},
+		"a script":                        {"<script>\nhandlers[0](safe)\n</script>", "<script>\nhandlers[0](evil)\n</script>", false},
+		"a pre block":                     {"<pre>\nrun[0](safe)\n</pre>", "<pre>\nrun[0](evil)\n</pre>", false},
+		"an HTML link":                    {`<a href="old.md">x</a>`, `<a href="new.md">x</a>`, false},
+		"an HTML comment":                 {"<!--\n[x]: safe\n-->", "<!--\n[x]: evil\n-->", false},
+		"YAML front matter":               {"---\nx: \"[a](safe)\"\n---\n", "---\nx: \"[a](evil)\"\n---\n", false},
+		"YAML front matter ended by dots": {"---\nx: \"[a](safe)\"\n...\n", "---\nx: \"[a](evil)\"\n...\n", false},
+		"TOML front matter":               {"+++\nx = \"[a](safe)\"\n+++\n", "+++\nx = \"[a](evil)\"\n+++\n", false},
+		"front matter after a BOM":        {"\ufeff---\nx: \"[a](safe)\"\n---\n", "\ufeff---\nx: \"[a](evil)\"\n---\n", false},
+		"an autolink":                     {"<https://example.com/old>", "<https://example.com/new>", false},
+		"a Hugo shortcode":                {`[a]({{< relref "old.md" >}})`, `[a]({{< relref "new.md" >}})`, false},
+		// What a rendered page does not show, and what a target can break.
+		"trailing spaces beside a move": {"[a](old.md)\ntext", "[a](new.md)\ntext ", false},
+		"a bullet beside a move":        {"- x\n\n[a](old.md)", "* x\n\n[a](new.md)", false},
+		"a definition nobody uses":      {"[a]: old.md\n\ntext", "[a]: new.md\n\ntext", false},
+		"a repeated definition":         {"[a]: x.md\n[a]: old.md\n\n[a]", "[a]: x.md\n[a]: new.md\n\n[a]", false},
+		"a title":                       {`[a](old.md "One")`, `[a](new.md "Two")`, false},
+		"a pipe that breaks a table":    {"[x](old.md) | b\n---|---\n1 | 2", "[x](a|b.md) | b\n---|---\n1 | 2", false},
+		// Real retargets, two of them refused until now.
+		"a link nested four spaces deep":  {"- a\n  - b\n    - [g](old.md)\n", "- a\n  - b\n    - [g](new.md)\n", true},
+		"parentheses in a target":         {"[g](a_(b).md)", "[g](c_(d).md)", true},
+		"a target gaining angle brackets": {"[g](old.md)", "[g](<new.md>)", true},
+		"an image":                        {"![g](old.png)", "![g](new.png)", true},
+		"a badge's image and link":        {"[![g](old.png)](old.md)", "[![g](new.png)](new.md)", true},
+		"a link in a table":               {"| a |\n|---|\n| [g](old.md) |", "| a |\n|---|\n| [g](new.md) |", true},
+		"a link in a footnote":            {"x[^1]\n\n[^1]: see [g](old.md)", "x[^1]\n\n[^1]: see [g](new.md)", true},
+		"a link after a tab":              {"-\t[g](old.md)", "-\t[g](new.md)", true},
+		"a definition used by its case":   {"[A]: old.md\n\n[text][a]", "[A]: new.md\n\n[text][a]", true},
+		"a retarget under front matter":   {"---\nt: x\n---\n[a](old.md)", "---\nt: x\n---\n[a](new.md)", true},
+		"a retarget with CRLF":            {"---\r\nt: x\r\n---\r\n[a](old.md)\r\n", "---\r\nt: x\r\n---\r\n[a](new.md)\r\n", true},
+		"a relative target with ..":       {"[a](../old.md)", "[a](../../new.md)", true},
+		"an entity in a real target":      {"[a](q?a=1&amp;b=2)", "[a](q?a=1&amp;b=3)", true},
+	} {
+		t.Run(name, func(t *testing.T) {
+			ok, why := LinksOnly(map[string]string{testFile: c.base}, map[string]string{testFile: c.head})
+			if ok != c.ok {
+				t.Fatalf("links-only = %v (%s), want %v", ok, why, c.ok)
+			}
+		})
+	}
+}
+
+// Targets are what a reader's click opens, in the page's order: the dead-links finding and its oracle
+// compare them with URLs.
+func TestTargetsAreDecodedInOrder(t *testing.T) {
+	page := "---\nx: \"[f](front.md)\"\n---\n[a](one.md) and [d]\n\n[d]: two.md?a=1&amp;b=2\n[u]: unused.md\n\n" +
+		"```\n[c](code.md)\n```\n![i](three\\_x.png) <https://auto.example> [^n]\n\n[^n]: [n](four.md)\n\n[z](five.md)\n"
+	want := []string{"one.md", "two.md?a=1&b=2", "three_x.png", "four.md", "five.md"}
+	if _, got := Targets(page); !slices.Equal(got, want) {
+		t.Fatalf("targets = %q, want %q", got, want)
+	}
+	if text, got := Targets("no link"); text != "no link" || got != nil {
+		t.Fatalf("%q %q", text, got)
+	}
+}
`````

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/mdlinks -count=1`
Expected: FAIL, 26 cases of the new table, `TestLinksOnly/files` and the decoding test. Among them:

```text
--- FAIL: TestLinksOnly/files
    mdlinks_test.go:81: no parser here reads MDX as its renderer does
--- FAIL: TestLinksOnlyReadsAPageAsGitHubDoes/an_entity_in_the_scheme
    mdlinks_test.go:184: links-only = true (), want false
--- FAIL: TestLinksOnlyReadsAPageAsGitHubDoes/a_sentence_after_a_label
    mdlinks_test.go:184: links-only = true (), want false
--- FAIL: TestLinksOnlyReadsAPageAsGitHubDoes/a_link_nested_four_spaces_deep
    mdlinks_test.go:184: links-only = false (website/content/docs/a.md: changed beyond link targets), want true
--- FAIL: TestTargetsAreDecodedInOrder
    mdlinks_test.go:197: targets = ["front.md" "one.md" "two.md?a=1&amp;b=2" "unused.md" "three\\_x.png" "four.md" "five.md"], want ["one.md" "two.md?a=1&b=2" "three_x.png" "four.md" "five.md"]
```

- [ ] **Step 3: Replace the reader**

The whole file, as this task leaves it:

```go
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

// retargetOK is R52's rule for a changed pair: relative to relative — hosts empty on both sides,
// so a protocol-relative //host is never "relative" — or https staying on its host without crossing
// a user-owned path boundary, or an archive of exactly the old target. Never another scheme.
func retargetOK(from, to string) bool {
	fs, fh := targetKind(from)
	ts, th := targetKind(to)
	if fs == "" && fh == "" && ts == "" && th == "" {
		return true
	}
	if fs != "https" || ts != "https" || fh == "" {
		return false
	}
	if th == "web.archive.org" {
		archived, ok := archiveTarget(to)
		return ok && archived == from
	}
	if fh != th {
		return false
	}
	return sameUserPath(from, to)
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
			if to := ph.targets[i]; from != to && !retargetOK(from, to) {
				return false, p + ": retargeted " + from + " to " + to
			}
		}
	}
	return true, ""
}
```

- [ ] **Step 4: Run the package and its two callers**

Run: `go test ./internal/factory/mdlinks ./internal/factory/intake -count=1`
Expected: `ok` twice.

- [ ] **Step 5: Say it on the pages**

```diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -146,0 +147,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **`links-only` reads the page with a Markdown parser.** A target written with HTML entities or with a
+  `..` segment can no longer hide another host or owner, and a sentence in brackets is no longer taken
+  for a link. `.mdx` files no longer qualify: a policy that must cover them needs another shape, or a
+  reviewer. Links in deeply nested lists and targets with parentheses, refused until now, pass.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -255 +255,2 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| Built-in shape | `docs-links` is held to `diffShape: links-only` when it declares none, and may declare no other. `links-only` reads `.md` and `.mdx` files only; any other changed path refuses `class_mismatch` even when `allowedFiles` admits it |
+| Built-in shape | `docs-links` is held to `diffShape: links-only` when it declares none, and may declare no other. `links-only` reads `.md` files only; any other changed path, `.mdx` included, refuses `class_mismatch` even when `allowedFiles` admits it |
+| What `links-only` compares | Both versions of the page, parsed as GitHub parses them. Every byte outside a link, image or definition target must be the same, and so must the rendered page. A target is read with its entities and escapes decoded. Front matter, HTML, code, `<https://…>` links and Hugo's `relref` shortcode are text: changing one refuses `class_mismatch` |
```

- [ ] **Step 6: Commit**

```bash
bash hack/docs.sh
git add internal/factory/mdlinks website/content/docs
git commit -m "fix(gate): read link targets with a Markdown parser"
```

### Task 2: An external link moves only with a reviewer (MS2)

**Files:**
- Modify: `internal/factory/mdlinks/mdlinks.go` (`retargetOK` becomes `retarget`; new `External`)
- Modify: `internal/factory/reconciler/arm.go` (`verdictEvidence`, `decide`)
- Modify: `internal/factory/reasons/reasons.go:206`, `internal/summary/waiting.go:250` (one sentence)
- Generated: `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`, the reason table
- Test: `internal/factory/mdlinks/mdlinks_test.go`, `internal/factory/reconciler/select_test.go`
- Test fixtures: 16 test files and 14 files of `internal/factory/reconciler/testdata/conformance/` (Step 1)
- Docs: `reference/merge-policies.md`, `reference/narration.md`, `concepts/factory.md`, `operate/upgrading.md`

**Interfaces:**
- Consumes: Task 1's `Targets`.
- Produces: `func External(base, head map[string]string) bool`, and `func verdictEvidence(in ArmInputs, cfg *config.Config, cl config.Class) string`, which now also answers for adopted policies.

- [ ] **Step 1: Make the shared fixtures move a relative link**

Many tests use an external retarget on a task without a reviewer, only as "a change `docs-links` accepts". They keep their meaning with a relative one:

```bash
cd internal/factory/reconciler
sed -i -e 's#\[x\](https://example.com/old)#[x](old.md)#g; s#\[x\](https://example.com/new)#[x](new.md)#g' \
  $(grep -rlE '\[x\]\(https://example.com/(old|new)\)' .)
sed -i 's#URL: "https://example.com/old"#URL: "old.md"#' skillgate_test.go
sed -i -e 's#\[a\](https://x/old)#[a](old.md)#g; s#\[a\](https://x/new)#[a](new.md)#g' \
  arm_test.go authority_test.go gatepath_test.go hold_test.go
cd - && go test ./internal/factory/reconciler -count=1
```

Expected: 30 files, 59 lines, and `ok`: the change itself is not in yet.

- [ ] **Step 2: Write the failing tests**

```diff
--- a/internal/factory/mdlinks/mdlinks_test.go
+++ b/internal/factory/mdlinks/mdlinks_test.go
@@ -202 +202,25 @@ func TestTargetsAreDecodedInOrder(t *testing.T) {
 }
+
+// Which moves of a links-only diff only a reviewer can judge: another page of the same host. A relative
+// target stays in the repository, and an archive holds exactly the old page.
+func TestExternal(t *testing.T) {
+	for name, c := range map[string]struct {
+		base, head string
+		want       bool
+	}{
+		"relative to relative":            {"[a](old.md)", "[a](new.md)", false},
+		"an archive of the old target":    {"[a](https://example.com/x)", "[a](https://web.archive.org/web/2020/https://example.com/x)", false},
+		"another page of the host":        {"[a](https://example.com/old)", "[a](https://example.com/new)", true},
+		"another package of a registry":   {"[a](https://pypi.org/project/requests)", "[a](https://pypi.org/project/requestz)", true},
+		"another owner on a gist host":    {"[a](https://gist.github.com/org/1)", "[a](https://gist.github.com/evil/1)", true},
+		"one external among relatives":    {"[a](old.md) [b](https://example.com/old)", "[a](new.md) [b](https://example.com/new)", true},
+		"an external link left as it was": {"[a](old.md) [b](https://example.com/x)", "[a](new.md) [b](https://example.com/x)", false},
+		"a move links-only refuses":       {"[a](old.md)", "[a](https://example.com/x)", true},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := External(map[string]string{testFile: c.base}, map[string]string{testFile: c.head}); got != c.want {
+				t.Fatalf("external = %v, want %v", got, c.want)
+			}
+		})
+	}
+}
```

```diff
--- a/internal/factory/reconciler/select_test.go
+++ b/internal/factory/reconciler/select_test.go
@@ -151 +151,60 @@ func TestPauseStopsPoliciesButApproveToMergeStillWorks(t *testing.T) {
 }
+
+// A links-only policy says where a link may move, not that the new page is the right one: without a
+// reviewer, a move to another page of an external host is a human's.
+func TestAnExternalRetargetNeedsAReviewer(t *testing.T) {
+	relative := changed("[x](old.md)", "[x](new.md)")
+	archive := changed("[x](https://example.com/old)", "[x](https://web.archive.org/web/2020/https://example.com/old)")
+	external := changed("[x](https://example.com/old)", "[x](https://example.com/new)")
+	noReviewer := func(in *ArmInputs) { in.Task.Spec.Template, in.Task.Status.Verdict, in.Verifiers = "solo", "", nil }
+	for name, tc := range map[string]struct {
+		files           struct{ Base, Head map[string]string }
+		tweak           func(*ArmInputs)
+		verdict, reason string
+	}{
+		"external, reviewed":       {external, func(*ArmInputs) {}, "arm", ""},
+		"external, no reviewer":    {external, noReviewer, "human", reasonNoPolicy},
+		"relative, no reviewer":    {relative, noReviewer, "arm", ""},
+		"an archive, no reviewer":  {archive, noReviewer, "arm", ""},
+		"external, in shadow only": {external, func(in *ArmInputs) { noReviewer(in); shadowOnly(in, "docs-links") }, "human", reasonNoPolicy},
+	} {
+		t.Run(name, func(t *testing.T) {
+			in := selectInputs()
+			delete(in.Cfg.Repositories[0].Classes, "docs")
+			in.Files = tc.files
+			tc.tweak(&in)
+			d := DecideArm(in)
+			if d.Verdict != tc.verdict || d.Reason != tc.reason {
+				t.Fatalf("%s:%s considered=%s, want %s:%s", d.Verdict, d.Reason, d.Rows.Considered, tc.verdict, tc.reason)
+			}
+			if tc.reason == reasonNoPolicy && d.Rows.Considered != "docs-links:"+reasonVerdictMissing {
+				t.Fatalf("considered=%s, want docs-links:%s", d.Rows.Considered, reasonVerdictMissing)
+			}
+		})
+	}
+}
+
+// An adopted pull request has no reviewer run, so an adopted links-only policy never merges one.
+func TestAnAdoptedExternalRetargetIsAHumans(t *testing.T) {
+	cl := config.Class{Live: true, DiffShape: "links-only", Author: &config.Author{Adopt: &config.Adopt{Logins: []string{bot}, Branches: []string{"^links/"}}}}
+	in := selectInputs()
+	in.Cfg.Repositories[0].Classes = map[string]config.Class{"bot-links": cl}
+	in.Task = armTask("bot-links", "", "")
+	in.PR.Author, in.PR.HeadRef = bot, "links/fix"
+	in.Adoption = Adoption{Read: true, CommitAuthors: []string{bot}, Pushed: pushFactory}
+	in.Files = changed("[x](https://example.com/old)", "[x](https://example.com/new)")
+	if d := DecideArm(in); d.Verdict != "human" || d.Reason != reasonVerdictMissing {
+		t.Fatalf("%s:%s, want human:%s", d.Verdict, d.Reason, reasonVerdictMissing)
+	}
+	in.Files = changed("[x](old.md)", "[x](new.md)")
+	if d := DecideArm(in); d.Verdict != "arm" {
+		t.Fatalf("a relative move needs no reviewer: %s:%s", d.Verdict, d.Reason)
+	}
+}
+
+// shadowOnly puts the policy name in shadow.
+func shadowOnly(in *ArmInputs, name string) {
+	cl := in.Cfg.Repositories[0].Classes[name]
+	cl.Live, cl.Shadow = false, true
+	in.Cfg.Repositories[0].Classes[name] = cl
+}
```

- [ ] **Step 3: Run them to see them fail**

Run: `go test ./internal/factory/mdlinks ./internal/factory/reconciler -run 'TestExternal|ExternalRetarget' -count=1`
Expected: `undefined: External` for the first package, and for the second:

```text
--- FAIL: TestAnExternalRetargetNeedsAReviewer/external,_no_reviewer
    select_test.go:178: arm: considered=, want human:no_policy_matched
--- FAIL: TestAnExternalRetargetNeedsAReviewer/external,_in_shadow_only
    select_test.go:178: shadow:shadow_would_arm considered=, want human:no_policy_matched
--- FAIL: TestAnAdoptedExternalRetargetIsAHumans
    select_test.go:197: arm:, want human:reviewer_verdict_missing
```

- [ ] **Step 4: Tell the moves apart, and ask for the verdict**

```diff
--- a/internal/factory/mdlinks/mdlinks.go
+++ b/internal/factory/mdlinks/mdlinks.go
@@ -212,22 +212,31 @@ func targetKind(t string) (scheme, host string) {

-// retargetOK is R52's rule for a changed pair: relative to relative — hosts empty on both sides,
-// so a protocol-relative //host is never "relative" — or https staying on its host without crossing
-// a user-owned path boundary, or an archive of exactly the old target. Never another scheme.
-func retargetOK(from, to string) bool {
+// move is what R52's rule says of one changed target.
+type move int
+
+const (
+	refused    move = iota
+	mechanical      // the check alone settles it
+	external        // allowed, but only a reviewer can judge the new page
+)
+
+// retarget is R52's rule for a changed pair: relative to relative — hosts empty on both sides,
+// so a protocol-relative //host is never "relative" — or an archive of exactly the old target, both
+// mechanical; https staying on its host without crossing a user-owned path boundary is external.
+// Never another scheme.
+func retarget(from, to string) move {
 	fs, fh := targetKind(from)
 	ts, th := targetKind(to)
-	if fs == "" && fh == "" && ts == "" && th == "" {
-		return true
-	}
-	if fs != "https" || ts != "https" || fh == "" {
-		return false
-	}
-	if th == "web.archive.org" {
-		archived, ok := archiveTarget(to)
-		return ok && archived == from
-	}
-	if fh != th {
-		return false
+	switch {
+	case fs == "" && fh == "" && ts == "" && th == "":
+		return mechanical
+	case fs != "https" || ts != "https" || fh == "":
+		return refused
+	case th == "web.archive.org":
+		if archived, ok := archiveTarget(to); ok && archived == from {
+			return mechanical
+		}
+	case fh == th && sameUserPath(from, to):
+		return external
 	}
-	return sameUserPath(from, to)
+	return refused
 }
@@ -296,3 +305,3 @@ func LinksOnly(base, head map[string]string) (bool, string) {
 		for i, from := range pb.targets {
-			if to := ph.targets[i]; from != to && !retargetOK(from, to) {
+			if to := ph.targets[i]; from != to && retarget(from, to) == refused {
 				return false, p + ": retargeted " + from + " to " + to
@@ -303 +312,16 @@ func LinksOnly(base, head map[string]string) (bool, string) {
 }
+
+// External is whether a links-only diff moves a target to another page of an external host, which only
+// a reviewer can judge. A diff LinksOnly refuses may read either way.
+func External(base, head map[string]string) bool {
+	for p := range head {
+		_, from := Targets(base[p])
+		_, to := Targets(head[p])
+		for i := range min(len(from), len(to)) {
+			if from[i] != to[i] && retarget(from[i], to[i]) != mechanical {
+				return true
+			}
+		}
+	}
+	return false
+}
```

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -22,2 +22,3 @@ import (
 	"github.com/Smana/maku/internal/factory/grant"
+	"github.com/Smana/maku/internal/factory/mdlinks"
 	"github.com/Smana/maku/internal/factory/repopath"
@@ -263,3 +264,3 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	if cl.Adopted() {
-		rows.Evidence = adoptEvidence(in, cl)
+		rows.Evidence = cmp.Or(adoptEvidence(in, cl), verdictEvidence(in, cfg, cl))
 	} else {
@@ -801,6 +802,8 @@ func agentEvidence(in ArmInputs, cfg *config.Config, cl config.Class) string {
 // verdictEvidence is MR12: a policy with a diff shape or an oracle has the diff checked
-// mechanically; any other merges only on a reviewer's favourable verdict, so a workflow without a
-// reviewer leaves it reviewer_verdict_missing. A workflow with one has had its approve read.
+// mechanically, and an adopted one has its author's evidence; any other, or a links-only diff that
+// moves an external link (MS2), merges only on a reviewer's favourable verdict, so a workflow without
+// a reviewer leaves it reviewer_verdict_missing. A workflow with one has had its approve read.
 func verdictEvidence(in ArmInputs, cfg *config.Config, cl config.Class) string {
-	if cl.DiffShape != "" || cl.Oracle != nil || slices.Contains(cfg.Templates[in.Task.Spec.Template].Roles, "reviewer") {
+	checked := cl.DiffShape != "" || cl.Oracle != nil || cl.Adopted()
+	if checked && !movesExternalLink(in, cl) || slices.Contains(cfg.Templates[in.Task.Spec.Template].Roles, "reviewer") {
 		return ""
@@ -810,3 +813,9 @@ func verdictEvidence(in ArmInputs, cfg *config.Config, cl config.Class) string {

-// reasonVerdictMissing: no reviewer read the change, and its policy has no shape to check it (MR12).
+// movesExternalLink is whether a links-only policy's diff, once read, moves a link to another page of
+// its external host. An oracle already holds each move to the snapshot its finding gave.
+func movesExternalLink(in ArmInputs, cl config.Class) bool {
+	return in.DiffRead && cl.DiffShape == "links-only" && cl.Oracle == nil && mdlinks.External(in.Files.Base, in.Files.Head)
+}
+
+// reasonVerdictMissing: no reviewer read the change, and its policy's checks do not judge it (MR12).
 const reasonVerdictMissing = "reviewer_verdict_missing"
```

The reason's sentence spoke of shapes only. In `reasons.go` and `waiting.go`, it becomes `no reviewer read this change, and the checks of its policy do not judge it`.

- [ ] **Step 5: Regenerate, run, build the page**

```bash
bash hack/docs.sh            # the reason table and web/src/reasons.ts
task ui:build                # one line of internal/humanapi/ui/dist/assets/app.js
go test ./internal/factory/mdlinks ./internal/factory/reconciler ./internal/factory/reasons ./internal/summary -count=1
```

Expected: `ok` four times.

- [ ] **Step 6: Say it on the pages**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -201 +201 @@ shadow decision. With no class `live` or `shadow` it reads nothing and hands off
-| 6 | The template's reviewer approved, the room reported the head, and every approval is of that head (a policy with no `diffShape` and no `oracle` also requires a reviewer's approve, refusing `reviewer_verdict_missing` otherwise) | `no_approving_verdict`, `head_unreported`, `verdict_stale`, `reviewer_verdict_missing` |
+| 6 | The template's reviewer approved, the room reported the head, and every approval is of that head (a policy with no `diffShape` and no `oracle`, or a `links-only` one when an external link moves to another page, also requires a reviewer's approve, refusing `reviewer_verdict_missing` otherwise) | `no_approving_verdict`, `head_unreported`, `verdict_stale`, `reviewer_verdict_missing` |
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -150,0 +151,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **An external link needs a reviewer to move.** Under a `links-only` policy, a link moved to another page
+  of the same external host now merges only when a reviewer approved it, so not in the `quick` workflow
+  ([which moves]({{< relref "/docs/reference/merge-policies.md#link-moves" >}})). Relative links, and a
+  `web.archive.org` copy of the old page, still merge on the check alone.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -102,2 +102,3 @@ the window, or by a follow-up fix the monitor reads: either is a wrong call agai
-`[guide](https://example.com/new)` in `docs/setup.md` holds. One that also rewords the link text
-does not: `class_mismatch` (not a links-only diff).
+`[guide](https://example.com/new)` in `docs/setup.md` holds once a reviewer approved it
+([why](#link-moves)). One that also rewords the link text does not: `class_mismatch` (not a
+links-only diff).
@@ -133,0 +135,9 @@ and every merge of it is unchecked.
+#### Which link moves need a reviewer {#link-moves}
+
+| Under `diffShape: links-only`, a link moves | Without a reviewer in the workflow |
+|---|---|
+| From one relative target to another | Holds |
+| From an `https` page to a `web.archive.org` copy of exactly that page | Holds |
+| To another page of the same `https` host, and of the same owner on GitHub, GitLab and Bitbucket | `reviewer_verdict_missing` |
+| Anywhere else | `class_mismatch`, with a reviewer or not |
+
@@ -243 +253 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| A policy holds | Every condition it declares holds on the diff. A policy with no `diffShape` and no `oracle` also needs a reviewer's approve: without a reviewer in the workflow it refuses `reviewer_verdict_missing` (MR12) |
+| A policy holds | Every condition it declares holds on the diff. A policy with no `diffShape` and no `oracle` also needs a reviewer's approve: without a reviewer in the workflow it refuses `reviewer_verdict_missing` (MR12). So does a `links-only` policy when a link moves to another page of an external host: see [which link moves need a reviewer](#link-moves) |
@@ -978 +988 @@ The gate's policy-related reasons. Every other reason is in [the factory]({{< re
-| `reviewer_verdict_missing` | no reviewer read this change, and its policy has no shape to check it | a maintainer reviews the task and chooses the next step |
+| `reviewer_verdict_missing` | no reviewer read this change, and the checks of its policy do not judge it | a maintainer reviews the task and chooses the next step |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -170 +170 @@ An approval counts only once the head has stopped moving. GitHub must have recor
-| `reviewer_verdict_missing` | In `considered=`: a policy with no `diffShape` and no `oracle` holds only on a reviewer's approve, and the workflow has no reviewer |
+| `reviewer_verdict_missing` | In `considered=`: a policy with no `diffShape` and no `oracle`, or a `links-only` one when a link moves to another page of an external host, holds only on a reviewer's approve, and the workflow has no reviewer |
```

- [ ] **Step 7: Commit**

```bash
git add -A internal web/src/reasons.ts website/content/docs
git commit -m "fix(gate): require a reviewer to move an external link"
```

---

# Pull request 2: the order of the decision

Branch `fix/gate-judges-the-diff`, title `fix(gate): judge every policy on the diff itself`. Needs pull request 1 (the fixtures, and `verdictEvidence` reads the diff).

### Task 3: `requiresApproval` is read before a policy's own refusals (MS4)

**Files:**
- Modify: `internal/factory/reconciler/arm.go` (`judge`, `decide`; `agentEvidence` goes), `evaluate.go` (`withApproval` becomes `asksApproval`), `select.go`, `backtest.go`
- Test: `internal/factory/reconciler/select_test.go`, `arm_test.go`
- Docs: `reference/merge-policies.md`, `operate/upgrading.md`, `website/static/images/diagrams/docs-reference-merge-policies-resolution-order.drawio` and its `.svg`

**Interfaces:**
- Consumes: Task 2's `verdictEvidence`.
- Produces: one place for a policy's own rows, central or repository, one policy or many:

```go
func judge(in ArmInputs, cfg *config.Config, rc *config.Repository, name string, cl config.Class, approval []string,
	rows decision.Rows) (d ArmDecision, holds bool)
```

  Its order: declared conditions, a live policy's `requiresApproval`, the stage (`missingRequiredStage`) and verdict (`verdictEvidence`) rows, the breaker, the day. **The workflow-guarantees plan changes `missingRequiredStage(in ArmInputs, cfg *config.Config, cl config.Class) string` only: `judge` is its one caller.** `rows.Evidence` names a missing stage or verdict even when the reason is `approval_required`, so a backtest leaves that decision alone.

- [ ] **Step 1: Write the failing test**

```diff
--- a/internal/factory/reconciler/select_test.go
+++ b/internal/factory/reconciler/select_test.go
@@ -204,7 +204,37 @@ func TestAnAdoptedExternalRetargetIsAHumans(t *testing.T) {

-// shadowOnly puts the policy name in shadow.
-func shadowOnly(in *ArmInputs, name string) {
+// A live policy's requiresApproval is read as soon as its conditions hold: nothing that would keep the
+// policy itself from merging lets a looser one merge past the paths it asks a maintainer about.
+func TestALiveApprovalSubsetHoldsWhateverThePolicyLacks(t *testing.T) {
+	for name, tweak := range map[string]func(*ArmInputs){
+		"reviewed":           func(*ArmInputs) {},
+		"no reviewer":        func(in *ArmInputs) { in.Task.Spec.Template, in.Task.Status.Verdict, in.Verifiers = "solo", "", nil },
+		"a stage it needs":   func(in *ArmInputs) { setClass(in, "docs", func(cl *config.Class) { cl.Requires = []string{"tests"} }) },
+		"paused":             func(in *ArmInputs) { in.PausedByClass = map[string]bool{"docs": true} },
+		"at its day":         func(in *ArmInputs) { in.ArmedByClass = map[string]int{"docs": 5} },
+		"the repository day": func(in *ArmInputs) { in.ArmedToday = in.Cfg.Repositories[0].Merge.PerDay() },
+	} {
+		t.Run(name, func(t *testing.T) {
+			in := selectInputs()
+			setClass(&in, "docs", func(cl *config.Class) {
+				cl.RequiresApproval = []config.ApprovalLeaf{{ChangedFiles: []string{`^website/content/`}}}
+			})
+			tweak(&in)
+			d := DecideArm(in)
+			if d.Verdict != "human" || d.Reason != reasonApprovalRequired || d.Matched != "docs" {
+				t.Fatalf("%s:%s matched=%s considered=%s, want human:approval_required under docs", d.Verdict, d.Reason, d.Matched, d.Rows.Considered)
+			}
+		})
+	}
+}
+
+// setClass edits the policy name of in's repository.
+func setClass(in *ArmInputs, name string, edit func(*config.Class)) {
 	cl := in.Cfg.Repositories[0].Classes[name]
-	cl.Live, cl.Shadow = false, true
+	edit(&cl)
 	in.Cfg.Repositories[0].Classes[name] = cl
 }
+
+// shadowOnly puts the policy name in shadow.
+func shadowOnly(in *ArmInputs, name string) {
+	setClass(in, name, func(cl *config.Class) { cl.Live, cl.Shadow = false, true })
+}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/reconciler -run TestALiveApprovalSubsetHolds -count=1`
Expected: the `reviewed` case passes, and the others fail:

```text
--- FAIL: …/no_reviewer
    select_test.go:224: arm: matched=docs-links considered=docs:reviewer_verdict_missing, want human:approval_required under docs
--- FAIL: …/a_stage_it_needs
    select_test.go:224: arm: matched=docs-links considered=docs:required_stage_missing, want human:approval_required under docs
--- FAIL: …/paused
    select_test.go:224: arm: matched=docs-links considered=, want human:approval_required under docs
--- FAIL: …/at_its_day
    select_test.go:224: arm: matched=docs-links considered=, want human:approval_required under docs
--- FAIL: …/the_repository_day
    select_test.go:224: human:auto_merge_cap matched=docs-links considered=, want human:approval_required under docs
```

The first four are the fault: a stricter policy waits for a person, and another one merges the path.

- [ ] **Step 3: Give `judge` every row of the policy**

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -72,3 +72,3 @@ type ArmInputs struct {
 	// Grants are the saved approval grants of the task's repository and class, read immediately
-	// before the decision (merge policy stage 5): withApproval consults them in a live class only.
+	// before the decision (merge policy stage 5): judge consults them in a live class only.
 	// Never part of a fixture: a replay reads the subset as a human's, as the gate did without them.
@@ -224,6 +224,6 @@ func DecideArm(in ArmInputs) ArmDecision {
 	// B13, PR12: a central class's requiresApproval asks as a repository policy's does.
-	return withGatePath(withApproval(decide(in, cfg, rc, cl), in, approvalPaths(cl)), in, rc, cl.ProtectedFiles)
+	return withGatePath(decide(in, cfg, rc, cl, approvalPaths(cl)), in, rc, cl.ProtectedFiles)
 }

-// approvalPaths flattens a class's requiresApproval into the subset withApproval reads.
+// approvalPaths flattens a class's requiresApproval into the subset judge reads.
 func approvalPaths(cl config.Class) []string {
@@ -236,6 +236,7 @@ func approvalPaths(cl config.Class) []string {

-// decide is DecideArm's rule on the class cl, wherever it was read: the central config, or a
-// repository's policy (DecideArmUnder). Everything else is read from the central config. It is
-// the one-policy path (MR1): a task with findings, an adopted pull request, or DecideArmUnder.
-func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.Class) ArmDecision {
+// decide is DecideArm's rule on the class cl and its approval subset, wherever they were read: the
+// central config, or a repository's policy (DecideArmUnder). Everything else is read from the central
+// config. It is the one-policy path (MR1): a task with findings, an adopted pull request, or
+// DecideArmUnder.
+func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.Class, approval []string) ArmDecision {
 	class := in.Task.Spec.PredictedClass
@@ -264,5 +265,5 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	if cl.Adopted() {
-		rows.Evidence = cmp.Or(adoptEvidence(in, cl), verdictEvidence(in, cfg, cl))
+		rows.Evidence = adoptEvidence(in, cl)
 	} else {
-		rows.Evidence = agentEvidence(in, cfg, cl)
+		rows.Evidence = runEvidence(in, cfg)
 	}
@@ -278,3 +279,3 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	}
-	d, _ := judge(in, rc, class, cl, rows)
+	d, _ := judge(in, cfg, rc, class, cl, approval, rows)
 	return withIntegrationHold(in.Integration, d)
@@ -363,6 +364,11 @@ func front(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.Cl

-// judge is one policy's own rows, on a pull request whose base, author and evidence hold: its
-// declared conditions, then its breaker and its day. holds is true when every declared condition
-// held, whatever the breaker and the day then say.
-func judge(in ArmInputs, rc *config.Repository, name string, cl config.Class, rows decision.Rows) (ArmDecision, bool) {
+// judge is one policy's own rows, on a pull request whose base, author and run evidence hold, in
+// order: its declared conditions; the paths it asks a maintainer to approve; the stages and the verdict
+// it needs; its breaker and its day. A live policy asks for the approval first, so a policy that could
+// not merge for one of the later rows still holds the paths it guards (MS4). A saved grant that covers
+// them answers for the maintainer, and the record of the arm names it (merge policy stage 5, MP9); a
+// shadow policy never consults one. holds is true when every row before the breaker and the day held.
+// A nil cfg replays a recorded decision, whose stages and verdict the record already holds.
+func judge(in ArmInputs, cfg *config.Config, rc *config.Repository, name string, cl config.Class, approval []string,
+	rows decision.Rows) (ArmDecision, bool) {
 	rows, reason, wait := declared(cl, in, rows)
@@ -373,8 +379,30 @@ func judge(in ArmInputs, rc *config.Repository, name string, cl config.Class, ro
 	}
+	missing := ""
+	if cfg != nil {
+		missing = cmp.Or(missingRequiredStage(in, cfg, cl), verdictEvidence(in, cfg, cl)) // WR6, E7, MR12
+	}
 	paused := in.pausedOf(name)
 	capped := in.ArmedToday >= rc.Merge.PerDay() || (cl.MaxPerDay > 0 && in.armedOf(name) >= cl.MaxPerDay)
-	rows.Paused, rows.Capped, rows.Gated = paused, capped, true
+	if missing != "" {
+		rows.Evidence = missing
+	} else {
+		rows.Paused, rows.Capped, rows.Gated = paused, capped, true
+	}
+	asks, granted := asksApproval(in, approval), ""
+	if asks && cl.Live {
+		g, ok := grantFor(in, name, approval)
+		if !ok {
+			return ArmDecision{Verdict: "human", Reason: reasonApprovalRequired, Matched: name, Rows: rows}, false
+		}
+		granted = g.Ref()
+	}
 	switch {
+	case missing != "":
+		return ArmDecision{Verdict: "human", Reason: missing, Matched: name, Rows: rows}, false
 	case !cl.Live: // R32, AM4: every condition holds; the gate is in shadow, which nothing blocks
-		return ArmDecision{Verdict: "shadow", Reason: "shadow_would_arm", Matched: name, Paused: paused, Capped: capped, Rows: rows}, true
+		reason = "shadow_would_arm"
+		if asks {
+			reason = reasonShadowApproval
+		}
+		return ArmDecision{Verdict: "shadow", Reason: reason, Matched: name, Paused: paused, Capped: capped, Rows: rows}, true
 	case paused:
@@ -384,2 +412,3 @@ func judge(in ArmInputs, rc *config.Repository, name string, cl config.Class, ro
 	}
+	rows.Grant = granted
 	return ArmDecision{Verdict: "arm", Matched: name, Rows: rows}, true
@@ -788,15 +817,2 @@ func holdLabelled(in ArmInputs) (ArmDecision, bool) {

-// agentEvidence is the agents author mode's evidence for the policy cl (R02, R03, SC-14, MR12):
-// "" when the room reported this head, the verifiers approved it, its trailer names one of the
-// task's runs and, for a policy with no diff shape and no oracle, a reviewer read it.
-func agentEvidence(in ArmInputs, cfg *config.Config, cl config.Class) string {
-	if e := runEvidence(in, cfg); e != "" {
-		return e
-	}
-	if e := missingRequiredStage(in, cfg, cl); e != "" {
-		return e
-	}
-	return verdictEvidence(in, cfg, cl)
-}
-
 // verdictEvidence is MR12: a policy with a diff shape or an oracle has the diff checked
```

```diff
--- a/internal/factory/reconciler/backtest.go
+++ b/internal/factory/reconciler/backtest.go
@@ -34,4 +34,4 @@ func DecideRecordedPolicy(rows decision.Rows, diff forge.Diff, checks forge.Chec
 	}
-	d, _ := judge(in, rc, class, resolved, rows)
-	return withApproval(d, in, approvalPaths(resolved))
+	d, _ := judge(in, nil, rc, class, resolved, approvalPaths(resolved), rows)
+	return d
 }
--- a/internal/factory/reconciler/evaluate.go
+++ b/internal/factory/reconciler/evaluate.go
@@ -26,30 +26,11 @@ func DecideArmUnder(in ArmInputs, cl *config.Class, approval []string) ArmDecisi
 	if cl == nil {
-		return withGatePath(decide(in, cfg, rc, config.Class{}), in, rc, nil)
+		return withGatePath(decide(in, cfg, rc, config.Class{}, nil), in, rc, nil)
 	}
-	d := decide(in, cfg, rc, withShape(*cl, in.Task.Spec.PredictedClass))
-	return withGatePath(withApproval(d, in, approval), in, rc, cl.ProtectedFiles)
+	d := decide(in, cfg, rc, withShape(*cl, in.Task.Spec.PredictedClass), approval)
+	return withGatePath(d, in, rc, cl.ProtectedFiles)
 }

-// withApproval applies the approval subset to a class decision: an arm or a shadow of the class,
-// not a maintainer's approval, which is a human's judgement already (AM1). The subset reads the
-// diff and holds until it is read. In a live class, a saved grant that covers what the subset
-// caught keeps the arm, and the record names it (merge policy stage 5, MP9); a shadow class never
-// consults one.
-func withApproval(d ArmDecision, in ArmInputs, approval []string) ArmDecision {
-	classArm := d.Verdict == "arm" && d.Reason == ""
-	if len(approval) == 0 || !in.DiffRead || (!classArm && d.Verdict != "shadow") {
-		return d
-	}
-	if filefence.ProtectedFiles(config.Class{ProtectedFiles: approval}, in.Stats) == "" {
-		return d
-	}
-	if d.Verdict == "shadow" {
-		d.Reason = reasonShadowApproval
-		return d
-	}
-	if g, ok := grantFor(in, d.Matched, approval); ok {
-		d.Rows.Grant = g.Ref()
-		return d
-	}
-	return ArmDecision{Verdict: "human", Reason: reasonApprovalRequired, Matched: d.Matched, Rows: d.Rows}
+// asksApproval is whether the diff, once read, changes a path of the approval subset.
+func asksApproval(in ArmInputs, approval []string) bool {
+	return len(approval) > 0 && in.DiffRead && filefence.ProtectedFiles(config.Class{ProtectedFiles: approval}, in.Stats) != ""
 }
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -142,12 +142,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 		r.Evidence = "ok"
-		d, holds := judge(in, rc, name, cl, r)
-		if e := missingRequiredStage(in, cfg, cl); holds && e != "" { // WR6/E7: a policy that holds needs its required stages
-			r.Evidence = e
-			d, holds = ArmDecision{Verdict: "human", Reason: e, Matched: name, Rows: r}, false
-		}
-		if e := verdictEvidence(in, cfg, cl); holds && e != "" { // MR12: a policy that holds needs a reviewer's verdict
-			r.Evidence = e
-			d, holds = ArmDecision{Verdict: "human", Reason: e, Matched: name, Rows: r}, false
-		}
-		d = withApproval(d, in, approvals[name])
+		d, holds := judge(in, cfg, rc, name, cl, approvals[name], r)
 		h := held{Name: name, Class: cl, Rows: d.Rows, Reason: d.Reason, D: d}
```

`TestVerdictRequiredWithoutShape` called the removed `agentEvidence`; it now reads the two rows that replace it:

```diff
--- a/internal/factory/reconciler/arm_test.go
+++ b/internal/factory/reconciler/arm_test.go
@@ -5,2 +5,3 @@ package reconciler
 import (
+	"cmp"
 	"errors"
@@ -317,3 +318,3 @@ func TestAMaintainersApprovalArmsWhenTheSwitchIsOn(t *testing.T) {
 // The unreported head is not redundant with row 2's head_unreported: row 3 decides before
-// agentEvidence is read, so without approvesHead's own check that approval arms (RED on fc87471f).
+// runEvidence is read, so without approvesHead's own check that approval arms (RED on fc87471f).
 func TestAnApprovalBindsToTheHeadsPush(t *testing.T) {
@@ -597,3 +598,3 @@ func TestVerdictRequiredWithoutShape(t *testing.T) {
 			cl := withShape(policies[c.policy], c.policy)
-			if got := agentEvidence(in, cfg, cl); got != c.want {
+			if got := cmp.Or(runEvidence(in, cfg), verdictEvidence(in, cfg, cl)); got != c.want {
 				t.Fatalf("got %q, want %q", got, c.want)
```

- [ ] **Step 4: Run the package and the backtest**

Run: `go test ./internal/factory/reconciler ./internal/factory/policyview -count=1`
Expected: `ok` twice. `TestAGrantNeverBypassesTheClass` still passes: a covering grant answers for the maintainer, and the cap still stops the merge.

- [ ] **Step 5: Say it on the pages**

```diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -154,0 +155,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **`requiresApproval` always holds.** A live policy that is paused, at its cap, or lacks a reviewer's
+  verdict or a required stage now still sends the paths it guards to a maintainer (`approval_required`).
+  Before, another live policy could merge them.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -244 +244 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-`select.go`, then `withApproval` in `evaluate.go`). The first row that refuses names the reason.
+`select.go`, each policy's own rows in `judge`). The first row that refuses names the reason.
@@ -246 +246 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-![Resolution order. Pull request, exact head; Fixed base, leak scan, required CI, contract, ownership fence, policy-bot, factory/hold; human / escalate / wait; Author mode, agents login, or adopted login + branch;, a maintainer's approval; human; arm: maintainer_approved; Findings, or adopted?; Its one class, as below; Evidence, verdict, reported head, trailer; and 34 more](/images/diagrams/docs-reference-merge-policies-resolution-order.svg)
+![Resolution order. Pull request, exact head; Fixed base, leak scan, required CI, contract, ownership fence, policy-bot, factory/hold; human / escalate / wait; Author mode, agents login, or adopted login + branch;, a maintainer's approval; human; arm: maintainer_approved; Findings, or adopted?; Its one class, as below; Evidence, verdict, reported head, trailer; and 33 more](/images/diagrams/docs-reference-merge-policies-resolution-order.svg)
@@ -263 +263 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| The approval subset | Applies to a policy's own arm or shadow, never to a maintainer's approval, which is already a human's. It is decided after the caps: a capped pull request says `auto_merge_cap`, not `approval_required` |
+| The approval subset | Applies to a policy's own arm or shadow, never to a maintainer's approval, which is already a human's. It is decided as soon as the policy's conditions hold, before its reviewer's verdict, its required stages, its breaker and its caps: a live policy that could not merge anyway still sends the paths it guards to a maintainer, and no other policy merges them |
```

- [ ] **Step 6: Redraw the resolution order**

The diagram asks for the approval last. In the `.drawio` file, everything above "Conditions" stays, and the rest becomes:

```mermaid
flowchart TD
  conds{"Conditions, in order:<br/>allowedFiles, protectedFiles, modifyOnly, maxPatchFiles,<br/>maxModifiedLines, diffShape, releaseAgeCheck, holdoutChecks"}
  conds -- refuse --> considered["considered=policy:reason"]
  conds -- hold --> subset{"requiresApproval<br/>of a live policy, caught a file?"}
  subset -- yes --> grant{"Active grant covers it?<br/>(approvalMemory)"}
  subset -- no --> needs{"Its stages and verdict<br/>are all there?"}
  grant -- no --> required["human: approval_required"]
  grant -- "yes, grant" --> needs
  needs -- missing --> considered
  needs -- hold --> pick{"Strictest live policy that holds"}
  pick -- "none, a shadow one holds" --> shadow["shadow: shadow_would_arm<br/>or shadow_would_require_approval"]
  pick -- "none at all" --> none["human: no_policy_matched"]
  pick -- "paused / capped" --> stop["human: class_paused / auto_merge_cap"]
  pick -- pass --> arm["arm<br/>grant=id:version, if one covers"]
```

Export that one file (it needs the draw.io desktop CLI and `uv`):

```bash
uv run website/scripts/build_diagrams.py --export-only --only docs-reference-merge-policies-resolution-order
git diff website/content/docs/reference/merge-policies.md
```

The export also rewrites the page's alt texts. Keep the one of this diagram, and drop the change to the "Concepts" one: its source still names the old `.github/agent-factory.yaml`, which the page corrected by hand.

- [ ] **Step 7: Commit**

```bash
git add internal/factory/reconciler website/content/docs website/static/images/diagrams
git commit -m "fix(gate): read requiresApproval before a policy's own refusals"
```

### Task 4: No policy decides on a diff nobody read (MS3)

**Files:**
- Create: `internal/factory/reconciler/diffcache.go`
- Modify: `internal/factory/reconciler/merge.go` (`awaitingCI`), `arm.go` (`Judged`, `undecided`), `select.go`, `dual.go`, `authority.go` (`gatePolicy.readsDiff` goes), `reconciler.go`
- Test: create `internal/factory/reconciler/diffread_test.go`; modify `gatepath_test.go`, `ledger_test.go`
- Docs: `reference/merge-policies.md`, `concepts/factory.md`, `operate/upgrading.md`

**Interfaces:**
- Consumes: Task 3's `judge`.
- Produces:
  - `ArmDecision.Judged bool`: a policy's own rows were read. With `in.DiffRead` false, the decision is provisional.
  - `diffCache` with `get(key string) (forge.Diff, bool)` and `put(key string, d forge.Diff)`, held by `Reconciler.diffs`; the key is `<repository>@<head>`.
  - For both sibling plans: **past `awaitingCI`'s diff read, a decision that names a policy chosen from the diff was judged on that diff**, so no record holds `shadow_would_arm` with `files=-`.

- [ ] **Step 1: Write the cache and its test**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"sync"

	"github.com/Smana/maku/internal/factory/forge"
)

// The bounds of diffCache.
const (
	diffCacheEntries = 64
	diffCacheBytes   = 32 << 20
)

// diffCache keeps the diffs of the heads whose tasks wait on a check, so a waiting task reads its
// head's diff once, not on every pass (MS3). It is bounded in entries and in bytes, the oldest out
// first; the newest is kept whatever its size. A miss, after a restart or an eviction, reads again.
// The zero value is ready to use.
type diffCache struct {
	mu    sync.Mutex
	items map[string]forge.Diff
	order []string // the keys, oldest first
	bytes int
}

func (c *diffCache) get(key string) (forge.Diff, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.items[key]
	return d, ok
}

// put keeps d under key, which names a commit: a key already held keeps the diff it has.
func (c *diffCache) put(key string, d forge.Diff) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; ok {
		return
	}
	if c.items == nil {
		c.items = map[string]forge.Diff{}
	}
	c.items[key], c.order, c.bytes = d, append(c.order, key), c.bytes+diffSize(d)
	for len(c.order) > 1 && (len(c.order) > diffCacheEntries || c.bytes > diffCacheBytes) {
		oldest := c.order[0]
		c.bytes -= diffSize(c.items[oldest])
		delete(c.items, oldest)
		c.order = c.order[1:]
	}
}

// diffSize is the bytes of text a diff holds.
func diffSize(d forge.Diff) int {
	n := 0
	for _, side := range []map[string]string{d.Base, d.Head} {
		for _, text := range side {
			n += len(text)
		}
	}
	return n
}
```

- [ ] **Step 2: Write the failing tests**

The whole new file, the cache's test included:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// twoPolicies are docs-links (a shape, one merge a day) and docs (prose), both live.
func twoPolicies() map[string]config.Class {
	return map[string]config.Class{
		"docs-links": {Live: true, DiffShape: "links-only", AllowedFiles: []string{`^.+\.md$`}, MaxModifiedLines: 20, MaxPerDay: 1},
		"docs":       {Live: true, AllowedFiles: []string{`^.+\.md$`}, MaxModifiedLines: 100},
	}
}

// reviewedRig is a reviewed task under classes, whose pull request rewords a page: prose, which
// docs-links refuses. authority reads the classes from the repository's own policy file.
func reviewedRig(t *testing.T, classes map[string]config.Class, authority bool) *rig {
	t.Helper()
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	if authority {
		resolved := map[string]mergepolicy.Resolved{}
		for name, cl := range classes {
			resolved[name] = mergepolicy.Resolved{Class: cl}
		}
		g = cutOverRig(t, snapshotOf(resolved), nil)
	} else {
		g.r.Cfg.Current().Repositories[0].Classes = classes
	}
	g.f.SetChecks(12, green("SUCCESS"))
	g.changes(testFile, "old prose", "new prose")
	ended := metav1.NewTime(now.Add(-20 * time.Minute))
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass, tk.Spec.Template = "review", "pair"
		tk.Status.Verdict = "approve"
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: "rev00001", Role: "reviewer", Trigger: "review", Verdict: "approve", HeadSHA: "abc", Finished: &ended})
	})
	return g
}

// changes makes the pull request modify one line of one file.
func (g *rig) changes(path, from, to string) {
	g.f.SetFiles(map[string]string{path: from}, map[string]string{path: to})
	g.f.SetFileStats(forge.FileStat{Path: path, Status: "modified", Additions: 1, Deletions: 1})
}

// pauseDocsLinks opens docs-links' breaker: one of its merges was reverted. capDocsLinks fills its day.
func (g *rig) pauseDocsLinks() {
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
}

func (g *rig) capDocsLinks() {
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
}

// No policy decides on a diff it has not read: a paused or capped policy whose conditions refuse the
// diff leaves it to the policy they hold for, or to no policy, under either authority.
func TestAPolicyThatRefusesTheDiffHoldsNothing(t *testing.T) {
	stop := map[string]func(*rig){"paused": (*rig).pauseDocsLinks, "at its day": (*rig).capDocsLinks}
	for name, blocked := range stop {
		for _, authority := range []bool{false, true} {
			where := map[bool]string{false: "central", true: "repository"}[authority]
			t.Run(name+"/"+where+"/prose merges under docs", func(t *testing.T) {
				g := reviewedRig(t, twoPolicies(), authority)
				blocked(g)
				tk := g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || classOf(tk) != "docs" || len(g.f.Armed()) != 1 {
					t.Fatalf("%s %s under %q, armed %v", tk.Status.Phase, tk.Status.Reason, classOf(tk), g.f.Armed())
				}
			})
			t.Run(name+"/"+where+"/a code change is no policy's", func(t *testing.T) {
				g := reviewedRig(t, twoPolicies(), authority)
				blocked(g)
				g.changes("cmd/main.go", "a", "b")
				tk := g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Reason != reasonNoPolicy || tk.Status.PullRequest.Policy != "" {
					t.Fatalf("%s %s under %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Policy)
				}
			})
		}
	}
}

// A maintainer's merge of a change docs-links never held for says nothing about docs-links, so its
// breaker stays open.
func TestAnUnrelatedMergeLeavesTheBreakerOpen(t *testing.T) {
	for name, change := range map[string]func(*rig){
		"a code change":      func(g *rig) { g.changes("cmd/main.go", "a", "b") },
		"a diff too large":   func(g *rig) { g.f.SetDiffError(forge.ErrDiffTooLarge) },
		"an unreadable diff": func(g *rig) { g.f.SetDiffError(forge.ErrNotAFile) },
	} {
		t.Run(name, func(t *testing.T) {
			classes := twoPolicies()
			delete(classes, "docs")
			g := reviewedRig(t, classes, false)
			g.pauseDocsLinks()
			change(g)
			cfg := g.r.Cfg.Current()
			rc := &cfg.Repositories[0]
			rc.Merge.Breaker = config.Breaker{Window: 1, MaxReverts: 1}
			g.reconcile(t, "3buqdlot", 1)
			pr, err := g.f.PullRequest(t.Context(), 12)
			if err != nil {
				t.Fatal(err)
			}
			pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "MERGED", "Smana", now, "m1"
			g.f.SetPR(pr)
			if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseDone {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
			if open, err := g.r.paused(t.Context(), cfg, rc, "docs-links"); err != nil || !open {
				t.Fatalf("docs-links' breaker is open: %v (%v)", open, err)
			}
		})
	}
}

// No would-merge is recorded on a diff nobody read: with docs-links at its day, a shadow docs says
// nothing of a code change, and says it on the prose it does hold for.
func TestAShadowRecordAlwaysCountsItsDiff(t *testing.T) {
	for name, c := range map[string]struct {
		path string
		want string
	}{
		"a code change": {"cmd/main.go", "decision=human:no_policy_matched files=1/0 lines=2/0 "},
		"prose":         {testFile, "class=docs decision=shadow:shadow_would_arm files=1/0 lines=2/100 "},
	} {
		t.Run(name, func(t *testing.T) {
			classes := twoPolicies()
			docs := classes["docs"]
			docs.Live, docs.Shadow = false, true
			classes["docs"] = docs
			g := reviewedRig(t, classes, false)
			g.capDocsLinks()
			g.changes(c.path, "a", "b")
			g.reconcile(t, "3buqdlot", 1)
			got := strings.Join(g.f.Comments(12), "\n")
			if !strings.Contains(got, c.want) || strings.Contains(got, "files=-") {
				t.Fatalf("want %q and no files=- in:\n%s", c.want, got)
			}
		})
	}
}

// An unread diff leaves every decision a policy made provisional, and only those: a decision of the
// rows no policy changes stands without it.
func TestAPolicysDecisionOnAnUnreadDiffIsProvisional(t *testing.T) {
	for name, c := range map[string]struct {
		tweak  func(*ArmInputs)
		reason string
		judged bool
	}{
		"arm":             {func(*ArmInputs) {}, "", true},
		"shadow":          {func(in *ArmInputs) { shadowOnly(in, "docs"); shadowOnly(in, "docs-links") }, "shadow_would_arm", true},
		"paused":          {func(in *ArmInputs) { in.PausedByClass = map[string]bool{"docs-links": true} }, "class_paused", true},
		"at its day":      {func(in *ArmInputs) { in.ArmedByClass = map[string]int{"docs-links": 1} }, "auto_merge_cap", true},
		"a missing stage": {func(in *ArmInputs) { needsTests(in, "docs"); needsTests(in, "docs-links") }, reasonNoPolicy, true},
		"no verdict": {func(in *ArmInputs) {
			delete(in.Cfg.Repositories[0].Classes, "docs-links")
			in.Task.Spec.Template, in.Task.Status.Verdict, in.Verifiers = "solo", "", nil
		}, reasonNoPolicy, true},
		"no candidate":     {func(in *ArmInputs) { clear(in.Cfg.Repositories[0].Classes) }, reasonNoPolicy, false},
		"head not known":   {func(in *ArmInputs) { in.ReportedHead = "" }, "head_unreported", false},
		"required CI runs": {func(in *ArmInputs) { in.Checks.Runs[0].State = "PENDING" }, "ci_pending", false},
	} {
		t.Run(name, func(t *testing.T) {
			in := selectInputs()
			in.DiffRead, in.Stats, in.Files.Base, in.Files.Head = false, nil, nil, nil
			c.tweak(&in)
			if d := DecideArm(in); d.Reason != c.reason || d.Judged != c.judged {
				t.Fatalf("%s:%s judged %v, want %s judged %v", d.Verdict, d.Reason, d.Judged, c.reason, c.judged)
			}
		})
	}
}

func needsTests(in *ArmInputs, name string) {
	setClass(in, name, func(cl *config.Class) { cl.Requires = []string{"tests"} })
}

// An adopted pull request waits days for its release age: a diff its class refuses is handed off now,
// not once the age has passed.
func TestAnAdoptedWaitIsJudgedOnItsDiff(t *testing.T) {
	g := adoptRig(t)
	g.setStatus(30, ageCheck, "PENDING", bot)
	g.f.SetFileStats(forge.FileStat{Path: depFile, Status: "modified", Additions: 400, Deletions: 400})
	tk := g.reconcile(t, adoptTask, 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "patch_too_large" {
		t.Fatalf("%s %s, want AwaitingHuman patch_too_large", tk.Status.Phase, tk.Status.Reason)
	}
}

// diffReads counts the reads of the pull request's diff.
type diffReads struct {
	forge.Merger
	n *int
}

func (m diffReads) Diff(ctx context.Context, base, head string) (forge.Diff, error) {
	*m.n++
	return m.Merger.Diff(ctx, base, head)
}

// A task waiting on a check is polled every pass, and its head's diff is read once: again only for a
// new head, and for the arm, which never decides on a kept diff.
func TestAWaitingTaskReadsItsDiffOnce(t *testing.T) {
	classes := twoPolicies()
	docs := classes["docs"]
	docs.HoldoutChecks = []string{"Never reported"}
	classes["docs"] = docs
	g := reviewedRig(t, classes, false)
	reads := 0
	g.r.Merger = diffReads{Merger: g.f, n: &reads}
	if tk := g.reconcile(t, "3buqdlot", 4); tk.Status.Reason != "holdout_pending" || reads != 1 {
		t.Fatalf("%s %s after %d reads, want holdout_pending after 1", tk.Status.Phase, tk.Status.Reason, reads)
	}
	checks := green("SUCCESS")
	checks.Runs = append(checks.Runs, forge.Check{Name: "Never reported", State: "SUCCESS", App: forge.ActionsApp, Conclusion: "SUCCESS"})
	g.f.SetChecks(12, checks)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || reads != 2 {
		t.Fatalf("%s %s after %d reads, want an arm on a second read", tk.Status.Phase, tk.Status.Reason, reads)
	}
}

// The cache is bounded in entries and in bytes: the oldest head goes first, and the newest stays
// whatever its size, so the task that just read it does not read it on every pass.
func TestTheDiffCacheIsBounded(t *testing.T) {
	var c diffCache
	big := forge.Diff{Head: map[string]string{"a.md": strings.Repeat("x", diffCacheBytes+1)}}
	c.put("small", forge.Diff{Head: map[string]string{"a.md": "x"}})
	c.put("big", big)
	if _, ok := c.get("small"); ok {
		t.Fatal("the oldest entry stays past the byte bound")
	}
	if _, ok := c.get("big"); !ok {
		t.Fatal("the newest entry is kept whatever its size")
	}
	for i := range diffCacheEntries + 1 {
		c.put(strings.Repeat("h", i+1), forge.Diff{})
	}
	if _, ok := c.get("h"); ok || len(c.items) != diffCacheEntries || c.bytes != 0 {
		t.Fatalf("%d entries, %d bytes", len(c.items), c.bytes)
	}
}
```

Two existing tests change: the oversized diff no longer names a policy, and the gate path is in the diff the gate now reads. A comment in `gate_test.go` follows.

```diff
--- a/internal/factory/reconciler/gate_test.go
+++ b/internal/factory/reconciler/gate_test.go
@@ -97,3 +97,3 @@ func TestEachDeclaredConditionRefusesAlone(t *testing.T) {
 // The conditions on the diff hold until it is read: the first pass of awaitingCI decides
-// without it, and only a decision that would arm or shadow reads it.
+// without it, and the caller reads it once a policy is judged.
 func TestDiffConditionsWaitForTheDiff(t *testing.T) {
--- a/internal/factory/reconciler/gatepath_test.go
+++ b/internal/factory/reconciler/gatepath_test.go
@@ -118,3 +118,3 @@ func TestAGatePathIsSaidBeforeAnyApprovalIsAskedFor(t *testing.T) {
 	rc.Classes = map[string]config.Class{"docs-links": {}, "workflows": {Shadow: true, ProtectedFiles: []string{`^\.github/`}}}
-	g.f.SetPullFiles(12, forge.FilePatch{Path: ".github/workflows/ci.yaml", Status: "modified"})
+	g.changes(".github/workflows/ci.yaml", "on: push\n", "on: [push]\n")
 	g.f.SetChecks(12, green("SUCCESS"))
--- a/internal/factory/reconciler/ledger_test.go
+++ b/internal/factory/reconciler/ledger_test.go
@@ -254,3 +254,3 @@ func TestTheDecisionCommentCarriesItsRecord(t *testing.T) {
 			return g
-		}, "\n\n<!-- agent-factory-decision head=abc class=dead-links decision=human:patch_too_large files=-/3 lines=-/20 ", ""},
+		}, "\n\n<!-- agent-factory-decision head=abc class=- decision=human:patch_too_large files=-/0 lines=-/0 ", ""},
 		{"armed", func(t *testing.T) *rig {
```

- [ ] **Step 3: Run them to see them fail**

Declare the field first, so the file compiles: in `ArmDecision`, `Judged bool`.

Run: `go test ./internal/factory/reconciler -run 'TestAPolicy|TestAnUnrelatedMerge|TestAShadowRecord|TestAnAdoptedWait|TestAWaitingTask|TestTheDiffCache|TestAGatePathIsSaid|TestTheDecisionComment' -count=1`
Expected: `TestTheDiffCacheIsBounded` passes, and the rest fail:

```text
--- FAIL: TestAPolicyThatRefusesTheDiffHoldsNothing/paused/central/prose_merges_under_docs
    diffread_test.go:80: AwaitingHuman class_paused under "docs-links", armed []
--- FAIL: TestAPolicyThatRefusesTheDiffHoldsNothing/at_its_day/repository/a_code_change_is_no_policy's
    diffread_test.go:89: AwaitingHuman auto_merge_cap under "docs-links"
--- FAIL: TestAnUnrelatedMergeLeavesTheBreakerOpen/a_code_change
    diffread_test.go:124: docs-links' breaker is open: false (<nil>)
--- FAIL: TestAShadowRecordAlwaysCountsItsDiff/a_code_change
    diffread_test.go:151: want "decision=human:no_policy_matched files=1/0 lines=2/0 " and no files=- in: …
--- FAIL: TestAPolicysDecisionOnAnUnreadDiffIsProvisional/paused
    diffread_test.go:183: human:class_paused judged false, want class_paused judged true
--- FAIL: TestAnAdoptedWaitIsJudgedOnItsDiff
    diffread_test.go:201: AwaitingCI release_age_pending, want AwaitingHuman patch_too_large
--- FAIL: TestAWaitingTaskReadsItsDiffOnce
    diffread_test.go:227: AwaitingCI holdout_pending after 4 reads, want holdout_pending after 1
--- FAIL: TestAGatePathIsSaidBeforeAnyApprovalIsAskedFor
    gatepath_test.go:123: AwaitingHuman no_policy_matched, want AwaitingHuman gate_path
--- FAIL: TestTheDecisionCommentCarriesItsRecord/diff_too_large
```

- [ ] **Step 4: Read the diff once a policy is judged**

```diff
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -190,13 +190,27 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	evaluated := d // the evaluator's own decision, before the rows read after it, for dual evaluation
-	// Every arm reads the diff, whatever the class declares: no head that touches .agents/skills/
-	// merges on any path (D22), a maintainer's approval with policy-bot on and a class with no
-	// condition on its diff (the unbounded revert class MR6 exempts) included. On an approval the
-	// diff decides the paths no approval covers only (skill, upkeep, and without policy-bot a gate
-	// path: S9, D11); the approval itself is never re-judged on it (AM1).
-	if d.Verdict == "arm" || d.Verdict == "shadow" && (byDiff || policy.readsDiff(r.repo(cfg, t), t.Spec.PredictedClass) ||
-		cfg.SteeringOn() || upkeepPathProtected(r.repo(cfg, t))) {
-		// The diff is read late (steering on: always, to refuse a changed note): only a decision that
-		// would arm, or shadow a class with a condition on its diff, pays its 2N+1 API calls. The
-		// first pass held those conditions vacuously; this second pass decides on the real diff.
+	decideOn := func(diff forge.Diff) {
+		in.Files.Base, in.Files.Head, in.Stats, in.DiffRead = diff.Base, diff.Head, diff.Files, true
+		if r.grantsOn(cfg) && needsGrantsUnder(in, cfg, policy) {
+			// Stages 4 and 5, and B13 under central authority: the grants of the deciding
+			// class(es) are read here, immediately before the decision, under their resolved hashes.
+			r.readGrantsUnder(ctx, cfg, t, &in, policy)
+		}
+		d = decideUnder(in, policy)
+		evaluated = d
+	}
+	// The diff is read late, once the rows no policy changes hold: it costs 2N+1 API calls. The first
+	// pass held the policies' conditions on it vacuously, so every decision one of them made, a pause,
+	// a cap or a wait included, is made again on the diff itself (MS3). Every arm reads it too, whatever
+	// the class declares: no head that touches .agents/skills/ merges on any path (D22), a maintainer's
+	// approval with policy-bot on included. On an approval the diff decides the paths no approval covers
+	// only (skill, upkeep, and without policy-bot a gate path: S9, D11); the approval itself is never
+	// re-judged on it (AM1).
+	readsDiff, headKey := d.Judged || d.Verdict == "arm", t.Spec.Repository+"@"+pr.HeadSHA
+	if diff, kept := r.diffs.get(headKey); readsDiff && kept {
+		decideOn(diff)
+		readsDiff = d.Verdict == "arm" // an arm decides on a diff read in its own pass, never on a kept one
+	}
+	if readsDiff {
 		diff, ferr := r.merger(ctx).Diff(ctx, "main", pr.HeadSHA)
+		whole := ferr == nil
 		if (errors.Is(ferr, forge.ErrDiffTooLarge) || errors.Is(ferr, forge.ErrNotAFile)) && d.Verdict == "arm" && d.Reason == "maintainer_approved" {
@@ -212,5 +226,5 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 			// A compare at GitHub's 300-file cap may hide files: hand it off, as the gate does.
-			d = ArmDecision{Verdict: "human", Reason: "patch_too_large", Matched: d.Matched, Rows: d.Rows}
+			d = undecided(in, d, "patch_too_large", byDiff)
 		case errors.Is(ferr, forge.ErrNotAFile):
-			d = ArmDecision{Verdict: "human", Reason: "diff_unreadable", Matched: d.Matched, Rows: d.Rows}
+			d = undecided(in, d, "diff_unreadable", byDiff)
 		case ferr != nil:
@@ -218,10 +232,6 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		default:
-			in.Files.Base, in.Files.Head, in.Stats, in.DiffRead = diff.Base, diff.Head, diff.Files, true
-			if r.grantsOn(cfg) && needsGrantsUnder(in, cfg, policy) {
-				// Stages 4 and 5, and B13 under central authority: the grants of the deciding
-				// class(es) are read here, immediately before the decision, under their resolved hashes.
-				r.readGrantsUnder(ctx, cfg, t, &in, policy)
+			decideOn(diff)
+			if whole && d.Verdict == "wait" {
+				r.diffs.put(headKey, diff) // the next pass asks again in seconds
 			}
-			d = decideUnder(in, policy)
-			evaluated = d
 		}
@@ -231,6 +241,9 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	// check still holds.
-	if d.Verdict == "human" && !in.DiffRead && r.approvalReturns(cfg, t, d.Reason) {
-		if files, ferr := r.listedFiles(ctx, pr.Number); ferr == nil {
-			probe := in
-			probe.Stats, probe.DiffRead = files, true
+	if d.Verdict == "human" && r.approvalReturns(cfg, t, d.Reason) {
+		probe, ferr := in, error(nil)
+		if !in.DiffRead {
+			probe.Stats, ferr = r.listedFiles(ctx, pr.Number)
+			probe.DiffRead = true
+		}
+		if ferr == nil {
 			d = byHandUpFront(d, probe, r.repo(cfg, t), gateOf(r.repo(cfg, t), t.Spec.PredictedClass).ProtectedFiles)
```

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -132,2 +132,5 @@ type ArmDecision struct {
 	Paused, Capped bool
+	// Judged is whether a policy's own rows were read. On an unread diff such a decision is
+	// provisional, whatever its verdict: the caller reads the diff and decides again (MS3).
+	Judged bool
 	// Rows are what the decision read, row by row (AM8): its record, on every decision.
@@ -280,2 +283,3 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	d, _ := judge(in, cfg, rc, class, cl, approval, rows)
+	d.Judged = true
 	return withIntegrationHold(in.Integration, d)
@@ -457,2 +461,13 @@ func byHandUpFront(d ArmDecision, in ArmInputs, rc *config.Repository, extra []s

+// undecided is the hand-off of a diff that could not be read whole. A task decided on its one class
+// keeps it; where the diff picks the policy, none is named, since none was judged on it (MS3).
+func undecided(in ArmInputs, d ArmDecision, reason string, byDiff bool) ArmDecision {
+	if byDiff && d.Matched != "review" {
+		rows := recordOf(in, config.Class{})
+		rows.Evidence, rows.Policy = d.Rows.Evidence, d.Rows.Policy
+		return ArmDecision{Verdict: "human", Reason: reason, Rows: rows}
+	}
+	return ArmDecision{Verdict: "human", Reason: reason, Matched: d.Matched, Rows: d.Rows}
+}
+
 // recordOf is the record's start (AM8), known before any row is read: the class's caps, the
--- a/internal/factory/reconciler/authority.go
+++ b/internal/factory/reconciler/authority.go
@@ -111,11 +111 @@ func noAuthority(in ArmInputs, p gatePolicy) ArmDecision {
 }
-
-// readsDiff is whether deciding the task's class reads the diff: the central class's, or every
-// variant and the approval subset of the repository's.
-func (p gatePolicy) readsDiff(rc *config.Repository, class string) bool {
-	if !p.on {
-		return rc.Classes[class].ReadsDiff(class) || len(rc.Classes[class].RequiresApproval) > 0
-	}
-	r, ok := p.snap.Classes[class]
-	return ok && readsDiff(r, class)
-}
--- a/internal/factory/reconciler/dual.go
+++ b/internal/factory/reconciler/dual.go
@@ -40,3 +40,3 @@ func dualOf(central ArmDecision, in ArmInputs, snap mergepolicy.Snapshot, ok boo
 		return repo, dualExplained
-	case !in.DiffRead && (repo.Verdict == "arm" || repo.Verdict == "shadow") && readsDiff(r, class):
+	case !in.DiffRead && repo.Judged && readsDiff(r, class):
 		return repo, dualUnread
--- a/internal/factory/reconciler/gate.go
+++ b/internal/factory/reconciler/gate.go
@@ -24,3 +24,3 @@ import (
 // reason it refuses with. A condition on the diff holds until the diff is read (in.DiffRead):
-// awaitingCI reads it only for a decision that would arm or shadow, then decides again.
+// awaitingCI reads it once a policy is judged at all, then decides again.
 type Condition struct {
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -330,2 +330,3 @@ type Reconciler struct {
 	prEvidence    prEvidenceCache
+	diffs         diffCache // the diffs of the heads whose tasks wait on a check
 	recallTimeout time.Duration
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -138,3 +138,4 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	var considered []string
-	for _, name := range candidates(classes, in.Task) {
+	names := candidates(classes, in.Task)
+	for _, name := range names {
 		cl := withShape(classes[name], name)
@@ -143,2 +144,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 		d, holds := judge(in, cfg, rc, name, cl, approvals[name], r)
+		d.Judged = true
 		h := held{Name: name, Class: cl, Rows: d.Rows, Reason: d.Reason, D: d}
@@ -189,3 +191,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	default:
-		d = ArmDecision{Verdict: "human", Reason: reasonNoPolicy, Rows: rows}
+		d = ArmDecision{Verdict: "human", Reason: reasonNoPolicy, Judged: len(names) > 0, Rows: rows}
 	}
```

What to keep in mind while reading it:

- `ci_pending`, a missing report or a red check never reaches a policy, so it still costs no diff read. An integration hold replaces the arm and drops `Judged`: it waits without a read, as today.
- Only a waiting task's diff is kept. The file list that stands in for an oversized approved diff is not (`whole`).

- [ ] **Step 5: Run the package**

Run: `go test ./internal/factory/reconciler -count=1`
Expected: `ok`.

- [ ] **Step 6: Say it on the pages**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -215 +215,2 @@ A condition on the diff (row 8's file conditions and shape) is decided on GitHub
-read only when every other row would merge or post a shadow decision. Two rules are stricter than
+read once the rows before the policies' own hold, so no policy decides on a diff the gate has not
+read. While a task waits on a check, its head's diff is kept in memory, not read on every pass. Two rules are stricter than
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -157,0 +158,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **Every policy is judged on the diff.** A live policy that is paused or at its cap no longer holds a pull
+  request whose files it does not admit: another policy merges it, or the record says
+  `no_policy_matched`, and merging that pull request no longer counts for the paused policy's breaker.
+  Shadow records written before this release without their diff (`files=-`) were never read against it.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -255 +255 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| No fall-through | When the strictest live policy that holds is paused or at its `maxPerDay`, a human merges: a looser policy never takes over |
+| No fall-through | When the strictest live policy that holds is paused or at its `maxPerDay`, a human merges: a looser policy never takes over. A policy whose conditions refuse the diff does not hold, paused or not |
@@ -262 +262 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| The diff | Conditions on the diff hold until it is read: the first pass decides without it, and only a decision that would arm or shadow reads it and decides again |
+| The diff | No policy decides on a diff the gate has not read. Once the rows before the policies hold, the diff is read, then every candidate is judged on it, a paused, capped or waiting one included. A diff that cannot be read whole (`patch_too_large`, `diff_unreadable`) names no policy |
```

- [ ] **Step 7: Commit**

```bash
git add internal/factory/reconciler website/content/docs
git commit -m "fix(gate): judge every policy on the diff itself"
```

### Task 5: Every shadow policy records its own version (MS5)

**Files:**
- Modify: `internal/factory/reconciler/grants.go` (`policyHash`, `recordVersion`), `merge.go` (`withRecord`, the decision counter), `arm.go` (`ShadowHold`), `select.go`
- Test: create `internal/factory/reconciler/shadowrecord_test.go`
- Docs: `reference/merge-policies.md`, `operate/upgrading.md`

**Interfaces:**
- Consumes: Task 4 (never merge this one without it).
- Produces, for the evidence plan:
  - `type ShadowHold struct { Name string; Reason string; Rows decision.Rows }`, `Reason` being `shadow_would_arm` or `shadow_would_require_approval`.
  - `func (r *Reconciler) recordVersion(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string, rows *decision.Rows)`: fills `Resolved`, `Generation` and `RepoGeneration`.
  - `func (r *Reconciler) policyHash(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string) (string, bool)`, which was `grantHash` for the deciding class only.
  - In the comment: one `agent-factory-decision` line per shadow policy that held, each with its own `class=`, `decision=`, `resolved=`, and `policygen=` and `repogen=` for a bound one.

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// twoShadows are docs-links and docs in shadow: a relative retarget satisfies both.
func twoShadows() map[string]config.Class {
	out := twoPolicies()
	for name, cl := range out {
		cl.Live, cl.Shadow = false, true
		out[name] = cl
	}
	return out
}

// shadowMergedUnchanged is what the gate's own comments are worth to policy name's promotion, once a
// maintainer merged the pull request at the head they judged.
func shadowMergedUnchanged(g *rig, name string, cl config.Class) int {
	l := evidence.Logins{Factory: "factory[bot]", Merger: "merger[bot]", Maintainers: []string{"Smana"}}
	pr := evidence.PR{Number: 12, HeadRefOid: "abc", MergedBy: &evidence.Actor{Login: "Smana"}}
	for _, c := range g.f.Comments(12) {
		pr.Comments = append(pr.Comments, evidence.Comment{Author: evidence.Actor{Login: l.Factory}, Body: c})
	}
	return evidence.ShadowUnder([]evidence.PR{pr}, nil, name, "o/r", cl, nil, l).MergedUnchanged
}

// Every shadow policy that holds records its own would-merge under its own version, so a maintainer's
// unchanged merge counts for each, under either authority.
func TestEveryShadowPolicyRecordsItsOwnVersion(t *testing.T) {
	for name, authority := range map[string]bool{"central": false, "repository": true} {
		t.Run(name, func(t *testing.T) {
			classes := twoShadows()
			g := reviewedRig(t, classes, authority)
			g.changes(testFile, "[x](old.md)", "[x](new.md)")
			gens := map[string]int64{"docs-links": 4, "docs": 5}
			g.r.Cfg.Current().Generations = config.Generations{Repos: map[string]config.RepoGenerations{
				strings.ToLower(awaiting().Spec.Repository): {Repository: 7, Classes: map[string]config.ClassGeneration{
					"docs-links": {Policy: gens["docs-links"]}, "docs": {Policy: gens["docs"]}}}}}
			if authority {
				resolved := map[string]mergepolicy.Resolved{}
				for n, cl := range classes {
					gens[n] += 10 // the file's own bindings, not the central config's
					resolved[n] = mergepolicy.Resolved{Class: cl, PolicyGeneration: gens[n]}
				}
				g.r.Authority = func(string) (mergepolicy.Snapshot, error) { return snapshotOf(resolved), nil }
			}
			g.r.Decisions = &decision.Recorder{}
			tk := g.reconcile(t, "3buqdlot", 1)
			got := strings.Join(g.f.Comments(12), "\n")
			for n, cl := range classes {
				want := fmt.Sprintf(` class=%s decision=shadow:shadow_would_arm .* policygen=%d repogen=7 resolved=%s `, n, gens[n], config.ShortHash(config.ResolvedHash(cl)))
				if !regexp.MustCompile(want).MatchString(got) {
					t.Errorf("no record matches %q in:\n%s", want, got)
				}
				if c := shadowMergedUnchanged(g, n, cl); c != 1 {
					t.Errorf("%s: merged unchanged counts %d, want 1", n, c)
				}
				if d := g.r.Decisions.Latest(tk.Spec.Repository)[n]; d.Generation != gens[n] {
					t.Errorf("%s: the last decision has generation %d, want %d", n, d.Generation, gens[n])
				}
			}
		})
	}
}

// A shadow policy beside the one that decided, whose diff changes a path it asks a maintainer about,
// records that, and it is no agreed decision.
func TestAShadowBesideTheDecisionKeepsItsOwnReason(t *testing.T) {
	classes := twoShadows()
	docs := classes["docs"]
	docs.RequiresApproval = []config.ApprovalLeaf{{ChangedFiles: []string{`^website/`}}}
	classes["docs"] = docs
	g := reviewedRig(t, classes, false)
	g.changes(testFile, "[x](old.md)", "[x](new.md)")
	g.reconcile(t, "3buqdlot", 1)
	got := strings.Join(g.f.Comments(12), "\n")
	for _, want := range []string{" class=docs-links decision=shadow:shadow_would_arm ", " class=docs decision=shadow:shadow_would_require_approval "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if c := shadowMergedUnchanged(g, "docs", docs); c != 0 {
		t.Errorf("docs counts %d agreed decisions, want 0", c)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler -run 'TestEveryShadowPolicyRecords|TestAShadowBeside' -count=1`
Expected (the comments are cut):

```text
--- FAIL: TestEveryShadowPolicyRecordsItsOwnVersion/central
    no record matches " class=docs decision=shadow:shadow_would_arm .* policygen=5 repogen=7 resolved=b47887f1f563 " in: …
    docs: merged unchanged counts 0, want 1
--- FAIL: TestEveryShadowPolicyRecordsItsOwnVersion/repository
    no record matches " class=docs decision=shadow:shadow_would_arm .* policygen=15 repogen=7 resolved=b47887f1f563 " in: …
    docs: merged unchanged counts 0, want 1
    docs: the last decision has generation 5, want 15
--- FAIL: TestAShadowBesideTheDecisionKeepsItsOwnReason
    no " class=docs decision=shadow:shadow_would_require_approval " in: …
```

- [ ] **Step 3: Stamp each record with its own policy**

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -142,6 +142,8 @@ type ArmDecision struct {

-// ShadowHold is one shadow policy that held on the pull request, and what it read.
+// ShadowHold is one shadow policy that held on the pull request: its own reason, shadow_would_arm or
+// shadow_would_require_approval, and what it read.
 type ShadowHold struct {
-	Name string
-	Rows decision.Rows
+	Name   string
+	Reason string
+	Rows   decision.Rows
 }
--- a/internal/factory/reconciler/grants.go
+++ b/internal/factory/reconciler/grants.go
@@ -14,2 +14,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/decision"
 	"github.com/Smana/maku/internal/factory/grant"
@@ -95,7 +96,6 @@ func snapshotHash(res mergepolicy.Resolved) string {

-// grantHash is the hash the grants of t's decision bind to (B13, Q9): the resolved hash of the
-// class that decides, the repository policy's under its authority, else the central class's.
+// policyHash is the resolved hash of class as the gate judges it, which a record names and a grant
+// binds to (B13, Q9): the repository policy's under its authority, else the central class's.
 // False when no class decides: a policy that gives no authority, or a class not declared.
-func (r *Reconciler) grantHash(cfg *config.Config, t *v1alpha1.Task, p gatePolicy) (string, bool) {
-	class := classOf(t)
+func (r *Reconciler) policyHash(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string) (string, bool) {
 	if p.on {
@@ -145,3 +145,3 @@ func (r *Reconciler) readGrantsUnder(ctx context.Context, cfg *config.Config, t
 	if selectsOne(rc.Classes, t) {
-		if hash, ok := r.grantHash(cfg, t, p); ok {
+		if hash, ok := r.policyHash(cfg, t, p, classOf(t)); ok {
 			in.Grants = r.grantRead(ctx, cfg, t, t.Spec.PredictedClass, hash)
@@ -255,6 +255,31 @@ func (r *Reconciler) disableGrant(ctx context.Context, cfg *config.Config, t *v1
 // decidingHash is the hash a grant of t's decision is bound to, read again before the merge: the
-// class that decided it (grantHash), a cut-over repository's authority snapshot's while it gives
+// class that decided it (policyHash), a cut-over repository's authority snapshot's while it gives
 // authority, else the central class's.
 func (r *Reconciler) decidingHash(cfg *config.Config, t *v1alpha1.Task) (string, bool) {
-	return r.grantHash(cfg, t, r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository))
+	return r.policyHash(cfg, t, r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository), classOf(t))
+}
+
+// recordVersion writes into rows which version of class they were judged under (MS5): its resolved
+// hash, and the generations of its MergePolicy and of the Repository that binds it (B12, D5). Under
+// repository authority the class is the file's, so is its generation: that of the policy its binding
+// resolved against (a last resolved one's included), none for a class the file defines itself.
+func (r *Reconciler) recordVersion(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string, rows *decision.Rows) {
+	if class == "" {
+		return
+	}
+	gen, repo, bound := cfg.ClassGenerations(t.Spec.Repository, class)
+	if p.on {
+		res, ok := p.snap.Classes[class]
+		gen, bound = res.PolicyGeneration, ok && p.err == nil && res.PolicyGeneration > 0
+		if !bound {
+			gen = 0
+		}
+	}
+	rows.Generation = gen
+	if bound { // PR13: repogen= marks a decision of a bound class
+		rows.RepoGeneration = repo
+	}
+	if h, ok := r.policyHash(cfg, t, p, class); ok {
+		rows.Resolved = config.ShortHash(h)
+	}
 }
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -306,4 +306,4 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		for _, sh := range d.Shadows { // MR1: each shadow policy that held is a decision of its own
-			name := sh.Name
-			record(ctx, func(ctx context.Context) { r.Metrics.MergeDecision(ctx, name, "shadow", "shadow_would_arm") })
+			name, reason := sh.Name, sh.Reason
+			record(ctx, func(ctx context.Context) { r.Metrics.MergeDecision(ctx, name, "shadow", reason) })
 		}
@@ -534,27 +534,8 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 	class := recordClass(r.repo(cfg, t), t, d)
-	gen, repo, bound := cfg.ClassGenerations(t.Spec.Repository, class)
 	classes := r.repo(cfg, t).Classes
-	if p := r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository); p.on {
-		classes = make(map[string]config.Class, len(p.snap.Classes))
-		for name, resolved := range p.snap.Classes {
-			classes[name] = resolved.Class
-		}
-		// Repository authority: the class that decided is the file's, so are its generations: the
-		// policy its binding resolved against (a last resolved one's included), none for a class
-		// the file defines itself. Never the central config's for the class.
-		res, ok := p.snap.Classes[class]
-		gen, bound = res.PolicyGeneration, ok && p.err == nil && res.PolicyGeneration > 0
-		if !bound {
-			gen = 0
-		}
-	}
-	d.Rows.Generation = gen
-	if bound { // PR13: repogen= marks a decision of a bound class
-		d.Rows.RepoGeneration = repo
-	}
-	// B13: the hash grants of this class bind to, the deciding class's, so a rule made from the
-	// record holds: the central class's, or a cut-over repository's snapshot class's.
-	if h, ok := r.decidingHash(cfg, t); ok && class != "" {
-		d.Rows.Resolved = config.ShortHash(h)
+	p := r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository)
+	if p.on {
+		classes = snapClasses(p.snap.Classes)
 	}
+	r.recordVersion(cfg, t, p, class, &d.Rows)
 	details := narrate.DecisionDetails(d.Rows, classes)
@@ -581,11 +562,14 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 	if r.Decisions != nil && class != "" {
-		r.Decisions.Record(t.Spec.Repository, class, d.Verdict, reason, r.Now(), gen)
+		r.Decisions.Record(t.Spec.Repository, class, d.Verdict, reason, r.Now(), d.Rows.Generation)
 	}
-	// MR1: each other shadow policy that held records its own would-merge, a line of its own.
+	// MR1, MS5: each other shadow policy that held records its own decision under its own version, a
+	// line of its own, so a maintainer's unchanged merge counts for it as for the one that decided.
 	for _, sh := range d.Shadows {
-		sh.Rows.Signal = signalOf(classes, sh.Name, t)
-		ev.Body += "\n\n" + decision.Marker(head, sh.Name, "shadow", "shadow_would_arm", sh.Rows)
+		r.recordVersion(cfg, t, p, sh.Name, &sh.Rows)
+		if sh.Reason == "shadow_would_arm" {
+			sh.Rows.Signal = signalOf(classes, sh.Name, t)
+		}
+		ev.Body += "\n\n" + decision.Marker(head, sh.Name, "shadow", sh.Reason, sh.Rows)
 		if r.Decisions != nil {
-			g, _, _ := cfg.ClassGenerations(t.Spec.Repository, sh.Name)
-			r.Decisions.Record(t.Spec.Repository, sh.Name, "shadow", "shadow_would_arm", r.Now(), g)
+			r.Decisions.Record(t.Spec.Repository, sh.Name, "shadow", sh.Reason, r.Now(), sh.Rows.Generation)
 		}
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -195,3 +195,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	for _, h := range shadow {
-		d.Shadows = append(d.Shadows, ShadowHold{Name: h.Name, Rows: h.Rows})
+		d.Shadows = append(d.Shadows, ShadowHold{Name: h.Name, Reason: h.Reason, Rows: h.Rows})
 	}
```

- [ ] **Step 4: Run the package**

Run: `go test ./internal/factory/reconciler -count=1`
Expected: `ok`. The golden records of a single policy do not change.

- [ ] **Step 5: Say it on the pages**

```diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -161,0 +162,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **Two shadow policies on one pull request both earn evidence.** Each records its own version
+  (`resolved=`), so a pull request merged unchanged counts for both. Before, it counted only for the
+  strictest one. Records already posted do not change.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -256 +256 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| Shadow | Each shadow policy that holds records its own `shadow_would_arm` line, whether or not a live policy merged |
+| Shadow | Each shadow policy that holds records its own line (`shadow_would_arm` or `shadow_would_require_approval`) with its own `resolved=`, whether or not a live policy merged, so each earns its own promotion evidence |
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/reconciler website/content/docs
git commit -m "fix(gate): record every shadow policy under its own version"
```

---

# Pull request 3: waiting

Branch `fix/shadow-check-wait`, title `fix(gate): bound the wait of a shadow policy's check`. Needs pull request 2.

### Task 6: `ci_wait_expired` names the checks of the policy that waited (MS7)

**Files:**
- Modify: `internal/factory/reconciler/authority.go`, `merge.go` (`awaitingCI`, the `wait` case)
- Test: `internal/factory/reconciler/cibound_test.go`
- Docs: `reference/narration.md`, `operate/upgrading.md`

**Interfaces:**
- Produces: `func (p gatePolicy) class(rc *config.Repository, name string) config.Class`, a policy as the gate judges it, under either authority. In the `wait` case, `judged` is the policy that waits.

- [ ] **Step 1: Write the failing test**

```diff
--- a/internal/factory/reconciler/cibound_test.go
+++ b/internal/factory/reconciler/cibound_test.go
@@ -53,2 +53,22 @@ func TestAPendingRequiredCheckIsBounded(t *testing.T) {

+// The hand-off names the checks of the policy that waited, whatever the task's label predicted and
+// wherever the policy is written.
+func TestAnExpiredWaitNamesThePolicysCheck(t *testing.T) {
+	for name, authority := range map[string]bool{"central": false, "repository": true} {
+		t.Run(name, func(t *testing.T) {
+			docs := config.Class{Live: true, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"Never reported"}}
+			g := reviewedRig(t, map[string]config.Class{"docs": docs}, authority)
+			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
+			g.setPhaseSince(t, "3buqdlot", now.Add(-24*time.Hour))
+			tk := g.reconcile(t, "3buqdlot", 1)
+			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" {
+				t.Fatalf("%s %s, want AwaitingHuman ci_wait_expired", tk.Status.Phase, tk.Status.Reason)
+			}
+			if got := g.f.Comments(12); !contains(got, "checks that had not reported as completed: Never reported. ") {
+				t.Fatalf("the hand-off names the policy's check: %q", got)
+			}
+		})
+	}
+}
+
 // The hand-off is once: a later pass finds the task in AwaitingHuman and posts nothing more, and
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/reconciler -run TestAnExpiredWaitNames -count=1`
Expected, for both authorities: ``the hand-off names the policy's check: ["Agent factory task `3buqdlot` waited 24h0m0s for checks that had not reported as completed: . Nothing was merged; …``

- [ ] **Step 3: Read the policy that waited**

```diff
--- a/internal/factory/reconciler/authority.go
+++ b/internal/factory/reconciler/authority.go
@@ -49,2 +49,11 @@ func (r *Reconciler) gatePolicy(cfg *config.Config, rc *config.Repository, repos

+// class is the policy name as the gate judges it: the repository's own under its authority, else the
+// central config's.
+func (p gatePolicy) class(rc *config.Repository, name string) config.Class {
+	if p.on {
+		return withShape(p.snap.Classes[name].Class, name)
+	}
+	return gateOf(rc, name)
+}
+
 // loadError is the policy load error the gate counts for p: unreadable or stale, which only the
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -328,8 +328,13 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		}
+		waiting := d.Matched // the policy whose check is pending; a required check names none
+		if waiting == "" && !byDiff {
+			waiting = t.Spec.PredictedClass
+		}
+		judged := policy.class(r.repo(cfg, t), waiting)
 		if b > 0 && d.Reason != reasonIntegrationPending && t.Status.PhaseSince != nil && r.Now().Sub(t.Status.PhaseSince.Time) >= b {
 			// #182: a check that never reports (a typo in a holdout, a workflow not set up) must not
-			// hold the task silently. Nothing merged: the hand-off says what is missing.
+			// hold the task silently. Nothing merged: the hand-off says what is missing (MS7).
 			t.Status.PullRequest.HeadSHA = pr.HeadSHA
 			waited := r.Now().Sub(t.Status.PhaseSince.Time) // before to: it restarts PhaseSince
-			ev := narrate.ChecksNeverReported(t, waited, unreported(in, gateOf(r.repo(cfg, t), t.Spec.PredictedClass)))
+			ev := narrate.ChecksNeverReported(t, waited, unreported(in, judged))
 			r.to(t, v1alpha1.PhaseAwaitingHuman, "ci_wait_expired")
```

- [ ] **Step 4: Run it**

Run: `go test ./internal/factory/reconciler -count=1`
Expected: `ok`.

- [ ] **Step 5: Say it on the pages, and commit**

```diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -164,0 +165,2 @@ status field only, but an older CRD drops what the factory writes there.
+- **`ci_wait_expired` names the right check.** The comment lists the missing checks of the policy that
+  waited. Before, it could list none.
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -189 +189 @@ An approval counts only once the head has stopped moving. GitHub must have recor
-| `ci_wait_expired` | The pull request waited `merge.awaitingCIFor` in `AwaitingCI` and a required check never reported. A release-age status posted as pending waits longer, up to 7 days or the bound if that is larger. The message names the checks. A maintainer decides |
+| `ci_wait_expired` | The pull request waited `merge.awaitingCIFor` in `AwaitingCI` and a required check, or a check of the policy that would decide, never reported. A release-age status posted as pending waits longer, up to 7 days or the bound if that is larger. The message names the checks. A maintainer decides |
```

```bash
git add internal/factory/reconciler website/content/docs
git commit -m "fix(gate): name the checks of the policy that waited"
```

### Task 7: A shadow policy's check holds a task 30 minutes at most (MS6)

**Files:**
- Modify: `internal/factory/forge/forge.go` (`Check`), `internal/factory/forge/github.go` (`PullRequestChecks`)
- Modify: `internal/factory/reconciler/gate.go`, `arm.go` (`ArmInputs`), `select.go`, `merge.go`
- Test: `internal/factory/forge/github_test.go`, `internal/factory/reconciler/cibound_test.go`
- Docs: `reference/merge-policies.md`, `reference/narration.md`, `concepts/factory.md`, `operate/upgrading.md`

**Interfaces:**
- Consumes: Task 4's `reviewedRig` and `twoPolicies` (tests), Task 6's `judged`.
- Produces: `forge.Check.CompletedAt time.Time` (zero when unknown), `ArmInputs.ShadowWaitOver bool` (false in a replay, so nothing recorded changes), `const shadowWaitMax = 30 * time.Minute`.

- [ ] **Step 1: Write the failing forge test, and see it fail**

```diff
--- a/internal/factory/forge/github_test.go
+++ b/internal/factory/forge/github_test.go
@@ -109,3 +109,3 @@ const appID = "123456"
 const rollupJSON = `{"data":{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
-   {"__typename":"CheckRun","name":"Pre-commit checks","status":"COMPLETED","conclusion":"SUCCESS","checkSuite":{"app":{"databaseId":15368}}},
+   {"__typename":"CheckRun","name":"Pre-commit checks","status":"COMPLETED","conclusion":"SUCCESS","completedAt":"2026-09-27T09:30:00Z","checkSuite":{"app":{"databaseId":15368}}},
    {"__typename":"CheckRun","name":"Kubernetes validation","status":"IN_PROGRESS","conclusion":null},
@@ -1495,3 +1495,5 @@ func TestChecksAndMutations(t *testing.T) {
 	// Conclusion is the raw word: a skipped job reads State SUCCESS but is not a pass (holdoutChecks).
-	want := []Check{{Name: "Pre-commit checks", State: "SUCCESS", App: ActionsApp, Conclusion: "SUCCESS"}, {Name: "Kubernetes validation", State: "PENDING"},
+	// A run still going, or whose time GitHub leaves out, has none.
+	done := time.Date(2026, 9, 27, 9, 30, 0, 0, time.UTC)
+	want := []Check{{Name: "Pre-commit checks", State: "SUCCESS", App: ActionsApp, Conclusion: "SUCCESS", CompletedAt: done}, {Name: "Kubernetes validation", State: "PENDING"},
 		{Name: "Security scanning", State: "FAILURE", Conclusion: "FAILURE", Summary: "2 high findings in go.sum"}, {Name: "External links", State: "SUCCESS", App: ActionsApp, Conclusion: "SKIPPED"}}
```

Run: `go test ./internal/factory/forge -run TestChecksAndMutations -count=1`
Expected: `unknown field CompletedAt in struct literal of type Check`

- [ ] **Step 2: Read when a check ended**

```diff
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -349,2 +349,5 @@ type Check struct {
 	URL string
+	// CompletedAt is when the run ended, on GitHub's clock: zero while it runs, when GitHub did not
+	// say, and always on the checks CommitChecks reads.
+	CompletedAt time.Time `json:",omitzero"`
 }
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -1464,8 +1464,9 @@ func (g *GitHub) PullRequestChecks(ctx context.Context, number int) (Checks, err
 										CheckRun struct {
-											DatabaseID int64
-											Name       string
-											Status     string
-											Conclusion string
-											Title      string
-											CheckSuite struct {
+											DatabaseID  int64
+											Name        string
+											Status      string
+											Conclusion  string
+											CompletedAt *githubv4.DateTime
+											Title       string
+											CheckSuite  struct {
 												App *struct{ DatabaseID int64 }
@@ -1514,2 +1515,5 @@ func (g *GitHub) PullRequestChecks(ctx context.Context, number int) (Checks, err
 			}
+			if at := n.CheckRun.CompletedAt; at != nil {
+				c.CompletedAt = at.Time
+			}
 			out.Runs = append(out.Runs, c)
```

Run it again. Expected: `ok`.

- [ ] **Step 3: Write the failing gate tests**

```diff
--- a/internal/factory/reconciler/cibound_test.go
+++ b/internal/factory/reconciler/cibound_test.go
@@ -73,2 +73,83 @@ func TestAnExpiredWaitNamesThePolicysCheck(t *testing.T) {

+// A shadow policy's check that never reports holds the task 30 minutes after the required checks are
+// green, whatever merge.awaitingCIFor says: the policy is then only considered, and the pull request
+// goes to whatever decides without it. A live policy's check keeps the whole bound, since the merge
+// depends on it.
+func TestAShadowPolicyWaitsHalfAnHour(t *testing.T) {
+	const pending = "holdout_pending"
+	for name, c := range map[string]struct {
+		green         time.Duration // since the required checks completed; 0, GitHub did not say when
+		since         time.Duration // since the task began to wait
+		live          bool
+		besideLive    bool // a looser live policy holds: no shadow check ever delays its merge
+		phase, reason string
+		considered    string
+	}{
+		"inside its half hour":          {green: 29 * time.Minute, since: 29 * time.Minute, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
+		"past it":                       {green: 30 * time.Minute, since: time.Minute, phase: v1alpha1.PhaseAwaitingHuman, reason: reasonNoPolicy, considered: "docs:" + pending},
+		"green long after the wait":     {green: time.Minute, since: 5 * time.Hour, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
+		"the completion time unknown":   {since: 30 * time.Minute, phase: v1alpha1.PhaseAwaitingHuman, reason: reasonNoPolicy, considered: "docs:" + pending},
+		"unknown, inside its half hour": {since: 29 * time.Minute, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
+		"a live policy":                 {green: 5 * time.Hour, since: 5 * time.Hour, live: true, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
+		"beside a live policy":          {green: time.Minute, since: time.Minute, besideLive: true, phase: v1alpha1.PhaseAutoMerging},
+	} {
+		t.Run(name, func(t *testing.T) {
+			docs := twoPolicies()["docs"]
+			docs.HoldoutChecks = []string{"Never reported"}
+			docs.Live, docs.Shadow = c.live, !c.live
+			classes := map[string]config.Class{"docs": docs}
+			if c.besideLive {
+				classes["prose"] = config.Class{Live: true, AllowedFiles: docs.AllowedFiles, MaxModifiedLines: 200}
+			}
+			g := reviewedRig(t, classes, false)
+			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
+			g.greenSince(c.green)
+			g.setPhaseSince(t, "3buqdlot", now.Add(-c.since))
+			tk := g.reconcile(t, "3buqdlot", 1)
+			if tk.Status.Phase != c.phase || tk.Status.Reason != c.reason {
+				t.Fatalf("%s %s, want %s %s", tk.Status.Phase, tk.Status.Reason, c.phase, c.reason)
+			}
+			if got := g.f.Comments(12); c.considered != "" && (!contains(got, " considered="+c.considered+" ") || contains(got, "shadow_would_arm")) {
+				t.Fatalf("want considered=%s and no would-merge in %q", c.considered, got)
+			}
+		})
+	}
+}
+
+// greenSince makes the pull request's required checks green, completed ago before now; 0 leaves the
+// time out, as GitHub may.
+func (g *rig) greenSince(ago time.Duration) {
+	checks := green("SUCCESS")
+	for i := range checks.Runs {
+		if ago > 0 {
+			checks.Runs[i].CompletedAt = now.Add(-ago)
+		}
+	}
+	g.f.SetChecks(12, checks)
+}
+
+// A task decided on its one shadow policy has no other to go to: past the half hour a maintainer
+// decides, and the hand-off names the check.
+func TestAnExpiredShadowWaitNamesItsCheck(t *testing.T) {
+	for name, authority := range map[string]bool{"central": false, "repository": true} {
+		t.Run(name, func(t *testing.T) {
+			docs := config.Class{Shadow: true, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"Never reported"}}
+			g := reviewedRig(t, map[string]config.Class{"docs": docs}, authority)
+			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
+			g.greenSince(30 * time.Minute)
+			g.patch(t, func(tk *v1alpha1.Task) { // findings: decided on its one class
+				tk.Spec.PredictedClass, tk.Spec.Findings = "docs", []v1alpha1.Finding{{File: testFile, URL: "gone.md"}}
+			})
+			g.setPhaseSince(t, "3buqdlot", now.Add(-30*time.Minute))
+			tk := g.reconcile(t, "3buqdlot", 1)
+			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" {
+				t.Fatalf("%s %s, want AwaitingHuman ci_wait_expired", tk.Status.Phase, tk.Status.Reason)
+			}
+			if got := g.f.Comments(12); !contains(got, "waited 30m0s for checks that had not reported as completed: Never reported. ") {
+				t.Fatalf("the hand-off names the policy's check: %q", got)
+			}
+		})
+	}
+}
+
 // The hand-off is once: a later pass finds the task in AwaitingHuman and posts nothing more, and
```

- [ ] **Step 4: Run them to see them fail**

Run: `go test ./internal/factory/reconciler -run 'TestAnExpiredShadow|TestAShadowPolicyWaits' -count=1`
Expected:

```text
--- FAIL: TestAShadowPolicyWaitsHalfAnHour/past_it
    cibound_test.go:110: AwaitingCI holdout_pending, want AwaitingHuman no_policy_matched
--- FAIL: TestAShadowPolicyWaitsHalfAnHour/the_completion_time_unknown
    cibound_test.go:110: AwaitingCI holdout_pending, want AwaitingHuman no_policy_matched
--- FAIL: TestAnExpiredShadowWaitNamesItsCheck/central
    cibound_test.go:146: AwaitingCI holdout_pending, want AwaitingHuman ci_wait_expired
--- FAIL: TestAnExpiredShadowWaitNamesItsCheck/repository
    cibound_test.go:146: AwaitingCI holdout_pending, want AwaitingHuman ci_wait_expired
```

- [ ] **Step 5: End the wait**

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -68,2 +68,5 @@ type ArmInputs struct {
 	Contract ContractRead
+	// ShadowWaitOver is whether a shadow policy's pending check has held the task long enough (MS6):
+	// the policy is then only considered, and the decision goes on without it.
+	ShadowWaitOver bool `json:",omitempty"`
 	// Integration is a coordination dependent's integration hold (v4 MR9), applied to every
--- a/internal/factory/reconciler/gate.go
+++ b/internal/factory/reconciler/gate.go
@@ -9,2 +9,3 @@ import (
 	"slices"
+	"time"

@@ -150,2 +151,38 @@ func holdoutChecks(cl config.Class, in ArmInputs) (string, bool) {

+// shadowWaitMax is how long a shadow policy's pending check may hold a task, from the moment the
+// required checks are green (MS6): the policy merges nothing, so its evidence is not worth a longer
+// delay of the hand-off. A live policy's check keeps merge.awaitingCIFor.
+const shadowWaitMax = 30 * time.Minute
+
+// greenAt is when the last of the required checks went green, on GitHub's clock: zero when none is
+// required, or when GitHub did not say for one.
+func greenAt(c forge.Checks, required []string) time.Time {
+	var last time.Time
+	for _, run := range c.Runs {
+		if run.App != forge.ActionsApp || !slices.Contains(required, run.Name) {
+			continue
+		}
+		if run.CompletedAt.IsZero() {
+			return time.Time{}
+		}
+		if run.CompletedAt.After(last) {
+			last = run.CompletedAt
+		}
+	}
+	return last
+}
+
+// shadowWaitOver is whether shadowWaitMax has passed since t's required checks went green, or since t
+// began to wait when that moment is unknown. No policy is judged before they are green.
+func (r *Reconciler) shadowWaitOver(cfg *config.Config, t *v1alpha1.Task, c forge.Checks) bool {
+	since := greenAt(c, requiredFor(r.repo(cfg, t), t))
+	if since.IsZero() {
+		if t.Status.PhaseSince == nil {
+			return false
+		}
+		since = t.Status.PhaseSince.Time
+	}
+	return r.Now().Sub(since) >= shadowWaitMax
+}
+
 // unreported are the checks not reported as completed, which a wait verdict still waits on (a
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -136,3 +136,3 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	in := ArmInputs{PR: pr, Checks: checks, Task: t, Cfg: cfg, ArmedToday: today, ClassArmedToday: classToday, Paused: paused,
-		NotOwned: r.Owned == nil || !r.Owned(t.Spec.Repository)}
+		NotOwned: r.Owned == nil || !r.Owned(t.Spec.Repository), ShadowWaitOver: r.shadowWaitOver(cfg, t, checks)}
 	byDiff := !selectsOne(r.repo(cfg, t).Classes, t)
@@ -333,3 +333,6 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		judged := policy.class(r.repo(cfg, t), waiting)
-		if b > 0 && d.Reason != reasonIntegrationPending && t.Status.PhaseSince != nil && r.Now().Sub(t.Status.PhaseSince.Time) >= b {
+		// MS6: a task decided on its one shadow policy has no other to go to. A release age is a
+		// stability window, not a check that never reported: it keeps its own bound.
+		shadowOver := in.ShadowWaitOver && d.Reason == "holdout_pending" && !judged.Live
+		if t.Status.PhaseSince != nil && (shadowOver || b > 0 && d.Reason != reasonIntegrationPending && r.Now().Sub(t.Status.PhaseSince.Time) >= b) {
 			// #182: a check that never reports (a typo in a holdout, a workflow not set up) must not
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -101,3 +101,4 @@ func (in ArmInputs) armedOf(name string) int {
 // decideAmong is the diff-chosen gate (MR1): the rows no policy changes once, then each candidate
-// of classes judged on the diff. A pending check waits where it could decide. Otherwise the strictest live
+// of classes judged on the diff. A pending check waits where it could decide, a shadow policy's for
+// shadowWaitMax only (MS6). Otherwise the strictest live
 // policy that holds decides, its breaker and its day included, and no looser one takes over; with
@@ -153,3 +154,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 			liveWait = append(liveWait, h)
-		case d.Verdict == "wait":
+		case d.Verdict == "wait" && !in.ShadowWaitOver:
 			shadowWait = append(shadowWait, h)
```

- [ ] **Step 6: Run the two packages**

Run: `go test ./internal/factory/forge ./internal/factory/reconciler -count=1`
Expected: `ok` twice.

- [ ] **Step 7: Say it on the pages, and commit**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -223,0 +224,2 @@ it checked nothing. A holdout check that is not reported yet, or still running,
+A `shadow` class holds it for 30 minutes at most, counted from the moment the required checks are
+green: its check then no longer delays the hand-off.
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -166,0 +167,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **A shadow policy waits 30 minutes at most** for one of its `holdoutChecks`, counted from the moment
+  the required checks are green. The pull request then goes on without it and gives it no evidence.
+  A holdout that takes longer than that never earns its policy a promotion while it is in shadow. A
+  live policy still waits for `merge.awaitingCIFor`.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -257 +257 @@ The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.g
-| Pending | A pending holdout waits only when its policy would decide: stricter than every policy of its tier that holds |
+| Pending | A pending holdout waits only when its policy would decide: stricter than every policy of its tier that holds. A live policy waits up to `merge.awaitingCIFor`; a shadow one up to 30 minutes after the required checks are green, then it is listed in `considered=` as `holdout_pending`, the pull request goes on without it and gives it no evidence |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -189 +189 @@ An approval counts only once the head has stopped moving. GitHub must have recor
-| `ci_wait_expired` | The pull request waited `merge.awaitingCIFor` in `AwaitingCI` and a required check, or a check of the policy that would decide, never reported. A release-age status posted as pending waits longer, up to 7 days or the bound if that is larger. The message names the checks. A maintainer decides |
+| `ci_wait_expired` | The pull request waited `merge.awaitingCIFor` in `AwaitingCI` and a required check, or a check of the policy that would decide, never reported. On a task decided on its one class, a shadow class waits 30 minutes for its own check. A release-age status posted as pending waits longer, up to 7 days or the bound if that is larger. The message names the checks. A maintainer decides |
```

```bash
git add internal/factory website/content/docs
git commit -m "fix(gate): bound the wait of a shadow policy's check to 30 minutes"
```

---

## Acceptance, and what proves it

| # | Spec's acceptance | Test |
|---|---|---|
| 1 | The bypasses are refused, existing cases keep their result | `TestLinksOnlyReadsAPageAsGitHubDoes`, `TestLinksOnly` (Task 1); `TestExternal`, `TestAnExternalRetargetNeedsAReviewer` (Task 2) |
| 2 | Paused or capped `docs-links`: prose merges under `docs`, a Go change matches no policy, and its merge leaves the breaker open | `TestAPolicyThatRefusesTheDiffHoldsNothing`, `TestAnUnrelatedMergeLeavesTheBreakerOpen` (Task 4) |
| 3 | No `shadow_would_arm` with `files=-` | `TestAShadowRecordAlwaysCountsItsDiff`, `TestAPolicysDecisionOnAnUnreadDiffIsProvisional` (Task 4) |
| 4 | `requiresApproval` holds: reviewed, `quick`, paused, capped | `TestALiveApprovalSubsetHoldsWhateverThePolicyLacks` (Task 3) |
| 5 | Two shadow policies, two records, both count | `TestEveryShadowPolicyRecordsItsOwnVersion` (Task 5) |
| 6 | A silent shadow check delays 30 minutes at most, and is named | `TestAShadowPolicyWaitsHalfAnHour`, `TestAnExpiredShadowWaitNamesItsCheck` (Task 7), `TestAnExpiredWaitNamesThePolicysCheck` (Task 6) |
| 7 | A waiting task reads a head's diff once | `TestAWaitingTaskReadsItsDiffOnce`, `TestTheDiffCacheIsBounded` (Task 4) |
