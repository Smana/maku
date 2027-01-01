// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"log/slog"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/project"
)

// projectPoller is the leader's project poller over the served repositories' connections. Tasks
// come from the manager's cache; Projects go through live, an uncached client: no informer is
// started for the kind, so a cluster whose CRD chart is older still starts the factory.
func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool, stopped func(context.Context) bool, tasks client.Reader, live client.Client,
	namespace string, notify func(ctx context.Context, project, repository, state string) error, m *fmetrics.Set, log *slog.Logger) *project.Poller {
	return &project.Poller{Cfg: cfg, Repositories: conns.names,
		Forges: func(repo string) (project.Forge, bool) {
			c, ok := conns.get(repo)
			if !ok || c.gh == nil {
				return nil, false // a nil interface, never a typed-nil *forge.GitHub
			}
			return c.gh, true
		},
		Owned: owned, Stopped: stopped, Tasks: tasks, Projects: live, Namespace: namespace, Now: time.Now, Metrics: m,
		NotifyProjectUpdated: notify,
		Log:                  log.With("poller", "projects")}
}
