// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/webhook"
)

// Bidirectional Team <-> Slack sync (Slack v6, D9, D17, conversational DM bridge):
//   - Bound channel: room.team_comment webhooks fetch the redacted KindTeamComment via
//     GET /api/chat/comments/{room}/{seq} (Lock 3), rewrite verified @login tokens to <@U...> on
//     token boundaries, suppress echoes to the origin thread, and mirror into the bound non-DM
//     thread with metadata event_type "maku_team_mirror" and seq (never also DMing).
//   - Unbound or DM-filed rooms: @mentions open or continue a 1:1 DM thread (metadata event_type
//     "maku_team_dm") and subsequent Team comments auto-mirror into active DM threads until muted;
//     Lock 3 restricted rooms send a zero-metadata stub DM with no DM thread binding.
//   - Inbound: non-@maku human replies in a bound non-DM thread with syncTeamComments enabled, or
//     in a maku_team_dm thread, call POST /api/chat/comments; normal and refusal outcomes stay
//     silent, while not_linked sends at most one ephemeral nudge per (user, thread) tracked in a
//     bounded race-safe LRU.

const (
	teamMirrorEventType = "maku_team_mirror"
	teamDMEventType     = "maku_team_dm"
	actionTeamDMMute    = "team_dm_mute"
	teamDMFooter        = "Reply in this thread to post to Maku Team · mention @maku for room commands"
	unlinkedNudgeLine   = "Link your account with @maku link so your replies mirror into Maku."
	nudgeCap            = 1024
	maxTeamMirrorText   = 3000
)

type teamMirrorPayload struct {
	Room string `json:"room"`
	Seq  int64  `json:"seq"`
}

type teamDMPayload struct {
	Room string `json:"room"`
}

// teamDMPayload decodes a 1:1 Team DM root card's metadata; false for any other message.
func (m *Metadata) teamDMPayload() (teamDMPayload, bool) {
	if m == nil || m.EventType != teamDMEventType {
		return teamDMPayload{}, false
	}
	var p teamDMPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil {
		return teamDMPayload{}, false
	}
	return p, true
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

// deliverTeamComment routes one KindTeamComment webhook to either the room's bound non-DM channel
// thread (rewriting verified @mentions in-place with zero double-pings) or, when no bound channel
// mirrors the room, to 1:1 Slack DM mention and follow-up bridges.
func (a *App) deliverTeamComment(ctx context.Context, th Thread, found bool, e webhook.Event) string {
	if e.Seq <= 0 || a.Broker == nil {
		return "ignored"
	}
	ch, served := a.Channels[th.Channel]
	hasBoundChannel := found && !th.IsDM && !isDM(th.Channel) && served && ch.syncTeamComments()

	c, err := a.Broker.GetComment(ctx, e.Room, e.Seq)
	if err != nil {
		var re *chat.RouteError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return "ignored"
		}
		a.log().Warn("team comment fetch failed", "room", e.Room, "seq", e.Seq, "err", err)
		return "error"
	}

	// Lock 3: never mirror restricted private room text into any channel or DM thread;
	// mentioned users still receive a zero-metadata stub DM (never double-pinging because
	// nothing is posted to any channel).
	if c.Restricted {
		return a.deliverRestrictedMentionDMs(ctx, e, c)
	}

	if hasBoundChannel {
		threadTS := cmp.Or(th.RootMessageID, th.TS)
		if isOriginThread(c, th.Channel, threadTS) {
			return "ignored"
		}
		body := teamMirrorText(c.Text)
		if body == "" {
			return "ignored"
		}
		text := formatTeamMirrorWithMentions(c.Author, c.Via, body, c.Mentions)
		var meta *Metadata
		if payload, err := metaPayload(teamMirrorPayload{Room: e.Room, Seq: e.Seq}); err == nil {
			meta = &Metadata{EventType: teamMirrorEventType, EventPayload: payload}
		}
		if _, err := a.Slack.Post(ctx, th.Channel, threadTS, text, meta); err != nil {
			a.log().Warn("team comment slack post failed", "channel", th.Channel, "room", e.Room, "seq", e.Seq, "err", err)
			return "error"
		}
		return "posted"
	}

	return a.deliverTeamCommentDMs(ctx, e, c)
}

// deliverRestrictedMentionDMs sends Lock 3 zero-metadata stub DMs for @mentions in a private room.
// No author, repository, title, or comment text is included, no maku_team_dm metadata is attached,
// and no DM thread binding is created.
func (a *App) deliverRestrictedMentionDMs(ctx context.Context, e webhook.Event, c chat.Comment) string {
	text, blocks := teamDMStubMessage(e.Room, a.roomURL(e.Room))
	posted, hadErr := false, false
	seenUsers := make(map[string]bool)
	for _, m := range c.Mentions {
		if m.Delivered || !userRE.MatchString(m.UserID) || seenUsers[m.UserID] {
			continue
		}
		seenUsers[m.UserID] = true
		already, err := a.Broker.RecordMentionDelivery(ctx, e.Room, e.Seq, m.UserID)
		if err != nil {
			a.log().Warn("team mention delivery record failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			hadErr = true
			continue
		}
		if already {
			continue
		}
		if _, _, err := a.Slack.PostDMBlocks(ctx, m.UserID, text, blocks, nil); err != nil {
			a.log().Warn("team stub dm post failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			hadErr = true
			continue
		}
		posted = true
	}
	if hadErr {
		return "error"
	}
	if posted {
		return "posted"
	}
	return "ignored"
}

// deliverTeamCommentDMs opens or continues 1:1 DM bridges for @mentions and mirrors subsequent
// Team comments into existing active DM threads for an unbound or DM-filed room.
func (a *App) deliverTeamCommentDMs(ctx context.Context, e webhook.Event, c chat.Comment) string {
	body := teamMirrorText(c.Text)
	if body == "" {
		return "ignored"
	}
	var mirrorMeta *Metadata
	if payload, err := metaPayload(teamMirrorPayload{Room: e.Room, Seq: e.Seq}); err == nil {
		mirrorMeta = &Metadata{EventType: teamMirrorEventType, EventPayload: payload}
	}

	dmByUser := make(map[string]chat.DMThread, len(c.DMThreads))
	for _, dm := range c.DMThreads {
		if userRE.MatchString(dm.UserID) && isDM(dm.Channel) && tsRE.MatchString(dm.Thread) {
			dmByUser[dm.UserID] = dm
		}
	}

	dmSent := make(map[string]bool)
	posted, hadErr := false, false

	// First pass: deliver @mentions (continuing an existing DM thread or opening a new DM root card).
	for _, m := range c.Mentions {
		if !userRE.MatchString(m.UserID) {
			continue
		}
		if m.Delivered || m.StubOnly {
			dmSent[m.UserID] = true
			continue
		}
		if dmSent[m.UserID] {
			continue
		}
		if dm, hasDM := dmByUser[m.UserID]; hasDM {
			dmSent[m.UserID] = true
			if isOriginThread(c, dm.Channel, dm.Thread) || dm.LastSeq >= e.Seq {
				continue
			}
			replyText := formatTeamMirrorWithMentions(c.Author, c.Via, body, c.Mentions)
			if _, err := a.Slack.Post(ctx, dm.Channel, dm.Thread, replyText, mirrorMeta); err != nil {
				a.log().Warn("team dm follow-up post failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
				hadErr = true
				continue
			}
			if err := a.Broker.PutDMThread(ctx, chat.DMThreadPut{
				Room:         e.Room,
				UserID:       m.UserID,
				Channel:      dm.Channel,
				Thread:       dm.Thread,
				LastSeq:      e.Seq,
				DeliveredSeq: e.Seq,
			}); err != nil {
				a.log().Warn("team dm thread update failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			}
			posted = true
			continue
		}

		// Claim before posting so webhook retries never double-DM.
		already, err := a.Broker.RecordMentionDelivery(ctx, e.Room, e.Seq, m.UserID)
		if err != nil {
			a.log().Warn("team mention delivery record failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			hadErr = true
			continue
		}
		if already {
			dmSent[m.UserID] = true
			continue
		}
		dmPayload, err := metaPayload(teamDMPayload{Room: e.Room})
		if err != nil {
			a.log().Warn("team dm metadata failed", "room", e.Room, "err", err)
			hadErr = true
			continue
		}
		dmMeta := &Metadata{EventType: teamDMEventType, EventPayload: dmPayload}
		text, blocks := teamDMRootMessage(e.Room, c, body, a.roomURL(e.Room))
		dmChannel, rootTS, err := a.Slack.PostDMBlocks(ctx, m.UserID, text, blocks, dmMeta)
		if err != nil {
			a.log().Warn("team dm root post failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			hadErr = true
			continue
		}
		if isDM(dmChannel) && tsRE.MatchString(rootTS) {
			if err := a.Broker.PutDMThread(ctx, chat.DMThreadPut{
				Room:         e.Room,
				UserID:       m.UserID,
				Channel:      dmChannel,
				Thread:       rootTS,
				LastSeq:      e.Seq,
				DeliveredSeq: e.Seq,
			}); err != nil {
				a.log().Warn("team dm thread put failed", "room", e.Room, "seq", e.Seq, "user", m.UserID, "err", err)
			}
		}
		posted = true
		dmSent[m.UserID] = true
	}

	// Second pass: auto-mirror subsequent Team comments into active DM bridges.
	for _, dm := range c.DMThreads {
		if !userRE.MatchString(dm.UserID) || !isDM(dm.Channel) || !tsRE.MatchString(dm.Thread) {
			continue
		}
		if dmSent[dm.UserID] || isOriginThread(c, dm.Channel, dm.Thread) || dm.LastSeq >= e.Seq {
			continue
		}
		replyText := formatTeamMirrorWithMentions(c.Author, c.Via, body, c.Mentions)
		if _, err := a.Slack.Post(ctx, dm.Channel, dm.Thread, replyText, mirrorMeta); err != nil {
			a.log().Warn("team dm mirror post failed", "room", e.Room, "seq", e.Seq, "user", dm.UserID, "err", err)
			hadErr = true
			continue
		}
		if err := a.Broker.PutDMThread(ctx, chat.DMThreadPut{
			Room:    e.Room,
			UserID:  dm.UserID,
			Channel: dm.Channel,
			Thread:  dm.Thread,
			LastSeq: e.Seq,
		}); err != nil {
			a.log().Warn("team dm thread refresh failed", "room", e.Room, "seq", e.Seq, "user", dm.UserID, "err", err)
		}
		posted = true
		dmSent[dm.UserID] = true
	}

	if hadErr {
		return "error"
	}
	if posted {
		return "posted"
	}
	return "ignored"
}

// isOriginThread reports whether c originated from (channel, threadTS) so mirroring never echoes
// back into the same thread while still allowing cross-thread Slack mirroring (e.g. DM <-> channel
// or DM <-> another user's DM).
func isOriginThread(c chat.Comment, channel, threadTS string) bool {
	if c.OriginChannel != "" {
		return c.OriginChannel == channel && (c.OriginThread == "" || c.OriginThread == threadTS)
	}
	return strings.EqualFold(strings.TrimSpace(c.Via), "slack")
}

// teamDMThreadRoom returns the room id carried by a maku_team_dm root message, if msgs is a
// bot-authored Team DM bridge thread.
func (a *App) teamDMThreadRoom(msgs []Message) (string, bool) {
	if len(msgs) == 0 || a.BotUserID == "" {
		return "", false
	}
	root := msgs[0]
	if root.User != a.BotUserID || root.Metadata == nil {
		return "", false
	}
	p, ok := root.Metadata.teamDMPayload()
	if !ok || !roomRE.MatchString(p.Room) {
		return "", false
	}
	return p.Room, true
}

// withThreadRoomMarker returns a shallow copy of msgs whose root message carries a filedEventType
// marker for room so filedReply resolves room commands (status, retry, stop, queue) inside a
// maku_team_dm thread.
func withThreadRoomMarker(msgs []Message, botUserID, room string) []Message {
	out := slices.Clone(msgs)
	if len(out) == 0 {
		return out
	}
	if payload, err := metaPayload(MarkerPayload{Room: room}); err == nil {
		out[0].User = botUserID
		out[0].Metadata = &Metadata{EventType: filedEventType, EventPayload: payload}
	}
	return out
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
	return a.postSlackComment(ctx, ev, room)
}

// syncSlackDMComment sends one non-@maku human reply in a maku_team_dm thread to POST /api/chat/comments.
func (a *App) syncSlackDMComment(ctx context.Context, ev slackEvent, room string) string {
	if a.Broker == nil || !roomRE.MatchString(room) || !tsRE.MatchString(ev.TS) {
		return "ignored"
	}
	return a.postSlackComment(ctx, ev, room)
}

func (a *App) postSlackComment(ctx context.Context, ev slackEvent, room string) string {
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

// teamDMMuteAction handles the "Mute this room" button on a 1:1 Team DM root card.
func (a *App) teamDMMuteAction(ctx context.Context, in interaction) string {
	room := in.Value
	if !isDM(in.Channel) || !roomRE.MatchString(room) {
		return "ignored"
	}
	key := "tdm|" + room + "/" + in.User + "/" + in.ActionTS
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.handleTeamDMMute(hctx, in, room))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

func (a *App) handleTeamDMMute(ctx context.Context, in interaction, room string) string {
	if a.Broker == nil {
		return "ignored"
	}
	if err := a.Broker.MuteRoom(ctx, room, in.User); err != nil {
		a.log().Warn("team dm mute failed", "room", room, "user", in.User, "err", err)
		msg := fmt.Sprintf("Could not mute room %s just now. Try again.", room)
		if eerr := a.Slack.PostEphemeral(ctx, in.Channel, in.User, in.ThreadTS, msg); eerr != nil {
			a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", eerr)
		}
		return "error"
	}
	msg := fmt.Sprintf("Muted room %s. You won't receive further Team comments here.", room)
	if err := a.Slack.PostEphemeral(ctx, in.Channel, in.User, in.ThreadTS, msg); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
		return "error"
	}
	return "ok"
}

func (a *App) roomURL(room string) string {
	base := strings.TrimSpace(a.RoomsURL)
	if base == "" {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + "/r/" + room
}

func teamDMStubMessage(room, roomURL string) (string, json.RawMessage) {
	text := fmt.Sprintf("You were mentioned in a private Maku room (%s).", room)
	blocks := []cardBlock{
		{Type: "section", Text: &cardText{Type: cardMrkdwn, Text: text}},
	}
	if roomURL != "" {
		blocks = append(blocks, cardBlock{
			Type:    "actions",
			BlockID: "maku_team_stub",
			Elements: []any{
				cardButton{
					Type: "button",
					Text: cardText{Type: "plain_text", Text: "Open in Maku"},
					URL:  roomURL,
				},
			},
		})
	}
	raw, _ := json.Marshal(blocks)
	return text, raw
}

func teamDMRootMessage(room string, c chat.Comment, body, roomURL string) (string, json.RawMessage) {
	repo := strings.TrimSpace(c.Repository)
	title := answerText(c.RoomTitle)
	var repoPart string
	switch {
	case repo != "" && c.Issue > 0:
		repoPart = fmt.Sprintf("*%s#%d*", slackText(repo), c.Issue)
	case repo != "":
		repoPart = fmt.Sprintf("*%s*", slackText(repo))
	}
	var header string
	switch {
	case repoPart != "" && title != "":
		header = fmt.Sprintf("%s — %s · Room %s", repoPart, title, room)
	case repoPart != "":
		header = fmt.Sprintf("%s · Room %s", repoPart, room)
	case title != "":
		header = fmt.Sprintf("%s · Room %s", title, room)
	default:
		header = fmt.Sprintf("Room %s", room)
	}
	who := "*Teammate*"
	if a := strings.TrimSpace(c.Author); envelope.ValidLogin(a) {
		who = "*@" + a + "*"
	}
	renderedBody := rewriteSlackMentions(body, c.Mentions)
	text := fmt.Sprintf("%s\n%s (via %s) mentioned you:\n%s", header, who, teamCommentVia(c.Via), renderedBody)

	var actions []any
	if roomURL != "" {
		actions = append(actions, cardButton{
			Type: "button",
			Text: cardText{Type: "plain_text", Text: "Open room"},
			URL:  roomURL,
		})
	}
	actions = append(actions, cardButton{
		Type:     "button",
		Text:     cardText{Type: "plain_text", Text: "Mute this room"},
		ActionID: actionTeamDMMute,
		Value:    room,
	})
	blocks := []cardBlock{
		{Type: "section", Text: &cardText{Type: cardMrkdwn, Text: text}},
		{Type: "actions", BlockID: "maku_team_dm_actions", Elements: actions},
		{Type: "context", Elements: []any{cardText{Type: cardMrkdwn, Text: teamDMFooter}}},
	}
	raw, _ := json.Marshal(blocks)
	return text, raw
}

func formatTeamMirror(author, via, body string) string {
	who := "*Teammate*"
	if a := strings.TrimSpace(author); envelope.ValidLogin(a) {
		who = "*@" + a + "*"
	}
	return fmt.Sprintf("%s (via %s): %s", who, teamCommentVia(via), body)
}

func formatTeamMirrorWithMentions(author, via, body string, mentions []chat.MentionTarget) string {
	return formatTeamMirror(author, via, rewriteSlackMentions(body, mentions))
}

// rewriteSlackMentions rewrites verified @login tokens in an already-escaped body to real Slack
// mentions (<@U...>) on token boundaries, matching logins case-insensitively and skipping inline
// code spans. Only mentions with !StubOnly, a valid Login, and a valid Slack UserID are rewritten.
func rewriteSlackMentions(body string, mentions []chat.MentionTarget) string {
	byLogin := make(map[string]string, len(mentions))
	for _, m := range mentions {
		if m.StubOnly || m.Login == "" || !userRE.MatchString(m.UserID) {
			continue
		}
		login := strings.ToLower(strings.TrimSpace(m.Login))
		if !envelope.ValidLogin(login) {
			continue
		}
		byLogin[login] = m.UserID
	}
	if len(byLogin) == 0 || !strings.Contains(body, "@") {
		return body
	}

	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); {
		if body[i] == '`' {
			end := skipInlineCodeSpan(body, i)
			b.WriteString(body[i:end])
			i = end
			continue
		}
		if body[i] != '@' {
			b.WriteByte(body[i])
			i++
			continue
		}
		if i > 0 && !validSlackMentionBefore(body[:i]) {
			b.WriteByte('@')
			i++
			continue
		}
		j := i + 1
		for j < len(body) && isMentionLoginByte(body[j]) {
			j++
		}
		cand := body[i+1 : j]
		if cand != "" && validSlackMentionAfter(body[j:]) {
			if uid, ok := byLogin[strings.ToLower(cand)]; ok {
				b.WriteString("<@")
				b.WriteString(uid)
				b.WriteByte('>')
				i = j
				continue
			}
		}
		b.WriteString(body[i:j])
		i = j
	}
	return b.String()
}

func skipInlineCodeSpan(s string, start int) int {
	ticks := 0
	for start+ticks < len(s) && s[start+ticks] == '`' {
		ticks++
	}
	p := start + ticks
	for p < len(s) {
		if s[p] == '`' {
			n := 0
			for p+n < len(s) && s[p+n] == '`' {
				n++
			}
			if n == ticks {
				return p + n
			}
			p += n
			continue
		}
		p++
	}
	return start + ticks
}

func isMentionLoginByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-'
}

func validSlackMentionBefore(prefix string) bool {
	r, _ := utf8.DecodeLastRuneInString(prefix)
	if r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || unicode.IsControl(r) {
		return false
	}
	switch r {
	case '_', '.', '+', '-', '%', '/', '@':
		return false
	}
	return true
}

func validSlackMentionAfter(rest string) bool {
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || (unicode.IsControl(r) && r != '\r') {
		return false
	}
	switch r {
	case '_', '@', '/', '[':
		return false
	case '.':
		if len(rest) == 1 {
			return true
		}
		next, _ := utf8.DecodeRuneInString(rest[1:])
		return next != utf8.RuneError && !unicode.IsLetter(next) && !unicode.IsDigit(next) && !unicode.IsMark(next) && next != '_'
	}
	return true
}

func teamCommentVia(via string) string {
	switch strings.ToLower(strings.TrimSpace(via)) {
	case "web":
		return "Web"
	case "cli":
		return "CLI"
	case "slack":
		return "Slack"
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
