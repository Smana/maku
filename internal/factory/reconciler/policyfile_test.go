// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// The ownership file says which factory owns the repository and what may merge alone. No agent
// pull request that adds, changes, removes or moves it merges without a person, under either
// name, whatever the class allows and whether policy-bot is on: the name a repository does not
// use yet is the one an attacker would add.
func TestNoAgentPullRequestMergesThePolicyFile(t *testing.T) {
	const was, is = ".github/agent-factory.yaml", ".github/maku.yaml"
	open := config.Class{Live: true, AllowedFiles: []string{`.*`}, MaxPatchFiles: 9, MaxModifiedLines: 900}
	for name, stats := range map[string][]forge.FileStat{
		"edits the old name":         {{Path: was, Status: "modified", Additions: 1, Deletions: 1}},
		"edits the new name":         {{Path: is, Status: "modified", Additions: 1, Deletions: 1}},
		"adds the new name":          {{Path: is, Status: "added", Additions: 3}},
		"adds the old name":          {{Path: was, Status: "added", Additions: 3}},
		"puts a directory there":     {{Path: is + "/x", Status: "added", Additions: 1}},
		"moves old to new":           {{Path: is, Previous: was, Status: "renamed"}},
		"moves the file elsewhere":   {{Path: "docs/x.yaml", Previous: is, Status: "renamed"}},
		"removes the old name":       {{Path: was, Status: "removed", Deletions: 3}},
		"hides it among other files": {{Path: "docs/a.md", Status: "modified", Additions: 1}, {Path: is, Status: "added", Additions: 3}},
	} {
		for _, bot := range []bool{false, true} {
			for _, approved := range []bool{false, true} {
				in := approvedGateInputs()
				in.Cfg.Repositories[0].Merge.PolicyBot = &bot
				in.Cfg.Repositories[0].Classes["docs-links"] = open
				in.Stats = stats
				if !approved {
					in.PR.Reviews = nil
				}
				for how, d := range map[string]ArmDecision{
					"central": DecideArm(in),
					"bound":   decideUnder(in, gatePolicy{on: true, snap: snapshotOf(map[string]mergepolicy.Resolved{"docs-links": {Class: open}})}),
				} {
					if d.Verdict != "human" || d.Reason != "gate_path" {
						t.Errorf("%s, policy-bot %v, approved %v, %s: %s %s, want human gate_path", name, bot, approved, how, d.Verdict, d.Reason)
					}
				}
			}
		}
	}
}
