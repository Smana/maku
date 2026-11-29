// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testAllowList = []string{".maku/learning/**", "images/maku-harness/learning/**"}

func TestParseAndValidateBundleFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "sample_bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBundle(raw)
	if err != nil {
		t.Fatalf("ParseBundle: %v", err)
	}
	b.ContentSHA = b.CanonicalContentSHA()
	if err := b.Validate(testAllowList); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestBundleValidationFailClosed(t *testing.T) {
	valid := Bundle{
		ID:                   "cand-01",
		Repository:           "Smana/maku",
		Kind:                 KindPrompt,
		DataClass:            "public",
		BaseCommit:           "0123456789abcdef0123456789abcdef01234567",
		ExperimentPolicyHash: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ValidityEpoch:        "ep-1",
		SourceLessonIDs:      []string{"les_1"},
		Files: []FileChange{
			{Path: ".maku/learning/prompts/a.md", Content: "check schema\n"},
		},
	}

	t.Run("unknown JSON fields refused", func(t *testing.T) {
		if _, err := ParseBundle([]byte(`{"id":"cand-01","extra":true}`)); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("got %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("mutable base ref refused", func(t *testing.T) {
		b := valid
		b.BaseCommit = "main"
		if err := b.Validate(testAllowList); !errors.Is(err, ErrMutableRefRefused) {
			t.Fatalf("got %v, want ErrMutableRefRefused", err)
		}
	})

	t.Run("outside experiment policy allow-list refused", func(t *testing.T) {
		b := valid
		b.Files = []FileChange{{Path: "README.md", Content: "hi"}}
		if err := b.Validate(testAllowList); !errors.Is(err, ErrPathOutsideAllowList) {
			t.Fatalf("got %v, want ErrPathOutsideAllowList", err)
		}
	})

	t.Run("steering and frozen control plane refused even if allow-listed", func(t *testing.T) {
		wide := []string{"**", ".github/**", "internal/**"}
		for _, p := range []string{
			".github/agent-factory/steering/default.md",
			".github/agent-factory.yaml",
			"internal/learning/eval/decide.go",
			"internal/factory/killswitch/stop.go",
		} {
			b := valid
			b.Files = []FileChange{{Path: p, Content: "override"}}
			if err := b.Validate(wide); !errors.Is(err, ErrFrozenPathRefused) {
				t.Fatalf("path %s: got %v, want ErrFrozenPathRefused", p, err)
			}
		}
	})

	t.Run("binary content and oversized file refused", func(t *testing.T) {
		b := valid
		b.Files = []FileChange{{Path: ".maku/learning/prompts/bin.md", Content: "abc\x00def"}}
		if err := b.Validate(testAllowList); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("binary: got %v, want ErrInvalidBundle", err)
		}
		b2 := valid
		b2.Files = []FileChange{{Path: ".maku/learning/prompts/big.md", Content: strings.Repeat("x", MaxFileContentSize+1)}}
		if err := b2.Validate(testAllowList); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("oversized: got %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("harness-code requires focused reproducer", func(t *testing.T) {
		b := valid
		b.Kind = KindHarnessCode
		b.Files = []FileChange{{Path: "images/maku-harness/learning/fix.py", Content: "x = 1\n"}}
		if err := b.Validate(testAllowList); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("missing reproducer: got %v, want ErrInvalidBundle", err)
		}
	})
}
