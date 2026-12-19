// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/chat"
)

type commentSyncBroker struct {
	BrokerAPI
	mu         sync.Mutex
	getComment map[string]chat.Comment
	getErr     error
	getCalls   []string
	postRes    chat.CommentResult
	postErr    error
	postCalls  []chat.CommentRequest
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

func TestTeamSync_OutboundSkipsUnboundDMDisabledRestrictedAndSlackVia(t *testing.T) {
	cases := []struct {
		name     string
		channel  Channel
		bind     *Thread
		comment  chat.Comment
		wantGet  int
		wantPost int
	}{
		{
			name:    "unbound room skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2},
			bind:    nil,
			wantGet: 0,
		},
		{
			name:    "DM thread skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2},
			bind:    &Thread{Channel: "D0123ABC", TS: "1729.0001", Repository: "Smana/ai-native-ref", IsDM: true},
			wantGet: 0,
		},
		{
			name:    "syncTeamComments disabled skipped",
			channel: Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, SyncTeamComments: boolPtr(false)},
			bind:    &Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/ai-native-ref"},
			wantGet: 0,
		},
		{
			name:    "restricted private comment skipped silently",
			channel: Channel{Repositories: []string{"Smana/secret-repo"}, MaxCostUSD: 2},
			bind:    &Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/secret-repo"},
			comment: chat.Comment{Room: "aaaaaaaa", Seq: 5, Restricted: true},
			wantGet: 1,
		},
		{
			name:    "slack-originated comment skipped to prevent echo (case-insensitive)",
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
