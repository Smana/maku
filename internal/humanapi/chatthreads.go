// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
)

// The chat thread bindings (v5 §1.2, Q7): which provider thread (or DM) a room's task is narrated
// in, kept in Postgres rather than an adapter's ConfigMap. A row is one room's: a thread hosts
// several rooms (a wholePlans plan's secondary rooms, a coordination family, ruling R-B2), and a
// room is bound to its thread at its first write. Every read and write is scoped to the
// caller's configured (provider, workspace), taken from its sponsored principal and never from the
// request: a body that names a workspace is refused as an unknown field.

// chatThreadsPath is the collection route; chatThreadsPath + "/{room}" is one room's binding.
const chatThreadsPath = "/api/chat/threads"

// chatThreadBody caps a thread request: a dozen short ids.
const chatThreadBody = 8 << 10

// chatIDRE is a provider id outside Slack's own shapes: the chat identity charset (Matrix's "!"
// and ":" included), at most 128.
var chatIDRE = regexp.MustCompile(`^[A-Za-z0-9._=@:!+-]{1,128}$`)

// ChatThreadStore is the part of the store the thread routes read and write; *store.Store has it.
type ChatThreadStore interface {
	UpsertChatThread(ctx context.Context, t store.ChatThread, now time.Time) error
	ChatThreads(ctx context.Context, provider, workspace, channel, thread string, now time.Time) ([]store.ChatThread, error)
	ChatThreadByRoom(ctx context.Context, provider, workspace, roomID string, now time.Time) (store.ChatThread, bool, error)
	PatchChatThread(ctx context.Context, provider, workspace, roomID string, p store.ChatThreadPatch, now time.Time) (bool, error)
}

// chatThreadIn is PUT /api/chat/threads's body: one room's binding to its thread, without its
// scope and without isDM, which the broker derives from the channel id (v5 §1.1). Author and filer
// may be empty: an upkeep room has neither.
type chatThreadIn struct {
	Channel       string `json:"channel"`
	Thread        string `json:"thread"`
	Room          string `json:"room"`
	Repository    string `json:"repository"`
	Author        string `json:"author"`
	Filer         string `json:"filer"`
	FeedChannel   string `json:"feedChannel,omitempty"`
	FeedMessage   string `json:"feedMessage,omitempty"`
	PinnedMessage string `json:"pinnedMessage,omitempty"`
	TaskID        string `json:"taskID,omitempty"`
	RootMessageID string `json:"rootMessageId,omitempty"`
	ProjectID     string `json:"projectId,omitempty"`
}

// chatThreadOut is one binding as the routes answer it: the room's per-thread state (its end line,
// whether its done notification mentioned, a coordination parent's marker) when set.
type chatThreadOut struct {
	chatThreadIn
	EndMessage    string    `json:"endMessage,omitempty"`
	DoneMentioned bool      `json:"doneMentioned,omitempty"`
	Coordination  string    `json:"coordination,omitempty"`
	IsDM          bool      `json:"isDM"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// chatThreadOutOf is t as the routes answer it.
func chatThreadOutOf(t store.ChatThread) chatThreadOut {
	return chatThreadOut{chatThreadIn: chatThreadIn{Channel: t.Channel, Thread: t.Thread, Room: t.RoomID, Repository: t.Repository,
		Author: t.AuthorUser, Filer: t.FilerUser, FeedChannel: t.FeedChannelID, FeedMessage: t.FeedMessageID,
		PinnedMessage: t.PinnedMessageID, TaskID: t.TaskID, RootMessageID: t.RootMessageID, ProjectID: t.ProjectID},
		EndMessage: t.EndMessageID, DoneMentioned: t.DoneMentioned,
		Coordination: t.Coordination, IsDM: t.IsDM, ExpiresAt: t.ExpiresAt}
}

// chatThreadPatch is PATCH /api/chat/threads/{room}'s body: the fields it sets, absent ones kept.
type chatThreadPatch struct {
	FeedChannel   *string `json:"feedChannel,omitempty"`
	FeedMessage   *string `json:"feedMessage,omitempty"`
	PinnedMessage *string `json:"pinnedMessage,omitempty"`
	TaskID        *string `json:"taskID,omitempty"`
	EndMessage    *string `json:"endMessage,omitempty"`
	DoneMentioned *bool   `json:"doneMentioned,omitempty"`
	Coordination  *string `json:"coordination,omitempty"`
	RootMessageID *string `json:"rootMessageId,omitempty"`
	ProjectID     *string `json:"projectId,omitempty"`
}

// chatThreadRoutes registers the four thread routes.
func (s *Server) chatThreadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+chatThreadsPath, s.chatThreadGet)
	mux.HandleFunc("PUT "+chatThreadsPath, s.chatThreadPut)
	mux.HandleFunc("GET "+chatThreadsPath+"/{room}", s.chatThreadGetRoom)
	mux.HandleFunc("PATCH "+chatThreadsPath+"/{room}", s.chatThreadPatch)
}

// chatThreadGet is GET /api/chat/threads?channel=&thread=: every room the caller's thread hosts,
// {"threads": [...]}, oldest binding first; an unbound thread is an empty list, not a 404.
func (s *Server) chatThreadGet(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	channel, thread := r.URL.Query().Get("channel"), r.URL.Query().Get("thread")
	if !chatChannelShaped(cfg.Name, channel) || !chatThreadShaped(cfg.Name, thread) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	rows, err := s.ChatThreads.ChatThreads(r.Context(), cfg.Name, cfg.WorkspaceID, channel, thread, s.now())
	if err != nil {
		s.log().WarnContext(r.Context(), "chat thread unreadable", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	out := make([]chatThreadOut, 0, len(rows))
	for _, t := range rows {
		out = append(out, chatThreadOutOf(t))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Threads []chatThreadOut `json:"threads"`
	}{out})
}

// chatThreadGetRoom is GET /api/chat/threads/{room}: the caller's binding of that room.
func (s *Server) chatThreadGetRoom(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	room := r.PathValue("room")
	if !envelope.ValidID(room) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	t, found, err := s.ChatThreads.ChatThreadByRoom(r.Context(), cfg.Name, cfg.WorkspaceID, room, s.now())
	s.chatThreadFound(w, r, t, found, err)
}

func (s *Server) chatThreadFound(w http.ResponseWriter, r *http.Request, t store.ChatThread, found bool, err error) {
	switch {
	case err != nil:
		s.log().WarnContext(r.Context(), "chat thread unreadable", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
	case !found:
		chatAnswer(w, http.StatusNotFound, slackNotFound)
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, struct {
			Thread chatThreadOut `json:"thread"`
		}{chatThreadOutOf(t)})
	}
}

// chatThreadPut is PUT /api/chat/threads: bind one room to a thread of the caller's at its first
// write. The room must exist (404 not_found otherwise): a binding squatted on a room not yet minted
// would lock its real thread out for the row's lifetime. The same binding again refreshes its
// expiry; a room already bound to another thread or identity is 409 thread_conflict, another room
// of the same thread is not, and the presentation and state columns change only through PATCH.
func (s *Server) chatThreadPut(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	var in chatThreadIn
	if !decodeChatBody(w, r, &in) || !chatThreadShapedIn(cfg.Name, in) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if s.Log == nil {
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	switch _, err := s.Log.Room(r.Context(), in.Room); {
	case errors.Is(err, store.ErrNoRoom):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	case err != nil:
		s.log().WarnContext(r.Context(), "chat thread unreadable", "read", "room", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	err := s.ChatThreads.UpsertChatThread(r.Context(), store.ChatThread{Provider: cfg.Name, Workspace: cfg.WorkspaceID,
		Channel: in.Channel, Thread: in.Thread, RoomID: in.Room, Repository: in.Repository, AuthorUser: in.Author,
		FilerUser: in.Filer, IsDM: chatIsDM(cfg.Name, in.Channel), FeedChannelID: in.FeedChannel, FeedMessageID: in.FeedMessage,
		PinnedMessageID: in.PinnedMessage, TaskID: in.TaskID, RootMessageID: in.RootMessageID, ProjectID: in.ProjectID}, s.now())
	switch {
	case errors.Is(err, store.ErrChatThreadConflict):
		s.ChatProof.countedResult(r.Context(), cfg, "", chatThreadConflict, nil)
		chatAnswer(w, http.StatusConflict, chatThreadConflict)
	case err != nil:
		s.log().WarnContext(r.Context(), "chat thread unwritable", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
	default:
		chatAnswer(w, http.StatusOK, "ok")
	}
}

// chatThreadPatch is PATCH /api/chat/threads/{room}: set the feed, pinned message, task, end line,
// done mention or coordination marker of the caller's binding of that room, refreshing its expiry.
func (s *Server) chatThreadPatch(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	room := r.PathValue("room")
	var in chatThreadPatch
	if !envelope.ValidID(room) || !decodeChatBody(w, r, &in) || !chatPatchShaped(cfg.Name, in) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	found, err := s.ChatThreads.PatchChatThread(r.Context(), cfg.Name, cfg.WorkspaceID, room,
		store.ChatThreadPatch{FeedChannelID: in.FeedChannel, FeedMessageID: in.FeedMessage, PinnedMessageID: in.PinnedMessage,
			TaskID: in.TaskID, EndMessageID: in.EndMessage, DoneMentioned: in.DoneMentioned, Coordination: in.Coordination,
			RootMessageID: in.RootMessageID, ProjectID: in.ProjectID}, s.now())
	switch {
	case err != nil:
		s.log().WarnContext(r.Context(), "chat thread unwritable", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
	case !found:
		chatAnswer(w, http.StatusNotFound, slackNotFound)
	default:
		chatAnswer(w, http.StatusOK, "ok")
	}
}

// decodeChatBody reads a strict JSON body into v: application/json, one value, no unknown field.
func decodeChatBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, chatThreadBody))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && !dec.More()
}

// chatAnswer writes {"result": code} with status.
func chatAnswer(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeJSON(w, slackDecisionResult{Result: code})
}

// chatThreadShapedIn checks every id of a binding against its provider's shape; the optional ones,
// author and filer included (an upkeep room has neither), may be empty.
func chatThreadShapedIn(provider string, in chatThreadIn) bool {
	return chatChannelShaped(provider, in.Channel) && chatThreadShaped(provider, in.Thread) && envelope.ValidID(in.Room) &&
		repositoryRE.MatchString(in.Repository) && (in.Author == "" || chatUserShaped(provider, in.Author)) &&
		(in.Filer == "" || chatUserShaped(provider, in.Filer)) &&
		(in.FeedChannel == "" || chatChannelShaped(provider, in.FeedChannel)) &&
		(in.FeedMessage == "" || chatThreadShaped(provider, in.FeedMessage)) &&
		(in.PinnedMessage == "" || chatThreadShaped(provider, in.PinnedMessage)) &&
		(in.TaskID == "" || envelope.ValidID(in.TaskID)) &&
		(in.RootMessageID == "" || chatThreadShaped(provider, in.RootMessageID)) &&
		(in.ProjectID == "" || envelope.ValidID(in.ProjectID))
}

// chatPatchShaped is chatThreadShapedIn for the fields a patch sets; an empty value clears one. The
// end line is a message id; the coordination marker an opaque token of the chat id charset.
func chatPatchShaped(provider string, in chatThreadPatch) bool {
	ok := func(p *string, shaped func(string) bool) bool { return p == nil || *p == "" || shaped(*p) }
	return ok(in.FeedChannel, func(v string) bool { return chatChannelShaped(provider, v) }) &&
		ok(in.FeedMessage, func(v string) bool { return chatThreadShaped(provider, v) }) &&
		ok(in.PinnedMessage, func(v string) bool { return chatThreadShaped(provider, v) }) &&
		ok(in.TaskID, envelope.ValidID) &&
		ok(in.EndMessage, func(v string) bool { return chatThreadShaped(provider, v) }) &&
		ok(in.Coordination, chatIDRE.MatchString) &&
		ok(in.RootMessageID, func(v string) bool { return chatThreadShaped(provider, v) }) &&
		ok(in.ProjectID, envelope.ValidID)
}

// chatChannelShaped is a provider's channel (or DM) id: Slack's C…/G…/D….
func chatChannelShaped(provider, id string) bool {
	if provider == "slack" {
		return slackChannelRE.MatchString(id)
	}
	return chatIDRE.MatchString(id)
}

// chatIsDM is whether a provider's channel id is a direct message: Slack's D….
func chatIsDM(provider, channel string) bool {
	return provider == "slack" && strings.HasPrefix(channel, "D")
}

// chatThreadShaped is a provider's thread or message id: Slack's message ts.
func chatThreadShaped(provider, id string) bool {
	if provider == "slack" {
		return slackMessageTSRE.MatchString(id)
	}
	return chatIDRE.MatchString(id)
}
