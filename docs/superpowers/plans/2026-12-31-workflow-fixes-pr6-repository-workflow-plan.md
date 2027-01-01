# A Repository Picks Its Workflow Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A repository picks its default workflow, tests first and plan approval in its own `.github/maku.yaml`, among what the platform defines. The pull request that does it says what one task may then spend.

**Architecture:** The ownership fence already reads each repository's file every five minutes. It now hands the file's `workflow` block to a small store, and the config overlays the store's answer on the platform's `Repository` in `Repos()` and `RepositoryFor()`, the two functions every reader already goes through. The same strict parser serves the store and the `maku/config` check on pull requests.

**Tech Stack:** Go, controller-runtime's fake client, JSON Schema, vanilla TypeScript, vitest.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 5 and decision WS3. This is pull request 6 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plans 1 to 5 of this series applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- The block may hold `default`, `testFirst` and `planGate`, nothing else. `addStages`, `budget`, `planGateHours`, `small` and `stepUp` are refused with where to set them.
- A fault in the block never changes who owns the repository, and never pauses a merge.
- Text from a repository's file is set as text in the web UI, never as markup.
- Reader pages say "workflow".
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."
  - "Public tasks now write their tests first." and "Public tasks no longer write their tests first."
  - "A Plan first task no longer waits for your approval." and "A Plan first task now waits for your approval."
  - "Default workflow: careful, from .github/maku.yaml"
  - "workflow.budget is the platform's: set it in the Repository, at spec.workflow.budget"

## From the file to a task

```mermaid
flowchart TD
  pr["A pull request changes<br/>.github/maku.yaml"] --> check["maku/config says what<br/>changes, or why it is refused"]
  check --> merge["A person merges it"]
  merge --> fence["The fence reads the file,<br/>every 5 minutes"]
  fence --> good{"Is the block good?"}
  good -->|yes| store["It is the repository's choice"]
  good -->|no| last["The last good one stays,<br/>and ConfigValid says why"]
  store --> repo["RepositoryFor: the choice<br/>over the platform's settings"]
  last --> repo
  repo --> task["The next task's workflow"]
```

## File map

| File | Responsible for |
|---|---|
| `internal/factory/config/workflowchoice.go` (new) | Parsing the block, checking it against the platform's workflows, and laying it over a `Repository` |
| `internal/factory/fence/fence.go`, `internal/factory/mergepolicy/policy.go` | Accept the new key without reading it |
| `internal/factory/repofiles/repofiles.go` | The lint that `maku repo lint` and `maku/config` share |
| `schemas/v1alpha1/maku.schema.json` | What an editor accepts |
| `internal/app/factory_workflow.go` (new) | The last good choice of each repository, and the fence's callbacks |
| `internal/app/factory_status.go` | A restart reads the last good file again |
| `internal/factory/reconciler/configcheck.go` | What the pull request says |
| `internal/factory/catalogue/`, `web/src/class-card.ts` | Where the default comes from, on the repository's page |

## Task 1: The block is read and checked

An unknown key in this file is an error today: the fence keeps the last owner, and the merge policy stops its automatic merges. So the first thing to do is to teach both that the key exists.

**Files:**
- Create: `internal/factory/config/workflowchoice.go`
- Modify: `internal/factory/fence/fence.go`, `internal/factory/mergepolicy/policy.go`, `internal/factory/repofiles/repofiles.go`, `schemas/v1alpha1/maku.schema.json`
- Generated: `website/static/schemas/v1alpha1/maku.schema.json`, `website/static/schemas/v1alpha1/agent-factory.schema.json`
- Test: `internal/factory/config/workflowchoice_test.go` (new), `internal/factory/fence/fence_test.go`, `internal/factory/repofiles/repofiles_test.go`

**Interfaces:**
- Consumes: `(*Config).IsWorkflow`, `(*Config).testerNeedsCheck`, `noContractCheck`
- Produces:
  - `type config.WorkflowChoice struct{ Default string; TestFirst *bool; PlanGate string; File string }`: a zero value chooses nothing
  - `config.ParseWorkflowChoice(block []byte) (WorkflowChoice, error)`: the shape only
  - `(*config.Config).WithWorkflowChoice(repository string, w WorkflowChoice) (Repository, error)`: the platform's entry with `w` over it, or what this factory does not offer
  - `repofiles.CodeWorkflowInvalid`, `"workflow_invalid"`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowchoice_test.go
@@ -0,0 +1,108 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"strings"
+	"testing"
+)
+
+func TestParseWorkflowChoice(t *testing.T) {
+	w, err := ParseWorkflowChoice([]byte(`{"default": "careful", "testFirst": false, "planGate": "ask"}`))
+	if err != nil {
+		t.Fatal(err)
+	}
+	if w.Default != "careful" || w.TestFirst == nil || *w.TestFirst || w.PlanGate != "ask" {
+		t.Fatalf("read %+v", w)
+	}
+	if w, err := ParseWorkflowChoice([]byte(`{}`)); err != nil || w != (WorkflowChoice{}) {
+		t.Fatalf("an empty block: %+v, %v", w, err)
+	}
+	for name, tc := range map[string]struct{ block, want string }{
+		"no mapping":         {`"careful"`, "workflow: expected a mapping"},
+		"null":               {`null`, "workflow: expected a mapping"},
+		"an unknown key":     {`{"defaults": "careful"}`, "workflow.defaults is not one of default, testFirst, planGate"},
+		"a wrong case":       {`{"testfirst": true}`, "workflow.testfirst is not one of default, testFirst, planGate"},
+		"a word for a flag":  {`{"testFirst": "yes"}`, "testFirst"},
+		"a bad gate":         {`{"planGate": "never"}`, `workflow.planGate "never" is not one of ask, auto`},
+		"the budget":         {`{"budget": "light"}`, "workflow.budget is the platform's: set it in the Repository, at spec.workflow.budget"},
+		"the step-up":        {`{"default": "careful", "stepUp": "off"}`, "workflow.stepUp is the platform's"},
+		"the plan's wait":    {`{"planGateHours": 4}`, "workflow.planGateHours is the platform's"},
+		"the small lane":     {`{"small": {"mode": "off"}}`, "workflow.small is the platform's"},
+		"stages of its own":  {`{"addStages": ["x"]}`, "workflow.addStages is the platform's"},
+		"stages, spelled so": {`{"stages": []}`, "workflow.stages is not one of"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if _, err := ParseWorkflowChoice([]byte(tc.block)); err == nil || !strings.Contains(err.Error(), tc.want) {
+				t.Fatalf("err = %v, want one naming %q", err, tc.want)
+			}
+		})
+	}
+}
+
+// chooser serves two more repositories: Smana/plain, and Smana/tests with a contract check, a budget and
+// tests first.
+func chooser(t *testing.T) *Config {
+	t.Helper()
+	tests := strings.Replace(entry("Smana/tests", "Smana"), "    triggerLabel: factory/ready\n", `    triggerLabel: factory/ready
+    workflow: {testFirst: true, budget: standard, planGate: auto}
+`, 1)
+	tests = strings.Replace(tests, "merge: {", "merge: {contractCheck: Test contract, ", 1)
+	return mustParse(t, strings.Replace(noTemplates, "repositories:\n", `workflows: {tdd: {budget: standard, stages: [{role: tester}, {role: implementer}]}}
+repositories:
+`, 1)+entry("Smana/plain", "Smana")+tests)
+}
+
+func TestARepositoryChoosesAmongThePlatformsWorkflows(t *testing.T) {
+	c := chooser(t)
+	for name, tc := range map[string]struct {
+		repository string
+		choice     WorkflowChoice
+		want       string // the effective default, or what the refusal says
+		refused    bool
+	}{
+		"nothing":                        {"Smana/plain", WorkflowChoice{}, "standard", false},
+		"a shipped workflow":             {"Smana/plain", WorkflowChoice{Default: "careful"}, "careful", false},
+		"one of the platform's own":      {"smana/TESTS", WorkflowChoice{Default: "tdd"}, "tdd", false},
+		"one below the budget":           {"Smana/tests", WorkflowChoice{Default: "quick"}, "quick", false},
+		"an unknown one":                 {"Smana/plain", WorkflowChoice{Default: "thorough"}, `workflow.default "thorough" is not one of this factory's workflows: careful, quick, standard, tdd`, true},
+		"none":                           {"Smana/plain", WorkflowChoice{Default: "none"}, `workflow.default "none" is not one of`, true},
+		"tests first without their job":  {"Smana/plain", WorkflowChoice{TestFirst: new(true)}, "workflow.testFirst needs merge.contractCheck, which only the platform sets, in the Repository (spec.merge.contractCheck)", true},
+		"a tester without the job":       {"Smana/plain", WorkflowChoice{Default: "tdd"}, "workflow tdd always runs the tester: set merge.contractCheck", true},
+		"a repository that is not here":  {"Smana/other", WorkflowChoice{Default: "careful"}, "Smana/other is not served by this factory", true},
+		"tests first, turned off by it":  {"Smana/tests", WorkflowChoice{TestFirst: new(false)}, "standard", false},
+		"tests first where the job runs": {"Smana/tests", WorkflowChoice{TestFirst: new(true)}, "standard", false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			r, err := c.WithWorkflowChoice(tc.repository, tc.choice)
+			switch {
+			case tc.refused && (err == nil || !strings.Contains(err.Error(), tc.want)):
+				t.Fatalf("err = %v, want one naming %q", err, tc.want)
+			case !tc.refused && (err != nil || r.DefaultWorkflow() != tc.want):
+				t.Fatalf("runs %q (%v), want %q", r.DefaultWorkflow(), err, tc.want)
+			}
+		})
+	}
+}
+
+// What the file leaves out is the platform's, and the money always is.
+func TestAChoiceKeepsWhatItLeavesOut(t *testing.T) {
+	c := chooser(t)
+	r, err := c.WithWorkflowChoice("Smana/tests", WorkflowChoice{Default: "careful"})
+	if err != nil {
+		t.Fatal(err)
+	}
+	if !r.Workflow.TestFirst || r.Workflow.PlanGate != "auto" || r.Workflow.Budget != "standard" {
+		t.Fatalf("the platform's settings are gone: %+v", r.Workflow)
+	}
+	if tier := c.TaskTier(&r, r.DefaultWorkflow(), "standard"); tier != "standard" {
+		t.Fatalf("careful runs at the %s budget, want the platform's standard", tier)
+	}
+	r, err = c.WithWorkflowChoice("Smana/tests", WorkflowChoice{TestFirst: new(false), PlanGate: "ask"})
+	if err != nil || r.Workflow.TestFirst || r.Workflow.PlanGate != "ask" || r.DefaultWorkflow() != "standard" {
+		t.Fatalf("the choice is not taken: %+v, %v", r.Workflow, err)
+	}
+	if p := c.RepositoryFor("Smana/tests"); !p.Workflow.TestFirst || p.Workflow.PlanGate != "auto" {
+		t.Fatalf("the config itself was written: %+v", p.Workflow)
+	}
+}
--- a/internal/factory/fence/fence_test.go
+++ b/internal/factory/fence/fence_test.go
@@ -34,6 +34,8 @@ func TestParse(t *testing.T) {
 		// B15: the binding shape never decides ownership either (found by PR H: it read as not owned).
 		"bindings beside factory":    {"factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n", "aws-0", true},
 		"invalid bindings still own": {"factory: aws-0\nmergePolicies: {not: a list}\n", "aws-0", true},
+		"a workflow beside factory":  {"factory: aws-0\nworkflow: {default: careful}\n", "aws-0", true},
+		"an invalid one still owns":  {"factory: aws-0\nworkflow: [careful]\n", "aws-0", true},
 	} {
 		t.Run(name, func(t *testing.T) {
 			got, err := Parse([]byte(tc.in))
--- a/internal/factory/repofiles/repofiles_test.go
+++ b/internal/factory/repofiles/repofiles_test.go
@@ -52,6 +52,14 @@ func TestLintFindingCodes(t *testing.T) {
 			files:    map[string][]byte{repopath.OldFile: []byte("factory: prod-0\nhardening:\n  minAuthorTrust: blocked\n")},
 			wantCode: CodeHardeningInvalid,
 		},
+		"a workflow block": {
+			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nworkflow:\n  default: careful\n  testFirst: true\n  planGate: ask\n")},
+			wantCode: "",
+		},
+		"workflow_invalid the platform's key": {
+			files:    map[string][]byte{repopath.File: []byte("factory: prod-0\nworkflow:\n  budget: light\n")},
+			wantCode: CodeWorkflowInvalid,
+		},
 		"checks_invalid step timeout over file": {
 			files:    map[string][]byte{ChecksPath: []byte("version: 1\ntimeoutMinutes: 5\nsteps:\n  - name: build\n    run: go build ./...\n    ci: check\n    timeoutMinutes: 6\n")},
 			wantCode: CodeChecksInvalid,
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config ./internal/factory/fence ./internal/factory/repofiles -run 'Choice|Choose|TestParse|TestLintFindingCodes' -count=1
```

Expected: `config` does not build (`undefined: ParseWorkflowChoice`), and `TestParse` fails: a file with the new key is not owned.

- [ ] **Step 3: Write the parser and the check**

`choose` works on the entry as the platform wrote it, never on one that already carries a choice. So a file that drops a key gives that setting back to the platform.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/config/workflowchoice.go
@@ -0,0 +1,89 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package config
+
+import (
+	"encoding/json"
+	"errors"
+	"fmt"
+	"maps"
+	"slices"
+	"strings"
+)
+
+// WorkflowChoice is a repository's own say in its workflow: the workflow block of the .github/maku.yaml on
+// its default branch. It picks among what the platform defines, and what it leaves out stays as the
+// platform's Repository sets it.
+type WorkflowChoice struct {
+	// Default is the workflow a task runs when nothing else names one.
+	Default string `json:"default,omitempty"`
+	// TestFirst is whether a tester writes the failing tests before the code.
+	TestFirst *bool `json:"testFirst,omitempty"`
+	// PlanGate is whether a plan waits for approval (ask) or not (auto).
+	PlanGate string `json:"planGate,omitempty"`
+	// File is the path the block was read from.
+	File string `json:"-"`
+}
+
+// platformOnly are the keys of a Repository's workflow that its own file may not set: they move what a
+// task may spend, or how the platform runs its queue.
+var platformOnly = []string{"addStages", "budget", "planGateHours", "small", "stepUp"}
+
+// ParseWorkflowChoice reads the block strictly. It checks the shape: whether this factory offers what the
+// block asks for is WithWorkflowChoice's.
+func ParseWorkflowChoice(block []byte) (WorkflowChoice, error) {
+	var keys map[string]json.RawMessage
+	if err := json.Unmarshal(block, &keys); err != nil || keys == nil {
+		return WorkflowChoice{}, errors.New("workflow: expected a mapping")
+	}
+	known := []string{"default", "testFirst", "planGate"}
+	for _, k := range slices.Sorted(maps.Keys(keys)) {
+		switch {
+		case slices.Contains(platformOnly, k):
+			return WorkflowChoice{}, fmt.Errorf("workflow.%s is the platform's: set it in the Repository, at spec.workflow.%s", k, k)
+		case !slices.Contains(known, k):
+			return WorkflowChoice{}, fmt.Errorf("workflow.%s is not one of %s", k, strings.Join(known, ", "))
+		}
+	}
+	var w WorkflowChoice
+	if err := json.Unmarshal(block, &w); err != nil {
+		return WorkflowChoice{}, fmt.Errorf("workflow: %w", err)
+	}
+	if g := w.PlanGate; g != "" && g != "ask" && g != "auto" {
+		return WorkflowChoice{}, fmt.Errorf("workflow.planGate %q is not one of ask, auto", g)
+	}
+	return w, nil
+}
+
+// WithWorkflowChoice is repository's entry as the platform sets it, with w over it. An error says what w
+// asks for that this factory does not offer.
+func (c *Config) WithWorkflowChoice(repository string, w WorkflowChoice) (Repository, error) {
+	i := slices.IndexFunc(c.Repositories, func(r Repository) bool { return strings.EqualFold(r.Name, repository) })
+	if i < 0 {
+		return Repository{}, fmt.Errorf("%s is not served by this factory", repository)
+	}
+	return c.choose(c.Repositories[i], w)
+}
+
+func (c *Config) choose(r Repository, w WorkflowChoice) (Repository, error) {
+	if w.Default != "" {
+		if !c.IsWorkflow(w.Default) {
+			names := slices.DeleteFunc(slices.Sorted(maps.Keys(c.HarnessProfiles)), func(n string) bool { return !c.IsWorkflow(n) })
+			return Repository{}, fmt.Errorf("workflow.default %q is not one of this factory's workflows: %s", w.Default, strings.Join(names, ", "))
+		}
+		r.Workflow.Default = w.Default
+	}
+	if w.TestFirst != nil {
+		r.Workflow.TestFirst = *w.TestFirst
+	}
+	if w.PlanGate != "" {
+		r.Workflow.PlanGate = w.PlanGate
+	}
+	if r.Workflow.TestFirst && r.Merge.ContractCheck == "" {
+		return Repository{}, errors.New("workflow.testFirst needs merge.contractCheck, which only the platform sets, in the Repository (spec.merge.contractCheck)")
+	}
+	if names := c.testerNeedsCheck(&r); len(names) > 0 {
+		return Repository{}, errors.New(noContractCheck(names[0]))
+	}
+	return r, nil
+}
````

- [ ] **Step 4: Accept the key where the file is read, and lint it**

````diff
--- a/internal/factory/fence/fence.go
+++ b/internal/factory/fence/fence.go
@@ -32,8 +32,8 @@ var nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
 // ValidName reports whether name can be a factory's name in the fence file.
 func ValidName(name string) bool { return nameRE.MatchString(name) }
 
-// Parse reads a fence file's ownership: factory, and the classes and hardening keys it does not
-// read. Any other key is an error, and the caller treats the repository as not owned.
+// Parse reads a fence file's ownership: factory, and the names of the other keys the file may hold,
+// which it does not read. Any other key is an error, and the caller treats the repository as not owned.
 func Parse(raw []byte) (string, error) {
 	j, err := yaml.YAMLToJSON(raw)
 	if err != nil {
@@ -55,6 +55,9 @@ func Parse(raw []byte) (string, error) {
 		// Capabilities is the repository's opted-in capability binding IDs (fence.CapabilityIDs),
 		// validated independently so malformed entries never change ownership.
 		Capabilities json.RawMessage `json:"capabilities"`
+		// Workflow is the repository's choice among the platform's workflows (config.WorkflowChoice): a
+		// block that does not parse leaves the last valid one in place, and the owner with it.
+		Workflow json.RawMessage `json:"workflow"`
 	}
 	if err := dec.Decode(&f); err != nil {
 		return "", errors.New("fence: not {factory: <name>}")
--- a/internal/factory/mergepolicy/policy.go
+++ b/internal/factory/mergepolicy/policy.go
@@ -56,6 +56,8 @@ type File struct {
 	MergePolicies []config.Binding `json:"mergePolicies,omitempty"`
 	Hardening     json.RawMessage  `json:"hardening,omitempty"`
 	Capabilities  []string         `json:"capabilities,omitempty"`
+	// Workflow is not read here: a fault in it pauses no merge (config.ParseWorkflowChoice).
+	Workflow json.RawMessage `json:"workflow,omitempty"`
 }
 
 // Declares reports whether the file declares a policy: a file naming only the factory has none.
--- a/internal/factory/repofiles/repofiles.go
+++ b/internal/factory/repofiles/repofiles.go
@@ -23,6 +23,7 @@ import (
 
 	"sigs.k8s.io/yaml"
 
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/mergepolicy"
 	"github.com/Smana/maku/internal/factory/repopath"
@@ -42,6 +43,7 @@ const (
 	CodeMergePolicyInvalid  Code = "merge_policy_invalid"
 	CodeHardeningInvalid    Code = "hardening_invalid"
 	CodeCapabilitiesInvalid Code = "capabilities_invalid"
+	CodeWorkflowInvalid     Code = "workflow_invalid"
 	CodeChecksInvalid       Code = "checks_invalid"
 	CodeTestsInvalid        Code = "tests_invalid"
 	CodeSteeringInvalid     Code = "steering_invalid"
@@ -216,6 +218,12 @@ func lintFence(path string, raw []byte) []Finding {
 		}
 	}
 
+	if block, has := root["workflow"]; has {
+		if _, err := config.ParseWorkflowChoice(block); err != nil {
+			out = append(out, Finding{Path: path, Code: CodeWorkflowInvalid, Message: err.Error()})
+		}
+	}
+
 	return out
 }
 
--- a/schemas/v1alpha1/maku.schema.json
+++ b/schemas/v1alpha1/maku.schema.json
@@ -2,7 +2,7 @@
   "$id": "https://maku.build/schemas/v1alpha1/maku.schema.json",
   "$schema": "https://json-schema.org/draft/2020-12/schema",
   "additionalProperties": false,
-  "description": "Single-owner fence, merge policy bindings, and hardening overrides for a repository (.github/maku.yaml). See https://maku.build/docs/reference/config/#the-ownership-fence, https://maku.build/docs/reference/config/#loops, and https://maku.build/docs/reference/config/#steering.",
+  "description": "Single-owner fence, choice of workflow, merge policy bindings, and hardening overrides for a repository (.github/maku.yaml). See https://maku.build/docs/reference/config/#the-ownership-fence, https://maku.build/docs/reference/config/#loops, and https://maku.build/docs/reference/config/#steering.",
   "properties": {
     "capabilities": {
       "description": "Versioned external capability binding IDs opted into by this repository (1 to 32 unique DNS labels ending in -v<N>).",
@@ -132,6 +132,31 @@
       },
       "maxItems": 32,
       "type": "array"
+    },
+    "workflow": {
+      "additionalProperties": false,
+      "description": "This repository's choice among the workflows its platform defines. What it leaves out stays as the platform's Repository sets it. See https://maku.build/docs/reference/config/#a-repository-picks-its-workflow.",
+      "properties": {
+        "default": {
+          "description": "The workflow a task runs when no label and no source names one.",
+          "maxLength": 253,
+          "minLength": 1,
+          "type": "string"
+        },
+        "planGate": {
+          "description": "Whether the plan of a Plan first task waits for approval before any code (ask, the default) or not (auto).",
+          "enum": [
+            "ask",
+            "auto"
+          ],
+          "type": "string"
+        },
+        "testFirst": {
+          "description": "Whether a tester writes the failing tests before the code, in public tasks. Needs the platform's merge.contractCheck.",
+          "type": "boolean"
+        }
+      },
+      "type": "object"
     }
   },
   "required": [
````

- [ ] **Step 5: Copy the schema to the website, and see the tests pass**

`task crd:gen` also copies the schemas that editors download.

```bash
task crd:gen
go test ./internal/factory/config ./internal/factory/fence ./internal/factory/mergepolicy ./internal/factory/repofiles -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory schemas website/static/schemas
git commit -m "feat(factory): read a repository's choice of workflow"
```

## Task 2: Its tasks run it

**Files:**
- Create: `internal/app/factory_workflow.go`
- Modify: `internal/factory/config/config.go`, `internal/factory/config/workflows.go`, `internal/factory/config/workflowchoice.go`, `internal/app/factory.go`, `internal/app/factory_status.go`, `internal/app/factory_repos.go`, `internal/factory/repofiles/tracker.go`, `internal/factory/fmetrics/fmetrics.go`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/reference/metrics.md`, `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`
- Test: `internal/factory/config/workflowchoice_test.go`, `internal/app/factory_workflow_test.go` (new), `internal/factory/fmetrics/fmetrics_test.go`

**Interfaces:**
- Consumes: `config.ParseWorkflowChoice`, `(*Config).WithWorkflowChoice` (task 1), `fence.Fence`, `repofiles.Tracker`, `config.Live.Prepare`
- Produces:
  - `config.ReadWorkflowChoice(file []byte) (WorkflowChoice, error)`: the block of a whole file, a zero value for a file without one
  - `(*config.Config).SetWorkflowSource(source func(repository string) (WorkflowChoice, bool))`
  - `config.RepositoryWorkflow.DefaultFrom string`: the file that chose `Default`, never a key of the config
  - `type workflowChoices struct` in `internal/app`, with `of`, `read` and `drop`; `followOwnFile(f *fence.Fence, files *repofiles.Tracker, choices *workflowChoices)`
  - `repofiles.FileWorkflow`, `"workflow"`: a value of the metrics' `file` label

- [ ] **Step 1: Write the failing tests**

`TestARestartKeepsTheLastGoodChoice` is the one a first version misses: the status must go on naming the last file whose block was good, or a restart finds only the broken one.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/app/factory_workflow_test.go
@@ -0,0 +1,149 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"context"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"sigs.k8s.io/controller-runtime/pkg/client/fake"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repofiles"
+	"github.com/Smana/maku/internal/factory/repopath"
+	"github.com/Smana/maku/internal/runwatch"
+)
+
+// ownFile is a factory that serves o/r, whose file on GitHub is body: "" is no file.
+type ownFile struct {
+	body    string
+	live    *config.Live
+	fence   *fence.Fence
+	files   *repofiles.Tracker
+	choices *workflowChoices
+}
+
+func newOwnFile() *ownFile {
+	o := &ownFile{files: &repofiles.Tracker{}}
+	c := repos("o/r")
+	c.HarnessProfiles, _, _ = config.ShippedWorkflows()
+	o.live = config.NewLive(c)
+	o.choices = &workflowChoices{cfg: o.live}
+	o.live.Prepare(func(c *config.Config) { c.SetWorkflowSource(o.choices.of) })
+	o.fence = &fence.Fence{Name: "aws-0", Repositories: func() []string { return []string{"o/r"} }, Stale: time.Hour, Now: time.Now,
+		Read: func(context.Context, string) (string, []byte, bool, error) {
+			return repopath.File, []byte(o.body), o.body != "", nil
+		}}
+	followOwnFile(o.fence, o.files, o.choices)
+	return o
+}
+
+// runs is the workflow o/r's next task takes.
+func (o *ownFile) runs() string { return o.live.Current().RepositoryFor("o/r").DefaultWorkflow() }
+
+func TestARepositorysOwnFileChoosesItsWorkflow(t *testing.T) {
+	o := newOwnFile()
+	for _, step := range []struct{ what, body, runs, fault string }{
+		{"no block", "factory: aws-0\n", "standard", ""},
+		{"careful", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
+		{"an unknown workflow keeps the last good block", "factory: aws-0\nworkflow: {default: thorough}\n", "careful",
+			`workflow.default "thorough" is not one of this factory's workflows: careful, quick, standard`},
+		{"so does a key of the platform's", "factory: aws-0\nworkflow: {default: quick, budget: light}\n", "careful",
+			"workflow.budget is the platform's"},
+		{"quick", "factory: aws-0\nworkflow: {default: quick}\n", "quick", ""},
+		{"the block is removed", "factory: aws-0\n", "standard", ""},
+		{"a fault with nothing before it", "factory: aws-0\nworkflow: [careful]\n", "standard", "workflow: expected a mapping"},
+		{"careful again", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
+		{"a file that is not read keeps it", "factory: aws-0\nworkflow: {default: quick\n", "careful", "fence: not YAML"},
+		{"another factory's", "factory: gcp-0\nworkflow: {default: careful}\n", "standard", ""},
+		{"careful once more", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
+		{"no file", "", "standard", ""},
+	} {
+		o.body = step.body
+		if err := o.fence.Refresh(t.Context()); err != nil {
+			t.Fatal(err)
+		}
+		if got := o.runs(); got != step.runs {
+			t.Fatalf("%s: runs %s, want %s", step.what, got, step.runs)
+		}
+		var faults []string
+		for _, e := range o.files.Invalid("o/r") {
+			faults = append(faults, e.Message)
+		}
+		if (step.fault == "") != (len(faults) == 0) || !slices.ContainsFunc(append(faults, ""), func(s string) bool { return strings.Contains(s, step.fault) }) {
+			t.Fatalf("%s: faults %q, want %q", step.what, faults, step.fault)
+		}
+		if owned := o.fence.Owned("o/r"); owned != (step.body != "" && !strings.Contains(step.body, "gcp-0")) {
+			t.Fatalf("%s: owned %v", step.what, owned)
+		}
+	}
+}
+
+// The platform stops defining the workflow a repository chose: its own setting applies at once, and the
+// next read of the file says so.
+func TestAChoiceThePlatformNoLongerOffers(t *testing.T) {
+	o := newOwnFile()
+	o.body = "factory: aws-0\nworkflow: {default: careful}\n"
+	if err := o.fence.Refresh(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	next := repos("o/r")
+	next.Hash = "next"
+	next.HarnessProfiles, _, _ = config.ShippedWorkflows()
+	delete(next.HarnessProfiles, "careful")
+	o.live.Publish(next)
+	if got := o.runs(); got != "standard" {
+		t.Fatalf("runs %s, which this factory has not", got)
+	}
+	if err := o.fence.Refresh(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	if f := o.files.Invalid("o/r"); len(f) != 1 || f[0].Category != repofiles.FileWorkflow || !strings.Contains(f[0].Message, `"careful" is not one of`) {
+		t.Fatalf("faults %+v", f)
+	}
+}
+
+// A restart while the block has a fault goes on with the last good one: the status names the last file whose
+// block was good, and the start reads it again.
+func TestARestartKeepsTheLastGoodChoice(t *testing.T) {
+	good, bad := "factory: aws-0\nworkflow: {default: careful}\n", "factory: aws-0\nworkflow: {default: thorough}\n"
+	before := newOwnFile()
+	for _, before.body = range []string{good, bad} {
+		if err := before.fence.Refresh(t.Context()); err != nil {
+			t.Fatal(err)
+		}
+	}
+	kept, ok := before.files.LastValid("o/r", repopath.File)
+	if !ok || kept.BlobSHA != repofiles.BlobSHA([]byte(good)) {
+		t.Fatalf("the status names %+v, want the last good file", kept)
+	}
+
+	sch, err := factoryScheme(runwatch.DefaultKind)
+	if err != nil {
+		t.Fatal(err)
+	}
+	repo := &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: "O/r"},
+		Status: factoryv1.RepositoryStatus{Config: &factoryv1.RepositoryConfigStatus{LastValid: []factoryv1.LastValidFile{{Path: kept.Path, BlobSHA: kept.BlobSHA}}}}}
+	after := newOwnFile()
+	after.body = bad
+	blob := func(_ context.Context, repository, sha string) ([]byte, error) {
+		if repository != "O/r" || sha != kept.BlobSHA {
+			t.Fatalf("asked for %s of %s", sha, repository)
+		}
+		return []byte(good), nil
+	}
+	seedLastValidFromRepositories(t.Context(), fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).Build(), "ns",
+		after.files, after.fence, nil, after.choices, blob, nil)
+	if err := after.fence.Refresh(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	if got := after.runs(); got != "careful" {
+		t.Fatalf("after the restart it runs %s, want careful", got)
+	}
+}
--- a/internal/factory/config/workflowchoice_test.go
+++ b/internal/factory/config/workflowchoice_test.go
@@ -7,6 +7,28 @@ import (
 	"testing"
 )
 
+func TestReadWorkflowChoice(t *testing.T) {
+	for name, tc := range map[string]struct {
+		file string
+		want WorkflowChoice
+		err  string
+	}{
+		"no block":      {"factory: aws-0\n", WorkflowChoice{}, ""},
+		"an empty one":  {"factory: aws-0\nworkflow: {}\n", WorkflowChoice{}, ""},
+		"a choice":      {"factory: aws-0\nworkflow:\n  default: careful\n  planGate: ask\n", WorkflowChoice{Default: "careful", PlanGate: "ask"}, ""},
+		"nothing there": {"factory: aws-0\nworkflow:\n", WorkflowChoice{}, "workflow: expected a mapping"},
+		"a fault":       {"factory: aws-0\nworkflow: {tier: deep}\n", WorkflowChoice{}, "workflow.tier is not one of default, testFirst, planGate"},
+		"said twice":    {"factory: aws-0\nworkflow: {default: quick, default: careful}\n", WorkflowChoice{}, "workflow: "},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got, err := ReadWorkflowChoice([]byte(tc.file))
+			if got != tc.want || (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
+				t.Fatalf("read %+v, %v, want %+v and %q", got, err, tc.want, tc.err)
+			}
+		})
+	}
+}
+
 func TestParseWorkflowChoice(t *testing.T) {
 	w, err := ParseWorkflowChoice([]byte(`{"default": "careful", "testFirst": false, "planGate": "ask"}`))
 	if err != nil {
@@ -106,3 +128,44 @@ func TestAChoiceKeepsWhatItLeavesOut(t *testing.T) {
 		t.Fatalf("the config itself was written: %+v", p.Workflow)
 	}
 }
+
+// A repository's own choice is what its tasks run, until the platform stops offering it.
+func TestTasksRunTheRepositorysChoice(t *testing.T) {
+	c := chooser(t)
+	choices := map[string]WorkflowChoice{}
+	c.SetWorkflowSource(func(repository string) (WorkflowChoice, bool) {
+		w, ok := choices[repository]
+		return w, ok
+	})
+	for _, step := range []struct {
+		what   string
+		choice WorkflowChoice
+		runs   string
+		from   string
+		tier   string // what one task may spend
+	}{
+		{"nothing chosen", WorkflowChoice{}, "standard", "", "standard"},
+		{"careful", WorkflowChoice{Default: "careful", File: ".github/maku.yaml"}, "careful", ".github/maku.yaml", "frontier"},
+		{"only its plans", WorkflowChoice{PlanGate: "auto", File: ".github/maku.yaml"}, "standard", "", "standard"},
+		{"a workflow that is gone", WorkflowChoice{Default: "thorough", PlanGate: "auto", File: ".github/maku.yaml"}, "standard", "", "standard"},
+	} {
+		choices["Smana/plain"] = step.choice
+		r := c.RepositoryFor("smana/PLAIN")
+		tier := c.TaskTier(r, r.DefaultWorkflow(), "standard")
+		if r.DefaultWorkflow() != step.runs || r.Workflow.DefaultFrom != step.from || tier != step.tier {
+			t.Fatalf("%s: runs %s from %q at the %s budget, want %s from %q at %s",
+				step.what, r.DefaultWorkflow(), r.Workflow.DefaultFrom, tier, step.runs, step.from, step.tier)
+		}
+		if gate := r.Workflow.PlanGate; (gate == "auto") != (step.what == "only its plans") {
+			t.Fatalf("%s: plans are %q", step.what, gate)
+		}
+		if other := c.RepositoryFor("Smana/tests"); other.DefaultWorkflow() != "standard" || other.Workflow.DefaultFrom != "" {
+			t.Fatalf("%s: another repository runs %s", step.what, other.DefaultWorkflow())
+		}
+	}
+	for _, r := range c.Repositories {
+		if r.Workflow.Default != "" || r.Workflow.DefaultFrom != "" {
+			t.Fatalf("the config itself was written: %+v", r.Workflow)
+		}
+	}
+}
--- a/internal/factory/fmetrics/fmetrics_test.go
+++ b/internal/factory/fmetrics/fmetrics_test.go
@@ -780,6 +780,7 @@ func TestConfigInvalidAndFallbackMetrics(t *testing.T) {
 	s.ListRepositories("Smana/a")
 	s.ConfigInvalid(ctx, "Smana/a", "fence", true)
 	s.ConfigInvalid(ctx, "Smana/a", "checks", false)
+	s.ConfigInvalid(ctx, "Smana/a", "workflow", true)
 	s.ConfigInvalid(ctx, "Smana/a", "bogus", true)
 	s.ConfigFallback(ctx, "fence")
 	s.ConfigFallback(ctx, "steering")
@@ -788,6 +789,7 @@ func TestConfigInvalidAndFallbackMetrics(t *testing.T) {
 	for _, want := range []string{
 		`maku_factory_repository_config_invalid{file="fence",repository="Smana/a"} 1`,
 		`maku_factory_repository_config_invalid{file="checks",repository="Smana/a"} 0`,
+		`maku_factory_repository_config_invalid{file="workflow",repository="Smana/a"} 1`,
 		`maku_factory_config_fallbacks_total{file="fence"} 1`,
 		`maku_factory_config_fallbacks_total{file="steering"} 1`,
 	} {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config ./internal/app ./internal/factory/fmetrics -run 'Choice|Choose|TestARepositorysOwnFile|TestARestartKeeps|TestConfigInvalid' -count=1
```

Expected: two builds fail, with `undefined: ReadWorkflowChoice`, `c.SetWorkflowSource undefined` and `undefined: workflowChoices`.

- [ ] **Step 3: Lay the choice over the platform's settings**

The list is copied only when a repository chose something, because every task reads it many times. A choice the platform no longer offers leaves the platform's settings whole, at once: the next read of the file reports it.

````diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -217,6 +217,8 @@ type Config struct {
 	Warnings []string `json:"-"`
 	// classSource is a cut-over repository's classes (SetClassSource).
 	classSource func(repository string) (map[string]Class, bool)
+	// workflowSource is each repository's own choice of workflow (SetWorkflowSource).
+	workflowSource func(repository string) (WorkflowChoice, bool)
 	// privateRefused reports a private repository whose acknowledgement is absent (SetPrivateRefused).
 	privateRefused func(repository string) bool
 	// configDir is the directory containing the config file (for loading role briefs, WR11).
@@ -539,8 +541,9 @@ func (r *Repository) AnyLive() bool {
 	return false
 }
 
-// Repos is the repository list, each cut-over repository's classes read from its source.
-func (c *Config) Repos() []Repository { return c.withSource(c.Repositories) }
+// Repos is the repository list, each cut-over repository's classes read from its source, and each
+// repository's own choice of workflow over the platform's.
+func (c *Config) Repos() []Repository { return c.withChoices(c.withSource(c.Repositories)) }
 
 // withSource is rs with each cut-over repository's classes read from the source, on a copy: the
 // config itself is never written. Without a cut-over repository it is rs.
--- a/internal/factory/config/workflowchoice.go
+++ b/internal/factory/config/workflowchoice.go
@@ -9,6 +9,8 @@ import (
 	"maps"
 	"slices"
 	"strings"
+
+	"sigs.k8s.io/yaml"
 )
 
 // WorkflowChoice is a repository's own say in its workflow: the workflow block of the .github/maku.yaml on
@@ -29,6 +31,23 @@ type WorkflowChoice struct {
 // task may spend, or how the platform runs its queue.
 var platformOnly = []string{"addStages", "budget", "planGateHours", "small", "stepUp"}
 
+// ReadWorkflowChoice reads the workflow block of a repository's file: nothing for a file that has none.
+func ReadWorkflowChoice(file []byte) (WorkflowChoice, error) {
+	j, err := yaml.YAMLToJSONStrict(file)
+	if err != nil {
+		return WorkflowChoice{}, fmt.Errorf("workflow: the file is not YAML: %w", err)
+	}
+	var root map[string]json.RawMessage
+	if err := json.Unmarshal(j, &root); err != nil {
+		return WorkflowChoice{}, errors.New("workflow: the file is not a mapping")
+	}
+	block, ok := root["workflow"]
+	if !ok {
+		return WorkflowChoice{}, nil
+	}
+	return ParseWorkflowChoice(block)
+}
+
 // ParseWorkflowChoice reads the block strictly. It checks the shape: whether this factory offers what the
 // block asks for is WithWorkflowChoice's.
 func ParseWorkflowChoice(block []byte) (WorkflowChoice, error) {
@@ -71,7 +90,7 @@ func (c *Config) choose(r Repository, w WorkflowChoice) (Repository, error) {
 			names := slices.DeleteFunc(slices.Sorted(maps.Keys(c.HarnessProfiles)), func(n string) bool { return !c.IsWorkflow(n) })
 			return Repository{}, fmt.Errorf("workflow.default %q is not one of this factory's workflows: %s", w.Default, strings.Join(names, ", "))
 		}
-		r.Workflow.Default = w.Default
+		r.Workflow.Default, r.Workflow.DefaultFrom = w.Default, w.File
 	}
 	if w.TestFirst != nil {
 		r.Workflow.TestFirst = *w.TestFirst
@@ -87,3 +106,34 @@ func (c *Config) choose(r Repository, w WorkflowChoice) (Repository, error) {
 	}
 	return r, nil
 }
+
+// SetWorkflowSource makes source each repository's own choice of workflow (WS3): Repos and RepositoryFor return
+// it over the platform's settings, so every reader reads one answer. The binary sets it on every config before it
+// is published, as it does SetClassSource.
+func (c *Config) SetWorkflowSource(source func(repository string) (WorkflowChoice, bool)) {
+	c.workflowSource = source
+}
+
+// withChoices is rs with each repository's own choice taken, on a copy. A choice this config does not offer, as
+// after a publish that removes a workflow, leaves the platform's settings whole.
+func (c *Config) withChoices(rs []Repository) []Repository {
+	if c.workflowSource == nil {
+		return rs
+	}
+	out, copied := rs, false
+	for i := range rs {
+		w, ok := c.workflowSource(rs[i].Name)
+		if !ok {
+			continue
+		}
+		r, err := c.choose(rs[i], w)
+		if err != nil {
+			continue
+		}
+		if !copied {
+			out, copied = slices.Clone(rs), true
+		}
+		out[i] = r
+	}
+	return out
+}
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -207,6 +207,8 @@ type RepositoryWorkflow struct {
 	// Default is the workflow a task runs when nothing else names one; unset is standard.
 	// +kubebuilder:validation:MaxLength=253
 	Default string `json:"default,omitempty"`
+	// DefaultFrom is the repository's own file when that file chose Default, never a key of the config.
+	DefaultFrom string `json:"-"`
 	// TestFirst starts every public task whose workflow's row sets tests with a tester run that
 	// writes the failing tests first (v3 feature 4, TF1); needs merge.contractCheck.
 	TestFirst bool `json:"testFirst,omitempty"`
````

- [ ] **Step 4: Read it from the repository's file**

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -517,19 +517,14 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 			m.ForgetPolicyDivergence(repo)
 		}
 	}
-	fenced.OnValid = func(ctx context.Context, repo string, body []byte) {
-		configFiles.RecordValid(ctx, repo, repofiles.FileFence, fenced.File(repo), repofiles.BlobSHA(body), "")
-	}
-	fenced.OnInvalid = func(ctx context.Context, repo string, _ []byte, err error, fallback bool) {
-		configFiles.RecordInvalid(ctx, repo, repofiles.FileFence, fenced.File(repo), err.Error(), fallback)
-	}
-	fenced.OnDisowned = func(ctx context.Context, repo string) {
-		configFiles.RecordAbsent(ctx, repo, repofiles.FileFence, fenced.File(repo))
-	}
+	choices := &workflowChoices{cfg: live}
+	live.Prepare(func(c *config.Config) { c.SetWorkflowSource(choices.of) }) // every published config
+	followOwnFile(fenced, configFiles, choices)
 	fenced.OnForget = func(_ context.Context, repo string) {
 		m.ForgetRepository(repo)
 		privateCode.Forget(repo)
 		configFiles.Forget(repo)
+		choices.drop(repo)
 	}
 	// Stages 1, 3 and 5 (merge policy): observed and compared, each merge decision decided again
 	// under it, and its approval subset's grants consulted there. Stage 4: a cut-over repository
@@ -558,7 +553,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 			authority = w.Authority
 		}
 	}
-	seedLastValidFromRepositories(ctx, mgr.GetAPIReader(), ns, configFiles, fenced, policyWatch, conns, log)
+	seedLastValidFromRepositories(ctx, mgr.GetAPIReader(), ns, configFiles, fenced, policyWatch, choices, conns.blob, log)
 	// The api intake and factory/publish scan what they publish, and both fail closed without it;
 	// the hardening shadow pass scans with it too (T3).
 	redactor, err := redact.New()
--- a/internal/app/factory_repos.go
+++ b/internal/app/factory_repos.go
@@ -233,6 +233,15 @@ func (c *repoConns) get(name string) (repoConn, bool) {
 	return rc, ok
 }
 
+// blob is the file sha of repository, nil when the repository is not wired.
+func (c *repoConns) blob(ctx context.Context, repository, sha string) ([]byte, error) {
+	rc, ok := c.get(repository)
+	if !ok || rc.gh == nil {
+		return nil, nil
+	}
+	return rc.gh.Blob(ctx, sha)
+}
+
 // all is every served connection, a snapshot.
 func (c *repoConns) all() []repoConn {
 	c.mu.RLock()
new file mode 100644
--- /dev/null
+++ b/internal/app/factory_workflow.go
@@ -0,0 +1,85 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"context"
+	"strings"
+	"sync"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repofiles"
+)
+
+// workflowChoices holds each repository's own say in its workflow (WS3), as its file on the default branch gives
+// it. Every replica reads the files, so each holds its own, and every published config reads it
+// (config.SetWorkflowSource).
+type workflowChoices struct {
+	cfg *config.Live
+
+	mu sync.RWMutex
+	by map[string]config.WorkflowChoice // lowercased repository -> its last good block
+}
+
+// of is repository's choice; false leaves every setting to the platform.
+func (w *workflowChoices) of(repository string) (config.WorkflowChoice, bool) {
+	w.mu.RLock()
+	defer w.mu.RUnlock()
+	c, ok := w.by[strings.ToLower(repository)]
+	return c, ok
+}
+
+// read takes the workflow block of repository's file, whose name is path. A block with a fault is the error, and
+// the last good one stays.
+func (w *workflowChoices) read(repository, path string, file []byte) error {
+	choice, err := config.ReadWorkflowChoice(file)
+	if err != nil {
+		return err
+	}
+	if choice == (config.WorkflowChoice{}) {
+		w.drop(repository)
+		return nil
+	}
+	if _, err := w.cfg.Current().WithWorkflowChoice(repository, choice); err != nil {
+		return err
+	}
+	choice.File = path
+	w.mu.Lock()
+	defer w.mu.Unlock()
+	if w.by == nil {
+		w.by = map[string]config.WorkflowChoice{}
+	}
+	w.by[strings.ToLower(repository)] = choice
+	return nil
+}
+
+// drop leaves repository's workflow to the platform.
+func (w *workflowChoices) drop(repository string) {
+	w.mu.Lock()
+	defer w.mu.Unlock()
+	delete(w.by, strings.ToLower(repository))
+}
+
+// followOwnFile has f's reads of each repository's file recorded in files, and its workflow block in choices.
+func followOwnFile(f *fence.Fence, files *repofiles.Tracker, choices *workflowChoices) {
+	f.OnValid = func(ctx context.Context, repo string, body []byte) {
+		path, sha := f.File(repo), repofiles.BlobSHA(body)
+		if err := choices.read(repo, path, body); err != nil {
+			_, kept := choices.of(repo)
+			files.RecordInvalid(ctx, repo, repofiles.FileWorkflow, path, err.Error(), kept)
+			// Only clear sha when a prior valid file already exists; a first-read invalid workflow
+			// must still record its fence blob so restarts do not lose fence ownership.
+			if _, had := files.LastValid(repo, path); kept || had {
+				sha = ""
+			}
+		} else {
+			files.RecordValid(ctx, repo, repofiles.FileWorkflow, path, "", "")
+		}
+		files.RecordValid(ctx, repo, repofiles.FileFence, path, sha, "")
+	}
+	f.OnInvalid = func(ctx context.Context, repo string, _ []byte, err error, fallback bool) {
+		files.RecordInvalid(ctx, repo, repofiles.FileFence, f.File(repo), err.Error(), fallback)
+	}
+	f.OnDisowned = func(ctx context.Context, repo string) {
+		choices.drop(repo)
+		files.RecordAbsent(ctx, repo, repofiles.FileWorkflow, f.File(repo))
+		files.RecordAbsent(ctx, repo, repofiles.FileFence, f.File(repo))
+	}
+}
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -994,14 +994,14 @@ func (s *Set) ConfigCheck(ctx context.Context, outcome string) {
 
 func validConfigFile(file string) bool {
 	switch file {
-	case "fence", "merge", "steering", "upkeep", "checks":
+	case "fence", "workflow", "merge", "steering", "upkeep", "checks":
 		return true
 	}
 	return false
 }
 
 // ConfigInvalid records whether a repository's default-branch config file category is currently
-// invalid (1) or valid (0), by closed file category: fence, merge, steering, upkeep or checks (D6).
+// invalid (1) or valid (0), by closed file category: fence, workflow, merge, steering, upkeep or checks (D6).
 func (s *Set) ConfigInvalid(_ context.Context, repository, file string, invalid bool) {
 	if s == nil || !validConfigFile(file) {
 		return
--- a/internal/factory/repofiles/tracker.go
+++ b/internal/factory/repofiles/tracker.go
@@ -22,6 +22,7 @@ import (
 // agent_factory_config_fallbacks_total (Observability).
 const (
 	FileFence    = "fence"
+	FileWorkflow = "workflow"
 	FileMerge    = "merge"
 	FileSteering = "steering"
 	FileUpkeep   = "upkeep"
````

- [ ] **Step 5: Read the last good file again at a start**

The last good file was read at a start only for the merge policy. Now the workflow needs it too, whatever the merge policy's stage is.

````diff
--- a/internal/app/factory_status.go
+++ b/internal/app/factory_status.go
@@ -191,10 +191,10 @@ func listRepositories(ctx context.Context, r client.Reader, ns string, first tim
 }
 
 // seedLastValidFromRepositories restores persisted Repository.status.config.lastValid[] entries
-// at startup so a restart keeps the last valid fence, merge policy, steering, upkeep, and checks
-// revisions (D6).
-func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns string,
-	tracker *repofiles.Tracker, fenced *fence.Fence, w *mergepolicy.Watch, conns *repoConns, log *slog.Logger) {
+// at startup so a restart keeps the last valid fence, merge policy, choice of workflow, steering, upkeep,
+// and checks revisions (D6). blob reads one file of a repository, nil when the repository is not wired.
+func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns string, tracker *repofiles.Tracker, fenced *fence.Fence,
+	w *mergepolicy.Watch, choices *workflowChoices, blob func(ctx context.Context, repository, sha string) ([]byte, error), log *slog.Logger) {
 	if r == nil || tracker == nil {
 		return
 	}
@@ -211,7 +211,7 @@ func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns stri
 			continue
 		}
 		entries := make([]repofiles.LastValid, 0, len(repo.Status.Config.LastValid))
-		var fenceBlobSHA string
+		var fencePath, fenceBlobSHA string
 		for _, lv := range repo.Status.Config.LastValid {
 			e := repofiles.LastValid{
 				Path:    lv.Path,
@@ -223,20 +223,25 @@ func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns stri
 			}
 			entries = append(entries, e)
 			if repopath.IsFile(lv.Path) {
-				fenceBlobSHA = lv.BlobSHA
+				fencePath, fenceBlobSHA = lv.Path, lv.BlobSHA
 			}
 		}
 		tracker.Seed(repo.Spec.Repository, entries)
 		if fenceBlobSHA != "" && fenced != nil {
 			fenced.SeedLastValid(repo.Spec.Repository)
-			if w != nil && conns != nil {
-				if c, ok := conns.get(repo.Spec.Repository); ok && c.gh != nil {
-					if raw, err := c.gh.Blob(ctx, fenceBlobSHA); err == nil {
-						w.SeedValid(ctx, repo.Spec.Repository, raw)
-					} else if log != nil {
-						log.Warn("config fallback: last valid fence blob not read for merge policy seed",
-							"repository", repo.Spec.Repository, "sha", fenceBlobSHA, "error", err)
-					}
+			switch raw, err := blob(ctx, repo.Spec.Repository, fenceBlobSHA); {
+			case err != nil:
+				if log != nil {
+					log.Warn("config fallback: last valid fence blob not read",
+						"repository", repo.Spec.Repository, "sha", fenceBlobSHA, "error", err)
+				}
+			case raw != nil:
+				if w != nil {
+					w.SeedValid(ctx, repo.Spec.Repository, raw)
+				}
+				if err := choices.read(repo.Spec.Repository, fencePath, raw); err != nil && log != nil {
+					log.Warn("config fallback: the last valid choice of workflow is not taken",
+						"repository", repo.Spec.Repository, "sha", fenceBlobSHA, "error", err)
 				}
 			}
 		}
````

- [ ] **Step 6: See them pass**

```bash
go test ./internal/factory/config ./internal/factory/fence ./internal/factory/repofiles ./internal/factory/fmetrics -count=1
go test ./internal/app -run 'TestARepositorysOwnFile|TestAChoiceThePlatform|TestARestartKeeps|Policy|Seed' -count=1
```

- [ ] **Step 7: Write the reader pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -154,7 +154,7 @@ Reviewers run on the opposite tier (`standard` after `frontier`, `frontier` othe
 
 When a workflow enables `ask` (on by default in `quick`, `standard`, and `careful`), triage checks deterministically before starting any run that an issue states an acceptance check (`## Acceptance`, or an `Acceptance:` label, plain or bold, with text on its line or a list or paragraph on the lines after it). Issues without one bounce immediately to `Escalated` (`needs_author`) with `factory/needs-author` and zero runs started. The task's room is made at that bounce, so the question is listed by `maku needs` and the web inbox, and `maku answer` and `maku cancel` reach it as well as the issue; upkeep routines and confirmed intake plans that already settled acceptance proceed unasked, and `/factory retry` proceeds as assumed without re-asking (a `plan-first` task shows a plan for approval first).
 
-Triage selects the workflow by first match: (1) a maintainer's pin, (2) task source (`quick` for reverts and oracle findings; a bound `Routine`'s `workflow` for routines; `none` for adopted PRs), or (3) `Repository.spec.workflow.default` (`standard` if unset), recording `status.profile.source` and hashing unpinned default-path tasks into `control` (`evaluation.controlPercent`) or `treatment` cohorts for live cost/merge-rate evaluation. Triage also sets the predicted merge class (`routine.oracleClass`, maintainer-sponsored `spec.intake.class`, origin class, or `review`; `class:<name>` issue labels are ignored with a one-time notice).
+Triage selects the workflow by first match: (1) a maintainer's pin, (2) task source (`quick` for reverts and oracle findings; a bound `Routine`'s `workflow` for routines; `none` for adopted PRs), (3) the repository's own choice in `.github/maku.yaml` ([a repository picks its workflow]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}})), or (4) `Repository.spec.workflow.default` (`standard` if unset), recording `status.profile.source` and hashing unpinned default-path tasks into `control` (`evaluation.controlPercent`) or `treatment` cohorts for live cost/merge-rate evaluation. Triage also sets the predicted merge class (`routine.oracleClass`, maintainer-sponsored `spec.intake.class`, origin class, or `review`; `class:<name>` issue labels are ignored with a one-time notice).
 
 After selecting the workflow, triage applies `MergePolicy` `requires` stages for the predicted class and for every class matched by the paths in the issue's `## Files` section (narrating which class and path added a stage; a required `plan` runs the scoper first and waits at the plan gate unless `workflow.planGate` is `auto`). On the first pull request diff, a late `review` requirement is still added in place, while `plan`, `tests` and `judge` requirements first seen on the diff are recorded unmet rather than requeued backwards so the merge gate hands the pull request to a maintainer with `required_stage_missing`.
 
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -45,6 +45,7 @@ a cluster.
 - [Stable releases](#stable-releases)
 - [How an upgrade runs](#upgrade-flow)
 - [Coordination is gone](#coordination-removed)
+- [A repository picks its workflow](#repository-workflow)
 - [A shipped workflow keeps what you leave out](#shipped-workflow-keys)
 - [Recommendations and five new advice migrations](#recommendations)
 - [Declared checks run in every workflow](#declared-checks)
@@ -170,6 +171,16 @@ kubectl get tasks.maku.ogenki.io -A -o json |
 | A final check across the repositories | An ordinary last issue, started once the others are merged |
 | `maku coordination checkout <parent>` | `gh pr checkout <number>` in each repository |
 
+## A repository picks its workflow {#repository-workflow}
+
+A repository can now choose among the platform's workflows in its own `.github/maku.yaml`
+([how]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}})). Nothing changes until one does.
+
+- **Upgrade the factory first.** An older one does not know the `workflow` key: it goes on owning the repository, and
+  stops its automatic merges until the key is gone or the factory is upgraded.
+- **Whoever can merge in a repository can now raise what its tasks may spend**: with `default: careful`, from $5.10 to
+  $13.60 a task. To keep the limit, set `spec.workflow.budget: standard` on its `Repository` before you upgrade.
+
 ## A shipped workflow keeps what you leave out {#shipped-workflow-keys}
 
 An entry named `quick`, `standard` or `careful` that writes only some keys now takes the others from the
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -84,7 +84,7 @@ Each `repositories` entry:
 | `classes` | `<name>: {live, shadow, author: {adopt: {logins, branches}}, releaseAgeCheck, allowedFiles, protectedFiles, modifyOnly, maxPatchFiles, maxModifiedLines, diffShape, proof: {kind: rendered, check, workflow, allow}, holdoutChecks, requires, oracle: {probe: dead-links, workflow, maxFindings ≤ 16}, maxPerDay, monitor: {oracleRuns, flux: {source, within}, followUpWindow}}`; `requires` names up to 4 stages (`plan`, `tests`, `judge`, `review`) added to any workflow touching the class's paths and never removes a stage (`tests` requires `tests.paths` and `merge.contractCheck`, else the gate hands off as `required_stage_missing`); `oracle` needs `holdoutChecks`, `diffShape: links-only`, `modifyOnly: true`, a non-empty `allowedFiles`, and, when `maxModifiedLines` is set, `maxModifiedLines >= 2 x oracle.maxFindings` (a retarget changes two lines); `live` and `shadow` never both; every `live` or `shadow` class needs `allowedFiles` or `diffShape`; `allowedFiles` patterns anchored `^…$`; `author.adopt` and the semver shapes: see [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}); `docs-links` holds `diffShape: links-only` built in; class names `review` and `skill` (reserved for skill requests) and workflow fields (`checks`, `testFirst`, `harness`, `harnessAllowed`, `escalation`) are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})); see [merge policies]({{< relref "/docs/reference/merge-policies.md#a-binding" >}}) | Required when not served from a `Repository` |
 | `checks` | `{egress: [profiles]}`: what a run of a repository that declares checks requests beyond `github`, at most 4 of `pypi`, `npm`, `golang`, `crates`, `maven` (Maven Central and Gradle's plugin portal and distributions, for the Maven and Gradle wrappers), plus `mise-java.jdx.dev` during the install only, `node` (`nodejs.org` and `unofficial-builds.nodejs.org`, where `mise` installs precompiled glibc and musl Node binaries). The repository's `.github/agent-checks.yaml` never names egress | None: github only |
 | `merge` | `requiredChecks`, `verifyChecks`, `leakScanCheck` (in both lists), `contractCheck` (the job that runs a task's test contract: not one of `requiredChecks`, and set whenever the repository sets `workflow.testFirst`), `policyBotLogin` (required with `policyBot: true`), `policyBot` (true routes the gate through policy-bot, an opt-in; unset is false, so `maku/merge-gate` is the status branch protection requires, which needs `gateStatus`), `gateStatus` (posts the gate's verdict as the commit status `maku/merge-gate` on the pull request; unset is true; `demo` requires it), `configCheck` (controls the `maku/config` commit status on pull requests: `advisory`, the default when unset, posts only when a factory configuration file changes; `required` posts on every pull request head so a repository ruleset can require it), `mergerLogin` (bots), `autoRevert` (optional, false: on, the merger merges a green revert only at the head GitHub created), `paused` (optional `{reason}`: every automatic policy decision waits `paused`, approve-to-merge still works; remove it to resume), `maxPerDay` (the repository's auto-merges a day; unset inherits the guardrail's cap; `autoMergesPerDay` is refused), `fixRuns`, `checkReruns`, `verifyFor`, `revertWindow`, `awaitingCIFor`, `breaker: {window, maxReverts, maxFollowUps, recoverAfter}`, `approvalReuse` (`{sameFiles, ciFixPaths, maxLines, maxPushes}`, needs `approveToMerge`: carries a maintainer's approval of head A to a descendant head B when `sameFiles: true` and every path changed in A..B was already changed in base..A, or when a CI-fix run changed only paths matching a `ciFixPaths` RE2 pattern (a pattern that matches a gate path is refused); `maxLines` 1–400 caps the lines added and deleted in A..B, `maxPushes` 1–5 how often one approval carries; see [approval reuse]({{< relref "/docs/reference/merge-policies.md" >}})), `approveToMerge` (`awaitingCIFor` optional, 24h when omitted, `0s` for no bound; `maxFollowUps` and `recoverAfter` optional, 0 is off; `recoverAfter` below `window`; `approveToMerge` optional, false is off: on, a maintainer's `APPROVED` review of an agents pull request's current head arms the merger. It acts only when a class of any configured repository is live, shadow or monitored (factory-wide, as the merger key is): with none, the task hands off `merge_gate_off` before the approval is read) | Required |
-| `workflow` | `{default, testFirst, stepUp}`: `default` is the workflow a task runs when no label and no source names one (`standard` when unset; `none` is refused); `testFirst: true` starts every public task whose workflow's row sets `tests` with the tester and needs `merge.contractCheck`; `stepUp` (`auto`, `ask`, `off`; default `auto`) controls whether a failed task steps up automatically, waits with a deeper-run offer, or skips step-up | `standard`; no tester; `stepUp: auto` |
+| `workflow` | `{default, testFirst, stepUp}`: `default` is the workflow a task runs when no label and no source names one (`standard` when unset; `none` is refused); `testFirst: true` starts every public task whose workflow's row sets `tests` with the tester and needs `merge.contractCheck`; `stepUp` (`auto`, `ask`, `off`; default `auto`) controls whether a failed task steps up automatically, waits with a deeper-run offer, or skips step-up. The repository's own file may set `default`, `testFirst` and `planGate`, and [wins](#a-repository-picks-its-workflow) | `standard`; no tester; `stepUp: auto` |
 | `routines` | `[{name, mode, paused?, cron?, on?, repoPrompt?, skill?, workflow?, dataClass?, probeWorkflow?, probeArtifact?, probeFile?, probeAuthor?, oracleClass?, protectedPaths?, egress?, maxOpenPRs?, maxCostUSD?, cooldown?, maxFindings?, breaker?}]`; `mode` is `propose`, `draft`, `pr`, or `disabled`; binds a `Routine` ([The Routine CRD](#the-routine-crd)), tightening bounds only (`OverRoutine`, `MissingRef`, `DefinedTwice` against `schedules[]` or `agent-factory-routine-bindings`) | None; `repoPrompt` `true` |
 | `schedules` | Deprecated: still read, with a `Deprecated` condition on the `Repository`. Convert it to `routines` with `maku config migrate` | None |
 
@@ -245,14 +245,43 @@ factory: aws-0
 
 Every replica reads each listed repository's file at start and every 5 minutes, with the factory
 App. Absent, unparsable (the file names the factory with `factory: <name>`, and may also hold
-`mergePolicies` and a [`hardening`]({{< relref "/docs/concepts/hardening.md#the-repositorys-hardening-block" >}}) block, neither of which decides
-ownership) or naming another factory, the repository
+`mergePolicies`, a [`workflow`](#a-repository-picks-its-workflow) and a [`hardening`]({{< relref "/docs/concepts/hardening.md#the-repositorys-hardening-block" >}}) block, none of which
+decides ownership) or naming another factory, the repository
 gets no trigger-label or revert intake, no orphan scan, no routines or schedules, no RunLore issues
 (`409 repository_not_owned`), no API runs (`409 repository_not_owned`) and no merges (gate step
 `not_owned`, a human merges). Stop labels and the control issue still work. A read that fails keeps
 the last answer for 15 minutes, then the repository counts as not owned until a read succeeds.
 `maku_factory_repository_owned{repository}` shows the state.
 
+## A repository picks its workflow
+
+A repository chooses among the platform's workflows in its own file:
+
+```yaml
+# .github/maku.yaml
+factory: aws-0
+workflow:
+  default: careful   # one of the platform's workflows
+  testFirst: true    # public tasks write their tests before the code
+  planGate: auto     # a Plan first task does not wait for your approval
+```
+
+For each key, this file wins over the platform's `Repository` (`spec.workflow`). A maintainer's `workflow:` label
+still wins for one issue.
+
+| Key | Takes | Refused when |
+|---|---|---|
+| `default` | A workflow this factory defines | It defines none of that name |
+| `testFirst` | `true` or `false` | It is `true`, and the platform set no `merge.contractCheck` for the repository |
+| `planGate` | `ask` (the default: a Plan first task waits for your approval before any code) or `auto` | It is anything else |
+
+- **The money stays with the platform.** `budget`, `stepUp`, `planGateHours` and `small` are refused here. A
+  repository that picks `careful` still stops at the budget its `Repository` sets. Where the platform set none, a
+  task may spend what `careful` allows.
+- **It is live within five minutes of the merge.**
+- **A block with a fault keeps the last good one**, and never changes who owns the repository. The `Repository`'s
+  `ConfigValid` condition says what is wrong.
+
 ## Who may start work on a repository
 
 | Path | Bound to | GitHub check |
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -159,8 +159,8 @@ Exported by `maku-slack` on its ops port (`:9090`). Labels are closed sets only;
 | `maku_factory_intake_errors_total` | counter | `source`, `repository` | Failed intake polls or requests: `issue`, `runlore`, `schedule`, `api` |
 | `maku_factory_unserved_replies_total` | counter | `outcome` | Unserved-label poller outcomes: `replied`, `fence_missing`, `capped`, `error` |
 | `maku_factory_config_checks_total` | counter | `outcome` | `maku/config` pull request validation status outcomes: `success`, `failure`, `error` |
-| `maku_factory_repository_config_invalid` | gauge | `repository`, `file` | 1 while a default-branch repository config file (`fence`, `merge`, `steering`, `upkeep`, `checks`) is invalid and falling back to its last valid revision, else 0 |
-| `maku_factory_config_fallbacks_total` | counter | `file` | Uses of a last valid default-branch repository config file after validation failure, by `file` (`fence`, `merge`, `steering`, `upkeep`, `checks`) |
+| `maku_factory_repository_config_invalid` | gauge | `repository`, `file` | 1 while a default-branch repository config file (`fence`, `workflow`, `merge`, `steering`, `upkeep`, `checks`) is invalid and falling back to its last valid revision, else 0 |
+| `maku_factory_config_fallbacks_total` | counter | `file` | Uses of a last valid default-branch repository config file after validation failure, by `file` (`fence`, `workflow`, `merge`, `steering`, `upkeep`, `checks`) |
 | `maku_factory_label_events_truncated_total` | counter | `label` | Label polls that met the forge's event cap and left the label for the next poll |
 | `maku_factory_config_wire_errors_total` | counter | `repository` | Repositories a config publish listed that the factory could not wire (a GitHub App not installed, a merger key missing for a live or shadow class): not served until the minute's retry or a later publish wires them. The same at start: the factory logs `a repository is not wired yet` and serves the others |
 | `maku_factory_run_revocations_total` | counter | `reason`, `limit`, `principal` | Runs the factory revoked; `limit` when the run meter did it (below); `principal` the run's payer, or the key over for `budget-principal-shadow` |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 8: Commit**

```bash
git add internal/app internal/factory website/content/docs
git commit -m "feat(factory): a repository's tasks run the workflow its own file picks"
```

## Task 3: The pull request says what changes

**Files:**
- Modify: `internal/factory/reconciler/configcheck.go`, `internal/factory/repofiles/repofiles.go`, `internal/factory/config/workflows.go`, `internal/factory/catalogue/catalogue.go`, `website/content/docs/reference/config.md`
- Test: `internal/factory/reconciler/configcheck_test.go`

**Interfaces:**
- Consumes: `config.ReadWorkflowChoice` (task 2), `(*Config).WithWorkflowChoice` (task 1), `fence.Parse`
- Produces: `(*config.Config).DefaultCeilingUSD(r *Repository) float64`, in place of the catalogue's `ceilingOf`; `repofiles.ChangeWorkflow`, `"workflow_changed"`

- [ ] **Step 1: Write the failing test**

````diff
--- a/internal/factory/reconciler/configcheck_test.go
+++ b/internal/factory/reconciler/configcheck_test.go
@@ -3,6 +3,7 @@
 package reconciler
 
 import (
+	"cmp"
 	"context"
 	"errors"
 	"strings"
@@ -13,6 +14,7 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/forge/forgetest"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/redact"
 )
 
@@ -297,3 +299,78 @@ func TestConfigCheckStartRunsAndStopsOnCancel(t *testing.T) {
 		t.Fatalf("Start: %v", err)
 	}
 }
+
+// What a repository's own file does to its workflow is said on the pull request, with what a task may then spend (WS3).
+func TestConfigCheckSaysWhatAChoiceOfWorkflowChanges(t *testing.T) {
+	const names = "careful, quick, standard"
+	for name, tc := range map[string]struct {
+		now, head string
+		contract  string // the platform's merge.contractCheck
+		budget    string // and its workflow.budget
+		path      string // .github/maku.yaml when empty
+		want      string
+		refused   bool
+
+		factoryOnly bool // refused for what only the factory knows
+	}{
+		"careful": {head: "factory: aws-0\nworkflow: {default: careful}\n",
+			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."},
+		"careful, under the file's old name": {head: "factory: aws-0\nworkflow: {default: careful}\n", path: repopath.OldFile,
+			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."},
+		"back to the platform's": {now: "careful", head: "factory: aws-0\n",
+			want: "valid: Default workflow: careful to standard. A task may now spend up to $5.10 instead of $13.60."},
+		"another at the same price": {head: "factory: aws-0\nworkflow: {default: quick}\n", want: "valid: Default workflow: standard to quick."},
+		"tests first and no approval": {head: "factory: aws-0\nworkflow: {testFirst: true, planGate: auto}\n", contract: "Test contract",
+			want: "valid: Public tasks now write their tests first. A Plan first task no longer waits for your approval."},
+		"everything at once": {head: "factory: aws-0\nworkflow: {default: careful, testFirst: true, planGate: auto}\n", contract: "Test contract",
+			want: "valid: Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10. Public tasks now write their tests first.…"},
+		"careful, under the platform's budget": {head: "factory: aws-0\nworkflow: {default: careful}\n", budget: "standard",
+			want: "valid: Default workflow: standard to careful."},
+		"the choice it has already": {now: "careful", head: "factory: aws-0\nworkflow: {default: careful}\n", want: configCheckValid},
+		"beside another change": {head: "factory: aws-0\ncapabilities: [grafana-v1]\nworkflow: {default: quick}\n",
+			want: "valid: Default workflow: standard to quick."},
+		"a file that names another factory": {head: "factory: gcp-0\nworkflow: {default: thorough}\n", want: `valid: ownership moved from "aws-0" to "gcp-0"`},
+		"an unknown workflow": {head: "factory: aws-0\nworkflow: {default: thorough}\n", refused: true, factoryOnly: true,
+			want: `.github/maku.yaml: workflow.default "thorough" is not one of this factory's workflows: ` + names},
+		"tests first without the contract check": {head: "factory: aws-0\nworkflow: {testFirst: true}\n", refused: true, factoryOnly: true,
+			want: ".github/maku.yaml: workflow.testFirst needs merge.contractCheck, which only the platform sets"},
+		"the platform's budget": {head: "factory: aws-0\nworkflow: {budget: light}\n", refused: true,
+			want: ".github/maku.yaml: workflow.budget is the platform's"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			path := cmp.Or(tc.path, repopath.File)
+			f := forgetest.NewFake()
+			f.SetOpenPRs(forge.PRSummary{Number: 20, BaseRef: "main", BaseSHA: ccBaseSHA, HeadSHA: ccHeadSHA})
+			f.SetCompareFiles(ccBaseSHA, ccHeadSHA, forge.FilePatch{Path: path, Status: "modified"})
+			f.SetFileContentAt(ccBaseSHA, forge.FileContent{Path: path, Bytes: []byte("factory: aws-0\n")})
+			f.SetFileContentAt(ccHeadSHA, forge.FileContent{Path: path, Bytes: []byte(tc.head)})
+			cc, _ := newTestConfigChecker(f, config.ConfigCheckAdvisory, true, nil)
+			profiles, _, _ := config.ShippedWorkflows()
+			cfg := &config.Config{Factory: "aws-0", FactoryLogin: "maku-factory[bot]", HarnessProfiles: profiles,
+				Tiers:        map[string]config.Tier{"standard": {TaskUSD: 5.1}, "frontier": {TaskUSD: 13.6}},
+				Repositories: []config.Repository{{Name: "acme/app", Merge: config.Merge{ContractCheck: tc.contract}}}}
+			cfg.Repositories[0].Workflow.Budget = tc.budget
+			cfg.SetWorkflowSource(func(string) (config.WorkflowChoice, bool) {
+				return config.WorkflowChoice{Default: tc.now}, tc.now != ""
+			})
+			cc.Cfg = config.NewLive(cfg)
+			cc.Pass(t.Context())
+
+			sts := f.Statuses(ccHeadSHA)
+			if len(sts) != 1 || (sts[0].State == "failure") != tc.refused || !strings.HasPrefix(sts[0].Description, tc.want) {
+				t.Fatalf("status %+v, want %q, refused %v", sts, tc.want, tc.refused)
+			}
+			if !tc.refused && sts[0].Description != tc.want {
+				t.Fatalf("status %q, want %q", sts[0].Description, tc.want)
+			}
+			got := f.Comments(20)
+			if (len(got) == 1 && strings.Contains(got[0], "workflow_invalid")) != tc.refused {
+				t.Fatalf("comments %q", got)
+			}
+			// maku repo lint runs offline: it passes a workflow that only the factory knows it does not have.
+			if tc.refused && strings.Contains(got[0], "Run `maku repo lint`") == tc.factoryOnly {
+				t.Fatalf("what to run next: %q", got[0])
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/factory/reconciler -run 'TestConfigCheckSays' -count=1
```

Expected: each case that changes the workflow fails with `Description:factory configuration valid`, the refused ones included.

- [ ] **Step 3: Say it**

The change comes first because the status shows only one, and this one is about money. "Before" is what the repository's tasks run now, so a pull request that only moves the file says nothing.

Each sentence says what a task will do, not the name of a switch. GitHub cuts a status at 140 characters, so the amount is written before the rest.

A choice that only the factory can refuse, such as an unknown workflow, passes `maku repo lint`, which runs offline. The comment says so in place of its usual advice.

````diff
--- a/internal/factory/catalogue/catalogue.go
+++ b/internal/factory/catalogue/catalogue.go
@@ -132,7 +132,7 @@ func Build(cfg *config.Config, repository string, maintainer bool) (Catalogue, b
 		if !offered(name, cl) {
 			continue
 		}
-		c.Classes = append(c.Classes, Class{Name: name, Description: cl.Description, Mode: ModeOf(cl, gateOn), CeilingUSD: ceilingOf(cfg, rc)})
+		c.Classes = append(c.Classes, Class{Name: name, Description: cl.Description, Mode: ModeOf(cl, gateOn), CeilingUSD: cfg.DefaultCeilingUSD(rc)})
 	}
 	return c, true
 }
@@ -143,11 +143,6 @@ func offered(name string, cl config.Class) bool {
 	return name != "revert" && !cl.Adopted() && cl.Oracle == nil
 }
 
-// ceilingOf is what a task may spend: the task cap of the tier the repository's default workflow runs at.
-func ceilingOf(cfg *config.Config, rc *config.Repository) float64 {
-	return cfg.Tiers[cfg.TaskTier(rc, rc.DefaultWorkflow(), "standard")].TaskUSD
-}
-
 func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.HarnessProfile) Profile {
 	tier := cfg.TaskTier(rc, name, "standard")
 	tmplName := cfg.TemplateForProfile(name, p)
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -327,6 +327,12 @@ func (r *Repository) StepUpMode() string {
 	return "auto"
 }
 
+// DefaultCeilingUSD is what a task of r may spend when nothing names its workflow: the task cap of the budget its
+// default workflow runs at.
+func (c *Config) DefaultCeilingUSD(r *Repository) float64 {
+	return c.Tiers[c.TaskTier(r, r.DefaultWorkflow(), "standard")].TaskUSD
+}
+
 // PlanGateMode is the repository's plan-gate policy: ask (default) or auto.
 func (r *Repository) PlanGateMode() string {
 	if r != nil && r.Workflow.PlanGate == "auto" {
--- a/internal/factory/reconciler/configcheck.go
+++ b/internal/factory/reconciler/configcheck.go
@@ -15,6 +15,7 @@ import (
 	"time"
 
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/narrate"
 	"github.com/Smana/maku/internal/factory/repofiles"
@@ -123,11 +124,11 @@ func (c *ConfigChecker) Pass(ctx context.Context) {
 		if c.Owned != nil && !c.Owned(repo.Name) {
 			continue
 		}
-		c.checkRepo(ctx, repo, cfg.FactoryLogin)
+		c.checkRepo(ctx, cfg, repo)
 	}
 }
 
-func (c *ConfigChecker) checkRepo(ctx context.Context, repo config.Repository, factoryLogin string) {
+func (c *ConfigChecker) checkRepo(ctx context.Context, cfg *config.Config, repo config.Repository) {
 	f, st, ok := c.Clients(repo.Name)
 	if !ok || f == nil || st == nil {
 		return
@@ -142,11 +143,11 @@ func (c *ConfigChecker) checkRepo(ctx context.Context, repo config.Repository, f
 		if ctx.Err() != nil {
 			return
 		}
-		c.checkPR(ctx, repo, factoryLogin, f, st, pr)
+		c.checkPR(ctx, cfg, repo, f, st, pr)
 	}
 }
 
-func (c *ConfigChecker) checkPR(ctx context.Context, repo config.Repository, factoryLogin string, f ConfigCheckForge, st ConfigCheckStatus, pr forge.PRSummary) {
+func (c *ConfigChecker) checkPR(ctx context.Context, cfg *config.Config, repo config.Repository, f ConfigCheckForge, st ConfigCheckStatus, pr forge.PRSummary) {
 	if !commitSHARE.MatchString(pr.HeadSHA) {
 		return
 	}
@@ -223,7 +224,18 @@ func (c *ConfigChecker) checkPR(ctx context.Context, repo config.Repository, fac
 	}
 
 	findings := repofiles.Lint(headFiles, baseFiles)
+	linted := len(findings) > 0
 	changes := repofiles.Diff(baseFiles, headFiles)
+	own := repopath.File
+	if _, ok := headFiles[own]; !ok {
+		own = repopath.OldFile
+	}
+	switch ch, err := workflowChange(cfg, repo, headFiles[own]); {
+	case err != nil:
+		findings = append(findings, repofiles.Finding{Path: own, Code: repofiles.CodeWorkflowInvalid, Message: err.Error()})
+	case ch != "": // first: the status has room for one, and this one says what a task may spend
+		changes = slices.Insert(changes, 0, repofiles.Change{Path: own, Kind: repofiles.ChangeWorkflow, Message: ch})
+	}
 
 	if len(findings) == 0 {
 		desc := configCheckValid
@@ -246,9 +258,9 @@ func (c *ConfigChecker) checkPR(ctx context.Context, repo config.Repository, fac
 		c.count(ctx, "error")
 		return
 	}
-	if factoryLogin != "" {
-		body := c.formatFindingsComment(findings, changes)
-		n := narrate.Narrator{Forge: f, Login: factoryLogin}
+	if cfg.FactoryLogin != "" {
+		body := c.formatFindingsComment(findings, changes, linted)
+		n := narrate.Narrator{Forge: f, Login: cfg.FactoryLogin}
 		if err := n.PostOnce(ctx, pr.Number, "config-check", narrate.Event{
 			Key:   pr.HeadSHA,
 			Class: narrate.ClassNeedsYou,
@@ -261,6 +273,37 @@ func (c *ConfigChecker) checkPR(ctx context.Context, repo config.Repository, fac
 	c.mark(key)
 }
 
+// workflowChange says what file, repo's own at a pull request's head, changes in the workflow its tasks run: "" for
+// nothing (WS3). An error is a choice this factory does not offer. A block that does not parse is Lint's to name, and
+// a file that names another factory chooses among that one's workflows.
+func workflowChange(cfg *config.Config, repo config.Repository, file []byte) (string, error) {
+	if owner, err := fence.Parse(file); err != nil || owner != cfg.Factory {
+		return "", nil
+	}
+	choice, err := config.ReadWorkflowChoice(file)
+	if err != nil {
+		return "", nil
+	}
+	next, err := cfg.WithWorkflowChoice(repo.Name, choice)
+	if err != nil {
+		return "", err
+	}
+	var said []string
+	if was, now := repo.DefaultWorkflow(), next.DefaultWorkflow(); was != now {
+		said = append(said, fmt.Sprintf("Default workflow: %s to %s.", was, now))
+		if from, to := cfg.DefaultCeilingUSD(&repo), cfg.DefaultCeilingUSD(&next); from != to {
+			said = append(said, fmt.Sprintf("A task may now spend up to $%.2f instead of $%.2f.", to, from))
+		}
+	}
+	if on := next.Workflow.TestFirst; on != repo.Workflow.TestFirst {
+		said = append(said, "Public tasks "+map[bool]string{true: "now", false: "no longer"}[on]+" write their tests first.")
+	}
+	if gate := next.PlanGateMode(); gate != repo.PlanGateMode() {
+		said = append(said, "A Plan first task "+map[bool]string{true: "now waits", false: "no longer waits"}[gate == "ask"]+" for your approval.")
+	}
+	return strings.Join(said, " "), nil
+}
+
 func touchedFactoryPaths(patches []forge.FilePatch) []string {
 	set := map[string]struct{}{}
 	for _, fp := range patches {
@@ -286,7 +329,8 @@ func formatConfigFindingShort(f repofiles.Finding) string {
 	return fmt.Sprintf("%s: %s", f.Path, msg)
 }
 
-func (c *ConfigChecker) formatFindingsComment(findings []repofiles.Finding, changes []repofiles.Change) string {
+// formatFindingsComment: linted is whether `maku repo lint` finds any of them too.
+func (c *ConfigChecker) formatFindingsComment(findings []repofiles.Finding, changes []repofiles.Change, linted bool) string {
 	var b strings.Builder
 	b.WriteString("### `maku/config` validation failed\n\n")
 	for _, f := range findings {
@@ -302,7 +346,11 @@ func (c *ConfigChecker) formatFindingsComment(findings []repofiles.Finding, chan
 			fmt.Fprintf(&b, "- `%s` (`%s`): %s\n", ch.Path, ch.Kind, c.redact(ch.Message))
 		}
 	}
-	b.WriteString("\nRun `maku repo lint` locally to verify before pushing.")
+	if linted {
+		b.WriteString("\nRun `maku repo lint` locally to verify before pushing.")
+	} else {
+		b.WriteString("\n`maku repo lint` does not see this: it runs offline, and only the factory knows what its platform allows.")
+	}
 	return b.String()
 }
 
--- a/internal/factory/repofiles/repofiles.go
+++ b/internal/factory/repofiles/repofiles.go
@@ -68,6 +68,7 @@ const (
 	ChangeOwnershipGained   ChangeKind = "ownership_gained"
 	ChangeOwnershipLost     ChangeKind = "ownership_lost"
 	ChangeOwnershipMoved    ChangeKind = "ownership_moved"
+	ChangeWorkflow          ChangeKind = "workflow_changed"
 	ChangeCapabilityAdded   ChangeKind = "capability_added"
 	ChangeCapabilityRemoved ChangeKind = "capability_removed"
 	ChangeSteeringAdded     ChangeKind = "steering_added"
````

- [ ] **Step 4: See it pass, and say it in the reference**

```bash
go test ./internal/factory/reconciler -run 'TestConfigCheck' -count=1
go test ./internal/factory/catalogue/... -count=1
```

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -396,7 +396,7 @@ Most pull requests end on the human path: no live policy covers them, so a maint
 - **Evidence comment.** Each head gets one comment with what the factory knows about it: the reviewer's verdict, the sandbox checks and the screenshots, edited in place as they arrive. The room, `maku why` and Slack show the same evidence.
 - **Approve the exact head.** Under `merge.approveToMerge`, a maintainer's `APPROVED` review of the current head arms the merger App. `maku approve <room>` does it from a terminal with your own `gh` login, after showing the head and its evidence. The factory reads the approval at once and stops a reviewer still reading that head (`approved_early`) to save its spend; the merge itself waits until the approval is two minutes old (`approval_settling`) so every push it could have bound to is recorded on GitHub, and only pushes before the task's runs finished (`status.runs[].endedAt`) count as a run's.
 - **Approval reuse.** A later push normally needs a new approval. With `merge.approvalReuse`, an approval of head A carries to a descendant head B when B changed only files A already changed (`sameFiles`) or, after a CI-fix run, only paths matching `ciFixPaths`, within `maxLines` and at most `maxPushes` times. A pattern that matches a gate path is refused at load ([config]({{< relref "/docs/reference/config.md" >}})). `maku_factory_approval_reuses_total` counts the carries.
-- **The `maku/config` check.** A pull request that changes the factory's own files (`.github/maku.yaml`, steering notes, upkeep prompts) gets a `maku/config` commit status from the same lint as `maku repo lint`. `merge.configCheck: required` posts it on every head, so a ruleset can require it; `advisory` (the default) posts it only when such a file changes.
+- **The `maku/config` check.** A pull request that changes the factory's own files (`.github/maku.yaml`, steering notes, upkeep prompts) gets a `maku/config` commit status from the same lint as `maku repo lint`, and from one check more: that the factory offers the workflow the file picks. `merge.configCheck: required` posts it on every head, so a ruleset can require it; `advisory` (the default) posts it only when such a file changes.
 - **The finish line.** Every merged task records its merge path (`status.pullRequest.mergePath`): `auto`, `approved`, `human`, `by_hand`, `bypass` or `agent` ([glossary]({{< relref "/docs/concepts/glossary.md#finish-line" >}})). `maku stages` prints merges by path and the share of spend on tasks that never merged.
 - **A stopped run's pull request.** When a run is stopped but its pull request is open, the reviewer still reads it if the factory can vouch that the head is that run's; otherwise the pull request gets an escalation status and waits for a person.
 
--- a/website/content/docs/operate/merge-policies.md
+++ b/website/content/docs/operate/merge-policies.md
@@ -195,7 +195,8 @@ origin/main` prints the same per-consumer lines before the merge, and the
 
 The factory posts a `maku/config` commit status on pull requests that touch its files
 (`.github/maku.yaml`, `.github/agent-checks.yaml`, steering notes, upkeep prompts),
-running the same checks as `maku repo lint`, plus one findings comment when they fail. Set it per repository:
+running the same checks as `maku repo lint`, and one more: that the factory offers the workflow `.github/maku.yaml`
+picks. One comment lists what fails. Set it per repository:
 
 | `merge.configCheck` | The factory posts `maku/config` | Use it when |
 |---|---|---|
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -278,6 +278,10 @@ still wins for one issue.
 - **The money stays with the platform.** `budget`, `stepUp`, `planGateHours` and `small` are refused here. A
   repository that picks `careful` still stops at the budget its `Repository` sets. Where the platform set none, a
   task may spend what `careful` allows.
+- **The pull request says what changes**, in its `maku/config` status: "Default workflow: standard to careful. A task
+  may now spend up to $13.60 instead of $5.10." A choice this factory does not offer fails it, with the workflows it
+  has. `maku repo lint` cannot see that one: it runs offline. A commit is checked once: push again after the platform
+  adds the workflow.
 - **It is live within five minutes of the merge.**
 - **A block with a fault keeps the last good one**, and never changes who owns the repository. The `Repository`'s
   `ConfigValid` condition says what is wrong.
--- a/website/content/docs/reference/support.md
+++ b/website/content/docs/reference/support.md
@@ -86,7 +86,7 @@ on a fail, and 2 when the release renders no preflight or the Job leaves no repo
 needs, in the namespace, `get` and `list` on CronJobs, `create`, `get` and `delete` on Jobs, `list` on
 Pods, `get` on `pods/log`, and `get` on HTTPRoutes and Ingresses ([CLI]({{< relref "/docs/use/interfaces/cli.md" >}})).
 
-Before a change to a repository's factory files merges, `maku repo lint` checks them offline (the same lint the `maku/config` status posts), and editors validate them against the JSON Schemas the docs site serves ([editor schemas]({{< relref "/docs/reference/config.md#editor-schemas-and-offline-lint" >}})).
+Before a change to a repository's factory files merges, `maku repo lint` checks them offline (the `maku/config` status runs the same lint, and also checks that the factory offers the workflow the file picks), and editors validate them against the JSON Schemas the docs site serves ([editor schemas]({{< relref "/docs/reference/config.md#editor-schemas-and-offline-lint" >}})).
 
 For one repository, `maku repo check owner/name` asks the factory for its `apps`, `merge-gate` and
 `private-code` rows alone (`GET /preflight?repository=owner/name`), and adds the repository's fence,
````

- [ ] **Step 5: Commit**

```bash
git add internal/factory website/content/docs
git commit -m "feat(factory): maku/config says what a choice of workflow changes"
```

## Task 4: The repository's page says where it comes from

**Files:**
- Modify: `internal/factory/catalogue/offer/offer.go`, `internal/factory/catalogue/catalogue.go`, `web/src/settings.ts`, `web/src/class-card.ts`, `web/src/repository-page.ts`
- Generated: `internal/humanapi/ui/dist/assets/app.js`
- Modify: `website/content/docs/reference/api.md`, `website/content/docs/reference/config.md`, `website/content/docs/use/automation/policies-pages.md`
- Test: `internal/factory/catalogue/catalogue_test.go`, `web/test/class-card-profiles.test.ts`, `web/test/repository-page.test.ts`

**Interfaces:**
- Consumes: `config.RepositoryWorkflow.DefaultFrom` (task 2)
- Produces: `offer.Catalogue.DefaultFrom string` (`defaultFrom` in JSON), a file's path or `offer.FromPlatform`; `defaultWorkflowLine(cat: Catalogue | null | undefined): HTMLElement[]`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/catalogue/catalogue_test.go
+++ b/internal/factory/catalogue/catalogue_test.go
@@ -9,6 +9,7 @@ import (
 	"strings"
 	"testing"
 
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
 	"github.com/Smana/maku/internal/factory/config"
 )
 
@@ -127,6 +128,18 @@ func TestProfileOffered(t *testing.T) {
 		t.Fatalf("Workflows = %v: an unoffered default is left out, the rest by name", got)
 	}
 
+	t.Run("the default says where it comes from", func(t *testing.T) {
+		if c.DefaultFrom != offer.FromPlatform {
+			t.Fatalf("the platform's default is from %q", c.DefaultFrom)
+		}
+		cfg.SetWorkflowSource(func(string) (config.WorkflowChoice, bool) {
+			return config.WorkflowChoice{Default: "careful", File: ".github/maku.yaml"}, true
+		})
+		if c, _ := Build(cfg, "Smana/cloud-native-ref", false); c.DefaultWorkflow != "careful" || c.DefaultFrom != ".github/maku.yaml" {
+			t.Fatalf("the repository's own choice: %q from %q", c.DefaultWorkflow, c.DefaultFrom)
+		}
+	})
+
 	t.Run("step-up target and ceiling", func(t *testing.T) {
 		cfg := live()
 		cfg.HarnessProfiles["standard"] = config.HarnessProfile{Template: "pair", StepUp: "careful"}
--- a/web/test/class-card-profiles.test.ts
+++ b/web/test/class-card-profiles.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { describe, expect, it } from "vitest";
-import { workflowLines } from "../src/class-card";
+import { defaultWorkflowLine, workflowLines } from "../src/class-card";
 import type { Catalogue } from "../src/settings";
 
 // The catalogue of a repository with three workflows, review-floor the default.
@@ -48,3 +48,23 @@ describe("a repository's workflows", () => {
     expect(lines(cat)[0]).toBe("Default gone: not in the factory's list of workflows");
   });
 });
+
+describe("the default workflow", () => {
+  const line = (defaultFrom?: string) => {
+    const [p] = defaultWorkflowLine({ ...catalogue(), defaultWorkflow: "careful", defaultFrom });
+    return { text: p.textContent, link: p.querySelector("a")?.href };
+  };
+  it("is the repository's own choice, from its file", () => {
+    expect(line(".github/maku.yaml")).toEqual({ text: "Default workflow: careful, from .github/maku.yaml", link: undefined });
+  });
+  it("is the platform's, with where the repository can pick another", () => {
+    expect(line("platform")).toEqual({
+      text: "Default workflow: careful, from the platform. This repository can pick another in .github/maku.yaml. How to pick one \u2197",
+      link: "https://maku.build/docs/reference/config/#a-repository-picks-its-workflow",
+    });
+  });
+  it("says nothing of its origin when the factory does not, as one that would refuse the key", () => {
+    expect(defaultWorkflowLine({ ...catalogue(), defaultWorkflow: "careful" })).toEqual([]);
+    expect(defaultWorkflowLine(null)).toEqual([]);
+  });
+});
--- a/web/test/repository-page.test.ts
+++ b/web/test/repository-page.test.ts
@@ -180,13 +180,14 @@ describe("what holds for every policy", () => {
     const p = healthy();
     p.report.guardrails = { protectedFiles: ["^\\.github/", "^secrets/"], maxPatchFiles: 20 };
     p.report.bindings![0].parameters.protectedFiles = ["^secrets/", "^docs/legal/"];
-    p.catalogue = { repository: REPO, evaluation: { mode: "off", controlPercent: 0 }, approveToMerge: true, maintainer: true, classes: [], defaultWorkflow: "standard",
+    p.catalogue = { repository: REPO, evaluation: { mode: "off", controlPercent: 0 }, approveToMerge: true, maintainer: true, classes: [], defaultWorkflow: "standard", defaultFrom: ".github/maku.yaml",
       profiles: { standard: { template: "solo", roles: ["implementer"], tier: "", checks: true, testFirst: false, loop: "", description: "<b>One</b> agent", offered: true } } };
     await mount(HREF, { [API]: p });
     const folds = [...app.querySelectorAll<HTMLDetailsElement>(".repository-policies > details")];
     expect(folds.map((d) => [d.querySelector("summary")!.textContent, d.open])).toEqual([["What the modes mean", false], ["Workflows (1)", false], ["Protected paths (3)", false],
       ["Factory guardrails", false], ["How confidence is calculated", false]]);
     expect(folds[1].querySelector("b")).toBeNull(); // a maintainer's text is text
+    expect(folds[1].querySelector("p")!.textContent).toBe("Default workflow: standard, from .github/maku.yaml");
     expect(folds[2].textContent).toContain("docs-links also refuses these.");
     expect([...app.querySelectorAll(".class-card")].some((c) => c.textContent!.includes("One agent") || c.textContent!.includes("^secrets/"))).toBe(false);
   });
````

- [ ] **Step 2: See them fail**

```bash
go vet ./internal/factory/catalogue
```

```bash
cd web && npx vitest run test/class-card-profiles.test.ts test/repository-page.test.ts
```

Expected: `c.DefaultFrom undefined` in Go, and `TypeError: defaultWorkflowLine is not a function` in the page's tests.

- [ ] **Step 3: Send it, and show it**

A factory of an older version does not send `defaultFrom`. The page then says nothing, because that factory would refuse the key it suggests.

````diff
--- a/internal/factory/catalogue/catalogue.go
+++ b/internal/factory/catalogue/catalogue.go
@@ -7,6 +7,7 @@
 package catalogue
 
 import (
+	"cmp"
 	"maps"
 	"slices"
 	"strings"
@@ -112,6 +113,7 @@ func Build(cfg *config.Config, repository string, maintainer bool) (Catalogue, b
 		Maintainer:      maintainer,
 		Classes:         []Class{},
 		DefaultWorkflow: rc.DefaultWorkflow(),
+		DefaultFrom:     cmp.Or(rc.Workflow.DefaultFrom, offer.FromPlatform),
 		Profiles:        map[string]Profile{},
 		Outcomes:        cfg.OutcomesOr(),
 	}
--- a/internal/factory/catalogue/offer/offer.go
+++ b/internal/factory/catalogue/offer/offer.go
@@ -31,6 +31,9 @@ const (
 // NoTemplate is Profile.NotOffered for a profile that sets no template (P15).
 const NoTemplate = "no_template"
 
+// FromPlatform is a Catalogue's DefaultFrom when the platform chose the default workflow.
+const FromPlatform = "platform"
+
 // Catalogue is one repository's offer, as one caller sees it. Since the workflow left the class
 // (WF4), every class offers the same workflows: Profiles, DefaultWorkflow first.
 type Catalogue struct {
@@ -46,6 +49,9 @@ type Catalogue struct {
 	// DefaultWorkflow is the workflow a task runs when no label names one: the repository's
 	// workflow.default (WF3).
 	DefaultWorkflow string `json:"defaultWorkflow"`
+	// DefaultFrom is where DefaultWorkflow comes from (WS3): the repository's own file that chose it, or
+	// FromPlatform. A factory that reads no choice from that file does not send it.
+	DefaultFrom string `json:"defaultFrom,omitempty"`
 	// Profiles are the factory's workflows by name, none excepted (WF1).
 	Profiles map[string]Profile `json:"profiles"`
 	// Outcomes are the task outcomes this factory offers (phase F): change by default.
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -171,6 +171,19 @@ export function workflowLines(cat: Catalogue | null | undefined): string[] {
   return [...(def ? [`Default ${line(def)}`] : []), ...Object.keys(cat.profiles).sort().filter((name) => name !== def).map(line)];
 }
 
+// defaultWorkflowLine says where the repository's default workflow comes from, and how to pick another when it is the
+// platform's. It is empty when the factory does not say: that one would refuse a workflow in the repository's file.
+export function defaultWorkflowLine(cat: Catalogue | null | undefined): HTMLElement[] {
+  if (!cat?.defaultFrom) return [];
+  const p = el("p");
+  if (cat.defaultFrom !== "platform") p.append(`Default workflow: ${cat.defaultWorkflow}, from ${cat.defaultFrom}`);
+  else {
+    p.append(`Default workflow: ${cat.defaultWorkflow}, from the platform. This repository can pick another in .github/maku.yaml. `,
+      outLink("How to pick one", "https://maku.build/docs/reference/config/#a-repository-picks-its-workflow"));
+  }
+  return [p];
+}
+
 const drillWords = (d: string) => d === "passed" ? "done" : !d || d === "none" ? "not done" : d.replaceAll("_", " ");
 
 // progressWords is a policy's progress, each number with its judge (correctness signals CS7): in
--- a/web/src/repository-page.ts
+++ b/web/src/repository-page.ts
@@ -9,7 +9,7 @@
 import { modeBadge } from "./badges";
 import { SignInRequired } from "./api";
 import { bindingEditor } from "./binding-editor";
-import { classCard, workflowLines } from "./class-card";
+import { classCard, defaultWorkflowLine, workflowLines } from "./class-card";
 import { commandText } from "./commands";
 import { recentDecisions } from "./decisions";
 import { filterField } from "./filter";
@@ -457,7 +457,7 @@ function sharedFolds(page: RepositoryPage): HTMLElement[] {
     return s;
   })))];
   const workflows = workflowLines(page.catalogue);
-  if (workflows.length) out.push(fold("repository-workflows", `Workflows (${workflows.length})`, list("workflow-list", workflows)));
+  if (workflows.length) out.push(fold("repository-workflows", `Workflows (${workflows.length})`, ...defaultWorkflowLine(page.catalogue), list("workflow-list", workflows)));
   const { protectedFiles, ...guardrails } = r.guardrails;
   const everywhere = Array.isArray(protectedFiles) ? protectedFiles as string[] : [];
   const added = (r.bindings ?? []).filter((b) => b.parameters.protectedFiles?.length);
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -133,6 +133,8 @@ export interface CatalogueProfile {
 export interface Catalogue {
   repository: string; evaluation: { mode: string; controlPercent: number }; approveToMerge: boolean; maintainer: boolean;
   classes: CatalogueClass[]; defaultWorkflow: string; profiles: Record<string, CatalogueProfile>;
+  // The repository's own file that chose defaultWorkflow, or "platform"; unset from a factory that reads no choice there.
+  defaultFrom?: string;
 }
 export interface RepositoryPage {
   report: Report; promotions: Promotion[]; exceptions: Exception[];
````

- [ ] **Step 4: See them pass, and build the page**

```bash
go test ./internal/factory/catalogue/... ./internal/runrequest -count=1
cd web && npx tsc --noEmit && npx vitest run test/class-card-profiles.test.ts test/repository-page.test.ts && npm run build
```

- [ ] **Step 5: Look at it**

Open a repository's page in `npm run preview` and unfold **Workflows**, in light, in dark and at 390 px wide. The line is above the list, and nothing scrolls sideways.

- [ ] **Step 6: Write the reader pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2014,6 +2014,8 @@ caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:
   "evaluation": {"mode": "observe", "controlPercent": 20},
   "approveToMerge": true,
   "maintainer": true,
+  "defaultWorkflow": "links-solo",
+  "defaultFrom": ".github/maku.yaml",
   "classes": [
     {"name": "docs-links", "description": "Dead links in docs", "mode": "live", "ceilingUSD": 2,
      "floor": "links-solo", "allowed": [], "escalation": null}
@@ -2025,6 +2027,8 @@ caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:
 }
 ```
 
+- **The default workflow:** what a task runs when no label names one. `defaultFrom` is the repository's own file when
+  it [picked it]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}}), else `platform`.
 - **Classes offered:** every class of the repository except `revert` (the factory's own), adopted
   classes (`author.adopt`: another author's pull requests) and oracle classes (their tasks come from a
   detector). `review` is always offered, from the factory default when the repository omits it.
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -282,7 +282,8 @@ still wins for one issue.
   may now spend up to $13.60 instead of $5.10." A choice this factory does not offer fails it, with the workflows it
   has. `maku repo lint` cannot see that one: it runs offline. A commit is checked once: push again after the platform
   adds the workflow.
-- **It is live within five minutes of the merge.**
+- **It is live within five minutes of the merge.** The repository's page then says so, under **Workflows**: "Default
+  workflow: careful, from .github/maku.yaml".
 - **A block with a fault keeps the last good one**, and never changes who owns the repository. The `Repository`'s
   `ConfigValid` condition says what is wrong.
 
--- a/website/content/docs/use/automation/policies-pages.md
+++ b/website/content/docs/use/automation/policies-pages.md
@@ -60,7 +60,7 @@ with its own address:
 
 | Tab | Address | Shows |
 |---|---|---|
-| **Policies** | `/policies/<owner>/<name>` | One row per policy, the closest to going live first: what it merges without you, its mode, its progress and its next step. Open one for what checks the meaning of a change, what blocks its promotion, its raw file patterns and **How sure is this?**. Under the rows, once for the repository: its **Workflows**, its **Protected paths**, the factory's guardrails |
+| **Policies** | `/policies/<owner>/<name>` | One row per policy, the closest to going live first: what it merges without you, its mode, its progress and its next step. Open one for what checks the meaning of a change, what blocks its promotion, its raw file patterns and **How sure is this?**. Under the rows, once for the repository: its **Workflows** (where the default comes from, then each one), its **Protected paths**, the factory's guardrails |
 | **Decisions** | `?tab=decisions` | One row per recent pull request, ten at a time: its latest outcome, the policy, the deciding criterion with the files and lines it measured, and its age, with its earlier decisions folded. A decision that waited for a person offers **Create approval rule** |
 | **Edit** | `?tab=edit` | First, what saving does here; then the bindings editor |
 | **Skills** | `?tab=skills` | The default branch's [run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}), their offered/loaded counts, 30-day outcome lines, and maintainer **Stop** / **Resume** controls |
````

- [ ] **Step 7: Commit**

```bash
git add internal/factory/catalogue internal/humanapi/ui/dist web website/content/docs
git commit -m "feat(ui): say where a repository's workflow comes from"
```

## Task 5: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat: a repository picks its workflow in its own file`

Description:

> A repository can now choose among the platform's workflows in `.github/maku.yaml`. Until now, changing it for one repository meant a change to the platform's config and a deploy.
>
> ```yaml
> workflow:
>   default: careful   # one of the platform's workflows
>   testFirst: true    # public tasks write their tests before the code
>   planGate: auto     # a Plan first task does not wait for your approval
> ```
>
> - The pull request says what changes, in its `maku/config` status: "Default workflow: standard to careful. A task may now spend up to $13.60 instead of $5.10."
> - The money stays with the platform: `budget`, `stepUp`, `planGateHours` and `small` are refused here, with where to set them.
> - It is live within five minutes of the merge. A block with a fault keeps the last good one, and never changes who owns the repository.
> - The repository's page says where its workflow comes from.
>
> At the upgrade:
>
> - **Upgrade the factory before a repository uses it.** An older one does not know the key, and stops that repository's automatic merges until it is upgraded.
> - **Whoever can merge in a repository can now raise what its tasks may spend**, from $5.10 to $13.60 a task with `careful`. To keep the limit, set `spec.workflow.budget: standard` on its `Repository` before you upgrade.

- [ ] **Step 3: Try it on one repository**

After the deploy, open a pull request that adds `workflow: {default: quick}` to a repository's `.github/maku.yaml`. Read its `maku/config` status, merge it, and look at **Workflows** on the repository's page five minutes later. Then start one task without a `workflow:` label: its room says `quick`.

## Deviations and choices

| Point | What the plan does |
|---|---|
| Where the choice is laid over | In `Repos()` and `RepositoryFor()`, as the merge policy's classes already are. Every reader goes through them, so none is changed |
| Two replicas | Each reads the files itself, as it does for ownership. They can differ for up to five minutes |
| A workflow the platform removes | The repository runs the platform's setting at once. `ConfigValid` says so at the next read of the file |
| A pull request refused before the platform adds the workflow | It stays refused on that commit: `maku/config` checks a commit once, as today. Push again |
| `workflow: {}` and no block at all | The same: every setting is the platform's |
| The counter `maku_factory_config_fallbacks_total` | It counts a faulty block only when there is a last good one to keep |
| Reading the last good file at a start | One more request to GitHub for each repository at a start, on a factory whose merge policies are not read from the repositories |
| What the page says of `testFirst` and `planGate` | Nothing new. Plan 7 shows them as stages |
| `testFirst` on internal tasks | It changes nothing: the tester runs on public tasks only, as today. The check and the reference say "public tasks" |
| `planGate` | It is about Plan first tasks only, and `ask` is already the default. No setting makes every task of a repository a Plan first one |
