// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"slices"
	"testing"
)

const headSHA = "1a2b3c4d5e6f00000000000000000000000000aa"

// The skill scan reads its status on the head it judges, never the pull request's moving head:
// the newest status of the context, with its creator (C2).
func TestCommitStatus(t *testing.T) {
	r := ghFake(t, map[string]string{
		"/repos/Smana/demo/commits/" + headSHA + "/statuses": `[
		  {"context":"ci","state":"success","creator":{"login":"github-actions[bot]"}},
		  {"context":"maku/skill-scan","state":"failure","description":"high","creator":{"login":"ogenki-agent-merger[bot]"}},
		  {"context":"maku/skill-scan","state":"pending","creator":{"login":"ogenki-agent-merger[bot]"}}
		]`,
	})
	got, found, err := r.g.CommitStatus(t.Context(), headSHA, "maku/skill-scan")
	if err != nil || !found {
		t.Fatalf("found %t err %v", found, err)
	}
	if want := (Status{Context: "maku/skill-scan", State: "failure", Creator: "ogenki-agent-merger[bot]", Description: "high"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, found, err := r.g.CommitStatus(t.Context(), headSHA, "absent"); err != nil || found {
		t.Fatalf("an absent context: found %t err %v", found, err)
	}
	if _, _, err := r.g.CommitStatus(t.Context(), "main", "maku/skill-scan"); err == nil {
		t.Fatal("a ref that is not a commit id is refused")
	}
}

// CompareFiles lists what head changes since its merge base with base, at that head, whether or
// not base moved on since (a diverged branch is the usual pull request).
func TestCompareFiles(t *testing.T) {
	r := ghFake(t, nil) // the rig's compare route serves main...headSHA
	got, err := r.g.CompareFiles(t.Context(), "main", headSHA)
	if err != nil {
		t.Fatal(err)
	}
	want := []FilePatch{{Path: ".agents/skills/a/SKILL.md", Status: "added"}, {Path: "b.md", Previous: "a.md", Status: "renamed"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := r.g.CompareFiles(t.Context(), "main", "abc"); err == nil {
		t.Fatal("a head that is not a commit id is refused")
	}
}

func TestCompareFilesPastAPageIsTooLarge(t *testing.T) {
	r := ghFake(t, nil) // the rig's default compare: GitHub's cap of 300 files
	if _, err := r.g.CompareFiles(t.Context(), "mid", "2a2b3c4d5e6f00000000000000000000000000aa"); !errors.Is(err, ErrDiffTooLarge) {
		t.Fatalf("err %v, want ErrDiffTooLarge", err)
	}
}

func TestAbsentHasNoCommitStatus(t *testing.T) {
	if _, _, err := (Absent{}).CommitStatus(t.Context(), headSHA, "maku/skill-scan"); !errors.Is(err, ErrNoMerger) {
		t.Fatalf("err %v", err)
	}
}
