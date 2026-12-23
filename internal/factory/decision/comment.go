// SPDX-License-Identifier: Apache-2.0

package decision

import (
	"regexp"
	"strings"
)

// Entry is one decision as its comment holds it: a record per policy, the deciding one's first,
// and the event marker of the narration that carried them ("" when the comment has none).
type Entry struct {
	Records []string
	Event   string
}

// A marker starts its line. One inside a line is text the comment quotes.
var marker = regexp.MustCompile(`(?m)^<!-- agent-factory(-decision)? [^\n]*?-->`)

// Entries are a comment's decisions, oldest first. A comment kept up to date holds several, and
// its last one is the current decision. The event marker follows its records; the first comments
// had it before them.
func Entries(body string) []Entry {
	var out []Entry
	var e Entry
	before := ""
	for _, m := range marker.FindAllStringSubmatch(body, -1) {
		switch {
		case m[1] != "":
			e.Records = append(e.Records, m[0])
		case len(e.Records) > 0:
			e.Event = m[0]
			out, e = append(out, e), Entry{}
		default:
			before = m[0]
		}
	}
	if len(e.Records) > 0 {
		if len(out) == 0 {
			e.Event = before
		}
		out = append(out, e)
	}
	return out
}

// Text is what a comment says before the markers that end it.
func Text(body string) string {
	lines := strings.Split(body, "\n")
	for len(lines) > 0 {
		if l := strings.TrimSpace(lines[len(lines)-1]); l != "" && marker.FindString(l) != l {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Inert is text a decision quotes, with no marker and no hidden part left in it: only the factory's
// own lines are records.
func Inert(text string) string { return strings.ReplaceAll(text, "<!--", "&lt;!--") }
