// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"errors"
	"regexp"
	"strings"

	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

// refusalEntry is the plain-language developer block for a closed refusal code.
type refusalEntry struct {
	Lines []string // first line is the headline; remaining lines explain what happened
	Next  string   // one step for the developer (never a tool name or an operator-only code outside "(setting: ...)")
	Agent string   // one sentence for the assistant, never shown to the developer
	// Detail appends the refusal's own text to Agent: a rule or a fact the broker wrote that the agent
	// needs to correct its call. Never set on an entry whose refusal text could carry another
	// person's words.
	Detail bool
}

// Agent sentences that several entries share.
const (
	agentStop  = "Show this block to the developer as it is and stop; do not retry."
	agentRetry = "Wait a moment and call again once; if it fails again, show this block and stop."
)

// refusalCatalogue maps every everyday-tool refusal code to its plain-language block (Speak human D5).
var refusalCatalogue = map[string]refusalEntry{
	"planning_off": {
		Lines: []string{
			"Maku cannot plan this yet.",
			"Planning is turned off on this deployment.",
		},
		Next:  "ask whoever runs Maku to turn it on (setting: `human.intake.plan.internal`).",
		Agent: agentStop,
	},
	"access_off": {
		Lines: []string{
			"Maku cannot start tasks on this repository.",
			"Starting tasks is not enabled for your account on this deployment.",
		},
		Next:  "ask whoever runs Maku to enable access (setting: `human.access.start`).",
		Agent: agentStop,
	},
	"github_not_linked": {
		Lines: []string{
			"Your GitHub account is not linked to Maku.",
			"Maku needs your linked GitHub identity to act on your behalf.",
		},
		Next:  "run `maku doctor` to get your GitHub link URL, then ask again.",
		Agent: "Show this block and stop until the developer says their GitHub account is linked.",
	},
	"task_not_found": {
		Lines: []string{
			"Maku could not find that task.",
			"Check the issue number, pull request number, or task id.",
		},
		Next:  "ask what is waiting on you, or pass the full task id.",
		Agent: "Never guess a task id: call inbox to find the task, or ask the developer which one they mean.",
	},
	"task_ambiguous": {
		Lines: []string{
			"More than one task matches that reference.",
		},
		Next:  "name the specific issue number or task id.",
		Agent: "Ask the developer which of these tasks they mean, never guess, then call again with its task id.",
	},
	"issue_changed": {
		Lines: []string{
			"The task changed while you were answering.",
			"Nothing was written.",
		},
		Next:  "check where the task stands and answer again if it still needs you.",
		Agent: "Call task to show where it stands before you try again.",
	},
	"not_watching": {
		Lines: []string{
			"Maku is not watching that repository.",
		},
		Next:   "ask whoever runs Maku to onboard the repository.",
		Agent:  agentStop,
		Detail: true,
	},
	"rate_limited": {
		Lines: []string{
			"Maku is busy.",
			"Too many requests arrived at once.",
		},
		Next:  "try again in a few seconds.",
		Agent: "Wait a few seconds, then call again once.",
	},
	"unavailable": {
		Lines: []string{
			"Maku is temporarily unavailable.",
		},
		Next:  "try again in a moment; if it keeps failing, run `maku doctor`.",
		Agent: agentRetry,
	},
	"too_large": {
		Lines: []string{
			"That request is too large for Maku to accept.",
		},
		Next:  "shorten the request or split it into smaller slices.",
		Agent: "Shorten the request, or split it, before you call again.",
	},
	"repository_not_allowed": {
		Lines: []string{
			"Maku cannot work on that repository.",
			"It is not in the allowed repository list for this deployment.",
		},
		Next:   "ask whoever runs Maku to add the repository.",
		Agent:  agentStop,
		Detail: true, // names an issue's repository, which the caller typed
	},
	"invalid_arguments": {
		Lines: []string{
			"Maku could not read that request.",
			"Something in it was missing or not in the form Maku expects.",
		},
		Next:   "ask again; your agent can correct the request.",
		Agent:  "Correct your arguments as the detail says and call again; do not show the detail to the developer.",
		Detail: true,
	},
	"not_permitted": {
		Lines: []string{
			"Maku cannot do that from here.",
			"Your role on this task does not allow it from your coding agent.",
		},
		Next:  "do it on the task page instead.",
		Agent: agentStop,
	},
	"invalid_answer": {
		Lines: []string{
			"Maku cannot record that answer.",
			"An answer is one line of text.",
		},
		Next:  "answer again in one line.",
		Agent: "Ask the developer for a one-line answer, then call again with it.",
	},
	"no_question": {
		Lines: []string{
			"This task has no open question to answer.",
		},
		Next:  "say what you want to tell it, and Maku leaves it as a note.",
		Agent: "Ask the developer what to tell the task, then call answer again with that text.",
	},
	"handoff_expired": {
		Lines: []string{
			"That plan has expired.",
			"Nothing was filed.",
		},
		Next:  "ask Maku to plan the work again.",
		Agent: "Call handoff again with the developer's request to make a new plan.",
	},
	"planning_unavailable": {
		Lines: []string{
			"Maku cannot plan work here.",
			"Planning and starting tasks are not set up on this deployment.",
		},
		Next:  "file the issue on GitHub instead, or ask whoever runs Maku to set planning up.",
		Agent: agentStop,
	},
	"planner_unavailable": {
		Lines: []string{
			"Maku could not finish the plan just now.",
		},
		Next:  "try again in a moment.",
		Agent: agentRetry,
	},
	"plan_changed": {
		Lines: []string{
			"The plan changed since it was shown.",
			"Nothing was filed.",
		},
		Next:  "look at the newer plan and confirm that one.",
		Agent: "Show the developer the current plan before you call start again.",
	},
	"plan_invalid": {
		Lines: []string{
			"Maku cannot file that plan.",
			"It is not in the shape Maku files.",
		},
		Next:   "ask Maku to plan it again.",
		Agent:  "Fix the plan as the detail says, or call handoff again; do not show the detail to the developer.",
		Detail: true,
	},
	"secret_in_request": {
		Lines: []string{
			"Maku will not send that request.",
			"It holds what looks like a secret.",
		},
		Next:  "remove the secret and ask again.",
		Agent: "Ask the developer to remove the secret; never repeat it.",
	},
	"repository_mismatch": {
		Lines: []string{
			"That plan is for a different repository.",
			"Nothing was filed.",
		},
		Next:   "start it from the plan's repository, or plan it again here.",
		Agent:  "Show this block and stop; never change the repository yourself.",
		Detail: true,
	},
	"repository_elsewhere": {
		Lines: []string{
			"That repository is not one this request can use.",
		},
		Next:   "hand it off from that repository, or name one of the repositories offered here.",
		Agent:  "Ask the developer which repository to use; the detail names the ones offered.",
		Detail: true,
	},
	"access_unverified": {
		Lines: []string{
			"Maku could not check your access on GitHub just now.",
		},
		Next:  "try again in a moment.",
		Agent: agentRetry,
	},
	"no_write": {
		Lines: []string{
			"You cannot write to that repository on GitHub.",
		},
		Next:   "ask for write access, or ask someone who has it to start the task.",
		Agent:  agentStop,
		Detail: true, // names an issue's repository, which the caller typed
	},
	"not_maintainer": {
		Lines: []string{
			"Only a maintainer of this repository can start a task.",
		},
		Next:  "file the issue on GitHub and ask a maintainer to start it.",
		Agent: agentStop,
	},
	"start_not_offered": {
		Lines: []string{
			"Maku does not start tasks on this repository from your coding agent.",
		},
		Next:  "ask whoever runs Maku to offer it (setting: `human.mcp.start`).",
		Agent: agentStop,
	},
	"daily_limit": {
		Lines: []string{
			"You have used today's plans.",
		},
		Next:  "try again after midnight UTC.",
		Agent: agentStop,
	},
	"project_unknown": {
		Lines: []string{
			"Maku could not find that project.",
			"It does not exist, or you cannot see it.",
		},
		Next:  "check the project, or hand the work off without one.",
		Agent: "Ask the developer which project they mean, or call handoff again without project.",
	},
	"project_closed": {
		Lines: []string{
			"That project is closed.",
			"Its umbrella issue is closed on GitHub.",
		},
		Next:  "reopen it on GitHub, or hand the work off without a project.",
		Agent: agentStop,
	},
	"project_paused": {
		Lines: []string{
			"That project is paused.",
			"Nothing new starts in it until someone resumes it.",
		},
		Next:  "resume it on its page, then ask again.",
		Agent: agentStop,
	},
	"meter_unpriced": {
		Lines: []string{
			"Maku cannot start a project here.",
			"A project starts within an amount, and this deployment has no model prices to count one with.",
		},
		Next:  "ask whoever runs Maku to set them (setting: `meter.prices`), or hand off one repository's issues at a time.",
		Agent: "Show this block. If the developer agrees, hand off each repository's issues on their own, without newProject.",
	},
	"edited_issue": {
		Lines: []string{
			"An issue of this plan was changed on GitHub after it was filed.",
			"Every issue is filed, and nothing is started.",
		},
		Next:   "read it on GitHub, then start the project from its page.",
		Agent:  agentStop,
		Detail: true, // names the issue
	},
	"update_maku": {
		Lines: []string{
			"This plan needs a newer `maku`.",
			"It makes a project or spans repositories, and this one would file it all in one.",
		},
		Next:   "update `maku`, then ask again.",
		Agent:  agentStop,
		Detail: true, // the plan's page, where it starts without maku
	},
	"project_other_owner": {
		Lines: []string{
			"That project belongs to a different GitHub owner.",
		},
		Next:  "hand the work off without a project, or name a project of the same owner.",
		Agent: agentStop,
	},
	"project_unavailable": {
		Lines: []string{
			"Maku cannot read projects right now.",
		},
		Next:  "try again in a moment, or hand the work off without a project.",
		Agent: agentRetry,
	},
	"projects_off": {
		Lines: []string{
			"Maku does not make projects on this deployment.",
			"Nothing was filed.",
		},
		Next:  "ask whoever runs Maku to turn projects on (setting: `projects.label`).",
		Agent: "Show this block. If the developer agrees, hand off each repository's issues on their own, without newProject.",
	},
	"project_read_only": {
		Lines: []string{
			"You can see this project but cannot add to it.",
			"Adding to a project needs write access to its repository.",
		},
		Next:   "ask someone with write access, or hand the work off without a project.",
		Agent:  agentStop,
		Detail: true, // names the umbrella's repository, which the caller reads already
	},
	"task_ended": {
		Lines: []string{
			"This task has ended.",
			"Nothing more can be changed on it.",
		},
		Next:  "hand off new work if there is more to do.",
		Agent: agentStop,
	},
	"no_run": {
		Lines: []string{
			"Nothing is running on this task right now.",
		},
		Next:  "check where the task stands.",
		Agent: "Call task to show where it stands.",
	},
	"note_gone": {
		Lines: []string{
			"That note is no longer queued.",
			"It was already sent, or withdrawn.",
		},
		Next:  "list the queued notes again.",
		Agent: "Call notes with action list before you change a note.",
	},
	"act_off": {
		Lines: []string{
			"Maku does not allow that from a coding agent on this deployment.",
		},
		Next:  "do it on the task page, or ask whoever runs Maku to allow it (setting: `human.roomActs`).",
		Agent: agentStop,
	},
	"refused": {
		Lines: []string{
			"Maku could not do that.",
		},
		Next:   "check where the task stands, or try again.",
		Agent:  "Show this block; the detail says why, for you alone.",
		Detail: true,
	},
}

// refusalAliases maps a refusal's own code, as a tool, the planner, the start route, projects or an
// act's ack spell it, to its catalogue entry. A code that is already an entry maps to itself.
var refusalAliases = map[string]string{
	// task references and room reads
	"unknown_room":   "task_not_found",
	"unknown_task":   "task_not_found",
	"ambiguous_room": "task_ambiguous",
	// the planner (intake's closed list)
	intake.ReasonPrivateRepository:         "planning_off",
	intake.ReasonNotLinked:                 "github_not_linked",
	intake.ReasonPlannerTimeout:            "planner_unavailable",
	intake.ReasonDailyPlansReached:         "daily_limit",
	intake.ReasonRepositoryUnverified:      "access_unverified",
	intake.ReasonRepositoryNotServedHere:   "not_watching",
	intake.ReasonRepositoryServedElsewhere: "repository_elsewhere",
	intake.ReasonRepositoryNotInCandidates: "repository_elsewhere",
	intake.ReasonInvalidDraft:              "plan_invalid",
	intake.ReasonUnresolvedMarker:          "plan_invalid",
	intake.ReasonInvalidDecisions:          "plan_invalid",
	intake.ReasonPlannerInvalid:            "plan_invalid",
	intake.ReasonInvalidClass:              "plan_invalid",
	intake.ReasonPlanTooLarge:              "too_large",
	intake.CatalogueUnavailable:            "unavailable",
	intake.ProfileUnknown:                  "invalid_arguments",
	intake.ProfileNotOffered:               "invalid_arguments",
	"invalid_plan":                         "plan_invalid",
	"bad_ref":                              "invalid_arguments",
	// the start route (issuedraft.go, handoff.go)
	startNotOffered:     "start_not_offered",
	startAccessUnwired:  "access_off",
	startUnverified:     "access_unverified",
	"start_unavailable": "planning_unavailable",
	"no_factory":        "planning_unavailable",
	// an act's ack (acts.go)
	rejectSealed:         "task_ended",
	rejectStaleEpoch:     "issue_changed",
	rejectConflict:       "issue_changed",
	rejectNoRunningRun:   "no_run",
	rejectNotQueued:      "note_gone",
	rejectRoomBusy:       "rate_limited",
	rejectSteerCap:       "rate_limited",
	rejectActNotEnabled:  "act_off",
	rejectBadAction:      "invalid_arguments",
	rejectNeedsPR:        "invalid_arguments",
	rejectNoFactory:      "unavailable",
	rejectLogUnavailable: "unavailable",
	rejectOverBudget:     "not_permitted",
	rejectDecided:        "issue_changed",
	rejectExpired:        "issue_changed",
	rejectFourEyes:       "not_permitted",
}

// refusalCodeRE is a closed refusal code as a tool error's prefix spells it.
var refusalCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// secretPrefix starts the one invalid_draft that is no shape problem: a draft that holds a secret.
const secretPrefix = "invalid_draft: it holds what looks like a secret"

// refusalCodeOf is err's catalogue code and its detail (the refusal's own text, code first). A
// refusal with no entry is "refused"; an error that is no refusal at all is "unavailable", its text
// kept out: it could echo a value.
func refusalCodeOf(err error) (code, detail string) {
	if ir, ok := errors.AsType[*intake.Refusal](err); ok && ir != nil {
		if strings.HasPrefix(ir.Error(), secretPrefix) {
			return "secret_in_request", ""
		}
		return catalogueCode(ir.Reason), ir.Error()
	}
	if _, ok := errors.AsType[ambiguousRef](err); ok {
		return "task_ambiguous", ""
	}
	switch {
	case errors.Is(err, errNoSuchRoom):
		return "task_not_found", ""
	case errors.Is(err, errAccessUnverified):
		return "access_unverified", ""
	case errors.Is(err, errRoomsUnavailable), errors.Is(err, errLogUnavailable), errors.Is(err, errLogUnreadable):
		return "unavailable", ""
	}
	te, ok := errors.AsType[toolError](err)
	if !ok {
		return "unavailable", ""
	}
	msg := string(te)
	switch {
	case msg == noPlannerLine:
		return "planning_unavailable", ""
	case strings.HasPrefix(msg, secretPrefix):
		return "secret_in_request", ""
	}
	head, rest, ok := strings.Cut(msg, ":")
	switch {
	case !ok || !refusalCodeRE.MatchString(head):
		return "refused", msg
	case head == "rejected":
		return catalogueCode(strings.TrimSpace(rest)), msg
	}
	return catalogueCode(head), msg
}

// catalogueCode is raw's catalogue entry: an alias, the entry of that name, else "refused".
func catalogueCode(raw string) string {
	if c, ok := refusalAliases[raw]; ok {
		return c
	}
	if _, ok := refusalCatalogue[raw]; ok {
		return raw
	}
	return "refused"
}

// refusalResultFor is err as a developer's refusal (Speak human D5): the catalogue's block for the
// person, its agent sentence for the assistant (with the detail when the entry carries one), and
// {state, code} as structuredContent. A task_ambiguous block lists the matching tasks.
func refusalResultFor(err error) map[string]any {
	code, detail := refusalCodeOf(err)
	var extra []string
	if amb, ok := errors.AsType[ambiguousRef](err); ok {
		for _, m := range amb.matches {
			extra = append(extra, roomview.CandidateLine(m.row.ID, m.row.Issue, m.row.Title, m.row.Repository))
		}
	}
	return refusalResult(code, detail, extra...)
}

// refusalBlockResult builds a BlockResult (isError: true) for a catalogue code, appending optional
// extra lines (e.g. candidate tasks for task_ambiguous). Unknown codes fall back to unavailable.
func refusalBlockResult(code string, extraLines ...string) map[string]any {
	return refusalResult(code, "", extraLines...)
}

func refusalResult(code, detail string, extraLines ...string) map[string]any {
	entry, ok := refusalCatalogue[code]
	if !ok {
		code, entry = "unavailable", refusalCatalogue["unavailable"]
	}
	lines := make([]string, 0, len(entry.Lines)+len(extraLines))
	lines = append(lines, entry.Lines...)
	lines = append(lines, extraLines...)
	block := roomview.Block(roomview.BlockIn{
		State: roomview.BlockRefused,
		Lines: lines,
		Next:  entry.Next,
	})
	agent := entry.Agent
	if entry.Detail && detail != "" {
		agent += " Detail: " + detail
	}
	return mcpwire.BlockResult(block, agent, map[string]any{
		"state": string(roomview.BlockRefused),
		"code":  code,
	}, true)
}
