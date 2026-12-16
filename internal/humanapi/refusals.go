// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

// refusalEntry is the plain-language developer block for a closed refusal code.
type refusalEntry struct {
	Lines []string // first line is the headline; remaining lines explain what happened
	Next  string   // one step for the developer (never a tool name or an operator-only code outside "(setting: ...)")
}

// refusalCatalogue maps every everyday-tool refusal code to its plain-language block (Speak human D5).
var refusalCatalogue = map[string]refusalEntry{
	"planning_off": {
		Lines: []string{
			"Maku cannot plan this yet.",
			"Planning is turned off on this deployment.",
		},
		Next: "ask whoever runs Maku to turn it on (setting: `human.intake.plan.internal`).",
	},
	"access_off": {
		Lines: []string{
			"Maku cannot start tasks on this repository.",
			"Starting tasks is not enabled for your account on this deployment.",
		},
		Next: "ask whoever runs Maku to enable access (setting: `human.access.start`).",
	},
	"github_not_linked": {
		Lines: []string{
			"Your GitHub account is not linked to Maku.",
			"Maku needs your linked GitHub identity to act on your behalf.",
		},
		Next: "run `maku doctor` to get your GitHub link URL, then ask again.",
	},
	"task_not_found": {
		Lines: []string{
			"Maku could not find that task.",
			"Check the issue number, pull request number, or task id.",
		},
		Next: "ask what is waiting on you, or pass the full task id.",
	},
	"task_ambiguous": {
		Lines: []string{
			"More than one task matches that reference.",
		},
		Next: "name the specific issue number or task id.",
	},
	"issue_changed": {
		Lines: []string{
			"The task changed while you were answering.",
			"Nothing was written.",
		},
		Next: "check where the task stands and answer again if it still needs you.",
	},
	"not_watching": {
		Lines: []string{
			"Maku is not watching that repository.",
		},
		Next: "ask whoever runs Maku to onboard the repository.",
	},
	"rate_limited": {
		Lines: []string{
			"Maku is busy.",
			"Too many requests arrived at once.",
		},
		Next: "try again in a few seconds.",
	},
	"unavailable": {
		Lines: []string{
			"Maku is temporarily unavailable.",
		},
		Next: "try again in a moment; if it keeps failing, run `maku doctor`.",
	},
	"too_large": {
		Lines: []string{
			"That request is too large for Maku to accept.",
		},
		Next: "shorten the request or split it into smaller slices.",
	},
	"repository_not_allowed": {
		Lines: []string{
			"Maku cannot work on that repository.",
			"It is not in the allowed repository list for this deployment.",
		},
		Next: "ask whoever runs Maku to add the repository.",
	},
}

// refusalBlockResult builds a BlockResult (isError: true) for a catalogue code, appending optional
// extra lines (e.g. candidate tasks for task_ambiguous). Unknown codes fall back to unavailable.
func refusalBlockResult(code string, extraLines ...string) map[string]any {
	entry, ok := refusalCatalogue[code]
	if !ok {
		entry = refusalCatalogue["unavailable"]
	}
	lines := make([]string, 0, len(entry.Lines)+len(extraLines))
	lines = append(lines, entry.Lines...)
	lines = append(lines, extraLines...)
	block := roomview.Block(roomview.BlockIn{
		State: roomview.BlockRefused,
		Lines: lines,
		Next:  entry.Next,
	})
	return mcpwire.BlockResult(block, "", map[string]any{
		"state": string(roomview.BlockRefused),
		"code":  code,
	}, true)
}
