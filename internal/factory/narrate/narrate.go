// SPDX-License-Identifier: Apache-2.0

// Package narrate is the factory talking where people already are (Δ6): one issue or PR comment
// per event, posted by the factory App and never twice (R22), and the task's task_state messages
// in its room, once per clientSeq (ruling SK). A narration carries the factory's own words and
// ids only, never text a user wrote.
package narrate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/finding"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/narrate/notify"
	reasonwords "github.com/Smana/maku/internal/factory/reasons"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/github"
	"github.com/Smana/maku/internal/harness"
	summ "github.com/Smana/maku/internal/summary"
)

// MaxNarrated is status.narrated's maxItems in the Task CRD: Post trims the oldest keys past it.
const MaxNarrated = 512

// roomPrefix marks a room message's key in status.narrated: room/<clientSeq>/<key>.
const roomPrefix = "room/"

// Class is a narration event's notification class (Task G6); see the notify package.
type Class = notify.Class

// The three notification classes a narration event may carry.
const (
	ClassNeedsYou = notify.NeedsYou
	ClassChanged  = notify.Changed
	ClassDone     = notify.Done
)

// Event is one narration: its idempotency key, its notification class, and its markdown body.
type Event struct {
	Key   string
	Class Class
	Body  string
}

// commentPoster is the existing posting boundary; other factory intakes also satisfy it.
type commentPoster interface {
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	Comment(ctx context.Context, number int, body string) error
}

// commentEditor is a forge that can bring a comment up to date.
type commentEditor interface {
	EditComment(ctx context.Context, id int64, body string) error
}

// commenter is the full comment recovery contract narration can use.
type commenter interface {
	commentPoster
	AllComments(ctx context.Context, number int) ([]forge.Comment, error)
	CommentWithID(ctx context.Context, number int, body string) (int64, error)
	commentEditor
}

var _ commenter = (*forge.GitHub)(nil)

// Narrator posts as the factory App. Login is config.factoryLogin: a marker counts only in that
// login's comments, since anyone can comment on a public issue and would otherwise silence a
// narration by posting its marker first.
type Narrator struct {
	Forge commentPoster
	Login string
}

// Marker is the hidden line that makes a comment findable again (R22).
func Marker(scope, key string) string {
	return fmt.Sprintf("<!-- agent-factory scope=%s event=%s -->", scope, key)
}

// PostOnce posts e on issue or PR number unless one of its recent comments (the forge's last 50)
// by the factory already carries e's marker, as the factory last wrote it (Wrote). A merge has one monitor verdict: for one, any comment
// with a verdict on that merge counts, whatever its scope and value, so a live watch and a recovery
// never both post. An adopted hand-off posted before its key named the head is the old marker
// beside the record of that head, and counts too. A merge decision is written over the newest
// decision comment when decisionComment allows it, else it is a new comment.
func (n Narrator) PostOnce(ctx context.Context, number int, scope string, e Event) error {
	return n.PostSince(ctx, number, scope, e, time.Time{})
}

// PostSince is PostOnce counting only markers made after since: what happens again is said again.
func (n Narrator) PostSince(ctx context.Context, number int, scope string, e Event, since time.Time) error {
	if n.Login == "" {
		return errors.New("narrate: the factory's login is required to trust a marker")
	}
	marker := Marker(scope, e.Key)
	cs, err := n.Forge.RecentComments(ctx, number)
	if err != nil {
		return fmt.Errorf("narrate: %w", err)
	}
	find := marker
	// The control issue's copy has "monitor-<n> control verdict=" and keeps the exact match.
	if merge, _, ok := strings.Cut(e.Key, " verdict="); ok && strings.HasPrefix(merge, "monitor-") && !strings.Contains(merge, " ") {
		find = "event=" + merge + " verdict="
	}
	base, head, byHead := strings.Cut(e.Key, " head=")
	byHead = byHead && strings.HasPrefix(base, "human-")
	posted := func(cs []forge.Comment) bool {
		return slices.ContainsFunc(cs, func(c forge.Comment) bool {
			return (since.IsZero() || c.At.After(since)) && n.Wrote(ctx, c, func(body string) bool {
				return strings.Contains(body, find) ||
					byHead && slices.ContainsFunc(decision.Entries(body), func(d decision.Entry) bool {
						judged, _, _ := recordOf(d.Records[0])
						return d.Event == Marker(scope, base) && judged == head
					})
			})
		})
	}
	if posted(cs) {
		return nil
	}
	body := e.Body + "\n\n" + marker
	if held, folded := n.decisionComment(ctx, cs, body); held != nil {
		if done, err := n.updateDecision(ctx, number, held.ID, folded, posted); done || err != nil {
			return err
		}
	}
	if err := n.Forge.Comment(ctx, number, body); err != nil {
		return fmt.Errorf("narrate: %w", err)
	}
	return nil
}

// Post is PostOnce plus the task's own record, which spares the list call on a replay. The key is
// recorded only once the comment exists or is found; number 0 means nowhere to narrate (R28).
func (n Narrator) Post(ctx context.Context, t *v1alpha1.Task, number int, e Event) error {
	if number == 0 || slices.Contains(t.Status.Narrated, e.Key) {
		return nil
	}
	if err := n.PostOnce(ctx, number, t.Name, e); err != nil {
		return err
	}
	record(t, e.Key)
	return nil
}

// record appends key and trims the oldest keys past MaxNarrated. The list is a display record:
// a trimmed key can only cost a replay its shortcut, never a seq (roomSeq is the ledger).
func record(t *v1alpha1.Task, key string) {
	t.Status.Narrated = append(t.Status.Narrated, key)
	if over := len(t.Status.Narrated) - MaxNarrated; over > 0 {
		t.Status.Narrated = slices.Delete(t.Status.Narrated, 0, over)
	}
}

// Abandon records key as narrated without a post: the forge refused it for good (F-3), and a
// narration that fires again must not queue a post that can only be refused again.
func Abandon(t *v1alpha1.Task, key string) { record(t, key) }

// roomPoster is the broker's system API as narration uses it (rooms.Client).
type roomPoster interface {
	TaskState(ctx context.Context, room, text string, clientSeq int64) error
}

// Room posts text in the task's room as a task_state message, once per key. The broker keeps one
// message per clientSeq, so the seq is the ledger (ruling SK): a new key takes status.roomSeq + 1,
// and persist writes that to the Task's status before the post. After a restart the key is found
// with its seq, and the replay sends the same seq, which the broker answers without storing.
//
// A refusal keeps its type: errors.Is(err, rooms.ErrNoRoom) is a retry, and
// errors.Is(err, rooms.ErrNotPermitted) is expected until FR-1 enables the factory's
// systemPrincipals entry. Either way the seq stays taken, so the retry reuses it.
func Room(ctx context.Context, r roomPoster, t *v1alpha1.Task, key, text string, persist func(context.Context) error) error {
	switch {
	case t.Status.RoomRef == "":
		return fmt.Errorf("narrate: task %s has no room yet", t.Name)
	case persist == nil:
		return errors.New("narrate: a room message needs its seq persisted first")
	}
	seq, ok := roomSeq(t, key)
	if !ok {
		prevSeq, prevNarrated := t.Status.RoomSeq, slices.Clone(t.Status.Narrated)
		seq = t.Status.RoomSeq + 1
		t.Status.RoomSeq = seq
		record(t, roomPrefix+strconv.FormatInt(seq, 10)+"/"+key)
		if err := persist(ctx); err != nil {
			t.Status.RoomSeq, t.Status.Narrated = prevSeq, prevNarrated
			return fmt.Errorf("narrate: persist room seq %d: %w", seq, err)
		}
	}
	if err := r.TaskState(ctx, t.Status.RoomRef, text, seq); err != nil {
		return fmt.Errorf("narrate: task_state %d in room %s: %w", seq, t.Status.RoomRef, err)
	}
	return nil
}

// roomSeq finds the seq a room message key was given.
func roomSeq(t *v1alpha1.Task, key string) (int64, bool) {
	for _, k := range t.Status.Narrated {
		rest, ok := strings.CutPrefix(k, roomPrefix)
		if !ok {
			continue
		}
		n, k, ok := strings.Cut(rest, "/")
		if seq, err := strconv.ParseInt(n, 10, 64); ok && err == nil && k == key {
			return seq, true
		}
	}
	return 0, false
}

// Tokens is a token count as people read it: 300 k, 1.5 M.
func Tokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1f M", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%d k", n/1000)
	}
	return strconv.FormatInt(n, 10)
}

// Reasons lists the end, stop and refusal reasons narrate has prose for, sorted: the factory's
// closed reason codes, which fmetrics bounds the human path's reason label to (AM9).
func Reasons() []string { return reasonwords.Codes() }

// reasons reads the shared table for tests and metric vocabulary checks.
func reasons() map[string]string { return reasonwords.Longs(reasonwords.Codes()...) }

// Reason is r as prose; a reason without one is shown as it is.
func Reason(r string, policyBot ...bool) string { return reasonwords.For(r, policyBot...).Long }

// Started announces a run with what a human needs: its persona, id, branch, budget, where to watch
// it and how to stop it. roomsURL is config.roomsURL, which the config holds to https://<host>.
func Started(t *v1alpha1.Task, s runs.Spec, roomsURL string) Event {
	persona := s.Persona
	if persona == "" {
		persona = s.Role
	}
	budget := fmt.Sprintf("%s tokens, %d minutes", Tokens(s.MaxTokens), s.MaxMinutes)
	runMicro := s.MaxMicroUSD
	if runMicro == 0 && t != nil {
		runMicro = t.Spec.Budget.RunMicroUSD
	}
	if runMicro > 0 {
		budget = fmt.Sprintf("up to %s for this run, %d minutes", USD(runMicro), s.MaxMinutes)
	}
	body := fmt.Sprintf("Maku task `%s` started the %s's run `%s` on branch `%s`.\n\n"+
		"- Budget: %s\n"+
		"- Watch: %s/r/%s (sign-in required)\n"+
		"- Stop: apply the label `factory/stop`",
		t.Name, persona, s.RunID, s.Branch, budget,
		strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	return Event{Key: "run-" + s.RunID + "-started", Class: ClassChanged, Body: body}
}

// TaskCard announces the task's workflow, reason, path and ceiling once at triage, before the first
// run (WR3). cardText is rendered by roomview.WorkflowCardText(Markdown) by the caller so narrate
// keeps no dependency cycle on roomview.
func TaskCard(t *v1alpha1.Task, cardText string) Event {
	body := fmt.Sprintf("Maku task `%s`\n\n%s\n\nTo change it, a maintainer applies the label `workflow:<name>` before `factory/ready`.",
		t.Name, strings.TrimSpace(cardText))
	if strings.Contains(t.Spec.Text, ".github/workflows/") && t.Spec.Outcome != config.OutcomeReport && t.Spec.Outcome != config.OutcomeReview {
		body += "\n\nThis issue names `.github/workflows/`: no run can add or change a file under `.github/workflows/`, since GitHub refuses its push. " +
			"A maintainer commits the workflow; the run does the rest."
	}
	return Event{Key: "task-card", Class: ClassChanged, Body: body}
}

// ProposalReady narrates a finished triage on the task's issue: the proposal stays in the room
// (internal) until a maintainer publishes it (R38). factory/publish has the factory file the
// sanitised proposal as a new issue; starting that one is a second label (RunLore RA9).
//
// With starts, factory/publish also starts the fix (K6): the comment says so, and who pays.
func ProposalReady(t *v1alpha1.Task, roomsURL string, starts bool) Event {
	if starts {
		return Event{Key: "proposal", Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s`: the triager proposes a change. Read the "+
			"proposal in the room, %s/r/%s (sign-in required). If it is safe to publish, label this issue `factory/publish`: "+
			"the factory files the proposal as a new issue and the fix starts at once, charged to you. "+
			"Nothing else starts from this finding.",
			t.Name, strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)}
	}
	return Event{Key: "proposal", Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s`: the triager proposes a change. Read the "+
		"proposal in the room, %s/r/%s (sign-in required). If it is safe to publish, label this issue `factory/publish`: "+
		"the factory files the proposal as a new issue, which you read before you label it `factory/ready`. "+
		"Nothing else starts from this finding.",
		t.Name, strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)}
}

// ReviewPosted is the one comment a read-only review task posts on the pull request (phase F4).
// It carries the reviewer's verdict and commit, and sanitised summary on public tasks; it never
// pushes, merges, or opens a second run.
func ReviewPosted(t *v1alpha1.Task, v rooms.Verdict, roomsURL string) Event {
	head := fmt.Sprintf("Agent factory review (task `%s`): verdict **`%s`** on `%s`.\n\n",
		t.Name, v.Verdict, v.Commit)
	var body string
	switch {
	case t.Spec.DataClass != "public":
		body = fmt.Sprintf("_The review notes stay in the room (%s/r/%s, sign-in required): the task's data class is not public._",
			strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	case strings.TrimSpace(v.Text) == "":
		body = "_No defects reported._"
	default:
		body = summary(v.Text, maxBody-len(head))
	}
	return Event{Key: "review-posted", Class: ClassDone, Body: head + body}
}

// FindingsPosted is the one comment a report task posts on its issue (phase F5): the read-only
// findings, followed by the offer to file a change task with /factory fix.
func FindingsPosted(t *v1alpha1.Task, findings, roomsURL string) Event {
	const offer = "\n\nTo have this fixed, a maintainer comments `/factory fix`"
	head := fmt.Sprintf("Agent factory findings (task `%s`):\n\n", t.Name)
	var body string
	if t.Spec.DataClass != "public" {
		body = fmt.Sprintf("_The findings stay in the room (%s/r/%s, sign-in required): the task's data class is not public._",
			strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	} else {
		body = prose(findings, maxBody-len(head)-len(offer))
	}
	return Event{Key: "findings-posted", Class: ClassDone, Body: head + body + offer}
}

// FixFiled announces the change task filed by a maintainer's /factory fix on a completed report (phase F5).
func FixFiled(t *v1alpha1.Task, fixTask, by string) Event {
	return Event{Key: "fix-filed", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`: @%s commented `/factory fix`; filed change task `%s` on this issue with the findings.",
		t.Name, by, fixTask)}
}

// OutcomeConflict answers conflicting outcome labels applied alongside factory/ready (phase F6):
// the conflict is refused and the task runs as change.
func OutcomeConflict(number int, outcomes []string, at time.Time) Event {
	return Event{Key: fmt.Sprintf("outcome-conflict-%d", at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("Agent factory on #%d (`outcome_conflict`): conflicting outcome labels (%s); %s.",
			number, strings.Join(outcomes, ", "), Reason("outcome_conflict"))}
}

// PublishedStarted answers a factory/publish that filed the proposal and started its fix: the
// issue, the Task and the class it runs under. Its key is Published's, so a replay posts nothing new.
func PublishedStarted(issue int, by, task, class string) Event {
	return Event{Key: fmt.Sprintf("published-%d", issue), Class: ClassChanged,
		Body: fmt.Sprintf("Published as #%d by @%s. The fix started at once: agent factory task `%s`, class `%s`, charged to @%s.",
			issue, by, task, class, by)}
}

// Published answers a factory/publish that filed the proposal, or one whose proposal was already
// filed: the issue's number, and the next step.
func Published(_, issue int, by string) Event {
	return Event{Key: fmt.Sprintf("published-%d", issue), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Published as #%d by @%s. Read it, then label it `factory/ready` to start the fix.", issue, by)}
}

// publishReasons are the prose of a factory/publish refusal that differs from Reason's, which
// speaks of factory/ready.
var publishReasons = map[string]string{
	"unauthorised_labeller": "only a maintainer's factory/publish files a proposal",
}

// PublishRefused answers a factory/publish the poller will not act on, keyed by the label's time,
// so each label is answered once. Nothing was created.
func PublishRefused(n int, reason string, at time.Time) Event {
	why, ok := publishReasons[reason]
	if !ok {
		why = Reason(reason)
	}
	return Event{Key: fmt.Sprintf("publish-refused-%s-%d", reason, at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory did not publish #%d's proposal: %s.", n, why)}
}

// PublishRejected answers a factory/publish on an issue whose task was rejected at admission: no run
// ran, so there is no proposal, and the rejection's reason is what the maintainer needs.
func PublishRejected(n int, task, reason string, at time.Time) Event {
	return Event{Key: fmt.Sprintf("publish-refused-rejected-%s-%d", reason, at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory did not publish #%d's proposal: its task `%s` was not accepted, so no run made one: %s.",
			n, task, Reason(reason))}
}

// NeedsAuthor is the bounce (scoper design SC8, "The bounce, on the issue"): one comment naming the
// issue's author and the maintainers. A public task's question and first assumption are an agent's
// text, quoted as an inert code block (ruling TE); an internal task's stay in the room (C7).
func NeedsAuthor(t *v1alpha1.Task, question, assumption string, maintainers []string, roomsURL string) Event {
	var b strings.Builder
	who := "the issue's author"
	if a := t.Spec.IssueAuthor; a != "" {
		who = "@" + a
	}
	fmt.Fprintf(&b, "Agent factory task `%s` needs an answer from %s before it writes any code.", t.Name, who)
	if t.Spec.DataClass == "public" {
		b.WriteString(" The scoper's question, and the assumption it would make otherwise:\n\n")
		b.WriteString(summary(question+"\nAssumption: "+assumption, maxBody/2))
	} else {
		fmt.Fprintf(&b, " The scoper's question stays in [the room](%s/r/%s): the task's data class is not public.", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	}
	planned := ""
	if t.Spec.Outcome == config.OutcomePlanFirst {
		planned = ", and its plan waits for approval"
	}
	b.WriteString("\n\n**To answer**, edit this issue's title or body: the factory reads the issue as it was labelled, " +
		"never its comments. Then a maintainer re-applies `factory/ready`. **To proceed on the assumption**, a maintainer " +
		"comments `/factory retry`" + planned + ". Without either, the task stops when its escalation expires.")
	if len(maintainers) > 0 {
		b.WriteString("\n\n@" + strings.Join(maintainers, " @") + ": this task waits on its author.")
	}
	return Event{Key: fmt.Sprintf("needs-author-%d", len(t.Status.Runs)), Class: ClassNeedsYou, Body: b.String()}
}

// DependencyLost asks the maintainers what becomes of a task whose dependency (status.waitsFor) was dropped
// or cannot be found, or of a split that lost a part (reason child_dropped): go on without that issue, or drop
// the task. A second question about the same issue is posted again.
func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Event {
	w := t.Status.WaitsFor
	var at int64
	if t.Status.PhaseSince != nil {
		at = t.Status.PhaseSince.Unix()
	}
	said, lost, closed := summ.LostWords(w.Fact()), fmt.Sprintf("Agent factory task `%s` was waiting for it", t.Name), "this issue is"
	if w.Behind > 0 {
		closed = "their issues are"
	}
	if t.Status.Reason == "child_dropped" {
		lost, closed = fmt.Sprintf("It was a part of agent factory task `%s`", t.Name), "its open parts stop too, and their issues and this one are"
	}
	_, retry := summ.AskWords(t.Status.Reason, w.Fact())
	body := fmt.Sprintf("%s. %s%s.\n\n**To %s**, a maintainer comments `/factory retry`. "+
		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", strings.ToUpper(said[:1])+said[1:], lost, summ.BehindWords(w.Fact()),
		retry, summ.DropWords(w.Fact()), strings.TrimSuffix(roomsURL, "/"), t.Name, closed)
	if w.Why != v1alpha1.WaitMissing {
		body += fmt.Sprintf(" If %s is reopened, or closed as completed after all, the question goes away by itself.", summ.AwaitedWords(*w.Fact()))
	}
	body += " Without an answer, the task stops when its escalation expires."
	if len(maintainers) > 0 {
		body += "\n\n@" + strings.Join(maintainers, " @") + ": this task waits on a maintainer."
	}
	return Event{Key: fmt.Sprintf("dependency-lost-%d-%d", w.Fact().Issue, at), Class: ClassNeedsYou, Body: body}
}

// SplitProposed is the split's one comment on the parent issue (splitter design SL4): the plan, and
// how to approve it, run the task whole, or scope it again. A public task's why and each part's task
// are an agent's text, quoted as inert code blocks within the outbox's bound (ruling TE); an
// internal task's stay in the room (C7).
func SplitProposed(t *v1alpha1.Task, why string, parts, maintainers []string, roomsURL string) Event {
	room := fmt.Sprintf("%s/r/%s", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	head := fmt.Sprintf("Agent factory task `%s` proposes to split this issue into %d parts, each its own sub-issue and "+
		"pull request, opened one at a time: a part starts once the one before it has merged.", t.Name, len(parts))
	var tail strings.Builder
	s := t.Spec.Split
	fmt.Fprintf(&tail, "\n\n**To approve**, a maintainer comments `/factory split`: the approver is charged for every part, "+
		"each part runs at tier %s, and the parts together stay within %s. **To run it whole**, a maintainer comments "+
		"`/factory retry`. **To scope it again**, edit this issue and re-apply `factory/ready`. Without any of these, the task "+
		"stops when its escalation expires. The whole plan is in [the room](%s).", s.ChildTier, USD(s.FamilyMicroUSD), room)
	if len(maintainers) > 0 {
		tail.WriteString("\n\n@" + strings.Join(maintainers, " @") + ": this split waits on a maintainer.")
	}
	var b strings.Builder
	b.WriteString(head)
	if t.Spec.DataClass != "public" {
		b.WriteString(" Its parts stay in the room: the task's data class is not public.")
	} else {
		each := (maxBody - len(head) - tail.Len() - 32*(len(parts)+1)) / (len(parts) + 1)
		b.WriteString("\n\nWhy:\n\n" + summary(why, each))
		for i, p := range parts {
			fmt.Fprintf(&b, "\n\nPart %d:\n\n%s", i+1, summary(p, each))
		}
	}
	b.WriteString(tail.String())
	return Event{Key: fmt.Sprintf("split-proposed-%d", len(t.Status.Runs)), Class: ClassNeedsYou, Body: b.String()}
}

// PlanProposed is the plan gate's comment on the issue (phase F3): the bounded task, expected
// touches, acceptance checks, parts if it would split, and the three answers.
func PlanProposed(t *v1alpha1.Task, sc *envelope.Scope, sp *envelope.Split, roomsURL string) Event {
	room := fmt.Sprintf("%s/r/%s", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	var b strings.Builder
	fmt.Fprintf(&b, "Agent factory task `%s` proposed a plan and waits for approval before any code is written.", t.Name)
	if t.Spec.DataClass != "public" {
		fmt.Fprintf(&b, " The plan stays in [the room](%s): the task's data class is not public.", room)
	} else if sc != nil {
		b.WriteString("\n\n**Bounded task:**\n\n")
		b.WriteString(summary(sc.Task, maxBody/3))
		if sc.Question != "" {
			b.WriteString("\n\n**The scoper asked, and nobody answered:**\n\n" + summary(sc.Question, 500))
		}
		if len(sc.Assumptions) > 0 {
			b.WriteString("\n\n**It assumes:**\n")
			for _, a := range sc.Assumptions {
				fmt.Fprintf(&b, "- %s\n", prose(strings.Join(strings.Fields(a), " "), 300))
			}
		}
		if len(sc.Touches) > 0 {
			b.WriteString("\n\n**Expected files to touch:**\n")
			for _, p := range sc.Touches {
				fmt.Fprintf(&b, "- `%s`\n", strings.ReplaceAll(p, "`", ""))
			}
		}
		if len(sc.Acceptance) > 0 {
			b.WriteString("\n**Acceptance checks:**\n")
			for _, a := range sc.Acceptance {
				// The check stays in its code block; what it proves follows as inert prose, so a long
				// description wraps instead of scrolling inside the block.
				entry := summary(a.Check, 240)
				if p := strings.TrimSpace(a.Proves); p != "" {
					entry += "\n\nProves: " + prose(strings.Join(strings.Fields(p), " "), 240)
				}
				fmt.Fprintf(&b, "- %s\n", item(entry))
			}
		}
		if sp != nil && len(sp.Children) > 0 {
			fmt.Fprintf(&b, "\n**Proposed split (%d parts):**\n", len(sp.Children))
			for i, c := range sp.Children {
				fmt.Fprintf(&b, "- Part %d:\n\n  %s\n", i+1, item(summary(c.Task, 240)))
			}
		}
	}
	b.WriteString("\n\n**Answer on this issue** (the issue author or a maintainer):\n" +
		"- `/factory plan approve` — run this task as a pull request on the approved scope\n" +
		"- `/factory plan revise <comment>` — run the scoper once more with your note\n")
	if sp != nil && len(sp.Children) > 0 { // split is an answer only to a plan that proposes parts
		b.WriteString("- `/factory plan split` — approve the proposed split into parts\n")
	}
	fmt.Fprintf(&b, "\nRoom: [the room](%s).", room)
	// Plan commands held before this plan existed answer no plan: named, never applied to this one.
	var early []string
	for _, h := range t.Status.Held {
		switch {
		case h.Command == "skip-plan":
			early = append(early, fmt.Sprintf("`/factory plan skip` by @%s", h.Author))
		case strings.HasPrefix(h.Command, "plan-"):
			early = append(early, fmt.Sprintf("`/factory %s` by @%s", strings.Replace(h.Command, "-", " ", 1), h.Author))
		}
	}
	if len(early) > 0 {
		fmt.Fprintf(&b, "\n\n**Posted before this plan existed, not applied:** %s. A plan command answers the plan it was "+
			"posted on: answer this one above.", strings.Join(early, ", "))
	}
	return Event{Key: fmt.Sprintf("plan-proposed-%d", len(t.Status.Runs)), Class: ClassNeedsYou, Body: b.String()}
}

// PlanParked is the one needs-you notification posted when a plan waits past planGateHours.
func PlanParked(t *v1alpha1.Task, hours int, maintainers []string, roomsURL string) Event {
	room := fmt.Sprintf("%s/r/%s", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	var b strings.Builder
	fmt.Fprintf(&b, "Agent factory task `%s` is parked: the plan was not answered in %d hours; any of the three answers (`/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`) resumes it. Room: [the room](%s).",
		t.Name, hours, room)
	var mentions []string
	if t.Spec.IssueAuthor != "" {
		mentions = append(mentions, "@"+t.Spec.IssueAuthor)
	}
	for _, m := range maintainers {
		tag := "@" + m
		if !slices.Contains(mentions, tag) {
			mentions = append(mentions, tag)
		}
	}
	if len(mentions) > 0 {
		b.WriteString("\n\n" + strings.Join(mentions, " ") + ": this plan needs you.")
	}
	return Event{Key: fmt.Sprintf("plan-parked-%d", len(t.Status.Runs)), Class: ClassNeedsYou, Body: b.String()}
}

// PlanRevisionLimit narrates that a second /factory plan revise escalated the task to a maintainer.
func PlanRevisionLimit(t *v1alpha1.Task, actor string, maintainers []string, roomsURL string) Event {
	room := fmt.Sprintf("%s/r/%s", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	var b strings.Builder
	fmt.Fprintf(&b, "Agent factory task `%s`: @%s asked to revise the plan a second time, so a maintainer decides next (room: [the room](%s)). "+
		"**To plan again** with that note, a maintainer comments `/factory retry`: it gives one more plan, and one more revision. "+
		"**To start without a plan**, a maintainer comments `/factory plan skip`. Without either, the task stops when its escalation expires.",
		t.Name, actor, room)
	if len(maintainers) > 0 {
		b.WriteString("\n\n@" + strings.Join(maintainers, " @") + ": this plan waits on a maintainer.")
	}
	return Event{Key: fmt.Sprintf("plan-revision-limit-%d", len(t.Status.Runs)), Class: ClassNeedsYou, Body: b.String()}
}

// PlanSkipped says a maintainer started a plan-first task's work with no approved plan.
func PlanSkipped(t *v1alpha1.Task, actor string) Event {
	return Event{Key: fmt.Sprintf("plan-skipped-%d", t.Status.Retries), Class: ClassChanged, Body: fmt.Sprintf(
		"Agent factory task `%s`: the work is started without an approved plan, as @%s asked. A merge policy that requires a plan "+
			"will not merge its pull request by itself.", t.Name, actor)}
}

// Revising says a maintainer's review sent the task back for another run (Δ5), once per round.
func Revising(t *v1alpha1.Task, reviewer string) Event {
	return Event{Key: fmt.Sprintf("revise-%d", len(t.Status.Runs)), Class: ClassChanged,
		Body: fmt.Sprintf("Agent factory task `%s` is revising after @%s's review: the next run starts on the same branch, "+
			"with the review in its brief.", t.Name, reviewer)}
}

// Revision is what a revision a maintainer asked for pushed, as the factory read it from GitHub: never
// the agent's handoff nor the review, which are text a user or a model wrote.
type Revision struct {
	PR         int
	Repository string // owner/name, for the commit link
	From, Head string // the head the revision started on and the one it ended on; equal when it pushed nothing
	Files      []string
	FilesRead  bool     // false: GitHub would not list what changed between From and Head
	Dropped    []string // paths the task names that the revision took out of the pull request
}

// maxRevisedFiles is how many changed files a Revised comment lists before it counts the rest.
const maxRevisedFiles = 20

// Revised says how a revision a maintainer asked for ended (Δ5), once per run, on the pull request the
// maintainer reviewed: its new head and files, or that it pushed nothing, and, when it took a path the
// task names out of the pull request, that the scope changed and a maintainer must confirm it.
func Revised(t *v1alpha1.Task, rv Revision, roomsURL string) Event {
	room := fmt.Sprintf("%s/r/%s (sign-in required)", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	key := fmt.Sprintf("revised-%d", len(t.Status.Runs))
	if rv.Head == "" || rv.Head == rv.From {
		return Event{Key: key, Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s`: the revision ended without a new commit; read the room for why: %s. "+
			"#%d is back with the maintainer as it was.", t.Name, room, rv.PR)}
	}
	short := rv.Head[:min(len(rv.Head), 7)]
	var b strings.Builder
	fmt.Fprintf(&b, "Agent factory task `%s` revised #%d: the head is now [`%s`](https://github.com/%s/commit/%s)", t.Name, rv.PR, short,
		rv.Repository, rv.Head)
	switch {
	case !rv.FilesRead:
		b.WriteString("; the files it changed could not be listed, so check the diff against the task's scope.")
	default:
		shown := rv.Files[:min(len(rv.Files), maxRevisedFiles)]
		fmt.Fprintf(&b, ", changing %s", codeList(shown))
		if more := len(rv.Files) - len(shown); more > 0 {
			fmt.Fprintf(&b, " and %d more", more)
		}
		b.WriteString(".")
	}
	fmt.Fprintf(&b, " The run is in the room: %s.", room)
	if len(rv.Dropped) > 0 {
		fmt.Fprintf(&b, "\n\n**Scope changed:** the revision took %s out of the pull request, which the task names in its `## Files` "+
			"section or its acceptance check. A maintainer must confirm the scope change before merging, or request changes again.",
			codeList(rv.Dropped))
		return Event{Key: key, Class: ClassNeedsYou, Body: b.String()}
	}
	b.WriteString(" The reviewer is checking it, then the gate decides.")
	return Event{Key: key, Class: ClassChanged, Body: b.String()}
}

// codeList renders paths as code spans, comma-separated. A path is a filename an agent chose: a
// backtick or a line break in it would end the span, so they are replaced.
func codeList(paths []string) string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, "`"+strings.NewReplacer("`", "'", "\n", " ", "\r", " ").Replace(p)+"`")
	}
	return strings.Join(out, ", ")
}

// remindPrefix starts a reminder's key: remind-<runs>-<quiet spell start, unix seconds>.
const remindPrefix = "remind-"

// Reminder mentions the maintainers when the task's pull request has had no maintainer activity
// for 48 h (§6.3), once per quiet spell: quietSince is the spell's start, so a spell a maintainer
// broke and that began again earns its own reminder before any stale close. An approved pull
// request waits for a merge and is never closed, so its reminder says so.
func Reminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time, approved bool) Event {
	body := fmt.Sprintf("%s: the pull request of agent factory task `%s` has had no maintainer activity for 48 hours. "+
		"It closes itself after 14 days without any: a review, a comment here or on the pull request, or a push to its branch keeps it open.",
		mentions(maintainers), t.Name)
	if approved {
		body = fmt.Sprintf("%s: the pull request of agent factory task `%s` is approved and has waited 48 hours for a merge. "+
			"The factory never closes an approved pull request.", mentions(maintainers), t.Name)
	}
	return Event{Key: fmt.Sprintf("%s%d-%d", remindPrefix, len(t.Status.Runs), quietSince.Unix()), Class: ClassNeedsYou, Body: body}
}

// Audit asks a maintainer about a merge policy would have made on its own (correctness signals CS4):
// one in every. approve is whether their approval lets the merger merge it.
func Audit(t *v1alpha1.Task, policy string, every int, approve bool) Event {
	how := "approve this pull request (a GitHub review by a maintainer), and the merger merges it"
	if n := t.Status.PullRequest.Number; !approve {
		how = summ.MergeHow(t.Spec.Repository, n, false)
	}
	return Event{Key: fmt.Sprintf("human-audit_sample-%d", len(t.Status.Runs)), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Policy `%s` would have merged this. Maku asks you about one in %s: merge it unchanged if you agree.\n\n"+
			"To merge: %s. Changing it first, or closing it, records a wrong call. It stays open until you answer; meanwhile `%s` "+
			"merges at most %d more without you.", policy, cardinal(every), how, policy, every-1)}
}

// AuditReminder is Reminder for a pull request the audit asks about: it waits for its answer, and is
// never closed without one. moved is whether its head is not the one the gate decided: no approval merges it.
func AuditReminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time, moved bool) Event {
	e := Reminder(t, maintainers, quietSince, false)
	e.Body = fmt.Sprintf("%s: Maku still waits for your answer on #%d. Merge it unchanged if you agree; change it or close it if you do not. "+
		"Its policy merges only a few more before it waits too. The factory never closes this pull request.",
		mentions(maintainers), t.Status.PullRequest.Number)
	if moved {
		e.Body += " " + mergeItYourself
	}
	return e
}

// AuditPendingReminder is Reminder for a pull request that waits behind policy's question on another one,
// pull request question when its number is known. returns is whether Maku decides it again after the answer.
func AuditPendingReminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time, policy string, question int, returns bool) Event {
	n := t.Status.PullRequest.Number
	on := fmt.Sprintf("an open pull request labelled `factory/audit:%s`", policy)
	if question > 0 {
		on = fmt.Sprintf("#%d", question)
	}
	then := fmt.Sprintf("#%d is yours to merge or close", n)
	if returns {
		then = fmt.Sprintf("After that, Maku decides #%d again", n)
	}
	e := Reminder(t, maintainers, quietSince, false)
	e.Body = fmt.Sprintf("%s: #%d waits because its policy waits for your answer on %s. Answer that one: merge it unchanged if you agree; "+
		"change it or close it if you do not. %s. The factory never closes #%d while it waits.", mentions(maintainers), n, on, then, n)
	return e
}

// AuditMoved puts the audit's question again at head, a new head of the same change. Its key is the
// hand-off's own at that head: one question a head, whoever asks it.
func AuditMoved(t *v1alpha1.Task, head string) Event {
	return Event{Key: fmt.Sprintf("human-audit_sample-%d", len(t.Status.Runs)), Class: ClassNeedsYou,
		Body: fmt.Sprintf("This pull request moved to `%.7s` with the change Maku asked you about, so the question stands for this commit: "+
			"merge it unchanged if you agree. "+mergeItYourself, head)}.AtHead(t, head)
}

// mergeItYourself is said at a head no run reported and the gate did not decide, which it hands off again
// whoever approves it.
const mergeItYourself = "Merge it yourself: an approval does not merge this commit."

// parked is how long t's pull request, handed off for reason, stays open without a maintainer. Maku closes
// only its own for age: an adopted one is its author's.
func parked(t *v1alpha1.Task, reason string) string {
	if reason == "audit_pending" || t.Spec.Source.Kind == "adopt" {
		return " It stays open meanwhile: Maku never closes it."
	}
	return " Without maintainer activity, it stays parked and closes after 14 days, unless Maku asked you about it."
}

func mentions(logins []string) string {
	at := make([]string, 0, len(logins))
	for _, l := range logins {
		at = append(at, "@"+l)
	}
	return strings.Join(at, " ")
}

func cardinal(n int) string {
	words := []string{2: "two", 3: "three", 4: "four", 5: "five", 6: "six", 7: "seven", 8: "eight", 9: "nine", 10: "ten"}
	if n >= 2 && n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

// RemindedSince is the latest quiet-spell start a reminder of the task's current stay was keyed
// on, posted or still in the outbox. The reconciler never lets a spell start before it: a
// maintainer comment that later leaves GitHub's read window must not restart an older spell.
func RemindedSince(t *v1alpha1.Task) (time.Time, bool) {
	prefix := fmt.Sprintf("%s%d-", remindPrefix, len(t.Status.Runs))
	keys := slices.Clone(t.Status.Narrated)
	for _, o := range t.Status.Outbox {
		keys = append(keys, o.Key)
	}
	var latest int64
	found := false
	for _, k := range keys {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		if u, err := strconv.ParseInt(rest, 10, 64); err == nil && (!found || u > latest) {
			latest, found = u, true
		}
	}
	return time.Unix(latest, 0), found
}

// Retrying says a maintainer's /factory retry sent an escalated task back for a fresh run, once
// per retry. after is the reason it had escalated: a retry never gives review rounds back (T5),
// so after the rounds ran out it says what the retry buys. A task that waited for an issue,
// or asked about one (status.waitsFor), starts without it and every other issue it names, and a split goes on
// without a lost part.
func Retrying(t *v1alpha1.Task, by, after string) Event {
	body := fmt.Sprintf("Agent factory task `%s` is retrying, as @%s asked.", t.Name, by)
	if after == "review_rounds_exhausted" || after == "no_verdict" {
		body += " Its review rounds stay spent: the retry buys one more revision and one more review, and a further " +
			"`changes` verdict, or a review without a verdict, escalates it again."
	}
	switch w := t.Status.WaitsFor; {
	case w == nil:
	case after == "waiting_dependency", after == "dependency_dropped":
		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for %s, as @%s asked.", t.Name, summ.AnywayWords(*w.Fact()), by)
	case after == "child_dropped":
		body = fmt.Sprintf("Agent factory task `%s` goes on without #%d, as @%s asked.", t.Name, w.Issue, by)
	}
	return Event{Key: fmt.Sprintf("retry-%d", t.Status.Retries), Class: ClassChanged, Body: body}
}

// TaskCapHolds answers a /factory retry of a task escalated at its cap (F-4): Queued would only
// escalate it again, so the retry is not taken. Keyed by the command: each is answered once.
func TaskCapHolds(t *v1alpha1.Task, command int64) Event {
	return Event{Key: fmt.Sprintf("retry-refused-%d", command), Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s` was not retried: %s, "+
		"and the task's cap is part of its spec: raise it on a new task.", t.Name, Reason("budget-task"))}
}

// Resuming says the factory resumes a run its sandbox lost, on its own, n of limit (disruption
// design §4). A reviewer's new run uses no review round.
func Resuming(t *v1alpha1.Task, runID, role string, n, limit int) Event {
	body := fmt.Sprintf("Agent factory task `%s`: run `%s` stopped because %s; resuming automatically (%d/%d).",
		t.Name, runID, Reason("pod_lost"), n, limit)
	if role == "reviewer" {
		body += " The new review run uses no review round."
	}
	return Event{Key: fmt.Sprintf("resume-%d", n), Class: ClassChanged, Body: body}
}

// SandboxRetry says run runID ended before it started, the sandbox's nodes unavailable, and the task
// runs it again once on its own.
func SandboxRetry(t *v1alpha1.Task, runID string) Event {
	body := fmt.Sprintf("Agent factory task `%s`: run `%s` never started because %s; starting it again automatically, once.",
		t.Name, runID, Reason(runs.ReasonSandboxUnavailable))
	return Event{Key: "sandbox-retry", Class: ClassChanged, Body: body}
}

// ModelHeld says the model provider refused run runID and the task waits and runs again on its own, n
// of limit (#450). The refusal is a platform condition, not the agent's error: the reason names it.
func ModelHeld(t *v1alpha1.Task, runID, reason string, delay time.Duration, n, limit int) Event {
	body := fmt.Sprintf("Agent factory task `%s`: run `%s` stopped because %s. This is a platform condition, not the agent's error: "+
		"the task is held and runs again in %s (%d/%d); it escalates after %d refusals in a row.",
		t.Name, runID, Reason(reason), delay.Round(time.Minute), n, limit, limit)
	return Event{Key: fmt.Sprintf("model-held-%d", n), Class: ClassChanged, Body: body}
}

// safePath is a contract file the narration may name: the tester wrote the trailer, so anything
// but a plain path is withheld (a narration carries the factory's own words and ids only).
var safePath = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)

// ContractReady says the tester left a contract (test-first tester F3-R5): how many tests, and the
// files that hold them, at most five, each a plain path.
func ContractReady(t *v1alpha1.Task, c *v1alpha1.ContractStatus) Event {
	var files []string
	for _, f := range c.Files {
		switch {
		case len(files) == 5:
		case safePath.MatchString(f):
			files = append(files, "`"+f+"`")
		default:
			files = append(files, "⟦a path withheld⟧")
		}
	}
	more := ""
	if len(c.Files) > len(files) {
		more = fmt.Sprintf(" and %d more", len(c.Files)-len(files))
	}
	return Event{Key: "contract", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`. The tester wrote a contract of %d tests: %s%s. "+
		"The implementer works to it, and the pull request may not change it.", t.Name, len(c.IDs), strings.Join(files, ", "), more)}
}

// NoContract says the tester left none, by its end's category only, and that the implementer
// works without one (TO3).
func NoContract(t *v1alpha1.Task, end string) Event {
	return Event{Key: "contract", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`. The tester left no contract (%s): the implementer works without one.", t.Name, oneWord(end))}
}

var oneWordRE = regexp.MustCompile(`^[a-z_]{1,40}$`)

// oneWord is an end's category when it is the word it should be, "unreported" otherwise.
func oneWord(s string) string {
	if oneWordRE.MatchString(s) {
		return s
	}
	return "unreported"
}

// PROpened announces the task's pull request.
func PROpened(t *v1alpha1.Task, number int, url, runID string) Event {
	return Event{Key: "pr-opened", Class: ClassChanged, Body: fmt.Sprintf("Run `%s` of task `%s` opened #%d: %s", runID, t.Name, number, url)}
}

// DocsLink is where every decision message sends a reader for the words it uses (correctness
// signals, guidance surface 6).
const DocsLink = "[How merge policies decide](https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked)"

// signalLine is the one line a decision message carries: what checked the meaning, or that nothing
// did, and where the words are explained.
func signalLine(s meaning.Sentence) string { return "\n\n" + s.SignalLine() + " " + DocsLink }

// Armed announces the merge the gate issued on the decision (§5.1), naming the policy the diff
// matched rather than the task's predicted class, and what checked the meaning (s).
func Armed(t *v1alpha1.Task, s meaning.Sentence, matched ...string) Event {
	policy := cmp.Or(append(matched, t.Spec.PredictedClass)[0], t.Spec.PredictedClass)
	return Event{Key: "armed-" + fmt.Sprint(len(t.Status.Runs)), Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`: Merged automatically by policy `%s`, "+
		"at the decided head: GitHub re-checks that head at merge time and refuses a moved one. main's CI is watched after the merge.", t.Name, policy) + signalLine(s)}
}

// WouldArm is the shadow gate's record (R32): the same decision as Armed, without arming. Its key
// carries the judged head (v2 D2). Optional progress is agreed, minimum: a merge unchanged by a
// maintainer earns the next agreed decision toward promotion. s says what checked the meaning.
func WouldArm(t *v1alpha1.Task, s meaning.Sentence, class, head string, paused, capped bool, progress ...int) Event {
	body := fmt.Sprintf("Agent factory task `%s`: Policy `%s` would have merged this. It is in shadow here. Merge it unchanged if you agree", t.Name, class)
	if len(progress) == 2 && progress[0] > 0 && progress[1] > 0 {
		body += fmt.Sprintf(": that makes %d of %d agreed decisions toward going live.", progress[0], progress[1])
	} else {
		body += "."
	}
	body += signalLine(s)
	return Event{Key: fmt.Sprintf("would-arm-%d head=%s paused=%t capped=%t", len(t.Status.Runs), head, paused, capped), Class: ClassNeedsYou, Body: body}
}

// WouldArmAdopted is WouldArm for an adopted pull request (R46): the same key, so the same marker
// the shadow tally reads, and no claim of a verdict, since no agent reviewed Renovate's change. It
// names a file fence, sizes and a release age only when the class declares them, and the added-entry
// shape by what it checks rather than as a semver bump.
func WouldArmAdopted(t *v1alpha1.Task, cl config.Class, s meaning.Sentence, class, head string, paused, capped bool, progress ...int) Event {
	e := WouldArm(t, s, class, head, paused, capped, progress...)
	what := "the diff a semver bump"
	if cl.DiffShape == "added-entry" {
		// What the shape checks, not a bump: one added entry, additions only to the companions, and the label.
		what = "the diff one added entry with only appended lines in the class's companion files"
		if cl.RequiredLabel != "" {
			what += ", its required label applied by a login the class adopts"
		}
	} else if len(cl.AllowedFiles) > 0 || len(cl.ProtectedFiles) > 0 || cl.ModifyOnly || cl.MaxPatchFiles > 0 || cl.MaxModifiedLines > 0 {
		what += " within the class's files and sizes"
	}
	age := ""
	if cl.ReleaseAgeCheck != "" {
		age = ", released long enough ago for the class's release-age check"
	}
	e.Body = fmt.Sprintf("Agent factory: would auto-merge: `%s`, checks green, %s%s. The class is in shadow: nothing is merged by the factory.",
		class, what, age) + signalLine(s)
	return e
}

// ChangesRequested is WaitingForHuman for an agent's pull request on a repository with approveToMerge: the
// reviewer's approval lifts the request, and the merger merges on it.
func ChangesRequested(t *v1alpha1.Task) Event {
	return waitingForHuman(t, "changes_requested", "the agent revises after a Request changes review; to merge it as it stands, "+
		"the reviewer who asked for changes approves the current head again, and the merger merges it")
}

// WaitingForHuman says the gate stopped deciding and a maintainer's review is what remains.
func WaitingForHuman(t *v1alpha1.Task, reason string, policyBot ...bool) Event {
	number := 0
	if pr := t.Status.PullRequest; pr != nil {
		number = pr.Number
	}
	return waitingForHuman(t, reason, howAMaintainerMerges(t, reason, number), policyBot...)
}

func waitingForHuman(t *v1alpha1.Task, reason, how string, policyBot ...bool) Event {
	body := fmt.Sprintf("Agent factory task `%s` waits for a maintainer's review: %s.", t.Name, Reason(reason, policyBot...))
	if pr := t.Status.PullRequest; pr != nil && pr.Number > 0 {
		body += "\n\nTo merge: " + how + "." + parked(t, reason)
		if reason == "proof_red" || reason == "proof_unreadable" { // the two a new head brings back
			body += " Maku decides again on a new commit, such as a Renovate rebase (3 times at most); re-running the job on this commit is not enough."
		}
	}
	e := Event{Key: "human-" + reason + "-" + fmt.Sprint(len(t.Status.Runs)), Class: ClassNeedsYou, Body: body}
	if pr := t.Status.PullRequest; pr != nil {
		e = e.AtHead(t, pr.HeadSHA)
	}
	return e
}

// AtHead names head in the key of an adopted task's hand-off, and of any task's audit, and leaves every
// other event alone. An adopted task has no run to tell its hand-offs apart and returns to the gate on a
// new head, and an audit is asked again at each head of the same change: without it the next hand-off and
// its decision record would read as already posted.
func (e Event) AtHead(t *v1alpha1.Task, head string) Event {
	if head != "" && (t.Spec.Source.Kind == "adopt" && strings.HasPrefix(e.Key, "human-") || strings.HasPrefix(e.Key, "human-audit_sample-")) {
		base, _, _ := strings.Cut(e.Key, " head=")
		e.Key = base + " head=" + head
	}
	return e
}

// howAMaintainerMerges is how a by-hand hand-off's pull request is merged, in the room's own words.
// A hand-off whose next step names this merge itself keeps summary.Waiting's sentence verbatim
// (human_commit_in_pr: only a repository admin can take a commit the factory cannot vouch for, and the
// sentence says why before how; head_unreported: no approval merges it until the room reports the head), so the comment a maintainer reads on GitHub and the room's NEXT box
// cannot say two things (CD21, fast-follow 1). The other by-hand reasons keep the ruleset's bypass
// sentence, which no approval returns (#51).
func howAMaintainerMerges(t *v1alpha1.Task, reason string, n int) string {
	if reason == "changes_requested" { // the ruleset's bypass is no way around a request for changes
		return reasonwords.For(reason).Next
	}
	if reason == "human_commit_in_pr" || reason == "head_unreported" {
		if _, next := summ.Waiting(&envelope.TaskFacts{Phase: v1alpha1.PhaseAwaitingHuman, Reason: reason}); next != "" {
			return next
		}
	}
	return summ.MergeHowAfter(reason, t.Spec.Repository, n, false)
}

// WaitingForApproval is WaitingForHuman on a repository with approveToMerge (human path AM3): the
// one action is a review, and the merger does the merge. The by-hand reasons keep WaitingForHuman.
func WaitingForApproval(t *v1alpha1.Task, reason string) Event {
	why := summ.ApprovalReason(reason) // no one merges by hand here: the room's reason says the same
	if why == "" {
		why = Reason(reason)
	}
	body := fmt.Sprintf("Agent factory task `%s` waits for a maintainer's review: %s.", t.Name, why)
	if pr := t.Status.PullRequest; pr != nil && pr.Number > 0 {
		body += "\n\nTo merge: approve this pull request (a GitHub review by a maintainer). The merger merges the approved head two to three minutes after the approval, or says why not." + parked(t, reason)
	}
	return Event{Key: "human-" + reason + "-" + fmt.Sprint(len(t.Status.Runs)), Class: ClassNeedsYou, Body: body}
}

// ArmedByApproval is Armed for a merge a maintainer's approval decided (AM1).
func ArmedByApproval(t *v1alpha1.Task, login string, policyBot ...bool) Event {
	checked := "CI is green"
	if len(policyBot) > 0 && policyBot[0] {
		checked += ", policy-bot passed"
	}
	return Event{Key: "armed-" + fmt.Sprint(len(t.Status.Runs)), Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`: %s and @%s approved this head, so it is merged now, at the approved head: GitHub re-checks that head at merge time and refuses "+
		"a moved one. It counts as a human merge: no automatic revert, the monitor watches it.", t.Name, checked, login)}
}

// ApprovalReused narrates a deterministic approval reuse before the merge pass: names the
// approver, the original and descendant heads, the escaped paths changed in A..B, and how to
// veto it.
func ApprovalReused(t *v1alpha1.Task, login, fromHead, toHead, rule string, paths []string) Event {
	from, to := fromHead[:min(len(fromHead), 12)], toHead[:min(len(toHead), 12)]
	why := "inside the files approved"
	if rule == "ci_fix" {
		why = "matching the repository's CI-fix paths"
	}
	changed := "no files"
	if len(paths) > 0 {
		changed = "only " + codeList(paths)
	}
	body := fmt.Sprintf("Agent factory task `%s`: @%s's approval of `%s` carried to `%s`: the push changed %s, %s. Request changes to stop it.",
		t.Name, login, from, to, changed, why)
	return Event{Key: "approval-reuse-" + to, Class: ClassChanged, Body: body}
}

// ApprovalShown says a maintainer's review approved the pull request, with merge.approveToMerge off
// where no approval merges: login approved commit, or why it is stale (stale, an
// envelope.Approval* cause; "" while current). The
// hand-off's reason stands, with its own words and next step: the room's NEXT box's (summary.Waiting
// reads the same facts), so GitHub and the room say one thing (CD21). The merge instructions go with a
// current approval only: a stale one asks for a review of the new commits first. Its key is the
// review's id, so each approval is said once, and once more stale.
func ApprovalShown(t *v1alpha1.Task, review int64, login, commit, stale string) Event {
	key := fmt.Sprintf("approval-%d", review)
	if stale != "" {
		key = fmt.Sprintf("approval-stale-%d", review)
	}
	f := envelope.TaskFacts{Phase: v1alpha1.PhaseAwaitingHuman, Reason: t.Status.Reason}
	n := 0
	if pr := t.Status.PullRequest; pr != nil {
		n = pr.Number
		f.PR = &envelope.PRFact{Number: pr.Number, URL: pr.URL, ApprovedBy: login, ApprovedCommit: commit, ApprovalStale: stale}
		if pr.HeadSHA != "" && envelope.ValidCommit(pr.HeadSHA) {
			f.PR.Head = pr.HeadSHA
		}
	}
	why, next := summ.Waiting(&f)
	body := fmt.Sprintf("Agent factory task `%s`: %s. It waits for a maintainer: %s.", t.Name, next, why)
	if n > 0 && stale == "" {
		body += "\n\nTo merge: " + howAMaintainerMerges(t, t.Status.Reason, n) + "."
	}
	return Event{Key: key, Class: ClassNeedsYou, Body: body}
}

// WaitExpired says the wait in AwaitingCI outlasted its bound (#182), naming the checks that have not
// reported as completed, or what the wait was on, reason, when it was on no check; waited is the
// caller's measure, on its own clock. Nothing was merged.
func WaitExpired(t *v1alpha1.Task, waited time.Duration, missing []string, reason string) Event {
	var head string
	if pr := t.Status.PullRequest; pr != nil {
		head = pr.HeadSHA
	}
	on := " for checks that had not reported as completed: " + strings.Join(missing, ", ")
	switch {
	case len(missing) > 0:
	case reason == "policy_unavailable":
		on = ": the repository's merge policy file could not be read"
	default:
		on = ": " + Reason(reason)
	}
	return Event{Key: "ci-wait-expired-" + head, Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s` waited %s%s. "+
		"Nothing was merged; a maintainer decides.", t.Name, waited.Round(time.Minute), on)}
}

// BackToGate says a transient hand-off returned to the merge gate (N1), and why. n is the task's
// count of returns, so each one is posted once.
func BackToGate(t *v1alpha1.Task, reason string, n int32, policyBot ...bool) Event {
	return Event{Key: fmt.Sprintf("gate-%s-%d", reason, n), Class: ClassChanged,
		Body: fmt.Sprintf("Agent factory task `%s` goes back to the merge gate: %s.", t.Name, Reason(reason, policyBot...))}
}

// Held says the task's room is held — a person drives it, or another run is live in it — so its
// next run waits (N3). Its key is the wait's:
// the task's run count and retries, so a hold that changes shape — the other run ends and a
// person keeps the driver — is said once, and the next wait for a run says it again.
func Held(t *v1alpha1.Task, reason, roomsURL string) Event {
	class := ClassChanged
	if reason == "waiting_human_driver" {
		class = ClassNeedsYou
	}
	return Event{Key: fmt.Sprintf("hold-%d-%d", len(t.Status.Runs), t.Status.Retries), Class: class,
		Body: fmt.Sprintf("Agent factory task `%s` waits: %s. Its next run starts once the room is free: %s/r/%s (sign-in required).",
			t.Name, Reason(reason), strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)}
}

// CIFixing says why the next run starts: CI is red on the head, naming each check and its
// conclusion ("name: state"). Once per fix run, as Revising is once per round: the key counts
// every repair of the task, n the allowance, which an escalation step renews (R33).
func CIFixing(t *v1alpha1.Task, pr int, head string, checks []string, n, limit int) Event {
	return Event{Key: fmt.Sprintf("ci-fixing-%d", t.Status.FixRuns), Class: ClassChanged,
		Body: fmt.Sprintf("Agent factory task `%s`: CI is red on #%d at `%s` (%s); a run starts to fix it (%d/%d).",
			t.Name, pr, head, strings.Join(checks, ", "), n, limit)}
}

// Rebasing says the pull request conflicts with main and a run starts to rebase it (developer
// review gap 7), as a CI fix run does.
func Rebasing(t *v1alpha1.Task, pr int, head string, n, limit int) Event {
	return Event{Key: fmt.Sprintf("rebasing-%d", t.Status.FixRuns), Class: ClassChanged,
		Body: fmt.Sprintf("Maku task `%s`: #%d conflicts with main at `%s`; a run starts to rebase it (%d/%d).",
			t.Name, pr, head, n, limit)}
}

// CIExhausted says the CI fix runs are spent and the named checks are still failing (§6.3).
func CIExhausted(t *v1alpha1.Task, names []string) Event {
	return Event{Key: fmt.Sprintf("ci-exhausted-%d", t.Status.FixRuns), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Agent factory task `%s` used its %d CI fix runs; still failing: %s.", t.Name, t.Status.FixRuns, strings.Join(names, ", "))}
}

// onApproval reports whether a maintainer's approval, not a policy, decided the merge of t's pull
// request (AM1).
func onApproval(t *v1alpha1.Task) bool {
	return t.Status.PullRequest != nil && t.Status.PullRequest.MergedHow == "approved"
}

// mergedPolicy is the policy whose breaker counts the merge of t's pull request: the one its diff
// matched, else the class triage predicted. No policy is recorded when the two are the same, when a
// maintainer's approval decided the merge, and on a Task older than the record. After an approval, ""
// says that no breaker counts it: the last decision named no policy, or triage predicted `review` or
// `skill`, which no policy may be named.
func mergedPolicy(t *v1alpha1.Task) string {
	if pr := t.Status.PullRequest; pr != nil && pr.Policy != "" {
		switch {
		case pr.Policy != v1alpha1.PolicyNone:
			return pr.Policy
		case !pr.AutoMerged: // the factory's own merge counts, even when the write that named its policy was lost
			return ""
		}
	}
	if class := t.Spec.PredictedClass; !onApproval(t) || (class != "review" && class != "skill") {
		return class
	}
	return ""
}

// mergedUnder is what a comment says, in parentheses, of how t's pull request merged.
func mergedUnder(t *v1alpha1.Task) string {
	policy := mergedPolicy(t)
	switch {
	case !onApproval(t):
		return fmt.Sprintf("`%s`", policy)
	case policy == "":
		return "merged on a maintainer's approval"
	}
	return fmt.Sprintf("merged on a maintainer's approval, counted under `%s`", policy)
}

// RevertOpened announces the merger-authored revert of a pull request the merger merged (§6.4). A
// drill's says the breaker does not count it (AM6), and an approved merge's what the breaker counts.
func RevertOpened(t *v1alpha1.Task, number int, why string, drill bool) Event {
	policy := mergedPolicy(t)
	var then string
	switch {
	case drill && onApproval(t):
		then = "It merged on a maintainer's approval. It carries `factory/drill`, so the revert is a drill: no policy's breaker counts it."
	case drill: // AM6
		then = "The pull request carries `factory/drill`, so the revert is a drill: the policy's breaker does not count it."
	case onApproval(t) && policy == "":
		then = "It merged on a maintainer's approval, so no policy's breaker counts the revert."
	case onApproval(t):
		then = fmt.Sprintf("It merged on a maintainer's approval, and the revert counts toward the breaker of policy `%s`.", policy)
	default:
		then = fmt.Sprintf("The revert counts toward the breaker of policy `%s`.", policy)
	}
	return Event{Key: "revert", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s` opened #%d to revert this pull request: %s. %s",
		t.Name, number, Reason(why), then)}
}

// ClassDrill goes to the control issue in ClassDemoted's place for a drill revert: the breaker does
// not count it (AM6).
func ClassDrill(t *v1alpha1.Task) Event {
	merge, then := fmt.Sprintf("an auto-merge of `%s`", mergedPolicy(t)), "the policy's breaker does not count the revert"
	if onApproval(t) {
		merge, then = "a merge on a maintainer's approval", "no policy's breaker counts the revert"
	}
	return Event{Key: "drill-" + t.Name, Class: ClassChanged, Body: fmt.Sprintf("Agent factory: %s was reverted as a drill "+
		"(task `%s`, #%d). The pull request carries `factory/drill`, so %s.", merge, t.Name, t.Status.PullRequest.Number, then)}
}

// ClassDemoted goes to the control issue (Task 8.1a): a revert counts toward its class's breaker
// (R41). The revert of an approved merge no breaker counts says that instead.
func ClassDemoted(t *v1alpha1.Task, window, maxReverts int) Event {
	policy := mergedPolicy(t)
	merge, breaker := fmt.Sprintf("an auto-merge of `%s`", policy), "the policy's breaker"
	if onApproval(t) {
		merge, breaker = "a merge on a maintainer's approval", fmt.Sprintf("the breaker of policy `%s`", policy)
	}
	then := fmt.Sprintf("It counts toward %s: `%s` goes to human review while %d or more of its last %d merges are reverts, "+
		"and maintainers' merges under the policy count toward that window.", breaker, policy, maxReverts, window)
	if policy == "" {
		then = "No policy's breaker counts it."
	}
	return Event{Key: "demoted-" + t.Name, Class: ClassChanged, Body: fmt.Sprintf("Agent factory: %s was reverted (task `%s`, #%d). %s",
		merge, t.Name, t.Status.PullRequest.Number, then)}
}

// RevertStalled announces the disarm of a revert that did not go green. Its key starts with
// revert-end-, which ends the reconciler's revert watch.
func RevertStalled(t *v1alpha1.Task, number int) Event {
	return Event{Key: "revert-end-stalled", Class: ClassNeedsYou, Body: fmt.Sprintf("The revert #%d of agent factory task `%s` did not go green "+
		"in time, so its auto-merge is off: a maintainer merges or closes it.", number, t.Name)}
}

// MonitorVerdict is the post-merge monitor's reading of pull request n (MC7), with the signals it
// read. control gives the copy on the control issue its own key (M2).
func MonitorVerdict(t *v1alpha1.Task, n int, verdict string, why []string, control, demotes bool) Event {
	tail := "breaker.maxFollowUps is 0: this regression is recorded but not counted toward the breaker; nothing is reverted."
	switch {
	case mergedPolicy(t) == "":
		tail = "No policy's breaker counts it; nothing is reverted."
	case demotes:
		tail = "It counts toward the policy's breaker (breaker.maxFollowUps); nothing is reverted."
	}
	// The wire value healthy reads quiet: the window ended with nothing loud, which is not "right".
	word := verdict
	if verdict == "healthy" {
		word = "quiet"
	}
	if verdict != "regression" {
		tail = ""
	}
	return monitorVerdict(t, n, verdict, word, why, control, tail)
}

// monitorVerdict is the verdict's comment: headed word, keyed by verdict, with tail under the
// signals when there is one.
func monitorVerdict(t *v1alpha1.Task, n int, verdict, word string, why []string, control bool, tail string) Event {
	key := fmt.Sprintf("monitor-%d verdict=%s", n, verdict)
	if control {
		key = fmt.Sprintf("monitor-%d control verdict=%s", n, verdict)
	}
	body := fmt.Sprintf("Agent factory monitor of #%d (%s): **%s**. %s", n, mergedUnder(t), word, strings.Join(why, " · "))
	if tail != "" {
		body += "\n\n" + tail
	}
	if !control {
		body += "\n\nFound it wrong later? Label this pull request `factory/wrong`."
	}
	return Event{Key: key, Class: ClassChanged, Body: body}
}

// RecoveredVerdict is MonitorVerdict for a merge whose watch never finished: read from GitHub after
// its window, with what GitHub cannot show named. Its key is a verdict's, so the evidence reads it.
// window is the breaker's, 0 when it counts no regression (breaker.maxFollowUps is 0). later are the
// pull requests found to follow up n, followed that its label is on one not found: either heads a
// verdict other than regression "changed again later", since the merge then counts as a bad outcome.
func RecoveredVerdict(t *v1alpha1.Task, n int, verdict string, why, unseen []string, window int, later []int, followed bool) Event {
	note := "recovered from GitHub after the window"
	if len(unseen) > 0 {
		note += "; not seen: " + strings.Join(unseen, ", ")
	}
	word, tail := verdict, ""
	switch {
	case verdict == "regression":
		// The merge is old: whether it still demotes depends on what was merged since.
		tail = "breaker.maxFollowUps is 0: this regression is recorded but not counted toward the breaker; nothing is reverted."
		if window > 0 {
			tail = fmt.Sprintf("It counts toward the breaker while this merge is among the policy's last %d; nothing is reverted.", window)
		}
	case len(later) > 0 || followed:
		word = "changed again later"
		seen := "A later pull request is labelled a follow-up of this one."
		if len(later) > 0 {
			refs := make([]string, len(later))
			for i, p := range later {
				refs[i] = fmt.Sprintf("#%d", p)
			}
			seen = "A later pull request changed the same lines, or is labelled a follow-up of this one: " + strings.Join(refs, ", ") + "."
		}
		tail = seen + " If a policy merged it alone, Maku counts a wrong call against that policy. Nobody judged whether the later change was a fix. Nothing is reverted."
	case verdict == "healthy":
		word = "quiet"
	}
	e := monitorVerdict(t, n, verdict, word, append(slices.Clone(why), note), false, tail)
	e.Key += " recovered"
	return e
}

// FollowUpMarker is the hidden line that lets the factory find the follow-up issue it filed for
// task's fix, so a lost write or a timed-out create never files a second one.
func FollowUpMarker(task string) string {
	return fmt.Sprintf("<!-- agent-factory follow-up=%s -->", task)
}

// FollowUpIssue is the stub issue RunLore's persisting verdict files (RA12, R13): the merged pull
// request, the alert and the origin room. It carries no evidence: the issue is public.
func FollowUpIssue(task string, pr int, alert, originRoom, roomsURL string) (title, body string) {
	a := finding.LabelSafe(alert)
	body = fmt.Sprintf("RunLore reports that the fix in #%d did not hold: alert `%s` is still firing after the merge.\n\n"+
		"The finding and its evidence stay in the room of the task that proposed it: %s/r/%s (sign-in required).",
		pr, a, strings.TrimSuffix(roomsURL, "/"), originRoom) + "\n\n" + FollowUpMarker(task)
	return fmt.Sprintf("RunLore: the fix in #%d did not hold (%s)", pr, a), body
}

// FollowUpFound says pull request later changed lines pull request m introduced, within the
// monitor's window: it is counted as a follow-up fix (MC8). control: the control issue's copy.
func FollowUpFound(t *v1alpha1.Task, m, later int, control bool) Event {
	key := fmt.Sprintf("follow-up-%d", later)
	if control {
		key += " control"
	}
	return Event{Key: key, Class: ClassChanged, Body: fmt.Sprintf("#%d changed lines #%d introduced within the monitor's window (%s): counted as a follow-up fix.",
		later, m, mergedUnder(t))}
}

func headlines() map[string]string {
	return map[string]string{
		v1alpha1.PhaseDone: "is done", v1alpha1.PhaseNoOp: "made no change", v1alpha1.PhaseEscalated: "needs a maintainer",
		v1alpha1.PhaseRejected: "was not accepted", v1alpha1.PhaseClosed: "was closed", v1alpha1.PhaseStopped: "was stopped",
		v1alpha1.PhaseReverted: "was reverted",
	}
}

func hints() map[string]string {
	return map[string]string{
		v1alpha1.PhaseEscalated: "Comment `/factory retry` on this issue to run it again (a maintainer only). Without it, it stops when its escalation expires.",
		v1alpha1.PhaseNoOp:      "If there is work to do, add detail to the issue and re-apply `factory/ready`.",
		v1alpha1.PhaseRejected:  "Fix what is described above and re-apply `factory/ready`.",
	}
}

// planMissingHint is Escalated's hint for a plan-first task with no plan.
const planMissingHint = "**To plan again**, a maintainer comments `/factory retry` on this issue. **To start without a plan**, a maintainer " +
	"comments `/factory plan skip`. Without either, it stops when its escalation expires."

// planMissingCause is why a plan-first task's last planning run left no plan.
func planMissingCause(t *v1alpha1.Task) string {
	end := ""
	if n := len(t.Status.Runs); n > 0 {
		end = t.Status.Runs[n-1].Reason
	}
	switch end {
	case "budget-run":
		return "the planning agent ran out of budget"
	case envelope.EndBudgetCalls:
		return "the planning agent reached its tool-call limit"
	}
	return "the planning agent finished without handing off a plan"
}

// capHeldHint is Escalated's hint at the task cap (F-4), where a plain retry is refused.
const capHeldHint = "A plain `/factory retry` would stop at the same cap, so it is refused: comment `/factory retry deeper` to run the " +
	"deeper workflow offered (a maintainer only), or raise the cap on a new task. Without either, it stops when its escalation expires."

// capHeldSplitHint is capHeldHint where no deeper workflow is offered.
const capHeldSplitHint = "A plain `/factory retry` would stop at the same cap, so it is refused: split the issue into smaller ones, " +
	"or open a new task with a larger budget. Without either, it stops when its escalation expires."

// budgetStops counts the task's implementer runs that ended at their run cap (D22).
func budgetStops(t *v1alpha1.Task) int {
	n := 0
	for _, r := range t.Status.Runs {
		if r.Role == "implementer" && r.Reason == "budget-run" {
			n++
		}
	}
	return n
}

// Ended announces the task's end, why, and what a human can do next. Its key carries the phase
// and the run count, so a task that ends, is retried and ends again narrates both. An Escalated
// ending mentions the maintainers given: §6.3 puts a named human on every escalation.
func Ended(t *v1alpha1.Task, phase, reason string, maintainers ...string) Event {
	return EndedFor(t, phase, reason, t.Payer(), false, maintainers...)
}

// EndedFor is Ended naming payer as the key whose day a budget-person ending spent: the ledger's
// over key, which for a linked human's chat task is the human or its chat principal (chat v5 §2.4),
// where t.Payer() would name the principal either way. An empty payer is t.Payer(). deeper: a step is offered, and /factory retry deeper
// would take it (D20.4).
func EndedFor(t *v1alpha1.Task, phase, reason, payer string, deeper bool, maintainers ...string) Event {
	if payer == "" {
		payer = t.Payer()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Agent factory task `%s` %s", t.Name, headlines()[phase])
	why := Reason(reason)
	if reason == "plan_missing" {
		why = "no plan was produced: " + planMissingCause(t) + ", so no code was written"
	}
	if reason == "budget-person" && strings.HasPrefix(payer, "system:") {
		why = strings.Replace(why, "the person", "the principal", 1) // a sponsored principal pays, not a person
	}
	if why != "" {
		fmt.Fprintf(&b, ": %s", why)
	}
	if reason == "budget-person" && payer != "" {
		fmt.Fprintf(&b, ", `%s`; it resets at 00:00 UTC", payer)
	}
	b.WriteString(".")
	if p := t.Status.Profile; p != nil && p.Source == "escalation" && phase == v1alpha1.PhaseEscalated {
		fmt.Fprintf(&b, " It had already stepped up once, to the workflow `%s` (%s).", p.Name, p.Reason)
	}
	if pr := t.Status.PullRequest; pr != nil && pr.MergedBy != "" && phase == v1alpha1.PhaseDone {
		fmt.Fprintf(&b, " Merged by @%s.", strings.TrimSuffix(pr.MergedBy, "[bot]"))
	}
	if phase == v1alpha1.PhaseEscalated && len(maintainers) > 0 {
		b.WriteString("\n\n@" + strings.Join(maintainers, " @") + ": this task needs a maintainer.")
	}
	if h := hints()[phase]; h != "" && reason != "budget-family" {
		if phase == v1alpha1.PhaseEscalated && reason == "budget-task" {
			h = capHeldSplitHint // F-4: a plain retry would stop at the same cap, and is refused
			if deeper {
				h = capHeldHint
			}
		}
		if phase == v1alpha1.PhaseEscalated && reason == "budget-run" && t.Status.PullRequest == nil {
			h = fmt.Sprintf("Its work is saved on branch `agent/%s`: comment `/factory retry` on this issue to continue from it "+
				"(a maintainer only).", t.Name)
			if budgetStops(t) >= 2 {
				h = fmt.Sprintf("It has stopped at its run budget twice: this task is too large for one run. Split the issue into "+
					"smaller ones; branch `agent/%s` holds what was done so far.", t.Name)
			}
		}
		if phase == v1alpha1.PhaseEscalated && reason == "plan_missing" {
			h = planMissingHint
		}
		b.WriteString("\n\n" + h)
	}
	u := t.Status.Usage
	if v1alpha1.TerminalPhase(phase) {
		b.WriteString(usageLine + ": " + spent(u.CostMicroUSD, u.Tokens, "") + ".")
	} else { // a retry can still spend: this is the total so far
		b.WriteString(usageLine + " so far: " + spent(u.CostMicroUSD, u.Tokens, "") + ".")
	}
	key := fmt.Sprintf(closingPrefix+"%s-%d", strings.ToLower(phase), len(t.Status.Runs))
	class := ClassDone
	if phase == v1alpha1.PhaseEscalated {
		key += fmt.Sprintf("-%d", t.Status.Retries) // F-4: a retry that escalates again before a run is a new escalation
		class = ClassNeedsYou
	}
	return Event{Key: key, Class: class, Body: b.String()}
}

// MergedUnverified is the end of an auto-merge whose merge commit got no result from main's CI
// within twice merge.verifyFor (D1): it names the commit, and until when a maintainer's
// factory/revert still reverts it. It is Ended's event (its key, its token line), so it settles.
func MergedUnverified(t *v1alpha1.Task, revertUntil time.Time) Event {
	e := Ended(t, v1alpha1.PhaseDone, "merged_unverified")
	ref := t.Status.PullRequest
	note := fmt.Sprintf(" Merge commit `%s`: main's CI gave it no result, so nothing shows it green or red. "+
		"Label #%d `factory/revert` before %s to revert it.", ref.MergeCommitSHA, ref.Number, revertUntil.UTC().Format("2006-01-02 15:04 UTC"))
	if i := strings.LastIndex(e.Body, usageLine); i >= 0 {
		e.Body = e.Body[:i] + note + e.Body[i:]
	}
	return e
}

const (
	closingPrefix = "end-"
	usageLine     = "\n\nSpent"
	// legacyUsageLine is the line a closing comment queued by an earlier release carries.
	legacyUsageLine = "\n\nTokens used"
)

// spent is a task's spend as a developer reads it everywhere else (developer review gap 6): the
// dollars first, the tokens beside them; the tokens alone when no cost was priced. note, when set,
// goes inside the parenthesis.
func spent(micro, tokens int64, note string) string {
	if micro <= 0 {
		if note != "" {
			return Tokens(tokens) + " tokens (" + note + ")"
		}
		return Tokens(tokens) + " tokens"
	}
	if note != "" {
		return fmt.Sprintf("%s (%s tokens; %s)", USD(micro), Tokens(tokens), note)
	}
	return fmt.Sprintf("%s (%s tokens)", USD(micro), Tokens(tokens))
}

// Closing reports whether key is an ending's: its token total is only final once the usage settles.
func Closing(key string) bool { return strings.HasPrefix(key, closingPrefix) }

// Pending is a key whose event waits in the outbox for the task's first target instead of being
// dropped without one (R31): the profile announcements.
func Pending(key string) bool {
	return strings.HasPrefix(key, "profile-chosen-") || strings.HasPrefix(key, "profile-escalated-") || key == "profile-refused"
}

// Retotal rewrites an ending's "Spent" line with the settled total (#42), and the "Tokens used" line
// of a comment an earlier release queued.
func Retotal(body string, tokens, micro int64, incomplete bool) string {
	i := strings.LastIndex(body, usageLine)
	if i < 0 {
		i = strings.LastIndex(body, legacyUsageLine)
	}
	if i < 0 {
		return body
	}
	if incomplete { // a run the meter never read: the total is a floor
		return body[:i] + usageLine + ": at least " + spent(micro, tokens, "a run's usage was not read") + "."
	}
	return body[:i] + usageLine + ": " + spent(micro, tokens, "") + "."
}

// StopIgnored answers a factory/stop the poller will not act on, once per label.
func StopIgnored(number int, reason string, at time.Time) Event {
	return Event{Key: fmt.Sprintf("stop-ignored-%s-%d", reason, at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory ignored `factory/stop` on #%d: %s.", number, Reason(reason))}
}

// Refused answers a factory/ready the poller will not act on; keyed by the label's time, so each
// label is answered once.
func Refused(number int, reason string, at time.Time) Event {
	return Event{Key: fmt.Sprintf("refused-%s-%d", reason, at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory did not start a task for #%d: %s.", number, Reason(reason))}
}

// SkillSourceUntrusted refuses a skill: import issue naming a repository or path outside
// skills.trustedSources (recommendations R14). Never quotes untrusted issue text.
func SkillSourceUntrusted(number int, at time.Time) Event {
	return Event{Key: fmt.Sprintf("refused-skill_source_untrusted-%d", at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory did not start a task for #%d: the requested skill source is not on this factory's configured `skills.trustedSources` list. Ask an operator to add the public repository to `skills.trustedSources`, or add the skill by a pull request of your own.", number)}
}

// WaitsElsewhere refuses an issue that waits for ref, an issue of another repository: Maku reads only
// those of the task's own. ref holds a repository's characters and a number, and the code span keeps it
// from linking to that issue.
func WaitsElsewhere(ref string, at time.Time) Event {
	return Event{Key: fmt.Sprintf("refused-waits_elsewhere-%d", at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("Maku can't wait for `%s` yet. Start this issue once that work is done, without that line.", ref)}
}

// RevertNotFactoryMerged answers a maintainer's factory/revert on a pull request the factory did not
// merge (a maintainer's merge, or one outside the factory's tasks): the label reverts only what the
// merger merged, so no revert is opened. A rollback drill of any merged pull request is
// `maku policy drill`, which opens the labelled revert for a maintainer to merge.
func RevertNotFactoryMerged(repository string, number int, at time.Time) Event {
	return Event{Key: fmt.Sprintf("revert-refused-not_factory_merged-%d", at.Unix()), Class: ClassChanged,
		Body: fmt.Sprintf("The agent factory did not revert #%d: `factory/revert` reverts only a pull request the factory merged "+
			"(auto-merged, or merged on a maintainer's approval), and a human's merge is never reverted by label. "+
			"For a rollback drill of this pull request, run `maku policy drill %s#%d`: the factory opens a revert labelled "+
			"`factory/drill` for a maintainer to review and merge.", number, repository, number)}
}

// PersonOverBudget refuses a label whose labeller's day is spent (v2 per-person caps D4): no Task,
// the person, their cap and the reset named, so re-labelling after it retries.
func PersonOverBudget(number int, person string, capMicroUSD int64, at time.Time) Event {
	return Event{Key: fmt.Sprintf("refused-person_budget_exhausted-%d", at.Unix()), Class: ClassNeedsYou,
		Body: fmt.Sprintf("The agent factory did not start a task for #%d: the daily budget of `%s` (%s) is spent. "+
			"It resets at 00:00 UTC; re-apply the label after that to start it.", number, person, USD(capMicroUSD))}
}

// ApproverOverBudget refuses a `/factory split` whose approver's day is spent (splitter design
// SL11): the split keeps waiting, and the approver comments again after the reset. Re-labelling
// would supersede the proposal, so it is not offered.
func ApproverOverBudget(number int, person string, capMicroUSD int64, at time.Time) Event {
	return Event{Key: fmt.Sprintf("refused-split_approver_budget-%d", at.Unix()), Class: ClassNeedsYou,
		Body: fmt.Sprintf("The agent factory did not split #%d: the daily budget of `%s` (%s) is spent, and every part is charged to the person who approves. "+
			"It resets at 00:00 UTC; comment `/factory split` again after that. The proposal stays open.", number, person, USD(capMicroUSD))}
}

// SplitMarker is the hidden line that finds part k's issue again (splitter design SL8), as Marker
// finds a comment.
func SplitMarker(parent string, k int) string {
	return fmt.Sprintf("<!-- agent-factory split=%s/%d -->", parent, k)
}

// ChildIssue is part k's issue (SL8): the factory's own title, and a body that quotes the part's
// scope as an inert block for a public task, or links the room for an internal one, with the marker.
func ChildIssue(t *v1alpha1.Task, k int32, sc *envelope.Scope, roomsURL string) (title, body string) {
	s := t.Status.Split
	title = fmt.Sprintf("Part %d of %d of #%d", k, s.Of, t.Spec.Issue)
	var b strings.Builder
	fmt.Fprintf(&b, "Part %d of %d of #%d, opened by agent factory task `%s` once %s approved its split. "+
		"Its task runs on branch `agent/%s`, through the merge gate of #%d's class; the next part opens once this one merges.",
		k, s.Of, t.Spec.Issue, t.Name, strings.TrimPrefix(s.ApprovedBy, "github:"), taskid.Name(taskid.SplitKey(t.Name, int(k))), t.Spec.Issue)
	if t.Spec.DataClass != "public" {
		fmt.Fprintf(&b, "\n\nThe part's scope is in [the room](%s/r/%s): the task's data class is not public.",
			strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
	} else {
		var q strings.Builder
		fmt.Fprintf(&q, "Task: %s\nTouches: %s\n", sc.Task, strings.Join(sc.Touches, ", "))
		for i, p := range sc.Plan {
			fmt.Fprintf(&q, "%d. %s\n", i+1, p)
		}
		for _, a := range sc.Acceptance {
			fmt.Fprintf(&q, "Acceptance: %s: proves %s\n", a.Check, a.Proves)
		}
		b.WriteString("\n\nThe part, as the scoper wrote it:\n\n" + summary(q.String(), 3*maxBody/2))
	}
	b.WriteString("\n\nApply `factory/stop` here to stop this part, or on #" + strconv.Itoa(t.Spec.Issue) + " to stop every part.\n\n" +
		SplitMarker(t.Name, int(k)))
	return title, b.String()
}

// SplitPart says on the parent issue that part k opened (SL7), once.
func SplitPart(t *v1alpha1.Task, k int32, issue int) Event {
	return Event{Key: fmt.Sprintf("split-part-%d", k), Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s`: part %d of %d is #%d.",
		t.Name, k, t.Status.Split.Of, issue)}
}

// Part is one part of a split as its parent's end lists it.
type Part struct {
	Index   int32
	Issue   int
	PR      string
	Outcome string
}

// SplitEnded is the parent's ending (SL12): Ended, with its parts and their pull requests before the
// token line, so the settle's retotal still finds it (#42).
func SplitEnded(t *v1alpha1.Task, phase, reason string, parts []Part, maintainers ...string) Event {
	e := Ended(t, phase, reason, maintainers...)
	var b strings.Builder
	b.WriteString("\n\nParts:")
	for _, p := range parts {
		fmt.Fprintf(&b, "\n- part %d, #%d: %s", p.Index, p.Issue, cmp.Or(p.Outcome, "open"))
		if p.PR != "" {
			fmt.Fprintf(&b, " (%s)", p.PR)
		}
	}
	if i := strings.LastIndex(e.Body, usageLine); i >= 0 {
		e.Body = e.Body[:i] + b.String() + e.Body[i:]
	}
	return e
}

// PartReverted says on a closed parent's issue that one of its parts was reverted (SP6): whether the
// issue is solved is a person's call.
func PartReverted(t *v1alpha1.Task, revert int, parentClosed bool) Event {
	p := t.Spec.Parent
	tail := "This issue stays closed: reopen it if the work is not done."
	class := ClassNeedsYou
	if !parentClosed {
		tail = "The parent issue is waiting on its parts: its family no longer counts this part as landed."
		class = ClassChanged
	}
	return Event{Key: fmt.Sprintf("part-reverted-%d", revert), Class: class, Body: fmt.Sprintf("Agent factory task `%s`, part %d of %d of this "+
		"issue (#%d), was reverted by #%d. %s", t.Name, p.Index, p.Of, t.Spec.Issue, revert, tail)}
}

// USD is a micro-USD amount as people read it, to the cent: $8.50.
func USD(micro int64) string { return fmt.Sprintf("$%.2f", float64(micro)/1e6) }

// NoVerdict says a reviewer run ended without a verdict the factory can act on, and that
// a new review run starts (why is one of verdict_missing, verdict_stale, room_log_too_long). Once
// per run.
func NoVerdict(t *v1alpha1.Task, runID, why string) Event {
	return Event{Key: "noverdict-" + runID, Class: ClassChanged, Body: fmt.Sprintf("The review run `%s` of agent factory task `%s` ended without a "+
		"verdict the factory can act on: %s. A new review run starts; each one uses a review round.", runID, t.Name, Reason(why))}
}

// StoppedOnPR is said on the pull request of a run that stopped with it open and was not reviewed
// (D20.1): why, and the one normal next move.
func StoppedOnPR(t *v1alpha1.Task, reason string) Event {
	return Event{Key: fmt.Sprintf("stopped-pr-%d", len(t.Status.Runs)), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Agent factory task `%s` stopped before this pull request was reviewed: %s. Nothing merges it on its own: "+
			"a maintainer reads the diff, and approving the current head returns it to the merge gate, which merges it "+
			"(`maku approve <room>`, or a GitHub review of that head).", t.Name, Reason(reason))}
}

// EscalatedApprovalReturns is D20.2: an escalated task whose open pull request an approval returns
// to the merge gate says so, once per escalation.
func EscalatedApprovalReturns(t *v1alpha1.Task) Event {
	return Event{Key: fmt.Sprintf("escalated-approve-%d-%d", len(t.Status.Runs), t.Status.Retries), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Agent factory task `%s`: approving the pull request's current head returns it to the merge gate, "+
			"which merges it if its checks hold (`maku approve <room>`, or a GitHub review of that head).", t.Name)}
}

// maxBody is the Task CRD's bound on an outbox narration's body.
const maxBody = 4096

// RoundsExhausted goes on the pull request itself (§6.3: "PR comment carrying the last verdict"),
// once per escalation. The summary is an agent's text: sanitised (invisible characters, NFKC,
// fence look-alikes, images and raw HTML, so no marker of ours or the broker's survives), its @
// made fullwidth, and quoted as a code block it cannot close, where GitHub renders no mention,
// link or HTML (ruling TE). Only a public task's summary leaves the room (C7). v's verdict, commit
// and run id are rooms.LastVerdict's, already checked. role used its rounds: another reviewer may have some left.
func RoundsExhausted(t *v1alpha1.Task, v rooms.Verdict, role string, rounds int32) Event {
	of := ""
	if role != "reviewer" {
		of = " of `" + role + "`"
	}
	head := fmt.Sprintf("Agent factory task `%s` used its %d review rounds%s. The last verdict of run `%s` was `%s` on `%s`:\n\n",
		t.Name, rounds, of, v.RunID, v.Verdict, v.Commit)
	body := "_The summary stays in the room: the task's data class is not public._"
	if t.Spec.DataClass == "public" {
		body = summary(v.Text, maxBody-len(head))
	}
	return Event{Key: fmt.Sprintf("rounds-%d-%d", t.Status.ReviewRounds, len(t.Status.Runs)), Class: ClassNeedsYou, Body: head + body}
}

// RoleFindings posts a custom read role's findings as a pull-request comment, once per run (WR11).
// Untrusted agent text is sanitised and quoted inert via summary for public tasks; on non-public
// tasks the findings stay in the room (C7).
func RoleFindings(t *v1alpha1.Task, role, runID, verdict, text string) Event {
	head := fmt.Sprintf("Agent factory `%s` findings (task `%s`, run `%s`", role, t.Name, runID)
	if verdict != "" && verdict != "comment" {
		head += fmt.Sprintf(", verdict `%s`", verdict)
	}
	head += "):\n\n"
	body := "_The findings stay in the room: the task's data class is not public._"
	if t.Spec.DataClass == "public" {
		body = summary(text, maxBody-len(head))
	}
	return Event{Key: "role-findings-" + runID, Class: ClassChanged, Body: head + body}
}

// summary is an agent's text as an inert code block of at most budget bytes, clipped with a mark.
func summary(text string, budget int) string {
	s, _ := sanitize.Text(text)
	s = strings.ReplaceAll(s, "@", "＠")
	for n := len(s); ; n = n * 3 / 4 {
		q := github.Quote(strings.ToValidUTF8(s[:n], ""))
		if n < len(s) {
			q += clipMark // after the fence, never inside it
		}
		if len(q) <= budget || n == 0 {
			return q
		}
	}
}

// clipMark ends a clipped summary, outside its fence.
const clipMark = "\n⟦clipped by the factory; the whole summary is in the room⟧"

// item is block as the content of a "- " list item: every line after the first indented under the
// marker, so a fenced block opened on the item's line also closes inside it. Unindented, the fence
// ends the item empty and its closer opens a fence that swallows the rest of the comment.
func item(block string) string {
	return strings.ReplaceAll(block, "\n", "\n  ")
}

// prose is an agent's markdown report, readable and inert: sanitize.Public's rewriting, the one a
// published proposal gets (every link, mention, issue or commit reference and entity in a code span,
// HTML escaped), cut at a line within budget, a fence the cut leaves open closed before the clip
// mark. When Public cannot make it inert (it withholds), the summary's fenced block, hard-wrapped so
// no line scrolls.
func prose(text string, budget int) string {
	for n := len(text); ; n = n * 3 / 4 {
		shown := strings.ToValidUTF8(text[:n], "")
		if n < len(text) {
			if i := strings.LastIndexByte(shown, '\n'); i > 0 {
				shown = shown[:i]
			}
		}
		out, rep := sanitize.Public(closeFence(strings.TrimRight(shown, "\n"))) // Public withholds an open fence
		if rep.Withheld {
			return summary(wrap(text, wrapAt), budget)
		}
		out = closeFence(strings.TrimRight(out, "\n"))
		if n < len(text) {
			out += "\n" + clipMark
		}
		if len(out) <= budget || n == 0 {
			return out
		}
	}
}

// wrapAt is the column a fenced report wraps at: a code block never wraps, it scrolls.
const wrapAt = 100

// wrap hard-wraps each line of s at width runes, at the last space before it when there is one.
func wrap(s string, width int) string {
	var b strings.Builder
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		for r := []rune(line); ; {
			if len(r) <= width {
				b.WriteString(string(r))
				break
			}
			cut := width
			for j := width; j > 0; j-- {
				if r[j] == ' ' {
					cut = j
					break
				}
			}
			b.WriteString(strings.TrimRight(string(r[:cut]), " ") + "\n")
			r = []rune(strings.TrimLeft(string(r[cut:]), " "))
		}
	}
	return b.String()
}

// fenceLine is a fence's opening or closing line: up to three spaces, then three or more backticks
// or tildes.
var fenceLine = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// closeFence appends the closer of a fence s leaves open, so what follows s is never code.
func closeFence(s string) string {
	open := ""
	for line := range strings.SplitSeq(s, "\n") {
		m := fenceLine.FindStringSubmatch(strings.TrimRight(line, " \t"))
		switch {
		case m == nil:
		case open == "":
			if m[1][0] != '`' || !strings.Contains(m[2], "`") { // a backtick fence's info has no backtick
				open = m[1]
			}
		case m[1][0] == open[0] && len(m[1]) >= len(open) && strings.TrimSpace(m[2]) == "":
			open = ""
		}
	}
	if open != "" {
		s += "\n" + open
	}
	return s
}

// ProfileChosen names the workflow (a harness profile) the task's run-th run starts under, the
// floor marked as the default, with the reason it was not applied. On a public task only, the
// scoper's why (untrusted model text) is quoted inert via summary (ruling TE, C7); on non-public
// tasks it stays in the room and Task status.
func ProfileChosen(t *v1alpha1.Task, name, source, reason, why string, run int) Event {
	body := fmt.Sprintf("Agent factory: this task runs the workflow `%s`", name)
	switch source {
	case "scoper", "escalation":
	case "label":
		body += " (pinned by a maintainer)"
	case "treatment":
		body += " (the team evaluation's treatment arm)"
	default:
		body += " (default)"
	}
	if reason != "" {
		body += " — " + reason
	}
	body += "."
	if why != "" && t != nil && t.Spec.DataClass == "public" {
		const prefix = "\n\nThe scoper's reason:\n\n"
		body += prefix + summary(why, maxBody-len(body)-len(prefix))
	}
	return Event{Key: fmt.Sprintf("profile-chosen-%d", run), Class: ClassChanged, Body: body}
}

// ProfileRefused says a pinned workflow was not applied, in the closed refusal's one sentence (P12):
// the task runs as if unpinned. One per task: triage decides a pin once.
func ProfileRefused(name, sentence string) Event {
	return Event{Key: "profile-refused", Class: ClassChanged, Body: fmt.Sprintf("Agent factory: the pinned workflow `%s` was not applied: %s", name, sentence)}
}

// HarnessRefused says a pinned harness:<name> label or intake.harness was not applied; the task
// falls back to the configured default. One per task.
func HarnessRefused(name, code string) Event {
	sentence := "the harness selection is not valid; using the default harness."
	switch code {
	case "not_maintainer":
		sentence = "Only a maintainer of this repository can choose the harness."
	case "profile_conflict":
		sentence = "More than one harness was requested; using the default harness."
	case "profile_unknown":
		sentence = "The requested harness is not supported, or its image is not configured here; using the default harness."
	}
	return Event{Key: "harness-refused", Class: ClassChanged, Body: fmt.Sprintf("Agent factory: the pinned harness `%s` was not applied: %s", name, sentence)}
}

// HarnessForModel says a task runs on the harness instead, because its model is one the chosen
// harness cannot call. One per task: the task stays on instead from then on.
func HarnessForModel(chosen, instead, model string) Event {
	from, _ := harness.ByName(chosen)
	to, _ := harness.ByName(instead)
	return Event{Key: "harness-model", Class: ClassChanged,
		Body: fmt.Sprintf("Agent factory: %s can't use `%s` yet (%s); this task runs on %s.", from.Title, model, from.Limit, to.Title)}
}

// ModelRefused says a model:<alias> label was not applied (Gemini plan A7); the task runs on its
// tier's model.
func ModelRefused(name, code string) Event {
	sentence := "the model selection is not valid; using the tier's model."
	switch code {
	case "not_maintainer":
		sentence = "Only a maintainer of this repository can choose the model."
	case "profile_conflict":
		sentence = "More than one model was requested; using the tier's model."
	case "model_unknown":
		sentence = "The factory knows no such model alias; using the tier's model."
	case "model_public_only":
		sentence = "A provider's model serves public tasks only; using the tier's model."
	}
	return Event{Key: "model-refused", Class: ClassChanged, Body: fmt.Sprintf("Agent factory: the pinned model `%s` was not applied: %s", name, sentence)}
}

// TriageNote is triage's note i on the task (triage.Decision.Notes), said once.
func TriageNote(i int, note string) Event {
	return Event{Key: fmt.Sprintf("triage-note-%d", i), Class: ClassChanged, Body: "Agent factory: " + note}
}

func stepUpTriggerPhrase(trigger string) string {
	switch trigger {
	case "stalled":
		return "a run that made no new commit"
	case "budget-run":
		return "the run's budget was spent"
	case "budget-task":
		return "too little of the task's budget was left for a run"
	case "out_of_budget":
		return "the run spent its budget"
	case "not_met":
		return "acceptance checks were not met"
	case "review_rounds_exhausted":
		return "review rounds were exhausted"
	case "not_converged":
		return "the change did not converge"
	case "ci_red":
		return "required checks stayed red"
	default:
		return "a failed run"
	}
}

func formatMicroUSD(micro int64) string {
	if micro < 0 {
		micro = 0
	}
	cents := (micro + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

// ProfileEscalated announces that Maku stepped a task up once to a deeper workflow, naming what
// changed, why, the new ceiling (and settled spend when known), and how to stop it (WR4). scoped: a planning
// run comes next. judged: the new workflow's completion judge reads the work.
func ProfileEscalated(from, to, trigger string, ceilingMicroUSD int64, run int, spentMicroUSD int64, scoped, judged bool) Event {
	var b strings.Builder
	fmt.Fprintf(&b, "Maku stepped this task up from `%s` to `%s`: %s.\n", from, to, stepUpTriggerPhrase(trigger))
	how := ""
	switch {
	case scoped && judged:
		how = ", scoped first and judged before review,"
	case scoped:
		how = ", scoped first,"
	case judged:
		how = ", judged before review,"
	}
	fmt.Fprintf(&b, "It runs once more%s on the same branch and pull request.\n", how)
	if ceilingMicroUSD > 0 {
		fmt.Fprintf(&b, "New ceiling: %s for the task", formatMicroUSD(ceilingMicroUSD))
		if spentMicroUSD > 0 {
			fmt.Fprintf(&b, " (%s spent so far)", formatMicroUSD(spentMicroUSD))
		}
		b.WriteString(". ")
	}
	b.WriteString("To stop it, apply the label `factory/stop`.")
	return Event{Key: fmt.Sprintf("profile-escalated-%d", run), Class: ClassChanged, Body: b.String()}
}

// StepUpCapped says why a task was neither stepped up nor offered the step: what the deeper workflow's cap leaves
// is less than one run. byRepository: the cap is the repository's, below the workflow's own. leftMicroUSD is
// negative when tokens hold the task, not dollars.
func StepUpCapped(from, to, trigger string, capMicroUSD, leftMicroUSD int64, byRepository bool) Event {
	limit := "the cap"
	if byRepository {
		limit = "this repository's cap"
	}
	if capMicroUSD > 0 {
		limit += " of " + formatMicroUSD(capMicroUSD)
	}
	left := "less than one run"
	if leftMicroUSD >= 0 {
		left = formatMicroUSD(leftMicroUSD) + ", " + left
	}
	return Event{Key: "step-up-capped", Class: ClassChanged, Body: fmt.Sprintf("This task stopped under `%s`: %s. Maku did not step it up to `%s`: "+
		"%s for a task leaves %s.", from, stepUpTriggerPhrase(trigger), to, limit, left)}
}

// StepUpOffered tells a maintainer why Maku did not step a failed task up automatically and how to
// run it again deeper by hand (WR4).
func StepUpOffered(t *v1alpha1.Task, from, to, trigger string, ceilingMicroUSD int64, why string) Event {
	var because string
	switch why {
	case "pinned":
		because = "a maintainer pinned its workflow"
	case "ask":
		because = "this repository asks first"
	case "not_shown":
		because = "the plan you confirmed did not show the stepped-up cost"
	case "amount":
		because = "too little is left of its project's amount"
	case "role":
		because = "the run that stopped is not one this trigger steps up on its own"
	case "measured":
		because = "it runs in an arm of the workflow evaluation, which keeps the workflow triage drew"
	default:
		because = "automatic step-up is held back"
	}
	ceil := ""
	if ceilingMicroUSD > 0 {
		ceil = fmt.Sprintf(" (up to %s)", formatMicroUSD(ceilingMicroUSD))
	}
	next := fmt.Sprintf("A maintainer can run it again deeper under `%s`%s: comment `/factory retry deeper`.", to, ceil)
	if why == "capped" && t != nil && t.Spec.MaxMicroUSD > 0 {
		// A retry deeper is refused over the confirmed cost: the higher cost is confirmed by starting
		// the task again under the deeper workflow, which shows and confirms its ceiling.
		because = fmt.Sprintf("`%s`%s costs more than the %s you confirmed", to, ceil, formatMicroUSD(t.Spec.MaxMicroUSD))
		next = fmt.Sprintf("To run it under `%s`, confirm the higher cost: start it again with that workflow (New task, or `maku start --workflow %s`).", to, to)
	}
	body := fmt.Sprintf("This task stopped under `%s`: %s. Maku did not step it up because %s. %s Without a retry, it stops when its escalation expires.",
		from, stepUpTriggerPhrase(trigger), because, next)
	return Event{Key: "step-up-offered", Class: ClassNeedsYou, Body: body}
}
