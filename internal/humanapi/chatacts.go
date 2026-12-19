// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/sponsored"
	"github.com/Smana/maku/internal/store"
)

// The generalized chat action routes (v5 §1.2, §3.3): a decision, a stop, a retry and an answer,
// and the conversational loop's plan, split, steer and amend (chatloop.go), for any configured chat
// provider. Each verifies its request through ChatProof first, then binds
// the request's room and target to the signed button value, redacts its text, resolves the clicker
// through chat_links, and only then runs the same core the legacy /api/slack/* route runs: one
// business logic, two request shapes.

// The routes, registered only when a chat provider is enabled.
const (
	chatDecidePath = "/api/chat/decisions"
	chatStopPath   = "/api/chat/stops"
	chatRetryPath  = "/api/chat/retries"
	chatAnswerPath = "/api/chat/answers"
)

// The chat routes' own closed codes beside §1's.
const (
	// chatTargetMismatch is a request whose room or target is not the one the signed value names,
	// or an approval that is not the bound room's: a signed click replayed against another target.
	chatTargetMismatch = "target_mismatch"
	// chatActionMismatch is a decision click that is not decide:approve or decide:deny.
	chatActionMismatch = "action_mismatch"
	// chatSecretDetected is a text the redactor flags: refused before anything reads it.
	chatSecretDetected = "secret_detected"
	// chatNotRequester is a signed Confirm clicked by someone other than the user its value names.
	chatNotRequester = "not_requester"
	// chatConfirmExpired is a signed Confirm whose card is older than confirmTTL.
	chatConfirmExpired = "confirm_expired"
	// chatTextHashMismatch is a signed card whose bound block is not the text the broker acts on.
	chatTextHashMismatch = "text_hash_mismatch"
)

// chatDecisions maps a decide button's sub-action to the decision it records. confirm:decide is
// none of them: a decision is the button itself, never a Confirm.
var chatDecisions = map[string]string{"approve": store.ApprovalApproved, "deny": store.ApprovalDenied}

// chatOK are the results an action route counts as ok; unavailable is an error, the rest refused.
var chatOK = []string{store.ApprovalApproved, store.ApprovalDenied, "stopped", "retried", "stepped_up",
	"answered", "answered_restarted", chatFiled,
	"plan_approved", "plan_revised", "plan_split", "split_accepted", "split_declined", chatQueued, chatEdited, chatWithdrawn, chatAmended}

// ChatLinkFinder resolves a chat user to the account linked to it; *store.Store has it.
type ChatLinkFinder interface {
	ChatLink(ctx context.Context, provider, workspace, user string) (sub string, found bool, err error)
}

// chatTarget is the one signed value shape (v5 §3.3), each key present only where it applies: the
// room; a decision's approval and branch; a filing's handoff and planHash; the requester a Confirm
// card was posted for (by). The text hash (th) is ChatProof's. Under a signed transport the
// request's own fields must equal these.
type chatTarget struct {
	Room     string `json:"room"`
	Approval string `json:"approval"`
	Branch   string `json:"branch"`
	Handoff  string `json:"handoff"`
	PlanHash string `json:"planHash"`
	Ref      int64  `json:"ref"`
	By       string `json:"by"`
}

// chatRoutes registers the chat routes whose backing is wired; Routes calls it only beside a
// ChatProof.
func (s *Server) chatRoutes(mux *http.ServeMux) {
	if s.ChatThreads != nil {
		s.chatThreadRoutes(mux)
	}
	if s.ChatProjectCards != nil {
		s.chatProjectCardRoutes(mux)
	}
	if s.Projects != nil {
		mux.HandleFunc("GET "+chatProjectsPath, s.chatProjectQuery)
		mux.HandleFunc("GET "+chatProjectsPath+"/{id}", s.chatProjectGet)
	}
	mux.HandleFunc("GET "+chatCommentsPath+"/{room}/{seq}", s.chatCommentGet)
	if s.ChatLinks == nil {
		return
	}
	if s.ChatCommentDedup != nil {
		mux.HandleFunc("POST "+chatCommentsPath, s.chatCommentPost)
	}
	mux.HandleFunc("GET "+chatReposPath, s.chatRepos)
	mux.HandleFunc("GET "+chatHomePath, s.chatHome)
	if s.Handoffs != nil {
		mux.HandleFunc("POST "+chatTasksPath, s.chatTasks)
	}
	if s.ChatDecide != nil {
		mux.HandleFunc("POST "+chatDecidePath, s.noMCPApproval(s.chatActRoute(ChatDecide)))
	}
	if s.ChatAct == nil {
		return
	}
	for _, r := range []struct {
		path string
		kind ChatActionKind
	}{{chatStopPath, ChatStop}, {chatRetryPath, ChatRetry}, {chatAnswerPath, ChatAnswer},
		{chatPlanPath, ChatPlan}, {chatSplitPath, ChatSplit}, {chatSteerPath, ChatSteer}, {chatAmendPath, ChatAmend}} {
		if s.ChatActKinds == nil || s.ChatActKinds[r.kind] {
			mux.HandleFunc("POST "+r.path, s.chatActRoute(r.kind))
		}
	}
}

// chatActAnswer is an action route's whole answer: the closed code, for an amendment what
// became of its issue comment, and for a queued/edited steer the new event's seq.
type chatActAnswer struct {
	Result string `json:"result"`
	Mirror string `json:"mirror,omitempty"`
	Seq    int64  `json:"seq,omitempty"`
}

// chatActRoute serves one of the action routes for kind.
func (s *Server) chatActRoute(kind ChatActionKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		p, req, va, ok := s.chatActionAs(w, r, kind)
		if !ok {
			return
		}
		ans := s.chatResolve(r.Context(), p, kind, req, va, start)
		result := ans.Result
		s.ChatProof.settle(r.Context(), p.ID, kind, result)
		if m := s.ChatProof.Metrics; m != nil {
			m.ChatAction(r.Context(), va.Provider, chatActionLabel(kind, va.ActionID), chatProofWord(va), chatActionOutcome(result))
		}
		s.chatLogged(r.Context(), kind, va, req.Room, result)
		w.Header().Set("Content-Type", "application/json")
		if code := chatActStatus(result); code != http.StatusOK {
			w.WriteHeader(code)
		}
		writeJSON(w, ans)
	}
}

// chatResolve is everything after the proof: the binding, the shapes, the text, the link, the
// limiter and the shared core. It returns the closed code the route answers.
func (s *Server) chatResolve(ctx context.Context, p authn.Principal, kind ChatActionKind, req ChatActionRequest, va VerifiedAction,
	start time.Time) chatActAnswer {
	code := func(c string) chatActAnswer { return chatActAnswer{Result: c} }
	if p.AccessToken == "" {
		return code(slackNotPermitted)
	}
	_, sub, _ := strings.Cut(va.ActionID, ":")
	decision := ""
	if kind == ChatDecide {
		var ok bool
		if decision, ok = chatDecisions[sub]; !ok || !strings.HasPrefix(va.ActionID, "decide:") {
			return code(chatActionMismatch)
		}
	}
	if c := chatBound(kind, req, va); c != "" {
		return code(c)
	}
	if c := s.chatFresh(va); c != "" {
		return code(c)
	}
	if !chatActShaped(kind, req, va) {
		return code(slackBadRequest)
	}
	if req.Text != "" { // an answer, a revise note, a steer or an amendment: refused before anything reads it
		if c := s.chatSecretFree(ctx, req.Text); c != "" {
			return code(c)
		}
	}
	if s.ChatLinks == nil {
		return code(slackUnavailable)
	}
	row, bound, c := s.chatThreadBound(ctx, req.Room, va)
	if c != "" {
		return code(c)
	}
	key := va.Provider + "/" + va.WorkspaceID + "/" + va.UserID
	switch kind {
	case ChatDecide:
		if !s.ChatDecide.allow(key) {
			return code(slackRateLimited)
		}
	default:
		if !s.ChatAct.allow(key) {
			return code(slackRateLimited)
		}
	}
	human, found, err := s.ChatLinks.ChatLink(ctx, va.Provider, va.WorkspaceID, va.UserID)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "chat link", "err", err)
		return code(slackUnavailable)
	case !found || human == "":
		return code(slackNotLinked)
	}
	onBehalfOf := sponsored.FormatChatIdentity(va.Provider, va.WorkspaceID, va.UserID)
	var ans chatActAnswer
	switch kind {
	case ChatPlan, ChatSplit, ChatSteer, ChatAmend:
		ans = s.chatLoop(ctx, p, chatLoopAct{kind: kind, human: human, onBehalfOf: onBehalfOf, req: req, va: va,
			start: start})
	case ChatDecide:
		ans.Result, _ = s.ChatDecide.decideAs(ctx, slackDecision{sub: human, surface: va.Provider, room: req.Room,
			approvalID: req.Approval, branch: req.Branch, decision: decision, proof: chatProofWord(va),
			shown: va.BoundText, bind: va.Signed})
	case ChatAnswer:
		ans.Result = s.ChatAct.answerAs(ctx, s, p.AccessToken, human, onBehalfOf, req.Room, req.Text, chatProofWord(va))
	default:
		ans.Result = s.ChatAct.actAs(ctx, s, p.AccessToken, human, onBehalfOf, string(kind), req.Room, va.ActionID == chatRetryDeeper, chatProofWord(va))
	}
	if bound && chatActionOutcome(ans.Result) == "ok" {
		// Activity on the thread pushes its expiry out (v5 §1.1); a failure here costs nothing but a
		// row that ages out sooner.
		if _, err := s.ChatThreads.PatchChatThread(ctx, va.Provider, va.WorkspaceID, row.RoomID,
			store.ChatThreadPatch{}, s.now()); err != nil {
			s.log().WarnContext(ctx, "chat thread expiry not refreshed", "err", err)
		}
	}
	return ans
}

// chatProofWord is how an action reached the broker, as its metric and its event record it.
func chatProofWord(va VerifiedAction) string {
	if va.Signed {
		return envelope.ProofSigned
	}
	return envelope.ProofUnsigned
}

// chatFresh is the broker's own requester and card-age check on every signed action but a
// decision (v5 §3.3): the value's by must be the verified user, and the card no older than
// confirmTTL by its signed ts. A decide button has neither: any maintainer may decide, and an
// approval has its own expiry.
func (s *Server) chatFresh(va VerifiedAction) string {
	if !va.Signed || strings.HasPrefix(va.ActionID, "decide:") {
		return ""
	}
	var v chatTarget
	if json.Unmarshal(va.Value, &v) != nil || !sameID(v.By, va.UserID) {
		return chatNotRequester
	}
	ttl := s.ChatProof.ConfirmTTL
	if ttl <= 0 {
		ttl = config.DefaultConfirmTTL
	}
	if va.MessageAt.IsZero() || s.ChatProof.now().Sub(va.MessageAt) > ttl {
		return chatConfirmExpired
	}
	return ""
}

// chatThreadBound is the thread binding (v5 §3.3): where the room has a chat_threads row, a signed
// click must come from that row's channel and thread, so a click in one thread cannot be pointed
// at a room that lives in another. It answers the row and whether there is one.
func (s *Server) chatThreadBound(ctx context.Context, room string, va VerifiedAction) (store.ChatThread, bool, string) {
	if s.ChatThreads == nil {
		return store.ChatThread{}, false, ""
	}
	row, found, err := s.ChatThreads.ChatThreadByRoom(ctx, va.Provider, va.WorkspaceID, room, s.now())
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "chat thread", "err", err)
		return store.ChatThread{}, false, slackUnavailable
	case !found:
		return store.ChatThread{}, false, ""
	case va.Signed && (!sameID(row.Channel, va.ChannelID) || !sameID(row.Thread, va.ThreadID)):
		return store.ChatThread{}, false, chatTargetMismatch
	}
	return row, true, ""
}

// chatBound binds the request's room and target to the signed value (Task 4 ruling): under a signed
// transport the value must name the room, and for a decision the approval, each equal to the
// request's, and its branch (none included) must be the request's; a filing's handoff and planHash
// likewise: the request can add no target the click did not name. Under an unsigned transport there is
// no signed value, and the request's own fields are the target the route still checks.
func chatBound(kind ChatActionKind, req ChatActionRequest, va VerifiedAction) string {
	if !va.Signed {
		return ""
	}
	var v chatTarget
	if json.Unmarshal(va.Value, &v) != nil {
		return chatTargetMismatch
	}
	if kind == ChatTask {
		// A filing has no room yet: the click names the stored handoff and the plan's hash.
		if req.Room != "" || !sameID(v.Handoff, req.Handoff) || !sameID(v.PlanHash, req.PlanHash) {
			return chatTargetMismatch
		}
		return ""
	}
	if !sameID(v.Room, req.Room) {
		return chatTargetMismatch
	}
	if kind == ChatDecide && (!sameID(v.Approval, req.Approval) || (v.Branch == "" && req.Branch != "") ||
		(v.Branch != "" && !sameID(v.Branch, req.Branch))) {
		return chatTargetMismatch
	}
	if kind == ChatSteer {
		switch va.ActionID {
		case "confirm:steer_edit", "confirm:steer_withdraw":
			if v.Ref < 1 || v.Ref != req.Ref {
				return chatTargetMismatch
			}
		default:
			if v.Ref != 0 || req.Ref != 0 {
				return chatTargetMismatch
			}
		}
	}
	return ""
}

// chatActionLabel is the action label for maku_rooms_chat_actions_total: the route's kind, or the
// steer sub-action for edit and withdraw.
func chatActionLabel(kind ChatActionKind, actionID string) string {
	if kind == ChatSteer {
		switch actionID {
		case "confirm:steer_edit":
			return "steer_edit"
		case "confirm:steer_withdraw":
			return "steer_withdraw"
		}
	}
	return string(kind)
}

// sameID is a non-empty id equal to another, in constant time.
func sameID(signed, claimed string) bool {
	return signed != "" && subtle.ConstantTimeCompare([]byte(signed), []byte(claimed)) == 1
}

// chatActShaped checks every field the core reads, before any read: the room, the clicker, the
// decision's approval and branch, and each text within the bound the adapter capped it to (R15): an
// answer's, a plan revise's note (one line, as the factory records it), a steer's and an
// amendment's. A route or a sub-action that carries no text refuses one.
func chatActShaped(kind ChatActionKind, req ChatActionRequest, va VerifiedAction) bool {
	if !envelope.ValidID(req.Room) || !chatUserShaped(va.Provider, va.UserID) {
		return false
	}
	if kind == ChatDecide {
		return req.Text == "" && slackApprovalIDRE.MatchString(req.Approval) && envelope.ValidBranch(req.Branch)
	}
	if req.Approval != "" || req.Branch != "" {
		return false
	}
	if kind != ChatSteer && req.Ref != 0 {
		return false
	}
	switch kind {
	case ChatAnswer:
		return chatTextShaped(req.Text, slackAnswerMaxText)
	case ChatPlan:
		if va.ActionID == "plan:revise" {
			return intent.PlanNoteOK(req.Text)
		}
		return req.Text == ""
	case ChatSteer:
		switch va.ActionID {
		case "confirm:steer_edit":
			return req.Ref > 0 && chatTextShaped(req.Text, intent.MaxSteerText)
		case "confirm:steer_withdraw":
			return req.Ref > 0 && req.Text == ""
		default:
			return req.Ref == 0 && chatTextShaped(req.Text, intent.MaxSteerText)
		}
	case ChatAmend:
		return chatTextShaped(req.Text, envelope.MaxAmendText)
	default:
		return req.Text == ""
	}
}

// chatTextShaped is a confirmed text: valid UTF-8, not blank, at most limit bytes.
func chatTextShaped(text string, limit int) bool {
	return len(text) <= limit && strings.TrimSpace(text) != "" && utf8.ValidString(text)
}

// chatSecretFree refuses a text the redactor flags, failing closed without a redactor. The rules it
// matched are never answered or logged: only that it matched.
func (s *Server) chatSecretFree(ctx context.Context, text string) string {
	if s.Actor == nil || s.Actor.Redactor == nil {
		return slackUnavailable
	}
	_, rules, err := s.Actor.Redactor.Payload(ctx, envelope.Must(map[string]string{"text": text}))
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "redaction", "err", err)
		return slackUnavailable
	case len(rules) > 0:
		return chatSecretDetected
	}
	return ""
}

// chatActStatus is a result's status: 400 for a malformed or secret-bearing request, 403 for a
// request bound to another target or action, 429 over the limiter, 503 for the one retryable code,
// and 200 for every closed refusal, as the legacy routes answer.
func chatActStatus(result string) int {
	switch result {
	case slackBadRequest, chatSecretDetected, chatTextHashMismatch:
		return http.StatusBadRequest
	case chatTargetMismatch, chatActionMismatch, chatNotRequester:
		return http.StatusForbidden
	case chatConfirmExpired, chatThreadConflict, chatTaskEnded:
		return http.StatusConflict
	case slackRateLimited:
		return http.StatusTooManyRequests
	case slackUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusOK
}

// chatActionOutcome is rooms_chat_actions_total's result label: ok, refused or error.
func chatActionOutcome(result string) string {
	switch {
	case slices.Contains(chatOK, result):
		return "ok"
	case result == slackUnavailable:
		return "error"
	}
	return "refused"
}

// chatLogged is the one line an action leaves: the provider, the kind, the ids and the code, never
// a text, a value or a login.
func (s *Server) chatLogged(ctx context.Context, kind ChatActionKind, va VerifiedAction, room, result string) {
	level := slog.LevelWarn
	if chatActionOutcome(result) == "ok" {
		level = slog.LevelInfo
	}
	s.log().Log(ctx, level, "chat action", "provider", va.Provider, "action", string(kind), "workspace", va.WorkspaceID,
		"user", va.UserID, "room", room, "signed", va.Signed, "result", result)
}

// chatUserShaped is a provider's user id shape: Slack's U…/W…, and the identity charset elsewhere.
func chatUserShaped(provider, id string) bool {
	if provider == "slack" {
		return slackUserRE.MatchString(id)
	}
	return chatIDRE.MatchString(id)
}
