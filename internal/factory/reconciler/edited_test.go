// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

const accepted = "\n\n## Acceptance check\n- tests pass"

// edit is issue 13 of the test project as by left it, ago before now.
func edit(body, by string, ago time.Duration) forge.Issue {
	return forge.Issue{Number: 13, State: "OPEN", Title: "A change", Body: body, LastEditedAt: now.Add(-ago), EditedBy: by}
}

// PJ15: an issue edited after its project was started runs with its new text when whoever edited it may start tasks
// there. Otherwise a maintainer reads it first.
func TestAnIssueEditedSinceItsStart(t *testing.T) {
	const asks, body = "Escalated issue_edited", "Use the other queue." + accepted
	for name, tc := range map[string]struct {
		issue forge.Issue
		want  string // where its task stands
		text  string // what the text it has says
	}{
		"by someone who may start tasks":          {edit(body, "Smana", time.Minute), "Implementing", "the other queue"},
		"by someone who may not":                  {edit(body, "someone", time.Minute), asks, "tests pass"},
		"by an account GitHub no longer names":    {edit(body, "", time.Minute), asks, "tests pass"},
		"with no word of when it was":             {edit(body, "Smana", 2*time.Hour), asks, "tests pass"},
		"and it says no longer when it is done":   {edit("Use the other queue.", "Smana", time.Minute), "Escalated needs_author", "the other queue"},
		"and put back as it was, by someone else": {edit("## Acceptance check\n- tests pass", "someone", time.Minute), "Implementing", "tests pass"},
		"and it now comes after another issue": {edit(body+"\n<!-- maku depends-on: #12 -->", "Smana", time.Minute),
			"Triaged waiting_dependency: #12 open", "the other queue"},
		"its title by someone who may not": {func() forge.Issue {
			i := edit(body, "Smana", time.Minute)
			i.Title, i.TitleEditedAt, i.TitleEditedBy = "Another change", now.Add(-2*time.Minute), "someone"
			return i
		}(), asks, "tests pass"},
	} {
		t.Run(name, func(t *testing.T) {
			g := projectRig(t, started(member(12), member(13)))
			c := g.r.Cfg.Current()
			c.Caps.ConcurrentRuns, c.Loops = 0, map[string]config.Loop{"default": {Ask: new(true)}}
			if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_run_slot" {
				t.Fatalf("%s", stands(got))
			}
			g.f.SetIssue(tc.issue)
			c.Caps.ConcurrentRuns = 1
			got := g.reconcile(t, projectTask(13), 4)
			if stands(got) != tc.want || !strings.Contains(got.Spec.Text, tc.text) || len(g.runs.specs) != len(got.Status.Runs) {
				t.Fatalf("%s, %d runs, text %q\nwant %s, with %q", stands(got), len(g.runs.specs), got.Spec.Text, tc.want, tc.text)
			}
			if got.Status.Phase == v1alpha1.PhaseImplementing && got.Spec.Source.ContentSHA256 != forge.SnapshotSHA256(tc.issue) {
				t.Errorf("the brief names another text's hash: %s", got.Spec.Source.ContentSHA256)
			}
		})
	}
}

// The question is about one text. A retry runs that one, and a later edit asks again.
func TestARetryTakesTheEditedText(t *testing.T) {
	asked := func(t *testing.T) *rig {
		t.Helper()
		g := projectRig(t, started(member(13)))
		g.f.SetIssue(edit("Use the other queue."+accepted, "someone", time.Minute))
		if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 {
			t.Fatalf("%s, %d runs", stands(got), len(g.runs.specs))
		}
		if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Escalated issue_edited" {
			t.Fatalf("with no answer: %s", stands(got))
		}
		g.f.SetComments(13, retryBy(77, "Smana", 0))
		return g
	}
	g := asked(t)
	got := g.reconcile(t, projectTask(13), 6)
	if got.Status.Phase != v1alpha1.PhaseImplementing || !strings.Contains(got.Spec.Text, "the other queue") {
		t.Fatalf("%s, text %q", stands(got), got.Spec.Text)
	}

	g = asked(t)
	g.f.SetIssue(edit("Use no queue."+accepted, "someone", time.Second))
	got = g.reconcile(t, projectTask(13), 6)
	if stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 || strings.Contains(got.Spec.Text, "queue") {
		t.Fatalf("edited again: %s, %d runs, text %q", stands(got), len(g.runs.specs), got.Spec.Text)
	}
}

// Reverting an unprivileged edit clears EditedText on retry: re-applying that same edit before a run starts must ask
// again rather than reusing the stale hash.
func TestRevertedEditClearsEditedText(t *testing.T) {
	g := projectRig(t, started(member(13)))
	h2 := edit("Use the other queue."+accepted, "someone", time.Minute)
	g.f.SetIssue(h2)
	got := g.reconcile(t, projectTask(13), 3)
	if stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 || got.Status.EditedText == "" {
		t.Fatalf("initial edit: %s, %d runs, edited %q", stands(got), len(g.runs.specs), got.Status.EditedText)
	}

	// Revert to the original H1 and retry, held before the first run so len(Runs) stays 0.
	g.f.SetIssue(edit("## Acceptance check\n- tests pass", "someone", 30*time.Second))
	g.f.SetComments(13, retryBy(77, "Smana", 0))
	g.log.noRoom = true
	got = g.reconcile(t, projectTask(13), 3)
	if stands(got) != "Queued waiting_room_log" || len(g.runs.specs) != 0 || got.Status.EditedText != "" {
		t.Fatalf("after revert and retry: %s, %d runs, edited %q", stands(got), len(g.runs.specs), got.Status.EditedText)
	}

	// Re-applying H2 while still at len(Runs) == 0 must escalate again, not accept unapproved H2.
	g.f.SetIssue(edit("Use the other queue."+accepted, "someone", time.Second))
	g.log.noRoom = false
	got = g.reconcile(t, projectTask(13), 6)
	if stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 || strings.Contains(got.Spec.Text, "queue") {
		t.Fatalf("re-applied edit: %s, %d runs, text %q", stands(got), len(g.runs.specs), got.Spec.Text)
	}
}

// A task that somebody started by hand keeps the text it was labelled with, and one that ran keeps the text it began on.
func TestWhoseTextStays(t *testing.T) {
	g := projectRig(t, started(member(13)))
	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.Project = nil })
	g.f.SetIssue(edit("Use the other queue."+accepted, "Smana", time.Minute))
	if got := g.reconcile(t, projectTask(13), 4); got.Status.Phase != v1alpha1.PhaseImplementing || strings.Contains(got.Spec.Text, "queue") {
		t.Fatalf("by hand: %s, text %q", stands(got), got.Spec.Text)
	}

	g = projectRig(t, started(member(13)))
	tk := g.reconcile(t, projectTask(13), 3)
	g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
	tk.Status.Runs[0].Phase = "Succeeded"
	tk.Status.Phase, tk.Status.NextTrigger = v1alpha1.PhaseQueued, "resume"
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	g.f.SetIssue(edit("Use the other queue."+accepted, "someone", time.Minute))
	if got := g.reconcile(t, projectTask(13), 1); len(got.Status.Runs) != 2 || strings.Contains(got.Spec.Text, "queue") {
		t.Fatalf("after a run: %s, %d runs, text %q", stands(got), len(got.Status.Runs), got.Spec.Text)
	}
}
