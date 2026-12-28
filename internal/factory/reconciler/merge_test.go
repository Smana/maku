// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// mergeRig is a docs-links task at its merge gate: PR 12 open at abc, its room having reported
// that head (R02: the decision can only speak about a commit a run of the task named).
func mergeRig(t *testing.T, phase string, objs ...client.Object) *rig {
	tk := awaiting()
	tk.Spec.PredictedClass, tk.Status.Phase = "docs-links", phase
	tk.Status.PullRequest.NodeID, tk.Status.PullRequest.HeadSHA = "PR_12", "abc"
	ended := metav1.NewTime(now.Add(-30 * time.Minute)) // AM1: an approval binds after the run ended
	tk.Status.Runs[0].Finished = &ended
	g := newRig(t, append([]client.Object{tk, roomOf("3buqdlot")}, objs...)...)
	g.r.Merger = g.f // one fake records both Apps' calls
	g.r.Cfg.Current().AgentsLogin, g.r.Cfg.Current().FactoryLogin = "ogenki-agents[bot]", "ogenki-agent-factory[bot]"
	// The live path, proven offline now and live after the wave (Task 10.7); the shadow test flips it.
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Live: true}, "revert": {Live: true}}
	g.r.Cfg.Current().Repositories[0].Merge = config.Merge{RequiredChecks: required, VerifyChecks: required, PolicyBotLogin: "ogenki-merge-gate[bot]", PolicyBot: new(true), GateStatus: new(false), // the pre-v4 defaults, explicit
		MergerLogin: "ogenki-agent-merger[bot]", MaxPerDay: 10, FixRuns: 2,
		VerifyFor: config.Duration{Duration: 30 * time.Minute}, RevertWindow: config.Duration{Duration: 168 * time.Hour},
		Breaker: config.Breaker{Window: 10, MaxReverts: 1}}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", Title: "docs: fix a link", Author: "ogenki-agents[bot]",
		BaseRef: "main", HeadRef: "agent/3buqdlot", HeadSHA: "abc", HeadMessage: "docs: fix\n\nAgent-Run: " + rid(0),
		HeadCommittedAt: now.Add(-time.Hour)})
	g.f.SetFiles(map[string]string{testFile: "[x](old.md)"}, map[string]string{testFile: "[x](new.md)"})
	g.log.handoff(rid(0), "abc")
	return g
}

type pullRequestRace struct {
	TaskForge
	reads  int
	mutate func(*forge.PR)
	store  func(forge.PR)
}

func (f *pullRequestRace) PullRequest(ctx context.Context, number int) (forge.PR, error) {
	pr, err := f.TaskForge.PullRequest(ctx, number)
	f.reads++
	if err == nil && f.reads == 2 {
		f.mutate(&pr)
		f.store(pr)
	}
	return pr, err
}

func TestPreMergeReadCatchesHumanControlChanges(t *testing.T) {
	for name, test := range map[string]struct {
		mutate     func(*forge.PR)
		phase, why string
	}{
		"hold added":      {func(pr *forge.PR) { pr.Labels = append(pr.Labels, LabelHold) }, v1alpha1.PhaseAwaitingHuman, "held"},
		"base retargeted": {func(pr *forge.PR) { pr.BaseRef = "release" }, v1alpha1.PhaseAwaitingHuman, "base_not_main"},
		"changes requested": {func(pr *forge.PR) {
			pr.Reviews = append(pr.Reviews, forge.Review{ID: 99, Author: "Smana", State: "CHANGES_REQUESTED", Commit: "abc", At: now})
		}, v1alpha1.PhaseAwaitingHuman, "changes_requested"},
		"labels truncated": {func(pr *forge.PR) { pr.LabelsTruncated = true }, v1alpha1.PhaseAwaitingHuman, "labels_truncated"},
		"head moved":       {func(pr *forge.PR) { pr.HeadSHA = "def" }, v1alpha1.PhaseAwaitingCI, "head_moved"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetChecks(12, green("SUCCESS"))
			g.r.Forge = &pullRequestRace{TaskForge: g.f, mutate: test.mutate, store: g.f.SetPR}
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != test.phase || tk.Status.Reason != test.why || len(g.f.Armed()) != 0 || slices.Contains(g.f.GateSequence(), "status abc success") {
				t.Fatalf("%s/%s armed=%v gate=%v, want %s/%s without a green status", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), g.f.GateSequence(), test.phase, test.why)
			}
		})
	}
}

// handoff is the room event an implementer run ends with, naming the commit it pushed: R02's
// reported head, as the broker stamps it.
func (l *fakeLog) handoff(run, commit string) {
	l.evs = append(l.evs, envelope.Event{Seq: int64(len(l.evs) + 1), RunID: run, Type: envelope.Handoff, Origin: envelope.OriginClient,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + run, Role: "implementer"},
		Payload: envelope.Must(envelope.HandoffPayload{FromRole: "implementer", ToRole: "factory", Commit: commit})})
}

// C2 as amended: a watched check absent from main's check runs is not green. Verifying reads it
// PENDING, so it never ends merged_verified: past twice verifyFor it ends merged_unverified (D1).
// The monitor's MainState still ignores a check that never ran (a path-filtered push workflow).
func TestVerifyingReadsAnAbsentWatchedCheckAsPending(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	g.f.SetCommitChecks("m1", forge.Check{Name: required[0], State: "SUCCESS"}) // required[1] never runs on push
	g.r.Now = func() time.Time { return now.Add(31 * time.Minute) }
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseVerifying {
		t.Fatalf("%s %s: an absent watched check verified the merge", got.Status.Phase, got.Status.Reason)
	}
	g.r.Now = func() time.Time { return now.Add(61 * time.Minute) }
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseDone || got.Status.Reason != "merged_unverified" {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
	if MainState([]forge.Check{{Name: required[1], State: "SUCCESS"}}, required) != "SUCCESS" {
		t.Fatal("the monitor's read still ignores a check that never ran")
	}
	if MainState([]forge.Check{{Name: required[0], State: "PENDING"}}, required) != "PENDING" ||
		MainState([]forge.Check{{Name: required[1], State: "FAILURE"}}, required) != "FAILURE" {
		t.Fatal("a check that ran is still watched until it ends")
	}
}

// SC-14 after the decision (R52): GitHub checks the head at merge time, so a push that lands
// between the decision and the merge refuses it — nothing merges on the old decision, and the
// new head is decided again, reported head and trailer check included. There is no disarm:
// the amended path never armed anything on GitHub (external review R02, ruling R52).
func TestAHeadMovedAfterArmingIsDecidedAgain(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.RefuseMerge("PR_12", forge.ErrHeadMoved) // the push landed after the pull request was read
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "head_moved" ||
		len(g.f.Armed()) != 0 || len(g.f.Disarmed()) != 0 || tk.Status.PullRequest.ArmedAt != nil {
		t.Fatalf("%s %s %v %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), g.f.Disarmed())
	}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", Title: "docs: sneak", Author: "ogenki-agents[bot]",
		BaseRef: "main", HeadSHA: "def", HeadMessage: "docs: sneak\n\nAgent-Run: zzzzzzzz"})
	g.log.handoff(rid(0), "def") // the room reports the new head: it is decided on its own merits
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "foreign_trailer" {
		t.Fatalf("the moved head is decided again: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// R52's other refusal: a merge GitHub will not allow as it stands goes to a human, and nothing
// is left armed behind it.
func TestAMergeThatIsNotMergeableGoesToAHuman(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.RefuseMerge("PR_12", forge.ErrNotMergeable)
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "not_mergeable" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
	}
}

// R41 (review G5): a revert's effect on its class is narrated where the kill switch lives.
func TestARevertIsNarratedOnTheControlIssue(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	g.r.Cfg.Current().Control = config.Control{Repository: g.r.Cfg.Current().Repositories[0].Name, Issue: 1}
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	red := green("SUCCESS")
	red.Runs[0].State = "FAILURE"
	g.f.SetCommitChecks("m1", red.Runs...)
	g.reconcile(t, "3buqdlot", 1)
	if c := g.f.Comments(1); len(c) != 1 || !strings.Contains(c[0], "`docs-links` goes to human review while 1 or more of its last 10 merges are reverts") {
		t.Fatalf("%q", c)
	}
}

// §6.4: a revert that never goes green is disarmed and handed to a maintainer, never left armed.
func TestAStalledRevertIsDisarmed(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	red := green("SUCCESS")
	red.Runs[0].State = "FAILURE"
	g.f.SetCommitChecks("m1", red.Runs...)
	got := g.reconcile(t, "3buqdlot", 1) // Reverted; the fake's revert PR is #901
	g.f.SetPR(forge.PR{Number: got.Status.PullRequest.RevertNumber, NodeID: "PR_revert", State: "OPEN"})
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseReverted || len(g.f.Disarmed()) != 0 {
		t.Fatal("inside verifyFor the revert keeps its chance")
	}
	g.r.Now = func() time.Time { return now.Add(31 * time.Minute) }
	g.reconcile(t, "3buqdlot", 2)
	if d := g.f.Disarmed(); len(d) != 1 || d[0] != "PR_revert" ||
		!strings.Contains(strings.Join(g.f.Comments(12), "\n"), "a maintainer merges or closes it") {
		t.Fatalf("%v %q", d, g.f.Comments(12))
	}
}

// Live on gcp-0 (#2521): agent-merge keeps native auto-merge BLOCKED, so a green revert is merged
// by the merger at its head, as the decision path merges.
func TestAGreenRevertIsMergedAtItsHead(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	red := green("SUCCESS")
	red.Runs[0].State = "FAILURE"
	g.f.SetCommitChecks("m1", red.Runs...)
	got := g.reconcile(t, "3buqdlot", 1)
	rv := got.Status.PullRequest.RevertNumber
	head := got.Status.PullRequest.RevertHeadSHA
	g.f.SetPR(forge.PR{Number: rv, NodeID: "PR_revert", State: "OPEN", Author: "ogenki-agent-merger[bot]", BaseRef: "main", HeadRef: "revert-12-head", HeadSHA: head})
	g.f.SetChecks(rv, green("SUCCESS"))
	got = g.reconcile(t, "3buqdlot", 1)
	if a := g.f.Armed(); !slices.Contains(a, "PR_revert "+head) || !slices.Contains(got.Status.Narrated, "revert-end-merged") || len(g.f.Disarmed()) != 0 {
		t.Fatalf("%v %v %v", a, got.Status.Narrated, g.f.Disarmed())
	}
}

// R32: shadow narrates the policy and its measurements, but never arms.
func TestShadowNarratesAndNeverArms(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	g.f.SetChecks(12, green("SUCCESS"))
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "shadow_would_arm" ||
		len(g.f.Armed()) != 0 || tk.Status.PullRequest.ArmedAt != nil {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
	}
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "Policy `docs-links` would have merged this") ||
		!strings.Contains(c, "1 files, 2 lines") {
		t.Fatalf("%q", c)
	}
	if n, _ := g.r.armedToday(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor("")); n != 0 {
		t.Fatal("a shadow decision never counts against the daily cap")
	}
}

func TestMergedByLoginCaseIsIgnored(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Ogenki-agent-merger[bot]", MergeCommitSHA: "m1"})
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseVerifying || !tk.Status.PullRequest.AutoMerged {
		t.Fatalf("%s autoMerged=%v", tk.Status.Phase, tk.Status.PullRequest.AutoMerged)
	}
}

func TestArmMergeVerifyDone(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Armed()) != 1 || tk.Status.PullRequest.ArmedAt == nil {
		t.Fatalf("%s %v", tk.Status.Phase, g.f.Armed())
	}
	if a := g.f.Armed(); a[0] != "PR_12 abc" {
		t.Fatalf("the merge is of the decided head: %q", a)
	}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergeCommitSHA: "m1"})
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseVerifying || !tk.Status.PullRequest.AutoMerged {
		t.Fatal(tk.Status.Phase)
	}
	g.f.SetCommitChecks("m1", green("SUCCESS").Runs...)
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseVerifying {
		t.Fatal("main is watched for 30 minutes (§6.4)")
	}
	g.r.Now = func() time.Time { return now.Add(31 * time.Minute) }
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.Reason != "merged_verified" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

func TestMainRedRevertsAndPausesTheClass(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	tk.Status.ConfigHash = g.r.Cfg.Current().Hash
	_ = g.c.Status().Update(t.Context(), &tk)
	red := green("SUCCESS")
	red.Runs[0].State = "FAILURE"
	g.f.SetCommitChecks("m1", red.Runs...)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseReverted || got.Status.Reason != "main_red" || len(g.f.Reverts()) != 1 ||
		!strings.HasPrefix(strings.SplitN(g.f.Reverts()[0], " ", 2)[1], `Revert "`) || len(g.f.Armed()) != 0 ||
		got.Status.PullRequest.RevertHeadSHA != "revhead" {
		t.Fatalf("%s %s %v %v", got.Status.Phase, got.Status.Reason, g.f.Reverts(), g.f.Armed())
	}
	paused, err := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links")
	if err != nil || !paused {
		t.Fatal("one revert pauses the class until the config changes (§6.4)")
	}
	g.r.Cfg.Current().Hash = strings.Repeat("c", 64)
	if paused, _ := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links"); !paused {
		t.Fatal("R41: a config change no longer lifts a demotion while the revert is among the class's last 10 merges")
	}
}

// #41: a run that starts because CI went red says which check failed on which head.
func TestACIFixRunSaysWhyItStarted(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	red := green("SUCCESS")
	red.Runs[1].State = "FAILURE"
	g.f.SetChecks(12, red)
	g.reconcile(t, "3buqdlot", 2)
	c := strings.Join(eventCommentBodies(g.f, 7), "\n") // the issue, where the task's other narration lands
	for _, want := range []string{"CI is red on #12 at `abc`", "`Kubernetes validation`: failure", "a run starts to fix it (1/2)"} {
		if !strings.Contains(c, want) {
			t.Fatalf("missing %q in %q", want, c)
		}
	}
}

// R33: the escalation step grants a fresh CI-repair allowance, counted from the fix runs spent
// before it; each repair's room message and narration keep ids of their own.
func TestAStepGrantsFreshCIRepairs(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	tk := g.get(t)
	tk.Status.FixRuns, tk.Status.FixRunsBeforeStep = 2, 2 // both repairs spent, then stepped
	tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "review-frontier", Source: "escalation", Reason: "out_of_budget", Cohort: "treatment", Resolved: true}
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	red := green("SUCCESS")
	red.Runs[1].State = "FAILURE"
	g.f.SetChecks(12, red)
	for i := range 2 {
		id := rid(i + 1)
		tk := g.reconcile(t, "3buqdlot", 2)
		n := int64(i + 3)
		if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.FixRuns != int32(n) || tk.Status.Runs[len(tk.Status.Runs)-1].Trigger != "ci" ||
			g.log.keys[fmt.Sprintf("ci/%d", n)] == 0 || !slices.Contains(tk.Status.Narrated, fmt.Sprintf("ci-fixing-%d", n)) {
			t.Fatalf("repair %d: %s fixes %d, keys %v, narrated %v", i+1, tk.Status.Phase, tk.Status.FixRuns, g.log.keys, tk.Status.Narrated)
		}
		if c := append(g.f.Comments(7), g.f.Comments(12)...); !slices.ContainsFunc(c, func(b string) bool {
			return strings.Contains(b, fmt.Sprintf("a run starts to fix it (%d/2)", i+1))
		}) {
			t.Fatalf("the count is the step's: %q", c)
		}
		g.runs.set(id, "Succeeded")
		g.log.end(id, "Succeeded", "agent_finished")
		g.reconcile(t, "3buqdlot", 1)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "ci_red" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

func TestCIRedGetsTwoFixRunsThenEscalates(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	red := green("SUCCESS")
	red.Runs[1].State = "FAILURE"
	g.f.SetChecks(12, red)
	for i := range 2 {
		id := rid(i + 1) // the deterministic ids of the fix runs (R48)
		tk := g.reconcile(t, "3buqdlot", 2)
		if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.FixRuns != int32(i+1) ||
			tk.Status.Runs[len(tk.Status.Runs)-1].Trigger != "ci" ||
			!strings.Contains(g.runs.specs[id].TaskText, "Kubernetes validation") {
			t.Fatalf("fix %d: %s %d", i, tk.Status.Phase, tk.Status.FixRuns)
		}
		g.runs.set(id, "Succeeded")
		g.log.end(id, "Succeeded", "agent_finished")
		g.reconcile(t, "3buqdlot", 1) // back to AwaitingCI
	}
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "ci_red" ||
		!strings.Contains(strings.Join(g.f.Comments(12), "\n"), "Kubernetes validation") {
		t.Fatalf("%s %s %q", tk.Status.Phase, tk.Status.Reason, g.f.Comments(12))
	}
}

// A cancelled required check is not a failure (#40): it is re-run, and no fix run is spent.
func TestCancelledCheckIsRerunNotFixed(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.CheckReruns = 1
	c := green("SUCCESS")
	c.Runs[1].State, c.Runs[1].ID = "CANCELLED", 777
	g.f.SetChecks(12, c)
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.FixRuns != 0 || tk.Status.CheckReruns != 1 ||
		tk.Status.Reason != "ci_rerun" || !slices.Equal(g.f.Reruns(), []int64{777}) {
		t.Fatalf("%s fix=%d reruns=%d %q %v", tk.Status.Phase, tk.Status.FixRuns, tk.Status.CheckReruns, tk.Status.Reason, g.f.Reruns())
	}
}

// The cap bounds the re-runs: a check that keeps being cancelled goes to a human, not a loop.
func TestCancelledCheckRerunCapHandsOff(t *testing.T) {
	for name, cap := range map[string]int32{"cap reached": 1, "re-run off": 0} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.CheckReruns = cap
			c := green("SUCCESS")
			c.Runs[1].State, c.Runs[1].ID = "CANCELLED", 777
			g.f.SetChecks(12, c)
			var tk *v1alpha1.Task
			for range 4 { // however often the check is cancelled again
				tk = g.reconcile(t, "3buqdlot", 1)
			}
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_cancelled" ||
				tk.Status.FixRuns != 0 || len(g.f.Reruns()) != int(cap) {
				t.Fatalf("%s %q fix=%d reruns=%v", tk.Status.Phase, tk.Status.Reason, tk.Status.FixRuns, g.f.Reruns())
			}
		})
	}
}

// A failure beside a cancellation is still a failure: the fix run starts, nothing is re-run.
func TestFailureBesideCancelledStillFixed(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.CheckReruns = 1
	c := green("SUCCESS")
	c.Runs[0].State, c.Runs[1].State = "CANCELLED", "FAILURE"
	g.f.SetChecks(12, c)
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.FixRuns != 1 || len(g.f.Reruns()) != 0 {
		t.Fatalf("%s fix=%d %v", tk.Status.Phase, tk.Status.FixRuns, g.f.Reruns())
	}
}

// Human path AM6: with factory/drill, the revert PR carries the label, the Task says drill, and
// the class is not paused by it. A drill is narrated as one: no demotion on the control issue, and
// the pull request is told the breaker does not count it.
func TestAMaintainersRevertAfterDone(t *testing.T) {
	for _, drill := range []bool{false, true} {
		t.Run(fmt.Sprintf("drill=%v", drill), func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseDone)
			g.r.Cfg.Current().Control = config.Control{Repository: g.r.Cfg.Current().Repositories[0].Name, Issue: 1}
			var tk v1alpha1.Task
			_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
			merged := metav1.NewTime(now.Add(-48 * time.Hour))
			tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = true, &merged
			_ = g.c.Status().Update(t.Context(), &tk)
			tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
			if drill {
				tk.Annotations[v1alpha1.AnnotationDrill] = "true"
			}
			_ = g.c.Update(t.Context(), &tk)
			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseReverted || got.Status.Reason != "revert_requested" {
				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
			}
			rv := got.Status.PullRequest.RevertNumber
			if got.Status.PullRequest.Drill != drill || slices.Contains(g.f.Added(rv), DrillLabel) != drill {
				t.Fatalf("drill %v, revert #%d labelled %q", got.Status.PullRequest.Drill, rv, g.f.Added(rv))
			}
			if paused, err := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links"); err != nil || paused == drill {
				t.Fatalf("paused %v (drill %v): %v", paused, drill, err)
			}
			pr, ctl := strings.Join(g.f.Comments(12), "\n"), strings.Join(g.f.Comments(1), "\n")
			const drillPR, drillCtl = "a drill: the policy's breaker does not count it", "reverted as a drill"
			if strings.Contains(pr, drillPR) != drill || strings.Contains(pr, "The revert counts toward the breaker of policy `docs-links`.") == drill {
				t.Fatalf("pull request (drill %v): %q", drill, pr)
			}
			if strings.Contains(ctl, drillCtl) != drill || strings.Contains(ctl, "counts toward the policy's breaker") == drill {
				t.Fatalf("control issue (drill %v): %q", drill, ctl)
			}
		})
	}
}

// The revert of a merge on a maintainer's approval says what the breaker counts: the merge counts
// under the class triage predicted, and under nothing when that is review, which is no policy.
func TestTheRevertOfAnApprovedMergeSaysWhatTheBreakerCounts(t *testing.T) {
	for class, counted := range map[string]bool{"docs-links": true, "review": false} {
		t.Run(class, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseDone)
			g.r.Cfg.Current().Control = config.Control{Repository: g.r.Cfg.Current().Repositories[0].Name, Issue: 1}
			merged := metav1.NewTime(now.Add(-time.Hour))
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
				tk.Spec.PredictedClass = class
				tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.MergedAt = "m1", &merged
				tk.Status.PullRequest.MergedHow, tk.Status.PullRequest.ApprovedBy = "approved", "Smana"
			})
			if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseReverted {
				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
			}
			cfg := g.r.Cfg.Current()
			for name := range cfg.Repositories[0].Classes {
				if paused, err := g.r.paused(t.Context(), cfg, cfg.RepositoryFor(""), name); err != nil || paused != (counted && name == class) {
					t.Errorf("policy %s paused %v: %v", name, paused, err)
				}
			}
			pr, ctl := strings.Join(g.f.Comments(12), "\n"), strings.Join(g.f.Comments(1), "\n")
			for _, c := range []struct{ body, counts, none string }{
				{pr, "the revert counts toward the breaker of policy `docs-links`", "no policy's breaker counts the revert"},
				{ctl, "It counts toward the breaker of policy `docs-links`", "No policy's breaker counts it"},
			} {
				if !strings.Contains(c.body, "on a maintainer's approval") || strings.Contains(c.body, c.counts) != counted || strings.Contains(c.body, c.none) == counted {
					t.Errorf("counted %v: %q", counted, c.body)
				}
			}
		})
	}
}

// AM6: "A main_red revert is never a drill", whatever the Task's annotation says.
func TestAMainRedRevertIsNeverADrill(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	tk.Annotations = map[string]string{v1alpha1.AnnotationDrill: "true"}
	_ = g.c.Update(t.Context(), &tk)
	g.f.SetCommitChecks("m1", forge.Check{Name: required[0], State: "FAILURE"})
	got := g.reconcile(t, "3buqdlot", 1)
	rv := got.Status.PullRequest.RevertNumber
	if got.Status.Reason != "main_red" || got.Status.PullRequest.Drill || slices.Contains(g.f.Added(rv), DrillLabel) {
		t.Fatalf("%s drill %v, revert #%d labelled %q", got.Status.Reason, got.Status.PullRequest.Drill, rv, g.f.Added(rv))
	}
}

// R41 (review G5): 1 revert among the last 10 merges demotes; 10 clean merges after it lift it.
func TestRevertsAmongTheLastMergesDemoteTheClass(t *testing.T) {
	b := config.Breaker{Window: 10, MaxReverts: 1}
	at := func(i int, reverted bool) Merge {
		return Merge{Number: i + 1, At: now.Add(time.Duration(i) * time.Hour), Reverted: reverted}
	}
	merged := []Merge{at(0, true)}
	for i := 1; i <= 9; i++ {
		merged = append(merged, at(i, false))
	}
	if d, n := Demoted(merged, b); !d || n != 1 {
		t.Fatalf("1 revert in the last 10 merges demotes: %v %d", d, n)
	}
	if d, _ := Demoted(append(merged, at(10, false)), b); d {
		t.Fatal("the revert left the window: 10 clean merges lift the demotion")
	}
}

// The bypass race at the CI gate: a maintainer's merge seen by awaitingCI records when it merged,
// so the task carries a timestamp the breaker window can count.
func TestAHumanMergeCountsInTheBreakerWindow(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.PullRequest.MergedAt == nil {
		t.Fatalf("%s %v", tk.Status.Phase, tk.Status.PullRequest.MergedAt)
	}
}

// R41's lift, through the flow a demotion actually routes merges along: a demoted class' PRs sit
// in AwaitingHuman, and the maintainer's merges of them refill the breaker window until the
// revert leaves it. The rig's window is 2 for the test to be watchable: revert + 1 clean still
// demotes, revert + 2 clean lifts.
func TestAHumanMergeOfADemotedClassRefillsTheWindow(t *testing.T) {
	old := metav1.NewTime(now.Add(-3 * time.Hour))
	reverted := awaiting()
	reverted.Name, reverted.Spec.PredictedClass, reverted.Status.Phase = "1reverted", "docs-links", v1alpha1.PhaseReverted
	reverted.Status.PullRequest.Number, reverted.Status.PullRequest.AutoMerged = 9, true
	reverted.Status.PullRequest.MergedAt, reverted.Status.Runs = &old, nil
	next := awaiting()
	next.Name, next.Spec.PredictedClass = "2cleanmerge", "docs-links"
	next.Status.PullRequest.Number, next.Status.PullRequest.NodeID, next.Status.Runs = 13, "PR_13", nil
	g := mergeRig(t, v1alpha1.PhaseAwaitingHuman, reverted, next)
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: 2, MaxReverts: 1}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1"})
	g.f.SetPR(forge.PR{Number: 13, NodeID: "PR_13", State: "MERGED", MergedBy: "octocat", MergeCommitSHA: "m2"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.PullRequest.MergedAt == nil {
		t.Fatalf("prEnded must timestamp the merge too: %s %v", tk.Status.Phase, tk.Status.PullRequest.MergedAt)
	}
	if paused, _ := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links"); !paused {
		t.Fatal("one clean merge beside the revert does not lift the demotion")
	}
	if tk := g.reconcile(t, "2cleanmerge", 1); tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.PullRequest.MergedAt == nil {
		t.Fatalf("the second human merge: %s %v", tk.Status.Phase, tk.Status.PullRequest.MergedAt)
	}
	if paused, _ := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links"); paused {
		t.Fatal("R41: clean merges of the demoted class must refill the window until the revert leaves it")
	}
}

// AM7, AM9 through paused: maturity is the class's followUpWindow, or the revertWindow without a
// monitor, counted from the merge; the verdict is recorded on the class_paused gauge.
func TestPausedRecoversOnlyOnMergesOlderThanTheClassMaturity(t *testing.T) {
	merged := func(name string, n int, ago time.Duration, phase string) *v1alpha1.Task {
		tk := awaiting()
		at := metav1.NewTime(now.Add(-ago))
		tk.Name, tk.Spec.PredictedClass, tk.Status.Phase, tk.Status.Runs = name, "docs-links", phase, nil
		tk.Status.PullRequest.Number, tk.Status.PullRequest.MergedAt = n, &at
		return tk
	}
	day := 24 * time.Hour
	g := mergeRig(t, v1alpha1.PhaseAwaitingHuman, merged("1reverted", 9, 20*day, v1alpha1.PhaseReverted),
		merged("2clean", 10, 5*day, v1alpha1.PhaseDone), merged("3clean", 11, 4*day, v1alpha1.PhaseDone),
		merged("4clean", 13, 3*day, v1alpha1.PhaseDone))
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1, RecoverAfter: 3}
	rc := g.r.Cfg.Current().RepositoryFor("")
	gauge := func(paused bool) string { return fmt.Sprintf("class_paused %s docs-links %t", rc.Name, paused) }
	// No monitor: the revertWindow (7 days) decides, and the three clean merges are younger.
	if paused, err := g.r.paused(t.Context(), g.r.Cfg.Current(), rc, "docs-links"); err != nil || !paused {
		t.Fatalf("merges younger than the revertWindow are immature: paused %v err %v", paused, err)
	}
	if !slices.Contains(g.metrics.recorded, gauge(true)) {
		t.Fatalf("the gauge reads 1: %v", g.metrics.recorded)
	}
	// A monitor of 2 days: the same merges are mature.
	cl := g.r.Cfg.Current().Repositories[0].Classes["docs-links"]
	cl.Monitor = &config.Monitor{FollowUpWindow: config.Duration{Duration: 2 * day}}
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = cl
	if paused, err := g.r.paused(t.Context(), g.r.Cfg.Current(), g.r.Cfg.Current().RepositoryFor(""), "docs-links"); err != nil || paused {
		t.Fatalf("merges older than the followUpWindow are mature: paused %v err %v", paused, err)
	}
	if !slices.Contains(g.metrics.recorded, gauge(false)) {
		t.Fatalf("the gauge reads 0: %v", g.metrics.recorded)
	}
}

// R42 (review G6): a red secret scan is a live credential in a public diff. No fix run: a human.
func TestARedSecretScanEscalatesWithoutAFixRun(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.LeakScanCheck = "Security scanning"
	red := green("SUCCESS")
	red.Runs = append(red.Runs, forge.Check{Name: "Security scanning", State: "FAILURE"})
	g.f.SetChecks(12, red)
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "secret_scan_red" || tk.Status.FixRuns != 0 {
		t.Fatalf("%s %s %d", tk.Status.Phase, tk.Status.Reason, tk.Status.FixRuns)
	}
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "live credential") {
		t.Fatalf("%q", c)
	}
}

// gatePR is mergeRig's pull request at head h, its commit claiming run.
func gatePR(h, run string) forge.PR {
	return forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", Title: "docs: fix a link", Author: "ogenki-agents[bot]",
		BaseRef: "main", HeadRef: "agent/3buqdlot", HeadSHA: h, HeadMessage: "docs: fix\n\nAgent-Run: " + run,
		HeadCommittedAt: now.Add(-time.Hour)}
}

// patch edits the rig's task, spec and status.
func (g *rig) patch(t *testing.T, f func(*v1alpha1.Task)) {
	t.Helper()
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	f(&tk)
	st := tk.Status
	if err := g.c.Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
}

// N1: a hand-off for a policy-bot status not yet passing is transient. Once policy-bot passes the
// same head the task returns to the gate, which decides it on its own merits, and says why.
func TestAPolicyHandOffReturnsToTheGate(t *testing.T) {
	absent := green("SUCCESS")
	absent.Statuses = nil
	for reason, checks := range map[string]forge.Checks{"policy_pending": green("PENDING"), "policy_absent": absent} {
		t.Run(reason, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetChecks(12, checks)
			if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != reason {
				t.Fatalf("while the policy has not passed a human holds it: %s %s", tk.Status.Phase, tk.Status.Reason)
			}
			g.f.SetChecks(12, green("SUCCESS"))
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "reentered_policy" || tk.Status.GateReentries != 1 {
				t.Fatalf("%s %s %d", tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries)
			}
			if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(c, "goes back to the merge gate: policy-bot now passes") {
				t.Fatalf("the return is narrated: %q", c)
			}
			if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Armed()) != 1 || g.f.Armed()[0] != "PR_12 abc" {
				t.Fatalf("%s %v", tk.Status.Phase, g.f.Armed())
			}
		})
	}
}

// N1's bound: a policy-bot that flaps between pending and success re-enters the gate at most
// maxGateReentries times, then a human keeps the pull request.
func TestAFlappingPolicyCannotLoop(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	entries := 0
	for range 10 {
		g.f.SetChecks(12, green("PENDING"))
		g.reconcile(t, "3buqdlot", 1)
		g.f.SetChecks(12, green("SUCCESS"))
		if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase == v1alpha1.PhaseAwaitingCI {
			entries++
		}
	}
	tk := g.reconcile(t, "3buqdlot", 3)
	if entries != maxGateReentries || tk.Status.GateReentries != maxGateReentries || tk.Status.Phase != v1alpha1.PhaseAwaitingHuman ||
		tk.Status.Reason != "policy_pending" || len(g.f.Armed()) != 0 {
		t.Fatalf("%d entries, %d recorded, %s %s, %v", entries, tk.Status.GateReentries, tk.Status.Phase, tk.Status.Reason, g.f.Armed())
	}
}

// N1: the room reporting the head the hand-off was for proves the factory pushed it: the task
// returns to the gate. A run's push lands before its handoff event does.
func TestAnUnreportedHeadReturnsOnceTheRoomReportsIt(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetPR(gatePR("def", rid(0)))
	g.f.SetChecks(12, green("SUCCESS"))
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "head_unreported" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	g.log.handoff(rid(0), "def")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "reentered_head_reported" || tk.Status.GateReentries != 1 {
		t.Fatalf("%s %s %d", tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries)
	}
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || g.f.Armed()[0] != "PR_12 def" {
		t.Fatalf("%s %v", tk.Status.Phase, g.f.Armed())
	}
}

// N1: verdict_stale is a head the factory moved (R02 holds before it) with no verdict of it. A
// human has nothing to judge there: the gate queues a review of that head, which leads back to
// it, and no hand-off is narrated. The return counts against the cap; past it, a human.
func TestAStaleVerdictIsReviewedAgain(t *testing.T) {
	stale := func(t *testing.T, reentries int32) *rig {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.patch(t, func(tk *v1alpha1.Task) {
			tk.Spec.Template = "pair"
			tk.Status.Verdict, tk.Status.GateReentries = "approve", reentries
			tk.Status.Runs = append(tk.Status.Runs,
				v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", Phase: "Succeeded", Verdict: "approve", HeadSHA: "old"},
				v1alpha1.RunRecord{ID: rid(2), Role: "implementer", Trigger: "ci", Phase: "Succeeded"})
		})
		g.log.handoff(rid(2), "abc") // a fix run, before this change, went from its push straight to the gate
		g.f.SetPR(gatePR("abc", rid(2)))
		g.f.SetChecks(12, green("SUCCESS"))
		return g
	}
	g := stale(t, 0)
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.NextRole != "reviewer" || tk.Status.Reason != "rereview_verdict_stale" ||
		tk.Status.GateReentries != 1 {
		t.Fatalf("%s %s %s %d", tk.Status.Phase, tk.Status.NextRole, tk.Status.Reason, tk.Status.GateReentries)
	}
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); strings.Contains(c, "waits for a maintainer") || !strings.Contains(c, "reviewed again") {
		t.Fatalf("%q", c)
	}
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseReviewing || current(tk).Role != "reviewer" || current(tk).HeadSHA != "abc" {
		t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Runs)
	}
	g = stale(t, maxGateReentries)
	if tk = g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "verdict_stale" {
		t.Fatalf("past the cap a human keeps it: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// N1 review: a return the factory cannot read (the room log, the checks) is no return, and never
// blocks the reminder and the stale close of a pull request a human holds.
func TestAReturnThatCannotBeReadStillReminds(t *testing.T) {
	tk := staleTask(15 * 24 * time.Hour)
	tk.Status.Reason, tk.Status.PullRequest.HeadSHA = "head_unreported", "abc"
	g := newRig(t, tk)
	p := pr12()
	p.HeadSHA = "abc"
	g.f.SetPR(p)
	g.log.failEvents = errors.New("broker unavailable")
	g.remindedAndAged(t)
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseClosed || got.Status.Reason != "stale" {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
}

// N1's constraint: only a transient hand-off of a head nobody else touched returns to the gate.
// A human's push, a maintainer's review or comment, or a substantive reason keeps the human's.
func TestASubstantiveHandOffStaysWithTheHuman(t *testing.T) {
	later := now.Add(time.Minute)
	for name, tc := range map[string]struct {
		handOff func(g *rig)
		after   func(g *rig)
	}{
		"human push": {
			after: func(g *rig) { g.f.SetPR(gatePR("def", rid(0))) }, // the trailer is a claim anyone can write
		},
		"maintainer review": {
			after: func(g *rig) {
				p := gatePR("abc", rid(0))
				p.Reviews = []forge.Review{{ID: 7, Author: "Smana", State: "COMMENTED", Body: "looking", At: later}}
				g.f.SetPR(p)
			},
		},
		"maintainer comment": {
			after: func(g *rig) {
				p := gatePR("abc", rid(0))
				p.Comments = []forge.Comment{{ID: 8, Author: "Smana", Body: "hold on", At: later}}
				g.f.SetPR(p)
			},
		},
		"substantive reason": {
			handOff: func(g *rig) { g.r.Cfg.Current().Repositories[0].Merge.MaxPerDay = 0 }, // auto_merge_cap
			after:   func(g *rig) { g.r.Cfg.Current().Repositories[0].Merge.MaxPerDay = 10 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetPR(gatePR("abc", rid(0)))
			g.f.SetChecks(12, green("PENDING"))
			if tc.handOff != nil {
				g.f.SetChecks(12, green("SUCCESS"))
				tc.handOff(g)
			}
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman {
				t.Fatal(tk.Status.Phase)
			}
			tc.after(g)
			g.f.SetChecks(12, green("SUCCESS"))
			if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.GateReentries != 0 ||
				len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s %d %v", tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries, g.f.Armed())
			}
		})
	}
}

// Human path AM1: an approved merge is the merger's merge of the head a maintainer approved. It is
// outside the caps (no armedAt), labelled factory/approved-merge (and factory/merged:<policy> when a
// policy would have decided it: TestAMergeCountsForThePolicyThatDecided), counted
// approved_merged, and Done at once: no Verifying, so main_red never reverts it. A maintainer's
// factory/revert still opens the revert (R-B2).
func TestAnApprovedMergeIsAHumanMergeTheMergerMade(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = config.Class{}                                           // unarmed: only the approval can merge it
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{Live: true, Oracle: &config.Oracle{Probe: "x"}} // live, never a diff's (MR1)
	g.f.SetChecks(12, green("SUCCESS"))
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "no_policy_matched" ||
		got.Status.PullRequest.HandedOffAt == nil || !got.Status.PullRequest.HandedOffAt.Time.Equal(now) ||
		got.Status.PullRequest.HandedOffReason != "no_policy_matched" {
		t.Fatalf("AM9: the first hand-off is recorded: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
	// The approval comes ten minutes after the hand-off, and returns the task to the gate.
	g.r.Now = func() time.Time { return now.Add(10 * time.Minute) }
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(10 * time.Minute)}}
	g.f.SetPR(pr)
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_approved" {
		t.Fatalf("return: %s %s", got.Status.Phase, got.Status.Reason)
	}
	if !slices.Contains(g.metrics.recorded, "wait AwaitingHuman no_policy_matched docs-links 600") {
		t.Fatalf("AM9: the wait carries the hand-off's reason and the class: %q", g.metrics.recorded)
	}
	g.approvalSettles()
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" ||
		got.Status.PullRequest.ApprovedBy != "Smana" || got.Status.PullRequest.ArmedAt != nil {
		t.Fatalf("%s %+v", got.Status.Phase, got.Status.PullRequest)
	}
	if a := g.f.Armed(); len(a) != 1 || a[0] != "PR_12 abc" {
		t.Fatalf("merged %q, want the approved head", a)
	}
	pr, _ = g.f.PullRequest(t.Context(), 12)
	pr.State, pr.MergedBy, pr.MergeCommitSHA, pr.MergedAt = "MERGED", "ogenki-agent-merger[bot]", "m1", now.Add(10*time.Minute)
	g.f.SetPR(pr)
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseDone || got.Status.Reason != "merged" || got.Status.PullRequest.AutoMerged {
		t.Fatalf("%s %s autoMerged=%v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest.AutoMerged)
	}
	// No policy decided it, so it is in no policy's ledger: docs-links is only what triage predicted.
	if a := g.f.Added(12); slices.Contains(a, MergedLabel("docs-links")) || !slices.Contains(a, ApprovedMergeLabel) ||
		slices.Contains(a, AutoMergedLabel("docs-links")) {
		t.Fatalf("labels %q", a)
	}
	if !slices.Contains(g.metrics.recorded, "pr docs-links approved_merged") || slices.Contains(g.metrics.recorded, "pr docs-links auto_merged") {
		t.Fatalf("outcomes %q", g.metrics.recorded)
	}
	if h := slices.DeleteFunc(slices.Clone(g.metrics.recorded), func(s string) bool { return !strings.HasPrefix(s, "handoff_to_merge ") }); len(h) != 1 ||
		h[0] != "handoff_to_merge docs-links no_policy_matched approved 600" {
		t.Fatalf("AM9: one hand-off to merge observation: %q", h)
	}
	// R-B2: a maintainer's factory/revert on the approved merge opens the revert, and keeps its two labels.
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
	if err := g.c.Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseReverted || got.Status.Reason != "revert_requested" || len(g.f.Reverts()) != 1 {
		t.Fatalf("%s %s %v", got.Status.Phase, got.Status.Reason, g.f.Reverts())
	}
	if slices.Contains(g.f.Added(12), AutoMergedLabel("docs-links")) {
		t.Fatalf("an approved merge is never labelled auto-merged: %q", g.f.Added(12))
	}
}

// AM1: a maintainer's own merge of a pull request the merger was sent on the approval is a human
// merge: MergedHow is cleared, so factory/revert never opens a revert of it.
func TestAHumanMergeAfterAnApprovedArmIsNotTheMergers(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAutoMerging)
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	tk.Status.PullRequest.MergedHow, tk.Status.PullRequest.ApprovedBy = "approved", "Smana"
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now})
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.MergedHow != "" || got.Status.PullRequest.ApprovedBy != "" ||
		slices.Contains(g.f.Added(12), ApprovedMergeLabel) {
		t.Fatalf("%s %+v %q", got.Status.Phase, got.Status.PullRequest, g.f.Added(12))
	}
	got.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
	if g.r.revertable(g.r.Cfg.Current(), got) {
		t.Fatal("a human's merge is never reverted by the factory")
	}
}

// AM1: a push after an approved arm spends the arm. The task returns to the gate with MergedHow
// cleared, so a maintainer's merge of the new head, through the gate's bypass branch, is never
// read as the merger's and never reverted by the factory.
func TestAPushAfterAnApprovedArmSpendsTheArm(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAutoMerging)
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	tk.Status.PullRequest.MergedHow, tk.Status.PullRequest.ApprovedBy = "approved", "Smana"
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.HeadSHA = "def"
	g.f.SetPR(pr)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "head_moved" ||
		got.Status.PullRequest.MergedHow != "" || got.Status.PullRequest.ApprovedBy != "" {
		t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
	pr.State, pr.MergedBy, pr.MergeCommitSHA, pr.MergedAt = "MERGED", "Smana", "m1", now
	g.f.SetPR(pr)
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.MergedHow != "" {
		t.Fatalf("%s %+v", got.Status.Phase, got.Status.PullRequest)
	}
	got.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
	if g.r.revertable(g.r.Cfg.Current(), got) {
		t.Fatal("a maintainer's merge after a spent arm is never reverted by the factory")
	}
}

// handedOff puts the rig's task in AwaitingHuman for reason, handed off an hour before now.
func (g *rig) handedOff(t *testing.T, reason string, reentries int32) {
	t.Helper()
	g.patch(t, func(tk *v1alpha1.Task) {
		since := metav1.NewTime(now.Add(-time.Hour))
		tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries, tk.Status.PhaseSince = v1alpha1.PhaseAwaitingHuman, reason, reentries, &since
	})
}

// Human path AM2: a maintainer's approval of the hand-off head returns an agent task to the gate
// from any hand-off a human's judgement covers, once per review and uncounted; the eight by-hand
// reasons never return on it.
func TestAnApprovalReturnsATaskToTheGate(t *testing.T) {
	for _, tc := range []struct {
		reason string
		back   bool
	}{
		{"no_policy_matched", true}, {"patch_too_large", true}, {"no_approving_verdict", true}, {"maintainer_approved", true},
		{"policy_pending", true}, {"shadow_would_arm", true}, {"gate_path", false}, {"not_mergeable", false}, {"steering_path", false},
		{"upkeep_path", false}, {"foreign_trailer", false}, {"human_commit_in_pr", false}, {"draft_pr", false}, {"draft_mode_mismatch", false},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.handedOff(t, tc.reason, maxGateReentries) // the cap never counts an approval
			pr, _ := g.f.PullRequest(t.Context(), 12)
			pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
			g.f.SetPR(pr)
			got := g.reconcile(t, "3buqdlot", 1)
			if back := got.Status.Phase == v1alpha1.PhaseAwaitingCI && got.Status.Reason == "reentered_approved"; back != tc.back {
				t.Fatalf("%s: %s %s", tc.reason, got.Status.Phase, got.Status.Reason)
			}
			if tc.back {
				if got.Status.GateReentries != maxGateReentries || !slices.Contains(got.Status.Handled, int64(-77)) {
					t.Fatalf("reentries %d handled %v", got.Status.GateReentries, got.Status.Handled)
				}
				g.handedOff(t, tc.reason, maxGateReentries)
				if again := g.reconcile(t, "3buqdlot", 1); again.Status.Reason == "reentered_approved" {
					t.Fatal("one review returns once")
				}
			}
		})
	}
}

// AM2 with the switch off: an approval returns nothing and merges nothing. It is shown beside the
// reason, which stands (TestAnApprovalIsShownWithApproveToMergeOff).
func TestAnApprovalReturnsNothingWithTheSwitchOff(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
	g.handedOff(t, "no_policy_matched", 0)
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
	g.f.SetPR(pr)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "no_policy_matched" || got.Status.GateReentries != 0 ||
		len(g.f.Armed()) != 0 || got.Status.PullRequest.Approval == nil {
		t.Fatalf("%s %s reentries %d merged %q approval %+v", got.Status.Phase, got.Status.Reason, got.Status.GateReentries, g.f.Armed(),
			got.Status.PullRequest.Approval)
	}
}

// AM2, as ruled for Task 2: a changes_requested hand-off returns on a maintainer's approval of the
// hand-off head once no maintainer's newest review is a request for changes (the request is lifted),
// and stays with the human while another maintainer's request is still that maintainer's newest.
func TestALiftedRequestForChangesReturnsOnTheApproval(t *testing.T) {
	for name, tc := range map[string]struct {
		others []forge.Review
		back   bool
	}{
		"lifted":      {back: true},
		"outstanding": {others: []forge.Review{{ID: 71, Author: "octocat", State: "CHANGES_REQUESTED", Commit: "abc", At: now.Add(-30 * time.Minute)}}},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.r.Cfg.Current().Repositories[0].Maintainers = []string{"Smana", "octocat"}
			// Smana asked for changes on the old head; the revision run that answered them pushed abc.
			request := forge.Review{ID: 70, Author: "Smana", State: "CHANGES_REQUESTED", Commit: "old", At: now.Add(-2 * time.Hour)}
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Handled = []int64{70, 71} })
			pr := gatePR("abc", rid(0))
			pr.Reviews = append([]forge.Review{request}, tc.others...)
			g.f.SetPR(pr)
			g.f.SetChecks(12, green("SUCCESS"))
			if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "changes_requested" {
				t.Fatalf("hand-off: %s %s", got.Status.Phase, got.Status.Reason)
			}
			pr.Reviews = append(pr.Reviews, forge.Review{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)})
			g.f.SetPR(pr)
			g.approvalSettles()
			got := g.reconcile(t, "3buqdlot", 1)
			if back := got.Status.Phase == v1alpha1.PhaseAwaitingCI && got.Status.Reason == "reentered_approved"; back != tc.back {
				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
			}
			if !tc.back {
				return
			}
			if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
				t.Fatalf("arms on the approval: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
			}
		})
	}
}

// Human path AM5: with approveToMerge, an agent task capped today returns on the next UTC day, on
// the same head and counted. Off, it stays with a human as before the switch existed.
func TestACappedTaskReturnsOnTheNextDay(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("approveToMerge=%t", on), func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = on
			g.handedOff(t, "auto_merge_cap", 0)
			if got := g.reconcile(t, "3buqdlot", 1); got.Status.Reason != "auto_merge_cap" {
				t.Fatalf("same day: %s", got.Status.Reason)
			}
			g.r.Now = func() time.Time { return now.Add(26 * time.Hour) }
			got := g.reconcile(t, "3buqdlot", 1)
			if back := got.Status.Phase == v1alpha1.PhaseAwaitingCI && got.Status.Reason == "reentered_day_turned" && got.Status.GateReentries == 1; back != on {
				t.Fatalf("%s %s %d", got.Status.Phase, got.Status.Reason, got.Status.GateReentries)
			}
			if !on && (got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "auto_merge_cap") {
				t.Fatalf("off: %s %s", got.Status.Phase, got.Status.Reason)
			}
		})
	}
}

// Human path AM5 (R-I11): with approveToMerge, an agent task handed off class_paused returns,
// counted, once a clean ledger makes paused read false. Off, it stays with a human.
func TestAPausedTaskReturnsWhenThePauseLifts(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("approveToMerge=%t", on), func(t *testing.T) {
			old := metav1.NewTime(now.Add(-3 * time.Hour))
			reverted := awaiting()
			reverted.Name, reverted.Spec.PredictedClass, reverted.Status.Phase = "1reverted", "docs-links", v1alpha1.PhaseReverted
			reverted.Status.PullRequest.Number, reverted.Status.PullRequest.AutoMerged = 9, true
			reverted.Status.PullRequest.MergedAt, reverted.Status.Runs = &old, nil
			g := mergeRig(t, v1alpha1.PhaseAwaitingHuman, reverted)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = on
			g.handedOff(t, "class_paused", 0)
			if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "class_paused" {
				t.Fatalf("still paused: %s %s", got.Status.Phase, got.Status.Reason)
			}
			if err := g.c.Delete(t.Context(), reverted); err != nil { // the ledger is clean: no revert in the window
				t.Fatal(err)
			}
			got := g.reconcile(t, "3buqdlot", 1)
			if back := got.Status.Phase == v1alpha1.PhaseAwaitingCI && got.Status.Reason == "reentered_unpaused" && got.Status.GateReentries == 1; back != on {
				t.Fatalf("%s %s %d", got.Status.Phase, got.Status.Reason, got.Status.GateReentries)
			}
			if !on && (got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "class_paused") {
				t.Fatalf("off: %s %s", got.Status.Phase, got.Status.Reason)
			}
		})
	}
}

// AM3 (final review I1): the hand-off names the one action. With approveToMerge, an agents pull
// request's hand-off says "approve this pull request" unless its reason is one a human fixes by
// hand; off, or adopted, every hand-off keeps the bypass instructions.
func TestTheHandOffTextFollowsTheReason(t *testing.T) {
	approvable := []string{"no_policy_matched", "patch_too_large", "policy_pending", "no_approving_verdict",
		"maintainer_approved", "approval_stale", "auto_merge_cap", "class_paused", "file_not_allowed"}
	byHand := []string{"not_agent_authored", "gate_path", "contract_modified", "not_owned", "steering_path", "upkeep_path", "foreign_trailer",
		"not_mergeable", "human_commit_in_pr", "head_unreported", "draft_pr", "draft_mode_mismatch", "policy_absent", "policy_invalid", "closes_parent"}
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = on
		for _, adopted := range []bool{false, true} {
			for _, reason := range append(slices.Clone(approvable), byHand...) {
				want := on && !adopted && slices.Contains(approvable, reason)
				body := g.r.handOff(g.r.Cfg.Current(), &tk, reason, adopted).Body
				if got := strings.Contains(body, "approve this pull request"); got != want || got == strings.Contains(body, "bypass rules") {
					t.Errorf("on=%t adopted=%t %s: %q", on, adopted, reason, body)
				}
			}
			// D20.6: changes_requested says what an approval of the current head does, never bypass rules. It
			// merges an agent's pull request with approveToMerge alone.
			want := "if that merges nothing, a maintainer merges it by hand"
			if on && !adopted {
				want = "approves the current head again, and the merger merges it"
			}
			if body := g.r.handOff(g.r.Cfg.Current(), &tk, "changes_requested", adopted).Body; !strings.Contains(body, want) || strings.Contains(body, "the merger merges it") != (on && !adopted) || strings.Contains(body, "bypass rules") {
				t.Errorf("on=%t adopted=%t changes_requested: %q, want %q", on, adopted, body, want)
			}
		}
	}
}

// Final review I1: a human's push under a maintainer's approval hands off human_commit_in_pr with
// the bypass instructions, and the approval does not send it back: the push check would refuse
// the same head again on every approval.
func TestAHumanCommitUnderAnApprovalIsHandedOffByHand(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
	g.f.SetPR(pr)
	g.f.SetChecks(12, green("SUCCESS"))
	// The human's push lands after the run ended (AM1: row 3 reads its time and refuses it first).
	g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "push", Actor: "Smana", Before: "c1", After: "abc", At: now},
		forge.Push{Type: "branch_creation", Actor: "ogenki-agents[bot]", After: "c1"})
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "human_commit_in_pr" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s %v", got.Status.Phase, got.Status.Reason, g.f.Armed())
	}
	if c := strings.Join(eventCommentBodies(g.f, 12), "\n"); !strings.Contains(c, "bypass rules") || strings.Contains(c, "approve this pull request") {
		t.Fatalf("the hand-off names the bypass: %q", c)
	}
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "human_commit_in_pr" {
		t.Fatalf("no approval returns it: %s %s", got.Status.Phase, got.Status.Reason)
	}
}

// Final review I1: a page-filling diff hands a class's decision off patch_too_large, saying
// "approve"; the approval that follows arms on the human's judgement without comparing the diff
// again, so it merges instead of handing the same head off once more. Only GitHub's list of the
// pull request's files is read, for the paths no approval covers (D22).
func TestAnApprovalMergesAPatchTooLargeToRead(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.f.SetDiffError(fmt.Errorf("wrapped: %w", forge.ErrDiffTooLarge))
	g.f.SetPullFiles(12, forge.FilePatch{Path: testFile, Status: "modified"})
	g.f.SetChecks(12, green("SUCCESS"))
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "patch_too_large" {
		t.Fatalf("hand-off: %s %s", got.Status.Phase, got.Status.Reason)
	}
	if c := strings.Join(eventCommentBodies(g.f, 12), "\n"); !strings.Contains(c, "approve this pull request") {
		t.Fatalf("the hand-off says approve: %q", c)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
	g.f.SetPR(pr)
	g.approvalSettles()
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_approved" {
		t.Fatalf("return: %s %s", got.Status.Phase, got.Status.Reason)
	}
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
		t.Fatalf("arms on the approval: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
	if a := g.f.Armed(); len(a) != 1 || a[0] != "PR_12 abc" {
		t.Fatalf("merged %q", a)
	}
}

// Final review I1, on an unreadable file: the class's hand-off reads diff_unreadable and asks for an
// approval in its own words (the file is inspected, not merged by hand), and the approval that
// follows arms on GitHub's list of the pull request's files instead of handing the head off again.
func TestAnApprovalMergesAHeadWithAnUnreadableFile(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.f.SetDiffError(fmt.Errorf("wrapped: %w", forge.ErrNotAFile))
	g.f.SetPullFiles(12, forge.FilePatch{Path: testFile, Status: "modified"})
	g.f.SetChecks(12, green("SUCCESS"))
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "diff_unreadable" {
		t.Fatalf("hand-off: %s %s", got.Status.Phase, got.Status.Reason)
	}
	c := strings.Join(eventCommentBodies(g.f, 12), "\n")
	if !strings.Contains(c, "could not be read") || !strings.Contains(c, "inspects") || strings.Contains(c, "merges by hand") {
		t.Fatalf("the hand-off does not say the file is inspected, then approved: %q", c)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
	g.f.SetPR(pr)
	g.approvalSettles()
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_approved" {
		t.Fatalf("return: %s %s", got.Status.Phase, got.Status.Reason)
	}
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
		t.Fatalf("arms on the approval: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
}

// Final review M1: a shadow hand-off records the head it judged, so a maintainer's approval of
// that head returns the agent task to the gate, which merges it on the approval.
func TestAnApprovalOfAShadowHandOffReturnsIt(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = config.Class{Shadow: true}
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{}          // MR1: the only other policy, unarmed
	g.patch(t, func(tk *v1alpha1.Task) { tk.Status.PullRequest.HeadSHA = "old" }) // what detectPR last wrote
	g.f.SetChecks(12, green("SUCCESS"))
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "shadow_would_arm" || got.Status.PullRequest.HeadSHA != "abc" {
		t.Fatalf("shadow: %s %s head %q", got.Status.Phase, got.Status.Reason, got.Status.PullRequest.HeadSHA)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
	g.f.SetPR(pr)
	g.approvalSettles()
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_approved" {
		t.Fatalf("return: %s %s", got.Status.Phase, got.Status.Reason)
	}
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
		t.Fatalf("arms on the approval: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
}

// racingMerger merges like the fake, as GitHub does (the pull request reads MERGED by the merger at
// once), after race(op): a write to the task that lands between the pass's read and its status write.
type racingMerger struct {
	forge.Merger
	g    *rig
	race func(op string)
}

func (m racingMerger) RevertPR(ctx context.Context, of forge.RevertOf) (forge.Revert, error) {
	m.race("revert")
	return m.Merger.RevertPR(ctx, of)
}

func (m racingMerger) EnableAutoMerge(ctx context.Context, nodeID, head string) error {
	m.race("arm")
	return m.Merger.EnableAutoMerge(ctx, nodeID, head)
}

func (m racingMerger) Merge(ctx context.Context, nodeID, head string) error {
	m.race("merge")
	if err := m.Merger.Merge(ctx, nodeID, head); err != nil {
		return err
	}
	pr, _ := m.g.f.PullRequest(ctx, 12)
	pr.State, pr.MergedBy, pr.MergeCommitSHA, pr.MergedAt = "MERGED", "ogenki-agent-merger[bot]", "m1", now.Add(10*time.Minute)
	m.g.f.SetPR(pr)
	return nil
}

// N6 (aws-0, ai-native-ref#249): the pass that merges on a maintainer's approval read a task another
// write had moved on (the reentry pass's second write, its narration and facts), so its status write
// conflicted after the merge had landed. The whole pass was dropped: mergedHow, approvedBy, the
// decision's metric. The replay found the pull request merged by the merger in AwaitingCI and took
// it for a class's auto-merge: factory/auto-merged, Verifying, revertable on main_red. The merge is
// irreversible, so what it decided is written whatever else moved the task meanwhile.
func TestAnApprovedMergeSurvivesAConflictingWrite(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = config.Class{}                                           // unarmed: only the approval can merge it
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{Live: true, Oracle: &config.Oracle{Probe: "x"}} // live, never a diff's (MR1)
	g.f.SetChecks(12, green("SUCCESS"))
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman {
		t.Fatalf("hand-off: %s %s", got.Status.Phase, got.Status.Reason)
	}
	g.r.Now = func() time.Time { return now.Add(10 * time.Minute) }
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(10 * time.Minute)}}
	g.f.SetPR(pr)
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Reason != "reentered_approved" {
		t.Fatalf("return: %s %s", got.Status.Phase, got.Status.Reason)
	}
	g.approvalSettles()
	raced := false
	g.r.Merger = racingMerger{Merger: g.f, g: g, race: func(string) {
		raced = true
		g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Narrated = append(tk.Status.Narrated, "concurrent-write") })
	}}
	// The arm pass, then the controller's replays of it.
	for range 3 {
		_, _ = g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}})
	}
	got := g.reconcile(t, "3buqdlot", 0)
	if !raced || len(g.f.Armed()) != 1 {
		t.Fatalf("one merge, raced: %v %q", raced, g.f.Armed())
	}
	if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.AutoMerged || got.Status.PullRequest.MergedHow != "approved" ||
		got.Status.PullRequest.ApprovedBy != "Smana" || got.Status.PullRequest.DecidedHeadSHA != "abc" {
		t.Fatalf("the approval is lost: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
	if !slices.Contains(got.Status.Narrated, "concurrent-write") {
		t.Fatalf("the other write is kept: %q", got.Status.Narrated)
	}
	if a := g.f.Added(12); !slices.Contains(a, ApprovedMergeLabel) || slices.Contains(a, AutoMergedLabel("docs-links")) {
		t.Fatalf("labels %q", a)
	}
	for _, m := range []string{"merge_decision docs-links arm maintainer_approved", "pr docs-links approved_merged"} {
		if !slices.Contains(g.metrics.recorded, m) {
			t.Fatalf("missing %q in %q", m, g.metrics.recorded)
		}
	}
	if slices.Contains(g.metrics.recorded, "pr docs-links auto_merged") {
		t.Fatalf("counted auto_merged: %q", g.metrics.recorded)
	}
}

// N6, the revert: a conflict after the revert PR opened dropped its number and the drill mark with
// the pass, and the replay opened a second revert, a real one for the breaker.
func TestARevertSurvivesAConflictingWrite(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseDone)
	merged := metav1.NewTime(now)
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label", v1alpha1.AnnotationDrill: "true"}
		tk.Status.Reason = "merged"
		tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.MergedAt = "m1", &merged
		tk.Status.PullRequest.MergedHow, tk.Status.PullRequest.ApprovedBy = "approved", "Smana"
	})
	raced := false
	g.r.Merger = racingMerger{Merger: g.f, g: g, race: func(op string) {
		if op == "revert" && !raced {
			raced = true
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Narrated = append(tk.Status.Narrated, "concurrent-write") })
		}
	}}
	for range 3 {
		_, _ = g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}})
	}
	got := g.reconcile(t, "3buqdlot", 0)
	if !raced || len(g.f.Reverts()) != 1 {
		t.Fatalf("one revert, raced: %v %q", raced, g.f.Reverts())
	}
	if got.Status.Phase != v1alpha1.PhaseReverted || got.Status.PullRequest.RevertNumber != 901 || !got.Status.PullRequest.Drill ||
		!slices.Contains(got.Status.Narrated, "concurrent-write") {
		t.Fatalf("%s %s %+v %q", got.Status.Phase, got.Status.Reason, got.Status.PullRequest, got.Status.Narrated)
	}
}

// N6 review: a task whose revert number and original head were written but whose end was lost
// finishes from that revert. It opens and arms nothing, and records the outcome once.
func TestARevertWrittenButNotEndedIsFinished(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseDone)
	merged := metav1.NewTime(now)
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
		tk.Status.Reason = "merged"
		tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.MergedAt = "m1", &merged
		tk.Status.PullRequest.MergedHow, tk.Status.PullRequest.ApprovedBy = "approved", "Smana"
		tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "revhead"
		tk.Status.Narrated = append(tk.Status.Narrated, "concurrent-write")
	})
	g.f.SetPR(forge.PR{Number: 901, NodeID: "PR_revert", State: "OPEN", Title: "Revert", Author: "ogenki-agent-merger[bot]", BaseRef: "main", HeadRef: "revert-12-head", HeadSHA: "revhead"})
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseReverted || len(g.f.Reverts()) != 0 || !slices.Contains(got.Status.Narrated, "concurrent-write") {
		t.Fatalf("%s %s reverts %q %q", got.Status.Phase, got.Status.Reason, g.f.Reverts(), got.Status.Narrated)
	}
	if a := g.f.Armed(); len(a) != 0 {
		t.Fatalf("the replay enabled native auto-merge: %q", a)
	}
	if n := len(slices.DeleteFunc(slices.Clone(g.metrics.recorded), func(s string) bool { return s != "pr docs-links reverted" })); n != 1 {
		t.Fatalf("reverted counted %d times: %q", n, g.metrics.recorded)
	}
	if c := strings.Join(g.f.Comments(12), "\n"); strings.Count(c, "#901") == 0 {
		t.Fatalf("the revert is narrated on the pull request: %q", c)
	}
}

// D11: the arm row's success is posted before the factory merges, in the same pass, so the gate's
// own merge satisfies a ruleset that requires maku/merge-gate.
func TestTheGateStatusIsPostedBeforeTheMerge(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if got, want := g.f.GateSequence(), []string{"status abc success", "merge PR_12 abc"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Demo: with merge.gateStatus the gate posts its verdict as maku/merge-gate on the head, once per
// (head, state, description); without it SetStatus is never called.
func TestTheGatePostsItsVerdictOncePerHead(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	g.f.SetChecks(12, forge.Checks{Runs: green("SUCCESS").Runs[:1]}) // a required check unreported: it waits at the gate
	g.reconcile(t, "3buqdlot", 1)
	g.reconcile(t, "3buqdlot", 1)
	got := g.f.Statuses("abc")
	if len(got) != 1 || got[0].Context != GateStatusContext || got[0].State != "pending" || got[0].Description != "docs-links: waiting: CI is running" {
		t.Fatalf("one status per head and verdict, got %+v", got)
	}
}

func TestTheGatePostsAChangedVerdictOnTheSameHead(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	_ = g.f.SetStatus(t.Context(), "abc", "success", GateStatusContext, "docs-links: merging", "") // an earlier pass
	g.f.SetChecks(12, forge.Checks{Runs: green("SUCCESS").Runs[:1]})                               // a required check unreported
	g.reconcile(t, "3buqdlot", 1)
	got := g.f.Statuses("abc")
	if len(got) != 2 || got[1].State != "pending" || got[1].Description != "docs-links: waiting: CI is running" {
		t.Fatalf("a changed verdict is posted, got %+v", got)
	}
}

func TestTheGatePostsEachDecisionPath(t *testing.T) {
	red := green("SUCCESS")
	red.Runs[1].State = "FAILURE"
	for name, c := range map[string]struct {
		checks      forge.Checks
		state, desc string
	}{
		"human": {green("PENDING"), "pending", "review: a human decides: the merge policy is not ready"},
		"wait":  {forge.Checks{Runs: green("SUCCESS").Runs[:1]}, "pending", "docs-links: waiting: CI is running"},
		"red":   {red, "failure", "docs-links: CI is red"},
		"arm":   {green("SUCCESS"), "success", "docs-links: merging"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
			g.f.SetChecks(12, c.checks)
			g.reconcile(t, "3buqdlot", 1)
			got := g.f.Statuses("abc")
			if len(got) != 1 || got[0].State != c.state || got[0].Description != c.desc {
				t.Fatalf("got %+v, want %s %q", got, c.state, c.desc)
			}
		})
	}
}

func TestTheGatePostsNothingWithoutGateStatus(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if got := g.f.Statuses("abc"); len(got) != 0 {
		t.Fatalf("gateStatus is off: %+v", got)
	}
}

// A failed post of a decision that does not merge changes nothing: the task is handed off as
// decided. An arm's failed post is TestAFailedArmStatusAbortsTheMerge's.
func TestAFailedStatusPostDoesNotChangeTheDecision(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	g.f.SetChecks(12, green("PENDING"))
	g.f.SetStatusError(errors.New("403: statuses: write"))
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "policy_pending" {
		t.Fatalf("the hand-off went on regardless: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// gmmrmund (aws-0, Maku v0.39.0): the implementer pushed abc and ended agent_finished with no
// handoff, and a maintainer approved abc after the run ended. The approval is of the head, so the
// hand-off is head_unreported, not approval_stale, and says no approval merges it until the room
// reports it. Once the room reports abc, the task returns to the gate and that same approval arms
// it. Before the report, nothing merges: R02 holds under an approval too.
func TestAnApprovedHeadNoRunReportedArmsOnceTheRoomReportsIt(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.log.evs = nil // the implementer's room_progress named the commit; no handoff did
	g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "branch_creation", Actor: "ogenki-agents[bot]", After: "abc", At: now.Add(-40 * time.Minute)})
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(-10 * time.Minute)}}
	g.f.SetPR(pr)
	g.f.SetChecks(12, green("SUCCESS"))
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "head_unreported" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s %v", got.Status.Phase, got.Status.Reason, g.f.Armed())
	}
	c := strings.Join(eventCommentBodies(g.f, 12), "\n")
	if !strings.Contains(c, "never reported") || strings.Contains(c, "older head") || strings.Contains(c, "approve this pull request") {
		t.Fatalf("the hand-off says what is missing, and that an approval does not merge it: %q", c)
	}
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman || len(g.f.Armed()) != 0 {
		t.Fatalf("no report, no return: %s %s %v", got.Status.Phase, got.Status.Reason, g.f.Armed())
	}
	g.log.handoff(rid(0), "abc")
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_head_reported" {
		t.Fatalf("the report returns it: %s %s", got.Status.Phase, got.Status.Reason)
	}
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" || got.Status.PullRequest.ApprovedBy != "Smana" {
		t.Fatalf("the approval arms it: %s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
	}
	if a := g.f.Armed(); len(a) != 1 || a[0] != "PR_12 abc" {
		t.Fatalf("merged %q, want the approved head", a)
	}
}

func TestGateRecordsHumanCommits(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "push", Actor: "Smana", Before: "c1", After: "abc", At: now},
		forge.Push{Type: "branch_creation", Actor: "ogenki-agents[bot]", After: "c1"})
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Reason != "human_commit_in_pr" || !got.Status.PullRequest.HumanCommits {
		t.Fatalf("%s %v", got.Status.Reason, got.Status.PullRequest.HumanCommits)
	}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now})
	if got = g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseDone || !got.Status.PullRequest.HumanCommits || taskOutcome(got) != "merged_human" {
		t.Fatalf("kept through the merge: %s %v", got.Status.Phase, got.Status.PullRequest.HumanCommits)
	}
	if got := interventions(g.metrics.recorded); !slices.Equal(got, []string{"intervention human_commit none none none"}) {
		t.Fatalf("the human's commit counts once, at the hand-off: %v", got)
	}
}

// R39: a split's part reads no parent at its merge. The mark its triage wrote (status.evaluated, the
// parent having a profile) decides: a part without it completes as on main while the parent's read
// fails; a part with it keeps its provenance check, the parent's read failing all the same.
func TestAPartReadsNoParentAtItsMerge(t *testing.T) {
	bot, claim := "ogenki-agents[bot]", "docs: fix\n\nAgent-Run: "+rid(0)
	for name, c := range map[string]struct {
		evaluated bool
		human     bool
	}{
		"no profile in the family": {false, false},
		"a profiled family":        {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
			tk := g.get(t)
			tk.Spec.Parent = &v1alpha1.Parent{Task: "abcdefgh", Issue: 7, Index: 1, Of: 2}
			if err := g.c.Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			tk = g.get(t)
			tk.Status.Reason, tk.Status.Evaluated = "merge_gate_off", c.evaluated
			if err := g.c.Status().Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
				Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if key.Name == "abcdefgh" {
						return errors.New("the parent's read refused")
					}
					return cl.Get(ctx, key, obj, opts...)
				}})
			g.f.SetCommits(12, forge.Commit{SHA: "abc", Message: claim}, forge.Commit{SHA: "def", Message: "typo"})
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now,
				HeadRef: "agent/3buqdlot", HeadSHA: "def", Author: bot, HeadMessage: claim})
			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.HumanCommits != c.human || got.Status.PullRequest.MergeCommitSHA != "m1" {
				t.Fatalf("%s %s %+v, want Done with human %v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest, c.human)
			}
		})
	}
}

// R39: the merged pull request's provenance is read for the evaluation alone. A task with no profile
// completes whatever the branch record and commit list say, recording no human_commit; its best-effort
// read goes to Edited for the room's facts alone.
func TestANoProfileMergeCompletesAsOnMain(t *testing.T) {
	for name, phase := range map[string]string{"via AwaitingHuman": v1alpha1.PhaseAwaitingHuman, "via AwaitingCI": v1alpha1.PhaseAwaitingCI} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, phase)
			tk := g.get(t)
			tk.Status.Reason = "merge_gate_off"
			if err := g.c.Status().Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			g.f.SetActivityErr("agent/3buqdlot", errors.New("the branch record is down"))
			g.f.SetCommitsTruncated(12)
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now,
				HeadRef: "agent/3buqdlot", HeadSHA: "def", Author: "Smana"})
			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.HumanCommits || got.Status.PullRequest.MergeCommitSHA != "m1" {
				t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.PullRequest)
			}
			if got := interventions(g.metrics.recorded); len(got) != 0 {
				t.Fatalf("no profile, no human_commit: %v", got)
			}
		})
	}
}

// The room's facts still say that a person changed it, when the read answers, and how large it was.
func TestANoProfileMergeSaysWhetherAPersonChangedIt(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now,
		HeadRef: "agent/3buqdlot", HeadSHA: "a-person-pushed-this", Author: "Smana", ChangedFiles: 14})
	got := g.reconcile(t, "3buqdlot", 1)
	if pr := got.Status.PullRequest; got.Status.Phase != v1alpha1.PhaseDone || pr.HumanCommits || !pr.Edited || pr.ChangedFiles != 14 {
		t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, pr)
	}
	if got := interventions(g.metrics.recorded); len(got) != 0 {
		t.Fatalf("no profile, no human_commit: %v", got)
	}
}

// A human pushes and merges between two reconciles: the merged pull request is read by the gate's
// provenance, never by who merged it: the room's reported head, every commit's Agent-Run claim, and
// every push the agents App's in GitHub's record of the branch, read past the deletion that follows
// a merge. A trailer a human kept proves nothing; a record nobody wrote proves nothing either.
func TestAMergeBetweenReconcilesReadsHumanCommits(t *testing.T) {
	bot, claim := "ogenki-agents[bot]", "docs: fix\n\nAgent-Run: "+rid(0)
	botOnly := []forge.Push{{Type: "branch_deletion", Actor: "Smana", Before: "abc"},
		{Type: "push", Actor: bot, Before: "c1", After: "abc"}, {Type: "branch_creation", Actor: bot, After: "c1"}}
	humanPush := []forge.Push{{Type: "branch_deletion", Actor: "Smana", Before: "abc"},
		{Type: "push", Actor: bot, Before: "c1", After: "abc"}, {Type: "push", Actor: "Smana", Before: "c0", After: "c1"},
		{Type: "branch_creation", Actor: bot, After: "c0"}}
	for name, c := range map[string]struct {
		phase    string
		commits  []forge.Commit
		activity []forge.Push
		human    bool
	}{
		"human push, via AwaitingHuman": {v1alpha1.PhaseAwaitingHuman, []forge.Commit{{SHA: "abc", Message: claim}, {SHA: "def", Message: "typo"}}, nil, true},
		"human push, via AwaitingCI":    {v1alpha1.PhaseAwaitingCI, []forge.Commit{{SHA: "abc", Message: claim}, {SHA: "def", Message: "typo"}}, nil, true},
		"bot-only, merged by hand":      {v1alpha1.PhaseAwaitingHuman, nil, nil, false},
		"bot-only, merged at the gate":  {v1alpha1.PhaseAwaitingCI, nil, nil, false},
		"bot-only, the branch deleted":  {v1alpha1.PhaseAwaitingHuman, []forge.Commit{{SHA: "c1", Message: claim}, {SHA: "abc", Message: claim}}, botOnly, false},
		"a human's push under the reported head, trailers kept": {v1alpha1.PhaseAwaitingHuman,
			[]forge.Commit{{SHA: "c0", Message: claim}, {SHA: "c1", Message: claim}, {SHA: "abc", Message: claim}}, humanPush, true},
		"no push recorded": {v1alpha1.PhaseAwaitingHuman, nil, []forge.Push{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, c.phase)
			tk := g.get(t)
			tk.Status.Reason = "merge_gate_off"
			tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "review-floor", Source: "floor", Cohort: "treatment", Resolved: true}
			if err := g.c.Status().Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			head, want := "abc", "accepted"
			if c.human {
				want = "merged_human"
			}
			if c.commits != nil {
				head = c.commits[len(c.commits)-1].SHA
				g.f.SetCommits(12, c.commits...)
			}
			if c.activity != nil {
				g.f.SetActivity("agent/3buqdlot", c.activity...)
			}
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now,
				HeadRef: "agent/3buqdlot", HeadSHA: head, Author: bot, HeadMessage: claim})
			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseDone || got.Status.PullRequest.HumanCommits != c.human || taskOutcome(got) != want {
				t.Fatalf("%s %s human %v, want %s", got.Status.Phase, got.Status.Reason, got.Status.PullRequest.HumanCommits, want)
			}
			g.settled(t, "3buqdlot")
			if !slices.ContainsFunc(g.metrics.recorded, func(m string) bool { return strings.HasPrefix(m, "task_outcome ") && strings.Contains(m, " "+want+" ") }) {
				t.Fatalf("%v", g.metrics.recorded)
			}
			var counted []string
			if c.human {
				counted = []string{"intervention human_commit treatment review-floor none"}
			}
			if got := interventions(g.metrics.recorded); !slices.Equal(got, counted) {
				t.Fatalf("interventions %v, want %v", got, counted)
			}
		})
	}
}

// The last decision per class is remembered as the marker is posted, with the MergePolicy
// generation it was made under (D5); the marker carries policygen only above 0, so a class the
// config file serves prints none.
func TestADecisionIsRecordedWithItsPolicyGeneration(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	g.r.Decisions = &decision.Recorder{}
	g.f.SetChecks(12, green("SUCCESS"))
	tk := g.reconcile(t, "3buqdlot", 1)
	got := g.r.Decisions.Latest(tk.Spec.Repository)["docs-links"]
	if got.Verdict != "shadow" || got.Reason != "shadow_would_arm" || got.Generation != 0 || !got.At.Equal(g.r.Now()) {
		t.Fatalf("%+v", got)
	}
	// No repogen= and no policygen=, and resolved= names the class decided on (B13).
	resolved := config.ShortHash(config.ResolvedHash(g.r.Cfg.Current().RepositoryFor(tk.Spec.Repository).Classes["docs-links"]))
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " resolved="+resolved+" signal=links-only:ok at=2026-09-27T10:00:00Z reviewer=") || strings.Contains(c, "repogen=") || strings.Contains(c, "policygen=") {
		t.Fatalf("%q", c)
	}
}

// B12: a bound class's decision names its own policy's generation and the Repository's.
func TestABoundDecisionRecordsBothGenerations(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	g.r.Cfg.Current().Generations = config.Generations{Repos: map[string]config.RepoGenerations{
		strings.ToLower(awaiting().Spec.Repository): {Repository: 7, Classes: map[string]config.ClassGeneration{"docs-links": {Policy: 4, PolicyName: "docs-links"}}}}}
	g.r.Decisions = &decision.Recorder{}
	g.f.SetChecks(12, green("SUCCESS"))
	tk := g.reconcile(t, "3buqdlot", 1)
	if got := g.r.Decisions.Latest(tk.Spec.Repository)["docs-links"]; got.Generation != 4 {
		t.Fatalf("%+v", got)
	}
	resolved := config.ShortHash(config.ResolvedHash(g.r.Cfg.Current().RepositoryFor(tk.Spec.Repository).Classes["docs-links"]))
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " policygen=4 repogen=7 resolved="+resolved+" signal=links-only:ok at=2026-09-27T10:00:00Z reviewer=") {
		t.Fatalf("%q", c)
	}
}

type cancelOnMergeMerger struct {
	forge.Merger
	cancel   context.CancelFunc
	statuses []struct {
		sha, state, desc string
		ctxErr           error
	}
}

func (m *cancelOnMergeMerger) Merge(ctx context.Context, _, _ string) error {
	m.cancel()
	return ctx.Err()
}

func (m *cancelOnMergeMerger) SetStatus(ctx context.Context, sha, state, statusCtx, desc, targetURL string) error {
	m.statuses = append(m.statuses, struct {
		sha, state, desc string
		ctxErr           error
	}{sha: sha, state: state, desc: desc, ctxErr: ctx.Err()})
	return m.Merger.SetStatus(ctx, sha, state, statusCtx, desc, targetURL)
}

// SEC-M1: when ctx is cancelled during Merge, withdrawGateStatus (and mergeGreenRevert's rollback)
// still posts the withdrawal status using a detached, bounded context.
func TestWithdrawGateStatusUsesDetachedContextOnMergeCancel(t *testing.T) {
	t.Run("awaitingCI", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
		g.f.SetChecks(12, green("SUCCESS"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cm := &cancelOnMergeMerger{Merger: g.f, cancel: cancel}
		g.r.Merger = cm
		var tk v1alpha1.Task
		_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
		err := g.r.awaitingCI(ctx, g.r.Cfg.Current(), &tk)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if len(cm.statuses) != 2 || cm.statuses[0].state != "success" || cm.statuses[1].state != "pending" || cm.statuses[1].ctxErr != nil {
			t.Fatalf("expected success followed by live-ctx pending withdrawal, got %+v", cm.statuses)
		}
	})
	t.Run("mergeGreenRevert", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseReverted)
		g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
		rvPR := forge.PR{Number: 901, NodeID: "PR_revert", State: "OPEN", Author: "ogenki-agent-merger[bot]", BaseRef: "main", HeadRef: "revert-12-head", HeadSHA: "r1"}
		g.f.SetPR(rvPR)
		g.f.SetChecks(901, green("SUCCESS"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cm := &cancelOnMergeMerger{Merger: g.f, cancel: cancel}
		g.r.Merger = cm
		var tk v1alpha1.Task
		_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
		tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "r1"
		merged, err := g.r.mergeGreenRevert(ctx, g.r.Cfg.Current(), &tk, rvPR)
		if merged || !errors.Is(err, context.Canceled) {
			t.Fatalf("expected (false, context.Canceled), got (%v, %v)", merged, err)
		}
		if len(cm.statuses) != 2 || cm.statuses[0].state != "success" || cm.statuses[1].state != "pending" || cm.statuses[1].ctxErr != nil {
			t.Fatalf("expected success followed by live-ctx pending withdrawal, got %+v", cm.statuses)
		}
	})
}

type recordingAutoMergeMerger struct {
	forge.Merger
	heads []string
}

func (m *recordingAutoMergeMerger) EnableAutoMerge(ctx context.Context, nodeID, expectedHeadSHA string) error {
	m.heads = append(m.heads, expectedHeadSHA)
	return m.Merger.EnableAutoMerge(ctx, nodeID, expectedHeadSHA)
}

// SEC-M4: revert records the head GitHub created without enabling native auto-merge.
// mergeGreenRevert / revert replay refuse wrong author, cross-repo fork, non-main base, foreign
// push, or any head later than the recorded one.
func TestRevertAndMergeGreenRevertVerifyProvenance(t *testing.T) {
	t.Run("revert records the original head without native auto-merge", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseVerifying)
		rm := &recordingAutoMergeMerger{Merger: g.f}
		g.r.Merger = rm
		var tk v1alpha1.Task
		_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
		merged := metav1.NewTime(now)
		tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
		_ = g.c.Status().Update(t.Context(), &tk)
		red := green("SUCCESS")
		red.Runs[0].State = "FAILURE"
		g.f.SetCommitChecks("m1", red.Runs...)
		got := g.reconcile(t, "3buqdlot", 1)
		if got.Status.PullRequest.RevertHeadSHA != "revhead" || len(rm.heads) != 0 {
			t.Fatalf("revert head %q, native auto-merge calls %q", got.Status.PullRequest.RevertHeadSHA, rm.heads)
		}
	})

	t.Run("a later merger push is not the created head", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseReverted)
		pr := forge.PR{Number: 901, NodeID: "PR_revert", State: "OPEN", Author: "ogenki-agent-merger[bot]", BaseRef: "main",
			HeadRef: "revert-12-head", HeadSHA: "r2"}
		g.f.SetPR(pr)
		g.f.SetActivity(pr.HeadRef,
			forge.Push{Type: "push", Actor: "ogenki-agent-merger[bot]", Before: "r1", After: "r2"},
			forge.Push{Type: "branch_creation", Actor: "ogenki-agent-merger[bot]", After: "r1"})
		g.f.SetChecks(901, green("SUCCESS"))
		var tk v1alpha1.Task
		_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
		tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "r1"
		merged, err := g.r.mergeGreenRevert(t.Context(), g.r.Cfg.Current(), &tk, pr)
		if err != nil || merged || len(g.f.Armed()) != 0 {
			t.Fatalf("merged %v, err %v, calls %q", merged, err, g.f.Armed())
		}
	})

	for name, tc := range map[string]struct {
		mutate   func(*forge.PR)
		activity []forge.Push
	}{
		"wrong author": {
			mutate: func(p *forge.PR) { p.Author = "attacker" },
		},
		"cross-repo fork": {
			mutate: func(p *forge.PR) { p.CrossRepository = true },
		},
		"non-main base": {
			mutate: func(p *forge.PR) { p.BaseRef = "release" },
		},
		"foreign push": {
			activity: []forge.Push{
				{Type: "push", Actor: "attacker", Before: "r0", After: "r1"},
				{Type: "branch_creation", Actor: "ogenki-agent-merger[bot]", After: "r0"},
			},
		},
	} {
		t.Run("mergeGreenRevert refuses "+name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseReverted)
			pr := forge.PR{
				Number: 901, NodeID: "PR_revert", State: "OPEN",
				Author: "ogenki-agent-merger[bot]", BaseRef: "main",
				HeadRef: "revert-12-head", HeadSHA: "r1",
			}
			if tc.mutate != nil {
				tc.mutate(&pr)
			}
			g.f.SetPR(pr)
			if tc.activity != nil {
				g.f.SetActivity(pr.HeadRef, tc.activity...)
			}
			g.f.SetChecks(901, green("SUCCESS"))
			var tk v1alpha1.Task
			_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
			tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "r1"
			merged, err := g.r.mergeGreenRevert(t.Context(), g.r.Cfg.Current(), &tk, pr)
			if err != nil || merged {
				t.Fatalf("expected (false, nil), got (%v, %v)", merged, err)
			}
			if len(g.f.Armed()) != 0 {
				t.Fatalf("untrusted revert was merged: %q", g.f.Armed())
			}
		})
	}
}

// PERF-M10: closesParent matches closing keywords for the parent issue using the hoisted regex.
func TestClosesParentHoistedRegex(t *testing.T) {
	tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Parent: &v1alpha1.Parent{Issue: 42}}}
	for body, want := range map[string]bool{
		"Closes #42":              true,
		"fixes: #42":              true,
		"resolved #10, #42":       false,
		"Fixes #420":              false,
		"Refs #42":                false,
		"Resolves #99\nFixes #42": true,
	} {
		if got := closesParent(tk, body); got != want {
			t.Errorf("closesParent(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestAutoRevertNeedsNoRevertPolicy(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseReverted)
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{}
	g.r.Cfg.Current().Repositories[0].Merge.AutoRevert = true
	pr := forge.PR{Number: 901, NodeID: "PR_revert", State: "OPEN", Author: "ogenki-agent-merger[bot]", BaseRef: "main",
		HeadRef: "revert-12-head", HeadSHA: "r1"}
	g.f.SetPR(pr)
	g.f.SetChecks(901, green("SUCCESS"))
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
	tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "r1"
	merged, err := g.r.mergeGreenRevert(t.Context(), g.r.Cfg.Current(), &tk, pr)
	if err != nil || !merged || !slices.Contains(g.f.Armed(), "PR_revert r1") {
		t.Fatalf("merged %v, err %v, calls %q", merged, err, g.f.Armed())
	}
}

func TestShadowCommentCarriesEvidenceProgress(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true, Evidence: "low"}, "revert": {Shadow: true}}
	g.r.CleanDecisions = func(context.Context, string, string) (int, bool) { return 3, true }
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "4 of 5 agreed decisions toward going live") || !strings.Contains(c, "Meaning checked by the `links-only` shape.") {
		t.Fatalf("%q", c)
	}
}

func TestArmedCommentNamesTheMatchedPolicyAndMeasurements(t *testing.T) {
	g := declaredRig(t)
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	c := strings.Join(g.f.Comments(12), "\n")
	for _, want := range []string{"Merged automatically by policy `dead-links`", "1 of 3 files, 2 of 20 lines"} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q in:\n%s", want, c)
		}
	}
	if tk.Status.PullRequest.Decision != "1 of 3 files, 2 of 20 lines" {
		t.Fatalf("the room's policy decision is %q", tk.Status.PullRequest.Decision)
	}
}

func TestDecisionDetailsDoNotGoStale(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	tk := g.task(t)
	tk.Status.PullRequest.Decision = "131 lines changed, limit 100"
	g.r.withRecord(g.r.Cfg.Current(), narrate.Event{}, tk, ArmDecision{Verdict: "wait", Reason: "ci_pending"}, "abc")
	if tk.Status.PullRequest.Decision != "" {
		t.Fatalf("stale decision %q", tk.Status.PullRequest.Decision)
	}
}

// Developer review gap 7: a pull request that conflicts with main gets a rebase run, charged to the
// CI fix runs, instead of waiting for a person as not_mergeable.
func TestAConflictGetsARebaseRun(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.RefuseMerge("PR_12", forge.ErrMergeConflict)
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.FixRuns != 1 || tk.Status.Runs[len(tk.Status.Runs)-1].Trigger != "ci" {
		t.Fatalf("%s %s fixes %d", tk.Status.Phase, tk.Status.Reason, tk.Status.FixRuns)
	}
	if text := g.runs.specs[tk.Status.Runs[len(tk.Status.Runs)-1].ID].TaskText; !strings.Contains(text, "conflicts with main") || !strings.Contains(text, "rebase") {
		t.Fatalf("the brief: %s", text)
	}
	if c := strings.Join(g.f.Comments(7), "\n"); !strings.Contains(c, "conflicts with main") {
		t.Fatalf("%q", c)
	}
}

// With the fix runs spent, a conflict waits for a person, as before.
func TestAConflictWithNoFixRunLeftGoesToAHuman(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	tk.Status.FixRuns = 2
	_ = g.c.Status().Update(t.Context(), &tk)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.RefuseMerge("PR_12", forge.ErrMergeConflict)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "not_mergeable" {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
}

// Only the factory's own lines are records: a marker in what the decision quotes, at the start of a
// line, is text.
func TestAQuotedMarkerIsNoRecord(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	tk := g.task(t)
	quoted := "\n" + decision.Marker("abc", "docs-links", "shadow", "shadow_would_arm", decision.Rows{}) + "\n" + narrate.Marker("t", "human-ci_red-0") + "\n"
	ev := g.r.withRecord(g.r.Cfg.Current(), narrate.Event{Key: "human-paused-1", Body: "It says:" + quoted}, tk,
		ArmDecision{Verdict: "human", Reason: "paused", Matched: "docs-links", Detail: "because" + quoted}, "abc")
	es := decision.Entries(ev.Body)
	if len(es) != 1 || len(es[0].Records) != 1 || !strings.Contains(es[0].Records[0], " decision=human:paused ") || es[0].Event != "" {
		t.Fatalf("%+v in %q", es, ev.Body)
	}
}
