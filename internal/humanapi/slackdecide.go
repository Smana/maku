// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/store"
)

// The decide core behind POST /api/chat/decisions: the one path a chat adapter decides an approval
// through. Every refusal is a closed code, so the adapter never retries one and the provider never
// redelivers one (D1, D13). The identity is resolved, never asserted (D3): the click names a chat
// user, chat_links names the account, and GitHub names what that account may write.

// slackDecidableClass is the one class a chat decision may decide (D13): a constant, never config, so a
// widening costs a code change and a design.
const slackDecidableClass = "forge.push"

// §1's closed result codes, the route's whole vocabulary. Where the room page already answers the
// same string (acts.go's rejections, which the browser frames carry), it is the same constant: one
// vocabulary, two surfaces.
const (
	slackNotPermitted         = rejectNotPermitted
	slackAlreadyDecided       = rejectDecided
	slackApprovalExpired      = rejectExpired
	slackFourEyes             = rejectFourEyes
	slackSealed               = rejectSealed
	slackRateLimited          = rejectRateLimited
	slackNotLinked            = "not_linked"      // no chat_links row, or no GitHub identity on the account
	slackLinkUnverified       = "link_unverified" // ZITADEL or GitHub could not be asked
	slackRepositoryPermission = "repository_permission"
	slackBindingMismatch      = "binding_mismatch"
	slackNotSupported         = "not_supported"
	slackNotFound             = "not_found"
	slackBadRequest           = "bad_request"
	slackUnavailable          = "unavailable"
)

var (
	// slackChannelRE, slackMessageTSRE and slackApprovalIDRE are §1's remaining field shapes: a
	// channel (C), a private channel (G) or a direct message (D, the v5 DM cockpit). slackUserRE is the
	// link's (chatlink.go), reused so the two surfaces cannot disagree about who a click names.
	slackChannelRE   = regexp.MustCompile(`^[CGD][A-Z0-9]{2,20}$`)
	slackMessageTSRE = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,8}$`)
	// slackApprovalIDRE is a ULID: bridgeapi is the only producer of an approval id.
	slackApprovalIDRE = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
)

// slackDecisionResult is the route's whole answer: one key, one closed code, never a sentence.
type slackDecisionResult struct {
	Result string `json:"result"`
}

// SlackDecideStore is the part of the store the route reads and writes; *store.Store has it.
type SlackDecideStore interface {
	Approval(ctx context.Context, id string) (store.Approval, error)
	Decide(ctx context.Context, approvalID, decision, by, reason string, d envelope.Draft) (envelope.Event, store.Approval, error)
	Room(ctx context.Context, id string) (store.RoomState, error)
}

// SlackDecider is the decide core of every chat provider: the readings standing is resolved from.
// ChatProof has already named the caller and its workspace. Groups is left zero on purpose (D15):
// the broker holds no token for the linked human, so standing is exactly the Room CR's, and an
// agents-admin who is neither the room's owner nor one of its approvers is refused here and decides
// on the room page.
type SlackDecider struct {
	Store     SlackDecideStore
	Rooms     client.Reader
	Namespace string
	Groups    policy.Groups
	Identity  *ghidentity.Resolver
	Access    *repoaccess.Checker
	Runs      Runs
	Metrics   *metrics.Set
	OnDecided func(time.Duration)
	Logger    *slog.Logger

	mu     sync.Mutex
	limits map[string]*rate.Limiter // (team,user) → 10/min, burst 5, per replica
}

// allow takes one press of (team,user): 10 a minute, burst 5, per replica (P22). A person presses
// a button a few times and never in a stream, so this is not the room page's 10/s.
func (d *SlackDecider) allow(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return takeBounded(&d.limits, key, rate.Every(6*time.Second), 5, time.Now())
}

func (d *SlackDecider) log() *slog.Logger {
	if d.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return d.Logger
}

// failed is one unreadable store: the code says nothing about what could not be read (§1: the App
// retries it), and the line names the read, never its value.
func (d *SlackDecider) failed(ctx context.Context, what string, err error) string {
	d.log().WarnContext(ctx, "slack decision unreadable", "read", what, "err", err)
	return slackUnavailable
}

// slackDecision is one resolved press: the linked human, the surface whose idempotency scope it
// takes, the approval, the branch hint and the decision. room, when set, is the room the press was
// bound to: an approval of any other room decides nothing (v5 chat, target_mismatch).
type slackDecision struct {
	sub, surface, room           string
	approvalID, branch, decision string
	proof                        string // the chat proof word the decided event records
	// shown is what a signed card displayed in its bound block, when the press was signed (bind
	// set): it must be the line the broker derives from the approval (v5 §3.3 step 5).
	shown string
	bind  bool
}

// decideAs is §2's resolution from step 4 on, for a press whose human is already resolved. It
// returns §1's code: the recorded decision, or the refusal.
func (d *SlackDecider) decideAs(ctx context.Context, in slackDecision) string {
	sub := in.sub
	// 4. The room: the approval row names it, and the body cannot, so a card cannot be pointed at
	// another room's approval. The log's state says whether the room is sealed.
	ap, err := d.Store.Approval(ctx, in.approvalID)
	switch {
	case errors.Is(err, store.ErrNoApproval):
		return slackNotFound
	case err != nil:
		return d.failed(ctx, "approval", err)
	case in.room != "" && ap.RoomID != in.room:
		return chatTargetMismatch
	}
	st, err := d.Store.Room(ctx, ap.RoomID)
	switch {
	case errors.Is(err, store.ErrNoRoom):
		return slackNotFound
	case err != nil:
		return d.failed(ctx, "room state", err)
	}
	// 5. The class (D13): free, and before any GitHub read, so a class this route does not decide
	// never costs one.
	if ap.Class != slackDecidableClass {
		return slackNotSupported
	}
	// 6. The Room CR: standing is the CR's alone (D15), so its spec is the whole input.
	room := &v1alpha1.Room{}
	err = d.Rooms.Get(ctx, client.ObjectKey{Namespace: d.Namespace, Name: ap.RoomID}, room)
	switch {
	case apierrors.IsNotFound(err):
		return slackNotFound
	case err != nil:
		return d.failed(ctx, "room", err)
	case st.Sealed:
		return slackSealed
	case in.bind && !sameDecideLine(room.Spec.Repository, ap.BindingBranch, ap.BindingDigest, in.shown):
		// The approval a maintainer read is the one the value names, or nothing is decided.
		return chatTextHashMismatch
	}
	// 7–10. The two standings, through ResolveWithGitHub. The zero Groups is D15: an empty group
	// name never matches, so admin standing never short-cuts here. WebUI true is a fact about the
	// surface, not a grant: Decide is uiOnly, and nothing here is reachable by a token a local
	// agent can drive.
	p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:" + sub, Sub: sub}
	crDecides := policy.Allowed(d.Groups.Resolve(room, p, "", true), policy.Decide)
	// Fast path before any GitHub read: if neither the Room CR nor any github:<login> approver
	// grants Decide, no GitHub check can make p an approver here (D15).
	if !crDecides && len(policy.GitHubApprovers(room)) == 0 {
		return slackNotPermitted
	}
	if room.Spec.Repository == "" || d.Identity == nil || d.Access == nil {
		return slackNotPermitted
	}
	login, reject := chatGitHubLogin(ctx, d.Identity, room, sub)
	if reject != "" {
		return reject
	}
	// Before spending a CanWrite read on a factory room, require either CR approver standing or a
	// github:<login> approver entry (#879, D15).
	isApprover := policy.IsGitHubApprover(room, login)
	if !crDecides && !isApprover {
		return slackNotPermitted
	}
	writes, reject := chatGitHubCanWrite(ctx, d.Access, room.Spec.Repository, login)
	if reject != "" {
		return reject
	}
	gh := policy.GitHubStanding{Login: login, CanWrite: writes, IsMaintainer: writes && isApprover}
	subj := d.Groups.ResolveWithGitHub(room, p, "", true, gh)
	if !policy.Allowed(subj, policy.Decide) {
		if !writes && isApprover {
			return slackRepositoryPermission
		}
		return slackNotPermitted
	}
	if !writes {
		return slackRepositoryPermission
	}
	// 11. The binding (D5, D6): the row recorded the run's branch when it was requested, and the
	// run is re-read now. The hint must be both, so a card that outlived the state it was drawn from
	// decides nothing, and an approval that binds no branch at all decides nothing.
	expected, watched := "", false
	for _, run := range d.Runs.InRoom(ap.RoomID) {
		if run.ID == ap.RunID {
			expected, watched = run.Branch, true
		}
	}
	if ap.DigestBound() && !watched {
		// HR28: a digest-bound row outlives its run, and the broker checked its branch against the
		// run's claim when the factory requested it. With the run gone from the watch, the row's
		// binding is the branch; while the watch still holds the run, the run's must agree.
		expected = ap.BindingBranch
	}
	if ap.BindingBranch == "" || expected == "" || in.branch != expected || ap.BindingBranch != expected {
		return slackBindingMismatch
	}
	// 12. Four eyes (OD-16), on the row's own prompters: the room page compares the same field, so
	// the two surfaces can never disagree about who is excluded.
	if room.Spec.Approvals.FourEyes && slices.Contains(ap.Prompters, "human:"+sub) {
		return slackFourEyes
	}
	// 13. The decision, through the store's one fence (D7): unchanged, under an idempotency scope of
	// its own, so a Slack retry replays and the opposite decision is not a replay.
	dr := envelope.Draft{
		RoomID: ap.RoomID, RunID: ap.RunID,
		Actor:  envelope.Actor{Kind: envelope.ActorHuman, ID: "human:" + sub}, // D8: the person, never the App
		Origin: envelope.OriginClient,
		// The surface is in the scope, not the actor: one key per approval, and one per decision
		// within it (D7), so a replayed click replays and the opposite decision is not a replay.
		OriginClient: "human:" + sub + ":" + in.surface + ":" + ap.ID,
		OriginSeq:    decisionSeq[in.decision],
	}
	if in.proof != "" { // the store keeps the proof word alone of this payload
		dr.Payload = envelope.Must(envelope.ApprovalDecidedPayload{Proof: in.proof})
	}
	// The reason is empty, always (D12): this surface carries a decision and never a sentence.
	_, _, err = d.Store.Decide(ctx, ap.ID, in.decision, "human:"+sub, "", dr)
	switch {
	case errors.Is(err, store.ErrAlreadyDecided):
		return slackAlreadyDecided
	case errors.Is(err, store.ErrApprovalExpired):
		return slackApprovalExpired
	case errors.Is(err, store.ErrSealed):
		return slackSealed
	case errors.Is(err, store.ErrNoApproval):
		return slackNotFound
	case errors.Is(err, store.ErrBadDecision):
		return slackBadRequest
	case err != nil:
		return d.failed(ctx, "decision", err)
	}
	if ap.State == store.ApprovalPending && d.OnDecided != nil { // a replay was already observed once
		d.OnDecided(time.Since(ap.RequestedAt))
	}
	return in.decision
}

// decisionSeq is the idempotency key's seq: one key per (approval, decision), so an approval's
// denial is never the stored replay of its approval.
var decisionSeq = map[string]int64{store.ApprovalApproved: 1, store.ApprovalDenied: 2}

// sameDecideLine compares the broker-derived DecideLine against the card's bound text, matching the
// GitHub repository name case-insensitively while holding the prefix, branch and bundle digest to an
// exact constant-time match.
func sameDecideLine(repository, branch, digest, shown string) bool {
	if repository == "" {
		return false
	}
	rest, ok := strings.CutPrefix(shown, "Push to ")
	if !ok {
		return false
	}
	shownRepo, _, ok := strings.Cut(rest, " ")
	if !ok || len(shownRepo) != len(repository) || !strings.EqualFold(repository, shownRepo) {
		return false
	}
	return sameID(intent.DecideLine(shownRepo, branch, digest), shown)
}
