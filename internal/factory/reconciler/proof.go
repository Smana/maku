// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"errors"
	"slices"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/renderproof"
)

// proofFile is the report inside forge.ProofArtifact, as examples/proofs/rendered uploads it.
const proofFile = "proof.json"

// The reasons a proof refuses or waits with, beside renderproof's own two.
const (
	reasonProofPending    = "proof_pending"
	reasonProofRed        = "proof_red"
	reasonProofUnreadable = "proof_unreadable"
)

// ProofRead is what awaitingCI read of a rendered proof: the check it is of, and the run behind it.
// Several runs may report the check on one head, a pull request opened again for example: the run
// here is then the first that refuses, oldest first, or the newest when none does.
type ProofRead struct {
	Check string
	// Path, Event and Branch are the run's workflow file, what started it and its head branch.
	Path, Event, Branch string
	// Report is the run's report. Nil is one that could not be read, which never passes; Invalid is
	// one that was there and is no report of this head.
	Report  *renderproof.Report
	Invalid bool `json:",omitempty"`
	// Forks are the Actions jobs of the check that a fork's run reported, which count for nothing:
	// anyone can start one on the same commit, so it neither proves the update nor blocks it.
	Forks []int64 `json:",omitempty"`
	// Recorded is a replay's: the record's proof= in place of a read, since the artifact expires.
	// It says what the render showed under the policy of that day, whatever allow says now.
	Recorded string
	// Failed is a read that kept failing for as long as a check is waited for.
	Failed bool `json:",omitempty"`
}

// own is checks without the runs of forks.
func (p ProofRead) own(checks forge.Checks) forge.Checks {
	checks.Runs = slices.DeleteFunc(slices.Clone(checks.Runs), func(c forge.Check) bool { return slices.Contains(p.Forks, c.ID) })
	return checks
}

// proofCause is why a proof refuses: its reason, and that reason in fixed words for the comment, so
// that nothing GitHub or a report says is repeated there. The zero value refuses nothing.
type proofCause struct{ reason, detail string }

var (
	causeCheck    = proofCause{reasonProofRed, "the rendered proof's check did not succeed as a GitHub Actions job"}
	causeRewrite  = proofCause{reasonProofRed, "the pull request changes the workflow that proves it"}
	causeWorkflow = proofCause{reasonProofRed, "the rendered proof was reported by another workflow file than the policy names"}
	causeEvent    = proofCause{reasonProofRed, "the rendered proof was started by another event than pull_request"}
	causeBranch   = proofCause{reasonProofRed, "the rendered proof ran on another branch than the pull request's"}
	causeUnread   = proofCause{reasonProofUnreadable, "the rendered proof was not read for this policy"}
	causeGone     = proofCause{reasonProofUnreadable, "the rendered proof cannot be read: the job or its report is gone, no runner of this repository ran it, or its artifact cannot be opened"}
	causeFailed   = proofCause{reasonProofUnreadable, "the rendered proof cannot be read: GitHub did not answer the read; if this repeats, check that the merger App has the actions: read permission"}
	causeInvalid  = proofCause{reasonProofUnreadable, "the rendered proof cannot be read: its report is not valid for this commit"}
)

// origin holds the run to what the policy declares, on the pull request's own branch.
func (p ProofRead) origin(want *config.Proof, branch string) proofCause {
	switch {
	case p.Check != want.Check:
		return causeUnread // never read, or read for another class
	case p.Path == "":
		return causeGone
	case p.Path != want.Workflow:
		return causeWorkflow
	case p.Event != "pull_request":
		return causeEvent
	case p.Branch != branch:
		return causeBranch
	}
	return proofCause{}
}

// refusal is why the run does not prove the change. What its report shows is in the report's words,
// which renderproof makes inert.
func (p ProofRead) refusal(want *config.Proof, branch string) proofCause {
	if c := p.origin(want, branch); c.reason != "" {
		return c
	}
	switch {
	case p.Invalid:
		return causeInvalid
	case p.Report == nil:
		return causeGone
	}
	v := renderproof.Judge(*p.Report, want.Allow)
	return proofCause{v.Reason, v.Detail()}
}

// proof is the condition: a class's rendered proof holds, refuses or waits.
func proof(cl config.Class, in ArmInputs) (string, bool) {
	c, wait := judgeProof(cl.Proof, in)
	return c.reason, wait
}

// proofDetail is the same in words for the comment; "" while it waits, and on a replay.
func proofDetail(cl config.Class, in ArmInputs) string {
	c, _ := judgeProof(cl.Proof, in)
	return c.detail
}

// judgeProof holds a class's rendered proof to its declaration, in the order that names the cause a
// maintainer can act on: the check, by the holdouts' rule, the workflow behind it, the report, then
// what it reports.
func judgeProof(p *config.Proof, in ArmInputs) (proofCause, bool) {
	if rec := in.Proof.Recorded; rec != "" {
		if rec == "ok" {
			return proofCause{}, false
		}
		return proofCause{reason: rec}, false
	}
	if in.Proof.Failed { // nothing was read, the forks' runs included
		return causeFailed, false
	}
	if red, wait := checksPassed([]string{p.Check}, in.Proof.own(in.Checks)); red {
		return causeCheck, false
	} else if wait {
		return proofCause{reason: reasonProofPending}, true
	}
	for _, f := range in.Stats {
		if f.Path == p.Workflow || f.Previous == p.Workflow {
			return causeRewrite, false // a change may not rewrite the check that judges it
		}
	}
	return in.Proof.refusal(p, in.PR.HeadRef), false
}

// proofClass is the class whose proof a task is decided on: only an adopted class declares one, and
// an adopted task is decided on its one class (selectsOne).
func (p gatePolicy) proofClass(rc *config.Repository, class string) *config.Proof {
	if p.on {
		return p.snap.Classes[class].Class.Proof
	}
	return gateOf(rc, class).Proof
}

// proofWaitOver is whether a proof whose read fails has been retried as long as its check would be
// waited for: a shadow policy's half hour (MS6), else merge.awaitingCIFor.
func (r *Reconciler) proofWaitOver(cfg *config.Config, t *v1alpha1.Task, policy gatePolicy, shadowOver bool) bool {
	if shadowOver && !policy.class(r.repo(cfg, t), t.Spec.PredictedClass).Live {
		return true
	}
	b := r.repo(cfg, t).Merge.AwaitingCIBound()
	return b > 0 && t.Status.PhaseSince != nil && r.Now().Sub(t.Status.PhaseSince.Time) >= b
}

// readProof reads p's proof on pr's head: the run behind each check of the name, forks' left out,
// then, once every one is green, each run's report until one refuses. A GitHub failure is an error,
// so the decision waits for a retry; a job that is gone, or an artifact that is missing, expired or
// not a report, is left unread, which hands the pull request off.
func (r *Reconciler) readProof(ctx context.Context, t *v1alpha1.Task, p *config.Proof, checks forge.Checks, pr forge.PR) (ProofRead, error) {
	out := ProofRead{Check: p.Check}
	posted := slices.Clone(checks.Runs)
	slices.SortStableFunc(posted, func(a, b forge.Check) int { return cmp.Compare(a.ID, b.ID) }) // oldest first
	type jobRun struct {
		job int64
		run forge.WorkflowRun
		err error
	}
	var runs []jobRun
	for _, c := range posted {
		if c.Name != p.Check || c.App != forge.ActionsApp { // another App's check refuses by itself
			continue
		}
		run, err := r.merger(ctx).JobRun(ctx, c.ID)
		if errors.Is(err, forge.ErrForkRun) {
			out.Forks = append(out.Forks, c.ID)
			continue
		}
		if err != nil && !errors.Is(err, forge.ErrArtifact) {
			return ProofRead{}, err
		}
		runs = append(runs, jobRun{c.ID, run, err}) // no run when the job is gone, and its report with it
	}
	if red, wait := checksPassed([]string{p.Check}, out.own(checks)); red || wait {
		return out, nil // the checks decide: no report to read
	}
	read := map[int64]bool{} // the runs whose report held: two jobs of one run may have the name
	for _, j := range runs {
		if j.err == nil && read[j.run.ID] {
			continue
		}
		unread := func(err error) {
			r.log().Warn("the rendered proof is unreadable", "task.id", t.Name, "head", pr.HeadSHA, "job", j.job, "run", j.run.ID, "err", err)
		}
		out.Path, out.Event, out.Branch, out.Report, out.Invalid = j.run.Path, j.run.Event, j.run.Branch, nil, false
		if j.err != nil {
			unread(j.err)
		}
		if out.origin(p, pr.HeadRef).reason != "" {
			return out, nil // not the declared workflow: its artifact is not read
		}
		raw, err := r.merger(ctx).RunArtifact(ctx, j.run.ID, forge.ProofArtifact, proofFile)
		if err != nil && !errors.Is(err, forge.ErrArtifact) {
			return ProofRead{}, err
		}
		if err == nil {
			var rep renderproof.Report
			if rep, err = renderproof.Parse(raw, pr.HeadSHA); err == nil {
				out.Report = &rep
			}
			out.Invalid = err != nil
		}
		if err != nil {
			unread(err)
		}
		if out.refusal(p, pr.HeadRef).reason != "" {
			return out, nil
		}
		read[j.run.ID] = true
	}
	return out, nil
}
