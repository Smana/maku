// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/grant"
)

// DecideArmUnder is DecideArm with the task's class read from a repository's policy rather than
// the central config (merge policy MP16): one evaluator, so a simulation or a dual evaluation
// cannot disagree with the gate on the same inputs. cl is the class as the policy resolves it; nil
// when the policy lacks the class, which arms nothing. approval is the class's requiresApproval
// subset: a class decision touching it asks a human in a live class and is recorded as
// would-require-approval in a shadow one (the owner's Q3), and no approval arms over a gate path.
func DecideArmUnder(in ArmInputs, cl *config.Class, approval []string) ArmDecision {
	cfg := in.Cfg
	rc := cfg.RepositoryFor(in.Task.Spec.Repository)
	if rc == nil {
		return notServedDecision(in)
	}
	if cl == nil {
		return withGatePath(decide(in, cfg, rc, config.Class{}, nil), in, rc, nil)
	}
	d := decide(in, cfg, rc, withShape(*cl, in.Task.Spec.PredictedClass), approval)
	return withGatePath(d, in, rc, cl.ProtectedFiles)
}

// asksApproval is whether the diff, once read, changes a path of the approval subset.
func asksApproval(in ArmInputs, approval []string) bool {
	return len(approval) > 0 && in.DiffRead && filefence.ProtectedFiles(config.Class{ProtectedFiles: approval}, in.Stats) != ""
}

// grantFor is the grant that covers what the approval subset caught (MP10): active, of the task's
// repository and class, bound to the policy decided under, unexpired at the lookup, every caught
// path matching one of its patterns and its diff shape, when it names one, holding. A lookup that
// failed is no grant: it never authorizes (MP13). Of several, the lowest id, so a decision replays.
func grantFor(in ArmInputs, class string, approval []string) (grant.Grant, bool) {
	gr := in.grantsOf(class)
	if !gr.Read {
		return grant.Grant{}, false
	}
	res := filefence.Compile(approval, false)
	var caught []string
	for _, p := range filefence.Paths(in.Stats) {
		if filefence.MatchesAny(res, p) {
			caught = append(caught, p)
		}
	}
	gs := slices.SortedFunc(slices.Values(gr.List), func(a, b grant.Grant) int { return strings.Compare(a.ID, b.ID) })
	for _, g := range gs {
		if g.Status != grant.StatusActive || !strings.EqualFold(g.Repository, in.Task.Spec.Repository) ||
			g.Class != class || !gr.At.Before(g.ExpiresAt) ||
			!g.BoundTo(gr.PolicyHash) || !g.Covers(caught) {
			continue
		}
		if reason, _ := diffShape(config.Class{DiffShape: g.DiffShape}, in); g.DiffShape != "" && reason != "" {
			continue
		}
		return g, true
	}
	return grant.Grant{}, false
}
