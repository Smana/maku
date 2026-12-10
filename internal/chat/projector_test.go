// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/webhook"
)

// TestProjector_InteractivePROpenedHasClickableURL (Bug #8a): the webhook is id-only, so the pull
// request's link is built from the thread row's repository and the event's number; a row without a
// repository the link can be built from keeps the plain line rather than a guessed URL.
func TestProjector_InteractivePROpenedHasClickableURL(t *testing.T) {
	th := Thread{Channel: "C0123ABC", Thread: "1729.0001", Room: "26zfnuxm", Repository: "acme/widgets"}
	e := webhook.Event{Type: "room.pr_opened", Room: "26zfnuxm", PR: 42}
	got := PROpenedLine(th.Repository, e.PR)
	if got == "Pull request #42 opened." || !strings.Contains(got, "https://github.com/acme/widgets/pull/42") {
		t.Fatalf("the PR line is not a link: %q", got)
	}
	for _, repo := range []string{"", "acme", "acme/widgets/extra", "<!channel>/x", "acme/wid gets"} {
		if got := PROpenedLine(repo, 42); got != "Pull request #42 opened." {
			t.Errorf("repository %q: %q", repo, got)
		}
	}
	if _, ok := PRURL("acme/widgets", 0); ok {
		t.Error("PR 0 has a URL")
	}
	if got := PROpenedLine("acme/widgets", 42, "checks 9 pass, 2 skip on a1b2c3d"); got != "Pull request #42 opened: https://github.com/acme/widgets/pull/42 · checks 9 pass, 2 skip on a1b2c3d" {
		t.Fatalf("PROpenedLine with checks = %q", got)
	}
	if got := PROpenedLine("", 42, "checks 2 pass on a1b2c3d"); got != "Pull request #42 opened. · checks 2 pass on a1b2c3d" {
		t.Fatalf("PROpenedLine plain with checks = %q", got)
	}
}

// TestProjector_SocketModePushApprovalRendersReadOnlyLink (SS4 / AC4): under Socket Mode, with
// unsigned decisions off, a forge.push wait is its summary and the Room UI link and no button; under
// the Events API, or with unsigned decisions allowed, it is decide:approve and decide:deny bound to
// the room, the approval and the branch, on a card whose bound text is the broker's DecideLine.
func TestProjector_SocketModePushApprovalRendersReadOnlyLink(t *testing.T) {
	e := webhook.Event{Type: "room.waiting_for_human", Room: "26zfnuxm", Repo: "acme/widgets", Reason: "approval",
		ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", Class: "forge.push", Branch: "agent/26zfnuxm", Digest: strings.Repeat("ab", 32)}
	const rooms = "https://rooms.example/"
	roomURL := "https://rooms.example/r/26zfnuxm"

	readOnly := DecisionCard(e, TransportSocket, false, rooms)
	if len(readOnly.Buttons) != 0 || readOnly.BoundText != "" {
		t.Fatalf("socket without unsigned decisions drew buttons: %+v", readOnly)
	}
	if !strings.Contains(readOnly.Text, roomURL) {
		t.Fatalf("the read-only card does not link the room: %q", readOnly.Text)
	}
	if got := DecisionCard(e, "", false, rooms); len(got.Buttons) != 0 {
		t.Fatalf("an unset transport is socket: %+v", got)
	}

	for name, c := range map[string]Card{
		"events":            DecisionCard(e, TransportEvents, false, rooms),
		"unsigned allowed":  DecisionCard(e, TransportSocket, true, rooms),
		"events and allows": DecisionCard(e, TransportEvents, true, rooms),
	} {
		t.Run(name, func(t *testing.T) {
			if want := intent.DecideLine("acme/widgets", "agent/26zfnuxm", e.Digest); c.BoundText != want {
				t.Fatalf("bound text %q, want the broker's %q", c.BoundText, want)
			}
			if len(c.Buttons) != 2 || c.Buttons[0].ActionID != ActionDecideApprove || c.Buttons[1].ActionID != ActionDecideDeny {
				t.Fatalf("buttons: %+v", c.Buttons)
			}
			for _, b := range c.Buttons {
				var v map[string]string
				if err := json.Unmarshal([]byte(b.Value), &v); err != nil {
					t.Fatalf("value %q: %v", b.Value, err)
				}
				want := map[string]string{"room": "26zfnuxm", "approval": e.ApprovalID, "branch": e.Branch}
				if len(v) != len(want) {
					t.Fatalf("value carries other keys (no by, no th on a decision): %v", v)
				}
				for k, w := range want {
					if v[k] != w {
						t.Fatalf("value %v, want %s=%s", v, k, w)
					}
				}
			}
		})
	}

	// Fail closed: a wait whose bound line the broker would not derive the same way draws no button,
	// whatever the transport.
	for name, bad := range map[string]func(*webhook.Event){
		"no repository": func(e *webhook.Event) { e.Repo = "" },
		"no branch":     func(e *webhook.Event) { e.Branch = "" },
		"no approval":   func(e *webhook.Event) { e.ApprovalID = "" },
		"no room":       func(e *webhook.Event) { e.Room = "" },
		"another class": func(e *webhook.Event) { e.Class = "forge.pr" },
	} {
		ev := e
		bad(&ev)
		if c := DecisionCard(ev, TransportEvents, true, rooms); len(c.Buttons) != 0 {
			t.Errorf("%s: buttons drawn: %+v", name, c.Buttons)
		}
	}
}

// TestProjector_DMFeedPostsLifecycleOnlyNeverDMText (SS6 / AC6): a DM-filed room's filing, pull
// request and completion are one line in the feed channel, posted once and then updated in place:
// the repository, the issue and PR links, the phase, the Room UI link and the filer's GitHub login.
// No DM text, no issue title and no button ever reaches the feed; an internal room says only its
// phase and its Room UI link; a channel-filed room, or no feed channel, posts nothing.
func TestProjector_DMFeedPostsLifecycleOnlyNeverDMText(t *testing.T) {
	const (
		dmText = "please fix the secret-sauce login bug in billing"
		title  = "Billing login is broken for SSO users"
	)
	dm := Thread{Channel: "D0123ABC", Thread: "1729.0001", Room: "26zfnuxm", Repository: "acme/widgets", Author: "U02DEF", IsDM: true}
	newFeed := func(th Thread, facts FeedFacts) (*Feed, *fakePoster, *fakeFeedThreads) {
		p, ts := &fakePoster{}, &fakeFeedThreads{rows: map[string]Thread{th.Room: th}}
		return &Feed{Channel: "C0FEED01", Workspace: "T0123", RoomsURL: "https://rooms.example", Poster: p, Threads: ts,
			Facts: &fakeFacts{facts: facts, title: title, dmText: dmText}}, p, ts
	}
	ctx := context.Background()

	t.Run("lifecycle", func(t *testing.T) {
		f, p, ts := newFeed(dm, FeedFacts{Issue: 12, Login: "octo-cat"})
		for _, e := range []webhook.Event{
			{Type: "room.task_triaged", Room: "26zfnuxm"},
			{Type: "room.run_started", Room: "26zfnuxm"}, // not lifecycle: nothing
			{Type: "room.pr_opened", Room: "26zfnuxm", PR: 42},
			{Type: "room.ended", Room: "26zfnuxm", State: "done"}, // the PR is the room's fact by now
		} {
			if e.Type == "room.ended" {
				f.Facts.(*fakeFacts).facts.PR = 42
			}
			if err := f.Project(ctx, e); err != nil {
				t.Fatalf("%s: %v", e.Type, err)
			}
		}
		if len(p.posts) != 1 || len(p.updates) != 2 {
			t.Fatalf("one post then updates in place: %d posts, %d updates", len(p.posts), len(p.updates))
		}
		if p.posts[0].ref.Channel != "C0FEED01" || p.posts[0].ref.Thread != "" || p.posts[0].ref.Workspace != "T0123" {
			t.Fatalf("posted to %+v", p.posts[0].ref)
		}
		if got := ts.rows["26zfnuxm"]; got.FeedChannel != "C0FEED01" || got.FeedMessage != p.posts[0].id {
			t.Fatalf("the feed message is not recorded: %+v", got)
		}
		filed, opened, done := p.posts[0].msg.Text, p.updates[0].msg.Text, p.updates[1].msg.Text
		for _, u := range p.updates {
			if u.id != p.posts[0].id || u.ref.Channel != "C0FEED01" {
				t.Fatalf("an update went elsewhere: %+v", u)
			}
		}
		for name, line := range map[string]string{"filed": filed, "opened": opened, "done": done} {
			for _, want := range []string{"acme/widgets", "https://github.com/acme/widgets/issues/12",
				"https://rooms.example/r/26zfnuxm", "@octo-cat"} {
				if !strings.Contains(line, want) {
					t.Errorf("%s line lacks %q: %q", name, want, line)
				}
			}
		}
		if !strings.Contains(filed, "filed") || !strings.Contains(opened, "https://github.com/acme/widgets/pull/42") ||
			!strings.Contains(opened, "PR open") || !strings.Contains(done, "https://github.com/acme/widgets/pull/42") ||
			!strings.Contains(done, "done") {
			t.Fatalf("phases:\n%s\n%s\n%s", filed, opened, done)
		}
		p.assertInert(t, dmText, title)
	})

	t.Run("restricted room", func(t *testing.T) {
		f, p, _ := newFeed(dm, FeedFacts{Restricted: true, Issue: 12, PR: 42, Login: "octo-cat"})
		for _, e := range []webhook.Event{{Type: "room.task_triaged", Room: "26zfnuxm"}, {Type: "room.pr_opened", Room: "26zfnuxm", PR: 42}} {
			if err := f.Project(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		for _, m := range p.all() {
			if !strings.Contains(m, "https://rooms.example/r/26zfnuxm") {
				t.Fatalf("no Room UI link: %q", m)
			}
			for _, leak := range []string{"acme", "github.com", "#12", "#42", "octo-cat"} {
				if strings.Contains(m, leak) {
					t.Fatalf("an internal room's feed line names %q: %q", leak, m)
				}
			}
		}
		p.assertInert(t, dmText, title)
	})

	t.Run("posts nothing", func(t *testing.T) {
		channel := dm
		channel.IsDM, channel.Channel = false, "C0123ABC"
		f, p, _ := newFeed(channel, FeedFacts{Issue: 12})
		_ = f.Project(ctx, webhook.Event{Type: "room.task_triaged", Room: "26zfnuxm"})
		off, q, _ := newFeed(dm, FeedFacts{Issue: 12})
		off.Channel = ""
		_ = off.Project(ctx, webhook.Event{Type: "room.task_triaged", Room: "26zfnuxm"})
		var none *Feed
		if err := none.Project(ctx, webhook.Event{Type: "room.task_triaged", Room: "26zfnuxm"}); err != nil {
			t.Fatal(err)
		}
		if len(p.all())+len(q.all()) != 0 {
			t.Fatalf("a channel-filed room or no feed channel posted: %v %v", p.all(), q.all())
		}
	})
}

// TestProjector_VerifiesStandardWebhookSignature: a delivery is verified with the broker's keys before
// it is read; a bad or missing signature is 401 and delivers nothing, a key problem is 503, a replayed
// id is 200 and delivers nothing, and a delivery the provider could not tell is 502 with its id
// forgotten, so the broker's retry is delivered.
func TestProjector_VerifiesStandardWebhookSignature(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var delivered []webhook.Event
	var counted []string
	outcome := "posted"
	p := &Projector{
		Keys: func() ([][]byte, error) { return [][]byte{key}, nil },
		Deliver: func(_ context.Context, e webhook.Event) string {
			mu.Lock()
			defer mu.Unlock()
			delivered = append(delivered, e)
			return outcome
		},
		Seen:  &seenSet{},
		Count: func(_ context.Context, o string) { mu.Lock(); counted = append(counted, o); mu.Unlock() },
		Now:   func() time.Time { return now },
	}
	body := []byte(`{"type":"room.pr_opened","room":"26zfnuxm","pr":42}`)
	post := func(h http.Header, b []byte) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/webhooks", strings.NewReader(string(b)))
		for k, v := range h {
			req.Header[k] = v
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	signed := webhook.Sign([][]byte{key}, "evt_1", now, body)

	if st := post(webhook.Sign([][]byte{[]byte("another key, another signature..")}, "evt_1", now, body), body); st != http.StatusUnauthorized {
		t.Fatalf("a bad signature: %d", st)
	}
	if st := post(http.Header{}, body); st != http.StatusUnauthorized {
		t.Fatalf("no signature: %d", st)
	}
	if st := post(signed, []byte(`{"type":"room.pr_opened","room":"26zfnuxm","pr":43}`)); st != http.StatusUnauthorized {
		t.Fatalf("a body the signature is not over: %d", st)
	}
	if len(delivered) != 0 {
		t.Fatalf("an unverified delivery was read: %+v", delivered)
	}
	if st := post(signed, body); st != http.StatusOK || len(delivered) != 1 || delivered[0].PR != 42 {
		t.Fatalf("a signed delivery: %d %+v", st, delivered)
	}
	if st := post(signed, body); st != http.StatusOK || len(delivered) != 1 {
		t.Fatalf("a replay was delivered again: %d %d", st, len(delivered))
	}
	outcome = "error"
	again := webhook.Sign([][]byte{key}, "evt_2", now, body)
	if st := post(again, body); st != http.StatusBadGateway {
		t.Fatalf("a failed delivery: %d", st)
	}
	outcome = "posted"
	if st := post(again, body); st != http.StatusOK || len(delivered) != 3 {
		t.Fatalf("the retry of a failed delivery: %d %d", st, len(delivered))
	}
	p.Keys = func() ([][]byte, error) { return nil, context.DeadlineExceeded }
	if st := post(webhook.Sign([][]byte{key}, "evt_3", now, body), body); st != http.StatusServiceUnavailable {
		t.Fatalf("unreadable keys: %d", st)
	}
	want := []string{"bad_signature", "bad_signature", "bad_signature", "posted", "duplicate", "error", "posted", "no_key"}
	if strings.Join(counted, ",") != strings.Join(want, ",") {
		t.Fatalf("outcomes %v, want %v", counted, want)
	}
}

// ---- fakes ----

type seenSet struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (s *seenSet) Add(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids[id] {
		return false
	}
	if s.ids == nil {
		s.ids = map[string]bool{}
	}
	s.ids[id] = true
	return true
}

func (s *seenSet) Forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ids, id)
}

type posted struct {
	ref ThreadRef
	id  string
	msg Message
}

type fakePoster struct {
	mu             sync.Mutex
	posts, updates []posted
}

func (p *fakePoster) PostMessage(_ context.Context, ref ThreadRef, msg Message) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := "1729.10" + string(rune('0'+len(p.posts)))
	p.posts = append(p.posts, posted{ref: ref, id: id, msg: msg})
	return id, nil
}

func (p *fakePoster) UpdateMessage(_ context.Context, ref ThreadRef, id string, msg Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.updates = append(p.updates, posted{ref: ref, id: id, msg: msg})
	return nil
}

func (p *fakePoster) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, m := range append(append([]posted{}, p.posts...), p.updates...) {
		out = append(out, m.msg.Text)
	}
	return out
}

// assertInert: no feed message carries the DM's words, the issue's title or anything a button needs.
func (p *fakePoster) assertInert(t *testing.T, dmText, title string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range append(append([]posted{}, p.posts...), p.updates...) {
		if strings.Contains(m.msg.Text, dmText) || strings.Contains(m.msg.Text, title) ||
			strings.Contains(m.msg.Text, "secret-sauce") || strings.Contains(m.msg.Text, "SSO") {
			t.Fatalf("the feed carries DM text or the issue title: %q", m.msg.Text)
		}
		if len(m.msg.Meta) != 0 {
			t.Fatalf("a feed message carries metadata: %s", m.msg.Meta)
		}
	}
}

type fakeFeedThreads struct {
	mu   sync.Mutex
	rows map[string]Thread
}

func (f *fakeFeedThreads) ByRoom(_ context.Context, room string) (Thread, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	th, ok := f.rows[room]
	return th, ok, nil
}

func (f *fakeFeedThreads) Patch(_ context.Context, room string, p ThreadPatch) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	th, ok := f.rows[room]
	if !ok {
		return false, nil
	}
	if p.FeedChannel != nil {
		th.FeedChannel = *p.FeedChannel
	}
	if p.FeedMessage != nil {
		th.FeedMessage = *p.FeedMessage
	}
	f.rows[room] = th
	return true, nil
}

// fakeFacts answers the room's facts; title and dmText are what a careless reader would also have
// to hand, and the feed must never reach for them.
type fakeFacts struct {
	facts         FeedFacts
	title, dmText string
}

func (f *fakeFacts) FeedFacts(context.Context, Thread) (FeedFacts, error) { return f.facts, nil }

// slowPoster is fakePoster whose first post waits, so a second event for the room arrives while the
// first is still being posted.
type slowPoster struct {
	fakePoster
	gate chan struct{}
}

func (p *slowPoster) PostMessage(ctx context.Context, ref ThreadRef, msg Message) (string, error) {
	<-p.gate
	return p.fakePoster.PostMessage(ctx, ref, msg)
}

// Lifecycle events of one room arrive concurrently (the broker delivers at least once, from several
// workers): the feed is one message per room all the same, posted once and then updated in place.
func TestFeed_ConcurrentEventsOfARoomPostOnce(t *testing.T) {
	th := Thread{Channel: "D0123ABC", Thread: "1729.0001", Room: "26zfnuxm", Repository: "acme/widgets", IsDM: true}
	p := &slowPoster{gate: make(chan struct{})}
	f := &Feed{Channel: "C0FEED01", RoomsURL: "https://rooms.example", Poster: p,
		Threads: &fakeFeedThreads{rows: map[string]Thread{th.Room: th}}, Facts: &fakeFacts{}}
	var wg sync.WaitGroup
	for _, typ := range []string{"room.task_triaged", "room.pr_opened", "room.merged"} {
		wg.Go(func() {
			if err := f.Project(context.Background(), webhook.Event{Type: typ, Room: th.Room, PR: 4}); err != nil {
				t.Error(err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond) // let all three reach the poster
	close(p.gate)
	wg.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.posts) != 1 || len(p.updates) != 2 {
		t.Fatalf("%d posts and %d updates, want one post updated twice", len(p.posts), len(p.updates))
	}
}
