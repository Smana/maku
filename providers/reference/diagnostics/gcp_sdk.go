// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/providers/reference/config"
)

const (
	defaultGCPIAMBase        = "https://iamcredentials.googleapis.com"
	defaultGCPMonitoringBase = "https://monitoring.googleapis.com"
	defaultGCPLoggingBase    = "https://logging.googleapis.com"
)

// GCPLiveBackend executes fixed, single-call Google Cloud Monitoring and Cloud Logging reads
// after impersonating each target's read-only service account via IAM Credentials API
// (backed by GKE Workload Identity Federation in-cluster).
type GCPLiveBackend struct {
	HTTP           *http.Client
	BaseToken      oauth2.TokenSource
	IAMBase        string
	MonitoringBase string
	LoggingBase    string
}

func (b *GCPLiveBackend) httpClient() *http.Client {
	if b.HTTP != nil {
		return b.HTTP
	}
	return httpx.New(15*time.Second, nil)
}

func (b *GCPLiveBackend) baseToken(ctx context.Context) (string, error) {
	ts := b.BaseToken
	if ts == nil {
		var err error
		ts, err = google.DefaultTokenSource(ctx, "https://www.googleapis.com/auth/cloud-platform")
		if err != nil {
			return "", fmt.Errorf("gcp: default token source: %w", err)
		}
	}
	tok, err := ts.Token()
	if err != nil {
		return "", fmt.Errorf("gcp: base token: %w", err)
	}
	return tok.AccessToken, nil
}

func (b *GCPLiveBackend) impersonate(ctx context.Context, serviceAccount, scope string) (string, error) {
	if serviceAccount == "" {
		return "", errors.New("gcp: service account is required for impersonation")
	}
	baseTok, err := b.baseToken(ctx)
	if err != nil {
		return "", err
	}
	iamBase := b.IAMBase
	if iamBase == "" {
		iamBase = defaultGCPIAMBase
	}
	endpoint := strings.TrimRight(iamBase, "/") + "/v1/projects/-/serviceAccounts/" + url.PathEscape(serviceAccount) + ":generateAccessToken"
	body, _ := json.Marshal(struct {
		Scope    []string `json:"scope"`
		Lifetime string   `json:"lifetime"`
	}{
		Scope:    []string{scope},
		Lifetime: "900s",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+baseTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("gcp iam generateAccessToken: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, 64<<10)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gcp iam generateAccessToken: HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("gcp iam generateAccessToken: missing accessToken")
	}
	return out.AccessToken, nil
}

// QueryMetric executes one fixed Google Cloud Monitoring v3 timeSeries query.
func (b *GCPLiveBackend) QueryMetric(ctx context.Context, q GCPMonitoringQuery) (Sample, error) {
	if q.Project == "" || q.DatabaseID == "" {
		return Sample{}, errors.New("gcp: project and databaseID are required")
	}
	tok, err := b.impersonate(ctx, q.ServiceAccount, "https://www.googleapis.com/auth/monitoring.read")
	if err != nil {
		return Sample{}, err
	}
	monBase := b.MonitoringBase
	if monBase == "" {
		monBase = defaultGCPMonitoringBase
	}
	params := url.Values{}
	params.Set("filter", fmt.Sprintf(`metric.type=%q AND resource.labels.database_id=%q`, q.MetricType, q.DatabaseID))
	params.Set("interval.startTime", q.StartTime.UTC().Format(time.RFC3339))
	params.Set("interval.endTime", q.EndTime.UTC().Format(time.RFC3339))
	params.Set("aggregation.alignmentPeriod", fmt.Sprintf("%ds", max(q.AlignmentSecs, 60)))
	params.Set("aggregation.perSeriesAligner", q.Aligner)
	params.Set("pageSize", "1")

	endpoint := strings.TrimRight(monBase, "/") + "/v3/projects/" + url.PathEscape(q.Project) + "/timeSeries?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Sample{}, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := b.httpClient().Do(req)
	if err != nil {
		return Sample{}, fmt.Errorf("gcp monitoring timeSeries: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, 256<<10)
	if err != nil {
		return Sample{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Sample{}, fmt.Errorf("gcp monitoring timeSeries: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		TimeSeries []struct {
			Points []struct {
				Value struct {
					DoubleValue *float64 `json:"doubleValue"`
					Int64Value  string   `json:"int64Value"`
				} `json:"value"`
			} `json:"points"`
		} `json:"timeSeries"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Sample{}, fmt.Errorf("gcp monitoring decode: %w", err)
	}
	sample := Sample{
		AccountOrProject: q.Project,
		Minute:           q.StartTime.UTC(),
		CorrelationID:    resp.Header.Get("X-Cloud-Trace-Context"),
	}
	if len(parsed.TimeSeries) > 0 && len(parsed.TimeSeries[0].Points) > 0 {
		v := parsed.TimeSeries[0].Points[0].Value
		if v.DoubleValue != nil {
			sample.Maximum = *v.DoubleValue
			sample.Complete = true
		} else if v.Int64Value != "" {
			var n float64
			if _, err := fmt.Sscanf(v.Int64Value, "%f", &n); err == nil {
				sample.Maximum = n
				sample.Complete = true
			}
		}
	}
	return sample, nil
}

// ReadDatabaseConnections implements MetricReader for GCP Cloud SQL targets.
func (b *GCPLiveBackend) ReadDatabaseConnections(ctx context.Context, target config.TargetConfig, bucket time.Time) (Sample, error) {
	r := GCPCloudSQLReader{Query: func(ctx context.Context, q GCPMonitoringQuery) (Sample, error) {
		s, err := b.QueryMetric(ctx, q)
		if err != nil {
			return Sample{}, err
		}
		s.Resource = target.Resource
		return s, nil
	}}
	return r.ReadDatabaseConnections(ctx, target, bucket)
}

// CountErrors implements LogCounter for Google Cloud Logging targets (bounded single page).
func (b *GCPLiveBackend) CountErrors(ctx context.Context, target config.TargetConfig, start, end time.Time) (int, bool, string, []byte, error) {
	if target.Cloud != config.CloudGCP {
		return 0, false, "", nil, fmt.Errorf("gcp logs: target cloud %q is not gcp", target.Cloud)
	}
	tok, err := b.impersonate(ctx, target.RoleOrServiceAccount, "https://www.googleapis.com/auth/logging.read")
	if err != nil {
		return 0, false, "", nil, err
	}
	logBase := b.LoggingBase
	if logBase == "" {
		logBase = defaultGCPLoggingBase
	}
	filter := fmt.Sprintf(`resource.labels.database_id=%q AND severity>=ERROR AND timestamp>=%q AND timestamp<%q`,
		target.AccountOrProject+":"+target.Resource,
		start.UTC().Format(time.RFC3339),
		end.UTC().Format(time.RFC3339),
	)
	body, _ := json.Marshal(struct {
		ResourceNames []string `json:"resourceNames"`
		Filter        string   `json:"filter"`
		PageSize      int      `json:"pageSize"`
	}{
		ResourceNames: []string{"projects/" + target.AccountOrProject},
		Filter:        filter,
		PageSize:      100,
	})
	endpoint := strings.TrimRight(logBase, "/") + "/v2/entries:list"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, false, "", nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.httpClient().Do(req)
	if err != nil {
		return 0, false, "", nil, fmt.Errorf("gcp logging entries:list: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, 256<<10)
	if err != nil {
		return 0, false, "", nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, false, "", nil, fmt.Errorf("gcp logging entries:list: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Entries []json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, false, "", nil, fmt.Errorf("gcp logging decode: %w", err)
	}
	return len(out.Entries), true, resp.Header.Get("X-Cloud-Trace-Context"), raw, nil
}
