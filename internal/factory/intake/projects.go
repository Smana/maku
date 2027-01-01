// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"fmt"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/projectstart"
)

// reasonProjectUmbrella is the trigger label on a project's umbrella issue: it groups its
// sub-issues and never becomes a task (projects design).
const reasonProjectUmbrella = "project_umbrella"

// reasonEditedAfterStart is an issue of a project that someone who may not start tasks here edited between its Start and
// its task (PJ15): nobody who may start it has approved the text it has now.
const reasonEditedAfterStart = "edited_after_start"

// projectUmbrella reports whether iss carries projects.label. GitHub compares label names
// without case. With projects off, no issue is an umbrella.
func projectUmbrella(cfg *config.Config, iss forge.Issue) bool {
	if !cfg.Projects.Enabled() {
		return false
	}
	for _, l := range iss.Labels {
		if strings.EqualFold(l, cfg.Projects.Label) {
			return true
		}
	}
	return false
}

// startedBy is the project's Start that the factory App's label on issue n carries out, and who pressed it. It is nil
// when no Start covers the issue, or when they may not start tasks here any more: that label is then refused like
// any other of the App's. The one proof is the record in the Project's status, which only the factory writes. The
// label, the issue and its comments prove nothing, so what a rebuilt cluster finds on GitHub starts nothing.
func (p *IssuePoller) startedBy(ctx context.Context, cfg *config.Config, n int, last forge.LabelEvent) (*v1alpha1.TaskProject, string, error) {
	rc := p.repo(cfg)
	if p.Projects == nil || !cfg.Projects.Enabled() || cfg.FactoryLogin == "" || !forge.SameLogin(last.Actor, cfg.FactoryLogin) {
		return nil, "", nil
	}
	var l v1alpha1.ProjectList
	if err := p.Projects.List(ctx, &l, client.InNamespace(p.Namespace)); err != nil {
		return nil, "", fmt.Errorf("list projects: %w", err)
	}
	for i := range l.Items {
		s := projectstart.Covering(l.Items[i].Status.Record, rc.Name, int32(n)) //nolint:gosec // an issue number, GitHub's int32
		if s == nil {
			continue
		}
		if ok, err := p.mayStart(ctx, cfg, s.By); err != nil {
			return nil, "", err
		} else if ok {
			return &v1alpha1.TaskProject{Name: l.Items[i].Name, Start: s.At}, s.By, nil
		}
	}
	return nil, "", nil
}

// mayStart is whether every one of logins may start tasks here: a maintainer or, with access.start: write, anyone,
// each able to write on GitHub.
func (p *IssuePoller) mayStart(ctx context.Context, cfg *config.Config, logins ...string) (bool, error) {
	for _, login := range logins {
		if !p.repo(cfg).MayStart(login, cfg.Budgets) {
			return false, nil
		}
		if ok, err := p.writer(ctx, login); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// startedWorkflow is the workflow a label names on a project's issue, "" for none. The page showed it, with its
// ceiling, to whoever pressed Start: the choice is theirs, whoever put the label on. Matching project/record.go's
// ceiling(), the last valid workflow label wins.
func startedWorkflow(cfg *config.Config, labels []string) string {
	workflow := ""
	for _, l := range labels {
		if name, ok := strings.CutPrefix(strings.ToLower(l), "workflow:"); ok && cfg.IsWorkflow(name) {
			workflow = name
		}
	}
	return workflow
}
