// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/renderproof"
)

var head = strings.Repeat("a", 40)

func proofOf(t *testing.T, unseen []string, changes ...renderproof.Change) []byte {
	t.Helper()
	// Parse refuses a null list, so an empty one is written [].
	b, err := json.Marshal(renderproof.Report{Version: 1, Head: head, Base: strings.Repeat("b", 40),
		Changes: append([]renderproof.Change{}, changes...), Unseen: append([]string{}, unseen...)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var (
	image = renderproof.Change{Object: "apps/v1/Deployment/a/b", Op: "changed", Field: "spec.template.spec.containers[].image", From: "r/a:1", To: "r/a:2"}
	verb  = renderproof.Change{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/op", Op: "changed", Field: "rules[].verbs[]"}
	label = renderproof.Change{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/op", Op: "changed", Field: "metadata.labels[helm.sh/chart]", From: "a-1", To: "a-2"}
	crd   = renderproof.Change{Object: "apiextensions.k8s.io/v1/CustomResourceDefinition/-/x", Op: "added"}
)

func render(t *testing.T, in updates, proofs map[int][]byte) string {
	t.Helper()
	var b strings.Builder
	if err := page(&b, in, func(n int) []byte { return proofs[n] }); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestThePageCountsWhatTheGateWouldSay(t *testing.T) {
	in := updates{Repository: "o/r", Elsewhere: 3, KubeVersion: "v1.34.0"}
	proofs := map[int][]byte{}
	for i, p := range [][]byte{
		proofOf(t, nil, image, label), proofOf(t, nil, image), proofOf(t, nil, image), proofOf(t, nil, image), proofOf(t, nil, image),
		proofOf(t, nil, image, verb), proofOf(t, nil, verb, crd),
		proofOf(t, nil, crd), proofOf(t, []string{"source.toolkit.fluxcd.io/v1/GitRepository/f/git"}),
	} {
		in.Updates = append(in.Updates, update{Number: i + 1, Title: "bump `x`\n@all", Head: head, Alone: i%2 == 1, ClusterValues: i == 0, Generated: i > 5})
		proofs[i+1] = p
	}
	in.Updates = append(in.Updates, update{Number: 10, NotRendered: "its registry needs a login"})
	got := render(t, in, proofs)
	for _, want := range []string{
		"# What the last 10 updates of o/r changed, once rendered\n",
		"Of your last 10 updates that touched a Kubernetes manifest, 5 changed only versions once rendered, 2 changed permissions, and 1 cannot be judged. Renovate merged 1 of the 2 permission changes alone.",
		"Updates merged by branch automerge have no pull request, so they are missing here.",
		"| Changed only versions | 5 | 2 |", "| Changed permissions | 2 | 1 |", "| Changed something else | 1 | 1 |",
		"| Cannot be judged | 1 | 0 |", "| **Could not be rendered** | 1 | 0 |",
		"- [#6](https://github.com/o/r/pull/6) `bump x@all`: `ClusterRole op` (`rules[].verbs[]`), merged by Renovate alone",
		"`CustomResourceDefinition`, from a chart that generates new values at each render, merged by Renovate alone", "it moves a Git reference, and this page does not open what that points to (`GitRepository git`)", "its registry needs a login",
		"- 1 updates were rendered without some of their settings, which a `HelmRelease` reads from a `ConfigMap` or a `Secret` in the cluster.", "- 1 of the updates under \"Changed something else\" come from a chart",
		"- 3 other updates of the same period touched no manifest",
		"- Charts are rendered for Helm's default Kubernetes version (v1.34.0), not the cluster's, so a part that a chart includes only for some versions can differ.",
		"Plain manifests are compared as written",
		"- This page assumes the cluster is not OpenShift: what a chart does only there is not compared.", "`helm template`", "may be suspended, or used by no cluster",
		"A chart's `crds/` folder is compared as Flux applies it on upgrade: new definitions by default, changes to existing ones only with `upgrade.crds: CreateReplace`.",
		"anything a chart creates only when the cluster offers a certain API is not compared",
		"the only differences are image tags or digests (same image name), version labels and the chart's version. Any such change counts, including a downgrade or a major version.",
		"A version written anywhere else, such as an environment variable, an annotation or a separate `tag` field, counts as \"something else\".",
		"`Role`, `ClusterRole`, `RoleBinding` and `ClusterRoleBinding` only",
		"**Cannot be judged**: the update moves something this page does not open (a Git reference, a file that is not a Kubernetes manifest), or the render may miss settings or values the cluster uses.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q:\n%s", want, got)
		}
	}
}

// A page over partial data opens with what is missing, and a page over little data says so.
func TestThePageClaimsNothingItCannot(t *testing.T) {
	many := updates{Repository: "o/r"}
	proofs := map[int][]byte{}
	for i := range 12 {
		u := update{Number: i, Head: head}
		if i < 5 {
			u.NotRendered = "helm template failed"
		} else {
			proofs[i] = proofOf(t, nil, image)
		}
		many.Updates = append(many.Updates, u)
	}
	got := render(t, many, proofs)
	if !strings.Contains(got, "Helm's default Kubernetes version, not the cluster's") {
		t.Errorf("a version nobody read is not named:\n%s", got)
	}
	if !strings.Contains(got, "**5 of these 12 updates could not be rendered**") || strings.Contains(got, "Of your last") {
		t.Errorf("5 of 12 unrendered:\n%s", got)
	}
	many.Updates = many.Updates[4:] // 1 of 8
	if got = render(t, many, proofs); !strings.Contains(got, "too few to say anything") || strings.Contains(got, "Of your last") {
		t.Errorf("8 updates:\n%s", got)
	}
	many.Updates = append(many.Updates, many.Updates[1:]...) // 1 of 15, none on permissions
	if got = render(t, many, proofs); !strings.Contains(got, "0 changed permissions, and 0 cannot be judged. Renovate merged 0 of the 0 permission changes alone.") {
		t.Errorf("zero is printed as zero:\n%s", got)
	}
	if line, _ := classify(update{Head: strings.Repeat("c", 40)}, proofOf(t, nil, image)); line != notRendered {
		t.Errorf("another commit's proof: line %d", line)
	}
}

// What the render did not fully know is never "only versions", and a changed permission is one
// whatever else was not seen.
func TestAnUpdateWithUnknownInputsIsNotCountedAsVersions(t *testing.T) {
	doubts := []string{"a patch of the repository reaches it"}
	for _, c := range []struct {
		name   string
		doubts []string
		proof  []byte
		line   int
		says   string
	}{
		{"versions only", nil, proofOf(t, nil, image), versions, ""},
		{"versions only, a patch reaches the release", doubts, proofOf(t, nil, image), unseen, "a patch of the repository reaches it"},
		{"every reason is said in full", []string{strings.Repeat("a", 80), strings.Repeat("b", 80)}, proofOf(t, nil, image), unseen, strings.Repeat("b", 80)},
		{"permissions, a patch reaches the release", doubts, proofOf(t, nil, verb), permissions, "`ClusterRole op`"},
		{"permissions beside a source nobody sees behind", nil, proofOf(t, []string{"file/File/-/x.sh"}, verb), permissions, "`ClusterRole op`"},
		{"something else beside an uncompared file", nil, proofOf(t, []string{"file/File/-/x.sh"}, crd), unseen, "not compared: `File x.sh`"},
		{"nothing in the comparison", nil, proofOf(t, nil), unseen, "nothing in the comparison shows what it did"},
	} {
		t.Run(c.name, func(t *testing.T) {
			line, what := classify(update{Head: head, Doubts: c.doubts}, c.proof)
			if line != c.line || !strings.Contains(what, c.says) {
				t.Errorf("line %d, %q", line, what)
			}
		})
	}
	got := render(t, updates{Repository: "o/r", Updates: []update{{Number: 1, Head: head, Doubts: doubts}}},
		map[int][]byte{1: proofOf(t, nil, verb)})
	for _, want := range []string{"rendered without all its inputs", "- 1 of the updates under \"Changed permissions\" or \"Changed something else\" were rendered without all their inputs"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q:\n%s", want, got)
		}
	}
}
