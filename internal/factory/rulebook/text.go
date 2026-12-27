// SPDX-License-Identifier: Apache-2.0

package rulebook

import (
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/redact"
)

// MaxTextBytes bounds one rule.
const MaxTextBytes = 500

// Refusal is why a rule's text is refused, a closed code.
type Refusal string

// The closed refusal codes.
const (
	TextEmpty     Refusal = "text_empty"
	TextTooLong   Refusal = "text_too_long"
	TextHasSecret Refusal = "text_has_secret"
	TextHasMarkup Refusal = "text_has_markup"
)

// RefusedError is a rule's text refused; Detail never quotes it.
type RefusedError struct {
	Code   Refusal
	Detail string
}

// Error implements error.
func (e *RefusedError) Error() string {
	if e.Detail != "" {
		return string(e.Code) + ": " + e.Detail
	}
	return string(e.Code)
}

// CleanText validates and normalizes a rule's raw text:
//  1. Refuses lines starting with #, <!--, ```, or ~~~ (after optional leading whitespace).
//  2. Collapses whitespace runs to single spaces and refuses empty text.
//  3. Refuses text exceeding MaxTextBytes UTF-8 bytes.
//  4. Refuses text where red.String detects any secret (without quoting it).
//  5. Runs sanitize.Text, failing closed on Withheld and re-checking MaxTextBytes.
func CleanText(raw string, red *redact.Redactor) (string, error) {
	hidden, _ := sanitize.Hidden(raw)
	hidden = strings.ReplaceAll(hidden, "\r", "\n")

	for line := range strings.SplitSeq(hidden, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "#") ||
			strings.HasPrefix(trimmed, "<!--") ||
			strings.HasPrefix(trimmed, "```") ||
			strings.HasPrefix(trimmed, "~~~") {
			return "", &RefusedError{
				Code:   TextHasMarkup,
				Detail: "headings, HTML comments, and code fences are not allowed",
			}
		}
	}

	collapsed := strings.Join(strings.Fields(hidden), " ")
	if collapsed == "" {
		return "", &RefusedError{Code: TextEmpty}
	}
	if len(collapsed) > MaxTextBytes {
		return "", &RefusedError{
			Code:   TextTooLong,
			Detail: fmt.Sprintf("%d bytes, at most %d", len(collapsed), MaxTextBytes),
		}
	}

	if red == nil {
		return "", &RefusedError{Code: TextHasSecret, Detail: "secret scanner unavailable"}
	}
	if _, fired := red.String(collapsed); len(fired) > 0 {
		return "", &RefusedError{Code: TextHasSecret, Detail: "secret detected"}
	}

	clean, rep := sanitize.Text(collapsed)
	if rep.Withheld {
		return "", &RefusedError{Code: TextHasMarkup, Detail: "text withheld by sanitizer"}
	}
	if clean == "" {
		return "", &RefusedError{Code: TextEmpty}
	}
	if len(clean) > MaxTextBytes {
		return "", &RefusedError{
			Code:   TextTooLong,
			Detail: fmt.Sprintf("%d bytes, at most %d", len(clean), MaxTextBytes),
		}
	}
	return clean, nil
}
