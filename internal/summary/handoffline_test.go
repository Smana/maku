// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHandoffLineSaysWhenItIsCut(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"a short line is kept whole", "Opened the pull request.\nMore below.", "Opened the pull request."},
		{"a long line ends at a word, with an ellipsis",
			"Implemented the issue by updating the README only: appended a blank line and the sentence that was asked for, then ran every check twice.",
			"Implemented the issue by updating the README only: appended a blank line and the sentence that was asked for, then ran…"},
		{"code cut in its middle goes whole, not half with a lone backtick",
			"Implemented issue #24 by updating README.md only: appended a blank line plus `Verified the harness on the cluster (gpt-5.3-codex)` at its end.",
			"Implemented issue #24 by updating README.md only: appended a blank line plus…"},
		{"one long word is cut where it must be", strings.Repeat("a", 200), strings.Repeat("a", 119) + "…"},
		{"a long word after a short one keeps the line", "ok " + strings.Repeat("a", 200), "ok " + strings.Repeat("a", 116) + "…"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := handoffLine(c.in)
			if got != c.want {
				t.Errorf("handoffLine = %q, want %q", got, c.want)
			}
			if n := utf8.RuneCountInString(got); n > maxHandoffLine {
				t.Errorf("%d runes, over %d", n, maxHandoffLine)
			}
		})
	}
}
