// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Smana/maku/api/factory/v1alpha1"
)

func intent(class string, pr int) v1alpha1.PromotionIntent {
	return v1alpha1.PromotionIntent{Class: class, Kind: v1alpha1.PromotionKindRaise, PullRequest: pr,
		Branch: "factory/promote-" + class + "-ba5e000", Head: strings.Repeat("c", 40), Want: strings.Repeat("d", 64),
		OpenedBy: "merger[bot]", OpenedAt: now, State: v1alpha1.PromotionOpen}
}

// RP11: an intent is put by class, replaced by the class's next, dropped by class, and read back by
// repository whatever its case; a repository no object names has nowhere to keep one.
func TestPutAndDropPromotion(t *testing.T) {
	r := repoObj("r", "Acme/App", 1)
	r.Namespace = "ns"
	c := fake.NewClientBuilder().WithScheme(fakeScheme(t)).WithObjects(&r).WithStatusSubresource(&r).Build()
	w := &Writer{Client: c, Namespace: "ns"}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("docs-links", 0)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("docs-links", 93)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("revert", 94)); err != nil {
		t.Fatal(err)
	}
	ps, found, err := w.Promotions(t.Context(), "ACME/app")
	if err != nil || !found || len(ps) != 2 || ps[0].PullRequest != 93 || ps[1].Class != "revert" {
		t.Fatalf("%+v %v %v", ps, found, err)
	}
	all, err := w.AllPromotions(t.Context())
	if err != nil || len(all["Acme/App"]) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	if err := w.DropPromotion(t.Context(), "acme/app", "docs-links"); err != nil {
		t.Fatal(err)
	}
	if ps, _, _ := w.Promotions(t.Context(), "acme/app"); len(ps) != 1 || ps[0].Class != "revert" {
		t.Fatalf("after drop: %+v", ps)
	}
	if _, found, err := w.Promotions(t.Context(), "acme/other"); err != nil || found {
		t.Fatalf("an unnamed repository: %v %v", found, err)
	}
	if err := w.PutPromotion(t.Context(), "acme/other", intent("docs-links", 1)); !errors.Is(err, ErrNoRepositoryObject) {
		t.Fatalf("put without an object: %v", err)
	}
}

// RP11: an intent written between the status pass's list and its write survives: the conflict
// re-reads the object, and the pass keeps the stored promotions.
func TestStatusPassKeepsAPromotionWrittenMeanwhile(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Namespace = "ns"
	base := fake.NewClientBuilder().WithScheme(fakeScheme(t)).WithObjects(&r).WithStatusSubresource(&r).Build()
	first := true
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if first {
				first = false
				if err := (&Writer{Client: base, Namespace: "ns"}).PutPromotion(ctx, repo, intent("docs-links", 93)); err != nil {
					t.Fatal(err)
				}
				return apierrors.NewConflict(schema.GroupResource{Resource: "repositories"}, o.GetName(), errors.New("moved"))
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		},
	})
	w := &Writer{Client: c, Reader: base, Namespace: "ns", Inputs: func(context.Context) Inputs { return Inputs{Config: cfg()} }}
	if err := w.WriteOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got v1alpha1.Repository
	if err := base.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].PullRequest != 93 {
		t.Fatalf("the status pass dropped the intent: %+v", got.Status.Promotions)
	}
}
