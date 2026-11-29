// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Smana/maku/internal/factory/coordination"
	"github.com/Smana/maku/internal/summary"
)

const (
	// filedEventType marks the App's "Filed" line: a proposal whose thread has one is no longer edited.
	filedEventType = "factory_filed"
	// threadTooLongLine is a reply's answer in a thread Slack will not return whole.
	threadTooLongLine = "This thread is too long for me to read: open the task's room page from the Filed line, or start a new thread with a mention."
	handleTimeout     = 30 * time.Second
	// maxMetadata bounds a proposal's metadata JSON, well under Slack's message-metadata cap.
	maxMetadata    = 8 << 10
	maxWebhookBody = 64 << 10
	seenCap        = 4096
	maxShown       = 300
	// eventWorkers handle Slack events after their 200; eventQueue events wait for one. Past
	// both, an event answers 503 and Slack retries it (F-10).
	eventWorkers = 8
	eventQueue   = 64
)

// The ids that reach a ref, a key or a URL are checked against Slack's and the factory's shapes
// first; anything else is ignored rather than escaped.
var (
	channelRE = regexp.MustCompile(`^[CG][A-Z0-9]{2,20}$`)
	teamRE    = regexp.MustCompile(`^T[A-Z0-9]{2,20}$`)
	userRE    = regexp.MustCompile(`^[UW][A-Z0-9]{2,20}$`)
	tsRE      = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,8}$`)
	roomRE    = regexp.MustCompile(`^[a-z2-7]{8}$`)
)

// BrokerAPI is what the flows call on the broker; Broker has it, and the test fakes it.
type BrokerAPI interface {
	RunCreate(ctx context.Context, c RunCreate) (RunResult, error)
	SlackLinkCode(ctx context.Context, team, user, handle, name string) (string, error)
	SlackUnlink(ctx context.Context, team, user string) (bool, error)
	// Handoff and HandoffCheck are the governed planner and its stored-plan check (UX2): a mention or a
	// reply goes through Handoff, and HandoffCheck reads or pins the stored plan's workflow without a
	// model call. Neither files anything, and ErrUnknownTool is a broker without the tool.
	Handoff(ctx context.Context, in HandoffRequest) (HandoffResult, error)
	HandoffCheck(ctx context.Context, id, onBehalfOf string, workflow *string) (HandoffChecked, error)
	// Decide records one press of an approval's card, on the broker's decide route (§1): the only
	// thing the App decides, and only for forge.push.
	Decide(ctx context.Context, d Decision) (DecisionResult, error)
	// Task and Inbox are the reads a filed thread makes (UX4): Task for status, coordination, changes
	// and PR, Inbox for what needs a person in that room.
	Task(ctx context.Context, room string) (TaskResult, error)
	Inbox(ctx context.Context, room string) ([]summary.Need, error)
	// Stop, Retry and Answer record one confirmed press on the broker's stop, retry and answer routes.
	Stop(ctx context.Context, a Act) (ActResult, error)
	Retry(ctx context.Context, a Act) (ActResult, error)
	Answer(ctx context.Context, a Answer) (ActResult, error)
	// IntentClassify is tier 1's one read-only classification of a reply tier 0 does not know
	// (natural-language intents): a label, never an action. ErrUnknownTool is a broker without it.
	IntentClassify(ctx context.Context, in IntentRequest) (IntentResult, error)
	// CoordinationPlan and CoordinationDraft are a two-repository mention's planner and its parent's
	// draft (v4): neither confirms, files nor runs anything.
	CoordinationPlan(ctx context.Context, in CoordinationPlanRequest) (CoordinationPlanResult, error)
	CoordinationDraft(ctx context.Context, parent string, in coordination.CoordinationConfirmation, onBehalfOf string) (coordination.CoordinationConfirmation, error)
	// RoutineDigest reads GET /api/routines/digest for an upkeep channel's weekly scorecard.
	RoutineDigest(ctx context.Context, repos []string, window string) (RoutineDigest, error)
}

// Recorder counts requests for maku_slack_app_requests_total{route, outcome}, the proposal actions
// (proposal_updates_total{action}) and the answers a filed proposal's thread gives
// (thread_answers_total{question}). The two last are closed vocabularies the App passes: the
// instruments' names and their serving are metrics' (CD7, CD25).
type Recorder interface {
	Request(ctx context.Context, route, outcome string)
	ProposalUpdate(ctx context.Context, action string)
	ThreadAnswer(ctx context.Context, question string)
	// SlackIntent counts one reply tier 1 read: tier, intent and outcome from the closed lists
	// (maku_slack_intents_total).
	SlackIntent(ctx context.Context, tier, intent, outcome string)
}

// The six actions maku_slack_proposal_updates_total{action} is labelled with (CD7): a closed set, one
// word per action the App takes on a proposal. The flows pass these and never a refusal code, a hash,
// a repository or a person's word, so a series stays one of six.
const (
	countMention     = "mention"     // a mention reached the planner
	countReply       = "reply"       // the author's reply reached the re-plan
	countConfirm     = "confirm"     // a press was taken up as a Confirm
	countCancel      = "cancel"      // a press was taken up as a Cancel
	countRepost      = "repost"      // an edit Slack refused was reposted beside the message it replaced
	countUnrewritten = "unrewritten" // the Filed line could not be written in place and went to the thread
)

// App is the flows: a mention drafts, the draft's author amends it with replies in its thread, a
// maintainer's check mark files, the broker's webhooks tell the thread, and — for forge.push only,
// where the channel's approvals flag is on — a card's button decides. A thread reply is read only
// to amend an unfiled draft; none is ever a command (invariant 8) and no reply is ever a decision.
type App struct {
	Slack          Slack
	Broker         BrokerAPI
	Threads        Threads
	Verifier       Verifier
	WebhookKeys    func() ([][]byte, error)
	TeamID         string
	BotUserID      string
	RoomsURL       string
	Channels       map[string]Channel
	EscalatedHours *int          // the factory's caps.escalatedHours; nil is its default, 0 no limit
	PlanningAfter  time.Duration // how long a plan runs before the thread shows a "planning…" status; zero means 4s
	DigestEvery    time.Duration // optional override for StartDigest ticker interval; zero means 30s
	Async          func(func())  // runs an event's handling after the 200 (tests); nil means the App's workers
	Now            func() time.Time
	Metrics        Recorder
	Logger         *slog.Logger

	events, deliveries seen        // event_id and webhook-id
	stepped            seen        // rooms whose step-up line was already posted (WR4)
	answered           seen        // the ✅ refusals said, by draft, user and reason: each is said once
	digestSent         seen        // channel+UTC-minute digest slots already attempted
	retried            throttle    // the ✅ passing failures said, by draft, user and reason: once per retryEvery
	edits              threadLocks // one edit per thread at a time, so two quick replies do not branch a proposal

	poolOnce sync.Once
	poolMu   sync.Mutex  // guards draining and every send on queue
	draining bool        // Wait has run: queue is closed
	queue    chan func() // eventQueue slots, fed by enqueue, drained by eventWorkers
	workers  sync.WaitGroup
	pending  atomic.Int64 // events taken by a worker's queue and not yet finished

	digestMu     sync.Mutex
	digestStop   chan struct{}
	digestClosed bool
	digestWG     sync.WaitGroup
}

// threadLocks serializes proposal edits per (channel, thread) without blocking unrelated threads.
// Entries are ref-counted and deleted when the last holder or waiter releases, so the map stays
// bounded to active threads.
type threadLocks struct {
	mu    sync.Mutex
	locks map[string]*threadLockEntry
}

type threadLockEntry struct {
	mu   sync.Mutex
	refs int
}

// lock acquires the mutex for (channel, thread) and returns an idempotent unlock function.
func (l *threadLocks) lock(channel, thread string) func() {
	key := channel + "\x00" + thread
	l.mu.Lock()
	if l.locks == nil {
		l.locks = make(map[string]*threadLockEntry)
	}
	e := l.locks[key]
	if e == nil {
		e = &threadLockEntry{}
		l.locks[key] = e
	}
	e.refs++
	l.mu.Unlock()

	e.mu.Lock()
	unlocked := false
	return func() {
		if unlocked {
			return
		}
		unlocked = true
		e.mu.Unlock()
		l.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}
}

func (l *threadLocks) len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.locks)
}

// seen is a bounded set of ids: Slack's event_id and a delivery's webhook-id (R26).
type seen struct {
	mu    sync.Mutex
	order []string
	set   map[string]struct{}
}

// add reports whether id is new.
func (s *seen) add(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.set[id]; ok {
		return false
	}
	if s.set == nil {
		s.set = map[string]struct{}{}
	}
	if len(s.order) >= seenCap {
		delete(s.set, s.order[0])
		s.order = s.order[1:]
	}
	s.set[id] = struct{}{}
	s.order = append(s.order, id)
	return true
}

// retryEvery is how often one passing failure is said again for a draft, user and reason.
const retryEvery = 5 * time.Minute

// throttle is a bounded map of when each key was last allowed.
type throttle struct {
	mu    sync.Mutex
	order []string
	at    map[string]time.Time
}

// allow reports whether key was not allowed within retryEvery of now, and records now if so.
func (t *throttle) allow(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if last, ok := t.at[key]; ok && now.Sub(last) < retryEvery {
		return false
	}
	if t.at == nil {
		t.at = map[string]time.Time{}
	}
	if _, ok := t.at[key]; !ok {
		if len(t.order) >= seenCap {
			delete(t.at, t.order[0])
			t.order = t.order[1:]
		}
		t.order = append(t.order, key)
	}
	t.at[key] = now
	return true
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (s *seen) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.set, id)
	s.order = slices.DeleteFunc(s.order, func(o string) bool { return o == id })
}

func (a *App) count(ctx context.Context, route, outcome string) {
	if a.Metrics != nil {
		a.Metrics.Request(ctx, route, outcome)
	}
}

// proposalUpdate counts one proposal action (CD7), with one of the six closed values above. A path that
// answered nothing counts nothing, which is why the call sites are where an action is actually taken —
// the mention's flow, the author's re-plan, the press taken up, the repost a refusal forced — and never
// a dedup hit, an ignored message or a value the family could not read.
func (a *App) proposalUpdate(ctx context.Context, action string) {
	if a.Metrics != nil {
		a.Metrics.ProposalUpdate(ctx, action)
	}
}

func (a *App) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// enqueue hands f to a worker and reports whether it was taken: false when eventQueue events
// already wait, or Wait has run. Async, when set, runs f itself.
func (a *App) enqueue(f func()) bool {
	if a.Async != nil {
		a.Async(f)
		return true
	}
	a.poolOnce.Do(a.startWorkers)
	a.poolMu.Lock()
	defer a.poolMu.Unlock()
	if a.draining {
		return false
	}
	a.pending.Add(1)
	select {
	case a.queue <- f:
		return true
	default:
		a.pending.Add(-1)
		return false
	}
}

// startWorkers starts the eventWorkers that drain queue until Wait closes it.
func (a *App) startWorkers() {
	a.queue = make(chan func(), eventQueue)
	for range eventWorkers {
		a.workers.Go(func() {
			for f := range a.queue {
				f()
				a.pending.Add(-1)
			}
		})
	}
}

// Wait stops taking events and returns once every queued and running one has finished, or
// ctx ends first: then it logs how many were left and returns the context's error, wrapped.
// Each of those was answered 200, so Slack will not resend it (F-10); the bound is the caller's,
// since 72 events at handleTimeout over eight workers can outlast a pod's grace period. Safe to
// call more than once.
func (a *App) Wait(ctx context.Context) error {
	a.poolOnce.Do(a.startWorkers)
	a.poolMu.Lock()
	if !a.draining {
		a.draining = true
		close(a.queue)
	}
	a.poolMu.Unlock()
	a.digestMu.Lock()
	if !a.digestClosed {
		a.digestClosed = true
		if a.digestStop != nil {
			close(a.digestStop)
		}
	}
	a.digestMu.Unlock()
	done := make(chan struct{})
	go func() { a.workers.Wait(); a.digestWG.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		n := a.pending.Load()
		a.log().ErrorContext(context.WithoutCancel(ctx), "slack events unfinished at shutdown", "events", n)
		return fmt.Errorf("wait for %d slack events: %w", n, ctx.Err())
	}
}

// slackText is user text made inert in a Slack message: Slack's three escapes, so a <!channel>,
// a <@user> or a link in a draft never fires, and no fence to close a code block early.
func slackText(s string) string {
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	return strings.ReplaceAll(s, "```", "'''")
}

// shown is a refusal as the thread shows it: inert and short.
func shown(s string) string {
	s = strings.TrimPrefix(s, "slackapp: ") // the package's internal prefix is not for people
	if r := []rune(s); len(r) > maxShown {
		s = string(r[:maxShown]) + "…"
	}
	return slackText(s)
}
