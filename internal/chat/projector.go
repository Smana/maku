// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/webhook"
)

// The projector (v5 §4.6): the broker's Standard Webhooks deliveries as chat threads hear them. The
// delivery is id-only, so everything a provider draws is built from the event's ids and closed values
// and from the room's thread row, never from room text. The provider-agnostic decisions live here —
// the verification and dedup of a delivery, the pull request's link, whether a forge.push wait may
// carry decide buttons, and the DM team feed — and the provider draws them (Slack's Block Kit stays
// in internal/chat/slack).

const (
	// maxWebhookBody bounds one delivery: an id-only event is a few hundred bytes.
	maxWebhookBody = 64 << 10
	// projectTimeout bounds one delivery's work, detached from the broker's request so a slow
	// provider call is not cut short by the broker giving up on the answer.
	projectTimeout = 30 * time.Second
)

// OutcomeCounted is the outcome a Deliver returns when it counted its own word instead of handing one
// back (Slack's approval close does), so one request keeps one outcome.
const OutcomeCounted = ""

// The shapes a projector builds a URL or a line from; anything else is left out rather than escaped.
var (
	roomIDRE   = regexp.MustCompile(`^[a-z2-7]{8}$`)
	repoRE     = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)
	ghLoginRE  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	approvalRE = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
)

// Dedup is the bounded set of delivery ids already taken: Add reports whether id is new, Forget drops
// one whose delivery failed so the broker's retry is delivered.
type Dedup interface {
	Add(id string) bool
	Forget(id string)
}

// Projector is the webhooks listener's handler. A delivery is verified with the broker's keys (read
// at use) before it is decoded, deduplicated by its webhook-id, handed to Deliver — the provider's
// own thread lines — and then to Feed. It answers once the thread is told, so a provider failure
// ("error") is a 502 and the broker's at-least-once retry brings the event back.
type Projector struct {
	Keys func() ([][]byte, error)
	// Deliver tells the room's thread; its answer is the request's outcome word, OutcomeCounted
	// when it counted its own.
	Deliver func(ctx context.Context, e webhook.Event) string
	// Feed is the optional DM team feed; nil posts none.
	Feed *Feed
	// Seen dedups deliveries; nil takes every delivery.
	Seen   Dedup
	Count  func(ctx context.Context, outcome string)
	Now    func() time.Time
	Logger *slog.Logger
}

// ServeHTTP is one delivery: 503 when the keys are unreadable (our problem, told apart from a bad
// signature in the metrics), 401 for a body that is too large or not signed by a current key, 200 for
// a replayed id, 502 when the thread could not be told, and 200 otherwise.
func (p *Projector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	keys, kerr := p.Keys()
	if kerr != nil {
		// Not a hold: the broker retries a non-2xx after 10s, 1m and 5m, then counts a failure, and
		// three given-up deliveries disable the subscriber until its generation is bumped.
		p.log().Error("webhook keys unreadable")
		p.count(ctx, "no_key")
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if err != nil || len(body) > maxWebhookBody {
		p.count(ctx, "bad_signature")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := webhook.Verify(keys, r.Header, body, p.now())
	if err != nil {
		p.count(ctx, "bad_signature")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Known race (M3): two concurrent redeliveries of one id can both pass Add before either
	// finishes; the worst case is one duplicate thread line, and a failure forgets the id.
	if p.Seen != nil && !p.Seen.Add(id) {
		p.count(ctx, "duplicate")
		w.WriteHeader(http.StatusOK)
		return
	}
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), projectTimeout)
	defer cancel()
	outcome := p.project(hctx, body)
	if outcome == "error" {
		if p.Seen != nil {
			p.Seen.Forget(id)
		}
		p.count(ctx, outcome)
		http.Error(w, "try again", http.StatusBadGateway)
		return
	}
	if outcome != OutcomeCounted {
		p.count(ctx, outcome)
	}
	w.WriteHeader(http.StatusOK)
}

// project decodes the event and tells the thread, then the feed. The feed is best effort: a feed
// line that failed is logged, never retried by failing the delivery, since a retry would tell the
// thread twice; its next lifecycle event rewrites the whole line.
func (p *Projector) project(ctx context.Context, body []byte) string {
	var e webhook.Event
	if json.Unmarshal(body, &e) != nil || !slices.Contains(webhook.Types(), e.Type) {
		return "ignored"
	}
	outcome := "ignored"
	if p.Deliver != nil {
		outcome = p.Deliver(ctx, e)
	}
	if outcome != "error" {
		if err := p.Feed.Project(ctx, e); err != nil {
			p.log().Warn("feed line failed", "room", e.Room, "type", e.Type, "err", err)
		}
	}
	return outcome
}

func (p *Projector) count(ctx context.Context, outcome string) {
	if p.Count != nil {
		p.Count(ctx, outcome)
	}
}

func (p *Projector) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Projector) log() *slog.Logger {
	if p.Logger != nil {
		return p.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// RoomURL is a room's Room UI page under roomsURL.
func RoomURL(roomsURL, room string) string {
	return strings.TrimSuffix(roomsURL, "/") + "/r/" + room
}

// PRURL is a pull request's GitHub URL, built from a repository in GitHub's owner/name shape and a
// positive number (Bug #8a: the webhook carries the number only); false for anything else.
func PRURL(repository string, pr int) (string, bool) {
	if !repoRE.MatchString(repository) || pr <= 0 {
		return "", false
	}
	return "https://github.com/" + repository + "/pull/" + strconv.Itoa(pr), true
}

// issueURL is an issue's GitHub URL, under the same rules as PRURL.
func issueURL(repository string, issue int) (string, bool) {
	if !repoRE.MatchString(repository) || issue <= 0 {
		return "", false
	}
	return "https://github.com/" + repository + "/issues/" + strconv.Itoa(issue), true
}

// PROpenedLine is room.pr_opened's thread line: the pull request's link when the thread row's
// repository builds one, the plain line otherwise, plus optional closed-vocabulary check counts
// from summary/v1's status.evidence (e.g. "checks 9 pass, 2 skip on a1b2c3d").
func PROpenedLine(repository string, pr int, checks ...string) string {
	base := "Pull request #" + strconv.Itoa(pr) + " opened."
	if u, ok := PRURL(repository, pr); ok {
		base = "Pull request #" + strconv.Itoa(pr) + " opened: " + u
	}
	if len(checks) > 0 && checks[0] != "" {
		return base + " · " + checks[0]
	}
	return base
}

// The forge.push card's fixed words: its title, its two buttons and where a read-only card sends the
// reader. They are the room page's own, and name no person, reason or room text.
const (
	DecisionTitle        = "Approval needed: push to the forge"
	DecisionApproveLabel = "Allow the push"
	DecisionDenyLabel    = "Deny"
	decisionReadOnly     = "Decide it on the room page: "
	pushClass            = "forge.push"
)

// SignedDecisions reports whether a decide button may be drawn (SS4 / AC4): the Events API signs
// every click, and under Socket Mode only a provider whose broker allows unsigned decisions takes one.
// A mismatch with the broker's own setting only fails closed: buttons it refuses.
func SignedDecisions(transport string, allowUnsigned bool) bool {
	return transport == TransportEvents || allowUnsigned
}

// DecisionCard is a forge.push wait as a thread draws it. With decisions on (SignedDecisions) and an
// event that carries everything the broker binds — the room, the approval, the repository and the
// branch — it is decide:approve and decide:deny, each valued {"room","approval","branch"} (no by, no
// th: any maintainer decides, and the broker binds the shown text itself), on a card whose bound text
// is intent.DecideLine, the line the broker derives from the approval (v5 §3.3 step 5). Anything else
// is read-only: the summary and the Room UI link, no button. The provider adds its own fields and
// the deadline, and draws an expired wait inert.
func DecisionCard(e webhook.Event, transport string, allowUnsigned bool, roomsURL string) Card {
	readOnly := Card{Text: DecisionTitle + ". " + decisionReadOnly + RoomURL(roomsURL, e.Room)}
	if !SignedDecisions(transport, allowUnsigned) || e.Class != pushClass || !roomIDRE.MatchString(e.Room) ||
		!approvalRE.MatchString(e.ApprovalID) || !repoRE.MatchString(e.Repo) || !envelope.ValidBranch(e.Branch) {
		return readOnly
	}
	target := ConfirmPayload{Room: e.Room, Approval: e.ApprovalID, Branch: e.Branch}
	approve, aerr := ButtonValue(ActionDecideApprove, target, "", "")
	deny, derr := ButtonValue(ActionDecideDeny, target, "", "")
	if aerr != nil || derr != nil {
		return readOnly // nothing above can fail to encode; fail closed all the same
	}
	return Card{Text: DecisionTitle, BoundText: intent.DecideLine(e.Repo, e.Branch, e.Digest), Buttons: []Button{
		{ActionID: ActionDecideApprove, Label: DecisionApproveLabel, Value: approve, Style: StylePrimary},
		{ActionID: ActionDecideDeny, Label: DecisionDenyLabel, Value: deny, Style: StyleDanger},
	}}
}

// FeedPoster is what the feed calls on a provider: Provider has it.
type FeedPoster interface {
	PostMessage(ctx context.Context, ref ThreadRef, msg Message) (messageID string, err error)
	UpdateMessage(ctx context.Context, ref ThreadRef, messageID string, msg Message) error
}

// FeedThreads is the thread store as the feed reads and records it: ThreadStore has it.
type FeedThreads interface {
	ByRoom(ctx context.Context, room string) (Thread, bool, error)
	Patch(ctx context.Context, room string, p ThreadPatch) (bool, error)
}

// FeedFacts is what a feed line reads of a room beyond its event: whether the broker answers it as a
// restricted stub (Lock 3), its issue and pull request numbers, and the filer's GitHub login. Never
// a title, a summary or anything a person wrote.
type FeedFacts struct {
	Restricted bool
	Issue      int
	PR         int
	Login      string
}

// FeedFactsReader reads a room's FeedFacts; the provider's wiring answers it from the broker.
type FeedFactsReader interface {
	FeedFacts(ctx context.Context, th Thread) (FeedFacts, error)
}

// Feed is the optional team feed (SS6 / AC6): a DM-filed room's lifecycle — filed, pull request
// opened, ended, merged — as one line in Channel, posted once and then updated in place. The line
// carries the repository, the issue and PR links, the phase, the Room UI link and the filer's GitHub
// login, and nothing a person wrote: never the DM's text, never the issue's title, never a button.
// A restricted room is its phase and its Room UI link only.
type Feed struct {
	Channel   string
	Workspace string
	RoomsURL  string
	Poster    FeedPoster
	Threads   FeedThreads
	Facts     FeedFactsReader
	Logger    *slog.Logger

	rooms roomLocks // one Project per room at a time: its read, post and patch are one step
}

// roomLocks serialises work per room without holding unrelated rooms: an entry lives while a holder
// or a waiter needs it, so the map holds the rooms in flight only.
type roomLocks struct {
	mu    sync.Mutex
	locks map[string]*roomLock
}

type roomLock struct {
	mu   sync.Mutex
	refs int
}

// lock takes room's lock and answers its release.
func (l *roomLocks) lock(room string) func() {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[string]*roomLock{}
	}
	e := l.locks[room]
	if e == nil {
		e = &roomLock{}
		l.locks[room] = e
	}
	e.refs++
	l.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		l.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(l.locks, room)
		}
		l.mu.Unlock()
	}
}

// feedPhase is a lifecycle event's phase word, from the event's closed values; false for an event the
// feed does not tell.
func feedPhase(e webhook.Event) (string, bool) {
	switch e.Type {
	case "room.task_triaged":
		return "filed", true
	case "room.pr_opened":
		return "PR open", true
	case "room.ended":
		return "ended: " + webhook.Clip("state", e.State), true
	case "room.merged":
		return "merged", true
	}
	return "", false
}

// Project tells the feed one event: nothing for a nil feed, no channel, an event outside the
// lifecycle, or a room that was not filed from a DM. The facts that cannot be read leave the line in
// its restricted form, so a failed read never shows more than it should.
func (f *Feed) Project(ctx context.Context, e webhook.Event) error {
	if f == nil || f.Channel == "" || !roomIDRE.MatchString(e.Room) {
		return nil
	}
	phase, ok := feedPhase(e)
	if !ok {
		return nil
	}
	// Two events of one room at once would both read no feed message and both post one.
	defer f.rooms.lock(e.Room)()
	th, found, err := f.Threads.ByRoom(ctx, e.Room)
	if err != nil {
		return err
	}
	if !found || !th.IsDM {
		return nil
	}
	facts := FeedFacts{Restricted: true}
	if f.Facts != nil {
		if got, err := f.Facts.FeedFacts(ctx, th); err == nil {
			facts = got
		} else if f.Logger != nil {
			f.Logger.Warn("feed facts unreadable, the line is restricted", "room", e.Room, "err", err)
		}
	}
	if facts.PR == 0 && e.PR > 0 {
		facts.PR = e.PR
	}
	msg := Message{Text: FeedLine(th.Repository, e.Room, phase, f.RoomsURL, facts)}
	ref := ThreadRef{Workspace: f.Workspace, Channel: f.Channel}
	if th.FeedMessage != "" && th.FeedChannel == f.Channel {
		return f.Poster.UpdateMessage(ctx, ref, th.FeedMessage, msg)
	}
	id, err := f.Poster.PostMessage(ctx, ref, msg)
	if err != nil {
		return err
	}
	ch := f.Channel
	_, err = f.Threads.Patch(ctx, e.Room, ThreadPatch{FeedChannel: &ch, FeedMessage: &id})
	return err
}

// FeedLine is the feed's one line for a room: "<repo> · issue #N <url> · PR #N <url> · <phase> ·
// <room URL> · @<login>", each part left out when its value is not in its shape, and only the phase
// and the room URL for a restricted room or a repository the line cannot name.
func FeedLine(repository, room, phase, roomsURL string, facts FeedFacts) string {
	roomURL := RoomURL(roomsURL, room)
	if facts.Restricted || !repoRE.MatchString(repository) {
		return phase + " · " + roomURL
	}
	parts := []string{repository}
	if u, ok := issueURL(repository, facts.Issue); ok {
		parts = append(parts, "issue #"+strconv.Itoa(facts.Issue)+" "+u)
	}
	if u, ok := PRURL(repository, facts.PR); ok {
		parts = append(parts, "PR #"+strconv.Itoa(facts.PR)+" "+u)
	}
	parts = append(parts, phase, roomURL)
	if ghLoginRE.MatchString(facts.Login) {
		parts = append(parts, "@"+facts.Login)
	}
	return strings.Join(parts, " · ")
}
