// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/mcpwire"
)

// promptArg is one optional prompt argument.
type promptArg struct{ name, description string }

// mcpPrompt is one /mcp prompt: a canned user message the client offers as a slash command.
type mcpPrompt struct {
	name, description string
	args              []promptArg
	text              func(args map[string]string) string
}

// orElse is v, or def when v is empty.
func orElse(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// refText is the developer's room reference made safe to quote in a code span: no backtick or
// control character, at most 80 runes.
func refText(s string) string {
	out := []rune{}
	for _, r := range s {
		if r == '`' || unicode.IsControl(r) {
			continue
		}
		if out = append(out, r); len(out) == 80 {
			break
		}
	}
	return strings.TrimSpace(string(out))
}

// promptVoice is the maku-handoff skill's "How to speak" rules, in the skill's own sentences (D8:
// one wording across carriers): every prompt carries them.
const promptVoice = "Every Maku tool answers with a block written for the developer. " +
	"Show the block unchanged. Do not reword it, translate it, shorten it or add a link. " +
	"Put one line of your own before it, in the language the developer writes in, saying in plain words what just happened. " +
	"Say nothing the block does not say: no estimate, no promise, no cause. " +
	"A part addressed to you (`next`, or a block marked for the assistant) is your instruction. Do what it says and never show it."

// handoffText is the handoff loop (UX1, UX2), in the sentences of the skill's "Hand work over" and
// "Follow it" sections: the broker's planner writes and holds the plan, the model passes the
// developer's words and answers, and only the developer's answer to start's form files the issue
// and starts the work.
func handoffText(what string) string {
	return "A short, concrete request: call `" + mcpwire.Handoff + "` at once with the developer's words, " + orElse(what, "the work we just discussed") +
		", word for word, as `text`. Never reword or shorten them. " +
		"Read no file first. Also pass `repository` (`owner/name`): the one the developer named, else the one `git remote get-url origin` prints. Never write the plan yourself. " +
		"An existing spec or design, or a multi-file feature: read the spec or the relevant files, settle blocking gaps one question at a time, " +
		"compile 1 to 20 CI-green PR slices in the Default Spec format, and call `" + mcpwire.Handoff + "` with `issues`. " +
		"In several repositories of one GitHub owner: one handoff. Give each issue its `repository`, and pass `project`, " +
		"or `newProject` (`title`, `body`) to make one in the handoff's own `repository`. " +
		promptVoice + " " +
		"It returns a question: ask the developer that one question with its recommendation, and show nothing else of the draft. " +
		"If your client has a tool for asking the developer a multiple-choice question, use it with two options, the recommendation and \"Accept the rest\"; " +
		"they can always type their own. Otherwise ask in plain text. Do not answer it yourself and do not add questions of your own. " +
		"Then call `" + mcpwire.Handoff + "` with its id and their answer exactly as they typed it, or with `acceptRest: true`. " +
		"It returns a ready plan: show the plan, then call `" + mcpwire.Start + "` at once with the id, in the same turn. " +
		"The form is the developer's confirmation: never ask \"do you want me to start it?\" first. " +
		"`" + mcpwire.Start + "` says the form was not answered or not confirmed: nothing was filed and the plan is kept. " +
		"Say so, and call `" + mcpwire.Start + "` again with the same id only when the developer asks. " +
		"A tool refuses: the part addressed to you is the one step. At most one retry, and only when it says so; otherwise show the block and stop. " +
		"Never reword the request to get past a refusal. " +
		"When `" + mcpwire.Start + "` says the work started: if your client can keep a tool call running in the background while the conversation goes on, " +
		"run `" + mcpwire.Wait + "` on the task that way at once, without being asked, and say you are following it. Call it again when it times out. " +
		"Otherwise do not wait. Say they can ask about it at any time. " +
		"Never apply a label, and never file anything without the developer answering the form."
}

// taskText is the task prompt: one call for where a task stands, or, with none named, the first one
// that needs the developer. A task is never claimed to exist before a tool has shown it.
func taskText(ref string) string {
	if ref != "" {
		return "Call `" + mcpwire.Task + "` with task `" + ref + "` (as written: Maku resolves #<issue>, PR #<n>, numbers and " +
			"title fragments, and says when several tasks match; ask the developer then, never guess). " + promptVoice
	}
	return "Call `" + mcpwire.Inbox + "`, take its first task, and call `" + mcpwire.Task + "` for it. " +
		"Never say a task exists before a tool has shown it. If nothing needs the developer, say so in one line. " + promptVoice
}

// mcpPrompts are the prompts a human's maku is offered; a sponsored principal has none.
var mcpPrompts = []mcpPrompt{
	{
		name: mcpwire.Handoff, description: "Hand a piece of work to Maku: a plan, its questions, then the start form.",
		args: []promptArg{{"what", "the work; default: the one just discussed"}},
		text: func(a map[string]string) string { return handoffText(a["what"]) },
	},
	{
		name: mcpwire.Task, description: "Where one task stands, what it needs and what changed since you last asked.",
		args: []promptArg{{"task", "a task id, #<issue>, PR #<n> or an issue number; default: the first task that needs you"}},
		text: func(a map[string]string) string { return taskText(refText(a["task"])) },
	},
	{
		name: mcpwire.Inbox, description: "What needs you across your tasks.",
		text: func(map[string]string) string {
			return "Call `" + mcpwire.Inbox + "`. If nothing needs the developer, say so in one line. " + promptVoice
		},
	},
}

// mcpPromptsList is prompts/list: a sponsored principal has no prompts, so its list is empty.
func mcpPromptsList(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	list := []map[string]any{}
	if !p.Sponsored {
		for _, pr := range mcpPrompts {
			args := []map[string]any{}
			for _, a := range pr.args {
				args = append(args, map[string]any{"name": a.name, "description": a.description, "required": false})
			}
			list = append(list, map[string]any{"name": pr.name, "description": pr.description, "arguments": args})
		}
	}
	mcpwire.WriteList(w, req.ID, map[string]any{"prompts": list})
}

// mcpPromptsGet is prompts/get: the named prompt's message, its arguments filled in. An unknown
// prompt or argument is invalid params.
func mcpPromptsGet(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	var g struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	bad := func(msg string) {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: msg})
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &g) != nil || g.Name == "" {
		bad("prompts/get takes {name, arguments}")
		return
	}
	i := slices.IndexFunc(mcpPrompts, func(pr mcpPrompt) bool { return pr.name == g.Name })
	if i < 0 || p.Sponsored {
		bad("unknown prompt: " + g.Name)
		return
	}
	pr := mcpPrompts[i]
	for k := range g.Arguments {
		if !slices.ContainsFunc(pr.args, func(a promptArg) bool { return a.name == k }) {
			bad("unknown argument: " + k)
			return
		}
	}
	mcpwire.Write(w, req.ID, map[string]any{"description": pr.description, "messages": []map[string]any{
		{"role": "user", "content": map[string]string{"type": "text", "text": pr.text(g.Arguments)}}}}, nil)
}
