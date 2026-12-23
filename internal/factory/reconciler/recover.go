// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// recoverGrace is how long after its window a merge with no verdict is left to a live watch, which
// posts within minutes of the window's end.
const recoverGrace = 24 * time.Hour

// maxUnread bounds the incomplete reads of one merge's follow-ups, a day apart: past it they are
// inconclusive rather than read for ever.
const maxUnread = 3

// watchLate is how long past its window a Task's watch that has not posted still keeps its merge.
const watchLate = 72 * time.Hour

// recoverTimeout bounds one Recover: it runs on the evidence refresher's tick, which a slow GitHub
// must not hold.
const recoverTimeout = 3 * time.Minute

// forgetAfter is how long what was tried for a merge is kept once it is no longer handed over.
const forgetAfter = 7 * 24 * time.Hour

// recovery is when a merge was last read, how often its follow-ups came back incomplete, and
// whether leaving it to its Task was logged.
type recovery struct {
	at       time.Time
	unread   int
	deferred bool
}

// Recover posts the verdict of one of repository's merges of class that no watch finished: the class
// declares no monitor, or the Task that held the watch is gone with its cluster. GitHub still has
// main's CI and the later fixes, not Flux's health, a detector's runs or RunLore's word, which the
// comment names. It reads at most one merge per repository every monitorEvery, the oldest of merges
// first, and posts nothing it could not read. A Task whose watch can still post keeps its merge.
// The verdict has its own counter and no follow_up outcome: those are the live watch's.
// The comment is the only one: no follow-up comment, and no copy on the control issue.
// The caller owns the repository and leads.
func (r *Reconciler) Recover(ctx context.Context, repository, class string, merges []evidence.SilentMerge) error {
	cfg := r.Cfg.Current()
	rc := cfg.RepositoryFor(repository)
	if rc == nil { // a reload dropped it since the evidence was read
		return nil
	}
	cl, ok := rc.Classes[class]
	if !ok {
		return nil
	}
	if cl.Monitor == nil { // nothing watched it: GitHub's signals, over the window the evidence matures it on
		cl.Monitor = &config.Monitor{}
	}
	if cl.Monitor.FollowUpWindow.Duration <= 0 {
		m := *cl.Monitor
		m.FollowUpWindow.Duration = evidence.DefaultWindow
		cl.Monitor = &m
	}
	window := cl.Monitor.FollowUpWindow.Duration
	s, ok := r.mon.claimRecovery(repository, merges, r.Now(), window+recoverGrace)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(fmetrics.WithRepository(ctx, rc.Name), recoverTimeout)
	defer cancel()
	// What followUpsIn defers to a status write is the live watch's follow_up outcome: dropped.
	ctx = context.WithValue(ctx, effectsKey{}, &effects{})
	if task, err := r.watchThatCanPost(ctx, cfg, rc, s.Number, window); err != nil || task != "" {
		if task != "" && r.mon.firstDeferral(repository, s.Number) {
			r.log().Info("monitor verdict recovery left to its task", "repository", repository, "pr", s.Number, "task.id", task)
		}
		return err
	}
	// The pull requests read for an old merge go with the pass, as the cache's own rule says.
	defer func() { r.mon.prune(r.Now().Add(-r.longestWindow(cfg) - searchLag)) }()
	t := &v1alpha1.Task{}
	t.Name = fmt.Sprintf("recover-%d", s.Number)
	t.Spec.Repository, t.Spec.PredictedClass = repository, class
	ctx, err := r.bind(ctx, t)
	if err != nil {
		return err
	}
	at := metav1.Time{Time: s.MergedAt}
	t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: s.Number, MergeCommitSHA: s.MergeCommitOid, MergedAt: &at}
	m := &v1alpha1.MonitorStatus{Since: at}
	t.Status.Monitor = m

	runs, err := r.merger(ctx).CommitChecks(ctx, s.MergeCommitOid)
	if err != nil {
		return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
	}
	for i := range runs { // GitHub gave up on a stale check: it never concluded, which is not a failure
		if runs[i].Conclusion == "STALE" {
			runs[i].State = "PENDING"
		}
	}
	// verifyState, not MainState: a watched check absent this long after the merge said nothing.
	switch verifyState(runs, rc.Merge.VerifyChecks) {
	case "FAILURE":
		m.Main = "regression"
	case "SUCCESS":
		m.Main = "healthy"
	default:
		m.Main = "inconclusive"
	}
	later, err := r.mergedBetween(ctx, s.MergedAt, s.MergedAt.Add(window))
	if err != nil {
		return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
	}
	r.followUpsIn(ctx, cfg, t, cl, later, true)
	// A follow-up found is labelled by now, which takes the merge off the list: post at once.
	if m.FollowUpsUnread && m.Main != "regression" && !s.Regressed && len(m.FollowUps) == 0 && r.mon.unreadAgain(repository, s.Number) < maxUnread {
		return nil // read again tomorrow: one failed read must not cost the merge its verdict
	}
	m.Verdict = m.Main
	if m.Verdict == "healthy" && m.FollowUpsUnread {
		m.Verdict = "inconclusive"
	}
	if s.Regressed {
		m.Verdict = "regression"
	}
	// The labels before the comment, and none swallowed: once the comment exists nothing reads the
	// merge again, and a follow-up without its label would leave it counted quiet.
	for _, n := range m.FollowUps {
		if err := r.merger(ctx).AddLabels(ctx, n, FollowUpOfLabel(s.Number)); err != nil {
			return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
		}
	}
	if m.Verdict == "regression" {
		if err := r.merger(ctx).AddLabels(ctx, s.Number, RegressionLabel); err != nil {
			return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
		}
	}
	if len(m.FollowUps) > 0 || m.Verdict == "regression" {
		r.ledger.drop(rc.Name)
	}
	why := monitorWhy(m, "", cfg.RoomsURL)
	if i := slices.IndexFunc(why, func(w string) bool { return strings.HasPrefix(w, "follow-up fixes:") }); i >= 0 {
		// What was seen, not a judgement of this merge: nobody read either change.
		why[i] = fmt.Sprintf("a later pull request changed the same lines, or is labelled a follow-up: %v, not part of this verdict", m.FollowUps)
	}
	if s.Regressed {
		why = append(why, "labelled "+RegressionLabel)
	}
	counted := 0
	if rc.Merge.Breaker.MaxFollowUps > 0 {
		counted = rc.Merge.Breaker.Window
	}
	var unseen []string
	for _, x := range []struct {
		declared bool
		name     string
	}{
		{cl.Monitor.Flux != nil, "Flux"},
		{cl.Monitor.OracleRuns > 0, "the detector's next runs"},
		{cl.Monitor.Verification != nil, "RunLore's verification"},
	} {
		if x.declared {
			unseen = append(unseen, x.name)
		}
	}
	e := narrate.RecoveredVerdict(t, s.Number, m.Verdict, why, unseen, counted)
	if err := r.narrator(ctx, cfg).PostOnce(ctx, s.Number, t.Name, e); err != nil {
		return err
	}
	r.Metrics.RecoveredVerdict(ctx, class, m.Verdict)
	r.log().Info("monitor verdict recovered", "repository", repository, "pr", s.Number, "class", class, "verdict", m.Verdict)
	return nil
}

// watchThatCanPost is the Task that will still post pull request n's verdict, "" when none will: its
// comment is queued, or its watch is due and at most watchLate past window. Posted alone says
// nothing, since a refused comment is dropped from the outbox.
func (r *Reconciler) watchThatCanPost(ctx context.Context, cfg *config.Config, rc *config.Repository, n int, window time.Duration) (string, error) {
	var tasks v1alpha1.TaskList
	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
		return "", fmt.Errorf("recover the verdict of %s#%d: %w", rc.Name, n, err)
	}
	queued := fmt.Sprintf("monitor-%d verdict=", n)
	for i := range tasks.Items {
		t := &tasks.Items[i]
		ref := t.Status.PullRequest
		if !r.onRepo(cfg, t, rc) || ref == nil || ref.Number != n {
			continue
		}
		if slices.ContainsFunc(t.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, queued) }) ||
			(r.monitorDue(cfg, t) && r.Now().Sub(ref.MergedAt.Time) <= window+watchLate) {
			return t.Name, nil
		}
	}
	return "", nil
}

// mergedBetween is every pull request merged in the window, split in two while one search cannot
// hold it: a busy repository merges more in a week than a search returns.
func (r *Reconciler) mergedBetween(ctx context.Context, from, to time.Time) ([]forge.MergedPull, error) {
	out, err := r.merger(ctx).MergedBetween(ctx, from, to)
	if !errors.Is(err, forge.ErrMergedTruncated) || to.Sub(from) < time.Hour {
		return out, err
	}
	mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
	first, err := r.mergedBetween(ctx, from, mid)
	if err != nil {
		return nil, err
	}
	second, err := r.mergedBetween(ctx, mid.Add(time.Second), to)
	if err != nil {
		return nil, err
	}
	return append(first, second...), nil
}

// claimRecovery is the oldest of merges older than age that was not tried in the last day, claimed
// for this pass; false when there is none, or the repository was swept within monitorEvery.
func (c *monitorCache) claimRecovery(repository string, merges []evidence.SilentMerge, now time.Time, age time.Duration) (evidence.SilentMerge, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.swept[repository]; ok && now.Sub(last) < monitorEvery {
		return evidence.SilentMerge{}, false
	}
	// A merge not tried for a week is no longer handed over: every one that is gets tried daily.
	maps.DeleteFunc(c.recovered, func(_ string, v recovery) bool { return now.Sub(v.at) > forgetAfter })
	due := slices.DeleteFunc(slices.Clone(merges), func(s evidence.SilentMerge) bool {
		tried, ok := c.recovered[recoveryKey(repository, s.Number)]
		return s.MergeCommitOid == "" || now.Sub(s.MergedAt) < age || (ok && now.Sub(tried.at) < recoverGrace)
	})
	if len(due) == 0 {
		return evidence.SilentMerge{}, false
	}
	s := slices.MinFunc(due, func(a, b evidence.SilentMerge) int { return a.MergedAt.Compare(b.MergedAt) })
	if c.recovered == nil {
		c.recovered, c.swept = map[string]recovery{}, map[string]time.Time{}
	}
	k := recoveryKey(repository, s.Number)
	v := c.recovered[k]
	v.at = now
	c.recovered[k] = v
	c.swept[repository] = now
	return s, true
}

// firstDeferral is true once per claimed merge: the first time it is left to its Task.
func (c *monitorCache) firstDeferral(repository string, n int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := recoveryKey(repository, n)
	v := c.recovered[k]
	first := !v.deferred
	v.deferred = true
	c.recovered[k] = v
	return first
}

// unreadAgain counts one more incomplete read of n's follow-ups, and is their number.
func (c *monitorCache) unreadAgain(repository string, n int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := recoveryKey(repository, n)
	v := c.recovered[k]
	v.unread++
	c.recovered[k] = v
	return v.unread
}

func recoveryKey(repository string, n int) string { return fmt.Sprintf("%s#%d", repository, n) }
