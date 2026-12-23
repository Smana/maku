// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/configsource"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/killswitch"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/statuswriter"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// factoryStatusInputs is what the status writer reads: the Source's outcomes and published
// config, each repository's GitHub health, the policy watch's snapshots (none while
// policyManagement.read is off), the latest decisions, each repository's visibility as the last
// fence pass read it (v4 D3), persisted routine states, tasks, and the stop object. A stop that
// cannot be read counts as not stopped and is logged.
func factoryStatusInputs(ns string, src *configsource.Source, c client.Reader, conns *repoConns,
	watch func() *mergepolicy.Watch, rec *decision.Recorder, visibility func(string) string,
	routineState *upkeep.StateStore, configFiles *repofiles.Tracker, log *slog.Logger) func(context.Context) statuswriter.Inputs {
	return func(ctx context.Context) statuswriter.Inputs {
		outcomes, synced := src.Outcomes()
		in := statuswriter.Inputs{
			Outcomes: outcomes, Synced: synced, Config: src.Live.Current(),
			WireErr: conns.wireErr,
			Connected: func(repository string) (metav1.ConditionStatus, string) {
				return conns.connection(repository, time.Now())
			},
			Decisions:  rec.Latest,
			GitHubUp:   conns.githubUp(time.Now()),
			Visibility: visibility,
		}
		if configFiles != nil {
			in.ConfigLastValid = configFiles.LastValidList
			in.ConfigInvalid = configFiles.Invalid
		}
		if w := watch(); w != nil {
			in.Snapshot = w.Snapshot
			in.Demoted = w.Demotions
			in.LastLive = w.LastLive
		}
		if routineState != nil {
			states, err := routineState.List(ctx)
			if err != nil {
				log.Warn("status: routine state not read", "error", err)
			} else {
				in.RoutineStates = states
			}
		}
		if c != nil {
			var taskList factoryv1.TaskList
			if err := c.List(ctx, &taskList, client.InNamespace(ns)); err != nil {
				log.Warn("status: tasks not read", "error", err)
			} else {
				in.Tasks = taskList.Items
			}
		}
		stopped, err := killswitch.Engaged(ctx, c, ns)
		if err != nil {
			log.Warn("status: stop object not read", "error", err)
		}
		in.Stopped = stopped
		return in
	}
}

// seedPolicyWatch restores, at startup, what each Repository.status says of the policies served
// live: the demotions, so a restart lifts none, and the version last served live, the only one the
// first read is served live over. A class with no row at all is proved by the promotion recorded
// for it: a status written before liveClass existed has none.
func seedPolicyWatch(ctx context.Context, r client.Reader, ns string, w *mergepolicy.Watch, log *slog.Logger) {
	if r == nil || w == nil {
		return
	}
	var repos factoryv1.RepositoryList
	if err := r.List(ctx, &repos, client.InNamespace(ns)); err != nil {
		if !apimeta.IsNoMatchError(err) && !apierrors.IsNotFound(err) && log != nil {
			log.Warn("policy watch: repositories not read, live policies of repository files serve in shadow", "error", err)
		}
		return
	}
	for i := range repos.Items {
		repo := &repos.Items[i]
		demoted, promoted := map[string]string{}, map[string]string{}
		served := map[string]config.Class{}
		for _, p := range repo.Status.Promotions {
			if p.State == factoryv1.PromotionRecognized {
				promoted[p.Class] = p.Want
			}
		}
		for _, c := range repo.Status.Classes {
			delete(promoted, c.Name) // the row says what is served now, whatever was promoted once
			if c.DemotedHash != "" {
				demoted[c.Name] = c.DemotedHash
			}
			if c.LiveClass == "" {
				continue
			}
			cl, err := mergepolicy.ParseClass(c.LiveClass)
			if err != nil {
				log.Warn("policy watch: the version last served live not read", "repository", repo.Spec.Repository, "class", c.Name, "error", err)
				continue
			}
			served[c.Name] = cl
		}
		w.SeedDemotions(ctx, repo.Spec.Repository, demoted)
		w.SeedLive(repo.Spec.Repository, served, promoted)
	}
}

// seedLastValidFromRepositories restores persisted Repository.status.config.lastValid[] entries
// at startup so a restart keeps the last valid fence, merge policy, steering, upkeep, and checks
// revisions (D6).
func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns string,
	tracker *repofiles.Tracker, fenced *fence.Fence, w *mergepolicy.Watch, conns *repoConns, log *slog.Logger) {
	if r == nil || tracker == nil {
		return
	}
	var repos factoryv1.RepositoryList
	if err := r.List(ctx, &repos, client.InNamespace(ns)); err != nil {
		if !apimeta.IsNoMatchError(err) && !apierrors.IsNotFound(err) && log != nil {
			log.Warn("config fallback: repositories not read for lastValid restore", "error", err)
		}
		return
	}
	for i := range repos.Items {
		repo := &repos.Items[i]
		if repo.Status.Config == nil || len(repo.Status.Config.LastValid) == 0 {
			continue
		}
		entries := make([]repofiles.LastValid, 0, len(repo.Status.Config.LastValid))
		var fenceBlobSHA string
		for _, lv := range repo.Status.Config.LastValid {
			e := repofiles.LastValid{
				Path:    lv.Path,
				BlobSHA: lv.BlobSHA,
				Commit:  lv.Commit,
			}
			if lv.ReadAt != nil {
				e.ReadAt = lv.ReadAt.Time
			}
			entries = append(entries, e)
			if repopath.IsFile(lv.Path) {
				fenceBlobSHA = lv.BlobSHA
			}
		}
		tracker.Seed(repo.Spec.Repository, entries)
		if fenceBlobSHA != "" && fenced != nil {
			fenced.SeedLastValid(repo.Spec.Repository)
			if w != nil && conns != nil {
				if c, ok := conns.get(repo.Spec.Repository); ok && c.gh != nil {
					if raw, err := c.gh.Blob(ctx, fenceBlobSHA); err == nil {
						w.SeedValid(ctx, repo.Spec.Repository, raw)
					} else if log != nil {
						log.Warn("config fallback: last valid fence blob not read for merge policy seed",
							"repository", repo.Spec.Repository, "sha", fenceBlobSHA, "error", err)
					}
				}
			}
		}
	}
}

// checksFileObserver reads .github/agent-checks.yaml on each fence pass for an owned repository,
// recording its last valid default-branch commit or marking it invalid with fallback (D6e).
func checksFileObserver(conns *repoConns, tracker *repofiles.Tracker, log *slog.Logger) func(context.Context, string, []byte) {
	return func(ctx context.Context, repository string, _ []byte) {
		if tracker == nil || conns == nil {
			return
		}
		c, ok := conns.get(repository)
		if !ok || c.gh == nil {
			return
		}
		text, sha, found, err := c.gh.DefaultBranchFile(ctx, repofiles.ChecksPath)
		switch {
		case errors.Is(err, forge.ErrNotAFile):
			lv, hasLV := tracker.LastValid(repository, repofiles.ChecksPath)
			tracker.RecordInvalid(ctx, repository, repofiles.FileChecks, repofiles.ChecksPath, err.Error(), hasLV && lv.Commit != "")
			return
		case err != nil:
			if log != nil {
				log.Warn("checks file read failed", "repository", repository, "error", err)
			}
			return
		case !found:
			tracker.RecordAbsent(ctx, repository, repofiles.FileChecks, repofiles.ChecksPath)
			return
		}
		findings := repofiles.Lint(map[string][]byte{repofiles.ChecksPath: []byte(text)}, nil)
		if len(findings) > 0 {
			lv, hasLV := tracker.LastValid(repository, repofiles.ChecksPath)
			tracker.RecordInvalid(ctx, repository, repofiles.FileChecks, repofiles.ChecksPath, findings[0].Message, hasLV && lv.Commit != "")
			return
		}
		commit := ""
		if lv, hasLV := tracker.LastValid(repository, repofiles.ChecksPath); hasLV && lv.BlobSHA == sha && lv.Commit != "" {
			commit = lv.Commit
		} else if head, herr := c.gh.DefaultBranchHead(ctx); herr == nil {
			commit = head
		} else if log != nil {
			log.Warn("checks file default branch head read failed", "repository", repository, "error", herr)
		}
		tracker.RecordValid(ctx, repository, repofiles.FileChecks, repofiles.ChecksPath, sha, commit)
	}
}

// connection is repository's Connected; one without a factory connection is not connected.
func (c *repoConns) connection(repository string, now time.Time) (metav1.ConditionStatus, string) {
	rc, ok := c.get(repository)
	if !ok || rc.gh == nil {
		return metav1.ConditionFalse, "no GitHub connection"
	}
	return connection(rc.gh, now)
}

// githubUp is githubUp over the served repositories' factory connections.
func (c *repoConns) githubUp(now time.Time) bool {
	var ghs []ghHealth
	for _, rc := range c.all() {
		if rc.gh != nil {
			ghs = append(ghs, rc.gh)
		}
	}
	return githubUp(ghs, now)
}

// ghHealth is a repository's GitHub connection as the status reads it; *forge.GitHub.
type ghHealth interface {
	Checked() bool
	Healthy(now time.Time) bool
}

// connection is a repository's Connected: Unknown before its first GitHub call, which says nothing
// about GitHub yet.
func connection(gh ghHealth, now time.Time) (metav1.ConditionStatus, string) {
	switch {
	case !gh.Checked():
		return metav1.ConditionUnknown, ""
	case gh.Healthy(now):
		return metav1.ConditionTrue, ""
	}
	return metav1.ConditionFalse, "no recent successful GitHub call"
}

// githubUp is the Factory's GitHub health: no checked connection is unhealthy. A connection never
// called yet is no outage.
func githubUp(ghs []ghHealth, now time.Time) bool {
	for _, gh := range ghs {
		if gh.Checked() && !gh.Healthy(now) {
			return false
		}
	}
	return true
}
