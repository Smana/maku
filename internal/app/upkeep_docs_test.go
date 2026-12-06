// SPDX-License-Identifier: Apache-2.0

package app

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
)

const upkeepGuide = "../../website/content/docs/use/automation/upkeep-routines.md"

// mergePolicyBlock is the YAML block the upkeep guide marks with <!-- check: mergepolicy -->.
var mergePolicyBlock = regexp.MustCompile("(?s)<!-- check: mergepolicy -->\n```yaml\n(.*?)```")

// The upkeep guide's kb-gap-entries example (spec §3) is a MergePolicy the factory accepts, with
// the bounds that let it decide kb-gaps pull requests ahead of the catalog's docs policy.
func TestUpkeepGuideMergePolicyExampleValidates(t *testing.T) {
	raw, err := os.ReadFile(upkeepGuide)
	if err != nil {
		t.Fatal(err)
	}
	m := mergePolicyBlock.FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("no <!-- check: mergepolicy --> block in the upkeep guide")
	}
	var mp struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Spec config.MergeClass `json:"spec"`
	}
	if err := yaml.UnmarshalStrict([]byte(m[1]), &mp); err != nil {
		t.Fatal(err)
	}
	if mp.Kind != "MergePolicy" || mp.Metadata.Name != "kb-gap-entries" {
		t.Fatalf("kind %q name %q", mp.Kind, mp.Metadata.Name)
	}
	cl := mp.Spec.Class()
	cl.Shadow = true
	var problems []string
	config.ValidateClass(mp.Metadata.Name, cl, func(f string, a ...any) { problems = append(problems, fmt.Sprintf(f, a...)) })
	if len(problems) > 0 {
		t.Fatalf("refused: %s", strings.Join(problems, "; "))
	}
	if cl.MaxPatchFiles != 1 || cl.MaxModifiedLines != 90 || cl.MaxPerDay != 2 || cl.Evidence != config.EvidenceStandard ||
		cl.MinClean(mp.Metadata.Name) != config.DefaultMinPromotionEvidence || len(cl.HoldoutChecks) != 2 || len(cl.ProtectedFiles) != 8 {
		t.Fatalf("bounds %+v", cl)
	}
}
