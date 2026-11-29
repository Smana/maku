// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// SkillLayerDir stores learned Agent Skills in isolated learning paths (never mutating human-owned
// .agents/skills/ without separate protected-path promotion).
const SkillLayerDir = ".maku/learning/skills/"

// SkillRequest asks for an isolated, evidence-linked Agent Skill adaptation bundle.
type SkillRequest struct {
	ID                   string
	Repository           string
	DataClass            string
	SkillName            string
	ScopeKey             string
	BaseCommit           string
	ExperimentPolicyHash string
	ValidityEpoch        string
	Description          string
	Procedure            string
	VerifyChecks         []string
	SourceLessonIDs      []string
	SupersedesIDs        []string
}

// GenerateSkillBundle validates and builds a bounded Agent Skill (SKILL.md) reusing upkeep.ValidateSkill
// and config.ValidSkillName so learned skills share the repository's native Agent Skill contract.
func GenerateSkillBundle(req SkillRequest, allowList []string) (Bundle, CodificationPlan, error) {
	if !config.ValidSkillName(req.SkillName) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: invalid skill name %q", ErrInvalidBundle, req.SkillName)
	}
	if len(req.SourceLessonIDs) == 0 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: skill adaptation requires sourceLessonIDs", ErrInvalidBundle)
	}
	if strings.TrimSpace(req.Description) == "" || strings.TrimSpace(req.Procedure) == "" {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: skill description and procedure are required", ErrInvalidBundle)
	}
	if len(req.VerifyChecks) == 0 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: skill adaptation requires at least one verification check", ErrInvalidBundle)
	}
	if containsPermissionWidening(req.Description) || containsPermissionWidening(req.Procedure) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: skill attempts to widen permissions or bypass checks", ErrFrozenPathRefused)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: %s\ndescription: %s\n---\n\n", req.SkillName, strings.TrimSpace(req.Description))
	fmt.Fprintf(&b, "# %s\n\n## Procedure\n%s\n\n<!-- source-lessons: %s -->\n\n## Verify\n",
		req.SkillName, strings.TrimSpace(req.Procedure), strings.Join(req.SourceLessonIDs, ","))
	for _, chk := range req.VerifyChecks {
		if c := strings.TrimSpace(chk); c != "" {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}
	content := b.String()
	if err := upkeep.ValidateSkill(content); err != nil {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: %w", ErrInvalidBundle, err)
	}

	bundle := Bundle{
		ID:                   req.ID,
		Repository:           req.Repository,
		Kind:                 KindSkill,
		DataClass:            req.DataClass,
		ScopeKey:             req.ScopeKey,
		BaseCommit:           req.BaseCommit,
		ExperimentPolicyHash: req.ExperimentPolicyHash,
		ValidityEpoch:        req.ValidityEpoch,
		SourceLessonIDs:      req.SourceLessonIDs,
		Summary:              fmt.Sprintf("Skill adaptation %s (%d source lessons)", req.SkillName, len(req.SourceLessonIDs)),
		Files: []FileChange{
			{
				Path:            SkillLayerDir + req.SkillName + "/SKILL.md",
				Content:         content,
				SourceLessonIDs: req.SourceLessonIDs,
			},
		},
	}
	bundle.ContentSHA = bundle.CanonicalContentSHA()
	if err := bundle.Validate(allowList); err != nil {
		return Bundle{}, CodificationPlan{}, err
	}
	return bundle, CodificationPlan{
		BundleID:             bundle.ID,
		ContentSHA:           bundle.ContentSHA,
		RetireAfterPromotion: req.SupersedesIDs,
	}, nil
}
