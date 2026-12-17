// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"context"
	"errors"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const ns = "agent-system"

func stored(name, namespace string) *v1alpha1.Project {
	return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412}}
}

func reader(t *testing.T, objs ...client.Object) client.Reader {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

// failing is an API server that cannot answer.
type failing struct{ client.Reader }

func (failing) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("apiserver down")
}

func (failing) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return errors.New("apiserver down")
}

func TestSourceListsItsNamespaceOnly(t *testing.T) {
	r := reader(t, stored("k3f7a2qz", ns), stored("m4g7b3ra", ns), stored("zzzzzzzz", "elsewhere"))
	got, err := Source{Reader: r, Namespace: ns}.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range got {
		names = append(names, p.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"k3f7a2qz", "m4g7b3ra"}) {
		t.Fatalf("listed %v", names)
	}
}

func TestSourceGet(t *testing.T) {
	r := reader(t, stored("k3f7a2qz", ns), stored("zzzzzzzz", "elsewhere"))
	for _, tc := range []struct {
		name string
		src  Source
		id   string
		want error
	}{
		{"a project of the namespace", Source{Reader: r, Namespace: ns}, "k3f7a2qz", nil},
		{"a missing project", Source{Reader: r, Namespace: ns}, "aaaaaaaa", ErrNoProject},
		{"another namespace's project", Source{Reader: r, Namespace: ns}, "zzzzzzzz", ErrNoProject},
		{"an API server that cannot answer", Source{Reader: failing{r}, Namespace: ns}, "k3f7a2qz", ErrProjectsUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.src.Get(t.Context(), tc.id)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v, want %v", err, tc.want)
			}
			if tc.want == nil && (got.Name != tc.id || got.Spec.Issue != 412) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSourceListFailureIsUnavailable(t *testing.T) {
	_, err := Source{Reader: failing{reader(t)}, Namespace: ns}.List(t.Context())
	if !errors.Is(err, ErrProjectsUnavailable) {
		t.Fatalf("err %v", err)
	}
}
