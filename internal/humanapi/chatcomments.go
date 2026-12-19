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

type chatCommentOut struct {
	Room       string `json:"room"`
	Seq        int64  `json:"seq"`
	Author     string `json:"author,omitempty"`
	Via        string `json:"via,omitempty"`
	Text       string `json:"text,omitempty"`
	Restricted bool   `json:"restricted"`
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
	case !found || roomCR.Spec.Repository == "" || !s.sponsoredRepoAllowed(p.ID, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	// Lock 3: never return text or author for non-public rooms unless allowPrivateRepos is set.
	if roomCR.Spec.DataClass != "public" && !cfg.AllowPrivateRepos {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, chatCommentOut{Room: roomID, Seq: seq, Restricted: true})
		return
	}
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
	author := ""
	if sub, ok := strings.CutPrefix(ev.Actor.ID, "human:"); ok && sub != "" {
		author = s.actorAuthorLogin(ctx, roomCR, authn.Principal{
			Kind: envelope.ActorHuman,
			ID:   ev.Actor.ID,
			Sub:  sub,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, chatCommentOut{
		Room:       roomID,
		Seq:        seq,
		Author:     author,
		Via:        mp.Via,
		Text:       mp.Text,
		Restricted: false,
	})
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
	if !ok || !chatCommentShapedIn(cfg.Name, in) {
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
	case !found || roomCR.Spec.Repository == "" || !s.sponsoredRepoAllowed(p.ID, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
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

func chatCommentShapedIn(provider string, in chatCommentIn) bool {
	return envelope.ValidID(in.Room) && chatChannelShaped(provider, in.Channel) &&
		!chatIsDM(provider, in.Channel) &&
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
