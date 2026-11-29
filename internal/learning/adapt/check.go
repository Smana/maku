// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CheckLayerDir holds isolated deterministic check proposals.
const CheckLayerDir = ".maku/learning/checks/"

// CheckProposal defines one deterministic pre-review verification check compiled from recurring
// repository failures (e.g. chart schema sync).
type CheckProposal struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	TriggerPaths    []string `json:"triggerPaths"`
	Command         []string `json:"command"` // argv vector only, never shell string
	TimeoutSeconds  int      `json:"timeoutSeconds"`
	SourceLessonIDs []string `json:"sourceLessonIDs"`
}

// CheckRequest asks for an isolated deterministic check adaptation bundle.
type CheckRequest struct {
	ID                   string
	Repository           string
	DataClass            string
	ScopeKey             string
	BaseCommit           string
	ExperimentPolicyHash string
	ValidityEpoch        string
	Proposal             CheckProposal
	Reproducer           *ReproducerRef
	SupersedesIDs        []string
}

var forbiddenCheckBinaries = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "curl": true, "wget": true, "nc": true, "ssh": true,
}

// GenerateCheckBundle validates a deterministic check proposal (argv-only, no shell/network escape,
// bounded timeout, non-empty trigger paths and provenance) and emits an immutable Bundle.
func GenerateCheckBundle(req CheckRequest, allowList []string) (Bundle, CodificationPlan, error) {
	p := req.Proposal
	if !safeSlugRE.MatchString(p.Name) {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: invalid check name %q", ErrInvalidBundle, p.Name)
	}
	if len(p.SourceLessonIDs) == 0 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: check proposal requires sourceLessonIDs", ErrInvalidBundle)
	}
	if len(p.TriggerPaths) == 0 || len(p.TriggerPaths) > 8 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: triggerPaths count %d out of [1,8]", ErrInvalidBundle, len(p.TriggerPaths))
	}
	if len(p.Command) == 0 || len(p.Command) > 12 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: command argv length %d out of [1,12]", ErrInvalidBundle, len(p.Command))
	}
	if forbiddenCheckBinaries[strings.ToLower(strings.TrimSpace(p.Command[0]))] {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: check binary %q is forbidden (must be deterministic project check)", ErrFrozenPathRefused, p.Command[0])
	}
	for _, arg := range p.Command {
		if strings.TrimSpace(arg) == "" || strings.ContainsAny(arg, ";|&`$><\r\n") {
			return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: check argv %q contains shell metacharacters", ErrFrozenPathRefused, arg)
		}
	}
	if p.TimeoutSeconds <= 0 || p.TimeoutSeconds > 300 {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("%w: timeoutSeconds %d out of [1,300]", ErrInvalidBundle, p.TimeoutSeconds)
	}

	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return Bundle{}, CodificationPlan{}, fmt.Errorf("adapt check: marshal: %w", err)
	}
	raw = append(raw, '\n')

	bundle := Bundle{
		ID:                   req.ID,
		Repository:           req.Repository,
		Kind:                 KindCheck,
		DataClass:            req.DataClass,
		ScopeKey:             req.ScopeKey,
		BaseCommit:           req.BaseCommit,
		ExperimentPolicyHash: req.ExperimentPolicyHash,
		ValidityEpoch:        req.ValidityEpoch,
		Reproducer:           req.Reproducer,
		SourceLessonIDs:      p.SourceLessonIDs,
		Summary:              fmt.Sprintf("Deterministic check %s: %s", p.Name, strings.TrimSpace(p.Description)),
		Files: []FileChange{
			{
				Path:            CheckLayerDir + p.Name + ".json",
				Content:         string(raw),
				SourceLessonIDs: p.SourceLessonIDs,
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
