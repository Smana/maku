// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"
)

func readCRD(t *testing.T, plural string) (string, *apiextensionsv1.CustomResourceDefinition) {
	t.Helper()
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_" + plural + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatal(err)
	}
	return string(raw), &crd
}

// The CEL messages of reusable merge policies.
const (
	msgPolicyName    = "a MergePolicy's name is its class name (B1)"
	msgReviewPolicy  = "review is not a policy"
	msgWorkflow      = "oracle.workflow is the repository's: set oracleWorkflow on the binding"
	msgFluxSource    = "the Flux source is the repository's: Repository.spec.merge.fluxSource"
	msgNarrowed      = "narrowedFiles is set by a binding's allowedFiles: set allowedFiles on the policy"
	msgReviewBinding = "review is not a policy"
	msgFileBindings  = "classAuthority repository: the repository's file holds the bindings (MP15)"
	msgPrivateCode   = "privateCode.acknowledged is true or absent: false says nothing (D3)"
)

// Factory resources are namespaced, carry a status subresource and expose the policy columns and
// fixed references. Reusable merge policies carry the class shape and the bindings.
func TestFactoryResourceCRDsCarryTheDesignRules(t *testing.T) {
	for plural, wants := range map[string][]string{
		"factories": {"kind: Factory", "scope: Namespaced", "subresources:", "name: Accepted", "name: Ready", "name: Repos", "name: Stopped", "mergeDefaults:", "effort:"},
		"repositories": {"kind: Repository", "scope: Namespaced", "subresources:", "name: Repo", "name: Factory", "name: Accepted", "name: Connected",
			"spec.factoryRef is fixed once set", "spec.repository is fixed once set", "mergePolicies:", "x-kubernetes-list-type: map",
			"name: Policies", "name: Live", "name: BindingsValid", "servedMode:", "policyGeneration:", "mergeDefaulted:",
			msgReviewBinding, msgFileBindings, msgPrivateCode, "privateCode:"},
		"mergepolicies": {"kind: MergePolicy", "scope: Namespaced", "subresources:", "name: Consumers", "name: Current", "name: Live", "name: Accepted",
			"name: Description", "servedGeneration:",
			msgPolicyName, msgReviewPolicy, msgWorkflow, msgFluxSource, msgNarrowed, "evidence:"},
	} {
		raw, crd := readCRD(t, plural)
		msgs := messages(crd.Spec.Versions[0].Schema.OpenAPIV3Schema, map[string]bool{}) // YAML folds a long one
		for _, w := range wants {
			if !strings.Contains(raw, w) && !msgs[w] {
				t.Errorf("%s CRD lacks %q", plural, w)
			}
		}
	}
	// B10, plan PR14: Authority and Classes move to the Repository. B8, PR20: the per-repository
	// shape is gone, its column, fields and rules with it.
	raw, crd := readCRD(t, "mergepolicies")
	for _, gone := range []string{"name: Authority", "name: Classes", "name: Repo", "spec.repositoryRef is fixed once set",
		"never together (B8)", "need repositoryRef (B8)", "keeps its shape", "a class is live or shadow, never both"} {
		if strings.Contains(raw, gone) {
			t.Errorf("mergepolicies CRD still has %q", gone)
		}
	}
	v := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	spec, status := v.Properties["spec"], v.Properties["status"]
	for _, f := range []string{"repositoryRef", "classes", "merge", "live", "shadow", "harness", "harnessAllowed", "escalation", "checks", "testFirst"} {
		if _, ok := spec.Properties[f]; ok {
			t.Errorf("mergepolicies spec still declares %s", f)
		}
	}
	for _, f := range []string{"authority", "classCount", "classes"} {
		if _, ok := status.Properties[f]; ok {
			t.Errorf("mergepolicies status still declares %s", f)
		}
	}
	_, rcrd := readCRD(t, "repositories")
	if _, ok := rcrd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"].Properties["mergePolicy"]; ok {
		t.Error("repositories status still declares mergePolicy")
	}
}

// Review I3: CEL costs every rule against the declared bounds.
func TestFactoryResourceCRDsBoundEveryStringListAndMap(t *testing.T) {
	for _, plural := range []string{"factories", "repositories", "mergepolicies"} {
		_, crd := readCRD(t, plural)
		v := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
		spec, status := v.Properties["spec"], v.Properties["status"]
		bounded(t, plural+".spec", &spec)
		bounded(t, plural+".status", &status)
	}
}

// RP11: a Repository's promotion intents are a map keyed by class, at most 32, each head and
// digest a fixed-length lowercase hex string, each state one of five.
func TestRepositoryCRDCarriesPromotionIntents(t *testing.T) {
	_, crd := readCRD(t, "repositories")
	p, ok := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"].Properties["promotions"]
	if !ok {
		t.Fatal("repositories status declares no promotions")
	}
	if p.XListType == nil || *p.XListType != "map" || len(p.XListMapKeys) != 1 || p.XListMapKeys[0] != "class" ||
		p.MaxItems == nil || *p.MaxItems != 32 {
		t.Fatalf("promotions: listType %v keys %v maxItems %v", p.XListType, p.XListMapKeys, p.MaxItems)
	}
	item := p.Items.Schema.Properties
	for field, pattern := range map[string]string{"head": "^[0-9a-f]{40}$", "want": "^[0-9a-f]{64}$", "liftedHash": "^[0-9a-f]{64}$"} {
		if item[field].Pattern != pattern {
			t.Errorf("%s pattern %q, want %q", field, item[field].Pattern, pattern)
		}
	}
	if got := len(item["state"].Enum); got != 5 {
		t.Errorf("state enum has %d values, want 5", got)
	}
	if got := len(item["kind"].Enum); got != 2 {
		t.Errorf("kind enum has %d values, want 2", got)
	}
	wantRequired := []string{"branch", "class", "head", "kind", "openedAt", "openedBy", "state", "want"}
	gotRequired := append([]string(nil), p.Items.Schema.Required...)
	sort.Strings(gotRequired)
	if !slices.Equal(gotRequired, wantRequired) {
		t.Errorf("required %v, want %v", gotRequired, wantRequired)
	}
	if item["openedAt"].Format != "date-time" {
		t.Errorf("openedAt format %q, want date-time", item["openedAt"].Format)
	}
	for _, field := range []string{"class", "branch", "openedBy"} {
		if m := item[field].MinLength; m == nil || *m != 1 {
			t.Errorf("%s minLength %v, want 1", field, m)
		}
	}
}
