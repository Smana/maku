// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/providers/reference/config"
)

// GCPMonitoringQuery is the fixed Cloud Monitoring timeSeries query emitted by the GCP adapter.
type GCPMonitoringQuery struct {
	Project        string
	ServiceAccount string
	MetricType     string
	DatabaseID     string
	StartTime      time.Time
	EndTime        time.Time
	AlignmentSecs  int
	Aligner        string
}

// GCPQueryFunc executes a single fixed Cloud Monitoring query (no pagination, no retries) after
// impersonating ServiceAccount via GKE Workload Identity Federation.
type GCPQueryFunc func(ctx context.Context, q GCPMonitoringQuery) (Sample, error)

// GCPCloudSQLReader maps a registered GCP target onto cloudsql.googleapis.com/database/network/connections.
type GCPCloudSQLReader struct {
	Query GCPQueryFunc
}

// ReadDatabaseConnections builds the fixed 60-second ALIGN_MAX query for target.Resource.
func (r GCPCloudSQLReader) ReadDatabaseConnections(ctx context.Context, target config.TargetConfig, bucket time.Time) (Sample, error) {
	if target.Cloud != config.CloudGCP {
		return Sample{}, fmt.Errorf("gcp reader: target cloud %q is not gcp", target.Cloud)
	}
	if r.Query == nil {
		return Sample{}, errors.New("gcp reader: query client not configured")
	}
	q := GCPMonitoringQuery{
		Project:        target.AccountOrProject,
		ServiceAccount: target.RoleOrServiceAccount,
		MetricType:     "cloudsql.googleapis.com/database/network/connections",
		DatabaseID:     target.AccountOrProject + ":" + target.Resource,
		StartTime:      bucket.UTC(),
		EndTime:        bucket.UTC().Add(time.Minute),
		AlignmentSecs:  60,
		Aligner:        "ALIGN_MAX",
	}
	return r.Query(ctx, q)
}
