// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
)

// Tier 1 of a filed thread's reading (natural-language intents): a requester's reply tier 0's phrase
// table does not know goes to the broker's intent_classify, which maps it to one label of intent.All.
// chat.Graduate decides what the label earns. The broker's mode is the authority: an answer it marks
// shadow is counted and logged, and the thread keeps today's unknown line. A channel narrows it (off
// never asks, shadow only records, on lets a label act) and a DM follows it. A live read label answers
// at once; a live write label earns its author-only Confirm, never an action (invariant 8). The App
// never guesses who is linked: the broker resolves the author and refuses anyone else, and a refusal,
// a cap or an outage is today's line, counted.

// The outcomes maku_slack_intents_total{outcome} takes: shadowed for a label recorded only, refused for
// a classification the broker would not or could not make (or a label the thread may not act on),
// not_enabled for a broker without the tool; under a live mode, answered for a read answered,
// proposed for a write's Confirm, hinted for an unknown label answered with the help line, and
// act_off for a write whose act is off where the reply was made.
const (
	intentShadowed   = "shadowed"
	intentRefused    = "refused"
	intentNotEnabled = "not_enabled"
	intentAnswered   = "answered"
	intentProposed   = "proposed"
	intentHinted     = "hinted"
	intentActOff     = "act_off"
	intentTier       = "1"
)

var slackURLMarkupRE = regexp.MustCompile(`<((?:https?)://[^|>\s]+)(?:\|[^>]*)?>`)

// slackDecode undoes the three entities Slack puts in a message's text, so the classifier is shown
// what the person typed, not the transport's spelling of it.
func slackDecode(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
}

// unwrapSlackLinks strips Slack's <url|label> link formatting into bare URLs while preserving the
// surrounding text, so the planner and outcome inference read pull request URLs directly.
func unwrapSlackLinks(s string) string {
	return slackURLMarkupRE.ReplaceAllString(slackDecode(s), "$1")
}

// reviewMention reports whether a mention text carries a GitHub pull request URL and asks for a
// review, returning the repository and pull request number (phase F4/F6).
func reviewMention(text string) (repo string, pr int, ok bool) {
	return intent.MentionReview(unwrapSlackLinks(text))
}

// tierOne classifies one unknown reply of the thread's requester and graduates the label (f is the
// thread's facts, room the latest marker's). The phase is the kind of the task's status line, from
// task when the reply already read it, else read here, and sent as prompt context only; an unreadable
// room is the phase `unknown`. Any failure is the shadow decision: today's line.
func (a *App) tierOne(ctx context.Context, ev slackEvent, ch Channel, room, reply string, f chat.ThreadFacts, task *TaskResult) chat.Decision {
	shadow := chat.Decision{Route: chat.RouteShadow, Intent: intent.Unknown}
	phase := "unknown"
	if task == nil {
		if tv, err := a.Broker.Task(ctx, room); err == nil {
			task = &tv
		}
	}
	if task != nil {
		if kind := summary.StatusOf(task.Summary(), a.now()).Kind; intent.ValidPhase(kind) {
			phase = kind
		}
	}
	res, err := a.Broker.IntentClassify(ctx, IntentRequest{Team: a.TeamID, User: ev.User, Channel: ev.Channel, Room: room,
		Reply: reply, Phase: phase, Collect: ch.CollectReplies})
	if err != nil {
		outcome, why := intentRefused, "error"
		var refused Refused
		switch {
		case errors.Is(err, ErrUnknownTool):
			outcome, why = intentNotEnabled, "tool_unknown"
		case errors.As(err, &refused):
			why = shown(string(refused))
		}
		a.intentCount(ctx, string(intent.Unknown), outcome)
		a.log().Info("slack intent not classified", "channel", ev.Channel, "reason", why)
		return shadow
	}
	label := intent.Intent(res.Intent)
	if !label.Valid() {
		// A broker that names a label outside intent.All is not one this App can count: it is unknown,
		// and the label is never put in a series.
		label = intent.Unknown
	}
	d := chat.Graduate(res, reply, f)
	outcome := tierOutcome(d.Route)
	reason := res.Reason
	if !refusalCodeRE.MatchString(reason) {
		reason = "" // a closed code, or nothing: never the broker's free text
	}
	a.intentCount(ctx, string(label), outcome)
	sum := sha256.Sum256([]byte(reply))
	a.log().Info("slack intent classified", "channel", ev.Channel, "thread", ev.ThreadTS, "intent", string(label),
		"confidence", res.Confidence, "phase", phase, "outcome", outcome, "reason", reason,
		"sha256", hex.EncodeToString(sum[:]), "length", utf8.RuneCountInString(reply))
	return d
}

// tierOutcome is a graduated label's counter word.
func tierOutcome(r chat.Route) string {
	switch r {
	case chat.RouteShadow:
		return intentShadowed
	case chat.RouteAnswer:
		return intentAnswered
	case chat.RouteConfirm:
		return intentProposed
	case chat.RouteUnknown:
		return intentHinted
	case chat.RouteNotEnabled:
		return intentActOff
	}
	return intentRefused
}

// intentCount counts one tier 1 reading.
func (a *App) intentCount(ctx context.Context, label, outcome string) {
	if a.Metrics != nil {
		a.Metrics.SlackIntent(ctx, intentTier, label, outcome)
	}
}
