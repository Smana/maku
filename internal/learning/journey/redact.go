// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/redact"
)

// Closed error sentinels for evidence sanitization (never echo payload text).
var (
	ErrRedactionFailed   = errors.New("journey: redaction_failed")
	ErrAttestationTooBig = errors.New("journey: attestation_too_large")
)

var fenceLookalikeRE = regexp.MustCompile(`(?i)<!--\s*/?\s*(?:maku-learning-advisory|agent-factory|system-instruction)[^>]*-->|<\|(?:system|assistant|user|im_start|im_end)\|>`)

// SanitizeString defuses hidden Unicode, bidi controls, HTML/prompt fence lookalikes, and scrubs
// secrets using redactor before any text enters an attestation or model call (A5, Task 2).
func SanitizeString(_ context.Context, red *redact.Redactor, raw string, maxBytes int) (string, error) {
	if raw == "" {
		return "", nil
	}
	clean, _ := sanitize.Text(raw)
	clean = fenceLookalikeRE.ReplaceAllString(clean, "[fence-removed]")
	if red != nil {
		clean, _ = red.String(clean)
	}
	clean = strings.TrimSpace(clean)
	if maxBytes > 0 && len(clean) > maxBytes {
		clean = strings.TrimSpace(clean[:maxBytes])
	}
	return clean, nil
}

// SanitizeAttestation redacts and defuses every free-text field in att before persistence or model
// invocation. Returns closed error codes only, never echoing input text.
func SanitizeAttestation(ctx context.Context, red *redact.Redactor, att Attestation) (Attestation, error) {
	var err error
	if att.Summary, err = SanitizeString(ctx, red, att.Summary, MaxSummaryBytes); err != nil {
		return Attestation{}, ErrRedactionFailed
	}
	if att.CheckName, err = SanitizeString(ctx, red, att.CheckName, 128); err != nil {
		return Attestation{}, ErrRedactionFailed
	}
	if att.SourcePR, err = SanitizeString(ctx, red, att.SourcePR, 128); err != nil {
		return Attestation{}, ErrRedactionFailed
	}
	if att.SourceCheckID, err = SanitizeString(ctx, red, att.SourceCheckID, 128); err != nil {
		return Attestation{}, ErrRedactionFailed
	}
	if len(att.ScopedPaths) > MaxScopedPaths {
		att.ScopedPaths = att.ScopedPaths[:MaxScopedPaths]
	}
	cleanPaths := make([]string, 0, len(att.ScopedPaths))
	for _, p := range att.ScopedPaths {
		cp, err := SanitizeString(ctx, red, p, 256)
		if err != nil {
			return Attestation{}, ErrRedactionFailed
		}
		if cp != "" && !strings.Contains(cp, "..") {
			cleanPaths = append(cleanPaths, cp)
		}
	}
	att.ScopedPaths = cleanPaths
	return att, nil
}
