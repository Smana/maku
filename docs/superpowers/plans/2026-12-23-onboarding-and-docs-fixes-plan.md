# Onboarding and Docs Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A new user who follows the docs gets a repository Maku can merge, the shipped policies, an approval that merges, and links and commands that work.

**Architecture:** Corrections only: no new CRD field, page or config key. The installer stops overriding the shipped `docs-links` and writes `approveToMerge: true`. `maku repo add` and `repo check` share one new file that refuses what the merge gate can never merge. Comments, alert links, CLI verbs and the refusal table are corrected where they are produced, each with a test that keeps it correct.

**Tech Stack:** Go (stdlib `testing`), Helm chart tests (`bash`, `yq`, `promtool`), Hugo docs, the TypeScript UI bundle (regenerated only).

**Spec:** None by decision Q1: these are corrections. The decisions they come from:

| From | Decision |
|---|---|
| Q12 | A new install merges on a maintainer's approval (`approveToMerge: true`). An existing install keeps its setting |
| Q13 | `repo add` and `repo check` refuse a default branch other than `main` and checks that GitHub Actions does not post. The docs state both limits. One GitHub issue per limit |
| Q15 | `maku install` stops writing its own `docs-links` |

## Global Constraints

- Existing installs change nothing until their owner edits a value: only `maku install --print`, the CLI, the chart's links and the words change.
- Reader pages never cite a design id (Q12, R41) and use `{{< relref >}}` for internal links.
- Tests: stdlib only, no real GitHub call. Lint through `hack/lint.sh`, never a bare `golangci-lint run`.
- Commits and pull requests in English, with no co-author and no "Generated with" line.
- `task check` passes before every pull request.
- Paths are those of `9fe288c3`. The rename work may move `charts/agent-factory/`: apply the same edits at the new path.

## Verified before planning

Built as one commit per task on `9fe288c3`, in a scratch clone. The diffs below come from those commits.

| Checked | Result |
|---|---|
| `internal/install`, `internal/app`, `internal/factory/{reasons,narrate,finding,api}`, `internal/{summary,roomview,webhook,humanapi,chat}` | Pass |
| `internal/factory/reconciler` | Only `-run 'Revert\|Demot\|Drill\|Monitor\|FollowUp'`: pass |
| `hack/lint.sh` on the changed packages | 0 issues |
| `charts/agent-factory/tests/monitoring.sh` and `render.sh` | Pass |
| `web/`: typecheck and vitest | 2178 passed, 9 skipped |
| `hack/docs.sh`, `vocabulary.sh`, `claims.sh`, `names.sh` | Pass |
| `repo add` with real GitHub reads | Accepts `Smana/cloud-native-ref`, refuses `torvalds/linux` (`master`) |
| The new link targets on maku.build, 23 December 2026 | Every page 200. The old `blob/v0.64.1/docs/operations/failures.md` is 404 |
| **Not run** | `task check` as a whole, the full reconciler suite, envtest, the Hugo build, any cluster. GitHub Enterprise Server: the refusal reads the App's slug, but the gate compares github.com's App id |

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| 1 | `fix/install-defaults` | `fix(install): keep the shipped policies and merge on approval` | 1, 2 | Nothing |
| 2 | `feat/repo-add-limits` | `feat(cli): refuse a repository Maku cannot merge` | 3 | Nothing |
| 3 | `fix/post-merge-comments` | `fix(factory): name the policy that merged in its comments` | 4 | Nothing |
| 4 | `fix/alert-links` | `fix(chart): point alert links at pages that exist` | 5 | PR 1 (both add an upgrade note) |
| 5 | `fix/policy-cli` | `fix(cli): make policy validate and the printed hook work` | 6 | Nothing |
| 6 | `docs/refusal-next-steps` | `docs(policy): say what to do about each refusal` | 7 | Nothing |

Each pull request was applied on exactly what it needs, and its tests passed there. When two are open at once, expect a small conflict in `upgrading.md` only.

**One fix is planned twice.** Task 6 replaces the broken hook that `maku policy init` prints with `maku repo lint`. Task 2 of [the record fixes](2026-12-23-record-fixes-and-compare-plan.md), merged in #1117, removes it. If that one merges first, drop the hook from Task 6 and keep the rest. Its Task 3 also corrects the `minPromotionEvidence` line of Task 7.

Overlaps with the three other plans of the same session:

| Other plan | What it owns |
|---|---|
| Merge gate safety | The words of `ci_wait_expired` and any new refusal. A new policy reason also joins `PolicyReasons` and `policySteps` (Task 7) |
| Evidence and promotion | Removing `scripts/shadow-merge-tally.sh`, and the counting rules on the promotion pages |
| Workflow guarantees | The refused workflow settings and the `split.parallel` docs |

---

## PR 1: install defaults

### Task 1: Install keeps the shipped `docs-links`

`maku install --print` writes an empty `docs-links` policy and tells the chart to leave the shipped one out. New users lose the 20-line cap and need 20 agreed decisions instead of 5. A `Repository` with no binding already serves the shipped catalog in shadow, so writing nothing is the fix.

**Files:**
- Modify: `internal/install/factory.go`, `internal/install/values.go`
- Test: `internal/install/repo_test.go`, `internal/install/write_test.go`
- Regenerate: `internal/install/testdata/golden/{generic,ghes,zitadel-eso}/`
- Docs: `website/content/docs/operate/upgrading.md`

**Interfaces:**
- Produces: `shippedCatalog(t *testing.T) []resources.Object` and `shippedDocsLinks(t *testing.T, rc *config.Repository)`, test helpers that Task 2 uses.

- [ ] **Step 1: Write the failing tests**

```diff
# internal/install/repo_test.go
@@ -12,4 +12,5 @@ import (
 	"testing"
 
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/repopath"
@@ -263,4 +264,64 @@ func TestRepoTreeAgreesWithInstall(t *testing.T) {
 }
 
+// shippedCatalog is the chart's MergePolicies, as the API server would hand them over.
+func shippedCatalog(t *testing.T) []resources.Object {
+	t.Helper()
+	raw, err := os.ReadFile(filepath.Join("..", "..", "charts", "agent-factory", "tests", "golden", "catalog.yaml"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	catalog, err := resources.Decode(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	for i := range catalog {
+		catalog[i].Generation, catalog[i].Catalog = 1, true
+	}
+	return catalog
+}
+
+// shippedDocsLinks fails unless rc serves the catalog's docs-links: in shadow, 20 lines, promoted
+// after 5 agreed decisions.
+func shippedDocsLinks(t *testing.T, rc *config.Repository) {
+	t.Helper()
+	cl, ok := rc.Classes["docs-links"]
+	if !ok || !cl.Shadow || cl.MaxModifiedLines != 20 || cl.MinClean("docs-links") != config.MinCleanLow {
+		t.Errorf("%s: docs-links is not the shipped one: %+v", rc.Name, cl)
+	}
+}
+
+// The repositories install itself writes serve the shipped catalog too, as one added later does.
+func TestInstalledRepositoriesServeTheShippedCatalog(t *testing.T) {
+	for _, name := range goldens {
+		file, manifests, err := FactoryObjects(inputs(t, name))
+		if err != nil {
+			t.Fatalf("%s: %v", name, err)
+		}
+		gh := file["github"].(map[string]any)
+		gh["mergerAppIDFile"], gh["mergerKeyFile"] = gh["appIDFile"], gh["privateKeyFile"]
+		raw, _ := yamlDoc("", file)
+		objs, err := resources.Decode(manifests)
+		if err != nil {
+			t.Fatalf("%s: %v", name, err)
+		}
+		for i := range objs {
+			objs[i].Generation = 1
+		}
+		v, err := Values(inputs(t, name))
+		if err != nil {
+			t.Fatalf("%s: %v", name, err)
+		}
+		excluded, _ := digMap(v, "mergePolicies.catalog")["exclude"].([]any)
+		served := slices.DeleteFunc(shippedCatalog(t), func(o resources.Object) bool { return slices.Contains(excluded, any(o.Name)) })
+		res, err := resources.Assemble(raw, slices.Concat(objs, served))
+		if err != nil || len(res.Refused) > 0 {
+			t.Fatalf("%s: %v\nrefused: %+v", name, err, res.Refused)
+		}
+		for _, rc := range res.Config.Repos() {
+			shippedDocsLinks(t, &rc)
+		}
+	}
+}
+
 // The Repository repo add writes is one the factory serves: assembled with install's file, its
 // Factory and the chart's catalog, it is accepted and evaluates the catalog in shadow. By default
@@ -280,15 +341,5 @@ func TestRepoTreeIsAccepted(t *testing.T) {
 		t.Fatal(err)
 	}
-	cat, err := os.ReadFile(filepath.Join("..", "..", "charts", "agent-factory", "tests", "golden", "catalog.yaml"))
-	if err != nil {
-		t.Fatal(err)
-	}
-	catalog, err := resources.Decode(cat)
-	if err != nil {
-		t.Fatal(err)
-	}
-	for i := range catalog {
-		catalog[i].Generation, catalog[i].Catalog = 1, true
-	}
+	catalog := shippedCatalog(t)
 	for _, withDefaults := range []bool{true, false} {
 		var objs []resources.Object
@@ -322,7 +373,8 @@ func TestRepoTreeIsAccepted(t *testing.T) {
 		}
 		rc := res.Config.RepositoryFor("acme/my-service")
-		if rc == nil || !rc.Classes["docs-links"].Shadow {
-			t.Fatalf("mergeDefaults %v: served %+v", withDefaults, rc)
+		if rc == nil {
+			t.Fatalf("mergeDefaults %v: not served", withDefaults)
 		}
+		shippedDocsLinks(t, rc)
 	}
 }
# internal/install/write_test.go
@@ -249,5 +249,7 @@ func TestWritePermissions(t *testing.T) {
 }
 
-func TestValuesExcludeWrittenPoliciesFromCatalog(t *testing.T) {
+// The shipped catalog is what every repository starts with, so install writes no policy of the same
+// name and excludes none.
+func TestInstallKeepsTheShippedCatalog(t *testing.T) {
 	for _, name := range goldens {
 		v, err := Values(inputs(t, name))
@@ -255,7 +257,19 @@ func TestValuesExcludeWrittenPoliciesFromCatalog(t *testing.T) {
 			t.Fatalf("%s: %v", name, err)
 		}
-		got := digMap(v, "mergePolicies.catalog")["exclude"]
-		if want := []any{"docs-links"}; !reflect.DeepEqual(got, want) {
-			t.Errorf("%s: mergePolicies.catalog.exclude = %#v, want %#v", name, got, want)
+		if got := digMap(v, "mergePolicies.catalog")["exclude"]; got != nil {
+			t.Errorf("%s: mergePolicies.catalog.exclude = %#v, want none", name, got)
+		}
+		_, manifests, err := FactoryObjects(inputs(t, name))
+		if err != nil {
+			t.Fatalf("%s: %v", name, err)
+		}
+		objs, err := resources.Decode(manifests)
+		if err != nil {
+			t.Fatalf("%s: %v", name, err)
+		}
+		for _, o := range objs {
+			if o.Kind == resources.KindMergePolicy && slices.Contains([]string{"docs-links", "docs", "deps-patch"}, o.Name) {
+				t.Errorf("%s: install writes its own MergePolicy %s over the shipped one", name, o.Name)
+			}
 		}
 	}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/install -run 'TestInstall|TestRepoTreeIsAccepted' -count=1`

Expected, for each of the three answer files:

```text
--- FAIL: TestInstalledRepositoriesServeTheShippedCatalog
    example/app: docs-links is not the shipped one: {… Shadow:true AllowedFiles:[^.+\.(md|mdx|adoc|rst)$] …}
--- FAIL: TestInstallKeepsTheShippedCatalog
    generic: mergePolicies.catalog.exclude = []interface {}{"docs-links"}, want none
    generic: install writes its own MergePolicy docs-links over the shipped one
```

- [ ] **Step 3: Write no `docs-links` and exclude nothing**

```diff
# internal/install/factory.go
@@ -33,9 +33,9 @@ func factoryConfig(in Inputs) map[string]any {
 			"maintainers":  anys(a.List("maintainers")),
 			"triggerLabel": "factory/ready",
-			// Every class starts in shadow: the factory judges and posts its gate, and merges nothing on
-			// its own until a maintainer promotes a class (docs/merge-policies.md).
+			// The shipped catalog (docs-links, docs, deps-patch) serves in shadow without a binding, so
+			// none is written: the factory judges and posts its gate, and merges nothing on its own until
+			// a maintainer promotes a policy.
 			"classes": map[string]any{
-				"docs-links": map[string]any{"shadow": true, "allowedFiles": []any{`^.+\.(md|mdx|adoc|rst)$`}},
-				"revert":     map[string]any{"shadow": true, "allowedFiles": []any{`^.+$`}},
+				"revert": map[string]any{"shadow": true, "allowedFiles": []any{`^.+$`}},
 			},
 			// The settings every repository shares are the Factory's mergeDefaults (Q15).
# internal/install/values.go
@@ -166,5 +166,4 @@ func Values(in Inputs) (map[string]any, error) {
 	put("maku-factory.runTokens.enabled", true)
 	put("maku-factory.runTokens.perRun", true)
-	put("mergePolicies.catalog.exclude", []any{"docs-links"})
 	cfg, err := factoryResidual(in)
 	if err != nil {
```

- [ ] **Step 4: Rewrite the goldens, read their diff, run the package**

```bash
UPDATE_GOLDEN=1 go test ./internal/install -count=1
git diff --stat internal/install/testdata/golden
go test ./internal/install -count=1
```

Expected: `ok`. In each of the three trees, `factory/mergepolicy-docs-links.yaml` is deleted, and the `docs-links` binding and `catalog.exclude` disappear from the other files. Nothing else changes.

- [ ] **Step 5: Add the upgrade note**

```diff
# website/content/docs/operate/upgrading.md
@@ -145,4 +145,8 @@ status field only, but an older CRD drops what the factory writes there.
   `blockers`, where it also answered `503 promotion_unavailable`. A script that retried on `503`
   should read the code: retry `evidence_pending` later, and clear each blocker before promoting again.
+- **`maku install --print` keeps the shipped `docs-links` policy.** It used to write its own, without the
+  shipped line cap and with 20 agreed decisions to promote instead of 5. An existing install keeps what
+  it has. To move to the shipped one, in one change: delete the `MergePolicy` `docs-links`, remove
+  `docs-links` from `mergePolicies.catalog.exclude`, and remove `allowedFiles` from its bindings.
 
 ## The chart and file rename {#the-chart-and-file-rename}
```

- [ ] **Step 6: Commit**

```bash
git add internal/install website/content/docs/operate/upgrading.md
git commit -m "fix(install): keep the shipped docs-links policy"
```

### Task 2: A new install merges on a maintainer's approval

The docs say an approval merges within a minute. That needs `merge.approveToMerge`, which nothing turns on.

**Files:**
- Modify: `internal/install/factory.go`, `internal/install/repo.go`, `internal/app/maku_repo.go` (flag help)
- Test: `internal/install/repo_test.go`
- Regenerate: the three golden `factory/factory.yaml`
- Docs: `operate/upgrading.md`, `use/workflow/merging.md`, `use/repositories/onboard-a-repository.md`

**Interfaces:**
- Consumes: `shippedCatalog` (Task 1).
- Produces: `trueNode() *yaml.Node` in `internal/install/repo.go`; `mergeDefaults` holds the key `approveToMerge`.

- [ ] **Step 1: Write the failing tests**

```diff
# internal/install/repo_test.go
@@ -135,4 +135,5 @@ spec:
     revertWindow: 168h
     breaker: {window: 10, maxReverts: 1}
+    approveToMerge: true
 `
 	if string(repo) != want {
@@ -254,5 +255,5 @@ func TestRepoTreeAgreesWithInstall(t *testing.T) {
 	}
 	longMerge, _ := longObjs[0].Spec["merge"].(map[string]any)
-	for _, k := range []string{"mergerLogin", "verifyFor", "revertWindow", "breaker"} {
+	for _, k := range []string{"mergerLogin", "verifyFor", "revertWindow", "breaker", "approveToMerge"} {
 		if longMerge[k] == nil || !reflect.DeepEqual(longMerge[k], defaults[k]) {
 			t.Errorf("merge.%s: repo add --merge-defaults=false writes %v, install's mergeDefaults %v", k, longMerge[k], defaults[k])
@@ -324,4 +325,34 @@ func TestInstalledRepositoriesServeTheShippedCatalog(t *testing.T) {
 }
 
+// A maintainer's approval merges on a new install, and one repository can still turn it off.
+func TestInstallTurnsApproveToMergeOn(t *testing.T) {
+	file, manifests, err := FactoryObjects(inputs(t, "generic"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	gh := file["github"].(map[string]any)
+	gh["mergerAppIDFile"], gh["mergerKeyFile"] = gh["appIDFile"], gh["privateKeyFile"]
+	raw, _ := yamlDoc("", file)
+	objs, err := resources.Decode(manifests)
+	if err != nil {
+		t.Fatal(err)
+	}
+	for i := range objs {
+		objs[i].Generation = 1
+		if objs[i].Kind == resources.KindRepository && objs[i].Name == "docs" {
+			objs[i].Spec["merge"].(map[string]any)["approveToMerge"] = false
+		}
+	}
+	res, err := resources.Assemble(raw, slices.Concat(objs, shippedCatalog(t)))
+	if err != nil || len(res.Refused) > 0 {
+		t.Fatalf("%v\nrefused: %+v", err, res.Refused)
+	}
+	for name, want := range map[string]bool{"example/app": true, "example/docs": false} {
+		if got := res.Config.RepositoryFor(name).Merge.ApproveToMerge; got != want {
+			t.Errorf("%s: approveToMerge = %v, want %v", name, got, want)
+		}
+	}
+}
+
 // The Repository repo add writes is one the factory serves: assembled with install's file, its
 // Factory and the chart's catalog, it is accepted and evaluates the catalog in shadow. By default
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/install -run 'TestInstallTurns|TestRepoTree' -count=1`

Expected:

```text
--- FAIL: TestInstallTurnsApproveToMergeOn
    example/app: approveToMerge = false, want true
--- FAIL: TestRepoTreeWithoutMergeDefaultsCarriesTheSharedSettings
```

`TestRepoTreeAgreesWithInstall` fails too: neither side writes the key yet.

- [ ] **Step 3: Write the key in both forms**

```diff
# internal/app/maku_repo.go
@@ -202,5 +202,5 @@ func (r Maku) repoAdd(ctx context.Context, args []string) error {
 	fs.StringVar(&in.LeakScanCheck, "leak-scan-check", "", "the required check that scans for leaks (default: the first)")
 	fs.BoolVar(&in.Acknowledged, "acknowledge-private-code", false, "a private repository's code may go to the model provider (D3)")
-	mergeDefaults := fs.Bool("merge-defaults", true, "the Factory's spec.mergeDefaults carries mergerLogin, verifyFor, revertWindow and breaker, as maku install --print writes it; =false writes them into the Repository")
+	mergeDefaults := fs.Bool("merge-defaults", true, "the Factory's spec.mergeDefaults carries mergerLogin, verifyFor, revertWindow, breaker and approveToMerge, as maku install --print writes it; =false writes them into the Repository")
 	factoryApp := fs.String("factory-app", "", "the factory App's slug")
 	agentsApp := fs.String("agents-app", "", "the agents App's slug")
# internal/install/factory.go
@@ -125,9 +125,12 @@ const (
 
 // mergeDefaults is the Factory's spec.mergeDefaults: the merger is the factory App (the merger folded
-// in), and gateStatus and policyBot are left to the factory's defaults (true and false).
+// in), a maintainer's approval of the exact head merges it (a repository opts out with
+// merge.approveToMerge: false), and gateStatus and policyBot are left to the factory's defaults (true
+// and false).
 func mergeDefaults(factoryLogin string) map[string]any {
 	return map[string]any{
 		"mergerLogin": factoryLogin, "verifyFor": defaultVerifyFor, "revertWindow": defaultRevertWindow,
-		"breaker": map[string]any{"window": defaultBreakerWindow, "maxReverts": defaultBreakerMaxReverts},
+		"breaker":        map[string]any{"window": defaultBreakerWindow, "maxReverts": defaultBreakerMaxReverts},
+		"approveToMerge": true,
 	}
 }
# internal/install/repo.go
@@ -31,5 +31,5 @@ type RepoInputs struct {
 	FactoryLogin   string // the factory App's bot login: merge.mergerLogin
 	// NoMergeDefaults writes the merge settings every repository shares (mergerLogin, verifyFor,
-	// revertWindow, breaker) into the Repository, for a Factory with no spec.mergeDefaults: the
+	// revertWindow, breaker, approveToMerge) into the Repository, for a Factory with no spec.mergeDefaults: the
 	// factory refuses a Repository that lacks them and has no default to fill them. By default they
 	// are left to the Factory's spec.mergeDefaults, which maku install --print writes (Q15).
@@ -126,5 +126,5 @@ func repositoryNode(name string, in RepoInputs) *yaml.Node {
 		merge.Content = append(merge.Content, mapping(false, "mergerLogin", in.FactoryLogin, "verifyFor", defaultVerifyFor,
 			"revertWindow", defaultRevertWindow, "breaker", mapping(true, "window", intNode(defaultBreakerWindow),
-				"maxReverts", intNode(defaultBreakerMaxReverts))).Content...)
+				"maxReverts", intNode(defaultBreakerMaxReverts)), "approveToMerge", trueNode()).Content...)
 	}
 	spec := mapping(false, "factoryRef", in.Factory, "repository", in.Repository, "maintainers", flowList(in.Maintainers),
@@ -132,5 +132,5 @@ func repositoryNode(name string, in RepoInputs) *yaml.Node {
 	if in.Private {
 		spec.Content = append(spec.Content, strNode("privateCode"),
-			mapping(true, "acknowledged", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}))
+			mapping(true, "acknowledged", trueNode()))
 	}
 	return mapping(false, "apiVersion", "maku.ogenki.io/v1alpha1", "kind", string(resources.KindRepository),
@@ -149,4 +149,6 @@ func strNode(s string) *yaml.Node {
 }
 
+func trueNode() *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"} }
+
 func intNode(i int) *yaml.Node {
 	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(i)}
```

- [ ] **Step 4: Rewrite the goldens and run the package**

```bash
UPDATE_GOLDEN=1 go test ./internal/install -count=1
go test ./internal/install -count=1
```

Expected: `ok`. Each golden `factory/factory.yaml` gains one line, `approveToMerge: true`.

- [ ] **Step 5: Correct the pages**

````diff
# website/content/docs/operate/upgrading.md
@@ -149,4 +149,7 @@ status field only, but an older CRD drops what the factory writes there.
   it has. To move to the shipped one, in one change: delete the `MergePolicy` `docs-links`, remove
   `docs-links` from `mergePolicies.catalog.exclude`, and remove `allowedFiles` from its bindings.
+- **A new install merges on a maintainer's approval.** `maku install --print` writes
+  `approveToMerge: true` in the `Factory`'s `mergeDefaults`. An existing install keeps its setting: add
+  the key to turn it on, or set `merge.approveToMerge: false` on a `Repository` to keep it off there.
 
 ## The chart and file rename {#the-chart-and-file-rename}
# website/content/docs/use/repositories/onboard-a-repository.md
@@ -60,5 +60,5 @@ The fence file names the single `Factory` allowed to act on the repository ([The
 ## The Repository object
 
-Commit `factory/repository-my-service.yaml` to the GitOps path that reconciles your factory namespace (or apply it with `kubectl apply -f` while testing). Because `maku install --print` writes shared merge settings (`mergerLogin`, `verifyFor`, `revertWindow`, `breaker`) once on the `Factory`'s `spec.mergeDefaults` ([Write the install]({{< relref "/docs/install/_index.md#write-the-install-maku-install---print" >}})), the generated `Repository` stays twelve lines:
+Commit `factory/repository-my-service.yaml` to the GitOps path that reconciles your factory namespace (or apply it with `kubectl apply -f` while testing). Because `maku install --print` writes shared merge settings (`mergerLogin`, `verifyFor`, `revertWindow`, `breaker`, `approveToMerge`) once on the `Factory`'s `spec.mergeDefaults` ([Write the install]({{< relref "/docs/install/_index.md#write-the-install-maku-install---print" >}})), the generated `Repository` stays twelve lines:
 
 ```yaml
@@ -77,5 +77,5 @@ spec:
 ```
 
-If your `Factory` does not set `spec.mergeDefaults`, pass `--merge-defaults=false` to `maku repo add` so those four keys are written directly into `spec.merge` ([Factory resources]({{< relref "/docs/reference/merge-policies.md#factory-resources" >}})). Without explicit policy bindings, every catalog policy is evaluated in `shadow` mode on every agent pull request: the gate posts its decision record on the pull request without auto-merging.
+If your `Factory` does not set `spec.mergeDefaults`, pass `--merge-defaults=false` to `maku repo add` so those five keys are written directly into `spec.merge` ([Factory resources]({{< relref "/docs/reference/merge-policies.md#factory-resources" >}})). Without explicit policy bindings, every catalog policy is evaluated in `shadow` mode on every agent pull request: the gate posts its decision record on the pull request without auto-merging.
 
 If the repository is private or internal, `maku repo add` requires `--acknowledge-private-code` and writes `spec.privateCode.acknowledged: true` into the `Repository`. That field records the repository owner's agreement that repository contents are sent to the configured model providers ([Private code]({{< relref "/docs/install/_index.md#private-code" >}})). Without it, the factory refuses new tasks on private repositories.
# website/content/docs/use/workflow/merging.md
@@ -13,5 +13,7 @@ it, and how to make sure the commit that merges is the one you read.
 
 **The short version:** approve the pull request once the implementer has stopped, and the merger
-merges the commit you approved within a minute. No agent merges its own work.
+merges the commit you approved within a minute. No agent merges its own work. This needs
+`merge.approveToMerge: true`, which a new install has; without it, approve and merge on GitHub
+yourself.
 
 ## How a pull request gets merged {#flow}
````

- [ ] **Step 6: Commit, then open PR 1**

```bash
git add internal/install internal/app/maku_repo.go website/content/docs
git commit -m "feat(install): merge on a maintainer's approval by default"
task check
```

---

## PR 2: refuse what Maku cannot merge

### Task 3: `repo add` and `repo check` name the two limits

The gate merges into `main` only, and counts a check only when GitHub Actions posted it. Today both limits show up after onboarding: a `master` repository never merges on its own, and a CircleCI check makes each task wait up to 24 hours.

The refusal rests on evidence. It reads what was posted on the head of `main`:

| On `main`'s head, the required check is | `repo add` | `repo check` |
|---|---|---|
| Posted by GitHub Actions | Accepts | `PASS` |
| Posted only by another App, or as a commit status | Refuses | `FAIL`, with the fix |
| Not there (it may run on pull requests only) | Accepts | `PASS` |
| Unreadable | Accepts | `WARN`, with the fix |

**Files:**
- Create: `internal/app/maku_repo_target.go`
- Modify: `internal/app/maku_repo.go`, `internal/app/maku_repo_check.go`
- Test: `internal/app/maku_repo_test.go`, `internal/app/maku_repo_check_test.go`
- Docs: `use/repositories/onboard-a-repository.md`, `reference/merge-policies.md`

**Interfaces:**
- Consumes: `(Maku).readRepo`, `(Maku).ghJSON`, `repoLine`, `repoCheckFixes`.
- Produces: `branchRefusal(branch string) string`; `(Maku).checksRefusal(ctx context.Context, repo string, checks []string) (string, error)`; `(Maku).mergeTargetLine(ctx context.Context, repo string, obj *factoryv1.Repository) repoLine`; the codes `branch_not_main`, `checks_not_actions`, `merge_target_unread`.

- [ ] **Step 1: Write the failing tests**

```diff
# internal/app/maku_repo_check_test.go
@@ -14,4 +14,5 @@ import (
 
 	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/maku"
 	"github.com/Smana/maku/internal/preflight"
@@ -29,5 +30,6 @@ type fakeWorld struct {
 func repository(conds ...metav1.Condition) factoryv1.Repository {
 	return factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "my-service", Namespace: "maku"},
-		Spec:   factoryv1.RepositorySpec{FactoryRef: "agent-factory", Repository: "acme/my-service"},
+		Spec: factoryv1.RepositorySpec{FactoryRef: "agent-factory", Repository: "acme/my-service",
+			Merge: &config.Merge{RequiredChecks: []string{"ci"}}},
 		Status: factoryv1.RepositoryStatus{Conditions: conds}}
 }
@@ -125,4 +127,12 @@ func TestRepoCheck(t *testing.T) {
 			w.gh.fence = ghReply{200, `{"encoding":"base64","content":"` + b64("factory: agent-factory\nextra: 1\n") + `"}`}
 		}), 1, "Fix: the file is one line: factory: agent-factory"},
+		"the merge target": {healthy, 0, "PASS  merge-target   main, on GitHub Actions checks"},
+		"a master branch": {with(healthy, func(w *fakeWorld) {
+			w.gh.repo = ghReply{200, `{"default_branch":"master","visibility":"public"}`}
+		}), 1, "FAIL  merge-target   its default branch is master: Maku merges into main only"},
+		"another CI": {with(healthy, func(w *fakeWorld) { w.gh.runs = circleRuns }), 1,
+			"FAIL  merge-target   ci is not posted by GitHub Actions: Maku merges on GitHub Actions checks only"},
+		"CI unread": {with(healthy, func(w *fakeWorld) { w.gh.runs = forbidden }), 1,
+			"WARN  merge-target   cannot read what posted the checks on main: GET repos/acme/my-service/commits/main/check-runs?per_page=100: HTTP 403"},
 		"ready":              {healthy, 0, "PASS  readiness      .github/agent-checks.yaml, mise.toml and AGENTS.md are on the default branch"},
 		"no checks":          {with(healthy, func(w *fakeWorld) { w.gh.checks = notFound }), 1, "WARN  readiness      missing on the default branch: .github/agent-checks.yaml"},
# internal/app/maku_repo_test.go
@@ -31,4 +31,5 @@ type fakeGH struct {
 	repo, rules, protection, fence, newFence ghReply
 	checks, mise, agents                     ghReply // the readiness files: present unless set
+	runs, statuses                           ghReply // what CI posted on main's head: ci from GitHub Actions unless set
 	calls                                    *[]string
 }
@@ -51,4 +52,8 @@ func (f fakeGH) api(_ context.Context, path string) (int, []byte, error) {
 	case "repos/acme/my-service/branches/main/protection/required_status_checks":
 		return or(f.protection, notProtected)
+	case "repos/acme/my-service/commits/main/check-runs?per_page=100":
+		return or(f.runs, ghReply{200, `{"check_runs":[{"name":"ci","app":{"slug":"github-actions"}}]}`})
+	case "repos/acme/my-service/commits/main/status?per_page=100":
+		return or(f.statuses, ghReply{200, `{"statuses":[]}`})
 	case "repos/acme/my-service/contents/.github/agent-factory.yaml?ref=main":
 		return or(f.fence, ghReply{200, `{"encoding":"base64","content":"ZmFjdG9yeTogYWdlbnQtZmFjdG9yeQo="}`})
@@ -135,4 +140,46 @@ func TestRepoAddUnreadableChecksFails(t *testing.T) {
 }
 
+// circleRuns and circleStatus are ci posted by CircleCI, as a check run and as a commit status.
+var (
+	circleRuns   = ghReply{200, `{"check_runs":[{"name":"ci","app":{"slug":"circleci-checks"}}]}`}
+	circleStatus = ghReply{200, `{"statuses":[{"context":"ci"}]}`}
+	noRuns       = ghReply{200, `{"check_runs":[]}`}
+)
+
+// Maku merges into main only, on checks GitHub Actions posted: repo add refuses the rest by name,
+// before it writes a file. A check nothing on main's head shows is not refused: it may run on pull
+// requests only.
+func TestRepoAddRefusesWhatMakuCannotMerge(t *testing.T) {
+	const branch = "acme/my-service: its default branch is master: Maku merges into main only"
+	const foreign = "acme/my-service: ci is not posted by GitHub Actions: Maku merges on GitHub Actions checks only"
+	for name, c := range map[string]struct {
+		gh   fakeGH
+		want string // "" accepts
+	}{
+		"a master branch":              {fakeGH{repo: ghReply{200, `{"default_branch":"master","visibility":"public"}`}}, branch},
+		"a check run of another App":   {fakeGH{runs: circleRuns}, foreign},
+		"a commit status":              {fakeGH{runs: noRuns, statuses: circleStatus}, foreign},
+		"GitHub Actions":               {fakeGH{}, ""},
+		"both post the same name":      {fakeGH{statuses: circleStatus}, ""},
+		"a check main's head lacks":    {fakeGH{runs: noRuns}, ""},
+		"main's checks are unreadable": {fakeGH{runs: forbidden}, ""},
+	} {
+		dir := t.TempDir()
+		err := runRepoAdd(t, c.gh, "acme/my-service", "--out", dir, "--check", "ci")
+		if c.want == "" {
+			if err != nil {
+				t.Errorf("%s: %v", name, err)
+			}
+			continue
+		}
+		if err == nil || !strings.Contains(err.Error(), c.want) {
+			t.Errorf("%s: got %v, want %q", name, err, c.want)
+		}
+		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
+			t.Errorf("%s: wrote %d files", name, len(entries))
+		}
+	}
+}
+
 func TestRepoAddNoRequiredChecksFails(t *testing.T) { // readable, and empty
 	err := runRepoAdd(t, fakeGH{}, "acme/my-service", "--out", t.TempDir())
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/app -run 'TestRepoAdd|TestRepoCheck' -count=1`

Expected: `TestRepoCheck` fails on `the merge target`, `a master branch`, `another CI` and `CI unread`, and `TestRepoAddRefusesWhatMakuCannotMerge` on its three refusals.

- [ ] **Step 3: Write the shared rule**

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/preflight"
)

// mergeBranch is the one branch the merge gate merges into.
const mergeBranch = "main"

// actionsSlug is GitHub Actions' App slug: the gate counts a check only when that App posted it.
const actionsSlug = "github-actions"

// branchRefusal says why Maku cannot merge into branch; "" when it can.
func branchRefusal(branch string) string {
	if branch == mergeBranch {
		return ""
	}
	return fmt.Sprintf("its default branch is %s: Maku merges into main only", branch)
}

// checksRefusal says which of checks the merge gate would never count, from what CI posted on main's
// head: a check run of another App, or a commit status. "" when none is. A check main's head does not
// show is not refused: it may run on pull requests only. err is a head that cannot be read.
func (r Maku) checksRefusal(ctx context.Context, repo string, checks []string) (string, error) {
	head := "repos/" + repo + "/commits/" + mergeBranch
	var runs struct {
		CheckRuns []struct {
			Name string `json:"name"`
			App  struct {
				Slug string `json:"slug"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	if err := r.ghJSON(ctx, head+"/check-runs?per_page=100", &runs); err != nil {
		return "", err
	}
	var status struct {
		Statuses []struct {
			Context string `json:"context"`
		} `json:"statuses"`
	}
	if err := r.ghJSON(ctx, head+"/status?per_page=100", &status); err != nil {
		return "", err
	}
	actions, other := map[string]bool{}, map[string]bool{}
	for _, c := range runs.CheckRuns {
		if c.App.Slug == actionsSlug {
			actions[c.Name] = true
		} else {
			other[c.Name] = true
		}
	}
	for _, s := range status.Statuses {
		other[s.Context] = true
	}
	foreign := slices.DeleteFunc(slices.Clone(checks), func(c string) bool { return actions[c] || !other[c] })
	if len(foreign) == 0 {
		return "", nil
	}
	return strings.Join(foreign, ", ") + " is not posted by GitHub Actions: Maku merges on GitHub Actions checks only", nil
}

// mergeTargetLine is repo check's line for the two limits repo add refuses on. The checks are the
// Repository's own; without a Repository only the branch is read.
func (r Maku) mergeTargetLine(ctx context.Context, repo string, obj *factoryv1.Repository) repoLine {
	line := func(o preflight.Outcome, code, msg string) repoLine {
		return repoLine{check: "merge-target", outcome: o, code: code, message: msg}
	}
	g, err := r.readRepo(ctx, repo)
	if err != nil {
		return line(preflight.Warn, "merge_target_unread", err.Error())
	}
	if why := branchRefusal(g.DefaultBranch); why != "" {
		return line(preflight.Fail, "branch_not_main", why)
	}
	if obj == nil || obj.Spec.Merge == nil || len(obj.Spec.Merge.RequiredChecks) == 0 {
		return line(preflight.Pass, "", "main")
	}
	why, err := r.checksRefusal(ctx, repo, obj.Spec.Merge.RequiredChecks)
	switch {
	case err != nil:
		return line(preflight.Warn, "merge_target_unread", "cannot read what posted the checks on main: "+err.Error())
	case why != "":
		return line(preflight.Fail, "checks_not_actions", why)
	}
	return line(preflight.Pass, "", "main, on GitHub Actions checks")
}
```

- [ ] **Step 4: Call it from both commands**

```diff
# internal/app/maku_repo.go
@@ -231,4 +231,7 @@ func (r Maku) repoAdd(ctx context.Context, args []string) error {
 		return err
 	}
+	if why := branchRefusal(g.DefaultBranch); why != "" {
+		return fmt.Errorf("repo add: %s: %s", in.Repository, why)
+	}
 	in.Private = g.Private || (g.Visibility != "" && g.Visibility != "public")
 	in.RequiredChecks = checks
@@ -241,4 +244,8 @@ func (r Maku) repoAdd(ctx context.Context, args []string) error {
 		return fmt.Errorf("%s: no required check: the factory merges on one: require a check on %s, or pass --check NAME", in.Repository, g.DefaultBranch)
 	}
+	// An unreadable head refuses nothing: repo check says it again, with the factory installed.
+	if why, err := r.checksRefusal(ctx, in.Repository, in.RequiredChecks); err == nil && why != "" {
+		return fmt.Errorf("repo add: %s: %s", in.Repository, why)
+	}
 	if in.LeakScanCheck == "" {
 		in.LeakScanCheck = in.RequiredChecks[0]
# internal/app/maku_repo_check.go
@@ -66,4 +66,7 @@ var repoCheckFixes = map[string]string{
 	"toolchain_missing":       "pin the checks' tools in mise.toml: the sandbox installs them from it.",
 	"agents_missing":          "add AGENTS.md: how to build, test and lint this repository, in a few lines.",
+	"branch_not_main":         "rename the default branch to main (GitHub redirects the old name), or merge this repository's pull requests by hand.",
+	"checks_not_actions":      "require a check that a GitHub Actions workflow posts, or merge this repository's pull requests by hand.",
+	"merge_target_unread":     "run gh auth login with an account that can read the repository's checks, then run again.",
 	"readiness_unread":        "run gh auth login with an account that can read the repository, then run again.",
 
@@ -122,5 +125,5 @@ func (r Maku) repoCheck(ctx context.Context, args []string) error {
 		lines = append(lines, capLine)
 	}
-	lines = append(lines, r.readinessLine(ctx, repo), line)
+	lines = append(lines, r.readinessLine(ctx, repo), r.mergeTargetLine(ctx, repo, repoObj), line)
 	lines = append(lines, factoryLines(ctx, c, *ns, repo)...)
 
```

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/app -run 'TestRepoAdd|TestRepoCheck' -count=1`

Expected: `ok`.

- [ ] **Step 6: Correct the onboarding page and the check table**

The page also described the ruleset wrongly (its name, its rules, who bypasses it), and its first issue had no acceptance check, so the task came back with a question.

````diff
# website/content/docs/reference/merge-policies.md
@@ -289,5 +289,5 @@ policies:
 | Field | Where set | Reported by | When read and what happens |
 |---|---|---|---|
-| `requiredChecks` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Any CI check or status on the PR head | Fixed base before any policy runs: pending waits; cancelled re-runs up to `merge.checkReruns`; red starts a fix run up to `merge.fixRuns`, then hands off `ci_red` |
+| `requiredChecks` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | GitHub Actions check run on the PR head: another App's check or a commit status never counts | Fixed base before any policy runs: pending waits; cancelled re-runs up to `merge.checkReruns`; red starts a fix run up to `merge.fixRuns`, then hands off `ci_red` |
 | `verifyChecks` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Main-branch push CI on the merge commit | Watched after an auto-merge for `merge.verifyFor`: green ends `Done`; red reverts the merge (`main_red`) |
 | `leakScanCheck` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Secret scanner check run (must also appear in `requiredChecks` and `verifyChecks`) | First check in the fixed base and post-merge verification: red escalates immediately (`secret_scan_red`) with no fix run |
# website/content/docs/use/repositories/onboard-a-repository.md
@@ -19,4 +19,12 @@ You need a running Maku install ([Install on your cluster]({{< relref "/docs/ins
 Run `maku repo add` with the repository's `owner/name`, an output directory, and the slugs of your install's two GitHub Apps:
 
+Maku merges a repository's pull requests only when both of these hold, and `maku repo add` refuses one
+that lacks either:
+
+| Needs | Because |
+|---|---|
+| A default branch named `main` | The merge gate merges into `main` only |
+| Required checks posted by GitHub Actions | A check from another CI (CircleCI, Jenkins) or a commit status never counts, so a pull request would wait for it, then go to a person |
+
 ```bash
 maku repo add acme/my-service \
@@ -91,9 +99,9 @@ bash ./onboard-my-service/github/apply-ruleset.sh
 ```
 
-The script is idempotent: it creates (or updates) a default-branch ruleset named `maku-merge-gate` that requires the `maku/merge-gate` status check pinned to your factory App's `integration_id`, blocks force-pushes and branch deletion, and lists the factory App as a bypass actor so its merge call succeeds once the gate arms ([Branch protection for the merge gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})).
+The script is idempotent: it creates (or updates) a default-branch ruleset named `default branch: the merge gate, for agent pull requests`. Its one rule requires the `maku/merge-gate` status check, pinned to your factory App's `integration_id`. The factory App and the repository's maintain, write and admin roles may bypass it on a pull request, so people still merge their own work. It does not block force-pushes or branch deletion: keep your own ruleset for those ([Branch protection for the merge gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})).
 
 ## The first task
 
-Once the `Repository` resource has reconciled and the factory has run a fence pass, verify all six onboarding seams with `maku repo check`:
+Once the `Repository` resource has reconciled and the factory has run a fence pass, verify every onboarding seam with `maku repo check`:
 
 ```bash
@@ -101,9 +109,10 @@ maku repo check acme/my-service --namespace maku
 ```
 
-`maku repo check` reads `.github/maku.yaml` and the readiness files ([Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}})) on the default branch via `gh`, checks the `Repository`'s `Accepted` and `BindingsValid` conditions in the cluster, and queries the factory pod's `/preflight?repository=acme/my-service` endpoint for the repository's `apps`, `merge-gate`, and `private-code` checks. In `.github/agent-checks.yaml`, individual steps may declare optional `paths` regular expressions so only diff-relevant steps run, and step scripts may exit `77` to report `skip` with their last non-empty output line as the reason:
+`maku repo check` reads `.github/maku.yaml` and the readiness files ([Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}})) on the default branch via `gh`, checks that Maku can merge there (`merge-target`), checks the `Repository`'s `Accepted` and `BindingsValid` conditions in the cluster, and queries the factory pod's `/preflight?repository=acme/my-service` endpoint for the repository's `apps`, `merge-gate`, and `private-code` checks. In `.github/agent-checks.yaml`, individual steps may declare optional `paths` regular expressions so only diff-relevant steps run, and step scripts may exit `77` to report `skip` with their last non-empty output line as the reason:
 
 ```text
 PASS  fence          .github/maku.yaml names agent-factory
 PASS  readiness      .github/agent-checks.yaml, mise.toml and AGENTS.md are on the default branch
+PASS  merge-target   main, on GitHub Actions checks
 PASS  repository     Accepted
 PASS  apps           all served repositories have both App installations
@@ -114,3 +123,16 @@ PASS  private-code   every served repository is public or acknowledged
 If any line prints `FAIL` or `WARN`, `maku repo check` exits `1` and prints a `Fix:` line naming the file or command to run.
 
-When all six checks pass, create the `factory/ready` label in `acme/my-service` (and, if you want to pin workflows from GitHub, `workflow:quick`, `workflow:standard`, and `workflow:careful`). Open a small issue and apply `factory/ready` from a maintainer account listed in `spec.maintainers` ([Triggers]({{< relref "/docs/concepts/factory.md#triggers" >}})). Within one poll interval, the factory creates a `Task` and a `Room`, posts the room link on the issue, runs the agent in its sandbox, and opens a pull request with a shadow merge-gate decision record.
+When every check passes, create the `factory/ready` label in `acme/my-service` (and, if you want to pin workflows from GitHub, `workflow:quick`, `workflow:standard`, and `workflow:careful`). Open a small issue with the three headings a run needs, for example:
+
+```markdown
+## What is wrong
+README.md says the service listens on 8080. It listens on 9090 since v2.
+
+## What it should be
+README.md names port 9090.
+
+## Acceptance check
+- `grep -n 8080 README.md` finds nothing.
+```
+
+Without `## Acceptance check`, the task comes back to you with a question ([Write an issue]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}})). Apply `factory/ready` from a maintainer account listed in `spec.maintainers` ([Triggers]({{< relref "/docs/concepts/factory.md#triggers" >}})). Within one poll interval, the factory creates a `Task` and a `Room`, posts the room link on the issue, runs the agent in its sandbox, and opens a pull request with a shadow merge-gate decision record.
````

- [ ] **Step 7: Check the docs and commit**

```bash
hack/docs.sh && hack/vocabulary.sh && hack/claims.sh
git add internal/app website/content/docs
git commit -m "feat(cli): refuse a repository Maku cannot merge"
task check
```

- [ ] **Step 8: Open the two issues (the owner, by hand)**

Demand from adopters decides which limit goes first. Titles and bodies:

| Title | Body |
|---|---|
| `Merge into a default branch other than main` | `maku repo add` refuses such a repository. More than twenty places in the factory name `main` (`grep -rn '"main"' internal/factory --include=*.go`), among them the merge gate, the diff base, adoption, reverts and drills. Say here if you need it, with your branch's name. |
| `Count required checks from another CI than GitHub Actions` | `maku repo add` refuses them: the gate trusts a check only when GitHub Actions posted it, so that nobody else can post a green one. Supporting another App needs a trusted list per repository. Say here which CI you use. |

---

## PR 3: comments name the policy

### Task 4: Post-merge comments name the policy that merged

A merge is decided on the policy its diff matched. The revert, drill, demotion, monitor and follow-up comments print the class that triage predicted instead, often `review`, and end with internal codes such as `(R41)`. Room links say "tailnet only", which is true of one platform.

**Files:**
- Modify: `internal/factory/narrate/narrate.go`, `internal/factory/finding/finding.go`, `internal/factory/api/tasks.go`
- Test: `internal/factory/narrate/narrate_test.go`, `internal/factory/finding/finding_test.go`, `internal/factory/reconciler/merge_test.go`

**Interfaces:**
- Produces: `mergedPolicy(t *v1alpha1.Task) string` in `narrate`. Comment keys do not change, so nothing is posted twice.

- [ ] **Step 1: Write the failing test** (add `"regexp"` to the imports)

```diff
# internal/factory/narrate/narrate_test.go
@@ -12,4 +12,5 @@ import (
 	"net/http"
 	"os"
+	"regexp"
 	"slices"
 	"strings"
@@ -1163,2 +1164,35 @@ func TestBudgetAdviceNeverOffersADeeperRetryThatCannotRun(t *testing.T) {
 	}
 }
+
+// specCode is a design document's numbered decision, such as R41: it means nothing on an issue.
+var specCode = regexp.MustCompile(`\([A-Z]{1,2}\d+\)`)
+
+// A merge is decided on the policy its diff matched, which is often not the class triage predicted:
+// what is posted about that merge names the policy.
+func TestPostMergeCommentsNameThePolicyThatMerged(t *testing.T) {
+	tk := &v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1"}, Spec: v1alpha1.TaskSpec{PredictedClass: "review"},
+		Status: v1alpha1.TaskStatus{PullRequest: &v1alpha1.PullRequestRef{Number: 12, Policy: "docs-links"}}}
+	for name, e := range map[string]Event{
+		"revert":     RevertOpened(tk, 13, "main_red", false),
+		"drill":      RevertOpened(tk, 13, "maintainer_revert", true),
+		"drilled":    ClassDrill(tk),
+		"demoted":    ClassDemoted(tk, 10, 1),
+		"monitor":    MonitorVerdict(tk, 12, "regression", []string{"main CI: red"}, false, true),
+		"monitor, 0": MonitorVerdict(tk, 12, "regression", []string{"main CI: red"}, false, false),
+		"follow-up":  FollowUpFound(tk, 12, 14, false),
+	} {
+		if strings.Contains(e.Body, "`review`") {
+			t.Errorf("%s names the predicted class: %s", name, e.Body)
+		}
+		if name != "drill" && !strings.Contains(e.Body, "`docs-links`") {
+			t.Errorf("%s does not name the policy: %s", name, e.Body)
+		}
+		if m := specCode.FindString(e.Body); m != "" || strings.Contains(e.Body, "class") {
+			t.Errorf("%s uses an internal word (%q or class): %s", name, m, e.Body)
+		}
+	}
+	tk.Status.PullRequest.Policy = "" // merged before the policy was recorded
+	if b := ClassDemoted(tk, 10, 1).Body; !strings.Contains(b, "`review`") {
+		t.Errorf("without a recorded policy, the predicted class stands: %s", b)
+	}
+}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/narrate -run TestPostMerge -count=1`

Expected, among others:

```text
revert names the predicted class: … Auto-merge of the class `review` goes back to human review …
demoted uses an internal word ("(R41)" or class): …
```

- [ ] **Step 3: Read the policy from the pull request's status**

```diff
# internal/factory/api/tasks.go
@@ -516,5 +516,5 @@ func (s *Server) admitTask(ctx context.Context, cfg *config.Config, sp *config.S
 		return http.StatusCreated, body, nil
 	}
-	footer := fmt.Sprintf("\n\n---\nFiled by the agent factory, sponsored by @%s through %s. Its room: %s/r/%s (tailnet only).",
+	footer := fmt.Sprintf("\n\n---\nFiled by the agent factory, sponsored by @%s through %s. Its room: %s/r/%s (sign-in required).",
 		login, sp.Principal(), strings.TrimSuffix(cfg.RoomsURL, "/"), name)
 	// Past the Task, a client that hangs up must not orphan the issue: filing and linking outlive ctx.
# internal/factory/finding/finding.go
@@ -57,5 +57,5 @@ func StubIssue(alert, resourceRef, severity, verdict string, confidence float64,
 	a, ref, sev := LabelSafe(alert), LabelSafe(resourceRef), LabelSafe(severity)
 	body = fmt.Sprintf("RunLore reported **%s** on `%s` (alert `%s`, verdict `%s`, confidence %.2f).\n\n"+
-		"Agent factory task `%s` investigates it. The finding and the work stay in its room: %s/r/%s (tailnet only).\n\n"+
+		"Agent factory task `%s` investigates it. The finding and the work stay in its room: %s/r/%s (sign-in required).\n\n"+
 		"Apply `factory/stop` to stop it.", sev, ref, a, verdict, confidence,
 		task, strings.TrimSuffix(roomsURL, "/"), task)
# internal/factory/narrate/narrate.go
@@ -225,5 +225,5 @@ func Started(t *v1alpha1.Task, s runs.Spec, roomsURL string) Event {
 	body := fmt.Sprintf("Maku task `%s` started the %s's run `%s` on branch `%s`.\n\n"+
 		"- Budget: %s\n"+
-		"- Watch: %s/r/%s (tailnet only)\n"+
+		"- Watch: %s/r/%s (sign-in required)\n"+
 		"- Stop: apply the label `factory/stop`",
 		t.Name, persona, s.RunID, s.Branch, budget,
@@ -249,5 +249,5 @@ func ProposalReady(t *v1alpha1.Task, roomsURL string, starts bool) Event {
 	if starts {
 		return Event{Key: "proposal", Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s`: the triager proposes a change. Read the "+
-			"proposal in the room, %s/r/%s (tailnet only). If it is safe to publish, label this issue `factory/publish`: "+
+			"proposal in the room, %s/r/%s (sign-in required). If it is safe to publish, label this issue `factory/publish`: "+
 			"the factory files the proposal as a new issue and the fix starts at once, charged to you. "+
 			"Nothing else starts from this finding.",
@@ -255,5 +255,5 @@ func ProposalReady(t *v1alpha1.Task, roomsURL string, starts bool) Event {
 	}
 	return Event{Key: "proposal", Class: ClassNeedsYou, Body: fmt.Sprintf("Agent factory task `%s`: the triager proposes a change. Read the "+
-		"proposal in the room, %s/r/%s (tailnet only). If it is safe to publish, label this issue `factory/publish`: "+
+		"proposal in the room, %s/r/%s (sign-in required). If it is safe to publish, label this issue `factory/publish`: "+
 		"the factory files the proposal as a new issue, which you read before you label it `factory/ready`. "+
 		"Nothing else starts from this finding.",
@@ -270,5 +270,5 @@ func ReviewPosted(t *v1alpha1.Task, v rooms.Verdict, roomsURL string) Event {
 	switch {
 	case t.Spec.DataClass != "public":
-		body = fmt.Sprintf("_The review notes stay in the room (%s/r/%s, tailnet only): the task's data class is not public._",
+		body = fmt.Sprintf("_The review notes stay in the room (%s/r/%s, sign-in required): the task's data class is not public._",
 			strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
 	case strings.TrimSpace(v.Text) == "":
@@ -287,5 +287,5 @@ func FindingsPosted(t *v1alpha1.Task, findings, roomsURL string) Event {
 	var body string
 	if t.Spec.DataClass != "public" {
-		body = fmt.Sprintf("_The findings stay in the room (%s/r/%s, tailnet only): the task's data class is not public._",
+		body = fmt.Sprintf("_The findings stay in the room (%s/r/%s, sign-in required): the task's data class is not public._",
 			strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
 	} else {
@@ -522,5 +522,5 @@ const maxRevisedFiles = 20
 // task names out of the pull request, that the scope changed and a maintainer must confirm it.
 func Revised(t *v1alpha1.Task, rv Revision, roomsURL string) Event {
-	room := fmt.Sprintf("%s/r/%s (tailnet only)", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
+	room := fmt.Sprintf("%s/r/%s (sign-in required)", strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)
 	key := fmt.Sprintf("revised-%d", len(t.Status.Runs))
 	if rv.Head == "" || rv.Head == rv.From {
@@ -885,5 +885,5 @@ func Held(t *v1alpha1.Task, reason, roomsURL string) Event {
 	}
 	return Event{Key: fmt.Sprintf("hold-%d-%d", len(t.Status.Runs), t.Status.Retries), Class: class,
-		Body: fmt.Sprintf("Agent factory task `%s` waits: %s. Its next run starts once the room is free: %s/r/%s (tailnet only).",
+		Body: fmt.Sprintf("Agent factory task `%s` waits: %s. Its next run starts once the room is free: %s/r/%s (sign-in required).",
 			t.Name, Reason(reason), strings.TrimSuffix(roomsURL, "/"), t.Status.RoomRef)}
 }
@@ -912,4 +912,13 @@ func CIExhausted(t *v1alpha1.Task, names []string) Event {
 }
 
+// mergedPolicy is the policy t's pull request merged under: the one its diff matched, or the predicted
+// class on a Task merged before the policy was recorded.
+func mergedPolicy(t *v1alpha1.Task) string {
+	if t.Status.PullRequest != nil && t.Status.PullRequest.Policy != "" {
+		return t.Status.PullRequest.Policy
+	}
+	return t.Spec.PredictedClass
+}
+
 // RevertOpened announces the merger-authored revert of an auto-merged pull request (§6.4). A drill's
 // says the breaker does not count it (AM6).
@@ -917,10 +926,10 @@ func RevertOpened(t *v1alpha1.Task, number int, why string, drill bool) Event {
 	if drill { // AM6: the breaker does not count a drill, so the class is not sent back to human review
 		return Event{Key: "revert", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s` opened #%d to revert this pull request: %s. "+
-			"The pull request carries `factory/drill`, so the revert is a drill: the class's breaker does not count it (AM6).",
+			"The pull request carries `factory/drill`, so the revert is a drill: the policy's breaker does not count it.",
 			t.Name, number, Reason(why))}
 	}
 	return Event{Key: "revert", Class: ClassChanged, Body: fmt.Sprintf("Agent factory task `%s` opened #%d to revert this pull request: %s. "+
-		"Auto-merge of the class `%s` goes back to human review until its recent merges pass without a revert (R41).",
-		t.Name, number, Reason(why), t.Spec.PredictedClass)}
+		"Policy `%s` goes back to human review until its recent merges pass without a revert.",
+		t.Name, number, Reason(why), mergedPolicy(t))}
 }
 
@@ -929,6 +938,6 @@ func RevertOpened(t *v1alpha1.Task, number int, why string, drill bool) Event {
 func ClassDrill(t *v1alpha1.Task) Event {
 	return Event{Key: "drill-" + t.Name, Class: ClassChanged, Body: fmt.Sprintf("Agent factory: an auto-merge of `%s` was reverted as a drill "+
-		"(task `%s`, #%d). The pull request carries `factory/drill`, so the class's breaker does not count the revert (AM6).",
-		t.Spec.PredictedClass, t.Name, t.Status.PullRequest.Number)}
+		"(task `%s`, #%d). The pull request carries `factory/drill`, so the policy's breaker does not count the revert.",
+		mergedPolicy(t), t.Name, t.Status.PullRequest.Number)}
 }
 
@@ -936,7 +945,7 @@ func ClassDrill(t *v1alpha1.Task) Event {
 func ClassDemoted(t *v1alpha1.Task, window, maxReverts int) Event {
 	return Event{Key: "demoted-" + t.Name, Class: ClassChanged, Body: fmt.Sprintf("Agent factory: an auto-merge of `%s` was reverted "+
-		"(task `%s`, #%d). It counts toward the class's breaker: `%s` goes to human review while %d or more of its "+
-		"last %d merges are reverts, and maintainers' merges of the class count toward that window (R41).",
-		t.Spec.PredictedClass, t.Name, t.Status.PullRequest.Number, t.Spec.PredictedClass, maxReverts, window)}
+		"(task `%s`, #%d). It counts toward the policy's breaker: `%s` goes to human review while %d or more of its "+
+		"last %d merges are reverts, and maintainers' merges under the policy count toward that window.",
+		mergedPolicy(t), t.Name, t.Status.PullRequest.Number, mergedPolicy(t), maxReverts, window)}
 }
 
@@ -960,10 +969,10 @@ func MonitorVerdict(t *v1alpha1.Task, n int, verdict string, why []string, contr
 		word = "quiet"
 	}
-	body := fmt.Sprintf("Agent factory monitor of #%d (`%s`): **%s**. %s", n, t.Spec.PredictedClass, word, strings.Join(why, " · "))
+	body := fmt.Sprintf("Agent factory monitor of #%d (`%s`): **%s**. %s", n, mergedPolicy(t), word, strings.Join(why, " · "))
 	if verdict == "regression" {
 		if demotes {
-			body += "\n\nThe policy goes back to a maintainer at its next decision (breaker.maxFollowUps); nothing is reverted (MC7)."
+			body += "\n\nThe policy goes back to a maintainer at its next decision (breaker.maxFollowUps); nothing is reverted."
 		} else {
-			body += "\n\nbreaker.maxFollowUps is 0: this regression is recorded but not counted toward the breaker; nothing is reverted (MC7)."
+			body += "\n\nbreaker.maxFollowUps is 0: this regression is recorded but not counted toward the breaker; nothing is reverted."
 		}
 	}
@@ -982,5 +991,5 @@ func FollowUpIssue(task string, pr int, alert, originRoom, roomsURL string) (tit
 	a := finding.LabelSafe(alert)
 	body = fmt.Sprintf("RunLore reports that the fix in #%d did not hold: alert `%s` is still firing after the merge.\n\n"+
-		"The finding and its evidence stay in the room of the task that proposed it: %s/r/%s (tailnet only).",
+		"The finding and its evidence stay in the room of the task that proposed it: %s/r/%s (sign-in required).",
 		pr, a, strings.TrimSuffix(roomsURL, "/"), originRoom) + "\n\n" + FollowUpMarker(task)
 	return fmt.Sprintf("RunLore: the fix in #%d did not hold (%s)", pr, a), body
@@ -994,6 +1003,6 @@ func FollowUpFound(t *v1alpha1.Task, m, later int, control bool) Event {
 		key += " control"
 	}
-	return Event{Key: key, Class: ClassChanged, Body: fmt.Sprintf("#%d changed lines #%d introduced within the monitor's window (`%s`): counted as a follow-up fix (MC8).",
-		later, m, t.Spec.PredictedClass)}
+	return Event{Key: key, Class: ClassChanged, Body: fmt.Sprintf("#%d changed lines #%d introduced within the monitor's window (`%s`): counted as a follow-up fix.",
+		later, m, mergedPolicy(t))}
 }
 
```

- [ ] **Step 4: Update the texts two other tests pin**

```diff
# internal/factory/finding/finding_test.go
@@ -21,5 +21,5 @@ func TestStubIssue(t *testing.T) {
 	}
 	want := "RunLore reported **crit_ical** on `apps/web__x__y_` (alert `Kube_b_Pod`, verdict `action_required`, confidence 0.90).\n\n" +
-		"Agent factory task `abcdefgh` investigates it. The finding and the work stay in its room: https://rooms.example/r/abcdefgh (tailnet only).\n\n" +
+		"Agent factory task `abcdefgh` investigates it. The finding and the work stay in its room: https://rooms.example/r/abcdefgh (sign-in required).\n\n" +
 		"Apply `factory/stop` to stop it."
 	if body != want {
# internal/factory/reconciler/merge_test.go
@@ -461,9 +461,9 @@ func TestAMaintainersRevertAfterDone(t *testing.T) {
 			}
 			pr, ctl := strings.Join(g.f.Comments(12), "\n"), strings.Join(g.f.Comments(1), "\n")
-			const drillPR, drillCtl = "a drill: the class's breaker does not count it", "reverted as a drill"
+			const drillPR, drillCtl = "a drill: the policy's breaker does not count it", "reverted as a drill"
 			if strings.Contains(pr, drillPR) != drill || strings.Contains(pr, "goes back to human review") == drill {
 				t.Fatalf("pull request (drill %v): %q", drill, pr)
 			}
-			if strings.Contains(ctl, drillCtl) != drill || strings.Contains(ctl, "counts toward the class's breaker") == drill {
+			if strings.Contains(ctl, drillCtl) != drill || strings.Contains(ctl, "counts toward the policy's breaker") == drill {
 				t.Fatalf("control issue (drill %v): %q", drill, ctl)
 			}
```

- [ ] **Step 5: Run the tests**

```bash
go test ./internal/factory/narrate ./internal/factory/finding ./internal/factory/api -count=1
go test ./internal/factory/reconciler -run 'Revert|Demot|Drill|Monitor|FollowUp' -count=1
```

Expected: `ok` four times.

- [ ] **Step 6: Commit**

```bash
git add internal/factory
git commit -m "fix(factory): name the policy that merged in its comments"
task check
```

---

## PR 4: alert links

### Task 5: Every alert opens a page that exists

The docs moved to maku.build, and the 58 rendered `runbook_url` values still point at files that are gone from the repository. One of them names a section that never existed.

**Files:**
- Modify: `charts/agent-factory/files/rules/*.yaml`, `templates/monitoring-rules.yaml`, `templates/monitoring-logs-rules.yaml`, `values.yaml`, `values.schema.json`
- Modify: `internal/factory/narrate/{narrate,sandbox}.go`, `internal/app/{maku_policy_online,maku_repo_check}.go`
- Test: `charts/agent-factory/tests/monitoring.sh`, `tests/monitoring/annotations.test.yaml`, `tests/render.sh`, `internal/app/{maku_policy_online,maku_repo_check}_test.go`
- Regenerate: `charts/agent-factory/tests/golden/production-cnref-like.yaml`
- Docs: `operate/failures.md`, `operate/upgrading.md`

- [ ] **Step 1: Write the failing check**

```diff
# charts/agent-factory/tests/monitoring.sh
@@ -46,4 +46,17 @@ n_lists=$(grep -cE "^(${sel})$" <<<"$routes" || true)
 [[ $n_models -ge 2 && $n_lists -ge 1 ]] || { echo "FAIL: the contract alert's route selector does not split the gateway's routes into model and list routes ($n_models, $n_lists): $routes" >&2; fail=1; }
 grep -E "^(${sel})$" <<<"$routes" | grep -qvE -- '-list$' && { echo "FAIL: the contract alert leaves out a route that is not a list route" >&2; fail=1; }
+# Each runbook_url names a page of the documentation site and a heading on it: a renamed page or
+# section fails here, not under an alert at night.
+docs=../../website/content/docs
+slugs() { # the headings of a page, as the site ids them: {#id}, else the lowercased text with dashes
+  sed -nE 's/^#{1,6} +(.*)$/\1/p' "$1" |
+    sed -E 's/.*\{#([A-Za-z0-9_-]+)\}[[:space:]]*$/\1/; t; s/[^A-Za-z0-9 _-]//g; s/ /-/g' | tr '[:upper:]' '[:lower:]'
+}
+while IFS= read -r u; do
+  path="${u#https://docs.example.test/}" page="${u#https://docs.example.test/}"
+  page="${page%%#*}" page="${page%/}"
+  file="$docs/$page.md"; [[ -f $file ]] || file="$docs/$page/_index.md"
+  [[ $path == */#* && -f $file ]] && slugs "$file" | grep -qxF "${path#*#}" || { echo "FAIL: runbook_url $path is no heading of the site" >&2; fail=1; }
+done < <(yq '.groups[].rules[] | .annotations.runbook_url // ""' "$tmp/rules-annotated.yaml" | grep . | sort -u)
 yq 'del(.groups[].rules[].annotations)' "$tmp/rules-annotated.yaml" >"$tmp/rules.yaml"
 for a in $(yq '.groups[].rules[] | .alert // ""' "$tmp/rules.yaml"); do
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd charts/agent-factory && bash tests/monitoring.sh`

Expected: 14 lines, one per distinct link, such as:

```text
FAIL: runbook_url operations/failures.md#factory-alerts is no heading of the site
FAIL: runbook_url reference/config.md#repository-configuration is no heading of the site
```

- [ ] **Step 3: Move the links** (from the repository's root)

```bash
sed -i -e 's|operations/failures\.md#|operate/failures/#|' \
  -e 's|operations/factory\.md#|operate/factory/#|' \
  -e 's|reference/merge-policies\.md#|reference/merge-policies/#|' \
  -e 's|reference/config\.md#repository-configuration|reference/config/#editor-schemas-and-offline-lint|' \
  -e 's|__DOCS__/factory\.md#private-code|__DOCS__/concepts/factory/#private-code|' \
  charts/agent-factory/files/rules/*.yaml \
  charts/agent-factory/templates/monitoring-logs-rules.yaml \
  charts/agent-factory/tests/monitoring/annotations.test.yaml
```

- [ ] **Step 4: Change the default base, and the links in Go**

```diff
# charts/agent-factory/templates/monitoring-logs-rules.yaml
@@ -5,5 +5,5 @@ only when its datasource is configured; promtool does not parse it. */ -}}
 {{- if and $m.prometheusRule.enabled (eq (dig "logs" "type" "" $m.dashboards) "victorialogs") (not (has "AgentCacheMarkerMissing" ($m.prometheusRule.disabled | default list))) }}
 {{- $runsNS := dig "runs" "namespace" "agents" .Values.maku -}}
-{{- $docs := $m.prometheusRule.docsURL | default (printf "https://github.com/Smana/maku/blob/v%s/docs" .Chart.AppVersion) | trimSuffix "/" -}}
+{{- $docs := $m.prometheusRule.docsURL | default "https://maku.build/docs" | trimSuffix "/" -}}
 apiVersion: operator.victoriametrics.com/v1beta1
 kind: VMRule
@@ -31,5 +31,5 @@ spec:
             summary: "A run's harness logged 'prompt cache NOT applied': runs pay the full input price on every step"
             description: "A harness SDK upgrade moved the method the harness patches (images/maku-harness/site/sitecustomize.py). Roll the harness image back, then fix the patch."
-            runbook_url: {{ printf "%s/operations/failures.md#gateway-alerts" $docs | quote }}
+            runbook_url: {{ printf "%s/operate/failures/#gateway-alerts" $docs | quote }}
             dashboard: "/d/agent-gateway?viewPanel=12"
 {{- end }}
# charts/agent-factory/templates/monitoring-rules.yaml
@@ -8,5 +8,5 @@ groups are plain files (files/rules/*.yaml) read with .Files.Get and replace, ne
 {{- $maku := .Values.maku -}}
 {{- $issuer := dig "broker" "human" "issuer" "" $maku -}}
-{{- $docs := $r.docsURL | default (printf "https://github.com/Smana/maku/blob/v%s/docs" .Chart.AppVersion) | trimSuffix "/" -}}
+{{- $docs := $r.docsURL | default "https://maku.build/docs" | trimSuffix "/" -}}
 {{- $runsNS := dig "runs" "namespace" "agents" $maku -}}
 {{- $m := .Values.monitoring -}}
@@ -83,5 +83,5 @@ label_replace, and a PromQL string needs each backslash doubled. */ -}}
 {{- $known = append $known "AgentCacheMarkerMissing" -}}
 {{- range $r.disabled -}}
-{{- if not (has . $known) }}{{ fail (printf "monitoring.prometheusRule.disabled names %s, which no group holds (docs/operations/failures.md#alerts lists them)" .) }}{{ end -}}
+{{- if not (has . $known) }}{{ fail (printf "monitoring.prometheusRule.disabled names %s, which no group holds (docs/operate/failures/#alerts lists them)" .) }}{{ end -}}
 {{- end -}}
 {{- if $groups }}
# charts/agent-factory/tests/render.sh
@@ -742,5 +742,5 @@ ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(to_ya
 ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomStalled") | .annotations.summary == "Room {{ $labels.room }} has a running run and no event for 30 minutes"' '{{ $labels.room }} survives the render'
 ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | .expr == "absent(up{job=\"room-broker\", namespace=\"maku\"} == 1)"' 'RoomBrokerDown reads the release namespace'
-ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | (.annotations.runbook_url | test("^https://github.com/Smana/maku/blob/v[^/]+/docs/operations/failures.md#room-alerts$"))' 'runbook_url defaults to the release docs'
+ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | (.annotations.runbook_url | test("^https://maku.build/docs/operate/failures/#room-alerts$"))' 'runbook_url defaults to the release docs'
 all="$(alerts)"
 for a in RoomAuthnHumanIssuerNeverFetched EgressProxyDown MakuEgressInstallClosedRefusal AgentSandboxPodPending RoomKnowledgeFailing AgentFactoryBindingRefused AgentFactoryPolicyPausedLong; do
@@ -760,5 +760,5 @@ ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "MakuEgressInsta
 ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "AgentSandboxPodPending") | (.expr | test("namespace=\"agents\""))' 'kubeStateMetrics: AgentSandboxPodPending on the runs namespace'
 ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "AgentFactoryBindingRefused") | (.expr | test("type=\"BindingsValid\"}\\) == 0$"))' 'kubeStateMetrics: AgentFactoryBindingRefused on the condition gauge'
-ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | .annotations.runbook_url == "https://docs.example.test/maku/operations/failures.md#room-alerts"' 'docsURL replaces the docs base'
+ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | .annotations.runbook_url == "https://docs.example.test/maku/operate/failures/#room-alerts"' 'docsURL replaces the docs base'
 # a knowledge endpoint brings RoomKnowledgeFailing (EX11)
 out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set maku.broker.roomTools.knowledge.url=http://runlore.runlore.svc.cluster.local:8080/mcp)"
# charts/agent-factory/values.schema.json
@@ -352,5 +352,5 @@
             "disabled": {"description": "Alert names to leave out; each must name a chart alert.", "type": "array", "items": {"type": "string", "pattern": "^[A-Za-z][A-Za-z0-9]*$"}, "uniqueItems": true},
             "kubeStateMetrics": {"description": "Render the rules that read kube-state-metrics' kube_* series.", "type": "boolean"},
-            "docsURL": {"description": "The runbook_url base. Empty: the release's docs on GitHub.", "type": "string", "pattern": "^(https?://[^\\s\"\\\\]+)?$"}
+            "docsURL": {"description": "The runbook_url base. Empty: https://maku.build/docs.", "type": "string", "pattern": "^(https?://[^\\s\"\\\\]+)?$"}
           }
         },
# charts/agent-factory/values.yaml
@@ -221,5 +221,5 @@ monitoring:
     # condition alerts, which need the customResourceState config in docs/observability.md).
     kubeStateMetrics: false
-    # Each alert's runbook_url base. Empty: https://github.com/Smana/maku/blob/v<appVersion>/docs.
+    # Each alert's runbook_url base. Empty: https://maku.build/docs.
     docsURL: ""
   # The product dashboards (docs/observability.md#dashboards), one ConfigMap each, maku-dashboard-<uid>,
# internal/app/maku_policy_online.go
@@ -542,5 +542,5 @@ func (r Maku) explainPolicy(ctx context.Context, client makucli.Client, reposito
 		lines = append(lines, promoteLine(c.Class, repository, id))
 	}
-	lines = append(lines, "The words: https://github.com/Smana/maku/blob/main/docs/merge-policies.md#holds-agreed-signal-checked")
+	lines = append(lines, "The words: https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked")
 	_, err = fmt.Fprintln(r.Out, strings.Join(lines, "\n"))
 	return err
# internal/app/maku_policy_online_test.go
@@ -314,5 +314,5 @@ func TestPolicyExplainOfAPolicy(t *testing.T) {
 	for _, want := range []string{fixtureMeanings()["docs"].Plain(), "7 of 20 agreed: you merged 7 unchanged, changed 1. 0 wrong calls. Rollback drill: not done.",
 		"Blocks promotion: Needs 13 more decisions you agree with.", "Blocks promotion: No rollback drill on this repository yet.",
-		"docs/merge-policies.md#holds-agreed-signal-checked"} {
+		"https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked"} {
 		if !strings.Contains(out.String(), want) {
 			t.Errorf("missing %q in\n%s", want, out.String())
# internal/app/maku_repo_check.go
@@ -63,5 +63,5 @@ var repoCheckFixes = map[string]string{
 	"merge_gate_not_required": "run github/apply-ruleset.sh (written by maku repo add), or require the maku/merge-gate status on the default branch.",
 	"merge_gate_rules_unread": "let the factory App read the default branch's rules (its installation's permissions), then run again.",
-	"checks_missing":          "write .github/agent-checks.yaml: docs/make-a-repository-ready.md says how, and examples/agent-ready/ has one per stack.",
+	"checks_missing":          "write .github/agent-checks.yaml: https://maku.build/docs/use/repositories/make-a-repository-ready/ says how, and examples/agent-ready/ has one per stack.",
 	"toolchain_missing":       "pin the checks' tools in mise.toml: the sandbox installs them from it.",
 	"agents_missing":          "add AGENTS.md: how to build, test and lint this repository, in a few lines.",
# internal/app/maku_repo_check_test.go
@@ -137,5 +137,5 @@ func TestRepoCheck(t *testing.T) {
 		"ready":              {healthy, 0, "PASS  readiness      .github/agent-checks.yaml, mise.toml and AGENTS.md are on the default branch"},
 		"no checks":          {with(healthy, func(w *fakeWorld) { w.gh.checks = notFound }), 1, "WARN  readiness      missing on the default branch: .github/agent-checks.yaml"},
-		"no checks, its fix": {with(healthy, func(w *fakeWorld) { w.gh.checks = notFound }), 1, "Fix: write .github/agent-checks.yaml: docs/make-a-repository-ready.md"},
+		"no checks, its fix": {with(healthy, func(w *fakeWorld) { w.gh.checks = notFound }), 1, "Fix: write .github/agent-checks.yaml: https://maku.build/docs/use/repositories/make-a-repository-ready/"},
 		"nothing ready": {with(healthy, func(w *fakeWorld) { w.gh.checks, w.gh.mise, w.gh.agents = notFound, notFound, notFound }), 1,
 			"WARN  readiness      missing on the default branch: .github/agent-checks.yaml, mise.toml, AGENTS.md"},
# internal/factory/narrate/narrate.go
@@ -704,5 +704,5 @@ func PROpened(t *v1alpha1.Task, number int, url, runID string) Event {
 // DocsLink is where every decision message sends a reader for the words it uses (correctness
 // signals, guidance surface 6).
-const DocsLink = "[How merge policies decide](https://github.com/Smana/maku/blob/main/docs/merge-policies.md#holds-agreed-signal-checked)"
+const DocsLink = "[How merge policies decide](https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked)"
 
 // signalLine is the one line a decision message carries: what checked the meaning, or that nothing
# internal/factory/narrate/sandbox.go
@@ -10,5 +10,5 @@ import (
 
 // ReadyGuide is the how-to a developer follows to declare a repository's agent checks.
-const ReadyGuide = "https://github.com/Smana/maku/blob/main/docs/make-a-repository-ready.md"
+const ReadyGuide = "https://maku.build/docs/use/repositories/make-a-repository-ready/"
 
 // SkippedCheck is one ciOnly entry of a repository's .github/agent-checks.yaml: a part of a CI check
```

- [ ] **Step 5: Rewrite the golden and run the tests**

```bash
(cd charts/agent-factory && UPDATE_GOLDEN=1 bash tests/render.sh && bash tests/monitoring.sh)
go test ./internal/app ./internal/factory/narrate -count=1
```

Expected: `agent-factory chart render checks passed`, `agent-factory monitoring checks passed`, `ok` twice. The golden's diff holds `runbook_url` lines only.

- [ ] **Step 6: Say it in the docs**

```diff
# website/content/docs/operate/failures.md
@@ -42,5 +42,5 @@ evaluated by promtool in `charts/agent-factory/tests/monitoring.sh`, and carries
 | `monitoring.prometheusRule.disabled` | `[]` | Alert names left out, for an install that keeps its own variant. A name no group holds fails the render |
 | `monitoring.prometheusRule.kubeStateMetrics` | `false` | Renders the rules on kube-state-metrics: `AgentSandboxPodPending`, the [Repository conditions]({{< relref "/docs/install/observability.md#repository-conditions" >}}) |
-| `monitoring.prometheusRule.docsURL` | the release's `docs/` on GitHub | The base of each `runbook_url` |
+| `monitoring.prometheusRule.docsURL` | `https://maku.build/docs` | The base of each `runbook_url` |
 | `monitoring.alsoCover` | `[]` | Covers `rooms`, `run-path`, `gateway` or `slack` installed by another release |
 | `monitoring.rateLimit.domain`, `.podPrefix` | empty | Renders the rate-limit and token-budget rules |
# website/content/docs/operate/upgrading.md
@@ -152,4 +152,7 @@ status field only, but an older CRD drops what the factory writes there.
   `approveToMerge: true` in the `Factory`'s `mergeDefaults`. An existing install keeps its setting: add
   the key to turn it on, or set `merge.approveToMerge: false` on a `Repository` to keep it off there.
+- **Alert links open the documentation site.** Each `runbook_url` now starts at
+  `https://maku.build/docs` and names a page of the site, such as `operate/failures/#factory-alerts`.
+  If you set `monitoring.prometheusRule.docsURL` to a copy of your own, serve the same paths there.
 
 ## The chart and file rename {#the-chart-and-file-rename}
```

- [ ] **Step 7: Commit**

```bash
git add charts internal website/content/docs
git commit -m "fix(chart): point alert links at pages that exist"
task check
```

---

## PR 5: policy commands

### Task 6: `policy validate` accepts an edit, and the printed hook runs

`maku policy validate` is an alias of `check`, which refuses any file that changes something. So it refuses the edit you are validating. `maku policy init` prints a hook with a flag that does not exist. The help leaves out `drill` and `backtest`, and names a key that is gone.

| Verb | Question it answers |
|---|---|
| `validate` | Would the factory serve this file? |
| `check` | The same, and does it change nothing? (a migration) |

**Files:**
- Modify: `internal/app/maku_policy.go`, `internal/app/maku_policy_init.go`, `internal/app/maku.go`
- Test: `internal/app/maku_policy_test.go`, `internal/app/maku_policy_init_test.go`, `internal/app/maku_completion_test.go`
- Docs: `website/content/docs/reference/cli.md`

**Interfaces:**
- Produces: `policyInitPrePushHook = "maku repo lint"`. `policy validate` prints `valid` and exits 0, or lists the refused bindings and exits 1.

- [ ] **Step 1: Write the failing tests**

```diff
# internal/app/maku_completion_test.go
@@ -97,5 +97,5 @@ func TestCompletionBashOffers(t *testing.T) {
 	for line, want := range map[string]string{
 		"maku pol":                          "policy",
-		"maku policy ":                      "init list explain promote pause resume validate export check simulate diff",
+		"maku policy ":                      "init list explain backtest drill promote pause resume validate export check simulate diff",
 		"maku plan ":                        "approve split revise",
 		"maku setup c":                      "claude codex cursor copilot",
# internal/app/maku_policy_init_test.go
@@ -4,7 +4,9 @@ package app
 
 import (
+	"bytes"
 	"encoding/json"
 	"net/http"
 	"net/http/httptest"
+	"os"
 	"path/filepath"
 	"slices"
@@ -72,5 +74,5 @@ func TestPolicyInitFromCatalog(t *testing.T) {
 				t.Fatalf("parsed file = %+v", f)
 			}
-			for _, want := range []string{"would have held on 3 of 10 recent pull requests", "maku policy check --committed"} {
+			for _, want := range []string{"would have held on 3 of 10 recent pull requests", "maku repo lint"} {
 				if !strings.Contains(out.String(), want) {
 					t.Errorf("missing %q in:\n%s", want, out.String())
@@ -118,5 +120,5 @@ func TestPolicyInitCustomFilesAndJSON(t *testing.T) {
 		t.Errorf("summary = %q", res.Summary)
 	}
-	if res.PrePushHook != "maku policy check --committed" {
+	if res.PrePushHook != "maku repo lint" {
 		t.Errorf("prePushHook = %q", res.PrePushHook)
 	}
@@ -142,5 +144,5 @@ func TestPolicyInitOfflineEmitsValidFile(t *testing.T) {
 		t.Fatalf("parsed = %+v", f)
 	}
-	if !strings.Contains(out.String(), "maku policy check --committed") {
+	if !strings.Contains(out.String(), "maku repo lint") {
 		t.Errorf("missing pre-push hook line in:\n%s", out.String())
 	}
@@ -167,2 +169,26 @@ func TestPolicyInitValidationErrors(t *testing.T) {
 	}
 }
+
+// The printed hook runs as it stands, in a repository holding the printed file.
+func TestPolicyInitHookRuns(t *testing.T) {
+	var out bytes.Buffer
+	dir := t.TempDir()
+	m := Maku{Dir: t.TempDir(), Cwd: t.TempDir(), Out: &out, Err: &out}
+	if err := m.Run(t.Context(), []string{"policy", "init", "--from", "docs-links"}); err != nil {
+		t.Fatal(err)
+	}
+	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o750); err != nil {
+		t.Fatal(err)
+	}
+	if err := os.WriteFile(filepath.Join(dir, ".github", "maku.yaml"), out.Bytes(), 0o600); err != nil {
+		t.Fatal(err)
+	}
+	hook, ok := strings.CutPrefix(policyInitPrePushHook, "maku ")
+	if !ok {
+		t.Fatalf("the hook %q is not a maku command", policyInitPrePushHook)
+	}
+	out.Reset()
+	if err := m.Run(t.Context(), append(strings.Fields(hook), dir)); err != nil {
+		t.Errorf("%s: %v\n%s", policyInitPrePushHook, err, out.String())
+	}
+}
# internal/app/maku_policy_test.go
@@ -75,4 +75,52 @@ func TestPolicyExportThenCheck(t *testing.T) {
 
 // A repository served from the per-repository shape is migrated before its file binds policies.
+// validate answers whether the file is one the factory serves; only check also asks that it changes
+// nothing, which is for a migration. An edit is why a person validates.
+func TestPolicyValidateAcceptsAnEdit(t *testing.T) {
+	args := boundManifests(t)
+	var out, errOut bytes.Buffer
+	m := Maku{Dir: t.TempDir(), Out: &out, Err: &errOut}
+	run := func(verb string, body []byte, extra ...string) (string, error) {
+		t.Helper()
+		file := filepath.Join(t.TempDir(), "maku.yaml")
+		if err := os.WriteFile(file, body, 0o600); err != nil {
+			t.Fatal(err)
+		}
+		out.Reset()
+		err := m.run(t.Context(), append(append(append([]string{"policy", verb}, extra...), args...), file))
+		return out.String(), err
+	}
+	if err := m.run(t.Context(), append([]string{"policy", "export"}, args...)); err != nil {
+		t.Fatal(err)
+	}
+	var f map[string]any
+	if err := yaml.Unmarshal(out.Bytes(), &f); err != nil {
+		t.Fatal(err)
+	}
+	first := f["mergePolicies"].([]any)[0].(map[string]any)
+	first["maxPerDay"] = 1
+	edited, _ := yaml.Marshal(f)
+	if got, err := run("validate", edited); err != nil || !strings.HasSuffix(got, "valid\n") {
+		t.Errorf("validate refuses an edit: %v\n%s", err, got)
+	}
+	if _, err := run("validate", edited, "--output", "json"); err != nil {
+		t.Errorf("validate --output json refuses an edit: %v", err)
+	}
+	if _, err := run("check", edited); err == nil || !strings.Contains(err.Error(), "not equivalent") {
+		t.Errorf("check accepts an edit: %v", err)
+	}
+	first["maxPerDya"] = 1
+	typo, _ := yaml.Marshal(f)
+	if _, err := run("validate", typo); err == nil {
+		t.Error("validate accepts a typo")
+	}
+	delete(first, "maxPerDya")
+	first["name"] = "no-such-policy"
+	unbound, _ := yaml.Marshal(f)
+	if got, err := run("validate", unbound); err == nil {
+		t.Errorf("validate accepts a binding that names no policy:\n%s", got)
+	}
+}
+
 func TestPolicyExportRefusesALegacyServedRepository(t *testing.T) {
 	var out bytes.Buffer
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/app -run 'TestPolicyValidate|TestPolicyInit|TestCompletionBash' -count=1`

Expected: `missing "maku repo lint" in: …`, `validate refuses an edit: policy: not equivalent to the central config`, and the completion list without `backtest drill`.

- [ ] **Step 3: Split the two verbs, fix the hook and the help**

```diff
# internal/app/maku.go
@@ -213,5 +213,9 @@ const makuUsage = `usage: maku <command>
                                   checked the meaning
   policy explain owner/name POLICY what the policy merges, what checks it, its progress and blockers
-                                  (the words: docs/merge-policies.md#holds-agreed-signal-checked)
+                                  (the words: maku.build/docs/use/automation/merge-policies)
+  policy backtest FILE --repository owner/name [--since 30d]
+                                  re-decide past pull requests under an edited policy file
+  policy drill owner/name#PR       open a rollback drill: a revert of a merged pull request, which a
+                                  maintainer merges; a promotion needs one per repository
   policy promote POLICY --repository owner/name [--exception ID]
                                   re-check eligibility and open the one-line promotion PR; prints its URL
@@ -221,7 +225,8 @@ const makuUsage = `usage: maku <command>
                                   print merge.paused: null, or open its GitOps PR
   policy validate|export|check|simulate|diff --config FILE [--manifests FILE]... --repository owner/name
-                                  write, check, simulate or diff a repository's merge policy file, offline;
-                                  validate accepts --output json; export writes a bound repository's bindings
-                                  (mergePolicies), from the manifests; simulate and diff need policyManagement.simulation
+                                  a repository's merge policy file, offline: validate says whether the factory
+                                  would serve it, check also that it changes nothing (a migration); both accept
+                                  --output json; export writes a bound repository's bindings (mergePolicies), from
+                                  the manifests; simulate and diff need policyManagement.stage: simulate or manage
   drill plant --repo owner/name --factory URL --stranger-token-file F --maintainer-token-file F
               --factory-token-file F [--id ID] [--runlore-hook X --tool-result-hook X --room-hook X]
# internal/app/maku_policy.go
@@ -65,7 +65,4 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 		_, _ = fmt.Fprintf(r.Err, "maku config migrate %s\n", verb)
 	}
-	if verb == "validate" {
-		verb = "check"
-	}
 	switch verb {
 	case "export":
@@ -80,7 +77,7 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 		_, err = r.Out.Write(raw)
 		return err
-	case "check":
+	case "check", "validate":
 		if len(pos) != 1 {
-			return errors.New("policy check takes one policy file")
+			return fmt.Errorf("policy %s takes one policy file", verb)
 		}
 		f, rep, err := readPolicy(pos[0], cfg, rc)
@@ -88,6 +85,12 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 			return err
 		}
+		// check is a migration's question, does the file change nothing; validate only asks whether the
+		// factory would serve it.
+		var d []string
+		if verb == "check" {
+			d = mergepolicy.Compare(rc, f, cfg)
+		}
 		if *output == "json" {
-			if d := mergepolicy.Compare(rc, f, cfg); len(d) > 0 {
+			if len(d) > 0 {
 				return fmt.Errorf("policy: not equivalent to the central config:\n%s", strings.Join(d, "\n"))
 			}
@@ -97,7 +100,14 @@ func (r Maku) policy(ctx context.Context, args []string) error {
 			return err
 		}
-		if d := mergepolicy.Compare(rc, f, cfg); len(d) > 0 {
+		if len(d) > 0 {
 			return fmt.Errorf("policy: not equivalent to the central config:\n%s", strings.Join(d, "\n"))
 		}
+		if verb == "validate" {
+			if n := len(rep.BindingErrors); n > 0 {
+				return fmt.Errorf("policy: %d binding(s) refused, listed above", n)
+			}
+			_, err = fmt.Fprintln(r.Out, "valid")
+			return err
+		}
 		_, err = fmt.Fprintln(r.Out, "equivalent")
 		return err
# internal/app/maku_policy_init.go
@@ -18,5 +18,6 @@ import (
 )
 
-const policyInitPrePushHook = "maku policy check --committed"
+// policyInitPrePushHook checks the repository's own files offline, with no factory config.
+const policyInitPrePushHook = "maku repo lint"
 
 var (
```

- [ ] **Step 4: Run the package**

Run: `go test ./internal/app -count=1`

Expected: `ok`, in about 30 seconds.

- [ ] **Step 5: Correct the CLI reference**

In `website/content/docs/reference/cli.md`, on the `policy validate|export|check|simulate|diff` row, replace

```text
`validate` checks equivalence and accepts `--output json`;
```

with

```text
`validate` says whether the factory would serve the file, `check` also that it changes nothing (for a migration), and both accept `--output json`;
```

- [ ] **Step 6: Commit**

```bash
git add internal/app website/content/docs/reference/cli.md
git commit -m "fix(cli): make policy validate and the printed hook work"
task check
```

---

## PR 6: what to do about a refusal

### Task 7: Each refusal says its next step, and the pages agree

23 of the 29 documented refusals say "a maintainer reviews the task and chooses the next step". `policy_pending` sends the reader to a Settings page, but approving the current commit is what clears it.

The new sentences go in a fallback, not in the table's `Next`. A live task's step is worded for its own pull request by `summary.Waiting`, and a sentence in the table would replace it. `held` is the exception: only removing the label helps, so the table says it everywhere.

**Files:**
- Modify: `internal/factory/reasons/reasons.go`, `internal/summary/waiting.go`, `hack/gen-reasons.go`
- Test: `internal/factory/reasons/reasons_test.go`, `internal/factory/narrate/{narrate,status}_test.go`, `internal/summary/waiting_test.go`, `web/test/settings.test.ts`
- Regenerate: `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`, the table in `reference/merge-policies.md`
- Docs: `use/workflow/{merging,plans-and-splits}.md`, `use/automation/merge-policies.md`, `reference/merge-policies.md`, `concepts/factory.md`, `status.md`

**Interfaces:**
- Produces: `reasons.PolicyReasons []string` (the reference's list, which `hack/gen-reasons.go` reads) and the unexported `policySteps map[string]string`. `reasons.Next(code)` still returns `false` for a reason in `policySteps`.

- [ ] **Step 1: Write the failing test**

```diff
# internal/factory/reasons/reasons_test.go
@@ -68,2 +68,28 @@ func TestSkillSecurityIncludesOverrideReason(t *testing.T) {
 	}
 }
+
+// The reference lists the merge-policy reasons with what to do next: the default sentence, which only
+// says that a maintainer chooses, is no answer there.
+func TestPolicyReasonsNameTheirOwnNextStep(t *testing.T) {
+	for _, code := range PolicyReasons {
+		next := For(code).Next
+		if next == For("no such reason").Next {
+			t.Errorf("%s has the default next step", code)
+		}
+		if len(next) > 160 || strings.Contains(next, "class") || strings.Contains(next, "Settings") {
+			t.Errorf("%s: %q is long, or names what a reader cannot find", code, next)
+		}
+	}
+	// The gate refuses these whatever a maintainer approves: the step must not be an approval.
+	for _, code := range []string{"gate_path", "skill_path", "head_unreported", "label_missing", "label_not_adopted"} {
+		if next := For(code).Next; !strings.Contains(next, "by hand") {
+			t.Errorf("%s: an approval does not merge it: %q", code, next)
+		}
+	}
+	// A live hand-off keeps the step summary.Waiting words for its pull request.
+	for code := range policySteps {
+		if _, own := Next(code); own {
+			t.Errorf("%s: the table's own step replaces the pull request's", code)
+		}
+	}
+}
```

So that the test compiles, add `PolicyReasons` (the codes `hack/gen-reasons.go` lists today, in the same order: see Step 3) and an empty map to `reasons.go`, then use the list in the generator:

```go
var policySteps = map[string]string{}
```


```diff
# hack/gen-reasons.go
@@ -27,12 +27,5 @@ func main() {
 		fail(fmt.Errorf("%s lacks the reason table markers", doc))
 	}
-	table := reasons.Markdown(
-		"held", "policy_unavailable", "policy_invalid", "approval_required", "shadow_would_require_approval",
-		"shadow_would_arm", "no_policy_matched", "reviewer_verdict_missing", "file_not_allowed",
-		"file_protected", "file_added_or_deleted", "patch_too_large", "class_mismatch", "holdout_red",
-		"holdout_pending", "release_age_red", "release_age_pending", "label_missing", "label_not_adopted",
-		"approval_stale", "head_unreported", "changes_requested", "policy_pending", "policy_absent",
-		"gate_path", "class_paused", "auto_merge_cap", "skill_path", "skill_security",
-	)
+	table := reasons.Markdown(reasons.PolicyReasons...)
 	out := append(append(append([]byte{}, raw[:start+len(startMarker)]...), []byte("\n"+table)...), raw[end:]...)
 	if err := os.WriteFile(doc, out, 0o644); err != nil { //nolint:gosec // a docs file
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/reasons -count=1`

Expected: 23 lines `<code> has the default next step`, and `policy_pending: "a maintainer approves the merge policy in Settings" is long, or names what a reader cannot find`.

- [ ] **Step 3: Write the steps, and say "policy" where the text said "class"**

```diff
# internal/factory/reasons/reasons.go
@@ -5,4 +5,5 @@ package reasons
 
 import (
+	"cmp"
 	"fmt"
 	"slices"
@@ -32,5 +33,5 @@ var table = map[string]Words{
 	"agent_finished":              {Short: "the agent finished its work", Long: "the agent finished its work", Next: ""},
 	"agent_stuck":                 {Short: "the agent said it was stuck", Long: "the agent reported that it was stuck", Next: ""},
-	"approval_required":           {Short: "a maintainer approves this change", Long: "it changes a file its class asks a maintainer to approve", Next: ""},
+	"approval_required":           {Short: "a maintainer approves this change", Long: "it changes a file its policy asks a maintainer to approve", Next: ""},
 	"approval_stale":              {Short: "the approval is of an older head", Long: "a maintainer's approval is of an older head: approve the current one", Next: ""},
 	"approved_early":              {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
@@ -56,6 +57,6 @@ var table = map[string]Words{
 	"ci_wait_expired":             {Short: "CI took too long", Long: "a check it waits on never reported within merge.awaitingCIFor", Next: ""},
 	"class_mismatch":              {Short: "does not match the policy's diff shape", Long: "the diff is not the class the triage predicted", Next: ""},
-	"class_paused":                {Short: "auto-merge of this class is paused afte…", Long: "auto-merge of this class is paused after a revert, a follow-up fix or a regression in its recent merges", Next: ""},
-	"class_unarmed":               {Short: "a maintainer merges this policy", Long: "the factory does not merge this class: a maintainer reviews and merges it", Next: ""},
+	"class_paused":                {Short: "auto-merge under this policy is paused", Long: "auto-merge under this policy is paused after a revert, a follow-up fix or a regression in its recent merges", Next: ""},
+	"class_unarmed":               {Short: "a maintainer merges this policy", Long: "the factory does not merge under this policy: a maintainer reviews and merges it", Next: ""},
 	"closes_parent":               {Short: "it would close the parent issue", Long: "it would close the parent issue, which only the last part may", Next: ""},
 	"committed_no_pr":             {Short: "committed, never pushed: work lost", Long: "the agent committed but never pushed, so its work was lost with the sandbox and no pull request was opened", Next: ""},
@@ -109,7 +110,7 @@ var table = map[string]Words{
 	"escalation_expired":            {Short: "it waited past the escalation time limi…", Long: "it waited past the escalation time limit for a maintainer", Next: ""},
 	"family_dropped":                {Short: "the split was dropped", Long: "the split's family was dropped because another part was dropped or reverted", Next: ""},
-	"file_added_or_deleted":         {Short: "adds, deletes or renames a file", Long: "it changes a file in a way other than editing its content (an add, delete, rename, copy or mode change), which its class does not allow", Next: ""},
-	"file_not_allowed":              {Short: "changes a file outside the allowed files", Long: "it changes a file outside its class's allowed files", Next: ""},
-	"file_protected":                {Short: "touches a protected file", Long: "it changes a file its class protects", Next: ""},
+	"file_added_or_deleted":         {Short: "adds, deletes or renames a file", Long: "it changes a file in a way other than editing its content (an add, delete, rename, copy or mode change), which its policy does not allow", Next: ""},
+	"file_not_allowed":              {Short: "changes a file outside the allowed files", Long: "it changes a file outside its policy's allowed files", Next: ""},
+	"file_protected":                {Short: "touches a protected file", Long: "it changes a file its policy protects", Next: ""},
 	"findings_posted":               {Short: "the findings were posted on the issue", Long: "the read-only investigation posted its findings on the issue", Next: ""},
 	"foreign_room":                  {Short: "a room of the task's name exists and is…", Long: "a room of the task's name exists and is not the factory's", Next: ""},
@@ -120,7 +121,7 @@ var table = map[string]Words{
 	"head_moved":                    {Short: "a new commit landed since the decision,…", Long: "a new commit landed since the decision, so the merge was refused and it is decided again", Next: "nothing: the new commit is decided again"},
 	"head_unreported":               {Short: "no run reported the head", Long: "the task's implementer never reported its current head in the room: no handoff of its runs names that commit", Next: ""},
-	"held":                          {Short: "on hold (factory/hold)", Long: "a maintainer put this pull request on hold (factory/hold)", Next: ""},
+	"held":                          {Short: "on hold (factory/hold)", Long: "a maintainer put this pull request on hold (factory/hold)", Next: "a maintainer removes the `factory/hold` label, and the gate decides again"},
 	"holdout_pending":               {Short: "waiting for holdout checks", Long: "a holdout check has not passed yet", Next: "nothing to do: the task goes on when the holdout checks report"},
-	"holdout_red":                   {Short: "a holdout check failed", Long: "a holdout check its class requires did not succeed (failed, cancelled, neutral, skipped, or not posted by GitHub Actions), or its checks could not all be read", Next: ""},
+	"holdout_red":                   {Short: "a holdout check failed", Long: "a holdout check its policy requires did not succeed (failed, cancelled, neutral, skipped, or not posted by GitHub Actions), or its checks could not all be read", Next: ""},
 	"human_commit_in_pr":            {Short: "a human commit is in the pull request", Long: "it holds a commit no run of the task reported", Next: ""},
 	"invalid_draft":                 {Short: "the proposal does not follow the issue …", Long: "the proposal does not follow the issue template (a title `<area>: <what is wrong>`, then the sections What is wrong, What it should be and Acceptance check)", Next: ""},
@@ -129,6 +130,6 @@ var table = map[string]Words{
 	"judge_impossible":              {Short: "the judge found it cannot be done", Long: "the completion judge found the task cannot be done as asked", Next: "read why in the room; rewrite the issue so it can be done, then a maintainer comments `/factory retry`"},
 	"kill_switch":                   {Short: "the factory's kill switch is engaged", Long: "the factory's kill switch is engaged", Next: ""},
-	"label_missing":                 {Short: "the required label is missing", Long: "it does not carry the label its class requires", Next: ""},
-	"label_not_adopted":             {Short: "the wrong login applied the label", Long: "its required label was not applied by a login the class adopts", Next: ""},
+	"label_missing":                 {Short: "the required label is missing", Long: "it does not carry the label its policy requires", Next: ""},
+	"label_not_adopted":             {Short: "the wrong login applied the label", Long: "its required label was not applied by a login the policy adopts", Next: ""},
 	"labels_truncated":              {Short: "the pull request labels could not all b…", Long: "the pull request labels could not all be read, so the hold state is unknown", Next: "a maintainer checks `factory/hold` and merges by hand"},
 	"ledger_truncated":              {Short: "the merge ledger read is incomplete", Long: "the merge ledger read is incomplete (a full page of 100 labelled pull requests), so the factory does not arm", Next: ""},
@@ -152,5 +153,5 @@ var table = map[string]Words{
 	"no_proposal":                   {Short: "the triager's run made no proposal to p…", Long: "the triager's run made no proposal to publish", Next: ""},
 	"no_verdict":                    {Short: "the review gave no verdict", Long: "the last review ended without a verdict the factory can act on", Next: ""},
-	"not_adopted_author":            {Short: "the pull request's author is not adopted", Long: "it is not authored by a login the class adopts", Next: ""},
+	"not_adopted_author":            {Short: "the pull request's author is not adopted", Long: "it is not authored by a login the policy adopts", Next: ""},
 	"not_agent_authored":            {Short: "it is not the agents' pull request", Long: "it is not the agents' pull request", Next: ""},
 	"not_mergeable":                 {Short: "the pull request is not mergeable", Long: "GitHub does not allow merging it as it stands", Next: "open the pull request and read why GitHub will not merge it; a maintainer resolves that, or closes it"},
@@ -165,5 +166,5 @@ var table = map[string]Words{
 	"parent_missing":                {Short: "the parent task is gone", Long: "its parent task no longer exists", Next: ""},
 	"parent_not_split":              {Short: "the parent is no longer waiting", Long: "its parent task is no longer waiting on its parts", Next: ""},
-	"patch_too_large":               {Short: "exceeds the file or line limit", Long: "it changes more files or lines than its class allows", Next: ""},
+	"patch_too_large":               {Short: "exceeds the file or line limit", Long: "it changes more files or lines than its policy allows", Next: ""},
 	"plan_review":                   {Short: "waiting on plan approval", Long: "the scoper proposed a plan and waits for the author or a maintainer to approve, revise, or split it", Next: "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`"},
 	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer reviews the plan and chooses `/factory retry` or edits the issue"},
@@ -171,5 +172,5 @@ var table = map[string]Words{
 	"policy_absent":                 {Short: "no merge policy evaluation reported", Long: "policy-bot has not evaluated the pull request", Next: ""},
 	"policy_invalid":                {Short: "the merge policy is invalid", Long: "the repository's merge policy is invalid, so auto-merge is paused", Next: ""},
-	"policy_pending":                {Short: "the merge policy is not ready", Long: "the policy needs a maintainer's approval", Next: "a maintainer approves the merge policy in Settings"},
+	"policy_pending":                {Short: "the merge policy is not ready", Long: "the policy needs a maintainer's approval", Next: "a maintainer approves the current head"},
 	"policy_unavailable":            {Short: "waiting to read the merge policy", Long: "the repository's merge policy could not be read recently, so auto-merge waits", Next: ""},
 	"pr_closed":                     {Short: "the pull request was closed", Long: "the pull request was closed", Next: ""},
@@ -269,4 +270,45 @@ var DeveloperReasons = []string{"ci_red", "not_mergeable", "budget-person", "bud
 	"head_moved"}
 
+// policySteps are the next steps the reference and the web reasons list give for a merge hand-off. They
+// are not the table's own Next: a live task's step is worded for its pull request (summary.Waiting),
+// and a sentence in the table would replace it.
+var policySteps = map[string]string{
+	"approval_required":        "a maintainer reads the files that need approval, then approves the current head",
+	"approval_stale":           "a maintainer approves the current head",
+	"auto_merge_cap":           "a maintainer approves or merges it, or waits: the cap starts again at midnight UTC",
+	"class_mismatch":           "a maintainer reviews it, then approves or merges it",
+	"class_paused":             "a maintainer reviews and merges it; merges without a revert lift the pause",
+	"class_unarmed":            "a maintainer reviews it, then approves or merges it",
+	"file_added_or_deleted":    "a maintainer reviews it, then approves or merges it",
+	"file_not_allowed":         "a maintainer reviews it, then approves or merges it",
+	"file_protected":           "a maintainer reviews it, then approves or merges it",
+	"gate_path":                "a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it",
+	"head_unreported":          "a maintainer reviews the current head and merges it by hand",
+	"holdout_red":              "read the failed check, then push a fix or run it again; a maintainer may also approve or merge it",
+	"label_missing":            "the bot that opened it adds the label, or a maintainer merges it by hand",
+	"label_not_adopted":        "a maintainer reviews it and merges it by hand",
+	"no_policy_matched":        "a maintainer reviews it, then approves or merges it",
+	"patch_too_large":          "a maintainer reviews it, then approves or merges it",
+	"policy_absent":            "a maintainer reviews it, then approves or merges it",
+	"policy_invalid":           "fix the policy file on the default branch: `maku repo lint` names the error",
+	"policy_unavailable":       "nothing at first: the factory reads it again; if it lasts, run `maku repo check owner/name`",
+	"release_age_red":          "read the failed check and run it again once the release is old enough, or a maintainer merges it",
+	"reviewer_verdict_missing": "a maintainer reviews it, then approves or merges it",
+	"shadow_would_arm":         "merge it unchanged if you agree, which counts toward promotion; request changes if you do not",
+	"skill_path":               "a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it",
+}
+
+// PolicyReasons are the merge gate's policy reasons, in the order the reference lists them
+// (hack/gen-reasons.go): each has its own next step.
+var PolicyReasons = []string{
+	"held", "policy_unavailable", "policy_invalid", "approval_required",
+	"shadow_would_require_approval", "shadow_would_arm", "no_policy_matched",
+	"reviewer_verdict_missing", "file_not_allowed", "file_protected", "file_added_or_deleted",
+	"patch_too_large", "class_mismatch", "holdout_red", "holdout_pending", "release_age_red",
+	"release_age_pending", "label_missing", "label_not_adopted", "approval_stale",
+	"head_unreported", "changes_requested", "policy_pending", "policy_absent", "gate_path",
+	"class_paused", "auto_merge_cap", "skill_path", "skill_security",
+}
+
 // For returns a reason's words. policyBot enables legacy policy-bot wording; it is off by default.
 func For(code string, policyBot ...bool) Words {
@@ -282,5 +324,5 @@ func For(code string, policyBot ...bool) Words {
 	}
 	if w.Next == "" {
-		w.Next = "a maintainer reviews the task and chooses the next step"
+		w.Next = cmp.Or(policySteps[code], "a maintainer reviews the task and chooses the next step")
 	}
 	if replacement, legacy := policyBotWords[code]; legacy && (len(policyBot) == 0 || !policyBot[0]) {
# internal/summary/waiting.go
@@ -246,5 +246,5 @@ var summaryReasonCodes = []string{
 func approvalReasons() map[string]string {
 	return map[string]string{
-		"class_unarmed":            "the factory does not merge this class on its own: it merges once a maintainer approves the current commit",
+		"class_unarmed":            "the factory does not merge under this policy on its own: it merges once a maintainer approves the current commit",
 		"no_policy_matched":        "no merge policy of the repository holds on this diff: it merges once a maintainer approves the current commit",
 		"reviewer_verdict_missing": "no reviewer read this change, and its policy has no shape to check it",
```

- [ ] **Step 4: Update the four texts other tests pin**

```diff
# internal/factory/narrate/narrate_test.go
@@ -179,5 +179,5 @@ func TestTokensAndReasons(t *testing.T) {
 		}
 	}
-	if got := Reason("class_unarmed"); got != "the factory does not merge this class: a maintainer reviews and merges it" ||
+	if got := Reason("class_unarmed"); got != "the factory does not merge under this policy: a maintainer reviews and merges it" ||
 		strings.Contains(got, "predicted") {
 		t.Fatalf("class_unarmed is not a mismatch: %q", got)
# internal/factory/narrate/status_test.go
@@ -43,5 +43,5 @@ func TestStatus(t *testing.T) {
 		"Factory status · awaitinghuman · updated 2026-11-09 14:02 UTC",
 		"Room: [3buqdlot](https://rooms.example/r/3buqdlot)",
-		"waiting on: the factory does not merge this class: a maintainer reviews and merges it; next: a maintainer reviews and merges or closes the pull request on GitHub",
+		"waiting on: the factory does not merge under this policy: a maintainer reviews and merges it; next: a maintainer reviews and merges or closes the pull request on GitHub",
 		"Spec: sha256:" + strings.Repeat("a", 64) + " · 2 decisions · 1 assumption",
 		"PR: [#1234](https://github.com/Smana/repo/pull/1234)",
@@ -108,5 +108,5 @@ func TestStatusApproveToMergeGuidance(t *testing.T) {
 	got := Status(tk, statusRoomsURL, StatusFacts{}, true)
 	for _, want := range []string{
-		"waiting on: the factory does not merge this class on its own: it merges once a maintainer approves the current commit",
+		"waiting on: the factory does not merge under this policy on its own: it merges once a maintainer approves the current commit",
 		"next: a maintainer reviews, then approves the current commit or closes the pull request on GitHub; the merger App merges that commit",
 	} {
# internal/summary/waiting_test.go
@@ -195,5 +195,5 @@ func TestTheNextStepUnderApproveToMergeSaysApprove(t *testing.T) {
 	f.MergeByApproval = false
 	st = taskView(f, owner()).Status
-	if st.Reason != "the factory does not merge this class: a maintainer reviews and merges it" ||
+	if st.Reason != "the factory does not merge under this policy: a maintainer reviews and merges it" ||
 		st.Next != "a maintainer reviews and merges or closes the pull request on GitHub" {
 		t.Fatalf("without approveToMerge: reason %q next %q", st.Reason, st.Next)
# web/test/settings.test.ts
@@ -529,5 +529,5 @@ describe("the decision timeline", () => {
     expect(h2.textContent).toContain("Waited for a maintainer");
     expect(h2.textContent).toContain("docs-links");
-    expect(h2.textContent).toContain("it changes more files or lines than its class allows");
+    expect(h2.textContent).toContain("it changes more files or lines than its policy allows");
     expect(h2.querySelector("time")?.getAttribute("datetime")).toBe("2026-10-01T00:00:00Z");
     expect(h2.querySelector("code")?.textContent).toBe("head a24bcde");
```

- [ ] **Step 5: Regenerate the table, the UI's list and the bundle**

```bash
go run ./hack/gen-reasons.go
task ui:build
```

Expected: `git status` shows `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js` and `reference/merge-policies.md`.

- [ ] **Step 6: Run the tests**

```bash
go test ./internal/factory/reasons ./internal/factory/narrate ./internal/summary ./internal/humanapi -count=1
(cd web && npm run typecheck && npm test)
```

Expected: `ok` four times, then `2178 passed`.

- [ ] **Step 7: Correct the pages that contradict the product**

| Page | Was wrong |
|---|---|
| `use/workflow/merging.md` | Listed `class_unarmed`, which the gate rarely gives now, and left out `no_policy_matched` and `reviewer_verdict_missing` |
| `reference/merge-policies.md` | Said `requires` was removed from policies. It is documented and works |
| `concepts/factory.md` | Cited the removed `minPromotionEvidence` |
| `use/workflow/plans-and-splits.md`, `status.md` | Did not say that `plan-first`, `report` and `review` are off by default |
| `use/automation/merge-policies.md` | Did not show the three commands of a first promotion |

````diff
# website/content/docs/concepts/factory.md
@@ -818,5 +818,5 @@ Each class's evidence:
 | drill | `passed` when a `factory/drill` revert of one of the class's pull requests merged; `open`; `none` |
 
-A class is eligible with at least `mergeGuardrails.minPromotionEvidence` agreed decisions (20, the `clean` count), no
+A policy is eligible with enough agreed decisions (the `clean` count: 5 with `evidence: low`, else 20), no
 bad mature outcome, and a passed drill. **Promote to live** reads the evidence again server side
 and records the request in `policy_promotions` with that evidence, its threshold and the requester.
# website/content/docs/status.md
@@ -43,5 +43,5 @@ Sandboxed runs receive short-lived per-run model and GitHub tokens, default-deny
 
 {{< status-row title="OpenHands & OpenCode harnesses and stage-list workflows" state="live" >}}
-OpenHands runs by default and OpenCode is opt-in (`defaults.harness: opencode` or `harness:opencode`). Workflows execute ordered stage lists (`scoper`, `tester`, `implementer`, `judge`, `reviewer`) with step-up retries, `report`, `plan-first`, `factory/review`, and splitting.
+OpenHands runs by default and OpenCode is opt-in (`defaults.harness: opencode` or `harness:opencode`). Workflows execute ordered stage lists (`scoper`, `tester`, `implementer`, `judge`, `reviewer`) with step-up retries and splitting. `report`, `plan-first` and `factory/review` tasks need their outcome in the factory's `outcomes`, which holds `change` alone by default.
 {{< status-refs >}}[Roles]({{< relref "/docs/concepts/roles.md" >}}) · [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) · [Factory]({{< relref "/docs/concepts/factory.md" >}}){{< /status-refs >}}
 {{< /status-row >}}
# website/content/docs/use/automation/merge-policies.md
@@ -37,4 +37,14 @@ Policies are managed as code — either in your cluster's `Repository` / `MergeP
 ## Promote a policy {#promote-a-policy}
 
+Your first promotion, with `docs-links` as the example:
+
+```bash
+maku policy explain acme/my-service docs-links                       # 5 of 5 agreed, and what still blocks it
+maku policy drill acme/my-service#42                                 # once per repository: a revert to merge
+maku policy promote docs-links --repository acme/my-service          # opens the one-line pull request
+```
+
+You merge the drill's revert and the promotion's pull request yourself.
+
 A `shadow` policy becomes `live` through a pull request that changes its binding's `mode` from `shadow` to `live`. In a repository that keeps its policies in its own file, editing by hand demotes it at once; promote it instead ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).
 
# website/content/docs/use/workflow/merging.md
@@ -37,7 +37,8 @@ The hand-off comment carries a reason. The ones you will meet:
 | Reason | What it means | What you do |
 |---|---|---|
-| `class_unarmed` | This kind of change never merges on its own | Review it; approve to merge, or request changes |
+| `no_policy_matched` | No merge policy covers this diff | Review it; approve to merge, or request changes |
+| `reviewer_verdict_missing` | A policy covers it, but no reviewer agent read it | Review it; approve to merge, or request changes |
 | `shadow_would_arm` | A shadow policy would have merged it | Review it; approve if the gate was right |
-| `policy_pending` | The repository's policy waits for a maintainer | Approve the current commit |
+| `policy_pending` | policy-bot, where you run it, waits for a maintainer | Approve the current commit |
 | `approval_stale` | Your approval was of an older commit, or came while an agent was pushing | Approve again, on the current head |
 | `approval_required` | The diff touches files that always need a maintainer | Review those files, then approve |
# website/content/docs/use/workflow/plans-and-splits.md
@@ -40,4 +40,7 @@ alone fails. Keep those steps in the issue's `## Checklist`
 ## Plan first {#plan-first}
 
+Your platform turns this on: `plan-first` must be in the factory's `outcomes`, which holds only `change`
+by default ([config]({{< relref "/docs/reference/config.md#keys" >}})).
+
 Label the issue `plan-first` (or tick **Plan first** in the New task form or the `start` form, or
 `maku start --plan-first`). The scoper reads the issue and the repository, posts a plan and waits
@@ -89,4 +92,6 @@ reviewer on one gateway alias, such as `model:mistral-standard`. An unknown alia
 ## Review and report tasks {#outcomes}
 
+Your platform turns these on too: `review` and `report` in the factory's `outcomes`.
+
 | Label | On | What you get |
 |---|---|---|
````

In `reference/merge-policies.md`, outside the generated table:

```diff
@@ -421,6 +421,6 @@ default `false`) from its own config.
 A policy selects no workflow: a task's workflow comes from a maintainer's `workflow:<name>` label, its
 source or the `Repository`'s `workflow.default` ([how the workflow is chosen]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})).
-Workflow fields (`harness`, `harnessAllowed`, `escalation`, `checks`, `testFirst`), `requires`,
-`mode: "off"`, and the `review` policy were removed from `MergePolicy` and bindings
+Workflow fields (`harness`, `harnessAllowed`, `escalation`, `checks`, `testFirst`), `mode: "off"`,
+and the `review` policy were removed from `MergePolicy` and bindings
 ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})). The default workflow's `template` is read for
 [coordination]({{< relref "/docs/concepts/multi-repository.md" >}}) checks.
@@ -1045,6 +1045,6 @@ central", not "valid": a new policy is `only in the repository`. Validate it wit
 from a `Repository` ([upgrading]({{< relref "/docs/operate/upgrading.md#the-per-repository-merge-policy-removed-v0480" >}})).
 
-**A policy has unknown field `harness`, `requires` or `mode "off"`.** These were removed: workflow
-fields and `requires` from `MergePolicy`, replaced binding `mode: "off"` with `mode: disabled` (or
+**A policy has unknown field `harness` or `mode "off"`.** These were removed: workflow
+fields from `MergePolicy`, replaced binding `mode: "off"` with `mode: disabled` (or
 deleting the binding), and replaced the six `policyManagement` switches with `stage`. Run
 `maku config migrate` or consult [merge policies removals]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}}).
```

- [ ] **Step 8: Check the docs and commit**

```bash
hack/docs.sh && hack/vocabulary.sh && hack/claims.sh && hack/names.sh
git add hack internal web website/content/docs
git commit -m "docs(policy): say what to do about each refusal"
task check
```

---

## Each finding and its proof

| Finding | Task | Proved by |
|---|---|---|
| Install weakens the shipped `docs-links` | 1 | `TestInstalledRepositoriesServeTheShippedCatalog`, `TestInstallKeepsTheShippedCatalog` |
| An approval does not merge on a new install | 2 | `TestInstallTurnsApproveToMergeOn` (one repository opts out) |
| A `master` branch or another CI is accepted, then never merges | 3 | `TestRepoAddRefusesWhatMakuCannotMerge`, `TestRepoCheck` |
| The first issue comes back with a question; the ruleset is described wrongly | 3 | Read against `internal/install/factory.go` (`Ruleset`) and the issue template page |
| Comments name the predicted class and internal codes | 4 | `TestPostMergeCommentsNameThePolicyThatMerged` |
| Alert links are dead | 5 | The new loop in `tests/monitoring.sh` |
| `policy validate` refuses an edit | 6 | `TestPolicyValidateAcceptsAnEdit` |
| The printed hook fails | 6 | `TestPolicyInitHookRuns` runs it |
| Refusals share one generic next step | 7 | `TestPolicyReasonsNameTheirOwnNextStep` |
| Pages contradict the product | 2, 3, 7 | Read against the code. No test |

## Left out

| Not done | Why |
|---|---|
| Any default branch, any CI | Q13: demand decides. The two issues of Task 3 collect it |
| Rulesets on GitHub Free private repositories | Issue #940 already covers it |
| Alerts that open a dashboard panel with no per-policy row | Needs a dashboard change: a separate issue |
| `docs/<name>.md` paths printed by `maku install` (for example `docs/database.md`) | Text, not links, in about ten places. Best done with the rename work, which touches the same files |
