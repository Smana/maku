// SPDX-License-Identifier: Apache-2.0

package issuebody

import (
	"slices"
	"strings"
	"testing"
)

func TestProposalPaths(t *testing.T) {
	cases := map[string]struct {
		body string
		want []string
	}{
		"missing section": {
			body: "## Summary\nhello\n",
		},
		"valid list": {
			body: "## Files\n- `docs/a.md`\n- `internal/x.go`\n## Acceptance check\ngo test ./...\n",
			want: []string{"docs/a.md", "internal/x.go"},
		},
		"stops at footer rule": {
			body: "## Files\n- `a.go`\n---\n- `b.go`\n",
			want: []string{"a.go"},
		},
		"unreadable line empties": {
			body: "## Files\n- `a.go`\n- plain text\n",
		},
		"dot dot refused": {
			body: "## Files\n- `a/../b.go`\n",
		},
		"leading slash refused": {
			body: "## Files\n- `/etc/passwd`\n",
		},
		"over max bytes refused": {
			body: "## Files\n- `" + strings.Repeat("a", 201) + "`\n",
		},
		"over max paths refused": {
			body: "## Files\n" + strings.Repeat("- `a.go`\n", 11),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := ProposalPaths(tc.body); !slices.Equal(got, tc.want) {
				t.Fatalf("ProposalPaths() = %v, want %v", got, tc.want)
			}
		})
	}
}
