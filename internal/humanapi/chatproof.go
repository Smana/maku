// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/metrics"
)

// The broker-authoritative chat proof (v5 §3, §6.1): what stops a compromised chat adapter from
// forging an approval or rewriting a confirmed text. The adapter holds a sponsored token that is
// trusted to relay a person's click, never to invent one. Under a signed transport (Slack's Events
// API) the broker alone holds the signing secret: it verifies the provider's signature over the raw
// bytes, fences replays in Postgres, reads the actor and the action from the verified bytes only,
// and binds any free text to the hash the signed button carries. Under an unsigned transport
// (Slack Socket Mode) a forge.push decision fails closed unless the operator opted in.

// chatVerifyPath is the edge route, registered only when a provider runs a signed transport.
const chatVerifyPath = "/api/chat/verify"

// chatRawBodyMax caps a provider's raw body: Slack's own requests are a few KiB.
const chatRawBodyMax = 1 << 20

// chatEnvelopeMax caps an action route's envelope: the raw body in base64 (4/3 of chatRawBodyMax)
// plus the text and the identity fields.
const chatEnvelopeMax = 2 << 20

// chatSkew is the provider timestamp's window either side of the broker's clock: Slack's ±5 min.
const chatSkew = 5 * time.Minute

// ChatActionKind is what an action route does: the route's own constant, never the adapter's claim.
// It is also the action label of rooms_chat_actions_total.
type ChatActionKind string

// The action routes' kinds (v5 §1.2, §3.3).
const (
	ChatDecide ChatActionKind = "decide"
	ChatPlan   ChatActionKind = "plan"
	ChatSplit  ChatActionKind = "split"
	ChatAnswer ChatActionKind = "answer"
	ChatStop   ChatActionKind = "stop"
	ChatRetry  ChatActionKind = "retry"
	ChatSteer  ChatActionKind = "steer"
	ChatAmend  ChatActionKind = "amend"
	// ChatTask files a confirmed handoff plan (POST /api/chat/tasks).
	ChatTask ChatActionKind = "task"
)

// chatTextKinds always carry user-authored free text, so their signed button must bind it. A plan
// revise carries text too: any request with text is bound, whatever its kind.
var chatTextKinds = map[ChatActionKind]bool{ChatAnswer: true, ChatSteer: true, ChatAmend: true}

// VerifiedAction is the broker-authoritative action: under a signed transport every field comes
// from the cryptographically verified provider payload, never from adapter-supplied JSON fields.
type VerifiedAction struct {
	Provider    string // "slack" | "teams" | "matrix"
	WorkspaceID string // Slack team_id | Teams tenant_id | Matrix homeserver
	ChannelID   string // Slack channel/DM | Teams conversation_id | Matrix room_id
	ThreadID    string // Slack thread_ts | Teams replyToId | Matrix thread_root_event_id
	UserID      string // Slack U... | Teams AAD objectId | Matrix @user:server
	ActionID    string // e.g. "confirm:steer", "decide:approve", "plan:approve"
	Value       []byte // provider-echoed button/card payload (holds handoffID/planHash/textHash/approvalID)
	ReplayKey   string // deterministic unique key inserted into chat_replay_fence; empty when unsigned
	Signed      bool   // true when cryptographically verified by the broker; false on unsigned transports
	// MessageAt is when the clicked card was posted, read from the signed payload: what confirmTTL is
	// measured from. Zero when unsigned or unreadable.
	MessageAt time.Time
	// SignedAt is the provider's signed request timestamp (Slack's X-Slack-Request-Timestamp): what
	// the replay fence's expiry follows. Zero when unsigned.
	SignedAt time.Time
	// BoundText is the text the clicked card displayed in its one bound block (Slack: the section
	// whose block_id is maku_text, plain_text, Slack's three entity escapes undone), read from the
	// signed snapshot of the message; Bound says the card had exactly one such block. Neither is set
	// under an unsigned transport, where nothing is proven.
	BoundText string
	Bound     bool
}

// RawProof is a provider request as the provider sent it: its headers and its exact bytes.
type RawProof struct {
	Header http.Header
	Body   []byte
}

// ProviderConfig is one chat provider's settings as the broker verifies them, derived from
// human.chat.providers.<name>.
type ProviderConfig struct {
	Name                   string // the provider: "slack"
	Principal              string // the sponsored principal the adapter acts as: "system:slack-app"
	WorkspaceID            string // the one workspace whose users are this broker's
	Transport              string // config.ChatTransportSocket or config.ChatTransportEvents
	SigningSecretFile      string // read at every verification, so a rotation needs no restart
	AllowUnsignedDecisions bool   // a forge.push decision over an unsigned transport (SS4)
	AllowPrivateRepos      bool   // Lock 3: a private repository may be filed from this provider (v5 §2.2)
}

// ProofVerifier is one provider's cryptographic check. VerifyEdge answers a non-action event's
// workspace; VerifyAction answers the action its verified bytes name. Both refuse with the closed
// chat proof codes.
type ProofVerifier interface {
	Provider() string
	VerifyEdge(ctx context.Context, cfg ProviderConfig, proof RawProof) (workspaceID string, err error)
	VerifyAction(ctx context.Context, cfg ProviderConfig, proof RawProof) (VerifiedAction, error)
}

// ChatReplayStore is the durable replay fence; *store.Store has it.
type ChatReplayStore interface {
	// RecordChatReplay fences key; signedAt is the request's signed timestamp, which the row's
	// expiry follows.
	RecordChatReplay(ctx context.Context, provider, workspace, key string, signedAt, now time.Time) (inserted bool, err error)
}

// ChatProof is the verifier registry: the configured providers, each provider's verifier by name,
// and the fence. Every action route calls VerifyAction (through Server.chatAction) before any side
// effect.
type ChatProof struct {
	Providers []ProviderConfig
	Verifiers map[string]ProofVerifier
	Replay    ChatReplayStore
	Metrics   *metrics.Set
	Now       func() time.Time
	Logger    *slog.Logger
	// ConfirmTTL is how long a signed Confirm card stays clickable (human.chat.intents.confirmTTL);
	// zero takes config.DefaultConfirmTTL.
	ConfirmTTL time.Duration
}

// ChatProofEnvelope is an action request's proof: the provider's headers and its raw body in base64.
type ChatProofEnvelope struct {
	Headers       map[string]string `json:"headers"`
	RawBodyBase64 string            `json:"rawBodyBase64"`
}

// ChatActionRequest is the envelope every /api/chat/* action route reads (v5 §3.3). Under a signed
// transport only Provider, Transport, Room, Approval, Branch, Handoff, PlanHash, Text and Proof are
// read, and the target fields must equal what the signed value names: Workspace, User, Channel,
// Thread, Action and Value are the unsigned transport's identity envelope and are ignored.
type ChatActionRequest struct {
	Provider  string `json:"provider"`
	Transport string `json:"transport"`
	Room      string `json:"room,omitempty"`
	// Approval and Branch are a decision's target: the approval's id and the branch hint it binds.
	Approval string `json:"approval,omitempty"`
	Branch   string `json:"branch,omitempty"`
	// Handoff and PlanHash are a filing's target: the stored handoff and the hash of the plan the
	// card showed (POST /api/chat/tasks).
	Handoff   string             `json:"handoff,omitempty"`
	PlanHash  string             `json:"planHash,omitempty"`
	Ref       int64              `json:"ref,omitempty"`
	Action    string             `json:"action,omitempty"`
	Text      string             `json:"text,omitempty"`
	Workspace string             `json:"workspace,omitempty"`
	User      string             `json:"user,omitempty"`
	Channel   string             `json:"channel,omitempty"`
	Thread    string             `json:"thread,omitempty"`
	Value     string             `json:"value,omitempty"`
	Proof     *ChatProofEnvelope `json:"proof,omitempty"`
}

// chatProofError is a closed refusal: the status and code a route answers, and the result label
// rooms_chat_proof_total counts it under. cause is logged, never answered.
type chatProofError struct {
	Status int
	Code   string
	result string
	cause  error
}

func (e *chatProofError) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.cause.Error()
	}
	return e.Code
}

func (e *chatProofError) Unwrap() error { return e.cause }

// The closed refusals. proof_required is the downgrade: a request that claims a weaker transport
// than the one the provider is configured with.
var (
	errChatForbidden         = &chatProofError{Status: http.StatusForbidden, Code: "forbidden"}
	errChatMalformed         = &chatProofError{Status: http.StatusBadRequest, Code: "bad_request", result: "malformed"}
	errChatTooLarge          = &chatProofError{Status: http.StatusRequestEntityTooLarge, Code: "too_large", result: "too_large"}
	errChatInvalidSignature  = &chatProofError{Status: http.StatusUnauthorized, Code: "invalid_signature", result: "invalid_sig"}
	errChatStale             = &chatProofError{Status: http.StatusUnauthorized, Code: "stale_timestamp", result: "stale"}
	errChatWorkspace         = &chatProofError{Status: http.StatusForbidden, Code: "workspace_mismatch", result: chatNotPermitted}
	errChatAction            = &chatProofError{Status: http.StatusForbidden, Code: "action_mismatch", result: "action_mismatch"}
	errChatReplay            = &chatProofError{Status: http.StatusConflict, Code: "replay_detected", result: "replay"}
	errChatTextHash          = &chatProofError{Status: http.StatusBadRequest, Code: "text_hash_mismatch", result: "text_hash_mismatch"}
	errChatProofRequired     = &chatProofError{Status: http.StatusForbidden, Code: "proof_required", result: "downgrade_refused"}
	errChatUnsignedDecisions = &chatProofError{Status: http.StatusForbidden, Code: "unsigned_decisions_disabled", result: "unsigned_refused"}
	errChatUnavailable       = &chatProofError{Status: http.StatusServiceUnavailable, Code: "unavailable", result: "unavailable"}
)

// chatUnavailable is the retryable refusal, carrying the cause for the log.
func chatUnavailable(cause error) error {
	e := *errChatUnavailable
	e.cause = cause
	return &e
}

// TextHash is the free-text binding a Confirm button's signed value carries as "th":
// intent.ConfirmHash, the one definition.
func TextHash(text string) string { return intent.ConfirmHash(text) }

// provider is the provider whose sponsored principal principal is, and its verifier.
func (c *ChatProof) provider(principal string) (ProviderConfig, ProofVerifier, bool) {
	for _, p := range c.Providers {
		if p.Principal == principal {
			v, ok := c.Verifiers[p.Name]
			return p, v, ok
		}
	}
	return ProviderConfig{}, nil, false
}

// edge reports whether any provider runs a signed transport: only then is /api/chat/verify served.
func (c *ChatProof) edge() bool {
	for _, p := range c.Providers {
		if p.Transport == config.ChatTransportEvents {
			return true
		}
	}
	return false
}

func (c *ChatProof) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *ChatProof) logger() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// counted records one verification's result and logs a refusal: the provider, the transport, the
// kind and the closed result, never a body, a signature, a user or a text.
func (c *ChatProof) counted(ctx context.Context, cfg ProviderConfig, kind ChatActionKind, err error) {
	result := "ok"
	var pe *chatProofError
	if errors.As(err, &pe) {
		result = pe.result
	} else if err != nil {
		result = "unavailable"
	}
	c.countedResult(ctx, cfg, kind, result, err)
}

// chatRouteRefusals are the codes an action route refuses with after VerifyAction passed, each one
// of rooms_chat_proof_total's results (v5 §3.3 step 4 and 5): the signed value binds another
// target, room or thread, another user, a card older than confirmTTL, or a card that showed another
// text than the one the broker acts on.
var chatRouteRefusals = map[string]bool{chatTargetMismatch: true, chatActionMismatch: true, chatNotRequester: true,
	chatConfirmExpired: true, chatTextHashMismatch: true}

// settle counts a verified action once its route has answered code: the route's own refusal when
// it is one of chatRouteRefusals, else ok. Every other answer counts ok, the route's post-proof
// refusals (bad_request, secret_detected, not_linked, ...) included: the proof and its binding
// passed, and rooms_chat_actions_total carries the route's outcome. VerifyAction counts only its
// refusals, so every request is counted once; a route that calls VerifyAction calls settle with its
// answer.
func (c *ChatProof) settle(ctx context.Context, principal string, kind ChatActionKind, code string) {
	cfg, _, ok := c.provider(principal)
	if !ok {
		return
	}
	result := "ok"
	if chatRouteRefusals[code] {
		result = code
	}
	c.countedResult(ctx, cfg, kind, result, nil)
}

// countedResult is counted for a result already closed; err, when set, is logged as the cause of
// an unavailable result.
func (c *ChatProof) countedResult(ctx context.Context, cfg ProviderConfig, kind ChatActionKind, result string, err error) {
	if c.Metrics != nil {
		c.Metrics.ChatProof(ctx, cfg.Name, cfg.Transport, result)
	}
	switch result {
	case "ok":
	case "unavailable":
		c.logger().WarnContext(ctx, "chat proof unavailable", "provider", cfg.Name, "transport", cfg.Transport,
			"action", string(kind), "error", err)
	default:
		c.logger().InfoContext(ctx, "chat proof refused", "provider", cfg.Name, "transport", cfg.Transport,
			"action", string(kind), "reason", result)
	}
}

// VerifyEdge verifies a non-action provider event for principal's provider and answers its
// workspace. It writes no fence row: a provider retries a slow ACK with the same bytes.
func (c *ChatProof) VerifyEdge(ctx context.Context, principal string, proof RawProof) (string, error) {
	cfg, v, ok := c.provider(principal)
	if !ok {
		return "", errChatForbidden
	}
	var ws string
	var err error
	if cfg.Transport != config.ChatTransportEvents {
		err = errChatProofRequired
	} else {
		ws, err = v.VerifyEdge(ctx, cfg, proof)
	}
	c.counted(ctx, cfg, "", err)
	return ws, err
}

// VerifyAction is the strict pipeline every action route runs before any side effect (v5 §3.3):
// the transport policy, the provider's proof, the route's kind against the verified action, the
// durable replay fence and the signed text binding. kind is the route's constant. The error is a
// closed refusal the route answers with writeChatRefusal. A refusal is counted here; a verified
// request is counted by the route's settle, with its answer.
func (c *ChatProof) VerifyAction(ctx context.Context, principal string, kind ChatActionKind, req ChatActionRequest) (VerifiedAction, error) {
	cfg, v, ok := c.provider(principal)
	if !ok {
		return VerifiedAction{}, errChatForbidden
	}
	va, err := c.verifyAction(ctx, cfg, v, kind, req)
	if err != nil {
		// Only the refusal: a verified request is counted once its route has answered (settle).
		c.counted(ctx, cfg, kind, err)
		return VerifiedAction{}, err
	}
	return va, nil
}

func (c *ChatProof) verifyAction(ctx context.Context, cfg ProviderConfig, v ProofVerifier, kind ChatActionKind,
	req ChatActionRequest) (VerifiedAction, error) {
	if req.Provider == "" {
		return VerifiedAction{}, errChatMalformed
	}
	// Another provider than the caller's own is refused before the proof is read (v5 §1.2), and so
	// is another workspace under socket, where the envelope's workspace is the claim the route acts
	// on. Under events the top-level workspace is ignored (§3.3): the verified team is checked.
	workspace := req.Workspace
	if cfg.Transport == config.ChatTransportEvents {
		workspace = ""
	}
	if !inChatScope(cfg, req.Provider, workspace) {
		return VerifiedAction{}, errChatNotPermitted
	}
	switch cfg.Transport {
	case config.ChatTransportEvents:
		if req.Transport != config.ChatTransportEvents {
			// An events install never accepts an unsigned request: no downgrade, whatever else is set.
			return VerifiedAction{}, errChatProofRequired
		}
		return c.signedAction(ctx, cfg, v, kind, req)
	case config.ChatTransportSocket:
		if req.Transport != config.ChatTransportSocket {
			// A claimed signed transport the broker holds no secret for proves nothing.
			return VerifiedAction{}, errChatProofRequired
		}
		return unsignedAction(cfg, kind, req)
	default:
		return VerifiedAction{}, chatUnavailable(errors.New("provider transport is neither socket nor events"))
	}
}

// signedAction verifies the proof, then checks the verified action against the route, fences the
// replay key and binds the text. The fence is written before the text check, as §3.3 orders them:
// a refused click is spent either way.
func (c *ChatProof) signedAction(ctx context.Context, cfg ProviderConfig, v ProofVerifier, kind ChatActionKind,
	req ChatActionRequest) (VerifiedAction, error) {
	proof, err := req.Proof.raw()
	if err != nil {
		return VerifiedAction{}, err
	}
	va, err := v.VerifyAction(ctx, cfg, proof)
	if err != nil {
		return VerifiedAction{}, err
	}
	if !chatActionMatches(va.ActionID, kind) {
		return VerifiedAction{}, errChatAction
	}
	if c.Replay == nil || va.ReplayKey == "" {
		return VerifiedAction{}, chatUnavailable(errors.New("no replay fence"))
	}
	inserted, err := c.Replay.RecordChatReplay(ctx, cfg.Name, va.WorkspaceID, va.ReplayKey, va.SignedAt, c.now())
	if err != nil {
		return VerifiedAction{}, chatUnavailable(err)
	}
	if !inserted {
		return VerifiedAction{}, errChatReplay
	}
	if err := checkTextHash(kind, va, req.Text); err != nil {
		return VerifiedAction{}, err
	}
	return va, nil
}

// unsignedAction is the Socket Mode policy: a forge.push decision fails closed unless the operator
// set allowUnsignedDecisions; every other kind takes the sponsored principal's identity envelope,
// whose every claim the route still checks (links, standing, membership, four-eyes).
func unsignedAction(cfg ProviderConfig, kind ChatActionKind, req ChatActionRequest) (VerifiedAction, error) {
	if kind == ChatDecide && !cfg.AllowUnsignedDecisions {
		return VerifiedAction{}, errChatUnsignedDecisions
	}
	if req.Workspace != cfg.WorkspaceID {
		return VerifiedAction{}, errChatWorkspace
	}
	if req.User == "" {
		return VerifiedAction{}, errChatMalformed
	}
	if !chatActionMatches(req.Action, kind) {
		return VerifiedAction{}, errChatAction
	}
	return VerifiedAction{Provider: cfg.Name, WorkspaceID: req.Workspace, ChannelID: req.Channel, ThreadID: req.Thread,
		UserID: req.User, ActionID: req.Action, Value: []byte(req.Value)}, nil
}

// chatActions is the closed action grammar per kind (v5 §3.3, final review I4): a write is only its
// Confirm ("confirm:<kind>", plus retry's deeper Confirm), so the requester and card-age checks
// always apply; a card's own buttons are a fixed set. There is no confirm:decide.
var chatActions = map[ChatActionKind][]string{
	ChatDecide: {"decide:approve", "decide:deny"},
	ChatPlan:   {"plan:approve", "plan:revise", "plan:split"},
	ChatSplit:  {"split:accept", "split:decline"},
	ChatAnswer: {"confirm:answer"},
	ChatStop:   {"confirm:stop"},
	ChatRetry:  {"confirm:retry", chatRetryDeeper},
	ChatSteer:  {"confirm:steer", "confirm:steer_edit", "confirm:steer_withdraw"},
	ChatAmend:  {"confirm:amend"},
	ChatTask:   {"confirm:task"},
}

// chatRetryDeeper is the Confirm of a retry one tier up.
const chatRetryDeeper = "confirm:retry_deeper"

// chatActionMatches reports whether a verified action id is one the route's kind accepts. A signed
// stop click is never an approval, and an id outside the kind's set is never accepted.
func chatActionMatches(id string, kind ChatActionKind) bool {
	return slices.Contains(chatActions[kind], id)
}

// checkTextHash binds the request's text to what the card showed and to the "th" the signed button
// value carries: required for the text kinds and for any request with text, and th checked whenever
// the value carries one. th alone proves nothing the adapter did not write, so a bound text must
// also be the card's own maku_text block, as the signed snapshot holds it (v5 §3.3 step 5).
func checkTextHash(kind ChatActionKind, va VerifiedAction, text string) error {
	var v struct {
		TH *string `json:"th"`
	}
	signed := json.Unmarshal(va.Value, &v) == nil && v.TH != nil
	bound := (chatTextKinds[kind] && va.ActionID != "confirm:steer_withdraw") || text != ""
	if !signed {
		if bound {
			return errChatTextHash
		}
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(*v.TH), []byte(TextHash(text))) != 1 {
		return errChatTextHash
	}
	if bound && (!va.Bound || subtle.ConstantTimeCompare([]byte(va.BoundText), []byte(text)) != 1) {
		return errChatTextHash
	}
	return nil
}

// raw decodes the envelope's proof. No proof is an invalid signature: there is nothing to verify.
func (p *ChatProofEnvelope) raw() (RawProof, error) {
	if p == nil {
		return RawProof{}, errChatInvalidSignature
	}
	if base64.StdEncoding.DecodedLen(len(p.RawBodyBase64)) > chatRawBodyMax+2 {
		return RawProof{}, errChatTooLarge
	}
	body, err := base64.StdEncoding.DecodeString(p.RawBodyBase64)
	if err != nil {
		return RawProof{}, errChatMalformed
	}
	if len(body) > chatRawBodyMax {
		return RawProof{}, errChatTooLarge
	}
	h := http.Header{}
	for k, v := range p.Headers {
		h.Set(k, v)
	}
	return RawProof{Header: h, Body: body}, nil
}

// writeChatRefusal answers a closed refusal: its status and {"result": code}.
func writeChatRefusal(w http.ResponseWriter, err error) {
	pe := errChatUnavailable
	_ = errors.As(err, &pe)
	if pe == errChatForbidden {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(pe.Status)
	_ = json.NewEncoder(w).Encode(map[string]string{"result": pe.Code})
}

// chatAction is what every /api/chat/* action route runs first: the provider's sponsored principal,
// the envelope (application/json, one value, 2 MiB) and VerifyAction for the route's kind. false
// means the refusal is written and the route must return.
func (s *Server) chatAction(w http.ResponseWriter, r *http.Request, kind ChatActionKind) (ChatActionRequest, VerifiedAction, bool) {
	_, req, va, ok := s.chatActionAs(w, r, kind)
	return req, va, ok
}

// chatActionAs is chatAction that also answers the sponsored principal, whose token the routes
// forward to the factory.
func (s *Server) chatActionAs(w http.ResponseWriter, r *http.Request, kind ChatActionKind) (authn.Principal, ChatActionRequest, VerifiedAction, bool) {
	c := s.ChatProof
	p, ok := s.sponsoredPrincipal(r)
	if c == nil || !ok {
		writeChatRefusal(w, errChatForbidden)
		return authn.Principal{}, ChatActionRequest{}, VerifiedAction{}, false
	}
	cfg, _, ok := c.provider(p.ID)
	if !ok {
		// A human's, a machine's or another App's token: nothing of the body read.
		writeChatRefusal(w, errChatForbidden)
		return authn.Principal{}, ChatActionRequest{}, VerifiedAction{}, false
	}
	req, err := decodeChatAction(w, r)
	if err != nil {
		c.counted(r.Context(), cfg, kind, err)
		writeChatRefusal(w, err)
		return authn.Principal{}, ChatActionRequest{}, VerifiedAction{}, false
	}
	va, err := c.VerifyAction(r.Context(), p.ID, kind, req)
	if err != nil {
		writeChatRefusal(w, err)
		return authn.Principal{}, ChatActionRequest{}, VerifiedAction{}, false
	}
	return p, req, va, true
}

// chatCaller is the sponsored principal of a configured chat provider and that provider: the scope
// every non-action /api/chat/* route reads and writes under, never the request's. false means a 403
// is written.
func (s *Server) chatCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, ProviderConfig, bool) {
	p, ok := s.sponsoredPrincipal(r)
	if !ok || s.ChatProof == nil {
		writeChatRefusal(w, errChatForbidden)
		return authn.Principal{}, ProviderConfig{}, false
	}
	cfg, _, ok := s.ChatProof.provider(p.ID)
	if !ok {
		writeChatRefusal(w, errChatForbidden)
		return authn.Principal{}, ProviderConfig{}, false
	}
	return p, cfg, true
}

// decodeChatAction reads an action envelope strictly: application/json, one value, no unknown field.
func decodeChatAction(w http.ResponseWriter, r *http.Request) (ChatActionRequest, error) {
	var in ChatActionRequest
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return in, errChatMalformed
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, chatEnvelopeMax))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return in, errChatTooLarge
		}
		return in, errChatMalformed
	}
	if dec.More() {
		return in, errChatMalformed
	}
	return in, nil
}

// chatVerifyAnswer is /api/chat/verify's whole answer.
type chatVerifyAnswer struct {
	OK        bool   `json:"ok"`
	Workspace string `json:"workspace,omitempty"`
}

// chatVerify is POST /api/chat/verify (v5 §3.2): the adapter forwards a provider's non-action edge
// event verbatim, its body as the request body (1 MiB) and the provider's signature headers as
// headers, and the broker answers whether the provider signed it. The adapter never holds the
// signing secret.
func (s *Server) chatVerify(w http.ResponseWriter, r *http.Request) {
	c := s.ChatProof
	start := c.now()
	p, ok := s.sponsoredPrincipal(r)
	if !ok {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	cfg, _, ok := c.provider(p.ID)
	if !ok {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatRawBodyMax))
	var ws string
	switch {
	case err != nil:
		if _, big := errors.AsType[*http.MaxBytesError](err); big {
			err = errChatTooLarge
		} else {
			err = errChatMalformed
		}
		c.counted(r.Context(), cfg, "", err)
	default:
		ws, err = c.VerifyEdge(r.Context(), p.ID, RawProof{Header: r.Header, Body: body})
	}
	if c.Metrics != nil {
		c.Metrics.ChatVerifySeconds(r.Context(), cfg.Name, c.now().Sub(start))
	}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		pe := errChatUnavailable
		_ = errors.As(err, &pe)
		w.WriteHeader(pe.Status)
		_ = json.NewEncoder(w).Encode(chatVerifyAnswer{})
		return
	}
	_ = json.NewEncoder(w).Encode(chatVerifyAnswer{OK: true, Workspace: ws})
}

// SlackVerifier is Slack's proof: HMAC-SHA256 over "v0:<timestamp>:<raw body>" under the signing
// secret, X-Slack-Signature and X-Slack-Request-Timestamp, within ±5 minutes of Now.
type SlackVerifier struct {
	Now func() time.Time
}

// Provider is "slack".
func (SlackVerifier) Provider() string { return "slack" }

// verify is the size, clock and signature check, in that order: the cheap checks first, and the
// secret read only for a request inside the window.
func (v SlackVerifier) verify(cfg ProviderConfig, proof RawProof) (signature string, signedAt time.Time, err error) {
	if len(proof.Body) > chatRawBodyMax {
		return "", time.Time{}, errChatTooLarge
	}
	ts, sig := proof.Header.Get("X-Slack-Request-Timestamp"), proof.Header.Get("X-Slack-Signature")
	if ts == "" || sig == "" {
		return "", time.Time{}, errChatInvalidSignature
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return "", time.Time{}, errChatInvalidSignature
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	signedAt = time.Unix(sec, 0)
	if skew := now().Sub(signedAt); skew > chatSkew || skew < -chatSkew {
		return "", time.Time{}, errChatStale
	}
	secret, err := readSigningSecret(cfg.SigningSecretFile)
	if err != nil {
		return "", time.Time{}, chatUnavailable(err)
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("v0:" + ts + ":"))
	mac.Write(proof.Body)
	want := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", time.Time{}, errChatInvalidSignature
	}
	return sig, signedAt, nil
}

// readSigningSecret reads the secret at use, so a rotation needs no restart. An empty secret is
// refused: an HMAC under the empty key is one anybody can compute.
func readSigningSecret(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("no signingSecretFile")
	}
	b, err := os.ReadFile(path) //nolint:gosec // the operator's configured path, never a request's
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil, errors.New("signingSecretFile is empty")
	}
	return b, nil
}

// slackEdgeEvent is what /verify reads of a verified edge body: its type, its team and, for an
// Events API callback, the inner event's type.
type slackEdgeEvent struct {
	Type   string `json:"type"`
	TeamID string `json:"team_id"`
	Team   struct {
		ID string `json:"id"`
	} `json:"team"`
	Event struct {
		Type string `json:"type"`
	} `json:"event"`
}

// slackEdgeEvents are the Events API callbacks /api/chat/verify answers (v5 §3.2).
var slackEdgeEvents = map[string]bool{"app_mention": true, "message": true, "app_home_opened": true}

// VerifyEdge verifies a non-action edge body and answers its team, which must be the configured
// workspace: an Events API callback of slackEdgeEvents (JSON), a slash command (form-encoded, no
// payload), Slack's url_verification challenge, which alone may name no team and answers "", or a
// non-write click (slackEdgeClick). Any other interactive payload, and any JSON type but those, is
// refused action_mismatch: a write click is verified only by its action route, which fences it
// (v5 §3.2, ruling R-B3).
func (v SlackVerifier) VerifyEdge(_ context.Context, cfg ProviderConfig, proof RawProof) (string, error) {
	if _, _, err := v.verify(cfg, proof); err != nil {
		return "", err
	}
	var team string
	if trimmed := bytes.TrimSpace(proof.Body); len(trimmed) > 0 && trimmed[0] == '{' {
		var ev slackEdgeEvent
		if json.Unmarshal(trimmed, &ev) != nil {
			return "", errChatMalformed
		}
		switch {
		case ev.Type == "url_verification":
			if ev.TeamID == "" && ev.Team.ID == "" {
				return "", nil
			}
		case ev.Type == "event_callback" && slackEdgeEvents[ev.Event.Type]:
		default:
			return "", errChatAction
		}
		team = cmp.Or(ev.TeamID, ev.Team.ID)
	} else {
		form, err := url.ParseQuery(string(proof.Body))
		if err != nil {
			return "", errChatMalformed
		}
		switch {
		case form.Has("payload"):
			if team, err = slackEdgeClick([]byte(form.Get("payload"))); err != nil {
				return "", err
			}
		case form.Get("command") == "":
			return "", errChatAction
		default:
			team = form.Get("team_id")
		}
	}
	if team == "" || team != cfg.WorkspaceID {
		return "", errChatWorkspace
	}
	return team, nil
}

// slackEdgeClick is a block_actions payload whose every action is outside the write grammar
// (ruling R-B3): a click that writes nothing through the broker (cancel, a profile pin, plan-first,
// a Stop or Retry button that only opens its Confirm), which an Events API adapter must still prove
// Slack sent before it acts. It answers the click's team. It writes no fence row: such a click is
// idempotent at the adapter, and Slack retries a slow ACK with the same bytes. A click any action
// route accepts is action_mismatch, so a write is never verified without its route's fence and
// binding; another payload type is action_mismatch too.
func slackEdgeClick(payload []byte) (string, error) {
	var p slackBlockActions
	if err := json.Unmarshal(payload, &p); err != nil {
		return "", errChatMalformed
	}
	if p.Type != "block_actions" {
		return "", errChatAction
	}
	if len(p.Actions) == 0 || p.User.ID == "" {
		return "", errChatMalformed
	}
	for _, a := range p.Actions {
		switch {
		case a.ActionID == "":
			return "", errChatMalformed
		case chatWriteAction(a.ActionID):
			return "", errChatAction
		}
	}
	return p.Team.ID, nil
}

// chatWriteAction reports whether id is in any action route's grammar (chatActions).
func chatWriteAction(id string) bool {
	for _, ids := range chatActions {
		if slices.Contains(ids, id) {
			return true
		}
	}
	return false
}

// slackBlockActions is what VerifyAction reads of a verified block_actions payload (v5 §3.3 step 4).
type slackBlockActions struct {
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
	Container struct {
		ChannelID string `json:"channel_id"`
		MessageTS string `json:"message_ts"`
		ThreadTS  string `json:"thread_ts"`
	} `json:"container"`
	Message struct {
		TS       string       `json:"ts"`
		ThreadTS string       `json:"thread_ts"`
		Blocks   []slackBlock `json:"blocks"`
	} `json:"message"`
	TriggerID string `json:"trigger_id"`
	Actions   []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
		ActionTS string `json:"action_ts"`
	} `json:"actions"`
}

// slackBlock is what the display binding reads of one block of the clicked message.
type slackBlock struct {
	Type    string `json:"type"`
	BlockID string `json:"block_id"`
	Text    *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"text"`
}

// chatBoundBlock is the block_id of a card's bound text (v5 §3.3 step 5).
const chatBoundBlock = "maku_text"

// slackUnescape undoes the three entity escapes Slack applies to message text, and only those.
var slackUnescape = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">")

// slackBoundText is the card's bound text: its one plain_text section whose block_id is maku_text,
// unescaped. A card with none, or with two, binds nothing.
func slackBoundText(blocks []slackBlock) (string, bool) {
	text, n := "", 0
	for _, b := range blocks {
		if b.BlockID != chatBoundBlock {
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

// slackViewSubmission is what VerifyAction reads of a verified Slack Modal view_submission (D10).
type slackViewSubmission struct {
	Type                string `json:"type"`
	IsEnterpriseInstall bool   `json:"is_enterprise_install"`
	Team                struct {
		ID string `json:"id"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	TriggerID string `json:"trigger_id"`
	View      struct {
		ID              string `json:"id"`
		CallbackID      string `json:"callback_id"`
		PrivateMetadata string `json:"private_metadata"`
		Hash            string `json:"hash"`
		State           struct {
			Values map[string]map[string]struct {
				Value string `json:"value"`
			} `json:"values"`
		} `json:"state"`
	} `json:"view"`
}

type slackModalMeta struct {
	Action  string `json:"action"`
	Room    string `json:"room"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	CardTS  string `json:"cardTS,omitempty"`
}

// VerifyAction verifies an interactive payload and reads the action solely from its verified bytes:
// form-encoded payload=<json> as Slack posts it, and nothing else. It must be either one
// block_actions click or one native modal view_submission by a user of the configured workspace.
func (v SlackVerifier) VerifyAction(_ context.Context, cfg ProviderConfig, proof RawProof) (VerifiedAction, error) {
	sig, signedAt, err := v.verify(cfg, proof)
	if err != nil {
		return VerifiedAction{}, err
	}
	// Slack posts an interactive payload form-encoded, payload=<json>, and only so: a bare JSON
	// body is no click of Slack's.
	form, err := url.ParseQuery(string(proof.Body))
	if err != nil || !form.Has("payload") {
		return VerifiedAction{}, errChatMalformed
	}
	raw := []byte(form.Get("payload"))
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return VerifiedAction{}, errChatMalformed
	}
	if head.Type == "view_submission" {
		return verifySlackViewSubmission(cfg, raw, sig, signedAt)
	}
	var p slackBlockActions
	if err := json.Unmarshal(raw, &p); err != nil || p.Type != "block_actions" || len(p.Actions) != 1 ||
		p.User.ID == "" || p.Actions[0].ActionID == "" {
		return VerifiedAction{}, errChatMalformed
	}
	if p.Team.ID != cfg.WorkspaceID {
		return VerifiedAction{}, errChatWorkspace
	}
	a := p.Actions[0]
	bound, ok := slackBoundText(p.Message.Blocks)
	return VerifiedAction{
		Provider: cfg.Name, WorkspaceID: p.Team.ID,
		ChannelID: cmp.Or(p.Channel.ID, p.Container.ChannelID),
		ThreadID:  cmp.Or(p.Container.ThreadTS, p.Message.ThreadTS, p.Container.MessageTS, p.Message.TS),
		UserID:    p.User.ID, ActionID: a.ActionID, Value: []byte(a.Value),
		ReplayKey: chatReplayKey(cfg.Name, p.Team.ID, sig, a.ActionTS, p.TriggerID),
		Signed:    true,
		MessageAt: slackTSTime(cmp.Or(p.Container.MessageTS, p.Message.TS)),
		SignedAt:  signedAt,
		BoundText: bound, Bound: ok,
	}, nil
}

func verifySlackViewSubmission(cfg ProviderConfig, raw []byte, sig string, signedAt time.Time) (VerifiedAction, error) {
	var p slackViewSubmission
	if err := json.Unmarshal(raw, &p); err != nil || p.Type != "view_submission" || p.IsEnterpriseInstall || p.User.ID == "" {
		return VerifiedAction{}, errChatMalformed
	}
	if p.Team.ID != cfg.WorkspaceID {
		return VerifiedAction{}, errChatWorkspace
	}
	if len(p.View.PrivateMetadata) == 0 || len(p.View.PrivateMetadata) > 512 {
		return VerifiedAction{}, errChatMalformed
	}
	var meta slackModalMeta
	dec := json.NewDecoder(strings.NewReader(p.View.PrivateMetadata))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&meta); err != nil || dec.More() {
		return VerifiedAction{}, errChatMalformed
	}
	var actionID string
	oneLine := false
	switch {
	case meta.Action == "answer" && p.View.CallbackID == "maku_modal_answer":
		actionID, oneLine = "confirm:answer", true
	case meta.Action == "plan_revise" && p.View.CallbackID == "maku_modal_plan_revise":
		actionID, oneLine = "plan:revise", true
	case meta.Action == "queue" && p.View.CallbackID == "maku_modal_queue":
		actionID = "confirm:steer"
	default:
		return VerifiedAction{}, errChatAction
	}
	if !envelope.ValidID(meta.Room) || !chatChannelShaped("slack", meta.Channel) ||
		!chatThreadShaped("slack", meta.Thread) || (meta.CardTS != "" && !chatThreadShaped("slack", meta.CardTS)) {
		return VerifiedAction{}, errChatMalformed
	}
	inputVal := p.View.State.Values["maku_modal_input"]["text"].Value
	bound := normalizeSlackModalText(inputVal, oneLine)
	valBytes, err := json.Marshal(struct {
		Room  string `json:"room"`
		TH    string `json:"th"`
		By    string `json:"by"`
		Nonce string `json:"n,omitempty"`
	}{
		Room:  meta.Room,
		TH:    TextHash(bound),
		By:    p.User.ID,
		Nonce: cmp.Or(slackModalViewNonce(p.View.ID, p.View.Hash), p.TriggerID),
	})
	if err != nil {
		return VerifiedAction{}, errChatMalformed
	}
	return VerifiedAction{
		Provider: cfg.Name, WorkspaceID: p.Team.ID,
		ChannelID: meta.Channel, ThreadID: meta.Thread,
		UserID: p.User.ID, ActionID: actionID, Value: valBytes,
		ReplayKey: chatReplayKey(cfg.Name, p.Team.ID, sig, p.View.ID, p.View.Hash, p.TriggerID),
		Signed:    true,
		MessageAt: signedAt,
		SignedAt:  signedAt,
		BoundText: bound, Bound: true,
	}, nil
}

func slackModalViewNonce(viewID, viewHash string) string {
	switch {
	case viewID != "" && viewHash != "":
		return viewID + ":" + viewHash
	case viewID != "":
		return viewID
	default:
		return viewHash
	}
}

func normalizeSlackModalText(text string, oneLine bool) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
	if oneLine {
		return intent.OneLine(s)
	}
	return strings.TrimSpace(s)
}

// slackTSTime is a Slack message ts ("<seconds>.<micros>") as a time; zero when it is not one.
func slackTSTime(ts string) time.Time {
	sec, _, _ := strings.Cut(ts, ".")
	n, err := strconv.ParseInt(sec, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// chatReplayKey is sha256(provider || workspace || signature || action_ts || trigger_id) in hex
// (v5 §3.3 step 3), each part NUL-separated so no two tuples share a key.
func chatReplayKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
