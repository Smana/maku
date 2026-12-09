// SPDX-License-Identifier: Apache-2.0

// Package chat is the provider-agnostic chat core (v5 §4, §6.2): the shapes a chat adapter speaks in
// (threads, actors, events, messages, cards and the provider's raw proof), the Provider interface an
// adapter implements, the write grammar's action ids, the pure Confirm rules, and the broker client
// for /mcp and /api/chat/*. It imports no provider SDK and no Kubernetes package: a provider lives in
// its own subpackage (internal/chat/slack) and maps itself onto these types.
package chat

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"
)

// The transports a provider's events arrive over. Socket is unsigned (Slack Socket Mode): the broker
// takes the adapter's identity envelope. Events is signed (Slack's Events API): the broker verifies
// the provider's raw bytes and the adapter never holds the signing secret.
const (
	TransportSocket = "socket"
	TransportEvents = "events"
)

// The write grammar (v5 §3.3, the broker's chatActions): the only action ids sent to /api/chat/*, a
// closed set per route. Adapter-local controls (cancel, workflow pin, plan-first, the buttons that
// open a Confirm) keep their own provider ids and are never forwarded.
const (
	ActionConfirmStop          = "confirm:stop"
	ActionConfirmAnswer        = "confirm:answer"
	ActionConfirmSteer         = "confirm:steer"
	ActionConfirmSteerEdit     = "confirm:steer_edit"
	ActionConfirmSteerWithdraw = "confirm:steer_withdraw"
	ActionConfirmAmend         = "confirm:amend"
	ActionConfirmRetry         = "confirm:retry"
	ActionConfirmRetryDeeper   = "confirm:retry_deeper"
	ActionDecideApprove        = "decide:approve"
	ActionDecideDeny           = "decide:deny"
	ActionPlanApprove          = "plan:approve"
	ActionPlanRevise           = "plan:revise"
	ActionPlanSplit            = "plan:split"
	ActionSplitAccept          = "split:accept"
	ActionSplitDecline         = "split:decline"
	ActionConfirmTask          = "confirm:task"
)

// WriteActions is the whole grammar, in the order above.
var WriteActions = []string{ActionConfirmStop, ActionConfirmAnswer, ActionConfirmSteer, ActionConfirmSteerEdit,
	ActionConfirmSteerWithdraw, ActionConfirmAmend,
	ActionConfirmRetry, ActionConfirmRetryDeeper, ActionDecideApprove, ActionDecideDeny, ActionPlanApprove,
	ActionPlanRevise, ActionPlanSplit, ActionSplitAccept, ActionSplitDecline, ActionConfirmTask}

// IsWriteAction reports whether id is one of the grammar's action ids.
func IsWriteAction(id string) bool { return slices.Contains(WriteActions, id) }

// NeedsRequester reports whether a button with id carries "by" and is held to confirmTTL: every write
// but a decision, which any maintainer may press and whose approval has its own expiry.
func NeedsRequester(id string) bool {
	return IsWriteAction(id) && id != ActionDecideApprove && id != ActionDecideDeny
}

// ThreadRef names one conversation: a workspace, a channel (or DM), and the thread in it ("" for the
// channel's top level).
type ThreadRef struct {
	Workspace string
	Channel   string
	Thread    string
}

// Actor is the person an event came from, in their provider's ids.
type Actor struct {
	Workspace string
	User      string
}

// The kinds of IncomingEvent.
const (
	EventMention    = "mention"     // the App was mentioned
	EventMessage    = "message"     // a message in a thread or DM the App reads
	EventAction     = "action"      // a button or select on one of the App's messages
	EventReaction   = "reaction"    // a reaction added to a message
	EventHomeOpened = "home_opened" // the App's home was opened
)

// IncomingEvent is one provider event, as the adapter's handlers read it on both transports. ID is the
// provider's own id, the dedup key. Proof is the provider's raw request under a signed transport and
// nil under an unsigned one.
type IncomingEvent struct {
	ID        string
	Kind      string
	Transport string
	Ref       ThreadRef
	Actor     Actor
	MessageID string // the message the event is on: the mention, the reply, the reacted or clicked message
	Text      string
	Reaction  string
	Action    *ActionClick
	Proof     *RawProof
}

// ActionClick is one button press: the action id, the value the button carried, the message it was
// on, when that message was posted (what confirmTTL is measured from) and the text the message's one
// bound block showed (Slack: the maku_text section), "" when it had none.
type ActionClick struct {
	ActionID  string
	Value     string
	MessageID string
	MessageAt time.Time
	BoundText string
	TriggerID string
}

// Message is one message as the core reads and writes it. Meta is the provider's message metadata,
// opaque to the core (R4): the adapter decodes its own.
type Message struct {
	ID     string
	Thread string
	User   string
	Bot    bool
	Text   string
	Meta   json.RawMessage
}

// Card is an interactive message: its fallback text, the one text it binds (BoundText, rendered by
// the provider in its bound block, Slack's maku_text section in plain_text), and its buttons. A
// Confirm card is posted in the thread, never ephemeral.
type Card struct {
	Text      string
	BoundText string
	Buttons   []Button
	Meta      json.RawMessage
}

// The styles a button may have.
const (
	StylePrimary = "primary"
	StyleDanger  = "danger"
)

// Button is one button: its action id, its label, the value the provider echoes on a click, and its
// style ("" for the default).
type Button struct {
	ActionID string
	Label    string
	Value    string
	Style    string
}

// RawProof is a provider request exactly as the provider sent it: the headers the broker verifies
// and the raw bytes. It marshals as the broker's ChatProofEnvelope.
type RawProof struct {
	Headers map[string]string
	Body    []byte
}

// MarshalJSON is the broker's proof envelope: {"headers": …, "rawBodyBase64": …}.
func (p RawProof) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Headers       map[string]string `json:"headers"`
		RawBodyBase64 string            `json:"rawBodyBase64"`
	}{p.Headers, base64.StdEncoding.EncodeToString(p.Body)})
}

// ConfirmPayload is the one signed button value (v5 §3.3), each key present only where it applies:
// the room; a decision's approval and branch; a filing's handoff and planHash; th, the bound text's
// hash; by, the requester the card was posted for; n, the Confirm card's own nonce, so two cards of the
// same act and text are two values (the broker keys an unsigned click's idempotency on the value).
type ConfirmPayload struct {
	Room     string `json:"room,omitempty"`
	Approval string `json:"approval,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Handoff  string `json:"handoff,omitempty"`
	PlanHash string `json:"planHash,omitempty"`
	Ref      int64  `json:"ref,omitempty"`
	TH       string `json:"th,omitempty"`
	By       string `json:"by,omitempty"`
	Nonce    string `json:"n,omitempty"`
}
