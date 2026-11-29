// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

// memThreads is the chat_threads table as the store keeps it: keyed by provider/workspace/channel/
// thread, one room per provider/workspace, each row bound at its first write.
type memThreads struct {
	mu   sync.Mutex
	rows map[string]store.ChatThread
}

func threadKey(provider, workspace, channel, thread string) string {
	return provider + "/" + workspace + "/" + channel + "/" + thread
}

func (m *memThreads) UpsertChatThread(_ context.Context, t store.ChatThread, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]store.ChatThread{}
	}
	k := threadKey(t.Provider, t.Workspace, t.Channel, t.Thread)
	for key, r := range m.rows {
		if key != k && r.Provider == t.Provider && r.Workspace == t.Workspace && r.RoomID == t.RoomID {
			return store.ErrChatThreadConflict
		}
	}
	if old, ok := m.rows[k]; ok {
		if old.RoomID != t.RoomID || old.Repository != t.Repository || old.AuthorUser != t.AuthorUser || old.FilerUser != t.FilerUser {
			return store.ErrChatThreadConflict
		}
		old.UpdatedAt, old.ExpiresAt = now, now.Add(store.ChatThreadTTL)
		m.rows[k] = old
		return nil
	}
	t.CreatedAt, t.UpdatedAt, t.ExpiresAt = now, now, now.Add(store.ChatThreadTTL)
	m.rows[k] = t
	return nil
}

func (m *memThreads) ChatThread(_ context.Context, provider, workspace, channel, thread string, _ time.Time) (store.ChatThread, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.rows[threadKey(provider, workspace, channel, thread)]
	return t, ok, nil
}

func (m *memThreads) ChatThreadByRoom(_ context.Context, provider, workspace, room string, _ time.Time) (store.ChatThread, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.rows {
		if t.Provider == provider && t.Workspace == workspace && t.RoomID == room {
			return t, true, nil
		}
	}
	return store.ChatThread{}, false, nil
}

func (m *memThreads) PatchChatThread(_ context.Context, provider, workspace, channel, thread string, p store.ChatThreadPatch, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := threadKey(provider, workspace, channel, thread)
	t, ok := m.rows[k]
	if !ok {
		return false, nil
	}
	for dst, src := range map[*string]*string{&t.FeedChannelID: p.FeedChannelID, &t.FeedMessageID: p.FeedMessageID,
		&t.PinnedMessageID: p.PinnedMessageID, &t.TaskID: p.TaskID} {
		if src != nil {
			*dst = *src
		}
	}
	t.UpdatedAt, t.ExpiresAt = now, now.Add(store.ChatThreadTTL)
	m.rows[k] = t
	return true, nil
}

// A second Slack App on another workspace: its own sponsored principal, its own scope.
var peerApp = authn.Principal{Kind: envelope.ActorSystem, ID: "system:peer-app", Sponsored: true, AccessToken: "t",
	Expiry: time.Now().Add(24 * time.Hour)}

const peerTeam = "T09PEER"

// knownRooms is the log with only the rooms it names: any other is store.ErrNoRoom.
type knownRooms struct {
	Log
	ids map[string]bool
}

func (k knownRooms) Room(ctx context.Context, id string) (store.RoomState, error) {
	if !k.ids[id] {
		return store.RoomState{}, store.ErrNoRoom
	}
	return k.Log.Room(ctx, id)
}

// chatThreadsOn serves the thread routes over threads for two providers: system:slack-app on
// T01ABC and system:peer-app on T09PEER. The log knows rooms A and B only.
func chatThreadsOn(threads *memThreads) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Log = knownRooms{Log: s.Log, ids: map[string]bool{roomID: true, roomB: true}}
		s.ChatProof = &ChatProof{Providers: []ProviderConfig{
			{Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam, Transport: config.ChatTransportSocket},
			{Name: "slack", Principal: "system:peer-app", WorkspaceID: peerTeam, Transport: config.ChatTransportSocket},
		}, Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}}}
		s.ChatThreads = threads
	}
}

// chatDo sends method path with body as bearer and returns the status and the decoded answer.
func chatDo(t *testing.T, e env, method, path, bearerName, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, e.ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = bearer(bearerName)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	r, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	raw, _ := io.ReadAll(r.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return r.StatusCode, out
}

func threadOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	th, ok := out["thread"].(map[string]any)
	if !ok {
		t.Fatalf("no thread in %v", out)
	}
	return th
}

const dmThread = `{"channel":"D01234567","thread":"1764419000.000100","room":"` + roomID + `","repository":"Smana/a",` +
	`"author":"U02","filer":"U02","feedChannel":"C0FEED123","feedMessage":"1764419001.000100"}`

func TestChatThreads_ScopedToCallerProviderWorkspace(t *testing.T) {
	threads := &memThreads{}
	e := setup(t, withSponsored(sponsoredP, peerApp, otherBot), chatThreadsOn(threads))

	// Upsert: a DM's binding, its workspace the caller's configured one.
	if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", dmThread); got != http.StatusOK {
		t.Fatalf("put: %d %v", got, out)
	}
	if r := threads.rows[threadKey("slack", slackTeam, "D01234567", "1764419000.000100")]; r.RoomID != roomID || !r.IsDM ||
		r.FeedChannelID != "C0FEED123" || r.AuthorUser != "U02" {
		t.Fatalf("stored: %+v", r)
	}

	// Fetch by thread, and by room.
	got, out := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=D01234567&thread=1764419000.000100", "slack-app", "")
	if got != http.StatusOK || threadOf(t, out)["room"] != roomID {
		t.Fatalf("get by thread: %d %v", got, out)
	}
	got, out = chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "slack-app", "")
	if got != http.StatusOK || threadOf(t, out)["thread"] != "1764419000.000100" || threadOf(t, out)["isDM"] != true {
		t.Fatalf("get by room: %d %v", got, out)
	}

	// Patch the pinned and feed messages; the rest stays.
	got, out = chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomID, "slack-app",
		`{"pinnedMessage":"1764419002.000100","feedMessage":"1764419003.000100"}`)
	if got != http.StatusOK {
		t.Fatalf("patch: %d %v", got, out)
	}
	if r := threads.rows[threadKey("slack", slackTeam, "D01234567", "1764419000.000100")]; r.PinnedMessageID != "1764419002.000100" ||
		r.FeedMessageID != "1764419003.000100" || r.FeedChannelID != "C0FEED123" {
		t.Fatalf("patched: %+v", r)
	}

	// The peer workspace's App reads none of it, and cannot patch it.
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "peer-app", ""); got != http.StatusNotFound {
		t.Fatalf("peer get by room: %d, want 404", got)
	}
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=D01234567&thread=1764419000.000100", "peer-app", ""); got != http.StatusNotFound {
		t.Fatalf("peer get by thread: %d, want 404", got)
	}
	if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomID, "peer-app", `{"pinnedMessage":"1.1"}`); got != http.StatusNotFound {
		t.Fatalf("peer patch: %d, want 404", got)
	}
	// The peer's own write lands in its own workspace, never the caller's: a body cannot name one.
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "peer-app", dmThread); got != http.StatusOK {
		t.Fatalf("peer put: %d", got)
	}
	if _, ok := threads.rows[threadKey("slack", peerTeam, "D01234567", "1764419000.000100")]; !ok {
		t.Fatal("the peer's write is not in its own workspace")
	}
	if r := threads.rows[threadKey("slack", slackTeam, "D01234567", "1764419000.000100")]; r.PinnedMessageID != "1764419002.000100" {
		t.Fatalf("the peer's write touched the caller's row: %+v", r)
	}
	withWorkspace := strings.Replace(dmThread, `{"channel"`, `{"workspace":"`+peerTeam+`","channel"`, 1)
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", withWorkspace); got != http.StatusBadRequest {
		t.Fatalf("a body naming a workspace: %d, want 400", got)
	}

	// Bound at the first write: another thread for the room, or another identity for the thread, is
	// a conflict, never a 500; the same binding again leaves the presentation columns to PATCH.
	for name, body := range map[string]string{
		"another thread, same room": strings.Replace(dmThread, "1764419000.000100", "1764419999.000100", 1),
		"same thread, another room": strings.Replace(dmThread, roomID, roomB, 1),
		"another author":            strings.Replace(dmThread, `"author":"U02"`, `"author":"U07"`, 1),
	} {
		if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", body); got != http.StatusConflict || out["result"] != "thread_conflict" {
			t.Errorf("%s: %d %v, want 409 thread_conflict", name, got, out)
		}
	}
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", dmThread); got != http.StatusOK {
		t.Fatalf("the same binding again: %d", got)
	}
	if r := threads.rows[threadKey("slack", slackTeam, "D01234567", "1764419000.000100")]; r.FeedMessageID != "1764419003.000100" {
		t.Fatalf("a PUT rewrote a presentation column: %+v", r)
	}

	// isDM is the broker's, from the channel id: a body cannot say it, and a channel is not a DM.
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app",
		strings.Replace(dmThread, `"filer":"U02"`, `"filer":"U02","isDM":false`, 1)); got != http.StatusBadRequest {
		t.Fatalf("a body naming isDM: %d, want 400", got)
	}
	inChannel := strings.NewReplacer("D01234567", "C01234567", roomID, roomB).Replace(dmThread)
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", inChannel); got != http.StatusOK {
		t.Fatalf("a channel thread: %d", got)
	}
	if threads.rows[threadKey("slack", slackTeam, "C01234567", "1764419000.000100")].IsDM {
		t.Fatal("a channel thread is stored as a DM")
	}

	// Shapes are checked before any write.
	for name, body := range map[string]string{
		"bad channel": strings.Replace(dmThread, "D01234567", "X01234567", 1),
		"bad thread":  strings.Replace(dmThread, "1764419000.000100", "../x", 1),
		"bad room":    strings.Replace(dmThread, roomID, "../room", 1),
		"bad user":    strings.Replace(dmThread, `"author":"U02"`, `"author":"bob"`, 1),
		"bad repo":    strings.Replace(dmThread, "Smana/a", "not a repo", 1),
	} {
		if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", body); got != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, got)
		}
	}

	// A room the broker does not hold cannot be bound: a squatted binding would lock its real thread out.
	unknown := strings.NewReplacer(roomID, "7zzzzzzz", "1764419000.000100", "1764419777.000100").Replace(dmThread)
	before := len(threads.rows)
	if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", unknown); got != http.StatusNotFound || out["result"] != "not_found" {
		t.Fatalf("an unknown room: %d %v", got, out)
	}
	if len(threads.rows) != before {
		t.Fatal("a PUT naming an unknown room wrote a row")
	}

	// Only a configured chat provider's principal reaches the routes.
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "other-bot", ""); got != http.StatusForbidden {
		t.Fatalf("another sponsored principal: %d, want 403", got)
	}
}

func TestChatThreads_OffIs404(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP))
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "slack-app", ""); got != http.StatusNotFound {
		t.Fatalf("no chat provider: %d, want 404", got)
	}
}
