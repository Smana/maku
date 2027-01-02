// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/webhook"
)

// Interactivity (v3.x Slack push approval §6, D11; v5): under the Events API, Slack's button presses
// come to the same door as its events (POST /slack/events, /slack/interactions its alias) and are
// told apart by content type; under Socket Mode they arrive over the WebSocket (SocketInteractive).
// The App holds no signing secret: a write click's raw request rides to its broker route as proof,
// any other click is verified by the broker first. No response_url is dialled (the App's egress stays
// slack.com), and nothing here decides anything: a press is handed to the broker's route as the App's
// principal, and the store keeps the single-decision fence (D7). What this file does own is the
// answer: the clicker alone is told, in one fixed line (card.go), what became of the press, and a
// recorded decision leaves the card inert behind it.

// The two action ids a card carries (§5), and the two a proposal message carries (CD7). No other
// press is read: the dispatcher accepts the union and each family decodes its own value.
const (
	// A card's two decisions are the write grammar's own ids (R3), valued as JSON (parseDecideValue).
	actionApprove = chat.ActionDecideApprove
	actionDeny    = chat.ActionDecideDeny
	// The stop and retry thread buttons, which only open a Confirm, and the Confirm's Cancel: all
	// adapter-local, never forwarded (R3). The Confirm itself is the grammar's confirm:<kind>.
	actionActCancel      = "factory_act_cancel"
	actionActStop        = "factory_act_stop"
	actionActRetry       = "factory_act_retry"
	actionActRetryDeeper = "factory_act_retry_deeper"
)

// The value's version prefix: the one part of a button's value the dispatcher reads, because both
// families write it (§5's card value is pressVersion|pressClass|<approvalId>|<branch>, CD7's proposal
// value is pressVersion|proposal|<hash>|<rev>) and everything after it belongs to the family whose
// action id the press carries. It is a literal, so a value the App did not write is refused rather
// than read as one of its own.
const (
	pressVersion = "v1"
	pressClass   = "forge.push"
)

// maxPressPayload bounds one interaction's payload: a card's value is under two hundred bytes, so
// this is Slack's own size for the message it re-sends plus room to spare.
const maxPressPayload = 64 << 10

// pressAnswerBound is how long the door may spend telling the clicker something before it answers
// §6 step 3's already-local outcome. Slack requires the press answered within three seconds, and the
// Slack client's own timeout is ten: without this, one slow chat.postEphemeral would hold the 200
// past Slack's window, Slack would retry a press the App has already read, and the clicker could see
// the line twice. Two seconds leaves the rest of the window for the signature, the parse and the
// counter.
const pressAnswerBound = 2 * time.Second

// approvalIDRE is an approval's id, a ULID: bridgeapi is its only producer. The decide route checks
// the same shape, and neither takes the other's word for it.
var approvalIDRE = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// interactionPayload is Slack's interactivity body as §6 names it: a closed struct, so a field Slack
// sends beyond these is never read.
type interactionPayload struct {
	Type                string `json:"type"`
	IsEnterpriseInstall bool   `json:"is_enterprise_install"`
	Team                struct {
		ID string `json:"id"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
		ActionTS string `json:"action_ts"`
		// SelectedOption is a static select's choice: its value stands where a button's is.
		SelectedOption struct {
			Value string `json:"value"`
		} `json:"selected_option"`
	} `json:"actions"`
	Container struct {
		MessageTS string `json:"message_ts"`
		ThreadTS  string `json:"thread_ts"`
	} `json:"container"`
	Message struct {
		TS       string      `json:"ts"`
		ThreadTS string      `json:"thread_ts"`
		Blocks   []echoBlock `json:"blocks"`
	} `json:"message"`
	TriggerID string `json:"trigger_id"`
}

// interaction is one press the App accepts: §6's shapes are already checked, and each family decodes
// its own value — the card's approval, branch and decision, or the proposal's hash and revision —
// from Value, never from the message's text.
type interaction struct {
	Team, User, Channel, MessageTS string
	// ThreadTS is the thread the pressed message is in, "" when Slack did not say.
	ThreadTS                  string
	ActionID, ActionTS, Value string
	// BoundText is the message's maku_text block as the click echoed it, unescaped; "" when none.
	BoundText string
	TriggerID string
	// Proof is the click's raw request when it came through the Events API door: the broker verifies
	// it on every write. nil on an unsigned transport.
	Proof *chat.RawProof
	// The card's own four, filled by approvalAction from Value: no other family reads them.
	Room, ApprovalID, Branch, Decision string
	// inline is a Socket Mode click, already in the worker that took its envelope: its family runs its
	// work in place (enqueueFor).
	inline bool
	// verified is a non-write click the Events API door already had the broker verify (R-B3): its
	// family does not ask again.
	verified bool
}

// event is the click as chat's core reads it, proof included: what Task 2's proposalClick takes.
func (in interaction) event() chat.IncomingEvent {
	transport := chat.TransportSocket
	if in.Proof != nil {
		transport = chat.TransportEvents
	}
	return chat.IncomingEvent{ID: in.ActionTS, Kind: chat.EventAction, Transport: transport,
		Ref:   chat.ThreadRef{Workspace: in.Team, Channel: in.Channel},
		Actor: chat.Actor{Workspace: in.Team, User: in.User}, MessageID: in.MessageTS,
		Action: &chat.ActionClick{ActionID: in.ActionID, Value: in.Value, MessageID: in.MessageTS, BoundText: in.BoundText, TriggerID: in.TriggerID},
		Proof:  in.Proof}
}

// handleInteraction is §6's second body shape of the one door: a write click (or modal submission)
// carries its raw request to the broker as proof, any other click is verified first (R-B3), and
// then the press is decided on and Slack told — never more than three seconds later, which is why
// the work is queued.
func (a *App) handleInteraction(w http.ResponseWriter, r *http.Request, body []byte, proof *chat.RawProof) {
	if a.handleViewSubmissionHTTP(w, r, body, proof) {
		return
	}
	ctx := r.Context()
	in, ok := a.acceptedPress(body)
	if !ok {
		a.count(ctx, "interactions", "ignored")
		w.WriteHeader(http.StatusOK)
		return
	}
	switch {
	case a.transport() != chat.TransportEvents:
		// The door is served only under the Events API (internal/app); a test drives it unsigned.
	case chat.IsWriteAction(in.ActionID):
		// A write is verified by the broker's action route, from these exact bytes (v5 §3.3). A click
		// that cannot pass there (a missing header, a stale timestamp) takes no queue slot here.
		if !a.freshProof(proof) {
			a.count(ctx, "interactions", "bad_signature")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		in.Proof = proof
	default:
		// R-B3: a click that writes nothing through the broker still acts here (a cancel, a pin, the
		// button that opens a Confirm), so it is proven Slack's first.
		if _, ok := a.verified(ctx, w, "interactions", proof); !ok {
			return
		}
		in.verified = true
	}
	switch outcome := a.dispatch(ctx, in); outcome {
	case "queued":
		// The worker answers for itself once it has run (§6 steps 5-7): the counter's outcome is
		// the decision's, not the door's.
		w.WriteHeader(http.StatusOK)
	case "busy":
		// Full or draining. Slack retries a non-2xx and the interaction's dedup key is forgotten,
		// so the retry is decided rather than read as a duplicate (F-10).
		a.count(ctx, "interactions", outcome)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	default:
		a.count(ctx, "interactions", outcome)
		w.WriteHeader(http.StatusOK)
	}
}

// proofSkew is how far a click's X-Slack-Request-Timestamp may stand from now: Slack's own window,
// which the broker's verifier holds too.
const proofSkew = 5 * time.Minute

// freshProof is a write click's pre-check before it is queued: both signature headers, and a timestamp
// within proofSkew of now. It proves nothing (the broker verifies the signature); it only keeps a click
// the broker must refuse from costing a worker and a broker call.
func (a *App) freshProof(p *chat.RawProof) bool {
	if p == nil || p.Headers["X-Slack-Signature"] == "" {
		return false
	}
	sec, err := strconv.ParseInt(p.Headers["X-Slack-Request-Timestamp"], 10, 64)
	if err != nil {
		return false
	}
	d := a.now().Sub(time.Unix(sec, 0))
	return d <= proofSkew && d >= -proofSkew
}

// acceptedPress reads one press from the body and applies §6 step 3's common checks: the shape of
// the click, the team, and a channel the App serves or a DM. Nothing of its meaning is read here.
func (a *App) acceptedPress(body []byte) (interaction, bool) {
	in, ok := parseInteraction(body)
	// One workspace: a Slack Connect peer's press carries its own team_id, as its events do.
	if !ok || !teamRE.MatchString(in.Team) || in.Team != a.TeamID {
		return interaction{}, false
	}
	if _, served := a.Channels[in.Channel]; !served && !isDM(in.Channel) {
		return interaction{}, false // a channel the App does not serve: the same silence an unknown event gets
	}
	return in, true
}

// dispatch hands an accepted press to the family whose action id it carries: §6 step 4's dedup and
// step 5's enqueue are that family's. Its return value is the door's own outcome — ignored,
// not_enabled, duplicate, busy, or queued, whose outcome the worker counts instead.
func (a *App) dispatch(ctx context.Context, in interaction) string {
	switch in.ActionID {
	case actionApprove, actionDeny:
		return a.approvalAction(ctx, in)
	case actionProposalConfirm, actionProposalPlanFirst, actionProposalCancel, actionProposalProfile, chat.ActionConfirmTask:
		// CD7's controls and the Confirm card's confirm:task: one family, the same door (proposalClick)
		return a.proposalAction(ctx, in)
	case chat.ActionConfirmStop, chat.ActionConfirmRetry, chat.ActionConfirmRetryDeeper, chat.ActionConfirmAnswer,
		actionActCancel, actionActStop, actionActRetry, actionActRetryDeeper,
		// The loop's Confirms (Phase 3) and the pause card's openers: the same family.
		chat.ActionPlanApprove, chat.ActionPlanRevise, chat.ActionPlanSplit, chat.ActionSplitAccept, chat.ActionSplitDecline,
		chat.ActionConfirmSteer, chat.ActionConfirmSteerEdit, chat.ActionConfirmSteerWithdraw, chat.ActionConfirmAmend,
		actionPlanApprove, actionPlanSplit, actionSplitAccept, actionSplitDecline:
		return a.actAction(ctx, in)
	case actionModalAnswer, actionModalPlanRevise, actionModalQueue:
		return a.modalOpenAction(ctx, in)
	case actionTeamDMMute:
		return a.teamDMMuteAction(ctx, in)
	}
	if isAdviceAction(in.ActionID) {
		return a.adviceAction(ctx, in)
	}
	return "ignored"
}

// approvalAction is the card's press (§6 steps 3-5): its value, the channel's approvals flag and its
// dedup key are this family's, decoded and read here rather than by the shared parser. A value this
// family cannot read is §6 step 3's ignored — 200, no broker call, no message — exactly as it was
// when the parser read it.
func (a *App) approvalAction(ctx context.Context, in interaction) string {
	v, ok := parseDecideValue(in.ActionID, in.Value)
	if !ok {
		return "ignored"
	}
	decision, ok := decisionOf(in.ActionID)
	if !ok {
		return "ignored"
	}
	in.Room, in.ApprovalID, in.Branch, in.Decision = v.Room, v.Approval, v.Branch, decision
	if !a.Channels[in.Channel].Approvals && in.Proof != nil {
		// No card with buttons was drawn here, and the click's bytes are unverified (C1): nothing is
		// said and nothing is asked of the broker.
		return "not_enabled"
	}
	if !a.Channels[in.Channel].Approvals || !chat.SignedDecisions(a.transport(), a.AllowUnsignedDecisions) {
		// Answered locally, with no broker call (§6 step 3, D12): approvals are off in this channel,
		// or Socket Mode is fail-closed without allowUnsignedDecisions, so no decide button was drawn.
		a.sayNotEnabled(ctx, in)
		return "not_enabled"
	}
	// §6 step 4: stable across Slack's retries of one press, so a retry answers 200 and does
	// nothing else. UX only, never correctness: the store records one decision per approval (D7).
	key := "i|" + in.ApprovalID + "/" + in.User + "/" + in.ActionID + "/" + in.ActionTS
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.decide(hctx, in))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

// sayNotEnabled tells the clicker alone where the decision lives, inside pressAnswerBound: the one
// Slack call the door makes, and so the one that must not outlast Slack's three seconds. A failed or
// timed-out answer is logged and dropped (§6 step 6): it is never retried, never enqueued as work,
// and never turns the press into a decision.
func (a *App) sayNotEnabled(ctx context.Context, in interaction) {
	actx, cancel := context.WithTimeout(ctx, pressAnswerBound)
	defer cancel()
	if err := a.Slack.PostEphemeral(actx, in.Channel, in.User, "", notEnabledLine(a.RoomsURL)); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
	}
}

// pageRoot is the rooms page's root, the only URL a refusal sends a person to: a click carries a
// channel and a message ts, and Threads maps room to thread only, so the App cannot name the room's
// own page here. The card's own context block carries it.
func (a *App) pageRoot() string {
	return strings.TrimSuffix(a.RoomsURL, "/")
}

// decide is the press's work, after the 200 (§6 steps 5-7): the one broker call, the answer the
// clicker alone sees, and — when the broker recorded a decision — the card made inert. Its return
// value is the counter's outcome, a bounded word and never a payload field:
//
//	approved, denied   -> decided
//	already_decided    -> duplicate
//	not_supported      -> not_supported
//	any other code     -> refused
//	no call, no answer -> error
//
// The answer is the one step that always runs: whatever the broker said, the person who pressed is
// told something true, and a press that decided nothing leaves the card's buttons where they were —
// the refusal lines themselves say to press again.
func (a *App) decide(ctx context.Context, in interaction) string {
	page := a.pageRoot()
	action := chat.ActionDecideDeny
	if in.Decision == codeApproved {
		action = chat.ActionDecideApprove
	}
	thread := cmp.Or(in.ThreadTS, in.MessageTS)
	req := a.actionRequest(in.Team, in.User, in.Channel, thread, action, in.Value, in.Proof)
	req.Room, req.Approval, req.Branch = in.Room, in.ApprovalID, in.Branch
	res, err := a.Broker.Decide(ctx, req)
	if in.Proof != nil {
		// Under the Events API the click is the broker's to verify (C1): until it answers a verified
		// outcome, nothing is read, said or edited.
		if err != nil {
			a.log().Warn("slack signed decide not answered", "err", err)
			return "error"
		}
		if signedSilent(res.Result) {
			a.log().Debug("slack click refused by the broker", "code", res.Result)
			return "unverified"
		}
	}
	if err != nil {
		a.log().Warn("slack decide failed", "err", err)
		a.answerPress(ctx, in, refusalLine("unavailable", in.User, page)) // false is already this outcome
		return "error"                                                    // D7: the store is the fence, so a press that never arrived decided nothing
	}
	outcome, line := outcomeOf(res.Result), answerLine(res.Result, in.User, page)
	told := a.answerPress(ctx, in, line)
	if outcome == "decided" {
		if err := a.inert(ctx, in, line); err != nil {
			a.log().Warn("card update failed", "approval", in.ApprovalID, "channel", in.Channel, "err", err)
			return "error" // the decision stands; the card still shows live buttons, which the alert names
		}
	}
	if !told {
		return "error"
	}
	return outcome
}

// outcomeOf is a closed code as the counter's bounded word (§6 step 2). Every refusal that is not a
// duplicate or a class the App never drew a card for is `refused`: the counter says whether the press
// landed, and the line says why it did not.
func outcomeOf(code string) string {
	switch code {
	case codeApproved, codeDenied:
		return "decided"
	case "already_decided":
		return "duplicate"
	case "not_supported":
		return "not_supported"
	}
	return "refused"
}

// answerPress tells the clicker alone, in the card's thread, what became of the press (§6 step 6): one
// chat.postEphemeral addressed to the id Slack signed the click with, always, success included. A
// failed answer is logged and dropped — never retried, never turned into a second press — and its
// false is the worker's `error`. The card and its thread come from the card path's one read
// (cardAt), so a press costs Slack one conversations.replies and no more.
func (a *App) answerPress(ctx context.Context, in interaction, line string) bool {
	_, thread := a.cardAt(ctx, in.Channel, in.MessageTS)
	if err := a.Slack.PostEphemeral(ctx, in.Channel, in.User, thread, line); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
		return false
	}
	return true
}

// inert takes the card's buttons off after a recorded decision (§6 step 7): the card becomes §5's
// inert form — the header, the fields and the clicker's own line — and its blocks are replaced
// wholesale, because a block list left as it is keeps the buttons. The fields and the room link come
// from the press, whose decide value names the room, the approval and the branch it bound.
// The class is the card's own constant — no card is drawn for another one. Blocks the App could not
// encode fall back to emptied ones: no button may survive.
func (a *App) inert(ctx context.Context, in interaction, line string) error {
	text, blocks := inertCard(webhook.Event{Room: in.Room, ApprovalID: in.ApprovalID, Branch: in.Branch}, a.RoomsURL, line)
	if blocks == nil {
		blocks = json.RawMessage("[]")
	}
	return a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks)
}

// parseInteraction reads Slack's interactivity body — the form already verified — into one press:
// one payload field under 64 KiB, block_actions from a person in a channel, one action whose id is
// one of the two families' and whose value carries the version prefix. Nothing of the value's class
// is read here: that is each family's own decode (approvalAction, proposalAction), and a value one
// family cannot read is its refusal rather than this parser's. false is §6 step 3's "anything else":
// 200 ignored, no broker call, no message.
func parseInteraction(body []byte) (interaction, bool) {
	q, err := url.ParseQuery(string(body))
	if err != nil {
		return interaction{}, false
	}
	payloads := q["payload"]
	if len(payloads) != 1 || payloads[0] == "" || len(payloads[0]) > maxPressPayload {
		return interaction{}, false
	}
	var p interactionPayload
	if json.Unmarshal([]byte(payloads[0]), &p) != nil || p.Type != "block_actions" || p.IsEnterpriseInstall ||
		len(p.Actions) != 1 {
		return interaction{}, false
	}
	act := p.Actions[0]
	if act.Value == "" {
		act.Value = act.SelectedOption.Value
	}
	if !userRE.MatchString(p.User.ID) || !channelRE.MatchString(p.Channel.ID) || !tsRE.MatchString(act.ActionTS) {
		return interaction{}, false
	}
	// A grammar button's value is the JSON chat.ButtonValue writes (R3); an adapter-local one carries
	// the version prefix, or a decision's JSON, which its family then refuses with its own line (the
	// split: a value is read inside the family its id belongs to). Anything else is refused here.
	isJSON, versioned := strings.HasPrefix(act.Value, "{"), strings.HasPrefix(act.Value, pressVersion+"|")
	isMuteRoom := act.ActionID == actionTeamDMMute && roomRE.MatchString(act.Value)
	if !knownAction(act.ActionID) || (chat.IsWriteAction(act.ActionID) && !isJSON) || (!isJSON && !versioned && !isMuteRoom) {
		return interaction{}, false
	}
	ts := messageTSOf(p)
	if ts == "" {
		return interaction{}, false
	}
	thread := p.Container.ThreadTS
	if thread == "" {
		thread = p.Message.ThreadTS
	}
	if !tsRE.MatchString(thread) {
		thread = ""
	}
	bound, _ := boundTextOf(p.Message.Blocks)
	return interaction{Team: p.Team.ID, User: p.User.ID, Channel: p.Channel.ID, MessageTS: ts, ThreadTS: thread,
		ActionID: act.ActionID, ActionTS: act.ActionTS, Value: act.Value, BoundText: bound, TriggerID: p.TriggerID}, true
}

// knownAction is the union the common checks accept: the write grammar, the proposal's controls
// (CD7), the act lines' openers and Cancel, and the pause card's openers. Any other id is §6 step 3's
// ignored, as it always was.
func knownAction(actionID string) bool {
	switch actionID {
	case actionProposalConfirm, actionProposalPlanFirst, actionProposalCancel, actionProposalProfile,
		actionActCancel, actionActStop, actionActRetry, actionActRetryDeeper,
		actionPlanApprove, actionPlanSplit, actionSplitAccept, actionSplitDecline,
		actionModalAnswer, actionModalPlanRevise, actionModalQueue,
		actionTeamDMMute:
		return true
	}
	if isAdviceAction(actionID) {
		return true
	}
	return chat.IsWriteAction(actionID)
}

// decisionOf maps a card's action ids, legacy and grammar, to §1's decision values.
func decisionOf(actionID string) (string, bool) {
	switch actionID {
	case actionApprove:
		return "approved", true
	case actionDeny:
		return "denied", true
	}
	return "", false
}

// messageTSOf names the message the press was made on (§6 step 3, review focus 3). The container's
// message_ts is the message Slack rendered the press from, so it names the card whenever it is
// there; Slack's own payload does not promise it, so an absent container falls back to message.ts
// rather than refusing the click. Two disagreeing timestamps are not averaged or guessed between:
// the one that names the card wins. Neither present is not a press at all.
func messageTSOf(p interactionPayload) string {
	ts := p.Container.MessageTS
	if ts == "" {
		ts = p.Message.TS
	}
	if !tsRE.MatchString(ts) {
		return ""
	}
	return ts
}
