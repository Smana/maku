// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
)

// LogCounter queries one cloud logging backend for bounded error counts over a fixed UTC window.
// Raw log samples stay strictly in rawEvidence and never enter the room finding.
type LogCounter interface {
	CountErrors(ctx context.Context, target config.TargetConfig, start, end time.Time) (count int, hasData bool, correlationID string, rawEvidence []byte, err error)
}

// MultiCloudLogCounter routes log reads to the AWS or GCP backend matching target.Cloud.
type MultiCloudLogCounter struct {
	AWS LogCounter
	GCP LogCounter
}

// CountErrors dispatches to the matching cloud backend.
func (m MultiCloudLogCounter) CountErrors(ctx context.Context, target config.TargetConfig, start, end time.Time) (int, bool, string, []byte, error) {
	switch target.Cloud {
	case config.CloudAWS:
		if m.AWS == nil {
			return 0, false, "", nil, errors.New("logs: aws log counter is not configured")
		}
		return m.AWS.CountErrors(ctx, target, start, end)
	case config.CloudGCP:
		if m.GCP == nil {
			return 0, false, "", nil, errors.New("logs: gcp log counter is not configured")
		}
		return m.GCP.CountErrors(ctx, target, start, end)
	default:
		return 0, false, "", nil, fmt.Errorf("logs: unsupported cloud %q", target.Cloud)
	}
}

// LogsEvaluator executes bounded read-only application log checks (`logs.read`) and emits a
// validated `log-summary-v1` finding.
type LogsEvaluator struct {
	Config  *config.Config
	Counter LogCounter
	Window  time.Duration
	Now     func() time.Time
}

func (e *LogsEvaluator) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// RunLogs evaluates error count over the latest complete window (default 5m) and returns a
// bounded log-summary-v1 finding plus private raw evidence.
func (e *LogsEvaluator) RunLogs(ctx context.Context, d capwire.Dispatch) (ExecuteResult, error) {
	if d.Scope.Operation != capwire.OpLogsRead {
		return ExecuteResult{}, fmt.Errorf("logs: unsupported operation %q", d.Scope.Operation)
	}
	if e.Counter == nil {
		return ExecuteResult{}, errors.New("logs: no log counter configured")
	}
	target, err := e.Config.Lookup(d.Scope.Target, d.Scope.Environment, d.MappingDigest)
	if err != nil {
		return ExecuteResult{}, err
	}
	win := e.Window
	if win <= 0 {
		win = 5 * time.Minute
	}
	end := e.now().Truncate(time.Minute)
	start := end.Add(-win)

	count, hasData, corrID, rawEv, err := e.Counter.CountErrors(ctx, target, start, end)
	if err != nil {
		return ExecuteResult{}, err
	}

	var payload any
	switch {
	case !hasData:
		payload = struct {
			Status string `json:"status"`
		}{Status: capwire.StatusNoData}
	case count > int(target.Threshold):
		payload = struct {
			Status     string `json:"status"`
			MatchCount int    `json:"matchCount"`
		}{Status: capwire.StatusErrorsDetected, MatchCount: count}
	default:
		payload = struct {
			Status     string `json:"status"`
			MatchCount int    `json:"matchCount"`
		}{Status: capwire.StatusNormal, MatchCount: count}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return ExecuteResult{}, err
	}
	finding, err := capwire.DecodeFinding(capwire.SchemaLogSummaryV1, raw, capwire.CeilingMaxResultBytes)
	if err != nil {
		return ExecuteResult{}, err
	}
	return ExecuteResult{
		Finding:       finding,
		CorrelationID: corrID,
		RawBlob:       rawEv,
	}, nil
}
