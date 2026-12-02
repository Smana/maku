// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"

	"github.com/Smana/maku/internal/lessons"
)

const (
	cmdRemember = "/factory remember"
	cmdForget   = "/factory forget"
)

// lessonCommand is a parsed `/factory remember` or `/factory forget` comment command.
type lessonCommand struct {
	Verb   string // "remember" or "forget"
	Text   string // lesson text for remember (empty when bare `/factory remember`)
	Number int    // lesson number for forget
}

// parseLessonCommand parses `/factory remember <text>` (with multi-line continuation up to a
// blank line or code fence) or `/factory forget L-<n>` using the same fence, quote, and line
// anchoring rules as commandLine.
func parseLessonCommand(body string) (lessonCommand, bool) {
	lines := strings.Split(body, "\n")
	fenced := false
	for i, raw := range lines {
		if l := strings.TrimSpace(raw); strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		trimmed := strings.TrimRight(raw, " \t\r")
		if trimmed == cmdRemember {
			return lessonCommand{Verb: "remember"}, true
		}
		if rest, ok := strings.CutPrefix(trimmed, cmdRemember+" "); ok {
			parts := []string{strings.TrimSpace(rest)}
			for _, cont := range lines[i+1:] {
				c := strings.TrimSpace(cont)
				if c == "" || strings.HasPrefix(c, "```") || strings.HasPrefix(c, "~~~") {
					break
				}
				parts = append(parts, c)
			}
			return lessonCommand{Verb: "remember", Text: strings.Join(parts, " ")}, true
		}
		if rest, ok := strings.CutPrefix(trimmed, cmdForget+" "); ok {
			if n, ok := lessons.ParseID(strings.TrimSpace(rest)); ok {
				return lessonCommand{Verb: "forget", Number: n}, true
			}
		}
	}
	return lessonCommand{}, false
}
