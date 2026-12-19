// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/wire"
)

type fakeMentionStore struct {
	mu       sync.Mutex
	nextID   int64
	rows     []store.TeamMention
	comments map[string][]envelope.Event
	err      error
}

func newFakeMentionStore() *fakeMentionStore {
	return &fakeMentionStore{nextID: 1, comments: map[string][]envelope.Event{}}
}

func (f *fakeMentionStore) RecordMentions(_ context.Context, roomID string, seq int64, authorLogin string, targets []string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	inserted := 0
	for _, target := range targets {
		dup := false
		for _, r := range f.rows {
			if r.RoomID == roomID && r.Seq == seq && r.TargetLogin == target {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		f.rows = append(f.rows, store.TeamMention{
			ID:          f.nextID,
			RoomID:      roomID,
			Seq:         seq,
			TargetLogin: target,
			AuthorLogin: authorLogin,
			CreatedAt:   time.Date(2026, 12, 22, 13, 0, int(f.nextID), 0, time.UTC),
		})
		f.nextID++
		inserted++
	}
	return inserted, nil
}

func (f *fakeMentionStore) UnreadMentions(_ context.Context, login, roomFilter string) ([]store.TeamMention, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return []store.TeamMention{}, nil
	}
	out := []store.TeamMention{}
	for i := len(f.rows) - 1; i >= 0; i-- {
		r := f.rows[i]
		if r.ReadAt != nil || r.TargetLogin != target {
			continue
		}
		if roomFilter != "" && r.RoomID != roomFilter {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeMentionStore) MarkMentionsRead(_ context.Context, roomID, login string, now time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return 0, nil
	}
	var count int64
	ts := now
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	for i := range f.rows {
		if f.rows[i].RoomID == roomID && f.rows[i].TargetLogin == target && f.rows[i].ReadAt == nil {
			t := ts
			f.rows[i].ReadAt = &t
			count++
		}
	}
	return count, nil
}

func (f *fakeMentionStore) LatestTeamComments(_ context.Context, roomID string, limit int) ([]envelope.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	evs := f.comments[roomID]
	if limit <= 0 || len(evs) == 0 {
		return []envelope.Event{}, nil
	}
	if len(evs) > limit {
		evs = evs[:limit]
	}
	return slices.Clone(evs), nil
}

func mentionsOn(f *fakeMentionStore) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Mentions = f }
}

func TestMarkMentionsReadRoute(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}

	ms := newFakeMentionStore()
	_, _ = ms.RecordMentions(t.Context(), roomID, 5, "alice", []string{"dev1", "dev2"})
	_, _ = ms.RecordMentions(t.Context(), roomID, 7, "carol", []string{"dev1"})
	_, _ = ms.RecordMentions(t.Context(), roomB, 3, "alice", []string{"dev1"})

	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
	e := setup(t, w.option(), mentionsOn(ms), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Metrics = m
		s.MCPDirect = true
		s.MCPClient = func() string { return "mcp-direct" }
		s.Rooms = roomClient(t, repoRoom(roomID, "Smana/a"), repoRoom(roomB, "Smana/secret"))
	})

	// Unauthenticated, non-member, and direct MCP client tokens are refused (D15).
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", http.Header{}); code != http.StatusUnauthorized {
		t.Fatalf("unauth = %d, want 401", code)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("stranger")); code != http.StatusForbidden {
		t.Fatalf("stranger = %d, want 403", code)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("dev1", "X-Test-Client", "mcp-direct")); code != http.StatusForbidden {
		t.Fatalf("direct MCP client = %d, want 403", code)
	}
	if rem, _ := ms.UnreadMentions(t.Context(), "dev1", roomID); len(rem) != 2 {
		t.Fatalf("direct MCP client cleared mentions: remaining = %+v, want 2", rem)
	}

	// Unreadable room and missing room both answer 404 (fail-closed, indistinguishable).
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomB+"/mentions/read", "", header("dev1")); code != http.StatusNotFound {
		t.Fatalf("unreadable room = %d, want 404", code)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/missing1/mentions/read", "", header("dev1")); code != http.StatusNotFound {
		t.Fatalf("missing room = %d, want 404", code)
	}

	// Readable room marks dev1's 2 unread mentions in roomID as read, leaving dev2 and roomB intact.
	code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("POST mentions/read = %d %s, want 200", code, body)
	}
	var res struct {
		Read int64 `json:"read"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil || res.Read != 2 {
		t.Fatalf("POST mentions/read body = %s (%v), want read=2", body, err)
	}
	// Repeat call marks 0 and does not increment read metric.
	code, body = doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"read":0`) {
		t.Fatalf("second POST mentions/read = %d %s, want read=0", code, body)
	}
	// dev2 still unread in roomID; dev1 still unread in roomB.
	if rem, _ := ms.UnreadMentions(t.Context(), "dev2", roomID); len(rem) != 1 {
		t.Fatalf("dev2 remaining = %+v, want 1", rem)
	}
	if rem, _ := ms.UnreadMentions(t.Context(), "dev1", roomB); len(rem) != 1 {
		t.Fatalf("dev1 roomB remaining = %+v, want 1", rem)
	}

	// Verify metric scraped under maku_rooms_mentions_total{outcome="read",via="web"} 2.
	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if want := `maku_rooms_mentions_total{outcome="read",via="web"} 2`; !strings.Contains(rec.Body.String(), want+"\n") {
		t.Fatalf("metrics missing %s:\n%s", want, rec.Body.String())
	}

	// Store failure returns 503.
	ms.mu.Lock()
	ms.err = errors.New("db down")
	ms.mu.Unlock()
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("dev1")); code != http.StatusServiceUnavailable {
		t.Fatalf("store error = %d, want 503", code)
	}
}

func TestParticipantsRoute(t *testing.T) {
	ms := newFakeMentionStore()
	ms.comments[roomID] = []envelope.Event{
		{
			Seq:    20,
			RoomID: roomID,
			Actor:  envelope.Actor{Kind: envelope.ActorHuman, ID: "human:dev1"},
			Type:   envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{
				Kind:     envelope.KindTeamComment,
				Text:     "cc @eve",
				Delivery: envelope.DeliveryNone,
				Mentions: []string{"eve", "dependabot[bot]"},
			}),
		},
	}

	r1 := repoRoom(roomID, "Smana/a")
	r1.Spec.Members = []v1alpha1.Member{
		{Principal: v1alpha1.GitHubMemberPrefix + "MaintainerOne", Role: "watcher", Approver: true},
		{Principal: v1alpha1.GitHubMemberPrefix + "not valid!", Role: "watcher", Approver: true},
		{Principal: "human:dev2", Role: "collaborator"},
	}
	r1.Status.Task = &v1alpha1.TaskStatus{
		Phase:       "Reviewing",
		IssueAuthor: "IssueAuthor",
		LabelledBy:  "LabelGuy",
		PRAuthor:    "factory-app[bot]",
		PRReviewers: []string{"ReviewerZ", "reviewerz", "bad login"},
	}

	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
	e := setup(t, w.option(), mentionsOn(ms), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, r1, repoRoom(roomB, "Smana/secret"))
	})

	// Warm dev1's cached login (through calling an authorized route) so CachedLogin knows dev1.
	if code, _ := get(t, e, "/api/rooms/"+roomID+"/participants", header("dev1")); code != http.StatusOK {
		t.Fatalf("warmup participants = %d", code)
	}

	// Unreadable and missing rooms both return 404.
	if code, _ := get(t, e, "/api/rooms/"+roomB+"/participants", header("dev1")); code != http.StatusNotFound {
		t.Fatalf("unreadable participants = %d, want 404", code)
	}
	if code, _ := get(t, e, "/api/rooms/missing1/participants", header("dev1")); code != http.StatusNotFound {
		t.Fatalf("missing participants = %d, want 404", code)
	}

	code, body := get(t, e, "/api/rooms/"+roomID+"/participants", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("GET participants = %d %s, want 200", code, body)
	}
	var out struct {
		Participants []string `json:"participants"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode participants: %v (%s)", err, body)
	}
	want := []string{"dev1", "eve", "issueauthor", "labelguy", "maintainerone", "reviewerz"}
	if !slices.Equal(out.Participants, want) {
		t.Fatalf("participants = %v, want %v", out.Participants, want)
	}
}

func TestNeedsAndInboxIncludeUnreadMentions(t *testing.T) {
	ms := newFakeMentionStore()
	// Mention dev1 in:
	// - roomID (readable, open, no other needs -> appears as NeedMention)
	// - roomB (UNREADABLE Smana/secret -> MUST NEVER leak)
	// - roomC (readable, SEALED / Done -> MUST be dropped)
	// - splitRoom (readable, open, already has NeedQuestion -> question beats mention in Inbox)
	_, _ = ms.RecordMentions(t.Context(), roomID, 12, "alice", []string{"dev1"})
	_, _ = ms.RecordMentions(t.Context(), roomB, 4, "mallory", []string{"dev1"})
	_, _ = ms.RecordMentions(t.Context(), roomC, 8, "alice", []string{"dev1"})
	_, _ = ms.RecordMentions(t.Context(), splitRoom, 9, "alice", []string{"dev1"})

	openRoom := repoRoom(roomID, "Smana/a")
	openRoom.Status.Phase = "Active"
	openRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 77}

	secretRoom := repoRoom(roomB, "Smana/secret")
	secretRoom.Status.Phase = "Active"

	doneRoom := repoRoom(roomC, "Smana/a")
	doneRoom.Status.Phase = "Closed"
	doneRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Done", Issue: 88}

	qRoom := repoRoom(splitRoom, "Smana/a")
	qRoom.Status.Phase = "Active"
	qRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 99, IssueAuthor: "dev1"}

	w := world(map[string][]string{"Smana/a": {"dev1"}})
	e := setup(t, mcpOn, needsOn, w.option(), mentionsOn(ms), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, openRoom, secretRoom, doneRoom, qRoom)
		s.PublicURL = "https://rooms.test"
		v.evs = append(v.evs,
			needsFacts(roomID, 1, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 77}}),
			needsFacts(splitRoom, 1, envelope.TaskFacts{
				Phase: "Escalated", Reason: "needs_author",
				Issue: &envelope.IssueFact{Number: 99, Author: "dev1", URL: "https://github.com/Smana/a/issues/99"},
			}),
		)
	})

	// GET /api/needs: splitRoom has question (outranks mention), roomID has mention, roomB & roomC absent.
	got := mustNeeds(t, e, "", header("dev1"))
	wantKeys := []string{splitRoom + "/question/99", roomID + "/mention/12"}
	if keys := needKeys(got.Items); !slices.Equal(keys, wantKeys) {
		t.Fatalf("/api/needs keys = %v, want %v", keys, wantKeys)
	}
	mentionItem := got.Items[1]
	if mentionItem.Kind != summary.NeedMention || mentionItem.Type != summary.TypeQuestion ||
		mentionItem.Author != "alice" || mentionItem.Issue != 77 ||
		mentionItem.URL != "https://rooms.test/r/"+roomID+"#team" ||
		!strings.Contains(mentionItem.What, "@alice") {
		t.Fatalf("unexpected mention need: %+v", mentionItem)
	}

	// MCP inbox returns the exact same items and never mentions secretRoom or mallory.
	toolGot := call(t, e, viaRoomctl("dev1"), "inbox", map[string]any{})
	if toolGot.isError {
		t.Fatalf("inbox error: %s", toolGot.text)
	}
	if strings.Contains(toolGot.text, roomB) || strings.Contains(toolGot.text, "mallory") {
		t.Fatalf("inbox leaked unreadable room mention: %s", toolGot.text)
	}
	if keys := needKeysOf(t, toolGot); !slices.Equal(keys, wantKeys) {
		t.Fatalf("inbox keys = %v, want %v", keys, wantKeys)
	}

	// GET /api/rooms also surfaces the unread mention on roomID (NeedsMe=true, NeedsYou=1).
	code, roomsBody := get(t, e, "/api/rooms", header("dev1"))
	if code != http.StatusOK {
		t.Fatalf("GET /api/rooms = %d %s", code, roomsBody)
	}
	var rows []roomRow
	if err := json.Unmarshal([]byte(roomsBody), &rows); err != nil {
		t.Fatalf("decode /api/rooms: %v", err)
	}
	var foundMentionRow bool
	for _, row := range rows {
		if row.ID == roomID {
			foundMentionRow = true
			if !row.NeedsMe || row.NeedsYou != 1 || row.Need == nil || row.Need.Kind != summary.NeedMention {
				t.Fatalf("roomID row = %+v, want NeedsMe=true NeedsYou=1 Kind=mention", row)
			}
		}
	}
	if !foundMentionRow {
		t.Fatalf("roomID not found in /api/rooms: %+v", rows)
	}

	// Mark roomID mentions read -> disappears from /api/needs and inbox.
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/mentions/read", "", header("dev1")); code != http.StatusOK {
		t.Fatalf("mark read = %d", code)
	}
	after := mustNeeds(t, e, "", header("dev1"))
	if keys := needKeys(after.Items); !slices.Equal(keys, []string{splitRoom + "/question/99"}) {
		t.Fatalf("after mark read keys = %v, want only question", keys)
	}
}

func TestEndToEndTeamCommentWebSocketAndInbox(t *testing.T) {
	exp, err := metrics.NewExporter(metrics.BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(t.Context()) }()
	m, err := metrics.New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}

	ms := newFakeMentionStore()
	// dev1 has CanRead only (Watcher); dev2 has CanRead too.
	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
	r1 := repoRoom(roomID, "Smana/a")
	r1.Status.Phase = "Active"
	r1.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 42}

	e := setup(t, needsOn, w.option(), mentionsOn(ms), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Metrics = m
		s.Rooms = roomClient(t, r1)
		s.PublicURL = "https://rooms.test"
		s.Actor = &Actor{
			Log:      &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory"}},
			Groups:   s.Groups,
			Runs:     s.Runs,
			Redactor: testRedactor{},
		}
		v.evs = append(v.evs, needsFacts(roomID, 1, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 42}}))
	})

	// Connect dev1 (Watcher, web client) over WebSocket and send team_comment mentioning @dev2.
	conn, resp, err := connect(t, e, header("dev1"))
	if err != nil {
		t.Fatalf("ws dial: %v (resp=%v)", err, resp)
	}
	defer func() { _ = conn.CloseNow() }()
	if err := wsjson.Write(t.Context(), conn, wire.ClientFrame{Type: wire.FrameHello, RoomID: roomID}); err != nil {
		t.Fatal(err)
	}
	var snap wire.ServerFrame
	if err := wsjson.Read(t.Context(), conn, &snap); err != nil || snap.Type != wire.FrameState {
		t.Fatalf("hello snap = (%+v, %v)", snap, err)
	}
	actRaw, _ := json.Marshal(Action{Kind: "team_comment", Text: "Hey @dev2 can you take a look?"})
	if err := wsjson.Write(t.Context(), conn, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: actRaw}); err != nil {
		t.Fatal(err)
	}
	var ack wire.ServerFrame
	for {
		if err := wsjson.Read(t.Context(), conn, &ack); err != nil {
			t.Fatalf("read ack: %v", err)
		}
		if ack.Type == wire.FrameAck {
			break
		}
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
	if ack.Rejected != "" || ack.Seq == 0 {
		t.Fatalf("team_comment ack = %+v, want accepted", ack)
	}

	// dev2 now sees the unread mention in GET /api/needs.
	got := mustNeeds(t, e, "", header("dev2"))
	if len(got.Items) != 1 || got.Items[0].Kind != summary.NeedMention || got.Items[0].Author != "dev1" {
		t.Fatalf("dev2 needs = %+v, want 1 mention from dev1", got.Items)
	}

	// Verify both team_comments and mentions metrics incremented.
	rec := httptest.NewRecorder()
	exp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`maku_rooms_team_comments_total{outcome="accepted",via="web"} 1`,
		`maku_rooms_mentions_total{outcome="recorded",via="web"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("metrics missing %s:\n%s", want, body)
		}
	}
}

func TestDirectMCPClientCannotTeamCommentOverWS(t *testing.T) {
	ms := newFakeMentionStore()
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory"}}
	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
	r1 := repoRoom(roomID, "Smana/a")
	r1.Status.Phase = "Active"

	e := setup(t, w.option(), mentionsOn(ms), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.MCPDirect = true
		s.MCPClient = func() string { return "mcp-direct" }
		s.Rooms = roomClient(t, r1)
		s.Actor = &Actor{
			Log:      log,
			Groups:   s.Groups,
			Runs:     s.Runs,
			Redactor: testRedactor{},
		}
	})

	conn, resp, err := connect(t, e, header("dev1", "X-Test-Client", "mcp-direct"))
	if err != nil {
		t.Fatalf("ws dial: %v (resp=%v)", err, resp)
	}
	defer func() { _ = conn.CloseNow() }()
	if err := wsjson.Write(t.Context(), conn, wire.ClientFrame{Type: wire.FrameHello, RoomID: roomID}); err != nil {
		t.Fatal(err)
	}
	var snap wire.ServerFrame
	if err := wsjson.Read(t.Context(), conn, &snap); err != nil || snap.Type != wire.FrameState {
		t.Fatalf("hello snap = (%+v, %v)", snap, err)
	}
	actRaw, _ := json.Marshal(Action{Kind: "team_comment", Text: "Hey @dev2 from MCP"})
	if err := wsjson.Write(t.Context(), conn, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: actRaw}); err != nil {
		t.Fatal(err)
	}
	var ack wire.ServerFrame
	for {
		if err := wsjson.Read(t.Context(), conn, &ack); err != nil {
			t.Fatalf("read ack: %v", err)
		}
		if ack.Type == wire.FrameAck {
			break
		}
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
	if ack.Rejected != rejectNotPermitted {
		t.Fatalf("direct MCP team_comment ack = %+v, want rejected=%s", ack, rejectNotPermitted)
	}
	if len(log.drafts) != 0 {
		t.Fatalf("direct MCP team_comment appended %d drafts, want 0", len(log.drafts))
	}
	if unread, _ := ms.UnreadMentions(t.Context(), "dev2", roomID); len(unread) != 0 {
		t.Fatalf("direct MCP team_comment recorded mentions: %+v", unread)
	}
}

func TestActorAuthorLoginNoStaleFallbackOnInactiveOrUnlinked(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}})
	r1 := repoRoom(roomID, "Smana/a")
	e := setup(t, w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Rooms = roomClient(t, r1)
	})
	p1 := authn.Principal{Kind: envelope.ActorHuman, ID: "human:dev1", Sub: "dev1"}
	p2 := authn.Principal{Kind: envelope.ActorHuman, ID: "human:dev2", Sub: "dev2"}

	// Populate the login cache for both principals.
	if got := e.srv.actorAuthorLogin(t.Context(), r1, p1); got != "dev1" {
		t.Fatalf("initial p1 login = %q, want dev1", got)
	}
	if got := e.srv.actorAuthorLogin(t.Context(), r1, p2); got != "dev2" {
		t.Fatalf("initial p2 login = %q, want dev2", got)
	}

	// Expire cache TTL and make dev1 inactive and dev2 unlinked.
	w.set(func() {
		w.now = w.now.Add(10 * time.Minute)
		w.inactive["dev1"] = true
		w.unlinked["dev2"] = true
	})

	if got := e.srv.actorAuthorLogin(t.Context(), r1, p1); got != "" {
		t.Fatalf("inactive p1 login = %q, want empty (no stale cache fallback)", got)
	}
	if got := e.srv.actorAuthorLogin(t.Context(), r1, p2); got != "" {
		t.Fatalf("unlinked p2 login = %q, want empty (no stale cache fallback)", got)
	}
}
