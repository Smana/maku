// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intake"
)

// A confirm:task click reaches the proposal engine from either door, the Events API's form body and
// Socket Mode's JSON, and files the plan once; the click carries the card's message id.
func TestConfirmTaskIsRoutedFromBothDoors(t *testing.T) {
	for name, press := range map[string]func(rig *appRig, payload string){
		"the events door": func(rig *appRig, payload string) {
			if st := rig.interact(payload); st != http.StatusOK {
				t.Fatalf("the press: %d", st)
			}
		},
		"socket mode": func(rig *appRig, payload string) { rig.app.SocketInteractive(context.Background(), []byte(payload)) },
	} {
		t.Run(name, func(t *testing.T) {
			rig, plan, ts := proposalAt(t, 1)
			rig.broker.room = "26zfnuxm"
			card := openConfirm(t, rig, ts, plan, 1)
			rig.now = slackTime(card.ts).Add(time.Minute) // the fake Slack's ts are its clock: the card is a minute old
			press(rig, proposalPressOf(t, card.ts, proposalAuthor, chat.ActionConfirmTask, confirmValue(t, card)))
			rig.broker.mu.Lock()
			tasks := slices.Clone(rig.broker.tasks)
			rig.broker.mu.Unlock()
			if len(tasks) != 1 || tasks[0].Action != chat.ActionConfirmTask || tasks[0].Thread != proposalThreadTS {
				t.Fatalf("filings %+v; whispers %+v; counts %v", tasks, rig.slack.whispers(), rig.metrics.counted("interactions"))
			}
			if n := rig.metrics.count("interactions", "filed"); n != 1 {
				t.Fatalf("interactions/filed = %d: %v", n, rig.metrics.counted("interactions"))
			}
		})
	}
}

// Under the Events API the confirm:task click's raw request rides to the broker as its proof, and the
// identity envelope does not: the broker reads who clicked from the verified bytes alone.
func TestConfirmTaskUnderEventsCarriesItsProof(t *testing.T) {
	rig, plan, ts := proposalAt(t, 1)
	rig.broker.room = "26zfnuxm"
	eventsTransport(rig, newFakeVerify(t))
	card := openConfirm(t, rig, ts, plan, 1)
	rig.now = slackTime(card.ts).Add(time.Minute)
	if st := rig.interact(proposalPressOf(t, card.ts, proposalAuthor, chat.ActionConfirmTask, confirmValue(t, card))); st != http.StatusOK {
		t.Fatalf("the press: %d", st)
	}
	rig.broker.mu.Lock()
	tasks := slices.Clone(rig.broker.tasks)
	rig.broker.mu.Unlock()
	if len(tasks) != 1 || tasks[0].Proof == nil || len(tasks[0].Proof.Body) == 0 || tasks[0].User != "" ||
		tasks[0].Transport != chat.TransportEvents {
		t.Fatalf("filings %+v", tasks)
	}
}

// A message in the App's DM is the DM flow's (link, unlink, a request), whichever door it came through.
func TestDMMessageIsRoutedToTheDMFlow(t *testing.T) {
	rig, _ := withProposals(t)
	rig.app.Repos = &stubRepos{repos: map[string]chat.Repos{"U02DEF": {Linked: true, Repositories: []chat.Repo{
		{Repository: "Smana/ai-native-ref", Eligible: true, MaxCostUSD: 3}}}}}
	rig.event(`{"type":"message","channel_type":"im","channel":"D0123ABC","user":"U02DEF","ts":"1729.0001","text":` + jsonString(mentionWords) + `}`)
	if calls := rig.broker.handoffCalls(); len(calls) != 1 || !slices.Equal(calls[0].Candidates, []string{"Smana/ai-native-ref"}) {
		t.Fatalf("handoff = %+v", calls)
	}
	if p := rig.lastPost(); p.channel != "D0123ABC" || p.thread != "1729.0001" {
		t.Fatalf("not answered in the DM: %+v", p)
	}
	rig.app.SocketEvent(context.Background(), []byte(rig.eventBody("EvDM2",
		`{"type":"message","channel_type":"im","channel":"D0123ABC","user":"U02DEF","ts":"1729.0002","text":`+jsonString(mentionWords)+`}`)))
	if n := len(rig.broker.handoffCalls()); n != 2 {
		t.Fatalf("a socket DM was not planned: %d handoffs", n)
	}
}

// fakeHomeOpener records the App Home opens the App hands over.
type fakeHomeOpener struct {
	opened []string
	err    error
}

func (f *fakeHomeOpener) HandleOpened(_ context.Context, team, user, tab string) error {
	f.opened = append(f.opened, team+"/"+user+"/"+tab)
	return f.err
}

// app_home_opened publishes the viewer's Home, from either door; an App with no Home ignores it.
func TestAppHomeOpenedPublishesTheHome(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	ev := `{"type":"app_home_opened","user":"U02DEF","channel":"D0123ABC","tab":"home"}`
	rig.event(ev)
	if n := rig.metrics.count("events", "ignored"); n != 1 {
		t.Fatalf("no Home: events/ignored = %d", n)
	}
	h := &fakeHomeOpener{}
	rig.app.Home = h
	rig.event(ev)
	rig.app.SocketEvent(context.Background(), []byte(rig.eventBody("EvHome", ev)))
	if !slices.Equal(h.opened, []string{"T01ABC/U02DEF/home", "T01ABC/U02DEF/home"}) {
		t.Fatalf("opened %v", h.opened)
	}
	if n := rig.metrics.count("events", "published"); n != 2 {
		t.Fatalf("events/published = %d", n)
	}
	h.err = errors.New("views.publish: slack down")
	rig.event(ev)
	if n := rig.metrics.count("events", "error"); n != 1 {
		t.Fatalf("events/error = %d", n)
	}
	rig.event(`{"type":"app_home_opened","user":"not-a-user","tab":"home"}`)
	if len(h.opened) != 3 {
		t.Fatalf("a malformed user was published for: %v", h.opened)
	}
}

// fakeHomeBroker is chat.Broker.Home's answer.
type fakeHomeBroker struct {
	home chat.Home
	err  error
	team string
}

func (f *fakeHomeBroker) Home(_ context.Context, team, _ string) (chat.Home, error) {
	f.team = team
	return f.home, f.err
}

// BrokerHome is the Home's reader over the broker's /api/chat/home: the needs with their threads, the
// rooms, the count of needs past the list and of every restricted room; a person the broker no longer
// reads as linked (deactivated) is the unlinked view, whose words promise nothing about linking.
func TestBrokerHomeReadsTheBrokersHome(t *testing.T) {
	fb := &fakeHomeBroker{home: chat.Home{Linked: true, Login: "dev", NeedsMore: 4, RestrictedCount: 3,
		Needs: []chat.HomeNeed{{Repository: "Smana/a", Channel: "C0DOCS", Thread: "1700000000.000100"}},
		Projects: []chat.HomeProject{
			{ID: "k3f7a2qz", Title: "Auth rollout", Repository: "Smana/a", Done: 2, Total: 5, NeedsYou: 1, SpentMicroUSD: 1_500_000, ApprovedMicroUSD: 5_000_000, URL: "https://rooms.test/projects/k3f7a2qz"},
			{ID: "m4g7b3ra", Restricted: true, URL: "https://rooms.test/projects/m4g7b3ra"},
		},
		Rooms: []chat.HomeRoom{{Room: "3kq7x2ma", Title: "Fix the docs links", Phase: "AwaitingHuman", URL: "https://rooms.test/r/3kq7x2ma", Repository: "Smana/a"},
			{Room: "5kq7x2mc", Restricted: true, URL: "https://rooms.test/r/5kq7x2mc"}}}}
	fb.home.Needs[0].Kind = "review"
	fb.home.Needs[0].PR = 2239
	fb.home.Needs[0].What, fb.home.Needs[0].URL, fb.home.Needs[0].Room = "Review PR #2239", "https://github.com/Smana/a/pull/2239", "3kq7x2ma"
	act, err := BrokerHome{Broker: fb}.HomeActivity(context.Background(), "T01ABC", "U02DEF")
	if err != nil || fb.team != "T01ABC" {
		t.Fatalf("%v %q", err, fb.team)
	}
	want := HomeActivity{NeedsMore: 4, RestrictedCount: 3,
		Needs: []HomeNeed{{Kind: "review", PR: 2239, What: "Review PR #2239", URL: "https://github.com/Smana/a/pull/2239", Room: "3kq7x2ma", Repository: "Smana/a", Channel: "C0DOCS", Thread: "1700000000.000100"}},
		Projects: []HomeProject{
			{ID: "k3f7a2qz", Title: "Auth rollout", Repository: "Smana/a", Done: 2, Total: 5, NeedsYou: 1, SpentMicroUSD: 1_500_000, ApprovedMicroUSD: 5_000_000, URL: "https://rooms.test/projects/k3f7a2qz"},
			{ID: "m4g7b3ra", Restricted: true, URL: "https://rooms.test/projects/m4g7b3ra"},
		},
		Rooms: []HomeRoom{{Room: "3kq7x2ma", Repository: "Smana/a", Title: "Fix the docs links", Phase: "AwaitingHuman", URL: "https://rooms.test/r/3kq7x2ma"},
			{Room: "5kq7x2mc", Restricted: true, URL: "https://rooms.test/r/5kq7x2mc"}}}
	got, _ := json.Marshal(act)
	if w, _ := json.Marshal(want); string(got) != string(w) {
		t.Fatalf("activity\n got %s\nwant %s", got, w)
	}

	fb.home = chat.Home{Linked: false}
	if act, err := (BrokerHome{Broker: fb}).HomeActivity(context.Background(), "T01ABC", "U02DEF"); err != nil || !act.Unlinked {
		t.Fatalf("a deactivated person: %+v %v", act, err)
	}
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "dev"}, HomeActivity{Unlinked: true}, nil)
	if err := h.PublishHome(context.Background(), "T01ABC", "U02DEF"); err != nil {
		t.Fatal(err)
	}
	text := pub.text(t)
	if strings.Contains(text, "Linked as") || strings.Contains(text, "Needs you") || !strings.Contains(text, "no active GitHub link") {
		t.Fatalf("the unlinked view: %s", text)
	}
	for _, promise := range []string{"open the page it answers to link it", "will link"} {
		if strings.Contains(text, promise) {
			t.Fatalf("the unlinked view promises linking works (%q): %s", promise, text)
		}
	}
}

// The counts the broker gives win over what the listed items alone would say: needs past the list and
// restricted rooms past the stubs.
func TestHomeUsesTheBrokersCounts(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{Needs: []HomeNeed{{What: "a", Room: "roomaaaa"}}, NeedsMore: 5,
		Rooms: []HomeRoom{{Room: "secretrm", Restricted: true}}, RestrictedCount: 4}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	if !strings.Contains(got, "and 5 more in the Room UI.") || !strings.Contains(got, "4 restricted room(s)") {
		t.Fatalf("%s", got)
	}
}

// Under the Events API a proposal control (here the author's open-confirm) is verified once, by the
// broker, and then acted on: the Confirm card is posted.
func TestEventsProposalControlIsVerifiedOnceThenActed(t *testing.T) {
	rig, plan, ts := proposalAt(t, 1)
	f := newFakeVerify(t)
	eventsTransport(rig, f)
	if st := rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalConfirm, proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
		t.Fatalf("open-confirm: %d", st)
	}
	if n := len(f.calls()); n != 1 {
		t.Fatalf("verified %d times, want once", n)
	}
	confirmCardPost(t, rig)
}

// M1: under the Events API a signed Confirm for an act the channel has turned off is dropped before
// the broker is asked: no broker call, no Slack call. A DM has no channels: entry, so its acts are the
// default, off: a Confirm clicked in a DM is dropped the same way.
func TestSignedActInAChannelWithTheActOffIsDropped(t *testing.T) {
	rig, _ := actsRig(t, "stop")
	eventsTransport(rig, newFakeVerify(t))
	rig.threadMention("U02DEF", "1729.9001", "stop")
	confirm := rig.lastPost()
	id, value := confirmOf(t, confirm)
	rig.app.Channels["C03"] = Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2} // stop turned off since
	click := func(channel, actionTS string) string {
		return formBody(pressPayload(t, func(m map[string]any) {
			m["channel"] = map[string]any{"id": channel}
			m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": channel}
			m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
			m["actions"] = []any{map[string]any{"action_id": id, "value": value, "action_ts": actionTS}}
		}))
	}
	before := slackActivity(rig)
	for ch, at := range map[string]string{"C03": "1729.0701", "D0123ABC": "1729.0702"} {
		if st := rig.postInteraction(click(ch, at)); st != http.StatusOK {
			t.Fatalf("%s: %d", ch, st)
		}
	}
	if n := len(rig.broker.stoppedCalls()); n != 0 {
		t.Fatalf("the broker was asked %d times for an act that is off", n)
	}
	if after := slackActivity(rig); after != before {
		t.Fatalf("%d Slack calls for an act that is off", after-before)
	}
	if n := rig.metrics.count("interactions", "not_enabled"); n != 2 {
		t.Fatalf("interactions/not_enabled = %d: %v", n, rig.metrics.counted("interactions"))
	}
}

// A task filed from a DM is narrated in its DM thread as a channel with no channels: entry is: the
// default notify list, no act buttons.
func TestDMThreadIsNarratedWithTheDefaults(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.threads.put("aaaaaaaa", Thread{Channel: "D0123ABC", TS: "1729.0001", Repository: "Smana/ai-native-ref", Author: "U02DEF", IsDM: true})
	rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa"}`)
	rig.webhook(`{"type":"room.run_started","room":"aaaaaaaa"}`)
	posts := rig.posts()
	if len(posts) != 1 || posts[0].channel != "D0123ABC" || posts[0].thread != "1729.0001" || !strings.Contains(posts[0].text, "Started") {
		t.Fatalf("posts %+v", posts)
	}
}

// Under the Events API a write click is enqueued only with both of Slack's signature headers and a
// timestamp within five minutes of now: anything else is refused at the door, at no broker call and
// no queue slot (the broker would refuse it anyway).
func TestEventsWriteClickNeedsAFreshSignature(t *testing.T) {
	rig := approvalsRig(t)
	eventsTransport(rig, newFakeVerify(t))
	seedCard(t, rig, cardTS, cardApprovalID)
	press := formBody(pressPayload(t, nil))
	for name, c := range map[string]struct {
		at     int64
		signed bool
	}{
		"unsigned":          {rig.now.Unix(), false},
		"six minutes old":   {rig.now.Add(-6 * time.Minute).Unix(), true},
		"six minutes ahead": {rig.now.Add(6 * time.Minute).Unix(), true},
	} {
		if st := rig.postInteractionAs(press, formCT, c.at, c.signed); st != http.StatusUnauthorized {
			t.Fatalf("%s: %d, want 401", name, st)
		}
	}
	if n := len(rig.broker.decided()); n != 0 {
		t.Fatalf("the broker was asked %d times", n)
	}
	if n := rig.metrics.count("interactions", "bad_signature"); n != 3 {
		t.Fatalf("interactions/bad_signature = %d", n)
	}
	if st := rig.postInteractionAs(press, formCT, rig.now.Add(-4*time.Minute).Unix(), true); st != http.StatusOK || len(rig.broker.decided()) != 1 {
		t.Fatalf("a fresh signed click: %d, %d decisions", st, len(rig.broker.decided()))
	}
}

// slackWrites is every post, edit and ephemeral the rig's Slack received.
func slackWrites(rig *appRig) int {
	f := rig.slack
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.posts) + len(f.updates) + len(f.proposalUpdates) + len(f.ephemerals)
}

// I1 (C1): under the Events API a confirm:task click says nothing before the broker has verified it. A
// forged click (the broker refuses its proof), a broker that cannot be asked and a click our own checks
// refuse are all silent; a verified refusal (another member, an expired card) gets its line.
func TestEventsConfirmTaskIsSilentUntilTheBrokerVerifies(t *testing.T) {
	setup := func(t *testing.T) (*appRig, string) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.room = "26zfnuxm"
		eventsTransport(rig, newFakeVerify(t))
		card := openConfirm(t, rig, ts, plan, 1)
		rig.now = slackTime(card.ts).Add(time.Minute)
		return rig, proposalPressOf(t, card.ts, proposalAuthor, chat.ActionConfirmTask, confirmValue(t, card))
	}
	for _, code := range []string{"invalid_signature", "stale_timestamp", "replay_detected", "unavailable"} {
		t.Run("the broker answers "+code, func(t *testing.T) {
			rig, press := setup(t)
			rig.broker.taskResult = &chat.ActionResult{Result: code}
			before := slackWrites(rig)
			if st := rig.interact(press); st != http.StatusOK {
				t.Fatalf("%d", st)
			}
			if after := slackWrites(rig); after != before {
				t.Fatalf("a click the broker did not verify made %d Slack writes", after-before)
			}
			if n := len(rig.broker.filings()); n != 1 {
				t.Fatalf("filings %d", n)
			}
		})
	}
	t.Run("the broker cannot be reached", func(t *testing.T) {
		rig, press := setup(t)
		rig.broker.taskErr = errors.New("broker down")
		before := slackWrites(rig)
		rig.interact(press)
		if after := slackWrites(rig); after != before {
			t.Fatalf("%d Slack writes", after-before)
		}
	})
	// N1: the refusals our own checks find before the broker is asked are silent too, so a forged click
	// aimed at another message or a changed plan whispers nothing to the user it names.
	t.Run("a press on a message that is no Confirm card", func(t *testing.T) {
		rig, press := setup(t)
		press = strings.ReplaceAll(press, `"`+rig.slack.lastCardTS(t)+`"`, `"1729.0002"`) // the proposal itself
		before := slackWrites(rig)
		rig.interact(press)
		if after := slackWrites(rig); after != before || len(rig.broker.filings()) != 0 {
			t.Fatalf("%d Slack writes, %d filings", after-before, len(rig.broker.filings()))
		}
	})
	t.Run("a press on a card whose plan changed", func(t *testing.T) {
		rig, press := setup(t)
		plan := planFixture(t, "slack-one-issue")
		plan.Issues[0].Title += " (revised)"
		p, err := newProposal(plan, intake.Hash(plan), "U02DEF", 2)
		if err != nil {
			t.Fatal(err)
		}
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Proposal v2", Metadata: metaOf(t, proposalEventType, p)})
		before := slackWrites(rig)
		rig.interact(press)
		if after := slackWrites(rig); after != before || len(rig.broker.filings()) != 0 {
			t.Fatalf("%d Slack writes, %d filings", after-before, len(rig.broker.filings()))
		}
	})
	t.Run("a click our checks refuse, from another member, waits for the broker's verified answer", func(t *testing.T) {
		rig, press := setup(t)
		press = strings.Replace(press, `"id":"`+proposalAuthor+`"`, `"id":"U09OTHER"`, 1)
		rig.broker.taskResult = &chat.ActionResult{Result: "not_requester"}
		before := slackWrites(rig)
		rig.interact(press)
		if n := len(rig.broker.filings()); n != 1 {
			t.Fatalf("the broker was not asked: %d", n)
		}
		if e := rig.slack.whispers(); slackWrites(rig) != before+1 || len(e) == 0 || e[len(e)-1].user != "U09OTHER" {
			t.Fatalf("the verified refusal was not said: %+v", e)
		}
	})
}

// lastCardTS is the newest Confirm card's ts.
func (f *fakeSlack) lastCardTS(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.posts) - 1; i >= 0; i-- {
		if _, ok := f.posts[i].meta.taskConfirmPayload(); ok {
			return f.posts[i].ts
		}
	}
	t.Fatal("no Confirm card")
	return ""
}

// I1 (final review): under the Events API a decide or act click the broker answers `unavailable`
// (it could not verify anything) is as silent as a refused proof: no ephemeral, no card edit.
func TestEventsDecideAndActAreSilentWhenTheBrokerCannotVerify(t *testing.T) {
	t.Run("decide", func(t *testing.T) {
		rig := approvalsRig(t)
		eventsTransport(rig, newFakeVerify(t))
		seedCard(t, rig, cardTS, cardApprovalID)
		rig.broker.decideAnswer = "unavailable"
		before := slackWrites(rig)
		if st := rig.postInteraction(formBody(pressPayload(t, nil))); st != http.StatusOK {
			t.Fatalf("%d", st)
		}
		if n := len(rig.broker.decided()); n != 1 {
			t.Fatalf("decisions %d", n)
		}
		if after := slackWrites(rig); after != before {
			t.Fatalf("%d Slack writes", after-before)
		}
	})
	t.Run("stop", func(t *testing.T) {
		rig, _ := actsRig(t, "stop")
		eventsTransport(rig, newFakeVerify(t))
		rig.threadMention("U02DEF", "1729.9001", "stop")
		confirm := rig.lastPost()
		id, value := confirmOf(t, confirm)
		rig.broker.actAnswer = "unavailable"
		before := slackWrites(rig)
		press := formBody(pressPayload(t, func(m map[string]any) {
			m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
			m["actions"] = []any{map[string]any{"action_id": id, "value": value, "action_ts": "1729.0711"}}
		}))
		if st := rig.postInteraction(press); st != http.StatusOK {
			t.Fatalf("%d", st)
		}
		if n := len(rig.broker.stoppedCalls()); n != 1 {
			t.Fatalf("stops %d", n)
		}
		if after := slackWrites(rig); after != before {
			t.Fatalf("%d Slack writes", after-before)
		}
	})
}
