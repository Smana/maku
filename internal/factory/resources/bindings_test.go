// SPDX-License-Identifier: Apache-2.0

package resources

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// y reads a YAML snippet as a raw spec.
func y(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// classPolicy is a class-shape MergePolicy.
func classPolicy(t *testing.T, name string, gen int64, spec string) Object {
	t.Helper()
	return Object{Kind: KindMergePolicy, Name: name, Generation: gen, Spec: y(t, spec)}
}

// The spec's policies, and the two built-ins every bound repository binds.
func specPolicies(t *testing.T) []Object {
	return []Object{
		classPolicy(t, "dead-links", 3, `
description: Retargets dead external links a detector found, and nothing else.
modifyOnly: true
maxModifiedLines: 20
diffShape: links-only
protectedFiles: ['^docs/(superpowers|specs)/']
oracle: {probe: dead-links, maxFindings: 10}
monitor: {oracleRuns: 2, followUpWindow: 168h}
maxPerDay: 1
`),
		classPolicy(t, "docs-links", 1, "description: Fixes a broken link in the docs, and nothing else.\n"),
		classPolicy(t, "revert", 1, "{}\n"),
		classPolicy(t, "docs", 1, "modifyOnly: true\n"),
	}
}

// boundRepo is a Repository holding its merge and its bindings.
func boundRepo(t *testing.T, name, repository string, gen int64, bindings string) Object {
	t.Helper()
	o := repo(name, repository)
	o.Generation = gen
	o.Spec["merge"] = mergeBlock(t)
	o.Spec["mergePolicies"] = y(t, "list:\n"+bindings)["list"]
	return o
}

// anrBindings are the spec's ai-native-ref bindings.
const anrBindings = `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: docs, mode: disabled}
- name: dead-links
  mode: shadow
  allowedFiles: ['^(docs|website/content)/.+\.md$']
  holdoutChecks: ['External links 🔗']
  oracleWorkflow: dead-links.yaml
  protectedFiles: ['^website/content/docs/decisions/']
`

func binding(r Result, repository, name string) *BindingOutcome {
	for i, b := range r.Bindings {
		if b.Repository == repository && b.Name == name {
			return &r.Bindings[i]
		}
	}
	return nil
}

// B4: the spec's policies and Repository serve the class cloud-native-ref declares today.
func TestBindingsResolve(t *testing.T) {
	objs := append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings))
	r, err := Assemble(file(t), objs)
	if err != nil {
		t.Fatal(err, r.Refused)
	}
	if len(r.Refused) != 0 {
		t.Fatalf("refused: %+v", r.Refused)
	}
	var want config.Class
	if err := yaml.UnmarshalStrict([]byte(`
description: Retargets dead external links a detector found, and nothing else.
shadow: true
allowedFiles: ['^(docs|website/content)/.+\.md$']
protectedFiles: ['^docs/(superpowers|specs)/', '^website/content/docs/decisions/', '^\.github/', '^\.policy\.yml$', '^CODEOWNERS$']
modifyOnly: true
maxPatchFiles: 10
maxModifiedLines: 20
diffShape: links-only
holdoutChecks: ["External links 🔗"]
oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}
monitor: {oracleRuns: 2, followUpWindow: 168h}
maxPerDay: 1
`), &want); err != nil {
		t.Fatal(err)
	}
	rc := r.Config.RepositoryFor("Smana/ai-native-ref")
	if rc == nil {
		t.Fatal("Smana/ai-native-ref not served")
	}
	if got := rc.Classes["dead-links"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("dead-links:\n got %+v\nwant %+v", got, want)
	}
	if len(rc.Classes) != 3 || !rc.Classes["docs-links"].Shadow {
		t.Fatalf("classes %+v", rc.Classes)
	}
	if strings.Join(rc.Bound, " ") != "docs-links revert docs dead-links" || len(rc.Bindings) != 4 || rc.Merge.MergerLogin == "" {
		t.Fatalf("bound %v, bindings %d, merge %+v", rc.Bound, len(rc.Bindings), rc.Merge)
	}
	b := binding(r, "ai-native-ref", "dead-links")
	if b == nil || !b.Accepted || !b.Served || b.PolicyGeneration != 3 || b.Mode != config.ModeShadow {
		t.Fatalf("outcome %+v", b)
	}
	if len(r.Bindings) != 4 || len(r.Accepted) != 5 {
		t.Fatalf("%d outcomes, %d accepted, want 4 and 5 (four policies, one Repository)", len(r.Bindings), len(r.Accepted))
	}
	if p, ok := r.Config.Policies["dead-links"]; !ok || p.Generation != 3 || len(r.Config.Policies) != 4 {
		t.Fatalf("policies %+v", r.Config.Policies)
	}
	if rc := r.Resolved[BindingKey{"ai-native-ref", "dead-links"}]; !reflect.DeepEqual(rc.Class, want) || rc.PolicyGeneration != 3 {
		t.Fatalf("resolved %+v", rc)
	}
}

// Correctness signals CS2: a live binding of a policy nothing checks, and that is not prose, is
// served in shadow with reason Unchecked; a prose one is served live, and audited by the gate.
func TestALiveUncheckedBindingIsServedInShadow(t *testing.T) {
	r, err := Assemble(file(t), append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: docs, mode: live, allowedFiles: ['^observability/.+\.ya?ml$'], holdoutChecks: [validate]}
`)))
	if err != nil {
		t.Fatal(err)
	}
	b := binding(r, "ai-native-ref", "docs")
	if b == nil || b.Accepted || !b.Served || b.Reason != config.ReasonUnchecked {
		t.Fatalf("outcome %+v", b)
	}
	if cl := r.Config.RepositoryFor("Smana/ai-native-ref").Classes["docs"]; cl.Live || !cl.Shadow {
		t.Fatalf("served %+v", cl)
	}

	r, err = Assemble(file(t), append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: docs, mode: live, allowedFiles: ['^docs/.+\.md$'], holdoutChecks: [validate]}
`)))
	if err != nil {
		t.Fatal(err)
	}
	if b, cl := binding(r, "ai-native-ref", "docs"), r.Config.RepositoryFor("Smana/ai-native-ref").Classes["docs"]; !b.Accepted || !cl.Live {
		t.Fatalf("prose: %+v %+v", b, cl)
	}
}

// B9: dead-links at generation 4 watches Flux. ai-native-ref has no fluxSource, so its binding
// alone is dropped (or keeps its last resolved class); runlore's serves generation 4.
func TestBindingIsolation(t *testing.T) {
	objs := specPolicies(t)
	objs[0].Generation = 4
	objs[0].Spec["monitor"] = y(t, "{oracleRuns: 2, followUpWindow: 168h, flux: {within: 30m}}")
	anr := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
	runlore := boundRepo(t, "runlore", "Smana/runlore", 1, anrBindings)
	runlore.Spec["merge"].(map[string]any)["fluxSource"] = "flux-system/flux-system"
	objs = append(objs, anr, runlore)

	r, err := Assemble(file(t), objs)
	if err != nil {
		t.Fatal(err)
	}
	b := binding(r, "ai-native-ref", "dead-links")
	if b == nil || b.Accepted || b.Served || b.Reason != config.ReasonMissingParameter || !strings.Contains(b.Message, "fluxSource") {
		t.Fatalf("ai-native-ref's dead-links: %+v", b)
	}
	rc := r.Config.RepositoryFor("Smana/ai-native-ref")
	if _, ok := rc.Classes["dead-links"]; ok || len(rc.Classes) != 2 {
		t.Fatalf("the dropped class must be absent, the others served: %v", rc.Classes)
	}
	if refused(r, KindRepository, "ai-native-ref") != "" || refused(r, KindMergePolicy, "dead-links") != "" {
		t.Fatalf("one binding never refuses its Repository or the policy: %+v", r.Refused)
	}
	if b := binding(r, "runlore", "dead-links"); b == nil || !b.Accepted || b.PolicyGeneration != 4 {
		t.Fatalf("runlore's dead-links: %+v", b)
	}
	if c := r.Config.RepositoryFor("Smana/runlore").Classes["dead-links"]; c.Monitor == nil || c.Monitor.Flux == nil || c.Monitor.Flux.Source != "flux-system/flux-system" {
		t.Fatalf("runlore's dead-links monitor: %+v", c.Monitor)
	}

	// The last resolved class is put back while the factory runs (D5).
	last := config.Class{Shadow: true, Description: "generation 3", AllowedFiles: []string{`^docs/.+\.md$`}}
	r, err = Assemble(file(t), objs, Options{LastResolved: map[BindingKey]ResolvedClass{
		{"ai-native-ref", "dead-links"}: {Class: last, PolicyGeneration: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	b = binding(r, "ai-native-ref", "dead-links")
	if b == nil || b.Accepted || !b.Served || b.PolicyGeneration != 3 || b.Reason != config.ReasonMissingParameter {
		t.Fatalf("with a last resolved class: %+v", b)
	}
	if got := r.Config.RepositoryFor("Smana/ai-native-ref").Classes["dead-links"]; got.Description != "generation 3" {
		t.Fatalf("served %+v, want the last resolved class", got)
	}
	if _, ok := r.Resolved[BindingKey{"ai-native-ref", "dead-links"}]; ok {
		t.Fatal("a class put back is not newly resolved")
	}
}

func TestBindingMissingRef(t *testing.T) {
	bad := classPolicy(t, "docs", 2, "live: true\n") // refused alone: the mode is the binding's
	for name, objs := range map[string][]Object{
		"absent":  specPolicies(t)[:3],
		"refused": append(specPolicies(t)[:3], bad),
	} {
		t.Run(name, func(t *testing.T) {
			bindings := strings.Replace(anrBindings, "- {name: docs, mode: disabled}", "- {name: docs, mode: shadow}", 1)
			r, err := Assemble(file(t), append(objs, boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, bindings)))
			if err != nil {
				t.Fatal(err)
			}
			b := binding(r, "ai-native-ref", "docs")
			if b == nil || b.Accepted || b.Served || b.Reason != v1alpha1.ReasonMissingRef {
				t.Fatalf("docs: %+v", b)
			}
			if refused(r, KindRepository, "ai-native-ref") != "" || r.Config.RepositoryFor("Smana/ai-native-ref") == nil {
				t.Fatalf("the Repository stays accepted: %+v", r.Refused)
			}
			if name == "refused" && refused(r, KindMergePolicy, "docs") != v1alpha1.ReasonInvalid {
				t.Fatalf("the policy is refused alone: %+v", r.Refused)
			}
		})
	}
}

func TestRefusedBindingNeverOutranksItsWrittenMode(t *testing.T) {
	last := config.Class{Live: true, AllowedFiles: []string{`^docs/.+\.md$`}, MaxModifiedLines: 20}
	for name, test := range map[string]struct {
		binding string
		objs    []Object
		mode    string
	}{
		"refused shadow": {"- {name: docs, mode: shadow, maxModifiedLines: 30}", specPolicies(t), config.ModeShadow},
		"disabled":       {"- {name: docs, mode: disabled, maxModifiedLines: 30}", specPolicies(t), config.ModeDisabled},
		"missing policy": {"- {name: docs, mode: shadow}", specPolicies(t)[:3], config.ModeDisabled},
	} {
		t.Run(name, func(t *testing.T) {
			bindings := strings.Replace(anrBindings, "- {name: docs, mode: disabled}", test.binding, 1)
			r, err := Assemble(file(t), append(test.objs, boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, bindings)),
				Options{LastResolved: map[BindingKey]ResolvedClass{{"ai-native-ref", "docs"}: {Class: last, PolicyGeneration: 1}}})
			if err != nil {
				t.Fatal(err)
			}
			cl, ok := r.Config.RepositoryFor("Smana/ai-native-ref").Classes["docs"]
			switch test.mode {
			case config.ModeShadow:
				if !ok || !cl.Shadow || cl.Live {
					t.Fatalf("refused shadow serves %+v, present %v", cl, ok)
				}
			case config.ModeDisabled:
				if ok {
					t.Fatalf("disabled or missing policy still serves %+v", cl)
				}
			}
		})
	}
}

// PR9: two adopted policies of one shape whose logins and branch prefixes overlap: the later binding
// in list order is refused, naming both.
func TestBindingAmbiguousAdoption(t *testing.T) {
	adopt := func(name, shape, login, branch string) Object {
		return classPolicy(t, name, 1, `
diffShape: `+shape+`
modifyOnly: true
allowedFiles: ['^renovate\.json$']
author: {adopt: {logins: ["`+login+`"], branches: ['`+branch+`']}}
`)
	}
	base := specPolicies(t)[1:3]
	for _, tc := range []struct {
		name, order, shapeB, refused string
	}{
		{"same shape", "a b", "semver-patch", "deps-b"},
		{"same shape, swapped", "b a", "semver-patch", "deps-a"},
		{"different shapes", "a b", "semver-minor", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := adopt("deps-a", "semver-patch", "renovate[bot]", "^renovate/")
			b := adopt("deps-b", tc.shapeB, "Renovate[bot]", "^renovate/deps-")
			bindings := "- {name: docs-links, mode: shadow, holdoutChecks: [validate]}\n- {name: revert, mode: shadow, holdoutChecks: [validate]}\n"
			for _, n := range strings.Fields(tc.order) {
				bindings += "- {name: deps-" + n + `, mode: shadow}` + "\n"
			}
			r, err := Assemble(file(t), append(slicesClone(base), a, b, boundRepo(t, "maku", "Smana/maku", 1, bindings)))
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range []string{"deps-a", "deps-b"} {
				o := binding(r, "maku", n)
				switch {
				case n == tc.refused && (o.Reason != config.ReasonAmbiguousAdoption || o.Served ||
					!strings.Contains(o.Message, "deps-a") || !strings.Contains(o.Message, "deps-b")):
					t.Fatalf("%s: %+v", n, o)
				case n != tc.refused && !o.Accepted:
					t.Fatalf("%s: %+v", n, o)
				}
			}
		})
	}
}

func slicesClone(o []Object) []Object { return append([]Object(nil), o...) }

func TestCatalogCutoverSkipsImpliedBindings(t *testing.T) {
	r := boundRepo(t, "cutover", "Smana/cutover", 1, "")
	r.Spec["classAuthority"] = config.ClassAuthorityRepository
	delete(r.Spec, "mergePolicies")
	objs := []Object{r,
		{Kind: KindMergePolicy, Name: "docs-links", Catalog: true, Spec: map[string]any{}},
		{Kind: KindMergePolicy, Name: "revert", Catalog: true, Spec: map[string]any{}},
	}
	got, err := Assemble(file(t), objs)
	if err != nil {
		t.Fatalf("cutover with the catalog on: %v; refused %+v", err, got.Refused)
	}
	rc := got.Config.RepositoryFor("Smana/cutover")
	if rc == nil || len(rc.Classes) != 0 || len(got.Bindings) != 0 {
		t.Fatalf("repository %+v, implied outcomes %+v", rc, got.Bindings)
	}
}

// B14: the guardrails cap every binding.
func TestBindingGuardrails(t *testing.T) {
	f := strings.Replace(string(file(t)), "evaluation:", "mergeGuardrails: {maxPerDay: 1}\nevaluation:", 1)
	r, err := Assemble([]byte(f), append(specPolicies(t), boundRepo(t, "maku", "Smana/maku", 1, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate], maxPerDay: 2}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
`)))
	if err != nil {
		t.Fatal(err)
	}
	if b := binding(r, "maku", "docs-links"); b.Reason != config.ReasonGuardrailMismatch {
		t.Fatalf("docs-links: %+v", b)
	}
}

// B9: a refused policy never refuses a Repository. Its last good generation, put back by the
// caller, keeps serving every consumer; without one, each binding is MissingRef.
func TestABadPolicyNeverRefusesARepository(t *testing.T) {
	objs := append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, anrBindings))
	good := objs[0]
	bad := classPolicy(t, "dead-links", 4, "live: true\noracle: {probe: dead-links, maxFindings: 10}\n")
	objs[0] = bad
	r, err := Assemble(file(t), objs)
	if err != nil {
		t.Fatal(err)
	}
	if refused(r, KindMergePolicy, "dead-links") != v1alpha1.ReasonInvalid || refused(r, KindRepository, "ai-native-ref") != "" {
		t.Fatalf("refused %+v", r.Refused)
	}
	if b := binding(r, "ai-native-ref", "dead-links"); b.Reason != v1alpha1.ReasonMissingRef {
		t.Fatalf("no last good: %+v", b)
	}
	objs[0] = good // the caller's D5
	r, err = Assemble(file(t), objs)
	if err != nil {
		t.Fatal(err)
	}
	if b := binding(r, "ai-native-ref", "dead-links"); !b.Accepted || b.PolicyGeneration != 3 {
		t.Fatalf("the last good generation serves: %+v", b)
	}
}

// B9, B14 (review of #522): a last resolved class put back is checked again under the current
// catalogue and merge. One that no longer holds is dropped, never handed to Parse, where it would
// refuse the whole Repository.
func overPolicyRepo(t *testing.T) (Object, []Object) {
	bindings := strings.Replace(anrBindings, "- {name: docs, mode: disabled}", "- {name: docs, mode: shadow, maxModifiedLines: 30}", 1)
	policies := specPolicies(t)
	policies[3] = classPolicy(t, "docs", 1, "maxModifiedLines: 20\n")
	return boundRepo(t, "maku", "Smana/maku", 1, bindings), policies
}

func TestPutBackClassIsRechecked(t *testing.T) {
	// The docs binding is OverPolicy, so its last class may be put back at shadow.
	for _, tc := range []struct {
		name   string
		file   func(string) string
		merge  func(map[string]any)
		last   config.Class
		served bool
		check  func(*testing.T, config.Class)
	}{
		{name: "live without allowedFiles once policyBot is off", last: config.Class{Live: true, HoldoutChecks: []string{"validate"}},
			merge: func(m map[string]any) { m["policyBot"] = false; m["gateStatus"] = true }},
		{name: "unbounded in shadow", last: config.Class{Shadow: true}},
		{name: "a cap over a tightened guardrail", last: config.Class{Shadow: true, MaxPerDay: 2, AllowedFiles: []string{`^docs/.+\.md$`}}, served: true,
			file: func(f string) string {
				return strings.Replace(f, "evaluation:", "mergeGuardrails: {maxPerDay: 1}\nevaluation:", 1)
			},
			check: func(t *testing.T, c config.Class) {
				if c.MaxPerDay != 1 {
					t.Fatalf("maxPerDay %d, want the clamped guardrail's 1", c.MaxPerDay)
				}
			}},
		{name: "an unset cap inherits the guardrail", last: config.Class{Shadow: true, AllowedFiles: []string{`^docs/.+\.md$`}}, served: true,
			file: func(f string) string {
				return strings.Replace(f, "evaluation:", "mergeGuardrails: {maxPerDay: 1}\nevaluation:", 1)
			},
			check: func(t *testing.T, c config.Class) {
				if c.MaxPerDay != 1 {
					t.Fatalf("maxPerDay %d, want the guardrail's 1", c.MaxPerDay)
				}
			}},
		{name: "a class that still holds", last: config.Class{Shadow: true, AllowedFiles: []string{`^docs/.+\.md$`}}, served: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := string(file(t))
			if tc.file != nil {
				f = tc.file(f)
			}
			r, policies := overPolicyRepo(t)
			if tc.merge != nil {
				tc.merge(r.Spec["merge"].(map[string]any))
			}
			res, err := Assemble([]byte(f), append(policies, r), Options{LastResolved: map[BindingKey]ResolvedClass{
				{"maku", "docs"}: {Class: tc.last, PolicyGeneration: 1}}})
			if err != nil {
				t.Fatal(err, res.Refused)
			}
			if refused(res, KindRepository, "maku") != "" {
				t.Fatalf("a stale last class refused the Repository: %+v", res.Refused)
			}
			b := binding(res, "maku", "docs")
			c, ok := res.Config.RepositoryFor("Smana/maku").Classes["docs"]
			if b.Served != tc.served || ok != tc.served || b.Reason != config.ReasonOverPolicy {
				t.Fatalf("served %v (class present %v), want %v: %+v", b.Served, ok, tc.served, b)
			}
			if !tc.served && !strings.Contains(b.Message, "last resolved class no longer holds") {
				t.Fatalf("message %q must say why the last class is not served", b.Message)
			}
			if tc.check != nil {
				tc.check(t, c)
			}
		})
	}
}

// A refused binding's message does not claim nothing was served when a last class is put back.
func TestRefusedBindingMessageWithAPutBack(t *testing.T) {
	r, policies := overPolicyRepo(t)
	got, err := Assemble(file(t), append(policies, r),
		Options{LastResolved: map[BindingKey]ResolvedClass{{"maku", "docs"}: {Class: config.Class{Shadow: true, AllowedFiles: []string{`^docs/.+\.md$`}}, PolicyGeneration: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if b := binding(got, "maku", "docs"); !b.Served || strings.Contains(b.Message, "none was served") {
		t.Fatalf("outcome %+v", b)
	}
}

// bound and bindings are Assemble's alone: the config file's own entries may not carry them.
func TestFileEntriesCannotCarryBindings(t *testing.T) {
	for _, k := range []string{"bound: [docs-links, revert]", "bindings: [{name: docs-links, mode: shadow}]"} {
		f := strings.Replace(string(file(t)), "    triggerLabel: factory/ready\n", "    triggerLabel: factory/ready\n    "+k+"\n", 1)
		if _, err := Assemble([]byte(f), nil); err == nil || !strings.Contains(err.Error(), "set by the factory from Repository objects") {
			t.Errorf("%s in the file: %v", k, err)
		}
	}
}

// MR9: a MergePolicy carrying removed workflow fields is refused alone, leaving its consumer accepted.
func TestAPolicyWithRemovedWorkflowFieldsIsRefused(t *testing.T) {
	r, err := Assemble(file(t), append(specPolicies(t)[:3:3], classPolicy(t, "docs", 1, "harness: standard\nharnessAllowed: [careful]\n"),
		boundRepo(t, "maku", "Smana/maku", 1, anrBindings)))
	if err != nil {
		t.Fatal(err)
	}
	if x := refusal(r, KindMergePolicy, "docs"); x == nil || x.Reason != v1alpha1.ReasonInvalid {
		t.Fatalf("docs: %+v", x)
	}
	if refused(r, KindRepository, "maku") != "" {
		t.Fatalf("consumer refused: %+v", r.Refused)
	}
}

// MR7 and MT1: a policy above a default guardrail stays bound with its cap clamped to the default.
func TestPolicyAboveDefaultGuardrailIsClamped(t *testing.T) {
	big := classPolicy(t, "docs", 2, "allowedFiles: ['^.+\\.md$']\nmaxModifiedLines: 400\n")
	r, err := Assemble(file(t), append(specPolicies(t)[:3:3], big, boundRepo(t, "maku", "Smana/maku", 1, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: docs, mode: shadow}
`)))
	if err != nil {
		t.Fatal(err)
	}
	if refused(r, KindMergePolicy, "docs") != "" {
		t.Fatalf("the policy alone was refused: %+v", r.Refused)
	}
	b := binding(r, "maku", "docs")
	if b == nil || !b.Accepted || !b.Served {
		t.Fatalf("docs: %+v", b)
	}
	// The policy's 400-line cap clamps to 300; the other defaults reach the class too.
	c := r.Config.RepositoryFor("Smana/maku").Classes["docs"]
	if c.MaxModifiedLines != 300 || c.MaxPatchFiles != 10 || c.MaxPerDay != 5 || !slices.Contains(c.ProtectedFiles, `^CODEOWNERS$`) {
		t.Fatalf("docs under the defaults: %+v", c)
	}
}

func TestLegacyLiveRevertBindingSetsAutoRevert(t *testing.T) {
	r, err := Assemble(file(t), append(specPolicies(t), boundRepo(t, "maku", "Smana/maku", 1, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: live, holdoutChecks: [validate]}
`)))
	if err != nil {
		t.Fatal(err)
	}
	rc := r.Config.RepositoryFor("Smana/maku")
	if rc == nil || !rc.Merge.AutoRevert || !rc.Classes["revert"].Live {
		t.Fatalf("%+v", rc)
	}
}
