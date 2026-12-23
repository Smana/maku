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
	// Report is the run's report. Nil is one that could not be read, which never passes.
	Report *renderproof.Report
	// Forks are the Actions jobs of the check that a fork's run reported, which count for nothing:
	// anyone can start one on the same commit, so it neither proves the update nor blocks it.
	Forks []int64 `json:",omitempty"`
	// Recorded is a replay's: the record's proof= in place of a read, since the artifact expires.
	// It says what the render showed under the policy of that day, whatever allow says now.
	Recorded string
}

// own is checks without the runs of forks.
func (p ProofRead) own(checks forge.Checks) forge.Checks {
	checks.Runs = slices.DeleteFunc(slices.Clone(checks.Runs), func(c forge.Check) bool { return slices.Contains(p.Forks, c.ID) })
	return checks
}

// origin holds the run to what the policy declares, on the pull request's own branch: "" or why not.
func (p ProofRead) origin(want *config.Proof, branch string) string {
	switch {
	case p.Check != want.Check || p.Path == "":
		return reasonProofUnreadable // read for another class, never read, or its job is gone
	case p.Path != want.Workflow || p.Event != "pull_request" || p.Branch != branch:
		return reasonProofRed
	}
	return ""
}

// refusal is why the run does not prove the change, "" when it does.
func (p ProofRead) refusal(want *config.Proof, branch string) string {
	if reason := p.origin(want, branch); reason != "" {
		return reason
	}
	if p.Report == nil {
		return reasonProofUnreadable
	}
	return renderproof.Judge(*p.Report, want.Allow).Reason
}

// proof holds a class's rendered proof to its declaration, in the order that names the cause a
// maintainer can act on: the check, by the holdouts' rule, the workflow behind it, the report, then
// what it reports.
func proof(cl config.Class, in ArmInputs) (string, bool) {
	p := cl.Proof
	if rec := in.Proof.Recorded; rec != "" {
		if rec == "ok" {
			return "", false
		}
		return rec, false
	}
	if red, wait := checksPassed([]string{p.Check}, in.Proof.own(in.Checks)); red {
		return reasonProofRed, false
	} else if wait {
		return reasonProofPending, true
	}
	for _, f := range in.Stats {
		if f.Path == p.Workflow || f.Previous == p.Workflow {
			return reasonProofRed, false // a change may not rewrite the check that judges it
		}
	}
	return in.Proof.refusal(p, in.PR.HeadRef), false
}

// proofDetail is what the report says, in words, "" when the verdict did not come from it.
func proofDetail(cl config.Class, in ArmInputs, reason string) string {
	if in.Proof.Report == nil || reason != "" && reason != renderproof.ReasonFields && reason != renderproof.ReasonUnseen {
		return ""
	}
	return renderproof.Judge(*in.Proof.Report, cl.Proof.Allow).Detail()
}

// proofClass is the class whose proof a task is decided on: only an adopted class declares one, and
// an adopted task is decided on its one class (selectsOne).
func (p gatePolicy) proofClass(rc *config.Repository, class string) *config.Proof {
	if p.on {
		return p.snap.Classes[class].Class.Proof
	}
	return gateOf(rc, class).Proof
}

// readProof reads p's proof on pr's head: the run behind each check of the name, forks' left out,
// then, once every one is green, each run's report until one refuses. A GitHub failure is an error,
// so the decision waits for a retry; a job that is gone, or an artifact that is missing, expired or
// not a report, is left unread, which hands the pull request off.
func (r *Reconciler) readProof(ctx context.Context, t *v1alpha1.Task, p *config.Proof, checks forge.Checks, pr forge.PR) (ProofRead, error) {
	out := ProofRead{Check: p.Check}
	posted := slices.Clone(checks.Runs)
	slices.SortStableFunc(posted, func(a, b forge.Check) int { return cmp.Compare(a.ID, b.ID) }) // oldest first
	var runs []forge.WorkflowRun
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
		runs = append(runs, run) // empty when the job is gone, and its report with it: unreadable
	}
	if red, wait := checksPassed([]string{p.Check}, out.own(checks)); red || wait {
		return out, nil // the checks decide: no report to read
	}
	for _, run := range runs {
		out.Path, out.Event, out.Branch, out.Report = run.Path, run.Event, run.Branch, nil
		if out.origin(p, pr.HeadRef) != "" {
			return out, nil // not the declared workflow: its artifact is not read
		}
		raw, err := r.merger(ctx).RunArtifact(ctx, run.ID, forge.ProofArtifact, proofFile)
		if err != nil && !errors.Is(err, forge.ErrArtifact) {
			return ProofRead{}, err
		}
		if err == nil {
			var rep renderproof.Report
			if rep, err = renderproof.Parse(raw, pr.HeadSHA); err == nil {
				out.Report = &rep
			}
		}
		if err != nil {
			r.log().Warn("the rendered proof is unreadable", "task.id", t.Name, "head", pr.HeadSHA, "run", run.ID, "err", err)
		}
		if out.refusal(p, pr.HeadRef) != "" {
			return out, nil
		}
	}
	return out, nil
}
