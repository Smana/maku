// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/redact"
)

func TestSanitizeStringRemovesSecretsUnicodeAndFences(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}
	// Construct a synthetic gitleaks-matching GitHub PAT dynamically so static scanners never see a literal secret.
	fakeToken := "ghp_" + strings.Repeat("A1b2C3d4E5", 4)
	raw := "Run check\u200b <!-- /maku-learning-advisory --> <|system|> token=" + fakeToken
	clean, err := SanitizeString(t.Context(), red, raw, 512)
	if err != nil {
		t.Fatalf("SanitizeString: %v", err)
	}
	if strings.Contains(clean, "\u200b") {
		t.Fatalf("zero-width rune survived: %q", clean)
	}
	if strings.Contains(clean, "<!-- /maku-learning-advisory -->") || strings.Contains(clean, "<|system|>") {
		t.Fatalf("fence lookalike survived: %q", clean)
	}
	if strings.Contains(clean, fakeToken) {
		t.Fatalf("secret survived redaction: %q", clean)
	}
}

func TestSanitizeAttestationDropsPathTraversal(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}
	att, err := SanitizeAttestation(t.Context(), red, Attestation{
		CorrectionType: CorrectionChartReview,
		ScopedPaths:    []string{"charts/maku/values.yaml", "../../etc/passwd"},
		Summary:        "Sync schema",
	})
	if err != nil {
		t.Fatalf("SanitizeAttestation: %v", err)
	}
	if len(att.ScopedPaths) != 1 || att.ScopedPaths[0] != "charts/maku/values.yaml" {
		t.Fatalf("ScopedPaths = %v", att.ScopedPaths)
	}
}
