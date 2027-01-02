// SPDX-License-Identifier: Apache-2.0

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/policyview"
	makucli "github.com/Smana/maku/internal/maku"
)

type capturedBacktest struct {
	Kind     string           `json:"kind"`
	Bindings []config.Binding `json:"bindings"`
	Since    string           `json:"since"`
}

func policyInitTestApp(t *testing.T) (Maku, *strings.Builder, *strings.Builder, *[]capturedBacktest) {
	t.Helper()
	var out, errOut strings.Builder
	var calls []capturedBacktest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/policy/repositories/Smana/a":
			_, _ = w.Write(policyReportJSON(t))
		case "/api/policy/repositories/Smana/a/backtest":
			var req capturedBacktest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			calls = append(calls, req)
			_, _ = w.Write([]byte(`{"valid":true,"repository":"Smana/a","since":"30d","counts":{"considered":10,"changed":2,"unchanged":8,"unknown":0,"matched":3},"rows":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if err := makucli.SaveJSON(filepath.Join(dir, "config.json"), &makucli.Config{URL: srv.URL, HumanMode: makucli.HumanModeLocal}); err != nil {
		t.Fatal(err)
	}
	if err := makucli.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return Maku{Dir: dir, Cwd: t.TempDir(), HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &errOut}, &out, &errOut, &calls
}

func TestPolicyInitFromCatalog(t *testing.T) {
	for _, cat := range []string{"docs-links", "deps-patch", "deps-minor", "docs", "observability-rules"} {
		t.Run(cat, func(t *testing.T) {
			m, out, _, calls := policyInitTestApp(t)
			if err := m.run(t.Context(), []string{"policy", "init", "--repo", "Smana/a", "--from", cat}); err != nil {
				t.Fatal(err)
			}
			f, err := mergepolicy.Parse([]byte(out.String()))
			if err != nil {
				t.Fatalf("output did not parse as mergepolicy.File: %v\n%s", err, out.String())
			}
			if f.Factory != "aws-0" || len(f.MergePolicies) != 1 || f.MergePolicies[0].Name != cat || f.MergePolicies[0].Mode != config.ModeShadow {
				t.Fatalf("parsed file = %+v", f)
			}
			if want := "would have held on 3 of 10 recent pull requests"; !strings.Contains(out.String(), want) {
				t.Errorf("missing %q in:\n%s", want, out.String())
			}
			if strings.Contains(out.String(), "--committed") {
				t.Errorf("init advises a flag that policy check does not have:\n%s", out.String())
			}
			if len(*calls) != 1 {
				t.Fatalf("backtest calls = %d, want 1", len(*calls))
			}
			got := (*calls)[0]
			if got.Kind != "binding" || len(got.Bindings) != 1 || got.Bindings[0].Name != cat || got.Bindings[0].Mode != config.ModeShadow {
				t.Fatalf("backtest payload = %+v", got)
			}
		})
	}
}

func TestPolicyInitCustomFilesAndJSON(t *testing.T) {
	m, out, _, calls := policyInitTestApp(t)
	args := []string{"policy", "init", "--repo", "Smana/a", "--name", "custom-docs", "--files", `^docs/.*\.md$`, "--files", `^README\.md$`, "--json"}
	if err := m.run(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Repository string               `json:"repository"`
		Factory    string               `json:"factory"`
		Binding    config.Binding       `json:"binding"`
		YAML       string               `json:"yaml"`
		Backtest   *policyview.Backtest `json:"backtest"`
		Summary    string               `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
		t.Fatalf("json decode: %v\n%s", err, out.String())
	}
	f, err := mergepolicy.Parse([]byte(res.YAML))
	if err != nil {
		t.Fatalf("yaml did not parse: %v\n%s", err, res.YAML)
	}
	wantFiles := []string{`^docs/.*\.md$`, `^README\.md$`}
	if f.Factory != "aws-0" || len(f.MergePolicies) != 1 || f.MergePolicies[0].Name != "custom-docs" ||
		f.MergePolicies[0].Mode != config.ModeShadow || !slices.Equal(f.MergePolicies[0].AllowedFiles, wantFiles) {
		t.Fatalf("parsed file = %+v", f)
	}
	if res.Summary != "would have held on 3 of 10 recent pull requests" {
		t.Errorf("summary = %q", res.Summary)
	}
	if strings.Contains(out.String(), "--committed") {
		t.Errorf("init advises a flag that policy check does not have:\n%s", out.String())
	}
	if res.Backtest == nil || res.Backtest.Counts.Matched != 3 || res.Backtest.Counts.Considered != 10 {
		t.Errorf("backtest = %+v", res.Backtest)
	}
	if len(*calls) != 1 || (*calls)[0].Kind != "binding" || !slices.Equal((*calls)[0].Bindings[0].AllowedFiles, wantFiles) {
		t.Fatalf("backtest calls = %+v", *calls)
	}
}

func TestPolicyInitOfflineEmitsValidFile(t *testing.T) {
	var out, errOut strings.Builder
	m := Maku{Dir: t.TempDir(), Cwd: t.TempDir(), Out: &out, Err: &errOut}
	if err := m.run(t.Context(), []string{"policy", "init", "--from", "docs"}); err != nil {
		t.Fatal(err)
	}
	f, err := mergepolicy.Parse([]byte(out.String()))
	if err != nil {
		t.Fatalf("offline output did not parse: %v\n%s", err, out.String())
	}
	if len(f.MergePolicies) != 1 || f.MergePolicies[0].Name != "docs" || f.MergePolicies[0].Mode != config.ModeShadow {
		t.Fatalf("parsed = %+v", f)
	}
}

func TestPolicyInitValidationErrors(t *testing.T) {
	cases := [][]string{
		{"policy", "init"},
		{"policy", "init", "--from", "unknown"},
		{"policy", "init", "--from", "docs", "--name", "custom", "--files", `^a$`},
		{"policy", "init", "--name", "custom"},
		{"policy", "init", "--name", "Bad_Name", "--files", `^a$`},
		{"policy", "init", "--name", "custom", "--files", `unanchored\.md`},
		{"policy", "init", "--name", "custom", "--files", `^[unclosed$`},
		{"policy", "init", "--from", "docs", "--repo", "not-a-repo"},
		{"policy", "init", "--from", "docs", "extra"},
	}
	for _, args := range cases {
		var out, errOut strings.Builder
		m := Maku{Dir: t.TempDir(), Cwd: t.TempDir(), Out: &out, Err: &errOut}
		err := m.run(t.Context(), args)
		if err == nil {
			t.Errorf("expected error for %v, got nil (out=%q)", args, out.String())
			continue
		}
		if len(args) == 4 && args[2] == "--from" && args[3] == "unknown" {
			for _, want := range []string{"docs-links", "deps-patch", "deps-minor", "docs", "observability-rules"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("unknown --from error %q missing %q", err.Error(), want)
				}
			}
		}
	}
}
