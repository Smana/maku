# Live prose audit: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A live prose policy asks a maintainer about one merge in five, a maintainer can call any merge wrong at any time, and nothing unchecked merges alone outside that audit.

**Architecture:** GitHub labels are the whole ledger, as for the daily caps: `factory/audit:<policy>` marks a question, `factory/wrong` marks a wrong call, and the count is the policy's `factory/auto-merged:<policy>` merges since the last answered question. One function in the reconciler, `audited`, has the last word on every merge a policy makes alone. The breaker, the evidence, the operator's tally and the public record all read the same two labels.

**Tech Stack:** Go, controller-gen, Python 3 (standard library), bash and jq, TypeScript (one list of reasons and the built bundle), Hugo.

**Spec:** [2026-11-26-merge-policy-correctness-signals-design.md](../specs/2026-11-26-merge-policy-correctness-signals-design.md), sections [CS4](../specs/2026-11-26-merge-policy-correctness-signals-design.md#cs4-live-prose-is-audited), [CS2](../specs/2026-11-26-merge-policy-correctness-signals-design.md#cs2-an-unchecked-policy-does-not-go-live) (only what lets the gate act on "unchecked") and [CS6](../specs/2026-11-26-merge-policy-correctness-signals-design.md#cs6-the-ledger-stays-open) (only `factory/wrong` and `maku policy wrong`). Owner decision of 2026-12-23: the audit is prose only, exactly as approved, and no prose policy goes live before it ships.

**Starts from:** [the record fixes](2026-12-23-record-fixes-and-compare-plan.md), [measured error rates](2026-12-23-measured-error-rates-plan.md) and [the rendered-update proof](2026-12-23-rendered-update-proof-plan.md), all three merged. Every diff below is cut on top of them and applies as written, with plain `git apply`, in the order of the tasks.

**Merges after:** the rendered-update proof. That plan and this one change 19 files in common, among them `reconciler/merge.go`, `evidence/evidence.go`, `meaning/{sentence,signal}.go` and the policy pages.

## Global Constraints

- One pull request on `Smana/maku`, branch `feat/live-prose-audit`. Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **The tasks ship together.** After Task 1 alone, a live prose policy would still merge without an audit. Never release a build that has Task 1 and not Task 4.
- **No live binding of a prose policy is merged in any repository before this pull request is released** and the factory runs it.
- Nothing turns the audit off: `mergeGuardrails.auditEvery` is 2 to 10, and 0 or absent means 5.
- A read or a write GitHub refuses merges nothing. The pass returns the error and tries again.
- A label counts only when the merger App or a maintainer with write access put it.
- A maintainer's reason is untrusted text: it goes through `sanitize.Inert`, is cut at 300 characters, and never reaches a log.
- Policy pages say *agreed* and *quiet*, never "clean" or "healthy". Reader pages link through `{{< relref >}}` and carry no design ids and no cluster names. One exception: the section of `use/automation/merge-policies.md` that the web UI copies uses full URLs.
- Never run a command with `HOME=...` or `env -i`. Heavy Go suites run one at a time. `task check` and `task site:check` exit 0 before the pull request.
- No migration, no new RBAC, no new GitHub App permission.

## Verified before planning

The change was built in a scratch worktree, then cut into the tasks below and replayed on a second worktree that holds the three plans before it (scratch commit `14385930`). For Tasks 1 to 7 the tests were applied first and failed, then the code was applied and they passed. The replay ended on exactly the prototype's files.

Line numbers are those of the code with the three earlier plans applied.

| Question | Answer |
|---|---|
| Does any code enforce the audit today? | No. `meaning.InForce` is empty (`internal/factory/meaning/sentence.go:25`), and nothing outside `internal/factory/meaning` names an audit or `factory/wrong`, except a test that refuses the words |
| Is "nothing checks the meaning" already a fact? | Yes: `meaning.Of` returns `None` (`meaning/signal.go:37`), and `Prose` reads the approved closed list of suffixes (`signal.go:56`) |
| What happens to a live binding that is refused? | It keeps its last resolved class, or serves nothing after a restart (`mergepolicy/watch.go:241`, `:281`). The spec expects shadow: see deviation 1 |
| Can the count survive a lost cluster? | Yes. `factory/auto-merged:<policy>` is on GitHub (`reconciler/ledger.go:22`), and `PullsWithLabel` returns the newest 100 in every state (`forge/github.go:920`) |
| Who may put a label? | `trustedLabel` already accepts the merger, or a maintainer with write access, and fails closed (`ledger.go:303`) |
| Would an unanswered audit close itself? | Yes, today: `remind` closes a quiet pull request after 14 days (`watch.go:754`, `reconciler.go:207`). Task 5 stops that |
| Does the breaker count a wrong call by default? | No. `maxFollowUps` is 0 by default, and 0 counts nothing (`merge.go:1779`). See deviation 2 |
| Does the poller see a label on a merged pull request? | Only `factory/revert`: every other label is listed on open ones (`forge/github.go:191`) |
| Is an audit merged on a maintainer's approval counted twice? | No. It gives `Agreement` 1 and `Outcome` 0, though it carries `factory/audit:`, `factory/auto-merged:` and `factory/approved-merge` (`TestAuditsAndWrongCallsAreEvidence`) |
| Is an approved audit asked about again? | No (`TestAnApprovedAuditMerges`). The gate decides an approval under the name `review`, never the policy's. The explicit `maintainer_approved` check in `audited` matters only for a policy named `review` |
| Does the rendered-update proof change what counts as unchecked? | No. A proof strengthens a version shape, which is already a signal (`meaning/signal.go:21`). A live version update without the proof it needs is refused when its binding resolves (`config/binding.go:323`), before `Serve` is asked. Prose has no proof |
| Is a "Report a wrong call" button nearly free? | **No.** The web page has no action of this kind to copy: a drill is a CLI verb and a label there too. The broker route of Task 3 is the one a button would call |

| Check | Result |
|---|---|
| `go test` on every package of `internal`, `cmd` and `api` except `internal/store` | 127 packages pass. The store is not touched |
| `go test -race` on the audit, wrong-call, breaker, re-entry and proof tests of `reconciler` | Pass |
| `go test -race` on `intake`, `evidence`, `promote`, `meaning` and `narrate` | Pass, before the rendered-update proof was added under this change |
| golangci-lint on `internal`, `cmd`, `api` and `hack` | 0 issues |
| `scripts/public-record_test.sh`, `scripts/shadow-merge-tally_test.sh`, shellcheck | Pass |
| `tsc`, and the web suite | 97 files, 2180 passed, 9 skipped |
| `hack/docs.sh`, `hack/claims.sh`, `hack/vocabulary.sh`, `hack/names.sh`, `hack/slackdeps.sh` | Pass |
| Eight faults put in the code on purpose, such as "a stranger's label is trusted" or "the closed audits are dropped" | Each one fails a test. Tried before the rendered-update proof was added |
| Every diff of this document, extracted and applied with plain `git apply` on a clean checkout of the three earlier plans | All apply. The result is the tested code, except the four generated files |
| **Not run** | `task check` and `task site:check` as a whole, and anything against real GitHub. The first live question will be the first real one |

## Spec deviations

The approved design is not edited. Each row is a place where it was silent, or where following it to the letter would not have worked.

| # | The design says | This plan does | Why |
|---|---|---|---|
| 1 | CS2: a refused binding "falls to shadow" | The binding is **served in shadow and reports `Unchecked`** | In the code, a refused binding keeps its last class, which could be live |
| 2 | CS6: a wrong call counts against `maxFollowUps`, "no new knob" | For an audited policy, a wrong call counts **even when `maxFollowUps` is 0**. Other policies follow the setting | 0 is the default and counts nothing: a disagreement would have paused nothing |
| 3 | CS4: "at most 8 unchecked merges", counted "since the last audit" | The count restarts when the question was **asked**, not when it was answered | Four before the question and four while it waits make the approved 8. Counting from the answer would allow more |
| 4 | "Same merged-unchanged test" as shadow | The head compared is the one of the **first** question, not the newest record | A push after the question would otherwise become the new reference, and decision 8 calls any change a wrong call |
| 5 | A code named `audit_disagreed` | The two labels say it: `factory/audit:<policy>` with `factory/wrong` | One ledger, readable on GitHub, no second vocabulary |
| 6 | Silent on stale closing | Maku **never closes** an audited pull request as stale | Its own close would read as a maintainer's disagreement |
| 7 | Silent on what waits as `audit_pending` | It returns by itself once the audit is answered, only with `merge.approveToMerge` | The existing rule for `auto_merge_cap` and `class_paused` |
| 8 | "The gate checks each changed file's extension again" | A new reason, `unchecked_change` | A maintainer needs to see why it stopped |
| 9 | The audit is one of the gate's rules | It runs **after** `DecideArm`, not in it. `simulate`, `explain` and `backtest` still say what the policy would do, not whether this one is the fifth | The count needs GitHub reads, and `DecideArm` is a pure function |
| 10 | Narration on the control issue and the room | On the pull request and the control issue | A room is often sealed when a wrong call arrives |
| 11 | CS7's card lines ("Next audit in 3") and the decision page's button | **Not built** | Out of the directive, and the button is not nearly free |
| 12 | Silent | A wrong call counts at once, without waiting for `followUpWindow` | It is a person's answer: there is nothing left to wait for |

## What the evidence and the public record must read

Task 6 and Task 7 make these edits. The three earlier plans need no change.

| Fact | Labels and marker | Evidence (Go) | `public-record.py` | `shadow-merge-tally.sh` |
|---|---|---|---|---|
| **Audit asked** | Label `factory/audit:<policy>`, and the factory's comment marker `agent-factory-decision head=<commit> class=<policy> decision=human:audit_sample …`. The **first** such marker holds the judged commit | `judgedRecord` | `AUDITED`, in `decided` | Both modes |
| **Audit agreement** | Merged at that commit, by a maintainer or by the merger on an approval of it (`factory/approved-merge`), **without** `factory/wrong` | `Agreement.Right`. Never `Outcome` | `agreed` | `merged_unchanged` |
| **Audit disagreement** | `factory/audit:<policy>` **and** `factory/wrong`, merged at another commit or closed without a merge | `Agreement.Wrong`, `OutcomeTally.Bad` and `.Wrong` | `changed` | `changed`; a closed one with `--outcomes` only, as `wrong` |
| **No answer** | `factory/audit:<policy>`, open; or closed with `factory/stale` | Not counted | Not counted | Not counted |
| **Wrong call on a merge a policy made alone** | `factory/wrong` with `factory/auto-merged:<policy>` | `OutcomeTally.Bad` and `.Wrong`, `Outcome.Wrong`; never in `Silent`, so `Recover` posts nothing on it | `bad`, even over a `healthy` verdict | `--outcomes`, reason `wrong` |

- A closed audit is not a merged pull request: it needs its own search, `is:closed is:unmerged`.
- The comment marker `event=wrong-<number>` is for people. No reader depends on it.
- A label nobody trusted put is taken off by the poller at its next pass. Until then the evidence and the scripts see it; the breaker does not, because it checks who put it.
- A maintainer who removes `factory/wrong` takes the call back, everywhere.

## Files

| File | Responsibility |
|---|---|
| `internal/factory/meaning/signal.go` | `Unchecked`, `ProsePath`, `Serve`: what may be served live |
| `internal/factory/{resources,mergepolicy,policyview}` | Every place that resolves a binding calls `Serve` |
| `internal/factory/reconciler/audit.go` (new) | The question, the count, the answer |
| `internal/factory/reconciler/ledger.go` | `WrongLabel`, who put a label and when, the wrong calls of the breaker |
| `internal/factory/reconciler/{merge,watch,implement}.go` | Where the audit meets the gate, the reminder and the end of a pull request |
| `internal/factory/intake/issues.go` | Reads `factory/wrong`, says it once, removes a stranger's |
| `internal/factory/narrate/narrate.go` | Every sentence a maintainer reads about an audit or a wrong call |
| `internal/factory/config/mergepolicy.go` | `mergeGuardrails.auditEvery` |
| `internal/factory/promote/promote.go`, `api/`, `internal/humanapi/`, `internal/maku/`, `internal/app/` | `maku policy wrong`, from the command to the label |
| `internal/factory/evidence/`, `forge/records.go` | What counts as agreement, disagreement and wrong call |
| `scripts/public-record.py`, `scripts/shadow-merge-tally.sh` | The same rules for the public record and the operator |

---

### Task 1: "Unchecked" is a fact the gate can act on

**Files:**
- Modify: `internal/factory/config/binding.go`, `internal/factory/meaning/{signal,sentence,input}.go`, `internal/factory/resources/bindings.go`, `internal/factory/mergepolicy/{resolve,watch}.go`, `internal/factory/policyview/bindings.go`
- Test: `internal/factory/meaning/serve_test.go` (new), `internal/factory/meaning/progress_test.go`, `internal/factory/mergepolicy/bindings_watch_test.go`, `internal/factory/resources/bindings_test.go`, `internal/factory/policyview/bindings_test.go`

**Interfaces:**
- Consumes: `meaning.Of(name string, cl config.Class) Signal`, `meaning.Prose(cl config.Class) bool`, `config.BindingRefusal{Reason, Message string}`
- Produces:
  - `config.ReasonUnchecked = "Unchecked"`
  - `meaning.Unchecked(name string, cl config.Class) bool`
  - `meaning.ProsePath(p string) bool`
  - `meaning.Serve(name string, cl config.Class) (config.Class, *config.BindingRefusal)`

Three places resolve a binding: the CRD resolver, the repository-file resolver, and the editor's preview. Each calls `Serve`, so none can serve live a policy that nothing checks and that is not prose.

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/meaning/serve_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package meaning_test

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
)

// CS2: a live binding of a policy nothing checks, and that is not prose, is served in shadow with
// the reason its status shows. Everything else is served as written.
func TestServe(t *testing.T) {
	live := func(files ...string) config.Class { return config.Class{Live: true, AllowedFiles: files} }
	with := func(cl config.Class, f func(*config.Class)) config.Class { f(&cl); return cl }
	for name, tc := range map[string]struct {
		policy string
		cl     config.Class
		held   bool
	}{
		"prose":                     {"docs", live(`^docs/.+\.md$`), false},
		"prose by the binding":      {"docs", with(live(`^docs/`), func(c *config.Class) { c.NarrowedFiles = []string{`^docs/.+\.mdx?$`} }), false},
		"code":                      {"alert-rules", live(`^observability/.+\.ya?ml$`), true},
		"prose and code":            {"docs", live(`\.md$`, `\.go$`), true},
		"no files named":            {"anything", live(), true},
		"a diff shape":              {"links", with(live(), func(c *config.Class) { c.DiffShape = "links-only" }), false},
		"a built-in shape":          {"docs-links", live(), false},
		"a plan and tests":          {"feature", with(live(`\.go$`), func(c *config.Class) { c.Requires = []string{"plan", "tests"} }), false},
		"already in shadow":         {"alert-rules", config.Class{Shadow: true, AllowedFiles: []string{`\.yaml$`}}, false},
		"the factory's own reverts": {"revert", live(), false},
	} {
		t.Run(name, func(t *testing.T) {
			got, held := meaning.Serve(tc.policy, tc.cl)
			if (held != nil) != tc.held || got.Live != (tc.cl.Live && !tc.held) || got.Shadow != (tc.cl.Shadow || tc.held) {
				t.Fatalf("%+v %+v", got, held)
			}
			if held != nil && held.Reason != config.ReasonUnchecked {
				t.Fatalf("%+v", held)
			}
		})
	}
}

func TestProsePath(t *testing.T) {
	for p, want := range map[string]bool{"docs/a.md": true, "a.mdx": true, "a.rst": true, "notes.txt": true, "a.adoc": true,
		"docs/conf.py": false, "Makefile": false, "a.md.go": false, "docs/a.MD": false} {
		if got := meaning.ProsePath(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
}
````

````diff
diff --git a/internal/factory/meaning/progress_test.go b/internal/factory/meaning/progress_test.go
--- a/internal/factory/meaning/progress_test.go
+++ b/internal/factory/meaning/progress_test.go
@@ -36,7 +36,7 @@ func TestUncountedBlocker(t *testing.T) {
 		{"below_minimum", "Needs more decisions you agree with.", true},
 		{"bad_outcome", "Wrong calls among its recent merges.", true},
 		{"no_drill", "No rollback drill on this repository yet.", true},
-		{"Unchecked", "Unchecked.", false},
+		{"Unchecked", "Nothing checks what these changes mean, so this policy cannot merge alone.", true},
 		{"x_y", "x y.", false},
 	} {
 		t.Run(tc.code, func(t *testing.T) {
@@ -55,7 +55,7 @@ func TestBlocker(t *testing.T) {
 		"below_minimum": "Needs 13 more decisions you agree with.",
 		"bad_outcome":   "1 wrong call among its recent merges.",
 		"no_drill":      "No rollback drill on this repository yet.",
-		"Unchecked":     "Unchecked.", // plan 1: the factory never emits it, and no word promises the rule
+		"Unchecked":     "Unchecked.", // no word promises a rule that is not in force
 		"x_y":           "x y.",
 	} {
 		if says, _ := meaning.Blocker(code, c, meaning.Rules{}); says != want {
diff --git a/internal/factory/mergepolicy/bindings_watch_test.go b/internal/factory/mergepolicy/bindings_watch_test.go
--- a/internal/factory/mergepolicy/bindings_watch_test.go
+++ b/internal/factory/mergepolicy/bindings_watch_test.go
@@ -191,18 +191,18 @@ func TestARefusedFileBindingIsIsolated(t *testing.T) {
 // in shadow, though the file did not change.
 func TestAPolicyRelaxationDemotesALiveBinding(t *testing.T) {
 	w, r, src := boundAuthorityRig()
-	src.c.Policies["paths"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$"}}}, Generation: 1}
+	src.c.Policies["paths"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`}}}, Generation: 1}
 	body := []byte(bindingFile + "  - {name: paths, mode: live}\n")
 	w.Observe(t.Context(), "o/r", body)
 	if s, err := w.Authority("o/r"); err != nil || !s.Classes["paths"].Class.Live {
 		t.Fatalf("%v %+v", err, s.Classes["paths"])
 	}
-	republish(w, src, "two", "paths", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$"}, MaxModifiedLines: 9}})
+	republish(w, src, "two", "paths", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`}, MaxModifiedLines: 9}})
 	w.Observe(t.Context(), "o/r", body)
 	if s, _ := w.Authority("o/r"); !s.Classes["paths"].Class.Live {
 		t.Fatal("a tightening stays live")
 	}
-	republish(w, src, "three", "paths", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$", "^b/.+$"}}})
+	republish(w, src, "three", "paths", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`, `^b/.+\.md$`}}})
 	w.Observe(t.Context(), "o/r", body)
 	s, err := w.Authority("o/r")
 	if err != nil {
@@ -219,6 +219,21 @@ func TestAPolicyRelaxationDemotesALiveBinding(t *testing.T) {
 	}
 }
 
+// Correctness signals CS2: a file that binds live a policy nothing checks, and that is not prose, has
+// it served in shadow, not dropped and not at a last resolved class.
+func TestALiveUncheckedFileBindingRunsInShadow(t *testing.T) {
+	w, _, src := boundAuthorityRig()
+	src.c.Policies["paths"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{"^a/.+$"}}}, Generation: 1}
+	w.Observe(t.Context(), "o/r", []byte(bindingFile+"  - {name: paths, mode: live}\n"))
+	s, err := w.Authority("o/r")
+	if err != nil {
+		t.Fatal(err)
+	}
+	if cl := s.Classes["paths"].Class; cl.Live || !cl.Shadow || s.Refused["paths"].Reason != config.ReasonUnchecked {
+		t.Fatalf("%+v %+v", cl, s.Refused["paths"])
+	}
+}
+
 // B11: one class's structural change, on resolved classes.
 func TestClassChange(t *testing.T) {
 	base := config.Class{Live: true, AllowedFiles: []string{"^a/.+$"}, MaxModifiedLines: 10, ModifyOnly: true}
@@ -257,6 +272,10 @@ func TestStructuralBetweenBindingFiles(t *testing.T) {
 	if err != nil {
 		t.Fatal(err)
 	}
+	if _, err := Structural(old, next, rc, c); err == nil || !strings.Contains(err.Error(), config.ReasonUnchecked) {
+		t.Fatalf("a live binding nothing checks: %v", err) // CS2
+	}
+	c.Policies["alert-rules"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: config.MergeClass{MaxModifiedLines: 40, Requires: []string{"plan", "tests"}}}, Generation: 3}
 	ch, err := Structural(old, next, rc, c)
 	if err != nil {
 		t.Fatal(err)
diff --git a/internal/factory/policyview/bindings_test.go b/internal/factory/policyview/bindings_test.go
--- a/internal/factory/policyview/bindings_test.go
+++ b/internal/factory/policyview/bindings_test.go
@@ -94,6 +94,16 @@ func TestBindingPreview(t *testing.T) {
 		t.Fatalf("docs promoted: %+v", b)
 	}
 
+	// Correctness signals CS2: raised live, a policy nothing checks that is not prose stays in shadow.
+	docs := cfg.Policies["docs"]
+	code := docs
+	code.Spec.AllowedFiles = []string{`^observability/.+\.yaml$`}
+	cfg.Policies["docs"] = code
+	if b := CheckBindings(cfg, rc, rep, live).Bindings[2]; !b.Resolves || b.Reason != config.ReasonUnchecked {
+		t.Fatalf("an unchecked policy raised live: %+v", b)
+	}
+	cfg.Policies["docs"] = docs
+
 	dropped := []config.Binding{rc.Bindings[0], rc.Bindings[2]}
 	if pv := CheckBindings(cfg, rc, rep, dropped); !pv.Valid || len(pv.Errors) != 0 {
 		t.Fatalf("an optional policy can be dropped: %+v", pv)
diff --git a/internal/factory/resources/bindings_test.go b/internal/factory/resources/bindings_test.go
--- a/internal/factory/resources/bindings_test.go
+++ b/internal/factory/resources/bindings_test.go
@@ -136,6 +136,38 @@ maxPerDay: 1
 	}
 }
 
+// Correctness signals CS2: a live binding of a policy nothing checks, and that is not prose, is
+// served in shadow with reason Unchecked; a prose one is served live, and audited by the gate.
+func TestALiveUncheckedBindingIsServedInShadow(t *testing.T) {
+	r, err := Assemble(file(t), append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, `
+- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
+- {name: revert, mode: shadow, holdoutChecks: [validate]}
+- {name: docs, mode: live, allowedFiles: ['^observability/.+\.ya?ml$'], holdoutChecks: [validate]}
+`)))
+	if err != nil {
+		t.Fatal(err)
+	}
+	b := binding(r, "ai-native-ref", "docs")
+	if b == nil || b.Accepted || !b.Served || b.Reason != config.ReasonUnchecked {
+		t.Fatalf("outcome %+v", b)
+	}
+	if cl := r.Config.RepositoryFor("Smana/ai-native-ref").Classes["docs"]; cl.Live || !cl.Shadow {
+		t.Fatalf("served %+v", cl)
+	}
+
+	r, err = Assemble(file(t), append(specPolicies(t), boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, `
+- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
+- {name: revert, mode: shadow, holdoutChecks: [validate]}
+- {name: docs, mode: live, allowedFiles: ['^docs/.+\.md$'], holdoutChecks: [validate]}
+`)))
+	if err != nil {
+		t.Fatal(err)
+	}
+	if b, cl := binding(r, "ai-native-ref", "docs"), r.Config.RepositoryFor("Smana/ai-native-ref").Classes["docs"]; !b.Accepted || !cl.Live {
+		t.Fatalf("prose: %+v %+v", b, cl)
+	}
+}
+
 // B9: dead-links at generation 4 watches Flux. ai-native-ref has no fluxSource, so its binding
 // alone is dropped (or keeps its last resolved class); runlore's serves generation 4.
 func TestBindingIsolation(t *testing.T) {
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/meaning ./internal/factory/mergepolicy ./internal/factory/resources ./internal/factory/policyview`
Expected: FAIL to build, `undefined: config.ReasonUnchecked`, `undefined: meaning.Serve`, `undefined: meaning.ProsePath`.

- [ ] **Step 3: Write the rule and call it wherever a binding is resolved**

````diff
diff --git a/internal/factory/config/binding.go b/internal/factory/config/binding.go
--- a/internal/factory/config/binding.go
+++ b/internal/factory/config/binding.go
@@ -44,6 +44,9 @@ const (
 	ReasonAmbiguousAdoption = "AmbiguousAdoption"
 	// ReasonUnbounded is an evaluated class with neither allowedFiles nor a diff shape (MR6).
 	ReasonUnbounded = "Unbounded"
+	// ReasonUnchecked is a live binding of a policy that nothing checks for meaning and that is not
+	// prose: it is served in shadow (correctness signals CS2, meaning.Serve).
+	ReasonUnchecked = "Unchecked"
 	ReasonInvalid   = "Invalid"
 )
 
diff --git a/internal/factory/meaning/input.go b/internal/factory/meaning/input.go
--- a/internal/factory/meaning/input.go
+++ b/internal/factory/meaning/input.go
@@ -36,7 +36,10 @@ func OfRepository(rc *config.Repository, name string) *Sentence {
 	return &s
 }
 
-// OfPolicy is the sentence of a policy read without a repository: its own fields, no mode.
+// OfPolicy is the sentence of a policy read without a repository: its own fields, no mode. One with
+// no allowedFiles leaves them to each binding, so whether it is prose is not known here.
 func OfPolicy(name string, spec config.PolicySpec) Sentence {
-	return Build(Input{Name: name, Class: spec.Class(), Rules: InForce})
+	rules := InForce
+	rules.UncheckedStaysShadow = rules.UncheckedStaysShadow && len(spec.AllowedFiles) > 0
+	return Build(Input{Name: name, Class: spec.Class(), Rules: rules})
 }
diff --git a/internal/factory/meaning/sentence.go b/internal/factory/meaning/sentence.go
--- a/internal/factory/meaning/sentence.go
+++ b/internal/factory/meaning/sentence.go
@@ -20,9 +20,9 @@ type Rules struct {
 	WrongLabel           bool
 }
 
-// InForce is the rules this build enforces: none yet, so no surface promises a rule the gate does
-// not apply. Each field turns on in the commit that enforces its rule.
-var InForce = Rules{}
+// InForce is the rules this build enforces, so no surface promises a rule the gate does not apply.
+// Each field turns on in the commit that enforces its rule.
+var InForce = Rules{UncheckedStaysShadow: true}
 
 // Input is one policy, or one repository's binding of it.
 type Input struct {
diff --git a/internal/factory/meaning/signal.go b/internal/factory/meaning/signal.go
--- a/internal/factory/meaning/signal.go
+++ b/internal/factory/meaning/signal.go
@@ -8,6 +8,7 @@ package meaning
 
 import (
 	"cmp"
+	"path"
 	"slices"
 	"strings"
 
@@ -71,6 +72,28 @@ func allProse(patterns []string) bool {
 // AllowedFiles and a binding's NarrowedFiles, so either list being all prose is enough.
 func Prose(cl config.Class) bool { return allProse(cl.AllowedFiles) || allProse(cl.NarrowedFiles) }
 
+// ProsePath reports whether one changed path is prose, by the extensions of proseSuffixes: the gate
+// asks it of each file of a live unchecked merge, whatever the policy's patterns said.
+func ProsePath(p string) bool {
+	return slices.Contains([]string{".md", ".mdx", ".rst", ".txt", ".adoc"}, path.Ext(p))
+}
+
+// Unchecked reports whether nothing judges what policy name's changes mean. The factory's own
+// reverts are never asked about: a revert restores content that was already on the branch.
+func Unchecked(name string, cl config.Class) bool { return name != "revert" && Of(name, cl) == None }
+
+// Serve is the class a resolved binding is served as (CS2). A live binding of a policy that nothing
+// checks for meaning, and that is not prose, is served in shadow with the refusal its status shows:
+// it keeps gathering agreed decisions and merges nothing alone. Every other class is cl itself.
+func Serve(name string, cl config.Class) (config.Class, *config.BindingRefusal) {
+	if !cl.Live || !Unchecked(name, cl) || Prose(cl) {
+		return cl, nil
+	}
+	cl.Live, cl.Shadow = false, true
+	return cl, &config.BindingRefusal{Reason: config.ReasonUnchecked, Message: "class " + name +
+		": nothing checks what these changes mean, so it is served in shadow; require a plan and tests, or a diffShape"}
+}
+
 // Record is the decision record's signal= value for a decision that held: "<signal>:ok", or "none"
 // when nothing judged the meaning. A contract policy's decision is contract:ok only when the task
 // ran under a contract, whose gate rows (2b, 2c) a decision that held has passed.
diff --git a/internal/factory/mergepolicy/resolve.go b/internal/factory/mergepolicy/resolve.go
--- a/internal/factory/mergepolicy/resolve.go
+++ b/internal/factory/mergepolicy/resolve.go
@@ -8,6 +8,7 @@ import (
 
 	"github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/meaning"
 )
 
 // Resolved is a binding's class as the gate would read it, with what the gate does not read yet.
@@ -103,6 +104,10 @@ func ResolveBindings(f *File, rc *config.Repository, c *config.Config) (map[stri
 				b.Name, other, cl.DiffShape)}
 			continue
 		}
+		cl, held := meaning.Serve(b.Name, cl)
+		if held != nil {
+			refused[b.Name] = *held // and served in shadow, below
+		}
 		served[b.Name] = cl
 		classes[b.Name] = resolvedOf(cl)
 		r := classes[b.Name]
diff --git a/internal/factory/mergepolicy/watch.go b/internal/factory/mergepolicy/watch.go
--- a/internal/factory/mergepolicy/watch.go
+++ b/internal/factory/mergepolicy/watch.go
@@ -281,6 +281,7 @@ func (w *Watch) evaluate(cfg *config.Config, rc *config.Repository, hash string,
 		refusal, refused := s.Refused[b.Name]
 		prior, ok := last[b.Name]
 		if config.Disabled(b.Mode) || !refused || !ok || refusal.Reason == config.ReasonAmbiguousAdoption ||
+			refusal.Reason == config.ReasonUnchecked || // already served, in shadow (CS2)
 			refusal.Reason == v1alpha1.ReasonMissingRef {
 			continue
 		}
diff --git a/internal/factory/policyview/bindings.go b/internal/factory/policyview/bindings.go
--- a/internal/factory/policyview/bindings.go
+++ b/internal/factory/policyview/bindings.go
@@ -106,6 +106,10 @@ func CheckBindings(cfg *config.Config, rc *config.Repository, rep evidence.Repor
 		case config.AmbiguousWithAny(cl, served):
 			r.Reason, r.Message = config.ReasonAmbiguousAdoption, "class "+b.Name+" adopts the pull requests another bound class adopts (B6)"
 		default:
+			cl, held := meaning.Serve(b.Name, cl)
+			if held != nil {
+				r.Reason, r.Message = held.Reason, held.Message
+			}
 			served[b.Name] = cl
 			was, ok := rc.Classes[b.Name]
 			r.Resolves = true
@@ -154,6 +158,10 @@ func CheckPolicy(cfg *config.Config, name string, spec config.PolicySpec, ns str
 		if cl, refused := config.Resolve(name, spec, b, ctx, rc.Merge); refused != nil {
 			ci.Reason = refused.Reason + ": " + refused.Message
 		} else {
+			cl, held := meaning.Serve(name, cl)
+			if held != nil {
+				ci.Reason = held.Reason + ": " + held.Message
+			}
 			was, ok := rc.Classes[name]
 			ci.Resolves = true
 			ci.Change, ci.Why = change(was, ok, cl)
diff --git a/internal/factory/resources/bindings.go b/internal/factory/resources/bindings.go
--- a/internal/factory/resources/bindings.go
+++ b/internal/factory/resources/bindings.go
@@ -11,6 +11,7 @@ import (
 
 	"github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
+	correctness "github.com/Smana/maku/internal/factory/meaning" // this package has a meaning of its own
 )
 
 // BindingKey names one binding: the Repository object's name and the policy's (the class's, B1).
@@ -159,6 +160,7 @@ func resolveBindings(r Object, mergeDefaults map[string]any, ctx config.PolicyCo
 
 	type entry struct {
 		out      config.BindingRefusal
+		held     *config.BindingRefusal // served, in shadow: the Unchecked refusal (CS2)
 		cl       config.Class
 		gen      int64
 		ok       bool
@@ -187,7 +189,8 @@ func resolveBindings(r Object, mergeDefaults map[string]any, ctx config.PolicyCo
 				entries[i].out = *refusal
 				break
 			}
-			entries[i].cl, entries[i].gen, entries[i].ok = cl, p.Generation, true
+			entries[i].cl, entries[i].held = correctness.Serve(b.Name, cl)
+			entries[i].gen, entries[i].ok = p.Generation, true
 		}
 	}
 	// B6, plan PR9: the later of two evaluated ambiguous adopted bindings is refused.
@@ -220,7 +223,10 @@ func resolveBindings(r Object, mergeDefaults map[string]any, ctx config.PolicyCo
 		case e.disabled:
 			o.Accepted = true
 		case e.ok:
-			o.Accepted, o.Served, o.PolicyGeneration = true, true, e.gen
+			o.Accepted, o.Served, o.PolicyGeneration = e.held == nil, true, e.gen
+			if e.held != nil {
+				o.Reason, o.Message = e.held.Reason, e.held.Message
+			}
 			if res.resolved == nil {
 				res.resolved = map[BindingKey]ResolvedClass{}
 			}
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/meaning ./internal/factory/mergepolicy ./internal/factory/resources ./internal/factory/policyview ./internal/factory/evidence ./internal/factory/promote ./internal/factory/api`
Expected: `ok` for the seven packages.

- [ ] **Step 5: Commit**

```bash
git add internal/factory
git commit -m "feat(merge-policy): serve a live policy that nothing checks in shadow"
```

---

### Task 2: `factory/wrong`, read by the poller and the breaker

**Files:**
- Modify: `internal/factory/forge/github.go`, `internal/factory/intake/issues.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reconciler/{ledger,merge}.go`
- Test: `internal/factory/reconciler/wrong_test.go`, `internal/factory/intake/wrong_test.go`, `internal/factory/narrate/wrong_test.go` (all new), `internal/factory/narrate/{narrate,signal}_test.go`, `internal/factory/forge/github_test.go`, `internal/factory/forge/forgetest/fake.go`

**Interfaces:**
- Consumes: `(*Reconciler).trustedLabel`, `(*IssuePoller).labelEvents`, `narrate.Narrator.PostOnce`
- Produces:
  - `reconciler.WrongLabel = "factory/wrong"`, `Merge.Wrong bool`, `(*Reconciler).markWrong(ctx, rc, class string, merges []Merge) ([]Merge, error)`
  - `intake.LabelWrong`
  - `narrate.PolicyOf(labels []string) (policy string, audited bool)`
  - `narrate.WrongCall(labels []string, n int, mergedAt, now time.Time, reason string) Event`, key `wrong-<n>`

The label stays on the pull request: it is the record. The poller says it once on the pull request and once on the control issue, and takes it off when the person who put it may not.

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/intake/wrong_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

// CS6: factory/wrong on a merge, a maintainer's or the merger's, is said once on the pull request and
// once on the control issue, and stays. A stranger's, and one on a pull request that neither merged
// nor was audited, comes off.
func TestAWrongCallIsSaidOnce(t *testing.T) {
	const merger, control = "ogenki-agent-merger[bot]", 3
	for name, tc := range map[string]struct {
		actor, state string
		labels       []string
		says         string // "" when the label comes off
	}{
		"a maintainer's":              {"Smana", "MERGED", []string{"factory/auto-merged:docs"}, "Wrong call on `docs`: #12, reported by a maintainer 12 days after the merge."},
		"on a merge of no policy":     {"Smana", "MERGED", nil, "Wrong call: #12, reported by a maintainer 12 days after the merge."},
		"the merger's, for an audit":  {merger, "CLOSED", []string{"factory/audit:docs"}, "Wrong call on `docs`: #12. Maku asked a maintainer about it"},
		"a stranger's":                {"mallory", "MERGED", []string{"factory/auto-merged:docs"}, ""},
		"on an open pull request":     {"Smana", "OPEN", []string{"factory/audit:docs"}, ""},
		"closed without having asked": {"Smana", "CLOSED", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetPR(forge.PR{Number: 12, State: tc.state, MergedAt: t0.AddDate(0, 0, -12), Labels: append(tc.labels, LabelWrong)})
			f.SetEvents(12, forge.LabelEvent{Actor: tc.actor, Label: LabelWrong, At: t0})
			f.SetIssue(forge.Issue{Number: control, Title: "Control"})
			p, _ := poller(t, f)
			cfg := p.Cfg.Current()
			cfg.Repositories[0].Merge.MergerLogin = merger
			cfg.Control = config.Control{Repository: "Smana/cloud-native-ref", Issue: control}
			for range 2 {
				f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
				if err := p.Poll(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if off := slices.Contains(f.Removed(12), LabelWrong); off != (tc.says == "") {
				t.Fatalf("removed %v", f.Removed(12))
			}
			for _, n := range []int{12, control} {
				got := f.Comments(n)
				if tc.says == "" && len(got) != 0 || tc.says != "" && (len(got) != 1 || !strings.Contains(got[0], tc.says)) {
					t.Fatalf("#%d says %q, want one %q", n, got, tc.says)
				}
			}
		})
	}
}
````

Create `internal/factory/narrate/wrong_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// CS6: the monitor verdict on the pull request names the label; the control issue's copy does not.
func TestTheVerdictSaysHowToCallAMergeWrong(t *testing.T) {
	const how = "Found it wrong later? Label this pull request `factory/wrong`."
	tk := &v1alpha1.Task{}
	if b := MonitorVerdict(tk, 12, "healthy", nil, false, false).Body; !strings.Contains(b, how) {
		t.Errorf("on the pull request: %q", b)
	}
	if b := MonitorVerdict(tk, 12, "healthy", nil, true, false).Body; strings.Contains(b, how) {
		t.Errorf("on the control issue: %q", b)
	}
}

// CS6: a wrong call's sentence dates the report, names the policy, and never lets the maintainer's
// reason mention anybody or link anywhere.
func TestWrongCall(t *testing.T) {
	merged := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		labels []string
		days   int
		reason string
		want   string
		not    string
	}{
		"twelve days on":   {[]string{"factory/auto-merged:docs"}, 12, "", "Wrong call on `docs`: #398, reported by a maintainer 12 days after the merge.", "Reason:"},
		"one day on":       {[]string{"factory/merged:docs"}, 1, "", "reported by a maintainer 1 day after the merge.", "Reason:"},
		"the same day":     {[]string{"factory/merged:docs"}, 0, "", "reported by a maintainer the day it merged.", "Reason:"},
		"no policy judged": {nil, 0, "", "Wrong call: #398, reported", "blocks the policy"},
		"an audit":         {[]string{"factory/audit:docs", "factory/wrong"}, 3, "", "Maku asked a maintainer about it, and they changed it", "days after"},
		"a reason":         {[]string{"factory/merged:docs"}, 0, "@everyone see\nhttps://x.test and #1", "Reason: ＠everyone see https:⁄⁄x.test and ＃1", "@everyone"},
		"a long reason":    {[]string{"factory/merged:docs"}, 0, strings.Repeat("é", 400), strings.Repeat("é", maxWrongReason) + "…", strings.Repeat("é", maxWrongReason+1)},
	} {
		t.Run(name, func(t *testing.T) {
			ev := WrongCall(tc.labels, 398, merged, merged.AddDate(0, 0, tc.days), tc.reason)
			if ev.Key != "wrong-398" || !strings.Contains(ev.Body, tc.want) || strings.Contains(ev.Body, tc.not) {
				t.Fatalf("%+v", ev)
			}
		})
	}
}
````

Create `internal/factory/reconciler/wrong_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

const merger = "ogenki-agent-merger[bot]"

// CS6: a wrong call counts against maxFollowUps for every policy, when a maintainer or the merger
// said it.
func TestAWrongCallPausesAPolicy(t *testing.T) {
	for _, c := range []struct {
		name, actor string
		max         int
		paused      bool
	}{
		{"a maintainer's", "Smana", 1, true},
		{"the merger's", merger, 1, true},
		{"a stranger's", "mallory", 1, false},
		{"below maxFollowUps", "Smana", 2, false},
		{"maxFollowUps 0 counts none on a checked policy", "Smana", 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.Breaker.MaxFollowUps = c.max
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links"), WrongLabel}})
			g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
				forge.LabelEvent{Actor: c.actor, Label: WrongLabel, At: now.Add(-time.Hour)})
			if tk := g.reconcile(t, "3buqdlot", 1); (tk.Status.Reason == "class_paused") != c.paused {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}
````

````diff
diff --git a/internal/factory/forge/forgetest/fake.go b/internal/factory/forge/forgetest/fake.go
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -85,6 +85,7 @@ type Fake struct {
 	refused         map[string]error
 	labelErr        error
 	labelErrFor     map[string]error
+	labelEvents     bool              // SetLabelEvents
 	files           map[string]string // default-branch files by path; "!" fails the read
 	blobs           map[string][]byte // git blobs by sha, populated by SetFile and SetBlob
 	// atCommit is the files at exact commits, keyed "<sha>:<path>"; fileReads the reads, in order.
@@ -177,6 +178,13 @@ func (f *Fake) SetEvents(n int, evs ...forge.LabelEvent) {
 	f.events[n] = evs
 }
 
+// SetLabelEvents makes AddLabels record the merger's label event, as GitHub does.
+func (f *Fake) SetLabelEvents(on bool) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.labelEvents = on
+}
+
 // SetIssue stores an issue under its number.
 func (f *Fake) SetIssue(i forge.Issue) {
 	f.mu.Lock()
@@ -193,7 +201,7 @@ func (f *Fake) SetPR(p forge.PR) {
 	for _, label := range p.Labels {
 		if strings.HasPrefix(label, "factory/auto-merged:") || strings.HasPrefix(label, "factory/merged:") ||
 			strings.HasPrefix(label, "factory/revert-of:#") || strings.HasPrefix(label, "factory/follow-up-of:#") ||
-			label == "factory/monitor:regression" {
+			strings.HasPrefix(label, "factory/audit:") || label == "factory/wrong" || label == "factory/monitor:regression" {
 			f.events[p.Number] = append(f.events[p.Number], forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: label, At: p.MergedAt})
 		}
 	}
@@ -445,6 +453,11 @@ func (f *Fake) AddLabels(_ context.Context, n int, labels ...string) error {
 	defer f.mu.Unlock()
 	f.added[n] = append(f.added[n], labels...)
 	f.calls = append(f.calls, fmt.Sprintf("add-labels %d %s", n, strings.Join(labels, ",")))
+	if f.labelEvents {
+		for _, l := range labels {
+			f.events[n] = append(f.events[n], forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: l, At: f.now()})
+		}
+	}
 	if p, ok := f.prs[n]; ok {
 		p.Labels = append(slices.Clone(p.Labels), labels...)
 		f.prs[n] = p
diff --git a/internal/factory/forge/github_test.go b/internal/factory/forge/github_test.go
--- a/internal/factory/forge/github_test.go
+++ b/internal/factory/forge/github_test.go
@@ -526,9 +526,9 @@ func newFakeGitHub(t *testing.T, pub *rsa.PublicKey, now func() time.Time) *fake
 			serveCreated(t, g.srv.URL, w, q)
 			return
 		}
-		if q.Get("labels") == "factory/revert" {
+		if l := q.Get("labels"); l == "factory/revert" || l == "factory/wrong" {
 			if q.Get("state") != "all" {
-				t.Errorf("revert labels must list closed pull requests too: %v", q)
+				t.Errorf("%s must list closed pull requests too: %v", l, q)
 			}
 			_, _ = io.WriteString(w, `[{"number":901,"pull_request":{"url":"x"}}]`)
 			return
@@ -1624,13 +1624,15 @@ func TestMergeRefusalsInGraphQLErrorsAreTheSentinels(t *testing.T) {
 	}
 }
 
-// §6.4: a maintainer's factory/revert lands on merged pull requests, which are closed, so the
-// forge lists that one label in every state.
-func TestRevertLabelListsClosedPullRequests(t *testing.T) {
+// §6.4, CS6: a maintainer's factory/revert and factory/wrong land on merged pull requests, which are
+// closed, so the forge lists those two labels in every state.
+func TestRevertAndWrongLabelsListClosedPullRequests(t *testing.T) {
 	r := newRig(t)
-	items, err := r.g.Labeled(t.Context(), "factory/revert")
-	if err != nil || len(items) != 1 || !items[0].PullRequest || items[0].Number != 901 {
-		t.Fatalf("%+v %v", items, err)
+	for _, l := range []string{"factory/revert", "factory/wrong"} {
+		items, err := r.g.Labeled(t.Context(), l)
+		if err != nil || len(items) != 1 || !items[0].PullRequest || items[0].Number != 901 {
+			t.Fatalf("%s: %+v %v", l, items, err)
+		}
 	}
 }
 
diff --git a/internal/factory/narrate/narrate_test.go b/internal/factory/narrate/narrate_test.go
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -950,6 +950,7 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"LessonLearned":            {LessonLearned(tk, 99, rooms.Lesson{ID: "L-1", Number: 1, Class: "docs", Text: "Run checks"}), ClassChanged},
 		"LessonForgotten":          {LessonForgotten(tk, 100, rooms.Lesson{ID: "L-1", Number: 1, Text: "Run checks"}), ClassChanged},
 		"LessonRefused":            {LessonRefused(tk, 101, "alice", "Write the lesson text after `/factory remember`."), ClassNeedsYou},
+		"WrongCall":                {WrongCall([]string{"factory/auto-merged:docs"}, 7, now.Add(-49*time.Hour), now, ""), ClassChanged},
 		"ApprovalReused":           {ApprovalReused(tk, "Smana", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "same_files", []string{"go.sum"}), ClassChanged},
 	}
 
diff --git a/internal/factory/narrate/signal_test.go b/internal/factory/narrate/signal_test.go
--- a/internal/factory/narrate/signal_test.go
+++ b/internal/factory/narrate/signal_test.go
@@ -35,7 +35,7 @@ func TestDecisionMessagesCarryTheSignal(t *testing.T) {
 		"adopted": {WouldArmAdopted(tk, config.Class{DiffShape: "semver-patch"}, patch, "deps-patch", "abc", false, false).Body,
 			"Agent factory: would auto-merge: `deps-patch`, checks green, the diff a semver bump. The class is in shadow: nothing is merged by the factory.\n\nMeaning checked by the `semver-patch` shape. " + DocsLink},
 		"monitor quiet": {MonitorVerdict(tk, 12, "healthy", []string{"main CI: green"}, false, false).Body,
-			"Agent factory monitor of #12 (`docs-links`): **quiet**. main CI: green"},
+			"Agent factory monitor of #12 (`docs-links`): **quiet**. main CI: green\n\nFound it wrong later? Label this pull request `factory/wrong`."},
 	} {
 		if c.got != c.want {
 			t.Errorf("%s:\n got %q\nwant %q", name, c.got, c.want)
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/reconciler ./internal/factory/intake ./internal/factory/narrate ./internal/factory/forge -run 'Wrong|Verdict|Signal|Narration|Revert'`
Expected: FAIL to build, `undefined: WrongLabel`, `undefined: LabelWrong`, `undefined: WrongCall`.

- [ ] **Step 3: Read the label, say it, and count it**

````diff
diff --git a/internal/factory/forge/github.go b/internal/factory/forge/github.go
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -188,7 +188,7 @@ func (g *GitHub) Ping(ctx context.Context) error {
 // primary rate-limit quota.
 func (g *GitHub) Labeled(ctx context.Context, label string) ([]Item, error) {
 	state := "open"
-	if label == "factory/revert" { // merged PRs are closed: the revert label lands on them (§6.4)
+	if label == "factory/revert" || label == "factory/wrong" { // both land on merged pull requests, which are closed (§6.4, CS6)
 		state = "all"
 	}
 	key := labelKey{label: label, state: state}
diff --git a/internal/factory/intake/issues.go b/internal/factory/intake/issues.go
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -47,6 +47,10 @@ const LabelRevert = "factory/revert"
 // read with factory/revert, so it must be on the pull request before factory/revert is.
 const LabelDrill = "factory/drill"
 
+// LabelWrong says a merge was a wrong call (correctness signals CS6). It stays on the pull request:
+// the breaker, the evidence and the public record read it.
+const LabelWrong = "factory/wrong"
+
 // Outcome labels read alongside factory/ready (phase F6) and the pull-request review trigger (phase F4).
 const (
 	LabelPlanFirst = "plan-first"
@@ -139,6 +143,8 @@ type IssuePoller struct {
 	}
 	// Breaker records proposal acceptance/rejection outcomes for propose-mode routines.
 	Breaker RoutineBreaker
+
+	wrong map[int]bool // the wrong calls already said, of those the last poll listed; Poll's alone
 }
 
 // repo is the poller's repository entry; nil when the published config no longer serves it.
@@ -260,6 +266,9 @@ func (p *IssuePoller) Poll(ctx context.Context) error {
 	if err := p.reverts(ctx, cfg); err != nil {
 		errs = append(errs, err)
 	}
+	if err := p.wrongs(ctx, cfg); err != nil {
+		errs = append(errs, err)
+	}
 	if engaged || p.Stopped(ctx) {
 		return errors.Join(errs...)
 	}
@@ -787,6 +796,68 @@ func (p *IssuePoller) revert(ctx context.Context, cfg *config.Config, n int, all
 	return p.Forge.RemoveLabel(ctx, n, LabelRevert)
 }
 
+// wrongs reads factory/wrong (CS6), a maintainer's or the merger's (an audit answered with a
+// disagreement, `maku policy wrong`): it is said once on the pull request and once on the control
+// issue. The label stays, so each is handled once per process, and PostOnce holds across restarts.
+func (p *IssuePoller) wrongs(ctx context.Context, cfg *config.Config) error {
+	items, err := p.Forge.Labeled(ctx, LabelWrong)
+	if err != nil {
+		return err
+	}
+	said := make(map[int]bool, len(items))
+	var errs []error
+	for _, it := range items {
+		if !it.PullRequest {
+			continue
+		}
+		if said[it.Number] = p.wrong[it.Number]; said[it.Number] {
+			continue
+		}
+		ok, err := p.wrongCall(ctx, cfg, it.Number)
+		if err != nil {
+			errs = append(errs, fmt.Errorf("wrong call #%d: %w", it.Number, err))
+		}
+		said[it.Number] = ok && err == nil
+	}
+	p.wrong = said
+	return errors.Join(errs...)
+}
+
+// wrongCall says pull request n is a wrong call, or takes the label off: another person's, or on a
+// pull request that neither merged nor was audited. False leaves it for the next poll.
+func (p *IssuePoller) wrongCall(ctx context.Context, cfg *config.Config, n int) (bool, error) {
+	evs, ok, err := p.labelEvents(ctx, n, LabelWrong)
+	if err != nil || !ok {
+		return false, nil // GitHub has not listed it yet, or its newest events are unread
+	}
+	rc := p.repo(cfg)
+	if actor := evs[len(evs)-1].Actor; !forge.SameLogin(actor, rc.Merge.MergerLogin) {
+		if !rc.IsMaintainer(actor) {
+			return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
+		}
+		if w, err := p.writer(ctx, actor); err != nil {
+			return false, nil // transient: the next poll asks again
+		} else if !w {
+			return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
+		}
+	}
+	pr, err := p.Forge.PullRequest(ctx, n)
+	if err != nil {
+		return false, err
+	}
+	if _, audited := narrate.PolicyOf(pr.Labels); pr.State != "MERGED" && (!audited || pr.State == "OPEN") {
+		return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
+	}
+	ev := narrate.WrongCall(pr.Labels, n, pr.MergedAt, evs[len(evs)-1].At, "")
+	if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("pr-%d", n), ev); err != nil {
+		return false, err
+	}
+	if ctl := p.controlIssue(cfg); ctl > 0 {
+		return true, p.narrator(cfg).PostOnce(ctx, ctl, fmt.Sprintf("pr-%d", n), ev)
+	}
+	return true, nil
+}
+
 // drill reports whether the revert of pull request n is a maintainer's drill (AM6): the newest
 // factory/drill event is a maintainer's and the label is still on the pull request. Truncated
 // events verify nothing: the revert is a plain one, which counts towards the breaker.
diff --git a/internal/factory/narrate/narrate.go b/internal/factory/narrate/narrate.go
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -585,6 +585,59 @@ func Reminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time, appr
 	return Event{Key: fmt.Sprintf("%s%d-%d", remindPrefix, len(t.Status.Runs), quietSince.Unix()), Class: ClassNeedsYou, Body: body}
 }
 
+// PolicyOf is the policy a pull request's labels name, "" for none, and whether Maku audited it.
+func PolicyOf(labels []string) (policy string, audited bool) {
+	for _, prefix := range []string{"factory/audit:", "factory/auto-merged:", "factory/merged:"} {
+		for _, l := range labels {
+			if name, ok := strings.CutPrefix(l, prefix); ok {
+				return name, prefix == "factory/audit:"
+			}
+		}
+	}
+	return "", false
+}
+
+// WrongCall says a merge should not have been made (correctness signals CS6): on the pull request
+// and on the control issue. mergedAt and now date the report; an audited pull request was never
+// merged alone, so its sentence says what the maintainer did instead. reason is a person's text, made
+// inert here.
+func WrongCall(labels []string, n int, mergedAt, now time.Time, reason string) Event {
+	policy, audited := PolicyOf(labels)
+	what := "Wrong call"
+	if policy != "" {
+		what += fmt.Sprintf(" on `%s`", policy)
+	}
+	body := fmt.Sprintf("%s: #%d", what, n)
+	switch days := int(now.Sub(mergedAt) / (24 * time.Hour)); {
+	case audited:
+		body += ". Maku asked a maintainer about it, and they changed it before the merge, closed it, or labelled it `factory/wrong`."
+	case days < 1:
+		body += ", reported by a maintainer the day it merged."
+	case days == 1:
+		body += ", reported by a maintainer 1 day after the merge."
+	default:
+		body += fmt.Sprintf(", reported by a maintainer %d days after the merge.", days)
+	}
+	if reason = strings.Join(strings.Fields(sanitize.Inert(reason)), " "); reason != "" {
+		body += "\n\nReason: " + cut(reason, maxWrongReason)
+	}
+	body += "\n\n"
+	if policy != "" {
+		body += "It blocks the policy's promotion, and counts toward its pause. "
+	}
+	return Event{Key: fmt.Sprintf("wrong-%d", n), Class: ClassChanged, Body: body + "A maintainer who removes `factory/wrong` takes it back."}
+}
+
+// maxWrongReason bounds a wrong call's reason, in runes.
+const maxWrongReason = 300
+
+func cut(s string, n int) string {
+	if r := []rune(s); len(r) > n {
+		return string(r[:n]) + "…"
+	}
+	return s
+}
+
 // RemindedSince is the latest quiet-spell start a reminder of the task's current stay was keyed
 // on, posted or still in the outbox. The reconciler never lets a spell start before it: a
 // maintainer comment that later leaves GitHub's read window must not restart an older spell.
@@ -967,6 +1020,9 @@ func MonitorVerdict(t *v1alpha1.Task, n int, verdict string, why []string, contr
 			body += "\n\nbreaker.maxFollowUps is 0: this regression is recorded but not counted toward the breaker; nothing is reverted (MC7)."
 		}
 	}
+	if !control {
+		body += "\n\nFound it wrong later? Label this pull request `factory/wrong`."
+	}
 	return Event{Key: key, Class: ClassChanged, Body: body}
 }
 
diff --git a/internal/factory/reconciler/ledger.go b/internal/factory/reconciler/ledger.go
--- a/internal/factory/reconciler/ledger.go
+++ b/internal/factory/reconciler/ledger.go
@@ -28,6 +28,11 @@ func RevertOfLabel(n int) string { return fmt.Sprintf("factory/revert-of:#%d", n
 // Renovate): the monitor's record, so the breaker's window sees merges the factory did not issue.
 func MergedLabel(class string) string { return "factory/merged:" + class }
 
+// WrongLabel marks a wrong call (CS4, CS6): a merged pull request a maintainer says should not have
+// merged, or an audited one they closed or changed. The merger's or a maintainer's, read as
+// factory/hold is; a maintainer who removes it takes the call back.
+const WrongLabel = "factory/wrong"
+
 // ApprovedMergeLabel marks a merge the merger made on a maintainer's approval (human path AM1),
 // beside MergedLabel: a human merge in the breaker's window, outside the daily caps.
 const ApprovedMergeLabel = "factory/approved-merge"
@@ -86,12 +91,14 @@ func (r *Reconciler) pageTruncated(ps []forge.LabelledPull, window int) bool {
 // FollowUp: a later merge fixed it (MC8). Regression: the monitor found one (MC7). Auto: the
 // merger merged it, so it counts against the daily caps. Mature: merged longer ago than the
 // class's follow-up window (or the revert window without a monitor): its outcome is known (AM7).
+// Wrong: a maintainer called it wrong, by label or by their answer to an audit (CS4, CS6).
 type Merge struct {
 	Number     int
 	At         time.Time
 	Reverted   bool
 	FollowUp   bool
 	Regression bool
+	Wrong      bool
 	Auto       bool
 	Mature     bool
 }
@@ -328,6 +335,27 @@ func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p
 	return true, nil
 }
 
+// markWrong marks class's merges that carry WrongLabel. Read at every breaker read: the label
+// arrives at any time, long after the ledger was cached.
+func (r *Reconciler) markWrong(ctx context.Context, rc *config.Repository, class string, merges []Merge) ([]Merge, error) {
+	ps, err := r.merger(ctx).PullsWithLabel(ctx, WrongLabel)
+	if err != nil {
+		return nil, fmt.Errorf("read the wrong calls: %w", err)
+	}
+	for _, p := range ps {
+		i := slices.IndexFunc(merges, func(m Merge) bool { return m.Number == p.Number })
+		if i < 0 {
+			continue
+		}
+		ok, err := r.trustedLabel(ctx, rc, p, WrongLabel)
+		if err != nil {
+			return nil, fmt.Errorf("read the wrong calls: %w", err)
+		}
+		merges[i].Wrong = ok
+	}
+	return merges, nil
+}
+
 func (r *Reconciler) trustedLabels(ctx context.Context, rc *config.Repository, pulls []forge.LabelledPull, label string) ([]forge.LabelledPull, error) {
 	out := make([]forge.LabelledPull, 0, len(pulls))
 	for _, p := range pulls {
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -1752,6 +1752,12 @@ func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.
 		}
 	}
 	merges, ripe := uniteMerges(tasks, gh[class]), maturity(rc, class)
+	// CS6: read where it counts, so a repository that sets no maxFollowUps pays no read it did not.
+	if rc.Merge.Breaker.MaxFollowUps > 0 {
+		if merges, err = r.markWrong(ctx, rc, class, merges); err != nil {
+			return false, err
+		}
+	}
 	for i := range merges { // on the united view, so GitHub's merge time decides (AM7)
 		merges[i].Mature = r.Now().Sub(merges[i].At) > ripe
 	}
@@ -1773,9 +1779,10 @@ func maturity(rc *config.Repository, class string) time.Duration {
 
 // Demoted reports whether the newest b.Window merges hold at least b.MaxReverts reverts, or (when
 // b.MaxFollowUps is set) that many merges with a follow-up or a regression, and how many reverts
-// they hold. A zero-value breaker demotes every class (0 ≥ 0): fail-closed; strict decode
-// and Validate keep it off the production path, so a test rig that builds config.Merge by hand
-// must set a breaker. With b.RecoverAfter set, a demoted class resumes once recovered (AM7).
+// they hold. A wrong call counts beside those (CS6). A zero-value breaker demotes every
+// class (0 ≥ 0): fail-closed; strict decode and Validate keep it off the production path, so a test
+// rig that builds config.Merge by hand must set a breaker. With b.RecoverAfter set, a demoted class
+// resumes once recovered (AM7).
 func Demoted(merges []Merge, b config.Breaker) (bool, int) {
 	newestFirst(merges)
 	reverts, followUps := 0, 0
@@ -1783,11 +1790,11 @@ func Demoted(merges []Merge, b config.Breaker) (bool, int) {
 		if m.Reverted {
 			reverts++
 		}
-		if m.FollowUp || m.Regression {
+		if m.Wrong || (b.MaxFollowUps > 0 && (m.FollowUp || m.Regression)) {
 			followUps++
 		}
 	}
-	demoted := reverts >= b.MaxReverts || (b.MaxFollowUps > 0 && followUps >= b.MaxFollowUps)
+	demoted := reverts >= b.MaxReverts || (followUps > 0 && followUps >= b.MaxFollowUps)
 	if demoted && b.RecoverAfter > 0 && recovered(merges, b.RecoverAfter) {
 		return false, reverts
 	}
@@ -1800,7 +1807,7 @@ func Demoted(merges []Merge, b config.Breaker) (bool, int) {
 func recovered(merges []Merge, n int) bool {
 	clean := 0
 	for _, m := range merges {
-		if m.Reverted || m.FollowUp || m.Regression {
+		if m.Reverted || m.FollowUp || m.Regression || m.Wrong {
 			return clean >= n
 		}
 		if m.Mature {
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/reconciler ./internal/factory/intake ./internal/factory/narrate ./internal/factory/forge`
Expected: `ok` for the four packages. The reconciler's suite takes about 45 seconds.

- [ ] **Step 5: Commit**

```bash
git add internal/factory
git commit -m "feat(merge-policy): count a merge a maintainer calls wrong"
```

---

### Task 3: `maku policy wrong owner/name#PR --reason "…"`

**Files:**
- Modify: `internal/factory/promote/promote.go`, `internal/factory/api/{evidence,promote,server}.go`, `internal/runrequest/policy.go`, `internal/humanapi/policy.go`, `internal/maku/policy.go`, `internal/app/{factory,maku_policy,maku_policy_online}.go`
- Test: `internal/factory/promote/promote_test.go`, `internal/factory/api/{evidence,promote}_test.go`, `internal/humanapi/policy_test.go`, `internal/app/maku_policy_online_test.go`

**Interfaces:**
- Consumes: `narrate.PolicyOf`, `narrate.WrongCall` (Task 2), `promote.ErrNotMerged`, `promote.ErrNoConnection`, `promote.ErrNoMerger`
- Produces:
  - `promote.Commenter` interface, `Service.Comments func(repository string) (Commenter, bool)`
  - `(*promote.Service).Wrong(ctx, repository string, number int, reason string) (forge.PR, error)`
  - `PolicyEditor.Wrong(ctx, repository string, number int, reason string) (any, error)`
  - Factory route `POST /v1/policy/wrong`; broker route `POST /api/policy/repositories/{owner}/{name}/wrong`
  - `runrequest.PolicyWrongResult{Number int; URL string}`, `Factory.PolicyWrong`, `maku.Client.PolicyWrong`

It follows `maku policy drill` step for step. The comment is posted before the label, by the factory App, under the poller's own key. So a label that fails is asked for again without a second comment, and the poller says nothing twice.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/app/maku_policy_online_test.go b/internal/app/maku_policy_online_test.go
--- a/internal/app/maku_policy_online_test.go
+++ b/internal/app/maku_policy_online_test.go
@@ -56,6 +56,16 @@ func policyOnlineApp(t *testing.T) (Maku, *strings.Builder, *strings.Builder) {
 			}
 			w.WriteHeader(http.StatusCreated)
 			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91","branch":"factory/promote-docs-ba5e000"},"proposal":{"path":".github/agent-factory.yaml","line":6,"file":"factory: aws-0\n"},"kind":"raise","head":"c0ffee0000000000000000000000000000000000"}`))
+		case "/api/policy/repositories/Smana/a/wrong":
+			var in struct {
+				PullRequest int    `json:"pullRequest"`
+				Reason      string `json:"reason"`
+			}
+			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.PullRequest != 41 || in.Reason != "It names the wrong flag." {
+				w.WriteHeader(http.StatusBadRequest)
+				return
+			}
+			_, _ = w.Write([]byte(`{"number":41,"url":"https://github.com/Smana/a/pull/41"}`))
 		case "/api/policy/repositories/Smana/a/drill":
 			_, _ = w.Write([]byte(`{"number":42,"url":"https://github.com/Smana/a/pull/42"}`))
 		default:
@@ -198,6 +208,16 @@ func TestPolicyBacktestPromoteAndDrill(t *testing.T) {
 	if !strings.Contains(out.String(), "https://github.com/Smana/a/pull/42") {
 		t.Fatalf("drill: %s", out.String())
 	}
+	out.Reset()
+	if err := m.run(t.Context(), []string{"policy", "wrong", "Smana/a#41", "--reason", "It names the wrong flag."}); err != nil {
+		t.Fatal(err)
+	}
+	if out.String() != "https://github.com/Smana/a/pull/41\n" {
+		t.Fatalf("wrong: %s", out.String())
+	}
+	if err := m.run(t.Context(), []string{"policy", "wrong", "Smana/a#41"}); err == nil || !strings.Contains(err.Error(), "--reason") {
+		t.Fatalf("wrong without a reason: %v", err)
+	}
 }
 
 // The fixture policies of Smana/a: docs in shadow (prose), alert-rules in shadow (unchecked), docs-links live.
diff --git a/internal/factory/api/evidence_test.go b/internal/factory/api/evidence_test.go
--- a/internal/factory/api/evidence_test.go
+++ b/internal/factory/api/evidence_test.go
@@ -92,6 +92,13 @@ func (f *fakeEditor) PromotionStatus(_ context.Context, _, _ string, _ int) (any
 	return map[string]any{"pullRequestState": "CLOSED", "servedMode": "shadow"}, nil
 }
 
+func (f *fakeEditor) Wrong(_ context.Context, repo string, number int, reason string) (any, error) {
+	if f.drillErr != nil {
+		return nil, f.drillErr
+	}
+	return map[string]any{"number": number, "url": "https://github.com/" + repo + "/pull/41", "reason": reason}, nil
+}
+
 func (f *fakeEditor) Drill(_ context.Context, repo string, number int) (any, error) {
 	if f.drillErr != nil {
 		return nil, f.drillErr
diff --git a/internal/factory/api/promote_test.go b/internal/factory/api/promote_test.go
--- a/internal/factory/api/promote_test.go
+++ b/internal/factory/api/promote_test.go
@@ -43,6 +43,16 @@ func TestPromotionAndDrillRoutes(t *testing.T) {
 		!strings.Contains(w.Body.String(), `"pullRequest":41`) {
 		t.Fatalf("drill: %d %s", w.Code, w.Body)
 	}
+	if w := post("human", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":"It names the wrong flag."}`); w.Code != http.StatusOK ||
+		!strings.Contains(w.Body.String(), `"number":41`) || !strings.Contains(w.Body.String(), `"reason":"It names the wrong flag."`) {
+		t.Fatalf("wrong: %d %s", w.Code, w.Body)
+	}
+	if w := post("human", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":" "}`); w.Code != http.StatusBadRequest {
+		t.Fatalf("wrong without a reason: %d %s", w.Code, w.Body)
+	}
+	if w := post("onlyreader", "/v1/policy/wrong", `{"repository":"`+coordPrimary+`","pullRequest":41,"reason":"x"}`); w.Code != http.StatusForbidden {
+		t.Fatalf("a reader calls a merge wrong: %d %s", w.Code, w.Body)
+	}
 	w := getAs(s.Handler(), "human", "/v1/policy/promotion?repository="+coordPrimary+"&class=docs&pr=42")
 	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pullRequestState":"CLOSED"`) || !strings.Contains(w.Body.String(), `"servedMode":"shadow"`) {
 		t.Fatalf("status: %d %s", w.Code, w.Body)
diff --git a/internal/factory/promote/promote_test.go b/internal/factory/promote/promote_test.go
--- a/internal/factory/promote/promote_test.go
+++ b/internal/factory/promote/promote_test.go
@@ -189,6 +189,62 @@ func TestDrillOfAMaintainersMergeRevertsThroughTheMerger(t *testing.T) {
 	}
 }
 
+// maintainersWord is the factory App's connection as a wrong call's reason is posted.
+type maintainersWord struct{ bodies []string }
+
+func (w *maintainersWord) RecentComments(context.Context, int) ([]forge.Comment, error) {
+	var out []forge.Comment
+	for _, b := range w.bodies {
+		out = append(out, forge.Comment{Author: "ogenki-agent-factory[bot]", Body: b})
+	}
+	return out, nil
+}
+
+func (w *maintainersWord) Comment(_ context.Context, _ int, body string) error {
+	w.bodies = append(w.bodies, body)
+	return nil
+}
+
+// CS6: the factory App says the reason once, and the merger adds factory/wrong, also on an audit that
+// was closed. An open pull request, and a closed one Maku never asked about, are refused.
+func TestWrongLabelsTheMergeWithTheReason(t *testing.T) {
+	for name, tc := range map[string]struct {
+		pr   forge.PR
+		want error
+	}{
+		"a merge":           {forge.PR{Number: 41, State: "MERGED", Labels: []string{"factory/auto-merged:docs"}}, nil},
+		"a closed audit":    {forge.PR{Number: 41, State: "CLOSED", Labels: []string{"factory/audit:docs"}}, nil},
+		"an open audit":     {forge.PR{Number: 41, State: "OPEN", Labels: []string{"factory/audit:docs"}}, ErrNotMerged},
+		"closed, not asked": {forge.PR{Number: 41, State: "CLOSED"}, ErrNotMerged},
+	} {
+		t.Run(name, func(t *testing.T) {
+			s, git := promotionRig("live")
+			s.Cfg.Current().FactoryLogin = "ogenki-agent-factory[bot]"
+			word := &maintainersWord{}
+			s.Comments = func(string) (Commenter, bool) { return word, true }
+			git.pr = tc.pr
+			for range 2 {
+				if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "It names the wrong flag."); !errors.Is(err, tc.want) {
+					t.Fatalf("got %v, want %v", err, tc.want)
+				}
+			}
+			if tc.want != nil {
+				if len(word.bodies)+len(git.labels) != 0 {
+					t.Fatalf("a refusal wrote %q %q", word.bodies, git.labels)
+				}
+				return
+			}
+			if len(word.bodies) != 1 || !strings.Contains(word.bodies[0], "Reason: It names the wrong flag.") || !slices.Contains(git.labels, "factory/wrong") {
+				t.Fatalf("%q %q", word.bodies, git.labels)
+			}
+		})
+	}
+	s, _ := promotionRig("live")
+	if _, err := s.Wrong(t.Context(), "Smana/ai-native-ref", 41, "x"); !errors.Is(err, ErrNoConnection) {
+		t.Fatalf("no factory App: %v", err)
+	}
+}
+
 func TestDrillRefusalsAreNamed(t *testing.T) {
 	s, git := promotionRig("shadow")
 	git.pr = forge.PR{Number: 7, State: "OPEN"}
diff --git a/internal/humanapi/policy_test.go b/internal/humanapi/policy_test.go
--- a/internal/humanapi/policy_test.go
+++ b/internal/humanapi/policy_test.go
@@ -123,6 +123,11 @@ func (f *fakePolicyFactory) PolicyPromotionStatus(_ context.Context, _, _, _ str
 	return promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow"}, nil
 }
 
+func (f *fakePolicyFactory) PolicyWrong(_ context.Context, token, _ string, number int, reason string) (runrequest.PolicyWrongResult, error) {
+	f.tokens = append(f.tokens, token)
+	return runrequest.PolicyWrongResult{Number: number, URL: "https://github.com/Smana/maku/pull/41 " + reason}, nil
+}
+
 func (f *fakePolicyFactory) PolicyDrill(_ context.Context, token, _ string, number int) (runrequest.PolicyDrillResult, error) {
 	f.tokens = append(f.tokens, token)
 	return runrequest.PolicyDrillResult{Number: number + 1, URL: "https://github.com/Smana/maku/pull/92"}, nil
@@ -842,6 +847,14 @@ func TestPolicyDrillAndRefusalCounts(t *testing.T) {
 		!strings.Contains(body, `"number":42`) || !strings.Contains(body, `"url":"https://github.com/Smana/maku/pull/92"`) {
 		t.Fatalf("drill: %d %s", code, body)
 	}
+	wrong := "/api/policy/repositories/Smana/maku/wrong"
+	if code, body := sendJSON(t, e, http.MethodPost, wrong, header("maint"), map[string]any{"pullRequest": 41, "reason": "It names the wrong flag."}); code != http.StatusOK ||
+		!strings.Contains(body, `"number":41`) || !strings.Contains(body, "It names the wrong flag.") {
+		t.Fatalf("wrong: %d %s", code, body)
+	}
+	if code, body := sendJSON(t, e, http.MethodPost, wrong, header("maint"), map[string]any{"pullRequest": 41}); code != http.StatusBadRequest {
+		t.Fatalf("wrong without a reason: %d %s", code, body)
+	}
 	f.clean = 12
 	if code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"}); code != http.StatusConflict ||
 		!strings.Contains(body, `"blockers":["below_minimum"]`) || !strings.Contains(body, `"clean":12`) || !strings.Contains(body, `"minimum":20`) || !strings.Contains(body, `"bad":0`) {
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/api ./internal/factory/promote ./internal/humanapi ./internal/app -run 'Policy|Promotion|Drill|Wrong'`
Expected: FAIL. `s.Wrong undefined`, `undefined: runrequest.PolicyWrongResult`, and `wrong: 404 404 page not found` in `TestPromotionAndDrillRoutes`.

- [ ] **Step 3: Write the verb, from the command to the label**

````diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -858,6 +858,9 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 				return nil, false
 			}
 			return c.merger, true
+		}, Comments: func(repo string) (promote.Commenter, bool) {
+			c, ok := conns.get(repo)
+			return c.gh, ok && c.gh != nil
 		}, Intents: statusWriter, Writer: conns.promotionWriter(live), Metrics: m, Now: time.Now, Evidence: ev}
 		if policyWatch != nil { // a nil *Watch in the interface would not read as nil
 			promotions.Watch = policyWatch
@@ -1703,6 +1706,14 @@ func (e policyEditor) Drill(ctx context.Context, repository string, number int)
 	return e.Promotions.Drill(ctx, repository, number)
 }
 
+func (e policyEditor) Wrong(ctx context.Context, repository string, number int, reason string) (any, error) {
+	pr, err := e.Promotions.Wrong(ctx, repository, number, reason)
+	if err != nil {
+		return nil, err
+	}
+	return map[string]any{"number": pr.Number, "url": pr.URL}, nil
+}
+
 // runCost hands the meter's cost report to the metric, key by key.
 func runCost(m *fmetrics.Set) func(context.Context, meter.CostKey, float64, map[string]float64) {
 	return func(ctx context.Context, k meter.CostKey, usd float64, by map[string]float64) {
diff --git a/internal/app/maku_policy.go b/internal/app/maku_policy.go
--- a/internal/app/maku_policy.go
+++ b/internal/app/maku_policy.go
@@ -29,7 +29,7 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 	if verb == "init" {
 		return r.policyInit(ctx, args)
 	}
-	if verb == "list" || verb == "explain" || verb == "backtest" || verb == "promote" || verb == "drill" {
+	if verb == "list" || verb == "explain" || verb == "backtest" || verb == "promote" || verb == "drill" || verb == "wrong" {
 		return r.policyOnline(ctx, verb, args)
 	}
 	if verb == "pause" || verb == "resume" {
diff --git a/internal/app/maku_policy_online.go b/internal/app/maku_policy_online.go
--- a/internal/app/maku_policy_online.go
+++ b/internal/app/maku_policy_online.go
@@ -32,6 +32,7 @@ func (r Maku) policyOnline(ctx context.Context, verb string, args []string) erro
 	since := fs.String("since", "", "merged since a YYYY-MM-DD or RFC3339 date")
 	output := fs.String("output", "", "json")
 	exception := fs.String("exception", "", "promote under this approved exception's minimum")
+	reason := fs.String("reason", "", "why the merge was wrong, posted on the pull request")
 	pos, err := flags(fs, args)
 	if err != nil {
 		return err
@@ -140,6 +141,23 @@ func (r Maku) policyOnline(ctx context.Context, verb string, args []string) erro
 		}
 		_, err = fmt.Fprintln(r.Out, result.URL)
 		return err
+	case "wrong":
+		if *repository != "" || len(pos) != 1 || strings.TrimSpace(*reason) == "" {
+			return errors.New("policy wrong takes owner/name#PR and --reason")
+		}
+		repo, pr, err := policyPR(pos[0])
+		if err != nil {
+			return err
+		}
+		result, err := client.PolicyWrong(ctx, repo, pr, *reason)
+		if err != nil {
+			return err
+		}
+		if *output == "json" {
+			return writePolicyJSON(r.Out, result)
+		}
+		_, err = fmt.Fprintln(r.Out, oneLine(result.URL))
+		return err
 	}
 	return fmt.Errorf("policy: unknown online verb %q", verb)
 }
diff --git a/internal/factory/api/evidence.go b/internal/factory/api/evidence.go
--- a/internal/factory/api/evidence.go
+++ b/internal/factory/api/evidence.go
@@ -182,6 +182,8 @@ type PolicyEditor interface {
 	Promote(ctx context.Context, repository, class, requestedBy string, minimum int) (any, error)
 	PromotionStatus(ctx context.Context, repository, class string, number int) (any, error)
 	Drill(ctx context.Context, repository string, number int) (any, error)
+	// Wrong labels a merge a wrong call, with the maintainer's reason (correctness signals CS6).
+	Wrong(ctx context.Context, repository string, number int, reason string) (any, error)
 }
 
 // PolicySource is the class-shape MergePolicies the factory serves (B16); *evidence.Service
diff --git a/internal/factory/api/promote.go b/internal/factory/api/promote.go
--- a/internal/factory/api/promote.go
+++ b/internal/factory/api/promote.go
@@ -10,6 +10,7 @@ import (
 	"net"
 	"net/http"
 	"strconv"
+	"strings"
 
 	apierrors "k8s.io/apimachinery/pkg/api/errors"
 
@@ -122,6 +123,57 @@ func (s *Server) policyDrill(w http.ResponseWriter, r *http.Request) {
 	reply(w, http.StatusOK, out)
 }
 
+// policyWrong labels a merge a wrong call for a maintainer, with their reason (CS6).
+func (s *Server) policyWrong(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.policyReader(w, r)
+	if !ok {
+		return
+	}
+	var in struct {
+		Repository  string `json:"repository"`
+		PullRequest int    `json:"pullRequest"`
+		Reason      string `json:"reason"`
+	}
+	if !decodePromotion(w, r, &in) {
+		return
+	}
+	if in.PullRequest < 1 {
+		refuse(w, http.StatusBadRequest, "pr_required")
+		return
+	}
+	if strings.TrimSpace(in.Reason) == "" {
+		refuse(w, http.StatusBadRequest, "reason_required")
+		return
+	}
+	repo := s.policyMaintainer(w, r, p, in.Repository)
+	if repo == "" {
+		return
+	}
+	out, err := s.Editor.Wrong(r.Context(), repo, in.PullRequest, in.Reason)
+	if err != nil {
+		code, reason := wrongRefusal(err)
+		if s.Log != nil { // never the maintainer's reason
+			s.Log.ErrorContext(r.Context(), "policy wrong: "+reason, "repository", repo, "pullRequest", in.PullRequest, "error", err)
+		}
+		refuse(w, code, reason)
+		return
+	}
+	reply(w, http.StatusOK, out)
+}
+
+// wrongRefusal names why a wrong call was not recorded.
+func wrongRefusal(err error) (int, string) {
+	switch {
+	case errors.Is(err, promote.ErrNotMerged):
+		return http.StatusConflict, "wrong_not_merged"
+	case errors.Is(err, promote.ErrUnknownRepository):
+		return http.StatusNotFound, "not_found"
+	case errors.Is(err, promote.ErrNoConnection), errors.Is(err, promote.ErrNoMerger):
+		return http.StatusServiceUnavailable, "wrong_no_connection"
+	}
+	return http.StatusBadGateway, "wrong_failed"
+}
+
 // drillRefusal names why a drill opened nothing, so `maku policy drill` says which: a pull request
 // that is not merged, a repository the factory cannot reach, or GitHub refusing the revert.
 func drillRefusal(err error) (int, string) {
diff --git a/internal/factory/api/server.go b/internal/factory/api/server.go
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -335,6 +335,7 @@ func (s *Server) Handler() http.Handler {
 		mux.HandleFunc("POST /v1/policy/preview", gate(s.promotionOn, s.policyPreview))
 		mux.HandleFunc("POST /v1/policy/promote", gate(s.promotionOn, s.policyPromote))
 		mux.HandleFunc("POST /v1/policy/drill", gate(s.promotionOn, s.policyDrill))
+		mux.HandleFunc("POST /v1/policy/wrong", gate(s.promotionOn, s.policyWrong))
 		mux.HandleFunc("GET /v1/policy/promotion", gate(s.promotionOn, s.policyPromotionStatus))
 		mux.HandleFunc("GET /v1/policy/decisions", gate(s.promotionOn, s.policyDecisions))
 	}
diff --git a/internal/factory/promote/promote.go b/internal/factory/promote/promote.go
--- a/internal/factory/promote/promote.go
+++ b/internal/factory/promote/promote.go
@@ -23,6 +23,7 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/meaning"
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/narrate"
 	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/statuswriter"
 )
@@ -46,6 +47,12 @@ type Reverter interface {
 	AddLabels(ctx context.Context, number int, labels ...string) error
 }
 
+// Commenter posts a wrong call's reason once.
+type Commenter interface {
+	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
+	Comment(ctx context.Context, number int, body string) error
+}
+
 // RepoGit is a repository's write connection for a promotion on its own policy file: the writer
 // App, the merger when connected, else the factory App (RP2.4).
 type RepoGit interface {
@@ -152,6 +159,9 @@ type Service struct {
 	Git     func(repository string) (Git, bool)
 	// Merger is the repository's merger connection, which opens and labels a drill's revert.
 	Merger func(repository string) (Reverter, bool)
+	// Comments is the repository's factory App connection, whose login a wrong call's comment must
+	// carry: the poller looks for it before it says the same.
+	Comments func(repository string) (Commenter, bool)
 	// Watch, Intents and Writer serve a repository-held class (classAuthority: repository): the
 	// fence read it is decided on (RP5), where its intent is kept (RP11), and the repository's
 	// write connection with the login it writes as (RP2.4). Metrics counts opened; Now stamps
@@ -718,6 +728,51 @@ func (s *Service) Drill(ctx context.Context, repository string, number int) (for
 	return revert, nil
 }
 
+// Wrong labels a merged or audited pull request factory/wrong for a maintainer (correctness signals
+// CS6), with their reason on the pull request. The comment comes first: a label that fails after it
+// is asked for again, and the comment is not posted twice.
+func (s *Service) Wrong(ctx context.Context, repository string, number int, reason string) (forge.PR, error) {
+	cfg := s.Cfg.Current()
+	rc := cfg.RepositoryFor(repository)
+	if rc == nil {
+		return forge.PR{}, ErrUnknownRepository
+	}
+	if s.Git == nil || s.Comments == nil {
+		return forge.PR{}, ErrNoConnection
+	}
+	git, ok := s.Git(rc.Name)
+	comments, okc := s.Comments(rc.Name)
+	if !ok || !okc {
+		return forge.PR{}, ErrNoConnection
+	}
+	if s.Merger == nil {
+		return forge.PR{}, ErrNoMerger
+	}
+	merger, ok := s.Merger(rc.Name)
+	if !ok {
+		return forge.PR{}, ErrNoMerger
+	}
+	pr, err := git.PullRequest(ctx, number)
+	if err != nil {
+		return forge.PR{}, fmt.Errorf("read #%d: %w", number, err)
+	}
+	if _, audited := narrate.PolicyOf(pr.Labels); pr.State != "MERGED" && (!audited || pr.State == "OPEN") {
+		return forge.PR{}, ErrNotMerged
+	}
+	now := time.Now
+	if s.Now != nil {
+		now = s.Now
+	}
+	n := narrate.Narrator{Forge: comments, Login: cfg.FactoryLogin}
+	if err := n.PostOnce(ctx, number, fmt.Sprintf("pr-%d", number), narrate.WrongCall(pr.Labels, number, pr.MergedAt, now(), reason)); err != nil {
+		return forge.PR{}, fmt.Errorf("comment on #%d: %w", number, err)
+	}
+	if err := merger.AddLabels(ctx, number, "factory/wrong"); err != nil {
+		return forge.PR{}, fmt.Errorf("label #%d factory/wrong: %w", number, err)
+	}
+	return pr, nil
+}
+
 func proposalFor(raw, repository, class string) ([]byte, int, error) {
 	data := []byte(raw)
 	var object struct {
diff --git a/internal/humanapi/policy.go b/internal/humanapi/policy.go
--- a/internal/humanapi/policy.go
+++ b/internal/humanapi/policy.go
@@ -40,6 +40,7 @@ type PolicyGateway interface {
 	PolicyPromote(ctx context.Context, accessToken, repository, class string, minimum int) (promotepkg.Result, error)
 	PolicyPromotionStatus(ctx context.Context, accessToken, repository, class string, number int) (promotepkg.Status, error)
 	PolicyDrill(ctx context.Context, accessToken, repository string, number int) (runrequest.PolicyDrillResult, error)
+	PolicyWrong(ctx context.Context, accessToken, repository string, number int, reason string) (runrequest.PolicyWrongResult, error)
 	// PolicyList, Policy and the two previews are the MergePolicies' pages (B16).
 	PolicyList(ctx context.Context, accessToken string) ([]evidence.PolicyReport, error)
 	Policy(ctx context.Context, accessToken, name string) (evidence.PolicyReport, error)
@@ -104,6 +105,7 @@ func (s *Server) policyRoutes(mux *http.ServeMux, index http.Handler) {
 	mux.HandleFunc("POST /api/policy/repositories/{owner}/{name}/preview", s.policyPreview)
 	mux.HandleFunc("POST /api/policy/repositories/{owner}/{name}/backtest", s.policyBacktest)
 	mux.HandleFunc("POST /api/policy/repositories/{owner}/{name}/drill", s.policyDrill)
+	mux.HandleFunc("POST /api/policy/repositories/{owner}/{name}/wrong", s.policyWrong)
 	mux.HandleFunc("GET /api/policy/repositories/{owner}/{name}/decisions", s.policyRecentDecisions)
 	mux.HandleFunc("GET /api/policy/repositories/{owner}/{name}/decisions/{pr}", s.policyDecisions)
 	mux.HandleFunc("GET /api/policy/policies", s.policyList)
@@ -630,6 +632,37 @@ func (s *Server) policyDrill(w http.ResponseWriter, r *http.Request) {
 	writeJSON(w, out)
 }
 
+// policyWrong records a maintainer's wrong call on a merge, with their reason (CS6).
+func (s *Server) policyWrong(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.policyCaller(w, r)
+	if !ok {
+		return
+	}
+	var in struct {
+		PullRequest int    `json:"pullRequest"`
+		Reason      string `json:"reason"`
+	}
+	if !decodePolicy(w, r, &in) {
+		return
+	}
+	if in.PullRequest < 1 || strings.TrimSpace(in.Reason) == "" {
+		refuseJSON(w, http.StatusBadRequest, "pr_and_reason_required")
+		return
+	}
+	rep, ok := s.report(w, r, p, r.PathValue("owner")+"/"+r.PathValue("name"))
+	if !ok {
+		return
+	}
+	if _, ok := s.maintainerOf(w, r, p, rep.Repository); !ok {
+		return
+	}
+	out, err := s.Policy.Factory.PolicyWrong(r.Context(), p.AccessToken, rep.Repository, in.PullRequest, in.Reason)
+	if !s.forwarded(w, err) {
+		return
+	}
+	writeJSON(w, out)
+}
+
 // requestException is POST /api/policy/exceptions {repository, class, minimum, justification}: a
 // maintainer asks for a class to be promoted on fewer clean decisions than the minimum (MP7).
 func (s *Server) requestException(w http.ResponseWriter, r *http.Request) {
diff --git a/internal/maku/policy.go b/internal/maku/policy.go
--- a/internal/maku/policy.go
+++ b/internal/maku/policy.go
@@ -138,6 +138,16 @@ func (c Client) PolicyDrill(ctx context.Context, repository string, number int)
 	return out, c.policyPost(ctx, path, body, &out)
 }
 
+// PolicyWrong records a maintainer's wrong call on a merge through the broker.
+func (c Client) PolicyWrong(ctx context.Context, repository string, number int, reason string) (runrequest.PolicyWrongResult, error) {
+	var out runrequest.PolicyWrongResult
+	body, err := json.Marshal(map[string]any{"pullRequest": number, "reason": reason})
+	if err != nil {
+		return out, err
+	}
+	return out, c.policyPost(ctx, "/api/policy/repositories/"+policyRepositoryPath(repository)+"/wrong", body, &out)
+}
+
 func policyRepositoryPath(repository string) string {
 	parts := strings.Split(repository, "/")
 	for i := range parts {
diff --git a/internal/runrequest/policy.go b/internal/runrequest/policy.go
--- a/internal/runrequest/policy.go
+++ b/internal/runrequest/policy.go
@@ -164,6 +164,23 @@ func (f Factory) PolicyDrill(ctx context.Context, accessToken, repository string
 	return out, err
 }
 
+// PolicyWrongResult is the pull request a maintainer called wrong.
+type PolicyWrongResult struct {
+	Number int    `json:"number"`
+	URL    string `json:"url"`
+}
+
+// PolicyWrong records a maintainer's wrong call on a merge, with their reason (correctness signals CS6).
+func (f Factory) PolicyWrong(ctx context.Context, accessToken, repository string, number int, reason string) (PolicyWrongResult, error) {
+	var out PolicyWrongResult
+	body, err := json.Marshal(map[string]any{"repository": repository, "pullRequest": number, "reason": reason})
+	if err != nil {
+		return out, err
+	}
+	err = f.call(ctx, http.MethodPost, accessToken, "/v1/policy/wrong", bytes.NewReader(body), &out)
+	return out, err
+}
+
 // InstallInfo is the factory's GET /v1/install answer: its banner codes and bounded non-sensitive
 // environment metadata (never a repository name).
 type InstallInfo struct {
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/api ./internal/factory/promote ./internal/humanapi ./internal/app ./internal/maku ./internal/runrequest`
Expected: `ok` for the six packages.

- [ ] **Step 5: Commit**

```bash
git add internal
git commit -m "feat(cli): report a wrong call with maku policy wrong"
```

---

### Task 4: The audit

**Files:**
- Create: `internal/factory/reconciler/audit.go`
- Modify: `internal/factory/config/mergepolicy.go`, `internal/factory/meaning/{sentence,input}.go`, `internal/factory/reconciler/{ledger,merge,implement,reconciler}.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `web/src/reasons.ts`, `internal/summary/waiting.go`, `internal/factory/policyview/{bindings,service,timeline}.go`, `internal/factory/promote/promote.go`, `internal/factory/api/evidence.go`, `internal/factory/evidence/service.go`
- Generated: `config/crd/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml`
- Test: `internal/factory/reconciler/audit_test.go` (new), `internal/factory/config/mergepolicy_test.go`, `internal/factory/meaning/input_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/factory/promote/promote_test.go`

**Interfaces:**
- Consumes: `meaning.Unchecked`, `meaning.ProsePath` (Task 1), `WrongLabel`, `Merge.Wrong`, `markWrong` (Task 2)
- Produces:
  - `MergeGuardrails.AuditEvery int`, `config.DefaultAuditEvery = 5`, `(MergeGuardrails).Audit() int`
  - `meaning.RulesOf(cfg *config.Config) Rules`; `meaning.For`, `OfRepository` and `OfPolicy` take a last argument `rules Rules`
  - `reconciler.AuditLabel(class string) string`, `auditState{Asked, Open bool; Alone int; Wrong bool}`, `auditReason(a auditState, every int) string`, `(*Reconciler).audited`, `.auditState`, `.settleAudit`, `.askedHead`, `.trustedEvent`
  - Reasons `audit_sample`, `audit_pending`, `unchecked_change`, `reentered_audit_answered`
  - `narrate.Audit(t *v1alpha1.Task, policy string, every int, approve bool) Event`

The whole rule is `auditReason`, a pure function. With the default of five:

| Merges alone since the last answered question was asked | No question open | A question open |
|---|---|---|
| 0 to 3 | Merge | Merge |
| 4 to 7 | Ask (`audit_sample`) | Merge |
| 8 or more | Ask | Wait (`audit_pending`) |

- [ ] **Step 1: Write the failing tests**

Create `internal/factory/reconciler/audit_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

// CS4, one in five: four merges alone, then a question; four more while it waits, then nothing.
func TestAuditReason(t *testing.T) {
	for name, c := range map[string]struct {
		st   auditState
		want string
	}{
		"the fourth merges alone":                {auditState{Alone: 3}, ""},
		"the fifth is asked":                     {auditState{Alone: 4}, reasonAuditSample},
		"it goes on while one waits":             {auditState{Alone: 4, Open: true}, ""},
		"up to the next one due":                 {auditState{Alone: 7, Open: true}, ""},
		"then every decision waits":              {auditState{Alone: 8, Open: true}, reasonAuditPending},
		"a new head of an audit is still asked":  {auditState{Alone: 0, Asked: true}, reasonAuditSample},
		"an audit closed as stale answers none":  {auditState{Alone: 8}, reasonAuditSample},
		"a policy that merged many before CS4":   {auditState{Alone: 30}, reasonAuditSample},
		"and waits at once while it is answered": {auditState{Alone: 30, Open: true}, reasonAuditPending},
	} {
		if got := auditReason(c.st, 5); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for every := 2; every <= 10; every++ { // an absent maintainer: never more than 2*(every-1) alone
		st := auditState{}
		for range 100 {
			switch auditReason(st, every) {
			case "":
				st.Alone++
			case reasonAuditSample:
				st.Open = true
			}
		}
		if st.Alone != 2*(every-1) {
			t.Errorf("one in %d: %d merges alone after the last answer, want %d", every, st.Alone, 2*(every-1))
		}
	}
}

// auditRig is mergeRig with a live prose policy, docs, and its reviewer's approve of the head.
func auditRig(t *testing.T) *rig {
	t.Helper()
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	cfg := g.r.Cfg.Current()
	cfg.Templates = map[string]config.Template{"solo": {Roles: []string{"implementer", "reviewer"}}}
	cfg.Repositories[0].Classes = map[string]config.Class{"docs": {Live: true, AllowedFiles: []string{`^.+\.md$`}}}
	predict(t, g, "docs")
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	at := metav1.NewTime(now.Add(-20 * time.Minute))
	tk.Status.Verdict = "approve"
	tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "initial", Phase: "Succeeded",
		Started: &at, Finished: &at, Verdict: "approve", HeadSHA: "abc"})
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetFiles(map[string]string{testFile: "Old prose.\n"}, map[string]string{testFile: "New prose.\n"})
	return g
}

// mergedAlone gives docs n merges of its own, one an hour, the newest an hour ago, on GitHub only:
// what a rebuilt factory reads.
func mergedAlone(g *rig, n int) {
	for i := range n {
		g.f.SetPR(forge.PR{Number: 100 + i, State: "MERGED", MergedBy: merger, MergedAt: now.Add(-time.Duration(n-i) * time.Hour),
			Labels: []string{AutoMergedLabel("docs")}})
	}
}

// asked is pull request n, audited at head "asked" the given time ago, now in state with labels.
func asked(g *rig, n int, state, head string, ago time.Duration, labels ...string) {
	g.f.SetPR(forge.PR{Number: n, State: state, HeadSHA: head, MergedBy: "Smana", Labels: append([]string{AuditLabel("docs")}, labels...)})
	evs := []forge.LabelEvent{{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-ago)}}
	for _, l := range labels {
		evs = append(evs, forge.LabelEvent{Actor: merger, Label: l, At: now.Add(-ago)})
	}
	g.f.SetEvents(n, evs...)
	g.f.SetComments(n, forge.Comment{Author: "ogenki-agent-factory[bot]", At: now.Add(-ago),
		Body: "<!-- agent-factory-decision head=asked class=docs decision=human:audit_sample files=1/5 lines=2/100 reviewer=m -->"})
}

// CS4: the count survives a lost cluster (labels only), and an unanswered audit stops the policy.
func TestALiveProsePolicyIsAudited(t *testing.T) {
	const h = time.Hour
	for name, c := range map[string]struct {
		set    func(*rig)
		reason string // "" merges alone
	}{
		"three merges since the start":             {func(g *rig) { mergedAlone(g, 3) }, ""},
		"the fifth decision":                       {func(g *rig) { mergedAlone(g, 4) }, reasonAuditSample},
		"an agreed audit restarts the count":       {func(g *rig) { mergedAlone(g, 6); asked(g, 50, "MERGED", "asked", 3*h+h/2) }, ""},
		"an audit waits, the next is not due":      {func(g *rig) { mergedAlone(g, 7); asked(g, 50, "OPEN", "asked", 3*h) }, ""},
		"an audit waits, the next is due":          {func(g *rig) { mergedAlone(g, 8); asked(g, 50, "OPEN", "asked", 4*h) }, reasonAuditPending},
		"an audit the factory closed is no answer": {func(g *rig) { mergedAlone(g, 5); asked(g, 50, "CLOSED", "asked", h/2, labelStale) }, reasonAuditSample},
		"an audit label nobody trusted put is none": {func(g *rig) {
			mergedAlone(g, 8)
			asked(g, 50, "OPEN", "asked", h)
			g.f.SetEvents(50, forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now})
		}, reasonAuditSample},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			c.set(g)
			tk := g.reconcile(t, "3buqdlot", 1)
			if c.reason == "" {
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Added(12)) != 0 {
					t.Fatalf("%s %s %v, want a merge", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
				}
				return
			}
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != c.reason || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s armed=%v, want %s", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.reason)
			}
			if got := slices.Contains(g.f.Added(12), AuditLabel("docs")); got != (c.reason == reasonAuditSample) {
				t.Fatalf("labelled an audit: %v (%s)", got, c.reason)
			}
		})
	}
}

// The question names the policy and the rate, and carries the decision's record, which the evidence
// and the settling both read.
func TestAnAuditAsksOnThePullRequest(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().MergeGuardrails.AuditEvery = 3
	mergedAlone(g, 2)
	g.reconcile(t, "3buqdlot", 2)
	c := strings.Join(g.f.Comments(12), "\n")
	for _, want := range []string{"Policy `docs` would have merged this. Maku asks you about one in three: merge it unchanged if you agree.",
		"at most 2 more", "head=abc class=docs decision=human:audit_sample ", " signal=none "} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in:\n%s", want, c)
		}
	}
}

// refusing is a merger GitHub refuses labels to.
type refusing struct{ *forgetest.Fake }

func (refusing) AddLabels(context.Context, int, ...string) error { return errors.New("github down") }

// A question GitHub did not record is not asked, and nothing merges in its place.
func TestAnUnwrittenAuditMergesNothing(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 4)
	g.r.Merger = refusing{g.f}
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyFor("3buqdlot")}); err == nil || len(g.f.Armed()) != 0 {
		t.Fatalf("err=%v armed=%v, want an error and no merge", err, g.f.Armed())
	}
}

// Owner decision 8 of 2026-11-26: a close, or any change before the merge, is a wrong call. It is
// read from GitHub by the policy's next decision, so a lost Task loses nothing, and it pauses the
// policy even where maxFollowUps is 0.
func TestAnAnsweredAuditIsSettled(t *testing.T) {
	for name, c := range map[string]struct {
		state, head string
		takenBack   bool
		wrong       bool
	}{
		"merged unchanged": {state: "MERGED", head: "asked"},
		"merged changed":   {state: "MERGED", head: "other", wrong: true},
		"closed":           {state: "CLOSED", head: "asked", wrong: true},
		"closed, and a maintainer took the call back": {state: "CLOSED", head: "asked", takenBack: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			asked(g, 50, c.state, c.head, time.Hour)
			if c.takenBack {
				g.f.SetEvents(50, forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-time.Hour)},
					forge.LabelEvent{Actor: merger, Label: WrongLabel, At: now.Add(-50 * time.Minute)},
					forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-40 * time.Minute), Removed: true})
			}
			g.f.SetLabelEvents(true) // AddLabels records the merger's event, as GitHub does
			tk := g.reconcile(t, "3buqdlot", 1)
			if got := slices.Contains(g.f.Added(50), WrongLabel); got != c.wrong {
				t.Fatalf("labelled wrong: %v, want %v", got, c.wrong)
			}
			if c.wrong && tk.Status.Reason != "class_paused" || !c.wrong && tk.Status.Phase != v1alpha1.PhaseAutoMerging {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// The task that asked settles its own audit when it ends, without waiting for the next decision.
func TestAnAuditsOwnTaskSettlesIt(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 4)
	g.reconcile(t, "3buqdlot", 2)
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.State = "CLOSED"
	g.f.SetPR(pr)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseClosed || !slices.Contains(g.f.Added(12), WrongLabel) {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
	}
}

// The question offers an approval: the merger then merges the audited commit, and is not asked again.
func TestAnApprovedAuditMerges(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	mergedAlone(g, 4)
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != reasonAuditSample {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "approve this pull request") {
		t.Fatalf("no offer in:\n%s", c)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = append(pr.Reviews, forge.Review{ID: 7, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)})
	g.f.SetPR(pr)
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// CS2's belt: whatever the policy's patterns, a live unchecked policy merges prose files only.
func TestAnUncheckedPolicyMergesProseOnly(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().Repositories[0].Classes["docs"] = config.Class{Live: true, AllowedFiles: []string{`^docs/.+$`, `^.+\.(md|go)$`}}
	g.f.SetFiles(map[string]string{"main.go": "a\n"}, map[string]string{"main.go": "b\n"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonUnchecked || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}
````

````diff
diff --git a/internal/factory/config/mergepolicy_test.go b/internal/factory/config/mergepolicy_test.go
--- a/internal/factory/config/mergepolicy_test.go
+++ b/internal/factory/config/mergepolicy_test.go
@@ -69,6 +69,12 @@ func TestHarnessProfilesAndGuardrailsValidate(t *testing.T) {
 		"an operator":      {Config{PolicyManagement: PolicyManagement{Operators: []string{"Smana"}}}, ""},
 		"a bad operator":   {Config{PolicyManagement: PolicyManagement{Operators: []string{"not a login"}}}, "operators"},
 		"a year of grant":  {Config{MergeGuardrails: MergeGuardrails{MaxGrantLifetime: Duration{MaxGrantLifetime}}}, ""},
+		"no audit rate":    {Config{}, ""},
+		"every second":     {Config{MergeGuardrails: MergeGuardrails{AuditEvery: 2}}, ""},
+		"every tenth":      {Config{MergeGuardrails: MergeGuardrails{AuditEvery: 10}}, ""},
+		"every one":        {Config{MergeGuardrails: MergeGuardrails{AuditEvery: 1}}, "auditEvery"},
+		"every eleventh":   {Config{MergeGuardrails: MergeGuardrails{AuditEvery: 11}}, "auditEvery"},
+		"a negative rate":  {Config{MergeGuardrails: MergeGuardrails{AuditEvery: -1}}, "auditEvery"},
 		"negative grant":   {Config{MergeGuardrails: MergeGuardrails{MaxGrantLifetime: Duration{-time.Hour}}}, "maxGrantLifetime"},
 		"too long a grant": {Config{MergeGuardrails: MergeGuardrails{MaxGrantLifetime: Duration{MaxGrantLifetime + time.Hour}}}, "maxGrantLifetime"},
 	} {
@@ -94,6 +100,9 @@ func TestGrantLifetimeDefaultsToNinetyDays(t *testing.T) {
 	if got := (MergeGuardrails{}).GrantLifetime(); got != 90*24*time.Hour {
 		t.Fatal(got)
 	}
+	if a, b := (MergeGuardrails{}).Audit(), (MergeGuardrails{AuditEvery: 3}).Audit(); a != DefaultAuditEvery || b != 3 {
+		t.Fatalf("audit rates %d %d", a, b)
+	}
 	if got := (MergeGuardrails{MaxGrantLifetime: Duration{time.Hour}}).GrantLifetime(); got != time.Hour {
 		t.Fatal(got)
 	}
diff --git a/internal/factory/meaning/input_test.go b/internal/factory/meaning/input_test.go
--- a/internal/factory/meaning/input_test.go
+++ b/internal/factory/meaning/input_test.go
@@ -13,17 +13,17 @@ import (
 func TestFor(t *testing.T) {
 	rc := &config.Repository{Name: "o/n", Classes: map[string]config.Class{"docs-links": {Live: true}, "docs": {AllowedFiles: []string{`^.+\.md$`}}},
 		Merge: config.Merge{VerifyFor: config.Duration{Duration: 30 * time.Minute}, RevertWindow: config.Duration{Duration: 168 * time.Hour}}}
-	in, ok := meaning.For(rc, "docs-links")
+	in, ok := meaning.For(rc, "docs-links", meaning.InForce)
 	if !ok || in.Mode != config.ModeLive || in.VerifyFor != 30*time.Minute || in.RevertWindow != 168*time.Hour {
 		t.Fatalf("%+v", in)
 	}
-	if s := meaning.OfRepository(rc, "docs"); s == nil || s.Lead != "Merges nothing here:" {
+	if s := meaning.OfRepository(rc, "docs", meaning.InForce); s == nil || s.Lead != "Merges nothing here:" {
 		t.Fatalf("an unmarked class is off: %+v", s)
 	}
-	if meaning.OfRepository(rc, "nope") != nil {
+	if meaning.OfRepository(rc, "nope", meaning.InForce) != nil {
 		t.Fatal("an undeclared class has no sentence")
 	}
-	if s := meaning.OfPolicy("docs", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^.+\.md$`}}}); s.Lead != "Would merge without you when" || !s.Prose {
+	if s := meaning.OfPolicy("docs", config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^.+\.md$`}}}, meaning.InForce); s.Lead != "Would merge without you when" || !s.Prose {
 		t.Fatalf("%+v", s)
 	}
 }
diff --git a/internal/factory/narrate/narrate_test.go b/internal/factory/narrate/narrate_test.go
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -950,6 +950,7 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"LessonLearned":            {LessonLearned(tk, 99, rooms.Lesson{ID: "L-1", Number: 1, Class: "docs", Text: "Run checks"}), ClassChanged},
 		"LessonForgotten":          {LessonForgotten(tk, 100, rooms.Lesson{ID: "L-1", Number: 1, Text: "Run checks"}), ClassChanged},
 		"LessonRefused":            {LessonRefused(tk, 101, "alice", "Write the lesson text after `/factory remember`."), ClassNeedsYou},
+		"Audit":                    {Audit(tk, "docs", 5, false), ClassNeedsYou},
 		"WrongCall":                {WrongCall([]string{"factory/auto-merged:docs"}, 7, now.Add(-49*time.Hour), now, ""), ClassChanged},
 		"ApprovalReused":           {ApprovalReused(tk, "Smana", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "same_files", []string{"go.sum"}), ClassChanged},
 	}
diff --git a/internal/factory/promote/promote_test.go b/internal/factory/promote/promote_test.go
--- a/internal/factory/promote/promote_test.go
+++ b/internal/factory/promote/promote_test.go
@@ -111,7 +111,7 @@ func TestOpenPromotesOneLineWithItsEvidence(t *testing.T) {
 	// Correctness signals CS7: the body says what the policy will merge and what checks it, and
 	// names the judge of every count.
 	// W1: the sentence is meaning.Build's, for the binding the pull request turns live.
-	in, _ := meaning.For(s.Cfg.Current().RepositoryFor("Smana/ai-native-ref"), "docs")
+	in, _ := meaning.For(s.Cfg.Current().RepositoryFor("Smana/ai-native-ref"), "docs", meaning.InForce)
 	in.Mode = config.ModeLive
 	for _, want := range []string{"Once merged: " + meaning.Build(in).Text, "**Meaning checked by** nothing: this is prose", "20 agreed decisions (minimum 20)",
 		"0 wrong calls", "rollback drill done", "Agreed decisions:", "/pull/42", "/pull/43", "never merges it"} {
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/config ./internal/factory/meaning ./internal/factory/reconciler ./internal/factory/narrate -run 'Audit|Unchecked|Unwritten|Narration|MergePolicy|Guardrail|OfRepository'`
Expected: FAIL to build, `unknown field AuditEvery`, `undefined: DefaultAuditEvery`, `too many arguments in call to meaning.For`.

- [ ] **Step 3: Write the setting, the rule and its place in the gate**

Create `internal/factory/reconciler/audit.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
)

// AuditLabel marks a pull request a live policy would have merged and asked a maintainer about
// (correctness signals CS4). With AutoMergedLabel it is the whole ledger of the audit: a rebuild
// that loses every Task still counts the merges since the last answered one.
func AuditLabel(class string) string { return "factory/audit:" + class }

// The hand-offs of a live policy that nothing checks for meaning (CS2, CS4).
const (
	reasonAuditSample  = "audit_sample"     // this one is the maintainer's to answer
	reasonAuditPending = "audit_pending"    // an earlier one is, and the policy merged all it may meanwhile
	reasonUnchecked    = "unchecked_change" // a changed file is not prose, and nothing checks its meaning
)

// auditedClass reports whether class merges alone with nothing checking the meaning of its changes.
func auditedClass(class string, cl config.Class) bool {
	return cl.Live && meaning.Unchecked(class, cl)
}

// auditReads bounds the audits one decision reads, newest first: each costs a read of its label's
// events. An older answer that is not read only makes the count higher, so the audit comes sooner.
const auditReads = 20

// auditState is where a policy stands between two answers.
type auditState struct {
	Asked bool // the pull request being decided is itself an audit
	Open  bool // another audit waits for its answer
	Alone int  // the merges without a person since the newest answered audit was asked
	Wrong bool // reading it found a new wrong call
}

// auditReason is CS4's rule: every every-th decision that would merge waits for a maintainer. While
// one waits the policy goes on until the next is due, and then waits: at most 2*(every-1) merges
// follow an answer, whatever the maintainer does. "" lets the merge go.
func auditReason(a auditState, every int) string {
	switch {
	case a.Asked:
		return reasonAuditSample // a new head of an audited pull request is still the maintainer's
	case a.Alone < every-1:
		return ""
	case !a.Open:
		return reasonAuditSample
	case a.Alone < 2*(every-1):
		return ""
	}
	return reasonAuditPending
}

// audited is d, or the hand-off that replaces it: the last word on every merge a policy makes on
// its own (never on a maintainer's approval), so no unchecked policy merges outside the audit. The
// label is written before the hand-off: without it the count would not see the question, so a
// refused write is an error the pass retries.
func (r *Reconciler) audited(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, in ArmInputs, classes map[string]config.Class, d ArmDecision) (ArmDecision, error) {
	if d.Verdict != "arm" || d.Reason == "maintainer_approved" || !auditedClass(d.Matched, classes[d.Matched]) {
		return d, nil
	}
	hold := func(reason string) ArmDecision {
		return ArmDecision{Verdict: "human", Reason: reason, Matched: d.Matched, Rows: d.Rows, Shadows: d.Shadows}
	}
	if slices.ContainsFunc(filefence.Paths(in.Stats), func(p string) bool { return !meaning.ProsePath(p) }) {
		return hold(reasonUnchecked), nil
	}
	rc := r.repo(cfg, t)
	st, err := r.auditState(ctx, cfg, rc, d.Matched, in.PR.Number)
	if err != nil {
		return d, err
	}
	if st.Wrong { // found after this pass read the breaker
		paused, err := r.paused(ctx, cfg, rc, d.Matched)
		if err != nil {
			return d, err
		}
		if paused {
			return hold("class_paused"), nil
		}
	}
	why := auditReason(st, cfg.MergeGuardrails.Audit())
	if why == "" {
		return d, nil
	}
	if why == reasonAuditSample && !st.Asked {
		if err := r.merger(ctx).AddLabels(ctx, in.PR.Number, AuditLabel(d.Matched)); err != nil {
			return d, fmt.Errorf("label the audit of #%d: %w", in.PR.Number, err)
		}
	}
	return hold(why), nil
}

// auditState reads class's audits and merges from GitHub, at every decision: a maintainer answers
// at any time. n is the pull request being decided. The merges of this process whose label is not
// written yet are on their Tasks.
func (r *Reconciler) auditState(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, n int) (auditState, error) {
	audits, err := r.merger(ctx).PullsWithLabel(ctx, AuditLabel(class))
	if err != nil {
		return auditState{}, fmt.Errorf("read the audits: %w", err)
	}
	var st auditState
	var answered time.Time // when the newest answered audit was asked
	for _, p := range audits[:min(len(audits), auditReads)] {
		ev, ok, err := r.trustedEvent(ctx, rc, p, AuditLabel(class))
		if err != nil {
			return auditState{}, fmt.Errorf("read the audits: %w", err)
		}
		switch {
		case !ok:
		case p.Number == n:
			st.Asked = true
		case p.State == "OPEN":
			st.Open = true
		case slices.Contains(p.Labels, labelStale) && p.State == "CLOSED": // the factory closed it: no answer
		default:
			wrong, err := r.settleAudit(ctx, cfg, class, p)
			if err != nil {
				return auditState{}, err
			}
			st.Wrong = st.Wrong || wrong
			if ev.At.After(answered) {
				answered = ev.At
			}
		}
	}
	merged, err := r.merger(ctx).PullsWithLabel(ctx, AutoMergedLabel(class))
	if err != nil {
		return auditState{}, fmt.Errorf("read the audits: %w", err)
	}
	alone := map[int]bool{}
	for _, p := range merged {
		if p.MergedAt.After(answered) {
			alone[p.Number] = true
		}
	}
	var l v1alpha1.TaskList
	if err := r.Client.List(ctx, &l, client.InNamespace(r.Namespace)); err != nil {
		return auditState{}, err
	}
	for i := range l.Items {
		o := &l.Items[i]
		if ref := o.Status.PullRequest; ref != nil && ref.ArmedAt != nil && ref.ArmedAt.After(answered) &&
			classOf(o) == class && r.onRepo(cfg, o, rc) {
			alone[ref.Number] = true
		}
	}
	st.Alone = len(alone)
	return st, nil
}

// settleAudit writes the outcome of an audit a maintainer answered: WrongLabel when they closed it,
// or merged another commit than the one it was asked at (owner decision 8 of 2026-11-26: any
// change, whatever its size). An agreement writes nothing. It reports a wrong call it wrote.
func (r *Reconciler) settleAudit(ctx context.Context, cfg *config.Config, class string, p forge.LabelledPull) (bool, error) {
	key := fmt.Sprintf("%s#%d", class, p.Number)
	if _, done := r.settled.Load(key); done || slices.Contains(p.Labels, WrongLabel) {
		return false, nil
	}
	evs, err := r.gh(ctx).LabelHistory(ctx, p.Number, WrongLabel)
	if err != nil {
		return false, fmt.Errorf("settle the audit of #%d: %w", p.Number, err)
	}
	wrong := false
	switch {
	case len(evs) > 0: // it was a wrong call, and a maintainer took it back
	case p.State != "MERGED":
		wrong = true
	default:
		pr, err := r.gh(ctx).PullRequest(ctx, p.Number)
		if err != nil {
			return false, fmt.Errorf("settle the audit of #%d: %w", p.Number, err)
		}
		asked, err := r.askedHead(ctx, cfg, class, p.Number)
		if err != nil {
			return false, fmt.Errorf("settle the audit of #%d: %w", p.Number, err)
		}
		if asked == "" {
			r.log().Warn("an audit without its record: neither an agreement nor a wrong call", "pr", p.Number, "class", class)
		}
		wrong = asked != "" && pr.HeadSHA != asked
	}
	if wrong {
		if err := r.merger(ctx).AddLabels(ctx, p.Number, WrongLabel); err != nil {
			return false, fmt.Errorf("settle the audit of #%d: %w", p.Number, err)
		}
	}
	r.settled.Store(key, true)
	return wrong, nil
}

// askedHead is the commit pull request n was audited at for class: its first audit record, since a
// later one follows a change.
func (r *Reconciler) askedHead(ctx context.Context, cfg *config.Config, class string, n int) (string, error) {
	cs, err := r.gh(ctx).AllComments(ctx, n)
	if err != nil {
		return "", err
	}
	re := regexp.MustCompile(`agent-factory-decision head=([^ ]+) class=` + regexp.QuoteMeta(class) + ` decision=human:` + reasonAuditSample + ` `)
	head, at := "", time.Time{}
	for _, c := range cs {
		if !forge.SameLogin(c.Author, cfg.FactoryLogin) || (head != "" && !c.At.Before(at)) {
			continue
		}
		if m := re.FindStringSubmatch(c.Body); m != nil {
			head, at = m[1], c.At
		}
	}
	return head, nil
}
````

````diff
diff --git a/internal/factory/api/evidence.go b/internal/factory/api/evidence.go
--- a/internal/factory/api/evidence.go
+++ b/internal/factory/api/evidence.go
@@ -268,7 +268,7 @@ func (s *Server) visibleWithReads(cfg *config.Config, p evidence.PolicyReport, b
 	p.Bindings = nil
 	for _, repo := range slices.Sorted(slices.Values(repos)) {
 		rc := cfg.RepositoryFor(repo)
-		if in, ok := meaning.For(rc, p.Name); ok {
+		if in, ok := meaning.For(rc, p.Name, meaning.RulesOf(cfg)); ok {
 			cl, _ := rc.Class(p.Name)
 			p.Bindings = append(p.Bindings, evidence.BindingMeaning{Repository: rc.Name, Mode: in.Mode, Meaning: meaning.Build(in),
 				HoldoutChecks: cl.HoldoutChecks, ProtectedFiles: cl.ProtectedFiles})
diff --git a/internal/factory/config/mergepolicy.go b/internal/factory/config/mergepolicy.go
--- a/internal/factory/config/mergepolicy.go
+++ b/internal/factory/config/mergepolicy.go
@@ -166,6 +166,11 @@ type MergeGuardrails struct {
 	MaxPatchFiles    int      `json:"maxPatchFiles,omitempty"`
 	MaxModifiedLines int      `json:"maxModifiedLines,omitempty"`
 	MaxPerDay        int      `json:"maxPerDay,omitempty"`
+	// AuditEvery is how often a live policy that nothing checks for meaning asks a maintainer: every
+	// AuditEvery-th decision that would merge waits for one (correctness signals CS4). 2 to 10; 0 is
+	// DefaultAuditEvery. There is no value that turns the audit off.
+	// +kubebuilder:validation:Maximum=10
+	AuditEvery int `json:"auditEvery,omitempty"`
 	// MaxGrantLifetime caps a saved approval grant's life from its creation or last renewal (merge
 	// policy stage 5): the factory's lookup expires an older grant. 0 is DefaultGrantLifetime.
 	MaxGrantLifetime Duration `json:"maxGrantLifetime,omitzero"`
@@ -201,6 +206,12 @@ const (
 	MaxGrantLifetime     = 365 * 24 * time.Hour
 )
 
+// DefaultAuditEvery is CS4's one in five: at most eight merges alone between two answers.
+const DefaultAuditEvery = 5
+
+// Audit is AuditEvery in force: DefaultAuditEvery when unset.
+func (g MergeGuardrails) Audit() int { return cmp.Or(g.AuditEvery, DefaultAuditEvery) }
+
 // GrantLifetime is the cap in force: MaxGrantLifetime, or DefaultGrantLifetime when unset.
 func (g MergeGuardrails) GrantLifetime() time.Duration {
 	if g.MaxGrantLifetime.Duration == 0 {
@@ -337,6 +348,9 @@ func (c *Config) validateMergePolicy(bad func(string, ...any)) {
 			bad("mergeGuardrails.%s must be 0 (no guardrail) or more", f.key)
 		}
 	}
+	if n := g.AuditEvery; n != 0 && (n < 2 || n > 10) {
+		bad("mergeGuardrails.auditEvery must be 0 (the default, %d) or 2 to 10", DefaultAuditEvery)
+	}
 	for _, p := range g.ProtectedFiles {
 		if _, err := regexp.Compile(p); err != nil || p == "" {
 			bad("mergeGuardrails.protectedFiles %q is not a regular expression", p)
diff --git a/internal/factory/evidence/service.go b/internal/factory/evidence/service.go
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -702,7 +702,7 @@ func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repo
 		demoted = s.Demoted(rc.Name)
 	}
 	for _, c := range s.classes(cfg, rc, file) {
-		cr := ClassReport{Class: c.name, Source: c.source, Mode: c.mode, Meaning: meaning.OfRepository(rc, c.name)}
+		cr := ClassReport{Class: c.name, Source: c.source, Mode: c.mode, Meaning: meaning.OfRepository(rc, c.name, meaning.RulesOf(cfg))}
 		if e, ok := classes[c.name]; ok {
 			cr.Evidence = &e
 		}
@@ -861,7 +861,8 @@ func (s *Service) Policies(ctx context.Context) []PolicyReport {
 
 // Policy is the served MergePolicy name (B16), ErrUnknownPolicy when the factory serves none.
 func (s *Service) Policy(ctx context.Context, name string) (PolicyReport, error) {
-	p, ok := s.Cfg.Current().Policies[name]
+	cfg := s.Cfg.Current()
+	p, ok := cfg.Policies[name]
 	if !ok {
 		return PolicyReport{}, ErrUnknownPolicy
 	}
@@ -870,7 +871,7 @@ func (s *Service) Policy(ctx context.Context, name string) (PolicyReport, error)
 		return PolicyReport{}, fmt.Errorf("evidence: policy manifest: %w", err)
 	}
 	r := PolicyReport{Name: name, Generation: p.Generation, Spec: *p.Spec.DeepCopy(), Manifest: string(m), ManifestPath: "mergepolicy-" + name + ".yaml",
-		Meaning: meaning.OfPolicy(name, p.Spec)}
+		Meaning: meaning.OfPolicy(name, p.Spec, meaning.RulesOf(cfg))}
 	if s.PolicyStatus != nil {
 		if st, ok := s.PolicyStatus(ctx, name); ok {
 			r.Status = st.Status
diff --git a/internal/factory/meaning/input.go b/internal/factory/meaning/input.go
--- a/internal/factory/meaning/input.go
+++ b/internal/factory/meaning/input.go
@@ -15,20 +15,20 @@ func ModeOf(cl config.Class) string {
 	return config.ModeDisabled
 }
 
-// For is the Input of repository rc's class name (its binding of the policy, resolved), under the
-// rules in force; false when rc declares no such class.
-func For(rc *config.Repository, name string) (Input, bool) {
+// For is the Input of repository rc's class name (its binding of the policy, resolved), under rules
+// (RulesOf the factory's config); false when rc declares no such class.
+func For(rc *config.Repository, name string, rules Rules) (Input, bool) {
 	cl, ok := rc.Class(name)
 	if !ok {
 		return Input{}, false
 	}
 	return Input{Name: name, Class: cl, Mode: ModeOf(cl), VerifyFor: rc.Merge.VerifyFor.Duration,
-		RevertWindow: rc.Merge.RevertWindow.Duration, AutoRevert: rc.Merge.AutoRevert, Rules: InForce}, true
+		RevertWindow: rc.Merge.RevertWindow.Duration, AutoRevert: rc.Merge.AutoRevert, Rules: rules}, true
 }
 
 // OfRepository is the sentence of repository rc's class name, nil when rc declares no such class.
-func OfRepository(rc *config.Repository, name string) *Sentence {
-	in, ok := For(rc, name)
+func OfRepository(rc *config.Repository, name string, rules Rules) *Sentence {
+	in, ok := For(rc, name, rules)
 	if !ok {
 		return nil
 	}
@@ -38,8 +38,7 @@ func OfRepository(rc *config.Repository, name string) *Sentence {
 
 // OfPolicy is the sentence of a policy read without a repository: its own fields, no mode. One with
 // no allowedFiles leaves them to each binding, so whether it is prose is not known here.
-func OfPolicy(name string, spec config.PolicySpec) Sentence {
-	rules := InForce
+func OfPolicy(name string, spec config.PolicySpec, rules Rules) Sentence {
 	rules.UncheckedStaysShadow = rules.UncheckedStaysShadow && len(spec.AllowedFiles) > 0
 	return Build(Input{Name: name, Class: spec.Class(), Rules: rules})
 }
diff --git a/internal/factory/meaning/sentence.go b/internal/factory/meaning/sentence.go
--- a/internal/factory/meaning/sentence.go
+++ b/internal/factory/meaning/sentence.go
@@ -20,9 +20,17 @@ type Rules struct {
 	WrongLabel           bool
 }
 
-// InForce is the rules this build enforces, so no surface promises a rule the gate does not apply.
-// Each field turns on in the commit that enforces its rule.
-var InForce = Rules{UncheckedStaysShadow: true}
+// InForce is the rules this build enforces, at the default audit rate; RulesOf reads a factory's own.
+var InForce = Rules{UncheckedStaysShadow: true, AuditEvery: config.DefaultAuditEvery}
+
+// RulesOf is InForce at the audit rate cfg sets.
+func RulesOf(cfg *config.Config) Rules {
+	r := InForce
+	if cfg != nil {
+		r.AuditEvery = cfg.MergeGuardrails.Audit()
+	}
+	return r
+}
 
 // Input is one policy, or one repository's binding of it.
 type Input struct {
diff --git a/internal/factory/narrate/narrate.go b/internal/factory/narrate/narrate.go
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -585,6 +585,19 @@ func Reminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time, appr
 	return Event{Key: fmt.Sprintf("%s%d-%d", remindPrefix, len(t.Status.Runs), quietSince.Unix()), Class: ClassNeedsYou, Body: body}
 }
 
+// Audit asks a maintainer about a merge policy would have made on its own (correctness signals CS4):
+// one in every. approve is whether their approval lets the merger merge it.
+func Audit(t *v1alpha1.Task, policy string, every int, approve bool) Event {
+	how := "approve this pull request (a GitHub review by a maintainer), and the merger merges it"
+	if n := t.Status.PullRequest.Number; !approve {
+		how = summ.MergeHow(t.Spec.Repository, n, false)
+	}
+	return Event{Key: fmt.Sprintf("human-audit_sample-%d", len(t.Status.Runs)), Class: ClassNeedsYou,
+		Body: fmt.Sprintf("Policy `%s` would have merged this. Maku asks you about one in %s: merge it unchanged if you agree.\n\n"+
+			"To merge: %s. Changing it first, or closing it, records a wrong call. It stays open until you answer; meanwhile `%s` "+
+			"merges at most %d more without you.", policy, cardinal(every), how, policy, every-1)}
+}
+
 // PolicyOf is the policy a pull request's labels name, "" for none, and whether Maku audited it.
 func PolicyOf(labels []string) (policy string, audited bool) {
 	for _, prefix := range []string{"factory/audit:", "factory/auto-merged:", "factory/merged:"} {
@@ -638,6 +651,14 @@ func cut(s string, n int) string {
 	return s
 }
 
+func cardinal(n int) string {
+	words := []string{2: "two", 3: "three", 4: "four", 5: "five", 6: "six", 7: "seven", 8: "eight", 9: "nine", 10: "ten"}
+	if n >= 2 && n < len(words) {
+		return words[n]
+	}
+	return fmt.Sprint(n)
+}
+
 // RemindedSince is the latest quiet-spell start a reminder of the task's current stay was keyed
 // on, posted or still in the outbox. The reconciler never lets a spell start before it: a
 // maintainer comment that later leaves GitHub's read window must not restart an older spell.
diff --git a/internal/factory/policyview/bindings.go b/internal/factory/policyview/bindings.go
--- a/internal/factory/policyview/bindings.go
+++ b/internal/factory/policyview/bindings.go
@@ -145,7 +145,7 @@ func CheckPolicy(cfg *config.Config, name string, spec config.PolicySpec, ns str
 	if err != nil {
 		return PolicyPreview{Errors: []string{err.Error()}}
 	}
-	words := meaning.OfPolicy(name, spec)
+	words := meaning.OfPolicy(name, spec, meaning.RulesOf(cfg))
 	pv := PolicyPreview{Valid: true, Manifest: string(m), ManifestPath: "mergepolicy-" + name + ".yaml", Meaning: &words}
 	for _, rc := range cfg.Repos() {
 		i := slices.IndexFunc(rc.Bindings, func(b config.Binding) bool { return b.Name == name })
diff --git a/internal/factory/policyview/service.go b/internal/factory/policyview/service.go
--- a/internal/factory/policyview/service.go
+++ b/internal/factory/policyview/service.go
@@ -117,7 +117,7 @@ func (s *Service) Timeline(ctx context.Context, repository string, pr int) (Time
 	}
 	tl := Decisions(rc.Name, pr, cfg.FactoryLogin, cs)
 	for _, d := range tl.Decisions {
-		if s := meaning.OfRepository(rc, d.Class); s != nil {
+		if s := meaning.OfRepository(rc, d.Class, meaning.RulesOf(cfg)); s != nil {
 			if tl.Meanings == nil {
 				tl.Meanings = map[string]meaning.Sentence{}
 			}
diff --git a/internal/factory/policyview/timeline.go b/internal/factory/policyview/timeline.go
--- a/internal/factory/policyview/timeline.go
+++ b/internal/factory/policyview/timeline.go
@@ -82,7 +82,7 @@ var (
 			"proof_pending", "proof_red", "proof_unreadable", "proof_unseen", "proof_fields"},
 		"deny":              {"file_protected"},
 		"requires_approval": {"approval_required", "shadow_would_require_approval"},
-		"breaker_and_caps":  {"class_paused", "auto_merge_cap", "ledger_truncated"},
+		"breaker_and_caps":  {"class_paused", "auto_merge_cap", "audit_sample", "audit_pending", "ledger_truncated"},
 	}
 )
 
diff --git a/internal/factory/promote/promote.go b/internal/factory/promote/promote.go
--- a/internal/factory/promote/promote.go
+++ b/internal/factory/promote/promote.go
@@ -835,9 +835,9 @@ func bodyFor(cfg *config.Config, repository, class string, c evidence.ClassRepor
 	e := c.Evidence
 	var body strings.Builder
 	fmt.Fprintf(&body, "%s.\n\n", titleFor(repository, class))
-	in, ok := meaning.For(cfg.RepositoryFor(repository), class)
+	in, ok := meaning.For(cfg.RepositoryFor(repository), class, meaning.RulesOf(cfg))
 	if !ok {
-		in = meaning.Input{Name: class, Rules: meaning.InForce}
+		in = meaning.Input{Name: class, Rules: meaning.RulesOf(cfg)}
 	}
 	in.Mode = config.ModeLive
 	fmt.Fprintf(&body, "Once merged: %s\n\n", meaning.Build(in).Text)
diff --git a/internal/factory/reasons/reasons.go b/internal/factory/reasons/reasons.go
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -34,6 +34,8 @@ var table = map[string]Words{
 	"approval_required":           {Short: "a maintainer approves this change", Long: "it changes a file its class asks a maintainer to approve", Next: ""},
 	"approval_stale":              {Short: "the approval is of an older head", Long: "a maintainer's approval is of an older head: approve the current one", Next: ""},
 	"approved_early":              {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
+	"audit_pending":               {Short: "an audit of this policy waits for you", Long: "its policy waits for a maintainer's answer on an earlier pull request it asked about", Next: "a maintainer answers the open pull request labelled `factory/audit:`, or merges this one"},
+	"audit_sample":                {Short: "one in a few is yours to judge", Long: "its policy would have merged it, and Maku asks a maintainer about one in a few", Next: "a maintainer merges it unchanged if they agree; a change or a close records a wrong call"},
 	"auto_merge_cap":              {Short: "today's auto-merge cap is reached", Long: "today's auto-merge cap is reached", Next: ""},
 	"base_not_main":               {Short: "the pull request does not target main, …", Long: "the pull request does not target main, so the factory does not gate or merge it", Next: ""},
 	"branch_not_allowed":          {Short: "the branch is not allowed", Long: "its branch is not one the class adopts", Next: ""},
@@ -191,6 +193,7 @@ var table = map[string]Words{
 	"pushed_no_pr":                  {Short: "pushed, but no pull request opened", Long: "the agent pushed its branch but opened no pull request", Next: ""},
 	"redacted":                      {Short: "the proposal holds something that looks…", Long: "the proposal holds something that looks like a secret, so it stays in the room", Next: ""},
 	"reentered_approved":            {Short: "approved, decided again", Long: "a maintainer approved the head it was handed off at, so the gate decides it again", Next: ""},
+	"reentered_audit_answered":      {Short: "the audit was answered, decided again", Long: "a maintainer answered the audit its policy waited for, so the gate decides it again", Next: ""},
 	"reentered_day_turned":          {Short: "a new day, decided again", Long: "the UTC day turned, so the cap is counted again", Next: ""},
 	"reentered_head_reported":       {Short: "the room now reports its head as a comm…", Long: "the room now reports its head as a commit of the task's run", Next: ""},
 	"reentered_new_head":            {Short: "its author pushed a new head, which is …", Long: "its author pushed a new head, which is decided from the start", Next: ""},
@@ -243,6 +246,7 @@ var table = map[string]Words{
 	"skill_path":                    {Short: "changes a run skill", Long: "it changes a skill under .agents/skills/, which only a maintainer on the default branch may do", Next: ""},
 	"skill_security":                {Short: "a skill security finding", Long: "the skill security scan found a high-severity issue or could not run at this head; a maintainer who has read it overrides with /factory skill-override <head> <reason>", Next: "read the scan comment, then override with /factory skill-override <head> <reason> or push a fix"},
 	"verdict_missing":               {Short: "it recorded no verdict", Long: "it recorded no verdict", Next: ""},
+	"unchecked_change":              {Short: "a changed file is not prose", Long: "it changes a file that is not prose, and nothing checks what the change means", Next: ""},
 	"verdict_stale":                 {Short: "the review verdict is for an older head", Long: "the reviewer's approval was not for the pull request's current head", Next: "a maintainer reviews the current head, or the factory asks for a new review"},
 	"waiting_active_tasks":          {Short: "waiting for other tasks to finish", Long: "the factory's cap on active tasks is reached", Next: ""},
 	"waiting_broker_permission":     {Short: "waiting for the broker's permission", Long: "the broker does not let the factory write to rooms yet", Next: ""},
diff --git a/internal/factory/reconciler/implement.go b/internal/factory/reconciler/implement.go
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -1587,6 +1587,12 @@ func (r *Reconciler) countApproves(ctx context.Context, cfg *config.Config, t *v
 // factory/stale was the stale close's (remind): its replay after a lost status write still says so.
 func (r *Reconciler) prEnded(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
 	class := t.Spec.PredictedClass
+	if pr.State != "OPEN" && slices.Contains(pr.Labels, AuditLabel(classOf(t))) && !slices.Contains(pr.Labels, labelStale) {
+		// CS4: at once when the task still watches it; the policy's next decision settles any other.
+		if _, err := r.settleAudit(ctx, cfg, classOf(t), forge.LabelledPull{Number: pr.Number, State: pr.State, Labels: pr.Labels}); err != nil {
+			r.log().Warn("audit not settled: the policy's next decision does", "task.id", t.Name, "pr", pr.Number, "err", err)
+		}
+	}
 	switch pr.State {
 	case "MERGED":
 		if err := r.mergedHumanCommits(ctx, cfg, t, pr); err != nil {
diff --git a/internal/factory/reconciler/ledger.go b/internal/factory/reconciler/ledger.go
--- a/internal/factory/reconciler/ledger.go
+++ b/internal/factory/reconciler/ledger.go
@@ -308,34 +308,38 @@ func (r *Reconciler) label(ctx context.Context, pr forge.PR, l string) {
 // trustedLabel reports whether the newest event adding label was by the merger or a maintainer.
 // Missing or truncated history, and a maintainer whose write access cannot be verified, fail closed.
 func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p forge.LabelledPull, label string) (bool, error) {
+	_, ok, err := r.trustedEvent(ctx, rc, p, label)
+	return ok, err
+}
+
+// trustedEvent is the event trustedLabel trusts: when the label was put, and by whom.
+func (r *Reconciler) trustedEvent(ctx context.Context, rc *config.Repository, p forge.LabelledPull, label string) (forge.LabelEvent, bool, error) {
 	if !slices.Contains(p.Labels, label) {
-		return false, nil
+		return forge.LabelEvent{}, false, nil
 	}
 	evs, err := r.gh(ctx).LabelEvents(ctx, p.Number, label)
 	if errors.Is(err, forge.ErrEventsTruncated) {
-		return false, nil
+		return forge.LabelEvent{}, false, nil
 	}
 	if err != nil || len(evs) == 0 {
-		return false, err
+		return forge.LabelEvent{}, false, err
 	}
-	by := evs[len(evs)-1].Actor
-	if forge.SameLogin(by, rc.Merge.MergerLogin) {
-		return true, nil
+	ev := evs[len(evs)-1]
+	if forge.SameLogin(ev.Actor, rc.Merge.MergerLogin) {
+		return ev, true, nil
 	}
-	if !rc.IsMaintainer(by) {
-		return false, nil
+	if !rc.IsMaintainer(ev.Actor) {
+		return ev, false, nil
 	}
 	if r.CanWrite != nil {
-		ok, err := r.CanWrite(ctx, rc.Name, by)
-		if err != nil {
-			return false, err
-		}
-		return ok, nil
+		ok, err := r.CanWrite(ctx, rc.Name, ev.Actor)
+		return ev, err == nil && ok, err
 	}
-	return true, nil
+	return ev, true, nil
 }
 
-// markWrong marks class's merges that carry WrongLabel. Read at every breaker read: the label
+// markWrong marks class's merges that carry WrongLabel, and adds the audits a maintainer closed,
+// which merged nothing and are wrong calls all the same. Read at every breaker read: the label
 // arrives at any time, long after the ledger was cached.
 func (r *Reconciler) markWrong(ctx context.Context, rc *config.Repository, class string, merges []Merge) ([]Merge, error) {
 	ps, err := r.merger(ctx).PullsWithLabel(ctx, WrongLabel)
@@ -344,14 +348,19 @@ func (r *Reconciler) markWrong(ctx context.Context, rc *config.Repository, class
 	}
 	for _, p := range ps {
 		i := slices.IndexFunc(merges, func(m Merge) bool { return m.Number == p.Number })
-		if i < 0 {
+		if i < 0 && !slices.Contains(p.Labels, AuditLabel(class)) {
 			continue
 		}
-		ok, err := r.trustedLabel(ctx, rc, p, WrongLabel)
-		if err != nil {
+		ev, ok, err := r.trustedEvent(ctx, rc, p, WrongLabel)
+		switch {
+		case err != nil:
 			return nil, fmt.Errorf("read the wrong calls: %w", err)
+		case !ok:
+		case i < 0:
+			merges = append(merges, Merge{Number: p.Number, At: ev.At, Wrong: true})
+		default:
+			merges[i].Wrong = true
 		}
-		merges[i].Wrong = ok
 	}
 	return merges, nil
 }
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -269,6 +269,13 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	if d.Verdict == "arm" && closesParent(t, pr.Body) { // a part closes its own issue only: the parent closes with the last part
 		d = ArmDecision{Verdict: "human", Reason: "closes_parent", Matched: d.Matched, Rows: d.Rows}
 	}
+	classes := r.repo(cfg, t).Classes
+	if policy.on && policy.err == nil { // a cut-over repository's classes are its file's
+		classes = snapClasses(policy.snap.Classes)
+	}
+	if d, err = r.audited(ctx, cfg, t, in, classes, d); err != nil { // CS4: the last row before the merge
+		return err
+	}
 	// D11: an arm's success is posted last, after every check that can still hold it and
 	// immediately before the merge call; every other decision is posted now, on agent pull requests
 	// only (owner ruling). An adopted pull request gets the merger's success alone, just before its
@@ -361,7 +368,11 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		t.Status.PullRequest.HeadSHA = pr.HeadSHA // what reenter holds the hand-off to
 		r.onSkillRequestPR(ctx, t, false)         // the reference check at the head shown for review (R8)
 		r.to(t, v1alpha1.PhaseAwaitingHuman, d.Reason)
-		narrateOn(t, pr.Number, r.withRecord(cfg, r.handOff(cfg, t, d.Reason, adopted), t, d, pr.HeadSHA))
+		ev := r.handOff(cfg, t, d.Reason, adopted)
+		if d.Reason == reasonAuditSample {
+			ev = narrate.Audit(t, d.Matched, cfg.MergeGuardrails.Audit(), !adopted && r.approvalReturns(cfg, t, d.Reason))
+		}
+		narrateOn(t, pr.Number, r.withRecord(cfg, ev, t, d, pr.HeadSHA))
 		return nil
 	case "shadow": // R32: the decision is recorded and narrated; a maintainer merges or closes
 		d.Rows = r.shadowProgress(ctx, cfg, t, d)
@@ -566,7 +577,7 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 		ev.Body += "\n\n" + details
 	}
 	reason := cmp.Or(d.Reason, "armed")
-	if held := (d.Verdict == "arm" && reason == "armed") || reason == "shadow_would_arm"; held && class != "" {
+	if held := (d.Verdict == "arm" && reason == "armed") || reason == "shadow_would_arm" || reason == reasonAuditSample; held && class != "" {
 		d.Rows.Signal = signalOf(classes, class, t)
 	}
 	ev.Body += "\n\n" + decision.Marker(head, class, d.Verdict, reason, d.Rows)
@@ -588,10 +599,10 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 // sentence is what the repository serves under policy name, in words (correctness signals CS7): the
 // decision messages print its signal line.
 func (r *Reconciler) sentence(cfg *config.Config, t *v1alpha1.Task, name string) meaning.Sentence {
-	if s := meaning.OfRepository(r.repo(cfg, t), name); s != nil {
+	if s := meaning.OfRepository(r.repo(cfg, t), name, meaning.RulesOf(cfg)); s != nil {
 		return *s
 	}
-	return meaning.Build(meaning.Input{Name: name, Rules: meaning.InForce})
+	return meaning.Build(meaning.Input{Name: name, Rules: meaning.RulesOf(cfg)})
 }
 
 // signalOf is the record's signal= for a decision class held on (correctness signals CS1): what
@@ -1753,7 +1764,7 @@ func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.
 	}
 	merges, ripe := uniteMerges(tasks, gh[class]), maturity(rc, class)
 	// CS6: read where it counts, so a repository that sets no maxFollowUps pays no read it did not.
-	if rc.Merge.Breaker.MaxFollowUps > 0 {
+	if rc.Merge.Breaker.MaxFollowUps > 0 || auditedClass(class, rc.Classes[class]) {
 		if merges, err = r.markWrong(ctx, rc, class, merges); err != nil {
 			return false, err
 		}
@@ -1779,7 +1790,8 @@ func maturity(rc *config.Repository, class string) time.Duration {
 
 // Demoted reports whether the newest b.Window merges hold at least b.MaxReverts reverts, or (when
 // b.MaxFollowUps is set) that many merges with a follow-up or a regression, and how many reverts
-// they hold. A wrong call counts beside those (CS6). A zero-value breaker demotes every
+// they hold. A wrong call counts beside those (CS6), and for an audited class with MaxFollowUps at 0
+// too (CS4): paused reads wrong calls only where they count. A zero-value breaker demotes every
 // class (0 ≥ 0): fail-closed; strict decode and Validate keep it off the production path, so a test
 // rig that builds config.Merge by hand must set a breaker. With b.RecoverAfter set, a demoted class
 // resumes once recovered (AM7).
diff --git a/internal/factory/reconciler/reconciler.go b/internal/factory/reconciler/reconciler.go
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -324,6 +324,7 @@ type Reconciler struct {
 	notServed     onceSet    // tasks whose repository is not served, said once each
 	probes        probeClock // when each task's issue was last probed for a deletion (#644)
 	ledger        mergeLedger
+	settled       sync.Map // audits whose answer was read, by policy and number (audit.go)
 	mon           monitorCache
 	held          heldScans
 	lessonScans   lessonScans
diff --git a/internal/summary/waiting.go b/internal/summary/waiting.go
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -172,6 +172,7 @@ var summaryReasonCodes = []string{
 	"maintainer_approved",
 	"approval_stale",
 	"reentered_approved",
+	"reentered_audit_answered",
 	"reentered_day_turned",
 	"reentered_ready",
 	"reentered_unpaused",
@@ -188,11 +189,14 @@ var summaryReasonCodes = []string{
 	"steering_path",
 	"upkeep_path",
 	"skill_path",
+	"unchecked_change",
 	"verdict_stale",
 	"human_commit_in_pr",
 	"head_unreported",
 	"closes_parent",
 	"shadow_would_arm",
+	"audit_pending",
+	"audit_sample",
 	"auto_merge_cap",
 	"held",
 	"ledger_truncated",
diff --git a/web/src/reasons.ts b/web/src/reasons.ts
--- a/web/src/reasons.ts
+++ b/web/src/reasons.ts
@@ -17,6 +17,8 @@ export const REASONS: Record<string, { short: string; long: string; next: string
   "approval_required": { short: "a maintainer approves this change", long: "it changes a file its class asks a maintainer to approve", next: "a maintainer reviews the task and chooses the next step" },
   "approval_stale": { short: "the approval is of an older head", long: "a maintainer's approval is of an older head: approve the current one", next: "a maintainer reviews the task and chooses the next step" },
   "approved_early": { short: "a maintainer approved before the review…", long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", next: "a maintainer reviews the task and chooses the next step" },
+  "audit_pending": { short: "an audit of this policy waits for you", long: "its policy waits for a maintainer's answer on an earlier pull request it asked about", next: "a maintainer answers the open pull request labelled `factory/audit:`, or merges this one" },
+  "audit_sample": { short: "one in a few is yours to judge", long: "its policy would have merged it, and Maku asks a maintainer about one in a few", next: "a maintainer merges it unchanged if they agree; a change or a close records a wrong call" },
   "auto_merge_cap": { short: "today's auto-merge cap is reached", long: "today's auto-merge cap is reached", next: "a maintainer reviews the task and chooses the next step" },
   "base_not_main": { short: "the pull request does not target main, …", long: "the pull request does not target main, so the factory does not gate or merge it", next: "a maintainer reviews the task and chooses the next step" },
   "branch_not_allowed": { short: "the branch is not allowed", long: "its branch is not one the class adopts", next: "a maintainer reviews the task and chooses the next step" },
@@ -150,6 +152,7 @@ export const REASONS: Record<string, { short: string; long: string; next: string
   "pushed_no_pr": { short: "pushed, but no pull request opened", long: "the agent pushed its branch but opened no pull request", next: "a maintainer reviews the task and chooses the next step" },
   "redacted": { short: "the proposal holds something that looks…", long: "the proposal holds something that looks like a secret, so it stays in the room", next: "a maintainer reviews the task and chooses the next step" },
   "reentered_approved": { short: "approved, decided again", long: "a maintainer approved the head it was handed off at, so the gate decides it again", next: "a maintainer reviews the task and chooses the next step" },
+  "reentered_audit_answered": { short: "the audit was answered, decided again", long: "a maintainer answered the audit its policy waited for, so the gate decides it again", next: "a maintainer reviews the task and chooses the next step" },
   "reentered_day_turned": { short: "a new day, decided again", long: "the UTC day turned, so the cap is counted again", next: "a maintainer reviews the task and chooses the next step" },
   "reentered_head_reported": { short: "the room now reports its head as a comm…", long: "the room now reports its head as a commit of the task's run", next: "a maintainer reviews the task and chooses the next step" },
   "reentered_new_head": { short: "its author pushed a new head, which is …", long: "its author pushed a new head, which is decided from the start", next: "a maintainer reviews the task and chooses the next step" },
@@ -206,6 +209,7 @@ export const REASONS: Record<string, { short: string; long: string; next: string
   "text_too_long": { short: "the issue text is longer than the facto…", long: "the issue text is longer than the factory accepts (14 KiB)", next: "a maintainer reviews the task and chooses the next step" },
   "unauthorised_labeller": { short: "only a maintainer's factory/ready start…", long: "only a maintainer's factory/ready starts a task", next: "ask a maintainer of the repository to label the issue `factory/ready`" },
   "unauthorised_stopper": { short: "only a maintainer's factory/stop stops …", long: "only a maintainer's factory/stop stops a task", next: "a maintainer reviews the task and chooses the next step" },
+  "unchecked_change": { short: "a changed file is not prose", long: "it changes a file that is not prose, and nothing checks what the change means", next: "a maintainer reviews the task and chooses the next step" },
   "unsanitisable": { short: "the issue text could not be made safe f…", long: "the issue text could not be made safe for an agent to read; simplify its markup", next: "remove raw HTML and unusual markup from the issue, then label it `factory/ready` again" },
   "upkeep_path": { short: "changes an upkeep prompt or skill", long: "it changes an upkeep routine prompt or bound skill, which only a maintainer on the default branch may do", next: "a maintainer reviews the task and chooses the next step" },
   "verdict_missing": { short: "it recorded no verdict", long: "it recorded no verdict", next: "a maintainer reviews the task and chooses the next step" },
````

- [ ] **Step 4: Generate the CRD**

Run: `task crd:gen`
Expected: `auditEvery`, with `maximum: 10`, is added to the two `maku.ogenki.io_factories.yaml` files, seven lines each. No other CRD and no deepcopy file changes.

- [ ] **Step 5: Run the tests and see them pass**

Run: `go test ./internal/factory/... ./internal/summary`
Expected: every package `ok`.

- [ ] **Step 6: Commit**

```bash
git add internal config charts web/src/reasons.ts
git commit -m "feat(merge-policy): ask a maintainer about one live prose merge in five"
```

---

### Task 5: A question stays open, and what waited behind it returns

**Files:**
- Modify: `internal/factory/reconciler/{watch,merge}.go`, `internal/factory/narrate/narrate.go`
- Test: `internal/factory/reconciler/audit_test.go`, `internal/factory/narrate/narrate_test.go`

**Interfaces:**
- Consumes: `auditState`, `auditReason`, `reasonAuditSample`, `reasonAuditPending` (Task 4)
- Produces: `narrate.AuditReminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time) Event`

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/narrate/narrate_test.go b/internal/factory/narrate/narrate_test.go
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -951,6 +951,7 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"LessonForgotten":          {LessonForgotten(tk, 100, rooms.Lesson{ID: "L-1", Number: 1, Text: "Run checks"}), ClassChanged},
 		"LessonRefused":            {LessonRefused(tk, 101, "alice", "Write the lesson text after `/factory remember`."), ClassNeedsYou},
 		"Audit":                    {Audit(tk, "docs", 5, false), ClassNeedsYou},
+		"AuditReminder":            {AuditReminder(tk, []string{"smana"}, now), ClassNeedsYou},
 		"WrongCall":                {WrongCall([]string{"factory/auto-merged:docs"}, 7, now.Add(-49*time.Hour), now, ""), ClassChanged},
 		"ApprovalReused":           {ApprovalReused(tk, "Smana", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "same_files", []string{"go.sum"}), ClassChanged},
 	}
diff --git a/internal/factory/reconciler/audit_test.go b/internal/factory/reconciler/audit_test.go
--- a/internal/factory/reconciler/audit_test.go
+++ b/internal/factory/reconciler/audit_test.go
@@ -245,3 +245,44 @@ func TestAnUncheckedPolicyMergesProseOnly(t *testing.T) {
 		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
 	}
 }
+
+// An audit is ended by its answer only: closed for want of a review it would read as no answer.
+func TestAnAuditIsNeverClosedAsStale(t *testing.T) {
+	for _, reason := range []string{reasonAuditSample, "no_approving_verdict"} {
+		g := auditRig(t)
+		mergedAlone(g, 4)
+		g.reconcile(t, "3buqdlot", 2)
+		var tk v1alpha1.Task
+		if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
+			t.Fatal(err)
+		}
+		tk.Status.Reason = reason
+		if err := g.c.Status().Update(t.Context(), &tk); err != nil {
+			t.Fatal(err)
+		}
+		at := now
+		g.r.Now = func() time.Time { return at }
+		for range 20 {
+			at = at.Add(24 * time.Hour)
+			g.reconcile(t, "3buqdlot", 1)
+		}
+		if closed := g.f.Closed(12); closed != (reason != reasonAuditSample) {
+			t.Errorf("%s: closed %v", reason, closed)
+		}
+	}
+}
+
+// With approveToMerge, a decision that waited behind an audit returns once it is answered (AM5).
+func TestAnAnsweredAuditReturnsWhatWaited(t *testing.T) {
+	g := auditRig(t)
+	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
+	mergedAlone(g, 8)
+	asked(g, 50, "OPEN", "asked", 4*time.Hour)
+	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != reasonAuditPending {
+		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
+	}
+	asked(g, 50, "MERGED", "asked", 4*time.Hour)
+	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "reentered_audit_answered" {
+		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
+	}
+}
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/reconciler ./internal/factory/narrate -run 'Stale|WhatWaited|Narration'`
Expected: FAIL. `audit_sample: closed true`, `AwaitingHuman audit_pending`, and `undefined: AuditReminder`.

- [ ] **Step 3: Keep the question open, and look again at what waited**

````diff
diff --git a/internal/factory/narrate/narrate.go b/internal/factory/narrate/narrate.go
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -651,6 +651,15 @@ func cut(s string, n int) string {
 	return s
 }
 
+// AuditReminder is Reminder for an audit, which never closes itself.
+func AuditReminder(t *v1alpha1.Task, maintainers []string, quietSince time.Time) Event {
+	ev := Reminder(t, maintainers, quietSince, true)
+	at, _, _ := strings.Cut(ev.Body, ": ")
+	ev.Body = at + ": Maku still waits for your answer on this pull request. Merge it unchanged if you agree; change it or close it if you do not. " +
+		"Its policy merges only a few more before it waits too. The factory never closes this pull request."
+	return ev
+}
+
 func cardinal(n int) string {
 	words := []string{2: "two", 3: "three", 4: "four", 5: "five", 6: "six", 7: "seven", 8: "eight", 9: "nine", 10: "ten"}
 	if n >= 2 && n < len(words) {
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -807,7 +807,7 @@ func (r *Reconciler) reenter(ctx context.Context, cfg *config.Config, t *v1alpha
 	}
 	switch why {
 	case "policy_pending", "policy_absent", "head_unreported", "ci_cancelled":
-	case "auto_merge_cap", "class_paused": // AM5 is the human path's: off by default
+	case "auto_merge_cap", "class_paused", reasonAuditPending: // AM5 is the human path's: off by default
 		if !r.repo(cfg, t).Merge.ApproveToMerge {
 			return false, nil
 		}
@@ -841,6 +841,14 @@ func (r *Reconciler) reenter(ctx context.Context, cfg *config.Config, t *v1alpha
 		r.backToGate(cfg, t, why, "reentered_unpaused", pr.HeadSHA)
 		return true, nil
 	}
+	if why == reasonAuditPending { // the audit was answered
+		st, err := r.auditState(ctx, cfg, r.repo(cfg, t), classOf(t), pr.Number)
+		if err != nil || auditReason(st, cfg.MergeGuardrails.Audit()) == reasonAuditPending {
+			return false, err
+		}
+		r.backToGate(cfg, t, why, "reentered_audit_answered", pr.HeadSHA)
+		return true, nil
+	}
 	c, err := r.merger(ctx).PullRequestChecks(ctx, pr.Number)
 	if err != nil {
 		return false, err
diff --git a/internal/factory/reconciler/watch.go b/internal/factory/reconciler/watch.go
--- a/internal/factory/reconciler/watch.go
+++ b/internal/factory/reconciler/watch.go
@@ -772,14 +772,18 @@ func (r *Reconciler) remind(ctx context.Context, cfg *config.Config, t *v1alpha1
 		return nil
 	}
 	approved := r.approved(cfg, t, pr)
+	audit := t.Status.Reason == reasonAuditSample // only an answer ends it: closed, it would read as none
 	if pr.Draft {
 		if approved || waited < StaleAfter {
 			return nil
 		}
 	} else {
 		reminder := narrate.Reminder(t, r.repo(cfg, t).Maintainers, since, approved)
+		if audit {
+			reminder = narrate.AuditReminder(t, r.repo(cfg, t).Maintainers, since)
+		}
 		posted, ok := r.postedAt(cfg, t, thread, reminder.Key)
-		if approved || waited < StaleAfter || !ok || r.Now().Sub(posted) < reminderNotice {
+		if approved || audit || waited < StaleAfter || !ok || r.Now().Sub(posted) < reminderNotice {
 			narrateLater(t, reminder)
 			return nil
 		}
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/reconciler ./internal/factory/narrate`
Expected: `ok` twice.

- [ ] **Step 5: Commit**

```bash
git add internal/factory
git commit -m "feat(merge-policy): never close an audited pull request as stale"
```

---

### Task 6: The evidence counts the answers

**Files:**
- Modify: `internal/factory/evidence/{evidence,service}.go`, `internal/factory/forge/records.go`
- Test: `internal/factory/evidence/service_test.go`, `internal/factory/forge/records_test.go`, `internal/factory/api/evidence_test.go`

**Interfaces:**
- Consumes: `evidence.NewRate`, `approvedMerge`, `OutcomeTally.Unattended`, `OutcomeTally.Silent` (measured error rates); `meaning.Unchecked` (Task 1)
- Produces:
  - `Source.ClosedRecords(ctx, filter string) ([]PR, error)`, `(*forge.GitHub).ClosedRecords`
  - `OutcomeTally.Wrong int` (JSON `wrong`), a part of `Bad`
  - The promotion blocker `Unchecked`

[What the evidence and the public record must read](#what-the-evidence-and-the-public-record-must-read) is the contract. Only an unchecked policy pays for the two added searches.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/api/evidence_test.go b/internal/factory/api/evidence_test.go
--- a/internal/factory/api/evidence_test.go
+++ b/internal/factory/api/evidence_test.go
@@ -253,6 +253,11 @@ func TestPolicyHandlersByRole(t *testing.T) {
 // hangingSearch answers the policy file at once and holds every search until its context ends.
 type hangingSearch struct{}
 
+func (hangingSearch) ClosedRecords(ctx context.Context, _ string) ([]evidence.PR, error) {
+	<-ctx.Done()
+	return nil, ctx.Err()
+}
+
 func (hangingSearch) MergedRecords(ctx context.Context, _ string) ([]evidence.PR, error) {
 	<-ctx.Done()
 	return nil, ctx.Err()
diff --git a/internal/factory/evidence/service_test.go b/internal/factory/evidence/service_test.go
--- a/internal/factory/evidence/service_test.go
+++ b/internal/factory/evidence/service_test.go
@@ -29,6 +29,7 @@ type fakeSource struct {
 	fileErr  error
 	found    bool
 	merged   map[string][]PR // by the filter's first word
+	closed   map[string][]PR // closed without a merge, by the filter's first word
 	reverts  []Revert
 	followed map[string]bool
 	err      error
@@ -71,6 +72,12 @@ func (f *fakeSource) MergedRecords(ctx context.Context, filter string) ([]PR, er
 	defer f.mu.Unlock()
 	return f.merged[strings.Fields(filter)[0]], f.err
 }
+func (f *fakeSource) ClosedRecords(ctx context.Context, filter string) ([]PR, error) {
+	if err := f.enter(ctx, filter); err != nil {
+		return nil, err
+	}
+	return f.closed[strings.Fields(filter)[0]], f.err
+}
 func (f *fakeSource) RevertRecords(context.Context) ([]Revert, error) { return f.reverts, nil }
 func (f *fakeSource) AnyMerged(ctx context.Context, filter string) (bool, error) {
 	if err := f.enter(ctx, filter); err != nil {
@@ -1147,3 +1154,86 @@ func TestOnReadHearsGoodReadsOnly(t *testing.T) {
 		t.Fatalf("heard %v, want one good read of %s", heard, repo)
 	}
 }
+
+var proseClasses = map[string]config.Class{
+	"docs":        {Shadow: true, AllowedFiles: []string{`^docs/.+\.md$`}},
+	"alert-rules": {Shadow: true, AllowedFiles: []string{`^observability/.+\.yaml$`}},
+}
+
+const proseFile = "factory: aws-0\nmergePolicies:\n  - {name: docs, mode: shadow, holdoutChecks: [lint]}\n  - {name: alert-rules, mode: shadow, holdoutChecks: [lint]}\n"
+
+// CS4, CS6: an audit merged unchanged is an agreed decision; one a maintainer changed or closed, and
+// a merge labelled factory/wrong however young, are wrong calls that block promotion.
+func TestAuditsAndWrongCallsAreEvidence(t *testing.T) {
+	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
+	asked := func(n int, judged, merged string, labels ...string) PR {
+		p := PR{Number: n, HeadRefOid: merged, MergedAt: now.AddDate(0, 0, -20), MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{
+			Author: Actor{Login: "ogenki-agent-factory[bot]"}, CreatedAt: now.AddDate(0, 0, -21),
+			Body: "agent-factory-decision head=" + judged + " class=docs decision=human:audit_sample files=1/3 lines=2/20 paused=false capped=false signal=none resolved=" +
+				config.ShortHash(config.ResolvedHash(proseClasses["docs"])) + " reviewer=glm-5.3 -->"}}}
+		for _, l := range labels {
+			p.Labels = append(p.Labels, Label{Name: l})
+		}
+		return p
+	}
+	const h1, h2 = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
+	agreed := asked(1, h1, h1, "factory/audit:docs")
+	approved := asked(5, h1, h1, "factory/audit:docs", "factory/auto-merged:docs", "factory/approved-merge")
+	approved.MergedBy, approved.Approvals = &Actor{Login: "ogenki-agent-merger[bot]"}, []Approval{{Login: "Smana", Commit: h1}}
+	changed := asked(2, h1, h2, "factory/audit:docs", "factory/wrong")
+	unlabelled := asked(6, h1, h2, "factory/audit:docs") // asked again after the change; the factory has not settled it yet
+	again := unlabelled.Comments[0]
+	again.CreatedAt, again.Body = again.CreatedAt.Add(time.Hour), strings.Replace(again.Body, h1, h2, 1)
+	unlabelled.Comments = append(unlabelled.Comments, again)
+	closed := asked(3, h1, h1, "factory/audit:docs", "factory/wrong")
+	closed.MergedAt, closed.MergedBy = time.Time{}, nil
+	young := PR{Number: 4, HeadRefOid: h1, MergedAt: now.Add(-time.Hour), MergedBy: &Actor{Login: "ogenki-agent-merger[bot]"},
+		Labels: []Label{{Name: "factory/auto-merged:docs"}, {Name: "factory/wrong"}}}
+
+	for name, tc := range map[string]struct {
+		judged, audits, alone, closed []PR
+		agreement, outcome            Rate
+		wrong                         int
+	}{
+		"merged unchanged":             {judged: []PR{agreed}, audits: []PR{agreed}, agreement: Rate{Right: 1}},
+		"approved, the merger's merge": {judged: []PR{approved}, audits: []PR{approved}, alone: []PR{approved}, agreement: Rate{Right: 1}},
+		"changed first":                {judged: []PR{changed}, audits: []PR{changed}, agreement: Rate{Wrong: 1}, wrong: 1},
+		"changed, not settled yet":     {judged: []PR{unlabelled}, audits: []PR{unlabelled}, agreement: Rate{Wrong: 1}},
+		"closed":                       {closed: []PR{closed}, agreement: Rate{Wrong: 1}, wrong: 1},
+		"a merge alone, an hour old":   {alone: []PR{young}, outcome: Rate{Wrong: 1}, wrong: 1},
+	} {
+		t.Run(name, func(t *testing.T) {
+			src := &fakeSource{file: proseFile, found: true,
+				merged: map[string][]PR{"author:app/ogenki-agents": tc.judged, `label:"factory/audit:docs"`: tc.audits, `label:"factory/auto-merged:docs"`: tc.alone},
+				closed: map[string][]PR{`label:"factory/audit:docs"`: tc.closed}}
+			e := docsEvidence(t, src, now, "docs")
+			if e.Agreement != tc.agreement || e.Outcome != tc.outcome || e.Clean != tc.agreement.Right || e.Outcomes.Wrong != tc.wrong || e.Bad != tc.wrong ||
+				slices.Contains(e.Blockers, "bad_outcome") != (tc.wrong > 0) || slices.Contains(e.Blockers, config.ReasonUnchecked) {
+				t.Fatalf("%+v", e)
+			}
+		})
+	}
+	if e := docsEvidence(t, &fakeSource{file: proseFile, found: true}, now, "alert-rules"); !slices.Contains(e.Blockers, config.ReasonUnchecked) || e.Eligible {
+		t.Fatalf("a policy nothing checks, not prose: %+v", e)
+	}
+}
+
+func docsEvidence(t *testing.T, src *fakeSource, now time.Time, class string) Evidence {
+	t.Helper()
+	s := cutOver(src, func() time.Time { return now })
+	s.Cfg.Current().Repositories[0].Classes = proseClasses
+	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
+		t.Fatal(err)
+	}
+	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
+	if err != nil {
+		t.Fatal(err)
+	}
+	for _, c := range r.Classes {
+		if c.Class == class && c.Evidence != nil {
+			return *c.Evidence
+		}
+	}
+	t.Fatalf("no evidence of %s: %+v", class, r.Classes)
+	return Evidence{}
+}
diff --git a/internal/factory/forge/records_test.go b/internal/factory/forge/records_test.go
--- a/internal/factory/forge/records_test.go
+++ b/internal/factory/forge/records_test.go
@@ -43,6 +43,9 @@ func TestMergedRecordsReadEveryPageInTheTallysShape(t *testing.T) {
 	if queries[0] != "repo:Smana/demo is:pr is:merged author:app/ogenki-agents merged:>=2026-05-01" {
 		t.Fatalf("%q", queries)
 	}
+	if _, err := r.g.ClosedRecords(t.Context(), `label:"factory/wrong"`); err != nil || queries[len(queries)-1] != `repo:Smana/demo is:pr is:closed is:unmerged label:"factory/wrong"` {
+		t.Fatalf("the closed ones: %v %q", err, queries)
+	}
 	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], "comments(last: 50)") {
 		t.Fatalf("the query: %s", b[len(b)-1])
 	}
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/evidence ./internal/factory/forge -run 'Audits|Records'`
Expected: FAIL to build, `e.Outcomes.Wrong undefined` and `r.g.ClosedRecords undefined`.

- [ ] **Step 3: Read the two labels**

````diff
diff --git a/internal/factory/evidence/evidence.go b/internal/factory/evidence/evidence.go
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -95,6 +95,8 @@ const (
 	labelRevertOf    = "factory/revert-of:#"
 	labelRegression  = "factory/monitor:regression"
 	labelApproved    = "factory/approved-merge"
+	labelWrong       = "factory/wrong"
+	labelAudit       = "factory/audit:"
 	stateClosed      = "CLOSED"
 	stateMerged      = "MERGED"
 	verdictHealthy   = "healthy"
@@ -180,6 +182,26 @@ type classRecord struct {
 	match   []string
 }
 
+// judgedRecord is the record p is counted on: the first audit of class (CS4: any change after it is
+// a wrong call, so a later one never replaces it), else the newest record.
+func judgedRecord(p PR, class, factory string) *classRecord {
+	for _, c := range own(p, factory, record) {
+		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
+			if m[2] == class && m[3] == "human" && m[4] == "audit_sample" {
+				return &classRecord{comment: c, marker: m[0], match: m}
+			}
+		}
+	}
+	return newestRecord(p, class, factory)
+}
+
+// asks is a record whose decision a maintainer then agreed or disagreed with: a shadow would-merge,
+// or an audit of a live policy.
+func (r *classRecord) asks() bool {
+	v, why := r.match[3], r.match[4]
+	return v == "shadow" && why == "shadow_would_arm" || v == "human" && why == "audit_sample"
+}
+
 // newestRecord is the newest record for class, wherever it sits in a comment's per-policy lines.
 func newestRecord(p PR, class, factory string) *classRecord {
 	comments := own(p, factory, record)
@@ -336,6 +358,11 @@ func judgedReady(p PR, l Logins) bool {
 	})
 }
 
+// closedAudit: a maintainer answered p's audit by closing it, and the factory labelled it a wrong call.
+func closedAudit(p PR) bool {
+	return p.MergedAt.IsZero() && p.MergedBy == nil && p.labelled(labelWrong)
+}
+
 func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version policyVersion) ShadowTally {
 	rev, drilled := reverted(reverts, repo, false), reverted(reverts, repo, true)
 	var t ShadowTally
@@ -343,11 +370,11 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 	gens := map[GenerationCount]*GenerationCount{}
 	for _, p := range prs {
 		t.strictness(p, class, l)
-		rec := newestRecord(p, class, l.Factory)
+		rec := judgedRecord(p, class, l.Factory)
 		var last Comment
 		var head, model, marker string
 		if rec != nil {
-			if rec.match[3] != "shadow" || rec.match[4] != "shadow_would_arm" || !version.allows(rec) {
+			if !rec.asks() || !version.allows(rec) {
 				continue
 			}
 			last, head, model, marker = rec.comment, rec.match[1], rec.match[9], rec.marker
@@ -374,7 +401,7 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 			by = login(p.MergedBy.Login)
 		}
 		auto := by == login(l.Merger) && !approvedMerge(p, l)
-		if by != login(l.Merger) && l.Maintainers != nil && !maintainerMerge(p, l) {
+		if by != login(l.Merger) && l.Maintainers != nil && !maintainerMerge(p, l) && !closedAudit(p) {
 			continue
 		}
 		t.Judged = append(t.Judged, p.Number)
@@ -392,7 +419,7 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 			t.AutoMerged++
 		case rev[p.Number]:
 			t.Reverted++
-		case p.HeadRefOid == head:
+		case p.HeadRefOid == head && !p.labelled(labelWrong):
 			t.MergedUnchanged++
 			r.MergedUnchanged++
 			bucket(gens, marker).MergedUnchanged++
@@ -474,7 +501,10 @@ type OutcomeTally struct {
 	Reverted     int `json:"reverted"`
 	FollowUp     int `json:"followUp"`
 	Regression   int `json:"regression"`
-	Drill        int `json:"drill"`
+	// Wrong is the wrong calls among Bad (factory/wrong): a maintainer's, or an audit they answered
+	// with a change or a close.
+	Wrong int `json:"wrong"`
+	Drill int `json:"drill"`
 	// Unattended is the share of these merges that nobody decided, drills apart.
 	Unattended Unattended `json:"unattended"`
 	// Numbers and Drilled are the merges' numbers, for the drill check.
@@ -514,6 +544,10 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 			continue
 		}
 		seen[p.Number] = true
+		if closedAudit(p) { // a wrong call that merged nothing
+			t.Conclusive, t.Bad, t.Wrong = t.Conclusive+1, t.Bad+1, t.Wrong+1
+			continue
+		}
 		t.Merges++
 		t.Numbers = append(t.Numbers, p.Number)
 		verdict := "none"
@@ -521,14 +555,14 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 			verdict = monitor.FindStringSubmatch(v[len(v)-1].Body)[1]
 		}
 		isRev, isFollow := rev[p.Number], followed[p.Number]
-		isReg := p.labelled(labelRegression) || verdict == verdictRegressed
-		bad := isRev || isFollow || isReg
+		isReg, isWrong := p.labelled(labelRegression) || verdict == verdictRegressed, p.labelled(labelWrong)
+		bad := isRev || isFollow || isReg || isWrong
 		if drilled[p.Number] {
 			t.Drill++
 			t.Drilled = append(t.Drilled, p.Number)
 		}
 		alone := unattended(p, l) && !drilled[p.Number]
-		if p.MergedAt.After(cutoff) {
+		if p.MergedAt.After(cutoff) && !isWrong { // a wrong call is a person's answer: it does not wait
 			t.Unattended.Waiting += b2i(alone)
 			continue // immature: neither counts nor blocks
 		}
@@ -550,6 +584,7 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 		t.Reverted += b2i(isRev)
 		t.FollowUp += b2i(isFollow)
 		t.Regression += b2i(isReg)
+		t.Wrong += b2i(isWrong)
 	}
 	return t
 }
diff --git a/internal/factory/evidence/service.go b/internal/factory/evidence/service.go
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -31,6 +31,8 @@ import (
 // Source is the part of a repository's GitHub connection the evidence reads; *forge.GitHub.
 type Source interface {
 	MergedRecords(ctx context.Context, filter string) ([]PR, error)
+	// ClosedRecords is MergedRecords for the pull requests closed without a merge.
+	ClosedRecords(ctx context.Context, filter string) ([]PR, error)
 	RevertRecords(ctx context.Context) ([]Revert, error)
 	AnyMerged(ctx context.Context, filter string) (bool, error)
 	FenceFile(ctx context.Context) (path string, body []byte, found bool, err error)
@@ -1070,7 +1072,12 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 		judged = append(judged, prs...)
 	}
 	var merges []PR
-	for _, label := range []string{"factory/merged:", "factory/auto-merged:"} {
+	unchecked := meaning.Unchecked(c.name, c.resolved)
+	outcomes := []string{"factory/merged:", "factory/auto-merged:"}
+	if unchecked { // CS4: a merged audit carries neither where the policy has no monitor
+		outcomes = append(outcomes, labelAudit)
+	}
+	for _, label := range outcomes {
 		prs, err := mergedSince(ctx, src, func(merged string) string { return fmt.Sprintf(`label:"%s%s" merged:%s`, label, c.name, merged) }, since, now)
 		if err != nil {
 			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
@@ -1098,12 +1105,23 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
 		}
 	}
+	if unchecked { // an audit a maintainer closed merged nothing, and is a wrong call all the same
+		closed, err := src.ClosedRecords(ctx, fmt.Sprintf(`label:"%s%s" label:"%s" closed:>=%s`, labelAudit, c.name, labelWrong, since.UTC().Format(time.DateOnly)))
+		if err != nil {
+			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
+		}
+		judged, merges = append(judged, closed...), append(merges, closed...)
+	}
 	if c.resolved.Adopted() {
 		l.Bots = c.resolved.Author.Adopt.Logins
 	}
 	sh := ShadowUnder(judged, reverts, c.name, repo, c.resolved, known, l)
 	out := Outcomes(merges, reverts, followed, repo, l, now, c.window)
-	return Evaluate(sh, out, reverts, repo, c.minimum, drilled, now), nil
+	e := Evaluate(sh, out, reverts, repo, c.minimum, drilled, now)
+	if unchecked && !meaning.Prose(c.resolved) && meaning.ModeOf(c.resolved) != config.ModeDisabled { // CS2: live, it would be served in shadow
+		e.Blockers, e.Eligible = append(e.Blockers, config.ReasonUnchecked), false
+	}
+	return e, nil
 }
 
 // mergedSince is every record src holds merged on or after the day since, by the search
diff --git a/internal/factory/forge/records.go b/internal/factory/forge/records.go
--- a/internal/factory/forge/records.go
+++ b/internal/factory/forge/records.go
@@ -105,7 +105,16 @@ func labels(n recordNode) []evidence.Label {
 // MergedRecords are the merged pull requests matching filter (search qualifiers the caller builds
 // from config, never from a request), in the shape shadow-merge-tally.sh reads from gh.
 func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
-	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s is:pr is:merged %s", g.owner, g.name, filter))
+	return g.records(ctx, "is:merged", filter)
+}
+
+// ClosedRecords are the pull requests closed without a merge matching filter, as MergedRecords.
+func (g *GitHub) ClosedRecords(ctx context.Context, filter string) ([]evidence.PR, error) {
+	return g.records(ctx, "is:closed is:unmerged", filter)
+}
+
+func (g *GitHub) records(ctx context.Context, state, filter string) ([]evidence.PR, error) {
+	nodes, err := g.search(ctx, fmt.Sprintf("repo:%s/%s is:pr %s %s", g.owner, g.name, state, filter))
 	if err != nil {
 		return nil, err
 	}
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/evidence ./internal/factory/forge ./internal/factory/api`
Expected: `ok` three times.

- [ ] **Step 5: Commit**

```bash
git add internal/factory
git commit -m "feat(evidence): count audits and wrong calls"
```

---

### Task 7: The public record and the operator's tally

**Files:**
- Modify: `scripts/public-record.py`, `scripts/shadow-merge-tally.sh`
- Test: `scripts/public-record_test.sh`, `scripts/shadow-merge-tally_test.sh`

**Interfaces:**
- Consumes: the labels and the marker of the [table above](#what-the-evidence-and-the-public-record-must-read)
- Produces: no new column. An audit counts in `agreed` or `changed`, a wrong call in `bad`

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/scripts/public-record_test.sh b/scripts/public-record_test.sh
--- a/scripts/public-record_test.sh
+++ b/scripts/public-record_test.sh
@@ -24,6 +24,7 @@ comment() {
   jq -n --argjson id "$1" --arg i "https://api.github.com/repos/o/r/issues/$2" --arg u "$3" --arg b "$4" \
     '{id: $id, issue_url: $i, user: {login: $u}, created_at: "2026-10-06T00:00:00Z", body: $b}'
 }
+audited() { printf 'agent-factory-decision head=%s class=%s decision=human:audit_sample' "$1" "$2"; }
 shadow() { printf 'agent-factory-decision head=%s class=%s decision=shadow:shadow_would_arm' "$1" "$2"; }
 end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2"; }
 {
@@ -43,6 +44,11 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
   pr 25 'someone' 2026-10-08T00:00:00Z b25 'factory/follow-up-of:#24'
   pr 26 'agents[bot]' 2026-10-06T00:00:00Z b26
   pr 27 'someone' 2026-10-08T00:00:00Z b27 'factory/revert-of:#26'
+  pr 30 'agents[bot]' 2026-10-06T00:00:00Z b30 factory/audit:prose
+  pr 31 'agents[bot]' 2026-10-06T00:00:00Z b31 factory/audit:prose factory/wrong
+  pr 32 'agents[bot]' '' b32 factory/audit:prose factory/wrong
+  pr 33 'agents[bot]' '' b33 factory/audit:prose factory/stale
+  pr 34 'agents[bot]' 2026-10-06T00:00:00Z b34 factory/auto-merged:prose factory/wrong
 } | jq -s . > "$tmp/pulls.json"
 # shellcheck disable=SC2016 # the dollars are prices
 {
@@ -62,6 +68,10 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
     comment $((n * 10 + 1)) $n 'factory[bot]' "<!-- agent-factory scope=x event=monitor-$n verdict=healthy recovered -->"
   done
   comment 260 26 'factory[bot]' "$(shadow b26 docs-links)"
+  comment 300 30 'factory[bot]' "$(audited b30 prose)"
+  comment 310 31 'factory[bot]' "$(audited b00 prose)"
+  comment 311 31 'factory[bot]' "$(audited b31 prose)"
+  comment 340 34 'factory[bot]' '<!-- agent-factory scope=x event=monitor-34 verdict=healthy -->'
 } | jq -s . > "$tmp/comments.json"
 cat > "$tmp/gh" <<EOF2
 #!/usr/bin/env bash
@@ -81,12 +91,13 @@ collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources
 get() { jq -c "$1" "$tmp/out.json"; }
 
 collect 2026-10-20
-expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":7,"closed":1,"approved":2}' "the agents App's pull requests"
+expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":10,"closed":3,"approved":2}' "the agents App's pull requests"
 row() { get ".months[0].policies[] | select(.policy == \"$1\") | [.agreed, .changed, .agreed_worst, .by_bot, .unattended, .quiet, .bad, .waiting, .quiet_worst, .drills, .reverted]"; }
 expect "$(row docs)" '[2,1,null,0,1,0,0,1,null,1,0]' "one type of change: three decisions are too few for a worst case"
 expect "$(row deps)" '[0,0,null,1,0,0,0,1,null,0,0]' "a bot's own merge without a verdict is waiting, never quiet"
 expect "$(row images)" '[0,0,null,5,0,4,1,0,0.657,0,0]' "a later fix makes a quiet merge a wrong one, and five give a worst case"
 expect "$(row docs-links)" '[0,1,null,0,0,0,0,0,null,0,0]' "a merge that a person agreed with and that was reverted is not an agreement"
+expect "$(row prose)" '[1,2,null,0,1,0,1,0,null,0,0]' "an audit merged unchanged agrees; a changed or closed one does not; a wrong call outlives a quiet watch"
 expect "$(get '.months[0].cost')" \
   '{"tasks":3,"unpriced":1,"at_least":1,"median_finished_usd":1.0,"spent_usd":4.0,"unfinished_share":0.75}' "the cost"
 
diff --git a/scripts/shadow-merge-tally_test.sh b/scripts/shadow-merge-tally_test.sh
--- a/scripts/shadow-merge-tally_test.sh
+++ b/scripts/shadow-merge-tally_test.sh
@@ -55,6 +55,32 @@ want='#1 merged_unchanged
 merged_unchanged=1 changed=0 reverted=0 auto_merged=2 drill=0'
 if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
 
+# An audit of a live policy: merged at the head first asked about is an agreement; a change after it, or
+# factory/wrong on it, is not.
+au() { printf '{"author":{"login":"ogenki-agent-factory"},"createdAt":"%s","body":"<!-- agent-factory-decision head=%s class=docs decision=human:audit_sample files=1/3 lines=2/20 paused=false capped=false signal=none reviewer=glm-5.3 -->"}' "$1" "$2"; }
+audit() { printf '{"number":%s,"headRefOid":"%s","mergedAt":%s,"mergedBy":{"login":"Smana"},"labels":[{"name":"factory/audit:docs"}%s],"comments":[%s]}' "$1" "$2" "$3" "$4" "$5"; }
+wrong=',{"name":"factory/wrong"}'
+printf '[%s,%s,%s]' "$(audit 1 aaa '"2026-10-01T00:00:00Z"' '' "$(au 2026-10-01T00:00:00Z aaa)")" \
+  "$(audit 2 bbb '"2026-10-01T00:00:00Z"' "$wrong" "$(au 2026-10-01T00:00:00Z aaa),$(au 2026-10-02T00:00:00Z bbb)")" \
+  "$(audit 3 ccc '"2026-10-22T00:00:00Z"' "$wrong" "$(au 2026-10-01T00:00:00Z ccc)")" > "$tmp/audits.json"
+printf '[%s]' "$(audit 4 ddd null "$wrong" "$(au 2026-10-01T00:00:00Z ddd)")" > "$tmp/audits-closed.json"
+printf '#!/usr/bin/env bash\ncase "$*" in *is:unmerged*) cat "%s/audits-closed.json" ;; *factory/audit:docs*|*--author*) cat "%s/audits.json" ;; *) echo "[]" ;; esac\n' "$tmp" "$tmp" > "$tmp/gh-audits"
+chmod +x "$tmp/gh-audits"
+out=$(GH="$tmp/gh-audits" scripts/shadow-merge-tally.sh --class docs)
+want='#1 merged_unchanged
+#2 changed
+#3 changed
+merged_unchanged=1 changed=2 reverted=0 auto_merged=0 drill=0
+reviewer glm-5.3: merged_unchanged=1 changed=2'
+if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
+out=$(GH="$tmp/gh-audits" NOW=2026-10-23T00:00:00Z scripts/shadow-merge-tally.sh --class docs --outcomes --since 2026-08-01 --window 168h)
+want='#1 mature none -
+#2 mature none wrong
+#3 mature none wrong
+#4 mature none wrong
+merges=3 mature=3 conclusive=3 inconclusive=1 bad=3 reverted=0 follow_up=0 regression=0 drill=0 bound=1.000000 budget=0.10 widen=no'
+if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
+
 # --author reads another opener's pull requests: Renovate's, judged by WouldArmAdopted comments.
 cat > "$tmp/gh-adopted" <<EOF3
 #!/usr/bin/env bash
````

- [ ] **Step 2: Run them and see them fail**

Run: `bash scripts/public-record_test.sh; bash scripts/shadow-merge-tally_test.sh`
Expected: both exit 1. The first prints `FAIL: an audit merged unchanged agrees; a changed or closed one does not; a wrong call outlives a quiet watch`.

- [ ] **Step 3: Read the labels**

````diff
diff --git a/scripts/public-record.py b/scripts/public-record.py
--- a/scripts/public-record.py
+++ b/scripts/public-record.py
@@ -25,12 +25,15 @@ END = re.compile(r"event=end-([a-z_]+)")
 SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
 UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
 RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
+AUDITED = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=human:audit_sample")
 VERDICT = re.compile(r"event=monitor-\d+ verdict=([a-z]+)")
 REVERT_OF = "factory/revert-of:#"
 FOLLOW_UP_OF = "factory/follow-up-of:#"
 REGRESSION = "factory/monitor:regression"
 AUTO = "factory/auto-merged:"
 APPROVED = "factory/approved-merge"
+AUDIT = "factory/audit:"  # Maku asked a maintainer about this merge of a live policy
+WRONG = "factory/wrong"  # a maintainer called the merge wrong, or answered the audit with a change or a close
 
 
 # A rate under this many decisions has a worst case too wide to mean anything (evidence.RateMinimum).
@@ -70,9 +73,12 @@ def labels(pr):
 
 
 def decided(p, body):
-    """The judged head by policy, for a merged pull request Maku did not merge alone."""
+    """The judged head by policy, for a merged pull request Maku did not merge alone. An audited policy's is
+    the head Maku first asked about: any change after it is a wrong call."""
     auto = [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]
-    return {policy: head for head, policy in RECORD.findall(body) if policy not in auto}
+    heads = {policy: head for head, policy in RECORD.findall(body)}
+    heads.update({policy: head for head, policy in reversed(AUDITED.findall(body))})
+    return {policy: head for policy, head in heads.items() if policy not in auto}
 
 
 def by_person(repo, p):
@@ -123,11 +129,15 @@ def summarise(repo, pulls, by_number, people, src):
     def outcome(n, p):
         """What became of a merge nobody decided. healthy is posted when the watch ends, so it is mature."""
         verdict = (VERDICT.findall("\n".join(by_number.get(n, []))) or [""])[-1]
-        if reverts.get(n) is False or n in followed or REGRESSION in labels(p) or verdict == "regression":
+        if WRONG in labels(p) or reverts.get(n) is False or n in followed or REGRESSION in labels(p) or verdict == "regression":
             return "bad"
         return "quiet" if verdict == "healthy" else "waiting"
     for n, p in prs.items():
         if not p["merged_at"]:
+            if p["state"] == "closed" and WRONG in labels(p):  # an audit answered with a close
+                for name in labels(p):
+                    if name.startswith(AUDIT):
+                        row(name[len(AUDIT):])["changed"] += 1
             continue
         auto = [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]
         for policy in auto:
@@ -142,7 +152,7 @@ def summarise(repo, pulls, by_number, people, src):
         for policy, head in decided(p, "\n".join(by_number.get(n, []))).items():
             same = p["head"]["sha"] == head
             if people[n]:
-                row(policy)["agreed" if same and reverts.get(n) is not False else "changed"] += 1
+                row(policy)["agreed" if same and reverts.get(n) is not False and WRONG not in labels(p) else "changed"] += 1
             elif same and APPROVED not in labels(p):
                 row(policy)["by_bot"] += 1
                 row(policy)[outcome(n, p)] += 1
diff --git a/scripts/shadow-merge-tally.sh b/scripts/shadow-merge-tally.sh
--- a/scripts/shadow-merge-tally.sh
+++ b/scripts/shadow-merge-tally.sh
@@ -114,7 +114,11 @@ if [ -n "$outcomes" ]; then
   # a process substitution, its failure was lost and the tally counted half the merges (S-12).
   merged=$(merged_with factory/merged)
   auto=$(merged_with factory/auto-merged)
-  prs=$(printf '%s\n%s\n' "$merged" "$auto" | jq -s 'add | unique_by(.number)' | full_logins)
+  # An audit a maintainer closed merged nothing, and is a wrong call all the same.
+  audited=$(merged_with factory/audit)
+  closed=$("$gh" pr list -R "$repo" --state closed --limit "$limit" --json number,mergedAt,labels,comments \
+    --search "label:\"factory/audit:$class\" label:\"factory/wrong\" is:unmerged closed:>=$since")
+  prs=$(printf '%s\n' "$merged" "$auto" "$audited" "$closed" | jq -s 'add | unique_by(.number)' | full_logins)
   # The follow-up label sits on the later fixing pull request, not on a merge of the class: one
   # quoted search per merge (L11) says which merges were followed up.
   followed="{}"
@@ -133,15 +137,18 @@ if [ -n "$outcomes" ]; then
         | (if $c == null then "none" else ($c.body | capture("event=monitor-[0-9]+ verdict=(?<v>[a-z]+)").v) end) as $verdict
         | [ (select($reverted | index($pr.number)) | "reverted"),
             (select($followed[$pr.number | tostring]) | "follow_up"),
+            (select([$pr.labels[].name] | index("factory/wrong")) | "wrong"),
             (select(([$pr.labels[].name] | index("factory/monitor:regression")) or $verdict == "regression") | "regression") ] as $bad
-        | { n: .number, mature: ((.mergedAt | fromdateiso8601) <= $cutoff), verdict: $verdict, bad: $bad,
+        | { n: .number, merged: (.mergedAt != null), verdict: $verdict, bad: $bad,
+            # A wrong call is a person'"'"'s answer: it does not wait for the window.
+            mature: (($bad | index("wrong")) != null or (.mergedAt | fromdateiso8601) <= $cutoff),
             drill: ($drilled | index($pr.number) != null),
             conclusive: ($verdict == "healthy" or $verdict == "regression" or ($bad | length) > 0) } ]
     | sort_by(.n)
     | (.[] | "#\(.n) \(if .mature then "mature" else "immature" end) \(.verdict) \(if (.bad | length) > 0 then (.bad | join(",")) else "-" end)\(if .drill then " drill" else "" end)"),
       ([.[] | select(.mature)] as $m
        | ($m | map(select(.conclusive))) as $k
-       | "merges=\(length) mature=\($m | length) conclusive=\($k | length) inconclusive=\(($m | length) - ($k | length)) "
+       | "merges=\(map(select(.merged)) | length) mature=\($m | map(select(.merged)) | length) conclusive=\($k | length) inconclusive=\(($m | length) - ($k | length)) "
          + "bad=\([$k[] | select(.bad | length > 0)] | length) reverted=\([$k[] | select(.bad | index("reverted"))] | length) "
          + "follow_up=\([$k[] | select(.bad | index("follow_up"))] | length) regression=\([$k[] | select(.bad | index("regression"))] | length) "
          + "drill=\([.[] | select(.drill)] | length)")
@@ -169,7 +176,9 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
   # policy'"'"'s decision (MR1).
   def wouldarm: (test("event=would-arm-[0-9]+ head=[0-9a-f]+") and contains("would auto-merge: `\($class)`"))
     or ([records[] | select(.class == $class and .v == "shadow" and .r == "shadow_would_arm")] | length > 0);
-  def judgedhead: ([capture("event=would-arm-[0-9]+ head=(?<h>[0-9a-f]+)")] | first | .h)
+  # An audit (CS4) is judged at the head Maku first asked about: any change after it is a wrong call.
+  def audited: [records[] | select(.class == $class and .v == "human" and .r == "audit_sample")] | first;
+  def judgedhead: (audited | .head?) // ([capture("event=would-arm-[0-9]+ head=(?<h>[0-9a-f]+)")] | first | .h)
     // ([records[] | select(.class == $class and .v == "shadow" and .r == "shadow_would_arm")] | first | .head);
   # The merger made this merge alone: not on an approval of the very commit merged, which is the
   # approver'"'"'s decision (evidence.approvedMerge).
@@ -184,14 +193,15 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
   | [ .[]
       | . as $pr
       | [ .comments[] | select(if ($factory | endswith("[bot]")) then .author.login == $factory else ((.author.login | login) == $factory) end) ] as $own
-      | ([ $own[] | select(.body | wouldarm) ] | sort_by(.createdAt) | last) as $last
+      | (([ $own[] | select(.body | audited != null) ] | sort_by(.createdAt) | first)
+         // ([ $own[] | select(.body | wouldarm) ] | sort_by(.createdAt) | last)) as $last
       | ([ $own[] | select(.body | record != null) ] | sort_by(.createdAt) | last) as $dc
       | { n: .number,
           judged: (if $last != null then
               ($last.body | judgedhead) as $head
               | { verdict: (if alone then "auto_merged"
                             elif ($reverted | index($pr.number)) != null then "reverted"
-                            elif .headRefOid == $head then "merged_unchanged"
+                            elif .headRefOid == $head and (any(.labels[]?; .name == "factory/wrong") | not) then "merged_unchanged"
                             else "changed" end),
                   drill: ($drilled | index($pr.number) != null),
                   model: ((($last.body | record) // {}).m // "-") }
````

- [ ] **Step 4: Run them and see them pass**

Run: `bash scripts/public-record_test.sh && bash scripts/shadow-merge-tally_test.sh && shellcheck scripts/shadow-merge-tally.sh scripts/*_test.sh`
Expected: `==> public-record_test: ok`, then `ok`, then nothing.

- [ ] **Step 5: Commit**

```bash
git add scripts
git commit -m "feat(record): read audits and wrong calls"
```

---

### Task 8: The pages

**Files:**
- Test: `web/test/policy-explainer.test.ts`
- Modify: `hack/gen-reasons.go`, and under `website/content/docs/`: `use/automation/merge-policies.md`, `reference/{merge-policies,config,cli,narration}.md`, `concepts/factory.md`, `operate/merge-policies.md`
- Generated: the reasons table of `reference/merge-policies.md`, `web/src/generated/how-policies-decide.ts`, `internal/humanapi/ui/dist/assets/app.js`

**Interfaces:**
- Consumes: the reasons of Task 4, the verb of Task 3
- Produces: the anchors `#the-audit` and `#wrong-call` on the policy reference page

The how-to page is at its ceiling of 1500 words, so the rules sit on the reference page and the how-to links to them. The web UI shows that part of the how-to as it is written, so its links are full URLs, and one assertion holds that.

- [ ] **Step 1: Edit the pages and the list of reasons**

The two rows for `audit_sample` and `audit_pending`, and the one for `unchecked_change`, in the reasons table are generated: `hack/docs.sh` writes them.

````diff
diff --git a/hack/gen-reasons.go b/hack/gen-reasons.go
--- a/hack/gen-reasons.go
+++ b/hack/gen-reasons.go
@@ -33,7 +33,8 @@ func main() {
 		"holdout_pending", "proof_fields", "proof_unseen", "proof_red", "proof_unreadable", "proof_pending",
 		"release_age_red", "release_age_pending", "label_missing", "label_not_adopted",
 		"approval_stale", "head_unreported", "changes_requested", "policy_pending", "policy_absent",
-		"gate_path", "class_paused", "auto_merge_cap", "skill_path", "skill_security",
+		"gate_path", "class_paused", "auto_merge_cap", "audit_sample", "audit_pending", "unchecked_change",
+		"skill_path", "skill_security",
 	)
 	out := append(append(append([]byte{}, raw[:start+len(startMarker)]...), []byte("\n"+table)...), raw[end:]...)
 	if err := os.WriteFile(doc, out, 0o644); err != nil { //nolint:gosec // a docs file
diff --git a/web/test/policy-explainer.test.ts b/web/test/policy-explainer.test.ts
--- a/web/test/policy-explainer.test.ts
+++ b/web/test/policy-explainer.test.ts
@@ -17,6 +17,7 @@ describe("How merge policies decide (correctness signals W9)", () => {
   it("names the pages Policies, not settings", () => {
     expect(HOW_POLICIES_DECIDE).not.toMatch(/settings\s+page/);
     expect(HOW_POLICIES_DECIDE).toContain("Policies page");
+    expect(HOW_POLICIES_DECIDE, "a shortcode shows as raw text here: use the full URL").not.toContain("{{<");
   });
   it("renders the vocabulary, links the docs, and draws no diagram of its own", () => {
     const box = policyExplainer();
diff --git a/website/content/docs/concepts/factory.md b/website/content/docs/concepts/factory.md
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -32,6 +32,7 @@ Every label below is read once a minute (`poll.issues`). Labels applied by non-m
 | `maku approve <room>`, or a maintainer's approval of the pull request's current head | Arms the merger at once: the factory reads the approval without waiting for its next pass, stops a reviewer still reading that head (`approved_early`) to save its spend, and merges when the checks hold ([merging]({{< relref "/docs/use/workflow/merging.md" >}})) | Maintainer with `write` |
 | Label `factory/revert` on an auto-merged PR within `merge.revertWindow` | Opens a revert PR via the merger App, ends the task `Reverted`, and counts against the class [breaker](#the-merge-gate) (human merges are never reverted: on a PR the factory did not merge, the factory removes the label and comments that it opened no revert, naming `maku policy drill`) | Maintainer |
 | Label `factory/drill` on an auto-merged PR **before** `factory/revert` | Marks the revert a [drill](#the-merge-gate), copies the label to the revert PR, and skips the breaker | Maintainer |
+| Label `factory/wrong` on a merged PR, or `maku policy wrong owner/name#PR --reason "..."` | Records a [wrong call]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}}): it blocks the policy's promotion and counts toward its [breaker](#the-merge-gate). Removing the label takes it back | Maintainer |
 | Label `factory/hold` on a PR | Hands the PR to a human (`held`) before class or approval checks; removing it re-enters the gate (`reentered_unheld`), though it does not disarm an already-armed GitHub auto-merge | Anyone able to label |
 | Comment `/factory split` alone on a line on a `split_proposed` issue | Approves the proposed [split](#splits) and charges every part to the commenter (read before `/factory retry`) | Maintainer with `write` |
 | Comment `/factory retry` alone on a line on an escalated issue or PR | Queues a fresh run ([Escalation](#escalation-reminders-and-stale-tasks)) | Maintainer with `write` |
@@ -779,10 +780,12 @@ this; a maintainer's `class:` label naming a longer window is.
 | `factory/merged:<class>` | Every monitored merge, auto or not | The merge is in the class's ledger |
 | `factory/follow-up-of:#<n>` | A later merged pull request | It fixed lines of #n: one bad outcome of #n (`outcome=follow_up`) |
 | `factory/monitor:regression` | The monitored pull request | Its verdict was `regression`: a bad outcome |
+| `factory/audit:<class>` | A pull request a live prose policy asked a maintainer about | With `factory/auto-merged:<class>`, the count to the next question |
+| `factory/wrong` | A merge a maintainer called wrong, or an audited pull request they changed or closed | A bad outcome, whatever the monitor said |
 
 **What demotes.** The breaker counts, among a class's newest `window` merges, reverts, follow-ups
-and regressions: `maxReverts` of the first, or `maxFollowUps` of the others, send the class back
-to human review (`class_paused`). A ledger read that fills its page of 100 with its oldest pull
+regressions and wrong calls: `maxReverts` of the first, or `maxFollowUps` of the others, send the class
+back to human review (`class_paused`). A wrong call on an audited class counts with `maxFollowUps` at 0 too. A ledger read that fills its page of 100 with its oldest pull
 request still inside the window or the day fails closed (`ledger_truncated`). These reads (the
 regression and merged labels, a follow-up read per windowed merge, the truncation check) happen only
 for a repository with a class that declares `monitor` or with `maxFollowUps > 0`; without either the
diff --git a/website/content/docs/operate/merge-policies.md b/website/content/docs/operate/merge-policies.md
--- a/website/content/docs/operate/merge-policies.md
+++ b/website/content/docs/operate/merge-policies.md
@@ -219,7 +219,7 @@ request and in the room before the merge.
 |---|---|
 | `maxPerDay` | Auto-merges per repository per day, every live policy together; past it, pull requests wait for a person |
 | `verifyFor`, `revertWindow` | How long the default branch's CI is watched after an auto-merge (30m), and how long a maintainer's `factory/revert` still applies (7 days) |
-| `breaker: {window, maxReverts, maxFollowUps, recoverAfter}` | Over the last `window` merges of a policy, `maxReverts` reverts (or `maxFollowUps` follow-up fixes) send it to human review; `recoverAfter` clean, mature merges bring it back |
+| `breaker: {window, maxReverts, maxFollowUps, recoverAfter}` | Over the last `window` merges of a policy, `maxReverts` reverts (or `maxFollowUps` follow-up fixes and [wrong calls]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}})) send it to human review; `recoverAfter` clean, mature merges bring it back |
 | `paused: {reason}` | Every factory merge on the repository stops; `maku policy pause` and `maku policy resume` print the edit or open its GitOps pull request |
 
 `AgentFactoryAutoMergeReverted`, `AgentFactoryMergeRegression`, `AgentFactoryClassPausedLong` and
diff --git a/website/content/docs/reference/cli.md b/website/content/docs/reference/cli.md
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -132,6 +132,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `policy backtest FILE --repository owner/name [--since 30d]` | Re-decides recorded pull-request diffs under an edited policy file. Prints only changed and unknown rows, each linked to its real pull request with before and after, then changed, unchanged and unknown counts and a warning when the edited rule matches none. A missing immutable diff or original oracle findings is `unknown`, never `unchanged`. `--since` is days or an explicit date; `--output json` returns the same result |
 | `policy promote POLICY --repository owner/name [--exception ID]` | Re-reads eligibility, under the approved exception `--exception` names when given, and opens the one-line promotion pull request through the factory; prints its URL. Without `gitops`, prints the `gh pr create` command instead. `--output json` returns the broker's reply: the promotion record, the proposal and, for a policy the repository's own file holds, its `kind` (`raise` or `lift`) and `head`. A refusal says its cause and next step, as the [refusal table]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}) does, and a `not_eligible` lists each blocker |
 | `policy drill owner/name#PR` | Opens a revert of that merged pull request labelled `factory/drill`; a maintainer still merges it. `--output json` returns the revert number and URL |
+| `policy wrong owner/name#PR --reason "..."` | Records a [wrong call]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}}) on that merged pull request, or on an audited one that was closed: the factory App posts the reason (one line, 300 characters at most), then the merger labels it `factory/wrong`. Maintainers with write only. `--output json` returns its number and URL |
 | `policy validate\|export\|check\|simulate\|diff --config FILE [--manifests FILE]... --repository owner/name [files]` | A repository's merge policy file, offline against a factory config and the manifests served over it: `validate` checks equivalence and accepts `--output json`; `export` writes a bound repository's bindings as the file's `mergePolicies` (a repository whose classes are the config file's is refused: `maku config migrate --from` first), `check FILE` proves it equivalent to them (not merely valid), `diff OLD NEW` validates both and names each class's tightening or relaxation, `simulate FILE FIXTURE...` replays the conformance fixtures under both. `diff` and `simulate` need `policyManagement.stage` at `simulate` or `manage` in that config. See [merge policies]({{< relref "/docs/reference/merge-policies.md#workflows" >}}) |
 | `policy pause --repository owner/name --reason TEXT` | Prints the `merge.paused` manifest edit. With `--config` naming a `Factory` whose `spec.gitops` is set, updates only that field in the named GitOps manifest and opens a pull request; Maku never merges it. A repository already paused with the same reason is refused before anything is written. `--output json` returns the edit or PR URL |
 | `policy resume --repository owner/name` | Prints `merge.paused: null`, or opens the corresponding GitOps pull request when `--config` names a GitOps-enabled Factory; a repository whose manifest is not paused is refused with `is not paused`, and no pull request is opened |
@@ -148,7 +149,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `mcp [--advanced]` | Relays a coding agent's MCP messages to the broker on stdio, for an agent that cannot connect to it itself; `--advanced` also lists the tools that work on this machine ([below](#the-mcp-server)) |
 | `fork <room> --at SEQ [--role R] [--pr URL] [--egress pypi,npm] [--note TEXT] [--approvals attended\|unattended]` | A room of your own from events 1 to `SEQ`, with an optional run. `--role`: `implementer`, `reviewer` or `triager`; `--pr`: the reviewer's pull request; `--egress`: extra egress allow-lists (`pypi`, `npm`, `golang`, `crates`, `maven`, `node`); `--note`: why you fork, under 1 KiB once labelled as machine-sent (about 900 bytes); `--approvals`: `attended` by default, so the fork asks before risky actions even when the source is an unattended factory room, `unattended` keeps an unattended source's policy (an attended source stays attended). Prints the new room's URL |
 
-`queue` and `policy backtest|promote|drill` run (`maku policy` lists them among its verbs) but `maku help` does not print them, nor `drill plant --wait` (default 15 minutes) or `config export --file`. Flags may come before or after the positional arguments. Source: `internal/app/maku.go`.
+`queue` and `policy backtest|promote|drill|wrong` run (`maku policy` lists them among its verbs) but `maku help` does not print them, nor `drill plant --wait` (default 15 minutes) or `config export --file`. Flags may come before or after the positional arguments. Source: `internal/app/maku.go`.
 
 `status` leads with the brief's head, prints the room card, then the cursor. For a task's room:
 
diff --git a/website/content/docs/reference/config.md b/website/content/docs/reference/config.md
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -58,7 +58,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first \| always}`; `tester` takes `when: repository.testFirst`; `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5). `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form where the file omits them |
 | `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
 | `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
-| `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `maxGrantLifetime` 2160h (90 days) |
+| `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, auditEvery, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `auditEvery` 5 (2 to 10); `maxGrantLifetime` 2160h (90 days) |
 | `policyManagement.stage` | `read`, `simulate` or `manage`: how far repository-file management is rolled out. `read` observes the file, `simulate` adds structural/fixture simulation and dual evaluation, `manage` adds repository authority, approval memory and promotion. Legacy switch blocks are refused; see [upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}}) | `manage` |
 | `policyManagement.operators` | GitHub logins who decide promotion exceptions; read by the broker | None: no exception can be approved |
 | `gitops` | `{repository, path, branch?}`: one GitHub repository and manifest file where policy-change pull requests are opened. Used by `maku policy pause/resume` and promotion; rollback drills revert a merged PR in its own repository. `branch` defaults to `main`. Maku never merges those pull requests | Unset: print the manifest edit or `gh pr create` command instead of opening a PR |
diff --git a/website/content/docs/reference/merge-policies.md b/website/content/docs/reference/merge-policies.md
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -128,8 +128,8 @@ approves. Six changed files do not: `patch_too_large`, "6 files changed, limit 5
 > **Would merge without you when** an agent changes Markdown files, at most 5 files and 100 lines,
 > 2 a day, and a reviewer approves. **Meaning checked by** nothing: this is prose.
 
-The record reads `… signal=none`: nothing judged the meaning. Twenty agreed decisions promote it,
-and every merge of it is unchecked.
+The record reads `… signal=none`: nothing judged the meaning. Twenty agreed decisions promote it. Once
+live, Maku still [asks you about one merge in five]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}).
 
 ### Required workflow stages (`spec.requires`)
 
@@ -412,6 +412,7 @@ All three blocks live at the top level of the factory's config (or `Factory.spec
 | `mergeGuardrails.protectedFiles` | list of regexp | `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`, always first | Appended to every bound policy's `protectedFiles` |
 | `mergeGuardrails.mandatoryChecks` | list of check names | none | Appended to every bound policy's `holdoutChecks` |
 | `mergeGuardrails.maxPatchFiles`, `maxModifiedLines`, `maxPerDay` | int | 0, read as `10`, `300` and `5` | A policy cap above it is clamped; an explicit binding cap above it is `GuardrailMismatch`; one without it inherits it |
+| `mergeGuardrails.auditEvery` | int | 0, read as `5` | `2` to `10`: a live policy that nothing checks for meaning [asks a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}) about every `auditEvery`-th merge. No value turns it off |
 | `mergeGuardrails.maxGrantLifetime` | duration | 0, read as `2160h` (90 days) | `0` to `8760h`. Every lookup expires a grant older than this since its creation or last renewal |
 | `policyManagement.stage` | `read` \| `simulate` \| `manage` | `manage` | See [the stages]({{< relref "/docs/operate/upgrading.md#repository-file-authority" >}}) |
 | `policyManagement.operators` | list of GitHub logins | none: no exception can be approved | Read by the broker |
@@ -886,6 +887,35 @@ Below the minimum, a maintainer may request an exception (a lower minimum and a
 to 2,000 characters); one of `policyManagement.operators` approves or refuses it once. An approved
 exception lasts 14 days; bad outcomes and the drill still block.
 
+### Live prose is audited {#the-audit}
+
+A live prose policy asks a maintainer about one merge in five (`mergeGuardrails.auditEvery`, 2 to 10).
+The pull request it asks about passed the whole gate. It waits as `audit_sample`, labelled
+`factory/audit:<policy>`, with a comment: "Policy `docs` would have merged this. Maku asks you about one
+in five: merge it unchanged if you agree."
+
+| You | Maku records |
+|---|---|
+| Merge it at the commit it asked about, or approve that commit | An agreed decision |
+| Change it first, then merge it | A **wrong call**, whatever the size of the change |
+| Close it | A **wrong call** |
+| Do nothing | Nothing yet. The policy merges four more (at the default rate), then every pull request waits as `audit_pending`. At most eight merge between two answers |
+
+Maku never closes an audited pull request as stale. Nothing turns the audit off.
+
+### Report a wrong call {#wrong-call}
+
+Label a merged pull request `factory/wrong`, at any time, or say why at once:
+
+```bash
+maku policy wrong owner/name#398 --reason "It documents a flag that was removed."
+```
+
+Only a maintainer's label counts; another person's is removed. Maku says it once on the pull request and
+once on the control issue. A wrong call blocks the policy's promotion while it is in the evidence window. It
+counts toward the policy's pause beside the follow-up fixes (`merge.breaker.maxFollowUps`); for an audited
+policy it counts even when that is 0. Remove the label to take the call back.
+
 ### Approval memory
 
 For a pull request a live policy's `requiresApproval` subset sent to a maintainer
@@ -1001,6 +1031,9 @@ The gate's policy-related reasons. Every other reason is in [the factory]({{< re
 | `gate_path` | it touches a gate path, so an agent can never merge it | a maintainer reviews the task and chooses the next step |
 | `class_paused` | auto-merge of this class is paused after a revert, a follow-up fix or a regression in its recent merges | a maintainer reviews the task and chooses the next step |
 | `auto_merge_cap` | today's auto-merge cap is reached | a maintainer reviews the task and chooses the next step |
+| `audit_sample` | its policy would have merged it, and Maku asks a maintainer about one in a few | a maintainer merges it unchanged if they agree; a change or a close records a wrong call |
+| `audit_pending` | its policy waits for a maintainer's answer on an earlier pull request it asked about | a maintainer answers the open pull request labelled `factory/audit:`, or merges this one |
+| `unchecked_change` | it changes a file that is not prose, and nothing checks what the change means | a maintainer reviews the task and chooses the next step |
 | `skill_path` | it changes a skill under .agents/skills/, which only a maintainer on the default branch may do | a maintainer reviews the task and chooses the next step |
 | `skill_security` | the skill security scan found a high-severity issue or could not run at this head; a maintainer who has read it overrides with /factory skill-override <head> <reason> | read the scan comment, then override with /factory skill-override <head> <reason> or push a fix |
 <!-- reasons:table:end -->
@@ -1011,7 +1044,7 @@ Other policy vocabularies:
 |---|---|
 | `maku_factory_policy_load_errors_total{reason}` | `invalid`, counted at every read; `unreadable`, `stale`, counted per gate pass of a cut-over repository. A binding over a guardrail is refused alone (`GuardrailMismatch`), never the file |
 | `policy diff` | `unchanged`, `tightening`, `relaxation` |
-| Promotion blockers | `below_minimum`, `bad_outcome`, `no_drill` |
+| Promotion blockers | `below_minimum`, `bad_outcome`, `no_drill`, `Unchecked` (nothing checks the policy's meaning, and it is not prose) |
 | Settings API refusals | `not_a_maintainer`, `not_an_operator`, `no_such_class`, `not_promotable`, `evidence_pending`, `not_eligible`, `exception_unusable`, `minimum_not_below`, `justification_length`, `bad_state`, `records_unavailable` |
 | Grant API refusals | `bad_predicate`, `repository_permission`, `grant_state` (status or version moved: reload), `grants_unavailable` |
 
diff --git a/website/content/docs/reference/narration.md b/website/content/docs/reference/narration.md
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -193,6 +193,9 @@ An approval counts only once the head has stopped moving. GitHub must have recor
 | `ledger_truncated` | A merge-ledger read filled its page of 100 and its oldest pull request is still inside the breaker window or today, so the ledger may under-count; nothing arms. A maintainer decides |
 | `ci_wait_expired` | The pull request waited `merge.awaitingCIFor` in `AwaitingCI` and a required check never reported. A release-age status posted as pending waits longer, up to 7 days or the bound if that is larger. The message names the checks. A maintainer decides |
 | `auto_merge_cap` | `merge.maxPerDay` is reached |
+| `audit_sample` | Its live policy passed the whole gate and asks a maintainer about one merge in a few. Merge it unchanged to agree; a change or a close records a wrong call |
+| `audit_pending` | An earlier audited pull request of its policy has no answer yet, and the policy has merged all it may meanwhile |
+| `unchecked_change` | It changes a file that is not prose, under a live policy that nothing checks for meaning |
 | `held` | The pull request carries `factory/hold`. Removing the label returns it to the gate |
 | `not_owned` | The repository's `.github/maku.yaml` does not name this factory ([the fence]({{< relref "/docs/reference/config.md#the-ownership-fence" >}})) |
 | `shadow_would_arm` | Every check holds and the class is in shadow. Next step: merge or close it |
diff --git a/website/content/docs/use/automation/merge-policies.md b/website/content/docs/use/automation/merge-policies.md
--- a/website/content/docs/use/automation/merge-policies.md
+++ b/website/content/docs/use/automation/merge-policies.md
@@ -71,9 +71,8 @@ pages, in `maku policy` and in the comments names who judged it: a signal, a mai
 ![Holds, agreed, signal-checked. Pull request, head reported; Fixed base, CI, fence; Waits for a maintainer; A policy holds?, files, caps, reviewer, holdouts; Correctness signal?; signal-checked; unchecked; Mode; Would-merge record; Merged by the policy; Maintainer merges it unchanged?; agreed; Monitor window; wrong call; quiet; Evidence; Breaker: the policy goes back to a maintainer; and 12 more](/images/diagrams/docs-use-automation-merge-policies-holds-agreed-signal-checked.svg)
 
 The [correctness-signals design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-26-merge-policy-correctness-signals-design.md)
-also describes rules this page does not: an unchecked policy kept in shadow, an audit of live prose,
-the `factory/wrong` label and sensitive kinds. The gate does not enforce them yet, and no page or
-comment promises them.
+also describes rules this page does not: sensitive kinds, and late fixes offered as candidates. The gate
+does not enforce them yet, and no page or comment promises them.
 
 ### What checks the meaning
 
@@ -96,7 +95,13 @@ These are bounds or supporting evidence, never a signal:
 | Monitor: main's CI, Flux, RunLore's `resolved` | Loud breakage only; a silenced alert also resolves |
 
 A policy whose every `allowedFiles` pattern ends in `\.md$`, `\.mdx?$`, `\.rst$`, `\.txt$` or
-`\.adoc$` is **prose**: nothing checks its meaning, and the pages say so.
+`\.adoc$` is **prose**: nothing checks its meaning, and the pages say so. A policy that nothing checks
+and that is not prose never merges without you: bound `live`, it is served in `shadow`, and its status
+reads `Unchecked`.
+
+A live prose policy [asks a maintainer about one merge in five](https://maku.build/docs/reference/merge-policies/#the-audit):
+merge that pull request unchanged if you agree. Any change to it, or a close, is a wrong call. For a merge you
+find wrong later, [label it `factory/wrong`](https://maku.build/docs/reference/merge-policies/#wrong-call).
 
 Each decision that holds records its signal: `signal=links-only:ok`, `signal=contract:ok`, or
 `signal=none`. A refusal records none. The same one sentence about a policy, built by one function,
````

- [ ] **Step 2: Generate, build the page's bundle, and check**

```bash
hack/docs.sh && hack/vocabulary.sh && hack/claims.sh && hack/names.sh
task ui:build
cd web && npx tsc --noEmit && npx vitest run && cd ..
```

Expected: every script ends without an error, and the web suite passes. `how-policies-decide.ts` and `app.js` change: commit both.

- [ ] **Step 3: Commit**

```bash
git add hack website web internal/humanapi/ui/dist
git commit -m "docs(merge-policy): explain the audit and wrong calls"
```

---

### Task 9: The gate, the pull request, and the first live question

- [ ] **Step 1:** `task lint`, `task check` and `task site:check` all exit 0.
- [ ] **Step 2:** Open the pull request, titled `feat(merge-policy): audit live prose and let a maintainer call a merge wrong`. Its description says three things first: no policy that is live today is audited (the live ones are checked by their shape); a policy bound live that nothing checks and that is not prose will now be served in shadow and read `Unchecked`; and nothing turns the audit off.
- [ ] **Step 3: Before the upgrade, list the live bindings.** Run `maku policy list --repository owner/name` for each repository. Any live policy that is checked by nothing must be known to its maintainers before the upgrade: prose will be audited from its first decision if it already has four merges alone, and anything else falls to shadow.
- [ ] **Step 4: After the upgrade, try the label once.** Run `maku policy wrong` on a merge that was really wrong, or on none. Do not label a good merge to test it: it would enter the public record.
- [ ] **Step 5: When the first prose policy goes live, follow its fifth decision.** The pull request must carry `factory/audit:<policy>` and the question. Merge it unchanged if you agree, then check that `maku policy` counts one more agreed decision and that the next four merge alone.

## What each rule is proven by

| Rule | Proof |
|---|---|
| CS4, who: live and unchecked only | `auditedClass`; `TestALiveProsePolicyIsAudited`; the existing merge tests of checked policies are unchanged |
| CS4, every fifth, 2 to 10, default 5 | `TestAuditReason`, `TestAnAuditAsksOnThePullRequest` (one in three), the `auditEvery` cases of `mergepolicy_test.go` |
| CS4, the question carries its record and says why | `TestAnAuditAsksOnThePullRequest` |
| CS4, merged unchanged: agreed, the count restarts | `TestAnAnsweredAuditIsSettled`, `TestALiveProsePolicyIsAudited`, `TestAuditsAndWrongCallsAreEvidence` |
| CS4, changed or closed: a wrong call the breaker counts | `TestAnAnsweredAuditIsSettled`, `TestAnAuditsOwnTaskSettlesIt` |
| CS4, not answered: at most 8, then every decision waits | `TestAuditReason` (each rate from 2 to 10), `TestALiveProsePolicyIsAudited`, `TestAnAuditIsNeverClosedAsStale` |
| The count survives a lost cluster | `TestALiveProsePolicyIsAudited` puts the merges and the questions on GitHub only |
| CS2, a live policy that nothing checks and that is not prose is served in shadow | `TestServe`, `TestALiveUncheckedBindingIsServedInShadow`, `TestALiveUncheckedFileBindingRunsInShadow` |
| CS2, the extension is read again at decision time | `TestAnUncheckedPolicyMergesProseOnly`, `TestProsePath` |
| No unchecked merge without the audit in force | `audited` is the last step before every merge a policy makes; `TestAnUnwrittenAuditMergesNothing`; `auditEvery` has no value that disables it |
| CS6, `factory/wrong`: a maintainer's only, any time, said once | `TestAWrongCallIsSaidOnce`, `TestAWrongCallPausesAPolicy` |
| CS6, `maku policy wrong` with a reason | `TestWrongLabelsTheMergeWithTheReason`, `TestPromotionAndDrillRoutes` |
| CS6, evidence counts it as bad | `TestAuditsAndWrongCallsAreEvidence`, `scripts/public-record_test.sh`, `scripts/shadow-merge-tally_test.sh` |

## Known limits

- "Update branch" on GitHub, a rebase, or a new agent revision after the question changes the commit, so the merge counts as a wrong call. Decision 8 says any change does. A maintainer removes `factory/wrong` to take it back.
- Two decisions of one policy taken at the same moment can both read the same count, as they can with the daily cap.
- A live prose decision costs up to about 22 more GitHub reads: two label searches, and the label events of at most 20 past questions.
- A **draft** audited pull request can still be closed as stale after 14 days. It then counts as no answer, never as agreement.
- `factory/wrong` on a merge that no policy judged is said on the pull request and counted nowhere.
