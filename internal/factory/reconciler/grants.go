// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/grant"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/rooms"
)

// GrantClient is the broker's grant routes as the gate reaches them (merge policy stage 5);
// *rooms.Client implements it. A lookup expires and suspends before it answers.
type GrantClient interface {
	LookupGrants(ctx context.Context, repository, class, policyHash string, maxLifetime time.Duration) ([]grant.Grant, []string, error)
	UseGrant(ctx context.Context, id string, version, pr int, head string) error
	DisableGrant(ctx context.Context, id string, pr int, reason string) error
}

// grantsOn is whether approval memory may read or move a grant: the switch on and the broker wired.
func (r *Reconciler) grantsOn(cfg *config.Config) bool {
	return cfg.PolicyManagement.Manages() && r.Grants != nil
}

// needsGrants is whether deciding in under the snapshot could consult a grant: a valid policy with
// a live class carrying a requiresApproval subset (the task's class, or any diff candidate when
// chosen by diff), the diff read. Nothing else is looked up.
func needsGrants(in ArmInputs, snap mergepolicy.Snapshot, ok bool) bool {
	if !ok || snap.Err != nil || !in.DiffRead {
		return false
	}
	cs := snapClasses(snap.Classes)
	if selectsOne(cs, in.Task) {
		r, has := snap.Classes[in.Task.Spec.PredictedClass]
		return has && len(r.Approval) > 0 && r.Class.Live
	}
	for _, name := range candidates(cs, in.Task) {
		if r := snap.Classes[name]; r.Class.Live && len(r.Approval) > 0 {
			return true
		}
	}
	return false
}

// needsGrantsUnder is needsGrants for the policy that decides: the repository's snapshot when it
// is authoritative, else the central class(es), live with a requiresApproval subset, the diff read.
func needsGrantsUnder(in ArmInputs, cfg *config.Config, p gatePolicy) bool {
	if p.on {
		return p.err == nil && needsGrants(in, p.snap, true)
	}
	if !in.DiffRead {
		return false
	}
	rc := cfg.RepositoryFor(in.Task.Spec.Repository)
	if rc == nil {
		return false
	}
	if selectsOne(rc.Classes, in.Task) {
		cl, ok := rc.Class(in.Task.Spec.PredictedClass)
		return ok && cl.Live && len(cl.RequiresApproval) > 0
	}
	for _, name := range candidates(rc.Classes, in.Task) {
		if cl := rc.Classes[name]; cl.Live && len(cl.RequiresApproval) > 0 {
			return true
		}
	}
	return false
}

// SnapshotHash is a repository policy's class as a grant binds to it (B13): its
// resolved hash, the requiresApproval leaves included as written, as config.ResolvedHash reads a central
// class's, so a class and its in-sync file hash alike and an edit to the subset suspends
// grants. A Resolved that keeps only the flattened subset hashes it as one leaf.
func SnapshotHash(res mergepolicy.Resolved) string {
	leaves := res.Approvals
	if len(leaves) == 0 && len(res.Approval) > 0 {
		leaves = []config.ApprovalLeaf{{ChangedFiles: res.Approval}}
	}
	v := *res.Class.DeepCopy()
	if len(v.RequiresApproval) == 0 && len(leaves) > 0 {
		v.RequiresApproval = make([]config.ApprovalLeaf, len(leaves))
		for j, l := range leaves {
			v.RequiresApproval[j] = config.ApprovalLeaf{ChangedFiles: slices.Clone(l.ChangedFiles)}
		}
	}
	return config.ResolvedHash(v)
}

// policyHash is the resolved hash of class as the gate judges it, which a record names and a grant
// binds to (B13, Q9): the repository policy's under its authority, else the central class's.
// False when no class decides: a policy that gives no authority, or a class not declared.
func (r *Reconciler) policyHash(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string) (string, bool) {
	if p.on {
		res, ok := p.snap.Classes[class]
		if p.err != nil || !ok {
			return "", false
		}
		return SnapshotHash(res), true
	}
	cl, ok := r.repo(cfg, t).Class(class)
	if !ok {
		return "", false
	}
	return config.ResolvedHash(cl), true
}

// grantRead looks class's grants up immediately before a decision, never from a cache
// (MP13): a failed lookup is a read that authorizes nothing. It records the active count and the
// events the broker made on the way.
func (r *Reconciler) grantRead(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, class, policyHash string) GrantRead {
	repository := strings.ToLower(t.Spec.Repository)
	gs, events, err := r.Grants.LookupGrants(ctx, repository, class, policyHash, cfg.MergeGuardrails.GrantLifetime())
	if err != nil {
		r.log().Warn("approval grants unread: none authorizes", "task.id", t.Name, "class", class, "err", err)
		return GrantRead{}
	}
	record(ctx, func(ctx context.Context) {
		r.Metrics.ApprovalGrantsActive(ctx, t.Spec.Repository, class, len(gs))
		for _, e := range events {
			r.Metrics.ApprovalGrantEvent(ctx, t.Spec.Repository, class, e)
		}
	})
	return GrantRead{Read: true, List: gs, PolicyHash: policyHash, At: r.Now()}
}

// readGrantsUnder populates in.Grants (single-class) or in.GrantsByClass (diff-chosen, MR1) for
// the policy in force, immediately before the decision.
func (r *Reconciler) readGrantsUnder(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, in *ArmInputs, p gatePolicy) {
	if p.on {
		if p.err != nil {
			return
		}
		r.readGrantsSnap(ctx, cfg, t, in, p.snap)
		return
	}
	rc := r.repo(cfg, t)
	if selectsOne(rc.Classes, t) {
		if hash, ok := r.policyHash(cfg, t, p, classOf(t)); ok {
			in.Grants = r.grantRead(ctx, cfg, t, t.Spec.PredictedClass, hash)
		}
		return
	}
	in.GrantsByClass = map[string]GrantRead{}
	for _, name := range candidates(rc.Classes, t) {
		if cl := rc.Classes[name]; cl.Live && len(cl.RequiresApproval) > 0 {
			in.GrantsByClass[name] = r.grantRead(ctx, cfg, t, name, config.ResolvedHash(cl))
		}
	}
}

// readGrantsSnap populates in.Grants or in.GrantsByClass from a repository policy snapshot.
func (r *Reconciler) readGrantsSnap(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, in *ArmInputs, snap mergepolicy.Snapshot) {
	cs := snapClasses(snap.Classes)
	if selectsOne(cs, t) {
		if res, ok := snap.Classes[t.Spec.PredictedClass]; ok && res.Class.Live && len(res.Approval) > 0 {
			in.Grants = r.grantRead(ctx, cfg, t, t.Spec.PredictedClass, SnapshotHash(res))
		}
		return
	}
	in.GrantsByClass = map[string]GrantRead{}
	for _, name := range candidates(cs, t) {
		if res := snap.Classes[name]; res.Class.Live && len(res.Approval) > 0 {
			in.GrantsByClass[name] = r.grantRead(ctx, cfg, t, name, SnapshotHash(res))
		}
	}
}

// grantRef splits a decision's grant, "<id>:<version>".
func grantRef(ref string) (id string, version int, ok bool) {
	id, v, ok := strings.Cut(ref, ":")
	version, err := strconv.Atoi(v)
	return id, version, ok && err == nil && grant.IDRE.MatchString(id) && version > 0
}

// grantHolds reads the grant a decision armed on again, immediately before the merge call
// (MP12, MP13): the same id at the same version, still active under the policy in force. A
// decision no grant armed holds; a lookup that fails, or a grant moved on, does not.
func (r *Reconciler) grantHolds(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, d ArmDecision) bool {
	if d.Rows.Grant == "" {
		return true
	}
	id, version, ok := grantRef(d.Rows.Grant)
	if !ok || !r.grantsOn(cfg) {
		return false
	}
	hash, ok := r.decidingHash(cfg, t)
	if !ok {
		return false
	}
	gr := r.grantRead(ctx, cfg, t, classOf(t), hash)
	return gr.Read && slices.ContainsFunc(gr.List, func(g grant.Grant) bool {
		return g.ID == id && g.Version == version && g.Status == grant.StatusActive && g.BoundTo(hash) && gr.At.Before(g.ExpiresAt)
	})
}

// grantUsed records a merge the grant authorized: on the task, for a revert to find, and with the
// broker. The merge happened, so a failed record is logged and the task goes on.
func (r *Reconciler) grantUsed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, ref *v1alpha1.PullRequestRef, d ArmDecision, head string) {
	if d.Rows.Grant == "" {
		return
	}
	ref.Grant = d.Rows.Grant
	id, version, ok := grantRef(d.Rows.Grant)
	if !ok || !r.grantsOn(cfg) {
		return
	}
	if err := r.Grants.UseGrant(ctx, id, version, ref.Number, head); err != nil {
		r.log().Error("record a grant's use", "task.id", t.Name, "grant", d.Rows.Grant, "err", err)
		return
	}
	class := classOf(t)
	record(ctx, func(ctx context.Context) {
		r.Metrics.ApprovalGrantEvent(ctx, t.Spec.Repository, class, grant.EventUsed)
	})
}

// disableGrant disables for good the grant a reverted merge was authorized under (saved grants:
// "disabled immediately when an auto-merge they authorize is reverted"). A grant already out of
// active is as good as disabled for this merge; any other failure is returned, so the revert's
// pass retries it.
func (r *Reconciler) disableGrant(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, why string) error {
	ref := t.Status.PullRequest
	if ref == nil || ref.Grant == "" {
		return nil
	}
	id, _, ok := grantRef(ref.Grant)
	if !ok {
		return nil
	}
	if !r.grantsOn(cfg) {
		r.log().Error("a grant's merge was reverted with approval memory off: disable it by hand", "task.id", t.Name, "grant", ref.Grant)
		return nil
	}
	switch err := r.Grants.DisableGrant(ctx, id, ref.Number, why); {
	case errors.Is(err, rooms.ErrGrantState):
		return nil
	case err != nil:
		return err
	}
	class := classOf(t)
	record(ctx, func(ctx context.Context) {
		r.Metrics.ApprovalGrantEvent(ctx, t.Spec.Repository, class, grant.EventDisabled)
	})
	return nil
}

// decidingHash is the hash a grant of t's decision is bound to, read again before the merge: the
// class that decided it (policyHash), a cut-over repository's authority snapshot's while it gives
// authority, else the central class's.
func (r *Reconciler) decidingHash(cfg *config.Config, t *v1alpha1.Task) (string, bool) {
	return r.policyHash(cfg, t, r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository), classOf(t))
}

// recordVersion writes into rows which version of class they were judged under (MS5): its resolved
// hash, and the generations of its MergePolicy and of the Repository that binds it (B12, D5). Under
// repository authority the class is the file's, so is its generation: that of the policy its binding
// resolved against (a last resolved one's included), none for a class the file defines itself.
func (r *Reconciler) recordVersion(cfg *config.Config, t *v1alpha1.Task, p gatePolicy, class string, rows *decision.Rows) {
	if class == "" {
		return
	}
	gen, repo, bound := cfg.ClassGenerations(t.Spec.Repository, class)
	if p.on {
		res, ok := p.snap.Classes[class]
		gen, bound = res.PolicyGeneration, ok && p.err == nil && res.PolicyGeneration > 0
		if !bound {
			gen = 0
		}
	}
	rows.Generation = gen
	if bound { // PR13: repogen= marks a decision of a bound class
		rows.RepoGeneration = repo
	}
	if h, ok := r.policyHash(cfg, t, p, class); ok {
		rows.Resolved = config.ShortHash(h)
	}
}
