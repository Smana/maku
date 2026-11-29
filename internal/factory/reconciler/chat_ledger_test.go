// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/ledger"
)

// linkedDayRig is sponsoredDayRig with per-person caps on at $1 a day: the fixture's api task,
// linked through onBehalfOf to github:smana, is then a linked human's chat task.
func linkedDayRig(t *testing.T, objs ...*v1alpha1.Task) *rig {
	t.Helper()
	g := sponsoredDayRig(t, objs...)
	g.r.Cfg.Current().Budgets.PerPerson = config.PerPerson{Enabled: true, DailyUSD: 1}
	return g
}

// holdKeys reserves micro under another run id against the keys given.
func holdKeys(t *testing.T, g *rig, id string, mine ledger.Reservation) {
	t.Helper()
	if _, err := ledger.ReserveSponsored(t.Context(), g.c, "agent-system", now, id, mine, 1_000_000_000, 1_000_000_000, 1_000_000_000, false); err != nil {
		t.Fatal(err)
	}
}

// Chat v5 §2.4: a linked human's chat task stops at that human's own day before the chat
// principal's aggregate day is spent, and stops at the principal's aggregate day though the human
// has room; neither starts a run, and the ending names whose cap it was.
func TestReconciler_SponsoredChatTaskChargesHumanAndSponsor(t *testing.T) {
	for name, c := range map[string]struct {
		hold ledger.Reservation
		says string
	}{
		"the human's day is spent": {ledger.Reservation{Principal: "system:factory", Person: "github:smana", MaxMicroUSD: 400_000},
			"the person its next run is charged to is spent, `github:smana`"},
		"the principal's day is spent": {ledger.Reservation{Principal: "system:factory", Person: "github:bob", Sponsor: "system:slack-app", MaxMicroUSD: sponsoredDayMicro},
			"the principal its next run is charged to is spent, `system:slack-app`"},
	} {
		t.Run(name, func(t *testing.T) {
			g := linkedDayRig(t, issueTask("3buqdlot", 7, "Fix the dead link in docs/a.md."))
			holdKeys(t, g, "zzzzzzzz", c.hold)
			got := g.reconcile(t, "3buqdlot", 3)
			if len(g.runs.specs) != 0 || got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Reason != "budget-person" {
				t.Fatalf("%s %s, %d specs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
			}
			if say := strings.Join(g.f.Comments(7), "\n"); !strings.Contains(say, c.says) {
				t.Fatalf("narrated %q, want %q", say, c.says)
			}
		})
	}
}

// Chat v5 §2.4: a retried linked chat task is charged to its retrier as the person, and its chat
// principal's aggregate day still bounds it: a full principal day refuses the retry's run, and one
// that fits reserves the principal beside the retrier.
func TestReconciler_ARetriedChatTaskKeepsTheSponsorBreaker(t *testing.T) {
	retried := func() *v1alpha1.Task {
		tk := issueTask("3buqdlot", 7, "Fix the dead link in docs/a.md.")
		tk.Status.RetriedBy = "github:bob"
		return tk
	}
	t.Run("the principal's day is spent", func(t *testing.T) {
		g := linkedDayRig(t, retried())
		holdKeys(t, g, "zzzzzzzz", ledger.Reservation{Principal: "system:factory", Person: "github:carol", Sponsor: "system:slack-app", MaxMicroUSD: sponsoredDayMicro})
		got := g.reconcile(t, "3buqdlot", 3)
		if len(g.runs.specs) != 0 || got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Reason != "budget-person" {
			t.Fatalf("%s %s, %d specs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
		}
	})
	t.Run("a run that fits", func(t *testing.T) {
		g := linkedDayRig(t, retried())
		if got := g.reconcile(t, "3buqdlot", 3); got.Status.Phase != v1alpha1.PhaseImplementing {
			t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
		}
		for k, want := range map[string]int64{"github:bob": 666_666, "system:slack-app": 666_666, "github:smana": 0} {
			if used, err := ledger.DayUsed(t.Context(), g.c, "agent-system", k, now); err != nil || used != want {
				t.Fatalf("%s used %d, want %d, %v", k, used, want, err)
			}
		}
		for _, s := range g.runs.specs {
			if s.ChargedTo != "github:bob" || s.ChargedSponsor != "system:slack-app" {
				t.Fatalf("charged to %q, sponsor %q", s.ChargedTo, s.ChargedSponsor)
			}
		}
	})
}

// Chat v5 §2.4: a linked human's chat run that fits is one reservation charging the fleet, the human
// and the chat principal, and its claim names the human and the principal for the meter.
func TestReconciler_ALinkedChatRunReservesAllThreeKeys(t *testing.T) {
	g := linkedDayRig(t, issueTask("3buqdlot", 0, "Fix the dead link in docs/a.md."))
	if got := g.reconcile(t, "3buqdlot", 3); got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
	for _, k := range []string{"system:factory", "github:smana", "system:slack-app"} {
		if used, err := ledger.DayUsed(t.Context(), g.c, "agent-system", k, now); err != nil || used != 666_666 {
			t.Fatalf("%s used %d, %v", k, used, err)
		}
	}
	if len(g.runs.specs) != 1 {
		t.Fatalf("%d specs", len(g.runs.specs))
	}
	for _, s := range g.runs.specs {
		if s.ChargedTo != "github:smana" || s.ChargedSponsor != "system:slack-app" {
			t.Fatalf("charged to %q, sponsor %q", s.ChargedTo, s.ChargedSponsor)
		}
	}
}

// Chat v5 §2.4: a machine-only sponsored task (no onBehalfOf) keeps today's two keys with per-person
// caps on: its principal is the person, and there is no sponsor.
func TestReconciler_AMachineOnlySponsoredTaskKeepsTwoKeys(t *testing.T) {
	tk := issueTask("3buqdlot", 0, "Fix the dead link in docs/a.md.")
	g := linkedDayRig(t)
	sponsor(tk, 2_000_000)
	tk.Spec.Source.OnBehalfOf = ""
	if err := g.c.Create(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	if got := g.reconcile(t, "3buqdlot", 3); got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
	for k, want := range map[string]int64{"system:slack-app": 666_666, "github:smana": 0} {
		if used, err := ledger.DayUsed(t.Context(), g.c, "agent-system", k, now); err != nil || used != want {
			t.Fatalf("%s used %d, want %d, %v", k, used, want, err)
		}
	}
	for _, s := range g.runs.specs {
		if s.ChargedTo != "system:slack-app" || s.ChargedSponsor != "" {
			t.Fatalf("charged to %q, sponsor %q", s.ChargedTo, s.ChargedSponsor)
		}
	}
}
