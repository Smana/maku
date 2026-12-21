// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
)

type fakeLogCounter struct {
	count   int
	hasData bool
	raw     []byte
}

func (f fakeLogCounter) CountErrors(_ context.Context, _ config.TargetConfig, _, _ time.Time) (int, bool, string, []byte, error) {
	return f.count, f.hasData, "corr-logs-1", f.raw, nil
}

func TestLogsEvaluatorBoundsOutputAndKeepsRawPrivate(t *testing.T) {
	tcfg := config.TargetConfig{
		Cloud:                config.CloudAWS,
		Environment:          capwire.EnvStaging,
		AccountOrProject:     "123456789012",
		Resource:             "/aws/eks/orders/app",
		Region:               "eu-west-1",
		Threshold:            5,
		RoleOrServiceAccount: "arn:aws:iam::123456789012:role/maku-logs-read",
	}
	cfg := &config.Config{
		ProviderID:  "aws-logs",
		Environment: capwire.EnvStaging,
		Targets:     map[string]config.TargetConfig{"orders-logs": tcfg},
	}
	eval := &LogsEvaluator{
		Config:  cfg,
		Counter: fakeLogCounter{count: 17, hasData: true, raw: []byte("SECRET_RAW_LOG_LINE_XYZ")},
		Now:     func() time.Time { return time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC) },
	}
	res, err := eval.RunLogs(t.Context(), capwire.Dispatch{
		GrantID:       "cap_1",
		OperationID:   "op_1",
		MappingDigest: tcfg.MappingDigest("orders-logs"),
		Scope: capwire.Scope{
			Target:      "orders-logs",
			Environment: capwire.EnvStaging,
			Operation:   capwire.OpLogsRead,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Finding.Status != capwire.StatusErrorsDetected || res.Finding.MatchCount != 17 {
		t.Fatalf("unexpected finding: %+v", res.Finding)
	}
	if strings.Contains(string(res.Finding.RawBytes), "SECRET_RAW_LOG_LINE_XYZ") {
		t.Fatalf("raw log leaked into finding bytes: %s", res.Finding.RawBytes)
	}
}
