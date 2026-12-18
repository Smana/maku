// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// EvidenceSink is the broker's task evidence route (rooms.Client): the facts only the factory
// sees, which skill recommendations read (run skills plan 4).
type EvidenceSink interface {
	TaskEvidence(ctx context.Context, room, repository string, e rooms.Evidence) error
}

// evidenceTimeout bounds each network call evidence makes on the reconcile path.
const evidenceTimeout = 5 * time.Second

// maxChangedDirs is the broker's per-room cap on one kind of evidence.
const maxChangedDirs = 50

// changedDirs is files' directories two segments deep, distinct and sorted, at most maxChangedDirs:
// what a skill would cover, without naming every file.
func changedDirs(files []forge.FilePatch) []string {
	var out []string
	for _, f := range files {
		segs := strings.Split(strings.Trim(path.Clean(f.Path), "/"), "/")
		var d string
		switch {
		case len(segs) >= 3: // internal/store/a.go -> internal/store
			d = segs[0] + "/" + segs[1]
		case len(segs) == 2: // docs/a.md -> docs
			d = segs[0]
		default: // README.md -> README.md
			d = segs[0]
		}
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	if len(out) > maxChangedDirs {
		out = out[:maxChangedDirs]
	}
	return out
}

// maxSummaryReads bounds the check runs whose summary one post reads by id (I3).
const maxSummaryReads = 10

// noteFailingChecks posts names as t's failing checks, each with a one-line summary: the rollup's
// title from runs, else, for at most maxSummaryReads runs and within one evidenceTimeout, the
// run's own summary read by id. Best
// effort: a failure is logged with the task id only and never holds the task.
func (r *Reconciler) noteFailingChecks(ctx context.Context, t *v1alpha1.Task, names []string, runs []forge.Check) {
	if r.Evidence == nil || t.Status.RoomRef == "" {
		return
	}
	var ok []string // check names and summaries are attacker-influenced: only what the broker would store
	var details map[string]string
	m := r.merger(ctx)
	if _, absent := m.(forge.Absent); absent {
		m = nil
	}
	// Every read shares one deadline (N2): a slow GitHub holds the reconcile evidenceTimeout at
	// most, and no read starts once it has passed.
	rctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	reads := 0
	for _, n := range names {
		if !store.ValidEvidenceItem(n) || len(ok) >= store.MaxEvidenceItems {
			continue
		}
		ok = append(ok, n)
		i := slices.IndexFunc(runs, func(c forge.Check) bool { return c.Name == n })
		if i < 0 {
			continue
		}
		sum := runs[i].Summary
		if sum == "" && runs[i].ID != 0 && m != nil && reads < maxSummaryReads && rctx.Err() == nil {
			reads++
			s, err := m.CheckRunSummary(rctx, runs[i].ID)
			if err != nil {
				r.log().Warn("task evidence: a check run's summary is unread", "task.id", t.Name, "outcome", evidenceOutcome(err))
			}
			sum = s
		}
		if store.ValidEvidenceItem(sum) {
			if details == nil {
				details = map[string]string{}
			}
			details[n] = sum
		}
	}
	r.postEvidence(ctx, t, rooms.Evidence{Kind: "ci_failure", Items: ok, Details: details})
}

// noteMerged posts the directories t's merged pull request changed, read once from GitHub.
func (r *Reconciler) noteMerged(ctx context.Context, t *v1alpha1.Task) {
	if r.Evidence == nil || t.Status.PullRequest == nil || t.Status.PullRequest.Number == 0 {
		return
	}
	type fileLister interface {
		PullFiles(ctx context.Context, number int) ([]forge.FilePatch, error)
	}
	var src fileLister = r.merger(ctx)
	if _, absent := src.(forge.Absent); absent { // no merger App: read with the factory App when it can
		if g, ok := r.gh(ctx).(fileLister); ok {
			src = g
		}
	}
	rctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	files, err := src.PullFiles(rctx, t.Status.PullRequest.Number)
	if err != nil {
		r.log().Warn("task evidence: the merged files are unread", "task.id", t.Name, "outcome", evidenceOutcome(err))
		return
	}
	r.postEvidence(ctx, t, rooms.Evidence{Kind: "changed_path", Items: changedDirs(files)})
}

// postEvidence posts e for t, with t's pull request number.
func (r *Reconciler) postEvidence(ctx context.Context, t *v1alpha1.Task, e rooms.Evidence) {
	if r.Evidence == nil || t.Status.RoomRef == "" || len(e.Items) == 0 {
		return
	}
	if t.Status.PullRequest != nil {
		e.PR = t.Status.PullRequest.Number
	}
	pctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	if err := r.Evidence.TaskEvidence(pctx, t.Status.RoomRef, t.Spec.Repository, e); err != nil {
		r.log().Warn("task evidence: not posted", "task.id", t.Name, "kind", e.Kind, "outcome", evidenceOutcome(err))
	}
}

// evidenceOutcome is the closed code logged for a failed call: never the error, which may echo a response.
func evidenceOutcome(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "error"
}

type prEvidenceState struct {
	pr       int
	id       int64
	body     string
	url      string
	inactive bool
}

type prEvidenceCache struct {
	mu    sync.Mutex
	items map[string]prEvidenceState
}

func (c *prEvidenceCache) get(task string) (prEvidenceState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, ok := c.items[task]
	return st, ok
}

func (c *prEvidenceCache) set(task string, st prEvidenceState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]prEvidenceState{}
	}
	c.items[task] = st
}

func (c *prEvidenceCache) url(task string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[task].url
}

func (c *prEvidenceCache) inactive(task string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[task].inactive
}

func (c *prEvidenceCache) forget(task string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, task)
}

func prEvidenceURL(repo string, prNumber int, commentID int64) string {
	if repo == "" || prNumber <= 0 || commentID <= 0 {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", repo, prNumber, commentID)
}

// prEvidenceEnabled reports whether t has an open pull request head and either sandbox checks or
// screenshots enabled so a factory-owned PR Evidence comment may apply (D9–D11, A5).
func (r *Reconciler) prEvidenceEnabled(cfg *config.Config, t *v1alpha1.Task) bool {
	if t.Status.PullRequest == nil || t.Status.PullRequest.Number == 0 || t.Status.PullRequest.HeadSHA == "" || t.Status.RoomRef == "" {
		return false
	}
	if r.prEvidence.inactive(t.Name) {
		return false
	}
	if r.checksOn(cfg, t) && t.Spec.DataClass == "public" {
		return true
	}
	if t.Status.Profile != nil && t.Status.Profile.Screenshots != nil && t.Status.Profile.Screenshots.Enabled {
		return true
	}
	if rc := r.repo(cfg, t); rc != nil && rc.Screenshots != nil && rc.Screenshots.Enabled {
		return true
	}
	return false
}

// prEvidenceInput folds the newest implementer chain's matching checks_result and per-run
// screenshots for headSHA. It returns false when checks are off and no screenshots exist.
func (r *Reconciler) prEvidenceInput(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, headSHA string) (narrate.PREvidenceInput, bool) {
	in := narrate.PREvidenceInput{
		Head:      headSHA,
		DataClass: t.Spec.DataClass,
		RoomRef:   t.Status.RoomRef,
		RoomsURL:  cfg.RoomsURL,
	}
	checksActive := r.checksOn(cfg, t) && t.Spec.DataClass == "public"

	i := len(t.Status.Runs) - 1
	for i >= 0 && t.Status.Runs[i].Role != "implementer" {
		i--
	}
	if i < 0 {
		if !checksActive {
			return in, false
		}
		in.Cause = "no implementer run recorded"
		return in, true
	}
	start := i
	for start > 0 && t.Status.Runs[start].Trigger == "resume" {
		start--
	}
	chain := make(map[string]bool, i-start+1)
	chainOrder := make([]string, 0, i-start+1)
	for k := start; k <= i; k++ {
		if id := t.Status.Runs[k].ID; id != "" && !chain[id] {
			chain[id] = true
			chainOrder = append(chainOrder, id)
		}
	}

	evs, complete, err := r.roomTail(ctx, t.Status.RoomRef, t.Status.Runs[start].StartSeq, func(e envelope.Event) bool {
		if e.Type == envelope.Screenshot {
			return e.RunID == "" || chain[e.RunID]
		}
		return e.Type == envelope.Message && chain[e.RunID] && e.Origin == envelope.OriginClient &&
			e.Actor.Kind == envelope.ActorAgent && e.Actor.ID == "agent:"+e.RunID
	})
	if err != nil || !complete {
		if !checksActive {
			return in, false
		}
		in.Cause = "the room log could not be read"
		return in, true
	}

	shotCounts := map[string]int{}
	shotPages := map[string][]string{}
	sawOtherHead := false
	for _, ev := range evs {
		switch ev.Type {
		case envelope.Screenshot:
			var p envelope.ScreenshotPayload
			if json.Unmarshal(ev.Payload, &p) != nil {
				continue
			}
			run := ev.RunID
			if run == "" {
				run = p.Run
			}
			if !chain[run] {
				continue
			}
			shotCounts[run]++
			if u := envelope.PageURL(p.PageURL); u != "" && !slices.Contains(shotPages[run], u) {
				shotPages[run] = append(shotPages[run], u)
			}
		case envelope.Message:
			var p envelope.MessagePayload
			if json.Unmarshal(ev.Payload, &p) != nil || p.Kind != envelope.KindChecksResult || p.ChecksResult == nil {
				continue
			}
			if p.ChecksResult.Validate() != nil {
				continue
			}
			if p.ChecksResult.Head == headSHA {
				cp := *p.ChecksResult
				in.Checks = &cp
			} else {
				sawOtherHead = true
			}
		}
	}
	for _, run := range chainOrder {
		if n := shotCounts[run]; n > 0 {
			in.Shots = append(in.Shots, narrate.PREvidenceShot{
				Run:      run,
				Count:    n,
				PageURLs: shotPages[run],
			})
		}
	}
	if in.Checks == nil {
		if !checksActive && len(in.Shots) == 0 {
			return in, false
		}
		switch {
		case !checksActive:
			in.Cause = "checks are off for this task"
		case sawOtherHead:
			in.Cause = summary.StaleHeadMoved
		default:
			in.Cause = "the implementer run recorded no sandbox check result"
		}
	}
	return in, true
}

// syncPREvidence posts or edits t's one factory-owned PR Evidence comment for the current pull
// request head. Best-effort: failures are logged with closed codes and never block task transitions.
func (r *Reconciler) syncPREvidence(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) {
	if !r.prEvidenceEnabled(cfg, t) {
		return
	}
	pr := t.Status.PullRequest
	in, ok := r.prEvidenceInput(ctx, cfg, t, pr.HeadSHA)
	if !ok {
		return
	}
	body := narrate.PREvidence(t, in)
	cached, hasCached := r.prEvidence.get(t.Name)
	if hasCached && cached.inactive {
		return
	}
	if hasCached && cached.pr == pr.Number && cached.body == body {
		return
	}
	var recordedID int64
	if hasCached && cached.pr == pr.Number {
		recordedID = cached.id
	}

	sctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	res, err := r.narrator(ctx, cfg).SyncPREvidence(sctx, t, pr.Number, recordedID, in)

	outcome := res.Outcome
	if err != nil {
		outcome = "error"
	} else if outcome != "unchanged" && outcome != "error" && in.Checks == nil && in.Cause == summary.StaleHeadMoved {
		outcome = "stale"
	}
	if r.Metrics != nil && outcome != "" {
		r.Metrics.PREvidenceSync(ctx, outcome)
	}
	if err != nil {
		r.log().Warn("pr evidence: sync failed", "task.id", t.Name, "outcome", evidenceOutcome(err))
		return
	}
	r.prEvidence.set(t.Name, prEvidenceState{
		pr:       pr.Number,
		id:       res.ID,
		body:     res.Body,
		url:      prEvidenceURL(t.Spec.Repository, pr.Number, res.ID),
		inactive: res.Inactive,
	})
}
