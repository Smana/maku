// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// A class written live and held for want of a signal says Unchecked, and is offered no proposal:
// its mode line already says live.
func TestReportSaysUnchecked(t *testing.T) {
	held := config.Class{Shadow: true, AllowedFiles: []string{`^observability/.+\.yaml$`}}
	for name, edit := range map[string]func(*config.Config){
		"a binding": func(cfg *config.Config) {
			rc := &cfg.Repositories[0]
			rc.Classes["alerts"] = held
			rc.Bound = append(rc.Bound, "alerts")
			rc.Bindings = append(rc.Bindings, config.Binding{Name: "alerts", Mode: "live"})
		},
		"the config file": func(cfg *config.Config) {
			rc := &cfg.Repositories[0]
			rc.Bound, rc.Bindings = nil, nil
			rc.Classes["alerts"] = held
			rc.Unchecked = []string{"alerts"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := boundCfg()
			edit(cfg)
			s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now,
				Sources: func(string) (Source, bool) { return &fakeSource{file: "factory: aws-0\n", found: true}, true }}
			r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range r.Classes {
				if c.Class != "alerts" {
					continue
				}
				if c.Reason != config.ReasonUnchecked || c.Mode != "shadow" || c.Proposal != nil || c.Unproposed != "unchecked" {
					t.Fatalf("%+v", c)
				}
				return
			}
			t.Fatalf("no alerts class: %+v", r.Classes)
		})
	}
}

// CS2: a policy that nothing checks, and that is not prose, is never eligible for promotion, however
// it is written.
func TestAnUncheckedPolicyIsNotEligible(t *testing.T) {
	for name, tc := range map[string]struct {
		files string
		want  bool
	}{"code": {`^observability/.+\.yaml$`, true}, "prose": {`^docs/.+\.md$`, false}} {
		t.Run(name, func(t *testing.T) {
			src := &fakeSource{file: proseFile(tc.files), found: true}
			s := cutOver(src, time.Now)
			s.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"alerts": {Shadow: true, AllowedFiles: []string{tc.files}}}
			if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
				t.Fatal(err)
			}
			r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(r.Classes, func(c ClassReport) bool { return c.Class == "alerts" })
			if i < 0 || r.Classes[i].Evidence == nil {
				t.Fatalf("no evidence of alerts: %+v", r.Classes)
			}
			if e := r.Classes[i].Evidence; slices.Contains(e.Blockers, config.ReasonUnchecked) != tc.want || e.Eligible {
				t.Fatalf("%+v", e)
			}
		})
	}
}

func proseFile(string) string {
	return "factory: aws-0\nmergePolicies:\n  - {name: alerts, mode: shadow, holdoutChecks: [lint]}\n"
}
