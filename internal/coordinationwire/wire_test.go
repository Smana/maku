// SPDX-License-Identifier: Apache-2.0

package coordinationwire_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/coordinationview"
	"github.com/Smana/maku/internal/coordinationwire"
	"github.com/Smana/maku/internal/summary"
)

// Every JSON name the read model decodes is one the filtered view writes, at the same path: a field
// renamed or moved on the view's side fails here instead of silently reading as zero.
func TestViewNamesAreTheFilteredViewsNames(t *testing.T) {
	source := jsonPaths(reflect.TypeFor[coordinationview.View](), "")
	for path := range jsonPaths(reflect.TypeFor[coordinationwire.View](), "") {
		if !source[path] {
			t.Errorf("coordinationwire reads %q, which coordinationview.View does not write", path)
		}
	}
}

// A family read through the wire model has the flow the view's own derivation gives: one derivation.
func TestWireReadsTheViewsJSON(t *testing.T) {
	raw := []byte(`{"parentTask":"pppppppp","phase":"Running","reason":"","planHash":"h1",
		"plan":{"id":"pppppppp","version":2,"primary":{"repository":"a/b"},"integration":{"role":"triager"},
			"children":[{"id":"contract","repository":"a/b","roles":["implementer"]},
				{"id":"consumer","repository":"a/c","roles":["implementer"],"dependsOn":["contract"],
					"consumes":[{"from":"contract","artifact":"schema","required":true}]}]},
		"parentConfirmation":{"planHash":"h1","actor":"x","linkedGitHubLogin":"x","confirmedAt":"2026-11-01T00:00:00Z"},
		"childAuthorizations":[{"childID":"contract","childFingerprint":"","planVersion":2,"actor":"x","repository":"a/b"}],
		"children":[{"id":"contract","repository":"a/b","task":"t1","room":"aaaabbbb","issueURL":"https://github.com/a/b/issues/1","phase":"Running","reason":"","fingerprint":""}],
		"artifacts":[],"integrationAttempts":[{"task":"i1","purpose":"final","state":"passed","reason":""}],
		"budget":{"totalMicroUSD":5000000,"childrenSettledMicroUSD":1000000},"recovery":{"code":"retry_child","childID":"consumer"},
		"restrictedChildren":0,"mergeOrder":["contract","consumer"]}`)
	w, ok := coordinationwire.Of(raw)
	if !ok {
		t.Fatal("the view's JSON did not decode")
	}
	v, ok := coordinationview.Of(summary.Summary{Coordination: raw})
	if !ok {
		t.Fatal("the view did not decode")
	}
	if got, want := coordinationwire.FlowOf(w), coordinationview.FlowOf(v); !reflect.DeepEqual(got, want) {
		t.Fatalf("flow\n got %+v\nwant %+v", got, want)
	}
	f := coordinationwire.FlowOf(w)
	if f.Nodes[0].RequiredConfirmation != "" || f.Nodes[1].RequiredConfirmation != "child" || f.Nodes[1].Reason != "artifact_pending" {
		t.Fatalf("%+v", f.Nodes)
	}
	if w.Recovery == nil || w.Recovery.Code != "retry_child" || w.Budget.TotalMicroUSD != 5000000 || w.Plan.Primary.Repository != "a/b" {
		t.Fatalf("%+v", w)
	}
	for _, bad := range [][]byte{nil, []byte(`[]`), []byte(`{"plan":"x"}`)} {
		if _, ok := coordinationwire.Of(bad); ok {
			t.Errorf("%q decoded", bad)
		}
	}
}

// jsonPaths is every JSON path a type decodes, dotted, through structs, pointers, slices and embedded
// structs.
func jsonPaths(t reflect.Type, prefix string) map[string]bool {
	out := map[string]bool{}
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t.PkgPath() == "time" || strings.HasSuffix(t.PkgPath(), "apis/meta/v1") {
		return out
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			for p := range jsonPaths(f.Type, prefix) {
				out[p] = true
			}
			continue
		}
		if name == "" || name == "-" || !f.IsExported() {
			continue
		}
		out[prefix+name] = true
		for p := range jsonPaths(f.Type, prefix+name+".") {
			out[p] = true
		}
	}
	return out
}

// Wire converts the filtered view without loss of what the read model reads, and says when it cannot.
func TestWireConvertsTheFilteredView(t *testing.T) {
	v, ok := coordinationview.Of(summary.Summary{Coordination: []byte(`{"parentTask":"pppppppp","planHash":"h","restrictedChildren":1,` +
		`"plan":{"id":"pppppppp","version":3,"primary":{"repository":"a/b"},"children":[{"id":"c","repository":"a/b"}]}}`)})
	if !ok {
		t.Fatal("fixture")
	}
	w, err := coordinationview.Wire(v)
	if err != nil || w.ParentTask != "pppppppp" || w.Plan.Version != 3 || w.RestrictedChildren != 1 || len(w.Plan.Children) != 1 {
		t.Fatalf("%+v %v", w, err)
	}
}
