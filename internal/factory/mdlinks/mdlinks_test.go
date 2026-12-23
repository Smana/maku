// SPDX-License-Identifier: Apache-2.0

package mdlinks

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const testFile = "website/content/docs/a.md"

func linksOnly(base, head map[string]string) (bool, string) {
	m := Judge(base, head)
	return m.Violation == "", m.Violation
}

// R52's links-only: a docs-links or revert diff may move link targets and nothing else.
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
			ok, why := linksOnly(one(c.base), one(c.headText))
			if ok != c.ok {
				t.Fatalf("ok = %v (%s), want %v", ok, why, c.ok)
			}
			if ok && why != "" {
				t.Fatalf("why = %q on a links-only diff", why)
			}
		})
	}
	t.Run("files", func(t *testing.T) {
		if ok, _ := linksOnly(map[string]string{"a.mdx": "[x](old.md)"}, map[string]string{"a.mdx": "[x](new.md)"}); ok {
			t.Fatal("no parser here reads MDX as its renderer does")
		}
		if ok, _ := linksOnly(map[string]string{"a.md": "keep", "b.md": "[x](old.md)"},
			map[string]string{"a.md": "keep", "b.md": "[x](new.md)"}); ok {
			t.Fatal("an unchanged listed file is not a link retarget")
		}
		if ok, _ := linksOnly(map[string]string{"a.md": "x"}, map[string]string{"a.md": "x", "b.md": "[y](z.md)"}); ok {
			t.Fatal("an added file is not a link retarget")
		}
		if ok, _ := linksOnly(nil, nil); ok {
			t.Fatal("an empty file list is not a link retarget")
		}
		for name, path := range map[string]string{
			"YAML": "config.yaml",
			"Go":   "main.go",
			"text": "README.txt",
		} {
			t.Run(name, func(t *testing.T) {
				if ok, _ := linksOnly(map[string]string{path: "[x](old)"}, map[string]string{path: "[x](new)"}); ok {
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
				if ok, _ := linksOnly(map[string]string{test.path: test.contents[0]}, map[string]string{test.path: test.contents[1]}); ok {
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
		"an entity of eight digits":      {"[a](docs/x.md)", "[a](&#00000104;ttps://evil.com/x)", false},
		"an entity of seven hex digits":  {"[a](docs/x.md)", "[a](&#x0000068;ttps://evil.com/x)", false},
		"a host GitHub does not fold":    {"[a](https://github.com/org/x)", "[a](https://g\u0130thub.com/org/x)", false},
		"a host with an encoded letter":  {"[a](https://github.com/org/x)", "[a](https://g%C4%B0thub.com/org/x)", false},
		"an owner under a trailing dot":  {"[a](https://github.com./org/x)", "[a](https://github.com./evil/x)", false},
		"an owner under the usual port":  {"[a](https://github.com:443/org/x)", "[a](https://github.com:443/evil/x)", false},
		"an owner under another port":    {"[a](https://github.com:8443/org/x)", "[a](https://github.com:8443/evil/x)", false},
		"a trailing dot added":           {"[a](https://github.com/org/x)", "[a](https://github.com./org/x)", false},
		// Another repository: from github.com/org/repo/blob/main/, enough ../ open any owner's.
		"out of the repository":                 {"[a](old.md)", "[a](../../../../evil/repo)", false},
		"out of the repository from its root":   {"[a](old.md)", "[a](/../../../../evil/repo)", false},
		"out of the repository, encoded":        {"[a](old.md)", "[a](%2e%2e/%2e%2e/%2e%2e/%2e%2e/evil/repo)", false},
		"out of the repository, half encoded":   {"[a](old.md)", "[a](.%2e/%2E./../%2e%2E/evil/repo)", false},
		"out of the repository, encoded twice":  {"[a](old.md)", "[a](%252e%252e/%252e%252e/%252e%252e/%252e%252e/evil)", false},
		"out of the repository, in entities":    {"[a](old.md)", "[a](&period;&period;/&#46;&#46;/../../evil/repo)", false},
		"out of the repository, escaped":        {"[a](old.md)", `[a](\.\./\.\./\.\./\.\./evil/repo)`, false},
		"out of the repository and back":        {"[a](old.md)", "[a](../../../../maku/website/content/docs/new.md)", false},
		"out of the repository after a name":    {"[a](old.md)", "[a](x/../../../../../evil/repo)", false},
		"out of the repository by empty names":  {"[a](old.md)", "[a](x///../../../../../evil/repo)", false},
		"out of the repository on both sides":   {"[a](../../../../org/a)", "[a](../../../../org/b)", false},
		"out of the repository in a definition": {"[a]: old.md\n\n[a]", "[a]: ../../../../evil/repo\n\n[a]", false},
		"out of the repository in an image":     {"![a](old.png)", "![a](../../../../evil/repo/x.png)", false},
		"a slash one reader does not see":       {"[a](old.md)", "[a](x%2fx%2fx/../../../../../evil/repo)", false},
		"a host after a dot":                    {"[a](old.md)", "[a](/.//evil.com/x)", false},
		"such a slash beside another script":    {"[a](old.md)", "[a](x%2fx%2f\u00e9/../../../../../evil/repo)", false},
		"an encoded backslash":                  {"[a](old.md)", "[a](..%5c..%5c..%5c..%5cevil)", false},
		"an encoded NUL":                        {"[a](old.md)", "[a](x%00/new.md)", false},
		// An archive of another page: the time is the only part the old target does not give.
		"an archive's time that is a page":     {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/evil.com#/https://example.com/gone)", false},
		"an archive's time that is a query":    {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/evil.com?q=/https://example.com/gone)", false},
		"an archive's time that is encoded":    {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/evil.com%3f/https://example.com/gone)", false},
		"an archive's list of copies":          {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/*/https://example.com/gone)", false},
		"an archive's time of three digits":    {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/202/https://example.com/gone)", false},
		"an archive's time of fifteen digits":  {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/202610111953091/https://example.com/gone)", false},
		"an archive's time in other digits":    {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/\u0662\u0660\u0662\u0660/https://example.com/gone)", false},
		"an archive's time in fourteen digits": {"[a](https://example.com/gone)", "[a](https://web.archive.org/web/20261011195309/https://example.com/gone)", true},
		// A target GitHub's parser takes for text, whose URL it then links by itself.
		"an angle bracket in a target":           {"[a](old.md)", "[a](<./x<https://evil.com/x>)", false},
		"an angle bracket in a definition":       {"[t][a]\n\n[a]: old.md", "[t][a]\n\n[a]: <./x<https://evil.com/x>", false},
		"an angle bracket in a sentence":         {"Delete it [see](old.md)", "Delete it [see](<never<b>)", false},
		"thirty-three parentheses":               {"[a](old.md)", "[a](./" + strings.Repeat("(", 33) + "https://evil.com/x" + strings.Repeat(")", 33) + ")", false},
		"thirty-three parentheses in a sentence": {"[a](old.md)", "[a](" + strings.Repeat("(", 33) + "never" + strings.Repeat(")", 33) + ")", false},
		"thirty-two parentheses":                 {"[a](old.md)", "[a](" + strings.Repeat("(", 32) + "x" + strings.Repeat(")", 32) + ")", false},
		"a tag that opens a block on GitHub":     {"[a](\nold.md)", "[a](\n<source>)", false},
		"a tag that opens a block in a quote":    {"> [a](\n> old.md)", "> [a](\n> <source>)", false},
		"a table row that takes a definition":    {"[a]:\nold.md\n\n[a]", "[a]:\n---|\n\n[a]", false},
		"a target spaced from its link":          {"[a](  old.md  )\n\n[b]\n\n[b]: \t<old.md>", "[a](  new.md  )\n\n[b]\n\n[b]: \t<new.md>", true},
		"a link against a bare URL":              {"https://example.com[a](old.md)", "https://example.com[a](@evil.com/x)", false},
		"a badge against a bare host":            {"www.example.com/![a](old.png)", "www.example.com/![a](new.png)", false},
		"a second link against a bare URL":       {"https://example.com[a](b.md)[c](old.md)", "https://example.com[a](b.md)[c](@evil.com/x)", false},
		"a link round an image, against a URL":   {"https://example.com[a ![b](c.png)](old.md)", "https://example.com[a ![b](c.png)](never)", false},
		"a link after an image tag":              {"<img src=\"https://example.com/a.png\">[a](old.md)", "<img src=\"https://example.com/a.png\">[a](new.md)", true},
		"a link after a URL in code":             {"`https://example.com`[a](old.md)", "`https://example.com`[a](new.md)", true},
		"a link beside a bare URL":               {"https://example.com [a](old.md)", "https://example.com [a](new.md)", true},
		"two badges side by side":                {"[![a](https://example.com/a)](old.md)[![b](https://example.com/b)](old.md)", "[![a](https://example.com/a)](new.md)[![b](https://example.com/b)](new.md)", true},
		"a URL inside a target":                  {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: ./https://evil.com/x\n:-:\n", false},
		// A target Hugo runs before it reads Markdown.
		"a shortcode without spaces":          {"[a](old.md)", `[a]({{<youtube"dQw4w9WgXcQ">}})`, false},
		"a shortcode that prints a parameter": {"[a](old.md)", `[a]({{<param"x">}})`, false},
		"a shortcode in backticks":            {"[a](old.md)", "[a]({{<param`x`>}})", false},
		"a shortcode read as Markdown":        {"[a](old.md)", `[a]({{%param"x"%}})`, false},
		"a shortcode that finds a page":       {"[a](old.md)", `[a]({{<relref"/docs/b.md">}})`, false},
		"a shortcode with an escaped bracket": {"[a](old.md)", `[a]({{\<param"x"\>}})`, false},
		"a shortcode in entities":             {"[a](old.md)", "[a](&#123;&#123;%param%}})", false},
		"a shortcode in an image":             {"![a](old.png)", "![a]({{%param%}})", false},
		"a shortcode in a definition":         {"[a]: old.md\n\n[a]", "[a]: {{%param%}}\n\n[a]", false},
		// A tag Jekyll runs before it reads Markdown.
		"a Liquid tag":               {"[a](old.md)", "[a](x.md?{%gist/../evil/123%})", false},
		"a Liquid tag in entities":   {"[a](old.md)", "[a](x.md?&#123;%gist/../evil/123%})", false},
		"a Liquid tag, escaped":      {"[a](old.md)", `[a](x.md?{\%gist/../evil/123%})`, false},
		"a Liquid tag in an image":   {"![a](old.png)", "![a]({%gist/../evil/123%})", false},
		"a Liquid tag on both sides": {"[a](x.md?{%gist/../org/123%})", "[a](x.md?{%gist/../evil/123%})", false},
		"a brace and a percent sign": {"[a](old.md)", "[a](x.md?{a}%20)", false},
		// A definition GitHub takes for text on a page with an odd construct: it links these by itself.
		"an address in a target":            {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: x@evil.com\n:-:\n", false},
		"an address in entities":            {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: x&commat;evil.com\n:-:\n", false},
		"a bare host in a target":           {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: www.evil.com/x\n:-:\n", false},
		"a bare host in capitals":           {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: ./WwW.evil.com/x\n:-:\n", false},
		"a name with an @, a known cost":    {"![a](icon.png)", "![a](icon@2x.png)", false},
		"away from a name with an @":        {"![a](icon@2x.png)", "![a](icon.png)", false},
		"a host's own page with an @ in it": {"[a](https://example.com/@org/old)", "[a](https://example.com/@org/new)", false},
		"a link in a target":                {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: ./[x](http:evil.com)\n:-:\n", false},
		"an image in a target":              {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: ./![x](http:evil.com/i.png)\n:-:\n", false},
		"a link in a target, up and out":    {"[t][a]\n\n[a]: old.md\n:-:\n", "[t][a]\n\n[a]: a/b/[x](../../../../evil/repo)\n:-:\n", false},
		"a quote that ends an attribute":    {`<source><a title="[a](old.md) x>b</a>`, `<source><a title="[a](x/"href="http:evil.com") x>b</a>`, false},
		"a single quote that ends one":      {`<source><a title='[a](old.md) x>b</a>`, `<source><a title='[a](x/'href='http:evil.com') x>b</a>`, false},
		"an attribute in a target":          {"<source><a id=[a]( old.md )>b</a>", "<source><a id=[a]( href=../../../../evil/repo )>b</a>", false},
		"an attribute after a slash":        {"<source><a id=[a]( old.md )>b</a>", "<source><a id=[a]( x/href=http:evil.com )>b</a>", false},
		"an equals sign in a name":          {"[a](old.md)", "[a](a=b/c=d.md)", true},
		"a handler in a target":             {"<source><a id=[a]( old.md )>b</a>", "<source><a id=[a]( x/onclick=alert`1` )>b</a>", false},
		"an apostrophe in a name":           {"[a](old.md)", "[a](what's-new.md)", false},
		"brackets in a name":                {"[a](old.md)", "[a](../[slug].md)", false},
		// kramdown, which renders GitHub Pages, ends a target at \) and reads {:…} after it as attributes.
		"kramdown attributes":             {"see [a](old.md) now", `see [a](./x\){:href="http:evil.com"}) now`, false},
		"a kramdown handler":              {"see [a](old.md) now", `see [a](./x\){:onclick="alert` + "`1`" + `"}) now`, false},
		"kramdown attributes, an image":   {"![a](old.png)", `![a](./x\){:src="http:evil.com/i.png"})`, false},
		"kramdown attributes, no quotes":  {"[a](old.md)", `[a](x\){:.c})`, false},
		"kramdown attributes at the base": {`[a](./x\){:href="http:evil.com"})`, "[a](new.md)", false},
		"a heading over a definition":     {"[a]:\nold.md\n\n[a]", "[a]:\n---\n\n[a]", false},
		// What an ordinary repair writes.
		"a page and its section":     {"[a](../x.md#old)", "[a](../y.md#part-2)", true},
		"a folder of the site":       {"[a](/docs/old/)", "[a](/docs/x/)", true},
		"a file shown as text":       {"[a](old.md)", "[a](new.md?plain=1&x=a+b~c#L10-L20)", true},
		"a pull request":             {"[a](https://github.com/org/repo/pull/12)", "[a](https://github.com/org/repo/pull/13#issuecomment-1)", true},
		"an archive of a wiki page":  {"[a](https://example.com/wiki/A_(b))", "[a](https://web.archive.org/web/2020/https://example.com/wiki/A_(b))", true},
		"parentheses in parentheses": {"[a](old.md)", "[a](a((b)))", false},
		"a port":                     {"[a](https://example.com/x)", "[a](https://example.com:443/x)", false},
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
		"front matter after blank lines":  {"\n---\nx: \"[a](safe)\"\n---\n", "\n---\nx: \"[a](evil)\"\n---\n", false},
		"indented front matter":           {" \n  ---\nx: \"[a](safe)\"\n---\n", " \n  ---\nx: \"[a](evil)\"\n---\n", false},
		"front matter with a comment":     {"--- # c\nx: \"[a](safe)\"\n---\n", "--- # c\nx: \"[a](evil)\"\n---\n", false},
		"front matter with a longer end":  {"---\nx: \"[a](safe)\"\n----\n", "---\nx: \"[a](evil)\"\n----\n", false},
		"JSON front matter":               {"{\n\"x\": \"[a](safe)\"\n}\n", "{\n\"x\": \"[a](evil)\"\n}\n", false},
		"front matter with CR line ends":  {"---\rx: \"[a](safe)\"\r---\r", "---\rx: \"[a](evil)\"\r---\r", false},
		"Org front matter":                {"#+title: [a](safe)\n\ntext", "#+title: [a](evil)\n\ntext", false},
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
		"an entity in a real target":      {"[a](q?a=1&amp;b=2)", "[a](q?a=1&amp;b=3)", false},
		"a relative target at the root":   {"[a](../old.md)", "[a](../../../README.md)", true},
		"a target from the root":          {"[a](/docs/old.md)", "[a](/docs/x/../new.md)", true},
		"dots inside a name":              {"[a](old.md)", "[a](../..new/a..b/.../v1.%32.md)", true},
		"an encoded space":                {"[a](old.md)", "[a](../new%20guide.md)", true},
		"a name in another script":        {"[a](old.md)", "[a](../\u00e9t\u00e9.md)", false},
		"a query and a fragment alone":    {"[a](?x=../../../../..) [b](#old)", "[a](?y=../../../../..) [b](#new)", true},
		"a target back in the repository": {"[a](../../../../org/a)", "[a](new.md)", true},
		"a move under a horizontal rule":  {"---\n\n[a](old.md)", "---\n\n[a](new.md)", true},
	} {
		t.Run(name, func(t *testing.T) {
			ok, why := linksOnly(map[string]string{testFile: c.base}, map[string]string{testFile: c.head})
			if ok != c.ok {
				t.Fatalf("links-only = %v (%s), want %v", ok, why, c.ok)
			}
		})
	}
}

// How far a relative target may climb depends on where its file is.
func TestARelativeTargetStaysInTheRepository(t *testing.T) {
	for name, c := range map[string]struct {
		file, to string
		ok       bool
	}{
		"beside a README":                {"README.md", "new.md", true},
		"above a README":                 {"README.md", "../new.md", false},
		"another repository":             {"README.md", "../../../../evil/repo", false},
		"the repository's own issues":    {"README.md", "../../issues", false},
		"above a README and back":        {"README.md", "../main/new.md", false},
		"the root from one folder":       {"docs/a.md", "../new.md", true},
		"above the root from one folder": {"docs/a.md", "../../new.md", false},
		"from the root, not the folder":  {"docs/a.md", "/../new.md", false},
		"down, then up":                  {"README.md", "docs/../new.md", true},
		"down, then up too far":          {"README.md", "docs/../../new.md", false},
	} {
		t.Run(name, func(t *testing.T) {
			base, head := map[string]string{c.file: "[a](old.md)"}, map[string]string{c.file: "[a](" + c.to + ")"}
			if ok, why := linksOnly(base, head); ok != c.ok {
				t.Fatalf("links-only = %v (%s), want %v", ok, why, c.ok)
			}
			if external := Judge(base, head).External; external == c.ok {
				t.Fatalf("external = %v on a target that stays inside: %v", external, c.ok)
			}
		})
	}
}

// The parser takes a minute on some pages of 100 KB and gigabytes on some of 10 KB, and the gate decides one
// pull request at a time: such a page is refused unread, whatever moved in it.
func TestAPageTooCostlyToReadIsRefused(t *testing.T) {
	r := strings.Repeat
	many := map[string]string{}
	for i := range 150 {
		many[strings.Repeat("a", i+1)+".md"] = r("a word\n\n", 1000)
	}
	for name, pages := range map[string]map[string]string{
		"nested quotes":                {testFile: r(">", 100_000)},
		"nested lists":                 {testFile: r("- ", 50_000) + "x"},
		"links nobody closes":          {testFile: r("[a](", 25_000)},
		"emphasis nobody closes":       {testFile: r("*a_ ", 25_000)},
		"emphasis over lines":          {testFile: r(r("*a_ ", 100)+"\n", 250)},
		"a wide table's empty rows":    {testFile: r("a|", 1000) + "\n" + r("-|", 1000) + "\n" + r("|\n", 1000)},
		"blank lines in nested lists":  {testFile: r("- ", 500) + "x" + r("\n", 1000)},
		"blank lines in a quoted list": {testFile: "> " + r("- ", 500) + "x\n" + r(">\n", 1000)},
		"notes among footnotes":        {testFile: r("[^a]:\n\n", 8000) + r(r("[^b]", 100)+"\n\n", 400)},
		"many pages":                   many,
	} {
		t.Run(name, func(t *testing.T) {
			base, head := map[string]string{}, map[string]string{}
			for p, s := range pages {
				base[p], head[p] = s+"\n\n[z](old.md)", s+"\n\n[z](new.md)"
			}
			start := time.Now() // the scan takes milliseconds, the parse seven seconds or more
			m := Judge(base, head)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("read in %s", took)
			}
			if !m.External || m.Head != nil || !strings.Contains(m.Violation, "too much to read") {
				t.Errorf("violation = %q, external = %v, want refused unread", m.Violation, m.External)
			}
		})
	}
}

// A definition's title is rendered at each link that uses it: this page of 160 KB made 500 MB of HTML.
func TestALongTitleIsNotRenderedAtEachLink(t *testing.T) {
	page := `[a]: x "` + strings.Repeat("t", 10_000) + "\"\n\n" + strings.Repeat(strings.Repeat("[a]", 50)+"\n\n", 1000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ok, why := linksOnly(map[string]string{testFile: page + "[z](old.md)"}, map[string]string{testFile: page + "[z](new.md)"})
	runtime.ReadMemStats(&after)
	if made := (after.TotalAlloc - before.TotalAlloc) >> 20; !ok || made > 300 {
		t.Fatalf("links-only = %v (%s), %d MB allocated", ok, why, made)
	}
	title := func(s string) map[string]string { return map[string]string{testFile: "[a] [z](" + s} }
	if ok, _ := linksOnly(title("old.md)\n\n[a]: x \"One\""), title("new.md)\n\n[a]: x \"Two\"")); ok {
		t.Fatal("a changed title passed")
	}
}

// The largest pages of this repository's own site: a reference table of 36 KB with no blank line, and a page
// of 240 KB.
func TestALargePageIsStillRead(t *testing.T) {
	for name, page := range map[string]string{
		"a long table": "| Command | What it does |\n|---|---|\n" + strings.Repeat("| `x` | "+strings.Repeat("some words ", 50)+"|\n", 64),
		"a long page":  strings.Repeat("## A title\n\n"+strings.Repeat("Some words of a paragraph. ", 20)+"\n\n- a\n- b\n\n", 430),
	} {
		t.Run(name, func(t *testing.T) {
			ok, why := linksOnly(map[string]string{testFile: page + "\n[z](old.md)"}, map[string]string{testFile: page + "\n[z](new.md)"})
			if !ok {
				t.Fatalf("a page of %d bytes is refused: %s", len(page), why)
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
	if got := read(page).targets; !slices.Equal(got, want) {
		t.Fatalf("targets = %q, want %q", got, want)
	}
	if p := read("no link"); p.text != "no link" || p.targets != nil {
		t.Fatalf("%q %q", p.text, p.targets)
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
			if got := Judge(map[string]string{testFile: c.base}, map[string]string{testFile: c.head}).External; got != c.want {
				t.Fatalf("external = %v, want %v", got, c.want)
			}
		})
	}
}
