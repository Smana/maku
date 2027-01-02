// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/store"
)

// Chat comment sync routes (Slack v6, D9, D17):
//   - GET /api/chat/comments/{room}/{seq}: reads one redacted KindTeamComment for outbound mirroring
//     to a bound chat thread, enforcing Lock 3 on non-public rooms.
//   - POST /api/chat/comments: records one inbound human thread reply as KindTeamComment after
//     verifying Lock 3, active chat_links, GitHub CanRead standing (D5), dedup in
//     chat_comment_dedup, and gitleaks redaction before mention extraction and append.

const (
	chatCommentsPath = "/api/chat/comments"
	chatCommentBody  = 32 << 10 // 16 KiB text plus JSON envelope

	chatCommentRecorded   = "recorded"
	chatCommentDuplicate  = "duplicate"
	chatCommentRestricted = "restricted"
)

// ChatCommentDedupStore persists inbound chat-to-Team deduplication keys; *store.Store has it.
type ChatCommentDedupStore interface {
	LookupChatCommentDedup(ctx context.Context, provider, workspace, channel, messageID string) (roomID string, seq int64, found bool, err error)
	RecordChatCommentDedup(ctx context.Context, d store.ChatCommentDedup, now time.Time) (duplicate bool, err error)
}

var _ ChatCommentDedupStore = (*store.Store)(nil)

type chatMentionTargetOut struct {
	Login     string `json:"login,omitempty"`
	UserID    string `json:"userId"`
	StubOnly  bool   `json:"stubOnly,omitempty"`
	Delivered bool   `json:"delivered,omitempty"`
}

type chatDMThreadOut struct {
	Room    string `json:"room"`
	UserID  string `json:"userId"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	LastSeq int64  `json:"lastSeq,omitempty"`
}

type chatCommentOut struct {
	Room          string                 `json:"room"`
	Seq           int64                  `json:"seq"`
	Author        string                 `json:"author,omitempty"`
	Via           string                 `json:"via,omitempty"`
	Text          string                 `json:"text,omitempty"`
	Restricted    bool                   `json:"restricted"`
	OriginChannel string                 `json:"originChannel,omitempty"`
	OriginThread  string                 `json:"originThread,omitempty"`
	Repository    string                 `json:"repository,omitempty"`
	Issue         int                    `json:"issue,omitempty"`
	RoomTitle     string                 `json:"roomTitle,omitempty"`
	Mentions      []chatMentionTargetOut `json:"mentions,omitempty"`
	DMThreads     []chatDMThreadOut      `json:"dmThreads,omitempty"`
}

// chatLinkLister is the optional ChatLinksOf method (*store.Store implements it on ChatLinks, and
// SlackLink.Store exposes it as well).
type chatLinkLister interface {
	ChatLinksOf(ctx context.Context, sub string) ([]store.ChatLink, error)
}

type chatCommentIn struct {
	Room      string `json:"room"`
	Channel   string `json:"channel"`
	Thread    string `json:"thread"`
	MessageTS string `json:"messageTS"`
	User      string `json:"user"`
	Text      string `json:"text"`
}

type chatCommentPostOut struct {
	Result string `json:"result"`
	Seq    int64  `json:"seq,omitempty"`
}

// chatCommentGet serves GET /api/chat/comments/{room}/{seq} to a configured chat provider's
// sponsored principal. Non-team_comment events are refused with 404; non-public rooms when
// allowPrivateRepos is false return a restricted stub with zero author or text.
func (s *Server) chatCommentGet(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	roomID := r.PathValue("room")
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if !envelope.ValidID(roomID) || err != nil || seq <= 0 {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if s.Rooms == nil || s.Log == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	roomCR, found, err := s.room(ctx, roomID)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat comment unreadable", "read", "room", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || roomCR.Spec.Repository == "" || !s.chatSponsoredRepoAllowed(p, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	restricted := roomCR.Spec.DataClass != "public" && !cfg.AllowPrivateRepos
	evs, err := s.Log.Range(ctx, roomID, seq-1, 1)
	switch {
	case errors.Is(err, store.ErrNoRoom):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	case err != nil:
		s.log().WarnContext(ctx, "chat comment unreadable", "read", "events", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case len(evs) == 0 || evs[0].Seq != seq:
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	ev := evs[0]
	if ev.Type != envelope.Message {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	var mp envelope.MessagePayload
	if err := json.Unmarshal(ev.Payload, &mp); err != nil || mp.Kind != envelope.KindTeamComment {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	authorSub, _ := strings.CutPrefix(ev.Actor.ID, "human:")
	mentions := s.resolveCommentMentions(ctx, cfg, roomCR, seq, authorSub, mp.Mentions, restricted)
	// Lock 3: never return text, author, repository, title, or DM threads for non-public rooms
	// unless allowPrivateRepos is set; verified mention targets are stub-only.
	if restricted {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, chatCommentOut{
			Room:       roomID,
			Seq:        seq,
			Restricted: true,
			Mentions:   mentions,
		})
		return
	}
	author := ""
	if authorSub != "" {
		author = s.actorAuthorLogin(ctx, roomCR, authn.Principal{
			Kind: envelope.ActorHuman,
			ID:   ev.Actor.ID,
			Sub:  authorSub,
		})
	}
	var rawDMThreads []store.ChatDMThread
	if s.ChatDMThreads != nil {
		var derr error
		rawDMThreads, derr = s.ChatDMThreads.ChatDMThreadsByRoom(ctx, cfg.Name, cfg.WorkspaceID, roomID, s.now())
		if derr != nil {
			s.log().WarnContext(ctx, "chat comment dm threads unreadable", "room", roomID, errAttr(derr))
			rawDMThreads = nil
		}
	}
	originChannel, originThread := s.commentOrigin(ctx, cfg, roomID, mp.ExternalID, rawDMThreads)
	var issue int
	var roomTitle string
	if t := roomCR.Status.Task; t != nil {
		issue = int(t.Issue)
		roomTitle = t.IssueTitle
	}
	dmThreads := s.filterCommentDMThreads(ctx, cfg, roomCR, authorSub, rawDMThreads)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, chatCommentOut{
		Room:          roomID,
		Seq:           seq,
		Author:        author,
		Via:           mp.Via,
		Text:          mp.Text,
		Restricted:    false,
		OriginChannel: originChannel,
		OriginThread:  originThread,
		Repository:    roomCR.Spec.Repository,
		Issue:         issue,
		RoomTitle:     roomTitle,
		Mentions:      mentions,
		DMThreads:     dmThreads,
	})
}

func (s *Server) chatLinksOf(ctx context.Context, sub string) ([]store.ChatLink, bool, error) {
	if lister, ok := s.ChatLinks.(chatLinkLister); ok && lister != nil {
		links, err := lister.ChatLinksOf(ctx, sub)
		return links, true, err
	}
	if s.SlackLink != nil && s.SlackLink.Store != nil {
		links, err := s.SlackLink.Store.ChatLinksOf(ctx, sub)
		return links, true, err
	}
	return nil, false, nil
}

func (s *Server) roomMuted(ctx context.Context, principal, roomID string) (bool, error) {
	if s.Subscriptions == nil {
		return false, nil
	}
	rows, err := s.Subscriptions.SubscriptionsFor(ctx, principal)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.TargetKind == store.TargetRoom && row.TargetID == roomID {
			return row.Mode == store.SubMute, nil
		}
	}
	return false, nil
}

// latestChatUser returns the most recently linked user ID for (provider, workspace) from links
// (ChatLinksOf returns oldest-first).
func latestChatUser(links []store.ChatLink, provider, workspace string) string {
	var best store.ChatLink
	found := false
	for _, l := range links {
		if l.Provider != provider || l.Workspace != workspace || !chatUserShaped(provider, l.User) {
			continue
		}
		if !found || !l.LinkedAt.Before(best.LinkedAt) {
			best = l
			found = true
		}
	}
	if !found {
		return ""
	}
	return best.User
}

// resolveCommentMentions resolves @login mentions in a KindTeamComment to verified provider user
// IDs, failing closed on any missing link, inactive user, GitHub read denial, or room mute.
func (s *Server) resolveCommentMentions(ctx context.Context, cfg ProviderConfig, roomCR *v1alpha1.Room, seq int64,
	authorSub string, logins []string, stubOnly bool) []chatMentionTargetOut {
	if len(logins) == 0 || s.Identity == nil || s.Access == nil {
		return nil
	}
	var delivered map[string]bool
	if s.ChatDMThreads != nil {
		var err error
		delivered, err = s.ChatDMThreads.ChatMentionDeliveredUsers(ctx, cfg.Name, cfg.WorkspaceID, roomCR.Name, seq, s.now())
		if err != nil {
			s.log().WarnContext(ctx, "chat comment mention deliveries unreadable", "room", roomCR.Name, "seq", seq, errAttr(err))
			delivered = nil
		}
	}
	seenLogins := map[string]bool{}
	seenUsers := map[string]bool{}
	var out []chatMentionTargetOut
	for _, raw := range logins {
		login := strings.ToLower(strings.TrimSpace(raw))
		if !validHumanGitHubLogin(login) || seenLogins[login] {
			continue
		}
		seenLogins[login] = true
		principal, reject := s.resolveGitHubLogin(ctx, roomCR.Spec.Repository, login)
		if reject != "" {
			continue
		}
		sub, ok := strings.CutPrefix(principal, "human:")
		if !ok || sub == "" || (authorSub != "" && sub == authorSub) {
			continue
		}
		person := authn.Principal{Kind: envelope.ActorHuman, ID: principal, Sub: sub}
		if err := s.active(ctx, person); err != nil {
			continue
		}
		rctx, rcancel := context.WithTimeout(ctx, accessWait)
		canRead, err := s.Access.CanRead(rctx, roomCR.Spec.Repository, login)
		rcancel()
		if err != nil || !canRead {
			continue
		}
		muted, err := s.roomMuted(ctx, principal, roomCR.Name)
		if err != nil {
			s.log().WarnContext(ctx, "chat comment: subscriptions unreadable", "room", roomCR.Name, errAttr(err))
			continue
		}
		if muted {
			continue
		}
		links, hasLister, err := s.chatLinksOf(ctx, sub)
		if !hasLister {
			return nil
		}
		if err != nil {
			s.log().WarnContext(ctx, "chat comment: chat links unreadable", "room", roomCR.Name, errAttr(err))
			continue
		}
		userID := latestChatUser(links, cfg.Name, cfg.WorkspaceID)
		if userID == "" || seenUsers[userID] {
			continue
		}
		seenUsers[userID] = true
		target := chatMentionTargetOut{
			UserID:    userID,
			StubOnly:  stubOnly,
			Delivered: delivered[userID],
		}
		if !stubOnly {
			target.Login = login
		}
		out = append(out, target)
	}
	return out
}

// commentOrigin extracts the originating channel from ExternalID (<provider>:<channel>:<msgTS>)
// and resolves its thread ID from the room's bound channel thread or live DM threads.
func (s *Server) commentOrigin(ctx context.Context, cfg ProviderConfig, roomID, externalID string, rawDMThreads []store.ChatDMThread) (channel, thread string) {
	parts := strings.SplitN(externalID, ":", 3)
	if len(parts) != 3 || parts[0] != cfg.Name || !chatChannelShaped(cfg.Name, parts[1]) {
		return "", ""
	}
	channel = parts[1]
	if s.ChatThreads != nil {
		if th, found, err := s.ChatThreads.ChatThreadByRoom(ctx, cfg.Name, cfg.WorkspaceID, roomID, s.now()); err == nil && found && th.Channel == channel {
			return channel, th.Thread
		}
	}
	for _, dm := range rawDMThreads {
		if dm.Channel == channel {
			return channel, dm.Thread
		}
	}
	return channel, ""
}

// filterCommentDMThreads returns the live DM threads whose owners are still linked, active, able
// to read the room's repository, not muted on the room, and not the comment's own author.
func (s *Server) filterCommentDMThreads(ctx context.Context, cfg ProviderConfig, roomCR *v1alpha1.Room,
	authorSub string, raw []store.ChatDMThread) []chatDMThreadOut {
	if len(raw) == 0 || s.ChatLinks == nil || s.Identity == nil || s.Access == nil {
		return nil
	}
	var out []chatDMThreadOut
	for _, dm := range raw {
		sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, dm.UserID)
		if err != nil || !found || sub == "" {
			continue
		}
		if authorSub != "" && sub == authorSub {
			continue
		}
		principal := "human:" + sub
		person := authn.Principal{Kind: envelope.ActorHuman, ID: principal, Sub: sub}
		if err := s.active(ctx, person); err != nil {
			continue
		}
		rctx, rcancel := context.WithTimeout(ctx, accessWait)
		login, err := s.Identity.Login(rctx, sub, roomCR.Spec.Repository)
		if err != nil || login == "" {
			rcancel()
			continue
		}
		canRead, err := s.Access.CanRead(rctx, roomCR.Spec.Repository, login)
		rcancel()
		if err != nil || !canRead {
			continue
		}
		muted, err := s.roomMuted(ctx, principal, roomCR.Name)
		if err != nil {
			s.log().WarnContext(ctx, "chat comment: subscriptions unreadable", "room", roomCR.Name, errAttr(err))
			continue
		}
		if muted {
			continue
		}
		out = append(out, chatDMThreadOut{
			Room:    dm.RoomID,
			UserID:  dm.UserID,
			Channel: dm.Channel,
			Thread:  dm.Thread,
			LastSeq: dm.LastSeq,
		})
	}
	return out
}

// chatCommentPost serves POST /api/chat/comments to a configured chat provider's sponsored
// principal: validates the payload, checks room existence, Lock 3, seal, active chat_links (D17),
// GitHub CanRead standing (D5), dedup in chat_comment_dedup, redacts before mention extraction,
// appends KindTeamComment, and records team_mentions.
func (s *Server) chatCommentPost(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	in, ok := decodeChatCommentBody(w, r)
	if !ok || !chatCommentShapedIn(cfg.Name, in, s.ChatDMThreads != nil) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	via := cfg.Name
	extID := cfg.Name + ":" + in.Channel + ":" + in.MessageTS
	initial := envelope.MessagePayload{
		Kind:       envelope.KindTeamComment,
		Text:       in.Text,
		Delivery:   envelope.DeliveryNone,
		Via:        via,
		ExternalID: extID,
	}
	if err := initial.ValidateTeamComment(); err != nil {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if !s.take(&s.readLimits, cfg.Name+"/"+cfg.WorkspaceID+"/"+in.User) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	if s.Rooms == nil || s.Log == nil || s.Actor == nil || s.Actor.Log == nil || s.Actor.Redactor == nil ||
		s.ChatLinks == nil || s.ChatCommentDedup == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	roomCR, found, err := s.room(ctx, in.Room)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat comment unreadable", "read", "room", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || roomCR.Spec.Repository == "" || !s.chatSponsoredRepoAllowed(p, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	var dmRow store.ChatDMThread
	isDM := chatIsDM(cfg.Name, in.Channel)
	if isDM {
		var dmFound bool
		dmRow, dmFound, err = s.ChatDMThreads.ChatDMThreadByChannel(ctx, cfg.Name, cfg.WorkspaceID, in.Channel, in.Thread, s.now())
		switch {
		case err != nil:
			s.log().WarnContext(ctx, "chat comment unreadable", "read", "chat dm thread", errAttr(err))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		case !dmFound || dmRow.RoomID != in.Room || dmRow.UserID != in.User:
			s.recordChatTeamComment(ctx, via, "refused")
			chatAnswer(w, http.StatusNotFound, slackNotFound)
			return
		}
	}
	if roomCR.Spec.DataClass != "public" && !cfg.AllowPrivateRepos {
		s.recordChatTeamComment(ctx, via, "restricted")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: chatCommentRestricted})
		return
	}
	st, err := s.Log.Room(ctx, in.Room)
	switch {
	case errors.Is(err, store.ErrNoRoom):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	case err != nil:
		s.log().WarnContext(ctx, "chat comment unreadable", "read", "room state", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case st.Sealed:
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackSealed})
		return
	}
	sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, in.User)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat comment unreadable", "read", "chat link", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || sub == "":
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotLinked})
		return
	}
	if roomCR.Spec.Repository == "" || s.Identity == nil || s.Access == nil {
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotPermitted})
		return
	}
	rctx, rcancel := context.WithTimeout(ctx, accessWait)
	login, err := s.Identity.Login(rctx, sub, roomCR.Spec.Repository)
	switch {
	case errors.Is(err, ghidentity.ErrInactive):
		rcancel()
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotLinked})
		return
	case errors.Is(err, repoaccess.ErrNoRepository):
		rcancel()
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotPermitted})
		return
	case err != nil:
		rcancel()
		s.log().WarnContext(ctx, "chat comment: GitHub identity unverified", "room", roomCR.Name, errAttr(err))
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusServiceUnavailable, chatCommentPostOut{Result: reasonAccessUnverified})
		return
	case login == "":
		rcancel()
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotLinked})
		return
	}
	canRead, err := s.Access.CanRead(rctx, roomCR.Spec.Repository, login)
	rcancel()
	if err != nil {
		s.log().WarnContext(ctx, "chat comment: GitHub read check failed", "room", roomCR.Name, errAttr(err))
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusServiceUnavailable, chatCommentPostOut{Result: reasonAccessUnverified})
		return
	}
	if !canRead {
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackNotPermitted})
		return
	}
	existingRoom, existingSeq, found, err := s.ChatCommentDedup.LookupChatCommentDedup(ctx, cfg.Name, cfg.WorkspaceID, in.Channel, in.MessageTS)
	if err != nil {
		s.log().WarnContext(ctx, "chat comment dedup unreadable", "room", roomCR.Name, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	if found {
		s.recordChatTeamComment(ctx, via, "duplicate")
		out := chatCommentPostOut{Result: chatCommentDuplicate}
		if existingRoom == roomCR.Name {
			out.Seq = existingSeq
		}
		writeChatCommentPost(w, http.StatusOK, out)
		return
	}

	// Redact BEFORE mention extraction and persistence so no secret reaches Postgres or team_mentions.
	draft := envelope.Draft{
		RoomID:       roomCR.Name,
		Type:         envelope.Message,
		Payload:      envelope.Must(initial),
		Actor:        envelope.Actor{Kind: envelope.ActorHuman, ID: "human:" + sub},
		Origin:       envelope.OriginClient,
		OriginClient: cfg.Name + ":" + cfg.WorkspaceID + ":team_comment",
		OriginSeq:    positiveSeq(strings.Join([]string{cfg.Name, cfg.WorkspaceID, in.Channel, in.MessageTS}, "\x00")),
	}
	draft, err = s.Actor.redacted(ctx, draft)
	if err != nil {
		s.log().WarnContext(ctx, "chat comment redaction failed", "room", roomCR.Name, errAttr(err))
		s.recordChatTeamComment(ctx, via, "refused")
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	var stored envelope.MessagePayload
	if err := json.Unmarshal(draft.Payload, &stored); err != nil {
		s.recordChatTeamComment(ctx, via, "refused")
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	authorLogin := strings.ToLower(strings.TrimSpace(login))
	if !validHumanGitHubLogin(authorLogin) {
		authorLogin = ""
	}
	var mentions []string
	for _, m := range envelope.ExtractMentions(stored.Text) {
		if authorLogin != "" && m == authorLogin {
			continue
		}
		mentions = append(mentions, m)
	}
	if len(mentions) > 0 {
		stored.Mentions = mentions
		if err := stored.ValidateTeamComment(); err != nil {
			s.recordChatTeamComment(ctx, via, "refused")
			chatAnswer(w, http.StatusBadRequest, slackBadRequest)
			return
		}
		draft.Payload = envelope.Must(stored)
	}

	ev, dup, err := s.Actor.Log.Append(ctx, draft)
	switch {
	case errors.Is(err, store.ErrSealed):
		s.recordChatTeamComment(ctx, via, "refused")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: slackSealed})
		return
	case err != nil:
		s.log().WarnContext(ctx, "chat comment append failed", "room", roomCR.Name, errAttr(err))
		s.recordChatTeamComment(ctx, via, "refused")
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case dup:
		s.recordChatTeamComment(ctx, via, "duplicate")
		writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: chatCommentDuplicate, Seq: ev.Seq})
		return
	}

	if _, err := s.ChatCommentDedup.RecordChatCommentDedup(ctx, store.ChatCommentDedup{
		Provider:  cfg.Name,
		Workspace: cfg.WorkspaceID,
		Channel:   in.Channel,
		MessageID: in.MessageTS,
		RoomID:    roomCR.Name,
		Seq:       ev.Seq,
	}, s.now()); err != nil {
		s.log().WarnContext(ctx, "chat comment appended, dedup row not recorded", "room", roomCR.Name, "seq", ev.Seq, errAttr(err))
	}
	s.recordChatTeamComment(ctx, via, "accepted")
	if len(mentions) > 0 && s.Mentions != nil {
		n, merr := s.Mentions.RecordMentions(ctx, roomCR.Name, ev.Seq, authorLogin, mentions)
		if merr != nil {
			s.log().WarnContext(ctx, "chat comment appended, mentions not recorded", "room", roomCR.Name, "seq", ev.Seq, errAttr(merr))
		} else if n > 0 {
			s.recordChatMention(ctx, via, "recorded", int64(n))
		}
	}
	if s.Mentions != nil && authorLogin != "" {
		if _, merr := s.Mentions.MarkMentionsRead(ctx, roomCR.Name, authorLogin, s.now()); merr != nil {
			s.log().WarnContext(ctx, "chat comment appended, mentions not marked read", "room", roomCR.Name, "seq", ev.Seq, errAttr(merr))
		}
	}
	if isDM && s.ChatDMThreads != nil {
		dmRow.LastSeq = ev.Seq
		if derr := s.ChatDMThreads.UpsertChatDMThread(ctx, dmRow, s.now()); derr != nil {
			s.log().WarnContext(ctx, "chat comment appended, dm thread last_seq not refreshed", "room", roomCR.Name, "seq", ev.Seq, errAttr(derr))
		}
	}
	writeChatCommentPost(w, http.StatusOK, chatCommentPostOut{Result: chatCommentRecorded, Seq: ev.Seq})
}

func decodeChatCommentBody(w http.ResponseWriter, r *http.Request) (chatCommentIn, bool) {
	var in chatCommentIn
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return in, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, chatCommentBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		return in, false
	}
	return in, true
}

func chatCommentShapedIn(provider string, in chatCommentIn, allowDM bool) bool {
	return envelope.ValidID(in.Room) && chatChannelShaped(provider, in.Channel) &&
		(allowDM || !chatIsDM(provider, in.Channel)) &&
		chatThreadShaped(provider, in.Thread) && chatThreadShaped(provider, in.MessageTS) &&
		chatUserShaped(provider, in.User)
}

func writeChatCommentPost(w http.ResponseWriter, status int, out chatCommentPostOut) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	writeJSON(w, out)
}

func (s *Server) recordChatTeamComment(ctx context.Context, via, outcome string) {
	if s.Metrics != nil {
		s.Metrics.TeamComment(ctx, via, outcome)
	}
}

func (s *Server) recordChatMention(ctx context.Context, via, outcome string, count int64) {
	if s.Metrics != nil && count > 0 {
		s.Metrics.Mention(ctx, via, outcome, count)
	}
}
