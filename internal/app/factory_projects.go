// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"log/slog"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/project"
	"github.com/Smana/maku/internal/factory/releases"
)

// projectPoller is the leader's project poller over the served repositories' connections. Tasks
// come from the manager's cache; Projects go through live, an uncached client: no informer is
// started for the kind, so a cluster whose CRD chart is older still starts the factory. What a repository publishes
// is in its own file, and the merger App reads the checks of its versions, as it does everywhere in Maku.
func projectPoller(cfg config.Source, conns *repoConns, choices *ownChoices, fenced *fence.Fence, stopped func(context.Context) bool, tasks client.Reader, live client.Client,
	namespace string, notify func(ctx context.Context, project, repository, state string) error, m *fmetrics.Set, log *slog.Logger) *project.Poller {
	return &project.Poller{Cfg: cfg, Repositories: conns.names,
		Forges: func(repo string) (project.Forge, bool) {
			c, ok := conns.get(repo)
			if !ok || c.gh == nil {
				return nil, false // a nil interface, never a typed-nil *forge.GitHub
			}
			return c.gh, true
		},
		Publishes: func(repo string) (config.Releases, bool) {
			pattern, known := choices.releases(repo)
			return pattern, pattern != "" || !known
		},
		Versions: func(repo string) (releases.Forge, bool) {
			c, _ := conns.get(repo)
			return connectedMerger[releases.Forge](c.merger)
		},
		Owned: fenced.Owned, Unread: fenced.Unread, Stopped: stopped, Tasks: tasks, Projects: live, Namespace: namespace, Now: time.Now, Metrics: m,
		NotifyProjectUpdated: notify,
		Log:                  log.With("poller", "projects")}
}

// releasesOf answers the catalogue's Releases for a repository using the same rules as
// project.Poller.toRelease: empty when a merge is enough, ReleasesUnseen when the repository
// publishes versions without a merger App, and ReleasesSeen otherwise.
func releasesOf(p *project.Poller) func(repository string) string {
	return func(repository string) string {
		if _, publishes := p.Publishes(repository); !publishes {
			return ""
		}
		if _, ok := p.Versions(repository); !ok {
			return catalogue.ReleasesUnseen
		}
		return catalogue.ReleasesSeen
	}
}
