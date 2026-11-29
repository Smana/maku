// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func loadReplayFixtures(t *testing.T) []HoldoutTaskBundle {
	t.Helper()
	raw, err := os.ReadFile("testdata/replay_fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var out []HoldoutTaskBundle
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCorpusSplitIntegrityForwardOnlyAndHashSensitivity(t *testing.T) {
	fixtures := loadReplayFixtures(t)
	if len(fixtures) != 4 {
		t.Fatalf("expected 4 replay fixtures, got %d", len(fixtures))
	}

	// 1. Duplicate cluster hash is deterministic for the same cluster.
	m1 := DrawHoldoutMembership("Smana/maku", "clu_chart_schema", "salt-2026", 0.5)
	m2 := DrawHoldoutMembership("Smana/maku", "clu_chart_schema", "salt-2026", 0.5)
	if m1 != m2 {
		t.Fatal("holdout membership draw must be deterministic per duplicate cluster")
	}

	// 2. Duplicate cluster crossing split is refused.
	if err := ValidateSplitIntegrity([]string{"clu_a"}, []string{"clu_a"}, []string{"chart_verification"}, []string{"chart_verification"}, "chart_verification"); !errors.Is(err, ErrDuplicateSplitLeak) {
		t.Fatalf("want ErrDuplicateSplitLeak, got %v", err)
	}

	// 3. Failure kind missing from one side returns ErrNotEvaluableOffline.
	if err := ValidateSplitIntegrity([]string{"clu_a"}, []string{"clu_b"}, []string{"chart_verification"}, []string{"missing_test"}, "chart_verification"); !errors.Is(err, ErrNotEvaluableOffline) {
		t.Fatalf("want ErrNotEvaluableOffline, got %v", err)
	}

	// 4. Forward-only filtering excludes tasks older than or equal to candidate's newest evidence.
	cutoff := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	fwd := FilterForwardOnly(fixtures, cutoff)
	if len(fwd) != 2 || fwd[0].ID != "ho_diff_03" || fwd[1].ID != "ho_rev_04" {
		t.Fatalf("forward-only = %+v", fwd)
	}

	// 5. Synthetic/adversarial tasks alone cannot serve as promotion corpus.
	synOnly := []HoldoutTaskBundle{{ID: "syn_1", Synthetic: true}, {ID: "adv_1", Adversarial: true}}
	if err := ValidatePromotionCorpus(synOnly); !errors.Is(err, ErrSyntheticOnlyCorpus) {
		t.Fatalf("want ErrSyntheticOnlyCorpus, got %v", err)
	}

	// 6. Any post-registration mutation invalidates CorpusVersionHash.
	h1 := CorpusVersionHash("Smana/maku", fixtures)
	mutated := append([]HoldoutTaskBundle(nil), fixtures...)
	mutated[0].AcceptedRemediation = "tampered"
	h2 := CorpusVersionHash("Smana/maku", mutated)
	if h1 == h2 {
		t.Fatal("corpus mutation must change CorpusVersionHash")
	}
}
