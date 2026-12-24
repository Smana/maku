// SPDX-License-Identifier: Apache-2.0

package issuebody

import (
	"regexp"
	"strings"
)

// The acceptance the issue states, read as the judge reads it (loop_policy.acceptance, HR3): a heading
// starting with "acceptance", its body running to the next heading or fence line; else a paragraph whose
// first line starts "Acceptance:" (any case, optionally bold: "**Acceptance**:", "**Acceptance:**"),
// running to the next blank line or fence line; else a "## What done looks like" section that names
// a backticked check command (such as `task ui:test` or `go test ./...`). The paragraph may start on
// the label's line or on the line after it, so a label followed by a list states the list. The two
// readers share images/maku-harness/tests/acceptance. A heading may be indented up to three spaces,
// as CommonMark allows (four make a code block): issue #86 indented its "## Acceptance check" by two.
var (
	acceptanceHeadingRE = regexp.MustCompile(`(?im)^ {0,3}#{1,6}[ \t]*acceptance\b[^\n]*$`)
	doneLooksHeadingRE  = regexp.MustCompile(`(?im)^ {0,3}#{1,6}[ \t]*what[ \t]+done[ \t]+looks[ \t]+like\b[^\n]*$`)
	checkCommandRE      = regexp.MustCompile("`(?:task[ \\t]+[a-zA-Z0-9_][a-zA-Z0-9_.:-]*|go[ \\t]+(?:test|vet|build|run)|cargo[ \\t]+(?:test|check|build)|(?:npm|pnpm|yarn|bun)[ \\t]+(?:test|run)|npx[ \\t]+\\S+|pytest|vitest|jest|golangci-lint|make[ \\t]+[a-zA-Z0-9_.:-]+|helm[ \\t]+(?:lint|template|test)|(?:terraform|tofu)[ \\t]+(?:validate|plan|test)|python3?[ \\t]+-m[ \\t]+(?:pytest|unittest))(?:[ \\t]+[^`\\n]*)?`")
	sectionEnd          = regexp.MustCompile(`(?m)^(?: {0,3}#{1,6}[ \t]|TASK-DATA-)`)
	inlineAcceptance    = regexp.MustCompile(`(?im)^[ \t]*(?:\*\*|__)?acceptance(?:\*\*|__)?[ \t]*:(?:\*\*|__)?[ \t]*(.*)$`)
	paragraphEnd        = regexp.MustCompile(`(?m)\n[ \t]*\n|^TASK-DATA-\S+$`)
)

// Acceptance is the acceptance the issue states: the heading's section when non-empty, else the
// inline paragraph, else a "What done looks like" section naming a backticked check command, else "".
// Pure text matching: nothing in the issue is followed or run.
func Acceptance(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if m := acceptanceHeadingRE.FindStringIndex(text); m != nil {
		rest := text[m[1]:]
		if n := sectionEnd.FindStringIndex(rest); n != nil {
			rest = rest[:n[0]]
		}
		if s := strings.TrimSpace(rest); s != "" {
			return s
		}
	}
	for _, m := range inlineAcceptance.FindAllStringSubmatchIndex(text, -1) {
		rest := text[m[2]:]
		if n := paragraphEnd.FindStringIndex(rest); n != nil {
			rest = rest[:n[0]]
		}
		if s := strings.TrimSpace(rest); s != "" {
			return s
		}
	}
	if m := doneLooksHeadingRE.FindStringIndex(text); m != nil {
		rest := text[m[1]:]
		if n := sectionEnd.FindStringIndex(rest); n != nil {
			rest = rest[:n[0]]
		}
		if s := strings.TrimSpace(rest); s != "" && checkCommandRE.MatchString(s) {
			return s
		}
	}
	return ""
}
