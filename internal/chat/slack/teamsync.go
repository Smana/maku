// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"unicode"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/webhook"
)

// Bidirectional Team <-> Slack thread sync (Slack v6, D9, D17):
//   - Outbound: room.team_comment webhooks fetch the redacted KindTeamComment via
//     GET /api/chat/comments/{room}/{seq} (Lock 3) and mirror it into the bound non-DM thread with
//     metadata event_type "maku_team_mirror" and seq.
//   - Inbound: non-@maku human replies in a bound non-DM thread with syncTeamComments enabled call
//     POST /api/chat/comments; normal and refusal outcomes stay silent, while not_linked sends at
//     most one ephemeral nudge per (user, thread) tracked in a bounded race-safe LRU.

const (
	teamMirrorEventType = "maku_team_mirror"
	unlinkedNudgeLine   = "Link your account with @maku link so your replies mirror into Maku."
	nudgeCap            = 1024
	maxTeamMirrorText   = 3000
)

type teamMirrorPayload struct {
	Room string `json:"room"`
	Seq  int64  `json:"seq"`
}

// nudgeLRU is a bounded, race-safe LRU set of (user, channel, thread) keys that have already
// received the one-time unlinked-account nudge (D17).
type nudgeLRU struct {
	mu   sync.Mutex
	cap  int
	list *list.List
	by   map[string]*list.Element
}

// mark inserts key (or refreshes its recency) and reports whether key was newly added.
func (l *nudgeLRU) mark(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	limit := l.cap
	if limit <= 0 {
		limit = nudgeCap
	}
	if l.list == nil {
		l.list = list.New()
		l.by = make(map[string]*list.Element, min(limit, 64))
	}
	if el, ok := l.by[key]; ok {
		l.list.MoveToFront(el)
		return false
	}
	if l.list.Len() >= limit {
		if back := l.list.Back(); back != nil {
			delete(l.by, back.Value.(string))
			l.list.Remove(back)
		}
	}
	l.by[key] = l.list.PushFront(key)
	return true
}

func (l *nudgeLRU) forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.by[key]; ok {
		l.list.Remove(el)
		delete(l.by, key)
	}
}

// deliverTeamComment mirrors one Web/CLI KindTeamComment into its bound non-DM Slack thread.
func (a *App) deliverTeamComment(ctx context.Context, th Thread, e webhook.Event) string {
	if th.IsDM || isDM(th.Channel) || e.Seq <= 0 || a.Broker == nil {
		return "ignored"
	}
	ch, served := a.Channels[th.Channel]
	if !served || !ch.syncTeamComments() {
		return "ignored"
	}
	c, err := a.Broker.GetComment(ctx, e.Room, e.Seq)
	if err != nil {
		var re *chat.RouteError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return "ignored"
		}
		a.log().Warn("team comment fetch failed", "room", e.Room, "seq", e.Seq, "err", err)
		return "error"
	}
	// Lock 3 and echo-loop defense in depth: never post restricted or Slack-originated comments.
	if c.Restricted || strings.EqualFold(strings.TrimSpace(c.Via), "slack") {
		return "ignored"
	}
	body := teamMirrorText(c.Text)
	if body == "" {
		return "ignored"
	}
	text := formatTeamMirror(c.Author, c.Via, body)
	var meta *Metadata
	if payload, err := metaPayload(teamMirrorPayload{Room: e.Room, Seq: e.Seq}); err == nil {
		meta = &Metadata{EventType: teamMirrorEventType, EventPayload: payload}
	}
	threadTS := cmp.Or(th.RootMessageID, th.TS)
	if _, err := a.Slack.Post(ctx, th.Channel, threadTS, text, meta); err != nil {
		a.log().Warn("team comment slack post failed", "channel", th.Channel, "room", e.Room, "seq", e.Seq, "err", err)
		return "error"
	}
	return "posted"
}

// syncSlackComment sends one non-@maku human reply in a bound non-DM thread to POST /api/chat/comments.
// Successful, duplicate, restricted, sealed, and unpermitted outcomes stay completely silent in the
// thread; not_linked sends at most one ephemeral nudge per (user, thread) (D17).
func (a *App) syncSlackComment(ctx context.Context, ev slackEvent, _ Channel, msgs []Message) string {
	if a.Broker == nil || !tsRE.MatchString(ev.TS) {
		return "ignored"
	}
	rooms := a.threadRooms(msgs)
	if len(rooms) != 1 || !roomRE.MatchString(rooms[0]) {
		return "ignored"
	}
	room := rooms[0]
	th, found, err := a.Threads.Get(ctx, room)
	if err != nil {
		a.log().Warn("thread map read failed for team sync", "room", room, "err", err)
		return "error"
	}
	if !found || th.IsDM || th.Channel != ev.Channel || th.TS != ev.ThreadTS {
		return "ignored"
	}
	text := strings.TrimSpace(unwrapSlackLinks(ev.Text))
	if text == "" {
		return "ignored"
	}
	res, err := a.Broker.PostComment(ctx, chat.CommentRequest{
		Room:      room,
		Channel:   ev.Channel,
		Thread:    ev.ThreadTS,
		MessageTS: ev.TS,
		User:      ev.User,
		Text:      text,
	})
	if err != nil {
		a.log().Warn("team comment post failed", "room", room, "channel", ev.Channel, "err", err)
		return "error"
	}
	switch res.Result {
	case "recorded":
		return "synced"
	case "duplicate":
		return "duplicate"
	case "not_linked":
		key := ev.User + "\x00" + ev.Channel + "\x00" + ev.ThreadTS
		if !a.nudged.mark(key) {
			return "ignored"
		}
		if err := a.Slack.PostEphemeral(ctx, ev.Channel, ev.User, ev.ThreadTS, unlinkedNudgeLine); err != nil {
			a.nudged.forget(key)
			a.log().Warn("unlinked nudge ephemeral failed", "channel", ev.Channel, "user", ev.User, "err", err)
			return "error"
		}
		return "nudged"
	case "restricted", "sealed", "not_permitted":
		return "ignored"
	case "unavailable", "access_unverified", "rate_limited":
		a.log().Warn("team comment sync transient failure", "room", room, "result", res.Result)
		return "error"
	default:
		if res.Status >= http.StatusInternalServerError || res.Status == http.StatusTooManyRequests {
			a.log().Warn("team comment sync transient status", "room", room, "status", res.Status, "result", res.Result)
			return "error"
		}
		a.log().Info("team comment sync refused", "room", room, "result", res.Result)
		return "ignored"
	}
}

func formatTeamMirror(author, via, body string) string {
	who := "*Teammate*"
	if a := strings.TrimSpace(author); envelope.ValidLogin(a) {
		who = "*@" + a + "*"
	}
	return fmt.Sprintf("%s (via %s): %s", who, teamCommentVia(via), body)
}

func teamCommentVia(via string) string {
	switch strings.ToLower(strings.TrimSpace(via)) {
	case "web":
		return "Web"
	case "cli":
		return "CLI"
	case "":
		return "Maku"
	default:
		if refusalCodeRE.MatchString(via) {
			return via
		}
		return "Maku"
	}
}

// teamMirrorText renders untrusted Team comment text inert for Slack while preserving newlines:
// strips control and bidi/format characters, bounds length, and escapes Slack markup and fences.
func teamMirrorText(s string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	clean = strings.TrimSpace(clean)
	if r := []rune(clean); len(r) > maxTeamMirrorText {
		clean = string(r[:maxTeamMirrorText]) + "…"
	}
	return slackText(clean)
}
