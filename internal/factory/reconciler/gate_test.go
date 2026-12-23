// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// declaredClass is a class declaring every PR 1 condition, as dead-links will (MC1).
func declaredClass() config.Class {
	return config.Class{Live: true, AllowedFiles: []string{`^(docs|website/content)/.+\.md$`},
		ProtectedFiles: []string{`^docs/(superpowers|specs)/`}, ModifyOnly: true, MaxPatchFiles: 3, MaxModifiedLines: 20,
		DiffShape: "links-only", HoldoutChecks: []string{"External links 🔗"}, MaxPerDay: 1}
}

// gateInputs passes every condition of declaredClass: a green holdout from GitHub Actions and a
// one-line retarget, its diff read.
func gateInputs() ArmInputs {
	checks := green("SUCCESS")
	checks.Runs = append(checks.Runs, forge.Check{Name: "External links 🔗", State: "SUCCESS", App: forge.ActionsApp, Conclusion: "SUCCESS"})
	in := ArmInputs{PR: agentPR(), Checks: checks, Task: armTask("dead-links", "solo", ""), ReportedHead: head,
		Files: changed("[x](old.md)", "[x](new.md)"), DiffRead: true,
		Stats: []forge.FileStat{{Path: testFile, Status: "modified", Additions: 1, Deletions: 1}}}
	in.Cfg = armCfg()
	// The one policy of the repository, so each refusal is its own (MR1: the diff picks the policy).
	in.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"dead-links": declaredClass()}
	return in
}

// refused is the reason the decision's one candidate gave: a refusal is no_policy_matched (MR1),
// with the policy's own reason in considered=; any other decision's reason as it is.
func refused(d ArmDecision) string {
	if d.Reason == reasonNoPolicy && d.Rows.Considered != "" && !strings.Contains(d.Rows.Considered, ",") {
		_, reason, _ := strings.Cut(d.Rows.Considered, ":")
		return reason
	}
	return d.Reason
}

// Offline proof 2: each condition, failed alone, yields exactly its reason.
func TestEachDeclaredConditionRefusesAlone(t *testing.T) {
	if d := DecideArm(gateInputs()); d.Verdict != "arm" || d.Matched != "dead-links" {
		t.Fatalf("every condition holds: %+v", d)
	}
	for name, c := range map[string]struct {
		mutate          func(*ArmInputs)
		verdict, reason string
	}{
		"a file outside allowedFiles": {func(in *ArmInputs) {
			in.Stats = append(in.Stats, forge.FileStat{Path: "README.md", Status: "modified", Additions: 1})
		}, "human", "file_not_allowed"},
		"a protected file": {func(in *ArmInputs) { in.Stats[0].Path = "docs/specs/x.md" }, "human", "file_protected"},
		"an added file":    {func(in *ArmInputs) { in.Stats[0].Status = "added" }, "human", "file_added_or_deleted"},
		"a renamed file": {func(in *ArmInputs) { in.Stats[0].Status, in.Stats[0].Previous = "renamed", "docs/b.md" },
			"human", "file_added_or_deleted"},
		"four files": {func(in *ArmInputs) {
			for _, p := range []string{"docs/b.md", "docs/c.md", "docs/d.md"} {
				in.Stats = append(in.Stats, forge.FileStat{Path: p, Status: "modified"})
			}
		}, "human", "patch_too_large"},
		"21 lines":            {func(in *ArmInputs) { in.Stats[0].Additions = 20 }, "human", "patch_too_large"},
		"beyond link targets": {func(in *ArmInputs) { in.Files = changed("text.", "text, reworded.") }, "human", "class_mismatch"},
		"a page built to stall the reader": {func(in *ArmInputs) {
			in.Files = changed(strings.Repeat(">", 100_000)+"\n\n[x](old.md)", strings.Repeat(">", 100_000)+"\n\n[x](new.md)")
		}, "human", "class_mismatch"},
		"the holdout red":     {func(in *ArmInputs) { in.Checks.Runs[2].State = "FAILURE" }, "human", "holdout_red"},
		"the holdout skipped": {func(in *ArmInputs) { in.Checks.Runs[2].Conclusion = "SKIPPED" }, "human", "holdout_red"},
		"the holdout neutral": {func(in *ArmInputs) { in.Checks.Runs[2].Conclusion = "NEUTRAL" }, "human", "holdout_red"},
		"the holdout twice, the second red": {func(in *ArmInputs) {
			in.Checks.Runs = append(in.Checks.Runs, forge.Check{Name: "External links 🔗", State: "FAILURE", App: forge.ActionsApp, Conclusion: "FAILURE"})
		}, "human", "holdout_red"},
		"a rename from a protected file": {func(in *ArmInputs) {
			in.Stats[0].Status, in.Stats[0].Previous = "renamed", "docs/specs/x.md"
			in.Cfg.Current().Repositories[0].Classes["dead-links"] = withoutModifyOnly(in.Cfg.Current().Repositories[0].Classes["dead-links"])
		}, "human", "file_protected"},
		"the holdout foreign":  {func(in *ArmInputs) { in.Checks.Runs[2].App = 1 }, "human", "holdout_red"},
		"the holdout running":  {func(in *ArmInputs) { in.Checks.Runs[2].State = "PENDING" }, "wait", "holdout_pending"},
		"the holdout not seen": {func(in *ArmInputs) { in.Checks.Runs = in.Checks.Runs[:2] }, "wait", "holdout_pending"},
		"the class's day":      {func(in *ArmInputs) { in.ClassArmedToday = 1 }, "human", "auto_merge_cap"},
	} {
		t.Run(name, func(t *testing.T) {
			in := gateInputs()
			c.mutate(&in)
			d := DecideArm(in)
			matched := "dead-links"
			if d.Reason == reasonNoPolicy {
				matched = "" // no policy held: none is named, and the refusal is in considered=
			}
			if d.Verdict != c.verdict || refused(d) != c.reason || d.Matched != matched {
				t.Fatalf("got %+v, want %s/%s/%s", d, c.verdict, c.reason, matched)
			}
		})
	}
}

// A page can take seconds to parse, and a decision asks about it once a policy and once a grant.
func TestADecisionParsesItsDiffOnce(t *testing.T) {
	in := gateInputs()
	d := forge.Diff{Base: in.Files.Base, Head: in.Files.Head, Files: in.Stats}
	in.setDiff(parsed(d))
	if dec := DecideArm(in); dec.Verdict != "arm" {
		t.Fatalf("got %+v, want arm", dec)
	}
	d.Head[testFile] = "[x](https://example.com/)" // a second read would see it
	if m := in.linkMoves(); m.Violation != "" || !slices.Equal(m.Head[testFile], []string{"new.md"}) {
		t.Fatalf("the diff was parsed again: %+v", m)
	}
}

// The conditions on the diff hold until it is read: the first pass of awaitingCI decides
// without it, and the caller reads it once a policy is judged.
func TestDiffConditionsWaitForTheDiff(t *testing.T) {
	in := gateInputs()
	in.Stats, in.DiffRead = []forge.FileStat{{Path: "README.md", Status: "added", Additions: 99}}, false
	if d := DecideArm(in); d.Verdict != "arm" {
		t.Fatalf("an unread diff holds every condition on it: %+v", d)
	}
	in.DiffRead = true
	if d := DecideArm(in); refused(d) != "file_not_allowed" {
		t.Fatalf("read, it decides: %+v", d)
	}
}

// The base holds for a class that declares nothing: a class with nothing but a switch is decided by
// the base alone, and, with no shape, by a reviewer's approve (MR12).
func TestTheBaseHoldsForAClassThatDeclaresNothing(t *testing.T) {
	in := gateInputs()
	in.Task = armTask("dead-links", "pair", "approve")
	in.Cfg.Current().Repositories[0].Classes["dead-links"] = config.Class{Shadow: true}
	in.Stats, in.Files = []forge.FileStat{{Path: "README.md", Status: "added", Additions: 99}}, changed("a", "b")
	if d := DecideArm(in); d.Verdict != "shadow" || d.Reason != "shadow_would_arm" {
		t.Fatalf("no declared condition: the base alone decides, %+v", d)
	}
	in.Checks.Runs[1].State = "FAILURE"
	if d := DecideArm(in); d.Verdict != "ci_red" {
		t.Fatalf("the base still refuses: %+v", d)
	}
}

func withoutModifyOnly(cl config.Class) config.Class {
	cl.ModifyOnly = false
	return cl
}

// ReadsDiff and the conditions held until the diff is read are one list: a class declaring any
// condition on the diff must get its second pass, or the condition passes vacuously for ever.
func TestEveryConditionOnTheDiffMakesTheClassReadIt(t *testing.T) {
	declare := map[string]config.Class{
		"allowedFiles":     {AllowedFiles: []string{"^a$"}},
		"protectedFiles":   {ProtectedFiles: []string{"a"}},
		"modifyOnly":       {ModifyOnly: true},
		"maxPatchFiles":    {MaxPatchFiles: 1},
		"maxModifiedLines": {MaxModifiedLines: 1},
		"oracle":           {Oracle: &config.Oracle{}},
		"proof":            {DiffShape: "semver-patch", Proof: &config.Proof{}}, // never without a semver shape
	}
	for _, key := range onDiff {
		cl, ok := declare[key]
		if !ok {
			t.Fatalf("%s is held until the diff is read: add it here", key)
		}
		if !cl.ReadsDiff("x") {
			t.Errorf("%s declared, and ReadsDiff is false: the diff would never be read", key)
		}
	}
}

// allowedFiles matches whole paths: an alternation that passes the ^…$ shape check anchors each
// branch on one side only, and must not allow docs/a.md.sh.
func TestAllowedFilesAnchorsTheWholePattern(t *testing.T) {
	in := gateInputs()
	cl := declaredClass()
	cl.AllowedFiles = []string{`^docs/.+\.md|website/.+\.md$`}
	in.Cfg.Current().Repositories[0].Classes["dead-links"] = cl
	in.Stats[0].Path = "docs/a.md.sh"
	if d := DecideArm(in); refused(d) != "file_not_allowed" {
		t.Fatalf("a branch anchored on one side allowed %s: %+v", in.Stats[0].Path, d)
	}
	for _, p := range []string{"docs/a.md", "website/b.md"} {
		in.Stats[0].Path = p
		if d := DecideArm(in); d.Verdict != "arm" {
			t.Fatalf("%s is allowed: %+v", p, d)
		}
	}
}

// A rollup read in part may hide a failing run of a holdout's name or a required check: fail closed
// both at baseChecks (checks_truncated) and in holdoutChecks itself (holdout_red).
func TestATruncatedRollupRefusesTheHoldout(t *testing.T) {
	in := gateInputs()
	in.Checks.Truncated = true
	if reason, wait := holdoutChecks(declaredClass(), in); reason != "holdout_red" || wait {
		t.Fatalf("holdoutChecks = %q/%v, want holdout_red/false", reason, wait)
	}
	if d := DecideArm(in); d.Verdict != "human" || d.Reason != "checks_truncated" {
		t.Fatalf("DecideArm = %+v, want human/checks_truncated", d)
	}
}

// Steering on: no agent pull request changes a steering note (scoper SC3). Any changed path, or
// its previous one, under the steering directory refuses as steering_path; steering off reads
// no differently.
func TestASteeringNotePathRefuses(t *testing.T) {
	for name, mutate := range map[string]func(*ArmInputs){
		"a modified note": func(in *ArmInputs) {
			in.Stats = append(in.Stats, forge.FileStat{Path: ".github/agent-factory/steering/docs.md", Status: "modified"})
		},
		"a renamed-away note": func(in *ArmInputs) {
			in.Stats = append(in.Stats, forge.FileStat{Path: "docs/x.md", Previous: ".github/agent-factory/steering/docs.md", Status: "renamed"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := gateInputs()
			mutate(&in)
			if d := DecideArm(in); d.Verdict != "arm" && d.Verdict != "human" {
				t.Fatalf("steering off: %+v", d)
			}
			in.Cfg.Current().Loops = map[string]config.Loop{"default": {Scope: config.ScopeSteering}}
			if d := DecideArm(in); d.Verdict != "human" || d.Reason != "steering_path" {
				t.Fatalf("steering on: %+v", d)
			}
			in = gateInputs()
			in.Cfg.Current().Loops = map[string]config.Loop{"default": {Scope: config.ScopeSteering}}
			if d := DecideArm(in); d.Verdict != "arm" {
				t.Fatalf("a clean diff still arms: %+v", d)
			}
		})
	}
}
