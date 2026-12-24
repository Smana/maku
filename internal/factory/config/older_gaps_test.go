// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A class the config file declares passes no binding: the guardrails and the repository's Flux source
// reach it at Parse, as finish gives them to a bound one.
func TestAnInlineClassIsUnderTheGuardrails(t *testing.T) {
	raw := withClasses(t, "docs-links: {}\n  revert: {}\n  x: {live: true, diffShape: links-only, maxPatchFiles: 50, maxModifiedLines: 12, protectedFiles: ['^keep/'], monitor: {followUpWindow: 168h, flux: {within: 1h}}}\n  z: {shadow: true, diffShape: links-only, monitor: {followUpWindow: 168h, flux: {source: a/b, within: 1h}}}")
	raw = strings.Replace(raw, "      maxPerDay: 10\n", "      maxPerDay: 10\n      fluxSource: flux-system/flux-system\n", 1)
	raw = strings.Replace(raw, "repositories:", "mergeGuardrails: {maxPerDay: 2, protectedFiles: ['^infra/'], mandatoryChecks: [scan]}\nrepositories:", 1)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	classes := cfg.RepositoryFor("Smana/cloud-native-ref").Classes
	x := classes["x"]
	if x.MaxPatchFiles != DefaultGuardrailMaxPatchFiles || x.MaxModifiedLines != 12 || x.MaxPerDay != 2 {
		t.Fatalf("caps %d %d %d", x.MaxPatchFiles, x.MaxModifiedLines, x.MaxPerDay)
	}
	for _, p := range append(DefaultProtectedFiles(), "^keep/", "^infra/") {
		if !slices.Contains(x.ProtectedFiles, p) {
			t.Errorf("%s is not protected: %q", p, x.ProtectedFiles)
		}
	}
	if !slices.Contains(x.HoldoutChecks, "scan") || !x.Live {
		t.Fatalf("holdouts %q live %v", x.HoldoutChecks, x.Live)
	}
	if got := x.Monitor.Flux.Source; got != "flux-system/flux-system" {
		t.Errorf("flux source %q", got)
	}
	if got := classes["z"].Monitor.Flux.Source; got != "a/b" {
		t.Errorf("a written flux source became %q", got)
	}
	if r := classes["revert"]; len(r.ProtectedFiles) != 0 || r.MaxPatchFiles != 0 {
		t.Errorf("revert is a switch, not a policy: %+v", r)
	}
	var lowered []string
	for _, w := range cfg.Warnings {
		if strings.Contains(w, "guardrail") {
			lowered = append(lowered, w)
		}
	}
	if len(lowered) != 1 || !strings.Contains(lowered[0], "class x") || !strings.Contains(lowered[0], "maxPatchFiles 50") {
		t.Fatalf("warnings %q", lowered)
	}
}

// 0s once meant no bound, which held a pull request, and its slot, for ever.
func TestAZeroCIWaitIsTheDefault(t *testing.T) {
	cfg, err := Parse([]byte(strings.Replace(good, "revertWindow: 168h", "revertWindow: 168h\n      awaitingCIFor: 0s", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if d := cfg.Repos()[0].Merge.AwaitingCIBound(); d != 24*time.Hour {
		t.Fatalf("bound %v", d)
	}
	if !slices.ContainsFunc(cfg.Warnings, func(w string) bool {
		return strings.Contains(w, "awaitingCIFor") && strings.Contains(w, "Smana/cloud-native-ref")
	}) {
		t.Fatalf("warnings %q", cfg.Warnings)
	}
}

// GitHub compares labels without case, so an agent offered Factory/Ready would put factory/ready. Such an
// entry is left out, not refused: the factory started with it before.
func TestTheLabelAllowlistIgnoresCase(t *testing.T) {
	cfg, err := Parse([]byte(good + "hardening: {labelAllowlist: [Factory/live, bug, FACTORY/ready, Docs-Links]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	left := 0
	for _, w := range cfg.Warnings {
		if strings.Contains(w, "hardening.labelAllowlist") {
			left++
		}
	}
	if got := cfg.Hardening.LabelAllowlist; !slices.Equal(got, []string{"bug"}) || left != 3 {
		t.Fatalf("%q, %d warnings", got, left)
	}
}

// A guardrail under what an oracle class needs lowers its findings, or turns it off; the factory starts.
func TestAGuardrailUnderAnOracleClassStillStarts(t *testing.T) {
	for limit, c := range map[string]struct {
		findings, lines int
		shadow          bool
	}{"10": {5, 10, true}, "1": {1, 2, false}, "300": {10, 20, true}} {
		t.Run(limit, func(t *testing.T) {
			raw := withClasses(t, "docs-links: {}\n  revert: {}\n  x: {shadow: true, allowedFiles: ['^docs/.+$'], modifyOnly: true, maxModifiedLines: 20, diffShape: links-only, holdoutChecks: [links], oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}")
			cfg, err := Parse([]byte(strings.Replace(raw, "repositories:", "mergeGuardrails: {maxModifiedLines: "+limit+"}\nrepositories:", 1)))
			if err != nil {
				t.Fatal(err)
			}
			x := cfg.RepositoryFor("Smana/cloud-native-ref").Classes["x"]
			if x.Oracle.MaxFindings != c.findings || x.MaxModifiedLines != c.lines || x.Shadow != c.shadow {
				t.Fatalf("findings %d lines %d shadow %v", x.Oracle.MaxFindings, x.MaxModifiedLines, x.Shadow)
			}
		})
	}
}
