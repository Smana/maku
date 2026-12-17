// SPDX-License-Identifier: Apache-2.0

// Package projectview is the broker's read model of a maku project: Source reads the factory's
// Project objects live, and Filter turns one into the projectwire view one viewer may read. The
// umbrella's repository gates the project and each member gates on its own repository; the
// unfiltered object never leaves the broker. Filter, RowOf and RefFor are pure.
package projectview

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// The two ways a read fails: there is no such project, or the objects could not be read. A
// consumer answers the first 404 and the second 503. Neither wraps the API server's error, whose
// text is not the caller's to see.
var (
	ErrNoProject           = errors.New("no such project")
	ErrProjectsUnavailable = errors.New("projects unavailable")
)

// Source reads Project objects in Namespace, the one the factory writes them in. Reader must be
// uncached (the manager's API reader): a stale informer must never decide what a viewer sees. It
// only gets and lists.
type Source struct {
	Reader    client.Reader
	Namespace string
}

// List is every Project of the namespace, open and closed, unfiltered. A read failure is
// ErrProjectsUnavailable.
func (s Source) List(ctx context.Context) ([]v1alpha1.Project, error) {
	var list v1alpha1.ProjectList
	if err := s.Reader.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
		return nil, fmt.Errorf("list projects: %w", ErrProjectsUnavailable)
	}
	return list.Items, nil
}

// Get is the Project named id, unfiltered. A missing one is ErrNoProject; any other failure is
// ErrProjectsUnavailable.
func (s Source) Get(ctx context.Context, id string) (v1alpha1.Project, error) {
	var p v1alpha1.Project
	err := s.Reader.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &p)
	switch {
	case apierrors.IsNotFound(err):
		return v1alpha1.Project{}, fmt.Errorf("project %s: %w", id, ErrNoProject)
	case err != nil:
		return v1alpha1.Project{}, fmt.Errorf("read project: %w", ErrProjectsUnavailable)
	}
	return p, nil
}
