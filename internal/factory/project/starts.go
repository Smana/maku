// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/projectstart"
)

// maxLabels is how many start labels one pass puts on, over every project: GitHub asks for at most 80 writes a
// minute. The next pass does the rest.
const maxLabels = 20

// carry takes to GitHub what pr's record says and GitHub does not show yet: a comment on the umbrella issue for each
// Start, then the start label on its issues. The label is last, since it starts the work. Each is noted on the
// record once it is there, so what GitHub fails is left to the next pass, and nothing is done twice. A closed project
// and the stop of the whole factory start nothing.
func (p *Poller) carry(ctx context.Context, ps *pass, pr *v1alpha1.Project) error {
	if pr.Status.Record == nil || pr.Status.State != v1alpha1.ProjectOpen || p.Stopped != nil && p.Stopped(ctx) {
		return nil
	}
	for _, s := range slices.Clone(pr.Status.Record.Starts) {
		if s.Said || s.Stopped != nil {
			continue
		}
		if err := p.say(ctx, ps, pr, s); err != nil {
			return err
		}
		if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
			projectstart.Said(pr, s.At)
			return nil
		}); err != nil {
			return fmt.Errorf("note a start's comment: %w", err)
		}
	}
	var put []v1alpha1.ProjectStartIssue
	var errs []error
	for _, i := range projectstart.Due(pr) {
		if ps.labels == maxLabels {
			break
		}
		f, ok := p.Forges(i.Repository)
		rc := ps.cfg.RepositoryFor(i.Repository)
		if !ok || rc == nil {
			errs = append(errs, errNoForge)
			continue
		}
		ps.labels++
		if err := f.AddLabels(ctx, int(i.Issue), rc.TriggerLabel); err != nil {
			errs = append(errs, fmt.Errorf("put the start label on %s#%d: %w", i.Repository, i.Issue, err))
			continue
		}
		put = append(put, i)
	}
	if len(put) > 0 {
		if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
			projectstart.Labelled(pr, put, ps.now)
			return nil
		}); err != nil {
			errs = append(errs, fmt.Errorf("note the start labels: %w", err))
		}
	}
	return errors.Join(errs...)
}

// say posts s on pr's umbrella issue, once. Whoever reads that issue may not be able to read the other repositories,
// so only the public ones are named. An amount alone counts for every issue of the project.
func (p *Poller) say(ctx context.Context, ps *pass, pr *v1alpha1.Project, s v1alpha1.ProjectStart) error {
	f, ok := p.Forges(pr.Spec.Repository)
	if !ok {
		return errNoForge
	}
	about := s.Issues
	if len(about) == 0 {
		for _, m := range pr.Status.Members {
			about = append(about, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
		}
	}
	public := map[string]bool{}
	var named []string
	others := 0
	for _, i := range about {
		if strings.EqualFold(i.Repository, pr.Spec.Repository) {
			named = append(named, fmt.Sprintf("#%d", i.Issue))
			continue
		}
		open, known := public[i.Repository]
		if !known {
			of, ok := p.Forges(i.Repository)
			if !ok {
				return errNoForge
			}
			var err error
			if open, err = of.Public(ctx); err != nil {
				return fmt.Errorf("read who may see %s: %w", i.Repository, err)
			}
			public[i.Repository] = open
		}
		if open {
			named = append(named, fmt.Sprintf("%s#%d", i.Repository, i.Issue))
		} else {
			others++
		}
	}
	n := narrate.Narrator{Forge: f, Login: ps.cfg.FactoryLogin}
	return n.PostOnce(ctx, int(pr.Spec.Issue), "project-"+pr.Name, narrate.ProjectStarted(pr.Name, s, named, others, ps.cfg.RoomsURL))
}
