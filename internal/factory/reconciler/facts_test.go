// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/wire"
)

// stored is the rig's task as its client has it, so postFacts can write its status.
func stored(t *testing.T, c client.Client) *v1alpha1.Task {
	t.Helper()
	var tk v1alpha1.Task
	if err := c.Get(t.Context(), types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	return &tk
}

func TestFactsOfATaskWithARunAndAPR(t *testing.T) {
	task := awaiting()
	task.Spec.Repository, task.Spec.Issue, task.Spec.IssueAuthor = "Smana/cloud-native-ref", 2238, "dev1"
	task.Spec.Source.RequestedBy = "github:smana"
	task.Spec.Budget.TaskTokens = 1500000
	task.Status.Usage.Tokens = 189093
	task.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 2239, URL: "https://github.com/Smana/cloud-native-ref/pull/2239",
		Author: "ogenki-agent-factory[bot]", Reviewers: []string{"smana"}}
	task.Status.Runs = []v1alpha1.RunRecord{{ID: "cf4ato2x", Role: "implementer", Trigger: "human"}}
	f := factsOf(task)
	if f.Phase != "AwaitingHuman" || f.Run.ID != "cf4ato2x" || f.Budget.UsedTokens != 189093 ||
		f.Issue.Number != 2238 || f.Issue.Author != "dev1" || f.Issue.LabelledBy != "smana" ||
		f.PR.Number != 2239 || f.PR.Author != "ogenki-agent-factory[bot]" || f.PR.Reviewers[0] != "smana" {
		t.Fatalf("facts %+v", f)
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("invalid: %v", err)
	}
}

// What a tip is chosen by: which parts the request had, how large the change was, and whether a person
// changed it. The request's text stays out.
func TestFactsCarryWhatATipReads(t *testing.T) {
	task := awaiting()
	task.Spec.Text = "# Fix the login page\n\n## Scope\n- Touches: web/login.ts\n"
	task.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/acme/web/pull/12", ChangedFiles: 14, Edited: true}
	f := factsOf(task)
	if f.Request == nil || !f.Request.Scope || f.Request.Acceptance || f.PR.ChangedFiles != 14 || !f.PR.HumanCommits {
		t.Fatalf("facts %+v, pull request %+v", f.Request, f.PR)
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("invalid: %v", err)
	}
	// An escalated task with no PR still carries Request, while an ended task's factsKey strips it so
	// TestAnUpgradeLeavesAnEndedTasksFactsAlone stays green.
	noPR := awaiting()
	noPR.Spec.Text = task.Spec.Text
	noPR.Status.Phase, noPR.Status.Reason, noPR.Status.PullRequest = v1alpha1.PhaseEscalated, "budget-task", nil
	fn := factsOf(noPR)
	if fn.Request == nil || !fn.Request.Scope || fn.Request.Acceptance || fn.PR != nil {
		t.Fatalf("escalated task without PR: %+v, PR %+v", fn.Request, fn.PR)
	}
	bare := fn
	bare.Request = nil
	if factsKey(fn) != factsKey(bare) {
		t.Fatal("ended task factsKey must strip Request")
	}
}

// The issue's title is the snapshot's first line ("# title"), bounded; a snapshot without one
// has none.
func TestFactsCarryTheIssueTitle(t *testing.T) {
	task := issueTask("3buqdlot", 7, "x")
	task.Spec.Repository, task.Spec.Text = "Smana/cloud-native-ref", "# docs(agents): runbook 11\n\nthe body"
	if f := factsOf(task); f.Issue.Title != "docs(agents): runbook 11" {
		t.Fatalf("title %q", f.Issue.Title)
	}
	task.Spec.Text = "# " + strings.Repeat("é", 500) + "\n\nbody"
	if f := factsOf(task); len([]rune(f.Issue.Title)) > 121 {
		t.Fatalf("title of %d runes is unbounded", len([]rune(f.Issue.Title)))
	}
	task.Spec.Text = "no heading here"
	if f := factsOf(task); f.Issue.Title != "" {
		t.Fatalf("title %q", f.Issue.Title)
	}
}

// The facts name who merged as GitHub does; a login the envelope would refuse is left out, so the
// room keeps the rest of its facts.
func TestFactsCarryWhoMerged(t *testing.T) {
	for login, want := range map[string]string{"": "", "lea": "lea", "maku-merger[bot]": "maku-merger[bot]", "name_shortcode": ""} {
		tk := &v1alpha1.Task{}
		tk.Status.Phase = v1alpha1.PhaseDone
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 7, URL: "https://github.com/o/r/pull/7", MergedBy: login}
		f := factsOf(tk)
		if f.PR == nil || f.PR.MergedBy != want {
			t.Fatalf("merged by %q: facts %+v, want %q", login, f.PR, want)
		}
		if err := f.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// A task with no run, no cap, no issue and no PR has a phase alone; a RunLore task was labelled by
// nobody.
func TestFactsOfABareTask(t *testing.T) {
	task := issueTask("3buqdlot", 0, "x")
	task.Spec.Source.RequestedBy = "system:runlore"
	task.Status.Phase = v1alpha1.PhaseQueued
	if f := factsOf(task); f.Phase != "Queued" || f.Run != nil || f.Budget != nil || f.Issue != nil || f.PR != nil {
		t.Fatalf("facts %+v", f)
	}
	task.Spec.Issue = 7
	if f := factsOf(task); f.Issue == nil || f.Issue.LabelledBy != "" || f.Validate() != nil {
		t.Fatalf("facts %+v", f.Issue)
	}
}

func TestFactsOfProfile(t *testing.T) {
	task := issueTask("3buqdlot", 7, "x")
	task.Status.Phase = v1alpha1.PhaseDone
	task.Status.Profile = &v1alpha1.ProfileStatus{Name: "review-frontier", Source: "scoper", Cohort: "treatment",
		Recommended: "review-frontier", Reason: "observe", Why: "The change spans several files.",
		Requested: "review-pair", Refused: "profile_not_allowed"}
	f := factsOf(task)
	want := &envelope.ProfileFact{Name: "review-frontier", Source: "scoper", Cohort: "treatment",
		Recommended: "review-frontier", Reason: "observe", Why: "The change spans several files.",
		Requested: "review-pair", Refused: "profile_not_allowed"}
	if !reflect.DeepEqual(f.Profile, want) {
		t.Fatalf("profile = %+v, want %+v", f.Profile, want)
	}
	key := factsKey(f)
	f.Profile.Name = "review-floor"
	if factsKey(f) == key {
		t.Fatal("the terminal facts key drops the profile")
	}
	task.Status.Profile = nil
	if f := factsOf(task); f.Profile != nil {
		t.Fatalf("profile without a ProfileStatus = %+v", f.Profile)
	}
}

func TestFactsArePostedOncePerChange(t *testing.T) {
	g := newRig(t, awaiting())
	tk := stored(t, g.c)
	ctx := t.Context()
	if err := g.r.postFacts(ctx, g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if g.r.factsDue(g.r.Cfg.Current(), tk) {
		t.Fatal("the same facts are due again")
	}
	tk.Status.Phase = v1alpha1.PhaseReviewing
	if !g.r.factsDue(g.r.Cfg.Current(), tk) {
		t.Fatal("a phase change is not due")
	}
	if err := g.r.postFacts(ctx, g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if got := g.log.factsSeqs; !slices.Equal(got, []int64{1, 2}) || g.log.facts[2].Phase != "Reviewing" {
		t.Fatalf("seqs %v, want [1 2]", got)
	}
	// Ruling SK: each seq is the task's before it is posted.
	if s := stored(t, g.c).Status; s.RoomSeq != 2 || s.Facts == nil || s.Facts.Seq != 2 {
		t.Fatalf("persisted %d %+v", s.RoomSeq, s.Facts)
	}
}

// R12: a meter tick alone never posts. Usage counts in 10% steps of the cap, an overrun is one
// step, and the facts posted still carry the exact count.
func TestTokenUsageIsPostedInTenPercentSteps(t *testing.T) {
	capped := awaiting()
	capped.Spec.Budget.TaskTokens = 1_000_000 // in the stored spec: a status write reads the spec back
	g := newRig(t, capped)
	tk := stored(t, g.c)
	tk.Status.Usage.Tokens = 100_000
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		tokens int64
		phase  string
		due    bool
	}{
		{"a tick inside the step", 199_999, v1alpha1.PhaseAwaitingHuman, false},
		{"a phase change inside the step", 150_000, v1alpha1.PhaseReviewing, true},
		{"crossing a step", 200_000, v1alpha1.PhaseAwaitingHuman, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tk.Status.Usage.Tokens, tk.Status.Phase = c.tokens, c.phase
			if g.r.factsDue(g.r.Cfg.Current(), tk) != c.due {
				t.Fatalf("due %v, want %v", !c.due, c.due)
			}
		})
	}
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if b := g.log.facts[tk.Status.Facts.Seq].Budget; b == nil || b.UsedTokens != 200_000 {
		t.Fatalf("posted %+v, want the exact 200000", b)
	}
	tk.Status.Usage.Tokens = 1_000_000
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if tk.Status.Usage.Tokens = 1_400_000; g.r.factsDue(g.r.Cfg.Current(), tk) {
		t.Fatal("an overrun is one step")
	}
}

// Without a cap, usage counts in steps of 100 k tokens.
func TestUncappedUsageStepsAre100k(t *testing.T) {
	f := factsOf(awaiting())
	f.Budget = &envelope.BudgetFact{UsedTokens: 100_000}
	k := factsKey(f)
	if f.Budget.UsedTokens = 199_999; factsKey(f) != k {
		t.Fatal("a tick inside the step changed the key")
	}
	if f.Budget.UsedTokens = 200_000; factsKey(f) == k {
		t.Fatal("crossing a step kept the key")
	}
}

func TestAFailedFactsPostReusesItsSeq(t *testing.T) {
	g := newRig(t, awaiting())
	tk := stored(t, g.c)
	g.log.failFacts = errors.New("broker down")
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err == nil {
		t.Fatal("the failure is swallowed")
	}
	g.log.failFacts = nil
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if got := g.log.factsSeqs; !slices.Equal(got, []int64{1, 1}) || tk.Status.RoomSeq != 1 {
		t.Fatalf("seqs %v roomSeq %d: a retry must resend seq 1", got, tk.Status.RoomSeq)
	}
}

// No log for the room yet, or no permission for the factory yet (FR-1), is a wait as it is for the
// snapshot: no error, and the facts stay due under the seq they took.
func TestARefusedFactsPostWaits(t *testing.T) {
	for name, refuse := range map[string]func(*fakeLog){
		"no room log":   func(l *fakeLog) { l.noRoom = true },
		"not permitted": func(l *fakeLog) { l.noPermit = true },
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, awaiting())
			tk := stored(t, g.c)
			refuse(g.log)
			if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
				t.Fatal(err)
			}
			if !g.r.factsDue(g.r.Cfg.Current(), tk) || tk.Status.Facts.Seq != 1 || stored(t, g.c).Status.RoomSeq != 1 {
				t.Fatalf("due %v, ledger %+v", g.r.factsDue(g.r.Cfg.Current(), tk), tk.Status.Facts)
			}
		})
	}
}

// A v0.7 broker serves no task route: a reasonless 404 or 405 is a wait, said once per process, never
// an error that holds every task in backoff (ruling R28).
func TestAnOlderBrokersMissingRouteWaitsAndSaysSoOnce(t *testing.T) {
	var logs bytes.Buffer
	g := newRig(t, awaiting())
	g.r.Log = slog.New(slog.NewTextHandler(&logs, nil))
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotFound} {
		tk := stored(t, g.c)
		g.log.failFacts = &rooms.APIError{Status: status}
		if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
			t.Fatalf("%d: %v", status, err)
		}
		if !g.r.factsDue(g.r.Cfg.Current(), tk) {
			t.Fatalf("%d: the facts are no longer due", status)
		}
	}
	if n := strings.Count(logs.String(), "msg="); n != 1 {
		t.Fatalf("%d log lines, want 1:\n%s", n, logs.String())
	}
}

// Every written phase reaches the room as facts, after the write; the snapshot stays the room's one
// task_state message.
func TestEveryPhaseReachesTheRoom(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	tk := g.reconcile(t, "3buqdlot", 3) // Received → Triaged → Queued → Implementing
	var phases []string
	for _, s := range g.log.factsSeqs {
		phases = append(phases, g.log.facts[s].Phase)
	}
	last := g.log.facts[tk.Status.Facts.Seq]
	if !slices.Equal(phases, []string{"Queued", "Implementing"}) || !tk.Status.Facts.Posted || tk.Status.Facts.Seq != tk.Status.RoomSeq ||
		last.Run == nil || last.Run.ID != rid(0) || last.Issue.Number != 7 || last.Issue.LabelledBy != "Smana" || len(g.log.states) != 1 {
		t.Fatalf("phases %v, ledger %+v, facts %+v, %d task_state", phases, tk.Status.Facts, last, len(g.log.states))
	}
	g.reconcile(t, "3buqdlot", 1)
	if len(g.log.factsSeqs) != 2 {
		t.Fatalf("unchanged facts were posted again: %v", g.log.factsSeqs)
	}
}

// An ended task keeps reconciling until the room has its last facts. A failed post never holds the
// end: it is returned, and retried under the same seq.
func TestAnEndedTaskWritesItsLastFacts(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	tk := g.reconcile(t, "3buqdlot", 2) // Queued
	tk.Annotations = map[string]string{v1alpha1.AnnotationStop: "true"}
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	g.log.failFacts = errors.New("broker down")
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil {
		t.Fatal("the failed post is not returned")
	}
	if s := stored(t, g.c).Status; s.Phase != v1alpha1.PhaseStopped || s.Facts.Posted || s.Facts.Seq != 2 {
		t.Fatalf("%s %+v", s.Phase, s.Facts)
	}
	g.log.failFacts = nil
	g.reconcile(t, "3buqdlot", 2)
	if got := g.log.factsSeqs; !slices.Equal(got, []int64{1, 2, 2}) || g.log.facts[2].Phase != "Stopped" {
		t.Fatalf("seqs %v, last %+v", got, g.log.facts[2])
	}
}

func TestOutcomeOf(t *testing.T) {
	fin := metav1.NewTime(now)
	tests := []struct {
		name string
		r    v1alpha1.RunRecord
		want string
	}{
		{"succeeded", v1alpha1.RunRecord{Finished: &fin, Phase: "Succeeded"}, envelope.OutcomeSucceeded},
		{"failed", v1alpha1.RunRecord{Finished: &fin, Phase: "Failed"}, envelope.OutcomeFailed},
		{"budget", v1alpha1.RunRecord{Finished: &fin, Phase: "BudgetExhausted"}, envelope.OutcomeBudgetExhausted},
		{"revoked", v1alpha1.RunRecord{Finished: &fin, Phase: "Revoked"}, envelope.OutcomeRevoked},
		{"Disrupted", v1alpha1.RunRecord{Finished: &fin, Phase: "Failed", Reason: "Disrupted"}, envelope.OutcomeLost},
		{"PodLost", v1alpha1.RunRecord{Finished: &fin, Phase: "Failed", Reason: "PodLost"}, envelope.OutcomeLost},
		{"pod_lost", v1alpha1.RunRecord{Finished: &fin, Phase: "Failed", Reason: "pod_lost"}, envelope.OutcomeLost},
		{"run_lost", v1alpha1.RunRecord{Finished: &fin, Phase: "Revoked", Reason: "run_lost"}, envelope.OutcomeLost},
		{"PodFailed is failed", v1alpha1.RunRecord{Finished: &fin, Phase: "Failed", Reason: "PodFailed"}, envelope.OutcomeFailed},
		{"no phase", v1alpha1.RunRecord{Finished: &fin}, envelope.OutcomeEnded},
		{"unfinished", v1alpha1.RunRecord{Phase: "Succeeded", Reason: "PodLost"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := outcomeOf(tc.r); got != tc.want {
				t.Fatalf("outcome %q, want %q", got, tc.want)
			}
		})
	}
}

func runsOf(n int) []v1alpha1.RunRecord {
	var out []v1alpha1.RunRecord
	for i := range n {
		started := metav1.NewTime(now.Add(time.Duration(i) * time.Hour).Add(123 * time.Millisecond))
		out = append(out, v1alpha1.RunRecord{ID: rid(i), Role: "implementer", Trigger: "initial", Started: &started})
	}
	return out
}

func finish(r *v1alpha1.RunRecord, phase string, usd int64, verdict string) {
	end := metav1.NewTime(r.Started.Add(20*time.Minute + 456*time.Millisecond))
	r.Finished, r.Phase, r.CostMicroUSD, r.Verdict = &end, phase, usd, verdict
}

func TestFactsOfCarriesRuns(t *testing.T) {
	task := awaiting()
	task.Status.Runs = runsOf(3)
	finish(&task.Status.Runs[0], "Succeeded", 120_000, "approve")
	finish(&task.Status.Runs[1], "Failed", 80_000, "")
	task.Status.Runs[2].CostMicroUSD = 5_000
	f := factsOf(task)
	if len(f.Runs) != 3 || f.Runs[0].ID != rid(0) || f.Runs[2].ID != rid(2) {
		t.Fatalf("runs %+v", f.Runs)
	}
	r0 := f.Runs[0]
	if r0.MicroUSD != 120_000 || r0.Verdict != "approve" || r0.Outcome != envelope.OutcomeSucceeded ||
		!r0.EndedAt.Equal(task.Status.Runs[0].Finished.UTC().Truncate(time.Second)) || r0.EndedAt.Nanosecond() != 0 {
		t.Fatalf("run 0 %+v", r0)
	}
	if f.Runs[1].Outcome != envelope.OutcomeFailed || f.Runs[2].Outcome != "" || !f.Runs[2].EndedAt.IsZero() || f.Runs[2].MicroUSD != 5_000 {
		t.Fatalf("runs %+v", f.Runs[1:])
	}
	for i, r := range f.Runs {
		if r.Provenance != nil {
			t.Fatalf("run %d carries provenance", i)
		}
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

// M4: a task that ended without finished() leaves its last run unfinished; its facts say it ended, as
// the task did, rather than that it runs on.
func TestFactsOfEndedTaskEndsItsUnfinishedRun(t *testing.T) {
	for _, phase := range []string{v1alpha1.PhaseStopped, v1alpha1.PhaseEscalated, v1alpha1.PhaseClosed} {
		t.Run(phase, func(t *testing.T) {
			task := awaiting()
			task.Status.Runs = runsOf(2)
			finish(&task.Status.Runs[0], "Succeeded", 1, "")
			task.Status.Phase = phase
			since := metav1.NewTime(task.Status.Runs[1].Started.Add(10 * time.Minute))
			task.Status.PhaseSince = &since
			f := factsOf(task)
			if r := f.Runs[1]; r.Outcome != envelope.OutcomeEnded || !r.EndedAt.Equal(since.UTC().Truncate(time.Second)) {
				t.Fatalf("unfinished run %+v", r)
			}
			if f.Run.Outcome != envelope.OutcomeEnded {
				t.Fatalf("current run %+v", f.Run)
			}
			if f.Runs[0].Outcome != envelope.OutcomeSucceeded {
				t.Fatalf("finished run changed: %+v", f.Runs[0])
			}
			if err := f.Validate(); err != nil {
				t.Fatal(err)
			}
			task.Status.Phase = v1alpha1.PhaseReviewing
			if f := factsOf(task); f.Runs[1].Outcome != "" {
				t.Fatalf("a live task's run ended: %+v", f.Runs[1])
			}
		})
	}
}

func TestFactsOfKeepsTheLast20Runs(t *testing.T) {
	task := awaiting()
	task.Status.Runs = runsOf(25)
	f := factsOf(task)
	if len(f.Runs) != envelope.MaxRuns || f.Runs[0].ID != rid(5) || f.Runs[19].ID != rid(24) {
		t.Fatalf("%d runs, first %s last %s", len(f.Runs), f.Runs[0].ID, f.Runs[19].ID)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestFactsOfSpend(t *testing.T) {
	task := awaiting()
	if f := factsOf(task); f.Spend != nil {
		t.Fatalf("spend %+v with neither cap nor usage", f.Spend)
	}
	task.Spec.Budget.TaskMicroUSD, task.Status.Usage.CostMicroUSD = 1_500_000, 310_000
	if f := factsOf(task); f.Spend == nil || *f.Spend != (envelope.SpendFact{UsedMicroUSD: 310_000, LimitMicroUSD: 1_500_000}) {
		t.Fatalf("spend %+v", f.Spend)
	}
	task.Spec.Budget.TaskMicroUSD = 0
	if f := factsOf(task); f.Spend == nil || *f.Spend != (envelope.SpendFact{UsedMicroUSD: 310_000}) {
		t.Fatalf("uncapped spend %+v", f.Spend)
	}
	task.Spec.Budget.TaskMicroUSD, task.Status.Usage.CostMicroUSD = 1_500_000, 0
	if f := factsOf(task); f.Spend == nil || f.Spend.UsedMicroUSD != 0 || f.Spend.LimitMicroUSD != 1_500_000 {
		t.Fatalf("a cap alone: %+v", f.Spend)
	}
	task.Spec.Budget.TaskTokens = 0
	if f := factsOf(task); f.Budget != nil {
		t.Fatalf("budget %+v without a token cap", f.Budget)
	}
}

func TestFactsKeyStepsDollars(t *testing.T) {
	key := func(used, limit int64) string {
		f := factsOf(awaiting())
		f.Spend = &envelope.SpendFact{UsedMicroUSD: used, LimitMicroUSD: limit}
		return factsKey(f)
	}
	if key(310_000, 1_500_000) != key(340_000, 1_500_000) {
		t.Fatal("a tick inside a 10% step changed the key")
	}
	if key(310_000, 1_500_000) == key(460_000, 1_500_000) {
		t.Fatal("crossing a step kept the key")
	}
	if key(10_000, 0) != key(90_000, 0) {
		t.Fatal("an uncapped tick inside $0.10 changed the key")
	}
	if key(10_000, 0) == key(110_000, 0) {
		t.Fatal("crossing $0.10 kept the key")
	}
	runKey := func(usd int64, ended bool) string {
		f := factsOf(awaiting())
		f.Runs = []envelope.RunFact{{ID: rid(0), Role: "implementer", MicroUSD: usd}}
		if ended {
			f.Runs[0].EndedAt = now
		}
		return factsKey(f)
	}
	if runKey(10_000, false) != runKey(80_000, false) {
		t.Fatal("a running run's dollars moved the key")
	}
	if runKey(10_000, true) == runKey(80_000, true) {
		t.Fatal("an ended run's dollars are not in the key")
	}
}

// A broker older than the factory refuses the new fields with a 400 (its decoder is strict): the
// facts stay due under their seq, and go through once the broker is rolled.
func TestFactsRefusedByAnOlderBrokerStayDue(t *testing.T) {
	g := newRig(t, awaiting())
	tk := stored(t, g.c)
	g.log.failFacts = &rooms.APIError{Status: 400, Reason: wire.ReasonBadMessage}
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err == nil {
		t.Fatal("the refusal is swallowed")
	}
	if !g.r.factsDue(g.r.Cfg.Current(), tk) {
		t.Fatal("refused facts are no longer due")
	}
	g.log.failFacts = nil
	if err := g.r.postFacts(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if got := g.log.factsSeqs; !slices.Equal(got, []int64{1, 1}) {
		t.Fatalf("seqs %v, want [1 1]", got)
	}
}

// An adopted Task has no room: no facts are ever due.
func TestAnAdoptedTaskHasNoFactsDue(t *testing.T) {
	task := awaiting()
	task.Spec.Source.Kind, task.Status.RoomRef = "adopt", ""
	g := newRig(t, task)
	if g.r.factsDue(g.r.Cfg.Current(), stored(t, g.c)) {
		t.Fatal("an adopted task has facts due")
	}
}

// A run superseded by a later one is over, whatever the task's phase (a retry from Escalated leaves
// the stuck run's record unfinished): it ended when the next began. The last run is live.
func TestFactsOfEndsASupersededUnfinishedRun(t *testing.T) {
	task := awaiting()
	task.Status.Runs = runsOf(3)
	task.Status.Phase = v1alpha1.PhaseImplementing
	f := factsOf(task)
	for i := range 2 {
		next := task.Status.Runs[i+1].Started.UTC().Truncate(time.Second)
		if r := f.Runs[i]; r.Outcome != envelope.OutcomeEnded || !r.EndedAt.Equal(next) {
			t.Fatalf("run %d %+v, want ended at %v", i, r, next)
		}
	}
	if r := f.Runs[2]; r.Outcome != "" || !r.EndedAt.IsZero() {
		t.Fatalf("the last run is not live: %+v", r)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Dollars past envelope.MaxMicroUSD are clamped, so the facts still validate and the room keeps its
// card; a refused post would leave it with none.
func TestFactsClampDollarsToTheCap(t *testing.T) {
	task := issueTask("3buqdlot", 0, "x")
	task.Status.Phase = v1alpha1.PhaseImplementing
	task.Spec.Budget.TaskMicroUSD = envelope.MaxMicroUSD + 5
	task.Status.Usage.CostMicroUSD = envelope.MaxMicroUSD + 7
	task.Status.Runs = []v1alpha1.RunRecord{{ID: "r1", Role: "implementer", CostMicroUSD: envelope.MaxMicroUSD + 9}}
	f := factsOf(task)
	if err := f.Validate(); err != nil {
		t.Fatalf("facts refused: %v", err)
	}
	if f.Spend == nil || f.Spend.UsedMicroUSD != envelope.MaxMicroUSD || f.Spend.LimitMicroUSD != envelope.MaxMicroUSD {
		t.Errorf("spend %+v, want both clamped", f.Spend)
	}
	if len(f.Runs) == 0 || f.Runs[len(f.Runs)-1].MicroUSD != envelope.MaxMicroUSD {
		t.Errorf("runs %+v, want the run's dollars clamped", f.Runs)
	}
}

// RA10: a fix task's facts carry its spec.origin; any other task's carry none.
func TestFactsCarryTheOrigin(t *testing.T) {
	task := issueTask("3buqdlot", 7, "x")
	task.Status.Phase = v1alpha1.PhaseQueued
	if f := factsOf(task); f.Origin != "" {
		t.Fatalf("%+v", f)
	}
	task.Spec.Origin = "abcdefgh"
	if f := factsOf(task); f.Origin != "abcdefgh" || f.Validate() != nil {
		t.Fatalf("%+v", f)
	}
}

// The room's merge need follows the gate's own hand-off (AM3): with approveToMerge, an agent pull
// request an approval returns says "approve", as the issue comment does; a by-hand reason, the
// switch off, or no wait for a merge says nothing, and the room keeps the bypass text.
func TestFactsSayWhetherAnApprovalReturnsTheHandOff(t *testing.T) {
	for _, c := range []struct {
		name   string
		on     bool
		phase  string
		reason string
		want   bool
	}{
		{"an agent PR an approval returns", true, v1alpha1.PhaseAwaitingHuman, "no_policy_matched", true},
		{"the switch off", false, v1alpha1.PhaseAwaitingHuman, "no_policy_matched", false},
		{"a by-hand reason", true, v1alpha1.PhaseAwaitingHuman, "human_commit_in_pr", false},
		{"not waiting for a merge", true, v1alpha1.PhaseAwaitingCI, "no_policy_matched", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := mergeRig(t, c.phase)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = c.on
			task := awaiting()
			task.Status.Phase, task.Status.Reason = c.phase, c.reason
			if got := g.r.factsFor(g.r.Cfg.Current(), task).MergeByApproval; got != c.want {
				t.Fatalf("mergeByApproval %t, want %t", got, c.want)
			}
			// The issue comment says the same: approve exactly when the facts do.
			if c.phase == v1alpha1.PhaseAwaitingHuman {
				approve := strings.Contains(g.r.handOff(g.r.Cfg.Current(), task, c.reason, false).Body, "approve this pull request")
				if approve != c.want {
					t.Fatalf("the hand-off comment says approve=%t, the facts %t", approve, c.want)
				}
			}
		})
	}
}

func TestPersonaOf(t *testing.T) {
	for _, tc := range []struct{ template, role, want string }{
		{"pair", "triager", "scoper"},
		{"investigate", "triager", "triager"},
		{"pair", "implementer", "implementer"},
		{"pair", "reviewer", "reviewer"},
		{"pair", "tester", "tester"},
	} {
		t.Run(tc.template+"/"+tc.role, func(t *testing.T) {
			task := issueTask("3buqdlot", 7, "x")
			task.Spec.Template = tc.template
			if got := personaOf(task, v1alpha1.RunRecord{Role: tc.role}); got != tc.want {
				t.Fatalf("persona %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFactsOfCarriesPersonas(t *testing.T) {
	task := awaiting()
	task.Spec.Template = "pair"
	task.Status.Runs = runsOf(3)
	for i, role := range []string{"triager", "implementer", "reviewer"} {
		task.Status.Runs[i].Role = role
	}
	f := factsOf(task)
	var got []string
	for _, r := range f.Runs {
		got = append(got, r.Persona)
	}
	if want := []string{"scoper", "implementer", "reviewer"}; !slices.Equal(got, want) {
		t.Fatalf("personas %v, want %v", got, want)
	}
	if f.Run.Persona != "reviewer" {
		t.Fatalf("run persona %q, want reviewer", f.Run.Persona)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPlanOf(t *testing.T) {
	for _, tc := range []struct {
		name, template string
		scope, testRst bool
		task           func(*v1alpha1.Task)
		want           []string
	}{
		{"investigate", "investigate", false, false, nil, []string{"triager"}},
		{"pair", "pair", false, false, nil, []string{"implementer", "reviewer"}},
		{"pair with scope", "pair", true, false, nil, []string{"scoper", "implementer", "reviewer"}},
		{"pair with scope and test-first", "pair", true, true, nil, []string{"scoper", "tester", "implementer", "reviewer"}},
		{"solo", "solo", false, false, nil, []string{"implementer"}},
		{"a split part carries its scope in its spec: no scoper", "pair", true, false,
			func(t *v1alpha1.Task) { t.Spec.Scope = &v1alpha1.TaskScope{} }, []string{"implementer", "reviewer"}},
		{"a scoper that ran stays in the plan", "pair", true, false, func(t *v1alpha1.Task) {
			t.Status.Scope = &v1alpha1.ScopeStatus{State: "ready", Seq: 1}
			t.Status.Runs = []v1alpha1.RunRecord{{ID: "a", Role: "triager"}}
		}, []string{"scoper", "implementer", "reviewer"}},
		{"a non-public task runs no tester", "pair", false, true,
			func(t *v1alpha1.Task) { t.Spec.DataClass = "internal" }, []string{"implementer", "reviewer"}},
		{"a task holding a contract runs no tester", "pair", false, true,
			func(t *v1alpha1.Task) { t.Status.Contract = &v1alpha1.ContractStatus{} }, []string{"implementer", "reviewer"}},
		{"a tester that wrote the contract stays in the plan", "pair", false, true, func(t *v1alpha1.Task) {
			t.Status.Contract = &v1alpha1.ContractStatus{}
			t.Status.Runs = []v1alpha1.RunRecord{{ID: "a", Role: "tester"}}
		}, []string{"tester", "implementer", "reviewer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := issueTask("3buqdlot", 7, "x")
			task.Status.Phase = v1alpha1.PhaseImplementing
			g := newRig(t, task)
			g.r.Cfg.Current().Templates["investigate"] = config.Template{Roles: []string{"triager"}}
			task.Spec.Template, task.Spec.PredictedClass = tc.template, "scripts"
			if tc.scope {
				task.Spec.ScopeMode = string(config.ScopeScoper)
			}
			if tc.testRst { // the repository's tester runs in its careful default (WF7)
				testFirstCareful(g.r.Cfg.Current())
			}
			if tc.task != nil {
				tc.task(task)
			}
			got := g.r.planOf(g.r.Cfg.Current(), task)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("plan %v, want %v", got, tc.want)
			}
			f := g.r.factsFor(g.r.Cfg.Current(), task)
			if err := f.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFactsOfCarriesTheSplit(t *testing.T) {
	task := awaiting()
	task.Status.Split = &v1alpha1.SplitStatus{State: SplitApproved, Of: 3, Children: []v1alpha1.SplitChild{
		{Index: 1, Issue: 52, Task: "k2mqx7ba", Outcome: "landed"}, {Index: 2, Issue: 53, Task: "p4zt6wce"}}}
	f := factsOf(task)
	want := &envelope.SplitFact{Of: 3, Parts: []envelope.PartFact{{Index: 1, Issue: 52, Room: "k2mqx7ba", Outcome: "landed"},
		{Index: 2, Issue: 53, Room: "p4zt6wce"}}}
	if !reflect.DeepEqual(f.Split, want) {
		t.Fatalf("split %+v, want %+v", f.Split, want)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{SplitProposed, SplitDeclined, "ignored"} {
		task.Status.Split.State = state
		if factsOf(task).Split != nil {
			t.Fatalf("a %s split is in the facts", state)
		}
	}
}

func TestFactsOfCarriesTheParent(t *testing.T) {
	task := awaiting()
	task.Spec.Parent = &v1alpha1.Parent{Task: "m3pq6xzb", Issue: 50, Index: 2, Of: 3}
	f := factsOf(task)
	want := &envelope.ParentFact{Room: "m3pq6xzb", Issue: 50, Index: 2, Of: 3}
	if !reflect.DeepEqual(f.Parent, want) {
		t.Fatalf("parent %+v, want %+v", f.Parent, want)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Every run of the history carries what it ran on, not only the current one: the flow's nodes name
// each run's models.
func TestFactsOfCarriesEachRunsServedModels(t *testing.T) {
	task := awaiting()
	task.Status.Runs = runsOf(3)
	finish(&task.Status.Runs[0], "Succeeded", 1, "")
	finish(&task.Status.Runs[1], "Succeeded", 1, "")
	task.Status.Runs[0].Provenance.ServedModels = []string{"glm-5.3"}
	task.Status.Runs[1].Provenance.ServedModels = []string{"kimi-k3", "qwen-4"}
	f := factsOf(task)
	if p := f.Runs[0].Provenance; p == nil || !slices.Equal(p.ServedModels, []string{"glm-5.3"}) {
		t.Fatalf("run 0: %+v", f.Runs[0].Provenance)
	}
	if p := f.Runs[1].Provenance; p == nil || !slices.Equal(p.ServedModels, []string{"kimi-k3", "qwen-4"}) {
		t.Fatalf("run 1: %+v", f.Runs[1].Provenance)
	}
	if f.Runs[2].Provenance != nil || f.Run.Provenance != nil {
		t.Fatalf("a run without provenance has none: %+v %+v", f.Runs[2], f.Run)
	}
	task.Status.Runs[2].Provenance.ServedModels = []string{"glm-5.3"}
	if f = factsOf(task); f.Run.Provenance == nil || !slices.Equal(f.Run.Provenance.ServedModels, f.Runs[2].Provenance.ServedModels) {
		t.Fatalf("the current run is the last of the history: %+v", f)
	}
}

// The facts of a task at its realistic worst fit the broker's body bound for task facts: past it the
// broker refuses with a 400 for good and the task's room never takes its last facts. The bound is
// bridgeapi's maxMessageBytes, 2 * envelope.MaxHumanMessage, repeated here (it is unexported).
func TestFactsAtTheirWorstFitTheBrokerBody(t *testing.T) {
	task := awaiting()
	task.Spec.Issue, task.Spec.Repository = 1_000_000, strings.Repeat("o", 39)+"/"+strings.Repeat("r", 100)
	task.Spec.Text = "# " + strings.Repeat("t", 400)
	task.Spec.IssueAuthor = strings.Repeat("a", 39)
	task.Spec.Source.RequestedBy = "github:" + strings.Repeat("l", 39)
	task.Spec.Parent = &v1alpha1.Parent{Task: "p4zt6wce", Issue: 1_000_000, Index: 5, Of: 5}
	task.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 1_000_000, URL: "https://github.com/o/r/pull/1000000",
		Author: strings.Repeat("a", 39), Reviewers: slices.Repeat([]string{strings.Repeat("v", 39)}, 8)}
	task.Status.Reason = strings.Repeat("r", 64)
	task.Status.Runs = runsOf(envelope.MaxRuns)
	var models []string
	for i := range 8 {
		models = append(models, fmt.Sprintf("%02d%s", i, strings.Repeat("m", 62)))
	}
	for i := range task.Status.Runs {
		r := &task.Status.Runs[i]
		r.Trigger, r.Role = "resume", "implementer"
		finish(r, "BudgetExhausted", envelope.MaxMicroUSD, strings.Repeat("v", envelope.MaxVerdict))
		r.Provenance = v1alpha1.RunProvenance{FactoryVersion: strings.Repeat("v", 64),
			CompositionRevision: strings.Repeat("c", 253), HarnessImage: strings.Repeat("h", 320), ServedModels: models}
	}
	f := factsOf(task)
	f.Plan = slices.Repeat([]string{strings.Repeat("p", 32)}, envelope.MaxPlan)
	f.Split = &envelope.SplitFact{Of: 5}
	for i := range 5 {
		f.Split.Parts = append(f.Split.Parts, envelope.PartFact{Index: i + 1, Issue: 1_000_000, Room: "k2mqx7ba", Outcome: "landed"})
	}
	if f.Run == nil || f.Run.Provenance == nil || len(f.Run.Provenance.HarnessImage) != 320 || len(f.Runs[0].Provenance.HarnessImage) != 0 {
		t.Fatalf("the current run keeps its full provenance, the history only its models: %+v", f)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	// What the factory client posts: {"clientSeq", "facts"}, the facts as the state payload's fields.
	body, err := json.Marshal(struct {
		ClientSeq int64              `json:"clientSeq"`
		Facts     envelope.TaskFacts `json:"facts"`
	}{1 << 40, f})
	if err != nil {
		t.Fatal(err)
	}
	const limit, margin = 2 * envelope.MaxHumanMessage, 4 << 10
	t.Logf("body %d of %d bytes", len(body), limit)
	if len(body) > limit-margin {
		t.Fatalf("body %d bytes leaves under %d of the broker's %d", len(body), margin, limit)
	}
}

// The monitor's verdict rides the facts of an origin task only.
func TestFactsCarryAnOriginTasksVerdict(t *testing.T) {
	task := issueTask("3buqdlot", 7, "x")
	task.Status.Phase = v1alpha1.PhaseDone
	task.Status.Monitor = &v1alpha1.MonitorStatus{Verdict: "healthy"}
	if f := factsOf(task); f.Monitor != "" {
		t.Fatalf("no origin: %+v", f)
	}
	task.Spec.Origin = "abcdefgh"
	if f := factsOf(task); f.Monitor != "healthy" || f.Validate() != nil {
		t.Fatalf("origin: %+v", f)
	}
	task.Status.Monitor.Verdict = ""
	if f := factsOf(task); f.Monitor != "" {
		t.Fatalf("empty verdict: %+v", f)
	}
}

func TestFactsForParentProjectsSplitPartDetails(t *testing.T) {
	parent := issueTask("3buqdlot", 7, "# Parent")
	parent.Status.Phase = v1alpha1.PhaseSplit
	parent.Status.Split = &v1alpha1.SplitStatus{
		State: SplitApproved,
		Of:    3,
		Children: []v1alpha1.SplitChild{
			{Index: 1, Issue: 11, Task: "k2mqx7ba", Outcome: ChildLanded},
			{Index: 2, Issue: 12, Task: "p4zt6wce"},
			{Index: 3, Issue: 13, Task: "m3pq6xzb"},
		},
	}
	started := metav1.NewTime(now)
	ended := metav1.NewTime(now.Add(5 * time.Minute))
	child1 := issueTask("k2mqx7ba", 11, "# Part 1")
	child1.Labels = map[string]string{v1alpha1.LabelParent: "3buqdlot"}
	child1.Spec.Template = "pair"
	child1.Spec.Parent = &v1alpha1.Parent{Task: "3buqdlot", Issue: 7, Index: 1, Of: 3}
	child1.Status.Phase = v1alpha1.PhaseDone
	child1.Status.Usage.CostMicroUSD = 420_000
	child1.Status.Runs = []v1alpha1.RunRecord{
		{ID: "r1", Role: "implementer", Trigger: "initial", Phase: "Succeeded", Started: &started, Finished: &ended, CostMicroUSD: 300_000},
		{ID: "r2", Role: "reviewer", Trigger: "review", Phase: "Succeeded", Verdict: "approve", Started: &started, Finished: &ended, CostMicroUSD: 120_000},
	}
	child2 := issueTask("p4zt6wce", 12, "# Part 2")
	child2.Labels = map[string]string{v1alpha1.LabelParent: "3buqdlot"}
	child2.Spec.Template = "pair"
	child2.Spec.Parent = &v1alpha1.Parent{Task: "3buqdlot", Issue: 7, Index: 2, Of: 3}
	child2.Status.Phase = v1alpha1.PhaseImplementing
	child2.Status.Usage.CostMicroUSD = 180_000
	child2.Status.Runs = []v1alpha1.RunRecord{
		{ID: "r3", Role: "implementer", Trigger: "initial", Started: &started, CostMicroUSD: 180_000},
	}
	child3 := issueTask("m3pq6xzb", 13, "# Part 3")
	child3.Labels = map[string]string{v1alpha1.LabelParent: "3buqdlot"}
	child3.Spec.Template = "pair"
	child3.Spec.Parent = &v1alpha1.Parent{Task: "3buqdlot", Issue: 7, Index: 3, Of: 3}
	child3.Spec.DependsOn = []int32{12}
	child3.Status.Phase = v1alpha1.PhaseTriaged
	child3.Status.Reason = ReasonWaitingDependency

	g := newRig(t, parent, child1, child2, child3)
	f := g.r.factsForCtx(t.Context(), g.r.Cfg.Current(), parent)
	if err := f.Validate(); err != nil {
		t.Fatalf("facts invalid: %v", err)
	}
	if f.Split == nil || len(f.Split.Parts) != 3 {
		t.Fatalf("split = %+v", f.Split)
	}
	p1, p2, p3 := f.Split.Parts[0], f.Split.Parts[1], f.Split.Parts[2]
	if p1.State != "merged" || p1.Phase != v1alpha1.PhaseDone || p1.CostMicroUSD != 420_000 ||
		p1.Strip != "implementer ✓ · reviewer ✓" || len(p1.Runs) != 2 || p1.Runs[1].Verdict != "approve" {
		t.Fatalf("part 1 = %+v", p1)
	}
	if p2.State != "working" || p2.Phase != v1alpha1.PhaseImplementing || p2.CostMicroUSD != 180_000 ||
		p2.Strip != "implementer ● · reviewer ○" || len(p2.Runs) != 1 {
		t.Fatalf("part 2 = %+v", p2)
	}
	if p3.State != "waiting" || p3.Phase != v1alpha1.PhaseTriaged || !slices.Equal(p3.DependsOn, []int{12}) {
		t.Fatalf("part 3 = %+v", p3)
	}
	// A meter tick inside a $0.10 step on a running child does not move the parent's factsKey.
	beforeKey := factsKey(f)
	f.Split.Parts[1].CostMicroUSD = 190_000
	f.Split.Parts[1].Runs[0].MicroUSD = 190_000
	if factsKey(f) != beforeKey {
		t.Fatal("a sub-$0.10 cost tick on a running part moved the parent's factsKey")
	}
	f.Split.Parts[1].CostMicroUSD = 210_000
	if factsKey(f) == beforeKey {
		t.Fatal("crossing a $0.10 cost step did not move the parent's factsKey")
	}
}

// A confirmed cost reaches the room with the workflow's own ceiling, so the card can say which one
// caps the task (gcp-0, 2026-11-25).
func TestFactsCarryTheConfirmedCap(t *testing.T) {
	task := issueTask("3buqdlot", 7, "x")
	task.Status.Phase = v1alpha1.PhaseImplementing
	g := newRig(t, task)
	cfg := g.r.Cfg.Current()
	if cfg.HarnessProfiles == nil {
		cfg.HarnessProfiles = map[string]config.HarnessProfile{}
	}
	if cfg.Tiers == nil {
		cfg.Tiers = map[string]config.Tier{}
	}
	cfg.HarnessProfiles["careful"] = config.HarnessProfile{Budget: "frontier", Stages: []config.StageDef{{Role: "implementer"}, {Role: "reviewer"}}}
	cfg.Tiers["frontier"] = config.Tier{Model: "tier-frontier", TaskUSD: 13.60, RunUSD: 6.80}
	task.Spec.MaxMicroUSD, task.Spec.Budget.TaskMicroUSD = 5_100_000, 5_100_000
	task.Status.Profile = &v1alpha1.ProfileStatus{Name: "careful", Source: "label", Cohort: "labeled", Resolved: true}
	f := g.r.factsFor(cfg, task)
	if p := f.Profile; p == nil || p.CeilingMicroUSD != 5_100_000 || p.ConfirmedMicroUSD != 5_100_000 || p.WorkflowCeilingMicroUSD != 13_600_000 {
		t.Fatalf("profile facts %+v", f.Profile)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	// A workflow with a step-up names it beside its ceiling, so the card can say it is offered.
	cfg.HarnessProfiles["standard"] = config.HarnessProfile{Template: "pair", StepUp: "careful"}
	task.Status.Profile.Name, task.Status.Profile.Source = "standard", "repository"
	f = g.r.factsFor(cfg, task)
	if p := f.Profile; p == nil || p.StepUpTo != "careful" || p.StepUpCeilingMicroUSD <= 0 {
		t.Fatalf("step-up facts %+v", f.Profile)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
}

// The workflow's own ceiling on the card is what a task in it gets, as the Workflows page says: a light budget runs at
// the standard one, unless the repository caps its workflows.
func TestTheCardsCeilingIsWhatATaskGets(t *testing.T) {
	for name, tc := range map[string]struct {
		repository string // its workflow.budget
		want       int64
	}{
		"no cap":      {"", 5_100_000},
		"a light cap": {"light", 1_500_000},
	} {
		t.Run(name, func(t *testing.T) {
			task := issueTask("3buqdlot", 7, "x")
			task.Status.Phase = v1alpha1.PhaseImplementing
			task.Status.Profile = &v1alpha1.ProfileStatus{Name: "small", Source: "label", Cohort: "labeled", Resolved: true}
			task.Spec.MaxMicroUSD = 1_000_000
			g := newRig(t, task)
			cf := g.r.Cfg.Current()
			cf.HarnessProfiles = map[string]config.HarnessProfile{"small": {Budget: "light", Stages: []config.StageDef{{Role: "implementer"}}}}
			cf.Tiers["light"], cf.Tiers["standard"] = config.Tier{TaskUSD: 1.50}, config.Tier{TaskUSD: 5.10}
			cf.Repositories[0].Workflow.Budget = tc.repository
			if p := g.r.factsFor(cf, task).Profile; p == nil || p.WorkflowCeilingMicroUSD != tc.want {
				t.Fatalf("profile facts %+v, want a ceiling of %d", p, tc.want)
			}
		})
	}
}

func TestFactsCarrySourceAndRoutine(t *testing.T) {
	rt := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot", Namespace: "agent-system"},
		Spec: v1alpha1.TaskSpec{
			Repository: "Smana/cloud-native-ref",
			Source:     v1alpha1.Source{Kind: v1alpha1.SourceKindRoutine, Ref: "dead-code"},
			Routine:    &v1alpha1.TaskRoutine{Name: "dead-code"},
		},
		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing},
	}
	f := factsOf(rt)
	if f.Source != "routine" || f.Routine != "dead-code" {
		t.Fatalf("routine facts = %+v", f)
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("routine facts invalid: %v", err)
	}
	// Ended task keeps factsKey stable when Source/Routine are cleared in factsKey.
	ended := f
	ended.Phase = v1alpha1.PhaseDone
	bare := ended
	bare.Source, bare.Routine = "", ""
	if factsKey(ended) != factsKey(bare) {
		t.Fatal("ended task factsKey must strip source and routine")
	}
	// Issue task carries source: "issue" with empty routine.
	iss := issueTask("3buqdlot", 7, "x")
	iss.Status.Phase = v1alpha1.PhaseImplementing
	fi := factsOf(iss)
	if fi.Source != "issue" || fi.Routine != "" {
		t.Fatalf("issue facts = %+v", fi)
	}
	if err := fi.Validate(); err != nil {
		t.Fatalf("issue facts invalid: %v", err)
	}
}

func TestFactsPRHeadAndApprovable(t *testing.T) {
	const head = "3f9c1e2a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e"
	finished := metav1.NewTime(now.Add(-time.Minute))

	tk := awaiting()
	tk.Status.PullRequest.HeadSHA = head
	tk.Status.Runs[0].Finished = &finished
	f := factsOf(tk)
	if f.PR == nil || f.PR.Head != head || !f.PR.Approvable {
		t.Fatalf("AwaitingHuman with finished run: PR = %+v", f.PR)
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("valid facts refused: %v", err)
	}

	// Active run (no Finished) is not approvable.
	tk.Status.Runs[0].Finished = nil
	if f = factsOf(tk); f.PR.Approvable {
		t.Fatalf("active run must not be approvable: %+v", f.PR)
	}

	// Implementing phase is not approvable even if previous run finished.
	tk.Status.Runs[0].Finished = &finished
	tk.Status.Phase = v1alpha1.PhaseImplementing
	if f = factsOf(tk); f.PR.Approvable {
		t.Fatalf("Implementing must not be approvable: %+v", f.PR)
	}

	// AwaitingCI with finished run is approvable.
	tk.Status.Phase = v1alpha1.PhaseAwaitingCI
	if f = factsOf(tk); !f.PR.Approvable {
		t.Fatalf("AwaitingCI with finished run should be approvable: %+v", f.PR)
	}

	// Non-hex head is omitted and not approvable.
	tk.Status.PullRequest.HeadSHA = "not-hex!"
	if f = factsOf(tk); f.PR.Head != "" || f.PR.Approvable {
		t.Fatalf("invalid head must be omitted: %+v", f.PR)
	}
}
