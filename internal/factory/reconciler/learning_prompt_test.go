// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestComposePromptWithLearnedLayer(t *testing.T) {
	text := "# Charts\n\n## Schema Sync\nSync embedded schema after chart changes.\n\n## Verify\n- Run task chart:check\n"
	sum := sha256.Sum256([]byte(text))
	sha := "sha256:" + hex.EncodeToString(sum[:])

	layer := &LearnedPromptLayer{
		ContentSHA: sha,
		VariantSHA: "sha256:var1",
		Text:       text,
	}
	out, included, err := ComposePromptWithLearnedLayer("Fix chart schema.", "## Verify\n- go test ./...", layer, 4096)
	if err != nil || !included {
		t.Fatalf("ComposePromptWithLearnedLayer: included=%t err=%v", included, err)
	}
	if !strings.Contains(out, "Fix chart schema.") || !strings.Contains(out, "maku-learned-prompt") {
		t.Fatalf("unexpected composed prompt:\n%s", out)
	}

	// Never crowds out task or human steering note when ceiling is tight.
	tight, incTight, err := ComposePromptWithLearnedLayer("Fix chart schema.", "## Verify\n- go test ./...", layer, 80)
	if err != nil || incTight {
		t.Fatalf("tight ceiling should omit learned layer cleanly: inc=%t err=%v", incTight, err)
	}
	if !strings.Contains(tight, "Fix chart schema.") || !strings.Contains(tight, "go test") {
		t.Fatalf("core task or steering note truncated: %q", tight)
	}

	// Mismatched content SHA fails closed.
	bad := *layer
	bad.ContentSHA = "sha256:0000"
	if _, _, err := ComposePromptWithLearnedLayer("Task", "", &bad, 4096); !errors.Is(err, ErrLearnedPromptInvalid) {
		t.Fatalf("bad sha: got %v, want ErrLearnedPromptInvalid", err)
	}
}
