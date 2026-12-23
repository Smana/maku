// SPDX-License-Identifier: Apache-2.0

package renderproof

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

const (
	head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	base = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func raw(t *testing.T, r Report) []byte {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseRefusesWhatItCannotTrust(t *testing.T) {
	ok := Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/ConfigMap/a/b", Op: OpAdded}}}
	if _, err := Parse(raw(t, ok), head); err != nil {
		t.Fatalf("a good report: %v", err)
	}
	many := ok
	many.Changes = make([]Change, MaxChanges+1)
	for i := range many.Changes {
		many.Changes[i] = Change{Object: "v1/ConfigMap/a/b", Op: OpAdded}
	}
	for name, c := range map[string]struct {
		raw  []byte
		want string
	}{
		"another version":     {raw(t, Report{Version: 2, Head: head, Base: base}), "version 2"},
		"another commit":      {raw(t, Report{Version: 1, Head: base, Base: base}), "another commit"},
		"no commit":           {raw(t, Report{Version: 1, Head: "x", Base: base}), "40 hex"},
		"a truncated report":  {raw(t, Report{Version: 1, Head: head, Base: base, Truncated: true}), "truncated"},
		"too many changes":    {raw(t, many), "too many"},
		"an unknown field":    {[]byte(`{"version":1,"allowed":true}`), "unknown field"},
		"two values":          {append(raw(t, ok), []byte(` {}`)...), "more than one"},
		"too large":           {[]byte(strings.Repeat(" ", MaxBytes+1)), "at most"},
		"an unknown op":       {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: "moved"}}}), "no change"},
		"a change of nothing": {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: OpChanged}}}), "no change"},
		"no object":           {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "x", Op: OpAdded}}}), "names no object"},
		"a long name":         {raw(t, Report{Version: 1, Head: head, Base: base, Unseen: []string{strings.Repeat("x", maxText+1)}}), "out of bounds"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(c.raw, head); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestJudge(t *testing.T) {
	const (
		deploy  = "apps/v1/Deployment/cnpg-system/cnpg"
		role    = "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg"
		release = "helm.toolkit.fluxcd.io/v2/HelmRelease/cnpg-system/cnpg"
		oci     = "source.toolkit.fluxcd.io/v1/OCIRepository/flux-system/cnpg"
	)
	img := "spec.template.spec.containers[].image"
	for name, c := range map[string]struct {
		allow   string
		changes []Change
		unseen  []string
		want    string
	}{
		"an update the render does not show": {allow: "versions", want: ReasonUnseen},
		"nothing changed":                    {allow: "none"},
		"nothing may change":                 {allow: "none", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2"}}, want: ReasonFields},
		"an image tag":                       {allow: "versions", changes: []Change{{deploy, OpChanged, img, "ghcr.io/a/b:1.30.1", "ghcr.io/a/b:1.30.2"}}},
		"an image digest":                    {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1@sha256:0", "a/b:2@sha256:1"}}},
		"a registry with a port":             {allow: "versions", changes: []Change{{deploy, OpChanged, img, "r.io:5000/b:1", "r.io:5000/b:2"}}},
		"an image moved to another registry": {allow: "versions", changes: []Change{{deploy, OpChanged, img, "ghcr.io/a/b:1", "evil.io/a/b:2"}}, want: ReasonFields},
		"an image that loses its tag":        {allow: "versions", changes: []Change{{deploy, OpChanged, img, "r.io:5000/b:1", "r.io:5000/b"}}, want: ReasonFields},
		"a field that ends in image's name":  {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.myimage", "a:1", "a:2"}}, want: ReasonFields},
		"a version label":                    {allow: "versions", changes: []Change{{role, OpChanged, "metadata.labels[app.kubernetes.io/version]", "1", "2"}}},
		"a pod template's chart label":       {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.template.metadata.labels[helm.sh/chart]", "a-1", "a-2"}}},
		"another label":                      {allow: "versions", changes: []Change{{role, OpChanged, "metadata.labels[team]", "1", "2"}}, want: ReasonFields},
		"a version label in a selector":      {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.selector.matchLabels[version]", "1", "2"}}, want: ReasonFields},
		"a permission":                       {allow: "versions", changes: []Change{{Object: role, Op: OpChanged, Field: "rules[].verbs[]"}}, want: ReasonFields},
		"an object added":                    {allow: "versions", changes: []Change{{Object: role, Op: OpAdded}}, want: ReasonFields},
		"an object removed":                  {allow: "versions", changes: []Change{{Object: role, Op: OpRemoved}}, want: ReasonFields},
		"a chart's version":                  {allow: "versions", changes: []Change{{release, OpChanged, "spec.chart.spec.version", "1", "2"}}},
		"a chart version nobody rendered":    {allow: "versions", changes: []Change{{release, OpChanged, "spec.chart.spec.version", "1", "2"}}, unseen: []string{release}, want: ReasonUnseen},
		"an OCI chart's tag":                 {allow: "versions", changes: []Change{{oci, OpChanged, "spec.ref.tag", "1", "2"}}},
		"a value the script withheld":        {allow: "versions", changes: []Change{{Object: deploy, Op: OpChanged, Field: img}}, want: ReasonFields},
		"an unseen source, whatever else":    {allow: "versions", unseen: []string{"source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"}, want: ReasonUnseen},
		"an unknown word allows nothing":     {allow: "all", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2"}}, want: ReasonFields},
	} {
		t.Run(name, func(t *testing.T) {
			got := Judge(Report{Changes: c.changes, Unseen: c.unseen}, c.allow)
			if got.Reason != c.want {
				t.Fatalf("Judge = %+v, want %q", got, c.want)
			}
		})
	}
}

func TestDetailNamesObjectsAndStaysInert(t *testing.T) {
	r := Report{Changes: []Change{
		{Object: "apps/v1/Deployment/infrastructure/cloudnative-pg", Op: OpChanged, Field: "spec.template.spec.containers[].env[].value"},
		{Object: "apps/v1/Deployment/infrastructure/cloudnative-pg", Op: OpChanged, Field: "spec.replicas"},
		{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg", Op: OpChanged, Field: "rules[].verbs[]"},
	}}
	if got, want := Judge(r, config.ProofAllowVersions).Detail(),
		"the rendered manifests change more than versions: `ClusterRole cloudnative-pg` (`rules[].verbs[]`), "+
			"`Deployment cloudnative-pg` (`spec.template.spec.containers[].env[].value` and 1 more)"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	var many Report
	for i := range 9 {
		many.Changes = append(many.Changes, Change{Object: fmt.Sprintf("v1/Service/a/s%d", i), Op: OpAdded})
	}
	if got := Judge(many, config.ProofAllowVersions).Detail(); !strings.HasSuffix(got, "`Service s4` (added) and 4 more") {
		t.Errorf("Detail = %q", got)
	}
	evil := Report{Unseen: []string{"v1/GitRepository/a/x`\n\n@everyone\u202e"}}
	if got, want := Judge(evil, config.ProofAllowVersions).Detail(), "the render cannot see behind `GitRepository x@everyone`"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	if got, want := Judge(Report{}, config.ProofAllowVersions).Detail(), "the rendered manifests show nothing of this update"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	held := Report{Changes: []Change{{"apps/v1/Deployment/a/b", OpChanged, "spec.template.spec.containers[].image", "a:1", "a:2"}}}
	if got, want := Judge(held, config.ProofAllowVersions).Detail(), "rendered manifests: 1 object changed, versions only"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
}
