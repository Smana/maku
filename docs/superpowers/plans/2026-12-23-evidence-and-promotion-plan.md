# Evidence and promotion: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One rule a maintainer can repeat decides promotion: N agreed decisions since the last wrong call, and one passed drill. No hand edit, restart or closed pull request gets around it.

**Architecture:** `evidence` counts agreements and wrong calls with their dates, and `Evaluate` counts from the last wrong call. The gate judges every shadow policy on an approved merge too, for the record only. `mergepolicy.Watch` serves a repository's own policy live only over the version last served live, which `Repository.status` keeps with the policy's last versions. `narrate` writes each decision over the newest decision comment.

**Tech Stack:** Go (standard library `testing`), controller-gen, GitHub GraphQL through `githubv4`, TypeScript and vitest in `web/`, Python 3 (standard library) for the public record, Hugo pages. No new dependency.

**Spec:** [`docs/superpowers/specs/2026-12-23-evidence-and-promotion-design.md`](../specs/2026-12-23-evidence-and-promotion-design.md). Decisions EP1 to EP13 are fixed there. Reader pages never cite them.

| Pull request | Tasks | Needs merged first |
|---|---|---|
| 1. Hand edits | 1, 2 | Nothing. A safety fix: it goes first |
| 2. Versions | 3 | Pull request 1 |
| 3. The count | 4 to 8 | Pull request 2, and the merge gate safety change that carries MS3 and MS5 (Tasks 3 to 5 of [its plan](2026-12-23-merge-gate-safety-plan.md)) |
| 4. Promotion and breaker | 9 to 11 | Nothing in behaviour. Its diffs are cut after pull request 3: see its own note |
| 5. One comment | 12 | Pull request 3 |

**Before pull request 3, cut its diffs again.** They were made on `9fe288c3`, without the plans merged in #1117. Those change the same count, the same record script and the tally script that Task 8 deletes. What the owner
settled is in the spec's [overlap section](../specs/2026-12-23-evidence-and-promotion-design.md#overlap-with-the-designs-of-the-same-day). Task 8 (the script's removal) becomes a pull request of its own, last. Task 12 (pull request 5) follows pull request 3. `use/automation/merge-policies.md` has a limit of 1,500 words and is nearly there: this plan and the onboarding one together pass it. Tasks 1 to 3 and 9 to 11 share a few files with those plans, and no rule.

## Global Constraints

- Conventional Commits, in English, squash-merged. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Never merge pull request 3 before MS3 and MS5.** The count relies on the records they write, and a second shadow policy's records have no `resolved=` without MS5.
- TDD with the standard library only. One package at a time: `go test ./internal/factory/evidence -run TestX -count=1`. `task check` exits 0 before each pull request (it needs Docker).
- After a change under `api/`: `task crd:gen`. After one under `web/src/`: `cd web && npm ci && npm run build`. After one to `use/automation/merge-policies.md`: `hack/docs.sh`, then the web build. After one to the alert rules: `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`. Commit what they write; this plan names those files and does not print them.
- Never run a command with `HOME=...` or `env -i`.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names.
- The diffs have one line of context (none for the pages). Apply them by content, not by line number. `[… 12 lines removed …]` stands for the removed lines between the two shown.

## Verified before planning

Every task is a commit in a scratch clone. Tasks 1 to 3 are on `9fe288c3`. Tasks 4 to 12 are on top of them and of the merge gate safety plan's seven commits, so they are the code that will really merge.

| Question | Answer |
|---|---|
| Does each commit stand alone? | `go vet` on `api`, `internal` and `cmd` passes on each of the twelve. Every red step below was run: the task's tests on the commit before it |
| Do the two plans fit together? | Yes. The same twelve commits were built on `9fe288c3` alone and on the sibling's branch. They touch the same lines in `arm.go` and `merge.go` (Tasks 5 and 12), one row of `narration.md` (Task 10) and the UI bundle. One test of Task 5 was adjusted to pass on both |
| Is pull request 4 independent? | In behaviour, yes: built alone on `9fe288c3`, its suites pass. Two helpers need the shorter form given in its note |
| Does the breaker see a native revert? | Not from the ledger: it reads GitHub once per process, and no Task announces a person's revert. Task 10 reads them every five minutes |
| Who reads decision comments? | `evidence`, `policyview` (the decision pages and `recent`), `scripts/public-record.py` and `PostOnce`'s own marker search. The last two needed no change: records stay in order and every event marker is kept. Dual evaluation only writes |
| What moves in the published record? | One minor dependency update leaves "changed first" (3 to 2). No wrong call so far. Read from GitHub on 23 December |
| Which suites passed at the end? | `evidence`, `forge`, `forgetest`, `reconciler`, `promote`, `codify`, `meaning`, `api`, `policyview`, `narrate`, `decision`, `mergepolicy`, `statuswriter`, `mdlinks`, `intake` and `reasons` under `internal/factory`, `internal/summary`, `internal/humanapi`, `internal/app` and `api/factory/v1alpha1`, on the last commit |
| Web, scripts, chart, docs? | vitest: 2179 passed, 9 skipped; `tsc --noEmit`; `scripts/public-record_test.sh`; `charts/agent-factory/tests/render.sh`; `hack/docs.sh`, `claims.sh`, `vocabulary.sh`, `names.sh` and `spdx.sh` with their tests; `hugo` builds the site |
| Lint? | `hack/lint.sh` on `internal/factory`, `internal/app`, `internal/humanapi` and `api`: 0 issues |
| **Not run** | `task check` as a whole, `-race`, the envtest cases (skipped without `KUBEBUILDER_ASSETS`), `helm lint` and promtool, any cluster. The new GraphQL fields (`reviews`, `is:unmerged`) were read from fake answers only |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| Rollout: pull request 2 needs nothing | It needs pull request 1 | Versions are kept in `status.classes[]`, and pull request 1 adds that row for a policy of the repository's own file |
| EP7: `status.classes[]` says it was served live "under the same version" | It keeps the whole class (`liveClass`, JSON, 16 KiB at most), and a tighter version is served live too | A hash cannot say which of two versions is looser, and a restart must not demote a tightening |
| EP7: a recognised promotion proves a version | Only when the status has no row for that policy, and on the first read only | It is the upgrade path. Later it would let a hand edit restore an old promoted version |
| EP7 is silent on `revert` and on repositories declared in the factory's config file | `revert: live` in a repository's file follows the same rule (use `merge.autoRevert`). A config-file repository has no status, so its live policies serve in shadow after each restart | Both are in the upgrade note, with the way out |
| EP6: the last 10 versions | And 16 KiB together, compared without the mode | A status is one object in etcd. Promoting a policy is no new version |
| EP4: a request for changes on the judged commit | On **any** commit the policy would have merged, not only the last one. A dismissed review does not count | The agent pushes a fix after a request, so the last commit is never the one refused. GitHub keeps a dismissed review as another state |
| EP3 with EP6 | A wrong call counts whatever version made the decision | The safe side: loosening a policy must not erase its mistakes |
| The `bad_outcome` blocker goes away | It does. The word stays as the reason of a `vetoed` promotion | A wrong call between the request and the merge must still stop it: here, when the count falls under the promotion's threshold |
| EP2, and MS5 of the [merge gate safety](../specs/2026-12-23-merge-gate-safety-design.md) design: each shadow policy that holds leaves a record | None does beside a live policy that keeps the diff for a maintainer (a protected file, an approval, a required stage, a red holdout). Pinned by `TestAnApprovedMergeIsJudgedByEveryShadowPolicy`, case "beside a live one that keeps this path for a maintainer" | No policy merges that diff, so none would have |
| EP2: judged when the diff is read | Not when GitHub could not give the whole diff | A record would claim conditions nobody checked. The merge itself is as today |
| EP12: the public record learns EP1 and EP4 | It tells an unattended merge by its `factory/auto-merged` label | GitHub's list API has no `merged_by`, and one call per pull request is too many |
| EP12: the script, its test and its fixtures are deleted | `scripts/clopper-pearson.py` too | Only the tally called it. `evidence.UpperBound` has the same computation |
| EP9: an open pull request on the branch of the base commit | An open one cut from an earlier base commit, or with today's branch name, is reused too. A leftover branch without a pull request is reused, not refused | Otherwise each new commit on the GitOps branch would open a second promotion of one policy |
| EP9: the printed command | Its branch has no short SHA | Without `gitops`, the factory has no connection to read the base commit from |
| EP10: a native revert counts like the factory's | Only once **merged** | The factory's own counts from opening. If a person's did, anyone who can open a pull request could pause a policy |
| EP11: records dropped oldest first past 60,000 characters | Whole decisions are dropped, counted in bytes | Half a decision would lose its event marker |
| EP11: a failed edit posts a new comment | When GitHub refuses it for good (deleted, locked). Any other failure is retried by the outbox | The spec asks for both. A timeout is not a refusal, and a second comment would stay |
| EP11: the factory edits its newest decision comment | Among the last 50 comments of the pull request. Past them it posts a new one | That is what the narrator already reads before each post |
| EP11 is silent on dates | Each record gains `at=` | The timeline dated a decision by its comment, and one comment now holds many |
| "Small fixes": four | Two more, in Task 4: a pull request returned by two author searches counted twice, and a revert of a repository spelled in another case was missed | Both are in the audit's reproductions, and both change the count |

Not covered: the fence still accepts a file whose policies do not parse. The audit logged it, and the spec asks for no change. Such a file proves nothing here, so nothing goes live through it.

---

# Pull request 1: hand edits

Branch `fix/policy-hand-edits`, title `fix(factory): serve a repository's policy live only over a proven version`. Needs nothing. Upgrade `agent-factory-crds` before the factory: an older CRD drops `liveClass`, and then every restart demotes.

### Task 1: Every field of a policy is compared (EP8)

**Files:**
- Modify: `internal/factory/mergepolicy/structural.go`
- Test: `internal/factory/mergepolicy/structural_test.go` (new)
- Docs: `website/content/docs/reference/merge-policies.md`

**Interfaces:**
- Produces: no new name. `mergepolicy.ClassChange(prev, next config.Class) Change` now reads `Requires` and `Evidence`. A field added to `config.Class` later fails `TestEveryPolicyFieldIsCompared` until it is compared, or listed as not affecting a merge.

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/mergepolicy/structural_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// noEffectOnMerge are the policy fields a merge never depends on: a change to one is no relaxation.
var noEffectOnMerge = map[string]bool{"Description": true}

// Every field of a policy is compared, or named as having no effect on a merge: a field added to
// config.Class fails here until somebody decides which. loosen makes the base policy looser on
// one field, and must read as a relaxation on its own.
func TestEveryPolicyFieldIsCompared(t *testing.T) {
	base := config.Class{
		Shadow: true, AllowedFiles: []string{`^docs/.+$`}, NarrowedFiles: []string{`^docs/a/.+$`}, ProtectedFiles: []string{`^docs/x$`},
		RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: []string{`^docs/y$`}}}, ModifyOnly: true, MaxPatchFiles: 2, MaxModifiedLines: 10,
		DiffShape: "links-only", HoldoutChecks: []string{"links"}, MaxPerDay: 3, Evidence: "standard", Oracle: &config.Oracle{MaxFindings: 1},
		Monitor: &config.Monitor{OracleRuns: 2}, Author: &config.Author{Adopt: &config.Adopt{Logins: []string{"r[bot]"}, Branches: []string{"r/"}}},
		ReleaseAgeCheck: "age", CompanionFiles: []string{`^index\.md$`}, RequiredLabel: "ready", Requires: []string{"tests"},
	}
	loosen := map[string]func(*config.Class){
		"Live":             func(c *config.Class) { c.Live, c.Shadow = true, false },
		"Shadow":           nil, // the mode is one value over two fields: Live's row covers it
		"AllowedFiles":     func(c *config.Class) { c.AllowedFiles = append(c.AllowedFiles, `^src/.+$`) },
		"NarrowedFiles":    func(c *config.Class) { c.NarrowedFiles = nil },
		"ProtectedFiles":   func(c *config.Class) { c.ProtectedFiles = nil },
		"RequiresApproval": func(c *config.Class) { c.RequiresApproval = nil },
		"ModifyOnly":       func(c *config.Class) { c.ModifyOnly = false },
		"MaxPatchFiles":    func(c *config.Class) { c.MaxPatchFiles = 3 },
		"MaxModifiedLines": func(c *config.Class) { c.MaxModifiedLines = 0 },
		"DiffShape":        func(c *config.Class) { c.DiffShape = "" },
		"HoldoutChecks":    func(c *config.Class) { c.HoldoutChecks = nil },
		"MaxPerDay":        func(c *config.Class) { c.MaxPerDay = 4 },
		"Evidence":         func(c *config.Class) { c.Evidence = "low" },
		"Oracle":           func(c *config.Class) { c.Oracle = nil },
		"Monitor":          func(c *config.Class) { c.Monitor = nil },
		"Author":           func(c *config.Class) { c.Author = nil },
		"ReleaseAgeCheck":  func(c *config.Class) { c.ReleaseAgeCheck = "" },
		"CompanionFiles":   func(c *config.Class) { c.CompanionFiles = append(c.CompanionFiles, `^log\.md$`) },
		"RequiredLabel":    func(c *config.Class) { c.RequiredLabel = "" },
		"Requires":         func(c *config.Class) { c.Requires = nil },
	}
	for f := range reflect.TypeFor[config.Class]().Fields() {
		t.Run(f.Name, func(t *testing.T) {
			change, compared := loosen[f.Name]
			switch {
			case compared == noEffectOnMerge[f.Name]:
				t.Fatalf("policy field %s: compare it in looser and add its row here, or name it in noEffectOnMerge", f.Name)
			case change == nil:
				return
			}
			next := base
			change(&next)
			if c := ClassChange(base, next); c.Kind != KindRelaxation {
				t.Fatalf("a looser %s reads %s", f.Name, c.Kind)
			}
			if c := ClassChange(next, base); f.Name != "Author" && c.Kind != KindTightening {
				t.Fatalf("a tighter %s reads %s: %v", f.Name, c.Kind, c.Why)
			}
		})
	}
	described := base
	described.Description = "a better sentence"
	if c := ClassChange(base, described); c.Kind == KindRelaxation {
		t.Fatalf("a description: %+v", c)
	}
	unset := base
	unset.Evidence = ""
	if c := ClassChange(base, unset); c.Kind == KindRelaxation {
		t.Fatalf("no evidence level is standard: %+v", c)
	}
}

// Dropping a required stage, or asking for less evidence, of a live policy runs it in shadow.
func TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding(t *testing.T) {
	strict := config.MergeClass{AllowedFiles: []string{"^a/.+$"}, DiffShape: "links-only", Evidence: "standard", Requires: []string{"tests"}}
	noStage, low := strict, strict
	noStage.Requires, low.Evidence = nil, "low"
	for name, next := range map[string]config.MergeClass{"requires removed": noStage, "evidence lowered": low} {
		t.Run(name, func(t *testing.T) {
			w, _, src := boundAuthorityRig()
			src.c.Policies["paths"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: strict}, Generation: 1}
			body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
			w.Observe(t.Context(), "o/r", body)
			if s, err := w.Authority("o/r"); err != nil || !s.Classes["paths"].Class.Live {
				t.Fatalf("setup: %v %+v", err, s.Classes["paths"])
			}
			republish(w, src, "two", "paths", config.PolicySpec{MergeClass: next})
			if s, err := w.Authority("o/r"); err != nil || s.Classes["paths"].Class.Live {
				t.Fatalf("%v: still live %+v", err, s.Classes["paths"])
			}
		})
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/mergepolicy -run 'TestEveryPolicyField|TestDroppingAStage' -count=1`
Expected:

```text
--- FAIL: TestEveryPolicyFieldIsCompared/Evidence
    structural_test.go:60: a looser Evidence reads tightening
--- FAIL: TestEveryPolicyFieldIsCompared/Requires
    structural_test.go:60: a looser Requires reads tightening
--- FAIL: TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding/requires_removed
    structural_test.go:95: <nil>: still live …
--- FAIL: TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding/evidence_lowered
    structural_test.go:95: <nil>: still live …
```

- [ ] **Step 3: Compare the two fields, and say so in the reference**

```diff
--- a/internal/factory/mergepolicy/structural.go
+++ b/internal/factory/mergepolicy/structural.go
@@ -146,2 +146,4 @@ func looser(n, o config.Class) []string {
 	add(o.Monitor == nil || jsonOf(n.Monitor) == jsonOf(o.Monitor), "monitor changed or removed: its evidence")
+	add(superset(n.Requires, o.Requires), "requires narrowed")
+	add(o.Evidence == config.EvidenceLow || n.Evidence != config.EvidenceLow, "evidence lowered")
 	return why
```

```diff
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -703,2 +703,2 @@ resolved classes. A tightening is bounded on every row by the old policy: fewer
-denied ones, a wider approval subset, lower caps, more evidence, a lower mode. Anything else,
-including a rewritten pattern, is a relaxation.
+denied ones, a wider approval subset, lower caps, more evidence, more required stages, a lower mode.
+Anything else, including a rewritten pattern, is a relaxation. Only the `description` is not compared.
@@ -709,0 +710 @@ including a rewritten pattern, is a relaxation.
+| The policy's `requires` loses `tests`, or its `evidence` goes from `standard` to `low` | `relaxation` | `requires narrowed`, `evidence lowered` |
```

- [ ] **Step 4: Run the package**

Run: `go test ./internal/factory/mergepolicy -count=1`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add internal/factory/mergepolicy website/content/docs
git commit -m "fix(factory): compare every field of a merge policy"
```

### Task 2: A repository's own file goes live only over a proven version (EP7)

A class its file writes `live` is served live when one of two proofs covers the version read: the class last served live (the same version, or a tighter one), or a promotion. Anything else runs in shadow, demoted, whatever the edits in between.

**Files:**
- Modify: `api/factory/v1alpha1/factoryconfig_types.go`, `charts/agent-factory/files/rules/factory.yaml`, `internal/app/factory.go`, `internal/app/factory_status.go`, `internal/app/maku_policy_online.go`, `internal/factory/evidence/service.go`, `internal/factory/mergepolicy/served.go`, `internal/factory/mergepolicy/watch.go`, `internal/factory/promote/recognize.go`, `internal/factory/statuswriter/desired.go`, `web/src/class-card.ts`
- Test: `internal/app/factory_status_test.go`, `internal/app/maku_policy_online_test.go`, `internal/factory/mergepolicy/authority_test.go`, `internal/factory/mergepolicy/bindings_watch_test.go`, `internal/factory/mergepolicy/proof_test.go` (new), `internal/factory/mergepolicy/structural_test.go`, `internal/factory/mergepolicy/watch_test.go`, `internal/factory/promote/held_test.go`, `internal/factory/promote/move_test.go`, `internal/factory/promote/recognize_test.go`, `internal/factory/statuswriter/bindings_test.go`, `web/test/class-card.test.ts`
- Docs: `website/content/docs/install/observability.md`, `website/content/docs/operate/merge-policies.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/alerts.md`, `website/content/docs/reference/merge-policies.md`, `website/content/docs/use/automation/merge-policies.md`, `website/content/docs/use/automation/policies-pages.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_repositories.yaml`, `charts/agent-factory/tests/golden/production-cnref-like.yaml`, `config/crd/maku.ogenki.io_repositories.yaml`, `internal/humanapi/ui/dist/assets/app.js`, `schemas/v1alpha1/repository.schema.json`, `website/static/schemas/v1alpha1/repository.schema.json`

**Interfaces:**
- Produces, in `mergepolicy`:
  - `func ClassJSON(cl config.Class) string` (`""` past 16 KiB) and `func ParseClass(s string) (config.Class, error)`. Task 3 uses both.
  - `func (w *Watch) SeedLive(repository string, served map[string]config.Class, promoted map[string]string)`: the classes the status says were served live, and the `Digest` of each recorded promotion.
  - `func (w *Watch) LastLive(repository string) map[string]config.Class`.
  - `Demotion.FirstFile bool`: demoted on the first file this process read.
- Produces: `BindingStatus.LiveClass string` (`liveClass`), and `statuswriter.Inputs.LastLive func(repository string) map[string]config.Class`.
- Renames `app.seedDemotionsFromRepositories` to `seedPolicyWatch`, same parameters.

- [ ] **Step 1: Write the failing tests**

`proof_test.go` is the acceptance test. The existing rigs now say what was served live before, since nothing else proves it.

Create `internal/factory/mergepolicy/proof_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

const (
	shadowDocs  = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow, maxModifiedLines: 10}\n  - {name: revert, mode: shadow}\n"
	loosestDocs = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 100}\n  - {name: revert, mode: shadow}\n"
	almostDocs  = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 99}\n  - {name: revert, mode: shadow}\n"
	noDocs      = "factory: aws-0\nmergePolicies:\n  - {name: revert, mode: shadow}\n"
	// brokenDocs names its factory, so the fence keeps it as the last valid file, and binds no valid policy.
	brokenDocs = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadwo}\n"
)

// A repository's own file takes a policy live only over the version last served live, or through a
// promotion: whatever the order of the edits, on the first read and across a restart too.
func TestOnlyAProvenVersionIsServedLive(t *testing.T) {
	served := func(body string) func(*testing.T, *Watch) {
		return func(_ *testing.T, w *Watch) { w.SeedLive("o/r", liveIn(w, body), nil) }
	}
	for name, tc := range map[string]struct {
		seed  func(*testing.T, *Watch) // the status a starting factory reads; nil has none
		files []string
		live  bool
	}{
		"raised by hand":                        {nil, []string{shadowDocs, liveDocs}, false},
		"raised by hand, then one line tighter": {nil, []string{shadowDocs, liveDocs, tighterDocs}, false},
		"the first read":                        {nil, []string{liveDocs}, false},
		"the first read, then tighter":          {nil, []string{liveDocs, tighterDocs}, false},
		"served live before the restart":        {served(liveDocs), []string{liveDocs}, true},
		"tightened during the restart":          {served(liveDocs), []string{tighterDocs}, true},
		"loosened during the restart":           {served(liveDocs), []string{looserDocs}, false},
		"relaxed, then one line under it":       {served(liveDocs), []string{loosestDocs, almostDocs}, false},
		"relaxed, then restored":                {served(liveDocs), []string{looserDocs, liveDocs}, true},
		"relaxed, then tighter than before":     {served(liveDocs), []string{looserDocs, tighterDocs}, true},
		"back to shadow, then raised by hand":   {served(liveDocs), []string{shadowDocs, liveDocs}, false},
		"removed, then added back live":         {served(liveDocs), []string{noDocs, liveDocs}, false},
		"invalid, then as it was":               {served(liveDocs), []string{brokenDocs, liveDocs}, true},
		"restarted while invalid, then raised":  {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(brokenDocs)) }, []string{brokenDocs, liveDocs}, false},
		"the last valid file alone is no proof": {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(liveDocs)) }, []string{liveDocs}, false},
		"demoted before the restart, no version": {func(t *testing.T, w *Watch) {
			w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
		}, []string{liveDocs, tighterDocs}, false},
		"demoted before the restart, then tighter": {func(t *testing.T, w *Watch) {
			served(liveDocs)(t, w)
			w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
		}, []string{looserDocs, tighterDocs}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			if tc.seed != nil {
				tc.seed(t, w)
			}
			for _, f := range tc.files {
				w.Observe(t.Context(), "o/r", []byte(f))
			}
			s, err := w.Authority("o/r")
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Classes["docs-links"].Class.Live; got != tc.live {
				t.Fatalf("live %v, want %v; demotions %+v", got, tc.live, w.Demotions("o/r"))
			}
			if _, demoted := w.Demotions("o/r")["docs-links"]; demoted == tc.live {
				t.Fatalf("live %v with demotions %+v", tc.live, w.Demotions("o/r"))
			}
		})
	}
}

// A promotion recorded before the restart proves the very version it took live, on the first read
// only: the same line restored by hand later is a new raise.
func TestARecordedPromotionProvesItsVersionOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		live  bool
	}{
		"the promoted version":           {[]string{liveDocs}, true},
		"another version":                {[]string{looserDocs}, false},
		"shadow, then the same by hand":  {[]string{shadowDocs, liveDocs}, false},
		"another version, then the same": {[]string{looserDocs, liveDocs}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			want, err := w.DigestOf("o/r", []byte(liveDocs), "docs-links")
			if err != nil {
				t.Fatal(err)
			}
			w.SeedLive("o/r", nil, map[string]string{"docs-links": want})
			for _, f := range tc.files {
				w.Observe(t.Context(), "o/r", []byte(f))
			}
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}

// LastLive is what the status keeps: the version served live, kept through a demotion, gone with
// the mode.
func TestLastLive(t *testing.T) {
	w, _, _ := authorityRig()
	for _, step := range []struct {
		file  string
		lines int // 0: none
	}{{liveDocs, 10}, {tighterDocs, 5}, {looserDocs, 5}, {shadowDocs, 0}} {
		w.Observe(t.Context(), "o/r", []byte(step.file))
		cl, ok := w.LastLive("O/R")["docs-links"]
		if ok != (step.lines > 0) || cl.MaxModifiedLines != step.lines {
			t.Fatalf("after %s: %+v %v, want %d lines", step.file, cl, ok, step.lines)
		}
	}
}

// Moving a repository from its central bindings to its own file keeps a live policy live when the
// file is no looser than the binding the platform served.
func TestAMoveToTheRepositorysFileKeepsALivePolicy(t *testing.T) {
	for name, tc := range map[string]struct {
		file string
		live bool
	}{"as exported": {liveDocs, true}, "looser than the binding": {looserDocs, false}} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			c := w.Cfg.(*config.Config)
			c.Repositories[0].ClassAuthority = config.ClassAuthorityCentral
			c.Repositories[0].Classes = liveIn(w, liveDocs)
			w.Observe(t.Context(), "o/r", []byte(tc.file))
			moved := *c
			moved.Hash = "moved"
			moved.Repositories = []config.Repository{c.Repositories[0]}
			moved.Repositories[0].ClassAuthority, moved.Repositories[0].Classes = config.ClassAuthorityRepository, nil
			moved.SetClassSource(w.Classes)
			w.Cfg = &moved
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}
```

```diff
--- a/internal/factory/mergepolicy/authority_test.go
+++ b/internal/factory/mergepolicy/authority_test.go
@@ -19,4 +19,28 @@ func (r *rec) PolicyChange(_ context.Context, _, class, change string) {
 // authorityRig is a Watch over one repository cut over to its own file (stage 4), at a clock the
-// test moves.
+// test moves, whose status says docs-links was served live as liveDocs declares it.
 func authorityRig() (*Watch, *rec, *time.Time) {
+	w, r, now := unprovenRig()
+	w.SeedLive("o/r", liveIn(w, liveDocs), nil)
+	return w, r, now
+}
+
+// liveIn are the classes body declares live, as o/r resolves them: what a status that says they
+// were served live seeds. None for an invalid file.
+func liveIn(w *Watch, body string) map[string]config.Class {
+	out := map[string]config.Class{}
+	f, err := Parse([]byte(body))
+	if err != nil {
+		return out
+	}
+	classes, _ := ResolveBindings(f, w.Cfg.Current().RepositoryFor("o/r"), w.Cfg.Current())
+	for name, r := range classes {
+		if r.Class.Live {
+			out[name] = r.Class
+		}
+	}
+	return out
+}
+
+// unprovenRig is authorityRig with nothing served live before.
+func unprovenRig() (*Watch, *rec, *time.Time) {
 	c := central()
@@ -53,3 +77,4 @@ func TestAuthority(t *testing.T) {
 		t.Run(name, func(t *testing.T) {
-			w, _, now := authorityRig()
+			w, _, now := unprovenRig()
+			w.SeedLive("o/r", liveIn(w, tc.body), nil)
 			if tc.body != "" {
@@ -97,3 +122,3 @@ func TestClassesPauseWhileThePolicyGivesNoAuthority(t *testing.T) {
 // MP8, D10: a valid file relaxing a live class runs that class in shadow, a tightening keeps it
-// live, and both are counted. A non-tightening edit keeps the demotion; a tightening lifts it.
+// live, and both are counted. Only a version no looser than the one last served live lifts it.
 func TestARelaxationReturnsTheClassToShadow(t *testing.T) {
@@ -126,7 +151,11 @@ func TestARelaxationReturnsTheClassToShadow(t *testing.T) {
 	}
-	w.Observe(t.Context(), "o/r", []byte(liveDocs)) // tighter than the relaxed file: lifts demotion
-	if s, _ := w.Authority("o/r"); !s.Classes["docs-links"].Class.Live {
-		t.Fatal("a tightening of the relaxed file lifts the demotion")
+	w.Observe(t.Context(), "o/r", []byte(liveDocs)) // tighter than the relaxed file, looser than the one served live
+	if s, _ := w.Authority("o/r"); s.Classes["docs-links"].Class.Live {
+		t.Fatal("a tightening of the relaxed file alone must not lift the demotion")
 	}
-	if want := []string{"docs-links tightening", "docs-links relaxation", "docs-links tightening"}; !slices.Equal(r.changes, want) {
+	w.Observe(t.Context(), "o/r", []byte(tighterDocs))
+	if s, _ := w.Authority("o/r"); !s.Classes["docs-links"].Class.Live {
+		t.Fatal("the version last served live lifts the demotion")
+	}
+	if want := []string{"docs-links tightening", "docs-links relaxation", "docs-links tightening", "docs-links tightening"}; !slices.Equal(r.changes, want) {
 		t.Fatalf("%q", r.changes)
--- a/internal/factory/mergepolicy/bindings_watch_test.go
+++ b/internal/factory/mergepolicy/bindings_watch_test.go
@@ -115,3 +115,4 @@ func TestExportRefusesALegacyServedRepository(t *testing.T) {
 
-// boundAuthorityRig is authorityRig with the repository's file binding the factory's policies.
+// boundAuthorityRig is authorityRig with the repository's file binding the factory's policies, and
+// bindingFile's live ones served live before.
 func boundAuthorityRig() (*Watch, *rec, *swapSource) {
@@ -126,2 +127,3 @@ func boundAuthorityRig() (*Watch, *rec, *swapSource) {
 	c.SetClassSource(w.Classes)
+	w.SeedLive("o/r", liveIn(w, bindingFile), nil)
 	return w, r, src
@@ -195,2 +197,3 @@ func TestAPolicyRelaxationDemotesALiveBinding(t *testing.T) {
 	body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
+	w.SeedLive("o/r", liveIn(w, string(body)), nil)
 	w.Observe(t.Context(), "o/r", body)
@@ -221,2 +224,28 @@ func TestAPolicyRelaxationDemotesALiveBinding(t *testing.T) {
 
+// The same relaxation published while the factory restarts: the first read is compared with the version
+// last served live, not with the file, which did not change.
+func TestAPolicyRelaxedDuringARestartDemotesALiveBinding(t *testing.T) {
+	body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
+	served := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$"}}}
+	relaxed := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$", "^b/.+$"}}}
+	for name, tc := range map[string]struct {
+		now  config.PolicySpec
+		live bool
+	}{"unchanged": {served, true}, "relaxed": {relaxed, false}} {
+		t.Run(name, func(t *testing.T) {
+			before, _, src := boundAuthorityRig()
+			src.c.Policies["paths"] = config.ServedPolicy{Spec: served, Generation: 1}
+			lastLive := liveIn(before, string(body))
+			w, _, src := boundAuthorityRig()
+			republish(w, src, "two", "paths", tc.now)
+			w.SeedLive("o/r", lastLive, nil)
+			w.SeedValid(t.Context(), "o/r", body)
+			w.Observe(t.Context(), "o/r", body)
+			if s, err := w.Authority("o/r"); err != nil || s.Classes["paths"].Class.Live != tc.live {
+				t.Fatalf("%v %+v, want live %v", err, s.Classes["paths"], tc.live)
+			}
+		})
+	}
+}
+
 // B11: one class's structural change, on resolved classes.
--- a/internal/factory/mergepolicy/structural_test.go
+++ b/internal/factory/mergepolicy/structural_test.go
@@ -88,2 +88,3 @@ func TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding(t *testing.T) {
 			body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
+			w.SeedLive("o/r", liveIn(w, string(body)), nil)
 			w.Observe(t.Context(), "o/r", body)
--- a/internal/factory/mergepolicy/watch_test.go
+++ b/internal/factory/mergepolicy/watch_test.go
@@ -136,2 +136,3 @@ func TestObserveRejectsStaleCommit(t *testing.T) {
 	// Commit the newer snapshot first (t2), then an older snapshot arrives late (t1 < t2).
+	w.SeedLive("o/r", liveIn(w, newer), nil)
 	w.observe(t.Context(), "o/r", []byte(newer), t2)
@@ -160,4 +161,4 @@ func TestObserveRejectsStaleCommit(t *testing.T) {
 // D10: a relaxation sets the demoted gauge and records the relaxed file hash; a restart (new
-// Watch seeded with that hash) keeps the class in shadow on the same file or a non-tightening
-// edit, and lifts it when a file with a different hash tightens the relaxed class.
+// Watch seeded with that hash and the version last served live) keeps the class in shadow on the
+// same file or a comment edit, and lifts it on a version no looser than the one served live.
 func TestDemotionPersistsAcrossRestartAndLiftsOnTightening(t *testing.T) {
```

```diff
--- a/internal/app/factory_status_test.go
+++ b/internal/app/factory_status_test.go
@@ -5,2 +5,4 @@ package app
 import (
+	"context"
+	"log/slog"
 	"testing"
@@ -9,2 +11,8 @@ import (
 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"sigs.k8s.io/controller-runtime/pkg/client/fake"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/runwatch"
 )
@@ -50 +58,62 @@ func TestStatusWithoutAFactoryConnection(t *testing.T) {
 }
+
+// quietRecorder is a mergepolicy.Recorder that keeps nothing.
+type quietRecorder struct{}
+
+func (quietRecorder) PolicyLoadError(context.Context, string, string)      {}
+func (quietRecorder) PolicyDivergence(context.Context, string, int)        {}
+func (quietRecorder) ForgetPolicyDivergence(string)                        {}
+func (quietRecorder) PolicyChange(context.Context, string, string, string) {}
+func (quietRecorder) PolicyDemoted(context.Context, string, string, bool)  {}
+
+// A starting factory serves a repository's live line only when Repository.status says that version,
+// or a looser one, was served live, or records the promotion that took it live.
+func TestAStartReadsWhatWasServedLive(t *testing.T) {
+	const file = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 10}]\n"
+	c := &config.Config{Factory: "aws-0", PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
+		Policies:     map[string]config.ServedPolicy{"docs-links": {Spec: config.PolicySpec{MergeClass: config.MergeClass{MaxModifiedLines: 10}}, Generation: 1}},
+		Repositories: []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}}
+	probe := &mergepolicy.Watch{Cfg: c, Metrics: quietRecorder{}}
+	probe.Observe(t.Context(), "o/r", []byte(file))
+	snap, _ := probe.Snapshot("o/r")
+	served := snap.Classes["docs-links"].Class
+	want, err := probe.DigestOf("o/r", []byte(file), "docs-links")
+	if err != nil || !served.Live {
+		t.Fatalf("setup: %v %+v", err, snap)
+	}
+	tighter := served
+	tighter.MaxModifiedLines = 5
+	recognized := []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionRecognized, Want: want}}
+	row := func(b factoryv1.BindingStatus) []factoryv1.BindingStatus {
+		b.Name = "docs-links"
+		return []factoryv1.BindingStatus{b}
+	}
+	sch, err := factoryScheme(runwatch.DefaultKind)
+	if err != nil {
+		t.Fatal(err)
+	}
+	for name, tc := range map[string]struct {
+		classes    []factoryv1.BindingStatus
+		promotions []factoryv1.PromotionIntent
+		live       bool
+	}{
+		"no status":                         {nil, nil, false},
+		"served live as it is":              {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: mergepolicy.ClassJSON(served)}), nil, true},
+		"served live, tighter":              {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: mergepolicy.ClassJSON(tighter)}), nil, false},
+		"a version that does not parse":     {row(factoryv1.BindingStatus{ServedMode: "live", LiveClass: "{"}), nil, false},
+		"a promotion, no row yet":           {nil, recognized, true},
+		"a promotion, since back to shadow": {row(factoryv1.BindingStatus{ServedMode: "shadow"}), recognized, false},
+		"a promotion still open":            {nil, []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionOpen, Want: want}}, false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			repo := &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: "O/r"},
+				Status: factoryv1.RepositoryStatus{Classes: tc.classes, Promotions: tc.promotions}}
+			w := &mergepolicy.Watch{Cfg: c, Metrics: quietRecorder{}}
+			seedPolicyWatch(t.Context(), fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).Build(), "ns", w, slog.New(slog.DiscardHandler))
+			w.Observe(t.Context(), "o/r", []byte(file))
+			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
+				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
+			}
+		})
+	}
+}
--- a/internal/factory/statuswriter/bindings_test.go
+++ b/internal/factory/statuswriter/bindings_test.go
@@ -204 +204,50 @@ func TestDesiredPersistsDemotedClass(t *testing.T) {
 }
+
+// A repository's own file has a row per policy too, and each row keeps the version last served
+// live, a demoted one's included: what the next start compares the file with.
+func TestDesiredKeepsTheVersionLastServedLive(t *testing.T) {
+	const repo = "Smana/cloud-native-ref"
+	docs, links, small := config.Class{Live: true, MaxModifiedLines: 10}, config.Class{Live: true, MaxModifiedLines: 5}, config.Class{Shadow: true}
+	held := links
+	held.Live, held.Shadow, held.MaxModifiedLines = false, true, 50
+	c := cfg(config.Repository{Name: repo, ClassAuthority: config.ClassAuthorityRepository,
+		Classes: map[string]config.Class{"docs": docs, "links": held, "small": small}})
+	c.PolicyManagement = config.PolicyManagement{Stage: config.StageManage}
+	in := Inputs{
+		Config: c, GitHubUp: true,
+		Outcomes: []configsource.Outcome{{Kind: resources.KindRepository, Name: "cloud-native-ref", Repository: repo, ObservedGeneration: 1, ServedGeneration: 1, Accepted: true}},
+		Demoted: func(string) map[string]mergepolicy.Demotion {
+			return map[string]mergepolicy.Demotion{"links": {Hash: "abc123"}}
+		},
+		LastLive: func(string) map[string]config.Class { return map[string]config.Class{"docs": docs, "links": links} },
+	}
+	st := Desired(in, nil, []v1alpha1.Repository{repoObj("cloud-native-ref", repo, 1)}, nil, nil, now).Repositories["cloud-native-ref"]
+	for name, want := range map[string]struct {
+		mode, served string
+		live         *config.Class
+	}{
+		"docs":  {config.ModeLive, config.ModeLive, &docs},
+		"links": {config.ModeLive, config.ModeShadow, &links},
+		"small": {config.ModeShadow, config.ModeShadow, nil},
+	} {
+		b := binding(t, st, name)
+		if b.Mode != want.mode || b.ServedMode != want.served || (b.LiveClass != "") != (want.live != nil) {
+			t.Fatalf("%s: %+v", name, b)
+		}
+		if want.live == nil {
+			continue
+		}
+		if got, err := mergepolicy.ParseClass(b.LiveClass); err != nil || got.MaxModifiedLines != want.live.MaxModifiedLines || !got.Live {
+			t.Fatalf("%s: %+v %v", name, got, err)
+		}
+	}
+	if len(st.Classes) != 3 || st.ClassCount != 3 || st.LiveCount != 1 {
+		t.Fatalf("%d rows, counts %d %d", len(st.Classes), st.ClassCount, st.LiveCount)
+	}
+	// A pass before the file's first read keeps what the last process served live.
+	c.Repositories[0].Classes, in.Demoted = nil, nil
+	st = Desired(in, nil, []v1alpha1.Repository{repoObj("cloud-native-ref", repo, 1)}, nil, nil, now).Repositories["cloud-native-ref"]
+	if b := binding(t, st, "docs"); b.LiveClass == "" || b.ServedMode != config.ModeDisabled || len(st.Classes) != 2 {
+		t.Fatalf("%+v", st.Classes)
+	}
+}
```

```diff
--- a/internal/factory/promote/held_test.go
+++ b/internal/factory/promote/held_test.go
@@ -269,2 +269,18 @@ func newHeldRig(t *testing.T, files ...string) *heldRig {
 
+// serve makes file, the watcher's next read, served live as it is: the version Repository.status
+// says was served live before this process started.
+func (r *heldRig) serve(t *testing.T, file string) {
+	t.Helper()
+	want, err := r.watch.DigestOf(heldRepo, []byte(file), "docs-links")
+	if err != nil {
+		t.Fatal(err)
+	}
+	r.watch.SeedLive(heldRepo, nil, map[string]string{"docs-links": want})
+	r.watch.Observe(t.Context(), heldRepo, []byte(file))
+	r.report.EvidenceFileHash = hashOf(file)
+	if classes, _ := r.watch.Classes(heldRepo); !classes["docs-links"].Live {
+		t.Fatalf("not served live: %+v", r.watch.Demotions(heldRepo))
+	}
+}
+
 // intend records an open raise of docs-links as Open would have: pull request 93, the head the
@@ -701,3 +717,4 @@ func TestStatusOnRepositoryHeldClass(t *testing.T) {
 	}
-	live := newHeldRig(t, liveFile) // a first read compares with nothing: served live
+	live := newHeldRig(t)
+	live.serve(t, liveFile)
 	live.git.pr = forge.PR{State: "MERGED"}
@@ -812,6 +829,8 @@ func TestOpenLiftGuards(t *testing.T) {
 		{
-			name:  "refuses policy_moving when the watcher holds no demotion of the class",
-			read:  []string{looserFile}, // a first read demotes nothing
-			setup: func(_ *testing.T, r *heldRig) { r.git.file = looserFile },
-			want:  ErrPolicyMoving,
+			name: "refuses policy_moving when the watcher holds no demotion of the class",
+			setup: func(t *testing.T, r *heldRig) {
+				r.serve(t, looserFile)
+				r.git.file = looserFile
+			},
+			want: ErrPolicyMoving,
 		},
--- a/internal/factory/promote/move_test.go
+++ b/internal/factory/promote/move_test.go
@@ -49,2 +49,5 @@ func TestAMoveNeitherDemotesNorPromotes(t *testing.T) {
 			r, at := movedRig(t)
+			if c.before == liveFile {
+				r.serve(t, liveFile)
+			}
 			at(repopath.OldFile, c.before)
@@ -70,4 +73,4 @@ func TestAPromotionIsRecognisedAcrossTheMove(t *testing.T) {
 	for name, read := range map[string][]string{
-		"this replica demoted the raise":        {heldFile, liveFile},
-		"this replica served it from the start": {liveFile},
+		"this replica demoted the raise":       {heldFile, liveFile},
+		"this replica started after the merge": {liveFile},
 	} {
@@ -76,3 +79,3 @@ func TestAPromotionIsRecognisedAcrossTheMove(t *testing.T) {
 			at(repopath.OldFile, heldFile)
-			if len(read) == 1 { // a replica started after the merge: its first read compares with nothing
+			if len(read) == 1 { // its first read is the merged file
 				r, at = movedRig(t)
--- a/internal/factory/promote/recognize_test.go
+++ b/internal/factory/promote/recognize_test.go
@@ -342,4 +342,3 @@ func TestRecognizeALift(t *testing.T) {
 
-// A lift the leader serves as proposed with no demotion of its own (its first read was the merged
-// annotation) records the relaxed file the lift was opened against, not the merged file: a follower
+// A lift whose merged annotation is the leader's first read records the relaxed file the lift was opened against, not the merged file: a follower
 // demoted the relaxation, and lifts it once its served class is the want.
@@ -355,3 +354,3 @@ func TestRecognizeALiftAFollowerDemoted(t *testing.T) {
 	}
-	r := newHeldRig(t, string(lifted)) // the leader: a first read compares with nothing
+	r := newHeldRig(t, string(lifted)) // the leader, started after the merge
 	f.intents = r.intents
@@ -385,3 +384,4 @@ func TestRecognizeALiftWithoutItsDemotedFileWaits(t *testing.T) {
 	}
-	r = newHeldRig(t, string(lifted))
+	r = newHeldRig(t)
+	r.serve(t, string(lifted))
 	in := r.intend(t)
@@ -432,4 +432,24 @@ func (r *heldRig) follower(t *testing.T, files ...string) *heldRig {
 
-// A class the leader already serves live as proposed, with no demotion of its own (its first read
-// compared with nothing), is recognised under the file the merge produced: the policy file at the
+// A leader started after the merge first reads the raise in a later file, and a follower read it
+// in the merged one: each lifts its own demotion of the class as promoted.
+func TestRecognizeAfterARestartPastTheMerge(t *testing.T) {
+	later := liveFile + "# an unrelated commit after the merge\n"
+	r := newHeldRig(t, later)
+	r.intend(t)
+	if err := r.recognizer(&fakePRForge{pr: mergedPR(), files: map[string]string{mergeSHA: liveFile}}).RecognizeOnce(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || len(r.watch.Demotions(heldRepo)) != 0 {
+		t.Fatalf("the leader: %+v %v", in, r.watch.Demotions(heldRepo))
+	}
+	f := r.follower(t, heldFile, liveFile, later)
+	rec := f.recognizer(&fakePRForge{err: errors.New("a follower reads no pull request")})
+	rec.Leader = func() bool { return false }
+	if err := rec.RecognizeOnce(t.Context()); err != nil || len(f.watch.Demotions(heldRepo)) != 0 {
+		t.Fatalf("the follower kept its demotion: %v %v", err, f.watch.Demotions(heldRepo))
+	}
+}
+
+// A class the leader already serves live as proposed, with no demotion of its own (the version it
+// served live before is no looser), is recognised under the file the merge produced: the policy file at the
 // merge commit. A follower demoted that file on reading the raise, whether or not the leader now
@@ -454,3 +474,4 @@ func TestRecognizeAClassAlreadyServedAsProposed(t *testing.T) {
 		t.Run(name, func(t *testing.T) {
-			r := newHeldRig(t, tc.leader)
+			r := newHeldRig(t)
+			r.serve(t, tc.leader)
 			r.intend(t)
--- a/internal/app/maku_policy_online_test.go
+++ b/internal/app/maku_policy_online_test.go
@@ -340,3 +340,3 @@ func TestPolicyCLISaysAPolicyIsDemoted(t *testing.T) {
 	for _, want := range []string{
-		"Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Promote to serve it live as written, or tighten it in the file.",
+		"Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Promote it to serve it live as written, or restore the version last served live in the file.",
 		"Blocks promotion: No rollback drill on this repository yet.",
@@ -354,3 +354,3 @@ func TestPolicyCLISaysAPolicyIsDemoted(t *testing.T) {
 // propose, with no promotion open. A policy the file does not bind, or whose mode line maku cannot
-// annotate, gets none, and a demoted one maku cannot lift is told only to tighten it.
+// annotate, gets none, and a demoted one maku cannot lift is told only to restore the version served live.
 func TestPolicyExplainOffersPromoteOnlyWhereTheCardDoes(t *testing.T) {
@@ -364,3 +364,3 @@ func TestPolicyExplainOffersPromoteOnlyWhereTheCardDoes(t *testing.T) {
 		{policy: "glossary"},
-		{policy: "notes", want: []string{"Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Tighten it in the file to serve it live."},
+		{policy: "notes", want: []string{"Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Restore the version last served live in the file."},
 			not: []string{"Promote to serve it live"}},
@@ -445,3 +445,3 @@ func TestPolicyExplainOfADemotedPolicyWithAnOpenPromotion(t *testing.T) {
 	for _, want := range []string{
-		"Demoted: a merged edit relaxed this live policy (allowedFiles widened). It runs in shadow until maku's promotion pull request is merged unchanged.",
+		"Demoted: no promotion covers this live policy as written (allowedFiles widened). It runs in shadow until maku's promotion pull request is merged unchanged.",
 		"Pull request #92 open: merge it unchanged. https://github.com/Smana/a/pull/92",
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -221,3 +221,3 @@ describe("a class card", () => {
     expect(c.querySelector(".class-demoted")?.textContent).toBe(
-      "Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Promote to serve it live as written, or tighten it in the file.");
+      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Promote it to serve it live as written, or restore the version last served live in the file.");
     expect(c.querySelector(".promote-where")).toBeNull();
@@ -228,3 +228,3 @@ describe("a class card", () => {
   });
-  it("tells a demoted class maku cannot annotate only to tighten it, and offers no promotion", () => {
+  it("tells a demoted class maku cannot annotate only to restore the version served live, and offers no promotion", () => {
     const p = page();
@@ -237,3 +237,3 @@ describe("a class card", () => {
     expect(c.querySelector(".class-demoted")?.textContent).toBe(
-      "Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Tighten it in the file to serve it live.");
+      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). Restore the version last served live in the file.");
     expect(c.textContent).not.toContain("Promote to serve it live");
@@ -252,3 +252,3 @@ describe("a class card", () => {
     expect(c.querySelector(".class-demoted")?.textContent).toBe(
-      "Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). It runs in shadow until maku's promotion pull request is merged unchanged.");
+      "Demoted: no promotion covers this live policy as written (maxModifiedLines raised or removed). It runs in shadow until maku's promotion pull request is merged unchanged.");
     expect(c.querySelector(".promotion-intent")?.textContent).toBe("Pull request #94 open: merge it unchanged.");
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/mergepolicy ./internal/factory/promote ./internal/factory/statuswriter ./internal/app -count=1`
Expected: none of the four compiles.

```text
mergepolicy/proof_test.go:24:43: w.SeedLive undefined (type *Watch has no field or method SeedLive)
mergepolicy/proof_test.go:114:15: w.LastLive undefined (type *Watch has no field or method LastLive)
promote/held_test.go:278:10: r.watch.SeedLive undefined (type *mergepolicy.Watch has no field or method SeedLive)
statuswriter/bindings_test.go:222:3: unknown field LastLive in struct literal of type Inputs
statuswriter/bindings_test.go:240:30: undefined: mergepolicy.ParseClass
app/factory_status_test.go:112:4: undefined: seedPolicyWatch
```

- [ ] **Step 3: Keep a proof per live class, and decide on it**

`prove` replaces `demote`: it compares with the class last served live, not with the relaxed one.

```diff
--- a/internal/factory/mergepolicy/watch.go
+++ b/internal/factory/mergepolicy/watch.go
@@ -10,2 +10,3 @@ import (
 	"log/slog"
+	"maps"
 	"slices"
@@ -53,2 +54,5 @@ type Demotion struct {
 	FirstRead time.Time
+	// FirstFile is a demotion made on the first valid file this process read: its Hash may be of a
+	// later file than the one a promotion merged before the process started.
+	FirstFile bool
 }
@@ -58,4 +62,24 @@ type demotedClass struct {
 	why       []string
-	relaxed   *Resolved // nil when seeded from Repository.status until the relaxed file is observed
 	firstRead time.Time
+	firstFile bool
+}
+
+// proof is why a class may be served live: the class last served live, which a later version may
+// tighten and never relax, or, for a promotion recorded before this process started, the Digest of
+// the one version it took live. The zero proof covers nothing.
+type proof struct {
+	class  *Resolved
+	digest string
+}
+
+// covers is whether next may be served live under p, and why not.
+func (p proof) covers(next Resolved) (bool, []string) {
+	switch {
+	case p.class != nil:
+		c := resolvedChange(*p.class, next)
+		return c.Kind != KindRelaxation, c.Why
+	case p.digest != "":
+		return p.digest == Digest(next), []string{"not the version its promotion took live"}
+	}
+	return false, []string{"never served live: promote it"}
 }
@@ -104,3 +128,4 @@ type Watch struct {
 	lastBinding map[string]map[string]Resolved     // each repository's bindings' last resolved classes (B9)
-	demoted     map[string]map[string]demotedClass // a cut-over repository's relaxed live classes
+	demoted     map[string]map[string]demotedClass // a cut-over repository's live classes held in shadow
+	live        map[string]map[string]proof        // each repository's classes last served live
 	evaluations int                                // files parsed and validated, for the cache's test
@@ -166,2 +191,5 @@ func (w *Watch) observe(ctx context.Context, repository string, body []byte, rea
 	}
+	if w.live == nil {
+		w.live = map[string]map[string]proof{}
+	}
 	if cur, ok := w.state[key]; ok && read.Before(cur.Read) {
@@ -173,20 +201,10 @@ func (w *Watch) observe(ctx context.Context, repository string, body []byte, rea
 		if cfg.RepositoryAuthoritative(rc) {
-			for class, d := range w.demoted[key] {
-				nextRes, present := s.Classes[class]
-[… 14 lines removed …]
-				lifted = append(lifted, liftedCmp...)
+			// The file is compared again under a new config too: a policy edit changes its classes.
+			prior, ok := w.valid[key]
+			if ok && (prior.Hash != s.Hash || prior.cfgHash != s.cfgHash) {
+				changes = slices.DeleteFunc(StructuralResolved(prior.Classes, s.Classes), func(c Change) bool { return c.Kind == KindUnchanged })
 			}
+			newlyDemoted, lifted = w.prove(key, s, changes, prior.Read.IsZero()) // a seeded file was never read here
+		} else {
+			w.live[key] = liveOf(rc.Classes) // the platform's own bindings are the proof a move to the file starts from
 		}
@@ -204,6 +222,2 @@ func (w *Watch) observe(ctx context.Context, repository string, body []byte, rea
 		w.Metrics.PolicyChange(ctx, repository, c.Class, c.Kind)
-		if c.Kind == KindRelaxation {
-			w.log().Warn("repository merge policy relaxed: the class runs in shadow", "repository", repository,
-				"class", c.Class, "hash", s.Hash, "why", c.Why)
-		}
 	}
@@ -211,2 +225,4 @@ func (w *Watch) observe(ctx context.Context, repository string, body []byte, rea
 		w.Metrics.PolicyDemoted(ctx, repository, class, true)
+		w.log().Warn("repository merge policy relaxed: the class runs in shadow", "repository", repository,
+			"class", class, "hash", s.Hash, "why", w.Demotions(repository)[class].Why)
 	}
@@ -383,2 +399,46 @@ func (w *Watch) SeedDemotions(ctx context.Context, repository string, demoted ma
 
+// SeedLive restores, at startup, the classes repository's status says were last served live, and
+// the Digest of each version a recorded promotion took live where the status names no class: what
+// the first read is compared with. A class with neither is served live only once promoted.
+func (w *Watch) SeedLive(repository string, served map[string]config.Class, promoted map[string]string) {
+	proofs := liveOf(served)
+	for class, digest := range promoted {
+		if _, ok := proofs[class]; !ok && digest != "" {
+			proofs[class] = proof{digest: digest}
+		}
+	}
+	w.mu.Lock()
+	defer w.mu.Unlock()
+	if w.live == nil {
+		w.live = map[string]map[string]proof{}
+	}
+	w.live[strings.ToLower(repository)] = proofs
+}
+
+// LastLive are repository's classes as last served live, a demoted one's included: what
+// Repository.status keeps for the next start.
+func (w *Watch) LastLive(repository string) map[string]config.Class {
+	w.mu.RLock()
+	defer w.mu.RUnlock()
+	out := map[string]config.Class{}
+	for name, p := range w.live[strings.ToLower(repository)] {
+		if p.class != nil {
+			out[name] = p.class.Class
+		}
+	}
+	return out
+}
+
+// liveOf are the proofs of classes, the live ones.
+func liveOf(classes map[string]config.Class) map[string]proof {
+	out := map[string]proof{}
+	for name, cl := range classes {
+		if cl.Live {
+			r := resolvedOf(cl)
+			out[name] = proof{class: &r}
+		}
+	}
+	return out
+}
+
 // Demotions returns a snapshot of the classes currently demoted for repository.
@@ -393,3 +453,3 @@ func (w *Watch) Demotions(repository string) map[string]Demotion {
 	for class, d := range m {
-		out[class] = Demotion{Hash: d.hash, Why: slices.Clone(d.why), FirstRead: d.firstRead}
+		out[class] = Demotion{Hash: d.hash, Why: slices.Clone(d.why), FirstRead: d.firstRead, FirstFile: d.firstFile}
 	}
@@ -402,4 +462,3 @@ func (w *Watch) Demotions(repository string) map[string]Demotion {
 // waits while there is none. It returns whether a demotion was lifted; it does nothing when the
-// class is not demoted. The tightening lift (demote) and the "no longer live" lift (observe)
-// are unchanged: each ends in the same delete, and the first one wins.
+// class is not demoted. The class it lifts becomes the one last served live.
 func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string) bool {
@@ -416,2 +475,3 @@ func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string
 		delete(w.demoted[key], class)
+		w.live[key][class] = proof{class: &r} // a demoted class was read, so prove made the map
 	}
@@ -431,49 +491,61 @@ func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string
 
-// demote compares a cut-over repository's new valid file with its last (MP8), under w.mu: a
-// relaxation of a class the new file declares live runs that class in shadow until a promotion PR
-[… 9 lines removed …]
-		changes, err = Structural(last.File, next.File, rc, cfg)
+// prove decides, under w.mu, which of the classes next declares live are served live: those the
+// class last served live covers (it is the same version or a tighter one). Any other runs in shadow
+// until such a version, or a promotion, lifts it, whatever the edits between and whether this
+// process read them. A class next no longer declares live loses its demotion and its proof, so
+// raising it again by hand proves nothing. changes are next's from the previous file; firstFile is
+// whether next is the first valid file this process read.
+func (w *Watch) prove(key string, next Snapshot, changes []Change, firstFile bool) (newlyDemoted, lifted []string) {
+	if w.live[key] == nil {
+		w.live[key] = map[string]proof{}
 	}
-	if err != nil {
-		changes = nil
-		for name := range next.Classes {
-			changes = append(changes, Change{Class: name, Kind: KindRelaxation, Why: []string{err.Error()}})
+	if w.demoted[key] == nil {
+		w.demoted[key] = map[string]demotedClass{}
+	}
+	proofs, demoted := w.live[key], w.demoted[key]
+	live := func(class string) bool { return next.Classes[class].Class.Live }
+	for class := range demoted {
+		if !live(class) {
+			delete(demoted, class)
+			lifted = append(lifted, class)
 		}
 	}
-	for _, c := range changes {
-		if c.Kind == KindUnchanged {
+	for class := range proofs {
+		if !live(class) {
+			delete(proofs, class)
+		}
+	}
+	for _, class := range slices.Sorted(maps.Keys(next.Classes)) {
+		r := next.Classes[class]
+		if !r.Class.Live {
 			continue
 		}
-		out = append(out, c)
-		switch {
-[… 17 lines removed …]
-				}
+		d, held := demoted[class]
+		covered, why := proofs[class].covers(r)
+		if covered {
+			proofs[class] = proof{class: &r}
+			if held {
+				delete(demoted, class)
+				lifted = append(lifted, class)
 			}
+			continue
 		}
+		if proofs[class].class == nil {
+			delete(proofs, class) // a recorded promotion covers its version on the first read only
+		}
+		i := slices.IndexFunc(changes, func(c Change) bool { return c.Class == class && c.Kind == KindRelaxation })
+		if held && i < 0 {
+			continue // demoted already, and this file relaxes nothing more
+		}
+		if i >= 0 && proofs[class].class == nil {
+			why = changes[i].Why // what this edit did, rather than that no version was ever live
+		}
+		at := next.Read
+		if held && d.hash == next.Hash && !d.firstRead.IsZero() {
+			at, firstFile = d.firstRead, d.firstFile // the same file demoted again (a config re-comparison): first read then
+		}
+		demoted[class] = demotedClass{hash: next.Hash, why: slices.Clone(why), firstRead: at, firstFile: firstFile}
+		newlyDemoted = append(newlyDemoted, class)
 	}
-	return out, newlyDemoted, lifted
+	return newlyDemoted, lifted
 }
--- a/internal/factory/mergepolicy/served.go
+++ b/internal/factory/mergepolicy/served.go
@@ -7,3 +7,5 @@ import (
 	"encoding/hex"
+	"encoding/json"
 	"errors"
+	"fmt"
 	"strings"
@@ -31,2 +33,25 @@ func Digest(r Resolved) string {
 
+// maxClassJSON is what Repository.status keeps of one class (BindingStatus.liveClass's MaxLength).
+const maxClassJSON = 16384
+
+// ClassJSON is cl as Repository.status keeps it, "" when it is too long to keep: a class kept
+// nowhere proves nothing at the next start.
+func ClassJSON(cl config.Class) string {
+	s := jsonOf(cl)
+	if len(s) > maxClassJSON {
+		return ""
+	}
+	return s
+}
+
+// ParseClass reads what ClassJSON wrote. A field this release no longer has is dropped, one it
+// added since reads as unset.
+func ParseClass(s string) (config.Class, error) {
+	var cl config.Class
+	if err := json.Unmarshal([]byte(s), &cl); err != nil {
+		return config.Class{}, fmt.Errorf("mergepolicy: a class kept on the status: %w", err)
+	}
+	return cl, nil
+}
+
 // DigestOf is the Digest of class as body resolves it for repository under the current config:
```

- [ ] **Step 4: Keep the version in the status**

A policy of the repository's own file now has a row in `status.classes[]` too.

```diff
--- a/api/factory/v1alpha1/factoryconfig_types.go
+++ b/api/factory/v1alpha1/factoryconfig_types.go
@@ -247,3 +247,3 @@ type RepositoryStatus struct {
 	LiveCount int `json:"liveCount"`
-	// Classes is one entry per binding (B10).
+	// Classes is one entry per binding (B10), of the Repository or of the repository's own file.
 	// +listType=map
@@ -332,2 +332,8 @@ type BindingStatus struct {
 	DemotedHash string `json:"demotedHash,omitempty"`
+	// LiveClass is the policy as resolved when it was last served live, as JSON, kept through a
+	// demotion: the version a later one is compared with, across restarts too. A string, so the API
+	// server neither defaults nor refuses a field of it.
+	// +kubebuilder:validation:MaxLength=16384
+	// +optional
+	LiveClass string `json:"liveClass,omitempty"`
 	// +kubebuilder:validation:MaxLength=63
--- a/internal/factory/statuswriter/desired.go
+++ b/internal/factory/statuswriter/desired.go
@@ -60,2 +60,3 @@ const (
 	maxConsumers       = 64 // MergePolicyStatus.consumers MaxItems (B10)
+	maxClasses         = 32 // RepositoryStatus.classes MaxItems
 )
@@ -79,2 +80,5 @@ type Inputs struct {
 	Demoted func(repository string) map[string]mergepolicy.Demotion
+	// LastLive is the repository's classes as last served live (mergepolicy.Watch.LastLive), a
+	// demoted one's included; nil when policyManagement.read is off.
+	LastLive func(repository string) map[string]config.Class
 	// Decisions is the latest decision per class of the repository.
@@ -345,2 +349,11 @@ func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Re
 	}
+	var lastLive map[string]config.Class
+	if d.in.LastLive != nil {
+		lastLive = d.in.LastLive(rc.Name)
+	}
+	keepLive := func(b *v1alpha1.BindingStatus) {
+		if cl, ok := lastLive[b.Name]; ok {
+			b.LiveClass = mergepolicy.ClassJSON(cl)
+		}
+	}
 	seenClass := map[string]bool{}
@@ -349,12 +362,3 @@ func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Re
 		for _, b := range o.Bindings {
-			servedMode := config.ModeDisabled
-			if cl, ok := rc.Classes[b.Name]; ok {
-[… 7 lines removed …]
-			bs := v1alpha1.BindingStatus{Name: b.Name, Mode: b.Mode, ServedMode: servedMode, Accepted: b.Accepted, Reason: b.Reason, Message: truncate(b.Message, maxBindingMessage)}
+			bs := v1alpha1.BindingStatus{Name: b.Name, Mode: b.Mode, ServedMode: modeOf(rc.Classes[b.Name]), Accepted: b.Accepted, Reason: b.Reason, Message: truncate(b.Message, maxBindingMessage)}
 			if b.Served {
@@ -374,2 +378,3 @@ func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Re
 			stamp(&bs)
+			keepLive(&bs)
 			st.Classes = append(st.Classes, bs)
@@ -393,3 +398,22 @@ func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Re
 		stamp(&bs)
+		keepLive(&bs)
 		st.Classes = append(st.Classes, bs)
+		seenClass[name] = true
+	}
+	if st.Authority == config.ClassAuthorityRepository { // the file's own policies have no binding on the object
+		names := slices.Collect(maps.Keys(rc.Classes))
+		names = append(names, slices.Collect(maps.Keys(lastLive))...) // kept before the file's first read too
+		slices.Sort(names)
+		for _, name := range slices.Compact(names) {
+			if seenClass[name] || len(st.Classes) >= maxClasses {
+				continue
+			}
+			bs := v1alpha1.BindingStatus{Name: name, Mode: modeOf(rc.Classes[name]), ServedMode: modeOf(rc.Classes[name]), Accepted: true}
+			if _, ok := lastLive[name]; ok {
+				bs.Mode = config.ModeLive // served otherwise only while the file is unread or gives no authority
+			}
+			stamp(&bs)
+			keepLive(&bs)
+			st.Classes = append(st.Classes, bs)
+		}
 	}
@@ -690,2 +714,13 @@ func fileNotes(snap mergepolicy.Snapshot) string {
 
+// modeOf is the mode a resolved class is served in: disabled when nothing serves.
+func modeOf(cl config.Class) string {
+	switch {
+	case cl.Live:
+		return config.ModeLive
+	case cl.Shadow:
+		return config.ModeShadow
+	}
+	return config.ModeDisabled
+}
+
 func truncate(s string, n int) string {
```

Run: `task crd:gen`
Expected: it changes the `repositories` CRD in `config/crd` and `charts/agent-factory-crds/files`, and `repository.schema.json` in `schemas` and `website/static/schemas`.

- [ ] **Step 5: Seed the watcher at startup**

```diff
--- a/internal/app/factory_status.go
+++ b/internal/app/factory_status.go
@@ -16,2 +16,3 @@ import (
 	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/configsource"
@@ -55,2 +56,3 @@ func factoryStatusInputs(ns string, src *configsource.Source, c client.Reader, c
 			in.Demoted = w.Demotions
+			in.LastLive = w.LastLive
 		}
@@ -81,5 +83,7 @@ func factoryStatusInputs(ns string, src *configsource.Source, c client.Reader, c
 
-// seedDemotionsFromRepositories restores persisted demotions from Repository.status.classes[]
-// at startup so a factory restart does not silently lift a relaxation demotion.
-func seedDemotionsFromRepositories(ctx context.Context, r client.Reader, ns string, w *mergepolicy.Watch, log *slog.Logger) {
+// seedPolicyWatch restores, at startup, what each Repository.status says of the policies served
+// live: the demotions, so a restart lifts none, and the version last served live, the only one the
+// first read is served live over. A class with no row at all is proved by the promotion recorded
+// for it: a status written before liveClass existed has none.
+func seedPolicyWatch(ctx context.Context, r client.Reader, ns string, w *mergepolicy.Watch, log *slog.Logger) {
 	if r == nil || w == nil {
@@ -90,3 +94,3 @@ func seedDemotionsFromRepositories(ctx context.Context, r client.Reader, ns stri
 		if !apimeta.IsNoMatchError(err) && !apierrors.IsNotFound(err) && log != nil {
-			log.Warn("policy watch: repositories not read for demotion restore", "error", err)
+			log.Warn("policy watch: repositories not read, live policies of repository files serve in shadow", "error", err)
 		}
@@ -96,4 +100,11 @@ func seedDemotionsFromRepositories(ctx context.Context, r client.Reader, ns stri
 		repo := &repos.Items[i]
-		demoted := map[string]string{}
+		demoted, promoted := map[string]string{}, map[string]string{}
+		served := map[string]config.Class{}
+		for _, p := range repo.Status.Promotions {
+			if p.State == factoryv1.PromotionRecognized {
+				promoted[p.Class] = p.Want
+			}
+		}
 		for _, c := range repo.Status.Classes {
+			delete(promoted, c.Name) // the row says what is served now, whatever was promoted once
 			if c.DemotedHash != "" {
@@ -101,6 +112,14 @@ func seedDemotionsFromRepositories(ctx context.Context, r client.Reader, ns stri
 			}
+			if c.LiveClass == "" {
+				continue
+			}
+			cl, err := mergepolicy.ParseClass(c.LiveClass)
+			if err != nil {
+				log.Warn("policy watch: the version last served live not read", "repository", repo.Spec.Repository, "class", c.Name, "error", err)
+				continue
+			}
+			served[c.Name] = cl
 		}
-		if len(demoted) > 0 {
-			w.SeedDemotions(ctx, repo.Spec.Repository, demoted)
-		}
+		w.SeedDemotions(ctx, repo.Spec.Repository, demoted)
+		w.SeedLive(repo.Spec.Repository, served, promoted)
 	}
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -547,3 +547,3 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 			}}
-		seedDemotionsFromRepositories(ctx, mgr.GetAPIReader(), ns, w, log)
+		seedPolicyWatch(ctx, mgr.GetAPIReader(), ns, w, log)
 		policyWatch = w
```

- [ ] **Step 6: Let a promotion lift a demotion made on the first file**

A factory that starts after the merge demotes the promoted file it reads first, so its hash cannot be the one recorded.

```diff
--- a/internal/factory/promote/recognize.go
+++ b/internal/factory/promote/recognize.go
@@ -248,6 +248,8 @@ func (r *Recognizer) RecognizeOnce(ctx context.Context) error {
 // reapply lifts this replica's demotion of the very file a recognised promotion lifted, and of no
-// other: a later relaxation is another file, and LiftDemotion still checks want. It lifts only a
-// demotion first read no later than liftSettle after the decision: the intent stays on status, and
-// a file restored to the same bytes later (a tighten, then a revert) is a new hand edit no earlier
-// decision covers. An intent with no decision time lifts nothing.
+// other: a later relaxation is another file, and LiftDemotion still checks want. A demotion made on
+// this process's first file is lifted on want alone: a replica started since the merge may have read
+// a later file first. It lifts only a demotion first read no later than liftSettle after the
+// decision: the intent stays on status, and a file restored to the same bytes later (a tighten, then
+// a revert) is a new hand edit no earlier decision covers. An intent with no decision time lifts
+// nothing.
 //
@@ -270,3 +272,3 @@ func (r *Recognizer) reapply(ctx context.Context, repository string, in factoryv
 	d, ok := r.Watch.Demotions(repository)[in.Class]
-	if !ok || d.Hash != in.LiftedHash || d.FirstRead.After(in.DecidedAt.Add(liftSettle)) {
+	if !ok || (d.Hash != in.LiftedHash && !d.FirstFile) || d.FirstRead.After(in.DecidedAt.Add(liftSettle)) {
 		return
@@ -389,27 +391,6 @@ func (r *Recognizer) recognize(ctx context.Context, rc *config.Repository, in fa
 	switch {
-	case served.Digest == in.Want && served.Live && served.Demoted:
-		d, ok := r.Watch.Demotions(repository)[in.Class]
-[… 11 lines removed …]
-		lifted = in.DemotedHash
 	case served.Digest == in.Want && served.Live:
-		// Nothing demoted here (this replica's first read compared with nothing, or a tightening
-		// lifted it), but another replica may hold the raise demoted. It demoted the file it read the
-		// raise in: the file the merge produced, the policy file at the merge commit. That file is
-		// recorded, not the file served here, which a later commit may have moved on.
-		h, err := mergedFile(ctx, f, pr)
-		if err != nil || h == "" {
-			stuck = "merged_file_unread"
-			return err // unread: decide nothing, the next pass reads it again
+		if lifted, stuck, err = r.demotedFile(ctx, f, repository, in, pr, served.Demoted); lifted == "" {
+			return err // decide nothing: the next pass reads it again
 		}
-		lifted = h
 	case served.Digest != in.Want && served.Read.After(pr.MergedAt.Add(settle)):
@@ -429,2 +410,30 @@ func (r *Recognizer) recognize(ctx context.Context, rc *config.Repository, in fa
 
+// demotedFile is the SHA-256 of the file whose demotion a verified promotion lifts on every replica,
+// or "" and why it is not known yet. It is the file this replica demoted when it saw the policy file
+// change. One that serves the class live already, or started since the merge, names what the others
+// demoted: the relaxed file a lift was opened against, or the file a raise's merge produced, which a
+// later commit may have moved on from.
+func (r *Recognizer) demotedFile(ctx context.Context, f PRForge, repository string, in factoryv1.PromotionIntent, pr forge.PR, demoted bool) (hash, stuck string, err error) {
+	if demoted {
+		d, ok := r.Watch.Demotions(repository)[in.Class]
+		if !ok {
+			return "", "", nil // lifted between the two reads: the next pass reads the class served
+		}
+		if !d.FirstFile {
+			return d.Hash, "", nil
+		}
+	}
+	if in.Kind == factoryv1.PromotionKindLift {
+		if !isSHA256(in.DemotedHash) {
+			return "", "no_demoted_file", nil // nothing a follower could lift
+		}
+		return in.DemotedHash, "", nil
+	}
+	hash, err = mergedFile(ctx, f, pr)
+	if err != nil || hash == "" {
+		return "", "merged_file_unread", err
+	}
+	return hash, "", nil
+}
+
 // warnUndecided says at warn that a verified merge is still undecided more than undecidedAfter
```

- [ ] **Step 7: Say it in the CLI, the pages, the alert and the upgrade note**

```diff
--- a/internal/app/maku_policy_online.go
+++ b/internal/app/maku_policy_online.go
@@ -308,4 +308,4 @@ func printPolicies(out interface{ Write([]byte) (int, error) }, rows []policyRow
 // (D10, RP7): with maku's promotion pull request open, its merge; where maku cannot annotate the
-// mode line (lift_refused), a tightening only; else a promotion or a tightening. The web class card
-// says the same.
+// mode line (lift_refused), the version last served live only; else either. The web class card says
+// the same.
 func demotedLine(why string, promotionOpen, liftRefused bool) string {
@@ -314,3 +314,3 @@ func demotedLine(why string, promotionOpen, liftRefused bool) string {
 	}
-	next := "Promote to serve it live as written, or tighten it in the file."
+	next := "Promote it to serve it live as written, or restore the version last served live in the file."
 	switch {
@@ -319,5 +319,5 @@ func demotedLine(why string, promotionOpen, liftRefused bool) string {
 	case liftRefused:
-		next = "Tighten it in the file to serve it live."
+		next = "Restore the version last served live in the file."
 	}
-	return "Demoted: a merged edit relaxed this live policy" + why + ". " + next
+	return "Demoted: no promotion covers this live policy as written" + why + ". " + next
 }
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -75,4 +75,4 @@ type ClassReport struct {
 	Mode string `json:"mode"`
-	// Reason says why the served mode is not the one written: relaxed, a merged edit relaxed the
-	// live class, which runs in shadow until a later edit tightens it (D10).
+	// Reason says why the served mode is not the one written: relaxed, no promotion covers the
+	// version the file writes live, which runs in shadow until one does (D10).
 	Reason string `json:"reason,omitempty"`
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -32,3 +32,3 @@ const unproposedWords: Record<string, string> = {
   not_in_repository_policy: "the class is not declared in the repository's policy file",
-  lift_refused: "maku cannot annotate this policy's mode line safely; tighten the policy in the file instead",
+  lift_refused: "maku cannot annotate this policy's mode line safely; restore the version last served live in the file instead",
 };
@@ -220,3 +220,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
   // D10, RP7: the file says live and the factory serves shadow until maku's promotion merges, or an
-  // edit tightens it; where maku cannot annotate the mode line (lift_refused), only the tightening.
+  // edit restores the version last served live; where maku cannot annotate the mode line (lift_refused), only that.
   if (c.reason === "relaxed") {
@@ -224,5 +224,5 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     const next = intentOpen ? "It runs in shadow until maku's promotion pull request is merged unchanged."
-      : c.unproposed === "lift_refused" ? "Tighten it in the file to serve it live."
-      : "Promote to serve it live as written, or tighten it in the file.";
-    card.append(el("p", `Demoted: a merged edit relaxed this live policy${why ? ` (${why})` : ""}. ${next}`, "class-demoted"));
+      : c.unproposed === "lift_refused" ? "Restore the version last served live in the file."
+      : "Promote it to serve it live as written, or restore the version last served live in the file.";
+    card.append(el("p", `Demoted: no promotion covers this live policy as written${why ? ` (${why})` : ""}. ${next}`, "class-demoted"));
   }
```

```diff
--- a/charts/agent-factory/files/rules/factory.yaml
+++ b/charts/agent-factory/files/rules/factory.yaml
@@ -320 +320 @@ rules:
-      description: "A merged change relaxed {{ $labels.class }} on {{ $labels.repository }}, so it runs in shadow and survives restarts until a promotion pull request or a tightening edit lifts it. Inspect Repository.status.classes[] for the demotedHash and reason."
+      description: "A merged change relaxed {{ $labels.class }} on {{ $labels.repository }}, so it runs in shadow and survives restarts until a promotion pull request, or an edit back to the version last served live or a tighter one, lifts it. Inspect Repository.status.classes[] for the demotedHash and reason."
--- a/website/content/docs/install/observability.md
+++ b/website/content/docs/install/observability.md
@@ -137 +137 @@ them per server and per tool. The older `maku_rooms_human_mcp_calls_total` is de
-| `maku_factory_policy_demoted{repository, class}` | 1 while a live class runs in shadow because a merged change relaxed it; it survives restarts until a promotion pull request or a tightening edit lifts it | `MakuFactoryPolicyDemoted` |
+| `maku_factory_policy_demoted{repository, class}` | 1 while a policy its file writes live runs in shadow, because no promotion covers that version; it survives restarts | `MakuFactoryPolicyDemoted` |
--- a/website/content/docs/operate/merge-policies.md
+++ b/website/content/docs/operate/merge-policies.md
@@ -40,0 +41,8 @@ restart does not quietly lift it.
+The factory serves a policy of that file live only when one of these covers the version it reads:
+
+- the version last served live, kept in `Repository.status.classes[].liveClass`: the same or a tighter one;
+- a promotion maku opened and a maintainer merged.
+
+Nothing else does: not the order of the edits, not a restart, not the first read of a new file. The
+platform's own `Repository` bindings are not concerned, since a platform change is reviewed there.
+
@@ -51,7 +59,3 @@ class runs in shadow`.
-**To lift it**, merge a later edit of the file that tightens the policy and keeps it `mode: live`: a
-lower cap, fewer allowed files, an added check. The factory compares each file it reads with the one
-before, policy by policy, as `maku policy diff` does: the policy must read `tightening` against that
-file and against the file that relaxed it, and the new file's SHA-256 must differ from
-`demotedHash`. Restoring the file as it was before the relaxation qualifies: it is tighter than the
-relaxed file, and its content differs. If the comparison itself fails, every live policy in the file
-is treated as relaxed: uncertainty fails toward shadow.
+**To lift it**, merge an edit of the file that restores the version last served live, or a tighter one,
+and keeps it `mode: live`. The factory compares the two as `maku policy diff` does. Tightening the
+relaxed version is not enough while it stays looser than the one served live.
@@ -72,3 +76,3 @@ does not start from zero.
-| `mode: shadow`, then `mode: live` again by hand | Lifted while in shadow, then demoted again: raising a mode is a relaxation |
-| Removing the binding, then adding it back live | Demoted again: a new binding is a relaxation |
-| A factory restart | Still demoted: the demotion is read back from `Repository.status` |
+| `mode: shadow`, then `mode: live` again by hand, then any tightening | Demoted: once in shadow, no version counts as served live, and only a promotion lifts it |
+| Removing the binding, then adding it back live | Demoted again, for the same reason |
+| A factory restart | Still demoted: the demotion and the version last served live are read back from `Repository.status` |
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -120,0 +121,7 @@ status field only, but an older CRD drops what the factory writes there.
+- **A repository's own file never goes live by a hand edit.** A policy written `mode: live` in
+  `.github/maku.yaml` now serves live only when `Repository.status` says that version was served live,
+  or records its promotion. After the upgrade, one that was raised by hand serves in shadow: promote it
+  ([demotions]({{< relref "/docs/operate/merge-policies.md#demotions" >}})). A repository declared in the
+  factory's config file has no status to keep that in, so its live policies serve in shadow after every
+  restart: move it to a `Repository` object. The `revert` binding follows the same rule: set
+  `spec.merge.autoRevert` instead. Policies bound on a `Repository` object do not change.
--- a/website/content/docs/reference/alerts.md
+++ b/website/content/docs/reference/alerts.md
@@ -69 +69 @@ No series, no alert: on a release without a gauge the expression is empty, so a
-| `MakuFactoryPolicyDemoted` | A live class was demoted to shadow by a merged relaxation (`maku_factory_policy_demoted > 0`). The demotion survives restarts until maku's promotion pull request, merged unchanged, or a tightening edit lifts it | 15 min | Read `Repository.status.classes[]` for the `demotedHash` and the reason, then decide: re-promote it on **Policies**, or tighten the file. A merged promotion that was not recognised: read `status.promotions[].state` on the `Repository` |
+| `MakuFactoryPolicyDemoted` | A repository's file writes a policy live in a version no promotion covers, so it runs in shadow (`maku_factory_policy_demoted > 0`). It survives restarts until maku's promotion pull request is merged unchanged, or an edit restores the version last served live, or a tighter one | 15 min | Read `Repository.status.classes[]` for the `demotedHash` and the reason, then decide: promote it on **Policies**, or restore the version last served live. A merged promotion that was not recognised: read `status.promotions[].state` on the `Repository` |
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -718,3 +718,3 @@ in shadow, logs `repository merge policy relaxed: the class runs in shadow` with
-restarts. It lifts only on a later file whose SHA-256 differs from `demotedHash` and that tightens
-the policy while keeping it `live`; restoring the file from before the relaxation qualifies. Raising
-a binding from `shadow` to `live` in the file is itself a relaxation. A promotion pull request the
+restarts. It lifts only on a file whose version is no looser than the one last served live
+(`liveClass` in the same status). A binding raised from `shadow` to `live` in the file has none, and
+neither has a file read for the first time: only a promotion takes it live. A promotion pull request the
@@ -1028 +1028 @@ A relaxation needs no rollback to be safe: a cut-over repository runs a relaxed
-shadow until a later edit tightens it again; a restart keeps the demotion.
+shadow until an edit restores the version last served live; a restart keeps the demotion.
@@ -1083,2 +1083,2 @@ Human merges still work.
-`demotedHash`) say why. Restarts keep it in shadow. A later edit that tightens it lifts the
-demotion. If you meant the relaxation, promote it: its pull request annotates the `mode: live` line,
+`demotedHash`) say why. Restarts keep it in shadow. An edit that restores the version last served
+live, or a tighter one, lifts the demotion. If you meant the relaxation, promote it: its pull request annotates the `mode: live` line,
@@ -1308,2 +1308,2 @@ A `Repository` reports its `authority` (`central` or `repository`), its resolved
-`mergeDefaulted`, and one entry per binding in `classes[]`: the written `mode`, the `servedMode`
-actually in force, the `policyGeneration` it serves, `accepted` with `reason` and `message`, and the
+`mergeDefaulted`, and one entry per binding in `classes[]`, whichever side holds it: the written `mode`, the `servedMode`
+actually in force, `liveClass` (the version last served live), the `policyGeneration` it serves, `accepted` with `reason` and `message`, and the
--- a/website/content/docs/use/automation/merge-policies.md
+++ b/website/content/docs/use/automation/merge-policies.md
@@ -35 +35 @@ Policies are managed as code — either in your cluster's `Repository` / `MergeP
-4. **Open a pull request.** A maintainer reviews and merges the policy change; agents are forbidden from modifying policy files or protected paths. In a repository that keeps its policies in its own file, a change that relaxes a live policy runs it in shadow until a later edit tightens it or maku's promotion pull request is merged ([demotion]({{< relref "/docs/use/automation/policies-pages.md#demoted" >}})).
+4. **Open a pull request.** A maintainer reviews and merges the policy change; agents are forbidden from modifying policy files or protected paths. In a repository that keeps its policies in its own file, a change that relaxes a live policy runs it in shadow until a later edit restores the version last served live, or maku's promotion pull request is merged ([demotion]({{< relref "/docs/use/automation/policies-pages.md#demoted" >}})).
--- a/website/content/docs/use/automation/policies-pages.md
+++ b/website/content/docs/use/automation/policies-pages.md
@@ -104,3 +104,3 @@ In a repository that keeps its policies in its own file, a pull request that *re
-and its card and status say `relaxed`. Your platform is alerted. It returns to live only when a
-later edit of the file tightens it again and keeps it `live`; restoring the file as it was before
-the relaxation does that. If you meant the relaxation, **Promote to live** opens a one-line pull
+and its card and status say `relaxed`. Your platform is alerted. It returns to live when a later edit
+restores the version last served live, or a tighter one. A policy raised from shadow by hand was never
+served live, so only a promotion takes it there. If you meant the relaxation, **Promote to live** opens a one-line pull
```

Run: `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh && cd web && npm ci && npm run build`
Expected: one line of `production-cnref-like.yaml` and of `app.js` changes.

- [ ] **Step 8: Run the packages**

Run: `go test ./internal/factory/mergepolicy ./internal/factory/promote ./internal/factory/statuswriter ./internal/factory/evidence ./internal/factory/reconciler ./internal/app ./api/factory/v1alpha1 -count=1`, then `cd web && npx tsc --noEmit && npx vitest run`
Expected: `ok` seven times, and no failed test.

- [ ] **Step 9: Commit**

```bash
git add api charts config internal schemas web website
git commit -m "fix(factory): serve a repository's policy live only over a proven version"
```

---

# Pull request 2: versions

Branch `feat/policy-versions`, title `feat(factory): keep a policy's versions across restarts`. Needs pull request 1. Upgrade `agent-factory-crds` first.

### Task 3: `Repository.status` keeps the last ten versions of a policy (EP6)

**Files:**
- Modify: `api/factory/v1alpha1/factoryconfig_types.go`, `internal/factory/evidence/evidence.go`, `internal/factory/evidence/service.go`, `internal/factory/statuswriter/desired.go`, `web/src/settings-api.ts`, `web/src/settings.ts`
- Test: `internal/factory/evidence/service_test.go`, `internal/factory/statuswriter/bindings_test.go`, `web/test/settings.test.ts`
- Docs: `website/content/docs/operate/merge-policies.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `charts/agent-factory-crds/files/maku.ogenki.io_repositories.yaml`, `config/crd/maku.ogenki.io_repositories.yaml`, `internal/humanapi/ui/dist/assets/app.js`, `schemas/v1alpha1/repository.schema.json`, `website/static/schemas/v1alpha1/repository.schema.json`

**Interfaces:**
- Consumes: `mergepolicy.ClassJSON` and `ParseClass` (Task 2).
- Produces: `BindingStatus.Versions []PolicyVersion`, with `type PolicyVersion struct { Hash, Class string; FirstSeen metav1.Time }`; `ShadowTally.UnknownVersion int` (`unknownVersion`), the would-merge decisions left out because their version is not known.

- [ ] **Step 1: Write the failing tests**

```diff
--- a/internal/factory/evidence/service_test.go
+++ b/internal/factory/evidence/service_test.go
@@ -1131 +1131,47 @@ func TestOnReadHearsGoodReadsOnly(t *testing.T) {
 }
+
+// The versions a Repository's status keeps count the decisions made under them after a restart: an
+// edited description hides none, a loosened policy starts again, an unknown version is said.
+func TestEvidenceSurvivesARestartUnderAKnownVersion(t *testing.T) {
+	old := config.Class{Shadow: true, MaxModifiedLines: 40}
+	hash := config.ShortHash(config.ResolvedHash(old))
+	var prs []PR
+	for i := range 20 {
+		p := decisionPR(i+1, "Smana", "ogenki-agent-factory[bot]", hash, "shadow_would_arm", "")
+		p.MergedAt = time.Now().Add(-24 * time.Hour)
+		prs = append(prs, p)
+	}
+	kept := []factoryv1.PolicyVersion{{Hash: hash, Class: mergepolicy.ClassJSON(config.Class{MaxModifiedLines: 40})}}
+	described, tighter, looser, live := old, old, old, old
+	described.Description, tighter.MaxModifiedLines, looser.MaxModifiedLines = "a better sentence", 10, 41
+	live.Live, live.Shadow, live.Description = true, false, "live now"
+	for name, tc := range map[string]struct {
+		now             config.Class
+		versions        []factoryv1.PolicyVersion
+		agreed, unknown int
+	}{
+		"its description edited":     {described, kept, 20, 0},
+		"tightened":                  {tighter, kept, 20, 0},
+		"loosened":                   {looser, kept, 0, 0},
+		"promoted, then edited":      {live, kept, 20, 0},
+		"a version nobody kept":      {described, nil, 0, 20},
+		"a version that is not read": {described, []factoryv1.PolicyVersion{{Hash: hash, Class: "{"}}, 0, 20},
+	} {
+		t.Run(name, func(t *testing.T) {
+			cfg := serviceCfg()
+			cfg.Repositories[0].Classes = map[string]config.Class{"docs": tc.now}
+			s := service(&fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{"author:app/ogenki-agents": prs}}, time.Now)
+			s.Cfg = cfg
+			s.RepositoryStatus = func(_ context.Context, name string) (RepositoryStatusView, bool) {
+				return RepositoryStatusView{Status: factoryv1.RepositoryStatus{Classes: []factoryv1.BindingStatus{{Name: "docs", Versions: tc.versions}}}}, name == "cloud-native-ref"
+			}
+			if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
+				t.Fatal(err)
+			}
+			_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
+			if e := m["docs"]; e.Clean != tc.agreed || e.Shadow.UnknownVersion != tc.unknown {
+				t.Fatalf("%d agreed, %d under an unknown version", e.Clean, e.Shadow.UnknownVersion)
+			}
+		})
+	}
+}
--- a/internal/factory/statuswriter/bindings_test.go
+++ b/internal/factory/statuswriter/bindings_test.go
@@ -253 +253,46 @@ func TestDesiredKeepsTheVersionLastServedLive(t *testing.T) {
 }
+
+// A row keeps the last versions of its policy, the served one last: a mode flip or an unchanged
+// policy adds none, an edit undone moves its version back, and the oldest go first.
+func TestVersionsWith(t *testing.T) {
+	at := func(n int) metav1.Time { return metav1.NewTime(now.Add(time.Duration(n) * time.Hour)) }
+	class := func(lines int, live bool) map[string]config.Class {
+		return map[string]config.Class{"docs": {Live: live, Shadow: !live, MaxModifiedLines: lines}}
+	}
+	lines := func(vs []v1alpha1.PolicyVersion) string {
+		var out []string
+		for _, v := range vs {
+			cl, err := mergepolicy.ParseClass(v.Class)
+			if err != nil || cl.Live || cl.Shadow || v.Hash != config.ShortHash(config.ResolvedHash(cl)) {
+				t.Fatalf("%+v %v", v, err)
+			}
+			out = append(out, fmt.Sprintf("%d@%d", cl.MaxModifiedLines, int(v.FirstSeen.Sub(now.Time).Hours())))
+		}
+		return strings.Join(out, " ")
+	}
+	vs := versionsWith(nil, class(10, false), "docs", at(0))
+	vs = versionsWith(vs, class(10, true), "docs", at(1)) // promoted: the same version
+	vs = versionsWith(vs, class(20, true), "docs", at(2))
+	if got := lines(vs); got != "10@0 20@2" {
+		t.Fatal(got)
+	}
+	if got := lines(versionsWith(vs, class(10, true), "docs", at(3))); got != "20@2 10@0" {
+		t.Fatalf("an edit undone: %s", got)
+	}
+	if got := lines(versionsWith(vs, nil, "docs", at(3))); got != "10@0 20@2" {
+		t.Fatalf("a policy that serves nothing: %s", got)
+	}
+	for i := 3; i <= 12; i++ {
+		vs = versionsWith(vs, class(10*i, false), "docs", at(i))
+	}
+	if got := lines(vs); len(vs) != maxVersions || !strings.HasPrefix(got, "30@3 ") || !strings.HasSuffix(got, " 120@12") {
+		t.Fatal(got)
+	}
+	long := class(1, false)
+	cl := long["docs"]
+	cl.Description = strings.Repeat("x", maxVersionBytes-100)
+	long["docs"] = cl
+	if got := versionsWith(vs, long, "docs", at(13)); len(got) >= maxVersions || got[len(got)-1].FirstSeen != at(13) {
+		t.Fatalf("%d versions kept beside a long one", len(got))
+	}
+}
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -91,2 +91,3 @@ describe("evidence", () => {
     expect(trackRecord(ev()).textContent).toBe("20 agreed (20 needed) · 0 wrong calls · 2 awaiting outcome · 1 awaiting a verdict · worst-case wrong-call rate ≤ 14 % · rollback drill done");
+    expect(trackRecord(ev({ shadow: { ...ev().shadow, unknownVersion: 3 } })).textContent).toContain("0 wrong calls · 3 under an unknown version · ");
     expect(blockerActions(ev({ clean: 19, bad: 2, blockers: ["below_minimum", "bad_outcome", "no_drill"] })))
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/evidence ./internal/factory/statuswriter -run 'TestVersionsWith|TestEvidenceSurvives' -count=1`
Expected:

```text
evidence/service_test.go:1144:22: undefined: factoryv1.PolicyVersion
evidence/service_test.go:1172:56: e.Shadow.UnknownVersion undefined (type ShadowTally has no field or method UnknownVersion)
statuswriter/bindings_test.go:273:8: undefined: versionsWith
```

- [ ] **Step 3: Write the versions, then read them**

```diff
--- a/api/factory/v1alpha1/factoryconfig_types.go
+++ b/api/factory/v1alpha1/factoryconfig_types.go
@@ -338,2 +338,8 @@ type BindingStatus struct {
 	LiveClass string `json:"liveClass,omitempty"`
+	// Versions are the last versions of the policy as resolved here, oldest first, the current one
+	// last: the promotion evidence made under one counts after a restart.
+	// +kubebuilder:validation:MaxItems=10
+	// +listType=atomic
+	// +optional
+	Versions []PolicyVersion `json:"versions,omitempty"`
 	// +kubebuilder:validation:MaxLength=63
@@ -343,2 +349,13 @@ type BindingStatus struct {
 
+// PolicyVersion is one resolved version of a policy, whatever its mode.
+type PolicyVersion struct {
+	// Hash is the short hash a decision made under the version carries (resolved=).
+	// +kubebuilder:validation:MaxLength=12
+	Hash string `json:"hash"`
+	// Class is the version as resolved, as JSON.
+	// +kubebuilder:validation:MaxLength=16384
+	Class     string      `json:"class"`
+	FirstSeen metav1.Time `json:"firstSeen"`
+}
+
 // The kinds and states of a PromotionIntent (RP1, RP8).
--- a/internal/factory/statuswriter/desired.go
+++ b/internal/factory/statuswriter/desired.go
@@ -59,4 +59,6 @@ const (
 	maxBindingMessage  = 1024
-	maxConsumers       = 64 // MergePolicyStatus.consumers MaxItems (B10)
-	maxClasses         = 32 // RepositoryStatus.classes MaxItems
+	maxConsumers       = 64    // MergePolicyStatus.consumers MaxItems (B10)
+	maxClasses         = 32    // RepositoryStatus.classes MaxItems
+	maxVersions        = 10    // BindingStatus.versions MaxItems
+	maxVersionBytes    = 16384 // and their classes together: a status is one object in etcd
 )
@@ -419,2 +421,10 @@ func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Re
 	}
+	stored := map[string][]v1alpha1.PolicyVersion{}
+	for _, b := range r.Status.Classes {
+		stored[b.Name] = b.Versions
+	}
+	for i := range st.Classes {
+		b := &st.Classes[i]
+		b.Versions = versionsWith(stored[b.Name], rc.Classes, b.Name, d.now)
+	}
 	var refusedRoutines []string
@@ -714,2 +724,36 @@ func fileNotes(snap mergepolicy.Snapshot) string {
 
+// versionsWith is stored with the version classes serve name in now last, first seen at now unless it
+// is stored already, the oldest dropped past maxVersions or maxVersionBytes. A class that serves
+// nothing, or is too long to keep, leaves them as they are.
+func versionsWith(stored []v1alpha1.PolicyVersion, classes map[string]config.Class, name string, now metav1.Time) []v1alpha1.PolicyVersion {
+	cl, ok := classes[name]
+	if !ok {
+		return stored
+	}
+	h := config.ShortHash(config.ResolvedHash(cl))
+	if n := len(stored); n > 0 && stored[n-1].Hash == h {
+		return stored
+	}
+	cl.Live, cl.Shadow = false, false // as the hash reads it
+	v := v1alpha1.PolicyVersion{Hash: h, Class: mergepolicy.ClassJSON(cl), FirstSeen: metav1.NewTime(now.Truncate(time.Second))}
+	if v.Class == "" {
+		return stored
+	}
+	out := make([]v1alpha1.PolicyVersion, 0, len(stored)+1)
+	size := len(v.Class)
+	for _, s := range stored {
+		if s.Hash == h {
+			v = s // an edit undone: the version seen first then
+			continue
+		}
+		size += len(s.Class)
+		out = append(out, s)
+	}
+	for len(out) > 0 && (len(out) >= maxVersions || size > maxVersionBytes) {
+		size -= len(out[0].Class)
+		out = out[1:]
+	}
+	return append(out, v)
+}
+
 // modeOf is the mode a resolved class is served in: disabled when nothing serves.
```

```diff
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -214,2 +214,5 @@ type ShadowTally struct {
 	RefusedMergedUnchanged int `json:"refusedMergedUnchanged"`
+	// UnknownVersion is the would-merge decisions left out because the version of the policy they
+	// were made under is no longer known.
+	UnknownVersion int `json:"unknownVersion,omitempty"`
 	// ByGeneration splits MergedUnchanged and Changed by the policy generation each decision was
@@ -271,15 +274,18 @@ type policyVersion struct {
 
-func (v policyVersion) allows(r *classRecord) bool {
+// allows is whether r was made under the current policy or one no looser; unknown, that the
+// version it was made under is not known.
+func (v policyVersion) allows(r *classRecord) (ok, unknown bool) {
 	if !v.check {
-		return true
+		return true, false
 	}
 	h := r.resolvedHash()
-	if h == "" {
-		return false
+	if h != "" && h == config.ShortHash(config.ResolvedHash(v.current)) {
+		return true, false
 	}
-	if h == config.ShortHash(config.ResolvedHash(v.current)) {
-		return true
+	old, known := v.known[h]
+	if !known {
+		return false, true
 	}
-	old, ok := v.known[h]
-	return ok && mergepolicy.ClassChange(old, v.current).Kind != mergepolicy.KindRelaxation
+	old.Live, old.Shadow = v.current.Live, v.current.Shadow // the hash leaves the mode out, so does this
+	return mergepolicy.ClassChange(old, v.current).Kind != mergepolicy.KindRelaxation, false
 }
@@ -304,3 +310,7 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 		if rec != nil {
-			if rec.match[3] != "shadow" || rec.match[4] != "shadow_would_arm" || !version.allows(rec) {
+			if rec.match[3] != "shadow" || rec.match[4] != "shadow_would_arm" {
+				continue
+			}
+			if ok, unknown := version.allows(rec); !ok {
+				t.UnknownVersion += b2i(unknown)
 				continue
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -280,4 +280,4 @@ type entry struct {
 	classes map[string]Evidence
-	// resolved remembers each policy generation observed by this process, by its short hash. It lets
-	// a later read compare old evidence structurally; unknown generations never count.
+	// resolved remembers each policy version observed by this process, by its short hash, beside the
+	// ones the Repository's status keeps (versions): a repository with no object has only these.
 	resolved map[string]map[string]config.Class
@@ -637,5 +637,8 @@ func (s *Service) collectAll(ctx context.Context, cfg *config.Config, rc *config
 	known := make(map[string]map[string]config.Class, len(cs))
+	kept := s.versions(ctx, cfg, rc)
 	s.mu.Lock()
 	for _, c := range cs {
-		known[c.name] = maps.Clone(s.entry(rc.Name).resolved[c.name])
+		known[c.name] = map[string]config.Class{}
+		maps.Copy(known[c.name], kept[c.name])
+		maps.Copy(known[c.name], s.entry(rc.Name).resolved[c.name])
 	}
@@ -747,13 +750,42 @@ func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repo
 
+// objectName is the name of rc's Repository object.
+func objectName(cfg *config.Config, rc *config.Repository) string {
+	if name := cfg.Generations.Repos[strings.ToLower(rc.Name)].RepositoryName; name != "" {
+		return name
+	}
+	names := make([]string, len(cfg.Repositories))
+	for i, x := range cfg.Repositories {
+		names[i] = x.Name
+	}
+	return resources.ObjectName(rc.Name, names)
+}
+
+// versions are the policy versions rc's Repository status keeps, by policy and short hash. One that
+// does not parse is left out: its decisions do not count.
+func (s *Service) versions(ctx context.Context, cfg *config.Config, rc *config.Repository) map[string]map[string]config.Class {
+	if s.RepositoryStatus == nil {
+		return nil
+	}
+	st, ok := s.RepositoryStatus(ctx, objectName(cfg, rc))
+	if !ok {
+		return nil
+	}
+	out := map[string]map[string]config.Class{}
+	for _, b := range st.Status.Classes {
+		out[b.Name] = map[string]config.Class{}
+		for _, v := range b.Versions {
+			cl, err := mergepolicy.ParseClass(v.Class)
+			if err != nil {
+				s.log().WarnContext(ctx, "policy version unread", "repository", rc.Name, "class", b.Name, "resolved", v.Hash, "error", err)
+				continue
+			}
+			out[b.Name][v.Hash] = cl
+		}
+	}
+	return out
+}
+
 // bound fills a bound repository's report (B16): its Repository manifest, its status and bindings.
 func (s *Service) bound(ctx context.Context, cfg *config.Config, rc *config.Repository, r *Report) error {
-	g := cfg.Generations.Repos[strings.ToLower(rc.Name)]
-	name := g.RepositoryName
-[… 6 lines removed …]
-	}
+	g, name := cfg.Generations.Repos[strings.ToLower(rc.Name)], objectName(cfg, rc)
 	m, err := resources.RepositoryManifest(name, s.Namespace, repositorySpec(cfg, rc))
```

```diff
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -100,2 +100,3 @@ export function trackRecordParts(e: Evidence): { text: string; title: string }[]
   ];
+  if (e.shadow.unknownVersion) parts.push({ text: `${e.shadow.unknownVersion} under an unknown version`, title: "Decisions that do not count: maku keeps the last 10 versions of a policy, and these were made under another." });
   if (e.immature > 0) parts.push({ text: `${e.immature} awaiting outcome`, title: "Merged, but still inside the monitor window: they neither count nor block yet." });
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -32,3 +32,3 @@ export interface GenerationCount { generation?: number; before?: boolean; merged
 export interface Evidence {
-  shadow: { mergedUnchanged: number; changed: number; reverted: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[] };
+  shadow: { mergedUnchanged: number; changed: number; reverted: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[]; unknownVersion?: number };
   clean: number; bad: number; immature: number; pending: number;
```

Run: `task crd:gen && cd web && npm run build`

- [ ] **Step 4: Update the pages**

```diff
--- a/website/content/docs/operate/merge-policies.md
+++ b/website/content/docs/operate/merge-policies.md
@@ -67,3 +67,2 @@ repository. It changes only the comment on the policy's `mode: live` line, to
-the merge and lifts the demotion within one fence read. The usual evidence gate applies. For a lift,
-decisions recorded under a policy at least as tight as the relaxed one count, so a demoted class
-does not start from zero.
+the merge and lifts the demotion within one fence read. The usual evidence gate applies: only
+decisions made under a version at least as loose as the relaxed one count.
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -127,0 +128,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **A policy's evidence survives a restart.** `Repository.status.classes[].versions` keeps the last 10
+  versions of each policy, so an edit that does not loosen it hides no agreed decision once the
+  factory restarts. Upgrade `agent-factory-crds` first: an older CRD drops the field.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -839 +839,3 @@ recorded under earlier label-chosen decisions and under diff-chosen decisions co
-migration. Only a served `shadow` policy is promotable, or a demoted one on a repository that keeps
+migration. A decision counts while the policy is no looser than the version it was made under
+(`resolved=`); `Repository.status.classes[].versions` keeps the last 10, and the page says how many
+decisions an unknown version hides. Only a served `shadow` policy is promotable, or a demoted one on a repository that keeps
```

- [ ] **Step 5: Run the packages**

Run: `go test ./internal/factory/evidence ./internal/factory/statuswriter ./internal/factory/api ./internal/app ./api/factory/v1alpha1 -count=1`, then `cd web && npx vitest run`
Expected: `ok` five times, and no failed test.

- [ ] **Step 6: Commit**

```bash
git add api charts config internal schemas web website
git commit -m "feat(factory): keep a policy's versions across restarts"
```

---

# Pull request 3: the count

Branch `feat/one-promotion-count`, title `feat(factory): count approvals as agreement, and restart after a wrong call`. Needs pull request 2 and the gate pull request named above. Tasks 4 to 8 ship together: Task 4 alone changes the count before the pages can name a wrong call.

### Task 4: Agreed decisions since the last wrong call (EP1, EP3 to EP5, EP13)

**Files:**
- Modify: `internal/factory/evidence/evidence.go`, `internal/factory/evidence/service.go`, `internal/factory/forge/records.go`
- Test: `internal/factory/api/evidence_test.go`, `internal/factory/evidence/evidence_test.go`, `internal/factory/evidence/service_test.go`, `internal/factory/evidence/testdata/examples.json` (new), `internal/factory/forge/records_test.go`
- Docs: `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`, `website/content/docs/use/automation/merge-policies.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`, `web/src/generated/how-policies-decide.ts`

**Interfaces:**
- Produces, in `evidence`:
  - `type Review struct { Author Actor; State string; Commit struct{ OID string }; SubmittedAt time.Time }`, `PR.State`, `PR.Reviews`, `Revert.MergedAt`.
  - `type WrongCall struct { PullRequest int; Kind string; At time.Time }`, with `WrongReverted`, `WrongRequested`, `WrongRegressed` and `WrongFollowUp`.
  - `type Agreement struct { PullRequest int; At time.Time }`; `ShadowTally.Closed`, `.Agreed` and `.Wrong` (`AgreedAt` goes).
  - `func Outcomes(merges []PR, reverts []Revert, followed map[int]time.Time, class, repo string, l Logins, now time.Time, window time.Duration) OutcomeTally`, with `OutcomeTally.Wrong`.
  - `Evidence.Wrong *WrongCall` (`wrong`), the call the count restarted from, and `Evidence.Counted []int`. `Clean` is the count since then.
  - `Source.UnmergedRecords(ctx context.Context, filter string) ([]PR, error)`; `AnyMerged` and the unversioned `Shadow` go.
- Produces: `testdata/examples.json`, which Task 7's script reads too. **A new counting rule starts with an example there.**

- [ ] **Step 1: Write the shared examples and the failing tests**

Create `internal/factory/evidence/testdata/examples.json`:

```json
[
  {
    "name": "a maintainer merges the judged commit",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "a1",
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}]}],
    "want": {"agreed": 1, "toward": 1}
  },
  {
    "name": "a maintainer approves the judged commit and maku merges it",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "merger", "head": "a1", "labels": ["factory/approved-merge"],
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"},
                  {"at": "2026-10-05T10:00:00Z", "head": "a1", "decision": "arm:maintainer_approved", "policy": "-"}]}],
    "want": {"agreed": 1, "toward": 1}
  },
  {
    "name": "the approval's record names the policy of a task decided on one",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "merger", "head": "a1",
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"},
                  {"at": "2026-10-05T10:00:00Z", "head": "a1", "decision": "arm:maintainer_approved"}]}],
    "want": {"agreed": 1, "toward": 1}
  },
  {
    "name": "a maintainer approves another commit",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "merger", "head": "b2",
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"},
                  {"at": "2026-10-05T10:00:00Z", "head": "b2", "decision": "arm:maintainer_approved", "policy": "-"}]}],
    "want": {"changed": 1}
  },
  {
    "name": "maku merges alone under another policy",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "merger", "head": "a1", "labels": ["factory/auto-merged:docs-links"],
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}]}],
    "want": {}
  },
  {
    "name": "the last record of the policy decides, within one comment too",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "b2",
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"},
                  {"at": "2026-10-05T09:00:00Z", "head": "b2", "decision": "shadow:shadow_would_arm"}]}],
    "want": {"agreed": 1, "toward": 1}
  },
  {
    "name": "a record in someone else's comment",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "a1",
      "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm", "by": "someone"}]}],
    "want": {}
  },
  {
    "name": "a revert restarts the count",
    "pulls": [
      {"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "a1",
        "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}]},
      {"number": 2, "merged": "2026-10-06T10:00:00Z", "by": "maintainer", "head": "a2",
        "records": [{"at": "2026-10-06T09:00:00Z", "head": "a2", "decision": "shadow:shadow_would_arm"}]},
      {"number": 3, "merged": "2026-10-08T10:00:00Z", "by": "maintainer", "head": "a3",
        "records": [{"at": "2026-10-08T09:00:00Z", "head": "a3", "decision": "shadow:shadow_would_arm"}]}],
    "reverts": [{"number": 9, "of": 2, "state": "MERGED", "merged": "2026-10-07T10:00:00Z"}],
    "want": {"agreed": 2, "wrong": 1, "toward": 1}
  },
  {
    "name": "a drill, and a revert nobody merged, are no wrong call",
    "pulls": [
      {"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "a1",
        "records": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}]},
      {"number": 2, "merged": "2026-10-06T10:00:00Z", "by": "maintainer", "head": "a2",
        "records": [{"at": "2026-10-06T09:00:00Z", "head": "a2", "decision": "shadow:shadow_would_arm"}]}],
    "reverts": [{"number": 8, "of": 1, "state": "MERGED", "merged": "2026-10-07T10:00:00Z", "drill": true}, {"number": 9, "of": 2, "state": "OPEN"}],
    "want": {"agreed": 2, "toward": 2}
  },
  {
    "name": "a maintainer requests changes on the judged commit, then merges another",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "b2",
      "records": [{"at": "2026-10-05T08:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}],
      "requests": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "by": "maintainer"}]}],
    "want": {"changed": 1, "wrong": 1}
  },
  {
    "name": "a later approval does not take a request for changes back",
    "pulls": [{"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "merger", "head": "a1",
      "records": [{"at": "2026-10-05T08:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"},
                  {"at": "2026-10-05T10:00:00Z", "head": "a1", "decision": "arm:maintainer_approved", "policy": "-"}],
      "requests": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "by": "maintainer"}]}],
    "want": {"agreed": 1, "wrong": 1, "toward": 1}
  },
  {
    "name": "changes requested by someone else, or on a commit nobody judged",
    "pulls": [
      {"number": 1, "merged": "2026-10-05T10:00:00Z", "by": "maintainer", "head": "a1",
        "records": [{"at": "2026-10-05T08:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}],
        "requests": [{"at": "2026-10-05T09:00:00Z", "head": "a1", "by": "someone"}]},
      {"number": 2, "merged": "2026-10-06T10:00:00Z", "by": "maintainer", "head": "a2",
        "records": [{"at": "2026-10-06T08:00:00Z", "head": "a2", "decision": "shadow:shadow_would_arm"}],
        "requests": [{"at": "2026-10-06T07:00:00Z", "head": "a0", "by": "maintainer"}]}],
    "want": {"agreed": 2, "toward": 2}
  },
  {
    "name": "a closed duplicate costs nothing, a request on it does",
    "pulls": [
      {"number": 1, "state": "CLOSED", "head": "a1",
        "records": [{"at": "2026-10-05T08:00:00Z", "head": "a1", "decision": "shadow:shadow_would_arm"}]},
      {"number": 2, "state": "CLOSED", "head": "a2",
        "records": [{"at": "2026-10-06T08:00:00Z", "head": "a2", "decision": "shadow:shadow_would_arm"}],
        "requests": [{"at": "2026-10-06T09:00:00Z", "head": "a2", "by": "maintainer"}]}],
    "want": {"closed": 2, "wrong": 1}
  }
]
```

```diff
--- a/internal/factory/evidence/evidence_test.go
+++ b/internal/factory/evidence/evidence_test.go
@@ -5,2 +5,3 @@ package evidence
 import (
+	"cmp"
 	"encoding/json"
@@ -10,2 +11,3 @@ import (
 	"slices"
+	"strings"
 	"testing"
@@ -14,20 +16,6 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/decision"
 )
 
-// The fixtures are scripts/shadow-merge-tally_test.sh's: the Go count must agree with the script
-// on every one of them (stage 6), so the evidence page and the operator's tally never disagree.
-[… 13 lines removed …]
-var logins = Logins{Factory: "ogenki-agent-factory", Merger: "ogenki-agent-merger"}
+var logins = Logins{Factory: "factory[bot]", Merger: "merger[bot]", Maintainers: []string{"Smana"}}
 
@@ -35,13 +23,84 @@ const repo = "Smana/cloud-native-ref"
 
-// shadow-merge-tally_test.sh's "decision record" block: --class docs-links on prs-decisions.json
-// with reverts-drill.json.
-[… 8 lines removed …]
-		t.Fatalf("got  %+v\nwant %+v", got, want)
+// at is a moment of October 2026, in days and hours.
+func at(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, time.UTC) }
+
+// marker is a decision record of class on head.
+func marker(class, head, verdict string, hash string) string {
+	v, reason, _ := strings.Cut(verdict, ":")
+	return decision.Marker(head, class, v, reason, decision.Rows{Resolved: hash, Reviewer: "glm-5.3"})
+}
+
+// The examples scripts/public-record_test.sh reads too: the promotion count and the public record
+// say the same words of the same pull requests. toward is the count since the last wrong call.
+func TestSharedExamples(t *testing.T) {
+	b, err := os.ReadFile(filepath.Join("testdata", "examples.json"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	type event struct {
+		At                         time.Time
+		Head, Decision, Policy, By string
+	}
+	var examples []struct {
+		Name  string
+		Pulls []struct {
+			Number            int
+			State, By, Head   string
+			Merged            time.Time
+			Labels            []string
+			Records, Requests []event
+		}
+		Reverts []struct {
+			Of     int
+			State  string
+			Merged time.Time
+			Drill  bool
+		}
+		Want struct{ Agreed, Changed, Closed, Wrong, Toward int }
+	}
+	if err := json.Unmarshal(b, &examples); err != nil {
+		t.Fatal(err)
+	}
+	who := map[string]string{"maintainer": "Smana", "merger": logins.Merger, "someone": "someone", "": logins.Factory}
+	cl := config.Class{Shadow: true, MaxModifiedLines: 40}
+	hash := config.ShortHash(config.ResolvedHash(cl))
+	for _, ex := range examples {
+		t.Run(ex.Name, func(t *testing.T) {
+			var prs []PR
+			for _, p := range ex.Pulls {
+				pr := PR{Number: p.Number, State: p.State, HeadRefOid: p.Head, MergedAt: p.Merged}
+				if p.By != "" {
+					pr.MergedBy = &Actor{Login: who[p.By]}
+				}
+				for _, r := range p.Records {
+					c := Comment{Author: Actor{Login: who[r.By]}, CreatedAt: r.At, Body: marker(cmp.Or(r.Policy, "docs"), r.Head, r.Decision, hash)}
+					if n := len(pr.Comments); n > 0 && pr.Comments[n-1].CreatedAt.Equal(r.At) { // one comment
+						pr.Comments[n-1].Body += "\n\n" + c.Body
+						continue
+					}
+					pr.Comments = append(pr.Comments, c)
+				}
+				for _, r := range p.Requests {
+					rv := Review{Author: Actor{Login: who[r.By]}, State: "CHANGES_REQUESTED", SubmittedAt: r.At}
+					rv.Commit.OID = r.Head
+					pr.Reviews = append(pr.Reviews, rv)
+				}
+				prs = append(prs, pr)
+			}
+			var reverts []Revert
+			for _, r := range ex.Reverts {
+				rv := Revert{Body: fmt.Sprintf("Reverts %s#%d", repo, r.Of), State: r.State, MergedAt: r.Merged}
+				if r.Drill {
+					rv.Labels = []Label{{Name: "factory/drill"}}
+				}
+				reverts = append(reverts, rv)
+			}
+			sh := ShadowUnder(prs, reverts, "docs", repo, cl, nil, logins)
+			e := Evaluate(sh, OutcomeTally{}, reverts, repo, 5, true, time.Time{})
+			got := fmt.Sprintf("agreed %d changed %d closed %d wrong %d toward %d", sh.MergedUnchanged, sh.Changed, sh.Closed, e.Bad, e.Clean)
+			want := fmt.Sprintf("agreed %d changed %d closed %d wrong %d toward %d", ex.Want.Agreed, ex.Want.Changed, ex.Want.Closed, ex.Want.Wrong, ex.Want.Toward)
+			if got != want {
+				t.Fatalf("got  %s\nwant %s", got, want)
+			}
+		})
 	}
@@ -49,6 +108,28 @@ func TestShadowAgreesWithTheTallyOnItsDecisionFixture(t *testing.T) {
 
-// The adopted block: Renovate's pull requests, judged by WouldArmAdopted comments.
-func TestShadowAgreesWithTheTallyOnTheAdoptedFixture(t *testing.T) {
-	got := Shadow(fixture[[]PR](t, "prs-adopted.json"), nil, "deps-patch", repo, logins)
-	if got.MergedUnchanged != 1 || got.Changed != 1 || got.Reverted != 0 || got.AutoMerged != 0 || got.Drill != 0 {
+// Twenty approvals of the judged commit make a policy eligible (the reference repositories' merges
+// go through the merger); twenty of another commit make none of it.
+func TestApprovedMergesAreAgreement(t *testing.T) {
+	cl := config.Class{Shadow: true}
+	hash := config.ShortHash(config.ResolvedHash(cl))
+	approvedAt := func(judged, merged string) []PR {
+		var prs []PR
+		for i := range 20 {
+			prs = append(prs, PR{Number: i + 1, HeadRefOid: merged, MergedBy: &Actor{Login: logins.Merger}, MergedAt: at(5, i), Comments: []Comment{{
+				Author: Actor{Login: logins.Factory}, Body: marker("-", merged, "arm:maintainer_approved", "") + "\n\n" + marker("docs", judged, wouldMerge, hash)}}})
+		}
+		return prs
+	}
+	for merged, want := range map[string]int{"aaa": 20, "bbb": 0} {
+		sh := ShadowUnder(approvedAt("aaa", merged), nil, "docs", repo, cl, nil, logins)
+		if e := Evaluate(sh, OutcomeTally{}, nil, repo, 20, true, time.Time{}); e.Clean != want || e.Eligible != (want == 20) || sh.AutoMerged != 0 {
+			t.Fatalf("merged at %s: %+v", merged, e)
+		}
+	}
+}
+
+// Two author searches can return one pull request: a login adopted in two spellings.
+func TestOnePullRequestReadTwiceCountsOnce(t *testing.T) {
+	cl := config.Class{Shadow: true, MaxModifiedLines: 40}
+	p := decisionPR(1, "Smana", logins.Factory, config.ShortHash(config.ResolvedHash(cl)), "shadow_would_arm", "")
+	if got := ShadowUnder([]PR{p, p}, nil, "docs", "Smana/cloud-native-ref", cl, nil, logins); len(got.Agreed) != 1 {
 		t.Fatalf("%+v", got)
@@ -57,27 +138,7 @@ func TestShadowAgreesWithTheTallyOnTheAdoptedFixture(t *testing.T) {
 
-// The script's first block, inline there: only the factory's head-pinned would-arm comments count,
-// the newest decides, a merge at another head is changed, a merger's merge is auto_merged.
-[… 22 lines removed …]
-		t.Fatalf("%+v", got)
+// GitHub writes the repository as its owner spelled it, the configuration as an operator did.
+func TestARevertNamesItsRepositoryInAnyCase(t *testing.T) {
+	r := Revert{Body: "Reverts smana/Cloud-Native-Ref#9", State: "MERGED"}
+	if _, ok := reverted([]Revert{r}, "Smana/cloud-native-ref")[9]; !ok {
+		t.Fatal("the revert is not read")
 	}
@@ -85,31 +146,97 @@ func TestShadowCountsOnlyTheFactorysHeadPinnedComments(t *testing.T) {
 
-func outcomes(t *testing.T, fx string) OutcomeTally {
-	t.Helper()
-	name, rev := "prs.json", []Revert(nil)
-	if fx != "" {
-		name = "prs-" + fx + ".json"
+// Five agreed, then a revert: none of five, naming it. Five more: eligible, with no exception.
+func TestTheCountRestartsAfterAWrongCall(t *testing.T) {
+	cl := config.Class{Shadow: true}
+	hash := config.ShortHash(config.ResolvedHash(cl))
+	reverts := []Revert{{Body: "Reverts " + repo + "#3", State: "MERGED", MergedAt: at(10, 0)}}
+	count := func(days ...int) Evidence {
+		var prs []PR
+		for _, d := range days {
+			head := fmt.Sprintf("a%d", d)
+			prs = append(prs, PR{Number: d, HeadRefOid: head, MergedBy: &Actor{Login: "smana"}, MergedAt: at(d, 0), Comments: []Comment{{
+				Author: Actor{Login: logins.Factory}, Body: marker("docs", head, wouldMerge, hash)}}})
+		}
+		return Evaluate(ShadowUnder(prs, reverts, "docs", repo, cl, nil, logins), OutcomeTally{}, reverts, repo, 5, true, at(20, 0))
 	}
-	if fx == "drill" {
-		rev = fixture[[]Revert](t, "reverts-drill.json")
+	e := count(1, 2, 3, 4, 5)
+	if e.Clean != 0 || e.Eligible || e.Bad != 1 || e.Wrong == nil || *e.Wrong != (WrongCall{PullRequest: 3, Kind: WrongReverted, At: at(10, 0)}) {
+		t.Fatalf("after the revert: %+v", e)
 	}
-	followed := map[int]bool{}
-	if fx == "followup" {
-		followed[100] = true // gh-stub.sh: only #100 has a follow-up
+	e = count(1, 2, 3, 4, 5, 11, 12, 13, 14, 15)
+	if e.Clean != 5 || !e.Eligible || e.Pace != 5 || !slices.Equal(e.Counted, []int{11, 12, 13, 14, 15}) {
+		t.Fatalf("five more: %+v", e)
 	}
-	now := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
-	return Outcomes(fixture[[]PR](t, name), rev, followed, repo, logins, now, 168*time.Hour)
 }
 
-// Offline proof 7 of the script's test: the same counts, fixture by fixture.
-func TestOutcomesAgreeWithTheTally(t *testing.T) {
-	for fx, want := range map[string]OutcomeTally{
-		"":           {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1},
-		"regression": {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, Regression: 1},
-		"followup":   {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, FollowUp: 1},
-		"regcomment": {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, Regression: 1},
-		"drill":      {Merges: 3, Mature: 3, Conclusive: 2, Inconclusive: 1, Bad: 1, Reverted: 1, Drill: 1},
+// A revert counts whatever version of the policy judged the merge: a looser policy would have made
+// the same call, and an unknown version hides no mistake.
+func TestAWrongCallCountsUnderAnyVersion(t *testing.T) {
+	old := config.Class{Shadow: true, MaxModifiedLines: 40}
+	hash := config.ShortHash(config.ResolvedHash(old))
+	pr := decisionPR(7, "Smana", logins.Factory, hash, "shadow_would_arm", "")
+	reverts := []Revert{{Body: "Reverts " + repo + "#7", State: "MERGED", MergedAt: at(9, 0)}}
+	for name, known := range map[string]map[string]config.Class{"loosened since": {hash: old}, "unknown": nil} {
+		sh := ShadowUnder([]PR{pr}, reverts, "docs", repo, config.Class{Shadow: true, MaxModifiedLines: 80}, known, logins)
+		if len(sh.Wrong) != 1 || sh.MergedUnchanged != 0 || sh.UnknownVersion != b2i(known == nil) {
+			t.Fatalf("%s: %+v", name, sh)
+		}
+	}
+}
+
+// ownMerges are the outcomes page's shape: 29 merges a monitor called healthy, one it never judged and one
+// younger than the window.
+func ownMerges(label string) []PR {
+	var out []PR
+	for i := range 31 {
+		p := PR{Number: 100 + i, MergedAt: at(1, i%24), Labels: []Label{{Name: label}}}
+		if i < 29 {
+			p.Comments = []Comment{{Author: Actor{Login: logins.Factory}, CreatedAt: at(3, 0), Body: "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->"}}
+		}
+		if i == 30 {
+			p.MergedAt = at(20, 0)
+		}
+		out = append(out, p)
+	}
+	return out
+}
+
+// What became of a policy's merges: the window decides what is known, never when a wrong call
+// counts. Only a merge the policy made alone is its wrong call; a person's is judged by the revert
+// of the commit it agreed with.
+func TestOutcomes(t *testing.T) {
+	base := OutcomeTally{Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1}
+	revert := func(n int, labels ...Label) []Revert {
+		return []Revert{{Labels: append(labels, Label{Name: fmt.Sprintf("factory/revert-of:#%d", n)}), State: "MERGED", MergedAt: at(21, 0)}}
+	}
+	for name, tc := range map[string]struct {
+		label    string
+		edit     func(prs []PR)
+		reverts  []Revert
+		followed map[int]time.Time
+		want     func(*OutcomeTally)
+		wrong    []WrongCall
+	}{
+		"quiet": {want: func(*OutcomeTally) {}},
+		"regressed": {edit: func(prs []PR) {
+			prs[0].Comments[0].Body = "<!-- agent-factory scope=x event=monitor-1 verdict=regression -->"
+		},
+			want: func(o *OutcomeTally) { o.Bad, o.Regression = 1, 1 }, wrong: []WrongCall{{100, WrongRegressed, at(3, 0)}}},
+		"followed up": {followed: map[int]time.Time{101: at(4, 0)},
+			want: func(o *OutcomeTally) { o.Bad, o.FollowUp = 1, 1 }, wrong: []WrongCall{{101, WrongFollowUp, at(4, 0)}}},
+		"reverted inside the window": {reverts: revert(130), want: func(*OutcomeTally) {}, wrong: []WrongCall{{130, WrongReverted, at(21, 0)}}},
+		"a drill":                    {reverts: revert(100, Label{Name: "factory/drill"}), want: func(o *OutcomeTally) { o.Drill = 1 }},
+		"a person's merge":           {label: "factory/merged:docs", reverts: revert(100), want: func(o *OutcomeTally) { o.Bad, o.Reverted = 1, 1 }},
 	} {
-		t.Run(fx, func(t *testing.T) {
-			got := outcomes(t, fx)
-			got.Numbers, got.Drilled = nil, nil
+		t.Run(name, func(t *testing.T) {
+			prs := ownMerges(cmp.Or(tc.label, "factory/auto-merged:docs"))
+			if tc.edit != nil {
+				tc.edit(prs)
+			}
+			want := base
+			tc.want(&want)
+			got := Outcomes(append(prs, prs[0]), tc.reverts, tc.followed, "docs", repo, logins, at(23, 0), 168*time.Hour)
+			if !slices.Equal(got.Wrong, tc.wrong) {
+				t.Fatalf("wrong calls %+v, want %+v", got.Wrong, tc.wrong)
+			}
+			got.Numbers, got.Drilled, got.Wrong = nil, nil, nil
 			if fmt.Sprint(got) != fmt.Sprint(want) {
@@ -121,4 +248,4 @@ func TestOutcomesAgreeWithTheTally(t *testing.T) {
 
-// clopper-pearson.py's answers, to its six decimals, and the ladder the script's test proves.
-func TestUpperBoundAgreesWithTheScript(t *testing.T) {
+// The Clopper-Pearson bound to six decimals, and the ladder it gives.
+func TestUpperBound(t *testing.T) {
 	for _, tc := range []struct {
@@ -136,5 +263,5 @@ func TestUpperBoundAgreesWithTheScript(t *testing.T) {
 
-// MP7: twenty merged unchanged at their heads, no bad mature outcome, a passed drill.
+// Twenty agreed since the last wrong call and a passed drill.
 func TestEligibility(t *testing.T) {
-	clean := func(n int) ShadowTally { return ShadowTally{MergedUnchanged: n, Judged: []int{21}} }
+	clean := func(n int) ShadowTally { return ShadowTally{Agreed: make([]Agreement, n), Judged: []int{21}} }
 	drilled := []Revert{{Body: "Reverts " + repo + "#21", Labels: []Label{{Name: "factory/drill"}}, State: "MERGED"}}
@@ -153,6 +280,6 @@ func TestEligibility(t *testing.T) {
 		"a raised minimum":         {clean(20), OutcomeTally{}, drilled, 29, false, []string{BlockBelowMinimum}, DrillPassed},
-		"a bad mature outcome":     {clean(20), OutcomeTally{Bad: 1}, drilled, 20, false, []string{BlockBadOutcome}, DrillPassed},
+		"a wrong call since":       {clean(20), OutcomeTally{Wrong: []WrongCall{{PullRequest: 5, At: at(1, 0)}}}, drilled, 20, false, []string{BlockBelowMinimum}, DrillPassed},
 		"no drill":                 {clean(20), OutcomeTally{}, nil, 20, false, []string{BlockNoDrill}, DrillNone},
 		"a drill not yet merged":   {clean(20), OutcomeTally{}, open, 20, false, []string{BlockNoDrill}, DrillOpen},
-		"everything short at once": {clean(3), OutcomeTally{Bad: 2}, nil, 20, false, []string{BlockBelowMinimum, BlockBadOutcome, BlockNoDrill}, DrillNone},
+		"everything short at once": {clean(3), OutcomeTally{}, nil, 20, false, []string{BlockBelowMinimum, BlockNoDrill}, DrillNone},
 	} {
@@ -184,25 +311,17 @@ func TestTheWideningLadder(t *testing.T) {
 func TestShadowByGeneration(t *testing.T) {
+	cl := config.Class{Shadow: true}
+	hash := config.ShortHash(config.ResolvedHash(cl))
 	var prs []PR
-	add := func(n int, gens string) {
-		head := fmt.Sprintf("a%03x", n)
-		prs = append(prs, PR{Number: n, HeadRefOid: head, MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{
-			Author: Actor{Login: "ogenki-agent-factory"}, CreatedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
-			Body: "would auto-merge: `dead-links` <!-- agent-factory scope=x event=would-arm-1 head=" + head + " -->\n\n" +
-				"<!-- agent-factory-decision head=" + head + " class=dead-links decision=shadow:shadow_would_arm files=1/3 lines=2/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false" +
-				gens + " reviewer=glm-5.3 -->"}}})
+	add := func(n int, rows decision.Rows) {
+		for range n {
+			head := fmt.Sprintf("a%03x", len(prs))
+			rows.Resolved = hash
+			prs = append(prs, PR{Number: len(prs) + 1, HeadRefOid: head, MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{
+				Author: Actor{Login: logins.Factory}, Body: decision.Marker(head, "dead-links", "shadow", "shadow_would_arm", rows)}}})
+		}
 	}
-	n := 0
-	for range 3 {
-[… 11 lines removed …]
-	sh := Shadow(prs, nil, "dead-links", repo, logins)
+	add(3, decision.Rows{Generation: 4, RepoGeneration: 7})
+	add(17, decision.Rows{Generation: 3, RepoGeneration: 6})
+	add(12, decision.Rows{Generation: 2})
+	sh := ShadowUnder(prs, nil, "dead-links", repo, cl, nil, logins)
 	want := []GenerationCount{{Generation: 4, MergedUnchanged: 3}, {Generation: 3, MergedUnchanged: 17}, {Before: true, MergedUnchanged: 12}}
@@ -214,7 +333,2 @@ func TestShadowByGeneration(t *testing.T) {
 	}
-	// The script's fixture: #22's record is a bound class's (policygen=4 repogen=7), the rest before.
-	fx := Shadow(fixture[[]PR](t, "prs-decisions.json"), fixture[[]Revert](t, "reverts-drill.json"), "docs-links", repo, logins)
-	if want := []GenerationCount{{Generation: 4, MergedUnchanged: 1}, {Before: true, MergedUnchanged: 1, Changed: 1}}; !slices.Equal(fx.ByGeneration, want) {
-		t.Fatalf("fixture by generation %+v, want %+v", fx.ByGeneration, want)
-	}
 }
@@ -225,3 +339,3 @@ func TestShadowByGeneration(t *testing.T) {
 func TestDrillIsPerRepository(t *testing.T) {
-	clean := ShadowTally{MergedUnchanged: 20, Judged: []int{21}}
+	clean := ShadowTally{Agreed: make([]Agreement, 20), Judged: []int{21}}
 	e := Evaluate(clean, OutcomeTally{}, nil, repo, 20, true, time.Time{})
@@ -241,40 +355,2 @@ func TestDrillIsPerRepository(t *testing.T) {
 
-// Shadow evidence spans the label-chosen and diff-chosen gates (merge policies review MR1): both
-// eras fill class=<policy> on the decision marker and the would-arm comment, so five clean
-[… 35 lines removed …]
-
 // D14: promotion pace counts agreed merges in the last 28 days and computes ceil((min-clean)/(pace/4)),
@@ -287,3 +363,2 @@ func TestPromotionPaceAndETA(t *testing.T) {
 		name      string
-		clean     int
 		minimum   int
@@ -294,5 +369,4 @@ func TestPromotionPaceAndETA(t *testing.T) {
 		{
-			name:      "3 of 5 at 1/week (4 in 28d) -> 2 weeks",
-			clean:     3,
-			minimum:   5,
+			name:      "5 of 7 at 1/week (4 in 28d) -> 2 weeks",
+			minimum:   7,
 			agreedAt:  []time.Time{daysAgo(1), daysAgo(7), daysAgo(14), daysAgo(28), daysAgo(29)},
@@ -303,3 +377,2 @@ func TestPromotionPaceAndETA(t *testing.T) {
 			name:      "fractional weeks round up (3 of 5 at 3 in 28d -> 3 weeks)",
-			clean:     3,
 			minimum:   5,
@@ -311,3 +384,2 @@ func TestPromotionPaceAndETA(t *testing.T) {
 			name:      "4 of 5 at 4 in 28d -> 1 week",
-			clean:     4,
 			minimum:   5,
@@ -319,3 +391,2 @@ func TestPromotionPaceAndETA(t *testing.T) {
 			name:      "zero pace -> no ETA",
-			clean:     3,
 			minimum:   5,
@@ -327,4 +398,3 @@ func TestPromotionPaceAndETA(t *testing.T) {
 			name:      "already at minimum -> no ETA",
-			clean:     5,
-			minimum:   5,
+			minimum:   4,
 			agreedAt:  []time.Time{daysAgo(1), daysAgo(2), daysAgo(3), daysAgo(4)},
@@ -337,3 +407,6 @@ func TestPromotionPaceAndETA(t *testing.T) {
 		t.Run(tc.name, func(t *testing.T) {
-			sh := ShadowTally{MergedUnchanged: tc.clean, AgreedAt: tc.agreedAt}
+			var sh ShadowTally
+			for _, at := range tc.agreedAt {
+				sh.Agreed = append(sh.Agreed, Agreement{At: at})
+			}
 			e := Evaluate(sh, OutcomeTally{}, nil, repo, tc.minimum, false, now)
@@ -417,11 +490 @@ func TestShadowUnderRequiresAMaintainerAndATightEnoughPolicy(t *testing.T) {
 }
-
-func TestShadowAgreesWithTheTallyOnTwoPoliciesInOneComment(t *testing.T) {
-[… 7 lines removed …]
-}
```

```diff
--- a/internal/factory/evidence/service_test.go
+++ b/internal/factory/evidence/service_test.go
@@ -31,4 +31,4 @@ type fakeSource struct {
 	merged   map[string][]PR // by the filter's first word
+	unmerged map[string][]PR // the same
 	reverts  []Revert
-	followed map[string]bool
 	err      error
@@ -74,7 +74,9 @@ func (f *fakeSource) MergedRecords(ctx context.Context, filter string) ([]PR, er
 func (f *fakeSource) RevertRecords(context.Context) ([]Revert, error) { return f.reverts, nil }
-func (f *fakeSource) AnyMerged(ctx context.Context, filter string) (bool, error) {
-	if err := f.enter(ctx, filter); err != nil {
-		return false, err
-	}
-	return f.followed[filter], nil
+
+// UnmergedRecords never waits on the gate: it is read before the classes, once per author.
+func (f *fakeSource) UnmergedRecords(_ context.Context, filter string) ([]PR, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.filters = append(f.filters, filter)
+	return f.unmerged[strings.Fields(filter)[0]], nil
 }
@@ -392,4 +394,5 @@ func TestOneReadPerRepositoryAtATime(t *testing.T) {
 	s.wait(t, "Smana/cloud-native-ref")
-	// One read: the reverts, then per class one author search and two label searches.
-	if n := src.searches(); n != 2*3 {
+	// One read: the reverts and the author's unmerged pull requests, then per class one author search
+	// and two label searches.
+	if n := src.searches(); n != 1+2*3 {
 		t.Fatalf("%d searches: %q", n, src.filters)
@@ -818,35 +821,14 @@ func TestRefreshPanicReleasesInFlightClaim(t *testing.T) {
 
-// PERF-M3: follow-up checks skip immature merges and batch mature PRs with OR-label queries,
-// bisecting only when a batch hits.
+// The follow-ups of a policy's merges are read six merges to a search, the youngest included: a
+// merged follow-up is a wrong call from the moment it merged.
 func TestCollectBatchesFollowUpSearches(t *testing.T) {
 	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
-	matureAt := now.Add(-10 * 24 * time.Hour)
-	immatureAt := now.Add(-2 * time.Hour)
-
 	var merges []PR
-	for i := 1; i <= 12; i++ {
-		merges = append(merges, PR{
-[… 6 lines removed …]
-		})
+	for i := 1; i <= 13; i++ {
+		merges = append(merges, PR{Number: i, MergedAt: now.Add(-2 * time.Hour), Labels: []Label{{Name: "factory/auto-merged:docs-links"}}})
 	}
-	// Add 3 immature PRs that must not trigger any follow-up search.
-	for i := 101; i <= 103; i++ {
-		merges = append(merges, PR{Number: i, MergedAt: immatureAt})
-	}
-
-	// Custom source that evaluates comma-separated label OR queries like GitHub Search.
 	src := &batchFollowUpSource{
-		fakeSource: &fakeSource{
-			file:   "factory: aws-0\n",
-			found:  true,
-			merged: map[string][]PR{`label:"factory/merged:docs-links"`: merges},
-		},
-		followedPRs: map[int]bool{9: true},
+		fakeSource: &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{`label:"factory/auto-merged:docs-links"`: merges}},
+		followUp:   PR{Number: 40, MergedAt: now.Add(-time.Hour), Labels: []Label{{Name: "factory/follow-up-of:#9"}}},
 	}
-
 	s := service(src, func() time.Time { return now })
@@ -855,14 +837,8 @@ func TestCollectBatchesFollowUpSearches(t *testing.T) {
 	}
-	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
-	if err != nil {
-		t.Fatal(err)
+	_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
+	if e := m["docs-links"]; e.Wrong == nil || *e.Wrong != (WrongCall{PullRequest: 9, Kind: WrongFollowUp, At: now.Add(-time.Hour)}) || e.Bad != 1 {
+		t.Fatalf("%+v", e)
 	}
-	ev := r.Classes[0].Evidence
-	if ev == nil || ev.Outcomes.FollowUp != 1 || ev.Outcomes.Mature != 12 {
-		t.Fatalf("unexpected outcomes: %+v", ev)
-	}
-	// Batch 1 (#1..#6): 1 call (false). Batch 2 (#7..#12): 1 call (true) + bisect (<= 7 calls).
-	// Total AnyMerged calls must be well under 12+3=15.
-	if src.anyMergedCalls >= 10 {
-		t.Fatalf("AnyMerged called %d times for 12 mature + 3 immature PRs, want <10 (batched)", src.anyMergedCalls)
+	if src.searches != 3 {
+		t.Fatalf("%d searches for 13 merges, want 3", src.searches)
 	}
@@ -872,14 +848,43 @@ type batchFollowUpSource struct {
 	*fakeSource
-	followedPRs    map[int]bool
-	anyMergedCalls int
+	followUp PR
+	searches int
 }
 
-func (b *batchFollowUpSource) AnyMerged(_ context.Context, filter string) (bool, error) {
-	b.anyMergedCalls++
-	for pr := range b.followedPRs {
-		if strings.Contains(filter, fmt.Sprintf(`"factory/follow-up-of:#%d"`, pr)) {
-			return true, nil
-		}
+func (b *batchFollowUpSource) MergedRecords(ctx context.Context, filter string) ([]PR, error) {
+	if !strings.Contains(filter, "factory/follow-up-of:") {
+		return b.fakeSource.MergedRecords(ctx, filter)
+	}
+	b.searches++
+	if strings.Contains(filter, `"`+b.followUp.Labels[0].Name+`"`) {
+		return []PR{b.followUp}, nil
+	}
+	return nil, nil
+}
+
+// A request for changes on a pull request still open restarts the count of every policy that
+// would have merged it, read by one search per author.
+func TestAnOpenPullRequestsRequestForChangesCounts(t *testing.T) {
+	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
+	agreed := cleanPRs(3)
+	open := cleanPRs(4)[3]
+	open.State, open.MergedBy = "OPEN", nil
+	rv := Review{Author: Actor{Login: "Smana"}, State: "CHANGES_REQUESTED", SubmittedAt: now.Add(-time.Hour)}
+	rv.Commit.OID = open.HeadRefOid
+	open.Reviews = []Review{rv}
+	for i := range agreed {
+		agreed[i].MergedAt = now.Add(-24 * time.Hour)
+	}
+	src := &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{"author:app/ogenki-agents": agreed},
+		unmerged: map[string][]PR{"author:app/ogenki-agents": {open}}}
+	s := service(src, func() time.Time { return now })
+	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
+		t.Fatal(err)
+	}
+	_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
+	if e := m["docs-links"]; e.Clean != 0 || e.Shadow.MergedUnchanged != 3 || e.Wrong == nil || e.Wrong.PullRequest != open.Number {
+		t.Fatalf("%+v", e)
+	}
+	if want := "author:app/ogenki-agents updated:>=2026-05-24 commenter:app/ogenki-agent-factory"; !slices.Contains(src.filters, want) {
+		t.Fatalf("no search %q in %q", want, src.filters)
 	}
-	return false, nil
 }
@@ -932,3 +937,3 @@ func TestASearchPastTheBoundIsReadByDayRanges(t *testing.T) {
 	d.byDay["2026-01-01"] = 7 // before since: never read
-	prs, err := mergedSince(t.Context(), d, func(m string) string { return "author:app/renovate merged:" + m }, since, now)
+	prs, err := recordsSince(t.Context(), d.MergedRecords, func(m string) string { return "author:app/renovate merged:" + m }, since, now)
 	if err != nil {
@@ -948,3 +953,3 @@ func TestASearchPastTheBoundIsReadByDayRanges(t *testing.T) {
 	d = &datedSource{byDay: map[string]int{"2026-11-20": 501}, bound: 500}
-	if _, err := mergedSince(t.Context(), d, func(m string) string { return "author:app/renovate merged:" + m }, since, now); !errors.Is(err, ErrTruncated) {
+	if _, err := recordsSince(t.Context(), d.MergedRecords, func(m string) string { return "author:app/renovate merged:" + m }, since, now); !errors.Is(err, ErrTruncated) {
 		t.Fatalf("one day past the bound: %v", err)
--- a/internal/factory/forge/records_test.go
+++ b/internal/factory/forge/records_test.go
@@ -78,9 +78,6 @@ func TestASearchPastTheBoundIsRefusedOnItsFirstPage(t *testing.T) {
 
-func TestRevertRecordsAndAnyMerged(t *testing.T) {
+func TestRevertRecords(t *testing.T) {
 	r := newRig(t)
-	r.gh.records = func(q string, _ any) string {
-		if strings.Contains(q, "follow-up-of") {
-			return `{"data":{"search":{"issueCount":1}}}`
-		}
-		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":30,"state":"MERGED","body":"Reverts Smana/demo#21",` +
+	r.gh.records = func(string, any) string {
+		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":30,"state":"MERGED","mergedAt":"2026-10-02T00:00:00Z","body":"Reverts Smana/demo#21",` +
 			`"labels":{"nodes":[{"name":"factory/drill"}],"pageInfo":{"hasNextPage":false}}}]}}}`
@@ -88,7 +85,29 @@ func TestRevertRecordsAndAnyMerged(t *testing.T) {
 	rs, err := r.g.RevertRecords(t.Context())
-	if err != nil || len(rs) != 1 || rs[0].State != "MERGED" || rs[0].Body != "Reverts Smana/demo#21" || rs[0].Labels[0].Name != "factory/drill" {
+	if err != nil || len(rs) != 1 || rs[0].State != "MERGED" || rs[0].Body != "Reverts Smana/demo#21" || rs[0].Labels[0].Name != "factory/drill" ||
+		!rs[0].MergedAt.Equal(time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)) {
 		t.Fatalf("%+v %v", rs, err)
 	}
-	if ok, err := r.g.AnyMerged(t.Context(), `label:"factory/follow-up-of:#21"`); err != nil || !ok {
-		t.Fatalf("%v %v", ok, err)
+}
+
+// An open or closed pull request is read for its requests for changes, each with its commit.
+func TestUnmergedRecords(t *testing.T) {
+	r := newRig(t)
+	var query string
+	r.gh.records = func(q string, _ any) string {
+		query = q
+		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":31,"state":"CLOSED","headRefOid":"b31",` +
+			`"reviews":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"state":"CHANGES_REQUESTED","commit":{"oid":"a31"},"submittedAt":"2026-10-03T00:00:00Z"}]}}]}}}`
+	}
+	prs, err := r.g.UnmergedRecords(t.Context(), "author:app/ogenki-agents updated:>=2026-05-01")
+	if err != nil || len(prs) != 1 || prs[0].State != "CLOSED" || len(prs[0].Reviews) != 1 {
+		t.Fatalf("%+v %v", prs, err)
+	}
+	if rv := prs[0].Reviews[0]; rv.Author.Login != "Smana" || rv.State != "CHANGES_REQUESTED" || rv.Commit.OID != "a31" || rv.SubmittedAt.Day() != 3 {
+		t.Fatalf("%+v", rv)
+	}
+	if query != "repo:Smana/demo is:pr is:unmerged author:app/ogenki-agents updated:>=2026-05-01" {
+		t.Fatalf("%q", query)
+	}
+	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], "reviews(last: 50, states: [CHANGES_REQUESTED])") {
+		t.Fatalf("the query: %s", b[len(b)-1])
 	}
--- a/internal/factory/api/evidence_test.go
+++ b/internal/factory/api/evidence_test.go
@@ -256,5 +256,5 @@ func (hangingSearch) RevertRecords(ctx context.Context) ([]evidence.Revert, erro
 }
-func (hangingSearch) AnyMerged(ctx context.Context, _ string) (bool, error) {
+func (hangingSearch) UnmergedRecords(ctx context.Context, _ string) ([]evidence.PR, error) {
 	<-ctx.Done()
-	return false, ctx.Err()
+	return nil, ctx.Err()
 }
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/evidence ./internal/factory/forge -count=1`
Expected: neither compiles.

```text
evidence/evidence_test.go:71:32: unknown field State in struct literal of type PR
evidence/evidence_test.go:84:12: undefined: Review
evidence/evidence_test.go:100:111: sh.Closed undefined (type ShadowTally has no field or method Closed)
evidence/evidence_test.go:118:134: undefined: wouldMerge
forge/records_test.go:87:10: rs[0].MergedAt undefined (type evidence.Revert has no field or method MergedAt)
forge/records_test.go:101:18: r.g.UnmergedRecords undefined (type *GitHub has no field or method UnmergedRecords)
```

- [ ] **Step 3: Count**

`mergedOn` says on whose word a pull request merged. The approval is read in the factory's own record, never in a label: any writer can set one.

```diff
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -2,7 +2,11 @@
 
-// Package evidence is a class's promotion evidence (merge policy stage 6, MP7): the count
-// scripts/shadow-merge-tally.sh makes, in Go, from the same pull request records. Shadow is the
-// script's default mode (merged unchanged at the judged head, per reviewer model), Outcomes its
-// --outcomes mode (bad mature outcomes and the Clopper-Pearson bound), Evaluate the eligibility
-// MP7 sets. Pure: the caller reads GitHub, and the tests read the script's own fixtures.
+// Package evidence is a policy's promotion evidence. One rule decides: enough agreed decisions
+// since the last wrong call, and one passed rollback drill.
+//
+// A decision is agreed when a maintainer merged, or approved and maku merged, exactly the commit the
+// policy would have merged. It is a wrong call when that merge is reverted, or a maintainer requests
+// changes on that commit. ShadowUnder counts both from pull request records, Outcomes what became of
+// the policy's own merges, Evaluate the eligibility. Pure: the caller reads GitHub.
+// scripts/public-record.py counts the same words for the published page, and both read
+// testdata/examples.json: a new rule starts with an example there.
 package evidence
@@ -41,6 +45,17 @@ type Comment struct {
 
-// PR is a merged pull request in `gh pr list --json number,headRefOid,mergedBy,mergedAt,labels,comments`
-// shape, the script's input.
+// Review is a review of a pull request, as gh prints it: the commit it was made on.
+type Review struct {
+	Author Actor  `json:"author"`
+	State  string `json:"state"`
+	Commit struct {
+		OID string `json:"oid"`
+	} `json:"commit"`
+	SubmittedAt time.Time `json:"submittedAt"`
+}
+
+// PR is a pull request in the shape `gh pr list --json` prints. State is empty or MERGED for a
+// merged one, else OPEN or CLOSED. Reviews are the requests for changes only.
 type PR struct {
 	Number         int       `json:"number"`
+	State          string    `json:"state,omitempty"`
 	HeadRefOid     string    `json:"headRefOid"`
@@ -52,2 +67,3 @@ type PR struct {
 	Comments       []Comment `json:"comments"`
+	Reviews        []Review  `json:"reviews,omitempty"`
 }
@@ -57,5 +73,6 @@ type PR struct {
 type Revert struct {
-	Body   string  `json:"body"`
-	Labels []Label `json:"labels"`
-	State  string  `json:"state"`
+	Body     string    `json:"body"`
+	Labels   []Label   `json:"labels"`
+	State    string    `json:"state"`
+	MergedAt time.Time `json:"mergedAt"`
 }
@@ -63,4 +80,3 @@ type Revert struct {
 // Logins are the factory App's full comment author, the merger App's merge actor, and the
-// repository's maintainers. A nil Maintainers keeps the legacy replay's actor rule; a non-nil
-// list admits only those maintainers' merges as clean evidence.
+// repository's maintainers: only their merges, approvals and reviews are evidence.
 type Logins struct {
@@ -70,3 +86,3 @@ type Logins struct {
 
-// login is the script's: lowercased, without app/ or [bot].
+// login is s lowercased, without app/ or [bot].
 func login(s string) string {
@@ -80,3 +96,3 @@ func (p PR) labelled(name string) bool {
 
-// The labels and markers the script reads.
+// The labels, states and markers read.
 const (
@@ -84,3 +100,7 @@ const (
 	labelRevertOf    = "factory/revert-of:#"
+	labelFollowUpOf  = "factory/follow-up-of:#"
+	labelMerged      = "factory/merged:"
+	labelAutoMerged  = "factory/auto-merged:"
 	labelRegression  = "factory/monitor:regression"
+	stateRequested   = "CHANGES_REQUESTED"
 	stateClosed      = "CLOSED"
@@ -92,12 +112,11 @@ const (
 var (
-	wouldArm = regexp.MustCompile(`event=would-arm-[0-9]+ head=([0-9a-f]+)`)
-	monitor  = regexp.MustCompile(`event=monitor-[0-9]+ verdict=([a-z]+)`)
-	record   = regexp.MustCompile(`agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+) files=([0-9]+|-)/([0-9]+) lines=([0-9]+|-)/([0-9]+) .*reviewer=([^ ]+) -->`)
+	monitor = regexp.MustCompile(`event=monitor-[0-9]+ verdict=([a-z]+)`)
+	record  = regexp.MustCompile(`agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+) files=([0-9]+|-)/([0-9]+) lines=([0-9]+|-)/([0-9]+) .*reviewer=([^ ]+) -->`)
 )
 
-// targets are the pull requests r reverts.
+// targets are the pull requests of repo r reverts, its name in any case.
 func (r Revert) targets(repo string) []int {
 	var out []int
-	prefix := "Reverts " + repo + "#"
-	for rest := r.Body; ; {
+	prefix := strings.ToLower("Reverts " + repo + "#")
+	for rest := strings.ToLower(r.Body); ; {
 		i := strings.Index(rest, prefix)
@@ -118,4 +137,10 @@ func (r Revert) targets(repo string) []int {
 	}
-	for _, l := range r.Labels {
-		if n, err := strconv.Atoi(strings.TrimPrefix(l.Name, labelRevertOf)); strings.HasPrefix(l.Name, labelRevertOf) && err == nil {
+	return append(out, numbered(r.Labels, labelRevertOf)...)
+}
+
+// numbered are the pull requests ls name after prefix.
+func numbered(ls []Label, prefix string) []int {
+	var out []int
+	for _, l := range ls {
+		if n, err := strconv.Atoi(strings.TrimPrefix(l.Name, prefix)); strings.HasPrefix(l.Name, prefix) && err == nil {
 			out = append(out, n)
@@ -130,7 +155,23 @@ func (r Revert) drill() bool {
 
-// reverted are the pull requests an open or merged revert reverts, drills apart (AM6).
-func reverted(reverts []Revert, repo string, drill bool) map[int]bool {
+// reverted are the pull requests a merged revert took back, and when: the newest time of several.
+func reverted(reverts []Revert, repo string) map[int]time.Time {
+	out := map[int]time.Time{}
+	for _, r := range reverts {
+		if r.State != stateMerged || r.drill() {
+			continue
+		}
+		for _, n := range r.targets(repo) {
+			if at, ok := out[n]; !ok || r.MergedAt.After(at) {
+				out[n] = r.MergedAt
+			}
+		}
+	}
+	return out
+}
+
+// drills are the pull requests an open or merged drill reverts (AM6).
+func drills(reverts []Revert, repo string) map[int]bool {
 	out := map[int]bool{}
 	for _, r := range reverts {
-		if r.State == stateClosed || r.drill() != drill {
+		if r.State == stateClosed || !r.drill() {
 			continue
@@ -145,4 +186,3 @@ func reverted(reverts []Revert, repo string, drill bool) map[int]bool {
 // own are the factory's comments of p matching re, oldest first; the newest is the last. A full
-// configured bot login is compared exactly. The bare login accepted by legacy replay fixtures keeps
-// the old normalized comparison; production configuration always supplies the full bot login.
+// configured bot login is compared exactly, a bare one without its app/ or [bot].
 func own(p PR, factory string, re *regexp.Regexp) []Comment {
@@ -168,10 +208,29 @@ type classRecord struct {
 
-// newestRecord is the newest record for class, wherever it sits in a comment's per-policy lines.
+// The decisions the count reads: a shadow policy's would-merge, and a maintainer's approval, which
+// is no policy's.
+const (
+	wouldMerge = "shadow:shadow_would_arm"
+	approved   = "arm:maintainer_approved"
+)
+
+func (r *classRecord) head() string     { return r.match[1] }
+func (r *classRecord) decision() string { return r.match[3] + ":" + r.match[4] }
+
+// records are the factory's decision records of p, oldest first, in the order each comment holds them.
+func records(p PR, factory string) []*classRecord {
+	var out []*classRecord
+	for _, c := range own(p, factory, record) {
+		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
+			out = append(out, &classRecord{comment: c, marker: m[0], match: m})
+		}
+	}
+	return out
+}
+
+// newestRecord is the last record of class in p's thread. An approval's names the class of a task
+// decided on one, and is not that policy's decision: the record beside it is.
 func newestRecord(p PR, class, factory string) *classRecord {
-	comments := own(p, factory, record)
-	for i := len(comments) - 1; i >= 0; i-- {
-		for _, m := range record.FindAllStringSubmatch(comments[i].Body, -1) {
-			if m[2] == class {
-				return &classRecord{comment: comments[i], marker: m[0], match: m}
-			}
+	for _, r := range slices.Backward(records(p, factory)) {
+		if r.match[2] == class && r.decision() != approved {
+			return r
 		}
@@ -201,13 +260,39 @@ type Reviewer struct {
 
-// ShadowTally is the script's default mode for one class: each merged pull request whose newest
-// factory would-arm comment names the class, by what became of the head it judged.
+// WrongCall is a decision found wrong: the pull request it was made on, how, and when.
+type WrongCall struct {
+	PullRequest int       `json:"pullRequest"`
+	Kind        string    `json:"kind"`
+	At          time.Time `json:"at"`
+}
+
+// The kinds of a wrong call. In shadow: the merge was reverted, or a maintainer requested changes on
+// the judged commit. Of a merge the policy made alone: reverted, regressed, or fixed by a follow-up.
+const (
+	WrongReverted  = "reverted"
+	WrongRequested = "changes_requested"
+	WrongRegressed = "regression"
+	WrongFollowUp  = "follow_up"
+)
+
+// Agreement is a pull request whose merge agreed with the policy, and when it merged.
+type Agreement struct {
+	PullRequest int
+	At          time.Time
+}
+
+// ShadowTally is what became of the pull requests a policy would have merged, over the whole
+// lookback: Evaluate counts from the last wrong call.
 type ShadowTally struct {
-	MergedUnchanged int        `json:"mergedUnchanged"`
-	Changed         int        `json:"changed"`
-	Reverted        int        `json:"reverted"`
-	AutoMerged      int        `json:"autoMerged"`
-	Drill           int        `json:"drill"`
-	Reviewers       []Reviewer `json:"reviewers"`
-	// Refused and RefusedMergedUnchanged are --strictness: the newest decisions a class row refused,
-	// and those a human then merged unchanged at that head (the gate's too-strict side).
+	// MergedUnchanged are the agreed decisions; Reverted the ones reverted since. Changed merged at
+	// another commit and Closed did not merge: neither costs the policy anything.
+	MergedUnchanged int `json:"mergedUnchanged"`
+	Changed         int `json:"changed"`
+	Closed          int `json:"closed"`
+	Reverted        int `json:"reverted"`
+	// AutoMerged merged alone, under another policy: nobody agreed.
+	AutoMerged int        `json:"autoMerged"`
+	Drill      int        `json:"drill"`
+	Reviewers  []Reviewer `json:"reviewers"`
+	// Refused and RefusedMergedUnchanged are the newest decisions a class row refused,
+	// and those a maintainer then merged unchanged at that head (the gate's too-strict side).
 	Refused                int `json:"refused"`
@@ -224,4 +309,5 @@ type ShadowTally struct {
 	Drilled []int `json:"-"`
-	// AgreedAt are the merge timestamps of MergedUnchanged pull requests, for promotion pace.
-	AgreedAt []time.Time `json:"-"`
+	// Agreed are the MergedUnchanged pull requests, Wrong the wrong calls found in shadow.
+	Agreed []Agreement `json:"-"`
+	Wrong  []WrongCall `json:"-"`
 }
@@ -257,11 +343,7 @@ func generationOf(body string) GenerationCount {
 
-// Shadow counts prs as the legacy tally does, without a resolved-policy comparison.
-func Shadow(prs []PR, reverts []Revert, class, repo string, l Logins) ShadowTally {
-	return shadow(prs, reverts, class, repo, l, policyVersion{})
-}
-
-// ShadowUnder counts only evidence earned under current or a tighter policy. known maps previously
-// observed resolved hashes to their classes; an unknown hash fails closed.
+// ShadowUnder counts the decisions of class on prs. A decision counts only when it was made under
+// current or a version no looser than it; known maps earlier versions by short hash, and a decision
+// under an unknown one does not count. A wrong call counts whatever version it was made under.
 func ShadowUnder(prs []PR, reverts []Revert, class, repo string, current config.Class, known map[string]config.Class, l Logins) ShadowTally {
-	return shadow(prs, reverts, class, repo, l, policyVersion{current: current, known: known, check: true})
+	return shadow(prs, reverts, class, repo, l, policyVersion{current: current, known: known})
 }
@@ -271,3 +353,2 @@ type policyVersion struct {
 	known   map[string]config.Class
-	check   bool
 }
@@ -277,5 +358,2 @@ type policyVersion struct {
 func (v policyVersion) allows(r *classRecord) (ok, unknown bool) {
-	if !v.check {
-		return true, false
-	}
 	h := r.resolvedHash()
@@ -292,7 +370,48 @@ func (v policyVersion) allows(r *classRecord) (ok, unknown bool) {
 
-func maintainerMerge(p PR, l Logins) bool {
-	if p.MergedBy == nil {
-		return false
+func (l Logins) maintainer(login string) bool {
+	return slices.ContainsFunc(l.Maintainers, func(m string) bool { return strings.EqualFold(login, m) })
+}
+
+// The words a merge can happen on.
+const (
+	onAPerson = "person"
+	onAPolicy = "policy"
+)
+
+// mergedOn is on whose word p merged: a person's when a maintainer merged it, or the merger did on a
+// maintainer's approval of that very commit; a policy's when the merger did alone; "" on anyone
+// else's. The approval is read in the factory's record, never in a label: any writer can set one.
+func (l Logins) mergedOn(p PR) string {
+	switch {
+	case p.MergedBy == nil:
+		return ""
+	case l.maintainer(p.MergedBy.Login):
+		return onAPerson
+	case login(p.MergedBy.Login) != login(l.Merger):
+		return ""
 	}
-	return slices.ContainsFunc(l.Maintainers, func(m string) bool { return strings.EqualFold(p.MergedBy.Login, m) })
+	if slices.ContainsFunc(records(p, l.Factory), func(r *classRecord) bool {
+		return r.decision() == approved && r.head() == p.HeadRefOid
+	}) {
+		return onAPerson
+	}
+	return onAPolicy
+}
+
+// requested are the wrong calls maintainers made on p by asking for changes on a commit class would
+// have merged. A later approval takes none back; a dismissed review is not among p's.
+func requested(p PR, class string, l Logins) []WrongCall {
+	judged := map[string]bool{}
+	for _, r := range records(p, l.Factory) {
+		if r.match[2] == class && r.decision() == wouldMerge {
+			judged[r.head()] = true
+		}
+	}
+	var out []WrongCall
+	for _, rv := range p.Reviews {
+		if rv.State == stateRequested && judged[rv.Commit.OID] && l.maintainer(rv.Author.Login) {
+			out = append(out, WrongCall{PullRequest: p.Number, Kind: WrongRequested, At: rv.SubmittedAt})
+		}
+	}
+	return out
 }
@@ -300,3 +419,3 @@ func maintainerMerge(p PR, l Logins) bool {
 func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version policyVersion) ShadowTally {
-	rev, drilled := reverted(reverts, repo, false), reverted(reverts, repo, true)
+	rev, drilled := reverted(reverts, repo), drills(reverts, repo)
 	var t ShadowTally
@@ -304,40 +423,32 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 	gens := map[GenerationCount]*GenerationCount{}
+	seen := map[int]bool{}
 	for _, p := range prs {
-		t.strictness(p, class, l)
+		if seen[p.Number] {
+			continue
+		}
+		seen[p.Number] = true
+		merged := p.State == "" || p.State == stateMerged
+		if merged {
+			t.strictness(p, class, l)
+		}
+		t.Wrong = append(t.Wrong, requested(p, class, l)...)
 		rec := newestRecord(p, class, l.Factory)
-		var last Comment
-		var head, model, marker string
-[… 25 lines removed …]
-			}
+		if rec == nil || rec.decision() != wouldMerge {
+			continue
 		}
-		by := ""
-		if p.MergedBy != nil {
-			by = login(p.MergedBy.Login)
+		word := l.mergedOn(p)
+		agreed := word == onAPerson && p.HeadRefOid == rec.head()
+		at, undone := rev[p.Number]
+		if agreed && undone {
+			t.Wrong = append(t.Wrong, WrongCall{PullRequest: p.Number, Kind: WrongReverted, At: at})
 		}
-		auto := by == login(l.Merger)
-		if !auto && l.Maintainers != nil && !maintainerMerge(p, l) {
+		if ok, unknown := version.allows(rec); !ok {
+			t.UnknownVersion += b2i(unknown)
+			continue
+		}
+		if !merged {
+			t.Closed += b2i(p.State == stateClosed)
+			continue
+		}
+		if word == "" {
 			continue
@@ -349,2 +460,3 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 		}
+		model := rec.match[9]
 		r := models[model]
@@ -355,13 +467,11 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 		switch {
-		case auto:
+		case word == onAPolicy:
 			t.AutoMerged++
-		case rev[p.Number]:
+		case agreed && undone:
 			t.Reverted++
-		case p.HeadRefOid == head:
+		case agreed:
 			t.MergedUnchanged++
 			r.MergedUnchanged++
-			bucket(gens, marker).MergedUnchanged++
-			if !p.MergedAt.IsZero() {
-				t.AgreedAt = append(t.AgreedAt, p.MergedAt)
-			}
+			bucket(gens, rec.marker).MergedUnchanged++
+			t.Agreed = append(t.Agreed, Agreement{PullRequest: p.Number, At: p.MergedAt})
 		default:
@@ -369,3 +479,3 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 			r.Changed++
-			bucket(gens, marker).Changed++
+			bucket(gens, rec.marker).Changed++
 		}
@@ -401,3 +511,3 @@ func bucket(gens map[GenerationCount]*GenerationCount, body string) *GenerationC
 
-// strictRows are the class rows whose refusal --strictness counts.
+// strictRows are the class rows whose refusal strictness counts.
 var strictRows = []string{"patch_too_large", "file_not_allowed", "file_protected", "file_added_or_deleted", "class_mismatch",
@@ -407,4 +517,4 @@ var handOff = regexp.MustCompile(`event=human-([a-z_]+)-[0-9]+`)
 
-// strictness counts p as --strictness does: its newest factory decision record, when it is
-// class's, refused by a class row (a hand-off takes the reason its event names).
+// strictness counts p's newest decision record of class when a class row refused it (a hand-off
+// takes the reason its event names).
 func (t *ShadowTally) strictness(p PR, class string, l Logins) {
@@ -425,3 +535,3 @@ func (t *ShadowTally) strictness(p PR, class string, l Logins) {
 	t.Refused++
-	if p.HeadRefOid == m[1] && (p.MergedBy == nil || login(p.MergedBy.Login) != login(l.Merger)) {
+	if p.HeadRefOid == m[1] && l.mergedOn(p) == onAPerson {
 		t.RefusedMergedUnchanged++
@@ -430,3 +540,3 @@ func (t *ShadowTally) strictness(p PR, class string, l Logins) {
 
-// OutcomeTally is the script's --outcomes mode: what became of the class's merges.
+// OutcomeTally is what became of the merges labelled with the policy.
 type OutcomeTally struct {
@@ -444,9 +554,11 @@ type OutcomeTally struct {
 	Drilled []int `json:"-"`
+	// Wrong are the wrong calls among the merges the policy made alone, at once: no window applies.
+	Wrong []WrongCall `json:"-"`
 }
 
-// Outcomes counts the class's merges (labelled factory/merged:<class> or factory/auto-merged:<class>,
-// one per number) as `--outcomes --window window` does at now; followed names the merges a merged
-// pull request labelled factory/follow-up-of:#<n> fixed.
-func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string, l Logins, now time.Time, window time.Duration) OutcomeTally {
-	rev, drilled := reverted(reverts, repo, false), reverted(reverts, repo, true)
+// Outcomes counts class's merges (labelled factory/merged:<class> or factory/auto-merged:<class>,
+// one per number) at now, their outcome known once older than window. followed is when the last pull
+// request labelled factory/follow-up-of:#<n> merged, for each merge n that has one.
+func Outcomes(merges []PR, reverts []Revert, followed map[int]time.Time, class, repo string, l Logins, now time.Time, window time.Duration) OutcomeTally {
+	rev, drilled := reverted(reverts, repo), drills(reverts, repo)
 	cutoff := now.Add(-window)
@@ -461,9 +573,21 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 		t.Numbers = append(t.Numbers, p.Number)
-		verdict := "none"
+		verdict, verdictAt := "none", p.MergedAt
 		if v := own(p, l.Factory, monitor); len(v) > 0 {
-			verdict = monitor.FindStringSubmatch(v[len(v)-1].Body)[1]
+			verdict, verdictAt = monitor.FindStringSubmatch(v[len(v)-1].Body)[1], v[len(v)-1].CreatedAt
 		}
-		isRev, isFollow := rev[p.Number], followed[p.Number]
+		revertedAt, isRev := rev[p.Number]
+		followedAt, isFollow := followed[p.Number]
 		isReg := p.labelled(labelRegression) || verdict == verdictRegressed
 		bad := isRev || isFollow || isReg
+		if p.labelled(labelAutoMerged + class) {
+			for _, w := range []struct {
+				is   bool
+				kind string
+				at   time.Time
+			}{{isRev, WrongReverted, revertedAt}, {isFollow, WrongFollowUp, followedAt}, {isReg, WrongRegressed, verdictAt}} {
+				if w.is {
+					t.Wrong = append(t.Wrong, WrongCall{PullRequest: p.Number, Kind: w.kind, At: w.at})
+				}
+			}
+		}
 		if drilled[p.Number] {
@@ -473,3 +597,3 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 		if p.MergedAt.After(cutoff) {
-			continue // immature: neither counts nor blocks
+			continue // immature: its outcome is not known yet
 		}
@@ -498,4 +622,4 @@ func b2i(b bool) int {
 
-// UpperBound is clopper-pearson.py's one-sided 95% upper bound on a failure rate after bad
-// failures in n: the p at which P(X <= bad) = 0.05, X ~ Binomial(n, p), by the same 60 bisections.
+// UpperBound is the Clopper-Pearson one-sided 95% upper bound on a failure rate after bad
+// failures in n: the p at which P(X <= bad) = 0.05, X ~ Binomial(n, p), by 60 bisections.
 // n == 0 bounds nothing: 1.
@@ -562,4 +686,4 @@ type Evidence struct {
 	Outcomes OutcomeTally `json:"outcomes"`
-	// Clean is the shadow decisions merged unchanged at their exact heads; Bad the bad mature
-	// outcomes; Immature the merges younger than the follow-up window; Pending the mature ones
+	// Clean is the agreed decisions merged since Wrong; Bad the pull requests with a wrong call in
+	// the lookback; Immature the merges younger than the follow-up window; Pending the mature ones
 	// with no verdict yet.
@@ -581,2 +705,6 @@ type Evidence struct {
 	ETAWeeks int `json:"etaWeeks,omitempty"`
+	// Wrong is the last wrong call, from which the count restarted; nil when there is none.
+	Wrong *WrongCall `json:"wrong,omitempty"`
+	// Counted are the pull requests Clean counts.
+	Counted []int `json:"-"`
 }
@@ -591,20 +719,30 @@ func RepoDrilled(reverts []Revert, repo string) bool {
 
-// Evaluate is MP7 on one class: eligible with at least minimum clean decisions, no bad mature
-// outcome, and a passed drill: on one of its pull requests, or, repoDrilled, on any of the
-// repository's (RepoDrilled). now is the clock for the 28-day promotion pace and ETA.
+// Evaluate is one policy's eligibility: at least minimum agreed decisions merged after its last wrong
+// call, and a passed drill, on one of its pull requests or, repoDrilled, on any of the repository's
+// (RepoDrilled). now is the clock for the 28-day promotion pace and ETA.
 func Evaluate(sh ShadowTally, out OutcomeTally, reverts []Revert, repo string, minimum int, repoDrilled bool, now time.Time) Evidence {
-	e := Evidence{Shadow: sh, Outcomes: out, Clean: sh.MergedUnchanged, Bad: out.Bad,
+	e := Evidence{Shadow: sh, Outcomes: out,
 		Immature: out.Merges - out.Mature, Pending: out.Inconclusive,
 		Bound: UpperBound(out.Bad, out.Conclusive), Budget: Budget, Minimum: minimum, Drill: DrillNone}
-	if !now.IsZero() {
-		cutoff := now.Add(-PaceWindow)
-		for _, at := range sh.AgreedAt {
-			if !at.IsZero() && !at.Before(cutoff) && !at.After(now) {
-				e.Pace++
-			}
+	wrong := map[int]bool{}
+	for _, w := range slices.Concat(sh.Wrong, out.Wrong) {
+		wrong[w.PullRequest] = true
+		if e.Wrong == nil || w.At.After(e.Wrong.At) {
+			e.Wrong = &w
 		}
-		if e.Clean < minimum && e.Pace > 0 {
-			weeklyPace := float64(e.Pace) / (PaceWindow.Hours() / (7 * 24))
-			e.ETAWeeks = int(math.Ceil(float64(minimum-e.Clean) / weeklyPace))
+	}
+	e.Bad = len(wrong)
+	for _, a := range sh.Agreed {
+		if e.Wrong != nil && !a.At.After(e.Wrong.At) {
+			continue
 		}
+		e.Clean++
+		e.Counted = append(e.Counted, a.PullRequest)
+		if !now.IsZero() && !a.At.Before(now.Add(-PaceWindow)) && !a.At.After(now) {
+			e.Pace++
+		}
+	}
+	if e.Clean < minimum && e.Pace > 0 {
+		weeklyPace := float64(e.Pace) / (PaceWindow.Hours() / (7 * 24))
+		e.ETAWeeks = int(math.Ceil(float64(minimum-e.Clean) / weeklyPace))
 	}
@@ -634,5 +772,2 @@ func Evaluate(sh ShadowTally, out OutcomeTally, reverts []Revert, repo string, m
 	}
-	if e.Bad > 0 {
-		e.Blockers = append(e.Blockers, BlockBadOutcome)
-	}
 	if e.Drill != DrillPassed {
```

- [ ] **Step 4: Read the reviews, the pull requests that did not merge, and the follow-ups' dates**

```diff
--- a/internal/factory/forge/records.go
+++ b/internal/factory/forge/records.go
@@ -23,3 +23,3 @@ var ErrLabelsTruncated = errors.New("forge: a pull request has more labels than
 
-// recordPages bounds the record reads: shadow-merge-tally.sh's --limit 500, in pages of 50 small
+// recordPages bounds the record reads: 500 pull requests, in pages of 50 small
 // enough that the newest 50 comments of each stay a bounded answer. The newest comment decides every count, so
@@ -38,3 +38,11 @@ type recordNode struct {
 		MergedBy    *actor
-		Labels      struct {
+		Reviews     struct {
+			Nodes []struct {
+				Author      *actor
+				State       string
+				Commit      *struct{ Oid githubv4.GitObjectID }
+				SubmittedAt *githubv4.DateTime
+			}
+		} `graphql:"reviews(last: 50, states: [CHANGES_REQUESTED])"`
+		Labels struct {
 			Nodes    []struct{ Name string }
@@ -99,5 +107,15 @@ func labels(n recordNode) []evidence.Label {
 // MergedRecords are the merged pull requests matching filter (search qualifiers the caller builds
-// from config, never from a request), in the shape shadow-merge-tally.sh reads from gh.
+// from config, never from a request), in the shape gh prints them.
 func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
-	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s is:pr is:merged %s", g.owner, g.name, filter))
+	return g.records(ctx, "is:merged "+filter)
+}
+
+// UnmergedRecords are the open and closed pull requests matching filter, as MergedRecords reads the
+// merged ones.
+func (g *GitHub) UnmergedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
+	return g.records(ctx, "is:unmerged "+filter)
+}
+
+func (g *GitHub) records(ctx context.Context, filter string) ([]evidence.PR, error) {
+	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s is:pr %s", g.owner, g.name, filter))
 	if err != nil {
@@ -108,3 +126,3 @@ func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.P
 		p := n.PullRequest
-		pr := evidence.PR{Number: p.Number, HeadRefOid: p.HeadRefOid, BaseRefName: p.BaseRefName, Labels: labels(n)}
+		pr := evidence.PR{Number: p.Number, State: p.State, HeadRefOid: p.HeadRefOid, BaseRefName: p.BaseRefName, Labels: labels(n)}
 		if p.MergeCommit != nil {
@@ -121,2 +139,12 @@ func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.P
 		}
+		for _, rv := range p.Reviews.Nodes {
+			r := evidence.Review{Author: evidence.Actor{Login: rv.Author.login()}, State: rv.State}
+			if rv.Commit != nil {
+				r.Commit.OID = string(rv.Commit.Oid)
+			}
+			if rv.SubmittedAt != nil {
+				r.SubmittedAt = rv.SubmittedAt.Time
+			}
+			pr.Reviews = append(pr.Reviews, r)
+		}
 		out = append(out, pr)
@@ -126,3 +154,3 @@ func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.P
 
-// RevertRecords are the pull requests titled Revert, any state: the script's reverts_of.
+// RevertRecords are the pull requests titled Revert, any state.
 func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
@@ -134,3 +162,7 @@ func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
 	for _, n := range nodes {
-		out = append(out, evidence.Revert{Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)})
+		r := evidence.Revert{Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)}
+		if at := n.PullRequest.MergedAt; at != nil {
+			r.MergedAt = at.Time
+		}
+		out = append(out, r)
 	}
@@ -138,14 +170 @@ func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
 }
-
-// AnyMerged is whether a merged pull request matches filter: one follow-up search of the script.
-[… 10 lines removed …]
-}
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -33,4 +33,4 @@ type Source interface {
 	MergedRecords(ctx context.Context, filter string) ([]PR, error)
+	UnmergedRecords(ctx context.Context, filter string) ([]PR, error)
 	RevertRecords(ctx context.Context) ([]Revert, error)
-	AnyMerged(ctx context.Context, filter string) (bool, error)
 	FenceFile(ctx context.Context) (path string, body []byte, found bool, err error)
@@ -646,3 +646,16 @@ func (s *Service) collectAll(ctx context.Context, cfg *config.Config, rc *config
 	out := make([]Evidence, len(cs))
-	fc := &followUpCache{hits: map[int]bool{}}
+	unmerged := map[string][]PR{} // by author: every class of one author reads the same
+	for _, c := range cs {
+		for _, a := range c.authors {
+			if _, ok := unmerged[a]; ok {
+				continue
+			}
+			prs, err := recordsSince(ctx, src.UnmergedRecords, func(updated string) string { return "author:" + a + " updated:" + updated + commentedBy(l.Factory) }, since, now)
+			if err != nil {
+				return head{}, nil, fmt.Errorf("evidence: %w", err)
+			}
+			unmerged[a] = prs
+		}
+	}
+	fc := &followUpCache{at: map[int]time.Time{}}
 	// Each class reads serially, so Parallel classes at once is Parallel searches at once.
@@ -652,3 +665,3 @@ func (s *Service) collectAll(ctx context.Context, cfg *config.Config, rc *config
 		g.Go(func() error {
-			e, err := collect(gctx, src, c, reverts, rc.Name, drilled, l, now, since, fc, known[c.name])
+			e, err := collect(gctx, src, c, reverts, rc.Name, drilled, l, now, since, fc, known[c.name], unmerged)
 			out[i] = e
@@ -1020,24 +1033,19 @@ const followUpBatchSize = 6
 
-// followUpCache deduplicates follow-up lookups across classes within one collectAll pass.
+// followUpCache deduplicates follow-up lookups across classes within one collectAll pass: when each
+// merge's last follow-up merged, zero for none.
 type followUpCache struct {
-	mu   sync.Mutex
-	hits map[int]bool
+	mu sync.Mutex
+	at map[int]time.Time
 }
 
-func (c *followUpCache) get(n int) (bool, bool) {
-	if c == nil {
-		return false, false
-	}
+func (c *followUpCache) get(n int) (time.Time, bool) {
 	c.mu.Lock()
 	defer c.mu.Unlock()
-	hit, ok := c.hits[n]
-	return hit, ok
+	at, ok := c.at[n]
+	return at, ok
 }
 
-func (c *followUpCache) set(n int, hit bool) {
-	if c == nil {
-		return
-	}
+func (c *followUpCache) set(n int, at time.Time) {
 	c.mu.Lock()
-	c.hits[n] = hit
+	c.at[n] = at
 	c.mu.Unlock()
@@ -1060,9 +1068,5 @@ func followUpFilter(nums []int) string {
 
-// resolveFollowUps populates followed for nums using batched OR-label queries, bisecting only when
-// a batch has at least one follow-up PR.
-func resolveFollowUps(ctx context.Context, src Source, nums []int, followed map[int]bool, cache *followUpCache) error {
-	if len(nums) == 0 {
-		return nil
-	}
-	hit, err := src.AnyMerged(ctx, followUpFilter(nums))
+// followUps fills cache with when the last merged follow-up of each of nums merged, by one search.
+func followUps(ctx context.Context, src Source, nums []int, cache *followUpCache) error {
+	prs, err := src.MergedRecords(ctx, followUpFilter(nums))
 	if err != nil {
@@ -1070,29 +1074,31 @@ func resolveFollowUps(ctx context.Context, src Source, nums []int, followed map[
 	}
-	if !hit || len(nums) == 1 {
-		for _, n := range nums {
-			followed[n] = hit
-			cache.set(n, hit)
+	last := map[int]time.Time{}
+	for _, p := range prs {
+		for _, n := range numbered(p.Labels, labelFollowUpOf) {
+			if p.MergedAt.After(last[n]) {
+				last[n] = p.MergedAt
+			}
 		}
-		return nil
 	}
-	mid := len(nums) / 2
-	if err := resolveFollowUps(ctx, src, nums[:mid], followed, cache); err != nil {
-		return err
+	for _, n := range nums {
+		cache.set(n, last[n])
 	}
-	return resolveFollowUps(ctx, src, nums[mid:], followed, cache)
+	return nil
 }
 
-// collect reads one class: the script's two modes, then MP7, with the repository's drill.
-//
-[… 6 lines removed …]
-		commenter = " commenter:" + SearchLogin(l.Factory)
+// commentedBy narrows a search to the pull requests the factory commented on, when its login is
+// known: the count reads no other, and a busy author's (Renovate's) would overflow the read.
+func commentedBy(factory string) string {
+	if factory == "" {
+		return ""
 	}
+	return " commenter:" + SearchLogin(factory)
+}
+
+// collect reads one class: the pull requests it judged, merged or not, and its own merges.
+func collect(ctx context.Context, src Source, c class, reverts []Revert, repo string, drilled bool, l Logins, now, since time.Time, cache *followUpCache,
+	known map[string]config.Class, unmerged map[string][]PR) (Evidence, error) {
 	var judged []PR
 	for _, a := range c.authors {
-		prs, err := mergedSince(ctx, src, func(merged string) string { return "author:" + a + " merged:" + merged + commenter }, since, now)
+		prs, err := recordsSince(ctx, src.MergedRecords, func(merged string) string { return "author:" + a + " merged:" + merged + commentedBy(l.Factory) }, since, now)
 		if err != nil {
@@ -1100,7 +1106,7 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 		}
-		judged = append(judged, prs...)
+		judged = append(append(judged, prs...), unmerged[a]...)
 	}
 	var merges []PR
-	for _, label := range []string{"factory/merged:", "factory/auto-merged:"} {
-		prs, err := mergedSince(ctx, src, func(merged string) string { return fmt.Sprintf(`label:"%s%s" merged:%s`, label, c.name, merged) }, since, now)
+	for _, label := range []string{labelMerged, labelAutoMerged} {
+		prs, err := recordsSince(ctx, src.MergedRecords, func(merged string) string { return fmt.Sprintf(`label:"%s%s" merged:%s`, label, c.name, merged) }, since, now)
 		if err != nil {
@@ -1110,20 +1116,13 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 	}
-	followed := map[int]bool{}
-	cutoff := now.Add(-c.window)
+	followed := map[int]time.Time{}
 	seen := map[int]bool{}
-	var pending []int
+	var unread []int
 	for _, p := range merges {
-		if seen[p.Number] || p.MergedAt.After(cutoff) {
-			continue
+		if _, ok := cache.get(p.Number); !ok && !seen[p.Number] {
+			unread = append(unread, p.Number)
 		}
 		seen[p.Number] = true
-		if hit, ok := cache.get(p.Number); ok {
-			followed[p.Number] = hit
-			continue
-		}
-		pending = append(pending, p.Number)
 	}
-	for i := 0; i < len(pending); i += followUpBatchSize {
-		end := min(i+followUpBatchSize, len(pending))
-		if err := resolveFollowUps(ctx, src, pending[i:end], followed, cache); err != nil {
+	for batch := range slices.Chunk(unread, followUpBatchSize) {
+		if err := followUps(ctx, src, batch, cache); err != nil {
 			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
@@ -1131,4 +1130,9 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 	}
+	for n := range seen {
+		if at, _ := cache.get(n); !at.IsZero() {
+			followed[n] = at
+		}
+	}
 	sh := ShadowUnder(judged, reverts, c.name, repo, c.resolved, known, l)
-	out := Outcomes(merges, reverts, followed, repo, l, now, c.window)
+	out := Outcomes(merges, reverts, followed, c.name, repo, l, now, c.window)
 	return Evaluate(sh, out, reverts, repo, c.minimum, drilled, now), nil
@@ -1136,3 +1140,3 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 
-// mergedSince is every record src holds merged on or after the day since, by the search
+// recordsSince is every record search holds dated on or after the day since, by the filter
 // query(">=since"). A search past the read's bound (ErrTruncated) is read again as two searches of
@@ -1141,3 +1145,3 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 // past the bound is refused with ErrTruncated.
-func mergedSince(ctx context.Context, src Source, query func(merged string) string, since, now time.Time) ([]PR, error) {
+func recordsSince(ctx context.Context, search func(context.Context, string) ([]PR, error), query func(dates string) string, since, now time.Time) ([]PR, error) {
 	today := now.UTC().Truncate(24 * time.Hour)
@@ -1145,7 +1149,7 @@ func mergedSince(ctx context.Context, src Source, query func(merged string) stri
 	read = func(from time.Time, to *time.Time) ([]PR, error) {
-		merged, last := ">="+from.Format(time.DateOnly), today
+		dates, last := ">="+from.Format(time.DateOnly), today
 		if to != nil {
-			merged, last = from.Format(time.DateOnly)+".."+to.Format(time.DateOnly), *to
+			dates, last = from.Format(time.DateOnly)+".."+to.Format(time.DateOnly), *to
 		}
-		prs, err := src.MergedRecords(ctx, query(merged))
+		prs, err := search(ctx, query(dates))
 		days := int(last.Sub(from) / (24 * time.Hour))
```

- [ ] **Step 5: Write the rule in the pages**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -799,2 +799,2 @@ class's evidence and let a maintainer ask to promote a shadow class to live. The
-[tally](#calibration)'s, computed in Go from the same records (`internal/factory/evidence`, tested
-on the script's fixtures), read through the repository's App connection over the last 180 days and
+factory's own decision records, with the merges, reverts and reviews that followed
+(`internal/factory/evidence`), read through the repository's App connection over the last 180 days and
@@ -816,2 +816,2 @@ Each class's evidence:
-| clean | Shadow decisions merged unchanged at the head their would-arm comment judged |
-| bad | Mature, conclusive merges of the class reverted (not a drill), followed up or regressed |
+| clean | Agreed decisions since the last wrong call: a maintainer merged, or approved and Maku merged, the judged head |
+| wrong, bad | The last [wrong call]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}), from which `clean` restarts; how many pull requests had one |
@@ -823,2 +823,2 @@ Each class's evidence:
-A class is eligible with at least `mergeGuardrails.minPromotionEvidence` agreed decisions (20, the `clean` count), no
-bad mature outcome, and a passed drill. **Promote to live** reads the evidence again server side
+A class is eligible with at least its minimum of agreed decisions since its last wrong call (the
+`clean` count; 5 at `evidence: low`, else `mergeGuardrails.minPromotionEvidence`, 20) and a passed drill. **Promote to live** reads the evidence again server side
@@ -844 +844 @@ minimum; one of `policyManagement.operators` approves it (for 14 days) or refuse
-approved exception carries a promotion at its own minimum. Bad outcomes and the drill still block.
+approved exception carries a promotion at its own minimum. A missing drill still blocks.
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -130,0 +131,5 @@ status field only, but an older CRD drops what the factory writes there.
+- **The promotion count has one rule, applied to past pull requests too.** A policy needs its minimum of
+  agreed decisions since its last wrong call, and a passed drill. A pull request a maintainer approved
+  and Maku merged now counts as agreed, when it is the commit the policy judged. A revert, or a
+  maintainer's request for changes on that commit, restarts the count. Counts move on the first read
+  after the upgrade ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})).
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -26,2 +26,2 @@ manifest and no `.policy.yml` rule is needed (`maku/merge-gate` is the gate stat
-   single drill covers the repository: evidence now accumulates only from maintainer
-   merges at the exact judged head. Once a policy reaches its minimum of agreed decisions (`5` for `evidence: low`,
+   single drill covers the repository: evidence now accumulates each time a maintainer merges, or
+   approves for Maku to merge, exactly the head a policy judged. Once a policy reaches its minimum of agreed decisions (`5` for `evidence: low`,
@@ -280,2 +280,2 @@ A shadow policy runs every row a live one does and records `shadow_would_arm` (o
-[promotion evidence](#promotion-shadow-to-live): only `shadow_would_arm` decisions merged unchanged
-at their head count. Grants are never consulted in shadow.
+[promotion evidence](#promotion-shadow-to-live): only `shadow_would_arm` decisions a maintainer
+merged, or approved for Maku to merge, at exactly that head count. Grants are never consulted in shadow.
@@ -840 +840 @@ consumer's change, live consumers first.
-A policy is eligible when all three hold (`evidence.Evaluate`):
+A policy needs enough agreed decisions since its last wrong call, and one passed rollback drill:
@@ -844,2 +844 @@ A policy is eligible when all three hold (`evidence.Evaluate`):
-| `below_minimum` | At least the policy's minimum shadow decisions a maintainer merged unchanged at the head the decision judged: `5` at `evidence: low`, `20` at `standard` (the default) |
-| `bad_outcome` | No mature, conclusive merge of the policy was reverted (other than a drill), followed up or regressed |
+| `below_minimum` | The policy has its minimum of agreed decisions, merged after its last wrong call: `5` at `evidence: low`, `20` at `standard` (the default) |
@@ -847,0 +847,12 @@ A policy is eligible when all three hold (`evidence.Evaluate`):
+| What people did with the commit the policy would have merged | Counts as |
+|---|---|
+| A maintainer merged it, or approved it and Maku merged it | **Agreed** |
+| That merge was reverted later, by Maku or with GitHub's Revert button | A **wrong call**, from when the revert merged. A drill is none |
+| A maintainer requested changes on it | A **wrong call**, from when they asked. A later approval does not erase it; dismissing the review does |
+| Another commit was merged, or the pull request was closed | Nothing: both are shown |
+| Maku merged it alone, under another policy | Nothing |
+
+**A wrong call restarts the count.** Only decisions merged after it count, and no exception is needed
+to recover. For a policy that was live, a merge it made alone is a wrong call when it is reverted,
+regresses or needs a follow-up fix, at once: `followUpWindow` delays only the outcome figures.
+
--- a/website/content/docs/use/automation/merge-policies.md
+++ b/website/content/docs/use/automation/merge-policies.md
@@ -41 +41 @@ A `shadow` policy becomes `live` through a pull request that changes its binding
-1. **Check evidence on the Policies page.** A policy is eligible with enough **agreed** shadow decisions (pull requests the gate would have merged that a maintainer merged unchanged at the same head) and the repository has passed a rollback drill.
+1. **Check evidence on the Policies page.** A policy is eligible with enough **agreed** shadow decisions (pull requests the gate would have merged that a maintainer merged, or approved for Maku to merge, at the same head) since its last wrong call, and the repository has passed a rollback drill.
@@ -63 +63 @@ pages, in `maku policy` and in the comments names who judged it: a signal, a mai
-| **agreed** | A maintainer merged a shadow decision unchanged, at the judged head | The maintainer read every line | `clean`, `mergedUnchanged` |
+| **agreed** | A maintainer merged a shadow decision unchanged, or approved it and Maku merged it, at the judged head | The maintainer read every line | `clean`, `mergedUnchanged` |
@@ -66 +66 @@ pages, in `maku policy` and in the comments names who judged it: a signal, a mai
-| **wrong call** | A merge under a policy later found wrong | A drill | `bad` |
+| **wrong call** | A decision later found wrong: its merge was reverted, or a maintainer requested changes on the judged head. The count of agreed decisions restarts after it | A drill, a closed pull request | `wrong`, `bad` |
```

Run: `hack/docs.sh && cd web && npm run build`
Expected: `web/src/generated/how-policies-decide.ts` and `app.js` change.

- [ ] **Step 6: Run the packages**

Run: `go test ./internal/factory/evidence ./internal/factory/forge ./internal/factory/api ./internal/factory/promote ./internal/humanapi -count=1`
Expected: `ok` five times.

- [ ] **Step 7: Commit**

```bash
git add internal web website
git commit -m "feat(factory): count approvals as agreement, and restart after a wrong call"
```

### Task 5: An approved merge is judged by every shadow policy (EP2)

**Files:**
- Modify: `internal/factory/reconciler/arm.go`, `internal/factory/reconciler/merge.go`, `internal/factory/reconciler/select.go`
- Test: `internal/factory/reconciler/merge_gate_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`

**Interfaces:**
- Consumes: from the merge gate safety plan, MS3's order of the decision, `ShadowHold.Reason`, and `recordVersion` in `withRecord`.
- Produces: `ArmInputs.RecordOnly bool`, and `func shadowsOnApproval(in ArmInputs, p gatePolicy) []ShadowHold`. `withRecord` writes them as it writes any other shadow record.

- [ ] **Step 1: Write the failing test**

```diff
--- a/internal/factory/reconciler/merge_gate_test.go
+++ b/internal/factory/reconciler/merge_gate_test.go
@@ -8,2 +8,3 @@ import (
 	"regexp"
+	"slices"
 	"strings"
@@ -180,2 +181,57 @@ func TestShadowRecordedForEachHoldingPolicy(t *testing.T) {
 
+// An approval arms the merge before any policy decides, so most approved merges left no policy
+// record. Each shadow policy that holds is judged beside the approval, in the same reconcile, and the
+// merge is what it was: on a check still running, or a diff that cannot be read, it neither waits nor
+// changes.
+func TestAnApprovedMergeIsJudgedByEveryShadowPolicy(t *testing.T) {
+	md := []string{`^.+\.md$`}
+	for name, tc := range map[string]struct {
+		classes map[string]config.Class
+		diffErr error
+		want    []string // the shadow records beside the approval's
+	}{
+		"two hold": {classes: map[string]config.Class{
+			"docs-links": {Shadow: true, DiffShape: "links-only", MaxModifiedLines: 20},
+			"docs":       {Shadow: true, DiffShape: "links-only", AllowedFiles: md},
+			"yaml":       {Shadow: true, DiffShape: "links-only", AllowedFiles: []string{`^.+\.yaml$`}},
+		}, want: []string{"docs-links shadow:shadow_would_arm", "docs shadow:shadow_would_arm"}},
+		"one still waits on its own check": {classes: map[string]config.Class{
+			"docs-links": {Shadow: true, DiffShape: "links-only", HoldoutChecks: []string{"Never reported"}},
+			"docs":       {Shadow: true, DiffShape: "links-only", AllowedFiles: md},
+		}, want: []string{"docs shadow:shadow_would_arm"}},
+		"one asks for an approval on this path": {classes: map[string]config.Class{
+			"docs-links": {Shadow: true, DiffShape: "links-only", MaxModifiedLines: 20},
+			"docs":       {Shadow: true, DiffShape: "links-only", RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: md}}},
+		}, want: []string{"docs-links shadow:shadow_would_arm", "docs shadow:shadow_would_require_approval"}},
+		"the diff is too large to read": {classes: map[string]config.Class{"docs-links": {Shadow: true, DiffShape: "links-only"}},
+			diffErr: forge.ErrDiffTooLarge},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
+			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
+			g.r.Cfg.Current().Repositories[0].Classes = tc.classes
+			g.f.SetChecks(12, green("SUCCESS"))
+			g.f.SetFiles(map[string]string{testFile: "[x](old.md)"}, map[string]string{testFile: "[x](new.md)"})
+			if tc.diffErr != nil {
+				g.f.SetDiffError(tc.diffErr)
+				g.f.SetPullFiles(12, forge.FilePatch{Path: testFile, Status: "modified"})
+			}
+			pr, _ := g.f.PullRequest(t.Context(), 12)
+			pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
+			g.f.SetPR(pr)
+			tk := g.reconcile(t, "3buqdlot", 1)
+			if tk.Status.Phase != v1alpha1.PhaseAutoMerging || tk.Status.PullRequest.MergedHow != "approved" || !slices.Equal(g.f.Armed(), []string{"PR_12 abc"}) {
+				t.Fatalf("the approval merges it: %s %s, merged %q", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
+			}
+			var got []string
+			for _, m := range regexp.MustCompile(`agent-factory-decision head=abc class=(\S+) decision=(\S+)`).FindAllStringSubmatch(strings.Join(g.f.Comments(12), "\n"), -1) {
+				got = append(got, m[1]+" "+m[2])
+			}
+			if len(got) == 0 || got[0] != "- arm:maintainer_approved" || !slices.Equal(got[1:], tc.want) {
+				t.Fatalf("records %q, want the approval's, then %q", got, tc.want)
+			}
+		})
+	}
+}
+
 // Review Focus 5: a diff no policy admits, on a task whose label names a shadow class, is
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/reconciler -run TestAnApprovedMergeIsJudged -count=1`
Expected:

```text
--- FAIL: TestAnApprovedMergeIsJudgedByEveryShadowPolicy/two_hold
    records ["- arm:maintainer_approved"], want the approval's, then ["docs-links shadow:shadow_would_arm" "docs shadow:shadow_would_arm"]
--- FAIL: TestAnApprovedMergeIsJudgedByEveryShadowPolicy/one_still_waits_on_its_own_check
    records ["- arm:maintainer_approved"], want the approval's, then ["docs shadow:shadow_would_arm"]
--- FAIL: TestAnApprovedMergeIsJudgedByEveryShadowPolicy/one_asks_for_an_approval_on_this_path
    records ["- arm:maintainer_approved"], want the approval's, then ["docs-links shadow:shadow_would_arm" "docs shadow:shadow_would_require_approval"]
```

- [ ] **Step 3: Judge them after the approval, for the record**

`whole` keeps the merge as it is when GitHub cannot give the whole diff: it still merges on the approval, and no policy is judged. `RecordOnly` reads no approval and waits for no check.

```diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -82,2 +82,5 @@ type ArmInputs struct {
 	Reuse ReuseRead `json:"-"`
+	// RecordOnly judges the policies as if no maintainer had approved, on a pull request an approval
+	// already merges: for their records, so it reads no approval and waits for nothing.
+	RecordOnly bool `json:",omitempty"`
 }
@@ -153,2 +156,13 @@ type ShadowHold struct {
 
+// shadowsOnApproval are the shadow policies that hold on a pull request an approval merges, judged on
+// the same inputs without the approval.
+func shadowsOnApproval(in ArmInputs, p gatePolicy) []ShadowHold {
+	in.RecordOnly = true
+	d := decideUnder(in, p)
+	if d.Verdict != "shadow" {
+		return d.Shadows
+	}
+	return append([]ShadowHold{{Name: d.Matched, Reason: d.Reason, Rows: d.Rows}}, d.Shadows...)
+}
+
 // CIState over the required checks: FAILURE if any Actions-backed run of a required check failed
@@ -312,2 +326,5 @@ func front(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.Cl
 	}
+	if in.RecordOnly {
+		return ArmDecision{}, false // the approval has decided: only the policies' own rows are left
+	}
 	if !cl.Adopted() && rc.Merge.ApproveToMerge { // R-B1: adopted classes keep today's path (AM1)
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -189,2 +189,3 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	d := decideUnder(in, policy)
+	whole := false // the diff was read, contents included
 	evaluated := d // the evaluator's own decision, before the rows read after it, for dual evaluation
@@ -214,3 +215,3 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		diff, ferr := r.merger(ctx).Diff(ctx, "main", pr.HeadSHA)
-		whole := ferr == nil
+		whole = ferr == nil
 		if (errors.Is(ferr, forge.ErrDiffTooLarge) || errors.Is(ferr, forge.ErrNotAFile)) && d.Verdict == "arm" && d.Reason == "maintainer_approved" {
@@ -279,2 +280,7 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	}
+	if d.Verdict == "arm" && d.Reason == "maintainer_approved" && whole {
+		// The approval has decided. What each shadow policy would have done is its evidence: judged
+		// here, for the record only.
+		d.Shadows = shadowsOnApproval(in, policy)
+	}
 	// D11: an arm's success is posted last, after every check that can still hold it and
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -175,3 +175,5 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	// a shadow one beside a live policy that holds, is recorded as considered and waits for nothing.
-	pending := func(wait, hold []held) bool { return len(wait) > 0 && (len(hold) == 0 || stricter(wait[0], hold[0])) }
+	pending := func(wait, hold []held) bool {
+		return !in.RecordOnly && len(wait) > 0 && (len(hold) == 0 || stricter(wait[0], hold[0]))
+	}
 	switch {
```

- [ ] **Step 4: Update the pages**

```diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -133 +133,2 @@ status field only, but an older CRD drops what the factory writes there.
-  and Maku merged now counts as agreed, when it is the commit the policy judged. A revert, or a
+  and Maku merged now counts as agreed, when it is the commit the policy judged, and every approved
+  merge now records what each shadow policy would have done. A revert, or a
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -854,0 +855,4 @@ A policy needs enough agreed decisions since its last wrong call, and one passed
+An approval given before the gate's first decision counts too: Maku judges each shadow policy in the
+same pass as the merge, for the record only. The merge waits for none of them, so a policy whose own
+check is still running leaves no record.
+
```

- [ ] **Step 5: Run the package**

Run: `go test ./internal/factory/reconciler -count=1`
Expected: `ok`

- [ ] **Step 6: Commit**

```bash
git add internal website
git commit -m "feat(factory): judge the shadow policies on an approved merge"
```

### Task 6: The wrong call has a name everywhere (EP3, EP5)

`bad_outcome` leaves the blockers. `below_minimum` says it instead, in the CLI, the policy page and the promotion's body: "2 of 5 agreed since the wrong call on #412".

**Files:**
- Modify: `internal/app/maku_policy_online.go`, `internal/factory/meaning/progress.go`, `internal/factory/promote/promote.go`, `internal/factory/promote/recognize.go`, `internal/humanapi/policy.go`, `web/src/class-card.ts`, `web/src/promote-blockers.ts`, `web/src/settings-api.ts`, `web/src/settings.ts`
- Test: `internal/app/maku_policy_online_test.go`, `internal/factory/meaning/progress_test.go`, `internal/factory/promote/held_test.go`, `internal/factory/promote/promote_test.go`, `internal/factory/promote/recognize_test.go`, `internal/humanapi/policy_test.go`, `web/test/class-card.test.ts`, `web/test/settings-api.test.ts`
- Docs: `website/content/docs/operate/merge-policies.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`

**Interfaces:**
- Consumes: `Evidence.Wrong`, `.Counted`, `ShadowTally.Closed` (Task 4).
- Produces: `meaning.Counts{Agreed, Minimum, RestartedBy, Merged, Changed, Closed, WrongCalls, Merges, Quiet int; Drill string}`; `func meaning.WrongKind(kind string) string`; `func vetoOf(e evidence.Evidence, threshold int) string`. In `web/src`: `WrongCall`, and `sinceWords(e)`.

- [ ] **Step 1: Write the failing tests**

```diff
--- a/internal/factory/meaning/progress_test.go
+++ b/internal/factory/meaning/progress_test.go
@@ -17,2 +17,4 @@ func TestProgress(t *testing.T) {
 			"7 of 20 agreed: you merged 7 unchanged, changed 1. 0 wrong calls. Rollback drill: not done."},
+		{meaning.Progress("shadow", prose, meaning.Counts{Agreed: 2, Minimum: 5, RestartedBy: 412, Merged: 14, Changed: 1, Closed: 2, WrongCalls: 1, Drill: "passed"}),
+			"2 of 5 agreed since the wrong call on #412: in all, you merged 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done."},
 		{meaning.Progress("live", links, meaning.Counts{Merges: 34, Quiet: 34}),
@@ -64,2 +66,5 @@ func TestBlocker(t *testing.T) {
 	}
+	if says, _ := meaning.Blocker("below_minimum", meaning.Counts{Agreed: 2, Minimum: 5, RestartedBy: 412}, meaning.Rules{}); says != "Needs 3 more decisions you agree with: 2 of 5 agreed since the wrong call on #412." {
+		t.Error(says)
+	}
 	if says, next := meaning.Blocker("Unchecked", c, meaning.Rules{UncheckedStaysShadow: true}); says != "Nothing checks what these changes mean, so this policy cannot merge alone." || next == "" {
--- a/internal/factory/promote/promote_test.go
+++ b/internal/factory/promote/promote_test.go
@@ -91,3 +91,3 @@ func promotionRig(mode string) (*Service, *fakeGit) {
 				Class: "docs", Mode: mode, Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed,
-					Shadow: evidence.ShadowTally{Judged: []int{42, 43}}},
+					Counted: []int{42, 43}, Wrong: &evidence.WrongCall{PullRequest: 12, Kind: evidence.WrongReverted}},
 				Proposal: &evidence.Proposal{Path: "factory/repository-ai-native-ref.yaml", Line: 8, File: manifest},
@@ -115,4 +115,4 @@ func TestOpenPromotesOneLineWithItsEvidence(t *testing.T) {
 	in.Mode = config.ModeLive
-	for _, want := range []string{"Once merged: " + meaning.Build(in).Text, "**Meaning checked by** nothing: this is prose", "20 agreed decisions (minimum 20)",
-		"0 wrong calls", "rollback drill done", "Agreed decisions:", "/pull/42", "/pull/43", "never merges it"} {
+	for _, want := range []string{"Once merged: " + meaning.Build(in).Text, "**Meaning checked by** nothing: this is prose", "20 agreed decisions (minimum 20) since the wrong call on #12 (its merge was reverted)",
+		"rollback drill done", "Agreed decisions:", "/pull/42", "/pull/43", "never merges it"} {
 		if !strings.Contains(git.createBody, want) {
--- a/internal/factory/promote/recognize_test.go
+++ b/internal/factory/promote/recognize_test.go
@@ -144,8 +144,10 @@ func TestRecognize(t *testing.T) {
 			before: func(_ *testing.T, r *heldRig) {
-				r.report.Classes[0].Evidence.Bad, r.report.Classes[0].Evidence.Blockers = 1, []string{evidence.BlockBadOutcome}
+				r.report.Classes[0].Evidence.Clean, r.report.Classes[0].Evidence.Wrong = 0, &evidence.WrongCall{PullRequest: 7, Kind: evidence.WrongReverted}
 			},
 			state: factoryv1.PromotionVetoed, reason: evidence.BlockBadOutcome, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
-		"a wrong call the blockers do not name still vetoes": {read: []string{liveFile},
-			before: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Bad = 1 },
-			state:  factoryv1.PromotionVetoed, reason: evidence.BlockBadOutcome, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
+		"a wrong call the count has recovered from is no veto": {read: []string{liveFile},
+			before: func(_ *testing.T, r *heldRig) {
+				r.report.Classes[0].Evidence.Wrong = &evidence.WrongCall{PullRequest: 7, Kind: evidence.WrongReverted}
+			},
+			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
 		"a missing drill at merge keeps it, vetoed": {read: []string{liveFile},
@@ -908,3 +910,3 @@ func TestRecognizeNeedsEvidenceReadAfterTheMerge(t *testing.T) {
 		"a wrong call found only after the merge vetoes": {
-			later: func(e *evidence.Evidence) { e.Bad, e.Blockers = 1, []string{evidence.BlockBadOutcome} },
+			later: func(e *evidence.Evidence) { e.Clean, e.Wrong = 0, &evidence.WrongCall{PullRequest: 7} },
 			state: factoryv1.PromotionVetoed, out: []string{"docs-links:vetoed"}},
--- a/internal/factory/promote/held_test.go
+++ b/internal/factory/promote/held_test.go
@@ -644,7 +644,7 @@ func TestOpenRefusalsCarryTheirReasons(t *testing.T) {
 		"below the minimum": {mutate: func(r *heldRig) { r.report.Classes[0].Evidence.Clean = 12 }, blockers: []string{evidence.BlockBelowMinimum}},
-		"a wrong call and no drill": {
+		"a restarted count and no drill": {
 			mutate: func(r *heldRig) {
-				r.report.Classes[0].Evidence.Bad, r.report.Classes[0].Evidence.Drill = 1, evidence.DrillNone
+				r.report.Classes[0].Evidence.Clean, r.report.Classes[0].Evidence.Drill = 0, evidence.DrillNone
 			},
-			blockers: []string{evidence.BlockBadOutcome, evidence.BlockNoDrill},
+			blockers: []string{evidence.BlockBelowMinimum, evidence.BlockNoDrill},
 		},
--- a/internal/humanapi/policy_test.go
+++ b/internal/humanapi/policy_test.go
@@ -393,7 +393,7 @@ func TestPromotionRequest(t *testing.T) {
 		// MR4: a class at evidence low needs its own 5, not the report's 20.
-		"low evidence, five":  {"maint", 5, 0, evidence.DrillPassed, req, http.StatusCreated, ""},
-		"low evidence, four":  {"maint", 4, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
-		"a reader":            {"anyone", 20, 0, evidence.DrillPassed, req, http.StatusForbidden, "not_a_maintainer"},
-		"nineteen":            {"maint", 19, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
-		"a bad outcome":       {"maint", 30, 1, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
+		"low evidence, five": {"maint", 5, 0, evidence.DrillPassed, req, http.StatusCreated, ""},
+		"low evidence, four": {"maint", 4, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
+		"a reader":           {"anyone", 20, 0, evidence.DrillPassed, req, http.StatusForbidden, "not_a_maintainer"},
+		"nineteen":           {"maint", 19, 0, evidence.DrillPassed, req, http.StatusConflict, "not_eligible"},
+		"a wrong call before the count restarted": {"maint", 30, 1, evidence.DrillPassed, req, http.StatusCreated, ""},
 		"no drill":            {"maint", 30, 0, evidence.DrillOpen, req, http.StatusConflict, "not_eligible"},
--- a/internal/app/maku_policy_online_test.go
+++ b/internal/app/maku_policy_online_test.go
@@ -325,2 +325,24 @@ func TestPolicyExplainOfAPolicy(t *testing.T) {
 
+// A wrong call restarts the count: the progress names it, and so do its own line, with a link, and the
+// blocker.
+func TestAWrongCallIsNamed(t *testing.T) {
+	e := &evidence.Evidence{Clean: 2, Minimum: 5, Bad: 1, Drill: evidence.DrillPassed, ETAWeeks: 3,
+		Shadow: evidence.ShadowTally{MergedUnchanged: 13, Reverted: 1, Changed: 1, Closed: 2},
+		Wrong:  &evidence.WrongCall{PullRequest: 412, Kind: evidence.WrongRequested}}
+	for got, want := range map[string]string{
+		meaning.Progress("shadow", meaning.Sentence{}, countsOf(e)): "2 of 5 agreed since the wrong call on #412: in all, you merged 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done.",
+		wrongLine(e.Wrong, "Smana/a"):                               "Last wrong call: a maintainer requested changes on the commit it would have merged. https://github.com/Smana/a/pull/412",
+		shadowProgress(e):                                           "2 of 5 agreed since the wrong call on #412 · about 3 weeks at the last 28 days' pace",
+	} {
+		if got != want {
+			t.Errorf("got  %q\nwant %q", got, want)
+		}
+	}
+	// An exception carries its own minimum: the wrong call has already restarted the count.
+	later := time.Now().Add(time.Hour)
+	if _, ok := usableException([]makucli.Exception{{Class: "docs", State: "approved", ExpiresAt: &later, Minimum: 2}}, "docs", e, time.Now()); !ok {
+		t.Error("an exception the count meets is usable after a wrong call")
+	}
+}
+
 // D10, RP7: a demoted policy reads as served, shadow, says why, offers its promotion and what
```

```diff
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -189,3 +189,3 @@ describe("a class card", () => {
     };
-    expect(say({ eligible: true, blockers: [] })).toBe("Eligible to promote: enough agreed decisions, no wrong call, rollback drill done.");
+    expect(say({ eligible: true, blockers: [] })).toBe("Eligible to promote: enough agreed decisions, rollback drill done.");
     expect(say({ clean: 4, bad: 1, blockers: ["below_minimum", "bad_outcome", "no_drill", "odd_one"] })).toBe("Blocks promotion:");
@@ -405,2 +405,16 @@ describe("a class card", () => {
 
+  // A wrong call restarts the count: the card names it, links it, and shows the whole record beside.
+  it("names and links the wrong call that restarted the count", () => {
+    const p = page();
+    p.report.classes[0].evidence = ev({ clean: 2, minimum: 5, bad: 1, wrong: { pullRequest: 412, kind: "changes_requested", at: "2026-10-10T00:00:00Z" },
+      shadow: { ...ev().shadow, mergedUnchanged: 13, reverted: 1, closed: 2 } });
+    const c = classCard(p.report.classes[0], ctx(p));
+    expect(c.querySelector(".evidence-progress")?.textContent)
+      .toBe("2 of 5 agreed since the wrong call on #412: in all, you merged 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done.");
+    expect(c.querySelector(".evidence-wrong")?.textContent).toBe("Last wrong call: #412, a maintainer requested changes on the commit it would have merged.");
+    expect(c.querySelector(".evidence-wrong a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/412");
+    expect(c.querySelector(".promote-blockers li")?.textContent)
+      .toBe("Needs 3 more decisions you agree with: 2 of 5 agreed since the wrong call on #412. Merge unchanged the pull requests it would have merged.");
+  });
+
   // W6: a maintainer sees Promote disabled, one line per blocker with its next step.
@@ -416,3 +430,3 @@ describe("a class card", () => {
       "Needs 13 more decisions you agree with. Merge unchanged the pull requests it would have merged.",
-      "1 wrong call among its recent merges. Read each one in the decisions list: a wrong call blocks promotion.",
+      "1 wrong call among its recent merges. The count restarted after the last one: promote again once enough decisions agree.",
       "No rollback drill on this repository yet. Run `maku policy drill owner/name#PR` on a merged pull request, then merge the revert it opens.",
--- a/web/test/settings-api.test.ts
+++ b/web/test/settings-api.test.ts
@@ -110,5 +110,5 @@ describe("a refusal in words", () => {
     expect(explainRefusal(err, { clean: 18, minimum: 20, bad: 2 })).toBe("Not eligible to promote: Needs 2 more decisions you agree with. " +
-      "Merge unchanged the pull requests it would have merged. 2 wrong calls among its recent merges. Read each one in the decisions list: a wrong call blocks promotion.");
+      "Merge unchanged the pull requests it would have merged. 2 wrong calls among its recent merges. The count restarted after the last one: promote again once enough decisions agree.");
     expect(explainRefusal(err)).toBe("Not eligible to promote: Needs more decisions you agree with. " +
-      "Merge unchanged the pull requests it would have merged. Wrong calls among its recent merges. Read each one in the decisions list: a wrong call blocks promotion.");
+      "Merge unchanged the pull requests it would have merged. Wrong calls among its recent merges. The count restarted after the last one: promote again once enough decisions agree.");
   });
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/meaning ./internal/factory/promote ./internal/humanapi ./internal/app -count=1`
Expected:

```text
meaning/progress_test.go:18:76: unknown field RestartedBy in struct literal of type meaning.Counts
--- FAIL: TestOpenPromotesOneLineWithItsEvidence
    promote_test.go:119: body lacks "20 agreed decisions (minimum 20) since the wrong call on #12 (its merge was reverted)"
humanapi/policy_test.go:416: 409 {"blockers":["bad_outcome"],…}
```

- [ ] **Step 3: Say it in Go**

```diff
--- a/internal/factory/meaning/progress.go
+++ b/internal/factory/meaning/progress.go
@@ -10,8 +10,25 @@ import (
 // Counts are a policy's evidence as its words read them: agreed (the wire `clean`) of the
-// minimum, the shadow decisions a maintainer changed, the wrong calls (`bad`), the live merges and
-// the quiet ones among them, and the repository's rollback drill.
+// minimum since the last wrong call, which RestartedBy names (0 for none); in all, the shadow
+// decisions Merged unchanged, Changed and Closed; the wrong calls (`bad`), the live merges and the
+// quiet ones among them, and the repository's rollback drill.
 type Counts struct {
-	Agreed, Minimum, Changed, WrongCalls int
-	Merges, Quiet                        int
-	Drill                                string
+	Agreed, Minimum, RestartedBy        int
+	Merged, Changed, Closed, WrongCalls int
+	Merges, Quiet                       int
+	Drill                               string
+}
+
+// WrongKind is how a decision was found wrong (evidence.WrongCall's Kind), in words.
+func WrongKind(kind string) string {
+	switch kind {
+	case "reverted":
+		return "its merge was reverted"
+	case "changes_requested":
+		return "a maintainer requested changes on the commit it would have merged"
+	case "regression":
+		return "main regressed after it merged"
+	case "follow_up":
+		return "a later fix corrected it"
+	}
+	return strings.ReplaceAll(kind, "_", " ")
 }
@@ -53,4 +70,20 @@ func Progress(mode string, s Sentence, c Counts) string {
 	}
-	return fmt.Sprintf("%d of %d agreed: you merged %d unchanged, changed %d. %s. Rollback drill: %s.",
-		c.Agreed, c.Minimum, c.Agreed, c.Changed, wrong, DrillWords(c.Drill))
+	tail := fmt.Sprintf("unchanged, changed %d", c.Changed)
+	if c.Closed > 0 {
+		tail += fmt.Sprintf(", closed %d", c.Closed)
+	}
+	tail += fmt.Sprintf(". %s. Rollback drill: %s.", wrong, DrillWords(c.Drill))
+	if c.RestartedBy > 0 {
+		return fmt.Sprintf("%s: in all, you merged %d %s", c.since(), c.Merged, tail)
+	}
+	return fmt.Sprintf("%s: you merged %d %s", c.since(), c.Agreed, tail)
+}
+
+// since is the count toward the minimum, and what restarted it.
+func (c Counts) since() string {
+	s := fmt.Sprintf("%d of %d agreed", c.Agreed, c.Minimum)
+	if c.RestartedBy > 0 {
+		s += fmt.Sprintf(" since the wrong call on #%d", c.RestartedBy)
+	}
+	return s
 }
@@ -77,3 +110,7 @@ func blocker(code string, c *Counts, r Rules) (says, next string, known bool) {
 		if c != nil {
-			says = "Needs " + plural(max(1, c.Minimum-c.Agreed), "more decision", "more decisions") + " you agree with."
+			says = "Needs " + plural(max(1, c.Minimum-c.Agreed), "more decision", "more decisions") + " you agree with"
+			if c.RestartedBy > 0 {
+				says += ": " + c.since()
+			}
+			says += "."
 		}
@@ -85,3 +122,3 @@ func blocker(code string, c *Counts, r Rules) (says, next string, known bool) {
 		}
-		return says, "Read each one in the decisions list: a wrong call blocks promotion.", true
+		return says, "The count restarted after the last one: promote again once enough decisions agree.", true
 	case "no_drill", "drill_not_passed":
--- a/internal/factory/promote/promote.go
+++ b/internal/factory/promote/promote.go
@@ -579,3 +579,3 @@ func thresholdOf(minimum int, c evidence.ClassReport, rep evidence.Report) (int,
 
-// notEligible is RP5's gate: agreed decisions at the threshold, no wrong call, a passed drill; nil
+// notEligible is RP5's gate: agreed decisions at the threshold and a passed drill; nil
 // when every one holds, else a *NotEligibleError naming each that does not, as the broker does.
@@ -586,5 +586,2 @@ func notEligible(e evidence.Evidence, threshold int) error {
 	}
-	if e.Bad > 0 {
-		blockers = append(blockers, evidence.BlockBadOutcome)
-	}
 	if e.Drill != evidence.DrillPassed {
@@ -789,7 +786,11 @@ func bodyFor(cfg *config.Config, repository, class string, c evidence.ClassRepor
 	fmt.Fprintf(&body, "Evidence read at %s:\n\n", rep.EvidenceAt.UTC().Format("2006-01-02 15:04 UTC"))
-	fmt.Fprintf(&body, "- %d agreed decisions (minimum %d): shadow decisions a maintainer merged unchanged\n- %d wrong calls\n- rollback drill %s\n",
-		e.Clean, e.Minimum, e.Bad, meaning.DrillWords(e.Drill))
-	if len(e.Shadow.Judged) > 0 {
+	since := ""
+	if e.Wrong != nil {
+		since = fmt.Sprintf(" since the wrong call on #%d (%s)", e.Wrong.PullRequest, meaning.WrongKind(e.Wrong.Kind))
+	}
+	fmt.Fprintf(&body, "- %d agreed decisions (minimum %d)%s: a maintainer merged, or approved, exactly the commit the policy would have merged\n- rollback drill %s\n",
+		e.Clean, e.Minimum, since, meaning.DrillWords(e.Drill))
+	if len(e.Counted) > 0 {
 		body.WriteString("\nAgreed decisions:\n")
-		for _, n := range e.Shadow.Judged {
+		for _, n := range e.Counted {
 			fmt.Fprintf(&body, "- https://github.com/%s/pull/%d\n", repository, n)
--- a/internal/factory/promote/recognize.go
+++ b/internal/factory/promote/recognize.go
@@ -5,2 +5,3 @@ package promote
 import (
+	"cmp"
 	"context"
@@ -11,2 +12,3 @@ import (
 	"log/slog"
+	"slices"
 	"strconv"
@@ -377,3 +379,3 @@ func (r *Recognizer) recognize(ctx context.Context, rc *config.Repository, in fa
 	}
-	if veto := vetoOf(ev); veto != "" { // RP6: the vetoes again, not the count
+	if veto := vetoOf(ev, in.Threshold); veto != "" { // RP6: the vetoes again, not the count
 		_, _, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionVetoed, Reason: veto, Outcome: OutcomeVetoed}, pr)
@@ -574,14 +576,10 @@ func classEvidence(rep evidence.Report, class string) (evidence.Evidence, bool)
 
-// vetoOf is the veto e carries (RP6), "" when none: a wrong call or a drill not passed, read from
-// the blockers and from the counts they come from, so neither alone can let a promotion through.
-func vetoOf(e evidence.Evidence) string {
-	for _, b := range e.Blockers {
-		if b == evidence.BlockBadOutcome || b == evidence.BlockNoDrill {
-			return b
-		}
-	}
+// vetoOf is the veto e carries (RP6), "" when none: a wrong call that took the count below the
+// threshold the promotion was opened at, or a drill not passed. A count below it with no wrong call
+// is none: records age out of the lookback.
+func vetoOf(e evidence.Evidence, threshold int) string {
 	switch {
-	case e.Bad > 0:
+	case e.Wrong != nil && e.Clean < cmp.Or(threshold, e.Minimum):
 		return evidence.BlockBadOutcome
-	case e.Drill != evidence.DrillPassed:
+	case e.Drill != evidence.DrillPassed || slices.Contains(e.Blockers, evidence.BlockNoDrill):
 		return evidence.BlockNoDrill
--- a/internal/humanapi/policy.go
+++ b/internal/humanapi/policy.go
@@ -466,3 +466,3 @@ func (s *Server) requestPromotion(w http.ResponseWriter, r *http.Request) {
 	ev := *c.Evidence
-	if ev.Clean < threshold || ev.Bad > 0 || ev.Drill != evidence.DrillPassed {
+	if ev.Clean < threshold || ev.Drill != evidence.DrillPassed {
 		promotionRefusal(w, ev, threshold)
@@ -557,5 +557,2 @@ func promotionRefusal(w http.ResponseWriter, ev evidence.Evidence, threshold int
 	}
-	if ev.Bad > 0 {
-		blockers = append(blockers, "bad_outcome")
-	}
 	if ev.Drill != evidence.DrillPassed {
--- a/internal/app/maku_policy_online.go
+++ b/internal/app/maku_policy_online.go
@@ -244,4 +244,14 @@ func countsOf(e *evidence.Evidence) meaning.Counts {
 	}
-	return meaning.Counts{Agreed: e.Clean, Minimum: e.Minimum, Changed: e.Shadow.Changed, WrongCalls: e.Bad,
+	c := meaning.Counts{Agreed: e.Clean, Minimum: e.Minimum, Changed: e.Shadow.Changed, WrongCalls: e.Bad,
+		Merged: e.Shadow.MergedUnchanged + e.Shadow.Reverted, Closed: e.Shadow.Closed,
 		Merges: e.Outcomes.Merges, Quiet: max(0, e.Outcomes.Conclusive-e.Outcomes.Bad), Drill: e.Drill}
+	if e.Wrong != nil {
+		c.RestartedBy = e.Wrong.PullRequest
+	}
+	return c
+}
+
+// wrongLine is the wrong call that restarted a policy's count, with its link.
+func wrongLine(w *evidence.WrongCall, repository string) string {
+	return fmt.Sprintf("Last wrong call: %s. https://github.com/%s/pull/%d", oneLine(meaning.WrongKind(w.Kind)), oneLine(repository), w.PullRequest)
 }
@@ -284,2 +294,5 @@ func shadowProgress(e *evidence.Evidence) string {
 	base := fmt.Sprintf("%d of %d agreed", e.Clean, e.Minimum)
+	if e.Wrong != nil {
+		base += fmt.Sprintf(" since the wrong call on #%d", e.Wrong.PullRequest)
+	}
 	if e.Clean >= e.Minimum {
@@ -337,3 +350,3 @@ func promoteLine(class, repository, exception string) string {
 func usableException(es []makucli.Exception, class string, e *evidence.Evidence, now time.Time) (makucli.Exception, bool) {
-	if e == nil || e.Bad > 0 || e.Drill != evidence.DrillPassed {
+	if e == nil || e.Drill != evidence.DrillPassed {
 		return makucli.Exception{}, false
@@ -515,2 +528,5 @@ func (r Maku) explainPolicy(ctx context.Context, client makucli.Client, reposito
 		lines = append(lines, meaning.Progress(c.Mode, *c.Meaning, countsOf(e)))
+		if e.Wrong != nil {
+			lines = append(lines, wrongLine(e.Wrong, repository))
+		}
 		if underException {
```

- [ ] **Step 4: Say it on the policy's page**

```diff
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -14,3 +14,3 @@ import { blockerLine, blockerLines, blockerList } from "./promote-blockers";
 import { explain, explainRefusal, LADDER_LEGEND, policyState, post, timeText, trackRecord } from "./settings-api";
-import type { Binding, Catalogue, CatalogueClass, CatalogueProfile, ClassReport, Evidence, Promotion, PromotionIntent, Proposal, RepositoryPage } from "./settings";
+import type { Binding, Catalogue, CatalogueClass, CatalogueProfile, ClassReport, Evidence, Promotion, PromotionIntent, Proposal, RepositoryPage, WrongCall } from "./settings";
 
@@ -188,3 +188,21 @@ export function progressWords(c: ClassReport): string {
   const agreed = e.clean > e.minimum ? `${e.clean} agreed (${e.minimum} needed)` : `${e.clean} of ${e.minimum} agreed`;
-  return `${agreed}: you merged ${e.clean} unchanged, changed ${e.shadow.changed}. ${wrong}. Rollback drill: ${drillWords(e.drill)}.`;
+  const tail = `unchanged, changed ${e.shadow.changed}${e.shadow.closed ? `, closed ${e.shadow.closed}` : ""}. ${wrong}. Rollback drill: ${drillWords(e.drill)}.`;
+  if (e.wrong) return `${agreed} since the wrong call on #${e.wrong.pullRequest}: in all, you merged ${e.shadow.mergedUnchanged + e.shadow.reverted} ${tail}`;
+  return `${agreed}: you merged ${e.clean} ${tail}`;
+}
+
+const wrongKinds: Record<string, string> = {
+  reverted: "its merge was reverted",
+  changes_requested: "a maintainer requested changes on the commit it would have merged",
+  regression: "main regressed after it merged",
+  follow_up: "a later fix corrected it",
+};
+
+// wrongLine is the wrong call that restarted the count, linked.
+function wrongLine(w: WrongCall, repository: string): HTMLElement {
+  const p = el("p", undefined, "evidence-wrong");
+  const a = el("a", `#${w.pullRequest}`);
+  a.href = `https://github.com/${repository}/pull/${w.pullRequest}`;
+  p.append("Last wrong call: ", a, `, ${wrongKinds[w.kind] ?? w.kind.replaceAll("_", " ")}.`);
+  return p;
 }
@@ -255,2 +273,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     card.append(el("p", progressWords(c), "evidence-live"), certainty(e));
+    if (e.wrong) card.append(wrongLine(e.wrong, r.repository));
   } else if (c.mode === "off" || c.mode === "disabled") {
@@ -259,3 +278,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     const exc = ctx.page.exceptions.find((x) => x.class === c.class && x.state === "approved" && Date.parse(x.expiresAt ?? "") > Date.now());
-    const eligible = e.eligible || (!!exc && e.clean >= exc.minimum && e.bad === 0 && e.drill === "passed");
+    const eligible = e.eligible || (!!exc && e.clean >= exc.minimum && e.drill === "passed");
     const extras: Node[] = [];
@@ -266,2 +285,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     card.append(evidenceBar(e, eligible), el("p", progressWords(c), "evidence-progress"), certainty(e, extras));
+    if (e.wrong) card.append(wrongLine(e.wrong, r.repository));
     // A repository-held class is promoted by maku's pull request: editing mode by hand demotes it (RP7).
@@ -273,3 +293,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
     card.append(el("p", eligible
-      ? (e.eligible ? "Eligible to promote: enough agreed decisions, no wrong call, rollback drill done." : `Eligible to promote under exception ${exc!.id} (${exc!.minimum} agreed decisions required).`)
+      ? (e.eligible ? "Eligible to promote: enough agreed decisions, rollback drill done." : `Eligible to promote under exception ${exc!.id} (${exc!.minimum} agreed decisions required).`)
       : (e.blockers ?? []).length ? "Blocks promotion:" : "Blocks promotion: no reason given.", "evidence-eligibility"));
--- a/web/src/promote-blockers.ts
+++ b/web/src/promote-blockers.ts
@@ -15,8 +15,13 @@ const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one :
 
+// sinceWords is the count toward the minimum, and the wrong call that restarted it.
+export function sinceWords(e: Pick<Evidence, "clean" | "minimum" | "wrong">): string {
+  return `${e.clean} of ${e.minimum} agreed${e.wrong ? ` since the wrong call on #${e.wrong.pullRequest}` : ""}`;
+}
+
 // Without the evidence (e undefined), a blocker that counts is said with no count: a made-up one
 // would be wrong.
-export function blockerLine(code: string, e: Pick<Evidence, "clean" | "minimum" | "bad"> | undefined, rules: BlockerRules = {}): BlockerLine {
+export function blockerLine(code: string, e: Pick<Evidence, "clean" | "minimum" | "bad" | "wrong"> | undefined, rules: BlockerRules = {}): BlockerLine {
   switch (code) {
     case "below_minimum":
-      return { code, says: e ? `Needs ${plural(Math.max(1, e.minimum - e.clean), "more decision", "more decisions")} you agree with.` : "Needs more decisions you agree with.",
+      return { code, says: e ? `Needs ${plural(Math.max(1, e.minimum - e.clean), "more decision", "more decisions")} you agree with${e.wrong ? `: ${sinceWords(e)}` : ""}.` : "Needs more decisions you agree with.",
         next: "Merge unchanged the pull requests it would have merged." };
@@ -24,3 +29,3 @@ export function blockerLine(code: string, e: Pick<Evidence, "clean" | "minimum"
       return { code, says: e ? `${plural(Math.max(1, e.bad), "wrong call", "wrong calls")} among its recent merges.` : "Wrong calls among its recent merges.",
-        next: "Read each one in the decisions list: a wrong call blocks promotion." };
+        next: "The count restarted after the last one: promote again once enough decisions agree." };
     case "no_drill":
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -34,3 +34,3 @@ const reasons: Record<string, string> = {
   not_an_operator: "Only a platform operator may decide an exception.",
-  not_eligible: "The evidence does not meet the minimum, has a bad outcome, or has no passed drill: the lines under the policy say what to do next.",
+  not_eligible: "Fewer agreed decisions than the minimum since the last wrong call, or no passed drill: the lines under the policy say what to do next.",
   not_promotable: "The class is neither a shadow class nor a demoted one of the repository's own policy file, or is not served from a Repository.",
@@ -60,3 +60,3 @@ export function explain(code: string): string {
 // with its next step, counted from the class's evidence when given; any other refusal is explain's.
-export function explainRefusal(err: unknown, e?: Pick<Evidence, "clean" | "minimum" | "bad">): string {
+export function explainRefusal(err: unknown, e?: Pick<Evidence, "clean" | "minimum" | "bad" | "wrong">): string {
   if (err instanceof Refusal && err.message === "not_eligible" && err.blockers.length) {
@@ -97,4 +97,4 @@ export function trackRecordParts(e: Evidence): { text: string; title: string }[]
   const parts = [
-    { text: cleanCount(e), title: "Agreed decisions: shadow decisions a maintainer merged unchanged, toward the minimum needed to promote." },
-    { text: plural(e.bad, "wrong call", "wrong calls"), title: "Merges of this policy that were reverted, followed up or regressed. One blocks promotion until a maintainer explains it." },
+    { text: cleanCount(e), title: "Agreed decisions: shadow decisions a maintainer merged, or approved, unchanged since the last wrong call, toward the minimum needed to promote." },
+    { text: plural(e.bad, "wrong call", "wrong calls"), title: "Merges reverted, regressed or followed up, and requests for changes on a commit the policy would have merged. The count of agreed decisions restarts after each." },
   ];
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -31,4 +31,5 @@ export interface Reviewer { model: string; mergedUnchanged: number; changed: num
 export interface GenerationCount { generation?: number; before?: boolean; mergedUnchanged: number; changed: number }
+export interface WrongCall { pullRequest: number; kind: string; at: string }
 export interface Evidence {
-  shadow: { mergedUnchanged: number; changed: number; reverted: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[]; unknownVersion?: number };
+  shadow: { mergedUnchanged: number; changed: number; reverted: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[]; unknownVersion?: number; closed?: number };
   clean: number; bad: number; immature: number; pending: number;
@@ -37,2 +38,4 @@ export interface Evidence {
   pace?: number; etaWeeks?: number;
+  // The last wrong call: clean counts the agreed decisions merged since.
+  wrong?: WrongCall;
   // The live merges: all of them, those whose monitor window closed (conclusive), and the wrong calls.
```

Run: `cd web && npm run build`

- [ ] **Step 5: Update the pages**

```diff
--- a/website/content/docs/operate/merge-policies.md
+++ b/website/content/docs/operate/merge-policies.md
@@ -102 +102 @@ from GitHub:
-| No wrong call and a passed rollback drill, checked again at merge | A wrong call after the request still stops it |
+| No wrong call has restarted the count, and a passed rollback drill, checked again at merge | A wrong call after the request still stops it |
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -135 +135,2 @@ status field only, but an older CRD drops what the factory writes there.
-  maintainer's request for changes on that commit, restarts the count. Counts move on the first read
+  maintainer's request for changes on that commit, restarts the count, and the `bad_outcome` blocker is
+  gone: `below_minimum` names the wrong call. Counts move on the first read
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -869,2 +869,2 @@ its own file. The factory re-reads the GitOps file and changes only its `mode: s
-`mode: live`; the pull request body carries the agreed, wrong-call and drill counts and the
-supporting pull requests. `Factory.spec.gitops` names the repository, path and base branch. A
+`mode: live`; the pull request body carries the agreed count, the wrong call it restarted from, the
+drill and the pull requests counted. `Factory.spec.gitops` names the repository, path and base branch. A
@@ -902 +902 @@ with the factory's status:
-| `not_eligible` | A blocker holds: fewer agreed decisions than the minimum, a wrong call, or no rollback drill; the refusal lists each | The blocker's next step, as `maku policy explain` prints it |
+| `not_eligible` | A blocker holds: fewer agreed decisions than the minimum since the last wrong call, or no rollback drill; the refusal lists each | The blocker's next step, as `maku policy explain` prints it |
@@ -1036 +1036 @@ Other policy vocabularies:
-| Promotion blockers | `below_minimum`, `bad_outcome`, `no_drill` |
+| Promotion blockers | `below_minimum`, `no_drill`; `bad_outcome` only as the reason of a `vetoed` promotion |
```

- [ ] **Step 6: Run the packages**

Run: `go test ./internal/factory/meaning ./internal/factory/promote ./internal/humanapi ./internal/app -count=1`, then `cd web && npx tsc --noEmit && npx vitest run`
Expected: `ok` four times, and no failed test.

- [ ] **Step 7: Commit**

```bash
git add internal web website
git commit -m "feat(maku): name the wrong call that restarted a policy's count"
```

### Task 7: The public record counts the same words (EP12, EP13)

**Files:**
- Modify: `scripts/public-record.py`, `website/data/record-sources.json`, `website/layouts/_shortcodes/record.html`
- Test: `scripts/public-record_test.sh`
- Docs: `website/content/docs/concepts/record.md`
- Generated: `website/data/record.json`

**Interfaces:**
- Consumes: `internal/factory/evidence/testdata/examples.json` (Task 4).
- Produces: `"maintainers"` in `record-sources.json`, required; `"wrong"` in each policy row of `record.json`. An earlier month has no `wrong`, and the page shows it as not measured.

- [ ] **Step 1: Run every shared example in the script's test**

```diff
--- a/scripts/public-record_test.sh
+++ b/scripts/public-record_test.sh
@@ -4,3 +4,4 @@
 # only the factory App's comments are read, a drill is never an earned merge, an unpriced task stays
-# unpriced, a private repository stops it, and a second run in the same month replaces the entry.
+# unpriced, a private repository stops it, and a second run in the same month replaces the entry. It
+# counts every example of internal/factory/evidence/testdata as the factory does.
 set -euo pipefail
@@ -11,3 +12,3 @@ expect() { [ "$1" = "$2" ] || { echo "FAIL: $3: got $1, want $2" >&2; exit 1; };
 cat > "$tmp/sources.json" <<'JSON'
-{"agents": "agents[bot]", "factory": "factory[bot]", "since": "2026-10-01", "repositories": ["o/r"]}
+{"agents": "agents[bot]", "factory": "factory[bot]", "maintainers": ["maintainer"], "since": "2026-10-01", "repositories": ["o/r"]}
 JSON
@@ -17,2 +18,3 @@ pr() {
   jq -n --argjson n "$n" --arg u "$user" --arg m "$merged" --arg h "$head" '{number: $n, user: {login: $u}, state: "closed",
+    title: (if ($ARGS.positional | any(startswith("factory/revert-of"))) then "Revert" else "x" end), body: null,
     created_at: "2026-10-05T00:00:00Z", merged_at: (if $m == "" then null else $m end), head: {sha: $h},
@@ -51,4 +53,5 @@ case "\$3" in
   repos/o/r) echo '{"private": '"\${PRIVATE:-false}"'}' ;;
-  repos/o/r/pulls*) cat "$tmp/pulls.json" ;;
   repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
+  repos/o/r/pulls/*/reviews*) n=\${3#repos/o/r/pulls/}; jq --argjson n "\${n%%/*}" '.[\$n | tostring] // []' "$tmp/reviews.json" ;;
+  repos/o/r/pulls*) cat "$tmp/pulls.json" ;;
   *) echo "unexpected call: \$*" >&2; exit 1 ;;
@@ -57,2 +60,3 @@ EOF2
 chmod +x "$tmp/gh"
+echo '{}' > "$tmp/reviews.json"
 collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources "$tmp/sources.json" --out "$tmp/out.json" 2>"$tmp/log"; }
@@ -63,3 +67,3 @@ expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":5,"closed":
 expect "$(get '.months[0].policies[0]')" \
-  '{"repository":"o/r","policy":"docs","agreed":1,"changed":1,"unattended":1,"drills":1,"reverted":0}' "one type of change"
+  '{"repository":"o/r","policy":"docs","agreed":1,"changed":1,"wrong":0,"unattended":1,"drills":1,"reverted":0}' "one type of change"
 expect "$(get '.months[0].cost')" \
@@ -77,2 +81,22 @@ expect "$(get '.months[0].cost | [.median_finished_usd, .spent_usd, .unfinished_
 
+# The shared examples, in GitHub's REST shapes: the same pull requests give the same counts in Go.
+examples=internal/factory/evidence/testdata/examples.json
+for i in $(jq 'keys[]' "$examples"); do
+  jq --argjson i "$i" '.[$i] | {merger: "merger[bot]", someone: "someone", maintainer: "maintainer"} as $who |
+    (.pulls | map({number, user: {login: "agents[bot]"}, state: "closed", title: "x", body: "", created_at: "2026-10-05T00:00:00Z",
+      merged_at: .merged, head: {sha: .head}, labels: ((.labels // []) | map({name: .}))})) +
+    ((.reverts // []) | map({number, user: {login: $who.maintainer}, state: (if .state == "OPEN" then "open" else "closed" end),
+      title: "Revert \"x\"", body: "Reverts o/r#\(.of)", created_at: "2026-10-05T00:00:00Z", merged_at: .merged, head: {sha: "r"},
+      labels: (if .drill then [{name: "factory/drill"}] else [] end)}))' "$examples" > "$tmp/pulls.json"
+  jq --argjson i "$i" '[.[$i].pulls[] | .number as $n | .records | group_by(.at)[] | {issue_url: "https://api.github.com/repos/o/r/issues/\($n)",
+    user: {login: (.[0].by // "factory[bot]")}, created_at: .[0].at,
+    body: (map("<!-- agent-factory-decision head=\(.head) class=\(.policy // "docs") decision=\(.decision) files=1/0 -->") | join("\n\n"))}]
+    | to_entries | map(.value + {id: .key})' "$examples" > "$tmp/comments.json"
+  jq --argjson i "$i" '[.[$i].pulls[] | {key: (.number | tostring), value: ((.requests // []) | map({user: {login: .by},
+    state: "CHANGES_REQUESTED", commit_id: .head, submitted_at: .at}))}] | from_entries' "$examples" > "$tmp/reviews.json"
+  collect 2026-11-03
+  expect "$(get '.months[0].policies | map(select(.policy == "docs")) | .[0] // {} | [.agreed // 0, .changed // 0, .wrong // 0]')" \
+    "$(jq -c --argjson i "$i" '.[$i].want | [.agreed // 0, .changed // 0, .wrong // 0]' "$examples")" "$(jq -r --argjson i "$i" '.[$i].name' "$examples")"
+done
+
 if PRIVATE=true collect 2026-11-04; then echo "FAIL: a private repository was read" >&2; exit 1; fi
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash scripts/public-record_test.sh`
Expected, the first example that fails: `FAIL: one type of change: got {…"changed":1,"unattended":1…}, want {…"changed":1,"wrong":0,…}`

- [ ] **Step 3: Read the reviews and the approvals**

```diff
--- a/scripts/public-record.py
+++ b/scripts/public-record.py
@@ -6,4 +6,6 @@
 
-Reads each public repository's pull requests and the factory's own comments through `gh api`, and
-writes one entry per month: the newest replaces the entry of the same month, older ones stay. A
+Reads each public repository's pull requests, their reviews and the factory's own comments through
+`gh api`, and counts agreed decisions and wrong calls by the factory's words: a new rule starts with an
+example in internal/factory/evidence/testdata/examples.json, which both tests read. It cannot see
+policy versions, so its counts are about people, not about promotion. It writes one entry per month: the newest replaces the entry of the same month, older ones stay. A
 figure that cannot be read is null, which the page prints as "not measured", never 0.
@@ -25,3 +27,4 @@ SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
 UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
-RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
+RECORD = re.compile(r"agent-factory-decision head=(\S+) class=(\S+) decision=([a-z_]+:[a-z_]+)")
+WOULD_MERGE, APPROVED = "shadow:shadow_would_arm", "arm:maintainer_approved"
 REVERT_OF = "factory/revert-of:#"
@@ -48,3 +51,23 @@ def labels(pr):
 
-def read(repo, since):
+def judged(comments, src):
+    """The factory's decision records per pull request, oldest first: (head, policy, decision). An
+    approval's is no policy's."""
+    out = {}
+    for c in sorted(comments, key=lambda c: (c["created_at"], c["id"])):
+        if c["user"] and c["user"]["login"] == src["factory"]:
+            found = [r for r in RECORD.findall(c["body"]) if r[2] != APPROVED]
+            out.setdefault(int(c["issue_url"].rsplit("/", 1)[1]), []).extend(found)
+    return out
+
+
+def reverted_by(pr, repo):
+    """The pull requests pr reverts, by GitHub's revert body or the merger's label."""
+    if not pr["title"].startswith("Revert"):
+        return []
+    return [int(n) for n in re.findall(rf"Reverts {re.escape(repo)}#(\d+)", pr["body"] or "")] + \
+        [int(name[len(REVERT_OF):]) for name in labels(pr) if name.startswith(REVERT_OF)]
+
+
+def read(repo, src):
+    since = src["since"]
     if gh(f"repos/{repo}")[0]["private"]:
@@ -54,6 +77,11 @@ def read(repo, since):
         comments = pool.submit(gh, f"repos/{repo}/issues/comments?since={since}T00:00:00Z&per_page=100")
-        return [p for p in pulls.result() if p["created_at"][:10] >= since], comments.result()
+        pulls, comments = [p for p in pulls.result() if p["created_at"][:10] >= since], comments.result()
+        numbers = {p["number"] for p in pulls}
+        shadow = [n for n, records in judged(comments, src).items()
+                  if n in numbers and any(decision == WOULD_MERGE for _, _, decision in records)]
+        reviews = pool.map(lambda n: gh(f"repos/{repo}/pulls/{n}/reviews?per_page=100"), shadow)
+        return pulls, comments, dict(zip(shadow, reviews))
 
 
-def summarise(repo, pulls, comments, src):
+def summarise(repo, pulls, comments, reviews, src):
     own = [c for c in comments if c["user"] and c["user"]["login"] == src["factory"]]
@@ -65,7 +93,4 @@ def summarise(repo, pulls, comments, src):
     drills = {n for n, p in prs.items() if "factory/drill" in labels(p)}
-    reverts = {}  # reverted pull request -> True when a drill reverted it
-    for p in pulls:
-        for name in labels(p):
-            if name.startswith(REVERT_OF) and (p["merged_at"] or p["state"] == "open"):
-                reverts[int(name[len(REVERT_OF):])] = p["number"] in drills
+    drilled = {n for d in drills if prs[d]["merged_at"] or prs[d]["state"] == "open" for n in reverted_by(prs[d], repo)}
+    reverted = {n for p in pulls if p["merged_at"] and p["number"] not in drills for n in reverted_by(p, repo)}
     policies = {}
@@ -73,11 +98,14 @@ def summarise(repo, pulls, comments, src):
     def row(policy):
-        return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
+        return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0, "wrong": 0,
                                             "unattended": 0, "drills": 0, "reverted": 0})
+    records = judged(comments, src)
     for n, p in prs.items():
-        if not p["merged_at"]:
-            continue
+        newest = {policy: (head, decision) for head, policy, decision in records.get(n, [])}
+        asked = {rv["commit_id"] for rv in reviews.get(n, [])
+                 if rv["state"] == "CHANGES_REQUESTED" and rv["user"] and rv["user"]["login"] in src["maintainers"]}
+        wrong = {policy for head, policy, decision in records.get(n, []) if decision == WOULD_MERGE and head in asked}
         auto = [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]
-        for policy in auto:
+        for policy in auto if p["merged_at"] else []:
             r = row(policy)
-            if n in drills or reverts.get(n) is True:
+            if n in drills or n in drilled:
                 r["drills"] += 1
@@ -85,9 +113,14 @@ def summarise(repo, pulls, comments, src):
                 r["unattended"] += 1
-                r["reverted"] += n in reverts
-        newest = {}
-        for body in by_number.get(n, []):
-            newest.update({policy: head for head, policy in RECORD.findall(body)})
-        for policy, head in newest.items():
-            if policy not in auto:
-                row(policy)["agreed" if p["head"]["sha"] == head else "changed"] += 1
+                r["reverted"] += n in reverted
+        for policy, (head, decision) in newest.items():
+            if not p["merged_at"] or auto or decision != WOULD_MERGE:
+                continue  # not merged, merged by no person, or not what the policy last said
+            if p["head"]["sha"] != head:
+                row(policy)["changed"] += 1
+            elif n in reverted:
+                wrong.add(policy)
+            else:
+                row(policy)["agreed"] += 1
+        for policy in wrong:
+            row(policy)["wrong"] += 1
     ends = []
@@ -130,3 +163,3 @@ def main():
     with concurrent.futures.ThreadPoolExecutor(4) as pool:
-        data = list(pool.map(lambda r: read(r, src["since"]), src["repositories"]))
+        data = list(pool.map(lambda r: read(r, src), src["repositories"]))
     parts = [summarise(r, *d, src) for r, d in zip(src["repositories"], data)]
--- a/website/data/record-sources.json
+++ b/website/data/record-sources.json
@@ -3,2 +3,3 @@
   "factory": "ogenki-agent-factory[bot]",
+  "maintainers": ["Smana"],
   "since": "2026-09-26",
```

- [ ] **Step 4: Show the wrong calls**

```diff
--- a/website/layouts/_shortcodes/record.html
+++ b/website/layouts/_shortcodes/record.html
@@ -10 +10 @@ A null figure prints as "not measured", never as 0. */ -}}
-<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">Drills</th></tr></thead>
+<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">In shadow: wrong calls</th><th scope="col">Drills</th></tr></thead>
@@ -13 +13 @@ A null figure prints as "not measured", never as 0. */ -}}
-<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ .drills }}</td></tr>
+<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ if isset . "wrong" }}{{ .wrong }}{{ else }}not measured{{ end }}</td><td>{{ .drills }}</td></tr>
--- a/website/content/docs/concepts/record.md
+++ b/website/content/docs/concepts/record.md
@@ -15 +15 @@ Maku's claim is that agents earn the right to merge, one type of change at a tim
-A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means the person merged that exact commit. "Changed first" means they did not. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
+A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means the person merged that exact commit, or approved it and Maku merged it. "Changed first" means another commit was merged. A "wrong call" is a merge as judged that was reverted later, or a commit a maintainer asked to change. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
@@ -20,0 +21,2 @@ A **drill** is a merge made to prove that the revert works. It never counts as e
+These counts are about people. The count that decides a promotion is stricter: it starts again after each wrong call, and leaves out decisions made before the policy was loosened, or under a version Maku no longer keeps ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})).
+
@@ -32,0 +35,2 @@ The factory writes the price on the issue when a task ends. Early tasks were clo
+**23 December 2026.** The counting rule changed, for past pull requests too. Wrong calls in shadow are now counted: there are none so far. Only the last thing Maku wrote about a pull request counts, which moved one minor dependency update out of "changed first" (3 to 2).
+
```

- [ ] **Step 5: Compute the record again, on the day this merges**

Run: `scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json`
It only reads GitHub, through `gh`, in about half a minute. Compare with `git diff website/data/record.json`, then correct the date and the figures of the dated line in `record.md`: they are those of 23 December.

- [ ] **Step 6: Run the test and commit**

Run: `bash scripts/public-record_test.sh && hack/docs.sh`
Expected: `==> public-record_test: ok`

```bash
git add scripts website
git commit -m "feat(record): count wrong calls, by examples the factory shares"
```

### Task 8: The tally script goes (EP12)

`maku policy explain owner/name <policy>` answers what it did. Specs and plans keep their mentions: they are history.

**Files:**
- Modify: `charts/agent-factory/files/rules/factory.yaml`, `taskfile.yaml`
- Delete: `scripts/clopper-pearson.py`, `scripts/shadow-merge-tally.sh`, `scripts/shadow-merge-tally_test.sh`, `scripts/testdata/tally/gh-stub.sh`, `scripts/testdata/tally/prs-adopted.json`, `scripts/testdata/tally/prs-decisions.json`, `scripts/testdata/tally/prs-drill.json`, `scripts/testdata/tally/prs-followup.json`, `scripts/testdata/tally/prs-regcomment.json`, `scripts/testdata/tally/prs-regression.json`, `scripts/testdata/tally/prs-two-policies.json`, `scripts/testdata/tally/prs.json`, `scripts/testdata/tally/reverts-drill.json`
- Test: `internal/factory/forge/records_test.go`
- Docs: `AGENTS.md`, `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/components.md`
- Generated: `charts/agent-factory/tests/golden/production-cnref-like.yaml`

- [ ] **Step 1: Delete the script, its test and what only they used**

```bash
git rm -r scripts/shadow-merge-tally.sh scripts/shadow-merge-tally_test.sh scripts/clopper-pearson.py scripts/testdata/tally
```

- [ ] **Step 2: Name the command instead**

```diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -27,3 +27,3 @@ task check      # exit 0, or it is not done
 | `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand outside the historical docs |
-| `scripts` | `scripts/*_test.sh` | an operator script, such as `shadow-merge-tally.sh`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
+| `scripts` | `scripts/*_test.sh` | an operator script, such as `public-record.py`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
 | `ui:test` | `npm ci`, `tsc --noEmit`, `vitest run` in `web/` | a type error or a failing UI test |
@@ -232,3 +232,3 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Gate | `internal/skills` | the Agent Skills rules shared by the factory and the broker: the `maku-roles` marker, the limits, the pin; Kubernetes-free |
-| Gate | `internal/factory/decision` | the per-decision record: the values each declared row read, so the tally can replay a cap |
+| Gate | `internal/factory/decision` | the per-decision record: the values each declared row read, so a cap can be replayed |
 | Gate | `internal/factory/fluxwatch` | Flux's objects for the post-merge monitor (MC7): uncached, read-only, `unstructured` |
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -82,3 +82,2 @@ tasks:
     cmds:
-      - bash scripts/shadow-merge-tally_test.sh
       - bash scripts/public-record_test.sh
--- a/charts/agent-factory/files/rules/factory.yaml
+++ b/charts/agent-factory/files/rules/factory.yaml
@@ -44,3 +44,3 @@ rules:
       summary: "{{ $labels.class }} on {{ $labels.repository }} has been paused for 7 days"
-      description: "The breaker holds the class. Three clean mature merges lift it (recoverAfter); factory/drill lifts it only if added before factory/revert. Read the window: scripts/shadow-merge-tally.sh --repo {{ $labels.repository }} --class {{ $labels.class }} --outcomes --since <date> in Smana/maku. The gauge keeps its last value, so a class with no monitor can stay at 1 after it recovered, and a shadow or unarmed class's pause is inert: check the class's mode and recent PRs before acting."
+      description: "The breaker holds the class. Three clean mature merges lift it (recoverAfter); factory/drill lifts it only if added before factory/revert. Read the window: maku policy explain {{ $labels.repository }} {{ $labels.class }}. The gauge keeps its last value, so a class with no monitor can stay at 1 after it recovered, and a shadow or unarmed class's pause is inert: check the class's mode and recent PRs before acting."
       runbook_url: "__DOCS__/operations/failures.md#factory-alerts"
--- a/internal/factory/forge/records_test.go
+++ b/internal/factory/forge/records_test.go
@@ -13,3 +13,3 @@ import (
 
-// The records come back in the shape the tally reads from gh: a Bot's login with [bot], the
+// The records come back in the shape gh prints them: a Bot's login with [bot], the
 // newest comments, the labels, across pages.
```

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -298,3 +298,2 @@ A shadow decision's comment carries the head it judged and what a live class wou
-`scripts/shadow-merge-tally.sh --class docs-links` counts the pull requests a maintainer then
-merged at that head: the gate's evidence that the class would have merged nothing a human would
-not. Comments from before the head was recorded never count.
+`maku policy explain owner/name docs-links` prints how many a maintainer then merged, or approved, at
+that head: the evidence that the class would have merged nothing a person would not.
@@ -304 +303 @@ escalate, and an adopted task's `ci_red` or `ci_cancelled`) also appends one hid
-comment, with the values each row read, so a tally can replay a cap later. That comment is posted on the
+comment, with the values each row read. That comment is posted on the
@@ -306 +305 @@ pull request, a hand-off's included (`no_policy_matched` with its `considered=`)
-and the evidence tally read it. An agent task's `ci_red`
+and the promotion evidence read it. An agent task's `ci_red`
@@ -315 +314 @@ or `ci_cancelled` starts a fix run or a re-run instead, and posts no record:
-| `class=` | The policy the decision was made under: the one the diff matched, `-` when none did, the task's class for a task with findings or an adopted pull request. The tally filters by it under `--class`; each shadow policy that held has a line of its own |
+| `class=` | The policy the decision was made under: the one the diff matched, `-` when none did, the task's class for a task with findings or an adopted pull request. The evidence is counted by it; each shadow policy that held has a line of its own |
@@ -332,2 +331,2 @@ record is **its own `agent-factory-decision` line, beside the event marker, not
-which leaves the would-arm marker and the
-tally's regex for it unchanged. The same facts go to the log as `merge decision` with `rows=`.
+which leaves the would-arm marker
+unchanged. The same facts go to the log as `merge decision` with `rows=`.
@@ -662,6 +661,2 @@ a maintainer and never stale-closes Renovate's pull request, which would fight R
-**The tally.** `scripts/shadow-merge-tally.sh --class deps-patch --author app/renovate` counts, as
-for any class, the pull requests merged at the head a would-arm comment judged
-(`merged_unchanged`) against those merged after a push (`changed`). `--author` is who opened the
-pull requests and defaults to `app/ogenki-agents`. For an adopted class `merged_unchanged` is
-Renovate's own automerge of the judged head, not a maintainer's judgement, so what the tally shows
-is how often the gate agreed with Renovate; the evidence for going live is `--outcomes`.
+**Its evidence.** Only a maintainer's merge or approval of the judged head is an agreed decision.
+Renovate's own automerge of that head is nobody's judgement and does not count.
@@ -677 +672 @@ or `arm` for the head that was merged. Renovate's automerge of a pull request th
-never decided, is not labelled `factory/merged:<class>` and feeds neither the breaker nor the tally. Nothing
+never decided, is not labelled `factory/merged:<class>` and feeds neither the breaker nor the evidence. Nothing
@@ -865,4 +860,5 @@ file's commits.
-Widen a class one step only when the evidence allows it. `scripts/shadow-merge-tally.sh --class
-<class> --outcomes --since <date> --window <followUpWindow>` (whole hours, like `168h`) lists the class's merged pull requests
-and their outcomes (reverted, follow-up fix, regression), leaves out the immature (merged less than
-the window ago) and the inconclusive, and prints the Clopper-Pearson 95% upper bound on the rest:
+Widen a class one step only when the evidence allows it. The class's page under **Policies**, and
+`maku policy explain owner/name <policy>`, show what became of its merges: how many are past their
+`followUpWindow` with a verdict, how many of those were reverted, regressed or needed a follow-up, and
+the 95% upper bound on that rate. Widen when the bound is under 10%: with no bad merge that takes 29
+merges, with one 46, with two 61. A drill counts as none of them.
@@ -870,45 +866,3 @@ the window ago) and the inconclusive, and prints the Clopper-Pearson 95% upper b
-```
-merges=31 mature=30 conclusive=29 inconclusive=1 bad=0 reverted=0 follow_up=0 regression=0 bound=0.098… budget=0.10 widen=yes
-[… 42 lines removed …]
-ones, one needs 46, two need 61.
+To try another cap first, [`maku policy backtest`]({{< relref "/docs/reference/merge-policies.md" >}})
+decides past pull requests again under an edited policy. The page also splits agreed decisions by
+reviewer model, so a change of a class's reviewer shows.
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -137 +137,2 @@ status field only, but an older CRD drops what the factory writes there.
-  after the upgrade ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})).
+  after the upgrade. `scripts/shadow-merge-tally.sh` is removed: read
+  `maku policy explain owner/name <policy>` ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})).
@@ -1063 +1064 @@ strictest `live` one that holds ([selection]({{< relref "/docs/reference/merge-p
-| Shadow evidence | one record, the class's | one record line per shadow policy that holds, beside the decision's | `scripts/shadow-merge-tally.sh` reads each class's own line |
+| Shadow evidence | one record, the class's | one record line per shadow policy that holds, beside the decision's | `maku policy explain owner/name <policy>` counts each policy's own |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -211 +211 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
-| Gate | `internal/factory/decision` | the per-decision record: the values each declared row read, so the tally can replay a cap |
+| Gate | `internal/factory/decision` | the per-decision record: the values each declared row read, so a cap can be replayed |
````

Run: `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`

- [ ] **Step 3: Check that nothing names it**

Run: `git grep -n 'shadow-merge-tally\|clopper-pearson' -- ':!docs/superpowers' ':!CHANGELOG.md'`
Expected: one line, the upgrade note that says it is removed.

Run: `bash charts/agent-factory/tests/render.sh && hack/docs.sh && hack/names.sh`
Expected: `agent-factory chart render checks passed`, and exit 0.

- [ ] **Step 4: Commit**

```bash
git add -A AGENTS.md charts internal scripts taskfile.yaml website
git commit -m "chore(scripts): remove shadow-merge-tally.sh"
```

---

# Pull request 4: promotion and breaker

Branch `fix/promotion-and-breaker`, title `fix(factory): open a new promotion after a closed one, and count GitHub's own reverts`.

**To merge it before pull request 3,** which its behaviour allows, take Tasks 9 and 11 as they are (rebuild the bundle), and in Task 10 replace the `evidence.go` and `records.go` hunks with these. In its tests, drop the `evidence_test.go` hunk and keep only the `Number` check of `records_test.go`: the rest belongs to Task 4. The suites of `reconciler`, `evidence`, `forge`, `promote`, `codify` and `app` passed on `9fe288c3` that way.

```diff
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
 type Revert struct {
+	Number int     `json:"number"`
 	Body   string  `json:"body"`
@@ before reverted
+// Reverted are the pull requests of repo a merged revert took back, drills aside: the breaker reads
+// GitHub's own reverts by the evidence's rule.
+func Reverted(reverts []Revert, repo string) map[int]bool {
+	merged := slices.DeleteFunc(slices.Clone(reverts), func(r Revert) bool { return r.State != "MERGED" })
+	return reverted(merged, repo, false)
+}
+
--- a/internal/factory/forge/records.go
+++ b/internal/factory/forge/records.go
-		out = append(out, evidence.Revert{Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)})
+		out = append(out, evidence.Revert{Number: n.PullRequest.Number, Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)})
```

### Task 9: A closed promotion is over (EP9)

**Files:**
- Modify: `internal/app/factory.go`, `internal/app/factory_repos.go`, `internal/factory/promote/promote.go`
- Test: `internal/factory/promote/promote_test.go`
- Docs: `website/content/docs/concepts/security.md`, `website/content/docs/reference/merge-policies.md`

**Interfaces:**
- Produces: `type promote.PolicyGit interface { Git; ResolveRef(ctx, ref string) (string, error); CreateBranchAt(ctx, branch, sha string) error; OpenPullRequests(ctx) ([]forge.PRSummary, error) }`, which `forge.GitHub` already satisfies. `Service.Git` returns it. `codify` keeps the smaller `Git`.
- The branch of a central promotion is `factory/promote-<owner>-<repository>-<policy>-<base sha7>`.

- [ ] **Step 1: Write the failing tests**

```diff
--- a/internal/factory/promote/promote_test.go
+++ b/internal/factory/promote/promote_test.go
@@ -8,2 +8,3 @@ import (
 	"errors"
+	"os/exec"
 	"slices"
@@ -21,5 +22,7 @@ type fakeGit struct {
 	raw, blob     string
+	onBranch      string // the manifest a promotion branch left behind holds; none exists when empty
+	branches      []string
 	updated       []byte
 	updateBlob    string
-	open          int
+	open          []forge.PRSummary
 	pr            forge.PR
@@ -35,7 +38,20 @@ type fakeGit struct {
 
-func (f *fakeGit) BranchFile(_ context.Context, _, _ string) (string, string, bool, error) {
+// baseCommit is the GitOps branch's head in every case.
+const baseCommit = "0123456789abcdef0123456789abcdef01234567"
+
+func (f *fakeGit) ResolveRef(context.Context, string) (string, error) { return baseCommit, nil }
+func (f *fakeGit) BranchFile(_ context.Context, _, ref string) (string, string, bool, error) {
 	f.fileCallCount++
+	if ref != baseCommit {
+		return f.onBranch, "blob-branch", true, nil
+	}
 	return f.raw, f.blob, true, nil
 }
-func (f *fakeGit) CreateBranch(_ context.Context, _, _ string) error { return nil }
+func (f *fakeGit) CreateBranchAt(_ context.Context, branch, sha string) error {
+	if f.onBranch != "" {
+		return forge.ErrBranchExists
+	}
+	f.branches = append(f.branches, branch+"@"+sha)
+	return nil
+}
 func (f *fakeGit) UpdateFile(_ context.Context, _, _, _ string, content []byte, blob string) error {
@@ -48,3 +64,5 @@ func (f *fakeGit) CreatePR(_ context.Context, base, head, title, body string, dr
 }
-func (f *fakeGit) PullRequestForBranch(_ context.Context, _ string) (int, error) { return f.open, nil }
+func (f *fakeGit) CreateBranch(context.Context, string, string) error          { return nil }
+func (f *fakeGit) PullRequestForBranch(context.Context, string) (int, error)   { return 0, nil }
+func (f *fakeGit) OpenPullRequests(context.Context) ([]forge.PRSummary, error) { return f.open, nil }
 func (f *fakeGit) PullRequest(_ context.Context, _ int) (forge.PR, error) {
@@ -87,3 +105,3 @@ func promotionRig(mode string) (*Service, *fakeGit) {
 	git := &fakeGit{raw: manifest, blob: "blob1"}
-	return &Service{Cfg: config.NewLive(cfg), Git: func(string) (Git, bool) { return git, true },
+	return &Service{Cfg: config.NewLive(cfg), Git: func(string) (PolicyGit, bool) { return git, true },
 		Merger: func(string) (Reverter, bool) { return git, true }, Reports: reportFunc(func(context.Context, string) (evidence.Report, error) {
@@ -103,3 +121,4 @@ func TestOpenPromotesOneLineWithItsEvidence(t *testing.T) {
 	}
-	if got.PullRequest != 91 || got.Branch != "factory/promote-Smana-ai-native-ref-docs" || git.updateBlob != "blob1" {
+	if got.PullRequest != 91 || got.Branch != "factory/promote-Smana-ai-native-ref-docs-0123456" ||
+		!slices.Equal(git.branches, []string{got.Branch + "@" + baseCommit}) || git.updateBlob != "blob1" {
 		t.Fatalf("%+v %+v", got, git)
@@ -128,8 +147,34 @@ func TestOpenPromotesOneLineWithItsEvidence(t *testing.T) {
 
-func TestOpenReturnsAnExistingPromotionWithoutUpdating(t *testing.T) {
-	s, git := promotionRig("shadow")
-	git.open = 91
-	got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
-	if err != nil || got.PullRequest != 91 || git.updated != nil || git.createTitle != "" {
-		t.Fatalf("%+v %+v %v", got, git, err)
+// Only an open pull request is answered again: one a maintainer closed is over, and the next request
+// opens another, on the branch it left behind when the base has not moved since.
+func TestOpenReusesAnOpenPromotionOnly(t *testing.T) {
+	live := strings.Replace(manifest, "mode: shadow", "mode: live", 1)
+	const branch = "factory/promote-Smana-ai-native-ref-docs"
+	for _, tc := range []struct {
+		name     string
+		open     forge.PRSummary
+		onBranch string
+		opens    bool
+		blob     string // the blob the write replaced; none is written when empty
+	}{
+		{name: "open on this base", open: forge.PRSummary{Number: 91, HeadRef: branch + "-0123456", BaseRef: "main"}},
+		{name: "open on an older base", open: forge.PRSummary{Number: 91, HeadRef: branch + "-fedcba9", BaseRef: "main"}},
+		{name: "opened before branches carried the base", open: forge.PRSummary{Number: 91, HeadRef: branch, BaseRef: "main"}},
+		{name: "another policy's is open", open: forge.PRSummary{Number: 7, HeadRef: branch + "-links-0123456", BaseRef: "main"}, opens: true, blob: "blob1"},
+		{name: "open into another branch", open: forge.PRSummary{Number: 7, HeadRef: branch + "-0123456", BaseRef: "release"}, opens: true, blob: "blob1"},
+		{name: "a fork's is open", open: forge.PRSummary{Number: 7, HeadRef: branch + "-0123456", BaseRef: "main", CrossRepository: true}, opens: true, blob: "blob1"},
+		{name: "closed, the branch kept", onBranch: live, opens: true},
+		{name: "closed, the branch kept without the change", onBranch: manifest, opens: true, blob: "blob-branch"},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			s, git := promotionRig("shadow")
+			git.open, git.onBranch = []forge.PRSummary{tc.open}, tc.onBranch
+			got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
+			if err != nil || got.PullRequest != 91 || (git.createTitle != "") != tc.opens || git.updateBlob != tc.blob {
+				t.Fatalf("%+v %v: opened %q, wrote over %q", got, err, git.createTitle, git.updateBlob)
+			}
+			if tc.opens && git.createHead != branch+"-0123456" {
+				t.Fatalf("opened from %q", git.createHead)
+			}
+		})
 	}
@@ -137,3 +182,4 @@ func TestOpenReturnsAnExistingPromotionWithoutUpdating(t *testing.T) {
 
-func TestOpenWithoutGitOpsPrintsTheCommand(t *testing.T) {
+// The command is pasted in a shell, and the body holds backticks and a person's words.
+func TestOpenWithoutGitOpsPrintsAShellSafeCommand(t *testing.T) {
 	s, _ := promotionRig("shadow")
@@ -141,4 +187,14 @@ func TestOpenWithoutGitOpsPrintsTheCommand(t *testing.T) {
 	got, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0)
-	if err != nil || !strings.Contains(got.Command, "gh pr create") || !strings.Contains(got.Command, "20 agreed decisions") {
-		t.Fatalf("%+v %v", got, err)
+	if err != nil {
+		t.Fatal(err)
+	}
+	// gh is a function that prints its arguments: nothing leaves this machine.
+	out, err := exec.CommandContext(t.Context(), "bash", "-c", "gh() { printf '%s\\n' \"$@\"; }; "+got.Command).CombinedOutput()
+	if err != nil {
+		t.Fatalf("%v: %s", err, out)
+	}
+	for _, want := range []string{"pr\ncreate\n", "\nfactory/promote-Smana-ai-native-ref-docs\n", "`mode: shadow`", "20 agreed decisions"} {
+		if !strings.Contains(string(out), want) {
+			t.Errorf("pasted in bash, the command loses %q:\n%s", want, out)
+		}
 	}
@@ -182,3 +238,3 @@ func TestDrillOfAMaintainersMergeRevertsThroughTheMerger(t *testing.T) {
 	merger := &fakeGit{}
-	s.Git = func(string) (Git, bool) { return app, true }
+	s.Git = func(string) (PolicyGit, bool) { return app, true }
 	s.Merger = func(string) (Reverter, bool) { return merger, true }
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/promote -run TestOpen -count=1`
Expected:

```text
promote/promote_test.go:106:63: undefined: PolicyGit
promote/promote_test.go:239:24: undefined: PolicyGit
```

- [ ] **Step 3: Look for an open pull request, and quote the command**

```diff
--- a/internal/factory/promote/promote.go
+++ b/internal/factory/promote/promote.go
@@ -12,2 +12,3 @@ import (
 	"fmt"
+	"regexp"
 	"strings"
@@ -39,2 +40,11 @@ type Git interface {
 
+// PolicyGit is the GitOps repository's connection: a central promotion is cut at one commit and
+// looks for the policy's open pull request, never a closed one.
+type PolicyGit interface {
+	Git
+	ResolveRef(ctx context.Context, ref string) (string, error)
+	CreateBranchAt(ctx context.Context, branch, sha string) error
+	OpenPullRequests(ctx context.Context) ([]forge.PRSummary, error)
+}
+
 // Reverter is the merger's side of a drill: it opens the revert and labels it. A revert creates a
@@ -151,3 +161,3 @@ type Service struct {
 	Reports Reports
-	Git     func(repository string) (Git, bool)
+	Git     func(repository string) (PolicyGit, bool)
 	// Merger is the repository's merger connection, which opens and labels a drill's revert.
@@ -213,4 +223,5 @@ func (s *Service) class(ctx context.Context, repository, class string) (*config.
 
-// openCentral creates the one-line promotion PR on the GitOps repository, idempotently returning an
-// existing one for its branch, or the command to open it when gitops is not configured.
+// openCentral creates the one-line promotion PR on the GitOps repository, or returns the policy's
+// open one, or the command to open it when gitops is not configured. A closed one is over: the next
+// request opens another.
 func (s *Service) openCentral(ctx context.Context, repository, class string, minimum int) (Result, error) {
@@ -227,7 +238,6 @@ func (s *Service) openCentral(ctx context.Context, repository, class string, min
 	}
-	branch := branchName(repository, class)
 	if len(cfg.GitOps) == 0 {
-		body := bodyFor(cfg, repository, class, c, rep, *c.Proposal, nil)
-		return Result{Proposal: *c.Proposal, Command: fmt.Sprintf("gh pr create --repo %s --base main --head %s --title %q --body %q",
-			repository, branch, titleFor(repository, class), body)}, nil
+		return Result{Proposal: *c.Proposal, Command: fmt.Sprintf("gh pr create --repo %s --base main --head %s --title %s --body %s",
+			shellQuote(repository), shellQuote(branchName(repository, class)), shellQuote(titleFor(repository, class)),
+			shellQuote(bodyFor(cfg, repository, class, c, rep, *c.Proposal, nil)))}, nil
 	}
@@ -248,3 +258,7 @@ func (s *Service) openCentral(ctx context.Context, repository, class string, min
 	}
-	raw, blob, found, err := git.BranchFile(ctx, target.Path, base)
+	sha, err := git.ResolveRef(ctx, base)
+	if err != nil {
+		return Result{}, fmt.Errorf("read the GitOps branch: %w", err)
+	}
+	raw, blob, found, err := git.BranchFile(ctx, target.Path, sha)
 	if err != nil {
@@ -259,11 +273,19 @@ func (s *Service) openCentral(ctx context.Context, repository, class string, min
 	}
+	branch := branchName(repository, class) + "-" + short(sha)
 	result := Result{Proposal: evidence.Proposal{Path: target.Path, File: string(updated), Line: line}, Branch: branch}
-	if n, err := git.PullRequestForBranch(ctx, branch); err != nil {
+	open, err := git.OpenPullRequests(ctx)
+	if err != nil {
 		return Result{}, err
-	} else if n > 0 {
-		pr, err := git.PullRequest(ctx, n)
-		result.PullRequest, result.PullRequestURL = n, pr.URL
-		return result, err
 	}
-	if err := git.CreateBranch(ctx, branch, base); err != nil && !errors.Is(err, forge.ErrBranchExists) {
+	for _, p := range open {
+		if p.BaseRef == base && !p.CrossRepository && promotes(p.HeadRef, repository, class) {
+			result.PullRequest, result.PullRequestURL, result.Branch = p.Number, p.URL, p.HeadRef
+			return result, nil
+		}
+	}
+	err = git.CreateBranchAt(ctx, branch, sha)
+	if errors.Is(err, forge.ErrBranchExists) { // a closed promotion's, or a call cut short: its pull request shows a person all it holds
+		raw, blob, _, err = git.BranchFile(ctx, target.Path, branch)
+	}
+	if err != nil {
 		return Result{}, err
@@ -271,4 +293,6 @@ func (s *Service) openCentral(ctx context.Context, repository, class string, min
 	message := titleFor(repository, class)
-	if err := git.UpdateFile(ctx, target.Path, branch, message, updated, blob); err != nil {
-		return Result{}, err
+	if raw != string(updated) {
+		if err := git.UpdateFile(ctx, target.Path, branch, message, updated, blob); err != nil {
+			return Result{}, err
+		}
 	}
@@ -737,2 +761,3 @@ func proposalFor(raw, repository, class string) ([]byte, int, error) {
 
+// branchName is a central promotion's branch without its base commit's sha7, which openCentral adds.
 func branchName(repository, class string) string {
@@ -741,2 +766,14 @@ func branchName(repository, class string) string {
 
+var sha7 = regexp.MustCompile(`^-[0-9a-f]{7}$`)
+
+// promotes reports whether branch is a central promotion of class, from any base commit, or from
+// before branches carried one.
+func promotes(branch, repository, class string) bool {
+	rest, ok := strings.CutPrefix(branch, branchName(repository, class))
+	return ok && (rest == "" || sha7.MatchString(rest))
+}
+
+// shellQuote is s as one word of a shell command.
+func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
+
 func titleFor(repository, class string) string {
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -894,3 +894,3 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	apiSrv.Redact = redactor
-	codifyGit := conns.writeGit
+	codifyGit := func(repo string) (promote.Git, bool) { return conns.writeGit(repo) }
 	apiSrv.Codify = &codify.Service{Git: codifyGit}
--- a/internal/app/factory_repos.go
+++ b/internal/app/factory_repos.go
@@ -235,3 +235,3 @@ func (c *repoConns) schedule(name string) (intake.ScheduleForge, intake.Schedule
 // (nil or forge.Absent).
-func (c *repoConns) writeGit(name string) (promote.Git, bool) {
+func (c *repoConns) writeGit(name string) (promote.PolicyGit, bool) {
 	rc, ok := c.get(name)
@@ -240,3 +240,3 @@ func (c *repoConns) writeGit(name string) (promote.Git, bool) {
 	}
-	if g, ok := connectedMerger[promote.Git](rc.merger); ok {
+	if g, ok := connectedMerger[promote.PolicyGit](rc.merger); ok {
 		return g, true
```

- [ ] **Step 4: Update the pages**

```diff
--- a/website/content/docs/concepts/security.md
+++ b/website/content/docs/concepts/security.md
@@ -89 +89 @@ Two GitHub Apps back the factory: the **factory App** reads and narrates (with t
-With `Factory.spec.gitops`, the factory App may open `factory/promote-<repository>-<policy>` PRs (flipping only `mode: shadow` to `mode: live` with an optimistic blob SHA) and `factory/drill` revert PRs. Both broker and factory re-verify maintainer access before writing; `promote` never enables auto-merge or merges, and audit records close only when the binding goes live or the PR closes unmerged.
+With `Factory.spec.gitops`, the factory App may open `factory/promote-<owner>-<repository>-<policy>-<base sha7>` PRs (flipping only `mode: shadow` to `mode: live` with an optimistic blob SHA) and `factory/drill` revert PRs. Both broker and factory re-verify maintainer access before writing; `promote` never enables auto-merge or merges, and audit records close only when the binding goes live or the PR closes unmerged.
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -879 +879 @@ Where the bindings live decides what **Promote to live** opens:
-| The `Repository` (central authority) | A pull request on the GitOps repository (`Factory.spec.gitops`), or the `gh pr create` command when it is unset | Flux applying the merged manifest |
+| The `Repository` (central authority) | A pull request on the GitOps repository (`Factory.spec.gitops`), `factory/promote-<owner>-<repository>-<policy>-<base sha7>`: the policy's open one when there is one, a new one after a closed one. The `gh pr create` command when `gitops` is unset | Flux applying the merged manifest |
```

- [ ] **Step 5: Run the packages and commit**

Run: `go test ./internal/factory/promote ./internal/factory/codify ./internal/app -count=1`
Expected: `ok` three times.

```bash
git add internal website
git commit -m "fix(factory): open a new promotion after a closed one"
```

### Task 10: The breaker counts GitHub's own reverts (EP10)

**Files:**
- Modify: `internal/factory/evidence/evidence.go`, `internal/factory/forge/forgetest/fake.go`, `internal/factory/forge/records.go`, `internal/factory/reconciler/ledger.go`, `internal/factory/reconciler/merge.go`, `internal/factory/reconciler/reconciler.go`
- Test: `internal/factory/evidence/evidence_test.go`, `internal/factory/forge/records_test.go`, `internal/factory/reconciler/ledger_test.go`
- Docs: `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/narration.md`

**Interfaces:**
- Consumes: `evidence.Revert.MergedAt` (Task 4), or the shorter form above.
- Produces: `func evidence.Reverted(reverts []Revert, repo string) map[int]time.Time` (it was `reverted`), `Revert.Number`, `TaskForge.RevertRecords(ctx) ([]evidence.Revert, error)`, `func (r *Reconciler) nativeReverts(ctx context.Context, rc *config.Repository) (map[int]bool, error)`, and `forgetest.Fake.SetReverts(rs ...evidence.Revert)`.

- [ ] **Step 1: Write the failing tests**

`TestATruncatedLabelHistoryHidesNoRevert` is one of the small fixes: a label whose history GitHub cuts now counts.

```diff
--- a/internal/factory/reconciler/ledger_test.go
+++ b/internal/factory/reconciler/ledger_test.go
@@ -22,2 +22,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -94,2 +95,74 @@ func TestADrillRevertDoesNotTripTheBreaker(t *testing.T) {
 
+// GitHub's Revert button puts no factory label on its pull request: merged, it counts for the
+// breaker as the factory's own does, found by its body, a maintainer's drill aside.
+func TestGitHubsOwnRevertTripsTheBreaker(t *testing.T) {
+	const body = "Reverts Smana/cloud-native-ref#9"
+	drill := []evidence.Label{{Name: DrillLabel}}
+	for _, tc := range []struct {
+		name      string
+		revert    evidence.Revert
+		drilledBy string // who added factory/drill to it
+		truncated bool
+		paused    bool
+	}{
+		{name: "merged", revert: evidence.Revert{Body: body, State: "MERGED"}, paused: true},
+		{name: "still open", revert: evidence.Revert{Body: body, State: "OPEN"}},
+		{name: "closed unmerged", revert: evidence.Revert{Body: body, State: "CLOSED"}},
+		{name: "of another pull request", revert: evidence.Revert{Body: "Reverts Smana/cloud-native-ref#91", State: "MERGED"}},
+		{name: "of another repository's", revert: evidence.Revert{Body: "Reverts Smana/other#9", State: "MERGED"}},
+		{name: "a revert-of label anyone added", revert: evidence.Revert{State: "MERGED", Labels: []evidence.Label{{Name: RevertOfLabel(9)}}}},
+		{name: "a maintainer's drill", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "Smana"},
+		{name: "a drill label anyone added", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "mallory", paused: true},
+		{name: "a drill label whose history is too long", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "Smana", truncated: true, paused: true},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
+			g.f.SetChecks(12, green("SUCCESS"))
+			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
+			tc.revert.Number = 30
+			g.f.SetReverts(tc.revert)
+			g.f.SetEvents(30, forge.LabelEvent{Actor: tc.drilledBy, Label: DrillLabel, At: now.Add(-47 * time.Hour)})
+			if tc.truncated {
+				g.f.SetEventsTruncated(30)
+			}
+			got := g.reconcile(t, "3buqdlot", 1)
+			if paused := got.Status.Reason == "class_paused"; paused != tc.paused || (!paused && got.Status.Phase != v1alpha1.PhaseAutoMerging) {
+				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+			}
+		})
+	}
+}
+
+// The labelled ledger is read once per process; a revert made since is on no Task, so the breaker
+// reads GitHub's own again.
+func TestGitHubsOwnRevertIsSeenWhileTheFactoryRuns(t *testing.T) {
+	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
+	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
+	cfg := g.r.Cfg.Current()
+	for _, step := range []struct {
+		at     time.Duration
+		paused bool
+	}{{0, false}, {4 * time.Minute, false}, {5 * time.Minute, true}} {
+		g.r.Now = func() time.Time { return now.Add(step.at) }
+		got, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links")
+		if err != nil || got != step.paused {
+			t.Fatalf("after %s: paused %v %v", step.at, got, err)
+		}
+		g.f.SetReverts(evidence.Revert{Number: 30, Body: "Reverts Smana/cloud-native-ref#9", State: "MERGED"})
+	}
+}
+
+// Nobody can say who added a label last once its history is past the page cap: the revert it marks
+// counts, since a revert dropped is a breaker that does not trip.
+func TestATruncatedLabelHistoryHidesNoRevert(t *testing.T) {
+	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
+	g.f.SetChecks(12, green("SUCCESS"))
+	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
+	g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
+	g.f.SetEventsTruncated(30)
+	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Reason != "class_paused" {
+		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+	}
+}
+
 // D1: the daily cap counts today's labelled merges of every class, which a rebuild keeps.
--- a/internal/factory/forge/records_test.go
+++ b/internal/factory/forge/records_test.go
@@ -85,3 +85,3 @@ func TestRevertRecords(t *testing.T) {
 	rs, err := r.g.RevertRecords(t.Context())
-	if err != nil || len(rs) != 1 || rs[0].State != "MERGED" || rs[0].Body != "Reverts Smana/demo#21" || rs[0].Labels[0].Name != "factory/drill" ||
+	if err != nil || len(rs) != 1 || rs[0].Number != 30 || rs[0].State != "MERGED" || rs[0].Body != "Reverts Smana/demo#21" || rs[0].Labels[0].Name != "factory/drill" ||
 		!rs[0].MergedAt.Equal(time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)) {
--- a/internal/factory/evidence/evidence_test.go
+++ b/internal/factory/evidence/evidence_test.go
@@ -141,3 +141,3 @@ func TestARevertNamesItsRepositoryInAnyCase(t *testing.T) {
 	r := Revert{Body: "Reverts smana/Cloud-Native-Ref#9", State: "MERGED"}
-	if _, ok := reverted([]Revert{r}, "Smana/cloud-native-ref")[9]; !ok {
+	if _, ok := Reverted([]Revert{r}, "Smana/cloud-native-ref")[9]; !ok {
 		t.Fatal("the revert is not read")
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler ./internal/factory/forge ./internal/factory/evidence -count=1`
Expected:

```text
reconciler/ledger_test.go:122:14: tc.revert.Number undefined (type evidence.Revert has no field or method Number)
reconciler/ledger_test.go:123:8: g.f.SetReverts undefined (type *forgetest.Fake has no field or method SetReverts)
evidence/evidence_test.go:142:14: undefined: Reverted
forge/records_test.go:86:41: rs[0].Number undefined (type evidence.Revert has no field or method Number)
```

- [ ] **Step 3: Read them, five minutes apart**

A label on a native revert proves nothing: only a drill label a maintainer or the merger added is kept.

```diff
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -73,2 +73,3 @@ type PR struct {
 type Revert struct {
+	Number   int       `json:"number"`
 	Body     string    `json:"body"`
@@ -155,4 +156,5 @@ func (r Revert) drill() bool {
 
-// reverted are the pull requests a merged revert took back, and when: the newest time of several.
-func reverted(reverts []Revert, repo string) map[int]time.Time {
+// Reverted are the pull requests of repo a merged revert took back, drills aside, and when: the
+// newest time of several. The breaker reads GitHub's own reverts by the same rule.
+func Reverted(reverts []Revert, repo string) map[int]time.Time {
 	out := map[int]time.Time{}
@@ -419,3 +421,3 @@ func requested(p PR, class string, l Logins) []WrongCall {
 func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version policyVersion) ShadowTally {
-	rev, drilled := reverted(reverts, repo), drills(reverts, repo)
+	rev, drilled := Reverted(reverts, repo), drills(reverts, repo)
 	var t ShadowTally
@@ -562,3 +564,3 @@ type OutcomeTally struct {
 func Outcomes(merges []PR, reverts []Revert, followed map[int]time.Time, class, repo string, l Logins, now time.Time, window time.Duration) OutcomeTally {
-	rev, drilled := reverted(reverts, repo), drills(reverts, repo)
+	rev, drilled := Reverted(reverts, repo), drills(reverts, repo)
 	cutoff := now.Add(-window)
--- a/internal/factory/forge/records.go
+++ b/internal/factory/forge/records.go
@@ -162,3 +162,3 @@ func (g *GitHub) RevertRecords(ctx context.Context) ([]evidence.Revert, error) {
 	for _, n := range nodes {
-		r := evidence.Revert{Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)}
+		r := evidence.Revert{Number: n.PullRequest.Number, Body: n.PullRequest.Body, State: n.PullRequest.State, Labels: labels(n)}
 		if at := n.PullRequest.MergedAt; at != nil {
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -19,2 +19,3 @@ import (
 
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -48,2 +49,3 @@ type Fake struct {
 	cut             map[int]bool
+	nativeReverts   []evidence.Revert
 	closed          map[int]bool
@@ -1418,2 +1420,20 @@ func (f *Fake) PullsWithLabel(_ context.Context, label string) ([]forge.Labelled
 
+// SetReverts sets what RevertRecords returns.
+func (f *Fake) SetReverts(rs ...evidence.Revert) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.nativeReverts = rs
+}
+
+// RevertRecords implements the forge's RevertRecords.
+func (f *Fake) RevertRecords(context.Context) ([]evidence.Revert, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	out := slices.Clone(f.nativeReverts)
+	for i := range out {
+		out[i].Labels = slices.Clone(out[i].Labels)
+	}
+	return out, nil
+}
+
 // LabelReads are the labels PullsWithLabel was asked for, in order.
--- a/internal/factory/reconciler/ledger.go
+++ b/internal/factory/reconciler/ledger.go
@@ -14,3 +14,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -102,4 +102,10 @@ type repoLedger struct {
 	classes map[string][]Merge // presence of key means that class was loaded
+	native  map[int]bool       // the merges GitHub's own reverts took back
+	readAt  time.Time          // native's
 }
 
+// nativeRevertsEvery is how long the breaker keeps its read of GitHub's own reverts: nothing on a
+// Task tells it of one, as of the factory's.
+const nativeRevertsEvery = 5 * time.Minute
+
 // mergeLedger is GitHub's labelled merges per class, read once per class per process: everything
@@ -261,2 +267,43 @@ func (r *Reconciler) githubLedger(ctx context.Context, rc *config.Repository) (m
 
+// nativeReverts are the pull requests a merged revert took back, whoever opened it: GitHub's Revert
+// button puts no factory label on it, so it is found as the evidence finds it, by its body. A drill
+// is excluded on the word of a maintainer or the merger only, as the factory's own is.
+func (r *Reconciler) nativeReverts(ctx context.Context, rc *config.Repository) (map[int]bool, error) {
+	r.ledger.mu.Lock()
+	if rl := r.ledger.byRepo[rc.Name]; rl != nil && !rl.readAt.IsZero() && r.Now().Sub(rl.readAt) < nativeRevertsEvery {
+		defer r.ledger.mu.Unlock()
+		return rl.native, nil
+	}
+	r.ledger.mu.Unlock()
+	rs, err := r.gh(ctx).RevertRecords(ctx)
+	if errors.Is(err, forge.ErrRecordsTruncated) {
+		return nil, fmt.Errorf("%w: %w", errLedgerTruncated, err)
+	}
+	if err != nil {
+		return nil, fmt.Errorf("read the reverts: %w", err)
+	}
+	for i := range rs {
+		drill := slices.ContainsFunc(rs[i].Labels, func(l evidence.Label) bool { return l.Name == DrillLabel })
+		if drill {
+			if drill, err = r.drill(ctx, rc, forge.LabelledPull{Number: rs[i].Number, Labels: []string{DrillLabel}}); err != nil {
+				return nil, fmt.Errorf("read the reverts: %w", err)
+			}
+		}
+		rs[i].Labels = nil // a factory/revert-of label is the labelled read's to verify
+		if drill {
+			rs[i].Labels = []evidence.Label{{Name: DrillLabel}}
+		}
+	}
+	native := map[int]bool{}
+	for n := range evidence.Reverted(rs, rc.Name) {
+		native[n] = true
+	}
+	r.ledger.mu.Lock()
+	defer r.ledger.mu.Unlock()
+	if rl := r.ledger.byRepo[rc.Name]; rl != nil { // githubLedger, which the breaker reads first, made it
+		rl.native, rl.readAt = native, r.Now()
+	}
+	return native, nil
+}
+
 // uniteMerges is the Tasks' merges and GitHub's, one per pull request: a revert either side
@@ -301,3 +348,4 @@ func (r *Reconciler) label(ctx context.Context, pr forge.PR, l string) {
 // trustedLabel reports whether the newest event adding label was by the merger or a maintainer.
-// Missing or truncated history, and a maintainer whose write access cannot be verified, fail closed.
+// Missing history, and a maintainer whose write access cannot be verified, fail closed. A history
+// past the page cap is forge.ErrEventsTruncated: who added the label last is unread.
 func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p forge.LabelledPull, label string) (bool, error) {
@@ -307,5 +355,2 @@ func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p
 	evs, err := r.gh(ctx).LabelEvents(ctx, p.Number, label)
-	if errors.Is(err, forge.ErrEventsTruncated) {
-		return false, nil
-	}
 	if err != nil || len(evs) == 0 {
@@ -330,2 +375,4 @@ func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p
 
+// trustedLabels are the pulls whose label is trusted, and those whose history cannot say: dropped,
+// one would hide a merge or its revert, and the ledger must never under-count.
 func (r *Reconciler) trustedLabels(ctx context.Context, rc *config.Repository, pulls []forge.LabelledPull, label string) ([]forge.LabelledPull, error) {
@@ -334,6 +381,7 @@ func (r *Reconciler) trustedLabels(ctx context.Context, rc *config.Repository, p
 		ok, err := r.trustedLabel(ctx, rc, p, label)
-		if err != nil {
+		truncated := errors.Is(err, forge.ErrEventsTruncated)
+		if err != nil && !truncated {
 			return nil, err
 		}
-		if ok {
+		if ok || truncated {
 			out = append(out, p)
@@ -344,5 +392,10 @@ func (r *Reconciler) trustedLabels(ctx context.Context, rc *config.Repository, p
 
-// drill reports whether a revert PR is a maintainer-authorized drill (AM6).
+// drill reports whether a revert PR is a maintainer-authorized drill (AM6). One whose history cannot
+// say is a revert.
 func (r *Reconciler) drill(ctx context.Context, rc *config.Repository, p forge.LabelledPull) (bool, error) {
-	return r.trustedLabel(ctx, rc, p, DrillLabel)
+	ok, err := r.trustedLabel(ctx, rc, p, DrillLabel)
+	if errors.Is(err, forge.ErrEventsTruncated) {
+		return false, nil
+	}
+	return ok, err
 }
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -1734,3 +1734,4 @@ func (r *Reconciler) mergeGreenRevert(ctx context.Context, cfg *config.Config, t
 // Task still reads a demoted class as demoted. Only auto-merges carry a label: maintainers' merges
-// before a rebuild are not on GitHub's side, which can only keep a class demoted longer.
+// before a rebuild are not on GitHub's side, which can only keep a class demoted longer. A revert
+// made with GitHub's Revert button counts as the factory's own does.
 func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.Repository, class string) (bool, error) {
@@ -1740,2 +1741,6 @@ func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.
 	}
+	native, err := r.nativeReverts(ctx, rc)
+	if err != nil {
+		return false, err
+	}
 	var l v1alpha1.TaskList
@@ -1762,2 +1767,3 @@ func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.
 		merges[i].Mature = r.Now().Sub(merges[i].At) > ripe
+		merges[i].Reverted = merges[i].Reverted || native[merges[i].Number]
 	}
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -31,2 +31,3 @@ import (
 	"github.com/Smana/maku/internal/factory/decision"
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/fluxwatch"
@@ -105,2 +106,4 @@ type TaskForge interface {
 	IssuesByAuthorSince(ctx context.Context, login string, since time.Time) ([]forge.Issue, error)
+	// RevertRecords are the repository's reverts, whoever opened them: the breaker counts GitHub's own.
+	RevertRecords(ctx context.Context) ([]evidence.Revert, error)
 	CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error)
```

- [ ] **Step 4: Update the pages**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -237 +237,3 @@ the window, so clean ones lift it. Each revert is announced on the control issue
-decision and at each monitor pass of one of the class's merges.
+decision and at each monitor pass of one of the class's merges. A revert made with GitHub's
+**Revert** button counts too, once it is merged and while its body still says
+`Reverts <owner>/<repository>#<n>`: the breaker looks for those every five minutes.
@@ -248 +250 @@ Such a revert trips the class again once the breaker sees it: at once for a merg
-after a restart for one known only from GitHub's labels, which are read once per process.
+within five minutes of the revert's own merge for one without.
@@ -259 +261 @@ is the merger App's or a maintainer's; anyone else's label, or a truncated event
-revert. "A `main_red` revert is never a drill": the factory never marks one, whatever labels the
+revert. A revert or merge label whose own event list is truncated counts as well. "A `main_red` revert is never a drill": the factory never marks one, whatever labels the
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -138,0 +139,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **GitHub's own reverts count for the breaker.** A merged revert that a person opened with the
+  **Revert** button now demotes the policy whose merge it took back, as the factory's own does, past
+  ones in the window included. A repository with more than 500 pull requests titled "Revert" decides
+  `ledger_truncated`: a person merges there.
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -188 +188 @@ An approval counts only once the head has stopped moving. GitHub must have recor
-| `ledger_truncated` | A merge-ledger read filled its page of 100 and its oldest pull request is still inside the breaker window or today, so the ledger may under-count; nothing arms. A maintainer decides |
+| `ledger_truncated` | A merge-ledger read filled its page of 100 and its oldest pull request is still inside the breaker window or today, so the ledger may under-count; or the repository has more than 500 pull requests titled "Revert". Nothing arms. A maintainer decides |
```

- [ ] **Step 5: Run the packages and commit**

Run: `go test ./internal/factory/reconciler ./internal/factory/forge ./internal/factory/evidence -count=1`
Expected: `ok` three times.

```bash
git add internal website
git commit -m "fix(factory): count GitHub's own reverts for the breaker"
```

### Task 11: Two small fixes

A YAML column counts characters and Go counts bytes, so an emoji before `mode:` broke the whole report. The exception form offered 19 for a policy that needs 5.

**Files:**
- Modify: `internal/factory/evidence/promote.go`, `web/src/class-card.ts`
- Test: `internal/factory/evidence/promote_test.go`, `web/test/class-card.test.ts`
- Generated: `internal/humanapi/ui/dist/assets/app.js`

- [ ] **Step 1: Write the failing tests**

```diff
--- a/internal/factory/evidence/promote_test.go
+++ b/internal/factory/evidence/promote_test.go
@@ -88,2 +88,17 @@ func TestProposeEditsABindingsMode(t *testing.T) {
 
+// YAML counts a column in characters, a file is edited in bytes: accents and emoji before the mode
+// move neither edit. One policy written so once failed its whole repository's report.
+func TestProposeAfterNonASCII(t *testing.T) {
+	const shadow = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, holdoutChecks: ['Vérifier les liens 🔗'], mode: shadow}\n"
+	live := strings.Replace(shadow, "mode: shadow", "mode: live", 1)
+	got, line, err := Propose([]byte(shadow), "docs-links")
+	if err != nil || string(got) != live || line != 3 {
+		t.Fatalf("raise: line %d %v:\n%s", line, err, got)
+	}
+	got, _, err = ProposeLift([]byte(live), "docs-links", "0123456789abcdef")
+	if want := strings.TrimSuffix(live, "\n") + "  # maku: live over relaxation 0123456789ab\n"; err != nil || string(got) != want {
+		t.Fatalf("lift: %v:\n%s", err, got)
+	}
+}
+
 // RP7: a lift changes only the trailing comment of the class's mode: live line, to the maku
--- a/web/test/class-card.test.ts
+++ b/web/test/class-card.test.ts
@@ -458,6 +458,7 @@ describe("a class card", () => {
     p.report.classes[0] = { ...p.report.classes[0], proposal: { path: "f.yaml", line: 3, file: "", editURL: "" },
-      evidence: ev({ clean: 7, blockers: ["below_minimum"] }) };
+      evidence: ev({ clean: 2, minimum: 5, blockers: ["below_minimum"] }) };
     const card = classCard(p.report.classes[0], ctx(p));
     [...card.querySelectorAll("button")].find((b) => b.textContent === "Ask an operator for an exception")!.click();
-    expect(card.querySelector<HTMLInputElement>('input[name="minimum"]')).not.toBeNull();
+    // Below the policy's own minimum, not the repository's 20: the broker refuses 5 and above.
+    expect(card.querySelector<HTMLInputElement>('input[name="minimum"]')?.max).toBe("4");
     expect(card.querySelector<HTMLTextAreaElement>('textarea[name="justification"]')).not.toBeNull();
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/evidence -run TestProposeAfter -count=1; cd web && npx vitest run test/class-card.test.ts`
Expected:

```text
--- FAIL: TestProposeAfterNonASCII
    promote_test.go:96: raise: line 0 the class is not in shadow:
AssertionError: expected '19' to be '4'
```

- [ ] **Step 3: Fix both**

```diff
--- a/internal/factory/evidence/promote.go
+++ b/internal/factory/evidence/promote.go
@@ -10,2 +10,3 @@ import (
 	"slices"
+	"unicode/utf8"
 
@@ -118,3 +119,3 @@ func toLive(raw []byte, mode *yaml.Node) ([]byte, error) {
 	l := lines[mode.Line-1]
-	col := mode.Column - 1
+	col := offset(l, mode)
 	token := []byte("shadow")
@@ -130,2 +131,12 @@ func toLive(raw []byte, mode *yaml.Node) ([]byte, error) {
 
+// offset is where n starts in its line l, in bytes: YAML counts a column in characters.
+func offset(l []byte, n *yaml.Node) int {
+	at := 0
+	for range n.Column - 1 {
+		_, size := utf8.DecodeRune(l[at:])
+		at += size
+	}
+	return at
+}
+
 // modeOf is class's binding mode in f, and whether f binds it.
@@ -198,3 +209,3 @@ func ProposeLift(file []byte, class, demotedHash string) (out []byte, line int,
 	eol := l[len(text):]
-	end := mode.Column - 1 + len("live")
+	end := offset(l, mode) + len("live")
 	if mode.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
--- a/web/src/class-card.ts
+++ b/web/src/class-card.ts
@@ -329,3 +329,3 @@ export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
       b.type = "button";
-      b.onclick = () => exceptionForm(act, r.repository, c.class, r.minimum, ctx);
+      b.onclick = () => exceptionForm(act, r.repository, c.class, e.minimum, ctx);
       act.append(b);
```

Run: `cd web && npm run build`

- [ ] **Step 4: Run the tests and commit**

Run: `go test ./internal/factory/evidence -count=1; cd web && npx vitest run`
Expected: `ok`, and no failed test.

```bash
git add internal web
git commit -m "fix(maku): read policy files, reverts and minimums as they are written"
```

---

# Pull request 5: one comment

Branch `feat/one-decision-comment`, title `feat(factory): keep one merge decision comment up to date`. Needs pull request 3: the count must read every record of a comment.

### Task 12: Each decision is written over the last one (EP11)

What a pull request shows after three commits:

```text
Agent factory: would auto-merge: `docs-links` …          ← the current decision

▸ Earlier decisions
  - 23 December 10:02 UTC, `1a2b3c4`: it would auto-merge, and the merge gate is in shadow   ← each with its hidden records
  - 23 December 10:40 UTC, `5d6e7f8`: it would auto-merge, and the merge gate is in shadow
```

**Files:**
- Create: `internal/factory/decision/comment.go`, `internal/factory/narrate/fold.go`
- Modify: `internal/factory/decision/decision.go`, `internal/factory/evidence/evidence.go`, `internal/factory/narrate/narrate.go`, `internal/factory/policyview/recent.go`, `internal/factory/policyview/timeline.go`, `internal/factory/reconciler/merge.go`
- Test: `internal/factory/decision/decision_test.go`, `internal/factory/evidence/evidence_test.go`, `internal/factory/narrate/fold_test.go` (new), `internal/factory/policyview/policyview_test.go`, `internal/factory/reconciler/adopt_lifecycle_test.go`, `internal/factory/reconciler/ledger_test.go`, `internal/factory/reconciler/merge_test.go`
- Docs: `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/narration.md`

**Interfaces:**
- Produces: `type decision.Entry struct { Records []string; Event string }`, `func decision.Entries(body string) []Entry` (oldest first), and `decision.Rows.At time.Time`, written `at=<RFC 3339, UTC>` before `reviewer=`.
- Consumes: `forge.GitHub.EditComment`, which `narrate` already uses for its status comment.

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/narrate/fold_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

// decided is the narration of a decision on head, with a record for each "<policy> <verdict>:<reason>".
func decided(key, head string, records ...string) Event {
	body := key + " on " + head
	for i, r := range records {
		policy, dec, _ := strings.Cut(r, " ")
		verdict, reason, _ := strings.Cut(dec, ":")
		body += "\n\n" + decision.Marker(head, policy, verdict, reason, decision.Rows{At: time.Date(2026, 12, 23, 14, i, 0, 0, time.UTC)})
	}
	return Event{Key: key, Body: body}
}

func wouldMerge(head string) Event {
	return decided("would-arm-0 head="+head+" paused=false capped=false", head, "docs shadow:shadow_would_arm")
}

func post(t *testing.T, f commentPoster, es ...Event) {
	t.Helper()
	for _, e := range es {
		if err := (Narrator{Forge: f, Login: bot}).Post(t.Context(), task(), 12, e); err != nil {
			t.Fatal(err)
		}
	}
}

// Twenty heads judged alike leave one comment: the newest decision in its words, the nineteen
// before behind the fold, and twenty records, the newest last. A replay changes nothing.
func TestOneDecisionCommentIsKeptUpToDate(t *testing.T) {
	f := forgetest.NewFake()
	for i := range 20 {
		post(t, f, wouldMerge(fmt.Sprintf("%07x", i)))
	}
	post(t, f, wouldMerge(fmt.Sprintf("%07x", 3)), wouldMerge(fmt.Sprintf("%07x", 19)))
	got := f.Comments(12)
	if len(got) != 1 {
		t.Fatalf("%d comments", len(got))
	}
	es := decision.Entries(got[0])
	if len(es) != 20 {
		t.Fatalf("%d decisions in %s", len(es), got[0])
	}
	for i, e := range es {
		if len(e.Records) != 1 || !strings.Contains(e.Records[0], fmt.Sprintf("head=%07x ", i)) || !strings.Contains(e.Event, fmt.Sprintf("head=%07x ", i)) {
			t.Fatalf("decision %d: %+v", i, e)
		}
	}
	text, fold, _ := strings.Cut(got[0], "<details><summary>Earlier decisions</summary>")
	if strings.TrimSpace(text) != "would-arm-0 head=0000013 paused=false capped=false on 0000013" ||
		!strings.Contains(fold, "- 23 December 14:00 UTC, `0000000`: "+Reason("shadow_would_arm")+"\n") || strings.Contains(fold, "`0000013`:") {
		t.Fatalf("%s", got[0])
	}
}

// GitHub notifies nobody of an edit, so a decision that starts to need a person, or needs one for
// another reason, is a comment of its own, the one kept up to date from then on.
func TestAPersonIsAskedInANewComment(t *testing.T) {
	const person = "someone"
	red := func(head string) Event { return decided("human-ci_red-1", head, "- human:ci_red") }
	merged := decided("armed-1", "ccc", "docs arm:armed")
	for _, tc := range []struct {
		name  string
		posts []Event
		want  []int // decisions held by each comment
	}{
		{"the same need", []Event{wouldMerge("aaa"), wouldMerge("bbb")}, []int{2}},
		{"another need", []Event{wouldMerge("aaa"), red("bbb"), wouldMerge("ccc"), wouldMerge("ddd")}, []int{1, 1, 2}},
		{"a hand-off whose record says armed", []Event{merged, decided("human-not_mergeable-1", "ccc", "docs arm:armed")}, []int{1, 1}},
		{"nobody any more", []Event{red("aaa"), merged}, []int{2}},
		{"a comment that is no decision", []Event{wouldMerge("aaa"), {Key: "pr-opened", Body: "Opened."}, wouldMerge("bbb")}, []int{2, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetComments(12, forge.Comment{ID: 900, Author: person, Body: wouldMerge("fff").Body})
			post(t, f, tc.posts...)
			var got []int
			for _, c := range f.Comments(12)[1:] {
				got = append(got, len(decision.Entries(c)))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%v decisions, want %v", got, tc.want)
			}
		})
	}
}

// An edit GitHub refuses for good posts a new comment; any other failure is retried like a post.
func TestAFailedDecisionEdit(t *testing.T) {
	f := &statusForge{Fake: forgetest.NewFake()}
	post(t, f, wouldMerge("aaa"))
	f.editErr = errors.New("502")
	tk := task()
	if err := (Narrator{Forge: f, Login: bot}).Post(t.Context(), tk, 12, wouldMerge("bbb")); err == nil || len(tk.Status.Narrated) != 0 || len(f.Comments(12)) != 1 {
		t.Fatalf("%v %q", err, f.Comments(12))
	}
	f.editErr = &forge.PermanentError{Status: 404, Err: errors.New("gone")}
	post(t, f, wouldMerge("bbb"))
	if got := f.Comments(12); len(got) != 2 || len(decision.Entries(got[1])) != 1 {
		t.Fatalf("%q", got)
	}
}

// Past the size GitHub takes, the oldest decisions go, never a policy's last record.
func TestALongDecisionCommentDropsTheOldest(t *testing.T) {
	f := forgetest.NewFake()
	post(t, f, decided("would-arm-0 head=0ddba11", "0ddba11", "docs shadow:shadow_would_arm", "links shadow:shadow_would_arm"))
	for i := range 250 {
		post(t, f, wouldMerge(fmt.Sprintf("%07x", i)))
	}
	got := f.Comments(12)
	if len(got) != 1 || len(got[0]) > maxDecisionComment {
		t.Fatalf("%d comments, the first of %d characters", len(got), len(got[0]))
	}
	es := decision.Entries(got[0])
	if len(es) < 100 || len(es[0].Records) != 2 || !strings.Contains(es[len(es)-1].Records[0], fmt.Sprintf("head=%07x ", 249)) ||
		strings.Contains(got[0], "head=0000000 ") {
		t.Fatalf("%d decisions, the oldest %+v", len(es), es[0])
	}
}
```

```diff
--- a/internal/factory/decision/decision_test.go
+++ b/internal/factory/decision/decision_test.go
@@ -5,4 +5,6 @@ package decision
 import (
+	"reflect"
 	"strings"
 	"testing"
+	"time"
 )
@@ -148 +150,33 @@ func TestTheMarkerNamesApprovalReuseOnlyWhenSet(t *testing.T) {
 }
+
+func TestTheMarkerDatesTheDecisionOnlyWhenSet(t *testing.T) {
+	r := Rows{Reviewer: "none", Reuse: "0123456789ab:ci_fix"}
+	without := Marker("abc", "docs", "arm", "armed", r)
+	r.At = time.Date(2026, 12, 23, 15, 4, 5, 0, time.FixedZone("CET", 3600))
+	with := Marker("abc", "docs", "arm", "armed", r)
+	if !strings.HasSuffix(with, " reuse=0123456789ab:ci_fix at=2026-12-23T14:04:05Z reviewer=none -->") ||
+		strings.Replace(with, " at=2026-12-23T14:04:05Z", "", 1) != without {
+		t.Fatalf("%s\n%s", with, without)
+	}
+}
+
+// A comment holds one decision or several, each closed by its narration's event marker.
+func TestEntries(t *testing.T) {
+	const event = "<!-- agent-factory scope=task event=human-ci_red-1 -->"
+	a, b, c := Marker("a", "-", "human", "ci_red", Rows{}), Marker("b", "docs", "shadow", "shadow_would_arm", Rows{}), Marker("b", "links", "shadow", "shadow_would_arm", Rows{})
+	for name, tc := range map[string]struct {
+		body string
+		want []Entry
+	}{
+		"none":               {"Opened.\n\n" + event, nil},
+		"one":                {"Text.\n\n" + a + "\n\n" + event, []Entry{{[]string{a}, event}}},
+		"several, oldest up": {"Text.\n- x\n  " + a + "\n  " + event + "\n\n" + b + "\n\n" + c + "\n\n" + event, []Entry{{[]string{a}, event}, {[]string{b, c}, event}}},
+		"no event":           {b, []Entry{{[]string{b}, ""}}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := Entries(tc.body); !reflect.DeepEqual(got, tc.want) {
+				t.Fatalf("%+v", got)
+			}
+		})
+	}
+}
--- a/internal/factory/evidence/evidence_test.go
+++ b/internal/factory/evidence/evidence_test.go
@@ -146,2 +146,21 @@ func TestARevertNamesItsRepositoryInAnyCase(t *testing.T) {
 
+// A comment kept up to date holds several decisions: the last record of a policy counts, and a
+// hand-off's reason is that decision's own, not an earlier one's.
+func TestTheLastDecisionOfACommentCounts(t *testing.T) {
+	cl := config.Class{Shadow: true, MaxModifiedLines: 40}
+	hash := config.ShortHash(config.ResolvedHash(cl))
+	event := func(key string) string { return "\n<!-- agent-factory scope=task event=" + key + " -->\n" }
+	handOff := marker("docs", "aaa", "arm:armed", hash) + event("human-patch_too_large-1")
+	would := marker("docs", "bbb", wouldMerge, hash) + event("would-arm-1 head=bbb paused=false capped=false")
+	pr := func(body string) []PR {
+		return []PR{{Number: 1, HeadRefOid: "bbb", MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{Author: Actor{Login: logins.Factory}, Body: body}}}}
+	}
+	if got := ShadowUnder(pr(handOff+would), nil, "docs", repo, cl, nil, logins); len(got.Agreed) != 1 || got.Refused != 0 {
+		t.Fatalf("held last: %+v", got)
+	}
+	if got := ShadowUnder(pr(would+handOff), nil, "docs", repo, cl, nil, logins); len(got.Agreed) != 0 || got.Refused != 1 {
+		t.Fatalf("refused last: %+v", got)
+	}
+}
+
 // Five agreed, then a revert: none of five, naming it. Five more: eligible, with no exception.
--- a/internal/factory/policyview/policyview_test.go
+++ b/internal/factory/policyview/policyview_test.go
@@ -107,2 +107,22 @@ func comment(id int64, author, at, body string) Comment {
 
+// A comment kept up to date holds several decisions: each is a row, at its own time and with its own
+// event's reason, whatever the comment's.
+func TestDecisionsTimelineOfACommentKeptUpToDate(t *testing.T) {
+	rec := func(head, dec, at string) string {
+		return "<!-- agent-factory-decision head=" + head + " class=docs decision=" + dec + " files=1/3 lines=2/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=- capped=- at=" + at + " reviewer=none -->"
+	}
+	body := "Merged.\n\n<details><summary>Earlier decisions</summary>\n\n- one\n  " + rec("a24", "arm:armed", "2026-10-01T08:00:00Z") + "\n  " +
+		"<!-- agent-factory scope=task event=human-not_mergeable-1 -->\n\n</details>\n\n" + rec("a25", "arm:armed", "2026-10-02T09:00:00Z") + "\n\n" +
+		rec("a25", "shadow:shadow_would_arm", "2026-10-02T09:00:00Z") + "\n\n<!-- agent-factory scope=task event=armed-1 -->"
+	tl := Decisions("o/r", 24, "bot", []Comment{comment(1, "bot", "2026-10-01T08:00:01Z", body)})
+	if len(tl.Decisions) != 2 {
+		t.Fatalf("%+v", tl.Decisions)
+	}
+	first, last := tl.Decisions[0], tl.Decisions[1]
+	if first.Head != "a24" || first.Verdict != "human" || first.Reason != "not_mergeable" || first.At.Day() != 1 ||
+		last.Head != "a25" || last.Verdict != "arm" || last.Reason != "armed" || last.At.Day() != 2 {
+		t.Fatalf("%+v\n%+v", first, last)
+	}
+}
+
 // A decision's timeline: each stage before the deciding one passed, that one refused, the rest
@@ -110,4 +130,5 @@ func comment(id int64, author, at, body string) Comment {
 func TestDecisionsTimeline(t *testing.T) {
-	refused := "x <!-- agent-factory scope=task event=human-patch_too_large-2 -->\n\n<!-- agent-factory-decision head=a24 class=docs-links " +
-		"decision=human:patch_too_large files=1/3 lines=30/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=- capped=- reviewer=glm-5.3 -->"
+	refused := "x <!-- agent-factory-decision head=a24 class=docs-links " +
+		"decision=human:patch_too_large files=1/3 lines=30/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=- capped=- reviewer=glm-5.3 -->\n\n" +
+		"<!-- agent-factory scope=task event=human-patch_too_large-2 -->"
 	shadow := "<!-- agent-factory-decision head=a25 class=docs-links decision=shadow:shadow_would_arm files=1/3 lines=2/20 shape=ok " +
--- a/internal/factory/reconciler/adopt_lifecycle_test.go
+++ b/internal/factory/reconciler/adopt_lifecycle_test.go
@@ -7,2 +7,3 @@ import (
 	"errors"
+	"fmt"
 	"strings"
@@ -141,2 +142,13 @@ func TestTheAdoptedLifecycle(t *testing.T) {
 	})
+	t.Run("twenty heads judged alike leave one decision comment", func(t *testing.T) {
+		g := adoptRig(t)
+		g.reconcile(t, adoptTask, 1)
+		for i := range 19 {
+			g.cleanHead(fmt.Sprintf("%040x", i+1))
+			g.reconcile(t, adoptTask, 2)
+		}
+		if got := g.f.Comments(30); len(got) != 1 || strings.Count(got[0], "<!-- agent-factory-decision ") != 20 {
+			t.Fatalf("%d comments: %q", len(got), got)
+		}
+	})
 	t.Run("a merge by Renovate ends it, under watch", func(t *testing.T) {
--- a/internal/factory/reconciler/ledger_test.go
+++ b/internal/factory/reconciler/ledger_test.go
@@ -272,3 +272,3 @@ func TestTheShadowRecordCarriesItsHead(t *testing.T) {
 func recordHas(c, tail string) bool {
-	return regexp.MustCompile(regexp.QuoteMeta(tail) + `( resolved=[0-9a-f]{12})?( signal=[a-z:-]+)? reviewer=`).MatchString(c)
+	return regexp.MustCompile(regexp.QuoteMeta(tail) + `( resolved=[0-9a-f]{12})?( signal=[a-z:-]+)? at=\S+ reviewer=`).MatchString(c)
 }
@@ -348,4 +348,4 @@ func TestTheDecisionCommentCarriesItsRecord(t *testing.T) {
 			c := strings.Join(append(g.f.Comments(12), g.f.Comments(7)...), "\n")
-			// W11: but for signal=, the record is byte-identical to the one before correctness signals.
-			if bare := regexp.MustCompile(` signal=\S+`).ReplaceAllString(c, ""); !strings.Contains(bare, want) {
+			// W11: but for signal= and at=, the record is byte-identical to the one before correctness signals.
+			if bare := regexp.MustCompile(` (signal|at)=\S+`).ReplaceAllString(c, ""); !strings.Contains(bare, want) {
 				t.Fatalf("%q\nwant %q", c, want)
@@ -355,3 +355,3 @@ func TestTheDecisionCommentCarriesItsRecord(t *testing.T) {
 			}
-			if tc.signal != "" && !strings.Contains(c, " signal="+tc.signal+" reviewer=") {
+			if tc.signal != "" && !strings.Contains(c, " signal="+tc.signal+" at=2026-09-27T10:00:00Z reviewer=") {
 				t.Fatalf("want signal=%s before reviewer=: %q", tc.signal, c)
--- a/internal/factory/reconciler/merge_test.go
+++ b/internal/factory/reconciler/merge_test.go
@@ -1653,3 +1653,3 @@ func TestADecisionIsRecordedWithItsPolicyGeneration(t *testing.T) {
 	resolved := config.ShortHash(config.ResolvedHash(g.r.Cfg.Current().RepositoryFor(tk.Spec.Repository).Classes["docs-links"]))
-	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " resolved="+resolved+" signal=links-only:ok reviewer=") || strings.Contains(c, "repogen=") || strings.Contains(c, "policygen=") {
+	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " resolved="+resolved+" signal=links-only:ok at=2026-09-27T10:00:00Z reviewer=") || strings.Contains(c, "repogen=") || strings.Contains(c, "policygen=") {
 		t.Fatalf("%q", c)
@@ -1671,3 +1671,3 @@ func TestABoundDecisionRecordsBothGenerations(t *testing.T) {
 	resolved := config.ShortHash(config.ResolvedHash(g.r.Cfg.Current().RepositoryFor(tk.Spec.Repository).Classes["docs-links"]))
-	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " policygen=4 repogen=7 resolved="+resolved+" signal=links-only:ok reviewer=") {
+	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, " policygen=4 repogen=7 resolved="+resolved+" signal=links-only:ok at=2026-09-27T10:00:00Z reviewer=") {
 		t.Fatalf("%q", c)
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/decision ./internal/factory/narrate ./internal/factory/evidence ./internal/factory/policyview ./internal/factory/reconciler -count=1`
Expected:

```text
decision/decision_test.go:155:4: r.At undefined (type Rows has no field or method At)
decision/decision_test.go:177:14: undefined: Entries
narrate/fold_test.go:126:36: undefined: maxDecisionComment
--- FAIL: TestTheLastDecisionOfACommentCounts
    evidence_test.go:159: held last: {MergedUnchanged:1 … Refused:1 …}
--- FAIL: TestDecisionsTimelineOfACommentKeptUpToDate
--- FAIL: TestTheAdoptedLifecycle/twenty_heads_judged_alike_leave_one_decision_comment
    adopt_lifecycle_test.go:151: 20 comments: …
```

- [ ] **Step 3: Read a comment as a list of decisions, and date each one**

Create `internal/factory/decision/comment.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package decision

import "regexp"

// Entry is one decision as its comment holds it: a record per policy, the deciding one's first,
// then the event marker of the narration that carried them ("" when none closes them).
type Entry struct {
	Records []string
	Event   string
}

var markers = regexp.MustCompile(`<!-- agent-factory(-decision)? [^\n]*?-->`)

// Entries are a comment's decisions, oldest first. A comment kept up to date holds several, and
// its last one is the current decision.
func Entries(body string) []Entry {
	var out []Entry
	var e Entry
	for _, m := range markers.FindAllStringSubmatch(body, -1) {
		if m[1] != "" {
			e.Records = append(e.Records, m[0])
			continue
		}
		if len(e.Records) > 0 {
			e.Event = m[0]
			out, e = append(out, e), Entry{}
		}
	}
	if len(e.Records) > 0 {
		out = append(out, e)
	}
	return out
}
```

```diff
--- a/internal/factory/decision/decision.go
+++ b/internal/factory/decision/decision.go
@@ -10,2 +10,3 @@ import (
 	"strconv"
+	"time"
 )
@@ -55,2 +56,4 @@ type Rows struct {
 	Reuse string
+	// At is when the decision was made: a comment kept up to date holds several. Zero prints nothing.
+	At time.Time
 }
@@ -91,2 +94,5 @@ func Marker(head, class, verdict, reason string, r Rows) string {
 	}
+	if !r.At.IsZero() {
+		dual += " at=" + r.At.UTC().Format(time.RFC3339)
+	}
 	return fmt.Sprintf("<!-- agent-factory-decision head=%s class=%s decision=%s:%s files=%s/%d lines=%s/%d shape=%s holdout=%s oracle=%s age=%s evidence=%s paused=%s capped=%s%s reviewer=%s -->",
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -570,2 +570,3 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 	}
+	d.Rows.At = r.Now()
 	reason := cmp.Or(d.Reason, "armed")
@@ -582,2 +583,3 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 		r.recordVersion(cfg, t, p, sh.Name, &sh.Rows)
+		sh.Rows.At = r.Now()
 		if sh.Reason == "shadow_would_arm" {
```

- [ ] **Step 4: Write over the newest decision comment**

A person who becomes needed gets a new comment: GitHub notifies nobody of an edit.

Create `internal/factory/narrate/fold.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
)

// maxDecisionComment bounds a decision comment under GitHub's 65,536 characters: past it the oldest
// decisions go.
const maxDecisionComment = 60000

var (
	asks       = regexp.MustCompile(`event=(would-arm|human-[a-z_]+)-[0-9]+`)
	recordHead = regexp.MustCompile(`head=([^ ]+) class=([^ ]+) decision=[a-z_]+:([a-z_]+) (?:.* at=([^ ]+))?`)
)

// decisionComment is the factory's newest decision comment among cs, which are newest first, when
// next may be written over it. It is nil when next holds no decision, when there is no such comment,
// and when next needs a person and the comment did not, or for another reason: GitHub notifies
// nobody of an edit.
func decisionComment(cs []forge.Comment, login, next string) *forge.Comment {
	now := decision.Entries(next)
	i := slices.IndexFunc(cs, func(c forge.Comment) bool {
		return strings.EqualFold(c.Author, login) && len(decision.Entries(c.Body)) > 0
	})
	if len(now) == 0 || i < 0 {
		return nil
	}
	held := decision.Entries(cs[i].Body)
	needs, needed := asks.FindStringSubmatch(now[0].Event), asks.FindStringSubmatch(held[len(held)-1].Event)
	if needs != nil && (needed == nil || needed[1] != needs[1]) {
		return nil
	}
	return &cs[i]
}

// foldDecision is held, a decision comment, brought up to date with next: next's words, then held's
// decisions behind a fold, oldest first, then next's records, so the last record of a policy is its
// newest. Past maxDecisionComment the oldest decisions go, never one that holds a policy's last record.
func foldDecision(held, next string) string {
	text, _, _ := strings.Cut(next, "<!-- agent-factory-decision ")
	text = strings.TrimSpace(text)
	all := append(decision.Entries(held), decision.Entries(next)...)
	for {
		body := decisionBody(text, all)
		if len(body) <= maxDecisionComment {
			return body
		}
		last := map[string]int{}
		for i, e := range all {
			for _, r := range e.Records {
				last[policyOf(r)] = i
			}
		}
		drop := -1
		for i, e := range all {
			if !slices.ContainsFunc(e.Records, func(r string) bool { return last[policyOf(r)] == i }) {
				drop = i
				break
			}
		}
		if drop < 0 {
			return body
		}
		all = slices.Delete(all, drop, drop+1)
	}
}

func policyOf(rec string) string {
	if m := recordHead.FindStringSubmatch(rec); m != nil {
		return m[2]
	}
	return ""
}

func decisionBody(text string, all []decision.Entry) string {
	var b strings.Builder
	b.WriteString(text)
	// Each marker has a line of its own: a reader's pattern ends at the line.
	marks := func(e decision.Entry, sep string) {
		for _, m := range append(slices.Clone(e.Records), e.Event) {
			b.WriteString(sep + m)
		}
	}
	earlier, now := all[:len(all)-1], all[len(all)-1]
	if len(earlier) > 0 {
		b.WriteString("\n\n<details><summary>Earlier decisions</summary>\n")
		for _, e := range earlier {
			b.WriteString("\n- " + earlierDecision(e))
			marks(e, "\n  ")
		}
		b.WriteString("\n\n</details>")
	}
	marks(now, "\n\n")
	return b.String()
}

// earlierDecision is e in one line: when, on which head, and why.
func earlierDecision(e decision.Entry) string {
	m := recordHead.FindStringSubmatch(e.Records[0])
	if m == nil {
		return "unreadable"
	}
	head, reason := m[1][:min(len(m[1]), 7)], m[3]
	if h := asks.FindStringSubmatch(e.Event); h != nil { // a hand-off's reason is its event's
		if r, ok := strings.CutPrefix(h[1], "human-"); ok {
			reason = r
		}
	}
	line := "`" + head + "`: " + Reason(reason)
	if at, err := time.Parse(time.RFC3339, m[4]); err == nil {
		line = at.Format("2 January 15:04 UTC") + ", " + line
	}
	return line
}
```

```diff
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -65,2 +65,7 @@ type commentPoster interface {
 
+// commentEditor is a forge that can bring a comment up to date.
+type commentEditor interface {
+	EditComment(ctx context.Context, id int64, body string) error
+}
+
 // commenter is the full comment recovery contract narration can use.
@@ -70,3 +75,3 @@ type commenter interface {
 	CommentWithID(ctx context.Context, number int, body string) (int64, error)
-	EditComment(ctx context.Context, id int64, body string) error
+	commentEditor
 }
@@ -89,3 +94,4 @@ func Marker(scope, key string) string {
 // PostOnce posts e on issue or PR number unless one of its recent comments (the forge's last 50)
-// by the factory already carries e's marker.
+// by the factory already carries e's marker. A merge decision is written over the newest decision
+// comment when decisionComment allows it; one GitHub refuses to edit gets a new comment.
 func (n Narrator) PostOnce(ctx context.Context, number int, scope string, e Event) error {
@@ -104,3 +110,16 @@ func (n Narrator) PostOnce(ctx context.Context, number int, scope string, e Even
 	}
-	if err := n.Forge.Comment(ctx, number, e.Body+"\n\n"+marker); err != nil {
+	body := e.Body + "\n\n" + marker
+	if held := decisionComment(cs, n.Login, body); held != nil {
+		if f, ok := n.Forge.(commentEditor); ok {
+			err := f.EditComment(ctx, held.ID, foldDecision(held.Body, body))
+			var refused *forge.PermanentError
+			if err == nil {
+				return nil
+			}
+			if !errors.As(err, &refused) {
+				return fmt.Errorf("narrate: %w", err)
+			}
+		}
+	}
+	if err := n.Forge.Comment(ctx, number, body); err != nil {
 		return fmt.Errorf("narrate: %w", err)
```

- [ ] **Step 5: Teach the readers**

```diff
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -25,2 +25,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/decision"
 	"github.com/Smana/maku/internal/factory/mergepolicy"
@@ -205,5 +206,7 @@ func own(p PR, factory string, re *regexp.Regexp) []Comment {
 type classRecord struct {
-	comment Comment
-	marker  string
-	match   []string
+	marker string
+	match  []string
+	// event is the marker of the narration that carried the decision, on its deciding policy's
+	// record only.
+	event string
 }
@@ -224,4 +227,12 @@ func records(p PR, factory string) []*classRecord {
 	for _, c := range own(p, factory, record) {
-		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
-			out = append(out, &classRecord{comment: c, marker: m[0], match: m})
+		for _, e := range decision.Entries(c.Body) {
+			for i, r := range e.Records {
+				if m := record.FindStringSubmatch(r); m != nil {
+					cr := &classRecord{marker: m[0], match: m}
+					if i == 0 {
+						cr.event = e.Event
+					}
+					out = append(out, cr)
+				}
+			}
 		}
@@ -528,6 +539,4 @@ func (t *ShadowTally) strictness(p PR, class string, l Logins) {
 	verdict, reason := m[3], m[4]
-	if first := record.FindStringSubmatch(r.comment.Body); first != nil && first[2] == class {
-		if h := handOff.FindStringSubmatch(r.comment.Body); h != nil {
-			verdict, reason = "human", h[1]
-		}
+	if h := handOff.FindStringSubmatch(r.event); h != nil {
+		verdict, reason = "human", h[1]
 	}
--- a/internal/factory/policyview/timeline.go
+++ b/internal/factory/policyview/timeline.go
@@ -13,2 +13,3 @@ import (
 
+	"github.com/Smana/maku/internal/factory/decision"
 	"github.com/Smana/maku/internal/factory/meaning"
@@ -109,20 +110,22 @@ func Decisions(repository string, pr int, factory string, comments []Comment) Ti
 	for _, c := range comments {
-		m := record.FindStringSubmatch(c.Body)
-		if m == nil || !mine(c.Author) {
+		if !mine(c.Author) {
 			continue
 		}
-		d := Decision{At: c.At, Head: m[1], Class: m[2], Verdict: m[3], Reason: m[4],
-			CommentURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", repository, pr, c.ID),
-			PolicyURL:  "https://github.com/" + repository + "/commits/HEAD/.github"}
-		if h := event.FindStringSubmatch(c.Body); h != nil {
-			d.Verdict, d.Reason = "human", h[1]
+		for _, e := range decision.Entries(c.Body) {
+			m := record.FindStringSubmatch(e.Records[0]) // the deciding policy's
+			if m == nil {
+				continue
+			}
+			rows := fields(m[5])
+			d := Decision{At: decidedAt(rows, c.At), Head: m[1], Class: m[2], Verdict: m[3], Reason: m[4],
+				CommentURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", repository, pr, c.ID),
+				PolicyURL:  "https://github.com/" + repository + "/commits/HEAD/.github"}
+			if h := event.FindStringSubmatch(e.Event); h != nil {
+				d.Verdict, d.Reason = "human", h[1]
+			}
+			d.Steps, d.Revisions = steps(d, rows), revisions(rows)
+			d.PolicyGeneration, _ = strconv.ParseInt(rows["policygen"], 10, 64)
+			d.Signal = rows["signal"]
+			t.Decisions = append(t.Decisions, d)
 		}
-		rows := map[string]string{}
-		for _, f := range field.FindAllStringSubmatch(m[5], -1) {
-			rows[f[1]] = f[2]
-		}
-		d.Steps, d.Revisions = steps(d, rows), revisions(rows)
-		d.PolicyGeneration, _ = strconv.ParseInt(rows["policygen"], 10, 64)
-		d.Signal = rows["signal"]
-		t.Decisions = append(t.Decisions, d)
 	}
@@ -131,2 +134,20 @@ func Decisions(repository string, pr int, factory string, comments []Comment) Ti
 
+// fields are a record's key=value pairs.
+func fields(s string) map[string]string {
+	out := map[string]string{}
+	for _, f := range field.FindAllStringSubmatch(s, -1) {
+		out[f[1]] = f[2]
+	}
+	return out
+}
+
+// decidedAt is when the decision was made: its record's at=, or the comment's time for a record
+// from before a comment held several.
+func decidedAt(rows map[string]string, comment time.Time) time.Time {
+	if at, err := time.Parse(time.RFC3339, rows["at"]); err == nil {
+		return at
+	}
+	return comment
+}
+
 // steps walks the stages in order: each before the deciding one passed, that one refused, each
--- a/internal/factory/policyview/recent.go
+++ b/internal/factory/policyview/recent.go
@@ -67,11 +67,8 @@ func ReadRecent(repository, since, factory string, prs []evidence.PR) Recent {
 			for _, match := range record.FindAllStringSubmatch(comment.Body, -1) {
-				d := RecentDecision{At: comment.CreatedAt, PullRequest: pr.Number, Head: match[1], Outcome: match[3],
+				rows := fields(match[5])
+				d := RecentDecision{At: decidedAt(rows, comment.CreatedAt), PullRequest: pr.Number, Head: match[1], Outcome: match[3],
 					Policy: match[2], Reason: match[4], CommentURL: fmt.Sprintf("https://github.com/%s/pull/%d", repository, pr.Number)}
-				fields := map[string]string{}
-				for _, f := range field.FindAllStringSubmatch(match[5], -1) {
-					fields[f[1]] = f[2]
-				}
-				d.Rows = recentRows(fields)
-				d.Considered = fields["considered"]
-				d.Signal = fields["signal"]
+				d.Rows = recentRows(rows)
+				d.Considered = rows["considered"]
+				d.Signal = rows["signal"]
 				out.Decisions = append(out.Decisions, d)
```

- [ ] **Step 6: Update the pages**

```diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -302,0 +303,7 @@ that head: the evidence that the class would have merged nothing a person would
+**One comment, kept up to date.** The factory writes each new decision over its newest decision comment
+on the pull request: the text is the current decision, and the ones before it are listed under
+**Earlier decisions**, each with its hidden record. GitHub notifies nobody of an edit, so a decision
+that starts to need a person, or needs one for another reason, is a new comment, and that one is then
+kept up to date. The last record of a policy in the thread is the one that counts. Past 60,000
+characters the oldest decisions are dropped, never a policy's last record.
+
@@ -325,0 +333 @@ or `ci_cancelled` starts a fix run or a re-run instead, and posts no record:
+| `at=` | When the decision was made, in UTC. A record without it is as old as its comment |
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -142,0 +143,5 @@ status field only, but an older CRD drops what the factory writes there.
+- **A pull request keeps one merge decision comment.** The factory edits its newest one instead of
+  posting one per commit, and posts a new one only when a person becomes needed, or for another reason.
+  The older decisions stay in it, folded. A script of yours that reads `agent-factory-decision` records
+  reads every record of a comment, and takes a policy's last one; each now carries `at=`, when it was
+  decided. Comments written before the upgrade stay valid evidence.
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -43,0 +44,2 @@ An issue task also has one live **Factory status** comment, created by the recon
+A merge decision edits the factory's newest decision comment on the pull request, and is a new comment only when it starts to need a person or needs one for another reason ([one comment, kept up to date]({{< relref "/docs/concepts/factory.md#the-merge-gate" >}})).
+
```

- [ ] **Step 7: Run the packages and commit**

Run: `go test ./internal/factory/decision ./internal/factory/narrate ./internal/factory/evidence ./internal/factory/policyview ./internal/factory/reconciler -count=1`, then `bash scripts/public-record_test.sh`
Expected: `ok` five times, and `==> public-record_test: ok`

```bash
git add internal website
git commit -m "feat(factory): keep one merge decision comment up to date"
```

---

## Acceptance, and what proves it

| # | Spec's acceptance | Test |
|---|---|---|
| 1 | Twenty approved merges give `agreed=20`; at another commit, none | `TestApprovedMergesAreAgreement` (Task 4) |
| 2 | An approval before the gate's first decision leaves a record per shadow policy, in the same reconcile | `TestAnApprovedMergeIsJudgedByEveryShadowPolicy` (Task 5) |
| 3 | Five agreed, a revert: `0 of 5`, named. Five more: eligible | `TestTheCountRestartsAfterAWrongCall` (Task 4); `TestAWrongCallIsNamed`, `TestProgress` (Task 6) |
| 4 | A request for changes restarts the count, a closed duplicate does not | `TestSharedExamples`, `TestAnOpenPullRequestsRequestForChangesCounts` (Task 4) |
| 5 | Twenty agreed, a `description` edit, a restart: 20 | `TestEvidenceSurvivesARestartUnderAKnownVersion` (Task 3) |
| 6 | `shadow`, `live` by hand, one line tighter: shadow; and across a restart with an invalid file | `TestOnlyAProvenVersionIsServedLive`, `TestAPolicyRelaxedDuringARestartDemotesALiveBinding` (Task 2) |
| 7 | Removing `requires` or lowering `evidence` demotes | `TestDroppingAStageOrLoweringEvidenceDemotesALiveBinding`, `TestEveryPolicyFieldIsCompared` (Task 1) |
| 8 | After a closed promotion, a new one opens | `TestOpenReusesAnOpenPromotionOnly` (Task 9) |
| 9 | A native revert counts for the breaker | `TestGitHubsOwnRevertTripsTheBreaker`, `TestGitHubsOwnRevertIsSeenWhileTheFactoryRuns` (Task 10) |
| 10 | Twenty heads, one comment, twenty records | `TestTheAdoptedLifecycle/twenty_heads_judged_alike_leave_one_decision_comment` (Task 12) |
| 11 | Both counters agree on every shared example | `TestSharedExamples` (Task 4), `scripts/public-record_test.sh` (Task 7) |

| Small fix | Test |
|---|---|
| A non-ASCII character before `mode:` | `TestProposeAfterNonASCII` (Task 11) |
| The printed `gh pr create` command | `TestOpenWithoutGitOpsPrintsAShellSafeCommand` (Task 9) |
| A truncated label history | `TestATruncatedLabelHistoryHidesNoRevert` (Task 10) |
| The exception form's minimum | `web/test/class-card.test.ts` (Task 11) |
