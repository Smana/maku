// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/sponsored"
)

// AmendsRoute is the task amendment's standing check and issue mirror (chat v5 §4.4, SI9).
const AmendsRoute = "POST /v1/tasks/{task}/amends"

// IssueCommenter posts a comment on an issue as the factory App.
type IssueCommenter interface {
	Comment(ctx context.Context, number int, body string) error
}

// AmendRequest is the POST /v1/tasks/{task}/amends body (R5). The broker sends it twice: first
// with Check, before it appends the task_amended event, to learn whether onBehalfOf may amend the
// task; then with the event's Seq and Text, after the append, to mirror it onto the issue. Unknown
// fields are refused, a login included: the amender is resolved from the link onBehalfOf names.
type AmendRequest struct {
	OnBehalfOf string `json:"onBehalfOf"`
	// Check asks for the standing alone and posts nothing. Text, when set, is checked as the
	// mirror would check it, so the broker learns of a refusal before its append.
	Check bool `json:"check,omitempty"`
	// Seq is the task_amended event's room seq: required without Check, refused with it. The
	// mirror posts once per seq.
	Seq  int64  `json:"seq,omitempty"`
	Text string `json:"text,omitempty"`
	// Proof is the chat proof word: an unsigned or missing one ends the comment with
	// "via Slack (unverified transport)".
	Proof string `json:"proof,omitempty"`
}

// AmendResult is the POST /v1/tasks/{task}/amends answer: Result is AmendAllowed, AmendAmended or
// one of not_linked, not_allowed and unknown_task; Mirror says what became of an amended one's
// issue comment.
type AmendResult struct {
	Result string `json:"result"`
	Mirror string `json:"mirror,omitempty"`
}

// Closed codes answered by POST /v1/tasks/{task}/amends.
const (
	AmendAllowed = "amend_allowed" // Check: the amender may amend the task
	AmendAmended = "amended"       // the mirror's call: Mirror says what was posted

	MirrorPosted    = "posted"    // the comment is on the issue
	MirrorDuplicate = "duplicate" // the seq was mirrored before: nothing posted
	MirrorPending   = "pending"   // three attempts failed, or no commenter: nothing posted
	MirrorNoIssue   = "no_issue"  // the task has no issue to post on

	maxAmendBody     = 16 << 10 // a 2 KiB text of escaped characters, the rest of the body
	amendAttempts    = 3
	amendBackoff     = 500 * time.Millisecond
	amendRelease     = 5 * time.Second
	amendWithheldMsg = "(the amendment's text could not be quoted safely here; read it in the task's room)"

	// DefaultAmendAttemptTimeout bounds one mirror attempt: three attempts and the two waits
	// between them (1.5 s) take at most 22.5 s, under the API's 30 s WriteTimeout. A caller's
	// client timeout for the mirror call should allow 25 s.
	DefaultAmendAttemptTimeout = 7 * time.Second
)

func (s *Server) amendTask(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	sp := cfg.SponsoredBy(p.ID)
	if !p.Sponsored || p.Internal || sp == nil {
		refuse(w, http.StatusForbidden, reasonSponsoredOnly)
		return
	}
	ctx := r.Context()
	var in AmendRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAmendBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || in.OnBehalfOf == "" || !chatProofOK(in.Proof, false) ||
		(in.Check && in.Seq != 0) || (!in.Check && (in.Seq <= 0 || in.Text == "")) {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	if in.Text != "" {
		if (envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: in.Text, Delivery: envelope.DeliveryNone}).ValidateTaskAmended() != nil {
			refuse(w, http.StatusBadRequest, "bad_json")
			return
		}
		if s.Redact == nil {
			s.failAct(ctx, w, p.ID, "intake_failed", errors.New("api: no redactor"))
			return
		}
		if _, rules := s.Redact.String(in.Text); len(rules) > 0 {
			refuse(w, http.StatusBadRequest, "invalid_draft")
			return
		}
	}
	taskName := r.PathValue("task")
	if !envelope.ValidID(taskName) {
		reply(w, http.StatusOK, AmendResult{Result: ActUnknownTask})
		return
	}
	t, found, err := s.existing(ctx, taskName)
	if err != nil {
		s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
		return
	}
	if !found {
		reply(w, http.StatusOK, AmendResult{Result: ActUnknownTask})
		return
	}
	repo := canonicalRepository(sp.Repositories, t.Spec.Repository)
	rc := cfg.RepositoryFor(repo)
	if !slices.Contains(sp.Repositories, repo) || rc == nil {
		refuse(w, http.StatusForbidden, "repository_not_allowed")
		return
	}
	if factoryv1.TerminalPhase(t.Status.Phase) || t.Status.Phase == factoryv1.PhaseMerged {
		refuse(w, http.StatusConflict, "task_ended")
		return
	}
	if _, _, ok := sponsored.SlackParts(in.OnBehalfOf); !ok {
		reply(w, http.StatusOK, AmendResult{Result: ActNotLinked})
		return
	}
	login, code, reason := s.onBehalfLogin(ctx, sp, in.OnBehalfOf, repo)
	switch reason {
	case "":
	case "not_linked":
		reply(w, http.StatusOK, AmendResult{Result: ActNotLinked})
		return
	default:
		refuse(w, code, reason)
		return
	}
	// chat v5 §2.4, the stop and retry rule: a maintainer, or the task's own requester where
	// MayStart would let them start it, then GitHub write now either way.
	if !rc.IsMaintainer(login) && (!requestedBy(t, login) || !rc.MayStart(login, cfg.Budgets)) {
		reply(w, http.StatusOK, AmendResult{Result: AnswerNotAllowed})
		return
	}
	canWrite, err := s.actLoginWrites(ctx, repo, login)
	if err != nil {
		s.failAct(ctx, w, p.ID, "access_unverified", err)
		return
	}
	if !canWrite {
		reply(w, http.StatusOK, AmendResult{Result: AnswerNotAllowed})
		return
	}
	if in.Check {
		reply(w, http.StatusOK, AmendResult{Result: AmendAllowed})
		return
	}
	if t.Spec.Issue <= 0 {
		reply(w, http.StatusOK, AmendResult{Result: AmendAmended, Mirror: MirrorNoIssue})
		return
	}
	reserved, err := s.markAmendMirrored(ctx, taskName, in.Seq, true)
	if err != nil {
		s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
		return
	}
	if !reserved {
		reply(w, http.StatusOK, AmendResult{Result: AmendAmended, Mirror: MirrorDuplicate})
		return
	}
	if err := s.postAmendment(ctx, repo, t.Spec.Issue, amendComment(login, in.Seq, in.Text, in.Proof)); err != nil {
		if s.Log != nil {
			s.Log.WarnContext(ctx, "amend: mirror pending", "principal", p.ID, "task", taskName, "seq", in.Seq, "error", err)
		}
		// The seq is released, so a later call with it posts: a held one would never be mirrored.
		// The request's context may be what ended the mirror (the broker gave up), so the release
		// runs on its own bounded one.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), amendRelease)
		_, err := s.markAmendMirrored(rctx, taskName, in.Seq, false)
		cancel()
		if err != nil && s.Log != nil {
			s.Log.WarnContext(ctx, "amend: mirror seq not released", "principal", p.ID, "task", taskName, "seq", in.Seq, "error", err)
		}
		reply(w, http.StatusOK, AmendResult{Result: AmendAmended, Mirror: MirrorPending})
		return
	}
	reply(w, http.StatusOK, AmendResult{Result: AmendAmended, Mirror: MirrorPosted})
}

// postAmendment posts body on issue in at most amendAttempts attempts, each bounded by
// AmendAttemptTimeout, waiting between them (R6): the retry stays inside the request, which owns
// it, so no worker outlives the call.
func (s *Server) postAmendment(ctx context.Context, repo string, issue int, body string) error {
	var c IssueCommenter
	if s.Commenters != nil {
		c = s.Commenters(repo)
	}
	if c == nil {
		return errNoForge
	}
	wait := s.AmendRetryWait
	if wait == nil {
		wait = waitBackoff
	}
	bound := s.AmendAttemptTimeout
	if bound <= 0 {
		bound = DefaultAmendAttemptTimeout
	}
	var err error
	for attempt := 1; attempt <= amendAttempts; attempt++ {
		if attempt > 1 {
			if werr := wait(ctx, attempt-1); werr != nil {
				return errors.Join(err, werr)
			}
		}
		actx, cancel := context.WithTimeout(ctx, bound)
		err = c.Comment(actx, issue, body)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}

func waitBackoff(ctx context.Context, attempt int) error {
	t := time.NewTimer(time.Duration(attempt) * amendBackoff)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// markAmendMirrored adds seq to the task's AnnotationAmendMirrored list (add) or removes it, under
// the task's resourceVersion: of two calls with one seq, one adds it. It reports whether the list
// changed, so an add that finds the seq already there is a duplicate.
func (s *Server) markAmendMirrored(ctx context.Context, name string, seq int64, add bool) (bool, error) {
	for attempt := 1; ; attempt++ {
		t, found, err := s.existing(ctx, name)
		if err != nil {
			return false, err
		}
		if !found {
			return false, fmt.Errorf("task %s is gone", name)
		}
		seqs := mirroredSeqs(t.Annotations[factoryv1.AnnotationAmendMirrored])
		had := slices.Contains(seqs, seq)
		if had == add {
			return false, nil
		}
		if add {
			seqs = append(seqs, seq)
			seqs = seqs[max(0, len(seqs)-factoryv1.MaxAmendMirrored):]
		} else {
			seqs = slices.DeleteFunc(seqs, func(v int64) bool { return v == seq })
		}
		base := t.DeepCopy()
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		if len(seqs) == 0 {
			delete(t.Annotations, factoryv1.AnnotationAmendMirrored)
		} else {
			parts := make([]string, len(seqs))
			for i, v := range seqs {
				parts[i] = strconv.FormatInt(v, 10)
			}
			t.Annotations[factoryv1.AnnotationAmendMirrored] = strings.Join(parts, ",")
		}
		err = s.Rooms.Patch(ctx, t, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
		if err == nil {
			return true, nil
		}
		if !apierrors.IsConflict(err) || attempt == 3 {
			return false, err
		}
	}
}

func mirroredSeqs(raw string) []int64 {
	var out []int64
	for part := range strings.SplitSeq(raw, ",") {
		if v, err := strconv.ParseInt(part, 10, 64); err == nil && v > 0 {
			out = append(out, v)
		}
	}
	return out
}

// amendComment is the issue's record of an amendment (R11): a fixed attribution line, the text
// made inert (sanitize.Public: every mention, reference and link in a code span) and quoted line
// by line, and how it reached the broker. Only the login and seq, both checked, are unquoted.
func amendComment(login string, seq int64, text, proof string) string {
	clean, rep := sanitize.Public(text)
	if rep.Withheld {
		clean = amendWithheldMsg
	}
	who := "a linked GitHub user" // a self-serve login is GitHub's word: only a well-formed one is spliced in
	if envelope.ValidLogin(login) {
		who = "@" + login
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Task amended by %s from chat (room event %d):\n\n", who, seq)
	for line := range strings.SplitSeq(strings.TrimRight(clean, "\n"), "\n") {
		b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
	}
	// "Slack": the route takes only a slack: onBehalfOf today; a second provider names its own.
	via := "via Slack (unverified transport)"
	if proof == envelope.ProofSigned {
		via = "via Slack (signed)"
	}
	b.WriteString("\n" + via)
	return b.String()
}
