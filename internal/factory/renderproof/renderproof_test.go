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
	// Every key is there and none is null: a nil list is written empty.
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	if r.Unseen == nil {
		r.Unseen = []string{}
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// doc is a report written by hand: a good head, then the changes and unseen members.
func doc(changes, unseen string) []byte {
	members := []string{`"version":1`, `"head":"` + head + `"`, `"base":"` + base + `"`, `"truncated":false`}
	for _, m := range []string{changes, unseen} {
		if m != "" {
			members = append(members, m)
		}
	}
	return []byte("{" + strings.Join(members, ",") + "}")
}

const okChange = `{"object":"v1/A/b/c","op":"changed","field":"x.image","from":"a:1","to":"a:2"}`

func TestParseRefusesWhatItCannotTrust(t *testing.T) {
	ok := Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/ConfigMap/a/b", Op: OpAdded}}, Unseen: []string{}}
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
		"another version":                {raw(t, Report{Version: 2, Head: head, Base: base}), "version 2"},
		"another commit":                 {raw(t, Report{Version: 1, Head: base, Base: base}), "another commit"},
		"no commit":                      {raw(t, Report{Version: 1, Head: "x", Base: base}), "40 hex"},
		"a truncated report":             {raw(t, Report{Version: 1, Head: head, Base: base, Truncated: true}), "truncated"},
		"too many changes":               {raw(t, many), "too many"},
		"an unknown field":               {[]byte(`{"version":1,"allowed":true}`), "unknown field"},
		"two values":                     {append(raw(t, ok), []byte(` {}`)...), "more than one"},
		"too large":                      {[]byte(strings.Repeat(" ", MaxBytes+1)), "at most"},
		"an unknown op":                  {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: "moved"}}}), "no change"},
		"a change of nothing":            {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: OpChanged}}}), "no change"},
		"no object":                      {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "x", Op: OpAdded}}}), "names no object"},
		"a long name":                    {raw(t, Report{Version: 1, Head: head, Base: base, Unseen: []string{strings.Repeat("x", maxText+1)}}), "out of bounds"},
		"no unseen key":                  {doc(`"changes":[`+okChange+`]`, ""), "missing"},
		"null unseen":                    {doc(`"changes":[`+okChange+`]`, `"unseen":null`), "null"},
		"no changes key":                 {doc("", `"unseen":[]`), "missing"},
		"changes twice":                  {doc(`"changes":[],"changes":[`+okChange+`]`, `"unseen":[]`), "twice"},
		"unseen twice":                   {doc(`"changes":[]`, `"unseen":["v1/A/b/c"],"unseen":[]`), "twice"},
		"truncated twice":                {doc(`"truncated":true,"changes":[]`, `"unseen":[]`), "twice"},
		"a key in the wrong case":        {doc(`"Changes":[]`, `"unseen":[]`), "unknown field"},
		"a change inheriting from/to":    {doc(`"changes":[`+okChange+`],"changes":[{"object":"v1/A/b/c","op":"changed","field":"x.image"}]`, `"unseen":[]`), "twice"},
		"a key twice in a change":        {doc(`"changes":[{"object":"v1/A/b/c","op":"added","op":"removed"}]`, `"unseen":[]`), "twice"},
		"an unknown key in a change":     {doc(`"changes":[{"object":"v1/A/b/c","op":"added","ok":"y"}]`, `"unseen":[]`), "unknown field"},
		"a change's key in another case": {doc(`"changes":[{"Object":"v1/A/b/c","op":"added"}]`, `"unseen":[]`), "unknown field"},
		"a null in a change":             {doc(`"changes":[{"object":"v1/A/b/c","op":"added","field":null}]`, `"unseen":[]`), "wrong type"},
		"a null change":                  {doc(`"changes":[null]`, `"unseen":[]`), "not an object"},
		"a value of the wrong type":      {doc(`"changes":{}`, `"unseen":[]`), "wrong type"},
		"base equal to head":             {raw(t, Report{Version: 1, Head: head, Base: head}), "same commit"},
		"invalid UTF-8":                  {doc(`"changes":[]`, "\"unseen\":[\"a\xff\"]"), "UTF-8"},
		"five slashes":                   {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "a/v1/K/n/x/y", Op: OpAdded}}}), "names no object"},
		"a lone surrogate in an object":  {doc(`"changes":[{"object":"v1/A/b/c\ud800","op":"added"}]`, `"unseen":[]`), "undecodable"},
		"a lone surrogate in a field":    {doc(`"changes":[{"object":"v1/A/b/c","op":"changed","field":"x\ud800"}]`, `"unseen":[]`), "undecodable"},
		"a lone surrogate in from":       {doc(`"changes":[{"object":"v1/A/b/c","op":"changed","field":"x.image","from":"a/b\ud800:1","to":"a/b:2"}]`, `"unseen":[]`), "undecodable"},
		"a lone surrogate in to":         {doc(`"changes":[{"object":"v1/A/b/c","op":"changed","field":"x.image","from":"a/b:1","to":"a/b\ud801:2"}]`, `"unseen":[]`), "undecodable"},
		"a lone surrogate in unseen":     {doc(`"changes":[]`, `"unseen":["a\udfff"]`), "undecodable"},
		"a replacement character":        {doc(`"changes":[]`, "\"unseen\":[\"a\ufffd\"]"), "undecodable"},
		"a lone surrogate in head":       {[]byte(`{"version":1,"head":"\ud800","base":"` + base + `","truncated":false,"changes":[],"unseen":[]}`), "undecodable"},
		"a lone surrogate in base":       {[]byte(`{"version":1,"head":"` + head + `","base":"\ud800","truncated":false,"changes":[],"unseen":[]}`), "undecodable"},
		"a lone surrogate in a key":      {doc(`"changes":[]`, `"unseen\ud800":[]`), "unknown field"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(c.raw, head); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// A later task logs Parse's error: it never holds the report's own text.
func TestParseErrorsQuoteNothing(t *testing.T) {
	long := "@everyone" + strings.Repeat("A", 100_000)
	for name, in := range map[string][]byte{
		"a key":         []byte(`{"` + long + `":1}`),
		"a key twice":   []byte(`{"` + long + `":1,"` + long + `":2}`),
		"a change's":    doc(`"changes":[{"`+long+`":"x"}]`, `"unseen":[]`),
		"a value":       []byte(`{"version":"` + long + `"}`),
		"a huge number": []byte(`{"version":` + strings.Repeat("9", 100_000) + `}`),
		"not JSON":      []byte(`{"version":@everyone}`),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(in, head)
			if err == nil || len(err.Error()) > 100 || strings.Contains(err.Error(), "@") || strings.Contains(err.Error(), "999") {
				t.Fatalf("err = %.200v", err)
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
		"a tag that gains a digest":          {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2@sha256:1"}}},
		"an image that loses its digest":     {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1@sha256:0", "a/b:2"}}, want: ReasonFields},
		"an empty tag":                       {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:"}}, want: ReasonFields},
		"an empty tag before":                {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:", "a/b:2"}}, want: ReasonFields},
		"an empty digest":                    {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b@sha256:0", "a/b@"}}, want: ReasonFields},
		"a digest with no algorithm":         {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2@abc"}}, want: ReasonFields},
		"a digest that is not hex":           {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b@sha256:0", "a/b@sha256:z"}}, want: ReasonFields},
		"a tag that is no tag":               {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:<no value>"}}, want: ReasonFields},
		"a tag over 128 characters":          {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:" + strings.Repeat("1", 129)}}, want: ReasonFields},
		"an image that did not move":         {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:1"}}, want: ReasonFields},
		"an older, major version":            {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:2.0.0", "a/b:1.0.0"}}},
		"a version label that did not move":  {allow: "versions", changes: []Change{{role, OpChanged, "metadata.labels[version]", "1", "1"}}, want: ReasonFields},
		"an object's own version label":      {allow: "versions", changes: []Change{{deploy, OpChanged, "metadata.labels[version]", "1", "2"}}},
		"an object's own chart label":        {allow: "versions", changes: []Change{{deploy, OpChanged, "metadata.labels[chart]", "a-1", "a-2"}}},
		"a pod's version label":              {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.template.metadata.labels[version]", "stable", "canary"}}, want: ReasonFields},
		"a job's chart label":                {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.jobTemplate.metadata.labels[chart]", "a-1", "a-2"}}, want: ReasonFields},
		"a cron pod's version label":         {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.jobTemplate.spec.template.metadata.labels[version]", "1", "2"}}, want: ReasonFields},
		"a pod's app version label":          {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.template.metadata.labels[app.kubernetes.io/version]", "1", "2"}}},
		"another group's HelmRelease":        {allow: "versions", changes: []Change{{"evil.io/v1/HelmRelease/a/b", OpChanged, "spec.chart.spec.version", "1", "2"}}, want: ReasonFields},
		"another group's OCIRepository":      {allow: "versions", changes: []Change{{"evil.io/v1/OCIRepository/a/b", OpChanged, "spec.ref.tag", "1", "2"}}, want: ReasonFields},
		"an unknown word, nothing changed":   {allow: "all", want: ReasonFields},
		"no word, nothing changed":           {want: ReasonFields},
		"a word in another case":             {allow: "Versions", want: ReasonFields},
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

func TestDetailReadsFileNamesAsPeopleDo(t *testing.T) {
	unseen := Report{Unseen: []string{"file/File/-/docs%2Fa%255C%5Cb.md"}}
	if got, want := Judge(unseen, config.ProofAllowVersions).Detail(), "the render cannot see behind `File docs/a%5C\\b.md`"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	changed := Report{Changes: []Change{{Object: "file/File/-/docs%2F0.md", Op: OpChanged, Field: "content"}}}
	if got, want := Judge(changed, config.ProofAllowNone).Detail(), "the rendered manifests are not identical: `File docs/0.md` (`content`)"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
}

func TestInertIsNeverEmpty(t *testing.T) {
	for _, s := range []string{"", "`", "\u200b\n"} {
		if got := Inert(s); got != "(unprintable)" {
			t.Errorf("Inert(%q) = %q", s, got)
		}
	}
}

func TestDetailOfAnUnknownWord(t *testing.T) {
	if got, want := Judge(Report{}, "all").Detail(), "the policy's proof allows a word Maku does not know"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
}

// The script names what it can and ends with "and N more": Detail's figure counts those N.
func TestDetailCountsWhatTheScriptDidNotName(t *testing.T) {
	sources := func(n int, last string) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("v1/GitRepository/a/s%d", i))
		}
		return append(out, last)
	}
	for name, c := range map[string]struct {
		unseen []string
		suffix string
	}{
		"added to the ones cut here": {sources(7, "and 12 more"), "`GitRepository s4` and 14 more"},
		"none cut here":              {sources(2, "and 12 more"), "`GitRepository s1` and 12 more"},
		"no number":                  {sources(7, "and many more"), "`GitRepository s4` and more"},
		"a negative number":          {sources(7, "and -3 more"), "`GitRepository s4` and more"},
		"zero":                       {sources(2, "and 0 more"), "`GitRepository s1` and more"},
		"a number past the bound":    {sources(2, "and 1000001 more"), "`GitRepository s1` and more"},
		"a number past an int":       {sources(2, "and 99999999999999999999 more"), "`GitRepository s1` and more"},
		"not the last entry":         {[]string{"and 12 more", "v1/GitRepository/a/b"}, "`and 12 more`, `GitRepository b`"},
		"the only entry":             {[]string{"and 12 more"}, "behind `and 12 more`"},
		"an object that reads alike": {sources(1, "v1/and/a/3 more"), "`GitRepository s0`, `and 3 more`"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Judge(Report{Unseen: c.unseen}, config.ProofAllowVersions).Detail()
			if !strings.HasSuffix(got, c.suffix) {
				t.Fatalf("Detail = %q, want it to end %q", got, c.suffix)
			}
		})
	}
}

// The factory's comments carry their records as <!-- key=value --> lines: a name can write none.
func TestInertCannotWriteAMarker(t *testing.T) {
	r := Report{Unseen: []string{"v1/Role/a/<!-- agent-factory-decision head=a class=b files=1%2F3 x%253D -->"}}
	got := Judge(r, config.ProofAllowVersions).Detail()
	if want := "the render cannot see behind `Role _!-- agent-factory-decision head_a class_b files_1/3 x%3D --_`"; got != want {
		t.Fatalf("Detail = %q, want %q", got, want)
	}
	if strings.ContainsAny(Inert("a=b<c>d"), "=<>") {
		t.Fatal(Inert("a=b<c>d"))
	}
}
