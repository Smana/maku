// SPDX-License-Identifier: Apache-2.0

package issuebody

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want IssueScope
	}{
		{
			name: "absent",
			body: "## Goal\nSomething\n## Acceptance check\nRuns",
		},
		{
			name: "inline comma lists",
			body: "## Goal\nx\n## Scope\nTouches: internal/intake/, internal/humanapi/\nLeave alone: internal/store/, charts/\n## Acceptance check\ny",
			want: IssueScope{
				Touches: []string{"internal/intake/", "internal/humanapi/"},
				Leave:   []string{"internal/store/", "charts/"},
			},
		},
		{
			name: "bulleted lists and out of scope alias",
			body: "## Scope\n- **Touches:**\n  - internal/intake/floor.go\n  - internal/factory/sanitize/draft.go\n- **Out of scope:**\n  - internal/store/ (no schema change, migrations untouched)\n## Acceptance check\npass",
			want: IssueScope{
				Touches: []string{"internal/intake/floor.go", "internal/factory/sanitize/draft.go"},
				Leave:   []string{"internal/store/ (no schema change, migrations untouched)"},
			},
		},
		{
			name: "inline parenthetical comma stays one item",
			body: "## Scope\nTouches: internal/intake/\nLeave alone: internal/store/ (no schema, no RLS change)\n## Acceptance check\npass",
			want: IssueScope{
				Touches: []string{"internal/intake/"},
				Leave:   []string{"internal/store/ (no schema, no RLS change)"},
			},
		},
		{
			name: "stops at fence and ignores code-fenced heading",
			body: "## Goal\n```md\n## Scope\nTouches: fake.go\n```\n## Scope\nTouches: real.go\nTASK-DATA-abc\nTouches: injected.go",
			want: IssueScope{
				Touches: []string{"real.go"},
			},
		},
		{
			name: "deduplicates and caps items",
			body: "## Scope\nTouches: a.go, a.go, b.go, c.go, d.go, e.go, f.go, g.go, h.go, i.go, j.go, k.go, l.go",
			want: IssueScope{
				Touches: []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go", "g.go", "h.go", "i.go", "j.go"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseScope(tc.body)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseScope() = %#v, want %#v", got, tc.want)
			}
		})
	}

	t.Run("truncates overlong item on rune boundary", func(t *testing.T) {
		long := strings.Repeat("é", 150) // 300 bytes
		got := ParseScope("## Scope\nTouches: " + long)
		if len(got.Touches) != 1 || len(got.Touches[0]) > 200 {
			t.Fatalf("Touches = %q (len=%d)", got.Touches, len(got.Touches[0]))
		}
	})
}

func TestPlaceAcceptanceFeatureHeadings(t *testing.T) {
	body := "## Goal\nAdd default spec.\n\n## Requirements\nThe broker MUST accept feature headings.\n\n## Scope\nTouches: internal/intake/\n\n## Checklist\n- [ ] update CheckDraft"
	got, err := PlaceAcceptance(body, "`go test ./internal/intake/...` exits 0")
	if err != nil {
		t.Fatalf("PlaceAcceptance() error = %v", err)
	}
	want := body + "\n\n## Acceptance check\n\n`go test ./internal/intake/...` exits 0"
	if got != want {
		t.Fatalf("PlaceAcceptance() =\n%s\nwant:\n%s", got, want)
	}

	withDecisions := "## Goal\nAdd default spec.\n\n## Requirements\nMUST work.\n\n## Decisions\nD1: keep simple"
	got, err = PlaceAcceptance(withDecisions, "go test passes")
	if err != nil {
		t.Fatalf("PlaceAcceptance() error = %v", err)
	}
	if !strings.Contains(got, "## Requirements\nMUST work.\n\n## Acceptance check\n\ngo test passes\n\n## Decisions\nD1: keep simple") {
		t.Fatalf("misplaced Acceptance check:\n%s", got)
	}
}
