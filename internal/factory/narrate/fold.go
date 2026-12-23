// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// maxDecisionComment bounds a decision comment under GitHub's 65,536 characters.
const maxDecisionComment = 60000

// nearComments is how far back a decision comment is still written over. The narration and the decision
// timeline read the 50 newest comments of a thread: a decision written further back would soon leave them.
const nearComments = 25

var (
	asks       = regexp.MustCompile(`(?m)^<!-- agent-factory scope=[^ ]* event=((?:would-arm|human-[a-z_]+)-[0-9]+|ci-wait-expired|ci-exhausted)`)
	handedOff  = regexp.MustCompile(` event=human-([a-z_]+)-[0-9]`)
	recordHead = regexp.MustCompile(`^<!-- agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+)`)
	recordAt   = regexp.MustCompile(` at=([^ ]+)`)
)

// need is what the first event marker of s asks a person for, "" for nothing. It holds the task's run
// count: after another run the same request is a new one. An adopted task has no run.
func need(s string) string {
	if m := asks.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// commentHistory is a forge that can say who edited a comment last, and what it said before.
type commentHistory interface {
	CommentEditor(ctx context.Context, node string) (login string, at time.Time, err error)
	CommentVersions(ctx context.Context, node string) ([]evidence.BodyVersion, error)
}

// decisionComment is the factory's newest decision comment among cs, which are newest first, and its text
// once next, a decision, is written over it. It is nil when next holds no decision, when there is no such
// comment, when mayEditDecision refuses it, and when next needs a person who was last asked for nothing,
// for another reason or before another run: GitHub notifies nobody of an edit.
func (n Narrator) decisionComment(ctx context.Context, cs []forge.Comment, next string) (*forge.Comment, string) {
	now := decision.Entries(next)
	if len(now) == 0 || audits(now) {
		return nil, ""
	}
	needs := need(now[0].Event)
	for i, c := range cs {
		if !strings.EqualFold(c.Author, n.Login) {
			continue
		}
		held := decision.Entries(c.Body)
		switch {
		case len(held) > 0 && (needs == "" || needs == need(held[len(held)-1].Event)):
			if folded, ok := n.mayEditDecision(ctx, c, i, next); ok {
				return &cs[i], folded
			}
			return nil, ""
		case len(held) > 0, needs != "" && need(c.Body) != "": // asked since, in a comment with no decision
			return nil, ""
		case i >= nearComments, !n.asWritten(ctx, c): // somebody may have taken a decision out of it
			return nil, ""
		}
	}
	return nil, ""
}

// audits is whether entries hold an audit's record (CS4). Its comment is how the question is read, so it is
// never edited, and a new one is always a comment of its own.
func audits(entries []decision.Entry) bool {
	return slices.ContainsFunc(entries, func(e decision.Entry) bool {
		return slices.ContainsFunc(e.Records, func(r string) bool {
			_, _, d := recordOf(r)
			return d == "human:audit_sample"
		})
	})
}

// mayEditDecision is the one rule on which decision comment may be edited, and gives its text with next
// written over it: it holds no audit, fewer than nearComments newer ones follow it, the factory edited it
// last, and it has room for next.
func (n Narrator) mayEditDecision(ctx context.Context, held forge.Comment, newer int, next string) (string, bool) {
	if audits(decision.Entries(held.Body)) || newer >= nearComments || !n.asWritten(ctx, held) {
		return "", false
	}
	return foldDecision(held.Body, next)
}

// asWritten is whether c, a comment of the factory, is as the factory last wrote it: anyone with write
// access can edit it, and a fold would carry their words on in the factory's name. An editor that cannot
// be read is somebody else. The editor is always read: c.Edited misses an edit in the second of the post.
func (n Narrator) asWritten(ctx context.Context, c forge.Comment) bool {
	f, ok := n.Forge.(commentHistory)
	if !ok {
		return false
	}
	editor, at, err := f.CommentEditor(ctx, c.NodeID)
	return err == nil && (at.IsZero() || strings.EqualFold(editor, n.Login))
}

// Wrote is whether c is a comment of the factory whose text, as the factory last wrote it, holds what holds
// looks for: a marker somebody else wrote into it is no marker. Its editor is read only when its present
// text matches, and its history only when that is somebody else. An edited comment that cannot be read is false.
func (n Narrator) Wrote(ctx context.Context, c forge.Comment, holds func(body string) bool) bool {
	if !strings.EqualFold(c.Author, n.Login) || !holds(c.Body) {
		return false
	}
	f, ok := n.Forge.(commentHistory)
	if !ok || c.NodeID == "" {
		return !c.Edited
	}
	editor, at, err := f.CommentEditor(ctx, c.NodeID)
	if err != nil {
		return !c.Edited
	}
	p, err := evidence.SettleComments(ctx, evidence.PR{Comments: []evidence.Comment{{Node: c.NodeID, Author: evidence.Actor{Login: c.Author},
		Body: c.Body, Editor: editor, EditedAt: at}}}, n.Login, f.CommentVersions)
	return err == nil && !p.CommentsCut && holds(p.Comments[0].Body)
}

// updateDecision writes folded over the comment id, and reports whether the thread now holds the
// decision: posted reads that. False with no error asks for a new comment: the edit failed.
// The comment is read back after the edit. So an edit that landed and still failed is not posted
// twice, and one that another write replaced, or that GitHub does not show yet, is an error: the
// next pass tries again before anything else is written over it.
func (n Narrator) updateDecision(ctx context.Context, number int, id int64, folded string, posted func([]forge.Comment) bool) (bool, error) {
	f, ok := n.Forge.(commentEditor)
	if !ok {
		return false, nil
	}
	editErr := f.EditComment(ctx, id, folded)
	cs, err := n.Forge.RecentComments(ctx, number)
	switch {
	case err != nil:
		return false, fmt.Errorf("narrate: read the decision comment back: %w", err)
	case posted(cs):
		return true, nil
	case editErr == nil:
		return false, errors.New("narrate: the edited decision comment does not show its decision")
	}
	return false, nil
}

// foldDecision is held, a decision comment, brought up to date with next: next's words, then held's
// decisions behind a fold, oldest first, then next's records, so the last record of a policy is its
// newest. Past maxDecisionComment the oldest decisions that evidence does not count go. It is false
// when the rest is still too long.
func foldDecision(held, next string) (string, bool) {
	text := decision.Text(next)
	all := append(decision.Entries(held), decision.Entries(next)...)
	for {
		body := decisionBody(text, all)
		if len(body) <= maxDecisionComment {
			return body, true
		}
		i := spare(all)
		if i < 0 {
			return "", false
		}
		all = slices.Delete(all, i, i+1)
	}
}

// spare is the oldest decision evidence does not count, -1 for none. It counts each merge a policy
// would have made, since a maintainer may still request changes on that commit, and a policy's
// newest decision, a maintainer's approval aside.
func spare(all []decision.Entry) int {
	newest := map[string]int{}
	for i, e := range all {
		for _, r := range e.Records {
			_, policy, d := recordOf(r)
			newest[policy] = i
			if !strings.HasSuffix(d, ":maintainer_approved") {
				newest[policy+" judged"] = i
			}
		}
	}
	for i, e := range all {
		if !slices.ContainsFunc(e.Records, func(r string) bool {
			_, policy, d := recordOf(r)
			return d == "shadow:shadow_would_arm" || d == "arm:armed" || newest[policy] == i || newest[policy+" judged"] == i
		}) {
			return i
		}
	}
	return -1
}

// recordOf is a record's commit, policy and decision.
func recordOf(rec string) (head, policy, decided string) {
	if m := recordHead.FindStringSubmatch(rec); m != nil {
		return m[1], m[2], m[3] + ":" + m[4]
	}
	return "", "", ""
}

func decisionBody(text string, all []decision.Entry) string {
	var b strings.Builder
	b.WriteString(text)
	// Each marker starts a line of its own: a reader takes no other.
	marks := func(e decision.Entry, sep string) {
		for _, m := range e.Records {
			b.WriteString(sep + m)
		}
		if e.Event != "" {
			b.WriteString(sep + e.Event)
		}
	}
	earlier, now := all[:len(all)-1], all[len(all)-1]
	if len(earlier) > 0 {
		b.WriteString("\n\n<details><summary>Earlier decisions</summary>\n")
		for _, e := range earlier {
			b.WriteString("\n- " + earlierDecision(e))
			marks(e, "\n")
		}
		b.WriteString("\n\n</details>")
	}
	marks(now, "\n\n")
	return b.String()
}

// earlierDecision is e in one line: when, on which head, and why.
func earlierDecision(e decision.Entry) string {
	head, _, decided := recordOf(e.Records[0])
	if head == "" {
		return "unreadable"
	}
	_, reason, _ := strings.Cut(decided, ":")
	if m := handedOff.FindStringSubmatch(e.Event); m != nil { // a hand-off's reason is its event's
		reason = m[1]
	}
	line := "`" + head[:min(len(head), 7)] + "`: " + Reason(reason)
	if m := recordAt.FindStringSubmatch(e.Records[0]); m != nil {
		if at, err := time.Parse(time.RFC3339, m[1]); err == nil {
			line = at.UTC().Format("2 January 15:04 UTC") + ", " + line
		}
	}
	return line
}
