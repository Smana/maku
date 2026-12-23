// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/resources"
)

// Impact and CheckPolicy say the same of a held binding: it resolves, served in shadow.
func TestImpactResolvesAHeldBinding(t *testing.T) {
	spec := func(p string) resources.Result {
		return resources.Result{Config: &config.Config{Policies: map[string]config.ServedPolicy{
			"docs": {Spec: config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{p}}}}}}}
	}
	base, next := spec(`^docs/.+\.md$`), spec(`^docs/.+$`)
	key := resources.BindingKey{Repository: "r", Name: "docs"}
	base.Resolved = map[resources.BindingKey]resources.ResolvedClass{key: {Class: config.Class{Live: true, AllowedFiles: []string{`^docs/.+\.md$`}}}}
	next.Resolved = map[resources.BindingKey]resources.ResolvedClass{key: {Class: config.Class{Shadow: true, AllowedFiles: []string{`^docs/.+$`}}}}
	next.Bindings = []resources.BindingOutcome{{Repository: "r", Name: "docs", Mode: "live", Served: true, Reason: config.ReasonUnchecked, Message: "nothing checks"}}
	got := Impact(base, next)
	if len(got) != 1 || len(got[0].Consumers) != 1 {
		t.Fatalf("%+v", got)
	}
	if c := got[0].Consumers[0]; !c.Resolves || c.ServedMode != config.ModeShadow || c.Reason != "Unchecked: nothing checks" || c.Change != "relaxation" {
		t.Fatalf("%+v", c)
	}
}
