// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// The conversational loop's action routes (chat v5 Phase 3): a plan decision, a split decision, a
// steer and an amendment, each behind ChatProof like the other /api/chat/* routes (chatacts.go
// runs the proof, the binding, the shapes, the secret check, the link and the limiter first). The
// room they act on is read once: missing, sealed, or internal to a provider without
// allowPrivateRepos (Lock 3), nothing is written. A plan or split decision is the factory's and is
// read in its pause only; a steer is the person's queued message for the next run (SI8), never a
// live turn; an amendment is authorised by the factory, appended as the person's task_amended
// message (the commit point) and then mirrored onto the issue (R5).
const (
	chatPlanPath  = "/api/chat/plans"
	chatSplitPath = "/api/chat/splits"
	chatSteerPath = "/api/chat/steers"
	chatAmendPath = "/api/chat/amends"
)

// The loop's own closed codes beside the factory's.
const (
	// chatQueued is a steer enqueued for the next run.
	chatQueued = "queued"
	// chatEdited is a queued note replaced in place by its author (D8).
	chatEdited = "edited"
	// chatWithdrawn is a queued note withdrawn before delivery (D8).
	chatWithdrawn = "withdrawn"
	// chatNotQueued is an edit or withdraw of a note that already left queued.
	chatNotQueued = "not_queued"
	// chatAmended is an amendment appended to the room's log; the answer's mirror says what became
	// of its issue comment.
	chatAmended = "amended"
	// chatNoPlan and chatNoSplit are a decision outside its pause: the factory's own codes.
	chatNoPlan  = "no_plan"
	chatNoSplit = "no_split"
	// chatTaskEnded is an amendment of a task the factory has ended.
	chatTaskEnded = "task_ended"
	// chatUnknownTask is a room the loop cannot find.
	chatUnknownTask = "unknown_task"
	// chatMirrorNotAllowed is an amendment whose mirror the factory refused after its check passed:
	// the event stands, the room log being authoritative, and no comment is posted.
	chatMirrorNotAllowed = "not_allowed"
	// chatMirrorPending is an amendment whose comment is not on the issue: the factory's three
	// attempts failed, or the factory could not be reached.
	chatMirrorPending = "pending"
)

// chatPlanResults and chatSplitResults are the factory answers each route passes on.
var (
	chatPlanResults = []string{"plan_approved", "plan_revised", "plan_split", chatNoPlan, slackNotAllowed,
		slackNotLinked, chatUnknownTask, slackAlreadyDecided}
	chatSplitResults = []string{"split_accepted", "split_declined", chatNoSplit, slackNotMaintainer, slackNotLinked,
		chatUnknownTask, slackAlreadyDecided}
)

// chatLoopAct is one verified, linked loop click: its route's kind, the person it resolved to, the
// identity the factory acts for, the request and the verified action.
type chatLoopAct struct {
	kind              ChatActionKind
	human, onBehalfOf string
	req               ChatActionRequest
	va                VerifiedAction
	// start is the handler's entry on the Server's clock: an amendment's mirror runs under what is
	// left of the route's budget counted from it.
	start time.Time
}

// The amendment's time bounds (I1): its check posts nothing and is cut at DefaultChatAmendCheckWait;
// the whole route, mirror included, answers within DefaultChatAmendBudget of the handler's entry,
// under routeTimeout and the Slack App's 30 s amend client (slackapp's slackAmendTimeout, whose
// test pins it above this budget). A mirror cut by the budget answers pending.
const (
	DefaultChatAmendCheckWait = 5 * time.Second
	DefaultChatAmendBudget    = 27 * time.Second
)

func (s *Server) chatAmendCheckWait() time.Duration {
	if s.ChatAmendCheckWait > 0 {
		return s.ChatAmendCheckWait
	}
	return DefaultChatAmendCheckWait
}

func (s *Server) chatAmendBudget() time.Duration {
	if s.ChatAmendBudget > 0 {
		return s.ChatAmendBudget
	}
	return DefaultChatAmendBudget
}

// sub is the click's sub-action: approve, revise or split for a plan, accept or decline for a split.
func (a chatLoopAct) sub() string {
	_, sub, _ := strings.Cut(a.va.ActionID, ":")
	return sub
}

// chatLoop runs one loop click on its room.
func (s *Server) chatLoop(ctx context.Context, p authn.Principal, a chatLoopAct) chatActAnswer {
	code := func(c string) chatActAnswer { return chatActAnswer{Result: c} }
	room, st, c := s.chatLoopRoom(ctx, p, a.req.Room)
	if c != "" {
		return code(c)
	}
	switch a.kind {
	case ChatPlan, ChatSplit:
		return code(s.chatDecidePause(ctx, p.AccessToken, a, room, st))
	case ChatSteer:
		return s.chatSteer(ctx, a, room, st)
	}
	return s.chatAmend(ctx, p.AccessToken, a)
}

// chatLoopRoom is the room a loop click acts on, read once: its Room, which must exist, be public
// or be acted on by a provider whose allowPrivateRepos is on (Lock 3), and its log's state, which
// must not be sealed.
func (s *Server) chatLoopRoom(ctx context.Context, p authn.Principal, id string) (*v1alpha1.Room, store.RoomState, string) {
	none := store.RoomState{}
	if s.ChatAct == nil || s.ChatAct.Rooms == nil || s.Log == nil {
		return nil, none, slackUnavailable
	}
	room := &v1alpha1.Room{}
	err := s.ChatAct.Rooms.Get(ctx, client.ObjectKey{Namespace: s.ChatAct.Namespace, Name: id}, room)
	switch {
	case apierrors.IsNotFound(err):
		return nil, none, chatUnknownTask
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "room", "err", err)
		return nil, none, slackUnavailable
	}
	if cfg, ok := s.chatProviderOf(p.ID); !ok || (room.Spec.DataClass != "public" && !cfg.AllowPrivateRepos) {
		return nil, none, reasonChatPrivateReposDisabled
	}
	st, err := s.Log.Room(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoRoom):
		return nil, none, chatUnknownTask
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "room state", "err", err)
		return nil, none, slackUnavailable
	case st.Sealed:
		return nil, none, slackSealed
	}
	return room, st, ""
}

// chatDecidePause is a plan or split decision: read in its pause only, from the room's own task
// facts (never a word the adapter sent), and under a signed transport only from a card that showed
// the fixed line the broker derives from those facts (a revise binds its note instead, which
// ChatProof checked). The factory is the authority on who may decide, and refuses a second decision
// of the same round or split (already_decided).
func (s *Server) chatDecidePause(ctx context.Context, token string, a chatLoopAct, room *v1alpha1.Room, st store.RoomState) string {
	fold, err := s.foldOf(ctx, room, st)
	if err != nil {
		return slackUnavailable
	}
	var phase, reason string
	issue := 0
	if f := fold.Facts; f != nil {
		phase, reason = f.Phase, f.Reason
		if f.Issue != nil {
			issue = f.Issue.Number
		}
	}
	label, outside, allowed := intent.PlanApprove, chatNoPlan, chatPlanResults
	if a.kind == ChatSplit {
		label, outside, allowed = intent.SplitAccept, chatNoSplit, chatSplitResults
	}
	if a.va.Signed && a.sub() != "revise" &&
		(!a.va.Bound || !sameID(intent.PauseLine(a.va.ActionID, issue), a.va.BoundText)) {
		return chatTextHashMismatch
	}
	if !label.InPause(phase, reason) {
		return outside
	}
	res, err := s.ChatAct.chatLoopAct(ctx, runrequest.ChatTaskAct{Kind: string(a.kind), Task: a.req.Room,
		OnBehalfOf: a.onBehalfOf, Decision: a.sub(), Text: a.req.Text, Proof: chatProofWord(a.va)}, token)
	if err != nil {
		denied := slackNotAllowed
		if a.kind == ChatSplit {
			denied = slackNotMaintainer
		}
		return s.chatFactoryRefusal(ctx, string(a.kind), err, denied)
	}
	if !slices.Contains(allowed, res.Result) {
		s.log().WarnContext(ctx, "chat action unreadable", "read", "factory result", "action", string(a.kind),
			"result", res.Result)
		return slackUnavailable
	}
	return res.Result
}

// chatSteer queues the confirmed text for the room's next run, as the room page's queue does (SI8):
// the person's own queued message, whose author is human:<sub>, so the run whose brief consumes it
// counts them among its prompters and four-eyes keeps them from deciding its approvals (SI17).
// Standing is the room page's for that person (R8): may queue in the room, a linked active GitHub
// account, and write on the room's repository.
func (s *Server) chatSteer(ctx context.Context, a chatLoopAct, room *v1alpha1.Room, st store.RoomState) chatActAnswer {
	code := func(c string) chatActAnswer { return chatActAnswer{Result: c} }
	if s.Actor == nil || s.Actor.Log == nil || s.Actor.Redactor == nil {
		return code(slackUnavailable)
	}
	if c := s.chatLoopStanding(ctx, a.human, room, st); c != "" {
		return code(c)
	}
	switch a.va.ActionID {
	case "confirm:steer_withdraw":
		d := s.chatLoopDraft(ctx, a, envelope.MessagePayload{})
		_, err := s.Actor.Log.RemoveQueued(ctx, room.Name, a.req.Ref, d)
		switch {
		case errors.Is(err, store.ErrSealed):
			return code(slackSealed)
		case errors.Is(err, store.ErrNotQueued):
			return code(chatNotQueued)
		case errors.Is(err, store.ErrNotAuthor):
			return code(slackNotPermitted)
		case err != nil:
			s.log().WarnContext(ctx, "chat action unreadable", "read", "remove_queued", "err", err)
			return code(slackUnavailable)
		}
		return code(chatWithdrawn)
	case "confirm:steer_edit":
		d := s.chatLoopDraft(ctx, a, envelope.MessagePayload{Kind: envelope.KindChat, Text: a.req.Text,
			Delivery: envelope.DeliveryQueued, Proof: chatProofWord(a.va)})
		d, err := s.Actor.redacted(ctx, d)
		if err != nil {
			s.log().WarnContext(ctx, "chat action unreadable", "read", "redaction", "err", err)
			return code(slackUnavailable)
		}
		ev, err := s.Actor.Log.ReplaceQueued(ctx, room.Name, a.req.Ref, d)
		switch {
		case errors.Is(err, store.ErrSealed):
			return code(slackSealed)
		case errors.Is(err, store.ErrNotQueued):
			return code(chatNotQueued)
		case errors.Is(err, store.ErrNotAuthor):
			return code(slackNotPermitted)
		case err != nil:
			s.log().WarnContext(ctx, "chat action unreadable", "read", "replace_queued", "err", err)
			return code(slackUnavailable)
		}
		return chatActAnswer{Result: chatEdited, Seq: ev.Seq}
	}
	d := s.chatLoopDraft(ctx, a, envelope.MessagePayload{Kind: envelope.KindChat, Text: a.req.Text,
		Delivery: envelope.DeliveryQueued, Proof: chatProofWord(a.va)})
	d, err := s.Actor.redacted(ctx, d)
	if err != nil {
		s.log().WarnContext(ctx, "chat action unreadable", "read", "redaction", "err", err)
		return code(slackUnavailable)
	}
	var stored envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &stored); err != nil {
		return code(slackUnavailable)
	}
	// The row keeps the redacted text: the next run's brief quotes it.
	ev, err := s.Actor.Log.Enqueue(ctx, d, d.Actor.ID, stored.Text)
	switch {
	case errors.Is(err, store.ErrSealed):
		return code(slackSealed)
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "enqueue", "err", err)
		return code(slackUnavailable)
	}
	return chatActAnswer{Result: chatQueued, Seq: ev.Seq}
}

// chatLoopStanding is the steer's standing (R8), as decideAs reads a decider's: the room's policy
// for human:<sub> with the zero Groups (D15: the Room CR's alone), the current GitHub login, and
// write on the room's repository.
func (s *Server) chatLoopStanding(ctx context.Context, sub string, room *v1alpha1.Room, st store.RoomState) string {
	subj := policy.Groups{}.Resolve(room, authn.Principal{Kind: envelope.ActorHuman, ID: "human:" + sub, Sub: sub}, st.Driver, false)
	if !policy.Allowed(subj, policy.Queue) {
		return slackNotPermitted
	}
	act := s.ChatAct
	if room.Spec.Repository == "" || act.Identity == nil || act.Access == nil {
		return slackNotPermitted
	}
	rctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := act.Identity.Login(rctx, sub, room.Spec.Repository)
	switch {
	case errors.Is(err, ghidentity.ErrInactive):
		return slackNotLinked
	case err != nil:
		return slackLinkUnverified
	case login == "":
		return slackNotLinked
	}
	writes, err := act.Access.CanWrite(rctx, room.Spec.Repository, login)
	switch {
	case err != nil:
		return slackLinkUnverified
	case !writes:
		return slackRepositoryPermission
	}
	return ""
}

// chatAmend is an amendment, in R5's order: the factory's check (its standing, nothing posted),
// then the append of the person's task_amended message (the commit point, quoted by every later
// brief), then the mirror of that event's seq onto the issue. Whatever the mirror answers, the
// amendment stands and the route answers amended with the mirror's outcome: a signed click is never
// asked for again. The factory retries the comment inside the mirror's request (R6).
func (s *Server) chatAmend(ctx context.Context, token string, a chatLoopAct) chatActAnswer {
	if a.start.IsZero() {
		a.start = s.now()
	}
	code := func(c string) chatActAnswer { return chatActAnswer{Result: c} }
	if s.Actor == nil || s.Actor.Log == nil || s.Actor.Redactor == nil {
		return code(slackUnavailable)
	}
	act := runrequest.ChatTaskAct{Kind: string(ChatAmend), Task: a.req.Room, OnBehalfOf: a.onBehalfOf, Text: a.req.Text,
		Proof: chatProofWord(a.va), Check: true}
	cctx, cancel := context.WithTimeout(ctx, s.chatAmendCheckWait())
	res, err := s.ChatAct.chatLoopAct(cctx, act, token)
	cancel()
	switch {
	case err != nil:
		// A check cut short appends nothing: unavailable, and the person may try again.
		return code(s.chatFactoryRefusal(ctx, string(ChatAmend), err, slackNotAllowed))
	case res.Result == slackNotLinked || res.Result == slackNotAllowed || res.Result == chatUnknownTask:
		return code(res.Result)
	case res.Result != "amend_allowed":
		s.log().WarnContext(ctx, "chat action unreadable", "read", "factory result", "action", "amend", "result", res.Result)
		return code(slackUnavailable)
	}
	payload := envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: a.req.Text, Delivery: envelope.DeliveryNone,
		Proof: chatProofWord(a.va)}
	if payload.ValidateTaskAmended() != nil {
		return code(slackBadRequest)
	}
	d, err := s.Actor.redacted(ctx, s.chatLoopDraft(ctx, a, payload))
	if err != nil {
		s.log().WarnContext(ctx, "chat action unreadable", "read", "redaction", "err", err)
		return code(slackUnavailable)
	}
	var stored envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &stored); err != nil {
		return code(slackUnavailable)
	}
	ev, _, err := s.Actor.Log.Append(ctx, d)
	switch {
	case errors.Is(err, store.ErrSealed):
		return code(slackSealed)
	case err != nil:
		s.log().WarnContext(ctx, "chat action unreadable", "read", "append", "err", err)
		return code(slackUnavailable)
	}
	act.Check, act.Seq, act.Text = false, ev.Seq, stored.Text
	// The mirror runs under the route's budget, counted from the handler's entry: one cut short
	// answers pending, and the factory releases the seq it reserved.
	mctx, cancel := context.WithTimeout(ctx, s.chatAmendBudget()-s.now().Sub(a.start))
	res, err = s.ChatAct.chatLoopAct(mctx, act, token)
	cancel()
	mirror := chatMirrorPending
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "chat amendment not mirrored", "room", a.req.Room, "seq", ev.Seq, "err", err)
	case res.Result == chatAmended:
		mirror = res.Mirror
	case res.Result == slackNotAllowed:
		// Standing changed between the check and the mirror: the event stands (the room log is
		// authoritative), and nothing is posted on the issue.
		mirror = chatMirrorNotAllowed
		s.log().WarnContext(ctx, "chat amendment not mirrored", "room", a.req.Room, "seq", ev.Seq, "result", res.Result)
	default:
		s.log().WarnContext(ctx, "chat amendment not mirrored", "room", a.req.Room, "seq", ev.Seq, "result", res.Result)
	}
	return chatActAnswer{Result: chatAmended, Mirror: mirror}
}

// chatLoopDraft is a loop write's draft: the room, the person as the actor (D8: never the App), and
// an idempotency key of its own, so a repeated click is one event (spec §3.3): the store answers the
// same key with the stored event. Whenever the click carries the Confirm's value, on either
// transport, the seq is derived from provider, workspace, user, action, that value and the text: the
// same Confirm clicked twice collapses (a signed second click is a new request with a new replay key,
// so the replay key alone would make it a second event), and two Confirms of the same text stay two
// acts because each card's value carries its own nonce. A click with no value falls back to its
// replay key, then to the clock's, logged.
func (s *Server) chatLoopDraft(ctx context.Context, a chatLoopAct, p envelope.MessagePayload) envelope.Draft {
	var seq int64
	switch {
	case len(a.va.Value) > 0:
		// One Confirm card is one event, on both transports: its value carries the per-card nonce
		// (and is signed under the Events API), so a second click of the same card, which Slack sends
		// as a new request with a new replay key, collapses onto the first click's event and mirror.
		seq = positiveSeq(strings.Join([]string{a.va.Provider, a.va.WorkspaceID, a.va.UserID, a.va.ActionID,
			string(a.va.Value), a.req.Text}, "\x00"))
	case a.va.ReplayKey != "":
		seq = positiveSeq(a.va.ReplayKey)
	default:
		seq = s.now().UnixNano()
		s.log().WarnContext(ctx, "chat action has no idempotency key", "action", string(a.kind), "room", a.req.Room)
	}
	return envelope.Draft{RoomID: a.req.Room, Type: envelope.Message, Payload: envelope.Must(p),
		Actor:  envelope.Actor{Kind: envelope.ActorHuman, ID: "human:" + a.human},
		Origin: envelope.OriginClient, OriginClient: "human:" + a.human + ":" + a.va.Provider + ":" + string(a.kind),
		OriginSeq: seq}
}

// positiveSeq is key's sha256 as a positive, non-zero int64.
func positiveSeq(key string) int64 {
	sum := sha256.Sum256([]byte(key))
	return int64(binary.BigEndian.Uint64(sum[:8])>>1) | 1 //nolint:gosec // the shift keeps it positive
}

// chatFactoryRefusal maps a factory refusal of a loop call to the route's code, as actAs maps a
// stop's: denied for a caller the factory does not let act.
func (s *Server) chatFactoryRefusal(ctx context.Context, action string, err error, denied string) string {
	var refused runrequest.ErrRefused
	if errors.As(err, &refused) {
		switch refused.Reason {
		case "not_linked":
			return slackNotLinked
		case "link_unverified", "access_unverified":
			return slackLinkUnverified
		case "not_a_maintainer", "repository_not_allowed":
			return denied
		case "task_ended":
			return chatTaskEnded
		case "invalid_draft", "bad_json":
			return slackBadRequest
		}
	}
	s.log().WarnContext(ctx, "chat action unreadable", "read", "factory", "action", action, "err", err)
	return slackUnavailable
}

// chatLoopAct sends a loop act through Tasks' chat call, whose whole answer (an amendment's mirror
// included) the loop reads; a TaskActor without one fails closed.
func (a *SlackActor) chatLoopAct(ctx context.Context, act runrequest.ChatTaskAct, token string) (runrequest.RetryResult, error) {
	if a.Tasks == nil {
		return runrequest.RetryResult{}, errors.New("no factory client")
	}
	ca, ok := a.Tasks.(chatTaskActor)
	if !ok {
		return runrequest.RetryResult{}, errors.New("the factory client records no chat proof")
	}
	return ca.ChatAct(ctx, act, token)
}
