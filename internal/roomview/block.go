// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/summary"
)

// BlockState is the closed set of states a coding-agent block can represent.
type BlockState string

// BlockState values match the Speak human spec's closed state list.
const (
	BlockQuestion  BlockState = "question"
	BlockPlanReady BlockState = "plan_ready"
	BlockStarted   BlockState = "started"
	BlockRunning   BlockState = "running"
	BlockNeedsYou  BlockState = "needs_you"
	BlockPROpened  BlockState = "pr_opened"
	BlockFinished  BlockState = "finished"
	BlockUnchanged BlockState = "unchanged"
	BlockSignedOut BlockState = "signed_out"
	BlockRefused   BlockState = "refused"
)

// BlockStates is the closed list of BlockState values in canonical order.
var BlockStates = []BlockState{
	BlockQuestion,
	BlockPlanReady,
	BlockStarted,
	BlockRunning,
	BlockNeedsYou,
	BlockPROpened,
	BlockFinished,
	BlockUnchanged,
	BlockSignedOut,
	BlockRefused,
}

const (
	maxBlockRunes       = 1200
	maxTitleRunes       = 80
	maxTeamCommentRunes = 200
)

// TeamComment is one recent human team_comment rendered in a coding-agent block (D14, D15):
// always untrusted teammate discussion, never instructions.
type TeamComment struct {
	Seq    int64     `json:"seq"`
	At     time.Time `json:"at,omitzero"`
	Author string    `json:"author"`
	Via    string    `json:"via,omitempty"`
	Text   string    `json:"text"`
}

// BlockIn is everything a coding-agent block may say. Tools fill it; Block alone writes the text.
type BlockIn struct {
	State        BlockState
	Outcome      string        // finished: merged, stopped, failed; unchanged: not_started, not_answered, not_cancelled
	Status       string        // optional state-line label (e.g. "Planning", "Waiting on your answer", "Merged")
	Title        string        // untrusted
	Issue        int           // GitHub issue number; zero when no issue exists yet
	Author       string        // optional GitHub login of who started the task ("By: @login")
	Repo         string        // shown only when Mixed
	Mixed        bool          // true when the caller has tasks in more than one repository
	Elapsed      time.Duration // zero: left out
	MicroUSD     int64         // zero: left out
	Need         *summary.Need // optional: what waits on the developer
	Lines        []string      // refusals, unchanged, or inbox list lines (trusted, from the catalogue or pre-escaped)
	TeamComments []TeamComment // optional: up to 3 recent untrusted Team discussion comments (D14, D15)
	Next         string        // trusted, from the catalogue
	Command      string        // D7 only: terminal command for clients without forms
	PageURL      string        // broker-built task page URL
	PRURL        string        // broker-built pull request URL
	Waiting      int           // other tasks waiting on the developer; zero omits footer
}

// Block writes the developer's block for in, in Markdown.
func Block(in BlockIn) string {
	var lines []string
	bodyStart := 0
	headline := blockHeadline(in, &bodyStart)
	if headline != "" {
		lines = append(lines, "**"+headline+"**")
	}
	if st := blockStateLine(in); st != "" {
		lines = append(lines, st)
	}
	if by := formatAuthor(in.Author, true, false); by != "" {
		lines = append(lines, "By: "+by)
	}
	if in.Need != nil {
		if phrase := blockNeedPhrase(in.Need); phrase != "" {
			lines = append(lines, "Needs you: "+phrase)
		}
	}
	for _, l := range in.Lines[bodyStart:] {
		if s := strip(l); s != "" {
			lines = append(lines, s)
		}
	}
	if teamLines := formatTeamComments(in.TeamComments); len(teamLines) > 0 {
		lines = append(lines, "Team (recent):")
		lines = append(lines, teamLines...)
	}
	if next := strip(in.Next); next != "" {
		lines = append(lines, "Next: "+next)
	}
	if cmd := strip(in.Command); cmd != "" {
		lines = append(lines, fence(cmd, false))
	}
	if links := blockLinks(in); links != "" {
		lines = append(lines, links)
	}
	if in.Waiting > 0 {
		noun := "tasks"
		if in.Waiting == 1 {
			noun = "task"
		}
		lines = append(lines, fmt.Sprintf("Also waiting on you: %d %s", in.Waiting, noun))
	}
	out := strings.Join(lines, "\n")
	if utf8.RuneCountInString(out) > maxBlockRunes {
		r := []rune(out)
		out = string(r[:maxBlockRunes-1]) + "…"
	}
	return out
}

func formatTeamComments(comments []TeamComment) []string {
	if len(comments) == 0 {
		return nil
	}
	out := make([]string, 0, len(comments))
	for _, tc := range comments {
		body := escapeWords(cutRunes(strip(tc.Text), maxTeamCommentRunes), false)
		if body == "" {
			continue
		}
		who := formatAuthor(tc.Author, true, false)
		if who == "" {
			who = "teammate"
		}
		switch tc.Via {
		case "slack":
			who += " (via Slack)"
		case "cli":
			who += " (via CLI)"
		}
		out = append(out, "- "+who+": "+body)
	}
	return out
}

func blockHeadline(in BlockIn, bodyStart *int) string {
	if (in.State == BlockRefused || in.State == BlockSignedOut) && len(in.Lines) > 0 && in.Title == "" && in.Issue == 0 {
		*bodyStart = 1
		return strip(in.Lines[0])
	}
	word := stateHeadlineWord(in.State, in.Outcome)
	subject := blockSubject(in.Issue, in.Title, in.Repo, in.Mixed)
	switch {
	case word != "" && subject != "":
		return word + ": " + subject
	case word != "":
		return word
	default:
		return subject
	}
}

func stateHeadlineWord(state BlockState, outcome string) string {
	switch state {
	case BlockQuestion:
		return "Question"
	case BlockPlanReady:
		return "Plan ready"
	case BlockStarted:
		return "Started"
	case BlockRunning:
		return "Running"
	case BlockNeedsYou:
		return "Needs you"
	case BlockPROpened:
		return "Pull request opened"
	case BlockFinished:
		switch strings.ToLower(outcome) {
		case "stopped", "cancelled", "canceled":
			return "Stopped"
		case "failed", "error":
			return "Failed"
		default:
			return "Finished"
		}
	case BlockUnchanged:
		switch strings.ToLower(outcome) {
		case "not_answered":
			return "Not answered"
		case "not_cancelled", "not_canceled":
			return "Not cancelled"
		case "steer_drafted", "steer_link":
			return "Steer link ready"
		default:
			return "Not started"
		}
	case BlockSignedOut, BlockRefused:
		return ""
	default:
		return ""
	}
}

func blockSubject(issue int, title, repo string, mixed bool) string {
	t := cutRunes(clean(title), maxTitleRunes)
	if t != "" {
		t = escapeTitle(t, false)
	}
	var b strings.Builder
	if issue > 0 {
		b.WriteString("#")
		b.WriteString(strconv.Itoa(issue))
		if t != "" {
			b.WriteByte(' ')
			b.WriteString(t)
		}
	} else if t != "" {
		b.WriteString(t)
	}
	if mixed && repo != "" {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString("(")
		b.WriteString(escapeTitle(repo, false))
		b.WriteString(")")
	}
	return b.String()
}

func blockStateLine(in BlockIn) string {
	var parts []string
	if st := strip(in.Status); st != "" {
		parts = append(parts, st)
	} else if def := defaultStatusWord(in.State, in.Outcome); def != "" && (in.Elapsed > 0 || in.MicroUSD > 0) {
		parts = append(parts, def)
	}
	if in.Elapsed > 0 {
		parts = append(parts, formatBlockElapsed(in.Elapsed))
	}
	if in.MicroUSD > 0 {
		parts = append(parts, formatBlockUSD(in.MicroUSD))
	}
	return strings.Join(parts, " · ")
}

func defaultStatusWord(state BlockState, outcome string) string {
	switch state {
	case BlockStarted:
		return "Planning"
	case BlockRunning:
		return "Running"
	case BlockNeedsYou:
		return "Waiting on you"
	case BlockPROpened:
		return "In review"
	case BlockFinished:
		switch strings.ToLower(outcome) {
		case "merged":
			return "Merged"
		case "stopped", "cancelled", "canceled":
			return "Stopped"
		case "failed", "error":
			return "Failed"
		default:
			return "Finished"
		}
	default:
		return ""
	}
}

func formatBlockElapsed(d time.Duration) string {
	if d < time.Minute {
		return "just now"
	}
	mins := int(d / time.Minute)
	if mins < 60 {
		return fmt.Sprintf("%d min", mins)
	}
	hrs := mins / 60
	rem := mins % 60
	if rem == 0 {
		return fmt.Sprintf("%d h", hrs)
	}
	return fmt.Sprintf("%d h %d min", hrs, rem)
}

func formatBlockUSD(microUSD int64) string {
	return fmt.Sprintf("$%.2f", float64(microUSD)/1_000_000)
}

func blockNeedPhrase(n *summary.Need) string {
	if n == nil {
		return ""
	}
	if q := clean(n.What); q != "" {
		return escapeTitle(q, false)
	}
	return strip(n.Kind)
}

func blockLinks(in BlockIn) string {
	var links []string
	add := func(label, u string) {
		if u != "" {
			links = append(links, fmt.Sprintf("[%s](%s)", label, u))
		}
	}
	if in.State == BlockFinished || in.State == BlockPROpened {
		add("Pull request", in.PRURL)
		add("Task page", in.PageURL)
	} else {
		add("Task page", in.PageURL)
		add("Pull request", in.PRURL)
	}
	return strings.Join(links, " · ")
}

func cutRunes(s string, maxLen int) string {
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	r := []rune(s)
	return string(r[:maxLen-1]) + "…"
}

// InboxBlock renders the everyday inbox list block (no "room" or "factory" words).
func InboxBlock(items []InboxItem) string {
	return InboxBlockWithTeam(items, nil)
}

// InboxBlockWithTeam renders InboxBlock followed, when team is non-empty, by a clearly separated
// "Team needs you can unblock" section.
func InboxBlockWithTeam(items, team []InboxItem) string {
	if len(items) == 0 && len(team) == 0 {
		return "**Nothing is waiting on you.**"
	}
	lines := make([]string, 0, len(items)+len(team)+3)
	if len(items) == 0 {
		lines = append(lines, "**Nothing is waiting on you.**")
	} else {
		lines = append(lines, "**Waiting on you**")
		for _, it := range items {
			lines = append(lines, formatInboxItem(it))
		}
	}
	if len(team) > 0 {
		lines = append(lines, "", "**Team needs you can unblock**")
		for _, it := range team {
			lines = append(lines, formatInboxItem(it))
		}
	}
	return strings.Join(lines, "\n")
}

func formatInboxItem(it InboxItem) string {
	var parts []string
	subj := blockSubject(it.Issue, it.Title, it.Repo, it.Mixed)
	if subj == "" {
		subj = escapeTitle(it.ID, false)
	}
	parts = append(parts, subj)
	if by := projectMemberAuthor(it.Author, true); by != "" {
		parts = append(parts, by)
	}
	if w := escapeTitle(clean(it.Need), false); w != "" {
		parts = append(parts, w)
	}
	if it.Elapsed > 0 {
		parts = append(parts, formatBlockElapsed(it.Elapsed))
	}
	if u := strip(it.URL); u != "" {
		label := "open"
		if strings.HasSuffix(u, "#team") {
			label = "Team"
		}
		parts = append(parts, fmt.Sprintf("[%s](%s)", label, u))
	}
	return "- " + strings.Join(parts, " · ")
}

// CandidateLine is one task a refusal offers the developer to pick from (task_ambiguous): the
// issue, its title made inert, the repository, and the id to pass back. id is a validated task id.
func CandidateLine(id string, issue int, title, repo string) string {
	subj := blockSubject(issue, title, repo, true)
	if subj != "" {
		subj += " · "
	}
	return "- " + subj + "`" + id + "`"
}

// InboxItem is one row in InboxBlock.
type InboxItem struct {
	ID      string
	Issue   int
	Title   string
	Repo    string
	Mixed   bool
	Author  string
	Need    string
	URL     string
	Elapsed time.Duration
}
