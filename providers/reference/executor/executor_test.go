// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
)

type fakeJobRunner struct {
	got JobSpec
	out JobOutput
}

func (f *fakeJobRunner) RunJob(_ context.Context, spec JobSpec) (JobOutput, error) {
	f.got = spec
	return f.out, nil
}

func TestIsolatedValidationExecutorInfraPlanAndTest(t *testing.T) {
	now := time.Date(2026, 12, 21, 16, 0, 0, 0, time.UTC)
	commit := strings.Repeat("a", 40)
	tcfg := config.TargetConfig{
		Cloud:                config.CloudAWS,
		Environment:          capwire.EnvStaging,
		AccountOrProject:     "123456789012",
		Resource:             "terraform/orders",
		Region:               "eu-west-1",
		RoleOrServiceAccount: "arn:aws:iam::123456789012:role/maku-tf-plan-only",
	}
	cfg := &config.Config{
		ProviderID:  "tf-exec",
		Environment: capwire.EnvStaging,
		Targets:     map[string]config.TargetConfig{"orders-tf": tcfg},
	}

	runner := &fakeJobRunner{
		out: JobOutput{
			SummaryJSON:   []byte(`{"status":"changes_planned","add":3,"change":1,"destroy":0}`),
			CorrelationID: "job-tf-1",
			RawEvidence:   []byte("RAW_TERRAFORM_SECRET_VALUE_999"),
		},
	}
	exec := &Executor{Config: cfg, Runner: runner, Now: func() time.Time { return now }}

	// Missing commit SHA fails closed.
	if _, err := exec.RunValidation(t.Context(), capwire.Dispatch{
		GrantID:       "cap_1",
		OperationID:   "op_1",
		MappingDigest: tcfg.MappingDigest("orders-tf"),
		Deadline:      now.Add(5 * time.Minute),
		Scope: capwire.Scope{
			Repository:  "acme/infra",
			Target:      "orders-tf",
			Environment: capwire.EnvStaging,
			Operation:   capwire.OpInfraPlan,
		},
	}); err == nil {
		t.Fatal("expected error when commit SHA is missing")
	}

	// Valid infra.plan runs hardened job spec and strips raw Terraform output.
	res, err := exec.RunValidation(t.Context(), capwire.Dispatch{
		GrantID:       "cap_1",
		OperationID:   "op_1",
		MappingDigest: tcfg.MappingDigest("orders-tf"),
		Deadline:      now.Add(5 * time.Minute),
		Inputs:        map[string]string{"commit": commit},
		Scope: capwire.Scope{
			Repository:  "acme/infra",
			Target:      "orders-tf",
			Environment: capwire.EnvStaging,
			Operation:   capwire.OpInfraPlan,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !runner.got.RunAsNonRoot || !runner.got.ReadOnlyRootFilesystem || runner.got.AllowPrivilegeEscalation || !runner.got.DropAllCapabilities || runner.got.AutomountServiceAccountToken {
		t.Fatalf("insecure job spec: %+v", runner.got)
	}
	if runner.got.CommitSHA != commit {
		t.Fatalf("commit = %q, want %q", runner.got.CommitSHA, commit)
	}
	if res.Finding.Status != capwire.StatusChangesPlanned || res.Finding.Add != 3 || res.Finding.Change != 1 {
		t.Fatalf("unexpected finding: %+v", res.Finding)
	}
	if strings.Contains(string(res.Finding.RawBytes), "RAW_TERRAFORM_SECRET_VALUE_999") {
		t.Fatalf("raw Terraform evidence leaked into finding")
	}

	// integration.test in production is refused even at the executor boundary.
	prodTarget := tcfg
	prodTarget.Environment = capwire.EnvProduction
	if _, err := BuildIsolatedJobSpec(capwire.Dispatch{
		OperationID: "op_2",
		Deadline:    now.Add(5 * time.Minute),
		Inputs:      map[string]string{"commit": commit},
		Scope:       capwire.Scope{Repository: "acme/infra", Target: "orders-tf", Environment: capwire.EnvProduction, Operation: capwire.OpIntegrationTest},
	}, prodTarget, now); err == nil {
		t.Fatal("expected production integration.test to be denied")
	}
}
