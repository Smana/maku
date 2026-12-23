// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/grant"
)

// Whatever two policies declare and whatever state they are in, nothing merges past a live policy
// whose guarded path the diff changes without a grant. A policy that refuses the diff itself does not
// govern it, so it guards nothing there.
func TestNoArmPassesAnUngrantedGuard(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed: a failure replays
	coin := func() bool { return rnd.IntN(2) == 0 }
	rare := func() bool { return rnd.IntN(4) == 0 }
	pick := func(of ...string) string { return of[rnd.IntN(len(of))] }
	arms, guarded := 0, 0
	for i, start := 0, time.Now(); i < 3000 && time.Since(start) < time.Second; i++ {
		in := selectInputs()
		if coin() {
			in.Files = changed("old prose", "new prose")
		}
		in.Checks.Runs = append(in.Checks.Runs, forge.Check{Name: "green", State: "SUCCESS", App: forge.ActionsApp, Conclusion: "SUCCESS"},
			forge.Check{Name: "red", State: "FAILURE", App: forge.ActionsApp, Conclusion: "FAILURE"})
		if rare() {
			in.Task.Spec.Template, in.Task.Status.Verdict, in.Verifiers = "solo", "", nil
		}
		if rare() {
			in.ArmedToday = in.Cfg.Repositories[0].Merge.PerDay()
		}
		in.PausedByClass, in.ArmedByClass, in.GrantsByClass = map[string]bool{}, map[string]int{}, map[string]GrantRead{}
		classes := map[string]config.Class{}
		for _, name := range []string{"one", "two"} {
			cl := config.Class{Live: !rare(), AllowedFiles: []string{pick(`^.+\.md$`, `^.+\.md$`, `^docs/.+$`)},
				MaxModifiedLines: rnd.IntN(4), MaxPerDay: rnd.IntN(3)}
			cl.Shadow = !cl.Live
			if coin() {
				cl.DiffShape = "links-only"
			}
			if coin() {
				cl.HoldoutChecks = []string{pick("green", "pending", "pending", "red")}
			}
			if rare() {
				cl.Requires = []string{"tests"}
			}
			if rare() {
				cl.ProtectedFiles = []string{pick(`^website/`, `^docs/`)}
			}
			if coin() {
				cl.RequiresApproval = []config.ApprovalLeaf{{ChangedFiles: []string{pick(`^website/`, `^docs/`)}}}
			}
			classes[name] = cl
			in.PausedByClass[name], in.ArmedByClass[name] = rare(), rnd.IntN(3)
			if rare() {
				g := activeGrant()
				g.Repository, g.Class, g.Files = in.Task.Spec.Repository, name, []string{`.+`}
				in.GrantsByClass[name] = GrantRead{Read: true, List: []grant.Grant{g}, PolicyHash: grantPolicy, At: now}
			}
		}
		in.Cfg.Repositories[0].Classes = classes
		d := DecideArm(in)
		if d.Verdict != "arm" {
			continue
		}
		arms++
		for name, cl := range classes {
			if _, reason, wait := declared(cl, in, decision.Rows{}); !cl.Live || (reason != "" && !wait) {
				continue
			}
			if len(cl.Requires) > 0 {
				t.Fatalf("case %d: armed under %s past %s, whose stage has no record\npolicies %+v", i, d.Matched, name, classes)
			}
			if !asksApproval(in, approvalPaths(cl)) {
				continue
			}
			guarded++
			if _, ok := grantFor(in, name, approvalPaths(cl)); !ok {
				t.Fatalf("case %d: armed under %s past %s, whose guarded path has no grant\npolicies %+v\nconsidered=%s", i, d.Matched, name, classes, d.Rows.Considered)
			}
		}
	}
	if arms == 0 || guarded == 0 {
		t.Fatalf("%d arms, %d with a guard and a grant: the cases prove nothing", arms, guarded)
	}
}
