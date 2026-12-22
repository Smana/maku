// SPDX-License-Identifier: Apache-2.0

package triage

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

const validSmallBody = `## What it should be
Fix the typo in the guide.

## Files
- ` + "`docs/guide.md`" + `
- ` + "`docs/index.md`" + `

## Acceptance check
Run markdownlint and verify zero errors.
`

func TestSizeRule(t *testing.T) {
	baseCfg := &config.Config{
		MergeGuardrails: config.MergeGuardrails{
			ProtectedFiles: []string{`^CODEOWNERS$`},
		},
	}
	baseRepo := &config.Repository{
		Name: "Smana/demo",
		Classes: map[string]config.Class{
			"docs-links": {
				Live:         true,
				AllowedFiles: []string{`^docs/.*\.md$`},
				DiffShape:    "links-only",
			},
			"needs-plan": {
				AllowedFiles: []string{`^infra/.*$`},
				Requires:     []string{"plan"},
			},
			"needs-tests": {
				AllowedFiles: []string{`^pkg/.*\.go$`},
				Requires:     []string{"tests"},
			},
			"live-shapeless": {
				Live:         true,
				AllowedFiles: []string{`^cmd/.*\.go$`},
			},
			"with-protected": {
				AllowedFiles:   []string{`^app/.*$`},
				ProtectedFiles: []string{`^app/secret\.yaml$`},
			},
			"oracle-class": {
				Oracle: &config.Oracle{},
			},
		},
	}

	taskWith := func(body string, mod func(*v1alpha1.Task)) *v1alpha1.Task {
		tk := &v1alpha1.Task{
			Spec: v1alpha1.TaskSpec{
				Repository: "Smana/demo",
				Source:     v1alpha1.Source{Kind: "issue", Ref: "1"},
				Text:       body,
			},
		}
		if mod != nil {
			mod(tk)
		}
		return tk
	}

	cases := map[string]struct {
		cfg       *config.Config
		rc        *config.Repository
		task      *v1alpha1.Task
		pin       Pin
		wantSmall bool
		wantWhy   string
	}{
		"small holds": {
			cfg:       baseCfg,
			rc:        baseRepo,
			task:      taskWith(validSmallBody, nil),
			wantSmall: true,
			wantWhy:   SizeReasonSmall,
		},
		"honoured pin wins": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, nil),
			pin:     Pin{Name: "careful"},
			wantWhy: SizeReasonPinned,
		},
		"refused pin does not block": {
			cfg:       baseCfg,
			rc:        baseRepo,
			task:      taskWith(validSmallBody, nil),
			pin:       Pin{Name: "careful", Refused: "not_maintainer"},
			wantSmall: true,
			wantWhy:   SizeReasonSmall,
		},
		"schedule source": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.Source.Kind = "schedule" }),
			wantWhy: SizeReasonSource,
		},
		"routine source": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.Source.Kind = v1alpha1.SourceKindRoutine }),
			wantWhy: SizeReasonSource,
		},
		"adopt source": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.Source.Kind = "adopt" }),
			wantWhy: SizeReasonSource,
		},
		"oracle class": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.PredictedClass = "oracle-class" }),
			wantWhy: SizeReasonSource,
		},
		"findings source": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.Findings = []v1alpha1.Finding{{}} }),
			wantWhy: SizeReasonSource,
		},
		"revert class": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith(validSmallBody, func(tk *v1alpha1.Task) { tk.Spec.PredictedClass = "revert" }),
			wantWhy: SizeReasonSource,
		},
		"no files section": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Acceptance check\ngo test ./...\n", nil),
			wantWhy: SizeReasonNoFiles,
		},
		"unreadable files section": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- not backticked\n## Acceptance check\ngo test ./...\n", nil),
			wantWhy: SizeReasonNoFiles,
		},
		"too many files": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `a.md`\n- `b.md`\n- `c.md`\n- `d.md`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonTooManyFiles,
		},
		"custom maxFiles allows 4": {
			cfg: baseCfg,
			rc: &config.Repository{
				Name: "Smana/demo",
				Workflow: config.RepositoryWorkflow{
					Small: &config.RepositoryWorkflowSmall{MaxFiles: 4},
				},
			},
			task:      taskWith("## Files\n- `a.md`\n- `b.md`\n- `c.md`\n- `d.md`\n## Acceptance check\nok\n", nil),
			wantSmall: true,
			wantWhy:   SizeReasonSmall,
		},
		"missing acceptance check": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `docs/a.md`\n", nil),
			wantWhy: SizeReasonNoAcceptance,
		},
		"fence file is protected": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `.github/agent-factory.yaml`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonProtected,
		},
		"the fence file's new name is protected": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `.github/maku.yaml`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonProtected,
		},
		"skill path is protected": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `.agents/skills/foo/SKILL.md`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonProtected,
		},
		"guardrail protected file": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `CODEOWNERS`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonProtected,
		},
		"class protected file": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `app/secret.yaml`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonProtected,
		},
		"class requires plan": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `infra/net.tf`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonRequires,
		},
		"class requires tests": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `pkg/foo.go`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonRequires,
		},
		"live shapeless class earns merge by reviewer": {
			cfg:     baseCfg,
			rc:      baseRepo,
			task:    taskWith("## Files\n- `cmd/main.go`\n## Acceptance check\nok\n", nil),
			wantWhy: SizeReasonReviewerEarned,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := SizeRule(tc.cfg, tc.rc, tc.task, tc.pin)
			if got.Small != tc.wantSmall || got.Reason != tc.wantWhy {
				t.Fatalf("SizeRule() = %+v, want {Small:%v Reason:%q}", got, tc.wantSmall, tc.wantWhy)
			}
		})
	}
}
