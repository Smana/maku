// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Thread is one room's binding to the thread it is narrated in (R-B2: one row per room, a thread may
// host several): who asked and who filed it (empty for an upkeep row), its feed, pinned and end
// messages, whether its done line already mentioned, and the coordination parent it belongs to. IsDM
// and ExpiresAt are the broker's; Put never sends them.
type Thread struct {
	Channel       string    `json:"channel"`
	Thread        string    `json:"thread"`
	Room          string    `json:"room"`
	Repository    string    `json:"repository"`
	Author        string    `json:"author,omitempty"`
	Filer         string    `json:"filer,omitempty"`
	FeedChannel   string    `json:"feedChannel,omitempty"`
	FeedMessage   string    `json:"feedMessage,omitempty"`
	PinnedMessage string    `json:"pinnedMessage,omitempty"`
	TaskID        string    `json:"taskID,omitempty"`
	RootMessageID string    `json:"rootMessageId,omitempty"`
	ProjectID     string    `json:"projectId,omitempty"`
	EndMessage    string    `json:"endMessage,omitempty"`
	DoneMentioned bool      `json:"doneMentioned,omitempty"`
	Coordination  string    `json:"coordination,omitempty"`
	IsDM          bool      `json:"isDM,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitzero"`
}

// ThreadPatch is the fields a Patch sets: nil keeps a field, a pointer to "" clears it.
type ThreadPatch struct {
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

// ErrThreadConflict is a thread or a room already bound to another binding (409 thread_conflict).
var ErrThreadConflict = errors.New("chat: the thread or room is bound elsewhere")

// ErrNoRoom is a Put for a room the broker does not have (404 not_found).
var ErrNoRoom = errors.New("chat: no such room")

// ThreadStore is the thread bindings, scoped to the App's own provider and workspace by its principal.
// ByThread answers every room the thread hosts (none is an empty list); ByRoom answers false for no
// binding; Patch answers false for a room with none.
type ThreadStore interface {
	Put(ctx context.Context, t Thread) error
	ByThread(ctx context.Context, channel, thread string) ([]Thread, error)
	ByRoom(ctx context.Context, room string) (Thread, bool, error)
	Patch(ctx context.Context, room string, p ThreadPatch) (bool, error)
}

// BrokerThreadStore is ThreadStore over the broker's /api/chat/threads routes.
type BrokerThreadStore struct {
	Broker Broker
}

// threadPut is PUT /api/chat/threads's body, exactly the fields the broker's strict decoder takes: a
// row read back carries end, done and coordination state, which only Patch sets.
type threadPut struct {
	Channel       string `json:"channel"`
	Thread        string `json:"thread"`
	Room          string `json:"room"`
	Repository    string `json:"repository"`
	Author        string `json:"author,omitempty"`
	Filer         string `json:"filer,omitempty"`
	FeedChannel   string `json:"feedChannel,omitempty"`
	FeedMessage   string `json:"feedMessage,omitempty"`
	PinnedMessage string `json:"pinnedMessage,omitempty"`
	TaskID        string `json:"taskID,omitempty"`
	RootMessageID string `json:"rootMessageId,omitempty"`
	ProjectID     string `json:"projectId,omitempty"`
}

// Put binds a room to its thread at the room's first write (PUT /api/chat/threads, keyed by room);
// the same binding again refreshes its expiry. EndMessage, DoneMentioned and Coordination are never
// sent (the broker refuses them on PUT): they change only through Patch.
func (s BrokerThreadStore) Put(ctx context.Context, t Thread) error {
	body, err := json.Marshal(threadPut{Channel: t.Channel, Thread: t.Thread, Room: t.Room, Repository: t.Repository,
		Author: t.Author, Filer: t.Filer, FeedChannel: t.FeedChannel, FeedMessage: t.FeedMessage,
		PinnedMessage: t.PinnedMessage, TaskID: t.TaskID, RootMessageID: t.RootMessageID, ProjectID: t.ProjectID})
	if err != nil {
		return err
	}
	raw, status, err := s.Broker.roundTrip(ctx, request{method: http.MethodPut, path: threadsPath, body: body, json: true})
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusConflict:
		return ErrThreadConflict
	case http.StatusNotFound:
		return ErrNoRoom
	}
	return routeError(threadsPath, status, raw)
}

// ByThread is every room one thread hosts (GET /api/chat/threads?channel=&thread=).
func (s BrokerThreadStore) ByThread(ctx context.Context, channel, thread string) ([]Thread, error) {
	path := threadsPath + "?" + url.Values{"channel": {channel}, "thread": {thread}}.Encode()
	raw, status, err := s.Broker.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, routeError(threadsPath, status, raw)
	}
	var out struct {
		Threads *[]Thread `json:"threads"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("chat: threads decode: %w", err)
	}
	if out.Threads == nil {
		return nil, errors.New("chat: threads answer has no threads")
	}
	return *out.Threads, nil
}

// ByRoom is the binding of one room (GET /api/chat/threads/{room}).
func (s BrokerThreadStore) ByRoom(ctx context.Context, room string) (Thread, bool, error) {
	raw, status, err := s.Broker.roundTrip(ctx, request{method: http.MethodGet, path: threadsPath + "/" + url.PathEscape(room)})
	if err != nil {
		return Thread{}, false, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return Thread{}, false, nil
	default:
		return Thread{}, false, routeError(threadsPath, status, raw)
	}
	var out struct {
		Thread *Thread `json:"thread"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Thread{}, false, fmt.Errorf("chat: thread decode: %w", err)
	}
	if out.Thread == nil {
		return Thread{}, false, errors.New("chat: thread answer has no thread")
	}
	return *out.Thread, true, nil
}

// Patch sets a room's binding's feed, pinned message or task (PATCH /api/chat/threads/{room}),
// refreshing its expiry.
func (s BrokerThreadStore) Patch(ctx context.Context, room string, p ThreadPatch) (bool, error) {
	body, err := json.Marshal(p)
	if err != nil {
		return false, err
	}
	raw, status, err := s.Broker.roundTrip(ctx, request{method: http.MethodPatch, path: threadsPath + "/" + url.PathEscape(room),
		body: body, json: true})
	if err != nil {
		return false, err
	}
	switch status {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, routeError(threadsPath, status, raw)
}
