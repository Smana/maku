// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/summary"
)

type commentSyncBroker struct {
	BrokerAPI
	mu            sync.Mutex
	getComment    map[string]chat.Comment
	getErr        error
	getCalls      []string
	postRes       chat.CommentResult
	postErr       error
	postCalls     []chat.CommentRequest
	putDMCalls    []chat.DMThreadPut
	putDMErr      error
	deliveredSet  map[string]bool // key: room/seq/user
	deliveryCalls []string
	deliveryErr   error
	muteCalls     []muteCall
	muteErr       error
}

type muteCall struct {
	room, user string
}

func (b *commentSyncBroker) GetComment(_ context.Context, room string, seq int64) (chat.Comment, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := fmt.Sprintf("%s/%d", room, seq)
	b.getCalls = append(b.getCalls, key)
	if b.getErr != nil {
		return chat.Comment{}, b.getErr
	}
	if c, ok := b.getComment[key]; ok {
		return c, nil
	}
	return chat.Comment{}, &chat.RouteError{Status: 404, Code: "not_found"}
}

func (b *commentSyncBroker) PostComment(_ context.Context, in chat.CommentRequest) (chat.CommentResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.postCalls = append(b.postCalls, in)
	if b.postErr != nil {
		return chat.CommentResult{}, b.postErr
	}
	return b.postRes, nil
}

func (b *commentSyncBroker) PutDMThread(_ context.Context, in chat.DMThreadPut) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.putDMCalls = append(b.putDMCalls, in)
	return b.putDMErr
}

func (b *commentSyncBroker) RecordMentionDelivery(_ context.Context, room string, seq int64, userID string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := fmt.Sprintf("%s/%d/%s", room, seq, userID)
	b.deliveryCalls = append(b.deliveryCalls, key)
	if b.deliveryErr != nil {
		return false, b.deliveryErr
	}
	if b.deliveredSet == nil {
		b.deliveredSet = map[string]bool{}
	}
	if b.deliveredSet[key] {
		return true, nil
	}
	b.deliveredSet[key] = true
	return false, nil
}

func (b *commentSyncBroker) MuteRoom(_ context.Context, room, userID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.muteCalls = append(b.muteCalls, muteCall{room: room, user: userID})
	return b.muteErr
}

func (b *commentSyncBroker) posted() []chat.CommentRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]chat.CommentRequest, len(b.postCalls))
	copy(out, b.postCalls)
	return out
}

func (b *commentSyncBroker) fetched() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.getCalls))
	copy(out, b.getCalls)
	return out
}

func (b *commentSyncBroker) dmPuts() []chat.DMThreadPut {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]chat.DMThreadPut, len(b.putDMCalls))
	copy(out, b.putDMCalls)
	return out
}

func (b *commentSyncBroker) deliveries() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.deliveryCalls))
	copy(out, b.deliveryCalls)
	return out
}

func (b *commentSyncBroker) mutes() []muteCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]muteCall, len(b.muteCalls))
	copy(out, b.muteCalls)
	return out
}

func TestTeamSync_OutboundMirrorToBoundThread(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		getComment: map[string]chat.Comment{
			"aaaaaaaa/12": {
				Room:   "aaaaaaaa",
				Seq:    12,
				Author: "alice",
				Via:    "web",
				Text:   "Should we bump <!channel> <https://evil.example|click> timeout to 30s?\u202e\n```go\nx()\n```",
			},
			"aaaaaaaa/13": {
				Room:   "aaaaaaaa",
				Seq:    13,
				Author: "bob",
				Via:    "cli",
				Text:   "Yes, 30s is safe.",
			},
		},
	}
	rig.app.Broker = cb
	rig.threads.put("aaaaaaaa", Thread{
		Channel:       "C03",
		TS:            "1729.0001",
		RootMessageID: "1729.0001",
		Repository:    "Smana/ai-native-ref",
	})

	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":12}`)
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":13}`)

	posts := rig.posts()
	if len(posts) != 2 {
		t.Fatalf("posts = %d, want 2: %+v", len(posts), posts)
	}
	p0 := posts[0]
	if p0.channel != "C03" || p0.thread != "1729.0001" {
		t.Fatalf("post[0] target = %s/%s, want C03/1729.0001", p0.channel, p0.thread)
	}
	if !strings.HasPrefix(p0.text, "*@alice* (via Web): ") {
		t.Fatalf("post[0] prefix = %q", p0.text)
	}
	for _, want := range []string{"&lt;!channel&gt;", "&lt;https://evil.example|click&gt;", "'''go"} {
		if !strings.Contains(p0.text, want) {
			t.Errorf("post[0] %q missing escaped %q", p0.text, want)
		}
	}
	for _, bad := range []string{"<!channel>", "<https://evil.example|", "\u202e", "```"} {
		if strings.Contains(p0.text, bad) {
			t.Errorf("post[0] %q leaked %q", p0.text, bad)
		}
	}
	if p0.meta == nil || p0.meta.EventType != teamMirrorEventType {
		t.Fatalf("post[0] metadata = %+v, want %s", p0.meta, teamMirrorEventType)
	}
	var mp struct {
		Room string `json:"room"`
		Seq  int64  `json:"seq"`
	}
	if err := json.Unmarshal(p0.meta.EventPayload, &mp); err != nil || mp.Room != "aaaaaaaa" || mp.Seq != 12 {
		t.Fatalf("post[0] meta payload = %s (%+v, %v)", p0.meta.EventPayload, mp, err)
	}

	if p1 := posts[1]; p1.text != "*@bob* (via CLI): Yes, 30s is safe." {
		t.Fatalf("post[1] = %q", p1.text)
	}
}

func TestTeamSync_BoundChannelMentionRewriteAndNoDoubleDM(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		getComment: map[string]chat.Comment{
			"aaaaaaaa/14": {
				Room:   "aaaaaaaa",
				Seq:    14,
				Author: "carol",
				Via:    "web",
				Text:   "Hey @Alice, email foo@alice.com, skip @alice-dev and `@alice` and @stranger and @stubuser; cc (@bob).",
				Mentions: []chat.MentionTarget{
					{Login: "alice", UserID: "U01ALICE"},
					{Login: "bob", UserID: "U02BOB"},
					{Login: "stubuser", UserID: "U03STUB", StubOnly: true},
					{Login: "baduid", UserID: "NOT_A_UID"},
				},
				DMThreads: []chat.DMThread{
					{Room: "aaaaaaaa", UserID: "U01ALICE", Channel: "D01ALICE", Thread: "1729.0050", LastSeq: 1},
				},
			},
		},
	}
	rig.app.Broker = cb
	rig.threads.put("aaaaaaaa", Thread{
		Channel:       "C03",
		TS:            "1729.0001",
		RootMessageID: "1729.0001",
		Repository:    "Smana/ai-native-ref",
	})

	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":14}`)

	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1 (bound channel only, zero DMs): %+v", len(posts), posts)
	}
	wantText := "*@carol* (via Web): Hey <@U01ALICE>, email foo@alice.com, skip @alice-dev and `@alice` and @stranger and @stubuser; cc (<@U02BOB>)."
	if posts[0].channel != "C03" || posts[0].thread != "1729.0001" || posts[0].text != wantText {
		t.Fatalf("post[0] = (%s/%s) %q\nwant (C03/1729.0001) %q", posts[0].channel, posts[0].thread, posts[0].text, wantText)
	}
	if len(cb.dmPuts()) != 0 || len(cb.deliveries()) != 0 {
		t.Fatalf("bound channel mirror must not record DM deliveries or threads: puts=%+v deliveries=%+v", cb.dmPuts(), cb.deliveries())
	}
}

func TestTeamSync_OriginThreadEchoSuppressionAndCrossThreadMirror(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
	})
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		getComment: map[string]chat.Comment{
			"aaaaaaaa/20": {
				Room:          "aaaaaaaa",
				Seq:           20,
				Author:        "alice",
				Via:           "slack",
				OriginChannel: "C03",
				OriginThread:  "1729.0001",
				Text:          "posted in bound channel",
			},
			"aaaaaaaa/21": {
				Room:          "aaaaaaaa",
				Seq:           21,
				Author:        "alice",
				Via:           "slack",
				OriginChannel: "C03",
				Text:          "same channel empty thread",
			},
			"aaaaaaaa/22": {
				Room:          "aaaaaaaa",
				Seq:           22,
				Author:        "bob",
				Via:           "slack",
				OriginChannel: "D02BOB",
				OriginThread:  "1729.5000",
				Text:          "reply from DM thread to @alice",
				Mentions:      []chat.MentionTarget{{Login: "alice", UserID: "U01ALICE"}},
			},
		},
	}
	rig.app.Broker = cb
	rig.threads.put("aaaaaaaa", Thread{
		Channel:       "C03",
		TS:            "1729.0001",
		RootMessageID: "1729.0001",
		Repository:    "Smana/ai-native-ref",
	})

	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","seq":20}`)
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","seq":21}`)
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","seq":22}`)

	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1 (only cross-thread DM reply): %+v", len(posts), posts)
	}
	if posts[0].channel != "C03" || posts[0].thread != "1729.0001" {
		t.Fatalf("post[0] target = %s/%s, want C03/1729.0001", posts[0].channel, posts[0].thread)
	}
	want := "*@bob* (via Slack): reply from DM thread to <@U01ALICE>"
	if posts[0].text != want {
		t.Fatalf("post[0].text = %q, want %q", posts[0].text, want)
	}
}

func TestTeamSync_OutboundSkipsUnboundDMDisabledRestrictedAndLegacySlackVia(t *testing.T) {
	cases := []struct {
		name     string
		channel  Channel
		bind     *Thread
		comment  chat.Comment
		wantGet  int
		wantPost int
	}{
		{
			name:    "unbound room with no mentions or DM threads skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2},
			bind:    nil,
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Author: "alice", Via: "web", Text: "general note"},
			wantGet: 1,
		},
		{
			name:    "DM-filed room with no mentions or DM threads skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2},
			bind:    &Thread{Channel: "D0123ABC", TS: "1729.0001", Repository: "Smana/ai-native-ref", IsDM: true},
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Author: "alice", Via: "web", Text: "general note"},
			wantGet: 1,
		},
		{
			name:    "syncTeamComments disabled with no mentions skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, SyncTeamComments: boolPtr(false)},
			bind:    &Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/ai-native-ref"},
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Author: "alice", Via: "web", Text: "general note"},
			wantGet: 1,
		},
		{
			name:    "restricted private comment with no mentions skipped silently",
			channel: Channel{Repositories: []string{"Smana/secret-repo"}, MaxCostUSD: 2},
			bind:    &Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/secret-repo"},
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Restricted: true},
			wantGet: 1,
		},
		{
			name:    "legacy slack-originated comment without origin channel skipped to prevent echo",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2},
			bind:    &Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/ai-native-ref"},
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Author: "alice", Via: "SLACK", Text: "already in slack"},
			wantGet: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newAppRig(t, tc.channel)
			cb := &commentSyncBroker{
				BrokerAPI:  rig.broker,
				getComment: map[string]chat.Comment{"aaaaaaaa/5": tc.comment},
			}
			rig.app.Broker = cb
			if tc.bind != nil {
				rig.threads.put("aaaaaaaa", *tc.bind)
			}
			rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":5}`)
			if got := len(cb.fetched()); got != tc.wantGet {
				t.Fatalf("GetComment calls = %d, want %d", got, tc.wantGet)
			}
			if got := len(rig.posts()); got != tc.wantPost {
				t.Fatalf("posts = %+v, want %d", rig.posts(), tc.wantPost)
			}
		})
	}
}

func TestTeamSync_UnboundRoomMentionOpensDMAndAutoMirrorsFollowUps(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/other-repo"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		getComment: map[string]chat.Comment{
			"aaaaaaaa/10": {
				Room:       "aaaaaaaa",
				Seq:        10,
				Author:     "bob",
				Via:        "web",
				Repository: "Smana/unbound-repo",
				Issue:      42,
				RoomTitle:  "Fix <!here> timeout",
				Text:       "Hey @alice can you take a look?",
				Mentions: []chat.MentionTarget{
					{Login: "alice", UserID: "U01ALICE"},
				},
			},
		},
	}
	rig.app.Broker = cb

	// 1. Unbound room @mention opens a 1:1 DM root card and persists the DM thread.
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/unbound-repo","seq":10}`)

	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1: %+v", len(posts), posts)
	}
	root := posts[0]
	if root.user != "U01ALICE" || root.channel != "D01ALICE" || root.thread != "" {
		t.Fatalf("root DM = user=%q channel=%q thread=%q, want U01ALICE/D01ALICE/''", root.user, root.channel, root.thread)
	}
	if root.meta == nil || root.meta.EventType != teamDMEventType {
		t.Fatalf("root metadata = %+v, want %s", root.meta, teamDMEventType)
	}
	var dmp teamDMPayload
	if err := json.Unmarshal(root.meta.EventPayload, &dmp); err != nil || dmp.Room != "aaaaaaaa" {
		t.Fatalf("root meta payload = %s (%v)", root.meta.EventPayload, err)
	}
	for _, want := range []string{
		"*Smana/unbound-repo#42* — Fix &lt;!here&gt; timeout · Room aaaaaaaa",
		"*@bob* (via Web) mentioned you:",
		"Hey <@U01ALICE> can you take a look?",
	} {
		if !strings.Contains(root.text, want) {
			t.Errorf("root text %q missing %q", root.text, want)
		}
	}
	if strings.Contains(root.text, "<!here>") {
		t.Errorf("root text leaked raw <!here>: %q", root.text)
	}
	for _, wantBlock := range []string{
		`"text":"Open room"`,
		`"url":"https://rooms.example/r/aaaaaaaa"`,
		`"text":"Mute this room"`,
		`"action_id":"team_dm_mute"`,
		`"value":"aaaaaaaa"`,
		teamDMFooter,
	} {
		if !strings.Contains(string(root.blocks), wantBlock) {
			t.Errorf("root blocks missing %q: %s", wantBlock, root.blocks)
		}
	}
	if got := cb.deliveries(); len(got) != 1 || got[0] != "aaaaaaaa/10/U01ALICE" {
		t.Fatalf("RecordMentionDelivery calls = %v, want [aaaaaaaa/10/U01ALICE]", got)
	}
	puts := cb.dmPuts()
	if len(puts) != 1 || puts[0] != (chat.DMThreadPut{
		Room:         "aaaaaaaa",
		UserID:       "U01ALICE",
		Channel:      "D01ALICE",
		Thread:       root.ts,
		LastSeq:      10,
		DeliveredSeq: 10,
	}) {
		t.Fatalf("PutDMThread = %+v", puts)
	}

	// 2. Duplicate delivery (new webhook id, same seq) must not double-DM because RecordMentionDelivery says already=true.
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/unbound-repo","seq":10}`)
	if len(rig.posts()) != 1 {
		t.Fatalf("retry double-posted DM: %+v", rig.posts())
	}

	// 3. Subsequent non-mention comment auto-mirrors into Alice's active DM thread.
	cb.mu.Lock()
	cb.getComment["aaaaaaaa/11"] = chat.Comment{
		Room:   "aaaaaaaa",
		Seq:    11,
		Author: "bob",
		Via:    "cli",
		Text:   "Added a unit test too.",
		DMThreads: []chat.DMThread{
			{Room: "aaaaaaaa", UserID: "U01ALICE", Channel: "D01ALICE", Thread: root.ts, LastSeq: 10},
		},
	}
	cb.mu.Unlock()
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/unbound-repo","seq":11}`)

	posts = rig.posts()
	if len(posts) != 2 {
		t.Fatalf("posts after follow-up = %d, want 2: %+v", len(posts), posts)
	}
	follow := posts[1]
	if follow.channel != "D01ALICE" || follow.thread != root.ts {
		t.Fatalf("follow-up target = %s/%s, want D01ALICE/%s", follow.channel, follow.thread, root.ts)
	}
	if follow.text != "*@bob* (via CLI): Added a unit test too." {
		t.Fatalf("follow-up text = %q", follow.text)
	}
	if follow.meta == nil || follow.meta.EventType != teamMirrorEventType {
		t.Fatalf("follow-up meta = %+v, want %s", follow.meta, teamMirrorEventType)
	}
	puts = cb.dmPuts()
	if len(puts) != 2 || puts[1].LastSeq != 11 || puts[1].Channel != "D01ALICE" || puts[1].Thread != root.ts {
		t.Fatalf("follow-up PutDMThread = %+v", puts)
	}

	// 4. Reply originating from Alice's DM thread does NOT echo back to Alice, but mirrors to Bob's DM thread.
	cb.mu.Lock()
	cb.getComment["aaaaaaaa/12"] = chat.Comment{
		Room:          "aaaaaaaa",
		Seq:           12,
		Author:        "alice",
		Via:           "slack",
		OriginChannel: "D01ALICE",
		OriginThread:  root.ts,
		Text:          "Looks good to me!",
		DMThreads: []chat.DMThread{
			{Room: "aaaaaaaa", UserID: "U01ALICE", Channel: "D01ALICE", Thread: root.ts, LastSeq: 11},
			{Room: "aaaaaaaa", UserID: "U02BOB", Channel: "D02BOB", Thread: "1729.0099", LastSeq: 11},
		},
	}
	cb.mu.Unlock()
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/unbound-repo","seq":12}`)

	posts = rig.posts()
	if len(posts) != 3 {
		t.Fatalf("posts after cross-DM reply = %d, want 3: %+v", len(posts), posts)
	}
	if posts[2].channel != "D02BOB" || posts[2].thread != "1729.0099" || posts[2].text != "*@alice* (via Slack): Looks good to me!" {
		t.Fatalf("cross-DM mirror = (%s/%s) %q", posts[2].channel, posts[2].thread, posts[2].text)
	}

	// 5. Re-mentioning Alice while she already has a DM thread posts inside her existing thread (no new root card).
	cb.mu.Lock()
	cb.getComment["aaaaaaaa/13"] = chat.Comment{
		Room:   "aaaaaaaa",
		Seq:    13,
		Author: "bob",
		Via:    "web",
		Text:   "Ping @alice again",
		Mentions: []chat.MentionTarget{
			{Login: "alice", UserID: "U01ALICE"},
		},
		DMThreads: []chat.DMThread{
			{Room: "aaaaaaaa", UserID: "U01ALICE", Channel: "D01ALICE", Thread: root.ts, LastSeq: 12},
		},
	}
	cb.mu.Unlock()
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/unbound-repo","seq":13}`)

	posts = rig.posts()
	if len(posts) != 4 {
		t.Fatalf("posts after re-mention = %d, want 4: %+v", len(posts), posts)
	}
	if posts[3].channel != "D01ALICE" || posts[3].thread != root.ts || posts[3].text != "*@bob* (via Web): Ping <@U01ALICE> again" {
		t.Fatalf("re-mention post = (%s/%s) %q", posts[3].channel, posts[3].thread, posts[3].text)
	}
	puts = cb.dmPuts()
	lastPut := puts[len(puts)-1]
	if lastPut.LastSeq != 13 || lastPut.DeliveredSeq != 13 || lastPut.UserID != "U01ALICE" {
		t.Fatalf("re-mention PutDMThread = %+v", lastPut)
	}
}

func TestTeamSync_InboundDMThreadReplyPostsCommentAndCommandsWork(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/other-repo"}, MaxCostUSD: 2})
	var sum summary.Summary
	sum.Room = "aaaaaaaa"
	sum.Status.Phase = "Running"
	rig.broker.summary = &sum
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		postRes:   chat.CommentResult{Result: "recorded", Seq: 15, Status: 200},
	}
	rig.app.Broker = cb

	const dmChannel = "D01ALICE"
	const rootTS = "1729.1000"
	rig.slack.seed(Message{
		TS:       rootTS,
		User:     "U0BOT",
		Text:     "Room aaaaaaaa",
		Metadata: metaOf(t, teamDMEventType, teamDMPayload{Room: "aaaaaaaa"}),
	})

	// 1. Plain reply in maku_team_dm thread posts to Maku Team and stays silent.
	rig.slack.seed(Message{TS: "1729.1001", ThreadTS: rootTS, User: "U01ALICE", Text: "Bump it to 30s &amp; <https://example.com|ref>"})
	rig.event(`{"type":"message","channel":"` + dmChannel + `","user":"U01ALICE","thread_ts":"` + rootTS + `","ts":"1729.1001","text":"Bump it to 30s &amp; <https://example.com|ref>"}`)

	calls := cb.posted()
	if len(calls) != 1 {
		t.Fatalf("PostComment calls = %+v, want 1", calls)
	}
	wantReq := chat.CommentRequest{
		Room:      "aaaaaaaa",
		Channel:   dmChannel,
		Thread:    rootTS,
		MessageTS: "1729.1001",
		User:      "U01ALICE",
		Text:      "Bump it to 30s & https://example.com",
	}
	if calls[0] != wantReq {
		t.Fatalf("PostComment = %+v, want %+v", calls[0], wantReq)
	}
	if len(rig.posts()) != 0 {
		t.Fatalf("plain DM reply must stay silent: %+v", rig.posts())
	}

	// 2. Explicit @maku mention inside the same maku_team_dm thread routes to filedReply (room commands work!).
	rig.slack.seed(Message{TS: "1729.1002", ThreadTS: rootTS, User: "U01ALICE", Text: "<@U0BOT> status"})
	rig.event(`{"type":"message","channel":"` + dmChannel + `","user":"U01ALICE","thread_ts":"` + rootTS + `","ts":"1729.1002","text":"<@U0BOT> status"}`)

	if len(cb.posted()) != 1 {
		t.Fatalf("@maku command in DM thread must not call PostComment: %+v", cb.posted())
	}
	posts := rig.posts()
	if len(posts) != 1 || posts[0].channel != dmChannel || posts[0].thread != rootTS || !strings.Contains(posts[0].text, "State: Running") {
		t.Fatalf("status reply = %+v, want State: Running in %s/%s", posts, dmChannel, rootTS)
	}
}

func TestTeamSync_Lock3RestrictedStubDM(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/other-repo"}, MaxCostUSD: 2})
	cb := &commentSyncBroker{
		BrokerAPI: rig.broker,
		getComment: map[string]chat.Comment{
			"aaaaaaaa/7": {
				Room:       "aaaaaaaa",
				Seq:        7,
				Author:     "secretauthor",
				Via:        "web",
				Repository: "Smana/secret-repo",
				Issue:      99,
				RoomTitle:  "Top Secret Title",
				Text:       "Secret body text",
				Restricted: true,
				Mentions: []chat.MentionTarget{
					{UserID: "U01ALICE", StubOnly: true},
					{UserID: "U02BOB", StubOnly: true, Delivered: true}, // already delivered -> skip
				},
			},
		},
	}
	rig.app.Broker = cb

	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","seq":7}`)

	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1 stub DM: %+v", len(posts), posts)
	}
	stub := posts[0]
	if stub.user != "U01ALICE" || stub.channel != "D01ALICE" || stub.thread != "" {
		t.Fatalf("stub target = user=%q channel=%q thread=%q", stub.user, stub.channel, stub.thread)
	}
	if stub.meta != nil {
		t.Fatalf("Lock 3 stub DM must carry NO metadata, got %+v", stub.meta)
	}
	if len(cb.dmPuts()) != 0 {
		t.Fatalf("Lock 3 stub DM must NOT call PutDMThread: %+v", cb.dmPuts())
	}
	if got := cb.deliveries(); len(got) != 1 || got[0] != "aaaaaaaa/7/U01ALICE" {
		t.Fatalf("RecordMentionDelivery = %v, want [aaaaaaaa/7/U01ALICE]", got)
	}
	wantLine := "You were mentioned in a private Maku room (aaaaaaaa)."
	if stub.text != wantLine {
		t.Fatalf("stub text = %q, want %q", stub.text, wantLine)
	}
	if !strings.Contains(string(stub.blocks), `"text":"Open in Maku"`) || !strings.Contains(string(stub.blocks), `"url":"https://rooms.example/r/aaaaaaaa"`) {
		t.Fatalf("stub blocks missing Open in Maku button: %s", stub.blocks)
	}
	combined := stub.text + string(stub.blocks)
	for _, secret := range []string{"secretauthor", "secret-repo", "Top Secret Title", "Secret body text", teamDMEventType, actionTeamDMMute} {
		if strings.Contains(combined, secret) {
			t.Errorf("Lock 3 stub DM leaked %q in %s", secret, combined)
		}
	}

	// Retry does not send a second stub DM.
	rig.webhook(`{"type":"room.team_comment","room":"aaaaaaaa","seq":7}`)
	if len(rig.posts()) != 1 {
		t.Fatalf("stub DM retry double-posted: %+v", rig.posts())
	}
}

func TestTeamSync_MuteRoomButton(t *testing.T) {
	pressMute := func(t *testing.T, rig *appRig, channel, user, value, actionTS string) {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"type":      "block_actions",
			"team":      map[string]string{"id": rig.app.TeamID},
			"user":      map[string]string{"id": user},
			"channel":   map[string]string{"id": channel},
			"container": map[string]string{"message_ts": "1729.1000"},
			"actions":   []map[string]string{{"action_id": actionTeamDMMute, "value": value, "action_ts": actionTS}},
		})
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{"payload": {string(payload)}}.Encode()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/slack/interactions", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		rig.app.door().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("mute press status = %d, want 200", rec.Code)
		}
	}

	t.Run("mutes room in DM and confirms ephemerally", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		cb := &commentSyncBroker{BrokerAPI: rig.broker}
		rig.app.Broker = cb

		pressMute(t, rig, "D01ALICE", "U01ALICE", "aaaaaaaa", "1729.2001")

		mutes := cb.mutes()
		if len(mutes) != 1 || mutes[0] != (muteCall{room: "aaaaaaaa", user: "U01ALICE"}) {
			t.Fatalf("MuteRoom calls = %+v, want [{aaaaaaaa U01ALICE}]", mutes)
		}
		w := rig.slack.whispers()
		want := "Muted room aaaaaaaa. You won't receive further Team comments here."
		if len(w) != 1 || w[0].channel != "D01ALICE" || w[0].user != "U01ALICE" || w[0].text != want {
			t.Fatalf("whispers = %+v, want %q", w, want)
		}
	})

	t.Run("broker error notifies user ephemerally", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		cb := &commentSyncBroker{BrokerAPI: rig.broker, muteErr: errors.New("broker down")}
		rig.app.Broker = cb

		pressMute(t, rig, "D01ALICE", "U01ALICE", "aaaaaaaa", "1729.2002")

		if len(cb.mutes()) != 1 {
			t.Fatalf("MuteRoom calls = %+v, want 1", cb.mutes())
		}
		w := rig.slack.whispers()
		if len(w) != 1 || !strings.Contains(w[0].text, "Could not mute room aaaaaaaa") {
			t.Fatalf("error whisper = %+v", w)
		}
		if got := rig.metrics.count("interactions", "error"); got != 1 {
			t.Fatalf("interactions/error = %d, want 1", got)
		}
	})

	t.Run("non-DM channel or invalid room id ignored", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		cb := &commentSyncBroker{BrokerAPI: rig.broker}
		rig.app.Broker = cb

		pressMute(t, rig, "C03", "U01ALICE", "aaaaaaaa", "1729.2003")
		pressMute(t, rig, "D01ALICE", "U01ALICE", "bad-room!", "1729.2004")

		if len(cb.mutes()) != 0 || len(rig.slack.whispers()) != 0 {
			t.Fatalf("invalid mute acted: mutes=%+v whispers=%+v", cb.mutes(), rig.slack.whispers())
		}
	})
}

func TestTeamSync_OutboundErrorReturns502And404IsIgnored(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	cb := &commentSyncBroker{BrokerAPI: rig.broker, getErr: errors.New("broker down")}
	rig.app.Broker = cb
	rig.threads.put("aaaaaaaa", Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/ai-native-ref"})
	if st := rig.webhookStatus(`{"type":"room.team_comment","room":"aaaaaaaa","seq":5}`, "signed"); st != 502 {
		t.Fatalf("transient GetComment error status = %d, want 502", st)
	}

	cb.getErr = &chat.RouteError{Status: 404, Code: "not_found"}
	if st := rig.webhookStatus(`{"type":"room.team_comment","room":"aaaaaaaa","seq":6}`, "signed"); st != 200 {
		t.Fatalf("404 GetComment status = %d, want 200 (ignored)", st)
	}
	if len(rig.posts()) != 0 {
		t.Fatalf("posts = %+v, want 0", rig.posts())
	}
}

func TestTeamSync_InboundPostsCommentAndStaysSilent(t *testing.T) {
	for _, result := range []string{"recorded", "duplicate", "restricted", "sealed", "not_permitted"} {
		t.Run("result="+result, func(t *testing.T) {
			rig, _ := withProposals(t)
			filedThread(rig, answerRoom)
			rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
			cb := &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: result, Seq: 9}}
			rig.app.Broker = cb

			rig.replySaid("U02DEF", "1729.9001", "bump timeout &amp; see <https://example.com/pr/1|PR #1>")

			calls := cb.posted()
			if len(calls) != 1 {
				t.Fatalf("PostComment calls = %+v, want 1", calls)
			}
			want := chat.CommentRequest{
				Room:      answerRoom,
				Channel:   "C03",
				Thread:    proposalThreadTS,
				MessageTS: "1729.9001",
				User:      "U02DEF",
				Text:      "bump timeout & see https://example.com/pr/1",
			}
			if calls[0] != want {
				t.Fatalf("PostComment = %+v, want %+v", calls[0], want)
			}
			if len(rig.posts()) != 0 || len(rig.slack.whispers()) != 0 {
				t.Fatalf("expected total silence, got posts=%+v whispers=%+v", rig.posts(), rig.slack.whispers())
			}
		})
	}

	for _, transient := range []string{"unavailable", "access_unverified", "rate_limited"} {
		t.Run("transient="+transient, func(t *testing.T) {
			rig, _ := withProposals(t)
			filedThread(rig, answerRoom)
			rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
			rig.app.Broker = &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: transient, Status: 503}}

			rig.replySaid("U02DEF", "1729.9001", "retryable comment")
			if got := rig.metrics.count("events", "error"); got != 1 {
				t.Fatalf("transient %s counted events/error=%d, want 1", transient, got)
			}
			if len(rig.posts()) != 0 || len(rig.slack.whispers()) != 0 {
				t.Fatalf("transient failure must stay silent: posts=%+v whispers=%+v", rig.posts(), rig.slack.whispers())
			}
		})
	}
}

func TestTeamSync_InboundUnlinkedNudgedOncePerUserThread(t *testing.T) {
	rig, _ := withProposals(t)
	filedThread(rig, answerRoom)
	rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
	cb := &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: "not_linked"}}
	rig.app.Broker = cb

	// Same user replies twice in the same thread -> exactly ONE ephemeral nudge.
	rig.replySaid("U09UNLK", "1729.9001", "first thought")
	rig.replySaid("U09UNLK", "1729.9002", "second thought")
	// Different user in the same thread -> gets their own ONE ephemeral nudge.
	rig.replySaid("U08OTHR", "1729.9003", "hello team")

	if len(rig.posts()) != 0 {
		t.Fatalf("unlinked nudge must be ephemeral, not posted: %+v", rig.posts())
	}
	w := rig.slack.whispers()
	if len(w) != 2 {
		t.Fatalf("whispers = %+v, want 2 (one per distinct user in thread)", w)
	}
	if w[0].user != "U09UNLK" || w[0].thread != proposalThreadTS || w[0].text != unlinkedNudgeLine {
		t.Fatalf("whisper[0] = %+v, want user=U09UNLK text=%q", w[0], unlinkedNudgeLine)
	}
	if w[1].user != "U08OTHR" || w[1].thread != proposalThreadTS || w[1].text != unlinkedNudgeLine {
		t.Fatalf("whisper[1] = %+v, want user=U08OTHR text=%q", w[1], unlinkedNudgeLine)
	}

	// Same unlinked user replying in a DIFFERENT bound thread gets one nudge for that thread.
	otherThreadTS := "1730.0001"
	rig.slack.seed(Message{TS: otherThreadTS, User: "U0BOT", Text: "Root",
		Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: otherRoom})})
	rig.threads.put(otherRoom, Thread{Channel: "C03", TS: otherThreadTS, Repository: "Smana/ai-native-ref"})
	rig.slack.seed(Message{TS: "1730.0002", ThreadTS: otherThreadTS, User: "U09UNLK", Text: "in thread 2"})
	rig.event(`{"type":"message","channel":"C03","user":"U09UNLK","thread_ts":"` + otherThreadTS + `","ts":"1730.0002","text":"in thread 2"}`)
	rig.slack.seed(Message{TS: "1730.0003", ThreadTS: otherThreadTS, User: "U09UNLK", Text: "again in thread 2"})
	rig.event(`{"type":"message","channel":"C03","user":"U09UNLK","thread_ts":"` + otherThreadTS + `","ts":"1730.0003","text":"again in thread 2"}`)
	w = rig.slack.whispers()
	if len(w) != 3 || w[2].user != "U09UNLK" || w[2].thread != otherThreadTS || w[2].text != unlinkedNudgeLine {
		t.Fatalf("whispers after second thread = %+v, want 3 total", w)
	}
}

func TestTeamSync_InboundSkipsBotEchoDisabledAndDM(t *testing.T) {
	t.Run("bot message ignored before PostComment", func(t *testing.T) {
		rig, _ := withProposals(t)
		filedThread(rig, answerRoom)
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
		cb := &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: "recorded"}}
		rig.app.Broker = cb

		rig.event(`{"type":"message","channel":"C03","user":"U0BOT","bot_id":"B01","thread_ts":"` + proposalThreadTS + `","ts":"1729.9001","text":"*@alice* (via Web): hi"}`)
		if len(cb.posted()) != 0 {
			t.Fatalf("bot echo called PostComment: %+v", cb.posted())
		}
	})

	t.Run("syncTeamComments false skips PostComment", func(t *testing.T) {
		rig, _ := withProposals(t)
		ch := rig.app.Channels["C03"]
		ch.SyncTeamComments = boolPtr(false)
		rig.app.Channels["C03"] = ch
		filedThread(rig, answerRoom)
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
		cb := &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: "recorded"}}
		rig.app.Broker = cb

		rig.replySaid("U02DEF", "1729.9001", "local only chat")
		if len(cb.posted()) != 0 || len(rig.posts()) != 0 || len(rig.slack.whispers()) != 0 {
			t.Fatalf("disabled sync acted: calls=%+v posts=%+v whispers=%+v", cb.posted(), rig.posts(), rig.slack.whispers())
		}
	})

	t.Run("multi-room thread skips PostComment", func(t *testing.T) {
		rig, _ := withProposals(t)
		filedThread(rig, answerRoom)
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Filed #43",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: otherRoom})})
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
		rig.threads.put(otherRoom, Thread{Channel: "C03", TS: proposalThreadTS, Repository: "Smana/ai-native-ref"})
		cb := &commentSyncBroker{BrokerAPI: rig.broker, postRes: chat.CommentResult{Result: "recorded"}}
		rig.app.Broker = cb

		rig.replySaid("U02DEF", "1729.9001", "ambiguous comment")
		if len(cb.posted()) != 0 {
			t.Fatalf("multi-room thread called PostComment: %+v", cb.posted())
		}
	})
}

func TestNudgeLRU_EvictsOldestAndIsRaceSafe(t *testing.T) {
	l := &nudgeLRU{cap: 2}
	if !l.mark("a") || !l.mark("b") {
		t.Fatal("first marks must return true")
	}
	if l.mark("a") {
		t.Fatal("re-marking a must return false and refresh its recency")
	}
	if !l.mark("c") {
		t.Fatal("marking c must evict b, not a")
	}
	if l.mark("a") {
		t.Fatal("a was refreshed and must still be present")
	}
	if !l.mark("b") {
		t.Fatal("b should have been evicted and return true again")
	}

	concurrent := &nudgeLRU{cap: 64}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 100 {
				concurrent.mark(fmt.Sprintf("U%d\x00C03\x00%d", g, i))
			}
		})
	}
	wg.Wait()
}
