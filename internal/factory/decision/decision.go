// SPDX-License-Identifier: Apache-2.0

// Package decision is the merge gate's per-decision record (human path AM8): the values each
// declared row read, so a backtest can replay a cap and the evidence count what the gate refused that a human
// merged unchanged.
package decision

import (
	"fmt"
	"strconv"
	"time"
)

// Rows are the declared rows' readings. A string row is "ok", "n/a" (the class declares none),
// the row's refusal reason, or "" when a refusal before it left it unread. Files and Lines are
// GitHub's counts of the diff, read only when Counted (the decision read the diff); MaxFiles and
// MaxLines are the class's caps (0 = none). Reviewer is the reviewer run's served models joined
// with "+", "none" without a reviewer run. Paused and Capped are what the breaker and the day's
// count said, read only when Gated (the decision got past the declared rows to read them).
type Rows struct {
	Files, MaxFiles, Lines, MaxLines      int
	Counted                               bool
	Shape, Holdout, Oracle, Age, Evidence string
	Paused, Capped, Gated                 bool
	Reviewer                              string
	// Policy and Dual are merge policy stage 3's dual evaluation: the first 12 hex digits of the
	// repository policy's hash ("" when none was read) and whether its decision agreed with this
	// one. Dual is "" with dual evaluation off, and then neither prints, unless repository
	// authority (stage 4) decided on Policy: it then prints alone.
	Policy, Dual string
	// Grant is the saved approval grant that let the decision arm inside its class's
	// requiresApproval subset, as "<id>:<version>" (merge policy stage 5, MP12); "" when none did,
	// and then it does not print.
	Grant string
	// Generation is the MergePolicy generation the decision was made under (0: the policy comes
	// from the file, and then nothing prints). It prints as policygen=<n>, not policy=, which
	// already carries the policy's hash.
	Generation int64
	// RepoGeneration and Resolved are a bound class's (B12, B13): the Repository generation that
	// holds the binding (its mode and parameters), and the first 12 hex digits of the resolved
	// class's hash. 0 and "" print nothing.
	RepoGeneration int64
	Resolved       string
	// Clean and Minimum are promotion progress for a shadow comment, not fields of the hidden record.
	// Clean includes this pull request when a maintainer merges it unchanged.
	Clean, Minimum int
	// Considered is each candidate policy that did not hold on the diff, "<policy>:<reason>"
	// joined with "," (MR1); "" when none, and then it does not print.
	Considered string
	// Signal is what judged the meaning of a decision that held (correctness signals CS1):
	// "<signal>:ok" or "none". It is "" on a refusal, and then it does not print, so a refusal's
	// record is unchanged.
	Signal string
	// Proof is the rendered proof's row: "ok" or its refusal reason, and "" for a class that
	// declares none or a refusal before it, when it does not print, so every other record is
	// unchanged. ProofDetail is the same reading in words, for the comment: it is no field of the
	// hidden record.
	Proof, ProofDetail string
	// Reuse is "<approved head, 12 hex>:same_files" or ":ci_fix" when a bound maintainer approval
	// carried to a descendant head; "" otherwise, and then it does not print.
	Reuse string
	// At is when the decision was made: a comment kept up to date holds several. Zero prints nothing.
	At time.Time
	// Change is the fingerprint of the change an audit asked about (forge.Fingerprint, correctness
	// signals CS4), so that a rebase is told from a change; "" when it could not be read, and for every
	// other decision, and then it does not print.
	Change string
}

// Marker is the hidden one-line record appended to the decision's comment. It is a line of its
// own beside the comment's event marker (ruling R-m11), and class= lets the evidence filter by
// class (R-I9). An unread field prints "-" (R-m7): an empty string, and the counts of a diff not
// read, so a replay never reads a count of 0 that nobody took. Every field is one token.
// The dual and grant fields, considered= (MR1), signal= and proof= sit before reviewer, which the evidence reads last.
func Marker(head, class, verdict, reason string, r Rows) string {
	dual := ""
	switch {
	case r.Dual != "":
		dual = fmt.Sprintf(" policy=%s dual=%s", dash(r.Policy), r.Dual)
	case r.Policy != "": // repository authority (stage 4): the policy decided, nothing compared
		dual = " policy=" + r.Policy
	}
	if r.Grant != "" {
		dual += " grant=" + r.Grant
	}
	if r.Generation > 0 {
		dual += " policygen=" + strconv.FormatInt(r.Generation, 10)
	}
	if r.RepoGeneration > 0 {
		dual += " repogen=" + strconv.FormatInt(r.RepoGeneration, 10)
	}
	if r.Resolved != "" {
		dual += " resolved=" + r.Resolved
	}
	if r.Considered != "" {
		dual += " considered=" + r.Considered
	}
	if r.Signal != "" {
		dual += " signal=" + r.Signal
	}
	if r.Proof != "" {
		dual += " proof=" + r.Proof
	}
	if r.Reuse != "" {
		dual += " reuse=" + r.Reuse
	}
	if !r.At.IsZero() {
		dual += " at=" + r.At.UTC().Format(time.RFC3339)
	}
	if r.Change != "" {
		dual += " change=" + r.Change
	}
	return fmt.Sprintf("<!-- agent-factory-decision head=%s class=%s decision=%s:%s files=%s/%d lines=%s/%d shape=%s holdout=%s oracle=%s age=%s evidence=%s paused=%s capped=%s%s reviewer=%s -->",
		dash(head), dash(class), dash(verdict), dash(reason), count(r.Files, r.Counted), r.MaxFiles, count(r.Lines, r.Counted), r.MaxLines,
		dash(r.Shape), dash(r.Holdout), dash(r.Oracle), dash(r.Age), dash(r.Evidence), flag(r.Paused, r.Gated), flag(r.Capped, r.Gated), dual, dash(r.Reviewer))
}

// dash is s, or "-" for an unread value.
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// count is n, or "-" for a count not read.
func count(n int, read bool) string {
	if !read {
		return "-"
	}
	return strconv.Itoa(n)
}

// flag is b, or "-" for a flag not read.
func flag(b, read bool) string {
	if !read {
		return "-"
	}
	return strconv.FormatBool(b)
}
