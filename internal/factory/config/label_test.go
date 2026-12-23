// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

// GitHub compares label names without case and keeps the spelling a label was first created with: every one
// of the factory's is read as this repository spells it.
func TestFactoryLabelIgnoresGitHubsSpelling(t *testing.T) {
	rc := &Repository{Classes: map[string]Class{"docs": {}, "Terraform-docs": {}}}
	for label, want := range map[string]string{
		"factory/audit:docs":                 "factory/audit:docs",
		"factory/audit:Docs":                 "factory/audit:docs",
		"Factory/Audit:docs":                 "factory/audit:docs",
		"factory/auto-merged:terraform-DOCS": "factory/auto-merged:Terraform-docs",
		"FACTORY/merged:DOCS":                "factory/merged:docs",
		"factory/audit:Gone":                 "factory/audit:Gone", // no policy of the repository: as written
		"Factory/Wrong":                      "factory/wrong",
		"Factory/Revert-Of:#12":              "factory/revert-of:#12",
		"Documentation":                      "Documentation",
		"factor":                             "factor",
		"":                                   "",
	} {
		if got := rc.FactoryLabel(label); got != want {
			t.Errorf("%q: %q, want %q", label, got, want)
		}
	}
	if got := (*Repository)(nil).FactoryLabel("Factory/audit:Docs"); got != "factory/audit:Docs" {
		t.Errorf("no repository: %q", got)
	}
	if !HasLabel([]string{"bug", "Factory/Hold"}, "factory/hold") || HasLabel([]string{"factory/holds"}, "factory/hold") {
		t.Error("HasLabel")
	}
}
