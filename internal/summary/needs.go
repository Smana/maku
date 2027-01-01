// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/envelope"
	reasonwords "github.com/Smana/maku/internal/factory/reasons"
)

// The needs/v1 kinds. Each kind folds into one of the five closed inbox types below via NeedType.
const (
	NeedPlanConfirmation   = "plan_confirmation"   // a scoper's proposed split, for a maintainer to accept
	NeedPlanReview         = "plan_review"         // a plan-first task's proposed plan waiting on approval (phase F6)
	NeedApproval           = "approval"            // a requested approval the caller may decide here
	NeedCapabilityApproval = "capability_approval" // a pending cloud capability request awaiting review
	NeedQuestion           = "question"            // the issue's author answers the scoper (SC8)
	NeedMention            = "mention"             // a teammate @mentioned the caller in Team (D13)
	NeedMerge              = "merge"               // a maintainer merges, or approves, the pull request
	NeedReview             = "review"              // the caller is one of the pull request's requested reviewers
	NeedFailedCheck        = "failed_check"        // a check the factory waited on never settled
	NeedRecovery           = "recovery"            // nothing runs on alone: a maintainer decides whether to retry
	NeedHold               = "hold"                // a person's hold on the room keeps the task Queued (N3)
)

// The five closed inbox types, in urgency order: question, plan, review, blocked, failed (phase G5).
const (
	TypeQuestion = "question"
	TypePlan     = "plan"
	TypeReview   = "review"
	TypeBlocked  = "blocked"
	TypeFailed   = "failed"
)

// typeOrder is the five inbox types' urgency order: the first key of Ordered and Inbox.
var typeOrder = [...]string{TypeQuestion, TypePlan, TypeReview, TypeBlocked, TypeFailed}

// kindOrder is the tie-break order within the same inbox type.
var kindOrder = [...]string{NeedQuestion, NeedMention, NeedPlanConfirmation, NeedPlanReview, NeedMerge, NeedReview,
	NeedApproval, NeedCapabilityApproval, NeedFailedCheck, NeedHold, NeedRecovery}

// NeedKinds returns every needs/v1 kind this package derives.
func NeedKinds() []string { return slices.Clone(kindOrder[:]) }

// NeedTypes returns the five closed inbox types in urgency order.
func NeedTypes() []string { return slices.Clone(typeOrder[:]) }

// NeedType folds a needs/v1 kind into its closed inbox type, or "" for an unknown kind.
func NeedType(kind string) string {
	switch kind {
	case NeedQuestion, NeedMention:
		return TypeQuestion
	case NeedPlanConfirmation, NeedPlanReview:
		return TypePlan
	case NeedMerge, NeedReview:
		return TypeReview
	case NeedHold, NeedFailedCheck, NeedApproval, NeedCapabilityApproval:
		return TypeBlocked
	case NeedRecovery:
		return TypeFailed
	default:
		return ""
	}
}

func typeRank(t string) int {
	if i := slices.Index(typeOrder[:], t); i >= 0 {
		return i
	}
	return len(typeOrder)
}

func effectiveType(n Need) string {
	if n.Type != "" {
		return n.Type
	}
	return NeedType(n.Kind)
}

// kindRank is a kind's place in kindOrder; a kind this package does not know sorts last.
func kindRank(kind string) int {
	if i := slices.Index(kindOrder[:], kind); i >= 0 {
		return i
	}
	return len(kindOrder)
}

// terminalPhases are the task phases where the task has ended and no need may remain open.
var terminalPhases = map[string]bool{
	"Done":     true,
	"NoOp":     true,
	"Stopped":  true,
	"Closed":   true,
	"Rejected": true,
	"Reverted": true,
	"Sealed":   true,
}

// IsTerminalPhase reports whether phase is an ended task phase whose needs are stale.
func IsTerminalPhase(phase string) bool { return terminalPhases[phase] }

func taskEnded(f *envelope.TaskFacts) bool { return f != nil && terminalPhases[f.Phase] }

// NeedsIn is one room, as the caller sees it (CD21). Sealed, and facts that cannot be read,
// contribute nothing.
type NeedsIn struct {
	Room       string
	URL        string // the room page
	Repository string // owner/name, for the sentences and the pull request's URL
	Sealed     bool
	FactsRead  bool // false: the room's state could not be read
	Facts      *envelope.TaskFacts
	FactsAt    time.Time      // the ts of the event that carried Facts
	Approvals  []Approval     // the live approvals the caller may decide, as the fold lists them
	GitHub     GitHubStanding // what only the server can resolve
	Caller     Caller         // what the policy says, and how the caller reads the room
	Now        time.Time
	// PRClosed and QuestionAnswered drop stale needs whose pull request merged/closed or whose
	// question was answered elsewhere (phase G5).
	PRClosed         bool
	QuestionAnswered bool
}

// GitHubStanding is the caller's standing where a merge, a review and an answer happen (CD26): their
// login, whether they may write the room's repository, and the pull request's requested reviewers. The
// server resolves it once per room and hands it to every derivation, so the rows, the summary and the
// tools agree.
type GitHubStanding struct {
	Login     string
	MayWrite  bool
	Reviewers []string
}

// Caller is who asks, from where the action happens: the policy decides an approval, closing a room and
// releasing a hold; GitHub decides the rest (CD26). RoomScoped is a sponsored principal: the App reads a
// room's needs, never a login's, and every item's action is a link it cannot follow for anyone.
type Caller struct {
	WebUI      bool // decides approvals in the browser
	CanDecide  bool // the policy's Decide: an approval item
	CanClose   bool // the policy's Close: a question, a recovery
	CanRelease bool // the policy's StartRun, as summary.Hold asks it: a hold
	RoomScoped bool
}

// NeedAction is a need's one thing to do, and where.
type NeedAction struct {
	Kind  string `json:"kind"`  // decide | comment | answer | merge | review | retry | release | close
	Label string `json:"label"` // one sentence
	URL   string `json:"url,omitempty"`
}

// NeedSource says where an item was derived from. It is for the tests, not for the reader, so it is
// never in the object the surfaces render.
type NeedSource struct {
	Kind   string `json:"kind"` // approval | facts | mention | review_request | room
	Seq    int64  `json:"seq,omitempty"`
	Reason string `json:"reason,omitempty"` // the factory's wait reason
}

// Items is needs/v1 for one room as the caller sees it (CD21, CD26): the one derivation the room rows,
// the room summary, /api/needs, the CLI, the tools and the web panel all read. A sealed room, and a room
// whose state cannot be read, contribute nothing: no item's link may point at work that moved (Review
// Focus 2). The items are not ordered here: Ordered is the only order (CD21).
func Items(in NeedsIn) []Need {
	if in.Sealed || !in.FactsRead || taskEnded(in.Facts) {
		return nil
	}
	var out []Need
	if n, ok := factsNeed(in); ok {
		out = append(out, n)
	}
	if in.Caller.CanDecide {
		out = append(out, approvalNeeds(in)...)
	}
	return out
}

func isIssueAuthor(f *envelope.TaskFacts, login string) bool {
	return f != nil && f.Issue != nil && f.Issue.Author != "" && login != "" && strings.EqualFold(f.Issue.Author, login)
}

// factsNeed is the one need a room's task facts imply: the phase and the reason say which, and the
// caller's standing says whose it is. One room is one task, so its facts are at most one need; the
// room's live approvals are the other source.
func factsNeed(in NeedsIn) (Need, bool) {
	f := in.Facts
	switch {
	case f == nil || taskEnded(f):
		return Need{}, false
	// Split: a proposed split reached nobody: Merge needs a pull request and Answer needs needs_author,
	// so the row had no need and no step (G4). A plan confirmation has no pull-request precondition,
	// which is exactly what it needs (needs/v1).
	case f.Phase == "Escalated" && f.Reason == "split_proposed":
		return planConfirmationNeed(in, f), true
	// Plan review (phase F6): a plan-first task waits for the issue's author or a maintainer to
	// approve, revise, or split the proposed plan.
	case f.Phase == "AwaitingHuman" && f.Reason == "plan_review" && (in.Caller.CanClose || in.GitHub.MayWrite || isIssueAuthor(f, in.GitHub.Login) || in.Caller.RoomScoped):
		return planReviewNeed(in, f), true
	// Review before merge: a requested reviewer is asked for the review the merge then follows, so one
	// pull request is one item for them (CD26). It is GitHub's to decide, as a merge is, and it lives as
	// long as the merge does: the facts keep their PR after it merged, so a phase other than
	// AwaitingHuman's would hand a requested reviewer a review of work that already landed (Review
	// Focus 2).
	case !in.PRClosed && f.Phase == "AwaitingHuman" && f.PR != nil && in.GitHub.Login != "" && slices.ContainsFunc(in.GitHub.Reviewers, func(l string) bool {
		return strings.EqualFold(l, in.GitHub.Login)
	}):
		return reviewNeed(in, f), true
	// CD26: a merge is GitHub's, not the room's: whoever may write the repository sees it, whether or
	// not they own the room the task's log lives in. The prose is waiting.go's MergeNeed, so Approve and
	// "approve the current commit" come from one table (AM3).
	case !in.PRClosed && f.Phase == "AwaitingHuman" && f.PR != nil && (in.GitHub.MayWrite || in.Caller.RoomScoped):
		return mergeNeed(in, f)
	// failed_check: a check the factory waited on is the one thing a person re-runs or the factory
	// retries, and re-running it is GitHub's too. Once the task escalated on it, the room's owner may
	// retry or close it as well.
	case (!in.PRClosed || f.PR == nil) && f.Phase != "Merged" && f.Phase != "Verifying" && failedChecks()[f.Reason] &&
		(in.GitHub.MayWrite || in.Caller.RoomScoped || f.Phase == "Escalated" && in.Caller.CanClose):
		return failedCheckNeed(in, f), true
	// hold: summary.Hold's two Queued reasons, for a caller the policy's StartRun lets release them.
	case f.Phase == "Queued" && holds()[f.Reason] != "" && in.Caller.CanRelease:
		return holdNeed(in, f), true
	// question: the scoper bounced the task to its issue's author (SC8), and the room's owner is who
	// can close the room over it.
	case f.Phase == "Escalated" && f.Reason == "needs_author":
		if in.QuestionAnswered || !in.Caller.CanClose && !isIssueAuthor(f, in.GitHub.Login) && !in.Caller.RoomScoped {
			return Need{}, false
		}
		n, ok := QuestionNeed(f)
		if !ok {
			return Need{}, false
		}
		n.Why, n.Issue = whyOf(f.Reason), issueNumber(f)
		n.Act = "answer"
		n.Action = NeedAction{Kind: "answer", Label: fmt.Sprintf("answer on issue #%s", n.ID), URL: n.URL}
		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason}), true
	// recovery: every other escalation. Nothing runs on alone, whatever stopped the task, so whoever may
	// retry it (a maintainer, by GitHub's write) or close its room is asked. A pull request merged or
	// closed meanwhile ends the task on the factory's next pass, which then reads no retry.
	case f.Phase == "Escalated" && (!in.PRClosed || f.PR == nil) && (in.Caller.CanClose || in.GitHub.MayWrite || in.Caller.RoomScoped):
		return recoveryNeed(in, f), true
	}
	return Need{}, false
}

// planConfirmationNeed is a scoper's proposed split (G4): a maintainer comments to accept the parts, or
// to run the task whole. Its sentence is nextStep's, so the need and the NEXT box say the same thing.
func planConfirmationNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	n := Need{Kind: NeedPlanConfirmation, Act: "split", ID: number(issueNumber(f)), Issue: issueNumber(f),
		Why: whyOf(f.Reason), URL: issueURL(in, f),
		What: clipWhat("a maintainer reads the proposed parts on the issue, then comments `/factory split` to accept them, or `/factory retry` to run the task whole")}
	if n.Issue > 0 {
		n.What = clipWhat(fmt.Sprintf("a maintainer comments `/factory split` on issue #%d to accept the parts, or `/factory retry` to run the task whole", n.Issue))
	}
	n.Action = NeedAction{Kind: "comment", Label: "comment on the issue", URL: n.URL}
	return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
}

// planReviewNeed is a plan-first task's proposed plan waiting for approval, revision, or split (F6).
func planReviewNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	id := number(issueNumber(f))
	if id == "" {
		id = "plan_review"
	}
	n := Need{Kind: NeedPlanReview, Act: "plan", ID: id, Issue: issueNumber(f),
		Why: whyOf(f.Reason), URL: firstURL(issueURL(in, f), in.URL),
		What: clipWhat("the author or a maintainer reviews the proposed plan, then approves, revises, or splits it")}
	if n.Issue > 0 {
		n.What = clipWhat(fmt.Sprintf("the author or a maintainer reviews the proposed plan on issue #%d, then approves, revises, or splits it", n.Issue))
	}
	n.Action = NeedAction{Kind: "plan", Label: "review the plan on the issue", URL: n.URL}
	return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
}

// reviewNeed is the review the caller owes: they are in the pull request's requested reviewers, and a
// review is GitHub's to decide (CD26).
func reviewNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	n := Need{Kind: NeedReview, ID: number(prNumber(f)), PR: prNumber(f), Why: whyOf(f.Reason),
		URL:  firstURL(urlOf(f.PR), pullURL(in, f)),
		What: clipWhat(fmt.Sprintf("a maintainer reviews PR #%d: the head is yours to read and the merge follows your review", prNumber(f)))}
	n.Action = NeedAction{Kind: "review", Label: fmt.Sprintf("review PR #%d", prNumber(f)), URL: n.URL}
	return stamp(n, in, NeedSource{Kind: "review_request"})
}

// mergeNeed is a pull request a maintainer merges — or approves, when the facts say an approval returns
// the hand-off to the gate (AM3). The standing is this derivation's (CD26), the sentence is waiting.go's.
func mergeNeed(in NeedsIn, f *envelope.TaskFacts) (Need, bool) {
	n, ok := MergeNeed(f)
	if !ok {
		return Need{}, false
	}
	// A room row projects the pull request's number, not its URL: the sentence and the link are then
	// built from the room's repository, never left as "the repository".
	if repoOf(f) == "" && in.Repository != "" {
		n.What = MergeHowAfter(f.Reason, in.Repository, f.PR.Number, f.MergeByApproval, f.PR.Head)
	}
	n.PR = f.PR.Number
	n.URL = firstURL(urlOf(f.PR), pullURL(in, f))
	n.Why = whyOf(f.Reason)
	n.Action = NeedAction{Kind: "merge", Label: "open the pull request", URL: n.URL}
	if n.Approve { // an approval of the head returns the pull request to the gate: say approve, never merge by hand
		n.Action.Label = "approve the head on the pull request"
	}
	return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason}), true
}

// failedCheckNeed is a check the factory waited on and no longer will (ci_wait_expired, the tester's
// contract ones, release_age_red, verdict_stale): a person re-runs it, or the factory retries the task.
func failedCheckNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	n := Need{Kind: NeedFailedCheck, ID: f.Reason, Issue: issueNumber(f), PR: prNumber(f),
		Why: whyOf(f.Reason), URL: firstURL(urlOf(f.PR), firstURL(issueURL(in, f), in.URL))}
	n.What = clipWhat("a maintainer checks the failure and re-runs it, or retries the task")
	if s := nextStep(f); s != "" {
		n.What = clipWhat(s)
	}
	n.Action = NeedAction{Kind: "retry", Label: "re-run the check or retry the task", URL: n.URL}
	return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
}

func offeredStepUp(f *envelope.TaskFacts) *DeeperOffer {
	if f == nil || f.Phase != "Escalated" {
		return nil
	}
	return OfferedDeeper(f.Profile)
}

// OfferedDeeper is the step-up offered on an escalated task's profile p, nil when there is none the factory would take.
func OfferedDeeper(p *envelope.ProfileFact) *DeeperOffer {
	if p == nil || p.StepUp == nil {
		return nil
	}
	su := p.StepUp
	if su.Mode != "offered" || su.To == "" {
		return nil
	}
	// A step-up above the cost confirmed for the task is refused (deeper_over_cap): no button for it.
	if c := p.ConfirmedMicroUSD; c > 0 && su.CeilingMicroUSD > c {
		return nil
	}
	return &DeeperOffer{Workflow: su.To, CeilingMicroUSD: su.CeilingMicroUSD}
}

// reasonIssueEdited is a project's task whose issue someone edited since its Start.
const reasonIssueEdited = "issue_edited"

// recoveryNeed is an escalated task: a maintainer decides whether to retry it or to close it. It offers
// what the factory accepts: a retry, unless the task's cap holds (RetryHeld) or its reason takes none.
func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	n := Need{Kind: NeedRecovery, Act: "retry", ID: f.Reason, Issue: issueNumber(f), PR: prNumber(f),
		Why: whyOf(f.Reason), URL: firstURL(issueURL(in, f), in.URL), Deeper: offeredStepUp(f)}
	n.What = "a maintainer retries the task from its room to run it again, or closes the room"
	if n.Issue > 0 {
		n.What = clipWhat(fmt.Sprintf("a maintainer comments `/factory retry` on issue #%d to run it again, or closes the room", n.Issue))
	}
	n.Action = NeedAction{Kind: "retry", Label: "retry the task or close the room", URL: in.URL}
	if w := LostWords(f.WaitsFor); w != "" { // no run failed: an issue the task needs is lost
		lost, retry := AskWords(f.Reason, f.WaitsFor)
		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, lost
		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to %s, or drops %s from its room", w, n.Issue, retry, DropWords(f.WaitsFor)))
		n.Action.Label = retry + " or drop " + DropWords(f.WaitsFor)
		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
	}
	if f.Reason == reasonIssueEdited && n.Issue > 0 { // no run failed: nobody who may start the task has read its text
		n.Type, n.Deeper = TypeBlocked, nil
		n.What = clipWhat(fmt.Sprintf("a maintainer reads issue #%d as it is now, then comments `/factory retry` on it to run it, or closes the room", n.Issue))
		n.Action.Label = "run it with its new text or close the room"
		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
	}
	if do := notRetried(f.Reason); do != "" {
		n.RetryHeld, n.Act, n.Deeper = true, "", nil
		n.What = clipWhat(do)
		n.Action = NeedAction{Kind: "close", Label: "close the room once that is done", URL: in.URL}
		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
	}
	if f.RetryHeld {
		// F-4: a plain retry would only stop at the cap again, and the factory refuses it.
		n.RetryHeld = true
		n.What = clipWhat("the task's cap leaves less than a whole run, so a retry would stop again: open a new task with a higher cap, or close the room")
		n.Action = NeedAction{Kind: "close", Label: "open a new task with a higher cap, or close the room", URL: in.URL}
		if n.Deeper != nil {
			n.What = clipWhat(fmt.Sprintf("the task's cap leaves less than a whole run, so only a deeper run under `%s` may go on: run it again deeper, or close the room", n.Deeper.Workflow))
			n.Action = NeedAction{Kind: "retry", Label: "run it again deeper or close the room", URL: in.URL}
		} else {
			n.Act = ""
		}
	}
	return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
}

// holdNeed is N3's hold: a factory task waits while a person drives or works in the room, and whoever
// may release the room is the one who ends it.
func holdNeed(in NeedsIn, f *envelope.TaskFacts) Need {
	n := Need{Kind: NeedHold, ID: f.Reason, What: holds()[f.Reason], URL: in.URL,
		Action: NeedAction{Kind: "release", Label: "hand the driver back to the factory", URL: in.URL}}
	if f.Reason == "waiting_room_busy" {
		n.Action.Label = "wait for the other run in the room to end"
	}
	return stamp(n, in, NeedSource{Kind: "room", Reason: f.Reason})
}

// approvalNeeds is one item per live, unexpired, still-undecided approval, sorted by id: the caller is
// asked to decide it here, and never given a command (D4, ruling P18).
func approvalNeeds(in NeedsIn) []Need {
	appr := slices.Clone(in.Approvals)
	slices.SortStableFunc(appr, func(a, b Approval) int { return strings.Compare(a.ID, b.ID) })
	var out []Need
	for _, a := range appr {
		if !a.ExpiresAt.IsZero() && in.Now.After(a.ExpiresAt) {
			continue // the sweep's approval_decided{expired} has not landed yet
		}
		n := Need{Kind: NeedApproval, ID: a.ID, What: a.What, Deadline: a.ExpiresAt, At: a.At,
			URL: in.URL + "#" + a.ID, Action: NeedAction{Kind: "decide", Label: "decide in the room", URL: in.URL + "#" + a.ID}}
		if !in.Caller.WebUI {
			n.Action.Label = "open the room page to decide"
		}
		out = append(out, stamp(n, in, NeedSource{Kind: "approval"}))
	}
	return out
}

// live is the approvals the fold still holds, unexpired at now, oldest id first: what a caller of
// Items passes as Approvals, so the expiry screen is the derivation's too.
func live(pending map[string]Approval, now time.Time) []Approval {
	out := make([]Approval, 0, len(pending))
	for _, id := range slices.Sorted(maps.Keys(pending)) {
		if a := pending[id]; a.ExpiresAt.IsZero() || !now.After(a.ExpiresAt) {
			out = append(out, a)
		}
	}
	return out
}

// Ordered sorts items in the unified five-type urgency order (question, plan, review, blocked,
// failed), then deadline ascending (none last), then kind within type, then room. Every surface
// reads this order so two surfaces cannot disagree.
func Ordered(items []Need) []Need {
	out := slices.Clone(items)
	for i := range out {
		if out[i].Type == "" {
			out[i].Type = NeedType(out[i].Kind)
		}
	}
	slices.SortStableFunc(out, func(a, b Need) int {
		if c := typeRank(effectiveType(a)) - typeRank(effectiveType(b)); c != 0 {
			return c
		}
		az, bz := a.Deadline.IsZero(), b.Deadline.IsZero()
		switch {
		case az != bz: // a deadline sorts before none
			if az {
				return 1
			}
			return -1
		case !az:
			if c := a.Deadline.Compare(b.Deadline); c != 0 {
				return c
			}
		}
		if c := kindRank(a.Kind) - kindRank(b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Room, b.Room)
	})
	return out
}

// Inbox returns items in the unified five-type order with at most one entry per task (room),
// keeping each task's most urgent need (phase G5). Items with an empty room are kept as-is.
func Inbox(items []Need) []Need {
	ordered := Ordered(items)
	if len(ordered) == 0 {
		return ordered
	}
	seen := make(map[string]bool, len(ordered))
	out := make([]Need, 0, len(ordered))
	for _, n := range ordered {
		if n.Room != "" {
			if seen[n.Room] {
				continue
			}
			seen[n.Room] = true
		}
		out = append(out, n)
	}
	return out
}

// Ask is what n asks for, for a view that lists needs beside other things: the word for the link to it, as the
// room list has it (web/src/rooms-list.ts), and a few fixed words with the item's own numbers, never What,
// which may quote an agent.
func (n Need) Ask() (label, text string) {
	switch n.Kind {
	case NeedMerge:
		if n.Approve {
			return "Review", fmt.Sprintf("Approve pull request #%d", n.PR)
		}
		return "Review", fmt.Sprintf("Merge pull request #%d", n.PR)
	case NeedReview:
		return "Review", fmt.Sprintf("Review pull request #%d", n.PR)
	case NeedQuestion:
		if n.Issue > 0 {
			return "Answer", fmt.Sprintf("Answer the question on issue #%d", n.Issue)
		}
		return "Answer", "Answer the question on its issue"
	case NeedMention:
		return "Reply", "Answer in Team"
	case NeedPlanConfirmation:
		return "Review", "Say whether to split the task"
	case NeedPlanReview:
		return "Review", "Review the plan"
	case NeedApproval:
		return "Review", "Approve a pending action"
	case NeedCapabilityApproval:
		return "Review", "Approve a cloud check"
	case NeedHold:
		return "Review", "Let the task go on"
	case NeedFailedCheck:
		return "Retry", "Run the failed check again"
	case NeedRecovery:
		switch {
		case n.ID == reasonIssueEdited:
			return "Review", fmt.Sprintf("Read the new text of issue #%d", n.Issue)
		case n.Type == TypeBlocked: // nothing failed: what the task waited for is not coming
			return "Decide", "Start the task anyway, or drop it"
		case n.RetryHeld:
			return "Review", "Decide what happens to the task"
		}
		return "Retry", "Retry the task"
	}
	return "Review", "Open the task"
}

// Key is an item's identity across rooms: "<room>/<kind>/<id>", so two surfaces name the same item.
func (n Need) Key() string { return n.Room + "/" + n.Kind + "/" + n.ID }

// failedChecks are the reasons a check the factory waited on never settled: a person re-runs it.
func failedChecks() map[string]bool {
	return map[string]bool{
		"ci_wait_expired":      true,
		"release_age_red":      true,
		"verdict_stale":        true,
		"contract_invalid":     true,
		"contract_disputed":    true,
		"contract_too_large":   true,
		"contract_check_unset": true,
		"contract_modified":    true,
	}
}

// notRetried is what a person does about an escalation no retry answers, or "" for a reason a retry does:
// the parent of an approved split only waits for its expiry once the family's cap is spent, and a leaked
// key is revoked, never run again.
func notRetried(reason string) string {
	switch reason {
	case "budget-family":
		return "the parts that merged stay merged: open the rest of the work as a new issue, then close the room"
	case "secret_scan_red":
		return "a maintainer revokes the leaked key and closes the pull request; the factory does not retry"
	}
	return ""
}

// stamp is what every item carries whatever its clause: the room it belongs to, when its cause landed,
// and where it came from. A clause that knows its own time (an approval's) keeps it.
func stamp(n Need, in NeedsIn, src NeedSource) Need {
	n.Room, n.Source = in.Room, src
	if n.Type == "" {
		n.Type = NeedType(n.Kind)
	}
	if n.At.IsZero() {
		n.At = in.FactsAt
	}
	if n.URL == "" {
		n.URL = n.Action.URL
	}
	return n
}

// whyOf is a reason's prose, as the status line says it: the factory's own words, never an agent's, and
// the raw code for one the factory has no words for.
func whyOf(reason string) string {
	if s := reasonwords.Longs(reason)[reason]; s != "" {
		return s
	}
	if r := []rune(reason); len(r) > maxReason {
		return string(r[:maxReason]) + "…"
	}
	return reason
}

// clipWhat bounds a need's one line, as DescribeApproval bounds an approval's.
func clipWhat(s string) string {
	if r := []rune(s); len(r) > maxWhat {
		return string(r[:maxWhat]) + "…"
	}
	return s
}

// issueNumber is the issue the facts name, 0 when they name none.
func issueNumber(f *envelope.TaskFacts) int {
	if f.Issue == nil {
		return 0
	}
	return f.Issue.Number
}

// prNumber is the pull request the facts name, 0 when they name none.
func prNumber(f *envelope.TaskFacts) int {
	if f.PR == nil {
		return 0
	}
	return f.PR.Number
}

// number is a facts number as an item id, "" when the facts name none.
func number(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// issueURL is the facts' validated issue URL, built from the room's repository when the facts name the
// number without it. The room page is the last resort: a need never goes without a link.
func issueURL(in NeedsIn, f *envelope.TaskFacts) string {
	if u := urlOfIssue(f.Issue); u != "" {
		return u
	}
	if in.Repository != "" && issueNumber(f) > 0 {
		return fmt.Sprintf("https://github.com/%s/issues/%d", in.Repository, issueNumber(f))
	}
	return in.URL
}

// pullURL is the pull request's URL, as issueURL builds an issue's one.
func pullURL(in NeedsIn, f *envelope.TaskFacts) string {
	if u := urlOf(f.PR); u != "" {
		return u
	}
	if in.Repository != "" && prNumber(f) > 0 {
		return fmt.Sprintf("https://github.com/%s/pull/%d", in.Repository, prNumber(f))
	}
	return in.URL
}

// firstURL is the first non-empty of its arguments.
func firstURL(urls ...string) string {
	for _, u := range urls {
		if u != "" {
			return u
		}
	}
	return ""
}
