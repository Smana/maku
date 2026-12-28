// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/sanitize"
)

// Title bounds (T4-7), in bytes: a card's title says what was learnt, its Detail the counts.
const (
	maxCheckTitle = 60  // a check's name in a title
	maxSummary    = 120 // a check's failure summary in a title
)

// plain is s as a title's text: hidden and control characters gone, whitespace collapsed, cut to n
// bytes. Markdown stays as written: a title is plain text on the page, which escapes it there, and
// Draft and Prompt quote the raw parts once where Markdown is produced.
func plain(s string, n int) string {
	h, _ := sanitize.Hidden(s)
	return cutBytes(strings.Join(strings.Fields(h), " "), n)
}

// cutBytes is s cut to n bytes at a rune boundary, "…" marking a cut.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

// commonSummary is runs' most frequent non-empty summary; on a tie, the one that appears first, the
// newest, runs being newest first. "" when none has one.
func commonSummary(runs []CIRun) string {
	count := map[string]int{}
	for _, r := range runs {
		if r.Summary != "" {
			count[r.Summary]++
		}
	}
	best := ""
	for _, r := range runs {
		if r.Summary != "" && (best == "" || count[r.Summary] > count[best]) {
			best = r.Summary
		}
	}
	return best
}

// checkTitle is f's title: the check, plain in a code span, and what keeps failing when a summary
// says so.
func checkTitle(f CIFailure) string {
	name := strings.ReplaceAll(plain(f.Check, maxCheckTitle), "`", "")
	if s := commonSummary(f.Runs); s != "" {
		return name + " keeps failing: " + plain(s, maxSummary)
	}
	return fmt.Sprintf("%s failed in %d tasks", name, f.Count)
}
