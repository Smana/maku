// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
)

// Skills design D14 and D22: a skill request's pull request is held for a human, always. It reads
// skill_path on the select path (DecideArm) and on the one-policy path (decide), whether the skill
// class has no merge policy, a live one or a shadow one (ruling R4). Its pull request touches only
// .agents/skills/.
func TestASkillRequestsPullRequestIsHeldForAHuman(t *testing.T) {
	stats := []forge.FileStat{{Path: ".agents/skills/chart-changes/SKILL.md"}}
	skillClass := func(live bool) *config.Class {
		return &config.Class{Live: live, Shadow: !live, AllowedFiles: []string{`\.agents/.+`}}
	}
	for name, decideOn := range map[string]func(ArmInputs) ArmDecision{
		"select path":                    DecideArm,
		"one policy, none for the class": func(in ArmInputs) ArmDecision { return DecideArmUnder(in, nil, nil) },
		"one policy, a live class":       func(in ArmInputs) ArmDecision { return DecideArmUnder(in, skillClass(true), nil) },
		"one policy, a shadow class":     func(in ArmInputs) ArmDecision { return DecideArmUnder(in, skillClass(false), nil) },
	} {
		t.Run(name, func(t *testing.T) {
			in := upkeepPathInputs(t, stats, false, "")
			in.Task.Spec.PredictedClass = "skill"
			if d := decideOn(in); d.Verdict != "human" || d.Reason != "skill_path" {
				t.Fatalf("got %+v, want human/skill_path", d)
			}
		})
	}
}

// R8: the gate that holds a skill request's pull request for a human posts the reference check at
// the head it hands off, and counts nothing: the count is detectPR's.
func TestTheGateChecksASkillRequestsReferencesAtTheHeadItHandsOff(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	count := &fakeSkillCount{}
	g.r.SkillMetrics = count
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass = "skill"
		tk.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: "generate", Sentence: "How to change a chart"}
	})
	g.f.SetFiles(nil, map[string]string{".agents/skills/chart-changes/SKILL.md": "---\nname: chart-changes\n---\n"})
	g.f.SetPullFiles(12, forge.FilePatch{Path: ".agents/skills/chart-changes/SKILL.md", Status: "added"})
	g.f.SetChecks(12, green("SUCCESS"))

	tk := g.reconcile(t, "3buqdlot", 1)

	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "skill_path" {
		t.Fatalf("got %s/%s, want AwaitingHuman/skill_path", tk.Status.Phase, tk.Status.Reason)
	}
	comments, _ := g.f.RecentComments(t.Context(), 12)
	if !slices.ContainsFunc(comments, func(c forge.Comment) bool { return strings.Contains(c.Body, "**Skill references** at `abc`") }) {
		t.Fatalf("no reference check among %+v", comments)
	}
	if len(count.got) != 0 {
		t.Fatalf("counted %v at the gate", count.got)
	}
}

// D22, any path: no decision arms a pull request whose diff it did not read, so no head that
// touches .agents/skills/ is armed. Two arms used to skip the read: the one-policy path on a class
// with no condition on the diff (the unbounded revert class MR6 exempts), and a maintainer's
// approval with policy-bot on. Each reads the diff now; without a skill the decision is unchanged.
func TestNoArmSkipsTheDiffOfASkillChange(t *testing.T) {
	skill := map[string]string{".agents/skills/chart-changes/SKILL.md": "---\nname: chart-changes\n---\n"}
	docs := map[string]string{testFile: "[x](new.md)"}
	for name, c := range map[string]struct {
		approved bool
		head     map[string]string
		armed    bool
		reason   string
	}{
		"revert class, a skill":              {false, skill, false, "skill_path"},
		"revert class, no skill":             {false, docs, true, ""},
		"approved with policy-bot, a skill":  {true, skill, false, "skill_path"},
		"approved with policy-bot, no skill": {true, docs, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			repo := &g.r.Cfg.Current().Repositories[0]
			g.f.SetFiles(map[string]string{testFile: "[x](old.md)"}, c.head)
			g.f.SetChecks(12, green("SUCCESS"))
			if c.approved { // the approval is there at the first decision: front arms on it
				repo.Merge.ApproveToMerge = true // policy-bot stays on: mergeRig's default
				approve(g, t, 77, "abc")
				g.approvalSettles()
			} else {
				g.patch(t, func(tk *v1alpha1.Task) { // the one-policy path on the unbounded revert class
					tk.Spec.PredictedClass, tk.Spec.Template = "revert", "pair"
					tk.Spec.Findings = []v1alpha1.Finding{{File: testFile, URL: "old.md"}}
					tk.Status.Verdict = "approve"
					tk.Status.Runs = append(tk.Status.Runs,
						v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", Phase: "Succeeded", Verdict: "approve", HeadSHA: "abc"})
				})
			}
			tk := g.reconcile(t, "3buqdlot", 1)
			if armed := len(g.f.Armed()) != 0 || tk.Status.Phase == v1alpha1.PhaseAutoMerging; armed != c.armed {
				t.Fatalf("armed=%v (%s/%s %v), want %v", armed, tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.armed)
			}
			if !c.armed && tk.Status.Reason != c.reason {
				t.Fatalf("held as %s/%s, want %s", tk.Status.Phase, tk.Status.Reason, c.reason)
			}
		})
	}
}

// D22, any path: the merger's green revert reads its diff too. One that touches .agents/skills/,
// or whose diff cannot be read whole, stays with a maintainer; any other merges at its head.
func TestAGreenRevertOfASkillChangeIsNotMerged(t *testing.T) {
	for name, c := range map[string]struct {
		head   map[string]string
		err    error
		merged bool
	}{
		"a skill":          {head: map[string]string{".agents/skills/chart-changes/SKILL.md": "x"}},
		"a diff too large": {head: map[string]string{testFile: "y"}, err: forge.ErrDiffTooLarge},
		"no skill":         {head: map[string]string{testFile: "y"}, merged: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseReverted)
			pr := forge.PR{Number: 901, NodeID: "PR_revert", State: "OPEN", Author: "ogenki-agent-merger[bot]", BaseRef: "main",
				HeadRef: "revert-12-head", HeadSHA: "r1"}
			g.f.SetPR(pr)
			g.f.SetActivity(pr.HeadRef, forge.Push{Type: "branch_creation", Actor: "ogenki-agent-merger[bot]", After: "r1"})
			g.f.SetChecks(901, green("SUCCESS"))
			g.f.SetFiles(map[string]string{testFile: "x"}, c.head)
			if c.err != nil {
				g.f.SetDiffError(c.err)
			}
			var tk v1alpha1.Task
			_ = g.c.Get(t.Context(), keyFor("3buqdlot"), &tk)
			tk.Status.PullRequest.RevertNumber, tk.Status.PullRequest.RevertHeadSHA = 901, "r1"
			merged, err := g.r.mergeGreenRevert(t.Context(), g.r.Cfg.Current(), &tk, pr)
			if err != nil || merged != c.merged || (len(g.f.Armed()) != 0) != c.merged {
				t.Fatalf("merged %v err %v calls %q, want merged %v", merged, err, g.f.Armed(), c.merged)
			}
		})
	}
}

// D22 on Final review I1's path: an approved head too large to compare is read on GitHub's list
// of its files. A skill on the list, or a list cut at GitHub's cap, is never armed.
func TestAnApprovedPatchTooLargeIsReadOnItsFileList(t *testing.T) {
	for name, c := range map[string]struct {
		files  []forge.FilePatch
		err    error
		reason string
	}{
		"a skill on the list":   {files: []forge.FilePatch{{Path: ".agents/skills/chart-changes/SKILL.md", Status: "added"}}, reason: "skill_path"},
		"a rename from a skill": {files: []forge.FilePatch{{Path: "docs/x.md", Previous: ".agents/skills/a/SKILL.md", Status: "renamed"}}, reason: "skill_path"},
		"a list cut at its cap": {err: fmt.Errorf("wrapped: %w", forge.ErrDiffTooLarge), reason: "patch_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.f.SetDiffError(fmt.Errorf("wrapped: %w", forge.ErrDiffTooLarge))
			g.f.SetPullFiles(12, c.files...)
			g.f.FailPullFiles(12, c.err)
			g.f.SetChecks(12, green("SUCCESS"))
			approve(g, t, 77, "abc")
			g.approvalSettles()
			tk := g.reconcile(t, "3buqdlot", 1)
			if len(g.f.Armed()) != 0 || tk.Status.Reason != c.reason {
				t.Fatalf("%s/%s armed %v, want held as %s", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.reason)
			}
		})
	}
}

// Final review I1 again, on a file the contents API cannot inline (over 1 MB, a symlink, a
// submodule): an approved head is decided on GitHub's list of its files, as a head too large to
// compare is. Without a skill it arms on the approval; with one it is held for a human.
func TestAnApprovedHeadWithAnUnreadableFileIsReadOnItsFileList(t *testing.T) {
	for name, c := range map[string]struct {
		files  []forge.FilePatch
		armed  bool
		reason string
	}{
		"no skill":              {files: []forge.FilePatch{{Path: "docs/assets/run.webp", Status: "modified"}}, armed: true},
		"a skill on the list":   {files: []forge.FilePatch{{Path: "docs/assets/run.webp", Status: "modified"}, {Path: ".agents/skills/a/SKILL.md", Status: "added"}}, reason: "skill_path"},
		"a rename from a skill": {files: []forge.FilePatch{{Path: "docs/x.md", Previous: ".agents/skills/a/SKILL.md", Status: "renamed"}}, reason: "skill_path"},
		".agents symlink":       {files: []forge.FilePatch{{Path: ".agents", Status: "added"}}, reason: "skill_path"},
		"rename from .agents":   {files: []forge.FilePatch{{Path: "docs/x.md", Previous: ".agents", Status: "renamed"}}, reason: "skill_path"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true // policy-bot stays on: mergeRig's default
			g.f.SetDiffError(fmt.Errorf("wrapped: %w", forge.ErrNotAFile))
			g.f.SetPullFiles(12, c.files...)
			g.f.SetChecks(12, green("SUCCESS"))
			approve(g, t, 77, "abc")
			g.approvalSettles()
			tk := g.reconcile(t, "3buqdlot", 1)
			if armed := len(g.f.Armed()) != 0 || tk.Status.Phase == v1alpha1.PhaseAutoMerging; armed != c.armed {
				t.Fatalf("armed=%v (%s/%s %v), want %v", armed, tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.armed)
			}
			if !c.armed && tk.Status.Reason != c.reason {
				t.Fatalf("held as %s/%s, want %s", tk.Status.Phase, tk.Status.Reason, c.reason)
			}
		})
	}
}

// D45, S1, C2 (preflight R6): a skill pull request whose maku/skill-scan failed reads
// skill_security, before skill_path, on both paths that hold a skill change: the class path
// (DecideArm's select path, Matched ""; the one-policy path, Matched the class) and the approved
// head's gate path (Matched "gate"). The status counts only
// from the merger App: a success anyone else posted holds too. Absent or the merger's pending reads
// skill_path.
func TestAFailedSkillScanHoldsAsSkillSecurity(t *testing.T) {
	stats := []forge.FileStat{{Path: ".agents/skills/chart-changes/SKILL.md"}}
	const merger = "ogenki-agent-merger[bot]"
	for name, c := range map[string]struct {
		statuses []forge.Status
		want     string
	}{
		"a failed scan":                {[]forge.Status{{Context: skillscan.StatusContext, State: "FAILURE", Creator: merger}}, "skill_security"},
		"a scan in error":              {[]forge.Status{{Context: skillscan.StatusContext, State: "ERROR", Creator: merger}}, "skill_security"},
		"a failed scan, REST's casing": {[]forge.Status{{Context: skillscan.StatusContext, State: "failure", Creator: merger}}, "skill_security"},
		"a passed scan":                {[]forge.Status{{Context: skillscan.StatusContext, State: "SUCCESS", Creator: merger}}, "skill_path"},
		"not yet scanned":              {nil, "skill_path"},
		"a scan pending":               {[]forge.Status{{Context: skillscan.StatusContext, State: "PENDING", Creator: merger}}, "skill_path"},
		"a foreign success (C2)":       {[]forge.Status{{Context: skillscan.StatusContext, State: "SUCCESS", Creator: "someone-else"}}, "skill_security"},
		"the merger's, another casing": {[]forge.Status{{Context: skillscan.StatusContext, State: "SUCCESS", Creator: "Ogenki-Agent-Merger[bot]"}}, "skill_path"},
	} {
		inputs := func(t *testing.T) ArmInputs {
			in := upkeepPathInputs(t, stats, false, "")
			in.Cfg.Repositories[0].Merge.MergerLogin = merger
			in.Checks.Statuses = append(in.Checks.Statuses, c.statuses...)
			return in
		}
		t.Run(name+", the select path", func(t *testing.T) {
			if d := DecideArm(inputs(t)); d.Verdict != "human" || d.Reason != c.want || d.Matched != "" {
				t.Fatalf("got %+v, want human/%s matched nothing", d, c.want)
			}
		})
		t.Run(name+", the one-policy path", func(t *testing.T) {
			if d := DecideArmUnder(inputs(t), nil, nil); d.Verdict != "human" || d.Reason != c.want || d.Matched != "docs" {
				t.Fatalf("got %+v, want human/%s matched docs", d, c.want)
			}
		})
		t.Run(name+", the gate path", func(t *testing.T) {
			in := inputs(t)
			rc := &in.Cfg.Repositories[0]
			d := withGatePath(ArmDecision{Verdict: "arm", Reason: "maintainer_approved"}, in, rc, nil)
			if d.Verdict != "human" || d.Reason != c.want || d.Matched != "gate" {
				t.Fatalf("got %+v, want human/%s matched gate", d, c.want)
			}
		})
	}
}

// Security M1: touching .agents itself (e.g. a symlink .agents -> alt) is held as a skill path,
// matching skillscan/watcher.go, while an ordinary file under .agents/ outside .agents/skills/ is not.
func TestTouchesSkillsMatchesAgentsParent(t *testing.T) {
	for name, tc := range map[string]struct {
		stats []forge.FileStat
		want  bool
	}{
		".agents itself":            {[]forge.FileStat{{Path: ".agents"}}, true},
		"renamed from .agents":      {[]forge.FileStat{{Path: "alt", Previous: ".agents"}}, true},
		".agents/skills itself":     {[]forge.FileStat{{Path: ".agents/skills"}}, true},
		"file under .agents/skills": {[]forge.FileStat{{Path: ".agents/skills/a/SKILL.md"}}, true},
		"sibling under .agents":     {[]forge.FileStat{{Path: ".agents/README.md"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := touchesSkills(tc.stats); got != tc.want {
				t.Fatalf("touchesSkills(%+v) = %v, want %v", tc.stats, got, tc.want)
			}
		})
	}
	in := upkeepPathInputs(t, []forge.FileStat{{Path: ".agents"}}, false, "")
	if d := DecideArm(in); d.Verdict != "human" || d.Reason != "skill_path" {
		t.Fatalf("DecideArm(.agents) = %+v, want human/skill_path", d)
	}
}
