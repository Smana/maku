// SPDX-License-Identifier: Apache-2.0

package mdlinks

import (
	"slices"
	"testing"
)

const testFile = "website/content/docs/a.md"

// R52's LinksOnly: a docs-links or revert diff may move link targets and nothing else.
func TestLinksOnly(t *testing.T) {
	one := func(s string) map[string]string { return map[string]string{testFile: s} }
	for name, c := range map[string]struct {
		base, headText string
		ok             bool
	}{
		"a relative retarget":              {"see [the guide](docs/old.md).", "see [the guide](docs/new.md).", true},
		"a retarget within the host":       {"[a](https://example.com/old)", "[a](https://example.com/new)", true},
		"a retarget to the archive":        {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/2020/https://example.com/gone)", true},
		"an archive of another URL":        {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/2020/https://example.com/other)", false},
		"a GitHub owner jump":              {"[a](https://github.com/org/tool/old)", "[a](https://github.com/evil/tool/new)", false},
		"a GitLab owner jump":              {"[a](https://gitlab.com/org/tool/old)", "[a](https://gitlab.com/evil/tool/new)", false},
		"a raw GitHub owner jump":          {"[a](https://raw.githubusercontent.com/org/tool/old)", "[a](https://raw.githubusercontent.com/evil/tool/new)", false},
		"a Bitbucket owner jump":           {"[a](https://bitbucket.org/org/tool/old)", "[a](https://bitbucket.org/evil/tool/new)", false},
		"a retarget within a GitHub owner": {"[a](https://github.com/org/tool/old)", "[a](https://github.com/org/other/new)", true},
		"a definition retarget":            {"[a]: https://example.com/old\n[a] and text", "[a]: https://example.com/new\n[a] and text", true},
		"a title unchanged, target moved":  {`[a](docs/old.md "The Guide")`, `[a](docs/new.md "The Guide")`, true},
		"relative to absolute":             {"[a](docs/x.md)", "[a](https://example.com/x)", false},
		"a protocol-relative jump":         {"[a](docs/x.md)", "[a](//evil.com/x)", false},
		"a fenced retarget":                {"```\n[a](docs/old.md)\n```", "```\n[a](docs/new.md)\n```", false},
		"an injected script":               {"plain text.", "plain text <script>alert(1)</script>.", false},
		"a changed fenced command":         {"```\ncurl https://example.com/old\n```", "```\ncurl https://example.com/new\n```", false},
		"a reworded sentence":              {"The link is broken.", "The link has rotted.", false},
		"a new external host":              {"[a](https://example.com/x)", "[a](https://evil.example/x)", false},
		"a javascript target":              {"[a](https://example.com/x)", "[a](javascript:alert(1))", false},
		"a link added":                     {"text.", "text. [a](new.md)", false},
		// cloud-native-ref#2517: a code block above the links must not fence everything after it.
		"a retarget after a block":           {"```\nx\n```\n[a](docs/old.md)", "```\nx\n```\n[a](docs/new.md)", true},
		"a retarget between two blocks":      {"```\nx\n```\n[a](old.md)\n```\ny\n```", "```\nx\n```\n[a](new.md)\n```\ny\n```", true},
		"a retarget after two blocks":        {"```\nx\n```\n```\ny\n```\n[a](old.md)", "```\nx\n```\n```\ny\n```\n[a](new.md)", true},
		"a retarget after a list's block":    {"- step:\n  ```sh\n  ls\n  ```\n[a](old.md)", "- step:\n  ```sh\n  ls\n  ```\n[a](new.md)", true},
		"a retarget in a list's block":       {"- step:\n  ```\n  [a](old.md)\n  ```\n", "- step:\n  ```\n  [a](new.md)\n  ```\n", false},
		"a retarget after an unclosed fence": {"```\nx\n[a](old.md)", "```\nx\n[a](new.md)", false},
		// SEC-H10: browser URL-normalisation host jumps and userinfo smuggling.
		"backslash protocol-relative jump":        {"[a](docs/x.md)", `[a](/\evil.com/x)`, false},
		"double-backslash protocol-relative jump": {"[a](docs/x.md)", `[a](\\evil.com/x)`, false},
		"triple-slash protocol-relative jump":     {"[a](docs/x.md)", "[a](///evil.com/x)", false},
		"angle-bracketed backslash jump":          {"[a](docs/x.md)", `[a](</\evil.com/x>)`, false},
		"angle-bracketed leading-space jump":      {"[a](docs/x.md)", "[a](< //evil.com/x>)", false},
		"angle-bracketed tab-smuggled jump":       {"[a](docs/x.md)", "[a](</\t/evil.com/x>)", false},
		"https userinfo on same host":             {"[a](https://example.com/old)", "[a](https://user@example.com/new)", false},
		"https userinfo host confusion":           {"[a](https://example.com/old)", "[a](https://example.com@evil.com/new)", false},
		"https userinfo on archive":               {"[a](https://example.com/gone)", "[a](https://user@web.archive.org/web/2020/https://example.com/gone)", false},
		"https opaque backslash":                  {"[a](https://example.com/old)", `[a](https:\evil.com/new)`, false},
		// SEC-H10: non-triple-backtick code constructs must not be treated as link targets.
		"a tilde-fenced retarget":              {"~~~\n[a](old.md)\n~~~", "~~~\n[a](new.md)\n~~~", false},
		"a retarget after a tilde fence":       {"~~~\nx\n~~~\n[a](old.md)", "~~~\nx\n~~~\n[a](new.md)", true},
		"a four-backtick fenced retarget":      {"````md\n```\nx\n```\n[a](old.md)\n````", "````md\n```\nx\n```\n[a](new.md)\n````", false},
		"a retarget after a four-backtick box": {"````md\n```\nx\n```\n````\n[a](old.md)", "````md\n```\nx\n```\n````\n[a](new.md)", true},
		"a closer with info string stays open": {"```\nx\n```sh\n[a](old.md)\n```", "```\nx\n```sh\n[a](new.md)\n```", false},
		"a four-space indented code mutation":  {"text\n\n    arr[0](old)\n", "text\n\n    arr[0](new)\n", false},
		"a tab indented code mutation":         {"text\n\n\tarr[0](old)\n", "text\n\n\tarr[0](new)\n", false},
		"an inline code span mutation":         {"run `[a](old.md)` now", "run `[a](new.md)` now", false},
		"a double-backtick inline code change": {"run ``[a](old.md)`` now", "run ``[a](new.md)`` now", false},
		"a link with inline code in its label": {"see [`code`](docs/old.md).", "see [`code`](docs/new.md).", true},
	} {
		t.Run(name, func(t *testing.T) {
			ok, why := LinksOnly(one(c.base), one(c.headText))
			if ok != c.ok {
				t.Fatalf("ok = %v (%s), want %v", ok, why, c.ok)
			}
			if ok && why != "" {
				t.Fatalf("why = %q on a links-only diff", why)
			}
		})
	}
	t.Run("files", func(t *testing.T) {
		if ok, _ := LinksOnly(map[string]string{"a.mdx": "[x](old.md)"}, map[string]string{"a.mdx": "[x](new.md)"}); ok {
			t.Fatal("no parser here reads MDX as its renderer does")
		}
		if ok, _ := LinksOnly(map[string]string{"a.md": "keep", "b.md": "[x](old.md)"},
			map[string]string{"a.md": "keep", "b.md": "[x](new.md)"}); ok {
			t.Fatal("an unchanged listed file is not a link retarget")
		}
		if ok, _ := LinksOnly(map[string]string{"a.md": "x"}, map[string]string{"a.md": "x", "b.md": "[y](z.md)"}); ok {
			t.Fatal("an added file is not a link retarget")
		}
		if ok, _ := LinksOnly(nil, nil); ok {
			t.Fatal("an empty file list is not a link retarget")
		}
		for name, path := range map[string]string{
			"YAML": "config.yaml",
			"Go":   "main.go",
			"text": "README.txt",
		} {
			t.Run(name, func(t *testing.T) {
				if ok, _ := LinksOnly(map[string]string{path: "[x](old)"}, map[string]string{path: "[x](new)"}); ok {
					t.Fatalf("%s is not Markdown", path)
				}
			})
		}
		for name, test := range map[string]struct {
			path     string
			contents [2]string
		}{
			"YAML regex group": {"config.yaml", [2]string{`pattern: '^[a-z](-?[a-z0-9])*$'`, `pattern: '^[a-z](.*)*$'`}},
			"Go call argument": {"main.go", [2]string{`re := compile(patterns[0](old))`, `re := compile(patterns[0](new))`}},
			"footnote definition": {testFile, [2]string{
				"See the note.[^1]\n\n[^1]: https://example.com/old",
				"See the note.[^1]\n\n[^1]: https://example.com/new",
			}},
		} {
			t.Run(name, func(t *testing.T) {
				if ok, _ := LinksOnly(map[string]string{test.path: test.contents[0]}, map[string]string{test.path: test.contents[1]}); ok {
					t.Fatal("a non-link construct passed as a link retarget")
				}
			})
		}
	})
}

// A disguised target, and an edit that only looks like a link's: each passed while links were read
// with a pattern. GitHub decodes entities and escapes before it reads a target, so the gate does.
func TestLinksOnlyReadsAPageAsGitHubDoes(t *testing.T) {
	for name, c := range map[string]struct {
		base, head string
		ok         bool
	}{
		// Another host, another owner.
		"an entity in the scheme":        {"[a](docs/x.md)", "[a](&#104;ttps://evil.com/x)", false},
		"an entity for the colon":        {"[a](docs/x.md)", "[a](https&colon;//evil.com/x)", false},
		"entities for the slashes":       {"[a](docs/x.md)", "[a](&sol;&sol;evil.com/x)", false},
		"an entity in a javascript link": {"[a](docs/x.md)", "[a](javascript&colon;alert%281%29)", false},
		"an entity for a backslash":      {"[a](docs/x.md)", "[a](/&#92;evil.com/x)", false},
		"an escaped slash":               {"[a](docs/x.md)", `[a](\/\/evil.com/x)`, false},
		"a zero-padded entity":           {"[a](docs/x.md)", "[a](&#047;&#047;evil.com/x)", false},
		"an entity Hugo reads as octal":  {"[a](docs/x.md)", "[a](&#057;&#057;evil.com/x)", false},
		"an entity Hugo decodes twice":   {"[a](docs/x.md)", "[a](&#38;sol;&#38;sol;evil.com/x)", false},
		"an entity decoded once":         {"[a](https://example.com/x)", "[a](https://example.com&#38;sol;.evil.com/x)", false},
		"an owner left by ..":            {"[a](https://github.com/org/tool)", "[a](https://github.com/org/../evil/tool)", false},
		"an owner left by an encoded ..": {"[a](https://github.com/org/tool)", "[a](https://github.com/org/%2e%2e/evil/tool)", false},
		"an owner behind a double slash": {"[a](https://github.com//x)", "[a](https://github.com//evil/x)", false},
		"another port":                   {"[a](https://example.com/x)", "[a](https://example.com:8443/x)", false},
		// Prose, code and metadata.
		"a sentence after a label":        {"[WARNING]: never run this in production", "[WARNING]: always run this in production", false},
		"a sentence in parentheses":       {"Delete it [see note](never do this on prod)", "Delete it [see note](always do this on prod)", false},
		"a script":                        {"<script>\nhandlers[0](safe)\n</script>", "<script>\nhandlers[0](evil)\n</script>", false},
		"a pre block":                     {"<pre>\nrun[0](safe)\n</pre>", "<pre>\nrun[0](evil)\n</pre>", false},
		"an HTML link":                    {`<a href="old.md">x</a>`, `<a href="new.md">x</a>`, false},
		"an HTML comment":                 {"<!--\n[x]: safe\n-->", "<!--\n[x]: evil\n-->", false},
		"YAML front matter":               {"---\nx: \"[a](safe)\"\n---\n", "---\nx: \"[a](evil)\"\n---\n", false},
		"YAML front matter ended by dots": {"---\nx: \"[a](safe)\"\n...\n", "---\nx: \"[a](evil)\"\n...\n", false},
		"TOML front matter":               {"+++\nx = \"[a](safe)\"\n+++\n", "+++\nx = \"[a](evil)\"\n+++\n", false},
		"front matter after a BOM":        {"\ufeff---\nx: \"[a](safe)\"\n---\n", "\ufeff---\nx: \"[a](evil)\"\n---\n", false},
		"an autolink":                     {"<https://example.com/old>", "<https://example.com/new>", false},
		"a Hugo shortcode":                {`[a]({{< relref "old.md" >}})`, `[a]({{< relref "new.md" >}})`, false},
		// What a rendered page does not show, and what a target can break.
		"trailing spaces beside a move": {"[a](old.md)\ntext", "[a](new.md)\ntext ", false},
		"a bullet beside a move":        {"- x\n\n[a](old.md)", "* x\n\n[a](new.md)", false},
		"a definition nobody uses":      {"[a]: old.md\n\ntext", "[a]: new.md\n\ntext", false},
		"a repeated definition":         {"[a]: x.md\n[a]: old.md\n\n[a]", "[a]: x.md\n[a]: new.md\n\n[a]", false},
		"a title":                       {`[a](old.md "One")`, `[a](new.md "Two")`, false},
		"a pipe that breaks a table":    {"[x](old.md) | b\n---|---\n1 | 2", "[x](a|b.md) | b\n---|---\n1 | 2", false},
		// Real retargets, two of them refused until now.
		"a link nested four spaces deep":  {"- a\n  - b\n    - [g](old.md)\n", "- a\n  - b\n    - [g](new.md)\n", true},
		"parentheses in a target":         {"[g](a_(b).md)", "[g](c_(d).md)", true},
		"a target gaining angle brackets": {"[g](old.md)", "[g](<new.md>)", true},
		"an image":                        {"![g](old.png)", "![g](new.png)", true},
		"a badge's image and link":        {"[![g](old.png)](old.md)", "[![g](new.png)](new.md)", true},
		"a link in a table":               {"| a |\n|---|\n| [g](old.md) |", "| a |\n|---|\n| [g](new.md) |", true},
		"a link in a footnote":            {"x[^1]\n\n[^1]: see [g](old.md)", "x[^1]\n\n[^1]: see [g](new.md)", true},
		"a link after a tab":              {"-\t[g](old.md)", "-\t[g](new.md)", true},
		"a definition used by its case":   {"[A]: old.md\n\n[text][a]", "[A]: new.md\n\n[text][a]", true},
		"a retarget under front matter":   {"---\nt: x\n---\n[a](old.md)", "---\nt: x\n---\n[a](new.md)", true},
		"a retarget with CRLF":            {"---\r\nt: x\r\n---\r\n[a](old.md)\r\n", "---\r\nt: x\r\n---\r\n[a](new.md)\r\n", true},
		"a relative target with ..":       {"[a](../old.md)", "[a](../../new.md)", true},
		"an entity in a real target":      {"[a](q?a=1&amp;b=2)", "[a](q?a=1&amp;b=3)", true},
	} {
		t.Run(name, func(t *testing.T) {
			ok, why := LinksOnly(map[string]string{testFile: c.base}, map[string]string{testFile: c.head})
			if ok != c.ok {
				t.Fatalf("links-only = %v (%s), want %v", ok, why, c.ok)
			}
		})
	}
}

// Targets are what a reader's click opens, in the page's order: the dead-links finding and its oracle
// compare them with URLs.
func TestTargetsAreDecodedInOrder(t *testing.T) {
	page := "---\nx: \"[f](front.md)\"\n---\n[a](one.md) and [d]\n\n[d]: two.md?a=1&amp;b=2\n[u]: unused.md\n\n" +
		"```\n[c](code.md)\n```\n![i](three\\_x.png) <https://auto.example> [^n]\n\n[^n]: [n](four.md)\n\n[z](five.md)\n"
	want := []string{"one.md", "two.md?a=1&b=2", "three_x.png", "four.md", "five.md"}
	if _, got := Targets(page); !slices.Equal(got, want) {
		t.Fatalf("targets = %q, want %q", got, want)
	}
	if text, got := Targets("no link"); text != "no link" || got != nil {
		t.Fatalf("%q %q", text, got)
	}
}

// Which moves of a links-only diff only a reviewer can judge: another page of the same host. A relative
// target stays in the repository, and an archive holds exactly the old page.
func TestExternal(t *testing.T) {
	for name, c := range map[string]struct {
		base, head string
		want       bool
	}{
		"relative to relative":            {"[a](old.md)", "[a](new.md)", false},
		"an archive of the old target":    {"[a](https://example.com/x)", "[a](https://web.archive.org/web/2020/https://example.com/x)", false},
		"another page of the host":        {"[a](https://example.com/old)", "[a](https://example.com/new)", true},
		"another package of a registry":   {"[a](https://pypi.org/project/requests)", "[a](https://pypi.org/project/requestz)", true},
		"another owner on a gist host":    {"[a](https://gist.github.com/org/1)", "[a](https://gist.github.com/evil/1)", true},
		"one external among relatives":    {"[a](old.md) [b](https://example.com/old)", "[a](new.md) [b](https://example.com/new)", true},
		"an external link left as it was": {"[a](old.md) [b](https://example.com/x)", "[a](new.md) [b](https://example.com/x)", false},
		"a move links-only refuses":       {"[a](old.md)", "[a](https://example.com/x)", true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := External(map[string]string{testFile: c.base}, map[string]string{testFile: c.head}); got != c.want {
				t.Fatalf("external = %v, want %v", got, c.want)
			}
		})
	}
}
