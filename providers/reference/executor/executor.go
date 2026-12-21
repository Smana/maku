// SPDX-License-Identifier: Apache-2.0

// Package executor implements v2 isolated code-executing validation jobs (`infra.plan` and
// `integration.test`). Jobs run outside agent sandboxes against a pinned immutable commit SHA
// with a restricted security context and plan-only / staging-only IAM identity, returning only
// schema-validated summary counts to the room.
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
	"github.com/Smana/maku/providers/reference/diagnostics"
)

// JobSpec describes one isolated validation Kubernetes Job launched for a redeemed grant.
// It carries zero room, broker, or factory credentials and always pins an immutable commit SHA.
type JobSpec struct {
	OperationID                  string
	GrantID                      string
	Operation                    string
	Repository                   string
	CommitSHA                    string
	Target                       string
	Environment                  string
	RoleOrServiceAccount         string
	ActiveDeadlineSeconds        int64
	RunAsNonRoot                 bool
	ReadOnlyRootFilesystem       bool
	AllowPrivilegeEscalation     bool
	DropAllCapabilities          bool
	AutomountServiceAccountToken bool
}

// JobOutput is the bounded structured summary and private raw evidence returned by one isolated Job.
type JobOutput struct {
	SummaryJSON   []byte
	CorrelationID string
	RawEvidence   []byte
}

// Runner executes one isolated validation Job (e.g. Kubernetes batch/v1 Job in an isolated namespace).
type Runner interface {
	RunJob(ctx context.Context, spec JobSpec) (JobOutput, error)
}

// Executor validates dispatch invariants, builds hardened JobSpecs, invokes Runner, and strictly
// decodes the returned plan-summary-v1 or test-summary-v1 finding.
type Executor struct {
	Config *config.Config
	Runner Runner
	Now    func() time.Time
}

func (e *Executor) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// BuildIsolatedJobSpec validates commit pinning and environment boundaries and builds a hardened
// JobSpec for infra.plan or integration.test.
func BuildIsolatedJobSpec(d capwire.Dispatch, target config.TargetConfig, now time.Time) (JobSpec, error) {
	if d.Scope.Operation != capwire.OpInfraPlan && d.Scope.Operation != capwire.OpIntegrationTest {
		return JobSpec{}, fmt.Errorf("executor: unsupported operation %q", d.Scope.Operation)
	}
	if d.Scope.Operation == capwire.OpIntegrationTest && target.Environment == capwire.EnvProduction {
		return JobSpec{}, errors.New("executor: integration.test is denied in production")
	}
	commit := d.Inputs["commit"]
	if !capwire.ValidCommitSHA(commit) {
		return JobSpec{}, errors.New("executor: valid 40-hex commit SHA is required")
	}
	if d.Scope.Repository == "" {
		return JobSpec{}, errors.New("executor: repository is required")
	}
	deadlineSec := int64(time.Until(d.Deadline).Seconds())
	if !now.IsZero() && !d.Deadline.IsZero() {
		deadlineSec = int64(d.Deadline.Sub(now).Seconds())
	}
	if deadlineSec < 30 {
		deadlineSec = 30
	}
	if deadlineSec > 1200 {
		deadlineSec = 1200
	}
	return JobSpec{
		OperationID:                  d.OperationID,
		GrantID:                      d.GrantID,
		Operation:                    d.Scope.Operation,
		Repository:                   d.Scope.Repository,
		CommitSHA:                    commit,
		Target:                       d.Scope.Target,
		Environment:                  target.Environment,
		RoleOrServiceAccount:         target.RoleOrServiceAccount,
		ActiveDeadlineSeconds:        deadlineSec,
		RunAsNonRoot:                 true,
		ReadOnlyRootFilesystem:       true,
		AllowPrivilegeEscalation:     false,
		DropAllCapabilities:          true,
		AutomountServiceAccountToken: false,
	}, nil
}

// RunValidation executes one redeemed infra.plan or integration.test operation in an isolated job.
func (e *Executor) RunValidation(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error) {
	if e.Runner == nil {
		return diagnostics.ExecuteResult{}, errors.New("executor: no job runner configured")
	}
	target, err := e.Config.Lookup(d.Scope.Target, d.Scope.Environment, d.MappingDigest)
	if err != nil {
		return diagnostics.ExecuteResult{}, err
	}
	spec, err := BuildIsolatedJobSpec(d, target, e.now())
	if err != nil {
		return diagnostics.ExecuteResult{}, err
	}
	out, err := e.Runner.RunJob(ctx, spec)
	if err != nil {
		return diagnostics.ExecuteResult{}, err
	}
	schema := capwire.SchemaPlanSummaryV1
	if d.Scope.Operation == capwire.OpIntegrationTest {
		schema = capwire.SchemaTestSummaryV1
	}
	// Strictly validate the summary JSON; raw plan diffs or test logs stay in RawEvidence only.
	finding, err := capwire.DecodeFinding(schema, out.SummaryJSON, capwire.CeilingMaxResultBytes)
	if err != nil {
		// Fail safe: emit a bounded error finding rather than leaking raw job output.
		errStatus := capwire.StatusError
		if schema == capwire.SchemaTestSummaryV1 {
			errStatus = capwire.StatusErrored
		}
		fallback, _ := json.Marshal(struct {
			Status string `json:"status"`
		}{Status: errStatus})
		finding, err = capwire.DecodeFinding(schema, fallback, capwire.CeilingMaxResultBytes)
		if err != nil {
			return diagnostics.ExecuteResult{}, err
		}
	}
	return diagnostics.ExecuteResult{
		Finding:       finding,
		CorrelationID: out.CorrelationID,
		RawBlob:       out.RawEvidence,
	}, nil
}
