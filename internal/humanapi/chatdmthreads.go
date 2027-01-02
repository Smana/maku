// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/store"
)

// Chat DM thread routes (Slack team room DMs):
//   - PUT /api/chat/dm-threads: records or refreshes a participant's DM thread binding for a room,
//     optionally recording a mention delivery sequence at the same time.
//   - POST /api/chat/dm-threads/delivered: idempotently records that a comment mention was
//     delivered to one provider user.
//   - POST /api/chat/dm-threads/{room}/mute: mutes DM follow-up notifications for a linked, active
//     provider user with live GitHub read standing on the room's repository.

const chatDMThreadsPath = "/api/chat/dm-threads"

// ChatDMThreadStore persists per-participant DM thread bindings and mention delivery records;
// *store.Store implements it.
type ChatDMThreadStore interface {
	UpsertChatDMThread(ctx context.Context, t store.ChatDMThread, now time.Time) error
	ChatDMThreadsByRoom(ctx context.Context, provider, workspace, roomID string, now time.Time) ([]store.ChatDMThread, error)
	ChatDMThreadByChannel(ctx context.Context, provider, workspace, channelID, threadID string, now time.Time) (store.ChatDMThread, bool, error)
	ChatMentionDeliveredUsers(ctx context.Context, provider, workspace, roomID string, seq int64, now time.Time) (map[string]bool, error)
	RecordChatMentionDelivery(ctx context.Context, provider, workspace, roomID string, seq int64, userID string, now time.Time) (alreadyDelivered bool, err error)
}

var _ ChatDMThreadStore = (*store.Store)(nil)

type chatDMThreadPutIn struct {
	Room         string `json:"room"`
	UserID       string `json:"userId"`
	Channel      string `json:"channel"`
	Thread       string `json:"thread"`
	LastSeq      int64  `json:"lastSeq,omitempty"`
	DeliveredSeq int64  `json:"deliveredSeq,omitempty"`
}

type chatMentionDeliveredIn struct {
	Room   string `json:"room"`
	Seq    int64  `json:"seq"`
	UserID string `json:"userId"`
}

type chatDMThreadMuteIn struct {
	UserID string `json:"userId"`
}

// chatDMThreadRoutes registers the DM thread management routes beside ChatProof.
func (s *Server) chatDMThreadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT "+chatDMThreadsPath, s.chatDMThreadPut)
	mux.HandleFunc("POST "+chatDMThreadsPath+"/delivered", s.chatDMThreadDelivered)
	mux.HandleFunc("POST "+chatDMThreadsPath+"/{room}/mute", s.chatDMThreadMute)
}

// chatDMThreadPut serves PUT /api/chat/dm-threads: upserts one participant's DM thread binding
// for a room and optionally marks DeliveredSeq as delivered.
func (s *Server) chatDMThreadPut(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	var in chatDMThreadPutIn
	if !decodeChatBody(w, r, &in) || !chatDMThreadPutShaped(cfg.Name, in) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	if s.Rooms == nil || s.ChatDMThreads == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	roomCR, found, err := s.room(ctx, in.Room)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat dm thread unreadable", "read", "room", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || roomCR.Spec.Repository == "" || !s.chatSponsoredRepoAllowed(p, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	now := s.now()
	if err := s.ChatDMThreads.UpsertChatDMThread(ctx, store.ChatDMThread{
		Provider:  cfg.Name,
		Workspace: cfg.WorkspaceID,
		RoomID:    in.Room,
		UserID:    in.UserID,
		Channel:   in.Channel,
		Thread:    in.Thread,
		LastSeq:   in.LastSeq,
	}, now); err != nil {
		s.log().WarnContext(ctx, "chat dm thread unwritable", "room", in.Room, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	if in.DeliveredSeq > 0 {
		if _, err := s.ChatDMThreads.RecordChatMentionDelivery(ctx, cfg.Name, cfg.WorkspaceID, in.Room, in.DeliveredSeq, in.UserID, now); err != nil {
			s.log().WarnContext(ctx, "chat mention delivery unwritable", "room", in.Room, "seq", in.DeliveredSeq, errAttr(err))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

// chatDMThreadDelivered serves POST /api/chat/dm-threads/delivered: records that a comment
// mention was delivered to userId and returns whether it had already been recorded.
func (s *Server) chatDMThreadDelivered(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	var in chatMentionDeliveredIn
	if !decodeChatBody(w, r, &in) || !envelope.ValidID(in.Room) || in.Seq <= 0 || !chatUserShaped(cfg.Name, in.UserID) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	if s.Rooms == nil || s.ChatDMThreads == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	roomCR, found, err := s.room(ctx, in.Room)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat mention delivery unreadable", "read", "room", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || roomCR.Spec.Repository == "" || !s.chatSponsoredRepoAllowed(p, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	already, err := s.ChatDMThreads.RecordChatMentionDelivery(ctx, cfg.Name, cfg.WorkspaceID, in.Room, in.Seq, in.UserID, s.now())
	if err != nil {
		s.log().WarnContext(ctx, "chat mention delivery unwritable", "room", in.Room, "seq", in.Seq, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		AlreadyDelivered bool `json:"alreadyDelivered"`
	}{AlreadyDelivered: already})
}

// chatDMThreadMute serves POST /api/chat/dm-threads/{room}/mute: mutes DM follow-up notifications
// for a linked, active user who still has live GitHub read permission on the room's repository.
func (s *Server) chatDMThreadMute(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	roomID := r.PathValue("room")
	var in chatDMThreadMuteIn
	if !envelope.ValidID(roomID) || !decodeChatBody(w, r, &in) || !chatUserShaped(cfg.Name, in.UserID) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if !s.take(&s.readLimits, cfg.Name+"/"+cfg.WorkspaceID+"/"+in.UserID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	if s.Rooms == nil || s.ChatLinks == nil || s.Subscriptions == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	roomCR, found, err := s.room(ctx, roomID)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat dm mute unreadable", "read", "room", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || roomCR.Spec.Repository == "" || !s.chatSponsoredRepoAllowed(p, roomCR.Spec.Repository):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, in.UserID)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat dm mute unreadable", "read", "chat link", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	case !found || sub == "":
		chatAnswer(w, http.StatusForbidden, slackNotLinked)
		return
	}
	principal := "human:" + sub
	if !memberPrincipal.MatchString(principal) {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	}
	person := authn.Principal{Kind: envelope.ActorHuman, ID: principal, Sub: sub}
	if err := s.active(ctx, person); err != nil {
		if errors.Is(err, ghidentity.ErrInactive) {
			chatAnswer(w, http.StatusForbidden, slackNotLinked)
			return
		}
		s.log().WarnContext(ctx, "chat dm mute: user state unverified", "room", roomCR.Name, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, reasonAccessUnverified)
		return
	}
	if s.Identity == nil || s.Access == nil {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	}
	rctx, rcancel := context.WithTimeout(ctx, accessWait)
	login, err := s.Identity.Login(rctx, sub, roomCR.Spec.Repository)
	switch {
	case errors.Is(err, ghidentity.ErrInactive):
		rcancel()
		chatAnswer(w, http.StatusForbidden, slackNotLinked)
		return
	case errors.Is(err, repoaccess.ErrNoRepository):
		rcancel()
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	case err != nil:
		rcancel()
		s.log().WarnContext(ctx, "chat dm mute: GitHub identity unverified", "room", roomCR.Name, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, reasonAccessUnverified)
		return
	case login == "":
		rcancel()
		chatAnswer(w, http.StatusForbidden, slackNotLinked)
		return
	}
	canRead, err := s.Access.CanRead(rctx, roomCR.Spec.Repository, login)
	rcancel()
	if err != nil {
		s.log().WarnContext(ctx, "chat dm mute: GitHub read check failed", "room", roomCR.Name, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, reasonAccessUnverified)
		return
	}
	if !canRead {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	}
	if _, err := s.Subscriptions.UpsertSubscription(ctx, store.Subscription{
		Principal:  principal,
		TargetKind: store.TargetRoom,
		TargetID:   roomCR.Name,
		Mode:       store.SubMute,
	}); err != nil {
		s.log().WarnContext(ctx, "chat dm mute: subscription upsert failed", "room", roomCR.Name, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	if s.Metrics != nil {
		s.Metrics.Subscription(ctx, store.TargetRoom, store.SubMute)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func chatDMThreadPutShaped(provider string, in chatDMThreadPutIn) bool {
	return envelope.ValidID(in.Room) &&
		chatUserShaped(provider, in.UserID) &&
		chatChannelShaped(provider, in.Channel) &&
		chatIsDM(provider, in.Channel) &&
		chatThreadShaped(provider, in.Thread) &&
		in.LastSeq >= 0 &&
		in.DeliveredSeq >= 0
}
