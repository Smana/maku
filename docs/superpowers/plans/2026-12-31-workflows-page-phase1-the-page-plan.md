# The Workflows Page, Phase 1: Every Stage, Setting and Origin Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One page shows what each workflow runs, stage by stage, which settings are yours, and where a failed task goes next.

**Architecture:** The factory already lists a workflow's settings with their origin. Each setting now says which stage it changes, so the factory can serve every workflow as a list of stages, with what runs in each. The broker forwards that answer with the caller's own token. A new page draws it: one card for each workflow, the same stage always in the same column, and a stage that opens its settings.

**Tech Stack:** Go, the standard library's HTTP server, TypeScript without a framework, CSS grid, vitest, esbuild.

**Spec:** [2026-12-31-workflows-page-design.md](../specs/2026-12-31-workflows-page-design.md), sections "What a row shows" and "API", decisions WP1, WP3, WP4 and WP6. This is phase 1 of 3. Results (phase 2) and trying a change (phase 3) are not here.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package, hand-written fakes and vitest. The failing test comes first.
- A setting's `Key` is for people. Code reads `Stage` and `Name`, and never takes a key apart.
- The page and its API name only the repositories that the person reads. Nothing says how many others there are.
- Names, descriptions, roles and models come from a config. The page sets them as text, never as markup.
- Nothing here writes: no route, no table, no setting.
- The header gets no new link (WP6).
- Say "workflow" on the page and in the reader pages, never "profile".
- `website/content/docs/use/interfaces/web-ui.md` is almost at its limit of 1,500 words. `bash hack/docs.sh` counts them.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - Under the title: "What runs when you start a task. When a task fails, it moves on to the next workflow once."
  - "yours marks a setting from your platform's config. The rest comes with Maku."
  - In a row: "up to $5.10", "default in acme/api", "default in 2 repositories", "Triage chooses its stages for each task."
  - On an arrow: "if it fails", "if it runs out of budget or rounds"
  - In a stage: "standard model", "only where a repository asks", "checks the evidence", "your own role, read-only", "after the reviewer", "runs your checks"
  - An open stage: "Reviewer in careful", then "Model", "On private code", "Effort", "Splits", "Runs", "Your checks", "Code search", "If it stalls", "Judge" and "Rounds"
  - Where a setting comes from: "yours", "shipped", "follows the budget", "the agent's own", "providers read public code only"
  - "To change a setting, write it under workflows.careful in your platform's config."
  - On System: "Every workflow, stage by stage" and "See what each one runs, which settings are yours, and where a failed task goes next."
  - On a repository's page: "See each setting, and where it comes from"

## Where the page gets its facts

```mermaid
flowchart LR
  config["The factory's config"] --> settings["WorkflowSettings<br>each setting: its stage, yours or shipped"]
  settings --> list["catalogue.Workflows<br>each stage, with what its runs get"]
  reads["The repositories this person reads"] --> list
  list -->|"GET /v1/workflows"| broker["maku-broker"]
  broker -->|"GET /api/workflows"| page["/workflows"]
  page --> row["A row: its stages,<br>and where a failed task goes"]
  row -->|"a click"| panel["An open stage:<br>each setting and its origin"]
```

## Where phases 2 and 3 plug in

`workflowCard` in `web/src/workflows-page.ts` draws one row.

| Phase | On the page | Under it |
|---|---|---|
| 2, how it has done | Two lines in `workflowCard`, after the stages (`.workflow-line`) and before the sentence about the next workflow (`.workflow-elsewhere`) | A field on `offer.Workflow`, filled by `catalogue.Workflows`, whose `readable` argument already holds the repositories that the figures may cover |
| 3, trying a change | The right half of an open stage: `stagePanel` returns its settings, then one paragraph that says where to write a change. The form and the YAML take the place of that paragraph | `WorkflowSetting.Key`, `Stage` and `Name` say what to write for each setting. `POST /api/workflows/dry-run` and `(*Config).CompileCandidate` check it |

## File map

| File | Responsible for |
|---|---|
| `internal/factory/config/workflowsettings.go` | Each setting says its stage and its name; the tier that each stage runs at |
| `internal/factory/reconciler/team.go` | The reviewer's tier rule moves to the config, so the page and the runs share it |
| `internal/factory/catalogue/offer/workflows.go` (new) | The answer's shape: a workflow, a stage, and the four origins |
| `internal/factory/catalogue/workflows.go` (new) | Every workflow as one person sees it: what each stage runs on, and where each setting comes from |
| `internal/factory/api/workflows.go` (new), `internal/factory/api/catalogue.go` | `GET /v1/workflows`, and the one check of which repositories a caller reads |
| `internal/runrequest/stages.go` | The broker's call to it |
| `internal/humanapi/stages.go`, `internal/humanapi/server.go` | `GET /api/workflows`, and the page's address `/workflows` |
| `web/src/workflows-page.ts` (new) | The page: rows, columns, arrows, and a stage that opens |
| `web/src/app.css`, `web/DESIGN.md` | Its look, and the rule for it |
| `web/src/main.ts`, `web/src/intros.ts`, `web/src/icons.ts`, `web/src/workflow-words.ts` | The route, the line under the title, the down arrow, the judge's name |
| `internal/humanapi/install.go`, `web/src/install-banner.ts`, `web/src/settings.ts` | System leads to the page where there is one |
| `web/src/repository-page.ts`, `web/src/profile.ts` | The links from a repository's page and from a room |
| `internal/factory/reconciler/facts.go` | A room's card names the same maximum as the page |
| `website/content/docs/reference/api.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/use/interfaces/web-ui.md` | What a reader finds: the two routes, the page, its words |

## Task 1: A setting says which stage it changes

`WorkflowSettings` gives keys made for people: `models.scoper`, `loops.default.stallSteps`. A page that shows a stage needs to know which settings are its own.

**Files:**
- Modify: `internal/factory/config/workflowsettings.go`, `internal/factory/reconciler/team.go`
- Test: `internal/factory/config/workflowsettings_test.go`

**Interfaces:**
- Consumes: `(c *Config) WorkflowSettings(name string) []WorkflowSetting`, `(c *Config) TaskTier(r *Repository, workflow, current string) string`, `(c *Config) CompiledStages(name string) []StageDef`, `(c *Config) IsCustomReadRole(role string) bool`
- Produces:
  - `WorkflowSetting` gains `Stage, Name, Tier string`. `Stage` is the role whose stage the setting changes, and `""` for the whole workflow. An implementer's judge is a stage of its own, `judge`. `Name` is one of `model`, `effort`, `split`, `gate`, `when`, `checks`, `search`, `stall`, `stallSteps`, `judge`, `maxRounds` for a stage
  - `config.OtherTier(tier string) string`, moved from the reconciler's `otherTier`
  - `(c *Config) StageTier(name, role string) string`: the tier of `role`'s run, for a task with the workflow's own budget

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/config/workflowsettings_test.go
+++ b/internal/factory/config/workflowsettings_test.go
@@ -118,6 +118,110 @@ loops.careful.stallSteps 60 yours`},
 	}
 }
 
+// A page shows each setting in its stage: a setting says which one, and what it sets there, so no reader takes its key
+// apart. The judge is a stage of its own, unless there is none: then that is the implementer's setting. The scoper runs
+// as a triager, so a triager's settings are its own.
+func TestASettingSaysWhichStageItChanges(t *testing.T) {
+	c := mustParse(t, metered+`workflows:
+  careful:
+    models: {scoper: gemini-standard}
+    effort: {reviewer: low, triager: medium}
+  standard: {escalation: {outOfBudget: careful}}
+  mine: {stages: [{role: scoper}, {role: implementer}]}
+loops:
+  careful: {models: {reviewer: {standard: gemini-standard}}}
+  default: {models: {triager: {standard: gemini-standard}}}
+`)
+	for name, want := range map[string]string{
+		WorkflowCareful: `
+description: description
+budget: budget
+stepUp: stepUp
+models.scoper: scoper model
+effort.reviewer: reviewer effort
+effort.triager: scoper effort
+stages: stages
+scoper.split.maxParts: scoper split
+scoper.gate.when: scoper gate
+tester.when: tester when
+implementer.checks: implementer checks
+implementer.search: implementer search
+implementer.stall: implementer stall
+implementer.judge: judge judge
+implementer.maxRounds: judge maxRounds
+reviewer.maxRounds: reviewer maxRounds
+loops.default.stallSteps: implementer stallSteps
+loops.careful.models.reviewer.standard: reviewer model standard`,
+		WorkflowStandard: `
+description: description
+budget: budget
+escalation.outOfBudget: escalation.outOfBudget
+escalation.notConverged: escalation.notConverged
+stages: stages
+implementer.checks: implementer checks
+implementer.search: implementer search
+implementer.stall: implementer stall
+implementer.judge: implementer judge
+reviewer.maxRounds: reviewer maxRounds
+loops.default.stallSteps: implementer stallSteps`,
+		"mine": `
+description: description
+budget: budget
+stepUp: stepUp
+stages: stages
+scoper.split.maxParts: scoper split
+scoper.gate.when: scoper gate
+implementer.checks: implementer checks
+implementer.search: implementer search
+implementer.stall: implementer stall
+implementer.judge: implementer judge
+loops.default.models.triager.standard: scoper model standard`,
+	} {
+		t.Run(name, func(t *testing.T) {
+			var got []string
+			for _, s := range c.WorkflowSettings(name) {
+				got = append(got, s.Key+": "+strings.Join(strings.Fields(s.Stage+" "+s.Name+" "+s.Tier), " "))
+			}
+			if want := strings.Split(strings.TrimSpace(want), "\n"); !slices.Equal(got, want) {
+				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
+			}
+		})
+	}
+}
+
+// The tier each stage's run gets, which names its model when nothing else does.
+func TestStageTier(t *testing.T) {
+	const own = `roles: {security-reviewer: {capability: read, brief: roles/security-reviewer.md}}
+workflows:
+  careful: {overrides: {scoper: {split: {maxParts: 1}}}}
+  mine: {budget: frontier, stages: [{role: scoper, split: {maxParts: 2}}, {role: tester}, {role: implementer}, {role: security-reviewer}, {role: reviewer}]}
+  small: {budget: light, stages: [{role: implementer}, {role: reviewer}]}
+`
+	for name, tc := range map[string]struct {
+		file, workflow string
+		want           map[string]string
+	}{
+		"the reviewer runs where the implementer did not": {"", WorkflowStandard, map[string]string{"implementer": "standard", "reviewer": "frontier"}},
+		"and so does a role of the platform's own": {own, "mine", map[string]string{
+			"scoper": "frontier", "tester": "frontier", "implementer": "frontier", "security-reviewer": "standard", "reviewer": "standard"}},
+		"a scoper that never splits runs at planTier": {own, WorkflowCareful, map[string]string{"scoper": "light", "implementer": "frontier"}},
+		"or at the one the factory sets":              {own + "scoper: {planTier: standard}\n", WorkflowCareful, map[string]string{"scoper": "standard"}},
+		"a planTier above the task's wins": {`scoper: {planTier: frontier}
+workflows: {mine: {stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer}]}}
+`, "mine", map[string]string{"scoper": "frontier", "implementer": "standard"}},
+		"a task never starts below standard": {own, "small", map[string]string{"implementer": "standard", "reviewer": "frontier"}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, metered+tc.file)
+			for role, want := range tc.want {
+				if got := c.StageTier(tc.workflow, role); got != want {
+					t.Errorf("%s runs at %q, want %q", role, got, want)
+				}
+			}
+		})
+	}
+}
+
 // The newest entry of shipped_releases.yaml is what this release ships. When it is not, --since would hide the
 // change: this says what to add.
 func TestTheNewestShippedEntryIsWhatIsShipped(t *testing.T) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run 'TestASettingSays|TestStageTier' -count=1
```

Expected: the build fails with `s.Stage undefined (type WorkflowSetting has no field or method Stage)` and `c.StageTier undefined (type *Config has no field or method StageTier)`.

- [ ] **Step 3: Say the stage, and its tier**

````diff
--- a/internal/factory/config/workflowsettings.go
+++ b/internal/factory/config/workflowsettings.go
@@ -19,6 +19,11 @@ import (
 type WorkflowSetting struct {
 	Key, Value string
 	Shipped    bool
+	// Stage is the role whose stage it changes, or "" for a setting of the whole workflow. An implementer's judge is a
+	// stage of its own. Name is what it changes there, in the same word for every workflow.
+	Stage, Name string
+	// Tier is the tier of the runs that a model named in loops is for, "" for any.
+	Tier string
 }
 
 // WorkflowNames are the workflows with a stage to run: the shipped ones, from the lightest, then the platform's own.
@@ -40,8 +45,21 @@ func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
 	based := !wrote || startsFromShipped(name, e)              // it starts from the shipped workflow
 	staged := based && replacedBy(c.written.loops, name) == "" // and has its stages
 	var out []WorkflowSetting
-	add := func(key, value string, shipped bool) {
-		out = append(out, WorkflowSetting{Key: key, Value: cmp.Or(value, "none"), Shipped: shipped})
+	put := func(s WorkflowSetting) {
+		s.Name, s.Value = cmp.Or(s.Name, s.Key), cmp.Or(s.Value, "none")
+		out = append(out, s)
+	}
+	add := func(key, value string, shipped bool) { put(WorkflowSetting{Key: key, Value: value, Shipped: shipped}) }
+	row, stages := c.RowFor(name, p), c.CompiledStagesForProfile(name, p)
+	var roles []string
+	for _, s := range stages {
+		roles = append(roles, s.Role)
+	}
+	changes := func(role string) string { // the stage that a key for role changes
+		if role == "triager" && slices.Contains(roles, "scoper") { // it runs as one
+			return "scoper"
+		}
+		return role
 	}
 
 	add("description", p.Description, based && e.Description == "")
@@ -53,23 +71,19 @@ func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
 		add("stepUp", p.StepUp, based && e.StepUp == "")
 	}
 	for _, role := range slices.Sorted(maps.Keys(p.Models)) {
-		add("models."+role, string(p.Models[role]), based && e.Models[role] == "")
+		put(WorkflowSetting{Stage: changes(role), Name: "model", Key: "models." + role, Value: string(p.Models[role]), Shipped: based && e.Models[role] == ""})
 	}
 	for _, role := range slices.Sorted(maps.Keys(p.Effort)) {
-		add("effort."+role, string(p.Effort[role]), based && e.Effort[role] == "")
+		put(WorkflowSetting{Stage: changes(role), Name: "effort", Key: "effort." + role, Value: string(p.Effort[role]), Shipped: based && e.Effort[role] == ""})
 	}
 
-	row, stages := c.RowFor(name, p), c.CompiledStagesForProfile(name, p)
 	loop := c.LoopFor(row)
-	var roles []string
-	for _, s := range stages {
-		roles = append(roles, s.Role)
-	}
 	add("stages", strings.Join(roles, ", "), staged)
 	for _, s := range stages {
-		o := e.Overrides[s.Role]
+		o, stage := e.Overrides[s.Role], s.Role
 		set := func(key string, value any, overridden bool) {
-			add(s.Role+"."+key, fmt.Sprint(value), staged && !overridden)
+			name, _, _ := strings.Cut(key, ".")
+			put(WorkflowSetting{Stage: stage, Name: name, Key: s.Role + "." + key, Value: fmt.Sprint(value), Shipped: staged && !overridden})
 		}
 		switch s.Role {
 		case "scoper":
@@ -88,6 +102,9 @@ func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
 			set("checks", on(s.Checks), o.Checks != nil)
 			set("search", s.Search, o.Search != nil)
 			set("stall", loop != nil, o.Stall != nil)
+			if s.Judge != "" {
+				stage = "judge"
+			}
 			set("judge", s.Judge, o.Judge != nil)
 			if s.Judge != "" {
 				set("maxRounds", loop.Continuations, o.MaxRounds != nil)
@@ -111,26 +128,51 @@ func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
 		if len(p.Stages) == 0 {
 			at = from(steps)
 		}
-		add("loops."+at+".stallSteps", fmt.Sprint(loop.StallSteps), !steps(c.written.loops[at]))
+		put(WorkflowSetting{Stage: "implementer", Name: "stallSteps", Key: "loops." + at + ".stallSteps",
+			Value: fmt.Sprint(loop.StallSteps), Shipped: !steps(c.written.loops[at])})
 	}
 	models := c.rowOf(row).Models
 	for _, role := range slices.Sorted(maps.Keys(models)) {
-		stage := role
-		if role == "triager" && slices.Contains(roles, "scoper") { // a scoper runs as one
-			stage = "scoper"
-		}
+		stage := changes(role)
 		if p.Models[role] != "" || p.Models[stage] != "" || !slices.Contains(roles, stage) { // the workflow's own model wins (ModelFor)
 			continue
 		}
 		for _, tier := range slices.Sorted(maps.Keys(models[role])) {
 			named := func(l Loop) bool { return l.Models[role][tier] != "" }
 			at := from(named)
-			add(fmt.Sprintf("loops.%s.models.%s.%s", at, role, tier), string(models[role][tier]), !named(c.written.loops[at]))
+			put(WorkflowSetting{Stage: stage, Name: "model", Tier: tier, Key: fmt.Sprintf("loops.%s.models.%s.%s", at, role, tier),
+				Value: string(models[role][tier]), Shipped: !named(c.written.loops[at])})
 		}
 	}
 	return out
 }
 
+// OtherTier is where a reviewer runs, on the budget tier the implementer did not (§3).
+func OtherTier(tier string) string {
+	if tier == "frontier" {
+		return "standard"
+	}
+	return "frontier"
+}
+
+// StageTier is the tier that role's run gets in workflow name, for a task with the workflow's own budget. Its model is
+// the run's when nothing names another.
+func (c *Config) StageTier(name, role string) string {
+	tier := c.TaskTier(nil, name, "standard")
+	switch {
+	case role == "scoper":
+		// One that may split plans every part too: it runs at the higher of the task's tier and planTier.
+		splits := slices.ContainsFunc(c.CompiledStages(name), func(s StageDef) bool { return s.Role == role && s.Split != nil })
+		plan := c.Scoper.PlanTierOr()
+		if !splits || c.Scoper.PlanTier != "" && slices.Index(tiers(), plan) > slices.Index(tiers(), tier) {
+			return plan
+		}
+	case role == "reviewer" || c.IsCustomReadRole(role):
+		return OtherTier(tier)
+	}
+	return tier
+}
+
 //go:embed shipped_releases.yaml
 var shippedReleasesYAML []byte
 
--- a/internal/factory/reconciler/team.go
+++ b/internal/factory/reconciler/team.go
@@ -92,14 +92,6 @@ func (r *Reconciler) nextVerifier(cfg *config.Config, t *v1alpha1.Task, after st
 	return ""
 }
 
-// otherTier is the reviewer's rule (§3): run where the implementer did not.
-func otherTier(tier string) string {
-	if tier == "frontier" {
-		return "standard"
-	}
-	return "frontier"
-}
-
 // verifierSpec: a read-only role starts from the task's branch with the pull request as its task (R25);
 // startVerifier adds a reviewer's brief (HR4), which needs the room. A custom role declared under
 // cfg.Roles runs with its capability profile's run role (reviewer for read: read-only token) and
@@ -121,7 +113,7 @@ func (r *Reconciler) verifierSpec(cfg *config.Config, t *v1alpha1.Task, role str
 	s.MaxMicroUSD = runCapMicroUSD(t, runRole)
 	r.withChecks(cfg, &s, t)
 	if runRole == "reviewer" { // "on a different tier from the implementer where possible" (§3); R47
-		s.Tier = otherTier(t.Spec.Budget.Tier)
+		s.Tier = config.OtherTier(t.Spec.Budget.Tier)
 		s.Model = cfg.Tiers[s.Tier].Model
 		if !isCustom {
 			if m := cfg.Templates[t.Spec.Template].ReviewerModel; m != "" {
@@ -169,7 +161,7 @@ func (r *Reconciler) startReviewOnly(ctx context.Context, cfg *config.Config, t
 	s.MaxTokens = runCapTokens(cfg, t, "reviewer")
 	s.MaxMicroUSD = runCapMicroUSD(t, "reviewer")
 	r.withChecks(cfg, &s, t)
-	s.Tier = otherTier(t.Spec.Budget.Tier)
+	s.Tier = config.OtherTier(t.Spec.Budget.Tier)
 	if tierCfg, ok := cfg.Tiers[s.Tier]; ok && tierCfg.Model != "" {
 		s.Model = tierCfg.Model
 	}
````

- [ ] **Step 4: See them pass, with the older tests of the same list**

```bash
go test ./internal/factory/config -run 'TestASettingSays|TestStageTier|TestWorkflowSettings|TestChanges|TestWhatThis|TestTheNewest|TestShippedChanges' -count=1
go vet ./internal/factory/reconciler
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/config internal/factory/reconciler/team.go
git commit -m "feat(factory): a workflow's setting says which stage it changes"
```

## Task 2: The factory serves every workflow

**Files:**
- Create: `internal/factory/catalogue/offer/workflows.go`, `internal/factory/catalogue/workflows.go`, `internal/factory/api/workflows.go`
- Modify: `internal/factory/api/catalogue.go`, `internal/factory/api/server.go`, `internal/factory/api/skills.go` (a comment), `internal/factory/catalogue/catalogue.go` and `internal/factory/catalogue/offer/offer.go` (their package comments), `website/content/docs/reference/api.md`
- Test: `internal/factory/catalogue/workflows_test.go`, `internal/factory/catalogue/testdata/workflows.yaml`, `internal/factory/reconciler/workflowspage_test.go`, `internal/factory/api/workflows_test.go` (all new), `internal/factory/api/catalogue_test.go` (a comment)

**Interfaces:**
- Consumes: task 1's `WorkflowSetting.Stage`, `Name`, `Tier` and `(*Config).StageTier`; `offer.Stage` and `offer.Escalation`; `catalogue`'s `profileOf(cfg, rc, name, p)`; `(c *Config) ModelFor(workflow, dataClass, role, tier string) string` and `(c *Config) EffortFor(workflow, role string) string`
- Produces:
  - `offer.Workflow{Name, Description string; CeilingUSD float64; StepUp string; StepUpCeilingUSD float64; Escalation *Escalation; Stages []WorkflowStage; DefaultIn []string; From map[string]string}`
  - `offer.WorkflowStage{Stage; Tier, PrivateModel string; Checks bool; StallSteps int32; From map[string]string}`. `Model` and `Effort` are always what a public task's runs get
  - `offer.FromYours`, `FromShipped`, `FromBudget`, `FromAgent`: `"yours"`, `"shipped"`, `"budget"`, `"agent"`
  - `catalogue.Workflows(cfg *config.Config, readable []string) []Workflow`; `catalogue.Workflow` and `catalogue.WorkflowStage` are the same types
  - `GET /v1/workflows`, which answers `{"workflows": [...]}`
  - `(s *Server) readableRepositories(w http.ResponseWriter, r *http.Request, cfg *config.Config) (out []string, ok bool, err error)`, taken out of the handler of `GET /v1/catalogue`

- [ ] **Step 1: Write the failing tests**

The test in `internal/factory/reconciler` starts each stage as a task does, on public and on private code, and compares what the run gets with the page's answer. So the page cannot drift from what runs.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/workflows_test.go
@@ -0,0 +1,80 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"encoding/json"
+	"net/http"
+	"os"
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// Anyone who reads one of the factory's repositories reads its workflows, and only the repositories they read are
+// named as running one. The broker reads them all, for a person signed in to it alone (D33).
+func TestWorkflowsRoute(t *testing.T) {
+	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	s := catalogueServer(false)
+	s.Cfg = cfg
+	auth := s.Auth.(byToken)
+	auth["flaky"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:9", Sub: "9"}
+	s.Access = routineReadWriteAccess{
+		reads:  map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true, "human:8|acme/fenced": true},
+		errFor: map[string]bool{"human:9": true},
+	}
+	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "acme/fenced"})
+	s.Owned = func(repo string) bool { return repo != "acme/fenced" }
+
+	for name, tc := range map[string]struct {
+		token  string
+		code   int
+		reason string
+		want   []string // the repositories named as running standard by default
+	}{
+		"a reader of two repositories":             {"human", http.StatusOK, "", []string{"acme/docs", "acme/web"}},
+		"a reader of one":                          {"nonmaint", http.StatusOK, "", []string{"acme/web"}},
+		"a reader of another factory's alone":      {"reader", http.StatusNotFound, "not_found", nil},
+		"GitHub does not say what they read":       {"flaky", http.StatusServiceUnavailable, reasonLinkUnverified, nil},
+		"nobody":                                   {"", http.StatusUnauthorized, "unauthenticated", nil},
+		"another program":                          {"machine", http.StatusForbidden, "human_only", nil},
+		"the broker, for a person signed in to it": {"system-with-sub", http.StatusOK, "", []string{"acme/docs", "acme/web"}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			w := getAs(s.Handler(), tc.token, "/v1/workflows")
+			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.reason) {
+				t.Fatalf("%d %s, want %d %s", w.Code, w.Body, tc.code, tc.reason)
+			}
+			if tc.code != http.StatusOK {
+				return
+			}
+			var out struct {
+				Workflows []catalogue.Workflow `json:"workflows"`
+			}
+			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
+				t.Fatal(err)
+			}
+			if len(out.Workflows) != 4 || !slices.Equal(out.Workflows[1].DefaultIn, tc.want) {
+				t.Fatalf("workflows %+v", out.Workflows)
+			}
+			if got := strings.Contains(w.Body.String(), "acme/api"); got != (tc.token == "system-with-sub") {
+				t.Fatalf("acme/api, which no person here reads, is named: %v", got)
+			}
+			if got := w.Header().Get("Cache-Control"); got != "no-store" {
+				t.Fatalf("Cache-Control = %q", got)
+			}
+		})
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/catalogue/testdata/workflows.yaml
@@ -0,0 +1,74 @@
+# SPDX-License-Identifier: Apache-2.0
+# A platform that changes a setting of each kind the Workflows page shows. TestWorkflows reads it, and so does the
+# reconciler's TestTheWorkflowsPageSaysWhatRuns, against what a task's runs get.
+workflows:
+  standard:
+    models: {reviewer: gemini-standard}
+    effort: {reviewer: medium}
+  careful:
+    description: Planned first, on a smaller budget.
+    budget: standard
+    models: {scoper: gemini-standard}
+    effort: {triager: low}
+    overrides: {implementer: {judge: mistral-light}, reviewer: {maxRounds: 3}}
+  thorough:
+    description: Tests first, then two reviews.
+    budget: frontier
+    stages:
+      - {role: tester, when: repository.testFirst}
+      - {role: implementer, checks: false}
+      - {role: security-reviewer, maxRounds: 1}
+      - {role: reviewer, maxRounds: 2}
+loops:
+  default: {models: {implementer: {frontier: kimi-frontier}}}
+roles:
+  security-reviewer: {capability: read, model: gemini-standard, effort: medium, brief: roles/security-reviewer.md}
+
+factory: acme
+factoryLogin: acme-factory[bot]
+agentsLogin: acme-agents[bot]
+roomsURL: https://rooms.acme.example
+broker: {url: "https://broker.maku.svc.cluster.local:8443", caFile: /etc/broker/ca.crt, tokenFile: /var/run/secrets/rooms/token}
+github: {appIDFile: /etc/github/app_id, privateKeyFile: /etc/github/private_key, mergerAppIDFile: /etc/merger/app_id, mergerKeyFile: /etc/merger/private_key}
+poll: {issues: 60s, tasks: 30s, meter: 30s}
+defaults: {dataClass: public, predictedClass: review}
+caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5}
+budgets: {factoryDailyUSD: 40, humanDailyUSD: 10}
+runs: {gatewayIdentity: true}
+tiers:
+  light: {model: tier-light, runTokens: 300000, taskTokens: 600000, runMinutes: 20}
+  standard: {model: agent-default, runTokens: 1500000, taskTokens: 3000000, runMinutes: 45}
+  frontier: {model: tier-frontier, runTokens: 4000000, taskTokens: 8000000, runMinutes: 90}
+api:
+  listen: ":8443"
+  humanIssuer: https://auth.acme.example
+  humanJWKS: https://auth.acme.example/keys
+  clientIDFiles: [/etc/oidc/client-id]
+meter:
+  url: http://metrics.acme.example
+  query: up
+  logsURL: http://logs.acme.example
+  throttleQuery: up
+  prices:
+    tier-light: {input: 0.10, cacheRead: 0.01, output: 0.40}
+    agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40}
+    tier-frontier: {input: 5.00, cacheRead: 0.50, output: 25.00}
+    gemini-standard: {input: 1.50, cacheRead: 0.15, output: 7.50}
+    mistral-light: {input: 0.15, cacheRead: 0.015, output: 0.60}
+    kimi-frontier: {input: 3.00, cacheRead: 0.30, output: 15.00}
+repositories:
+  - name: acme/api
+    maintainers: [ana]
+    triggerLabel: factory/ready
+    workflow: {default: careful, testFirst: true}
+    merge: &merge
+      requiredChecks: [test, secrets]
+      verifyChecks: [test, secrets]
+      leakScanCheck: secrets
+      contractCheck: contract
+      mergerLogin: acme-merger[bot]
+      verifyFor: 30m
+      revertWindow: 168h
+      breaker: {window: 10, maxReverts: 1}
+  - {name: acme/web, maintainers: [ana], triggerLabel: factory/ready, merge: *merge}
+  - {name: acme/docs, maintainers: [ana], triggerLabel: factory/ready, workflow: {default: standard}, merge: *merge}
new file mode 100644
--- /dev/null
+++ b/internal/factory/catalogue/workflows_test.go
@@ -0,0 +1,125 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package catalogue
+
+import (
+	"bytes"
+	"encoding/json"
+	"os"
+	"slices"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// acme is testdata/workflows.yaml, a platform that changes a setting of each kind.
+func acme(t *testing.T) *config.Config {
+	t.Helper()
+	raw, err := os.ReadFile("testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	return cfg
+}
+
+// The Workflows page: every workflow with what each stage runs on, what it does, and where each setting comes from.
+func TestWorkflows(t *testing.T) {
+	got := Workflows(acme(t), []string{"acme/docs", "acme/web"})
+	var names []string
+	for _, w := range got {
+		names = append(names, w.Name)
+	}
+	if want := []string{"quick", "standard", "careful", "thorough"}; !slices.Equal(names, want) {
+		t.Fatalf("workflows %v, want %v", names, want)
+	}
+	for i, want := range []string{
+		`{"name":"quick","description":"One implementer. For changes a check can verify.","ceilingUSD":5.1,"stepUp":"standard","stepUpCeilingUSD":5.1,
+		"stages":[
+			{"role":"implementer","model":"agent-default","effort":"high","tier":"standard","checks":true,"stallSteps":80,
+			"from":{"checks":"shipped","effort":"agent","judge":"shipped","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}}],
+		"from":{"budget":"shipped","description":"shipped","stages":"shipped","stepUp":"shipped"}}`,
+		`{"name":"standard","description":"An implementer and a reviewer. The default.","ceilingUSD":5.1,"stepUp":"careful","stepUpCeilingUSD":5.1,
+		"stages":[
+			{"role":"implementer","model":"agent-default","effort":"high","tier":"standard","checks":true,"stallSteps":80,
+			"from":{"checks":"shipped","effort":"agent","judge":"shipped","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}},
+			{"role":"reviewer","model":"gemini-standard","effort":"medium","rounds":2,"tier":"frontier","privateModel":"tier-frontier",
+			"from":{"effort":"yours","maxRounds":"shipped","model":"yours"}}],
+		"defaultIn":["acme/docs","acme/web"],
+		"from":{"budget":"shipped","description":"shipped","stages":"shipped","stepUp":"shipped"}}`,
+		`{"name":"careful","description":"Planned first, on a smaller budget.","ceilingUSD":5.1,
+		"stages":[
+			{"role":"scoper","model":"gemini-standard","effort":"low","maxParts":4,"tier":"standard","privateModel":"agent-default",
+			"from":{"effort":"yours","model":"yours","split":"shipped"}},
+			{"role":"tester","when":"repository.testFirst","model":"agent-default","effort":"high","tier":"standard",
+			"from":{"effort":"agent","model":"budget","when":"shipped"}},
+			{"role":"implementer","model":"agent-default","effort":"high","search":true,"tier":"standard","checks":true,"stallSteps":80,
+			"from":{"checks":"shipped","effort":"agent","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}},
+			{"role":"judge","model":"mistral-light","rounds":2,"privateModel":"tier-light",
+			"from":{"judge":"yours","maxRounds":"shipped"}},
+			{"role":"reviewer","model":"tier-frontier","effort":"high","rounds":3,"tier":"frontier",
+			"from":{"effort":"agent","maxRounds":"yours","model":"budget"}}],
+		"from":{"budget":"yours","description":"yours","stages":"shipped","stepUp":"shipped"}}`,
+		`{"name":"thorough","description":"Tests first, then two reviews.","ceilingUSD":13.6,
+		"stages":[
+			{"role":"tester","when":"repository.testFirst","model":"tier-frontier","effort":"high","tier":"frontier",
+			"from":{"effort":"agent","model":"budget","when":"yours"}},
+			{"role":"implementer","model":"kimi-frontier","effort":"high","tier":"frontier","privateModel":"tier-frontier",
+			"from":{"checks":"yours","effort":"agent","judge":"yours","model":"yours","search":"yours","stall":"yours"}},
+			{"role":"security-reviewer","model":"gemini-standard","effort":"medium","rounds":1,"tier":"standard","privateModel":"agent-default",
+			"from":{"effort":"yours","maxRounds":"yours","model":"yours"}},
+			{"role":"reviewer","model":"agent-default","effort":"high","rounds":2,"tier":"standard",
+			"from":{"effort":"agent","maxRounds":"yours","model":"budget"}}],
+		"from":{"budget":"yours","description":"yours","stages":"yours","stepUp":"yours"}}`,
+	} {
+		t.Run(names[i], func(t *testing.T) {
+			raw, err := json.Marshal(got[i])
+			if err != nil {
+				t.Fatal(err)
+			}
+			var compact bytes.Buffer
+			if err := json.Compact(&compact, []byte(want)); err != nil {
+				t.Fatal(err)
+			}
+			if string(raw) != compact.String() {
+				t.Fatalf("got\n%s\nwant\n%s", raw, compact.String())
+			}
+		})
+	}
+}
+
+// What the workflow leaves to another setting: a role of the platform's own, a template, and triage.
+func TestAStageTakesWhatItsWorkflowLeavesOut(t *testing.T) {
+	stage := func(cfg *config.Config, workflow, role string) (string, string) {
+		for _, w := range Workflows(cfg, nil) {
+			for _, s := range w.Stages {
+				if w.Name == workflow && s.Role == role {
+					return s.Model + " " + s.From["model"], s.Effort + " " + s.From["effort"]
+				}
+			}
+		}
+		return "", ""
+	}
+	cfg := acme(t)
+	cfg.Roles["security-reviewer"] = config.RoleDef{Capability: config.CapabilityRead}
+	cfg.HarnessProfiles["thorough"] = config.HarnessProfile{Budget: "frontier", Stages: cfg.HarnessProfiles["thorough"].Stages,
+		Effort: map[string]config.Effort{"reviewer": "low"}, Models: map[string]config.ModelAlias{"reviewer": "tier-light"}}
+	// It runs with a reviewer's token: a reviewer's effort is its own too, and a reviewer's model is not.
+	if model, effort := stage(cfg, "thorough", "security-reviewer"); model != "agent-default budget" || effort != "low yours" {
+		t.Fatalf("a role that names neither runs %s, %s", model, effort)
+	}
+
+	cfg = acme(t)
+	cfg.Templates["pair"] = config.Template{Roles: []string{"implementer", "reviewer"}, ReviewerModel: "tier-standard"}
+	if model, _ := stage(cfg, "careful", "reviewer"); model != "tier-standard yours" {
+		t.Fatalf("a template's reviewerModel: %s", model)
+	}
+
+	cfg.HarnessProfiles["standard"], cfg.Loops = config.HarnessProfile{Description: "Triage chooses."}, nil
+	if w := Workflows(cfg, nil)[1]; w.Name != "standard" || len(w.Stages) != 0 {
+		t.Fatalf("triage chooses its stages: %+v", w)
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/workflowspage_test.go
@@ -0,0 +1,76 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"cmp"
+	"os"
+	"testing"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/runs"
+	"github.com/Smana/maku/internal/factory/triage"
+)
+
+// The Workflows page says what a task's runs get. Each stage is started here as a task starts it, and held to that.
+func TestTheWorkflowsPageSaysWhatRuns(t *testing.T) {
+	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	for _, w := range catalogue.Workflows(cfg, nil) {
+		for _, dataClass := range []string{"public", "internal"} {
+			t.Run(w.Name+" on "+dataClass+" code", func(t *testing.T) {
+				cfg.Repositories[0].Workflow.Default = w.Name
+				tk := issueTask("3buqdlot", 7, "Fix the dead link.\n\nAcceptance: the link check passes.")
+				tk.Spec.Repository, tk.Spec.DataClass = "acme/api", dataClass
+				g := newRig(t, tk)
+				g.r.Cfg, g.r.Triage = cfg, triage.Static{}
+				tk = g.reconcile(t, "3buqdlot", 1)
+				if tk.Status.Phase != v1alpha1.PhaseTriaged || tk.Spec.Budget.TaskMicroUSD != config.MicroUSD(w.CeilingUSD) {
+					t.Fatalf("%s %s, a ceiling of %d: want $%.2f", tk.Status.Phase, tk.Status.Reason, tk.Spec.Budget.TaskMicroUSD, w.CeilingUSD)
+				}
+				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 9, URL: "https://github.com/acme/api/pull/9"}
+				for _, st := range w.Stages {
+					want := st.Model
+					if dataClass == "internal" {
+						want = cmp.Or(st.PrivateModel, st.Model)
+					}
+					var s runs.Spec
+					switch st.Role {
+					case "judge":
+						if l := tk.Spec.Loop; l == nil || l.JudgeModel != want || l.Continuations != st.Rounds {
+							t.Errorf("the judge: %+v, want %s and %d rounds", l, want, st.Rounds)
+						}
+						continue
+					case "scoper":
+						s = g.r.scoperSpec(cfg, tk, "x")
+					case "tester":
+						s = g.r.testerSpec(cfg, tk, "x")
+					case "implementer":
+						s = g.r.implementerSpec(cfg, tk, "x")
+					default:
+						s = g.r.verifierSpec(cfg, tk, st.Role)
+					}
+					if err := g.r.startRun(t.Context(), cfg, tk, s, "test"); err != nil {
+						t.Fatal(err)
+					}
+					got := g.runs.specs[rid(len(tk.Status.Runs)-1)]
+					if got.Model != want || cmp.Or(got.Effort, "high") != st.Effort || got.Tier != st.Tier || got.Search != st.Search {
+						t.Errorf("the %s runs %s at %s effort on the %s tier, search %t; the page says %s, %s, %s, %t",
+							st.Role, got.Model, got.Effort, got.Tier, got.Search, want, st.Effort, st.Tier, st.Search)
+					}
+					if l := got.Loop; st.Role == "implementer" && (l == nil) != (st.StallSteps == 0) || l != nil && l.StallSteps != st.StallSteps {
+						t.Errorf("the implementer's loop %+v, and the page says %d steps", l, st.StallSteps)
+					}
+				}
+			})
+		}
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/catalogue ./internal/factory/reconciler -run 'TestWorkflows|TestAStageTakes|TestTheWorkflowsPage' -count=1
```

```bash
go test ./internal/factory/api -run TestWorkflowsRoute -count=1
```

Expected: none of the three packages builds. They say `undefined: Workflows`, `undefined: catalogue.Workflows` and `undefined: catalogue.Workflow`.

- [ ] **Step 3: Write the answer's shape and its builder**

````diff
--- a/internal/factory/catalogue/catalogue.go
+++ b/internal/factory/catalogue/catalogue.go
@@ -2,7 +2,8 @@
 
 // Package catalogue is what a repository offers at intake, built from the accepted config snapshot:
 // its classes and how each merges, and the workflows any task may run, with the roles each runs and
-// the repository's default. It never reads GitHub.
+// the repository's default. Workflows is every workflow with each setting's origin, whatever the
+// repository, for the Workflows page. It never reads GitHub.
 // Its shape, the types and Outcome, lives in catalogue/offer and is re-exported here.
 package catalogue
 
--- a/internal/factory/catalogue/offer/offer.go
+++ b/internal/factory/catalogue/offer/offer.go
@@ -1,9 +1,10 @@
 // SPDX-License-Identifier: Apache-2.0
 
 // Package offer is the catalogue's shape: what a repository offers at intake, as the factory serves
-// it and every reader decodes it, and the merge outcome a class's mode gives. catalogue builds it
-// from the factory config and re-exports every name here; readers such as intake and roomview
-// import this leaf so they pull in no factory config, and with it no Kubernetes package.
+// it and every reader decodes it, the workflows as their page shows them, and the merge outcome a
+// class's mode gives. catalogue builds it from the factory config and re-exports every name here;
+// readers such as intake and roomview import this leaf so they pull in no factory config, and with
+// it no Kubernetes package.
 package offer
 
 import (
new file mode 100644
--- /dev/null
+++ b/internal/factory/catalogue/offer/workflows.go
@@ -0,0 +1,44 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package offer
+
+// Where a setting of a workflow comes from, in a From.
+const (
+	FromYours   = "yours"   // the platform's own config
+	FromShipped = "shipped" // Maku
+	FromBudget  = "budget"  // nothing names a model: it is the one of the run's tier
+	FromAgent   = "agent"   // nothing sets an effort: it is the coding agent's own
+)
+
+// Workflow is one of the factory's workflows, as the Workflows page shows it to one person.
+type Workflow struct {
+	Name        string `json:"name"`
+	Description string `json:"description,omitempty"`
+	// CeilingUSD, StepUp, StepUpCeilingUSD and Escalation are a Profile's, before a repository's own say in them.
+	CeilingUSD       float64     `json:"ceilingUSD"`
+	StepUp           string      `json:"stepUp,omitempty"`
+	StepUpCeilingUSD float64     `json:"stepUpCeilingUSD,omitempty"`
+	Escalation       *Escalation `json:"escalation,omitempty"`
+	// Stages are in run order, an implementer's judge as one of its own; none when triage chooses them for each task.
+	Stages []WorkflowStage `json:"stages,omitempty"`
+	// DefaultIn are the repositories that run it when nothing names another, of those the person can read.
+	DefaultIn []string `json:"defaultIn,omitempty"`
+	// From is where each setting of the whole workflow comes from, by its name in the config; stages is their list.
+	From map[string]string `json:"from"`
+}
+
+// WorkflowStage is a stage with what its runs get in a public task at the workflow's own budget: Model and Effort are
+// always the ones they run on.
+type WorkflowStage struct {
+	Stage
+	// Tier is the budget tier of its runs; none for a judge, which is no run.
+	Tier string `json:"tier,omitempty"`
+	// PrivateModel is what private code runs on instead, which no provider's model may read.
+	PrivateModel string `json:"privateModel,omitempty"`
+	// Checks is whether the harness runs the checks a repository declares after the implementer. StallSteps ends its
+	// run after that many steps without a commit; 0 is never.
+	Checks     bool  `json:"checks,omitempty"`
+	StallSteps int32 `json:"stallSteps,omitempty"`
+	// From is where each of its settings comes from, by its name in the config.
+	From map[string]string `json:"from"`
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/catalogue/workflows.go
@@ -0,0 +1,142 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package catalogue
+
+import (
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// Workflow is one of the factory's workflows, as the Workflows page shows it.
+type Workflow = offer.Workflow
+
+// WorkflowStage is a stage of a Workflow, with where each setting comes from.
+type WorkflowStage = offer.WorkflowStage
+
+// Workflows are the factory's workflows, from the lightest, then the platform's own by name, as a person who reads the
+// readable repositories sees them: no other one is named.
+func Workflows(cfg *config.Config, readable []string) []Workflow {
+	out := []Workflow{}
+	for _, name := range cfg.WorkflowNames() {
+		p, ok := cfg.Workflow(name)
+		if !ok {
+			continue
+		}
+		settings := cfg.WorkflowSettings(name)
+		o := profileOf(cfg, nil, name, p) // for no repository: the workflow as it is written
+		w := Workflow{Name: name, Description: o.Description, CeilingUSD: o.CeilingUSD, StepUp: o.StepUp,
+			StepUpCeilingUSD: o.StepUpCeilingUSD, Escalation: o.Escalation, From: origins(settings, "", "")}
+		if o.Offered { // else triage chooses them
+			for _, s := range cfg.CompiledStages(name) {
+				w.Stages = append(w.Stages, stageOf(cfg, name, o.Template, s, settings))
+				if s.Judge != "" {
+					w.Stages = append(w.Stages, judgeOf(cfg, name, p, settings))
+				}
+			}
+		}
+		for _, repo := range readable {
+			if rc := cfg.RepositoryFor(repo); rc != nil && rc.DefaultWorkflow() == name {
+				w.DefaultIn = append(w.DefaultIn, rc.Name)
+			}
+		}
+		out = append(out, w)
+	}
+	return out
+}
+
+// origins is where each setting of stage comes from, for its runs at tier; stage "" is the workflow itself.
+func origins(settings []config.WorkflowSetting, stage, tier string) map[string]string {
+	out := map[string]string{}
+	for _, s := range settings {
+		switch _, set := out[s.Name]; {
+		case s.Stage != stage, s.Tier != "" && s.Tier != tier:
+		case set: // the first one wins, as for a run
+		case s.Name == "gate": // it changes nothing: the repository's planGate decides
+		case s.Shipped:
+			out[s.Name] = offer.FromShipped
+		default:
+			out[s.Name] = offer.FromYours
+		}
+	}
+	return out
+}
+
+// stageOf is stage s of workflow name, whose template is template, with what its runs get.
+func stageOf(cfg *config.Config, name, template string, s config.StageDef, settings []config.WorkflowSetting) WorkflowStage {
+	st := WorkflowStage{Stage: Stage{Role: s.Role, When: s.When, Search: s.Search, Rounds: s.MaxRounds}, Tier: cfg.StageTier(name, s.Role)}
+	st.From = origins(settings, s.Role, st.Tier)
+	if s.Split != nil {
+		st.MaxParts = s.Split.MaxParts
+	}
+	if s.Role == "implementer" {
+		p, _ := cfg.Workflow(name)
+		st.Rounds, st.Checks = 0, p.EffectiveChecks() // its judge has the rounds
+		if loop := cfg.LoopFor(cfg.RowFor(name, p)); loop != nil {
+			st.StallSteps = loop.StallSteps
+		}
+	}
+
+	model, from := modelOf(cfg, name, template, s.Role, st.Tier, "public")
+	if private, _ := modelOf(cfg, name, template, s.Role, st.Tier, "internal"); private != model {
+		st.PrivateModel = private
+	}
+	st.Model = model
+	if from != "" {
+		st.From["model"] = from
+	}
+	st.Effort, from = effortOf(cfg, name, s.Role, settings)
+	if from != "" {
+		st.From["effort"] = from
+	}
+	return st
+}
+
+// judgeOf is the judge of workflow p, called name: it reads the implementer's evidence within its run, before anyone
+// reviews the work.
+func judgeOf(cfg *config.Config, name string, p config.HarnessProfile, settings []config.WorkflowSetting) WorkflowStage {
+	loop := cfg.LoopFor(cfg.RowFor(name, p))
+	st := WorkflowStage{Stage: Stage{Role: "judge", Model: loop.JudgeModel, Rounds: loop.Continuations}, From: origins(settings, "judge", "")}
+	if config.PublicOnly(loop.JudgeModel) {
+		st.PrivateModel = config.DefaultJudge
+	}
+	return st
+}
+
+// modelOf is the model of role's runs in workflow name, at tier, on code of dataClass, as the reconciler gives it to
+// them. from is where it comes from, or "" for a setting of the stage's own, whose origin From has.
+func modelOf(cfg *config.Config, name, template, role, tier, dataClass string) (model, from string) {
+	model = cfg.ModelFor(name, dataClass, role, tier)
+	if model == "" && role == "scoper" { // it runs as a triager
+		model = cfg.ModelFor(name, dataClass, "triager", tier)
+	}
+	if model != "" {
+		return model, ""
+	}
+	if own := cfg.Roles[role].Model; own != "" && (dataClass == "public" || !config.PublicOnly(own)) {
+		return own, offer.FromYours
+	}
+	if m := cfg.Templates[template].ReviewerModel; m != "" && role == "reviewer" {
+		return m, offer.FromYours
+	}
+	return cfg.Tiers[tier].Model, offer.FromBudget
+}
+
+// effortOf is the effort of role's runs in workflow name, and where it comes from, as for modelOf.
+func effortOf(cfg *config.Config, name, role string, settings []config.WorkflowSetting) (effort, from string) {
+	if effort = cfg.EffortFor(name, role); effort != "" {
+		return effort, ""
+	}
+	if effort = cfg.Roles[role].Effort; effort != "" {
+		return effort, offer.FromYours
+	}
+	switch {
+	case role == "scoper": // it runs as a triager
+		effort = cfg.EffortFor(name, "triager")
+	case cfg.IsCustomReadRole(role): // and a role of the platform's own as a reviewer
+		effort, from = cfg.EffortFor(name, "reviewer"), origins(settings, "reviewer", "")["effort"]
+	}
+	if effort == "" {
+		return "high", offer.FromAgent
+	}
+	return effort, from
+}
````

- [ ] **Step 4: Serve it**

The list of repositories a caller reads was inside one handler. It moves to `readableRepositories`, and both routes use it.

````diff
--- a/internal/factory/api/catalogue.go
+++ b/internal/factory/api/catalogue.go
@@ -23,21 +23,32 @@ const catalogueListRoute = "GET /v1/catalogue"
 // catalogueRoute is the catalogue's path: GET /v1/catalogue/{owner}/{name}.
 const catalogueRoute = "GET /v1/catalogue/{owner}/{name}"
 
-// catalogueRepositories is GET /v1/catalogue: the names of the repositories this factory serves
-// (public ones and private ones whose acknowledgement is set, sorted, WF12), for a caller with the
+// catalogueRepositories is GET /v1/catalogue: the names of the repositories this factory serves that
+// the caller reads.
+func (s *Server) catalogueRepositories(w http.ResponseWriter, r *http.Request) {
+	out, ok, _ := s.readableRepositories(w, r, s.Cfg.Current())
+	if !ok {
+		return
+	}
+	w.Header().Set("Cache-Control", "no-store")
+	reply(w, http.StatusOK, map[string][]string{"repositories": out})
+}
+
+// readableRepositories are the names of the repositories this factory serves (public ones and
+// private ones whose acknowledgement is set, sorted, WF12), for a caller with the
 // member role or a declared sponsored principal narrowed to its own repositories. The broker's own
 // system token (D33, for a local-mode human) reads every one this factory owns: it has no human to
-// check on GitHub, and has already checked the human's standing itself.
-func (s *Server) catalogueRepositories(w http.ResponseWriter, r *http.Request) {
-	cfg := s.Cfg.Current()
+// check on GitHub, and has already checked the human's standing itself. It writes the refusal of any
+// other caller, and ok is false. err is a check GitHub did not answer: its repository is left out.
+func (s *Server) readableRepositories(w http.ResponseWriter, r *http.Request, cfg *config.Config) (out []string, ok bool, err error) {
 	p, err := s.Auth.Authenticate(r)
 	switch {
 	case errors.Is(err, authn.ErrForbidden):
 		refuse(w, http.StatusForbidden, "not_permitted")
-		return
+		return nil, false, nil
 	case err != nil:
 		refuse(w, http.StatusUnauthorized, "unauthenticated")
-		return
+		return nil, false, nil
 	}
 	var sp *config.Sponsored
 	broker := false
@@ -46,16 +57,16 @@ func (s *Server) catalogueRepositories(w http.ResponseWriter, r *http.Request) {
 		broker = true
 	case p.Internal:
 		refuse(w, http.StatusForbidden, "human_only")
-		return
+		return nil, false, nil
 	case p.Sponsored:
 		sp = cfg.SponsoredBy(p.ID)
 		if sp == nil {
 			refuse(w, http.StatusForbidden, "human_only")
-			return
+			return nil, false, nil
 		}
 	case p.Kind != envelope.ActorHuman || p.Sub == "":
 		refuse(w, http.StatusForbidden, "human_only")
-		return
+		return nil, false, nil
 	}
 	served := catalogue.Repositories(cfg)
 	keep := make([]bool, len(served))
@@ -79,21 +90,19 @@ func (s *Server) catalogueRepositories(w http.ResponseWriter, r *http.Request) {
 			continue
 		}
 		g.Go(func() error {
-			if can, err := s.reads(r.Context(), p, name); err == nil && can {
-				keep[i] = true
-			}
-			return nil
+			can, err := s.reads(r.Context(), p, name)
+			keep[i] = err == nil && can
+			return err
 		})
 	}
-	_ = g.Wait()
-	out := make([]string, 0, len(served))
+	err = g.Wait()
+	out = make([]string, 0, len(served))
 	for i, name := range served {
 		if keep[i] {
 			out = append(out, name)
 		}
 	}
-	w.Header().Set("Cache-Control", "no-store")
-	reply(w, http.StatusOK, map[string][]string{"repositories": out})
+	return out, true, err
 }
 
 // catalogue is GET /v1/catalogue/{owner}/{name}[?onBehalfOf=slack:<team>/<user>]: what the
--- a/internal/factory/api/catalogue_test.go
+++ b/internal/factory/api/catalogue_test.go
@@ -225,7 +225,8 @@ func TestTheCatalogueSaysWhoStarts(t *testing.T) {
 // D33, extended: the broker lists the served repositories with its own system token for a
 // local-mode human. It sees every repository this factory serves and owns, without the per-human
 // GitHub read check (the broker has none to make for a local human), and never an unacknowledged
-// private one. Only system:broker is admitted, and only on this route and the skills routes.
+// private one. Only system:broker is admitted, and only on this route, the workflows and the skills
+// routes.
 func TestCatalogueRepositoriesAdmitTheBroker(t *testing.T) {
 	s := catalogueServer(true) // promotion on: the unrelated policy route is mounted
 	s.PrivateRefused = func(repo string) bool { return strings.EqualFold(repo, "Smana/unacked") }
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -308,6 +308,8 @@ func (s *Server) Handler() http.Handler {
 	mux.HandleFunc(skillSourcesRoute, s.listTrustedSkillSources)
 	// WR5: per-stage cost and effect report.
 	mux.HandleFunc(stagesRoute, s.stagesReport)
+	// WP1: what every workflow runs, for the Workflows page.
+	mux.HandleFunc(workflowsRoute, s.workflows)
 	// WR11: workflow dry-run over recent ended tasks (in-memory only, never stores).
 	mux.HandleFunc(workflowDryRunRoute, s.workflowDryRun)
 	// v4 D3: the banner's factory codes, for any signed-in human.
--- a/internal/factory/api/skills.go
+++ b/internal/factory/api/skills.go
@@ -32,9 +32,9 @@ type SkillLister interface {
 
 var _ SkillLister = (*skillpin.Reader)(nil)
 
-// brokerRead reports the broker's own system token (D33): the one system caller the skills routes
-// and the served repository list admit, for a local-mode human, whose standing the broker has
-// already checked.
+// brokerRead reports the broker's own system token (D33): the one system caller the skills routes,
+// the served repository list and the workflows admit, for a local-mode human, whose standing the
+// broker has already checked.
 func brokerRead(p authn.Principal) bool {
 	return p.Kind == envelope.ActorSystem && p.ID == BrokerPrincipal && !p.Sponsored && !p.Internal
 }
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/workflows.go
@@ -0,0 +1,29 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"net/http"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
+)
+
+// workflowsRoute is the Workflows page's path: GET /v1/workflows.
+const workflowsRoute = "GET /v1/workflows"
+
+// workflows is GET /v1/workflows: every workflow, with what its stages run on and where each setting comes from, for a
+// caller that reads one of this factory's repositories. It names only the ones they read.
+func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
+	cfg := s.Cfg.Current()
+	readable, ok, err := s.readableRepositories(w, r, cfg)
+	switch {
+	case !ok:
+	case len(readable) > 0:
+		w.Header().Set("Cache-Control", "no-store")
+		reply(w, http.StatusOK, map[string][]catalogue.Workflow{"workflows": catalogue.Workflows(cfg, readable)})
+	case err != nil:
+		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
+	default:
+		refuse(w, http.StatusNotFound, "not_found")
+	}
+}
````

- [ ] **Step 5: Say it in the API reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2085,6 +2085,45 @@ Query parameters:
 under its implementer's model and each stage under the model of the role that ran it.
 The broker proxies this route at `GET /api/stages` for `maku stages`.
 
+### `GET /v1/workflows`
+
+Every workflow of this factory, the shipped ones first: what each stage's runs get, and where each setting comes
+from (`Cache-Control: no-store`). Its callers are those of [`GET /v1/catalogue`](#get-v1catalogue). One that reads none
+of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub could not be asked.
+
+```json
+{
+  "workflows": [
+    {
+      "name": "standard",
+      "description": "An implementer and a reviewer. The default.",
+      "ceilingUSD": 5.1,
+      "stepUp": "careful",
+      "stepUpCeilingUSD": 13.6,
+      "stages": [
+        {"role": "implementer", "model": "agent-default", "effort": "high", "tier": "standard", "checks": true, "stallSteps": 80,
+         "from": {"model": "budget", "effort": "agent", "checks": "shipped", "search": "shipped", "stall": "shipped",
+                  "stallSteps": "shipped", "judge": "shipped"}},
+        {"role": "reviewer", "model": "gemini-standard", "effort": "medium", "rounds": 2, "tier": "frontier",
+         "privateModel": "tier-frontier", "from": {"model": "yours", "effort": "yours", "maxRounds": "shipped"}}
+      ],
+      "defaultIn": ["acme/docs", "acme/web"],
+      "from": {"description": "shipped", "budget": "shipped", "stepUp": "shipped", "stages": "shipped"}
+    }
+  ]
+}
+```
+
+- **Stages:** the fields of a [catalogue](#get-v1catalogueownername) stage, except `approval`, which is a repository's.
+  `model` and `effort` are always there: what a public task's runs get at the workflow's own budget, whose tier is `tier`.
+  `privateModel` is the model on private code, when it is another one. `checks` is whether the repository's checks run,
+  and `stallSteps` after how many steps without a commit the implementer's run ends. Its judge is a stage of its own,
+  `judge`.
+- **`from`:** where each setting comes from, by its name in the config: `yours` (the platform's config), `shipped`
+  (Maku), `budget` (the model of the run's tier, when nothing names one) or `agent` (the coding agent's own effort). A
+  workflow's `budget` gives its ceiling.
+- **`defaultIn`:** the repositories that run the workflow by default, of those the caller can read.
+
 ### `POST /v1/workflows/dry-run`
 
 Simulates a workflow definition over recent ended `Task` objects readable by the caller without
````

- [ ] **Step 6: See them pass**

```bash
go test ./internal/factory/catalogue/... ./internal/factory/api -run 'Workflow|Stage|Catalogue' -count=1
go test ./internal/factory/reconciler -run 'TestTheWorkflowsPage' -count=1
bash hack/docs.sh
```

- [ ] **Step 7: Commit**

```bash
git add internal/factory website/content/docs/reference/api.md
git commit -m "feat(factory): serve every workflow with where each setting comes from"
```

## Task 3: The broker serves them, and the page's address

**Files:**
- Modify: `internal/runrequest/stages.go`, `internal/humanapi/stages.go`, `internal/humanapi/server.go`, `internal/humanapi/skills.go` and `internal/app/broker.go` (comments), `website/content/docs/reference/api.md`
- Test: `internal/runrequest/stages_test.go`, `internal/humanapi/workflows_test.go` (both new)

**Interfaces:**
- Consumes: task 2's `GET /v1/workflows` and `catalogue.Workflow`; `(s *Server) skillTokenFor(p)`, which gives a person's own token, or the broker's for the local operator
- Produces:
  - `(f Factory) Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error)` in `internal/runrequest`
  - `humanapi.StagesSource` gains that method
  - `GET /api/workflows`, which answers `{"workflows": [...]}`: `403 human_only`, `404 not_found` for a person who reads no repository, `503 stages_unavailable`
  - `GET /workflows`, the page's address, served only with a factory

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/workflows_test.go
@@ -0,0 +1,91 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"errors"
+	"net/http"
+	"path/filepath"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// fakeWorkflows is a factory that serves one workflow, or err; tokens are the ones it was asked with.
+type fakeWorkflows struct {
+	StagesSource
+	err    error
+	tokens []string
+}
+
+func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.Workflow, error) {
+	f.tokens = append(f.tokens, token)
+	return []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, From: map[string]string{"budget": "yours"}}}, f.err
+}
+
+// The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
+// broker alone has none: the broker asks with its own (D33), and never for anyone else.
+func TestWorkflowsRoute(t *testing.T) {
+	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"from":{"budget":"yours"}}]}`
+	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
+	for name, tc := range map[string]struct {
+		who   http.Header
+		local string // the broker's own token, under human.mode local
+		err   error
+		code  int
+		want  string
+		asked string // the token the factory was asked with, "" when it was not
+	}{
+		"a person":                              {withToken(as("bob", false), "bobs"), "", nil, 200, served, "bobs"},
+		"a person, on a local broker":           {withToken(as("bob", false), "bobs"), "sys", nil, 200, served, "bobs"},
+		"the local operator":                    {as("local", true), "sys", nil, 200, served, "sys"},
+		"the local operator, no token":          {as("local", true), "none", nil, 503, `"stages_unavailable"`, ""},
+		"the local operator, not admitted":      {as("local", true), "sys", refused(403, "human_only"), 503, `"stages_unavailable"`, "sys"},
+		"a program":                             {header("bob", "X-Test-Kind", "system", "X-Test-Token", "bobs"), "sys", nil, 403, `"human_only"`, ""},
+		"a person with no token":                {as("bob", false), "sys", nil, 403, `"human_only"`, ""},
+		"nobody":                                {http.Header{}, "sys", nil, 401, "", ""},
+		"a person who reads no repository":      {withToken(as("bob", false), "bobs"), "", refused(404, "not_found"), 404, `"not_found"`, "bobs"},
+		"a factory with no such route yet":      {withToken(as("bob", false), "bobs"), "", refused(404, "refused"), 503, `"stages_unavailable"`, "bobs"},
+		"a factory that does not answer":        {withToken(as("bob", false), "bobs"), "", errors.New("dial tcp"), 503, `"stages_unavailable"`, "bobs"},
+		"the local operator, no repository yet": {as("local", true), "sys", refused(404, "not_found"), 404, `"not_found"`, "sys"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			src := &fakeWorkflows{err: tc.err}
+			e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
+				s.Humans, s.Stages = headerAuth{}, src
+				switch tc.local {
+				case "":
+				case "none":
+					s.LocalSkills = &LocalSkillReads{TokenFile: filepath.Join(t.TempDir(), "none")}
+				default:
+					s.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, tc.local)}
+				}
+			})
+			code, body := sendJSON(t, e, http.MethodGet, "/api/workflows", tc.who, "")
+			if code != tc.code || !strings.Contains(body, tc.want) || strings.Join(src.tokens, ",") != tc.asked {
+				t.Fatalf("%d %s, asked with %q; want %d %s, asked with %q", code, body, src.tokens, tc.code, tc.want, tc.asked)
+			}
+		})
+	}
+}
+
+// Without a factory there is no Workflows page, and no answer for it.
+func TestTheWorkflowsPageComesWithAFactory(t *testing.T) {
+	for _, on := range []bool{true, false} {
+		e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
+			s.UI = policyIndex
+			if on {
+				s.Stages = &fakeWorkflows{}
+			}
+		})
+		page, _ := getPolicy(t, e, "/workflows", header("anyone"))
+		api, _ := getPolicy(t, e, "/api/workflows", header("anyone", "X-Test-Token", "tok"))
+		if want := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[on]; page != want || api != want {
+			t.Fatalf("a factory %v: page %d, api %d", on, page, api)
+		}
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/runrequest/stages_test.go
@@ -0,0 +1,43 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package runrequest
+
+import (
+	"errors"
+	"net/http"
+	"net/http/httptest"
+	"reflect"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
+)
+
+// The workflows are read with the caller's own token, and every setting reaches the page under the name the factory
+// gives it; a refusal keeps its reason.
+func TestWorkflowsClient(t *testing.T) {
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		if r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization") != "GET /v1/workflows Bearer tok" {
+			w.WriteHeader(http.StatusNotFound)
+			_, _ = w.Write([]byte(`{"error":"not_found"}`))
+			return
+		}
+		_, _ = w.Write([]byte(`{"workflows":[{"name":"careful","description":"Riskier work","ceilingUSD":5.1,"stepUp":"mine","stepUpCeilingUSD":13.6,` +
+			`"escalation":{"notConverged":"mine"},"defaultIn":["acme/api"],"from":{"budget":"yours"},` +
+			`"stages":[{"role":"implementer","model":"tier-standard","effort":"high","tier":"standard","privateModel":"tier-light",` +
+			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}]}`))
+	}))
+	defer srv.Close()
+	f := Factory{URL: srv.URL, HC: srv.Client()}
+
+	want := []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
+		Escalation: &catalogue.Escalation{NotConverged: "mine"}, DefaultIn: []string{"acme/api"}, From: map[string]string{"budget": "yours"},
+		Stages: []catalogue.WorkflowStage{{Stage: catalogue.Stage{Role: "implementer", Model: "tier-standard", Effort: "high"}, Tier: "standard",
+			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}}
+	if got, err := f.Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
+		t.Fatalf("workflows = %+v, %v", got, err)
+	}
+	var ref ErrRefused
+	if _, err := f.Workflows(t.Context(), "another"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound || ref.Reason != "not_found" {
+		t.Fatalf("err = %v, want the factory's 404", err)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/runrequest -run TestWorkflowsClient -count=1
```

```bash
go test ./internal/humanapi -run 'TestWorkflowsRoute|TestTheWorkflowsPageComes' -count=1
```

Expected: the first package does not build, with `f.Workflows undefined (type Factory has no field or method Workflows)`. The second says `404 404 page not found, asked with []; want 200`.

- [ ] **Step 3: Forward the question**

````diff
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -651,7 +651,8 @@ func factoryInstall(cfg config.Config) func(ctx context.Context, accessToken str
 	return runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}.Install
 }
 
-// factoryStages forwards GET /api/stages to the factory (WR5): nil while no factory is configured.
+// factoryStages forwards the workflows, their dry-run and GET /api/stages to the factory (WP3, WR5): nil while no
+// factory is configured.
 func factoryStages(cfg config.Config) humanapi.StagesSource {
 	if cfg.FactoryURL == "" {
 		return nil
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -267,7 +267,8 @@ type Server struct {
 	// Catalogue reads what a repository offers at intake from the factory (classes_list and the
 	// settings pages' Profiles row). Nil lists no classes_list and leaves the pages without it.
 	Catalogue *CatalogueCache
-	// Stages forwards GET /api/stages to the factory's GET /v1/stages (WR5). Nil serves 404.
+	// Stages forwards GET /api/workflows, GET /api/stages and POST /api/workflows/dry-run to the
+	// factory (WP3, WR5, WR11). Nil serves 404 for them and for the Workflows page.
 	Stages StagesSource
 	// Unsafe is the install's unsafe settings (config install.unsafe, v4 D18), which GET /api/install
 	// shows every signed-in human and the web UI turns into a banner on every page.
@@ -437,7 +438,9 @@ func (s *Server) Routes() http.Handler {
 		mux.HandleFunc("GET /api/projects", s.listProjects)
 		mux.HandleFunc("GET /api/projects/{id}", s.projectRoute)
 	}
-	if s.Stages != nil { // WR5, WR11: per-stage report and workflow dry-run forwarded from the factory.
+	if s.Stages != nil { // WP1, WR5, WR11: the workflows, a per-stage report and a dry-run, forwarded from the factory.
+		mux.Handle("GET /workflows", withCSP(index))
+		mux.HandleFunc("GET /api/workflows", s.workflowsRoute)
 		mux.HandleFunc("GET /api/stages", s.stagesRoute)
 		mux.HandleFunc("POST /api/workflows/dry-run", s.workflowDryRunRoute)
 	}
--- a/internal/humanapi/skills.go
+++ b/internal/humanapi/skills.go
@@ -156,8 +156,8 @@ const localSkillsMessage = "Skills under human.mode local need the broker's fact
 	"broker.hardening.forgeRead.audience to agent-factory, and the factory's `api.systemIssuerMode: tokenreview` " +
 	"(or `api.systemIssuer` and `api.systemJWKS`) with the broker's ServiceAccount mapped to system:broker in api.systemPrincipals."
 
-// LocalSkillReads is how a local-mode broker reads the skills catalogue and the served repository
-// list (D33): with its own system
+// LocalSkillReads is how a local-mode broker reads the skills catalogue, the served repository list
+// and the workflows (D33): with its own system
 // token for the factory's audience, the file forge_read posts with (roomTools.forgeReadTokenFile),
 // re-read at each call so the kubelet's rotation reaches it. An empty TokenFile is none configured.
 type LocalSkillReads struct {
--- a/internal/humanapi/stages.go
+++ b/internal/humanapi/stages.go
@@ -10,17 +10,50 @@ import (
 	"strconv"
 
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/stages"
 	"github.com/Smana/maku/internal/runrequest"
 )
 
-// StagesSource reads a repository's per-stage report and workflow dry-run from the factory with
-// the caller's token (WR5, WR11); runrequest.Factory satisfies it.
+// StagesSource reads the workflows, a repository's per-stage report and a workflow's dry-run from
+// the factory with the caller's token (WP3, WR5, WR11); runrequest.Factory satisfies it.
 type StagesSource interface {
+	Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error)
 	Stages(ctx context.Context, accessToken, repository, class string, last int) (stages.Report, error)
 	WorkflowDryRun(ctx context.Context, accessToken string, in stages.DryRunRequest) (stages.DryRunResult, error)
 }
 
+// workflowsRoute is GET /api/workflows: forwards to the factory's GET /v1/workflows with the caller's
+// own token or, for the local operator, who has none, with the broker's (D33).
+func (s *Server) workflowsRoute(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.principal(w, r)
+	if !ok || !s.readAllowedJSON(w, r, p) {
+		return
+	}
+	tok, system, err := s.skillTokenFor(p)
+	if p.Kind != envelope.ActorHuman || p.Sponsored || !system && tok == "" {
+		refuseJSON(w, http.StatusForbidden, "human_only")
+		return
+	}
+	var out []catalogue.Workflow
+	if err == nil {
+		out, err = s.Stages.Workflows(r.Context(), tok)
+	}
+	var ref runrequest.ErrRefused
+	switch {
+	case err == nil:
+		w.Header().Set("Cache-Control", "no-store")
+		writeJSON(w, map[string][]catalogue.Workflow{"workflows": out})
+	// "refused" is an older factory's 404: it has no such route. Any other refusal of the broker's own
+	// token is a setting to fix, not something the local operator did.
+	case errors.As(err, &ref) && ref.Reason != "refused" && (!system || ref.Status == http.StatusNotFound):
+		refuseJSON(w, ref.Status, ref.Reason)
+	default:
+		s.log().WarnContext(r.Context(), "workflows unavailable", "err", err)
+		refuseJSON(w, http.StatusServiceUnavailable, "stages_unavailable")
+	}
+}
+
 // stagesRoute is GET /api/stages?repository=<owner/name>[&class=<c>][&last=<n>]: forwards to the
 // factory's GET /v1/stages with the caller's own token.
 func (s *Server) stagesRoute(w http.ResponseWriter, r *http.Request) {
--- a/internal/runrequest/stages.go
+++ b/internal/runrequest/stages.go
@@ -11,6 +11,7 @@ import (
 	"net/url"
 	"strconv"
 
+	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/stages"
 )
 
@@ -35,6 +36,15 @@ func (f Factory) Stages(ctx context.Context, accessToken, repository, class stri
 	return out, err
 }
 
+// Workflows is GET /v1/workflows with the caller's token: every workflow, with each setting's origin (WP3).
+func (f Factory) Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error) {
+	var out struct {
+		Workflows []catalogue.Workflow `json:"workflows"`
+	}
+	err := f.call(ctx, http.MethodGet, accessToken, "/v1/workflows", http.NoBody, &out)
+	return out.Workflows, err
+}
+
 // WorkflowDryRun is POST /v1/workflows/dry-run with the caller's token (WR11).
 func (f Factory) WorkflowDryRun(ctx context.Context, accessToken string, in stages.DryRunRequest) (stages.DryRunResult, error) {
 	var out stages.DryRunResult
````

- [ ] **Step 4: Say it in the API reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2124,6 +2124,10 @@ of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub c
   workflow's `budget` gives its ceiling.
 - **`defaultIn`:** the repositories that run the workflow by default, of those the caller can read.
 
+The broker proxies this route at `GET /api/workflows` for the page at `/workflows`, with its own token under
+`human.mode: local`. It answers `503 stages_unavailable` when the factory does not answer. Without `factoryURL` the page
+and the route are a `404`.
+
 ### `POST /v1/workflows/dry-run`
 
 Simulates a workflow definition over recent ended `Task` objects readable by the caller without
````

- [ ] **Step 5: See them pass**

```bash
go test ./internal/runrequest -run 'TestWorkflowsClient|Stages' -count=1
go test ./internal/humanapi -run 'TestWorkflowsRoute|TestTheWorkflowsPageComes|Stages|DryRun' -count=1
go vet ./internal/app
bash hack/docs.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/runrequest internal/humanapi internal/app/broker.go website/content/docs/reference/api.md
git commit -m "feat(broker): serve the workflows and the address of their page"
```

## Task 4: The page

**Files:**
- Create: `web/src/workflows-page.ts`
- Modify: `web/src/app.css`, `web/src/main.ts`, `web/src/intros.ts`, `web/src/icons.ts`, `web/src/workflow-words.ts`, `web/DESIGN.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/use/interfaces/web-ui.md`, `internal/humanapi/ui/dist/assets/app.js` and `app.css` (generated)
- Test: `web/test/workflows-page.test.ts` (new), `web/test/surfaces.test.ts`

**Interfaces:**
- Consumes: task 3's `GET /api/workflows`; `stageName(role)`, `stageDoes(stage)`, `nextWorkflow(workflow)` and `WorkflowStage` from `web/src/workflow-words.ts`; `settingsFrame` and `failed` from `web/src/settings.ts`; `repositoryHref(repository)` from `web/src/repository-page.ts`
- Produces:
  - `mountWorkflows(app: HTMLElement, get?: typeof fetch, theme?: ThemeController): Promise<void>`
  - `interface Stage extends WorkflowStage { tier?; privateModel?; checks?; stallSteps?; from: Record<string, string> }` and `interface Workflow { name; description?; ceilingUSD; stepUp?; stepUpCeilingUSD?; escalation?; stages?: Stage[]; defaultIn?: string[]; from }`
  - Inside the module: `workflowCard(w: Workflow, elsewhere: boolean): HTMLElement` draws one row, and `page(workflows: Workflow[]): Node[]` puts the rows and the arrows together
  - The address `/workflows?workflow=careful` marks a workflow and scrolls to it

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/surfaces.test.ts
+++ b/web/test/surfaces.test.ts
@@ -28,7 +28,7 @@ describe("the aurora gradient", () => {
 describe("cards", () => {
   const cards = [".class-card", ".settings-card", ".cli-card", ".policy-header", ".settings .proposal",
     ".approval", ".needs-other li.need", ".tool", ".not-migrated", ".grant", ".sk-msg",
-    ".routine-card"];
+    ".routine-card", ".workflow"];
   it.each(cards)("%s takes the card shape", (sel) => {
     const b = rule(sel);
     expect(b).toMatch(/border-radius:\s*var\(--radius-md\)/);
new file mode 100644
--- /dev/null
+++ b/web/test/workflows-page.test.ts
@@ -0,0 +1,151 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { afterEach, describe, expect, it, vi } from "vitest";
+import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";
+
+const stage = (role: string, over: Partial<Stage> = {}): Stage =>
+  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
+const shipped = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
+const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped" } });
+
+// A platform that changed two settings of standard, more of careful, and wrote a workflow of its own.
+const answer = (): Workflow[] => [
+  { name: "quick", description: "One implementer.", ceilingUSD: 5.1, stepUp: "standard", stepUpCeilingUSD: 5.1, from: shipped, stages: [implementer] },
+  { name: "standard", description: "An implementer and a reviewer.", ceilingUSD: 5.1, stepUp: "careful", stepUpCeilingUSD: 13.6, from: shipped,
+    defaultIn: ["acme/docs", "acme/web"],
+    stages: [implementer, stage("reviewer", { model: "gemini-standard", effort: "medium", rounds: 2, tier: "frontier", privateModel: "tier-frontier",
+      from: { model: "yours", effort: "yours", maxRounds: "shipped" } })] },
+  { name: "careful", description: "Planned first.", ceilingUSD: 13.6, from: { ...shipped, budget: "yours", description: "yours" }, defaultIn: ["acme/api"],
+    stages: [
+      stage("scoper", { model: "tier-light", effort: "low", maxParts: 4, from: { model: "yours", effort: "shipped", split: "shipped" } }),
+      stage("tester", { when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } }),
+      stage("implementer", { search: true, tier: "frontier", model: "tier-frontier", from: { model: "budget", effort: "agent", search: "shipped" } }),
+      { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } },
+      stage("reviewer", { rounds: 2 }),
+    ] },
+  { name: "thorough", description: "Two reviews.", ceilingUSD: 13.6, stepUp: "standard", stepUpCeilingUSD: 5.1,
+    from: { description: "yours", budget: "yours", stepUp: "yours", stages: "yours" },
+    stages: [implementer, stage("reviewer"), stage("security-reviewer", { model: "gemini-standard", from: { model: "yours", effort: "agent" } })] },
+];
+
+const page = async (body: unknown = { workflows: answer() }, status = 200) => {
+  const app = document.createElement("div");
+  document.body.replaceChildren(app);
+  const get = vi.fn(async (path: RequestInfo | URL) =>
+    String(path) === "/api/workflows" ? new Response(JSON.stringify(body), { status }) : new Response("{}", { status: 404 }));
+  await mountWorkflows(app, get as unknown as typeof fetch);
+  return { app, get };
+};
+const card = (app: HTMLElement, name: string) => app.querySelector<HTMLElement>(`.workflow[data-workflow="${name}"]`)!;
+// boxes are a workflow's stages as a person reads them: the column, then each line.
+const boxes = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>(".stage")].map((s) =>
+  [Number(s.style.getPropertyValue("--column")), ...[...s.querySelectorAll(".stage-box > *")].map((line) => line.textContent)]);
+
+afterEach(() => { history.replaceState(null, "", "/"); });
+
+describe("the Workflows page", () => {
+  it("shows every workflow, the same stage always in the same column", async () => {
+    const { app } = await page();
+    expect(app.querySelector("h1")?.textContent).toBe("Workflows");
+    expect([...app.querySelectorAll(".workflow h2")].map((h) => h.textContent)).toEqual(["quick", "standard", "careful", "thorough"]);
+    expect(boxes(card(app, "quick"))).toEqual([[3, "Implementer", "standard model", "runs your checks"]]);
+    expect(boxes(card(app, "standard"))).toEqual([[3, "Implementer", "standard model", "runs your checks"], [5, "Reviewer yours", "gemini-standard, medium", "2 rounds"]]);
+    expect(boxes(card(app, "careful"))).toEqual([
+      [1, "Planner yours", "light model, low", "splits into up to 4 parts"],
+      [2, "Tests first", "standard model", "only where a repository asks"],
+      [3, "Implementer", "frontier model", "with code search"],
+      [4, "Judge", "light model", "checks the evidence, 2 rounds"],
+      [5, "Reviewer", "standard model", "2 rounds"],
+    ]);
+    const dashed = [...app.querySelectorAll(".stage[data-asked]")];
+    expect(dashed.map((s) => s.querySelector("strong")?.textContent)).toEqual(["Tests first"]);
+  });
+
+  it("marks what the platform wrote, once for a workflow of its own", async () => {
+    const { app } = await page();
+    const marks = (name: string) => [...card(app, name).querySelectorAll(".yours")].map((m) => m.parentElement!.textContent);
+    expect(marks("quick")).toEqual([]);
+    expect(marks("standard")).toEqual(["Reviewer yours"]);
+    expect(marks("careful")).toEqual(["up to $13.60 yours", "Planned first. yours", "Planner yours"]);
+    expect(card(app, "thorough").querySelectorAll(".yours")).toHaveLength(1);
+    expect(card(app, "thorough").querySelector("h2 + .yours")).not.toBeNull();
+    expect(app.querySelector(".workflow-legend")?.textContent).toBe("yours marks a setting from your platform's config. The rest comes with Maku.");
+    const plain = await page({ workflows: answer().slice(0, 1) });
+    expect(plain.app.querySelector(".workflow-legend")).toBeNull();
+  });
+
+  it("puts a role of the platform's own in the judge's column, and says when it runs after the reviewer", async () => {
+    const { app } = await page();
+    expect(boxes(card(app, "thorough"))).toEqual([
+      [3, "Implementer", "standard model", "runs your checks"],
+      [5, "Reviewer", "standard model", ""],
+      [4, "security-reviewer", "gemini-standard", "your own role, read-only, after the reviewer"],
+    ]);
+    const look = await page({ workflows: [{ ...answer()[0], name: "look", stages: [stage("triager")] }] });
+    expect(boxes(card(look.app, "look"))).toEqual([[3, "triager", "standard model", ""]]); // Maku's own: it only reads
+  });
+
+  it("points to the next workflow, says it when that is not the one below, and nothing when a person takes over", async () => {
+    const { app } = await page();
+    const next = [...app.querySelectorAll(".workflow-next")];
+    expect(next.map((n) => [n.querySelector('[aria-hidden="true"]')?.textContent, n.querySelector(".sr-only")?.textContent])).toEqual([
+      ["if it fails", "If it fails, moves to standard once, up to $5.10"],
+      ["if it fails", "If it fails, moves to careful once, up to $13.60"],
+    ]);
+    expect(next.map((n) => (n.nextElementSibling as HTMLElement).dataset.workflow)).toEqual(["standard", "careful"]);
+    expect(card(app, "careful").querySelector(".workflow-elsewhere")).toBeNull();
+    expect(card(app, "thorough").querySelector(".workflow-elsewhere")?.textContent).toBe("If it fails, moves to standard once, up to $5.10");
+  });
+
+  it.each<[string, Partial<Workflow>, string, string | undefined]>([
+    ["the step up it set itself", { from: { ...shipped, stepUp: "yours" } }, "if it fails yours", undefined],
+    ["a step up over the one below", { stepUp: "careful", stepUpCeilingUSD: 13.6, from: { ...shipped, stepUp: "yours" } }, "", "If it fails, moves to careful once, up to $13.60 yours"],
+    ["the older form, one workflow for both reasons", { stepUp: undefined, escalation: { outOfBudget: "standard", notConverged: "standard" },
+      from: { ...shipped, "escalation.outOfBudget": "yours", "escalation.notConverged": "yours" } }, "if it runs out of budget or rounds yours", undefined],
+    ["the older form, for one reason", { stepUp: undefined, escalation: { outOfBudget: "standard" }, from: { ...shipped, "escalation.outOfBudget": "yours" } },
+      "", "If it runs out of budget, moves to standard once yours"],
+  ])("says where a failed task goes: %s", async (_, over, short, sentence) => {
+    const [quick, standard] = answer();
+    const { app } = await page({ workflows: [{ ...quick, ...over }, { ...standard, stepUp: undefined }] });
+    expect(app.querySelector('.workflow-next [aria-hidden="true"]')?.textContent ?? "").toBe(short);
+    expect(card(app, "quick").querySelector(".workflow-elsewhere")?.textContent).toBe(sentence);
+  });
+
+  it("names where a workflow is the default: a link to the one repository, a list of several", async () => {
+    const { app } = await page();
+    const links = (name: string) => [...card(app, name).querySelectorAll<HTMLAnchorElement>(".workflow-top a")].map((a) => [a.textContent, a.getAttribute("href")]);
+    expect(links("careful")).toEqual([["Default in acme/api", "/policies/acme/api"]]);
+    expect(card(app, "standard").querySelector("summary")?.textContent).toBe("Default in 2 repositories");
+    expect(links("standard")).toEqual([["acme/docs", "/policies/acme/docs"], ["acme/web", "/policies/acme/web"]]);
+    expect(card(app, "quick").querySelector(".workflow-default")).toBeNull();
+  });
+
+  it("says when triage chooses the stages", async () => {
+    const { app } = await page({ workflows: [{ name: "ours", ceilingUSD: 5.1, from: { description: "yours", budget: "yours", stepUp: "yours", stages: "yours" } }] });
+    expect(card(app, "ours").textContent).toContain("Triage chooses its stages for each task.");
+    expect(card(app, "ours").querySelector(".workflow-line")).toBeNull();
+  });
+
+  it("sets a name and a description as text", async () => {
+    const hostile = '<img src="x" onerror="alert(1)">';
+    const { app } = await page({ workflows: [{ ...answer()[0], description: hostile, stages: [stage(hostile)] }] });
+    expect(app.querySelector(".workflow img")).toBeNull();
+    expect(app.querySelector(".workflow-what")?.textContent).toBe(hostile);
+  });
+
+  it("goes to the workflow its address names", async () => {
+    history.replaceState(null, "", "/workflows?workflow=careful");
+    const scroll = vi.fn();
+    Element.prototype.scrollIntoView = scroll;
+    const { app } = await page();
+    expect([...app.querySelectorAll<HTMLElement>(".workflow[data-linked]")].map((c) => c.dataset.workflow)).toEqual(["careful"]);
+    expect(scroll.mock.contexts).toEqual([card(app, "careful")]);
+  });
+
+  it("says why it could not be read, and reads it again", async () => {
+    const { app, get } = await page({ error: "stages_unavailable" }, 503);
+    expect(app.querySelector(".fetch-error p")?.textContent).toBe("The workflows cannot be read right now.");
+    app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
+    await vi.waitFor(() => expect(get.mock.calls.filter(([path]) => String(path) === "/api/workflows")).toHaveLength(2));
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/workflows-page.test.ts
```

Expected: `Failed to resolve import "../src/workflows-page" from "test/workflows-page.test.ts". Does the file exist?`

- [ ] **Step 3: Draw the rows**

The columns are fixed: planner, tests first, implementer, judge, reviewer. A role of your own only reads, as the judge does, so it shares the judge's column. An arrow shows only when the next workflow is the one just below. Otherwise a sentence in the card says where a failed task goes.

````diff
--- a/web/src/icons.ts
+++ b/web/src/icons.ts
@@ -13,6 +13,7 @@ const paths = {
   spinner: ["M8 1.75a6.25 6.25 0 1 0 6.25 6.25"],
   chevron: ["M6 3.5l4.5 4.5-4.5 4.5"],
   back: ["M10 3.5L5.5 8l4.5 4.5"],
+  down: ["M8 2.5v10", "M4 8.5l4 4 4-4"],
   send: ["M2.5 8h10", "M8.5 4l4 4-4 4"],
   // The run status's kinds (statusIcon). dot is filled by CSS (.icon-dot): a live run.
   clock: ["M8 1.75a6.25 6.25 0 1 0 0 12.5a6.25 6.25 0 1 0 0-12.5z", "M8 4.75V8l2.25 1.5"],
--- a/web/src/intros.ts
+++ b/web/src/intros.ts
@@ -19,4 +19,5 @@ export const INTROS = {
   routine: { text: "When this routine runs, what it did, and what it cost.", docs: `${DOCS}use/automation/routines-web-ui/` },
   routineEditor: { text: "When this routine runs, what it may do and how much it may spend.", docs: `${DOCS}use/automation/routines-web-ui/` },
   system: { text: "How this install is set up, and who you are on it.", docs: `${DOCS}install/` },
+  workflows: { text: "What runs when you start a task. When a task fails, it moves on to the next workflow once.", docs: `${DOCS}use/workflow/writing-a-good-task/` },
 } satisfies Record<string, Intro>;
--- a/web/src/main.ts
+++ b/web/src/main.ts
@@ -10,6 +10,7 @@ import { isRoutines, mountRoutines } from "./routines";
 import { canonicalPath, isSettings, learningHref, mountSettings, settingsFrame } from "./settings";
 import { initTheme } from "./theme";
 import { listRooms } from "./view";
+import { mountWorkflows } from "./workflows-page";
 
 const app = document.getElementById("app")!;
 
@@ -45,5 +46,6 @@ else if (pathname === "/policies/approval-memory") mountApprovalMemory(settingsF
 else if (pathname === "/learning") location.replace(learningHref(location.search));
 else if (isRoutines(pathname)) void mountRoutines(app, pathname, fetch, theme, location.search);
 else if (isSettings(pathname)) void mountSettings(app, pathname, fetch, theme);
+else if (pathname === "/workflows") void mountWorkflows(app, fetch, theme);
 else if (project) void (project.id === undefined ? mountProjects(app, fetch, theme) : mountProject(app, project.id, fetch, theme));
 else void listRooms(app, fetch, {}, theme);
--- a/web/src/workflow-words.ts
+++ b/web/src/workflow-words.ts
@@ -18,7 +18,7 @@ export interface WorkflowStage {
   rounds?: number; // how many times the judge or a reviewer may send the work back
 }
 
-const STAGE_NAMES = new Map([["scoper", "Planner"], ["tester", "Tests first"], ["implementer", "Implementer"], ["reviewer", "Reviewer"]]);
+const STAGE_NAMES = new Map([["scoper", "Planner"], ["tester", "Tests first"], ["implementer", "Implementer"], ["judge", "Judge"], ["reviewer", "Reviewer"]]);
 
 // stageName is what a person calls a stage: a role of the platform's own keeps its name.
 export const stageName = (role: string): string => STAGE_NAMES.get(role) ?? role;
new file mode 100644
--- /dev/null
+++ b/web/src/workflows-page.ts
@@ -0,0 +1,179 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The Workflows page: what each workflow runs, stage by stage, which settings the platform wrote itself, and where a
+// failed task goes next. It changes nothing: workflows live in the platform's config. The names and the descriptions
+// come from there, so they are set as text, never as markup.
+
+import { statePill } from "./badges";
+import { el } from "./controls";
+import { plural, usd } from "./format";
+import { icon } from "./icons";
+import { INTROS } from "./intros";
+import { readQuery } from "./query";
+import { repositoryHref } from "./repository-page";
+import { failed, settingsFrame, type CatalogueProfile } from "./settings";
+import { read } from "./settings-api";
+import { loadingSkeleton } from "./states";
+import type { ThemeController } from "./theme";
+import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "./workflow-words";
+
+// Stage and Workflow are GET /api/workflows's shapes (Go's offer.WorkflowStage and offer.Workflow). from is where each
+// setting comes from, by its name in the config: "yours", "shipped", or, where nothing is written, "budget" for a model
+// that follows the workflow's budget and "agent" for the coding agent's own effort.
+export interface Stage extends WorkflowStage {
+  tier?: string; privateModel?: string; checks?: boolean; stallSteps?: number;
+  from: Record<string, string>;
+}
+export interface Workflow extends Pick<CatalogueProfile, "stepUp" | "stepUpCeilingUSD" | "escalation"> {
+  name: string; description?: string; ceilingUSD: number;
+  stages?: Stage[]; // in the order they run, the judge as one of its own; none where triage chooses them
+  defaultIn?: string[]; // only the repositories the viewer reads
+  from: Record<string, string>;
+}
+
+// The same stage is always in the same column. A role of the platform's own only reads, as the judge does, and shares
+// its column. A triager is alone in its workflow: it looks into a task and changes nothing.
+const COLUMNS = new Map([["scoper", 1], ["tester", 2], ["implementer", 3], ["triager", 3], ["judge", 4], ["reviewer", 5]]);
+const columnOf = (s: Stage): number => COLUMNS.get(s.role) ?? 4;
+
+const line = (text: string) => el("span", { textContent: text });
+
+// marked is parts, and the mark of what the platform wrote when yours.
+function marked(yours: boolean, ...parts: (string | Node)[]): (string | Node)[] {
+  return yours ? [...parts, " ", el("span", { className: "yours", textContent: "yours" })] : parts;
+}
+
+// modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
+function modelWords(s: Stage): string {
+  const size = s.from.model === "budget" ? s.tier : s.model?.match(/^tier-(.+)$/)?.[1];
+  return size ? `${size} model` : s.model ?? "";
+}
+
+// does is what a stage does, in a few words; "" for one that only does its work.
+function does(s: Stage, before: Stage[]): string {
+  const own = !COLUMNS.has(s.role);
+  return [
+    s.when ? "only where a repository asks" : "",
+    s.role === "judge" ? "checks the evidence" : "",
+    own ? "your own role, read-only" : "",
+    own && before.some((b) => b.role === "reviewer") ? "after the reviewer" : "",
+    s.checks ? "runs your checks" : "",
+    ...stageDoes(s),
+  ].filter(Boolean).join(", ");
+}
+
+function stageItem(s: Stage, before: Stage[], own: boolean): HTMLLIElement {
+  const li = el("li", { className: "stage" });
+  li.style.setProperty("--column", String(columnOf(s)));
+  if (s.when) li.dataset.asked = "";
+  if (before.some((b) => columnOf(b) === columnOf(s))) li.dataset.below = ""; // under the one that has its column
+  const box = el("div", { className: "stage-box" });
+  const name = el("strong");
+  name.append(...marked(!own && Object.values(s.from).includes("yours"), stageName(s.role)));
+  box.append(name, line([modelWords(s), s.from.effort === "agent" ? "" : s.effort].filter(Boolean).join(", ")), line(does(s, before)));
+  li.append(box);
+  return li;
+}
+
+// defaultIn names where a workflow runs when nothing names another: the one repository, or how many and their list.
+function defaultIn(repositories: string[]): Node[] {
+  const link = (repository: string, label: string | Node) => {
+    const a = el("a", { href: repositoryHref(repository) });
+    a.append(label);
+    return a;
+  };
+  if (!repositories.length) return [];
+  if (repositories.length === 1) {
+    const a = link(repositories[0], statePill(`default in ${repositories[0]}`, "info"));
+    a.className = "workflow-default";
+    return [a];
+  }
+  const d = el("details", { className: "workflow-default" });
+  const s = el("summary"), ul = el("ul");
+  s.append(statePill(`default in ${plural(repositories.length, "repository", "repositories")}`, "info"));
+  for (const repository of repositories) {
+    const li = el("li");
+    li.append(link(repository, repository));
+    ul.append(li);
+  }
+  d.append(s, ul);
+  return [d];
+}
+
+// wrote is whether the platform's config has one of these settings of w. A workflow that is all the platform's says so
+// once, beside its name.
+const wrote = (w: Workflow, ...keys: string[]): boolean => w.from.stages !== "yours" && keys.some((k) => w.from[k] === "yours");
+const NEXT = ["stepUp", "escalation.outOfBudget", "escalation.notConverged"];
+
+// arrow is why a failed task moves to the workflow below, in an arrow's few words; "" when it goes elsewhere.
+function arrow(w: Workflow, below: string | undefined): string {
+  if (!below) return "";
+  if (w.stepUp === below) return "if it fails";
+  return w.escalation?.outOfBudget === below && w.escalation.notConverged === below ? "if it runs out of budget or rounds" : "";
+}
+
+// workflowCard is one workflow's row: its name and what it may spend, its stages, and under them where a failed task
+// goes when that is not the workflow below.
+function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
+  const own = w.from.stages === "yours";
+  const card = el("section", { className: "workflow" });
+  card.dataset.workflow = w.name;
+  const top = el("div", { className: "workflow-top" });
+  const what = el("span", { className: "workflow-what" }), cost = el("span", { className: "workflow-cost" });
+  if (w.description) what.append(...marked(wrote(w, "description"), w.description));
+  cost.append(...marked(wrote(w, "budget"), "up to ", el("strong", { textContent: usd(w.ceilingUSD * 1e6) })));
+  top.append(...marked(own, el("h2", { textContent: w.name })), cost, ...defaultIn(w.defaultIn ?? []), what);
+  card.append(top);
+  const stages = w.stages ?? [];
+  if (stages.length) {
+    const ol = el("ol", { className: "workflow-line" });
+    const columns = stages.map(columnOf); // the line that joins the boxes goes from the first column to the last
+    ol.style.setProperty("--first", String(Math.min(...columns)));
+    ol.style.setProperty("--last", String(Math.max(...columns) + 1));
+    ol.append(...stages.map((s, i) => stageItem(s, stages.slice(0, i), own)));
+    card.append(ol);
+  } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
+  const next = nextWorkflow(w);
+  if (next && elsewhere) {
+    const p = el("p", { className: "workflow-elsewhere" });
+    p.append(...marked(wrote(w, ...NEXT), next));
+    card.append(p);
+  }
+  return card;
+}
+
+// page is every workflow in one column, with an arrow down to the next one where a failed task goes there.
+function page(workflows: Workflow[]): Node[] {
+  const out: HTMLElement[] = [];
+  for (const [i, w] of workflows.entries()) {
+    const why = arrow(w, workflows[i + 1]?.name);
+    out.push(workflowCard(w, !why));
+    if (!why) continue;
+    const p = el("p", { className: "workflow-next" });
+    const short = el("span");
+    short.setAttribute("aria-hidden", "true"); // the whole sentence follows for a screen reader
+    short.append(icon("down"), ...marked(wrote(w, ...NEXT), why));
+    p.append(short, el("span", { className: "sr-only", textContent: nextWorkflow(w) }));
+    out.push(p);
+  }
+  if (!out.some((e) => e.querySelector(".yours"))) return out;
+  const legend = el("p", { className: "workflow-legend" });
+  legend.append(...marked(true).slice(1), " marks a setting from your platform's config. The rest comes with Maku.");
+  return [legend, ...out];
+}
+
+// mountWorkflows renders the page. Its address may name a workflow: /workflows?workflow=careful.
+export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
+  const main = settingsFrame(app, "Workflows", "/system", theme, get,
+    { crumbs: [{ label: "System", href: "/system" }, { label: "Workflows" }], intro: INTROS.workflows });
+  main.append(loadingSkeleton("Loading the workflows"));
+  try {
+    main.replaceChildren(...page((await read<{ workflows: Workflow[] }>("/api/workflows", get)).workflows));
+  } catch (e) {
+    return failed(main, e, () => void mountWorkflows(app, get, theme));
+  }
+  const linked = [...main.querySelectorAll<HTMLElement>(".workflow")].find((c) => c.dataset.workflow === readQuery("workflow"));
+  if (!linked) return;
+  linked.dataset.linked = "";
+  linked.scrollIntoView?.({ block: "start" });
+}
````

- [ ] **Step 4: Give them their look**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -353,7 +353,7 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
   them. An expired approval (`data-state="expired"`) greys that bar to `--border` and sets
   `Expired` in bold `--warning-foreground`: a word plus a tone, never the tone alone.
 - **Hover:** a link card (settings home) fades a raised layer in behind its text and lifts 1 px.
-- **Selected:** the 1 px border turns `--primary`. Today only the policy a link points at
+- **Selected:** the 1 px border turns `--primary`. Today only the policy or the workflow a link points at
   (`.class-card:target`, or `data-linked` once the page drew it) is selectable.
 - **Internal Padding:** 16 px (`--space-4`). A tool row keeps its dense 6 px / 10 px summary.
 
@@ -363,6 +363,14 @@ A Routines row (`routine-table.ts`) keeps its acts in one **Actions** fold, all
 Acting reads and redraws that row alone, and the keyboard goes back to its **Actions**. A reader who may
 not act gets no button to press: one line above the table says who may.
 
+### Workflow row
+A workflow is a card on the Workflows page (`web/src/workflows-page.ts`), one under the other. Its stages are
+boxes on the page's surface (`.stage-box`, 6 px corners), each in the column its stage has in every card, and
+one hairline runs behind them. Dashed is a stage that runs only where a repository asks for it, and its text
+says so. **yours**, in mono and the link's colour, marks what the platform's config sets; a workflow that is
+all the platform's wears it once, beside its name. The arrow between two cards is where a failed task goes.
+At 900 px and below the boxes stack in one column.
+
 ### Inputs / Fields
 - **Label:** always visible, 8 px from its control (`labelled`, `label.field`). A placeholder is an
   example, never the label. A group of fields is a hairline box, never the browser's groove.
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2853,3 +2853,43 @@ button.secondary:hover { color: var(--foreground); }
 .routine-suggestion[hidden] { display: none; }
 .routine-suggestion:focus { outline: none; }
 .routine-suggestion p { margin: 0 0 var(--space-2); }
+
+/* The Workflows page: a card for each workflow, one under the other, and the same stage in the same column of each. The
+   line that joins a workflow's stages runs behind their boxes, over the columns it has nothing in. */
+.workflow { border: 1px solid var(--border); border-radius: var(--radius-md); padding: var(--space-4); background: var(--card); }
+.workflow[data-linked] { border-color: var(--primary); }
+.workflow + .workflow { margin-top: var(--space-4); }
+.workflow-top { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 12px; margin-bottom: var(--space-3); }
+.settings .workflow-top h2 { margin: 0; overflow-wrap: anywhere; }
+.workflow-what, .workflow-cost, .workflow-legend, .workflow-next, .workflow-elsewhere, .workflow-triage { color: var(--muted-foreground); }
+.workflow-what { min-width: 0; overflow-wrap: anywhere; }
+.workflow-cost { order: 1; margin-left: auto; font-variant-numeric: tabular-nums; } /* beside the name on a phone, last above it */
+.workflow-cost strong { color: var(--card-foreground); }
+.workflow-default { margin-block: -6px; text-decoration: none; } /* a full target in a row no taller for it */
+a.workflow-default { display: inline-flex; align-items: center; min-height: var(--hit); }
+.workflow-default ul { margin: 0; padding: 0; list-style: none; }
+.workflow-default li a { display: inline-flex; align-items: center; min-height: var(--hit); }
+.settings .workflow-legend { margin: 0 0 var(--space-4); font-size: var(--text-small); }
+.settings .workflow-next { margin: 4px var(--space-4); font-size: var(--text-small); }
+.settings .workflow-next + .workflow { margin-top: 0; }
+.workflow-next [aria-hidden] { display: inline-flex; align-items: center; gap: 8px; }
+.workflow-elsewhere { margin: var(--space-3) 0 0; font-size: var(--text-small); }
+.workflow-triage { margin: 0; }
+.yours { font: 500 var(--text-small)/var(--leading-small) var(--font-mono); color: var(--link); }
+.workflow-line { position: relative; display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); grid-auto-flow: row dense; gap: 12px 24px; margin: 0; padding: 0; list-style: none; }
+.workflow-line::before { content: ""; position: absolute; inset: 50% 0 auto; grid-row: 1 / 2; grid-column: var(--first) / var(--last); border-top: 1px solid var(--border); }
+.stage { position: relative; display: grid; grid-column: var(--column); }
+.stage-box { display: grid; align-content: start; padding: 8px 12px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--muted); color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
+.stage-box strong { color: var(--foreground); font-size: var(--text-body); line-height: var(--leading-body); }
+.stage[data-asked] .stage-box { border-style: dashed; }
+/* The short line up to the box above: a second one in a column and, in one column, each one. */
+.stage::before { position: absolute; bottom: 100%; left: 24px; height: 12px; border-left: 1px solid var(--border); }
+.stage[data-below]::before { content: ""; }
+@media (max-width: 900px) { /* five columns need more than a tablet held upright */
+  .workflow-cost { order: 0; }
+  .workflow-what { flex-basis: 100%; }
+  .workflow-line { grid-template-columns: minmax(0, 1fr); }
+  .workflow-line::before { display: none; }
+  .stage { grid-column: 1; }
+  .stage + .stage::before { content: ""; }
+}
````

- [ ] **Step 5: Say it in the reader pages**

````diff
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -67,6 +67,7 @@ bookmarks redirect client-side to `/system` and `/policies*`.
 | Page | Shows |
 |---|---|
 | `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Accounts** (who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack`) and, when `human.recommendations` is on, **Recommendations** switches (toggling the post-task question and the start-form tip via `PUT /api/advice/switches`) |
+| `/workflows` | What each workflow runs, stage by stage, which settings are yours, and where a failed task goes next ([The Workflows page](#workflows-page)) |
 | `/policies` | One row per repository, the one whose policy is closest to going live first and any that cannot be read last: live and shadow policies, pull requests merged on their own and after approval over 30 days, and the next step of the closest policy. Reports are read four at a time and each row fills in alone (`…` until then). A row opens to its policies: mode, agreed decisions with a bar (`4 of 20`), wrong calls, rollback drill and next step; policies with nothing counted fold under **No evidence yet (N)**. A refused binding shows as a word on the row and in full inside it. The policy catalog below links each reusable policy by what it allows and how many repositories use it |
 | `/policies/<owner>/<name>` | A repository's five tabs — **Policies** (default), **Decisions** (`?tab=decisions`), **Edit** (`?tab=edit`), **Skills** (`?tab=skills`), and **Suggestions** (`?tab=suggestions`). On **Policies**: one line when the repository is **Connected and valid**, else a chip per problem in words, a refused binding's field and fix, and the hardening readiness with who can see more. **Repository and merge settings** folds what serves it. Then a row per policy, the closest to going live first: what it merges in plain words, mode, progress, next step. It opens to the rest: raw patterns behind **Show raw file patterns**, statistics under **How sure is this?**, what blocks its promotion, each command with **Copy**. `#class-<policy>` opens one. Folds below say once what holds for every policy: the modes, **Workflows (N)**, **Protected paths (N)**, the factory's guardrails, how confidence is calculated ([light](/images/web-ui/policy-repository-1280-light.png), [dark](/images/web-ui/policy-repository-1280-dark.png)) |
 | `/policies/<owner>/<name>?tab=decisions` | The recent decisions, read when the tab opens, one row per pull request and ten at a time: its latest outcome (the others folded, with a link to everything recorded), policy (linked to its card), deciding criterion with measured files and lines (plus **Create approval rule** on human-held decisions), and age; and a field to open one pull request's timeline |
@@ -108,6 +109,21 @@ more, a repository's page has a search over their names and modes. Both show how
 `?status=`), so a filtered page can be shared; `/` focuses the field, except while you type in another
 one, and Escape clears it.
 
+### The Workflows page {#workflows-page}
+
+`/workflows` shows every workflow, one under the other: `quick`, `standard` and `careful`, then your own. Anyone
+signed in who can read one repository may open it. It needs a factory (`factoryURL`), and it changes nothing:
+workflows live in your platform's config ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})).
+
+| On a row | Means |
+|---|---|
+| **Default in acme/api**, or in several repositories | They run it when nothing names another workflow. Only the repositories you can read are counted and named |
+| `up to $5.10` | The most one task may spend. A repository can lower it (`workflow.budget`) |
+| A stage | Its model, its effort when one is set, and what it does: `splits into up to 4 parts`, `with code search`, `2 rounds`. The same stage is always in the same column |
+| A dashed stage | It runs only where a repository asks for it (`workflow.testFirst`) |
+| `yours` | Your platform's config sets it. The rest comes with Maku |
+| An arrow, or a sentence | Where a task goes when it fails. With neither, a person takes it |
+
 ### A policy's page, in words
 
 A policy's page opens with the sentence the factory builds about it: what it merges without you,
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -149,6 +149,9 @@ the hardening mode, whether routines can be saved from the UI, install notices,
 recommendation switches (so you can turn them on or off before any tip exists). **Accounts**
 links `/link/github` and `/link/slack`.
 
+`/workflows` shows what each workflow runs, stage by stage, which settings are yours, and where a failed
+task goes next ([reference]({{< relref "/docs/reference/web-ui-settings.md#workflows-page" >}})).
+
 {{< themed-img light="/images/web-ui/settings-env-1280-light.png" dark="/images/web-ui/settings-env-1280-dark.png" width="1280" height="800" alt="The System page: broker and factory versions, the install's environment and the linked accounts." >}}
 
 ## When something fails {#when-something-fails}
````

- [ ] **Step 6: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/workflows-page.test.ts test/workflow-words.test.ts test/surfaces.test.ts test/type-scale.test.ts test/contrast.test.ts test/vocabulary.test.ts && npm run build
```

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh && bash hack/names.sh
```

- [ ] **Step 7: Commit**

```bash
git add web/src web/test web/DESIGN.md internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): a page that shows what each workflow runs"
```

## Task 5: A stage opens its settings

**Files:**
- Modify: `web/src/workflows-page.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/reference/web-ui-settings.md`, `internal/humanapi/ui/dist/assets/app.js` and `app.css` (generated)
- Test: `web/test/workflows-page.test.ts`

**Interfaces:**
- Consumes: task 4's `Workflow`, `Stage` and `workflowCard`; `syncQuery(values: Record<string, string>)` and `readQuery(name)` from `web/src/query.ts`; `outLink(label, url)` from `web/src/links.ts`
- Produces, inside the module:
  - `stagePanel(w: Workflow, s: Stage): HTMLElement[]`: an open stage, first its settings, then how to change one
  - `settingsOf(s: Stage): [from: string | undefined, name: string, value: string][]`: one line for each setting
  - `toggle(w, s, box, panel)`: opens a stage in place of the one open in that row, or closes it
  - The address `/workflows?workflow=careful&stage=reviewer` opens a stage

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/workflows-page.test.ts
+++ b/web/test/workflows-page.test.ts
@@ -1,12 +1,15 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { readFileSync } from "node:fs";
+import { join } from "node:path";
 import { afterEach, describe, expect, it, vi } from "vitest";
 import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";
 
 const stage = (role: string, over: Partial<Stage> = {}): Stage =>
   ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
 const shipped = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
-const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped" } });
+const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped",
+  search: "shipped", stall: "shipped", stallSteps: "shipped", judge: "shipped" } });
 
 // A platform that changed two settings of standard, more of careful, and wrote a workflow of its own.
 const answer = (): Workflow[] => [
@@ -37,9 +40,15 @@ const page = async (body: unknown = { workflows: answer() }, status = 200) => {
   return { app, get };
 };
 const card = (app: HTMLElement, name: string) => app.querySelector<HTMLElement>(`.workflow[data-workflow="${name}"]`)!;
+// seen is the text of e that is on the screen.
+const seen = (e: Element) => {
+  const c = e.cloneNode(true) as Element;
+  c.querySelectorAll(".sr-only").forEach((x) => x.remove());
+  return c.textContent;
+};
 // boxes are a workflow's stages as a person reads them: the column, then each line.
 const boxes = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>(".stage")].map((s) =>
-  [Number(s.style.getPropertyValue("--column")), ...[...s.querySelectorAll(".stage-box > *")].map((line) => line.textContent)]);
+  [Number(s.style.getPropertyValue("--column")), ...[...s.querySelectorAll(".stage-box > *")].map(seen)]);
 
 afterEach(() => { history.replaceState(null, "", "/"); });
 
@@ -58,12 +67,12 @@ describe("the Workflows page", () => {
       [5, "Reviewer", "standard model", "2 rounds"],
     ]);
     const dashed = [...app.querySelectorAll(".stage[data-asked]")];
-    expect(dashed.map((s) => s.querySelector("strong")?.textContent)).toEqual(["Tests first"]);
+    expect(dashed.map((s) => seen(s.querySelector("strong")!))).toEqual(["Tests first"]);
   });
 
   it("marks what the platform wrote, once for a workflow of its own", async () => {
     const { app } = await page();
-    const marks = (name: string) => [...card(app, name).querySelectorAll(".yours")].map((m) => m.parentElement!.textContent);
+    const marks = (name: string) => [...card(app, name).querySelectorAll(".yours")].map((m) => seen(m.parentElement!));
     expect(marks("quick")).toEqual([]);
     expect(marks("standard")).toEqual(["Reviewer yours"]);
     expect(marks("careful")).toEqual(["up to $13.60 yours", "Planned first. yours", "Planner yours"]);
@@ -149,3 +158,79 @@ describe("the Workflows page", () => {
     await vi.waitFor(() => expect(get.mock.calls.filter(([path]) => String(path) === "/api/workflows")).toHaveLength(2));
   });
 });
+
+describe("a stage's settings", () => {
+  const box = (app: HTMLElement, workflow: string, role: string) => card(app, workflow).querySelector<HTMLButtonElement>(`.stage-box[data-stage="${role}"]`)!;
+  const panel = (app: HTMLElement, workflow: string) => card(app, workflow).querySelector<HTMLElement>(".stage-panel")!;
+  // rows are the open settings as a person reads them: the name, the value, and where it comes from.
+  const rows = (app: HTMLElement, workflow: string) => [...panel(app, workflow).querySelectorAll(".stage-settings > div")].map((r) => [...r.children].map((x) => x.textContent));
+
+  it("opens under its row, and says where each setting comes from", async () => {
+    const { app } = await page();
+    const reviewer = box(app, "standard", "reviewer");
+    expect(reviewer.textContent).toMatch(/^Reviewer in standard yours/); // which one, for a screen reader
+    expect([reviewer.getAttribute("aria-expanded"), panel(app, "standard").hidden]).toEqual(["false", true]);
+    reviewer.click();
+    expect([reviewer.getAttribute("aria-expanded"), panel(app, "standard").hidden]).toEqual(["true", false]);
+    expect(reviewer.getAttribute("aria-controls")).toBe(panel(app, "standard").id);
+    expect(panel(app, "standard").querySelector("h3")?.textContent).toBe("Reviewer in standard");
+    expect(rows(app, "standard")).toEqual([
+      ["Model", "gemini-standard", "yours"],
+      ["On private code", "tier-frontier", "providers read public code only"],
+      ["Effort", "medium", "yours"],
+      ["Rounds", "2", "shipped"],
+    ]);
+  });
+
+  it.each<[string, string, string[][]]>([
+    ["quick", "implementer", [["Model", "standard model (agent-default)", "follows the budget"], ["Effort", "high", "the agent's own"], ["Your checks", "on", "shipped"],
+      ["Code search", "off", "shipped"], ["If it stalls", "ends after 80 steps without a commit", "shipped"], ["Judge", "none", "shipped"]]],
+    ["careful", "scoper", [["Model", "light model (tier-light)", "yours"], ["Effort", "low", "shipped"], ["Splits", "into up to 4 parts", "shipped"]]],
+    ["careful", "tester", [["Model", "standard model (agent-default)", "follows the budget"], ["Effort", "high", "the agent's own"], ["Runs", "only where a repository asks", "shipped"]]],
+    ["careful", "judge", [["Model", "light model (tier-light)", "shipped"], ["Rounds", "2", "shipped"]]],
+  ])("shows every setting of the %s %s", async (workflow, role, want) => {
+    const { app } = await page();
+    box(app, workflow, role).click();
+    expect(rows(app, workflow)).toEqual(want);
+  });
+
+  it("says a stall rule is the platform's when its number of steps is, and what a setting turned off means", async () => {
+    const from = { ...implementer.from, checks: "yours", stallSteps: "yours" };
+    const { app } = await page({ workflows: [{ ...answer()[0], stages: [stage("scoper", { from: { split: "yours" } }), { ...implementer, checks: false, stallSteps: 0, from }] }] });
+    box(app, "quick", "implementer").click();
+    expect(rows(app, "quick").filter((r) => r[2] === "yours")).toEqual([["Your checks", "off", "yours"], ["If it stalls", "goes on", "yours"]]);
+    box(app, "quick", "scoper").click();
+    expect(rows(app, "quick")).toEqual([["Splits", "never", "yours"]]);
+  });
+
+  it("says where to change one, on a page of the docs that has it", async () => {
+    const { app } = await page();
+    box(app, "careful", "reviewer").click();
+    expect(panel(app, "careful").querySelector(".stage-change")?.textContent).toBe("To change a setting, write it under workflows.careful in your platform's config. Docs ↗");
+    expect(panel(app, "careful").querySelector("a")?.getAttribute("href")).toBe("https://maku.build/docs/reference/config/#change-a-shipped-workflow");
+    expect(readFileSync(join(__dirname, "../../website/content/docs/reference/config.md"), "utf8")).toContain("\n## Change a shipped workflow\n");
+  });
+
+  it("keeps one stage open in each workflow, and the last one in the address", async () => {
+    history.replaceState(null, "", "/workflows");
+    const { app } = await page();
+    const open = () => [...app.querySelectorAll<HTMLElement>('.stage-box[aria-expanded="true"]')].map((b) => b.dataset.stage);
+    const linked = () => [...app.querySelectorAll<HTMLElement>(".workflow[data-linked]")].map((c) => c.dataset.workflow);
+    box(app, "careful", "scoper").click();
+    box(app, "careful", "judge").click();
+    expect([open(), linked(), location.search]).toEqual([["judge"], ["careful"], "?workflow=careful&stage=judge"]);
+    box(app, "quick", "implementer").click();
+    expect([open(), linked(), location.search]).toEqual([["implementer", "judge"], ["quick"], "?workflow=quick&stage=implementer"]);
+    box(app, "quick", "implementer").click();
+    expect([open(), linked(), location.search]).toEqual([["judge"], [], ""]);
+    expect(panel(app, "quick").hidden).toBe(true);
+  });
+
+  it("opens the stage its address names", async () => {
+    history.replaceState(null, "", "/workflows?workflow=careful&stage=reviewer");
+    const { app } = await page();
+    expect(panel(app, "careful").querySelector("h3")?.textContent).toBe("Reviewer in careful");
+    expect(document.activeElement).toBe(box(app, "careful", "reviewer"));
+    expect(location.search).toBe("?workflow=careful&stage=reviewer");
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/workflows-page.test.ts
```

Expected: 9 failed, 13 passed. The first says `Cannot read properties of null (reading 'textContent')`: a stage is not a button yet.

- [ ] **Step 3: Open a stage under its row**

````diff
--- a/web/src/workflows-page.ts
+++ b/web/src/workflows-page.ts
@@ -9,7 +9,8 @@ import { el } from "./controls";
 import { plural, usd } from "./format";
 import { icon } from "./icons";
 import { INTROS } from "./intros";
-import { readQuery } from "./query";
+import { outLink } from "./links";
+import { readQuery, syncQuery } from "./query";
 import { repositoryHref } from "./repository-page";
 import { failed, settingsFrame, type CatalogueProfile } from "./settings";
 import { read } from "./settings-api";
@@ -36,12 +37,13 @@ export interface Workflow extends Pick<CatalogueProfile, "stepUp" | "stepUpCeili
 const COLUMNS = new Map([["scoper", 1], ["tester", 2], ["implementer", 3], ["triager", 3], ["judge", 4], ["reviewer", 5]]);
 const columnOf = (s: Stage): number => COLUMNS.get(s.role) ?? 4;
 
+const CHANGE_DOCS = "https://maku.build/docs/reference/config/#change-a-shipped-workflow";
+
 const line = (text: string) => el("span", { textContent: text });
 
-// marked is parts, and the mark of what the platform wrote when yours.
-function marked(yours: boolean, ...parts: (string | Node)[]): (string | Node)[] {
-  return yours ? [...parts, " ", el("span", { className: "yours", textContent: "yours" })] : parts;
-}
+// mark is the sign of what the platform wrote, and marked is parts with it when yours.
+const mark = () => el("span", { className: "yours", textContent: "yours" });
+const marked = (yours: boolean, ...parts: (string | Node)[]): (string | Node)[] => yours ? [...parts, " ", mark()] : parts;
 
 // modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
 function modelWords(s: Stage): string {
@@ -62,19 +64,75 @@ function does(s: Stage, before: Stage[]): string {
   ].filter(Boolean).join(", ");
 }
 
-function stageItem(s: Stage, before: Stage[], own: boolean): HTMLLIElement {
+// stageItem is one stage of w: a button that opens its settings in panel.
+function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement): HTMLLIElement {
   const li = el("li", { className: "stage" });
   li.style.setProperty("--column", String(columnOf(s)));
   if (s.when) li.dataset.asked = "";
   if (before.some((b) => columnOf(b) === columnOf(s))) li.dataset.below = ""; // under the one that has its column
-  const box = el("div", { className: "stage-box" });
+  const box = el("button", { className: "stage-box", type: "button" });
+  box.dataset.stage = s.role;
+  box.setAttribute("aria-expanded", "false");
+  box.setAttribute("aria-controls", panel.id);
+  box.onclick = () => toggle(w, s, box, panel);
   const name = el("strong");
-  name.append(...marked(!own && Object.values(s.from).includes("yours"), stageName(s.role)));
+  name.append(...marked(w.from.stages !== "yours" && Object.values(s.from).includes("yours"), stageName(s.role),
+    el("span", { className: "sr-only", textContent: ` in ${w.name}` })));
   box.append(name, line([modelWords(s), s.from.effort === "agent" ? "" : s.effort].filter(Boolean).join(", ")), line(does(s, before)));
   li.append(box);
   return li;
 }
 
+// ORIGINS are the words for where a setting comes from; "yours" has its mark, and "shipped" says itself.
+const ORIGINS: Record<string, string> = { budget: "follows the budget", agent: "the agent's own", private: "providers read public code only" };
+
+// settingsOf is what may be set on a stage: where it comes from, its name here and its value. One the stage does not
+// take comes from nowhere.
+function settingsOf(s: Stage): [from: string | undefined, name: string, value: string][] {
+  const judge = s.role === "judge", words = modelWords(s), onOff = (on?: boolean) => on ? "on" : "off";
+  return [
+    [judge ? s.from.judge : s.from.model, "Model", words === s.model ? words : `${words} (${s.model})`],
+    [s.privateModel && "private", "On private code", s.privateModel ?? ""],
+    [s.from.effort, "Effort", s.effort ?? ""],
+    [s.from.split, "Splits", s.maxParts ? `into up to ${s.maxParts} parts` : "never"],
+    [s.from.when, "Runs", s.when ? "only where a repository asks" : "always"],
+    [s.from.checks, "Your checks", onOff(s.checks)],
+    [s.from.search, "Code search", onOff(s.search)],
+    [s.from.stallSteps === "yours" ? "yours" : s.from.stall, "If it stalls", s.stallSteps ? `ends after ${s.stallSteps} steps without a commit` : "goes on"],
+    [judge ? undefined : s.from.judge, "Judge", "none"], // one that is on is a stage of its own
+    [s.from.maxRounds, "Rounds", String(s.rounds ?? 0)],
+  ];
+}
+
+// stagePanel is stage s of w, open under its row: its settings, and how to change one.
+function stagePanel(w: Workflow, s: Stage): HTMLElement[] {
+  const list = el("dl", { className: "stage-settings" });
+  for (const [from, name, value] of settingsOf(s)) {
+    if (!from) continue;
+    const row = el("div"), at = el("dd", { className: "stage-from" });
+    at.append(from === "yours" ? mark() : ORIGINS[from] ?? from);
+    row.append(el("dt", { textContent: name }), el("dd", { textContent: value }), at);
+    list.append(row);
+  }
+  const facts = el("div"), change = el("p", { className: "stage-change" });
+  facts.append(el("h3", { className: "stage-title", textContent: `${stageName(s.role)} in ${w.name}` }), list);
+  change.append("To change a setting, write it under ", el("code", { textContent: `workflows.${w.name}` }), " in your platform's config. ", outLink("Docs", CHANGE_DOCS));
+  return [facts, change];
+}
+
+// toggle opens stage s of w under its row, in place of the one open there, or closes it. The address names the last one
+// opened, and its workflow is the marked one.
+function toggle(w: Workflow, s: Stage, box: HTMLElement, panel: HTMLElement): void {
+  const on = box.getAttribute("aria-expanded") !== "true";
+  const card = panel.closest<HTMLElement>(".workflow")!;
+  for (const b of card.querySelectorAll(".stage-box")) b.setAttribute("aria-expanded", String(on && b === box));
+  panel.replaceChildren(...(on ? stagePanel(w, s) : []));
+  panel.hidden = !on;
+  for (const c of card.parentElement!.querySelectorAll(".workflow")) c.toggleAttribute("data-linked", on && c === card);
+  syncQuery({ workflow: on ? w.name : "", stage: on ? s.role : "" });
+  if (on) panel.scrollIntoView?.({ block: "nearest" });
+}
+
 // defaultIn names where a workflow runs when nothing names another: the one repository, or how many and their list.
 function defaultIn(repositories: string[]): Node[] {
   const link = (repository: string, label: string | Node) => {
@@ -112,25 +170,25 @@ function arrow(w: Workflow, below: string | undefined): string {
   return w.escalation?.outOfBudget === below && w.escalation.notConverged === below ? "if it runs out of budget or rounds" : "";
 }
 
-// workflowCard is one workflow's row: its name and what it may spend, its stages, and under them where a failed task
-// goes when that is not the workflow below.
+// workflowCard is one workflow's row: its name and what it may spend, its stages, where a failed task goes when that is
+// not the workflow below, and under them the stage that is open.
 function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
-  const own = w.from.stages === "yours";
   const card = el("section", { className: "workflow" });
   card.dataset.workflow = w.name;
   const top = el("div", { className: "workflow-top" });
   const what = el("span", { className: "workflow-what" }), cost = el("span", { className: "workflow-cost" });
   if (w.description) what.append(...marked(wrote(w, "description"), w.description));
   cost.append(...marked(wrote(w, "budget"), "up to ", el("strong", { textContent: usd(w.ceilingUSD * 1e6) })));
-  top.append(...marked(own, el("h2", { textContent: w.name })), cost, ...defaultIn(w.defaultIn ?? []), what);
+  top.append(...marked(w.from.stages === "yours", el("h2", { textContent: w.name })), cost, ...defaultIn(w.defaultIn ?? []), what);
   card.append(top);
   const stages = w.stages ?? [];
+  const panel = el("div", { className: "stage-panel", id: `stage-of-${w.name}`, hidden: true });
   if (stages.length) {
     const ol = el("ol", { className: "workflow-line" });
     const columns = stages.map(columnOf); // the line that joins the boxes goes from the first column to the last
     ol.style.setProperty("--first", String(Math.min(...columns)));
     ol.style.setProperty("--last", String(Math.max(...columns) + 1));
-    ol.append(...stages.map((s, i) => stageItem(s, stages.slice(0, i), own)));
+    ol.append(...stages.map((s, i) => stageItem(w, s, stages.slice(0, i), panel)));
     card.append(ol);
   } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
   const next = nextWorkflow(w);
@@ -139,6 +197,7 @@ function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
     p.append(...marked(wrote(w, ...NEXT), next));
     card.append(p);
   }
+  card.append(panel);
   return card;
 }
 
@@ -158,11 +217,12 @@ function page(workflows: Workflow[]): Node[] {
   }
   if (!out.some((e) => e.querySelector(".yours"))) return out;
   const legend = el("p", { className: "workflow-legend" });
-  legend.append(...marked(true).slice(1), " marks a setting from your platform's config. The rest comes with Maku.");
+  legend.append(mark(), " marks a setting from your platform's config. The rest comes with Maku.");
   return [legend, ...out];
 }
 
-// mountWorkflows renders the page. Its address may name a workflow: /workflows?workflow=careful.
+// mountWorkflows renders the page. Its address may name a workflow, and a stage to open:
+// /workflows?workflow=careful&stage=reviewer.
 export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
   const main = settingsFrame(app, "Workflows", "/system", theme, get,
     { crumbs: [{ label: "System", href: "/system" }, { label: "Workflows" }], intro: INTROS.workflows });
@@ -176,4 +236,7 @@ export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch
   if (!linked) return;
   linked.dataset.linked = "";
   linked.scrollIntoView?.({ block: "start" });
+  const box = [...linked.querySelectorAll<HTMLElement>(".stage-box")].find((b) => b.dataset.stage === readQuery("stage"));
+  box?.click();
+  box?.focus({ preventScroll: true });
 }
````

- [ ] **Step 4: Give it its look, and say it in the reader page**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -354,7 +354,7 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
   `Expired` in bold `--warning-foreground`: a word plus a tone, never the tone alone.
 - **Hover:** a link card (settings home) fades a raised layer in behind its text and lifts 1 px.
 - **Selected:** the 1 px border turns `--primary`. Today only the policy or the workflow a link points at
-  (`.class-card:target`, or `data-linked` once the page drew it) is selectable.
+  (`.class-card:target`, or `data-linked` once the page drew it) and a workflow's open stage are selectable.
 - **Internal Padding:** 16 px (`--space-4`). A tool row keeps its dense 6 px / 10 px summary.
 
 ### A row with acts
@@ -369,7 +369,8 @@ boxes on the page's surface (`.stage-box`, 6 px corners), each in the column its
 one hairline runs behind them. Dashed is a stage that runs only where a repository asks for it, and its text
 says so. **yours**, in mono and the link's colour, marks what the platform's config sets; a workflow that is
 all the platform's wears it once, beside its name. The arrow between two cards is where a failed task goes.
-At 900 px and below the boxes stack in one column.
+At 900 px and below the boxes stack in one column. A box is a button: it opens its stage at the foot of the
+card, on the page's surface (`.stage-panel`), one in each card, and a 10 % blue tint marks it.
 
 ### Inputs / Fields
 - **Label:** always visible, 8 px from its control (`labelled`, `label.field`). A placeholder is an
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -247,7 +247,7 @@ summary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }
    kicker. The rules below keep each one's colour. The settings dt keeps the body's leading, so it
    sits on its value's line. */
 .rooms th, .page-header .fact-label, .policy-header dt, .workflow-label, .brief-kind, .t-sec,
-.controls h2, .controls .group-room > summary, .controls .group-label, .shots-head {
+.controls h2, .controls .group-room > summary, .controls .group-label, .shots-head, .settings .stage-title {
   font: 500 var(--text-eyebrow)/var(--leading-eyebrow) var(--font-mono); text-transform: uppercase; letter-spacing: 0.08em;
 }
 .waiting, .closed, .mark-text, .sys, .hint, .approval-meta, .run-status-words { text-wrap: pretty; }
@@ -2879,12 +2879,24 @@ a.workflow-default { display: inline-flex; align-items: center; min-height: var(
 .workflow-line { position: relative; display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); grid-auto-flow: row dense; gap: 12px 24px; margin: 0; padding: 0; list-style: none; }
 .workflow-line::before { content: ""; position: absolute; inset: 50% 0 auto; grid-row: 1 / 2; grid-column: var(--first) / var(--last); border-top: 1px solid var(--border); }
 .stage { position: relative; display: grid; grid-column: var(--column); }
-.stage-box { display: grid; align-content: start; padding: 8px 12px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--muted); color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
+.stage-box { display: grid; align-content: start; justify-items: start; padding: 8px 12px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--muted); color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); text-align: left; overflow-wrap: anywhere; }
+.stage-box[aria-expanded="true"] { border-color: var(--primary); background: color-mix(in srgb, var(--primary) 10%, var(--card)); }
 .stage-box strong { color: var(--foreground); font-size: var(--text-body); line-height: var(--leading-body); }
 .stage[data-asked] .stage-box { border-style: dashed; }
 /* The short line up to the box above: a second one in a column and, in one column, each one. */
 .stage::before { position: absolute; bottom: 100%; left: 24px; height: 12px; border-left: 1px solid var(--border); }
 .stage[data-below]::before { content: ""; }
+/* The open stage: the foot of its card, on the page's surface. */
+.stage-panel { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap: var(--space-4) var(--space-8); margin: var(--space-4) calc(-1 * var(--space-4)) calc(-1 * var(--space-4)); padding: var(--space-4);
+  border-top: 1px solid var(--border); border-radius: 0 0 calc(var(--radius-md) - 1px) calc(var(--radius-md) - 1px); background: var(--muted); }
+.stage-panel[hidden] { display: none; }
+.settings .stage-title { margin: 0 0 var(--space-2); color: var(--muted-foreground); overflow-wrap: anywhere; }
+.stage-settings { display: grid; grid-template-columns: max-content auto minmax(max-content, 1fr); align-items: baseline; gap: 4px var(--space-4); margin: 0; }
+.stage-settings > div { display: contents; }
+.stage-settings dd { margin: 0; min-width: 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
+.stage-settings :is(dt, .stage-from), .stage-change { color: var(--muted-foreground); }
+.stage-from, .stage-change { font-size: var(--text-small); }
+.stage-change { margin: 0; }
 @media (max-width: 900px) { /* five columns need more than a tablet held upright */
   .workflow-cost { order: 0; }
   .workflow-what { flex-basis: 100%; }
@@ -2892,4 +2904,9 @@ a.workflow-default { display: inline-flex; align-items: center; min-height: var(
   .workflow-line::before { display: none; }
   .stage { grid-column: 1; }
   .stage + .stage::before { content: ""; }
+  .stage-panel { grid-template-columns: minmax(0, 1fr); }
+}
+@media (max-width: 640px) {
+  .stage-settings { grid-template-columns: max-content minmax(0, 1fr); }
+  .stage-settings .stage-from { grid-column: 2; margin-bottom: 4px; }
 }
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -124,6 +124,16 @@ workflows live in your platform's config ([Change a shipped workflow]({{< relref
 | `yours` | Your platform's config sets it. The rest comes with Maku |
 | An arrow, or a sentence | Where a task goes when it fails. With neither, a person takes it |
 
+Click a stage to open its settings under the row, each with where it comes from. The address keeps the last one you
+opened (`/workflows?workflow=careful&stage=reviewer`).
+
+| Comes from | Means |
+|---|---|
+| `yours` | Your platform's config |
+| `shipped` | Maku |
+| `follows the budget` | Nothing names a model: the workflow's budget gives its size |
+| `the agent's own` | Nothing sets an effort: the coding agent uses its own |
+
 ### A policy's page, in words
 
 A policy's page opens with the sentence the factory builds about it: what it merges without you,
````

- [ ] **Step 5: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/workflows-page.test.ts test/surfaces.test.ts test/type-scale.test.ts test/polish.test.ts && npm run build
```

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh && bash hack/names.sh
```

- [ ] **Step 6: Look at it**

Make a throwaway page. Do not commit it.

`web/preview/workflows.ts`:

```ts
import { initTheme } from "../src/theme";
import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";

const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped",
  search: "shipped", stall: "shipped", stallSteps: "shipped", judge: "shipped" } });
const reviewer = stage("reviewer", { tier: "frontier", model: "tier-frontier", rounds: 2, from: { model: "budget", effort: "agent", maxRounds: "shipped" } });
const from = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
const own = { description: "yours", budget: "yours", stages: "yours" };
const workflows: Workflow[] = [
  { name: "quick", description: "One implementer. For changes a check can verify.", ceilingUSD: 5.1, stepUp: "standard", stepUpCeilingUSD: 5.1, from, stages: [implementer] },
  { name: "standard", description: "An implementer and a reviewer. The default.", ceilingUSD: 5.1, stepUp: "careful", stepUpCeilingUSD: 13.6, from,
    defaultIn: ["acme/docs", "acme/web"],
    stages: [implementer, { ...reviewer, model: "gemini-standard", privateModel: "tier-frontier", effort: "medium", from: { model: "yours", effort: "yours", maxRounds: "shipped" } }] },
  { name: "careful", description: "Planned first, with stronger reviewers.", ceilingUSD: 13.6, from, defaultIn: ["acme/api"], stages: [
    stage("scoper", { tier: "frontier", model: "tier-frontier", effort: "low", maxParts: 4, from: { model: "budget", effort: "yours", split: "shipped" } }),
    stage("tester", { tier: "frontier", model: "tier-frontier", when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } }),
    { ...implementer, tier: "frontier", model: "tier-frontier", search: true },
    { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } },
    { ...reviewer, tier: "standard", model: "agent-default" }] },
  { name: "thorough", description: "Two reviews, one for security.", ceilingUSD: 13.6, from: own, stages: [
    { ...implementer, from: { ...implementer.from, checks: "yours" } },
    stage("security-reviewer", { model: "gemini-standard", rounds: 1, from: { model: "yours", effort: "agent", maxRounds: "yours" } }), reviewer] },
];
const get = (async (path: RequestInfo | URL) => String(path) === "/api/workflows"
  ? new Response(JSON.stringify({ workflows })) : new Response("{}", { status: 404 })) as typeof fetch;
void mountWorkflows(document.getElementById("app")!, get, initTheme());
```

```bash
cd web
cat > preview/workflows.html <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/src/app.css">
<body><div id="app"></div><script type="module" src="/preview/workflows.js"></script></body>
</html>
HTML
npx esbuild preview/workflows.ts --bundle --format=esm --target=es2022 --outdir=preview
node preview/serve.mjs   # then open http://127.0.0.1:4180/preview/workflows.html
```

Check in light, in dark and at 390 px:

- The implementer is in the same column in all four rows, and "Tests first" is dashed.
- Two arrows say "if it fails", and none leaves `careful`.
- A click on the reviewer of `standard` opens four lines under the row, and the address names it. A second click closes it.
- At 390 px the stages stack, a tapped stage opens in view, and nothing scrolls sideways.
- `?workflow=thorough&stage=security-reviewer` opens that stage and puts the focus on it.

Then stop the server and remove the three files:

```bash
rm web/preview/workflows.ts web/preview/workflows.html web/preview/workflows.js
```

- [ ] **Step 7: Commit**

```bash
git add web/src web/test web/DESIGN.md internal/humanapi/ui/dist website/content/docs/reference/web-ui-settings.md
git commit -m "feat(web): open a stage to see where each setting comes from"
```

## Task 6: The ways in

The page opens from System, from a repository's Workflows section and from the workflow's name in a room (WP6).

**Files:**
- Modify: `internal/humanapi/install.go`, `web/src/install-banner.ts`, `web/src/settings.ts`, `web/src/repository-page.ts`, `web/src/profile.ts`, `web/preview/settings.ts` (the System page's canned answer), `website/content/docs/reference/api.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/use/interfaces/web-ui.md`, `internal/humanapi/ui/dist/assets/app.js` (generated)
- Test: `internal/humanapi/install_test.go`, `web/test/settings.test.ts`, `web/test/repository-page.test.ts`, `web/test/profile.test.ts`

**Interfaces:**
- Consumes: task 4's address `/workflows?workflow=<name>`
- Produces: `capabilities.workflows` in `GET /api/install`, `true` with a factory; `InstallCapabilities.workflows?: boolean` in the browser

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/install_test.go
+++ b/internal/humanapi/install_test.go
@@ -44,6 +44,7 @@ type decodedInstall struct {
 		Policies       bool `json:"policies"`
 		ApprovalMemory bool `json:"approvalMemory"`
 		Skills         bool `json:"skills"`
+		Workflows      bool `json:"workflows"`
 	} `json:"capabilities"`
 }
 
@@ -103,7 +104,7 @@ func TestInstallUnsafeIsShownToEverySignedInHuman(t *testing.T) {
 			if got.Environment.Factory != nil {
 				t.Fatalf("unexpected factory env without FactoryInstall: %+v", got.Environment.Factory)
 			}
-			if got.Capabilities == nil || got.Capabilities.Routines || got.Capabilities.Policies || got.Capabilities.ApprovalMemory || got.Capabilities.Skills {
+			if got.Capabilities == nil || got.Capabilities.Routines || got.Capabilities.Policies || got.Capabilities.ApprovalMemory || got.Capabilities.Skills || got.Capabilities.Workflows {
 				t.Fatalf("default capabilities must be all false, got %+v", got.Capabilities)
 			}
 		})
@@ -119,6 +120,7 @@ func TestInstallReportsServerCapabilities(t *testing.T) {
 		Grants:         &memGrants{},
 		Skills:         &memSkillStore{},
 		SkillCatalogue: memSkillCatalogue{},
+		Stages:         &fakeWorkflows{},
 	}
 	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/install", nil)
 	req.Header.Set("X-Test-User", "alice")
@@ -128,7 +130,7 @@ func TestInstallReportsServerCapabilities(t *testing.T) {
 		t.Fatalf("%d %s", rec.Code, rec.Body)
 	}
 	got := decodeInstall(t, rec.Body.String())
-	if got.Capabilities == nil || !got.Capabilities.Routines || !got.Capabilities.Policies || !got.Capabilities.ApprovalMemory || !got.Capabilities.Skills {
+	if got.Capabilities == nil || !got.Capabilities.Routines || !got.Capabilities.Policies || !got.Capabilities.ApprovalMemory || !got.Capabilities.Skills || !got.Capabilities.Workflows {
 		t.Fatalf("capabilities %+v, want all true", got.Capabilities)
 	}
 }
--- a/web/test/profile.test.ts
+++ b/web/test/profile.test.ts
@@ -14,6 +14,7 @@ test("the workflow card is open and says why and how much", () => {
   }, { nodes: [] });
   expect(card.tagName).toBe("SECTION");
   expect(card.textContent).toContain("standard · this repository's default");
+  expect(card.querySelector(".workflow-value a")?.outerHTML).toBe('<a href="/workflows?workflow=standard">standard</a>'); // its row on the Workflows page
   expect(card.textContent).toContain("implementer → reviewer → CI → merge gate");
   expect(card.textContent).toContain("up to $5.10");
   expect(card.querySelector(":scope > .workflow-head")!.textContent).not.toMatch(/treatment|control|labeled|tier/);
--- a/web/test/repository-page.test.ts
+++ b/web/test/repository-page.test.ts
@@ -187,8 +187,9 @@ describe("what holds for every policy", () => {
     expect(folds.map((d) => [d.querySelector("summary")!.textContent, d.open])).toEqual([["What the modes mean", false], ["Workflows (1)", false], ["Protected paths (3)", false],
       ["Factory guardrails", false], ["How confidence is calculated", false]]);
     expect(folds[1].querySelector("b")).toBeNull(); // a maintainer's text is text
-    expect(folds[1].querySelector("p")!.textContent).toBe("Default workflow: standard, from .github/maku.yaml");
-    expect(folds[1].lastElementChild!.textContent).toBe("A task whose workflow you picked asks before it moves.");
+    expect([...folds[1].children].filter((c) => c.tagName === "P").map((p) => p.textContent)).toEqual(["Default workflow: standard, from .github/maku.yaml",
+      "A task whose workflow you picked asks before it moves.", "See each setting, and where it comes from"]);
+    expect([...folds[1].querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["/workflows"]);
     expect(folds[2].textContent).toContain("docs-links also refuses these.");
     expect([...app.querySelectorAll(".class-card")].some((c) => c.textContent!.includes("One agent") || c.textContent!.includes("^secrets/"))).toBe(false);
   });
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -361,6 +361,18 @@ describe("the system page", () => {
     expect([...legacy.querySelectorAll("section.settings-accounts a")].map((a) => a.getAttribute("href"))).toEqual(["/link/github", "/link/slack"]);
   });
 
+  it("leads to the Workflows page where there is one: no header link does", async () => {
+    const hrefs = async (capabilities?: Record<string, boolean>) => {
+      const app = document.createElement("div");
+      await mountSettings(app, "/system", fakeFetch({ "/api/install": { unsafe: [], version: "v0.70.0", capabilities } }));
+      expect([...app.querySelectorAll(".page-header a")].map((a) => a.getAttribute("href"))).not.toContain("/workflows");
+      return [...app.querySelectorAll("main a.settings-card")].map((a) => a.getAttribute("href"));
+    };
+    expect(await hrefs({ workflows: true })).toEqual(["/workflows", "/link/github", "/link/slack"]);
+    expect(await hrefs({ workflows: false })).toEqual(["/link/github", "/link/slack"]);
+    expect(await hrefs()).toEqual(["/link/github", "/link/slack"]); // a broker that predates it
+  });
+
   it("says who is signed in, and whether GitHub is linked", async () => {
     const said = async (me: unknown) => {
       const app = document.createElement("div");
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/humanapi -run TestInstall -count=1
```

```bash
cd web && npx vitest run test/settings.test.ts test/repository-page.test.ts test/profile.test.ts
```

Expected: `Workflows:false}, want all true`, then 3 failed tests, one for each way in.

- [ ] **Step 3: Say that there is a page**

````diff
--- a/internal/humanapi/install.go
+++ b/internal/humanapi/install.go
@@ -51,6 +51,8 @@ type installCapabilities struct {
 	Projects bool `json:"projects"`
 	// Recommendations is stage-1 advice: on unless human.recommendations.enabled is false.
 	Recommendations bool `json:"recommendations"`
+	// Workflows is the Workflows page: on with a factory.
+	Workflows bool `json:"workflows"`
 }
 
 type installEnvironment struct {
@@ -163,6 +165,7 @@ func (s *Server) install(w http.ResponseWriter, r *http.Request) {
 			Skills:          s.skillsEnabled(),
 			Projects:        s.Projects != nil,
 			Recommendations: s.Advice != nil,
+			Workflows:       s.Stages != nil,
 		},
 	})
 }
--- a/web/src/install-banner.ts
+++ b/web/src/install-banner.ts
@@ -14,6 +14,7 @@ export interface InstallCapabilities {
   approvalMemory?: boolean;
   skills?: boolean;
   recommendations?: boolean;
+  workflows?: boolean; // the Workflows page, /workflows
 }
 
 export interface InstallBrokerEnv {
````

- [ ] **Step 4: Link to it from the three places**

````diff
--- a/web/preview/settings.ts
+++ b/web/preview/settings.ts
@@ -37,7 +37,7 @@ const answers: Record<string, unknown> = {
       broker: { version: "v0.59.0-rc.2", namespace: "agent-system", authMode: "oidc" },
       factory: { reachable: true, version: "v0.59.0-rc.2", name: "preview", namespace: "agent-system", defaultHarness: "opencode", policyStage: "manage", hardening: "enforce", routinesUIWrite: true },
     },
-    capabilities: { routines: true, policies: true, approvalMemory: true, skills: true },
+    capabilities: { routines: true, policies: true, approvalMemory: true, skills: true, workflows: true },
   },
 };
 const get = (async (url: string) => {
--- a/web/src/profile.ts
+++ b/web/src/profile.ts
@@ -95,10 +95,10 @@ export function pathWords(p: { done: string[]; rest: string[] }, results: Record
   return parts.join(" \u00b7 ");
 }
 
-function cardRow(label: string, value: string | Node): HTMLElement {
+function cardRow(label: string, ...value: (string | Node)[]): HTMLElement {
   const row = el("div", { className: "workflow-row" });
   const val = el("span", { className: "workflow-value" });
-  val.append(value);
+  val.append(...value);
   row.append(
     el("span", { className: "workflow-label", textContent: label }),
     val,
@@ -139,7 +139,7 @@ export function workflowCard(
   section.dataset.block = "profile";
 
   const head = el("div", { className: "workflow-head" });
-  head.append(cardRow("Workflow", `${profile.name} \u00b7 ${reasonOf(profile)}`));
+  head.append(cardRow("Workflow", el("a", { href: `/workflows?workflow=${encodeURIComponent(profile.name)}`, textContent: profile.name }), ` \u00b7 ${reasonOf(profile)}`));
 
   if (routineLink) {
     head.append(cardRow("Routine", el("a", {
--- a/web/src/repository-page.ts
+++ b/web/src/repository-page.ts
@@ -458,8 +458,13 @@ function sharedFolds(page: RepositoryPage): HTMLElement[] {
     return s;
   })))];
   const workflows = workflowLines(page.catalogue), picked = pickedWorkflow(Object.values(page.catalogue?.profiles ?? {}));
-  if (workflows.length) out.push(fold("repository-workflows", `Workflows (${workflows.length})`, ...defaultWorkflowLine(page.catalogue), list("workflow-list", workflows),
-    ...(picked ? [el("p", picked)] : [])));
+  if (workflows.length) {
+    const all = el("p"), a = el("a", "See each setting, and where it comes from");
+    a.href = "/workflows";
+    all.append(a);
+    out.push(fold("repository-workflows", `Workflows (${workflows.length})`, ...defaultWorkflowLine(page.catalogue), list("workflow-list", workflows),
+      ...(picked ? [el("p", picked)] : []), all));
+  }
   const { protectedFiles, ...guardrails } = r.guardrails;
   const everywhere = Array.isArray(protectedFiles) ? protectedFiles as string[] : [];
   const added = (r.bindings ?? []).filter((b) => b.parameters.protectedFiles?.length);
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -334,7 +334,7 @@ export function readRecent(repository: string, get: typeof fetch): Promise<Recen
   return read<Recent>(`/api/policy/repositories/${repository}/decisions`, get).catch(() => undefined);
 }
 
-function accountCard(href: string, title: string, purpose: string): HTMLAnchorElement {
+function pageCard(href: string, title: string, purpose: string): HTMLAnchorElement {
   const a = link(href, "");
   a.className = "settings-card";
   const h3 = el("h3");
@@ -377,13 +377,21 @@ export function accountsSection(who?: HTMLElement): HTMLElement {
   h2.id = "settings-accounts-heading";
   const cards = el("div", undefined, "settings-cards");
   cards.append(
-    accountCard("/link/github", "GitHub account", "Link your GitHub account so Maku can verify repository permissions and attribute actions."),
-    accountCard("/link/slack", "Slack account", "Link your Slack account to start tasks, receive updates, and approve runs from Slack."),
+    pageCard("/link/github", "GitHub account", "Link your GitHub account so Maku can verify repository permissions and attribute actions."),
+    pageCard("/link/slack", "Slack account", "Link your Slack account to start tasks, receive updates, and approve runs from Slack."),
   );
   sec.append(h2, ...(who ? [who] : []), cards);
   return sec;
 }
 
+// workflowsSection leads to the Workflows page, which has no link in the header (WP6).
+function workflowsSection(): HTMLElement {
+  const sec = el("section"), cards = el("div", undefined, "settings-cards");
+  cards.append(pageCard("/workflows", "Every workflow, stage by stage", "See what each one runs, which settings are yours, and where a failed task goes next."));
+  sec.append(el("h2", "Workflows"), cards);
+  return sec;
+}
+
 const INSTALL_NOTICE_LABELS: Record<string, string> = {
   unsafe_allow_runc: "unsandboxed runs (runc)",
   network_policy_none: "network policies off",
@@ -495,6 +503,7 @@ async function systemPage(app: HTMLElement, get: typeof fetch, theme?: ThemeCont
   const envSec = install ? environmentSection(install) : undefined;
   if (envSec) nodes.push(envSec);
   else if (!install) nodes.push(renderFetchError("What is installed could not be read.", () => void systemPage(app, get, theme)));
+  if (install?.capabilities?.workflows) nodes.push(workflowsSection());
   nodes.push(accountsSection(who));
   if (install?.capabilities?.recommendations) {
     try {
````

- [ ] **Step 5: Say it in the reader pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -595,7 +595,7 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `POST /api/rooms` | `{"dataClass": "public", "repository": "Smana/cloud-native-ref"}` → `201 {"id": "…"}`: a new room owned and driven by the caller, any agents member, on a `repository` they can read (room access). `400` for another data class, a missing or malformed repository, an unknown field or a principal the Room CRD would refuse, `404` for a repository the caller cannot read or the factory App cannot see (missing, or the App not installed), `409` when a Room of the generated id exists, `429` past the caller's action budget (10/s, burst 20, shared with acts), `500` when the Room is refused for any other reason, such as the broker lacking `create` on rooms (logged at WARN), `503` when the API server is unreachable, overloaded or times out, or `access_unverified` when the caller's access cannot be checked. The `SameSite=Strict` cookie and the `Origin` check stop a cross-site post |
 | `GET /.well-known/maku` | The same `{url, issuer, clientID, projectID, version, humanMode}` with no sign-in, for `maku configure --url`; none of it is a secret. `humanMode` is `oidc` or `local` (`local`: no IdP, no token, and the `maku` values are empty). The proxy in front must let this path through unauthenticated |
 | `GET /api/me` | The caller's own account: `{"principal": "human:<sub>", "github": {"state", "login"?, "linkedAt"?}}`. `state` is `linked`, `none`, `off` (no `human.githubLink`) or `unknown` (the link could not be read) |
-| `GET /api/install` | `{"unsafe": [...], "version": "...", "environment": {"broker": {version, namespace?, authMode}, "factory"?: {reachable, version?, name?, namespace?, defaultHarness?, policyStage?, hardening?, routinesUIWrite?, demo?, projectsLabel?}}, "capabilities": {projects, routines, policies, approvalMemory, skills, recommendations}}` for any signed-in human: the install's unsafe settings as bounded codes (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `private_code_unacknowledged`, `db_single_replica`, `db_backups_off`; `[]` when none), bounded non-sensitive version and environment metadata (never repository names or secrets), and enabled UI capability booleans driving the top-level nav (`Projects`, `Routines`, `Repositories`; `projects` is `true` while `human.projects.enabled` is on; `skills` is `true` whenever a skill store and `factoryURL` are wired, showing the **Repositories** nav item and the **Skills** tab on `/policies/<owner>/<name>`; `recommendations` is `true` unless `human.recommendations.enabled` is `false`, showing the header bell, the **Suggestions** tab and the `/system` switches). The factory portion is read from `GET /v1/install` with the caller's token and cached for 2 minutes (`reachable: false` when unreadable). The web UI shows a banner on the room list and every section page while `unsafe` is non-empty, and renders the Environment panel on `/system` ([web UI]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})) |
+| `GET /api/install` | `{"unsafe": [...], "version": "...", "environment": {"broker": {version, namespace?, authMode}, "factory"?: {reachable, version?, name?, namespace?, defaultHarness?, policyStage?, hardening?, routinesUIWrite?, demo?, projectsLabel?}}, "capabilities": {projects, routines, policies, approvalMemory, skills, recommendations, workflows}}` for any signed-in human: the install's unsafe settings as bounded codes (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `private_code_unacknowledged`, `db_single_replica`, `db_backups_off`; `[]` when none), bounded non-sensitive version and environment metadata (never repository names or secrets), and enabled UI capability booleans driving the top-level nav (`Projects`, `Routines`, `Repositories`; `projects` is `true` while `human.projects.enabled` is on; `skills` is `true` whenever a skill store and `factoryURL` are wired, showing the **Repositories** nav item and the **Skills** tab on `/policies/<owner>/<name>`; `recommendations` is `true` unless `human.recommendations.enabled` is `false`, showing the header bell, the **Suggestions** tab and the `/system` switches; `workflows` is `true` with `factoryURL`, showing **Workflows** on `/system`). The factory portion is read from `GET /v1/install` with the caller's token and cached for 2 minutes (`reachable: false` when unreadable). The web UI shows a banner on the room list and every section page while `unsafe` is non-empty, and renders the Environment panel on `/system` ([web UI]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})) |
 | `GET /api/skills`, `GET /api/skills/{owner}/{name}/{skill}`, `POST /api/skills/{owner}/{name}/{skill}/actions`, `GET /api/rooms/{id}/skills` | Run skills list, single-skill detail, maintainer `stop`/`resume` actions, and per-room offered/loaded skill runs ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
 | `GET /api/skills/recommendations`, `POST /api/skills/recommendations/dismiss`, `POST /api/skills/recommendations/find-more` | Skill recommendation cards, maintainer dismissals, and **Find more** model passes ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
 | `GET /api/roomctl` | `{url, issuer, clientID, projectID, version, humanMode}` for the room list's CLI setup view, any agents member: the values of `maku configure`, and the broker's version, whose maku release the view's install block downloads (the latest when it is not a `v*` build). `clientID` is `""` while the broker has no maku client. maku asks for the project's audience scope with `projectID`. `dashboards?` (`[{label, url}]`): the room page's link templates from [`human.dashboards`]({{< relref "/docs/reference/config.md#broker-fields" >}}), unfilled; the page fills `{room}`, `{run}`, `{task}`, `{created}` and `{ended}` per room. Absent when none is configured. They are not secrets, so any member gets them; `/.well-known/maku` leaves them out, since `maku configure` has no use for them |
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -66,7 +66,7 @@ bookmarks redirect client-side to `/system` and `/policies*`.
 
 | Page | Shows |
 |---|---|
-| `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Accounts** (who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack`) and, when `human.recommendations` is on, **Recommendations** switches (toggling the post-task question and the start-form tip via `PUT /api/advice/switches`) |
+| `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Workflows** (with a factory: the way to [the Workflows page](#workflows-page)), **Accounts** (who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack`) and, when `human.recommendations` is on, **Recommendations** switches (toggling the post-task question and the start-form tip via `PUT /api/advice/switches`) |
 | `/workflows` | What each workflow runs, stage by stage, which settings are yours, and where a failed task goes next ([The Workflows page](#workflows-page)) |
 | `/policies` | One row per repository, the one whose policy is closest to going live first and any that cannot be read last: live and shadow policies, pull requests merged on their own and after approval over 30 days, and the next step of the closest policy. Reports are read four at a time and each row fills in alone (`…` until then). A row opens to its policies: mode, agreed decisions with a bar (`4 of 20`), wrong calls, rollback drill and next step; policies with nothing counted fold under **No evidence yet (N)**. A refused binding shows as a word on the row and in full inside it. The policy catalog below links each reusable policy by what it allows and how many repositories use it |
 | `/policies/<owner>/<name>` | A repository's five tabs — **Policies** (default), **Decisions** (`?tab=decisions`), **Edit** (`?tab=edit`), **Skills** (`?tab=skills`), and **Suggestions** (`?tab=suggestions`). On **Policies**: one line when the repository is **Connected and valid**, else a chip per problem in words, a refused binding's field and fix, and the hardening readiness with who can see more. **Repository and merge settings** folds what serves it. Then a row per policy, the closest to going live first: what it merges in plain words, mode, progress, next step. It opens to the rest: raw patterns behind **Show raw file patterns**, statistics under **How sure is this?**, what blocks its promotion, each command with **Copy**. `#class-<policy>` opens one. Folds below say once what holds for every policy: the modes, **Workflows (N)**, **Protected paths (N)**, the factory's guardrails, how confidence is calculated ([light](/images/web-ui/policy-repository-1280-light.png), [dark](/images/web-ui/policy-repository-1280-dark.png)) |
@@ -111,9 +111,10 @@ one, and Escape clears it.
 
 ### The Workflows page {#workflows-page}
 
-`/workflows` shows every workflow, one under the other: `quick`, `standard` and `careful`, then your own. Anyone
-signed in who can read one repository may open it. It needs a factory (`factoryURL`), and it changes nothing:
-workflows live in your platform's config ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})).
+`/workflows` shows every workflow, one under the other: `quick`, `standard` and `careful`, then your own. It opens
+from **System**, from **Workflows** on a repository's page and from the workflow's name in a room. Anyone signed in
+who can read one repository may open it. It needs a factory (`factoryURL`), and it changes nothing: workflows live in
+your platform's config ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})).
 
 | On a row | Means |
 |---|---|
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -35,7 +35,7 @@ Every page carries the same header:
 | **Routines** | `/routines`: scheduled and triggered upkeep | When routines are on |
 | **Repositories** | `/policies`: merge policies, their evidence, approval memory, run skills, and suggestions | When policies, approval memory, or skills are on |
 | Bell icon | Opens your open and past [recommendations]({{< relref "/docs/use/recommendations.md" >}}) tips, repeated-problem lines linking to `?tab=suggestions`, and two switches | Once you have a tip or a repeated problem of yours |
-| System gear | `/system`: versions, environment, linked accounts, recommendation switches | Always |
+| System gear | `/system`: versions, environment, workflows, linked accounts, recommendation switches | Always |
 
 On a phone, a bar at the foot of the page holds **Rooms** (with how many things need you),
 **Routines**, **Repositories** and **More**, which opens the other links and the theme.
@@ -149,7 +149,7 @@ the hardening mode, whether routines can be saved from the UI, install notices,
 recommendation switches (so you can turn them on or off before any tip exists). **Accounts**
 links `/link/github` and `/link/slack`.
 
-`/workflows` shows what each workflow runs, stage by stage, which settings are yours, and where a failed
+**Workflows** opens `/workflows`: what each one runs, stage by stage, which settings are yours, and where a failed
 task goes next ([reference]({{< relref "/docs/reference/web-ui-settings.md#workflows-page" >}})).
 
 {{< themed-img light="/images/web-ui/settings-env-1280-light.png" dark="/images/web-ui/settings-env-1280-dark.png" width="1280" height="800" alt="The System page: broker and factory versions, the install's environment and the linked accounts." >}}
````

- [ ] **Step 6: See them pass, and build the bundle**

```bash
go test ./internal/humanapi -run TestInstall -count=1
cd web && npx tsc --noEmit && npx vitest run test/settings.test.ts test/repository-page.test.ts test/profile.test.ts test/room.test.ts && npm run build
```

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh && bash hack/names.sh
```

- [ ] **Step 7: Commit**

```bash
git add internal/humanapi web/src web/test web/preview/settings.ts website/content/docs
git commit -m "feat(web): open the Workflows page from System, a repository and a room"
```

## Task 7: A room's card names the same maximum

A room's card now links to the page, so the two must agree. They differ for a workflow with `budget: light` in a repository with no cap. Its task gets the standard maximum, which the page says. The card says the light one.

**Files:**
- Modify: `internal/factory/reconciler/facts.go`
- Test: `internal/factory/reconciler/facts_test.go`

**Interfaces:**
- Consumes: `(c *Config) TaskTier(r *Repository, workflow, current string) string`, as it is
- Produces: nothing another task uses

- [ ] **Step 1: Write the failing test**

````diff
--- a/internal/factory/reconciler/facts_test.go
+++ b/internal/factory/reconciler/facts_test.go
@@ -967,6 +967,33 @@ func TestFactsCarryTheConfirmedCap(t *testing.T) {
 	}
 }
 
+// The workflow's own ceiling on the card is what a task in it gets, as the Workflows page says: a light budget runs at
+// the standard one, unless the repository caps its workflows.
+func TestTheCardsCeilingIsWhatATaskGets(t *testing.T) {
+	for name, tc := range map[string]struct {
+		repository string // its workflow.budget
+		want       int64
+	}{
+		"no cap":      {"", 5_100_000},
+		"a light cap": {"light", 1_500_000},
+	} {
+		t.Run(name, func(t *testing.T) {
+			task := issueTask("3buqdlot", 7, "x")
+			task.Status.Phase = v1alpha1.PhaseImplementing
+			task.Status.Profile = &v1alpha1.ProfileStatus{Name: "small", Source: "label", Cohort: "labeled", Resolved: true}
+			task.Spec.MaxMicroUSD = 1_000_000
+			g := newRig(t, task)
+			cf := g.r.Cfg.Current()
+			cf.HarnessProfiles = map[string]config.HarnessProfile{"small": {Budget: "light", Stages: []config.StageDef{{Role: "implementer"}}}}
+			cf.Tiers["light"], cf.Tiers["standard"] = config.Tier{TaskUSD: 1.50}, config.Tier{TaskUSD: 5.10}
+			cf.Repositories[0].Workflow.Budget = tc.repository
+			if p := g.r.factsFor(cf, task).Profile; p == nil || p.WorkflowCeilingMicroUSD != tc.want {
+				t.Fatalf("profile facts %+v, want a ceiling of %d", p, tc.want)
+			}
+		})
+	}
+}
+
 func TestFactsCarrySourceAndRoutine(t *testing.T) {
 	rt := &v1alpha1.Task{
 		ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot", Namespace: "agent-system"},
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/factory/reconciler -run TestTheCardsCeiling -count=1
```

Expected: `TestTheCardsCeilingIsWhatATaskGets/no_cap` fails with `WorkflowCeilingMicroUSD:1500000 …, want a ceiling of 5100000`.

- [ ] **Step 3: Read the task's tier**

````diff
--- a/internal/factory/reconciler/facts.go
+++ b/internal/factory/reconciler/facts.go
@@ -370,7 +370,7 @@ func (r *Reconciler) factsForCtx(ctx context.Context, cfg *config.Config, t *v1a
 			}
 			if t.Spec.MaxMicroUSD > 0 {
 				f.Profile.ConfirmedMicroUSD = dollars(t.Spec.MaxMicroUSD)
-				f.Profile.WorkflowCeilingMicroUSD = dollars(int64(cfg.Tiers[cfg.EffectiveBudgetTier(r.repo(cfg, t), f.Profile.Name)].TaskUSD * 1e6))
+				f.Profile.WorkflowCeilingMicroUSD = dollars(int64(cfg.Tiers[cfg.TaskTier(r.repo(cfg, t), f.Profile.Name, "standard")].TaskUSD * 1e6))
 			}
 			if wf.StepUp != "" && !alreadyStepped(t.Status.Profile) && r.repo(cfg, t).StepUpMode() != "off" {
 				if cfg.IsWorkflow(wf.StepUp) {
````

- [ ] **Step 4: See it pass**

```bash
go test ./internal/factory/reconciler -run 'TestTheCardsCeiling|TestFacts' -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler
git commit -m "fix(factory): a room's card names the maximum a task gets"
```

## Task 8: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat: a page that shows what each workflow runs`

Description:

> You can now see what each workflow runs without reading the config: its stages, the model and the effort of each, how much a task may spend, and where a failed task goes next.
>
> Open it from System, from a repository's **Workflows** section, or from the workflow's name in a room. The same stage is always in the same column, so you can compare two workflows at a glance. Your own settings are marked "yours". Click a stage to see each of its settings and where it comes from.
>
> - Two new routes: `GET /v1/workflows` on the factory, and `GET /api/workflows` on the broker. Anyone signed in who can read one repository may call them, and they name only the repositories that the person reads.
> - `GET /api/install` says whether the page is there: `capabilities.workflows`.
> - Nothing is saved from the page, and there is no migration.
> - With an older factory, the page says that the workflows cannot be read. Upgrade the two together.
> - A room's card named too low a maximum for a workflow with `budget: light`. It now names the one the task gets.

## Deviations and choices

| Point | What the plan does |
|---|---|
| A stage you click | In this phase it opens its settings and where each comes from, and nothing can be changed. The design shows a form there, which is phase 3 |
| One stage open in each workflow | So two workflows can be compared. The address keeps the last one opened |
| The model in a box | The size the budget gives ("standard model"), or the name you wrote. The open stage shows both, and what private code runs on instead when that differs |
| The effort in a box | Only when something sets it. The open stage always shows it: with nothing set, it is the coding agent's own, `high` |
| The stall rule | Only in the open stage. It ends a run, and is not what a stage does |
| A planner's `gate.when` | Left out. It changes nothing when a task runs: the repository's `planGate` decides. `maku workflow show` still prints it |
| A role of your own | It keeps the name you gave it ("security-reviewer"; the picture says "Security reviewer"). It is in the judge's column, and says "after the reviewer" when it is |
| The judge | It is a setting of the implementer, drawn as a stage, as in the picture. Its box names its model too |
| One repository runs the workflow by default | It is named ("default in acme/api") instead of counted. Several are counted, and a click lists them |
| A workflow that is all yours | `yours` shows once, beside its name. Its open stages still say where each setting comes from |
| A next workflow you turned off | Nothing shows, as for a workflow that never had one: a person takes the failed task |
| A repository's own say | The page shows each workflow as it is written. A repository's cap (`workflow.budget`) and its `stepUp` mode are on that repository's page |
| The word when the factory does not answer | The same refusal as the stages report, `stages_unavailable`. It already has its sentence |
| No copy is kept in the broker | The page asks the factory each time it opens. The answer comes from the config in memory, and few people open it |
| Who may ask the factory | Whoever may list its repositories, through the same check. A declared sponsored principal may too, for its own repositories |
| `human.mode: local` | The one local operator has no token, so the broker asks with its own, as it does for skills |
| `web/src/settingslink.ts` and `web/src/bottombar.ts` | They do not change. The page is under System, so the gear, and "More" on a phone, are marked |
| The link in a room is always there | As the card's Routine link is: a room has a workflow only when a factory wrote it. With a broker that has no `factoryURL`, both lead to a 404 |
| Five columns need more than 900 px | Below that the stages stack, on a tablet held upright too |
