// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/projectstart"
	"github.com/Smana/maku/internal/runrequest"
)

// projectStarters is where p may start tasks among repos, for a page that offers only what p may press. Nowhere
// without a factory, or without a token of their own, which every press carries there.
func (s *Server) projectStarters(ctx context.Context, p authn.Principal, repos []string) func(repository string) bool {
	if p.Sponsored || p.AccessToken == "" || s.Catalogue == nil {
		return nil
	}
	may := make([]bool, len(repos))
	var g errgroup.Group
	g.SetLimit(roomRepoCheckLimit)
	for i, repo := range repos {
		g.Go(func() error {
			var err error
			if may[i], err = s.mayStartTasks(ctx, p, repo); err != nil {
				s.log().Warn("who may start tasks is unverified", "repository", logSafe(repo), errAttr(err))
			}
			return nil
		})
	}
	_ = g.Wait()
	return func(repository string) bool {
		i := slices.IndexFunc(repos, func(r string) bool { return strings.EqualFold(r, repository) })
		return i >= 0 && may[i]
	}
}

// mayStartTasks is the factory's rule for p on repository: GitHub lets them write there, and the factory names them a
// maintainer, or a starter. Fails closed on transient factory errors so knowsAmounts never leaks private-member spend
// to a writer who is not a maintainer/starter.
func (s *Server) mayStartTasks(ctx context.Context, p authn.Principal, repository string) (bool, error) {
	if s.Catalogue == nil {
		return false, errProjectsUnavailable
	}
	writes, err := s.writesRepository(ctx, repository, p)
	if err != nil || !writes {
		return false, err
	}
	c, err := s.Catalogue.Get(ctx, p, repository, "")
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return false, nil
	case err != nil:
		return false, err
	}
	return c.Maintainer || c.Starter, nil
}

// amountsUsedUp is the repository of every project whose amount is used up: whoever may start tasks there is asked.
func amountsUsedUp(projects []factoryv1.Project) []string {
	var out []string
	for i := range projects {
		if _, short := projectstart.Short(&projects[i]); short && !slices.ContainsFunc(out, func(r string) bool { return strings.EqualFold(r, projects[i].Spec.Repository) }) {
			out = append(out, projects[i].Spec.Repository)
		}
	}
	return out
}
