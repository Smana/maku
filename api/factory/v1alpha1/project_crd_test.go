// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"strings"
	"testing"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const validProject = `apiVersion: maku.ogenki.io/v1alpha1
kind: Project
metadata: {name: zrhrt6hq}
spec: {repository: acme/platform, issue: 412}
`

func TestAddToSchemeRegistersProjectKinds(t *testing.T) {
	s := runtime.NewScheme()
	if err := AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"Project", "ProjectList"} {
		if !s.Recognizes(GroupVersion.WithKind(kind)) {
			t.Errorf("%s is not registered", kind)
		}
	}
	if ConditionProjectSynced != "Synced" || ProjectOpen != "open" || ProjectClosed != "closed" {
		t.Errorf("the cross-plan names moved: %q %q %q", ConditionProjectSynced, ProjectOpen, ProjectClosed)
	}
}

// kubectl get projects prints the umbrella, its state and its title; proj is the short name.
func TestProjectCRDCarriesTheDesignRules(t *testing.T) {
	raw, crd := readCRD(t, "projects")
	msgs := messages(crd.Spec.Versions[0].Schema.OpenAPIV3Schema, map[string]bool{}) // YAML folds a long one
	for _, want := range []string{
		"kind: Project", "scope: Namespaced", "subresources:", "- proj",
		"name: Repository", "name: Issue", "name: State", "name: Title", "name: Age",
		"a Project is named with a C2 id: 8 characters of [a-z2-7]", "a Project's spec is fixed at creation",
	} {
		if !strings.Contains(raw, want) && !msgs[want] {
			t.Errorf("the Project CRD lacks %q", want)
		}
	}
}

// etcd stores the object: every string has a maxLength and every list a maxItems, and the lists carry
// the design's bounds.
func TestProjectCRDBoundsEveryStringAndList(t *testing.T) {
	_, crd := readCRD(t, "projects")
	v := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	spec, status := v.Properties["spec"], v.Properties["status"]
	bounded(t, "projects.spec", &spec)
	bounded(t, "projects.status", &status)
	members := status.Properties["members"]
	member := members.Items.Schema.Properties
	starts := status.Properties["record"].Properties["starts"]
	for name, got := range map[string]*int64{
		"members": members.MaxItems, "members[].tasks": member["tasks"].MaxItems, "members[].pullRequests": member["pullRequests"].MaxItems,
		"members[].blockedBy": member["blockedBy"].MaxItems, "record.starts": starts.MaxItems, "record.starts[].issues": starts.Items.Schema.Properties["issues"].MaxItems,
	} {
		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5, "members[].blockedBy": 50,
			"record.starts": 100, "record.starts[].issues": 100}[name]
		if got == nil || *got != want {
			t.Errorf("status.%s maxItems = %v, want %d", name, got, want)
		}
	}
	if floor := spec.Properties["issue"].Minimum; floor == nil || *floor != 1 {
		t.Errorf("spec.issue minimum = %v, want 1", floor)
	}
}

func TestProjectAdmission(t *testing.T) {
	a := startAdmission(t)
	ctx := t.Context()
	if err := a.create(t, validProject); err != nil {
		t.Fatalf("a valid Project refused: %v", err)
	}
	for name, tc := range map[string]struct{ manifest, want string }{
		"a name that is not a C2 id":    {edit(t, validProject, "sso-for-tenants", nil), "a Project is named with a C2 id"},
		"issue zero":                    {edit(t, validProject, "aaaaaaa2", map[string]string{"spec.issue": "0"}), "greater than or equal to 1"},
		"a repository without an owner": {edit(t, validProject, "aaaaaaa3", map[string]string{"spec.repository": "platform"}), "should match"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := a.create(t, tc.manifest); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}

	get := func() *unstructured.Unstructured {
		u := a.object(t, validProject)
		if err := a.c.Get(ctx, client.ObjectKeyFromObject(u), u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	t.Run("the spec never changes", func(t *testing.T) {
		u := get()
		if err := unstructured.SetNestedField(u.Object, int64(413), "spec", "issue"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Update(ctx, u); err == nil || !strings.Contains(err.Error(), "a Project's spec is fixed at creation") {
			t.Fatalf("got %v, want the spec refused", err)
		}
	})
	t.Run("what became of an issue is one of three words, or nothing", func(t *testing.T) {
		for _, tc := range []struct {
			work string
			ok   bool
		}{{"", true}, {WorkDone, true}, {WorkDropped, true}, {WorkReverted, true}, {"open", false}} {
			blocker := map[string]any{"repository": "acme/web", "issue": int64(7)}
			row := map[string]any{"repository": "acme/platform", "issue": int64(413), "state": "open", "blockedBy": []any{blocker}}
			if tc.work != "" {
				row["work"], blocker["work"] = tc.work, tc.work
			}
			u := get()
			if err := unstructured.SetNestedSlice(u.Object, []any{row}, "status", "members"); err != nil {
				t.Fatal(err)
			}
			if err := a.c.Status().Update(ctx, u); (err == nil) != tc.ok {
				t.Errorf("work %q: %v, want it stored: %v", tc.work, err, tc.ok)
			}
		}
	})
	// A Start's time names it on the tasks it began, so it must come back as it was written.
	t.Run("a Start is read back as it was written", func(t *testing.T) {
		at := metav1.NewTime(time.Date(2027, 4, 1, 9, 0, 7, 0, time.UTC))
		typed := func(u *unstructured.Unstructured) Project {
			var p Project
			if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &p); err != nil {
				t.Fatal(err)
			}
			return p
		}
		p := typed(get())
		p.Status.Record = &ProjectRecord{Starts: []ProjectStart{{By: "sam", At: at, AmountMicroUSD: 35_700_000,
			Issues: []ProjectStartIssue{{Repository: "acme/web", Issue: 7, LabelledAt: &at}}}}}
		raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&p)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.c.Status().Update(ctx, &unstructured.Unstructured{Object: raw}); err != nil {
			t.Fatal(err)
		}
		if got := typed(get()).Status.Record; !apiequality.Semantic.DeepEqual(got, p.Status.Record) {
			t.Fatalf("record = %+v, want %+v", got, p.Status.Record)
		}
	})
	t.Run("how far a release is is one of six words, with the version it is about", func(t *testing.T) {
		for state, ok := range map[string]bool{ReleaseWaiting: true, ReleaseRunning: true, ReleaseFailed: true, ReleasePassed: true,
			ReleaseDone: true, ReleaseUnseen: true, "": false, "released": false} {
			blocker := map[string]any{"repository": "acme/platform", "issue": int64(413), "work": WorkDone,
				"release": map[string]any{"state": state, "version": "v0.68.0-rc.1", "check": "cli"}}
			row := map[string]any{"repository": "acme/web", "issue": int64(7), "state": "open", "blockedBy": []any{blocker}}
			u := get()
			if err := unstructured.SetNestedSlice(u.Object, []any{row}, "status", "members"); err != nil {
				t.Fatal(err)
			}
			if err := a.c.Status().Update(ctx, u); (err == nil) != ok {
				t.Errorf("state %q: %v, want it stored: %v", state, err, ok)
			}
		}
	})
	t.Run("the status keeps at most 100 members", func(t *testing.T) {
		row := func(n int) any {
			return map[string]any{"repository": "acme/platform", "issue": int64(n), "state": "open"}
		}
		u := get()
		var members []any
		for n := 1; n <= 100; n++ {
			members = append(members, row(n))
		}
		if err := unstructured.SetNestedSlice(u.Object, members, "status", "members"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Status().Update(ctx, u); err != nil {
			t.Fatalf("100 members refused: %v", err)
		}
		u = get()
		if err := unstructured.SetNestedSlice(u.Object, append(members, row(101)), "status", "members"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Status().Update(ctx, u); err == nil || !strings.Contains(err.Error(), "must have at most 100 items") {
			t.Fatalf("got %v, want 101 members refused", err)
		}
	})
}
