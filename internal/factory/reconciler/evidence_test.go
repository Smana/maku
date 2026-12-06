// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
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
