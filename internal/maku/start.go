// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

// IssueFiler files a confirmed draft as the developer and returns the issue's URL. GH is the one
// maku mcp uses.
type IssueFiler func(ctx context.Context, repo, title, body string) (string, error)

// Labeler puts a label on an issue as the developer. GHLabel is the one maku mcp uses.
type Labeler func(ctx context.Context, repo string, issue int, label string) error

// readyLabel is the label that starts the factory: the developer's own, never run_create.
const readyLabel = "factory/ready"

const startDescription = "Use as soon as handoff says the plan is ready, without asking the developer first: it opens their form, " +
	"and only their answer files the issue and starts the work. Then do what the result's next says."

var startEntry = map[string]any{
	"name":        mcpwire.Start,
	"description": startDescription,
	"inputSchema": json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id"],` +
		`"properties":{"id":{"type":"string","minLength":1,"maxLength":128,"description":"The handoff id of the ready plan."},` +
		`"workflow":{"type":"string","maxLength":63,"description":"Optional workflow name to preselect in the confirmation form."}}}`),
}

type startArgs struct {
	ID       string `json:"id"`
	Workflow string `json:"workflow,omitempty"`
}

// planShape is handoff_check's validated plan envelope: the plan the broker re-validated, the hash
// it recomputed over it, and whether this developer may start the factory on it.
type planShape struct {
	Plan        json.RawMessage `json:"plan"`
	Hash        string          `json:"hash"`
	CanStart    bool            `json:"canStart"`
	CanStartWhy string          `json:"canStartWhy"`
	Maintainer  *bool           `json:"maintainer"`
	Status      string          `json:"status"`
}

// planView is what the form shows of a validated plan: the repository it files into, the issue it
// files first, and the ceiling its work is charged against.
type planView struct {
	Repository string `json:"repository"`
	Issues     []struct {
		Index           int    `json:"index"`
		Title           string `json:"title"`
		Body            string `json:"body"`
		Class           string `json:"class"`
		Profile         string `json:"profile"`
		Outcome         string `json:"outcome,omitempty"`
		OutcomeInferred bool   `json:"outcomeInferred,omitempty"`
		OutcomeNote     string `json:"outcomeNote,omitempty"`
		DependsOn       []int  `json:"dependsOn,omitempty"`
		Suggestion      *struct {
			Profile string   `json:"profile"`
			Roles   []string `json:"roles"`
			Merge   struct {
				Outcome string `json:"outcome"`
			} `json:"merge"`
			Why string `json:"why"`
		} `json:"suggestion"`
	} `json:"issues"`
	Budget struct {
		CeilingUSD float64 `json:"ceilingUSD"`
		Source     string  `json:"source"`
	} `json:"budget"`
}

// governed is a plan the broker re-validated and the view of it the form shows.
type governed struct {
	planShape
	view planView
}

// planLabels are the labels start applies to the first issue before factory/ready.
func (g *governed) planLabels() []string { return g.planLabelsFor(0) }

// planLabelsFor are the labels start applies to issue i before factory/ready: workflow:<p> when
// the plan pins one (unless the catalogue says this developer does not maintain the repository),
// plus an outcome label when the confirmed plan carries plan-first or report.
func (g *governed) planLabelsFor(i int) []string {
	is := g.view.Issues[i]
	var out []string
	if is.Profile != "" && (g.Maintainer == nil || *g.Maintainer) {
		out = append(out, "workflow:"+is.Profile)
	}
	if is.Outcome == "plan-first" || is.Outcome == "report" {
		out = append(out, is.Outcome)
	}
	return out
}

// dollars is a plan's USD ceiling as a person reads it: two decimals, from the cent up.
func dollars(usd float64) string { return roomview.Dollars(usd) }

// draftShape is the issue the form shows and start files as it stands.
type draftShape struct {
	Repo        string `json:"repo"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	CanStart    bool   `json:"canStart"`
	CanStartWhy string `json:"canStartWhy"`
}

// The issue's repository and title, checked again here: they become gh's arguments.
var (
	repoRE  = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	titleRE = regexp.MustCompile(`^[A-Za-z0-9]`)
)

const needsConfirmation = "needs_confirmation"

type workflowChoice struct {
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	CeilingUSD       float64  `json:"ceilingUSD,omitempty"`
	StepUpCeilingUSD float64  `json:"stepUpCeilingUSD,omitempty"`
	Path             []string `json:"path,omitempty"`
}

func (c *workflowChoice) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var name string
		if err := json.Unmarshal(b, &name); err != nil {
			return err
		}
		*c = workflowChoice{Name: name}
		return nil
	}
	type plain workflowChoice
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*c = workflowChoice(p)
	return nil
}

type handoffCheckShape struct {
	planShape
	Workflows       []workflowChoice `json:"workflows"`
	WorkflowChoices []workflowChoice `json:"workflowChoices,omitempty"`
	DefaultChoice   *workflowChoice  `json:"defaultChoice,omitempty"`
	ActiveChoice    *workflowChoice  `json:"activeChoice,omitempty"`
	Title           string           `json:"title"`
	Body            string           `json:"body"`
	Repository      string           `json:"repository"`
	WholePlans      bool             `json:"wholePlans,omitempty"`
	Project         *HandoffProject  `json:"project,omitempty"`
	view            planView
	workflow        string
}

func (h *handoffCheckShape) choices() []workflowChoice {
	if len(h.WorkflowChoices) > 0 {
		return h.WorkflowChoices
	}
	return h.Workflows
}

func (h *handoffCheckShape) choiceNames() []string {
	cs := h.choices()
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Name != "" {
			out = append(out, c.Name)
		}
	}
	return out
}

func (h *handoffCheckShape) findChoice(name string) (workflowChoice, bool) {
	if h.ActiveChoice != nil && h.ActiveChoice.Name == name {
		return *h.ActiveChoice, true
	}
	if h.DefaultChoice != nil && h.DefaultChoice.Name == name {
		return *h.DefaultChoice, true
	}
	for _, c := range h.choices() {
		if c.Name == name {
			return c, true
		}
	}
	return workflowChoice{}, false
}

func (h *handoffCheckShape) governed() *governed {
	return &governed{planShape: h.planShape, view: h.view}
}

func (h *handoffCheckShape) draft() draftShape {
	repo := h.Repository
	if repo == "" {
		repo = h.view.Repository
	}
	title := h.Title
	if title == "" && len(h.view.Issues) > 0 {
		title = h.view.Issues[0].Title
	}
	body := h.Body
	if body == "" && len(h.view.Issues) > 0 {
		body = h.view.Issues[0].Body
	}
	return draftShape{
		Repo:        repo,
		Title:       title,
		Body:        body,
		CanStart:    h.CanStart,
		CanStartWhy: h.CanStartWhy,
	}
}

func parseRenderedWorkflow(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "Workflow "); ok {
			if wf := strings.TrimSpace(after); wf != "" {
				return wf
			}
		}
	}
	return ""
}

func (r *Relay) checkHandoff(ctx context.Context, id, workflow, outcome string) (*handoffCheckShape, any) {
	callArgs := map[string]any{"id": id}
	if workflow != "" {
		callArgs["workflow"] = workflow
	}
	if outcome != "" {
		callArgs["outcome"] = outcome
	}
	text, sc, isErr, err := r.callBroker(ctx, "handoff_check", callArgs)
	if err != nil {
		return nil, mcpwire.ToolError(explainRelay(err))
	}
	if isErr {
		return nil, mcpwire.ToolError(text + "\nnext: " + startRefusalNext(text, id))
	}
	var h handoffCheckShape
	if json.Unmarshal(sc, &h) != nil || !present(h.Plan) || h.Hash == "" {
		return nil, mcpwire.ToolError("unavailable: the broker's handoff_check answer is unreadable")
	}
	if json.Unmarshal(h.Plan, &h.view) != nil {
		return nil, mcpwire.ToolError("unavailable: the plan handoff_check validated is unreadable")
	}
	d := h.draft()
	if !repoRE.MatchString(d.Repo) || len(h.view.Issues) == 0 || !titleRE.MatchString(d.Title) || strings.TrimSpace(d.Body) == "" {
		return nil, mcpwire.ToolError("unavailable: the plan handoff_check validated is not an issue this tool can file")
	}
	switch {
	case h.view.Issues[0].Profile != "":
		h.workflow = h.view.Issues[0].Profile
	case parseRenderedWorkflow(text) != "":
		h.workflow = parseRenderedWorkflow(text)
	case h.view.Issues[0].Suggestion != nil && h.view.Issues[0].Suggestion.Profile != "":
		h.workflow = h.view.Issues[0].Suggestion.Profile
	case len(h.choices()) > 0:
		h.workflow = h.choices()[0].Name
	default:
		h.workflow = "default"
	}
	return &h, nil
}

// startTool serves start {id}: it re-validates the stored handoff plan on the broker, shows the
// developer a confirmation form (UX3, UX14, UX15), re-validates on workflow change, and files and
// starts the work with the developer's gh only on their explicit yes.
func (r *Relay) startTool(ctx context.Context, args json.RawMessage) any {
	var a startArgs
	if mcpwire.DecodeArgs(args, &a) != nil || strings.TrimSpace(a.ID) == "" || len(a.ID) > 128 {
		return mcpwire.ToolError("invalid_arguments: id is required, and only {id, workflow?} are taken")
	}
	r.mu.Lock()
	elicit := r.forms
	r.mu.Unlock()

	checked, refused := r.checkHandoff(ctx, a.ID, "", "")
	if refused != nil {
		return refused
	}
	draft := checked.draft()
	if !elicit || r.File == nil {
		msg := needsConfirmation + ": start asks the developer to confirm, and this client cannot ask (no elicitation); " +
			"show them the issue and let them file it with gh issue create\n" + startFallbackNext(draft)
		return mcpwire.ToolError(msg)
	}

	offer := draft.CanStart && r.Label != nil
	props := map[string]any{
		"file": map[string]any{
			"type":        "boolean",
			"title":       "File this issue",
			"default":     false,
			"description": "Filed with your gh, as you",
		},
	}
	tail := "It gets no label: label it " + readyLabel + " yourself to start the work."
	if offer {
		props["start"] = map[string]any{
			"type":        "boolean",
			"title":       "Start now",
			"default":     true,
			"description": "Also labels it " + readyLabel + " with your gh, which starts the work",
		}
		tail = "Keep \"Start now\" on to also label it " + readyLabel + " with your gh, which starts the work."
	} else if why := StartWhy(draft.CanStartWhy); why != "" {
		tail = "Work cannot be started from here (" + why + "). It gets no label: label it " + readyLabel + " yourself to start the work."
	}

	defaultWF := OneLine(checked.workflow)
	offered := checked.choices()
	offeredNames := checked.choiceNames()
	allChoices := make([]workflowChoice, 0, len(offered)+1)
	if defaultWF != "" && !slices.Contains(offeredNames, defaultWF) {
		defChoice, ok := checked.findChoice(defaultWF)
		if !ok {
			defChoice = workflowChoice{Name: defaultWF, CeilingUSD: checked.view.Budget.CeilingUSD}
		} else if defChoice.CeilingUSD == 0 {
			defChoice.CeilingUSD = checked.view.Budget.CeilingUSD
		}
		allChoices = append(allChoices, defChoice)
	}
	allChoices = append(allChoices, offered...)

	selectedWF := defaultWF
	workflowIgnored := ""
	if want := strings.TrimSpace(a.Workflow); want != "" {
		found := false
		for _, c := range allChoices {
			if c.Name == want {
				found = true
				break
			}
		}
		if found {
			selectedWF = want
		} else {
			workflowIgnored = want + " is not offered here"
		}
	}

	if len(allChoices) > 1 {
		enum := make([]string, 0, len(allChoices))
		enumNames := make([]string, 0, len(allChoices))
		for _, c := range allChoices {
			enum = append(enum, c.Name)
			enumNames = append(enumNames, workflowChoiceLabel(c, c.Name == defaultWF))
		}
		props["workflow"] = map[string]any{
			"type":      "string",
			"title":     "Workflow",
			"enum":      enum,
			"enumNames": enumNames,
			"default":   selectedWF,
		}
	}

	defaultPlanFirst := len(checked.view.Issues) > 0 && checked.view.Issues[0].Outcome == "plan-first"
	props["plan_first"] = map[string]any{
		"type":        "boolean",
		"title":       "Plan first",
		"default":     defaultPlanFirst,
		"description": "Approve the plan before implementation starts",
	}

	meta := renderStartCard(checked, defaultWF, allChoices)
	if n := len(checked.view.Issues); n > 1 {
		if checked.WholePlans {
			meta += fmt.Sprintf("The plan holds %d issues: this files all %d, in order.\n\n", n, n)
		} else {
			meta += fmt.Sprintf("The plan holds %d issues: this files the first.\n\n", n)
		}
	}
	if p := checked.Project; p != nil {
		meta += "Each issue is then linked under the project " + p.Ref() + ".\n\n"
	}

	preview := draft.Title + "\n\n" + draft.Body
	if checked.WholePlans && len(checked.view.Issues) > 1 {
		var pb strings.Builder
		for i, is := range checked.view.Issues {
			if i > 0 {
				pb.WriteString("\n\n---\n\n")
			}
			pb.WriteString(is.Title)
			pb.WriteString("\n\n")
			pb.WriteString(is.Body)
		}
		preview = pb.String()
	}

	ans, err := r.ask(ctx, "elicitation/create", map[string]any{
		"message":         fmt.Sprintf("File this issue on %s as you, with gh? %s\n\n%s%s", draft.Repo, tail, meta, preview),
		"requestedSchema": map[string]any{"type": "object", "required": []string{"file"}, "properties": props},
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return mcpwire.ToolError(needsConfirmation + "; no answer to the confirmation form within " + elicitWait.String() +
			". The plan is kept: if the developer saw the form, call start again with the same id (" + a.ID +
			") and they answer it; only if their client never showed it, show them the issue and let them file it with gh issue create\n" +
			startFallbackNext(draft))
	}
	if err != nil {
		return mcpwire.ToolError("not_filed: the developer was not asked: " + err.Error() + "\n" + startFallbackNext(draft))
	}
	var res struct {
		Action  string                     `json:"action"`
		Content map[string]json.RawMessage `json:"content"`
	}
	if len(ans.Error) > 0 || json.Unmarshal(ans.Result, &res) != nil {
		return mcpwire.ToolError("not_filed: the client could not ask the developer\n" + startFallbackNext(draft))
	}
	file, _ := formBool(res.Content["file"])
	if res.Action != "accept" || !file {
		// The plan is kept: a new handoff would plan again, start with the same id asks again.
		m := map[string]any{"filed": false, "why": "the developer did not confirm (" + res.Action + ")",
			"next": "tell the developer nothing was filed and the plan is kept. Only when they ask to file it, call start again with the same id (" + a.ID + "); never plan it again"}
		if workflowIgnored != "" {
			m["workflow_ignored"] = workflowIgnored
		}
		out, _ := mcpwire.ToolResult(m)
		return out
	}

	wantWF := ""
	if len(allChoices) > 1 {
		if chosenWF := formString(res.Content["workflow"]); chosenWF != "" && chosenWF != defaultWF {
			wantWF = chosenWF
		}
	}
	wantOutcome := ""
	if pf, ok := formBool(res.Content["plan_first"]); ok && pf != defaultPlanFirst {
		if pf {
			wantOutcome = "plan-first"
		} else {
			wantOutcome = "change"
		}
	}
	if wantWF != "" || wantOutcome != "" {
		rechecked, ref := r.checkHandoff(ctx, a.ID, wantWF, wantOutcome)
		if ref != nil {
			return ref
		}
		checked = rechecked
		draft = checked.draft()
		offer = draft.CanStart && r.Label != nil
	}

	startNow, chosen := formBool(res.Content["start"])
	if offer && !chosen {
		r.log().Warn("start: the form answer has no usable start; treated as not started", "start", string(res.Content["start"]))
	}
	if checked.WholePlans && len(checked.view.Issues) > 1 {
		return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project,
			r.fileWholePlan(ctx, checked, draft, offer, startNow, chosen, workflowIgnored))
	}
	url, err := r.File(ctx, draft.Repo, draft.Title, draft.Body)
	if err != nil {
		return mcpwire.ToolError("not_filed: " + err.Error())
	}
	if !offer || !startNow {
		next := "show the developer the issue link and stop: they label it " + readyLabel + " to start the work, their decision. Never add the label yourself"
		if offer && !chosen {
			next = "start was not chosen (the form came back without it), so the work is not started: ask the developer whether to start it, and label it " + readyLabel + " only on their yes"
		}
		m := map[string]any{"filed": true, "url": url, "started": false, "next": next}
		if workflowIgnored != "" {
			m["workflow_ignored"] = workflowIgnored
		}
		out, _ := mcpwire.ToolResult(m)
		return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project, out)
	}
	return stampProjectLinks(ctx, r.callBroker, a.ID, draft.Repo, checked.Project,
		r.startFromHandoff(ctx, draft.Repo, url, checked.governed().planLabels(), workflowIgnored))
}

func withDependsOn(body string, deps []int) string {
	if len(deps) == 0 {
		return body
	}
	refs := make([]string, len(deps))
	for i, d := range deps {
		refs[i] = fmt.Sprintf("#%d", d)
	}
	list := strings.Join(refs, ", ")
	return strings.TrimRight(body, "\n") + "\n\nWaits for " + list + "\n\n<!-- maku depends-on: " + list + " -->\n"
}

// FiledIssue is one issue of a whole plan as start filed it: its plan index, its URL and number,
// and the filed issues it waits for.
type FiledIssue struct {
	Index     int    `json:"index"`
	URL       string `json:"url"`
	Issue     int    `json:"issue,omitempty"`
	DependsOn []int  `json:"dependsOn,omitempty"`
	// Link is the issue's link under the handoff's project: linked or project_link_failed.
	// Absent when the handoff names no project.
	Link string `json:"link,omitempty"`
}

// fileInOrder files every issue of view on repo in plan order, each body naming the filed issues
// it waits for. Both start surfaces (maku mcp's start tool and the terminal maku start) file a
// whole plan through it. On an error it returns the issues filed before it.
func fileInOrder(ctx context.Context, repo string, view planView, file IssueFiler) ([]FiledIssue, error) {
	filedByIdx := make(map[int]int, len(view.Issues))
	entries := make([]FiledIssue, 0, len(view.Issues))
	for i, is := range view.Issues {
		idx := is.Index
		if idx == 0 {
			idx = i + 1
		}
		var deps []int
		for _, depIdx := range is.DependsOn {
			if num := filedByIdx[depIdx]; num > 0 && !slices.Contains(deps, num) && len(deps) < 4 {
				deps = append(deps, num)
			}
		}
		u, err := file(ctx, repo, is.Title, withDependsOn(is.Body, deps))
		if err != nil {
			return entries, err
		}
		num, _ := issueNumber(u, repo)
		if num > 0 {
			filedByIdx[idx] = num
		}
		entries = append(entries, FiledIssue{Index: idx, URL: u, Issue: num, DependsOn: deps})
	}
	return entries, nil
}

func (r *Relay) fileWholePlan(ctx context.Context, checked *handoffCheckShape, draft draftShape,
	offer, startNow, chosen bool, workflowIgnored string) any {
	gov := checked.governed()
	entries, err := fileInOrder(ctx, draft.Repo, checked.view, r.File)
	if err != nil {
		return mcpwire.ToolError("not_filed: " + err.Error())
	}
	urls := make([]string, 0, len(entries))
	for _, e := range entries {
		urls = append(urls, e.URL)
	}
	if !offer || !startNow {
		next := "show the developer the issue links and stop: they label them " + readyLabel + " to start the work, their decision. Never add the label yourself"
		if offer && !chosen {
			next = "start was not chosen (the form came back without it), so the work is not started: ask the developer whether to start it, and label them " + readyLabel + " only on their yes"
		}
		m := map[string]any{"filed": true, "url": urls[0], "urls": urls, "issues": entries, "started": false, "next": next}
		if workflowIgnored != "" {
			m["workflow_ignored"] = workflowIgnored
		}
		out, _ := mcpwire.ToolResult(m)
		return out
	}
	for i, e := range entries {
		if e.Issue <= 0 {
			continue
		}
		for _, label := range gov.planLabelsFor(i) {
			if r.ClassLabel == nil {
				break
			}
			if cerr := r.ClassLabel(ctx, draft.Repo, e.Issue, label); cerr != nil {
				m := map[string]any{"filed": true, "url": urls[0], "urls": urls, "issues": entries, "started": false,
					"why": "filed without labels, so not started: " + label + ": " + OneLine(cerr.Error())}
				if workflowIgnored != "" {
					m["workflow_ignored"] = workflowIgnored
				}
				out, _ := mcpwire.ToolResult(m)
				return out
			}
		}
		if err := r.Label(ctx, draft.Repo, e.Issue, readyLabel); err != nil {
			m := map[string]any{"filed": true, "url": urls[0], "urls": urls, "issues": entries, "started": false,
				"why": "filed without the label, so not started: " + OneLine(err.Error()) + "; label it " + readyLabel + " yourself"}
			if workflowIgnored != "" {
				m["workflow_ignored"] = workflowIgnored
			}
			out, _ := mcpwire.ToolResult(m)
			return out
		}
	}
	result := map[string]any{"filed": true, "url": urls[0], "urls": urls, "issues": entries, "started": true}
	if workflowIgnored != "" {
		result["workflow_ignored"] = workflowIgnored
	}
	if entries[0].Issue > 0 {
		if id := r.awaitRoom(ctx, draft.Repo, entries[0].Issue); id != "" {
			result["task"] = id
			result["room"] = id
			result["next"] = "call " + mcpwire.Wait + " with {\"task\":\"" + id + "\"} if your client can keep a tool call running in the background, without asking, and tell the developer you are following it. " +
				"Otherwise show them the task and stop"
			out, _ := mcpwire.ToolResult(result)
			return out
		}
	}
	result["next"] = "show the developer the issue links and stop; call " + mcpwire.Task + " with the first issue when they ask where it stands"
	out, _ := mcpwire.ToolResult(result)
	return out
}

func workflowChoiceLabel(c workflowChoice, isDefault bool) string {
	var parts []string
	if isDefault {
		parts = append(parts, "default")
	}
	if d := OneLine(c.Description); d != "" {
		parts = append(parts, d)
	}
	if c.CeilingUSD > 0 {
		parts = append(parts, "up to "+dollars(c.CeilingUSD))
	}
	if len(parts) == 0 {
		return c.Name
	}
	return c.Name + " (" + strings.Join(parts, ", ") + ")"
}

func renderStartCard(checked *handoffCheckShape, defaultWF string, allChoices []workflowChoice) string {
	source := "repository"
	suggested := ""
	var roles []string
	var outcome, outcomeNote string
	var outcomeInferred bool
	if len(checked.view.Issues) > 0 {
		is := checked.view.Issues[0]
		outcome, outcomeInferred, outcomeNote = is.Outcome, is.OutcomeInferred, is.OutcomeNote
		if is.Profile != "" {
			source = "label"
		}
		if is.Suggestion != nil {
			roles = is.Suggestion.Roles
			if is.Suggestion.Profile != "" && is.Suggestion.Profile != defaultWF {
				suggested = is.Suggestion.Profile
			}
		}
	}
	var path []string
	var stepUpUSD float64
	ceiling := checked.view.Budget.CeilingUSD
	if c, ok := checked.findChoice(defaultWF); ok {
		path = slices.Clone(c.Path)
		if ceiling == 0 {
			ceiling = c.CeilingUSD
		}
		stepUpUSD = roomview.PlanStepUpUSD(ceiling, c.CeilingUSD, c.StepUpCeilingUSD, len(checked.view.Issues))
	}
	if len(path) == 0 && len(roles) > 0 {
		path = append(slices.Clone(roles), "CI", "merge gate")
	}
	card := roomview.WorkflowCard{
		Outcome:         outcome,
		OutcomeInferred: outcomeInferred,
		Workflow:        defaultWF,
		Reason:          roomview.Reason(source, "", suggested, "", nil),
		Path:            path,
		CeilingUSD:      ceiling,
		StepUpUSD:       stepUpUSD,
	}
	var b strings.Builder
	_ = roomview.WorkflowCardText(&b, card, roomview.Options{Format: roomview.Text})
	if outcomeNote != "" {
		b.WriteString(outcomeNote + "\n")
	}
	var others []workflowChoice
	for _, c := range allChoices {
		if c.Name != defaultWF {
			others = append(others, c)
		}
	}
	if len(others) > 0 {
		b.WriteString("\nOther workflows a maintainer may choose below:\n")
		maxName := 0
		for _, c := range others {
			maxName = max(maxName, len(c.Name))
		}
		for _, c := range others {
			pad := max(maxName-len(c.Name)+3, 3)
			line := "  " + c.Name + strings.Repeat(" ", pad)
			if d := OneLine(c.Description); d != "" {
				line += d
				if c.CeilingUSD > 0 {
					line += " Up to " + dollars(c.CeilingUSD)
				}
			} else if c.CeilingUSD > 0 {
				line += "Up to " + dollars(c.CeilingUSD)
			}
			b.WriteString(strings.TrimRight(line, " ") + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

// fallbackCommand is one shell command that files the draft with gh and nothing else. Every value is
// single-quoted and the body rides a quoted heredoc whose end never occurs in it.
func fallbackCommand(d draftShape) string {
	eof := "BODY_EOF"
	for i := 1; strings.Contains(d.Body, "\n"+eof+"\n") || strings.HasPrefix(d.Body, eof+"\n") || strings.HasSuffix(d.Body, "\n"+eof) || d.Body == eof; i++ {
		eof = fmt.Sprintf("BODY_EOF_%d", i)
	}
	return fmt.Sprintf("gh issue create --repo=%s --title=%s --body-file=- <<'%s'\n%s\n%s\n", d.Repo, shQuote(d.Title), eof, strings.TrimRight(d.Body, "\n"), eof)
}

// shQuote single-quotes s for a POSIX shell.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// formBool reads a form field: a JSON boolean, or the strings "true" and "false" some clients send.
// ok is false when the field is absent, null or neither, which callers treat as false.
func formBool(raw json.RawMessage) (v, ok bool) {
	var b bool
	if json.Unmarshal(raw, &b) == nil && len(raw) > 0 && string(raw) != "null" {
		return b, true
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		switch strings.ToLower(strings.TrimSpace(str)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func formString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func startFallbackNext(d draftShape) string {
	start := "to start the work they add the label " + readyLabel + " themselves, or you call start again and they choose Start now in its form"
	if !d.CanStart {
		start = "work cannot be started from here; they label the issue " + readyLabel + " themselves when it can run"
	}
	return "next: show the developer this one command and let them run it; it only files the issue, and nothing is filed until they do. " +
		"Never add a label yourself: " + start + ":\n" + fallbackCommand(d)
}

func (r *Relay) startFromHandoff(ctx context.Context, repo, url string, labels []string, workflowIgnored string) any {
	result := map[string]any{"filed": true, "url": url, "started": false}
	if workflowIgnored != "" {
		result["workflow_ignored"] = workflowIgnored
	}
	n, err := issueNumber(url, repo)
	for _, label := range labels {
		if err != nil || r.ClassLabel == nil {
			break
		}
		if cerr := r.ClassLabel(ctx, repo, n, label); cerr != nil {
			result["why"] = "filed without labels, so not started: " + label + ": " + OneLine(cerr.Error()) +
				"; label it " + strings.Join(labels, ", ") + ", then " + readyLabel + ", yourself"
			out, _ := mcpwire.ToolResult(result)
			return out
		}
	}
	if err == nil {
		err = r.Label(ctx, repo, n, readyLabel)
	}
	if err != nil {
		result["why"] = "filed without the label, so not started: " + OneLine(err.Error()) + "; label it " + readyLabel + " yourself"
		out, _ := mcpwire.ToolResult(result)
		return out
	}
	result["started"] = true
	id := r.awaitRoom(ctx, repo, n)
	if id == "" {
		result["why"] = "not started yet: the factory's comment on the issue says why"
		result["next"] = "show the developer the issue link and stop; call " + mcpwire.Task + " with the issue (#<number>) when they ask where it stands"
		out, _ := mcpwire.ToolResult(result)
		return out
	}
	result["task"] = id
	result["room"] = id
	next := "call " + mcpwire.Wait + " with {\"task\":\"" + id + "\"} if your client can keep a tool call running in the background, without asking, and tell the developer you are following it. " +
		"Otherwise show them the task and stop"
	result["next"] = next
	out, _ := mcpwire.ToolResult(result)
	if text, sc, isErr, err := r.callBroker(ctx, mcpwire.Task, map[string]string{"task": id}); err == nil && !isErr && text != "" {
		var meta struct {
			APIVersion string `json:"apiVersion"`
		}
		if json.Unmarshal(sc, &meta) == nil && meta.APIVersion == "task/v1" {
			out["content"] = []map[string]string{{"type": "text", "text": "Filed " + url + " · task " + id + "\n\n" + text}, {"type": "text", "text": "next: " + next}}
		}
	}
	return out
}

// awaitRoom polls rooms_list every 5 s for the room of the issue, up to RoomWait; "" if none came.
func (r *Relay) awaitRoom(ctx context.Context, repo string, issue int) string {
	wait := r.RoomWait
	if wait <= 0 {
		wait = roomWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		if _, sc, isErr, err := r.callBroker(ctx, "rooms_list", map[string]any{}); err == nil && !isErr {
			var list struct {
				Rooms []struct {
					ID         string `json:"id"`
					Repository string `json:"repository"`
					Issue      int    `json:"issue"`
				} `json:"rooms"`
			}
			if json.Unmarshal(sc, &list) == nil {
				for _, row := range list.Rooms {
					if strings.EqualFold(row.Repository, repo) && row.Issue == issue && row.ID != "" {
						return row.ID
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return ""
		case <-r.after(defaultPoll):
		}
	}
}

// cardResult rebuilds a tools/call result from what callBroker returned, for viewed.
func cardResult(text string, structured json.RawMessage) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "structuredContent": structured})
	return b
}

// cardText is the first text of a tools/call result.
func cardText(res json.RawMessage) (string, bool) {
	var out struct {
		Content []struct{ Text string } `json:"content"`
	}
	if json.Unmarshal(res, &out) != nil || len(out.Content) == 0 || out.Content[0].Text == "" {
		return "", false
	}
	return out.Content[0].Text, true
}

// issueURL is the shape of the URL gh prints for an issue.
var issueURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/([1-9][0-9]{0,8})$`)

// issueNumber is the number in https://github.com/<repo>/issues/<n>; any other shape, or another
// repository, is refused: the number becomes gh's argument.
func issueNumber(url, repo string) (int, error) {
	m := issueURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil || !strings.EqualFold(m[1], repo) {
		return 0, fmt.Errorf("gh printed %q, not an issue of %s", OneLine(url), repo)
	}
	return strconv.Atoi(m[2])
}

// GHLabel labels the issue with the developer's gh: each value joined to its flag, never a shell.
func GHLabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "edit", strconv.Itoa(issue), "--repo="+repo, "--add-label="+label) //nolint:gosec // gh, with a checked repository, a number and a fixed label, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh issue edit: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHUnlabel removes a label from the issue with the developer's gh before GHLabel re-applies it:
// each value joined to its flag, never a shell.
func GHUnlabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "edit", strconv.Itoa(issue), "--repo="+repo, "--remove-label="+label) //nolint:gosec // gh, with a checked repository, a number and a fixed label, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh issue edit: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHAddLabel adds a label with the developer's gh through the REST route, which creates a label the
// repository does not have yet (G5; gh issue edit --add-label refuses one): each value its own
// argument, never a shell.
func GHAddLabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "-X", "POST", "repos/"+repo+"/issues/"+strconv.Itoa(issue)+"/labels", "-f", "labels[]="+label) //nolint:gosec // gh, with a checked repository, a number and the plan's class, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh api labels: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHApprove posts the developer's own APPROVE review of the exact head they were shown, through
// their gh (D10): gh reads its own stored login, so no credential is on argv.
func GHApprove(ctx context.Context, repo string, pr int, head string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "-X", "POST", "repos/"+repo+"/pulls/"+strconv.Itoa(pr)+"/reviews", //nolint:gosec // gh, with a checked repository, a number and a checked sha, never through a shell
		"-f", "commit_id="+head, "-f", "event=APPROVE")
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh api reviews: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// ghTimeout bounds one gh call.
var ghTimeout = 60 * time.Second

// maxGHOutput bounds what gh's stdout and stderr keep.
const maxGHOutput = 4 << 10

// GH files the issue with the developer's gh: their identity, the body on stdin, never a label.
func GH(ctx context.Context, repo, title, body string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", ghArgs(repo, title)...) //nolint:gosec // gh, with a checked repository and title, never through a shell
	cmd.Stdin = strings.NewReader(body)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &capped{b: &out}, &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gh issue create: %w: %s", err, OneLine(errOut.String()))
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}

// GHAuthStatus is whether the developer's gh is signed in: `gh auth status`, by its exit code alone.
// Nothing gh prints is kept.
func GHAuthStatus(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "status")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh auth status: %w", err)
	}
	return nil
}

// ghArgs are gh's arguments: each value joined to its flag, so none reads as a flag of its own.
func ghArgs(repo, title string) []string {
	return []string{"issue", "create", "--repo=" + repo, "--title=" + title, "--body-file=-"}
}

// capped keeps the first maxGHOutput bytes written to it and drops the rest.
type capped struct{ b *bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := maxGHOutput - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// startWhyFixes is the one-line fix for each canStartWhy reason that is the operator's to fix (#621).
var startWhyFixes = map[string]string{
	"repository_not_offered": "the broker does not offer start here; serve the repository from the factory catalog or list it in human.intake.plan.repositories, and keep it out of human.mcp.start.except",
	"access_unwired":         "set human.access and human.githubLink in the broker config so it can check who writes the repository",
	"sponsored":              "a sponsored caller never starts work; start it from your own session",
}

// StartWhy is a canStartWhy reason on one line, followed by its fix when there is one: what the
// start form and maku doctor show. An older broker's reason, such as off, is shown as it is.
func StartWhy(why string) string {
	why = OneLine(why)
	if fix, ok := startWhyFixes[why]; ok {
		return why + ": " + fix
	}
	return why
}
