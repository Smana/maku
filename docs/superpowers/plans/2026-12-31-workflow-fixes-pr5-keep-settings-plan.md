# A Shipped Workflow Keeps Its Settings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A platform that changes one key of a shipped workflow keeps the rest of it, and sees what an upgrade changes before it applies it. Each task records which version of its workflow it ran, and each run its tokens by kind. A scoper runs on the model its workflow names.

**Architecture:** One pure function lays the platform's entry over the shipped workflow. A second one lists the settings of the result, each with where it comes from. The new command prints that list, and compares it with the shipped workflows of past releases, which the binary carries. The version of a workflow is a hash of the same list. The Workflows page of April can call both functions.

**Tech Stack:** Go, controller-gen for the CRDs, `golang.org/x/mod/semver` (already in `go.mod`, through another module), Hugo pages.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 4: faults F1, F2 and F12, decisions WS1, WS2 and WS13. Also the row on `careful` in section 6 and the first two notes of "At the upgrade". This is pull request 5 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plans 1 to 4 of this series applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package. The failing test comes first.
- `MergeWorkflow` and `WorkflowSettings` stay pure: no I/O, no logger, no change to their arguments. The Workflows page will call them.
- An entry that writes `stages`, `template`, `tier`, `loop` or `checks` runs what it runs today. Two things can change: the number of stall steps (task 3) and the scoper's model (task 8).
- The CRDs come from the Go types: run `task crd:gen` after changing one, and never edit a generated file by hand.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "quick steps up to standard, whose budget is now lower: set workflows.quick.budget to light, or workflows.quick.stepUp to none"
  - "loops.careful replaces the shipped careful workflow, which loses plan, search, split: write workflows.careful.overrides instead, or its stages to add or remove one; refused in the release that refuses templates (WS1)"
  - "Nothing you take from the shipped workflows changed since v0.67.0."
  - "Planned first, judged before review. For wide or unclear tasks."

## From an entry to a workflow

```mermaid
flowchart TD
  entry["An entry for quick, standard or careful"] --> whole{"Does it write<br/>stages, template, tier,<br/>loop or checks?"}
  whole -->|yes| own["It is the workflow, as written"]
  whole -->|no| row{"Does a loops row set<br/>more than models and<br/>default's stallSteps?"}
  row -->|no| shipped["Start from the shipped workflow"]
  row -->|yes| older["Start from its older form, and warn"]
  shipped --> lay["Lay the entry's keys over it: MergeWorkflow"]
  older --> lay
  lay --> runs["What the factory runs"]
  own --> runs
  runs --> list["Each setting and where it comes from: WorkflowSettings"]
  list --> show["maku workflow show"]
  list --> hash["The version a task records"]
```

## File map

| File | Responsible for |
|---|---|
| `internal/factory/config/shipped.go` (new) | When an entry starts from a shipped workflow, the merge, the overrides and why one is refused, and which `loops` row still replaces a workflow |
| `internal/factory/config/workflows.go` | The shipped workflows, and filling a config with them through the merge |
| `internal/factory/config/config.go` | Keeps what the file wrote before the shipped workflows join it, and adds the warnings |
| `internal/factory/config/mergepolicy.go` | The types behind `workflows.<name>`, `overrides` included, and their refusals |
| `internal/factory/config/definition.go` | The same rule for `maku workflow dry-run --file`, and the stall steps of a workflow written as stages |
| `internal/factory/config/evaluation.go` | Which keys of a `loops` row a workflow's stages set themselves |
| `internal/factory/config/workflowsettings.go` (new) | Each setting of a workflow with where it comes from, and what changed since a release |
| `internal/factory/config/shipped_releases.yaml` (new) | The shipped workflows of each release that changed one |
| `internal/factory/config/resolvedhash.go` | The version of a workflow |
| `internal/app/maku_workflow.go` (new), `internal/app/maku.go` | `maku workflow show` |
| `internal/app/maku_config.go` | `maku config validate` also prints what the factory would log when it starts |
| `internal/app/maku_policy.go` | The loader that `maku policy` and the new command share |
| `internal/factory/reconciler/profile.go`, `stepup.go`, `reconciler.go` | The version on the task, and the tokens by kind on its runs |
| `internal/factory/meter/meter.go` | A run's tokens by kind, which only grow |
| `internal/factory/reconciler/implement.go` | Which model a run gets: the scoper's is looked up by its stage first |
| `api/factory/v1alpha1/task_types.go`, `factoryconfig_types.go` | `status.profile.hash`, `status.runs[].tokensByKind`, and what `spec.workflows` says |
| `website/content/docs/` | `reference/config.md`, `reference/cli.md`, `reference/task-crd.md`, `operate/upgrading.md`, `concepts/factory.md`, `concepts/glossary.md`, `concepts/roles.md`, `use/interfaces/cli.md` |

## Task 1: An entry keeps the keys it leaves out

Fault F1. An entry for `quick`, `standard` or `careful` with none of `stages`, `template`, `tier`, `loop` and `checks` starts from the shipped workflow. Every key it writes wins.

**Files:**
- Create: `internal/factory/config/shipped.go`, `internal/factory/config/testdata/platform-workflows.yaml`
- Modify: `internal/factory/config/workflows.go`, `config.go`, `definition.go` and `mergepolicy.go`, `api/factory/v1alpha1/factoryconfig_types.go`
- Modify: `website/content/docs/concepts/factory.md`, `concepts/glossary.md`, `reference/config.md`, `operate/upgrading.md`
- Generated: `config/crd/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml`, and `factory/factory.yaml` in each of `internal/install/testdata/golden/generic`, `ghes` and `zitadel-eso`
- Test: `internal/factory/config/shipped_test.go` (new), `internal/factory/config/workflows_test.go`

**Interfaces:**
- Consumes: `ShippedWorkflows() (map[string]HarnessProfile, map[string]Template, map[string]Loop)`, `HarnessProfile`, `(*Config).CompileCandidate(name string, rawYAML []byte) (HarnessProfile, Stages, error)`
- Produces:
  - `MergeWorkflow(shipped, e HarnessProfile) HarnessProfile`
  - `shippedNames() []string`: quick, standard, careful
  - `startsFromShipped(name string, e HarnessProfile) bool`
  - `shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile`
  - `(*Config).canSplit() bool`, `(*Config).inheritsStepUp(name string) bool`
  - `Config.written`, a struct with the file's own `workflows map[string]HarnessProfile` and `loops map[string]Loop`

- [ ] **Step 1: Write the failing tests**

`TestShippedWorkflowsNeverOverride` pinned the old rule. It keeps its body, which holds for an entry written whole, and takes a name that says so. The file in `testdata` is a copy of what the reference platform writes today.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/shipped_test.go
@@ -0,0 +1,135 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"os"
+	"reflect"
+	"strings"
+	"testing"
+)
+
+// metered is a factory that may split and may put a role on gemini-standard: priced runs, each with
+// a gateway identity.
+var metered = strings.Replace(priced, "  prices: {", "  prices: {gemini-standard: {input: 1.50, cacheRead: 0.15, output: 7.50}, ", 1) + gatewayIdentity
+
+// WS1: a key an entry for a shipped workflow leaves out comes from the shipped one (fault F1).
+func TestAnEntryChangesOnlyTheKeysItWrites(t *testing.T) {
+	for name, tc := range map[string]struct {
+		entry  string
+		change func(*HarnessProfile)
+	}{
+		"no key":      {"careful: {}", func(*HarnessProfile) {}},
+		"models":      {"careful: {models: {reviewer: gemini-standard}}", func(p *HarnessProfile) { p.Models = map[string]ModelAlias{"reviewer": "gemini-standard"} }},
+		"effort":      {"careful: {effort: {scoper: low}}", func(p *HarnessProfile) { p.Effort = map[string]Effort{"scoper": "low"} }},
+		"budget":      {"careful: {budget: standard}", func(p *HarnessProfile) { p.Budget = "standard" }},
+		"description": {"careful: {description: Ours.}", func(p *HarnessProfile) { p.Description = "Ours." }},
+		"stepUp":      {"quick: {stepUp: careful}", func(p *HarnessProfile) { p.StepUp = WorkflowCareful }},
+		"stepUp none": {"standard: {stepUp: none}", func(p *HarnessProfile) { p.StepUp = "" }},
+		"escalation, in the step-up's place": {"standard: {escalation: {notConverged: careful}}", func(p *HarnessProfile) {
+			p.StepUp, p.Escalation = "", &Escalation{NotConverged: WorkflowCareful}
+		}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			workflow, _, _ := strings.Cut(tc.entry, ":")
+			want := mustParse(t, metered).HarnessProfiles[workflow]
+			tc.change(&want)
+			if got := mustParse(t, metered+"workflows: {"+tc.entry+"}\n").HarnessProfiles[workflow]; !reflect.DeepEqual(got, want) {
+				t.Fatalf("got  %+v\nwant %+v", got, want)
+			}
+		})
+	}
+}
+
+// A platform's own careful row still puts the older form in the shipped workflow's place: the entry's keys
+// go over that.
+func TestAnEntryBesideALoopsRow(t *testing.T) {
+	p := mustParse(t, metered+"workflows: {careful: {models: {reviewer: gemini-standard}}}\nloops: {careful: {scope: scoper}}\n").HarnessProfiles[WorkflowCareful]
+	if p.Template != "pair" || p.Tier != "frontier" || p.Loop != WorkflowCareful || p.Models["reviewer"] != "gemini-standard" {
+		t.Fatalf("got %+v", p)
+	}
+}
+
+// models and effort merge role by role, and the shipped maps are not written to.
+func TestMergeWorkflowMergesRoleByRole(t *testing.T) {
+	shipped := HarnessProfile{Models: map[string]ModelAlias{"scoper": "tier-light", "reviewer": "tier-light"}, Effort: map[string]Effort{"scoper": "low"}}
+	got := MergeWorkflow(shipped, HarnessProfile{Models: map[string]ModelAlias{"reviewer": "tier-frontier"}, Effort: map[string]Effort{"reviewer": "medium"}})
+	want := HarnessProfile{
+		Models: map[string]ModelAlias{"scoper": "tier-light", "reviewer": "tier-frontier"},
+		Effort: map[string]Effort{"scoper": "low", "reviewer": "medium"},
+	}
+	if !reflect.DeepEqual(got, want) {
+		t.Fatalf("got  %+v\nwant %+v", got, want)
+	}
+	if shipped.Models["reviewer"] != "tier-light" || len(shipped.Effort) != 1 {
+		t.Fatalf("the shipped workflow was changed: %+v", shipped)
+	}
+}
+
+// The reference platform's 19 lines and the six that change the same settings give the same workflows.
+func TestSixLinesCompileToWhatNineteenDo(t *testing.T) {
+	whole, err := os.ReadFile("testdata/platform-workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	long, short := mustParse(t, metered+string(whole)), mustParse(t, metered+`workflows:
+  standard:
+    models: {reviewer: gemini-standard}
+    effort: {reviewer: medium}
+  careful:
+    models: {scoper: gemini-standard, reviewer: gemini-standard}
+    effort: {scoper: low, reviewer: medium}
+`)
+	for _, name := range shippedNames() {
+		a, b := long.HarnessProfiles[name], short.HarnessProfiles[name]
+		aStages, aTemplate, aErr := long.compile(name, a)
+		bStages, bTemplate, bErr := short.compile(name, b)
+		if aErr != nil || bErr != nil || !reflect.DeepEqual(aStages, bStages) || !reflect.DeepEqual(aTemplate, bTemplate) {
+			t.Errorf("%s: %+v %+v (%v)\n%+v %+v (%v)", name, aStages, aTemplate, aErr, bStages, bTemplate, bErr)
+		}
+		a.Stages, b.Stages = nil, nil // compared compiled: checks true and unset are the same
+		if !reflect.DeepEqual(a, b) {
+			t.Errorf("%s: %+v\n%+v", name, a, b)
+		}
+	}
+}
+
+// A budget that makes the shipped step-up impossible is refused with the fix; a step-up the
+// platform wrote keeps the plain refusal.
+func TestABudgetThatBreaksTheShippedStepUpSaysTheFix(t *testing.T) {
+	const fix = "quick steps up to standard, whose budget is now lower: set workflows.quick.budget to light, or workflows.quick.stepUp to none"
+	for name, tc := range map[string]struct{ workflows, want string }{
+		"the shipped step-up":      {"standard: {budget: light}", fix},
+		"beside another key":       {"standard: {budget: light}, quick: {description: Ours.}", fix},
+		"the fix, by the budget":   {"standard: {budget: light}, quick: {budget: light}", ""},
+		"the fix, by the step-up":  {"standard: {budget: light}, quick: {stepUp: none}", ""},
+		"a step-up platform wrote": {"standard: {budget: light}, quick: {stepUp: standard}", "workflows.quick.stepUp: standard has a lower ceiling than quick"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			_, err := Parse([]byte(metered + "workflows: {" + tc.workflows + "}\n"))
+			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
+				t.Fatalf("got %v\nwant %s", err, tc.want)
+			}
+		})
+	}
+}
+
+// maku workflow dry-run --file reads a definition as the factory would: a few keys of a shipped
+// workflow are enough, and another workflow still needs its stages.
+func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
+	c := mustParse(t, metered)
+	for name, def := range map[string]string{
+		"the entry alone": "models: {reviewer: gemini-standard}",
+		"a document":      "workflows: {careful: {models: {reviewer: gemini-standard}}}",
+	} {
+		t.Run(name, func(t *testing.T) {
+			p, st, err := c.CompileCandidate(WorkflowCareful, []byte(def))
+			if err != nil || !st.Plan || !st.Search || st.Judge != DefaultJudge || p.Models["reviewer"] != "gemini-standard" {
+				t.Fatalf("got %+v %+v %v", p, st, err)
+			}
+		})
+	}
+	if _, _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
+		t.Fatalf("got %v", err)
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/testdata/platform-workflows.yaml
@@ -0,0 +1,23 @@
+# SPDX-License-Identifier: Apache-2.0
+# Two shipped workflows written out whole to change some models and efforts, as the reference
+# platform wrote them on 2026-12-31 (TestSixLinesCompileToWhatNineteenDo).
+workflows:
+  standard:
+    description: "An implementer and a reviewer. The default."
+    budget: standard
+    stepUp: careful
+    models: {reviewer: gemini-standard}
+    effort: {reviewer: medium}
+    stages:
+      - {role: implementer, checks: true, stall: true}
+      - {role: reviewer, maxRounds: 2}
+  careful:
+    description: "Planned first, judged before review. For wide or unclear tasks."
+    budget: frontier
+    models: {scoper: gemini-standard, reviewer: gemini-standard}
+    effort: {scoper: low, reviewer: medium}
+    stages:
+      - {role: scoper, split: {maxParts: 4}, gate: {when: plan-first}}
+      - {role: tester, when: repository.testFirst}
+      - {role: implementer, checks: true, search: true, stall: true, judge: evidence}
+      - {role: reviewer, maxRounds: 2}
--- a/internal/factory/config/workflows_test.go
+++ b/internal/factory/config/workflows_test.go
@@ -65,7 +65,9 @@ func TestShippedWorkflowsFillAnEmptyFactory(t *testing.T) {
 	}
 }
 
-func TestShippedWorkflowsNeverOverride(t *testing.T) {
+// An entry that writes stages, template, tier, loop or checks is complete: nothing is merged into it, nor into
+// a loops row that names more than models.
+func TestACompleteEntryIsKeptAsWritten(t *testing.T) {
 	c := mustParse(t, strings.Replace(noTemplates, "caps:", `workflows: {standard: {template: solo, checks: true}}
 loops: {careful: {scope: steering}}
 templates: {solo: {roles: [implementer, reviewer], maxReviewRounds: 2}}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run 'TestAnEntry|TestMergeWorkflow|TestSixLines|TestABudget|TestACandidate|TestAComplete' -count=1
```

Expected: the build fails with `undefined: MergeWorkflow` and `undefined: shippedNames`.

- [ ] **Step 3: Write the merge, and fill the config through it**

````diff
--- a/api/factory/v1alpha1/factoryconfig_types.go
+++ b/api/factory/v1alpha1/factoryconfig_types.go
@@ -85,8 +85,9 @@ type FactorySpec struct {
 	// +kubebuilder:validation:MaxProperties=32
 	Loops map[string]config.Loop `json:"loops,omitempty"`
 	// Workflows are the factory's workflows (WF1, WF2, WR11): quick, standard, careful and none are
-	// shipped, and an entry here replaces the shipped one of its name whole. harnessProfiles, its
-	// old name, was removed (WF9, WF13).
+	// shipped. An entry for quick, standard or careful takes each key it leaves out from the shipped one
+	// (WS1), unless it writes stages, template, tier, loop or checks: it is then complete as written.
+	// harnessProfiles, its old name, was removed (WF9, WF13).
 	// +kubebuilder:validation:MaxProperties=16
 	Workflows map[string]config.HarnessProfile `json:"workflows,omitempty"`
 	// Roles are custom roles declared by the platform (WR11), each bound to a closed capability
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -223,6 +223,12 @@ type Config struct {
 	configDir string
 	// roleBriefs holds each declared custom role's brief text, loaded at Parse/Load time (WR11).
 	roleBriefs map[string]string
+	// written is the file's workflows and loops before the shipped ones join them: it tells what the platform wrote
+	// from what it takes from Maku (WS1, WS2).
+	written struct {
+		workflows map[string]HarnessProfile
+		loops     map[string]Loop
+	}
 }
 
 // blockOnce refuses a switch block (hardening, routines), or a key inside it, written twice:
@@ -2079,6 +2085,7 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 	}
 	c.configDir = configDir
 	hadUserTemplates := len(c.Templates) > 0
+	c.written.workflows, c.written.loops = maps.Clone(c.HarnessProfiles), maps.Clone(c.Loops)
 	inherits := c.inheritanceWarnings() // the file's rows, before the shipped ones join them
 	// A platform's own careful row that sets no tests key keeps the tester in the release that
 	// adds the key, with a warning (WF13); the next minor reads tests by key only.
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -365,7 +365,8 @@ const MaxCandidateDefinitionBytes = 64 * 1024
 
 // CompileCandidate parses, validates, and compiles an unstored candidate workflow YAML definition
 // against c without mutating c (WR11, Task I5). rawYAML may be either a single workflow mapping
-// (budget, stages, ...) or a document holding workflows (and optional roles) keyed by name.
+// (budget, stages, ...) or a document holding workflows (and optional roles) keyed by name. As in the
+// config, some keys of a shipped workflow are enough (WS1).
 func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile, Stages, error) {
 	if !profileRE.MatchString(name) {
 		return HarnessProfile{}, Stages{}, fmt.Errorf("workflow %q is not a valid workflow name", name)
@@ -453,6 +454,9 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 			return HarnessProfile{}, Stages{}, fmt.Errorf("invalid workflow definition: %w", err)
 		}
 	}
+	if startsFromShipped(name, p) {
+		p = MergeWorkflow(shippedBases(c.written.loops, c.canSplit())[name], p)
+	}
 
 	if len(p.Stages) > 0 {
 		st, _, err := tmp.compile(name, p)
--- a/internal/factory/config/mergepolicy.go
+++ b/internal/factory/config/mergepolicy.go
@@ -87,7 +87,8 @@ type GateDef struct {
 
 // HarnessProfile is one workflow (WF1, WF7, WR11): either the readable list form (budget and
 // stages) or the legacy bundle (template, tier, checks and loop), plus description, step-up and
-// per-role tuning. A Factory spells the map workflows.
+// per-role tuning. An entry called quick, standard or careful with none of stages, template, tier,
+// checks and loop starts from the shipped workflow of its name (WS1). A Factory spells the map workflows.
 // +kubebuilder:object:generate=true
 type HarnessProfile struct {
 	// +kubebuilder:validation:MaxLength=253
@@ -112,7 +113,7 @@ type HarnessProfile struct {
 	Escalation *Escalation `json:"escalation,omitempty"`
 	// StepUp is the workflow a task runs once more under when a run fails in a way a deeper
 	// workflow can help (WR4); empty goes to a maintainer. It is escalation's one-target form: set
-	// one of them.
+	// one of them. In an entry that starts from a shipped workflow, none removes its step-up.
 	// +kubebuilder:validation:MaxLength=253
 	StepUp string `json:"stepUp,omitempty"`
 	// Effort maps a non-implementer role to low, medium or high (CP9). An absent role keeps the
@@ -331,7 +332,12 @@ func (c *Config) validateMergePolicy(bad func(string, ...any)) {
 					bad("workflows.%s.stepUp: cycle in stepUp chain", name)
 				}
 				if c.workflowCeilingLower(p, target) {
-					bad("workflows.%s.stepUp: %s has a lower ceiling than %s", name, p.StepUp, name)
+					if c.inheritsStepUp(name) {
+						bad("%s steps up to %s, whose budget is now lower: set workflows.%s.budget to %s, or workflows.%s.stepUp to none",
+							name, p.StepUp, name, cmp.Or(target.EffectiveTier(), "standard"), name)
+					} else {
+						bad("workflows.%s.stepUp: %s has a lower ceiling than %s", name, p.StepUp, name)
+					}
 				}
 			}
 		}
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/shipped.go
@@ -0,0 +1,60 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"maps"
+	"slices"
+)
+
+// shippedNames are the shipped workflows a task may run, from the lightest to the deepest.
+func shippedNames() []string { return []string{WorkflowQuick, WorkflowStandard, WorkflowCareful} }
+
+// startsFromShipped is whether e, the entry called name, changes the shipped workflow of that name (WS1) rather
+// than being a workflow of its own: it writes none of the keys that make an entry complete.
+func startsFromShipped(name string, e HarnessProfile) bool {
+	return slices.Contains(shippedNames(), name) &&
+		len(e.Stages) == 0 && e.Template == "" && e.Tier == "" && e.Loop == "" && e.Checks == nil
+}
+
+// MergeWorkflow is e laid over shipped, the shipped workflow of its name (WS1): each key e writes wins, models and
+// effort role by role, and the others are the shipped one's. stepUp none removes the shipped step-up, and so does
+// escalation, which is set in its place. Neither argument is changed.
+func MergeWorkflow(shipped, e HarnessProfile) HarnessProfile {
+	out := shipped
+	if e.Description != "" {
+		out.Description = e.Description
+	}
+	if e.Budget != "" {
+		out.Budget, out.Tier = e.Budget, ""
+	}
+	switch {
+	case e.StepUp == TemplateNone:
+		out.StepUp = ""
+	case e.StepUp != "":
+		out.StepUp = e.StepUp
+	case e.Escalation != nil:
+		out.StepUp = ""
+	}
+	out.Escalation = e.Escalation
+	out.Effort = overlay(shipped.Effort, e.Effort)
+	out.Models = overlay(shipped.Models, e.Models)
+	return out
+}
+
+// overlay is base with top's keys laid over it, in a map of its own when top has any.
+func overlay[V any](base, top map[string]V) map[string]V {
+	if len(top) == 0 {
+		return base
+	}
+	out := make(map[string]V, len(base)+len(top))
+	maps.Copy(out, base)
+	maps.Copy(out, top)
+	return out
+}
+
+// inheritsStepUp is whether workflow name's step-up is the shipped one: the file writes none.
+func (c *Config) inheritsStepUp(name string) bool {
+	e, ok := c.written.workflows[name]
+	return !ok || startsFromShipped(name, e) && e.StepUp == ""
+}
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -66,7 +66,7 @@ func ShippedWorkflows() (profiles map[string]HarnessProfile, templates map[strin
 			},
 		},
 		WorkflowCareful: {
-			Description: "Scoped first, judged before review. For wide or unclear tasks.",
+			Description: "Planned first, judged before review. For wide or unclear tasks.",
 			Budget:      "frontier",
 			Stages: []StageDef{
 				{Role: "scoper", Split: &SplitDef{MaxParts: 4}, Gate: &GateDef{When: GateWhenPlanFirst}},
@@ -100,7 +100,7 @@ func legacyShippedProfile(name string, hasOwnLoop bool) HarnessProfile {
 	case WorkflowStandard:
 		return HarnessProfile{Template: "pair", StepUp: WorkflowCareful, Description: "An implementer and a reviewer. The default."}
 	case WorkflowCareful:
-		p := HarnessProfile{Template: "pair", Tier: "frontier", Description: "Scoped first, judged before review. For wide or unclear tasks."}
+		p := HarnessProfile{Template: "pair", Tier: "frontier", Description: "Planned first, judged before review. For wide or unclear tasks."}
 		if hasOwnLoop {
 			p.Loop = WorkflowCareful
 		}
@@ -109,14 +109,11 @@ func legacyShippedProfile(name string, hasOwnLoop bool) HarnessProfile {
 	return HarnessProfile{}
 }
 
-// FillShippedWorkflows adds each shipped entry whose key the maps lack, and never touches an entry
-// they hold: a platform's own standard, or its own careful row, is kept whole (WF2, WR11). A
-// platform that customizes shipped workflows via loops.<name> or loops.default keeps the legacy
-// binding so its rows still govern. The shipped careful workflow carries split only when split
-// says the factory can run one.
-func FillShippedWorkflows(profiles map[string]HarnessProfile, templates map[string]Template,
-	loops map[string]Loop, split bool) (map[string]HarnessProfile, map[string]Template, map[string]Loop) {
-	sp, st, sl := ShippedWorkflows()
+// shippedBases are the shipped workflows a config with these loops rows starts from. careful carries split only
+// when split says the factory can run one. A platform that customizes shipped workflows via loops.<name> or
+// loops.default keeps the legacy binding so its rows still govern.
+func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
+	sp, _, _ := ShippedWorkflows()
 	if !split {
 		c := sp[WorkflowCareful]
 		stages := slices.Clone(c.Stages)
@@ -129,13 +126,26 @@ func FillShippedWorkflows(profiles map[string]HarnessProfile, templates map[stri
 		sp[WorkflowCareful] = c
 	}
 	_, userHadDefault := loops["default"]
-	for _, name := range []string{WorkflowQuick, WorkflowStandard, WorkflowCareful} {
-		_, hasProfile := profiles[name]
-		_, hasLoop := loops[name]
-		if !hasProfile && (hasLoop || userHadDefault) {
+	for _, name := range shippedNames() {
+		if _, hasLoop := loops[name]; hasLoop || userHadDefault {
 			sp[name] = legacyShippedProfile(name, hasLoop)
 		}
 	}
+	return sp
+}
+
+// FillShippedWorkflows adds each shipped entry whose key the maps lack. An entry for quick, standard or
+// careful that writes only some keys takes the others from the shipped workflow (WS1, MergeWorkflow); any
+// other entry they hold is kept whole: a platform's own standard, or its own careful row (WF2, WR11).
+func FillShippedWorkflows(profiles map[string]HarnessProfile, templates map[string]Template,
+	loops map[string]Loop, split bool) (map[string]HarnessProfile, map[string]Template, map[string]Loop) {
+	_, st, sl := ShippedWorkflows()
+	sp := shippedBases(loops, split)
+	for name, e := range profiles {
+		if startsFromShipped(name, e) {
+			profiles[name] = MergeWorkflow(sp[name], e)
+		}
+	}
 	profiles = fill(profiles, sp)
 	templates = fill(templates, st)
 	loops = fill(loops, sl)
@@ -154,12 +164,15 @@ func fill[V any](dst, shipped map[string]V) map[string]V {
 	return dst
 }
 
-// applyShippedWorkflows fills c with the shipped workflows (FillShippedWorkflows). The careful
-// row's split needs what validateLoops asks of any split: a metered, priced runtime whose runs
-// carry a gateway identity.
+// applyShippedWorkflows fills c with the shipped workflows (FillShippedWorkflows).
 func (c *Config) applyShippedWorkflows() {
-	split := c.Meter.URL != "" && c.Meter.Query != "" && len(c.Meter.Prices) > 0 && c.Runs.GatewayIdentity
-	c.HarnessProfiles, c.Templates, c.Loops = FillShippedWorkflows(c.HarnessProfiles, c.Templates, c.Loops, split)
+	c.HarnessProfiles, c.Templates, c.Loops = FillShippedWorkflows(c.HarnessProfiles, c.Templates, c.Loops, c.canSplit())
+}
+
+// canSplit is whether the shipped careful workflow splits here: it needs what validateLoops asks of any
+// split, a metered, priced runtime whose runs carry a gateway identity.
+func (c *Config) canSplit() bool {
+	return c.Meter.URL != "" && c.Meter.Query != "" && len(c.Meter.Prices) > 0 && c.Runs.GatewayIdentity
 }
 
 // IsWorkflow is whether name is a workflow a task may run: one of HarnessProfiles, never none,
````

`maku install` writes the shipped workflows into the files it makes, so the new description of `careful` changes its three goldens. Make them and the CRDs with:

```bash
task crd:gen
UPDATE_GOLDEN=1 go test ./internal/install -run TestRenderGoldens -count=1
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/resources ./api/factory/v1alpha1 -count=1
go test ./internal/install -run TestRenderGoldens -count=1
```

- [ ] **Step 5: Say it on the pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -137,7 +137,7 @@ workflows:
       - {role: implementer, stall: true}
       - {role: reviewer, maxRounds: 2}
   careful:
-    description: "Scoped first, judged before review. For wide or unclear tasks."
+    description: "Planned first, judged before review. For wide or unclear tasks."
     budget: frontier
     stages:
       - {role: scoper, split: {maxParts: 4}, gate: {when: plan-first}}
@@ -148,7 +148,7 @@ workflows:
     template: none
 ```
 
-`quick` and `standard` end a run that commits nothing in 80 steps; only `careful` runs the completion judge (`judge: evidence`, which compiles to `tier-light`). The shipped `careful` workflow splits tasks into up to 4 parts whenever the factory meters USD costs (`meter.prices` and `runs.gatewayIdentity`). Existing workflows written with `template`, `tier` and `loops` rows continue to load, and `maku install --print` writes the list form directly. On a verified failure (`budget-run`, `budget-task`, `stalled`, `not_met`, `review_rounds_exhausted`, `ci_red`), an unpinned task steps up once along `quick` → `standard` → `careful` (`Repository.spec.workflow.stepUp`: `auto`, `ask`, or `off`); pinned tasks, confirmed plans that did not show the stepped-up figure, tasks in an arm of the workflow evaluation, and failures of a run whose role the trigger does not step escalate with an offer (`/factory retry deeper`) and the reason instead. A task whose confirmed cost is below the deeper workflow's escalates with the way to confirm more: start it again with that workflow. Two cases escalate without an offer: `stepUp: off`, and a deeper workflow whose cap, or the repository's lower `workflow.budget`, leaves less than one run. `budget-task` steps up whichever role ran last.
+`quick` and `standard` end a run that commits nothing in 80 steps; only `careful` runs the completion judge (`judge: evidence`, which compiles to `tier-light`). The shipped `careful` workflow splits tasks into up to 4 parts whenever the factory meters USD costs (`meter.prices` and `runs.gatewayIdentity`). To change one setting of a shipped workflow, write only that setting ([change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})). Existing workflows written with `template`, `tier` and `loops` rows continue to load, and `maku install --print` writes the list form directly. On a verified failure (`budget-run`, `budget-task`, `stalled`, `not_met`, `review_rounds_exhausted`, `ci_red`), an unpinned task steps up once along `quick` → `standard` → `careful` (`Repository.spec.workflow.stepUp`: `auto`, `ask`, or `off`); pinned tasks, confirmed plans that did not show the stepped-up figure, tasks in an arm of the workflow evaluation, and failures of a run whose role the trigger does not step escalate with an offer (`/factory retry deeper`) and the reason instead. A task whose confirmed cost is below the deeper workflow's escalates with the way to confirm more: start it again with that workflow. Two cases escalate without an offer: `stepUp: off`, and a deeper workflow whose cap, or the repository's lower `workflow.budget`, leaves less than one run. `budget-task` steps up whichever role ran last.
 
 Reviewers run on the opposite tier (`standard` after `frontier`, `frontier` otherwise, unless `reviewerModel` overrides it) and receive fenced acceptance checks plus the PR URL without the implementer's handoff. The reviewer brief asks for correctness defects against the diff and acceptance checks only (style, naming and unasked work never earn `changes`). On approve it asks for one to three lines naming the acceptance checks the reviewer verified and the tests it ran or read. Every verdict also carries a `Look first:` line, where a mistake would cost the most, and a `Not asked for:` line when the diff does more than the task. The verdict comment quotes them as an inert code block. When a person has to decide, the factory's own comment adds what it can compute from the diff: files outside the issue's scope, code changed with no test, and the largest change. When an approve carries no text, the comment says so and quotes the acceptance the reviewer was asked to check instead (the scope's checks, else the issue's acceptance, at most 2 KiB, carried on the claim as `agents.ogenki.io/review-checks`), so a developer sees what the approval covers. A private room's comment quotes neither. The brief names the pull request head in full, and `room_verdict` records that head itself (the claim's `agents.ogenki.io/head`): the reviewer leaves `commit` out. A commit it does pass counts as the head when it is a prefix of at least 7 digits or shares the head's first 12, so a reviewer that extends a 12-digit short sha by guessing costs no second review run. On a foreign pull request (`outcome: review`, template `review`), the reviewer runs alone with a read-only token, starts from the pull request's head branch (`baseRef`) on its own `agent/<task>` branch (a person's branch is no agent branch, and it pushes to neither), posts one verdict comment (`Done` `review_posted`), and never pushes or merges; the merge gate ignores verdicts on pull requests not authored by the agents App. `investigate` runs a read-only `triager`: RunLore and internal API sources force `internal` data class, whereas a public `report` task keeps its `public` data class, posts its findings on the issue (`Done` `findings_posted`), and offers `/factory fix` to file a `change` task with those findings.
 
--- a/website/content/docs/concepts/glossary.md
+++ b/website/content/docs/concepts/glossary.md
@@ -26,7 +26,7 @@ Everything that happens in a room is an event in its log, assigned a gapless seq
 | **Trigger** | What starts or stops work: `factory/ready`, `factory/stop`, `factory/revert`, `/factory retry`, `/factory split`, a hand-off from a coding agent, the web UI's **New task** or Slack, a routine (on its cron or an event), a RunLore finding, or a sponsored API call |
 | **Triage** | Picks a task's workflow, template and tier once at intake ([Triage]({{< relref "/docs/concepts/factory.md#triage-tiers-templates-classes" >}})) |
 | **Tier** | `light`, `standard` or `frontier`: a run's logical model alias (`tier-*`), deadline and budget, fixed per run |
-| **Workflow** | Which roles work on a task (`template` names the ordered list): `quick` (implementer), `standard` (implementer + reviewer, default), `careful` (scoped first, judged before review), or `none` (adopted PR); see [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) |
+| **Workflow** | Which roles work on a task (`template` names the ordered list): `quick` (implementer), `standard` (implementer + reviewer, default), `careful` (planned first, judged before review), or `none` (adopted PR); see [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) |
 | **Budget** | The cap enforced outside the sandbox per run, task, day and person. Dollars bind whenever the run is priced; a token cap binds only an unpriced run ([Budgets]({{< relref "/docs/reference/budgets.md" >}})) |
 | **Policy** | One bounded merge rule (`docs-links`, `dead-links`, or one you define); no matching policy hands the pull request to a maintainer |
 | **Merge gate** | Decides whether an agent PR merges itself (`maku/merge-gate`): each bound policy is `live` (merges when checks hold), **shadow** (decided identically without merging), or `disabled` |
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -44,6 +44,7 @@ a cluster.
 - [Stable releases](#stable-releases)
 - [How an upgrade runs](#upgrade-flow)
 - [Coordination is gone](#coordination-removed)
+- [A shipped workflow keeps what you leave out](#shipped-workflow-keys)
 - [Recommendations and five new advice migrations](#recommendations)
 - [Declared checks run in every workflow](#declared-checks)
 - [Repository lessons are gone](#lessons-removed)
@@ -168,6 +169,18 @@ kubectl get tasks.maku.ogenki.io -A -o json |
 | A final check across the repositories | An ordinary last issue, started once the others are merged |
 | `maku coordination checkout <parent>` | `gh pr checkout <number>` in each repository |
 
+## A shipped workflow keeps what you leave out {#shipped-workflow-keys}
+
+An entry named `quick`, `standard` or `careful` that writes only some keys now takes the others from the
+shipped workflow. Before, one key replaced the whole workflow: `careful` with only `models` lost its plan,
+its split, its code search and its judge, with no warning.
+
+- **Such an entry gets the rest back.** `careful` with only `models` plans, searches and is judged again,
+  and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
+- **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` does not change.**
+
+See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
+
 ## Recommendations and five new advice migrations {#recommendations}
 
 Recommendations are **on by default** in v0.67 (`human.recommendations.enabled: true`): the optional question after an ended task that went badly, personal tips from the built-in catalogue, the header bell, each repository's **Suggestions** tab (`/policies/<owner>/<name>?tab=suggestions`), and the Slack DM question and weekly line.
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -13,6 +13,7 @@ diataxis: reference
 - [Run tokens: the role table](#run-tokens-the-role-table)
 - [The ownership fence](#the-ownership-fence)
 - [Who may start work on a repository](#who-may-start-work-on-a-repository)
+- [Change a shipped workflow](#change-a-shipped-workflow)
 - [Loops](#loops)
 - [Steering](#steering)
 - [The scoper](#the-scoper)
@@ -55,7 +56,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `runlore` | `listen`, `tokenFile`, `minConfidence` (0–1], `dailyCap`; `repository`, the listed repository its issues and tasks go to | Required but `repository`, which defaults to the first entry |
 | `sandbox` | `suspend: {enabled}`: a run `POST /v1/runs` starts in an attended room gets `spec.suspendable: true`, which lets the room broker suspend it while its approval waits on an idle room (the broker's `suspend` config). Fixed on the claim at create | `enabled` false |
 | `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})' `default` (`{ask: true, review: true, stallSteps: 80, judge: none}`), `quick` (`{ask: true, review: false, stallSteps: 80, judge: none}`) and `careful` rows |
-| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form where the file omits them |
+| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
 | `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
 | `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
 | `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, auditEvery, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `auditEvery` 5 (2 to 10): how often a live prose policy [asks a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}); `maxGrantLifetime` 2160h (90 days) |
@@ -273,6 +274,33 @@ GitHub with the factory App; both answers are cached for
 `api.access` is refused `403 repository_permission`. Metrics carry a `repository` label whose
 values are the listed names only, anything else `other`.
 
+## Change a shipped workflow
+
+An entry named `quick`, `standard` or `careful` needs only the keys you change. Each key you leave out
+comes from the [shipped workflow]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}), so a
+release can improve it. This puts the scoper and the reviewer on another model, and keeps the plan, the
+split, the code search and the judge of `careful`:
+
+```yaml
+workflows:
+  standard:
+    models: {reviewer: gemini-standard}
+    effort: {reviewer: medium}
+  careful:
+    models: {scoper: gemini-standard, reviewer: gemini-standard}
+    effort: {scoper: low, reviewer: medium}
+```
+
+| You write | You get |
+|---|---|
+| `description`, `budget`, `stepUp`, `models` or `effort` | The shipped workflow with those keys changed. `models` and `effort` change role by role |
+| `stepUp: none` | The shipped workflow without its step-up |
+| `escalation` | The shipped workflow with your `escalation` in place of its step-up |
+| `stages`, or the older `template`, `tier`, `loop` or `checks` | A workflow complete as you write it: nothing comes from the shipped one |
+
+A budget that leaves a shipped step-up pointing at a cheaper workflow is refused, and the message says
+what to set.
+
 ## Loops
 
 Each entry under `loops` configures a workflow's stage switches, loop policy, split budget,
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config internal/install/testdata/golden api/factory config/crd charts/agent-factory-crds website/content/docs
git commit -m "feat(factory): an entry for a shipped workflow keeps the keys it leaves out"
```

## Task 2: `overrides` changes one stage

**Files:**
- Modify: `internal/factory/config/mergepolicy.go`, `shipped.go` and `definition.go`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/operate/upgrading.md`
- Generated: `internal/factory/config/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml`
- Test: `internal/factory/config/shipped_test.go`

**Interfaces:**
- Consumes: `MergeWorkflow`, `startsFromShipped`, `shippedBases`, `Config.written` (task 1)
- Produces:
  - `type StageOverride struct { Checks, Search, Stall *bool; Judge *string; MaxRounds *int32; Split *SplitOverride }`
  - `type SplitOverride struct { MaxParts int32 }`
  - `HarnessProfile.Overrides map[string]StageOverride`, `overrides` in the file
  - `(*Config).overrideProblems(name string, e HarnessProfile) []string`: why an entry's overrides are refused, nil when they are not
  - In a test: `stage(p *HarnessProfile, role string) *StageDef`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/config/shipped_test.go
+++ b/internal/factory/config/shipped_test.go
@@ -5,6 +5,7 @@ package config
 import (
 	"os"
 	"reflect"
+	"slices"
 	"strings"
 	"testing"
 )
@@ -66,6 +67,74 @@ func TestMergeWorkflowMergesRoleByRole(t *testing.T) {
 	}
 }
 
+// stage is p's stage for role, for a test to change.
+func stage(p *HarnessProfile, role string) *StageDef {
+	return &p.Stages[slices.IndexFunc(p.Stages, func(s StageDef) bool { return s.Role == role })]
+}
+
+// WS1: an override changes one setting of one stage of a shipped workflow, and keeps every other.
+func TestAnOverrideChangesOneSetting(t *testing.T) {
+	for name, tc := range map[string]struct {
+		workflow, overrides string
+		change              func(*HarnessProfile)
+	}{
+		"no judge":         {"careful", "{implementer: {judge: none}}", func(p *HarnessProfile) { stage(p, "implementer").Judge = "" }},
+		"another judge":    {"careful", "{implementer: {judge: tier-standard}}", func(p *HarnessProfile) { stage(p, "implementer").Judge = "tier-standard" }},
+		"a judge's rounds": {"careful", "{implementer: {maxRounds: 1}}", func(p *HarnessProfile) { stage(p, "implementer").MaxRounds = 1 }},
+		"no checks":        {"careful", "{implementer: {checks: false}}", func(p *HarnessProfile) { stage(p, "implementer").Checks = new(bool) }},
+		"no search":        {"careful", "{implementer: {search: false}}", func(p *HarnessProfile) { stage(p, "implementer").Search = false }},
+		"no stall rule":    {"quick", "{implementer: {stall: false}}", func(p *HarnessProfile) { stage(p, "implementer").Stall = false }},
+		"review rounds":    {"standard", "{reviewer: {maxRounds: 3}}", func(p *HarnessProfile) { stage(p, "reviewer").MaxRounds = 3 }},
+		"no second round":  {"standard", "{reviewer: {maxRounds: 0}}", func(p *HarnessProfile) { stage(p, "reviewer").MaxRounds = 0 }},
+		"fewer parts":      {"careful", "{scoper: {split: {maxParts: 2}}}", func(p *HarnessProfile) { stage(p, "scoper").Split = &SplitDef{MaxParts: 2} }},
+		"never split":      {"careful", "{scoper: {split: {maxParts: 1}}}", func(p *HarnessProfile) { stage(p, "scoper").Split = nil }},
+		"three stages": {"careful", "{implementer: {judge: none}, reviewer: {maxRounds: 3}, scoper: {split: {maxParts: 1}}}", func(p *HarnessProfile) {
+			stage(p, "implementer").Judge, stage(p, "reviewer").MaxRounds, stage(p, "scoper").Split = "", 3, nil
+		}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			want := mustParse(t, metered).HarnessProfiles[tc.workflow]
+			tc.change(&want)
+			if got := mustParse(t, metered+"workflows: {"+tc.workflow+": {overrides: "+tc.overrides+"}}\n").HarnessProfiles[tc.workflow]; !reflect.DeepEqual(got, want) {
+				t.Fatalf("got  %+v\nwant %+v", got, want)
+			}
+		})
+	}
+}
+
+// An override that names no stage of the workflow, or would change nothing, is refused at load, once, with
+// what to write.
+func TestAnOverrideIsRefused(t *testing.T) {
+	for name, tc := range map[string]struct{ entry, want string }{
+		"beside stages":             {"careful: {stages: [{role: implementer}], overrides: {implementer: {judge: none}}}", "workflows.careful: set overrides or stages, not both"},
+		"beside a legacy key":       {"careful: {template: pair, overrides: {implementer: {judge: none}}}", "workflows.careful: set overrides or the legacy keys (template, tier, loop, checks), not both"},
+		"a platform's workflow":     {"mine: {stages: [{role: implementer}], overrides: {implementer: {judge: none}}}", "workflows.mine.overrides: only quick, standard and careful take it: set the stage's keys in stages"},
+		"a stage it lacks":          {"quick: {overrides: {reviewer: {maxRounds: 3}}}", "workflows.quick.overrides.reviewer: quick has no reviewer: to add one, write stages"},
+		"another stage's setting":   {"careful: {overrides: {reviewer: {judge: none}}}", "workflows.careful.overrides.reviewer.judge: the reviewer takes maxRounds only"},
+		"the scoper's own":          {"careful: {overrides: {scoper: {checks: false}}}", "workflows.careful.overrides.scoper.checks: the scoper takes split only"},
+		"the tester":                {"careful: {overrides: {tester: {checks: false}}}", "workflows.careful.overrides.tester.checks: the tester takes no override"},
+		"not a judge":               {"careful: {overrides: {implementer: {judge: gpt}}}", `workflows.careful.overrides.implementer.judge "gpt" is none, evidence or one of`},
+		"too many parts":            {"careful: {overrides: {scoper: {split: {maxParts: 6}}}}", "workflows.careful.overrides.scoper.split.maxParts must be 1..5, got 6"},
+		"no part":                   {"careful: {overrides: {scoper: {split: {maxParts: 0}}}}", "workflows.careful.overrides.scoper.split.maxParts must be 1..5, got 0"},
+		"too many review rounds":    {"careful: {overrides: {reviewer: {maxRounds: 6}}}", "workflows.careful.overrides.reviewer.maxRounds must be 0..5, got 6"},
+		"no round of the judge":     {"careful: {overrides: {implementer: {maxRounds: 0}}}", "workflows.careful.overrides.implementer.maxRounds must be 1..5, got 0"},
+		"rounds without a judge":    {"quick: {overrides: {implementer: {maxRounds: 3}}}", "workflows.quick.overrides.implementer.maxRounds: only a judge starts another round: set judge too"},
+		"no stall rule but a judge": {"careful: {overrides: {implementer: {stall: false}}}", "workflows.careful.overrides.implementer.stall: a run with a judge always has the stall rule: set judge to none too"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			_, err := Parse([]byte(metered + "workflows: {" + tc.entry + "}\n"))
+			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "stages[") {
+				t.Fatalf("got %v\nwant %s", err, tc.want)
+			}
+		})
+	}
+	// A loops row that replaces the shipped workflow leaves no stage to override.
+	_, err := Parse([]byte(metered + "workflows: {careful: {overrides: {implementer: {judge: none}}}}\nloops: {careful: {scope: scoper}}\n"))
+	if want := "workflows.careful.overrides: loops.careful replaces the shipped workflow: move the row's keys here and remove it"; err == nil || !strings.Contains(err.Error(), want) {
+		t.Fatalf("got %v\nwant %s", err, want)
+	}
+}
+
 // The reference platform's 19 lines and the six that change the same settings give the same workflows.
 func TestSixLinesCompileToWhatNineteenDo(t *testing.T) {
 	whole, err := os.ReadFile("testdata/platform-workflows.yaml")
@@ -121,6 +190,7 @@ func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
 	for name, def := range map[string]string{
 		"the entry alone": "models: {reviewer: gemini-standard}",
 		"a document":      "workflows: {careful: {models: {reviewer: gemini-standard}}}",
+		"an override":     "{models: {reviewer: gemini-standard}, overrides: {reviewer: {maxRounds: 1}}}",
 	} {
 		t.Run(name, func(t *testing.T) {
 			p, st, err := c.CompileCandidate(WorkflowCareful, []byte(def))
@@ -129,6 +199,9 @@ func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
 			}
 		})
 	}
+	if _, _, err := c.CompileCandidate(WorkflowQuick, []byte("overrides: {reviewer: {maxRounds: 1}}")); err == nil || !strings.Contains(err.Error(), "workflows.quick.overrides.reviewer: quick has no reviewer") {
+		t.Fatalf("got %v", err)
+	}
 	if _, _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
 		t.Fatalf("got %v", err)
 	}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run 'TestAnOverride|TestACandidate' -count=1
```

Expected: every case fails with `config: json: unknown field "overrides"`, and the candidate with `invalid workflow definition: json: unknown field "overrides"`.

- [ ] **Step 3: Write the type, the merge and the refusals**

````diff
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -454,6 +454,9 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 			return HarnessProfile{}, Stages{}, fmt.Errorf("invalid workflow definition: %w", err)
 		}
 	}
+	if problems := c.overrideProblems(name, p); len(problems) > 0 {
+		return HarnessProfile{}, Stages{}, errors.New(strings.Join(problems, "\n"))
+	}
 	if startsFromShipped(name, p) {
 		p = MergeWorkflow(shippedBases(c.written.loops, c.canSplit())[name], p)
 	}
--- a/internal/factory/config/mergepolicy.go
+++ b/internal/factory/config/mergepolicy.go
@@ -85,6 +85,32 @@ type GateDef struct {
 	When string `json:"when"`
 }
 
+// StageOverride changes settings of one stage of a shipped workflow (WS1): a key left out keeps the stage's own.
+// The implementer takes checks, search, stall, judge and maxRounds, the reviewer maxRounds and the scoper split.
+// +kubebuilder:object:generate=true
+type StageOverride struct {
+	Checks *bool `json:"checks,omitempty"`
+	Search *bool `json:"search,omitempty"`
+	Stall  *bool `json:"stall,omitempty"`
+	// Judge is evidence, a model alias, or none for no judge.
+	// +kubebuilder:validation:MaxLength=253
+	Judge *string `json:"judge,omitempty"`
+	// MaxRounds is 1 to 5 for the implementer, whose judge starts each round, and 0 to 5 for the reviewer.
+	// +kubebuilder:validation:Minimum=0
+	// +kubebuilder:validation:Maximum=5
+	MaxRounds *int32         `json:"maxRounds,omitempty"`
+	Split     *SplitOverride `json:"split,omitempty"`
+}
+
+// SplitOverride changes how many parts the scoper may split a task into.
+// +kubebuilder:object:generate=true
+type SplitOverride struct {
+	// MaxParts is the most parts a split may hold: 2 to 5, or 1 to never split.
+	// +kubebuilder:validation:Minimum=1
+	// +kubebuilder:validation:Maximum=5
+	MaxParts int32 `json:"maxParts"`
+}
+
 // HarnessProfile is one workflow (WF1, WF7, WR11): either the readable list form (budget and
 // stages) or the legacy bundle (template, tier, checks and loop), plus description, step-up and
 // per-role tuning. An entry called quick, standard or careful with none of stages, template, tier,
@@ -124,6 +150,10 @@ type HarnessProfile struct {
 	// tier-light, tier-standard and tier-frontier aliases; provider aliases are public only.
 	// +kubebuilder:validation:MaxProperties=4
 	Models map[string]ModelAlias `json:"models,omitempty"`
+	// Overrides changes settings of a shipped workflow's stages, role by role, and keeps the rest (WS1). Only an
+	// entry that starts from a shipped workflow takes it: set stages in any other.
+	// +kubebuilder:validation:MaxProperties=4
+	Overrides map[string]StageOverride `json:"overrides,omitempty"`
 }
 
 // EffectiveTier is the workflow's tier: Budget when set, else Tier.
@@ -296,7 +326,11 @@ func (c *Config) validateMergePolicy(bad func(string, ...any)) {
 		if p.Template == TemplateNone && (p.Checks != nil || p.Tier != "" || p.Budget != "" || len(p.Stages) > 0 || p.Loop != "" || p.Escalation != nil || p.StepUp != "" || len(p.Effort) > 0 || len(p.Models) > 0) {
 			bad("workflows.%s: template none runs nothing, so it takes no other key", name)
 		}
-		if len(p.Stages) > 0 {
+		problems := c.overrideProblems(name, c.written.workflows[name])
+		for _, problem := range problems {
+			bad("%s", problem)
+		}
+		if len(p.Stages) > 0 && len(problems) == 0 {
 			c.validateWorkflowStages(bad, name, p)
 		}
 		if p.Template != "" && p.Template != TemplateNone {
--- a/internal/factory/config/shipped.go
+++ b/internal/factory/config/shipped.go
@@ -3,8 +3,10 @@
 package config
 
 import (
+	"fmt"
 	"maps"
 	"slices"
+	"strings"
 )
 
 // shippedNames are the shipped workflows a task may run, from the lightest to the deepest.
@@ -18,8 +20,8 @@ func startsFromShipped(name string, e HarnessProfile) bool {
 }
 
 // MergeWorkflow is e laid over shipped, the shipped workflow of its name (WS1): each key e writes wins, models and
-// effort role by role, and the others are the shipped one's. stepUp none removes the shipped step-up, and so does
-// escalation, which is set in its place. Neither argument is changed.
+// effort role by role and overrides setting by setting, and the others are the shipped one's. stepUp none removes the
+// shipped step-up, and so does escalation, which is set in its place. Neither argument is changed.
 func MergeWorkflow(shipped, e HarnessProfile) HarnessProfile {
 	out := shipped
 	if e.Description != "" {
@@ -39,6 +41,10 @@ func MergeWorkflow(shipped, e HarnessProfile) HarnessProfile {
 	out.Escalation = e.Escalation
 	out.Effort = overlay(shipped.Effort, e.Effort)
 	out.Models = overlay(shipped.Models, e.Models)
+	out.Stages = slices.Clone(shipped.Stages)
+	for i, s := range out.Stages {
+		out.Stages[i] = e.Overrides[s.Role].over(s)
+	}
 	return out
 }
 
@@ -53,6 +59,129 @@ func overlay[V any](base, top map[string]V) map[string]V {
 	return out
 }
 
+// over is s with the settings o changes: judge none removes the judge, and split.maxParts 1 the split.
+func (o StageOverride) over(s StageDef) StageDef {
+	if o.Checks != nil {
+		s.Checks = o.Checks
+	}
+	if o.Search != nil {
+		s.Search = *o.Search
+	}
+	if o.Stall != nil {
+		s.Stall = *o.Stall
+	}
+	if o.Judge != nil {
+		s.Judge = *o.Judge
+		if s.Judge == NoJudge {
+			s.Judge = ""
+		}
+	}
+	if o.MaxRounds != nil {
+		s.MaxRounds = *o.MaxRounds
+	}
+	if o.Split != nil {
+		s.Split = nil
+		if o.Split.MaxParts > 1 {
+			s.Split = &SplitDef{MaxParts: o.Split.MaxParts}
+		}
+	}
+	return s
+}
+
+// keys are the settings o changes, as the config spells them.
+func (o StageOverride) keys() []string {
+	var out []string
+	for _, k := range []struct {
+		key string
+		set bool
+	}{
+		{"checks", o.Checks != nil}, {"search", o.Search != nil}, {"stall", o.Stall != nil},
+		{"judge", o.Judge != nil}, {"maxRounds", o.MaxRounds != nil}, {"split", o.Split != nil},
+	} {
+		if k.set {
+			out = append(out, k.key)
+		}
+	}
+	return out
+}
+
+// overrideProblems is why the overrides of e, the entry called name as the platform wrote it, are refused; none when
+// it has none.
+func (c *Config) overrideProblems(name string, e HarnessProfile) []string {
+	if len(e.Overrides) == 0 {
+		return nil
+	}
+	at, base := "workflows."+name, shippedBases(c.written.loops, c.canSplit())[name]
+	switch {
+	case !slices.Contains(shippedNames(), name):
+		return []string{at + ".overrides: only quick, standard and careful take it: set the stage's keys in stages"}
+	case len(e.Stages) > 0:
+		return []string{at + ": set overrides or stages, not both"}
+	case !startsFromShipped(name, e):
+		return []string{at + ": set overrides or the legacy keys (template, tier, loop, checks), not both"}
+	case len(base.Stages) == 0:
+		row := "default"
+		if _, ok := c.written.loops[name]; ok {
+			row = name
+		}
+		return []string{fmt.Sprintf("%s.overrides: loops.%s replaces the shipped workflow: move the row's keys here and remove it", at, row)}
+	}
+	var out []string
+	for _, role := range slices.Sorted(maps.Keys(e.Overrides)) {
+		s, ok := stageByRole(base, role)
+		if !ok {
+			out = append(out, fmt.Sprintf("%s.overrides.%s: %s has no %s: to add one, write stages", at, role, name, role))
+			continue
+		}
+		for _, problem := range e.Overrides[role].problems(s) {
+			out = append(out, fmt.Sprintf("%s.overrides.%s.%s", at, role, problem))
+		}
+	}
+	return out
+}
+
+// problems is why o cannot change s, a stage of a shipped workflow: a setting s does not take, a value out of range,
+// or one that would change nothing.
+func (o StageOverride) problems(s StageDef) []string {
+	takes := map[string][]string{
+		"scoper": {"split"}, "implementer": {"checks", "search", "stall", "judge", "maxRounds"}, "reviewer": {"maxRounds"},
+	}[s.Role]
+	var out []string
+	bad := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
+	for _, k := range o.keys() {
+		switch {
+		case len(takes) == 0:
+			bad("%s: the %s takes no override", k, s.Role)
+		case !slices.Contains(takes, k):
+			bad("%s: the %s takes %s only", k, s.Role, strings.Join(takes, ", "))
+		}
+	}
+	if len(out) > 0 {
+		return out
+	}
+	judged := o.over(s).Judge != ""
+	if j := o.Judge; j != nil && *j != NoJudge && *j != JudgeEvidence && !slices.Contains(judges(), *j) {
+		bad("judge %q is none, evidence or one of %v", *j, judges())
+	}
+	if n := o.MaxRounds; n != nil {
+		switch {
+		case s.Role == "reviewer" && (*n < 0 || *n > MaxStageReviewRounds):
+			bad("maxRounds must be 0..%d, got %d", MaxStageReviewRounds, *n)
+		case s.Role == "implementer" && (*n < 1 || *n > MaxContinuations): // a stage's 0 is unset: the default, 2
+			bad("maxRounds must be 1..%d, got %d", MaxContinuations, *n)
+		case s.Role == "implementer" && !judged:
+			bad("maxRounds: only a judge starts another round: set judge too")
+		}
+	}
+	if o.Stall != nil && !*o.Stall && judged {
+		bad("stall: a run with a judge always has the stall rule: set judge to none too")
+	}
+	if p := o.Split; p != nil && (p.MaxParts < 1 || p.MaxParts > 5) {
+		bad("split.maxParts must be 1..5, got %d", p.MaxParts)
+	}
+	return out
+}
+
 // inheritsStepUp is whether workflow name's step-up is the shipped one: the file writes none.
 func (c *Config) inheritsStepUp(name string) bool {
 	e, ok := c.written.workflows[name]
````

Then make the deepcopy and the CRDs:

```bash
task crd:gen
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/resources ./api/factory/v1alpha1 -count=1
```

- [ ] **Step 5: Say it on the pages**

````diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -177,6 +177,7 @@ its split, its code search and its judge, with no warning.
 
 - **Such an entry gets the rest back.** `careful` with only `models` plans, searches and is judged again,
   and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
+  To turn off one part, such as the judge, write it in `overrides`.
 - **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` does not change.**
 
 See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -56,7 +56,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `runlore` | `listen`, `tokenFile`, `minConfidence` (0–1], `dailyCap`; `repository`, the listed repository its issues and tasks go to | Required but `repository`, which defaults to the first entry |
 | `sandbox` | `suspend: {enabled}`: a run `POST /v1/runs` starts in an attended room gets `spec.suspendable: true`, which lets the room broker suspend it while its approval waits on an idle room (the broker's `suspend` config). Fixed on the claim at create | `enabled` false |
 | `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})' `default` (`{ask: true, review: true, stallSteps: 80, judge: none}`), `quick` (`{ask: true, review: false, stallSteps: 80, judge: none}`) and `careful` rows |
-| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
+| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models, overrides ([a shipped workflow's](#change-a-shipped-workflow))}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
 | `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
 | `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
 | `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, auditEvery, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `auditEvery` 5 (2 to 10): how often a live prose policy [asks a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}); `maxGrantLifetime` 2160h (90 days) |
@@ -296,11 +296,32 @@ workflows:
 | `description`, `budget`, `stepUp`, `models` or `effort` | The shipped workflow with those keys changed. `models` and `effort` change role by role |
 | `stepUp: none` | The shipped workflow without its step-up |
 | `escalation` | The shipped workflow with your `escalation` in place of its step-up |
+| `overrides` | The shipped workflow with those settings of its stages changed (below) |
 | `stages`, or the older `template`, `tier`, `loop` or `checks` | A workflow complete as you write it: nothing comes from the shipped one |
 
 A budget that leaves a shipped step-up pointing at a cheaper workflow is refused, and the message says
 what to set.
 
+`overrides` changes settings stage by stage:
+
+```yaml
+workflows:
+  careful:
+    overrides:
+      implementer: {judge: none}      # no judge
+      reviewer: {maxRounds: 3}
+      scoper: {split: {maxParts: 1}}  # plan, but never split
+```
+
+| Stage | Settings |
+|---|---|
+| `implementer` | `checks`, `search`, `stall`, `judge` (`evidence`, a judge alias or `none`), and `maxRounds` (1–5), the rounds its judge may start |
+| `reviewer` | `maxRounds` (0–5) |
+| `scoper` | `split.maxParts` (2–5, or 1 to never split) |
+
+To add or remove a stage, write `stages`. `overrides` is refused beside `stages`, for a stage the workflow
+does not have, and in a workflow of your own.
+
 ## Loops
 
 Each entry under `loops` configures a workflow's stage switches, loop policy, split budget,
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config config/crd charts/agent-factory-crds website/content/docs
git commit -m "feat(factory): change one stage of a shipped workflow with overrides"
```

## Task 3: A `loops` row that keeps the shipped workflow

Fault F2. A row with only `models` changes the models. `loops.default.stallSteps` reaches every workflow that stops a run on a stall. Any other row still replaces the shipped workflow, and a warning now says what that loses: here in the factory's log, and in two commands from task 5.

**Files:**
- Modify: `internal/factory/config/evaluation.go`, `definition.go`, `config.go`, `workflows.go` and `shipped.go`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/operate/upgrading.md`
- Generated: `config/crd/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml` (a comment)
- Test: `internal/factory/config/shipped_test.go`, `internal/factory/config/loops_test.go`

**Interfaces:**
- Consumes: `Config.written`, `shippedBases`, `startsFromShipped` (task 1), `(*Config).compile(name string, p HarnessProfile) (Stages, Template, error)`, `(*Config).StagesFor(r *Repository, workflow, class string) Stages`
- Produces:
  - `(Loop).stageKeys() []string`: the keys a row writes that a stage sets, each but `models`
  - `replacedBy(loops map[string]Loop, name string) string`: the row that still replaces the workflow, empty for none
  - `(*Config).ReplacedWarning(name string) string`: what a row takes from that workflow and what to write instead, empty for nothing
  - `(*Config).replacedWarnings() []string`: the same for every shipped workflow, for the load
  - `(*Config).compiledLoop(p HarnessProfile) *LoopPolicy`: a method now, so it can read `loops.default.stallSteps`

- [ ] **Step 1: Write the failing tests**

`TestLoopFor` changes with the rule: its `default` row has no key, so `quick` is now the shipped one, with its stall rule.

````diff
--- a/internal/factory/config/loops_test.go
+++ b/internal/factory/config/loops_test.go
@@ -22,7 +22,7 @@ func TestLoopFor(t *testing.T) {
 	for class, want := range map[string]*LoopPolicy{
 		"standard": {StallSteps: 40, Continuations: 0, JudgeModel: ""},
 		"careful":  {StallSteps: 80, Continuations: 2, JudgeModel: "tier-standard"},
-		"quick":    nil, // default's row sets no key: off
+		"quick":    {StallSteps: DefaultStallSteps, Continuations: DefaultContinuations}, // default's row sets no key: the shipped quick
 		"review":   nil,
 	} {
 		got := cfg.LoopFor(class)
--- a/internal/factory/config/shipped_test.go
+++ b/internal/factory/config/shipped_test.go
@@ -206,3 +206,79 @@ func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
 		t.Fatalf("got %v", err)
 	}
 }
+
+// Fault F2: a row with only models, or default's with only models and stallSteps, keeps the shipped workflows
+// and warns of nothing.
+func TestARowThatKeepsTheShippedWorkflows(t *testing.T) {
+	shipped := mustParse(t, metered).HarnessProfiles
+	for name, loops := range map[string]string{
+		"careful's models":                "{careful: {models: {reviewer: {standard: gemini-standard}}}}",
+		"default's models and stallSteps": "{default: {stallSteps: 90, models: {reviewer: {standard: gemini-standard}}}}",
+		"both":                            "{default: {stallSteps: 90}, careful: {models: {reviewer: {standard: gemini-standard}}}}",
+		"rows with no key":                "{default: {}, careful: {}}",
+	} {
+		t.Run(name, func(t *testing.T) {
+			c := mustParse(t, metered+"loops: "+loops+"\n")
+			if !reflect.DeepEqual(c.HarnessProfiles, shipped) {
+				t.Errorf("got  %+v\nwant %+v", c.HarnessProfiles, shipped)
+			}
+			if got := c.ModelFor(WorkflowCareful, "public", "reviewer", "standard"); (got == "gemini-standard") != strings.Contains(loops, "gemini-standard") {
+				t.Errorf("the reviewer's model is %q", got)
+			}
+			for _, w := range c.Warnings {
+				if strings.HasPrefix(w, "loops.") {
+					t.Errorf("warned: %s", w)
+				}
+			}
+		})
+	}
+}
+
+// loops.default.stallSteps is the number of steps for every workflow that stops a run on a stall.
+func TestDefaultStallStepsReachEveryWorkflow(t *testing.T) {
+	c := mustParse(t, metered+`workflows:
+  mine: {budget: standard, stages: [{role: implementer, stall: true}]}
+  free: {budget: standard, stages: [{role: implementer}]}
+loops: {default: {stallSteps: 90}}
+`)
+	for name, want := range map[string]int32{WorkflowQuick: 90, WorkflowStandard: 90, WorkflowCareful: 90, "mine": 90, "free": 0} {
+		var got int32
+		if lp := c.LoopFor(name); lp != nil {
+			got = lp.StallSteps
+		}
+		if got != want {
+			t.Errorf("%s stops after %d steps, want %d", name, got, want)
+		}
+	}
+	if lp := c.LoopFor(WorkflowCareful); lp.JudgeModel != DefaultJudge {
+		t.Errorf("careful's judge is %q", lp.JudgeModel)
+	}
+}
+
+// Any other row still replaces the shipped workflow, and the load says what that loses and what to write.
+func TestARowThatReplacesAShippedWorkflowWarns(t *testing.T) {
+	const instead = " instead, or its stages to add or remove one; refused in the release that refuses templates (WS1)"
+	for name, tc := range map[string]struct {
+		file string
+		want []string
+	}{
+		"careful's judge": {"loops: {careful: {judge: tier-standard}}", []string{
+			"loops.careful replaces the shipped careful workflow, which loses plan, search, split: write workflows.careful.overrides" + instead}},
+		"nothing is lost": {"loops: {standard: {scope: scoper}}", []string{
+			"loops.standard replaces the shipped standard workflow: write workflows.standard.overrides" + instead}},
+		"default's row": {"loops: {default: {scope: scoper}}", []string{
+			"loops.default replaces the shipped quick workflow, which loses stallSteps: write workflows.quick.overrides" + instead,
+			"loops.default replaces the shipped standard workflow, which loses stallSteps: write workflows.standard.overrides" + instead,
+			"loops.default replaces the shipped careful workflow, which loses tests, search, judge, split, stallSteps: write workflows.careful.overrides" + instead}},
+		"beside an entry's keys": {"workflows: {quick: {budget: light}}\nloops: {quick: {judge: tier-light}}", []string{
+			"loops.quick replaces the shipped quick workflow: write workflows.quick.overrides" + instead}},
+		"the platform's own workflow": {"workflows: {careful: {template: pair}}\nloops: {careful: {scope: scoper}}", nil},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got := slices.DeleteFunc(mustParse(t, metered+tc.file+"\n").Warnings, func(w string) bool { return !strings.Contains(w, " replaces the shipped ") })
+			if !slices.Equal(got, tc.want) {
+				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run 'TestLoopFor|TestARow|TestDefaultStallSteps' -count=1
```

Expected: FAIL, among others:

```text
LoopFor(quick) = <nil>, want &{StallSteps:80 Continuations:2 JudgeModel:}
mine stops after 80 steps, want 90
warned: loops.careful: set tests: true to keep the tester; read by key from the next minor
```

- [ ] **Step 3: Write which row replaces a workflow, and the warning**

The shipped workflows now join the config before the check on `careful`'s tests, so a row that holds only `models` is never touched by it.

````diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -2086,7 +2086,7 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 	c.configDir = configDir
 	hadUserTemplates := len(c.Templates) > 0
 	c.written.workflows, c.written.loops = maps.Clone(c.HarnessProfiles), maps.Clone(c.Loops)
-	inherits := c.inheritanceWarnings() // the file's rows, before the shipped ones join them
+	c.applyShippedWorkflows() // WF2: before Validate, so a profile may name a shipped template or row
 	// A platform's own careful row that sets no tests key keeps the tester in the release that
 	// adds the key, with a warning (WF13); the next minor reads tests by key only.
 	var carefulTestsWarn string
@@ -2095,7 +2095,6 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 		c.Loops[WorkflowCareful] = row
 		carefulTestsWarn = "loops.careful: set tests: true to keep the tester; read by key from the next minor"
 	}
-	c.applyShippedWorkflows() // WF2: before Validate, so a profile may name a shipped template or row
 	perDay := c.MergeGuardrails.WithDefaults().MaxPerDay
 	for i := range c.Repositories {
 		if c.Repositories[i].Merge.MaxPerDay == 0 {
@@ -2126,7 +2125,8 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 			c.Warnings = append(c.Warnings, fmt.Sprintf("template %s: tester is the test writer since v3 feature 4; dropped from the template, refused from the next minor (TO1)", name))
 		}
 	}
-	c.Warnings = append(c.Warnings, inherits...)
+	c.Warnings = append(c.Warnings, c.inheritanceWarnings()...)
+	c.Warnings = append(c.Warnings, c.replacedWarnings()...)
 	c.Warnings = append(c.Warnings, c.runLoreRoutineWarnings()...)
 	if carefulTestsWarn != "" {
 		c.Warnings = append(c.Warnings, carefulTestsWarn)
@@ -2929,7 +2929,8 @@ type Loop struct {
 	// Review resolves the template for a workflow that names none (pair when true, solo when
 	// false), and must agree with a workflow's explicit template (WR6). Never switches the loop on.
 	Review *bool `json:"review,omitempty"`
-	// StallSteps ends a run with no commit by this many steps (L3): 1 to 500, default 80.
+	// StallSteps ends a run with no commit by this many steps (L3): 1 to 500, default 80. default's row
+	// sets it for the workflows written as stages too.
 	StallSteps *int32 `json:"stallSteps,omitempty"`
 	// Continuations is how many not_yet verdicts continue the conversation (L2): 0 to 5, default 2.
 	Continuations *int32 `json:"continuations,omitempty"`
@@ -3180,7 +3181,7 @@ type LoopPolicy struct {
 // a list-form workflow, else its row over default's (WF10).
 func (c *Config) LoopFor(class string) *LoopPolicy {
 	if p, ok := c.HarnessProfiles[class]; ok && len(p.Stages) > 0 {
-		return compiledLoop(p)
+		return c.compiledLoop(p)
 	}
 	row := c.rowOf(class)
 	if !row.On() {
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -495,8 +495,8 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 }
 
 // compiledLoop resolves a list-form workflow's implementer loop policy, nil when neither stall nor
-// judge nor maxRounds is set.
-func compiledLoop(p HarnessProfile) *LoopPolicy {
+// judge nor maxRounds is set. A stall is as many steps as default's row says.
+func (c *Config) compiledLoop(p HarnessProfile) *LoopPolicy {
 	impl, ok := stageByRole(p, "implementer")
 	if !ok {
 		return nil
@@ -505,6 +505,9 @@ func compiledLoop(p HarnessProfile) *LoopPolicy {
 		return nil
 	}
 	lp := &LoopPolicy{StallSteps: DefaultStallSteps, Continuations: DefaultContinuations}
+	if n := c.Loops["default"].StallSteps; n != nil {
+		lp.StallSteps = *n
+	}
 	if impl.MaxRounds > 0 {
 		lp.Continuations = impl.MaxRounds
 	}
--- a/internal/factory/config/evaluation.go
+++ b/internal/factory/config/evaluation.go
@@ -166,9 +166,9 @@ func (l *Loop) UnmarshalJSON(b []byte) error {
 	return nil
 }
 
-// inheritedKeys are the keys default's row gives name's row, which the row leaves unset (WF10).
+// inheritedKeys are the keys default's row, when the file has one, gives name's row, which the row leaves unset (WF10).
 func (c *Config) inheritedKeys(name string) []string {
-	def, row := c.Loops["default"], c.Loops[name]
+	def, row := c.written.loops["default"], c.written.loops[name]
 	var keys []string
 	for _, k := range []struct {
 		key        string
@@ -210,15 +210,19 @@ func (c *Config) ignoredKeys(name string) []string {
 			return nil
 		}
 	}
-	row := c.Loops[name]
+	return c.Loops[name].stageKeys()
+}
+
+// stageKeys are the keys l writes that a workflow written as stages sets itself: each but models.
+func (l Loop) stageKeys() []string {
 	var keys []string
 	for _, k := range []struct {
 		key string
 		set bool
 	}{
-		{"ask", row.Ask != nil}, {"plan", row.Plan != nil}, {"review", row.Review != nil}, {"stallSteps", row.StallSteps != nil},
-		{"continuations", row.Continuations != nil}, {"judge", row.Judge != ""}, {"scope", row.Scope != ""},
-		{"search", row.searchSet || row.Search}, {"tests", row.testsSet}, {"split", row.Split != nil}, // Parse may turn an unset tests on (WF13)
+		{"ask", l.Ask != nil}, {"plan", l.Plan != nil}, {"review", l.Review != nil}, {"stallSteps", l.StallSteps != nil},
+		{"continuations", l.Continuations != nil}, {"judge", l.Judge != ""}, {"scope", l.Scope != ""},
+		{"search", l.searchSet || l.Search}, {"tests", l.testsSet}, {"split", l.Split != nil}, // Parse may turn an unset tests on (WF13)
 	} {
 		if k.set {
 			keys = append(keys, k.key)
@@ -237,12 +241,13 @@ func (c *Config) ignoredRow(name string) string {
 }
 
 // inheritanceWarnings name, for each row but default's, the keys it now inherits from default's
-// (WF10), and whether that switches its loop on: before WF10 the row was read whole.
+// (WF10), and whether that switches its loop on: before WF10 the row was read whole. A row whose
+// workflow has stages gives it models only, so nothing is said of it.
 func (c *Config) inheritanceWarnings() []string {
 	var out []string
-	for _, name := range slices.Sorted(maps.Keys(c.Loops)) {
+	for _, name := range slices.Sorted(maps.Keys(c.written.loops)) {
 		keys := c.inheritedKeys(name)
-		if name == "default" || len(keys) == 0 {
+		if name == "default" || len(keys) == 0 || len(c.HarnessProfiles[name].Stages) > 0 {
 			continue
 		}
 		w := fmt.Sprintf("loops.%s now inherits default's %s", name, strings.Join(keys, ", "))
--- a/internal/factory/config/shipped.go
+++ b/internal/factory/config/shipped.go
@@ -120,11 +120,8 @@ func (c *Config) overrideProblems(name string, e HarnessProfile) []string {
 	case !startsFromShipped(name, e):
 		return []string{at + ": set overrides or the legacy keys (template, tier, loop, checks), not both"}
 	case len(base.Stages) == 0:
-		row := "default"
-		if _, ok := c.written.loops[name]; ok {
-			row = name
-		}
-		return []string{fmt.Sprintf("%s.overrides: loops.%s replaces the shipped workflow: move the row's keys here and remove it", at, row)}
+		return []string{fmt.Sprintf("%s.overrides: loops.%s replaces the shipped workflow: move the row's keys here and remove it",
+			at, replacedBy(c.written.loops, name))}
 	}
 	var out []string
 	for _, role := range slices.Sorted(maps.Keys(e.Overrides)) {
@@ -182,6 +179,59 @@ func (o StageOverride) problems(s StageDef) []string {
 	return out
 }
 
+// replacedBy is the loops row that puts the older form in the shipped workflow name's place, "" for none: its own
+// row, else default's, when it writes a key a stage sets. models alone does not, nor default's stallSteps, which
+// every workflow that stops on a stall reads.
+func replacedBy(loops map[string]Loop, name string) string {
+	if len(loops[name].stageKeys()) > 0 {
+		return name
+	}
+	if slices.ContainsFunc(loops["default"].stageKeys(), func(k string) bool { return k != "stallSteps" }) {
+		return "default"
+	}
+	return ""
+}
+
+// replacedWarnings are the ReplacedWarning of each shipped workflow that has one.
+func (c *Config) replacedWarnings() []string {
+	var out []string
+	for _, name := range shippedNames() {
+		if w := c.ReplacedWarning(name); w != "" {
+			out = append(out, w)
+		}
+	}
+	return out
+}
+
+// ReplacedWarning says what the shipped workflow name loses to a loops row that still replaces it, and what to write
+// instead; "" when none does. A platform that wrote the workflow itself lost nothing.
+func (c *Config) ReplacedWarning(name string) string {
+	row := replacedBy(c.written.loops, name)
+	if e, ok := c.written.workflows[name]; row == "" || !slices.Contains(shippedNames(), name) || ok && !startsFromShipped(name, e) {
+		return ""
+	}
+	var lost string
+	if keys := c.lostKeys(name); len(keys) > 0 {
+		lost = ", which loses " + strings.Join(keys, ", ")
+	}
+	return fmt.Sprintf("loops.%s replaces the shipped %s workflow%s: write workflows.%s.overrides instead, or its stages to add or remove one; "+
+		"refused in the release that refuses templates (WS1)", row, name, lost, name)
+}
+
+// lostKeys are the switches the shipped workflow name has on and this config's version of it off, as a loops row
+// spells them.
+func (c *Config) lostKeys(name string) []string {
+	was, _, _ := c.compile(name, shippedBases(nil, c.canSplit())[name])
+	now := c.StagesFor(nil, name, "")
+	now.Tests = c.rowOf(c.RowFor(name, c.HarnessProfiles[name])).Tests // no repository: StagesFor reads it off
+	kept := now.Names()
+	lost := slices.DeleteFunc(was.Names(), func(k string) bool { return slices.Contains(kept, k) })
+	if was.Stall && !now.Stall {
+		lost = append(lost, "stallSteps")
+	}
+	return lost
+}
+
 // inheritsStepUp is whether workflow name's step-up is the shipped one: the file writes none.
 func (c *Config) inheritsStepUp(name string) bool {
 	e, ok := c.written.workflows[name]
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -110,8 +110,8 @@ func legacyShippedProfile(name string, hasOwnLoop bool) HarnessProfile {
 }
 
 // shippedBases are the shipped workflows a config with these loops rows starts from. careful carries split only
-// when split says the factory can run one. A platform that customizes shipped workflows via loops.<name> or
-// loops.default keeps the legacy binding so its rows still govern.
+// when split says the factory can run one. A platform that customizes a shipped workflow through a loops row
+// (replacedBy) keeps the legacy binding so its rows still govern.
 func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
 	sp, _, _ := ShippedWorkflows()
 	if !split {
@@ -125,9 +125,9 @@ func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
 		c.Stages = stages
 		sp[WorkflowCareful] = c
 	}
-	_, userHadDefault := loops["default"]
 	for _, name := range shippedNames() {
-		if _, hasLoop := loops[name]; hasLoop || userHadDefault {
+		if replacedBy(loops, name) != "" {
+			_, hasLoop := loops[name]
 			sp[name] = legacyShippedProfile(name, hasLoop)
 		}
 	}
````

One comment of a CRD type changed:

```bash
task crd:gen
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/resources ./internal/factory/triage ./api/factory/v1alpha1 -count=1
```

- [ ] **Step 5: Say it on the pages**

````diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -179,6 +179,13 @@ its split, its code search and its judge, with no warning.
   and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
   To turn off one part, such as the judge, write it in `overrides`.
 - **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` does not change.**
+- **A `loops` row with only `models` no longer replaces the shipped workflow**, nor does `loops.default` with only
+  `models` and `stallSteps`. The workflow gets its stages back.
+- **`loops.default.stallSteps` now counts for every workflow that stops a run that commits nothing.** One
+  written as `stages` stopped at 80 steps before, whatever the row said.
+- **Any other row for a shipped workflow still replaces it**, and the factory now warns at load, with what is
+  lost. Write the change in `workflows.<name>.overrides` and remove the row: it will be refused together
+  with `templates`.
 
 See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
 
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -55,7 +55,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `api` | `listen` (the chart's `api` port is `:8082`), `humanIssuer`, `humanJWKS`, `clientIDFiles`; `groups: {admin, member}`, the two groups the API admits; `systemIssuer`, `systemJWKS` (both or neither), `systemPrincipals`; `systemIssuerMode` (`jwks`, the default, or `tokenreview`: the apiserver reviews each system token, for a cluster whose issuer the factory cannot reach, such as kind or k3d; it takes neither `systemIssuer` nor `systemJWKS`, requires `api.systemPrincipals`, and the chart binds `system:auth-delegator`); `systemRepositories: {<principal>: [owner/name]}`, the listed repositories each system principal may start runs on; `access: {links: broker, ttl}`, the broker's GitHub account links that resolve a human caller to their GitHub login (`links` must be `broker`, `ttl` at most 5m); `tls: {certFile, keyFile}`, both or neither: the API serves TLS 1.3 from that pair, re-read when it is renewed, and the broker's `factoryURL` becomes `https://` (the chart's `api.tls` writes it); absent, plaintext; `projectIDFile` and `sponsored`, see [sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}); `humanJWKS` is optional with an `https://` `humanIssuer`, whose discovery document names it; `preset` is `zitadel` (the default, today's token rules) or `generic`, any OIDC issuer, which needs `rolesClaim` (a claim name, or an RFC 6901 pointer such as `/realm_access/roles`) and takes `tokenUse` (`id`, the default: the broker forwards the human's ID token, whose `aud` holds one of `clientIDFiles`' ids; or `access`, with `audience` or `audienceFile`, which `sponsored` needs too, in place of `projectIDFile`) and `sponsoredClientClaim` (`generic` only: the claim naming a sponsored token's client, one of `cid` (Okta), `appid` (Entra), `azp` or `client_id`; `azp` or `client_id` naming another client still refuses) | Required but `groups`, `access` and the system keys; `groups` defaults to `agents-admin` and `agents-member`, the broker's values. Without `access` every human run is refused |
 | `runlore` | `listen`, `tokenFile`, `minConfidence` (0–1], `dailyCap`; `repository`, the listed repository its issues and tasks go to | Required but `repository`, which defaults to the first entry |
 | `sandbox` | `suspend: {enabled}`: a run `POST /v1/runs` starts in an attended room gets `spec.suspendable: true`, which lets the room broker suspend it while its approval waits on an idle room (the broker's `suspend` config). Fixed on the claim at create | `enabled` false |
-| `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})' `default` (`{ask: true, review: true, stallSteps: 80, judge: none}`), `quick` (`{ask: true, review: false, stallSteps: 80, judge: none}`) and `careful` rows |
+| `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | `default`: `{ask: true, review: true, stallSteps: 80, judge: none}` |
 | `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models, overrides ([a shipped workflow's](#change-a-shipped-workflow))}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
 | `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
 | `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
@@ -326,22 +326,32 @@ does not have, and in a workflow of your own.
 
 Each entry under `loops` configures a workflow's stage switches, loop policy, split budget,
 built-in tools, and public model overrides: `<workflow>: {ask, plan, tests, search, review,
-stallSteps, continuations, judge, scope, split, models}`. The shipped defaults are `default`
-(`{ask: true, review: true, stallSteps: 80, judge: none}`), `quick`
-(`{ask: true, review: false, stallSteps: 80, judge: none}`), and `careful`: `quick` and `standard`
-end a run that commits nothing in 80 steps; only `careful` runs the completion judge.
+stallSteps, continuations, judge, scope, split, models}`. One row is shipped, `default`
+(`{ask: true, review: true, stallSteps: 80, judge: none}`): `quick`, `standard` and `careful` set
+these in their stages.
+
+A row can still change them:
+
+| The row | What it does to a shipped workflow |
+|---|---|
+| `loops.<workflow>` or `loops.default` with only `models` | Changes the models, nothing else |
+| `loops.default` with `stallSteps`, alone or beside `models` | Also sets after how many steps a run that commits nothing ends, in every workflow that has the stall rule, the ones written as `stages` included |
+| Any other row, the workflow's own or `default`'s | Replaces the workflow with the older form, which reads the row. The factory warns at load, and names what is lost |
+
+In place of a row of the last kind, write `workflows.<name>.overrides` ([above](#change-a-shipped-workflow)):
+the row will be refused together with `templates`.
 
 ### Row resolution and inheritance
 
 Rows are keyed by a workflow name or `default` (every workflow without its own row); a row named
 after a class is refused. A task reads its workflow's `loop`, else the row named after its
-workflow, else `default`'s. A workflow written as `stages` takes its settings from them: its row may
+workflow, else `default`'s. A workflow you write as `stages` takes its settings from them: its row may
 hold `models` only, and any other key is refused.
 
 A row inherits each key it leaves unset from `default`'s (WF10): `models` role by role and tier by
 tier, `split` whole, and any key the row sets (`ask: false`, `plan: false`, `review: false`,
-`scope: off`, `search: false`, and `judge: none` included) is its own. The factory warns at load
-about each key a row inherits, and when inheritance switches its loop policy on.
+`scope: off`, `search: false`, and `judge: none` included) is its own. Where the workflow reads the whole
+row, the factory warns at load about each key the row inherits, and when that switches its loop policy on.
 
 ### Stage switches
 
@@ -372,9 +382,9 @@ on when it sets any of `stallSteps` (1–500), `continuations` (0–5), or `judg
 `frontier` propose [a split]({{< relref "/docs/concepts/factory.md#splits" >}}). `familyUSD`
 defaults to four of the child tier's `taskUSD`, and `childTier` to `standard`. It is refused
 without `plan: true` or `scope: scoper` on the same row, on `docs-links`, `revert`, or an oracle
-class, and without `meter.prices`. `anyTier: true` (default `false`; set on the shipped `careful`
-row) offers splits on every task of the workflow regardless of tier (needed where no classifier is
-deployed, so every task is `standard`).
+class, and without `meter.prices`. `anyTier: true` (default `false`) offers splits on every task of
+the workflow regardless of tier (needed where no classifier is deployed, so every task is `standard`).
+A split written in `stages`, as the shipped `careful` has, is always offered on every tier.
 
 `parallel` (`1` or `2`, default `1`) lets two parts of one split run at once. It is read here only: a
 workflow written as `stages` splits with `split: {maxParts}` and runs one part at a time. Two parts run
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config config/crd charts/agent-factory-crds website/content/docs
git commit -m "feat(factory): a loops row with only models keeps the shipped workflow"
```

## Task 4: Every setting with where it comes from, and the past definitions

**Files:**
- Create: `internal/factory/config/workflowsettings.go`, `internal/factory/config/shipped_releases.yaml`
- Modify: `internal/factory/config/workflows.go`, `shipped.go`, `definition.go` and `config.go`, `go.mod`
- Test: `internal/factory/config/workflowsettings_test.go` (new)

**Interfaces:**
- Consumes:
  - `MergeWorkflow`, `startsFromShipped`, `Config.written` (task 1), `replacedBy` (task 3)
  - `(*Config).Workflow(name string) (HarnessProfile, bool)`, `(*Config).CompiledStagesForProfile(workflow string, p HarnessProfile) []StageDef`
  - `(*Config).RowFor(name string, p HarnessProfile) string`, `(*Config).LoopFor(class string) *LoopPolicy`
- Produces:
  - `type WorkflowSetting struct { Key, Value string; Shipped bool }`
  - `(*Config).WorkflowNames() []string`: quick, standard, careful, then the platform's own
  - `(*Config).WorkflowSettings(name string) []WorkflowSetting`: nil for an unknown name
  - `type ShippedChange struct { Workflow, Key, From, To string; Release string }`
  - `(*Config).ShippedChanges(since string) ([]ShippedChange, error)`
  - `shippedBases(shipped map[string]HarnessProfile, loops map[string]Loop, split bool) map[string]HarnessProfile`: it now takes the shipped workflows, so a past release's can be used in their place
  - `(*Config).shippedBase(name string, loops map[string]Loop) HarnessProfile`, `overShipped(workflows, base map[string]HarnessProfile) map[string]HarnessProfile`
  - `(*Config).keepCarefulTester() bool`: the rule that `config.go` already had for `loops.careful`, now a function, because the older releases followed it too

- [ ] **Step 1: Write the failing tests**

`TestTheNewestShippedEntryIsWhatIsShipped` is the guard: the next person who changes `ShippedWorkflows()` gets the entry to paste.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowsettings_test.go
@@ -0,0 +1,264 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"fmt"
+	"maps"
+	"reflect"
+	"slices"
+	"strings"
+	"testing"
+
+	"golang.org/x/mod/semver"
+	"sigs.k8s.io/yaml"
+)
+
+// settingLines are workflow name's settings as lines "key value origin".
+func settingLines(c *Config, name string) []string {
+	var out []string
+	for _, s := range c.WorkflowSettings(name) {
+		origin := "yours"
+		if s.Shipped {
+			origin = "shipped"
+		}
+		out = append(out, fmt.Sprintf("%s %s %s", s.Key, s.Value, origin))
+	}
+	return out
+}
+
+// WS2: every setting of a workflow is listed with where it comes from, the platform's file or the shipped workflow.
+func TestWorkflowSettings(t *testing.T) {
+	for name, tc := range map[string]struct {
+		file, workflow, want string
+	}{
+		"some keys, an override and a row of models": {`workflows:
+  careful:
+    models: {scoper: gemini-standard}
+    effort: {scoper: low}
+    overrides: {implementer: {judge: none}}
+loops:
+  default: {stallSteps: 90}
+  careful: {models: {reviewer: {standard: gemini-standard}, scoper: {standard: gemini-standard}}}
+`, WorkflowCareful, `
+description Planned first, judged before review. For wide or unclear tasks. shipped
+budget frontier shipped
+stepUp none shipped
+models.scoper gemini-standard yours
+effort.scoper low yours
+stages scoper, tester, implementer, reviewer shipped
+scoper.split.maxParts 4 shipped
+scoper.gate.when plan-first shipped
+tester.when repository.testFirst shipped
+implementer.checks true shipped
+implementer.search true shipped
+implementer.stall true shipped
+implementer.judge none yours
+reviewer.maxRounds 2 shipped
+loops.default.stallSteps 90 yours
+loops.careful.models.reviewer.standard gemini-standard yours`},
+		"nothing written": {"", WorkflowQuick, `
+description One implementer. For changes a check can verify. shipped
+budget standard shipped
+stepUp standard shipped
+stages implementer shipped
+implementer.checks true shipped
+implementer.search false shipped
+implementer.stall true shipped
+implementer.judge none shipped
+loops.default.stallSteps 80 shipped`},
+		"a workflow of the platform's own": {`workflows:
+  mine:
+    description: Ours.
+    budget: light
+    escalation: {outOfBudget: careful}
+    stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer, judge: evidence, maxRounds: 3}]
+`, "mine", `
+description Ours. yours
+budget light yours
+escalation.outOfBudget careful yours
+escalation.notConverged none yours
+stages scoper, implementer yours
+scoper.split.maxParts 2 yours
+scoper.gate.when none yours
+implementer.checks true yours
+implementer.search false yours
+implementer.stall true yours
+implementer.judge evidence yours
+implementer.maxRounds 3 yours
+loops.default.stallSteps 80 shipped`},
+		"a row in the shipped workflow's place": {`loops: {careful: {judge: tier-standard, continuations: 0, stallSteps: 60}}
+`, WorkflowCareful, `
+description Planned first, judged before review. For wide or unclear tasks. shipped
+budget frontier shipped
+stepUp none shipped
+stages tester, implementer, reviewer yours
+tester.when repository.testFirst yours
+implementer.checks true yours
+implementer.search false yours
+implementer.stall true yours
+implementer.judge tier-standard yours
+implementer.maxRounds 0 yours
+reviewer.maxRounds 2 yours
+loops.careful.stallSteps 60 yours`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got := settingLines(mustParse(t, metered+tc.file), tc.workflow)
+			if want := strings.Split(strings.TrimSpace(tc.want), "\n"); !slices.Equal(got, want) {
+				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
+			}
+		})
+	}
+	c := mustParse(t, metered+"workflows: {mine: {stages: [{role: implementer}]}, adopted: {template: none}}\n")
+	if got := c.WorkflowSettings("nope"); got != nil {
+		t.Errorf("an unknown workflow has settings: %v", got)
+	}
+	if got := c.WorkflowNames(); !slices.Equal(got, []string{"quick", "standard", "careful", "mine"}) {
+		t.Errorf("the workflows are %v", got)
+	}
+}
+
+// The newest entry of shipped_releases.yaml is what this release ships. When it is not, --since would hide the
+// change: this says what to add.
+func TestTheNewestShippedEntryIsWhatIsShipped(t *testing.T) {
+	releases, err := shippedReleases()
+	if err != nil {
+		t.Fatal(err)
+	}
+	for i := 1; i < len(releases); i++ {
+		if a, b := releases[i-1].Version, releases[i].Version; semver.Compare(a, b) >= 0 {
+			t.Errorf("%s comes after %s: the oldest comes first", b, a)
+		}
+	}
+	workflows, _, loops := ShippedWorkflows()
+	if last := releases[len(releases)-1]; !reflect.DeepEqual(last.Workflows, workflows) || !reflect.DeepEqual(last.Loops, loops) {
+		now, err := yaml.Marshal([]shippedRelease{{Version: "vX.Y.Z", Workflows: workflows, Loops: loops}})
+		if err != nil {
+			t.Fatal(err)
+		}
+		t.Fatalf(`ShippedWorkflows() differs from the entry for %s in shipped_releases.yaml.
+If that release is tagged, add this entry at the end, vX.Y.Z being the next release. If it is not tagged yet,
+change its entry instead.
+
+%s`, last.Version, now)
+	}
+}
+
+// WS2: --since names each setting taken from a shipped workflow that a later release changed, and no other.
+func TestChangesSinceARelease(t *testing.T) {
+	now, _, loops := ShippedWorkflows()
+	// was is the shipped set with one workflow changed.
+	was := func(name string, change func(*HarnessProfile)) map[string]HarnessProfile {
+		out := maps.Clone(now)
+		p := out[name]
+		p.Stages = slices.Clone(p.Stages)
+		change(&p)
+		out[name] = p
+		return out
+	}
+	steps := int32(60)
+	releases := []shippedRelease{
+		{Version: "v0.67.0", Workflows: was(WorkflowCareful, func(p *HarnessProfile) { stage(p, "implementer").Judge = ""; p.Budget = "standard" }),
+			Loops: map[string]Loop{"default": {StallSteps: &steps}}},
+		{Version: "v0.68.0", Workflows: was(WorkflowCareful, func(p *HarnessProfile) { stage(p, "implementer").Judge = "tier-standard" }), Loops: loops},
+		{Version: "v0.70.0", Workflows: now, Loops: loops},
+	}
+	const judge = "careful implementer.judge none -> evidence v0.70.0"
+	for name, tc := range map[string]struct {
+		since, file string
+		want        []string
+	}{
+		"nothing written": {"v0.67.0", "", []string{
+			"quick loops.default.stallSteps 60 -> 80 v0.68.0",
+			"standard loops.default.stallSteps 60 -> 80 v0.68.0",
+			"careful budget standard -> frontier v0.68.0",
+			judge,
+			"careful implementer.maxRounds none -> 2 v0.68.0",
+			"careful loops.default.stallSteps 60 -> 80 v0.68.0",
+		}},
+		"a pre-release of the oldest": {"0.67.0-rc.2", "loops: {default: {stallSteps: 80}}\n", []string{
+			"careful budget standard -> frontier v0.68.0",
+			judge,
+			"careful implementer.maxRounds none -> 2 v0.68.0",
+		}},
+		"a release between two": {"v0.69.3", "", []string{"careful implementer.judge tier-standard -> evidence v0.70.0"}},
+		"a pre-release":         {"v0.70.0-rc.1", "", []string{"careful implementer.judge tier-standard -> evidence v0.70.0"}},
+		"the newest":            {"v0.70.0", "", nil},
+		"what the platform wrote is its own": {"v0.67.0", `workflows: {careful: {budget: frontier, overrides: {implementer: {judge: evidence, maxRounds: 2}}}}
+loops: {default: {stallSteps: 80}}
+`, nil},
+		"a workflow written whole": {"v0.69.0", "workflows: {careful: {budget: frontier, stages: [{role: implementer}]}}\n", nil},
+	} {
+		t.Run(name, func(t *testing.T) {
+			changes, err := mustParse(t, metered+tc.file).changesSince(releases, tc.since)
+			if err != nil {
+				t.Fatal(err)
+			}
+			var got []string
+			for _, ch := range changes {
+				got = append(got, fmt.Sprintf("%s %s %s -> %s %s", ch.Workflow, ch.Key, ch.From, ch.To, ch.Release))
+			}
+			if !slices.Equal(got, tc.want) {
+				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
+			}
+		})
+	}
+	for since, want := range map[string]string{
+		"v0.66.0": "the shipped workflows are recorded from v0.67.0 on, and v0.66.0 is older: use --since v0.67.0",
+		"latest":  `"latest" is not a release such as v0.67.0`,
+	} {
+		if _, err := mustParse(t, metered).changesSince(releases, since); err == nil || err.Error() != want {
+			t.Errorf("%s: got %v, want %s", since, err, want)
+		}
+	}
+}
+
+// Until v0.67 an entry for a shipped workflow, and any loops row, took the whole workflow's place. --since says what such
+// a config gets back at this upgrade, and only the new description to one that changed nothing or wrote a workflow whole.
+func TestWhatThisReleaseChanged(t *testing.T) {
+	const (
+		described = "careful description Scoped first, judged before review. For wide or unclear tasks. -> Planned first, judged before review. For wide or unclear tasks."
+		planned   = `careful stages implementer, reviewer -> scoper, tester, implementer, reviewer
+careful scoper.split.maxParts none -> 4
+careful scoper.gate.when none -> plan-first
+careful tester.when none -> repository.testFirst
+careful implementer.search false -> true
+careful implementer.judge none -> evidence
+careful implementer.maxRounds none -> 2`
+	)
+	releases, err := shippedReleases()
+	if err != nil {
+		t.Fatal(err)
+	}
+	latestRelease := releases[len(releases)-1].Version
+	for name, tc := range map[string]struct{ file, want string }{
+		"nothing written": {"", described},
+		"only a model of careful": {"workflows: {careful: {models: {reviewer: tier-frontier}}}\n", `careful description none -> Planned first, judged before review. For wide or unclear tasks.
+careful budget standard -> frontier
+` + planned},
+		"only an effort of standard": {"workflows: {standard: {effort: {reviewer: medium}}}\n", `standard description none -> An implementer and a reviewer. The default.
+standard stepUp none -> careful
+` + described},
+		"a loops row with only models": {"loops: {careful: {models: {reviewer: {standard: gemini-standard}}}}\n", described + `
+careful stages tester, implementer, reviewer -> scoper, tester, implementer, reviewer
+careful scoper.split.maxParts none -> 4
+careful scoper.gate.when none -> plan-first
+careful implementer.search false -> true
+careful implementer.judge none -> evidence
+careful implementer.maxRounds none -> 2`},
+		"an override, which v0.67 refuses": {"workflows: {careful: {overrides: {reviewer: {maxRounds: 1}}}}\n", described},
+		"a workflow written whole":         {"workflows: {careful: {budget: frontier, description: Mine, stages: [{role: implementer}]}}\n", ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			changes, err := mustParse(t, metered+tc.file).ShippedChanges("v0.67.0")
+			if err != nil {
+				t.Fatal(err)
+			}
+			var got []string
+			for _, ch := range changes {
+				got = append(got, fmt.Sprintf("%s %s %s -> %s", ch.Workflow, ch.Key, ch.From, ch.To))
+				if ch.Release != latestRelease {
+					t.Errorf("%s %s changed in %q, want %q", ch.Workflow, ch.Key, ch.Release, latestRelease)
+				}
+			}
+			if s := strings.Join(got, "\n"); s != tc.want {
+				t.Fatalf("got\n%s\nwant\n%s", s, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config -run 'TestWorkflowSettings|TestTheNewestShipped|TestChangesSince|TestWhatThisRelease' -count=1
```

Expected: the build fails with `c.WorkflowSettings undefined (type *Config has no field or method WorkflowSettings)` and `undefined: shippedReleases`.

- [ ] **Step 3: Write the list, the past definitions and the comparison**

A past release's workflows go through the same merge as today's, so only what the platform takes from Maku is compared.

v0.67.0 is the exception. Until then an entry, or any `loops` row, replaced the whole workflow. Its record says so with `replaced: true`, and the comparison applies that older rule to it. Without this, a platform with a three-line `careful` would read that only a description changes, and not that it gets its plan, its split and its judge back.

The last entry of `shipped_releases.yaml` is called v0.68.0 here. It must name the release that really ships this: task 9 sets it, right before the merge.

````diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -2087,12 +2087,8 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 	hadUserTemplates := len(c.Templates) > 0
 	c.written.workflows, c.written.loops = maps.Clone(c.HarnessProfiles), maps.Clone(c.Loops)
 	c.applyShippedWorkflows() // WF2: before Validate, so a profile may name a shipped template or row
-	// A platform's own careful row that sets no tests key keeps the tester in the release that
-	// adds the key, with a warning (WF13); the next minor reads tests by key only.
 	var carefulTestsWarn string
-	if row, ok := c.Loops[WorkflowCareful]; ok && !row.testsSet && !row.Tests && len(c.HarnessProfiles[WorkflowCareful].Stages) == 0 {
-		row.Tests = true
-		c.Loops[WorkflowCareful] = row
+	if c.keepCarefulTester() {
 		carefulTestsWarn = "loops.careful: set tests: true to keep the tester; read by key from the next minor"
 	}
 	perDay := c.MergeGuardrails.WithDefaults().MaxPerDay
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -458,7 +458,7 @@ func (c *Config) CompileCandidate(name string, rawYAML []byte) (HarnessProfile,
 		return HarnessProfile{}, Stages{}, errors.New(strings.Join(problems, "\n"))
 	}
 	if startsFromShipped(name, p) {
-		p = MergeWorkflow(shippedBases(c.written.loops, c.canSplit())[name], p)
+		p = MergeWorkflow(c.shippedBase(name, c.written.loops), p)
 	}
 
 	if len(p.Stages) > 0 {
--- a/internal/factory/config/shipped.go
+++ b/internal/factory/config/shipped.go
@@ -105,13 +105,19 @@ func (o StageOverride) keys() []string {
 	return out
 }
 
+// shippedBase is the shipped workflow name as a config with these loops rows starts from it.
+func (c *Config) shippedBase(name string, loops map[string]Loop) HarnessProfile {
+	shipped, _, _ := ShippedWorkflows()
+	return shippedBases(shipped, loops, c.canSplit())[name]
+}
+
 // overrideProblems is why the overrides of e, the entry called name as the platform wrote it, are refused; none when
 // it has none.
 func (c *Config) overrideProblems(name string, e HarnessProfile) []string {
 	if len(e.Overrides) == 0 {
 		return nil
 	}
-	at, base := "workflows."+name, shippedBases(c.written.loops, c.canSplit())[name]
+	at, base := "workflows."+name, c.shippedBase(name, c.written.loops)
 	switch {
 	case !slices.Contains(shippedNames(), name):
 		return []string{at + ".overrides: only quick, standard and careful take it: set the stage's keys in stages"}
@@ -221,7 +227,7 @@ func (c *Config) ReplacedWarning(name string) string {
 // lostKeys are the switches the shipped workflow name has on and this config's version of it off, as a loops row
 // spells them.
 func (c *Config) lostKeys(name string) []string {
-	was, _, _ := c.compile(name, shippedBases(nil, c.canSplit())[name])
+	was, _, _ := c.compile(name, c.shippedBase(name, nil))
 	now := c.StagesFor(nil, name, "")
 	now.Tests = c.rowOf(c.RowFor(name, c.HarnessProfiles[name])).Tests // no repository: StagesFor reads it off
 	kept := now.Names()
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/shipped_releases.yaml
@@ -0,0 +1,59 @@
+# SPDX-License-Identifier: Apache-2.0
+# The shipped workflows of each release that changed one, the oldest first: maku workflow show --since compares a
+# config with them. The last entry is what this release ships: TestTheNewestShippedEntryIsWhatIsShipped fails when
+# ShippedWorkflows() changes without one, and prints the entry to add. Never change the entry of a release that is out.
+# replaced: what a config wrote for a shipped workflow took the whole one's place. No later release has it.
+- version: v0.67.0
+  replaced: true
+  workflows:
+    quick:
+      description: One implementer. For changes a check can verify.
+      budget: standard
+      stepUp: standard
+      stages:
+        - {role: implementer, stall: true}
+    standard:
+      description: An implementer and a reviewer. The default.
+      budget: standard
+      stepUp: careful
+      stages:
+        - {role: implementer, stall: true}
+        - {role: reviewer, maxRounds: 2}
+    careful:
+      description: Scoped first, judged before review. For wide or unclear tasks.
+      budget: frontier
+      stages:
+        - {role: scoper, split: {maxParts: 4}, gate: {when: plan-first}}
+        - {role: tester, when: repository.testFirst}
+        - {role: implementer, search: true, stall: true, judge: evidence}
+        - {role: reviewer, maxRounds: 2}
+    none: {template: none}
+  loops:
+    default: {ask: true, review: true, stallSteps: 80, judge: none}
+# careful's description says planned, not scoped.
+- version: v0.68.0
+  workflows:
+    quick:
+      description: One implementer. For changes a check can verify.
+      budget: standard
+      stepUp: standard
+      stages:
+        - {role: implementer, stall: true}
+    standard:
+      description: An implementer and a reviewer. The default.
+      budget: standard
+      stepUp: careful
+      stages:
+        - {role: implementer, stall: true}
+        - {role: reviewer, maxRounds: 2}
+    careful:
+      description: Planned first, judged before review. For wide or unclear tasks.
+      budget: frontier
+      stages:
+        - {role: scoper, split: {maxParts: 4}, gate: {when: plan-first}}
+        - {role: tester, when: repository.testFirst}
+        - {role: implementer, search: true, stall: true, judge: evidence}
+        - {role: reviewer, maxRounds: 2}
+    none: {template: none}
+  loops:
+    default: {ask: true, review: true, stallSteps: 80, judge: none}
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -91,29 +91,27 @@ func ShippedWorkflows() (profiles map[string]HarnessProfile, templates map[strin
 	return profiles, templates, loops
 }
 
-// legacyShippedProfile returns the pre-WR11 workflow definition for name when a platform
-// customizes a shipped workflow through its legacy loops table without redefining workflows.<name>.
-func legacyShippedProfile(name string, hasOwnLoop bool) HarnessProfile {
+// legacyShippedProfile returns the pre-WR11 form of p, the shipped workflow name, when a platform
+// customizes it through its legacy loops table without redefining workflows.<name>.
+func legacyShippedProfile(name string, p HarnessProfile, hasOwnLoop bool) HarnessProfile {
+	out := HarnessProfile{Template: "pair", StepUp: p.StepUp, Description: p.Description}
 	switch name {
 	case WorkflowQuick:
-		return HarnessProfile{Template: "solo", StepUp: WorkflowStandard, Description: "One implementer. For changes a check can verify."}
-	case WorkflowStandard:
-		return HarnessProfile{Template: "pair", StepUp: WorkflowCareful, Description: "An implementer and a reviewer. The default."}
+		out.Template = "solo"
 	case WorkflowCareful:
-		p := HarnessProfile{Template: "pair", Tier: "frontier", Description: "Planned first, judged before review. For wide or unclear tasks."}
+		out.Tier = "frontier"
 		if hasOwnLoop {
-			p.Loop = WorkflowCareful
+			out.Loop = WorkflowCareful
 		}
-		return p
 	}
-	return HarnessProfile{}
+	return out
 }
 
-// shippedBases are the shipped workflows a config with these loops rows starts from. careful carries split only
-// when split says the factory can run one. A platform that customizes a shipped workflow through a loops row
-// (replacedBy) keeps the legacy binding so its rows still govern.
-func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
-	sp, _, _ := ShippedWorkflows()
+// shippedBases are the workflows, of shipped, that a config with these loops rows starts from. careful carries
+// split only when split says the factory can run one. A platform that customizes a shipped workflow through a
+// loops row (replacedBy) keeps the legacy binding so its rows still govern.
+func shippedBases(shipped map[string]HarnessProfile, loops map[string]Loop, split bool) map[string]HarnessProfile {
+	sp := maps.Clone(shipped)
 	if !split {
 		c := sp[WorkflowCareful]
 		stages := slices.Clone(c.Stages)
@@ -128,7 +126,7 @@ func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
 	for _, name := range shippedNames() {
 		if replacedBy(loops, name) != "" {
 			_, hasLoop := loops[name]
-			sp[name] = legacyShippedProfile(name, hasLoop)
+			sp[name] = legacyShippedProfile(name, sp[name], hasLoop)
 		}
 	}
 	return sp
@@ -139,19 +137,26 @@ func shippedBases(loops map[string]Loop, split bool) map[string]HarnessProfile {
 // other entry they hold is kept whole: a platform's own standard, or its own careful row (WF2, WR11).
 func FillShippedWorkflows(profiles map[string]HarnessProfile, templates map[string]Template,
 	loops map[string]Loop, split bool) (map[string]HarnessProfile, map[string]Template, map[string]Loop) {
-	_, st, sl := ShippedWorkflows()
-	sp := shippedBases(loops, split)
-	for name, e := range profiles {
-		if startsFromShipped(name, e) {
-			profiles[name] = MergeWorkflow(sp[name], e)
-		}
-	}
-	profiles = fill(profiles, sp)
+	sp, st, sl := ShippedWorkflows()
+	profiles = overShipped(profiles, shippedBases(sp, loops, split))
 	templates = fill(templates, st)
 	loops = fill(loops, sl)
 	return profiles, templates, loops
 }
 
+// overShipped is a config's workflows and, for each name of base it lacks, base's: an entry that starts from a
+// shipped workflow is laid over it.
+func overShipped(workflows, base map[string]HarnessProfile) map[string]HarnessProfile {
+	out := maps.Clone(base)
+	for name, e := range workflows {
+		if startsFromShipped(name, e) {
+			e = MergeWorkflow(base[name], e)
+		}
+		out[name] = e
+	}
+	return out
+}
+
 func fill[V any](dst, shipped map[string]V) map[string]V {
 	if dst == nil {
 		dst = map[string]V{}
@@ -169,6 +174,18 @@ func (c *Config) applyShippedWorkflows() {
 	c.HarnessProfiles, c.Templates, c.Loops = FillShippedWorkflows(c.HarnessProfiles, c.Templates, c.Loops, c.canSplit())
 }
 
+// keepCarefulTester keeps the tester of a platform's own careful row that sets no tests key, in the release that adds
+// the key (WF13), and reports whether it did; the next minor reads tests by key only.
+func (c *Config) keepCarefulTester() bool {
+	row, ok := c.Loops[WorkflowCareful]
+	if !ok || row.testsSet || row.Tests || len(c.HarnessProfiles[WorkflowCareful].Stages) > 0 {
+		return false
+	}
+	row.Tests = true
+	c.Loops[WorkflowCareful] = row
+	return true
+}
+
 // canSplit is whether the shipped careful workflow splits here: it needs what validateLoops asks of any
 // split, a metered, priced runtime whose runs carry a gateway identity.
 func (c *Config) canSplit() bool {
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowsettings.go
@@ -0,0 +1,248 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"cmp"
+	_ "embed" // shipped_releases.yaml
+	"fmt"
+	"maps"
+	"slices"
+	"strings"
+
+	"golang.org/x/mod/semver"
+	"sigs.k8s.io/yaml"
+)
+
+// WorkflowSetting is one setting of a workflow, as this config runs it. Shipped is whether it comes from Maku
+// rather than from the platform's own config.
+type WorkflowSetting struct {
+	Key, Value string
+	Shipped    bool
+}
+
+// WorkflowNames are the workflows with a stage to run: the shipped ones, from the lightest, then the platform's own.
+func (c *Config) WorkflowNames() []string {
+	own := slices.DeleteFunc(slices.Sorted(maps.Keys(c.HarnessProfiles)), func(name string) bool {
+		return c.HarnessProfiles[name].Template == TemplateNone || slices.Contains(shippedNames(), name)
+	})
+	return append(shippedNames(), own...)
+}
+
+// WorkflowSettings lists each setting of workflow name with where it comes from (WS2): the workflow's own keys, then
+// its stages' in run order, then what it reads from loops. It is nil for a name that is no workflow.
+func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
+	p, ok := c.Workflow(name)
+	if !ok {
+		return nil
+	}
+	e, wrote := c.written.workflows[name]
+	based := !wrote || startsFromShipped(name, e)              // it starts from the shipped workflow
+	staged := based && replacedBy(c.written.loops, name) == "" // and has its stages
+	var out []WorkflowSetting
+	add := func(key, value string, shipped bool) {
+		out = append(out, WorkflowSetting{Key: key, Value: cmp.Or(value, "none"), Shipped: shipped})
+	}
+
+	add("description", p.Description, based && e.Description == "")
+	add("budget", cmp.Or(p.EffectiveTier(), "standard"), based && e.Budget == "")
+	if x := p.Escalation; x != nil {
+		add("escalation.outOfBudget", x.OutOfBudget, false)
+		add("escalation.notConverged", x.NotConverged, false)
+	} else {
+		add("stepUp", p.StepUp, based && e.StepUp == "")
+	}
+	for _, role := range slices.Sorted(maps.Keys(p.Models)) {
+		add("models."+role, string(p.Models[role]), based && e.Models[role] == "")
+	}
+	for _, role := range slices.Sorted(maps.Keys(p.Effort)) {
+		add("effort."+role, string(p.Effort[role]), based && e.Effort[role] == "")
+	}
+
+	row, stages := c.RowFor(name, p), c.CompiledStagesForProfile(name, p)
+	loop := c.LoopFor(row)
+	var roles []string
+	for _, s := range stages {
+		roles = append(roles, s.Role)
+	}
+	add("stages", strings.Join(roles, ", "), staged)
+	for _, s := range stages {
+		o := e.Overrides[s.Role]
+		set := func(key string, value any, overridden bool) {
+			add(s.Role+"."+key, fmt.Sprint(value), staged && !overridden)
+		}
+		switch s.Role {
+		case "scoper":
+			split, gate := SplitDef{MaxParts: 1}, GateDef{} // 1: never split
+			if s.Split != nil {
+				split = *s.Split
+			}
+			if s.Gate != nil {
+				gate = *s.Gate
+			}
+			set("split.maxParts", split.MaxParts, o.Split != nil)
+			set("gate.when", gate.When, false)
+		case "tester":
+			set("when", cmp.Or(s.When, "always"), false)
+		case "implementer":
+			set("checks", on(s.Checks), o.Checks != nil)
+			set("search", s.Search, o.Search != nil)
+			set("stall", loop != nil, o.Stall != nil)
+			set("judge", s.Judge, o.Judge != nil)
+			if s.Judge != "" {
+				set("maxRounds", loop.Continuations, o.MaxRounds != nil)
+			}
+		case "triager": // it only proposes: nothing to set
+		default: // the reviewer, or a read role of the platform's own
+			set("maxRounds", s.MaxRounds, o.MaxRounds != nil)
+		}
+	}
+
+	// from is the loops row that sets a key the workflow reads: its own, else default's.
+	from := func(set func(Loop) bool) string {
+		if set(c.Loops[row]) {
+			return row
+		}
+		return "default"
+	}
+	if loop != nil {
+		steps := func(l Loop) bool { return l.StallSteps != nil }
+		at := "default" // the one row a workflow written as stages reads them from
+		if len(p.Stages) == 0 {
+			at = from(steps)
+		}
+		add("loops."+at+".stallSteps", fmt.Sprint(loop.StallSteps), !steps(c.written.loops[at]))
+	}
+	models := c.rowOf(row).Models
+	for _, role := range slices.Sorted(maps.Keys(models)) {
+		if p.Models[role] != "" || !slices.Contains(roles, role) { // the workflow's own model wins (ModelFor)
+			continue
+		}
+		for _, tier := range slices.Sorted(maps.Keys(models[role])) {
+			named := func(l Loop) bool { return l.Models[role][tier] != "" }
+			at := from(named)
+			add(fmt.Sprintf("loops.%s.models.%s.%s", at, role, tier), string(models[role][tier]), !named(c.written.loops[at]))
+		}
+	}
+	return out
+}
+
+//go:embed shipped_releases.yaml
+var shippedReleasesYAML []byte
+
+// shippedRelease is the shipped workflows as a release that changed one had them, with the shipped loops row.
+type shippedRelease struct {
+	Version string `json:"version"`
+	// Replaced is the rule until v0.67 (WS1): what a config wrote for a shipped workflow took the whole one's place.
+	Replaced  bool                      `json:"replaced,omitempty"`
+	Workflows map[string]HarnessProfile `json:"workflows"`
+	Loops     map[string]Loop           `json:"loops"`
+}
+
+// shippedReleases are the entries of shipped_releases.yaml, the oldest first.
+func shippedReleases() ([]shippedRelease, error) {
+	var out []shippedRelease
+	if err := yaml.UnmarshalStrict(shippedReleasesYAML, &out); err != nil {
+		return nil, fmt.Errorf("shipped_releases.yaml: %w", err)
+	}
+	return out, nil
+}
+
+// ShippedChange is a setting that a workflow of this config takes from Maku, and that an upgrade changes.
+type ShippedChange struct {
+	Workflow, Key, From, To string
+	// Release is the one that gave the setting its new value.
+	Release string
+}
+
+// ShippedChanges are the settings this config takes from Maku that are no longer what they were in release since, such
+// as v0.67.0 (WS2): one that a release changed, or one that its own entry left out until v0.67. What the platform writes
+// itself is never one.
+func (c *Config) ShippedChanges(since string) ([]ShippedChange, error) {
+	releases, err := shippedReleases()
+	if err != nil {
+		return nil, err
+	}
+	return c.changesSince(releases, since)
+}
+
+func (c *Config) changesSince(releases []shippedRelease, since string) ([]ShippedChange, error) {
+	v := "v" + strings.TrimPrefix(since, "v")
+	if !semver.IsValid(v) {
+		return nil, fmt.Errorf("%q is not a release such as %s", since, releases[0].Version)
+	}
+	for len(releases) > 1 && semver.Compare(releases[1].Version, v) <= 0 {
+		releases = releases[1:] // the first one left is what since shipped
+	}
+	if base, _, _ := strings.Cut(v, "-"); semver.Compare(releases[0].Version, base) > 0 { // its pre-releases shipped the oldest entry too
+		return nil, fmt.Errorf("the shipped workflows are recorded from %s on, and %s is older: use --since %[1]s", releases[0].Version, since)
+	}
+	var out []ShippedChange
+	for _, name := range c.WorkflowNames() {
+		var keys []string // as the newest release lists them, then the ones that are gone
+		taken := make([]map[string]string, len(releases))
+		for i := len(releases) - 1; i >= 0; i-- {
+			taken[i] = map[string]string{}
+			for _, s := range c.under(releases[i]).WorkflowSettings(name) {
+				if releases[i].Replaced { // whoever wrote it then: what counts is that Maku gives it now
+					s.Shipped = slices.Contains(keys, s.Key)
+				}
+				if !s.Shipped {
+					continue
+				}
+				taken[i][s.Key] = s.Value
+				if !slices.Contains(keys, s.Key) {
+					keys = append(keys, s.Key)
+				}
+			}
+		}
+		for _, key := range keys {
+			ch := ShippedChange{Workflow: name, Key: key, From: cmp.Or(taken[0][key], "none"), To: cmp.Or(taken[len(taken)-1][key], "none")}
+			if ch.From == ch.To {
+				continue
+			}
+			for i := 1; i < len(taken); i++ {
+				if taken[i][key] != taken[i-1][key] {
+					ch.Release = releases[i].Version
+				}
+			}
+			out = append(out, ch)
+		}
+	}
+	return out, nil
+}
+
+// under is c with the shipped workflows of release r in place of this one's.
+// Do not mutate def.StallSteps on a user-written loops.default row: doing so fabricates a
+// tier-light judge when simulating legacy releases (e.g. --since v0.67.0).
+func (c *Config) under(r shippedRelease) *Config {
+	past := *c
+	def, ok := c.written.loops["default"]
+	if !ok {
+		def = r.Loops["default"]
+	}
+	past.Loops = maps.Clone(c.Loops)
+	past.Loops["default"] = def
+	past.HarnessProfiles = overShipped(c.written.workflows, shippedBases(r.Workflows, c.written.loops, c.canSplit()))
+	if r.Replaced {
+		past.replaceShipped(r.Workflows)
+	}
+	return &past
+}
+
+// replaceShipped makes c run each shipped workflow it changes as the releases until v0.67 did: its entry alone, or the
+// older form of one that a loops row touches. An entry with overrides, which those releases refuse, stays as it is.
+func (c *Config) replaceShipped(shipped map[string]HarnessProfile) {
+	_, all := c.written.loops["default"]
+	for _, name := range shippedNames() {
+		e, wrote := c.written.workflows[name]
+		_, own := c.written.loops[name]
+		switch {
+		case len(e.Overrides) > 0:
+		case wrote:
+			c.HarnessProfiles[name] = e
+		case own || all:
+			c.HarnessProfiles[name] = legacyShippedProfile(name, shipped[name], own)
+		}
+	}
+	c.keepCarefulTester()
+}
````

`golang.org/x/mod` is in the module graph already. This makes it a direct dependency, and changes nothing in `go.sum`:

```bash
go mod tidy
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/resources -count=1
```

- [ ] **Step 5: See the guard bite**

Change `"evidence"` to `""` in `careful`'s implementer in `ShippedWorkflows()`, and run:

```bash
go test ./internal/factory/config -run TestTheNewestShipped -count=1
```

Expected: FAIL with `ShippedWorkflows() differs from the entry for v0.68.0 in shipped_releases.yaml.`, what to do, and the entry to add. Put `"evidence"` back.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config go.mod
git commit -m "feat(factory): list a workflow's settings with where each comes from"
```

## Task 5: `maku workflow show`

**Files:**
- Create: `internal/app/maku_workflow.go`
- Modify: `internal/app/maku.go`, `internal/app/maku_policy.go`, `internal/app/maku_config.go`
- Modify: `website/content/docs/reference/cli.md`, `reference/config.md`, `operate/upgrading.md`, `concepts/roles.md`, `use/interfaces/cli.md`
- Test: `internal/app/maku_workflow_test.go` (new), `internal/app/maku_config_test.go`

**Interfaces:**
- Consumes:
  - `(*Config).ReplacedWarning` (task 3), `(*Config).WorkflowNames`, `(*Config).WorkflowSettings`, `(*Config).ShippedChanges` (task 4)
  - `loadServed(cfgPath string, manifests []string) (*config.Config, error)`, `(*Config).TaskTier(r *Repository, workflow, current string) string`, `roomview.Dollars(usd float64) string`
- Produces: `(Maku).workflowShow(args []string) error`, for `maku workflow show [<name>] --config FILE [--since vX.Y.Z] [MANIFEST...]`

- [ ] **Step 1: Write the failing tests**

They run the command on a machine where maku is not configured, over the objects that the package's other tests already use.

`TestMakuConfigValidateBase` pins the whole output of `config validate`. It now skips the warnings that come first.

````diff
--- a/internal/app/maku_config_test.go
+++ b/internal/app/maku_config_test.go
@@ -279,8 +279,12 @@ MergePolicy docs-links (generation 1 -> 2):
 warning: binding: Repository/ai-native-ref dead-links: MissingParameter: monitor.flux needs Repository.spec.merge.fluxSource
 ok: 13 accepted
 `
-	if out.String() != want {
-		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
+	got := out.String()
+	for strings.HasPrefix(got, "warning: ") { // what the factory logs when it starts comes first
+		_, got, _ = strings.Cut(got, "\n")
+	}
+	if got != want {
+		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
 	}
 	out.Reset()
 	err := m.run(t.Context(), []string{"config", "validate", "--config", residual, "--base-config", residual, "--base", base, "--expect-unchanged", next})
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_workflow_test.go
@@ -0,0 +1,167 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"bytes"
+	"os"
+	"path/filepath"
+	"strings"
+	"testing"
+
+	"sigs.k8s.io/yaml"
+
+	"github.com/Smana/maku/internal/factory/resources"
+)
+
+// tunedWorkflows tune quick and careful, leave standard alone and add a workflow of the platform's own.
+const tunedWorkflows = `
+quick: {budget: light}
+careful:
+  models: {reviewer: tier-frontier}
+  effort: {scoper: low}
+  overrides: {implementer: {judge: none}}
+mine:
+  budget: light
+  stages: [{role: implementer}]
+`
+
+// workflowShow runs maku workflow show on a machine where maku is not configured, over ai-native-ref's objects with
+// tunedWorkflows added and no loops.
+func workflowShow(t *testing.T, args ...string) (string, error) {
+	t.Helper()
+	objects := splitANR(t, func(objs []resources.Object) {
+		for i := range objs {
+			if objs[i].Kind != resources.KindFactory {
+				continue
+			}
+			workflows := objs[i].Spec["workflows"].(map[string]any)
+			if err := yaml.Unmarshal([]byte(tunedWorkflows), &workflows); err != nil {
+				t.Fatal(err)
+			}
+			delete(objs[i].Spec, "loops")
+		}
+	})
+	var out bytes.Buffer
+	args = append(append([]string{"workflow", "show"}, args...), "--config", anrResidual(t), objects)
+	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), args)
+	return out.String(), err
+}
+
+// WS1, WS2: each setting of a workflow, its value, and whether it is the platform's or Maku's.
+func TestMakuWorkflowShow(t *testing.T) {
+	out, err := workflowShow(t, "careful")
+	if err != nil {
+		t.Fatal(err)
+	}
+	want := `careful, up to $13.60
+  description                Planned first, judged before review. For wide or unclear tasks.   shipped
+  budget                     frontier                                shipped
+  stepUp                     none                                    shipped
+  models.reviewer            tier-frontier                           yours
+  effort.scoper              low                                     yours
+  stages                     scoper, tester, implementer, reviewer   shipped
+  scoper.split.maxParts      4                                       shipped
+  scoper.gate.when           plan-first                              shipped
+  tester.when                repository.testFirst                    shipped
+  implementer.checks         true                                    shipped
+  implementer.search         true                                    shipped
+  implementer.stall          true                                    shipped
+  implementer.judge          none                                    yours
+  reviewer.maxRounds         2                                       shipped
+  loops.default.stallSteps   80                                      shipped
+`
+	if out != want {
+		t.Errorf("got\n%s\nwant\n%s", out, want)
+	}
+
+	if out, err = workflowShow(t); err != nil {
+		t.Fatal(err)
+	}
+	var heads []string
+	for _, l := range strings.Split(out, "\n") {
+		if l != "" && !strings.HasPrefix(l, " ") {
+			heads = append(heads, l)
+		}
+	}
+	// A workflow's budget only raises what a task may spend: with a light one, quick and mine say what standard says.
+	if got := strings.Join(heads, "; "); got != "quick, up to $5.10; standard, up to $5.10; careful, up to $13.60; checked, up to $5.10; mine, up to $5.10; plain, up to $5.10" {
+		t.Errorf("with no name: %s\n%s", got, out)
+	}
+}
+
+// WS2: --since prints only what an upgrade from that release changes in the settings taken from Maku.
+func TestMakuWorkflowShowSince(t *testing.T) {
+	out, err := workflowShow(t, "--since", "v0.67.0")
+	if err != nil {
+		t.Fatal(err)
+	}
+	if !strings.Contains(out, "quick     stepUp        none -> standard  ") {
+		t.Errorf("quick, which only sets a budget, gets its step-up back, and it is not said:\n%s", out)
+	}
+	const line = "careful   description   Scoped first, judged before review. For wide or unclear tasks. -> "
+	if !strings.Contains(out, line) || strings.Contains(out, "implementer.judge") || strings.Contains(out, "mine") {
+		t.Errorf("got\n%s\nwant %s...", out, line)
+	}
+	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
+		if !strings.Contains(l, " -> ") || !strings.Contains(l, "   shipped, changed in v0.") {
+			t.Errorf("line %q", l)
+		}
+	}
+	if out, err = workflowShow(t, "mine", "--since", "v0.67.0"); err != nil || out != "Nothing you take from the shipped workflows changed since v0.67.0.\n" {
+		t.Errorf("a workflow of the platform's own: %v\n%s", err, out)
+	}
+}
+
+// A loops row that still replaces a shipped workflow is said where the platform checks its files, not in the log alone.
+func TestALoopsRowThatReplacesAWorkflowIsSaid(t *testing.T) {
+	objects := splitANR(t, func(objs []resources.Object) {
+		for i := range objs {
+			if objs[i].Kind == resources.KindFactory {
+				delete(objs[i].Spec["workflows"].(map[string]any), "careful")
+				objs[i].Spec["loops"] = map[string]any{"careful": map[string]any{"judge": "none"}}
+			}
+		}
+	})
+	const want = "warning: loops.careful replaces the shipped careful workflow, which loses "
+	for _, args := range [][]string{{"config", "validate"}, {"workflow", "show", "careful"}} {
+		var out bytes.Buffer
+		if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), append(args, "--config", anrResidual(t), objects)); err != nil {
+			t.Fatal(err)
+		}
+		if strings.Count(out.String(), want) != 1 {
+			t.Errorf("maku %s says\n%s\nwant %q once", strings.Join(args, " "), &out, want)
+		}
+	}
+	var out bytes.Buffer
+	if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), []string{"workflow", "show", "quick", "--config", anrResidual(t), objects}); err != nil || strings.Contains(out.String(), "warning") {
+		t.Errorf("quick is not replaced: %v\n%s", err, &out)
+	}
+}
+
+func TestMakuWorkflowShowRefuses(t *testing.T) {
+	dir := t.TempDir()
+	missing, orphan := filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "orphan.yaml")
+	if err := os.WriteFile(orphan, []byte(orphanPolicy), 0o600); err != nil {
+		t.Fatal(err)
+	}
+	for name, tc := range map[string]struct {
+		args []string
+		want string
+	}{
+		"an unknown workflow":          {[]string{"deep"}, `workflow show: no workflow is called "deep": quick, standard, careful, checked, mine, plain`},
+		"a release it does not know":   {[]string{"--since", "v0.60.0"}, "workflow show: the shipped workflows are recorded from v0.67.0 on, and v0.60.0 is older: use --since v0.67.0"},
+		"a manifest that is not there": {[]string{missing}, "workflow show: open " + missing},
+		"one that the factory refuses": {[]string{orphan}, "workflow show: the factory would refuse:\nRepository/orphan: NotThisFactory"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if out, err := workflowShow(t, tc.args...); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
+				t.Fatalf("got %v, want %s\n%s", err, tc.want, out)
+			}
+		})
+	}
+	var out bytes.Buffer
+	if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), []string{"workflow", "show"}); err == nil || err.Error() != "workflow show: --config is required, the factory's config file" {
+		t.Errorf("without --config: %v", err)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/app -run 'TestMakuWorkflowShow|TestALoopsRow' -count=1
```

Expected: FAIL with `not configured: run maku configure --url https://rooms.<your private domain>`. maku does not know the command as an offline one, so it asks for a broker. `TestALoopsRowThatReplacesAWorkflowIsSaid` fails on `config validate`, which says `ok: 13 accepted` and no warning.

- [ ] **Step 3: Write the command**

The amount beside a workflow's name is the one the catalogue shows. It reads `TaskTier`, not the workflow's own budget: a budget only raises what a task may spend, so a workflow with `budget: light` says what `standard` says.

`loadServed` wrote "policy:" before its errors. Its callers say who they are now.

A platform reads its files with `config validate` and `workflow show`, long before it reads the factory's log. So both print the warning on a row that replaces a workflow: `config validate` with every other warning of the load, `workflow show` for the workflows it prints.

````diff
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -124,6 +124,10 @@ const makuUsage = `usage: maku <command>
                                   per-stage cost and effect report for ended tasks of a repository
   workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]
                                   simulate a workflow definition over recent ended tasks and estimate cost (stores nothing)
+  workflow show [<name>] --config FILE [--since vX.Y.Z] [MANIFEST...]
+                                  print each setting of your workflows, and whether it is yours or a shipped workflow's,
+                                  offline; --since prints only the shipped settings that changed since the release
+                                  you upgrade from
   routine list [--repo owner/name] [--json]
                                   list upkeep routines configured on repositories you can read
   routine status [<repo>] <name> [--repo owner/name] [--json]
@@ -369,6 +373,10 @@ func (r Maku) run(ctx context.Context, args []string) error {
 		if len(args) > 0 && args[0] == "install" {
 			return r.skill(args)
 		}
+	case "workflow":
+		if len(args) > 0 && args[0] == "show" {
+			return r.workflowShow(args[1:])
+		}
 	case "policy":
 		return r.policy(ctx, args)
 	case "config":
@@ -393,7 +401,7 @@ func (r Maku) run(ctx context.Context, args []string) error {
 		return r.version(args)
 	case "help", "-h", "--help":
 		return r.help(args)
-	case "login", "token", "rooms", "projects", "project", "needs", "status", "why", "changes", "checkout", "resume", "watch", "follow", "unfollow", "comment", "post", "queue", "cancel", "approve", "start", "retry", "answer", "split", "plan", "stages", "workflow", "routine", "teach", "skills", "learning", "fork", "run", "doctor", "mcp":
+	case "login", "token", "rooms", "projects", "project", "needs", "status", "why", "changes", "checkout", "resume", "watch", "follow", "unfollow", "comment", "post", "queue", "cancel", "approve", "start", "retry", "answer", "split", "plan", "stages", "routine", "teach", "skills", "learning", "fork", "run", "doctor", "mcp":
 	default:
 		return fmt.Errorf("unknown command %q\n%s", cmd, everydayUsage())
 	}
@@ -2176,13 +2184,14 @@ func (r Maku) stageTable(sts []stages.StageReport) error {
 
 func (r Maku) workflow(ctx context.Context, c maku.Client, args []string) error {
 	if len(args) == 0 {
-		return errors.New("usage: maku workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]")
+		return errors.New("usage: maku workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json], " +
+			"or maku workflow show [<name>] --config FILE [--since vX.Y.Z] [MANIFEST...]")
 	}
 	switch args[0] {
 	case "dry-run":
 		return r.workflowDryRun(ctx, c, args[1:])
 	default:
-		return fmt.Errorf("workflow: unknown subcommand %q (expected dry-run)", args[0])
+		return fmt.Errorf("workflow: unknown subcommand %q (expected dry-run or show)", args[0])
 	}
 }
 
--- a/internal/app/maku_config.go
+++ b/internal/app/maku_config.go
@@ -225,7 +225,11 @@ func (r Maku) config(ctx context.Context, args []string) error {
 		}
 		// An error means no servable config; its refusals are still printed first.
 		res, assembleErr := resources.Assemble(file, objs)
-		for _, w := range res.Warnings {
+		warnings := res.Warnings
+		if res.Config != nil {
+			warnings = slices.Concat(warnings, res.Config.Warnings) // what the factory logs when it starts
+		}
+		for _, w := range warnings {
 			if _, err := fmt.Fprintf(info, "warning: %s\n", w); err != nil {
 				return err
 			}
--- a/internal/app/maku_policy.go
+++ b/internal/app/maku_policy.go
@@ -50,7 +50,7 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 	}
 	cfg, err := loadServed(*cfgPath, manifests)
 	if err != nil {
-		return err
+		return fmt.Errorf("policy: %w", err)
 	}
 	var rc *config.Repository
 	for _, c := range cfg.Repos() {
@@ -137,8 +137,8 @@ func (m *manifestList) String() string     { return strings.Join(*m, ",") }
 func (m *manifestList) Set(v string) error { *m = append(*m, v); return nil }
 
 // loadServed is the config the factory would serve: the file alone, or the file with the manifests
-// over it, as `maku config validate` assembles them. A refused manifest is an error: the policy
-// would be read against a config the factory does not serve.
+// over it, as `maku config validate` assembles them. A refused manifest is an error: what is read
+// next would come from a config the factory does not serve.
 func loadServed(cfgPath string, manifests []string) (*config.Config, error) {
 	if len(manifests) == 0 {
 		return config.Load(cfgPath)
@@ -149,18 +149,18 @@ func loadServed(cfgPath string, manifests []string) (*config.Config, error) {
 	}
 	objs, err := readManifests(manifests)
 	if err != nil {
-		return nil, fmt.Errorf("policy: %w", err)
+		return nil, err
 	}
 	res, err := resources.Assemble(file, objs)
 	if err != nil {
-		return nil, fmt.Errorf("policy: %w", err)
+		return nil, err
 	}
 	if len(res.Refused) > 0 {
 		var lines []string
 		for _, f := range res.Refused {
 			lines = append(lines, fmt.Sprintf("%s/%s: %s: %s", f.Kind, f.Name, f.Reason, f.Message))
 		}
-		return nil, fmt.Errorf("policy: the factory would refuse:\n%s", strings.Join(lines, "\n"))
+		return nil, fmt.Errorf("the factory would refuse:\n%s", strings.Join(lines, "\n"))
 	}
 	return res.Config, nil
 }
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_workflow.go
@@ -0,0 +1,99 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"errors"
+	"flag"
+	"fmt"
+	"slices"
+	"strings"
+	"text/tabwriter"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/roomview"
+)
+
+// workflowShow is `maku workflow show`: offline, each setting of the workflows with where it comes from, the
+// platform's config or Maku (WS1), or with --since only what changed in the settings that come from Maku (WS2).
+func (r Maku) workflowShow(args []string) error {
+	fs := flag.NewFlagSet("workflow show", flag.ContinueOnError)
+	cfgPath := fs.String("config", "", "the factory's config file")
+	since := fs.String("since", "", "the release you upgrade from, such as v0.67.0: print only what changed in the settings you take from Maku")
+	pos, err := flags(fs, args)
+	if err != nil {
+		return err
+	}
+	if *cfgPath == "" {
+		return errors.New("workflow show: --config is required, the factory's config file")
+	}
+	var name string
+	if len(pos) > 0 && !strings.ContainsAny(pos[0], "./") { // a manifest's path has one of the two
+		name, pos = pos[0], pos[1:]
+	}
+	cfg, err := loadServed(*cfgPath, pos)
+	if err != nil {
+		return fmt.Errorf("workflow show: %w", err)
+	}
+	names := cfg.WorkflowNames()
+	if name != "" {
+		if !slices.Contains(names, name) {
+			return fmt.Errorf("workflow show: no workflow is called %q: %s", name, strings.Join(names, ", "))
+		}
+		names = []string{name}
+	}
+	if *since != "" {
+		return r.workflowChanges(cfg, names, *since)
+	}
+	for _, name := range names {
+		if warning := cfg.ReplacedWarning(name); warning != "" {
+			_, _ = fmt.Fprintln(r.Err, "warning:", warning)
+		}
+	}
+	w := tabwriter.NewWriter(r.Out, 0, 4, 3, ' ', 0) // buffered: Flush returns the write error
+	for i, name := range names {
+		if i > 0 {
+			_, _ = fmt.Fprintln(w)
+		}
+		_, _ = fmt.Fprint(w, name)
+		// As the catalogue says it: a task that no classifier rated is at standard, and a workflow's budget only raises that.
+		if usd := cfg.Tiers[cfg.TaskTier(nil, name, "standard")].TaskUSD; usd > 0 {
+			_, _ = fmt.Fprint(w, ", up to ", roomview.Dollars(usd))
+		}
+		_, _ = fmt.Fprintln(w)
+		for _, s := range cfg.WorkflowSettings(name) {
+			from := "yours"
+			if s.Shipped {
+				from = "shipped"
+			}
+			_, _ = fmt.Fprintf(w, "  %s\t%s%s%s\n", s.Key, s.Value, afterValue(s.Key), from)
+		}
+	}
+	return w.Flush()
+}
+
+// workflowChanges prints what changed since a release in the settings the workflows called names take from Maku.
+func (r Maku) workflowChanges(cfg *config.Config, names []string, since string) error {
+	changes, err := cfg.ShippedChanges(since)
+	if err != nil {
+		return fmt.Errorf("workflow show: %w", err)
+	}
+	changes = slices.DeleteFunc(changes, func(ch config.ShippedChange) bool { return !slices.Contains(names, ch.Workflow) })
+	if len(changes) == 0 {
+		_, err := fmt.Fprintf(r.Out, "Nothing you take from the shipped workflows changed since %s.\n", since)
+		return err
+	}
+	w := tabwriter.NewWriter(r.Out, 0, 4, 3, ' ', 0)
+	for _, ch := range changes {
+		_, _ = fmt.Fprintf(w, "%s\t%s\t%s -> %s%sshipped, changed in %s\n", ch.Workflow, ch.Key, ch.From, ch.To, afterValue(ch.Key), ch.Release)
+	}
+	return w.Flush()
+}
+
+// afterValue ends a value's column, but a description's: a sentence there would push every other line's last column away.
+func afterValue(key string) string {
+	if key == "description" {
+		return "   "
+	}
+	return "\t"
+}
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/app -run 'TestMakuWorkflow|TestALoopsRow|TestMakuPolicy|TestMakuConfig|TestMakuHelp|Usage|Completion' -count=1
```

- [ ] **Step 5: Say it on the pages**

````diff
--- a/website/content/docs/concepts/roles.md
+++ b/website/content/docs/concepts/roles.md
@@ -67,7 +67,8 @@ workflows:
 A custom role binds the `read` capability only: `tests` and `write` stay with the built-in tester and
 implementer. Its brief is a file under the factory's configuration directory, at most 16 KiB. A
 repository narrows which workflows it offers; `maku workflow dry-run <name> --file def.yaml`
-replays a workflow over recent ended tasks and estimates its cost before you ship it.
+replays a workflow over recent ended tasks and estimates its cost before you ship it, and
+`maku workflow show <name>` prints every setting of one.
 
 ## A task's life {#lifecycle}
 
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -21,6 +21,7 @@ otherwise:
 
 | Step | What happens | How to check it |
 |---|---|---|
+| Your files | Check them with the new release's `maku`: whether the factory accepts them, and what changes in the settings you take from the shipped workflows | `maku config validate --config FILE MANIFEST...`, then `maku workflow show --since vX.Y.Z --config FILE MANIFEST...` with the release you run now |
 | CRDs | `helm upgrade` of `agent-factory-crds`. Additive fields only within a minor; an older CRD refuses objects the new factory writes | `kubectl get crd tasks.maku.ogenki.io -o yaml` carries the new field |
 | Broker | The `migrate` init container applies the schema as the owner role before the broker serves; migrations are additive | The broker pod is `Running`; the init container's log lists the applied files |
 | Factory | Reads the CRDs and the broker's new routes; an older broker refuses only the new posts, logged, never the task. Upgrade both together, the broker first: until it is upgraded, a room misses the facts the new factory writes, such as who merged its pull request | `maku_factory_build_info{version}` |
@@ -173,7 +174,8 @@ kubectl get tasks.maku.ogenki.io -A -o json |
 
 An entry named `quick`, `standard` or `careful` that writes only some keys now takes the others from the
 shipped workflow. Before, one key replaced the whole workflow: `careful` with only `models` lost its plan,
-its split, its code search and its judge, with no warning.
+its split, its code search and its judge, with no warning. Before you upgrade, the new release's
+`maku workflow show --since v0.67.0 --config FILE MANIFEST...` prints what each such entry gets back.
 
 - **Such an entry gets the rest back.** `careful` with only `models` plans, searches and is judged again,
   and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
@@ -183,8 +185,8 @@ its split, its code search and its judge, with no warning.
   `models` and `stallSteps`. The workflow gets its stages back.
 - **`loops.default.stallSteps` now counts for every workflow that stops a run that commits nothing.** One
   written as `stages` stopped at 80 steps before, whatever the row said.
-- **Any other row for a shipped workflow still replaces it**, and the factory now warns at load, with what is
-  lost. Write the change in `workflows.<name>.overrides` and remove the row: it will be refused together
+- **Any other row for a shipped workflow still replaces it.** `maku config validate`, `maku workflow show` and the
+  factory's log now say what it loses. Write the change in `workflows.<name>.overrides` and remove the row: it will be refused together
   with `templates`.
 
 See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -126,6 +126,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `version` | Prints maku's build version |
 | `stages [--repository owner/name] [--class c] [--by class\|model] [--last N] [--json]` | Prints the per-class, per-stage cost and effect report for the newest ended tasks of the repository (`--repository` defaults to your checkout's `origin`; `--last` defaults to and caps at 500), including `typical` (median) and `p90` merged cost once a class has at least 30 merged tasks. `--by model` prints the same tasks by model instead: each task under its implementer's model with its tasks, merges, USD and USD per merged task, and each stage under the model of the role that ran it (a run's served model, else a `model:` label or `evaluation.treatmentModel`, else the tier's alias). `--json` prints the broker's response verbatim, `models` included. The first lines give merged tasks by merge path (`auto`, `approved`, `human`, `by_hand`, `bypass`, `agent`, `unrecorded` for tasks merged before the path was recorded) and the unmerged share of spend; `--json` carries them as `mergesByPath`, `usd` and `unmergedUSD` |
 | `workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]` | Simulates a workflow definition (or an unstored local YAML file validated and compiled by the factory) over the newest ended tasks (default 20), printing what stages each task ran vs would have run and estimating cost from shared stages' recorded spend plus class medians (with at least 5 recorded runs in the class; `?` and left out of the total otherwise). `--json` prints the broker's response verbatim |
+| `workflow show [<name>] --config FILE [--since vX.Y.Z] [MANIFEST...]` | Prints each setting of your workflows, or of the one you name: its value, then `yours`, or `shipped` when it comes from Maku. Offline, over the factory's config file and your `Factory` and other objects, as `config validate` reads them. `--since`, with the release you upgrade from, prints only the shipped settings that changed since: the old value, the new one and the release that changed it ([Change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}})) |
 | `policy list --repository owner/name [--since DATE]` | Lists each policy of the repository first (mode, `CHECKED BY`: the [correctness signal]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}}) or `nothing`, progress in agreed decisions or quiet merges, wrong calls), then the recent per-policy decisions through the broker: pull request, outcome, policy, measured files and lines, and when decided. `--output json` returns the factory's structured records, with `policies` beside `decisions` |
 | `policy explain owner/name#PR` | Explains one pull request's decision timeline: head, matched policy, outcome, whether each policy holds, what checked the meaning (and how to add a signal when nothing does), every stage and its measured detail. `--output json` returns the same timeline, with each policy's sentence under `meanings` |
 | `policy explain owner/name POLICY` | Prints what the policy merges in that repository and what checks its meaning (the sentence of its page under **Repositories**), its progress, and each blocker of its promotion with the next step. For a policy the repository's own file holds, it also says what promotion opens, why a demoted policy runs in shadow, the state of the factory's promotion pull request with its link, and, while none is open, the `maku policy promote` command. A policy whose agreed decisions meet an approved exception's minimum reads as eligible under it, and its command names the exception; while the broker holds a promotion request or its open pull request, no command is offered |
@@ -144,7 +145,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `routine history [<repo>] <name> [--repo owner/name] [--json]` | Shows recent routine task runs (`TASK`, `PHASE`, `OUTCOME`, `PR`, `ROOM`, `PROMPT SHA`, `COST`, `CREATED`) and recent skip diagnostics. In every `routine` command the repository defaults to your checkout's `origin` |
 | `config migrate --from FILE [--out DIR] [--residual FILE [--force]] [--namespace NS]` | Converts a factory config file's `repositories[]` and legacy `schedules[]` into the binding shape: the Factory, each Repository with its `merge`, `mergePolicies`, and `routines` bindings, one `MergePolicy` per class, and one `Routine` CR (`routine-<name>.yaml`) per schedule. `config migrate export` and `config migrate check` are the new home of `policy export` and `policy check`; the old names remain aliases and print the new one. `--manifests`, which converted per-repository `MergePolicy` objects, is removed and refused. It assembles both and writes nothing, the residual included, unless every resolved class, routine, and merge setting is unchanged, printing a `changed:` line for each difference. The residual never replaces the `--from` file, nor an existing file without `--force` |
 | `config export --routines [--repository owner/name] [--namespace NS] [--kubeconfig FILE] [--context NAME] [--file PATH]` | Exports UI-managed routine bindings from ConfigMap `agent-factory-routine-bindings` (or a local ConfigMap YAML/JSON via `--file`) as GitOps `Repository.spec.routines[]` manifests |
-| `config validate --config FILE [--base-ref REF \| --base-config FILE --base FILE...] [--expect-unchanged] [--resolved] [--allow-refused-bindings] MANIFEST...` | Checks manifests the way the factory would. A binding that does not resolve drops its class without refusing its `Repository`, so it is one `binding: Repository/<name> <policy>: <reason>: <message>` line and a failure; `--allow-refused-bindings` prints it as a warning instead. A base, either `--base-ref` (the config file and each manifest as committed at that git ref, such as `origin/main`) or `--base-config` with `--base`, prints each policy whose definition or consumers changed, with each consumer's change, live ones first and a live relaxation marked `LIVE`. `--expect-unchanged` fails when a resolved class differs from the base's. `--resolved` prints every repository's resolved classes as JSON, alone on stdout, with every other line on stderr. A binding over a guardrail is one `guardrail:` line and a failure. A `MergePolicy` in the removed per-repository shape is refused: `the per-repository MergePolicy was removed in this release: maku config migrate --manifests (from the previous release)` |
+| `config validate --config FILE [--base-ref REF \| --base-config FILE --base FILE...] [--expect-unchanged] [--resolved] [--allow-refused-bindings] MANIFEST...` | Checks manifests the way the factory would. A binding that does not resolve drops its class without refusing its `Repository`, so it is one `binding: Repository/<name> <policy>: <reason>: <message>` line and a failure; `--allow-refused-bindings` prints it as a warning instead. A base, either `--base-ref` (the config file and each manifest as committed at that git ref, such as `origin/main`) or `--base-config` with `--base`, prints each policy whose definition or consumers changed, with each consumer's change, live ones first and a live relaxation marked `LIVE`. `--expect-unchanged` fails when a resolved class differs from the base's. Each `warning:` line is one the factory would log when it starts, such as a `loops` row that replaces a shipped workflow. `--resolved` prints every repository's resolved classes as JSON, alone on stdout, with every other line on stderr. A binding over a guardrail is one `guardrail:` line and a failure. A `MergePolicy` in the removed per-repository shape is refused: `the per-repository MergePolicy was removed in this release: maku config migrate --manifests (from the previous release)` |
 | `skill install [--dir .agents/skills]` | Writes the `maku-handoff` skill into a directory of your choice, for a coding agent `setup` does not know. Needs no config or login. It leaves a `factory-handoff` skill from an older maku in place; `maku setup <client>` removes that one |
 | `mcp [--advanced]` | Relays a coding agent's MCP messages to the broker on stdio, for an agent that cannot connect to it itself; `--advanced` also lists the tools that work on this machine ([below](#the-mcp-server)) |
 | `fork <room> --at SEQ [--role R] [--pr URL] [--egress pypi,npm] [--note TEXT] [--approvals attended\|unattended]` | A room of your own from events 1 to `SEQ`, with an optional run. `--role`: `implementer`, `reviewer` or `triager`; `--pr`: the reviewer's pull request; `--egress`: extra egress allow-lists (`pypi`, `npm`, `golang`, `crates`, `maven`, `node`); `--note`: why you fork, under 1 KiB once labelled as machine-sent (about 900 bytes); `--approvals`: `attended` by default, so the fork asks before risky actions even when the source is an unattended factory room, `unattended` keeps an unattended source's policy (an attended source stays attended). Prints the new room's URL |
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -322,6 +322,22 @@ workflows:
 To add or remove a stage, write `stages`. `overrides` is refused beside `stages`, for a stage the workflow
 does not have, and in a workflow of your own.
 
+`maku workflow show` prints every setting of a workflow, and whether it is yours or comes from Maku:
+
+```console
+$ maku workflow show careful --config factory.yaml resources/*.yaml
+careful, up to $13.60
+  description                Planned first, judged before review. For wide or unclear tasks.   shipped
+  budget                     frontier                                shipped
+  models.scoper              gemini-standard                         yours
+  effort.scoper              low                                     yours
+  stages                     scoper, tester, implementer, reviewer   shipped
+  ...
+```
+
+Before an upgrade, run it from the new release with `--since` and the release you run now: it prints only
+the shipped settings that change, with the old value and the new one.
+
 ## Loops
 
 Each entry under `loops` configures a workflow's stage switches, loop policy, split budget,
@@ -336,7 +352,7 @@ A row can still change them:
 |---|---|
 | `loops.<workflow>` or `loops.default` with only `models` | Changes the models, nothing else |
 | `loops.default` with `stallSteps`, alone or beside `models` | Also sets after how many steps a run that commits nothing ends, in every workflow that has the stall rule, the ones written as `stages` included |
-| Any other row, the workflow's own or `default`'s | Replaces the workflow with the older form, which reads the row. The factory warns at load, and names what is lost |
+| Any other row, the workflow's own or `default`'s | Replaces the workflow with the older form, which reads the row. `maku config validate`, `maku workflow show` and the factory's log name what is lost |
 
 In place of a row of the last kind, write `workflows.<name>.overrides` ([above](#change-a-shipped-workflow)):
 the row will be refused together with `templates`.
--- a/website/content/docs/use/interfaces/cli.md
+++ b/website/content/docs/use/interfaces/cli.md
@@ -118,7 +118,7 @@ agent may say when Maku cannot answer is in
 ```bash
 maku help                 # the everyday commands
 maku help <command>       # one command
-maku help admin           # the platform team's: stages, routine, repo, policy, install, db, preflight
+maku help admin           # the platform team's: stages, workflow, routine, repo, policy, install, db, preflight
 source <(maku completion bash)   # or zsh, fish
 ```
 
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/app website/content/docs
git commit -m "feat(cli): show each setting of a workflow, and what an upgrade changes"
```

## Task 6: A task records the version of its workflow

Decision WS13, first half. The version is the short hash of the settings, taken when the task takes its workflow, and again when it steps up.

**Files:**
- Modify: `internal/factory/config/resolvedhash.go`, `api/factory/v1alpha1/task_types.go`
- Modify: `internal/factory/reconciler/reconciler.go`, `profile.go` and `stepup.go`
- Modify: `website/content/docs/reference/task-crd.md`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`
- Test: `internal/factory/config/resolvedhash_test.go`, and in `internal/factory/reconciler`: `pin_test.go`, `profile_test.go`, `profile_resolve_test.go`, `stepup_test.go`

**Interfaces:**
- Consumes: `(*Config).WorkflowSettings` (task 4), `ShortHash(h string) string`
- Produces:
  - `(*Config).WorkflowHash(name string) string`: 12 hex digits, empty for an unknown name
  - `ProfileStatus.Hash string`, `status.profile.hash` on a `Task`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/config/resolvedhash_test.go
+++ b/internal/factory/config/resolvedhash_test.go
@@ -3,6 +3,7 @@
 package config
 
 import (
+	"os"
 	"regexp"
 	"testing"
 )
@@ -34,3 +35,46 @@ func TestResolvedHash(t *testing.T) {
 		t.Fatal("a short input is its own short hash")
 	}
 }
+
+// WS13: two files that run the same workflow give the same hash, and each setting that changes gives another.
+func TestWorkflowHash(t *testing.T) {
+	long, err := os.ReadFile("testdata/platform-workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	const short = `workflows:
+  standard: {models: {reviewer: gemini-standard}, effort: {reviewer: medium}}
+  careful: {models: {scoper: gemini-standard, reviewer: gemini-standard}, effort: {scoper: low, reviewer: medium}}
+`
+	whole, tuned := mustParse(t, metered+string(long)), mustParse(t, metered+short)
+	for _, name := range []string{WorkflowStandard, WorkflowCareful} {
+		if a, b := whole.WorkflowHash(name), tuned.WorkflowHash(name); a != b || !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(a) {
+			t.Errorf("%s: %q written whole, %q written short", name, a, b)
+		}
+	}
+
+	was := mustParse(t, metered).WorkflowHash(WorkflowCareful)
+	for name, tc := range map[string]struct {
+		file string
+		same bool
+	}{
+		"a description":        {"workflows: {careful: {description: Ours.}}", true},
+		"what it already runs": {"workflows: {careful: {budget: frontier, overrides: {implementer: {judge: evidence}}}}\nloops: {default: {stallSteps: 80}}", true},
+		"another workflow":     {"workflows: {quick: {budget: light, stepUp: none}}", true},
+		"a model":              {"workflows: {careful: {models: {scoper: gemini-standard}}}", false},
+		"an effort":            {"workflows: {careful: {effort: {scoper: low}}}", false},
+		"a stage's setting":    {"workflows: {careful: {overrides: {implementer: {judge: none}}}}", false},
+		"a budget":             {"workflows: {careful: {budget: standard}}", false},
+		"the stall steps":      {"loops: {default: {stallSteps: 90}}", false},
+		"a row's model":        {"loops: {careful: {models: {reviewer: {standard: gemini-standard}}}}", false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := mustParse(t, metered+tc.file+"\n").WorkflowHash(WorkflowCareful); (got == was) != tc.same {
+				t.Fatalf("it was %s, it is %s", was, got)
+			}
+		})
+	}
+	if got := tuned.WorkflowHash("nope"); got != "" {
+		t.Errorf("an unknown workflow has a hash: %s", got)
+	}
+}
--- a/internal/factory/reconciler/pin_test.go
+++ b/internal/factory/reconciler/pin_test.go
@@ -50,7 +50,7 @@ func TestPinHonouredInObserveAndApply(t *testing.T) {
 		t.Run(mode, func(t *testing.T) {
 			g := pinRig(t, resolveCfg(mode, 0), issueTask("3buqdlot", 7, "fix it"), "Smana", "workflow:review-search")
 			tk := g.reconcile(t, "3buqdlot", 1)
-			want := v1alpha1.ProfileStatus{Name: "review-search", Source: "label", Cohort: triage.CohortLabeled, Harness: "openhands", HarnessSource: "default", Checks: true,
+			want := v1alpha1.ProfileStatus{Name: "review-search", Hash: g.r.Cfg.Current().WorkflowHash("review-search"), Source: "label", Cohort: triage.CohortLabeled, Harness: "openhands", HarnessSource: "default", Checks: true,
 				Requested: "review-search"}
 			if p := tk.Status.Profile; p == nil || !reflect.DeepEqual(*p, want) {
 				t.Fatalf("%+v, want %+v", p, want)
--- a/internal/factory/reconciler/profile_resolve_test.go
+++ b/internal/factory/reconciler/profile_resolve_test.go
@@ -107,6 +107,9 @@ func TestResolutionTable(t *testing.T) {
 				p.Recommended != c.want.recommended || p.TestFirst != c.want.testFirst || !p.Checks {
 				t.Fatalf("profile %+v, want %+v", p, c.want)
 			}
+			if want := g.r.Cfg.Current().WorkflowHash(c.want.name); p.Hash != want {
+				t.Fatalf("hash %q, want %q", p.Hash, want)
+			}
 			if c.want.recommended != "" && p.Why != "because" {
 				t.Fatalf("why %q", p.Why)
 			}
@@ -208,8 +211,11 @@ func TestResolutionReplaysOnce(t *testing.T) {
 	if n := countProfile(g.metrics.recorded); n != 0 {
 		t.Fatalf("counted before the write: %v", g.metrics.recorded)
 	}
+	hash, w := cf.WorkflowHash("review-search"), cf.HarnessProfiles["review-search"]
+	w.Effort = map[string]config.Effort{"reviewer": "low"} // the workflow changes before the replay: the task took the old one
+	cf.HarnessProfiles["review-search"] = w
 	tk := g.reconcile(t, "3buqdlot", 1)
-	if p := tk.Status.Profile; p == nil || p.Name != "review-search" || !p.Resolved || tk.Status.Phase != v1alpha1.PhaseQueued ||
+	if p := tk.Status.Profile; p == nil || p.Name != "review-search" || p.Hash != hash || !p.Resolved || tk.Status.Phase != v1alpha1.PhaseQueued ||
 		tk.Status.Scope == nil || tk.Status.Scope.State != "ready" || tk.Spec.ScopeMode != string(config.ScopeScoper) {
 		t.Fatalf("%s %q %+v %+v", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs, p)
 	}
--- a/internal/factory/reconciler/profile_test.go
+++ b/internal/factory/reconciler/profile_test.go
@@ -103,6 +103,7 @@ func TestTriageFreezesTheFloor(t *testing.T) {
 			cf.Evaluation.ControlPercent = c.percent
 			g := profileRig(t, cf, issueTask("3buqdlot", 7, "fix it"), c.label)
 			tk := g.reconcile(t, "3buqdlot", 1)
+			c.want.Hash = cf.WorkflowHash("review-floor") // WS13
 			if tk.Status.Profile == nil || !reflect.DeepEqual(*tk.Status.Profile, c.want) {
 				t.Fatalf("%+v", tk.Status.Profile)
 			}
--- a/internal/factory/reconciler/stepup_test.go
+++ b/internal/factory/reconciler/stepup_test.go
@@ -167,6 +167,9 @@ func TestStepTable(t *testing.T) {
 				return
 			}
 			wantStepped(t, got, want[0], want[1])
+			if h := g.r.Cfg.Current().WorkflowHash(want[0]); got.Status.Profile.Hash != h {
+				t.Fatalf("hash %q, want %q", got.Status.Profile.Hash, h)
+			}
 			if tier := map[string]string{"review-frontier": "frontier", "review-search": "standard"}[want[0]]; got.Spec.Budget.Tier != tier {
 				t.Fatalf("tier %s", got.Spec.Budget.Tier)
 			}
@@ -1035,8 +1038,8 @@ func TestTheDeeperRetryRunsTheWorkflowOffered(t *testing.T) {
 	if err := g.r.stepUpBy(t.Context(), cf, tk, "smana", 77); err != nil {
 		t.Fatal(err)
 	}
-	if tk.Status.Profile.Name != "review-search" {
-		t.Fatalf("it runs %s", tk.Status.Profile.Name)
+	if p := tk.Status.Profile; p.Name != "review-search" || p.Hash != cf.WorkflowHash("review-search") {
+		t.Fatalf("it runs %s, hash %q", p.Name, p.Hash)
 	}
 }
 
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config ./internal/factory/reconciler -run 'TestWorkflowHash|TestPinHonoured|TestTriageFreezes|TestResolution|TestStepTable|TestTheDeeperRetry' -count=1
```

Expected: both builds fail, with `whole.WorkflowHash undefined (type *Config has no field or method WorkflowHash)` and `g.r.Cfg.Current().WorkflowHash undefined`.

- [ ] **Step 3: Write the hash, and put it on the task**

The decision that a replay restores carries the hash too: a config that changed between the two writes must not change what the task says it took.

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -512,6 +512,10 @@ type Budget struct {
 type ProfileStatus struct {
 	// +kubebuilder:validation:MaxLength=63
 	Name string `json:"name"`
+	// Hash is the workflow's version when the task took it: the short hash of its settings (WS13).
+	// +kubebuilder:validation:MaxLength=12
+	// +optional
+	Hash string `json:"hash,omitempty"`
 	// Source is where the workflow came from (WF3, WF4): a maintainer's label, the task's source
 	// (schedule, revert, oracle), the repository's default, an arm of the measurement (control,
 	// treatment), the scoper or an escalation. floor is a task triaged before the workflow left
--- a/internal/factory/config/resolvedhash.go
+++ b/internal/factory/config/resolvedhash.go
@@ -6,6 +6,7 @@ import (
 	"crypto/sha256"
 	"encoding/hex"
 	"encoding/json"
+	"strings"
 )
 
 // ResolvedHash is what an approval grant binds to (B13, Q9): the sha256 of the canonical JSON of
@@ -26,6 +27,24 @@ func ResolvedHash(variants ...Class) string {
 	return hex.EncodeToString(sum[:])
 }
 
+// WorkflowHash is the version of workflow name a task records (WS13): the short hash of its settings, the same
+// whether the platform wrote the workflow whole or a few of its keys. A description runs nothing, and a switch that is
+// off is left out: a release that adds one changes no hash. "" for a name that is no workflow.
+func (c *Config) WorkflowHash(name string) string {
+	settings := c.WorkflowSettings(name)
+	if settings == nil {
+		return ""
+	}
+	var b strings.Builder
+	for _, s := range settings {
+		if s.Key != "description" && s.Value != "none" && s.Value != "false" {
+			b.WriteString(s.Key + "=" + s.Value + "\n")
+		}
+	}
+	sum := sha256.Sum256([]byte(b.String()))
+	return ShortHash(hex.EncodeToString(sum[:]))
+}
+
 // ShortHash is a hash's first 12 hex digits, as the decision record prints it (resolved=).
 func ShortHash(h string) string {
 	if len(h) < 12 {
--- a/internal/factory/reconciler/profile.go
+++ b/internal/factory/reconciler/profile.go
@@ -45,7 +45,7 @@ func (r *Reconciler) resolveProfile(ctx context.Context, cfg *config.Config, t *
 			break
 		}
 		v, _ := cfg.Workflow(name)
-		d := profileDecision{Name: name, Source: "scoper", Checks: q.Checks || v.EffectiveChecks(), TestFirst: q.TestFirst || cfg.TestFirstIn(r.repo(cfg, t), name),
+		d := profileDecision{Name: name, Hash: cfg.WorkflowHash(name), Source: "scoper", Checks: q.Checks || v.EffectiveChecks(), TestFirst: q.TestFirst || cfg.TestFirstIn(r.repo(cfg, t), name),
 			Recommended: q.Recommended, Why: q.Why, Offered: offered}
 		if err := r.applyProfile(ctx, cfg, t, d); err != nil {
 			return err
@@ -110,10 +110,11 @@ func (r *Reconciler) recommendedLabel(cfg *config.Config, t *v1alpha1.Task) stri
 
 // profileDecision is what applyProfile persists beside the spec it applies, under
 // AnnotationProfileDecision, so a replay can restore the status half of the decision without
-// reading a config that may have changed since: the frozen booleans, the scoper's recommendation
+// reading a config that may have changed since: the workflow's hash, the frozen booleans, the scoper's recommendation
 // and whether the class offered a choice, which the recommendation count hangs on.
 type profileDecision struct {
 	Name        string                 `json:"name"`
+	Hash        string                 `json:"hash,omitempty"`
 	Source      string                 `json:"source"`
 	Reason      string                 `json:"reason,omitempty"`
 	Checks      bool                   `json:"checks,omitempty"`
@@ -125,7 +126,7 @@ type profileDecision struct {
 }
 
 func (d profileDecision) restore(p *v1alpha1.ProfileStatus) {
-	p.Name, p.Source, p.Reason, p.Checks, p.TestFirst = d.Name, d.Source, d.Reason, d.Checks, d.TestFirst
+	p.Name, p.Hash, p.Source, p.Reason, p.Checks, p.TestFirst = d.Name, d.Hash, d.Source, d.Reason, d.Checks, d.TestFirst
 	p.Recommended, p.Why = d.Recommended, d.Why
 	if d.StepUp != nil {
 		s := *d.StepUp
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -1508,7 +1508,7 @@ func (r *Reconciler) floorProfile(cfg *config.Config, t *v1alpha1.Task, d triage
 		// The measurement's one variable (Gemini plan A8): the model of treatmentRoles, frozen here.
 		model, modelRoles, modelSource = e.TreatmentModel, slices.Clone(e.ModelRoles()), v1alpha1.ModelSourceTreatment
 	}
-	return &v1alpha1.ProfileStatus{Name: name, Source: source, Cohort: cohort,
+	return &v1alpha1.ProfileStatus{Name: name, Hash: cfg.WorkflowHash(name), Source: source, Cohort: cohort,
 		Harness: harness, HarnessSource: harnessSource, Model: model, ModelRoles: modelRoles, ModelSource: modelSource,
 		Checks: p.EffectiveChecks(), TestFirst: cfg.TestFirstIn(r.repo(cfg, t), name), Requested: d.Pin.Name, Refused: d.Pin.Refused,
 		Screenshots: screenshotsOf(r.repo(cfg, t))}
--- a/internal/factory/reconciler/stepup.go
+++ b/internal/factory/reconciler/stepup.go
@@ -192,7 +192,7 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 		Mode:            "auto",
 		CeilingMicroUSD: ceiling,
 	}
-	d := profileDecision{Name: target, Source: "escalation", Reason: g, Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
+	d := profileDecision{Name: target, Hash: cfg.WorkflowHash(target), Source: "escalation", Reason: g, Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
 		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
 	// The spec is written before any status change, so a refused write replays the whole step.
 	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
@@ -229,7 +229,7 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 		By:              by,
 		CeilingMicroUSD: ceiling,
 	}
-	d := profileDecision{Name: target, Source: "escalation", Reason: "manual", Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
+	d := profileDecision{Name: target, Hash: cfg.WorkflowHash(target), Source: "escalation", Reason: "manual", Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
 		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
 	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
 		return err
````

```bash
task crd:gen
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/config ./api/factory/v1alpha1 -count=1
go test ./internal/factory/reconciler -run 'Pin|Profile|Resol|Step|Triage|Deeper|Treatment|Control|Frozen' -count=1
```

- [ ] **Step 5: Say it in the reference**

````diff
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -71,7 +71,7 @@ stop) can follow almost any phase.
 | `status.reviewRounds`, `status.fixRuns`, `status.retries`, `status.resumes` | Counters behind `maxReviewRounds`, `merge.fixRuns`, `/factory retry` and `resume.maxPerTask`. `status.fixRunsBeforeStep` is `fixRuns` at the escalation step: the cap counts from it. `status.retriedBy` is the maintainer whose retry sent the task back: its later runs are charged to them |
 | `status.modelHolds`, `status.modelHoldUntil` | A reviewer the model provider refused is held, not ended: the task waits in `Queued` until `modelHoldUntil`, and escalates past the bound |
 | `status.plan` | A plan-first task's plan gate: `state` (`skipped` after `/factory plan skip`, by `skippedBy`), `revisions`, `parked`, `revisionNote` |
-| `status.profile` | The workflow frozen at triage (its stages, harness and model) and the evaluation cohort |
+| `status.profile` | The workflow frozen at triage (its stages, harness and model) and the evaluation cohort. `hash` is the workflow's version when the task took it: it changes with each of the workflow's settings, never with its description |
 | `status.statusComment` | The issue's one live status comment, edited in place as the task moves |
 | `status.monitor`, `status.published` | The post-merge monitor's readings and verdict; the issue an `investigate` task's proposal was filed as |
 | `status.inputTrust` | What the runs read, by source kind and author trust (never content), while hardening is `audit` or `enforce` |
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config internal/factory/reconciler api/factory config/crd charts/agent-factory-crds website/content/docs
git commit -m "feat(factory): record the version of the workflow a task runs"
```

## Task 7: Each run records its tokens by kind

Decision WS13, second half. The meter reads four counters today: input, cache reads, cache writes and output. It hands them to the reconciler the way it hands the cost and the models that served the run.

**Files:**
- Modify: `internal/factory/meter/meter.go`, `internal/factory/reconciler/reconciler.go`, `api/factory/v1alpha1/task_types.go`
- Modify: `website/content/docs/reference/task-crd.md`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`
- Test: `internal/factory/meter/provenance_test.go`, `internal/factory/reconciler/provenance_test.go`

**Interfaces:**
- Consumes: `meter.Usage`, `meter.ModelUsage{Input, CacheRead, CacheWrite, Output int64}`, `inputExcludesCache(input, read, write int64) bool`, `(*Reconciler).price(ctx context.Context, t *v1alpha1.Task)`
- Produces:
  - `meter.Cost.Kinds ModelUsage`, read through `(*Costs).Get(id string) (Cost, bool)`
  - `type TokenKinds struct { Input, CacheRead, CacheWrite, Output int64 }`
  - `RunRecord.TokensByKind TokenKinds`, `status.runs[].tokensByKind` on a `Task`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/meter/provenance_test.go
+++ b/internal/factory/meter/provenance_test.go
@@ -38,3 +38,39 @@ func TestServedModelsAreTheReadingsModelLabels(t *testing.T) {
 		})
 	}
 }
+
+// WS13: beside its cost, a run's tokens by kind over every model that served it. Input holds the cached tokens and the
+// cache writes, whichever way the gateway counts them, and a counter that restarts takes nothing away.
+func TestTheCostCarriesTheTokensByKind(t *testing.T) {
+	st := &store{patches: map[string]map[string]string{}, runs: []runs.Run{standardRun("aaaaaaaa")}}
+	src := typed{}
+	var revoked []revocation
+	var fell []string
+	m := usdMeter(st, src, &revoked, &fell)
+	with(m, func(c *config.Config) { c.Meter.Prices = served })
+	m.Costs = &Costs{}
+	for _, tick := range []struct {
+		name string
+		u    Usage
+		want ModelUsage
+	}{
+		{"untyped", Usage{Tokens: 11}, ModelUsage{}},
+		{"two models, one that leaves the cache out of its input", byModel(map[string]ModelUsage{
+			"glm-5.3":         {Input: 100_000, CacheRead: 90_000, Output: 1_000},
+			"claude-opus-5-5": {Input: 18, CacheRead: 2_000, CacheWrite: 1_000, Output: 500},
+		}), ModelUsage{Input: 103_018, CacheRead: 92_000, CacheWrite: 1_000, Output: 1_500}},
+		{"the gateway restarts", byModel(map[string]ModelUsage{"glm-5.3": {Input: 10_000, CacheRead: 9_000, Output: 100}}),
+			ModelUsage{Input: 103_018, CacheRead: 92_000, CacheWrite: 1_000, Output: 1_500}},
+		{"and counts on, with a model that has no price", byModel(map[string]ModelUsage{
+			"glm-5.3": {Input: 30_000, CacheRead: 19_000, Output: 300}, "mystery-1": {Input: 1_000, Output: 50},
+		}), ModelUsage{Input: 124_018, CacheRead: 102_000, CacheWrite: 1_000, Output: 1_750}},
+	} {
+		src["aaaaaaaa"] = tick.u
+		if err := m.Tick(t.Context()); err != nil {
+			t.Fatal(err)
+		}
+		if got, _ := m.Costs.Get("aaaaaaaa"); got.Kinds != tick.want {
+			t.Errorf("%s: %+v, want %+v", tick.name, got.Kinds, tick.want)
+		}
+	}
+}
--- a/internal/factory/reconciler/provenance_test.go
+++ b/internal/factory/reconciler/provenance_test.go
@@ -3,6 +3,7 @@
 package reconciler
 
 import (
+	"encoding/json"
 	"slices"
 	"strings"
 	"testing"
@@ -42,6 +43,37 @@ func TestARunRecordsWhatItRanOn(t *testing.T) {
 	}
 }
 
+// WS13: a run's record keeps its tokens by kind, each at the most the meter read, and has none until it read one.
+func TestARunRecordsItsTokensByKind(t *testing.T) {
+	g := newRig(t, issueTask("3buqdlot", 7, "x"))
+	g.reconcile(t, "3buqdlot", 3)
+	costs := fakeCosts{}
+	g.r.Costs = costs
+	for _, tick := range []struct {
+		name string
+		read meter.ModelUsage
+		want v1alpha1.TokenKinds
+	}{
+		{"an untyped reading", meter.ModelUsage{}, v1alpha1.TokenKinds{}},
+		{"a typed one", meter.ModelUsage{Input: 100, CacheRead: 80, CacheWrite: 5, Output: 7}, v1alpha1.TokenKinds{Input: 100, CacheRead: 80, CacheWrite: 5, Output: 7}},
+		{"a tick that did not see the run", meter.ModelUsage{}, v1alpha1.TokenKinds{Input: 100, CacheRead: 80, CacheWrite: 5, Output: 7}},
+		{"a new factory, after the gateway restarted", meter.ModelUsage{Input: 40, Output: 9}, v1alpha1.TokenKinds{Input: 100, CacheRead: 80, CacheWrite: 5, Output: 9}},
+	} {
+		costs[rid(0)] = meter.Cost{MicroUSD: 10, Kinds: tick.read}
+		rec := g.reconcile(t, "3buqdlot", 1).Status.Runs[0]
+		if rec.TokensByKind != tick.want {
+			t.Errorf("%s: %+v, want %+v", tick.name, rec.TokensByKind, tick.want)
+		}
+		raw, err := json.Marshal(rec)
+		if err != nil {
+			t.Fatal(err)
+		}
+		if has := strings.Contains(string(raw), "tokensByKind"); has == (tick.want == v1alpha1.TokenKinds{}) {
+			t.Errorf("%s: %s", tick.name, raw)
+		}
+	}
+}
+
 // An unpriced typed run still carries the models that served it.
 func TestAnUnpricedRunStillRecordsWhatServedIt(t *testing.T) {
 	g := newRig(t, issueTask("3buqdlot", 7, "x"))
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/meter ./internal/factory/reconciler -run TokensByKind -count=1
```

Expected: both builds fail, with `got.Kinds undefined (type Cost has no field or method Kinds)` and `undefined: v1alpha1.TokenKinds`.

- [ ] **Step 3: Carry the four counters**

`input` always holds the cached tokens on the record, also when a gateway leaves them out of its own count. Each counter only grows, as the total does: a gateway that restarts starts its counters again.

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -1148,6 +1148,9 @@ type RunRecord struct {
 	Verdict string `json:"verdict,omitempty"`
 	// +optional
 	Tokens int64 `json:"tokens,omitempty"`
+	// TokensByKind splits tokens by what each is priced at (WS13); absent when the gateway's series names no kind.
+	// +optional
+	TokensByKind TokenKinds `json:"tokensByKind,omitzero"`
 	// The run's cost in micro-dollars, cache reads at their own rate, as the meter priced it.
 	// +optional
 	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
@@ -1211,6 +1214,19 @@ type RunRecord struct {
 	Timings *RunTimings `json:"timings,omitempty"`
 }
 
+// TokenKinds is a run's tokens by kind. Input is all of the input: the tokens read from the cache and written to it
+// are part of it, and are counted again on their own.
+type TokenKinds struct {
+	// +optional
+	Input int64 `json:"input,omitempty"`
+	// +optional
+	CacheRead int64 `json:"cacheRead,omitempty"`
+	// +optional
+	CacheWrite int64 `json:"cacheWrite,omitempty"`
+	// +optional
+	Output int64 `json:"output,omitempty"`
+}
+
 // RunTimings is a run's phase durations in whole seconds, harness check run count, and step count.
 type RunTimings struct {
 	// +kubebuilder:validation:Minimum=0
--- a/internal/factory/meter/meter.go
+++ b/internal/factory/meter/meter.go
@@ -132,6 +132,8 @@ type Cost struct {
 	// Served is the models that served the run's typed reading, by gen_ai_request_model, sorted
 	// (R10); nil when the query does not group by model.
 	Served []string
+	// Kinds is the run's tokens by kind (WS13), zero until a typed reading.
+	Kinds ModelUsage
 }
 
 // costsRetain is how long a run's last priced cost stays readable after the tick that dropped it:
@@ -383,6 +385,7 @@ type reading struct {
 	usd      int64
 	usdKnown bool
 	models   map[string]mono // the USD by served model: usd is their sum plus the account's base
+	kinds    [4]mono         // the tokens by kind: input, cache read, cache write, output
 	// prices is what each served model was last priced at while the run was live (#1176): pricesFor.
 	prices map[string]config.Price
 }
@@ -520,6 +523,27 @@ func (m *Meter) spend(id string, raw map[string]int64) int64 {
 	return sum
 }
 
+// kinds is a run's monotonic tokens by kind over the models that served it, each kind growing on its own as total
+// does. Input holds the cache reads and writes, also when the gateway leaves them out (inputExcludesCache).
+func (m *Meter) kinds(id string, u Usage) ModelUsage {
+	var raw [4]int64
+	for _, mu := range u.byModel() {
+		if inputExcludesCache(mu.Input, mu.CacheRead, mu.CacheWrite) {
+			mu.Input += mu.CacheRead + mu.CacheWrite
+		}
+		for i, n := range []int64{mu.Input, mu.CacheRead, mu.CacheWrite, mu.Output} {
+			raw[i] += n
+		}
+	}
+	e := m.last[id]
+	for i, n := range raw {
+		e.kinds[i].total += max(0, n-e.kinds[i].raw)
+		e.kinds[i].raw = n
+	}
+	m.last[id] = e
+	return ModelUsage{Input: e.kinds[0].total, CacheRead: e.kinds[1].total, CacheWrite: e.kinds[2].total, Output: e.kinds[3].total}
+}
+
 // learn reads what the day ledgers settled for each listed run this meter holds no account of:
 // a new run, or every run after a failover. One list of the ledgers per tick that meets one;
 // without a Ledger nothing was settled anywhere else. An unread ledger leaves those runs
@@ -901,7 +925,7 @@ func (m *Meter) Tick(ctx context.Context) error {
 		}
 		if seen && u.Typed {
 			c := costs[r.ID]
-			c.Served = u.served()
+			c.Served, c.Kinds = u.served(), m.kinds(r.ID, u)
 			costs[r.ID] = c
 		}
 		if caps[r.ID], why = usdCap(in.runUSD, r, why); why != "" {
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -1792,6 +1792,7 @@ func (r *Reconciler) price(ctx context.Context, t *v1alpha1.Task) {
 		if c, ok := r.Costs.Get(rec.ID); ok {
 			served(&rec.Provenance, c.Served)
 			rec.CostMicroUSD = max(rec.CostMicroUSD, c.MicroUSD)
+			byKind(&rec.TokensByKind, c.Kinds)
 			if rec.Unpriced == "" {
 				rec.Unpriced = c.Why
 			}
@@ -1807,6 +1808,12 @@ func (r *Reconciler) price(ctx context.Context, t *v1alpha1.Task) {
 	}
 }
 
+// byKind raises k, a run's recorded tokens by kind, to what the meter read: a tick with no reading lowers nothing.
+func byKind(k *v1alpha1.TokenKinds, read meter.ModelUsage) {
+	k.Input, k.CacheRead = max(k.Input, read.Input), max(k.CacheRead, read.CacheRead)
+	k.CacheWrite, k.Output = max(k.CacheWrite, read.CacheWrite), max(k.Output, read.Output)
+}
+
 func unpriced(t *v1alpha1.Task) string {
 	for _, rec := range t.Status.Runs {
 		if rec.Unpriced != "" {
````

```bash
task crd:gen
```

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/meter ./api/factory/v1alpha1 -count=1
go test ./internal/factory/reconciler -run 'TokensByKind|WhatItRanOn|Provenance|Unpriced|USD|Cost|Price|Facts' -count=1
```

- [ ] **Step 5: Say it in the reference**

````diff
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -59,7 +59,7 @@ stop) can follow almost any phase.
 | `spec.split` | `maxChildren` (2–5), `familyMicroUSD`, `childTier`, `parallel` (1 or 2: how many parts may be open at once): set at triage on a task rated `frontier` (any task, with `split.anyTier`) whose workflow's row has a `split`. The family's cap lives here; the parent's `spec.budget` stays its tier's |
 | `spec.parent` | On a part: `task`, `issue`, `index`, `of`. Fixed at creation. A part is requested by the approver and carries its parent's snapshot whole (`text`, `contentSHA256`) |
 | `spec.scope` | On a part: its own scope (`state: ready`, `task`, `touches`, `leave`, `plan`, `assumptions`, `acceptance`), from the approved split. Never changes once set; a revision brief keeps it whole |
-| `status.runs[]` | Each run: `id`, `role`, `trigger` (`initial`, `review`, `human`, `ci`, `retry`, `resume`), `round`, `phase`, `reason`, `verdict`, `tokens`, `costMicroUSD`, `judgeMicroUSD` (the completion judge's part of it, priced from the tokens the harness reported), `unpriced`, `startSeq`, `headSHA`, `started`, `finished` (when the factory saw the end), `endedAt` (the run's own finish time, when it reported one), `timings` (optional numeric-only phase durations in whole seconds: `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`, plus `checkRuns` and `steps`), and `provenance`, what it ran on: `factoryVersion` (the claim's CREATE-only `agents.ogenki.io/factory-version`), `compositionRevision` (the claim's `spec.crossplane.compositionRevisionRef.name`), `harnessImage` (the claim's `status.harnessImage`, the harness container's `imageID`) and `servedModels` (the meter's `gen_ai_request_model`, at most 8, each at most 64 characters: a longer name is skipped, never truncated). Each is written once, as it becomes known; empty means unknown. A run created before the upgrade (its claim has no factory version) stays empty, and a value over the CRD's bound is not recorded |
+| `status.runs[]` | Each run: `id`, `role`, `trigger` (`initial`, `review`, `human`, `ci`, `retry`, `resume`), `round`, `phase`, `reason`, `verdict`, `tokens`, `tokensByKind` (`input`, `cacheRead`, `cacheWrite` and `output`, as the meter read them; `input` includes both cache counts; absent when the gateway's series names no kind), `costMicroUSD`, `judgeMicroUSD` (the completion judge's part of it, priced from the tokens the harness reported), `unpriced`, `startSeq`, `headSHA`, `started`, `finished` (when the factory saw the end), `endedAt` (the run's own finish time, when it reported one), `timings` (optional numeric-only phase durations in whole seconds: `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`, plus `checkRuns` and `steps`), and `provenance`, what it ran on: `factoryVersion` (the claim's CREATE-only `agents.ogenki.io/factory-version`), `compositionRevision` (the claim's `spec.crossplane.compositionRevisionRef.name`), `harnessImage` (the claim's `status.harnessImage`, the harness container's `imageID`) and `servedModels` (the meter's `gen_ai_request_model`, at most 8, each at most 64 characters: a longer name is skipped, never truncated). Each is written once, as it becomes known; empty means unknown. A run created before the upgrade (its claim has no factory version) stays empty, and a value over the CRD's bound is not recorded |
 | `status.stages[]` | Each workflow stage's `stage`, `runs`, `microUSD`, `seconds` (sum of finished runs' `finished - started` in whole seconds), `effect`, and `counted`. The judge works inside an implementer run, so its line has a cost and no `runs`, and the `implement` line is without that cost: the stages add up to the runs. A `plan`, `tests`, `judge` or `review` stage also has its `result` (`passed`, `failed`, `skipped`), the `run` that produced it (empty when a person answered) and the `commit` it speaks about (empty for a plan) |
 | `status.roomRef` | The task's room, named like the task |
 | `status.pullRequest` | `number`, `url`, `nodeID`, `headSHA`, `mergeCommitSHA`, `mergedBy`, `autoMerged`, `mergedHow` (`class` or `approved`), `approvedBy`, `mergePath`, `policy` (the merge policy the gate last decided under), `decision` (the readable decision record), `armedAt`, `mergedAt`, `handedOffAt`, `readyAt` (first instant ready for its human, latching `maku_factory_time_to_ready_seconds`), `revertNumber`, `author`, `reviewers` |
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/meter internal/factory/reconciler api/factory config/crd charts/agent-factory-crds website/content/docs
git commit -m "feat(factory): record each run's tokens by kind"
```

## Task 8: The scoper runs on the model its workflow names

Fault F12. `workflows.<name>.models.scoper` is accepted and documented, and no run reads it. A scoper runs as a `triager`, and `pinModel` looks a model up by that role only. `effort` looks up the stage first, then the role. The model now does the same.

A `loops` row that names a model for `triager` is the other way to give a scoper one. Runs already follow it. Task 4's list left it out, so the workflow's version did not change with it: it is listed now.

**Files:**
- Modify: `internal/factory/reconciler/implement.go`, `internal/factory/config/workflowsettings.go`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/operate/upgrading.md`
- Test: `internal/factory/reconciler/models_test.go`, `internal/factory/config/resolvedhash_test.go`

**Interfaces:**
- Consumes: `(*Config).ModelFor(workflow, dataClass, role, tier string) string`, `runs.Spec.Persona` (the stage) and `runs.Spec.Role` (the role its token is minted for)
- Produces: nothing new. `(*Reconciler).pinModel(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec) string` keeps its signature

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/config/resolvedhash_test.go
+++ b/internal/factory/config/resolvedhash_test.go
@@ -67,6 +67,8 @@ func TestWorkflowHash(t *testing.T) {
 		"a budget":             {"workflows: {careful: {budget: standard}}", false},
 		"the stall steps":      {"loops: {default: {stallSteps: 90}}", false},
 		"a row's model":        {"loops: {careful: {models: {reviewer: {standard: gemini-standard}}}}", false},
+		"its scoper's model, from a triager's row": {"loops: {default: {models: {triager: {standard: gemini-standard}}}}", false},
 	} {
 		t.Run(name, func(t *testing.T) {
 			if got := mustParse(t, metered+tc.file+"\n").WorkflowHash(WorkflowCareful); (got == was) != tc.same {
+				t.Fatalf("it was %s, it is %s", was, got)
+			}
+		})
+	}
+	t.Run("a triager's row, but its scoper has a model", func(t *testing.T) {
+		base := mustParse(t, metered+"workflows: {careful: {models: {scoper: gemini-standard}}}\n").WorkflowHash(WorkflowCareful)
+		withTriager := mustParse(t, metered+"workflows: {careful: {models: {scoper: gemini-standard}}}\nloops: {default: {models: {triager: {standard: gemini-standard}}}}\n").WorkflowHash(WorkflowCareful)
+		if withTriager != base {
+			t.Fatalf("triager row changed hash when scoper already has a model: %s vs %s", withTriager, base)
+		}
+	})
--- a/internal/factory/reconciler/models_test.go
+++ b/internal/factory/reconciler/models_test.go
@@ -178,6 +178,37 @@ func TestPinModelForEveryRole(t *testing.T) {
 	}
 }
 
+// A workflow names its scoper's model by the stage, as it names its effort, though the run is a triager's.
+func TestTheScoperRunsOnTheModelItsWorkflowNames(t *testing.T) {
+	for name, tc := range map[string]struct {
+		dataClass string
+		models    map[string]config.ModelAlias
+		want      string
+		source    string
+	}{
+		"named by its stage":        {"public", map[string]config.ModelAlias{"scoper": "gemini-standard"}, "gemini-standard", v1alpha1.ModelSourceClassModels},
+		"named by its run's role":   {"public", map[string]config.ModelAlias{"triager": "mistral-light"}, "mistral-light", v1alpha1.ModelSourceClassModels},
+		"named by both":             {"public", map[string]config.ModelAlias{"scoper": "gemini-standard", "triager": "mistral-light"}, "gemini-standard", v1alpha1.ModelSourceClassModels},
+		"in a private repository":   {"internal", map[string]config.ModelAlias{"scoper": "gemini-standard"}, "agent-default", v1alpha1.ModelSourceTier},
+		"another stage's is not it": {"public", map[string]config.ModelAlias{"reviewer": "gemini-standard"}, "agent-default", v1alpha1.ModelSourceTier},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := newRig(t)
+			cfg := g.r.Cfg.Current()
+			cfg.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
+			cfg.HarnessProfiles = map[string]config.HarnessProfile{"careful": {Models: tc.models}}
+			tk := issueTask("3buqdlot", 7, "x")
+			tk.Spec.DataClass, tk.Spec.PredictedClass, tk.Spec.Template = tc.dataClass, "review", "pair"
+			tk.Spec.Budget = v1alpha1.Budget{Tier: "standard", Model: "agent-default", RunTokens: 1_500_000, RunMinutes: 45}
+			tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "careful", Source: "label"}
+			s := scoper(g.r, tk)
+			if got := g.r.pinModel(cfg, tk, &s); s.Model != tc.want || got != tc.source {
+				t.Fatalf("model %q source %q, want %q %q", s.Model, got, tc.want, tc.source)
+			}
+		})
+	}
+}
+
 func scoper(r *Reconciler, t *v1alpha1.Task) runs.Spec { return r.scoperSpec(r.Cfg.Current(), t, "x") }
 func tester(r *Reconciler, t *v1alpha1.Task) runs.Spec { return r.testerSpec(r.Cfg.Current(), t, "x") }
 func investigator(r *Reconciler, t *v1alpha1.Task) runs.Spec {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/reconciler -run TestTheScoperRunsOnTheModelItsWorkflowNames -count=1
```

Expected: two cases fail. `named by its stage` says `model "agent-default" source "tier", want "gemini-standard" "classModels"`.

```bash
go test ./internal/factory/config -run TestWorkflowHash -count=1
```

Expected: `its scoper's model, from a triager's row` fails: the version is the same with the row and without it.

- [ ] **Step 3: Look the model up by the stage first**

A role of the platform's own was already looked up by its name, and still never takes another role's model.

````diff
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -755,12 +755,12 @@ func (r *Reconciler) pinModel(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec
 		s.Model = m
 		return source
 	}
-	if s.Persona != "" && s.Persona != s.Role {
+	if s.Persona != "" && s.Persona != s.Role { // a role of the platform's own, or the scoper, which runs as a triager
+		if m := cfg.ModelFor(r.workflow(cfg, t), s.DataClass, s.Persona, s.Tier); m != "" {
+			s.Model = m
+			return v1alpha1.ModelSourceClassModels
+		}
 		if _, custom := cfg.Roles[s.Persona]; custom {
-			if m := cfg.ModelFor(r.workflow(cfg, t), s.DataClass, s.Persona, s.Tier); m != "" {
-				s.Model = m
-				return v1alpha1.ModelSourceClassModels
-			}
 			return v1alpha1.ModelSourceTier
 		}
 	}
````

And list the row that names it:

````diff
--- a/internal/factory/config/workflowsettings.go
+++ b/internal/factory/config/workflowsettings.go
@@ -115,7 +115,11 @@ func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
 	}
 	models := c.rowOf(row).Models
 	for _, role := range slices.Sorted(maps.Keys(models)) {
-		if p.Models[role] != "" || !slices.Contains(roles, role) { // the workflow's own model wins (ModelFor)
+		stage := role
+		if role == "triager" && slices.Contains(roles, "scoper") { // a scoper runs as one
+			stage = "scoper"
+		}
+		if p.Models[role] != "" || p.Models[stage] != "" || !slices.Contains(roles, stage) { // the workflow's own model wins (ModelFor)
 			continue
 		}
 		for _, tier := range slices.Sorted(maps.Keys(models[role])) {
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/reconciler -run 'Model|Scoper|Split|Custom|Verifier' -count=1
go test ./internal/factory/config -run 'Workflow|Shipped' -count=1
```

- [ ] **Step 5: Say it on the pages**

The reference is corrected on two points: `planTier` gives the scoper's model only when the workflow names none, and a task offered a split runs its scoper at its own tier when that is higher. The upgrade note said that an entry written whole does not change, which this makes false.

````diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -180,7 +180,8 @@ its split, its code search and its judge, with no warning. Before you upgrade, t
 - **Such an entry gets the rest back.** `careful` with only `models` plans, searches and is judged again,
   and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
   To turn off one part, such as the judge, write it in `overrides`.
-- **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` does not change.**
+- **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` still takes nothing from the shipped
+  workflow.** Only two points below can change what it runs: `stallSteps`, and the scoper's model.
 - **A `loops` row with only `models` no longer replaces the shipped workflow**, nor does `loops.default` with only
   `models` and `stallSteps`. The workflow gets its stages back.
 - **`loops.default.stallSteps` now counts for every workflow that stops a run that commits nothing.** One
@@ -188,6 +189,10 @@ its split, its code search and its judge, with no warning. Before you upgrade, t
 - **Any other row for a shipped workflow still replaces it.** `maku config validate`, `maku workflow show` and the
   factory's log now say what it loses. Write the change in `workflows.<name>.overrides` and remove the row: it will be refused together
   with `templates`.
+- **A workflow that names a model for its scoper now runs it on that model**, on public repositories (on a
+  private one, a `tier-*` name only). Until now the line did nothing, and the scoper ran on its tier's model.
+  On OpenCode, a Gemini model moves [the whole task to OpenHands]({{< relref "/docs/use/repositories/opencode-harness.md#selecting-opencode" >}}),
+  its implementer too. To keep what you run today, remove the line.
 
 See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
 
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -48,7 +48,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `budgets` | `enforceTask`, `enforcePrincipal`, `factoryDailyUSD`, `upkeepDailyUSD` (`system:upkeep` daily cap for cron routines; `0` disables cron routine spend; manual runs charge `github:<login>` when `perPerson.enabled`, else `system:upkeep`), `humanDailyUSD` ([daily budgets]({{< relref "/docs/reference/budgets.md#daily-budgets" >}})), `perPerson: {enabled, dailyUSD}` ([per-person caps]({{< relref "/docs/reference/budgets.md#per-person-caps" >}})), each day positive (`upkeepDailyUSD` may be `0`). The token days `factoryDaily`, `humanDaily` and `perPerson.dailyTokens` load in this release only, ignored, each named in a startup warning | `enforceTask` true, `factoryDailyUSD` 42.50, `upkeepDailyUSD` `min(10.00, 0.25 * factoryDailyUSD)`, `humanDailyUSD` 8.50, `perPerson.enabled` false, `perPerson.dailyUSD` `humanDailyUSD` |
 | `routines` | `{uiWrite}` (`bool`): when `true`, maintainers with GitHub write access can save routine bindings from the `/routines` Web UI into ConfigMap `agent-factory-routine-bindings` (counted by `maku_factory_routine_config_writes_total`). Cluster RBAC on `Repository` and `Routine` CRs stays read-only | `uiWrite: false` |
 | `resume` | `maxPerTask` (1–5) | 2 |
-| `scoper` | `nudgeAt`, `maxToolCalls` (`1 <= nudgeAt < maxToolCalls <= 200`): the [scoper](#the-scoper)'s tool-call bounds, written as its brief's first line, `<!-- agent-factory scoper nudgeAt=N maxToolCalls=M -->`, which stays first when the run is resumed. `planTier` (`light`, `standard` or `frontier`): the tier whose model and run caps the scoper runs at (`maku install --print` writes `frontier`) | `nudgeAt` 25, `maxToolCalls` 40, `planTier` `light`, each defaulted alone |
+| `scoper` | `nudgeAt`, `maxToolCalls` (`1 <= nudgeAt < maxToolCalls <= 200`): the [scoper](#the-scoper)'s tool-call bounds, written as its brief's first line, `<!-- agent-factory scoper nudgeAt=N maxToolCalls=M -->`, which stays first when the run is resumed. `planTier` (`light`, `standard` or `frontier`): the tier whose run caps the scoper runs at, and whose model unless its workflow names one (`maku install --print` writes `frontier`) | `nudgeAt` 25, `maxToolCalls` 40, `planTier` `light`, each defaulted alone |
 | `meter` | `url`, `query`, `prices`, and the gateway's 429s from one source: `throttle.promQuery` (PromQL on `url`), or `logsURL` with `throttleQuery` (VictoriaLogs) | Required but `prices`; one 429 source, never both (`meter.throttle.promQuery and meter.logsURL with meter.throttleQuery: choose one`) |
 | `runs` | `group`, `namespace`, `namePrefix`: where AgentRuns live; `gatewayIdentity: true` states that each portable run calls the model gateway with its own projected token (the run-controller's `model.mode: gateway`, [the gateway]({{< relref "/docs/install/gateway.md" >}})), so the meter prices it and `loops` or `workflows` model overrides and `split` are accepted; `harnesses`: the harnesses whose image the run-controller has (default `[openhands, opencode]`; `openhands` is always one), and a `defaults`, `evaluation` or label choice outside it is refused; `aliasPresets`: `{public: {<alias>: <preset>}, internal: {…}}`, the gateway preset behind each alias, which decides where [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) may run. `group` is `maku.ogenki.io`, the run-controller's: cloud-native-ref's `cloud.ogenki.io` was removed in v0.49.0 and is refused ([upgrading]({{< relref "/docs/operate/upgrading.md#the-xr-run-kind-and-octo-sts" >}})) | the run-controller's AgentRun (`maku.ogenki.io`, `agents`, `run-`); `gatewayIdentity` false |
 | `tracing` | `otlpEndpoint`, `host:port` | Empty: tracing off |
@@ -56,7 +56,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `runlore` | `listen`, `tokenFile`, `minConfidence` (0–1], `dailyCap`; `repository`, the listed repository its issues and tasks go to | Required but `repository`, which defaults to the first entry |
 | `sandbox` | `suspend: {enabled}`: a run `POST /v1/runs` starts in an attended room gets `spec.suspendable: true`, which lets the room broker suspend it while its approval waits on an idle room (the broker's `suspend` config). Fixed on the claim at create | `enabled` false |
 | `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | `default`: `{ask: true, review: true, stallSteps: 80, judge: none}` |
-| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models, overrides ([a shipped workflow's](#change-a-shipped-workflow))}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
+| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models, overrides ([a shipped workflow's](#change-a-shipped-workflow))}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`; the scoper takes the `triager`'s when it has none of its own): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
 | `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
 | `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
 | `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, auditEvery, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `auditEvery` 5 (2 to 10): how often a live prose policy [asks a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}); `maxGrantLifetime` 2160h (90 days) |
@@ -428,7 +428,8 @@ policy on, and a row without `tests` inherits `default`'s.
 ### Models and public aliases
 
 `models` (`{<role>: {<tier>: <alias>}}`) puts a role on a provider alias for a **public** task of
-that tier, the run's tier (the reviewer's is the other tier, the scoper's `planTier`):
+that tier, the run's tier (the reviewer's is the other tier; the scoper's is `planTier`, or the task's
+own when it was offered a split and that is higher):
 `kimi-frontier` (Moonshot's `k3.1-pro`) on `frontier`, `mistral-standard` (Mistral Medium 3.5) on
 `standard`, `mistral-light` (Mistral Small 4) on `light`, `gemini-standard` (Gemini 4 Neon) on
 `standard`, `gemini-light` (Gemini 4 Hydrogen) on `light`, `deepseek-standard` (DeepSeek V4 Pro) on
````

Check the links and the words:

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/reconciler internal/factory/config website/content/docs
git commit -m "fix(factory): run the scoper on the model its workflow names"
```

## Task 9: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Try it on a real platform**

With the reference platform checked out beside this repository, and nothing changed in it:

```bash
go build -o /tmp/maku-next ./cmd/maku
cd ../ai-native-ref
out=$(mktemp -d)
kustomize build tooling/aws-0/agent-factory/resources > "$out/objects.yaml"
python3 scripts/ci/factory_config.py render aws-0 "$out/objects.yaml" "$out/aws-0"
/tmp/maku-next config validate --config "$out/aws-0/config.yaml" "$out/aws-0/manifests.yaml"
/tmp/maku-next workflow show --config "$out/aws-0/config.yaml" "$out/aws-0/manifests.yaml"
/tmp/maku-next workflow show --since v0.67.0 --config "$out/aws-0/config.yaml" "$out/aws-0/manifests.yaml"
```

Expected: the config is accepted. `standard` and `careful` are listed as `yours`, since that platform writes them whole, and `quick` as `shipped`. The last command prints "Nothing you take from the shipped workflows changed since v0.67.0."

- [ ] **Step 3: Open the pull request**

Title: `feat(factory): a shipped workflow keeps the keys you leave out`

Description:

> An entry for `quick`, `standard` or `careful` that wrote one key replaced the whole workflow. `careful` with only `models` lost its plan, its split, its code search and its judge, and nothing said so. A `loops` row could do the same.
>
> Now each key you leave out comes from the shipped workflow.
>
> - `workflows.<name>.overrides` changes one setting of one stage. `stepUp: none` and `judge: none` remove what the shipped workflow has.
> - A `loops` row with only `models` changes the models. `loops.default.stallSteps` counts for every workflow that has the stall rule. Any other row still replaces the workflow. `maku config validate`, `maku workflow show` and the factory's log now say what it loses.
> - `maku workflow show --config FILE MANIFEST...` prints each setting, and whether it is yours. With `--since v0.67.0`, it prints only what the upgrade changes in the settings you take from Maku, the ones you get back included.
> - Each task records the version of its workflow, and each run its tokens by kind. A page will show them later.
>
> At the upgrade:
>
> - An entry with only a few keys gets the rest of its workflow back. A `careful` task may then spend up to $13.60. Run `maku workflow show --since v0.67.0` from the new release first: it lists them.
> - A workflow of your own, written as `stages`, now follows `loops.default.stallSteps`. It stopped at 80 steps before, whatever the row said.
> - A workflow that names a model for its scoper now runs it on that model, on public repositories. Until now the line did nothing, and the scoper ran on its tier's model. On the reference platform, `careful`'s scoper moves to `gemini-standard`. OpenCode, the default harness there, cannot call Gemini, so its `careful` tasks then run on OpenHands from the first run. To keep today's runs, remove the line.
> - Nothing else changes for an entry written whole.

- [ ] **Step 4: Right before the merge, name the release that ships this**

`maku workflow show --since` is only right if the last entry of `internal/factory/config/shipped_releases.yaml` names the release that really ships this pull request. A release here is a tag on `main`:

```bash
git fetch --tags origin
git tag --sort=-v:refname | head -3
```

The entry must be the next minor after the newest of them. If it is not, change its `version`, then:

```bash
go test ./internal/factory/config -run TestTheNewestShipped -count=1
git commit -am "chore(factory): name the release that ships the new shipped workflows"
```

If the release is then cut under another number, change the entry before the tag. No test depends on the number, and no page shows it.

- [ ] **Step 5: After the release, on the reference platform**

This is a change in that repository, for the pull request that upgrades it: one line in `scripts/ci/validate-factory-config.sh`, which `task factory-config` runs, after `config validate`. `$from` is the release the platform runs today.

```bash
"$maku" workflow show --since "$from" --config "$tmp/$cloud/config.yaml" "$tmp/$cloud/manifests.yaml"
```

Its 19 lines for `standard` and `careful` can then become the 6 of the spec: `TestSixLinesCompileToWhatNineteenDo` holds both.

The owner has one choice to make in that pull request. Its `careful` names `gemini-standard` for the scoper, and its default harness is OpenCode, which cannot call Gemini. Today only the reviewer moves a `careful` task to OpenHands, after the first change is written. From that release on, the scoper does, so the implementer runs on OpenHands too.

| In `careful`'s `models` | What a public `careful` task then runs |
|---|---|
| Keep `scoper: gemini-standard` | The scoper on Gemini, and every run on OpenHands |
| Remove it | As today: the scoper on the `frontier` tier's model, and OpenCode until the review |

## Deviations and choices

| Point | What the plan does |
|---|---|
| An empty entry, `careful: {}` | It gives the shipped workflow. Before, it gave an implementer and a reviewer, as an entry with only `models` did |
| `maku workflow dry-run --file` | A definition with a few keys of a shipped workflow starts from it too, as the factory would read it |
| `stepUp: none` in a workflow written whole | Still refused, as today: there is nothing to remove |
| An override that would change nothing | Refused, with what to write: `maxRounds` for the implementer without a judge, or `stall: false` with one. The implementer's `maxRounds: 0` is refused too, since a stage reads 0 as unset |
| The tester | It takes no override. The spec lists none |
| A row that still replaces a workflow, beside an entry with a few keys | The entry's keys are laid over the older form. With `overrides`, it is refused: the older form has no stage to change |
| A row with no key at all, such as `default: {}` | It replaces nothing |
| `loops.default.stallSteps` | It reaches a platform's own workflows written as `stages` too, which stopped at 80 steps whatever the row said. The upgrade note says so |
| Who sees the warning on a row | `maku config validate`, `maku workflow show` and the factory's log. `config validate` printed none of the load's warnings until now, so it also prints the older ones, such as the one on `templates` |
| The first line of `maku policy`'s errors | An unreadable config file is now also introduced by `policy:` |
| `workflow show` | The manifests are optional, for a platform whose file holds everything. The name comes first, and a word with a dot or a slash is a manifest |
| The amount beside a workflow's name | What a task that no classifier rated may spend, as in the catalogue. One that a classifier rates higher may spend more |
| A setting that disappears at an upgrade | It is printed as `-> none`. When a release drops the judge, its `maxRounds` gets a line as well |
| `--since` with a release that has no entry | The newest entry that is not after it is used. A pre-release counts as before its release, so a change may be named that it had already. Anything older than v0.67.0 is refused, with `--since v0.67.0` to use instead, but not v0.67.0's own pre-releases: the reference platform runs one |
| The number of the new entry | v0.68.0 is a guess: a release is a tag, so nothing in the repository says which one will ship this. Task 9 sets it before the merge. A wrong number would make `--since` hide a change |
| What `--since v0.67.0` prints on this release | For a workflow the platform does not write: one line for `careful`, its description, which section 6 of the spec changes. For an entry with a few keys, or a row: each setting it gets back. For an entry written whole: nothing |
| A row for `careful` that writes no `tests` key | Until v0.67 it kept the tester, with a warning. The comparison keeps that too. Four configs were compared with v0.67.0's own code, and gave the same workflows |
| An entry with `overrides`, compared with v0.67.0 | v0.67.0 refuses it, so there is no older workflow to compare: only what Maku itself changed is printed |
| Parsing a version | With `golang.org/x/mod/semver`, already in the module graph, in place of a parser of our own |
| What the version of a workflow leaves out | The description, and each switch that is off. So a later release can add a switch without changing every version |
| A task that steps up | The version is the new workflow's. The first workflow's name stays in `status.profile.stepUp.from`, without its version |
| Kinds of tokens | Four: the meter reads cache writes too, and they have their own price |
| Tasks and runs from before the upgrade | A task keeps no version, and a run that has ended no kinds. Nothing fills them in later |
| Tokens by kind after a gateway restart and a change of factory leader at once | They can be too low, since no annotation keeps them. `tokens` and the cost keep their own floors, as today |
| A scoper's model that the task's harness cannot call | The whole task moves to another harness, as for any run today. The scoper runs first, so its implementer moves too. A throwaway test showed it, with `defaults.harness: opencode` and `gemini-standard`. The rule is not changed here: the upgrade note says it |
| A workflow that names a model for `triager` and none for `scoper` | The scoper takes it, as today, and as it takes the `triager`'s effort. The reference now says so |
| `maku install` | It writes every workflow whole, so a platform it made takes nothing at an upgrade. Not changed here |
| "scoped first" in the comment on a step-up (`internal/factory/narrate/narrate.go`) | Left. The spec changes the shipped description only |
| $13.60 in the pages | The default cap of the `frontier` tier. A platform with its own tiers reads its own number in `maku workflow show` |

## Spec coverage

| Requirement | Task |
|---|---|
| F1, WS1: a key left out comes from the shipped workflow; `stepUp: none`; the refusal with the fix | 1 |
| Section 6: "Planned first, judged before review." | 1 |
| WS1: `overrides`, `judge: none`, and what is refused | 2 |
| F2: a row with only `models`; `loops.default.stallSteps`; the warning on any other row | 3 |
| WS2: the past definitions, and the test that fails without a new entry | 4 |
| WS2: `maku workflow show` and `--since` | 5 |
| WS13: the version of the workflow on the task | 6 |
| WS13: the tokens by kind on each run | 7 |
| F12: the scoper runs on the model its workflow names | 8 |
| The first two notes of "At the upgrade" | 1, 2, 3, 5 and 8, in `operate/upgrading.md` |
| "The reference platform's 19 lines and its 6 compile to the same workflows" | 1 |
| The line in the reference platform's `task factory-config` | 9, step 5: another repository |
