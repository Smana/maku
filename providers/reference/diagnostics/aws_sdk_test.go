// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"net/http"
	"net/http/httptest"
	"os"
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

func TestAWSLiveBackend_DoesNotBlockContainerCredsWithCustomHTTPClient(t *testing.T) {
	// Verify LoadDefaultConfig is not handed the metadata-blocking outbound HTTPClient, while
	// outbound API clients still receive it.
	var credCalls int
	credSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"AccessKeyId":"ASIAEXAMPLE","SecretAccessKey":"secret","Token":"tok","Expiration":"2099-01-01T00:00:00Z"}`))
	}))
	defer credSrv.Close()

	tokenFile := t.TempDir() + "/token"
	if err := os.WriteFile(tokenFile, []byte("pod-identity-jwt"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/none")
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/none")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", credSrv.URL+"/v1/credentials")
	t.Setenv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", tokenFile)

	// A rejecting outbound HTTPClient simulates httpx.New blocking 169.254.170.23.
	var outboundCalled bool
	outbound := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		outboundCalled = true
		return nil, http.ErrHandlerTimeout
	})}

	backend := &AWSLiveBackend{
		HTTPClient:     outbound,
		SkipAssumeRole: true,
	}
	cfg, err := backend.roleConfig(t.Context(), "eu-west-3", "")
	if err != nil {
		t.Fatalf("roleConfig: %v", err)
	}
	creds, err := cfg.Credentials.Retrieve(t.Context())
	if err != nil {
		t.Fatalf("Retrieve container creds failed (outbound client leaked into LoadDefaultConfig): %v", err)
	}
	if creds.AccessKeyID != "ASIAEXAMPLE" || credCalls == 0 {
		t.Fatalf("expected container creds from local endpoint, got %+v calls=%d", creds, credCalls)
	}
	if outboundCalled {
		t.Fatal("outbound HTTPClient must not be used for container credential retrieval")
	}
	if cfg.HTTPClient != outbound {
		t.Fatal("expected outbound HTTPClient to remain attached for AWS API calls")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
