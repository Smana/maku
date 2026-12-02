// SPDX-License-Identifier: Apache-2.0

// The proposal engine below (Proposals: Mention, Click and their helpers) is the provider-agnostic
// shape of the mention-to-filing flow, tested on its own, but it is not the production path yet: the
// Slack adapter still runs its own flow in internal/chat/slack (proposal.go, proposalaction.go) and
// shares only TaskConfirm, FileConfirmed, ChooseRepos, LockedLine, MaxCost and CheckConfirm with it.
// Phase 3 moves the Slack flow onto this engine.

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/sponsored"
)

// The proposal engine (v5 §4.5, §2.3, §4.6): a mention becomes one author-bound proposal in its thread,
// a DM with no channel binding plans over the repositories the broker answers for that user, and a
// confirm:task files through POST /api/chat/tasks with every filed room followed in the thread. The
// provider renders the cards; nothing here knows a provider's markup.

const (
	// ProposalEventType tags a proposal's message metadata: its payload is a Proposal.
	ProposalEventType = "factory_proposal"
	// FiledEventType tags the message that closed a proposal: filed, or cancelled.
	FiledEventType = "factory_filed"
	// repoChoiceEventType tags the repository question a DM with several repositories asks.
	repoChoiceEventType = "factory_proposal_repos"

	// ActionProposalCancel is the proposal card's Cancel: an adapter-local id (R3), never forwarded to
	// the broker, verified through POST /api/chat/verify on a signed transport (R-B3).
	ActionProposalCancel = "factory_proposal_cancel"
	// ActionProposalRepo is a repository button of the DM's repository question, adapter-local too.
	ActionProposalRepo = "factory_proposal_repo"

	// ReasonPrivateDisabled is /api/chat/repos' reason for a private repository Lock 3 keeps out of chat.
	ReasonPrivateDisabled = "chat_private_repos_disabled"
	// maxRepoButtons is how many repositories the question offers as buttons (§2.3); past it the
	// question lists them.
	maxRepoButtons = 5

	// NotAuthorLine is the one notice, to the person alone, for a mention, reply or click on someone
	// else's open proposal (§4.5): the proposal is never changed by it.
	NotAuthorLine = "This proposal belongs to the person who asked for it, and only they can change or confirm it. " +
		"Start your own with a new mention or a direct message."
	// NotRequesterLine is the answer to a Confirm pressed by anyone but its requester (§4.5).
	NotRequesterLine = "Only the requester can confirm this action."
)

// Proposal is an open proposal as its message's metadata carries it: the stored handoff, the hash a
// Confirm binds, the author it is bound to and the revision shown. Title and CeilingUSD are display.
type Proposal struct {
	Handoff    string  `json:"id"`
	Hash       string  `json:"hash"`
	Author     string  `json:"author"`
	Rev        int     `json:"rev"`
	Repository string  `json:"repo,omitempty"`
	Title      string  `json:"title,omitempty"`
	CeilingUSD float64 `json:"ceilingUSD,omitempty"`
}

// meta is a message's metadata envelope, the shape Slack's message metadata has.
type meta struct {
	EventType    string          `json:"event_type"`
	EventPayload json.RawMessage `json:"event_payload"`
}

// repoChoice is the repository question's payload: who asked, and what each button may plan under.
type repoChoice struct {
	Author  string `json:"author"`
	Options []Repo `json:"options"`
}

func metaOf(eventType string, payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("chat: proposal metadata: %w", err)
	}
	return json.Marshal(meta{EventType: eventType, EventPayload: raw})
}

func payloadOf(m Message, eventType string, v any) bool {
	var env meta
	if len(m.Meta) == 0 || json.Unmarshal(m.Meta, &env) != nil || env.EventType != eventType {
		return false
	}
	return json.Unmarshal(env.EventPayload, v) == nil
}

// OpenProposal is the thread's newest proposal posted by bot, unless a filed or cancelled marker
// came after it: the one proposal a mention, reply or Confirm in the thread is about.
func OpenProposal(msgs []Message, bot string) (Proposal, bool) {
	var open Proposal
	found := false
	for _, m := range msgs {
		if m.User != bot {
			continue
		}
		var p Proposal
		switch {
		case payloadOf(m, ProposalEventType, &p) && p.Author != "":
			open, found = p, true
		case payloadOf(m, FiledEventType, &struct{}{}):
			found = false
		}
	}
	return open, found
}

// threadAuthor is the author the thread's open proposal or repository question is bound to.
func threadAuthor(msgs []Message, bot string) string {
	author := ""
	if p, ok := OpenProposal(msgs, bot); ok {
		author = p.Author
	}
	for _, m := range msgs {
		var c repoChoice
		if m.User == bot && payloadOf(m, repoChoiceEventType, &c) && author == "" {
			author = c.Author
		}
	}
	return author
}

// RepoChoice is a DM's repositories as the proposal reads them: those it may plan in, and the private
// ones Lock 3 keeps out of chat, which are named so the person knows where to go instead.
type RepoChoice struct {
	Eligible []Repo
	Locked   []Repo
}

// ChooseRepos splits /api/chat/repos' answer.
func ChooseRepos(rs Repos) RepoChoice {
	var c RepoChoice
	for _, r := range rs.Repositories {
		switch {
		case r.Eligible:
			c.Eligible = append(c.Eligible, r)
		case r.Reason == ReasonPrivateDisabled:
			c.Locked = append(c.Locked, r)
		}
	}
	return c
}

// LockedLine is one sentence naming the private repositories chat may not file in and the Room UI
// that can; "" when there are none.
func LockedLine(locked []Repo, roomsURL string) string {
	if len(locked) == 0 {
		return ""
	}
	names := make([]string, len(locked))
	for i, r := range locked {
		names[i] = r.Repository
	}
	where := "the Room UI"
	if base := strings.TrimSuffix(roomsURL, "/"); base != "" {
		where += " at " + base
	}
	return strings.Join(names, ", ") + " is private and chat does not file there; use " + where + "."
}

// MaxCost is the effective ceiling (§2.4): the lowest cap that is set. A DM passes the workflow's and
// the principal's; a bound channel adds its own.
func MaxCost(caps ...float64) float64 {
	low := 0.0
	for _, c := range caps {
		if c > 0 && (low == 0 || c < low) {
			low = c
		}
	}
	return low
}

// TaskConfirm is the signed Confirm of filing p (§3.3): the bound text is intent.TaskLine over the
// repository and the plan's title, and the value binds the handoff, the hash and the author (no
// "th": POST /api/chat/tasks carries no request text and verifies the card's maku_text block
// directly against the stored plan's task line). The provider adds its own Cancel.
func TaskConfirm(p Proposal) (Card, error) {
	line := intent.TaskLine(p.Repository, p.Title)
	c, err := ConfirmCard(ActionConfirmTask, ConfirmPayload{Handoff: p.Handoff, PlanHash: p.Hash}, "", p.Author)
	if err != nil {
		return Card{}, err
	}
	c.BoundText = line
	// The fallback text is fixed words: a provider may read it as markup, and the title is the
	// planner's, drawn from user text. The line itself is BoundText, which a provider renders plain.
	c.Text = "Confirm filing this task?"
	if p.CeilingUSD > 0 {
		c.Text += fmt.Sprintf(" Up to $%.2f.", p.CeilingUSD)
	}
	return c, nil
}

// TaskFiler is the one broker call a filing makes.
type TaskFiler interface {
	FileTask(ctx context.Context, r ActionRequest) (ActionResult, error)
}

// RoomBinder is the thread store as a filing reads and writes it.
type RoomBinder interface {
	ByRoom(ctx context.Context, room string) (Thread, bool, error)
	Put(ctx context.Context, t Thread) error
}

// Filing is who filed what, from where: the thread every filed room is followed in.
type Filing struct {
	Ref                       ThreadRef
	Author, Filer, Repository string
}

// FiledRooms is every room a filing made, the first one first.
func FiledRooms(res ActionResult) []string {
	var rooms []string
	if res.Room != "" {
		rooms = append(rooms, res.Room)
	}
	for _, it := range res.Issues {
		if it.Room != "" && !slices.Contains(rooms, it.Room) {
			rooms = append(rooms, it.Room)
		}
	}
	return rooms
}

// FileConfirmed sends one confirm:task and, once filed, makes sure every room it made is followed in
// the thread with its author and filer (§4.6, Bug #8b). The broker binds each room in chat_threads
// itself; b is the caller's own thread store, read by room: a room b does not hold yet is put (with
// the broker's store that is a room an older broker did not bind; with an adapter's local map, every
// new room), and a room b already holds is left as it is. A binding failure is logged: the task is
// filed either way.
func FileConfirmed(ctx context.Context, f TaskFiler, b RoomBinder, req ActionRequest, in Filing, log *slog.Logger) (ActionResult, error) {
	res, err := f.FileTask(ctx, req)
	if err != nil || res.Result != "filed" || b == nil {
		return res, err
	}
	for _, room := range FiledRooms(res) {
		if _, bound, err := b.ByRoom(ctx, room); err == nil && bound {
			continue
		}
		t := Thread{Channel: in.Ref.Channel, Thread: in.Ref.Thread, Room: room, Repository: in.Repository,
			Author: in.Author, Filer: in.Filer}
		if err := b.Put(ctx, t); err != nil && log != nil {
			log.WarnContext(ctx, "filed room not followed in its thread", "room", room, "err", err)
		}
	}
	return res, nil
}

// ProposalBroker is the broker as the engine calls it.
type ProposalBroker interface {
	TaskFiler
	Handoff(ctx context.Context, in HandoffRequest) (HandoffResult, error)
	HandoffCheck(ctx context.Context, id, onBehalfOf string, workflow *string) (HandoffChecked, error)
	Repos(ctx context.Context, user string) (Repos, error)
	Verify(ctx context.Context, p RawProof) (string, error)
}

// Binding is a team channel's static binding; a DM has none and asks the broker.
type Binding struct {
	Repositories []string
	MaxCostUSD   float64
}

// Proposals is the provider-agnostic proposal flow over one Provider.
type Proposals struct {
	Provider   Provider
	Broker     ProposalBroker
	Threads    RoomBinder
	Workspace  string
	BotUser    string
	Transport  string
	RoomsURL   string
	ConfirmTTL time.Duration
	Now        func() time.Time
	Logger     *slog.Logger
}

func (e *Proposals) log() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (e *Proposals) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Proposals) say(ctx context.Context, ref ThreadRef, line, code string) string {
	if _, err := e.Provider.PostMessage(ctx, ref, Message{Text: line}); err != nil {
		e.log().WarnContext(ctx, "chat post failed", "err", err)
		return "error"
	}
	return code
}

func (e *Proposals) tell(ctx context.Context, ref ThreadRef, user, line, code string) string {
	if err := e.Provider.PostEphemeral(ctx, ref, user, line); err != nil {
		e.log().WarnContext(ctx, "chat ephemeral post failed", "err", err)
		return "error"
	}
	return code
}

// Mention answers a mention (or a DM message) with the thread's proposal. In a thread whose open
// proposal is someone else's it changes nothing and tells the mentioner alone (§4.5). bind is the
// channel's binding; nil reads the user's repositories from the broker (§2.3): one is planned in
// directly, several are one question, none says why.
func (e *Proposals) Mention(ctx context.Context, ev IncomingEvent, bind *Binding) string {
	user := ev.Actor.User
	msgs, err := e.Provider.ThreadMessages(ctx, ev.Ref)
	if err != nil {
		e.log().WarnContext(ctx, "chat thread read failed", "err", err)
		if ev.MessageID != ev.Ref.Thread {
			// The thread may hold someone else's open proposal: the author check fails closed.
			return e.say(ctx, ev.Ref, "Not proposed: this thread could not be read just now; mention me again in a minute.", "error")
		}
	}
	if author := threadAuthor(msgs, e.BotUser); author != "" && author != user {
		return e.tell(ctx, ev.Ref, user, NotAuthorLine, "not_author")
	}
	if bind != nil {
		return e.propose(ctx, ev.Ref, user, ev.Text, bind.Repositories, bind.MaxCostUSD)
	}
	repos, err := e.Broker.Repos(ctx, user)
	switch {
	case err != nil:
		e.log().WarnContext(ctx, "chat repositories unread", "err", err)
		return e.say(ctx, ev.Ref, "Not proposed: your repositories could not be read just now; try again in a minute.", "error")
	case !repos.Linked:
		return e.say(ctx, ev.Ref, "Not proposed: link your chat account to GitHub first: send me `link`.", "not_linked")
	}
	choice := ChooseRepos(repos)
	locked := LockedLine(choice.Locked, e.RoomsURL)
	switch len(choice.Eligible) {
	case 0:
		return e.say(ctx, ev.Ref, strings.TrimSpace("Not proposed: you may file in no repository from chat. "+locked), "no_repo")
	case 1:
		r := choice.Eligible[0]
		return e.propose(ctx, ev.Ref, user, ev.Text, []string{r.Repository}, r.MaxCostUSD)
	}
	return e.askRepo(ctx, ev.Ref, user, choice.Eligible, locked)
}

// askRepo is the single repository question: a button per repository up to maxRepoButtons, else a
// list to answer from.
func (e *Proposals) askRepo(ctx context.Context, ref ThreadRef, user string, options []Repo, locked string) string {
	names := make([]string, len(options))
	for i, r := range options {
		names[i] = r.Repository
	}
	text := "Which repository is this for?"
	if len(options) > maxRepoButtons {
		text += " Mention me again naming one of: " + strings.Join(names, ", ") + "."
	}
	if locked != "" {
		text += "\n" + locked
	}
	m, err := metaOf(repoChoiceEventType, repoChoice{Author: user, Options: options})
	if err != nil {
		return "error"
	}
	card := Card{Text: text, Meta: m}
	if len(options) <= maxRepoButtons {
		for _, n := range names {
			card.Buttons = append(card.Buttons, Button{ActionID: ActionProposalRepo, Label: n, Value: n})
		}
	}
	if _, err := e.Provider.PostCard(ctx, ref, card); err != nil {
		e.log().WarnContext(ctx, "chat card post failed", "err", err)
		return "error"
	}
	return "choose"
}

// propose plans text for user over candidates and posts the Confirm/Cancel card.
func (e *Proposals) propose(ctx context.Context, ref ThreadRef, user, text string, candidates []string, ceiling float64) string {
	onBehalfOf := sponsored.FormatChatIdentity(e.Provider.Name(), e.Workspace, user)
	res, err := e.Broker.Handoff(ctx, HandoffRequest{Text: text, Candidates: candidates, OnBehalfOf: onBehalfOf, CeilingUSD: ceiling})
	if err != nil {
		return e.notProposed(ctx, ref, err)
	}
	checked, err := e.Broker.HandoffCheck(ctx, res.ID, onBehalfOf, nil)
	if err != nil {
		return e.notProposed(ctx, ref, err)
	}
	if len(checked.Plan.Issues) == 0 {
		return e.say(ctx, ref, "Not proposed: the plan carries no issue; mention me again with more detail.", "refused")
	}
	p := Proposal{Handoff: res.ID, Hash: checked.Hash, Author: user, Rev: 1, Repository: checked.Plan.Repository,
		Title: checked.Plan.Issues[0].Title, CeilingUSD: MaxCost(workflowCeiling(checked), ceiling)}
	card, err := TaskConfirm(p)
	if err != nil {
		return "error"
	}
	if card.Meta, err = metaOf(ProposalEventType, p); err != nil {
		return "error"
	}
	card.Buttons = append(card.Buttons, Button{ActionID: ActionProposalCancel, Label: "Cancel", Value: p.Hash, Style: StyleDanger})
	if _, err := e.Provider.PostCard(ctx, ref, card); err != nil {
		e.log().WarnContext(ctx, "chat card post failed", "err", err)
		return "error"
	}
	return "proposed"
}

// workflowCeiling is the selected workflow's task ceiling from handoff_check, or the plan's own.
func workflowCeiling(c HandoffChecked) float64 {
	switch {
	case c.ActiveChoice != nil && c.ActiveChoice.CeilingUSD > 0:
		return c.ActiveChoice.CeilingUSD
	case c.DefaultChoice != nil && c.DefaultChoice.CeilingUSD > 0:
		return c.DefaultChoice.CeilingUSD
	}
	return c.Plan.Budget.CeilingUSD
}

func (e *Proposals) notProposed(ctx context.Context, ref ThreadRef, err error) string {
	var r Refused
	if errors.As(err, &r) {
		code, _, _ := strings.Cut(strings.TrimPrefix(string(r), "rejected: "), ":")
		return e.say(ctx, ref, "Not proposed: "+strings.TrimSpace(code)+".", "refused")
	}
	e.log().WarnContext(ctx, "chat planning failed", "err", err)
	return e.say(ctx, ref, "Not proposed: the planner could not be reached; mention me again in a minute.", "error")
}

// Click answers a press on one of the engine's cards. confirm:task is the broker's to verify; every
// other id is adapter-local and, on a signed transport, verified through the broker first (R-B3).
func (e *Proposals) Click(ctx context.Context, ev IncomingEvent) string {
	if ev.Action == nil {
		return "ignored"
	}
	user := ev.Actor.User
	if ev.Action.ActionID == ActionConfirmTask {
		return e.confirm(ctx, ev)
	}
	if !e.verified(ctx, ev) {
		return e.tell(ctx, ev.Ref, user, "Not done: this click could not be verified; press it again.", "unverified")
	}
	msg, err := e.Provider.Message(ctx, ev.Ref, ev.Action.MessageID)
	if err != nil || msg.User != e.BotUser {
		return e.tell(ctx, ev.Ref, user, "Not done: that message can no longer be read; mention me again.", "refused")
	}
	switch ev.Action.ActionID {
	case ActionProposalRepo:
		var c repoChoice
		if !payloadOf(msg, repoChoiceEventType, &c) {
			return "ignored"
		}
		if c.Author != user {
			return e.tell(ctx, ev.Ref, user, NotAuthorLine, "not_author")
		}
		i := slices.IndexFunc(c.Options, func(r Repo) bool { return r.Repository == ev.Action.Value })
		if i < 0 {
			return "ignored"
		}
		msgs, err := e.Provider.ThreadMessages(ctx, ev.Ref)
		if err != nil {
			return e.tell(ctx, ev.Ref, user, "Not done: the thread could not be read just now; press it again.", "error")
		}
		j := slices.IndexFunc(msgs, func(m Message) bool { return m.ID == ev.Ref.Thread })
		if j < 0 || strings.TrimSpace(msgs[j].Text) == "" {
			return e.say(ctx, ev.Ref, "Not proposed: the request is no longer in this thread; mention me again.", "refused")
		}
		r := c.Options[i]
		return e.propose(ctx, ev.Ref, user, msgs[j].Text, []string{r.Repository}, r.MaxCostUSD)
	case ActionProposalCancel:
		var p Proposal
		if !payloadOf(msg, ProposalEventType, &p) {
			return "ignored"
		}
		if p.Author != user {
			return e.tell(ctx, ev.Ref, user, NotAuthorLine, "not_author")
		}
		m, err := metaOf(FiledEventType, map[string]any{"repo": p.Repository, "cancelled": true})
		if err != nil {
			return "error"
		}
		if err := e.Provider.UpdateMessage(ctx, ev.Ref, msg.ID, Message{Text: "Proposal cancelled.", Meta: m}); err != nil {
			return e.tell(ctx, ev.Ref, user, "Not cancelled: the message could not be rewritten; press Cancel again.", "error")
		}
		return "cancelled"
	}
	return "ignored"
}

// verified is R-B3: under events a non-write click is acted on only once the broker verified its
// signed bytes; under socket there is nothing to verify.
func (e *Proposals) verified(ctx context.Context, ev IncomingEvent) bool {
	if e.Transport != TransportEvents {
		return true
	}
	if ev.Proof == nil {
		return false
	}
	if _, err := e.Broker.Verify(ctx, *ev.Proof); err != nil {
		e.log().InfoContext(ctx, "chat click not verified", "err", err)
		return false
	}
	return true
}

// confirm files a confirm:task the requester pressed, on either transport.
func (e *Proposals) confirm(ctx context.Context, ev IncomingEvent) string {
	user := ev.Actor.User
	if e.Transport == TransportEvents && ev.Proof == nil {
		return e.tell(ctx, ev.Ref, user, "Not filed: this click could not be verified; press Confirm again.", "unverified")
	}
	v, err := CheckConfirm(*ev.Action, user, e.now(), e.ConfirmTTL)
	switch {
	case errors.Is(err, ErrNotRequester):
		return e.tell(ctx, ev.Ref, user, NotRequesterLine, "not_requester")
	case errors.Is(err, ErrConfirmExpired):
		return e.tell(ctx, ev.Ref, user, "Not filed: this confirmation expired; mention me again to re-plan it.", "expired")
	case err != nil:
		return e.tell(ctx, ev.Ref, user, "Not filed: this button no longer matches its card; mention me again.", "refused")
	}
	repo := ""
	if msg, err := e.Provider.Message(ctx, ev.Ref, ev.Action.MessageID); err == nil {
		var p Proposal
		if payloadOf(msg, ProposalEventType, &p) {
			repo = p.Repository
		}
	}
	req := ActionRequest{Provider: e.Provider.Name(), Transport: e.Transport, Action: ActionConfirmTask,
		Handoff: v.Handoff, PlanHash: v.PlanHash}
	if e.Transport == TransportEvents {
		req.Proof = ev.Proof
	} else {
		req.Transport = TransportSocket
		req.Workspace, req.User, req.Channel, req.Thread, req.Value = e.Workspace, user, ev.Ref.Channel, ev.Ref.Thread, ev.Action.Value
	}
	res, err := FileConfirmed(ctx, e.Broker, e.Threads, req, Filing{Ref: ev.Ref, Author: v.By, Filer: user, Repository: repo}, e.log())
	switch {
	case err != nil:
		e.log().WarnContext(ctx, "chat filing failed", "err", err)
		return e.tell(ctx, ev.Ref, user, "Not filed: the factory could not be reached; press Confirm again.", "error")
	case res.Result != "filed":
		return e.tell(ctx, ev.Ref, user, "Not filed: "+res.Result+".", res.Result)
	}
	if m, err := metaOf(FiledEventType, map[string]string{"repo": repo, "room": res.Room}); err == nil {
		if err := e.Provider.UpdateMessage(ctx, ev.Ref, ev.Action.MessageID, Message{Text: "Filed.", Meta: m}); err != nil {
			e.log().WarnContext(ctx, "chat card not closed", "err", err)
		}
	}
	return e.say(ctx, ev.Ref, filedLine(res, e.RoomsURL), "filed")
}

// filedLine names every filed issue and its room.
func filedLine(res ActionResult, roomsURL string) string {
	base := strings.TrimSuffix(roomsURL, "/")
	if len(res.Issues) < 2 {
		return fmt.Sprintf("Filed #%d. Room: %s/r/%s", res.Issue, base, res.Room)
	}
	parts := make([]string, len(res.Issues))
	for i, it := range res.Issues {
		parts[i] = fmt.Sprintf("#%d (%s/r/%s)", it.Issue, base, it.Room)
	}
	return fmt.Sprintf("Filed %d issues: %s", len(res.Issues), strings.Join(parts, ", "))
}
