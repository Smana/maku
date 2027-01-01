// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"

	"sigs.k8s.io/yaml"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/runs"
)

// testerDue (F3-R1): the class writes its tests first, the task is public and holds no contract, and no
// tester ran yet, or the last one was lost and resumes. Records, not a status field, say the stage ran:
// a /factory retry after the tester's end does not run it twice.
func (r *Reconciler) testerDue(cfg *config.Config, t *v1alpha1.Task) bool {
	if !r.testerPlanned(cfg, t) || t.Status.Contract != nil {
		return false
	}
	if len(t.Status.Runs) > 0 && current(t).Role == "tester" {
		return nextTrigger(t) == "resume"
	}
	return !ranTester(t)
}

// testerPlanned: the task runs a tester at some point, before or after it has. A contract a tester
// did not write means none will run; the one it wrote leaves it in the plan.
func (r *Reconciler) testerPlanned(cfg *config.Config, t *v1alpha1.Task) bool {
	return r.testFirst(cfg, t) && t.Spec.DataClass == "public" && (t.Status.Contract == nil || ranTester(t))
}

// ranTester: the records hold a tester run.
func ranTester(t *v1alpha1.Task) bool {
	return slices.ContainsFunc(t.Status.Runs, func(x v1alpha1.RunRecord) bool { return x.Role == "tester" })
}

// testFirst: the task writes its tests first (WF7) and its template has an implementer to follow.
func (r *Reconciler) testFirst(cfg *config.Config, t *v1alpha1.Task) bool {
	return r.testFirstOn(cfg, t) && slices.Contains(cfg.Templates[t.Spec.Template].Roles, "implementer")
}

// testFirstOn: a decision frozen at triage survives later config changes; a task without one reads
// live config: its repository's opt-in, for its default workflow (WF7).
func (r *Reconciler) testFirstOn(cfg *config.Config, t *v1alpha1.Task) bool {
	if t.Status.Profile != nil {
		return t.Status.Profile.TestFirst
	}
	rc := r.repo(cfg, t)
	return cfg.TestFirstIn(rc, rc.DefaultWorkflow())
}

// testerRun: the task's current run is its tester's.
func testerRun(t *v1alpha1.Task) bool { return len(t.Status.Runs) > 0 && current(t).Role == "tester" }

// testerSpec (F3-R2): the implementer's claim, on the task's own model and caps (R19), as a tester.
func (r *Reconciler) testerSpec(cfg *config.Config, t *v1alpha1.Task, text string) runs.Spec {
	s := r.implementerSpec(cfg, t, text)
	s.PRDraft = false
	s.Role = "tester"
	s.Persona = "tester"
	r.withChecks(cfg, &s, t)
	return s
}

// startTester starts the tester run, or resumes a lost one with its own brief.
func (r *Reconciler) startTester(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	text, ok, err := r.resumeBrief(ctx, t)
	if err != nil {
		return err
	}
	if !ok {
		sc, err := r.taskScope(ctx, t)
		if err != nil {
			return err
		}
		nonce := r.Nonce()
		if text, err = r.handOver(ctx, t, TesterBrief(t, nonce, sc), nonce); err != nil {
			return err
		}
	}
	return r.startRun(ctx, cfg, t, r.testerSpec(cfg, t, text), nextTrigger(t))
}

// contractPushWait is how long after the tester run's end GitHub's record of its push is waited for
// (F3-R4): the activity API trails a push by a moment.
const contractPushWait = 5 * time.Minute

// contractSubject is the fixed subject of the harness's contract commit (F1-R4).
const contractSubject = "test: the test contract"

// The CRD's bounds on status.contract: over them is contract_too_large, never a truncated contract.
const (
	maxContractItems = 50
	maxContractBytes = 512
)

var sha40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// testerEnds are the categories of the harness's end note a tester run names (F1): the note only
// names the category, never decides the contract.
var testerEnds = []string{"contract_ready", "not_testable", "contract_not_red", "contract_outside_tests"}

// testerEnded (R14, F3-R3..R5): a person or a budget stopping it escalates as any run; otherwise GitHub
// says whether the tester's harness pushed a contract.
func (r *Reconciler) testerEnded(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
	r.shadowPending(ctx, cfg, t) // H1: the contract push and any other write, before the outcome (audit only)
	if slices.Contains(escalatesScoper, reason) {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	c, end, err := r.readContract(ctx, cfg, t)
	switch {
	case err != nil:
		return err
	case end == "wait":
		t.Status.Reason = "contract_push_unrecorded"
		return nil
	case end == "contract_invalid" || end == "contract_too_large":
		if eff := testsEffect(end, false, false); eff != "" {
			r.noteStage(t, "tests", eff)
		}
		r.noteResult(t, "tests", ResultFailed, current(t).ID, "")
		record(ctx, func(ctx context.Context) { r.Metrics.ContractEnd(ctx, t.Spec.PredictedClass, end) })
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, end)
	case c != nil:
		t.Status.Contract = c
		r.noteResult(t, "tests", ResultPassed, c.RunID, c.Commit)
		end = "ready"
		narrateLater(t, narrate.ContractReady(t, c))
	default:
		if eff := testsEffect(end, false, false); eff != "" {
			r.noteStage(t, "tests", eff)
		}
		if end == "not_testable" {
			r.noteResult(t, "tests", ResultSkipped, current(t).ID, "")
		} else {
			r.noteResult(t, "tests", ResultFailed, current(t).ID, "")
		}
		narrateLater(t, narrate.NoContract(t, end))
	}
	record(ctx, func(ctx context.Context) { r.Metrics.ContractEnd(ctx, t.Spec.PredictedClass, end) })
	t.Status.NextTrigger = "initial"
	r.to(t, v1alpha1.PhaseQueued, "")
	return nil
}

// readContract is F3-R4: the contract the tester's push made, from GitHub's record of the push and
// the commit's trailers, or the end when there is none: "wait" (the push is not recorded yet),
// "contract_invalid", the end note's category, or "unreported".
func (r *Reconciler) readContract(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (*v1alpha1.ContractStatus, string, error) {
	cur := current(t)
	branch := "agent/" + t.Name
	ps, err := r.gh(ctx).BranchActivity(ctx, branch)
	switch {
	case errors.Is(err, forge.ErrActivityTruncated):
		return nil, "contract_invalid", nil
	case err != nil:
		return nil, "", err
	}
	if len(ps) == 0 {
		note, err := r.testerNote(ctx, t)
		if err != nil {
			return nil, "", err
		}
		// A run that succeeded, or whose harness said the contract was ready, has a
		// push GitHub has not recorded yet; a run that failed with no note pushed none.
		pending := note == "contract_ready" || (note == "" && cur.Phase == "Succeeded")
		if pending && cur.Finished != nil && r.Now().Sub(cur.Finished.Time) < contractPushWait {
			return nil, "wait", nil
		}
		if note == "" || note == "contract_ready" {
			note = "unreported"
		}
		return nil, note, nil
	}
	// Nothing here trusts who pushed: the credential helper stays in the sandbox, so a push by the agents
	// App may be the model's own. The contract is verified by what GitHub holds: one creation, a commit
	// of the fixed subject on a parent that is on the default branch, whose every change is a plain
	// addition or edit of a test file under the declaration's tests.paths, read at that parent, and whose
	// trailers name exactly those files. That the tests are red on the base is proven at merge, by the
	// required contract check (row 2b), not here.
	tip := ps[0].After
	pc, err := r.pushedBy(ctx, branch, []string{cfg.AgentsLogin}, tip)
	if err != nil {
		return nil, "", err
	}
	if pc != pushFactory || len(ps) != 1 || ps[0].Type != "branch_creation" || !sha40.MatchString(tip) {
		return nil, "contract_invalid", nil
	}
	cm, err := r.gh(ctx).Commit(ctx, tip)
	if err != nil {
		return nil, "", err
	}
	files, ids := cm.Trailers("Agent-Contract-File"), cm.Trailers("Agent-Contract-Id")
	if cm.Trailer("Agent-Contract") != cur.ID || cm.Trailer("Agent-Run") != cur.ID || cm.Subject() != contractSubject ||
		len(cm.Parents) != 1 || cm.FilesTruncated || len(files) == 0 || len(ids) == 0 ||
		slices.Contains(files, "") || slices.Contains(ids, "") {
		return nil, "contract_invalid", nil
	}
	if ok, err := r.onDefaultBranch(ctx, cm.Parents[0]); err != nil {
		return nil, "", err
	} else if !ok {
		return nil, "contract_invalid", nil
	}
	if ok, err := r.testsOnly(ctx, cm, files); err != nil {
		return nil, "", err
	} else if !ok {
		return nil, "contract_invalid", nil
	}
	if !within(files) || !within(ids) {
		return nil, "contract_too_large", nil // a bound the CRD holds, never a truncated contract
	}
	return &v1alpha1.ContractStatus{RunID: cur.ID, Commit: tip, Files: files, IDs: ids}, "", nil
}

// defaultBranch is the ref a contract's parent must be on: the base every run is cut from.
const defaultBranch = "main"

// onDefaultBranch: sha is the default branch's head or one of its ancestors, so a parent the model crafted
// (carrying changes that never went through review) is not one.
func (r *Reconciler) onDefaultBranch(ctx context.Context, sha string) (bool, error) {
	if !sha40.MatchString(sha) {
		return false, nil
	}
	return r.merger(ctx).IsAncestor(ctx, sha, defaultBranch)
}

// checksDecl is the part of .github/agent-checks.yaml a contract is held to: the paths a tester may write
// and the runner's own files, which are never a contract.
type checksDecl struct {
	CIOnly []narrate.SkippedCheck `json:"ciOnly"`
	Tests  struct {
		Paths  []string `json:"paths"`
		Runner []string `json:"runner"`
	} `json:"tests"`
}

// checksAt is the declaration at ref; an absent or malformed one declares nothing.
func (r *Reconciler) checksAt(ctx context.Context, ref string) (checksDecl, error) {
	var d checksDecl
	raw, err := r.merger(ctx).FileAt(ctx, ".github/agent-checks.yaml", ref)
	if err != nil {
		return d, err
	}
	if raw == "" || yaml.Unmarshal([]byte(raw), &d) != nil {
		return checksDecl{}, nil
	}
	return d, nil
}

// sandboxNote is what the task's first implementer run's start comment adds (developer review gap
// 3): what the sandbox does not run, and that CI is the judge. A later run, another role, or a
// declaration the factory cannot read adds nothing.
func (r *Reconciler) sandboxNote(ctx context.Context, t *v1alpha1.Task, s runs.Spec) string {
	if s.Role != "implementer" || slices.ContainsFunc(t.Status.Runs, func(rec v1alpha1.RunRecord) bool { return rec.Role == "implementer" }) {
		return ""
	}
	// Use the same decision as runsChecks/s.Checks so the start comment and the run never disagree.
	enabled := r.checksOn(r.Cfg.Current(), t) && t.Spec.DataClass == "public"
	l := narrate.Limits{Checks: enabled, Declared: s.Checks}
	outcome := t.Spec.Outcome
	if outcome == "" {
		outcome = "change"
	}
	if enabled && !s.Checks {
		if r.Metrics != nil {
			r.Metrics.ChecksSkipped(ctx, "undeclared", outcome, 1)
		}
		return narrate.SandboxNote(l)
	}
	if s.Checks {
		raw, err := r.merger(ctx).FileAt(ctx, ".github/agent-checks.yaml", defaultBranch)
		if err != nil {
			r.log().Info("checks declaration unread: the start comment leaves the sandbox note out", "task.id", t.Name, "err", err)
			return ""
		}
		var d checksDecl
		if raw != "" && yaml.Unmarshal([]byte(raw), &d) == nil {
			l.CIOnly = d.CIOnly
		}
		if r.Metrics != nil && len(l.CIOnly) > 0 {
			r.Metrics.ChecksSkipped(ctx, "ci_only", outcome, len(l.CIOnly))
		}
	}
	if l.Silent() {
		return ""
	}
	return narrate.SandboxNote(l)
}

// testPaths are the paths the default branch's declaration lets a tester write.
func (r *Reconciler) testPaths(ctx context.Context, _ *v1alpha1.Task) ([]string, error) {
	d, err := r.checksAt(ctx, defaultBranch)
	return d.Tests.Paths, err
}

// underPath is the declaration's rule: the path itself, or any path under a prefix ending in "/".
func underPath(path string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) })
}

// testsOnly: the declaration at the contract's parent (never the change's own) names the paths, and every
// file of the commit is added or modified, under tests.paths and not a runner file, and the trailers'
// files are exactly them. An absent or unreadable declaration is a refusal.
func (r *Reconciler) testsOnly(ctx context.Context, cm forge.Commit, trailers []string) (bool, error) {
	d, err := r.checksAt(ctx, cm.Parents[0])
	if err != nil {
		return false, err
	}
	if len(d.Tests.Paths) == 0 {
		return false, nil
	}
	var changed []string
	for _, f := range cm.Stats {
		if (f.Status != "added" && f.Status != "modified") || f.Previous != "" ||
			!underPath(f.Path, d.Tests.Paths) || underPath(f.Path, d.Tests.Runner) {
			return false, nil
		}
		changed = append(changed, f.Path)
	}
	return len(changed) > 0 && sameSet(changed, trailers), nil
}

// sameSet: a and b hold the same strings, whatever their order or repeats.
func sameSet(a, b []string) bool {
	return !slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(b, x) }) &&
		!slices.ContainsFunc(b, func(x string) bool { return !slices.Contains(a, x) })
}

// within: no more values than the CRD holds, each of a bounded length.
func within(vs []string) bool {
	return len(vs) <= maxContractItems && !slices.ContainsFunc(vs, func(v string) bool { return len(v) > maxContractBytes })
}

// testerNote is the category the tester harness's end note names ("" for none): the room's progress
// message "Harness (tester): <end>: ..." of the current run. A hint only: the forge decides.
func (r *Reconciler) testerNote(ctx context.Context, t *v1alpha1.Task) (string, error) {
	cur := current(t)
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Message && e.RunID == cur.ID
	})
	if err != nil {
		return "", err
	}
	note := ""
	for _, e := range evs {
		var p envelope.MessagePayload
		if json.Unmarshal(e.Payload, &p) != nil || p.Kind != envelope.KindProgress {
			continue
		}
		if rest, ok := strings.CutPrefix(p.Text, "Harness (tester): "); ok {
			if word, _, _ := strings.Cut(rest, ":"); slices.Contains(testerEnds, word) {
				note = word
			}
		}
	}
	return note, nil
}
