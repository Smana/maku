// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestApprovalReuseValid(t *testing.T) {
	raw := strings.Replace(good, "      revertWindow: 168h", `      revertWindow: 168h
      approveToMerge: true
      approvalReuse:
        sameFiles: true
        ciFixPaths: ['^go\.sum$', '_test\.go$', '^web/package-lock\.json$']
        maxLines: 40
        maxPushes: 2`, 1)
	c, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse valid approvalReuse: %v", err)
	}
	ar := c.RepositoryFor("Smana/cloud-native-ref").Merge.ApprovalReuse
	if ar == nil {
		t.Fatal("ApprovalReuse is nil")
	}
	if !ar.SameFiles || len(ar.CIFixPaths) != 3 || ar.MaxLines != 40 || ar.MaxPushes != 2 {
		t.Fatalf("ApprovalReuse = %+v", ar)
	}
}

func TestApprovalReuseValidation(t *testing.T) {
	cases := map[string]struct {
		approveToMerge bool
		block          string
		wantErr        string
	}{
		"without approveToMerge": {
			approveToMerge: false,
			block: `      approvalReuse:
        sameFiles: true
        maxLines: 40
        maxPushes: 2`,
			wantErr: "merge.approvalReuse requires merge.approveToMerge",
		},
		"no rule set": {
			approveToMerge: true,
			block: `      approvalReuse:
        maxLines: 40
        maxPushes: 2`,
			wantErr: "merge.approvalReuse needs sameFiles: true or at least one ciFixPaths pattern",
		},
		"maxLines zero": {
			approveToMerge: true,
			block: `      approvalReuse:
        sameFiles: true
        maxLines: 0
        maxPushes: 2`,
			wantErr: "merge.approvalReuse.maxLines must be 1..400",
		},
		"maxLines over 400": {
			approveToMerge: true,
			block: `      approvalReuse:
        sameFiles: true
        maxLines: 401
        maxPushes: 2`,
			wantErr: "merge.approvalReuse.maxLines must be 1..400",
		},
		"maxPushes zero": {
			approveToMerge: true,
			block: `      approvalReuse:
        sameFiles: true
        maxLines: 40
        maxPushes: 0`,
			wantErr: "merge.approvalReuse.maxPushes must be 1..5",
		},
		"maxPushes over 5": {
			approveToMerge: true,
			block: `      approvalReuse:
        sameFiles: true
        maxLines: 40
        maxPushes: 6`,
			wantErr: "merge.approvalReuse.maxPushes must be 1..5",
		},
		"invalid regex": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['[']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "not a regular expression",
		},
		"matches policy.yml": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['\.yml$']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
		"matches agent-factory.yaml": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['^\.github/agent-factory\.yaml$']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
		"matches maku.yaml": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['^\.github/maku\.yaml$']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
		"matches a note under .github/maku": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['^\.github/maku/']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
		"matches workflows": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['^\.github/workflows/']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
		"matches skills": {
			approveToMerge: true,
			block: `      approvalReuse:
        ciFixPaths: ['SKILL\.md$']
        maxLines: 40
        maxPushes: 2`,
			wantErr: "matches a gate path",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inject := "      revertWindow: 168h\n"
			if tc.approveToMerge {
				inject += "      approveToMerge: true\n"
			}
			inject += tc.block
			raw := strings.Replace(good, "      revertWindow: 168h", inject, 1)
			_, err := Parse([]byte(raw))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Parse err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}
