// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/factory/v1alpha1"
)

// maxPromotions is RepositoryStatus.promotions' MaxItems.
const maxPromotions = 32

// ErrNoRepositoryObject is a repository no Repository object in the namespace names: there is
// nowhere to keep its promotion intents.
var ErrNoRepositoryObject = errors.New("statuswriter: no Repository object names the repository")

// Promotions are repository's promotion intents, and whether a Repository object names it (RP11).
func (w *Writer) Promotions(ctx context.Context, repository string) ([]v1alpha1.PromotionIntent, bool, error) {
	o, err := w.repositoryObject(ctx, repository)
	if errors.Is(err, ErrNoRepositoryObject) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return o.Status.Promotions, true, nil
}

// AllPromotions are every Repository object's promotion intents by lower-cased spec.repository, for the
// recognizer's pass; an object with none is left out.
func (w *Writer) AllPromotions(ctx context.Context) (map[string][]v1alpha1.PromotionIntent, error) {
	var l v1alpha1.RepositoryList
	if err := w.reader().List(ctx, &l, client.InNamespace(w.Namespace)); err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	out := map[string][]v1alpha1.PromotionIntent{}
	seen := map[string]bool{}
	for _, o := range l.Items {
		k := strings.ToLower(o.Spec.Repository)
		if seen[k] { // the first object wins, as repositoryObject's match does, empty or not
			continue
		}
		seen[k] = true
		if len(o.Status.Promotions) > 0 {
			out[k] = o.Status.Promotions
		}
	}
	return out, nil
}

// PutPromotion writes p as repository's intent for p.Class, replacing the class's last one.
func (w *Writer) PutPromotion(ctx context.Context, repository string, p v1alpha1.PromotionIntent) error {
	_, err := w.PutPromotionIf(ctx, repository, p, func(*v1alpha1.PromotionIntent) bool { return true })
	return err
}

// PutPromotionIf writes p as repository's intent for p.Class only when ok holds for the class's
// stored intent (nil when it has none), and says whether it wrote. ok runs inside the write's
// conflict loop on the object as each attempt reads it, a fresh one after a conflict, so it is a
// compare-and-set: a change another writer made meanwhile is seen, never overwritten. ok may run
// more than once and gets a copy.
func (w *Writer) PutPromotionIf(ctx context.Context, repository string, p v1alpha1.PromotionIntent, ok func(old *v1alpha1.PromotionIntent) bool) (bool, error) {
	if p.Class == "" {
		return false, errors.New("statuswriter: a promotion intent needs a class")
	}
	var put bool
	err := w.editPromotions(ctx, repository, func(ps []v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error) {
		put = false
		i := slices.IndexFunc(ps, func(x v1alpha1.PromotionIntent) bool { return x.Class == p.Class })
		var old *v1alpha1.PromotionIntent
		if i >= 0 {
			stored := *ps[i].DeepCopy()
			old = &stored
		}
		if !ok(old) {
			return ps, nil // unchanged: editPromotions writes nothing
		}
		if i < 0 && len(ps) >= maxPromotions {
			return nil, fmt.Errorf("statuswriter: %s already holds %d promotion intents", repository, maxPromotions)
		}
		put = true
		if i >= 0 {
			ps[i] = p
			return ps, nil
		}
		return append(ps, p), nil
	})
	if err != nil {
		return false, err
	}
	return put, nil
}

// DropPromotion removes repository's intent for class; none is no error.
func (w *Writer) DropPromotion(ctx context.Context, repository, class string) error {
	_, err := w.DropPromotionIf(ctx, repository, class, func(*v1alpha1.PromotionIntent) bool { return true })
	return err
}

// DropPromotionIf removes repository's intent for class only when ok holds for it, and says whether
// it removed one. As PutPromotionIf's, ok runs inside the write's conflict loop on the intent as
// each attempt reads it (a copy), so a change another writer made meanwhile is decided on, never
// dropped unseen. A class with no intent drops nothing and ok is not asked.
func (w *Writer) DropPromotionIf(ctx context.Context, repository, class string, ok func(old *v1alpha1.PromotionIntent) bool) (bool, error) {
	var dropped bool
	err := w.editPromotions(ctx, repository, func(ps []v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error) {
		dropped = false
		i := slices.IndexFunc(ps, func(x v1alpha1.PromotionIntent) bool { return x.Class == class })
		if i < 0 {
			return ps, nil
		}
		if !ok(ps[i].DeepCopy()) {
			return ps, nil // unchanged: editPromotions writes nothing
		}
		dropped = true
		return slices.Delete(ps, i, i+1), nil
	})
	if err != nil {
		return false, err
	}
	return dropped, nil
}

// editPromotions applies edit to the stored promotions through update: re-read on a conflict, so a
// status pass between the read and the write is never overwritten, nor overwrites this one. An
// object deleted since the list, at the write or the re-read, is ErrNoRepositoryObject.
func (w *Writer) editPromotions(ctx context.Context, repository string, edit func([]v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error)) error {
	o, err := w.repositoryObject(ctx, repository)
	if err != nil {
		return err
	}
	var editErr error
	err = updateOrGone(ctx, w.Client, freshReader{w.reader()}, o, func() bool {
		next, err := edit(slices.Clone(o.Status.Promotions))
		if err != nil {
			editErr = err
			return false
		}
		if len(next) == 0 {
			next = nil
		}
		if apiequality.Semantic.DeepEqual(o.Status.Promotions, next) {
			return false
		}
		o.Status.Promotions = next
		return true
	})
	if editErr != nil {
		return editErr
	}
	if apierrors.IsNotFound(err) {
		return ErrNoRepositoryObject // deleted since the list: nothing was stored
	}
	if err != nil {
		return fmt.Errorf("write the promotions of %s: %w", repository, err)
	}
	return nil
}

// repositoryObject is the Repository naming repository, read through the uncached reader.
func (w *Writer) repositoryObject(ctx context.Context, repository string) (*v1alpha1.Repository, error) {
	var l v1alpha1.RepositoryList
	if err := w.reader().List(ctx, &l, client.InNamespace(w.Namespace)); err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	for i := range l.Items {
		if strings.EqualFold(l.Items[i].Spec.Repository, repository) {
			return &l.Items[i], nil
		}
	}
	return nil, ErrNoRepositoryObject
}

func (w *Writer) reader() client.Reader {
	if w.Reader == nil {
		return w.Client
	}
	return w.Reader
}

// freshReader clears a Repository's promotions before a re-read: Get decodes into the populated
// object, and a field the server omits (an emptied list) would otherwise survive the decode.
type freshReader struct{ client.Reader }

func (f freshReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if r, ok := obj.(*v1alpha1.Repository); ok {
		r.Status.Promotions = nil
	}
	return f.Reader.Get(ctx, key, obj, opts...)
}
