// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
)

func TestFakeSubIssuesAndLinkedPRs(t *testing.T) {
	ctx := t.Context()
	f := NewFake()
	f.SetSubIssues(412, forge.SubIssue{Repository: "acme/platform", Number: 413, State: "open"})
	f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "merged"})
	f.SetBlockers("I_413", forge.Blocker{Repository: "acme/web", Number: 7, State: "open"})

	subs, err := f.SubIssues(ctx, 412)
	if err != nil || len(subs) != 1 || subs[0].Number != 413 {
		t.Fatalf("SubIssues = %+v, %v", subs, err)
	}
	if none, err := f.SubIssues(ctx, 999); err != nil || len(none) != 0 {
		t.Fatalf("an issue without sub-issues = %+v, %v", none, err)
	}
	prs, err := f.LinkedPullRequests(ctx, 413)
	if err != nil || len(prs) != 1 || prs[0].State != "merged" {
		t.Fatalf("LinkedPullRequests = %+v, %v", prs, err)
	}
	by, err := f.Blockers(ctx, []string{"I_413", "I_414"})
	if err != nil || len(by) != 1 || by["I_413"][0].Number != 7 {
		t.Fatalf("Blockers = %+v, %v", by, err)
	}
	if want := []string{"sub-issues 412", "sub-issues 999", "linked-prs 413", "blockers I_413 I_414"}; !slices.Equal(f.Calls(), want) {
		t.Fatalf("Calls = %q, want %q", f.Calls(), want)
	}

	down := errors.New("github is down")
	f.FailSubIssueLists(down)
	f.FailLinkedPRs(down)
	f.FailBlockers(down)
	f.FailLabeled(down)
	if _, err := f.SubIssues(ctx, 412); !errors.Is(err, down) {
		t.Fatalf("SubIssues err = %v", err)
	}
	if _, err := f.LinkedPullRequests(ctx, 413); !errors.Is(err, down) {
		t.Fatalf("LinkedPullRequests err = %v", err)
	}
	if _, err := f.Blockers(ctx, []string{"I_413"}); !errors.Is(err, down) {
		t.Fatalf("Blockers err = %v", err)
	}
	if _, err := f.Labeled(ctx, "maku/project"); !errors.Is(err, down) {
		t.Fatalf("Labeled err = %v", err)
	}
	f.FailLabeled(nil)
	if _, err := f.Labeled(ctx, "maku/project"); err != nil {
		t.Fatalf("a healed Labeled: %v", err)
	}
}

// IssueState carries the closing time of a closed issue, as the forge's does.
func TestFakeIssueStateCarriesClosedAt(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := NewFake()
	f.SetIssue(forge.Issue{Number: 412, State: "CLOSED", StateReason: "completed", ClosedAt: at})
	st, err := f.IssueState(t.Context(), 412)
	if err != nil || !st.Closed || !st.ClosedAt.Equal(at) {
		t.Fatalf("IssueState = %+v, %v", st, err)
	}
}
