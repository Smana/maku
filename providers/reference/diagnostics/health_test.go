// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
)

func TestHealth(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 7, 12, 0, time.UTC)
	wantBucket := time.Date(2026, 12, 21, 14, 6, 0, 0, time.UTC)

	if got := PreviousCompleteMinute(now); !got.Equal(wantBucket) {
		t.Fatalf("PreviousCompleteMinute = %v, want %v", got, wantBucket)
	}

	cases := map[string]struct {
		sample Sample
		want   string
	}{
		"at limit 80 is normal": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket, Maximum: 80, Complete: true},
			want:   capwire.StatusNormal,
		},
		"above limit 81 is above_threshold": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket, Maximum: 81, Complete: true},
			want:   capwire.StatusAboveThreshold,
		},
		"partial bucket yields no_data": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket, Maximum: 10, Complete: false},
			want:   capwire.StatusNoData,
		},
		"stale bucket yields no_data": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket.Add(-time.Minute), Maximum: 10, Complete: true},
			want:   capwire.StatusNoData,
		},
		"wrong resource yields no_data": {
			sample: Sample{AccountOrProject: "123", Resource: "other-db", Minute: wantBucket, Maximum: 10, Complete: true},
			want:   capwire.StatusNoData,
		},
		"wrong account yields no_data": {
			sample: Sample{AccountOrProject: "999", Resource: "payments-db", Minute: wantBucket, Maximum: 10, Complete: true},
			want:   capwire.StatusNoData,
		},
		"NaN yields no_data": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket, Maximum: math.NaN(), Complete: true},
			want:   capwire.StatusNoData,
		},
		"Inf yields no_data": {
			sample: Sample{AccountOrProject: "123", Resource: "payments-db", Minute: wantBucket, Maximum: math.Inf(1), Complete: true},
			want:   capwire.StatusNoData,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := Evaluate(tc.sample, "123", "payments-db", 80, now)
			if f.Status != tc.want {
				t.Fatalf("Status = %q, want %q", f.Status, tc.want)
			}
			if len(f.RawBytes) > 256 {
				t.Fatalf("finding exceeds 256 bytes: %d", len(f.RawBytes))
			}
			if strings.Contains(string(f.RawBytes), "payments-db") || strings.Contains(string(f.RawBytes), "123") {
				t.Fatalf("finding leaked resource identifier: %s", string(f.RawBytes))
			}
		})
	}
}

func TestHealthExecutorAWSAndGCP(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 7, 12, 0, time.UTC)
	bucket := PreviousCompleteMinute(now)

	cfg, err := config.Parse([]byte(`
providerID: cloud-prod
environment: production
targets:
  payments-aws:
    cloud: aws
    environment: production
    accountOrProject: "123456789012"
    resource: payments-rds-prod
    region: eu-west-1
    threshold: 80
    roleOrServiceAccount: arn:aws:iam::123456789012:role/maku-ro
  payments-gcp:
    cloud: gcp
    environment: production
    accountOrProject: prod-payments
    resource: payments-sql-prod
    region: europe-west1
    threshold: 50
    roleOrServiceAccount: maku-ro@prod-payments.iam.gserviceaccount.com
`))
	if err != nil {
		t.Fatal(err)
	}

	var awsCalls, gcpCalls int
	exec := &HealthExecutor{
		Targets: cfg,
		Now:     func() time.Time { return now },
		AWS: AWSRDSReader{Query: func(_ context.Context, q AWSCloudWatchQuery) (Sample, error) {
			awsCalls++
			if q.Namespace != "AWS/RDS" || q.MetricName != "DatabaseConnections" || q.DBInstanceIdentifier != "payments-rds-prod" {
				t.Fatalf("unexpected AWS query: %+v", q)
			}
			return Sample{AccountOrProject: "123456789012", Resource: q.DBInstanceIdentifier, Minute: bucket, Maximum: 95, Complete: true, CorrelationID: "aws-req-1"}, nil
		}},
		GCP: GCPCloudSQLReader{Query: func(_ context.Context, q GCPMonitoringQuery) (Sample, error) {
			gcpCalls++
			if q.MetricType != "cloudsql.googleapis.com/database/network/connections" || q.DatabaseID != "prod-payments:payments-sql-prod" {
				t.Fatalf("unexpected GCP query: %+v", q)
			}
			return Sample{AccountOrProject: q.Project, Resource: "payments-sql-prod", Minute: bucket, Maximum: 32, Complete: true, CorrelationID: "gcp-req-1"}, nil
		}},
	}

	// AWS read
	awsRes, err := exec.RunHealth(t.Context(), capwire.Dispatch{
		Scope:         capwire.Scope{Target: "payments-aws", Environment: capwire.EnvProduction, Operation: capwire.OpDatabaseHealth},
		MappingDigest: cfg.Targets["payments-aws"].MappingDigest("payments-aws"),
	})
	if err != nil || awsRes.Finding.Status != capwire.StatusAboveThreshold || awsCalls != 1 {
		t.Fatalf("aws result = (%+v, %v), calls=%d", awsRes, err, awsCalls)
	}

	// GCP read
	gcpRes, err := exec.RunHealth(t.Context(), capwire.Dispatch{
		Scope:         capwire.Scope{Target: "payments-gcp", Environment: capwire.EnvProduction, Operation: capwire.OpDatabaseHealth},
		MappingDigest: cfg.Targets["payments-gcp"].MappingDigest("payments-gcp"),
	})
	if err != nil || gcpRes.Finding.Status != capwire.StatusNormal || gcpCalls != 1 {
		t.Fatalf("gcp result = (%+v, %v), calls=%d", gcpRes, err, gcpCalls)
	}

	// Unregistered target makes zero cloud calls.
	if _, err := exec.RunHealth(t.Context(), capwire.Dispatch{
		Scope: capwire.Scope{Target: "unknown-db", Environment: capwire.EnvProduction, Operation: capwire.OpDatabaseHealth},
	}); err == nil || awsCalls != 1 || gcpCalls != 1 {
		t.Fatalf("unknown target err=%v aws=%d gcp=%d", err, awsCalls, gcpCalls)
	}
}
