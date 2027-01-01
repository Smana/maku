// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/sponsored"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

const (
	handoffAPIVersion = "handoff/v1"
	handoffTTL        = 24 * time.Hour
	noPlannerLine     = "Planning is not available here; file on GitHub."
	errHandoffExpired = toolError("handoff_expired: start a new handoff")
)

const handoffDescription = "Use ONLY when the developer explicitly asks Maku to do a piece of work, in one repository or several — never for generic background work, unnamed tasks/TODOs, or plain GitHub issues. Pass the developer's request word for word as text without rewording or changing punctuation. Returns a plan to show as it is and, when something is unclear, one question to ask."

// HandoffStore stores and reads in-progress handoff plans on the broker.
// *store.Store implements it.
type HandoffStore interface {
	PutHandoff(ctx context.Context, h store.Handoff) error
	GetHandoff(ctx context.Context, id string, now time.Time) (store.Handoff, error)
}

// handoffDraftIssue is one locally compiled Default Spec slice submitted to handoff({issues})
// for deterministic readiness validation without a broker LLM call.
type handoffDraftIssue struct {
	Repository string `json:"repository,omitempty"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	DependsOn  []int  `json:"dependsOn,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	Workflow   string `json:"workflow,omitempty"`
}

type handoffArgs struct {
	Text       string              `json:"text"`
	ID         string              `json:"id"`
	Answer     string              `json:"answer"`
	AcceptRest bool                `json:"acceptRest"`
	Repository string              `json:"repository"`
	Context    string              `json:"context"`
	Candidates []string            `json:"candidates"`
	Evidence   []string            `json:"evidence"`
	Issues     []handoffDraftIssue `json:"issues,omitempty"`
	Project    string              `json:"project"`
	NewProject *intake.NewProject  `json:"newProject,omitempty"`
	OnBehalfOf string              `json:"on_behalf_of"`
	Ceiling    float64             `json:"ceiling"`
}

func (a handoffArgs) toIntakeArgs() intakeArgs {
	return intakeArgs{
		Text:       a.Text,
		Repository: a.Repository,
		Context:    a.Context,
		Candidates: a.Candidates,
		Evidence:   a.Evidence,
		Project:    a.Project,
		OnBehalfOf: a.OnBehalfOf,
		Ceiling:    a.Ceiling,
	}
}

func (a handoffArgs) check(p authn.Principal) error {
	switch {
	case a.NewProject == nil:
	case a.Project != "":
		return toolError("invalid_arguments: pass project or newProject, not both")
	case len(a.Issues) == 0:
		return toolError("invalid_arguments: newProject goes with issues")
	}
	if len(a.Issues) > 0 {
		if a.ID != "" || a.Text != "" || a.Answer != "" || a.AcceptRest || len(a.Candidates) > 0 || len(a.Evidence) > 0 {
			return toolError("invalid_arguments: issues cannot be combined with text, id, answer, acceptRest, candidates or evidence")
		}
		if len(a.Issues) > intake.MaxIssues {
			return toolError("invalid_arguments: issues accepts 1 to " + strconv.Itoa(intake.MaxIssues) + " slices")
		}
		if a.Repository != "" && !repositoryRE.MatchString(a.Repository) {
			return toolError("invalid_arguments: repository is owner/name")
		}
		for i, is := range a.Issues {
			if is.Repository != "" && !repositoryRE.MatchString(is.Repository) {
				return toolError(fmt.Sprintf("invalid_arguments: issue %d: repository is owner/name", i+1))
			}
		}
		if len(a.Context) > maxPlanContext {
			return toolError("invalid_arguments: context is at most " + strconv.Itoa(maxPlanContext>>10) + " KiB")
		}
		return claims(p, a.OnBehalfOf, a.Ceiling)
	}
	if a.ID == "" {
		if a.Answer != "" || a.AcceptRest {
			return toolError("invalid_arguments: answer and acceptRest require id")
		}
		return a.toIntakeArgs().check(p)
	}
	if len(a.ID) > 128 || strings.TrimSpace(a.ID) == "" {
		return toolError("invalid_arguments: id is a handoff identifier")
	}
	if a.Text != "" || a.Repository != "" || a.Context != "" || len(a.Candidates) > 0 || len(a.Evidence) > 0 || a.Project != "" {
		return toolError("invalid_arguments: a continuation takes id with answer or acceptRest; its project is the one it began with")
	}
	hasAnswer := strings.TrimSpace(a.Answer) != ""
	if hasAnswer == a.AcceptRest {
		return toolError("invalid_arguments: pass either answer or acceptRest: true with id")
	}
	if len(a.Answer) > maxPlanText {
		return toolError("invalid_arguments: answer is at most " + strconv.Itoa(maxPlanText>>10) + " KiB")
	}
	return claims(p, a.OnBehalfOf, a.Ceiling)
}

type handoffQuestion struct {
	Text        string `json:"text"`
	Recommended string `json:"recommended"`
}

type handoffResult struct {
	APIVersion string           `json:"apiVersion"`
	ID         string           `json:"id"`
	Text       string           `json:"text"`
	Question   *handoffQuestion `json:"question"`
	Ready      bool             `json:"ready"`
	Workflow   string           `json:"workflow"`
	Budget     float64          `json:"budget"`
	Project    *handoffProject  `json:"project,omitempty"`
}

// WorkflowChoice describes one workflow offered by the catalogue for a handoff plan.
type WorkflowChoice struct {
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	CeilingUSD       float64  `json:"ceilingUSD,omitempty"`
	StepUpCeilingUSD float64  `json:"stepUpCeilingUSD,omitempty"`
	Path             []string `json:"path,omitempty"`
}

type handoffIssue struct {
	Index int `json:"index"`
	// Repository is where the issue is filed when that is not the plan's own repository.
	Repository string `json:"repository,omitempty"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	DependsOn  []int  `json:"dependsOn,omitempty"`
}

type handoffDraft struct {
	Title           string           `json:"title"`
	Body            string           `json:"body"`
	Repository      string           `json:"repository"`
	WholePlans      bool             `json:"wholePlans,omitempty"`
	Issues          []handoffIssue   `json:"issues,omitempty"`
	Workflows       []string         `json:"workflows,omitempty"`
	WorkflowChoices []WorkflowChoice `json:"workflowChoices,omitempty"`
	DefaultChoice   *WorkflowChoice  `json:"defaultChoice,omitempty"`
	ActiveChoice    *WorkflowChoice  `json:"activeChoice,omitempty"`
	Project         *handoffProject  `json:"project,omitempty"`
	Filed           []handoffFiled   `json:"filed,omitempty"`
	// Approval is a plan in a project as the person approves it.
	Approval *projectwire.Plan `json:"approval,omitempty"`
}

type handoffChecked struct {
	planChecked
	Workflows       []string         `json:"workflows,omitempty"`
	WorkflowChoices []WorkflowChoice `json:"workflowChoices,omitempty"`
	DefaultChoice   *WorkflowChoice  `json:"defaultChoice,omitempty"`
	ActiveChoice    *WorkflowChoice  `json:"activeChoice,omitempty"`
	Title           string           `json:"title"`
	Body            string           `json:"body"`
	Repository      string           `json:"repository"`
	WholePlans      bool             `json:"wholePlans,omitempty"`
	Issues          []handoffIssue   `json:"issues,omitempty"`
	Project         *handoffProject  `json:"project,omitempty"`
	// Filed are the plan's issues that are filed already: a start files only the others.
	Filed []handoffFiled `json:"filed,omitempty"`
	Tip   *adviceTip     `json:"tip,omitempty"`
	// Approval is a plan in a project as the person approves it: the page of its project, before it runs.
	Approval *projectwire.Plan `json:"approval,omitempty"`
}

// newHandoffChecked is the one checked view both handoff_check (MCP) and POST
// /api/handoffs/{id}/check (the terminal's maku start) answer with: the draft's workflow choices,
// first issue, wholePlans switch and, under wholePlans, every issue of the plan. Built in one place
// so the two surfaces cannot drift again (the HTTP route once dropped wholePlans and issues, and
// maku start filed only the first issue of a whole plan).
func newHandoffChecked(checked planChecked, draft handoffDraft) handoffChecked {
	return handoffChecked{
		planChecked:     checked,
		Workflows:       draft.Workflows,
		WorkflowChoices: draft.WorkflowChoices,
		DefaultChoice:   draft.DefaultChoice,
		ActiveChoice:    draft.ActiveChoice,
		Title:           draft.Title,
		Body:            draft.Body,
		Repository:      draft.Repository,
		WholePlans:      draft.WholePlans,
		Issues:          draft.Issues,
		Project:         draft.Project,
		Filed:           draft.Filed,
		Approval:        draft.Approval,
	}
}

func (s *Server) wholePlans() bool {
	if s.Intake != nil {
		return s.Intake.WholePlans
	}
	if s.WholePlans != nil {
		return *s.WholePlans
	}
	return true
}

func (s *Server) handoffMaxRounds() int {
	if s.Intake != nil && s.Intake.MaxRounds > 0 {
		return s.Intake.MaxRounds
	}
	return 10
}

type handoffCheckArgs struct {
	ID         string  `json:"id"`
	Workflow   *string `json:"workflow,omitempty"`
	Outcome    *string `json:"outcome,omitempty"`
	OnBehalfOf string  `json:"on_behalf_of"`
}

var handoffSchema = json.RawMessage(`{"type":"object","additionalProperties":false,` +
	`"properties":{"text":{"type":"string","minLength":1,"maxLength":16384,"description":"The developer's request word for word; never reword, shorten, translate, or alter punctuation."},` +
	`"id":{"type":"string","minLength":1,"maxLength":128},` +
	`"answer":{"type":"string","minLength":1,"maxLength":16384},` +
	`"acceptRest":{"type":"boolean"},` +
	`"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},` +
	`"context":{"type":"string","maxLength":4096},` +
	`"project":{"type":"string","minLength":1,"maxLength":512},` +
	`"newProject":{"type":"object","additionalProperties":false,"required":["title","body"],"properties":{` +
	`"title":{"type":"string","minLength":1,"maxLength":256},` +
	`"body":{"type":"string","minLength":1,"maxLength":14336}}},` +
	`"candidates":{"type":"array","maxItems":20,"items":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"}},` +
	`"evidence":{"type":"array","maxItems":5,"items":{"type":"string","maxLength":280}},` +
	`"issues":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","additionalProperties":false,` +
	`"required":["title","body"],"properties":{` +
	`"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},` +
	`"title":{"type":"string","minLength":1,"maxLength":256},` +
	`"body":{"type":"string","minLength":1,"maxLength":14336},` +
	`"dependsOn":{"type":"array","maxItems":19,"items":{"type":"integer","minimum":1,"maximum":19}},` +
	`"outcome":{"type":"string","enum":["change","plan-first","review","report"]},` +
	`"workflow":{"type":"string","minLength":1,"maxLength":64}}}},` +
	`"on_behalf_of":{"type":"string","pattern":"` + onBehalfPattern + `"},` +
	`"ceiling":{"type":"number","minimum":0}}}`)

func (s *Server) handoffToolEntry() mcpTool {
	return mcpTool{
		name:        "handoff",
		description: handoffDescription,
		schema:      handoffSchema,
		call:        s.handoffTool,
	}
}

func (s *Server) handoffNow() time.Time {
	if s.Intake != nil {
		return s.Intake.now()
	}
	return s.now()
}

func newHandoffID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
	return strings.ToLower(enc), nil
}

func (s *Server) handoffTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a handoffArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, toolError("invalid_arguments: pass {text} or {issues} to begin, or {id, answer} / {id, acceptRest: true} to continue")
	}
	if err := a.check(p); err != nil {
		return nil, err
	}
	if a.Project != "" {
		// Before the planner runs or a row is stored: the project is one this caller may file into.
		id, err := s.handoffProjectID(ctx, p, a.Project)
		if err != nil {
			return nil, err
		}
		if _, err := s.handoffProjectFor(ctx, p, id, a.Repository); err != nil {
			return nil, err
		}
		a.Project = id
	}
	if a.NewProject != nil {
		if _, err := s.makesProjects(ctx, p); err != nil {
			return nil, err
		}
	}
	out, err := s.handoffPlan(ctx, p, a)
	if err != nil {
		return nil, err
	}
	return s.handoffWithProject(ctx, p, a, out)
}

// handoffPlan is handoff once its arguments are checked and its project is an id: it begins a
// plan from text or from compiled issues, or continues a stored one.
func (s *Server) handoffPlan(ctx context.Context, p authn.Principal, a handoffArgs) (any, error) {
	now := s.handoffNow()
	surface := intake.SurfaceSession
	if p.Sponsored {
		surface = intake.SurfaceSlack
	}
	if len(a.Issues) > 0 {
		if s.Intake == nil && s.Catalogue == nil {
			return nil, toolError(noPlannerLine)
		}
		if s.Handoffs == nil {
			return nil, errors.New("humanapi: no handoff store wired")
		}
		return s.executeDraftHandoff(ctx, p, a, surface, now)
	}
	if a.ID == "" {
		if s.Intake == nil {
			return nil, toolError(noPlannerLine)
		}
		if s.Handoffs == nil {
			return nil, errors.New("humanapi: no handoff store wired")
		}
		ia := a.toIntakeArgs()
		plan, degraded, choices, err := s.executeIntakePlan(ctx, p, ia, planRev)
		if err != nil {
			return nil, err
		}
		if plan, err = s.oneQuestion(ctx, surface, *plan, ia, false, choices); err != nil {
			return nil, err
		}
		id, err := newHandoffID()
		if err != nil {
			return nil, err
		}
		if err := s.saveHandoff(ctx, id, p.ID, ia, *plan, now, now.Add(handoffTTL)); err != nil {
			return nil, err
		}
		return s.handoffAnswer(ctx, p, ia.OnBehalfOf, id, *plan, degraded)
	}

	if s.Intake == nil && s.Catalogue == nil {
		return nil, toolError(noPlannerLine)
	}
	if s.Handoffs == nil {
		return nil, errors.New("humanapi: no handoff store wired")
	}
	row, storedArgs, base, err := s.readHandoff(ctx, p, a.ID, a.OnBehalfOf, true, surface)
	if err != nil {
		return nil, err
	}
	if !storedArgs.Draft && s.Intake == nil {
		return nil, toolError(noPlannerLine)
	}
	filed, umbrella, err := s.filedIssues(ctx, row.ID, base)
	if err != nil {
		return nil, err
	}
	if len(filed) > 0 || umbrella > 0 {
		return nil, s.errPlanFiled(base, filed)
	}
	if a.Ceiling > 0 {
		storedArgs.Ceiling = a.Ceiling
	}

	if a.AcceptRest {
		var cand *intake.Plan
		if len(base.Gaps) > 0 {
			accepted, err := acceptAllGaps(base)
			if err != nil {
				return nil, s.planCheckRefused(ctx, surface, err)
			}
			cand = &accepted
		}
		finalPlan, err := s.validateStoredPlanFor(ctx, p, storedArgs.OnBehalfOf, base, row.Hash, cand, false, storedArgs.Draft, surface)
		if err != nil {
			return nil, err
		}
		if err := s.saveHandoff(ctx, row.ID, row.Principal, storedArgs, finalPlan, row.CreatedAt, now.Add(handoffTTL)); err != nil {
			return nil, err
		}
		return s.handoffAnswer(ctx, p, storedArgs.OnBehalfOf, row.ID, finalPlan, false)
	}

	cleanAnswer := strings.Join(strings.Fields(a.Answer), " ")
	if strings.Contains(cleanAnswer, "[NEEDS CLARIFICATION:") {
		return nil, toolError("invalid_arguments: answer cannot contain a clarification marker")
	}

	if storedArgs.Draft {
		return s.continueDraftHandoff(ctx, p, row, storedArgs, base, cleanAnswer, surface, now)
	}

	// Every answer is kept in the handoff's context, so each later re-plan of this id sends the
	// planner what the person already settled (#625).
	var revision *intake.Plan
	if len(base.Gaps) > 0 {
		gap := base.Gaps[0]
		storedArgs = appendHandoffContext(storedArgs, answeredLine(gap, cleanAnswer))
		if !intake.IsRepositoryGap(gap) && !s.groundedElsewhere(ctx, p, storedArgs, base, cleanAnswer) {
			cand, err := answerFirstGap(base, cleanAnswer)
			if err != nil {
				return nil, s.planCheckRefused(ctx, surface, err)
			}
			revision = &cand
		}
		// The repository question, or an answer that points at another repository, re-plans from
		// the request: a revision keeps the repository its base was planned for.
	} else {
		storedArgs = appendHandoffContext(storedArgs, "Reply: "+cleanAnswer)
	}
	ia, rev := storedArgs, base.Rev+1
	if revision != nil {
		ia.Plan, ia.Hash, ia.Candidate, rev = &base, row.Hash, revision, revision.Rev
	}
	replanned, degraded, _, err := s.executeIntakePlan(ctx, p, ia, rev)
	if err != nil {
		return nil, err
	}
	// The person has answered once: a re-plan asks nothing more, and assumes what it would re-open.
	final, err := s.oneQuestion(ctx, surface, *replanned, storedArgs, true, nil)
	if err != nil {
		return nil, err
	}
	if err := s.saveHandoff(ctx, row.ID, row.Principal, storedArgs, *final, row.CreatedAt, now.Add(handoffTTL)); err != nil {
		return nil, err
	}
	return s.handoffAnswer(ctx, p, storedArgs.OnBehalfOf, row.ID, *final, degraded)
}

// executeDraftHandoff validates locally compiled Default Spec slices deterministically ($0 broker
// LLM, no dailyPlans spend, private-repo safe) and stores the resulting handoff ID for start.
func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a handoffArgs, surface intake.Surface, now time.Time) (any, error) {
	if s.Intake == nil && s.Catalogue == nil {
		return nil, toolError(noPlannerLine)
	}
	if s.Actor == nil || s.Actor.Redactor == nil {
		return nil, errors.New("humanapi: no redactor")
	}
	ia := a.toIntakeArgs()
	ia.Draft = true
	_, candidates, ref := s.draftRequester(ctx, p, ia)
	if ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	repo := strings.ToLower(strings.TrimSpace(a.Repository))
	if repo == "" {
		if len(candidates) != 1 {
			return nil, toolError("invalid_arguments: repository is required with issues when more than one repository is served")
		}
		repo = candidates[0]
	} else if !slices.Contains(candidates, repo) {
		return nil, s.planCheckRefused(ctx, surface, intake.ReasonRefusal(intake.ReasonRepositoryNotAllowed))
	}
	plan, err := s.compiledPlan(ctx, a, repo)
	if err != nil {
		return nil, s.planCheckRefused(ctx, surface, err)
	}
	if candidates, ref = s.planCandidates(ctx, p, a.OnBehalfOf, plan, candidates); ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	classes := s.classesOf(ctx, p, a.OnBehalfOf, plan)
	homes := map[string]draftHome{}
	for _, r := range plan.Repositories() {
		name, class, ok := defaultDraftClass(s.planClasses(ctx, p, a.OnBehalfOf, r))
		if !ok {
			return nil, s.planCheckRefused(ctx, surface, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal())
		}
		homes[r] = draftHome{name: name, class: class, outcomes: s.planOutcomes(ctx, p, a.OnBehalfOf, []string{r})}
	}
	maxDeps := 4 // what the marker of an issue outside a project holds
	if a.Project != "" || a.NewProject != nil {
		maxDeps = intake.MaxIssues
	}

	var floorReq strings.Builder
	if strings.TrimSpace(a.Context) != "" {
		floorReq.WriteString(strings.TrimSpace(a.Context))
		floorReq.WriteString("\n")
	}
	var ceiling float64
	sources := make([]string, 0, len(a.Issues))

	for i, raw := range a.Issues {
		idx := i + 1
		checked, err := sanitize.CheckDraft(raw.Title, raw.Body)
		if err != nil {
			return nil, s.planCheckRefused(ctx, surface, draftSliceRefusal(idx, len(a.Issues), intake.ReasonInvalidDraft, err.Error()))
		}
		markers, err := sanitize.ClarificationMarkers(checked.Body)
		if err != nil {
			return nil, s.planCheckRefused(ctx, surface, draftSliceRefusal(idx, len(a.Issues), intake.ReasonUnresolvedMarker, err.Error()))
		}
		if len(markers) > 0 {
			return nil, s.planCheckRefused(ctx, surface, draftSliceRefusal(idx, len(a.Issues), intake.ReasonUnresolvedMarker,
				"unresolved clarification marker "+markers[0].ID+" — resolve before submitting"))
		}
		if _, err := sanitize.DecisionRecords(checked.Body); err != nil {
			return nil, s.planCheckRefused(ctx, surface, draftSliceRefusal(idx, len(a.Issues), intake.ReasonInvalidDecisions, err.Error()))
		}
		if err := s.redactCheck(ctx, checked.Title+"\n"+checked.Body); err != nil {
			if ref := draftRefusal(err); ref != nil {
				if r, ok := asRefusal(ref); ok {
					return nil, s.planCheckRefused(ctx, surface, draftSliceRefusal(idx, len(a.Issues), r.Reason, r.Sentence))
				}
				return nil, ref
			}
			return nil, err
		}
		deps, derr := validateDraftDependsOn(idx, raw.DependsOn, maxDeps)
		if derr != nil {
			return nil, s.planCheckRefused(ctx, surface, derr)
		}
		home := homes[plan.Home(plan.Issues[i])]
		var storedOutcome string
		if o := strings.TrimSpace(raw.Outcome); o != "" {
			norm := intake.NormalizeOutcome(o)
			if !intake.ValidOutcome(norm) {
				return nil, toolError(fmt.Sprintf("invalid_arguments: issue %d outcome is change, plan-first, review or report", idx))
			}
			if norm != intake.OutcomeChange {
				if len(home.outcomes) > 0 && !slices.Contains(home.outcomes, norm) {
					return nil, toolError(fmt.Sprintf("invalid_arguments: issue %d outcome %q is not offered on this repository", idx, norm))
				}
				storedOutcome = norm
			}
		}
		var sug *intake.Suggestion
		if wf := strings.TrimSpace(raw.Workflow); wf != "" {
			if slices.Contains(home.class.Offered, wf) {
				sug = &intake.Suggestion{Profile: wf, Roles: slices.Clone(home.class.Roles)}
			}
		}
		plan.Issues[i] = intake.Issue{
			Index:      idx,
			Repository: plan.Issues[i].Repository,
			Title:      checked.Title,
			Body:       checked.Body,
			Class:      home.name,
			Outcome:    storedOutcome,
			Roles:      slices.Clone(home.class.Roles),
			DependsOn:  deps,
			Suggestion: sug,
		}
		ceiling += home.class.CeilingUSD
		if home.class.Source != "" && !slices.Contains(sources, home.class.Source) {
			sources = append(sources, home.class.Source)
		}
		// Give ApplyFloor the slice's non-answer sections (title, intent, scope) so concrete file
		// references count without making requirements trivially self-match.
		floorReq.WriteString(checked.Title)
		floorReq.WriteString("\n")
		if intent := draftIntentAndScope(checked.Body); intent != "" {
			floorReq.WriteString(intent)
			floorReq.WriteString("\n")
		}
	}

	budgetSource := strings.Join(sources, "+")
	if a.Ceiling > 0 && a.Ceiling < ceiling {
		ceiling, budgetSource = a.Ceiling, ceilingSource
	}
	plan.APIVersion, plan.Rev, plan.Round, plan.RoundsLeft = intake.APIVersion, planRev, 1, s.handoffMaxRounds()-1
	plan.Planner = intake.Planner{Model: "draft", Surface: string(surface), At: now}
	plan.Budget = intake.Budget{CeilingUSD: ceiling, Source: budgetSource}
	plan.Hash = intake.Hash(plan)
	plan = intake.ApplyFloor(plan, floorReq.String())
	if ref := intake.Check(plan, candidates, classes); ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	if a.Project != "" || a.NewProject != nil {
		if plan, err = s.priced(ctx, p, plan); err != nil {
			return nil, s.planCheckRefused(ctx, surface, err)
		}
	}
	planPtr, err := s.oneQuestion(ctx, surface, plan, ia, false, nil)
	if err != nil {
		return nil, err
	}
	ia.Repository = repo
	id, err := newHandoffID()
	if err != nil {
		return nil, err
	}
	if err := s.saveHandoff(ctx, id, p.ID, ia, *planPtr, now, now.Add(handoffTTL)); err != nil {
		return nil, err
	}
	return s.handoffAnswer(ctx, p, ia.OnBehalfOf, id, *planPtr, false)
}

// compiledPlan is the skeleton of the plan a asks for: repo, the project it makes, and where each of its
// issues is filed. Issues of several repositories are one project's, and a project's issues share its
// owner.
func (s *Server) compiledPlan(ctx context.Context, a handoffArgs, repo string) (intake.Plan, error) {
	plan := intake.Plan{Repository: repo, Issues: make([]intake.Issue, len(a.Issues))}
	if np := a.NewProject; np != nil {
		d, err := s.checkDraftWith(ctx, np.Title, np.Body, sanitize.CheckProject)
		if err != nil {
			return intake.Plan{}, draftRefusal(err)
		}
		plan.NewProject = intake.NewProject{Title: d.Title, Body: d.Body}
	}
	for i, raw := range a.Issues {
		plan.Issues[i].Index = i + 1
		other := strings.ToLower(raw.Repository)
		switch {
		case other == "" || other == repo:
			continue
		case a.Project == "" && a.NewProject == nil:
			return intake.Plan{}, toolError("invalid_arguments: issues in several repositories are one project's: pass project, or newProject {title, body}")
		case !projectwire.SameOwner(repo, other):
			owner, _, _ := strings.Cut(repo, "/")
			return intake.Plan{}, toolError(fmt.Sprintf("invalid_arguments: issue %d: a project's issues share one GitHub owner, and %s is not %s's: hand its issues off on their own", i+1, other, owner))
		}
		plan.Issues[i].Repository = other
	}
	return plan, nil
}

// planCandidates is candidates, the repositories p may name for plan's own, with every other
// repository plan files an issue in, held to the same rules: Maku serves it and p writes it on GitHub.
// Its refusal names the first issue that breaks one.
func (s *Server) planCandidates(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan, candidates []string) ([]string, *intake.Refusal) {
	for _, is := range plan.Issues {
		if is.Repository == "" || slices.Contains(candidates, is.Repository) {
			continue
		}
		_, one, ref := s.draftRequester(ctx, p, intakeArgs{Repository: is.Repository, OnBehalfOf: onBehalfOf, Draft: true})
		if ref == nil {
			candidates = append(candidates, one...)
			continue
		}
		switch ref.Reason {
		case intake.ReasonRepositoryNotAllowed:
			ref = draftSliceRefusal(is.Index, len(plan.Issues), ref.Reason, "Maku does not work on "+is.Repository)
		case intake.ReasonNoWrite:
			ref = draftSliceRefusal(is.Index, len(plan.Issues), ref.Reason, "you cannot write to "+is.Repository)
		}
		return nil, ref
	}
	return candidates, nil
}

// classesOf is the class table of every repository plan files in, as one (intake.WithClasses).
func (s *Server) classesOf(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan) map[string]intake.Class {
	classes := s.planClasses(ctx, p, onBehalfOf, plan.Repository)
	for _, r := range plan.Repositories()[1:] {
		classes = intake.WithClasses(classes, r, s.planClasses(ctx, p, onBehalfOf, r))
	}
	return classes
}

// draftHome is what a compiled issue takes from the repository it is filed in: its default class, and
// the outcomes it offers.
type draftHome struct {
	name     string
	class    intake.Class
	outcomes []string
}

func (s *Server) continueDraftHandoff(ctx context.Context, p authn.Principal, row store.Handoff, storedArgs intakeArgs, base intake.Plan, cleanAnswer string, surface intake.Surface, now time.Time) (any, error) {
	if len(base.Gaps) == 0 {
		return s.handoffAnswer(ctx, p, storedArgs.OnBehalfOf, row.ID, base, false)
	}
	cand, err := answerFirstGap(base, cleanAnswer)
	if err != nil {
		return nil, s.planCheckRefused(ctx, surface, err)
	}
	revised, err := intake.Revise(base, row.Hash, cand, s.handoffMaxRounds())
	if err != nil {
		return nil, s.planCheckRefused(ctx, surface, err)
	}
	_, candidates, ref := s.draftRequester(ctx, p, intakeArgs{
		Repository: revised.Repository, OnBehalfOf: storedArgs.OnBehalfOf, Draft: true,
	})
	if ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	if candidates, ref = s.planCandidates(ctx, p, storedArgs.OnBehalfOf, revised, candidates); ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	if ref := intake.Check(revised, candidates, s.classesOf(ctx, p, storedArgs.OnBehalfOf, revised)); ref != nil {
		return nil, s.planCheckRefused(ctx, surface, ref)
	}
	if err := s.checkPlanDrafts(ctx, revised); err != nil {
		return nil, s.planCheckRefused(ctx, surface, err)
	}
	final, err := s.oneQuestion(ctx, surface, revised, storedArgs, true, nil)
	if err != nil {
		return nil, err
	}
	if err := s.saveHandoff(ctx, row.ID, row.Principal, storedArgs, *final, row.CreatedAt, now.Add(handoffTTL)); err != nil {
		return nil, err
	}
	return s.handoffAnswer(ctx, p, storedArgs.OnBehalfOf, row.ID, *final, false)
}

// draftRequester checks served repository membership, GitHub link, and write access for
// deterministic draft-submit without requiring public-only visibility or an internal LLM route:
// no external LLM is ever called on this path.
func (s *Server) draftRequester(ctx context.Context, p authn.Principal, a intakeArgs) (intake.Requester, []string, *intake.Refusal) {
	var req intake.Requester
	ctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()

	sub := p.Sub
	if p.Sponsored {
		if s.Intake == nil || s.Intake.Links == nil {
			return req, nil, intake.ReasonRefusal(intake.ReasonNotLinked)
		}
		team, user, ok := sponsored.SlackParts(a.OnBehalfOf)
		if !ok {
			return req, nil, intake.ReasonRefusal(intake.ReasonNotLinked)
		}
		linked, found, err := s.Intake.Links.SlackLink(ctx, team, user)
		switch {
		case err != nil:
			s.log().Warn("intake: slack link unreadable", "err", err)
			return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
		case !found:
			return req, nil, intake.ReasonRefusal(intake.ReasonNotLinked)
		}
		sub, req.Key = linked, "slack:"+team+"/"+user
	}

	served, err := s.planRepositories(ctx, p)
	if err != nil {
		return req, nil, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
	}
	probe := s.probe(a, served)
	if len(probe) == 0 {
		return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryNotAllowed)
	}
	login, ref := s.intakeLogin(ctx, sub, probe)
	if ref != nil {
		return req, nil, ref
	}
	if req.Key == "" {
		req.Key = login
	}
	req.Login = login

	if s.Access == nil || login == "" {
		return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
	}
	asked := a.asked()
	single := len(asked) == 1
	askedSet := make(map[string]bool, len(asked))
	for _, r := range asked {
		askedSet[strings.ToLower(strings.TrimSpace(r))] = true
	}
	var candidates []string
	unverified := false
	for _, repo := range served {
		if len(askedSet) > 0 && !askedSet[repo] {
			continue
		}
		write, werr := s.Access.CanWrite(ctx, repo, login)
		if werr != nil {
			if single {
				return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
			}
			unverified = true
			continue
		}
		if !write {
			if single {
				return req, nil, intake.ReasonRefusal(intake.ReasonNoWrite)
			}
			continue
		}
		candidates = append(candidates, repo)
	}
	if len(candidates) == 0 {
		if unverified {
			return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
		}
		return req, nil, intake.ReasonRefusal(intake.ReasonRepositoryNotAllowed)
	}
	return req, candidates, nil
}

func defaultDraftClass(classes map[string]intake.Class) (string, intake.Class, bool) {
	if len(classes) == 0 {
		return "", intake.Class{}, false
	}
	if cl, ok := classes["default"]; ok {
		return "default", cl, true
	}
	names := classNames(classes)
	return names[0], classes[names[0]], true
}

func draftSliceRefusal(index, total int, reason, msg string) *intake.Refusal {
	clean := strings.TrimPrefix(msg, reason+": ")
	if total > 1 {
		return &intake.Refusal{Reason: reason, Sentence: fmt.Sprintf("%s: issue %d: %s", reason, index, clean)}
	}
	return &intake.Refusal{Reason: reason, Sentence: reason + ": " + clean}
}

func validateDraftDependsOn(index int, raw []int, most int) ([]int, *intake.Refusal) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]int, 0, len(raw))
	for _, dep := range raw {
		if dep < 1 || dep >= index {
			return nil, &intake.Refusal{
				Reason:   intake.ReasonInvalidDraft,
				Sentence: fmt.Sprintf("invalid_draft: issue %d: dependsOn %d must name an earlier issue", index, dep),
			}
		}
		if !slices.Contains(out, dep) {
			out = append(out, dep)
		}
	}
	if len(out) > most {
		return nil, &intake.Refusal{
			Reason:   intake.ReasonInvalidDraft,
			Sentence: fmt.Sprintf("invalid_draft: issue %d: dependsOn holds at most %d entries", index, most),
		}
	}
	return out, nil
}

// draftIntentAndScope returns only the intent (What is wrong / Goal) and Scope sections of body
// for ApplyFloor's component check, excluding Requirements and Acceptance check so those sections
// are still held to concrete observable/check rules.
func draftIntentAndScope(body string) string {
	var out []string
	keep := false
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			switch trimmed {
			case "## What is wrong", "## Goal", "## Scope":
				keep = true
			default:
				keep = false
			}
			continue
		}
		if keep {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// answeredLine is the context line that carries an answer to gap into every later re-plan. The
// repository question's line leaves out the choices it listed, so the answer alone names one.
func answeredLine(gap intake.Gap, answer string) string {
	q := gap.Text
	if intake.IsRepositoryGap(gap) {
		q = "Which repository should this change go to?"
	}
	return "Answered: " + q + " — " + answer
}

// oneQuestion holds a handoff's plan to at most one question (intake.OneQuestion): the request and
// the answers so far are what a stated done-when is read from.
func (s *Server) oneQuestion(ctx context.Context, surface intake.Surface, plan intake.Plan, a intakeArgs, answered bool, choices []string) (*intake.Plan, error) {
	out, err := intake.OneQuestion(plan, a.Text+"\n"+a.Context, answered, choices)
	if err != nil {
		return nil, s.planCheckRefused(ctx, surface, err)
	}
	return &out, nil
}

// groundedElsewhere is whether an answer names a repository, or quotes a path held only by
// repositories, other than the one base was planned for (#626).
func (s *Server) groundedElsewhere(ctx context.Context, p authn.Principal, a intakeArgs, base intake.Plan, answer string) bool {
	known := s.knownRepositories(ctx, p, a, nil)
	if named, ref := intake.CheckNamed(answer, known, known, known, nil); ref == nil && !slices.Equal(named, known) &&
		!slices.ContainsFunc(named, func(r string) bool { return strings.EqualFold(r, base.Repository) }) {
		return true
	}
	pool := a.asked()
	if len(pool) == 0 {
		served, err := s.planRepositories(ctx, p)
		if err != nil {
			return false
		}
		pool = served
	}
	holding, found := s.groundPaths(ctx, answer, pool)
	return found && !slices.ContainsFunc(holding, func(r string) bool { return strings.EqualFold(r, base.Repository) })
}

// appendHandoffContext adds line to the handoff's context, dropping the oldest lines first when the
// context would pass its bound.
func appendHandoffContext(a intakeArgs, line string) intakeArgs {
	evLen := len(a.evidence())
	budget := maxPlanContext - evLen
	if budget <= 0 {
		return a
	}
	next := line
	if strings.TrimSpace(a.Context) != "" {
		next = a.Context + "\n" + line
	}
	for len(next) > budget && strings.Contains(next, "\n") {
		_, rest, _ := strings.Cut(next, "\n")
		next = rest
	}
	if len(next) > budget {
		cut := 0
		for i := range next {
			if i > budget {
				break
			}
			cut = i
		}
		next = next[:cut]
	}
	a.Context = next
	return a
}

// executeIntakePlan runs intakePlanTool's exact pipeline and extracts the resulting plan.
// choices are the candidates nothing grounded, when more than one is left.
func (s *Server) executeIntakePlan(ctx context.Context, p authn.Principal, a intakeArgs, initialRev int) (*intake.Plan, bool, []string, error) {
	// handoff has already resolved Project before planning; intake_plan rejects it directly.
	a.Project = ""
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, false, nil, err
	}
	out, err := s.intakePlanTool(ctx, p, raw)
	if err != nil {
		return nil, false, nil, err
	}
	vr, ok := out.(viewResult)
	if !ok {
		return nil, false, nil, errors.New("humanapi: unexpected intake_plan result")
	}
	pa, ok := vr.data.(planAnswer)
	if !ok {
		return nil, false, nil, errors.New("humanapi: unexpected intake_plan data")
	}
	plan := pa.Plan
	if a.Candidate == nil && initialRev > planRev {
		plan.Rev = initialRev
	}
	return &plan, pa.Degraded, pa.choices, nil
}

func (s *Server) saveHandoff(ctx context.Context, id, principal string, a intakeArgs, plan intake.Plan, createdAt, expiresAt time.Time) error {
	storedA := a
	storedA.Plan = nil
	storedA.Hash = ""
	storedA.Candidate = nil
	argsRaw, err := json.Marshal(storedA)
	if err != nil {
		return err
	}
	planRaw, err := plan.JSON()
	if err != nil {
		return err
	}
	return s.Handoffs.PutHandoff(ctx, store.Handoff{
		ID:        id,
		Principal: principal,
		Args:      argsRaw,
		Plan:      planRaw,
		Hash:      plan.Hash,
		CreatedAt: createdAt,
		ExpiresAt: expiresAt,
	})
}

func (s *Server) readHandoff(ctx context.Context, p authn.Principal, id, onBehalfOf string, matchAuthor bool, surface intake.Surface) (store.Handoff, intakeArgs, intake.Plan, error) {
	row, err := s.Handoffs.GetHandoff(ctx, id, s.handoffNow())
	if errors.Is(err, store.ErrNoHandoff) {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, errHandoffExpired
	}
	if err != nil {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, err
	}
	if row.Principal != p.ID {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, errHandoffExpired
	}
	var storedArgs intakeArgs
	if err := json.Unmarshal(row.Args, &storedArgs); err != nil {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, err
	}
	if p.Sponsored && matchAuthor && !sameOnBehalf(storedArgs.OnBehalfOf, onBehalfOf) {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, errHandoffExpired
	}
	var base intake.Plan
	if err := mcpwire.DecodeArgs(row.Plan, &base); err != nil {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, err
	}
	if intake.Hash(base) != row.Hash {
		return store.Handoff{}, intakeArgs{}, intake.Plan{}, s.planCheckRefused(ctx, surface, intake.ReasonRefusal(intake.ReasonPlanChanged))
	}
	base.Hash = row.Hash
	return row, storedArgs, base, nil
}

// workflowChoice is workflow name of a catalogue as an answer carries it.
func workflowChoice(name string, pr catalogue.Profile) WorkflowChoice {
	return WorkflowChoice{
		Name:             name,
		Description:      pr.Description,
		CeilingUSD:       pr.CeilingUSD,
		StepUpCeilingUSD: pr.StepUpCeilingUSD,
		Path:             slices.Clone(pr.Path),
	}
}

// planWorkflow is the workflow plan's issues run: the one somebody picked, else the repository's default. Only its name is
// known when the catalogue does not answer.
func (s *Server) planWorkflow(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan) WorkflowChoice {
	var picked, suggested string
	if len(plan.Issues) > 0 {
		picked = plan.Issues[0].Profile
		if sg := plan.Issues[0].Suggestion; sg != nil {
			suggested = sg.Profile
		}
	}
	if s.Catalogue != nil {
		if cat, err := s.Catalogue.Get(ctx, p, plan.Repository, onBehalfOf); err == nil {
			if name := cmp.Or(picked, cat.DefaultWorkflow); name != "" {
				return workflowChoice(name, cat.Profiles[name])
			}
		}
	}
	return WorkflowChoice{Name: cmp.Or(picked, suggested, "default")}
}

// planCost is what a start of plan may spend on workflow wf, and what it may once its tasks have stepped up.
func (s *Server) planCost(plan intake.Plan, wf WorkflowChoice) (ceilingUSD, stepUpUSD float64) {
	files := len(slicesToFile(handoffDraft{WholePlans: s.wholePlans()}, plan))
	ceilingUSD = roomview.PlanCeilingUSD(plan.Budget.CeilingUSD, wf.CeilingUSD, files)
	if plan.Budget.Source == ceilingSource { // a channel's own ceiling holds on every workflow
		ceilingUSD = min(ceilingUSD, plan.Budget.CeilingUSD)
	}
	return ceilingUSD, roomview.PlanStepUpUSD(ceilingUSD, wf.CeilingUSD, wf.StepUpCeilingUSD, files)
}

// costLine is planCost in the words of every workflow card, "" without an amount.
func costLine(ceilingUSD, stepUpUSD float64) string {
	return roomview.CostLine(roomview.WorkflowCard{CeilingUSD: ceilingUSD, StepUpUSD: stepUpUSD})
}

// planText is plan as a person reads it before a start, and the name of the workflow it runs.
func (s *Server) planText(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan, degraded bool) (text, workflow string, err error) {
	wf := s.planWorkflow(ctx, p, onBehalfOf, plan)
	text, err = renderHandoffPlan(plan, wf.Name, costLine(s.planCost(plan, wf)), degraded, s.handoffNow())
	return text, wf.Name, err
}

func (s *Server) handoffAnswer(ctx context.Context, p authn.Principal, onBehalfOf, id string, plan intake.Plan, degraded bool) (any, error) {
	text, wf, err := s.planText(ctx, p, onBehalfOf, plan, degraded)
	if err != nil {
		return nil, err
	}
	text = "Handoff " + id + "\n" + text
	var q *handoffQuestion
	if len(plan.Gaps) > 0 {
		plan = intake.WithGaps(plan, plan.Gaps)
	}
	if plan.Question != nil {
		q = &handoffQuestion{
			Text:        plan.Question.Text,
			Recommended: plan.Question.Recommended.Answer,
		}
	}
	res := handoffResult{
		APIVersion: handoffAPIVersion,
		ID:         id,
		Text:       text,
		Question:   q,
		Ready:      q == nil && len(plan.Gaps) == 0,
		Workflow:   wf,
		Budget:     plan.Budget.CeilingUSD,
	}
	if p.Sponsored {
		return viewResult{text: text, data: res}, nil
	}
	title := ""
	if len(plan.Issues) > 0 {
		title = plan.Issues[0].Title
	}
	var (
		state roomview.BlockState
		block string
		agent string
	)
	if q != nil {
		state = roomview.BlockQuestion
		block = roomview.Block(roomview.BlockIn{
			State: state,
			Title: title,
			Need:  &summary.Need{Kind: "question", What: q.Text},
			Next:  "answer here to finish the plan.",
		})
		agent = `Ask the developer this one question. If your client can ask a multiple-choice question, offer the recommendation and "Accept the rest"; otherwise ask in plain text.`
	} else {
		state = roomview.BlockPlanReady
		block = roomview.Block(roomview.BlockIn{
			State: state,
			Title: title,
			Next:  "confirm the plan to start it.",
		})
		agent = "Call start with this id now."
	}
	full := block + "\n\n" + text
	res.Text = full
	return blockResult{
		state: state,
		block: full,
		agent: agent,
		data:  res,
	}, nil
}

// renderHandoffPlan is plan with the workflow it runs and its cost in words, in place of roomview.Plan's ceiling.
func renderHandoffPlan(plan intake.Plan, workflow, cost string, degraded bool, now time.Time) (string, error) {
	shown := plan
	shown.Budget.Source = ""
	shown.Issues = slices.Clone(plan.Issues)
	for i := range shown.Issues {
		shown.Issues[i].Class = ""
		shown.Issues[i].Suggestion = nil
	}
	label := ""
	if degraded {
		label = intake.TemplateLabel
	}
	var b strings.Builder
	if err := roomview.Plan(&b, shown, label, roomview.Options{Format: roomview.Markdown, Now: now}); err != nil {
		return "", err
	}
	if cost != "" {
		cost = "\nBudget " + cost
	}
	head, rest, _ := strings.Cut(b.String(), "\nCeiling ")
	_, rest, _ = strings.Cut(rest, "\n")
	return head + "\nWorkflow " + workflow + cost + "\n" + rest, nil
}

func lastDecisionNumber(p intake.Plan) (int, error) {
	last := 0
	for _, is := range p.Issues {
		recs, err := sanitize.DecisionRecords(is.Body)
		if err != nil {
			return 0, err
		}
		for _, r := range recs {
			last = max(last, r.Number)
		}
	}
	return last, nil
}

func appendDecisionLine(body, record string) string {
	if !hasDecisionsHeading(body) {
		switch {
		case strings.HasSuffix(body, "\n\n"):
			body += "## Decisions\n"
		case strings.HasSuffix(body, "\n"):
			body += "\n## Decisions\n"
		default:
			body += "\n\n## Decisions\n"
		}
	} else if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + record
}

func hasDecisionsHeading(body string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == "## Decisions" {
			return true
		}
	}
	return false
}

func clonePlanForEdit(p intake.Plan) intake.Plan {
	out := p
	out.Issues = slices.Clone(p.Issues)
	for i := range out.Issues {
		out.Issues[i].Roles = slices.Clone(p.Issues[i].Roles)
		out.Issues[i].DependsOn = slices.Clone(p.Issues[i].DependsOn)
	}
	return out
}

func answerFirstGap(base intake.Plan, answer string) (intake.Plan, error) {
	last, err := lastDecisionNumber(base)
	if err != nil {
		return intake.Plan{}, intake.PlannerInvalid("the stored plan has an invalid Decisions section")
	}
	gap := base.Gaps[0]
	cand := clonePlanForEdit(base)
	cand.Rev = base.Rev + 1
	resolved := false
	for i := range cand.Issues {
		markers, err := sanitize.ClarificationMarkers(cand.Issues[i].Body)
		if err != nil {
			return intake.Plan{}, intake.PlannerInvalid(fmt.Sprintf("issue %d: malformed clarification marker", i+1))
		}
		for _, m := range markers {
			if m.ID != gap.ID {
				continue
			}
			body := cand.Issues[i].Body
			body = body[:m.Start] + answer + body[m.End:]
			body = appendDecisionLine(body, fmt.Sprintf("D%d [%s]: %s", last+1, gap.ID, answer))
			cand.Issues[i].Body = body
			resolved = true
			break
		}
		if resolved {
			break
		}
	}
	if !resolved {
		return intake.Plan{}, intake.PlannerInvalid("the stored plan is missing the clarification marker for the active question")
	}
	return cand, nil
}

func acceptAllGaps(base intake.Plan) (intake.Plan, error) {
	last, err := lastDecisionNumber(base)
	if err != nil {
		return intake.Plan{}, intake.PlannerInvalid("the stored plan has an invalid Decisions section")
	}
	gapsByID := make(map[string]intake.Gap, len(base.Gaps))
	for _, g := range base.Gaps {
		gapsByID[g.ID] = g
	}
	cand := clonePlanForEdit(base)
	cand.Rev = base.Rev + 1
	for i := range cand.Issues {
		markers, err := sanitize.ClarificationMarkers(cand.Issues[i].Body)
		if err != nil {
			return intake.Plan{}, intake.PlannerInvalid(fmt.Sprintf("issue %d: malformed clarification marker", i+1))
		}
		type pending struct {
			marker sanitize.ClarificationMarker
			answer string
			record string
		}
		added := make([]pending, 0, len(markers))
		for _, m := range markers {
			g, ok := gapsByID[m.ID]
			answer := strings.Join(strings.Fields(g.Recommended.Answer), " ")
			if !ok || answer == "" {
				return intake.Plan{}, intake.PlannerInvalid(fmt.Sprintf("issue %d: clarification marker %s has no recommended answer", i+1, m.ID))
			}
			last++
			text := "assumed " + answer
			if why := strings.Join(strings.Fields(g.Recommended.Why), " "); why != "" {
				text += ", because " + why
			}
			added = append(added, pending{
				marker: m,
				answer: answer,
				record: fmt.Sprintf("A%d [%s]: %s", last, m.ID, text),
			})
		}
		body := cand.Issues[i].Body
		for j := len(added) - 1; j >= 0; j-- {
			m := added[j].marker
			body = body[:m.Start] + added[j].answer + body[m.End:]
		}
		for _, a := range added {
			body = appendDecisionLine(body, a.record)
		}
		cand.Issues[i].Body = body
	}
	return cand, nil
}

func (s *Server) validateStoredPlan(ctx context.Context, p authn.Principal, onBehalfOf string, base intake.Plan, baseHash string, candidate *intake.Plan, profileRev bool, surface intake.Surface) (intake.Plan, error) {
	return s.validateStoredPlanFor(ctx, p, onBehalfOf, base, baseHash, candidate, profileRev, false, surface)
}

func (s *Server) validateStoredPlanFor(ctx context.Context, p authn.Principal, onBehalfOf string, base intake.Plan, baseHash string, candidate *intake.Plan, profileRev, draft bool, surface intake.Surface) (intake.Plan, error) {
	plan := base
	plan.Hash = baseHash
	if candidate != nil {
		revised, err := intake.Revise(base, baseHash, *candidate, s.handoffMaxRounds())
		if err != nil {
			return intake.Plan{}, s.planCheckRefused(ctx, surface, err)
		}
		plan = revised
	}
	var candidates []string
	var ref *intake.Refusal
	if draft {
		_, candidates, ref = s.draftRequester(ctx, p, intakeArgs{
			Repository: plan.Repository, Candidates: alternativeRepos(plan), OnBehalfOf: onBehalfOf, Draft: true,
		})
	} else {
		_, candidates, ref = s.requester(ctx, p, intakeArgs{
			Repository: plan.Repository, Candidates: alternativeRepos(plan), OnBehalfOf: onBehalfOf,
		})
	}
	if ref != nil {
		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
	}
	if candidates, ref = s.planCandidates(ctx, p, onBehalfOf, plan, candidates); ref != nil {
		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
	}
	classes := s.classesOf(ctx, p, onBehalfOf, plan)
	if profileRev {
		plan = intake.MaterialRoles(plan, classes)
	}
	if ref := intake.CheckFinal(plan, candidates, classes); ref != nil {
		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
	}
	if ref := s.checkPins(ctx, p, onBehalfOf, plan, surface); ref != nil {
		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
	}
	plan = intake.Resuggest(plan, classes)
	plan = intake.RecordProfiles(plan)
	if err := s.checkPlanDrafts(ctx, plan); err != nil {
		return intake.Plan{}, s.planCheckRefused(ctx, surface, err)
	}
	return plan, nil
}

// handoffCheck validates a stored handoff plan (optionally pinning workflow) and returns the
// checked plan and its first issue draft.
func (s *Server) handoffCheck(ctx context.Context, p authn.Principal, id, workflow string) (planChecked, handoffDraft, error) {
	var wf *string
	if workflow != "" {
		wf = &workflow
	}
	return s.handoffCheckFor(ctx, p, id, handoffChange{Workflow: wf}, "")
}

func (s *Server) handoffCheckTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a handoffCheckArgs
	if mcpwire.DecodeArgs(args, &a) != nil || strings.TrimSpace(a.ID) == "" || len(a.ID) > 128 {
		return nil, toolError("invalid_arguments: id is required, and no field outside {id, workflow, outcome, on_behalf_of} is taken")
	}
	if err := claims(p, a.OnBehalfOf, 0); err != nil {
		return nil, err
	}
	var (
		checked planChecked
		draft   handoffDraft
		err     error
	)
	if a.OnBehalfOf == "" && a.Outcome == nil && (a.Workflow == nil || *a.Workflow != "") {
		wf := ""
		if a.Workflow != nil {
			wf = *a.Workflow
		}
		checked, draft, err = s.handoffCheck(ctx, p, a.ID, wf)
	} else {
		checked, draft, err = s.handoffCheckFor(ctx, p, a.ID, handoffChange{Workflow: a.Workflow, Outcome: a.Outcome}, a.OnBehalfOf)
	}
	switch {
	case err != nil:
		return nil, err
	case inProject(nil, checked.Plan): // only a maku from before the start tool asks here
		return nil, errUpdateMaku(s.planPage(a.ID))
	}
	text, _, err := s.planText(ctx, p, a.OnBehalfOf, checked.Plan, false)
	if err != nil {
		return nil, err
	}
	out := newHandoffChecked(checked, draft)
	out.Tip = s.startTip(ctx, p, draft.Repository)
	return viewResult{
		text: text,
		data: out,
	}, nil
}

func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id string, change handoffChange, onBehalfOf string) (planChecked, handoffDraft, error) {
	if s.Intake == nil && s.Catalogue == nil {
		return planChecked{}, handoffDraft{}, toolError(noPlannerLine)
	}
	if s.Handoffs == nil {
		return planChecked{}, handoffDraft{}, errors.New("humanapi: no handoff store wired")
	}
	surface := intake.SurfaceSession
	if p.Sponsored {
		surface = intake.SurfaceSlack
	}
	row, storedArgs, base, err := s.readHandoff(ctx, p, id, onBehalfOf, false, surface)
	if err != nil {
		return planChecked{}, handoffDraft{}, err
	}
	// Every check and every start comes through here: the project is resolved again, so an
	// umbrella closed since the handoff, or a caller who lost sight of it, files nothing.
	project, err := s.handoffProjectFor(ctx, p, storedArgs.Project, base.Repository)
	if err != nil {
		return planChecked{}, handoffDraft{}, err
	}
	if !storedArgs.Draft && s.Intake == nil {
		return planChecked{}, handoffDraft{}, toolError(noPlannerLine)
	}
	filed, umbrella, err := s.filedIssues(ctx, row.ID, base)
	if err != nil {
		return planChecked{}, handoffDraft{}, err
	}
	if umbrella > 0 {
		project = madeProject(base, umbrella)
	}
	goesInProject := project != nil || makesProject(base)
	if change.Issue != 0 && (!goesInProject || change.Issue < 0 || change.Issue > len(base.Issues)) {
		return planChecked{}, handoffDraft{}, toolError(fmt.Sprintf("invalid_arguments: issue is one of the plan's %d, in a project", len(base.Issues)))
	}

	var workflows []string
	var workflowChoices []WorkflowChoice
	var defaultChoice, activeChoice *WorkflowChoice
	var maintainer, starter *bool
	var catProfiles map[string]catalogue.Profile
	var catDefault string
	if s.Catalogue != nil {
		if cat, err := s.Catalogue.Get(ctx, p, base.Repository, onBehalfOf); err == nil {
			m, st := cat.Maintainer, cat.Maintainer || cat.Starter
			maintainer, starter = &m, &st
			catProfiles = cat.Profiles
			catDefault = cat.DefaultWorkflow
			if cat.DefaultWorkflow != "" {
				dc := workflowChoice(cat.DefaultWorkflow, cat.Profiles[cat.DefaultWorkflow])
				defaultChoice = &dc
			}
			if cat.Maintainer {
				offered := cat.Workflows()
				if len(offered) > 0 {
					if cat.DefaultWorkflow != "" && !slices.Contains(offered, cat.DefaultWorkflow) {
						workflows = append([]string{cat.DefaultWorkflow}, offered...)
					} else {
						workflows = offered
					}
					for _, name := range workflows {
						workflowChoices = append(workflowChoices, workflowChoice(name, cat.Profiles[name]))
					}
				}
			}
		}
	}

	var cand *intake.Plan
	profileRev := false
	if change.Workflow != nil && len(base.Issues) > 0 {
		pin := func(is *intake.Issue) { // a default that its repository does not offer runs unpinned
			is.Profile = *change.Workflow
			if s.Catalogue != nil {
				if cat, err := s.Catalogue.Get(ctx, p, base.Home(*is), onBehalfOf); err == nil && is.Profile == cat.DefaultWorkflow && !cat.Profiles[is.Profile].Offered {
					is.Profile = ""
				}
			}
		}
		edited := change.edit(base, pin)
		if !slices.EqualFunc(base.Issues, edited.Issues, func(a, b intake.Issue) bool { return a.Profile == b.Profile }) {
			if len(filed) > 0 || umbrella > 0 {
				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
			}
			cand, profileRev = edited, true
		}
	}

	plan, err := s.validateStoredPlanFor(ctx, p, onBehalfOf, base, row.Hash, cand, profileRev, storedArgs.Draft, surface)
	if err != nil {
		return planChecked{}, handoffDraft{}, err
	}
	if change.Outcome != nil && len(plan.Issues) > 0 {
		want := intake.NormalizeOutcome(strings.TrimSpace(*change.Outcome))
		if !intake.ValidOutcome(want) {
			return planChecked{}, handoffDraft{}, toolError("invalid_arguments: outcome is change, plan-first, review or report")
		}
		edited := change.edit(plan, func(is *intake.Issue) { is.Outcome = want })
		if !slices.EqualFunc(plan.Issues, edited.Issues, func(a, b intake.Issue) bool {
			return intake.NormalizeOutcome(a.Outcome) == intake.NormalizeOutcome(b.Outcome)
		}) {
			if len(filed) > 0 || umbrella > 0 {
				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
			}
			plan, err = s.validateStoredPlanFor(ctx, p, onBehalfOf, plan, plan.Hash, edited, false, storedArgs.Draft, surface)
			if err != nil {
				return planChecked{}, handoffDraft{}, err
			}
		}
	}
	plan.Budget.StepUpCeilingUSD = 0
	if goesInProject && len(filed) == 0 && umbrella == 0 { // once filed (or umbrella created), what the person approved stays
		if plan, err = s.priced(ctx, p, plan); err != nil {
			return planChecked{}, handoffDraft{}, err
		}
	}
	if len(catProfiles) > 0 {
		activeName := catDefault
		if len(plan.Issues) > 0 && plan.Issues[0].Profile != "" {
			activeName = plan.Issues[0].Profile
		}
		if pr, ok := catProfiles[activeName]; ok {
			ac := workflowChoice(activeName, pr)
			if !goesInProject {
				_, plan.Budget.StepUpCeilingUSD = s.planCost(plan, ac)
			}
			activeChoice = &ac
		}
	}
	if err := s.saveHandoff(ctx, row.ID, row.Principal, storedArgs, plan, row.CreatedAt, row.ExpiresAt); err != nil {
		return planChecked{}, handoffDraft{}, err
	}

	canStart, why := false, startSponsored
	var approval *projectwire.Plan
	switch {
	case p.Sponsored:
	case inProject(project, plan):
		a, no, err := s.approval(ctx, p, plan, project, filed)
		if err != nil {
			return planChecked{}, handoffDraft{}, err
		}
		canStart = no == "" && (a.Label != "" || a.Started)
		why = no
		if !canStart && why == "" {
			why = startNotMaintainer
		}
		approval, starter = &a, nil // each repository of it says who may start its issues
	default:
		canStart, why = s.canStart(ctx, p, plan.Repository)
	}
	checked := planChecked{
		Plan:        plan,
		Hash:        plan.Hash,
		CanStart:    canStart,
		CanStartWhy: why,
		Maintainer:  maintainer,
		Starter:     starter,
	}
	if s.choices.first(plan.Hash) {
		s.countChoices(ctx, plan, surface)
	}
	draft := handoffDraft{
		Repository:      plan.Repository,
		WholePlans:      s.wholePlans(),
		Workflows:       workflows,
		WorkflowChoices: workflowChoices,
		DefaultChoice:   defaultChoice,
		ActiveChoice:    activeChoice,
		Project:         project,
		Filed:           filed,
		Approval:        approval,
	}
	if len(plan.Issues) > 0 {
		draft.Title = plan.Issues[0].Title
		draft.Body = plan.Issues[0].Body
	}
	if draft.WholePlans && len(plan.Issues) > 0 {
		draft.Issues = make([]handoffIssue, 0, len(plan.Issues))
		for i, is := range plan.Issues {
			idx := is.Index
			if idx == 0 {
				idx = i + 1
			}
			draft.Issues = append(draft.Issues, handoffIssue{
				Index:      idx,
				Repository: is.Repository,
				Title:      is.Title,
				Body:       is.Body,
				DependsOn:  slices.Clone(is.DependsOn),
			})
		}
	}
	return checked, draft, nil
}

// StartIssueRequest is the issue POST /api/handoffs/{id}/start files on GitHub for a linked viewer.
type StartIssueRequest struct {
	Repository string
	Title      string
	Body       string
	Labels     []string
	Viewer     string
	Principal  string
}

// StartIssueResult is the filed GitHub issue's number and URL, and when GitHub took it.
type StartIssueResult struct {
	Number    int       `json:"issue"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"-"`
}

// IssueRef names one issue of one repository.
type IssueRef struct {
	Repository string // owner/name
	Number     int
}

// String is the reference as GitHub writes it: owner/name#12.
func (r IssueRef) String() string { return fmt.Sprintf("%s#%d", r.Repository, r.Number) }

// IssueLinks is an issue of a project, and the issues it waits for.
type IssueLinks struct {
	IssueRef
	BlockedBy []IssueRef
}

// IssueStarter files a handoff's issue on GitHub and applies its labels for a linked viewer. FindIssue is
// the newest issue titled title that it filed on repository since since: GitHub can take an issue, and its
// answer never arrive.
//
// LinkIssues puts issues, all of one GitHub owner, under umbrella, and marks each as blocked by those it waits
// for. It adds only the links that are missing, so a call that failed or was cut short is made again.
//
// EditedIssue is the first of issues whose title or text someone changed after it was filed.
type IssueStarter interface {
	StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error)
	FindIssue(ctx context.Context, repository, title string, since time.Time) (issue StartIssueResult, ok bool, err error)
	LinkIssues(ctx context.Context, umbrella IssueRef, issues []IssueLinks) error
	EditedIssue(ctx context.Context, issues []IssueRef) (issue IssueRef, edited bool, err error)
}

// HandoffStartRecorder records a web start, so the factory can confirm the App's factory/ready on the
// issue it filed (broker-confirmed handoff), and keeps which slices of a plan are filed, so that a plan
// is filed once however often it is started. *store.Store implements it.
type HandoffStartRecorder interface {
	RecordHandoffStart(ctx context.Context, h store.HandoffStart) error
	FiledSlices(ctx context.Context, handoff string) ([]store.FiledSlice, error)
	ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error)
	ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error
	RecordHandoffSlice(ctx context.Context, handoff string, f store.FiledSlice, now time.Time) error
	RecordSlicesStarted(ctx context.Context, handoff string, slices []int) error
}

type handoffCreateResponse struct {
	handoffResult
	Repository string `json:"repository,omitempty"`
	Title      string `json:"title,omitempty"`
	Body       string `json:"body,omitempty"`
}

type handoffCheckResponse struct {
	handoffChecked
	ID       string `json:"id"`
	Workflow string `json:"workflow"`
	Text     string `json:"text"`
	Linked   bool   `json:"linked"`
}

type handoffStartIssue struct {
	Index int `json:"index"`
	// Repository is where it is filed when that is not the plan's own repository.
	Repository string   `json:"repository,omitempty"`
	Issue      int      `json:"issue"`
	URL        string   `json:"url"`
	Labels     []string `json:"labels"`
	// Link is the issue's link under the handoff's project: linked or project_link_failed.
	// Absent when the handoff names no project.
	Link string `json:"link,omitempty"`
}

type handoffStartResponse struct {
	Repository string              `json:"repository"`
	Issue      int                 `json:"issue"`
	URL        string              `json:"url"`
	Labels     []string            `json:"labels"`
	Viewer     string              `json:"viewer"`
	Issues     []handoffStartIssue `json:"issues,omitempty"`
	// Link is the first issue's link; Project is the handoff's project, with the umbrella's URL
	// to link an issue under it by hand. Both absent when the handoff names none.
	Link    string          `json:"link,omitempty"`
	Project *handoffProject `json:"project,omitempty"`
	// More: the start of a plan in a project needs more time than one request has. The same call, made
	// again, goes on. Issues are those filed so far, and Text says how far it is.
	More bool   `json:"more,omitempty"`
	Text string `json:"text,omitempty"`
}

// writeHandoffRefusal writes a JSON refusal {"error": code, "message": message} for the HTTP handoff routes.
func writeHandoffRefusal(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error   string `json:"error"`
		Message string `json:"message,omitempty"`
	}{Error: code, Message: message})
}

func (s *Server) writeHandoffError(w http.ResponseWriter, err error) {
	if errors.Is(err, errHandoffExpired) {
		writeHandoffRefusal(w, http.StatusNotFound, "handoff_expired", err.Error())
		return
	}
	if ref, ok := asRefusal(err); ok {
		status := http.StatusBadRequest
		switch ref.Reason {
		case intake.ReasonNotLinked, intake.ReasonNoWrite, intake.ReasonRepositoryNotAllowed,
			intake.NotMaintainer, intake.ReasonPrivateRepository:
			status = http.StatusForbidden
		case intake.ReasonPlanChanged:
			status = http.StatusConflict
		case intake.ReasonDailyPlansReached:
			status = http.StatusTooManyRequests
		case intake.ReasonPlannerTimeout, intake.ReasonPlannerUnavailable,
			intake.ReasonRepositoryUnverified, intake.CatalogueUnavailable:
			status = http.StatusServiceUnavailable
		}
		writeHandoffRefusal(w, status, ref.Reason, ref.Sentence)
		return
	}
	var te toolError
	if errors.As(err, &te) {
		msg := te.Error()
		if msg == noPlannerLine {
			writeHandoffRefusal(w, http.StatusServiceUnavailable, "planner_unavailable", msg)
			return
		}
		code := "invalid_arguments"
		if prefix, _, ok := strings.Cut(msg, ":"); ok && prefix != "" && !strings.ContainsAny(prefix, " \t\n") {
			code = prefix
		}
		status := http.StatusBadRequest
		if st := handoffProjectStatus(te); st != 0 {
			status = st
		} else if code == planFiled {
			status = http.StatusConflict
		}
		writeHandoffRefusal(w, status, code, msg)
		return
	}
	s.log().Warn("handoff route failed", "err", err)
	writeHandoffRefusal(w, http.StatusInternalServerError, "unavailable", "Planning is unavailable right now.")
}

func (s *Server) viewerGitHubLogin(ctx context.Context, p authn.Principal, repository string) (string, error) {
	if s.Identity == nil {
		return "", nil
	}
	lctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := s.Identity.Login(lctx, p.Sub, repository)
	if errors.Is(err, repoaccess.ErrNoRepository) {
		return "", nil
	}
	return login, err
}

// handoffCreateRoute is POST /api/handoffs: member-authenticated planning over the handoff engine.
// handoffRepositoriesRoute is GET /api/handoffs/repositories: the repositories the planner serves for
// the caller (planRepositories), for the New task picker (developer review gap 9). A factory that
// does not answer leaves the list empty: the picker then offers the rooms' repositories, as before.
// The local human under human.mode local is answered from the broker's own factory token (D33).
func (s *Server) handoffRepositoriesRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	repos, err := s.planRepositories(ctx, p)
	switch {
	case errors.Is(err, errCatalogueUnconfigured): // D33: say what to configure, once per load
		s.log().Warn("served repositories unreadable under human.mode local: the picker offers the rooms' repositories",
			"err", err, "fix", localSkillsMessage)
		repos = nil
	case err != nil:
		s.log().Warn("served repositories unreadable: the picker offers the rooms' repositories", "err", err)
		repos = nil
	}
	if repos == nil {
		repos = []string{}
	} else if spelled := s.repoSpellings(ctx, p); len(spelled) > 0 {
		for i, r := range repos { // the picker shows the configured spelling; matching stays case-insensitive
			if n, ok := spelled[strings.ToLower(r)]; ok {
				repos[i] = n
			}
		}
	}
	writeJSON(w, struct {
		Repositories []string `json:"repositories"`
	}{repos})
}

func (s *Server) handoffCreateRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpBody))
	if err != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: request body is unreadable or too large")
		return
	}
	ctx, cancel := mcpContext(r)
	defer cancel()
	out, err := s.handoffTool(ctx, p, raw)
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	var data any
	switch v := out.(type) {
	case blockResult:
		data = v.data
	case viewResult:
		data = v.data
	default:
		s.writeHandoffError(w, errors.New("humanapi: unexpected handoff result"))
		return
	}
	hr, ok := data.(handoffResult)
	if !ok {
		s.writeHandoffError(w, errors.New("humanapi: unexpected handoff data"))
		return
	}
	resp := handoffCreateResponse{handoffResult: hr}
	if s.Handoffs != nil {
		if row, gerr := s.Handoffs.GetHandoff(ctx, hr.ID, s.handoffNow()); gerr == nil {
			var pl intake.Plan
			if json.Unmarshal(row.Plan, &pl) == nil {
				resp.Repository = pl.Repository
				if len(pl.Issues) > 0 {
					resp.Title = pl.Issues[0].Title
					resp.Body = pl.Issues[0].Body
				}
			}
		}
	}
	writeJSON(w, resp)
}

// handoffCheckRoute is POST /api/handoffs/{id}/check: re-validates a stored handoff with optional
// workflow pin and outcome (plan-first / change).
func (s *Server) handoffCheckRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: handoff id is required")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: request body is unreadable or too large")
		return
	}
	var in handoffChange
	if len(strings.TrimSpace(string(raw))) > 0 {
		if mcpwire.DecodeArgs(raw, &in) != nil {
			writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: only {issue, workflow, outcome} are taken")
			return
		}
	}
	ctx, cancel := mcpContext(r)
	defer cancel()
	checked, draft, err := s.handoffCheckFor(ctx, p, id, in, "")
	if err == nil && r.URL.Query().Get("projects") == "" && inProject(nil, checked.Plan) {
		err = errUpdateMaku(s.planPage(id))
	}
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	text, wf, err := s.planText(ctx, p, "", checked.Plan, false)
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	linked := checked.CanStart
	if !linked && checked.CanStartWhy != startNotLinked {
		if login, lerr := s.viewerGitHubLogin(ctx, p, draft.Repository); lerr == nil && login != "" {
			linked = true
		}
	}
	checked = webStartable(checked)
	out := newHandoffChecked(checked, draft)
	out.Tip = s.startTip(ctx, p, draft.Repository)
	writeJSON(w, handoffCheckResponse{
		handoffChecked: out,
		ID:             id,
		Workflow:       wf,
		Text:           text,
		Linked:         linked,
	})
}

// notMaintainerStart is the web start's refusal for a caller who maintains no repository it starts on.
const notMaintainerStart = "Only a maintainer of this repository can start a task. File the issue on GitHub and ask a maintainer to label it factory/ready."

// webStartable holds the web Start to the factory's own rule: the factory starts a web start's task
// only for a maintainer, or a writer where access.start: write is in effect (broker-confirmed
// handoff), so a caller the catalogue names as neither is offered no Start, rather than an issue the
// factory publicly refuses. An unread catalogue (nil) leaves the factory to decide.
func webStartable(c planChecked) planChecked {
	if c.CanStart && c.Starter != nil && !*c.Starter {
		c.CanStart, c.CanStartWhy = false, startNotMaintainer
	}
	return c
}

// handoffStartRoute is POST /api/handoffs/{id}/start: files the checked handoff's issue on GitHub
// through the factory App for the viewer's linked GitHub identity, applies its workflow, outcome and
// factory/ready labels, and records the start, which the factory's intake confirms the App's label
// against (broker-confirmed handoff).
type handoffStartIn struct {
	Hash     string        `json:"hash,omitempty"`
	Workflow *string       `json:"workflow,omitempty"`
	Outcome  *string       `json:"outcome,omitempty"`
	work     time.Duration // how long this press files the issues of a project, startWork when zero
}
type startRefusal struct {
	err           error
	status        int
	code, message string
}

func startRefused(status int, code, message string) *startRefusal {
	return &startRefusal{status: status, code: code, message: message}
}

func (s *Server) handoffStartRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: handoff id is required")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: request body is unreadable or too large")
		return
	}
	var in handoffStartIn
	if len(strings.TrimSpace(string(raw))) > 0 && mcpwire.DecodeArgs(raw, &in) != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: only {hash, workflow, outcome} are taken")
		return
	}
	in.work = pageWork
	ctx, cancel := mcpContext(r)
	defer cancel()
	resp, no := s.startHandoff(ctx, p, id, in)
	switch {
	case no != nil && no.err != nil:
		s.writeHandoffError(w, no.err)
	case no != nil:
		writeHandoffRefusal(w, no.status, no.code, no.message)
	default:
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, resp)
	}
}

func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string, in handoffStartIn) (handoffStartResponse, *startRefusal) {
	checked, draft, err := s.handoffCheckFor(ctx, p, id, handoffChange{Workflow: in.Workflow, Outcome: in.Outcome}, "")
	if err != nil {
		return handoffStartResponse{}, &startRefusal{err: err}
	}
	if in.Hash != "" && in.Hash != checked.Hash {
		ref := intake.ReasonRefusal(intake.ReasonPlanChanged)
		return handoffStartResponse{}, startRefused(http.StatusConflict, ref.Reason, ref.Sentence)
	}
	if len(checked.Plan.Issues) == 0 {
		return handoffStartResponse{}, startRefused(http.StatusBadRequest, "invalid_plan", "the plan has no issue to file")
	}
	checked = webStartable(checked)
	login, lerr := s.viewerGitHubLogin(ctx, p, draft.Repository)
	if lerr != nil {
		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, startUnverified, "GitHub access could not be verified right now.")
	}
	if login == "" {
		return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotLinked, "Link your GitHub account before starting a task.")
	}
	if !checked.CanStart {
		switch checked.CanStartWhy {
		case startNotLinked:
			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotLinked, "Link your GitHub account before starting a task.")
		case startNoWrite:
			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNoWrite, "You do not have write access to this repository on GitHub.")
		case startNotOffered:
			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotOffered, "Starting tasks from here is not offered on this repository.")
		case startAccessUnwired, startUnverified:
			return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, checked.CanStartWhy, "GitHub access could not be verified right now.")
		case startNotMaintainer:
			text := notMaintainerStart
			if draft.Approval != nil {
				text = strings.Join(draft.Approval.Does, " ")
			}
			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotMaintainer, text)
		default:
			return handoffStartResponse{}, startRefused(http.StatusForbidden, checked.CanStartWhy, "Starting tasks from here is not allowed.")
		}
	}
	st := &planStart{id: id, by: p, login: login, stepUpShown: stepUpShown(checked.Plan, 0), plan: checked.Plan, draft: draft,
		toFile: slicesToFile(draft, checked.Plan), filed: map[int]int{}, toStart: map[int]bool{}, work: cmp.Or(in.work, startWork)}
	for i, is := range st.toFile {
		d, err := s.checkFinalDraft(ctx, is.Title, is.Body)
		if err != nil {
			return handoffStartResponse{}, &startRefusal{err: err}
		}
		st.toFile[i].Title, st.toFile[i].Body = d.Title, d.Body
	}
	if s.IssueStarter == nil || s.HandoffStarts == nil {
		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "Starting tasks from the web UI is not configured on this broker.")
	}
	for _, f := range draft.Filed {
		st.filed[f.Index], st.toStart[f.Index] = f.Issue, f.ToStart
	}
	if draft.Approval != nil {
		return s.startInProject(ctx, st)
	}
	results := make([]handoffStartIssue, 0, len(st.toFile))
	for _, is := range st.toFile {
		res, no := s.fileSlice(ctx, st, is)
		if no != nil {
			return handoffStartResponse{}, no
		}
		st.filed[is.Index] = res.Issue
		results = append(results, res)
	}
	resp := handoffStartResponse{
		Repository: draft.Repository,
		Issue:      results[0].Issue,
		URL:        results[0].URL,
		Labels:     results[0].Labels,
		Viewer:     login,
		Link:       results[0].Link,
		Project:    draft.Project,
	}
	if len(results) > 1 {
		resp.Issues = results
	}
	return resp, nil
}

// sameOnBehalf is whether a and b name the same chat user, in either form; an identity that does
// not parse is never the same (fail closed).
func sameOnBehalf(a, b string) bool {
	x, errA := sponsored.ParseChatIdentity(a)
	y, errB := sponsored.ParseChatIdentity(b)
	return errA == nil && errB == nil && x == y
}
