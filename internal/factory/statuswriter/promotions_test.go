// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"context"
	"errors"
	"slices"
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
	if err := putAny(t.Context(), w, "acme/app", intent("docs-links", 0)); err != nil {
		t.Fatal(err)
	}
	if err := putAny(t.Context(), w, "acme/app", intent("docs-links", 93)); err != nil {
		t.Fatal(err)
	}
	if err := putAny(t.Context(), w, "acme/app", intent("revert", 94)); err != nil {
		t.Fatal(err)
	}
	ps, found, err := w.Promotions(t.Context(), "ACME/app")
	if err != nil || !found || len(ps) != 2 || ps[0].PullRequest != 93 || ps[1].Class != "revert" {
		t.Fatalf("%+v %v %v", ps, found, err)
	}
	all, err := w.AllPromotions(t.Context())
	if err != nil || len(all["acme/app"]) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	if err := dropAny(t.Context(), w, "acme/app", "docs-links"); err != nil {
		t.Fatal(err)
	}
	if ps, _, _ := w.Promotions(t.Context(), "acme/app"); len(ps) != 1 || ps[0].Class != "revert" {
		t.Fatalf("after drop: %+v", ps)
	}
	if _, found, err := w.Promotions(t.Context(), "acme/other"); err != nil || found {
		t.Fatalf("an unnamed repository: %v %v", found, err)
	}
	if err := putAny(t.Context(), w, "acme/other", intent("docs-links", 1)); !errors.Is(err, ErrNoRepositoryObject) {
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
				if err := putAny(ctx, &Writer{Client: base, Namespace: "ns"}, repo, intent("docs-links", 93)); err != nil {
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

func putFixture(t *testing.T, ns string, wrap func(client.WithWatch) client.Client, objs ...v1alpha1.Repository) (*Writer, client.WithWatch) {
	t.Helper()
	b := fake.NewClientBuilder().WithScheme(fakeScheme(t))
	for i := range objs {
		objs[i].Namespace = ns
		b = b.WithObjects(&objs[i]).WithStatusSubresource(&objs[i])
	}
	base := b.Build()
	var c client.Client = base
	if wrap != nil {
		c = wrap(base)
	}
	return &Writer{Client: c, Reader: base, Namespace: ns}, base
}

// RP11: AllPromotions keys like repositoryObject matches: case-insensitively, the first object wins.
func TestAllPromotionsKeysByLowerCase(t *testing.T) {
	a, b := repoObj("a", "Acme/App", 1), repoObj("b", "acme/app", 1)
	a.Status.Promotions = []v1alpha1.PromotionIntent{intent("one", 1)}
	b.Status.Promotions = []v1alpha1.PromotionIntent{intent("two", 2)}
	w, _ := putFixture(t, "ns", nil, a, b)
	all, err := w.AllPromotions(t.Context())
	if err != nil || len(all) != 1 || all["acme/app"][0].Class != "one" {
		t.Fatalf("%+v %v", all, err)
	}
	ps, _, _ := w.Promotions(t.Context(), "ACME/APP")
	if ps[0].Class != all["acme/app"][0].Class {
		t.Fatalf("lookups disagree: %+v vs %+v", ps, all)
	}
}

// RP11: the 33rd class is refused, the 32nd replaced in place; an empty class is refused.
func TestPutPromotionRefusals(t *testing.T) {
	r := repoObj("r", repo, 1)
	for i := range maxPromotions {
		r.Status.Promotions = append(r.Status.Promotions, intent("c"+strings.Repeat("x", i), i+1))
	}
	w, _ := putFixture(t, "ns", nil, r)
	if err := putAny(t.Context(), w, repo, intent("overflow", 1)); err == nil || !strings.Contains(err.Error(), "already holds") {
		t.Fatalf("cap: %v", err)
	}
	if err := putAny(t.Context(), w, repo, intent("c", 7)); err != nil {
		t.Fatalf("replace at the cap: %v", err)
	}
	if err := putAny(t.Context(), w, repo, intent("", 1)); err == nil {
		t.Fatal("an empty class was accepted")
	}
}

// RP11: dropping a class that is not there writes nothing.
func TestNoopDropWritesNothing(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{intent("a", 1)}
	writes := 0
	w, _ := putFixture(t, "ns", func(b client.WithWatch) client.Client {
		return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			writes++
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	}, r)
	if err := dropAny(t.Context(), w, repo, "absent"); err != nil || writes != 0 {
		t.Fatalf("%v %d writes", err, writes)
	}
}

// RP11: a conflict inside Put or Drop re-reads, and the edit lands on the re-read object.
func TestPromotionEditsSurviveAConflict(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(w *Writer) error
		want []string
	}{
		{"put", func(w *Writer) error { return putAny(t.Context(), w, repo, intent("mine", 5)) }, []string{"mine", "theirs"}},
		{"drop", func(w *Writer) error { return dropAny(t.Context(), w, repo, "mine") }, []string{"theirs"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := repoObj("r", repo, 1)
			r.Status.Promotions = []v1alpha1.PromotionIntent{intent("mine", 1)}
			first := true
			var base client.WithWatch
			w, b := putFixture(t, "ns", func(b client.WithWatch) client.Client {
				base = b
				return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
					if first {
						first = false
						var cur v1alpha1.Repository
						if err := base.Get(ctx, client.ObjectKeyFromObject(o), &cur); err != nil {
							t.Fatal(err)
						}
						cur.Status.Promotions = append(cur.Status.Promotions, intent("theirs", 2))
						if err := base.Status().Update(ctx, &cur); err != nil {
							t.Fatal(err)
						}
					}
					return cl.SubResource(sub).Update(ctx, o, opts...)
				}})
			}, r)
			if err := tc.do(w); err != nil {
				t.Fatal(err)
			}
			var got v1alpha1.Repository
			if err := b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
				t.Fatal(err)
			}
			var classes []string
			for _, p := range got.Status.Promotions {
				classes = append(classes, p.Class)
			}
			if !slices.Equal(classes, tc.want) {
				t.Fatalf("classes %v, want %v", classes, tc.want)
			}
		})
	}
}

// RP11: a re-read of an object whose promotions were emptied does not keep the stale list.
func TestRereadClearsEmptiedPromotions(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{intent("a", 1)}
	first := true
	var base client.WithWatch
	w, b := putFixture(t, "ns", func(b client.WithWatch) client.Client {
		base = b
		return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if first {
				first = false
				var cur v1alpha1.Repository
				_ = base.Get(ctx, client.ObjectKeyFromObject(o), &cur)
				cur.Status.Promotions = nil
				if err := base.Status().Update(ctx, &cur); err != nil {
					t.Fatal(err)
				}
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	}, r)
	if err := putAny(t.Context(), w, repo, intent("b", 2)); err != nil {
		t.Fatal(err)
	}
	var got v1alpha1.Repository
	_ = b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got)
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].Class != "b" {
		t.Fatalf("%+v", got.Status.Promotions)
	}
}

// RP11: the first object per repository decides, even when it holds no intents.
func TestAllPromotionsFirstObjectWinsWhenEmpty(t *testing.T) {
	for _, second := range []string{"acme/app", "ACME/App"} {
		a, b := repoObj("a", "Acme/App", 1), repoObj("b", second, 1)
		b.Status.Promotions = []v1alpha1.PromotionIntent{intent("two", 2)}
		w, _ := putFixture(t, "ns", nil, a, b)
		all, err := w.AllPromotions(t.Context())
		if err != nil || len(all) != 0 {
			t.Fatalf("%s: %+v %v", second, all, err)
		}
		if ps, found, _ := w.Promotions(t.Context(), "acme/app"); !found || len(ps) != 0 {
			t.Fatalf("%s: %+v", second, ps)
		}
	}
}

// RP11, RP12: PutPromotionIf decides on the stored intent as the write reads it. Another writer
// that moves the intent on between the first read and the write forces a conflict; the re-read
// object reaches the predicate, which refuses, and nothing is written over the other's change.
func TestPutPromotionIfDecidesOnTheRereadObject(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{intent("mine", 0)}
	first := true
	var base client.WithWatch
	w, b := putFixture(t, "ns", func(b client.WithWatch) client.Client {
		base = b
		return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if first {
				first = false
				var cur v1alpha1.Repository
				if err := base.Get(ctx, client.ObjectKeyFromObject(o), &cur); err != nil {
					t.Fatal(err)
				}
				cur.Status.Promotions[0].State = v1alpha1.PromotionChanged // the recognizer, meanwhile
				if err := base.Status().Update(ctx, &cur); err != nil {
					t.Fatal(err)
				}
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	}, r)
	var seen []string
	wrote, err := w.PutPromotionIf(t.Context(), repo, intent("mine", 93), func(old *v1alpha1.PromotionIntent) bool {
		if old == nil {
			seen = append(seen, "none")
			return false
		}
		seen = append(seen, old.State)
		return old.State == v1alpha1.PromotionOpen && old.PullRequest == 0
	})
	if err != nil || wrote {
		t.Fatalf("wrote %v, err %v", wrote, err)
	}
	if !slices.Equal(seen, []string{v1alpha1.PromotionOpen, v1alpha1.PromotionChanged}) {
		t.Fatalf("the predicate saw %q", seen)
	}
	var got v1alpha1.Repository
	if err := b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if p := got.Status.Promotions[0]; p.State != v1alpha1.PromotionChanged || p.PullRequest != 0 {
		t.Fatalf("stored %+v", p)
	}
}

// PutPromotionIf hands the predicate nil when the class has no intent, and writes when it agrees.
func TestPutPromotionIfWritesWhenThePredicateHolds(t *testing.T) {
	w, b := putFixture(t, "ns", nil, repoObj("r", repo, 1))
	var sawNil bool
	wrote, err := w.PutPromotionIf(t.Context(), repo, intent("mine", 0), func(old *v1alpha1.PromotionIntent) bool {
		sawNil = old == nil
		return true
	})
	if err != nil || !wrote || !sawNil {
		t.Fatalf("wrote %v, err %v, nil %v", wrote, err, sawNil)
	}
	var got v1alpha1.Repository
	if err := b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].Class != "mine" {
		t.Fatalf("stored %+v", got.Status.Promotions)
	}
}

// RP11, R9: an object deleted after repositoryObject listed it, before the write or before a
// conflict's re-read, is ErrNoRepositoryObject from Put, PutIf and Drop, never a success that
// stored nothing.
func TestPromotionEditsOfAVanishedObject(t *testing.T) {
	edits := map[string]func(w *Writer) error{
		"put": func(w *Writer) error { return putAny(t.Context(), w, repo, intent("mine", 5)) },
		"put if": func(w *Writer) error {
			_, err := w.PutPromotionIf(t.Context(), repo, intent("mine", 5), func(*v1alpha1.PromotionIntent) bool { return true })
			return err
		},
		"drop": func(w *Writer) error { return dropAny(t.Context(), w, repo, "mine") },
		"drop if": func(w *Writer) error {
			_, err := w.DropPromotionIf(t.Context(), repo, "mine", func(*v1alpha1.PromotionIntent) bool { return true })
			return err
		},
	}
	for _, when := range []string{"before the write", "before the re-read"} {
		for name, do := range edits {
			t.Run(name+" "+when, func(t *testing.T) {
				r := repoObj("r", repo, 1)
				r.Status.Promotions = []v1alpha1.PromotionIntent{intent("mine", 1)}
				var base client.WithWatch
				w, _ := putFixture(t, "ns", func(b client.WithWatch) client.Client {
					base = b
					return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
						var cur v1alpha1.Repository
						if err := base.Get(ctx, client.ObjectKeyFromObject(o), &cur); err != nil {
							return err
						}
						if when == "before the write" {
							if err := base.Delete(ctx, &cur); err != nil {
								t.Fatal(err)
							}
							return cl.SubResource(sub).Update(ctx, o, opts...)
						}
						cur.Status.Promotions = append(cur.Status.Promotions, intent("theirs", 2)) // a conflict
						if err := base.Status().Update(ctx, &cur); err != nil {
							t.Fatal(err)
						}
						err := cl.SubResource(sub).Update(ctx, o, opts...)
						if err := base.Delete(ctx, &cur); err != nil {
							t.Fatal(err)
						}
						return err
					}})
				}, r)
				if err := do(w); !errors.Is(err, ErrNoRepositoryObject) {
					t.Fatalf("err %v, want ErrNoRepositoryObject", err)
				}
			})
		}
	}
}

// DropPromotionIf decides on the stored intent as the write reads it: a resume that records the pull
// request between the first read and the drop forces a conflict, the re-read intent reaches the
// predicate, which refuses, and the intent is kept with the pull request the resume recorded.
func TestDropPromotionIfDecidesOnTheRereadObject(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{intent("mine", 0)}
	first := true
	var base client.WithWatch
	w, b := putFixture(t, "ns", func(b client.WithWatch) client.Client {
		base = b
		return interceptor.NewClient(b, interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if first {
				first = false
				var cur v1alpha1.Repository
				if err := base.Get(ctx, client.ObjectKeyFromObject(o), &cur); err != nil {
					t.Fatal(err)
				}
				cur.Status.Promotions[0].PullRequest = 93 // a resume, meanwhile
				if err := base.Status().Update(ctx, &cur); err != nil {
					t.Fatal(err)
				}
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	}, r)
	var seen []int
	dropped, err := w.DropPromotionIf(t.Context(), repo, "mine", func(old *v1alpha1.PromotionIntent) bool {
		seen = append(seen, old.PullRequest)
		return old.PullRequest == 0
	})
	if err != nil || dropped {
		t.Fatalf("dropped %v, err %v", dropped, err)
	}
	if !slices.Equal(seen, []int{0, 93}) {
		t.Fatalf("the predicate saw %v", seen)
	}
	var got v1alpha1.Repository
	if err := b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].PullRequest != 93 {
		t.Fatalf("stored %+v", got.Status.Promotions)
	}
}

// DropPromotionIf drops the class's intent when the predicate agrees, keeps the others, and never
// asks about a class with no intent.
func TestDropPromotionIfDropsWhenThePredicateHolds(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{intent("mine", 5), intent("theirs", 6)}
	w, b := putFixture(t, "ns", nil, r)
	dropped, err := w.DropPromotionIf(t.Context(), repo, "mine", func(old *v1alpha1.PromotionIntent) bool { return old.PullRequest == 5 })
	if err != nil || !dropped {
		t.Fatalf("dropped %v, err %v", dropped, err)
	}
	dropped, err = w.DropPromotionIf(t.Context(), repo, "absent", func(*v1alpha1.PromotionIntent) bool {
		t.Error("asked about a class with no intent")
		return true
	})
	if err != nil || dropped {
		t.Fatalf("absent: dropped %v, err %v", dropped, err)
	}
	var got v1alpha1.Repository
	if err := b.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].Class != "theirs" {
		t.Fatalf("stored %+v", got.Status.Promotions)
	}
}

// putAny writes p whatever the class's stored intent is.
func putAny(ctx context.Context, w *Writer, repository string, p v1alpha1.PromotionIntent) error {
	_, err := w.PutPromotionIf(ctx, repository, p, func(*v1alpha1.PromotionIntent) bool { return true })
	return err
}

// dropAny removes class's intent whatever it is.
func dropAny(ctx context.Context, w *Writer, repository, class string) error {
	_, err := w.DropPromotionIf(ctx, repository, class, func(*v1alpha1.PromotionIntent) bool { return true })
	return err
}
