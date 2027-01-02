// SPDX-License-Identifier: Apache-2.0

// Package slack is maku's Slack adapter (v5): a sponsored principal that plans and files tasks from a
// thread or a DM, a webhook subscriber that keeps the thread told, and the chat.Provider over Slack's
// Web API and Block Kit. It holds no signing secret: under the Events API the broker verifies every
// request (POST /api/chat/verify for edge events, the raw proof on every write), and under Socket Mode
// the broker takes the adapter's identity envelope. It never relays room text, and no reply, reaction
// or message ever decides anything.
package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/httpx"
)

const (
	slackAPI      = "https://slack.com/api/"
	maxSlackReply = 1 << 20
)

// Metadata is what the App attaches to its own messages (R23); Slack keeps it off the visible text.
// EventPayload is tagged: the App decodes it on demand by EventType, so a card and a draft share one
// message shape (v3.x Slack push approval §5). A draft's bytes on the wire do not change.
type Metadata struct {
	EventType    string          `json:"event_type"`
	EventPayload json.RawMessage `json:"event_payload"`
}

// ApprovalPayload is a card's metadata (§5): what finds the card again without a search scope.
type ApprovalPayload struct {
	ApprovalID string `json:"approvalId"`
	Class      string `json:"class"`
	Branch     string `json:"branch"`
}

// approvalEventType marks a card the App posted for an approval.
const approvalEventType = "factory_approval"

// actEventType marks a confirmation message the App posted for a stop or retry, and
// actClosedEventType marks one the App has already resolved or expired so a second press cannot
// act on it even after a restart.
const (
	actEventType       = "factory_act"
	actClosedEventType = "factory_act_closed"
)

// ActPayload is a stop, retry or answer confirmation's metadata: the action, the room it targets,
// the Slack user who asked for it (the only one who may confirm or cancel it), the exact answer
// text when Action is "answer", and its RFC 3339 ten-minute expiry.
type ActPayload struct {
	Action  string `json:"action"`
	Room    string `json:"room"`
	Presser string `json:"presser"`
	Text    string `json:"text,omitempty"`
	Ref     int64  `json:"ref,omitempty"`
	Expires string `json:"expires"`
	// Card is the pause card a loop Confirm was opened from (its ts), "" for any other Confirm: a
	// decision closes it, so its openers do not stay live.
	Card string `json:"card,omitempty"`
}

// MarkerPayload is the "Filed" line's tag: the repository that was filed and the room it started,
// so a thread that lost its map can still tell where the work went. Today's Filed lines carry the
// repository alone, which is why Room is optional — a decoder that required one would read every
// Filed line posted so far as a foreign message.
//
// Cancelled marks the line a Cancel wrote: the proposal closed without filing anything, so its thread
// has no room and no question to answer (CD25).
type MarkerPayload struct {
	Repo      string `json:"repo"`
	Room      string `json:"room,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// approvalPayload decodes the payload as a card's; false when it is anything else.
func (m *Metadata) approvalPayload() (ApprovalPayload, bool) {
	if m == nil || m.EventType != approvalEventType {
		return ApprovalPayload{}, false
	}
	var p ApprovalPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil {
		return ApprovalPayload{}, false
	}
	return p, true
}

// actPayload decodes the payload as a live stop or retry confirmation's; false when it is
// anything else (including an already-closed confirmation).
func (m *Metadata) actPayload() (ActPayload, bool) {
	if m == nil || m.EventType != actEventType {
		return ActPayload{}, false
	}
	var p ActPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil {
		return ActPayload{}, false
	}
	return p, true
}

// proposalPayload decodes the payload as the proposal the event type claims — the plan, the hash, its
// author and its revision — and only when the plan is the one the hash covers. False for anything
// else, which reads exactly as a foreign message already reads (CD20): the text is never parsed to
// recover a plan.
func (m *Metadata) proposalPayload() (ProposalPayload, bool) {
	p, ok := m.proposalTaggedPayload()
	if !ok || !proposalHashHolds(p) {
		return ProposalPayload{}, false
	}
	return p, true
}

// proposalTaggedPayload decodes the payload of a message that says it is a proposal, without requiring
// the hash to bind the plan. The ✅ fallback is the one caller: a proposal whose hash no longer holds
// is no proposal to file, but it is a message the person is looking at, so the filing path refuses it
// with its own line instead of reading it as a foreign message and saying nothing.
func (m *Metadata) proposalTaggedPayload() (ProposalPayload, bool) {
	if m == nil || m.EventType != proposalEventType {
		return ProposalPayload{}, false
	}
	var p ProposalPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil {
		return ProposalPayload{}, false
	}
	return p, true
}

// markerPayload decodes a Filed line's tag: the repository filed and the room it started, either of
// which may be absent on a line posted before this shape existed.
func (m *Metadata) markerPayload() (MarkerPayload, bool) {
	if m == nil || m.EventType != filedEventType {
		return MarkerPayload{}, false
	}
	var p MarkerPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil {
		return MarkerPayload{}, false
	}
	return p, true
}

// metaPayload marshals a payload the App builds itself. The error is returned rather than dropped:
// the payload is what finds the message again, so a caller that cannot tag must not post as if it
// had. Nothing the App builds today can fail to marshal; this is the barrier if one ever can.
func metaPayload(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("slackapp: slack: the message metadata: %w", err)
	}
	return raw, nil
}

// Message is a Slack message as the ✅ flow reads it (M9). User is who posted it: the App's own
// bot user for its drafts.
type Message struct {
	TS, ThreadTS, User, Text string
	Metadata                 *Metadata
}

// Slack is the Web API calls the App makes.
type Slack interface {
	// Thread is the thread's messages, oldest first, the parent included, with their metadata.
	Thread(ctx context.Context, channel, threadTS string) ([]Message, error)
	Post(ctx context.Context, channel, threadTS, text string, meta *Metadata) (ts string, err error)
	// PostCard posts text with Block Kit blocks: the approval card and the conversational design's
	// proposal message ride it, so Post's own wire bytes do not move.
	PostCard(ctx context.Context, channel, threadTS, text string, blocks json.RawMessage, meta *Metadata) (ts string, err error)
	// PostDMBlocks posts a 1:1 DM to userID with Block Kit blocks and optional metadata, returning
	// the DM channel id Slack opened (or reused) and the posted message's timestamp.
	PostDMBlocks(ctx context.Context, userID, text string, blocks json.RawMessage, meta *Metadata) (channelID, ts string, err error)
	// Update rewrites a message the App posted (chat.update), for a card that must turn inert. Slack
	// refuses a message the App does not own; the error carries Slack's code.
	Update(ctx context.Context, channel, ts, text string, blocks json.RawMessage) error
	// UpdateProposal rewrites the one proposal message in place, its metadata included (CD7, CD20):
	// an edit never reposts, and the message the App reads back is the whole proposal.
	UpdateProposal(ctx context.Context, channel, ts, text string, blocks json.RawMessage, meta *Metadata) error
	Message(ctx context.Context, channel, ts string) (Message, error)
	// PostEphemeral is a message only user sees, in channel (and threadTS, when set).
	PostEphemeral(ctx context.Context, channel, user, threadTS, text string) error
	// UserName is the user's handle and display name, for the link page only; "" when Slack does
	// not say.
	UserName(ctx context.Context, user string) (handle, display string, err error)
	// OpenView opens a Slack modal (views.open) for the interactive trigger_id.
	OpenView(ctx context.Context, triggerID string, view any) error
}

// Client is Slack's Web API over httpx. Token is read at use, so a rotated Secret applies.
type Client struct {
	BaseURL string // https://slack.com/api/ when empty
	Token   func() string
	HC      *http.Client // httpx.New in production
	Logger  *slog.Logger // Slack's error code on every failed call; discarded when nil

	defaultHCOnce sync.Once
	defaultHC     *http.Client
}

func (c *Client) log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.New(slog.DiscardHandler)
}

type slackAnswer struct {
	OK               bool   `json:"ok"`
	Error            string `json:"error"`
	Channel          string `json:"channel"`
	TS               string `json:"ts"`
	URL              string `json:"url"` // apps.connections.open's wss URL
	ResponseMetadata struct {
		NextCursor string `json:"next_cursor"`
	} `json:"response_metadata"`
	User *struct {
		Name    string `json:"name"`
		Profile struct {
			DisplayName string `json:"display_name"`
			RealName    string `json:"real_name"`
		} `json:"profile"`
	} `json:"user"`
	Messages []struct {
		TS       string `json:"ts"`
		ThreadTS string `json:"thread_ts"`
		User     string `json:"user"`
		Text     string `json:"text"`
		Metadata *struct {
			EventType    string          `json:"event_type"`
			EventPayload json.RawMessage `json:"event_payload"`
		} `json:"metadata"`
	} `json:"messages"`
}

// Post is chat.postMessage: no unfurling, the metadata attached when there is one.
func (c *Client) Post(ctx context.Context, channel, threadTS, text string, meta *Metadata) (string, error) {
	body := map[string]any{"channel": channel, "text": text, "unfurl_links": false, "unfurl_media": false}
	if threadTS != "" {
		body["thread_ts"] = threadTS
	}
	if meta != nil {
		body["metadata"] = meta
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat.postMessage"), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	a, err := c.do(req)
	if err != nil {
		return "", err
	}
	return a.TS, nil
}

// PostCard is chat.postMessage for a message that carries Block Kit blocks (§5, §6): the card's
// prose is its text, so a client without blocks still reads it. Separate from Post on purpose —
// Post's own call sites and the draft's wire bytes stay untouched.
func (c *Client) PostCard(ctx context.Context, channel, threadTS, text string, blocks json.RawMessage, meta *Metadata) (string, error) {
	body := map[string]any{"channel": channel, "text": text, "unfurl_links": false, "unfurl_media": false}
	if threadTS != "" {
		body["thread_ts"] = threadTS
	}
	if len(blocks) > 0 {
		body["blocks"] = blocks
	}
	if meta != nil {
		body["metadata"] = meta
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat.postMessage"), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	a, err := c.do(req)
	if err != nil {
		return "", err
	}
	return a.TS, nil
}

// PostDMBlocks is chat.postMessage addressed to userID, returning the DM channel id and message ts
// Slack answered so the caller can persist and thread follow-ups against the DM channel.
func (c *Client) PostDMBlocks(ctx context.Context, userID, text string, blocks json.RawMessage, meta *Metadata) (string, string, error) {
	body := map[string]any{"channel": userID, "text": text, "unfurl_links": false, "unfurl_media": false}
	if len(blocks) > 0 {
		body["blocks"] = blocks
	}
	if meta != nil {
		body["metadata"] = meta
	}
	a, err := c.postJSON(ctx, "chat.postMessage", body)
	if err != nil {
		return "", "", err
	}
	return a.Channel, a.TS, nil
}

// Update is chat.update (chat:write already covers it): it rewrites a message the App posted, in
// place. No metadata — an update is the App's own change to its own message, never a new tag — and
// no unfurling, as on Post. blocks replaces the message's own; empty leaves them as they are.
func (c *Client) Update(ctx context.Context, channel, ts, text string, blocks json.RawMessage) error {
	body := map[string]any{"channel": channel, "ts": ts, "text": text, "unfurl_links": false, "unfurl_media": false}
	if len(blocks) > 0 {
		body["blocks"] = blocks
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat.update"), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	_, err = c.do(req)
	return err
}

// UpdateProposal is chat.update for the proposal message (CD7, CD20): the App's own edit of its own
// message, carrying the metadata the message must hold afterwards. The blocks go when there are
// some, as on Update; the metadata is what makes the edited message still the proposal, so an edit
// that Slack refuses is the caller's to fall back from, never a silent repost.
func (c *Client) UpdateProposal(ctx context.Context, channel, ts, text string, blocks json.RawMessage, meta *Metadata) error {
	body := map[string]any{"channel": channel, "ts": ts, "text": text, "unfurl_links": false, "unfurl_media": false}
	if len(blocks) > 0 {
		body["blocks"] = blocks
	}
	if meta != nil {
		body["metadata"] = meta
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat.update"), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	_, err = c.do(req)
	return err
}

// PostEphemeral is chat.postEphemeral (chat:write): text that only user sees, never stored in the
// channel's history.
func (c *Client) PostEphemeral(ctx context.Context, channel, user, threadTS, text string) error {
	body := map[string]any{"channel": channel, "user": user, "text": text, "unfurl_links": false, "unfurl_media": false}
	if threadTS != "" {
		body["thread_ts"] = threadTS
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("chat.postEphemeral"), bytes.NewReader(raw)) //nolint:gosec // G704: the URL is a constant method name; the tainted values are the JSON body
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	_, err = c.do(req)
	return err
}

// UserName is users.info (users:read): the handle, unique in the workspace, and the profile's
// display name, else its real name (both set by the user). Without the scope Slack answers
// missing_scope, an error the caller shrugs off.
func (c *Client) UserName(ctx context.Context, user string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("users.info")+"?"+url.Values{"user": {user}}.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	a, err := c.do(req)
	if err != nil || a.User == nil {
		return "", "", err
	}
	display := strings.TrimSpace(a.User.Profile.DisplayName)
	if display == "" {
		display = strings.TrimSpace(a.User.Profile.RealName)
	}
	return strings.TrimSpace(a.User.Name), display, nil
}

// Message is conversations.replies for one ts (M9): the draft is a thread reply, which
// conversations.history never returns. The answer may also hold the thread's parent, so it keeps
// only the message whose ts is the one asked.
func (c *Client) Message(ctx context.Context, channel, ts string) (Message, error) {
	q := url.Values{"channel": {channel}, "ts": {ts}, "limit": {"1"}, "inclusive": {"true"}, "include_all_metadata": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("conversations.replies")+"?"+q.Encode(), nil)
	if err != nil {
		return Message{}, err
	}
	a, err := c.do(req)
	if err != nil {
		return Message{}, err
	}
	for _, m := range a.Messages {
		if m.TS != ts {
			continue
		}
		out := Message{TS: m.TS, ThreadTS: m.ThreadTS, User: m.User, Text: m.Text}
		if m.Metadata != nil {
			out.Metadata = &Metadata{EventType: m.Metadata.EventType, EventPayload: m.Metadata.EventPayload}
		}
		return out, nil
	}
	return Message{}, errors.New("slackapp: slack: the message is not in the answer")
}

const (
	threadPageSize = 200
	threadMaxPages = 5
)

// ErrThreadTooLong is a thread with more pages than Thread follows: its latest draft cannot be
// known, so nothing is edited or filed from it.
var ErrThreadTooLong = errors.New("slackapp: slack: the thread is too long")

// Thread is conversations.replies for a thread, followed over a few pages at most.
func (c *Client) Thread(ctx context.Context, channel, threadTS string) ([]Message, error) {
	var out []Message
	cursor := ""
	for range threadMaxPages {
		q := url.Values{"channel": {channel}, "ts": {threadTS}, "limit": {strconv.Itoa(threadPageSize)}, "include_all_metadata": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("conversations.replies")+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		a, err := c.do(req)
		if err != nil {
			return nil, err
		}
		for _, m := range a.Messages {
			msg := Message{TS: m.TS, ThreadTS: m.ThreadTS, User: m.User, Text: m.Text}
			if m.Metadata != nil {
				msg.Metadata = &Metadata{EventType: m.Metadata.EventType, EventPayload: m.Metadata.EventPayload}
			}
			out = append(out, msg)
		}
		if cursor = a.ResponseMetadata.NextCursor; cursor == "" {
			return out, nil
		}
	}
	return nil, ErrThreadTooLong
}

func (c *Client) url(method string) string {
	base := c.BaseURL
	if base == "" {
		base = slackAPI
	}
	return strings.TrimSuffix(base, "/") + "/" + method
}

// do sends the request with the client's token and decodes the answer; a non-ok answer is an error
// whose text is Slack's own code, never the token, and a 429 is a *retryAfterError carrying Slack's
// Retry-After. Every Web API call the adapter makes goes through it: the bot's, views.publish and
// Socket Mode's apps.connections.open with the app-level token.
func (c *Client) do(req *http.Request) (slackAnswer, error) {
	if c.Token == nil {
		return slackAnswer{}, errors.New("slackapp: slack: no token source")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token())
	hc := c.HC
	if hc == nil {
		c.defaultHCOnce.Do(func() {
			c.defaultHC = httpx.New(10*time.Second, nil)
		})
		hc = c.defaultHC
	}
	// The request's URL is c.url(<constant>) and its Authorization is the client's own token; a value
	// from a request body only ever reaches the JSON body, never the target.
	resp, err := hc.Do(req) //nolint:gosec // G704: see above
	if err != nil {
		return slackAnswer{}, fmt.Errorf("slackapp: slack: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		secs, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		return slackAnswer{}, &retryAfterError{method: path.Base(req.URL.Path), wait: time.Duration(max(secs, 0)) * time.Second}
	}
	raw, err := httpx.ReadBody(resp.Body, maxSlackReply)
	if err != nil {
		return slackAnswer{}, fmt.Errorf("slackapp: slack reply: %w", err)
	}
	var a slackAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, fmt.Errorf("slackapp: slack answered %d: %w", resp.StatusCode, err)
	}
	if !a.OK {
		c.log().Warn("slack call failed", "method", path.Base(req.URL.Path), "status", resp.StatusCode, "slack_error", a.Error)
		return a, fmt.Errorf("slackapp: slack: %s", a.Error)
	}
	return a, nil
}

// retryAfterError is a 429: the next call waits at least wait (Slack's Retry-After).
type retryAfterError struct {
	method string
	wait   time.Duration
}

func (e *retryAfterError) Error() string {
	return fmt.Sprintf("slackapp: slack: %s answered 429, retry after %v", e.method, e.wait)
}

// postJSON is a Web API call with a JSON body.
func (c *Client) postJSON(ctx context.Context, method string, body any) (slackAnswer, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return slackAnswer{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(method), bytes.NewReader(raw))
	if err != nil {
		return slackAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return c.do(req)
}

// PublishView is views.publish: view as userID's App Home tab.
func (c *Client) PublishView(ctx context.Context, userID string, view json.RawMessage) error {
	_, err := c.postJSON(ctx, "views.publish", map[string]any{"user_id": userID, "view": view})
	return err
}

// OpenView is views.open: opens view as a modal for the interaction identified by triggerID.
func (c *Client) OpenView(ctx context.Context, triggerID string, view any) error {
	_, err := c.postJSON(ctx, "views.open", map[string]any{"trigger_id": triggerID, "view": view})
	return err
}

// Pin is pins.add (pins:write): the message at ts pinned in channel.
func (c *Client) Pin(ctx context.Context, channel, ts string) error {
	raw, err := json.Marshal(map[string]string{"channel": channel, "timestamp": ts})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("pins.add"), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	_, err = c.do(req)
	return err
}

// isDM reports whether channel is a direct message's id (D…), which no channels: entry names.
func isDM(channel string) bool {
	return strings.HasPrefix(channel, "D") && channelRE.MatchString(channel)
}

// The Block Kit ids of a Confirm card (v5 §3.3): the bound text's section and the buttons' block.
const (
	boundBlockID   = "maku_text"
	confirmBlockID = "maku_confirm"
)

// slackUnescape undoes the three entity escapes Slack applies to message text when it echoes a
// message back, and only those: the broker undoes the same three before comparing (chatproof.go).
var slackUnescape = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">")

// kitText, kitBlock and kitButton are the Block Kit a card is drawn with: a section's text object,
// one block with its id, and an actions block's button.
type kitText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type kitBlock struct {
	Type     string      `json:"type"`
	BlockID  string      `json:"block_id,omitempty"`
	Text     *kitText    `json:"text,omitempty"`
	Elements []kitButton `json:"elements,omitempty"`
}

type kitButton struct {
	Type     string   `json:"type"`
	Text     *kitText `json:"text"`
	ActionID string   `json:"action_id"`
	Value    string   `json:"value"`
	Style    string   `json:"style,omitempty"`
}

// cardBlocks draws card: head as a mrkdwn section when set, the bound text as the one plain_text
// section whose block_id is maku_text (Slack escapes it, and the broker reads it back unescaped),
// then its buttons. A card with neither head nor bound text shows its fallback text.
func cardBlocks(head string, card chat.Card) (json.RawMessage, error) {
	var blocks []kitBlock
	if head == "" && card.BoundText == "" {
		head = card.Text
	}
	if head != "" {
		blocks = append(blocks, kitBlock{Type: "section", Text: &kitText{Type: "mrkdwn", Text: head}})
	}
	if card.BoundText != "" {
		blocks = append(blocks, kitBlock{Type: "section", BlockID: boundBlockID, Text: &kitText{Type: "plain_text", Text: card.BoundText}})
	}
	if len(card.Buttons) > 0 {
		btns := make([]kitButton, 0, len(card.Buttons))
		for _, b := range card.Buttons {
			btns = append(btns, kitButton{Type: "button", Text: &kitText{Type: "plain_text", Text: b.Label}, ActionID: b.ActionID, Value: b.Value, Style: b.Style})
		}
		blocks = append(blocks, kitBlock{Type: "actions", BlockID: confirmBlockID, Elements: btns})
	}
	return json.Marshal(blocks)
}

// echoBlock is one block of a message as a click echoes it: only what the bound text is read from.
type echoBlock struct {
	Type    string   `json:"type"`
	BlockID string   `json:"block_id"`
	Text    *kitText `json:"text"`
}

// boundTextOf is a message's bound text as a click echoes it: its one plain_text section whose
// block_id is maku_text, unescaped; false when it has none, or two.
func boundTextOf(blocks []echoBlock) (string, bool) {
	text, n := "", 0
	for _, b := range blocks {
		if b.BlockID != boundBlockID {
			continue
		}
		n++
		if b.Type != "section" || b.Text == nil || b.Text.Type != "plain_text" {
			return "", false
		}
		text = slackUnescape.Replace(b.Text.Text)
	}
	return text, n == 1
}

// ErrBadRef is a thread reference whose channel or thread is not one of Slack's ids: nothing is sent.
var ErrBadRef = errors.New("slack: not a Slack channel or thread id")

// Provider is chat.Provider over Slack's Web API (v5 §6.2): Client's calls on chat's types, a card
// drawn in Block Kit, and every channel id checked first — a public or private channel, or a DM
// (Bug #6). Events, when set, is the transport that delivers Slack's events (Socket Mode's runner or
// the Events API door); Run fails without one.
type Provider struct {
	Client *Client
	Events func(ctx context.Context, onEvent func(context.Context, chat.IncomingEvent)) error
}

var _ chat.Provider = (*Provider)(nil)

// Name is the provider's name as the broker knows it.
func (*Provider) Name() string { return "slack" }

func checkRef(ref chat.ThreadRef) error {
	if !channelRE.MatchString(ref.Channel) || (ref.Thread != "" && !tsRE.MatchString(ref.Thread)) {
		return ErrBadRef
	}
	return nil
}

// decodeMeta decodes chat's opaque Meta as Slack's message metadata; nil when there is none.
func decodeMeta(raw json.RawMessage) (*Metadata, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m Metadata
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("slack: message metadata: %w", err)
	}
	return &m, nil
}

// chatMessage is a Slack message on chat's type, its metadata kept opaque.
func chatMessage(m Message) chat.Message {
	out := chat.Message{ID: m.TS, Thread: m.ThreadTS, User: m.User, Text: m.Text}
	if m.Metadata != nil {
		out.Meta, _ = json.Marshal(m.Metadata) // two plain fields: cannot fail
	}
	return out
}

// PostMessage posts msg's text in ref's thread, with its metadata.
func (p *Provider) PostMessage(ctx context.Context, ref chat.ThreadRef, msg chat.Message) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	meta, err := decodeMeta(msg.Meta)
	if err != nil {
		return "", err
	}
	return p.Client.Post(ctx, ref.Channel, ref.Thread, msg.Text, meta)
}

// UpdateMessage rewrites the App's own message in place, its metadata included.
func (p *Provider) UpdateMessage(ctx context.Context, ref chat.ThreadRef, messageID string, msg chat.Message) error {
	if err := checkRef(ref); err != nil || !tsRE.MatchString(messageID) {
		return ErrBadRef
	}
	meta, err := decodeMeta(msg.Meta)
	if err != nil {
		return err
	}
	return p.Client.UpdateProposal(ctx, ref.Channel, messageID, msg.Text, json.RawMessage("[]"), meta)
}

// PostEphemeral is text only userID sees, in ref's thread.
func (p *Provider) PostEphemeral(ctx context.Context, ref chat.ThreadRef, userID, text string) error {
	if err := checkRef(ref); err != nil || !userRE.MatchString(userID) {
		return ErrBadRef
	}
	return p.Client.PostEphemeral(ctx, ref.Channel, userID, ref.Thread, text)
}

// PostCard posts card in ref's thread, never ephemeral: its text heads it when it is not the bound
// text itself, the bound text sits in maku_text, and its buttons follow.
func (p *Provider) PostCard(ctx context.Context, ref chat.ThreadRef, card chat.Card) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	head := card.Text
	if head == card.BoundText {
		head = ""
	}
	blocks, err := cardBlocks(head, card)
	if err != nil {
		return "", err
	}
	meta, err := decodeMeta(card.Meta)
	if err != nil {
		return "", err
	}
	return p.Client.PostCard(ctx, ref.Channel, ref.Thread, card.Text, blocks, meta)
}

// PinMessage pins the message in ref's channel.
func (p *Provider) PinMessage(ctx context.Context, ref chat.ThreadRef, messageID string) error {
	if err := checkRef(ref); err != nil || !tsRE.MatchString(messageID) {
		return ErrBadRef
	}
	return p.Client.Pin(ctx, ref.Channel, messageID)
}

// Message reads one message of ref's channel.
func (p *Provider) Message(ctx context.Context, ref chat.ThreadRef, messageID string) (chat.Message, error) {
	if err := checkRef(ref); err != nil || !tsRE.MatchString(messageID) {
		return chat.Message{}, ErrBadRef
	}
	m, err := p.Client.Message(ctx, ref.Channel, messageID)
	if err != nil {
		return chat.Message{}, err
	}
	return chatMessage(m), nil
}

// ThreadMessages reads ref's thread, oldest first.
func (p *Provider) ThreadMessages(ctx context.Context, ref chat.ThreadRef) ([]chat.Message, error) {
	if err := checkRef(ref); err != nil || ref.Thread == "" {
		return nil, ErrBadRef
	}
	ms, err := p.Client.Thread(ctx, ref.Channel, ref.Thread)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Message, 0, len(ms))
	for _, m := range ms {
		out = append(out, chatMessage(m))
	}
	return out, nil
}

// UserName is the user's handle and display name.
func (p *Provider) UserName(ctx context.Context, userID string) (string, string, error) {
	if !userRE.MatchString(userID) {
		return "", "", ErrBadRef
	}
	return p.Client.UserName(ctx, userID)
}

// ErrNoTransport is a Provider with no Events transport to run.
var ErrNoTransport = errors.New("slack: no transport delivers events")

// Run delivers Slack's events to onEvent until ctx ends, through Events.
func (p *Provider) Run(ctx context.Context, onEvent func(context.Context, chat.IncomingEvent)) error {
	if p.Events == nil {
		return ErrNoTransport
	}
	return p.Events(ctx, onEvent)
}
