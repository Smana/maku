// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
)

func TestDecideRecordedPolicy(t *testing.T) {
	docDiff := forge.Diff{
		Base:  map[string]string{"docs/a.md": "[x](old.md)"},
		Head:  map[string]string{"docs/a.md": "[x](new.md)"},
		Files: []forge.FileStat{{Path: "docs/a.md", Status: "modified", Additions: 1, Deletions: 1}},
	}
	externalDiff := forge.Diff{
		Base:  map[string]string{"docs/a.md": "[x](https://example.com/old)"},
		Head:  map[string]string{"docs/a.md": "[x](https://example.com/new)"},
		Files: docDiff.Files,
	}
	bumpDiff := forge.Diff{
		Base:  map[string]string{"a.yaml": "version: 1.0.0\n"},
		Head:  map[string]string{"a.yaml": "version: 1.0.1\n"},
		Files: []forge.FileStat{{Path: "a.yaml", Status: "modified", Additions: 1, Deletions: 1}},
	}
	provenBump := &config.Class{Live: true, DiffShape: "semver-patch", ModifyOnly: true,
		Proof: &config.Proof{Kind: "rendered", Check: "p", Workflow: ".github/workflows/p.yaml", Allow: "versions"}}
	for name, tc := range map[string]struct {
		rows        decision.Rows
		diff        forge.Diff
		checks      forge.Checks
		class       string
		cl          *config.Class
		wantVerdict string
		wantReason  string
	}{
		"a recorded proof that held stands": {
			rows: decision.Rows{Proof: "ok"}, diff: bumpDiff, class: "deps-patch", cl: provenBump,
			wantVerdict: "arm", wantReason: "",
		},
		"a recorded proof that refused stands": {
			rows: decision.Rows{Proof: "proof_fields"}, diff: bumpDiff, class: "deps-patch", cl: provenBump,
			wantVerdict: "human", wantReason: "proof_fields",
		},
		"a decision made before the proof has none": {
			diff: bumpDiff, class: "deps-patch", cl: provenBump,
			checks:      forge.Checks{Runs: []forge.Check{{Name: "p", State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp}}},
			wantVerdict: "human", wantReason: "proof_unreadable",
		},
		"nil class is unarmed": {
			diff: docDiff, class: "docs", cl: nil,
			wantVerdict: "human", wantReason: "no_policy_matched",
		},
		"disabled class is unarmed": {
			diff: docDiff, class: "docs", cl: &config.Class{},
			wantVerdict: "human", wantReason: "no_policy_matched",
		},
		"shadow class would arm": {
			diff: docDiff, class: "docs", cl: &config.Class{Shadow: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "shadow", wantReason: "shadow_would_arm",
		},
		"live class arms": {
			diff: docDiff, class: "docs", cl: &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "arm", wantReason: "",
		},
		"recorded paused holds live class": {
			rows: decision.Rows{Paused: true, Gated: true},
			diff: docDiff, class: "docs", cl: &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "human", wantReason: "class_paused",
		},
		"recorded capped holds live class": {
			rows: decision.Rows{Capped: true, Gated: true},
			diff: docDiff, class: "docs", cl: &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "human", wantReason: "auto_merge_cap",
		},
		"protectedFiles refuses": {
			diff: docDiff, class: "docs",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}, ProtectedFiles: []string{"^docs/a\\.md$"}},
			wantVerdict: "human", wantReason: "file_protected",
		},
		"requiresApproval in live class asks human": {
			diff: docDiff, class: "docs",
			cl: &config.Class{
				Live:             true,
				AllowedFiles:     []string{"^docs/.*$"},
				RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: []string{"^docs/a\\.md$"}}},
			},
			wantVerdict: "human", wantReason: "approval_required",
		},
		"requiresApproval in shadow class records shadow_would_require_approval": {
			diff: docDiff, class: "docs",
			cl: &config.Class{
				Shadow:           true,
				AllowedFiles:     []string{"^docs/.*$"},
				RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: []string{"^docs/a\\.md$"}}},
			},
			wantVerdict: "shadow", wantReason: "shadow_would_require_approval",
		},
		"built-in shape applied for docs-links": {
			diff: docDiff, class: "docs-links",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "arm", wantReason: "",
		},
		"an external link no reviewer read": {
			rows: decision.Rows{Reviewer: "none"},
			diff: externalDiff, class: "docs-links",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "human", wantReason: "reviewer_verdict_missing",
		},
		"an external link no reviewer read, paused": {
			rows: decision.Rows{Reviewer: "none", Paused: true, Gated: true},
			diff: externalDiff, class: "docs-links",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "human", wantReason: "reviewer_verdict_missing",
		},
		"an external link a reviewer read": {
			rows: decision.Rows{Reviewer: "glm-5.3"},
			diff: externalDiff, class: "docs-links",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "arm", wantReason: "",
		},
		"a relative link no reviewer read": {
			rows: decision.Rows{Reviewer: "none"},
			diff: docDiff, class: "docs-links",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "arm", wantReason: "",
		},
		"prose no reviewer read": {
			rows: decision.Rows{Reviewer: "none"},
			diff: docDiff, class: "docs", cl: &config.Class{Shadow: true, AllowedFiles: []string{"^docs/.*$"}},
			wantVerdict: "human", wantReason: "reviewer_verdict_missing",
		},
		"a refusal before the reviewer's": {
			rows: decision.Rows{Reviewer: "none"},
			diff: docDiff, class: "docs", cl: &config.Class{Live: true, AllowedFiles: []string{"^guides/.*$"}},
			wantVerdict: "human", wantReason: "file_not_allowed",
		},
		"holdout check red refuses": {
			diff:        docDiff,
			checks:      forge.Checks{Runs: []forge.Check{{Name: "verify", State: "FAILURE", Conclusion: "FAILURE", App: forge.ActionsApp}}},
			class:       "docs",
			cl:          &config.Class{Live: true, AllowedFiles: []string{"^docs/.*$"}, HoldoutChecks: []string{"verify"}},
			wantVerdict: "human", wantReason: "holdout_red",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecideRecordedPolicy(tc.rows, tc.diff, tc.checks, tc.class, tc.cl)
			if got.Verdict != tc.wantVerdict || got.Reason != tc.wantReason {
				t.Fatalf("DecideRecordedPolicy = (%q, %q), want (%q, %q)", got.Verdict, got.Reason, tc.wantVerdict, tc.wantReason)
			}
		})
	}
}
