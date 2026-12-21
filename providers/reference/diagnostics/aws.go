// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/providers/reference/config"
)

// AWSCloudWatchQuery is the fixed AWS/RDS DatabaseConnections query emitted by the AWS adapter.
type AWSCloudWatchQuery struct {
	Region               string
	RoleARN              string
	Namespace            string
	MetricName           string
	DBInstanceIdentifier string
	PeriodSeconds        int
	Statistic            string
	StartTime            time.Time
	EndTime              time.Time
}

// AWSQueryFunc executes a single fixed CloudWatch GetMetricStatistics call (no pagination, no
// retries) after obtaining a short-lived EKS Pod Identity + AssumeRole session for RoleARN.
type AWSQueryFunc func(ctx context.Context, q AWSCloudWatchQuery) (Sample, error)

// AWSRDSReader maps a registered AWS target onto a fixed AWS/RDS DatabaseConnections read.
type AWSRDSReader struct {
	Query AWSQueryFunc
}

// ReadDatabaseConnections builds the fixed 60-second Maximum query for target.Resource.
func (r AWSRDSReader) ReadDatabaseConnections(ctx context.Context, target config.TargetConfig, bucket time.Time) (Sample, error) {
	if target.Cloud != config.CloudAWS {
		return Sample{}, fmt.Errorf("aws reader: target cloud %q is not aws", target.Cloud)
	}
	if r.Query == nil {
		return Sample{}, errors.New("aws reader: query client not configured")
	}
	q := AWSCloudWatchQuery{
		Region:               target.Region,
		RoleARN:              target.RoleOrServiceAccount,
		Namespace:            "AWS/RDS",
		MetricName:           "DatabaseConnections",
		DBInstanceIdentifier: target.Resource,
		PeriodSeconds:        60,
		Statistic:            "Maximum",
		StartTime:            bucket.UTC(),
		EndTime:              bucket.UTC().Add(time.Minute),
	}
	return r.Query(ctx, q)
}
