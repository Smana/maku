// SPDX-License-Identifier: Apache-2.0

package lessons

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/redact"
)

func randomAlnum(t *testing.T, n int) string {
	t.Helper()
	const set = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		k, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			t.Fatal(err)
		}
		b[i] = set[k.Int64()]
	}
	return string(b)
}

func TestCleanText(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	token := "ghp_" + randomAlnum(t, 36)

	for _, tc := range []struct {
		name       string
		raw        string
		want       string
		wantCode   Refusal
		wantDetail string
	}{
		{
			name: "collapses newlines and runs of spaces",
			raw:  "  run\n task  chart:check ",
			want: "run task chart:check",
		},
		{
			name: "keeps backticked command",
			raw:  "Run `task chart:check` before handoff when a chart changes.",
			want: "Run `task chart:check` before handoff when a chart changes.",
		},
		{
			name: "normalizes CRLF",
			raw:  "first line\r\nsecond line",
			want: "first line second line",
		},
		{
			name:     "empty string",
			raw:      "",
			wantCode: TextEmpty,
		},
		{
			name:     "whitespace only",
			raw:      "  \n\t ",
			wantCode: TextEmpty,
		},
		{
			name:     "invisible characters only",
			raw:      "\u200b\u200c\ufeff",
			wantCode: TextEmpty,
		},
		{
			name: "exact 500 bytes allowed",
			raw:  strings.Repeat("a", MaxTextBytes),
			want: strings.Repeat("a", MaxTextBytes),
		},
		{
			name:       "501 bytes refused",
			raw:        strings.Repeat("a", MaxTextBytes+1),
			wantCode:   TextTooLong,
			wantDetail: "501 bytes, at most 500",
		},
		{
			name:     "secret refused without leaking token",
			raw:      "Use token " + token + " for auth",
			wantCode: TextHasSecret,
		},
		{
			name:     "heading refused",
			raw:      "# Heading",
			wantCode: TextHasMarkup,
		},
		{
			name:     "indented heading on second line refused",
			raw:      "first line\n  # Heading",
			wantCode: TextHasMarkup,
		},
		{
			name:     "html comment refused",
			raw:      "<!-- x -->",
			wantCode: TextHasMarkup,
		},
		{
			name:     "backtick fence refused",
			raw:      "run this:\n```\necho hi\n```",
			wantCode: TextHasMarkup,
		},
		{
			name:     "tilde fence refused",
			raw:      "~~~\necho hi\n~~~",
			wantCode: TextHasMarkup,
		},
		{
			name: "hash mid-line allowed",
			raw:  "Reference issue #123 in PR descriptions.",
			want: "Reference issue #123 in PR descriptions.",
		},
		{
			name: "sanitizes inline html",
			raw:  "Avoid <img src=x onerror=alert(1)> in docs",
			want: "Avoid ⟦image⟧ in docs",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CleanText(tc.raw, red)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("CleanText(%q) unexpected error: %v", tc.raw, err)
				}
				if got != tc.want {
					t.Fatalf("CleanText(%q) = %q, want %q", tc.raw, got, tc.want)
				}
				return
			}
			var ref *RefusedError
			if !errors.As(err, &ref) {
				t.Fatalf("CleanText(%q) = (%q, %v), want *RefusedError", tc.raw, got, err)
			}
			if ref.Code != tc.wantCode {
				t.Fatalf("Code = %q, want %q (detail %q)", ref.Code, tc.wantCode, ref.Detail)
			}
			if tc.wantDetail != "" && ref.Detail != tc.wantDetail {
				t.Fatalf("Detail = %q, want %q", ref.Detail, tc.wantDetail)
			}
			if strings.Contains(ref.Detail, token) || strings.Contains(ref.Error(), token) {
				t.Fatalf("error leaked secret: %v", ref)
			}
		})
	}
}
