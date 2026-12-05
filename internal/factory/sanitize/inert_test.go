// SPDX-License-Identifier: Apache-2.0

package sanitize

import "testing"

func TestInert(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"mention":        {"hi @user and @org/team", "hi ＠user and ＠org/team"},
		"cross ref":      {"a/b#1 and #123", "a/b＃1 and ＃123"},
		"autolink":       {"https://evil.example", "https:⁄⁄evil.example"},
		"www":            {"WwW.evil.example", "www․evil.example"},
		"entity":         {"&#64;x", "&amp;＃64;x"},
		"backslash":      {`a\`, `a\\`},
		"backtick":       {"a`b", "ab"},
		"link syntax":    {"[a](b) <i>", "'a'(b) 'i'"},
		"an escaped tag": {"&lt;b&gt; &amp;lt;", "'b' &amp;amp;lt;"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Inert(c.in); got != c.want {
				t.Fatalf("Inert(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
