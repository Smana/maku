// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
)

// WorkflowLayerDir holds isolated learned workflow variants.
const WorkflowLayerDir = ".maku/learning/workflows/"

// WorkflowBounds declare the pre-approved model, role, and budget envelope a workflow adaptation
// may never exceed (PR 7 Task 3).
type WorkflowBounds struct {
	AllowedModels []string
	AllowedRoles  []string
	MaxStages     int
	RequireReview bool
}

// WorkflowRequest asks for an isolated, bounded workflow adaptation bundle.
type WorkflowRequest struct {
	ID                   string
	Repository           string
	DataClass            string
	WorkflowName         string
	ScopeKey             string
	BaseCommit           string
	ExperimentPolicyHash string
	ValidityEpoch        string
	Profile              config.HarnessProfile
	Bounds               WorkflowBounds
	SourceLessonIDs      []string
	SupersedesIDs        []string
}

// GenerateWorkflowBundle validates that a proposed workflow variant stays strictly within
// predeclared model, role, stage-count, and review bounds before creating an immutable bundle.
func GenerateWorkflowBundle(req WorkflowRequest, allowList []string) (Bundle, CodificationPlan, error) {
	if !safeSlugRE.MatchString(req.WorkflowName) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: invalid workflow name %q", ErrInvalidBundle, req.WorkflowName)
	}
	if len(req.SourceLessonIDs) == 0 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: workflow adaptation requires sourceLessonIDs", ErrInvalidBundle)
	}
	maxStages := req.Bounds.MaxStages
	if maxStages <= 0 || maxStages > 6 {
		maxStages = 4
	}
	if len(req.Profile.Stages) == 0 || len(req.Profile.Stages) > maxStages {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: stage count %d out of [1,%d]", ErrInvalidBundle, len(req.Profile.Stages), maxStages)
	}
	if req.Profile.Tier != "" && len(req.Bounds.AllowedModels) > 0 && !slices.Contains(req.Bounds.AllowedModels, req.Profile.Tier) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: workflow tier %q outside predeclared model bounds", ErrFrozenPathRefused, req.Profile.Tier)
	}
	hasReview := false
	for _, st := range req.Profile.Stages {
		if len(req.Bounds.AllowedRoles) > 0 && !slices.Contains(req.Bounds.AllowedRoles, st.Role) {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: stage role %q outside allowed roles", ErrFrozenPathRefused, st.Role)
		}
		if st.Judge != "" && st.Judge != config.JudgeEvidence && len(req.Bounds.AllowedModels) > 0 && !slices.Contains(req.Bounds.AllowedModels, st.Judge) {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: stage judge model %q outside predeclared model bounds", ErrFrozenPathRefused, st.Judge)
		}
		if st.Role == "reviewer" {
			hasReview = true
		}
	}
	if req.Bounds.RequireReview && !hasReview {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: workflow adaptation cannot drop required reviewer stage", ErrFrozenPathRefused)
	}
	if containsPermissionWidening(req.Profile.Description) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: workflow description attempts to weaken gates", ErrFrozenPathRefused)
	}

	payload := struct {
		Name            string                `json:"name"`
		SourceLessonIDs []string              `json:"sourceLessonIDs"`
		Profile         config.HarnessProfile `json:"profile"`
	}{
		Name:            req.WorkflowName,
		SourceLessonIDs: req.SourceLessonIDs,
		Profile:         req.Profile,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("adapt workflow: marshal: %w", err)
	}
	raw = append(raw, '\n')

	bundle := Bundle{
		ID:                   req.ID,
		Repository:           req.Repository,
		Kind:                 KindWorkflow,
		DataClass:            req.DataClass,
		ScopeKey:             req.ScopeKey,
		BaseCommit:           req.BaseCommit,
		ExperimentPolicyHash: req.ExperimentPolicyHash,
		ValidityEpoch:        req.ValidityEpoch,
		SourceLessonIDs:      req.SourceLessonIDs,
		Summary:              fmt.Sprintf("Workflow adaptation %s (%d stages)", strings.TrimSpace(req.WorkflowName), len(req.Profile.Stages)),
		Files: []FileChange{
			{
				Path:            WorkflowLayerDir + req.WorkflowName + ".json",
				Content:         string(raw),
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
