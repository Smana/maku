// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestJobProtocolLeaseAndOutputExport(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	proto := &JobProtocol{
		Secret: []byte("0123456789abcdef0123456789abcdef"),
		Now:    func() time.Time { return now },
	}
	spec := validSandboxSpec()

	lease, err := proto.IssueLease(spec, 10*time.Minute)
	if err != nil {
		t.Fatalf("IssueLease: %v", err)
	}

	raw, _ := json.Marshal(JobOutput{
		JobID:      spec.JobID,
		Repository: spec.Repository,
		BaseCommit: spec.BaseCommit,
		Kind:       KindPrompt,
		Summary:    "Add chart schema check",
		Files: []FileChange{
			{Path: ".maku/learning/prompts/charts.md", Content: "## Verify\n- Run task chart:check\n"},
		},
	})
	b, err := proto.AcceptOutput(t.Context(), lease, raw, spec, "public", spec.ExperimentPolicy, "ep-1", []string{"les_1"})
	if err != nil {
		t.Fatalf("AcceptOutput: %v", err)
	}
	if b.ContentSHA == "" || b.ID != spec.JobID {
		t.Fatalf("unexpected bundle: %+v", b)
	}

	// Tampered branch/repo in lease fails closed.
	if err := proto.VerifyLease(lease, spec.JobID, "Other/repo", spec.CandidateBranch); !errors.Is(err, ErrLeaseScopeRefused) {
		t.Fatalf("wrong repo: got %v, want ErrLeaseScopeRefused", err)
	}

	// Expired lease fails closed.
	now = now.Add(16 * time.Minute)
	if _, err := proto.AcceptOutput(t.Context(), lease, raw, spec, "public", spec.ExperimentPolicy, "ep-1", []string{"les_1"}); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("expired lease: got %v, want ErrLeaseInvalid", err)
	}

	// Output trying to touch frozen path fails closed even with fresh lease.
	now = time.Date(2026, 11, 29, 12, 1, 0, 0, time.UTC)
	badRaw, _ := json.Marshal(JobOutput{
		JobID:      spec.JobID,
		Repository: spec.Repository,
		BaseCommit: spec.BaseCommit,
		Kind:       KindPrompt,
		Files:      []FileChange{{Path: ".github/agent-factory/steering/default.md", Content: "pwn"}},
	})
	if _, err := proto.AcceptOutput(t.Context(), lease, badRaw, spec, "public", spec.ExperimentPolicy, "ep-1", []string{"les_1"}); !errors.Is(err, ErrFrozenPathRefused) {
		t.Fatalf("frozen path output: got %v, want ErrFrozenPathRefused", err)
	}
}
