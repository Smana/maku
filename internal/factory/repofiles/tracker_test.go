// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/repopath"
)

func TestTrackerValidInvalidFallbackAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	type gaugeCall struct {
		repo, file string
		invalid    bool
	}
	var gauges []gaugeCall
	var fallbacks []string
	var changes int

	tr := &Tracker{
		Now:    func() time.Time { return now },
		Redact: func(s string) string { return strings.ReplaceAll(s, "SECRET", "[REDACTED]") },
		OnInvalidGauge: func(_ context.Context, repo, file string, invalid bool) {
			gauges = append(gauges, gaugeCall{repo: repo, file: file, invalid: invalid})
		},
		OnFallback: func(_ context.Context, file string) {
			fallbacks = append(fallbacks, file)
		},
		OnChange: func() { changes++ },
	}

	sha1 := strings.Repeat("a", 40)
	commit1 := strings.Repeat("b", 40)
	tr.RecordValid(t.Context(), "Smana/maku", FileChecks, ChecksPath, sha1, commit1)

	if got := tr.LastValidChecksCommit("smana/maku"); got != commit1 {
		t.Fatalf("LastValidChecksCommit = %q, want %q", got, commit1)
	}
	if len(tr.Invalid("Smana/maku")) != 0 {
		t.Fatalf("unexpected invalid entries: %+v", tr.Invalid("Smana/maku"))
	}
	if changes != 1 {
		t.Fatalf("changes = %d, want 1", changes)
	}

	// Recording the exact same valid revision again does not trigger an extra status write.
	tr.RecordValid(t.Context(), "Smana/maku", FileChecks, ChecksPath, sha1, commit1)
	if changes != 1 {
		t.Fatalf("changes after identical valid read = %d, want 1", changes)
	}

	// File becomes invalid: lastValid stays, invalid recorded & redacted, fallback counted.
	tr.RecordInvalid(t.Context(), "Smana/maku", FileChecks, ChecksPath, "bad token SECRET here", true)
	if got := tr.LastValidChecksCommit("Smana/maku"); got != commit1 {
		t.Fatalf("LastValidChecksCommit after invalid = %q, want %q", got, commit1)
	}
	inv := tr.Invalid("Smana/maku")
	if len(inv) != 1 || inv[0].Path != ChecksPath || inv[0].Message != "bad token [REDACTED] here" {
		t.Fatalf("Invalid = %+v, want redacted message", inv)
	}
	if len(fallbacks) != 1 || fallbacks[0] != FileChecks {
		t.Fatalf("fallbacks = %v, want [checks]", fallbacks)
	}
	if last := gauges[len(gauges)-1]; !last.invalid || last.file != FileChecks {
		t.Fatalf("last gauge = %+v, want invalid=true checks", last)
	}

	// Recovery clears invalid state and resets gauge to false.
	sha2 := strings.Repeat("c", 40)
	commit2 := strings.Repeat("d", 40)
	tr.RecordValid(t.Context(), "Smana/maku", FileChecks, ChecksPath, sha2, commit2)
	if len(tr.Invalid("Smana/maku")) != 0 {
		t.Fatalf("Invalid after recovery = %+v, want empty", tr.Invalid("Smana/maku"))
	}
	if last := gauges[len(gauges)-1]; last.invalid || last.file != FileChecks {
		t.Fatalf("last gauge after recovery = %+v, want invalid=false checks", last)
	}
}

func TestTrackerSeedAbsentAndCap(t *testing.T) {
	tr := &Tracker{}
	sha := strings.Repeat("1", 40)
	tr.Seed("Smana/maku", []LastValid{
		{Path: repopath.OldFile, BlobSHA: sha, ReadAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)},
	})
	if lv, ok := tr.LastValid("smana/maku", repopath.OldFile); !ok || lv.BlobSHA != sha {
		t.Fatalf("LastValid after Seed = (%+v, %v), want sha %s", lv, ok, sha)
	}

	// Absent fence clears lastValid so a restart won't re-own a disowned repo.
	tr.RecordAbsent(t.Context(), "Smana/maku", FileFence, repopath.OldFile)
	if _, ok := tr.LastValid("Smana/maku", repopath.OldFile); ok {
		t.Fatalf("expected fence lastValid cleared on RecordAbsent")
	}

	// Absent checks file clears lastValid so deleting .github/agent-checks.yaml turns runsChecks off.
	var changed int
	tr.OnChange = func() { changed++ }
	tr.RecordValid(t.Context(), "Smana/maku", FileChecks, ChecksPath, sha, sha)
	changed = 0
	tr.RecordAbsent(t.Context(), "Smana/maku", FileChecks, ChecksPath)
	if _, ok := tr.LastValid("Smana/maku", ChecksPath); ok || tr.LastValidChecksCommit("Smana/maku") != "" {
		t.Fatalf("expected checks lastValid cleared on RecordAbsent")
	}
	if changed != 1 {
		t.Fatalf("changes = %d, want 1", changed)
	}

	// Cap at MaxLastValidEntries.
	for i := range MaxLastValidEntries + 10 {
		tr.RecordValid(t.Context(), "Smana/cap", FileSteering, fmt.Sprintf(".github/agent-factory/steering/c%03d.md", i), sha, "")
	}
	if got := len(tr.LastValidList("Smana/cap")); got != MaxLastValidEntries {
		t.Fatalf("len(LastValidList) = %d, want %d", got, MaxLastValidEntries)
	}

	tr.Forget("Smana/cap")
	if got := len(tr.LastValidList("Smana/cap")); got != 0 {
		t.Fatalf("len(LastValidList) after Forget = %d, want 0", got)
	}
}

func TestBlobSHA(t *testing.T) {
	// git hash-object -t blob /dev/null == e69de29bb2d1d6434b8b29ae775ad8c2e48c5391
	if got := BlobSHA(nil); got != "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391" {
		t.Fatalf("BlobSHA(nil) = %q, want empty git blob sha", got)
	}
}
