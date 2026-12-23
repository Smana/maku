// SPDX-License-Identifier: Apache-2.0

package resources

import (
	"os"
	"slices"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
)

// A platform that uses every stage setting Maku supports loads whole, and each setting does what it says. A new
// refusal that breaks it would take a working factory's repositories away at the upgrade.
func TestAPlatformInUseLoads(t *testing.T) {
	var process map[string]any
	if err := yaml.Unmarshal(file(t), &process); err != nil {
		t.Fatal(err)
	}
	delete(process, "repositories")
	for _, k := range CatalogueKeys {
		delete(process, k)
	}
	process["runs"] = map[string]any{"gatewayIdentity": true}
	process["meter"].(map[string]any)["query"] = "sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (tokens)"
	raw, err := yaml.Marshal(process)
	if err != nil {
		t.Fatal(err)
	}
	manifests, err := os.ReadFile("testdata/platform-objects.yaml")
	if err != nil {
		t.Fatal(err)
	}
	objs, err := Decode(manifests)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Assemble(raw, objs)
	if err != nil || len(r.Refused) != 0 || len(r.Accepted) != len(objs) {
		t.Fatalf("accepted %d of %d: %v %+v", len(r.Accepted), len(objs), err, r.Refused)
	}
	c := r.Config
	for name, testFirst := range map[string]bool{"example/platform": false, "example/service": true} {
		rc := c.RepositoryFor(name)
		if rc == nil {
			t.Fatalf("%s is not served", name)
		}
		if got := c.TestFirstIn(rc, config.WorkflowCareful); got != testFirst {
			t.Errorf("%s: the tester runs: %v, want %v", name, got, testFirst)
		}
		if st := c.StagesFor(rc, config.WorkflowCareful, ""); !st.Plan || st.Gate != config.GateWhenPlanFirst || st.Split == nil ||
			st.Split.MaxChildren != 4 || st.Judge != config.DefaultJudge || !st.Review {
			t.Errorf("%s: careful is %+v", name, st)
		}
		if st := c.StagesFor(rc, "thorough", ""); !slices.Equal(st.ExtraRoles, []string{"security-reviewer"}) || !st.Review {
			t.Errorf("%s: thorough is %+v", name, st)
		}
	}
}
