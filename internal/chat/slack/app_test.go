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
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

// ---- the rig ----

// mustJSON marshals v as a Metadata payload, failing the test when it cannot.
func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return raw
}

// metaOf is the metadata the App attaches to a message whose payload is v, tagged eventType.
func metaOf(t *testing.T, eventType string, v any) *Metadata {
	t.Helper()
	return &Metadata{EventType: eventType, EventPayload: mustJSON(t, v)}
}

type post struct {
	ts, channel, thread, text string
	meta                      *Metadata
	blocks                    json.RawMessage
}

// update is one chat.update that carried a proposal's metadata: recorded apart from the card edits,
// so a test can tell "the message was edited" from "the message was made inert".
type update struct {
	channel, ts, text string
	blocks            json.RawMessage
	meta              *Metadata
}

type fakeSlack struct {
	mu                  sync.Mutex
	posts               []post
	updates             []post // chat.update calls, oldest first
	proposalUpdates     []update
	ephemerals          []ephemeral
	msgs                map[string]Message
	failPosts           int // the next n Posts fail
	failEphemerals      int // the next n PostEphemerals fail
	failUpdates         int // the next n Updates fail
	failProposalUpdates int // the next n UpdateProposals fail
	threadErr           error
	msgErr              error
	names               map[string][2]string // user -> handle, display name
	reads               []string             // every conversations.replies the App made: "message" or "thread"
}

type ephemeral struct{ channel, user, thread, text string }

func (f *fakeSlack) PostEphemeral(_ context.Context, channel, user, threadTS, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failEphemerals > 0 {
		f.failEphemerals--
		return errors.New("channel_not_found")
	}
	f.ephemerals = append(f.ephemerals, ephemeral{channel, user, threadTS, text})
	return nil
}

func (f *fakeSlack) UserName(_ context.Context, user string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n, ok := f.names[user]; ok {
		return n[0], n[1], nil
	}
	return "", "", errors.New("missing_scope")
}

// dms is the posts whose channel is the user's id: direct messages from the bot.
func (f *fakeSlack) dms(user string) []post {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []post
	for _, p := range f.posts {
		if p.channel == user {
			out = append(out, p)
		}
	}
	return out
}

func (f *fakeSlack) whispers() []ephemeral {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ephemeral(nil), f.ephemerals...)
}

// updatesMade is every chat.update the App made, oldest first.
func (f *fakeSlack) updatesMade() []post {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]post(nil), f.updates...)
}

func (f *fakeSlack) Post(_ context.Context, channel, threadTS, text string, meta *Metadata) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPosts > 0 {
		f.failPosts--
		return "", errors.New("slack down")
	}
	ts := fmt.Sprintf("1729.%04d", 1000+len(f.posts))
	f.posts = append(f.posts, post{ts: ts, channel: channel, thread: threadTS, text: text, meta: meta})
	f.msgs[ts] = Message{TS: ts, ThreadTS: threadTS, User: "U0BOT", Text: text, Metadata: meta}
	return ts, nil
}

// PostCard records the post with its blocks, so a test can read what a card carried; its ts comes
// from the same counter as Post, so a thread's posts stay ordered.
func (f *fakeSlack) PostCard(_ context.Context, channel, threadTS, text string, blocks json.RawMessage, meta *Metadata) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPosts > 0 {
		f.failPosts--
		return "", errors.New("slack down")
	}
	ts := fmt.Sprintf("1729.%04d", 1000+len(f.posts))
	f.posts = append(f.posts, post{ts: ts, channel: channel, thread: threadTS, text: text, meta: meta, blocks: blocks})
	f.msgs[ts] = Message{TS: ts, ThreadTS: threadTS, User: "U0BOT", Text: text, Metadata: meta}
	return ts, nil
}

// Update replaces the seeded message's text and records the call; Slack itself answers an update it
// cannot make with cant_update_message, which failUpdates stands in for.
func (f *fakeSlack) Update(_ context.Context, channel, ts, text string, blocks json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failUpdates > 0 {
		f.failUpdates--
		return errors.New("cant_update_message")
	}
	f.updates = append(f.updates, post{ts: ts, channel: channel, text: text, blocks: blocks})
	if m, ok := f.msgs[ts]; ok {
		m.Text = text
		f.msgs[ts] = m
	}
	return nil
}

// UpdateProposal records a chat.update that carried a proposal's metadata, and replaces the seeded
// message's metadata with it: the edit keeps the message findable, which is what makes a restart read
// the last plan without parsing a word of the rendered text. failProposalUpdates stands in for
// Slack's refusal of the edit itself (invalid_metadata, cant_update_message, a deleted message).
func (f *fakeSlack) UpdateProposal(_ context.Context, channel, ts, text string, blocks json.RawMessage, meta *Metadata) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failProposalUpdates > 0 {
		f.failProposalUpdates--
		return errors.New("invalid_metadata")
	}
	m, ok := f.msgs[ts]
	if !ok {
		return errors.New("message_not_found")
	}
	f.proposalUpdates = append(f.proposalUpdates, update{channel: channel, ts: ts, text: text, blocks: blocks, meta: meta})
	m.Text, m.Metadata = text, meta
	f.msgs[ts] = m
	return nil
}

// proposalEdits is every chat.update that carried a proposal's metadata, oldest first.
func (f *fakeSlack) proposalEdits() []update {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]update(nil), f.proposalUpdates...)
}

// thread is every message the fake holds, oldest first: what an App that has just restarted reads
// back, without asking the fake for a channel and a thread ts first.
func (f *fakeSlack) thread() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Message, 0, len(f.msgs))
	for _, m := range f.msgs {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

func (f *fakeSlack) Message(_ context.Context, _, ts string) (Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, "message")
	if f.msgErr != nil {
		return Message{}, f.msgErr
	}
	m, ok := f.msgs[ts]
	if !ok {
		return Message{}, errors.New("message_not_found")
	}
	return m, nil
}

// readsMade is every conversations.replies the App made, oldest first: a press must cost one.
func (f *fakeSlack) readsMade() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reads...)
}

func (f *fakeSlack) Thread(_ context.Context, _, threadTS string) ([]Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, "thread")
	if f.threadErr != nil {
		return nil, f.threadErr
	}
	var out []Message
	for _, m := range f.msgs {
		if m.TS == threadTS || m.ThreadTS == threadTS {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out, nil
}

func (f *fakeSlack) seed(m Message) { f.mu.Lock(); f.msgs[m.TS] = m; f.mu.Unlock() }

type stubBroker struct {
	mu        sync.Mutex
	calls     []any
	accepted  []RunCreate
	refused   []RunCreate
	deny      map[string]string
	keys      map[string]bool
	room      string       // run_create's room, "aaaaaaaa" when empty
	sponsor   string       // run_create's sponsor
	runErr    error        // run_create's error, before deny
	replanned *intake.Plan // run_create's plan/v2 for a plan/v1, before deny
	linkErr   error
	links     []string // team/user/name of each slack_link_code
	unlinked  map[string]bool
	decisions []Decision // every Decide call, oldest first
	answers   []string   // every closed code the broker answered, oldest first
	// decideAnswer is what the route answers instead of the recorded decision; fence answers
	// already_decided to every press after the first, as the store does.
	decideAnswer string
	decideErr    error
	fence        bool
	fenced       bool
	// handoffs is every handoff call the App asked for, oldest first; storedPlan is what handoff_check
	// serves; nextPlan (when set) becomes storedPlan on the next Handoff call so pre-reply checks still
	// read the previous revision.
	handoffs      []HandoffRequest
	checks        []handoffCheckCall
	storedPlan    intake.Plan
	nextPlan      *intake.Plan
	degraded      bool
	workflows     []string
	handoffErr    error
	checkErr      error
	handoffAnswer func(HandoffRequest) intake.Plan
	handoffGate   func()
	// coordPlans is every coordination_plan, coordDrafts every coordination_draft (parent id and
	// on_behalf_of), coordResult the planner's answer, coordErr its failure; summary is room_summary's.
	coordPlans  []CoordinationPlanRequest
	coordDrafts []string
	coordResult func(CoordinationPlanRequest) CoordinationPlanResult
	coordErr    error
	summary     *summary.Summary
	// intents is every intent_classify the App asked for, oldest first; intentResult is the answer and
	// intentErr the failure it answers instead.
	intents      []IntentRequest
	intentResult IntentResult
	intentErr    error
	stops        []Act
	retries      []Act
	answeredActs []Answer
	actAnswer    string
	actErr       error
	digest       RoutineDigest
	digestErr    error
}

func (b *stubBroker) RoutineDigest(_ context.Context, _ []string, _ string) (RoutineDigest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.digestErr != nil {
		return RoutineDigest{}, b.digestErr
	}
	return b.digest, nil
}

func (b *stubBroker) Stop(_ context.Context, a Act) (ActResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stops = append(b.stops, a)
	if b.actErr != nil {
		return ActResult{}, b.actErr
	}
	if b.actAnswer != "" {
		return ActResult{Result: b.actAnswer}, nil
	}
	return ActResult{Result: "stopped"}, nil
}

func (b *stubBroker) Retry(_ context.Context, a Act) (ActResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.retries = append(b.retries, a)
	if b.actErr != nil {
		return ActResult{}, b.actErr
	}
	if b.actAnswer != "" {
		return ActResult{Result: b.actAnswer}, nil
	}
	return ActResult{Result: "retried"}, nil
}

func (b *stubBroker) Answer(_ context.Context, a Answer) (ActResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answeredActs = append(b.answeredActs, a)
	if b.actErr != nil {
		return ActResult{}, b.actErr
	}
	if b.actAnswer != "" {
		return ActResult{Result: b.actAnswer}, nil
	}
	return ActResult{Result: "answered_restarted"}, nil
}

func (b *stubBroker) answeredCalls() []Answer {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Answer(nil), b.answeredActs...)
}

func (b *stubBroker) stoppedCalls() []Act {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Act(nil), b.stops...)
}

func (b *stubBroker) retriedCalls() []Act {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Act(nil), b.retries...)
}

func (b *stubBroker) IntentClassify(_ context.Context, in IntentRequest) (IntentResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.intents = append(b.intents, in)
	if b.intentErr != nil {
		return IntentResult{}, b.intentErr
	}
	return b.intentResult, nil
}

func (b *stubBroker) SlackLinkCode(_ context.Context, team, user, handle, name string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.links = append(b.links, team+"/"+user+"/"+handle+"/"+name)
	if b.linkErr != nil {
		return "", b.linkErr
	}
	return "https://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz", nil
}

func (b *stubBroker) SlackUnlink(_ context.Context, team, user string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.linkErr != nil {
		return false, b.linkErr
	}
	key := team + "/" + user
	was := b.unlinked[key]
	b.unlinked[key] = false
	return was, nil
}

func (b *stubBroker) refuse(onBehalfOf, text string) {
	b.mu.Lock()
	b.deny[onBehalfOf] = text
	b.mu.Unlock()
}

func (b *stubBroker) RunCreate(_ context.Context, c RunCreate) (RunResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, c)
	if b.runErr != nil {
		return RunResult{}, b.runErr
	}
	if b.replanned != nil {
		return RunResult{Replanned: b.replanned}, nil
	}
	if text, ok := b.deny[c.OnBehalfOf]; ok {
		b.refused = append(b.refused, c)
		return RunResult{}, Refused(text)
	}
	b.accepted = append(b.accepted, c)
	dup := b.keys[c.Key]
	b.keys[c.Key] = true
	room := b.room
	if room == "" {
		room = "aaaaaaaa"
	}
	return RunResult{Room: room, Issue: 42, Duplicate: dup, Sponsor: b.sponsor}, nil
}

// Decide records every press and answers the closed code the test told it to: a recorded decision by
// default, else the code the route answers (already_decided, not_supported, four_eyes…), or a
// transport error. fence is the store's own single-decision fence (D7): the first press is recorded
// and every later one answers already_decided, which is what makes the concurrent redelivery case
// one decision.
func (b *stubBroker) Decide(_ context.Context, d Decision) (DecisionResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.decisions = append(b.decisions, d)
	switch {
	case b.decideErr != nil:
		return DecisionResult{}, b.decideErr
	case b.fence:
		if b.fenced {
			b.answers = append(b.answers, "already_decided")
			return DecisionResult{Result: "already_decided"}, nil
		}
		b.fenced = true
	case b.decideAnswer != "":
		b.answers = append(b.answers, b.decideAnswer)
		return DecisionResult{Result: b.decideAnswer}, nil
	}
	b.answers = append(b.answers, d.Decision)
	return DecisionResult{Result: d.Decision}, nil
}

type handoffCheckCall struct {
	id         string
	onBehalfOf string
	workflow   *string
}

func (b *stubBroker) setPlan(p intake.Plan, degraded bool, workflows []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.storedPlan = p
	b.nextPlan = nil
	b.degraded = degraded
	b.workflows = workflows
}

func (b *stubBroker) setNextPlan(p intake.Plan, degraded bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := p
	b.nextPlan = &cp
	b.degraded = degraded
}

// Handoff records the request and advances storedPlan when nextPlan or handoffAnswer is set.
func (b *stubBroker) Handoff(_ context.Context, in HandoffRequest) (HandoffResult, error) {
	b.mu.Lock()
	gate, answer := b.handoffGate, b.handoffAnswer
	b.mu.Unlock()
	if gate != nil {
		gate()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, in)
	b.handoffs = append(b.handoffs, in)
	if b.handoffErr != nil {
		return HandoffResult{}, b.handoffErr
	}
	if answer != nil {
		b.storedPlan = answer(in)
	} else if b.nextPlan != nil {
		b.storedPlan = *b.nextPlan
		b.nextPlan = nil
	}
	text := "Repository " + b.storedPlan.Repository
	if b.degraded {
		text = intake.TemplateLabel + "\n" + text
	}
	wf := "default"
	if len(b.storedPlan.Issues) > 0 && b.storedPlan.Issues[0].Profile != "" {
		wf = b.storedPlan.Issues[0].Profile
	} else if len(b.storedPlan.Issues) > 0 && b.storedPlan.Issues[0].Suggestion != nil && b.storedPlan.Issues[0].Suggestion.Profile != "" {
		wf = b.storedPlan.Issues[0].Suggestion.Profile
	}
	var q *HandoffQuestion
	if b.storedPlan.Question != nil {
		q = &HandoffQuestion{Text: b.storedPlan.Question.Text, Recommended: b.storedPlan.Question.Recommended.Answer}
	}
	return HandoffResult{
		ID:       defaultHandoffID,
		Text:     text,
		Question: q,
		Ready:    q == nil && len(b.storedPlan.Gaps) == 0,
		Workflow: wf,
		Budget:   b.storedPlan.Budget.CeilingUSD,
	}, nil
}

func (b *stubBroker) HandoffCheck(_ context.Context, id, onBehalfOf string, workflow *string) (HandoffChecked, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var wfCopy *string
	if workflow != nil {
		v := *workflow
		wfCopy = &v
	}
	b.checks = append(b.checks, handoffCheckCall{id: id, onBehalfOf: onBehalfOf, workflow: wfCopy})
	if b.checkErr != nil {
		return HandoffChecked{}, b.checkErr
	}
	if len(b.storedPlan.Gaps) > 0 { // intake.CheckFinal, as the broker's handoff_check runs it
		return HandoffChecked{}, Refused("unresolved_marker: the plan still has a clarification to answer; " +
			"resolve every gap and remove every marker before filing")
	}
	if workflow != nil && len(b.storedPlan.Issues) > 0 && b.storedPlan.Issues[0].Profile != *workflow {
		next := b.storedPlan
		next.Issues = append([]intake.Issue(nil), b.storedPlan.Issues...)
		next.Issues[0].Profile = *workflow
		next.Issues[0].Body += "\n\n## Decisions\nD1: profile: " + *workflow + ", pinned by the developer"
		b.storedPlan = next
	}
	title := ""
	if len(b.storedPlan.Issues) > 0 {
		title = b.storedPlan.Issues[0].Title
	}
	hash := intake.Hash(b.storedPlan)
	plan := b.storedPlan
	plan.Hash = hash
	return HandoffChecked{
		Plan:       plan,
		Hash:       hash,
		Workflows:  b.workflows,
		Repository: plan.Repository,
		Title:      title,
	}, nil
}

func (b *stubBroker) handoffCalls() []HandoffRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]HandoffRequest(nil), b.handoffs...)
}

func (b *stubBroker) handoffChecks() []handoffCheckCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]handoffCheckCall(nil), b.checks...)
}

// answerWith makes the broker answer every press with code, as the route answers a refusal.
func (b *stubBroker) answerWith(code string) {
	b.mu.Lock()
	b.decideAnswer = code
	b.mu.Unlock()
}

// decideFails makes every press a transport failure: the broker was never reached.
func (b *stubBroker) decideFails(err error) {
	b.mu.Lock()
	b.decideErr = err
	b.mu.Unlock()
}

// fenceDecisions makes the broker answer like the store: one recorded decision, then already_decided.
func (b *stubBroker) fenceDecisions() {
	b.mu.Lock()
	b.fence = true
	b.mu.Unlock()
}

// decideAnswers is every closed code the broker answered, oldest first.
func (b *stubBroker) decideAnswers() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.answers...)
}

// decided is every press the broker was asked to record, oldest first.
func (b *stubBroker) decided() []Decision {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Decision(nil), b.decisions...)
}

func (b *stubBroker) newIssues() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.keys) }
func (b *stubBroker) created() int   { b.mu.Lock(); defer b.mu.Unlock(); return len(b.accepted) }
func (b *stubBroker) runCreates() []RunCreate {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]RunCreate(nil), b.accepted...)
}
func (b *stubBroker) all() []any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]any(nil), b.calls...)
}

type fakeThreads struct {
	mu      sync.Mutex
	m       map[string]Thread
	putFail int // the next n Puts fail
	puts    int
}

func (f *fakeThreads) Put(_ context.Context, room string, t Thread) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts++
	if f.putFail > 0 {
		f.putFail--
		return errors.New("conflict")
	}
	f.m[room] = t
	return nil
}

func (f *fakeThreads) Get(_ context.Context, room string) (Thread, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.m[room]
	return t, ok, nil
}

func (f *fakeThreads) get(room string) (Thread, bool) {
	t, ok, _ := f.Get(context.Background(), room)
	return t, ok
}
func (f *fakeThreads) put(room string, t Thread) { _ = f.Put(context.Background(), room, t) }

type fakeMetrics struct {
	mu sync.Mutex
	n  map[string]int
}

func (m *fakeMetrics) Request(_ context.Context, route, outcome string) {
	m.mu.Lock()
	m.n[route+"/"+outcome]++
	m.mu.Unlock()
}

func (m *fakeMetrics) count(route, outcome string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[route+"/"+outcome]
}

// ProposalUpdate is maku_slack_proposal_updates_total{action}, recorded as its one label reads.
func (m *fakeMetrics) ProposalUpdate(_ context.Context, action string) {
	m.mu.Lock()
	m.n["proposal/"+action]++
	m.mu.Unlock()
}

// ThreadAnswer is maku_slack_thread_answers_total{question}.
func (m *fakeMetrics) ThreadAnswer(_ context.Context, question string) {
	m.mu.Lock()
	m.n["answer/"+question]++
	m.mu.Unlock()
}

// SlackIntent is maku_slack_intents_total{tier, intent, outcome}, recorded as "tier/intent/outcome".
func (m *fakeMetrics) SlackIntent(_ context.Context, tier, intent, outcome string) {
	m.mu.Lock()
	m.n["intent/"+tier+"/"+intent+"/"+outcome]++
	m.mu.Unlock()
}

// counted is every count recorded under route, by the label it was recorded with: what a test reads
// to say "this action and nothing else".
func (m *fakeMetrics) counted(route string) map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for k, v := range m.n {
		if label, ok := strings.CutPrefix(k, route+"/"); ok {
			out[label] = v
		}
	}
	return out
}

type appRig struct {
	t       *testing.T
	app     *App
	slack   *fakeSlack
	broker  *stubBroker
	threads *fakeThreads
	metrics *fakeMetrics
	key     []byte
	now     time.Time
	seq     int
	lastWH  struct {
		body string
		h    http.Header
	}
}

const rigSecret = "slack-signing-secret"

func newAppRig(t *testing.T, ch Channel) *appRig {
	t.Helper()
	r := &appRig{t: t, now: time.Unix(1_790_000_000, 0), key: []byte("0123456789abcdef0123456789abcdef"),
		slack:   &fakeSlack{msgs: map[string]Message{"1729.0001": {TS: "1729.0001", User: "U02DEF", Text: "a human"}}},
		broker:  &stubBroker{deny: map[string]string{}, keys: map[string]bool{}, unlinked: map[string]bool{}},
		threads: &fakeThreads{m: map[string]Thread{}}, metrics: &fakeMetrics{n: map[string]int{}}}
	r.app = &App{Slack: r.slack, Broker: r.broker, Threads: r.threads,
		Verifier:    Verifier{Secret: func() string { return rigSecret }, Now: func() time.Time { return r.now }},
		WebhookKeys: func() ([][]byte, error) { return [][]byte{r.key}, nil },
		TeamID:      "T01ABC", BotUserID: "U0BOT", RoomsURL: "https://rooms.example", Channels: map[string]Channel{"C03": ch},
		Async: func(f func()) { f() }, Now: func() time.Time { return r.now }, Metrics: r.metrics}
	return r
}

func (r *appRig) eventBody(id, event string) string {
	return r.eventBodyTeam("T01ABC", id, event)
}

func (r *appRig) eventBodyTeam(team, id, event string) string {
	return `{"type":"event_callback","team_id":"` + team + `","event_id":"` + id + `","event":` + event + `}`
}

func (r *appRig) postEvents(body string, signed bool) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/slack/events", strings.NewReader(body))
	if signed {
		ts := strconv.FormatInt(r.now.Unix(), 10)
		req.Header.Set("X-Slack-Request-Timestamp", ts)
		req.Header.Set("X-Slack-Signature", slackSign(rigSecret, ts, body))
	}
	w := httptest.NewRecorder()
	r.app.Events().ServeHTTP(w, req)
	return w
}

func (r *appRig) event(event string) {
	r.t.Helper()
	r.seq++
	if st := r.postEvents(r.eventBody("Ev"+strconv.Itoa(r.seq), event), true).Code; st != 200 {
		r.t.Fatalf("events: %d", st)
	}
}

// formBody is the body Slack's interactivity sends: one url-encoded payload field. Shared by the
// events door's second body shape and the tests of it.
func formBody(payload string) string { return url.Values{"payload": {payload}}.Encode() }

// postInteraction posts body to the events door as Slack's interactivity does: form-encoded and
// signed at the rig's clock.
func (r *appRig) postInteraction(body string) int {
	r.t.Helper()
	return r.postInteractionAs(body, formCT, r.now.Unix(), true)
}

// postInteractionAs is postInteraction with the content type, the clock the signature claims and
// whether it carries one at all: the ways a press can be wrong before its body is read.
func (r *appRig) postInteractionAs(body, contentType string, at int64, signed bool) int {
	r.t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/slack/events", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if signed {
		ts := strconv.FormatInt(at, 10)
		req.Header.Set("X-Slack-Request-Timestamp", ts)
		req.Header.Set("X-Slack-Signature", slackSign(rigSecret, ts, body))
	}
	w := httptest.NewRecorder()
	r.app.Events().ServeHTTP(w, req)
	return w.Code
}

// interact is one button press: the payload Slack sends, in the body it sends it in.
func (r *appRig) interact(payload string) int {
	r.t.Helper()
	return r.postInteraction(formBody(payload))
}

// formCT is the content type Slack's button presses carry.
const formCT = "application/x-www-form-urlencoded"

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func (r *appRig) mention(channel, ts, text string) {
	r.t.Helper()
	r.event(`{"type":"app_mention","channel":"` + channel + `","user":"U02DEF","ts":"` + ts + `","text":` + jsonString(text) + `}`)
}

func (r *appRig) react(channel, itemTS, user, reaction string) {
	r.t.Helper()
	r.event(`{"type":"reaction_added","user":"` + user + `","reaction":"` + reaction + `","item":{"type":"message","channel":"` + channel + `","ts":"` + itemTS + `"}}`)
}

func (r *appRig) message(channel, threadTS, user, text string) {
	r.t.Helper()
	r.event(`{"type":"message","channel":"` + channel + `","user":"` + user + `","thread_ts":"` + threadTS + `","ts":"1729.5000","text":` + jsonString(text) + `}`)
}

func (r *appRig) lastPost() post {
	r.t.Helper()
	p := r.posts()
	if len(p) == 0 {
		r.t.Fatal("nothing was posted")
	}
	return p[len(p)-1]
}

func (r *appRig) posts() []post {
	r.slack.mu.Lock()
	defer r.slack.mu.Unlock()
	return append([]post(nil), r.slack.posts...)
}

func (r *appRig) postWebhook(body string, h http.Header) int {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/webhooks/factory", strings.NewReader(body))
	for k, v := range h {
		req.Header[k] = v
	}
	w := httptest.NewRecorder()
	r.app.Webhooks().ServeHTTP(w, req)
	return w.Code
}

func (r *appRig) webhook(body string) {
	r.t.Helper()
	if st := r.webhookStatus(body, "signed"); st != 200 {
		r.t.Fatalf("webhook: %d", st)
	}
}

func (r *appRig) webhookStatus(body, mode string) int {
	r.seq++
	var h http.Header
	if mode == "signed" {
		h = webhook.Sign([][]byte{r.key}, "evt_"+strconv.Itoa(r.seq), r.now, []byte(body))
		r.lastWH.body, r.lastWH.h = body, h
	}
	return r.postWebhook(body, h)
}

func (r *appRig) webhookReplay() int { return r.postWebhook(r.lastWH.body, r.lastWH.h) }

func (r *appRig) eventTeam(team, event string) {
	r.t.Helper()
	r.seq++
	if st := r.postEvents(r.eventBodyTeam(team, "Ev"+strconv.Itoa(r.seq), event), true).Code; st != 200 {
		r.t.Fatalf("events: %d", st)
	}
}

const draftText = "<@U0BOT> Smana/ai-native-ref docs(agents): the link is dead\n## What is wrong\nx\n## What it should be\ny\n## Acceptance check\nz"

// M1: a thread-map failure after run_create must not leave the room unfollowed forever: the next
// ✅ is a duplicate and puts the thread again.
func TestDuplicateReactionPutsTheThread(t *testing.T) {
	rig, _, ts := proposalSeeded(t)
	rig.broker.room = "aaaaaaaa"
	rig.slack.failProposalUpdates, rig.slack.failPosts = 1, 1 // the proposal still reads as one: a second ✅ is a duplicate
	rig.threads.putFail = 1
	rig.react("C03", ts, "U02DEF", "white_check_mark")
	if _, ok := rig.threads.get("aaaaaaaa"); ok {
		t.Fatal("the failed Put left an entry")
	}
	rig.react("C03", ts, "U07GHI", "white_check_mark")
	if th, ok := rig.threads.get("aaaaaaaa"); !ok || th.TS != "1729.0001" {
		t.Fatalf("a duplicate did not restore the thread: %+v", th)
	}
}

// ---- draft editing in the thread ----

func (r *appRig) reply(user, text string) {
	r.t.Helper()
	r.seq++
	r.event(`{"type":"message","channel":"C03","user":"` + user + `","thread_ts":"1729.0001","ts":"1729.9` + strconv.Itoa(100+r.seq) + `","text":` + jsonString(text) + `}`)
}

// ---- a check mark typed as a reply ----

// ---- the ✅ fallback on a proposal ----

// proposalSeeded is a rig serving the fixture's repository and holding one proposal message in a
// thread: the message a ✅ is added to. The room the broker answers is the plan's own example, so a
// line naming it is exact.
func proposalSeeded(t *testing.T) (rig *appRig, plan intake.Plan, ts string) {
	t.Helper()
	rig = newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.broker.room = "26zfnuxm"
	plan = planFixture(t, "slack-one-issue")
	rig.broker.setPlan(plan, false, nil)
	p, err := newProposal(plan, intake.Hash(plan), "U02DEF", 1)
	if err != nil {
		t.Fatalf("newProposal: %v", err)
	}
	ts = "1729.0002"
	rig.slack.seed(Message{TS: ts, ThreadTS: "1729.0001", User: "U0BOT", Text: "Proposal v1 · " + p.Hash,
		Metadata: metaOf(t, proposalEventType, p)})
	return rig, plan, ts
}

// ---- a mention plans, and posts one proposal (CD1, §the Slack journey) ----

// mentionWords is the request every test here sends: a sentence a person would write, with no
// repository, no title and no grammar in it.
const mentionWords = "the install link in the README is dead"

// withProposals is a rig with the proposal flow on and a planner answering this package's fixture.
// The channel serves two repositories, so a candidate set that was the plan's own repository rather
// than the channel's is visible in the call.
func withProposals(t *testing.T) (*appRig, intake.Plan) {
	t.Helper()
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref", "Smana/cloud-native-ref"}, MaxCostUSD: 2})
	plan := planFixture(t, "slack-one-issue")
	rig.broker.setPlan(plan, false, nil)
	return rig, plan
}

// ---- a reply re-plans the one proposal message (CD7, CD14) ----

// proposalThreadTS is the parent's ts in every proposal test: the mention's own message, which is
// what a re-plan reads as the request.
const proposalThreadTS = "1729.0001"

// proposalAt is a rig with the proposal flow on, holding the thread an App that has just restarted
// reads: the mention as the parent and one proposal at rev carrying the fixture's plan. Nothing of
// the thread is in the App's memory, so every assertion below is about the metadata alone (CD20).
func proposalAt(t *testing.T, rev int) (rig *appRig, plan intake.Plan, ts string) {
	t.Helper()
	rig, plan = withProposals(t)
	rig.slack.seed(Message{TS: proposalThreadTS, User: "U02DEF", Text: "<@U0BOT> " + mentionWords})
	p, err := newProposal(plan, intake.Hash(plan), "U02DEF", rev)
	if err != nil {
		t.Fatalf("newProposal: %v", err)
	}
	ts = "1729.0002"
	rig.slack.seed(Message{TS: ts, ThreadTS: proposalThreadTS, User: "U0BOT",
		Text: "Proposal v" + strconv.Itoa(rev) + " · " + p.Hash, Metadata: metaOf(t, proposalEventType, p)})
	return rig, plan, ts
}

// replySaid is a reply the thread really holds: the message is in the fake, as conversations.replies
// returns it, and the event that carries it arrives after, as Slack's does.
func (r *appRig) replySaid(user, ts, text string) {
	r.t.Helper()
	r.slack.seed(Message{TS: ts, ThreadTS: proposalThreadTS, User: user, Text: text})
	r.seq++
	r.event(`{"type":"message","channel":"C03","user":"` + user + `","thread_ts":"` + proposalThreadTS +
		`","ts":"` + ts + `","text":` + jsonString(text) + `}`)
}

// replyEvent is a reply as the events door decodes it: what a worker hands the flow, so a test can
// run two of them at once.
func replyEvent(user, ts, text string) slackEvent {
	return slackEvent{Type: "message", Channel: "C03", User: user, ThreadTS: proposalThreadTS, TS: ts, Text: text}
}

// liveProposals is every message in the fake a person could still confirm: the App's own, its metadata
// decoding as a proposal with the hash holding, and not the inert line a repost leaves behind in the
// message it replaced.
func liveProposals(t *testing.T, f *fakeSlack) []Message {
	t.Helper()
	var out []Message
	for _, m := range f.thread() {
		if m.Metadata == nil || m.Text == proposalReplacedLine {
			continue
		}
		if _, ok := m.Metadata.proposalPayload(); ok {
			out = append(out, m)
		}
	}
	return out
}
