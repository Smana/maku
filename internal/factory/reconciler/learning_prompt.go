// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/steering"
)

// LearnedPromptLayer is a content-addressed learned prompt layer served beside a repository's
// human-owned steering note under its own byte cap (PR 7 Task 3). It never modifies or replaces
// .github/agent-factory/steering/.
type LearnedPromptLayer struct {
	ContentSHA string
	VariantSHA string
	Text       string
}

// ErrLearnedPromptInvalid marks a learned prompt layer whose content hash or grammar fails check.
var ErrLearnedPromptInvalid = errors.New("reconciler: learned prompt layer invalid")

// ValidateLearnedPrompt verifies that layer's text satisfies steering's compact safety grammar and
// matches its pinned ContentSHA exactly.
func ValidateLearnedPrompt(layer LearnedPromptLayer) error {
	if strings.TrimSpace(layer.ContentSHA) == "" {
		return fmt.Errorf("%w: contentSHA is required", ErrLearnedPromptInvalid)
	}
	if err := steering.Validate(layer.Text); err != nil {
		return fmt.Errorf("%w: %w", ErrLearnedPromptInvalid, err)
	}
	sum := sha256.Sum256([]byte(layer.Text))
	want := "sha256:" + hex.EncodeToString(sum[:])
	if layer.ContentSHA != want {
		return fmt.Errorf("%w: contentSHA mismatch got=%s want=%s", ErrLearnedPromptInvalid, layer.ContentSHA, want)
	}
	return nil
}

// ComposePromptWithLearnedLayer appends a verified learned prompt layer AFTER the human task text
// and human steering note while guaranteeing the original task and steering note are never truncated
// or crowded out by learned text (PR 7 Task 3 & Task 4).
func ComposePromptWithLearnedLayer(taskText, steeringNote string, layer *LearnedPromptLayer, maxTotalBytes int) (string, bool, error) {
	var base strings.Builder
	base.WriteString(strings.TrimRight(taskText, "\n"))
	if strings.TrimSpace(steeringNote) != "" {
		base.WriteString("\n\n")
		base.WriteString(strings.TrimRight(steeringNote, "\n"))
	}
	baseStr := base.String()
	if layer == nil {
		return baseStr, false, nil
	}
	if err := ValidateLearnedPrompt(*layer); err != nil {
		return baseStr, false, err
	}
	clean, _ := sanitize.Text(layer.Text)
	section := fmt.Sprintf("\n\n<!-- maku-learned-prompt variant=%s sha=%s -->\n%s\n<!-- /maku-learned-prompt -->",
		layer.VariantSHA, layer.ContentSHA, strings.TrimSpace(clean))
	if maxTotalBytes > 0 && len(baseStr)+len(section) > maxTotalBytes {
		// Original task + human steering note always win; omit learned layer cleanly rather than truncating core rules.
		return baseStr, false, nil
	}
	return baseStr + section, true, nil
}
