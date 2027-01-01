# What You See Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A repository's page says what each workflow does and where a failed task goes next. The New task page says what each issue of a plan may spend, what they may spend in all, and when each one starts, with Start close by, on a phone too.

**Architecture:** The factory's catalogue already travels through the broker to the web UI. It now carries each workflow's stages with their settings, read for that repository with the config's own functions. One small TypeScript file turns a stage into words: the repository page uses it now, and the Workflows page of April will too. The New task form changes only in the browser: the broker already sends what each workflow may spend.

**Tech Stack:** Go, TypeScript without a framework, vitest with jsdom, esbuild.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 6 and fault F8. This is pull request 7 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plans 1 to 6 of this series applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Go tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- `internal/factory/catalogue/offer` stays free of Kubernetes: the broker, the command line and the Slack adapter import it.
- Text from a repository, a plan or a config is set as text in the web UI, never as markup.
- Pages and reader pages say "workflow".
- In the web UI, money goes through `usd` (it takes micro-dollars), and `web/DESIGN.md` holds: one marker for every fold, tokens for every colour and size, and no page that scrolls sideways at 390 px.
- The bundle under `internal/humanapi/ui/dist/` is generated. Build it with `npm run build` in `web/`, and commit it with the change that makes it.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, the whole vitest suite, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "If a check fails, moves to careful once, up to $13.60"
  - "up to $5.10 each, $20.40 in all"
  - "Maku files 4 issues. Each one starts when the ones it waits for have merged."
  - "2 of 4 · starts after 1", and "2 of 4 · starts after #101" once issue 1 is filed as #101

## From a setting to a sentence

```mermaid
flowchart LR
  platform["The platform's workflows"] --> build["Factory: catalogue.Build,<br/>for one repository"]
  repo["The repository's settings:<br/>testFirst, planGate, stepUp"] --> build
  build -->|"stages, stepUp, ceilingUSD"| broker["Broker: passes it on"]
  broker --> words["workflow-words.ts:<br/>a stage in words"]
  words --> page["Repository page,<br/>Workflows"]
  broker -->|"each workflow's ceilingUSD"| form["New task:<br/>each, and in all"]
```

## File map

| File | Responsible for |
|---|---|
| `internal/factory/catalogue/offer/offer.go` | The shape of a stage, shared by the factory and the broker |
| `internal/factory/catalogue/catalogue.go` | Filling a workflow's stages for one repository, and its next workflow only where the repository allows a step-up |
| `web/src/workflow-words.ts` (new) | A stage in words, and where a failed task goes next |
| `web/src/settings.ts` | The catalogue's type in the browser |
| `web/src/class-card.ts` | `workflowLines`: the Workflows section of a repository's page |
| `web/src/newtask.ts` | The New task form: the amounts, the order, and the titles that open |
| `web/src/app.css`, `web/DESIGN.md` | How the two lists look, and the rule for a plan's issues |
| `internal/humanapi/`, `internal/runrequest/` | Only their tests change: they pin that no field is lost between the factory and the page |

## Task 1: The catalogue carries each workflow's stages

**Files:**
- Modify: `internal/factory/catalogue/offer/offer.go`, `internal/factory/catalogue/catalogue.go`, `web/src/settings.ts`, `website/content/docs/reference/api.md`
- Create: `web/src/workflow-words.ts`
- Test: `internal/factory/catalogue/catalogue_test.go`, `internal/runrequest/catalogue_test.go`, `internal/humanapi/helpers_test.go`, `internal/humanapi/policy_test.go`, `web/test/workflow-words.test.ts` (new)

**Interfaces:**
- Consumes, all in `internal/factory/config`:
  - `(*Config).CompiledStagesForProfile(workflow string, p HarnessProfile) []StageDef`
  - `(*Config).ModelFor(workflow, dataClass, role, tier string) string`, `(*Config).EffortFor(workflow, role string) string`
  - `(*Config).TestFirstIn(r *Repository, workflow string) bool`
  - `(*Config).RowFor(name string, p HarnessProfile) string`, `(*Config).LoopFor(class string) *LoopPolicy`
  - `(*Repository).PlanGateMode() string`, `(*Repository).StepUpMode() string`
- Produces, in Go:
  - `type offer.Stage struct`, with the JSON keys `role`, `when`, `model`, `effort`, `maxParts`, `approval`, `search`, `judge` and `rounds`; `catalogue.Stage` is the same type
  - `offer.Profile.Stages []Stage`, JSON `stages`, and `offer.Profile.StepUpAsks bool`, JSON `stepUpAsks`
- Produces, in TypeScript:
  - `interface WorkflowStage`, with the same keys, `role` alone required
  - `stageName(role: string): string` and `stageDoes(s: WorkflowStage): string[]`
  - `nextWorkflow(w: Pick<CatalogueProfile, "stepUp" | "stepUpAsks" | "stepUpCeilingUSD" | "escalation">): string`, empty when a person takes the task over

- [ ] **Step 1: Write the failing tests**

One case for each setting of a stage. Two more tests read a catalogue as the broker does: from the factory's JSON, and in the answer to a repository's page.

````diff
--- a/internal/factory/catalogue/catalogue_test.go
+++ b/internal/factory/catalogue/catalogue_test.go
@@ -367,2 +367,118 @@ func TestACatalogueShowsTheCapATaskGets(t *testing.T) {
 	}
 }
+
+// F8: each workflow carries its stages as this repository runs them, one case per setting.
+func TestAWorkflowCarriesItsStages(t *testing.T) {
+	planner := config.StageDef{Role: "scoper", Split: &config.SplitDef{MaxParts: 4}, Gate: &config.GateDef{When: config.GateWhenPlanFirst}}
+	testsFirst := config.StageDef{Role: "tester", When: config.TestWhenRepositoryTestFirst}
+	for name, tc := range map[string]struct {
+		workflow config.HarnessProfile
+		repo     config.RepositoryWorkflow
+		want     []Stage
+	}{
+		"an implementer": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Stall: true}}},
+			want:     []Stage{{Role: "implementer"}},
+		},
+		"a plan in up to four parts, which a person approves": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{planner, {Role: "implementer"}}},
+			want:     []Stage{{Role: "scoper", MaxParts: 4, Approval: true}, {Role: "implementer"}},
+		},
+		"a plan that is approved at once": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{planner, {Role: "implementer"}}},
+			repo:     config.RepositoryWorkflow{PlanGate: "auto"},
+			want:     []Stage{{Role: "scoper", MaxParts: 4}, {Role: "implementer"}},
+		},
+		"a plan that is never split": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "scoper"}, {Role: "implementer"}}},
+			want:     []Stage{{Role: "scoper", Approval: true}, {Role: "implementer"}},
+		},
+		"tests first, where the repository asks for them": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{testsFirst, {Role: "implementer"}}},
+			repo:     config.RepositoryWorkflow{TestFirst: true},
+			want:     []Stage{{Role: "tester", When: config.TestWhenRepositoryTestFirst}, {Role: "implementer"}},
+		},
+		"tests first, where it does not": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{testsFirst, {Role: "implementer"}}},
+			want:     []Stage{{Role: "implementer"}},
+		},
+		"tests first everywhere": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "tester"}, {Role: "implementer"}}},
+			want:     []Stage{{Role: "tester"}, {Role: "implementer"}},
+		},
+		"code search": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Search: true}}},
+			want:     []Stage{{Role: "implementer", Search: true}},
+		},
+		"a judge, with the rounds it has by default": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Judge: config.JudgeEvidence}}},
+			want:     []Stage{{Role: "implementer", Judge: "evidence", Rounds: 2}},
+		},
+		"a judge's model and its rounds": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Judge: "tier-standard", MaxRounds: 3}}},
+			want:     []Stage{{Role: "implementer", Judge: "tier-standard", Rounds: 3}},
+		},
+		"rounds that no judge starts": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", MaxRounds: 3}}},
+			want:     []Stage{{Role: "implementer"}},
+		},
+		"rounds of review, and a role of the platform's own": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer"}, {Role: "reviewer", MaxRounds: 2}, {Role: "security-reviewer", MaxRounds: 1}}},
+			want:     []Stage{{Role: "implementer"}, {Role: "reviewer", Rounds: 2}, {Role: "security-reviewer", Rounds: 1}},
+		},
+		"a model and an effort": {
+			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer"}, {Role: "reviewer"}},
+				Models: map[string]config.ModelAlias{"reviewer": "gemini-standard"}, Effort: map[string]config.Effort{"reviewer": "medium"}},
+			want: []Stage{{Role: "implementer"}, {Role: "reviewer", Model: "gemini-standard", Effort: "medium"}},
+		},
+		"a workflow written as a row of loops": {
+			workflow: config.HarnessProfile{Template: "pair", Loop: "whole"},
+			repo:     config.RepositoryWorkflow{TestFirst: true},
+			want: []Stage{{Role: "scoper", MaxParts: 3, Approval: true}, {Role: "tester", When: config.TestWhenRepositoryTestFirst},
+				{Role: "implementer", Search: true, Judge: config.DefaultJudge, Rounds: 2}, {Role: "reviewer", Rounds: 2}},
+		},
+		"a workflow whose stages triage chooses": {workflow: config.HarnessProfile{Description: "No template"}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			cfg := live()
+			cfg.Defaults.DataClass = "public"
+			cfg.Roles = map[string]config.RoleDef{"security-reviewer": {Capability: config.CapabilityRead}}
+			cfg.Templates["pair"] = config.Template{Roles: []string{"implementer", "reviewer"}, MaxReviewRounds: 2}
+			cfg.Loops = map[string]config.Loop{"whole": {Scope: config.ScopeScoper, Split: &config.SplitPolicy{MaxChildren: 3}, Tests: true, Search: true, StallSteps: new(int32(60))}}
+			cfg.HarnessProfiles["mine"] = tc.workflow
+			cfg.Repositories[0].Workflow = tc.repo
+			c, ok := Build(cfg, "Smana/cloud-native-ref", false)
+			if !ok {
+				t.Fatal("not built")
+			}
+			if got := c.Profiles["mine"].Stages; !reflect.DeepEqual(got, tc.want) {
+				t.Fatalf("stages\n%+v\nwant\n%+v", got, tc.want)
+			}
+		})
+	}
+}
+
+// F8: what the catalogue says of the next workflow is what a failed task does here: nothing where step-ups are off, and
+// a maintainer's word where the repository asks for one.
+func TestTheNextWorkflowIsTheRepositorysOwn(t *testing.T) {
+	for mode, want := range map[string]Profile{
+		"":     {StepUp: "careful", StepUpCeilingUSD: 8},
+		"auto": {StepUp: "careful", StepUpCeilingUSD: 8},
+		"ask":  {StepUp: "careful", StepUpCeilingUSD: 8, StepUpAsks: true},
+		"off":  {},
+	} {
+		t.Run("stepUp "+mode, func(t *testing.T) {
+			cfg := live()
+			cfg.HarnessProfiles["standard"] = config.HarnessProfile{Template: "pair", StepUp: "careful"}
+			cfg.Repositories[0].Workflow.StepUp = mode
+			c, _ := Build(cfg, "Smana/cloud-native-ref", false)
+			p := c.Profiles["standard"]
+			if got := (Profile{StepUp: p.StepUp, StepUpCeilingUSD: p.StepUpCeilingUSD, StepUpAsks: p.StepUpAsks}); !reflect.DeepEqual(got, want) {
+				t.Errorf("standard steps up as %+v, want %+v", got, want)
+			}
+			if e := c.Profiles["careful"].Escalation; (e == nil) != (mode == "off") {
+				t.Errorf("careful's escalation is %+v", e)
+			}
+		})
+	}
+}
--- a/internal/humanapi/helpers_test.go
+++ b/internal/humanapi/helpers_test.go
@@ -72,5 +72,6 @@ func aiNativeRef(maintainer bool) catalogue.Catalogue {
 			"review-frontier": {Template: "trio", Roles: []string{"implementer", "tester", "reviewer"}, Tier: "frontier",
 				Checks: true, TestFirst: true, Offered: true, Description: "Changes across several files",
-				Escalation: &catalogue.Escalation{NotConverged: "review-floor"}},
+				Escalation: &catalogue.Escalation{NotConverged: "review-floor"},
+				Stages:     []catalogue.Stage{{Role: "implementer", Judge: "evidence", Rounds: 2}, {Role: "reviewer", Rounds: 2}}},
 		},
 	}
--- a/internal/humanapi/policy_test.go
+++ b/internal/humanapi/policy_test.go
@@ -602,5 +602,6 @@ func TestPolicyRepositoryCarriesCatalogue(t *testing.T) {
 	}
 	if code != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || got.Catalogue == nil ||
-		len(got.Catalogue.Classes) != 2 || got.Catalogue.Evaluation.Mode != "observe" || !got.Catalogue.Profiles["review-frontier"].Offered {
+		len(got.Catalogue.Classes) != 2 || got.Catalogue.Evaluation.Mode != "observe" || !got.Catalogue.Profiles["review-frontier"].Offered ||
+		!strings.Contains(body, `"stages":[{"role":"implementer","judge":"evidence","rounds":2},{"role":"reviewer","rounds":2}]`) {
 		t.Fatalf("%d %s", code, body)
 	}
--- a/internal/runrequest/catalogue_test.go
+++ b/internal/runrequest/catalogue_test.go
@@ -9,4 +9,6 @@ import (
 	"slices"
 	"testing"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
 )
 
@@ -23,5 +25,7 @@ func TestCatalogueClient(t *testing.T) {
 			_, _ = w.Write([]byte(`{"repository":"Smana/cloud-native-ref","maintainer":true,` +
 				`"classes":[{"name":"docs-links","mode":"live","floor":"links-solo","allowed":[],"ceilingUSD":2,"description":"","escalation":null}],` +
-				`"profiles":{"links-solo":{"template":"solo","roles":["implementer"],"offered":true}}}`))
+				`"profiles":{"links-solo":{"template":"solo","roles":["implementer"],"offered":true,"stepUp":"pair","stepUpAsks":true,` +
+				`"stages":[{"role":"scoper","when":"repository.testFirst","model":"tier-light","effort":"low","maxParts":4,"approval":true,` +
+				`"search":true,"judge":"evidence","rounds":2}]}}}`))
 		case "/v1/catalogue/Smana/forbidden":
 			w.WriteHeader(http.StatusForbidden)
@@ -43,4 +47,9 @@ func TestCatalogueClient(t *testing.T) {
 		t.Fatalf("%+v %v %q", c, err, seen)
 	}
+	// Every setting of a stage reaches the pages under the name the factory gives it.
+	if p := c.Profiles["links-solo"]; !p.StepUpAsks || !slices.Equal(p.Stages, []catalogue.Stage{{Role: "scoper", When: "repository.testFirst", Model: "tier-light",
+		Effort: "low", MaxParts: 4, Approval: true, Search: true, Judge: "evidence", Rounds: 2}}) {
+		t.Fatalf("links-solo = %+v", p)
+	}
 	if _, err := f.Catalogue(t.Context(), "tok", "Smana/cloud-native-ref", "slack:T01/U02"); err != nil ||
 		seen[1] != "GET /v1/catalogue/Smana/cloud-native-ref?onBehalfOf=slack%3AT01%2FU02 Bearer tok" {
new file mode 100644
--- /dev/null
+++ b/web/test/workflow-words.test.ts
@@ -0,0 +1,48 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { describe, expect, it } from "vitest";
+import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "../src/workflow-words";
+
+describe("a stage in words", () => {
+  it.each([
+    ["scoper", "Planner"],
+    ["tester", "Tests first"],
+    ["implementer", "Implementer"],
+    ["reviewer", "Reviewer"],
+    ["security-reviewer", "security-reviewer"],
+    ["constructor", "constructor"], // the platform's own names are data
+  ])("names %s %s", (role, name) => {
+    expect(stageName(role)).toBe(name);
+  });
+
+  it.each<[string, Omit<WorkflowStage, "role">, string[]]>([
+    ["a split", { maxParts: 4 }, ["splits in up to 4"]],
+    ["a plan that a person approves", { approval: true }, ["waits for your approval on a Plan first task"]],
+    ["code search", { search: true }, ["with code search"]],
+    ["a judge of the evidence", { judge: "evidence", rounds: 2 }, ["judged before review", "2 rounds"]],
+    ["a judge's model", { judge: "tier-standard" }, ["judged before review"]],
+    ["one round", { rounds: 1 }, ["1 round"]],
+    ["nothing set", { maxParts: 0, approval: false, search: false, judge: "", rounds: 0 }, []],
+    ["what another page shows", { when: "repository.testFirst", model: "tier-light", effort: "low" }, []],
+  ])("says what it does: %s", (_, stage, words) => {
+    expect(stageDoes({ role: "any", ...stage })).toEqual(words);
+  });
+});
+
+describe("where a failed task goes next", () => {
+  it.each<[string, Parameters<typeof nextWorkflow>[0], string]>([
+    ["the next workflow and its ceiling", { stepUp: "careful", stepUpCeilingUSD: 13.6 }, "If a check fails, moves to careful once, up to $13.60"],
+    ["a factory that prices nothing", { stepUp: "careful" }, "If a check fails, moves to careful once"],
+    ["a repository that asks first", { stepUp: "careful", stepUpCeilingUSD: 13.6, stepUpAsks: true },
+      "If a check fails, a maintainer can move it to careful once, up to $13.60"],
+    ["an escalation to one workflow", { escalation: { outOfBudget: "deep", notConverged: "deep" } }, "If it runs out of budget or rounds, moves to deep once"],
+    ["an escalation to two", { escalation: { outOfBudget: "deep", notConverged: "wide" } },
+      "If it runs out of budget, moves to deep once. If it runs out of rounds, moves to wide once"],
+    ["an escalation for one reason", { escalation: { outOfBudget: "", notConverged: "wide" }, stepUpAsks: true },
+      "If it runs out of rounds, a maintainer can move it to wide once"],
+    ["a person", {}, ""],
+    ["a person, from an older factory", { escalation: null }, ""],
+  ])("is %s", (_, workflow, words) => {
+    expect(nextWorkflow(workflow)).toBe(words);
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/catalogue ./internal/runrequest ./internal/humanapi -run 'TestAWorkflowCarriesItsStages|TestTheNextWorkflowIsTheRepositorysOwn|TestCatalogueClient|TestPolicyRepositoryCarriesCatalogue' -count=1
```

Expected: none of the three builds. The first errors are `undefined: Stage`, `p.StepUpAsks undefined (type offer.Profile has no field or method StepUpAsks)` and `unknown field Stages in struct literal of type catalogue.Profile`.

```bash
cd web && npx vitest run test/workflow-words.test.ts
```

Expected: `Failed to resolve import "../src/workflow-words" from "test/workflow-words.test.ts". Does the file exist?`

- [ ] **Step 3: Fill the stages**

A stage says what happens on this repository, so three settings need care:

- **`approval`** follows the repository's `workflow.planGate`, not the stage's own `gate`: the reconciler never reads that one. It asks a person for the plan of a `plan-first` task only.
- **A tester** is listed only where the repository runs it.
- **An implementer's `rounds`** count only with a judge. Nothing else sends its work back before the review.

And a workflow names its next one only where a failed task really moves: not when `workflow.stepUp` is `off`.

````diff
--- a/internal/factory/catalogue/catalogue.go
+++ b/internal/factory/catalogue/catalogue.go
@@ -58,4 +58,7 @@ type Escalation = offer.Escalation
 type Profile = offer.Profile
 
+// Stage is one stage of a workflow, with its settings.
+type Stage = offer.Stage
+
 // Outcome is how a task of a class in mode merges: auto, shadow, approval or maintainer.
 func Outcome(mode string, approveToMerge bool) string { return offer.Outcome(mode, approveToMerge) }
@@ -151,12 +154,12 @@ func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.
 	out := Profile{Template: tmplName, Tier: p.EffectiveTier(), Checks: p.EffectiveChecks(), TestFirst: cfg.TestFirstIn(rc, name),
 		Loop: string(p.Loop), Description: p.Description, CeilingUSD: cfg.Tiers[tier].TaskUSD}
-	if p.StepUp != "" {
-		out.StepUp = p.StepUp
+	if mode := rc.StepUpMode(); mode != "off" {
+		out.StepUp, out.StepUpAsks = p.StepUp, mode == "ask"
 		if cfg.IsWorkflow(p.StepUp) {
 			out.StepUpCeilingUSD = cfg.Tiers[cfg.TaskTier(rc, p.StepUp, tier)].TaskUSD
 		}
-	}
-	if e := p.Escalation; e != nil {
-		out.Escalation = &Escalation{OutOfBudget: e.OutOfBudget, NotConverged: e.NotConverged}
+		if e := p.Escalation; e != nil {
+			out.Escalation = &Escalation{OutOfBudget: e.OutOfBudget, NotConverged: e.NotConverged}
+		}
 	}
 	if t, ok := cfg.Templates[tmplName]; ok && tmplName != "" {
@@ -180,4 +183,5 @@ func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.
 		}
 		out.Path = path
+		out.Stages = stagesOf(cfg, rc, name, p)
 	} else {
 		out.NotOffered = NoTemplate
@@ -186,4 +190,31 @@ func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.
 }
 
+// stagesOf is what workflow p, called name, runs on rc. A tester that rc does not ask for is left out.
+func stagesOf(cfg *config.Config, rc *config.Repository, name string, p config.HarnessProfile) []Stage {
+	var out []Stage
+	for _, s := range cfg.CompiledStagesForProfile(name, p) {
+		st := Stage{Role: s.Role, When: s.When, Search: s.Search, Judge: s.Judge, Rounds: s.MaxRounds, Effort: cfg.EffortFor(name, s.Role)}
+		st.Model = cfg.ModelFor(name, cfg.Defaults.DataClass, s.Role, "") // no tier: the workflow's own choice, or none
+		switch s.Role {
+		case "scoper":
+			if s.Split != nil {
+				st.MaxParts = s.Split.MaxParts
+			}
+			st.Approval = rc.PlanGateMode() == "ask" // of any plan-first task, whatever the stage's own gate says
+		case "tester":
+			if !cfg.TestFirstIn(rc, name) {
+				continue
+			}
+		case "implementer":
+			st.Rounds = 0
+			if s.Judge != "" { // only its judge sends the work back
+				st.Rounds = cfg.LoopFor(cfg.RowFor(name, p)).Continuations
+			}
+		}
+		out = append(out, st)
+	}
+	return out
+}
+
 // ModeOf is the gate's outcome for a class: live arms, shadow decides and never arms, neither is a
 // maintainer's merge (R32). With the gate off for the whole factory nothing is armed: unarmed.
--- a/internal/factory/catalogue/offer/offer.go
+++ b/internal/factory/catalogue/offer/offer.go
@@ -118,10 +118,35 @@ type Profile struct {
 	// CeilingUSD is the task ceiling of the tier the workflow resolves to (WR3).
 	CeilingUSD float64 `json:"ceilingUSD"`
-	// StepUp and StepUpCeilingUSD name the workflow and ceiling this workflow steps up to (phase C).
+	// StepUp and StepUpCeilingUSD name the workflow and ceiling this workflow steps up to (phase C); none where the
+	// repository's workflow.stepUp is off. StepUpAsks is whether it is ask: a maintainer takes the step.
 	StepUp           string  `json:"stepUp,omitempty"`
 	StepUpCeilingUSD float64 `json:"stepUpCeilingUSD,omitempty"`
+	StepUpAsks       bool    `json:"stepUpAsks,omitempty"`
 	// Path is the roles in run order, custom read roles included, with CI and merge gate appended
 	// for PR workflows (WR3). Roles stays the template's, for pin and suggestion checks.
 	Path []string `json:"path,omitempty"`
+	// Stages are the stages the repository's tasks run, in run order, each with its settings; none when triage
+	// chooses them.
+	Stages []Stage `json:"stages,omitempty"`
+}
+
+// Stage is one stage of a workflow, with the settings a person chooses a workflow by.
+type Stage struct {
+	Role string `json:"role"`
+	// When is repository.testFirst for a tester that runs only where the repository asks for its tests first.
+	When string `json:"when,omitempty"`
+	// Model and Effort are the workflow's own for the role: with none, its tier's model and the harness's effort.
+	Model  string `json:"model,omitempty"`
+	Effort string `json:"effort,omitempty"`
+	// MaxParts is how many parts the planner may split a task in; 0 is never.
+	MaxParts int32 `json:"maxParts,omitempty"`
+	// Approval is whether the plan of a plan-first task waits for a person.
+	Approval bool `json:"approval,omitempty"`
+	// Search is whether the implementer has the code search tool.
+	Search bool `json:"search,omitempty"`
+	// Judge checks the implementer's work before anyone reviews it: evidence, a model alias, or "" for none.
+	Judge string `json:"judge,omitempty"`
+	// Rounds is how many times the judge, a reviewer or a read role may send the work back.
+	Rounds int32 `json:"rounds,omitempty"`
 }
 
````

- [ ] **Step 4: Put them in words**

`when`, `model` and `effort` get no words here. The Workflows page shows them in columns of their own.

````diff
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -31,4 +31,5 @@ import { canonicalRepository } from "./repository";
 import { approvalRuleHref, repoPath } from "./summary";
 import type { ThemeController } from "./theme";
+import type { WorkflowStage } from "./workflow-words";
 
 export type { InstallBrokerEnv, InstallFactoryEnv, InstallInfo };
@@ -128,6 +129,7 @@ export interface CatalogueProfile {
   template: string; roles: string[] | null; tier: string; checks: boolean; testFirst: boolean; loop: string;
   description: string; offered: boolean; notOffered?: string;
-  ceilingUSD?: number; stepUp?: string; stepUpCeilingUSD?: number; path?: string[];
+  ceilingUSD?: number; stepUp?: string; stepUpCeilingUSD?: number; stepUpAsks?: boolean; path?: string[];
   escalation?: { outOfBudget?: string; notConverged?: string } | null;
+  stages?: WorkflowStage[]; // absent from a factory that predates them, and where triage chooses the stages
 }
 export interface Catalogue {
new file mode 100644
--- /dev/null
+++ b/web/src/workflow-words.ts
@@ -0,0 +1,44 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// A workflow in words: its stages, what each one does, and where a failed task goes next. The names in it come from a
+// config: a caller sets these words as text, never as markup.
+
+import { plural, usd } from "./format";
+import type { CatalogueProfile } from "./settings";
+
+// WorkflowStage is one stage as a repository's tasks run it (Go's offer.Stage). A setting left out is off.
+export interface WorkflowStage {
+  role: string;
+  when?: string; // "repository.testFirst": it runs only where a repository asks for its tests first
+  model?: string; effort?: string; // the workflow's own; left out, its tier's model and the harness's effort
+  maxParts?: number; // the most parts the planner may split a task in
+  approval?: boolean; // the plan of a Plan first task waits for a person
+  search?: boolean;
+  judge?: string; // "evidence" or a model
+  rounds?: number; // how many times the judge or a reviewer may send the work back
+}
+
+const STAGE_NAMES = new Map([["scoper", "Planner"], ["tester", "Tests first"], ["implementer", "Implementer"], ["reviewer", "Reviewer"]]);
+
+// stageName is what a person calls a stage: a role of the platform's own keeps its name.
+export const stageName = (role: string): string => STAGE_NAMES.get(role) ?? role;
+
+// stageDoes is what a stage does here, in short phrases; none for one that only does its work.
+export function stageDoes(s: WorkflowStage): string[] {
+  return [
+    s.maxParts ? `splits in up to ${s.maxParts}` : "",
+    s.approval ? "waits for your approval on a Plan first task" : "",
+    s.search ? "with code search" : "",
+    s.judge ? "judged before review" : "",
+    s.rounds ? plural(s.rounds, "round") : "",
+  ].filter(Boolean);
+}
+
+// nextWorkflow is where a failed task goes next, or "" where a person takes it from there.
+export function nextWorkflow(w: Pick<CatalogueProfile, "stepUp" | "stepUpAsks" | "stepUpCeilingUSD" | "escalation">): string {
+  const moves = (to: string) => `${w.stepUpAsks ? "a maintainer can move it" : "moves"} to ${to} once`;
+  if (w.stepUp) return `If a check fails, ${moves(w.stepUp)}${w.stepUpCeilingUSD ? `, up to ${usd(w.stepUpCeilingUSD * 1e6)}` : ""}`;
+  const budget = w.escalation?.outOfBudget, rounds = w.escalation?.notConverged; // the older form, a workflow for each reason
+  if (budget && budget === rounds) return `If it runs out of budget or rounds, ${moves(budget)}`;
+  return [budget && `If it runs out of budget, ${moves(budget)}`, rounds && `If it runs out of rounds, ${moves(rounds)}`].filter(Boolean).join(". ");
+}
````

- [ ] **Step 5: See them pass**

```bash
go test ./internal/factory/catalogue/... ./internal/runrequest -count=1
go test ./internal/humanapi -run 'Catalogue|PolicyRepository|HandoffCheck' -count=1
cd web && npx tsc --noEmit && npx vitest run test/workflow-words.test.ts test/settings.test.ts
```

- [ ] **Step 6: Say it in the API reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1984,5 +1984,5 @@ receives the subset in its `repositories` list, and an internal principal or mac
 
 What a repository offers at intake: its classes, the workflows (under their API key `profiles`),
-each workflow's roles, path, dollar ceiling and description, and how each class merges. It answers
+each workflow's roles, path, stages, dollar ceiling and description, and how each class merges. It answers
 from the factory's accepted config snapshot (the `Factory`, `Repository` and `MergePolicy` objects,
 and the repository file under `classAuthority: repository`) and reads nothing on GitHub but the
@@ -2023,5 +2023,6 @@ caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:
   "profiles": {
     "links-solo": {"template": "solo", "roles": ["implementer"], "tier": "light", "checks": false,
-                   "testFirst": false, "loop": "", "description": "One file of links", "offered": true}
+                   "testFirst": false, "loop": "", "description": "One file of links", "offered": true,
+                   "stages": [{"role": "implementer", "judge": "evidence", "rounds": 2}]}
   }
 }
@@ -2036,4 +2037,10 @@ caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:
   its entry also carries `typicalUSD` (the median cost of merged tasks) and `typicalOf` (how many
   merged tasks formed it); a cold cache omits both.
+- **Stages:** the stages a workflow runs on this repository, in run order. Beside its `role`, a stage carries only what
+  is set: `when`, `model`, `effort`, `maxParts` (the most parts a plan may be split in), `approval` (the plan of a
+  `plan-first` task waits for a person), `search`, `judge`, and `rounds` (how many times its judge or a reviewer may send
+  the work back). A tester that the repository does not ask for is not listed.
+- **The next workflow:** `stepUp` and `stepUpCeilingUSD` say where a failed task goes and what it may then cost.
+  `stepUpAsks` is there when a maintainer takes that step (`workflow.stepUp: ask`), and none of them when it is `off`.
 
 ### `GET /v1/stages`
````

- [ ] **Step 7: Commit**

```bash
git add internal/factory/catalogue internal/runrequest/catalogue_test.go internal/humanapi/helpers_test.go internal/humanapi/policy_test.go web/src/workflow-words.ts web/src/settings.ts web/test/workflow-words.test.ts website/content/docs/reference/api.md
git commit -m "feat(factory): send each workflow's stages with the catalogue"
```

## Task 2: A repository's page shows them

**Files:**
- Modify: `web/src/class-card.ts`, `web/src/app.css`, `website/content/docs/reference/web-ui-settings.md`
- Generated: `internal/humanapi/ui/dist/`
- Test: `web/test/class-card-profiles.test.ts`

**Interfaces:**
- Consumes: `WorkflowStage`, `stageName`, `stageDoes` and `nextWorkflow` from task 1
- Produces: `workflowLines(cat: Catalogue | null | undefined): DocumentFragment[]`, one item for each workflow, the default first. It returned strings until now. Its one caller, `web/src/repository-page.ts`, gives the items to `list(...)`, which takes both, so that file does not change and the line that says where the default comes from (plan 6) stays above the list

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/class-card-profiles.test.ts
+++ b/web/test/class-card-profiles.test.ts
@@ -5,37 +5,55 @@ import { defaultWorkflowLine, workflowLines } from "../src/class-card";
 import type { Catalogue } from "../src/settings";
 
-// The catalogue of a repository with three workflows, review-floor the default.
+type Workflow = Catalogue["profiles"][string];
+const workflow = (over: Partial<Workflow>): Workflow =>
+  ({ template: "pair", roles: ["implementer", "reviewer"], tier: "standard", checks: true, testFirst: false, loop: "", description: "", offered: true, ceilingUSD: 5.1, ...over });
+
+// A repository's catalogue with the shipped workflows, standard the default.
 const catalogue = (): Catalogue => ({
-  repository: "o/r", approveToMerge: true, maintainer: true, evaluation: { mode: "observe", controlPercent: 20 },
-  defaultWorkflow: "review-floor",
-  classes: [
-    { name: "docs-links", description: "Dead links in docs", mode: "live", ceilingUSD: 2 },
-    { name: "review", description: "Anything else", mode: "off", ceilingUSD: 8 },
-  ],
+  repository: "o/r", approveToMerge: true, maintainer: true, evaluation: { mode: "observe", controlPercent: 20 }, defaultWorkflow: "standard", classes: [],
   profiles: {
-    "links-solo": { template: "solo", roles: ["implementer"], tier: "light", checks: false, testFirst: false, loop: "", description: "One file of links", ceilingUSD: 5.10, offered: true },
-    "review-floor": { template: "", roles: null, tier: "", checks: true, testFirst: false, loop: "", description: "The default", ceilingUSD: 5.10, offered: false, notOffered: "no_template",
-      escalation: { outOfBudget: "review-frontier", notConverged: "review-frontier" } },
-    "review-frontier": { template: "pair", roles: ["implementer", "reviewer"], tier: "frontier", checks: true, testFirst: true, loop: "", description: "Several files", ceilingUSD: 13.60, offered: true },
+    quick: workflow({ template: "solo", roles: ["implementer"], description: "One implementer. For changes a check can verify.",
+      path: ["implementer", "CI", "merge gate"], stages: [{ role: "implementer" }], stepUp: "standard", stepUpCeilingUSD: 5.1 }),
+    standard: workflow({ description: "One implementer, one reviewer. The default.", path: ["implementer", "reviewer", "CI", "merge gate"],
+      stages: [{ role: "implementer" }, { role: "reviewer", rounds: 2 }], stepUp: "careful", stepUpCeilingUSD: 13.6 }),
+    careful: workflow({ description: "Planned first, judged before review. For wide or unclear tasks.", tier: "frontier", testFirst: true, ceilingUSD: 13.6,
+      path: ["scoper", "tester", "implementer", "reviewer", "security-reviewer", "CI", "merge gate"],
+      stages: [{ role: "scoper", maxParts: 4, approval: true }, { role: "tester", when: "repository.testFirst" },
+        { role: "implementer", search: true, judge: "evidence", rounds: 2 }, { role: "reviewer", rounds: 2 }, { role: "security-reviewer" }] }),
   },
 });
-const lines = (cat: Catalogue | null | undefined = catalogue()) => workflowLines(cat);
+
+// text is each workflow as a person reads it, a line for each of its parts.
+const text = (cat: Catalogue | null | undefined) => workflowLines(cat).map((item) =>
+  [...item.children].flatMap((part) => part.matches("ol") ? [...part.children].map((stage) => `- ${stage.textContent}`) : [part.textContent]));
 
 describe("a repository's workflows", () => {
-  it("are its default, then every other one, with roles, description, ceiling and escalation", () => {
-    expect(lines()).toEqual([
-      "Default review-floor: roles chosen at triage \u00b7 The default \u00b7 up to $5.10 \u00b7 out of budget goes to review-frontier; not converged goes to review-frontier",
-      "links-solo: roles implementer \u00b7 One file of links \u00b7 up to $5.10",
-      "review-frontier: roles implementer \u2192 reviewer \u00b7 Several files \u00b7 up to $13.60 \u00b7 tests first",
+  it("are its default, then every other one, each with its stages and where a failed task goes next", () => {
+    expect(text(catalogue())).toEqual([
+      ["standard (default) \u00b7 up to $5.10", "One implementer, one reviewer. The default.",
+        "- Implementer", "- Reviewer: 2 rounds",
+        "If a check fails, moves to careful once, up to $13.60"],
+      ["careful \u00b7 up to $13.60", "Planned first, judged before review. For wide or unclear tasks.",
+        "- Planner: splits in up to 4, waits for your approval on a Plan first task", "- Tests first",
+        "- Implementer: with code search, judged before review, 2 rounds", "- Reviewer: 2 rounds", "- security-reviewer"],
+      ["quick \u00b7 up to $5.10", "One implementer. For changes a check can verify.",
+        "- Implementer",
+        "If a check fails, moves to standard once, up to $5.10"],
     ]);
   });
-  it("list a list-form workflow's resolved stages, a scoper, a tester and a custom read role included", () => {
+  it("show the roles they run when the factory does not say more", () => {
+    const cat = catalogue();
+    delete cat.profiles.careful.stages;
+    delete cat.profiles.standard.stages;
+    delete cat.profiles.standard.path;
+    expect(text(cat)[0]).toEqual(["standard (default) \u00b7 up to $5.10", "One implementer, one reviewer. The default.", "- Implementer", "- Reviewer",
+      "If a check fails, moves to careful once, up to $13.60"]);
+    expect(text(cat)[1].slice(2)).toEqual(["- Planner", "- Tests first", "- Implementer", "- Reviewer", "- security-reviewer"]);
+  });
+  it("say when triage chooses the stages, and when the default is not in the factory's list", () => {
     const cat = catalogue();
-    cat.profiles.thorough = { template: "pair", roles: ["implementer", "reviewer"], tier: "frontier", checks: true, testFirst: true, loop: "",
-      description: "Tests first, then two reviews", ceilingUSD: 13.60, offered: true,
-      path: ["scoper", "tester", "implementer", "reviewer", "security-reviewer", "CI", "merge gate"] };
-    cat.profiles["links-solo"].path = ["scoper", "implementer", "CI", "merge gate"];
-    expect(lines(cat)).toContain("links-solo: roles scoper \u2192 implementer \u00b7 One file of links \u00b7 up to $5.10");
-    expect(lines(cat)).toContain("thorough: roles scoper \u2192 tester \u2192 implementer \u2192 reviewer \u2192 security-reviewer \u00b7 Tests first, then two reviews \u00b7 up to $13.60 \u00b7 tests first");
+    cat.profiles = { ours: workflow({ template: "", roles: null, offered: false, notOffered: "no_template", ceilingUSD: 0 }) };
+    cat.defaultWorkflow = "gone";
+    expect(text(cat)).toEqual([["gone (default): not in the factory's list of workflows"], ["ours", "Triage chooses its stages for each task."]]);
   });
   it("are none without a catalogue", () => {
@@ -43,9 +61,4 @@ describe("a repository's workflows", () => {
     expect(workflowLines(undefined)).toEqual([]); // a broker that predates it
   });
-  it("say so when the default is not in the factory's list", () => {
-    const cat = catalogue();
-    cat.defaultWorkflow = "gone";
-    expect(lines(cat)[0]).toBe("Default gone: not in the factory's list of workflows");
-  });
 });
 
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/class-card-profiles.test.ts
```

Expected: `TypeError: item.children is not iterable`, three times: a workflow is still one line of text.

- [ ] **Step 3: Show each stage**

A factory that predates task 1 sends no `stages`. The page then shows the roles it showed before, one a line.

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2054,4 +2054,9 @@ a.mode-badge:hover { text-decoration: underline; }
 .settings p time { font: inherit; font-variant-numeric: tabular-nums; }
 .workflow-list, .raw-pattern-list { margin: 0 0 8px; padding-left: 20px; }
+/* A workflow's parts stay close together, and each workflow stands apart from the next. */
+.workflow-list { overflow-wrap: anywhere; }
+.workflow-list > li + li { margin-top: 16px; }
+.workflow-list p, .workflow-stages { margin: 4px 0; }
+.workflow-stages { padding-left: 20px; }
 .raw-pattern-list { font-size: var(--text-small); overflow-wrap: anywhere; }
 /* A command to run, and the button that copies it. */
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -28,4 +28,5 @@ import { blockerLine, blockerLines, blockerList } from "./promote-blockers";
 import { explain, explainRefusal, LADDER_LEGEND, policyState, post, timeText, trackRecord } from "./settings-api";
 import type { Catalogue, CatalogueProfile, ClassReport, Evidence, Exception, Promotion, PromotionIntent, Proposal, RepositoryPage, WrongCall } from "./settings";
+import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "./workflow-words";
 
 export const READING = "Reading evidence from GitHub…";
@@ -133,41 +134,42 @@ function lastDecisionWords(code: string): string {
 }
 
-// rolesOf is the roles a workflow runs, in run order: its resolved path (a scoper, a tester, custom
-// read roles included; Maku #698, #704) without CI and the merge gate, else its template's roles
-// from a broker that predates the path.
-function rolesOf(p: CatalogueProfile): string[] {
-  if (p.path?.length) return p.path.filter((r) => r !== "CI" && r !== "merge gate");
-  return p.roles ?? [];
+// stagesOf is a workflow's stages in run order: the factory's own list, else, from one that predates it, the roles it
+// names (its path without CI and the merge gate, or its template's), with nothing said of what each does.
+function stagesOf(p: CatalogueProfile): WorkflowStage[] {
+  const roles = p.path?.length ? p.path.filter((r) => r !== "CI" && r !== "merge gate") : p.roles ?? [];
+  return p.stages ?? roles.map((role) => ({ role }));
 }
 
-// profileLine is one workflow in words: its roles, description, ceiling and tests-first flag (no tier).
-// The text is set as text, never as markup: a description is a maintainer's.
-function profileLine(cat: Catalogue, name: string): string {
+// workflowItem is one workflow: its name and ceiling, what it is for, its stages with what each does here, and where a
+// failed task goes next. A description and a role are a maintainer's words, set as text, never as markup.
+function workflowItem(cat: Catalogue, name: string): DocumentFragment {
+  const item = document.createDocumentFragment();
   const p = cat.profiles[name];
-  if (!p) return `${name}: not in the factory's list of workflows`;
-  const roles = rolesOf(p);
-  const parts = [p.offered && roles.length ? `roles ${roles.join(" \u2192 ")}` : "roles chosen at triage"];
-  if (p.description) parts.push(p.description);
-  if (p.ceilingUSD && p.ceilingUSD > 0) parts.push(`up to ${usd(p.ceilingUSD * 1e6)}`);
-  if (p.testFirst) parts.push("tests first");
-  return `${name}: ${parts.join(" \u00b7 ")}`;
+  const head = el("p");
+  const words = !p ? ": not in the factory's list of workflows" : p.ceilingUSD ? ` \u00b7 up to ${usd(p.ceilingUSD * 1e6)}` : "";
+  head.append(el("strong", name), `${name === cat.defaultWorkflow ? " (default)" : ""}${words}`);
+  item.append(head);
+  if (!p) return item;
+  if (p.description) item.append(el("p", p.description));
+  const stages = stagesOf(p);
+  if (p.offered && stages.length) {
+    const list = el("ol", undefined, "workflow-stages");
+    list.append(...stages.map((s) => {
+      const does = stageDoes(s).join(", ");
+      return el("li", `${stageName(s.role)}${does && `: ${does}`}`);
+    }));
+    item.append(list);
+  } else item.append(el("p", "Triage chooses its stages for each task."));
+  const next = nextWorkflow(p);
+  if (next) item.append(el("p", next));
+  return item;
 }
 
-// escalationWords is where a workflow's failed run steps, or "" without an escalation.
-function escalationWords(p: CatalogueProfile | undefined): string {
-  const e = p?.escalation;
-  if (!e || (!e.outOfBudget && !e.notConverged)) return "";
-  const to = [e.outOfBudget && `out of budget goes to ${e.outOfBudget}`, e.notConverged && `not converged goes to ${e.notConverged}`].filter(Boolean);
-  return ` \u00b7 ${to.join("; ")}`;
-}
-
-// workflowLines are the workflows a repository's tasks may run, its default first, then every other one a
-// maintainer may pin, the same for every policy (WF4), each with where its failed run escalates.
-// Read-only (factory resources D9); empty without a catalogue.
-export function workflowLines(cat: Catalogue | null | undefined): string[] {
+// workflowLines are the workflows a repository's tasks may run, its default first, then every other one a maintainer may
+// pin, the same for every policy (WF4). Read-only (factory resources D9); empty without a catalogue.
+export function workflowLines(cat: Catalogue | null | undefined): DocumentFragment[] {
   if (!cat) return [];
   const def = cat.defaultWorkflow;
-  const line = (name: string) => `${profileLine(cat, name)}${escalationWords(cat.profiles[name])}`;
-  return [...(def ? [`Default ${line(def)}`] : []), ...Object.keys(cat.profiles).sort().filter((name) => name !== def).map(line)];
+  return [...(def ? [def] : []), ...Object.keys(cat.profiles).sort().filter((name) => name !== def)].map((name) => workflowItem(cat, name));
 }
 
````

- [ ] **Step 4: Say it in the reference, build, and see everything pass**

````diff
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -90,11 +90,12 @@ become labelled rows. Example captures: [desktop, light](/images/web-ui/merge-po
 | An operator (`policyManagement.operators`) | Approve or refuse a requested exception, once |
 
-**Workflows** on a repository's page says which workflow the repository runs by default, the
-other workflows a maintainer may pin, where an out-of-budget or not-converged run escalates, and
-each workflow's roles, description and dollar ceiling (`Default standard: roles implementer →
-reviewer · An implementer and a reviewer. · up to $5.10`). A workflow with no `template` says its
-roles are chosen at triage. It comes from the factory's
-[catalogue]({{< relref "/docs/reference/api.md#get-v1catalogueownername" >}}), and is left out when the
-factory did not answer. It writes nothing: pinning a workflow is not a setting.
+**Workflows** on a repository's page lists the workflows a task of this repository may run, the
+default first. Each one says what it is for, what one task may spend (`up to $5.10`), its stages in
+order, and where a failed task goes next (`If a check fails, moves to careful once, up to $13.60`).
+A stage says what it does here: how many parts the planner may split a task in, whether a plan waits
+for your approval, code search, the judge before the review, and how many rounds it may send the work
+back. A workflow with no `template` says that triage chooses its stages. The list comes from the
+factory's [catalogue]({{< relref "/docs/reference/api.md#get-v1catalogueownername" >}}), and is left out
+when the factory did not answer. It writes nothing: pinning a workflow is not a setting.
 
 The broker checks each of these on every request; a hidden button is only a convenience.
````

```bash
(cd web && npx tsc --noEmit && npx vitest run test/class-card-profiles.test.ts test/class-card.test.ts test/repository-page.test.ts && npm run build)
bash hack/docs.sh
```

- [ ] **Step 5: Look at it**

This makes a throwaway page with canned answers, outside the repository, and a script that opens it in light, in dark and 390 px wide. It needs Chromium for Playwright 1.56.0: `uv run --no-project --with playwright==1.56.0 playwright install chromium` fetches it if it is missing. Task 4 uses the same page.

```bash
seen="${TMPDIR:-/tmp}/maku-seen"; mkdir -p "$seen/site"
cat > "$seen/seen.ts" <<'TS'
// The two pages of this pull request with canned answers, and no broker.
// seen.html is a repository's page; ?page=plan is a plan of four issues, with &one of one, with &filed the first is filed.
import { makuPage } from "./preview/settings-fixtures";
import { newTaskForm } from "./src/newtask";
import { mountSettings } from "./src/settings";
import { mountShell } from "./src/shell";
import { applyTheme, initTheme } from "./src/theme";

const asked = new URLSearchParams(location.search);
const workflow = (over: object) => ({ template: "pair", roles: ["implementer", "reviewer"], tier: "standard", checks: true, testFirst: false, loop: "", offered: true, ceilingUSD: 5.1, ...over });
const profiles = {
  quick: workflow({ description: "One implementer. For changes a check can verify.", path: ["implementer", "CI", "merge gate"],
    stages: [{ role: "implementer" }], stepUp: "standard", stepUpCeilingUSD: 5.1 }),
  standard: workflow({ description: "One implementer, one reviewer. The default.", path: ["implementer", "reviewer", "CI", "merge gate"],
    stages: [{ role: "implementer" }, { role: "reviewer", rounds: 2 }], stepUp: "careful", stepUpCeilingUSD: 13.6 }),
  careful: workflow({ description: "Planned first, judged before review. For wide or unclear tasks.", ceilingUSD: 13.6, path: ["scoper", "tester", "implementer", "reviewer", "CI", "merge gate"],
    stages: [{ role: "scoper", maxParts: 4, approval: true }, { role: "tester", when: "repository.testFirst" },
      { role: "implementer", search: true, judge: "evidence", rounds: 2 }, { role: "reviewer", rounds: 2 }] }),
};
const catalogue = { repository: "Smana/maku", evaluation: { mode: "observe", controlPercent: 0 }, approveToMerge: true, maintainer: true, classes: [],
  defaultWorkflow: "standard", defaultFrom: "platform", profiles };

const text = (goal: string, file: string) => `## Goal\n${goal}\n\n## Why\nTenants sign in with their own identity provider, and the API must know which tenant a request belongs to.\n\n` +
  `## Files\n- ${file}\n- ${file.replace(".go", "_test.go")}\n\n## Acceptance check\n- \`go test ./internal/http/...\` passes\n\n## Out of scope\n- The sign-in page\n- Any change to billing\n`;
const issues = [
  { index: 1, title: "auth: verify the tenant's token on every route", body: text("Reject a request whose token names no known tenant.", "internal/http/auth.go") },
  { index: 2, title: "auth: return the tenant's roles from /me", body: text("Add the tenant's roles to /me.", "internal/http/me.go"), dependsOn: [1] },
  { index: 3, title: "auth: audit log for tenant sign-ins", body: text("Write one audit record per sign-in.", "internal/audit/signin.go"), dependsOn: [1] },
  { index: 4, title: "auth: remove the old session endpoint", body: text("Delete /session.", "internal/http/session.go"), dependsOn: [2, 3] },
].slice(0, asked.has("one") ? 1 : 4);
const choices = Object.entries(profiles).map(([name, p]) => ({ name, ...p }));
const check = (chosen = "standard") => ({
  id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, maintainer: true, workflow: "standard", wholePlans: true, repository: "acme/api",
  title: issues[0].title, body: issues[0].body, issues, defaultChoice: choices[1], activeChoice: choices.find((c) => c.name === chosen), workflowChoices: choices,
  filed: asked.has("filed") ? [{ index: 1, issue: 101, url: "https://github.com/acme/api/issues/101" }] : undefined,
  plan: { repository: "acme/api", budget: { ceilingUSD: 5.1 * issues.length }, issues: issues.map((i) => ({ ...i, profile: chosen === "standard" ? undefined : chosen })) },
});

const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = String(input), json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
  if (url.startsWith("/api/policy/repositories/Smana/maku")) return json({ ...makuPage, catalogue });
  if (url.endsWith("/check")) return json(check((JSON.parse(String(init?.body)) as { workflow?: string }).workflow));
  if (url === "/api/handoffs") return json({ id: "h1", ready: true, repository: "acme/api" });
  return json({ error: "not_found" }, 404);
}) as unknown as typeof fetch;

const theme = initTheme(), app = document.getElementById("app")!;
applyTheme(asked.get("theme") === "dark" ? "dark" : "light");
if (asked.get("page") === "plan") {
  const form = newTaskForm(get, ["acme/api"]);
  mountShell(app, { section: "rooms", title: "Rooms", get, theme }).main.append(form);
  form.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Tenants sign in with their own identity provider: the API verifies the tenant's token.";
  form.querySelector("form")!.requestSubmit();
} else void mountSettings(app, "/policies/Smana/maku", get, theme);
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
# look.py <folder> <page>: a page of seen.html in light, in dark and on a phone, with a screenshot of each.
import sys
from playwright.sync_api import sync_playwright

folder, what = sys.argv[1:]
with sync_playwright() as p:
    browser = p.chromium.launch()
    for name, width, height, theme in [("light", 1280, 900, "light"), ("dark", 1280, 900, "dark"), ("phone", 390, 844, "light")]:
        page = browser.new_page(viewport={"width": width, "height": height})
        page.goto(f"http://127.0.0.1:4197/seen.html?theme={theme}&page={what}")
        if what == "repo":
            page.click("details.repository-workflows > summary")
            print(f"{what}, {name}: {page.locator('.workflow-list > li').count()} workflows")
        else:
            start = page.locator('button[data-act="start-task"]').bounding_box()
            print(f"{what}, {name}: Start is {start['y']:.0f} px down, a screen is {height} px")
            assert start["y"] < 2 * height, "Start is more than two screens down"
        assert not page.evaluate("document.documentElement.scrollWidth > innerWidth"), "the page scrolls sideways"
        page.evaluate("scrollTo(0, 0)")
        page.screenshot(path=f"{folder}/{what.replace('&', '-')}-{name}.png", full_page=True)
    browser.close()
PY
cat > "$seen/look.sh" <<'SH'
# From the repository's root: look.sh <page>..., each one repo, plan, plan&one or plan&filed. It serves the built bundle's styles.
set -euo pipefail
seen=$(cd "$(dirname "$0")" && pwd)
cd web
npx esbuild --loader=ts --bundle --format=esm --target=es2022 --log-level=warning --outfile="$seen/site/seen.js" < "$seen/seen.ts"
cp -r ../internal/humanapi/ui/dist/. "$seen/seen.html" "$seen/site/"
SERVE_ROOT="$seen/site" PORT=4197 node preview/serve.mjs >/dev/null & trap "kill $!" EXIT
sleep 1
for page in "$@"; do uv run --quiet --no-project --with playwright==1.56.0 python "$seen/look.py" "$seen" "$page"; done
SH
bash "$seen/look.sh" repo
```

Expected: `3 workflows` three times, and no error about a sideways scroll. Then open the three images it leaves in `/tmp/maku-seen` (`repo-light.png`, `repo-dark.png`, `repo-phone.png`; on a phone, the bar across the page is where the first screen ends). Under the line that says where the default comes from, `standard` is first and says "(default)", and `careful` reads:

```text
careful · up to $13.60
Planned first, judged before review. For wide or unclear tasks.
1. Planner: splits in up to 4, waits for your approval on a Plan first task
2. Tests first
3. Implementer: with code search, judged before review, 2 rounds
4. Reviewer: 2 rounds
```

- [ ] **Step 6: Commit**

```bash
git add web/src/class-card.ts web/src/app.css web/test/class-card-profiles.test.ts internal/humanapi/ui/dist website/content/docs/reference/web-ui-settings.md
git commit -m "feat(web): show what each stage of a workflow does"
```

## Task 3: What a plan may spend, and when each issue starts

**Files:**
- Modify: `web/src/newtask.ts`, `website/content/docs/use/interfaces/web-ui.md`
- Generated: `internal/humanapi/ui/dist/`
- Test: `web/test/newtask.test.ts`

**Interfaces:**
- Consumes: the answer of `POST /api/handoffs/{id}/check`, unchanged: `activeChoice.ceilingUSD` and `activeChoice.stepUpCeilingUSD` for one task of the workflow the plan runs, `plan.budget.ceilingUSD`, `issues[].dependsOn`, `filed[]`
- Produces, inside `newtask.ts`:
  - `issueCount(checked: HandoffCheckResponse): number`
  - `upTo(eachUSD: number, count: number): string`
  - `orderWords(s: HandoffIssue, count: number, filed: FiledIssue[]): string`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -369,9 +369,4 @@ describe("newTaskForm", () => {
 
     await vi.waitFor(() => expect(root.querySelectorAll(".new-task-draft").length).toBe(2));
-    expect(root.querySelector(".new-task-slice-summary")?.textContent).toContain("2 pull requests will be filed in order");
-    const metas = [...root.querySelectorAll(".new-task-slice-meta")].map((m) => m.textContent);
-    expect(metas[0]).toContain("Slice 1 of 2");
-    expect(metas[1]).toContain("waits for #1");
-
     const startBtn = root.querySelector('button[data-act="start-task"]') as HTMLButtonElement;
     expect(startBtn.textContent).toBe("Start all 2");
@@ -386,4 +381,56 @@ describe("newTaskForm", () => {
 });
 
+describe("a plan, before it starts", () => {
+  const after = [[], [1], [1], [2, 3]];
+  // planned is the form with a plan of count issues on screen. Its budget is the default workflow's, whichever one runs.
+  const planned = async (count: number, over: Record<string, unknown> = {}) => {
+    const issues = after.slice(0, count).map((dependsOn, i) => ({ index: i + 1, title: `api: part ${i + 1}`, body: `## Goal\nPart ${i + 1}.`, dependsOn }));
+    const get = async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({
+      id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, maintainer: true, wholePlans: true, repository: "acme/api",
+      title: issues[0].title, body: issues[0].body, issues, plan: { repository: "acme/api", budget: { ceilingUSD: 5.1 * count }, issues }, ...over });
+    const root = newTaskForm(get as unknown as typeof fetch);
+    root.querySelector("textarea")!.value = "Tenants sign in with their own identity provider";
+    root.querySelector("form")!.requestSubmit();
+    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
+    return root;
+  };
+  const words = (root: HTMLElement, selector: string) => [...root.querySelectorAll(selector)].map((e) => e.textContent);
+
+  const standard = { name: "standard", ceilingUSD: 5.1 }, careful = { name: "careful", ceilingUSD: 13.6 };
+  it.each<[string, number, object | undefined, string]>([
+    ["one issue", 1, standard, "up to $5.10"],
+    ["one issue that may step up", 1, { ...standard, stepUpCeilingUSD: 13.6 }, "up to $5.10 \u00b7 up to $13.60 if it steps up"],
+    ["four issues", 4, standard, "up to $5.10 each, $20.40 in all"],
+    ["four issues that may step up", 4, { ...standard, stepUpCeilingUSD: 13.6 }, "up to $5.10 each, $20.40 in all \u00b7 up to $13.60 each, $54.40 in all if they step up"],
+    ["four issues on another workflow than the default", 4, careful, "up to $13.60 each, $54.40 in all"],
+    ["four issues when the factory did not answer", 4, undefined, "up to $20.40 in all"],
+  ])("says what it may spend: %s", async (_, count, activeChoice, want) => {
+    const workflow = (activeChoice as { name?: string } | undefined)?.name;
+    expect(words(await planned(count, { activeChoice, workflow }), ".workflow-row").at(-1)).toBe(`Cost${want}`);
+  });
+
+  it("says for each workflow what the four issues may spend", async () => {
+    const root = await planned(4, { workflow: "standard", defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
+    expect(words(root, 'select[name="workflow"] option')).toEqual(["standard (default, up to $5.10 each, $20.40 in all)", "careful (up to $13.60 each, $54.40 in all)"]);
+  });
+
+  it("says where it files, how many issues, and what each one starts after", async () => {
+    const root = await planned(4);
+    expect(words(root, ".new-task-repo")).toEqual(["acme/api"]);
+    expect(words(root, ".new-task-slice-summary")).toEqual(["Maku files 4 issues. Each one starts when the ones it waits for have merged."]);
+    expect(words(root, ".new-task-slice-meta")).toEqual(["1 of 4", "2 of 4 \u00b7 starts after 1", "3 of 4 \u00b7 starts after 1", "4 of 4 \u00b7 starts after 2 and 3"]);
+  });
+
+  it("names a filed issue by its number", async () => {
+    const root = await planned(4, { filed: [101, 102].map((n) => ({ index: n - 100, issue: n, url: `https://github.com/acme/api/issues/${n}` })) });
+    expect(words(root, ".new-task-slice-meta")).toEqual(["3 of 4 \u00b7 starts after #101", "4 of 4 \u00b7 starts after #102 and 3"]);
+  });
+
+  it("says neither an order nor a number of issues for one", async () => {
+    const root = await planned(1);
+    expect([words(root, ".new-task-repo"), words(root, ".new-task-slice-summary"), words(root, ".new-task-slice-meta")]).toEqual([["acme/api"], [], []]);
+  });
+});
+
 describe("a plan is filed once", () => {
   const filedAs = (n: number) => ({ index: n - 100, issue: n, url: `https://github.com/acme/web/issues/${n}` });
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/newtask.test.ts
```

Expected: seven failures. The first says `Expected: "Costup to $5.10 each, $20.40 in all"`, `Received: "Costup to $20.40"`. One shows a wrong amount: four issues on `careful` may spend $54.40, and the page says `up to $20.40`.

- [ ] **Step 3: Say the amount of each, of all, and the order**

The plan's own budget is a sum on the repository's default workflow. The broker does not change it when a maintainer picks another one, since a revision may not touch the budget (`intake.Revise`). So the page counts with the ceiling of the workflow the plan runs: that is what each issue may spend once filed.

````diff
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -99,5 +99,5 @@ interface HandoffCheckResponse {
   plan?: {
     repository?: string;
-    budget?: { ceilingUSD?: number; stepUpCeilingUSD?: number };
+    budget?: { ceilingUSD?: number };
     issues?: PlanIssue[];
   };
@@ -168,12 +168,27 @@ function cardRow(label: string, value: string): HTMLElement {
 }
 
-function choiceLabel(c: WorkflowChoice, isDefault: boolean): string {
+// issueCount is how many issues a start files: the whole plan, or its first issue from a broker that files one.
+const issueCount = (checked: HandoffCheckResponse): number => checked.wholePlans ? Math.max(checked.issues?.length ?? 0, 1) : 1;
+
+// upTo is what count issues may spend, each one and all together.
+const upTo = (eachUSD: number, count: number): string =>
+  `up to ${usd(eachUSD * 1e6)}${count > 1 ? ` each, ${usd(eachUSD * count * 1e6)} in all` : ""}`;
+
+function choiceLabel(c: WorkflowChoice, isDefault: boolean, count: number): string {
   const parts: string[] = [];
   if (isDefault) parts.push("default");
   if (c.description) parts.push(c.description);
-  if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(`up to ${usd(c.ceilingUSD * 1e6)}`);
+  if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(upTo(c.ceilingUSD, count));
   return parts.length > 0 ? `${c.name} (${parts.join(", ")})` : c.name;
 }
 
+// orderWords is an issue's place in its plan and what it starts after: an issue filed already by its number, any other by
+// its place.
+function orderWords(s: HandoffIssue, count: number, filed: FiledIssue[]): string {
+  const after = (s.dependsOn ?? []).map((d) => { const f = filed.find((x) => x.index === d); return f ? `#${f.issue}` : `${d}`; });
+  const last = after.pop();
+  return `${s.index} of ${count}${last ? ` \u00b7 starts after ${after.length ? `${after.join(", ")} and ` : ""}${last}` : ""}`;
+}
+
 function renderPlanCard(checked: HandoffCheckResponse): HTMLElement {
   const section = el("section", { className: "workflow-card" });
@@ -209,11 +224,12 @@ function renderPlanCard(checked: HandoffCheckResponse): HTMLElement {
   }
 
-  const ceiling = checked.plan?.budget?.ceilingUSD || choice?.ceilingUSD || 0;
-  const stepUp = checked.plan?.budget?.stepUpCeilingUSD || choice?.stepUpCeilingUSD || 0;
-  if (ceiling > 0) {
-    let cost = `up to ${usd(ceiling * 1e6)}`;
-    if (stepUp > ceiling) cost += ` \u00b7 up to ${usd(stepUp * 1e6)} if it steps up`;
-    head.append(cardRow("Cost", cost));
-  }
+  // What each issue may spend is its workflow's. The plan's own budget is their sum on the repository's default workflow,
+  // whichever one a maintainer picked: it is shown only when the factory did not name the workflow's.
+  const count = issueCount(checked);
+  const each = choice?.ceilingUSD || 0, stepUp = choice?.stepUpCeilingUSD || 0, sum = checked.plan?.budget?.ceilingUSD || 0;
+  if (each > 0) {
+    const higher = stepUp > each ? ` \u00b7 ${upTo(stepUp, count)} if ${count > 1 ? "they step" : "it steps"} up` : "";
+    head.append(cardRow("Cost", upTo(each, count) + higher));
+  } else if (sum > 0) head.append(cardRow("Cost", `up to ${usd(sum * 1e6)}${count > 1 ? " in all" : ""}`));
   if (issue?.outcomeNote) {
     head.append(el("p", { className: "hint", textContent: issue.outcomeNote }));
@@ -584,5 +600,5 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     currentChecked = checked;
     const filed = checked.filed ?? [];
-    const total = checked.wholePlans ? Math.max(checked.issues?.length ?? 0, 1) : 1;
+    const total = issueCount(checked);
     const allFiled = filed.length >= total;
     plan = allFiled ? "" : checked.id; // a filed plan is done with: the next visit starts afresh
@@ -605,16 +621,12 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     }
     if (multiSlices) {
+      if (repoName) kids.push(el("p", { className: "hint new-task-repo", textContent: repoName }));
       if (filed.length === 0) {
-        kids.push(
-          el("p", {
-            className: "hint new-task-slice-summary",
-            textContent: `${multiSlices.length} pull requests will be filed in order on ${repoName ?? "this repository"}.`,
-          }),
-        );
+        kids.push(el("p", { className: "hint new-task-slice-summary",
+          textContent: `Maku files ${total} issues. Each one starts when the ones it waits for have merged.` }));
       }
       for (const s of multiSlices) {
         if (filed.some((f) => f.index === s.index)) continue;
-        const deps = s.dependsOn?.length ? ` · waits for ${s.dependsOn.map((d) => `#${d}`).join(", ")}` : "";
-        kids.push(renderDraft(undefined, s.title, s.body, `Slice ${s.index} of ${multiSlices.length}${deps}`));
+        kids.push(renderDraft(undefined, s.title, s.body, orderWords(s, total, filed)));
       }
     } else {
@@ -665,5 +677,5 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
       const wfSelect = named(el("select", { name: "workflow" }), "Workflow");
       for (const c of choices) {
-        const opt = el("option", { value: c.name, textContent: choiceLabel(c, c.name === defaultWF) });
+        const opt = el("option", { value: c.name, textContent: choiceLabel(c, c.name === defaultWF, issueCount(checked)) });
         if (c.name === activeWF) opt.selected = true;
         wfSelect.append(opt);
````

- [ ] **Step 4: Say it in the guide, build, and see everything pass**

````diff
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -79,5 +79,6 @@ that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a ba
    (`up to $5.10`, plus what a step-up would cost). If it asks a question, answer it or press
    **Accept recommendation**.
-2. A plan of several pull requests shows each slice and what it waits for.
+2. A plan of several pull requests says what each issue may spend and all of them together
+   (`up to $5.10 each, $20.40 in all`), and when each one starts (`2 of 4 · starts after 1`).
 3. Maintainers (or writers, where the factory allows it) get **Start** or **Start all N**. The
    broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.
````

```bash
(cd web && npx tsc --noEmit && npx vitest run test/newtask.test.ts && npm run build)
bash hack/docs.sh
```

- [ ] **Step 5: Commit**

```bash
git add web/src/newtask.ts web/test/newtask.test.ts internal/humanapi/ui/dist website/content/docs/use/interfaces/web-ui.md
git commit -m "feat(web): say what each issue of a plan may spend and when it starts"
```

## Task 4: Titles first, each text on a click

For a plan of four short issues, Start is now 2,494 px down on a desktop and 2,827 px down on a phone, where a screen is 844 px high.

**Files:**
- Modify: `web/src/newtask.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/use/interfaces/web-ui.md`, `website/content/docs/use/workflow/your-first-task.md`
- Generated: `internal/humanapi/ui/dist/`
- Test: `web/test/newtask.test.ts`

**Interfaces:**
- Consumes: `orderWords` and `issueCount` from task 3; the page and the script from task 2, step 6
- Produces, inside `newtask.ts`: `renderDraft(title?: string, body?: string, place?: string): HTMLDetailsElement`, one issue, and `repoLine(repo?: string): HTMLElement[]`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -310,4 +310,7 @@ describe("newTaskForm", () => {
     await vi.waitFor(() => expect(root.querySelector(".new-task-question")).not.toBeNull());
     expect(root.querySelector(".new-task-q-text")?.textContent).toBe("Which install URL?");
+    // Under it, the issue drafted so far: the repository Maku chose, and the text a click away.
+    expect(root.querySelector(".new-task-repo")?.textContent).toBe("Smana/maku");
+    expect(root.querySelector("details.new-task-draft:not([open]) pre")?.textContent).toContain("Broken link.");
     expect(root.querySelector('button[data-act="start-task"]')).toBeNull();
 
@@ -431,4 +434,25 @@ describe("a plan, before it starts", () => {
     expect([words(root, ".new-task-repo"), words(root, ".new-task-slice-summary"), words(root, ".new-task-slice-meta")]).toEqual([["acme/api"], [], []]);
   });
+
+  // On a phone, four texts put the workflow and Start three screens down.
+  const texts = (root: HTMLElement) => [...root.querySelectorAll<HTMLDetailsElement>("details.new-task-draft")];
+  it.each<[string, number]>([["one issue", 1], ["four issues", 4]])("shows the titles of %s, then the workflow and Start, each text a click away", async (_, count) => {
+    const root = await planned(count, { defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
+    expect(texts(root).map((d) => [d.querySelector("summary > h3")!.textContent, d.open])).toEqual(after.slice(0, count).map((_, i) => [`api: part ${i + 1}`, false]));
+    expect([...root.querySelector(".new-task-preview")!.children].slice(-4).map((part) => part.className)).toEqual(["new-task-issues", "new-task-options", "new-task-stale", "new-task-actions"]);
+    texts(root).at(-1)!.querySelector("summary")!.click();
+    expect(texts(root).map((d) => d.open)).toEqual(after.slice(0, count).map((_, i) => i === count - 1));
+    expect(texts(root).at(-1)!.querySelector("pre")!.textContent).toBe(`## Goal\nPart ${count}.`);
+  });
+
+  it("keeps the texts someone opened when they pick another workflow", async () => {
+    const root = await planned(4, { defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
+    texts(root)[1].open = true;
+    const workflow = root.querySelector<HTMLSelectElement>('select[name="workflow"]')!;
+    workflow.value = "careful";
+    workflow.dispatchEvent(new Event("change"));
+    await vi.waitFor(() => expect(workflow.isConnected).toBe(false));
+    expect(texts(root).map((d) => d.open)).toEqual([false, true, false, false]);
+  });
 });
 
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/newtask.test.ts
```

Expected: four failures. Two say `expected [] to deeply equal`: no issue is a fold yet.

```bash
bash "${TMPDIR:-/tmp}/maku-seen/look.sh" plan
```

Expected: `AssertionError: Start is more than two screens down`.

- [ ] **Step 3: Fold each issue under its title**

One issue folds like four, and so does the draft under a planner's question. Picking another workflow draws the plan again, so a text someone opened is opened again.

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -448,4 +448,6 @@ appears turned under `reduce`). No glyph (▸), no native triangle, no fold draw
 step's line, a tool row, a plumbing fold, a brief, Run setup, the session toggle, an approval's
 details and the raw log all read alike. A flex summary spaces it with its gap.
+A plan in the New task form shows each issue as a fold: the title over its place in the plan
+(`2 of 4 · starts after 1`), the text inside. The workflow and Start then never sit under the texts.
 
 ### Focus ring
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2257,5 +2257,5 @@ button.copy-command { min-height: 0; padding: 0 8px; font-size: var(--text-small
 .new-task-form { display: grid; gap: 10px; }
 :is(.new-task-form, .new-task-preview) :is(select, button) { min-height: var(--hit); }
-.new-task-form .hint, .new-task-plan-title, .new-task-room { margin: 0; }
+:is(.new-task-form, .new-task-preview) .hint, .new-task-plan-title, .new-task-room { margin: 0; }
 .new-task-stale { margin: 0; padding: 8px 12px; border: 1px solid var(--warning-border); border-radius: var(--radius-control); color: var(--warning-foreground); background: color-mix(in srgb, var(--warning) 12%, var(--card)); }
 .new-task-text { display: grid; gap: 4px; }
@@ -2274,6 +2274,10 @@ button.copy-command { min-height: 0; padding: 0 8px; font-size: var(--text-small
 .project-new-task:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
 .new-task-preview { display: grid; gap: 10px; border-top: 1px solid var(--border); padding-top: 12px; }
-.new-task-title { margin: 0; font-size: var(--text-body); font-weight: 700; }
-.new-task-body { margin: 4px 0 0; padding: 10px 12px; background: var(--muted); border-radius: var(--radius-control); white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--text-small); }
+/* A plan's issues: each a row, its title over its place in the plan, that opens on its text. */
+.new-task-draft + .new-task-draft { border-top: 1px solid var(--border); }
+.new-task-draft > summary { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: baseline; }
+.new-task-title { margin: 0; font-size: var(--text-body); font-weight: 700; overflow-wrap: anywhere; }
+.new-task-slice-meta { grid-column: 2; color: var(--muted-foreground); font-size: var(--text-small); }
+.new-task-body { margin: 0 0 8px; padding: 10px 12px; background: var(--muted); border-radius: var(--radius-control); white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--text-small); }
 .new-task-check { display: inline-flex; gap: 6px; align-items: center; }
 .new-task-question { display: grid; gap: 8px; padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--background); }
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -569,17 +569,19 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
 
     const kids: HTMLElement[] = [box];
-    if (h.title || h.body) {
-      kids.push(renderDraft(h.repository, h.title, h.body));
-    }
+    if (h.title || h.body) kids.push(...repoLine(h.repository), renderDraft(h.title, h.body));
     preview.replaceChildren(...kids);
     focusOn(answerInput);
   };
 
-  const renderDraft = (repo?: string, title?: string, body?: string, meta?: string): HTMLElement => {
-    const draft = el("div", { className: "new-task-draft" });
-    if (repo) draft.append(el("p", { className: "hint new-task-repo", textContent: repo }));
-    if (meta) draft.append(el("p", { className: "hint new-task-slice-meta", textContent: meta }));
-    if (title) draft.append(el("h3", { className: "new-task-title", textContent: title }));
-    if (body) draft.append(el("pre", { className: "new-task-body", textContent: body }));
+  // repoLine says which repository a plan is for: Maku may have chosen it.
+  const repoLine = (repo?: string): HTMLElement[] => repo ? [el("p", { className: "hint new-task-repo", textContent: repo })] : [];
+
+  // renderDraft is one issue: its title and its place in the plan, and its text on a click.
+  const renderDraft = (title = "", body = "", place = ""): HTMLDetailsElement => {
+    const draft = el("details", { className: "new-task-draft" });
+    const row = el("summary");
+    row.append(el("h3", { className: "new-task-title", textContent: title }));
+    if (place) row.append(el("span", { className: "new-task-slice-meta", textContent: place }));
+    draft.append(row, el("pre", { className: "new-task-body", textContent: body }));
     return draft;
   };
@@ -620,19 +622,18 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
       return;
     }
-    if (multiSlices) {
-      if (repoName) kids.push(el("p", { className: "hint new-task-repo", textContent: repoName }));
-      if (filed.length === 0) {
-        kids.push(el("p", { className: "hint new-task-slice-summary",
-          textContent: `Maku files ${total} issues. Each one starts when the ones it waits for have merged.` }));
-      }
-      for (const s of multiSlices) {
-        if (filed.some((f) => f.index === s.index)) continue;
-        kids.push(renderDraft(undefined, s.title, s.body, orderWords(s, total, filed)));
-      }
-    } else {
-      const title = checked.title || issue?.title;
-      const body = checked.body || issue?.body;
-      kids.push(renderDraft(repoName, title, body));
+    kids.push(...repoLine(repoName));
+    if (multiSlices && filed.length === 0) {
+      kids.push(el("p", { className: "hint new-task-slice-summary",
+        textContent: `Maku files ${total} issues. Each one starts when the ones it waits for have merged.` }));
     }
+    // A text someone opened stays open when another choice draws the plan again.
+    const open = new Set([...preview.querySelectorAll(".new-task-draft[open] .new-task-title")].map((t) => t.textContent));
+    const drafts = multiSlices
+      ? multiSlices.filter((s) => !filed.some((f) => f.index === s.index)).map((s) => renderDraft(s.title, s.body, orderWords(s, total, filed)))
+      : [renderDraft(checked.title || issue?.title, checked.body || issue?.body)];
+    for (const d of drafts) d.open = open.has(d.querySelector(".new-task-title")!.textContent);
+    const list = el("div", { className: "new-task-issues" });
+    list.append(...drafts);
+    kids.push(list);
     if (checked.project) {
       kids.push(el("p", {
````

- [ ] **Step 4: Say it in the guides, build, and see everything pass**

````diff
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -79,6 +79,7 @@ that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a ba
    (`up to $5.10`, plus what a step-up would cost). If it asks a question, answer it or press
    **Accept recommendation**.
-2. A plan of several pull requests says what each issue may spend and all of them together
-   (`up to $5.10 each, $20.40 in all`), and when each one starts (`2 of 4 · starts after 1`).
+2. Click an issue's title to read its text. A plan of several pull requests says what each issue may
+   spend and all of them together (`up to $5.10 each, $20.40 in all`), and when each one starts
+   (`2 of 4 · starts after 1`).
 3. Maintainers (or writers, where the factory allows it) get **Start** or **Start all N**. The
    broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.
--- a/website/content/docs/use/workflow/your-first-task.md
+++ b/website/content/docs/use/workflow/your-first-task.md
@@ -120,6 +120,6 @@ More: [Coding agents]({{< relref "/docs/use/interfaces/coding-agents.md" >}}).
 **2. Describe the fix** in a few sentences, pick the repository (or **Auto**), and press **Plan**.
 
-**3. Read the plan:** the drafted issue, **Workflow**, **Will run** and the cost. Answer the
-planner's question if it asks one, or press **Accept recommendation**.
+**3. Read the plan:** the drafted issue (click its title to open it), **Workflow**, **Will run** and
+the cost. Answer the planner's question if it asks one, or press **Accept recommendation**.
 
 **4. Press Start.** Maku files the issue for your GitHub login, labels it, and links its room.
````

```bash
(cd web && npx tsc --noEmit && npx vitest run test/newtask.test.ts test/polish.test.ts test/type-scale.test.ts test/layout.test.ts && npm run build)
bash hack/docs.sh
```

- [ ] **Step 5: Look at it, on a phone too**

```bash
bash "${TMPDIR:-/tmp}/maku-seen/look.sh" plan 'plan&one' 'plan&filed'
```

Expected: no error, and for four issues Start is about 955 px down on a desktop and 1,240 px down on a phone. The script also fails when a page scrolls sideways. Then open the images in `/tmp/maku-seen`:

- `plan-phone.png`: four titles, "1 of 4" to "4 of 4 · starts after 2 and 3", then the workflow and **Start all 4**
- `plan-filed-light.png`: "1 of 4 issues is filed: #101", then "2 of 4 · starts after #101" and **File the rest**
- `plan-one-dark.png`: one title, no order, and "up to $5.10 · up to $13.60 if it steps up"

- [ ] **Step 6: Commit**

```bash
git add web/src/newtask.ts web/src/app.css web/DESIGN.md web/test/newtask.test.ts internal/humanapi/ui/dist website/content/docs/use/interfaces/web-ui.md website/content/docs/use/workflow/your-first-task.md
git commit -m "feat(web): show a plan's titles, and each text on a click"
```

## Task 5: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat: the pages say what a workflow does and what a plan may spend`

Description:

> A repository's page listed only the roles of its workflows. New task showed one amount without saying what it covered, and the full text of every issue above Start.
>
> - **Workflows, on a repository's page.** Each stage says what it does: the split, plan approval, code search, the judge, the rounds. Then where a failed task goes: "If a check fails, moves to careful once, up to $13.60".
> - **What a plan may spend, on New task.** "up to $5.10 each, $20.40 in all".
> - **The amount follows the workflow you pick.** Four issues on `careful` said $20.40, the default's amount. They may spend $54.40, and the page now says so.
> - **When each issue starts.** "2 of 4 · starts after 1", or "starts after #101" once that one is filed.
> - **Titles first.** Each text opens on a click. On a phone, Start was three screens down; it is now half a screen below the first.
>
> `GET /v1/catalogue/{owner}/{name}` has two new fields for a workflow, `stages` and `stepUpAsks`, and leaves out the next workflow where the repository sets `workflow.stepUp: off`. The factory and the broker can be upgraded in either order: until both are, the page shows the role names, as before.

- [ ] **Step 3: Try it on the platform**

After the deploy, open a repository's page and unfold **Workflows**. Compare `careful` with what `maku workflow show careful --config FILE MANIFEST...` prints from the platform's files. Then, on a phone, ask **New task** for something that takes several pull requests, and read the plan without starting it.

## Deviations and choices

| Point | What the plan does |
|---|---|
| Plan approval | The page says "waits for your approval on a Plan first task". A plan waits only on such a task, and never where the repository sets `workflow.planGate: auto`. "Waits for your approval" alone would be false for every other task |
| Tests first | The stage is listed only where the repository runs it. Elsewhere the page would promise tests that nobody writes |
| Rounds | An implementer's rounds show with a judge, a reviewer's always |
| Where a failed task goes | With `workflow.stepUp: ask`, "a maintainer can move it to careful once". With `off`, or when a person takes over, nothing. The older `escalation` form has its own two sentences |
| `stepUpAsks` | One field more than the spec names, for the `ask` case |
| A step-up of four issues | The same words as the base amount: "up to $13.60 each, $54.40 in all if they step up" |
| A catalogue the broker cannot read | "up to $20.40 in all", from the plan's own budget: the amount of each is not known |
| The repository of a plan | It has its own line, for one issue and for four. The new sentence no longer names it, and Maku may have chosen it |
| One issue | It folds too. The spec speaks of slices, and one rule is simpler than two |
| `model`, `effort` and `when` of a stage | In the catalogue, on no page yet. The Workflows page shows them |
| The size of the catalogue | At most 19 workflows of 8 stages, about 17 KB more. The broker reads up to 64 KiB |
| The shipped description of `careful` | Plan 5 changes it |
| The same amounts elsewhere | `maku start` and a coding agent's plan still show the plan's own sum after a workflow is picked. The spec names only the page |
