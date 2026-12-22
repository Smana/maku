// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"

	"github.com/Smana/maku/providers/reference/config"
)

func TestAWSLiveBackend_CountErrors(t *testing.T) {
	t.Parallel()
	var gotTarget string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTarget = r.Header.Get("X-Amz-Target")
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		_, _ = w.Write([]byte(`{"events":[{"message":"ERROR db pool exhausted"},{"message":"ERROR timeout"}]}`))
	}))
	defer srv.Close()

	baseCfg := aws.Config{
		Region:      "eu-west-1",
		Credentials: credentials.NewStaticCredentialsProvider("AKIAIOSFODNN7EXAMPLE", "secret", ""),
	}
	backend := &AWSLiveBackend{
		BaseConfig:     &baseCfg,
		HTTPClient:     srv.Client(),
		LogsEndpoint:   srv.URL,
		SkipAssumeRole: true,
	}

	target := config.TargetConfig{
		Cloud:                config.CloudAWS,
		Environment:          "staging",
		AccountOrProject:     "123456789012",
		Resource:             "/aws/rds/payments-staging",
		Region:               "eu-west-1",
		RoleOrServiceAccount: "arn:aws:iam::123456789012:role/maku-logs-ro",
	}
	end := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	count, hasData, _, rawEv, err := backend.CountErrors(t.Context(), target, end.Add(-5*time.Minute), end)
	if err != nil {
		t.Fatalf("CountErrors: %v", err)
	}
	if !strings.Contains(gotTarget, "FilterLogEvents") {
		t.Fatalf("expected FilterLogEvents target header, got %q", gotTarget)
	}
	if !hasData || count != 2 {
		t.Fatalf("got count=%d hasData=%v, want 2/true", count, hasData)
	}
	if !strings.Contains(string(rawEv), "/aws/rds/payments-staging") {
		t.Fatalf("unexpected raw evidence: %s", rawEv)
	}
}

func TestAWSLiveBackend_RejectsWrongCloudAndMissingFields(t *testing.T) {
	t.Parallel()
	backend := &AWSLiveBackend{SkipAssumeRole: true}
	if _, err := backend.QueryMetric(t.Context(), AWSCloudWatchQuery{}); err == nil {
		t.Fatal("expected error for missing region/DBInstanceIdentifier")
	}
	if _, _, _, _, err := backend.CountErrors(t.Context(), config.TargetConfig{Cloud: config.CloudGCP}, time.Now(), time.Now()); err == nil {
		t.Fatal("expected error for wrong cloud")
	}
}
