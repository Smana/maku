// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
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

// memThreads is the chat_threads table as the store keeps it: keyed by provider/workspace/room, a
// thread hosting several rooms, each room bound to its thread at its first write.
type memThreads struct {
	mu   sync.Mutex
	rows map[string]store.ChatThread
}

func roomKey(provider, workspace, room string) string {
	return provider + "/" + workspace + "/" + room
}

func (m *memThreads) UpsertChatThread(_ context.Context, t store.ChatThread, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]store.ChatThread{}
	}
	k := roomKey(t.Provider, t.Workspace, t.RoomID)
	if old, ok := m.rows[k]; ok {
		if old.Channel != t.Channel || old.Thread != t.Thread || old.Repository != t.Repository ||
			old.AuthorUser != t.AuthorUser || old.FilerUser != t.FilerUser {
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

func (m *memThreads) ChatThreads(_ context.Context, provider, workspace, channel, thread string, _ time.Time) ([]store.ChatThread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []store.ChatThread{}
	for _, t := range m.rows {
		if t.Provider == provider && t.Workspace == workspace && t.Channel == channel && t.Thread == thread {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b store.ChatThread) int { return strings.Compare(a.RoomID, b.RoomID) })
	return out, nil
}

func (m *memThreads) ChatThreadByRoom(_ context.Context, provider, workspace, room string, _ time.Time) (store.ChatThread, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.rows[roomKey(provider, workspace, room)]
	return t, ok, nil
}

func (m *memThreads) PatchChatThread(_ context.Context, provider, workspace, room string, p store.ChatThreadPatch, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := roomKey(provider, workspace, room)
	t, ok := m.rows[k]
	if !ok {
		return false, nil
	}
	for dst, src := range map[*string]*string{&t.FeedChannelID: p.FeedChannelID, &t.FeedMessageID: p.FeedMessageID,
		&t.PinnedMessageID: p.PinnedMessageID, &t.TaskID: p.TaskID, &t.EndMessageID: p.EndMessageID, &t.Coordination: p.Coordination,
		&t.RootMessageID: p.RootMessageID, &t.ProjectID: p.ProjectID} {
		if src != nil {
			*dst = *src
		}
	}
	if p.DoneMentioned != nil {
		t.DoneMentioned = *p.DoneMentioned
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
// T01ABC and system:peer-app on T09PEER. The log knows rooms A, B and C only.
func chatThreadsOn(threads *memThreads) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Log = knownRooms{Log: s.Log, ids: map[string]bool{roomID: true, roomB: true, roomC: true}}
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

// threadsOf is the list GET /api/chat/threads?channel=&thread= answers.
func threadsOf(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	list, ok := out["threads"].([]any)
	if !ok {
		t.Fatalf("no threads list in %v", out)
	}
	got := make([]map[string]any, 0, len(list))
	for _, th := range list {
		got = append(got, th.(map[string]any))
	}
	return got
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
	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.RoomID != roomID || !r.IsDM ||
		r.FeedChannelID != "C0FEED123" || r.AuthorUser != "U02" {
		t.Fatalf("stored: %+v", r)
	}

	// Fetch by thread, and by room.
	got, out := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=D01234567&thread=1764419000.000100", "slack-app", "")
	if list := threadsOf(t, out); got != http.StatusOK || len(list) != 1 || list[0]["room"] != roomID {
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
	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.PinnedMessageID != "1764419002.000100" ||
		r.FeedMessageID != "1764419003.000100" || r.FeedChannelID != "C0FEED123" {
		t.Fatalf("patched: %+v", r)
	}

	// The peer workspace's App reads none of it, and cannot patch it.
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "peer-app", ""); got != http.StatusNotFound {
		t.Fatalf("peer get by room: %d, want 404", got)
	}
	if got, out := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=D01234567&thread=1764419000.000100", "peer-app", ""); got != http.StatusOK ||
		len(threadsOf(t, out)) != 0 {
		t.Fatalf("peer get by thread: %d %v, want 200 and no thread", got, out)
	}
	if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomID, "peer-app", `{"pinnedMessage":"1.1"}`); got != http.StatusNotFound {
		t.Fatalf("peer patch: %d, want 404", got)
	}
	// The peer's own write lands in its own workspace, never the caller's: a body cannot name one.
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "peer-app", dmThread); got != http.StatusOK {
		t.Fatalf("peer put: %d", got)
	}
	if _, ok := threads.rows[roomKey("slack", peerTeam, roomID)]; !ok {
		t.Fatal("the peer's write is not in its own workspace")
	}
	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.PinnedMessageID != "1764419002.000100" {
		t.Fatalf("the peer's write touched the caller's row: %+v", r)
	}
	withWorkspace := strings.Replace(dmThread, `{"channel"`, `{"workspace":"`+peerTeam+`","channel"`, 1)
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", withWorkspace); got != http.StatusBadRequest {
		t.Fatalf("a body naming a workspace: %d, want 400", got)
	}

	// Bound at the first write: another thread or another identity for the room is a conflict,
	// never a 500; the same binding again leaves the presentation columns to PATCH.
	for name, body := range map[string]string{
		"another thread, same room":  strings.Replace(dmThread, "1764419000.000100", "1764419999.000100", 1),
		"another channel, same room": strings.Replace(dmThread, "D01234567", "D07654321", 1),
		"another author":             strings.Replace(dmThread, `"author":"U02"`, `"author":"U07"`, 1),
	} {
		if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", body); got != http.StatusConflict || out["result"] != "thread_conflict" {
			t.Errorf("%s: %d %v, want 409 thread_conflict", name, got, out)
		}
	}
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", dmThread); got != http.StatusOK {
		t.Fatalf("the same binding again: %d", got)
	}
	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.FeedMessageID != "1764419003.000100" {
		t.Fatalf("a PUT rewrote a presentation column: %+v", r)
	}

	// isDM is the broker's, from the channel id: a body cannot say it, and a channel is not a DM.
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app",
		strings.Replace(dmThread, `"filer":"U02"`, `"filer":"U02","isDM":false`, 1)); got != http.StatusBadRequest {
		t.Fatalf("a body naming isDM: %d, want 400", got)
	}
	inChannel := strings.NewReplacer("D01234567", "C01234567", roomID, roomC).Replace(dmThread)
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", inChannel); got != http.StatusOK {
		t.Fatalf("a channel thread: %d", got)
	}
	if threads.rows[roomKey("slack", slackTeam, roomC)].IsDM {
		t.Fatal("a channel thread is stored as a DM")
	}

	// Shapes are checked before any write.
	for name, body := range map[string]string{
		"bad channel": strings.Replace(dmThread, "D01234567", "X01234567", 1),
		"bad thread":  strings.Replace(dmThread, "1764419000.000100", "../x", 1),
		"bad room":    strings.Replace(dmThread, roomID, "../room", 1),
		"bad user":    strings.Replace(dmThread, `"author":"U02"`, `"author":"bob"`, 1),
		"bad filer":   strings.Replace(dmThread, `"filer":"U02"`, `"filer":"bob"`, 1),
		"bad repo":    strings.Replace(dmThread, "Smana/a", "not a repo", 1),
	} {
		if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", body); got != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, got)
		}
	}

	// A room the broker does not hold cannot be bound: a squatted binding would lock its real thread out.
	unknown := strings.Replace(dmThread, roomID, "7zzzzzzz", 1)
	before := len(threads.rows)
	if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", unknown); got != http.StatusNotFound || out["result"] != "not_found" {
		t.Fatalf("an unknown room: %d %v", got, out)
	}
	if len(threads.rows) != before {
		t.Fatal("a PUT naming an unknown room wrote a row")
	}

	// PUT also accepts rootMessageId and projectId and rejects bad shapes.
	withRoot := strings.Replace(dmThread, `"feedMessage":"1764419001.000100"`,
		`"feedMessage":"1764419001.000100","rootMessageId":"1764419000.000050","projectId":"p234567a"`, 1)
	withRoot = strings.Replace(withRoot, roomID, roomB, 1)
	if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app", withRoot); got != http.StatusOK {
		t.Fatalf("put with rootMessageId/projectId: %d %v", got, out)
	}
	if r := threads.rows[roomKey("slack", slackTeam, roomB)]; r.RootMessageID != "1764419000.000050" || r.ProjectID != "p234567a" {
		t.Fatalf("stored rootMessageId/projectId: %+v", r)
	}
	if got, _ := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app",
		strings.Replace(withRoot, "p234567a", "bad-proj", 1)); got != http.StatusBadRequest {
		t.Fatalf("bad projectId on put: %d, want 400", got)
	}

	// Only a configured chat provider's principal reaches the routes.
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "other-bot", ""); got != http.StatusForbidden {
		t.Fatalf("another sponsored principal: %d, want 403", got)
	}
}

// One thread hosts several rooms (R-B2): a wholePlans plan's secondary rooms are PUT into the
// request's thread one by one, an upkeep room's row names no author or filer, and the thread reads
// back as the list of every room it hosts. PATCH sets each room's own end line, done mention and
// coordination marker.
func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
	threads := &memThreads{}
	e := setup(t, withSponsored(sponsoredP), chatThreadsOn(threads))
	const channelThread = `{"channel":"C01234567","thread":"1764419000.000100","room":"%s","repository":"Smana/a",` +
		`"author":"%s","filer":"%s"}`
	for _, b := range []struct{ room, author, filer string }{{roomID, "U02", "U03"}, {roomB, "U02", "U03"}, {roomC, "", ""}} {
		if got, out := chatDo(t, e, http.MethodPut, "/api/chat/threads", "slack-app",
			fmt.Sprintf(channelThread, b.room, b.author, b.filer)); got != http.StatusOK {
			t.Fatalf("put %s: %d %v", b.room, got, out)
		}
	}
	got, out := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=C01234567&thread=1764419000.000100", "slack-app", "")
	list := threadsOf(t, out)
	if got != http.StatusOK || len(list) != 3 {
		t.Fatalf("get by thread: %d %v", got, out)
	}
	if list[2]["room"] != roomC || list[2]["author"] != "" || list[2]["filer"] != "" {
		t.Fatalf("upkeep row: %v", list[2])
	}
	for _, k := range []string{"endMessage", "doneMentioned", "coordination"} {
		if _, ok := list[0][k]; ok {
			t.Fatalf("an unset %s is answered: %v", k, list[0])
		}
	}

	// PATCH sets the per-room thread state on one room, never its siblings.
	if got, out := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app",
		`{"endMessage":"1764419500.000100","doneMentioned":true,"coordination":"parent","rootMessageId":"1764419000.000050","projectId":"p234567a"}`); got != http.StatusOK {
		t.Fatalf("patch: %d %v", got, out)
	}
	got, out = chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomB, "slack-app", "")
	if th := threadOf(t, out); got != http.StatusOK || th["endMessage"] != "1764419500.000100" || th["doneMentioned"] != true ||
		th["coordination"] != "parent" || th["rootMessageId"] != "1764419000.000050" || th["projectId"] != "p234567a" {
		t.Fatalf("patched room: %d %v", got, out)
	}
	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.EndMessageID != "" || r.DoneMentioned || r.Coordination != "" ||
		r.RootMessageID != "" || r.ProjectID != "" {
		t.Fatalf("a sibling room was patched: %+v", r)
	}
	// An empty value clears; a bad shape is refused before any write.
	if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app", `{"coordination":"","doneMentioned":false}`); got != http.StatusOK {
		t.Fatalf("clear: %d", got)
	}
	if r := threads.rows[roomKey("slack", slackTeam, roomB)]; r.Coordination != "" || r.DoneMentioned || r.EndMessageID != "1764419500.000100" {
		t.Fatalf("cleared: %+v", r)
	}
	for name, body := range map[string]string{
		"bad end message":  `{"endMessage":"../x"}`,
		"bad coordination": `{"coordination":"a b"}`,
		"done as a string": `{"doneMentioned":"yes"}`,
		"bad root message": `{"rootMessageId":"../x"}`,
		"bad project id":   `{"projectId":"not-base32"}`,
	} {
		if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app", body); got != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, got)
		}
	}
	// A thread binds nothing it does not host: an empty list, not a 404.
	if got, out := chatDo(t, e, http.MethodGet, "/api/chat/threads?channel=C01234567&thread=1764419999.000100", "slack-app", ""); got != http.StatusOK ||
		len(threadsOf(t, out)) != 0 {
		t.Fatalf("an unbound thread: %d %v", got, out)
	}
}

func TestChatThreads_OffIs404(t *testing.T) {
	e := setup(t, withSponsored(sponsoredP))
	if got, _ := chatDo(t, e, http.MethodGet, "/api/chat/threads/"+roomID, "slack-app", ""); got != http.StatusNotFound {
		t.Fatalf("no chat provider: %d, want 404", got)
	}
}
