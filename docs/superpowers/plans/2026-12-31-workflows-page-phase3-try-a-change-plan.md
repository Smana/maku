# The Workflows Page, Phase 3: Try a Change Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On the Workflows page, a person changes a setting of a stage and sees two things: what it does to the cost of a task, and the entry to copy into the platform's config. Nothing is saved.

**Architecture:** The page sends the changes, and the factory does the rest, in memory. It writes them as the workflow's entry, in the short form. It loads that entry as it loads its config, and refuses it in the same words. It prices the tokens of the workflow's last tasks on the new models. The route exists already, for `maku workflow dry-run`: this plan teaches it all three.

**Tech Stack:** Go, controller-runtime, `go.yaml.in/yaml/v3`, TypeScript without a framework, vitest with jsdom, esbuild.

**Spec:** [2026-12-31-workflows-page-design.md](../specs/2026-12-31-workflows-page-design.md), section "Trying a change", decision WP3 and `POST /api/workflows/dry-run`. This is phase 3 of 3.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes and phases 1 and 2 of the Workflows page applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package, hand-written fakes, controller-runtime's fake client and vitest. The failing test comes first.
- **Nothing is saved (WP3).** No route writes a config, a file, a repository or a table. A change is tried on a copy of the config, in memory.
- **The factory decides.** The page writes no YAML and no refusal of its own: the entry comes from the code that reads the config, and a refusal is the loader's words.
- **Nothing is guessed.** What past tokens cannot tell is named, and so is a model that has no price.
- The tasks behind an estimate are those of the repositories the person can read. No answer names another one, a refusal included.
- `internal/factory/catalogue/offer` stays free of Kubernetes: the broker, the command line and the Slack adapter import it.
- Names and refusals come from a config. The page sets them as text, never as markup.
- In the web UI, money goes through `usd`, which takes micro-dollars.
- The bundle under `internal/humanapi/ui/dist/` is generated (`npm run build` in `web/`), and committed with the change that makes it.
- `website/content/docs/use/interfaces/web-ui.md` is at its limit of 1,500 words. Add nothing there.
- Say "workflow" on the page and in the reader pages, never "profile".
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, the whole vitest suite, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "Change a setting to see what it does to the cost of a task."
  - "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."
  - For less than a cent: "About the same cost per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."
  - "Maku can't estimate this." and "Maku can't estimate this: it has no price for tier-light."
  - "Maku can't estimate this yet: no finished task shows how many tokens this stage uses."
  - "Maku can't estimate the rest: Reviewer rounds."
  - "Maku can't estimate this now: GitHub did not say which repositories you can read."
  - "The same cost per task: this changes nothing in what runs."
  - "Your platform's config would refuse this."
  - "Nothing is saved here: to keep a change, put its entry in your platform's config, in place of any `careful` there."
  - Buttons: "Copy careful", with the workflow's name, and "Back to shipped", then "Keep yours"

## From a change to its answer

```mermaid
sequenceDiagram
  participant P as The page
  participant B as maku-broker
  participant F as maku-factory
  P->>B: POST /api/workflows/dry-run<br>{workflow, changes}
  B->>F: POST /v1/workflows/dry-run<br>with the person's own token
  F->>F: ChangedWorkflow: write the entry
  F->>F: CompileCandidate: load it, or refuse it
  F->>F: EstimateOf: the last tasks' tokens, at the new prices
  F-->>B: entry, after, estimate (or the loader's words)
  B-->>P: the same
```

A request:

```json
{"workflow": "careful", "changes": {"reviewer": {"model": "tier-light", "maxRounds": 1}, "scoper": {"shipped": true}}}
```

Its answer, beside the fields that the dry run has today:

```json
{
  "entry": "workflows:\n  careful:\n    models: {reviewer: tier-light}\n    overrides:\n      reviewer: {maxRounds: 1}\n",
  "after": {"name": "careful", "ceilingUSD": 13.6, "stages": [], "from": {}},
  "estimate": {"tasks": 20, "usdPerTask": -0.12, "unknown": [{"stage": "reviewer", "name": "maxRounds"}]}
}
```

## What an estimate can know

A run records its tokens by kind and the models that served them, and not what it would have used on another setting. So a change of model has a price, and nothing else has.

| A change | Its estimate |
|---|---|
| Another model for the planner, tests first, the reviewer or a role of your own | The stage's tokens in the workflow's last tasks, at the new price and not at the old one |
| Another model for the implementer | The same, unless a judge or code search works inside its runs: their tokens are counted with its own. The page does not offer this change. `maku workflow dry-run --file` prices it, for a definition with another budget |
| Another effort or judge, more or fewer rounds, a split, checks, code search, the stall rule | Unknown |
| A model that has no price | Unknown, and the answer names the model |

A run can hold work that is not its stage's own. This is what the code runs there, and on which model:

| In a run | On | Where |
|---|---|---|
| The judge | Its own model, in an implementer's run | `loop.judgeModel` of the claim. The run's record has its cost in `judgeMicroUSD` |
| Code search, and the summary of a long conversation on private code | The light model | `lightOn` in `internal/runctl/config.go`; `images/maku-harness/site/agent_search.py`, `images/maku-opencode/search.py` and `internal_condenser` in `images/maku-harness/openhands_driver.py` |
| A summary on public code, and a continuation | The run's own model | The same conversation goes on |

A stall ends the run, and runs nothing of its own. So an estimate leaves out a task when two models served the stage that changes, or when a judge worked in it.

## File map

| File | Responsible for |
|---|---|
| `internal/factory/config/definition.go`, `mergepolicy.go` | A tried definition is checked as the config is |
| `internal/factory/config/workflowchange.go` (new) | From changes to the entry to write; the models a change may name |
| `internal/factory/stages/estimate.go` (new) | What a change does to the cost of a task, and what nobody can tell |
| `internal/factory/stages/dryrun.go`, `internal/factory/api/dryrun.go`, `internal/factory/config/config.go` | The request, the answer, who may ask, and a model's price |
| `internal/factory/catalogue/workflows.go`, `offer/workflows.go` | One workflow as the page shows it; the answer's shape, with its choices |
| `internal/runrequest/`, `internal/humanapi/stages.go` | The broker's route: whose token, and a refusal with its words |
| `internal/maku/client.go`, `internal/app/maku.go` | The same words and the same estimate in the terminal |
| `web/src/stage-settings.ts` (new) | What may be set on a stage, and an estimate, in words |
| `web/src/stage-panel.ts` (new) | The open stage: its controls, the answer, the entry to copy |
| `web/src/workflows-page.ts`, `web/src/app.css`, `web/DESIGN.md` | Where the panel stands, Escape, and the rule for it |

## Task 1: Refuse what the loader refuses, in its words

`maku workflow dry-run --file` checks a definition with code of its own. It lets through 11 of the 12 entries below, which the factory would refuse at its start. What a person copies from the page must load, so there must be one check.

**Files:**
- Modify: `internal/factory/config/definition.go`, `internal/factory/config/mergepolicy.go`, `internal/factory/api/dryrun.go`, `website/content/docs/reference/api.md`
- Test: `internal/factory/config/workflows_test.go`, `internal/factory/config/shipped_test.go`

**Interfaces:**
- Consumes, in `internal/factory/config`: `startsFromShipped(name string, e HarnessProfile) bool`, `MergeWorkflow(shipped, e HarnessProfile) HarnessProfile`, `(*Config).shippedBase(name string, loops map[string]Loop) HarnessProfile`, `(*Config).ignoredRow(name string) string`, `(*Config).validateWorkflow(r *Repository, bad func(string, ...any))`
- Produces:
  - `(*Config).CompileCandidate(name string, rawYAML []byte) (*Config, error)`: the whole config with the definition in it. It gave a workflow and its stages before
  - `(*Config).with(name string, e HarnessProfile) *Config`: a copy with one entry of the platform's replaced
  - `(*Config).validateWorkflows(bad func(string, ...any))`, taken out of `validateMergePolicy`

- [ ] **Step 1: Write the failing tests**

Each entry goes to the loader and to the dry run, and both must say the same.

````diff
--- a/internal/factory/config/shipped_test.go
+++ b/internal/factory/config/shipped_test.go
@@ -193,16 +193,20 @@ func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
 		"an override":     "{models: {reviewer: gemini-standard}, overrides: {reviewer: {maxRounds: 1}}}",
 	} {
 		t.Run(name, func(t *testing.T) {
-			p, st, err := c.CompileCandidate(WorkflowCareful, []byte(def))
-			if err != nil || !st.Plan || !st.Search || st.Judge != DefaultJudge || p.Models["reviewer"] != "gemini-standard" {
-				t.Fatalf("got %+v %+v %v", p, st, err)
+			cand, err := c.CompileCandidate(WorkflowCareful, []byte(def))
+			if err != nil {
+				t.Fatal(err)
+			}
+			p, st := cand.HarnessProfiles[WorkflowCareful], cand.StagesFor(nil, WorkflowCareful, "")
+			if !st.Plan || !st.Search || st.Judge != DefaultJudge || p.Models["reviewer"] != "gemini-standard" {
+				t.Fatalf("got %+v %+v", p, st)
 			}
 		})
 	}
-	if _, _, err := c.CompileCandidate(WorkflowQuick, []byte("overrides: {reviewer: {maxRounds: 1}}")); err == nil || !strings.Contains(err.Error(), "workflows.quick.overrides.reviewer: quick has no reviewer") {
+	if _, err := c.CompileCandidate(WorkflowQuick, []byte("overrides: {reviewer: {maxRounds: 1}}")); err == nil || !strings.Contains(err.Error(), "workflows.quick.overrides.reviewer: quick has no reviewer") {
 		t.Fatalf("got %v", err)
 	}
-	if _, _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
+	if _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
 		t.Fatalf("got %v", err)
 	}
 }
--- a/internal/factory/config/workflows_test.go
+++ b/internal/factory/config/workflows_test.go
@@ -470,16 +470,17 @@ func TestASettingThatWorksIsNotRefused(t *testing.T) {
 // maku workflow dry-run accepts no definition the factory would refuse at load.
 func TestACandidateIsRefusedWhatTheLoaderRefuses(t *testing.T) {
 	const stages = "\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\n  old: {template: pair}\nloops:\n  old: {stallSteps: 10}\n"
-	c := mustParse(t, repoWith("workflow: {default: w}")+stages)
+	c := mustParse(t, repoWith("workflow: {default: w, budget: standard}")+stages)
 	const tester = "{budget: standard, stages: [{role: tester}, {role: implementer}]}"
 	for name, tc := range map[string]struct{ workflow, def, want string }{
 		"stages beside a loops row":                       {"old", "{budget: standard, stages: [{role: implementer}]}", "loops.old: workflow old is written as stages, so the row's stallSteps are ignored"},
 		"a tester on a repository with no contract check": {"w", tester, "workflow w always runs the tester: set merge.contractCheck"},
+		"a budget below a repository's":                   {"w", "{budget: light, stages: [{role: implementer}]}", `workflow.budget "standard" exceeds workflow w budget "light"`},
 		"a tester no repository's tasks start on":         {"new", tester, ""},
 		"a tester where the repository asks for it":       {"w", "{budget: standard, stages: [{role: tester, when: repository.testFirst}, {role: implementer}]}", ""},
 	} {
 		t.Run(name, func(t *testing.T) {
-			_, _, err := c.CompileCandidate(tc.workflow, []byte(tc.def))
+			_, err := c.CompileCandidate(tc.workflow, []byte(tc.def))
 			if tc.want == "" {
 				if err != nil {
 					t.Fatal(err)
@@ -496,3 +497,33 @@ func TestACandidateIsRefusedWhatTheLoaderRefuses(t *testing.T) {
 		})
 	}
 }
+
+// A refused definition says what the loader says of the same entry, word for word: what is tried is what loads.
+func TestACandidateIsRefusedInTheLoadersWords(t *testing.T) {
+	for name, tc := range map[string]struct{ base, workflow, entry string }{
+		"a model that is no alias":     {metered, "careful", "{models: {reviewer: gpt-9}}"},
+		"a model with no price":        {metered, "careful", "{models: {reviewer: mistral-standard}}"},
+		"a model with no gateway":      {priced, "careful", "{models: {reviewer: tier-light}}"},
+		"the implementer's model":      {metered, "standard", "{models: {implementer: tier-light}}"},
+		"an effort that is none":       {metered, "careful", "{effort: {reviewer: max}}"},
+		"a judge with no price":        {metered, "careful", "{overrides: {implementer: {judge: mistral-light}}}"},
+		"too many rounds":              {metered, "careful", "{overrides: {reviewer: {maxRounds: 9}}}"},
+		"a step-up to no workflow":     {metered, "quick", "{stepUp: deep}"},
+		"a step-up that comes back":    {metered, "careful", "{stepUp: standard}"},
+		"a budget another steps up to": {metered, "standard", "{budget: light}"},
+		"a description too long":       {metered, "quick", "{description: " + strings.Repeat("long ", 30) + "}"},
+		"a split with no meter":        {clean, "mine", "{budget: standard, stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer}]}"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, tc.base)
+			_, loaded := Parse([]byte(tc.base + "workflows: {" + tc.workflow + ": " + tc.entry + "}\n"))
+			if loaded == nil {
+				t.Fatal("the loader takes it")
+			}
+			_, err := c.CompileCandidate(tc.workflow, []byte(tc.entry))
+			if want := strings.TrimPrefix(loaded.Error(), "config: "); err == nil || err.Error() != want {
+				t.Fatalf("got  %v\nwant %s", err, want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run TestACandidate -count=1
```

Expected: it does not build. `assignment mismatch: 2 variables but c.CompileCandidate returns 3 values`. With the third value put back, 11 of the 12 cases say `got <nil>`, and so does "a budget below a repository's".

- [ ] **Step 3: Load the definition into a copy of the config**

The copy shares its maps with the config that runs, so every change to one goes through `overlay`, which makes a new map. A problem that a repository's own settings cause does not name the repository: the person may not be allowed to read it.

````diff
--- a/internal/factory/api/dryrun.go
+++ b/internal/factory/api/dryrun.go
@@ -15,7 +15,6 @@ import (
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/catalogue"
-	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/stages"
 )
 
@@ -71,26 +70,16 @@ func (s *Server) workflowDryRun(w http.ResponseWriter, r *http.Request) {
 		last = stages.MaxLast
 	}
 
-	// Validate & compile the candidate definition in memory without ever storing it,
-	// or resolve an existing workflow from the current config.
-	var profile config.HarnessProfile
+	// The definition is checked in memory and never stored; without one, the config's own workflow runs.
+	tried := cfg
 	if strings.TrimSpace(req.Definition) != "" {
-		compiled, _, cerr := cfg.CompileCandidate(req.Workflow, []byte(req.Definition))
-		if cerr != nil {
-			reply(w, http.StatusBadRequest, map[string]string{
-				"error":  "invalid_definition",
-				"detail": cerr.Error(),
-			})
+		if tried, err = cfg.CompileCandidate(req.Workflow, []byte(req.Definition)); err != nil {
+			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_definition", "detail": err.Error()})
 			return
 		}
-		profile = compiled
-	} else {
-		wf, ok := cfg.Workflow(req.Workflow)
-		if !ok {
-			refuse(w, http.StatusNotFound, "unknown_workflow")
-			return
-		}
-		profile = wf
+	} else if _, ok := cfg.Workflow(req.Workflow); !ok {
+		refuse(w, http.StatusNotFound, "unknown_workflow")
+		return
 	}
 
 	// Resolve readable repositories for this caller.
@@ -129,7 +118,7 @@ func (s *Server) workflowDryRun(w http.ResponseWriter, r *http.Request) {
 		}
 	}
 
-	res := stages.DryRun(cfg, req.Workflow, profile, repoFilter, visible, last)
+	res := stages.DryRun(tried, req.Workflow, tried.HarnessProfiles[req.Workflow], repoFilter, visible, last)
 	w.Header().Set("Cache-Control", "no-store")
 	reply(w, http.StatusOK, res)
 }
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -363,48 +363,30 @@ func (c *Config) TaskTier(r *Repository, workflow, current string) string {
 // MaxCandidateDefinitionBytes bounds an unstored candidate workflow YAML sent to dry-run.
 const MaxCandidateDefinitionBytes = 64 * 1024
 
-// CompileCandidate parses, validates, and compiles an unstored candidate workflow YAML definition
-// against c without mutating c (WR11, Task I5). rawYAML may be either a single workflow mapping
-// (budget, stages, ...) or a document holding workflows (and optional roles) keyed by name. As in the
+// CompileCandidate is c with workflow name as rawYAML defines it, refused in the loader's own words for what the
+// loader would refuse; c is not changed and nothing is stored (WR11, Task I5). rawYAML may be either a single
+// workflow mapping (budget, stages, ...) or a document holding workflows (and optional roles) keyed by name. As in the
 // config, some keys of a shipped workflow are enough (WS1).
-func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile, Stages, error) {
+func (c *Config) CompileCandidate(name string, rawYAML []byte) (*Config, error) {
 	if !profileRE.MatchString(name) {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("workflow %q is not a valid workflow name", name)
+		return nil, fmt.Errorf("workflow %q is not a valid workflow name", name)
 	}
 	if len(rawYAML) == 0 || len(bytes.TrimSpace(rawYAML)) == 0 {
-		return HarnessProfile{}, Stages{}, errors.New("definition is empty")
+		return nil, errors.New("definition is empty")
 	}
 	if len(rawYAML) > MaxCandidateDefinitionBytes {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("definition exceeds %d bytes", MaxCandidateDefinitionBytes)
+		return nil, fmt.Errorf("definition exceeds %d bytes", MaxCandidateDefinitionBytes)
 	}
 	js, err := yaml.YAMLToJSON(rawYAML)
 	if err != nil {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("invalid YAML: %w", err)
+		return nil, fmt.Errorf("invalid YAML: %w", err)
 	}
 	var top map[string]json.RawMessage
 	if err := json.Unmarshal(js, &top); err != nil {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("definition must be a YAML mapping: %w", err)
-	}
-
-	// Build a read-only shallow clone of c so compilation never mutates the live Config.
-	tmp := Config{
-		Defaults:        c.Defaults,
-		Tiers:           c.Tiers,
-		Templates:       c.Templates,
-		Loops:           c.Loops,
-		Meter:           c.Meter,
-		Runs:            c.Runs,
-		HarnessProfiles: maps.Clone(c.HarnessProfiles),
-		Roles:           maps.Clone(c.Roles),
-		Repositories:    c.Repositories,
-	}
-	if tmp.HarnessProfiles == nil {
-		tmp.HarnessProfiles = map[string]HarnessProfile{}
-	}
-	if tmp.Roles == nil {
-		tmp.Roles = map[string]RoleDef{}
+		return nil, fmt.Errorf("definition must be a YAML mapping: %w", err)
 	}
 
+	roles := map[string]RoleDef{}
 	var p HarnessProfile
 	if _, hasWorkflows := top["workflows"]; hasWorkflows {
 		var doc struct {
@@ -414,7 +396,7 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 		dec := json.NewDecoder(bytes.NewReader(js))
 		dec.DisallowUnknownFields()
 		if err := dec.Decode(&doc); err != nil {
-			return HarnessProfile{}, Stages{}, fmt.Errorf("invalid definition: %w", err)
+			return nil, fmt.Errorf("invalid definition: %w", err)
 		}
 		var roleErrs []error
 		for _, rname := range slices.Sorted(maps.Keys(doc.Roles)) {
@@ -437,61 +419,60 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 					continue
 				}
 			}
-			tmp.Roles[rname] = rdef
+			roles[rname] = rdef
 		}
 		if len(roleErrs) > 0 {
-			return HarnessProfile{}, Stages{}, errors.Join(roleErrs...)
+			return nil, errors.Join(roleErrs...)
 		}
 		var ok bool
 		p, ok = doc.Workflows[name]
 		if !ok {
-			return HarnessProfile{}, Stages{}, fmt.Errorf("workflow %q not found in definition", name)
+			return nil, fmt.Errorf("workflow %q not found in definition", name)
 		}
 	} else {
 		dec := json.NewDecoder(bytes.NewReader(js))
 		dec.DisallowUnknownFields()
 		if err := dec.Decode(&p); err != nil {
-			return HarnessProfile{}, Stages{}, fmt.Errorf("invalid workflow definition: %w", err)
+			return nil, fmt.Errorf("invalid workflow definition: %w", err)
 		}
 	}
-	if problems := c.overrideProblems(name, p); len(problems) > 0 {
-		return HarnessProfile{}, Stages{}, errors.New(strings.Join(problems, "\n"))
-	}
-	if startsFromShipped(name, p) {
-		p = MergeWorkflow(c.shippedBase(name, c.written.loops), p)
-	}
 
-	if len(p.Stages) > 0 {
-		st, _, err := tmp.compile(name, p)
-		if err != nil {
-			return HarnessProfile{}, Stages{}, err
-		}
-		tmp.HarnessProfiles[name] = p
-		if problem := tmp.ignoredRow(name); problem != "" {
-			return HarnessProfile{}, Stages{}, errors.New(problem)
-		}
-		for i := range tmp.Repositories {
-			// The repository is not named: the caller may not read it.
-			if slices.Contains(tmp.testerNeedsCheck(&tmp.Repositories[i]), name) {
-				return HarnessProfile{}, Stages{}, fmt.Errorf("%s (a repository's default workflow or schedule is %s)", noContractCheck(name), name)
-			}
+	cand := c.with(name, p)
+	cand.Roles = overlay(c.Roles, roles)
+	var problems []string
+	bad := func(f string, a ...any) {
+		if problem := fmt.Sprintf(f, a...); !slices.Contains(problems, problem) {
+			problems = append(problems, problem)
 		}
-		return p, st, nil
 	}
-	if p.Template == "" {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("workflows.%s: stages is empty", name)
+	cand.validateWorkflows(bad)
+	if p = cand.HarnessProfiles[name]; len(p.Stages) == 0 && p.Template == "" {
+		bad("workflows.%s: stages is empty", name)
 	}
-	if p.Template != TemplateNone && !slices.Contains(templates(), p.Template) {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("workflows.%s: template %q is not one of %v", name, p.Template, templates())
+	if problem := cand.ignoredRow(name); problem != "" {
+		bad("%s", problem)
 	}
-	if p.Budget != "" && !slices.Contains(tiers(), p.Budget) {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("workflows.%s: budget %q is not one of %v", name, p.Budget, tiers())
+	for _, repo := range cand.Repos() {
+		// The repository is not named: the caller may not read it.
+		cand.validateWorkflow(&repo, func(f string, a ...any) {
+			bad("%s (a repository's default workflow or schedule is %s)", fmt.Sprintf(f, a...), name)
+		})
 	}
-	if p.Tier != "" && !slices.Contains(tiers(), p.Tier) {
-		return HarnessProfile{}, Stages{}, fmt.Errorf("workflows.%s: tier %q is not one of %v", name, p.Tier, tiers())
+	if len(problems) > 0 {
+		return nil, errors.New(strings.Join(problems, "\n"))
+	}
+	return cand, nil
+}
+
+// with is c with e as the platform's entry for workflow name, laid over the shipped one as the loader does.
+func (c *Config) with(name string, e HarnessProfile) *Config {
+	out := *c
+	out.written.workflows = overlay(c.written.workflows, map[string]HarnessProfile{name: e})
+	if startsFromShipped(name, e) {
+		e = MergeWorkflow(c.shippedBase(name, c.written.loops), e)
 	}
-	tmp.HarnessProfiles[name] = p
-	return p, tmp.StagesFor(nil, name, ""), nil
+	out.HarnessProfiles = overlay(c.HarnessProfiles, map[string]HarnessProfile{name: e})
+	return &out
 }
 
 // compiledLoop resolves a list-form workflow's implementer loop policy, nil when neither stall nor
--- a/internal/factory/config/mergepolicy.go
+++ b/internal/factory/config/mergepolicy.go
@@ -299,7 +299,8 @@ const (
 
 var profileRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
 
-func (c *Config) validateMergePolicy(bad func(string, ...any)) {
+// validateWorkflows is what is wrong with each workflow, whoever wrote it.
+func (c *Config) validateWorkflows(bad func(string, ...any)) {
 	for _, name := range slices.Sorted(maps.Keys(c.HarnessProfiles)) {
 		p := c.HarnessProfiles[name]
 		if !profileRE.MatchString(name) {
@@ -383,6 +384,10 @@ func (c *Config) validateMergePolicy(bad func(string, ...any)) {
 			}
 		}
 	}
+}
+
+func (c *Config) validateMergePolicy(bad func(string, ...any)) {
+	c.validateWorkflows(bad)
 	c.PolicyManagement.Validate(bad)
 	if l := c.MergeGuardrails.MaxGrantLifetime.Duration; l < 0 || l > MaxGrantLifetime {
 		bad("mergeGuardrails.maxGrantLifetime must be 0 (the default, %s) to %s", DefaultGrantLifetime, MaxGrantLifetime)
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/api -count=1
```

- [ ] **Step 5: Correct the API page**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2152,7 +2152,7 @@ Simulates a workflow definition over recent ended `Task` objects readable by the
 mutating configuration or storing anything (`Cache-Control: no-store`). Requires a human token with
 the member role (`403 not_permitted` with no role, `403 human_only` for non-human callers,
 `400 workflow_required` without `workflow`, `400 bad_last` for negative `last`,
-`400 invalid_definition` when `definition` YAML fails validation or compilation,
+`400 invalid_definition` when the factory would refuse `definition` in its config, with the same words in `detail`,
 `404 unknown_workflow` when `definition` is omitted and `workflow` is not defined).
 
 Request body (at most 128 KiB):
````

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config internal/factory/api/dryrun.go website/content/docs/reference/api.md
git commit -m "fix(factory): a workflow's dry run refuses what the config would refuse"
```

## Task 2: Write a change as the entry to copy

**Files:**
- Create: `internal/factory/config/workflowchange.go`
- Test: `internal/factory/config/workflowchange_test.go` (new)

**Interfaces:**
- Consumes, in `internal/factory/config`:
  - `with` and `CompileCandidate` from task 1
  - `StageOverride`, with `keys() []string`, `problems(s StageDef) []string` and `over(s StageDef) StageDef`
  - `(*Config).CompiledStages(workflow string) []StageDef`, `(*Config).WorkflowHash(name string) string`, `stageByRole(p HarnessProfile, role string) (StageDef, bool)`, `overlay[V any](base, top map[string]V) map[string]V`
- Produces:
  - `type StageChange struct`: a `StageOverride`, so the keys of an entry's `overrides`, and `Model *string`, `Effort *string`, `Shipped bool` (JSON `model`, `effort`, `shipped`). An empty model or effort takes the workflow's own away
  - `(*Config).ChangedWorkflow(name string, changes map[string]StageChange) (string, error)`. The keys of `changes` are roles, and `judge` for the implementer's judge and its rounds

- [ ] **Step 1: Write the failing tests**

This is the round trip: what comes out is loaded again, and every setting must be the one asked for, or the one from before.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowchange_test.go
@@ -0,0 +1,195 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"encoding/json"
+	"maps"
+	"os"
+	"testing"
+)
+
+// settingValues are workflow name's settings, by key.
+func settingValues(c *Config, name string) map[string]string {
+	out := map[string]string{}
+	for _, s := range c.WorkflowSettings(name) {
+		out[s.Key] = s.Value
+	}
+	return out
+}
+
+func changesOf(t *testing.T, raw string) map[string]StageChange {
+	t.Helper()
+	var out map[string]StageChange
+	if err := json.Unmarshal([]byte(raw), &out); err != nil {
+		t.Fatal(err)
+	}
+	return out
+}
+
+// WP3: what the page gives to copy is the workflow's entry with only what is not shipped, it loads, and it changes what
+// was asked and nothing else.
+func TestAChangedWorkflowIsAnEntryToCopy(t *testing.T) {
+	whole, err := os.ReadFile("testdata/platform-workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	const (
+		short = `workflows:
+  careful:
+    models: {scoper: gemini-standard, reviewer: gemini-standard}
+    effort: {scoper: low, reviewer: medium}
+`
+		// The same with the reviewer on tier-light, as the page's design shows it.
+		moved = `workflows:
+  careful:
+    models: {scoper: gemini-standard, reviewer: tier-light}
+    effort: {scoper: low, reviewer: medium}
+`
+		mine = `workflows:
+  mine:
+    budget: light
+    stages: [{role: implementer, stall: true}, {role: reviewer, maxRounds: 2}]
+`
+	)
+	for name, tc := range map[string]struct {
+		written, workflow, changes, want string
+		settings                         map[string]string // what differs from before; "" for a setting that is gone
+	}{
+		"a model, where nothing is written": {"", "careful", `{"reviewer": {"model": "tier-light"}}`, `workflows:
+  careful:
+    models: {reviewer: tier-light}
+`, map[string]string{"models.reviewer": "tier-light"}},
+		"a model, beside what is written": {short, "careful", `{"reviewer": {"model": "tier-light"}}`, moved,
+			map[string]string{"models.reviewer": "tier-light"}},
+		"a model, in a workflow written whole": {string(whole), "careful", `{"reviewer": {"model": "tier-light"}}`, moved,
+			map[string]string{"models.reviewer": "tier-light"}},
+		"a model removed": {short, "careful", `{"scoper": {"model": ""}}`, `workflows:
+  careful:
+    models: {reviewer: gemini-standard}
+    effort: {scoper: low, reviewer: medium}
+`, map[string]string{"models.scoper": ""}},
+		"the planner's model under its older name": {"workflows: {careful: {models: {triager: gemini-standard}}}\n", "careful", `{"scoper": {"model": "tier-light"}}`, `workflows:
+  careful:
+    models: {scoper: tier-light}
+`, map[string]string{"models.triager": "", "models.scoper": "tier-light"}},
+		"settings of several stages": {"", "careful", `{"scoper": {"split": {"maxParts": 1}}, "implementer": {"search": false}, "judge": {"maxRounds": 3}, "reviewer": {"maxRounds": 1}}`, `workflows:
+  careful:
+    overrides:
+      scoper:
+        split: {maxParts: 1}
+      implementer: {search: false, maxRounds: 3}
+      reviewer: {maxRounds: 1}
+`, map[string]string{"scoper.split.maxParts": "1", "implementer.search": "false", "implementer.maxRounds": "3", "reviewer.maxRounds": "1"}},
+		"a shipped value": {"workflows: {careful: {overrides: {reviewer: {maxRounds: 3}, implementer: {judge: tier-standard, maxRounds: 3}}}}\n", "careful",
+			`{"reviewer": {"maxRounds": 2}, "judge": {"judge": "tier-light", "maxRounds": 2}}`, "workflows:\n  careful: {}\n",
+			map[string]string{"reviewer.maxRounds": "2", "implementer.judge": "evidence", "implementer.maxRounds": "2"}},
+		"no judge, and so no rounds": {"workflows: {careful: {overrides: {implementer: {judge: tier-light, maxRounds: 3}}}}\n", "careful", `{"judge": {"judge": "none"}}`, `workflows:
+  careful:
+    overrides:
+      implementer: {judge: none}
+`, map[string]string{"implementer.judge": "none", "implementer.maxRounds": ""}},
+		"a stage back to shipped": {string(whole), "careful", `{"reviewer": {"shipped": true}}`, `workflows:
+  careful:
+    models: {scoper: gemini-standard}
+    effort: {scoper: low}
+`, map[string]string{"models.reviewer": "", "effort.reviewer": ""}},
+		"the judge back to shipped, and not its implementer": {"workflows: {careful: {overrides: {implementer: {search: false, judge: tier-light, maxRounds: 3}}}}\n", "careful", `{"judge": {"shipped": true}}`, `workflows:
+  careful:
+    overrides:
+      implementer: {search: false}
+`, map[string]string{"implementer.judge": "evidence", "implementer.maxRounds": "2"}},
+		"the implementer back to shipped, and not its judge": {"workflows: {careful: {overrides: {implementer: {search: false, judge: tier-standard}}}}\n", "careful", `{"implementer": {"shipped": true}}`, `workflows:
+  careful:
+    overrides:
+      implementer: {judge: tier-standard}
+`, map[string]string{"implementer.search": "true"}},
+		"the judge a platform removed, back with its implementer": {"workflows: {careful: {overrides: {implementer: {judge: none}}}}\n", "careful", `{"implementer": {"shipped": true}}`, "workflows:\n  careful: {}\n",
+			map[string]string{"implementer.judge": "evidence", "implementer.maxRounds": "2"}},
+		"the other keys a platform wrote": {"workflows: {standard: {description: \"Ours: first\", budget: frontier, stepUp: none}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
+  standard:
+    description: 'Ours: first'
+    budget: frontier
+    stepUp: none
+    effort: {reviewer: low}
+`, map[string]string{"effort.reviewer": "low"}},
+		"a description that YAML reads as a switch": {"workflows: {standard: {description: \"Off\"}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
+  standard:
+    description: "Off"
+    effort: {reviewer: low}
+`, map[string]string{"effort.reviewer": "low"}},
+		"an escalation in the step-up's place": {"workflows: {standard: {escalation: {notConverged: careful}}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
+  standard:
+    escalation: {notConverged: careful}
+    effort: {reviewer: low}
+`, map[string]string{"effort.reviewer": "low"}},
+		"a workflow of the platform's own": {mine, "mine", `{"reviewer": {"model": "tier-light", "maxRounds": 1}}`, `workflows:
+  mine:
+    budget: light
+    stages:
+      - {role: implementer, stall: true}
+      - {role: reviewer, maxRounds: 1}
+    models: {reviewer: tier-light}
+`, map[string]string{"reviewer.maxRounds": "1", "models.reviewer": "tier-light"}},
+		"a shipped name with other stages": {"workflows: {quick: {budget: light, stages: [{role: implementer}, {role: reviewer, maxRounds: 1}]}}\n", "quick", `{"reviewer": {"maxRounds": 2}}`, `workflows:
+  quick:
+    budget: light
+    stages:
+      - {role: implementer}
+      - {role: reviewer, maxRounds: 2}
+`, map[string]string{"reviewer.maxRounds": "2"}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, metered+tc.written)
+			got, err := c.ChangedWorkflow(tc.workflow, changesOf(t, tc.changes))
+			if err != nil {
+				t.Fatal(err)
+			}
+			if got != tc.want {
+				t.Errorf("got\n%swant\n%s", got, tc.want)
+			}
+			want := settingValues(c, tc.workflow)
+			for key, value := range tc.settings {
+				if want[key] = value; value == "" {
+					delete(want, key)
+				}
+			}
+			if loaded := settingValues(mustParse(t, metered+got), tc.workflow); !maps.Equal(loaded, want) {
+				t.Errorf("it loads as %v\nwant %v", loaded, want)
+			}
+			tried, err := c.CompileCandidate(tc.workflow, []byte(got))
+			if err != nil {
+				t.Fatal(err)
+			}
+			if v := settingValues(tried, tc.workflow); !maps.Equal(v, want) {
+				t.Errorf("it is tried as %v\nwant %v", v, want)
+			}
+		})
+	}
+}
+
+// A change that no entry can say is refused with what to do.
+func TestAChangeThatNoEntrySays(t *testing.T) {
+	const written = `workflows:
+  mine: {budget: light, stages: [{role: implementer}]}
+  old: {template: pair}
+  quick: {budget: light, stages: [{role: implementer}, {role: reviewer, maxRounds: 1}]}
+`
+	for name, tc := range map[string]struct{ workflow, changes, want string }{
+		"a stage it does not have":     {"mine", `{"reviewer": {"maxRounds": 1}}`, "workflows.mine: it has no reviewer"},
+		"the judge of none":            {"none", `{"judge": {"judge": "none"}}`, `"none" is not a workflow`},
+		"back, in a workflow of yours": {"mine", `{"implementer": {"shipped": true}}`, "workflows.mine: it has no shipped implementer to go back to"},
+		"back, for a stage of yours":   {"quick", `{"reviewer": {"shipped": true}}`, "workflows.quick: it has no shipped reviewer to go back to"},
+		"a setting beside a template":  {"old", `{"reviewer": {"maxRounds": 1}}`, "workflows.old: it is in the older form, a template or a loops row: write its stages to change more than a model or an effort"},
+		"a judge with no stall rule":   {"careful", `{"implementer": {"stall": false}}`, "workflows.careful: implementer.stall: a run with a judge always has the stall rule: set judge to none too"},
+		"rounds with no judge": {"standard", `{"implementer": {"maxRounds": 3}, "reviewer": {"maxRounds": 9}}`,
+			"workflows.standard: implementer.maxRounds: only a judge starts another round: set judge too\nworkflows.standard: reviewer.maxRounds must be 0..5, got 9"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, metered+written)
+			if got, err := c.ChangedWorkflow(tc.workflow, changesOf(t, tc.changes)); err == nil || err.Error() != tc.want {
+				t.Fatalf("got %q, %v\nwant %s", got, err, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run TestAChange -count=1
```

Expected: it does not build. `undefined: StageChange` and `c.ChangedWorkflow undefined (type *Config has no field or method ChangedWorkflow)`.

- [ ] **Step 3: Change the stages, then write only what is not shipped**

1. `changeStage` makes each change on a copy of the workflow. It refuses one that no entry could say, such as no stall rule beside a judge.
2. `shortForm` keeps the keys that differ from the shipped workflow. Then it compares the two versions (`WorkflowHash`). When they differ, the short form cannot say it, and the entry is the workflow written whole. A workflow of the platform's own always is.
3. `layOut` puts the keys in the order of the docs, and a map of plain values on one line.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowchange.go
@@ -0,0 +1,251 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"cmp"
+	"encoding/json"
+	"errors"
+	"fmt"
+	"maps"
+	"slices"
+	"strings"
+
+	yamlv3 "go.yaml.in/yaml/v3"
+)
+
+// StageChange is what a person tries on one stage of a workflow (WP3): the settings of an override, and its runs' model
+// and effort. One it leaves out stays as it is.
+type StageChange struct {
+	StageOverride
+	// Model and Effort are the stage's in models and effort; "" removes them from there.
+	Model  *string `json:"model,omitempty"`
+	Effort *string `json:"effort,omitempty"`
+	// Shipped puts the stage back to Maku's own, before the other settings are laid over it.
+	Shipped bool `json:"shipped,omitempty"`
+}
+
+// ChangedWorkflow is the entry to write for workflow name with changes made to its stages: a document that
+// CompileCandidate reads. It holds only what differs from the shipped workflow of that name, or all of a workflow that
+// cannot be written so. changes are by role, and judge is the implementer's judge and its rounds.
+func (c *Config) ChangedWorkflow(name string, changes map[string]StageChange) (string, error) {
+	p, ok := c.Workflow(name)
+	if !ok {
+		return "", fmt.Errorf("%q is not a workflow", name)
+	}
+	p.Stages, p.Models, p.Effort = slices.Clone(p.Stages), maps.Clone(p.Models), maps.Clone(p.Effort)
+	var problems []string
+	for _, stage := range slices.Sorted(maps.Keys(changes)) {
+		for _, problem := range c.changeStage(name, &p, stage, changes[stage]) {
+			problems = append(problems, "workflows."+name+": "+problem)
+		}
+	}
+	if len(problems) > 0 {
+		return "", errors.New(strings.Join(problems, "\n"))
+	}
+	return entryYAML(name, c.shortForm(name, p))
+}
+
+// changeStage makes change ch to a stage of p, the workflow called name, which shares nothing with c. It returns why the
+// stage cannot take it.
+func (c *Config) changeStage(name string, p *HarnessProfile, stage string, ch StageChange) []string {
+	role := stage
+	if stage == "judge" {
+		role = "implementer"
+	}
+	is := func(s StageDef) bool { return s.Role == role }
+	shipped := c.shippedBase(name, c.written.loops)
+	base, ships := stageByRole(shipped, role)
+	switch {
+	case !slices.ContainsFunc(c.CompiledStages(name), is):
+		return []string{"it has no " + stage}
+	case len(p.Stages) == 0 && (ch.Shipped || len(ch.keys()) > 0):
+		return []string{"it is in the older form, a template or a loops row: write its stages to change more than a model or an effort"}
+	case ch.Shipped && !ships:
+		return []string{"it has no shipped " + stage + " to go back to"}
+	}
+
+	if ch.Shipped {
+		ch.Model = cmp.Or(ch.Model, new(string(shipped.Models[role])))
+		ch.Effort = cmp.Or(ch.Effort, new(string(shipped.Effort[role])))
+	}
+	p.Models = named(p.Models, stage, ch.Model)
+	p.Effort = named(p.Effort, stage, ch.Effort)
+	if len(p.Stages) == 0 {
+		return nil
+	}
+
+	s := &p.Stages[slices.IndexFunc(p.Stages, is)]
+	switch was := *s; {
+	case !ch.Shipped:
+	case stage == "judge":
+		s.Judge, s.MaxRounds = base.Judge, base.MaxRounds
+	default:
+		if *s = base; was.Judge != "" { // a stage of its own: it stays
+			s.Judge, s.MaxRounds = was.Judge, was.MaxRounds
+		}
+	}
+	if !c.IsCustomReadRole(role) { // a role of the platform's own takes no override
+		var out []string
+		for _, problem := range ch.problems(*s) {
+			out = append(out, stage+"."+problem)
+		}
+		if len(out) > 0 {
+			return out
+		}
+	}
+	*s = ch.over(*s)
+	switch {
+	case ch.Judge == nil:
+	case s.Judge == DefaultJudge && base.Judge == JudgeEvidence:
+		s.Judge = base.Judge // the shipped one, by its other name
+	case s.Judge == "" && ch.MaxRounds == nil:
+		s.MaxRounds = 0 // only a judge starts another round
+	}
+	return nil
+}
+
+// named is m with value as stage's own, "" for none; nil leaves m as it is. A scoper's may be written as the
+// triager's, which it runs as.
+func named[V ~string](m map[string]V, stage string, value *string) map[string]V {
+	if value == nil {
+		return m
+	}
+	delete(m, stage)
+	if stage == "scoper" {
+		delete(m, "triager")
+	}
+	if *value == "" {
+		return m
+	}
+	return overlay(m, map[string]V{stage: V(*value)})
+}
+
+// shortForm is what the platform writes for p, the workflow called name: the keys that are not the shipped one's, and
+// its stages as overrides. It is p itself where that is not the same workflow.
+func (c *Config) shortForm(name string, p HarnessProfile) HarnessProfile {
+	if !slices.Contains(shippedNames(), name) {
+		return p
+	}
+	shipped := c.shippedBase(name, c.written.loops)
+	e := HarnessProfile{Escalation: p.Escalation, Effort: besides(shipped.Effort, p.Effort), Models: besides(shipped.Models, p.Models)}
+	if p.Description != shipped.Description {
+		e.Description = p.Description
+	}
+	if tier := cmp.Or(p.EffectiveTier(), "standard"); tier != shipped.EffectiveTier() {
+		e.Budget = tier
+	}
+	if p.StepUp != shipped.StepUp && p.Escalation == nil {
+		e.StepUp = cmp.Or(p.StepUp, TemplateNone)
+	}
+	for _, s := range p.Stages {
+		base, _ := stageByRole(shipped, s.Role)
+		if o := overrideOf(base, s); len(o.keys()) > 0 {
+			e.Overrides = overlay(e.Overrides, map[string]StageOverride{s.Role: o})
+		}
+	}
+	// The same version is the same workflow: not one with a stage more, less or elsewhere, or a setting no override has.
+	if c.with(name, e).WorkflowHash(name) != c.with(name, p).WorkflowHash(name) {
+		return p
+	}
+	return e
+}
+
+// besides is top without the values base has too.
+func besides[V comparable](base, top map[string]V) map[string]V {
+	out := maps.Clone(top)
+	maps.DeleteFunc(out, func(k string, v V) bool { return base[k] == v })
+	return out
+}
+
+// overrideOf is the override that makes base, a stage of a shipped workflow, do what s does.
+func overrideOf(base, s StageDef) StageOverride {
+	var o StageOverride
+	if on(s.Checks) != on(base.Checks) {
+		o.Checks = new(on(s.Checks))
+	}
+	if s.Search != base.Search {
+		o.Search = new(s.Search)
+	}
+	stalls := func(s StageDef) bool { return s.Stall || s.Judge != "" }
+	if v := stalls(s); v != stalls(base) {
+		o.Stall = new(v)
+	}
+	if s.Judge != base.Judge {
+		o.Judge = new(cmp.Or(s.Judge, NoJudge))
+	}
+	rounds := func(s StageDef) int32 {
+		if s.Judge != "" {
+			return cmp.Or(s.MaxRounds, DefaultContinuations)
+		}
+		return s.MaxRounds
+	}
+	if n := rounds(s); n != rounds(base) && (s.Judge != "" || s.Role != "implementer") {
+		o.MaxRounds = new(n)
+	}
+	parts := func(s StageDef) int32 {
+		if s.Split == nil {
+			return 1
+		}
+		return s.Split.MaxParts
+	}
+	if n := parts(s); n != parts(base) {
+		o.Split = &SplitOverride{MaxParts: n}
+	}
+	return o
+}
+
+// entryYAML is the document that has e as workflow name, laid out as the docs write one.
+func entryYAML(name string, e HarnessProfile) (string, error) {
+	raw, err := json.Marshal(map[string]map[string]HarnessProfile{"workflows": {name: e}})
+	if err != nil {
+		return "", fmt.Errorf("workflow %s: %w", name, err)
+	}
+	var doc yamlv3.Node // JSON is YAML too
+	if err := yamlv3.Unmarshal(raw, &doc); err != nil {
+		return "", fmt.Errorf("workflow %s: %w", name, err)
+	}
+	if err := layOut(&doc); err != nil {
+		return "", fmt.Errorf("workflow %s: %w", name, err)
+	}
+	var b strings.Builder
+	enc := yamlv3.NewEncoder(&b)
+	enc.SetIndent(2)
+	if err := errors.Join(enc.Encode(&doc), enc.Close()); err != nil {
+		return "", fmt.Errorf("workflow %s: %w", name, err)
+	}
+	return b.String(), nil
+}
+
+// layOut puts an entry's keys in the order of the docs and its stages as they run, each map that holds plain values only
+// on one line, and every other on a line per key. A text keeps its quotes only where YAML reads something else without
+// them.
+func layOut(n *yamlv3.Node) error {
+	order := []string{"description", "budget", "stepUp", "escalation", "stages", "models", "effort", "overrides",
+		"scoper", "triager", "tester", "implementer", "reviewer"}
+	if n.Kind == yamlv3.ScalarNode {
+		if n.Tag == "!!str" {
+			return n.Encode(n.Value)
+		}
+		return nil
+	}
+	n.Style = 0
+	plain := n.Kind == yamlv3.MappingNode
+	if plain {
+		pos := func(k string) int {
+			if i := slices.Index(order, k); i >= 0 {
+				return i
+			}
+			return len(order) // unlisted keys sort after ordered keys, not before index 0
+		}
+		pairs := slices.Collect(slices.Chunk(n.Content, 2)) // a key and its value
+		slices.SortStableFunc(pairs, func(a, b []*yamlv3.Node) int {
+			return cmp.Compare(pos(a[0].Value), pos(b[0].Value))
+		})
+		n.Content = slices.Concat(pairs...)
+	}
+	for _, child := range n.Content {
+		if err := layOut(child); err != nil {
+			return err
+		}
+		plain = plain && child.Kind == yamlv3.ScalarNode
+	}
+	if plain {
+		n.Style = yamlv3.FlowStyle
+	}
+	return nil
+}
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/config
git commit -m "feat(factory): write a change to a workflow as the entry to copy"
```

## Task 3: Price a change of model

**Files:**
- Create: `internal/factory/stages/estimate.go`
- Modify: `internal/factory/stages/dryrun.go` (the sort of the ended tasks becomes a function that both use)
- Test: `internal/factory/stages/estimate_test.go` (new)

**Interfaces:**
- Consumes:
  - `offer.Workflow` and `offer.WorkflowStage`, from phase 1
  - on `v1alpha1.RunRecord`: `TokensByKind TokenKinds`, `JudgeMicroUSD int64`, `Provenance.ServedModels []string`
  - `(*config.Config).Investigates(template string) bool`, `(*config.Config).ReviewsOnly(template string) bool`
- Produces:
  - `type Price func(alias, dataClass string, tokens v1alpha1.TokenKinds) (int64, bool)`, in micro-USD
  - `type Estimate struct`, JSON `tasks`, `usdPerTask` and `unknown`
  - `type StageSetting struct`, JSON `stage`, `name`, `unpriced` and `countedWith`
  - `EstimateOf(cfg *config.Config, before, after offer.Workflow, tasks []v1alpha1.Task, last int, price Price) *Estimate`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/stages/estimate_test.go
@@ -0,0 +1,195 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package stages
+
+import (
+	"encoding/json"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
+)
+
+// ranIn is a task of a public repository that ended in workflow, hours after the first one, with runs.
+func ranIn(workflow string, hours int, runs ...v1alpha1.RunRecord) v1alpha1.Task {
+	ended := metav1.NewTime(time.Date(2027, 1, 1, hours, 0, 0, 0, time.UTC))
+	return v1alpha1.Task{
+		ObjectMeta: metav1.ObjectMeta{Name: workflow + ended.Format("15")},
+		Spec:       v1alpha1.TaskSpec{Repository: "acme/app", DataClass: "public", Template: "pair"},
+		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseDone, EndedAt: &ended, Runs: runs,
+			Profile: &v1alpha1.ProfileStatus{Name: workflow}},
+	}
+}
+
+// used is a run of role that read this many thousand tokens.
+func used(role string, thousands int64) v1alpha1.RunRecord {
+	r := v1alpha1.RunRecord{Role: role, Tokens: thousands * 1000, TokensByKind: v1alpha1.TokenKinds{Input: thousands * 1000}}
+	if role == "scoper" {
+		r.Role, r.Persona = "triager", role
+	}
+	return r
+}
+
+// WP3: a change of model is priced on the tokens of the last tasks that ended in the workflow. What nobody can tell from
+// past tokens is named, never guessed.
+func TestAnEstimateOfAChange(t *testing.T) {
+	// In micro-USD a token. tier-light has no price.
+	perToken := map[string]int64{"gemini-standard": 3, "mistral-light": 1, "agent-default": 2, "kimi-frontier": 5}
+	price := func(alias, _ string, tokens v1alpha1.TokenKinds) (int64, bool) {
+		p, ok := perToken[alias]
+		return p * tokens.Input, ok
+	}
+	stage := func(role, model, private string, rounds int32) offer.WorkflowStage {
+		return offer.WorkflowStage{Stage: offer.Stage{Role: role, Model: model, Effort: "medium", Rounds: rounds}, PrivateModel: private}
+	}
+	workflow := func(change func(s map[string]*offer.WorkflowStage)) offer.Workflow {
+		w := offer.Workflow{Name: "careful", Stages: []offer.WorkflowStage{
+			stage("scoper", "gemini-standard", "agent-default", 0), stage("implementer", "agent-default", "", 0),
+			stage("judge", "tier-light", "", 2), stage("reviewer", "gemini-standard", "agent-default", 2),
+		}}
+		by := map[string]*offer.WorkflowStage{}
+		for i := range w.Stages {
+			by[w.Stages[i].Role] = &w.Stages[i]
+		}
+		change(by)
+		return w
+	}
+	model := func(role, model, private string) func(map[string]*offer.WorkflowStage) {
+		return func(s map[string]*offer.WorkflowStage) { s[role].Model, s[role].PrivateModel = model, private }
+	}
+
+	two := []v1alpha1.Task{
+		ranIn("careful", 1, used("scoper", 10), used("implementer", 500), used("reviewer", 40), used("reviewer", 20)),
+		ranIn("careful", 2, used("scoper", 10), used("implementer", 500)), // it failed before anyone reviewed it
+	}
+	private := ranIn("careful", 3, used("scoper", 10), used("reviewer", 60))
+	private.Spec.DataClass = "internal"
+	steppedUp := ranIn("careful", 3, used("implementer", 500), used("reviewer", 1000), used("scoper", 10), used("reviewer", 60))
+	steppedUp.Status.RunsBeforeStep = 2
+	split := ranIn("careful", 3, used("scoper", 10))
+	part := ranIn("careful", 2, used("implementer", 500), used("reviewer", 60))
+	part.Spec.Parent, part.Status.Profile = &v1alpha1.Parent{Task: split.Name}, nil // a part runs its parent's workflow, and names none
+	uncounted := ranIn("careful", 3, used("reviewer", 60))
+	uncounted.Status.Runs[0].TokensByKind = v1alpha1.TokenKinds{}
+	running := ranIn("careful", 3, used("reviewer", 60))
+	running.Status.Phase = v1alpha1.PhaseReviewing
+	review := ranIn("careful", 3, used("reviewer", 60))
+	review.Spec.Template = "review"
+
+	for name, tc := range map[string]struct {
+		change func(map[string]*offer.WorkflowStage)
+		tasks  []v1alpha1.Task
+		want   string
+	}{
+		"a cheaper model, and a task its stage never ran in": {model("reviewer", "mistral-light", "agent-default"), two,
+			`{"tasks":2,"usdPerTask":-0.06}`},
+		"a dearer one":    {model("scoper", "kimi-frontier", "agent-default"), two, `{"tasks":2,"usdPerTask":0.02}`},
+		"nothing changed": {func(map[string]*offer.WorkflowStage) {}, two, `{"tasks":2}`},
+		"two stages": {func(s map[string]*offer.WorkflowStage) {
+			s["reviewer"].Model, s["scoper"].Model = "mistral-light", "agent-default"
+		}, two, `{"tasks":2,"usdPerTask":-0.07}`},
+		"one of two models has no price": {func(s map[string]*offer.WorkflowStage) {
+			s["reviewer"].Model, s["scoper"].Model = "tier-light", "agent-default"
+		}, two, `{"tasks":2,"usdPerTask":-0.01,"unknown":[{"stage":"reviewer","name":"model","unpriced":"tier-light"}]}`},
+		"only the last tasks": {model("reviewer", "mistral-light", "agent-default"), append([]v1alpha1.Task{
+			ranIn("careful", 4, used("reviewer", 10)), ranIn("careful", 5, used("reviewer", 10))}, two...),
+			`{"tasks":2,"usdPerTask":-0.02}`},
+		"private code runs on another model": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{private},
+			`{"tasks":1,"usdPerTask":0}`},
+		"private code follows the change": {model("reviewer", "mistral-light", ""), []v1alpha1.Task{private},
+			`{"tasks":1,"usdPerTask":-0.06}`},
+		"a task that stepped up into it": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{steppedUp},
+			`{"tasks":1,"usdPerTask":-0.12}`},
+		"a split is one task": {model("reviewer", "mistral-light", "agent-default"), []v1alpha1.Task{part, split},
+			`{"tasks":1,"usdPerTask":-0.12}`},
+		"not a task of another workflow, a running one or a review": {model("reviewer", "mistral-light", "agent-default"),
+			append([]v1alpha1.Task{running, review, ranIn("standard", 9, used("reviewer", 60))}, two...), `{"tasks":2,"usdPerTask":-0.06}`},
+		"not a task whose tokens are not told apart": {model("reviewer", "mistral-light", "agent-default"), append([]v1alpha1.Task{uncounted}, two...),
+			`{"tasks":2,"usdPerTask":-0.06}`},
+		"its stage never ran": {model("reviewer", "mistral-light", "agent-default"), two[1:],
+			`{"tasks":1,"unknown":[{"stage":"reviewer","name":"model"}]}`},
+		"no task yet": {model("reviewer", "mistral-light", "agent-default"), nil,
+			`{"tasks":0,"unknown":[{"stage":"reviewer","name":"model"}]}`},
+		"an effort, rounds and the rest": {func(s map[string]*offer.WorkflowStage) {
+			s["scoper"].MaxParts, s["reviewer"].Effort, s["reviewer"].Rounds = 4, "high", 1
+			s["implementer"].Checks, s["implementer"].Search, s["implementer"].StallSteps = true, true, 80
+		}, two, `{"tasks":2,"unknown":[{"stage":"scoper","name":"split"},{"stage":"implementer","name":"checks"},{"stage":"implementer","name":"search"},` +
+			`{"stage":"implementer","name":"stall"},{"stage":"reviewer","name":"effort"},{"stage":"reviewer","name":"maxRounds"}]}`},
+		"the implementer's model and its judge's": {func(s map[string]*offer.WorkflowStage) {
+			s["implementer"].Model, s["judge"].Model = "gemini-standard", "mistral-light"
+		}, two, `{"tasks":2,"unknown":[{"stage":"implementer","name":"model","countedWith":"judge"},{"stage":"judge","name":"judge"}]}`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			before := workflow(func(map[string]*offer.WorkflowStage) {})
+			got, err := json.Marshal(EstimateOf(dryRunTestConfig(), before, workflow(tc.change), tc.tasks, 2, price))
+			if err != nil {
+				t.Fatal(err)
+			}
+			if string(got) != tc.want {
+				t.Fatalf("got  %s\nwant %s", got, tc.want)
+			}
+		})
+	}
+
+	t.Run("a stage more, and no judge", func(t *testing.T) {
+		before, after := workflow(func(map[string]*offer.WorkflowStage) {}), workflow(func(map[string]*offer.WorkflowStage) {})
+		after.Stages = append([]offer.WorkflowStage{stage("tester", "agent-default", "", 0)}, after.Stages[0], after.Stages[1], after.Stages[3])
+		got, _ := json.Marshal(EstimateOf(dryRunTestConfig(), before, after, two, 2, price))
+		if want := `{"tasks":2,"unknown":[{"stage":"tester","name":"stages"},{"stage":"judge","name":"judge"}]}`; string(got) != want {
+			t.Fatalf("got  %s\nwant %s", got, want)
+		}
+	})
+	t.Run("stages that triage chooses", func(t *testing.T) {
+		if got := EstimateOf(dryRunTestConfig(), offer.Workflow{Name: "old"}, workflow(func(map[string]*offer.WorkflowStage) {}), two, 2, price); got != nil {
+			t.Fatalf("got %+v, want none", got)
+		}
+	})
+}
+
+// Most of the money goes to the implementer. Its tokens are its own unless a judge or code search works inside its runs,
+// on a model of its own.
+func TestAnEstimateOfAnImplementersModel(t *testing.T) {
+	perToken := map[string]int64{"agent-default": 3, "mistral-light": 1}
+	price := func(alias, _ string, tokens v1alpha1.TokenKinds) (int64, bool) {
+		p, ok := perToken[alias]
+		return p * tokens.Input, ok
+	}
+	workflow := func(model string, search bool, judge ...string) offer.Workflow {
+		w := offer.Workflow{Name: "standard", Stages: []offer.WorkflowStage{{Stage: offer.Stage{Role: "implementer", Model: model, Search: search}}}}
+		for _, m := range judge {
+			w.Stages = append(w.Stages, offer.WorkflowStage{Stage: offer.Stage{Role: "judge", Model: m}})
+		}
+		return w
+	}
+	judged := ranIn("standard", 3, used("implementer", 90))
+	judged.Status.Runs[0].JudgeMicroUSD = 1
+	mixed := ranIn("standard", 4, used("implementer", 90))
+	mixed.Status.Runs[0].Provenance.ServedModels = []string{"glm-5.3", "mistral-small-2603"}
+	tasks := []v1alpha1.Task{ranIn("standard", 1, used("implementer", 50), used("reviewer", 10)), ranIn("standard", 2, used("implementer", 30)), judged, mixed}
+
+	for name, tc := range map[string]struct {
+		before, after offer.Workflow
+		want          string
+	}{
+		"its tokens are its own": {workflow("agent-default", false), workflow("mistral-light", false), `{"tasks":2,"usdPerTask":-0.08}`},
+		"they are its judge's too": {workflow("agent-default", false, "tier-light"), workflow("mistral-light", false, "tier-light"),
+			`{"tasks":4,"unknown":[{"stage":"implementer","name":"model","countedWith":"judge"}]}`},
+		"they are code search's too": {workflow("agent-default", true), workflow("mistral-light", true),
+			`{"tasks":4,"unknown":[{"stage":"implementer","name":"model","countedWith":"search"}]}`},
+		"it gets a judge with the change": {workflow("agent-default", false), workflow("mistral-light", false, "tier-light"),
+			`{"tasks":2,"usdPerTask":-0.08,"unknown":[{"stage":"judge","name":"judge"}]}`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got, err := json.Marshal(EstimateOf(dryRunTestConfig(), tc.before, tc.after, tasks, 20, price))
+			if err != nil {
+				t.Fatal(err)
+			}
+			if string(got) != tc.want {
+				t.Fatalf("got  %s\nwant %s", got, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/stages -run TestAnEstimate -count=1
```

Expected: it does not build. `undefined: EstimateOf`.

- [ ] **Step 3: Price the same tokens twice**

The tasks are the newest that ended in the workflow. Three rules keep the sum honest:

- **A task that stepped up** counts with its runs after the step, and a split is one task with all the runs of its parts. A part runs its parent's workflow and records none of its own, so it has no `status.profile`.
- **A task whose stage never ran** counts as zero: it failed before the reviewer, and another reviewer would not have changed that.
- **A task whose tokens nobody can tell apart** is left out, for the stages that change model.

````diff
--- a/internal/factory/stages/dryrun.go
+++ b/internal/factory/stages/dryrun.go
@@ -101,26 +101,10 @@ func DryRun(cfg *config.Config, workflowName string, p config.HarnessProfile, re
 		last = MaxLast
 	}
 
-	var ended []v1alpha1.Task
-	for _, t := range tasks {
-		if !v1alpha1.TerminalPhase(t.Status.Phase) {
-			continue
-		}
-		if repository != "" && !strings.EqualFold(t.Spec.Repository, repository) {
-			continue
-		}
-		ended = append(ended, t)
+	ended := newestEnded(tasks)
+	if repository != "" {
+		ended = slices.DeleteFunc(ended, func(t v1alpha1.Task) bool { return !strings.EqualFold(t.Spec.Repository, repository) })
 	}
-	slices.SortFunc(ended, func(a, b v1alpha1.Task) int {
-		ta, tb := taskTime(&a), taskTime(&b)
-		if !ta.Equal(tb) {
-			if ta.After(tb) {
-				return -1
-			}
-			return 1
-		}
-		return cmp.Compare(b.Name, a.Name)
-	})
 
 	// Build per-(class, stage) dollar sample distributions across all ended tasks in scope.
 	samples := map[string]map[string][]float64{}
@@ -251,6 +235,20 @@ func DryRun(cfg *config.Config, workflowName string, p config.HarnessProfile, re
 	return res
 }
 
+// newestEnded are the tasks that have ended, the newest first.
+func newestEnded(tasks []v1alpha1.Task) []v1alpha1.Task {
+	var ended []v1alpha1.Task
+	for _, t := range tasks {
+		if v1alpha1.TerminalPhase(t.Status.Phase) {
+			ended = append(ended, t)
+		}
+	}
+	slices.SortFunc(ended, func(a, b v1alpha1.Task) int {
+		return cmp.Or(taskTime(&b).Compare(taskTime(&a)), cmp.Compare(b.Name, a.Name))
+	})
+	return ended
+}
+
 // actualTaskStages extracts the ordered canonical stage keys that ran on t and each stage's
 // recorded micro-USD cost from t.Status.Stages.
 func actualTaskStages(t *v1alpha1.Task) ([]string, map[string]int64) {
new file mode 100644
--- /dev/null
+++ b/internal/factory/stages/estimate.go
@@ -0,0 +1,206 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package stages
+
+import (
+	"cmp"
+	"math"
+	"slices"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// Price is what tokens cost, in micro-USD, on the model that alias names for code of dataClass; false when it has no
+// price.
+type Price func(alias, dataClass string, tokens v1alpha1.TokenKinds) (int64, bool)
+
+// Estimate is what a change to a workflow does to the cost of a task, if it uses as many tokens as the last ones did.
+type Estimate struct {
+	// Tasks is how many ended tasks the tokens are from.
+	Tasks int `json:"tasks"`
+	// USDPerTask is what a task costs more, or less below 0, on the models that changed. It is absent when none did, or
+	// none that can be priced.
+	USDPerTask *float64 `json:"usdPerTask,omitempty"`
+	// Unknown are the changes that past tokens do not price.
+	Unknown []StageSetting `json:"unknown,omitempty"`
+}
+
+// StageSetting is a setting of a stage, by its name in a stage's from; "stages" is the stage itself, new or gone.
+type StageSetting struct {
+	Stage string `json:"stage"`
+	Name  string `json:"name"`
+	// Unpriced is the model that has no price, and CountedWith the judge or the search whose tokens are counted with the
+	// stage's own, when that is why an estimate leaves it out.
+	Unpriced    string `json:"unpriced,omitempty"`
+	CountedWith string `json:"countedWith,omitempty"`
+}
+
+// EstimateOf prices a workflow's change from before to after on the tokens of the newest tasks that ended in it, at
+// most last. It is nil for a workflow whose stages triage chooses for each task.
+func EstimateOf(cfg *config.Config, before, after offer.Workflow, tasks []v1alpha1.Task, last int, price Price) *Estimate {
+	if len(before.Stages) == 0 || len(after.Stages) == 0 {
+		return nil
+	}
+	changed := changesOf(before, after)
+	ended := lastIn(cfg, before.Name, tasks, last, func(r v1alpha1.RunRecord) bool {
+		return ownTokens(r) || !slices.Contains(changed, StageSetting{Stage: roleOf(r), Name: "model"})
+	})
+	e, micro := &Estimate{Tasks: len(ended)}, int64(0)
+	for _, s := range changed {
+		if s.Name == "model" && s.CountedWith == "" {
+			was, _ := stageIn(before, s.Stage)
+			now, _ := stageIn(after, s.Stage)
+			more, unpriced, ok := repriced(was, now, ended, price)
+			if ok {
+				micro += more
+				e.USDPerTask = new(math.Round(float64(micro)/float64(len(ended))/100) / 1e4)
+				continue
+			}
+			s.Unpriced = unpriced
+		}
+		e.Unknown = append(e.Unknown, s)
+	}
+	return e
+}
+
+// countedWith is what works on a model of its own inside the runs of stage s of w, so that nobody tells its tokens from
+// theirs: an implementer's judge, or its code search.
+func countedWith(w offer.Workflow, s offer.WorkflowStage) string {
+	_, judged := stageIn(w, "judge")
+	switch {
+	case s.Role != "implementer":
+	case judged:
+		return "judge"
+	case s.Search:
+		return "search"
+	}
+	return ""
+}
+
+// ownTokens is whether the tokens of run r are known by kind, and are all its stage's own: one model served them, and no
+// judge. A run on private code may have a summary of its conversation made on a light model.
+func ownTokens(r v1alpha1.RunRecord) bool {
+	return r.JudgeMicroUSD == 0 && len(r.Provenance.ServedModels) < 2 && (r.Tokens == 0 || r.TokensByKind != v1alpha1.TokenKinds{})
+}
+
+// changesOf are the settings that differ between two versions of a workflow, a stage at a time.
+func changesOf(before, after offer.Workflow) []StageSetting {
+	var out []StageSetting
+	for i, s := range slices.Concat(after.Stages, before.Stages) {
+		was, had := stageIn(before, s.Role)
+		now, has := stageIn(after, s.Role)
+		model, whole := "model", "stages"
+		if s.Role == "judge" { // it is a setting of the implementer's
+			model, whole = s.Role, s.Role
+		}
+		switch {
+		case i >= len(after.Stages) && has: // compared already
+			continue
+		case had != has:
+			out = append(out, StageSetting{Stage: s.Role, Name: whole})
+			continue
+		}
+		for _, setting := range []struct {
+			name    string
+			changed bool
+		}{
+			{model, was.Model != now.Model || was.PrivateModel != now.PrivateModel}, {"effort", was.Effort != now.Effort},
+			{"split", was.MaxParts != now.MaxParts}, {"when", was.When != now.When}, {"checks", was.Checks != now.Checks},
+			{"search", was.Search != now.Search}, {"stall", was.StallSteps != now.StallSteps}, {"maxRounds", was.Rounds != now.Rounds},
+		} {
+			if setting.changed {
+				c := StageSetting{Stage: s.Role, Name: setting.name}
+				if c.Name == "model" {
+					c.CountedWith = countedWith(before, was)
+				}
+				out = append(out, c)
+			}
+		}
+	}
+	return out
+}
+
+// stageIn is the stage of w that role runs, false when it has none.
+func stageIn(w offer.Workflow, role string) (offer.WorkflowStage, bool) {
+	i := slices.IndexFunc(w.Stages, func(s offer.WorkflowStage) bool { return s.Role == role })
+	if i < 0 {
+		return offer.WorkflowStage{}, false
+	}
+	return w.Stages[i], true
+}
+
+// taskRuns is a task that ended in a workflow, with the runs it had there and those of its parts.
+type taskRuns struct {
+	dataClass string
+	runs      []v1alpha1.RunRecord
+}
+
+// lastIn are the newest tasks that ended in workflow name, at most last, each with every run told: not a review or a
+// report, which its stages do not run.
+func lastIn(cfg *config.Config, name string, tasks []v1alpha1.Task, last int, told func(v1alpha1.RunRecord) bool) []taskRuns {
+	in := func(t *v1alpha1.Task) []v1alpha1.RunRecord {
+		if p := t.Status.Profile; p == nil || p.Name != name {
+			return nil
+		}
+		return t.Status.Runs[min(int(t.Status.RunsBeforeStep), len(t.Status.Runs)):]
+	}
+	parts := map[string][]v1alpha1.RunRecord{} // a part runs its parent's workflow, and names none
+	for i := range tasks {
+		if p := tasks[i].Spec.Parent; p != nil {
+			parts[p.Task] = append(parts[p.Task], tasks[i].Status.Runs...)
+		}
+	}
+	var out []taskRuns
+	for _, t := range newestEnded(tasks) {
+		runs := in(&t)
+		switch {
+		case len(out) == last:
+			return out
+		case len(runs) == 0, t.Spec.Parent != nil, cfg.Investigates(t.Spec.Template), cfg.ReviewsOnly(t.Spec.Template):
+			continue
+		}
+		runs = slices.Concat(runs, parts[t.Name])
+		if !slices.ContainsFunc(runs, func(r v1alpha1.RunRecord) bool { return !told(r) }) {
+			out = append(out, taskRuns{t.Spec.DataClass, runs})
+		}
+	}
+	return out
+}
+
+// roleOf is the role that a run has in its workflow.
+func roleOf(r v1alpha1.RunRecord) string { return cmp.Or(r.Persona, r.Role) }
+
+// repriced is what the runs of stage was, in tasks, cost more on now's model than on its own, in micro-USD. It is false
+// when the stage never ran, or when one of the models has no price: unpriced is its name.
+func repriced(was, now offer.WorkflowStage, tasks []taskRuns, price Price) (micro int64, unpriced string, ok bool) {
+	on := func(s offer.WorkflowStage, dataClass string) string {
+		if dataClass == "public" {
+			return s.Model
+		}
+		return cmp.Or(s.PrivateModel, s.Model)
+	}
+	for _, t := range tasks {
+		from, to := on(was, t.dataClass), on(now, t.dataClass)
+		for _, r := range t.runs {
+			if roleOf(r) != was.Role {
+				continue
+			}
+			ok = true
+			if from == to {
+				continue
+			}
+			more, priced := price(to, t.dataClass, r.TokensByKind)
+			if !priced {
+				return 0, to, false
+			}
+			less, priced := price(from, t.dataClass, r.TokensByKind)
+			if !priced {
+				return 0, from, false
+			}
+			micro += more - less
+		}
+	}
+	return micro, "", ok
+}
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/stages -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/stages
git commit -m "feat(factory): price a workflow's change of model on its last tasks"
```

## Task 4: The factory's route tries a change

**Files:**
- Modify: `internal/factory/api/dryrun.go`, `internal/factory/stages/dryrun.go`, `internal/factory/catalogue/workflows.go`, `internal/factory/config/config.go`, `website/content/docs/reference/api.md`
- Test: `internal/factory/api/dryrun_test.go`

**Interfaces:**
- Consumes:
  - `CompileCandidate`, `ChangedWorkflow` and `EstimateOf`, from tasks 1 to 3
  - `(*api.Server).readableRepositories(w http.ResponseWriter, r *http.Request, cfg *config.Config) (out []string, ok bool, err error)`
  - `meter.PriceOf(prices map[string]config.Price, u meter.ModelUsage, models ...string) (int64, bool)`: the first of `models` that has a price
- Produces:
  - `stages.DryRunRequest.Changes map[string]config.StageChange`, JSON `changes`
  - `stages.DryRunResult.Entry string`, `.After *offer.Workflow` and `.Estimate *Estimate`, JSON `entry`, `after` and `estimate`
  - `catalogue.WorkflowOf(cfg *config.Config, readable []string, name string) (Workflow, bool)`, which `Workflows` now uses
  - `config.ServedModel(model string) string`: the model behind a provider's alias

- [ ] **Step 1: Write the failing tests**

The last check of `TestATriedChange` compares the config before and after: a trial changes nothing.

````diff
--- a/internal/factory/api/dryrun_test.go
+++ b/internal/factory/api/dryrun_test.go
@@ -7,6 +7,9 @@ import (
 	"encoding/json"
 	"net/http"
 	"net/http/httptest"
+	"os"
+	"slices"
+	"strings"
 	"testing"
 	"time"
 
@@ -15,6 +18,9 @@ import (
 	"sigs.k8s.io/controller-runtime/pkg/client/fake"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/stages"
 	"github.com/Smana/maku/internal/policy"
 )
@@ -126,3 +132,205 @@ workflows:
 		t.Fatalf("invalid definition: status = %d, want 400 (body=%s)", w3.Code, w3.Body.String())
 	}
 }
+
+// acmeServer serves ../catalogue/testdata/workflows.yaml over tasks. The person human reads acme/docs and acme/web, and
+// nonmaint acme/web alone.
+func acmeServer(t *testing.T, tasks ...v1alpha1.Task) *Server {
+	t.Helper()
+	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	s := catalogueServer(false)
+	s.Cfg, s.Namespace = cfg, "agents"
+	s.Owned = func(string) bool { return true }
+	s.Auth.(byToken)["flaky"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:9", Sub: "9"}
+	s.Access = routineReadWriteAccess{
+		reads:  map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true},
+		errFor: map[string]bool{"human:9": true},
+	}
+	sch := runtime.NewScheme()
+	_ = v1alpha1.AddToScheme(sch)
+	s.Rooms = fake.NewClientBuilder().WithScheme(sch).WithLists(&v1alpha1.TaskList{Items: tasks}).Build()
+	return s
+}
+
+// ranIn is a public task of repository that ended in workflow: its implementer read a million tokens, and its reviewer
+// this many.
+func ranIn(workflow, name, repository string, millions int64) v1alpha1.Task {
+	ended := metav1.NewTime(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
+	run := func(id, role, trigger string, millions int64) v1alpha1.RunRecord {
+		return v1alpha1.RunRecord{ID: id, Role: role, Trigger: trigger, Tokens: millions * 1e6, TokensByKind: v1alpha1.TokenKinds{Input: millions * 1e6}}
+	}
+	return v1alpha1.Task{
+		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "agents"},
+		Spec:       v1alpha1.TaskSpec{Repository: repository, Template: "pair", DataClass: "public"},
+		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseDone, EndedAt: &ended, Profile: &v1alpha1.ProfileStatus{Name: workflow},
+			Runs: []v1alpha1.RunRecord{run("aaaaaaaa", "implementer", "initial", 1), run("aaaaaaab", "reviewer", "review", millions)}},
+	}
+}
+
+// WP3: a change tried on the page answers with the entry to copy, the workflow it makes and what it does to a task's
+// cost, from the tasks the person can read. It changes nothing.
+func TestATriedChange(t *testing.T) {
+	s := acmeServer(t, ranIn("standard", "aaaaaaa2", "acme/docs", 1), ranIn("standard", "aaaaaaa3", "acme/web", 2),
+		ranIn("standard", "aaaaaaa4", "acme/api", 90), ranIn("quick", "aaaaaaa5", "acme/web", 0))
+	was, err := json.Marshal(s.Cfg)
+	if err != nil {
+		t.Fatal(err)
+	}
+	try := func(t *testing.T, token, body string) (*httptest.ResponseRecorder, stages.DryRunResult) {
+		t.Helper()
+		w := postJSONAs(t, s.Handler(), token, "/v1/workflows/dry-run", json.RawMessage(body))
+		var out stages.DryRunResult
+		if w.Code == http.StatusOK {
+			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
+				t.Fatal(err)
+			}
+		}
+		return w, out
+	}
+
+	t.Run("a stage's settings", func(t *testing.T) {
+		w, got := try(t, "human", `{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light", "effort": "", "maxRounds": 1}}}`)
+		if w.Code != http.StatusOK {
+			t.Fatalf("%d %s", w.Code, w.Body)
+		}
+		if want := "workflows:\n  standard:\n    models: {reviewer: tier-light}\n    overrides:\n      reviewer: {maxRounds: 1}\n"; got.Entry != want {
+			t.Errorf("entry\n%swant\n%s", got.Entry, want)
+		}
+		after, err := json.Marshal(got.After)
+		if err != nil {
+			t.Fatal(err)
+		}
+		if want := `{"role":"reviewer","model":"tier-light","effort":"high","rounds":1,"tier":"frontier","from":{"effort":"agent","maxRounds":"yours","model":"yours"}}`; !strings.Contains(string(after), want) {
+			t.Errorf("after %s\nwant %s in it", after, want)
+		}
+		if got.After == nil || !slices.Equal(got.After.DefaultIn, []string{"acme/docs", "acme/web"}) {
+			t.Errorf("after %s, want the repositories the person reads in it", after)
+		}
+		// Three million tokens in two tasks, at $0.10 a million and not $1.50.
+		estimate, _ := json.Marshal(got.Estimate)
+		if want := `{"tasks":2,"usdPerTask":-2.1,"unknown":[{"stage":"reviewer","name":"effort"},{"stage":"reviewer","name":"maxRounds"}]}`; string(estimate) != want {
+			t.Errorf("estimate %s\nwant     %s", estimate, want)
+		}
+	})
+	t.Run("a stage back to the shipped one", func(t *testing.T) {
+		w, got := try(t, "human", `{"workflow": "standard", "changes": {"reviewer": {"shipped": true}}}`)
+		if want := "workflows:\n  standard: {}\n"; w.Code != http.StatusOK || got.Entry != want {
+			t.Errorf("%d, entry %q, want %q", w.Code, got.Entry, want)
+		}
+	})
+	t.Run("a definition of a workflow it has", func(t *testing.T) {
+		// A frontier budget puts its implementer on kimi-frontier, at $3.00 a million tokens and not $1.40.
+		w, got := try(t, "human", `{"workflow": "quick", "definition": "{budget: frontier, stepUp: none}"}`)
+		estimate, _ := json.Marshal(got.Estimate)
+		if want := `{"tasks":1,"usdPerTask":1.6}`; w.Code != http.StatusOK || got.Entry != "" || got.After == nil || string(estimate) != want {
+			t.Errorf("%d %s\nwant the estimate %s", w.Code, w.Body, want)
+		}
+	})
+	t.Run("a definition of a new one", func(t *testing.T) {
+		w, got := try(t, "human", `{"workflow": "mine", "definition": "stages: [{role: implementer}]"}`)
+		if w.Code != http.StatusOK || got.After == nil || got.Estimate != nil {
+			t.Errorf("%d %s", w.Code, w.Body)
+		}
+	})
+	t.Run("GitHub does not answer for one of their repositories", func(t *testing.T) {
+		defer func(a WriteChecker) { s.Access = a }(s.Access)
+		s.Access = partlyAnswered{s.Access.(routineReadWriteAccess), "acme/web"}
+		for _, body := range []string{`{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light"}}}`, `{"workflow": "quick", "definition": "{budget: frontier, stepUp: none}"}`} {
+			if w, got := try(t, "human", body); w.Code != http.StatusOK || got.After == nil || got.Estimate != nil { // part of their tasks would read as all
+				t.Errorf("%d %s\nwant it tried, with no estimate", w.Code, w.Body)
+			}
+		}
+		if w, got := try(t, "human", `{"workflow": "standard", "repository": "acme/docs", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 1 {
+			t.Errorf("%d %s\nwant an estimate: the one it names did answer", w.Code, w.Body)
+		}
+	})
+	t.Run("one repository", func(t *testing.T) {
+		if w, got := try(t, "human", `{"workflow": "standard", "repository": "acme/Docs", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 1 {
+			t.Errorf("%d %s", w.Code, w.Body)
+		}
+	})
+
+	for name, tc := range map[string]struct {
+		token, body string
+		code        int
+		want        string
+	}{
+		"a model that is none": {"human", `{"workflow": "careful", "changes": {"reviewer": {"model": "gpt-9"}}}`, http.StatusBadRequest,
+			`{"detail":"workflows.careful.models.reviewer: \"gpt-9\" is not a model alias","error":"invalid_definition"}`},
+		"a stage it does not have": {"human", `{"workflow": "quick", "changes": {"reviewer": {"maxRounds": 1}}}`, http.StatusBadRequest,
+			`{"detail":"workflows.quick: it has no reviewer","error":"invalid_definition"}`},
+		"a change to a definition": {"human", `{"workflow": "quick", "definition": "{}", "changes": {"implementer": {"search": true}}}`, http.StatusBadRequest,
+			`{"error":"changes_or_definition"}`},
+		"no workflow of that name":          {"human", `{"workflow": "deep", "changes": {"reviewer": {"maxRounds": 1}}}`, http.StatusNotFound, `{"error":"unknown_workflow"}`},
+		"a repository they do not read":     {"human", `{"workflow": "quick", "repository": "acme/api"}`, http.StatusNotFound, `{"error":"not_found"}`},
+		"someone who reads none":            {"reader", `{"workflow": "quick"}`, http.StatusNotFound, `{"error":"not_found"}`},
+		"GitHub does not say what they can": {"flaky", `{"workflow": "quick"}`, http.StatusServiceUnavailable, `{"error":"link_unverified"}`},
+		"nobody":                            {"", `{"workflow": "quick"}`, http.StatusUnauthorized, `{"error":"unauthenticated"}`},
+		"a program":                         {"machine", `{"workflow": "quick"}`, http.StatusForbidden, `{"error":"human_only"}`},
+		"a program with a sponsor":          {"slack", `{"workflow": "quick"}`, http.StatusForbidden, `{"error":"human_only"}`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if w, _ := try(t, tc.token, tc.body); w.Code != tc.code || strings.TrimSpace(w.Body.String()) != tc.want {
+				t.Fatalf("%d %s\nwant %d %s", w.Code, w.Body, tc.code, tc.want)
+			}
+		})
+	}
+	t.Run("the broker, for a person signed in to it", func(t *testing.T) {
+		if w, got := try(t, "system-with-sub", `{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 3 {
+			t.Errorf("%d %s", w.Code, w.Body)
+		}
+	})
+	if now, err := json.Marshal(s.Cfg); err != nil || !bytes.Equal(now, was) {
+		t.Errorf("the config changed: %v\n%s\nwas\n%s", err, now, was)
+	}
+}
+
+// A model's price is the one the meter would use: of the model that serves it. Nobody has written down which one serves
+// a name of the gateway's own, so the last implementer that asked for it tells.
+func TestThePriceOfAModel(t *testing.T) {
+	asked := func(hour int, alias, dataClass string, run v1alpha1.RunRecord) v1alpha1.Task {
+		at := metav1.NewTime(time.Date(2027, 1, 1, hour, 0, 0, 0, time.UTC))
+		run.Started = &at
+		return v1alpha1.Task{Spec: v1alpha1.TaskSpec{DataClass: dataClass, Budget: v1alpha1.Budget{Model: alias}}, Status: v1alpha1.TaskStatus{Runs: []v1alpha1.RunRecord{run}}}
+	}
+	run := func(role, source string, served ...string) v1alpha1.RunRecord {
+		return v1alpha1.RunRecord{Role: role, Provenance: v1alpha1.RunProvenance{ModelSource: source, ServedModels: served}}
+	}
+	stepped := asked(9, "tier-light", "public", run("implementer", "tier", "glm-5.3"))
+	stepped.Status.RunsBeforeStep = 1 // on the model of the workflow it left
+	tasks := []v1alpha1.Task{
+		asked(3, "agent-default", "public", run("implementer", "tier", "glm-5.3")),
+		asked(1, "agent-default", "public", run("implementer", "tier", "k3.1-pro")),
+		asked(4, "agent-default", "public", run("implementer", "tier", "k3.1-pro", "mistral-small-2603")), // its judge's too
+		asked(5, "agent-default", "public", run("implementer", "label", "k3.1-pro")),
+		asked(6, "agent-default", "public", run("reviewer", "tier", "k3.1-pro")),
+		asked(7, "agent-default", "internal", run("implementer", "tier", "glm-5.3-private")),
+		stepped,
+	}
+	prices := map[string]config.Price{"glm-5.3": {Input: 2}, "k3.1-pro": {Input: 3}, "gemini-4-neon": {Input: 4}, "tier-frontier": {Input: 9}}
+	price := priceOf(&config.Config{Meter: config.Meter{Prices: prices}}, tasks)
+	for name, tc := range map[string]struct {
+		alias, dataClass string
+		want             int64 // for a token, 0 when nobody knows
+	}{
+		"a provider's":                          {"gemini-standard", "public", 4},
+		"a provider's that has no price":        {"mistral-light", "public", 0},
+		"the gateway's, from the last run":      {"agent-default", "public", 2},
+		"the gateway's, for private code":       {"agent-default", "internal", 0},
+		"the gateway's that nothing has run on": {"tier-light", "public", 0},
+		"one priced by its own name":            {"tier-frontier", "public", 9},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got, ok := price(tc.alias, tc.dataClass, v1alpha1.TokenKinds{Input: 1}); got != tc.want || ok != (tc.want != 0) {
+				t.Fatalf("got %d %v, want %d", got, ok, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/api -run 'TestATriedChange|TestThePriceOfAModel' -count=1
```

Expected: it does not build. `got.Entry undefined (type stages.DryRunResult has no field or method Entry)`, and the same for `After` and `Estimate`.

- [ ] **Step 3: Write the entry, load it, price it**

**Who may ask.** The people who see the page: anyone signed in who can read one repository. The tasks are those of the repositories they read. A program may not ask.

**When GitHub does not answer for a repository.** The trial still answers, with its entry and without an estimate: one from the other repositories would read as one from all of them. `unverified` keeps that error apart from a refused definition.

**A model's price.** The meter prices the model that served the tokens. `gemini-standard` names one, since the gateway pins it. `agent-default` does not: only the gateway knows what serves it. So `priceOf` looks at the last implementer of a task that asked for that name, and takes the model that answered. When that fails, it looks for the name itself in `meter.prices`. A name with neither has no price.

````diff
--- a/internal/factory/api/dryrun.go
+++ b/internal/factory/api/dryrun.go
@@ -3,8 +3,8 @@
 package api
 
 import (
+	"cmp"
 	"encoding/json"
-	"errors"
 	"net/http"
 	"slices"
 	"strings"
@@ -12,9 +12,9 @@ import (
 	"sigs.k8s.io/controller-runtime/pkg/client"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
-	"github.com/Smana/maku/internal/authn"
-	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/meter"
 	"github.com/Smana/maku/internal/factory/stages"
 )
 
@@ -24,79 +24,67 @@ const workflowDryRunRoute = "POST /v1/workflows/dry-run"
 // maxDryRunBody bounds a POST /v1/workflows/dry-run request body.
 const maxDryRunBody = 128 << 10
 
-// workflowDryRun is POST /v1/workflows/dry-run (WR11, Task I5): simulates a named workflow (or an
-// unstored candidate YAML definition compiled in memory without mutating config or cluster state)
-// over recent ended Tasks readable by the caller.
+// workflowDryRun is POST /v1/workflows/dry-run (WR11, WP3): a workflow as it is, as a definition writes it or with changes
+// to its stages, over recent ended tasks. Its callers are the people who see the Workflows page, and its tasks are those of
+// the repositories they read. It writes nothing.
 func (s *Server) workflowDryRun(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, err := s.Auth.Authenticate(r)
-	switch {
-	case errors.Is(err, authn.ErrForbidden):
-		refuse(w, http.StatusForbidden, "not_permitted")
-		return
-	case err != nil:
-		refuse(w, http.StatusUnauthorized, "unauthenticated")
-		return
-	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
-		refuse(w, http.StatusForbidden, "human_only")
-		return
-	}
-	if (s.Groups.Member != "" || s.Groups.Admin != "") &&
-		!slices.Contains(p.Groups, s.Groups.Member) && !slices.Contains(p.Groups, s.Groups.Admin) {
-		refuse(w, http.StatusForbidden, "not_permitted")
-		return
-	}
+	// Authenticate once inside readableRepositories with allowSponsored=false (rejects sponsored principals with human_only).
+	readable, ok, unverified := s.readableRepositories(w, r, cfg, false)
+	if !ok {
+		return
+	}
-
 	var req stages.DryRunRequest
 	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDryRunBody))
 	dec.DisallowUnknownFields()
-	if err := dec.Decode(&req); err != nil {
+	if derr := dec.Decode(&req); derr != nil {
 		refuse(w, http.StatusBadRequest, "bad_json")
 		return
 	}
-	if req.Workflow == "" {
+	if req.Repository != "" {
+		readable = slices.DeleteFunc(readable, func(name string) bool { return !strings.EqualFold(name, req.Repository) })
+		if len(readable) > 0 {
+			unverified = nil // another one's
+		}
+	}
+	_, exists := cfg.Workflow(req.Workflow)
+	defined := strings.TrimSpace(req.Definition) != ""
+	switch {
+	case req.Workflow == "":
 		refuse(w, http.StatusBadRequest, "workflow_required")
 		return
-	}
-	if req.Last < 0 {
+	case req.Last < 0:
 		refuse(w, http.StatusBadRequest, "bad_last")
 		return
-	}
-	last := req.Last
-	if last == 0 {
-		last = stages.DefaultDryRunLast
-	}
-	if last > stages.MaxLast {
-		last = stages.MaxLast
-	}
-
-	// The definition is checked in memory and never stored; without one, the config's own workflow runs.
-	tried := cfg
-	if strings.TrimSpace(req.Definition) != "" {
-		if tried, err = cfg.CompileCandidate(req.Workflow, []byte(req.Definition)); err != nil {
-			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_definition", "detail": err.Error()})
-			return
-		}
-	} else if _, ok := cfg.Workflow(req.Workflow); !ok {
+	case defined && len(req.Changes) > 0:
+		refuse(w, http.StatusBadRequest, "changes_or_definition")
+		return
+	case len(readable) == 0 && unverified != nil:
+		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
+		return
+	case len(readable) == 0:
+		refuse(w, http.StatusNotFound, "not_found")
+		return
+	case !exists && !defined:
 		refuse(w, http.StatusNotFound, "unknown_workflow")
 		return
 	}
 
-	// Resolve readable repositories for this caller.
-	var repoFilter string
-	readableRepos := map[string]bool{}
-	if req.Repository != "" {
-		repoFilter = s.readable(cfg, w, r, p, req.Repository)
-		if repoFilter == "" {
-			return
-		}
-		readableRepos[strings.ToLower(repoFilter)] = true
-	} else {
-		for _, name := range catalogue.Repositories(cfg) {
-			if can, rerr := s.reads(r.Context(), p, name); rerr == nil && can {
-				readableRepos[strings.ToLower(name)] = true
-			}
-		}
+	// What is tried is checked in memory and never stored. Changes are checked as the document to copy, so that it loads.
+	tried, entry := cfg, ""
+	var err error
+	if len(req.Changes) > 0 {
+		entry, err = cfg.ChangedWorkflow(req.Workflow, req.Changes)
+	}
+	if text := cmp.Or(entry, req.Definition); err == nil && strings.TrimSpace(text) != "" {
+		tried, err = cfg.CompileCandidate(req.Workflow, []byte(text))
+	}
+	if err != nil {
+		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_definition", "detail": err.Error()})
+		return
 	}
 
 	reader := s.taskReader()
@@ -109,16 +97,44 @@ func (s *Server) workflowDryRun(w http.ResponseWriter, r *http.Request) {
 		refuse(w, http.StatusServiceUnavailable, "tasks_unavailable")
 		return
 	}
+	visible := slices.DeleteFunc(list.Items, func(t v1alpha1.Task) bool {
+		return !slices.ContainsFunc(readable, func(name string) bool { return strings.EqualFold(name, t.Spec.Repository) })
+	})
 
-	// Filter tasks strictly to repositories the caller can read.
-	visible := make([]v1alpha1.Task, 0, len(list.Items))
-	for _, tk := range list.Items {
-		if readableRepos[strings.ToLower(tk.Spec.Repository)] {
-			visible = append(visible, tk)
+	last := min(cmp.Or(req.Last, stages.DefaultDryRunLast), stages.MaxLast)
+	res := stages.DryRun(tried, req.Workflow, tried.HarnessProfiles[req.Workflow], "", visible, last)
+	if req.Repository != "" {
+		res.Repository = readable[0]
+	}
+	if tried != cfg {
+		after, _ := catalogue.WorkflowOf(tried, readable, req.Workflow)
+		res.Entry, res.After = entry, &after
+		// GitHub did not answer for a repository: an estimate without its tasks would read as one from all of them.
+		if before, ok := catalogue.WorkflowOf(cfg, nil, req.Workflow); ok && unverified == nil {
+			res.Estimate = stages.EstimateOf(cfg, before, after, visible, last, priceOf(cfg, visible))
 		}
 	}
-
-	res := stages.DryRun(tried, req.Workflow, tried.HarnessProfiles[req.Workflow], repoFilter, visible, last)
 	w.Header().Set("Cache-Control", "no-store")
 	reply(w, http.StatusOK, res)
 }
+
+// priceOf is what a run's tokens cost on the model an alias names, as the meter prices what serves it. A provider's alias
+// pins that model. Only the gateway knows it for a name of its own, such as agent-default: it is then the one that
+// answered the last implementer of tasks that asked for that name.
+func priceOf(cfg *config.Config, tasks []v1alpha1.Task) stages.Price {
+	type asked struct{ alias, dataClass string }
+	last := map[asked]v1alpha1.RunRecord{}
+	for _, t := range tasks {
+		for _, run := range t.Status.Runs[min(int(t.Status.RunsBeforeStep), len(t.Status.Runs)):] { // the ones on this budget
+			k := asked{t.Spec.Budget.Model, t.Spec.DataClass}
+			if run.Role == "implementer" && run.Provenance.ModelSource == v1alpha1.ModelSourceTier && len(run.Provenance.ServedModels) == 1 &&
+				run.Started != nil && (last[k].Started == nil || last[k].Started.Before(run.Started)) {
+				last[k] = run
+			}
+		}
+	}
+	return func(alias, dataClass string, n v1alpha1.TokenKinds) (int64, bool) {
+		models := append([]string{config.ServedModel(alias)}, last[asked{alias, dataClass}].Provenance.ServedModels...)
+		return meter.PriceOf(cfg.Meter.Prices, meter.ModelUsage{Input: n.Input, CacheRead: n.CacheRead, CacheWrite: n.CacheWrite, Output: n.Output}, append(models, alias)...)
+	}
+}
--- a/internal/factory/catalogue/workflows.go
+++ b/internal/factory/catalogue/workflows.go
@@ -18,30 +18,37 @@ type WorkflowStage = offer.WorkflowStage
 func Workflows(cfg *config.Config, readable []string) []Workflow {
 	out := []Workflow{}
 	for _, name := range cfg.WorkflowNames() {
-		p, ok := cfg.Workflow(name)
-		if !ok {
-			continue
+		if w, ok := WorkflowOf(cfg, readable, name); ok {
+			out = append(out, w)
 		}
-		settings := cfg.WorkflowSettings(name)
-		o := profileOf(cfg, nil, name, p) // for no repository: the workflow as it is written
-		w := Workflow{Name: name, Description: o.Description, CeilingUSD: o.CeilingUSD, StepUp: o.StepUp,
-			StepUpCeilingUSD: o.StepUpCeilingUSD, Escalation: o.Escalation, From: origins(settings, "", "")}
-		if o.Offered { // else triage chooses them
-			for _, s := range cfg.CompiledStages(name) {
-				w.Stages = append(w.Stages, stageOf(cfg, name, o.Template, s, settings))
-				if s.Judge != "" {
-					w.Stages = append(w.Stages, judgeOf(cfg, name, p, settings))
-				}
+	}
+	return out
+}
+
+// WorkflowOf is the one of Workflows called name, false when cfg has none.
+func WorkflowOf(cfg *config.Config, readable []string, name string) (Workflow, bool) {
+	p, ok := cfg.Workflow(name)
+	if !ok {
+		return Workflow{}, false
+	}
+	settings := cfg.WorkflowSettings(name)
+	o := profileOf(cfg, nil, name, p) // for no repository: the workflow as it is written
+	w := Workflow{Name: name, Description: o.Description, CeilingUSD: o.CeilingUSD, StepUp: o.StepUp,
+		StepUpCeilingUSD: o.StepUpCeilingUSD, Escalation: o.Escalation, From: origins(settings, "", "")}
+	if o.Offered { // else triage chooses them
+		for _, s := range cfg.CompiledStages(name) {
+			w.Stages = append(w.Stages, stageOf(cfg, name, o.Template, s, settings))
+			if s.Judge != "" {
+				w.Stages = append(w.Stages, judgeOf(cfg, name, p, settings))
 			}
 		}
-		for _, repo := range readable {
-			if rc := cfg.RepositoryFor(repo); rc != nil && rc.DefaultWorkflow() == name {
-				w.DefaultIn = append(w.DefaultIn, rc.Name)
-			}
+	}
+	for _, repo := range readable {
+		if rc := cfg.RepositoryFor(repo); rc != nil && rc.DefaultWorkflow() == name {
+			w.DefaultIn = append(w.DefaultIn, rc.Name)
 		}
-		out = append(out, w)
 	}
-	return out
+	return w, true
 }
 
 // origins is where each setting of stage comes from, for its runs at tier; stage "" is the workflow itself.
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -1737,6 +1737,10 @@ func IsAlias(model string) bool {
 // agent-gateway: moonshot, mistral, vertex); "" for a C5 name or an unknown alias.
 func ProviderOf(model string) string { return providerModels()[model].provider }
 
+// ServedModel is the model that the gateway backend of a provider alias pins, as a by-model meter prices it; "" for a C5
+// name, whose model only the gateway knows, or an unknown alias.
+func ServedModel(model string) string { return providerModels()[model].served }
+
 // ServesHarness reports whether a task may run on the harness called name here: its image is
 // configured (runs.harnesses).
 func (c *Config) ServesHarness(name string) bool {
--- a/internal/factory/stages/dryrun.go
+++ b/internal/factory/stages/dryrun.go
@@ -8,6 +8,7 @@ import (
 	"strings"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
 	"github.com/Smana/maku/internal/factory/config"
 )
 
@@ -19,12 +20,15 @@ const (
 	MinMedianSamples = 5
 )
 
-// DryRunRequest is the body of POST /v1/workflows/dry-run and POST /api/workflows/dry-run.
+// DryRunRequest is the body of POST /v1/workflows/dry-run and POST /api/workflows/dry-run. Without a definition or
+// changes, it is for the workflow as it is.
 type DryRunRequest struct {
 	Workflow   string `json:"workflow"`
 	Definition string `json:"definition,omitempty"`
-	Repository string `json:"repository,omitempty"`
-	Last       int    `json:"last,omitempty"`
+	// Changes are what to change in the workflow as it is, by stage.
+	Changes    map[string]config.StageChange `json:"changes,omitempty"`
+	Repository string                        `json:"repository,omitempty"`
+	Last       int                           `json:"last,omitempty"`
 }
 
 // DryRunResult is the output of simulating a workflow definition over recent ended tasks.
@@ -38,6 +42,12 @@ type DryRunResult struct {
 	MedianUsed   int         `json:"medianUsed"`
 	UnknownCount int         `json:"unknownCount,omitempty"`
 	Rows         []DryRunRow `json:"rows"`
+	// Entry is the document to write in the platform's config for the changes asked (WP3).
+	Entry string `json:"entry,omitempty"`
+	// After is the workflow that the definition or the changes make, as the Workflows page shows it. Estimate is what
+	// that does to the cost of a task of the workflow as it is, if there is one.
+	After    *offer.Workflow `json:"after,omitempty"`
+	Estimate *Estimate       `json:"estimate,omitempty"`
 }
 
 // DryRunRow is one ended task's actual stages vs simulated stages and cost estimate.
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/api ./internal/factory/stages ./internal/factory/catalogue/... -count=1
```

- [ ] **Step 5: Describe the route**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2148,28 +2148,39 @@ and the route are a `404`.
 
 ### `POST /v1/workflows/dry-run`
 
-Simulates a workflow definition over recent ended `Task` objects readable by the caller without
-mutating configuration or storing anything (`Cache-Control: no-store`). Requires a human token with
-the member role (`403 not_permitted` with no role, `403 human_only` for non-human callers,
-`400 workflow_required` without `workflow`, `400 bad_last` for negative `last`,
-`400 invalid_definition` when the factory would refuse `definition` in its config, with the same words in `detail`,
-`404 unknown_workflow` when `definition` is omitted and `workflow` is not defined).
+Tries a workflow on recent ended tasks: as it is, as a definition writes it, or with changes to its stages. It writes
+nothing (`Cache-Control: no-store`). Its callers are the people who read [`GET /v1/workflows`](#get-v1workflows), and its
+tasks are those of the repositories they read.
+
+| Refused | When |
+|---|---|
+| `400 workflow_required`, `bad_last` | there is no `workflow`, or `last` is negative |
+| `400 changes_or_definition` | both are given |
+| `400 invalid_definition` | the factory would refuse the workflow in its config: `detail` has the same words |
+| `403 human_only` | the caller is a program, a sponsored one included |
+| `404 unknown_workflow` | no workflow has that name, and there is no `definition` |
+| `404 not_found`, `503 link_unverified` | the caller cannot read `repository`, or any at all, or GitHub could not be asked |
 
 Request body (at most 128 KiB):
 
 ```json
 {
-  "workflow": "thorough",
-  "definition": "budget: frontier\nstages:\n  - {role: implementer, stall: true}\n  - {role: reviewer, maxRounds: 2}\n  - {role: security-reviewer}\n",
+  "workflow": "careful",
+  "changes": {"reviewer": {"model": "tier-light", "maxRounds": 1}, "scoper": {"shipped": true}},
   "repository": "owner/repo",
   "last": 20
 }
 ```
 
-- `workflow` (required): workflow name to simulate (or key inside `definition.workflows`).
-- `definition` (optional): raw candidate YAML validated and compiled in memory by the factory and never stored.
-- `repository` (optional): restrict simulation to one `owner/name` readable by the caller; omitted spans all served repositories the caller can read.
-- `last` (optional): newest ended tasks to return (default `20`, cap `500`); class medians are computed across all readable ended tasks in scope.
+- `workflow` (required): its name, or its key in `definition`'s `workflows`.
+- `changes` (optional): what to change in the workflow as it is, by stage: `model` and `effort` (`""` removes the
+  platform's), `checks`, `search`, `stall`, `judge` (`none` removes it), `maxRounds` and `split: {maxParts}`, as an
+  [override]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}) has them. `shipped: true` first puts the
+  stage back to Maku's own.
+- `definition` (optional): the workflow in YAML, or a document with `workflows` and `roles`.
+- `repository` (optional): only the tasks of this `owner/name`.
+- `last` (optional): how many of the newest ended tasks to read (default `20`, cap `500`). The medians of a class are over
+  all of them.
 
 Response `200`:
 
@@ -2199,7 +2210,28 @@ Response `200`:
 
 An added stage with fewer than 5 recorded runs in the task's class sets `"unknown": true`, omits
 `estimateUSD`, and is excluded from `estimatedUSD` (`unknownCount` reports how many rows were
-unknown). The broker proxies this route at `POST /api/workflows/dry-run` for `maku workflow dry-run`.
+unknown).
+
+With `changes` or a `definition`, the answer also has:
+
+```json
+{
+  "entry": "workflows:\n  careful:\n    models: {reviewer: tier-light}\n    overrides:\n      reviewer: {maxRounds: 1}\n",
+  "after": {"name": "careful", "ceilingUSD": 13.6, "stages": [], "from": {}},
+  "estimate": {"tasks": 20, "usdPerTask": -0.12, "unknown": [{"stage": "reviewer", "name": "maxRounds"}]}
+}
+```
+
+- **`entry`:** what to write in the platform's config for these `changes`: only the settings that are not shipped ones, or
+  the whole of a workflow that is the platform's own. The factory has loaded it before it answers.
+- **`after`:** the workflow it makes, as [`GET /v1/workflows`](#get-v1workflows) shows one.
+- **`estimate`:** what it does to the cost of a task, `usdPerTask`, below 0 for less: the tokens of the last `tasks` that
+  ended in the workflow, at the `meter.prices` of its new models and not of its present ones. `unknown` are the changes that
+  past tokens do not price: any setting that is not a model, a model with no price (`unpriced`), and the model of an
+  implementer whose tokens are counted with its `judge`'s or its code `search`'s (`countedWith`). A new workflow has no
+  estimate, and there is none when GitHub did not say whether the caller can read one of the repositories.
+
+The broker proxies this route at `POST /api/workflows/dry-run` for `maku workflow dry-run`.
 - **`mode`:** `live`, `shadow` or `off`; `unarmed` for every class while the merge gate is off for the
   whole factory. `approveToMerge` is true only with the gate on and `merge.approveToMerge` set.
 - **`ceilingUSD`:** the task cap of the tier the class's floor profile runs at, else of the factory's
````

```bash
bash hack/docs.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory website/content/docs/reference/api.md
git commit -m "feat(api): a workflow's dry run takes changes, and says what they cost"
```

## Task 5: A refusal keeps its words up to the person

The factory's `detail` is lost in the broker today: a person sees `invalid_definition` and nothing else, on the page and in the terminal.

**Files:**
- Modify: `internal/runrequest/call.go`, `internal/runrequest/tasks.go`, `internal/humanapi/stages.go`, `internal/maku/client.go`, `internal/app/maku.go`, `website/content/docs/reference/api.md`, `website/content/docs/reference/cli.md`
- Test: `internal/runrequest/stages_test.go`, `internal/humanapi/workflows_test.go`, `internal/maku/stages_refusal_test.go`, `internal/app/maku_test.go`

**Interfaces:**
- Consumes: `stages.Estimate` from task 3; `(*humanapi.Server).skillTokenFor(p authn.Principal) (tok string, system bool, err error)`, which gives the local operator the broker's own token
- Produces:
  - `runrequest.ErrRefused.Detail string`, set for `invalid_definition` only
  - the broker's body `{"error": "invalid_definition", "detail": "…"}`
  - `maku.Refusal.Detail string`
  - `(*humanapi.Server).workflowsToken(w http.ResponseWriter, r *http.Request, unavailable string) (tok string, system, ok bool)` and `(*humanapi.Server).refuseWorkflows(w http.ResponseWriter, r *http.Request, err error, system bool, unavailable string)`, shared by the two routes of the page

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/app/maku_test.go
+++ b/internal/app/maku_test.go
@@ -1580,6 +1580,7 @@ func TestMakuWorkflowDryRun(t *testing.T) {
 			EstimatedOf:  1,
 			MedianUsed:   1,
 			UnknownCount: 1,
+			Estimate:     &stages.Estimate{Tasks: 2, USDPerTask: new(-0.12)},
 			Rows: []stages.DryRunRow{
 				{
 					Task:        "3buqdlot",
@@ -1629,6 +1630,7 @@ func TestMakuWorkflowDryRun(t *testing.T) {
 		"7f3cq2xz",
 		"?",
 		"2 tasks: $1.10 as run · about $0.63 under thorough",
+		"With its new models: about $0.12 less per task",
 	} {
 		if !strings.Contains(s, want) {
 			t.Fatalf("output missing %q:\n%s", want, s)
@@ -1649,6 +1651,34 @@ func TestMakuWorkflowDryRun(t *testing.T) {
 	}
 }
 
+// What a definition does to the cost of a task, under the table: what its models change, and by name what nobody can tell
+// from past tokens. A stage more or less is in the table's own estimate.
+func TestTheEstimateOfADefinition(t *testing.T) {
+	const quality = " This says nothing about quality.\n"
+	for name, tc := range map[string]struct {
+		e    *stages.Estimate
+		want string
+	}{
+		"none": {nil, ""},
+		"less": {&stages.Estimate{Tasks: 20, USDPerTask: new(-0.1204)}, "With its new models: about $0.12 less per task, if it uses as many tokens as in its last 20 tasks." + quality},
+		"more": {&stages.Estimate{Tasks: 1, USDPerTask: new(1.6)}, "With its new models: about $1.60 more per task, if it uses as many tokens as in its last task." + quality},
+		"the same": {&stages.Estimate{Tasks: 2, USDPerTask: new(-0.004)},
+			"With its new models: about the same cost per task, if it uses as many tokens as in its last 2 tasks." + quality},
+		"what nobody can tell": {&stages.Estimate{Tasks: 20, Unknown: []stages.StageSetting{
+			{Stage: "security-reviewer", Name: "stages"}, {Stage: "reviewer", Name: "maxRounds"}, {Stage: "reviewer", Name: "model", Unpriced: "tier-light"},
+			{Stage: "implementer", Name: "model", CountedWith: "judge"}, {Stage: "scoper", Name: "model"}}},
+			"Maku can't estimate: reviewer maxRounds, reviewer model (tier-light has no price), implementer model (its tokens are counted with its judge's), " +
+				"scoper model (no finished task shows its tokens).\n"},
+		"only a stage more": {&stages.Estimate{Tasks: 20, Unknown: []stages.StageSetting{{Stage: "security-reviewer", Name: "stages"}}}, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := estimateText(tc.e); got != tc.want {
+				t.Fatalf("got  %q\nwant %q", got, tc.want)
+			}
+		})
+	}
+}
+
 // A three-issue plan under wholePlans files three issues in plan order from the terminal, the
 // second and third naming the issues they wait for, and starts each one: the same path maku mcp's
 // start tool takes. The Cost row's step-up is on the plan's basis, never below its ceiling.
--- a/internal/humanapi/workflows_test.go
+++ b/internal/humanapi/workflows_test.go
@@ -4,6 +4,7 @@ package humanapi
 
 import (
 	"context"
+	"encoding/json"
 	"errors"
 	"net/http"
 	"path/filepath"
@@ -12,15 +13,18 @@ import (
 
 	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/stages"
 	"github.com/Smana/maku/internal/fanout"
 	"github.com/Smana/maku/internal/runrequest"
 )
 
-// fakeWorkflows is a factory that serves one workflow, or err; tokens are the ones it was asked with.
+// fakeWorkflows is a factory that serves one workflow and tries a change to it, or err; tokens are the ones it was asked
+// with, and tried is what was.
 type fakeWorkflows struct {
 	StagesSource
 	err    error
 	tokens []string
+	tried  stages.DryRunRequest
 }
 
 func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.Workflow, error) {
@@ -29,6 +33,11 @@ func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.
 		From: map[string]string{"budget": "yours"}}}, f.err
 }
 
+func (f *fakeWorkflows) WorkflowDryRun(_ context.Context, token string, in stages.DryRunRequest) (stages.DryRunResult, error) {
+	f.tokens, f.tried = append(f.tokens, token), in
+	return stages.DryRunResult{Workflow: in.Workflow, Entry: "workflows: {}\n"}, f.err
+}
+
 // The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
 // broker alone has none: the broker asks with its own (D33), and never for anyone else.
 func TestWorkflowsRoute(t *testing.T) {
@@ -75,6 +84,51 @@ func TestWorkflowsRoute(t *testing.T) {
 	}
 }
 
+// The people who read the workflows try a change, with the token they read them with. What the factory refuses in a
+// definition keeps its words up to the page.
+func TestWorkflowDryRunRoute(t *testing.T) {
+	const change = `{"workflow":"careful","changes":{"reviewer":{"maxRounds":1,"model":"tier-light"}}}`
+	const tried = `"entry":"workflows: {}\n"`
+	invalid := runrequest.ErrRefused{Status: http.StatusBadRequest, Reason: "invalid_definition", Detail: "workflows.careful: stages is empty"}
+	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
+	bob, local := withToken(as("bob", false), "bobs"), as("local", true)
+	for name, tc := range map[string]struct {
+		who   http.Header
+		body  string
+		err   error
+		code  int
+		want  string
+		asked string // the token the factory was asked with, "" when it was not
+	}{
+		"a person":                         {bob, change, nil, 200, tried, "bobs"},
+		"the local operator":               {local, change, nil, 200, tried, "sys"},
+		"a program":                        {header("bob", "X-Test-Kind", "system", "X-Test-Token", "bobs"), change, nil, 403, `"human_only"`, ""},
+		"a person with no token":           {as("bob", false), change, nil, 403, `"human_only"`, ""},
+		"nobody":                           {http.Header{}, change, nil, 401, "", ""},
+		"a setting nobody knows":           {bob, `{"workflow":"careful","changes":{"reviewer":{"tone":"kind"}}}`, nil, 400, `"bad_json"`, ""},
+		"no workflow":                      {bob, `{}`, nil, 400, `"workflow_required"`, ""},
+		"a definition refused":             {bob, change, invalid, 400, `{"detail":"workflows.careful: stages is empty","error":"invalid_definition"}`, "bobs"},
+		"a definition refused, locally":    {local, change, invalid, 400, `{"detail":"workflows.careful: stages is empty","error":"invalid_definition"}`, "sys"},
+		"no workflow of that name":         {local, change, refused(404, "unknown_workflow"), 404, `{"error":"unknown_workflow"}`, "sys"},
+		"the local operator, not admitted": {local, change, refused(403, "human_only"), 503, `"dry_run_unavailable"`, "sys"},
+		"a factory that does not answer":   {bob, change, errors.New("dial tcp"), 503, `"dry_run_unavailable"`, "bobs"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			src := &fakeWorkflows{err: tc.err}
+			e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
+				s.Humans, s.Stages, s.LocalSkills = headerAuth{}, src, &LocalSkillReads{TokenFile: tokenFile(t, "sys")}
+			})
+			code, body := sendJSON(t, e, http.MethodPost, "/api/workflows/dry-run", tc.who, tc.body)
+			if code != tc.code || !strings.Contains(body, tc.want) || strings.Join(src.tokens, ",") != tc.asked {
+				t.Fatalf("%d %s, asked with %q; want %d %s, asked with %q", code, body, src.tokens, tc.code, tc.want, tc.asked)
+			}
+			if got, _ := json.Marshal(src.tried); tc.asked != "" && string(got) != change {
+				t.Fatalf("the factory was asked %s, want %s", got, change)
+			}
+		})
+	}
+}
+
 // Without a factory there is no Workflows page, and no answer for it.
 func TestTheWorkflowsPageComesWithAFactory(t *testing.T) {
 	for _, on := range []bool{true, false} {
--- a/internal/maku/stages_refusal_test.go
+++ b/internal/maku/stages_refusal_test.go
@@ -58,17 +58,18 @@ func TestStagesAndDryRunExplainARepositoryNotFound(t *testing.T) {
 
 // Any other reason the refusal names is said as the broker said it; a bare 404 off a room route is "not found".
 func TestARefusalSaysTheReasonItsBodyNames(t *testing.T) {
-	cases := []struct{ body, want string }{
-		{`{"error":"unknown_workflow"}`, "workflow dry-run: 404: unknown_workflow"},
-		{`{"error":"link_unverified"}`, "link_unverified: the factory could not check your GitHub link"},
-		{"", "workflow dry-run: 404: not found"}, // not a room route: never "no such room"
+	cases := []struct {
+		status     int
+		body, want string
+	}{
+		{http.StatusNotFound, `{"error":"unknown_workflow"}`, "workflow dry-run: 404: unknown_workflow"},
+		{http.StatusServiceUnavailable, `{"error":"link_unverified"}`, "link_unverified: the factory could not check your GitHub link"},
+		{http.StatusNotFound, "", "workflow dry-run: 404: not found"}, // not a room route: never "no such room"
+		{http.StatusBadRequest, `{"error":"invalid_definition","detail":"workflows.x.effort.reviewer \"top\" is low, medium or high\nworkflows.x: \u001b[2Jstages is empty"}`,
+			"workflow dry-run: 400: invalid_definition: workflows.x.effort.reviewer \"top\" is low, medium or high\n  workflows.x: [2Jstages is empty"},
 	}
 	for _, tc := range cases {
-		status := http.StatusNotFound
-		if strings.Contains(tc.body, "link_unverified") {
-			status = http.StatusServiceUnavailable
-		}
-		_, err := refusingBroker(t, status, tc.body).WorkflowDryRun(t.Context(), stages.DryRunRequest{Workflow: "x", Repository: "Smana/a"})
+		_, err := refusingBroker(t, tc.status, tc.body).WorkflowDryRun(t.Context(), stages.DryRunRequest{Workflow: "x", Repository: "Smana/a"})
 		if err == nil || !strings.Contains(err.Error(), tc.want) {
 			t.Errorf("%s: %v, want %q", tc.body, err, tc.want)
 		}
--- a/internal/runrequest/stages_test.go
+++ b/internal/runrequest/stages_test.go
@@ -15,6 +15,7 @@ import (
 
 	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/stages"
 )
 
 // Every workflow, with its stages and its results, can be more than the 64 KiB that the other answers have.
@@ -65,3 +66,28 @@ func TestWorkflowsClient(t *testing.T) {
 		t.Fatalf("err = %v, want the factory's 404", err)
 	}
 }
+
+// A refusal is a code, except for a definition that the factory's loader refuses: its words come too, for the person who
+// wrote it. They are bounded, with no control character but a line break.
+func TestARefusedDefinitionKeepsItsWords(t *testing.T) {
+	for name, tc := range map[string]struct{ body, reason, detail string }{
+		"one line each": {`{"error":"invalid_definition","detail":"workflows.x.effort.reviewer \"top\" is low, medium or high\nworkflows.x: stages is empty"}`,
+			"invalid_definition", "workflows.x.effort.reviewer \"top\" is low, medium or high\nworkflows.x: stages is empty"},
+		"an escape sequence": {`{"error":"invalid_definition","detail":"a\u001b[31m b\r\n\u202ec"}`, "invalid_definition", "a[31m b\nc"},
+		"too long":           {`{"error":"invalid_definition","detail":"a` + strings.Repeat("é", 1500) + `"}`, "invalid_definition", "a" + strings.Repeat("é", 1023) + "…"},
+		"another refusal":    {`{"error":"not_found","detail":"acme/secret is private"}`, "not_found", ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
+				w.WriteHeader(http.StatusBadRequest)
+				_, _ = w.Write([]byte(tc.body))
+			}))
+			defer srv.Close()
+			_, err := Factory{URL: srv.URL, HC: srv.Client()}.WorkflowDryRun(t.Context(), "tok", stages.DryRunRequest{Workflow: "x"})
+			var ref ErrRefused
+			if !errors.As(err, &ref) || ref.Reason != tc.reason || ref.Detail != tc.detail {
+				t.Fatalf("%#v, want %s %q", err, tc.reason, tc.detail)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/runrequest ./internal/humanapi ./internal/maku ./internal/app -run 'TestARefusedDefinition|TestWorkflowDryRunRoute|TestARefusalSays|TestTheEstimateOfADefinition' -count=1
```

Expected: three packages do not build (`ref.Detail undefined (type ErrRefused has no field or method Detail)`, `unknown field Detail in struct literal of type runrequest.ErrRefused` and `undefined: estimateText`), and `internal/maku` says `workflow dry-run: 400: invalid_definition, want "workflow dry-run: 400: invalid_definition: workflows.x.effort.reviewer …`.

- [ ] **Step 3: Pass the words on**

The broker passes on no free text of the factory: only its codes. This is the one exception, because the words are about the text that this person sent. They are cut at 2 KiB and have no control character.

The dry run's route now takes the same people as the page's. In `human.mode: local`, where nobody has a token, the broker asks with its own, as it does for the page.

````diff
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -13,6 +13,7 @@ import (
 	"io"
 	"log/slog"
 	"maps"
+	"math"
 	"net/http"
 	"net/url"
 	"os"
@@ -2308,21 +2309,59 @@ func formatDryRun(w io.Writer, res stages.DryRunResult) error {
 		}
 	}
 	wf := maku.SafeText(res.Workflow)
+	var sum string
 	switch {
 	case res.UnknownCount == 0:
-		_, err := fmt.Fprintf(w, "%d tasks: %s as run · about %s under %s · %d of %d estimates use a class median\n",
+		sum = fmt.Sprintf("%d tasks: %s as run · about %s under %s · %d of %d estimates use a class median\n",
 			res.Tasks, roomview.Dollars(res.ActualUSD), roomview.Dollars(res.EstimatedUSD), wf, res.MedianUsed, res.Tasks)
-		return err
 	case res.EstimatedOf == 0:
-		_, err := fmt.Fprintf(w, "%d tasks: %s as run · ? under %s · %d of %d unknown\n",
+		sum = fmt.Sprintf("%d tasks: %s as run · ? under %s · %d of %d unknown\n",
 			res.Tasks, roomview.Dollars(res.ActualUSD), wf, res.UnknownCount, res.Tasks)
-		return err
 	default:
-		_, err := fmt.Fprintf(w, "%d tasks: %s as run · about %s under %s (%d of %d estimated; %d unknown) · %d of %d estimates use a class median\n",
+		sum = fmt.Sprintf("%d tasks: %s as run · about %s under %s (%d of %d estimated; %d unknown) · %d of %d estimates use a class median\n",
 			res.Tasks, roomview.Dollars(res.ActualUSD), roomview.Dollars(res.EstimatedUSD), wf,
 			res.EstimatedOf, res.Tasks, res.UnknownCount, res.MedianUsed, res.EstimatedOf)
-		return err
 	}
+	_, err := fmt.Fprint(w, sum, estimateText(res.Estimate))
+	return err
+}
+
+// estimateText is what a workflow's new models do to the cost of a task, and the changes that past tokens do not price.
+// A stage more or less is in the table's own estimate.
+func estimateText(e *stages.Estimate) string {
+	if e == nil {
+		return ""
+	}
+	var b strings.Builder
+	if e.USDPerTask != nil {
+		more, in := "the same cost", "task"
+		if size := math.Abs(*e.USDPerTask); size >= 0.005 {
+			more = roomview.Dollars(size) + map[bool]string{true: " less", false: " more"}[*e.USDPerTask < 0]
+		}
+		if e.Tasks > 1 {
+			in = fmt.Sprintf("%d tasks", e.Tasks)
+		}
+		fmt.Fprintf(&b, "With its new models: about %s per task, if it uses as many tokens as in its last %s. This says nothing about quality.\n", more, in)
+	}
+	var unknown []string
+	for _, s := range e.Unknown {
+		why := ""
+		switch {
+		case s.Name == "stages":
+			continue
+		case s.Unpriced != "":
+			why = " (" + s.Unpriced + " has no price)"
+		case s.CountedWith != "":
+			why = " (its tokens are counted with its " + s.CountedWith + "'s)"
+		case s.Name == "model":
+			why = " (no finished task shows its tokens)"
+		}
+		unknown = append(unknown, maku.SafeText(s.Stage+" "+s.Name+why))
+	}
+	if len(unknown) > 0 {
+		fmt.Fprintf(&b, "Maku can't estimate: %s.\n", strings.Join(unknown, ", "))
+	}
+	return b.String()
 }
 
 // opencodeServiceStart is when OpenCode's background service started, read from its process
--- a/internal/humanapi/stages.go
+++ b/internal/humanapi/stages.go
@@ -23,34 +23,55 @@ type StagesSource interface {
 	WorkflowDryRun(ctx context.Context, accessToken string, in stages.DryRunRequest) (stages.DryRunResult, error)
 }
 
-// workflowsRoute is GET /api/workflows: forwards to the factory's GET /v1/workflows with the caller's
-// own token or, for the local operator, who has none, with the broker's (D33).
+// workflowsRoute is GET /api/workflows: forwards to the factory's GET /v1/workflows.
 func (s *Server) workflowsRoute(w http.ResponseWriter, r *http.Request) {
+	tok, system, ok := s.workflowsToken(w, r, "stages_unavailable")
+	if !ok {
+		return
+	}
+	out, err := s.Stages.Workflows(r.Context(), tok)
+	if err != nil {
+		s.refuseWorkflows(w, r, err, system, "stages_unavailable")
+		return
+	}
+	w.Header().Set("Cache-Control", "no-store")
+	writeJSON(w, map[string][]catalogue.Workflow{"workflows": out})
+}
+
+// workflowsToken is the token that a person's question about the workflows goes to the factory with: their own or, for
+// the local operator, who has none, the broker's (D33): system says which. It answers anybody else, and returns ok=false.
+func (s *Server) workflowsToken(w http.ResponseWriter, r *http.Request, unavailable string) (tok string, system, ok bool) {
 	p, ok := s.principal(w, r)
 	if !ok || !s.readAllowedJSON(w, r, p) {
-		return
+		return "", false, false
 	}
 	tok, system, err := s.skillTokenFor(p)
-	if p.Kind != envelope.ActorHuman || p.Sponsored || !system && tok == "" {
+	switch {
+	case p.Kind != envelope.ActorHuman || p.Sponsored || !system && tok == "":
 		refuseJSON(w, http.StatusForbidden, "human_only")
-		return
-	}
-	var out []catalogue.Workflow
-	if err == nil {
-		out, err = s.Stages.Workflows(r.Context(), tok)
+	case err != nil:
+		s.refuseWorkflows(w, r, err, system, unavailable)
+	default:
+		return tok, system, true
 	}
+	return "", system, false
+}
+
+// refuseWorkflows answers err of a question about the workflows: the factory's own refusal, or unavailable. "refused" is
+// an older factory's 404: it has no such route. Any refusal of the broker's own token but of what was asked is a setting
+// to fix, not something the local operator did.
+func (s *Server) refuseWorkflows(w http.ResponseWriter, r *http.Request, err error, system bool, unavailable string) {
 	var ref runrequest.ErrRefused
+	asked := errors.As(err, &ref) && ref.Reason != "refused" &&
+		(!system || ref.Status == http.StatusNotFound || ref.Status == http.StatusBadRequest)
 	switch {
-	case err == nil:
-		w.Header().Set("Cache-Control", "no-store")
-		writeJSON(w, map[string][]catalogue.Workflow{"workflows": out})
-	// "refused" is an older factory's 404: it has no such route. Any other refusal of the broker's own
-	// token is a setting to fix, not something the local operator did.
-	case errors.As(err, &ref) && ref.Reason != "refused" && (!system || ref.Status == http.StatusNotFound):
+	case asked && ref.Detail != "":
+		refuseJSONBody(w, ref.Status, map[string]string{"error": ref.Reason, "detail": ref.Detail})
+	case asked:
 		refuseJSON(w, ref.Status, ref.Reason)
 	default:
-		s.log().WarnContext(r.Context(), "workflows unavailable", "err", err)
-		refuseJSON(w, http.StatusServiceUnavailable, "stages_unavailable")
+		s.log().WarnContext(r.Context(), "the workflows are unavailable", "err", err)
+		refuseJSON(w, http.StatusServiceUnavailable, unavailable)
 	}
 }
 
@@ -101,19 +122,11 @@ func (s *Server) stagesRoute(w http.ResponseWriter, r *http.Request) {
 // maxWorkflowDryRunBody bounds a POST /api/workflows/dry-run request body.
 const maxWorkflowDryRunBody = 128 << 10
 
-// workflowDryRunRoute is POST /api/workflows/dry-run: forwards to the factory's
-// POST /v1/workflows/dry-run with the caller's own token (WR11).
+// workflowDryRunRoute is POST /api/workflows/dry-run: forwards to the factory's POST /v1/workflows/dry-run, for those
+// who read the workflows (WR11, WP3).
 func (s *Server) workflowDryRunRoute(w http.ResponseWriter, r *http.Request) {
-	p, ok := s.principal(w, r)
-	if !ok || !s.readAllowedJSON(w, r, p) {
-		return
-	}
-	if p.Kind != envelope.ActorHuman || p.Sponsored || p.AccessToken == "" {
-		refuseJSON(w, http.StatusForbidden, "human_only")
-		return
-	}
-	if s.Stages == nil {
-		refuseJSON(w, http.StatusNotFound, "dry_run_unavailable")
+	tok, system, ok := s.workflowsToken(w, r, "dry_run_unavailable")
+	if !ok {
 		return
 	}
 	var in stages.DryRunRequest
@@ -131,14 +144,9 @@ func (s *Server) workflowDryRunRoute(w http.ResponseWriter, r *http.Request) {
 		refuseJSON(w, http.StatusBadRequest, "bad_last")
 		return
 	}
-	res, err := s.Stages.WorkflowDryRun(r.Context(), p.AccessToken, in)
+	res, err := s.Stages.WorkflowDryRun(r.Context(), tok, in)
 	if err != nil {
-		var ref runrequest.ErrRefused
-		if errors.As(err, &ref) && ref.Status > 0 {
-			refuseJSON(w, ref.Status, ref.Reason)
-			return
-		}
-		refuseJSON(w, http.StatusServiceUnavailable, "dry_run_unavailable")
+		s.refuseWorkflows(w, r, err, system, "dry_run_unavailable")
 		return
 	}
 	w.Header().Set("Cache-Control", "no-store")
--- a/internal/maku/client.go
+++ b/internal/maku/client.go
@@ -94,6 +94,8 @@ type Refusal struct {
 	// Refusal is why the factory would refuse the binding live, as the broker said it: print it
 	// only with its control runes dropped.
 	Refusal string
+	// Detail is what the factory's loader says of a definition it refuses (invalid_definition), a line for each fault.
+	Detail string
 	// Repository is the repository the request asked about: set, a not_found refusal names it and
 	// how to make it readable, never "no such room". Broker is the broker's URL, which a not_linked
 	// or a repository's not_found sends the developer to (<broker>/link/github).
@@ -117,9 +119,10 @@ func refusal(op string, resp *http.Response) *Refusal {
 			Error    string   `json:"error"`
 			Blockers []string `json:"blockers"`
 			Refusal  string   `json:"refusal"`
+			Detail   string   `json:"detail"`
 		}
 		if json.Unmarshal(body, &j) == nil && refusalCodeRE.MatchString(j.Error) {
-			r.Refused, r.Refusal = j.Error, j.Refusal
+			r.Refused, r.Refusal, r.Detail = j.Error, j.Refusal, j.Detail
 			for _, b := range j.Blockers {
 				if refusalCodeRE.MatchString(b) {
 					r.Blockers = append(r.Blockers, b)
@@ -173,6 +176,8 @@ func (r *Refusal) Error() string {
 		why = "not in an agents group, or not allowed in this room"
 	case r.Code == http.StatusNotFound && r.Room && (r.Refused == "" || r.Refused == "not_found"):
 		why = "no such room"
+	case r.Refused != "" && r.Detail != "":
+		why = r.Refused + ": " + strings.ReplaceAll(SafeText(r.Detail), "\n", "\n  ")
 	case r.Refused != "":
 		why = r.Refused
 	case r.Code == http.StatusNotFound:
--- a/internal/runrequest/call.go
+++ b/internal/runrequest/call.go
@@ -9,12 +9,15 @@ import (
 	"io"
 	"net/http"
 	"regexp"
+	"strings"
+	"unicode"
 
 	"github.com/Smana/maku/internal/httpx"
 )
 
 // refusalCode is the shape of every refusal the factory's routes write: a bounded snake_case
-// reason. Anything else is "refused", so the factory's free text never reaches a page or a model.
+// reason. Anything else is "refused", so the factory's free text never reaches a page or a model. Its one exception is
+// loaderWords.
 var refusalCode = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)
 
 // call is one call of the factory's routes with the caller's own token: out, when set, is a 200's
@@ -62,12 +65,35 @@ func (f Factory) callLimit(ctx context.Context, method, accessToken, path string
 	var refusal struct {
 		Error    string            `json:"error"`
 		Blockers []json.RawMessage `json:"blockers"`
+		Detail   string            `json:"detail"`
 	}
 	_ = json.Unmarshal(raw, &refusal)
 	if !refusalCode.MatchString(refusal.Error) {
 		return ErrRefused{Status: resp.StatusCode, Reason: "refused"}
 	}
-	return ErrRefused{Status: resp.StatusCode, Reason: refusal.Error, Blockers: blockerCodes(refusal.Blockers)}
+	ref := ErrRefused{Status: resp.StatusCode, Reason: refusal.Error, Blockers: blockerCodes(refusal.Blockers)}
+	if ref.Reason == "invalid_definition" {
+		ref.Detail = loaderWords(refusal.Detail)
+	}
+	return ref
+}
+
+// maxLoaderWords bounds what the loader says of a definition: a line for each of its faults.
+const maxLoaderWords = 2 << 10
+
+// loaderWords is what the factory's loader says of a definition it refuses: about the text that the caller sent, for the
+// caller. It is bounded, with no control character but a line break.
+func loaderWords(s string) string {
+	s = strings.Map(func(r rune) rune {
+		if r == '\n' || unicode.IsPrint(r) {
+			return r
+		}
+		return -1
+	}, s)
+	if len(s) > maxLoaderWords {
+		s = strings.ToValidUTF8(s[:maxLoaderWords], "") + "…"
+	}
+	return s
 }
 
 // maxBlockers caps the blockers a refusal keeps: evidence names three today.
--- a/internal/runrequest/tasks.go
+++ b/internal/runrequest/tasks.go
@@ -49,10 +49,12 @@ var sponsorLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
 // ErrRefused is the factory refusing a task request: its status and its code, "refused" for a
 // code outside POST /v1/tasks's closed list. A value, so errors.As matches it as written.
 // Blockers are a refusal's bounded codes, such as a not_eligible promotion's, when it names any.
+// Detail is what the factory's loader says of a definition it refuses (invalid_definition), for the person who wrote it.
 type ErrRefused struct {
 	Status   int
 	Reason   string
 	Blockers []string
+	Detail   string
 }
 
 func (e ErrRefused) Error() string {
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/runrequest ./internal/maku -count=1
go test ./internal/humanapi ./internal/app -run 'TestWorkflow|TestStages|TestTheEstimateOfADefinition|TestWorkflowDryRun' -count=1
```

- [ ] **Step 5: Say it in the two reference pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2231,7 +2231,9 @@ With `changes` or a `definition`, the answer also has:
   implementer whose tokens are counted with its `judge`'s or its code `search`'s (`countedWith`). A new workflow has no
   estimate, and there is none when GitHub did not say whether the caller can read one of the repositories.
 
-The broker proxies this route at `POST /api/workflows/dry-run` for `maku workflow dry-run`.
+The broker proxies this route at `POST /api/workflows/dry-run` for the page at `/workflows` and `maku workflow dry-run`,
+with its own token under `human.mode: local`. `invalid_definition` keeps its `detail`, cut at 2 KiB. It answers
+`503 dry_run_unavailable` when the factory does not answer.
 - **`mode`:** `live`, `shadow` or `off`; `unarmed` for every class while the merge gate is off for the
   whole factory. `approveToMerge` is true only with the gate on and `merge.approveToMerge` set.
 - **`ceilingUSD`:** the task cap of the tier the class's floor profile runs at, else of the factory's
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -125,7 +125,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `plan approve\|split <task>`, `plan revise <task> "<comment>"` | Answers a `plan-first` task waiting at its plan gate: approve the plan to start implementation, split it into parts, or ask the planner to revise it once with your one-line comment |
 | `version` | Prints maku's build version |
 | `stages [--repository owner/name] [--class c] [--by class\|model] [--last N] [--json]` | Prints the per-class, per-stage cost and effect report for the newest ended tasks of the repository (`--repository` defaults to your checkout's `origin`; `--last` defaults to and caps at 500), including `typical` (median) and `p90` merged cost once a class has at least 30 merged tasks. `--by model` prints the same tasks by model instead: each task under its implementer's model with its tasks, merges, USD and USD per merged task, and each stage under the model of the role that ran it (a run's served model, else a `model:` label or `evaluation.treatmentModel`, else the tier's alias). `--json` prints the broker's response verbatim, `models` included. The first lines give merged tasks by merge path (`auto`, `approved`, `human`, `by_hand`, `bypass`, `agent`, `unrecorded` for tasks merged before the path was recorded) and the unmerged share of spend; `--json` carries them as `mergesByPath`, `usd` and `unmergedUSD` |
-| `workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]` | Simulates a workflow definition (or an unstored local YAML file validated and compiled by the factory) over the newest ended tasks (default 20), printing what stages each task ran vs would have run and estimating cost from shared stages' recorded spend plus class medians (with at least 5 recorded runs in the class; `?` and left out of the total otherwise). `--json` prints the broker's response verbatim |
+| `workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]` | Simulates a workflow definition (or an unstored local YAML file validated and compiled by the factory) over the newest ended tasks (default 20), printing what stages each task ran vs would have run and estimating cost from shared stages' recorded spend plus class medians (with at least 5 recorded runs in the class; `?` and left out of the total otherwise). With a file for a workflow you have, it also says what its new models change in the cost of a task, and what nobody can tell from past tokens. A definition that the factory would refuse prints why. `--json` prints the broker's response verbatim |
 | `workflow show [<name>] --config FILE [--since vX.Y.Z] [MANIFEST...]` | Prints each setting of your workflows, or of the one you name: its value, then `yours`, or `shipped` when it comes from Maku. Offline, over the factory's config file and your `Factory` and other objects, as `config validate` reads them. `--since`, with the release you upgrade from, prints only the shipped settings that changed since: the old value, the new one and the release that changed it ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})) |
 | `policy list --repository owner/name [--since DATE]` | Lists each policy of the repository first (mode, `CHECKED BY`: the [correctness signal]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}}) or `nothing`, progress in agreed decisions or quiet merges, wrong calls), then the recent per-policy decisions through the broker: pull request, outcome, policy, measured files and lines, and when decided. `--output json` returns the factory's structured records, with `policies` beside `decisions` |
 | `policy explain owner/name#PR` | Explains one pull request's decision timeline: head, matched policy, outcome, whether each policy holds, what checked the meaning (and how to add a signal when nothing does), every stage and its measured detail. `--output json` returns the same timeline, with each policy's sentence under `meanings` |
````

- [ ] **Step 6: Commit**

```bash
git add internal/runrequest internal/humanapi internal/maku internal/app website/content/docs/reference
git commit -m "feat(broker): a refused workflow definition says why"
```

## Task 6: The page learns what a change may name

**Files:**
- Modify: `internal/factory/config/workflowchange.go`, `internal/factory/catalogue/offer/workflows.go`, `internal/factory/catalogue/workflows.go`, `internal/factory/api/workflows.go`, `internal/runrequest/stages.go`, `internal/humanapi/stages.go`, `website/content/docs/reference/api.md`
- Test: `internal/factory/config/workflowchange_test.go`, `internal/factory/api/workflows_test.go`, `internal/runrequest/stages_test.go`, `internal/humanapi/workflows_test.go`

**Interfaces:**
- Consumes: `(*Config).validateWorkflowTuning(bad func(string, ...any), name string, p HarnessProfile)` and `(*Config).needsPrice(bad func(string, ...any), key, alias string)`, the loader's own checks
- Produces:
  - `(*config.Config).ModelChoices() []string` and `(*config.Config).JudgeChoices() []string`
  - `type offer.WorkflowList struct`, JSON `workflows` and `choices`, and `type offer.Choices struct`, JSON `models` and `judges`
  - `Workflows(ctx context.Context, accessToken string) (catalogue.WorkflowList, error)` on `runrequest.Factory` and in `humanapi.StagesSource`. It gave the list alone before

- [ ] **Step 1: Write the failing tests**

`TestTheChoicesAreWhatTheLoaderTakes` tries every model there is, on a reviewer and on a judge: a model is offered when the loader takes it, and only then.

````diff
--- a/internal/factory/api/workflows_test.go
+++ b/internal/factory/api/workflows_test.go
@@ -71,12 +71,15 @@ func TestWorkflowsRoute(t *testing.T) {
 			if tc.code != http.StatusOK {
 				return
 			}
-			var out struct {
-				Workflows []catalogue.Workflow `json:"workflows"`
-			}
+			var out catalogue.WorkflowList
 			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
 				t.Fatal(err)
 			}
+			// What a change to a stage may name: what this config accepts.
+			if c := out.Choices; c == nil || !slices.Contains(c.Models, "gemini-standard") || slices.Contains(c.Models, "deepseek-light") ||
+				!slices.Contains(c.Judges, "mistral-light") || slices.Contains(c.Judges, "gemini-standard") {
+				t.Fatalf("choices %+v", c)
+			}
 			if len(out.Workflows) != 4 || !slices.Equal(out.Workflows[1].DefaultIn, tc.want) {
 				t.Fatalf("workflows %+v", out.Workflows)
 			}
--- a/internal/factory/config/workflowchange_test.go
+++ b/internal/factory/config/workflowchange_test.go
@@ -6,6 +6,8 @@ import (
 	"encoding/json"
 	"maps"
 	"os"
+	"slices"
+	"strings"
 	"testing"
 )
 
@@ -193,3 +195,38 @@ func TestAChangeThatNoEntrySays(t *testing.T) {
 		})
 	}
 }
+
+// The page offers the models and the judges that the loader takes, no more and no less.
+func TestTheChoicesAreWhatTheLoaderTakes(t *testing.T) {
+	own := []string{"agent-default", "tier-light", "tier-standard", "tier-frontier"}
+	for name, tc := range map[string]struct {
+		base           string
+		models, judges []string
+	}{
+		"one provider has a price": {metered, append(own[:4:4], "gemini-standard"), own},
+		"its price is of a light one": {strings.Replace(metered, "gemini-standard: {", "mistral-light: {", 1), append(own[:4:4], "mistral-light"),
+			append(own[:4:4], "mistral-light")},
+		"private code by default": {strings.Replace(metered, "dataClass: public", "dataClass: internal", 1), own[1:], own},
+		"no model gateway":        {priced, []string{}, own},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, tc.base)
+			if got := c.ModelChoices(); got == nil || !slices.Equal(got, tc.models) {
+				t.Errorf("models %q, want %q", got, tc.models)
+			}
+			if got := c.JudgeChoices(); !slices.Equal(got, tc.judges) {
+				t.Errorf("judges %q, want %q", got, tc.judges)
+			}
+			for _, alias := range append(models(), slices.Sorted(maps.Keys(providerModels()))...) {
+				_, err := c.CompileCandidate("careful", []byte("{models: {reviewer: "+alias+"}}"))
+				if offered := slices.Contains(c.ModelChoices(), alias); offered != (err == nil) {
+					t.Errorf("a reviewer on %s: offered %v, and the loader says %v", alias, offered, err)
+				}
+				_, err = c.CompileCandidate("careful", []byte("{overrides: {implementer: {judge: "+alias+"}}}"))
+				if offered := slices.Contains(c.JudgeChoices(), alias); offered != (err == nil) {
+					t.Errorf("a judge on %s: offered %v, and the loader says %v", alias, offered, err)
+				}
+			}
+		})
+	}
+}
--- a/internal/humanapi/workflows_test.go
+++ b/internal/humanapi/workflows_test.go
@@ -27,10 +27,10 @@ type fakeWorkflows struct {
 	tried  stages.DryRunRequest
 }
 
-func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.Workflow, error) {
+func (f *fakeWorkflows) Workflows(_ context.Context, token string) (catalogue.WorkflowList, error) {
 	f.tokens = append(f.tokens, token)
-	return []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, Results: &offer.Results{Figures: offer.Figures{Tasks: 3, Merged: 1}},
-		From: map[string]string{"budget": "yours"}}}, f.err
+	return catalogue.WorkflowList{Workflows: []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, Results: &offer.Results{Figures: offer.Figures{Tasks: 3, Merged: 1}},
+		From: map[string]string{"budget": "yours"}}}, Choices: &catalogue.Choices{Models: []string{"tier-light"}, Judges: []string{}}}, f.err
 }
 
 func (f *fakeWorkflows) WorkflowDryRun(_ context.Context, token string, in stages.DryRunRequest) (stages.DryRunResult, error) {
@@ -41,7 +41,7 @@ func (f *fakeWorkflows) WorkflowDryRun(_ context.Context, token string, in stage
 // The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
 // broker alone has none: the broker asks with its own (D33), and never for anyone else.
 func TestWorkflowsRoute(t *testing.T) {
-	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"results":{"tasks":3,"merged":1},"from":{"budget":"yours"}}]}`
+	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"results":{"tasks":3,"merged":1},"from":{"budget":"yours"}}],"choices":{"models":["tier-light"],"judges":[]}}`
 	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
 	for name, tc := range map[string]struct {
 		who   http.Header
--- a/internal/runrequest/stages_test.go
+++ b/internal/runrequest/stages_test.go
@@ -27,8 +27,8 @@ func TestWorkflowsClientReadsOver64KiB(t *testing.T) {
 	}
 	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
 	defer srv.Close()
-	if got, err := (Factory{URL: srv.URL, HC: srv.Client()}).Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
-		t.Fatalf("%d workflows of %d, %v", len(got), len(want), err)
+	if got, err := (Factory{URL: srv.URL, HC: srv.Client()}).Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got.Workflows, want) {
+		t.Fatalf("%d workflows of %d, %v", len(got.Workflows), len(want), err)
 	}
 }
 
@@ -46,18 +46,19 @@ func TestWorkflowsClient(t *testing.T) {
 			`"results":{"tasks":113,"merged":69,"steppedUp":50,"typicalUSD":0.62,"typicalMinutes":40,"lastChange":{"from":"shipped",` +
 			`"firstUsed":"2027-01-03T09:12:44Z","before":{"tasks":93,"merged":57},"since":{"tasks":20,"merged":12}}},` +
 			`"stages":[{"role":"implementer","model":"tier-standard","effort":"high","tier":"standard","privateModel":"tier-light",` +
-			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}]}`))
+			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}],"choices":{"models":["tier-light"],"judges":[]}}`))
 	}))
 	defer srv.Close()
 	f := Factory{URL: srv.URL, HC: srv.Client()}
 
-	want := []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
+	want := catalogue.WorkflowList{Workflows: []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
 		Escalation: &catalogue.Escalation{NotConverged: "mine"}, DefaultIn: []string{"acme/api"}, From: map[string]string{"budget": "yours"},
 		Results: &offer.Results{Figures: offer.Figures{Tasks: 113, Merged: 69, SteppedUp: 50, TypicalUSD: 0.62, TypicalMinutes: 40},
 			LastChange: &offer.LastChange{From: offer.FromShipped, FirstUsed: time.Date(2027, 1, 3, 9, 12, 44, 0, time.UTC),
 				Before: offer.Figures{Tasks: 93, Merged: 57}, Since: offer.Figures{Tasks: 20, Merged: 12}}},
 		Stages: []catalogue.WorkflowStage{{Stage: catalogue.Stage{Role: "implementer", Model: "tier-standard", Effort: "high"}, Tier: "standard",
-			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}}
+			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}},
+		Choices: &catalogue.Choices{Models: []string{"tier-light"}, Judges: []string{}}}
 	if got, err := f.Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
 		t.Fatalf("workflows = %+v, %v", got, err)
 	}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config ./internal/factory/api ./internal/runrequest ./internal/humanapi -run 'TestTheChoices|TestWorkflows' -count=1
```

Expected: none builds. `c.ModelChoices undefined (type *Config has no field or method ModelChoices)` and `undefined: catalogue.WorkflowList`.

- [ ] **Step 3: Ask the loader about each name**

````diff
--- a/internal/factory/api/workflows.go
+++ b/internal/factory/api/workflows.go
@@ -20,7 +20,8 @@ import (
 const workflowsRoute = "GET /v1/workflows"
 
 // workflows is GET /v1/workflows: every workflow, with what its stages run on, where each setting comes from and how it
-// has done, for a caller that reads one of this factory's repositories. It names and counts only the ones they read.
+// has done, and what a change may name, for a caller that reads one of this factory's repositories. It names and counts
+// only the ones they read.
 func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
 	readable, ok, err := s.readableRepositories(w, r, cfg)
@@ -32,7 +33,8 @@ func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
 			s.addResults(r.Context(), cfg, readable, out)
 		}
 		w.Header().Set("Cache-Control", "no-store")
-		reply(w, http.StatusOK, map[string][]catalogue.Workflow{"workflows": out})
+		reply(w, http.StatusOK, catalogue.WorkflowList{Workflows: out,
+			Choices: &catalogue.Choices{Models: cfg.ModelChoices(), Judges: cfg.JudgeChoices()}})
 	case err != nil:
 		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
 	default:
--- a/internal/factory/catalogue/offer/workflows.go
+++ b/internal/factory/catalogue/offer/workflows.go
@@ -12,6 +12,19 @@ const (
 	FromAgent   = "agent"   // nothing sets an effort: it is the coding agent's own
 )
 
+// WorkflowList is GET /v1/workflows's answer.
+type WorkflowList struct {
+	Workflows []Workflow `json:"workflows"`
+	// Choices are what a change to a stage may name; a factory that tries no change has none.
+	Choices *Choices `json:"choices,omitempty"`
+}
+
+// Choices are the models that the factory's config accepts for a stage, and for an implementer's judge.
+type Choices struct {
+	Models []string `json:"models"`
+	Judges []string `json:"judges"`
+}
+
 // Workflow is one of the factory's workflows, as the Workflows page shows it to one person.
 type Workflow struct {
 	Name        string `json:"name"`
--- a/internal/factory/catalogue/workflows.go
+++ b/internal/factory/catalogue/workflows.go
@@ -13,6 +13,12 @@ type Workflow = offer.Workflow
 // WorkflowStage is a stage of a Workflow, with where each setting comes from.
 type WorkflowStage = offer.WorkflowStage
 
+// WorkflowList is every Workflow, with the Choices that a change to one has.
+type WorkflowList = offer.WorkflowList
+
+// Choices are the models that a change to a stage may name.
+type Choices = offer.Choices
+
 // Workflows are the factory's workflows, from the lightest, then the platform's own by name, as a person who reads the
 // readable repositories sees them: no other one is named.
 func Workflows(cfg *config.Config, readable []string) []Workflow {
--- a/internal/factory/config/workflowchange.go
+++ b/internal/factory/config/workflowchange.go
@@ -25,6 +25,31 @@ type StageChange struct {
 	Shipped bool `json:"shipped,omitempty"`
 }
 
+// ModelChoices are the models that a stage of a workflow may name in this config: none without a model gateway.
+func (c *Config) ModelChoices() []string {
+	return accepted(append(models(), slices.Sorted(maps.Keys(providerModels()))...), func(bad func(string, ...any), alias string) {
+		c.validateWorkflowTuning(bad, "", HarnessProfile{Models: map[string]ModelAlias{"reviewer": ModelAlias(alias)}})
+	})
+}
+
+// JudgeChoices are the models that an implementer's judge may name in this config.
+func (c *Config) JudgeChoices() []string {
+	return accepted(judges(), func(bad func(string, ...any), alias string) {
+		if PublicOnly(alias) {
+			c.needsPrice(bad, "", alias)
+		}
+	})
+}
+
+// accepted are the names that check finds nothing against.
+func accepted(names []string, check func(bad func(string, ...any), name string)) []string {
+	return slices.DeleteFunc(names, func(name string) bool {
+		refused := false
+		check(func(string, ...any) { refused = true }, name)
+		return refused
+	})
+}
+
 // ChangedWorkflow is the entry to write for workflow name with changes made to its stages: a document that
 // CompileCandidate reads. It holds only what differs from the shipped workflow of that name, or all of a workflow that
 // cannot be written so. changes are by role, and judge is the implementer's judge and its rounds.
--- a/internal/humanapi/stages.go
+++ b/internal/humanapi/stages.go
@@ -18,7 +18,7 @@ import (
 // StagesSource reads the workflows, a repository's per-stage report and a workflow's dry-run from
 // the factory with the caller's token (WP3, WR5, WR11); runrequest.Factory satisfies it.
 type StagesSource interface {
-	Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error)
+	Workflows(ctx context.Context, accessToken string) (catalogue.WorkflowList, error)
 	Stages(ctx context.Context, accessToken, repository, class string, last int) (stages.Report, error)
 	WorkflowDryRun(ctx context.Context, accessToken string, in stages.DryRunRequest) (stages.DryRunResult, error)
 }
@@ -35,7 +35,7 @@ func (s *Server) workflowsRoute(w http.ResponseWriter, r *http.Request) {
 		return
 	}
 	w.Header().Set("Cache-Control", "no-store")
-	writeJSON(w, map[string][]catalogue.Workflow{"workflows": out})
+	writeJSON(w, out)
 }
 
 // workflowsToken is the token that a person's question about the workflows goes to the factory with: their own or, for
--- a/internal/runrequest/stages.go
+++ b/internal/runrequest/stages.go
@@ -41,12 +41,10 @@ const maxWorkflowsResponse = 256 << 10
 
 // Workflows is GET /v1/workflows with the caller's token: every workflow, with each setting's origin (WP3) and how it
 // has done (WP2).
-func (f Factory) Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error) {
-	var out struct {
-		Workflows []catalogue.Workflow `json:"workflows"`
-	}
+func (f Factory) Workflows(ctx context.Context, accessToken string) (catalogue.WorkflowList, error) {
+	var out catalogue.WorkflowList
 	err := f.callLimit(ctx, http.MethodGet, accessToken, "/v1/workflows", http.NoBody, &out, maxWorkflowsResponse)
-	return out.Workflows, err
+	return out, err
 }
 
 // WorkflowDryRun is POST /v1/workflows/dry-run with the caller's token (WR11).
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/catalogue/... ./internal/runrequest -count=1
go test ./internal/factory/api ./internal/humanapi -run TestWorkflows -count=1
```

- [ ] **Step 5: Describe the field**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2116,7 +2116,9 @@ of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub c
                                            "typicalUSD": 0.58, "typicalMinutes": 38}}},
       "from": {"description": "shipped", "budget": "shipped", "stepUp": "shipped", "stages": "shipped"}
     }
-  ]
+  ],
+  "choices": {"models": ["agent-default", "tier-light", "tier-standard", "tier-frontier", "gemini-standard"],
+              "judges": ["agent-default", "tier-light", "tier-standard", "tier-frontier"]}
 }
 ```
 
@@ -2140,6 +2142,8 @@ of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub c
   one in their [`status.profile.hash`]({{< relref "/docs/reference/task-crd.md" >}}) and one of them had ended before it.
   `from` is `yours` for a change of the platform's config and `shipped` for an upgrade of Maku. `firstUsed` is when a task
   first ran on today's settings, absent until one has.
+- **`choices`:** the models that [a change](#post-v1workflowsdry-run) may give to a stage, and to an implementer's judge: those
+  that this config accepts. `models` is empty without a model gateway (`runs.gatewayIdentity`).
 
 `results` is left out when the factory cannot read its tasks, or when GitHub does not answer for one of the repositories.
 The broker proxies this route at `GET /api/workflows` for the page at `/workflows`, with its own token under
````

```bash
bash hack/docs.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory internal/runrequest internal/humanapi website/content/docs/reference/api.md
git commit -m "feat(api): GET /v1/workflows says what a change may name"
```

## Task 7: Try a change on the page

**Files:**
- Create: `web/src/stage-settings.ts`, `web/src/stage-panel.ts`
- Modify: `web/src/workflows-page.ts`, `web/src/settings-api.ts`, `web/src/refusals.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/reference/config.md`
- Generated: `internal/humanapi/ui/dist/`
- Test: `web/test/stage-panel.test.ts` (new), `web/test/refusals.test.ts`

**Interfaces:**
- Consumes:
  - `choices` of `GET /api/workflows`, and `POST /api/workflows/dry-run`, from tasks 4 to 6
  - `Workflow` and `Stage`, and `mountWorkflows(app: HTMLElement, get?: typeof fetch, theme?: ThemeController): Promise<void>`, of phase 1's `web/src/workflows-page.ts`
  - `post(path: string, body: unknown, get: typeof fetch): Promise<unknown>` in `web/src/settings-api.ts`, which throws a `Refusal`
  - `select`, `button`, `copyButton`, `renderFetchError` and `usd`
  - `stageName(role: string): string` in `web/src/workflow-words.ts`
- Produces:
  - in `web/src/stage-settings.ts`: the types `Choices` (`{models, judges}`), `Change` (the JSON of a `StageChange`), `Setting` and `Estimate`; `modelWords(s: Stage): string`, `settingsOf(w: Workflow, role: string, choices?: Choices, today?: Workflow): Setting[]`, `names(line: string, role: string, key: keyof Change): boolean`, `estimateWords(e: Estimate): [string, string]`
  - in `web/src/stage-panel.ts`: `Tries` (`{choices, get, trials}`), `stagePanel(w: Workflow, role: string, tries?: Tries): HTMLElement[]`, and `mark` and `marked`, which move here from the page. Without `tries`, the panel has no control
  - `Refusal.detail: string`

- [ ] **Step 1: Write the failing tests**

| What a person does | What the page shows |
|---|---|
| Opens a stage | A control for each setting that a workflow may set there. The implementer's model and effort have none: one line says which setting holds its model |
| Changes a setting | The estimate, the entry and **Copy careful**. The row says what the value was |
| Changes another before the answer | One question at a time: the next one has both changes, and nothing can be copied until its answer |
| Puts a setting back | That change is gone. With none left, the panel is as it was |
| Presses **Back to shipped** | The stage as Maku ships it. The button then says "Keep yours" |
| Makes a change that the config would refuse | The loader's words, under the setting that they name, or under the answer when they name none |
| Presses Escape | The panel closes, and the focus is back on the stage |

````diff
--- a/web/test/refusals.test.ts
+++ b/web/test/refusals.test.ts
@@ -14,6 +14,7 @@ const quoted = /"([a-z]+(?:_[a-z]+)*)"/g;
 const SENT: [string, () => string[]][] = [
   ["a refused API call", () => readdirSync(join(__dirname, "../../internal/humanapi")).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
     .flatMap((f) => all(go(`humanapi/${f}`), /refuseJSON\(\w+, [^,]+, "(\w+)"/g))],
+  ["a refused change to a workflow", () => all(go("factory/api/dryrun.go"), /(?:refuse\(w, [^,]+, |"error": )"(\w+)"/g)],
   ["a refused room act", () => all(go("humanapi/acts.go"), /reject\w+\s*=\s*"(\w+)"/g)],
   ["a refused workflow", () => all(block(go("envelope/policy.go"), "var ProfileRefusalCodes"), quoted)],
   ["a stopped output", () => [...all(go("hardening/outputs.go"), /Refusal\s*=\s*"(\w+)"/g), ...all(go("hardening/shadow.go"), /WouldWait\s+ShadowVerdict = "(\w+)"/g)]],
new file mode 100644
--- /dev/null
+++ b/web/test/stage-panel.test.ts
@@ -0,0 +1,288 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { readFileSync } from "node:fs";
+import { join } from "node:path";
+import { afterEach, describe, expect, it, vi } from "vitest";
+import { estimateWords, type Estimate } from "../src/stage-settings";
+import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";
+
+const stage = (role: string, over: Partial<Stage> = {}): Stage =>
+  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
+const scoper = stage("scoper", { maxParts: 4, from: { model: "budget", effort: "agent", split: "shipped" } });
+const tester = stage("tester", { when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } });
+const implementer = stage("implementer", { checks: true, stallSteps: 80,
+  from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped", stall: "shipped", stallSteps: "shipped" } });
+const alone = { ...implementer, from: { ...implementer.from, judge: "shipped" } }; // it has no judge
+const judge: Stage = { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } };
+const reviewer = stage("reviewer", { rounds: 2, from: { model: "budget", effort: "agent", maxRounds: "shipped" } });
+// A reviewer the platform put on another model, with another effort.
+const mine: Stage = { ...reviewer, model: "gemini-standard", effort: "medium", from: { model: "yours", effort: "yours", maxRounds: "shipped" } };
+
+const careful = (...stages: Stage[]): Workflow =>
+  ({ name: "careful", ceilingUSD: 13.6, from: { stages: "shipped" }, stages: stages.length ? stages : [scoper, tester, implementer, judge, mine] });
+const choices = { models: ["agent-default", "tier-light", "gemini-standard"], judges: ["tier-light", "tier-standard"] };
+const ENTRY = "workflows:\n  careful:\n    models: {reviewer: tier-light}\n    effort: {reviewer: medium}\n";
+
+interface Body { workflow: string; changes: Record<string, Record<string, unknown>> }
+const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
+const refusal = (...lines: string[]) => json({ error: "invalid_definition", detail: lines.join("\n") }, 400);
+// answers is what the factory says to a change: the entry, the workflow it makes and its estimate.
+const answers = (after: Workflow, estimate: Partial<Estimate> = {}) => json({ workflow: "careful", last: 20, entry: ENTRY, after, estimate: { tasks: 20, ...estimate } });
+
+// open is the page on a stage of w, with a broker that answers each change with answer.
+async function open(role: string, w = careful(), answer: (body: Body) => Response | Promise<Response> = () => answers(w)) {
+  history.replaceState(null, "", `/workflows?workflow=${w.name}&stage=${role}`);
+  const app = document.createElement("div"), sent: Body[] = [];
+  document.body.replaceChildren(app);
+  await mountWorkflows(app, (async (path: RequestInfo | URL, init?: RequestInit) => {
+    if (String(path) === "/api/workflows") return json({ workflows: [w], choices });
+    if (String(path) !== "/api/workflows/dry-run") return json({}, 404);
+    sent.push(JSON.parse(String(init?.body)) as Body);
+    return answer(sent.at(-1)!);
+  }) as typeof fetch);
+  const panel = app.querySelector<HTMLElement>(".stage-panel")!;
+  const control = (name: string) => panel.querySelector<HTMLSelectElement>(`select[aria-label^="${name}, "]`)!;
+  const choose = (name: string, option: string) => {
+    const s = control(name);
+    s.value = [...s.options].find((o) => o.text === option)!.value;
+    s.dispatchEvent(new Event("change"));
+  };
+  const button = (label: string) => [...panel.querySelectorAll("button")].find((b) => b.textContent === label && !b.hidden);
+  return { app, panel, sent, control, choose, button, says: () => panel.querySelector('[role="status"]')!.textContent,
+    box: (r: string) => app.querySelector<HTMLButtonElement>(`.stage-box[data-stage="${r}"]`)! };
+}
+// rows are the settings a person sees: the name, the value chosen or written, where it comes from, and why it is refused.
+const rows = (panel: HTMLElement) => [...panel.querySelectorAll<HTMLElement>(".stage-settings > div:not([hidden])")].map((r) =>
+  [r.querySelector("dt")!.textContent, r.querySelector("select")?.selectedOptions[0]?.text ?? r.querySelector("dd")!.textContent,
+    ...[...r.querySelectorAll<HTMLElement>("dd ~ dd:not([hidden])")].map((d) => d.textContent)]);
+const options = (s: HTMLSelectElement) => [...s.options].map((o) => o.text);
+
+afterEach(() => { history.replaceState(null, "", "/"); vi.unstubAllGlobals(); });
+
+describe("a stage's controls", () => {
+  it.each<[string, Workflow, [string, string[]][]]>([
+    ["scoper", careful(), [["Model", ["standard model (agent-default)", ...choices.models]], ["Effort", ["high", "low", "medium"]],
+      ["Splits", ["never", "into up to 2 parts", "into up to 3 parts", "into up to 4 parts", "into up to 5 parts"]]]],
+    ["tester", careful(), [["Model", ["standard model (agent-default)", ...choices.models]], ["Effort", ["high", "low", "medium"]]]],
+    ["implementer", careful(), [["Your checks", ["on", "off"]], ["Code search", ["on", "off"]]]],
+    ["implementer", careful(alone, reviewer), [["Your checks", ["on", "off"]], ["Code search", ["on", "off"]],
+      ["If it stalls", ["a stop after 80 steps", "nothing"]], ["Judge", ["none", ...choices.judges]]]],
+    ["judge", careful(), [["Model", ["no judge", ...choices.judges]], ["Rounds", ["1", "2", "3", "4", "5"]]]],
+    ["reviewer", careful(), [["Model", ["follow the budget (standard model)", ...choices.models]], ["Effort", ["the agent's own", "low", "medium", "high"]],
+      ["Rounds", ["0", "1", "2", "3", "4", "5"]]]],
+  ])("offers what a workflow may set on a %s", async (role, w, want) => {
+    const { panel } = await open(role, w);
+    expect([...panel.querySelectorAll("select")].map((s) => [s.labels![0].textContent, options(s)])).toEqual(want);
+    expect([...panel.querySelectorAll("select")].map((s) => s.getAttribute("aria-label"))).toEqual(
+      want.map(([name]) => `${name}, ${panel.querySelector("h3")!.textContent}`)); // which one, for a screen reader
+  });
+
+  it.each<[string, Stage, string]>([
+    ["its budget", implementer, "The model follows the budget: tiers.standard.model, for every workflow."],
+    ["the platform", { ...implementer, from: { ...implementer.from, model: "yours" } }, "The model comes from models.implementer, under loops."],
+  ])("says where to change an implementer's model that comes from %s", async (_, s, want) => {
+    const { panel } = await open("implementer", careful(s, judge, reviewer));
+    expect(panel.querySelector(".stage-note")?.textContent).toBe(want);
+  });
+
+  it("offers the rounds, the parts and the efforts that the factory takes", async () => {
+    const config = (file: string) => readFileSync(join(__dirname, "../../internal/factory/config", file), "utf8");
+    expect(config("definition.go")).toContain("const MaxStageReviewRounds = 5\n");
+    expect(config("config.go")).toMatch(/MaxContinuations += 5\n/);
+    expect(config("shipped.go")).toContain("p.MaxParts < 1 || p.MaxParts > 5");
+    expect(config("workflows.go")).toContain('[]string{"low", "medium", "high"}, effort)');
+  });
+});
+
+describe("trying a change", () => {
+  const cheaper = careful(scoper, tester, implementer, judge, { ...mine, model: "tier-light" });
+
+  it("says what it does to the cost of a task, and gives the entry to copy", async () => {
+    const writeText = vi.fn(async () => {});
+    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
+    const t = await open("reviewer", careful(), () => answers(cheaper, { usdPerTask: -0.12 }));
+    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
+    expect([t.panel.querySelector("pre")!.hidden, t.button("Copy careful")]).toEqual([true, undefined]);
+    t.choose("Model", "tier-light");
+    await vi.waitFor(() => expect(t.says()).toBe("About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."));
+    expect(t.sent).toEqual([{ workflow: "careful", changes: { reviewer: { model: "tier-light" } } }]);
+    expect(rows(t.panel)).toEqual([["Model", "tier-light", "was gemini-standard"], ["Effort", "medium", "yours"], ["Rounds", "2", "shipped"]]);
+    expect([t.panel.querySelector("pre")!.hidden, t.panel.querySelector("pre")!.textContent]).toEqual([false, ENTRY]);
+    t.button("Copy careful")!.click();
+    await vi.waitFor(() => expect(writeText).toHaveBeenCalledWith(ENTRY));
+  });
+
+  it("keeps the changes of each stage while the page is open, and drops one that is put back", async () => {
+    const t = await open("reviewer", careful(), () => answers(cheaper));
+    t.choose("Model", "tier-light");
+    t.choose("Rounds", "1");
+    t.box("scoper").click();
+    t.choose("Splits", "never");
+    await vi.waitFor(() => expect(t.sent.at(-1)).toEqual({ workflow: "careful",
+      changes: { reviewer: { model: "tier-light", maxRounds: 1 }, scoper: { split: { maxParts: 1 } } } }));
+    t.choose("Splits", "into up to 4 parts");
+    await vi.waitFor(() => expect(t.sent.at(-1)!.changes).toEqual({ reviewer: { model: "tier-light", maxRounds: 1 } }));
+    t.box("reviewer").click();
+    expect(t.control("Model").selectedOptions[0].text).toBe("tier-light");
+    t.choose("Model", "gemini-standard");
+    t.choose("Rounds", "2");
+    await vi.waitFor(() => expect([t.says(), t.button("Copy careful")]).toEqual(["Change a setting to see what it does to the cost of a task.", undefined]));
+    expect(t.sent.filter((b) => !Object.keys(b.changes).length)).toEqual([]); // nothing to ask
+  });
+
+  it("asks one question at a time, and copies nothing until its answer", async () => {
+    const waiting: (() => void)[] = [];
+    const t = await open("reviewer", careful(), (b) => new Promise((done) => waiting.push(() => done(answers(cheaper, { usdPerTask: -b.changes.reviewer.maxRounds! / 10 })))));
+    t.choose("Rounds", "1");
+    await vi.waitFor(() => expect(waiting).toHaveLength(1));
+    t.choose("Rounds", "3");
+    t.choose("Rounds", "4");
+    waiting[0]();
+    await vi.waitFor(() => expect(waiting).toHaveLength(2));
+    expect(t.sent.map((b) => b.changes.reviewer)).toEqual([{ maxRounds: 1 }, { maxRounds: 4 }]);
+    expect(t.button("Copy careful")?.disabled ?? true).toBe(true);
+    waiting[1]();
+    await vi.waitFor(() => expect(t.button("Copy careful")?.disabled).toBe(false));
+    expect(t.says()).toMatch(/^About \$0\.40 less per task/);
+  });
+
+  it("puts a stage back to the shipped one, and yours again", async () => {
+    const t = await open("reviewer", careful(), () => answers(careful(scoper, tester, implementer, judge, reviewer)));
+    t.button("Back to shipped")!.click();
+    await vi.waitFor(() => expect(rows(t.panel)).toEqual([
+      ["Model", "follow the budget (standard model)", "was gemini-standard"], ["Effort", "the agent's own", "was medium"], ["Rounds", "2", "shipped"]]));
+    expect(t.sent).toEqual([{ workflow: "careful", changes: { reviewer: { shipped: true } } }]);
+    t.button("Keep yours")!.click();
+    await vi.waitFor(() => expect(rows(t.panel).map((r) => r[1])).toEqual(["gemini-standard", "medium", "2"]));
+    expect([t.sent.length, t.says()]).toEqual([1, "Change a setting to see what it does to the cost of a task."]);
+    for (const [role, w] of [["scoper", careful()], ["reviewer", { ...careful(), from: { stages: "yours" } }]] as const) {
+      expect((await open(role, w)).button("Back to shipped")).toBeUndefined(); // all Maku's, or all the platform's
+    }
+  });
+
+  it("shows what the change makes, not what was chosen", async () => {
+    const own = stage("security-reviewer", { model: "gemini-standard", from: { model: "yours", effort: "agent", maxRounds: "shipped" } });
+    const t = await open("security-reviewer", careful(implementer, own, reviewer)); // its own entry, under roles, names the model
+    t.choose("Model", "follow the budget (standard model)");
+    await vi.waitFor(() => expect(t.says()).toBe("The same cost per task: this changes nothing in what runs."));
+    expect(rows(t.panel)[0]).toEqual(["Model", "gemini-standard", "yours"]);
+  });
+
+  it("shows a judge that a change brings, and one that it takes away", async () => {
+    const without = careful(alone, reviewer), having = careful(implementer, judge, reviewer);
+    const t = await open("implementer", without, () => answers(having));
+    t.choose("Judge", "tier-light");
+    await vi.waitFor(() => expect(rows(t.panel).find((r) => r[0] === "Judge")).toEqual(["Judge", "tier-light", "was none"]));
+    const u = await open("judge", having, () => answers(without));
+    u.choose("Model", "no judge");
+    await vi.waitFor(() => expect(rows(u.panel)).toEqual([["Model", "no judge", "was tier-light"]]));
+    expect(u.sent).toEqual([{ workflow: "careful", changes: { judge: { judge: "none" } } }]);
+  });
+
+  it("shows a refusal in its own words, beside the setting it names", async () => {
+    const line = "workflows.careful.stages: split needs meter.prices: a family's cap is in USD";
+    const t = await open("scoper", careful(), () => refusal(line));
+    t.choose("Splits", "into up to 2 parts");
+    await vi.waitFor(() => expect(rows(t.panel).at(-1)).toEqual(["Splits", "into up to 2 parts", "was into up to 4 parts", line]));
+    const splits = t.control("Splits");
+    expect([splits.getAttribute("aria-invalid"), splits.getAttribute("aria-describedby")!.split(" ").map((id) => document.getElementById(id)!.textContent)])
+      .toEqual(["true", ["was into up to 4 parts", line]]);
+    expect([t.says(), t.button("Copy careful"), t.panel.querySelector(".stage-refusals")!.textContent]).toEqual(["Your platform's config would refuse this.", undefined, ""]);
+    expect(t.control("Model").hasAttribute("aria-invalid")).toBe(false);
+  });
+
+  it.each([
+    ["implementer", "workflows.careful: implementer.stall: a run with a judge always has the stall rule: set judge to none too", "If it stalls"],
+    ["implementer", "workflows.careful.stages.implementer.judge: tier-light needs its price", "Judge"],
+    ["reviewer", "workflows.careful.models.reviewer: \"tier-light\" is not a model alias", "Model"],
+    ["reviewer", "workflows.careful.effort.reviewer \"max\" is low, medium or high", "Effort"],
+    ["reviewer", "workflows.careful: reviewer.maxRounds must be 0..5, got 9", "Rounds"],
+    ["reviewer", "workflows.careful: stages[1] (reviewer): maxRounds must be 0..5, got 9", undefined],
+    ["reviewer", "workflows.careful: it is in the older form, a template or a loops row: write its stages to change more than a model or an effort", undefined],
+    ["reviewer", "workflows.careful.models.security-reviewer: \"gone\" is not a model alias", undefined],
+  ])("finds the setting of the %s that a refusal names: %s", async (role, line, want) => {
+    const t = await open(role, careful(alone, reviewer), () => refusal("workflows.careful.budget: another problem", line));
+    t.choose(role === "reviewer" ? "Rounds" : "Code search", role === "reviewer" ? "1" : "on");
+    await vi.waitFor(() => expect(t.says()).toBe("Your platform's config would refuse this."));
+    expect(rows(t.panel).filter((r) => r.at(-1) === line).map((r) => r[0])).toEqual(want ? [want] : []);
+    expect([...t.panel.querySelectorAll(".stage-refusals li")].map((li) => li.textContent)).toEqual(["workflows.careful.budget: another problem", ...want ? [] : [line]]);
+  });
+
+  it("says when it could not ask, and asks again", async () => {
+    let up = false;
+    const t = await open("reviewer", careful(), () => up ? answers(cheaper) : json({ error: "dry_run_unavailable" }, 503));
+    t.choose("Model", "tier-light");
+    await vi.waitFor(() => expect(t.panel.querySelector(".fetch-error p")?.textContent).toBe("The trial cannot run right now."));
+    expect(t.button("Copy careful")).toBeUndefined();
+    up = true;
+    t.button("Retry")!.click();
+    await vi.waitFor(() => expect(t.button("Copy careful")).toBeDefined());
+    expect([t.panel.querySelector(".fetch-error"), t.sent.length]).toEqual([null, 2]);
+  });
+
+  it("gives the entry without an estimate when the factory sends none", async () => {
+    const t = await open("reviewer", careful(), () => json({ entry: "workflows:\n", after: cheaper }));
+    t.choose("Model", "tier-light");
+    await vi.waitFor(() => expect(t.says()).toBe("Maku can't estimate this now: GitHub did not say which repositories you can read."));
+    expect(t.button("Copy careful")).toBeDefined();
+  });
+
+  it("sets what the factory sends as text", async () => {
+    const hostile = '<img src="x" onerror="alert(1)">';
+    const t = await open("reviewer", careful(), (b) => b.changes.reviewer.maxRounds ? refusal(hostile) : json({ entry: hostile, after: cheaper }));
+    t.choose("Model", "tier-light");
+    await vi.waitFor(() => expect(t.panel.querySelector("pre")!.textContent).toBe(hostile));
+    t.choose("Rounds", "1");
+    await vi.waitFor(() => expect(t.panel.querySelector(".stage-refusals")!.textContent).toBe(hostile));
+    expect(t.panel.querySelector("img")).toBeNull();
+  });
+});
+
+describe("the estimate's words", () => {
+  const rounds = { stage: "reviewer", name: "maxRounds" };
+  it.each<[Partial<Estimate>, string]>([
+    [{ usdPerTask: -0.12 }, "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."],
+    [{ usdPerTask: 1.5, tasks: 1 }, "About $1.50 more per task, if it uses as many tokens as in your last task. This says nothing about quality."],
+    [{ usdPerTask: -0.004 }, "About the same cost per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."],
+    [{ usdPerTask: -0.12, unknown: [rounds, { stage: "scoper", name: "effort" }] },
+      "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. Maku can't estimate the rest: Reviewer rounds, Planner effort. This says nothing about quality."],
+    [{ usdPerTask: 0.5, unknown: [{ stage: "judge", name: "judge" }, { stage: "scoper", name: "model", unpriced: "tier-light" }] },
+      "About $0.50 more per task, if it uses as many tokens as in your last 20 tasks. Maku can't estimate the rest: Judge, Planner model (no price for tier-light). This says nothing about quality."],
+    [{ unknown: [rounds] }, "Maku can't estimate this."],
+    [{ unknown: [rounds, { stage: "reviewer", name: "model", unpriced: "tier-light" }] }, "Maku can't estimate this: it has no price for tier-light."],
+    [{ tasks: 0, unknown: [{ stage: "reviewer", name: "model" }] }, "Maku can't estimate this yet: no finished task shows how many tokens this stage uses."],
+    [{}, "The same cost per task: this changes nothing in what runs."],
+  ])("%j", (e, want) => expect(estimateWords({ tasks: 20, ...e }).join("")).toBe(want));
+});
+
+describe("the open stage", () => {
+  it("leaves the focus where it is, and gives it back to its stage on Escape", async () => {
+    const t = await open("scoper");
+    const reviewer = t.box("reviewer");
+    reviewer.focus();
+    reviewer.click();
+    expect(document.activeElement).toBe(reviewer);
+    const model = t.control("Model"), escape = () => model.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
+    model.focus();
+    const matches = vi.spyOn(model, "matches").mockImplementation((q) => q === "select:open"); // its list of options is open
+    escape();
+    expect(t.panel.hidden).toBe(false);
+    matches.mockRestore();
+    escape();
+    expect([t.panel.hidden, reviewer.getAttribute("aria-expanded"), document.activeElement === reviewer, location.search]).toEqual([true, "false", true, ""]);
+  });
+
+  it("is under its own stage where the stages are in one column, and at the foot of the card elsewhere", async () => {
+    let narrow = true;
+    const turned: (() => void)[] = [];
+    vi.stubGlobal("matchMedia", (q: string) => ({ get matches() { return narrow && q === "(max-width: 900px)"; }, addEventListener: (_: string, f: () => void) => turned.push(f) }));
+    const t = await open("scoper");
+    expect(t.panel.previousElementSibling).toBe(t.box("scoper"));
+    t.box("judge").click();
+    expect(t.panel.previousElementSibling).toBe(t.box("judge"));
+    narrow = false;
+    turned.forEach((f) => f());
+    expect(t.app.querySelector(".workflow")!.lastElementChild).toBe(t.panel);
+    expect(t.panel.querySelector("h3")!.textContent).toBe("Judge in careful");
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
(cd web && npx vitest run test/stage-panel.test.ts test/refusals.test.ts)
```

Expected: `Failed to resolve import "../src/stage-settings" from "test/stage-panel.test.ts". Does the file exist?`, and for the refusals `expected [ 'changes_or_definition', …(4) ] to deeply equal []`.

- [ ] **Step 3: Put a stage's settings into words**

`settingsOf` moves here from the page, and learns which values a person may try. It gives the same ten rows for every stage. So the stage as it is and the stage as a change makes it compare row by row.

````diff
--- a/web/src/refusals.ts
+++ b/web/src/refusals.ts
@@ -89,9 +89,13 @@ export const REFUSALS: Record<string, string> = {
   no_grant: "No such rule, or you may not read it.",
   capabilities_unavailable: "Cluster access cannot be read right now. Retry.",
   bad_last: "Give how many pull requests to try, as a number.",
+  changes_or_definition: "Give changes or a definition, not both.",
   dry_run_unavailable: "The trial cannot run right now. Retry.",
+  invalid_definition: "Your platform's config would refuse this.",
   repository_required: "Choose a repository.",
   stages_unavailable: "The workflows cannot be read right now. Retry.",
+  tasks_unavailable: "The past tasks cannot be read right now. Retry.",
+  unknown_workflow: "The factory has no workflow of that name. Reload the page.",
   workflow_required: "Choose a workflow.",
   bad_repository: "That is not a repository name.",
   bad_routine: "That is not a routine name.",
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -13,10 +13,11 @@ import type { Condition, Evidence, Rate, Report } from "./settings";
 // Moved to format.ts; the policy pages still import it from here.
 export { timeText } from "./format";
 
-// Refusal is a refused call: its message is the broker's bounded code, else the status, and
-// blockers are a not_eligible's blocker codes, each bounded the same way.
+// Refusal is a refused call: its message is the broker's bounded code, else the status,
+// blockers are a not_eligible's blocker codes, each bounded the same way, and detail is an
+// invalid_definition's own words, a line for each problem.
 export class Refusal extends Error {
-  constructor(code: string, readonly blockers: string[] = []) { super(code); }
+  constructor(code: string, readonly blockers: string[] = [], readonly detail = "") { super(code); }
 }
 
 // A blocker code: the evidence's are lower case, the meaning's (Unchecked) are not.
@@ -24,10 +25,10 @@ const BLOCKER = /^[a-z][a-z0-9_]{0,47}$/i;
 
 async function refusal(r: Response): Promise<Refusal> {
   try {
-    const body = (await r.json()) as { error?: unknown; blockers?: unknown };
+    const body = (await r.json()) as { error?: unknown; blockers?: unknown; detail?: unknown };
     if (typeof body.error === "string" && /^[a-z][a-z0-9_]{0,47}$/.test(body.error)) {
       const blockers = Array.isArray(body.blockers) ? body.blockers.filter((b): b is string => typeof b === "string" && BLOCKER.test(b)).slice(0, 8) : [];
-      return new Refusal(body.error, blockers);
+      return new Refusal(body.error, blockers, typeof body.detail === "string" ? body.detail : "");
     }
   } catch { /* not JSON */ }
   return new Refusal(`HTTP ${r.status}`);
new file mode 100644
--- /dev/null
+++ b/web/src/stage-settings.ts
@@ -0,0 +1,103 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What may be set on a stage of a workflow, and what a change of it does, in words.
+
+import { usd } from "./format";
+import { stageName } from "./workflow-words";
+import type { Stage, Workflow } from "./workflows-page";
+
+// Choices are the models that a change may name (Go's offer.Choices).
+export interface Choices { models: string[]; judges: string[] }
+
+// Change is what a person tries on a stage (Go's config.StageChange). "" leaves a model to the budget and an effort to
+// the coding agent; shipped is Maku's own stage, under the rest.
+export interface Change {
+  model?: string; effort?: string; split?: { maxParts: number }; checks?: boolean; search?: boolean; stall?: boolean;
+  judge?: string; maxRounds?: number; shipped?: boolean;
+}
+
+// Setting is one setting of a stage: its name here, its value in words, and where it comes from; one that the stage
+// does not take comes from nowhere. key is its name in a change and at its value there, and may are the values to try.
+export interface Setting {
+  name: string; value: string; from?: string;
+  key?: keyof Change; at?: unknown; may?: [value: unknown, words: string][];
+}
+
+// modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
+export function modelWords(s: Stage): string {
+  const size = s.from.model === "budget" ? s.tier : s.model?.match(/^tier-(.+)$/)?.[1];
+  return size ? `${size} model` : s.model ?? "";
+}
+
+const onOff = (on?: boolean) => on ? "on" : "off";
+const splits = (parts?: number) => parts && parts > 1 ? `into up to ${parts} parts` : "never";
+const upTo = (n: number, from: number) => Array.from({ length: n - from + 1 }, (_, i) => from + i);
+const each = <V>(values: V[], words: (v: V) => string = String): [V, string][] => values.map((v) => [v, words(v)]);
+
+// settingsOf is what may be set on stage role of w: the same list for every stage, so that two versions of one compare
+// setting by setting. today is the workflow as it runs, when w is a change of it.
+export function settingsOf(w: Workflow, role: string, { models, judges }: Choices = { models: [], judges: [] }, today = w): Setting[] {
+  const find = (r: string, of = w) => of.stages?.find((x) => x.role === r);
+  const s: Stage = find(role) ?? { role, from: {} }, judge = find("judge"), judged = !!find("judge", today);
+  const named = (x: Stage) => modelWords(x) === x.model ? x.model : `${modelWords(x)} (${x.model})`;
+  const budget = s.from.model === "budget", agent = s.from.effort === "agent"; // nothing names its model, or its effort
+  const fixed = role === "implementer"; // a workflow sets neither
+  const judgedBy = (name: string, none: string): Setting => ({
+    name, value: judge ? named(judge) : none, from: (judge ?? find("implementer"))?.from.judge,
+    key: "judge", at: judge?.model ?? "none", may: each(["none", ...judges], (j) => j === "none" ? none : j),
+  });
+  return [
+    role === "judge" ? judgedBy("Model", "no judge") : {
+      name: "Model", value: named(s), from: s.from.model, key: "model", at: budget ? "" : s.model,
+      may: fixed ? [] : each(["", ...models], (m) => m || (budget ? named(s) : `follow the budget (${s.tier} model)`)),
+    },
+    { name: "On private code", value: s.privateModel ?? "", from: s.privateModel && "private" },
+    {
+      name: "Effort", value: s.effort ?? "", from: s.from.effort, key: "effort", at: agent ? "" : s.effort,
+      may: fixed ? [] : each(["", "low", "medium", "high"].filter((e) => !agent || e !== s.effort), (e) => e || (agent ? s.effort! : "the agent's own")),
+    },
+    {
+      name: "Splits", value: splits(s.maxParts), from: s.from.split, key: "split", at: { maxParts: s.maxParts || 1 },
+      may: each(upTo(5, 1).map((maxParts) => ({ maxParts })), (p) => splits(p.maxParts)),
+    },
+    { name: "Runs", value: s.when ? "only where a repository asks" : "always", from: s.from.when },
+    { name: "Your checks", value: onOff(s.checks), from: s.from.checks, key: "checks", at: !!s.checks, may: each([true, false], onOff) },
+    { name: "Code search", value: onOff(s.search), from: s.from.search, key: "search", at: !!s.search, may: each([true, false], onOff) },
+    {
+      name: "If it stalls", value: s.stallSteps ? `ends after ${s.stallSteps} steps without a commit` : "goes on",
+      from: s.from.stallSteps === "yours" ? "yours" : s.from.stall, key: "stall", at: !!s.stallSteps,
+      may: judged ? [] : each([true, false], (on) => !on ? "nothing" : s.stallSteps ? `a stop after ${s.stallSteps} steps` : "a stop"), // a judge needs it
+    },
+    judged || role !== "implementer" ? { name: "Judge", value: "" } : judgedBy("Judge", "none"), // one that is on is a stage of its own
+    { name: "Rounds", value: String(s.rounds ?? 0), from: s.from.maxRounds, key: "maxRounds", at: s.rounds ?? 0, may: each(upTo(5, role === "judge" ? 1 : 0)) },
+  ];
+}
+
+// names is whether a refused line is about setting key of stage role: the config's loader writes its path.
+export function names(line: string, role: string, key: keyof Change): boolean {
+  const paths = key === "model" ? [`models.${role}`] : key === "effort" ? [`effort.${role}`] : key === "split" ? [key]
+    : [`${role}.${key}`, ...(role === "judge" ? [`implementer.${key}`] : [])];
+  return line.split(/[^\w.-]+/).some((word) => paths.some((path) => `.${word}.`.includes(`.${path}.`)));
+}
+
+// Estimate is what changes do to the cost of a task (Go's stages.Estimate).
+export interface Estimate { tasks: number; usdPerTask?: number; unknown?: { stage: string; name: string; unpriced?: string }[] }
+
+const SETTINGS: Record<string, string> = { split: "splits", search: "code search", stall: "stall rule", maxRounds: "rounds" };
+
+// estimateWords are an estimate in words: the first ones, to set in bold, then the rest.
+export function estimateWords({ tasks, usdPerTask, unknown = [] }: Estimate): [string, string] {
+  if (usdPerTask === undefined) {
+    const unpriced = unknown.find((u) => u.unpriced)?.unpriced;
+    if (!unknown.length) return ["The same cost per task", ": this changes nothing in what runs."];
+    if (unpriced) return ["Maku can't estimate this", `: it has no price for ${unpriced}.`];
+    if (unknown.some((u) => u.name === "model")) return ["Maku can't estimate this yet", ": no finished task shows how many tokens this stage uses."];
+    return ["Maku can't estimate this", "."];
+  }
+  const size = Math.abs(usdPerTask) * 1e6, last = tasks === 1 ? "task" : `${tasks} tasks`;
+  const rest = unknown.map((u) => [stageName(u.stage), u.name === "judge" ? "" : SETTINGS[u.name] ?? u.name, u.unpriced && `(no price for ${u.unpriced})`].filter(Boolean).join(" "));
+  return [
+    size < 10_000 ? "About the same cost per task" : `About ${usd(size)} ${usdPerTask < 0 ? "less" : "more"} per task`,
+    `, if it uses as many tokens as in your last ${last}.${rest.length ? ` Maku can't estimate the rest: ${rest.join(", ")}.` : ""} This says nothing about quality.`,
+  ];
+}
````

- [ ] **Step 4: Open the stage with its controls**

What is drawn after an answer comes from the factory's `after`, and not from the control. A person who picks "follow the budget" for a role whose own entry names a model sees that nothing changes.

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -375,6 +375,13 @@ and no arrow up or down. It states facts and never ranks.
 At 900 px and below the boxes stack in one column. A box is a button: it opens its stage at the foot of the
 card, on the page's surface (`.stage-panel`), one in each card, and a 10 % blue tint marks it.
 
+The open stage (`web/src/stage-panel.ts`) is where a person tries a change. Every setting that a workflow may set has
+a select, all of one width, with where its value comes from, or what it was, beside it. What the changes do stands at
+their right from 1100 px on, and under them below that: one sentence with its first words bold, the code to copy, which
+scrolls in its own box, and one primary button. It answers in place: the page never moves, and after 300 ms of waiting
+the old answer dims. A refused setting says why under it, in `--destructive-text`. Opening a stage moves no focus,
+Escape closes it and goes back to its box, and in one column it is a band under that box.
+
 ### Inputs / Fields
 - **Label:** always visible, 8 px from its control (`labelled`, `label.field`). A placeholder is an
   example, never the label. A group of fields is a hairline box, never the browser's groove.
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2899,6 +2899,24 @@ a.workflow-default { display: inline-flex; align-items: center; min-height: var(
 .stage-settings :is(dt, .stage-from), .stage-change { color: var(--muted-foreground); }
 .stage-from, .stage-change { font-size: var(--text-small); }
 .stage-change { margin: 0; }
+/* Trying a change: a control for each setting, all as wide as the widest, and beside them what the changes do. */
+.stage-panel:has(.stage-result) { grid-template-columns: minmax(0, 1fr); }
+@media (min-width: 1100px) { .stage-panel:has(.stage-result) { grid-template-columns: minmax(0, 6fr) minmax(0, 5fr); } }
+.stage-form { grid-template-columns: max-content auto minmax(0, 1fr); row-gap: var(--space-2); }
+.stage-form select { width: 100%; }
+:is(.stage-note, .stage-refused, .stage-refusals, .stage-result .stage-change) { font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
+.settings .stage-note { margin: var(--space-3) 0 0; color: var(--muted-foreground); }
+.stage-form .stage-refused { grid-column: 2 / -1; }
+.stage-refused, .stage-refusals { color: var(--destructive-text); }
+.stage-refusals { margin: 0; padding: 0; list-style: none; }
+.stage-result { display: grid; grid-template-columns: minmax(0, 1fr); align-content: start; gap: var(--space-3); }
+.stage-result > :is(ul, div):empty { display: none; }
+.stage-result[aria-busy="true"] { opacity: .6; transition: opacity 150ms 300ms; } /* a quick answer shows no wait */
+.stage-result[aria-busy="true"] button:disabled { opacity: 1; cursor: progress; }
+.settings .stage-says { margin: 0; font-variant-numeric: tabular-nums; }
+.stage-says:focus { outline: none; }
+.stage-entry { margin: 0; padding: var(--space-3); border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--card); white-space: pre; overflow-wrap: normal; }
+.stage-acts { display: flex; flex-wrap: wrap; gap: var(--space-2); }
 @media (max-width: 900px) { /* five columns need more than a tablet held upright */
   .workflow-cost { order: 0; }
   .workflow-what { flex-basis: 100%; }
@@ -2907,8 +2925,14 @@ a.workflow-default { display: inline-flex; align-items: center; min-height: var(
   .stage { grid-column: 1; }
   .stage + .stage::before { content: ""; }
   .stage-panel { grid-template-columns: minmax(0, 1fr); }
+  .stage .stage-panel { margin: var(--space-3) calc(-1 * var(--space-4)) 0; border-bottom: 1px solid var(--border); border-radius: 0; } /* a band under its own stage */
 }
 @media (max-width: 640px) {
   .stage-settings { grid-template-columns: max-content minmax(0, 1fr); }
   .stage-settings .stage-from { grid-column: 2; margin-bottom: 4px; }
+  /* A control has the whole width, under its name and where it comes from. */
+  .stage-form { grid-template-columns: minmax(0, 1fr); row-gap: var(--space-3); }
+  .stage-form > div { display: grid; grid-template-columns: max-content minmax(0, 1fr); align-items: baseline; gap: 4px var(--space-4); }
+  .stage-form dd, .stage-form .stage-refused { grid-column: 1 / -1; }
+  .stage-form .stage-from { grid-area: 1 / 2; margin: 0; text-align: right; }
 }
new file mode 100644
--- /dev/null
+++ b/web/src/stage-panel.ts
@@ -0,0 +1,174 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The open stage of a workflow, on the Workflows page: each of its settings and where it comes from. On a factory that
+// tries changes, a setting that a workflow may set has a control, and beside them is what the changes do to the cost of
+// a task, and the entry to copy. Nothing is saved: a change lasts as long as the page.
+
+import { button, el, select } from "./controls";
+import { copyButton } from "./copy";
+import { outLink } from "./links";
+import { explain, post, Refusal } from "./settings-api";
+import { estimateWords, names, settingsOf, type Change, type Choices, type Estimate, type Setting } from "./stage-settings";
+import { renderFetchError } from "./states";
+import { stageName } from "./workflow-words";
+import type { Workflow } from "./workflows-page";
+
+const CHANGE_DOCS = "https://maku.build/docs/reference/config/#change-a-shipped-workflow";
+
+// mark is the sign of what the platform wrote, and marked is parts with it when yours.
+export const mark = () => el("span", { className: "yours", textContent: "yours" });
+export const marked = (yours: boolean, ...parts: (string | Node)[]): (string | Node)[] => yours ? [...parts, " ", mark()] : parts;
+
+// Trial is what a person tries on one workflow: their changes by stage, and the factory's last word on them.
+interface Trial {
+  changes: Record<string, Change>;
+  tried?: { entry: string; after: Workflow; estimate?: Estimate };
+  refused?: string[]; failed?: string; asking?: boolean;
+  change: (role: string, c?: Change) => void; // the changes of one stage, none when left out
+  ask: () => void;
+  draw: () => void; // on the stage that is open
+}
+
+// Tries is what it takes to try changes: what they may name, the broker, and the page's trials by workflow.
+export interface Tries { choices: Choices; get: typeof fetch; trials: Map<string, Trial> }
+
+// trialOf is the page's trial of workflow, which starts with no change. It asks the factory one question at a time: what
+// changes before the answer is asked next.
+function trialOf(workflow: string, { get, trials }: Tries): Trial {
+  const ask = async () => {
+    if (t.asking) return t.draw();
+    t.asking = true;
+    let asked: string;
+    do {
+      asked = JSON.stringify(t.changes);
+      t.draw();
+      let tried = t.tried, refused: string[] | undefined, failed: string | undefined;
+      try {
+        tried = asked === "{}" ? undefined : await post("/api/workflows/dry-run", { workflow, changes: t.changes }, get) as Trial["tried"];
+      } catch (e) {
+        if (e instanceof Refusal && e.message === "invalid_definition") refused = e.detail.split("\n").filter(Boolean);
+        else failed = explain(e instanceof Error ? e.message : String(e));
+      }
+      Object.assign(t, { tried, refused, failed });
+    } while (asked !== JSON.stringify(t.changes));
+    t.asking = false;
+    t.draw();
+  };
+  const t: Trial = trials.get(workflow) ?? {
+    changes: {}, draw: () => {}, ask: () => void ask(),
+    change: (role, c = {}) => {
+      if (Object.keys(c).length) t.changes[role] = c; else delete t.changes[role];
+      void ask();
+    },
+  };
+  trials.set(workflow, t);
+  return t;
+}
+
+// ORIGINS are the words for where a setting comes from; "yours" has its mark, and "shipped" says itself.
+const ORIGINS: Record<string, string> = { budget: "follows the budget", agent: "the agent's own", private: "providers read public code only" };
+
+// settingRow is a setting of today's stage on the page: its name, its value or, with onTry, a control for another, and
+// where it comes from. draw shows it as x, at the value chosen, and why that one is refused.
+function settingRow(today: Setting, id: string, title: string, onTry?: (value: unknown) => void) {
+  const row = el("div"), name = el("dt"), value = el("dd"), from = el("dd", { className: "stage-from", id: `${id}-from` });
+  const why = el("dd", { className: "stage-refused", id: `${id}-why` }), now = JSON.stringify(today.at);
+  const may = onTry && today.from ? (today.may ?? []).map(([v, words]): [string, string] => [JSON.stringify(v), words]) : [];
+  const control = may.length > 1 ? select(id, `${today.name}, ${title}`, may) : undefined;
+  row.append(name, value, from);
+  if (control) {
+    control.id = id;
+    control.setAttribute("aria-describedby", `${from.id} ${why.id}`);
+    control.onchange = () => onTry!(JSON.parse(control.value));
+    name.append(el("label", { htmlFor: id, textContent: today.name }));
+    value.append(control);
+    row.append(why);
+  } else name.textContent = today.name;
+  const draw = (x: Setting, chosen = x.at, refused: string[] = []) => {
+    row.hidden = !x.from;
+    if (control) control.value = JSON.stringify(chosen); else value.textContent = x.value;
+    from.replaceChildren(control && JSON.stringify(chosen) !== now ? `was ${may.find(([v]) => v === now)?.[1] ?? today.value}`
+      : x.from === "yours" ? mark() : ORIGINS[x.from ?? ""] ?? x.from ?? "");
+    why.hidden = !refused.length;
+    why.textContent = refused.join(" ");
+    if (refused.length) control?.setAttribute("aria-invalid", "true"); else control?.removeAttribute("aria-invalid");
+  };
+  draw(today);
+  return { row, draw };
+}
+
+// resultOf is what the changes of t do, beside the controls of stage role of w: the cost and the entry to copy, or why
+// there is none. yours is whether the platform set something on that stage. draw shows it, with the refused lines that no
+// control has.
+function resultOf(w: Workflow, role: string, t: Trial, yours: boolean) {
+  const box = el("div", { className: "stage-result" }), says = el("p", { className: "stage-says", tabIndex: -1 }), refusals = el("ul", { className: "stage-refusals" });
+  const failure = el("div"), entry = el("pre", { className: "stage-entry" }), acts = el("div", { className: "stage-acts" }), where = el("p", { className: "stage-change" });
+  const copy = copyButton(`Copy ${w.name}`, () => t.tried?.entry ?? "");
+  const back = button("Back to shipped", "shipped", () => t.change(role, t.changes[role]?.shipped ? undefined : { shipped: true }));
+  says.setAttribute("role", "status");
+  copy.classList.add("primary");
+  back.hidden = !yours;
+  acts.append(copy, back);
+  where.append("Nothing is saved here: to keep a change, put its entry in your platform's config, in place of any ", el("code", { textContent: w.name }), " there. ", outLink("Docs", CHANGE_DOCS));
+  box.append(says, refusals, failure, entry, acts, where);
+  const draw = (refused: string[]) => {
+    const [lead, rest] = t.failed ? ["", ""] : t.refused ? [explain("invalid_definition"), ""] : t.tried?.estimate ? estimateWords(t.tried.estimate)
+      : t.tried ? ["Maku can't estimate this now", ": GitHub did not say which repositories you can read."] : ["", "Change a setting to see what it does to the cost of a task."];
+    if (says.textContent !== lead + rest) says.replaceChildren(el("strong", { textContent: lead }), rest);
+    refusals.replaceChildren(...refused.map((l) => el("li", { textContent: l })));
+    const held = failure.contains(document.activeElement); // it pressed Retry
+    failure.replaceChildren(...t.failed ? [renderFetchError(t.failed, t.ask)] : []);
+    if (held) says.focus({ preventScroll: true });
+    entry.textContent = t.tried?.entry ?? "";
+    entry.hidden = copy.hidden = !t.tried || !!t.refused || !!t.failed;
+    copy.disabled = !!t.asking;
+    back.textContent = t.changes[role]?.shipped ? "Keep yours" : "Back to shipped";
+    back.setAttribute("aria-label", `${back.textContent}, ${stageName(role)} in ${w.name}`);
+    acts.hidden = copy.hidden && back.hidden;
+    box.setAttribute("aria-busy", String(!!t.asking));
+  };
+  return { box, draw };
+}
+
+// stagePanel is stage role of w, open under its row: its settings and, with tries, what a change of them does.
+export function stagePanel(w: Workflow, role: string, tries?: Tries): HTMLElement[] {
+  const s = w.stages!.find((x) => x.role === role)!, title = `${stageName(role)} in ${w.name}`, today = settingsOf(w, role, tries?.choices);
+  const code = (text: string) => el("code", { textContent: text });
+  const facts = el("div"), list = el("dl", { className: "stage-settings" });
+  facts.append(el("h3", { className: "stage-title", textContent: title }), list);
+  if (role === "implementer") {
+    const note = el("p", { className: "stage-note" });
+    note.append(...s.from.model === "budget" ? ["The model follows the budget: ", code(`tiers.${s.tier}.model`), ", for every workflow."]
+      : ["The model comes from ", code("models.implementer"), ", under ", code("loops"), "."]);
+    facts.append(note);
+  }
+  if (!tries) {
+    list.append(...today.filter((x) => x.from).map((x) => settingRow(x, "", title).row));
+    const where = el("p", { className: "stage-change" });
+    where.append("To change a setting, write it under ", code(`workflows.${w.name}`), " in your platform's config. ", outLink("Docs", CHANGE_DOCS));
+    return [facts, where];
+  }
+
+  const t = trialOf(w.name, tries);
+  const rows = today.map((x, i) => settingRow(x, `${w.name}-setting-${i}`, title, (value) => {
+    const mine: Change = { ...t.changes[role], [x.key!]: value };
+    if (!mine.shipped && JSON.stringify(value) === JSON.stringify(x.at)) delete mine[x.key!]; // put back
+    t.change(role, mine);
+  }));
+  const yours = w.from.stages !== "yours" && today.some((x) => x.may?.length && s.from[x.key!] === "yours");
+  const result = resultOf(w, role, t, yours);
+  list.classList.add("stage-form");
+  list.append(...rows.map((r) => r.row));
+  t.draw = () => {
+    const agreed = !t.asking && !t.refused && !t.failed, mine = t.changes[role] ?? {}, now = settingsOf(t.tried?.after ?? w, role, tries.choices, w);
+    const lines = new Set(t.refused);
+    for (const [i, { key, from }] of today.entries()) {
+      const about = key && from ? [...lines].filter((l) => names(l, role, key)) : [];
+      about.forEach((l) => lines.delete(l));
+      rows[i].draw(now[i], !agreed && key && key in mine ? mine[key] : now[i].at, about);
+    }
+    result.draw([...lines]);
+  };
+  t.draw();
+  return [facts, result.box];
+}
--- a/web/src/workflows-page.ts
+++ b/web/src/workflows-page.ts
@@ -9,11 +9,12 @@ import { el } from "./controls";
 import { plural, usd } from "./format";
 import { icon } from "./icons";
 import { INTROS } from "./intros";
-import { outLink } from "./links";
 import { readQuery, syncQuery } from "./query";
 import { repositoryHref } from "./repository-page";
 import { failed, settingsFrame, type CatalogueProfile } from "./settings";
 import { read } from "./settings-api";
+import { mark, marked, stagePanel, type Tries } from "./stage-panel";
+import { modelWords, type Choices } from "./stage-settings";
 import { loadingSkeleton } from "./states";
 import type { ThemeController } from "./theme";
 import { workflowResults, type Results } from "./workflow-results";
@@ -39,20 +40,8 @@ export interface Workflow extends Pick<CatalogueProfile, "stepUp" | "stepUpCeili
 const COLUMNS = new Map([["scoper", 1], ["tester", 2], ["implementer", 3], ["triager", 3], ["judge", 4], ["reviewer", 5]]);
 const columnOf = (s: Stage): number => COLUMNS.get(s.role) ?? 4;
 
-const CHANGE_DOCS = "https://maku.build/docs/reference/config/#change-a-shipped-workflow";
-
 const line = (text: string) => el("span", { textContent: text });
 
-// mark is the sign of what the platform wrote, and marked is parts with it when yours.
-const mark = () => el("span", { className: "yours", textContent: "yours" });
-const marked = (yours: boolean, ...parts: (string | Node)[]): (string | Node)[] => yours ? [...parts, " ", mark()] : parts;
-
-// modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
-function modelWords(s: Stage): string {
-  const size = s.from.model === "budget" ? s.tier : s.model?.match(/^tier-(.+)$/)?.[1];
-  return size ? `${size} model` : s.model ?? "";
-}
-
 // does is what a stage does, in a few words; "" for one that only does its work.
 function does(s: Stage, before: Stage[]): string {
   const own = !COLUMNS.has(s.role);
@@ -67,7 +56,7 @@ function does(s: Stage, before: Stage[]): string {
 }
 
 // stageItem is one stage of w: a button that opens its settings in panel.
-function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement): HTMLLIElement {
+function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement, tries?: Tries): HTMLLIElement {
   const li = el("li", { className: "stage" });
   li.style.setProperty("--column", String(columnOf(s)));
   if (s.when) li.dataset.asked = "";
@@ -76,7 +65,7 @@ function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement):
   box.dataset.stage = s.role;
   box.setAttribute("aria-expanded", "false");
   box.setAttribute("aria-controls", panel.id);
-  box.onclick = () => toggle(w, s, box, panel);
+  box.onclick = () => toggle(w, s, box, panel, tries);
   const name = el("strong");
   name.append(...marked(w.from.stages !== "yours" && Object.values(s.from).includes("yours"), stageName(s.role),
     el("span", { className: "sr-only", textContent: ` in ${w.name}` })));
@@ -85,51 +74,28 @@ function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement):
   return li;
 }
 
-// ORIGINS are the words for where a setting comes from; "yours" has its mark, and "shipped" says itself.
-const ORIGINS: Record<string, string> = { budget: "follows the budget", agent: "the agent's own", private: "providers read public code only" };
+const opened = (card: HTMLElement) => card.querySelector<HTMLElement>('.stage-box[aria-expanded="true"]');
 
-// settingsOf is what may be set on a stage: where it comes from, its name here and its value. One the stage does not
-// take comes from nowhere.
-function settingsOf(s: Stage): [from: string | undefined, name: string, value: string][] {
-  const judge = s.role === "judge", words = modelWords(s), onOff = (on?: boolean) => on ? "on" : "off";
-  return [
-    [judge ? s.from.judge : s.from.model, "Model", words === s.model ? words : `${words} (${s.model})`],
-    [s.privateModel && "private", "On private code", s.privateModel ?? ""],
-    [s.from.effort, "Effort", s.effort ?? ""],
-    [s.from.split, "Splits", s.maxParts ? `into up to ${s.maxParts} parts` : "never"],
-    [s.from.when, "Runs", s.when ? "only where a repository asks" : "always"],
-    [s.from.checks, "Your checks", onOff(s.checks)],
-    [s.from.search, "Code search", onOff(s.search)],
-    [s.from.stallSteps === "yours" ? "yours" : s.from.stall, "If it stalls", s.stallSteps ? `ends after ${s.stallSteps} steps without a commit` : "goes on"],
-    [judge ? undefined : s.from.judge, "Judge", "none"], // one that is on is a stage of its own
-    [s.from.maxRounds, "Rounds", String(s.rounds ?? 0)],
-  ];
+// inColumn is the width at which the stages are in one column (app.css). place then puts the open stage of a card under
+// its own box, and else at the foot of the card.
+const inColumn = () => typeof matchMedia === "function" ? matchMedia("(max-width: 900px)") : undefined;
+function place(card: HTMLElement): void {
+  const panel = card.querySelector(".stage-panel")!, box = opened(card);
+  if (box && inColumn()?.matches) box.after(panel); else card.append(panel);
 }
 
-// stagePanel is stage s of w, open under its row: its settings, and how to change one.
-function stagePanel(w: Workflow, s: Stage): HTMLElement[] {
-  const list = el("dl", { className: "stage-settings" });
-  for (const [from, name, value] of settingsOf(s)) {
-    if (!from) continue;
-    const row = el("div"), at = el("dd", { className: "stage-from" });
-    at.append(from === "yours" ? mark() : ORIGINS[from] ?? from);
-    row.append(el("dt", { textContent: name }), el("dd", { textContent: value }), at);
-    list.append(row);
-  }
-  const facts = el("div"), change = el("p", { className: "stage-change" });
-  facts.append(el("h3", { className: "stage-title", textContent: `${stageName(s.role)} in ${w.name}` }), list);
-  change.append("To change a setting, write it under ", el("code", { textContent: `workflows.${w.name}` }), " in your platform's config. ", outLink("Docs", CHANGE_DOCS));
-  return [facts, change];
-}
+// choosing is whether a select has its list open: Escape is then for that list. Firefox tells the page of it too.
+const choosing = (e: Element): boolean => { try { return e.matches("select:open"); } catch { return false; } };
 
 // toggle opens stage s of w under its row, in place of the one open there, or closes it. The address names the last one
 // opened, and its workflow is the marked one.
-function toggle(w: Workflow, s: Stage, box: HTMLElement, panel: HTMLElement): void {
+function toggle(w: Workflow, s: Stage, box: HTMLElement, panel: HTMLElement, tries?: Tries): void {
   const on = box.getAttribute("aria-expanded") !== "true";
   const card = panel.closest<HTMLElement>(".workflow")!;
   for (const b of card.querySelectorAll(".stage-box")) b.setAttribute("aria-expanded", String(on && b === box));
-  panel.replaceChildren(...(on ? stagePanel(w, s) : []));
+  panel.replaceChildren(...(on ? stagePanel(w, s.role, tries) : []));
   panel.hidden = !on;
+  place(card);
   for (const c of card.parentElement!.querySelectorAll(".workflow")) c.toggleAttribute("data-linked", on && c === card);
   syncQuery({ workflow: on ? w.name : "", stage: on ? s.role : "" });
   if (on) panel.scrollIntoView?.({ block: "nearest" });
@@ -174,7 +140,7 @@ function arrow(w: Workflow, below: string | undefined): string {
 
 // workflowCard is one workflow's row: its name and what it may spend, its stages, how it has done, where a failed task
 // goes when that is not the workflow below, and under them the stage that is open.
-function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
+function workflowCard(w: Workflow, elsewhere: boolean, tries?: Tries): HTMLElement {
   const card = el("section", { className: "workflow" });
   card.dataset.workflow = w.name;
   const top = el("div", { className: "workflow-top" });
@@ -190,7 +156,7 @@ function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
     const columns = stages.map(columnOf); // the line that joins the boxes goes from the first column to the last
     ol.style.setProperty("--first", String(Math.min(...columns)));
     ol.style.setProperty("--last", String(Math.max(...columns) + 1));
-    ol.append(...stages.map((s, i) => stageItem(w, s, stages.slice(0, i), panel)));
+    ol.append(...stages.map((s, i) => stageItem(w, s, stages.slice(0, i), panel, tries)));
     card.append(ol);
   } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
   card.append(...workflowResults(w.results));
@@ -201,15 +167,21 @@ function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
     card.append(p);
   }
   card.append(panel);
+  card.onkeydown = (e) => {
+    const box = opened(card), on = e.target as Element;
+    if (e.key !== "Escape" || !box || !(box.contains(on) || panel.contains(on)) || choosing(on)) return;
+    box.click(); // closes it
+    box.focus();
+  };
   return card;
 }
 
 // page is every workflow in one column, with an arrow down to the next one where a failed task goes there.
-function page(workflows: Workflow[]): Node[] {
+function page(workflows: Workflow[], tries?: Tries): Node[] {
   const out: HTMLElement[] = [];
   for (const [i, w] of workflows.entries()) {
     const why = arrow(w, workflows[i + 1]?.name);
-    out.push(workflowCard(w, !why));
+    out.push(workflowCard(w, !why, tries));
     if (!why) continue;
     const p = el("p", { className: "workflow-next" });
     const short = el("span");
@@ -231,10 +203,12 @@ export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch
     { crumbs: [{ label: "System", href: "/system" }, { label: "Workflows" }], intro: INTROS.workflows });
   main.append(loadingSkeleton("Loading the workflows"));
   try {
-    main.replaceChildren(...page((await read<{ workflows: Workflow[] }>("/api/workflows", get)).workflows));
+    const { workflows, choices } = await read<{ workflows: Workflow[]; choices?: Choices }>("/api/workflows", get);
+    main.replaceChildren(...page(workflows, choices && { choices, get, trials: new Map() }));
   } catch (e) {
     return failed(main, e, () => void mountWorkflows(app, get, theme));
   }
+  inColumn()?.addEventListener("change", () => main.querySelectorAll<HTMLElement>(".workflow").forEach(place));
   const linked = [...main.querySelectorAll<HTMLElement>(".workflow")].find((c) => c.dataset.workflow === readQuery("workflow"));
   if (!linked) return;
   linked.dataset.linked = "";
````

- [ ] **Step 5: Explain it, build, and see everything pass**

````diff
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -356,6 +356,9 @@ workflows:
 To add or remove a stage, write `stages`. `overrides` is refused beside `stages`, for a stage the workflow
 does not have, and in a workflow of your own.
 
+The Workflows page writes such an entry for you, with what it does to the cost of a task
+([Try a change]({{< relref "/docs/reference/web-ui-settings.md#try-a-change" >}})).
+
 `maku workflow show` prints every setting of a workflow, and whether it is yours or comes from Maku:
 
 ```console
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -150,6 +150,27 @@ cost $0.63, typical time 41 min.` It covers the repositories you can read, so tw
 The [public record]({{< relref "/docs/concepts/record.md#by-workflow" >}}) counts a task in the workflow it **started**
 in, so its numbers differ.
 
+### Try a change to a workflow {#try-a-change}
+
+In an open stage of [the Workflows page](#workflows-page), give a setting another value. The page says what that does to
+the cost of a task, and writes the workflow's entry. **Nothing is saved**: your changes last until you leave or reload the
+page. To keep them, press **Copy careful**: the entry starts at `workflows:`. Merge it into your platform's config at its
+top level, which is `spec` in a `Factory` object, in place of any `careful` there.
+
+| You see | Means |
+|---|---|
+| `About $0.12 less per task, if it uses as many tokens as in your last 20 tasks` | The same tokens at the new model's price. The tasks are the last ones that ended in this workflow, in the repositories you can read: two people may see different amounts |
+| `Maku can't estimate this` | Past tokens don't tell: another effort or judge, more rounds or a split use other ones. Another model has an estimate |
+| `It has no price for tier-light` | Add the name to [`meter.prices`]({{< relref "/docs/reference/budgets.md" >}}), as you would a served model. Maku knows the price of a name by itself once a task's implementer has run on it |
+| `Maku can't estimate this now` | GitHub did not say whether you can read one of the repositories. An estimate without its tasks would mislead: change the setting again in a moment |
+| `No finished task shows how many tokens this stage uses` | The stage has not run yet in this workflow, or only before Maku kept its tokens |
+| The entry | All your settings of this workflow, of its other stages too. The factory has loaded it as it loads its config. What it leaves out [comes from Maku]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}). A workflow of your own is written whole |
+| `Your platform's config would refuse this` | The reason is under the setting, or under this line, in the words the factory would use at its start |
+| **Back to shipped** | The entry without your settings of this stage |
+
+The implementer's model and effort have no list: its model comes from the workflow's budget (`tiers`), which other
+workflows share. `maku workflow dry-run careful --file definition.yaml` tries a definition with another budget.
+
 ### A policy's page, in words
 
 A policy's page opens with the sentence the factory builds about it: what it merges without you,
````

```bash
(cd web && npx tsc --noEmit && npx vitest run test/stage-panel.test.ts test/workflows-page.test.ts test/refusals.test.ts test/one-form.test.ts test/surfaces.test.ts test/type-scale.test.ts && npm run build)
bash hack/docs.sh
bash hack/vocabulary.sh
```

- [ ] **Step 6: Look at it, on a phone too**

This makes a throwaway page with canned answers, outside the repository, and a script that tries three changes in light, in dark and 390 px wide. It needs Chromium for Playwright 1.56.0: `uv run --no-project --with playwright==1.56.0 playwright install chromium` fetches it if it is missing.

```bash
seen="${TMPDIR:-/tmp}/maku-seen"; mkdir -p "$seen/site"
cat > "$seen/seen.ts" <<'TS'
// The Workflows page with canned answers, and no broker: another model for the reviewer of careful has an estimate, its
// rounds have none, and a split is refused.
import type { Change } from "./src/stage-settings";
import { applyTheme, initTheme } from "./src/theme";
import { mountWorkflows, type Stage, type Workflow } from "./src/workflows-page";

const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "tier-frontier", effort: "high", tier: "frontier", from: { model: "budget", effort: "agent" }, ...over });
const careful = (model = "gemini-standard", rounds = 2): Workflow => ({
  name: "careful", description: "Planned first, judged before review. For wide or unclear tasks.", ceilingUSD: 13.6, from: { stages: "shipped" },
  stages: [
    stage("scoper", { maxParts: 4, from: { model: "budget", effort: "agent", split: "shipped" } }),
    stage("tester", { when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } }),
    stage("implementer", { checks: true, search: true, stallSteps: 80,
      from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped", stall: "shipped", stallSteps: "shipped" } }),
    { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } },
    stage("reviewer", { model, effort: "medium", rounds, from: { model: "yours", effort: "yours", maxRounds: rounds === 2 ? "shipped" : "yours" } }),
  ],
});
const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function tried({ scoper, reviewer = {} }: Record<string, Change>): Response {
  if (scoper) return answer({ error: "invalid_definition", detail: "workflows.careful.stages: split needs meter.prices: a family's cap is in USD" }, 400);
  const { model = "gemini-standard", maxRounds: rounds = 2 } = reviewer;
  const overrides = rounds === 2 ? "" : `    overrides:\n      reviewer: {maxRounds: ${rounds}}\n`;
  return answer({
    entry: `workflows:\n  careful:\n    models: {reviewer: ${model}}\n    effort: {reviewer: medium}\n${overrides}`, after: careful(model, rounds),
    estimate: { tasks: 20, usdPerTask: model === "tier-light" ? -0.12 : undefined, unknown: overrides ? [{ stage: "reviewer", name: "maxRounds" }] : undefined },
  });
}

const get = (async (path: RequestInfo | URL, init?: RequestInit) => {
  if (String(path) === "/api/workflows") return answer({ workflows: [careful()], choices: { models: ["tier-light", "tier-frontier", "gemini-standard"], judges: ["tier-light"] } });
  return String(path) === "/api/workflows/dry-run" ? tried(JSON.parse(String(init?.body)).changes) : answer({}, 404);
}) as typeof fetch;
const theme = initTheme();
applyTheme(new URLSearchParams(location.search).get("theme") === "dark" ? "dark" : "light");
void mountWorkflows(document.getElementById("app")!, get, theme);
TS
cat > "$seen/seen.html" <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/assets/app.css">
<body><div id="app"></div><script type="module" src="/seen.js"></script></body>
</html>
HTML
cat > "$seen/look.py" <<'PY'
# look.py <folder>: three changes, in light, in dark and on a phone, with a screenshot of what each one shows.
import sys
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch()
    for name, width, height, theme in [("light", 1280, 900, "light"), ("dark", 1280, 900, "dark"), ("phone", 390, 844, "light")]:
        page = browser.new_page(viewport={"width": width, "height": height})
        page.goto(f"http://127.0.0.1:4198/seen.html?theme={theme}&workflow=careful&stage=reviewer")
        page.add_style_tag(content=".bottom-bar, .skip-link { display: none !important }")  # fixed: they would hide a part of a whole-page picture

        def choose(setting, option):
            at = page.evaluate("scrollY")
            page.get_by_label(f"{setting}, ").select_option(label=option)
            page.wait_for_selector(".stage-result[aria-busy=false]")
            assert page.evaluate("scrollY") == at, f"{name}: the page moves when {setting} changes"
            assert not page.evaluate("document.documentElement.scrollWidth > innerWidth"), f"{name}: the page scrolls sideways"
            page.screenshot(path=f"{sys.argv[1]}/{name}-{setting}.png", full_page=True)
            if name == "light":
                print(f"{setting}: {page.locator('.stage-says').text_content()}")

        choose("Model", "tier-light")
        choose("Rounds", "1")
        page.keyboard.press("Escape")
        assert page.evaluate("document.activeElement.dataset.stage") == "reviewer", f"{name}: Escape does not go back to the stage"
        page.locator('.stage-box[data-stage="scoper"]').click()
        choose("Splits", "never")
    browser.close()
PY
(
  cd web
  npx esbuild --loader=ts --bundle --format=esm --target=es2022 --log-level=warning --outfile="$seen/site/seen.js" < "$seen/seen.ts"
  cp -r ../internal/humanapi/ui/dist/. "$seen/seen.html" "$seen/site/"
  SERVE_ROOT="$seen/site" PORT=4198 node preview/serve.mjs >/dev/null & trap "kill $!" EXIT
  sleep 1
  uv run --quiet --no-project --with playwright==1.56.0 python "$seen/look.py" "$seen"
)
```

Expected: no error about a page that moves or scrolls sideways, and these three lines:

```text
Model: About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality.
Rounds: About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. Maku can't estimate the rest: Reviewer rounds. This says nothing about quality.
Splits: Your platform's config would refuse this.
```

Then open the pictures in `${TMPDIR:-/tmp}/maku-seen`:

- `light-Model.png` and `dark-Model.png`: the settings on the left, with controls of one width. On the right, the sentence with its first words bold, the entry, one blue button and "Back to shipped".
- `light-Splits.png`: the refusal is under **Splits**, and there is nothing to copy.
- `phone-Rounds.png`: the open stage is a band under its own box. Each control has the whole width, and the entry scrolls in its own box.

Remove it all once you have looked:

```bash
rm -r -- "${TMPDIR:-/tmp}/maku-seen"
```

- [ ] **Step 7: Commit**

```bash
git add web/src web/test web/DESIGN.md internal/humanapi/ui/dist website/content/docs/reference
git commit -m "feat(web): try a change to a workflow, and see what it costs"
```

## Task 8: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat: try a change to a workflow, and see what it costs`

Description:

> Click a stage on the Workflows page and change a setting. The page says what that does to the cost of a task: "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality." It also writes the workflow's entry, to copy into your platform's config.
>
> Nothing is saved from the page.
>
> - **The estimate:** the tokens of the workflow's last tasks, at the new model's price. Past tokens say nothing about another effort or more rounds, so the page says "Maku can't estimate this". It names a model that has no price.
> - **Whose tasks:** those of the repositories you can read. Two people may see different amounts.
> - **The entry:** only the settings that are not Maku's. The factory loads it before it answers, so what you copy loads. **Back to shipped** takes your settings of one stage out of it.
> - **A refused change** says why, in the words the factory would use at its start.
>
> `maku workflow dry-run --file` gains the same: it now refuses each definition that the factory would refuse, says why, and prices another budget.
>
> **API:** `POST /v1/workflows/dry-run` and `POST /api/workflows/dry-run` take `changes`, and answer with `entry`, `after` and `estimate`. `invalid_definition` has a `detail`. Anyone signed in who can read one repository may call them. `GET /v1/workflows` and `GET /api/workflows` have `choices`. There is no migration and no new setting. With an older factory, the page shows each setting without a control, as before.

- [ ] **Step 3: Try it on the platform**

After the deploy, open **System**, then **Workflows**, and the reviewer of `careful`. Give it another model, press **Copy careful**, and put the entry in the `Factory` object of your GitOps repository. Before you commit it, read it back with the command that loads the same files:

```bash
maku workflow show careful --config factory.yaml resources/*.yaml
```

The reviewer's model must be the new one, with `yours` beside it, and every other line as it was.

Then check one estimate by hand. Take the tokens of the reviewer in one finished task:

```bash
kubectl get tasks.maku.ogenki.io -A -o json | jq '
  [.items[] | select(.status.profile.name == "careful" and .status.endedAt)] | sort_by(.status.endedAt) | last
  | .status.runs[] | select(.role == "reviewer") | .tokensByKind'
```

`input` holds the tokens read from the cache and written to it: take them off it. Then multiply each kind by its price in `meter.prices`, for both models. The difference is that task's part of the amount.

## Deviations and choices

| Point | What the plan does |
|---|---|
| The page sends changes, not YAML | The factory writes the entry, so the code that reads a config is the only one that knows its form. `definition` still takes YAML in the short form |
| A setting equal to the shipped one | It is not in the entry. `careful: {}` is the answer when nothing differs, and it loads |
| A workflow written whole under a shipped name | The entry has the short form when that gives the same workflow. What it leaves out then follows Maku's releases. The reader page says so |
| The workflow of a `loops` row or a template | Its models and efforts can change. For the rest, the page says to write its stages |
| Settings from elsewhere | A model named in a `loops` row or under `roles` stays after **Back to shipped** or "follow the budget". The page shows what runs, so it says so |
| Several changes | The page keeps the changes of each stage until it is reloaded, and the entry has them all |
| The judge's model | Maku can't estimate it. A run records what its judge cost, and not its judge's tokens |
| A summary on private code | It runs on the light model. When that is also the model of the stage, its tokens count as the stage's: a little too much, which "about" covers |
| The implementer's search | `countedWith` names the judge or the search that hides an implementer's tokens. The terminal says it. The page does not need it, since it offers no other model for the implementer |
| Who may ask for a dry run | It took a member's role before. It now takes the people who see the page, as the design says |
| In one column | The open stage moves from the foot of the card to under its own box: at the foot of a phone's card, a person would not see what they opened |
