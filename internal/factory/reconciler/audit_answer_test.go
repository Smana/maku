// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

const (
	agreed   = "agreed"
	wrong    = "wrong"
	noAnswer = "no answer"
)

// answerOf is what docs' next decision makes of the audit #50, asked after four merges alone: an
// agreement restarts the count, a wrong call is labelled and pauses the policy, and no answer asks again.
func answerOf(t *testing.T, g *rig) string {
	t.Helper()
	tk := g.reconcile(t, "3buqdlot", 1)
	labelled := slices.Contains(g.f.Added(50), WrongLabel)
	switch {
	case tk.Status.Phase == v1alpha1.PhaseAutoMerging && !labelled:
		return agreed
	case tk.Status.Reason == "class_paused" && labelled:
		return wrong
	case tk.Status.Reason == reasonAuditSample && !labelled:
		return noAnswer
	}
	return fmt.Sprintf("%s %s labelled=%v", tk.Status.Phase, tk.Status.Reason, labelled)
}

// answerRig is auditRig after four merges alone and an audit, #50, asked 30 minutes ago and ended
// unchanged in state.
func answerRig(t *testing.T, state, head string) *rig {
	g := auditRig(t)
	mergedAlone(g, 4)
	asked(g, 50, state, head, 30*time.Minute)
	return g
}

// CS4: only a maintainer answers, by a merge or by a close. The merger merges an audited pull request
// on a maintainer's approval only; its close is nobody's word, and it can be the factory's own login.
func TestOnlyAMaintainerAnswersAnAudit(t *testing.T) {
	for name, c := range map[string]struct {
		state, head, by string
		readOnly        bool
		want            string
	}{
		"merged by a maintainer":             {state: "MERGED", head: "asked", by: "Smana", want: agreed},
		"merged by the merger, on approval":  {state: "MERGED", head: "asked", by: merger, want: agreed},
		"merged by a stranger":               {state: "MERGED", head: "asked", by: "mallory", want: noAnswer},
		"merged by a bot":                    {state: "MERGED", head: "asked", by: "renovate[bot]", want: noAnswer},
		"merged by nobody known":             {state: "MERGED", head: "asked", want: noAnswer},
		"merged by a maintainer who may not": {state: "MERGED", head: "asked", by: "Smana", readOnly: true, want: noAnswer},
		"changed, merged by a maintainer":    {state: "MERGED", head: "other", by: "Smana", want: wrong},
		"changed, merged by a stranger":      {state: "MERGED", head: "other", by: "mallory", want: noAnswer},
		"closed by a maintainer":             {state: "CLOSED", head: "asked", by: "Smana", want: wrong},
		"closed by the merger":               {state: "CLOSED", head: "asked", by: merger, want: noAnswer},
		"closed by the factory":              {state: "CLOSED", head: "asked", by: factoryApp, want: noAnswer},
		"closed by a stranger":               {state: "CLOSED", head: "other", by: "mallory", want: noAnswer},
		"closed by nobody known":             {state: "CLOSED", head: "asked", want: noAnswer},
		"closed by a maintainer who may not": {state: "CLOSED", head: "asked", by: "Smana", readOnly: true, want: noAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			g := answerRig(t, c.state, c.head)
			setPR(g, 50, func(pr *forge.PR) { pr.MergedBy = c.by })
			g.f.SetClosedBy(50, c.by)
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { return !c.readOnly, nil }
			if got := answerOf(t, g); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
}

// CS4: a rebase or an "Update branch" is a new head with the same change: not the head asked about, so no
// answer, unless Maku asked again at that head about that same change.
func TestTheChangeAskedAboutOnANewHead(t *testing.T) {
	first := recordAt("asked", askedChange, 30*time.Minute)
	unread := forge.FilePatch{Path: testFile, Status: "modified", PatchMissing: true}
	for name, c := range map[string]struct {
		head    string
		change  forge.FilePatch
		records []forge.Comment
		want    string
	}{
		"the head asked about":                  {"asked", askedChange, []forge.Comment{first}, agreed},
		"the head asked about, patch omitted":   {"asked", unread, []forge.Comment{first}, agreed},
		"rebased":                               {"rebased", askedChange, []forge.Comment{first}, noAnswer},
		"rebased, asked again there":            {"rebased", askedChange, []forge.Comment{first, recordAt("rebased", askedChange, 20*time.Minute)}, agreed},
		"rebased, asked again elsewhere":        {"rebased", askedChange, []forge.Comment{first, recordAt("older", askedChange, 20*time.Minute)}, noAnswer},
		"rebased, asked there about another":    {"rebased", askedChange, []forge.Comment{first, recordAt("rebased", otherChange, 20*time.Minute)}, noAnswer},
		"changed":                               {"changed", otherChange, []forge.Comment{first}, wrong},
		"changed, and asked about there":        {"changed", otherChange, []forge.Comment{first, recordAt("changed", otherChange, 20*time.Minute)}, wrong},
		"a new head whose patch GitHub omits":   {"changed", unread, []forge.Comment{first}, noAnswer},
		"a new head, no fingerprint when asked": {"changed", otherChange, []forge.Comment{recordAt("asked", unread, 30*time.Minute)}, noAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			g := answerRig(t, "MERGED", c.head)
			g.f.SetPullFiles(50, c.change)
			g.f.SetComments(50, c.records...)
			if got := answerOf(t, g); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
	t.Run("a new head with too many files to list", func(t *testing.T) {
		g := answerRig(t, "MERGED", "changed")
		g.f.FailPullFiles(50, forge.ErrDiffTooLarge)
		if got := answerOf(t, g); got != noAnswer {
			t.Fatal(got)
		}
	})
}

// The record says what was asked, so it must be Maku's own words, the first of them: a comment someone
// else edited reads as the factory last wrote it, and one that cannot be read back says nothing.
func TestTheAuditsRecordIsTheFactorysOwn(t *testing.T) {
	by := func(who string, c forge.Comment) forge.Comment { c.Author = who; return c }
	ids := func(cs ...forge.Comment) []forge.Comment {
		for i := range cs {
			if cs[i].ID == 0 {
				cs[i].ID = int64(i + 1)
			}
		}
		return cs
	}
	first, second := recordAt("asked", askedChange, 30*time.Minute), recordAt("changed", otherChange, 20*time.Minute)
	first2, second2 := first, recordAt("changed", otherChange, 30*time.Minute)
	first2.ID, second2.ID = 1, 2
	status := recordAt("x", askedChange, 40*time.Minute)
	status.Body = "Status."
	type edit struct {
		id     int64
		by, to string
		lost   bool
	}
	for name, c := range map[string]struct {
		head    string
		records []forge.Comment
		edit    edit
		want    string
	}{
		"another author's alone":                {head: "asked", records: ids(by("mallory", first)), want: noAnswer},
		"another author's before the factory's": {head: "changed", records: ids(by("mallory", recordAt("changed", otherChange, 40*time.Minute)), first), want: wrong},
		"the first, not the newest":             {head: "changed", records: ids(first, second), want: wrong},
		"two of one second":                     {head: "changed", records: ids(first2, second2), want: wrong},
		"edited by someone else":                {head: "asked", records: ids(first), edit: edit{id: 1, by: "mallory", to: "Nothing here."}, want: agreed},
		"rewritten to the merged head": {head: "changed", records: ids(first), edit: edit{id: 1, by: "Smana", to: second.Body},
			want: wrong},
		"edited, its history lost": {head: "asked", records: ids(first), edit: edit{id: 1, by: "mallory", to: first.Body, lost: true},
			want: noAnswer},
		"lost, the next one whole": {head: "changed", records: ids(first, second), edit: edit{id: 1, by: "mallory", to: "Nothing here.", lost: true},
			want: noAnswer},
		"a comment the factory edits, from before": {head: "asked", records: ids(status, first), edit: edit{id: 1, by: factoryApp, to: "Status 2."}, want: agreed},
		"the next one edited":                      {head: "changed", records: ids(first, second), edit: edit{id: 2, by: "mallory", to: "Nothing here."}, want: wrong},
	} {
		t.Run(name, func(t *testing.T) {
			g := answerRig(t, "MERGED", c.head)
			if c.head == "changed" {
				g.f.SetPullFiles(50, otherChange)
			}
			g.f.SetComments(50, c.records...)
			if e := c.edit; e.id != 0 {
				if err := g.f.EditCommentAs(e.by, e.id, e.to); err != nil {
					t.Fatal(err)
				}
				if e.lost {
					g.f.LoseCommentVersions(fmt.Sprintf("IC_%d", e.id))
				}
			}
			if got := answerOf(t, g); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
}

// movingHead pushes a commit while Maku reads the change it is about to ask about.
type movingHead struct{ forge.Merger }

func (m movingHead) PullFiles(ctx context.Context, n int) ([]forge.FilePatch, error) {
	fs, err := m.Merger.PullFiles(ctx, n)
	f := m.Merger.(interface {
		PullRequest(context.Context, int) (forge.PR, error)
		SetPR(forge.PR)
	})
	pr, _ := f.PullRequest(ctx, n)
	pr.HeadSHA = "moved"
	f.SetPR(pr)
	return fs, err
}

// A question names the change of its own head: one read as the head moves asks nothing yet, and so does
// one GitHub could not list.
func TestAnAuditAsksAboutTheHeadItNames(t *testing.T) {
	for name, breaks := range map[string]func(*rig){
		"the head moved":     func(g *rig) { g.r.Merger = movingHead{g.f} },
		"the files not read": func(g *rig) { g.f.FailPullFiles(12, errDown) },
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			mergedAlone(g, 4)
			breaks(g)
			if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyFor("3buqdlot")}); err == nil || len(g.f.Armed()) != 0 {
				t.Fatalf("err=%v armed=%v", err, g.f.Armed())
			}
		})
	}
	g := auditRig(t)
	mergedAlone(g, 4)
	g.f.FailPullFiles(12, forge.ErrDiffTooLarge) // for good: the question is asked, without a fingerprint
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonAuditSample {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// Taking factory/audit off cancels nothing: the merger's label events say who was asked.
func TestAnAnswerOutlivesItsLabel(t *testing.T) {
	unlabelled := func(g *rig, n int) {
		setPR(g, n, func(pr *forge.PR) {
			pr.Labels = slices.DeleteFunc(slices.Clone(pr.Labels), func(l string) bool { return l == AuditLabel("docs") })
		})
		g.f.SetEvents(n, append(events(g, n), forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now.Add(-time.Minute), Removed: true})...)
	}
	t.Run("a wrong call goes on pausing the policy", func(t *testing.T) {
		g := auditRig(t)
		asked(g, 50, "CLOSED", "asked", time.Hour, WrongLabel)
		unlabelled(g, 50)
		if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "class_paused" {
			t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
		}
	})
	for name, phase := range map[string]string{"at the gate": v1alpha1.PhaseAwaitingCI, "with a maintainer": v1alpha1.PhaseAwaitingHuman} {
		t.Run("the close of the task's own is settled "+name, func(t *testing.T) {
			for _, off := range []bool{false, true} {
				g := auditRig(t)
				mergedAlone(g, 4)
				tk := g.reconcile(t, "3buqdlot", 2)
				tk.Status.Phase = phase
				if err := g.c.Status().Update(t.Context(), tk); err != nil {
					t.Fatal(err)
				}
				setPR(g, 12, func(pr *forge.PR) { pr.State = "CLOSED" })
				if off {
					unlabelled(g, 12)
				}
				if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseClosed || !slices.Contains(g.f.Added(12), WrongLabel) {
					t.Fatalf("label off=%v: %s %s %v", off, tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
				}
			}
		})
	}
}

// countedAudit counts the reads made of one pull request.
type countedAudit struct {
	TaskForge
	of    int
	reads map[string]int
}

func (c countedAudit) count(n int, what string) {
	if n == c.of {
		c.reads[what]++
	}
}

func (c countedAudit) LabelEvents(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	c.count(n, "events")
	return c.TaskForge.LabelEvents(ctx, n, label)
}

func (c countedAudit) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	c.count(n, "history")
	return c.TaskForge.LabelHistory(ctx, n, label)
}

func (c countedAudit) PullRequest(ctx context.Context, n int) (forge.PR, error) {
	c.count(n, "pull")
	return c.TaskForge.PullRequest(ctx, n)
}

// A wrong call on a pull request nobody was asked about costs its reads once a minute, and one whose
// history GitHub will never show whole stops no policy.
func TestAWrongCallThatIsNoAuditIsReadOnceAMinute(t *testing.T) {
	g := auditRig(t)
	g.f.SetPR(forge.PR{Number: 60, State: "CLOSED", Labels: []string{WrongLabel}})
	g.f.SetEvents(60, forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-time.Hour)})
	g.f.SetEventsTruncated(60)
	reads := map[string]int{}
	g.r.Forge = countedAudit{g.f, 60, reads}
	clock := now
	g.r.Now = func() time.Time { return clock }
	cfg := g.r.Cfg.Current()
	for range 5 {
		if p, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs"); err != nil || p {
			t.Fatal(p, err)
		}
		clock = clock.Add(5 * time.Second)
	}
	if reads["events"] != 1 || reads["history"] != 0 {
		t.Fatalf("%v, want one read of its audit label", reads)
	}
	clock = clock.Add(2 * time.Minute)
	if _, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs"); err != nil || reads["events"] != 2 {
		t.Fatal(reads, err)
	}
}

// An end that is no answer is read once, until the pull request changes.
func TestNoAnswerIsRemembered(t *testing.T) {
	for name, set := range map[string]func(*rig){
		"merged by a stranger": func(g *rig) { setPR(g, 50, func(pr *forge.PR) { pr.MergedBy = "mallory" }) },
		"its record missing":   func(g *rig) { g.f.SetComments(50) },
		"its history cut":      func(g *rig) { g.f.SetEventsTruncated(50) },
		"an audit nobody trusted put": func(g *rig) {
			g.f.SetEvents(50, forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := answerRig(t, "MERGED", "asked")
			set(g)
			g.f.SetUpdatedAt(50, now.Add(-10*time.Minute))
			reads := map[string]int{}
			g.r.Forge = countedAudit{g.f, 50, reads}
			cfg := g.r.Cfg.Current()
			state := func() auditState {
				st, err := g.r.auditState(t.Context(), cfg, &cfg.Repositories[0], "docs", 12)
				if err != nil {
					t.Fatal(err)
				}
				return st
			}
			if st := state(); st.Alone != 4 || len(reads) == 0 {
				t.Fatal(st, reads)
			}
			clear(reads)
			if st := state(); st.Alone != 4 || len(reads) != 0 {
				t.Fatalf("%+v, read again: %v", st, reads)
			}
			// A change is read: here, the answer.
			asked(g, 50, "MERGED", "asked", 30*time.Minute)
			g.f.SetUpdatedAt(50, now.Add(-5*time.Minute))
			if name != "its history cut" { // for good
				if st := state(); st.Alone != 0 {
					t.Fatal(st)
				}
			} else if state(); len(reads) == 0 {
				t.Fatal("a changed pull request was not read")
			}
		})
	}
	// GitHub may still be writing the events of a pull request that has just changed.
	g := answerRig(t, "MERGED", "asked")
	g.f.SetComments(50)
	g.f.SetUpdatedAt(50, now.Add(-10*time.Second))
	reads := map[string]int{}
	g.r.Forge = countedAudit{g.f, 50, reads}
	cfg := g.r.Cfg.Current()
	for range 2 {
		clear(reads)
		if _, err := g.r.auditState(t.Context(), cfg, &cfg.Repositories[0], "docs", 12); err != nil || len(reads) == 0 {
			t.Fatal(reads, err)
		}
	}
}

// aloneAfter is how many merges docs counts since its newest answer.
func aloneAfter(t *testing.T, g *rig) auditState {
	t.Helper()
	cfg := g.r.Cfg.Current()
	st, err := g.r.auditState(t.Context(), cfg, &cfg.Repositories[0], "docs", 12)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// The merges of this process count before their label is written, this repository's only.
func TestTheAuditCountsTheMergesOnTasks(t *testing.T) {
	for name, c := range map[string]struct {
		repo, class string
		armed       bool
		want        int
	}{
		"this repository's":    {"Smana/cloud-native-ref", "docs", true, 5},
		"another repository's": {"Smana/other", "docs", true, 1},
		"another policy's":     {"Smana/cloud-native-ref", "docs-links", true, 1},
		"not merged alone":     {"Smana/cloud-native-ref", "docs", false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			cfg := g.r.Cfg.Current()
			cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "Smana/other", Classes: cfg.Repositories[0].Classes})
			mergedAlone(g, 1) // #100, which a Task holds too: once
			at := metav1.NewTime(now.Add(-time.Hour))
			for i := range 5 {
				tk := &v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "agent-system", Name: fmt.Sprintf("merged%d", i)}}
				tk.Spec.Repository, tk.Spec.PredictedClass = c.repo, c.class
				if err := g.c.Create(t.Context(), tk); err != nil {
					t.Fatal(err)
				}
				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 100 + i, MergedAt: &at}
				if c.armed {
					tk.Status.PullRequest.ArmedAt = &at
				}
				if err := g.c.Status().Update(t.Context(), tk); err != nil {
					t.Fatal(err)
				}
			}
			if st := aloneAfter(t, g); st.Alone != c.want {
				t.Fatalf("%d merges alone, want %d", st.Alone, c.want)
			}
		})
	}
}

// The pull request being decided is not one of the merges before it, though a merge of its own was armed.
func TestThePullRequestDecidedDoesNotCountItself(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 3)
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	at := metav1.NewTime(now.Add(-time.Minute))
	tk.Status.PullRequest.ArmedAt = &at
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	if st := aloneAfter(t, g); st.Alone != 3 {
		t.Fatalf("%d merges alone, want 3", st.Alone)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// The question dates from the first time its label was put: a label put back later would hide the
// merges made since.
func TestTheFirstLabelEventDatesTheQuestion(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 6)
	asked(g, 50, "MERGED", "asked", 5*time.Hour+30*time.Minute)
	g.f.SetEvents(50, append(events(g, 50), forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now.Add(-3 * time.Hour), Removed: true},
		forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-10 * time.Minute)})...)
	if st := aloneAfter(t, g); st.Alone != 5 {
		t.Fatalf("%d merges alone since the question, want 5", st.Alone)
	}
}

// One decision reads the newest auditReads audits: an older answer is not seen, which asks sooner.
func TestOneDecisionReadsABoundedNumberOfAudits(t *testing.T) {
	for unanswered, want := range map[int]int{19: 0, 20: 4} { // 20 audits in all: the cost of a decision
		g := auditRig(t)
		mergedAlone(g, 4)
		asked(g, 50, "MERGED", "asked", time.Minute)
		for i := range unanswered {
			asked(g, 200+i, "MERGED", "asked", time.Minute)
			setPR(g, 200+i, func(pr *forge.PR) { pr.MergedBy = "mallory" })
		}
		if st := aloneAfter(t, g); st.Alone != want {
			t.Errorf("%d newer audits: %d merges alone, want %d", unanswered, st.Alone, want)
		}
	}
}

// staleList reads one pull request in another state than the list showed.
type staleList struct {
	TaskForge
	of    int
	state string
}

func (s staleList) PullRequest(ctx context.Context, n int) (forge.PR, error) {
	pr, err := s.TaskForge.PullRequest(ctx, n)
	if n == s.of {
		pr.State = s.state
	}
	return pr, err
}

// An audit reopened, or merged after all, since the list was read is judged by the next decision.
func TestAnAuditThatMovedSinceTheListIsNoAnswerYet(t *testing.T) {
	for _, now := range []string{"OPEN", "MERGED"} {
		g := answerRig(t, "CLOSED", "asked")
		g.f.SetUpdatedAt(50, g.r.Now().Add(-time.Hour))
		g.r.Forge = staleList{g.f, 50, now}
		if st := aloneAfter(t, g); st.Alone != 4 || len(g.f.Added(50)) != 0 {
			t.Fatalf("now %s: %+v %v", now, st, g.f.Added(50))
		}
		g.r.Forge = g.f
		if st := aloneAfter(t, g); st.Alone != 0 || !slices.Contains(g.f.Added(50), WrongLabel) {
			t.Fatalf("closed after all: %+v %v", st, g.f.Added(50))
		}
	}
}

// A stranger's factory/wrong is in the way of Maku's: adding it again leaves no event of the merger's.
// The poller takes it off, and then the call is made.
func TestAWrongCallWaitsForAStrangersLabelToGo(t *testing.T) {
	g := answerRig(t, "CLOSED", "asked")
	evs := append(events(g, 50), forge.LabelEvent{Actor: "mallory", Label: WrongLabel, At: now.Add(-5 * time.Minute)})
	setPR(g, 50, func(pr *forge.PR) { pr.Labels = append(slices.Clone(pr.Labels), WrongLabel) })
	g.f.SetEvents(50, evs...)
	g.f.SetUpdatedAt(50, now.Add(-5*time.Minute))
	if st := aloneAfter(t, g); st.Alone != 4 || len(g.f.Added(50)) != 0 {
		t.Fatalf("%+v %v", st, g.f.Added(50))
	}
	setPR(g, 50, func(pr *forge.PR) { pr.Labels = []string{AuditLabel("docs")} })
	g.f.SetEvents(50, append(evs, forge.LabelEvent{Actor: factoryApp, Label: WrongLabel, At: now.Add(-3 * time.Minute), Removed: true})...)
	g.f.SetUpdatedAt(50, now.Add(-3*time.Minute))
	if st := aloneAfter(t, g); st.Alone != 0 || !slices.Contains(g.f.Added(50), WrongLabel) {
		t.Fatalf("%+v %v", st, g.f.Added(50))
	}
}

// A maintainer's factory/wrong that stands is the answer, put before the end or after, and whoever
// ended the pull request: Maku adds nothing to it.
func TestAMaintainersWrongCallIsTheAnswer(t *testing.T) {
	for _, state := range []string{"MERGED", "CLOSED"} {
		for _, ago := range []time.Duration{20 * time.Minute, 5 * time.Minute} {
			g := answerRig(t, state, "asked")
			ended := now.Add(-10 * time.Minute)
			evs := append(events(g, 50), forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-ago)})
			setPR(g, 50, func(pr *forge.PR) {
				pr.MergedBy, pr.ClosedAt, pr.Labels = "mallory", ended, append(slices.Clone(pr.Labels), WrongLabel)
				if state == "MERGED" {
					pr.MergedAt = ended
				}
			})
			g.f.SetEvents(50, evs...)
			g.f.SetClosedBy(50, "mallory")
			if st := aloneAfter(t, g); st.Alone != 0 || len(g.f.Added(50)) != 0 {
				t.Errorf("%s, called %s ago: %+v %v", state, ago, st, g.f.Added(50))
			}
		}
	}
}

// A wrong call Maku has just made pauses the policy at once, not when the last list of them is a minute old.
func TestASettledWrongCallPausesAtOnce(t *testing.T) {
	g := answerRig(t, "CLOSED", "asked")
	cfg := g.r.Cfg.Current()
	rc := &cfg.Repositories[0]
	if p, err := g.r.paused(t.Context(), cfg, rc, "docs"); err != nil || p {
		t.Fatal(p, err)
	}
	aloneAfter(t, g)
	if p, err := g.r.paused(t.Context(), cfg, rc, "docs"); err != nil || !p {
		t.Fatal(p, err)
	}
}

// The design trusts a label the merger or a maintainer who can write put: a maintainer may ask for an
// audit by hand, and nobody else can hold a pull request with one.
func TestWhoseAuditLabelHoldsAnOpenPullRequest(t *testing.T) {
	for name, c := range map[string]struct {
		by       string
		readOnly bool
		held     bool
	}{
		"a stranger's":                      {by: "mallory"},
		"a maintainer's":                    {by: "Smana", held: true},
		"a maintainer's, who may not write": {by: "Smana", readOnly: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			setPR(g, 12, func(pr *forge.PR) { pr.Labels = []string{AuditLabel("docs")} })
			g.f.SetEvents(12, forge.LabelEvent{Actor: c.by, Label: AuditLabel("docs"), At: now.Add(-time.Hour)})
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { return !c.readOnly, nil }
			tk := g.reconcile(t, "3buqdlot", 1)
			if held := tk.Status.Reason == reasonAuditSample; held != c.held || len(g.f.Armed()) != map[bool]int{true: 0, false: 1}[c.held] {
				t.Fatalf("%s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
		})
	}
}

// What GitHub does not show whole could hold the question: it reads as asked, label or not.
func TestACutHistoryReadsAsAsked(t *testing.T) {
	g := auditRig(t)
	g.f.SetEvents(12)
	g.f.SetEventsTruncated(12)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonAuditSample || !slices.Contains(g.f.Added(12), AuditLabel("docs")) {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
	}
}

// A policy whose diffs a shape checks is never asked about, however many it merged, in the central
// config or in a repository's own file.
func TestACheckedPolicyIsNeverAudited(t *testing.T) {
	for name, rigOf := range map[string]func(*testing.T) *rig{
		"central": func(t *testing.T) *rig { return mergeRig(t, v1alpha1.PhaseAwaitingCI) },
		"the repository's own": func(t *testing.T) *rig {
			return cutOverRig(t, snapshotOf(map[string]mergepolicy.Resolved{"docs-links": resolvedLive("docs-links")}), nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := rigOf(t)
			g.f.SetLabelEvents(true)
			g.f.SetChecks(12, green("SUCCESS"))
			for i := range 30 {
				g.f.SetPR(forge.PR{Number: 100 + i, State: "MERGED", MergedBy: merger, MergedAt: now.Add(-time.Duration(30+i) * time.Hour),
					Labels: []string{AutoMergedLabel("docs-links")}})
			}
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseAutoMerging || slices.Contains(g.f.Added(12), AuditLabel("docs-links")) {
				t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
			}
		})
	}
}

// refusedLabelRig is docs' own merge of #12, verified by GitHub's refusal of its factory/auto-merged.
func refusedLabelRig(t *testing.T, check string) *rig {
	t.Helper()
	g := auditRig(t)
	g.f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedBy: merger, MergedAt: now, MergeCommitSHA: "m1", HeadSHA: "abc"})
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	at := metav1.NewTime(now)
	tk.Status.Phase, tk.Status.PullRequest.ArmedAt, tk.Status.PullRequest.HeadSHA = v1alpha1.PhaseAutoMerging, &at, "abc"
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	g.r.Merger = refusing{g.f}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseVerifying {
		t.Fatalf("%s %s: the merge waits on its label", tk.Status.Phase, tk.Status.Reason)
	}
	g.f.SetCommitChecks("m1", forge.Check{Name: required[0], State: check}, forge.Check{Name: required[1], State: check})
	return g
}

// A merge whose factory/auto-merged GitHub refused is labelled before its Task, which counts it
// meanwhile, is done with it: a rebuilt factory counts from the labels alone.
func TestAMergeLabelRefusedOnceIsWrittenLater(t *testing.T) {
	g := refusedLabelRig(t, "SUCCESS")
	g.r.Now = func() time.Time { return now.Add(31 * time.Minute) }
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyFor("3buqdlot")}); err == nil {
		t.Fatal("no error")
	}
	if tk := g.reconcile(t, "3buqdlot", 0); tk.Status.Phase != v1alpha1.PhaseVerifying {
		t.Fatalf("%s %s: done, and the merge is not on GitHub", tk.Status.Phase, tk.Status.Reason)
	}
	g.r.Merger = g.f
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone || !slices.Contains(g.f.Added(12), AutoMergedLabel("docs")) {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
	}
}

// A label GitHub refuses for good holds no task, and no slot, past twice verifyFor: the last write is
// tried there, checks green or not.
func TestAMergeLabelRefusedForGoodHoldsNoTask(t *testing.T) {
	for check, want := range map[string]string{"SUCCESS": "merged_verified", "PENDING": "merged_unverified"} {
		for _, refused := range []bool{true, false} {
			g := refusedLabelRig(t, check)
			if !refused {
				g.r.Merger = g.f
			}
			g.r.Now = func() time.Time { return now.Add(61 * time.Minute) }
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.Reason != want || slices.Contains(g.f.Added(12), AutoMergedLabel("docs")) == refused {
				t.Errorf("%s, refused=%v: %s %s %v", check, refused, tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
			}
		}
	}
}

// cutRecord reads a record as the forge does past its comment pages: the newest kept, and CommentsCut.
type cutRecord struct{ TaskForge }

func (f cutRecord) Record(ctx context.Context, n int) (evidence.PR, error) {
	p, err := f.TaskForge.Record(ctx, n)
	p.Comments, p.CommentsCut = p.Comments[max(0, len(p.Comments)-50):], len(p.Comments) > 50
	return p, err
}

// Anyone can write more comments than a record keeps: the question is still found, read as Maku wrote it.
func TestAnAuditsRecordIsFoundBehindManyComments(t *testing.T) {
	for name, edited := range map[string]bool{"as posted": false, "edited by someone else": true} {
		t.Run(name, func(t *testing.T) {
			g := answerRig(t, "MERGED", "changed")
			g.f.SetPullFiles(50, otherChange)
			q := recordAt("asked", askedChange, 30*time.Minute)
			q.ID = 1
			cs := []forge.Comment{q}
			for i := range 60 {
				cs = append(cs, forge.Comment{ID: int64(i + 2), Author: "mallory", At: now.Add(-20 * time.Minute), Body: "noise"})
			}
			g.f.SetComments(50, cs...)
			if edited {
				if err := g.f.EditCommentAs("mallory", 1, "nothing"); err != nil {
					t.Fatal(err)
				}
			}
			g.r.Forge = cutRecord{g.r.Forge}
			if got := answerOf(t, g); got != wrong {
				t.Fatalf("%s, want %s", got, wrong)
			}
		})
	}
}

// A label a maintainer put by hand asks while its last adder is one too, as askedUnder reads it.
func TestAHandPutLabelAsksByItsLastAdder(t *testing.T) {
	for name, c := range map[string]struct {
		adders []string
		asked  int // the adder whose question it is, -1 for none
	}{
		"a maintainer":                  {[]string{"Smana"}, 0},
		"then a stranger":               {[]string{"Smana", "mallory"}, -1},
		"a stranger, then a maintainer": {[]string{"mallory", "Smana"}, 1},
		"the merger, then a stranger":   {[]string{merger, "mallory"}, 0},
		// Maku's own question is the one it recorded, whatever a maintainer had put before.
		"a maintainer, then the merger":             {[]string{"Smana", merger}, 1},
		"a maintainer, the merger, then a stranger": {[]string{"Smana", merger, "mallory"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			var evs []forge.LabelEvent
			for i, by := range c.adders {
				evs = append(evs, forge.LabelEvent{Actor: by, Label: AuditLabel("docs"), At: now.Add(time.Duration(i-5) * time.Hour)})
			}
			g.f.SetEvents(50, evs...)
			rc := &g.r.Cfg.Current().Repositories[0]
			at, ok, err := g.r.askedAt(t.Context(), rc, 50, AuditLabel("docs"))
			if err != nil || ok != (c.asked >= 0) || ok && !at.Equal(evs[c.asked].At) {
				t.Fatalf("%v %v %v", at, ok, err)
			}
			// Nothing read before outlives a stranger who puts a hand-put label back.
			g.f.SetEvents(50, append(evs, forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now})...)
			if _, ok, err := g.r.askedAt(t.Context(), rc, 50, AuditLabel("docs")); err != nil || ok != slices.Contains(c.adders, merger) {
				t.Fatalf("once a stranger put it back: %v %v", ok, err)
			}
		})
	}
}

// Maku's question stays one behind a label a maintainer had put by hand: a stranger who puts it back hides
// no wrong call from the breaker.
func TestAWrongCallBehindAHandPutLabelCounts(t *testing.T) {
	g := auditRig(t)
	l := AuditLabel("docs")
	g.f.SetPR(forge.PR{Number: 50, State: "CLOSED", ClosedAt: now.Add(-time.Hour), Labels: []string{l, WrongLabel}})
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	g.f.SetEvents(50, forge.LabelEvent{Actor: "Smana", Label: l, At: ago(9)}, forge.LabelEvent{Actor: "Smana", Label: l, At: ago(8), Removed: true},
		forge.LabelEvent{Actor: merger, Label: l, At: ago(7)}, forge.LabelEvent{Actor: "mallory", Label: l, At: ago(6), Removed: true},
		forge.LabelEvent{Actor: "mallory", Label: l, At: ago(5)}, forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-30 * time.Minute)})
	cfg := g.r.Cfg.Current()
	ms, err := g.r.markWrong(t.Context(), cfg, &cfg.Repositories[0], "docs", true, nil)
	if err != nil || len(ms) != 1 || !ms[0].Wrong {
		t.Fatalf("%+v %v", ms, err)
	}
}

// GitHub compares label names without case and keeps the spelling a label was created with: a question
// asked under any spelling is asked, and its answer is read.
func TestAnAuditsLabelIsReadWhateverItsCase(t *testing.T) {
	for _, l := range []string{"factory/audit:docs", "factory/audit:Docs", "Factory/audit:docs"} {
		for _, by := range []string{merger, "Smana"} {
			t.Run(l+" by "+by, func(t *testing.T) {
				g := auditRig(t)
				setPR(g, 12, func(pr *forge.PR) { pr.Labels = []string{l} })
				g.f.SetEvents(12, forge.LabelEvent{Actor: by, Label: l, At: now.Add(-time.Minute)})
				tk := g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Reason != reasonAuditSample || classOf(tk) != "docs" || len(g.f.Added(12)) != 0 {
					t.Fatalf("%s %s under %q, added %v", tk.Status.Phase, tk.Status.Reason, classOf(tk), g.f.Added(12))
				}
				if said := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(said, " class=docs decision=human:audit_sample ") {
					t.Fatalf("the record is not the policy's: %s", said)
				}
			})
		}
		t.Run("answered, "+l, func(t *testing.T) {
			g := answerRig(t, "CLOSED", "asked")
			setPR(g, 50, func(pr *forge.PR) { pr.Labels = []string{l} })
			g.f.SetEvents(50, forge.LabelEvent{Actor: merger, Label: l, At: now.Add(-30 * time.Minute)})
			if got := answerOf(t, g); got != wrong {
				t.Fatalf("%s, want a wrong call", got)
			}
		})
	}
}

// So is a hold: read as another label, it would let the merge go.
func TestAHoldIsReadWhateverItsCase(t *testing.T) {
	g := auditRig(t)
	setPR(g, 12, func(pr *forge.PR) { pr.Labels = []string{"Factory/Hold"} })
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "held" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
	}
}

// A stranger's factory/auto-merged is no merge of the policy, here as in the breaker's ledger; a history
// that cannot say counts. A merge that counts is read once, not at every decision.
func TestTheAuditCountsTrustedMergeLabelsOnly(t *testing.T) {
	for name, c := range map[string]struct {
		by   string
		cut  bool
		want int
	}{"the merger's": {by: merger, want: 4}, "a stranger's": {by: "mallory", want: 3}, "a history cut short": {by: "mallory", cut: true, want: 4}} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			mergedAlone(g, 4)
			g.f.SetEvents(101, forge.LabelEvent{Actor: c.by, Label: AutoMergedLabel("docs"), At: now.Add(-time.Hour)})
			g.f.SetUpdatedAt(101, now.Add(-time.Hour))
			if c.cut {
				g.f.SetEventsTruncated(101)
			}
			n := &historyReads{Fake: g.f}
			g.r.Forge = n
			for range 3 {
				if st := aloneAfter(t, g); st.Alone != c.want {
					t.Fatalf("%d merges alone, want %d", st.Alone, c.want)
				}
			}
			if c.want == 4 && n.of[101] != 1 { // a stranger's is read again: trust can change
				t.Fatalf("#101's label read %d times", n.of[101])
			}
		})
	}
}

// historyReads counts the label histories read, by pull request.
type historyReads struct {
	*forgetest.Fake
	of map[int]int
}

func (h *historyReads) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	if h.of == nil {
		h.of = map[int]int{}
	}
	h.of[n]++
	return h.Fake.LabelHistory(ctx, n, label)
}

// An answer that could not be recorded is tried again while its task lives, but holds no task, and no slot,
// for good.
func TestAnAnswerNotRecordedIsTriedAgain(t *testing.T) {
	for name, phase := range map[string]string{"at the gate": v1alpha1.PhaseAwaitingCI, "with a human": v1alpha1.PhaseAwaitingHuman} {
		t.Run(name, func(t *testing.T) {
			rig := func(t *testing.T) *rig {
				g := auditRig(t)
				mergedAlone(g, 4)
				if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != reasonAuditSample {
					t.Fatalf("setup: %s %s", tk.Status.Phase, tk.Status.Reason)
				}
				setTask(t, g, func(tk *v1alpha1.Task) { tk.Status.Phase = phase })
				setPR(g, 12, func(pr *forge.PR) { pr.State, pr.ClosedAt = "CLOSED", now })
				g.f.SetClosedBy(12, "Smana")
				g.r.Merger = refusing{g.f}
				return g
			}
			g := rig(t)
			if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil {
				t.Fatal("the answer is lost")
			}
			if tk := g.reconcile(t, "3buqdlot", 0); tk.Status.Phase != phase {
				t.Fatalf("ended %s %s without its answer", tk.Status.Phase, tk.Status.Reason)
			}
			g.r.Merger = g.f
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseClosed || !slices.Contains(g.f.Added(12), WrongLabel) {
				t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
			}
			g = rig(t)
			g.r.Now = func() time.Time { return now.Add(time.Hour) }
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseClosed {
				t.Fatalf("held for good: %s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}
