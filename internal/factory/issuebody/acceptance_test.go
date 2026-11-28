// SPDX-License-Identifier: Apache-2.0

package issuebody

import (
	"strings"
	"testing"
)

func TestPlaceAcceptanceAfterDefaultSpecSections(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantAfter string
		wantBef   string
	}{
		{
			name:      "after Requirements",
			body:      "## Goal\nAdd CSV export.\n\n## Requirements\nExport UTF-8 CSV.",
			wantAfter: "## Requirements\nExport UTF-8 CSV.\n\n## Acceptance check\n\ngo test ./...",
		},
		{
			name:      "after Scope and before Decisions",
			body:      "## Goal\nAdd CSV export.\n\n## Requirements\nExport UTF-8 CSV.\n\n## Scope\nTouches: internal/export/\n\n## Decisions\nD1: UTF-8 only",
			wantAfter: "## Scope\nTouches: internal/export/\n\n## Acceptance check\n\ngo test ./...",
			wantBef:   "## Acceptance check\n\ngo test ./...\n\n## Decisions\nD1: UTF-8 only",
		},
		{
			name:      "after Checklist when both Scope and Checklist exist",
			body:      "## Goal\nAdd CSV export.\n\n## Requirements\nExport UTF-8 CSV.\n\n## Scope\nTouches: internal/export/\n\n## Checklist\n- [ ] write encoder",
			wantAfter: "## Checklist\n- [ ] write encoder\n\n## Acceptance check\n\ngo test ./...",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlaceAcceptance(tc.body, "go test ./...")
			if err != nil {
				t.Fatalf("PlaceAcceptance: %v", err)
			}
			if !strings.Contains(got, tc.wantAfter) {
				t.Errorf("got:\n%s\nwant substring:\n%s", got, tc.wantAfter)
			}
			if tc.wantBef != "" && !strings.Contains(got, tc.wantBef) {
				t.Errorf("got:\n%s\nwant substring:\n%s", got, tc.wantBef)
			}
		})
	}
}
