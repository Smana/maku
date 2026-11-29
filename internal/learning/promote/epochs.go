// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// Drift axes monitored per scope (PR 8 Task 8).
const (
	AxisModelFamily    = "model_family"
	AxisHarnessRelease = "harness_release"
	AxisToolchain      = "toolchain"
	AxisSteering       = "steering"
)

// EpochFingerprint captures the four external dependency axes for a scope.
type EpochFingerprint struct {
	ModelFamily    string `json:"modelFamily"`
	HarnessRelease string `json:"harnessRelease"`
	ToolchainSHA   string `json:"toolchainSHA"`
	SteeringSHA    string `json:"steeringSHA"`
}

// Digest returns a deterministic validity epoch ID for fp.
func (fp EpochFingerprint) Digest() string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s", fp.ModelFamily, fp.HarnessRelease, fp.ToolchainSHA, fp.SteeringSHA)
	return "epoch-" + hex.EncodeToString(h.Sum(nil))[:16]
}

// DriftAxes compares oldFP against newFP and returns the exact axes that drifted.
func DriftAxes(oldFP, newFP EpochFingerprint) []string {
	var drifted []string
	if oldFP.ModelFamily != newFP.ModelFamily {
		drifted = append(drifted, AxisModelFamily)
	}
	if oldFP.HarnessRelease != newFP.HarnessRelease {
		drifted = append(drifted, AxisHarnessRelease)
	}
	if oldFP.ToolchainSHA != newFP.ToolchainSHA {
		drifted = append(drifted, AxisToolchain)
	}
	if oldFP.SteeringSHA != newFP.SteeringSHA {
		drifted = append(drifted, AxisSteering)
	}
	return drifted
}

// ScopedArtifact describes a claim or variant and the dependency axes it relies on.
type ScopedArtifact struct {
	ID            string
	ScopeKey      string
	DependsOnAxes []string // e.g. [AxisToolchain] for a check; [AxisModelFamily] for prompt wording
	Invariant     bool     // repository invariants unaffected by model/harness drift stay active
}

// DriftPlan lists which artifacts suspend for targeted shadow re-proof and which remain active.
// Post-drift evaluation ALWAYS compares against CurrentStableSHA (never pre-drift history).
type DriftPlan struct {
	OldEpoch            string
	NewEpoch            string
	DriftedAxes         []string
	SuspendForShadowIDs []string
	KeepActiveIDs       []string
	BaselineForReproof  string // always current stable post-drift
}

// PlanScopedDrift determines which claims/variants suspend for targeted shadow proof when external
// dependencies drift while keeping unrelated invariants active (PR 8 Task 8).
func PlanScopedDrift(oldFP, newFP EpochFingerprint, currentStableSHA string, items []ScopedArtifact) DriftPlan {
	drifted := DriftAxes(oldFP, newFP)
	plan := DriftPlan{
		OldEpoch:           oldFP.Digest(),
		NewEpoch:           newFP.Digest(),
		DriftedAxes:        drifted,
		BaselineForReproof: currentStableSHA,
	}
	if len(drifted) == 0 {
		for _, it := range items {
			plan.KeepActiveIDs = append(plan.KeepActiveIDs, it.ID)
		}
		return plan
	}
	for _, it := range items {
		affected := false
		for _, dep := range it.DependsOnAxes {
			if slices.Contains(drifted, strings.TrimSpace(dep)) {
				affected = true
				break
			}
		}
		if affected && !it.Invariant {
			plan.SuspendForShadowIDs = append(plan.SuspendForShadowIDs, it.ID)
		} else {
			plan.KeepActiveIDs = append(plan.KeepActiveIDs, it.ID)
		}
	}
	return plan
}
