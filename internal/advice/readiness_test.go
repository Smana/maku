// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckFilesAndCheckReadiness(t *testing.T) {
	allMissing := ReadinessInput{Repository: "acme/web"}
	allPresent := ReadinessInput{
		Repository:                 "acme/web",
		HasAgentsMD:                true,
		HasDeclaredChecks:          true,
		HasAcceptanceIssueTemplate: true,
	}

	got := CheckFiles(allMissing)
	wantIDs := []string{ReadinessNoAgentsMD, ReadinessNoDeclaredChecks, ReadinessNoAcceptanceTemplate}
	var gotIDs []string
	for _, f := range got {
		gotIDs = append(gotIDs, f.ID)
		if f.Title == "" || !plain(f.Title) {
			t.Errorf("%s: title %q is not plain text", f.ID, f.Title)
		}
		if f.Detail == "" || !plain(f.Detail) {
			t.Errorf("%s: detail %q is not plain text", f.ID, f.Detail)
		}
		if !strings.HasPrefix(f.Source, "https://maku.build/docs/use/") {
			t.Errorf("%s: source %q does not say how to do it", f.ID, f.Source)
		}
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("CheckFiles(all missing) ids = %v, want %v", gotIDs, wantIDs)
	}

	if got := CheckFiles(allPresent); got != nil {
		t.Fatalf("CheckFiles(all present) = %+v, want nil", got)
	}

	// CheckFiles runs regardless of finished task count (shared with maku repo check).
	withTasks := allMissing
	withTasks.FinishedTasks = 3
	if got := CheckFiles(withTasks); len(got) != 3 {
		t.Fatalf("CheckFiles(FinishedTasks=3) = %d findings, want 3", len(got))
	}

	// CheckReadiness is day-one only: gated on FinishedTasks == 0.
	if got := CheckReadiness(withTasks); got != nil {
		t.Fatalf("CheckReadiness(FinishedTasks=3) = %+v, want nil", got)
	}
	if got := CheckReadiness(allMissing); len(got) != 3 {
		t.Fatalf("CheckReadiness(FinishedTasks=0) = %d findings, want 3", len(got))
	}
	if got := CheckReadiness(allPresent); got != nil {
		t.Fatalf("CheckReadiness(all present) = %+v, want nil", got)
	}

	// Single missing file returns only that finding.
	onlyChecks := allPresent
	onlyChecks.HasDeclaredChecks = false
	if got := CheckReadiness(onlyChecks); len(got) != 1 || got[0].ID != ReadinessNoDeclaredChecks {
		t.Fatalf("onlyChecks = %+v, want single %s", got, ReadinessNoDeclaredChecks)
	}
}

func TestTemplateHasAcceptanceCheck(t *testing.T) {
	cases := map[string]struct {
		content string
		want    bool
	}{
		"markdown heading acceptance check": {
			content: "---\nname: Task\n---\n\n## What to change\n\n## Acceptance check\nA command that must pass.\n",
			want:    true,
		},
		"markdown heading acceptance criteria": {
			content: "# Feature\n\n### Acceptance Criteria\n- passes tests\n",
			want:    true,
		},
		"markdown inline prompt": {
			content: "Describe the task.\n\n**Acceptance check:** go test ./...\n",
			want:    true,
		},
		"markdown checkbox": {
			content: "## Checklist\n- [ ] Acceptance check included\n",
			want:    true,
		},
		"markdown plain acceptance checkbox": {
			content: "## Checklist\n- [ ] Acceptance check\n",
			want:    true,
		},
		"yaml form by id": {
			content: "name: Task\nbody:\n  - type: textarea\n    id: acceptance_check\n    attributes:\n      label: How to verify\n",
			want:    true,
		},
		"yaml form by label": {
			content: "name: Task\nbody:\n  - type: textarea\n    id: verify\n    attributes:\n      label: Acceptance check (command that must pass)\n",
			want:    true,
		},
		"yaml form checkbox option": {
			content: "name: Task\nbody:\n  - type: checkboxes\n    id: ready\n    attributes:\n      label: Ready\n      options:\n        - label: Acceptance criteria stated\n",
			want:    true,
		},
		"yaml form bare acceptance label": {
			content: "name: Task\nbody:\n  - type: textarea\n    id: acc\n    attributes:\n      label: Acceptance\n",
			want:    true,
		},
		"windows line endings": {
			content: "name: Task\r\n## Acceptance check\r\n",
			want:    true,
		},
		"empty": {
			content: "",
			want:    false,
		},
		"config.yml": {
			content: "blank_issues_enabled: true\ncontact_links:\n  - name: Discussions\n    url: https://example.com\n",
			want:    false,
		},
		"bug template without acceptance": {
			content: "name: Bug\nbody:\n  - type: textarea\n    id: what\n    attributes:\n      label: What happened?\n",
			want:    false,
		},
		"unrelated prose mentioning acceptance": {
			content: "name: Question\nbody:\n  - type: markdown\n    attributes:\n      value: Thank you for your acceptance of the code of conduct.\n",
			want:    false,
		},
		"unrelated label mentioning acceptance of license": {
			content: "name: CLA\nbody:\n  - type: checkboxes\n    id: cla\n    attributes:\n      label: Acceptance of the license\n",
			want:    false,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := TemplateHasAcceptanceCheck(tc.content); got != tc.want {
				t.Errorf("TemplateHasAcceptanceCheck = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsIssueTemplateFile(t *testing.T) {
	cases := map[string]bool{
		"task.md":                       true,
		"feature.yaml":                  true,
		"bug.YML":                       true,
		".github/ISSUE_TEMPLATE/bug.md": true,
		"config.yml":                    false,
		"config.yaml":                   false,
		"CONFIG.YML":                    false,
		"README.txt":                    false,
		"":                              false,
	}
	for name, want := range cases {
		if got := IsIssueTemplateFile(name); got != want {
			t.Errorf("IsIssueTemplateFile(%q) = %v, want %v", name, got, want)
		}
	}
}
