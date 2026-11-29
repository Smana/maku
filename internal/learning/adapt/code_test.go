// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"strings"
	"testing"
)

func TestGenerateCodeBundleGatingAndGuards(t *testing.T) {
	base := strings.Repeat("a", 40)
	policy := "sha256:" + strings.Repeat("1", 64)
	allow := []string{"images/maku-harness/**"}

	good := CodeRequest{
		ID: "cand-code-01", Repository: "Smana/maku", DataClass: "public",
		ScopeKey: "Smana/maku|harness|implementer", BaseCommit: base,
		ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
		AllowHarnessCode: true,
		Reproducer:       ReproducerRef{Path: "images/maku-harness/tests/test_learning.py", TestName: "test_retry_timeout"},
		SourceLessonIDs:  []string{"les_harness_1"},
		Summary:          "Fix transient retry timeout handling",
		Files: []FileChange{
			{Path: "images/maku-harness/learning_retry.py", Content: "def retry_delay(n):\n    return min(2 ** n, 30)\n"},
		},
	}

	// Q2 ruling: refused unless allowHarnessCode is explicitly true.
	disabled := good
	disabled.AllowHarnessCode = false
	if _, err := GenerateCodeBundle(disabled, allow); !errors.Is(err, ErrHarnessCodeNotEnabled) {
		t.Fatalf("allowHarnessCode=false: got %v, want ErrHarnessCodeNotEnabled", err)
	}

	// Valid code adaptation succeeds.
	b, err := GenerateCodeBundle(good, allow)
	if err != nil || b.ContentSHA == "" {
		t.Fatalf("valid GenerateCodeBundle: (%+v, %v)", b, err)
	}

	// Runner config & fixture tampering refused.
	for _, p := range []string{"images/maku-harness/Dockerfile", "images/maku-harness/conftest.py", "images/maku-harness/fixtures/accept.json"} {
		bad := good
		bad.Files = []FileChange{{Path: p, Content: "x"}}
		if _, err := GenerateCodeBundle(bad, allow); !errors.Is(err, ErrTestRunnerTampered) {
			t.Fatalf("path %s: got %v, want ErrTestRunnerTampered", p, err)
		}
	}
}
