// SPDX-License-Identifier: Apache-2.0

package triage

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/issuebody"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/skills"
)

// Closed-set reasons returned by SizeRule (D4). Never contains issue text.
const (
	SizeReasonSmall          = "small"
	SizeReasonPinned         = "pinned"
	SizeReasonSource         = "source"
	SizeReasonNoFiles        = "no_files"
	SizeReasonTooManyFiles   = "too_many_files"
	SizeReasonNoAcceptance   = "no_acceptance"
	SizeReasonRequires       = "requires"
	SizeReasonProtected      = "protected"
	SizeReasonReviewerEarned = "reviewer_earned"
)

// SizeReasons returns the closed set of SizeRule reasons for metric label bounding.
func SizeReasons() []string {
	return []string{
		SizeReasonSmall,
		SizeReasonPinned,
		SizeReasonSource,
		SizeReasonNoFiles,
		SizeReasonTooManyFiles,
		SizeReasonNoAcceptance,
		SizeReasonRequires,
		SizeReasonProtected,
		SizeReasonReviewerEarned,
	}
}

// SizeVerdict is the pure result of SizeRule (D4).
type SizeVerdict struct {
	Small  bool
	Reason string
}

// SizeRule evaluates whether t qualifies for the small lane (D4). It is pure and makes no forge
// calls: it reads only the task's frozen fields, its ## Files and acceptance sections, the pin,
// and the repository's configured classes and guardrails.
func SizeRule(cfg *config.Config, rc *config.Repository, t *v1alpha1.Task, pin Pin) SizeVerdict {
	if t == nil {
		return SizeVerdict{Reason: SizeReasonSource}
	}
	if pin.Honoured() {
		return SizeVerdict{Reason: SizeReasonPinned}
	}
	if isNonSizeSource(cfg, rc, t) {
		return SizeVerdict{Reason: SizeReasonSource}
	}
	paths := issuebody.ProposalPaths(t.Spec.Text)
	if len(paths) == 0 {
		return SizeVerdict{Reason: SizeReasonNoFiles}
	}
	if len(paths) > rc.SmallMaxFiles() {
		return SizeVerdict{Reason: SizeReasonTooManyFiles}
	}
	if issuebody.Acceptance(t.Spec.Text) == "" {
		return SizeVerdict{Reason: SizeReasonNoAcceptance}
	}
	if touchesProtectedPath(cfg, rc, paths) {
		return SizeVerdict{Reason: SizeReasonProtected}
	}
	if touchesRequiredStageClass(cfg, rc, paths) {
		return SizeVerdict{Reason: SizeReasonRequires}
	}
	if touchesReviewerEarnedClass(rc, paths) {
		return SizeVerdict{Reason: SizeReasonReviewerEarned}
	}
	return SizeVerdict{Small: true, Reason: SizeReasonSmall}
}

func isNonSizeSource(cfg *config.Config, rc *config.Repository, t *v1alpha1.Task) bool {
	if t.Spec.SkillRequest != nil {
		return true
	}
	if t.Spec.Outcome == config.OutcomeReport || t.Spec.Outcome == config.OutcomeReview {
		return true
	}
	if cfg != nil && Investigates(cfg, t) {
		return true
	}
	switch t.Spec.Source.Kind {
	case "adopt", "schedule", v1alpha1.SourceKindRoutine, "review":
		return true
	}
	if t.Spec.PredictedClass == "revert" {
		return true
	}
	if len(t.Spec.Findings) > 0 || oracleClass(rc, t.Spec.PredictedClass) {
		return true
	}
	return false
}

func touchesProtectedPath(cfg *config.Config, rc *config.Repository, paths []string) bool {
	skillParent := path.Dir(skills.Dir)
	var protectedPatterns []string
	if cfg != nil {
		protectedPatterns = append(protectedPatterns, cfg.MergeGuardrails.ProtectedFiles...)
	}
	if rc != nil {
		for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
			protectedPatterns = append(protectedPatterns, rc.Classes[name].ProtectedFiles...)
		}
	}
	for _, p := range paths {
		if repopath.IsFile(p) {
			return true
		}
		if p == skillParent || p == skills.Dir || strings.HasPrefix(p, skills.Dir+"/") {
			return true
		}
		if matchesAnyPattern(protectedPatterns, p) {
			return true
		}
	}
	return false
}

func touchesRequiredStageClass(cfg *config.Config, rc *config.Repository, paths []string) bool {
	if rc == nil {
		return false
	}
	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
		cl := rc.Classes[name]
		if len(cl.Requires) == 0 || cl.Adopted() || cl.Oracle != nil || len(cl.AllowedFiles) == 0 {
			continue
		}
		if !anyPathMatchesClass(cl, paths) {
			continue
		}
		reqs := cl.Requires
		if cfg != nil {
			reqs = cfg.RequiredStagesFor(rc, name)
		}
		if slices.Contains(reqs, "plan") || slices.Contains(reqs, "tests") {
			return true
		}
	}
	return false
}

func touchesReviewerEarnedClass(rc *config.Repository, paths []string) bool {
	if rc == nil {
		return false
	}
	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
		cl := rc.Classes[name]
		if !cl.Live || cl.Adopted() || cl.DiffShape != "" || cl.Oracle != nil {
			continue
		}
		if anyPathMatchesClass(cl, paths) {
			return true
		}
	}
	return false
}

func anyPathMatchesClass(cl config.Class, paths []string) bool {
	for _, p := range paths {
		if len(cl.AllowedFiles) > 0 && !matchesAnyPattern(cl.AllowedFiles, p) {
			continue
		}
		if len(cl.NarrowedFiles) > 0 && !matchesAnyPattern(cl.NarrowedFiles, p) {
			continue
		}
		if len(cl.ProtectedFiles) > 0 && matchesAnyPattern(cl.ProtectedFiles, p) {
			continue
		}
		return true
	}
	return false
}

func matchesAnyPattern(patterns []string, p string) bool {
	for _, pat := range patterns {
		re, err := regexp.Compile(pat)
		if err == nil && re.MatchString(p) {
			return true
		}
	}
	return false
}
