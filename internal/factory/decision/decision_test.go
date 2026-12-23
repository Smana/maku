// SPDX-License-Identifier: Apache-2.0

package decision

import (
	"strings"
	"testing"
)

func TestTheMarkerIsOneLine(t *testing.T) {
	got := Marker("abc", "docs-links", "shadow", "shadow_would_arm", Rows{Files: 1, MaxFiles: 3, Lines: 2, MaxLines: 20, Counted: true, Gated: true,
		Shape: "ok", Holdout: "n/a", Oracle: "n/a", Age: "n/a", Evidence: "ok", Reviewer: "glm-5.3"})
	want := "<!-- agent-factory-decision head=abc class=docs-links decision=shadow:shadow_would_arm files=1/3 lines=2/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=glm-5.3 -->"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}

// Ruling R-m7: a refusal leaves its later rows unread, and the marker prints them as "-", so
// every field stays one token a tally can split on. Counts of a diff not read are unread too:
// the caps print, never a count of 0 nobody took.
func TestAnUnreadRowIsADash(t *testing.T) {
	got := Marker("abc", "", "human", "head_unreported", Rows{MaxFiles: 3, MaxLines: 20, Reviewer: "none"})
	want := "<!-- agent-factory-decision head=abc class=- decision=human:head_unreported files=-/3 lines=-/20 shape=- holdout=- oracle=- age=- evidence=- paused=- capped=- reviewer=none -->"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}

// A diff read with no change is a count of 0, not an unread one.
func TestACountedEmptyDiffIsZero(t *testing.T) {
	if got := Marker("abc", "c", "human", "r", Rows{Counted: true}); !strings.Contains(got, " files=0/0 lines=0/0 ") {
		t.Fatal(got)
	}
}

// A decision that stopped before the breaker and the day's count were read prints them unread,
// not as a false nobody took; once read, a true prints as one.
func TestUnreadPausedAndCappedAreDashes(t *testing.T) {
	if got := Marker("abc", "c", "human", "policy_pending", Rows{}); !strings.Contains(got, " paused=- capped=- ") {
		t.Fatal(got)
	}
	if got := Marker("abc", "c", "shadow", "shadow_would_arm", Rows{Gated: true, Paused: true}); !strings.Contains(got, " paused=true capped=false ") {
		t.Fatal(got)
	}
}

// Dual evaluation (merge policy stage 3) binds the decision to the repository policy it was
// compared with, and says whether the two agreed. Off, the marker is as it was.
func TestTheDualFieldsPrintOnlyWhenRead(t *testing.T) {
	if got := Marker("abc", "c", "human", "r", Rows{}); strings.Contains(got, "policy=") || strings.Contains(got, "dual=") {
		t.Fatal(got)
	}
	got := Marker("abc", "c", "human", "r", Rows{Reviewer: "none", Policy: "0123456789ab", Dual: "agree"})
	if !strings.HasSuffix(got, " policy=0123456789ab dual=agree reviewer=none -->") {
		t.Fatal(got)
	}
	if got := Marker("abc", "c", "human", "r", Rows{Dual: "no_policy"}); !strings.Contains(got, " policy=- dual=no_policy ") {
		t.Fatal(got)
	}
}

// Approval memory (merge policy stage 5) binds a decision a grant let arm to the grant's id and
// version. A decision no grant touched prints nothing new.
func TestTheGrantFieldPrintsOnlyWhenAGrantWasUsed(t *testing.T) {
	if got := Marker("abc", "c", "arm", "", Rows{Reviewer: "none"}); strings.Contains(got, "grant=") {
		t.Fatal(got)
	}
	got := Marker("abc", "c", "arm", "", Rows{Reviewer: "none", Policy: "0123456789ab", Dual: "agree", Grant: "g7:2"})
	if !strings.HasSuffix(got, " policy=0123456789ab dual=agree grant=g7:2 reviewer=none -->") {
		t.Fatal(got)
	}
}

// Repository authority (merge policy stage 4) binds the decision to the policy that made it,
// with nothing compared: policy= alone, before reviewer.
func TestThePolicyPrintsAloneUnderRepositoryAuthority(t *testing.T) {
	got := Marker("abc", "c", "arm", "", Rows{Reviewer: "none", Policy: "0123456789ab"})
	if !strings.HasSuffix(got, " capped=- policy=0123456789ab reviewer=none -->") || strings.Contains(got, "dual=") {
		t.Fatal(got)
	}
}

// B12, B13: a bound class's decision names the Repository generation and the resolved class's
// hash, after policygen= and before reviewer=; without them the marker is today's exactly.
func TestMarkerBindingFields(t *testing.T) {
	base := Rows{Reviewer: "glm-5.3", Generation: 4}
	plain := Marker("abc", "c", "shadow", "shadow_would_arm", base)
	if !strings.HasSuffix(plain, " capped=- policygen=4 reviewer=glm-5.3 -->") {
		t.Fatal(plain)
	}
	bound := base
	bound.RepoGeneration, bound.Resolved = 7, "0123456789ab"
	got := Marker("abc", "c", "shadow", "shadow_would_arm", bound)
	if !strings.HasSuffix(got, " policygen=4 repogen=7 resolved=0123456789ab reviewer=glm-5.3 -->") {
		t.Fatal(got)
	}
	if strings.Replace(got, " repogen=7 resolved=0123456789ab", "", 1) != plain {
		t.Fatalf("the new fields change nothing else:\n%s\n%s", got, plain)
	}
}

// MR1: the candidates that did not hold print as considered=, before reviewer=, which the tally
// reads last; with none it does not print.
func TestMarkerConsidered(t *testing.T) {
	got := Marker("abc", "", "human", "no_policy_matched", Rows{Reviewer: "none", Considered: "docs:file_not_allowed,alert-rules:patch_too_large"})
	if !strings.HasSuffix(got, " capped=- considered=docs:file_not_allowed,alert-rules:patch_too_large reviewer=none -->") {
		t.Fatal(got)
	}
	if got := Marker("abc", "c", "arm", "armed", Rows{}); strings.Contains(got, "considered=") {
		t.Fatal(got)
	}
}

// Correctness signals CS1, W11: a decision that held records what judged its meaning, before
// reviewer= (which the tally reads last); a refusal prints no signal=, so its record is unchanged.
func TestTheMarkerNamesTheSignal(t *testing.T) {
	r := Rows{Counted: true, Files: 1, MaxFiles: 5, Lines: 4, MaxLines: 20, Gated: true, Reviewer: "none", Considered: "docs:class_mismatch"}
	without := Marker("abc", "docs-links", "arm", "armed", r)
	r.Signal = "links-only:ok"
	with := Marker("abc", "docs-links", "arm", "armed", r)
	if !strings.Contains(with, " considered=docs:class_mismatch signal=links-only:ok reviewer=none -->") {
		t.Fatalf("signal= not between considered= and reviewer=: %s", with)
	}
	if strings.Replace(with, " signal=links-only:ok", "", 1) != without {
		t.Fatalf("only signal= may differ\n%s\n%s", with, without)
	}
	if strings.Contains(without, "signal=") {
		t.Fatalf("an empty signal prints: %s", without)
	}
}

func TestTheMarkerNamesApprovalReuseOnlyWhenSet(t *testing.T) {
	base := Rows{Counted: true, Files: 1, MaxFiles: 0, Lines: 4, MaxLines: 0, Reviewer: "glm-5.3"}
	without := Marker("bbb", "review", "arm", "maintainer_approved", base)
	if strings.Contains(without, "reuse=") {
		t.Fatalf("empty reuse printed: %s", without)
	}
	withReuse := base
	withReuse.Reuse = "0123456789ab:same_files"
	got := Marker("bbb", "review", "arm", "maintainer_approved", withReuse)
	if !strings.HasSuffix(got, " reuse=0123456789ab:same_files reviewer=glm-5.3 -->") {
		t.Fatalf("reuse= not before reviewer=: %s", got)
	}
	if strings.Replace(got, " reuse=0123456789ab:same_files", "", 1) != without {
		t.Fatalf("only reuse= may differ:\n%s\n%s", got, without)
	}
}

// The proof's row sits between signal= and reviewer=, and a record without one is unchanged. Its
// words are for the comment only.
func TestTheMarkerNamesTheProofOnlyWhenRead(t *testing.T) {
	r := Rows{Signal: "semver-patch:ok", ProofDetail: "rendered manifests: 3 objects changed"}
	without := Marker("h", "deps-patch", "arm", "", r)
	r.Proof = "ok"
	with := Marker("h", "deps-patch", "arm", "", r)
	if !strings.Contains(with, " signal=semver-patch:ok proof=ok reviewer=") {
		t.Fatalf("proof= not between signal= and reviewer=: %s", with)
	}
	if strings.Replace(with, " proof=ok", "", 1) != without || strings.Contains(with, "objects") {
		t.Fatalf("only proof= may differ\n%s\n%s", with, without)
	}
}
