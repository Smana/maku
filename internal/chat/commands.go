// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"fmt"
	"strings"
)

// Command is a top-level DM or mention command answered without any model: the phrase is matched
// exactly, so a sentence that merely contains one goes on to handoff planning.
type Command string

// The top-level commands.
const (
	CmdLink   Command = "link"
	CmdUnlink Command = "unlink"
	CmdHelp   Command = "help"
	CmdInbox  Command = "inbox"
	CmdTasks  Command = "tasks"
)

var commandPhrases = map[string]Command{
	"link": CmdLink, "unlink": CmdUnlink, "help": CmdHelp,
	"inbox": CmdInbox, "needs me": CmdInbox, "what needs me": CmdInbox,
	"my tasks": CmdTasks, "tasks": CmdTasks, "status": CmdTasks,
}

// TopLevel reports which command text is, ignoring case, surrounding and repeated whitespace and
// trailing . ! ? punctuation. The caller strips the bot mention first. An unknown phrase is not a
// command (false) and belongs to handoff planning. "status" maps to my tasks only at top level:
// inside a filed thread the caller routes "status" to that thread's room instead.
func TopLevel(text string) (Command, bool) {
	s := strings.ToLower(strings.Join(strings.Fields(text), " "))
	s = strings.TrimSpace(strings.TrimRight(s, ".!?"))
	c, ok := commandPhrases[s]
	return c, ok
}

// NeedsHome reports whether answering c needs the caller's Broker.Home read. link and unlink
// return their intent only: the side effect is the adapter's.
func (c Command) NeedsHome() bool { return c == CmdInbox || c == CmdTasks }

// Item is one listed need or room. Text is UNTRUSTED (a title or a need's words): the caller must
// render it inert, so no link, mention or broadcast in it fires. The Slack adapter follows its
// answerText convention: Slack's three escapes, one line, no control character; emphasis marks (*, _,
// ~, a single backtick) may still render, which carries no link or mention. URL is the Room UI link; Channel and
// Thread, when set, are the chat thread the room is followed in, for the caller to turn into a
// permalink.
type Item struct {
	Text    string
	URL     string
	Channel string
	Thread  string
}

// Reply is a command's answer, provider-agnostic. Text and Footer are fixed, trusted strings.
// Private is always true: these answers name the user's rooms across the workspace, so the adapter
// answers inline in a DM and whispers (DMs it) from a channel, never posting into the channel.
type Reply struct {
	Command Command
	Private bool
	Text    string
	Items   []Item
	Footer  string
}

const helpText = "I answer these without a model: `inbox` (what needs you), `my tasks` (your open rooms), " +
	"`link` and `unlink` (your GitHub account), `help`. Anything else is handed to the factory as a task.\n" +
	"In a filed task's thread: `status`, `needs me`, `what changed`, `the pull request`; and, for the task's " +
	"requester, `stop`, `retry`, `retry deeper`, `approve plan`, `split`, `steer: …`, `amend: …` and `answer: …`, " +
	"each behind a confirmation."

// Respond builds c's reply from home (ignored unless c.NeedsHome). For CmdLink and CmdUnlink the
// reply only carries the Command: the caller performs the link flow.
func Respond(c Command, home Home) Reply {
	r := Reply{Command: c, Private: true}
	switch c {
	case CmdHelp:
		r.Text = helpText
	case CmdInbox, CmdTasks:
		if !home.Linked {
			r.Text = "Your chat account is not linked to GitHub yet. Say `link` to link it."
			return r
		}
		if c == CmdInbox {
			inbox(&r, home)
		} else {
			tasks(&r, home)
		}
	}
	return r
}

func inbox(r *Reply, h Home) {
	if len(h.Needs) == 0 {
		r.Text = "Nothing needs you right now."
		return
	}
	r.Text = "Waiting on you:"
	for _, n := range h.Needs {
		r.Items = append(r.Items, Item{Text: n.What, URL: n.URL, Channel: n.Channel, Thread: n.Thread})
	}
	if h.NeedsMore > 0 {
		r.Footer = fmt.Sprintf("and %d more in the Room UI", h.NeedsMore)
	}
}

func tasks(r *Reply, h Home) {
	for _, rm := range h.Rooms {
		if rm.Restricted {
			continue // counted once, by the footer
		}
		parts := make([]string, 0, 3)
		for _, p := range []string{rm.Title, rm.Repository, rm.Phase} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			parts = append(parts, rm.Room)
		}
		r.Items = append(r.Items, Item{Text: strings.Join(parts, " | "), URL: rm.URL})
	}
	r.Text = "Your open rooms:"
	if len(r.Items) == 0 {
		r.Text = "You have no open rooms you can list here."
	}
	if h.RestrictedCount > 0 {
		r.Footer = fmt.Sprintf("%d restricted rooms, open them in the Room UI", h.RestrictedCount)
	}
}
