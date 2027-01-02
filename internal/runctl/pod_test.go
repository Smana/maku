// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/runs"
)

// D35: the claim's skills-checkout "1", and only "1", hands the harness AGENT_SKILLS_CHECKOUT=1.
func TestPodSkillsCheckoutEnv(t *testing.T) {
	for name, c := range map[string]struct {
		ann  map[string]string
		want bool
	}{
		"1 keeps .agents/skills/": {map[string]string{runs.AnnSkillsCheckout: "1"}, true},
		"absent":                  {nil, false},
		"true is not 1":           {map[string]string{runs.AnnSkillsCheckout: "true"}, false},
		"0":                       {map[string]string{runs.AnnSkillsCheckout: "0"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := Pod(run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Annotations = c.ann }), testConfig(t), testModel, "abcdefgh")
			v, ok := harnessEnv(p)["AGENT_SKILLS_CHECKOUT"]
			if ok != c.want || (ok && v != "1") {
				t.Fatalf("AGENT_SKILLS_CHECKOUT = %q (set %v), want set %v", v, ok, c.want)
			}
		})
	}
}

// D12: the run's binding cap reaches the harness: its USD cap when priced, else its token cap.
func TestPodCarriesTheBindingCap(t *testing.T) {
	priced := testModel
	priced.Price = &AliasPrice{Input: "1.40", Output: "4.40", CacheRead: "0.26"}
	for name, c := range map[string]struct {
		ann   string
		model Model
		want  map[string]string
	}{
		"priced":               {"2550000", priced, map[string]string{"AGENT_RUN_MAX_MICRO_USD": "2550000", "LLM_CACHE_READ_USD_PER_MTOK": "0.26", "AGENT_RUN_MAX_TOKENS": ""}},
		"unpriced":             {"", testModel, map[string]string{"AGENT_RUN_MAX_TOKENS": "1500000", "AGENT_RUN_MAX_MICRO_USD": ""}},
		"a cap without prices": {"2550000", testModel, map[string]string{"AGENT_RUN_MAX_TOKENS": "", "AGENT_RUN_MAX_MICRO_USD": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
				r.Spec.Budget.MaxTokens = 1_500_000
				if c.ann != "" {
					r.Annotations = map[string]string{runs.AnnMaxMicroUSD: c.ann}
				}
			})
			env := harnessEnv(Pod(r, testConfig(t), c.model, "abcdefgh"))
			for k, v := range c.want {
				if env[k] != v {
					t.Fatalf("%s = %q, want %q", k, env[k], v)
				}
			}
		})
	}
}

func TestPodEmptyDirSizeLimits(t *testing.T) {
	p := Pod(run("run-abcdefgh"), testConfig(t), testModel, "abcdefgh")
	got := map[string]resource.Quantity{}
	for _, v := range p.Spec.Volumes {
		if v.EmptyDir != nil && v.EmptyDir.SizeLimit != nil {
			got[v.Name] = *v.EmptyDir.SizeLimit
		}
	}
	for name, want := range map[string]string{
		"workspace": "10Gi",
		"home":      "2Gi",
		"tmp":       "6Gi",
		"git-cache": "1Mi",
	} {
		t.Run(name, func(t *testing.T) {
			q, ok := got[name]
			if !ok {
				t.Fatalf("emptyDir volume %q missing or has no sizeLimit", name)
			}
			if wantQ := resource.MustParse(want); !q.Equal(wantQ) {
				t.Fatalf("emptyDir %q sizeLimit = %s, want %s", name, q.String(), wantQ.String())
			}
		})
	}
}
