// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/time/rate"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/prpattern"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// ActLog is the part of the store the actions write; *store.Store implements it.
type ActLog interface {
	Room(ctx context.Context, id string) (store.RoomState, error)
	Append(ctx context.Context, d envelope.Draft) (envelope.Event, bool, error)
	AppendAsDriver(ctx context.Context, driver string, epoch int64, d envelope.Draft) (envelope.Event, bool, error)
	Enqueue(ctx context.Context, d envelope.Draft, author, text string) (envelope.Event, error)
	PromoteQueued(ctx context.Context, roomID string, ref int64, driver string, epoch int64, runID string, d envelope.Draft) (envelope.Event, error)
	RemoveQueued(ctx context.Context, roomID string, ref int64, d envelope.Draft) (envelope.Event, error)
	ReplaceQueued(ctx context.Context, roomID string, ref int64, d envelope.Draft) (envelope.Event, error)
	ChangeDriver(ctx context.Context, roomID string, expect int64, to, reason string, d envelope.Draft) (envelope.Event, bool, error)
	DriverSeen(ctx context.Context, roomID, principal string, acted bool) error
	CloseRoom(ctx context.Context, roomID, reason string) error
	// start_run checks for a pending run, reads the brief's sources, then records
	// the run with what it consumed.
	PendingRuns(ctx context.Context, roomID string, within time.Duration) ([]string, error)
	BriefSources(ctx context.Context, roomID string) ([]envelope.Event, error)
	Queue(ctx context.Context, roomID string) ([]store.Queued, error)
	Stored(ctx context.Context, d envelope.Draft) (envelope.Event, bool, error)
	RecordRunRequest(ctx context.Context, d envelope.Draft, runID string, refs []int64, fields map[string]any) (envelope.Event, error)
	// decide reads the approval, then records the first valid decision (phase 5).
	Approval(ctx context.Context, id string) (store.Approval, error)
	Decide(ctx context.Context, approvalID, decision, by, reason string, d envelope.Draft) (envelope.Event, store.Approval, error)
	// fork reads the commit at its seq, then copies the prefix (phase 6); a
	// forked room's start_run reads its forked_from for the brief.
	BriefSourcesThrough(ctx context.Context, roomID string, seq int64) ([]envelope.Event, error)
	Fork(ctx context.Context, src string, upTo int64, r store.NewRoom, d envelope.Draft, fields map[string]any) (envelope.Event, error)
	Range(ctx context.Context, roomID string, afterSeq int64, limit int) ([]envelope.Event, error)
}

// Redactor removes secrets from a JSON payload before it is appended (§4);
// *redact.Redactor implements it.
type Redactor interface {
	Payload(ctx context.Context, raw json.RawMessage) (json.RawMessage, []string, error)
}

// MentionRecorder records @mentions extracted from a team_comment event. *store.Store implements it.
type MentionRecorder interface {
	RecordMentions(ctx context.Context, roomID string, seq int64, authorLogin string, targets []string) (int, error)
}

// Action is an act frame's action (docs/api.md, Actions).
type Action struct {
	Kind           string   `json:"kind"`
	Text           string   `json:"text,omitempty"`
	Delivery       string   `json:"delivery,omitempty"`
	Ref            int64    `json:"ref,omitempty"`
	To             string   `json:"to,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	Role           string   `json:"role,omitempty"`
	PRURL          string   `json:"prUrl,omitempty"`
	EgressProfiles []string `json:"egressProfiles,omitempty"`
	Principal      string   `json:"principal,omitempty"`  // invite
	MemberRole     string   `json:"memberRole,omitempty"` // invite
	Approver       bool     `json:"approver,omitempty"`   // invite
	ApprovalID     string   `json:"approvalId,omitempty"` // decide
	Decision       string   `json:"decision,omitempty"`   // decide: approved | denied
	Seq            int64    `json:"seq,omitempty"`        // fork: the last event copied
	Note           string   `json:"note,omitempty"`       // fork
	Approvals      string   `json:"approvals,omitempty"`  // fork: attended (the default) | unattended
	Discard        bool     `json:"discard,omitempty"`    // cancel: also close the PR, the branch and the issue
	Deeper         bool     `json:"deeper,omitempty"`     // retry: step up once to the next workflow (WR4)
	Head           string   `json:"head,omitempty"`       // approve: the head the maintainer read
}

// TaskCanceller reaches the factory's cancellations route with the caller's own token (#644);
// runrequest.Factory implements it.
type TaskCanceller interface {
	CancelTask(ctx context.Context, task string, discard bool, accessToken string) (string, error)
}

// TaskRetrier reaches the factory's retries route with the caller's own token (WR4);
// runrequest.Factory implements it.
type TaskRetrier interface {
	RetryTaskHuman(ctx context.Context, task string, deeper bool, accessToken string) (runrequest.RetryResult, error)
}

// TaskAnswerer reaches the factory's answers route with the caller's own token (phase G1);
// runrequest.Factory implements it.
type TaskAnswerer interface {
	AnswerTaskHuman(ctx context.Context, task, text, accessToken string) (string, error)
}

// TaskSplitter reaches the factory's splits route with the caller's own token (phase G1);
// runrequest.Factory implements it.
type TaskSplitter interface {
	SplitTaskHuman(ctx context.Context, task, decision, accessToken string) (string, error)
}

// TaskPlanner reaches the factory's plans route with the caller's own token (phase G1);
// runrequest.Factory implements it.
type TaskPlanner interface {
	PlanTaskHuman(ctx context.Context, task, decision, note, accessToken string) (string, error)
}

// TaskApprover reaches the factory's approvals route with the caller's own token (D16);
// runrequest.Factory implements it.
type TaskApprover interface {
	ApproveTaskHuman(ctx context.Context, task, head, accessToken string) (string, error)
}

// Actor serves humans' act frames: every write a human makes to a room. Log,
// Groups, Runs and Redactor are required; Rooms is required for invite and new
// rooms, Requester for start_run.
type Actor struct {
	Log       ActLog
	Groups    policy.Groups
	Runs      Runs
	Redactor  Redactor
	Rooms     client.Client
	Requester runrequest.Requester
	// Cancels is the factory's cancel and discard of the room's task (#644); nil refuses both.
	Cancels TaskCanceller
	// Retries is the factory's retry (plain or deeper) of the room's task (WR4); nil refuses both.
	Retries TaskRetrier
	// Answers, Splits, and Plans reach the factory's task-act routes with the caller's own token
	// (phase G1); nil falls back to type-asserting Cancels (runrequest.Factory implements all of
	// them) and refuses with factory_unavailable when absent.
	Answers TaskAnswerer
	Splits  TaskSplitter
	Plans   TaskPlanner
	// RoomActs is human.roomActs (phase G): the room act kinds enabled on this broker, among
	// answer, retry, split, plan, file, stop. Nil takes config.DefaultRoomActs ([answer, retry]);
	// a non-nil empty slice disables all gated room acts.
	RoomActs []string
	OnReject func(ctx context.Context, reason string)
	// OnSteer counts one steer_now attempt (rooms_steers_total{via, outcome}).
	OnSteer func(ctx context.Context, via, outcome string)
	// OnTeamComment counts one team_comment write attempt (rooms_team_comments_total{via, outcome}).
	OnTeamComment func(ctx context.Context, via, outcome string)
	// OnMention counts @mentions recorded from team_comment acts (rooms_mentions_total{via, outcome}).
	OnMention func(ctx context.Context, via, outcome string, count int64)
	// OnDecided observes a human decision's wait since its request
	// (rooms_approval_decision_seconds).
	OnDecided func(time.Duration)
	// Mentions records @mentions extracted from team_comment events (best-effort after append).
	// Server.Routes wires it from Server.Mentions when unset.
	Mentions MentionRecorder
	// AuthorLogin resolves p's linked GitHub login in room for team_comment author attribution
	// and self-mention exclusion when Standing did not populate Login (for example, admins).
	// Server.Routes wires it from Identity when unset.
	AuthorLogin func(ctx context.Context, room *v1alpha1.Room, p authn.Principal) string
	// Now is the clock OnDecided's wait is measured on; nil means time.Now. Server.Routes
	// hands it the Server's own when this one is unset.
	Now func() time.Time
	// Logger records one line per act, accepted or refused (nil: none).
	Logger *slog.Logger
	// Writes reports whether p may write room's repository on GitHub: a digest-bound approval
	// (hardening HR28) is decided only with that standing, as Slack's step 10 asks. Server.Routes
	// hands it the Server's Identity and Access when this one is unset; nil refuses every
	// digest-bound decision.
	Writes func(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (bool, error)
	// Standing resolves p's verified GitHub standing on room's repository so Collaborator and
	// Approver roles derive uniformly from GitHub (D2, D16). Server.Routes wires it from the
	// Server's cached Identity and Access when unset; nil resolves with the zero GitHubStanding.
	// A non-nil error fails the act closed before policy.Allowed (not_permitted on ErrInactive,
	// access_unverified on lookup errors).
	Standing func(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (policy.GitHubStanding, error)
	// ResolveGitHubLogin resolves a GitHub login (from an "@<login>" invite, D16) on repo to a
	// room principal ("human:<sub>"), or returns a closed rejection code (not_linked,
	// access_unverified). Server.Routes wires it from Identity and GitHubLink when unset.
	ResolveGitHubLogin func(ctx context.Context, repo, login string) (principal, reject string)

	mu          sync.Mutex
	limiters    map[string]*rate.Limiter
	forks       map[string]*rate.Limiter
	steerCounts map[steerKey]int
	prs         prpattern.Cache // the rooms' repositories' PR patterns
}

type steerKey struct {
	runID     string
	principal string
}

const (
	// maxSteerNowPerRun bounds steer_now promotions per run per person (A3).
	maxSteerNowPerRun = 10
	// maxSteerCountKeys caps the in-memory steer counter map so long-lived replicas stay bounded.
	maxSteerCountKeys = 4096
)

func (a *Actor) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// The rejections an ack carries (docs/api.md).
const (
	rejectNotPermitted   = wire.ReasonNotPermitted
	rejectStaleEpoch     = "stale_epoch"
	rejectRateLimited    = wire.ReasonRateLimited
	rejectNoRunningRun   = "no_running_run"
	rejectBadAction      = "bad_action"
	rejectNotQueued      = "not_queued"
	rejectSealed         = wire.ReasonSealed
	rejectConflict       = "conflict" // the Room changed under an invite: retry
	rejectLogUnavailable = wire.ReasonLogUnavailable
	rejectRoomBusy       = wire.ReasonRoomBusy
	rejectOverBudget     = "over_budget"
	rejectNeedsPR        = "reviewer_needs_pr"
	rejectNoFactory      = "factory_unavailable"
	rejectDecided        = "already_decided"  // another approver decided first, or it was superseded
	rejectExpired        = "approval_expired" // the decision reached the store after the deadline
	rejectFourEyes       = "four_eyes"        // OD-16: the decider prompted the run
	rejectTooLarge       = "too_large"        // a fork's prefix over the store's caps
	rejectActNotEnabled  = "act_not_enabled"  // phase G: act kind not in human.roomActs
	rejectSteerCap       = "steer_cap"        // A3: over 10 steer_now acts per run per person
)

// maxReason bounds a take's reason, which the driver event carries.
const maxReason = 256

// maxDecisionReason bounds an approver's reason, which the bridge shows the agent
// cut to the same 1 KiB.
const maxDecisionReason = 1 << 10

// memberPrincipal is the Room CRD's pattern for a member.
var memberPrincipal = regexp.MustCompile(`^human:[A-Za-z0-9@._-]{1,255}$`)

// inviteGitHubLogin is GitHub's login syntax for "@<login>" room invites (D16).
var inviteGitHubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// limited takes one of principal's actions: 10/s, burst 20 (§4); per replica (P22).
func (a *Actor) limited(principal string) bool {
	return !a.allow(&a.limiters, principal, 10, 20)
}

// forkLimited takes one of principal's forks, on top of limited: each copies a
// prefix in one transaction and keeps it under a fresh retention.
func (a *Actor) forkLimited(principal string) bool {
	return !a.allow(&a.forks, principal, rate.Every(time.Minute), 3)
}

func (a *Actor) allow(limiters *map[string]*rate.Limiter, principal string, r rate.Limit, burst int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return takeBounded(limiters, principal, r, burst, a.now())
}

var kinds = map[string]policy.Action{"remove_queued": policy.RemoveQueued, "replace_queued": policy.RemoveQueued, "promote_queued": policy.PromoteQueued,
	"steer_now": policy.SteerNow, "team_comment": policy.TeamComment,
	"interrupt": policy.Interrupt, "driver_request": policy.DriverRequest, "driver_give": policy.DriverGive,
	"driver_take": policy.DriverTake, "start_run": policy.StartRun, "invite": policy.Invite, "close": policy.Close,
	"decide": policy.Decide, "fork": policy.Fork,
	// #644: stopping closes the task, which is the owner's; the factory then asks for a maintainer
	// of the repository or the task's requester, with write on it.
	"cancel": policy.Close,
	// Phase G1: room acts require room membership (Collaborator or Owner, never a watcher);
	// the factory, never the broker, decides who may act on the task.
	"answer":  policy.Chat,
	"split":   policy.Chat,
	"plan":    policy.Chat,
	"retry":   policy.Chat,
	"stop":    policy.Chat,
	"approve": policy.Chat}

// roomActKinds are the act kinds gated by human.roomActs (phase G).
var roomActKinds = map[string]bool{
	"answer": true,
	"retry":  true,
	"split":  true,
	"plan":   true,
	"stop":   true,
}

func (a *Actor) roomActEnabled(kind string) bool {
	allowed := a.RoomActs
	if allowed == nil {
		allowed = config.DefaultRoomActs
	}
	return slices.Contains(allowed, kind)
}

var deliveries = map[string]policy.Action{"none": policy.Chat, "queued": policy.Queue, "steering": policy.Steer}

// fenced actions carry the driverEpoch they were decided on (§2); the store checks
// it again under the room's row lock.
var fenced = map[string]bool{"steering": true, "promote_queued": true, "interrupt": true, "driver_give": true}

// Handle serves one act frame of p in room, through the web UI or maku (ruling
// P18), on the connection session, and returns its ack.
func (a *Actor) Handle(ctx context.Context, p authn.Principal, webUI bool, session string, room *v1alpha1.Room, f wire.ClientFrame) wire.ServerFrame {
	via := ViaCLI
	if webUI {
		via = ViaWeb
	}
	return a.HandleVia(ctx, p, via, session, room, f)
}

// HandleVia is Handle for an act that came through via: ViaWeb, ViaCLI or ViaMCP. Only the web
// UI's standing may steer and decide (P18), and only its text is stored as typed (F8).
func (a *Actor) HandleVia(ctx context.Context, p authn.Principal, via, session string, room *v1alpha1.Room, f wire.ClientFrame) (out wire.ServerFrame) {
	webUI := via == ViaWeb
	ack := wire.ServerFrame{Type: wire.FrameAck, ClientSeq: f.ClientSeq}
	var act Action
	defer func() { logAct(ctx, a.Logger, p, room.Name, act, f.ClientSeq, out) }()
	reject := func(reason string) wire.ServerFrame {
		if a.OnReject != nil {
			a.OnReject(ctx, reason)
		}
		ack.Rejected = reason
		return ack
	}
	if a.limited(p.ID) {
		return reject(rejectRateLimited)
	}
	if json.Unmarshal(f.Action, &act) != nil || f.ClientSeq <= 0 || claimsProof(f.Action) {
		return reject(rejectBadAction)
	}
	if a.Redactor == nil {
		return reject(rejectLogUnavailable) // nothing is stored unredacted
	}
	st, err := a.Log.Room(ctx, room.Name)
	if err != nil {
		return reject(rejectLogUnavailable)
	}
	pa, ok := kinds[act.Kind]
	fenceKey := act.Kind
	if act.Kind == "message" {
		pa, ok = deliveries[act.Delivery]
		fenceKey = act.Delivery
	}
	if !ok {
		return reject(rejectBadAction)
	}
	var gh policy.GitHubStanding
	if a.Standing != nil {
		var standErr error
		gh, standErr = a.Standing(ctx, room, p)
		if standErr != nil {
			if act.Kind == "steer_now" {
				a.recordSteer(ctx, via, "refused")
			}
			if act.Kind == "team_comment" {
				a.recordTeamComment(ctx, teamCommentMetricVia(via), "refused")
			}
			if errors.Is(standErr, ghidentity.ErrInactive) {
				return reject(rejectNotPermitted)
			}
			return reject(reasonAccessUnverified)
		}
	}
	sub := a.Groups.ResolveWithGitHub(room, p, st.Driver, webUI, gh)
	allowed := policy.Allowed(sub, pa)
	if act.Kind == "steer_now" && !sub.SystemHolder {
		// D4: when a human holds the token, steer_now queues rather than overriding them;
		// still requires WebUI and Queue standing (never CLI/MCP, never watcher/sponsored).
		allowed = sub.WebUI && policy.Allowed(sub, policy.Queue)
	}
	if !allowed {
		if act.Kind == "steer_now" {
			a.recordSteer(ctx, via, "refused")
		}
		if act.Kind == "team_comment" {
			a.recordTeamComment(ctx, teamCommentMetricVia(via), "refused")
		}
		return reject(rejectNotPermitted)
	}
	if roomActKinds[act.Kind] && !a.roomActEnabled(act.Kind) {
		return reject(rejectActNotEnabled)
	}
	// Every other action writes this room, and an invite must not change the Room
	// first (review 4.2 M2). A fork writes only the new room, but a sealed room
	// forks only for its owners, agents-admin included (ruling M3).
	if st.Sealed && act.Kind != "retry" && (act.Kind != "fork" || sub.Role < policy.Owner) {
		if act.Kind == "steer_now" {
			a.recordSteer(ctx, via, "refused")
		}
		if act.Kind == "team_comment" {
			a.recordTeamComment(ctx, teamCommentMetricVia(via), "refused")
		}
		return reject(rejectSealed)
	}
	if fenced[fenceKey] && (f.DriverEpoch == nil || *f.DriverEpoch != st.DriverEpoch) {
		return reject(rejectStaleEpoch)
	}
	if !webUI && act.Kind == "fork" && strings.TrimSpace(act.Note) != "" {
		// A fork's note is machine-sent text too (F8); maxNote bounds it once wrapped.
		act.Note = machineText(via, act.Note)
	}
	d := envelope.Draft{RoomID: room.Name, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: p.ID},
		Origin: envelope.OriginClient, OriginClient: p.ID + ":" + session, OriginSeq: f.ClientSeq}
	var ev envelope.Event
	var why string
	switch act.Kind {
	case "start_run":
		ev, ack.Result, why = a.startRun(ctx, p, room, act, d)
	case "fork":
		ev, ack.Result, why = a.fork(ctx, p, sub.Role == policy.Owner, room, act, d)
	case "cancel", "stop":
		why = a.cancel(ctx, p, room, act)
	case "retry":
		ack.Result, why = a.retry(ctx, p, room, act)
	case "answer":
		ack.Result, why = a.answer(ctx, p, room, act)
		if why == "" {
			ev = a.recordAnswer(ctx, d, answerSource(via))
		}
	case "split":
		ack.Result, why = a.split(ctx, p, room, act)
	case "plan":
		ack.Result, why = a.plan(ctx, p, room, act)
	case "approve":
		ack.Result, why = a.approve(ctx, p, room, act)
	case "steer_now":
		ev, ack.Result, why = a.steerNow(ctx, p, room, st, sub, act, via, d)
	case "team_comment":
		ev, why = a.teamComment(ctx, p, room, gh, act, via, d)
	default:
		ev, why = a.dispatch(ctx, p, room, st, act, via, d)
	}
	if why != "" {
		return reject(why)
	}
	if sub.Driver {
		_ = a.Log.DriverSeen(ctx, room.Name, p.ID, true) // a no-op once the holder gave the token away
	}
	ack.Seq = ev.Seq
	return ack
}

// claimsProof reports whether an act frame names a proof word, in any spelling encoding/json would
// fold onto one: a message's proof is the broker's chat routes' alone (v5 §3.1), never a room act's.
func claimsProof(raw json.RawMessage) bool {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return false
	}
	for k := range keys {
		if strings.EqualFold(k, "proof") {
			return true
		}
	}
	return false
}

// retry asks the factory to retry the room's task, or with deeper to step it up once (WR4). The
// factory decides maintainer standing and task phase: a refusal is the ack's rejection code.
func (a *Actor) retry(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	retrier := a.Retries
	if retrier == nil {
		retrier, _ = a.Cancels.(TaskRetrier)
	}
	if retrier == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := retrier.RetryTaskHuman(ctx, room.Name, act.Deeper, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res.Result == "retried" || res.Result == "stepped_up":
		out := map[string]any{"result": res.Result}
		if res.Workflow != "" {
			out["workflow"] = res.Workflow
		}
		if res.CeilingMicroUSD > 0 {
			out["ceilingMicroUSD"] = res.CeilingMicroUSD
		}
		return envelope.Must(out), ""
	}
	return nil, res.Result
}

// cancel asks the factory to cancel, or discard, the room's task (the same id) as p (#644). The
// factory decides who may: a refusal is the ack's rejection, by its closed code.
func (a *Actor) cancel(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) string {
	if a.Cancels == nil || p.AccessToken == "" {
		return rejectNoFactory
	}
	res, err := a.Cancels.CancelTask(ctx, room.Name, act.Discard, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return refused.Reason
	case err != nil:
		return rejectNoFactory
	case res == "cancelled" || res == "discarded":
		return ""
	}
	return res // not_maintainer, not_linked, not_running, unknown_task
}

// answer forwards a room member's one-line answer to POST /v1/tasks/{task}/answers as p (phase G1).
func (a *Actor) answer(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	if strings.TrimSpace(act.Text) == "" || strings.ContainsAny(act.Text, "\r\n") {
		return nil, rejectBadAction
	}
	answerer := a.Answers
	if answerer == nil {
		answerer, _ = a.Cancels.(TaskAnswerer)
	}
	if answerer == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := answerer.AnswerTaskHuman(ctx, room.Name, act.Text, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res == "answered_restarted" || res == "answered":
		return envelope.Must(map[string]any{"result": res}), ""
	}
	return nil, res
}

// RecordAnswer appends the source marker for an answer accepted outside room acts.
func (a *Actor) RecordAnswer(ctx context.Context, room, actor, session, source string) envelope.Event {
	return a.recordAnswer(ctx, envelope.Draft{RoomID: room, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: actor}, Origin: envelope.OriginClient, OriginClient: actor + ":" + session, OriginSeq: 1}, source)
}

func (a *Actor) recordAnswer(ctx context.Context, d envelope.Draft, source string) envelope.Event {
	if a.Log == nil {
		return envelope.Event{}
	}
	d.Type, d.Payload = envelope.StateChanged, envelope.StatePayload(stateAnswer, map[string]any{"source": source})
	d, err := a.redacted(ctx, d)
	if err == nil {
		var ev envelope.Event
		if ev, _, err = a.Log.Append(ctx, d); err == nil {
			return ev
		}
	}
	if a.Logger != nil {
		a.Logger.WarnContext(ctx, "answer accepted, its room event not recorded", "room", d.RoomID, "source", source, "err", err)
	}
	return envelope.Event{}
}

// split forwards a room member's split decision (accept or decline) to POST /v1/tasks/{task}/splits
// as p (phase G1). The factory verifies maintainer + write standing and charges the approver.
func (a *Actor) split(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	if act.Decision != "accept" && act.Decision != "decline" {
		return nil, rejectBadAction
	}
	splitter := a.Splits
	if splitter == nil {
		splitter, _ = a.Cancels.(TaskSplitter)
	}
	if splitter == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := splitter.SplitTaskHuman(ctx, room.Name, act.Decision, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res == "split_accepted" || res == "split_declined":
		return envelope.Must(map[string]any{"result": res}), ""
	}
	return nil, res
}

// plan forwards a room member's plan-gate decision (approve, revise with note, or split) to
// POST /v1/tasks/{task}/plans as p (phase G1).
func (a *Actor) plan(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	switch act.Decision {
	case "approve", "split":
		if strings.TrimSpace(act.Note) != "" {
			return nil, rejectBadAction
		}
	case "revise":
		if strings.TrimSpace(act.Note) == "" || strings.ContainsAny(act.Note, "\r\n") {
			return nil, rejectBadAction
		}
	default:
		return nil, rejectBadAction
	}
	planner := a.Plans
	if planner == nil {
		planner, _ = a.Cancels.(TaskPlanner)
	}
	if planner == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := planner.PlanTaskHuman(ctx, room.Name, act.Decision, act.Note, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res == "plan_approved" || res == "plan_revised" || res == "plan_split":
		return envelope.Must(map[string]any{"result": res}), ""
	}
	return nil, res
}

// logAct writes the one line an act leaves, for whoever asks who did what and
// why it was refused. It names the act, never its text or reason: those are
// human payloads, and the room log keeps them redacted. Every field the frame
// supplies is bounded: a value outside the known sets reads "invalid". A
// refusal carries no seq, by design: nothing was appended.
func logAct(ctx context.Context, l *slog.Logger, p authn.Principal, room string, act Action, clientSeq int64, ack wire.ServerFrame) {
	if l == nil {
		return
	}
	_, known := kinds[act.Kind]
	kind := act.Kind
	switch {
	case kind == "": // refused before the frame was read
		kind = "unparsed"
	case !known && kind != "message":
		kind = "invalid"
	}
	attrs := []any{"room", room, "act", kind, "principal", p.ID, "clientSeq", clientSeq}
	if kind == "message" {
		d := act.Delivery
		if _, ok := deliveries[d]; !ok {
			d = "invalid"
		}
		attrs = append(attrs, "delivery", d)
	}
	if kind == "decide" {
		id, dec := act.ApprovalID, act.Decision
		if len(id) > maxLoggedApproval {
			id = id[:maxLoggedApproval]
		}
		if dec != store.ApprovalApproved && dec != store.ApprovalDenied {
			dec = "invalid"
		}
		attrs = append(attrs, "approval", strings.ToValidUTF8(id, "?"), "decision", dec)
	}
	if kind == "split" {
		dec := act.Decision
		if dec != "accept" && dec != "decline" {
			dec = "invalid"
		}
		attrs = append(attrs, "decision", dec)
	}
	if kind == "plan" {
		dec := act.Decision
		if dec != "approve" && dec != "revise" && dec != "split" {
			dec = "invalid"
		}
		attrs = append(attrs, "decision", dec)
	}
	if ack.Rejected != "" {
		l.WarnContext(ctx, "human act", append(attrs, "outcome", "refused", "reason", ack.Rejected)...)
		return
	}
	l.InfoContext(ctx, "human act", append(attrs, "outcome", "accepted", "seq", ack.Seq)...)
}

// maxLoggedApproval bounds the approval id a line carries: the client sends it.
const maxLoggedApproval = 64

func (a *Actor) running(room string) (runwatch.Run, bool) {
	for _, r := range a.Runs.InRoom(room) {
		if r.Live() {
			return r, true
		}
	}
	return runwatch.Run{}, false
}

// reason maps a store error to the ack's rejection.
func reason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, store.ErrStaleEpoch):
		return rejectStaleEpoch
	case errors.Is(err, store.ErrNotQueued):
		return rejectNotQueued
	case errors.Is(err, store.ErrNotAuthor):
		return rejectNotPermitted
	case errors.Is(err, store.ErrSealed):
		return rejectSealed
	case errors.Is(err, store.ErrAlreadyDecided):
		return rejectDecided
	case errors.Is(err, store.ErrApprovalExpired):
		return rejectExpired
	case errors.Is(err, store.ErrInvalidDriver), errors.Is(err, store.ErrKeyConflict), errors.Is(err, store.ErrNoApproval),
		errors.Is(err, store.ErrBadDecision), store.IsDataError(err):
		return rejectBadAction
	}
	return rejectLogUnavailable
}

func done(ev envelope.Event, err error) (envelope.Event, string) { return ev, reason(err) }

func done3(ev envelope.Event, _ bool, err error) (envelope.Event, string) { return ev, reason(err) }

// redacted runs d's payload through the redactor, before any append (§4).
func (a *Actor) redacted(ctx context.Context, d envelope.Draft) (envelope.Draft, error) {
	payload, rules, err := a.Redactor.Payload(ctx, d.Payload)
	if err != nil {
		return d, err
	}
	d.Payload, d.Redactions = payload, rules
	return d, nil
}

// redactText is the redactor over one string, such as a take's reason.
func (a *Actor) redactText(ctx context.Context, s string) (string, []string, error) {
	raw, rules, err := a.Redactor.Payload(ctx, envelope.Must(s))
	if err != nil {
		return "", nil, err
	}
	var out string
	return out, rules, json.Unmarshal(raw, &out)
}

func (a *Actor) dispatch(ctx context.Context, p authn.Principal, room *v1alpha1.Room, st store.RoomState, act Action, via string, d envelope.Draft) (envelope.Event, string) {
	state := func(kind string, fields map[string]any) envelope.Draft {
		d.Type, d.Payload = envelope.StateChanged, envelope.StatePayload(kind, fields)
		return d
	}
	switch act.Kind {
	case "message":
		return a.message(ctx, room, st, act, via, d)
	case "remove_queued":
		return done(a.Log.RemoveQueued(ctx, room.Name, act.Ref, d)) // the author or the driver (§2)
	case "replace_queued":
		return a.replaceQueued(ctx, room, act, via, d) // the author only (D8)
	case "promote_queued":
		run, ok := a.running(room.Name)
		if !ok {
			return envelope.Event{}, rejectNoRunningRun
		}
		return done(a.Log.PromoteQueued(ctx, room.Name, act.Ref, p.ID, st.DriverEpoch, run.ID, d))
	case "interrupt":
		run, ok := a.running(room.Name)
		if !ok {
			return envelope.Event{}, rejectNoRunningRun
		}
		return done3(a.Log.AppendAsDriver(ctx, p.ID, st.DriverEpoch, state("interrupt", map[string]any{"runId": run.ID})))
	case "driver_request":
		if strings.HasPrefix(st.Driver, "system:") { // a system holder yields at once (§2)
			return done3(a.Log.ChangeDriver(ctx, room.Name, st.DriverEpoch, p.ID, "requested", d))
		}
		return done3(a.Log.Append(ctx, state("driver_request", map[string]any{"by": p.ID, "holder": st.Driver})))
	case "driver_give":
		if !a.receives(room, st, act.To) {
			return envelope.Event{}, rejectBadAction
		}
		return done3(a.Log.ChangeDriver(ctx, room.Name, st.DriverEpoch, act.To, "given", d))
	case "driver_take":
		why := strings.TrimSpace(act.Reason)
		if why == "" || len(why) > maxReason || !utf8.ValidString(why) {
			return envelope.Event{}, rejectBadAction // take needs a reason (§2), and a short one
		}
		why, rules, err := a.redactText(ctx, why)
		if err != nil {
			return envelope.Event{}, rejectLogUnavailable
		}
		d.Redactions = rules
		return done3(a.Log.ChangeDriver(ctx, room.Name, st.DriverEpoch, p.ID, "taken: "+why, d))
	case "invite":
		return a.invite(ctx, room, st, act, d)
	case "close":
		return envelope.Event{}, reason(a.Log.CloseRoom(ctx, room.Name, closedByPrefix+p.ID))
	case "decide":
		return a.decide(ctx, p, room, act, d)
	}
	return envelope.Event{}, rejectBadAction
}

// message appends a chat, queues a message, or steers the running run (§2). Text from any client
// but the web UI is machine-sent: stored sanitised and labelled (F8), within the same 16 KiB.
func (a *Actor) message(ctx context.Context, room *v1alpha1.Room, st store.RoomState, act Action, via string, d envelope.Draft) (envelope.Event, string) {
	if strings.TrimSpace(act.Text) == "" || len(act.Text) > envelope.MaxHumanMessage {
		return envelope.Event{}, rejectBadAction
	}
	text := act.Text
	if via != ViaWeb {
		if text = machineText(via, text); text == "" {
			return envelope.Event{}, rejectBadAction
		}
		if len(text) > envelope.MaxHumanMessage {
			return envelope.Event{}, rejectTooLarge
		}
	}
	payload := envelope.MessagePayload{Kind: envelope.KindChat, Text: text, Delivery: envelope.Delivery(act.Delivery)}
	var run runwatch.Run
	if act.Delivery == "steering" {
		var ok bool
		if run, ok = a.running(room.Name); !ok {
			return envelope.Event{}, rejectNoRunningRun
		}
		payload.To = []string{"agent:" + run.ID}
	}
	d.Type, d.Payload = envelope.Message, envelope.Must(payload)
	d, err := a.redacted(ctx, d)
	if err != nil {
		return envelope.Event{}, rejectLogUnavailable
	}
	switch act.Delivery {
	case "queued":
		// The row keeps the redacted text: the next run's brief quotes it (review M7).
		var stored envelope.MessagePayload
		if err := json.Unmarshal(d.Payload, &stored); err != nil {
			return envelope.Event{}, rejectLogUnavailable
		}
		return done(a.Log.Enqueue(ctx, d, d.Actor.ID, stored.Text))
	case "steering":
		return done3(a.Log.AppendAsDriver(ctx, d.Actor.ID, st.DriverEpoch, d))
	}
	return done3(a.Log.Append(ctx, d))
}

// replaceQueued replaces a queued message in place for its author (D8): the old row is withdrawn
// and the redacted replacement text is enqueued in one transaction.
func (a *Actor) replaceQueued(ctx context.Context, room *v1alpha1.Room, act Action, via string, d envelope.Draft) (envelope.Event, string) {
	if act.Ref < 1 || strings.TrimSpace(act.Text) == "" || len(act.Text) > envelope.MaxHumanMessage {
		return envelope.Event{}, rejectBadAction
	}
	text := act.Text
	if via != ViaWeb {
		if text = machineText(via, text); text == "" {
			return envelope.Event{}, rejectBadAction
		}
		if len(text) > envelope.MaxHumanMessage {
			return envelope.Event{}, rejectTooLarge
		}
	}
	d.Type = envelope.Message
	d.Payload = envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: text, Delivery: envelope.DeliveryQueued})
	d, err := a.redacted(ctx, d)
	if err != nil {
		return envelope.Event{}, rejectLogUnavailable
	}
	return done(a.Log.ReplaceQueued(ctx, room.Name, act.Ref, d))
}

func (a *Actor) recordSteer(ctx context.Context, via, outcome string) {
	if a.OnSteer != nil {
		a.OnSteer(ctx, via, outcome)
	}
}

func (a *Actor) recordTeamComment(ctx context.Context, via, outcome string) {
	if a.OnTeamComment != nil {
		a.OnTeamComment(ctx, via, outcome)
	}
}

func (a *Actor) recordMention(ctx context.Context, via, outcome string, count int64) {
	if a.OnMention != nil && count > 0 {
		a.OnMention(ctx, via, outcome, count)
	}
}

func teamCommentVia(via string) (string, bool) {
	switch via {
	case ViaWeb:
		return "web", true
	case ViaCLI, "cli":
		return "cli", true
	case "slack":
		return "slack", true
	default:
		return "", false
	}
}

func teamCommentMetricVia(via string) string {
	if v, ok := teamCommentVia(via); ok {
		return v
	}
	return "other"
}

// teamComment appends a human-only team discussion message (D4, D5, D15): never queued, never
// steered, never exposed to agent room_read or briefs, and refused from MCP surfaces. Text is
// validated and redacted before mention extraction and persistence; mentions are stored best-effort.
func (a *Actor) teamComment(ctx context.Context, p authn.Principal, room *v1alpha1.Room, gh policy.GitHubStanding, act Action, via string, d envelope.Draft) (envelope.Event, string) {
	cv, ok := teamCommentVia(via)
	if !ok {
		a.recordTeamComment(ctx, "other", "refused")
		return envelope.Event{}, rejectNotPermitted
	}
	delivery := envelope.DeliveryNone
	if act.Delivery != "" {
		delivery = envelope.Delivery(act.Delivery)
	}
	payload := envelope.MessagePayload{
		Kind:     envelope.KindTeamComment,
		Text:     act.Text,
		Delivery: delivery,
		Via:      cv,
	}
	if err := payload.ValidateTeamComment(); err != nil {
		a.recordTeamComment(ctx, cv, "refused")
		return envelope.Event{}, rejectBadAction
	}
	d.Type, d.Payload = envelope.Message, envelope.Must(payload)
	d, err := a.redacted(ctx, d)
	if err != nil {
		a.recordTeamComment(ctx, cv, "refused")
		return envelope.Event{}, rejectLogUnavailable
	}
	var stored envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &stored); err != nil {
		a.recordTeamComment(ctx, cv, "refused")
		return envelope.Event{}, rejectLogUnavailable
	}
	authorLogin := strings.ToLower(strings.TrimSpace(gh.Login))
	if authorLogin == "" && a.AuthorLogin != nil {
		authorLogin = strings.ToLower(strings.TrimSpace(a.AuthorLogin(ctx, room, p)))
	}
	if !validHumanGitHubLogin(authorLogin) {
		authorLogin = ""
	}
	rawMentions := envelope.ExtractMentions(stored.Text)
	var mentions []string
	for _, m := range rawMentions {
		if authorLogin != "" && m == authorLogin {
			continue
		}
		mentions = append(mentions, m)
	}
	if len(mentions) > 0 {
		// Mentions were extracted from redacted text via envelope.ExtractMentions (already bounded
		// to MaxTeamMentions valid lowercase logins); do not re-check len(stored.Text) <= MaxHumanMessage
		// because [REDACTED:<rule>] substitution can legitimately expand a near-cap comment.
		stored.Mentions = mentions
		d.Payload = envelope.Must(stored)
	}
	ev, dup, err := a.Log.Append(ctx, d)
	if err != nil {
		a.recordTeamComment(ctx, cv, "refused")
		return envelope.Event{}, reason(err)
	}
	if dup {
		a.recordTeamComment(ctx, cv, "duplicate")
		return ev, ""
	}
	a.recordTeamComment(ctx, cv, "accepted")
	if len(mentions) > 0 && a.Mentions != nil {
		n, merr := a.Mentions.RecordMentions(ctx, room.Name, ev.Seq, authorLogin, mentions)
		if merr != nil {
			if a.Logger != nil {
				a.Logger.WarnContext(ctx, "team comment appended, mentions not recorded", "room", room.Name, "seq", ev.Seq, errAttr(merr))
			}
		} else if n > 0 {
			a.recordMention(ctx, cv, "recorded", int64(n))
		}
	}
	return ev, ""
}

func (a *Actor) takeSteerSlot(runID, principal string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.steerCounts == nil {
		a.steerCounts = map[steerKey]int{}
	}
	k := steerKey{runID: runID, principal: principal}
	if a.steerCounts[k] >= maxSteerNowPerRun {
		return false
	}
	if len(a.steerCounts) >= maxSteerCountKeys {
		clear(a.steerCounts)
	}
	a.steerCounts[k]++
	return true
}

// steerNow delivers a collaborator's note to the running agent through the system driver's
// fence without moving the driver token (D1). When a human holds the token (D4), no run is
// live, or the person reached the per-run steer cap (A3), the note stays queued.
func (a *Actor) steerNow(ctx context.Context, p authn.Principal, room *v1alpha1.Room, st store.RoomState, sub policy.Subject, act Action, via string, d envelope.Draft) (envelope.Event, json.RawMessage, string) {
	if strings.TrimSpace(act.Text) == "" || len(act.Text) > intent.MaxSteerText {
		a.recordSteer(ctx, via, "refused")
		return envelope.Event{}, nil, rejectBadAction
	}
	d.Type = envelope.Message
	d.Payload = envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: act.Text, Delivery: envelope.DeliveryQueued})
	d, err := a.redacted(ctx, d)
	if err != nil {
		a.recordSteer(ctx, via, "refused")
		return envelope.Event{}, nil, rejectLogUnavailable
	}
	var stored envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &stored); err != nil {
		a.recordSteer(ctx, via, "refused")
		return envelope.Event{}, nil, rejectLogUnavailable
	}
	ev, err := a.Log.Enqueue(ctx, d, d.Actor.ID, stored.Text)
	if err != nil {
		a.recordSteer(ctx, via, "refused")
		return envelope.Event{}, nil, reason(err)
	}
	// D4: a human holder is never overridden; queue and record a request for the holder.
	if !sub.SystemHolder {
		if st.Driver != "" && st.Driver != p.ID {
			reqDraft := envelope.Draft{
				RoomID:       room.Name,
				Actor:        d.Actor,
				Type:         envelope.StateChanged,
				Origin:       envelope.OriginBroker,
				OriginClient: d.OriginClient + ":steer_requested",
				OriginSeq:    d.OriginSeq,
				Payload:      envelope.StatePayload("steer_requested", map[string]any{"by": p.ID, "holder": st.Driver, "ref": ev.Seq}),
			}
			if _, _, err := a.Log.Append(ctx, reqDraft); err != nil && a.Logger != nil {
				a.Logger.WarnContext(ctx, "steer_now queued, holder notice not recorded", "room", room.Name, "ref", ev.Seq, "err", err)
			}
		}
		a.recordSteer(ctx, via, "queued")
		return ev, envelope.Must(map[string]any{"result": "queued", "holder": st.Driver, "ref": ev.Seq}), ""
	}
	run, ok := a.running(room.Name)
	if !ok {
		a.recordSteer(ctx, via, "queued")
		return ev, envelope.Must(map[string]any{"result": "queued", "ref": ev.Seq}), ""
	}
	if !a.takeSteerSlot(run.ID, p.ID) {
		if a.OnReject != nil {
			a.OnReject(ctx, rejectSteerCap)
		}
		a.recordSteer(ctx, via, "queued")
		return ev, envelope.Must(map[string]any{"result": "queued", "reason": rejectSteerCap, "ref": ev.Seq}), ""
	}
	promoteDraft := d
	promoteDraft.OriginClient = d.OriginClient + ":promote"
	promoted, err := a.Log.PromoteQueued(ctx, room.Name, ev.Seq, st.Driver, st.DriverEpoch, run.ID, promoteDraft)
	if errors.Is(err, store.ErrStaleEpoch) {
		// The driver token moved after Room(): the note is already queued, so leave it queued.
		a.recordSteer(ctx, via, "queued")
		return ev, envelope.Must(map[string]any{"result": "queued", "ref": ev.Seq}), ""
	}
	if err != nil {
		a.recordSteer(ctx, via, "refused")
		return envelope.Event{}, nil, reason(err)
	}
	a.recordSteer(ctx, via, "delivered")
	return promoted, envelope.Must(map[string]any{"result": "delivered", "runId": run.ID, "ref": ev.Seq}), ""
}

// decide records an approver's decision on one of the room's approvals (§6).
// The store's UPDATE … WHERE pending, under the room's row lock, is the fence:
// the first valid decision wins and a later one gets already_decided; one past
// the deadline, read under the same lock, gets approval_expired. With
// four-eyes on, nobody who prompted the run decides (OD-16).
func (a *Actor) decide(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action, d envelope.Draft) (envelope.Event, string) {
	why := strings.TrimSpace(act.Reason)
	if (act.Decision != store.ApprovalApproved && act.Decision != store.ApprovalDenied) || act.ApprovalID == "" ||
		len(why) > maxDecisionReason { // encoding/json already made it valid UTF-8
		return envelope.Event{}, rejectBadAction
	}
	ap, err := a.Log.Approval(ctx, act.ApprovalID)
	switch {
	case errors.Is(err, store.ErrNoApproval):
		return envelope.Event{}, rejectBadAction
	case err != nil:
		return envelope.Event{}, rejectLogUnavailable
	case ap.RoomID != room.Name: // another room's approval is no approval here
		return envelope.Event{}, rejectBadAction
	}
	if room.Spec.Approvals.FourEyes && slices.Contains(ap.Prompters, p.ID) {
		return envelope.Event{}, rejectFourEyes
	}
	if ap.DigestBound() { // HR28: a protected-path push is a maintainer's, as on Slack
		if a.Writes == nil {
			return envelope.Event{}, rejectNotPermitted
		}
		switch writes, err := a.Writes(ctx, room, p); {
		case err != nil:
			return envelope.Event{}, reasonAccessUnverified
		case !writes:
			return envelope.Event{}, rejectNotPermitted
		}
	}
	if why != "" { // the agent reads it: redacted like every human payload (§4)
		if why, d.Redactions, err = a.redactText(ctx, why); err != nil {
			return envelope.Event{}, rejectLogUnavailable
		}
	}
	ev, _, err := a.Log.Decide(ctx, ap.ID, act.Decision, p.ID, why, d)
	if err == nil && ap.State == store.ApprovalPending && a.OnDecided != nil { // a replay was observed once already
		a.OnDecided(a.now().Sub(ap.RequestedAt))
	}
	return done(ev, err)
}

// receives reports whether to may take the token from a give: a collaborator or
// better, or the room's own system holder, the one it falls back to.
func (a *Actor) receives(room *v1alpha1.Room, st store.RoomState, to string) bool {
	if strings.HasPrefix(to, "system:") {
		return to == room.Spec.Driver || to == st.FallbackDriver
	}
	sub := a.Groups.Resolve(room, authn.Principal{Kind: envelope.ActorHuman, ID: to}, "", true)
	return strings.HasPrefix(to, "human:") && sub.Role >= policy.Collaborator
}

// invite adds or changes a member on the Room CR and records it (§1: owner only). Principal may be
// a raw "human:<sub>" or "@<github-login>" resolved through ResolveGitHubLogin (D16).
func (a *Actor) invite(ctx context.Context, room *v1alpha1.Room, st store.RoomState, act Action, d envelope.Draft) (envelope.Event, string) {
	if policy.ParseRole(act.MemberRole) == policy.None {
		return envelope.Event{}, rejectBadAction
	}
	principal := act.Principal
	if login, ok := strings.CutPrefix(principal, "@"); ok {
		if !inviteGitHubLogin.MatchString(login) {
			return envelope.Event{}, rejectBadAction
		}
		if a.ResolveGitHubLogin == nil {
			return envelope.Event{}, slackNotLinked
		}
		var why string
		principal, why = a.ResolveGitHubLogin(ctx, room.Spec.Repository, login)
		if why != "" {
			return envelope.Event{}, why
		}
	}
	if !memberPrincipal.MatchString(principal) {
		return envelope.Event{}, rejectBadAction
	}
	if a.Rooms == nil {
		return envelope.Event{}, rejectLogUnavailable
	}
	updated := room.DeepCopy()
	members := []v1alpha1.Member{}
	for _, m := range updated.Spec.Members {
		if m.Principal != principal {
			members = append(members, m)
		}
	}
	if len(members) >= 20 { // the CRD's MaxItems
		return envelope.Event{}, rejectBadAction
	}
	members = append(members, v1alpha1.Member{Principal: principal, Role: act.MemberRole, Approver: act.Approver})
	updated.Spec.Members = members
	// The token stays with a collaborator or better: the holder hands it over before
	// being demoted (review 4.2 M6).
	if principal == st.Driver &&
		a.Groups.Resolve(updated, authn.Principal{Kind: envelope.ActorHuman, ID: st.Driver}, "", true).Role < policy.Collaborator {
		return envelope.Event{}, rejectBadAction
	}
	// Update, not a patch: the room's resourceVersion makes a concurrent change a conflict.
	if err := a.Rooms.Update(ctx, updated); err != nil {
		switch {
		case apierrors.IsConflict(err):
			return envelope.Event{}, rejectConflict
		case apierrors.IsInvalid(err):
			return envelope.Event{}, rejectBadAction
		}
		return envelope.Event{}, rejectLogUnavailable
	}
	d.Type = envelope.Participant
	d.Payload = envelope.Must(envelope.ParticipantPayload{Principal: principal, Change: "role_changed",
		Role: act.MemberRole, Approver: act.Approver})
	return done3(a.Log.Append(ctx, d))
}
