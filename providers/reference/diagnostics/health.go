// SPDX-License-Identifier: Apache-2.0

// Package diagnostics implements fixed, bounded read-only cloud diagnostics for AWS RDS and
// Google Cloud SQL. Raw samples stay private; only strict health-status-v1 findings are emitted.
package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
)

// Sample is one minute-level metric observation returned by a cloud metric reader.
type Sample struct {
	AccountOrProject string
	Resource         string
	Minute           time.Time
	Maximum          float64
	Complete         bool
	CorrelationID    string
}

// MetricReader fetches the previous complete UTC minute's maximum connection count for one
// registered target using a fixed, non-arbitrary query.
type MetricReader interface {
	ReadDatabaseConnections(ctx context.Context, target config.TargetConfig, bucket time.Time) (Sample, error)
}

// PreviousCompleteMinute returns the start of the latest complete UTC minute before now.
// For example, 14:07:12Z yields 14:06:00Z.
func PreviousCompleteMinute(now time.Time) time.Time {
	return now.UTC().Truncate(time.Minute).Add(-time.Minute)
}

// Evaluate turns one Sample into a strict health-status-v1 Finding. Missing, partial, stale,
// non-finite, wrong-account, or wrong-resource samples always yield no_data (never normal).
func Evaluate(sample Sample, wantAccount, wantResource string, threshold float64, now time.Time) capwire.Finding {
	wantBucket := PreviousCompleteMinute(now)
	status := capwire.StatusNoData

	valid := sample.Complete &&
		sample.Resource == wantResource &&
		(wantAccount == "" || sample.AccountOrProject == wantAccount) &&
		sample.Minute.UTC().Equal(wantBucket) &&
		!math.IsNaN(sample.Maximum) &&
		!math.IsInf(sample.Maximum, 0) &&
		sample.Maximum >= 0

	if valid {
		if sample.Maximum > threshold {
			status = capwire.StatusAboveThreshold
		} else {
			status = capwire.StatusNormal
		}
	}

	raw := []byte(fmt.Sprintf(`{"status":%q}`, status))
	f, err := capwire.DecodeFinding(capwire.SchemaHealthStatusV1, raw, capwire.DefaultMaxResultBytes)
	if err != nil {
		panic(fmt.Sprintf("diagnostics: encoded invalid finding: %v", err))
	}
	return f
}

// HealthExecutor runs database.health diagnostics against registered AWS and GCP targets.
type HealthExecutor struct {
	Targets *config.Config
	AWS     MetricReader
	GCP     MetricReader
	Now     func() time.Time
}

func (e *HealthExecutor) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// ExecuteResult bundles the validated finding, correlation ID, and private raw sample for
// isolated storage in the provider's expiring evidence store.
type ExecuteResult struct {
	Finding       capwire.Finding
	CorrelationID string
	RawEvidence   Sample
	RawBlob       []byte
}

// RunHealth verifies target isolation and executes the single-call fixed database.health read.
func (e *HealthExecutor) RunHealth(ctx context.Context, d capwire.Dispatch) (ExecuteResult, error) {
	if d.Scope.Operation != capwire.OpDatabaseHealth {
		return ExecuteResult{}, fmt.Errorf("diagnostics: unsupported operation %q", d.Scope.Operation)
	}
	if len(d.Inputs) > 0 {
		return ExecuteResult{}, errors.New("diagnostics: database.health accepts no user arguments")
	}
	target, err := e.Targets.Lookup(d.Scope.Target, d.Scope.Environment, d.MappingDigest)
	if err != nil {
		return ExecuteResult{}, err
	}

	var reader MetricReader
	switch target.Cloud {
	case config.CloudAWS:
		reader = e.AWS
	case config.CloudGCP:
		reader = e.GCP
	default:
		return ExecuteResult{}, fmt.Errorf("diagnostics: unsupported cloud %q", target.Cloud)
	}
	if reader == nil {
		return ExecuteResult{}, fmt.Errorf("diagnostics: %s reader is not configured", target.Cloud)
	}

	now := e.now()
	bucket := PreviousCompleteMinute(now)
	sample, err := reader.ReadDatabaseConnections(ctx, target, bucket)
	if err != nil {
		return ExecuteResult{}, err
	}
	finding := Evaluate(sample, target.AccountOrProject, target.Resource, target.Threshold, now)
	return ExecuteResult{
		Finding:       finding,
		CorrelationID: sample.CorrelationID,
		RawEvidence:   sample,
	}, nil
}
