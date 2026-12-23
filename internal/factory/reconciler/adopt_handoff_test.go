// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// failAge turns the release-age status red: a hand-off the author's next push can clear.
func (g *rig) failAge() { g.setStatus(30, ageCheck, "FAILURE", bot) }

// An adopted update handed off again on a new head is published with that head's decision record,
// though the task has no run to tell the two hand-offs apart.
func TestAnAdoptedHandOffOnANewHeadIsPublishedWithItsRecord(t *testing.T) {
	g := adoptRig(t)
	published := func(head string) {
		t.Helper()
		all := strings.Join(g.f.Comments(30), "\n")
		for _, want := range []string{
			"event=human-release_age_red-0 head=" + head + " -->",
			"<!-- agent-factory-decision head=" + head + " class=deps-patch decision=human:release_age_red ",
		} {
			if !strings.Contains(all, want) {
				t.Fatalf("not published: %q in\n%s", want, all)
			}
		}
	}
	g.failAge()
	g.reconcile(t, adoptTask, 1)
	published(adoptHead)
	g.cleanHead(newHead)
	g.failAge()
	if tk := g.reconcile(t, adoptTask, 1); tk.Status.Phase != v1alpha1.PhaseAwaitingCI {
		t.Fatalf("no return: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
	g.reconcile(t, adoptTask, 1)
	published(newHead)
}

// At the upgrade, a hand-off posted under the old key stays silent on its head, when the task is
// waiting and when the same head is decided once more.
func TestAHandOffFromBeforeTheUpgradeStaysSilent(t *testing.T) {
	first := adoptRig(t)
	first.failAge()
	first.reconcile(t, adoptTask, 1)
	posted := first.f.Comments(30)
	if len(posted) != 1 {
		t.Fatalf("%q", posted)
	}
	old := strings.Replace(posted[0], "event=human-release_age_red-0 head="+adoptHead, "event=human-release_age_red-0", 1)

	for name, phase := range map[string]string{"waiting": v1alpha1.PhaseAwaitingHuman, "decided again": v1alpha1.PhaseAwaitingCI} {
		t.Run(name, func(t *testing.T) {
			g := adoptRig(t)
			g.failAge()
			if err := g.f.Comment(t.Context(), 30, old); err != nil {
				t.Fatal(err)
			}
			tk := g.reconcile(t, adoptTask, 0)
			tk.Status.Phase, tk.Status.Narrated = phase, []string{"human-release_age_red-0"}
			if phase == v1alpha1.PhaseAwaitingHuman {
				tk.Status.Reason = "release_age_red"
			}
			if err := g.c.Status().Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			if tk = g.reconcile(t, adoptTask, 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || len(tk.Status.Outbox) != 0 {
				t.Fatalf("%s %s %+v", tk.Status.Phase, tk.Status.Reason, tk.Status.Outbox)
			}
			if got := g.f.Comments(30); len(got) != 1 {
				t.Fatalf("posted again: %q", got)
			}
		})
	}
}
