// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/rooms"
)

type fakeEvidence struct {
	posts []string // "room kind item,item"
	sent  []rooms.Evidence
	err   error
}

func (f *fakeEvidence) TaskEvidence(_ context.Context, room, _ string, e rooms.Evidence) error {
	f.posts = append(f.posts, room+" "+e.Kind+" "+strings.Join(e.Items, ","))
	f.sent = append(f.sent, e)
	return f.err
}

func TestChangedDirs(t *testing.T) {
	for name, c := range map[string]struct {
		in   []forge.FilePatch
		want []string
	}{
		"two segments deep, distinct, sorted": {in: []forge.FilePatch{{Path: "internal/store/a.go"}, {Path: "internal/store/b.go"}, {Path: "web/src/x.ts"}},
			want: []string{"internal/store", "web/src"}},
		"a top-level file is its own name": {in: []forge.FilePatch{{Path: "README.md"}}, want: []string{"README.md"}},
		"a rename counts its new path":     {in: []forge.FilePatch{{Path: "docs/new/a.md", Previous: "docs/old/a.md"}}, want: []string{"docs/new"}},
		"none":                             {in: nil, want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := changedDirs(c.in); !slices.Equal(got, c.want) {
				t.Fatalf("changedDirs = %v, want %v", got, c.want)
			}
		})
	}
	many := make([]forge.FilePatch, 0, 80)
	for i := range 80 {
		many = append(many, forge.FilePatch{Path: "d" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "/x/f.go"})
	}
	if got := changedDirs(many); len(got) != 50 {
		t.Fatalf("changedDirs kept %d, want 50", len(got))
	}
}

func TestNoteFailingChecksPostsOnceAndNeverBlocks(t *testing.T) {
	ev := &fakeEvidence{err: errors.New("broker down")}
	r := &Reconciler{Evidence: ev}
	tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: "Smana/maku"}, Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa"}}
	r.noteFailingChecks(t.Context(), tk, []string{"lint", "test"}, nil)
	if len(ev.posts) != 1 || ev.posts[0] != "k2m4p6qa ci_failure lint,test" {
		t.Fatalf("posts %v", ev.posts)
	}
	(&Reconciler{}).noteFailingChecks(t.Context(), tk, []string{"lint"}, nil) // no sink: no panic, no post
	r.noteFailingChecks(t.Context(), &v1alpha1.Task{}, []string{"lint"}, nil) // no room: no post
	if len(ev.posts) != 1 {
		t.Fatalf("posts %v", ev.posts)
	}
}

func TestCIRedPostsTheFailingCheckOnEachFixAndTheEnding(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	ev := &fakeEvidence{}
	g.r.Evidence = ev
	red := green("SUCCESS")
	red.Runs[1].State = "FAILURE"
	g.f.SetChecks(12, red)
	for i := range 2 {
		id := rid(i + 1)
		g.reconcile(t, "3buqdlot", 2)
		g.runs.set(id, "Succeeded")
		g.log.end(id, "Succeeded", "agent_finished")
		g.reconcile(t, "3buqdlot", 1)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "ci_red" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if len(ev.posts) != 3 {
		t.Fatalf("posts %v, want one per fix run and one for the ending", ev.posts)
	}
	for _, p := range ev.posts {
		if !strings.HasPrefix(p, "3buqdlot ci_failure ") {
			t.Fatalf("post %q", p)
		}
	}
}

func TestAMergedPullRequestPostsItsChangedDirectories(t *testing.T) {
	for name, by := range map[string]string{"human merge": "Smana", "auto merge": "ogenki-agent-merger[bot]"} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			ev := &fakeEvidence{err: errors.New("broker down")} // never blocks the task
			g.r.Evidence = ev
			g.f.SetPullFiles(12, forge.FilePatch{Path: "internal/store/a.go"})
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: by, MergeCommitSHA: "m1"})
			g.reconcile(t, "3buqdlot", 1)
			if len(ev.posts) == 0 || ev.posts[0] != "3buqdlot changed_path internal/store" {
				t.Fatalf("posts %v", ev.posts)
			}
		})
	}
}

func TestNoteFailingChecksBoundsUntrustedNames(t *testing.T) {
	var sent []string
	r := &Reconciler{Evidence: sinkFunc(func(_ context.Context, items []string) error { sent = items; return nil })}
	tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa"}}
	names := []string{strings.Repeat("x", 300)}
	for i := range 60 {
		names = append(names, "job"+strings.Repeat("a", i%5)+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	r.noteFailingChecks(t.Context(), tk, names, nil)
	if len(sent) > 50 || len(sent) == 0 || slices.Contains(sent, names[0]) {
		t.Fatalf("sent %d names", len(sent))
	}
}

type sinkFunc func(ctx context.Context, items []string) error

func (f sinkFunc) TaskEvidence(ctx context.Context, _, _ string, e rooms.Evidence) error {
	return f(ctx, e.Items)
}

func TestEvidenceCallsAreBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond) // the 5 s bound is the child of this
	defer cancel()
	var buf bytes.Buffer
	r := &Reconciler{Evidence: sinkFunc(func(ctx context.Context, _ []string) error {
		<-ctx.Done()
		return fmt.Errorf("secret body: %w", ctx.Err())
	}),
		Log: slog.New(slog.NewTextHandler(&buf, nil))}
	tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa"}}
	r.noteFailingChecks(ctx, tk, []string{"lint"}, nil)
	if !strings.Contains(buf.String(), "outcome=timeout") || strings.Contains(buf.String(), "secret") {
		t.Fatalf("log %q", buf.String())
	}
}

func TestNoteMergedPullFilesErrorPostsNothing(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	ev := &fakeEvidence{}
	g.r.Evidence = ev
	g.f.FailPullFiles(12, errors.New("boom"))
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone || len(ev.posts) != 0 {
		t.Fatalf("%s %v", tk.Status.Phase, ev.posts)
	}
}

// A failing check's summary and the pull request number ride with its name; a summary the broker
// would not store (a control character) is left out, its name kept.
func TestNoteFailingChecksSendsSummariesAndThePullRequest(t *testing.T) {
	ev := &fakeEvidence{}
	r := &Reconciler{Evidence: ev}
	tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa", PullRequest: &v1alpha1.PullRequestRef{Number: 41}}}
	runs := []forge.Check{{Name: "tflint", Summary: "3 issues: unused variable"}, {Name: "test", Summary: "bad\u202esummary"}, {Name: "docs"}}
	r.noteFailingChecks(t.Context(), tk, []string{"tflint", "test", "docs"}, runs)
	if len(ev.sent) != 1 {
		t.Fatalf("sent %v", ev.sent)
	}
	e := ev.sent[0]
	if e.PR != 41 || len(e.Items) != 3 || len(e.Details) != 1 || e.Details["tflint"] != "3 issues: unused variable" {
		t.Fatalf("sent %+v", e)
	}
}

// I3: a failing run with no title has its summary read by id, at most maxSummaryReads of them;
// a run whose title the rollup gave is not read again.
func TestNoteFailingChecksReadsMissingSummariesBounded(t *testing.T) {
	ev := &fakeEvidence{}
	f := forgetest.NewFake()
	r := &Reconciler{Evidence: ev, Merger: f}
	tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa"}}
	var names []string
	runs := []forge.Check{{ID: 1, Name: "titled", Summary: "from the title"}}
	names = append(names, "titled")
	for i := range 15 {
		id := int64(100 + i)
		name := fmt.Sprintf("job-%02d", i)
		f.SetCheckRunSummary(id, "summary of "+name)
		runs = append(runs, forge.Check{ID: id, Name: name})
		names = append(names, name)
	}
	r.noteFailingChecks(t.Context(), tk, names, runs)
	if reads := f.CheckRunSummaryReads(); len(reads) != maxSummaryReads || slices.Contains(reads, 1) {
		t.Fatalf("reads %v", reads)
	}
	d := ev.sent[0].Details
	if d["titled"] != "from the title" || d["job-00"] != "summary of job-00" || len(d) != 1+maxSummaryReads || len(ev.sent[0].Items) != 16 {
		t.Fatalf("details %v", d)
	}
	// No merger: names only, no panic.
	ev2 := &fakeEvidence{}
	(&Reconciler{Evidence: ev2}).noteFailingChecks(t.Context(), tk, []string{"job-00"}, runs)
	if len(ev2.sent) != 1 || len(ev2.sent[0].Details) != 0 {
		t.Fatalf("sent %+v", ev2.sent)
	}
}

// slowSummaries blocks each CheckRunSummary until its context ends, counting the calls.
type slowSummaries struct {
	*forgetest.Fake
	calls int
}

func (s *slowSummaries) CheckRunSummary(ctx context.Context, _ int64) (string, error) {
	s.calls++
	<-ctx.Done()
	return "", ctx.Err()
}

// N2: every summary read of one post shares one deadline: once it passes, no further read starts,
// so a slow GitHub holds a fixCI reconcile for at most that deadline, not one per run.
func TestNoteFailingChecksSummaryReadsShareOneDeadline(t *testing.T) {
	ev := &fakeEvidence{}
	m := &slowSummaries{Fake: forgetest.NewFake()}
	r := &Reconciler{Evidence: ev, Merger: m}
	tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{RoomRef: "k2m4p6qa"}}
	var names []string
	var runs []forge.Check
	for i := range 5 {
		name := fmt.Sprintf("job-%d", i)
		names = append(names, name)
		runs = append(runs, forge.Check{ID: int64(10 + i), Name: name})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	r.noteFailingChecks(ctx, tk, names, runs)
	if m.calls != 1 || time.Since(start) > 2*time.Second {
		t.Fatalf("%d reads in %v, want one under the shared deadline", m.calls, time.Since(start))
	}
}

func appendChecksResultEvent(t *testing.T, log *fakeLog, room, runID string, res envelope.ChecksResult) {
	t.Helper()
	raw, err := json.Marshal(envelope.MessagePayload{
		Kind:         envelope.KindChecksResult,
		ChecksResult: &res,
		Delivery:     envelope.DeliveryNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	log.evs = append(log.evs, envelope.Event{
		RoomID:  room,
		Seq:     int64(len(log.evs) + 1),
		Origin:  envelope.OriginClient,
		Type:    envelope.Message,
		RunID:   runID,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + runID, Role: "implementer"},
		Payload: raw,
	})
}

func appendScreenshotEvent(t *testing.T, log *fakeLog, room, runID, pageURL string) {
	t.Helper()
	raw, err := json.Marshal(envelope.ScreenshotPayload{
		Run:     runID,
		N:       1,
		Source:  "browser",
		PageURL: pageURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	log.evs = append(log.evs, envelope.Event{
		RoomID:  room,
		Seq:     int64(len(log.evs) + 1),
		Origin:  envelope.OriginClient,
		Type:    envelope.Screenshot,
		RunID:   runID,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + runID, Role: "implementer"},
		Payload: raw,
	})
}

func TestSyncPREvidencePostsEditsAndSkipsUnchanged(t *testing.T) {
	head1 := strings.Repeat("a", 40)
	head2 := strings.Repeat("b", 40)
	tree := strings.Repeat("1", 40)
	decl := strings.Repeat("2", 40)

	f := forgetest.NewFake()
	// A forged marker by another login must be ignored.
	f.SetComments(42, forge.Comment{
		ID:     7,
		Author: "attacker",
		Body:   "forged\n<!-- agent-factory pr-evidence task=3buqdlot generation=0 -->",
	})
	log := &fakeLog{}
	m := &fakeMetrics{}
	cfg := &config.Config{
		FactoryLogin:    "ogenki-agent-factory[bot]",
		RoomsURL:        "https://rooms.example",
		Repositories:    []config.Repository{{Name: "Smana/cloud-native-ref"}},
		HarnessProfiles: map[string]config.HarnessProfile{"checked": {Checks: new(true)}},
	}

	r := &Reconciler{
		Forge:   f,
		Rooms:   log,
		Metrics: m,
	}
	declares(&rig{r: r}, "Smana/cloud-native-ref")
	tk := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot"},
		Spec: v1alpha1.TaskSpec{
			Repository: "Smana/cloud-native-ref",
			DataClass:  "public",
		},
		Status: v1alpha1.TaskStatus{
			Phase:   v1alpha1.PhaseAwaitingCI,
			RoomRef: "3buqdlot",
			Profile: &v1alpha1.ProfileStatus{Name: "checked", Checks: true},
			PullRequest: &v1alpha1.PullRequestRef{
				Number:  42,
				URL:     "https://github.com/Smana/cloud-native-ref/pull/42",
				HeadSHA: head1,
			},
			Runs: []v1alpha1.RunRecord{{ID: "k3m5q7ra", Role: "implementer", StartSeq: 0}},
		},
	}

	// Seed checks_result for head1 + a screenshot.
	appendChecksResultEvent(t, log, "3buqdlot", "k3m5q7ra", envelope.ChecksResult{
		Head:        head1,
		Tree:        tree,
		Declaration: decl,
		Round:       1,
		Seconds:     12.4,
		Steps: []envelope.ChecksStep{
			{Name: "lint", Result: "pass", Seconds: 12.4, CI: "ci / lint"},
		},
	})
	appendScreenshotEvent(t, log, "3buqdlot", "k3m5q7ra", "http://127.0.0.1:3000/home")

	// 1. Initial sync posts one factory-owned comment and records its URL for facts.
	r.syncPREvidence(t.Context(), cfg, tk)
	cs, _ := f.AllComments(t.Context(), 42)
	if len(cs) != 2 {
		t.Fatalf("comments = %d, want 2 (forged + factory)", len(cs))
	}
	var factoryComment forge.Comment
	for _, c := range cs {
		if c.Author == cfg.FactoryLogin {
			factoryComment = c
		}
	}
	if factoryComment.ID == 0 || !strings.Contains(factoryComment.Body, "### Evidence for aaaaaaa") ||
		!strings.Contains(factoryComment.Body, "| lint | pass | 12 s | ci / lint |") ||
		!strings.Contains(factoryComment.Body, "Screenshots: 1 by run `k3m5q7ra`, in the room: https://rooms.example/r/3buqdlot#screenshots-k3m5q7ra") ||
		!strings.Contains(factoryComment.Body, "http:⁄⁄127.0.0.1:3000/home") {
		t.Fatalf("unexpected factory comment: %+v", factoryComment)
	}
	facts := r.factsForCtx(t.Context(), cfg, tk)
	wantURL := fmt.Sprintf("https://github.com/Smana/cloud-native-ref/pull/42#issuecomment-%d", factoryComment.ID)
	if facts.PR == nil || facts.PR.EvidenceComment != wantURL {
		t.Fatalf("facts.PR.EvidenceComment = %q, want %q", facts.PR.EvidenceComment, wantURL)
	}

	// 2. Re-syncing unchanged input makes no edit.
	r.syncPREvidence(t.Context(), cfg, tk)
	cs, _ = f.AllComments(t.Context(), 42)
	for _, c := range cs {
		if c.ID == factoryComment.ID && c.Edited {
			t.Fatal("unchanged sync unexpectedly edited the comment")
		}
	}

	// 3. After a cache reset (restart), sync finds the existing comment, makes no edit, and counts unchanged.
	r.prEvidence.forget(tk.Name)
	r.syncPREvidence(t.Context(), cfg, tk)
	cs, _ = f.AllComments(t.Context(), 42)
	for _, c := range cs {
		if c.ID == factoryComment.ID && c.Edited {
			t.Fatal("post-restart unchanged sync unexpectedly edited the comment")
		}
	}

	// 4. A new checks_result on the same head edits the existing comment in place.
	appendChecksResultEvent(t, log, "3buqdlot", "k3m5q7ra", envelope.ChecksResult{
		Head:        head1,
		Tree:        tree,
		Declaration: decl,
		Round:       2,
		Seconds:     20.0,
		Steps: []envelope.ChecksStep{
			{Name: "lint", Result: "pass", Seconds: 10.0, CI: "ci / lint"},
			{Name: "test", Result: "pass", Seconds: 10.0, CI: "ci / test"},
		},
	})
	r.syncPREvidence(t.Context(), cfg, tk)
	cs, _ = f.AllComments(t.Context(), 42)
	if len(cs) != 2 {
		t.Fatalf("comments after update = %d, want 2", len(cs))
	}
	for _, c := range cs {
		if c.ID == factoryComment.ID {
			if !c.Edited || !strings.Contains(c.Body, "| test | pass | 10 s | ci / test |") {
				t.Fatalf("expected edited comment with round 2, got %+v", c)
			}
		}
	}

	// 5. Moving the PR head without a matching checks_result edits the comment as stale.
	tk.Status.PullRequest.HeadSHA = head2
	r.syncPREvidence(t.Context(), cfg, tk)
	cs, _ = f.AllComments(t.Context(), 42)
	for _, c := range cs {
		if c.ID == factoryComment.ID {
			if !strings.Contains(c.Body, "### Evidence for bbbbbbb") ||
				!strings.Contains(c.Body, "the pull request head moved after the implementer's checks") {
				t.Fatalf("expected stale comment for head2, got %+v", c)
			}
		}
		if c.ID == 7 && c.Edited {
			t.Fatal("forged comment by attacker was edited")
		}
	}

	wantMetrics := []string{"pr_evidence posted", "pr_evidence unchanged", "pr_evidence updated", "pr_evidence stale"}
	if !slices.Equal(m.recorded, wantMetrics) {
		t.Fatalf("metrics = %v, want %v", m.recorded, wantMetrics)
	}
}
