// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
)

// factoryPrefix starts every label of the factory's own.
const factoryPrefix = "factory/"

// policyLabels are the factory's labels that end with a policy's name.
var policyLabels = []string{"factory/audit:", "factory/auto-merged:", "factory/merged:"}

// FactoryLabel is label as r spells it. GitHub compares label names without case and keeps the spelling a
// label was first created with, so one of the factory's can come back in any: this one is in lower case,
// but for the name of a policy, which is r's own, or as written when r has none of that name. Any other
// label is itself. A nil r has no policies.
func (r *Repository) FactoryLabel(label string) string {
	if len(label) < len(factoryPrefix) || !strings.EqualFold(label[:len(factoryPrefix)], factoryPrefix) {
		return label
	}
	for _, p := range policyLabels {
		if len(label) < len(p) || !strings.EqualFold(label[:len(p)], p) {
			continue
		}
		name := label[len(p):]
		if r == nil {
			return p + name
		}
		if _, ok := r.Classes[name]; ok { // its exact name first: two policies may differ by case alone
			return p + name
		}
		var same []string
		for c := range r.Classes {
			if strings.EqualFold(c, name) {
				same = append(same, c)
			}
		}
		if len(same) > 0 {
			name = slices.Min(same)
		}
		return p + name
	}
	return strings.ToLower(label)
}

// HasLabel is whether labels hold label, as GitHub compares them: without case.
func HasLabel(labels []string, label string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, label) })
}
