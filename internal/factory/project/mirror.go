// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

// Why Mirror has no project to give.
var (
	ErrNoUmbrella      = errors.New("project: no open issue with the projects label in a repository this factory serves")
	ErrUmbrellaClosed  = errors.New("project: the umbrella issue is closed")
	ErrTooManyProjects = errors.New("project: this factory follows as many open projects as it can")
	ErrNotMirrored     = errors.New("project: the umbrella could not be mirrored")
)

// Mirror is the Project of one umbrella issue as GitHub has it now, created when no pass has seen that issue yet: what
// starts a plan's issues seconds after it filed them. It writes nothing on GitHub, which is the leader's, and it uses
// p's caches: give each call a Poller of its own.
func (p *Poller) Mirror(ctx context.Context, repository string, issue int) (*v1alpha1.Project, error) {
	ps, err := p.newPass(ctx, p.Cfg.Current())
	if err != nil {
		return nil, err
	}
	// Linked pull requests and release checks (Phase 3's p.released) are for the next pass; sync() checks ps.asked
	// so Mirror() never downgrades ReleaseDone or writes to GitHub.
	ps.asked, ps.reads = true, maxReadsPerPass
	for _, repo := range p.Repositories() {
		p.serves(ps, repo)
	}
	repo, ok := ps.servedName(repository)
	if !ok {
		return nil, ErrNoUmbrella
	}
	f, _ := p.Forges(repo)
	is, err := f.Issue(ctx, issue)
	switch {
	case err != nil:
		return nil, fmt.Errorf("read the umbrella: %w", err)
	case !labelled(is, ps.label):
		return nil, ErrNoUmbrella
	case !strings.EqualFold(is.State, "open"):
		return nil, ErrUmbrellaClosed
	}
	pr, err := p.projectOf(ctx, umbrella{repo: repo, item: forge.Item{Number: issue}})
	if err != nil {
		return nil, err
	}
	if p.sync(ctx, ps, pr, is.Title, is.URL, v1alpha1.ProjectOpen, nil) == resultError {
		return nil, ErrNotMirrored // sync logged why
	}
	return pr, nil
}

// projectOf is the stored Project of u, or a new one while this factory follows fewer than MaxOpenProjects.
func (p *Poller) projectOf(ctx context.Context, u umbrella) (*v1alpha1.Project, error) {
	var stored v1alpha1.ProjectList
	if err := p.Projects.List(ctx, &stored, client.InNamespace(p.Namespace)); err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	name, open := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number)), 0
	for i := range stored.Items {
		if stored.Items[i].Name == name {
			return &stored.Items[i], nil
		}
		if stored.Items[i].Status.State != v1alpha1.ProjectClosed {
			open++
		}
	}
	if open >= MaxOpenProjects {
		return nil, ErrTooManyProjects
	}
	return p.create(ctx, name, u)
}

// newPass is a pass that serves no repository yet.
func (p *Poller) newPass(ctx context.Context, cfg *config.Config) (*pass, error) {
	var tasks v1alpha1.TaskList
	if err := p.Tasks.List(ctx, &tasks, client.InNamespace(p.Namespace)); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return &pass{cfg: cfg, label: cfg.Projects.Label, now: p.now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{}, unread: map[string]bool{},
		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}}, nil
}

// serves notes in ps whether this factory serves repo, and answers it.
func (p *Poller) serves(ps *pass, repo string) bool {
	_, ok := p.Forges(repo)
	lower := strings.ToLower(repo)
	if !ok || !p.Owned(repo) {
		ps.unread[lower] = !ok || (p.Unread != nil && p.Unread(repo))
		return false
	}
	ps.served[lower] = repo
	return true
}

func labelled(is forge.Issue, label string) bool {
	return slices.ContainsFunc(is.Labels, func(l string) bool { return strings.EqualFold(l, label) })
}
