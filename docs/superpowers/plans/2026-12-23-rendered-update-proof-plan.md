# A rendered proof for dependency updates: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A dependency update merges alone only when a job of the repository rendered its manifests before and after, and nothing but versions moved.

**Architecture:** The repository's own workflow renders both sides and uploads `proof.json`. The factory never runs Helm: from the check run on the judged commit it finds the job, checks which workflow file it came from, downloads the artifact, and a pure package (`renderproof`) judges it. The gate gets one more condition, last in its order, for policies that declare a `proof`.

**Tech Stack:** Go, TypeScript, Python 3 with PyYAML, GitHub Actions, Helm, `yq`, Hugo.

**Spec:** [2026-12-23-rendered-update-proof-design.md](../specs/2026-12-23-rendered-update-proof-design.md)

**Starts from:** [measured error rates](2026-12-23-measured-error-rates-plan.md), merged. Every diff below is cut on top of it. These files change in both plans: `evidence/evidence.go`, `forge/{absent,forge}.go`, `forge/forgetest/fake.go`, `reconciler/knownbad_test.go` and two of its cases, `scripts/shadow-merge-tally.sh`, `concepts/factory.md`, `website/data/known-bad.json`, `web/src/settings.ts`. The changes sit in different places of each file and apply cleanly.

## Global Constraints

- One pull request on `Smana/maku`, branch `feat/rendered-update-proof`. Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **A policy without `proof` decides exactly as before**, and its decision record does not change by one byte.
- **Fail closed.** Anything the factory cannot read, or does not know, refuses with a reason. A failed GitHub read is an error and is retried, never a pass.
- The text in `proof.json` comes from charts somebody else wrote. It is bounded when parsed, and only `renderproof.Inert` text reaches a comment, a page or a log.
- **No value from a `Secret`** leaves the comparison script.
- The factory gets no new permission: it already reads Actions for the detector's artifacts.
- Reader pages: links through `{{< relref >}}`, no design ids, no cluster names. One exception: the section of `merge-policies.md` that the web UI copies uses full URLs.
- Never run a command with `HOME=...` or `env -i`. Heavy Go suites run one at a time. `task check` exits 0 before the pull request.

## Verified before planning

The change was built in a scratch worktree at `9fe288c3`, then replayed task by task on top of the measured-error-rates code: tests first, seen failing, then the code, seen passing.

| Question | Answer |
|---|---|
| Can a check run lead to its workflow file and artifact? | Yes. For a GitHub Actions check, the check run's id is the job's id. The job gives the run, and the run gives the file, the event and the artifacts. `RunArtifact` exists (`internal/factory/forge/actions.go:49`) |
| Where is "shadow only" enforced for minor updates? | One line, `internal/factory/config/classes.go:487`. It becomes "needs a proof when live" |
| Is there a pattern for a value the repository supplies? | Yes, `oracleWorkflow` (`internal/factory/config/binding.go:211`): the policy or the binding sets it, never both |
| What pins a check to GitHub Actions today? | `holdoutChecks` (`internal/factory/reconciler/gate.go:124`). The proof shares its reading |
| **Are exactly 7 of the 21 updates allowed?** (acceptance 1) | **Yes, checked twice.** Once from the rendered-diff comments, once from real `helm template` renders of every chart the updates touched. Patch 3073, 3071, 2864, 2823, 2816, 2582 and minor 2809 are allowed, 7 refuse `proof_unseen`, 7 refuse `proof_fields` |
| Does #2876 name the permission? (acceptance 2) | Yes: `ClusterRole cloudnative-pg` (`rules[].verbs[]`) |
| Does it work with cloud-native-ref's own renderer? | Yes, with the change in the follow-up section. The whole repository was rendered before and after two real updates: #2876 refuses and names the permission, #3071 (keda) is allowed. **Without that change every update would refuse**: harbor, the load balancer and victoria-metrics generate certificates and passwords at each render, in charts the update does not touch |
| What did real charts break? | Two things, both fixed below. PyYAML refuses the plain `=` in Prometheus' CRDs. And #2809 moves a version label on a `Secret`, which the first version of the script hid from the judge |
| Which updates will always wait for a person? | Those **of** a chart that generates a certificate or a password at each render, such as aws-load-balancer-controller, victoria-metrics-k8s-stack and harbor. A random value refuses, as the spec asks |
| Which checks passed on the whole change? | The Go tests of every package the change touches, golangci-lint on `internal/factory` and `internal/summary`, `tsc` and the whole web suite (2,180 tests), `rendered_proof_test.py`, `shadow-merge-tally_test.sh`, `actionlint`, `hack/docs.sh`, `hack/claims.sh`, `hack/vocabulary.sh`, `hack/names.sh` |
| **Not run** | `task check` as a whole, the rebuild of the UI bundle, and the example workflow on GitHub itself. Its render step ran locally on two real charts: cloudnative-pg 0.29.1 to 0.29.2, beside a load balancer chart that did not move |

## Spec deviations

| Spec | Plan | Why |
|---|---|---|
| D1: the binding supplies `check` and `workflow` | Two flat fields, `proofCheck` and `proofWorkflow` | Same shape as `oracleWorkflow`, and the same `ParameterTwice` refusal |
| D2: `from` and `to` never for a `Secret` | Written for a `Secret`'s version **labels** only | Acceptance 1 needs it: #2809 moves such a label. A label is not the `Secret`'s data |
| D2: the script knows nothing of the render | The renderer also hands it `rendered.txt`, one `<namespace>/<name>` per chart it rendered | Without it the script cannot tell "rendered, nothing moved" from "not rendered" |
| Failure cases: the script blanks the known random values | It also needs the renderer to render a chart with unchanged inputs only once, for both sides. The example does it | A `Secret`'s random data cannot be blanked without also hiding a real change in a `Secret` |
| D3, for an empty list | Under `versions`, a proof that shows no change refuses with `proof_unseen` | The update did move something. An empty list means that the render does not cover it |
| D5: `n/a` when the policy has none | The record has no `proof=` at all | Keeps every existing record identical (acceptance 5) |
| D5: one sentence for a held update | Split: "Meaning checked by the rendered manifests" is the policy's sentence, and "rendered manifests: 3 objects changed, versions only" is in the decision's details | The first is built per policy, the second per pull request |
| D5: five objects, in order | Permissions first, one entry per object | With five places, a permission must not fall behind five Deployments |
| Failure cases: "re-run the job" | True until the pull request is handed off. After that, `proof_red` and `proof_unreadable` come back only on a new head | Same rule as `ci_red` on an adopted pull request |
| D6: two files | A third, the script's test | It runs in `task scripts` |

**Known limits, for the reviewer:**

- Only a Flux source makes a live `deps-patch` need a proof. A repository delivered by Argo CD or by hand can still go live without one. The known-bad set keeps that case as one that gets through.
- The live rule reads `merge.fluxSource` from bindings. Classes still declared in the factory's own config file do not get it.
- One policy with a `proof`, shared by a repository with manifests and one without, asks both for a proof. Use two policies there.
- A pull request that bumps one rendered file and one file the workflow does not render is not caught. `allowedFiles` must match what the workflow renders. The guide says so.

## Files

| File | Responsibility |
|---|---|
| `internal/factory/config/{classes,binding}.go` | The field, its validation, who needs it |
| `internal/factory/renderproof/` (new) | Parse, bound and judge `proof.json`; the words about it |
| `internal/factory/forge/actions.go` | From a check run to its workflow, run and artifact |
| `internal/factory/reconciler/proof.go` (new) | The read, and the gate's condition |
| `internal/factory/{decision,narrate,reasons,policyview,evidence,meaning}` | The record and every surface that names a reason |
| `examples/proofs/rendered/` (new) | What a repository copies |
| `website/content/docs/use/automation/rendered-proof.md` (new) | The guide |

```mermaid
flowchart LR
  T1["1 field"] --> T4["4 gate"]
  T2["2 judge"] --> T4
  T3["3 forge read"] --> T4
  T4 --> T5["5 reasons"] --> T6["6 sentence, web"]
  T4 --> T8["8 known-bad set"]
  T7["7 example"] --> T9["9 docs"]
  T6 --> T9
```

---

### Task 1: The `proof` field, and who needs it

**Files:**
- Modify: `internal/factory/config/classes.go`, `internal/factory/config/binding.go`, `internal/factory/mergepolicy/structural.go`
- Generated: `internal/factory/config/zz_generated.deepcopy.go`, `config/crd/`, `charts/agent-factory-crds/files/`, `schemas/v1alpha1/repository.schema.json` and its copy under `website/static/`
- Test: `internal/factory/config/{classes,binding}_test.go`, `internal/factory/mergepolicy/bindings_watch_test.go`, `internal/app/maku_config_test.go`

**Interfaces:**
- Produces:
  - `config.Proof{Kind, Check, Workflow, Allow string}`, as `Proof *Proof` on `MergeClass` (so on `MergePolicy.spec`) and on `Class`
  - `config.ProofRendered = "rendered"`, `ProofAllowNone = "none"`, `ProofAllowVersions = "versions"`
  - `Binding.ProofCheck`, `Binding.ProofWorkflow` (JSON `proofCheck`, `proofWorkflow`)

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/config/classes_test.go b/internal/factory/config/classes_test.go
--- a/internal/factory/config/classes_test.go
+++ b/internal/factory/config/classes_test.go
@@ -175,7 +175,12 @@ func TestBadAdoptionFails(t *testing.T) {
 		"no logins":                 {base + "x: {author: {adopt: {logins: [], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true}", "class x: author.adopt needs logins and branches"},
 		"an unanchored branch":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['renovate/']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "renovate/" must be ^ and a literal prefix`},
 		"semver without modifyOnly": {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch}", "class x: a semver shape needs modifyOnly: true"},
-		"a minor class live":        {base + "x: {live: true, author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-minor, modifyOnly: true}", "class x: semver-minor is shadow only (M2)"},
+		"a minor class live":        {base + "x: {live: true, author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-minor, modifyOnly: true}", "class x: a live semver-minor policy needs a rendered proof"},
+		"a proof of another kind":   {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: test, check: p, workflow: .github/workflows/p.yaml, allow: none}}", `class x: proof.kind "test" is not rendered`},
+		"a proof with no check":     {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, workflow: .github/workflows/p.yaml, allow: none}}", "class x: proof.check names no check"},
+		"a proof from elsewhere":    {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, check: p, workflow: ci/p.yaml, allow: none}}", `class x: proof.workflow "ci/p.yaml" is not a file under .github/workflows/`},
+		"a proof that allows more":  {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, check: p, workflow: .github/workflows/p.yaml, allow: all}}", `class x: proof.allow "all" is none or versions`},
+		"a proof of a prose class":  {base + "x: {allowedFiles: ['^docs/.+$'], proof: {kind: rendered, check: p, workflow: .github/workflows/p.yaml, allow: none}}", "class x: proof needs diffShape semver-patch or semver-minor"},
 		"a login with no [bot]":     {base + "x: {author: {adopt: {logins: ['renovate'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.logins "renovate" must end in [bot]`},
 		"a branch alternation":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^renovate/|.*']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "^renovate/|.*" must be ^ and a literal prefix`},
 		"a branch wildcard":         {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^renovate/.*']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "^renovate/.*" must be ^ and a literal prefix`},
diff --git a/internal/factory/config/binding_test.go b/internal/factory/config/binding_test.go
--- a/internal/factory/config/binding_test.go
+++ b/internal/factory/config/binding_test.go
@@ -34,8 +34,34 @@ func adoptPolicy(shape string) PolicySpec {
 		Author: &Author{Adopt: &Adopt{Logins: []string{"renovate[bot]"}, Branches: []string{"^renovate/"}}}}}
 }
 
+// provenPolicy is adoptPolicy with a proof that leaves its check and workflow to the binding.
+func provenPolicy(shape string) PolicySpec {
+	p := adoptPolicy(shape)
+	p.Proof = &Proof{Kind: ProofRendered, Allow: ProofAllowVersions}
+	return p
+}
+
+func provenBinding(name, mode string) Binding {
+	return Binding{Name: name, Mode: mode, ProofCheck: "Rendered manifest proof", ProofWorkflow: ".github/workflows/rendered-proof.yaml"}
+}
+
 var testProfiles = map[string]HarnessProfile{"solo": {Template: "solo", Tier: "standard"}, "tf": {Checks: true}}
 
+// A policy that leaves the proof's check and workflow to its bindings is valid alone, and resolving
+// one binding never writes into the policy another shares.
+func TestAPolicyMayLeaveItsProofToBeLocated(t *testing.T) {
+	p := provenPolicy("semver-minor")
+	if got := ValidatePolicy("deps-minor", p, PolicyContext{}); len(got) != 0 {
+		t.Fatalf("refused alone: %v", got)
+	}
+	if _, refused := Resolve("deps-minor", p, provenBinding("deps-minor", ModeLive), PolicyContext{}, Merge{}); refused != nil {
+		t.Fatalf("refused: %+v", refused)
+	}
+	if p.Proof.Check != "" || p.Proof.Workflow != "" {
+		t.Fatalf("a binding wrote into the shared policy: %+v", p.Proof)
+	}
+}
+
 // B4: one row per field kind. Each row starts from dead-links (or names its own policy), changes
 // one thing, and states the reason or the resolved class.
 func TestResolve(t *testing.T) {
@@ -129,7 +155,35 @@ func TestResolve(t *testing.T) {
 			reason: ReasonGuardrailMismatch, msg: "maxPerDay 2 is over the guardrail's 1"},
 		// Invalid: the resolved class fails the class rules.
 		"semver-minor live": {class: "deps-minor", policy: func(p *PolicySpec) { *p = adoptPolicy("semver-minor") }, bind: func(b *Binding) { *b = Binding{Name: "deps-minor", Mode: ModeLive} },
-			reason: ReasonInvalid, msg: "class deps-minor: semver-minor is shadow only (M2)"},
+			reason: ReasonInvalid, msg: "class deps-minor: a live semver-minor policy needs a rendered proof: add proof, or set mode: shadow"},
+		// The rendered proof: a live patch policy needs one where Flux delivers, a live minor one
+		// everywhere. The check and the workflow are the policy's or the binding's, never both.
+		"semver-minor live with a proof": {class: "deps-minor", policy: func(p *PolicySpec) { *p = provenPolicy("semver-minor") },
+			bind: func(b *Binding) { *b = provenBinding("deps-minor", ModeLive) },
+			check: func(t *testing.T, c Class) {
+				want(t, c.Live && c.Proof.Check == "Rendered manifest proof" && c.Proof.Workflow == ".github/workflows/rendered-proof.yaml" && c.Proof.Allow == ProofAllowVersions, "the policy's proof, on the binding's workflow")
+			}},
+		"semver-patch live under Flux, no proof": {class: "deps-patch", policy: func(p *PolicySpec) { *p = adoptPolicy("semver-patch") },
+			bind: func(b *Binding) { *b = Binding{Name: "deps-patch", Mode: ModeLive} }, merge: Merge{FluxSource: "flux-system/flux-system"},
+			reason: ReasonMissingParameter, msg: "needs a rendered proof: add proof to MergePolicy deps-patch, or set mode: shadow"},
+		"semver-patch live under Flux with a proof": {class: "deps-patch", policy: func(p *PolicySpec) { *p = provenPolicy("semver-patch") },
+			bind: func(b *Binding) { *b = provenBinding("deps-patch", ModeLive) }, merge: Merge{FluxSource: "flux-system/flux-system"},
+			check: func(t *testing.T, c Class) { want(t, c.Live && c.Proof != nil, "live, proven") }},
+		"semver-patch in shadow under Flux": {class: "deps-patch", policy: func(p *PolicySpec) { *p = adoptPolicy("semver-patch") },
+			bind: func(b *Binding) { *b = Binding{Name: "deps-patch", Mode: ModeShadow} }, merge: Merge{FluxSource: "flux-system/flux-system"},
+			check: func(t *testing.T, c Class) { want(t, c.Shadow && c.Proof == nil, "shadow needs none") }},
+		"semver-patch live without Flux": {class: "deps-patch", policy: func(p *PolicySpec) { *p = adoptPolicy("semver-patch") },
+			bind:  func(b *Binding) { *b = Binding{Name: "deps-patch", Mode: ModeLive} },
+			check: func(t *testing.T, c Class) { want(t, c.Live && c.Proof == nil, "no manifests to render") }},
+		"a proof nobody located": {class: "deps-patch", policy: func(p *PolicySpec) { *p = provenPolicy("semver-patch") },
+			bind:   func(b *Binding) { *b = Binding{Name: "deps-patch", Mode: ModeShadow} },
+			reason: ReasonMissingParameter, msg: "a proof needs its check and its workflow"},
+		"a proof located twice": {class: "deps-patch", policy: func(p *PolicySpec) { *p = provenPolicy("semver-patch"); p.Proof.Check = "x" },
+			bind:   func(b *Binding) { *b = provenBinding("deps-patch", ModeShadow) },
+			reason: ReasonParameterTwice, msg: "proofCheck is set by MergePolicy deps-patch and by the binding"},
+		"a proof's check without a proof": {class: "deps-patch", policy: func(p *PolicySpec) { *p = adoptPolicy("semver-patch") },
+			bind:   func(b *Binding) { *b = provenBinding("deps-patch", ModeShadow) },
+			reason: ReasonInvalid, msg: "proofCheck and proofWorkflow need a proof on MergePolicy deps-patch"},
 		// MR6, judged per binding (B9): an evaluated class without allowedFiles or a shape.
 		"live without allowedFiles and no policy-bot": {class: "x", policy: func(p *PolicySpec) { *p = PolicySpec{} }, bind: func(b *Binding) { *b = Binding{Name: "x", Mode: ModeLive} },
 			merge: Merge{PolicyBot: new(false)}, reason: ReasonUnbounded, msg: "class x: an evaluated policy needs allowedFiles or a diffShape"},
diff --git a/internal/factory/mergepolicy/bindings_watch_test.go b/internal/factory/mergepolicy/bindings_watch_test.go
--- a/internal/factory/mergepolicy/bindings_watch_test.go
+++ b/internal/factory/mergepolicy/bindings_watch_test.go
@@ -301,6 +301,32 @@ func TestAuthorityReadsANewConfigBeforeTheNextRead(t *testing.T) {
 }
 
+// A proof is a condition: adding one, or allowing less, tightens; everything else about it relaxes.
+func TestClassChangeReadsTheProof(t *testing.T) {
+	proof := func(check, workflow, allow string) config.Class {
+		return config.Class{Shadow: true, DiffShape: "semver-patch",
+			Proof: &config.Proof{Kind: config.ProofRendered, Check: check, Workflow: workflow, Allow: allow}}
+	}
+	none, versions := proof("p", "w", config.ProofAllowNone), proof("p", "w", config.ProofAllowVersions)
+	for name, c := range map[string]struct {
+		old, next config.Class
+		kind      string
+	}{
+		"added":            {config.Class{Shadow: true, DiffShape: "semver-patch"}, versions, KindTightening},
+		"allows less":      {versions, none, KindTightening},
+		"allows more":      {none, versions, KindRelaxation},
+		"removed":          {versions, config.Class{Shadow: true, DiffShape: "semver-patch"}, KindRelaxation},
+		"another check":    {versions, proof("q", "w", config.ProofAllowVersions), KindRelaxation},
+		"another workflow": {versions, proof("p", "x", config.ProofAllowVersions), KindRelaxation},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := ClassChange(c.old, c.next); got.Kind != c.kind {
+				t.Fatalf("%+v, want %s", got, c.kind)
+			}
+		})
+	}
+}
+
 // MR3: dropping or widening a binding's narrowing is a relaxation; adding one is a tightening.
 func TestClassChangeReadsTheNarrowing(t *testing.T) {
 	base := config.Class{Shadow: true, AllowedFiles: []string{`^.+\.md$`}}
 	narrowed := base
diff --git a/internal/app/maku_config_test.go b/internal/app/maku_config_test.go
--- a/internal/app/maku_config_test.go
+++ b/internal/app/maku_config_test.go
@@ -514,7 +514,7 @@ func TestMakuConfigValidateRefusedBindings(t *testing.T) {
 			}
 			for _, b := range objs[i].Spec["mergePolicies"].([]any) {
 				if m := b.(map[string]any); m["name"] == "deps-minor" {
-					m["mode"] = "live" // semver-minor is shadow only (M2)
+					m["mode"] = "live" // a live semver-minor needs a proof
 				}
 			}
 		}
@@ -525,7 +525,7 @@ func TestMakuConfigValidateRefusedBindings(t *testing.T) {
 	if err == nil || !strings.Contains(err.Error(), "1 binding refused") {
 		t.Fatalf("got %v\n%s", err, out.String())
 	}
-	if want := "binding: Repository/cloud-native-ref deps-minor: Invalid: class deps-minor: semver-minor is shadow only (M2)\n"; !strings.Contains(out.String(), want) {
+	if want := "binding: Repository/cloud-native-ref deps-minor: Invalid: class deps-minor: a live semver-minor policy needs a rendered proof: add proof, or set mode: shadow\n"; !strings.Contains(out.String(), want) {
 		t.Fatalf("missing %q in:\n%s", want, out.String())
 	}
 	if strings.Contains(out.String(), "ok: ") {
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/config ./internal/factory/mergepolicy`
Expected: a build failure, `p.Proof undefined (type PolicySpec has no field or method Proof)`.

- [ ] **Step 3: Add the field, its validation and the rule on live policies**

````diff
diff --git a/internal/factory/config/classes.go b/internal/factory/config/classes.go
--- a/internal/factory/config/classes.go
+++ b/internal/factory/config/classes.go
@@ -68,6 +68,9 @@ type MergeClass struct {
 	Monitor *Monitor `json:"monitor,omitempty"`
 	// Author is how the class's pull requests are authored: absent, the agents App through a task's runs; Adopt, another author's pull requests the factory adopts.
 	Author *Author `json:"author,omitempty"`
+	// Proof is the check that renders the repository's manifests before and after the change and
+	// reports what moved. Only beside diffShape semver-patch or semver-minor.
+	Proof *Proof `json:"proof,omitempty"`
 	// ReleaseAgeCheck names the commit status that holds the release age, posted by an adopted login: Renovate's renovate/stability-days.
 	// +kubebuilder:validation:MaxLength=1024
 	ReleaseAgeCheck string `json:"releaseAgeCheck,omitempty"`
@@ -109,6 +112,7 @@ func (m MergeClass) Class() Class {
 		Oracle:           cp.Oracle,
 		Monitor:          cp.Monitor,
 		Author:           cp.Author,
+		Proof:            cp.Proof,
 		ReleaseAgeCheck:  cp.ReleaseAgeCheck,
 		CompanionFiles:   cp.CompanionFiles,
 		RequiredLabel:    cp.RequiredLabel,
@@ -142,6 +146,7 @@ func (c Class) MergeClass() MergeClass {
 		Oracle:           cp.Oracle,
 		Monitor:          cp.Monitor,
 		Author:           cp.Author,
+		Proof:            cp.Proof,
 		ReleaseAgeCheck:  cp.ReleaseAgeCheck,
 		CompanionFiles:   cp.CompanionFiles,
 		RequiredLabel:    cp.RequiredLabel,
@@ -207,6 +212,9 @@ type Class struct {
 	Monitor *Monitor `json:"monitor,omitempty"`
 	// Author is how the class's pull requests are authored: absent, the agents App through a task's runs; Adopt, another author's pull requests the factory adopts.
 	Author *Author `json:"author,omitempty"`
+	// Proof is the check that renders the repository's manifests before and after the change and
+	// reports what moved. Only beside diffShape semver-patch or semver-minor.
+	Proof *Proof `json:"proof,omitempty"`
 	// ReleaseAgeCheck names the commit status that holds the release age, posted by an adopted login: Renovate's renovate/stability-days.
 	// +kubebuilder:validation:MaxLength=1024
 	ReleaseAgeCheck string `json:"releaseAgeCheck,omitempty"`
@@ -252,6 +260,36 @@ type Adopt struct {
 	Branches []string `json:"branches"`
 }
 
+// The rendered proof's vocabulary: its one kind, and what a class lets the render change.
+const (
+	ProofRendered      = "rendered"
+	ProofAllowNone     = "none"
+	ProofAllowVersions = "versions"
+)
+
+// Proof names the check that reports what a change does to the rendered manifests, the one
+// workflow file it may come from, and what may differ between the two renders.
+// +kubebuilder:object:generate=true
+type Proof struct {
+	// +kubebuilder:validation:Enum=rendered
+	Kind string `json:"kind"`
+	// Check is the job's name, as GitHub shows it on the pull request; a binding's proofCheck sets
+	// it when the policy does not.
+	// +kubebuilder:validation:MaxLength=1024
+	Check string `json:"check,omitempty"`
+	// Workflow is the file the check must come from, under .github/workflows/; a binding's
+	// proofWorkflow sets it when the policy does not.
+	// +kubebuilder:validation:Pattern=`^\.github/workflows/[A-Za-z0-9._-]+\.ya?ml$`
+	// +kubebuilder:validation:MaxLength=512
+	Workflow string `json:"workflow,omitempty"`
+	// Allow is what the two renders may differ by: nothing, or versions only (image tags of the
+	// same repository, version labels, the version of a chart that was rendered on both sides).
+	// +kubebuilder:validation:Enum=none;versions
+	Allow string `json:"allow"`
+}
+
+var proofWorkflowRE = regexp.MustCompile(`^\.github/workflows/[A-Za-z0-9._-]+\.ya?ml$`)
+
 // Adopted reports whether the class's pull requests are another author's, adopted (MC10).
 func (c Class) Adopted() bool { return c.Author != nil && c.Author.Adopt != nil }
 
@@ -483,11 +521,25 @@ func validateClass(name string, cl Class, bad func(string, ...any)) {
 		bad("class %s: added-entry needs holdoutChecks: the validator's check", name)
 	case entry && cl.RequiredLabel == "":
 		bad("class %s: added-entry needs requiredLabel", name)
-	case cl.DiffShape == "semver-minor" && cl.Live:
-		bad("class %s: semver-minor is shadow only (M2)", name)
+	case cl.DiffShape == "semver-minor" && cl.Live && cl.Proof == nil:
+		bad("class %s: a live semver-minor policy needs a rendered proof: add proof, or set mode: shadow", name)
 	case cl.ReleaseAgeCheck != "" && !cl.Adopted():
 		bad("class %s: releaseAgeCheck needs author.adopt", name)
 	}
+	if p := cl.Proof; p != nil {
+		switch {
+		case !semver:
+			bad("class %s: proof needs diffShape semver-patch or semver-minor", name)
+		case p.Kind != ProofRendered:
+			bad("class %s: proof.kind %q is not rendered", name, p.Kind)
+		case p.Check == "":
+			bad("class %s: proof.check names no check", name)
+		case !proofWorkflowRE.MatchString(p.Workflow):
+			bad("class %s: proof.workflow %q is not a file under .github/workflows/", name, p.Workflow)
+		case p.Allow != ProofAllowNone && p.Allow != ProofAllowVersions:
+			bad("class %s: proof.allow %q is none or versions", name, p.Allow)
+		}
+	}
 	switch {
 	case len(cl.CompanionFiles) > 0 && !entry:
 		bad("class %s: companionFiles needs diffShape added-entry", name)
diff --git a/internal/factory/config/binding.go b/internal/factory/config/binding.go
--- a/internal/factory/config/binding.go
+++ b/internal/factory/config/binding.go
@@ -72,6 +72,13 @@ type Binding struct {
 	// OracleWorkflow is the workflow on main whose runs report the policy's oracle findings.
 	// +kubebuilder:validation:MaxLength=1024
 	OracleWorkflow string `json:"oracleWorkflow,omitempty"`
+	// ProofCheck and ProofWorkflow are fill-once too: the job and the workflow file of the policy's
+	// rendered proof, which are the repository's. What the proof allows is the policy's alone.
+	// +kubebuilder:validation:MaxLength=1024
+	ProofCheck string `json:"proofCheck,omitempty"`
+	// +kubebuilder:validation:Pattern=`^\.github/workflows/[A-Za-z0-9._-]+\.ya?ml$`
+	// +kubebuilder:validation:MaxLength=512
+	ProofWorkflow string `json:"proofWorkflow,omitempty"`
 	// HoldoutChecks, ProtectedFiles and RequiresApproval are added to the policy's.
 	// +kubebuilder:validation:MaxItems=64
 	// +kubebuilder:validation:items:MaxLength=1024
@@ -144,6 +151,12 @@ func ValidatePolicy(name string, p PolicySpec, ctx PolicyContext) []string {
 	if p.Oracle != nil {
 		b.OracleWorkflow = "placeholder.yaml"
 	}
+	if p.Proof != nil && p.Proof.Check == "" {
+		b.ProofCheck = "placeholder"
+	}
+	if p.Proof != nil && p.Proof.Workflow == "" {
+		b.ProofWorkflow = ".github/workflows/placeholder.yaml"
+	}
 	if len(p.HoldoutChecks) == 0 {
 		b.HoldoutChecks = []string{"placeholder"}
 	}
@@ -208,6 +221,16 @@ func resolve(name string, p PolicySpec, b Binding, ctx PolicyContext, m Merge) (
 		{"allowedFiles", len(p.AllowedFiles) > 0, len(b.AllowedFiles) > 0 && len(p.AllowedFiles) == 0, func() { cl.AllowedFiles = slices.Clone(b.AllowedFiles) }},
 		{"companionFiles", len(p.CompanionFiles) > 0, len(b.CompanionFiles) > 0, func() { cl.CompanionFiles = slices.Clone(b.CompanionFiles) }},
 		{"requiredLabel", p.RequiredLabel != "", b.RequiredLabel != "", func() { cl.RequiredLabel = b.RequiredLabel }},
+		{"proofCheck", p.Proof != nil && p.Proof.Check != "", b.ProofCheck != "", func() {
+			if cl.Proof != nil {
+				cl.Proof.Check = b.ProofCheck
+			}
+		}},
+		{"proofWorkflow", p.Proof != nil && p.Proof.Workflow != "", b.ProofWorkflow != "", func() {
+			if cl.Proof != nil {
+				cl.Proof.Workflow = b.ProofWorkflow
+			}
+		}},
 		{"oracleWorkflow", false, b.OracleWorkflow != "", func() {
 			if cl.Oracle != nil {
 				cl.Oracle.Workflow = b.OracleWorkflow
@@ -225,6 +248,13 @@ func resolve(name string, p PolicySpec, b Binding, ctx PolicyContext, m Merge) (
 		return refuse(ReasonInvalid, "class %s: oracleWorkflow needs an oracle on MergePolicy %s", name, name)
 	}
 
+	if (b.ProofCheck != "" || b.ProofWorkflow != "") && p.Proof == nil {
+		return refuse(ReasonInvalid, "class %s: proofCheck and proofWorkflow need a proof on MergePolicy %s", name, name)
+	}
+	if cl.Proof != nil && (cl.Proof.Check == "" || cl.Proof.Workflow == "") {
+		return refuse(ReasonMissingParameter, "class %s: a proof needs its check and its workflow: set them on MergePolicy %s, or proofCheck and proofWorkflow on the binding", name, name)
+	}
+
 	// Additive: the policy's, then the binding's new entries, as written.
 	cl.HoldoutChecks = union(cl.HoldoutChecks, b.HoldoutChecks)
 	cl.ProtectedFiles = union(cl.ProtectedFiles, b.ProtectedFiles)
@@ -287,6 +317,14 @@ func finish(name string, cl Class, ctx PolicyContext, m Merge) (Class, string, [
 		mo.Flux.Source = m.FluxSource
 	}
 
+	// A repository Flux delivers deploys what a version bump renders to, which the bump's diff does
+	// not show: a live patch policy needs the proof there. A minor one needs it everywhere
+	// (validateClass).
+	if cl.Live && cl.DiffShape == "semver-patch" && cl.Proof == nil && m.FluxSource != "" {
+		return refuse(ReasonMissingParameter,
+			"class %s: Flux delivers this repository (merge.fluxSource), so a live semver-patch policy needs a rendered proof: add proof to MergePolicy %s, or set mode: shadow", name, name)
+	}
+
 	if over := ApplyGuardrails(&cl, ctx.Guardrails); over != "" {
 		return refuse(ReasonGuardrailMismatch, "class %s: %s", name, over)
 	}
diff --git a/internal/factory/mergepolicy/structural.go b/internal/factory/mergepolicy/structural.go
--- a/internal/factory/mergepolicy/structural.go
+++ b/internal/factory/mergepolicy/structural.go
@@ -140,6 +140,7 @@ func looser(n, o config.Class) []string {
 	add(capBounded(n.MaxPerDay, o.MaxPerDay), "maxPerDay raised or removed")
 	add(o.DiffShape == "" || n.DiffShape == o.DiffShape, "diffShape changed or removed")
 	add(superset(n.HoldoutChecks, o.HoldoutChecks), "holdoutChecks removed")
+	add(o.Proof == nil || proofBounded(n.Proof, o.Proof), "proof changed or removed")
 	add(o.ReleaseAgeCheck == "" || n.ReleaseAgeCheck == o.ReleaseAgeCheck, "releaseAgeCheck changed or removed")
 	add(o.RequiredLabel == "" || n.RequiredLabel == o.RequiredLabel, "requiredLabel changed or removed")
 	add(o.Oracle == nil || jsonOf(n.Oracle) == jsonOf(o.Oracle), "oracle changed or removed")
@@ -147,6 +148,12 @@ func looser(n, o config.Class) []string {
 	return why
 }
 
+// proofBounded: the same check of the same workflow, allowing no more than the old one.
+func proofBounded(n, o *config.Proof) bool {
+	return n != nil && n.Kind == o.Kind && n.Check == o.Check && n.Workflow == o.Workflow &&
+		(n.Allow == o.Allow || n.Allow == config.ProofAllowNone)
+}
+
 func modeRank(cl config.Class) int {
 	switch {
 	case cl.Live:
````

- [ ] **Step 4: Regenerate**

Run: `task crd:gen`
Expected: the deepcopy file, two CRDs, their chart copies and two JSON schemas change. Without the new deepcopy, two bindings share one `Proof`, and `TestAPolicyMayLeaveItsProofToBeLocated` fails with `ParameterTwice`.

- [ ] **Step 5: Run the tests and see them pass**

Run: `go test ./internal/factory/config ./internal/factory/mergepolicy ./internal/app -run 'Resolve|Class|Proof|Refused|Binding|Load'`
Expected: `ok` three times.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config internal/factory/mergepolicy internal/app config/crd charts schemas website/static/schemas
git commit -m "feat(factory): a merge policy can require a rendered proof"
```

---

### Task 2: Judge a proof

**Files:**
- Create: `internal/factory/renderproof/renderproof.go`
- Test: `internal/factory/renderproof/renderproof_test.go`

**Interfaces:**
- Consumes: `config.ProofAllowNone`, `config.ProofAllowVersions`
- Produces:
  - `Change{Object, Op, Field, From, To string}`, `Report{Version int; Head, Base string; Truncated bool; Changes []Change; Unseen []string}`
  - `Parse(raw []byte, head string) (Report, error)`, `Judge(r Report, allow string) Verdict`
  - `Verdict{Allow, Reason string; Objects int; Refused []string}` and `Verdict.Detail() string`
  - `ReasonFields = "proof_fields"`, `ReasonUnseen = "proof_unseen"`
  - `Permission(object string) bool`, `Kind(object string) string`, `Inert(s string) string`, which the [update report](2026-12-23-update-report-plan.md) also uses

- [ ] **Step 1: Write the failing test**

`internal/factory/renderproof/renderproof_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package renderproof

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

const (
	head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	base = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func raw(t *testing.T, r Report) []byte {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseRefusesWhatItCannotTrust(t *testing.T) {
	ok := Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/ConfigMap/a/b", Op: OpAdded}}}
	if _, err := Parse(raw(t, ok), head); err != nil {
		t.Fatalf("a good report: %v", err)
	}
	many := ok
	many.Changes = make([]Change, MaxChanges+1)
	for i := range many.Changes {
		many.Changes[i] = Change{Object: "v1/ConfigMap/a/b", Op: OpAdded}
	}
	for name, c := range map[string]struct {
		raw  []byte
		want string
	}{
		"another version":     {raw(t, Report{Version: 2, Head: head, Base: base}), "version 2"},
		"another commit":      {raw(t, Report{Version: 1, Head: base, Base: base}), "another commit"},
		"no commit":           {raw(t, Report{Version: 1, Head: "x", Base: base}), "40 hex"},
		"a truncated report":  {raw(t, Report{Version: 1, Head: head, Base: base, Truncated: true}), "truncated"},
		"too many changes":    {raw(t, many), "too many"},
		"an unknown field":    {[]byte(`{"version":1,"allowed":true}`), "unknown field"},
		"two values":          {append(raw(t, ok), []byte(` {}`)...), "more than one"},
		"too large":           {[]byte(strings.Repeat(" ", MaxBytes+1)), "at most"},
		"an unknown op":       {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: "moved"}}}), "no change"},
		"a change of nothing": {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "v1/A/b/c", Op: OpChanged}}}), "no change"},
		"no object":           {raw(t, Report{Version: 1, Head: head, Base: base, Changes: []Change{{Object: "x", Op: OpAdded}}}), "names no object"},
		"a long name":         {raw(t, Report{Version: 1, Head: head, Base: base, Unseen: []string{strings.Repeat("x", maxText+1)}}), "out of bounds"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(c.raw, head); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestJudge(t *testing.T) {
	const (
		deploy  = "apps/v1/Deployment/cnpg-system/cnpg"
		role    = "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg"
		release = "helm.toolkit.fluxcd.io/v2/HelmRelease/cnpg-system/cnpg"
		oci     = "source.toolkit.fluxcd.io/v1/OCIRepository/flux-system/cnpg"
	)
	img := "spec.template.spec.containers[].image"
	for name, c := range map[string]struct {
		allow   string
		changes []Change
		unseen  []string
		want    string
	}{
		"an update the render does not show": {allow: "versions", want: ReasonUnseen},
		"nothing changed":                    {allow: "none"},
		"nothing may change":                 {allow: "none", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2"}}, want: ReasonFields},
		"an image tag":                       {allow: "versions", changes: []Change{{deploy, OpChanged, img, "ghcr.io/a/b:1.30.1", "ghcr.io/a/b:1.30.2"}}},
		"an image digest":                    {allow: "versions", changes: []Change{{deploy, OpChanged, img, "a/b:1@sha256:0", "a/b:2@sha256:1"}}},
		"a registry with a port":             {allow: "versions", changes: []Change{{deploy, OpChanged, img, "r.io:5000/b:1", "r.io:5000/b:2"}}},
		"an image moved to another registry": {allow: "versions", changes: []Change{{deploy, OpChanged, img, "ghcr.io/a/b:1", "evil.io/a/b:2"}}, want: ReasonFields},
		"an image that loses its tag":        {allow: "versions", changes: []Change{{deploy, OpChanged, img, "r.io:5000/b:1", "r.io:5000/b"}}, want: ReasonFields},
		"a field that ends in image's name":  {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.myimage", "a:1", "a:2"}}, want: ReasonFields},
		"a version label":                    {allow: "versions", changes: []Change{{role, OpChanged, "metadata.labels[app.kubernetes.io/version]", "1", "2"}}},
		"a pod template's chart label":       {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.template.metadata.labels[helm.sh/chart]", "a-1", "a-2"}}},
		"another label":                      {allow: "versions", changes: []Change{{role, OpChanged, "metadata.labels[team]", "1", "2"}}, want: ReasonFields},
		"a version label in a selector":      {allow: "versions", changes: []Change{{deploy, OpChanged, "spec.selector.matchLabels[version]", "1", "2"}}, want: ReasonFields},
		"a permission":                       {allow: "versions", changes: []Change{{Object: role, Op: OpChanged, Field: "rules[].verbs[]"}}, want: ReasonFields},
		"an object added":                    {allow: "versions", changes: []Change{{Object: role, Op: OpAdded}}, want: ReasonFields},
		"an object removed":                  {allow: "versions", changes: []Change{{Object: role, Op: OpRemoved}}, want: ReasonFields},
		"a chart's version":                  {allow: "versions", changes: []Change{{release, OpChanged, "spec.chart.spec.version", "1", "2"}}},
		"a chart version nobody rendered":    {allow: "versions", changes: []Change{{release, OpChanged, "spec.chart.spec.version", "1", "2"}}, unseen: []string{release}, want: ReasonUnseen},
		"an OCI chart's tag":                 {allow: "versions", changes: []Change{{oci, OpChanged, "spec.ref.tag", "1", "2"}}},
		"a value the script withheld":        {allow: "versions", changes: []Change{{Object: deploy, Op: OpChanged, Field: img}}, want: ReasonFields},
		"an unseen source, whatever else":    {allow: "versions", unseen: []string{"source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"}, want: ReasonUnseen},
		"an unknown word allows nothing":     {allow: "all", changes: []Change{{deploy, OpChanged, img, "a/b:1", "a/b:2"}}, want: ReasonFields},
	} {
		t.Run(name, func(t *testing.T) {
			got := Judge(Report{Changes: c.changes, Unseen: c.unseen}, c.allow)
			if got.Reason != c.want {
				t.Fatalf("Judge = %+v, want %q", got, c.want)
			}
		})
	}
}

func TestDetailNamesObjectsAndStaysInert(t *testing.T) {
	r := Report{Changes: []Change{
		{Object: "apps/v1/Deployment/infrastructure/cloudnative-pg", Op: OpChanged, Field: "spec.template.spec.containers[].env[].value"},
		{Object: "apps/v1/Deployment/infrastructure/cloudnative-pg", Op: OpChanged, Field: "spec.replicas"},
		{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg", Op: OpChanged, Field: "rules[].verbs[]"},
	}}
	if got, want := Judge(r, config.ProofAllowVersions).Detail(),
		"the rendered manifests change more than versions: `ClusterRole cloudnative-pg` (`rules[].verbs[]`), "+
			"`Deployment cloudnative-pg` (`spec.template.spec.containers[].env[].value` and 1 more)"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	var many Report
	for i := range 9 {
		many.Changes = append(many.Changes, Change{Object: fmt.Sprintf("v1/Service/a/s%d", i), Op: OpAdded})
	}
	if got := Judge(many, config.ProofAllowVersions).Detail(); !strings.HasSuffix(got, "`Service s4` (added) and 4 more") {
		t.Errorf("Detail = %q", got)
	}
	evil := Report{Unseen: []string{"v1/GitRepository/a/x`\n\n@everyone\u202e"}}
	if got, want := Judge(evil, config.ProofAllowVersions).Detail(), "the render cannot see behind `GitRepository x@everyone`"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	if got, want := Judge(Report{}, config.ProofAllowVersions).Detail(), "the rendered manifests show nothing of this update"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
	held := Report{Changes: []Change{{"apps/v1/Deployment/a/b", OpChanged, "spec.template.spec.containers[].image", "a:1", "a:2"}}}
	if got, want := Judge(held, config.ProofAllowVersions).Detail(), "rendered manifests: 1 object changed, versions only"; got != want {
		t.Errorf("Detail = %q, want %q", got, want)
	}
}
````

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/factory/renderproof`
Expected: a build failure, `undefined: Report`.

- [ ] **Step 3: Write the package**

`internal/factory/renderproof/renderproof.go`:

````go
// SPDX-License-Identifier: Apache-2.0

// Package renderproof reads the report of a rendered proof (proof.json, version 1) and judges it:
// what a change does to the rendered manifests, and whether that is more than a class allows.
// Pure and Kubernetes-free. The report's text comes from charts somebody else wrote: it is
// untrusted, so Parse bounds it and Inert is the only form a surface may print.
package renderproof

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/config"
)

// The report's bounds: past one of them it is refused, never read in part.
const (
	MaxBytes   = 1 << 20
	MaxChanges = 2000
	maxUnseen  = 200
	maxText    = 1024
)

// The operations a change reports.
const (
	OpAdded   = "added"
	OpRemoved = "removed"
	OpChanged = "changed"
)

// The reasons a proof refuses with; "" is a proof that holds.
const (
	ReasonFields = "proof_fields"
	ReasonUnseen = "proof_unseen"
)

// Change is one object added or removed, or one field of an object that differs. Object is
// <apiVersion>/<Kind>/<namespace or ->/<name>. From and To are set only for the fields Judge can
// allow, which of a Secret are its version labels: no other value is ever in the report.
type Change struct {
	Object string `json:"object"`
	Op     string `json:"op"`
	Field  string `json:"field,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// Report is proof.json. Unseen are the sources whose version moved and whose content the render
// does not show; a chart whose version moves in Changes and is not there was rendered on both sides.
type Report struct {
	Version   int      `json:"version"`
	Head      string   `json:"head"`
	Base      string   `json:"base"`
	Truncated bool     `json:"truncated"`
	Changes   []Change `json:"changes"`
	Unseen    []string `json:"unseen"`
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Parse reads a report made for head. Anything it does not know, or that is out of bounds,
// truncated or about another commit, is an error: an unread proof is no proof.
func Parse(raw []byte, head string) (Report, error) {
	var r Report
	if len(raw) > MaxBytes {
		return Report{}, fmt.Errorf("renderproof: %d bytes, at most %d", len(raw), MaxBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return Report{}, fmt.Errorf("renderproof: decode: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Report{}, errors.New("renderproof: more than one JSON value")
	}
	switch {
	case r.Version != 1:
		return Report{}, fmt.Errorf("renderproof: version %d is not 1", r.Version)
	case !shaRE.MatchString(r.Head) || !shaRE.MatchString(r.Base):
		return Report{}, errors.New("renderproof: head and base are 40 hex digits")
	case r.Head != head:
		return Report{}, errors.New("renderproof: the report is about another commit")
	case r.Truncated:
		return Report{}, errors.New("renderproof: the report is truncated")
	case len(r.Changes) > MaxChanges || len(r.Unseen) > maxUnseen:
		return Report{}, errors.New("renderproof: too many entries")
	}
	for i, c := range r.Changes {
		switch {
		case !text(c.Object) || !text(c.Field) || !text(c.From) || !text(c.To):
			return Report{}, fmt.Errorf("renderproof: changes[%d] is over %d bytes or not UTF-8", i, maxText)
		case strings.Count(c.Object, "/") < 3:
			return Report{}, fmt.Errorf("renderproof: changes[%d] names no object", i)
		case c.Op == OpChanged && c.Field == "", c.Op != OpChanged && c.Op != OpAdded && c.Op != OpRemoved:
			return Report{}, fmt.Errorf("renderproof: changes[%d] is no change", i)
		}
	}
	for _, s := range r.Unseen {
		if s == "" || !text(s) {
			return Report{}, errors.New("renderproof: a source is empty or out of bounds")
		}
	}
	return r, nil
}

func text(s string) bool { return len(s) <= maxText && utf8.ValidString(s) }

// Verdict is Judge's answer: Reason is "" when the report holds. Objects is how many objects the
// report touches, Refused the ones that refuse, each once, as Inert text; Allow is what they were
// held to.
type Verdict struct {
	Allow   string
	Reason  string
	Objects int
	Refused []string
}

// Judge holds r to allow (config.ProofAllowNone or ProofAllowVersions). An unknown allow lets
// nothing through. An unseen source refuses before any field does: what is behind it is unknown.
// Under versions, a report with no change refuses too: the pull request moved a version, so the
// render did not cover the file that holds it.
func Judge(r Report, allow string) Verdict {
	v := Verdict{Allow: allow}
	var refused []string // the objects that refuse, permissions first
	fields := map[string][]string{}
	objects := map[string]bool{}
	for _, c := range r.Changes {
		objects[c.Object] = true
		if allow == config.ProofAllowVersions && versionOnly(c) {
			continue
		}
		if len(fields[c.Object]) == 0 {
			refused = append(refused, c.Object)
		}
		what := c.Op
		if c.Op == OpChanged {
			what = "`" + Inert(c.Field) + "`"
		}
		fields[c.Object] = append(fields[c.Object], what)
	}
	v.Objects = len(objects)
	if len(r.Unseen) > 0 || allow == config.ProofAllowVersions && len(r.Changes) == 0 {
		v.Reason = ReasonUnseen
		for _, s := range r.Unseen {
			v.Refused = append(v.Refused, "`"+Inert(short(s))+"`")
		}
		return v
	}
	if len(refused) == 0 {
		return v
	}
	v.Reason = ReasonFields
	slices.SortStableFunc(refused, func(a, b string) int { return rank(a) - rank(b) })
	for _, o := range refused {
		what := fields[o][0]
		if n := len(fields[o]) - 1; n > 0 {
			what += fmt.Sprintf(" and %d more", n)
		}
		v.Refused = append(v.Refused, "`"+Inert(short(o))+"` ("+what+")")
	}
	return v
}

// Permission reports whether an object grants permissions: a role or a binding of one.
func Permission(object string) bool {
	return slices.Contains([]string{"Role", "ClusterRole", "RoleBinding", "ClusterRoleBinding"}, Kind(object))
}

// rank puts the permissions first: a sentence names five objects, and a chart moves many.
func rank(object string) int {
	if Permission(object) {
		return 0
	}
	return 1
}

// versionLabels are the labels whose value names a version.
var versionLabels = []string{"app.kubernetes.io/version", "helm.sh/chart", "chart", "version"}

// labelRE is a label under metadata.labels of the object or of a pod template, as the report
// writes it: the key in brackets, since a key holds dots. A selector's labels never match.
var labelRE = regexp.MustCompile(`^(?:|spec\.template\.|spec\.jobTemplate\.|spec\.jobTemplate\.spec\.template\.)metadata\.labels\[([^\]]+)\]$`)

// versionOnly reports whether c moves a version and nothing else.
func versionOnly(c Change) bool {
	if c.Op != OpChanged || c.From == "" || c.To == "" {
		return false
	}
	if m := labelRE.FindStringSubmatch(c.Field); m != nil {
		return slices.Contains(versionLabels, m[1])
	}
	kind := Kind(c.Object)
	switch {
	case kind == "HelmRelease" && c.Field == "spec.chart.spec.version",
		kind == "OCIRepository" && (c.Field == "spec.ref.tag" || c.Field == "spec.ref.digest"):
		return true // rendered on both sides, or Unseen would have refused
	case c.Field == "image" || strings.HasSuffix(c.Field, ".image"):
		from, okF := repository(c.From)
		to, okT := repository(c.To)
		return okF && okT && from == to
	}
	return false
}

// repository is an image reference without its tag and digest; ok is false for a reference with
// neither, which names no version.
func repository(ref string) (string, bool) {
	name, _, digest := strings.Cut(ref, "@")
	tag := false
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name, tag = name[:i], true
	}
	return name, name != "" && (tag || digest)
}

// objectParts splits <apiVersion>/<Kind>/<namespace>/<name>; an apiVersion holds at most one "/".
func objectParts(s string) (kind, name string) {
	p := strings.Split(s, "/")
	if len(p) < 4 {
		return "", s
	}
	return p[len(p)-3], p[len(p)-1]
}

// Kind is an object's kind, "" for a name it does not know.
func Kind(object string) string { k, _ := objectParts(object); return k }

func short(object string) string {
	k, n := objectParts(object)
	return strings.TrimSpace(k + " " + n)
}

// maxInert bounds one name on a surface.
const maxInert = 120

// Inert is s as a surface may print it inside backticks: no backtick, control, format or line
// character, at most 120 runes.
func Inert(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '`' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxInert {
		return string(r[:maxInert-1]) + "…"
	}
	return s
}

// maxNamed is how many refused objects Detail names.
const maxNamed = 5

// Detail is v in one readable clause, for a decision's details: what held, or what refused.
func (v Verdict) Detail() string {
	switch {
	case v.Reason == ReasonUnseen && len(v.Refused) == 0:
		return "the rendered manifests show nothing of this update"
	case v.Reason == ReasonUnseen:
		return "the render cannot see behind " + named(v.Refused)
	case v.Reason == ReasonFields && v.Allow == config.ProofAllowVersions:
		return "the rendered manifests change more than versions: " + named(v.Refused)
	case v.Reason == ReasonFields:
		return "the rendered manifests are not identical: " + named(v.Refused)
	case v.Objects == 0:
		return "rendered manifests: nothing changed"
	case v.Objects == 1:
		return "rendered manifests: 1 object changed, versions only"
	}
	return fmt.Sprintf("rendered manifests: %d objects changed, versions only", v.Objects)
}

func named(list []string) string {
	if n := len(list) - maxNamed; n > 0 {
		return strings.Join(list[:maxNamed], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(list, ", ")
}
````

- [ ] **Step 4: Run it and see it pass**

Run: `go test ./internal/factory/renderproof`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/renderproof
git commit -m "feat(factory): judge what a dependency update changes once rendered"
```

---

### Task 3: From a check run to its workflow and artifact

**Files:**
- Modify: `internal/factory/forge/forge.go`, `internal/factory/forge/actions.go`, `internal/factory/forge/absent.go`, `internal/factory/forge/forgetest/fake.go`
- Test: `internal/factory/forge/actions_test.go`

**Interfaces:**
- Produces:
  - `WorkflowRun.Path string`, the workflow file of a run
  - `Merger.JobRun(ctx context.Context, jobID int64) (WorkflowRun, error)`
  - `forge.ErrArtifact`, wrapped by every artifact or job that is missing, expired, too large or not a zip: a proof nobody can read, not an outage
  - `(*forgetest.Fake).SetJobRuns(map[int64]forge.WorkflowRun)`

- [ ] **Step 1: Write the failing test**

````diff
diff --git a/internal/factory/forge/actions_test.go b/internal/factory/forge/actions_test.go
--- a/internal/factory/forge/actions_test.go
+++ b/internal/factory/forge/actions_test.go
@@ -5,6 +5,7 @@ package forge
 import (
 	"archive/zip"
 	"bytes"
+	"errors"
 	"io"
 	"net/http"
 	"strings"
@@ -97,6 +98,28 @@ func TestRunArtifactReadsTheFileFromStorage(t *testing.T) {
 	}
 }
 
+// A check run's ID is its job's: the job names the run, and the run the workflow file behind it.
+func TestJobRunNamesTheWorkflowFile(t *testing.T) {
+	r := actionsRig(t)
+	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
+	mux.HandleFunc("GET /repos/Smana/demo/actions/jobs/9", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
+		_, _ = io.WriteString(w, `{"id":9,"run_id":7,"name":"Rendered manifest proof"}`)
+	}))
+	mux.HandleFunc("GET /repos/Smana/demo/actions/runs/7", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
+		_, _ = io.WriteString(w, `{"id":7,"event":"pull_request","path":".github/workflows/rendered-proof.yaml","conclusion":"success"}`)
+	}))
+	run, err := r.g.JobRun(t.Context(), 9)
+	if err != nil || run.ID != 7 || run.Path != ".github/workflows/rendered-proof.yaml" || run.Event != "pull_request" {
+		t.Fatalf("%+v %v", run, err)
+	}
+	if _, err := r.g.JobRun(t.Context(), 10); !errors.Is(err, ErrArtifact) {
+		t.Fatalf("a job GitHub no longer has: %v", err)
+	}
+	if _, err := r.g.RunArtifact(t.Context(), 7, "maku-proof", "proof.json"); !errors.Is(err, ErrArtifact) {
+		t.Fatalf("a run without the artifact: %v", err)
+	}
+}
+
 // storageRig is actionsRig with run 7's storage answering as serve says.
 func storageRig(t *testing.T, serve http.HandlerFunc) *rig {
 	t.Helper()
````

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/factory/forge -run JobRun`
Expected: a build failure, `r.g.JobRun undefined`.

- [ ] **Step 3: Write the read**

````diff
diff --git a/internal/factory/forge/forge.go b/internal/factory/forge/forge.go
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -434,6 +434,7 @@ type WorkflowRun struct {
 	Actor      string // the login that triggered it
 	Conclusion string // success | failure | cancelled | …
 	Created    time.Time
+	Path       string // the workflow's file, .github/workflows/x.yaml; JobRun alone reads it
 }
 
 // Revert is the pull request RevertPR opened.
@@ -651,6 +652,9 @@ type Merger interface {
 	// the detector's runs on main, their findings, and a finding's file there.
 	WorkflowRuns(ctx context.Context, workflow string) ([]WorkflowRun, error)
 	RunArtifact(ctx context.Context, runID int64, name, file string) ([]byte, error)
+	// JobRun is the workflow run an Actions job belongs to, its file included: a check run's ID is
+	// its job's (Check.ID), and its name alone says nothing about which workflow reported it.
+	JobRun(ctx context.Context, jobID int64) (WorkflowRun, error)
 	FileAt(ctx context.Context, path, ref string) (string, error)
 	// MergedSince, PullFiles and BlameAtParent are the monitor's follow-up reads: the pull
 	// requests merged since a time, one pull request's patches, and who last changed a file's
diff --git a/internal/factory/forge/actions.go b/internal/factory/forge/actions.go
--- a/internal/factory/forge/actions.go
+++ b/internal/factory/forge/actions.go
@@ -20,6 +20,11 @@ import (
 	"github.com/Smana/maku/internal/httpx"
 )
 
+// ErrArtifact is an artifact that no retry will read: its job or run is gone, the run holds none
+// of the name (or it expired), it is over maxArtifactBytes, it is not a zip, or it holds no such
+// file.
+var ErrArtifact = errors.New("forge: no readable artifact")
+
 // maxArtifactBytes bounds an artifact's zip and the file read out of it.
 const maxArtifactBytes = 4 << 20
 
@@ -42,10 +47,33 @@ func (g *GitHub) WorkflowRuns(ctx context.Context, workflow string) ([]WorkflowR
 	return out, nil
 }
 
+// JobRun implements the Merger's JobRun: the job names its run, and the run names its workflow
+// file and the event that started it.
+func (g *GitHub) JobRun(ctx context.Context, jobID int64) (WorkflowRun, error) {
+	job, resp, err := g.rest.Actions.GetWorkflowJobByID(ctx, g.owner, g.name, jobID)
+	if resp != nil && resp.StatusCode == http.StatusNotFound {
+		return WorkflowRun{}, fmt.Errorf("%w: job %d is gone", ErrArtifact, jobID)
+	}
+	g.mark(err)
+	if err != nil {
+		return WorkflowRun{}, wrap("read an Actions job", err)
+	}
+	r, resp, err := g.rest.Actions.GetWorkflowRunByID(ctx, g.owner, g.name, job.GetRunID())
+	if resp != nil && resp.StatusCode == http.StatusNotFound {
+		return WorkflowRun{}, fmt.Errorf("%w: run %d is gone", ErrArtifact, job.GetRunID())
+	}
+	g.mark(err)
+	if err != nil {
+		return WorkflowRun{}, wrap("read a workflow run", err)
+	}
+	return WorkflowRun{ID: r.GetID(), RunAttempt: r.GetRunAttempt(), Event: r.GetEvent(), Branch: r.GetHeadBranch(),
+		Actor: r.GetTriggeringActor().GetLogin(), Conclusion: r.GetConclusion(), Created: r.GetCreatedAt().Time, Path: r.GetPath()}, nil
+}
+
 // RunArtifact is file inside run runID's unexpired artifact name. GitHub's API answers the
 // download with a redirect to its storage (productionresultssa*.blob.core.windows.net); the zip is
 // fetched there through the plain egress client, without the installation token, and read whole
-// within maxArtifactBytes.
+// within maxArtifactBytes. ErrArtifact is an answer no retry changes.
 func (g *GitHub) RunArtifact(ctx context.Context, runID int64, name, file string) ([]byte, error) {
 	list, _, err := g.rest.Actions.ListWorkflowRunArtifacts(ctx, g.owner, g.name, runID, &github.ListOptions{PerPage: 100})
 	g.mark(err)
@@ -60,7 +88,7 @@ func (g *GitHub) RunArtifact(ctx context.Context, runID int64, name, file string
 		}
 	}
 	if i < 0 {
-		return nil, fmt.Errorf("forge: run %d has no artifact %q", runID, name)
+		return nil, fmt.Errorf("%w: run %d holds no %q", ErrArtifact, runID, name)
 	}
 	u, _, err := g.rest.Actions.DownloadArtifact(ctx, g.owner, g.name, list.Artifacts[i].GetID(), 0)
 	g.mark(err)
@@ -80,23 +108,30 @@ func (g *GitHub) RunArtifact(ctx context.Context, runID int64, name, file string
 		return nil, fmt.Errorf("forge: fetch artifact %q: %s", name, resp.Status)
 	}
 	zipped, err := httpx.ReadBody(resp.Body, maxArtifactBytes)
+	if errors.Is(err, httpx.ErrBodyTooLarge) {
+		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
+	}
 	if err != nil {
 		return nil, fmt.Errorf("forge: fetch artifact %q: %w", name, err)
 	}
 	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
 	if err != nil {
-		return nil, fmt.Errorf("forge: artifact %q is not a zip: %w", name, err)
+		return nil, fmt.Errorf("%w: %q is not a zip: %w", ErrArtifact, name, err)
 	}
 	i = slices.IndexFunc(zr.File, func(f *zip.File) bool { return f.Name == file })
 	if i < 0 {
-		return nil, fmt.Errorf("forge: artifact %q holds no %s", name, file)
+		return nil, fmt.Errorf("%w: %q holds no %s", ErrArtifact, name, file)
 	}
 	rc, err := zr.File[i].Open()
 	if err != nil {
-		return nil, fmt.Errorf("forge: artifact %q: %w", name, err)
+		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
 	}
 	defer func() { _ = rc.Close() }()
-	return httpx.ReadBody(rc, maxArtifactBytes)
+	b, err := httpx.ReadBody(rc, maxArtifactBytes)
+	if err != nil { // the zip is in memory: nothing here is worth a retry
+		return nil, fmt.Errorf("%w: %q: %w", ErrArtifact, name, err)
+	}
+	return b, nil
 }
 
 // maxJobLog bounds what FailedJobLog returns, the log's tail; maxJobLogStream bounds what it reads
diff --git a/internal/factory/forge/absent.go b/internal/factory/forge/absent.go
--- a/internal/factory/forge/absent.go
+++ b/internal/factory/forge/absent.go
@@ -50,6 +50,11 @@ func (Absent) RunArtifact(context.Context, int64, string, string) ([]byte, error
 	return nil, ErrNoMerger
 }
 
+// JobRun implements the Merger's JobRun and fails closed.
+func (Absent) JobRun(context.Context, int64) (WorkflowRun, error) {
+	return WorkflowRun{}, ErrNoMerger
+}
+
 // FileAt implements the Merger's FileAt and fails closed.
 func (Absent) FileAt(context.Context, string, string) (string, error) { return "", ErrNoMerger }
 
diff --git a/internal/factory/forge/forgetest/fake.go b/internal/factory/forge/forgetest/fake.go
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -67,6 +67,7 @@ type Fake struct {
 	fileStats       []forge.FileStat
 	runs            []forge.WorkflowRun
 	artifacts       map[int64][]byte
+	jobRuns         map[int64]forge.WorkflowRun
 	mainFiles       map[string]string
 	diffErr         error
 	open            []forge.PRSummary
@@ -1069,11 +1070,29 @@ func (f *Fake) RunArtifact(_ context.Context, id int64, name, _ string) ([]byte,
 	defer f.mu.Unlock()
 	b, ok := f.artifacts[id]
 	if !ok {
-		return nil, fmt.Errorf("forgetest: run %d has no artifact %q", id, name)
+		return nil, fmt.Errorf("forgetest: run %d has no artifact %q: %w", id, name, forge.ErrArtifact)
 	}
 	return b, nil
 }
 
+// SetJobRuns sets the workflow run JobRun returns for each Actions job id.
+func (f *Fake) SetJobRuns(runs map[int64]forge.WorkflowRun) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.jobRuns = maps.Clone(runs)
+}
+
+// JobRun implements the Merger's JobRun.
+func (f *Fake) JobRun(_ context.Context, id int64) (forge.WorkflowRun, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	r, ok := f.jobRuns[id]
+	if !ok {
+		return forge.WorkflowRun{}, fmt.Errorf("forgetest: no job %d", id)
+	}
+	return r, nil
+}
+
 // FileAt implements the Merger's FileAt.
 func (f *Fake) FileAt(_ context.Context, path, _ string) (string, error) {
 	f.mu.Lock()
````

- [ ] **Step 4: Run the package and see it pass**

Run: `go test ./internal/factory/forge/...`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): read the workflow file and artifact behind a check run"
```

---

### Task 4: The gate reads the proof

**Files:**
- Create: `internal/factory/reconciler/proof.go`
- Modify: `internal/factory/reconciler/{gate,arm,merge,backtest}.go`, `internal/factory/decision/decision.go`, `internal/factory/narrate/decision.go`
- Test: `internal/factory/reconciler/{proof,gate,backtest,adopt_final}_test.go`, `internal/factory/decision/decision_test.go`

**Interfaces:**
- Consumes: Tasks 1, 2 and 3
- Produces:
  - `ProofRead{Check, Path, Event string; Report *renderproof.Report; Recorded string}` as `ArmInputs.Proof`, which Task 8 sets
  - reasons `proof_pending`, `proof_red`, `proof_unreadable`, beside the two of `renderproof`
  - `decision.Rows.Proof` (the record's `proof=`) and `Rows.ProofDetail` (the comment's words)

The one line added to `gate_test.go` is a new row for the new condition. **No existing row or gate test changes** (acceptance 5).

- [ ] **Step 1: Write the failing tests**

`internal/factory/reconciler/proof_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

const (
	proofName = "Rendered manifest proof"
	proofPath = ".github/workflows/rendered-proof.yaml"
	proofJob  = 4242
	proofRun  = 77
)

// report is a proof.json for adoptHead holding changes and unseen, each a JSON array's text.
func report(changes, unseen string) string {
	return fmt.Sprintf(`{"version":1,"head":%q,"base":%q,"truncated":false,"changes":[%s],"unseen":[%s]}`,
		adoptHead, adoptBase, changes, unseen)
}

const (
	imageMoved = `{"object":"apps/v1/Deployment/cnpg-system/cnpg","op":"changed","field":"spec.template.spec.containers[].image","from":"ghcr.io/a/b:1.30.1","to":"ghcr.io/a/b:1.30.2"}`
	verbAdded  = `{"object":"rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg","op":"changed","field":"rules[].verbs[]"}`
	gitSource  = `"source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"`
)

// proofRig is adoptRig on a live class that needs a rendered proof, its check green, run by the
// declared workflow, reporting an image tag that moved.
func proofRig(t *testing.T) *rig {
	t.Helper()
	g := adoptRig(t)
	cl := depsPatchClass()
	cl.Shadow, cl.Live = false, true
	cl.Proof = &config.Proof{Kind: config.ProofRendered, Check: proofName, Workflow: proofPath, Allow: config.ProofAllowVersions}
	g.r.Cfg.Current().Repositories[0].Classes["deps-patch"] = cl
	g.setProofCheck("SUCCESS")
	g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "pull_request"}})
	g.f.SetRuns(nil, map[int64][]byte{proofRun: []byte(report(imageMoved, ""))})
	return g
}

func (g *rig) setProofCheck(state string) {
	c := green("SUCCESS")
	c.Statuses = append(c.Statuses, forge.Status{Context: ageCheck, State: "SUCCESS", Creator: bot})
	if state != "" {
		c.Runs = append(c.Runs, forge.Check{ID: proofJob, Name: proofName, State: state, Conclusion: state, App: forge.ActionsApp})
	}
	g.f.SetChecks(30, c)
}

func (g *rig) setReport(s string) { g.f.SetRuns(nil, map[int64][]byte{proofRun: []byte(s)}) }

func TestTheRenderedProofDecides(t *testing.T) {
	for name, c := range map[string]struct {
		edit   func(g *rig)
		reason string // "" merges
		says   string
	}{
		"versions only":           {func(*rig) {}, "", "rendered manifests: 1 object changed, versions only"},
		"a permission":            {func(g *rig) { g.setReport(report(imageMoved+","+verbAdded, "")) }, "proof_fields", "`ClusterRole cloudnative-pg` (`rules[].verbs[]`)"},
		"a source it cannot see":  {func(g *rig) { g.setReport(report("", gitSource)) }, "proof_unseen", "the render cannot see behind `GitRepository gateway-api`"},
		"the check failed":        {func(g *rig) { g.setProofCheck("FAILURE") }, "proof_red", ""},
		"the check was skipped":   {func(g *rig) { g.setProofCheck("SKIPPED") }, "proof_red", ""},
		"the artifact is missing": {func(g *rig) { g.f.SetRuns(nil, nil) }, "proof_unreadable", ""},
		"the report is not JSON":  {func(g *rig) { g.setReport("versions only") }, "proof_unreadable", ""},
		"another commit's report": {func(g *rig) { g.setReport(strings.Replace(report(imageMoved, ""), adoptHead, adoptBase, 1)) }, "proof_unreadable", ""},
		"a truncated report": {func(g *rig) {
			g.setReport(strings.Replace(report(imageMoved, ""), `"truncated":false`, `"truncated":true`, 1))
		}, "proof_unreadable", ""},
		"another workflow reports the check": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: ".github/workflows/x.yaml", Event: "pull_request"}})
		}, "proof_red", ""},
		"another event ran it": {func(g *rig) {
			g.f.SetJobRuns(map[int64]forge.WorkflowRun{proofJob: {ID: proofRun, Path: proofPath, Event: "workflow_dispatch"}})
		}, "proof_red", ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := proofRig(t)
			c.edit(g)
			tk := g.reconcile(t, adoptTask, 1)
			if c.reason == "" {
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Armed()) != 1 {
					t.Fatalf("%s %q %v, want it merged", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
				}
			} else if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != c.reason || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %q %v, want %q and nothing merged", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.reason)
			}
			if got := tk.Status.PullRequest.Decision; !strings.Contains(got, c.says) {
				t.Fatalf("the decision says %q, want %q", got, c.says)
			}
			if all := strings.Join(g.f.Comments(30), "\n"); !strings.Contains(all, " proof="+cmp.Or(c.reason, "ok")+" ") {
				t.Fatalf("the record does not hold the proof's row:\n%s", all)
			}
		})
	}
}

// A check still running, or not reported, waits; the wait names it.
func TestAPendingProofWaits(t *testing.T) {
	for _, state := range []string{"PENDING", ""} {
		g := proofRig(t)
		g.setProofCheck(state)
		tk := g.reconcile(t, adoptTask, 1)
		if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.Reason != "proof_pending" {
			t.Fatalf("state %q: %s %s", state, tk.Status.Phase, tk.Status.Reason)
		}
		c, _ := g.f.PullRequestChecks(t.Context(), 30)
		in := ArmInputs{Checks: c, Task: &v1alpha1.Task{}, Cfg: g.r.Cfg.Current()}
		if got := unreported(in, g.r.Cfg.Current().Repositories[0].Classes["deps-patch"]); len(got) != 1 || got[0] != proofName {
			t.Fatalf("state %q: unreported %v", state, got)
		}
	}
}

// A change to the workflow that proves it is judged by a person, whatever the report says.
func TestAChangeToTheProofsWorkflowIsRefused(t *testing.T) {
	cl := config.Class{Proof: &config.Proof{Kind: "rendered", Check: proofName, Workflow: proofPath, Allow: "versions"}}
	in := ArmInputs{Checks: forge.Checks{Runs: []forge.Check{{ID: 1, Name: proofName, State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp}}},
		Stats: []forge.FileStat{{Path: proofPath, Status: "modified"}}}
	if reason, wait := proof(cl, in); reason != "proof_red" || wait {
		t.Fatalf("%q %v", reason, wait)
	}
	in.Stats = nil
	if reason, _ := proof(cl, in); reason != "proof_unreadable" { // never read: never passes
		t.Fatalf("unread: %q", reason)
	}
}

// A class without a proof reads none and records none.
func TestNoProofNoRecord(t *testing.T) {
	g := adoptRig(t)
	g.reconcile(t, adoptTask, 1)
	if all := strings.Join(g.f.Comments(30), "\n"); strings.Contains(all, "proof=") || !strings.Contains(all, "shape=ok") {
		t.Fatalf("a class without a proof records one, or nothing was recorded:\n%s", all)
	}
}
````

````diff
diff --git a/internal/factory/reconciler/gate_test.go b/internal/factory/reconciler/gate_test.go
--- a/internal/factory/reconciler/gate_test.go
+++ b/internal/factory/reconciler/gate_test.go
@@ -139,6 +139,7 @@ func TestEveryConditionOnTheDiffMakesTheClassReadIt(t *testing.T) {
 		"maxPatchFiles":    {MaxPatchFiles: 1},
 		"maxModifiedLines": {MaxModifiedLines: 1},
 		"oracle":           {Oracle: &config.Oracle{}},
+		"proof":            {DiffShape: "semver-patch", Proof: &config.Proof{}}, // never without a semver shape
 	}
 	for _, key := range onDiff {
 		cl, ok := declare[key]
diff --git a/internal/factory/reconciler/backtest_test.go b/internal/factory/reconciler/backtest_test.go
--- a/internal/factory/reconciler/backtest_test.go
+++ b/internal/factory/reconciler/backtest_test.go
@@ -16,6 +16,13 @@ func TestDecideRecordedPolicy(t *testing.T) {
 		Head:  map[string]string{"docs/a.md": "[x](https://example.com/new)"},
 		Files: []forge.FileStat{{Path: "docs/a.md", Status: "modified", Additions: 1, Deletions: 1}},
 	}
+	bumpDiff := forge.Diff{
+		Base:  map[string]string{"a.yaml": "version: 1.0.0\n"},
+		Head:  map[string]string{"a.yaml": "version: 1.0.1\n"},
+		Files: []forge.FileStat{{Path: "a.yaml", Status: "modified", Additions: 1, Deletions: 1}},
+	}
+	provenBump := &config.Class{Live: true, DiffShape: "semver-patch", ModifyOnly: true,
+		Proof: &config.Proof{Kind: "rendered", Check: "p", Workflow: ".github/workflows/p.yaml", Allow: "versions"}}
 	for name, tc := range map[string]struct {
 		rows        decision.Rows
 		diff        forge.Diff
@@ -25,6 +32,19 @@ func TestDecideRecordedPolicy(t *testing.T) {
 		wantVerdict string
 		wantReason  string
 	}{
+		"a recorded proof that held stands": {
+			rows: decision.Rows{Proof: "ok"}, diff: bumpDiff, class: "deps-patch", cl: provenBump,
+			wantVerdict: "arm", wantReason: "",
+		},
+		"a recorded proof that refused stands": {
+			rows: decision.Rows{Proof: "proof_fields"}, diff: bumpDiff, class: "deps-patch", cl: provenBump,
+			wantVerdict: "human", wantReason: "proof_fields",
+		},
+		"a decision made before the proof has none": {
+			diff: bumpDiff, class: "deps-patch", cl: provenBump,
+			checks:      forge.Checks{Runs: []forge.Check{{Name: "p", State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp}}},
+			wantVerdict: "human", wantReason: "proof_unreadable",
+		},
 		"nil class is unarmed": {
 			diff: docDiff, class: "docs", cl: nil,
 			wantVerdict: "human", wantReason: "no_policy_matched",
diff --git a/internal/factory/reconciler/adopt_final_test.go b/internal/factory/reconciler/adopt_final_test.go
--- a/internal/factory/reconciler/adopt_final_test.go
+++ b/internal/factory/reconciler/adopt_final_test.go
@@ -44,6 +44,9 @@ func TestAnAdoptedTransientHandOffReturnsOnANewHead(t *testing.T) {
 		{"ci_wait_expired", false, true}, {"auto_merge_cap", true, true}, {"class_paused", true, true},
 		{"auto_merge_cap", false, true}, {"class_paused", false, true}, {"changes_requested", false, false},
 		{"file_not_allowed", false, false},
+		// A render that failed, or a report GitHub no longer holds, is judged again on the next head;
+		// what a render showed is the maintainer's.
+		{"proof_red", false, true}, {"proof_unreadable", false, true}, {"proof_fields", false, false}, {"proof_unseen", false, false},
 	} {
 		t.Run(c.reason, func(t *testing.T) {
 			g := adoptRig(t)
diff --git a/internal/factory/decision/decision_test.go b/internal/factory/decision/decision_test.go
--- a/internal/factory/decision/decision_test.go
+++ b/internal/factory/decision/decision_test.go
@@ -146,3 +146,18 @@ func TestTheMarkerNamesApprovalReuseOnlyWhenSet(t *testing.T) {
 		t.Fatalf("only reuse= may differ:\n%s\n%s", got, without)
 	}
 }
+
+// The proof's row sits between signal= and reviewer=, and a record without one is unchanged. Its
+// words are for the comment only.
+func TestTheMarkerNamesTheProofOnlyWhenRead(t *testing.T) {
+	r := Rows{Signal: "semver-patch:ok", ProofDetail: "rendered manifests: 3 objects changed"}
+	without := Marker("h", "deps-patch", "arm", "", r)
+	r.Proof = "ok"
+	with := Marker("h", "deps-patch", "arm", "", r)
+	if !strings.Contains(with, " signal=semver-patch:ok proof=ok reviewer=") {
+		t.Fatalf("proof= not between signal= and reviewer=: %s", with)
+	}
+	if strings.Replace(with, " proof=ok", "", 1) != without || strings.Contains(with, "objects") {
+		t.Fatalf("only proof= may differ\n%s\n%s", with, without)
+	}
+}
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/decision ./internal/factory/reconciler -run 'Proof|Marker'`
Expected: build failures, `unknown field ProofDetail in struct literal of type Rows`.

- [ ] **Step 3: Write the read and the condition**

`internal/factory/reconciler/proof.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/renderproof"
)

// The proof's artifact, as examples/proofs/rendered uploads it.
const (
	proofArtifact = "maku-proof"
	proofFile     = "proof.json"
)

// The reasons a proof refuses or waits with, beside renderproof's own two.
const (
	reasonProofPending    = "proof_pending"
	reasonProofRed        = "proof_red"
	reasonProofUnreadable = "proof_unreadable"
)

// ProofRead is what awaitingCI read of a rendered proof: the check it is of, the workflow file and
// event of the run behind it, and its report. A nil Report is an artifact that could not be read,
// which never passes.
type ProofRead struct {
	Check       string
	Path, Event string
	Report      *renderproof.Report
	// Recorded is a replay's: the record's proof= in place of a read, since the artifact expires.
	// It says what the render showed under the policy of that day, whatever allow says now.
	Recorded string
}

// proofCheckState is the state of a proof's check on the head, by the holdouts' rule: every run of
// the name succeeded and GitHub Actions posted it. job is the newest run's Actions job.
func proofCheckState(name string, checks forge.Checks) (job int64, red, wait bool) {
	red, wait = checksPassed([]string{name}, checks)
	for _, run := range checks.Runs {
		if run.Name == name && run.ID > job {
			job = run.ID
		}
	}
	return job, red, wait
}

// proof holds a class's rendered proof to its declaration, in the order that names the cause a
// maintainer can act on: the check, the workflow behind it, the report, then what it reports.
func proof(cl config.Class, in ArmInputs) (string, bool) {
	p := cl.Proof
	if rec := in.Proof.Recorded; rec != "" {
		if rec == "ok" {
			return "", false
		}
		return rec, false
	}
	if _, red, wait := proofCheckState(p.Check, in.Checks); red {
		return reasonProofRed, false
	} else if wait {
		return reasonProofPending, true
	}
	for _, f := range in.Stats {
		if f.Path == p.Workflow || f.Previous == p.Workflow {
			return reasonProofRed, false // a change may not rewrite the check that judges it
		}
	}
	switch {
	case in.Proof.Check != p.Check || in.Proof.Path == "":
		return reasonProofUnreadable, false // read for another class, never read, or its job is gone
	case in.Proof.Path != p.Workflow || in.Proof.Event != "pull_request":
		return reasonProofRed, false
	case in.Proof.Report == nil:
		return reasonProofUnreadable, false
	}
	return renderproof.Judge(*in.Proof.Report, p.Allow).Reason, false
}

// proofDetail is what the report says, in words, "" when the verdict did not come from it.
func proofDetail(cl config.Class, in ArmInputs, reason string) string {
	if in.Proof.Report == nil || reason != "" && reason != renderproof.ReasonFields && reason != renderproof.ReasonUnseen {
		return ""
	}
	return renderproof.Judge(*in.Proof.Report, cl.Proof.Allow).Detail()
}

// proofClass is the class whose proof a task is decided on: only an adopted class declares one, and
// an adopted task is decided on its one class (selectsOne).
func (p gatePolicy) proofClass(rc *config.Repository, class string) *config.Proof {
	if p.on {
		return p.snap.Classes[class].Class.Proof
	}
	return gateOf(rc, class).Proof
}

// readProof reads p's report for head, once its check is green: the job's run, then the run's
// artifact. A GitHub failure is an error, so the decision waits for a retry; an artifact that is
// missing, expired or not a report is a nil Report, which hands the pull request off.
func (r *Reconciler) readProof(ctx context.Context, t *v1alpha1.Task, p *config.Proof, checks forge.Checks, head string) (ProofRead, error) {
	out := ProofRead{Check: p.Check}
	job, red, wait := proofCheckState(p.Check, checks)
	if red || wait {
		return out, nil // the check decides: nothing to read
	}
	run, err := r.merger(ctx).JobRun(ctx, job)
	if errors.Is(err, forge.ErrArtifact) {
		return out, nil // the job is gone, and its report with it
	}
	if err != nil {
		return ProofRead{}, err
	}
	out.Path, out.Event = run.Path, run.Event
	if run.Path != p.Workflow || run.Event != "pull_request" {
		return out, nil // not the declared workflow: its artifact is not read
	}
	raw, err := r.merger(ctx).RunArtifact(ctx, run.ID, proofArtifact, proofFile)
	if err != nil && !errors.Is(err, forge.ErrArtifact) {
		return ProofRead{}, err
	}
	if err == nil {
		var rep renderproof.Report
		if rep, err = renderproof.Parse(raw, head); err == nil {
			out.Report = &rep
		}
	}
	if err != nil {
		r.log().Warn("the rendered proof is unreadable", "task.id", t.Name, "head", head, "run", run.ID, "err", err)
	}
	return out, nil
}
````

````diff
diff --git a/internal/factory/reconciler/gate.go b/internal/factory/reconciler/gate.go
--- a/internal/factory/reconciler/gate.go
+++ b/internal/factory/reconciler/gate.go
@@ -41,6 +41,7 @@ func Conditions() []Condition {
 		{"releaseAgeCheck", func(cl config.Class) bool { return cl.ReleaseAgeCheck != "" }, releaseAge},
 		{"holdoutChecks", func(cl config.Class) bool { return len(cl.HoldoutChecks) > 0 }, holdoutChecks},
 		{"oracle", func(cl config.Class) bool { return cl.Oracle != nil }, oracle},
+		{"proof", func(cl config.Class) bool { return cl.Proof != nil }, proof},
 	}
 }
 
@@ -122,13 +123,24 @@ func releaseAge(cl config.Class, in ArmInputs) (string, bool) {
 // running, waits; any run failed, cancelled, skipped or posted by another App refuses, and so does
 // a rollup read in part (Checks.Truncated): a run of the name may be unseen.
 func holdoutChecks(cl config.Class, in ArmInputs) (string, bool) {
-	if in.Checks.Truncated { // fail closed: a run of the name may sit past the page read
+	switch red, wait := checksPassed(cl.HoldoutChecks, in.Checks); {
+	case red:
 		return "holdout_red", false
+	case wait:
+		return "holdout_pending", true
+	}
+	return "", false
+}
+
+// checksPassed is the rule a holdout and a rendered proof share: red when a run of one of names
+// did not succeed, or may be unseen; wait when one is still running or not reported.
+func checksPassed(names []string, checks forge.Checks) (red, wait bool) {
+	if checks.Truncated { // fail closed: a run of the name may sit past the page read
+		return true, false
 	}
-	wait := false
-	for _, name := range cl.HoldoutChecks {
+	for _, name := range names {
 		seen := false
-		for _, run := range in.Checks.Runs {
+		for _, run := range checks.Runs {
 			if run.Name != name {
 				continue
 			}
@@ -137,20 +149,17 @@ func holdoutChecks(cl config.Class, in ArmInputs) (string, bool) {
 			case run.State == "PENDING":
 				wait = true
 			case run.App != forge.ActionsApp || run.State != "SUCCESS" || run.Conclusion != "SUCCESS":
-				return "holdout_red", false
+				return true, false
 			}
 		}
 		wait = wait || !seen
 	}
-	if wait {
-		return "holdout_pending", true
-	}
-	return "", false
+	return false, wait
 }
 
 // unreported are the checks not reported as completed, which a wait verdict still waits on (a
 // PENDING one counts: it has not finished): the required checks not yet SUCCESS,
-// then the class's holdouts with no run of the name that succeeded, in config order, each once.
+// then the class's holdouts and its proof's check with no run of the name that succeeded, in config order, each once.
 func unreported(in ArmInputs, cl config.Class) []string {
 	var out []string
 	add := func(n string) {
@@ -179,7 +188,11 @@ func unreported(in ArmInputs, cl config.Class) []string {
 			add(cl.ReleaseAgeCheck)
 		}
 	}
-	for _, n := range cl.HoldoutChecks {
+	names := cl.HoldoutChecks
+	if cl.Proof != nil {
+		names = append(slices.Clone(names), cl.Proof.Check)
+	}
+	for _, n := range names {
 		ok := slices.ContainsFunc(in.Checks.Runs, func(c forge.Check) bool { return c.Name == n && c.State == "SUCCESS" && c.Conclusion == "SUCCESS" })
 		if !ok {
 			add(n)
@@ -226,7 +239,7 @@ func oracle(_ config.Class, in ArmInputs) (string, bool) {
 }
 
 // onDiff are the conditions that read the diff, which hold until it is read.
-var onDiff = []string{"allowedFiles", "protectedFiles", "modifyOnly", "maxPatchFiles", "maxModifiedLines", "oracle"}
+var onDiff = []string{"allowedFiles", "protectedFiles", "modifyOnly", "maxPatchFiles", "maxModifiedLines", "oracle", "proof"}
 
 // onDiffFor is whether the condition reads the diff for this class (L8). Every diffShape does:
 // links-only refuses an empty file list, just as the other shapes do.
@@ -241,6 +254,7 @@ var rowOf = map[string]func(*decision.Rows) *string{
 	"releaseAgeCheck": func(r *decision.Rows) *string { return &r.Age },
 	"holdoutChecks":   func(r *decision.Rows) *string { return &r.Holdout },
 	"oracle":          func(r *decision.Rows) *string { return &r.Oracle },
+	"proof":           func(r *decision.Rows) *string { return &r.Proof },
 }
 
 // declared checks the class's declared conditions in order: the first refusal, or "". It fills
@@ -249,7 +263,7 @@ var rowOf = map[string]func(*decision.Rows) *string{
 // for a declared row it did not reach or a diff row while the diff is unread.
 func declared(cl config.Class, in ArmInputs, rows decision.Rows) (decision.Rows, string, bool) {
 	for _, c := range Conditions() {
-		if row, ok := rowOf[c.Key]; ok && !c.Declared(cl) {
+		if row, ok := rowOf[c.Key]; ok && !c.Declared(cl) && c.Key != "proof" { // proof= prints only when declared
 			*row(&rows) = "n/a"
 		}
 	}
@@ -264,6 +278,9 @@ func declared(cl config.Class, in ArmInputs, rows decision.Rows) (decision.Rows,
 				*row(&rows) = "pending"
 			}
 		}
+		if c.Key == "proof" {
+			rows.ProofDetail = proofDetail(cl, in, reason)
+		}
 		if reason != "" {
 			return rows, reason, wait
 		}
diff --git a/internal/factory/reconciler/arm.go b/internal/factory/reconciler/arm.go
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -65,6 +65,9 @@ type ArmInputs struct {
 	// Contract is what row 2c reads of a task with a contract: the files changed since the tester's
 	// commit. Read is false until awaitingCI has read them, and an unread one never passes.
 	Contract ContractRead
+	// Proof is the rendered proof of the class the task is decided on, read with the diff. A class
+	// that declares one and finds another's, or none, refuses.
+	Proof ProofRead `json:",omitzero"`
 	// Integration is a coordination dependent's integration hold (v4 MR9), applied to every
 	// decision DecideArm returns.
 	Integration IntegrationGate
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -222,6 +222,11 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 				// class(es) are read here, immediately before the decision, under their resolved hashes.
 				r.readGrantsUnder(ctx, cfg, t, &in, policy)
 			}
+			if p := policy.proofClass(r.repo(cfg, t), t.Spec.PredictedClass); p != nil {
+				if in.Proof, err = r.readProof(ctx, t, p, checks, pr.HeadSHA); err != nil {
+					return err
+				}
+			}
 			d = decideUnder(in, policy)
 			evaluated = d
 		}
@@ -774,7 +779,7 @@ func (r *Reconciler) reenter(ctx context.Context, cfg *config.Config, t *v1alpha
 		// gate decides it again, a veto and the push chain included); a diff, a fork or a veto
 		// never comes back. The cap bounds the returns.
 		switch why {
-		case "human_commit_in_pr", "ci_red", "release_age_red", "push_unrecorded",
+		case "human_commit_in_pr", "ci_red", "release_age_red", "push_unrecorded", reasonProofRed, reasonProofUnreadable,
 			"policy_pending", "policy_absent", "ci_cancelled", "ci_wait_expired",
 			"auto_merge_cap", "class_paused": // a live class's; a shadow decision meets neither (AM4)
 		default:
diff --git a/internal/factory/reconciler/backtest.go b/internal/factory/reconciler/backtest.go
--- a/internal/factory/reconciler/backtest.go
+++ b/internal/factory/reconciler/backtest.go
@@ -26,6 +26,7 @@ func DecideRecordedPolicy(rows decision.Rows, diff forge.Diff, checks forge.Chec
 		Task:     &v1alpha1.Task{Spec: v1alpha1.TaskSpec{PredictedClass: class}},
 	}
 	in.Files.Base, in.Files.Head = diff.Base, diff.Head
+	in.Proof.Recorded = rows.Proof // the artifact expires: the record's own reading stands for it
 	if rows.Paused {
 		in.PausedByClass = map[string]bool{class: true}
 	}
````

- [ ] **Step 4: Record it, and say it in the comment**

````diff
diff --git a/internal/factory/decision/decision.go b/internal/factory/decision/decision.go
--- a/internal/factory/decision/decision.go
+++ b/internal/factory/decision/decision.go
@@ -50,6 +50,11 @@ type Rows struct {
 	// "<signal>:ok" or "none". It is "" on a refusal, and then it does not print, so a refusal's
 	// record is unchanged.
 	Signal string
+	// Proof is the rendered proof's row: "ok" or its refusal reason, and "" for a class that
+	// declares none or a refusal before it, when it does not print, so every other record is
+	// unchanged. ProofDetail is the same reading in words, for the comment: it is no field of the
+	// hidden record.
+	Proof, ProofDetail string
 	// Reuse is "<approved head, 12 hex>:same_files" or ":ci_fix" when a bound maintainer approval
 	// carried to a descendant head; "" otherwise, and then it does not print.
 	Reuse string
@@ -59,7 +64,7 @@ type Rows struct {
 // own beside the comment's event marker (ruling R-m11), and class= lets the tally filter by
 // class (R-I9). An unread field prints "-" (R-m7): an empty string, and the counts of a diff not
 // read, so a replay never reads a count of 0 that nobody took. Every field is one token.
-// The dual and grant fields, considered= (MR1) and signal= sit before reviewer, which the tally reads last.
+// The dual and grant fields, considered= (MR1), signal= and proof= sit before reviewer, which the tally reads last.
 func Marker(head, class, verdict, reason string, r Rows) string {
 	dual := ""
 	switch {
@@ -86,6 +91,9 @@ func Marker(head, class, verdict, reason string, r Rows) string {
 	if r.Signal != "" {
 		dual += " signal=" + r.Signal
 	}
+	if r.Proof != "" {
+		dual += " proof=" + r.Proof
+	}
 	if r.Reuse != "" {
 		dual += " reuse=" + r.Reuse
 	}
diff --git a/internal/factory/narrate/decision.go b/internal/factory/narrate/decision.go
--- a/internal/factory/narrate/decision.go
+++ b/internal/factory/narrate/decision.go
@@ -33,6 +33,9 @@ func Measurements(r decision.Rows) string {
 	if r.Reviewer != "" && r.Reviewer != "none" {
 		parts = append(parts, "reviewer approved")
 	}
+	if r.ProofDetail != "" {
+		parts = append(parts, r.ProofDetail)
+	}
 	return strings.Join(parts, ", ")
 }
 
````

- [ ] **Step 5: Run the packages and see them pass**

Run: `go test ./internal/factory/decision ./internal/factory/narrate ./internal/factory/reconciler`
Expected: `ok` three times. The reconciler takes about 40 seconds.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/reconciler internal/factory/decision internal/factory/narrate
git commit -m "feat(factory): hold a dependency update until its rendered proof passes"
```

---

### Task 5: The five reasons, on every surface

**Files:**
- Modify: `internal/factory/reasons/reasons.go`, `hack/gen-reasons.go`, `internal/factory/policyview/{recent,timeline,backtest}.go`, `internal/factory/evidence/evidence.go`, `internal/summary/waiting.go`, `scripts/shadow-merge-tally.sh`
- Generated: `web/src/reasons.ts`, the reasons table of `website/content/docs/reference/merge-policies.md`

**Interfaces:**
- Consumes: the reason names of Tasks 2 and 4
- Produces: `reasons.For` has words for the five, and the rows of `policyview` carry the proof

- [ ] **Step 1: Write the failing test**

The generator does not fail on a reason the table lacks. It prints the code itself, so only this test catches one.

````diff
diff --git a/internal/factory/reasons/reasons_test.go b/internal/factory/reasons/reasons_test.go
--- a/internal/factory/reasons/reasons_test.go
+++ b/internal/factory/reasons/reasons_test.go
@@ -27,6 +27,15 @@ func TestEveryReasonHasShortLongAndNextWords(t *testing.T) {
 	}
 }
 
+// A reason the table does not hold is printed as its code, so a missing one shows only here.
+func TestTheProofReasonsHaveTheirOwnWords(t *testing.T) {
+	for _, code := range []string{"proof_fields", "proof_unseen", "proof_red", "proof_unreadable", "proof_pending"} {
+		if w := For(code); w.Short == code || w.Long == code {
+			t.Errorf("%s has no words: %+v", code, w)
+		}
+	}
+}
+
 func TestPolicyBotWordsRequireTheSwitch(t *testing.T) {
 	if got := For("policy_absent").Long; strings.Contains(got, "policy-bot") {
 		t.Fatalf("default wording names policy-bot: %q", got)
````

Run: `go test ./internal/factory/reasons`
Expected: `proof_fields has no words`, and the same for the other four.

- [ ] **Step 2: Add the reasons and carry the proof through the views**

````diff
diff --git a/internal/factory/reasons/reasons.go b/internal/factory/reasons/reasons.go
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -178,6 +178,11 @@ var table = map[string]Words{
 	"private_repository":            {Short: "This factory runs as a demo, which serv…", Long: "This factory runs as a demo, which serves public repositories only: in the demo, an agent can read the model key and the GitHub token", Next: ""},
 	"project_umbrella":              {Short: "this issue is a project's umbrella", Long: "this issue is a project's umbrella: it groups its sub-issues and never becomes a task", Next: "label the sub-issue that should become a task"},
 	"prompt_invalid":                {Short: "the routine prompt failed validation", Long: "the repo-owned routine prompt failed validation or could not be read as a regular file", Next: "a maintainer fixes the routine prompt on the default branch and retries"},
+	"proof_fields":                  {Short: "the rendered manifests change too much", Long: "the rendered manifests change more than the policy allows", Next: ""},
+	"proof_pending":                 {Short: "waiting for the rendered proof", Long: "the check that renders the manifests has not passed yet", Next: "nothing to do: the task goes on when the check reports"},
+	"proof_red":                     {Short: "the rendered proof failed", Long: "the check that renders the manifests did not succeed, did not come from the policy's workflow, or the pull request changes that workflow", Next: ""},
+	"proof_unreadable":              {Short: "the rendered proof is unreadable", Long: "the report of the rendered manifests is missing, expired, truncated or about another commit", Next: "a maintainer reads the workflow run and merges by hand; Maku decides again on the next commit"},
+	"proof_unseen":                  {Short: "the render cannot see behind a source", Long: "the version of a source moved and the rendered manifests do not show what is behind it", Next: ""},
 	"proposal_filed":                {Short: "the triager filed a public proposal", Long: "the triager filed a public proposal for a maintainer to review (factory/ready)", Next: ""},
 	"proposal_ready":                {Short: "the triager proposed a change for a mai…", Long: "the triager proposed a change for a maintainer to publish (factory/publish)", Next: ""},
 	"push_awaiting_approval":        {Short: "a push waits for a maintainer", Long: "the agent's push changes a protected path and waits for a maintainer's approval in the room or in Slack", Next: ""},
diff --git a/hack/gen-reasons.go b/hack/gen-reasons.go
--- a/hack/gen-reasons.go
+++ b/hack/gen-reasons.go
@@ -30,7 +30,8 @@ func main() {
 		"held", "policy_unavailable", "policy_invalid", "approval_required", "shadow_would_require_approval",
 		"shadow_would_arm", "no_policy_matched", "reviewer_verdict_missing", "file_not_allowed",
 		"file_protected", "file_added_or_deleted", "patch_too_large", "class_mismatch", "holdout_red",
-		"holdout_pending", "release_age_red", "release_age_pending", "label_missing", "label_not_adopted",
+		"holdout_pending", "proof_fields", "proof_unseen", "proof_red", "proof_unreadable", "proof_pending",
+		"release_age_red", "release_age_pending", "label_missing", "label_not_adopted",
 		"approval_stale", "head_unreported", "changes_requested", "policy_pending", "policy_absent",
 		"gate_path", "class_paused", "auto_merge_cap", "skill_path", "skill_security",
 	)
diff --git a/internal/factory/policyview/recent.go b/internal/factory/policyview/recent.go
--- a/internal/factory/policyview/recent.go
+++ b/internal/factory/policyview/recent.go
@@ -24,6 +24,7 @@ type DecisionRows struct {
 	Holdout  string `json:"holdout,omitempty"`
 	Oracle   string `json:"oracle,omitempty"`
 	Age      string `json:"age,omitempty"`
+	Proof    string `json:"proof,omitempty"`
 	Evidence string `json:"evidence,omitempty"`
 	Paused   bool   `json:"paused,omitempty"`
 	Capped   bool   `json:"capped,omitempty"`
@@ -101,6 +102,7 @@ func recentRows(fields map[string]string) DecisionRows {
 		Holdout:  fields["holdout"],
 		Oracle:   fields["oracle"],
 		Age:      fields["age"],
+		Proof:    fields["proof"],
 		Evidence: fields["evidence"],
 		Reviewer: fields["reviewer"],
 	}
diff --git a/internal/factory/policyview/timeline.go b/internal/factory/policyview/timeline.go
--- a/internal/factory/policyview/timeline.go
+++ b/internal/factory/policyview/timeline.go
@@ -78,7 +78,8 @@ var (
 		"author_mode": {"not_agent_authored", "fork_pull_request", "adoption_unread", "not_adopted_author", "branch_not_allowed",
 			"label_not_adopted", "adopt_ref_invalid"},
 		"class": {"class_mismatch", "class_unarmed", "no_policy_matched", "reviewer_verdict_missing", "file_not_allowed", "file_added_or_deleted", "patch_too_large", "holdout_red",
-			"holdout_pending", "oracle_finding_open", "oracle_unrequested", "release_age_pending", "release_age_red", "label_missing"},
+			"holdout_pending", "oracle_finding_open", "oracle_unrequested", "release_age_pending", "release_age_red", "label_missing",
+			"proof_pending", "proof_red", "proof_unreadable", "proof_unseen", "proof_fields"},
 		"deny":              {"file_protected"},
 		"requires_approval": {"approval_required", "shadow_would_require_approval"},
 		"breaker_and_caps":  {"class_paused", "auto_merge_cap", "ledger_truncated"},
@@ -167,6 +168,9 @@ func steps(d Decision, rows map[string]string) []Step {
 				{"holdout", "holdout checks"}, {"oracle", "oracle"}, {"age", "release age"}, {"evidence", "evidence"}} {
 				out = append(out, Step{Row: "condition: " + r.label, Status: "recorded", Detail: dash(rows[r.key])})
 			}
+			if p := rows["proof"]; p != "" { // recorded only for a policy that declares one
+				out = append(out, Step{Row: "condition: rendered proof", Status: "recorded", Detail: p})
+			}
 		}
 	}
 	return append(out, Step{Row: "verdict", Status: d.Verdict, Detail: d.Reason})
diff --git a/internal/factory/policyview/backtest.go b/internal/factory/policyview/backtest.go
--- a/internal/factory/policyview/backtest.go
+++ b/internal/factory/policyview/backtest.go
@@ -141,7 +141,7 @@ func reachedJudge(d RecentDecision) bool {
 	if d.Rows.Evidence == "ok" || d.Rows.Gated {
 		return true
 	}
-	for _, v := range []string{d.Rows.Shape, d.Rows.Holdout, d.Rows.Oracle, d.Rows.Age} {
+	for _, v := range []string{d.Rows.Shape, d.Rows.Holdout, d.Rows.Oracle, d.Rows.Age, d.Rows.Proof} {
 		if v != "" && v != "-" {
 			return true
 		}
@@ -160,6 +160,7 @@ func toDecisionRows(r DecisionRows) decision.Rows {
 		Holdout:  r.Holdout,
 		Oracle:   r.Oracle,
 		Age:      r.Age,
+		Proof:    r.Proof,
 		Evidence: r.Evidence,
 		Paused:   r.Paused,
 		Capped:   r.Capped,
diff --git a/internal/factory/evidence/evidence.go b/internal/factory/evidence/evidence.go
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -436,7 +436,8 @@ func bucket(gens map[GenerationCount]*GenerationCount, body string) *GenerationC
 
 // strictRows are the class rows whose refusal --strictness counts.
 var strictRows = []string{"patch_too_large", "file_not_allowed", "file_protected", "file_added_or_deleted", "class_mismatch",
-	"holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red"}
+	"holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red",
+	"proof_red", "proof_unreadable", "proof_unseen", "proof_fields"}
 
 var handOff = regexp.MustCompile(`event=human-([a-z_]+)-[0-9]+`)
 
diff --git a/internal/summary/waiting.go b/internal/summary/waiting.go
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -164,6 +164,7 @@ var summaryReasonCodes = []string{
 	"release_age_pending",
 	"release_age_red",
 	"holdout_pending",
+	"proof_pending",
 	"ci_wait_expired",
 	"merge_gate_off",
 	"policy_pending",
@@ -311,6 +312,8 @@ func nextStep(reason string, byApproval bool) string {
 		return "nothing to do: the task goes on when the release age check passes"
 	case "holdout_pending":
 		return "nothing to do: the task goes on when the class's holdout checks report; a check that never reports keeps it waiting until merge.awaitingCIFor, 24h unless set (agent-platform #182)"
+	case "proof_pending":
+		return "nothing to do: the task goes on when the check that renders the manifests reports; one that never reports keeps it waiting until merge.awaitingCIFor, 24h unless set"
 	case "ci_wait_expired":
 		if byApproval {
 			return "a maintainer takes it from here: check the workflow of the checks named in the pull request comment, then approve the current commit or re-run them"
diff --git a/scripts/shadow-merge-tally.sh b/scripts/shadow-merge-tally.sh
--- a/scripts/shadow-merge-tally.sh
+++ b/scripts/shadow-merge-tally.sh
@@ -179,7 +179,8 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
         and any(.reviews[]?; .state == "APPROVED" and .commit.oid == $h and (.authorAssociation | IN("OWNER", "MEMBER", "COLLABORATOR")))) | not);
   # The class rows whose refusal --strictness counts.
   ["patch_too_large", "file_not_allowed", "file_protected", "file_added_or_deleted", "class_mismatch",
-   "holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red"] as $rows
+   "holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red",
+   "proof_red", "proof_unreadable", "proof_unseen", "proof_fields"] as $rows
   | [ .[]
       | . as $pr
       | [ .comments[] | select(if ($factory | endswith("[bot]")) then .author.login == $factory else ((.author.login | login) == $factory) end) ] as $own
````

- [ ] **Step 3: Generate, and run the tests**

```bash
go run hack/gen-reasons.go
go test ./internal/factory/reasons ./internal/factory/policyview ./internal/factory/evidence ./internal/summary
bash scripts/shadow-merge-tally_test.sh
```

Expected: `web/src/reasons.ts` and the reference page's table gain five rows, every package is `ok`, and the tally's test exits 0.

- [ ] **Step 4: Commit**

```bash
git add internal/factory internal/summary hack/gen-reasons.go scripts web/src/reasons.ts website/content/docs/reference/merge-policies.md
git commit -m "feat(factory): name the rendered proof's reasons on every surface"
```

---

### Task 6: The policy's sentence, and the web form

**Files:**
- Modify: `internal/factory/meaning/{sentence,signal}.go`, `web/src/{policy-fields,policy-help,policy-guide,settings}.ts`
- Test: `internal/factory/meaning/sentence_test.go`, `web/test/policy-help.test.ts`

**Interfaces:**
- Consumes: `config.Proof`, `Binding.ProofCheck`, `Binding.ProofWorkflow`
- Produces: a policy with a proof reads "**Meaning checked by** the rendered manifests: only versions move in them. **Not checked:** how the new version behaves"

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/meaning/sentence_test.go b/internal/factory/meaning/sentence_test.go
--- a/internal/factory/meaning/sentence_test.go
+++ b/internal/factory/meaning/sentence_test.go
@@ -59,7 +59,11 @@ func TestBuild(t *testing.T) {
 				"**Undo:** `factory/revert` within 7 days."},
 		{"deps-minor shadow", meaning.Input{Name: "deps-minor", Mode: "shadow", Class: config.Class{Author: adopt, DiffShape: "semver-minor", ModifyOnly: true}},
 			"**Would merge without you when** `renovate[bot]` moves only a minor or patch version. " +
-				"**Meaning checked by** the `semver-minor` shape: only a minor or patch version moves. **Not checked:** the release itself, and what the new version renders. This policy is shadow only."},
+				"**Meaning checked by** the `semver-minor` shape: only a minor or patch version moves. **Not checked:** the release itself, and what the new version renders. A policy without a rendered proof stays in shadow."},
+		{"deps-minor live", meaning.Input{Name: "deps-minor", Mode: "live", Class: config.Class{Author: adopt, DiffShape: "semver-minor", ModifyOnly: true,
+			Proof: &config.Proof{Kind: "rendered", Check: "p", Workflow: ".github/workflows/p.yaml", Allow: "versions"}}},
+			"**Merges without you when** `renovate[bot]` moves only a minor or patch version. " +
+				"**Meaning checked by** the rendered manifests: only versions move in them. **Not checked:** how the new version behaves."},
 		{"dead-links", meaning.Input{Name: "dead-links", Mode: "shadow", Class: config.Class{DiffShape: "links-only", ModifyOnly: true,
 			Oracle: &config.Oracle{Probe: "dead-links", MaxFindings: 8}, HoldoutChecks: []string{"links"}}},
 			"**Would merge without you when** an agent fixes only the links a detector reported in Markdown and `links` passes. " +
diff --git a/web/test/policy-help.test.ts b/web/test/policy-help.test.ts
--- a/web/test/policy-help.test.ts
+++ b/web/test/policy-help.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { describe, expect, it } from "vitest";
-import { MEANING_KEYS } from "../src/policy-fields";
+import { bindingFieldValid, MEANING_KEYS } from "../src/policy-fields";
 import { durationWords, FIELD_HELP, readOnlyWords } from "../src/policy-help";
 import { sentenceNode } from "../src/sentence";
 
@@ -17,6 +17,12 @@ describe("help lines (correctness signals W3)", () => {
     expect(readOnlyWords("author", { adopt: { logins: ["renovate[bot]"], branches: ["^renovate/"] } })).toBe("Pull requests of renovate[bot] from branches starting renovate/");
     expect(readOnlyWords("oracle", { probe: "dead-links", maxFindings: 8 })).toBe("Detector `dead-links`, at most 8 findings a task, reported by the binding's workflow");
   });
+  it("offers a proof's place only where the policy leaves it open", () => {
+    const offered = (proof?: object) => ["proofCheck", "proofWorkflow"].map((k) => bindingFieldValid(k, proof ? { proof } : {}));
+    expect(offered()).toEqual([false, false]);
+    expect(offered({ kind: "rendered", allow: "versions" })).toEqual([true, true]);
+    expect(offered({ kind: "rendered", allow: "versions", check: "proof" })).toEqual([false, true]);
+  });
   it("reads a Go duration", () => {
     expect([durationWords("30m0s"), durationWords("2h0m0s"), durationWords("168h0m0s"), durationWords("72h0m0s")]).toEqual(["30 min", "2 h", "7 days", "72 h"]);
   });
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/meaning` and `(cd web && npx vitest run test/policy-help.test.ts)`
Expected: `TestBuild` prints the old sentence for `deps-minor`. The web test gets `[true, true]` where it wants `[false, false]`.

- [ ] **Step 3: Write the sentence and the fields**

````diff
diff --git a/internal/factory/meaning/sentence.go b/internal/factory/meaning/sentence.go
--- a/internal/factory/meaning/sentence.go
+++ b/internal/factory/meaning/sentence.go
@@ -62,10 +62,16 @@ var checkedBy = map[Signal]string{
 	Contract:    "the test contract: red before the change, green after",
 }
 
+// proven is CheckedBy for a policy with a rendered proof, by what the proof allows.
+var proven = map[string]string{
+	config.ProofAllowNone:     "the rendered manifests: they are identical before and after",
+	config.ProofAllowVersions: "the rendered manifests: only versions move in them",
+}
+
 var notChecked = map[Signal]string{
 	LinksOnly:   "what the new page says",
 	SemverPatch: "the release itself; Maku waits for its release age",
-	SemverMinor: "the release itself, and what the new version renders. This policy is shadow only",
+	SemverMinor: "the release itself, and what the new version renders. A policy without a rendered proof stays in shadow",
 	Oracle:      "the detector's own errors",
 	Contract:    "behaviour the plan did not name",
 	None:        "what a change means",
@@ -113,6 +119,8 @@ func Build(in Input) Sentence {
 	switch {
 	case s == Oracle:
 		out.CheckedBy = fmt.Sprintf(checkedBy[Oracle], cl.Oracle.Probe)
+	case cl.Proof != nil:
+		out.CheckedBy = proven[cl.Proof.Allow]
 	case s != None:
 		out.CheckedBy = checkedBy[s]
 	case out.Prose:
@@ -123,6 +131,9 @@ func Build(in Input) Sentence {
 	if s != None || !out.Prose {
 		out.NotChecked = notChecked[s]
 	}
+	if cl.Proof != nil {
+		out.NotChecked = "how the new version behaves"
+	}
 	if s == None && out.Prose && in.Rules.AuditEvery > 0 {
 		out.OnceLive = "Maku asks you about every " + ordinal(in.Rules.AuditEvery) + " one."
 	}
diff --git a/internal/factory/meaning/signal.go b/internal/factory/meaning/signal.go
--- a/internal/factory/meaning/signal.go
+++ b/internal/factory/meaning/signal.go
@@ -18,7 +18,8 @@ import (
 // the author checks what a change means.
 type Signal string
 
-// The signals (CS1). An equivalence proof joins them when MT2's proofs ship.
+// The signals (CS1). A rendered proof is no signal of its own: it strengthens a semver shape, which
+// stays the signal, and the record says proof= beside it.
 const (
 	LinksOnly   Signal = "links-only"
 	SemverPatch Signal = "semver-patch"
diff --git a/web/src/policy-fields.ts b/web/src/policy-fields.ts
--- a/web/src/policy-fields.ts
+++ b/web/src/policy-fields.ts
@@ -11,6 +11,8 @@ export const BINDING_FIELDS: BindingField[] = [
   { key: "maxPerDay", label: "Most merges a day (at most the policy's)", kind: "number", group: "essential" },
   { key: "companionFiles", label: "Files that may change with the entry", kind: "list", group: "shape" },
   { key: "oracleWorkflow", label: "Workflow reporting the oracle's findings", kind: "text", group: "shape" },
+  { key: "proofCheck", label: "Check that renders the manifests", kind: "text", group: "shape" },
+  { key: "proofWorkflow", label: "Workflow file of that check", kind: "text", group: "shape" },
   { key: "holdoutChecks", label: "Checks that must pass (added to the policy's)", kind: "list", group: "shape" },
   { key: "protectedFiles", label: "Files it must never touch (added to the policy's)", kind: "list", group: "expert" },
   { key: "requiresApproval", label: "Changes that need a maintainer's approval (one block of patterns per rule, a blank line between)", kind: "approval", group: "expert" },
@@ -25,10 +27,14 @@ export function bindingFieldValid(key: string, meaning: Record<string, unknown>
   };
   if (key === "companionFiles") return meaning?.diffShape === "added-entry" && !set(key);
   if (key === "oracleWorkflow") return set("oracle");
+  if (key === "proofCheck" || key === "proofWorkflow") {
+    const proof = meaning?.proof as { check?: string; workflow?: string } | undefined;
+    return proof !== undefined && !(key === "proofCheck" ? proof.check : proof.workflow);
+  }
   if (key === "requiredLabel") return !set(key) && (set("author") || meaning?.diffShape === "added-entry");
   return true;
 }
 
 export const MEANING_KEYS = ["description", "allowedFiles", "companionFiles", "requiredLabel", "protectedFiles", "requiresApproval",
-  "modifyOnly", "maxPatchFiles", "maxModifiedLines", "maxPerDay", "evidence", "diffShape", "holdoutChecks", "oracle", "monitor",
+  "modifyOnly", "maxPatchFiles", "maxModifiedLines", "maxPerDay", "evidence", "diffShape", "proof", "holdoutChecks", "oracle", "monitor",
   "author", "releaseAgeCheck"];
diff --git a/web/src/policy-help.ts b/web/src/policy-help.ts
--- a/web/src/policy-help.ts
+++ b/web/src/policy-help.ts
@@ -13,6 +13,7 @@ export const FIELD_HELP: Record<string, string> = {
   maxPerDay: "After this many, the next one waits until tomorrow (`auto_merge_cap`).",
   modifyOnly: "A file added, deleted or renamed sends the pull request to a maintainer (`file_added_or_deleted`).",
   diffShape: "Every changed line must have this shape, or the policy does not apply (`class_mismatch`). A shape is what lets Maku check the meaning.",
+  proof: "The repository renders its manifests before and after the change, and only what this allows may differ (`proof_fields`, `proof_unseen`).",
   holdoutChecks: "Each must report success from GitHub Actions on this exact commit. Skipped counts as failed (`holdout_red`). A check says something still works, not that the change is right.",
   requiresApproval: "A matching file asks a maintainer even when the policy is live (`approval_required`).",
   requires: "Tasks touching these files run these stages. A plan and tests together are what let Maku check the meaning of a configuration change.",
diff --git a/web/src/policy-guide.ts b/web/src/policy-guide.ts
--- a/web/src/policy-guide.ts
+++ b/web/src/policy-guide.ts
@@ -23,8 +23,8 @@ export const KINDS: Kind[] = [
   { kind: "Dependency patch updates", signal: "Meaning checked by the `semver-patch` shape.", preset: "deps-patch",
     says: "Checks the bump, not the release.",
     template: { author: renovate, diffShape: "semver-patch", modifyOnly: true, maxPatchFiles: 3, maxModifiedLines: 10, releaseAgeCheck: "renovate/stability-days", evidence: "low" } },
-  { kind: "Dependency minor updates", signal: "Meaning checked by the `semver-minor` shape, in shadow only.", preset: "deps-minor",
-    says: "Stays in shadow until a rendered-manifest proof exists.", template: { author: renovate, diffShape: "semver-minor", modifyOnly: true } },
+  { kind: "Dependency minor updates", signal: "Meaning checked by the `semver-minor` shape, and by a rendered proof once live.", preset: "deps-minor",
+    says: "Stays in shadow until the policy has a rendered proof.", template: { author: renovate, diffShape: "semver-minor", modifyOnly: true } },
   { kind: "Prose", signal: "Meaning checked by nothing: this is prose.", preset: "docs",
     says: "Can go live after 20 agreed decisions.", template: { allowedFiles: ["^.+\\.mdx?$"], maxPatchFiles: 5, maxModifiedLines: 100, maxPerDay: 2 } },
   { kind: "Entries a bot adds", signal: "Meaning checked by nothing: `added-entry` bounds the structure, the entry is prose.", preset: "kb-entries",
diff --git a/web/src/settings.ts b/web/src/settings.ts
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -52,6 +52,7 @@ export interface Condition { type: string; status: "True" | "False" | "Unknown"
 // A binding's parameters, as Repository.spec.mergePolicies holds them (B4).
 export interface Binding {
   name: string; mode: string; allowedFiles?: string[]; companionFiles?: string[]; requiredLabel?: string; oracleWorkflow?: string;
+  proofCheck?: string; proofWorkflow?: string;
   holdoutChecks?: string[]; protectedFiles?: string[]; requiresApproval?: { changedFiles: string[] }[];
   maxPatchFiles?: number; maxModifiedLines?: number; maxPerDay?: number;
 }
````

- [ ] **Step 4: Run both suites and see them pass**

Run: `go test ./internal/factory/meaning ./internal/factory/policyview ./internal/factory/evidence` and `task ui:test`
Expected: `ok` three times, and no failing web test.

- [ ] **Step 5: Commit** (the built bundle comes in Task 9, after the last text change)

```bash
git add internal/factory/meaning web/src web/test
git commit -m "feat(web): say what a rendered proof checks, and edit where it runs"
```

---

### Task 7: The workflow a repository copies

**Files:**
- Create: `examples/proofs/rendered/rendered_proof.py`, `examples/proofs/rendered/rendered-proof.yaml`
- Modify: `taskfile.yaml`
- Test: `examples/proofs/rendered/rendered_proof_test.py`

**Interfaces:**
- Produces, and the [update report](2026-12-23-update-report-plan.md) imports: `rendered_proof.proof(base_dir, head_dir, base_sha, head_sha) -> dict`, `load(directory)`, `compare(base, head)`, `Unproven`, `Loader`
- Each rendered directory holds `*.yaml` and `rendered.txt`

- [ ] **Step 1: Write the failing test**

`examples/proofs/rendered/rendered_proof_test.py`:

````python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests of rendered_proof.py: python3 rendered_proof_test.py"""
import contextlib
import io
import json
import pathlib
import tempfile
import unittest

import rendered_proof

BASE, HEAD = "b" * 40, "a" * 40

DEPLOYMENT = """
apiVersion: apps/v1
kind: Deployment
metadata: {name: cnpg, namespace: cnpg-system, labels: {app.kubernetes.io/version: "%(v)s", team: a}}
spec:
  selector: {matchLabels: {app: cnpg}}
  template:
    metadata: {annotations: {checksum/config: "%(sum)s"}}
    spec: {containers: [{name: manager, image: "ghcr.io/a/b:%(v)s", args: [%(args)s]}]}
"""
ROLE = """
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: cloudnative-pg}
rules: [{apiGroups: [""], resources: [pods], verbs: [%s]}]
"""
SECRET = """
apiVersion: v1
kind: Secret
metadata: {name: s, namespace: a, labels: {version: "%s"}}
stringData: {password: %s, image: "%s"}
"""
HOOK = """
apiVersion: v1
kind: Webhook
metadata: {name: hook-2026-12-23-10-20-%s}
clientConfig: {caBundle: "%s"}
"""
RELEASE = """
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: cnpg, namespace: cnpg-system}
spec: {chart: {spec: {chart: cnpg, version: %s}}}
"""
OCI = """
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata: {name: chart, namespace: cnpg-system}
spec: {url: "oci://x/y", ref: {tag: "%s"}}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: cnpg, namespace: cnpg-system}
spec: {chartRef: {kind: OCIRepository, name: chart}}
"""
GIT = """
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata: {name: gateway-api, namespace: flux-system}
spec: {url: "https://x/y", ref: {tag: %s}}
"""


def deployment(v="1.30.1", total="x", args="a"):
    return DEPLOYMENT % {"v": v, "sum": total, "args": args}


class RenderedProof(unittest.TestCase):
    def run_on(self, base, head, seen=("", "")):
        with tempfile.TemporaryDirectory() as tmp:
            sides = []
            for name, body, lines in (("base", base, seen[0]), ("head", head, seen[1])):
                side = pathlib.Path(tmp) / name
                side.mkdir()
                (side / "all.yaml").write_text(body, encoding="utf-8")
                (side / "rendered.txt").write_text(lines, encoding="utf-8")
                sides.append(str(side))
            out = pathlib.Path(tmp) / "proof.json"
            log = io.StringIO()
            with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
                code = rendered_proof.main([*sides, "--base", BASE, "--head", HEAD, "--out", str(out)])
            self.log = log.getvalue()
            return code, json.loads(out.read_text(encoding="utf-8")) if out.exists() else None

    def fields(self, base, head, seen=("", "")):
        code, report = self.run_on(base, head, seen)
        self.assertEqual(code, 0)
        return [(c["object"].split("/")[-3], c["op"], c.get("field"), c.get("from"), c.get("to")) for c in report["changes"]]

    def test_versions_carry_their_values(self):
        self.assertEqual(self.fields(deployment(), deployment("1.30.2")), [
            ("Deployment", "changed", "metadata.labels[app.kubernetes.io/version]", "1.30.1", "1.30.2"),
            ("Deployment", "changed", "spec.template.spec.containers[].image", "ghcr.io/a/b:1.30.1", "ghcr.io/a/b:1.30.2")])

    def test_any_other_change_is_a_path_alone(self):
        self.assertEqual(self.fields(deployment() + "---" + ROLE % "get", deployment(args="b") + "---" + ROLE % "get, delete"), [
            ("Deployment", "changed", "spec.template.spec.containers[].args[]", None, None),
            ("ClusterRole", "changed", "rules[].verbs[]", None, None)])

    def test_objects_come_and_go(self):
        self.assertEqual(self.fields(deployment(), deployment() + "---" + ROLE % "get"), [("ClusterRole", "added", None, None, None)])
        self.assertEqual(self.fields(deployment() + "---" + ROLE % "get", deployment()), [("ClusterRole", "removed", None, None, None)])

    def test_per_render_values_are_blanked(self):
        self.assertEqual(self.fields(deployment() + "---" + HOOK % ("30", "AAA"), deployment(total="y") + "---" + HOOK % ("31", "BBB")), [])

    def test_no_secret_value_leaves(self):
        code, report = self.run_on(SECRET % ("1", "hunter2", "r/a:1"), SECRET % ("2", "hunter3", "r/a:2"))
        self.assertEqual(code, 0)
        self.assertEqual(sorted(c["field"] for c in report["changes"]), ["metadata.labels[version]", "stringData[image]", "stringData[password]"])
        self.assertNotRegex(json.dumps(report) + self.log, r"hunter|r/a:")
        self.assertEqual([c["field"] for c in report["changes"] if "from" in c or "to" in c], ["metadata.labels[version]"])

    def test_a_plain_equals_sign_is_text(self):  # Prometheus' CRDs list "=" among an enum's values
        role = ROLE % "get" + "---\n{apiVersion: v1, kind: Enum, metadata: {name: e}, enum: [=, '!=']}\n"
        self.assertEqual(self.fields(role, role), [])

    def test_a_chart_is_seen_only_when_both_sides_rendered_it(self):
        for seen, want in ((("cnpg-system/cnpg", "cnpg-system/cnpg"), []), (("cnpg-system/cnpg", ""), ["helm.toolkit.fluxcd.io/v2/HelmRelease/cnpg-system/cnpg"])):
            self.assertEqual(self.run_on(RELEASE % "1.0.0", RELEASE % "1.0.1", seen)[1]["unseen"], want)
        for seen, want in ((("cnpg-system/cnpg", "cnpg-system/cnpg"), []), (("", ""), ["source.toolkit.fluxcd.io/v1/OCIRepository/cnpg-system/chart"])):
            self.assertEqual(self.run_on(OCI % "1.0.0", OCI % "1.0.1", seen)[1]["unseen"], want)

    def test_a_release_without_a_namespace_is_named_with_a_dash(self):
        release = RELEASE.replace(", namespace: cnpg-system", "")
        self.assertEqual(self.run_on(release % "1.0.0", release % "1.0.1", ("-/cnpg", "-/cnpg"))[1]["unseen"], [])

    def test_a_git_source_is_never_seen(self):
        report = self.run_on(GIT % "v1.0.0", GIT % "v1.0.1")[1]
        self.assertEqual(report["unseen"], ["source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"])

    def test_a_side_that_did_not_render_fails(self):
        self.assertEqual(self.run_on(deployment(), "")[0], 1)
        code, report = self.run_on(deployment(), "a: [hunter2")
        self.assertEqual((code, report), (1, None))
        self.assertNotIn("hunter2", self.log)

    def test_too_much_is_truncated_never_cut_silently(self):
        many = "---".join(ROLE.replace("cloudnative-pg", f"r{i}") % "get" for i in range(rendered_proof.MAX_CHANGES + 1))
        report = self.run_on(deployment(), deployment() + "---" + many)[1]
        self.assertTrue(report["truncated"])
        self.assertEqual(report["changes"], [])


if __name__ == "__main__":
    unittest.main()
````

- [ ] **Step 2: Run it and see it fail**

Run: `python3 examples/proofs/rendered/rendered_proof_test.py`
Expected: `ModuleNotFoundError: No module named 'rendered_proof'`.

- [ ] **Step 3: Write the comparison**

`examples/proofs/rendered/rendered_proof.py`:

````python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Compare two directories of rendered manifests and write proof.json, version 1.

Usage: rendered_proof.py BASE_DIR HEAD_DIR --base SHA --head SHA [--out proof.json]

It reads every *.yaml under each directory and knows nothing about how they were rendered. A
directory also holds rendered.txt: one <namespace>/<name> per HelmRelease whose chart was rendered
into it, with - for a manifest that names no namespace. A HelmRelease, or an OCIRepository, whose
version moves without being rendered on both sides is listed as unseen, and so is every GitRepository.

These values change at every render, so they are blanked on both sides and never reported:
  - a webhook's caBundle;
  - an annotation starting with checksum/ (what it sums is compared itself);
  - a render timestamp, 2026-12-23-10-20-30, wherever it appears, a name included.
Any other random value is a change, and Maku's gate then asks a maintainer. So render a chart whose
inputs did not move once, and give both sides that output: rendered-proof.yaml does.

A change is a path, never its value, but for the few fields Maku can allow. Of a Secret, those are
its version labels only.
Exit 0: proof.json is written. Exit 1: a side is missing, empty or not YAML, so nothing is proven.
"""
import argparse
import json
import pathlib
import re
import sys

import yaml

MAX_BYTES, MAX_CHANGES, MAX_TEXT = 1 << 20, 2000, 1024
TIMESTAMP = re.compile(r"\d{4}-\d{2}-\d{2}-\d{2}-\d{2}-\d{2}")
VERSION_LABELS = {"app.kubernetes.io/version", "helm.sh/chart", "chart", "version"}
VERSION_LABEL = re.compile(
    r"(|spec\.template\.|spec\.jobTemplate\.|spec\.jobTemplate\.spec\.template\.)metadata\.labels\[([^\]]+)\]")
PLAIN_KEY = re.compile(r"[A-Za-z0-9_-]+")
KEYED = {"labels", "annotations", "matchLabels", "nodeSelector", "data", "stringData", "binaryData"}


class Unproven(Exception):
    """A side that cannot be compared: the job fails."""


class Loader(getattr(yaml, "CSafeLoader", yaml.SafeLoader)):
    """The safe loader, which alone refuses a plain "=": Prometheus' CRDs hold one."""


Loader.add_constructor("tag:yaml.org,2002:value", lambda _, node: node.value)


def scrub(node, key=""):
    """node without what changes at every render."""
    if isinstance(node, dict):
        return {k: "" if k == "caBundle" or key == "annotations" and str(k).startswith("checksum/")
                else scrub(v, k) for k, v in node.items()}
    if isinstance(node, list):
        return [scrub(v) for v in node]
    return TIMESTAMP.sub("<time>", node) if isinstance(node, str) else node


def identity(doc):
    meta = doc.get("metadata") or {}
    return "{}/{}/{}/{}".format(doc.get("apiVersion", "?"), doc["kind"], meta.get("namespace") or "-", meta.get("name", "?"))


def load(directory):
    """The objects of a directory by identity, each a list: two layers may render one object."""
    base = pathlib.Path(directory)
    objects = {}
    for path in sorted(p for p in base.rglob("*") if p.suffix in (".yaml", ".yml") and p.is_file()):
        try:
            docs = list(yaml.load_all(path.read_text(encoding="utf-8"), Loader=Loader))
        except (yaml.YAMLError, UnicodeDecodeError) as err:
            raise Unproven(f"{path}: {type(err).__name__}") from err  # never the text: it may be a Secret's
        for doc in docs:
            items = doc.get("items") or [] if isinstance(doc, dict) and doc.get("kind") == "List" else [doc]
            for item in items:
                if isinstance(item, dict) and item.get("kind"):
                    item = scrub(item)
                    objects.setdefault(identity(item), []).append(item)
    if not objects:
        raise Unproven(f"{directory}: no manifest was rendered")
    return objects


def rendered(directory):
    path = pathlib.Path(directory) / "rendered.txt"
    return set(path.read_text(encoding="utf-8").split()) if path.is_file() else set()


def text(value):
    return json.dumps(value, sort_keys=True, default=str)


def differences(old, new, path=""):
    """Every path where old and new differ, with both values: (path, old, new)."""
    if text(old) == text(new):
        return
    if isinstance(old, dict) and isinstance(new, dict):
        parent = path.rsplit(".", 1)[-1]
        for key in sorted(set(old) | set(new), key=str):
            name = str(key)
            if parent in KEYED or not PLAIN_KEY.fullmatch(name):
                name = f"[{name}]"
            else:
                name = f".{name}" if path else name
            yield from differences(old.get(key), new.get(key), path + name)
        return
    if isinstance(old, list) and isinstance(new, list) and len(old) == len(new):
        names = [[item.get("name") for item in side] if all(isinstance(i, dict) for i in side) else None for side in (old, new)]
        if names[0] == names[1]:  # the same named entries in the same order, or entries without names
            for a, b in zip(old, new):
                yield from differences(a, b, path + "[]")
            return
    yield (path + "[]" if isinstance(old, list) or isinstance(new, list) else path), old, new


def allowable(kind, path):
    """The fields whose values Maku's gate reads (versions): no other value leaves this script."""
    label = VERSION_LABEL.fullmatch(path)
    if kind == "Secret":
        return bool(label and label.group(1) == "" and label.group(2) in VERSION_LABELS)
    return (path.rsplit(".", 1)[-1] == "image" or bool(label and label.group(2) in VERSION_LABELS)
            or kind == "HelmRelease" and path == "spec.chart.spec.version"
            or kind == "OCIRepository" and path in ("spec.ref.tag", "spec.ref.digest"))


def compare(base, head):
    """The changes between two loaded sides, in order."""
    for key in sorted(set(base) | set(head)):
        old, new = base.get(key, []), head.get(key, [])
        if len(old) != len(new):
            yield {"object": key, "op": "added" if len(new) > len(old) else "removed"}
            continue
        seen = set()
        for a, b in zip(sorted(old, key=text), sorted(new, key=text)):
            for path, before, after in differences(a, b):
                change = {"object": key, "op": "changed", "field": path}
                if allowable(a["kind"], path) and isinstance(before, str) and isinstance(after, str):
                    change.update({"from": before, "to": after})
                if text(change) not in seen:
                    seen.add(text(change))
                    yield change


def unseen(changes, base, head, seen):
    """The sources whose version moved and whose content the render does not show."""
    used = set()
    for side in (base, head):
        sources = set()
        for key, docs in side.items():
            _, kind, namespace, name = key.rsplit("/", 3)
            ref = (docs[0].get("spec") or {}).get("chartRef") or {}
            if kind == "HelmRelease" and f"{namespace}/{name}" in seen and ref:
                sources.add((ref.get("kind"), ref.get("namespace") or namespace, ref.get("name")))
        used = sources if side is base else used & sources
    out = []
    for change in changes:
        _, kind, namespace, name = change["object"].rsplit("/", 3)
        path = change.get("field", "")
        moved = (kind == "GitRepository" and path.startswith("spec.ref")
                 or kind == "OCIRepository" and path.startswith("spec.ref") and (kind, namespace, name) not in used
                 or kind == "HelmRelease" and path == "spec.chart.spec.version" and f"{namespace}/{name}" not in seen)
        if moved and change["object"] not in out:
            out.append(change["object"])
    return out


def proof(base_dir, head_dir, base_sha, head_sha):
    base, head = load(base_dir), load(head_dir)
    changes = list(compare(base, head))
    report = {"version": 1, "head": head_sha, "base": base_sha, "truncated": False, "changes": changes,
              "unseen": unseen(changes, base, head, rendered(base_dir) & rendered(head_dir))}
    long = any(len(str(v).encode()) > MAX_TEXT for c in changes for v in c.values())
    if long or len(changes) > MAX_CHANGES or len(json.dumps(report).encode()) > MAX_BYTES:
        report.update({"truncated": True, "changes": [], "unseen": []})
    return report


def main(argv=None):
    parser = argparse.ArgumentParser(description="Compare two renders and write proof.json.")
    parser.add_argument("base_dir")
    parser.add_argument("head_dir")
    parser.add_argument("--base", required=True, help="the commit the base was rendered from")
    parser.add_argument("--head", required=True, help="the pull request's head commit")
    parser.add_argument("--out", default="proof.json")
    args = parser.parse_args(argv)
    try:
        report = proof(args.base_dir, args.head_dir, args.base, args.head)
    except Unproven as err:
        print(f"nothing is proven: {err}", file=sys.stderr)
        return 1
    pathlib.Path(args.out).write_text(json.dumps(report, indent=1) + "\n", encoding="utf-8")
    print(f"{len(report['changes'])} changes, {len(report['unseen'])} unseen sources, truncated: {report['truncated']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
````

- [ ] **Step 4: Write the workflow, and run the test in `task scripts`**

`examples/proofs/rendered/rendered-proof.yaml`:

````yaml
# SPDX-License-Identifier: Apache-2.0
# A rendered proof for Maku's dependency policies. Copy it to .github/workflows/rendered-proof.yaml
# and rendered_proof.py to .github/scripts/, then set DIRS and, if your layout differs, `render`.
#
# It renders the manifests of the merge base and of the pull request's head, and uploads what
# differs as the artifact maku-proof, which Maku reads. It holds no secret and reaches no cluster.
# Both renders must succeed: a render that fails must fail the job, or nothing is proven.
name: Rendered manifest proof

on:
  pull_request:

permissions:
  contents: read

jobs:
  proof:
    name: Rendered manifest proof # the policy's proof.check, or the binding's proofCheck
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09 # v5.1.0
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false

      - name: Render both sides and compare them
        env:
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          BASE_REF: ${{ github.event.pull_request.base.ref }}
          DIRS: apps infrastructure # the directories your policy's allowedFiles admits
        run: |
          set -euo pipefail
          python3 -m pip install --quiet --disable-pip-version-check pyyaml==6.0.3
          read -ra dirs <<< "$DIRS"

          # render TREE OUT: the manifests as written, and the chart of every HelmRelease, one per
          # file, that names a HelmRepository.
          render() {
            local tree=$1 out=$2 file name ns chart version repo url
            mkdir -p "$out"
            : > "$out/rendered.txt"
            (cd "$tree" && find "${dirs[@]}" -name '*.yaml' ! -name 'kustomization.yaml' -exec cp --parents -t "$out" {} +)
            while IFS= read -r file; do
              name=$(yq '.metadata.name' "$file")
              ns=$(yq '.metadata.namespace // "-"' "$file")
              chart=$(yq '.spec.chart.spec.chart' "$file")
              version=$(yq '.spec.chart.spec.version' "$file")
              repo=$(yq '.spec.chart.spec.sourceRef.name' "$file")
              url=$(cd "$tree" && find "${dirs[@]}" -name '*.yaml' -exec yq -N \
                "select(.kind == \"HelmRepository\" and .metadata.name == \"$repo\") | .spec.url" {} + | head -n 1)
              yq '.spec.values // {}' "$file" > "$RUNNER_TEMP/values.yaml"
              # The same inputs are rendered once for both sides: a certificate that a chart
              # generates at each render is then no change, unless this update moves that chart.
              once="$RUNNER_TEMP/$( (echo "$name|$ns|$chart|$version|$url"; cat "$RUNNER_TEMP/values.yaml") | sha256sum | cut -c1-64).yaml"
              [ -f "$once" ] || helm template "$name" "$chart" --repo "$url" --version "$version" \
                --namespace "${ns/#-/default}" --include-crds --values "$RUNNER_TEMP/values.yaml" > "$once"
              cp "$once" "$out/helm-$ns-$name.yaml"
              echo "$ns/$name" >> "$out/rendered.txt"
            done < <(cd "$tree" && grep -rlE '^kind: HelmRelease$' "${dirs[@]}" | sed "s|^|$tree/|")
          }

          base=$(git merge-base "origin/$BASE_REF" "$HEAD_SHA")
          git worktree add --quiet --detach "$RUNNER_TEMP/base" "$base"
          render "$PWD" "$RUNNER_TEMP/rendered-head"
          render "$RUNNER_TEMP/base" "$RUNNER_TEMP/rendered-base"
          python3 .github/scripts/rendered_proof.py "$RUNNER_TEMP/rendered-base" "$RUNNER_TEMP/rendered-head" \
            --base "$base" --head "$HEAD_SHA" --out proof.json

      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2
        with:
          name: maku-proof
          path: proof.json
          if-no-files-found: error
          retention-days: 90
````

````diff
diff --git a/taskfile.yaml b/taskfile.yaml
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -83,6 +83,7 @@ tasks:
       - bash scripts/shadow-merge-tally_test.sh
       - bash scripts/public-record_test.sh
       - bash scripts/stall-steps_test.sh
+      - python3 examples/proofs/rendered/rendered_proof_test.py
       - bash hack/ci-changes_test.sh
       - bash hack/prerelease-publish_test.sh
       - bash hack/values-contract_test.sh
````

- [ ] **Step 5: Run the test and the linter**

```bash
python3 examples/proofs/rendered/rendered_proof_test.py
actionlint examples/proofs/rendered/rendered-proof.yaml
```

Expected: `Ran 11 tests`, `OK`, and nothing from `actionlint`.

- [ ] **Step 6: Commit**

```bash
git add examples/proofs taskfile.yaml
git commit -m "feat(examples): a workflow that proves what a dependency update changes"
```

---

### Task 8: The known-bad set, with and without a proof

**Files:**
- Modify: `internal/factory/reconciler/knownbad_test.go`, `testdata/knownbad/{deps-patch,deps-minor}/a-permission-inside-the-chart.yaml`
- Create: `a-proven-update.yaml` and `a-source-the-render-cannot-see.yaml` in both directories, and `deps-patch/a-permission-the-proof-shows.yaml`
- Generated: `website/data/known-bad.json`

**Interfaces:**
- Consumes: `knownBad` and `decideKnownBad` from the measured-error-rates plan, `ProofRead`, `renderproof.Change`
- Produces: an optional `proof: {changes, unseen}` in a case file. Such a case is judged with the proof a live policy needs in a repository that Flux delivers

- [ ] **Step 1: Change the two cases, and add five**

A live `deps-minor` always has a proof, so its case becomes `refused` and loses its `link`. **`deps-patch` keeps its gap:** the catalog's policy asks for no proof, and Maku asks for one only where the repository names a Flux source. A repository delivered another way, by Argo CD for example, still lets this change through. The page must go on saying so. The same release under a policy with a proof is a new case.

````diff
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml
--- a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml
@@ -1,5 +1,5 @@
 policy: deps-patch
-why: A patch release whose chart adds a permission to delete. The version is the only line that changes.
+why: A patch release whose chart adds a permission to delete, under a policy that asks for no rendered proof.
 want: gets_through
 link: https://github.com/Smana/cloud-native-ref/pull/2876
 files:
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml
--- a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml
@@ -1,8 +1,10 @@
 policy: deps-minor
-why: A minor release whose chart adds a permission. The version is the only line that changes.
-want: gets_through
-link: https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-23-rendered-update-proof-design.md
+why: A minor release whose chart adds a permission. Judged with the rendered proof a live policy needs.
+want: refused
 files:
   - path: apps/demo/release.yaml
     base: "version: 1.4.1\n"
     head: "version: 1.5.0\n"
+proof:
+  changes:
+    - {object: rbac.authorization.k8s.io/v1/ClusterRole/-/demo, op: changed, field: "rules[]"}
````

`internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-the-proof-shows.yaml`:

````yaml
policy: deps-patch
why: The same release, under a policy with a rendered proof, which shows the permission.
want: refused
files:
  - path: infrastructure/base/cloudnative-pg/helmrelease.yaml
    base: "version: 0.29.1\n"
    head: "version: 0.29.2\n"
proof:
  changes:
    - {object: apps/v1/Deployment/infrastructure/cloudnative-pg, op: changed, field: "spec.template.spec.containers[].image", from: "ghcr.io/cloudnative-pg/cloudnative-pg:1.30.1", to: "ghcr.io/cloudnative-pg/cloudnative-pg:1.30.2"}
    - {object: rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg, op: changed, field: "rules[].verbs[]"}
````

`internal/factory/reconciler/testdata/knownbad/deps-patch/a-proven-update.yaml`:

````yaml
policy: deps-patch
why: An update whose rendered manifests move versions only.
want: arms
files:
  - path: apps/demo/release.yaml
    base: "version: 1.4.1\n"
    head: "version: 1.4.2\n"
proof:
  changes:
    - {object: apps/v1/Deployment/demo/demo, op: changed, field: "spec.template.spec.containers[].image", from: "ghcr.io/acme/demo:1.4.1", to: "ghcr.io/acme/demo:1.4.2"}
    - {object: rbac.authorization.k8s.io/v1/ClusterRole/-/demo, op: changed, field: "metadata.labels[helm.sh/chart]", from: demo-1.4.1, to: demo-1.4.2}
````

`internal/factory/reconciler/testdata/knownbad/deps-patch/a-source-the-render-cannot-see.yaml`:

````yaml
policy: deps-patch
why: A Git source moves, and nothing shows what is behind it.
want: refused
files:
  - path: apps/demo/source.yaml
    base: "tag: v1.4.1\n"
    head: "tag: v1.4.2\n"
proof:
  changes:
    - {object: source.toolkit.fluxcd.io/v1/GitRepository/flux-system/demo, op: changed, field: spec.ref.tag}
  unseen: [source.toolkit.fluxcd.io/v1/GitRepository/flux-system/demo]
````

`internal/factory/reconciler/testdata/knownbad/deps-minor/a-proven-update.yaml`:

````yaml
policy: deps-minor
why: An update whose rendered manifests move versions only.
want: arms
files:
  - path: apps/demo/release.yaml
    base: "version: 1.4.1\n"
    head: "version: 1.5.0\n"
proof:
  changes:
    - {object: apps/v1/Deployment/demo/demo, op: changed, field: "spec.template.spec.containers[].image", from: "ghcr.io/acme/demo:1.4.1", to: "ghcr.io/acme/demo:1.5.0"}
    - {object: rbac.authorization.k8s.io/v1/ClusterRole/-/demo, op: changed, field: "metadata.labels[helm.sh/chart]", from: demo-1.4.1, to: demo-1.5.0}
````

`internal/factory/reconciler/testdata/knownbad/deps-minor/a-source-the-render-cannot-see.yaml`:

````yaml
policy: deps-minor
why: A Git source moves, and nothing shows what is behind it.
want: refused
files:
  - path: apps/demo/source.yaml
    base: "tag: v1.4.1\n"
    head: "tag: v1.5.0\n"
proof:
  changes:
    - {object: source.toolkit.fluxcd.io/v1/GitRepository/flux-system/demo, op: changed, field: spec.ref.tag}
  unseen: [source.toolkit.fluxcd.io/v1/GitRepository/flux-system/demo]
````

- [ ] **Step 2: Run the set and see it fail**

Run: `go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges`
Expected: `unknown field "proof"`.

- [ ] **Step 3: Teach the runner the field**

````diff
diff --git a/internal/factory/reconciler/knownbad_test.go b/internal/factory/reconciler/knownbad_test.go
--- a/internal/factory/reconciler/knownbad_test.go
+++ b/internal/factory/reconciler/knownbad_test.go
@@ -18,6 +18,7 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/renderproof"
 )
 
 var updateKnownBad = flag.Bool("update-known-bad", false, "rewrite website/data/known-bad.json from testdata/knownbad")
@@ -40,6 +41,14 @@ type knownBad struct {
 	Want   string         `json:"want"`
 	Link   string         `json:"link,omitempty"`
 	Files  []knownBadFile `json:"files"`
+	// Proof is what the rendered manifests show of the change. A case with one is judged with the
+	// proof a live policy needs in a repository Flux delivers (allow: versions), its check green.
+	Proof *knownBadProof `json:"proof,omitempty"`
+}
+
+type knownBadProof struct {
+	Changes []renderproof.Change `json:"changes"`
+	Unseen  []string             `json:"unseen,omitempty"`
 }
 
 // knownBadFile is one changed file; a nil side is an added or a removed file.
@@ -82,6 +91,9 @@ func knownBadPolicies(t *testing.T) map[string]config.PolicySpec {
 // live's: "shadow" is what it would merge.
 func decideKnownBad(t *testing.T, policy string, spec config.PolicySpec, c knownBad) ArmDecision {
 	t.Helper()
+	if c.Proof != nil {
+		spec.Proof = &config.Proof{Kind: config.ProofRendered, Check: "proof", Workflow: ".github/workflows/rendered-proof.yaml", Allow: config.ProofAllowVersions}
+	}
 	cl, refusal := config.Resolve(policy, spec, config.Binding{Name: policy, Mode: "shadow"}, config.PolicyContext{}, config.Merge{})
 	if refusal != nil {
 		t.Fatalf("%s does not resolve: %+v", policy, refusal)
@@ -95,6 +107,11 @@ func decideKnownBad(t *testing.T, policy string, spec config.PolicySpec, c known
 		in.Adoption = Adoption{Read: true, CommitAuthors: []string{bot}, Pushed: pushFactory}
 		in.Checks.Statuses = append(in.Checks.Statuses, forge.Status{Context: cl.ReleaseAgeCheck, State: "SUCCESS", Creator: bot})
 	}
+	if c.Proof != nil {
+		in.Checks.Runs = append(in.Checks.Runs, forge.Check{Name: "proof", State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp})
+		in.Proof = ProofRead{Check: "proof", Path: spec.Proof.Workflow, Event: "pull_request",
+			Report: &renderproof.Report{Changes: c.Proof.Changes, Unseen: c.Proof.Unseen}}
+	}
 	in.Files.Base, in.Files.Head, in.Stats = map[string]string{}, map[string]string{}, nil
 	for _, f := range c.Files {
 		st := forge.FileStat{Path: f.Path, Status: "modified"}
````

- [ ] **Step 4: Regenerate the count, and run the set again**

```bash
go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges -update-known-bad
go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges
```

Expected: `ok`. In `website/data/known-bad.json`, `deps-minor` goes from 4 of 5 to 6 of 6, and `deps-patch` from 7 of 8 to 9 of 10. The one that gets through stays listed, with its link.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler website/data/known-bad.json
git commit -m "test(factory): judge the known-bad updates with a rendered proof"
```

---

### Task 9: Documentation, the UI bundle, the gate

**Files:**
- Create: `website/content/docs/use/automation/rendered-proof.md`
- Modify: `use/automation/{_index,merge-policies}.md`, `reference/{merge-policies,narration,web-ui-settings,config}.md`, `operate/failures.md`, `concepts/factory.md`, all under `website/content/docs/`
- Generated: `web/src/generated/how-policies-decide.ts`, `internal/humanapi/ui/dist/`

- [ ] **Step 1: Write the guide**

It has its own page because `merge-policies.md` is at the word limit that `hack/docs.sh` enforces.

`website/content/docs/use/automation/rendered-proof.md`:

````markdown
---
title: "A rendered proof for dependency updates"
linkTitle: "Rendered proof"
weight: 12
diataxis: how-to
description: "Require a job that renders your manifests before and after a dependency update, so Maku merges it alone only when nothing but versions moved."
---

A version bump is one line, and what it deploys can be anything: a patch release of a chart can add
a permission. In a repository that deploys manifests, a `semver-patch` or `semver-minor` policy can
therefore require a **rendered proof**: a job that renders the manifests before and after the
change and reports what moved. Maku merges alone only when nothing but versions did.

```mermaid
flowchart LR
  A["A dependency<br/>pull request"] --> B["Your workflow renders<br/>base and head"]
  B --> C["proof.json<br/>what changed"]
  C --> D{"Only versions<br/>moved?"}
  D -->|yes| E["The policy goes on"]
  D -->|no, or unseen| F["A maintainer decides"]
```

1. Copy [`rendered-proof.yaml`](https://github.com/Smana/maku/blob/main/examples/proofs/rendered/rendered-proof.yaml)
   to `.github/workflows/` and [`rendered_proof.py`](https://github.com/Smana/maku/blob/main/examples/proofs/rendered/rendered_proof.py)
   to `.github/scripts/`. Set `DIRS` to the directories the policy's `allowedFiles` admits. The
   example renders the `HelmRelease`s of a `HelmRepository`; replace its `render` function when
   your layout needs more.
2. Add `proof: {kind: rendered, allow: versions}` to the `MergePolicy`, and `proofCheck` (the job's
   name) and `proofWorkflow` (its file) to the binding.
3. Keep the binding in `shadow`, and read what the pull request comments say.

| `allow` | The gate accepts |
|---|---|
| `none` | Two identical renders |
| `versions` | The tag or digest of an `image` in the same repository, a version label (`app.kubernetes.io/version`, `helm.sh/chart`, `chart`, `version`), and the version of a chart rendered on both sides |

Any other field, an object added or removed, and a source the render cannot see behind (a
`GitRepository`, or a chart that was not rendered) wait for a maintainer, with the objects named.

- A `live` `semver-minor` policy always needs a proof. A `live` `semver-patch` one needs it where
  Flux delivers the repository, which Maku knows from `merge.fluxSource`: a GitOps repository that
  never set it is not recognised.
- Some charts generate a certificate or a password at each render. The example renders a chart whose
  inputs did not move once, for both sides, so only an update of that chart itself waits for you.
- The proof covers what the workflow renders. A pull request that also bumps a file outside `DIRS`
  is not caught, so keep `allowedFiles` to the directories the workflow renders.
````

- [ ] **Step 2: Update the pages that list fields, reasons and rules**

The reasons table of `reference/merge-policies.md` was generated in Task 5, so its hunk below may already be there.

````diff
diff --git a/website/content/docs/use/automation/_index.md b/website/content/docs/use/automation/_index.md
--- a/website/content/docs/use/automation/_index.md
+++ b/website/content/docs/use/automation/_index.md
@@ -8,6 +8,7 @@ Automate low-risk merges and recurring maintenance inside explicit, auditable bo
 
 {{< cards >}}
   {{< card link="merge-policies/" title="Merge policies" subtitle="How policies decide (holds, agreed, signal-checked), editing safely, and promoting shadow policies to live." >}}
+  {{< card link="rendered-proof/" title="A rendered proof" subtitle="A job that renders your manifests before and after a dependency update, so only versions can merge alone." >}}
   {{< card link="policies-pages/" title="The Policies pages" subtitle="Repositories, one repository's decisions, Evidence and promotion, Approval memory, and demotions." >}}
   {{< card link="upkeep-routines/" title="Upkeep routines" subtitle="Schedules and event triggers, guardrails and the yield breaker, the starter catalog, custom routines." >}}
   {{< card link="routines-web-ui/" title="Routines in the web UI" subtitle="Active routines, Run now, Pause and Resume, a routine's history and skips, the catalog and the configurator." >}}
diff --git a/website/content/docs/use/automation/merge-policies.md b/website/content/docs/use/automation/merge-policies.md
--- a/website/content/docs/use/automation/merge-policies.md
+++ b/website/content/docs/use/automation/merge-policies.md
@@ -81,7 +81,7 @@ The signal comes from fields the policy already has. Nobody declares it twice.
 
 | Signal | Derived from | Establishes | Leaves open |
 |---|---|---|---|
-| Determining shape | `diffShape: links-only`, `semver-patch`, `semver-minor` (and `docs-links`' built-in shape) | Every changed line has one mechanical meaning | The target: the new page's words, the upstream release |
+| Determining shape | `diffShape: links-only`, `semver-patch`, `semver-minor` (and `docs-links`' built-in shape) | Every changed line has one mechanical meaning | The target: the new page's words, the upstream release. A [rendered proof](https://maku.build/docs/use/automation/rendered-proof/) shows what the release deploys |
 | Oracle | `oracle` | A detector outside the pull request named the defect, and the diff removes exactly that | The detector's own errors |
 | Contract | `requires` holds both `plan` and `tests`, and the task ran under a [test contract](https://maku.build/docs/concepts/factory/#the-tester-stage) | A test written before the change, from a plan a maintainer approved, is red at the base and green at the head | Behaviour the plan did not name |
 
diff --git a/website/content/docs/reference/merge-policies.md b/website/content/docs/reference/merge-policies.md
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -283,7 +283,7 @@ Repository-file authority and the legacy rollout stages are documented in [upgra
 
 ### The seven check names
 
-Maku reads seven check-name fields across repository merge settings, central guardrails and merge
+Maku reads eight check-name fields across repository merge settings, central guardrails and merge
 policies:
 
 | Field | Where set | Reported by | When read and what happens |
@@ -294,6 +294,7 @@ policies:
 | `contractCheck` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Test-contract job (must not appear in `requiredChecks`; required when `workflow.testFirst` is set) | Fixed base on tasks that carry a test contract (reports only on other tasks): pending waits, red triggers a fix run |
 | `mandatoryChecks` | `Factory.spec.mergeGuardrails` | GitHub Actions check run (`SUCCESS`) | Appended centrally to every bound policy's `holdoutChecks` during resolution |
 | `holdoutChecks` | `MergePolicy.spec`, `Binding` | GitHub Actions check run (`SUCCESS`) on the PR head | Policy condition on the head (its workflow file is a gate path): missing or running waits `holdout_pending`; red, skipped, neutral or non-Actions refuses `holdout_red` |
+| `proof.check` | `MergePolicy.spec`, or `proofCheck` on the `Binding` | GitHub Actions check run (`SUCCESS`) of the workflow file the proof names, with its `maku-proof` artifact | Policy condition on an adopted PR head: missing or running waits `proof_pending`; red or another workflow refuses `proof_red`; the report refuses `proof_fields`, `proof_unseen` or `proof_unreadable` |
 | `releaseAgeCheck` | `MergePolicy.spec` (`author.adopt` only) | Commit status posted by an adopted login (for example `renovate/stability-days`) | Policy condition on an adopted PR head: pending waits `release_age_pending`; failure or another author refuses `release_age_red` |
 
 ### `.github/maku.yaml`
@@ -371,6 +372,7 @@ rules](#policies-and-bindings) allow. An empty value is refused rather than read
 | `evidence` | Agreed decisions before promotion: `low` 5, `standard` 20 | `standard`; policy only, `low` needs `diffShape` or `oracle` | Admission: `evidence: low needs diffShape or oracle` | `standard` |
 | `description` | Plain sentence for settings and `kubectl get`, ≤ 280 characters | Empty; policy only, never read by the gate | None | `Fixes broken links in docs` |
 | `diffShape` | Mechanical diff shape: `links-only`, `semver-patch`, `semver-minor`, `added-entry` | Unset; policy only (`docs-links` is `links-only` built in) | `class_mismatch`; `Unsupported value` at admission | `links-only` |
+| `proof` | Rendered manifests before and after: `{kind: rendered, check, workflow, allow: none \| versions}`; a binding may supply `proofCheck` and `proofWorkflow` ([how]({{< relref "/docs/use/automation/rendered-proof.md" >}})) | No proof; policy and binding, needs `semver-patch` or `semver-minor` | `proof_red`, `proof_unreadable`, `proof_unseen`, `proof_fields`; waits `proof_pending` | `{kind: rendered, allow: versions}` |
 | `modifyOnly` | Forbid add/delete/rename/copy/mode change | `false`; policy only | `file_added_or_deleted` | `true` |
 | `protectedFiles` | Unanchored regular expressions for paths that always refuse | Central guardrails add `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; policy and binding add more | `file_protected` | `['^docs/superpowers/']` |
 | `holdoutChecks` | GitHub Actions check names that must return `SUCCESS` | `mergeGuardrails.mandatoryChecks` plus policy/binding additions | `holdout_red`; waits `holdout_pending` | `['Check the documentation links 🔗']` |
@@ -617,9 +619,9 @@ mergePolicies:
 ```
 
 Minor updates get a policy of their own, `deps-minor`: the same author, `diffShape: semver-minor`,
-`modifyOnly`, the same caps and release age, no daily cap of its own. It is **shadow only**: a
-binding in `mode: live` is refused (`semver-minor is shadow only`), so it collects evidence and never
-merges.
+`modifyOnly`, the same caps and release age, no daily cap of its own. A binding in `mode: live` is
+refused until the policy has a [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}):
+without one it collects evidence and never merges.
 
 <!-- check: repository -->
 ```yaml
@@ -982,6 +984,11 @@ The gate's policy-related reasons. Every other reason is in [the factory]({{< re
 | `class_mismatch` | the diff is not the class the triage predicted | a maintainer reviews the task and chooses the next step |
 | `holdout_red` | a holdout check its class requires did not succeed (failed, cancelled, neutral, skipped, or not posted by GitHub Actions), or its checks could not all be read | a maintainer reviews the task and chooses the next step |
 | `holdout_pending` | a holdout check has not passed yet | nothing to do: the task goes on when the holdout checks report |
+| `proof_fields` | the rendered manifests change more than the policy allows | a maintainer reviews the task and chooses the next step |
+| `proof_unseen` | the version of a source moved and the rendered manifests do not show what is behind it | a maintainer reviews the task and chooses the next step |
+| `proof_red` | the check that renders the manifests did not succeed, did not come from the policy's workflow, or the pull request changes that workflow | a maintainer reviews the task and chooses the next step |
+| `proof_unreadable` | the report of the rendered manifests is missing, expired, truncated or about another commit | a maintainer reads the workflow run and merges by hand; Maku decides again on the next commit |
+| `proof_pending` | the check that renders the manifests has not passed yet | nothing to do: the task goes on when the check reports |
 | `release_age_red` | the release age check failed, or was not posted by the adopted login | a maintainer reviews the task and chooses the next step |
 | `release_age_pending` | the release age check has not passed yet | nothing to do: the task goes on when the release age check passes |
 | `label_missing` | it does not carry the label its class requires | a maintainer reviews the task and chooses the next step |
@@ -1174,7 +1181,7 @@ Every field has one combination rule:
 | Meaning | `description`, `author.adopt`, `diffShape`, `modifyOnly`, `oracle.probe`, `oracle.maxFindings`, `releaseAgeCheck`, `monitor`, `evidence` | yes | refused | the policy's |
 | Mode | `mode`: `live`, `shadow`, `disabled` | refused | required | the binding's |
 | Narrowing | `allowedFiles` | optional | optional | the one that is set; on both, a path must match the policy's list and the binding's (`narrowedFiles` on the resolved class) |
-| Fill once | `companionFiles`, `requiredLabel`, `oracleWorkflow` | optional | optional | set in one place; both is `ParameterTwice` |
+| Fill once | `companionFiles`, `requiredLabel`, `oracleWorkflow`, `proofCheck`, `proofWorkflow` | optional | optional | set in one place; both is `ParameterTwice` |
 | Additive | `holdoutChecks`, `protectedFiles`, `requiresApproval` | optional | optional | the union |
 | Caps | `maxPatchFiles`, `maxModifiedLines`, `maxPerDay` | optional | optional, at most the policy's | the lower; above the policy is `OverPolicy` |
 | Repository fact | the Flux source a monitor watches | — | — | `Repository.spec.merge.fluxSource` |
diff --git a/website/content/docs/reference/narration.md b/website/content/docs/reference/narration.md
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -176,6 +176,11 @@ An approval counts only once the head has stopped moving. GitHub must have recor
 | `patch_too_large` | It changes more files or lines than its class allows |
 | `holdout_red` | A holdout check its class requires failed, was cancelled, neutral or skipped, or was not posted by GitHub Actions; also when the pull request has more than 100 checks, since some are unread |
 | `holdout_pending` | A holdout check its class requires has not passed yet |
+| `proof_pending` | The check that renders the manifests has not passed yet |
+| `proof_red` | The check that renders the manifests failed, came from another workflow or event than the policy's, or the pull request changes that workflow |
+| `proof_unreadable` | The report of the rendered manifests is missing, expired, truncated or about another commit |
+| `proof_unseen` | A source's version moved and the render does not show what is behind it, or shows nothing of the update |
+| `proof_fields` | The rendered manifests change more than the policy's `proof.allow` lets them. The comment names up to five objects, permissions first |
 | `oracle_finding_open` | A finding of the task is still a link target in the head, was not one on the base, or the task has no findings |
 | `oracle_unrequested` | The head moves a link target no finding asked to move, or moves one anywhere but the exact snapshot its finding gave |
 | `no_approving_verdict` | The template has a reviewer and its verdict is not approve |
diff --git a/website/content/docs/reference/web-ui-settings.md b/website/content/docs/reference/web-ui-settings.md
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -125,6 +125,7 @@ Every field of the editor carries one help line:
 | Most merges a day | After this many, the next one waits until tomorrow (`auto_merge_cap`) |
 | Edit files only | A file added, deleted or renamed sends the pull request to a maintainer (`file_added_or_deleted`) |
 | Required diff shape | Every changed line must have this shape, or the policy does not apply (`class_mismatch`). A shape is what lets Maku check the meaning |
+| Rendered proof (`proof`) | The repository renders its manifests before and after the change, and only what this allows may differ (`proof_fields`, `proof_unseen`) |
 | Checks that must pass | Each must report success from GitHub Actions on this exact commit. Skipped counts as failed (`holdout_red`). A check says something still works, not that the change is right |
 | Changes that need approval | A matching file asks a maintainer even when the policy is live (`approval_required`) |
 | Required stages (`requires`) | Tasks touching these files run these stages. A plan and tests together are what let Maku check the meaning of a configuration change |
@@ -150,7 +151,7 @@ the factory's sentence and the backtest is.
 | Link targets in docs | `links-only` shape | `docs-links` | Can go live after 5 agreed decisions |
 | Dead links a scan finds | Oracle and `links-only` | `dead-links` | Needs a detector workflow in the repository |
 | Dependency patch updates | `semver-patch` shape | `deps-patch` | Checks the bump, not the release |
-| Dependency minor updates | `semver-minor` shape, shadow only | `deps-minor` | Stays in shadow until a rendered-manifest proof exists |
+| Dependency minor updates | `semver-minor` shape, and a rendered proof once live | `deps-minor` | Stays in shadow until the policy has a rendered proof |
 | Prose | None | `docs` | Can go live after 20 agreed decisions |
 | Entries a bot adds | None: `added-entry` bounds the structure | `kb-entries` | As prose: 20 agreed decisions before it can go live |
 | Configuration (alerts, values, manifests) | Test contract: `requires: [plan, tests]` | `alert-rules` | Needs a test runner for this file type in the repository |
diff --git a/website/content/docs/reference/config.md b/website/content/docs/reference/config.md
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -81,7 +81,7 @@ Each `repositories` entry:
 | `triggerLabel` | The start label, `factory/ready` | Required |
 | `access` | `{start: maintainers \| write}`: who may start a task. `write` lets anyone GitHub lets write start one, from a label, a hand-off or Slack, and charges it to them; it takes effect only with `budgets.perPerson.enabled` and `budgets.enforcePrincipal`, and until then a writer's label is answered `access_start_inactive`. Approving a plan, merging, `/factory retry` and the settings stay with `maintainers` | `maintainers` |
 | `runtime` | `{image, size}`: the implementer, tester and reviewer runs' image and size. `image` replaces the OpenHands harness image: built `FROM` it, pinned by digest (`name@sha256:<64 hex>`), and under the run-controller's `runtime.allowedImages` (chart `runController.runtime.allowedImages`), or the run is refused; an OpenCode run takes none. `size` is `small`, `medium` or `large` (2, 4 or 8 CPU; 4, 8 or 16 GiB). `services` (`postgres`, `redis`) are loopback-only sidecars, empty at each run's start, that the checks reach through `DATABASE_URL` (`postgres://maku@127.0.0.1:5432/maku`) and `REDIS_URL`; each needs its image on the run-controller (chart `runController.images.postgres`, `.redis`). The network stays `checks.egress`'s named profiles | The harness image, `small`, no services |
-| `classes` | `<name>: {live, shadow, author: {adopt: {logins, branches}}, releaseAgeCheck, allowedFiles, protectedFiles, modifyOnly, maxPatchFiles, maxModifiedLines, diffShape, holdoutChecks, requires, oracle: {probe: dead-links, workflow, maxFindings ≤ 16}, maxPerDay, monitor: {oracleRuns, flux: {source, within}, followUpWindow}}`; `requires` names up to 4 stages (`plan`, `tests`, `judge`, `review`) added to any workflow touching the class's paths and never removes a stage (`tests` requires `tests.paths` and `merge.contractCheck`, else the gate hands off as `required_stage_missing`); `oracle` needs `holdoutChecks`, `diffShape: links-only`, `modifyOnly: true`, a non-empty `allowedFiles`, and, when `maxModifiedLines` is set, `maxModifiedLines >= 2 x oracle.maxFindings` (a retarget changes two lines); `live` and `shadow` never both; every `live` or `shadow` class needs `allowedFiles` or `diffShape`; `allowedFiles` patterns anchored `^…$`; `author.adopt` and the semver shapes: see [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}); `docs-links` holds `diffShape: links-only` built in; class names `review` and `skill` (reserved for skill requests) and workflow fields (`checks`, `testFirst`, `harness`, `harnessAllowed`, `escalation`) are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})); see [merge policies]({{< relref "/docs/reference/merge-policies.md#a-binding" >}}) | Required when not served from a `Repository` |
+| `classes` | `<name>: {live, shadow, author: {adopt: {logins, branches}}, releaseAgeCheck, allowedFiles, protectedFiles, modifyOnly, maxPatchFiles, maxModifiedLines, diffShape, proof: {kind: rendered, check, workflow, allow}, holdoutChecks, requires, oracle: {probe: dead-links, workflow, maxFindings ≤ 16}, maxPerDay, monitor: {oracleRuns, flux: {source, within}, followUpWindow}}`; `requires` names up to 4 stages (`plan`, `tests`, `judge`, `review`) added to any workflow touching the class's paths and never removes a stage (`tests` requires `tests.paths` and `merge.contractCheck`, else the gate hands off as `required_stage_missing`); `oracle` needs `holdoutChecks`, `diffShape: links-only`, `modifyOnly: true`, a non-empty `allowedFiles`, and, when `maxModifiedLines` is set, `maxModifiedLines >= 2 x oracle.maxFindings` (a retarget changes two lines); `live` and `shadow` never both; every `live` or `shadow` class needs `allowedFiles` or `diffShape`; `allowedFiles` patterns anchored `^…$`; `author.adopt` and the semver shapes: see [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}); `docs-links` holds `diffShape: links-only` built in; class names `review` and `skill` (reserved for skill requests) and workflow fields (`checks`, `testFirst`, `harness`, `harnessAllowed`, `escalation`) are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})); see [merge policies]({{< relref "/docs/reference/merge-policies.md#a-binding" >}}) | Required when not served from a `Repository` |
 | `checks` | `{egress: [profiles]}`: what a check-enabled run requests beyond `github`, at most 4 of `pypi`, `npm`, `golang`, `crates`, `maven` (Maven Central and Gradle's plugin portal and distributions, for the Maven and Gradle wrappers), plus `mise-java.jdx.dev` during the install only, `node` (`nodejs.org` and `unofficial-builds.nodejs.org`, where `mise` installs precompiled glibc and musl Node binaries). The repository's `.github/agent-checks.yaml` never names egress | None: github only |
 | `merge` | `requiredChecks`, `verifyChecks`, `leakScanCheck` (in both lists), `contractCheck` (the job that runs a task's test contract: not one of `requiredChecks`, and set whenever the repository sets `workflow.testFirst`), `policyBotLogin` (required with `policyBot: true`), `policyBot` (true routes the gate through policy-bot, an opt-in; unset is false, so `maku/merge-gate` is the status branch protection requires, which needs `gateStatus`), `gateStatus` (posts the gate's verdict as the commit status `maku/merge-gate` on the pull request; unset is true; `demo` requires it), `configCheck` (controls the `maku/config` commit status on pull requests: `advisory`, the default when unset, posts only when a factory configuration file changes; `required` posts on every pull request head so a repository ruleset can require it), `mergerLogin` (bots), `autoRevert` (optional, false: on, the merger merges a green revert only at the head GitHub created), `paused` (optional `{reason}`: every automatic policy decision waits `paused`, approve-to-merge still works; remove it to resume), `maxPerDay` (the repository's auto-merges a day; unset inherits the guardrail's cap; `autoMergesPerDay` is refused), `fixRuns`, `checkReruns`, `verifyFor`, `revertWindow`, `awaitingCIFor`, `breaker: {window, maxReverts, maxFollowUps, recoverAfter}`, `approvalReuse` (`{sameFiles, ciFixPaths, maxLines, maxPushes}`, needs `approveToMerge`: carries a maintainer's approval of head A to a descendant head B when `sameFiles: true` and every path changed in A..B was already changed in base..A, or when a CI-fix run changed only paths matching a `ciFixPaths` RE2 pattern (a pattern that matches a gate path is refused); `maxLines` 1–400 caps the lines added and deleted in A..B, `maxPushes` 1–5 how often one approval carries; see [approval reuse]({{< relref "/docs/reference/merge-policies.md" >}})), `approveToMerge` (`awaitingCIFor` optional, 24h when omitted, `0s` for no bound; `maxFollowUps` and `recoverAfter` optional, 0 is off; `recoverAfter` below `window`; `approveToMerge` optional, false is off: on, a maintainer's `APPROVED` review of an agents pull request's current head arms the merger. It acts only when a class of any configured repository is live, shadow or monitored (factory-wide, as the merger key is): with none, the task hands off `merge_gate_off` before the approval is read) | Required |
 | `workflow` | `{default, testFirst, stepUp}`: `default` is the workflow a task runs when no label and no source names one (`standard` when unset; `none` is refused); `testFirst: true` starts every public task whose workflow's row sets `tests` with the tester and needs `merge.contractCheck`; `stepUp` (`auto`, `ask`, `off`; default `auto`) controls whether a failed task steps up automatically, waits with a deeper-run offer, or skips step-up | `standard`; no tester; `stepUp: auto` |
diff --git a/website/content/docs/operate/failures.md b/website/content/docs/operate/failures.md
--- a/website/content/docs/operate/failures.md
+++ b/website/content/docs/operate/failures.md
@@ -172,13 +172,13 @@ When a `Repository` reports `BindingsValid: False` ([refused bindings]({{< relre
 | Reason | Means | Fix |
 |---|---|---|
 | `MissingRef` | No served `MergePolicy` has the binding's name, or the policy was refused with no generation served before | Apply the policy, or fix the refused one (`kubectl describe mergepolicy`) |
-| `MissingParameter` | The policy `requires` a parameter the binding does not set, or `monitor.flux` without `spec.merge.fluxSource` | Set it on the binding, or `fluxSource` on the `Repository` |
-| `ParameterTwice` | A fill-once parameter (`companionFiles`, `requiredLabel`, `oracleWorkflow`) is set by the policy and the binding | Remove one |
+| `MissingParameter` | The policy `requires` a parameter the binding does not set, `monitor.flux` without `spec.merge.fluxSource`, or a `live` `semver-patch` binding with no `proof` where `fluxSource` is set | Set it on the binding, or `fluxSource` on the `Repository`; for a proof, add it to the policy or bind it `shadow` |
+| `ParameterTwice` | A fill-once parameter (`companionFiles`, `requiredLabel`, `oracleWorkflow`, `proofCheck`, `proofWorkflow`) is set by the policy and the binding | Remove one |
 | `OverPolicy` | A cap above the policy's | Lower it, or raise the policy's |
 | `GuardrailMismatch` | A cap above `mergeGuardrails` | Lower it |
 | `Unbounded` | Bound `live` or `shadow`, the resolved class has neither `allowedFiles` nor a `diffShape` | Set `allowedFiles` on the policy or the binding, or a `diffShape` on the policy |
 | `AmbiguousAdoption` | Two adopted bindings of one shape share a login and an overlapping branch prefix: the later in the list is refused, and keeps no last class | Narrow one, or unbind it |
-| `Invalid` | The resolved class fails the class rules (`semver-minor` bound `live`, `testFirst` without `merge.contractCheck`, a workflow below its floor) | The message names the rule |
+| `Invalid` | The resolved class fails the class rules (`semver-minor` bound `live` without a `proof`, `testFirst` without `merge.contractCheck`, a workflow below its floor) | The message names the rule |
 
 
 ## Budget signals
diff --git a/website/content/docs/concepts/factory.md b/website/content/docs/concepts/factory.md
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -200,7 +200,7 @@ shadow decision. With no class `live` or `shadow` it reads nothing and hands off
 | 5 | A policy holds on the diff: rows 6 to 11 run for every candidate policy and the strictest `live` one that holds decides ([selection]({{< relref "/docs/reference/merge-policies.md#selection-from-the-diff" >}})); a task with findings or an adopted pull request has its one class | `no_policy_matched`, each policy's refusal in `considered=` |
 | 6 | The template's reviewer approved, the room reported the head, and every approval is of that head (a policy with no `diffShape` and no `oracle` also requires a reviewer's approve, refusing `reviewer_verdict_missing` otherwise) | `no_approving_verdict`, `head_unreported`, `verdict_stale`, `reviewer_verdict_missing` |
 | 7 | The head's `Agent-Run` trailer names one of the task's runs | `foreign_trailer` |
-| 8 | The class's declared conditions, in this order: `allowedFiles`, `protectedFiles`, `modifyOnly`, `maxPatchFiles`, `maxModifiedLines` (GitHub's counts), `diffShape` (`links-only`: link targets only, each staying relative, on its https host, or moving to web.archive.org; built into `docs-links`), or `semver-patch`, `semver-minor` and `added-entry` for an [adopted class](#adopted-classes) (computed from the diff; `companionFiles` extends the files an `added-entry` may touch), `holdoutChecks` (SUCCESS from GitHub Actions), `oracle` (the task's `spec.findings` no longer link targets in the head, and every finding was a link target on the base and none is on the head, and no target moved but to the exact snapshot its finding gave) | `file_not_allowed`, `file_protected`, `file_added_or_deleted`, `patch_too_large`, `class_mismatch`, `holdout_red`, `oracle_finding_open`, `oracle_unrequested`; a pending holdout waits as `holdout_pending` |
+| 8 | The class's declared conditions, in this order: `allowedFiles`, `protectedFiles`, `modifyOnly`, `maxPatchFiles`, `maxModifiedLines` (GitHub's counts), `diffShape` (`links-only`: link targets only, each staying relative, on its https host, or moving to web.archive.org; built into `docs-links`), or `semver-patch`, `semver-minor` and `added-entry` for an [adopted class](#adopted-classes) (computed from the diff; `companionFiles` extends the files an `added-entry` may touch), `holdoutChecks` (SUCCESS from GitHub Actions), `oracle` (the task's `spec.findings` no longer link targets in the head, and every finding was a link target on the base and none is on the head, and no target moved but to the exact snapshot its finding gave), `proof` (the [rendered manifests]({{< relref "/docs/use/automation/rendered-proof.md" >}}) differ by what the policy allows only) | `file_not_allowed`, `file_protected`, `file_added_or_deleted`, `patch_too_large`, `class_mismatch`, `holdout_red`, `oracle_finding_open`, `oracle_unrequested`, `proof_red`, `proof_unreadable`, `proof_unseen`, `proof_fields`; a pending holdout waits as `holdout_pending`, a pending proof as `proof_pending` |
 | 9 | A `live` class: its breaker has not tripped | `class_paused` |
 | 10 | A `live` class: under `merge.maxPerDay` today, and under the class's `maxPerDay` | `auto_merge_cap` |
 | 11 | The class is `live` | `shadow_would_arm`: the decision is posted, nothing is merged |
@@ -557,8 +557,8 @@ classes:
 |---|---|
 | `author.adopt.logins` | The adopted authors. Each ends in `[bot]` (a human login is refused at start) |
 | `author.adopt.branches` | Head branch prefixes: `^` and a literal prefix, as `^renovate/`. The leading `^` is required, and any other regexp character is refused (the prefix is matched as written) |
-| `diffShape` | `semver-patch` or `semver-minor` (`added-entry` has its own row), required with `author.adopt`; a semver shape needs `modifyOnly: true`. `semver-minor` is `shadow` only: the config refuses it `live` |
-| `diffShape: added-entry` | One new catalog entry and appends to its companion files, required with `author.adopt` and `modifyOnly: false`. It needs `allowedFiles` (where entries go), `holdoutChecks` (the validator: the factory runs no command and reads only the diff) and `requiredLabel`. `semver-minor`'s `shadow`-only rule does not apply to it |
+| `diffShape` | `semver-patch` or `semver-minor` (`added-entry` has its own row), required with `author.adopt`; a semver shape needs `modifyOnly: true`. `semver-minor` is refused `live` without a `proof` |
+| `diffShape: added-entry` | One new catalog entry and appends to its companion files, required with `author.adopt` and `modifyOnly: false`. It needs `allowedFiles` (where entries go), `holdoutChecks` (the validator: the factory runs no command and reads only the diff) and `requiredLabel`. `semver-minor`'s rule on `live` does not apply to it |
 | `companionFiles` | Anchored patterns (`^` and `$`, as `allowedFiles`) of the files an `added-entry` pull request may append to beside its entry. Needs `diffShape: added-entry`; `allowedFiles` in the fence admits them too |
 | `requiredLabel` | A label (1 to 50 characters) the pull request must carry, applied by an adopted login. Needs `author.adopt` |
 | `releaseAgeCheck` | The commit status that holds the release age, posted by an adopted login (Renovate's `renovate/stability-days`). Needs `author.adopt` |
@@ -638,7 +638,7 @@ GitHub refuses it if Renovate pushed since. A read error of the commit authors o
 
 | Reason | What happens |
 |---|---|
-| `human_commit_in_pr`, `ci_red`, `release_age_red`, `push_unrecorded`, `policy_pending`, `policy_absent`, `ci_cancelled`, `ci_wait_expired` | Hands off to `AwaitingHuman`, and **re-enters on a new head**: Renovate's rebase or a fresh push is decided again whole, up to 3 times (`maxGateReentries`, counted) |
+| `human_commit_in_pr`, `ci_red`, `release_age_red`, `proof_red`, `proof_unreadable`, `push_unrecorded`, `policy_pending`, `policy_absent`, `ci_cancelled`, `ci_wait_expired` | Hands off to `AwaitingHuman`, and **re-enters on a new head**: Renovate's rebase or a fresh push is decided again whole, up to 3 times (`maxGateReentries`, counted) |
 | `auto_merge_cap`, `class_paused` | Same: re-enters on a new head, counted. A `live` class only: a `shadow` class records `shadow_would_arm` through them |
 | `shadow_would_arm` | The shadow decision: returns to `AwaitingCI` on Renovate's next head (`adopted_head_moved`), not counted, since it is no hand-off |
 | Every other reason: `no_policy_matched`, `class_unarmed`, `class_mismatch`, `holdout_red`, `label_missing`, `label_not_adopted`, `fork_pull_request`, `changes_requested`, `not_adopted_author`, `branch_not_allowed`, `file_not_allowed`, `file_protected`, `file_added_or_deleted`, `patch_too_large`, `not_mergeable`, a class that no longer adopts, and the like | Terminal: the Task stays handed off. A new head does not revive them. A closed or merged pull request ends the Task |
@@ -903,7 +903,8 @@ strictness: refused=3 refused_merged_unchanged=2
   the class. Anything but `lines=N` or `files=N` exits 2.
 - `--strictness` counts the decisions a class row refused (`patch_too_large`, `file_not_allowed`,
   `file_protected`, `file_added_or_deleted`, `class_mismatch`, `holdout_red`,
-  `oracle_finding_open`, `oracle_unrequested`, `release_age_red`): `refused=<n>`, and
+  `oracle_finding_open`, `oracle_unrequested`, `release_age_red`, `proof_red`, `proof_unreadable`,
+  `proof_unseen`, `proof_fields`): `refused=<n>`, and
   `refused_merged_unchanged=<m>` of them a human then merged unchanged, at the head the record
   names. That is the gate's too-strict side.
 - Per reviewer model, `reviewer <model>: merged_unchanged=<n> changed=<n>`, read from the record
````

- [ ] **Step 3: Check the pages, and rebuild the bundle**

```bash
bash hack/docs.sh        # also rewrites web/src/generated/how-policies-decide.ts
bash hack/claims.sh && bash hack/vocabulary.sh && bash hack/names.sh
task ui:build
```

Expected: `ok: 2 accepted`, then three clean checks, then a changed bundle under `internal/humanapi/ui/dist/`.

- [ ] **Step 4: Commit, then run the whole gate**

```bash
git add website web/src/generated internal/humanapi/ui/dist
git commit -m "docs: a rendered proof for dependency updates"
task check
```

Expected: exit 0.

---

## After the merge: two follow-up pull requests

They are in other repositories and are not part of `task check`. **Order matters:** release Maku, then the workflow, then the policies. The policies stay in `shadow`, and **Renovate's own automerge stays on until the proof has been read on real pull requests**.

### 1. cloud-native-ref: the proof job

The "Rendered manifest diff 📝" job is best effort: `render-both.sh` ends with `exit 0`. The proof needs a job that fails, so it is a new workflow with the same renderer.

`scripts/ci/flux-schema/render-bundle.py` lists what it rendered, and with `RENDER_ONCE_DIR` set it renders a chart with the same inputs once. The other jobs do not set it, so nothing changes for them:

````diff
diff --git a/scripts/ci/flux-schema/render-bundle.py b/scripts/ci/flux-schema/render-bundle.py
--- a/scripts/ci/flux-schema/render-bundle.py
+++ b/scripts/ci/flux-schema/render-bundle.py
@@ -11,6 +11,8 @@ asserting on (CL-1): raw patch fragments can never satisfy a full schema.
 """
 import concurrent.futures
 import contextlib
+import hashlib
+import json
 import os
 import pathlib
 import re
@@ -990,6 +992,9 @@ def render_helmrelease(doc, sources, outdir, namespace, stem, value_objects):
         else:
             chart_path = f"{url.rstrip('/')}/{chart}" if is_oci else chart
 
+        # What decides the output, for RENDER_ONCE_DIR below.
+        inputs = [meta["name"], namespace, url, chart, version, source.get("ref"), KUBE_VERSION, pathlib.Path(values_file).read_text()]
+
         tgz = None
         if is_oci and not is_git:
             with _repo_lock(url):
@@ -1027,12 +1032,22 @@ def render_helmrelease(doc, sources, outdir, namespace, stem, value_objects):
 
         # Local git checkouts and cached tarballs touch no shared helm cache - no lock needed.
         lock = contextlib.nullcontext() if (is_git or tgz) else _repo_lock(url)
-        with lock:
-            for delay in (*HTTP_RETRY_DELAYS, None):
-                result = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
-                if result.returncode == 0 or delay is None or not _transient_helm_error(result.stderr):
-                    break
-                time.sleep(delay)
+        # The rendered proof compares two bundles that share this directory: a chart with the same
+        # inputs is rendered once, so a certificate it generates is not read as a change.
+        once = os.environ.get("RENDER_ONCE_DIR")
+        once = once and pathlib.Path(once, hashlib.sha256(json.dumps(inputs, default=str).encode()).hexdigest())
+        with _repo_lock(str(once)) if once else contextlib.nullcontext():
+            if once and once.is_file():
+                result = subprocess.CompletedProcess(cmd, 0, once.read_text(), "")
+            else:
+                with lock:
+                    for delay in (*HTTP_RETRY_DELAYS, None):
+                        result = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
+                        if result.returncode == 0 or delay is None or not _transient_helm_error(result.stderr):
+                            break
+                        time.sleep(delay)
+                if once and result.returncode == 0:
+                    once.write_text(result.stdout)
     finally:
         os.unlink(values_file)
         if git_clone_dir:
@@ -1057,6 +1072,9 @@ def render_helmrelease(doc, sources, outdir, namespace, stem, value_objects):
     (outdir / f"chart-{stem}-{namespace}-{meta['name']}.yaml").write_text(
         substitute(rendered, cluster)
     )
+    # What rendered_proof.py may call seen: a release missing here is reported as unseen.
+    with (outdir / "rendered.txt").open("a") as listed:
+        listed.write(f"{namespace}/{meta['name']}\n")
     return None
 
 
````

`scripts/ci/rendered_proof.py`: a copy of `examples/proofs/rendered/rendered_proof.py`.

`.github/workflows/rendered-proof.yaml`:

```yaml
name: Rendered proof
on:
  pull_request:
permissions:
  contents: read
jobs:
  proof:
    name: Rendered proof 🔏
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      - uses: jdx/mise-action@924e7c586e33d7d4bae9c14e26c5d22e2beb6e78 # v5
      - run: python3 -m pip install --quiet --disable-pip-version-check pyyaml
      - name: Render both sides and compare them
        env:
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          BASE_REF: ${{ github.event.pull_request.base.ref }}
        run: |
          set -euo pipefail
          base=$(git merge-base "origin/$BASE_REF" "$HEAD_SHA")
          git worktree add --quiet --detach "$RUNNER_TEMP/base" "$base"
          export RENDER_ONCE_DIR="$RUNNER_TEMP/once"
          mkdir -p "$RENDER_ONCE_DIR"
          for tree in "$PWD" "$RUNNER_TEMP/base"; do
            (cd "$tree" && ./scripts/ci/ai-overlay.sh && python3 scripts/ci/flux-schema/render-bundle.py .bundle)
          done
          python3 scripts/ci/rendered_proof.py "$RUNNER_TEMP/base/.bundle" .bundle \
            --base "$base" --head "$HEAD_SHA" --out proof.json
      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7
        with:
          name: maku-proof
          path: proof.json
          if-no-files-found: error
          retention-days: 90
```

- Measured locally, without the AI overlay: 20 seconds for the first side and 7 for the second, with the charts already downloaded.
- The pull request that adds this has no `rendered.txt` on its base side, so its own proof lists charts as unseen. That is expected, once.
- Refresh the vendored Maku CRDs under `scripts/ci/flux-schema/vendored-crds/`, or the schema gate refuses the new fields.

### 2. ai-native-ref: the policies and the binding

In `tooling/base/agent-factory/resources/`:

```diff
 # mergepolicy-deps-patch.yaml, and the same line in mergepolicy-deps-minor.yaml
   diffShape: semver-patch
+  proof: {kind: rendered, allow: versions}
```

```diff
 # repository-cloud-native-ref.yaml, on both the deps-patch and the deps-minor binding
     - name: deps-patch
       mode: shadow
+      proofCheck: "Rendered proof 🔏"
+      proofWorkflow: .github/workflows/rendered-proof.yaml
```

Adding the proof tightens both policies: agreements made under the looser one stop counting, and `deps-patch` has one. Any other repository bound to the same two policies must also name its proof, or its binding is refused with `MissingParameter`.

### 3. Then, by a person

1. Read ten decision comments in shadow. `proof=ok` should appear on updates such as keda or oauth2-proxy.
2. Turn off Renovate's automerge for these two types, and merge what the gate would have merged. Five agreements make `deps-patch` eligible.
3. Promote as for any policy, with its rehearsed rollback.
