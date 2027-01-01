// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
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
			in.Settled = w.Settled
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

// followFile has w observe each repository's policy file as f reads it, and its absence.
func followFile(f *fence.Fence, w *mergepolicy.Watch) {
	f.OnFile, f.OnAbsent = w.Observe, w.ObserveAbsent
}

// How a start tries again to list the Repository objects: seedTries reads, seedFirst apart, then
// twice as long each time.
const (
	seedTries = 5
	seedFirst = time.Second
)

// seedPolicyWatch restores, at startup, what each Repository.status says of the policies served
// live: the demotions, so a restart lifts none, and the version last served live, the only one the
// first read is served live over. The recorded promotion proves a class where the status keeps no
// version: with no row, as before rows existed, or with one that says live and nothing more, as a
// CRD older than liveClass or a class too long for it leaves. Any other row says what became of the
// class since its promotion.
//
// Of two objects for one repository the one the config serves is read, else the first.
//
// Repositories that cannot be listed fail the start, after seedTries: a watch seeded from nothing
// would serve every live policy of a repository's own file in shadow, and the next status pass
// would write that over the proofs. An API server without the kind keeps none.
func seedPolicyWatch(ctx context.Context, r client.Reader, ns string, w *mergepolicy.Watch, first time.Duration, log *slog.Logger) error {
	if r == nil || w == nil {
		return nil
	}
	repos, err := listRepositories(ctx, r, ns, first, log)
	if err != nil {
		return err
	}
	servedBy := w.Cfg.Current().Generations.Repos
	read := map[string]string{} // the object read for each repository
	for i := range repos {
		key := strings.ToLower(repos[i].Spec.Repository)
		if _, ok := read[key]; !ok || repos[i].Name == servedBy[key].RepositoryName {
			read[key] = repos[i].Name
		}
	}
	for i := range repos {
		repo := &repos[i]
		key := strings.ToLower(repo.Spec.Repository)
		if read[key] != repo.Name {
			log.Warn("policy watch: two Repository objects name one repository: keep the one the config serves",
				"repository", repo.Spec.Repository, "served", servedBy[key].RepositoryName, "read", read[key], "ignored", repo.Name)
			continue
		}
		demoted, promoted := map[string]string{}, map[string]string{}
		served := map[string]config.Class{}
		for _, p := range repo.Status.Promotions {
			if p.State == factoryv1.PromotionRecognized {
				promoted[p.Class] = p.Want
			}
		}
		for _, c := range repo.Status.Classes {
			if c.Mode != config.ModeLive || c.DemotedHash != "" || c.LiveClass != "" {
				delete(promoted, c.Name)
			}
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
	return nil
}

// listRepositories are ns's Repository objects, none on an API server without the kind. It tries
// seedTries times, first apart and then twice as long each time.
func listRepositories(ctx context.Context, r client.Reader, ns string, first time.Duration, log *slog.Logger) ([]factoryv1.Repository, error) {
	delay := first
	for try := 1; ; try++ {
		var l factoryv1.RepositoryList
		err := r.List(ctx, &l, client.InNamespace(ns))
		switch {
		case err == nil:
			return l.Items, nil
		case apimeta.IsNoMatchError(err) || apierrors.IsNotFound(err):
			return nil, nil
		case try == seedTries:
			return nil, fmt.Errorf("policy watch: the factory must be able to list repositories in the API group %s, namespace %s, and could not in %d tries: %w",
				factoryv1.GroupVersion.Group, ns, try, err)
		}
		log.Warn("policy watch: repositories not read, trying again", "error", err, "retry", delay)
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, fmt.Errorf("policy watch: repositories not read: %w", context.Cause(ctx))
		case <-t.C:
		}
		delay *= 2
	}
}

// seedLastValidFromRepositories restores persisted Repository.status.config.lastValid[] entries
// at startup so a restart keeps the last valid fence, merge policy, choice of workflow, releases, steering, upkeep,
// and checks revisions (D6). blob reads one file of a repository, nil when the repository is not wired.
func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns string, tracker *repofiles.Tracker, fenced *fence.Fence,
	w *mergepolicy.Watch, choices *ownChoices, blob func(ctx context.Context, repository, sha string) ([]byte, error), log *slog.Logger) {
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
		var fencePath, fenceBlobSHA string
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
				fencePath, fenceBlobSHA = lv.Path, lv.BlobSHA
			}
		}
		tracker.Seed(repo.Spec.Repository, entries)
		if fenceBlobSHA != "" && fenced != nil {
			fenced.SeedLastValid(repo.Spec.Repository)
			if blob != nil && (w != nil || choices != nil) {
				switch raw, err := blob(ctx, repo.Spec.Repository, fenceBlobSHA); {
				case err != nil:
					if log != nil {
						log.Warn("config fallback: last valid fence blob not read",
							"repository", repo.Spec.Repository, "sha", fenceBlobSHA, "error", err)
					}
				case len(raw) > 0:
					if w != nil {
						w.SeedValid(ctx, repo.Spec.Repository, raw)
					}
					if choices != nil {
						for _, b := range choices.read(repo.Spec.Repository, fencePath, raw) {
							if b.err != nil && log != nil {
								log.Warn("config fallback: a block of the last valid file is not taken",
									"repository", repo.Spec.Repository, "block", b.file, "sha", fenceBlobSHA, "error", b.err)
							}
						}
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
