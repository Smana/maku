// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/Smana/maku/providers/reference/config"
)

// AWSLiveBackend executes fixed, single-call AWS CloudWatch and CloudWatch Logs reads using
// short-lived STS AssumeRole sessions (backed by EKS Pod Identity in-cluster).
type AWSLiveBackend struct {
	// BaseConfig optionally supplies a pre-built AWS config (e.g. for tests). When nil,
	// awsconfig.LoadDefaultConfig is used (which picks up EKS Pod Identity automatically).
	BaseConfig *aws.Config
	// HTTPClient optionally overrides the SDK HTTP client.
	HTTPClient *http.Client
	// STSEndpoint, CloudWatchEndpoint, and LogsEndpoint optionally override service endpoints
	// for offline testing.
	STSEndpoint        string
	CloudWatchEndpoint string
	LogsEndpoint       string
	// SkipAssumeRole bypasses STS AssumeRole (for unit tests with static credentials).
	SkipAssumeRole bool
}

func (b *AWSLiveBackend) roleConfig(ctx context.Context, region, roleARN string) (aws.Config, error) {
	var base aws.Config
	if b.BaseConfig != nil {
		base = b.BaseConfig.Copy()
		if region != "" {
			base.Region = region
		}
	} else {
		// Do not pass b.HTTPClient (typically httpx.New, which blocks 169.254.0.0/16) into
		// LoadDefaultConfig: EKS Pod Identity serves pod credentials on 169.254.170.23.
		// Outbound AWS API calls (STS, CloudWatch, CloudWatch Logs) still use b.HTTPClient below.
		opts := []func(*awsconfig.LoadOptions) error{
			awsconfig.WithRetryer(func() aws.Retryer { return aws.NopRetryer{} }),
		}
		if region != "" {
			opts = append(opts, awsconfig.WithRegion(region))
		}
		loaded, err := awsconfig.LoadDefaultConfig(ctx, opts...)
		if err != nil {
			return aws.Config{}, fmt.Errorf("aws: load default config: %w", err)
		}
		base = loaded
	}
	base.Retryer = func() aws.Retryer { return aws.NopRetryer{} }
	if b.SkipAssumeRole || roleARN == "" {
		if b.HTTPClient != nil {
			base.HTTPClient = b.HTTPClient
		}
		return base, nil
	}
	stsClient := sts.NewFromConfig(base, func(o *sts.Options) {
		if b.HTTPClient != nil {
			o.HTTPClient = b.HTTPClient
		}
		if b.STSEndpoint != "" {
			o.BaseEndpoint = aws.String(b.STSEndpoint)
		}
	})
	provider := stscreds.NewAssumeRoleProvider(stsClient, roleARN, func(o *stscreds.AssumeRoleOptions) {
		o.Duration = 15 * time.Minute
		o.RoleSessionName = "maku-capability-read"
	})
	assumed := base.Copy()
	if b.HTTPClient != nil {
		assumed.HTTPClient = b.HTTPClient
	}
	assumed.Credentials = aws.NewCredentialsCache(provider)
	return assumed, nil
}

// QueryMetric executes one fixed CloudWatch GetMetricStatistics call (no pagination, no retries).
func (b *AWSLiveBackend) QueryMetric(ctx context.Context, q AWSCloudWatchQuery) (Sample, error) {
	if q.Region == "" || q.DBInstanceIdentifier == "" {
		return Sample{}, errors.New("aws: region and DBInstanceIdentifier are required")
	}
	cfg, err := b.roleConfig(ctx, q.Region, q.RoleARN)
	if err != nil {
		return Sample{}, err
	}
	cw := cloudwatch.NewFromConfig(cfg, func(o *cloudwatch.Options) {
		if b.CloudWatchEndpoint != "" {
			o.BaseEndpoint = aws.String(b.CloudWatchEndpoint)
		}
	})
	period := int32(q.PeriodSeconds)
	if period <= 0 {
		period = 60
	}
	out, err := cw.GetMetricStatistics(ctx, &cloudwatch.GetMetricStatisticsInput{
		Namespace:  aws.String(q.Namespace),
		MetricName: aws.String(q.MetricName),
		Dimensions: []cwtypes.Dimension{
			{Name: aws.String("DBInstanceIdentifier"), Value: aws.String(q.DBInstanceIdentifier)},
		},
		StartTime:  aws.Time(q.StartTime.UTC()),
		EndTime:    aws.Time(q.EndTime.UTC()),
		Period:     aws.Int32(period),
		Statistics: []cwtypes.Statistic{cwtypes.StatisticMaximum},
	})
	if err != nil {
		return Sample{}, fmt.Errorf("aws cloudwatch GetMetricStatistics: %w", err)
	}
	sample := Sample{
		Resource: q.DBInstanceIdentifier,
		Minute:   q.StartTime.UTC(),
	}
	for _, dp := range out.Datapoints {
		if dp.Timestamp != nil && dp.Maximum != nil && dp.Timestamp.UTC().Equal(q.StartTime.UTC()) {
			sample.Maximum = *dp.Maximum
			sample.Complete = true
			break
		}
	}
	return sample, nil
}

// ReadDatabaseConnections implements MetricReader for AWS RDS targets.
func (b *AWSLiveBackend) ReadDatabaseConnections(ctx context.Context, target config.TargetConfig, bucket time.Time) (Sample, error) {
	r := AWSRDSReader{Query: func(ctx context.Context, q AWSCloudWatchQuery) (Sample, error) {
		s, err := b.QueryMetric(ctx, q)
		if err != nil {
			return Sample{}, err
		}
		s.AccountOrProject = target.AccountOrProject
		return s, nil
	}}
	return r.ReadDatabaseConnections(ctx, target, bucket)
}

// CountErrors implements LogCounter for AWS CloudWatch Logs targets (bounded single page, no retries).
func (b *AWSLiveBackend) CountErrors(ctx context.Context, target config.TargetConfig, start, end time.Time) (int, bool, string, []byte, error) {
	if target.Cloud != config.CloudAWS {
		return 0, false, "", nil, fmt.Errorf("aws logs: target cloud %q is not aws", target.Cloud)
	}
	cfg, err := b.roleConfig(ctx, target.Region, target.RoleOrServiceAccount)
	if err != nil {
		return 0, false, "", nil, err
	}
	logsClient := cloudwatchlogs.NewFromConfig(cfg, func(o *cloudwatchlogs.Options) {
		if b.LogsEndpoint != "" {
			o.BaseEndpoint = aws.String(b.LogsEndpoint)
		}
	})
	startMs := start.UTC().UnixMilli()
	endMs := end.UTC().UnixMilli()
	out, err := logsClient.FilterLogEvents(ctx, &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName:  aws.String(target.Resource),
		StartTime:     aws.Int64(startMs),
		EndTime:       aws.Int64(endMs),
		FilterPattern: aws.String("ERROR"),
		Limit:         aws.Int32(100),
	})
	if err != nil {
		return 0, false, "", nil, fmt.Errorf("aws cloudwatchlogs FilterLogEvents: %w", err)
	}
	rawEv, _ := json.Marshal(struct {
		LogGroup string `json:"logGroup"`
		Count    int    `json:"count"`
	}{
		LogGroup: target.Resource,
		Count:    len(out.Events),
	})
	return len(out.Events), true, "", rawEv, nil
}
