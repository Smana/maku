// SPDX-License-Identifier: Apache-2.0

package sanitize

import (
	"regexp"
	"strings"
)

var wwwRE = regexp.MustCompile(`(?i)www\.`)

// inertReplacer reads left to right and takes the first pair that matches at a position, so Text's
// own "&lt;" (and a "&gt;" the input carried) is replaced whole before "&" could escape it twice.
var inertReplacer = strings.NewReplacer(
	"&lt;", "'", "&gt;", "'",
	`\`, `\\`,
	"&", "&amp;",
	"@", "＠",
	"#", "＃",
	"://", ":⁄⁄",
	"`", "",
	"[", "'", "]", "'", "<", "'", ">", "'",
)

// Inert is s defused by Text and then made inert in GitHub-flavoured Markdown: it renders as plain
// text and never as a mention (@user), a cross-reference (#1, owner/repo#1), an autolink (https://,
// www.), a link, an HTML tag, a code span, an entity or a backslash escape. It does not change
// whitespace or length limits; callers collapse lines and cut.
func Inert(s string) string {
	s, _ = Text(s)
	s = inertReplacer.Replace(s)
	return wwwRE.ReplaceAllLiteralString(s, "www․")
}
