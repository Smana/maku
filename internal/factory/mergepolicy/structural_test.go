// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// noEffectOnMerge are the policy fields a merge never depends on: a change to one is no relaxation.
var noEffectOnMerge = map[string]bool{"Description": true}

// Every field of a policy is compared, or named as having no effect on a merge: a field added to
// config.Class fails here until somebody decides which. loosen makes the base policy looser on
// one field, and must read as a relaxation on its own.
func TestEveryPolicyFieldIsCompared(t *testing.T) {
	base := config.Class{
		Shadow: true, AllowedFiles: []string{`^docs/.+$`}, NarrowedFiles: []string{`^docs/a/.+$`}, ProtectedFiles: []string{`^docs/x$`},
		RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: []string{`^docs/y$`}}}, ModifyOnly: true, MaxPatchFiles: 2, MaxModifiedLines: 10,
		DiffShape: "links-only", HoldoutChecks: []string{"links"}, MaxPerDay: 3, Evidence: "standard", Oracle: &config.Oracle{MaxFindings: 1},
		Monitor: &config.Monitor{OracleRuns: 2}, Author: &config.Author{Adopt: &config.Adopt{Logins: []string{"r[bot]"}, Branches: []string{"r/"}}},
		ReleaseAgeCheck: "age", CompanionFiles: []string{`^index\.md$`}, RequiredLabel: "ready", Requires: []string{"tests"},
		Proof: &config.Proof{Kind: config.ProofRendered, Check: "proof", Workflow: ".github/workflows/proof.yaml", Allow: config.ProofAllowNone},
	}
	loosen := map[string]func(*config.Class){
		"Live":             func(c *config.Class) { c.Live, c.Shadow = true, false },
		"Shadow":           nil, // the mode is one value over two fields: Live's row covers it
		"AllowedFiles":     func(c *config.Class) { c.AllowedFiles = append(c.AllowedFiles, `^src/.+$`) },
		"NarrowedFiles":    func(c *config.Class) { c.NarrowedFiles = nil },
		"ProtectedFiles":   func(c *config.Class) { c.ProtectedFiles = nil },
		"RequiresApproval": func(c *config.Class) { c.RequiresApproval = nil },
		"ModifyOnly":       func(c *config.Class) { c.ModifyOnly = false },
		"MaxPatchFiles":    func(c *config.Class) { c.MaxPatchFiles = 3 },
		"MaxModifiedLines": func(c *config.Class) { c.MaxModifiedLines = 0 },
		"DiffShape":        func(c *config.Class) { c.DiffShape = "" },
		"HoldoutChecks":    func(c *config.Class) { c.HoldoutChecks = nil },
		"MaxPerDay":        func(c *config.Class) { c.MaxPerDay = 4 },
		"Evidence":         func(c *config.Class) { c.Evidence = "low" },
		"Oracle":           func(c *config.Class) { c.Oracle = nil },
		"Monitor":          func(c *config.Class) { c.Monitor = nil },
		"Author":           func(c *config.Class) { c.Author = nil },
		"ReleaseAgeCheck":  func(c *config.Class) { c.ReleaseAgeCheck = "" },
		"CompanionFiles":   func(c *config.Class) { c.CompanionFiles = append(c.CompanionFiles, `^log\.md$`) },
		"RequiredLabel":    func(c *config.Class) { c.RequiredLabel = "" },
		"Requires":         func(c *config.Class) { c.Requires = nil },
		"Proof":            func(c *config.Class) { c.Proof = nil },
	}
	for f := range reflect.TypeFor[config.Class]().Fields() {
		t.Run(f.Name, func(t *testing.T) {
			change, compared := loosen[f.Name]
			switch {
			case compared == noEffectOnMerge[f.Name]:
				t.Fatalf("policy field %s: compare it in looser and add its row here, or name it in noEffectOnMerge", f.Name)
			case change == nil:
				return
			}
			next := base
			change(&next)
			if c := ClassChange(base, next); c.Kind != KindRelaxation {
				t.Fatalf("a looser %s reads %s", f.Name, c.Kind)
			}
			if c := ClassChange(next, base); f.Name != "Author" && c.Kind != KindTightening {
				t.Fatalf("a tighter %s reads %s: %v", f.Name, c.Kind, c.Why)
			}
		})
	}
	described := base
	described.Description = "a better sentence"
	if c := ClassChange(base, described); c.Kind == KindRelaxation {
		t.Fatalf("a description: %+v", c)
	}
	unset := base
	unset.Evidence = ""
	if c := ClassChange(base, unset); c.Kind == KindRelaxation {
		t.Fatalf("no evidence level is standard: %+v", c)
	}
}

// Dropping a required stage, or asking for less evidence, of a live policy runs it in shadow.
func TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding(t *testing.T) {
	strict := config.MergeClass{AllowedFiles: []string{"^a/.+$"}, DiffShape: "links-only", Evidence: "standard", Requires: []string{"tests"}}
	noStage, low := strict, strict
	noStage.Requires, low.Evidence = nil, "low"
	for name, next := range map[string]config.MergeClass{"requires removed": noStage, "evidence lowered": low} {
		t.Run(name, func(t *testing.T) {
			w, _, src := boundAuthorityRig()
			src.c.Policies["paths"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: strict}, Generation: 1}
			body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
			w.SeedLive("o/r", liveIn(w, string(body)), nil)
			w.Observe(t.Context(), "o/r", body)
			if s, err := w.Authority("o/r"); err != nil || !s.Classes["paths"].Class.Live {
				t.Fatalf("setup: %v %+v", err, s.Classes["paths"])
			}
			republish(w, src, "two", "paths", config.PolicySpec{MergeClass: next})
			if s, err := w.Authority("o/r"); err != nil || s.Classes["paths"].Class.Live {
				t.Fatalf("%v: still live %+v", err, s.Classes["paths"])
			}
		})
	}
}
