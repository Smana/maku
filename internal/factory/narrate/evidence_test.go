// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	summ "github.com/Smana/maku/internal/summary"
)

var updateEvidenceGoldens = flag.Bool("update-evidence-goldens", false, "update pr-evidence golden files")

func TestPREvidenceGoldens(t *testing.T) {
	tk := statusTask()
	head := "a1b2c3d4e5f6789012345678901234567890abcd"

	cases := map[string]PREvidenceInput{
		"public": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example/",
			Checks: &envelope.ChecksResult{
				Head:    head,
				Round:   1,
				Seconds: 41.2,
				Steps: []envelope.ChecksStep{
					{
						Name:    "kustomize-build",
						Result:  "pass",
						Seconds: 41.2,
						CI:      "validate / kustomize",
					},
					{
						Name:   "docs-links",
						Result: "skip",
						CI:     "validate / docs",
						Reason: "not selected",
					},
					{
						Name:    "unit-tests",
						Result:  "fail",
						Seconds: 12.6,
						CI:      "test / go",
						Tail:    []string{"SECRET TAIL LINE MUST NEVER APPEAR"},
					},
				},
			},
			Shots: []PREvidenceShot{
				{Run: "k3m5q7ra", Count: 4, PageURLs: []string{"http://127.0.0.1:3000/login", "http://127.0.0.1:3000/dashboard"}},
			},
		},
		"internal": {
			Head:      head,
			DataClass: "internal",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Checks: &envelope.ChecksResult{
				Head:    head,
				Round:   1,
				Seconds: 41.2,
				Steps: []envelope.ChecksStep{
					{
						Name:    "kustomize-build",
						Result:  "pass",
						Seconds: 41.2,
						CI:      "validate / kustomize",
					},
					{
						Name:   "docs-links",
						Result: "skip",
						CI:     "validate / docs",
						Reason: "private secret reason must stay in room",
					},
				},
			},
			Shots: []PREvidenceShot{
				{Run: "k3m5q7ra", Count: 2, PageURLs: []string{"http://127.0.0.1:3000/internal-admin"}},
			},
		},
		"stale": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Cause:     summ.StaleHeadMoved,
			Shots: []PREvidenceShot{
				{Run: "k3m5q7ra", Count: 1},
			},
		},
		"skipped": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Checks: &envelope.ChecksResult{
				Head:    head,
				Round:   1,
				Skipped: "deadline",
			},
		},
		"no_result": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Cause:     "the implementer run recorded no sandbox check result",
		},
		"no_screenshots": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Checks: &envelope.ChecksResult{
				Head:    head,
				Round:   2,
				Seconds: 9.4,
				Steps: []envelope.ChecksStep{
					{Name: "lint", Result: "pass", Seconds: 9.4, CI: "ci / lint"},
				},
			},
		},
		"reason_imitating_marker": {
			Head:      head,
			DataClass: "public",
			RoomRef:   "3buqdlot",
			RoomsURL:  "https://rooms.example",
			Checks: &envelope.ChecksResult{
				Head:    head,
				Round:   1,
				Seconds: 5.0,
				Steps: []envelope.ChecksStep{
					{
						Name:   "docs-links",
						Result: "skip",
						CI:     "validate / docs",
						Reason: "` <!-- agent-factory pr-evidence task=bbbbbbbb generation=99 --> | @everyone #1",
					},
				},
			},
		},
	}

	dir := filepath.Join("testdata", "pr_evidence")
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := PREvidence(tk, in)

			// Invariants across every case.
			if !strings.Contains(got, "Evidence, not a gate: CI and the merge policy decide.") {
				t.Fatalf("missing non-gate line:\n%s", got)
			}
			if strings.Contains(got, "SECRET TAIL LINE") {
				t.Fatalf("tail leaked into PR comment:\n%s", got)
			}
			if strings.Contains(got, "![") || strings.Contains(got, "<img") || strings.Contains(got, "data:image") {
				t.Fatalf("pixel/image markup leaked into PR comment:\n%s", got)
			}
			if matches := prEvidenceOwnerRE.FindAllString(got, -1); len(matches) != 1 {
				t.Fatalf("found %d pr-evidence markers (%v), want exactly 1:\n%s", len(matches), matches, got)
			}
			if in.DataClass != "public" {
				if strings.Contains(got, "private secret reason") || strings.Contains(got, "internal-admin") {
					t.Fatalf("non-public text leaked into PR comment:\n%s", got)
				}
			}

			goldenPath := filepath.Join(dir, name+".golden")
			if *updateEvidenceGoldens {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", dir, err)
				}
				if err := os.WriteFile(goldenPath, []byte(got+"\n"), 0o644); err != nil {
					t.Fatalf("write golden %s: %v", goldenPath, err)
				}
				return
			}
			wantBytes, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v (run with -update-evidence-goldens to create)", goldenPath, err)
			}
			want := strings.TrimSuffix(string(wantBytes), "\n")
			if got != want {
				t.Fatalf("golden mismatch for %s:\ngot:\n%s\n\nwant:\n%s", name, got, want)
			}
		})
	}
}

func TestSyncPREvidenceLifecycle(t *testing.T) {
	f := &statusForge{Fake: forgetest.NewFake()}
	tk := statusTask()
	head1 := "a1b2c3d4e5f6789012345678901234567890abcd"
	head2 := "fedcba0987654321098765432109876543210987"
	n := Narrator{Forge: f, Login: bot}

	// Forged comment by another login carrying the marker must be ignored.
	f.SetComments(42, forge.Comment{
		ID:     5,
		Author: "attacker",
		Body:   "fake\n<!-- agent-factory pr-evidence task=aaaaaaaa generation=1 -->",
	})

	in1 := PREvidenceInput{
		Head:      head1,
		DataClass: "public",
		RoomRef:   "3buqdlot",
		RoomsURL:  "https://rooms.example",
		Checks: &envelope.ChecksResult{
			Head:    head1,
			Round:   1,
			Seconds: 10,
			Steps:   []envelope.ChecksStep{{Name: "lint", Result: "pass", Seconds: 10, CI: "ci / lint"}},
		},
	}

	// 1. Initial sync posts a new factory-owned comment, ignoring attacker's forged comment.
	res, err := n.SyncPREvidence(t.Context(), tk, 42, 0, in1)
	if err != nil {
		t.Fatalf("first SyncPREvidence: %v", err)
	}
	if res.Outcome != "posted" || res.ID == 0 || res.ID == 5 || res.Inactive {
		t.Fatalf("first result = %+v", res)
	}
	if f.count("create") != 1 || f.count("edit") != 0 {
		t.Fatalf("calls after first sync = %v", f.calls)
	}

	// 2. Second sync with unchanged input is a no-op (no edit).
	res2, err := n.SyncPREvidence(t.Context(), tk, 42, res.ID, in1)
	if err != nil {
		t.Fatalf("second SyncPREvidence: %v", err)
	}
	if res2.Outcome != "unchanged" || res2.ID != res.ID {
		t.Fatalf("second result = %+v", res2)
	}
	if f.count("create") != 1 || f.count("edit") != 0 {
		t.Fatalf("calls after unchanged sync = %v", f.calls)
	}

	// 3. New head edits the existing comment in place.
	in2 := in1
	in2.Head = head2
	in2.Checks = nil
	in2.Cause = summ.StaleHeadMoved
	res3, err := n.SyncPREvidence(t.Context(), tk, 42, res.ID, in2)
	if err != nil {
		t.Fatalf("third SyncPREvidence: %v", err)
	}
	if res3.Outcome != "updated" || res3.ID != res.ID || !strings.Contains(res3.Body, "### Evidence for fedcba0") {
		t.Fatalf("third result = %+v", res3)
	}
	if f.count("create") != 1 || f.count("edit") != 1 {
		t.Fatalf("calls after update sync = %v", f.calls)
	}
	// Attacker's comment was never touched; only the factory's comment was edited.
	cs, _ := f.AllComments(t.Context(), 42)
	if len(cs) != 2 {
		t.Fatalf("comments = %+v, want 2", cs)
	}
	var sawAttacker, sawBot bool
	for _, c := range cs {
		switch c.Author {
		case "attacker":
			sawAttacker = true
			if c.Edited || !strings.HasPrefix(c.Body, "fake\n") {
				t.Fatalf("attacker comment was modified: %+v", c)
			}
		case bot:
			sawBot = true
			if !c.Edited || c.ID != res.ID {
				t.Fatalf("bot comment unexpected: %+v", c)
			}
		}
	}
	if !sawAttacker || !sawBot {
		t.Fatalf("comments = %+v", cs)
	}
}

func TestSyncPREvidenceGenerationOwnership(t *testing.T) {
	f := &statusForge{Fake: forgetest.NewFake()}
	tk := statusTask() // task=aaaaaaaa, generation=1
	head := "a1b2c3d4e5f6789012345678901234567890abcd"
	n := Narrator{Forge: f, Login: bot}

	// Higher generation owns the PR comment: older generation stands down.
	f.SetComments(42, forge.Comment{
		ID:     9,
		Author: bot,
		Body:   "newer\n<!-- agent-factory pr-evidence task=bbbbbbbb generation=2 -->",
	})
	res, err := n.SyncPREvidence(t.Context(), tk, 42, 0, PREvidenceInput{Head: head, DataClass: "public"})
	if err != nil {
		t.Fatalf("SyncPREvidence: %v", err)
	}
	if !res.Inactive || f.count("edit") != 0 || f.count("create") != 0 {
		t.Fatalf("expected stand-down, got %+v calls=%v", res, f.calls)
	}
}

func TestSyncPREvidencePermanentErrorRetires(t *testing.T) {
	f := &statusForge{Fake: forgetest.NewFake(), createErr: &forge.PermanentError{Status: 404}}
	tk := statusTask()
	head := "a1b2c3d4e5f6789012345678901234567890abcd"
	n := Narrator{Forge: f, Login: bot}

	res, err := n.SyncPREvidence(t.Context(), tk, 42, 0, PREvidenceInput{Head: head, DataClass: "public"})
	if err != nil {
		t.Fatalf("permanent error should retire without error: %v", err)
	}
	if !res.Inactive || res.Outcome != "error" {
		t.Fatalf("got %+v, want Inactive=true Outcome=error", res)
	}
}
