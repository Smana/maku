// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/httpx"
)

// TaskRequest is one api task to create: the factory's POST /v1/tasks fields, the caller's own
// access token (C4) and the key that names the act. Neither of the last two is in the body.
type TaskRequest struct {
	Repository, Title, Text, DataClass, OnBehalfOf, Ref string
	MaxCostUSD                                          float64
	AccessToken, IdempotencyKey                         string
	// Class and Suggested are a planned task's class and suggested profile (P7), and Profile the
	// profile its plan pinned (P5); empty otherwise.
	Class, Suggested, Profile string
	// StepUpShown is true when the confirmed plan showed the "if it steps up" cost figure (WR4).
	StepUpShown bool
	// Outcome is the task outcome the confirmed plan carried (phase F); empty is change.
	Outcome string
	// DependsOn lists earlier issue numbers in the same repository that must merge first (phase H2).
	DependsOn []int32
	// WithoutRecall skips direct prior-lesson recall while keeping the current factory variant (Q31).
	WithoutRecall bool
}

// TaskResult is the factory's answer: the task and its room (the same id), the issue filed (0
// when none), whether the key had already created it, and the GitHub login that sponsors it ("" on
// a duplicate, or when the factory's answer is not a login).
type TaskResult struct {
	Task, Room string
	Issue      int
	Duplicate  bool
	Sponsor    string
}

// sponsorLogin is GitHub's login syntax: the only shape of sponsor passed on.
var sponsorLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// ErrRefused is the factory refusing a task request: its status and its code, "refused" for a
// code outside POST /v1/tasks's closed list. A value, so errors.As matches it as written.
// Blockers are a refusal's bounded codes, such as a not_eligible promotion's, when it names any.
type ErrRefused struct {
	Status   int
	Reason   string
	Blockers []string
}

func (e ErrRefused) Error() string {
	return fmt.Sprintf("runrequest: factory refused (%d): %s", e.Status, e.Reason)
}

// refusalCodes is POST /v1/tasks's closed list of refusals the caller may read; anything else is
// clipped to "refused", so a factory's free text never reaches a model.
var refusalCodes = []string{"kill_switch", "bad_json", "idempotency_key_required", "bad_data_class", "bad_ref",
	"repository_not_allowed", "repository_not_owned", "repository_permission", "private_code_unacknowledged", "meter_unpriced", "max_cost_required", "max_cost_over_principal",
	"max_cost_over_class", "unauthenticated", "not_permitted", "not_linked", "link_unverified", "access_unverified", "not_a_maintainer", "sponsored_only", "invalid_draft", "invalid_decisions", "bad_text", "tasks_unavailable",
	"principal_task_cap", "daily_task_cap", "ledger_unavailable", "principal_budget_exhausted", "person_budget_exhausted", "intake_failed", "idempotency_conflict",
	"human_only", "task_ended", "bad_head"}

var actResults = []string{
	"stopped", "retried", "stepped_up", "cancelled", "discarded", "approve_noted",
	"answered_restarted", "answered",
	"split_accepted", "split_declined", "no_split",
	"plan_approved", "plan_revised", "plan_split", "no_plan", "already_decided",
	"amend_allowed", "amended",
	"not_linked", "not_maintainer", "not_allowed",
	"not_running", "not_escalated", "no_question", "unknown_task",
	"no_deeper_workflow", "deeper_over_cap", "task_cap_holds",
}

// RetryResult is the factory's answer to a task act: POST /v1/tasks/{task}/retries (WR4) and the
// others. Mirror is an amendment's: what became of its issue comment (one of amendMirrors).
type RetryResult struct {
	Result          string `json:"result"`
	Workflow        string `json:"workflow,omitempty"`
	CeilingMicroUSD int64  `json:"ceilingMicroUSD,omitempty"`
	Mirror          string `json:"mirror,omitempty"`
}

// amendMirrors is POST /v1/tasks/{task}/amends's closed list of mirror outcomes for "amended".
var amendMirrors = []string{"posted", "duplicate", "pending", "no_issue"}

// StopTask posts onBehalfOf to the factory's POST /v1/tasks/{task}/stops with accessToken.
func (f Factory) StopTask(ctx context.Context, task, onBehalfOf, accessToken string) (string, error) {
	return f.actTask(ctx, "stops", task, onBehalfOf, "", accessToken)
}

// RetryTask posts onBehalfOf to the factory's POST /v1/tasks/{task}/retries with accessToken.
func (f Factory) RetryTask(ctx context.Context, task, onBehalfOf, accessToken string) (string, error) {
	res, err := f.RetryTaskDeeper(ctx, task, onBehalfOf, false, accessToken)
	return res.Result, err
}

// RetryTaskDeeper posts a sponsored retry (optionally deeper) to POST /v1/tasks/{task}/retries.
func (f Factory) RetryTaskDeeper(ctx context.Context, task, onBehalfOf string, deeper bool, accessToken string) (RetryResult, error) {
	return f.postRetry(ctx, task, struct {
		OnBehalfOf string `json:"onBehalfOf"`
		Deeper     bool   `json:"deeper,omitempty"`
	}{OnBehalfOf: onBehalfOf, Deeper: deeper}, accessToken)
}

// RetryTaskHuman posts a human's own retry (optionally deeper) to POST /v1/tasks/{task}/retries.
func (f Factory) RetryTaskHuman(ctx context.Context, task string, deeper bool, accessToken string) (RetryResult, error) {
	return f.postRetry(ctx, task, struct {
		Deeper bool `json:"deeper,omitempty"`
	}{Deeper: deeper}, accessToken)
}

// AnswerTask posts onBehalfOf and text to the factory's POST /v1/tasks/{task}/answers with accessToken.
func (f Factory) AnswerTask(ctx context.Context, task, onBehalfOf, text, accessToken string) (string, error) {
	return f.actTask(ctx, "answers", task, onBehalfOf, text, accessToken)
}

// AnswerTaskHuman posts a human's own answer to the factory's POST /v1/tasks/{task}/answers with accessToken.
func (f Factory) AnswerTaskHuman(ctx context.Context, task, text, accessToken string) (string, error) {
	return f.postAct(ctx, "answers", task, struct {
		Text string `json:"text"`
	}{Text: text}, accessToken)
}

// SplitTaskHuman posts a human's split decision (accept or decline) to POST /v1/tasks/{task}/splits.
func (f Factory) SplitTaskHuman(ctx context.Context, task, decision, accessToken string) (string, error) {
	return f.postAct(ctx, "splits", task, struct {
		Decision string `json:"decision"`
	}{Decision: decision}, accessToken)
}

// PlanTaskHuman posts a human's plan decision (approve, revise with note, or split) to POST /v1/tasks/{task}/plans.
func (f Factory) PlanTaskHuman(ctx context.Context, task, decision, note, accessToken string) (string, error) {
	return f.postAct(ctx, "plans", task, struct {
		Decision string `json:"decision"`
		Note     string `json:"note,omitempty"`
	}{Decision: decision, Note: note}, accessToken)
}

// CancelTask posts the caller's own cancel, or with discard their discard, to the factory's POST
// /v1/tasks/{task}/cancellations with accessToken (#644).
func (f Factory) CancelTask(ctx context.Context, task string, discard bool, accessToken string) (string, error) {
	return f.postAct(ctx, "cancellations", task, struct {
		Discard bool `json:"discard"`
	}{discard}, accessToken)
}

// ApproveTaskHuman posts the head a maintainer approved with maku approve to POST
// /v1/tasks/{task}/approvals with accessToken (D16).
func (f Factory) ApproveTaskHuman(ctx context.Context, task, head, accessToken string) (string, error) {
	return f.postAct(ctx, "approvals", task, struct {
		Head string `json:"head"`
	}{head}, accessToken)
}

// ChatTaskAct is one chat action on a task for a linked chat user (v5 §1.2): its kind (stop,
// retry, answer, plan, split or amend), the identity it acts for, the proof word the factory
// records on the task (signed or unsigned), and each kind's own fields: an answer's or an
// amendment's Text, a plan revise's note (Text again), a retry's Deeper, a plan or split Decision,
// and an amendment's Check (standing only, nothing posted) or Seq (the appended event to mirror).
type ChatTaskAct struct {
	Kind, Task, OnBehalfOf, Text, Proof string
	Deeper                              bool
	Decision                            string
	Check                               bool
	Seq                                 int64
}

// chatActRoutes is each chat act kind's factory route.
var chatActRoutes = map[string]string{"stop": "stops", "retry": "retries", "answer": "answers",
	"plan": "plans", "split": "splits", "amend": "amends"}

// chatActDecisions is the decisions a plan and a split may carry.
var chatActDecisions = map[string][]string{"plan": {"approve", "revise", "split"}, "split": {"accept", "decline"}}

// ChatAct posts a chat action to its factory route with accessToken, carrying its proof word. An
// amendment's mirror call (Seq set) waits on the factory's in-request retries: it goes through the
// client bounded by AmendMirrorTimeout, every other call through the factory client's own.
func (f Factory) ChatAct(ctx context.Context, a ChatTaskAct, accessToken string) (RetryResult, error) {
	route, ok := chatActRoutes[a.Kind]
	if !ok || (a.Proof != envelope.ProofSigned && a.Proof != envelope.ProofUnsigned) {
		return RetryResult{}, fmt.Errorf("runrequest: chat act %q with proof %q", a.Kind, a.Proof)
	}
	in := struct {
		OnBehalfOf string `json:"onBehalfOf"`
		Decision   string `json:"decision,omitempty"`
		Note       string `json:"note,omitempty"`
		Check      bool   `json:"check,omitempty"`
		Seq        int64  `json:"seq,omitempty"`
		Text       string `json:"text,omitempty"`
		Deeper     bool   `json:"deeper,omitempty"`
		Proof      string `json:"proof"`
	}{OnBehalfOf: a.OnBehalfOf, Proof: a.Proof}
	switch a.Kind {
	case "answer":
		in.Text = a.Text
	case "retry":
		in.Deeper = a.Deeper
	case "plan", "split":
		if !slices.Contains(chatActDecisions[a.Kind], a.Decision) {
			return RetryResult{}, fmt.Errorf("runrequest: chat %s decision %q", a.Kind, a.Decision)
		}
		in.Decision = a.Decision
		if a.Decision == "revise" {
			in.Note = a.Text
		}
	case "amend":
		if a.Check == (a.Seq > 0) {
			return RetryResult{}, errors.New("runrequest: an amendment is either its check or its mirror")
		}
		in.Check, in.Seq, in.Text = a.Check, a.Seq, a.Text
	}
	res, err := f.postActResultVia(ctx, route, a.Task, in, accessToken, a.Kind == "amend" && a.Seq > 0)
	if err != nil {
		return RetryResult{}, err
	}
	if res.Result == "amended" && !slices.Contains(amendMirrors, res.Mirror) {
		return RetryResult{}, fmt.Errorf("runrequest: factory answer: unknown mirror %q", res.Mirror)
	}
	return res, nil
}

func (f Factory) actTask(ctx context.Context, subpath, task, onBehalfOf, text, accessToken string) (string, error) {
	return f.postAct(ctx, subpath, task, struct {
		OnBehalfOf string `json:"onBehalfOf"`
		Text       string `json:"text,omitempty"`
	}{OnBehalfOf: onBehalfOf, Text: text}, accessToken)
}

func (f Factory) postAct(ctx context.Context, subpath, task string, in any, accessToken string) (string, error) {
	res, err := f.postActResult(ctx, subpath, task, in, accessToken)
	return res.Result, err
}

func (f Factory) postRetry(ctx context.Context, task string, in any, accessToken string) (RetryResult, error) {
	return f.postActResult(ctx, "retries", task, in, accessToken)
}

func (f Factory) postActResult(ctx context.Context, subpath, task string, in any, accessToken string) (RetryResult, error) {
	return f.postActResultVia(ctx, subpath, task, in, accessToken, false)
}

// postActResultVia is postActResult through the mirror's longer-bounded client when mirror is set.
func (f Factory) postActResultVia(ctx context.Context, subpath, task string, in any, accessToken string, mirror bool) (RetryResult, error) {
	if accessToken == "" {
		return RetryResult{}, ErrForbidden
	}
	if !envelope.ValidID(task) {
		return RetryResult{}, fmt.Errorf("runrequest: invalid task id")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return RetryResult{}, fmt.Errorf("runrequest: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/tasks/"+task+"/"+subpath, bytes.NewReader(body))
	if err != nil {
		return RetryResult{}, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	hc, err := f.clientFor(mirror)
	if err != nil {
		return RetryResult{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return RetryResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return RetryResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		var out RetryResult
		if err := json.Unmarshal(raw, &out); err != nil {
			return RetryResult{}, fmt.Errorf("runrequest: factory answer: %w", err)
		}
		if !slices.Contains(actResults, out.Result) {
			return RetryResult{}, fmt.Errorf("runrequest: factory answer: unknown result %q", out.Result)
		}
		return out, nil
	}
	if resp.StatusCode >= 400 {
		var out struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &out)
		reason := "refused"
		if slices.Contains(refusalCodes, out.Error) {
			reason = out.Error
		}
		return RetryResult{}, ErrRefused{Status: resp.StatusCode, Reason: reason}
	}
	return RetryResult{}, fmt.Errorf("runrequest: factory: %s", resp.Status)
}

// CreateTask posts r to the factory's POST /v1/tasks with the caller's own token, as Request does.
func (f Factory) CreateTask(ctx context.Context, r TaskRequest) (TaskResult, error) {
	if r.AccessToken == "" { // never an unauthenticated or asserted request (C4)
		return TaskResult{}, ErrForbidden
	}
	if r.IdempotencyKey == "" {
		return TaskResult{}, ErrNoKey
	}
	body, err := json.Marshal(struct {
		Repository    string  `json:"repository"`
		Title         string  `json:"title,omitempty"`
		Text          string  `json:"text"`
		DataClass     string  `json:"dataClass"`
		MaxCostUSD    float64 `json:"maxCostUSD"`
		OnBehalfOf    string  `json:"onBehalfOf,omitempty"`
		Ref           string  `json:"ref,omitempty"`
		Class         string  `json:"class,omitempty"`
		Suggested     string  `json:"suggested,omitempty"`
		Profile       string  `json:"profile,omitempty"`
		StepUpShown   bool    `json:"stepUpShown,omitempty"`
		Outcome       string  `json:"outcome,omitempty"`
		DependsOn     []int32 `json:"dependsOn,omitempty"`
		WithoutRecall bool    `json:"withoutRecall,omitempty"`
	}{r.Repository, r.Title, r.Text, r.DataClass, r.MaxCostUSD, r.OnBehalfOf, r.Ref, r.Class, r.Suggested, r.Profile, r.StepUpShown, r.Outcome, r.DependsOn, r.WithoutRecall})
	if err != nil {
		return TaskResult{}, fmt.Errorf("runrequest: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/tasks", bytes.NewReader(body))
	if err != nil {
		return TaskResult{}, fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", r.IdempotencyKey)
	hc, err := f.client()
	if err != nil {
		return TaskResult{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		// The client's error names the URL, never the headers: the token stays out of it.
		return TaskResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxResponse)
	if err != nil {
		return TaskResult{}, fmt.Errorf("runrequest: factory: %w", err)
	}
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
		var out struct {
			Task      string `json:"task"`
			Room      string `json:"room"`
			Issue     int    `json:"issue"`
			Duplicate bool   `json:"duplicate"`
			Sponsor   string `json:"sponsor"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return TaskResult{}, fmt.Errorf("runrequest: factory answer: %w", err)
		}
		if !envelope.ValidID(out.Room) || !envelope.ValidID(out.Task) { // never a task the caller cannot poll
			return TaskResult{}, fmt.Errorf("runrequest: factory answer: no valid task and room")
		}
		if !sponsorLogin.MatchString(out.Sponsor) {
			out.Sponsor = ""
		}
		return TaskResult{Task: out.Task, Room: out.Room, Issue: out.Issue, Duplicate: out.Duplicate, Sponsor: out.Sponsor}, nil
	}
	if resp.StatusCode >= 400 {
		var out struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &out)
		reason := "refused"
		if slices.Contains(refusalCodes, out.Error) {
			reason = out.Error
		}
		return TaskResult{}, ErrRefused{Status: resp.StatusCode, Reason: reason}
	}
	return TaskResult{}, fmt.Errorf("runrequest: factory: %s", resp.Status)
}
