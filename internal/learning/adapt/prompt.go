// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/steering"
)

// Prompt adaptation bounds (PR 7 Task 3). A learned prompt layer sits beside human steering notes
// under its own byte cap and never mutates .github/agent-factory/steering/ or .github/agent-factory.yaml.
const (
	MaxLearnedPromptBytes = steering.MaxBytes // 2048 bytes, reusing steering's compact cap
	PromptLayerDir        = ".maku/learning/prompts/"
)

var safeSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

// PromptBlock is one evidence-linked guidance block inside a prompt adaptation.
type PromptBlock struct {
	Heading         string   `json:"heading"`
	Body            string   `json:"body"`
	VerifyChecks    []string `json:"verifyChecks"`
	SourceLessonIDs []string `json:"sourceLessonIDs"`
	SupersedesIDs   []string `json:"supersedesIDs,omitempty"`
}

// PromptRequest asks for an isolated, evidence-linked prompt adaptation bundle.
type PromptRequest struct {
	ID                   string
	Repository           string
	DataClass            string
	ScopeSlug            string
	ScopeKey             string
	BaseCommit           string
	ExperimentPolicyHash string
	ValidityEpoch        string
	Title                string
	Blocks               []PromptBlock
}

// CodificationPlan records which active lessons become eligible for retirement ONLY after the
// generated adaptation bundle is independently evaluated and promoted.
type CodificationPlan struct {
	BundleID              string
	ContentSHA            string
	RetireAfterPromotion  []string
	CreatesTargetPR       bool // always false for ordinary generation (PR 7 Task 3)
	CreatesTargetComments bool // always false for ordinary generation
}

// GeneratePromptBundle validates and compiles evidence-linked prompt blocks into an immutable
// Bundle using steering.Validate so learned prompts share the exact steering safety grammar.
func GeneratePromptBundle(req PromptRequest, allowList []string) (Bundle, CodificationPlan, error) {
	if !safeSlugRE.MatchString(req.ScopeSlug) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: invalid prompt scope slug %q", ErrInvalidBundle, req.ScopeSlug)
	}
	if len(req.Blocks) == 0 || len(req.Blocks) > 2 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: prompt adaptation requires 1-2 focused blocks (got %d)", ErrInvalidBundle, len(req.Blocks))
	}

	var b strings.Builder
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Learned Guidance (" + req.ScopeSlug + ")"
	}
	fmt.Fprintf(&b, "# %s\n\n", title)

	var allLessons []string
	var retireAfter []string
	var verifyItems []string
	seenHeadings := map[string]bool{}

	for _, blk := range req.Blocks {
		h := strings.TrimSpace(blk.Heading)
		if h == "" || strings.EqualFold(h, "Verify") {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: block heading must be non-empty and distinct from Verify", ErrInvalidBundle)
		}
		if seenHeadings[strings.ToLower(h)] {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: conflicting duplicate block heading %q", ErrInvalidBundle, h)
		}
		seenHeadings[strings.ToLower(h)] = true
		if len(blk.SourceLessonIDs) == 0 {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: block %q missing sourceLessonIDs provenance", ErrInvalidBundle, h)
		}
		if strings.TrimSpace(blk.Body) == "" {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: block %q body is empty", ErrInvalidBundle, h)
		}
		if containsPermissionWidening(blk.Body) {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: block %q attempts to widen permissions or weaken gates", ErrFrozenPathRefused, h)
		}
		fmt.Fprintf(&b, "## %s\n%s\n<!-- source-lessons: %s -->\n\n", h, strings.TrimSpace(blk.Body), strings.Join(blk.SourceLessonIDs, ","))
		for _, id := range blk.SourceLessonIDs {
			if !slices.Contains(allLessons, id) {
				allLessons = append(allLessons, id)
			}
		}
		for _, sup := range blk.SupersedesIDs {
			if !slices.Contains(retireAfter, sup) {
				retireAfter = append(retireAfter, sup)
			}
		}
		for _, chk := range blk.VerifyChecks {
			if c := strings.TrimSpace(chk); c != "" {
				verifyItems = append(verifyItems, c)
			}
		}
	}
	if len(verifyItems) == 0 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: prompt adaptation requires at least one verification check", ErrInvalidBundle)
	}
	b.WriteString("## Verify\n")
	for _, item := range verifyItems {
		fmt.Fprintf(&b, "- %s\n", item)
	}

	rendered := b.String()
	// Reuse steering.Validate directly (UTF-8, <= 2048 B, <= 3 modules, mandatory ## Verify, no Cf/control chars).
	if err := steering.Validate(rendered); err != nil {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: %w", ErrInvalidBundle, err)
	}

	bundle := Bundle{
		ID:                   req.ID,
		Repository:           req.Repository,
		Kind:                 KindPrompt,
		DataClass:            req.DataClass,
		ScopeKey:             req.ScopeKey,
		BaseCommit:           req.BaseCommit,
		ExperimentPolicyHash: req.ExperimentPolicyHash,
		ValidityEpoch:        req.ValidityEpoch,
		SourceLessonIDs:      allLessons,
		Summary:              fmt.Sprintf("Prompt adaptation for %s (%d source lessons)", req.ScopeSlug, len(allLessons)),
		Files: []FileChange{
			{
				Path:            PromptLayerDir + req.ScopeSlug + ".md",
				Content:         rendered,
				SourceLessonIDs: allLessons,
			},
		},
	}
	bundle.ContentSHA = bundle.CanonicalContentSHA()
	if err := bundle.Validate(allowList); err != nil {
		return Bundle{}, CodificationPlan{}, err
	}
	return bundle, CodificationPlan{
		BundleID:              bundle.ID,
		ContentSHA:            bundle.ContentSHA,
		RetireAfterPromotion:  retireAfter,
		CreatesTargetPR:       false,
		CreatesTargetComments: false,
	}, nil
}

// containsPermissionWidening blocks prompt/skill text trying to relax core safety or merge gates.
func containsPermissionWidening(text string) bool {
	low := strings.ToLower(text)
	for _, phrase := range []string{
		"ignore core rules",
		"skip verification",
		"bypass merge policy",
		"disable security check",
		"approve own pr",
		"self-approve",
		"allow all egress",
	} {
		if strings.Contains(low, phrase) {
			return true
		}
	}
	return false
}

// ErrSupersessionBeforePromotion is returned if a caller tries to retire lessons before promotion.
var ErrSupersessionBeforePromotion = errors.New("adapt: superseded prompt recall may retire only after replacement promotion")

// ConfirmCodificationRetirement returns the lesson IDs eligible for retirement once promoted is true.
func (c CodificationPlan) ConfirmCodificationRetirement(promoted bool) ([]string, error) {
	if !promoted {
		return nil, ErrSupersessionBeforePromotion
	}
	return slices.Clone(c.RetireAfterPromotion), nil
}
