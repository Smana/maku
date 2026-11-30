// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
)

// fakeProvider is the provider the engine posts through: a thread's messages in, every write out.
type fakeProvider struct {
	mu         sync.Mutex
	msgs       []Message
	posts      []Message
	cards      []Card
	ephemerals []string // "<user>: <text>"
	updates    int
	threadErr  error
}

func (p *fakeProvider) Name() string { return "slack" }
func (p *fakeProvider) PostMessage(_ context.Context, _ ThreadRef, m Message) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.posts = append(p.posts, m)
	return "1764419000.000900", nil
}
func (p *fakeProvider) UpdateMessage(context.Context, ThreadRef, string, Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.updates++
	return nil
}
func (p *fakeProvider) PostEphemeral(_ context.Context, _ ThreadRef, user, text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ephemerals = append(p.ephemerals, user+": "+text)
	return nil
}
func (p *fakeProvider) PostCard(_ context.Context, ref ThreadRef, c Card) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cards = append(p.cards, c)
	id := "1764419000.00" + string(rune('1'+len(p.cards)))
	p.msgs = append(p.msgs, Message{ID: id, Thread: ref.Thread, User: "U0BOT", Bot: true, Text: c.Text, Meta: c.Meta})
	return id, nil
}
func (p *fakeProvider) PinMessage(context.Context, ThreadRef, string) error { return nil }
func (p *fakeProvider) Message(_ context.Context, _ ThreadRef, id string) (Message, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.msgs {
		if m.ID == id {
			return m, nil
		}
	}
	return Message{}, errNoMessage
}
func (p *fakeProvider) ThreadMessages(context.Context, ThreadRef) ([]Message, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.threadErr != nil {
		return nil, p.threadErr
	}
	return slices.Clone(p.msgs), nil
}
func (p *fakeProvider) UserName(context.Context, string) (string, string, error) { return "", "", nil }
func (p *fakeProvider) Run(context.Context, func(context.Context, IncomingEvent)) error {
	return nil
}

// fakeProposalBroker plans one fixture plan, lists repos, and files like the broker: it writes the
// thread row of the rooms it binds (bound: all of them, or only the first, as a broker before v5 §4.6).
type fakeProposalBroker struct {
	mu        sync.Mutex
	repos     Repos
	plan      intake.Plan
	ceiling   float64 // the workflow ceiling handoff_check answers
	handoffs  []HandoffRequest
	filings   []ActionRequest
	result    ActionResult
	threads   *memRooms
	bindFirst bool // only the first room is bound, as before the broker bound every room
}

func (b *fakeProposalBroker) Handoff(_ context.Context, in HandoffRequest) (HandoffResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handoffs = append(b.handoffs, in)
	return HandoffResult{ID: "abcdefghijklmnopqrstuvwxyz", Ready: true}, nil
}

func (b *fakeProposalBroker) HandoffCheck(context.Context, string, string, *string) (HandoffChecked, error) {
	c := HandoffChecked{Plan: b.plan, Hash: intake.Hash(b.plan), Repository: b.plan.Repository}
	if b.ceiling > 0 {
		c.DefaultChoice = &WorkflowChoice{Name: "standard", CeilingUSD: b.ceiling}
	}
	return c, nil
}

func (b *fakeProposalBroker) Verify(context.Context, RawProof) (string, error) { return "T0TEAM", nil }

func (b *fakeProposalBroker) Repos(context.Context, string) (Repos, error) { return b.repos, nil }

func (b *fakeProposalBroker) FileTask(_ context.Context, r ActionRequest) (ActionResult, error) {
	b.mu.Lock()
	b.filings = append(b.filings, r)
	res := b.result
	b.mu.Unlock()
	rooms := []string{res.Room}
	for _, it := range res.Issues {
		if it.Room != res.Room {
			rooms = append(rooms, it.Room)
		}
	}
	if b.bindFirst {
		rooms = rooms[:1]
	}
	for _, room := range rooms { // the broker's own write, from the verified thread and user
		_ = b.threads.put(Thread{Channel: "D0CHAT", Thread: "1764419000.000100", Room: room,
			Repository: b.plan.Repository, Author: "U02DEF", Filer: "U02DEF", IsDM: true})
	}
	return res, nil
}

// memRooms is the thread store as rows by room, counting the adapter's own Puts.
type memRooms struct {
	mu   sync.Mutex
	rows map[string]Thread
	puts []Thread
}

func (m *memRooms) put(t Thread) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]Thread{}
	}
	m.rows[t.Room] = t
	return nil
}

func (m *memRooms) Put(_ context.Context, t Thread) error {
	m.mu.Lock()
	m.puts = append(m.puts, t)
	m.mu.Unlock()
	return m.put(t)
}

func (m *memRooms) ByRoom(_ context.Context, room string) (Thread, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.rows[room]
	return t, ok, nil
}

var errNoMessage = errors.New("no such message")

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func proposalPlan(t *testing.T, name string) intake.Plan {
	t.Helper()
	var p intake.Plan
	if err := json.Unmarshal(readFixture(t, "../intake/testdata/plan/"+name+".json"), &p); err != nil {
		t.Fatal(err)
	}
	p.Alternatives = nil
	return p
}

var proposalAt = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func newEngine(t *testing.T, b *fakeProposalBroker, transport string) (*Proposals, *fakeProvider, *memRooms) {
	t.Helper()
	pr := &fakeProvider{}
	rooms := &memRooms{}
	b.threads = rooms
	return &Proposals{Provider: pr, Broker: b, Threads: rooms, Workspace: "T0TEAM", BotUser: "U0BOT",
		Transport: transport, RoomsURL: "https://rooms.example", Now: func() time.Time { return proposalAt }}, pr, rooms
}

func dmMention(user, text string) IncomingEvent {
	return IncomingEvent{Kind: EventMention, Ref: ThreadRef{Workspace: "T0TEAM", Channel: "D0CHAT", Thread: "1764419000.000100"},
		Actor: Actor{Workspace: "T0TEAM", User: user}, MessageID: "1764419000.000100", Text: text}
}

func eligibleRepo(name string, maxCost float64) Repo {
	return Repo{Repository: name, Eligible: true, MaxCostUSD: maxCost}
}

// Bug #4: a mention in someone else's open proposal thread never touches that proposal; the
// mentioner alone is told to start their own.
func TestProposal_IgnoresNonAuthorMention(t *testing.T) {
	b := &fakeProposalBroker{repos: Repos{Linked: true, Repositories: []Repo{eligibleRepo("Smana/ai-native-ref", 3)}},
		plan: proposalPlan(t, "slack-one-issue")}
	e, pr, _ := newEngine(t, b, TransportSocket)
	if got := e.Mention(t.Context(), dmMention("U02DEF", "the install link is dead"), nil); got != "proposed" {
		t.Fatalf("author's mention: %q", got)
	}
	open, ok := OpenProposal(pr.msgs, "U0BOT")
	if !ok || open.Author != "U02DEF" {
		t.Fatalf("open proposal = %+v %v", open, ok)
	}

	if got := e.Mention(t.Context(), dmMention("U07OTHER", "make it about the quickstart"), nil); got != "not_author" {
		t.Fatalf("another user's mention: %q, want not_author", got)
	}
	after, _ := OpenProposal(pr.msgs, "U0BOT")
	if after != open || len(b.handoffs) != 1 || len(pr.cards) != 1 || pr.updates != 0 {
		t.Fatalf("the proposal moved: %+v → %+v, %d plans, %d cards, %d updates", open, after, len(b.handoffs), len(pr.cards), pr.updates)
	}
	if len(pr.ephemerals) != 1 || !strings.HasPrefix(pr.ephemerals[0], "U07OTHER: ") || !strings.Contains(pr.ephemerals[0], "your own") {
		t.Fatalf("ephemerals = %q", pr.ephemerals)
	}
	// The check fails closed: a reply-mention in a thread that cannot be read plans nothing.
	pr.threadErr = errNoMessage
	inThread := dmMention("U07OTHER", "make it about the quickstart")
	inThread.MessageID = "1764419000.000700"
	if got := e.Mention(t.Context(), inThread, nil); got != "error" || len(b.handoffs) != 1 {
		t.Fatalf("an unreadable thread: %q, %d plans", got, len(b.handoffs))
	}
}

// A DM has no channel binding: one eligible repository is the plan's, with no repository question,
// under the DM ceiling min(workflow ceiling, principal maxCostUSD).
func TestProposal_DM_SingleEligibleRepo(t *testing.T) {
	b := &fakeProposalBroker{repos: Repos{Linked: true, Repositories: []Repo{eligibleRepo("Smana/ai-native-ref", 3)}},
		plan: proposalPlan(t, "slack-one-issue"), ceiling: 2}
	e, pr, _ := newEngine(t, b, TransportSocket)
	if got := e.Mention(t.Context(), dmMention("U02DEF", "the install link is dead"), nil); got != "proposed" {
		t.Fatalf("Mention: %q", got)
	}
	if len(b.handoffs) != 1 || !slices.Equal(b.handoffs[0].Candidates, []string{"Smana/ai-native-ref"}) || b.handoffs[0].CeilingUSD != 3 ||
		b.handoffs[0].OnBehalfOf != "chat:slack:T0TEAM/U02DEF" {
		t.Fatalf("handoff = %+v", b.handoffs)
	}
	if len(pr.cards) != 1 || len(pr.posts) != 0 {
		t.Fatalf("cards %d posts %v: want one card and no question", len(pr.cards), pr.posts)
	}
	c := pr.cards[0]
	if len(c.Buttons) != 2 || c.Buttons[0].ActionID != ActionConfirmTask || c.Buttons[1].ActionID != ActionProposalCancel {
		t.Fatalf("buttons = %+v, want Confirm and Cancel", c.Buttons)
	}
	if !strings.Contains(c.Text, "$2.00") { // min(workflow 2, principal 3)
		t.Fatalf("the card does not show the DM ceiling: %q", c.Text)
	}
	if got := MaxCost(2, 3); got != 2 {
		t.Fatalf("MaxCost(2, 3) = %v", got)
	}
	if got := MaxCost(0, 3); got != 3 {
		t.Fatalf("MaxCost(0, 3) = %v: an unset cap is no cap", got)
	}
}

// Three eligible repositories are one question with a button each; a private repository the chat
// lock refuses is one sentence pointing at the Room UI.
func TestProposal_DM_MultipleEligibleRepos(t *testing.T) {
	b := &fakeProposalBroker{repos: Repos{Linked: true, Repositories: []Repo{
		eligibleRepo("Smana/a", 3), eligibleRepo("Smana/b", 3), eligibleRepo("Smana/c", 3),
		{Repository: "Smana/secret", Private: true, Reason: ReasonPrivateDisabled},
	}}, plan: proposalPlan(t, "slack-one-issue")}
	e, pr, _ := newEngine(t, b, TransportSocket)
	if got := e.Mention(t.Context(), dmMention("U02DEF", "the install link is dead"), nil); got != "choose" {
		t.Fatalf("Mention: %q, want choose", got)
	}
	if len(b.handoffs) != 0 || len(pr.cards) != 1 {
		t.Fatalf("planned %d times, %d cards: the question comes first", len(b.handoffs), len(pr.cards))
	}
	c := pr.cards[0]
	var names []string
	for _, btn := range c.Buttons {
		if btn.ActionID != ActionProposalRepo {
			t.Fatalf("button %+v", btn)
		}
		names = append(names, btn.Value)
	}
	if !slices.Equal(names, []string{"Smana/a", "Smana/b", "Smana/c"}) {
		t.Fatalf("choices = %v", names)
	}
	if !strings.Contains(c.Text, "Smana/secret") || !strings.Contains(c.Text, "https://rooms.example") ||
		strings.Count(c.Text, "\n") > 3 {
		t.Fatalf("the locked repository is not explained concisely: %q", c.Text)
	}

	// The author picks one: the plan is made for it alone.
	pr.msgs = append([]Message{{ID: "1764419000.000100", User: "U02DEF", Text: "the install link is dead"}}, pr.msgs...)
	click := IncomingEvent{Kind: EventAction, Ref: dmMention("", "").Ref, Actor: Actor{Workspace: "T0TEAM", User: "U02DEF"},
		Action: &ActionClick{ActionID: ActionProposalRepo, Value: "Smana/b", MessageID: pr.msgs[1].ID, MessageAt: proposalAt}}
	if got := e.Click(t.Context(), click); got != "proposed" {
		t.Fatalf("repo click: %q", got)
	}
	if len(b.handoffs) != 1 || !slices.Equal(b.handoffs[0].Candidates, []string{"Smana/b"}) || b.handoffs[0].Text != "the install link is dead" {
		t.Fatalf("handoff = %+v", b.handoffs)
	}
	// Somebody else's pick changes nothing.
	click.Actor.User = "U07OTHER"
	if got := e.Click(t.Context(), click); got != "not_author" || len(b.handoffs) != 1 {
		t.Fatalf("another user's pick: %q, %d plans", got, len(b.handoffs))
	}
}

// The Confirm binds the handoff and the hash, shows <repository>: <title>, and files through
// /api/chat/tasks on both transports: the broker writes the thread row, the adapter puts none.
func TestProposal_ConfirmBindsHandoffIDAndPlanHash(t *testing.T) {
	for _, transport := range []string{TransportSocket, TransportEvents} {
		t.Run(transport, func(t *testing.T) {
			plan := proposalPlan(t, "slack-one-issue")
			b := &fakeProposalBroker{repos: Repos{Linked: true, Repositories: []Repo{eligibleRepo(plan.Repository, 3)}}, plan: plan,
				result: ActionResult{Result: "filed", Task: "aaaaaaaa", Room: "aaaaaaaa", Issue: 42, URL: "https://rooms.example/r/aaaaaaaa"}}
			e, pr, rooms := newEngine(t, b, transport)
			if got := e.Mention(t.Context(), dmMention("U02DEF", "the install link is dead"), nil); got != "proposed" {
				t.Fatalf("Mention: %q", got)
			}
			c := pr.cards[0]
			line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
			if c.BoundText != line {
				t.Fatalf("maku_text = %q, want %q", c.BoundText, line)
			}
			var v ConfirmPayload
			if err := json.Unmarshal([]byte(c.Buttons[0].Value), &v); err != nil {
				t.Fatal(err)
			}
			if v.Handoff != "abcdefghijklmnopqrstuvwxyz" || v.PlanHash != intake.Hash(plan) || v.By != "U02DEF" ||
				v.TH != intent.ConfirmHash(line) || v.Room != "" {
				t.Fatalf("value = %+v", v)
			}

			click := IncomingEvent{Kind: EventAction, Transport: transport, Ref: dmMention("", "").Ref,
				Actor:  Actor{Workspace: "T0TEAM", User: "U02DEF"},
				Action: &ActionClick{ActionID: ActionConfirmTask, Value: c.Buttons[0].Value, MessageID: pr.msgs[0].ID, MessageAt: proposalAt, BoundText: line}}
			if transport == TransportEvents {
				click.Proof = &RawProof{Headers: map[string]string{"X-Slack-Signature": "v0=x"}, Body: []byte("payload=…")}
			}
			if got := e.Click(t.Context(), click); got != "filed" {
				t.Fatalf("Confirm: %q", got)
			}
			if len(b.filings) != 1 {
				t.Fatalf("filings = %+v", b.filings)
			}
			f := b.filings[0]
			if f.Action != ActionConfirmTask || f.Handoff != v.Handoff || f.PlanHash != v.PlanHash || f.Room != "" || f.Transport != transport {
				t.Fatalf("filing = %+v", f)
			}
			if transport == TransportEvents && (f.Proof == nil || f.User != "") {
				t.Fatalf("events filing carries the proof only: %+v", f)
			}
			if transport == TransportSocket && (f.User != "U02DEF" || f.Channel != "D0CHAT" || f.Value != c.Buttons[0].Value) {
				t.Fatalf("socket filing carries the identity envelope: %+v", f)
			}
			if len(rooms.puts) != 0 {
				t.Fatalf("the adapter rewrote the broker's row: %+v", rooms.puts)
			}

			// Another user's click on the same card is answered and files nothing.
			click.Actor.User = "U07OTHER"
			if got := e.Click(t.Context(), click); got != "not_requester" || len(b.filings) != 1 {
				t.Fatalf("another user's Confirm: %q, %d filings", got, len(b.filings))
			}
		})
	}
}

// Bug #8b: a three-issue whole plan leaves all three rooms followed in the thread, each with the
// author and the filer, even from a broker that bound only the first.
func TestProposal_WholePlansStampsAuthorOnSecondaryRooms(t *testing.T) {
	plan := proposalPlan(t, "three")
	b := &fakeProposalBroker{repos: Repos{Linked: true, Repositories: []Repo{eligibleRepo(plan.Repository, 3)}}, plan: plan, bindFirst: true,
		result: ActionResult{Result: "filed", Task: "aaaaaaaa", Room: "aaaaaaaa", Issue: 41, Issues: []FiledIssue{
			{Room: "aaaaaaaa", Issue: 41}, {Room: "bbbbbbbb", Issue: 42}, {Room: "cccccccc", Issue: 43}}}}
	e, pr, rooms := newEngine(t, b, TransportSocket)
	if got := e.Mention(t.Context(), dmMention("U02DEF", "fix the docs"), nil); got != "proposed" {
		t.Fatalf("Mention: %q", got)
	}
	c := pr.cards[0]
	click := IncomingEvent{Kind: EventAction, Transport: TransportSocket, Ref: dmMention("", "").Ref,
		Actor:  Actor{Workspace: "T0TEAM", User: "U02DEF"},
		Action: &ActionClick{ActionID: ActionConfirmTask, Value: c.Buttons[0].Value, MessageID: pr.msgs[0].ID, MessageAt: proposalAt, BoundText: c.BoundText}}
	if got := e.Click(t.Context(), click); got != "filed" {
		t.Fatalf("Confirm: %q", got)
	}
	for _, room := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"} {
		row, ok, _ := rooms.ByRoom(t.Context(), room)
		if !ok || row.Author != "U02DEF" || row.Filer != "U02DEF" || row.Channel != "D0CHAT" || row.Thread != "1764419000.000100" {
			t.Fatalf("room %s row = %+v %v", room, row, ok)
		}
	}
	if len(rooms.puts) != 2 { // only the rooms the broker did not bind
		t.Fatalf("puts = %+v", rooms.puts)
	}
	if len(pr.posts) != 1 || !strings.Contains(pr.posts[0].Text, "#43") {
		t.Fatalf("filed line = %+v", pr.posts)
	}
}
