// SPDX-License-Identifier: Apache-2.0

package diagnostics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/providers/reference/config"
)

func TestGCPLiveBackend_ImpersonatesAndQueriesMetricsAndLogs(t *testing.T) {
	t.Parallel()

	var (
		iamScopes      []string
		monAuth        string
		monFilter      string
		logAuth        string
		logPageSize    int
		impersonateSA  string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, ":generateAccessToken"):
			if r.Header.Get("Authorization") != "Bearer base-wif-token" {
				http.Error(w, "bad base token", http.StatusUnauthorized)
				return
			}
			impersonateSA = r.URL.Path
			var body struct {
				Scope    []string `json:"scope"`
				Lifetime string   `json:"lifetime"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			iamScopes = append(iamScopes, body.Scope...)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"accessToken":"impersonated-short-lived"}`))
		case strings.HasPrefix(r.URL.Path, "/v3/projects/"):
			monAuth = r.Header.Get("Authorization")
			monFilter = r.URL.Query().Get("filter")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Cloud-Trace-Context", "trace-gcp-123")
			_, _ = w.Write([]byte(`{"timeSeries":[{"points":[{"value":{"doubleValue":42.5}}]}]}`))
		case r.URL.Path == "/v2/entries:list":
			logAuth = r.Header.Get("Authorization")
			var req struct {
				PageSize int `json:"pageSize"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			logPageSize = req.PageSize
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"entries":[{"severity":"ERROR"},{"severity":"ERROR"},{"severity":"ERROR"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	backend := &GCPLiveBackend{
		HTTP:           srv.Client(),
		BaseToken:      oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "base-wif-token"}),
		IAMBase:        srv.URL,
		MonitoringBase: srv.URL,
		LoggingBase:    srv.URL,
	}
	target := config.TargetConfig{
		Cloud:                config.CloudGCP,
		Environment:          "production",
		AccountOrProject:     "acme-prod",
		Resource:             "payments-pg",
		Region:               "europe-west1",
		Threshold:            80,
		RoleOrServiceAccount: "maku-ro@acme-prod.iam.gserviceaccount.com",
	}

	bucket := time.Date(2026, 12, 22, 8, 5, 0, 0, time.UTC)
	sample, err := backend.ReadDatabaseConnections(t.Context(), target, bucket)
	if err != nil {
		t.Fatalf("ReadDatabaseConnections: %v", err)
	}
	if !sample.Complete || sample.Maximum != 42.5 || sample.CorrelationID != "trace-gcp-123" {
		t.Fatalf("unexpected sample: %+v", sample)
	}
	if monAuth != "Bearer impersonated-short-lived" || !strings.Contains(monFilter, "acme-prod:payments-pg") {
		t.Fatalf("unexpected monitoring call: auth=%q filter=%q", monAuth, monFilter)
	}
	if !strings.Contains(impersonateSA, "maku-ro@acme-prod.iam.gserviceaccount.com") {
		t.Fatalf("unexpected impersonate path: %q", impersonateSA)
	}

	count, hasData, _, _, err := backend.CountErrors(t.Context(), target, bucket.Add(-5*time.Minute), bucket)
	if err != nil {
		t.Fatalf("CountErrors: %v", err)
	}
	if !hasData || count != 3 || logAuth != "Bearer impersonated-short-lived" || logPageSize != 100 {
		t.Fatalf("unexpected logs result: count=%d hasData=%v auth=%q pageSize=%d", count, hasData, logAuth, logPageSize)
	}
	if len(iamScopes) != 2 || iamScopes[0] != "https://www.googleapis.com/auth/monitoring.read" || iamScopes[1] != "https://www.googleapis.com/auth/logging.read" {
		t.Fatalf("unexpected impersonation scopes: %v", iamScopes)
	}
}
