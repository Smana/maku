// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/chat"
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
	user                      string // non-empty for PostDMBlocks: target Slack user id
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

type openedView struct {
	triggerID string
	view      any
}

type fakeSlack struct {
	mu                  sync.Mutex
	posts               []post
	updates             []post // chat.update calls, oldest first
	proposalUpdates     []update
	ephemerals          []ephemeral
	views               []openedView
	msgs                map[string]Message
	failPosts           int // the next n Posts fail
	failEphemerals      int // the next n PostEphemerals fail
	failUpdates         int // the next n Updates fail
	failProposalUpdates int // the next n UpdateProposals fail
	failOpenViews       int // the next n OpenViews fail
	threadErr           error
	msgErr              error
	updateErr           error
	names               map[string][2]string // user -> handle, display name
	dmChannels          map[string]string    // user -> DM channel id (optional override for PostDMBlocks)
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

func (f *fakeSlack) OpenView(_ context.Context, triggerID string, view any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOpenViews > 0 {
		f.failOpenViews--
		return errors.New("expired_trigger_id")
	}
	f.views = append(f.views, openedView{triggerID: triggerID, view: view})
	return nil
}

func (f *fakeSlack) openedViews() []openedView {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]openedView(nil), f.views...)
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

// PostDMBlocks records a 1:1 DM root card and returns the DM channel id and message ts.
func (f *fakeSlack) PostDMBlocks(_ context.Context, userID, text string, blocks json.RawMessage, meta *Metadata) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPosts > 0 {
		f.failPosts--
		return "", "", errors.New("slack down")
	}
	dmCh := f.dmChannels[userID]
	if dmCh == "" {
		if strings.HasPrefix(userID, "U") {
			dmCh = "D" + userID[1:]
		} else {
			dmCh = "D" + userID
		}
	}
	ts := fmt.Sprintf("1729.%04d", 1000+len(f.posts))
	f.posts = append(f.posts, post{ts: ts, channel: dmCh, user: userID, text: text, meta: meta, blocks: blocks})
	f.msgs[ts] = Message{TS: ts, User: "U0BOT", Text: text, Metadata: meta}
	return dmCh, ts, nil
}

// Update replaces the seeded message's text and records the call; Slack itself answers an update it
// cannot make with cant_update_message, which failUpdates stands in for.
func (f *fakeSlack) Update(_ context.Context, channel, ts, text string, blocks json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		err := f.updateErr
		f.updateErr = nil
		return err
	}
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
	deny      map[string]string
	keys      map[string]bool
	room      string // the filing's room, "aaaaaaaa" when empty
	linkErr   error
	links     []string // team/user/name of each slack_link_code
	unlinked  map[string]bool
	decisions []chat.ActionRequest // every Decide call, oldest first
	answers   []string             // every closed code the broker answered, oldest first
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
	outcomeChecks []string
	storedPlan    intake.Plan
	nextPlan      *intake.Plan
	degraded      bool
	workflows     []string
	wholePlans    bool
	activeChoice  *chat.WorkflowChoice
	defaultChoice *chat.WorkflowChoice
	handoffErr    error
	checkErr      error
	handoffAnswer func(HandoffRequest) intake.Plan
	handoffGate   func()
	// summary is room_summary's.
	summary *summary.Summary
	// intents is every intent_classify the App asked for, oldest first; intentResult is the answer and
	// intentErr the failure it answers instead.
	intents      []IntentRequest
	intentResult IntentResult
	intentErr    error
	stops        []chat.ActionRequest
	retries      []chat.ActionRequest
	answeredActs []chat.ActionRequest
	// plans, splits, steers and amends are the loop's acts (Phase 3), oldest first; amendMirror is
	// the mirror an amendment answers beside actAnswer.
	plans, splits, steers, amends []chat.ActionRequest
	steerSeq                      int64
	amendMirror                   string
	actAnswer                     string
	actErr                        error
	// tasks is every FileTask, oldest first; taskResult is the answer ({"result":"filed"} with the
	// stub's room when unset) and taskErr the failure it answers instead.
	tasks      []chat.ActionRequest
	taskResult *chat.ActionResult
	taskErr    error
	// verified is every Verify, oldest first; verifyErr the refusal it answers instead of TeamID.
	verified      []chat.RawProof
	verifyErr     error
	verifyHook    func(ctx context.Context)
	digest        RoutineDigest
	digestErr     error
	adviceDM      map[string]chat.RoomAdvice // key: room|user
	adviceDMErr   error
	adviceClaims  []string // room|user, each ClaimAdviceDM
	adviceStops   []string // user, each StopAdvice
	adviceStopErr error
	adviceAnswers []adviceAnswerCall
	adviceAnswer  chat.RoomAdvice
	adviceAnsErr  error
	adviceTips    []adviceTipCall
	adviceTipErr  error
	suggestions   map[string]bool  // repo: it has one open
	suggestionErr map[string]error // repo
}

type adviceAnswerCall struct {
	room, user, answer string
}

type adviceTipCall struct {
	user string
	act  chat.AdviceTipAction
}

func (b *stubBroker) ClaimAdviceDM(_ context.Context, room, user string) (chat.RoomAdvice, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.adviceClaims = append(b.adviceClaims, room+"|"+user)
	return b.adviceDM[room+"|"+user], b.adviceDMErr
}

func (b *stubBroker) StopAdvice(_ context.Context, user string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.adviceStops = append(b.adviceStops, user)
	return b.adviceStopErr
}

func (b *stubBroker) AnswerRoomAdvice(_ context.Context, room, user, answer string) (chat.RoomAdvice, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.adviceAnswers = append(b.adviceAnswers, adviceAnswerCall{room: room, user: user, answer: answer})
	if b.adviceAnsErr != nil {
		return chat.RoomAdvice{}, b.adviceAnsErr
	}
	res := b.adviceAnswer
	if res.Answer == "" {
		res.Answer = answer
	}
	return res, nil
}

func (b *stubBroker) ActOnAdviceTip(_ context.Context, user string, act chat.AdviceTipAction) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.adviceTips = append(b.adviceTips, adviceTipCall{user: user, act: act})
	return b.adviceTipErr
}

func (b *stubBroker) OpenSuggestions(_ context.Context, repository string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.suggestions[repository], b.suggestionErr[repository]
}

func (b *stubBroker) RoutineDigest(_ context.Context, _ []string, _ string) (RoutineDigest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.digestErr != nil {
		return RoutineDigest{}, b.digestErr
	}
	return b.digest, nil
}

func (b *stubBroker) act(calls *[]chat.ActionRequest, r chat.ActionRequest, ok string) (chat.ActionResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	*calls = append(*calls, r)
	if b.actErr != nil {
		return chat.ActionResult{}, b.actErr
	}
	if b.actAnswer != "" {
		return chat.ActionResult{Result: b.actAnswer, Status: http.StatusOK}, nil
	}
	return chat.ActionResult{Result: ok, Status: http.StatusOK}, nil
}

func (b *stubBroker) Stop(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	return b.act(&b.stops, r, "stopped")
}

func (b *stubBroker) Retry(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	return b.act(&b.retries, r, "retried")
}

func (b *stubBroker) Answer(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	return b.act(&b.answeredActs, r, "answered_restarted")
}

func (b *stubBroker) Plan(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	return b.act(&b.plans, r, "plan_approved")
}

func (b *stubBroker) Split(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	return b.act(&b.splits, r, "split_accepted")
}

func (b *stubBroker) Steer(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	def := "queued"
	switch r.Action {
	case chat.ActionConfirmSteerEdit:
		def = "edited"
	case chat.ActionConfirmSteerWithdraw:
		def = "withdrawn"
	}
	res, err := b.act(&b.steers, r, def)
	b.mu.Lock()
	res.Seq = b.steerSeq
	b.mu.Unlock()
	return res, err
}

func (b *stubBroker) Amend(_ context.Context, r chat.ActionRequest) (chat.AmendResult, error) {
	res, err := b.act(&b.amends, r, "amended")
	b.mu.Lock()
	defer b.mu.Unlock()
	return chat.AmendResult{ActionResult: res, Mirror: b.amendMirror}, err
}

// loopCalls is a copy of the loop acts recorded in *calls.
func (b *stubBroker) loopCalls(calls *[]chat.ActionRequest) []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(*calls)
}

func (b *stubBroker) FileTask(_ context.Context, r chat.ActionRequest) (chat.ActionResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tasks = append(b.tasks, r)
	switch {
	case b.taskErr != nil:
		return chat.ActionResult{}, b.taskErr
	case b.taskResult != nil:
		return *b.taskResult, nil
	}
	room := b.room
	if room == "" {
		room = "aaaaaaaa"
	}
	return chat.ActionResult{Result: "filed", Status: http.StatusOK, Task: "t-" + room, Room: room, Issue: 42,
		URL: "https://rooms.example/r/" + room}, nil
}

func (b *stubBroker) Verify(ctx context.Context, p chat.RawProof) (string, error) {
	b.mu.Lock()
	hook := b.verifyHook
	b.verified = append(b.verified, p)
	err := b.verifyErr
	b.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	if err != nil {
		return "", err
	}
	return "T01ABC", nil
}

func (b *stubBroker) answeredCalls() []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.answeredActs)
}

func (b *stubBroker) stoppedCalls() []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.stops)
}

func (b *stubBroker) retriedCalls() []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.retries)
}

// The fakes are the App's own interfaces; T2 and T6 drive FileTask and Repos through them.
var (
	_ BrokerAPI = (*stubBroker)(nil)
	_ ReposAPI  = (*stubRepos)(nil)
)

// stubRepos is the App's /api/chat/repos reader: repos per user, err instead when set.
type stubRepos struct {
	mu    sync.Mutex
	repos map[string]chat.Repos
	asked []string
	err   error
}

func (r *stubRepos) Repos(_ context.Context, user string) (chat.Repos, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, user)
	if r.err != nil {
		return chat.Repos{}, r.err
	}
	return r.repos[user], nil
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

// Decide records every press and answers the closed code the test told it to: a recorded decision by
// default, else the code the route answers (already_decided, not_supported, four_eyes…), or a
// transport error. fence is the store's own single-decision fence (D7): the first press is recorded
// and every later one answers already_decided, which is what makes the concurrent redelivery case
// one decision.
func (b *stubBroker) Decide(_ context.Context, d chat.ActionRequest) (chat.ActionResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.decisions = append(b.decisions, d)
	switch {
	case b.decideErr != nil:
		return chat.ActionResult{}, b.decideErr
	case b.fence:
		if b.fenced {
			b.answers = append(b.answers, "already_decided")
			return chat.ActionResult{Result: "already_decided", Status: http.StatusOK}, nil
		}
		b.fenced = true
	case b.decideAnswer != "":
		b.answers = append(b.answers, b.decideAnswer)
		return chat.ActionResult{Result: b.decideAnswer, Status: http.StatusOK}, nil
	}
	code := codeDenied
	if d.Action == chat.ActionDecideApprove {
		code = codeApproved
	}
	b.answers = append(b.answers, code)
	return chat.ActionResult{Result: code, Status: http.StatusOK}, nil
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
		Plan:          plan,
		Hash:          hash,
		Workflows:     b.workflows,
		DefaultChoice: b.defaultChoice,
		ActiveChoice:  b.activeChoice,
		Repository:    plan.Repository,
		Title:         title,
		WholePlans:    b.wholePlans,
	}, nil
}

func (b *stubBroker) HandoffCheckOutcome(_ context.Context, id, _ string, outcome string) (HandoffChecked, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.outcomeChecks = append(b.outcomeChecks, id+":"+outcome)
	if b.checkErr != nil {
		return HandoffChecked{}, b.checkErr
	}
	if len(b.storedPlan.Issues) > 0 && b.storedPlan.Issues[0].Outcome != outcome {
		next := b.storedPlan
		next.Issues = append([]intake.Issue(nil), b.storedPlan.Issues...)
		next.Issues[0].Outcome = outcome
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
		Plan:          plan,
		Hash:          hash,
		Workflows:     b.workflows,
		DefaultChoice: b.defaultChoice,
		ActiveChoice:  b.activeChoice,
		Repository:    plan.Repository,
		Title:         title,
		WholePlans:    b.wholePlans,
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
func (b *stubBroker) decided() []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.decisions)
}

func (b *stubBroker) newIssues() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.keys) }

// filings is every confirm:task the broker was asked to file, oldest first.
func (b *stubBroker) filings() []chat.ActionRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.tasks)
}
func (b *stubBroker) all() []any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]any(nil), b.calls...)
}

// fakeThreads is the broker's thread store as the App sees it: Put writes the binding only (a row read
// back keeps its end line and done mention), Patch the per-room state; put, the test's own seed, writes
// a whole row.
type fakeThreads struct {
	mu      sync.Mutex
	m       map[string]Thread
	putFail int   // the next n Puts fail
	putErr  error // the error a failing Put answers; nil is a conflict
	puts    int
	patches int
	// patchFail is how many Patches fail next.
	patchFail int
}

func (f *fakeThreads) Put(_ context.Context, room string, t Thread) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts++
	if f.putFail > 0 {
		f.putFail--
		if f.putErr != nil {
			return f.putErr
		}
		return errors.New("conflict")
	}
	old := f.m[room]
	t.EndTS, t.DoneMentioned, t.IsDM = old.EndTS, old.DoneMentioned, old.IsDM
	f.m[room] = t
	return nil
}

func (f *fakeThreads) Get(_ context.Context, room string) (Thread, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.m[room]
	return t, ok, nil
}

func (f *fakeThreads) Patch(_ context.Context, room string, p chat.ThreadPatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patches++
	if f.patchFail > 0 {
		f.patchFail--
		return errors.New("broker unavailable")
	}
	t, ok := f.m[room]
	if !ok {
		return errNoBinding
	}
	if p.EndMessage != nil {
		t.EndTS = *p.EndMessage
	}
	if p.DoneMentioned != nil {
		t.DoneMentioned = *p.DoneMentioned
	}
	if p.RootMessageID != nil {
		t.RootMessageID = *p.RootMessageID
	}
	if p.ProjectID != nil {
		t.ProjectID = *p.ProjectID
	}
	f.m[room] = t
	return nil
}

func (f *fakeThreads) get(room string) (Thread, bool) {
	t, ok, _ := f.Get(context.Background(), room)
	return t, ok
}

func (f *fakeThreads) put(room string, t Thread) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[room] = t
}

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

// FeedThread is maku_slack_feed_threads_total{mode, outcome}, recorded as "mode/outcome".
func (m *fakeMetrics) FeedThread(_ context.Context, mode, outcome string) {
	m.mu.Lock()
	m.n["feed/"+mode+"/"+outcome]++
	m.mu.Unlock()
}

// ModalSubmission is maku_slack_modal_submissions_total{action, outcome}, recorded as "action/outcome".
func (m *fakeMetrics) ModalSubmission(_ context.Context, action, outcome string) {
	m.mu.Lock()
	m.n["modal/"+action+"/"+outcome]++
	m.mu.Unlock()
}

// ProjectCard is maku_slack_project_cards_total{outcome}, recorded as "outcome".
func (m *fakeMetrics) ProjectCard(_ context.Context, outcome string) {
	m.mu.Lock()
	m.n["project_card/"+outcome]++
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
	r.app.door().ServeHTTP(w, req)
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
	r.app.door().ServeHTTP(w, req)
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

// threadMention is an explicit @maku mention inside the thread (app_mention): what filed channel
// threads respond to under D7.
func (r *appRig) threadMention(user, ts, text string) {
	r.t.Helper()
	full := "<@U0BOT> " + text
	r.slack.seed(Message{TS: ts, ThreadTS: proposalThreadTS, User: user, Text: full})
	r.seq++
	r.event(`{"type":"app_mention","channel":"C03","user":"` + user + `","thread_ts":"` + proposalThreadTS +
		`","ts":"` + ts + `","text":` + jsonString(full) + `}`)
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

// UX2, UX4: over a mention, revise, workflow select, confirm, and status / needs me / what changed
// flow, the App calls handoff, handoff_check, run_create, task, and inbox — never intake_plan,
// classes_list, room_summary, room_changes, or needs_list.
func TestAppCallsOnlyNewTools(t *testing.T) {
	plan := planFixture(t, "slack-one-issue")
	plan.Issues[0].Suggestion = &intake.Suggestion{Profile: "links-solo", Roles: []string{"implementer"}}

	var mu sync.Mutex
	var tools []string
	var runCreateArgs map[string]any
	curPlan := clonePlan(t, plan)

	var filing chat.ActionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat/tasks" { // v5 R-B3b: the Confirm files through the chat route
			mu.Lock()
			tools = append(tools, "chat_tasks")
			_ = json.NewDecoder(r.Body).Decode(&filing)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"result":"filed","task":"26zfnuxm","room":"26zfnuxm","issue":42,"url":"https://rooms.example/r/26zfnuxm"}`)
			return
		}
		var req rpc
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode rpc: %v", err)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		mu.Lock()
		tools = append(tools, req.Params.Name)
		var out string
		switch req.Params.Name {
		case "handoff":
			if req.Params.Arguments["id"] != nil {
				curPlan.Issues[0].Title = "docs: fix the install and quickstart links"
			}
			out = `{"structuredContent":{"id":"` + defaultHandoffID + `","text":"Repository Smana/ai-native-ref","ready":true,"workflow":"links-solo","budget":2}}`
		case "handoff_check":
			if wf, ok := req.Params.Arguments["workflow"].(string); ok {
				curPlan.Issues[0].Profile = wf
			}
			raw, err := curPlan.JSON()
			if err != nil {
				t.Errorf("plan json: %v", err)
			}
			hash := intake.Hash(curPlan)
			out = `{"structuredContent":{"plan":` + string(raw) + `,"hash":"` + hash + `","workflows":["links-solo","links-pair"],"repository":` + jsonString(curPlan.Repository) + `,"title":` + jsonString(curPlan.Issues[0].Title) + `}}`
		case "run_create":
			runCreateArgs = maps.Clone(req.Params.Arguments)
			out = `{"structuredContent":{"room":"26zfnuxm","issue":42,"sponsor":"dana"}}`
		case "task":
			out = `{"structuredContent":{"room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm","status":{"phase":"Running","state":"running","issue":{"number":42,"title":"docs: fix the install and quickstart links"}},"items":[{"seq":1,"kind":"run_started","text":"run 1 started"}]}}`
		case "inbox":
			out = `{"structuredContent":{"items":[{"kind":"review","id":"7","what":"review PR #7","action":{"kind":"review","label":"review PR #7","url":"https://github.com/Smana/ai-native-ref/pull/7"}}]}}`
		default:
			t.Errorf("unexpected tool call %q", req.Params.Name)
			out = `{"structuredContent":{}}`
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+out+`}`)
	}))
	t.Cleanup(srv.Close)

	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.app.Broker = Broker{URL: srv.URL, Tokens: staticTokens("tok"), HC: srv.Client()}

	// 1. Mention -> handoff + handoff_check
	rig.slack.seed(Message{TS: proposalThreadTS, User: "U02DEF", Text: "<@U0BOT> " + mentionWords})
	rig.mention("C03", proposalThreadTS, "<@U0BOT> "+mentionWords)
	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts after mention: %+v", posts)
	}
	propTS := posts[0].ts
	p1, ok := posts[0].meta.proposalPayload()
	if !ok || p1.ID != defaultHandoffID {
		t.Fatalf("proposal payload: %+v (%v)", p1, ok)
	}

	// 2. Revise reply -> handoff {id, answer} + handoff_check
	rig.replySaid("U02DEF", "1729.9001", "also fix the quickstart link")
	edits := rig.slack.proposalEdits()
	if len(edits) != 1 {
		t.Fatalf("edits after reply: %+v", edits)
	}
	p2, ok := edits[0].meta.proposalPayload()
	if !ok || p2.Rev != 2 {
		t.Fatalf("revised payload: %+v (%v)", p2, ok)
	}

	// 3. Workflow select -> handoff_check {id, workflow}
	if st := rig.interact(selectPressOf(t, propTS, proposalPresser, profileValue(p2.Hash, 2, "links-pair"))); st != http.StatusOK {
		t.Fatalf("select status: %d", st)
	}
	edits = rig.slack.proposalEdits()
	if len(edits) != 2 {
		t.Fatalf("edits after workflow select: %+v", edits)
	}
	p3, ok := edits[1].meta.proposalPayload()
	if !ok || p3.Rev != 3 {
		t.Fatalf("pinned payload: %+v (%v)", p3, ok)
	}

	// 4. Confirm -> the signed Confirm card -> POST /api/chat/tasks {handoff, planHash}
	if st := rig.interact(proposalPressOf(t, propTS, proposalPresser, actionProposalConfirm, proposalValue(p3.Hash, 3))); st != http.StatusOK {
		t.Fatalf("confirm status: %d", st)
	}
	if got := pressTask(t, rig, confirmCardPost(t, rig), proposalAuthor); got != "filed" {
		t.Fatalf("confirm:task: %q", got)
	}

	// 5. Thread questions via @maku -> task and inbox
	rig.threadMention("U02DEF", "1729.9002", "status")
	rig.threadMention("U02DEF", "1729.9003", "what changed")
	rig.threadMention("U02DEF", "1729.9004", "needs me")

	mu.Lock()
	called := slices.Clone(tools)
	rc := maps.Clone(runCreateArgs)
	filed := filing
	mu.Unlock()

	for _, must := range []string{"handoff", "handoff_check", "chat_tasks", "task", "inbox"} {
		if !slices.Contains(called, must) {
			t.Errorf("flow never called %q; called %v", must, called)
		}
	}
	for _, replaced := range []string{"run_create", "intake_plan", "classes_list", "room_summary", "room_changes", "needs_list", "rooms_list", "issue_draft"} {
		if slices.Contains(called, replaced) {
			t.Errorf("flow called replaced tool %q; called %v", replaced, called)
		}
	}
	if rc != nil {
		t.Fatalf("run_create args: %+v", rc)
	}
	if filed.Action != chat.ActionConfirmTask || filed.Handoff != defaultHandoffID || filed.PlanHash != p3.Hash || filed.Room != "" {
		t.Fatalf("the filing: %+v", filed)
	}
}

// rpc is one tools/call as the fake broker reads it.
type rpc struct {
	Method string `json:"method"`
	Params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"params"`
}

func staticTokens(tok string) *Tokens {
	return &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: tok, Expiry: time.Now().Add(time.Hour)}, nil
	}}
}

// socketAct is the envelope a confirmed click by U02DEF in the C03 proposal thread sends under the
// default socket transport: the identity envelope, the grammar action, the room and the bound text.
func socketAct(action, room, text string) chat.ActionRequest {
	return chat.ActionRequest{Provider: "slack", Transport: chat.TransportSocket, Room: room, Action: action, Text: text,
		Workspace: "T01ABC", User: "U02DEF", Channel: "C03", Thread: proposalThreadTS}
}

// R5: the App's transport is socket unless set to events. Under socket a click carries the identity
// envelope and the button's value; under events only the provider's raw proof, which the broker
// verifies.
func TestAppActionRequestFollowsTheTransport(t *testing.T) {
	proof := &chat.RawProof{Headers: map[string]string{"X-Slack-Signature": "v0=abc"}, Body: []byte("payload=x")}
	value := `{"room":"26zfnuxm","by":"U02DEF"}`
	cases := []struct {
		name      string
		transport string
		want      chat.ActionRequest
	}{
		{name: "unset is socket", want: chat.ActionRequest{Provider: "slack", Transport: chat.TransportSocket, Action: chat.ActionConfirmStop,
			Workspace: "T01ABC", User: "U02DEF", Channel: "D0123ABC", Thread: "1729.0001", Value: value}},
		{name: "socket", transport: chat.TransportSocket, want: chat.ActionRequest{Provider: "slack", Transport: chat.TransportSocket,
			Action: chat.ActionConfirmStop, Workspace: "T01ABC", User: "U02DEF", Channel: "D0123ABC", Thread: "1729.0001", Value: value}},
		{name: "events sends the proof alone", transport: chat.TransportEvents, want: chat.ActionRequest{Provider: "slack",
			Transport: chat.TransportEvents, Action: chat.ActionConfirmStop, Proof: proof}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &App{Transport: c.transport}
			got := a.actionRequest("T01ABC", "U02DEF", "D0123ABC", "1729.0001", chat.ActionConfirmStop, value, proof)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%+v, want %+v", got, c.want)
			}
		})
	}

}
