# Coordination Is Removed Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Nothing named `coordination` is left in Maku, a project is the one way to group the issues of a feature, and a leftover setting is refused by name.

**Architecture:** This is a removal: 144 files go whole and 233 others change, about 31,000 lines out and 1,000 in. The helpers that other code uses move to files of their own first. Then the feature is cut from the outside in, each layer before the one it calls, so every task builds and passes its tests. The last code task adds the refusals, rewrites the reader pages and makes `hack/names.sh` keep the name out.

**Tech Stack:** Go, Kubernetes CRDs with controller-gen, Helm, promtool, TypeScript without a framework, esbuild, vitest, the Python harness images, Hugo pages.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 3, decision WS7. Also the note on `coordination` in "At the upgrade" and row 3 of "Tests that prove it". This is pull request 4 of 7, for a minor release.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plans 1 to 3 of this series applied, in this order. They show one line around each change, to keep this file small. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

**Files that go whole are not shown.** Each task gives the `git rm` command for them. Generated files are not shown either: each task gives the command that makes them.

**The words of the code that goes:** a coordination is a *family* of tasks. A *parent* task holds the plan. Each of the two repositories gets a *child*, which is an ordinary task. *Integration* tasks check the result together. With `mode: plan` a family can be drafted and confirmed. `mode: execute` also starts it, once both repositories are fully hardened and own their merge policy. The reference platform never set it.

## Global Constraints

- Task 1 changes no behaviour. It is a commit of its own, so it can be reviewed alone.
- A leftover `coordination` block is refused, `mode: off` and an empty block included, by the factory's config, the broker's config and both charts.
- Copy, exactly: "coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)". The charts put the path of the value in front: `broker.coordination`, `config.coordination`.
- Stored tasks that nobody deleted get no special code. A parent starts nothing, and waits until someone deletes it. An integration task that had not finished is taken for an ordinary task, and runs: the upgrade note says to let it finish first.
- Never edit a generated file by hand: the CRDs, `zz_generated.deepcopy.go`, `web/src/reasons.ts`, `internal/install/schema/*.json`, the golden files and `internal/humanapi/ui/dist`.
- `website/content/docs/**` is for readers and describes today's behaviour only. The history is `docs/superpowers`, `website/content/docs/decisions` and the older sections of `operate/upgrading.md`: leave it alone.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`. Tests use the standard `testing` package.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Commit messages and pull request text are in English, with no co-author line.

### What stays, on purpose

| Name | Why |
|---|---|
| The column `coordination` of `chat_threads`, and the migration that made it | A rollback to the last release finds it. Nothing reads or writes it any more. The next minor release drops it |
| `waiting_dependency` in `internal/factory/reconciler/depends.go` | The reason of an ordinary task that waits for another issue. Only its second copy, in `coordination.go`, goes |
| `coordination.k8s.io` | Kubernetes' own API group for the leases of leader election |
| `internal/factory/capability/coordinator.go` | Another feature: it hands external capabilities to runs |
| `spec.parent`, `spec.split` and everything about a split task | Another feature, with its own label and its own lineage |
| Test helpers named `coordPrimary`, `coordOther`, `coordAccess` and the like | 17 test files use them. Renaming them adds noise and changes nothing. The check in Task 7 looks for the whole word |

## Before you start

- Docker must run for the store tests. `helm`, `promtool`, `hugo`, `node` and `atlas` come from `mise.toml`.
- The web UI needs its packages once: `(cd web && npm ci)`.
- The tests that start an API server need its binary. `task test` finds it by itself. For a bare `go test`, run this once in your shell. Without it those tests are skipped:

```bash
export KUBEBUILDER_ASSETS=$(go tool setup-envtest use -p path 1.36.x)
```

- **An area check ends each task from 2 to 6.** It is a `git grep` for the name in the files of that task: it fails first, and passes when the task is done. Task 7 replaces them all with one lasting check in `hack/names.sh`. In a script, keep the line that starts with `!` last: `set -e` does not stop on it.

## The order

```mermaid
flowchart TD
  move["1. Move the helpers that others use"] --> page["2. The room page"]
  page -->|"calls"| broker
  slack["3. The Slack App and the maku command"] -->|"call"| broker["4. The broker and its chart"]
  move --> slack
  broker -->|"calls"| factory["5. The factory, the run side, the harness images"]
  factory -->|"stores"| crd["6. The Task CRD, the alerts, the dashboard"]
  crd --> refuse["7. The refusals, the reader pages, the lasting check"]
```

An arrow with a label goes from a layer to the one it uses. A layer is removed before the one it uses, so nothing is ever left calling something that is gone.

## File map

| File | Responsible for |
|---|---|
| `internal/factory/api/caller.go` (new) | Who calls the factory's API, the strict decoding of a body, and the caller's linked GitHub login |
| `internal/runrequest/call.go` (new) | One call of the factory's routes, and the codes of a refusal |
| `internal/factory/reconciler/split.go` | What one run holds of a cost cap (`runCharge`) |
| `internal/humanapi/server.go` | The two writers of a refusal; the routes without the coordination ones |
| `internal/maku/issuefile.go` | Whether a text is an owner/name (`ValidRepository`) |
| `web/src/{room,needs,rooms-table,summary,api}.ts`, `web/src/app.css` | The room page and the rooms list without the panel, its requests and its styles |
| `internal/chat/slack/{proposal,flows,webhooks}.go`, `internal/chat/threads.go` | A Slack mention is one request, whatever repositories it names |
| `internal/app/maku.go`, `internal/maku/{mcp,localtools}.go`, `internal/mcpwire/mcpwire.go` | The commands and the MCP tools that are left |
| `internal/humanapi/{rooms,needs,brief,intake,mcp,summary}.go`, `internal/roomview`, `internal/summary` | What the broker says of a room, without a family |
| `internal/store/chatthreads.go` | Slack threads, without the column that stays in the database |
| `internal/config/config.go`, `internal/factory/config/workflows.go` | The refusal of a leftover block, one error for both |
| `internal/factory/reconciler/reconciler.go`, `merge.go`, `arm.go`, `select.go` | The life of an ordinary task, without the hold and the lineage of a family |
| `internal/runctl/{config,pod}.go`, `images/maku-harness/agent_run.py` | A run without a manifest: every run is a conversation |
| `api/factory/v1alpha1/task_types.go`, `task_phases.go` | The `Task` type without seven fields, one source and one phase |
| `charts/maku-core`, `charts/maku-factory` | No key, no read of tasks and ConfigMaps by the broker, and the refusal at render |
| `charts/agent-factory/files/rules/factory.yaml`, `files/dashboards/agent-factory.json` | Four alerts and two panels fewer |
| `hack/names.sh`, `hack/names_test.sh` | The name stays out |
| `website/content/docs/operate/upgrading.md`, `use/repositories/projects.md` | What to do before the upgrade, and where the two old pages now lead |

## Task 1: Move the helpers that others use

**Files:**
- Create: `internal/factory/api/caller.go`, `internal/runrequest/call.go`, `internal/factory/api/helpers_test.go`
- Modify: `internal/factory/reconciler/split.go`, `internal/factory/api/{approve,cancel,projects,coordination}.go`, `internal/humanapi/{server,coordination_write}.go`, `internal/runrequest/{advice_fixes,rules,coordination}.go`, `internal/maku/{issuefile,coordination_checkout}.go`
- Test: `internal/factory/reconciler/split_family_test.go`, `internal/humanapi/helpers_test.go`, `api/factory/v1alpha1/task_crd_test.go`, and the coordination tests the helpers leave

**Interfaces:**
- Consumes: `runMicroUSD(b v1alpha1.Budget) int64` of the reconciler, `config.RefMicroUSD(tokens int64) int64`, `ghidentity.ErrInactive`, `httpx.ReadBody`
- Produces:
  - in `internal/factory/reconciler`: `runCharge(b v1alpha1.Budget, r v1alpha1.RunRecord) int64`
  - in `internal/factory/api`: `(*Server).caller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool)` (it was `coordinationCaller`), `decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool`, `(*Server).linkedLogin(ctx context.Context, p authn.Principal, repository string) (string, int, string)` and `const maxCallerBody = 72 << 10`, the same limit as before
  - in `internal/humanapi`: `refuseJSON(w http.ResponseWriter, status int, reason string)` and `refuseJSONBody(w http.ResponseWriter, status int, body any)`
  - in `internal/runrequest`: `(Factory).call`, `(Factory).callLimit`, `blockerCodes(raw []json.RawMessage) []string` and `var refusalCode` (it was `coordinationCode`)
  - in `internal/maku`: `ValidRepository(s string) bool`

`coordination.RunCharge` stays in its package until Task 5 deletes it. Until then this one rule exists twice.

- [ ] **Step 1: Write the failing test**

It is the test of `coordination.RunCharge`, in the package that keeps the rule.

````diff
--- a/internal/factory/reconciler/split_family_test.go
+++ b/internal/factory/reconciler/split_family_test.go
@@ -918 +918,25 @@ func TestTheFamilyCapStillEndsTheFamily(t *testing.T) {
 }
+
+// Review #518: an ended run's charge against a USD cap is its priced cost, an unpriced run's tokens
+// at the reference rate, and an unpriced run with no tokens at all (the meter's backstop: a run that
+// succeeded with no gateway series) its whole reservation, never $0, so the caps stay bounded.
+func TestRunCharge(t *testing.T) {
+	usdBudget := v1alpha1.Budget{RunMicroUSD: 2_550_000, RunTokens: 1_500_000}
+	tokenBudget := v1alpha1.Budget{RunTokens: 1_500_000}
+	for name, c := range map[string]struct {
+		b    v1alpha1.Budget
+		rec  v1alpha1.RunRecord
+		want int64
+	}{
+		"priced":                               {usdBudget, v1alpha1.RunRecord{CostMicroUSD: 700_000, Tokens: 400_000}, 700_000},
+		"unpriced, with tokens":                {usdBudget, v1alpha1.RunRecord{Unpriced: "unpriced", Tokens: 100_000}, config.RefMicroUSD(100_000)},
+		"tokens, no cost":                      {usdBudget, v1alpha1.RunRecord{Tokens: 100_000}, config.RefMicroUSD(100_000)},
+		"unpriced, no tokens: the USD run cap": {usdBudget, v1alpha1.RunRecord{Unpriced: "unpriced"}, 2_550_000},
+		"unpriced, no tokens: the token cap":   {tokenBudget, v1alpha1.RunRecord{Unpriced: "unpriced"}, config.RefMicroUSD(1_500_000)},
+		"nothing spent, priced at nothing":     {usdBudget, v1alpha1.RunRecord{}, 0},
+	} {
+		if got := runCharge(c.b, c.rec); got != c.want {
+			t.Errorf("%s: %d, want %d", name, got, c.want)
+		}
+	}
+}
````

- [ ] **Step 2: Run it and see it fail**

```bash
go test ./internal/factory/reconciler -run TestRunCharge -count=1
```

Expected: FAIL. `internal/factory/reconciler/split_family_test.go:691:13: undefined: runCharge`

- [ ] **Step 3: Move how a run's cost counts against a cap**

The new function reads the same as the old one, with `runMicroUSD` for the run's own cap: the reconciler has it already.

````diff
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -21,3 +21,2 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/factory/fmetrics"
@@ -409,3 +408,3 @@ func newer(a, b *v1alpha1.Task) bool {
 // ledger charges it (TC7), and one with no tokens at all at its whole reservation (review #518):
-// a family's cap never counts an unpriced run as $0 (coordination.RunCharge).
+// a family's cap never counts an unpriced run as $0 (runCharge).
 func spend(t *v1alpha1.Task) int64 {
@@ -413,3 +412,3 @@ func spend(t *v1alpha1.Task) int64 {
 	for _, rec := range t.Status.Runs {
-		sum += coordination.RunCharge(t.Spec.Budget, rec)
+		sum += runCharge(t.Spec.Budget, rec)
 	}
@@ -418,2 +417,16 @@ func spend(t *v1alpha1.Task) int64 {
 
+// runCharge is what one run of a task with budget b holds of a USD cap: its priced cost; an
+// unpriced run's tokens at the reference rate (never $0); and an unpriced run with no tokens at all
+// its whole reservation (review #518: the meter's backstop names a run that succeeded with no
+// usage series unpriced, and it spent what nobody read).
+func runCharge(b v1alpha1.Budget, r v1alpha1.RunRecord) int64 {
+	switch {
+	case r.Unpriced != "" && r.Tokens == 0:
+		return max(r.CostMicroUSD, runMicroUSD(b))
+	case r.Unpriced != "" || (r.Tokens > 0 && r.CostMicroUSD == 0):
+		return max(r.CostMicroUSD, config.RefMicroUSD(r.Tokens))
+	}
+	return r.CostMicroUSD
+}
+
 // familyLeft is SL10: the family's cap less what the parent and every child (the Tasks whose
````

- [ ] **Step 4: Move the helpers of the factory's API**

Three routes that stay (approve, cancel, link a project member) use them.

````diff
--- a/internal/factory/api/approve.go
+++ b/internal/factory/api/approve.go
@@ -32,3 +32,3 @@ func (s *Server) approveTask(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/caller.go
@@ -0,0 +1,64 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"net/http"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/ghidentity"
+)
+
+// maxCallerBody bounds the body decodeStrict reads.
+const maxCallerBody = 72 << 10
+
+// caller authenticates and applies the stop object, as every intake does.
+func (s *Server) caller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
+	p, err := s.Auth.Authenticate(r)
+	switch {
+	case errors.Is(err, authn.ErrForbidden):
+		refuse(w, http.StatusForbidden, "not_permitted")
+		return p, false
+	case err != nil:
+		refuse(w, http.StatusUnauthorized, "unauthenticated")
+		return p, false
+	}
+	if s.Stopped != nil && s.Stopped(r.Context()) {
+		refuse(w, http.StatusServiceUnavailable, "kill_switch")
+		return p, false
+	}
+	return p, true
+}
+
+// decodeStrict reads one JSON body, refusing an unknown field or more than maxCallerBody bytes.
+func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
+	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCallerBody))
+	dec.DisallowUnknownFields()
+	if err := dec.Decode(v); err != nil {
+		refuse(w, http.StatusBadRequest, "bad_json")
+		return false
+	}
+	return true
+}
+
+// linkedLogin is a human's GitHub login through their ZITADEL link, resolved on repository's
+// connection: never a login the caller sent.
+func (s *Server) linkedLogin(ctx context.Context, p authn.Principal, repository string) (string, int, string) {
+	if p.Sub == "" || s.Logins == nil {
+		return "", http.StatusForbidden, "not_linked"
+	}
+	login, err := s.Logins.Login(ctx, p.Sub, repository)
+	switch {
+	case errors.Is(err, ghidentity.ErrInactive):
+		return "", http.StatusForbidden, "not_linked"
+	case err != nil:
+		s.logLink(ctx, "the caller's GitHub login is unreadable", err)
+		return "", http.StatusServiceUnavailable, reasonLinkUnverified
+	case login == "":
+		return "", http.StatusForbidden, "not_linked"
+	}
+	return login, 0, ""
+}
--- a/internal/factory/api/cancel.go
+++ b/internal/factory/api/cancel.go
@@ -46,3 +46,3 @@ func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
--- a/internal/factory/api/coordination.go
+++ b/internal/factory/api/coordination.go
@@ -6,4 +6,2 @@ import (
 	"context"
-	"encoding/json"
-	"errors"
 	"net/http"
@@ -12,3 +10,2 @@ import (
 	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
-	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
@@ -16,3 +13,2 @@ import (
 	"github.com/Smana/maku/internal/factory/coordination"
-	"github.com/Smana/maku/internal/ghidentity"
 )
@@ -45,5 +41,2 @@ type DraftRequest struct {
 
-// maxCoordinationBody bounds a draft or confirmation: the plan's own bound plus its envelope.
-const maxCoordinationBody = coordination.MaxPlanBytes + 8<<10
-
 // coordinationOn is whether the switch serves the coordination routes: off, or unset, is a 404.
@@ -59,3 +52,3 @@ func (s *Server) draftCoordination(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
@@ -117,3 +110,3 @@ func (s *Server) draftCoordination(w http.ResponseWriter, r *http.Request) {
 func (s *Server) confirmCoordination(w http.ResponseWriter, r *http.Request) {
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
@@ -155,3 +148,3 @@ func (s *Server) confirmCoordination(w http.ResponseWriter, r *http.Request) {
 func (s *Server) recoverCoordination(w http.ResponseWriter, r *http.Request) {
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
@@ -185,49 +178,2 @@ func (s *Server) recoverCoordination(w http.ResponseWriter, r *http.Request) {
 
-// coordinationCaller authenticates and applies the stop object, as every intake does.
-func (s *Server) coordinationCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
-	p, err := s.Auth.Authenticate(r)
-	switch {
-	case errors.Is(err, authn.ErrForbidden):
-		refuse(w, http.StatusForbidden, "not_permitted")
-		return p, false
-	case err != nil:
-		refuse(w, http.StatusUnauthorized, "unauthenticated")
-		return p, false
-	}
-	if s.Stopped != nil && s.Stopped(r.Context()) {
-		refuse(w, http.StatusServiceUnavailable, "kill_switch")
-		return p, false
-	}
-	return p, true
-}
-
-func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
-	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCoordinationBody))
-	dec.DisallowUnknownFields()
-	if err := dec.Decode(v); err != nil {
-		refuse(w, http.StatusBadRequest, "bad_json")
-		return false
-	}
-	return true
-}
-
-// linkedLogin is a human's GitHub login through their ZITADEL link, resolved on repository's
-// connection: never a login the caller sent.
-func (s *Server) linkedLogin(ctx context.Context, p authn.Principal, repository string) (string, int, string) {
-	if p.Sub == "" || s.Logins == nil {
-		return "", http.StatusForbidden, "not_linked"
-	}
-	login, err := s.Logins.Login(ctx, p.Sub, repository)
-	switch {
-	case errors.Is(err, ghidentity.ErrInactive):
-		return "", http.StatusForbidden, "not_linked"
-	case err != nil:
-		s.logLink(ctx, "the caller's GitHub login is unreadable", err)
-		return "", http.StatusServiceUnavailable, reasonLinkUnverified
-	case login == "":
-		return "", http.StatusForbidden, "not_linked"
-	}
-	return login, 0, ""
-}
-
 // loginWrites is write or higher for a resolved login, through the D4 access check; without one,
--- a/internal/factory/api/projects.go
+++ b/internal/factory/api/projects.go
@@ -68,3 +68,3 @@ func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, ok := s.coordinationCaller(w, r)
+	p, ok := s.caller(w, r)
 	if !ok {
````

- [ ] **Step 5: Move the helpers of the broker, of its client of the factory, and of `maku`**

````diff
--- a/internal/humanapi/coordination_write.go
+++ b/internal/humanapi/coordination_write.go
@@ -169,14 +169,2 @@ func answerFactory(w http.ResponseWriter, out coordination.CoordinationConfirmat
 
-func refuseJSON(w http.ResponseWriter, status int, reason string) {
-	refuseJSONBody(w, status, map[string]string{"error": reason})
-}
-
-// refuseJSONBody writes a refusal whose body carries more than its code, such as a not_eligible's
-// blockers; refuseJSON is its one-code shape.
-func refuseJSONBody(w http.ResponseWriter, status int, body any) {
-	w.Header().Set("Content-Type", "application/json")
-	w.WriteHeader(status)
-	_ = json.NewEncoder(w).Encode(body)
-}
-
 // coordinationDraftTool is coordination_draft, a sponsored principal's tool only (the Slack App's):
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -908,2 +908,15 @@ func writeJSON(w http.ResponseWriter, v any) {
 
+// refuseJSON writes a refusal: its status and its one code.
+func refuseJSON(w http.ResponseWriter, status int, reason string) {
+	refuseJSONBody(w, status, map[string]string{"error": reason})
+}
+
+// refuseJSONBody writes a refusal whose body carries more than its code, such as a not_eligible's
+// blockers; refuseJSON is its one-code shape.
+func refuseJSONBody(w http.ResponseWriter, status int, body any) {
+	w.Header().Set("Content-Type", "application/json")
+	w.WriteHeader(status)
+	_ = json.NewEncoder(w).Encode(body)
+}
+
 // logReplacer strips line breaks from request-derived values before they reach slog.
````

````diff
--- a/internal/runrequest/advice_fixes.go
+++ b/internal/runrequest/advice_fixes.go
@@ -113,3 +113,3 @@ func (f Factory) adviceFix(ctx context.Context, accessToken, method, path string
 	reason := ""
-	if coordinationCode.MatchString(refusal.Error) {
+	if refusalCode.MatchString(refusal.Error) {
 		reason = refusal.Error
new file mode 100644
--- /dev/null
+++ b/internal/runrequest/call.go
@@ -0,0 +1,90 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package runrequest
+
+import (
+	"context"
+	"encoding/json"
+	"fmt"
+	"io"
+	"net/http"
+	"regexp"
+
+	"github.com/Smana/maku/internal/httpx"
+)
+
+// refusalCode is the shape of every refusal the factory's routes write: a bounded snake_case
+// reason. Anything else is "refused", so the factory's free text never reaches a page or a model.
+var refusalCode = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)
+
+// call is one call of the factory's routes with the caller's own token: out, when set, is a 200's
+// document; a 204 is success with none; any other status is an ErrRefused with a bounded reason.
+func (f Factory) call(ctx context.Context, method, accessToken, path string, body io.Reader, out any) error {
+	return f.callLimit(ctx, method, accessToken, path, body, out, maxResponse)
+}
+
+// callLimit is call with an explicit response body cap for endpoints whose answers exceed maxResponse.
+func (f Factory) callLimit(ctx context.Context, method, accessToken, path string, body io.Reader, out any, limit int64) error {
+	if accessToken == "" { // never an unauthenticated or asserted request (C4)
+		return ErrForbidden
+	}
+	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, body)
+	if err != nil {
+		return fmt.Errorf("runrequest: %w", err)
+	}
+	req.Header.Set("Authorization", "Bearer "+accessToken)
+	req.Header.Set("Content-Type", "application/json")
+	hc, err := f.client()
+	if err != nil {
+		return err
+	}
+	resp, err := hc.Do(req)
+	if err != nil {
+		return fmt.Errorf("runrequest: factory: %w", err)
+	}
+	defer func() { _ = resp.Body.Close() }()
+	raw, err := httpx.ReadBody(resp.Body, limit)
+	if err != nil {
+		return fmt.Errorf("runrequest: factory: %w", err)
+	}
+	switch resp.StatusCode {
+	case http.StatusNoContent:
+		return nil
+	case http.StatusOK:
+		if out == nil {
+			return nil
+		}
+		if err := json.Unmarshal(raw, out); err != nil {
+			return fmt.Errorf("runrequest: factory answer: %w", err)
+		}
+		return nil
+	}
+	var refusal struct {
+		Error    string            `json:"error"`
+		Blockers []json.RawMessage `json:"blockers"`
+	}
+	_ = json.Unmarshal(raw, &refusal)
+	if !refusalCode.MatchString(refusal.Error) {
+		return ErrRefused{Status: resp.StatusCode, Reason: "refused"}
+	}
+	return ErrRefused{Status: resp.StatusCode, Reason: refusal.Error, Blockers: blockerCodes(refusal.Blockers)}
+}
+
+// maxBlockers caps the blockers a refusal keeps: evidence names three today.
+const maxBlockers = 8
+
+// blockerCodes is a refusal's blockers as the caller may read them: codes of refusalCode's
+// shape only, at most maxBlockers, so the factory's free text never reaches a page or a model.
+func blockerCodes(raw []json.RawMessage) []string {
+	var out []string
+	for _, r := range raw {
+		var code string
+		if json.Unmarshal(r, &code) != nil || !refusalCode.MatchString(code) {
+			continue
+		}
+		if out = append(out, code); len(out) == maxBlockers {
+			break
+		}
+	}
+	return out
+}
--- a/internal/runrequest/coordination.go
+++ b/internal/runrequest/coordination.go
@@ -9,5 +9,3 @@ import (
 	"fmt"
-	"io"
 	"net/http"
-	"regexp"
 
@@ -16,10 +14,4 @@ import (
 	"github.com/Smana/maku/internal/factory/coordination"
-	"github.com/Smana/maku/internal/httpx"
 )
 
-// coordinationCode is the shape of every refusal the factory's coordination routes write: a bounded
-// snake_case reason (coordination.Reason, or the route's own). Anything else is "refused", so the
-// factory's free text never reaches a page or a model.
-var coordinationCode = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)
-
 // CoordinationDraft is PUT /v1/coordinations/{parent}/draft (v4 MR4) with the caller's own token:
@@ -52,3 +44,3 @@ func (f Factory) CoordinationConfirm(ctx context.Context, accessToken, parent st
 func (f Factory) CoordinationRecover(ctx context.Context, accessToken, parent, code string, planVersion int32) error {
-	if !coordinationCode.MatchString(code) {
+	if !refusalCode.MatchString(code) {
 		return fmt.Errorf("runrequest: %q is no recovery code", code)
@@ -76,73 +68 @@ func (f Factory) coordination(ctx context.Context, method, accessToken, parent,
 }
-
-// call is one call of the factory's routes with the caller's own token: out, when set, is a 200's
-// document; a 204 is success with none; any other status is an ErrRefused with a bounded reason.
-func (f Factory) call(ctx context.Context, method, accessToken, path string, body io.Reader, out any) error {
-	return f.callLimit(ctx, method, accessToken, path, body, out, maxResponse)
-}
-
-// callLimit is call with an explicit response body cap for endpoints whose answers exceed maxResponse.
-func (f Factory) callLimit(ctx context.Context, method, accessToken, path string, body io.Reader, out any, limit int64) error {
-	if accessToken == "" { // never an unauthenticated or asserted request (C4)
-		return ErrForbidden
-	}
-	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, body)
-	if err != nil {
-		return fmt.Errorf("runrequest: %w", err)
-	}
-	req.Header.Set("Authorization", "Bearer "+accessToken)
-	req.Header.Set("Content-Type", "application/json")
-	hc, err := f.client()
-	if err != nil {
-		return err
-	}
-	resp, err := hc.Do(req)
-	if err != nil {
-		return fmt.Errorf("runrequest: factory: %w", err)
-	}
-	defer func() { _ = resp.Body.Close() }()
-	raw, err := httpx.ReadBody(resp.Body, limit)
-	if err != nil {
-		return fmt.Errorf("runrequest: factory: %w", err)
-	}
-	switch resp.StatusCode {
-	case http.StatusNoContent:
-		return nil
-	case http.StatusOK:
-		if out == nil {
-			return nil
-		}
-		if err := json.Unmarshal(raw, out); err != nil {
-			return fmt.Errorf("runrequest: factory answer: %w", err)
-		}
-		return nil
-	}
-	var refusal struct {
-		Error    string            `json:"error"`
-		Blockers []json.RawMessage `json:"blockers"`
-	}
-	_ = json.Unmarshal(raw, &refusal)
-	if !coordinationCode.MatchString(refusal.Error) {
-		return ErrRefused{Status: resp.StatusCode, Reason: "refused"}
-	}
-	return ErrRefused{Status: resp.StatusCode, Reason: refusal.Error, Blockers: blockerCodes(refusal.Blockers)}
-}
-
-// maxBlockers caps the blockers a refusal keeps: evidence names three today.
-const maxBlockers = 8
-
-// blockerCodes is a refusal's blockers as the caller may read them: codes of coordinationCode's
-// shape only, at most maxBlockers, so the factory's free text never reaches a page or a model.
-func blockerCodes(raw []json.RawMessage) []string {
-	var out []string
-	for _, r := range raw {
-		var code string
-		if json.Unmarshal(r, &code) != nil || !coordinationCode.MatchString(code) {
-			continue
-		}
-		if out = append(out, code); len(out) == maxBlockers {
-			break
-		}
-	}
-	return out
-}
--- a/internal/runrequest/rules.go
+++ b/internal/runrequest/rules.go
@@ -79,3 +79,3 @@ func (f Factory) ProposeRule(ctx context.Context, accessToken string, in RuleReq
 	reason := "refused"
-	if coordinationCode.MatchString(refusal.Error) {
+	if refusalCode.MatchString(refusal.Error) {
 		reason = refusal.Error
````

````diff
--- a/internal/maku/coordination_checkout.go
+++ b/internal/maku/coordination_checkout.go
@@ -380,5 +380,2 @@ func validCheckoutDocument(d coordinationview.CheckoutDocument) error {
 
-// ValidRepository is whether s is an owner/name, as a checkout's --workspace names one.
-func ValidRepository(s string) bool { return repoRE.MatchString(s) }
-
 // coordination_checkout's tools/list entry: closed input, and nothing in it confirms, files, merges
--- a/internal/maku/issuefile.go
+++ b/internal/maku/issuefile.go
@@ -98,2 +98,5 @@ var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
 
+// ValidRepository is whether s is an owner/name.
+func ValidRepository(s string) bool { return repoRE.MatchString(s) }
+
 func withDependsOn(body string, deps []int) string {
````

- [ ] **Step 6: Move the helpers of the tests**

Other tests use them too. They keep their names.

````diff
--- a/api/factory/v1alpha1/coordination_crd_test.go
+++ b/api/factory/v1alpha1/coordination_crd_test.go
@@ -180,16 +180,2 @@ func TestCoordinationCRD(t *testing.T) {
 
-// messages is every CEL rule message anywhere under s.
-func messages(s *apiextensionsv1.JSONSchemaProps, into map[string]bool) map[string]bool {
-	for _, v := range s.XValidations {
-		into[v.Message] = true
-	}
-	for _, p := range s.Properties {
-		messages(&p, into)
-	}
-	if s.Items != nil && s.Items.Schema != nil {
-		messages(s.Items.Schema, into)
-	}
-	return into
-}
-
 func enum(s apiextensionsv1.JSONSchemaProps) []string {
--- a/api/factory/v1alpha1/task_crd_test.go
+++ b/api/factory/v1alpha1/task_crd_test.go
@@ -110,2 +110,16 @@ func bounded(t *testing.T, path string, s *apiextensionsv1.JSONSchemaProps) {
 
+// messages is every CEL rule message anywhere under s.
+func messages(s *apiextensionsv1.JSONSchemaProps, into map[string]bool) map[string]bool {
+	for _, v := range s.XValidations {
+		into[v.Message] = true
+	}
+	for _, p := range s.Properties {
+		messages(&p, into)
+	}
+	if s.Items != nil && s.Items.Schema != nil {
+		messages(s.Items.Schema, into)
+	}
+	return into
+}
+
 // Stage 3: a pin's fields carry the spec's bounds: the intake's profile is a profile's name, the
--- a/internal/factory/api/coordination_test.go
+++ b/internal/factory/api/coordination_test.go
@@ -26,7 +26,2 @@ import (
 
-const (
-	coordPrimary = "Smana/public-contracts"
-	coordOther   = "Smana/public-consumer"
-)
-
 // fakeCoordination records what the API hands the service and answers err, else the input back.
@@ -61,24 +56,3 @@ func (f *fakeCoordination) Confirm(_ context.Context, a coordination.Actor, in c
 
-// coordAccess is the D4 check by principal and by login.
-type coordAccess struct{ principals, logins map[string]bool }
-
-func (a coordAccess) CanWrite(_ context.Context, p authn.Principal, repository string) (bool, error) {
-	return a.principals[p.ID+"|"+repository], nil
-}
-
-func (a coordAccess) CanWriteLogin(_ context.Context, repository, login string) (bool, error) {
-	return a.logins[strings.ToLower(login)+"|"+repository], nil
-}
-
-// coordLogins links a ZITADEL sub to a GitHub login.
-type coordLogins map[string]string
-
-func (l coordLogins) Login(_ context.Context, sub, _ string) (string, error) { return l[sub], nil }
-
-var (
-	coordHuman    = authn.Principal{Kind: envelope.ActorHuman, ID: "human:291", Sub: "291"}
-	coordUnlinked = authn.Principal{Kind: envelope.ActorHuman, ID: "human:7", Sub: "7"}
-	coordReader   = authn.Principal{Kind: envelope.ActorHuman, ID: "human:8", Sub: "8"}
-	coordSlack    = authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true}
-)
+var coordUnlinked = authn.Principal{Kind: envelope.ActorHuman, ID: "human:7", Sub: "7"}
 
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/helpers_test.go
@@ -0,0 +1,39 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"strings"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+)
+
+// The two repositories and three callers the API's tests share.
+const (
+	coordPrimary = "Smana/public-contracts"
+	coordOther   = "Smana/public-consumer"
+)
+
+// coordAccess is the D4 check by principal and by login.
+type coordAccess struct{ principals, logins map[string]bool }
+
+func (a coordAccess) CanWrite(_ context.Context, p authn.Principal, repository string) (bool, error) {
+	return a.principals[p.ID+"|"+repository], nil
+}
+
+func (a coordAccess) CanWriteLogin(_ context.Context, repository, login string) (bool, error) {
+	return a.logins[strings.ToLower(login)+"|"+repository], nil
+}
+
+// coordLogins links a ZITADEL sub to a GitHub login.
+type coordLogins map[string]string
+
+func (l coordLogins) Login(_ context.Context, sub, _ string) (string, error) { return l[sub], nil }
+
+var (
+	coordHuman  = authn.Principal{Kind: envelope.ActorHuman, ID: "human:291", Sub: "291"}
+	coordReader = authn.Principal{Kind: envelope.ActorHuman, ID: "human:8", Sub: "8"}
+	coordSlack  = authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true}
+)
--- a/internal/humanapi/coordination_view_test.go
+++ b/internal/humanapi/coordination_view_test.go
@@ -74,10 +74,2 @@ func coordWorld() *gitHubWorld {
 
-func as(user string, admin bool) http.Header {
-	h := http.Header{"X-Test-User": {user}}
-	if admin {
-		h.Set("X-Test-Admin", "1")
-	}
-	return h
-}
-
 func TestCoordinationRouteUsesPrimaryGateThenFilters(t *testing.T) {
--- a/internal/humanapi/coordination_write_test.go
+++ b/internal/humanapi/coordination_write_test.go
@@ -5,5 +5,3 @@ package humanapi
 import (
-	"bytes"
 	"context"
-	"encoding/json"
 	"io"
@@ -15,3 +13,2 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
-	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/factory/coordination"
@@ -22,13 +19,2 @@ import (
 
-// tokenAuth is headerAuth with the caller's access token, tok-<user>, as the verifier keeps it.
-type tokenAuth struct{ headerAuth }
-
-func (a tokenAuth) Authenticate(r *http.Request) (authn.Principal, error) {
-	p, err := a.headerAuth.Authenticate(r)
-	if err == nil {
-		p.AccessToken = "tok-" + p.Sub
-	}
-	return p, err
-}
-
 // fakeGateway is the factory's coordination routes: what each call carried, and a refusal to give.
@@ -67,22 +53,2 @@ func writesOn(g *fakeGateway) option {
 
-func sendJSON(t *testing.T, e env, method, path string, h http.Header, body any) (int, string) {
-	t.Helper()
-	raw, _ := json.Marshal(body)
-	if s, ok := body.(string); ok {
-		raw = []byte(s)
-	}
-	req, err := http.NewRequestWithContext(t.Context(), method, e.ts.URL+path, bytes.NewReader(raw))
-	if err != nil {
-		t.Fatal(err)
-	}
-	req.Header = h.Clone()
-	resp, err := e.ts.Client().Do(req)
-	if err != nil {
-		t.Fatal(err)
-	}
-	defer func() { _ = resp.Body.Close() }()
-	out, _ := io.ReadAll(resp.Body)
-	return resp.StatusCode, string(out)
-}
-
 func confirmation(child string) coordination.CoordinationConfirmation {
--- a/internal/humanapi/helpers_test.go
+++ b/internal/humanapi/helpers_test.go
@@ -5,4 +5,7 @@ package humanapi
 import (
+	"bytes"
 	"context"
 	"encoding/json"
+	"io"
+	"net/http"
 	"slices"
@@ -10,2 +13,3 @@ import (
 
+	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/factory/catalogue"
@@ -86 +90,42 @@ func (f *fakeFactoryCatalogue) Catalogue(_ context.Context, _, repository, onBeh
 }
+
+// tokenAuth is headerAuth with the caller's access token, tok-<user>, as the verifier keeps it.
+type tokenAuth struct{ headerAuth }
+
+func (a tokenAuth) Authenticate(r *http.Request) (authn.Principal, error) {
+	p, err := a.headerAuth.Authenticate(r)
+	if err == nil {
+		p.AccessToken = "tok-" + p.Sub
+	}
+	return p, err
+}
+
+// as is the header headerAuth reads: user, and whether they are an admin.
+func as(user string, admin bool) http.Header {
+	h := http.Header{"X-Test-User": {user}}
+	if admin {
+		h.Set("X-Test-Admin", "1")
+	}
+	return h
+}
+
+// sendJSON sends body, marshalled unless it is a string, and returns the status and the answer.
+func sendJSON(t *testing.T, e env, method, path string, h http.Header, body any) (int, string) {
+	t.Helper()
+	raw, _ := json.Marshal(body)
+	if s, ok := body.(string); ok {
+		raw = []byte(s)
+	}
+	req, err := http.NewRequestWithContext(t.Context(), method, e.ts.URL+path, bytes.NewReader(raw))
+	if err != nil {
+		t.Fatal(err)
+	}
+	req.Header = h.Clone()
+	resp, err := e.ts.Client().Do(req)
+	if err != nil {
+		t.Fatal(err)
+	}
+	defer func() { _ = resp.Body.Close() }()
+	out, _ := io.ReadAll(resp.Body)
+	return resp.StatusCode, string(out)
+}
````

- [ ] **Step 7: Run everything that moved and see it pass**

```bash
go build ./...
go vet ./internal/factory/... ./internal/humanapi ./internal/maku ./internal/runrequest ./api/...
go test ./internal/factory/api ./internal/runrequest ./internal/maku ./internal/humanapi -count=1
go test ./internal/factory/reconciler -run 'TestRunCharge|Family|Split' -count=1
```

Expected: PASS

- [ ] **Step 8: Commit**

```bash
git add internal/factory internal/humanapi internal/runrequest internal/maku api/factory/v1alpha1
git commit -m "refactor: move the helpers others use out of the coordination files"
```

## Task 2: The room page

**Files:**
- Delete: `web/src/coordination.ts`, `web/test/coordination.test.ts`, `web/preview/list.js` (a built preview file that was committed by mistake; `npm run preview` makes it again)
- Modify: `web/src/{api,chat,needs,room,rooms-table,summary}.ts`, `web/src/app.css`, `web/preview/{needs-fixtures,page}.ts`, `web/DESIGN.md`, `.gitignore`
- Test: `web/test/{api,needs,room,view}.test.ts`
- Generated: `internal/humanapi/ui/dist/assets/{app.js,app.css}`

**Interfaces:**
- Consumes: nothing from Task 1
- Produces: `NeedHands` without `focusCoordination`; `Summary`, `Flow` and `RoomRow` without `coordination`. The broker still sends the field until Task 4, and the page ignores it.

- [ ] **Step 1: See what names it**

`reasons.ts`, `refusals.ts` and the test of the refusals wait for Task 5: that test reads the factory's Go files.

```bash
! git grep -ic coordinat -- web ':!web/src/reasons.ts' ':!web/src/refusals.ts' ':!web/test/refusals.test.ts'
```

Expected: FAIL. It prints 17 files, from `web/DESIGN.md:2` to `web/test/view.test.ts:4`.

- [ ] **Step 2: Delete the panel**

```bash
git rm -q web/src/coordination.ts web/test/coordination.test.ts web/preview/list.js
```

- [ ] **Step 3: Take it out of the page**

The room page loses the panel and its two requests. A need that was "confirm in the parent room" is gone, and the rooms list no longer has a family line.

````diff
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -127,27 +127,2 @@ export async function fetchNeeds(room?: string, since?: string, get: typeof fetc
 
-// confirmCoordination posts one parent confirmation or child authorization for the room's family.
-// The broker forwards it, with the viewer's own session, to the factory, which decides; a refusal's
-// bounded code ("stale_plan", "repository_permission", …) is the error's message.
-export async function confirmCoordination(room: string, c: unknown, get: typeof fetch = fetch): Promise<void> {
-  return postCoordination(room, "confirmations", c, get);
-}
-
-// recoverCoordination performs the parent's one proposed recovery, {code, planVersion}, as
-// confirmCoordination posts a confirmation: forwarded with the viewer's session, decided by the factory.
-export async function recoverCoordination(room: string, r: { code: string; planVersion: number }, get: typeof fetch = fetch): Promise<void> {
-  return postCoordination(room, "recovery", r, get);
-}
-
-async function postCoordination(room: string, route: string, c: unknown, get: typeof fetch): Promise<void> {
-  const r = await api(`/api/coordinations/${encodeURIComponent(room)}/${route}`,
-    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(c) }, get);
-  if (r.ok) return;
-  let code = `HTTP ${r.status}`;
-  try {
-    const body = (await r.json()) as { error?: unknown };
-    if (typeof body.error === "string" && /^[a-z][a-z_]{0,47}$/.test(body.error)) code = body.error;
-  } catch { /* not JSON: the status says it */ }
-  throw new Error(code);
-}
-
 // startGitHubApprove initiates the one-shot GitHub OAuth review flow for an exact commit head.
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1827,16 +1827,2 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 
-/* The coordination panel: a parent's family, apart from the run rail and its split parts. */
-.rail-coordination { display: grid; gap: 8px; margin: 12px 0; padding: 12px; border: 1px solid var(--border); border-radius: var(--radius-row); }
-.rail-coordination-title { margin: 0; font-size: var(--text-body); }
-.rail-coordination-nodes, .rail-coordination-edges { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
-.rail-coordination-node { --lane: var(--flow-writer); border-left: 3px solid var(--lane); padding-left: 8px; }
-.rail-coordination-node[data-tone="judge"] { --lane: var(--flow-judge); }
-.rail-coordination-head { display: flex; gap: 6px; align-items: center; background: none; border: 0; padding: 0; font: inherit; color: inherit; }
-.rail-coordination-head[data-waiting] { color: var(--muted-foreground); }
-.rail-coordination-meta, .rail-coordination-links { display: flex; flex-wrap: wrap; gap: 8px; color: var(--muted-foreground); font-size: var(--text-small); }
-.rail-coordination-edge { color: var(--muted-foreground); font-size: var(--text-small); }
-.rail-coordination-edge[data-state="pending"] { opacity: 0.7; }
-.rail-coordination-restricted { margin: 0; color: var(--muted-foreground); font-style: italic; }
-.rail-coordination-act { justify-self: start; }
-
 /* Unified section sub-tabs (Policies and Routines): on the header's own surface so they read as its
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -427,3 +427,3 @@ function usedNotes(refs: unknown, by: string): string {
 
-// sysline renders membership and coordination as a subtle single line.
+// sysline renders membership and run changes as a subtle single line.
 function sysline(ev: RoomEvent, name: (principal: string) => string): HTMLElement {
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -121,7 +121,6 @@ export function needTypeRank(t: string): number {
 // NeedHands are the page's hands a need may take the reader to: the session's driver group or its
-// close button, the coordination panel, and the broker's enabled room acts (phase G2). The preview
-// has none: a need then names where to go.
+// close button, and the broker's enabled room acts (phase G2). The preview has none: a need then
+// names where to go.
 export interface NeedHands {
   openSession?(to: "driver" | "close"): void;
-  focusCoordination?(): void;
   focusCapability?(grantID: string): void;
@@ -186,4 +185,4 @@ const goLink = (label: string, url: string): Node => outLink(cap(label), url, "n
 // needCard is one item the route lists, as a card that always ends in its one action: the control
-// on this page when the room has one (an enabled room act, hand the driver back, close the room,
-// the coordination panel), else a link to where it is done, with a line saying where it happens.
+// on this page when the room has one (an enabled room act, hand the driver back, close the room),
+// else a link to where it is done, with a line saying where it happens.
 // The route ordered the items: this list never reorders them.
@@ -205,3 +204,2 @@ const githubLine = (n: NeedItem) => n.kind === "merge" && n.approve
 function cardAct(n: NeedItem): string {
-  if (n.action?.kind === "decide" && n.action.url?.endsWith("#coordination")) return "";
   if (n.act) return n.act;
@@ -293,5 +291,2 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     else bar.append(where(cap(label) + ", under Session › Driver."));
-  } else if (a?.kind === "decide" && a.url?.endsWith("#coordination")) {
-    const go = cap(label.replace(/ in the parent room$/, ""));
-    bar.append(ctx.hands.focusCoordination ? primary(button(go, "need-coordination", () => ctx.hands.focusCoordination!())) : where(`${go}, in the coordination panel.`));
   } else if (actKind === "answer" && ctx.hands.answer && actEnabled("answer")) {
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -8,3 +8,3 @@ import { noRoom } from "./open-room";
 import { transcriptLog } from "./announce";
-import { api, confirmCoordination, fetchEvents, fetchNeeds, fetchSteerDraft, markMentionsRead, markSteerDraftSent, recoverCoordination } from "./api";
+import { api, fetchEvents, fetchNeeds, fetchSteerDraft, markMentionsRead, markSteerDraftSent } from "./api";
 import { mountEarlier } from "./earlier";
@@ -35,3 +35,2 @@ import { mountRailPane } from "./railpane";
 import { mountTranscriptView } from "./transcript-view";
-import { mountCoordinationPanel } from "./coordination";
 import { mountCapabilities } from "./room-capabilities";
@@ -133,8 +132,2 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // The rail beside the conversation, not in main: mountViews wipes main's children.
-  const coordinationRegion = document.createElement("div");
-  const coordination = mountCoordinationPanel(coordinationRegion, {
-    confirm: (c) => confirmCoordination(id, c, o.get),
-    recover: (r) => recoverCoordination(id, r, o.get),
-    refresh: () => loadSummary(),
-  });
   const nextRoom = mountNextRoom(id, () => fetchNeeds(undefined, undefined, o.get), setCount);
@@ -196,3 +189,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     },
-    needsPanel, capabilitiesRegion, nextRoom.el, lead, coordinationRegion, transcriptHead, skeleton, main, forkPanel,
+    needsPanel, capabilitiesRegion, nextRoom.el, lead, transcriptHead, skeleton, main, forkPanel,
   );
@@ -373,8 +366,2 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       },
-      focusCoordination() {
-        const go = coordinationRegion.querySelector<HTMLElement>("button") ?? coordinationRegion;
-        if (go === coordinationRegion) go.tabIndex = -1;
-        go.scrollIntoView?.({ block: "start" });
-        go.focus({ preventScroll: true });
-      },
       focusCapability(grantID) {
@@ -546,3 +533,2 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         team.refresh();
-        coordination.set(sum.flow?.coordination, sum.coordination);
         const runActive = sum.status.state === "running" || (sum.status.run != null && !sum.status.run.endedAt);
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -5,3 +5,2 @@
 
-import { reasonText } from "./reasons";
 import { statusIcon } from "./icons";
@@ -21,6 +20,2 @@ export interface RoomRow {
   status?: RowStatus;
-  // coordination is a coordination parent's family as the broker filtered it for this viewer
-  // (internal/summary CoordinationOverview): a compact line, not a second needs list.
-  coordination?: { planVersion: number; restrictedChildren: number; recoveryCode?: string;
-    children: { id: string; phase?: string; reason?: string; issueURL?: string; prURL?: string; dependsOn: string[] }[] };
   // project is the maku project the room's issue belongs to, when the viewer may see it.
@@ -29,10 +24,2 @@ export interface RoomRow {
 
-// familyLine is a parent's family on one line, as maku's overview writes it.
-function familyLine(c: NonNullable<RoomRow["coordination"]>): string {
-  let s = `family v${c.planVersion}: ${c.children.map((ch) => [ch.id, ch.phase].filter(Boolean).join(" ")).join(", ")}`;
-  if (c.restrictedChildren > 0) s += ` (+${c.restrictedChildren} restricted)`;
-  if (c.recoveryCode) s += `. Next: ${reasonText(c.recoveryCode)}`;
-  return s;
-}
-
 export interface RowStatus { kind: string; icon: string; text: string }
@@ -174,3 +161,3 @@ export function rowCells(row: RoomRow, now: Date): { needs: string; task: string
     repo: row.repository ?? "",
-    phase: [row.task || row.phase || "Open", row.coordination ? familyLine(row.coordination) : ""].filter(Boolean).join(" · "),
+    phase: row.task || row.phase || "Open",
     pr: row.pr ? `#${row.pr}` : "",
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -50,44 +50,4 @@ export interface Flow {
   split?: { of: number; parts?: SplitPart[] }; parent?: { room: string; issue: number; index: number; of: number };
-  coordination?: CoordinationFlow;
 }
 
-// A coordination parent's family (internal/summary CoordinationFlow), filtered for this viewer by
-// the broker: a withheld child is only restrictedChildren. Drawn apart from split/parent.
-export interface CoordinationNode {
-  id: string; kind: "child" | "integration"; childID?: string; repository?: string; phase?: string; reason?: string;
-  roles: string[]; room?: string; issueURL?: string; prURL?: string; disabled: boolean; requiredConfirmation?: "parent" | "child";
-}
-export interface CoordinationEdge { from: string; to: string; kind: "artifact" | "integration"; name?: string; state: string }
-export interface CoordinationFlow { planVersion: number; planHash: string; nodes: CoordinationNode[]; edges: CoordinationEdge[]; restrictedChildren: number }
-
-// The parent's filtered view (internal/coordinationview View), as much of it as the controls read:
-// the plan goes back to the factory whole and unread, so a confirmation names exactly what was shown.
-export interface CoordinationView {
-  parentTask: string; phase: string; planHash: string; restrictedChildren: number;
-  plan: { id: string; version: number; [k: string]: unknown };
-  children: { id: string; repository: string; fingerprint: string }[];
-  budget: { planningReservedMicroUSD?: number; planningSettledMicroUSD?: number };
-  // The core's one proposed next action, when there is one (MR11): performed only on this page.
-  recovery?: { code: string; planVersion: number; childID?: string };
-}
-
-// One confirmation as the factory takes it (internal/factory/coordination CoordinationConfirmation):
-// the plan and hash shown, exactly one of parent or child, and the planning the view reported. The
-// factory resolves who confirms from the caller's own token.
-export interface CoordinationConfirmation {
-  plan: CoordinationView["plan"]; planHash: string;
-  parent?: { planHash: string };
-  child?: { childID: string; childFingerprint: string; planVersion: number };
-  planning: { attemptID: string; effectiveRequester: string; reservedMicroUSD: number; settledMicroUSD: number };
-}
-
-// A coordination parent's family (internal/summary CoordinationFlow), filtered for this viewer by
-// the broker: a withheld child is only restrictedChildren. Drawn apart from split/parent.
-export interface CoordinationNode {
-  id: string; kind: "child" | "integration"; childID?: string; repository?: string; phase?: string; reason?: string;
-  roles: string[]; room?: string; issueURL?: string; prURL?: string; disabled: boolean; requiredConfirmation?: "parent" | "child";
-}
-export interface CoordinationEdge { from: string; to: string; kind: "artifact" | "integration"; name?: string; state: string }
-export interface CoordinationFlow { planVersion: number; planHash: string; nodes: CoordinationNode[]; edges: CoordinationEdge[]; restrictedChildren: number }
-
 // ProposedPlan is summary/v1's status.proposedPlan: the bounded task, the files it expects to touch,
@@ -183,3 +143,2 @@ export interface Summary {
   flow?: Flow;
-  coordination?: CoordinationView;
   cursor: string;
````

- [ ] **Step 4: Take it out of the tests, the previews and the design notes**

````diff
--- a/web/test/api.test.ts
+++ b/web/test/api.test.ts
@@ -1,3 +1,3 @@
 import { afterEach, describe, expect, it, vi } from "vitest";
-import { api, confirmCoordination, fetchEvents, fetchNeeds, nav, SignInRequired } from "../src/api";
+import { api, fetchEvents, fetchNeeds, nav, SignInRequired } from "../src/api";
 import { listRooms, newRoomForm } from "../src/view";
@@ -138,17 +138 @@ describe("fetchEvents", () => {
 });
-
-describe("confirmCoordination", () => {
-  it("posts the confirmation and names a bounded refusal", async () => {
-    const calls: [string, RequestInit][] = [];
-    const answer = (status: number, body: unknown) => vi.fn(async (url: string, init: RequestInit) => {
-      calls.push([url, init]);
-      return { ok: status === 200, status, json: async () => body } as Response;
-    }) as unknown as typeof fetch;
-    await confirmCoordination("pppppppp", { planHash: "h" }, answer(200, {}));
-    expect(calls[0][0]).toBe("/api/coordinations/pppppppp/confirmations");
-    expect(calls[0][1].method).toBe("POST");
-    expect(JSON.parse(String(calls[0][1].body))).toEqual({ planHash: "h" });
-    await expect(confirmCoordination("pppppppp", {}, answer(409, { error: "stale_plan" }))).rejects.toThrow("stale_plan");
-    await expect(confirmCoordination("pppppppp", {}, answer(409, { error: "<b>see https://x</b>" }))).rejects.toThrow("HTTP 409");
-  });
-});
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -528,3 +528,3 @@ describe("a need's one action", () => {
   it("ends every card in an action: a control, a link out, or a line saying why there is none", async () => {
-    const { cards } = await draw({ hands: { openSession: () => {}, focusCoordination: () => {} }, driver: true });
+    const { cards } = await draw({ hands: { openSession: () => {} }, driver: true });
     expect(cards).toHaveLength(NEED_FIXTURES.length);
@@ -534,4 +534,4 @@ describe("a need's one action", () => {
     const { act } = await draw();
-    for (const [i, href] of [[0, "https://github.com/o/r/issues/2238"], [2, "https://github.com/o/r/issues/3"], [3, "https://github.com/o/r/pull/2760"],
-      [4, "https://github.com/o/r/pull/77"], [5, "https://github.com/o/r/pull/77"]] as const) {
+    for (const [i, href] of [[0, "https://github.com/o/r/issues/2238"], [1, "https://github.com/o/r/issues/3"], [2, "https://github.com/o/r/pull/2760"],
+      [3, "https://github.com/o/r/pull/77"], [4, "https://github.com/o/r/pull/77"]] as const) {
       const a = act(i).querySelector<HTMLAnchorElement>("a.need-go")!;
@@ -542,4 +542,4 @@ describe("a need's one action", () => {
     }
-    expect(act(3).textContent).toContain("Approve the head on the pull request ↗");
-    expect(act(3).textContent).toContain("the merge gate reads the approval there");
+    expect(act(2).textContent).toContain("Approve the head on the pull request ↗");
+    expect(act(2).textContent).toContain("the merge gate reads the approval there");
   });
@@ -547,3 +547,3 @@ describe("a need's one action", () => {
     const { act, sent } = await draw({ driver: true });
-    const b = act(7).querySelector<HTMLButtonElement>("button")!;
+    const b = act(6).querySelector<HTMLButtonElement>("button")!;
     expect(b.textContent).toBe("Hand the driver back to the factory");
@@ -551,14 +551,12 @@ describe("a need's one action", () => {
     expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "driver_give", to: "system:factory" } });
-    expect(act(8).querySelector("button")).toBeNull(); // a busy room: nothing to press
-    expect(act(8).textContent).toMatch(/starts when the other run in the room ends/);
+    expect(act(7).querySelector("button")).toBeNull(); // a busy room: nothing to press
+    expect(act(7).textContent).toMatch(/starts when the other run in the room ends/);
   });
-  it("takes a viewer who does not drive to Session › Driver, a recovery to the close button, a plan to the coordination panel", async () => {
+  it("takes a viewer who does not drive to Session › Driver, and a recovery to the close button", async () => {
     const went: string[] = [];
-    const { act } = await draw({ hands: { openSession: (to) => went.push(to), focusCoordination: () => went.push("coordination") } });
-    act(7).querySelector<HTMLButtonElement>("button")!.click();
-    act(6).querySelector<HTMLButtonElement>('button[data-act="need-close"]')!.click();
-    act(1).querySelector<HTMLButtonElement>("button")!.click();
-    expect(went).toEqual(["driver", "close", "coordination"]);
-    expect(act(6).querySelector("a.need-go")).toBeNull();
-    expect(act(1).querySelector("button")?.textContent).toBe("Confirm");
+    const { act } = await draw({ hands: { openSession: (to) => went.push(to) } });
+    act(6).querySelector<HTMLButtonElement>("button")!.click();
+    act(5).querySelector<HTMLButtonElement>('button[data-act="need-close"]')!.click();
+    expect(went).toEqual(["driver", "close"]);
+    expect(act(5).querySelector("a.need-go")).toBeNull();
   });
@@ -659,3 +657,3 @@ describe("a need's one action", () => {
   it("asks a question, with one primary answer and no pink one, on every kind it can answer here", async () => {
-    const hands: NeedHands = { openSession() {}, focusCoordination() {}, focusCapability() {}, openTeam() {}, retry() {}, answer() {}, split() {}, plan() {} };
+    const hands: NeedHands = { openSession() {}, focusCapability() {}, openTeam() {}, retry() {}, answer() {}, split() {}, plan() {} };
     const items = [...NEED_FIXTURES, { kind: "recovery", id: "r", what: "w", deeper: { workflow: "careful" } }, { kind: "question", act: "answer", id: "q", what: "w" },
@@ -717,3 +715,3 @@ describe("a need's one action", () => {
   it("never links a need back to the room page it sits on", async () => {
-    const { root } = await draw({ hands: { openSession: () => {}, focusCoordination: () => {} } });
+    const { root } = await draw({ hands: { openSession: () => {} } });
     expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href")).filter((h) => h?.startsWith("https://rooms.example/"))).toEqual([]);
@@ -723,6 +721,6 @@ describe("a need's one action", () => {
     document.body.append(root);
-    const b = cards[7].querySelector<HTMLButtonElement>("button")!;
+    const b = cards[6].querySelector<HTMLButtonElement>("button")!;
     b.focus();
     await panel.refresh();
-    expect(root.querySelectorAll("li.need")[7]).toBe(cards[7]);
+    expect(root.querySelectorAll("li.need")[6]).toBe(cards[6]);
     expect(document.activeElement).toBe(b);
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -1295,17 +1295,2 @@ describe("the room page", () => {
 
-    it("a parent's family draws the coordination panel from the same frame", async () => {
-      const coordination = { planVersion: 1, planHash: "abcdef0123", restrictedChildren: 0, edges: [],
-        nodes: [{ id: "contract", kind: "child", childID: "contract", roles: ["implementer"], disabled: true, requiredConfirmation: "parent" }] };
-      const { p } = await withFlow({ nodes: [], coordination });
-      const panel = p.app.querySelector<HTMLElement>(".room-body .rail-coordination")!;
-      expect(panel.hidden).toBe(false);
-      expect(panel.querySelector('[data-node="contract"] [data-waiting]')).not.toBeNull();
-      expect(p.app.querySelector(".rail-part, .rail-parent")).toBeNull();
-    });
-
-    it("a summary without a family hides the coordination panel", async () => {
-      const { p } = await withFlow(flow);
-      expect(p.app.querySelector<HTMLElement>(".rail-coordination")!.hidden).toBe(true);
-    });
-
     it("a summary without a flow draws no path, the rail kept for the run setup", async () => {
--- a/web/test/view.test.ts
+++ b/web/test/view.test.ts
@@ -649,11 +649,2 @@ describe("the room list's auto-refresh", () => {
 
-describe("a coordination parent's row", () => {
-  it("shows the family compactly, not a second needs list", () => {
-    const row: RoomRow = { id: "pppppppp", phase: "Active", owner: "o", driver: "d", dataClass: "public", lastSeq: 1, task: "Coordinating",
-      coordination: { planVersion: 2, restrictedChildren: 1, recoveryCode: "retry_child",
-        children: [{ id: "contract", phase: "Merged", dependsOn: [] }, { id: "consumer", phase: "Running", dependsOn: ["contract"] }] } };
-    expect(rowCells(row, new Date()).phase).toBe("Coordinating · family v2: contract Merged, consumer Running (+1 restricted). Next: Run the failed task again.");
-  });
-});
-
 describe("the five inbox types in the room list (phase G5)", () => {
````

````diff
--- a/.gitignore
+++ b/.gitignore
@@ -4,2 +4,3 @@ web/preview/full.js
 web/preview/demo.js
+web/preview/list.js
 web/preview/settings.js
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -306,4 +306,4 @@ composer, the YAML editor) 8 px (`--radius-row`), a control 6 px (`--radius-cont
 summary is `calc(var(--radius-md) - 1px)`). `--radius-card` (12 px) survives on bubbles and
-the brief, their tail corner `--radius-control`; new work uses `--radius-md`. Inline code, a copy
-button and a coordination lane take `--radius-control`. The radii off the scale that stay are a
+the brief, their tail corner `--radius-control`; new work uses `--radius-md`. Inline code and a copy
+button take `--radius-control`. The radii off the scale that stay are a
 focus ring's (2 px), a sub-control track's (the budget meter's 3 px, the approval bar's end,
@@ -762,3 +762,3 @@ line, the live tail's age and a sandbox check's time (`evidence.ts`) say none.
     16 px corners (the owner's choice, #345);
-  - the rail's lanes: `.rail-button` and `.rail-coordination-node`, 3 px in the lane's colour,
+  - the rail's lanes: `.rail-button`, 3 px in the lane's colour,
     muted to 70 % over the card once the run ends, dashed for a planned step;
--- a/web/preview/needs-fixtures.ts
+++ b/web/preview/needs-fixtures.ts
@@ -4,3 +4,3 @@ import type { NeedItem } from "../src/api";
 
-// Every needs/v1 kind as the route serves it (internal/summary's needs.go and coordination_needs.go),
+// Every needs/v1 kind as the route serves it (internal/summary's needs.go),
 // and the one action each card must end in: the control here when the room has one, else a link out
@@ -10,4 +10,2 @@ export const NEED_FIXTURES: NeedItem[] = [
     url: "https://github.com/o/r/issues/2238", action: { kind: "comment", label: "comment on the issue", url: "https://github.com/o/r/issues/2238" } },
-  { kind: "plan_confirmation", id: "p/parent/v2", what: "a maintainer of o/r confirms coordination plan v2",
-    action: { kind: "decide", label: "confirm in the parent room", url: "https://rooms.example/r/3kq7x2ma#coordination" } },
   { kind: "question", id: "3", what: "@alice answers the scoper's question by editing issue #3", url: "https://github.com/o/r/issues/3",
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -190,3 +190,3 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     needs: o.needs,
-    hands: { openSession: () => { session.open = true; }, focusCoordination: () => say("Offline preview: no coordination panel.") } });
+    hands: { openSession: () => { session.open = true; } } });
   const you = { ...snap.you };
````

- [ ] **Step 5: Build the page, run its tests, and check that the name is gone**

```bash
cd web
npx tsc --noEmit
npx vitest run test/api.test.ts test/needs.test.ts test/room.test.ts test/view.test.ts test/rooms-table.test.ts
npm run build
cd ..
! git grep -ic coordinat -- web ':!web/src/reasons.ts' ':!web/src/refusals.ts' ':!web/test/refusals.test.ts'
```

Expected: PASS, and the last command prints nothing.

- [ ] **Step 6: Commit**

```bash
git add -A web .gitignore internal/humanapi/ui/dist
git commit -m "feat(web)!: remove the coordination panel from the room page"
```

## Task 3: The Slack App and the `maku` command

**Files:**
- Delete: `internal/chat/slack/{coordbind,coordination,coordination_flow_test,coordination_test}.go`, `internal/maku/{coordination_checkout,coordination_checkout_test,coordination_open,coordination_open_test,coordination_worktrees_test}.go`
- Modify: `internal/chat/threads.go`, `internal/chat/slack/{app,brokertypes,flows,proposal,proposalaction,threads,webhooks}.go`, `internal/app/slackapp/slackapp.go`, `internal/app/maku.go`, `internal/maku/{client,localtools,mcp}.go`, `internal/mcpwire/mcpwire.go`, `internal/metrics/metrics.go`
- Test: `internal/chat/slack/{flows,answers,app,threads}_test.go`, `internal/chat/threads_test.go`, `internal/maku/{mcp,schema,thinrelay}_test.go`, `internal/app/{maku,maku_mcp}_test.go`, `internal/metrics/{metrics,slack_socket}_test.go`, `internal/humanapi/mcprelay_test.go`, `hack/e2e/routines_drill_test.go`

**Interfaces:**
- Consumes: `maku.ValidRepository` from Task 1 (`maku coordination checkout` stops using it here; other `maku` commands still do)
- Produces:
  - `slack.BrokerAPI` without `CoordinationPlan` and `CoordinationDraft`; `chat.Thread` and `chat.ThreadPatch` without `Coordination`
  - `terminalConfirm(in io.Reader, hints io.Writer, what string) func(context.Context, []string, int) (bool, error)`: one question is left, "Create the worktree?"
  - the MCP tools that `maku mcp` runs on this machine: `room_checkout` and `room_resume`
  - `mcpwire` without `CoordinationCheckout` and `CoordinationOpen`; `CoordinationPlan` and `CoordinationDraft` stay until Task 4

- [ ] **Step 1: Write the failing test**

A mention that names two repositories becomes one ordinary request. The second name may only be an example. The diff also drops two tests, of code that goes in Steps 4 and 5.

````diff
--- a/internal/chat/slack/flows_test.go
+++ b/internal/chat/slack/flows_test.go
@@ -678,38 +678,2 @@ func TestReplyBounds(t *testing.T) {
 
-// The context intake_plan is given is the requester's own words: the parent is the request and not a
-// reply, the App's messages are not words at all, a bystander's reply is not the requester's, and the
-// 4 KiB bound keeps the most recent replies whole and cuts an oversized one rather than dropping it.
-func TestFollowUps(t *testing.T) {
-	const bot, author = "U0BOT", "U02DEF"
-	msgs := []Message{
-		{TS: "1.1", User: author, Text: "<@U0BOT> the install link is dead"},
-		{TS: "1.2", ThreadTS: "1.1", User: bot, Text: "Proposal v1 · sha256:…"},
-		{TS: "1.3", ThreadTS: "1.1", User: author, Text: "  it belongs in owner/docs  "},
-		{TS: "1.4", ThreadTS: "1.1", User: "U07GHI", Text: "and while you are there, ship it"},
-		{TS: "1.5", ThreadTS: "1.1", User: author, Text: "the acceptance check is one click"},
-	}
-	if got, want := followUps(msgs, "1.1", bot, author, maxProposalContextBytes),
-		"Reply 1: it belongs in owner/docs\nReply 2: the acceptance check is one click"; got != want {
-		t.Fatalf("the context is %q, want %q", got, want)
-	}
-	// The bound keeps the most recent whole replies: the oldest goes first.
-	last := "Reply 1: the acceptance check is one click"
-	if got := followUps(msgs, "1.1", bot, author, len(last)); got != last {
-		t.Fatalf("the trimmed context is %q, want %q", got, last)
-	}
-	// One reply larger than the whole bound is cut to it, never dropped: it is the word the re-plan
-	// was asked for. Nothing longer than the bound ever leaves here.
-	long := []Message{
-		{TS: "1.1", User: author, Text: "the link"},
-		{TS: "1.2", ThreadTS: "1.1", User: author, Text: strings.Repeat("a", 64)},
-	}
-	if got := followUps(long, "1.1", bot, author, 32); len(got) != 32 || !strings.HasPrefix(got, "Reply 1: aaa") {
-		t.Fatalf("an oversized reply: %q (%d bytes)", got, len(got))
-	}
-	// No replies at all is no context: the thread's opening message is the request, never a reply.
-	if got := followUps(msgs[:1], "1.1", bot, author, maxProposalContextBytes); got != "" {
-		t.Fatalf("a thread with no reply has the context %q", got)
-	}
-}
-
 // CD7 and Review Focus 1: a thread holds one live proposal, so a second mention revises the message it
@@ -1097,18 +1061,8 @@ func TestMentionInAnUnreadableThreadPlansNothing(t *testing.T) {
 
-// v5 §4.5 covers a coordination proposal too: another user's two-repository mention in its thread
-// plans nothing and rewrites nothing.
-func TestMentionInAnotherUsersCoordinationChangesNothing(t *testing.T) {
-	rig := coordRig(t)
-	rig.mention("C03", "1729.0001", "<@U0BOT> publish the v1 schema in "+repoContracts+" and consume it in "+repoConsumer)
-	before := len(rig.posts())
-	rig.event(`{"type":"app_mention","channel":"C03","user":"U07GHI","ts":"1729.9001","thread_ts":"1729.0001",` +
-		`"text":"<@U0BOT> publish v2 in ` + repoContracts + ` and consume it in ` + repoConsumer + `"}`)
-	if n := len(rig.broker.coordPlans); n != 1 {
-		t.Fatalf("another user's mention planned the coordination again: %d plans", n)
-	}
-	if len(rig.posts()) != before || len(rig.slack.proposalEdits()) != 0 || len(rig.slack.updatesMade()) != 0 {
-		t.Fatalf("another user's mention wrote: posts %+v edits %+v", rig.posts(), rig.slack.proposalEdits())
-	}
-	if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U07GHI" || e[0].text != chat.NotAuthorLine {
-		t.Fatalf("the mentioner saw %+v", e)
+// A mention that names two repositories is one ordinary request: the second may only be an example.
+func TestMentionNamingTwoRepositoriesIsOneRequest(t *testing.T) {
+	rig, _ := withProposals(t)
+	rig.mention("C03", "1729.0001", "<@U0BOT> give Smana/ai-native-ref the release job <https://github.com/acme/tools> has")
+	if n := len(rig.broker.handoffCalls()); n != 1 {
+		t.Fatalf("planned %d times, want 1: %+v", n, rig.posts())
 	}
````

- [ ] **Step 2: Run it and see it fail**

```bash
go test ./internal/chat/slack -run TestMentionNamingTwoRepositoriesIsOneRequest -count=1
```

Expected: FAIL. `flows_test.go:1067: planned 0 times, want 1: [{ts:1729.1000 channel:C03 thread:1729.0001 text:This channel does not serve every repository named, so nothing was planned: name repositories this channel serves. …`

- [ ] **Step 3: See what names it**

```bash
! git grep -ic coordinat -- internal/chat internal/maku internal/app/slackapp 'internal/app/maku*.go'
```

Expected: FAIL. It prints 30 files, from `internal/app/maku.go:16` on.

- [ ] **Step 4: Delete the files that go whole**

```bash
git rm -q internal/chat/slack/{coordbind,coordination,coordination_flow_test,coordination_test}.go
git rm -q internal/maku/{coordination_checkout,coordination_checkout_test,coordination_open,coordination_open_test,coordination_worktrees_test}.go
```

- [ ] **Step 5: Take it out of the Slack App**

`followUps`, `numberReplies` and `(*App).deliver` go too: only a coordination called them outside tests. The tests call `deliverEvent`, which is what the App runs.

````diff
--- a/internal/app/slackapp/slackapp.go
+++ b/internal/app/slackapp/slackapp.go
@@ -364,7 +364,5 @@ type slackRecorder struct {
 var (
-	_ slack.ProjectionRecorder       = (*slackRecorder)(nil)
-	_ slack.CoordinationBindRecorder = (*slackRecorder)(nil)
-	_ slack.FeedRecorder             = (*slackRecorder)(nil)
-	_ slack.ModalRecorder            = (*slackRecorder)(nil)
-	_ slack.ProjectCardRecorder      = (*slackRecorder)(nil)
+	_ slack.FeedRecorder        = (*slackRecorder)(nil)
+	_ slack.ModalRecorder       = (*slackRecorder)(nil)
+	_ slack.ProjectCardRecorder = (*slackRecorder)(nil)
 )
@@ -388,8 +386,2 @@ func newSlackRecorder(exp *metrics.Exporter) (*slackRecorder, error) {
 
-// CoordinationBindAbandoned counts one coordination parent not followed in its thread under
-// maku_slack_coordination_bind_abandoned_total.
-func (r *slackRecorder) CoordinationBindAbandoned(ctx context.Context) {
-	r.proposals.CoordinationBindAbandoned(ctx)
-}
-
 // SocketState records maku_slack_socket_state: whether Socket Mode's connection is up.
@@ -417,8 +409,2 @@ func (r *slackRecorder) SlackIntent(ctx context.Context, tier, intent, outcome s
 
-// CoordinationProjection counts one coordination delivery under
-// maku_slack_coordination_projection_total{outcome}.
-func (r *slackRecorder) CoordinationProjection(ctx context.Context, outcome string) {
-	r.proposals.CoordinationProjection(ctx, outcome)
-}
-
 // FeedThread counts one universal repository channel feed operation under
--- a/internal/chat/slack/app.go
+++ b/internal/chat/slack/app.go
@@ -58,4 +58,4 @@ type BrokerAPI interface {
 	Decide(ctx context.Context, r chat.ActionRequest) (chat.ActionResult, error)
-	// Task and Inbox are the reads a filed thread makes (UX4): Task for status, coordination, changes
-	// and PR, Inbox for what needs a person in that room.
+	// Task and Inbox are the reads a filed thread makes (UX4): Task for status, changes and PR, Inbox
+	// for what needs a person in that room.
 	Task(ctx context.Context, room string) (TaskResult, error)
@@ -81,6 +81,2 @@ type BrokerAPI interface {
 	IntentClassify(ctx context.Context, in IntentRequest) (IntentResult, error)
-	// CoordinationPlan and CoordinationDraft are a two-repository mention's planner and its parent's
-	// draft (v4): neither confirms, files nor runs anything.
-	CoordinationPlan(ctx context.Context, in CoordinationPlanRequest) (CoordinationPlanResult, error)
-	CoordinationDraft(ctx context.Context, parent string, res CoordinationPlanResult, onBehalfOf string) error
 	// RoutineDigest reads GET /api/routines/digest for an upkeep channel's weekly scorecard.
@@ -187,3 +183,2 @@ type App struct {
 
-	binds        binder               // coordination parents waiting for their room to be minted (coordbind.go)
 	projectCards projectCardDebouncer // debounced project.updated card refreshes per (channel, project) (projectcard.go)
@@ -421,5 +416,4 @@ func (a *App) Wait(ctx context.Context) error {
 	done := make(chan struct{})
-	a.binds.stop()
 	a.projectCards.stop()
-	go func() { a.workers.Wait(); a.digestWG.Wait(); a.binds.wg.Wait(); a.projectCards.wg.Wait(); close(done) }()
+	go func() { a.workers.Wait(); a.digestWG.Wait(); a.projectCards.wg.Wait(); close(done) }()
 	select {
--- a/internal/chat/slack/brokertypes.go
+++ b/internal/chat/slack/brokertypes.go
@@ -11,3 +11,2 @@ import (
 	"github.com/Smana/maku/internal/chat"
-	"github.com/Smana/maku/internal/coordinationwire"
 	"github.com/Smana/maku/internal/envelope"
@@ -54,4 +53,3 @@ var linkCodeRE = regexp.MustCompile(chat.HandoffIDPattern)
 
-// Broker is chat.Broker plus the Slack-only reads: task (rendered through roomview) and the two
-// coordination tools, whose plans the App reads through coordinationwire.
+// Broker is chat.Broker plus the Slack-only read: task (rendered through roomview).
 type Broker struct {
@@ -67,4 +65,4 @@ type TaskQuestion struct {
 // TaskResult is task/v1 as a thread reads it (UX4): the task's room, its page, its status (the
-// summary's, with the spend and the gate's decision), its runs, what it needs, its coordination view
-// when it is a parent, and the milestones since the cursor.
+// summary's, with the spend and the gate's decision), its runs, what it needs, and the milestones
+// since the cursor.
 type TaskResult struct {
@@ -74,12 +72,11 @@ type TaskResult struct {
 	// id and its URL only.
-	Restricted   bool                 `json:"restricted,omitempty"`
-	Text         string               `json:"text"`
-	Cursor       string               `json:"cursor"`
-	Runs         []envelope.RunFact   `json:"runs"`
-	NeedsYou     []summary.Need       `json:"needsYou"`
-	Question     *TaskQuestion        `json:"question,omitempty"`
-	Queued       []summary.QueuedNote `json:"queued,omitempty"`
-	Coordination json.RawMessage      `json:"coordination"`
-	Items        []roomview.Milestone `json:"items"`
-	More         int                  `json:"more"`
+	Restricted bool                 `json:"restricted,omitempty"`
+	Text       string               `json:"text"`
+	Cursor     string               `json:"cursor"`
+	Runs       []envelope.RunFact   `json:"runs"`
+	NeedsYou   []summary.Need       `json:"needsYou"`
+	Question   *TaskQuestion        `json:"question,omitempty"`
+	Queued     []summary.QueuedNote `json:"queued,omitempty"`
+	Items      []roomview.Milestone `json:"items"`
+	More       int                  `json:"more"`
 	// Status is summary/v1's status object, decoded into a summary so the thread's answers read the
@@ -89,8 +86,7 @@ type TaskResult struct {
 
-// Summary is the task as summary/v1: the room, its page, its status, its runs, its needs and its
-// coordination view — the fields a thread's answers, coordination updates and the end line read.
-// A status that does not decode is left empty.
+// Summary is the task as summary/v1: the room, its page, its status, its runs and its needs — the
+// fields a thread's answers and the end line read. A status that does not decode is left empty.
 func (t TaskResult) Summary() summary.Summary {
 	var s summary.Summary
-	s.Room, s.URL, s.Runs, s.NeedsYou, s.Coordination = t.Room, t.URL, t.Runs, t.NeedsYou, t.Coordination
+	s.Room, s.URL, s.Runs, s.NeedsYou = t.Room, t.URL, t.Runs, t.NeedsYou
 	if len(t.Queued) > 0 {
@@ -126,66 +122 @@ func (b Broker) Task(ctx context.Context, room string) (TaskResult, error) {
 }
-
-// CoordinationPlanRequest is coordination_plan's arguments: the mention's words, the user's primary
-// first, the two candidates, the user it plans for and, to replan, the draft's id and next version.
-type CoordinationPlanRequest struct {
-	Text, Context, Primary string
-	Candidates             []string
-	OnBehalfOf             string
-	ID                     string `json:"id,omitempty"`
-	Version                int32  `json:"version,omitempty"`
-}
-
-// CoordinationPlanResult is coordination_plan's answer, kept as the broker served it: the plan and its
-// planning record pass back to coordination_draft byte for byte, and the App reads the plan through its
-// own read model (PlanView), never the Task CRD's types.
-type CoordinationPlanResult struct {
-	Plan     json.RawMessage `json:"plan"`
-	Hash     string          `json:"hash"`
-	Planning json.RawMessage `json:"planning"`
-}
-
-// PlanView is the plan as the App reads it: its id, version, primary and children.
-func (r CoordinationPlanResult) PlanView() (coordinationwire.Plan, error) {
-	var p coordinationwire.Plan
-	if err := json.Unmarshal(r.Plan, &p); err != nil {
-		return coordinationwire.Plan{}, fmt.Errorf("slackapp: coordination_plan plan: %w", err)
-	}
-	return p, nil
-}
-
-// CoordinationPlan is coordination_plan, the broker's governed multi-repository planner: it files
-// nothing.
-func (b Broker) CoordinationPlan(ctx context.Context, in CoordinationPlanRequest) (CoordinationPlanResult, error) {
-	args := map[string]any{"text": in.Text, "primary": in.Primary, "candidates": in.Candidates, "on_behalf_of": in.OnBehalfOf}
-	if in.Context != "" {
-		args["context"] = in.Context
-	}
-	if in.ID != "" {
-		args["id"], args["version"] = in.ID, in.Version
-	}
-	sc, err := b.Call(ctx, mcpwire.CoordinationPlan, args)
-	if err != nil {
-		return CoordinationPlanResult{}, err
-	}
-	var out CoordinationPlanResult
-	if err := json.Unmarshal(sc, &out); err != nil {
-		return CoordinationPlanResult{}, fmt.Errorf("slackapp: coordination_plan result: %w", err)
-	}
-	return out, nil
-}
-
-// CoordinationDraft is coordination_draft: the planner's plan and planning record, as it served them,
-// stored as the parent's draft for the user. It confirms nothing; the parent is confirmed on its room
-// page.
-func (b Broker) CoordinationDraft(ctx context.Context, parent string, res CoordinationPlanResult, onBehalfOf string) error {
-	plan, err := res.PlanView()
-	if err != nil {
-		return err
-	}
-	if parent != plan.ID {
-		return fmt.Errorf("slackapp: coordination_draft: %q is not the plan's parent", parent)
-	}
-	_, err = b.Call(ctx, mcpwire.CoordinationDraft, map[string]any{"plan": res.Plan, "planHash": res.Hash, "planning": res.Planning,
-		"on_behalf_of": onBehalfOf})
-	return err
-}
--- a/internal/chat/slack/flows.go
+++ b/internal/chat/slack/flows.go
@@ -240,5 +240,2 @@ func (a *App) reply(ctx context.Context, ev slackEvent) string {
 	}
-	if m, cp, ok := a.coordinationThread(msgs); ok {
-		return a.replanCoordination(ctx, ev, ev.ThreadTS, msgs, m, cp)
-	}
 	prop, closed := a.threadProposal(msgs)
--- a/internal/chat/slack/proposal.go
+++ b/internal/chat/slack/proposal.go
@@ -824,5 +824,4 @@ const (
 	maxProposalRequestBytes = 16 << 10
-	// maxProposalContextBytes is intake_plan's context bound, measured in bytes on what the reply flow
-	// sends as context — the requester's replies, numbered — so a thread's whole history never has to
-	// fit and nothing is sent that the tool would refuse whole.
+	// maxProposalContextBytes is intake_plan's context bound, measured in bytes on the reply the flow
+	// sends, so nothing is sent that the tool would refuse whole.
 	maxProposalContextBytes = 4 << 10
@@ -926,4 +925,3 @@ func (a *App) propose(ctx context.Context, ev slackEvent, ch Channel, thread, te
 	// v5 §4.5: an open proposal is its author's alone. Anyone else's mention changes nothing, and they
-	// alone are told to start their own. It runs before the coordination route, so a coordination
-	// proposal is its author's too.
+	// alone are told to start their own.
 	if author := threadAuthor(prev, msgs, a); author != "" && author != ev.User {
@@ -932,15 +930,2 @@ func (a *App) propose(ctx context.Context, ev slackEvent, ch Channel, thread, te
 	}
-	// v4: exactly two named repositories select a coordination, planned through coordination_plan
-	// and confirmed on the parent's room page; any other count keeps this single-repository flow.
-	coordLatest, _, coordThread := a.coordinationThread(msgs)
-	repos, code := a.coordinationRoute(ctx, ev, ch, thread, text, latest != nil)
-	if code != "" {
-		return code
-	}
-	if repos != nil {
-		return a.proposeCoordination(ctx, ev, thread, text, repos, coordLatest)
-	}
-	if coordThread {
-		return a.refusedLine(ctx, ev.Channel, thread, coordinationTooManyLine)
-	}
 	if prev != nil && prev.Rev >= maxProposalRevisions {
@@ -1125,49 +1110,2 @@ func notProposed(refusal, user string, served ...string) (code, text string, pas
 
-// followUps is a thread as intake_plan's context: the requester's own replies, in order, each on its
-// own line as `Reply 1: …`, so the planner reads which words came when (CD14's "a reply re-plans").
-//
-// Only the requester's words are an edit of their request, so a bystander's reply is not in it — the
-// App reads no one else's message into a plan it files for this one — and the App's own messages are
-// not words at all: the proposal, the Filed line and every refusal line it wrote stay out.
-//
-// budget is intake_plan's context bound, measured in bytes on what is sent. The most recent replies
-// are the ones the person just wrote, so those are kept and the older ones go; a reply larger than the
-// whole bound is cut to it rather than dropped, because the word that asked for the re-plan is the one
-// the plan is re-made from. Nothing longer than the bound ever leaves here.
-func followUps(msgs []Message, thread, bot, author string, budget int) string {
-	var said []string
-	for i := range msgs {
-		m := &msgs[i]
-		// The parent is the request itself, passed as the plan's text, never a reply.
-		if m.TS == "" || m.TS == thread || m.User == "" || m.User == bot || m.User != author {
-			continue
-		}
-		if text := strings.TrimSpace(m.Text); text != "" {
-			said = append(said, text)
-		}
-	}
-	if len(said) == 0 || budget <= 0 {
-		return ""
-	}
-	for {
-		out := numberReplies(said)
-		if len(out) <= budget {
-			return out
-		}
-		if len(said) == 1 {
-			return clipReply(out, budget)
-		}
-		said = said[1:]
-	}
-}
-
-// numberReplies is the replies as the planner reads them: in order, each `Reply n: ` and its text.
-func numberReplies(said []string) string {
-	lines := make([]string, len(said))
-	for i, text := range said {
-		lines[i] = "Reply " + strconv.Itoa(i+1) + ": " + text
-	}
-	return strings.Join(lines, "\n")
-}
-
 // clipReply is s cut to budget bytes without splitting a character: half a rune is noise to the
@@ -1790,4 +1728,4 @@ func proposalMeta(p ProposalPayload) (*Metadata, error) {
 
-// threadAuthor is who the thread's open proposal, its open planner question or its coordination
-// proposal belongs to: "" when the thread holds none.
+// threadAuthor is who the thread's open proposal or its open planner question belongs to: "" when
+// the thread holds neither.
 func threadAuthor(prev *ProposalPayload, msgs []Message, a *App) string {
@@ -1799,5 +1737,2 @@ func threadAuthor(prev *ProposalPayload, msgs []Message, a *App) string {
 	}
-	if _, cp, ok := a.coordinationThread(msgs); ok {
-		return cp.Author
-	}
 	return ""
--- a/internal/chat/slack/proposalaction.go
+++ b/internal/chat/slack/proposalaction.go
@@ -126,6 +126,2 @@ func (a *App) proposalPress(ctx context.Context, in interaction) string {
 	// Filed line or a foreign message is no more a proposal to a press than to a reply.
-	// A coordination proposal has no Confirm or Cancel: a press on one is forged, and decides nothing.
-	if line := a.coordinationPress(ctx, msg.Metadata); line != "" && msg.User == a.BotUserID {
-		return a.pressAnswer(ctx, in, thread, line, "refused")
-	}
 	if tc, ok := msg.Metadata.taskConfirmPayload(); ok && msg.User == a.BotUserID && in.ActionID == actionProposalCancel {
--- a/internal/chat/slack/threads.go
+++ b/internal/chat/slack/threads.go
@@ -11,6 +11,2 @@ import (
 
-// coordinationParent is the coordination marker a parent's row carries on the broker's wire
-// (chat.Thread.Coordination): the thread is told the family, recomputed at every event.
-const coordinationParent = "parent"
-
 // errNoBinding is a Patch for a room the thread store does not bind.
@@ -20,3 +16,3 @@ var errNoBinding = errors.New("slack: the room has no thread binding")
 // repository, who asked and who filed) and the per-room state only Patch changes (its end line, its
-// done mention, its coordination marker). IsDM is the broker's, derived from the channel.
+// done mention). IsDM is the broker's, derived from the channel.
 type Thread struct {
@@ -35,5 +31,2 @@ type Thread struct {
 	DoneMentioned bool
-	// Coordination marks a coordination parent's thread (v4): its deliveries are recomputed against
-	// the channel at every event (projectCoordination), never posted as a single room's line.
-	Coordination bool
 	// RootMessageID is the ts of the universal repo channel feed's live-edited root message (D8),
@@ -65,3 +58,3 @@ func (t Thread) actorFor(reason string) string {
 // a room at its first write and sends only the binding (channel, thread, repository, author, filer);
-// the end line, the done mention and the coordination marker change only through Patch.
+// the end line and the done mention change only through Patch.
 type Threads interface {
@@ -91,3 +84,3 @@ func (b BrokerThreads) Get(ctx context.Context, room string) (Thread, bool, erro
 	return Thread{Channel: t.Channel, TS: t.Thread, Repository: t.Repository, Author: t.Author, Filer: t.Filer,
-		EndTS: t.EndMessage, DoneMentioned: t.DoneMentioned, Coordination: t.Coordination == coordinationParent,
+		EndTS: t.EndMessage, DoneMentioned: t.DoneMentioned,
 		RootMessageID: t.RootMessageID, ProjectID: t.ProjectID, IsDM: t.IsDM}, true, nil
--- a/internal/chat/slack/webhooks.go
+++ b/internal/chat/slack/webhooks.go
@@ -78,3 +78,3 @@ func (a *App) FeedFacts(ctx context.Context, th chat.Thread) (chat.FeedFacts, er
 // countedInPlace is the outcome a path returns when it counted its own word instead of handing one
-// back: the approval-close path does (closeCard, counted in deliver, D10), so one request keeps one
+// back: the approval-close path does (closeCard, counted in deliverEvent, D10), so one request keeps one
 // outcome and its word never becomes the 502 the broker retries.
@@ -82,11 +82,2 @@ const countedInPlace = chat.OutcomeCounted
 
-// deliver is one delivery's body as the thread hears it.
-func (a *App) deliver(ctx context.Context, body []byte) string {
-	var e webhook.Event
-	if json.Unmarshal(body, &e) != nil || !slices.Contains(webhook.Types(), e.Type) {
-		return "ignored"
-	}
-	return a.deliverEvent(ctx, e)
-}
-
 // deliverEvent is one decoded event as the thread hears it; its answer is the request's outcome.
@@ -144,10 +135,2 @@ func (a *App) deliverEvent(ctx context.Context, e webhook.Event) string {
 	}
-	// v4: a coordination parent's thread is told only what its channel may see of the family now.
-	if th.Coordination {
-		ch, served := a.Channels[th.Channel]
-		if !served || !coordinationNotifies(ch, e.Type) {
-			return "ignored"
-		}
-		return a.deliverCoordination(ctx, th, ch, e.Room)
-	}
 	ch, served := a.channelOf(th.Channel)
@@ -420,8 +403 @@ func (a *App) line(e webhook.Event, th Thread) (string, bool) {
 }
-
-func coordinationNotifies(ch Channel, event string) bool {
-	if ch.notifies(event) {
-		return true
-	}
-	return ch.Notify == nil && (event == "room.merged" || event == "room.reverted")
-}
--- a/internal/chat/threads.go
+++ b/internal/chat/threads.go
@@ -16,4 +16,4 @@ import (
 // host several): who asked and who filed it (empty for an upkeep row), its feed, pinned and end
-// messages, whether its done line already mentioned, and the coordination parent it belongs to. IsDM
-// and ExpiresAt are the broker's; Put never sends them.
+// messages, and whether its done line already mentioned. IsDM and ExpiresAt are the broker's; Put
+// never sends them.
 type Thread struct {
@@ -33,3 +33,2 @@ type Thread struct {
 	DoneMentioned bool      `json:"doneMentioned,omitempty"`
-	Coordination  string    `json:"coordination,omitempty"`
 	IsDM          bool      `json:"isDM,omitempty"`
@@ -46,3 +45,2 @@ type ThreadPatch struct {
 	DoneMentioned *bool   `json:"doneMentioned,omitempty"`
-	Coordination  *string `json:"coordination,omitempty"`
 	RootMessageID *string `json:"rootMessageId,omitempty"`
@@ -73,3 +71,3 @@ type BrokerThreadStore struct {
 // threadPut is PUT /api/chat/threads's body, exactly the fields the broker's strict decoder takes: a
-// row read back carries end, done and coordination state, which only Patch sets.
+// row read back carries end and done state, which only Patch sets.
 type threadPut struct {
@@ -90,4 +88,4 @@ type threadPut struct {
 // Put binds a room to its thread at the room's first write (PUT /api/chat/threads, keyed by room);
-// the same binding again refreshes its expiry. EndMessage, DoneMentioned and Coordination are never
-// sent (the broker refuses them on PUT): they change only through Patch.
+// the same binding again refreshes its expiry. EndMessage and DoneMentioned are never sent (the broker
+// refuses them on PUT): they change only through Patch.
 func (s BrokerThreadStore) Put(ctx context.Context, t Thread) error {
--- a/internal/metrics/metrics.go
+++ b/internal/metrics/metrics.go
@@ -971,5 +971,3 @@ type SlackProposals struct {
 	answers          metric.Int64Counter
-	projections      metric.Int64Counter
 	intents          metric.Int64Counter
-	abandoned        metric.Int64Counter
 	feedThreads      metric.Int64Counter
@@ -1000,10 +998,2 @@ func NewSlackProposals(meter metric.Meter) (*SlackProposals, error) {
 	}
-	if p.projections, err = meter.Int64Counter("slack_coordination_projection_total",
-		metric.WithDescription("Coordination deliveries, by what the thread's channel may see: full, coarse or dropped (v4).")); err != nil {
-		return nil, fmt.Errorf("metrics: slack_coordination_projection_total: %w", err)
-	}
-	if p.abandoned, err = meter.Int64Counter("slack_coordination_bind_abandoned_total",
-		metric.WithDescription("Coordination parents whose room could not be bound to their Slack thread within the budget.")); err != nil {
-		return nil, fmt.Errorf("metrics: slack_coordination_bind_abandoned_total: %w", err)
-	}
 	if p.feedThreads, err = meter.Int64Counter("slack_feed_threads_total",
@@ -1023,16 +1013,2 @@ func NewSlackProposals(meter metric.Meter) (*SlackProposals, error) {
 
-// projectionOutcome is outcome when slack_coordination_projection_total knows it, else "other".
-func projectionOutcome(outcome string) string {
-	switch outcome {
-	case "full", "coarse", "dropped":
-		return outcome
-	}
-	return "other"
-}
-
-// CoordinationProjection counts one coordination delivery by its channel's projection.
-func (p *SlackProposals) CoordinationProjection(ctx context.Context, outcome string) {
-	p.projections.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", projectionOutcome(outcome))))
-}
-
 // ProposalUpdate counts one proposal action (CD7): mention, reply, confirm, cancel, repost or
@@ -1156,6 +1132,2 @@ func (s *Set) WebhookDisabled(ctx context.Context, subscriber string, disabled b
 
-// CoordinationBindAbandoned counts one coordination parent the Slack App gave up binding to its thread
-// (slack_coordination_bind_abandoned_total).
-func (p *SlackProposals) CoordinationBindAbandoned(ctx context.Context) { p.abandoned.Add(ctx, 1) }
-
 func feedModeLabel(mode string) string {
````

- [ ] **Step 6: Take it out of the `maku` command and of `maku mcp`**

`coordCodeRE` checked the code of every refusal, so it stays under the name `refusalCodeRE`.

````diff
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -94,7 +94,2 @@ const makuUsage = `usage: maku <command>
                                   and print the next command or open --agent claude|opencode in the worktree
-  coordination checkout <parent> [--workspace owner/name=path]...
-                                  check every child of a coordination parent out, detached at the exact commit the
-                                  parent names, under ../<this repository>.<parent>, with maku-coordination.json; this
-                                  directory is the primary's clone, --workspace names each other repository's clone.
-                                  All or nothing; it asks (y/N) once before files that run code
   watch [<room>] [--project <project>] [--tail N]
@@ -231,3 +226,3 @@ const makuUsage = `usage: maku <command>
                                   signs you in from a tool call; --advanced also lists the tools that work on
-                                  this machine (room_checkout, room_resume, coordination_checkout, coordination_open)
+                                  this machine (room_checkout, room_resume)
   completion <bash|zsh|fish>      print a shell completion script: source <(maku completion bash)
@@ -400,3 +395,3 @@ func (r Maku) run(ctx context.Context, args []string) error {
 		return r.help(args)
-	case "login", "token", "rooms", "projects", "project", "needs", "status", "why", "changes", "checkout", "resume", "coordination", "watch", "follow", "unfollow", "comment", "post", "queue", "cancel", "approve", "start", "retry", "answer", "split", "plan", "stages", "workflow", "routine", "teach", "skills", "learning", "fork", "run", "doctor", "mcp":
+	case "login", "token", "rooms", "projects", "project", "needs", "status", "why", "changes", "checkout", "resume", "watch", "follow", "unfollow", "comment", "post", "queue", "cancel", "approve", "start", "retry", "answer", "split", "plan", "stages", "workflow", "routine", "teach", "skills", "learning", "fork", "run", "doctor", "mcp":
 	default:
@@ -519,4 +514,2 @@ func (r Maku) run(ctx context.Context, args []string) error {
 		return r.resume(ctx, c, args)
-	case "coordination":
-		return r.coordination(ctx, c, args)
 	case "watch":
@@ -1970,3 +1963,3 @@ func (r Maku) checkout(ctx context.Context, c maku.Client, args []string) error
 	co := maku.Checkout{Workspace: dir, Room: pos[0], Repository: rows[i].Repository, PR: rows[i].PR}
-	co.Confirm = terminalConfirm(in, hints, "agent/"+pos[0], "Create the worktree?")
+	co.Confirm = terminalConfirm(in, hints, "agent/"+pos[0])
 	got, err := co.Run(ctx)
@@ -2025,3 +2018,3 @@ func (r Maku) resume(ctx context.Context, c maku.Client, args []string) error {
 		Agent:      *agent,
-		Confirm:    terminalConfirm(in, hints, "agent/"+pos[0], "Create the worktree?"),
+		Confirm:    terminalConfirm(in, hints, "agent/"+pos[0]),
 	}
@@ -2050,3 +2043,3 @@ func (r Maku) resume(ctx context.Context, c maku.Client, args []string) error {
 // refusal, when in is not one.
-func terminalConfirm(in io.Reader, hints io.Writer, what, question string) func(context.Context, []string, int) (bool, error) {
+func terminalConfirm(in io.Reader, hints io.Writer, what string) func(context.Context, []string, int) (bool, error) {
 	f, ok := in.(*os.File)
@@ -2056,3 +2049,3 @@ func terminalConfirm(in io.Reader, hints io.Writer, what, question string) func(
 	return func(_ context.Context, files []string, more int) (bool, error) {
-		_, _ = fmt.Fprintf(hints, "%s changes files that run code on your machine:\n  %s\n%s [y/N] ", what, strings.Join(maku.CodeSpans(files, more), "\n  "), question)
+		_, _ = fmt.Fprintf(hints, "%s changes files that run code on your machine:\n  %s\nCreate the worktree? [y/N] ", what, strings.Join(maku.CodeSpans(files, more), "\n  "))
 		line, err := bufio.NewReader(io.LimitReader(f, 64)).ReadString('\n')
@@ -2065,64 +2058,2 @@ func terminalConfirm(in io.Reader, hints io.Writer, what, question string) func(
 
-// coordination is maku coordination checkout (v4 MR14): the parent's checkout document from the
-// broker, then every child's detached worktree at its exact commit.
-func (r Maku) coordination(ctx context.Context, c maku.Client, args []string) error {
-	if len(args) == 0 || args[0] != "checkout" {
-		return fmt.Errorf("coordination checkout <parent> [--workspace owner/name=path]...\n%s", makuUsage)
-	}
-	fs := flag.NewFlagSet("coordination checkout", flag.ContinueOnError)
-	workspaces := map[string]string{}
-	fs.Func("workspace", "owner/name=path: the clone of a non-primary repository", func(v string) error {
-		repo, path, ok := strings.Cut(v, "=")
-		if !ok || path == "" || !maku.ValidRepository(repo) {
-			return errors.New("--workspace is owner/name=path")
-		}
-		if _, dup := workspaces[repo]; dup {
-			return fmt.Errorf("--workspace %s is given twice", maku.SafeText(repo))
-		}
-		workspaces[repo] = path
-		return nil
-	})
-	pos, err := flags(fs, args[1:])
-	if err != nil || len(pos) != 1 {
-		return fmt.Errorf("coordination checkout <parent>: %w", errors.Join(err, errors.New("one parent")))
-	}
-	doc, err := c.CoordinationCheckout(ctx, pos[0])
-	if err != nil {
-		return err
-	}
-	dir := r.Cwd
-	if dir == "" {
-		if dir, err = os.Getwd(); err != nil {
-			return err
-		}
-	}
-	hints := r.Err
-	if hints == nil {
-		hints = os.Stderr
-	}
-	in := r.In
-	if in == nil {
-		in = os.Stdin
-	}
-	co := maku.CoordinationCheckout{Workspace: dir, Workspaces: workspaces, Document: doc,
-		Confirm: terminalConfirm(in, hints, "the coordination family", "Create its worktrees?")}
-	got, err := co.Run(ctx)
-	var refusal *maku.CheckoutRefusal
-	if errors.As(err, &refusal) {
-		return fmt.Errorf("coordination checkout: %s", maku.SafeText(refusal.Error()))
-	}
-	if err != nil {
-		return err
-	}
-	for _, w := range got.Children {
-		note := "created"
-		if w.Reused {
-			note = "already there"
-		}
-		_, _ = fmt.Fprintf(hints, "%s (%s) at %s: %s, %s\n", maku.SafeText(w.ChildID), maku.SafeText(w.Repository), w.SHA[:12], note, maku.SafeText(w.Path))
-	}
-	_, err = fmt.Fprintln(r.Out, maku.SafeText(got.ManifestPath))
-	return err
-}
-
 func (r Maku) stages(ctx context.Context, c maku.Client, args []string) error {
--- a/internal/maku/client.go
+++ b/internal/maku/client.go
@@ -24,6 +24,3 @@ import (
 
-	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/factory/stages"
@@ -123,6 +120,6 @@ func refusal(op string, resp *http.Response) *Refusal {
 		}
-		if json.Unmarshal(body, &j) == nil && coordCodeRE.MatchString(j.Error) {
+		if json.Unmarshal(body, &j) == nil && refusalCodeRE.MatchString(j.Error) {
 			r.Refused, r.Refusal = j.Error, j.Refusal
 			for _, b := range j.Blockers {
-				if coordCodeRE.MatchString(b) {
+				if refusalCodeRE.MatchString(b) {
 					r.Blockers = append(r.Blockers, b)
@@ -828,90 +825,4 @@ func (c Client) Comment(ctx context.Context, roomID, text string) (wire.ServerFr
 
-// CoordinationCheckout is GET /api/coordinations/{parent}/checkout (MR14): the family's whole
-// checkout document, or an error; never a partial one.
-func (c Client) CoordinationCheckout(ctx context.Context, parent string) (coordinationview.CheckoutDocument, error) {
-	var d coordinationview.CheckoutDocument
-	h, err := c.header(ctx)
-	if err != nil {
-		return d, err
-	}
-	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/coordinations/"+url.PathEscape(parent)+"/checkout", nil)
-	if err != nil {
-		return d, err
-	}
-	req.Header = h
-	resp, err := c.HC.Do(req)
-	if err != nil {
-		return d, fmt.Errorf("coordination checkout: %w", err)
-	}
-	defer func() { _ = resp.Body.Close() }()
-	switch resp.StatusCode {
-	case http.StatusOK:
-	case http.StatusNotFound:
-		return d, errors.New("coordination checkout: no such coordination parent, or you cannot read every child")
-	case http.StatusConflict:
-		return d, errors.New("coordination checkout: not every child is at one commit yet (checkout_not_ready)")
-	default:
-		return d, c.refused("coordination checkout", resp)
-	}
-	body, err := httpx.ReadBody(resp.Body, maxRoomsBody)
-	if err != nil {
-		return d, fmt.Errorf("coordination checkout: %w", err)
-	}
-	if err := json.Unmarshal(body, &d); err != nil {
-		return d, fmt.Errorf("coordination checkout: %w", err)
-	}
-	if d.APIVersion != coordinationview.CheckoutAPIVersion || d.Kind != coordinationview.CheckoutKind {
-		return coordinationview.CheckoutDocument{}, fmt.Errorf("coordination checkout: unknown document %q", OneLine(d.APIVersion))
-	}
-	return d, nil
-}
-
-// CoordinationDraft is PUT /api/coordinations/{parent}/draft (v4 MR4): a plan version stored on its
-// parent as the developer, never a confirmation. The broker forwards it to the factory with the
-// developer's own token.
-func (c Client) CoordinationDraft(ctx context.Context, parent string, in coordination.CoordinationConfirmation) (coordination.CoordinationConfirmation, error) {
-	var out coordination.CoordinationConfirmation
-	h, err := c.header(ctx)
-	if err != nil {
-		return out, err
-	}
-	body, err := json.Marshal(struct {
-		Plan     v1alpha1.CoordinationPlan           `json:"plan"`
-		PlanHash string                              `json:"planHash"`
-		Planning coordination.PlanningReconciliation `json:"planning"`
-	}{in.Plan, in.PlanHash, in.Planning})
-	if err != nil {
-		return out, err
-	}
-	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.URL+"/api/coordinations/"+url.PathEscape(parent)+"/draft", bytes.NewReader(body))
-	if err != nil {
-		return out, err
-	}
-	req.Header = h
-	req.Header.Set("Content-Type", "application/json")
-	resp, err := c.HC.Do(req)
-	if err != nil {
-		return out, fmt.Errorf("coordination draft: %w", err)
-	}
-	defer func() { _ = resp.Body.Close() }()
-	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
-	if err != nil {
-		return out, fmt.Errorf("coordination draft: %w", err)
-	}
-	if resp.StatusCode != http.StatusOK {
-		var r struct {
-			Error string `json:"error"`
-		}
-		_ = json.Unmarshal(raw, &r)
-		code := "refused"
-		if coordCodeRE.MatchString(r.Error) {
-			code = r.Error
-		}
-		return out, fmt.Errorf("coordination draft: %s (%d)", code, resp.StatusCode)
-	}
-	return out, json.Unmarshal(raw, &out)
-}
-
-// coordCodeRE is a coordination/routine refusal's bounded code; anything else is "refused".
-var coordCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
+// refusalCodeRE is a refusal's bounded code; anything else is "refused".
+var refusalCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
 
--- a/internal/maku/localtools.go
+++ b/internal/maku/localtools.go
@@ -18,6 +18,4 @@ import (
 const (
-	toolRoomCheckout         = mcpwire.RoomCheckout
-	toolRoomResume           = mcpwire.RoomResume
-	toolCoordinationCheckout = mcpwire.CoordinationCheckout
-	toolCoordinationOpen     = mcpwire.CoordinationOpen
+	toolRoomCheckout = mcpwire.RoomCheckout
+	toolRoomResume   = mcpwire.RoomResume
 )
@@ -43,8 +41,2 @@ func buildHandlers() map[string]localTool {
 		toolRoomResume:   func(ctx context.Context, r *Relay, c localCall) any { return r.roomResume(ctx, c) },
-		toolCoordinationCheckout: func(ctx context.Context, r *Relay, c localCall) any {
-			return r.coordinationCheckout(ctx, c)
-		},
-		toolCoordinationOpen: func(ctx context.Context, r *Relay, c localCall) any {
-			return r.coordinationOpen(ctx, c)
-		},
 	}
@@ -56,4 +48,2 @@ var localEntries = []any{
 	roomResumeEntry,
-	coordinationCheckoutEntry,
-	coordinationOpenEntry,
 }
--- a/internal/maku/mcp.go
+++ b/internal/maku/mcp.go
@@ -37,4 +37,4 @@ const (
 // itself. It forwards every message to the broker's /mcp with the developer's token, as it is, and
-// adds only the tools that work on the developer's disk (room_checkout, coordination_checkout) and
-// coordination_open. It sends the client no request of its own that waits for a reply.
+// adds only the tools that work on the developer's disk (room_checkout, room_resume). It sends the
+// client no request of its own that waits for a reply.
 type Relay struct {
--- a/internal/mcpwire/mcpwire.go
+++ b/internal/mcpwire/mcpwire.go
@@ -45,8 +45,2 @@ const (
 	RoomResume = "room_resume"
-	// CoordinationCheckout is maku mcp's parent checkout (v4 MR14): every child of a family at its
-	// exact commit. Local, like RoomCheckout; it confirms, files, merges and recovers nothing.
-	CoordinationCheckout = "coordination_checkout"
-	// CoordinationOpen is maku mcp's draft opener (v4): a coordination_plan result stored as its
-	// parent's draft, as the developer. It confirms nothing.
-	CoordinationOpen = "coordination_open"
 	// IntentClassify is the Slack App's read-only classification of a thread reply (natural-language
````

- [ ] **Step 7: Take it out of the tests**

````diff
--- a/hack/e2e/routines_drill_test.go
+++ b/hack/e2e/routines_drill_test.go
@@ -1730,3 +1730,3 @@ func (d *drillThreads) Put(_ context.Context, room string, t slack.Thread) error
 	old := d.m[room]
-	t.EndTS, t.DoneMentioned, t.Coordination = old.EndTS, old.DoneMentioned, old.Coordination
+	t.EndTS, t.DoneMentioned = old.EndTS, old.DoneMentioned
 	d.m[room] = t
--- a/internal/app/maku_mcp_test.go
+++ b/internal/app/maku_mcp_test.go
@@ -70,5 +70,2 @@ func TestMakuMCPAdvancedListsRareTools(t *testing.T) {
 		}
-		if tc.want && (!strings.Contains(line, `"coordination_checkout"`) || !strings.Contains(line, `"coordination_open"`)) {
-			t.Fatalf("%v: missing local tools: %s", tc.args, line)
-		}
 	}
--- a/internal/app/maku_test.go
+++ b/internal/app/maku_test.go
@@ -1431,28 +1431,2 @@ func TestMakuHelpNamesTheNewCommands(t *testing.T) {
 
-// maku coordination checkout reads the parent's document from the broker before any git call, and
-// refuses a malformed --workspace, a missing parent and a document it does not know.
-func TestMakuCoordinationCheckout(t *testing.T) {
-	b := newMakuBroker(t)
-	r, _ := configured(t, b)
-	r.Cwd = t.TempDir()
-	for name, c := range map[string]struct {
-		args []string
-		want string
-	}{
-		"no subcommand":         {[]string{"coordination"}, "coordination checkout <parent>"},
-		"an unknown subcommand": {[]string{"coordination", "merge", "p"}, "coordination checkout <parent>"},
-		"no parent":             {[]string{"coordination", "checkout"}, "one parent"},
-		"a malformed workspace": {[]string{"coordination", "checkout", "p", "--workspace", "acme"}, "owner/name=path"},
-		"a twice-named clone":   {[]string{"coordination", "checkout", "p", "--workspace", "a/b=x", "--workspace", "a/b=y"}, "given twice"},
-		"not a parent":          {[]string{"coordination", "checkout", "gone"}, "no such coordination parent"},
-		"an unknown document":   {[]string{"coordination", "checkout", "p1"}, "unknown document"},
-	} {
-		t.Run(name, func(t *testing.T) {
-			if err := r.Run(t.Context(), c.args); err == nil || !strings.Contains(err.Error(), c.want) {
-				t.Fatalf("got %v, want %q", err, c.want)
-			}
-		})
-	}
-}
-
 func TestTerminalStartPrintsTheCardAndAsks(t *testing.T) {
--- a/internal/chat/slack/answers_test.go
+++ b/internal/chat/slack/answers_test.go
@@ -62,13 +62,12 @@ func taskFromSummary(sum summary.Summary, changes roomview.ChangeSet) TaskResult
 	return TaskResult{
-		Room:         sum.Room,
-		URL:          sum.URL,
-		Runs:         sum.Runs,
-		NeedsYou:     sum.NeedsYou,
-		Queued:       sum.Queued.Items,
-		Question:     q,
-		Items:        changes.Items,
-		More:         changes.More,
-		Cursor:       changes.Cursor,
-		Status:       st,
-		Coordination: sum.Coordination,
+		Room:     sum.Room,
+		URL:      sum.URL,
+		Runs:     sum.Runs,
+		NeedsYou: sum.NeedsYou,
+		Queued:   sum.Queued.Items,
+		Question: q,
+		Items:    changes.Items,
+		More:     changes.More,
+		Cursor:   changes.Cursor,
+		Status:   st,
 	}
--- a/internal/chat/slack/app_test.go
+++ b/internal/chat/slack/app_test.go
@@ -318,9 +318,4 @@ type stubBroker struct {
 	handoffGate   func()
-	// coordPlans is every coordination_plan, coordDrafts every coordination_draft (parent id and
-	// on_behalf_of), coordResult the planner's answer, coordErr its failure; summary is room_summary's.
-	coordPlans  []CoordinationPlanRequest
-	coordDrafts []string
-	coordResult func(CoordinationPlanRequest) CoordinationPlanResult
-	coordErr    error
-	summary     *summary.Summary
+	// summary is room_summary's.
+	summary *summary.Summary
 	// intents is every intent_classify the App asked for, oldest first; intentResult is the answer and
@@ -827,4 +822,4 @@ func (b *stubBroker) all() []any {
 // fakeThreads is the broker's thread store as the App sees it: Put writes the binding only (a row read
-// back keeps its end line, done mention and coordination marker), Patch the per-room state; put, the
-// test's own seed, writes a whole row.
+// back keeps its end line and done mention), Patch the per-room state; put, the test's own seed, writes
+// a whole row.
 type fakeThreads struct {
@@ -852,3 +847,3 @@ func (f *fakeThreads) Put(_ context.Context, room string, t Thread) error {
 	old := f.m[room]
-	t.EndTS, t.DoneMentioned, t.Coordination, t.IsDM = old.EndTS, old.DoneMentioned, old.Coordination, old.IsDM
+	t.EndTS, t.DoneMentioned, t.IsDM = old.EndTS, old.DoneMentioned, old.IsDM
 	f.m[room] = t
@@ -882,5 +877,2 @@ func (f *fakeThreads) Patch(_ context.Context, room string, p chat.ThreadPatch)
 	}
-	if p.Coordination != nil {
-		t.Coordination = *p.Coordination == coordinationParent
-	}
 	if p.RootMessageID != nil {
@@ -930,9 +922,2 @@ func (m *fakeMetrics) ProposalUpdate(_ context.Context, action string) {
 
-// CoordinationBindAbandoned is maku_slack_coordination_bind_abandoned_total.
-func (m *fakeMetrics) CoordinationBindAbandoned(context.Context) {
-	m.mu.Lock()
-	m.n["coordination/bind_abandoned"]++
-	m.mu.Unlock()
-}
-
 // ThreadAnswer is maku_slack_thread_answers_total{question}.
--- a/internal/chat/slack/threads_test.go
+++ b/internal/chat/slack/threads_test.go
@@ -23,3 +23,3 @@ func (m *memStore) Put(_ context.Context, t chat.Thread) error {
 	old := m.rows[t.Room]
-	t.EndMessage, t.DoneMentioned, t.Coordination = old.EndMessage, old.DoneMentioned, old.Coordination
+	t.EndMessage, t.DoneMentioned = old.EndMessage, old.DoneMentioned
 	m.rows[t.Room] = t
@@ -47,5 +47,2 @@ func (m *memStore) Patch(_ context.Context, room string, p chat.ThreadPatch) (bo
 	}
-	if p.Coordination != nil {
-		t.Coordination = *p.Coordination
-	}
 	m.rows[room] = t
@@ -55,4 +52,3 @@ func (m *memStore) Patch(_ context.Context, room string, p chat.ThreadPatch) (bo
 // The adapter's thread map is the broker's store: Put sends the binding alone, whatever state the
-// caller's row carries; the end line, the done mention and the coordination marker go by Patch; a row
-// read back maps the wire's "parent" token to a coordination thread.
+// caller's row carries; the end line and the done mention go by Patch.
 func TestBrokerThreads(t *testing.T) {
@@ -63,3 +59,3 @@ func TestBrokerThreads(t *testing.T) {
 	full := Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/a", Author: "U01REQ", Filer: "U02DEF",
-		EndTS: "1729.0009", DoneMentioned: true, Coordination: true}
+		EndTS: "1729.0009", DoneMentioned: true}
 	if err := th.Put(ctx, "aaaaaaaa", full); err != nil {
@@ -71,3 +67,3 @@ func TestBrokerThreads(t *testing.T) {
 	}
-	if got, ok, _ := th.Get(ctx, "aaaaaaaa"); !ok || got.EndTS != "" || got.DoneMentioned || got.Coordination {
+	if got, ok, _ := th.Get(ctx, "aaaaaaaa"); !ok || got.EndTS != "" || got.DoneMentioned {
 		t.Fatalf("a Put set state: %+v %v", got, ok)
@@ -75,4 +71,4 @@ func TestBrokerThreads(t *testing.T) {
 
-	end, done, marker := "1729.0009", true, coordinationParent
-	if err := th.Patch(ctx, "aaaaaaaa", chat.ThreadPatch{EndMessage: &end, DoneMentioned: &done, Coordination: &marker}); err != nil {
+	end, done := "1729.0009", true
+	if err := th.Patch(ctx, "aaaaaaaa", chat.ThreadPatch{EndMessage: &end, DoneMentioned: &done}); err != nil {
 		t.Fatal(err)
@@ -93,6 +89,2 @@ func TestBrokerThreads(t *testing.T) {
 	}
-	st.rows["cccccccc"] = chat.Thread{Channel: "C03", Thread: "1.0", Room: "cccccccc", Coordination: "child"}
-	if got, _, _ := th.Get(ctx, "cccccccc"); got.Coordination {
-		t.Fatal("a child's row is not a coordination parent's thread")
-	}
 }
--- a/internal/chat/threads_test.go
+++ b/internal/chat/threads_test.go
@@ -51,3 +51,3 @@ func TestBrokerThreadStore_UpsertLookupPatch(t *testing.T) {
 		`"filer":"U02DEF","feedChannel":"C0FEED","feedMessage":"1729.0002","taskID":"t-26zfnuxm","rootMessageId":"1729.0001",` +
-		`"projectId":"pppppppp","endMessage":"1729.0009","doneMentioned":true,"coordination":"p-1","isDM":true,"expiresAt":"2026-12-29T12:00:00Z"}`
+		`"projectId":"pppppppp","endMessage":"1729.0009","doneMentioned":true,"isDM":true,"expiresAt":"2026-12-29T12:00:00Z"}`
 	upkeep := `{"channel":"D0123ABC","thread":"1729.0001","room":"bbbbbbbb","repository":"Smana/x"}`
@@ -103,3 +103,3 @@ func TestBrokerThreadStore_UpsertLookupPatch(t *testing.T) {
 		FeedChannel: "C0FEED", FeedMessage: "1729.0002", TaskID: "t-26zfnuxm", RootMessageID: "1729.0001", ProjectID: "pppppppp",
-		EndMessage: "1729.0009", DoneMentioned: true, Coordination: "p-1", IsDM: true, ExpiresAt: expires}
+		EndMessage: "1729.0009", DoneMentioned: true, IsDM: true, ExpiresAt: expires}
 	// R-B2: a thread hosts many rooms, an upkeep row with no author or filer among them.
--- a/internal/humanapi/mcprelay_test.go
+++ b/internal/humanapi/mcprelay_test.go
@@ -66,3 +66,3 @@ func TestMakuMCPAgainstTheBroker(t *testing.T) {
 	viaRelay := names(ask(2, "tools/list", map[string]any{}))
-	want := append(names(direct), "room_checkout", "room_resume", "coordination_checkout", "coordination_open")
+	want := append(names(direct), "room_checkout", "room_resume")
 	if !slices.Equal(viaRelay, want) {
--- a/internal/maku/mcp_test.go
+++ b/internal/maku/mcp_test.go
@@ -47,5 +47,3 @@ type mcpBroker struct {
 	roomsFn func(n int, args map[string]any) []map[string]any
-	// checkoutDoc, when set, answers GET /api/coordinations/{parent}/checkout.
-	checkoutDoc any
-	listed      int
+	listed  int
 	// calls records each tools/call but rooms_list: the tool and its arguments.
@@ -67,13 +65,2 @@ func newMCPBroker(t *testing.T) *mcpBroker {
 	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
-		if strings.HasPrefix(r.URL.Path, "/api/coordinations/") {
-			b.mu.Lock()
-			doc := b.checkoutDoc
-			b.mu.Unlock()
-			if doc == nil || r.Header.Get("Authorization") != "Bearer tok" {
-				http.NotFound(w, r)
-				return
-			}
-			_ = json.NewEncoder(w).Encode(doc)
-			return
-		}
 		var m message
--- a/internal/maku/schema_test.go
+++ b/internal/maku/schema_test.go
@@ -15,3 +15,3 @@ import (
 func TestEveryLocalToolSchemaNodeNamesItsType(t *testing.T) {
-	if len(localEntries) < 3 {
+	if len(localEntries) < 2 {
 		t.Fatalf("only %d local tools: the registry changed shape", len(localEntries))
--- a/internal/maku/thinrelay_test.go
+++ b/internal/maku/thinrelay_test.go
@@ -179,3 +179,3 @@ func TestRelayListsTheBrokersToolsThenItsOwn(t *testing.T) {
 		"by default":      {false, nil},
-		"with --advanced": {true, []string{"room_checkout", "room_resume", "coordination_checkout", "coordination_open"}},
+		"with --advanced": {true, []string{"room_checkout", "room_resume"}},
 	} {
--- a/internal/metrics/metrics_test.go
+++ b/internal/metrics/metrics_test.go
@@ -814,27 +814,2 @@ func TestKnowledgeCallsCounter(t *testing.T) {
 
-// v4: a coordination delivery is counted by what its channel was told, a closed outcome only.
-func TestSlackCoordinationProjectionCounter(t *testing.T) {
-	ctx := t.Context()
-	exp, err := NewExporter(BrokerBuildInfo, "test")
-	if err != nil {
-		t.Fatal(err)
-	}
-	defer func() { _ = exp.Shutdown(ctx) }()
-	p, err := NewSlackProposals(exp.Meter())
-	if err != nil {
-		t.Fatal(err)
-	}
-	p.CoordinationProjection(ctx, "coarse")
-	p.CoordinationProjection(ctx, "C03/acme-secret")
-	body := scrape(t, exp.Handler())
-	for _, want := range []string{`maku_slack_coordination_projection_total{outcome="coarse"} 1`, `maku_slack_coordination_projection_total{outcome="other"} 1`} {
-		if !strings.Contains(body, want+"\n") {
-			t.Errorf("missing %s", want)
-		}
-	}
-	if strings.Contains(body, "acme-secret") {
-		t.Fatal("an unbounded value reached a label")
-	}
-}
-
 // D8: universal repo channel feed operations are counted by closed feedMode and outcome under maku_.
--- a/internal/metrics/slack_socket_test.go
+++ b/internal/metrics/slack_socket_test.go
@@ -38,18 +38 @@ func TestSlackSocketState(t *testing.T) {
 }
-
-// A coordination parent the App could not bind is one count of
-// maku_slack_coordination_bind_abandoned_total, on the App's own meter.
-func TestSlackCoordinationBindAbandoned(t *testing.T) {
-	exp, err := NewExporter(SlackBuildInfo, "v0.35.0")
-	if err != nil {
-		t.Fatal(err)
-	}
-	p, err := NewSlackProposals(exp.Meter())
-	if err != nil {
-		t.Fatal(err)
-	}
-	p.CoordinationBindAbandoned(context.Background())
-	if got := series(scrape(t, exp.Handler())); got["maku_slack_coordination_bind_abandoned_total"] != "1" {
-		t.Fatalf("%v", got)
-	}
-}
````

- [ ] **Step 8: Run the tests and see them pass**

`hack/slackdeps.sh` checks that the Slack App still links no Kubernetes package.

```bash
go build ./...
go vet ./...
go test ./internal/chat/... ./internal/maku/... ./internal/mcpwire ./internal/metrics ./internal/app/slackapp -count=1
go test ./internal/app -run Maku -count=1
go test ./internal/humanapi -run TestMakuMCPAgainstTheBroker -count=1
bash hack/slackdeps.sh
! git grep -ic coordinat -- internal/chat internal/maku internal/app/slackapp 'internal/app/maku*.go'
```

Expected: PASS, and the last command prints nothing.

- [ ] **Step 9: Commit**

```bash
git add -A internal/chat internal/maku internal/mcpwire internal/metrics internal/app internal/humanapi hack/e2e
git commit -m "feat(maku)!: remove coordination from the Slack App and the maku command"
```

## Task 4: The broker and its chart

**Files:**
- Delete: `internal/coordinationview/`, `internal/coordinationwire/`, `internal/humanapi/{coordination,coordination_view,coordination_write}.go` with their tests, `internal/roomview/coordination.go`, `internal/runrequest/coordination.go` with their tests, `internal/summary/{coordination,coordination_needs}.go`
- Modify: `internal/humanapi/{brief,chathome,chatscope,chatthreads,intake,mcp,mcpread,needs,rooms,server,summary,tasktool}.go`, `internal/roomview/{brief,card,overview}.go`, `internal/summary/{flow,needs,state,summary}.go`, `internal/intake/model.go`, `internal/mcp/tools.go`, `internal/mcpwire/mcpwire.go`, `internal/metrics/metrics.go`, `internal/store/chatthreads.go`, `internal/config/config.go`, `internal/app/broker.go`, `charts/maku-core/{values.yaml,values.schema.json}`, `charts/maku-core/templates/{broker-config,broker-rbac}.yaml`
- Test: `charts/maku-core/tests/{render.sh,parity-values.yaml,loadconfig/main.go}`, `internal/humanapi/{approvalroutes,chathome,chattasks,chatthreads,intake,needs,rooms,schema}_test.go`, `internal/{app/broker,config/config,intake/model,mcp/tools,metrics/metrics,store/chat,summary/needs}_test.go`
- Generated: `internal/install/schema/maku-core.json`, `charts/agent-factory/tests/golden/{demo,production-cnref-like}.yaml`

**Interfaces:**
- Consumes: `refuseJSON`, `refuseJSONBody` (`internal/humanapi/server.go`) and `(Factory).call` (`internal/runrequest/call.go`) from Task 1, which the routes that stay call
- Produces:
  - `(*Server).requesterClassified(ctx context.Context, p authn.Principal, a intakeArgs) (intake.Requester, []string, bool, *intake.Refusal)` and `(*Server).intakeGuard(login string, allow map[string]bool) intake.Guard`: the argument `publicOnly` is gone
  - `(*Server).summaryFromFold(ctx context.Context, id string, room *v1alpha1.Room, fold summary.State, sub policy.Subject, p authn.Principal, standing summary.GitHubStanding, now time.Time) summary.Summary`
  - `config.Config` of the broker without `Coordination`. Until Task 7 the strict decoder refuses the block as an unknown field
  - the broker's Role without `tasks` and `configmaps` in the release namespace

- [ ] **Step 1: Write the failing test**

Only the coordination reader read tasks and ConfigMaps, so the broker's Role loses both.

````diff
--- a/charts/maku-core/tests/render.sh
+++ b/charts/maku-core/tests/render.sh
@@ -58,5 +58,4 @@ ykind Role 'select(.metadata.namespace=="agents" and .metadata.name=="room-broke
 ykind Role 'select(.metadata.namespace==null) | .rules[] | select(.resources[]=="rooms") | ((.verbs|sort|join(",")) == "create,get,list,update,watch")' 'Room verbs (create: new room and fork)'
-ykind Role 'select(.metadata.namespace==null and .metadata.name=="room-broker") | .rules[] | select(.resources[]=="tasks") | (.apiGroups[0] == "maku.ogenki.io" and (.resources|join(",")) == "tasks" and (.verbs|sort|join(",")) == "get,list")' 'coordination reads Tasks: get and list only (v4 MR13)'
+ynone 'select(.kind=="Role" and .metadata.namespace==null and .metadata.name=="room-broker") | .rules[] | select(.resources[]=="tasks" or .resources[]=="configmaps")' 'the broker reads no Task and no ConfigMap'
 ykind Role 'select(.metadata.namespace==null and .metadata.name=="room-broker") | .rules[] | select(.resources[]=="projects") | (.apiGroups[0] == "maku.ogenki.io" and (.resources|join(",")) == "projects" and (.verbs|sort|join(",")) == "get,list,watch")' 'the Projects view reads Project objects: get, list and watch, never a write'
-ykind Role 'select(.metadata.namespace==null and .metadata.name=="room-broker") | .rules[] | select(.resources[]=="configmaps") | ((.resources|join(",")) == "configmaps" and (.verbs|sort|join(",")) == "get,list")' 'coordination reads the day ledgers: get and list only'
 ykind CiliumNetworkPolicy 'select(.metadata.name=="room-broker") | .spec.egress[] | select(.toEntities[0]=="kube-apiserver") | (.toPorts[0].ports | map(.port) | join(",")) == "443,6443"' 'the apiserver on 443 and kind'
@@ -945,3 +944,3 @@ jkind CiliumNetworkPolicy 'select(.metadata.name == "room-broker") | [.spec.ingr
 # none appears; tests/parity-values.yaml is cloud-native-ref gcp-0's three blocks.
-ynone 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | (.webhooks // .suspend // .policyManagement // .coordination) // ""' 'no parity key set, yet one is in the config'
+ynone 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | (.webhooks // .suspend // .policyManagement) // ""' 'no parity key set, yet one is in the config'
 pv=("${imgs[@]}" "${prod[@]}" -f tests/parity-values.yaml)
@@ -957,4 +956,4 @@ cfg="$(yq 'select(.metadata.name=="room-broker-config") | .data."config.yaml"' -
   { echo "FAIL: a chart-only webhook key (existingSecret, key, networkPolicy) reached the config: $(yq -o=json -I0 '[.webhooks[] | keys | .[]] | unique' <<<"$cfg")" >&2; fail=1; }
-yq -o=json -I0 '[.suspend, .policyManagement, .coordination]' <<<"$cfg" | jq -e '. == [{"enabled":true,"after":"5m"},{"stage":"manage","operators":["Smana"]},{"mode":"off","maxChildren":2}]' >/dev/null ||
-  { echo "FAIL: suspend, policyManagement and coordination are not verbatim" >&2; fail=1; }
+yq -o=json -I0 '[.suspend, .policyManagement]' <<<"$cfg" | jq -e '. == [{"enabled":true,"after":"5m"},{"stage":"manage","operators":["Smana"]}]' >/dev/null ||
+  { echo "FAIL: suspend and policyManagement are not verbatim" >&2; fail=1; }
 # defaultMode 0440: yq's JSON spells the YAML octal as 440.
````

- [ ] **Step 2: Run it and see it fail**

```bash
bash charts/maku-core/tests/render.sh
```

Expected: FAIL. `FAIL: the broker reads no Task and no ConfigMap`

- [ ] **Step 3: See what names it**

```bash
! git grep -ic coordinat -- internal/humanapi internal/roomview internal/summary internal/config internal/metrics internal/intake internal/mcp internal/mcpwire internal/runrequest internal/coordinationview internal/coordinationwire internal/app/broker.go internal/app/broker_test.go internal/install charts/maku-core/values.yaml charts/maku-core/values.schema.json charts/maku-core/templates/broker-config.yaml charts/maku-core/tests/loadconfig charts/maku-core/tests/parity-values.yaml ':!internal/humanapi/ui/dist'
```

Expected: FAIL. It prints 68 files.

- [ ] **Step 4: Delete the files that go whole**

```bash
git rm -qr internal/coordinationview internal/coordinationwire
git rm -q internal/humanapi/{coordination,coordination_test,coordination_view,coordination_view_test,coordination_write,coordination_write_test}.go
git rm -q internal/roomview/{coordination,coordination_test}.go internal/runrequest/{coordination,coordination_test}.go
git rm -q internal/summary/{coordination,coordination_needs}.go
```

- [ ] **Step 5: Take it out of the routes and the tools**

`/api/coordinations/*`, `coordination_plan` and `coordination_draft` go. So does the argument `publicOnly` of an ordinary plan: only a coordination set it.

````diff
--- a/internal/humanapi/chatscope.go
+++ b/internal/humanapi/chatscope.go
@@ -32,3 +32,3 @@ func inChatScope(cfg ProviderConfig, provider, workspace string) bool {
 // chatScopeArgs are the arguments of an /mcp tool that name a chat user's provider or workspace:
-// on_behalf_of (run_create, handoff, coordination_draft), provider and workspace (chat_link_code,
+// on_behalf_of (run_create, handoff), provider and workspace (chat_link_code,
 // chat_unlink), and team, Slack's workspace (slack_link_code, slack_unlink, intent_classify).
--- a/internal/humanapi/intake.go
+++ b/internal/humanapi/intake.go
@@ -378,3 +378,3 @@ func (s *Server) intakePlanTool(ctx context.Context, p authn.Principal, args jso
 
-	req, candidates, hasPrivate, ref := s.requesterClassified(ctx, p, a, false)
+	req, candidates, hasPrivate, ref := s.requesterClassified(ctx, p, a)
 	run.requester = req
@@ -636,3 +636,3 @@ func draftRefusal(err error) error {
 func (s *Server) requester(ctx context.Context, p authn.Principal, a intakeArgs) (intake.Requester, []string, *intake.Refusal) {
-	req, candidates, _, ref := s.requesterClassified(ctx, p, a, false)
+	req, candidates, _, ref := s.requesterClassified(ctx, p, a)
 	return req, candidates, ref
@@ -641,5 +641,4 @@ func (s *Server) requester(ctx context.Context, p authn.Principal, a intakeArgs)
 // requesterClassified resolves the effective requester and candidate repositories, and reports
-// whether any candidate is non-public (hasPrivate). When publicOnly is true (multi-repository
-// coordination), private repositories are refused even when InternalModel is configured.
-func (s *Server) requesterClassified(ctx context.Context, p authn.Principal, a intakeArgs, publicOnly bool) (intake.Requester, []string, bool, *intake.Refusal) {
+// whether any candidate is non-public (hasPrivate).
+func (s *Server) requesterClassified(ctx context.Context, p authn.Principal, a intakeArgs) (intake.Requester, []string, bool, *intake.Refusal) {
 	var req intake.Requester
@@ -686,3 +685,3 @@ func (s *Server) requesterClassified(ctx context.Context, p authn.Principal, a i
 
-	candidates, hasPrivate, ref := s.intakeGuard(login, allowMap(served), publicOnly).CandidatesClassified(ctx, a.asked())
+	candidates, hasPrivate, ref := s.intakeGuard(login, allowMap(served)).CandidatesClassified(ctx, a.asked())
 	if ref != nil {
@@ -915,3 +914,3 @@ func (s *Server) planOutcomes(ctx context.Context, p authn.Principal, onBehalfOf
 // on the assumption.
-func (s *Server) intakeGuard(login string, allow map[string]bool, publicOnly bool) intake.Guard {
+func (s *Server) intakeGuard(login string, allow map[string]bool) intake.Guard {
 	var pub intake.Publicity
@@ -920,3 +919,3 @@ func (s *Server) intakeGuard(login string, allow map[string]bool, publicOnly boo
 		pub = s.Intake.Public
-		allowPrivate = !publicOnly && s.Intake.InternalModel != nil
+		allowPrivate = s.Intake.InternalModel != nil
 	}
@@ -1045,3 +1044,3 @@ func (s *Server) withWritable(ctx context.Context, p authn.Principal, req intake
 	}
-	served, err := s.intakeGuard(req.Login, allowMap(repos), false).Candidates(ctx, nil)
+	served, err := s.intakeGuard(req.Login, allowMap(repos)).Candidates(ctx, nil)
 	if err != nil || len(served) == 0 {
--- a/internal/humanapi/mcp.go
+++ b/internal/humanapi/mcp.go
@@ -214,5 +214,2 @@ func (s *Server) mcpTools(p authn.Principal) []mcpTool {
 	}
-	if s.Intake != nil && s.Coordination.on() {
-		all = append(all, s.coordinationTool())
-	}
 	if !p.Sponsored {
@@ -240,7 +237,2 @@ func (s *Server) mcpTools(p authn.Principal) []mcpTool {
 	}
-	// coordination_draft: the sponsored side of a parent's draft, only beside coordination_plan and
-	// the factory's routes (v4); a human drafts through PUT /api/coordinations/{task}/draft.
-	if s.Intake != nil && s.Coordination.on() && s.CoordinationWrites != nil {
-		out = append(out, s.coordinationDraftTool())
-	}
 	return out
@@ -249,3 +241,3 @@ func (s *Server) mcpTools(p authn.Principal) []mcpTool {
 // sponsoredTools are a sponsored principal's tools besides run_create (R13, which mcpTools lists first), in tools/list order.
-var sponsoredTools = []string{mcpwire.Handoff, mcpwire.Task, mcpwire.Inbox, "room_tail", mcpwire.CoordinationPlan}
+var sponsoredTools = []string{mcpwire.Handoff, mcpwire.Task, mcpwire.Inbox, "room_tail"}
 
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -174,5 +174,2 @@ type Server struct {
 	Access     *repoaccess.Checker
-	// CoordinationViews reads coordination parents' views (v4 MR13); nil while coordination is
-	// off, which serves no coordination route and attaches no family to a summary.
-	CoordinationViews CoordinationViews
 	// Projects reads the factory's Project objects (human.projects.enabled). Nil while the
@@ -197,9 +194,5 @@ type Server struct {
 	// SponsoredRepositories is each sponsored principal's repository upper bound, keyed by its
-	// principal id system:<name> (human.mcp.sponsored[].repositories): the only reach it has into
-	// a family's children.
+	// principal id system:<name> (human.mcp.sponsored[].repositories).
 	SponsoredRepositories map[string]map[string]bool
-	// CoordinationWrites forwards a parent's draft and confirmations to the factory with the
-	// caller's own token; nil serves neither route. Only beside CoordinationViews.
-	CoordinationWrites CoordinationGateway
-	Logger             *slog.Logger
+	Logger                *slog.Logger
 	// Dashboards are the room page's link templates (human.dashboards), served on GET
@@ -273,5 +266,2 @@ type Server struct {
 	Intents *IntentClassifier
-	// Coordination is coordination_plan (v4 MR4): listed beside the planner while its mode is not
-	// off. Nil, or off, lists nothing.
-	Coordination *CoordinationPlanner
 	// Catalogue reads what a repository offers at intake from the factory (classes_list and the
@@ -473,11 +463,2 @@ func (s *Server) Routes() http.Handler {
 	}
-	if s.CoordinationViews != nil { // coordination off registers no route (MR16)
-		mux.HandleFunc("GET /api/coordinations/{task}", s.coordinationRoute)
-		mux.HandleFunc("GET /api/coordinations/{task}/checkout", s.coordinationCheckoutRoute)
-		if s.CoordinationWrites != nil { // the factory's coordination routes, forwarded (v4 MR4, MR5)
-			mux.HandleFunc("PUT /api/coordinations/{task}/draft", s.coordinationDraftRoute)
-			mux.HandleFunc("POST /api/coordinations/{task}/confirmations", s.noMCPApproval(s.coordinationConfirmRoute))
-			mux.HandleFunc("POST /api/coordinations/{task}/recovery", s.coordinationRecoverRoute)
-		}
-	}
 	mux.HandleFunc("GET /api/rooms/{id}/events", s.roomEvents)
--- a/internal/intake/model.go
+++ b/internal/intake/model.go
@@ -157,5 +157,3 @@ type DraftSuggestion struct {
 // Usage is what the call cost, from the reply's own `usage`: the broker attributes a spend it can
-// see, and a reply without usage is refused. The planning attempt's reconciliation identifiers and
-// amounts ride along when the governed route supplies them (v4 MR4); today's gateway supplies none,
-// and a broker-side call has no AgentRun id to invent in their place.
+// see, and a reply without usage is refused.
 type Usage struct {
@@ -165,7 +163,2 @@ type Usage struct {
 	CompletionTokens int
-	AttemptID        string
-	ReservationID    string
-	SettlementID     string
-	ReservedMicroUSD int64
-	SettledMicroUSD  int64
 }
@@ -175,3 +168,3 @@ type Usage struct {
 // and the system prompt naming the output's one JSON shape. DraftRequest is this with plan/v1's
-// prompt; the coordination planner is this with its own.
+// prompt.
 type GovernedRequest struct {
@@ -181,4 +174,4 @@ type GovernedRequest struct {
 	Classes      []string
-	candidate    *Plan                       // plan revisions only; coordination's typed outputs have no candidate
-	offers       map[string]map[string]Class // the plan's catalogue classes; coordination's have none
+	candidate    *Plan                       // plan revisions only
+	offers       map[string]map[string]Class // the plan's catalogue classes
 	outcomes     []string                    // the factory's offered outcomes (phase F)
--- a/internal/mcpwire/mcpwire.go
+++ b/internal/mcpwire/mcpwire.go
@@ -48,7 +48,2 @@ const (
 	IntentClassify = "intent_classify"
-	// CoordinationPlan is the multi-repository planner on the same route (v4 MR4): side-effect free.
-	CoordinationPlan = "coordination_plan"
-	// CoordinationDraft stores a coordination_plan result as its parent's draft, for a sponsored
-	// principal's user (v4): a draft only, never a confirmation.
-	CoordinationDraft = "coordination_draft"
 )
````

`room_integration` goes with them: only an integration run called it.

````diff
--- a/internal/mcp/tools.go
+++ b/internal/mcp/tools.go
@@ -191,15 +191,2 @@ func RoomTools(log Log, red Redactor, now func() time.Time) []Tool {
 			}},
-		// v4 MR10: no text, only the bounded result. The factory accepts it only from the run it
-		// started, under the manifest hash it holds, so a forged or stray post decides nothing.
-		{Name: "room_integration", Roles: []string{"triager"}, Action: policy.Chat, HarnessOnly: true,
-			Description: "The harness records a coordination integration run's one outcome: passed or failed, a snake_case reason and the manifest's SHA-256. Only the harness's own client lists or may call it; it is never on the model's list.",
-			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["state","reason","manifestHash"],"properties":{"state":{"type":"string","enum":["passed","failed"]},"reason":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,63}$"},"manifestHash":{"type":"string","pattern":"^[0-9a-f]{64}$"}}}`),
-			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
-				var a envelope.IntegrationResult
-				if mcpwire.DecodeArgs(args, &a) != nil || a.Reason == "" || a.Validate() != nil {
-					return nil, argError("state is passed or failed; reason 1 to 64 bytes of snake_case; manifestHash the manifest's 64-hex SHA-256")
-				}
-				return appendAs(ctx, c, envelope.Message, envelope.MessagePayload{Kind: envelope.KindIntegrationResult,
-					Integration: &a, Delivery: envelope.DeliveryNone})
-			}},
 		{Name: "room_timings", Roles: allRoles, Action: policy.Chat, HarnessOnly: true,
````

- [ ] **Step 6: Take it out of what the broker says of a room**

A room, a brief and a list of needs no longer read a family.

````diff
--- a/internal/humanapi/brief.go
+++ b/internal/humanapi/brief.go
@@ -15,3 +15,2 @@ import (
 	"github.com/Smana/maku/internal/authn"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
@@ -151,15 +150,2 @@ func (s *Server) briefOf(ctx context.Context, id string, p authn.Principal, sinc
 	}
-	coord := s.coordinationOnce(ctx, id, p) // one read serves the plan line and the blocker
-	if v, ok := coord(); ok {
-		hash := v.PlanHash
-		if len(hash) > 7 {
-			hash = hash[:7]
-		}
-		in.Plan = roomview.PlanVersion{Source: "coordination", Rev: int(v.Plan.Version), Hash: hash, CeilingMicroUSD: v.Budget.TotalMicroUSD}
-		if w, err := coordinationview.Wire(v); err == nil {
-			in.Coordination = &w
-		} else {
-			s.log().WarnContext(ctx, "coordination family not rendered in the brief", "room", id, "err", err)
-		}
-	}
 	web := sub
@@ -167,3 +153,3 @@ func (s *Server) briefOf(ctx context.Context, id string, p authn.Principal, sinc
 	live, _ := s.liveApprovals(ctx, room, web)
-	if items, _ := s.needsFor(ctx, room, p, sub, false, needsRead{facts: s.taskFacts(ctx, room), live: live, coord: coord}); len(items) > 0 {
+	if items, _ := s.needsFor(ctx, room, p, sub, false, needsRead{facts: s.taskFacts(ctx, room), live: live}); len(items) > 0 {
 		in.Blocker = &items[0]
--- a/internal/humanapi/chathome.go
+++ b/internal/humanapi/chathome.go
@@ -121,5 +121,2 @@ func (s *Server) chatHome(w http.ResponseWriter, r *http.Request) {
 	for _, n := range items {
-		if !chatHomeShows(cfg, n) {
-			continue
-		}
 		if len(out.Needs) == chatHomeMaxNeeds {
@@ -184,9 +181,2 @@ func (s *Server) chatHome(w http.ResponseWriter, r *http.Request) {
 
-// chatHomeShows is whether the Home lists n for cfg's provider. A coordination child's authorization
-// names the child's repository, which may be private while its parent is public: under Lock 3 it is
-// left out, as a restricted room's need is.
-func chatHomeShows(cfg ProviderConfig, n summary.Need) bool {
-	return cfg.AllowPrivateRepos || n.Source.Reason != summary.ReasonCoordinationChild
-}
-
 // chatThreadOfRoom is room's thread binding for cfg's provider and workspace, read once per room
--- a/internal/humanapi/mcpread.go
+++ b/internal/humanapi/mcpread.go
@@ -83,3 +83,3 @@ func viewRow(r roomRow) roomview.Row {
 		Title: r.Title, Author: r.Author, Following: r.Following, Task: r.Task, PR: r.PR, Reason: r.Reason, LastSeq: r.LastSeq, LastEventAt: r.LastEventAt,
-		NeedsMe: r.NeedsMe, NeedsYou: r.NeedsYou, Need: r.Need, Step: r.Step, Coordination: r.Coordination}
+		NeedsMe: r.NeedsMe, NeedsYou: r.NeedsYou, Need: r.Need, Step: r.Step}
 }
--- a/internal/humanapi/needs.go
+++ b/internal/humanapi/needs.go
@@ -358,5 +358,5 @@ func (s *Server) roomTeammate(room *v1alpha1.Room, facts *envelope.TaskFacts, li
 // canUnblockTeammate reports whether caller has standing to act on teammate need n. Most kinds are
-// already standing-gated by summary.Items (four-eyes approvals by Decidable; coordination child
-// authorizations by child-repo write standing); split_proposed additionally requires parent-repo
-// write, close, or decide standing so read-only watchers are not asked to accept a split.
+// already standing-gated by summary.Items (four-eyes approvals by Decidable); split_proposed
+// additionally requires parent-repo write, close, or decide standing so read-only watchers are not
+// asked to accept a split.
 func canUnblockTeammate(n summary.Need, sub, web policy.Subject, st summary.GitHubStanding) bool {
--- a/internal/humanapi/rooms.go
+++ b/internal/humanapi/rooms.go
@@ -27,3 +27,2 @@ import (
 	"github.com/Smana/maku/internal/config"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
@@ -267,5 +266,2 @@ type roomRow struct {
 	You    wire.You   `json:"you"`
-	// Coordination is a coordination parent's family as this caller may read it (v4): each visible
-	// child's state, the restricted count and the one recovery. Absent for any other room.
-	Coordination *summary.CoordinationOverview `json:"coordination,omitempty"`
 	// Project is the maku project the room's issue belongs to, as this caller may see it
@@ -398,9 +394,2 @@ func (s *Server) needsFor(ctx context.Context, room *v1alpha1.Room, p authn.Prin
 	}
-	if r.coord == nil {
-		if mayBeCoordinationParent(room) {
-			r.coord = s.coordinationOnce(ctx, room.Name, p)
-		} else {
-			r.coord = noCoordination
-		}
-	}
 	var standing summary.GitHubStanding
@@ -426,5 +415,2 @@ func (s *Server) needsFor(ctx context.Context, room *v1alpha1.Room, p authn.Prin
 			RoomScoped: roomScoped}}
-	if !in.Sealed {
-		in.Coordination, in.CoordinationStanding = s.coordinationNeedsIn(ctx, r.coord, p)
-	}
 	items = summary.Items(in)
@@ -439,4 +425,3 @@ func (s *Server) needsFor(ctx context.Context, room *v1alpha1.Room, p authn.Prin
 // needsRead is the room data a caller of needsFor already holds: the room list reads a room's facts and its
-// approvals once, for the reason, the count, the first need and the status line alike. A nil coord is read
-// by needsFor.
+// approvals once, for the reason, the count, the first need and the status line alike.
 type needsRead struct {
@@ -445,3 +430,2 @@ type needsRead struct {
 	hasLive  bool
-	coord    coordFn
 	standing *summary.GitHubStanding
@@ -594,28 +578,2 @@ const roomRepoCheckLimit = 8
 
-func noCoordination() (coordinationview.View, bool) { return coordinationview.View{}, false }
-
-// mayBeCoordinationParent reports whether room could be a coordination parent Task's room, so
-// roomRows and needsFor skip the uncached CoordinationViews.View read for ordinary rooms. A
-// coordination parent is always public (MR16), never opens a pull request (MR2), and only holds
-// Coordinating or a coordination terminal phase (Done, Rejected, Stopped, Closed), or an unset
-// Task status before its first projection.
-func mayBeCoordinationParent(room *v1alpha1.Room) bool {
-	if room.Spec.DataClass != "" && room.Spec.DataClass != "public" {
-		return false
-	}
-	t := room.Status.Task
-	if t == nil {
-		return true
-	}
-	if t.PR > 0 {
-		return false
-	}
-	switch t.Phase {
-	case "", "Coordinating", "Done", "Rejected", "Stopped", "Closed":
-		return true
-	default:
-		return false
-	}
-}
-
 // roomRows is the room list p reads under f, and the X-Rooms-Access value that says why it may be
@@ -757,6 +715,2 @@ func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter)
 		// false: a login's door (needsFor's roomScoped), so a sponsored caller's row keeps no action need.
-		var coord coordFn = noCoordination
-		if mayBeCoordinationParent(room) {
-			coord = s.coordinationOnce(ctx, room.Name, p) // one read serves the family and the needs
-		}
 		st, seenSt := standings[repo]
@@ -767,3 +721,3 @@ func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter)
 		items, read := s.needsFor(ctx, room, p, sub, false, needsRead{
-			facts: facts, live: live, hasLive: true, coord: coord, standing: &st,
+			facts: facts, live: live, hasLive: true, standing: &st,
 			mentions: mentions.forRoom(ctx, room),
@@ -798,6 +752,2 @@ func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter)
 		}
-		if v, ok := coord(); ok {
-			o := coordinationview.OverviewOf(v)
-			row.Coordination = &o
-		}
 		in := s.statusIn(room, row, web, live, expired)
--- a/internal/humanapi/summary.go
+++ b/internal/humanapi/summary.go
@@ -11,3 +11,2 @@ import (
 	"github.com/Smana/maku/internal/authn"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
@@ -98,11 +97,2 @@ func (s *Server) summaryOf(ctx context.Context, id string, p authn.Principal, af
 	}
-	if v, ok := s.coordinationFor(ctx, id, p); ok {
-		coordinationview.Attach(&view, v)
-		if fold.Sealed == "" { // the parent's own items, by the one derivation and the one order (CD21)
-			in := summary.NeedsIn{Room: id, URL: s.PublicURL + "/r/" + id, FactsRead: true, Now: s.now(),
-				GitHub: s.standing(ctx, room, p), Caller: summary.Caller{WebUI: true},
-				Coordination: coordinationview.NeedsOf(v), CoordinationStanding: s.childStanding(ctx, v, p)}
-			view.NeedsYou = summary.Ordered(append(view.NeedsYou, summary.Items(in)...))
-		}
-	}
 	return view, nil
--- a/internal/humanapi/tasktool.go
+++ b/internal/humanapi/tasktool.go
@@ -19,3 +19,2 @@ import (
 	"github.com/Smana/maku/internal/authn"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
@@ -42,3 +41,3 @@ var (
 	taskInputSchema  = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],"properties":{"task":{"type":"string","minLength":1,"description":"the room's id, #<issue>, PR #<n>, a bare number or a fragment of its title"},"since":{"type":"string","pattern":"^(seq:[0-9]{1,18}|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\\.[0-9]+)?(Z|[+-][0-9]{2}:[0-9]{2}))$"}}}`)
-	taskOutputSchema = json.RawMessage(`{"type":"object","required":["apiVersion","room"],"anyOf":[{"type":"object","required":["text","cursor","status","canStart","untrusted"]},{"type":"object","required":["restricted","url"],"properties":{"restricted":{"type":"boolean","const":true}}}],"properties":{"apiVersion":{"type":"string"},"room":{"type":"string"},"author":{"type":"string"},"restricted":{"type":"boolean"},"url":{"type":"string"},"since":{"type":"string"},"text":{"type":"string"},"cursor":{"type":"string"},"status":{"type":"object","required":["phase"]},"runs":{"type":"array","items":{"type":"object","required":["id","role"]}},"needsYou":{"type":"array","items":{"type":"object"}},"teamComments":{"type":"array","items":{"type":"object","required":["seq","author","text"],"properties":{"seq":{"type":"integer"},"at":{"type":"string"},"author":{"type":"string"},"via":{"type":"string"},"text":{"type":"string"}}}},"coordination":{"type":"object"},"items":{"type":"array","items":{"type":"object","required":["seq","at","kind"]}},"more":{"type":"integer"},"question":{"type":"object","required":["text","recommended"],"properties":{"text":{"type":"string"},"recommended":{"type":"string"}}},"canStart":{"type":"boolean"},"canStartWhy":{"type":"string"},"untrusted":{"type":"boolean"}}}`)
+	taskOutputSchema = json.RawMessage(`{"type":"object","required":["apiVersion","room"],"anyOf":[{"type":"object","required":["text","cursor","status","canStart","untrusted"]},{"type":"object","required":["restricted","url"],"properties":{"restricted":{"type":"boolean","const":true}}}],"properties":{"apiVersion":{"type":"string"},"room":{"type":"string"},"author":{"type":"string"},"restricted":{"type":"boolean"},"url":{"type":"string"},"since":{"type":"string"},"text":{"type":"string"},"cursor":{"type":"string"},"status":{"type":"object","required":["phase"]},"runs":{"type":"array","items":{"type":"object","required":["id","role"]}},"needsYou":{"type":"array","items":{"type":"object"}},"teamComments":{"type":"array","items":{"type":"object","required":["seq","author","text"],"properties":{"seq":{"type":"integer"},"at":{"type":"string"},"author":{"type":"string"},"via":{"type":"string"},"text":{"type":"string"}}}},"items":{"type":"array","items":{"type":"object","required":["seq","at","kind"]}},"more":{"type":"integer"},"question":{"type":"object","required":["text","recommended"],"properties":{"text":{"type":"string"},"recommended":{"type":"string"}}},"canStart":{"type":"boolean"},"canStartWhy":{"type":"string"},"untrusted":{"type":"boolean"}}}`)
 	taskRoomPathRE   = regexp.MustCompile(`^/r/[a-z0-9]{1,32}(#[A-Za-z0-9_-]{1,64})?$`)
@@ -64,3 +63,2 @@ type taskEnvelope struct {
 	TeamComments []roomview.TeamComment `json:"teamComments,omitempty"`
-	Coordination json.RawMessage        `json:"coordination,omitempty"`
 	Question     *briefQuestion         `json:"question,omitempty"`
@@ -129,6 +127,5 @@ func (s *Server) readTask(ctx context.Context, id string, p authn.Principal, sin
 	now := s.now()
-	// Compute standing and coordination once per readTask call (PERF-M8).
+	// Compute standing once per readTask call (PERF-M8).
 	standing := s.standing(ctx, room, p)
-	coord := s.coordinationOnce(ctx, id, p)
-	sum := s.summaryFromFold(ctx, id, room, fold, sub, p, standing, coord, now)
+	sum := s.summaryFromFold(ctx, id, room, fold, sub, p, standing, now)
 
@@ -154,3 +151,3 @@ func (s *Server) readTask(ctx context.Context, id string, p authn.Principal, sin
 	live, _ := s.liveApprovals(ctx, room, web)
-	needs, _ := s.needsFor(ctx, room, p, sub, false, needsRead{facts: s.taskFacts(ctx, room), live: live, coord: coord, standing: &standing})
+	needs, _ := s.needsFor(ctx, room, p, sub, false, needsRead{facts: s.taskFacts(ctx, room), live: live, standing: &standing})
 	if len(needs) == 0 && len(sum.NeedsYou) > 0 {
@@ -210,3 +207,2 @@ func (s *Server) readTask(ctx context.Context, id string, p authn.Principal, sin
 		TeamComments: teamComments,
-		Coordination: sum.Coordination,
 		Question:     question,
@@ -296,3 +292,3 @@ func (s *Server) recentTeamComments(ctx context.Context, room *v1alpha1.Room, p
 
-func (s *Server) summaryFromFold(ctx context.Context, id string, room *v1alpha1.Room, fold summary.State, sub policy.Subject, p authn.Principal, standing summary.GitHubStanding, coord coordFn, now time.Time) summary.Summary {
+func (s *Server) summaryFromFold(ctx context.Context, id string, room *v1alpha1.Room, fold summary.State, sub policy.Subject, p authn.Principal, standing summary.GitHubStanding, now time.Time) summary.Summary {
 	view := summary.View(fold, id, s.PublicURL+"/r/"+id, sub, standing, 0, now)
@@ -328,13 +324,2 @@ func (s *Server) summaryFromFold(ctx context.Context, id string, room *v1alpha1.
 	}
-	if v, ok := coord(); ok {
-		coordinationview.Attach(&view, v)
-		if fold.Sealed == "" {
-			in := summary.NeedsIn{
-				Room: id, URL: s.PublicURL + "/r/" + id, FactsRead: true, Now: now,
-				GitHub: standing, Caller: summary.Caller{WebUI: true},
-				Coordination: coordinationview.NeedsOf(v), CoordinationStanding: s.childStanding(ctx, v, p),
-			}
-			view.NeedsYou = summary.Ordered(append(view.NeedsYou, summary.Items(in)...))
-		}
-	}
 	return view
````

````diff
--- a/internal/metrics/metrics.go
+++ b/internal/metrics/metrics.go
@@ -210,6 +210,2 @@ type Set struct {
 	needsList metric.Int64Counter
-	// coordViews and coordCheckouts are rooms_coordination_views_total{outcome} and
-	// rooms_coordination_checkout_manifests_total{outcome} (v4): a parent's filtered views and
-	// checkout documents, by a closed outcome.
-	coordViews, coordCheckouts metric.Int64Counter
 	// policyChanges is rooms_policy_changes_total{repository,class,change} (merge policy stage 6):
@@ -411,4 +407,2 @@ func New(meter metric.Meter) (*Set, error) {
 	check(err)
-	s.coordViews, err = meter.Int64Counter("rooms_coordination_views_total", metric.WithDescription("Coordination parent views served, by outcome."))
-	check(err)
 	s.knowledgeCalls, err = meter.Int64Counter("rooms_knowledge_calls_total",
@@ -461,5 +455,2 @@ func New(meter metric.Meter) (*Set, error) {
 	}
-	s.coordCheckouts, err = meter.Int64Counter("rooms_coordination_checkout_manifests_total",
-		metric.WithDescription("Coordination checkout documents asked for, by outcome."))
-	check(err)
 	// Ruling AP: counted by the broker from the events bridges append, since
@@ -607,8 +598,6 @@ func (s *Set) Needs(kinds map[string]int) {
 
-// The closed outcomes of the coordination counters; any other value is counted as other.
+// The closed label values of the chat proof counter; any other value is counted as other.
 var (
-	coordViewOutcomes     = map[string]bool{"ok": true, "restricted": true, "not_found": true, "unverified": true}
-	coordCheckoutOutcomes = map[string]bool{"served": true, "restricted": true, "not_ready": true, "unavailable": true}
-	chatProviders         = map[string]bool{"slack": true, "teams": true, "matrix": true}
-	chatTransports        = map[string]bool{"socket": true, "events": true}
+	chatProviders  = map[string]bool{"slack": true, "teams": true, "matrix": true}
+	chatTransports = map[string]bool{"socket": true, "events": true}
 	// chatProofResults is the spec's closed list (v5 Observability): every refusal of §3.3, the
@@ -722,8 +711,2 @@ func (s *Set) PolicyChange(ctx context.Context, repository, class, change string
 
-// CoordinationView counts one coordination view served: ok (every child readable), restricted (at
-// least one withheld), not_found or unverified.
-func (s *Set) CoordinationView(ctx context.Context, outcome string) {
-	s.coordViews.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(coordViewOutcomes, outcome))))
-}
-
 // ChatProof counts one chat request's verification, once: provider slack, teams or matrix;
@@ -792,8 +775,2 @@ func (s *Set) Mention(ctx context.Context, via, outcome string, count int64) {
 
-// CoordinationCheckout counts one checkout document asked for: served, restricted, not_ready or
-// unavailable.
-func (s *Set) CoordinationCheckout(ctx context.Context, outcome string) {
-	s.coordCheckouts.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(coordCheckoutOutcomes, outcome))))
-}
-
 // NeedsList counts one needs list served: surface is the door it came through (api, tool), principal
--- a/internal/roomview/brief.go
+++ b/internal/roomview/brief.go
@@ -11,3 +11,2 @@ import (
 
-	"github.com/Smana/maku/internal/coordinationwire"
 	"github.com/Smana/maku/internal/envelope"
@@ -50,6 +49,3 @@ type BriefIn struct {
 	Cause string
-	// Coordination is a coordination parent's family as the caller may read it (v4): its children,
-	// links and the restricted count, written as the card writes them. Nil for any other room.
-	Coordination *coordinationwire.View
-	Now          time.Time
+	Now   time.Time
 }
@@ -72,3 +68,2 @@ func Brief(w io.Writer, in BriefIn, o Options) error {
 	tail.briefBlocked(in)
-	tail.briefCoordination(in)
 	tail.briefFix(in)
@@ -142,15 +137,2 @@ func (c *card) briefAcceptance(in BriefIn) {
 
-// briefCoordination is a parent's family, from the card's own lines.
-func (c *card) briefCoordination(in BriefIn) {
-	if in.Coordination == nil {
-		return
-	}
-	for _, l := range CoordinationLines(*in.Coordination, c.o)[1:] { // the plan line already says the head
-		c.line(l)
-	}
-	if n := in.Coordination.RestrictedChildren; n > 0 {
-		c.line(plural(n, "restricted child", "restricted children"))
-	}
-}
-
 // briefPlan is which plan ran and what it was allowed to spend. The scope half reads the scope it
@@ -161,4 +143,4 @@ func (c *card) briefPlan(in BriefIn) {
 	switch {
-	case in.Plan.Source == "proposal" || in.Plan.Source == "coordination":
-		s := in.Plan.Source
+	case in.Plan.Source == "proposal":
+		s := "proposal"
 		if in.Plan.Rev > 0 {
--- a/internal/roomview/card.go
+++ b/internal/roomview/card.go
@@ -142,3 +142,2 @@ func Card(w io.Writer, s summary.Summary, o Options) error {
 	c.parts(s)
-	c.coordination(s)
 	c.needs(s)
--- a/internal/roomview/overview.go
+++ b/internal/roomview/overview.go
@@ -38,5 +38,2 @@ type Row struct {
 	Step *summary.Step `json:"step,omitempty"`
-	// Coordination is a coordination parent's family as this caller may read it: each visible
-	// child's state, the restricted count and the one recovery. Absent for any other room.
-	Coordination *summary.CoordinationOverview `json:"coordination,omitempty"`
 }
@@ -265,5 +262,2 @@ func cellWords(r Row) string {
 	}
-	if f := familyWords(r.Coordination); f != "" {
-		got += " · " + escapeTitle(f, true)
-	}
 	return got
@@ -271,26 +265,2 @@ func cellWords(r Row) string {
 
-// familyWords is a parent's family on one line: each visible child and its phase, the restricted
-// count, the recovery. Every value is cleaned: the phases are the factory's, the ids the plan's.
-func familyWords(c *summary.CoordinationOverview) string {
-	if c == nil {
-		return ""
-	}
-	parts := make([]string, 0, len(c.Children))
-	for _, ch := range c.Children {
-		p := clean(ch.ID)
-		if ch.Phase != "" {
-			p += " " + clean(ch.Phase)
-		}
-		parts = append(parts, p)
-	}
-	s := "family v" + strconv.Itoa(int(c.PlanVersion)) + ": " + strings.Join(parts, ", ")
-	if c.RestrictedChildren > 0 {
-		s += " (+" + strconv.Itoa(c.RestrictedChildren) + " restricted)"
-	}
-	if c.RecoveryCode != "" {
-		s += ", recovery " + clean(c.RecoveryCode)
-	}
-	return s
-}
-
 // textRow is r as the cells of the terminal table.
@@ -324,5 +294,2 @@ func textRow(r Row, mixed bool, o Options) []string {
 	}
-	if f := familyWords(r.Coordination); f != "" {
-		where += " · " + f
-	}
 	pr := "-"
--- a/internal/summary/flow.go
+++ b/internal/summary/flow.go
@@ -270,4 +270,2 @@ type Flow struct {
 	Parent     *envelope.ParentFact `json:"parent,omitempty"`
-	// Coordination is a parent's family (AttachCoordination), drawn apart from Split and Parent.
-	Coordination *CoordinationFlow `json:"coordination,omitempty"`
 }
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -122,7 +122,2 @@ type NeedsIn struct {
 	Now        time.Time
-	// Coordination is the room's family as this caller may read it, when the room is a coordination
-	// parent (coordinationview.NeedsOf); CoordinationStanding is the caller's standing in each
-	// visible child's repository.
-	Coordination         *CoordinationNeeds
-	CoordinationStanding map[string]GitHubStanding
 	// PRClosed and QuestionAnswered drop stale needs whose pull request merged/closed or whose
@@ -184,3 +179,3 @@ func Items(in NeedsIn) []Need {
 	}
-	return append(out, coordinationNeeds(in)...)
+	return out
 }
@@ -505,4 +500,4 @@ func failedChecks() map[string]bool {
 // notRetried is what a person does about an escalation no retry answers, or "" for a reason a retry does:
-// the parent of an approved split only waits for its expiry once the family's cap is spent, an integration
-// check gets one attempt per manifest, and a leaked key is revoked, never run again.
+// the parent of an approved split only waits for its expiry once the family's cap is spent, and a leaked
+// key is revoked, never run again.
 func notRetried(reason string) string {
@@ -511,4 +506,2 @@ func notRetried(reason string) string {
 		return "the parts that merged stay merged: open the rest of the work as a new issue, then close the room"
-	case "integration_pending":
-		return "this check runs once: a maintainer confirms the coordination's recovery in its parent room"
 	case "secret_scan_red":
--- a/internal/summary/state.go
+++ b/internal/summary/state.go
@@ -73,3 +73,3 @@ func StatusWord(phase, reason string) string {
 	switch phase {
-	case "Received", "Triaged", "Split", "Coordinating":
+	case "Received", "Triaged", "Split":
 		return "planning"
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -362,8 +362,4 @@ type Summary struct {
 	// Flow is the task's path: absent in a room without a task until its second run.
-	Flow *Flow `json:"flow,omitempty"`
-	// Coordination is a coordination parent's view as this viewer may read it, as JSON: the caller
-	// attaches it (coordinationview.Attach), the fold of a log never holds one, and summary stays
-	// free of the factory's types.
-	Coordination json.RawMessage `json:"coordination,omitempty"`
-	Cursor       string          `json:"cursor"`
+	Flow   *Flow  `json:"flow,omitempty"`
+	Cursor string `json:"cursor"`
 }
````

- [ ] **Step 7: Take it out of the Slack threads, and leave the column**

There is no migration here. The column has a default, so a row written without it is valid, and the last release still finds it after a rollback.

````diff
--- a/internal/humanapi/chatthreads.go
+++ b/internal/humanapi/chatthreads.go
@@ -20,3 +20,3 @@ import (
 // in, kept in Postgres rather than an adapter's ConfigMap. A row is one room's: a thread hosts
-// several rooms (a wholePlans plan's secondary rooms, a coordination family, ruling R-B2), and a
+// several rooms (a wholePlans plan's secondary rooms, ruling R-B2), and a
 // room is bound to its thread at its first write. Every read and write is scoped to the
@@ -62,3 +62,3 @@ type chatThreadIn struct {
 // chatThreadOut is one binding as the routes answer it: the room's per-thread state (its end line,
-// whether its done notification mentioned, a coordination parent's marker) when set.
+// whether its done notification mentioned) when set.
 type chatThreadOut struct {
@@ -67,3 +67,2 @@ type chatThreadOut struct {
 	DoneMentioned bool      `json:"doneMentioned,omitempty"`
-	Coordination  string    `json:"coordination,omitempty"`
 	IsDM          bool      `json:"isDM"`
@@ -78,3 +77,3 @@ func chatThreadOutOf(t store.ChatThread) chatThreadOut {
 		EndMessage: t.EndMessageID, DoneMentioned: t.DoneMentioned,
-		Coordination: t.Coordination, IsDM: t.IsDM, ExpiresAt: t.ExpiresAt}
+		IsDM: t.IsDM, ExpiresAt: t.ExpiresAt}
 }
@@ -89,3 +88,2 @@ type chatThreadPatch struct {
 	DoneMentioned *bool   `json:"doneMentioned,omitempty"`
-	Coordination  *string `json:"coordination,omitempty"`
 	RootMessageID *string `json:"rootMessageId,omitempty"`
@@ -204,4 +202,4 @@ func (s *Server) chatThreadPut(w http.ResponseWriter, r *http.Request) {
 
-// chatThreadPatch is PATCH /api/chat/threads/{room}: set the feed, pinned message, task, end line,
-// done mention or coordination marker of the caller's binding of that room, refreshing its expiry.
+// chatThreadPatch is PATCH /api/chat/threads/{room}: set the feed, pinned message, task, end line or
+// done mention of the caller's binding of that room, refreshing its expiry.
 func (s *Server) chatThreadPatch(w http.ResponseWriter, r *http.Request) {
@@ -219,3 +217,3 @@ func (s *Server) chatThreadPatch(w http.ResponseWriter, r *http.Request) {
 		store.ChatThreadPatch{FeedChannelID: in.FeedChannel, FeedMessageID: in.FeedMessage, PinnedMessageID: in.PinnedMessage,
-			TaskID: in.TaskID, EndMessageID: in.EndMessage, DoneMentioned: in.DoneMentioned, Coordination: in.Coordination,
+			TaskID: in.TaskID, EndMessageID: in.EndMessage, DoneMentioned: in.DoneMentioned,
 			RootMessageID: in.RootMessageID, ProjectID: in.ProjectID}, s.now())
@@ -264,3 +262,3 @@ func chatThreadShapedIn(provider string, in chatThreadIn) bool {
 // chatPatchShaped is chatThreadShapedIn for the fields a patch sets; an empty value clears one. The
-// end line is a message id; the coordination marker an opaque token of the chat id charset.
+// end line is a message id.
 func chatPatchShaped(provider string, in chatThreadPatch) bool {
@@ -272,3 +270,2 @@ func chatPatchShaped(provider string, in chatThreadPatch) bool {
 		ok(in.EndMessage, func(v string) bool { return chatThreadShaped(provider, v) }) &&
-		ok(in.Coordination, chatIDRE.MatchString) &&
 		ok(in.RootMessageID, func(v string) bool { return chatThreadShaped(provider, v) }) &&
--- a/internal/store/chatthreads.go
+++ b/internal/store/chatthreads.go
@@ -21,4 +21,3 @@ const ChatThreadTTL = 30 * 24 * time.Hour
 // ChatThread binds one room to the provider's thread (or DM) its task is followed in. A thread
-// hosts several rooms (a wholePlans plan's secondary rooms, a coordination family); an upkeep row
-// names no author or filer.
+// hosts several rooms (a wholePlans plan's secondary rooms); an upkeep row names no author or filer.
 type ChatThread struct {
@@ -31,8 +30,6 @@ type ChatThread struct {
 	// EndMessageID is the room's one end line in the thread; DoneMentioned records that its done
-	// notification already mentioned once; Coordination marks a coordination parent's row.
-	// RootMessageID tracks the live-edited universal feed root message (D8); ProjectID links the
-	// room's Project when known (D11).
+	// notification already mentioned once. RootMessageID tracks the live-edited universal feed root
+	// message (D8); ProjectID links the room's Project when known (D11).
 	EndMessageID                    string
 	DoneMentioned                   bool
-	Coordination                    string
 	RootMessageID, ProjectID        string
@@ -44,3 +41,3 @@ type ChatThreadPatch struct {
 	FeedChannelID, FeedMessageID, PinnedMessageID, TaskID *string
-	EndMessageID, Coordination                            *string
+	EndMessageID                                          *string
 	DoneMentioned                                         *bool
@@ -49,4 +46,6 @@ type ChatThreadPatch struct {
 
+// chatThreadColumns leaves out the table's coordination column, which nothing reads or writes any
+// more: it stays for one release, empty by default, so that a rollback finds it.
 const chatThreadColumns = `provider, workspace_id, channel_id, thread_id, room_id, repository, author_user_id, filer_user_id,
-	is_dm, feed_channel_id, feed_message_id, pinned_message_id, task_id, end_message_id, done_mentioned, coordination,
+	is_dm, feed_channel_id, feed_message_id, pinned_message_id, task_id, end_message_id, done_mentioned,
 	root_message_id, project_id, created_at, updated_at, expires_at`
@@ -56,3 +55,3 @@ func scanChatThread(r pgx.Row) (t ChatThread, err error) {
 		&t.IsDM, &t.FeedChannelID, &t.FeedMessageID, &t.PinnedMessageID, &t.TaskID, &t.EndMessageID, &t.DoneMentioned,
-		&t.Coordination, &t.RootMessageID, &t.ProjectID, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
+		&t.RootMessageID, &t.ProjectID, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
 	return t, err
@@ -67,3 +66,3 @@ func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Tim
 	tag, err := s.pool.Exec(ctx, `INSERT INTO chat_threads (`+chatThreadColumns+`)
-		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $19, $20)
+		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18, $19)
 		ON CONFLICT (provider, workspace_id, room_id) DO UPDATE SET
@@ -71,14 +70,13 @@ func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Tim
 			author_user_id = EXCLUDED.author_user_id, filer_user_id = EXCLUDED.filer_user_id, is_dm = EXCLUDED.is_dm,
-			feed_channel_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.feed_channel_id ELSE chat_threads.feed_channel_id END,
-			feed_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.feed_message_id ELSE chat_threads.feed_message_id END,
-			pinned_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.pinned_message_id ELSE chat_threads.pinned_message_id END,
-			task_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.task_id ELSE chat_threads.task_id END,
-			end_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.end_message_id ELSE chat_threads.end_message_id END,
-			done_mentioned = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.done_mentioned ELSE chat_threads.done_mentioned END,
-			coordination = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.coordination ELSE chat_threads.coordination END,
-			root_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.root_message_id ELSE chat_threads.root_message_id END,
-			project_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.project_id ELSE chat_threads.project_id END,
-			created_at = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.created_at ELSE chat_threads.created_at END,
+			feed_channel_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.feed_channel_id ELSE chat_threads.feed_channel_id END,
+			feed_message_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.feed_message_id ELSE chat_threads.feed_message_id END,
+			pinned_message_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.pinned_message_id ELSE chat_threads.pinned_message_id END,
+			task_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.task_id ELSE chat_threads.task_id END,
+			end_message_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.end_message_id ELSE chat_threads.end_message_id END,
+			done_mentioned = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.done_mentioned ELSE chat_threads.done_mentioned END,
+			root_message_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.root_message_id ELSE chat_threads.root_message_id END,
+			project_id = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.project_id ELSE chat_threads.project_id END,
+			created_at = CASE WHEN chat_threads.expires_at <= $18 THEN EXCLUDED.created_at ELSE chat_threads.created_at END,
 			updated_at = EXCLUDED.updated_at, expires_at = EXCLUDED.expires_at
-		WHERE chat_threads.expires_at <= $19 OR (chat_threads.channel_id = EXCLUDED.channel_id AND
+		WHERE chat_threads.expires_at <= $18 OR (chat_threads.channel_id = EXCLUDED.channel_id AND
 			chat_threads.thread_id = EXCLUDED.thread_id AND chat_threads.repository = EXCLUDED.repository AND
@@ -87,3 +85,3 @@ func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Tim
 		t.IsDM, t.FeedChannelID, t.FeedMessageID, t.PinnedMessageID, t.TaskID, t.EndMessageID, t.DoneMentioned,
-		t.Coordination, t.RootMessageID, t.ProjectID, now, now.Add(ChatThreadTTL))
+		t.RootMessageID, t.ProjectID, now, now.Add(ChatThreadTTL))
 	if err != nil {
@@ -134,7 +132,7 @@ func (s *Store) PatchChatThread(ctx context.Context, provider, workspace, roomID
 			end_message_id = COALESCE($8, end_message_id), done_mentioned = COALESCE($9, done_mentioned),
-			coordination = COALESCE($10, coordination), root_message_id = COALESCE($11, root_message_id),
-			project_id = COALESCE($12, project_id), updated_at = $13, expires_at = $14
-		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND expires_at > $13`,
+			root_message_id = COALESCE($10, root_message_id), project_id = COALESCE($11, project_id),
+			updated_at = $12, expires_at = $13
+		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND expires_at > $12`,
 		provider, workspace, roomID, p.FeedChannelID, p.FeedMessageID, p.PinnedMessageID, p.TaskID,
-		p.EndMessageID, p.DoneMentioned, p.Coordination, p.RootMessageID, p.ProjectID, now, now.Add(ChatThreadTTL))
+		p.EndMessageID, p.DoneMentioned, p.RootMessageID, p.ProjectID, now, now.Add(ChatThreadTTL))
 	if err != nil {
````

- [ ] **Step 8: Take it out of the config, the start-up and the chart**

The chart belongs to this task: its test loads the rendered config with the broker's own loader.

````diff
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -38,3 +38,2 @@ import (
 	"github.com/Smana/maku/internal/config"
-	"github.com/Smana/maku/internal/coordinationview"
 	fconfig "github.com/Smana/maku/internal/factory/config"
@@ -437,8 +436,2 @@ func serveBroker(ctx context.Context, log *slog.Logger, getenv func(string) stri
 	wireChatIntents(cfg, humans, log)
-	if v := coordinationViews(cfg, mgr.GetAPIReader(), ns); v != nil {
-		humans.CoordinationViews = v
-		if g := coordinationWrites(cfg); g != nil {
-			humans.CoordinationWrites = g
-		}
-	}
 	if v := projectViews(cfg, mgr.GetAPIReader(), ns); v != nil {
@@ -632,8 +625,3 @@ func humanServer(cfg config.Config, humans humanapi.Authenticator, rooms client.
 	}
-	// coordination_plan rides the planner's route and allowance, so it exists only beside it.
-	var coord *humanapi.CoordinationPlanner
-	if in != nil {
-		coord = &humanapi.CoordinationPlanner{Mode: cfg.Coordination.Mode, Resolve: humanapi.ClassPolicy(in.Classes)}
-	}
-	// A sponsored principal's configured repositories bound its reach in coordination and digest
+	// A sponsored principal's configured repositories bound its reach in the project and digest
 	// endpoints whenever any sponsored principal is declared.
@@ -645,3 +633,3 @@ func humanServer(cfg config.Config, humans humanapi.Authenticator, rooms client.
 	return &humanapi.Server{Humans: humans, Groups: policy.Groups{Admin: groups.Admin, Member: groups.Member},
-		Intake: in, Visibility: visibility, WholePlans: &wp, Coordination: coord, Catalogue: catalogueCache(cfg, m), Stages: factoryStages(cfg), Routines: factoryRoutines(cfg), SponsoredRepositories: sponsoredRepos,
+		Intake: in, Visibility: visibility, WholePlans: &wp, Catalogue: catalogueCache(cfg, m), Stages: factoryStages(cfg), Routines: factoryRoutines(cfg), SponsoredRepositories: sponsoredRepos,
 		HumanMode: mode, Origins: origins,
@@ -881,3 +869,3 @@ func newManager(log *slog.Logger, ns string, kind runwatch.Kind) (ctrl.Manager,
 	}
-	// The factory's Task, read (never watched) by the coordination reader.
+	// The factory's Project, read (never watched) by the project reader.
 	if err := factoryv1alpha1.AddToScheme(scheme); err != nil {
@@ -969,13 +957,2 @@ func roomRepository(rooms client.Reader, ns string) webhook.RoomRepo {
 
-// coordinationViews is the human API's coordination reader: the uncached API reader, since a stale
-// informer must never decide what a viewer sees of a family (v4 MR13), in the namespace the
-// factory's Tasks and day ledgers share with the broker; nil while coordination is off, which
-// serves no coordination route.
-func coordinationViews(cfg config.Config, r client.Reader, ns string) humanapi.CoordinationViews {
-	if cfg.Coordination.Mode == "" || cfg.Coordination.Mode == fconfig.CoordinationOff {
-		return nil
-	}
-	return coordinationview.Source{Reader: r, Namespace: ns}
-}
-
 // projectViews is the human API's project reader: the uncached API reader, since a stale informer
@@ -1001,12 +978,2 @@ func policyWorkflow(cfg config.Config, st *store.Store) *humanapi.Policy {
 
-// coordinationWrites is the factory's coordination routes, forwarded with the caller's own token:
-// nil while coordination is off or no factory is configured. The URL is the config's, never a
-// request's.
-func coordinationWrites(cfg config.Config) humanapi.CoordinationGateway {
-	if cfg.Coordination.Mode == "" || cfg.Coordination.Mode == fconfig.CoordinationOff || cfg.FactoryURL == "" {
-		return nil
-	}
-	return runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
-}
-
 // findMore is Find more's model routes (run skills plan 4, D40): nil without
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -819,4 +819,4 @@ type SponsoredConfig struct {
 	ClientIDFile string `json:"clientIDFile"`
-	// Repositories is the principal's upper bound into a coordination family (v4 MR13): it has
-	// no GitHub login, so a child outside this list is restricted. Empty reads no child.
+	// Repositories is the principal's upper bound: it has no GitHub login, so what a project or an
+	// upkeep routine holds outside this list is restricted. Empty reads none of it.
 	Repositories []string `json:"repositories,omitempty"`
@@ -935,5 +935,2 @@ type Config struct {
 	Preflight PreflightConfig `json:"preflight,omitzero"`
-	// Coordination is the factory's multi-repository switch, read here with the factory's own type
-	// and rules (v4 MR16): coordination_plan is listed only while it is not off.
-	Coordination fconfig.Coordination `json:"coordination,omitzero"`
 	// PolicyManagement is the factory's merge-policy switches, read here with the factory's own type
@@ -1169,3 +1166,2 @@ func (c *Config) ApplyDefaults() {
 	}
-	c.Coordination.ApplyDefaults()
 	if c.Suspend.After.Duration == 0 {
@@ -1310,8 +1306,2 @@ func (c *Config) Validate() error {
 	}
-	c.Coordination.Validate(func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) })
-	if c.Coordination.Mode != fconfig.CoordinationOff && !c.Human.Intake.Plan.Enabled {
-		// coordination_plan plans through the governed intake route: a switch on with no route is a
-		// tool that would refuse every request.
-		errs = append(errs, fmt.Errorf("coordination.mode %s needs human.intake.plan.enabled: coordination_plan plans through its route", c.Coordination.Mode))
-	}
 	c.PolicyManagement.Validate(func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) })
````

````diff
--- a/charts/maku-core/templates/broker-config.yaml
+++ b/charts/maku-core/templates/broker-config.yaml
@@ -104,5 +104,2 @@ data:
     {{- end }}
-    {{- with $b.coordination }}
-    coordination: {{- toYaml . | nindent 6 }}
-    {{- end }}
     {{- with $b.capabilityAuditExport }}
--- a/charts/maku-core/templates/broker-rbac.yaml
+++ b/charts/maku-core/templates/broker-rbac.yaml
@@ -23,7 +23,2 @@ rules:
     verbs: [update]
-  # Coordination parents (v4 MR13): the human API reads a parent, its lineage and the day ledgers
-  # live, to filter them per viewer. Read-only: never watch, never write.
-  - apiGroups: [maku.ogenki.io]
-    resources: [tasks]
-    verbs: [get, list]
   # Projects (human.projects.enabled): the human API reads the factory's Project objects live, to
@@ -33,5 +28,2 @@ rules:
     verbs: [get, list, watch]
-  - apiGroups: [""]
-    resources: [configmaps]
-    verbs: [get, list]
   - apiGroups: [coordination.k8s.io]
--- a/charts/maku-core/tests/loadconfig/main.go
+++ b/charts/maku-core/tests/loadconfig/main.go
@@ -82,4 +82,4 @@ func main() {
 	case "broker-parity":
-		// v4 step 6 Task 13 (EX9): cloud-native-ref's webhooks, suspend, policyManagement and
-		// coordination, rendered from values, decode strictly and keep their meaning.
+		// v4 step 6 Task 13 (EX9): cloud-native-ref's webhooks, suspend and policyManagement,
+		// rendered from values, decode strictly and keep their meaning.
 		load = func(p string) error {
@@ -92,4 +92,4 @@ func main() {
 			}
-			if !c.Suspend.Enabled || !c.PolicyManagement.Manages() || c.Coordination.Mode != "off" || c.Coordination.MaxChildren != 2 {
-				return fmt.Errorf("suspend %+v, policyManagement %+v, coordination %+v", c.Suspend, c.PolicyManagement, c.Coordination)
+			if !c.Suspend.Enabled || !c.PolicyManagement.Manages() {
+				return fmt.Errorf("suspend %+v, policyManagement %+v", c.Suspend, c.PolicyManagement)
 			}
--- a/charts/maku-core/tests/parity-values.yaml
+++ b/charts/maku-core/tests/parity-values.yaml
@@ -10,3 +10,2 @@ broker:
   policyManagement: {stage: manage, operators: [Smana]}
-  coordination: {mode: "off", maxChildren: 2}
   webhooks:
--- a/charts/maku-core/values.schema.json
+++ b/charts/maku-core/values.schema.json
@@ -95,3 +95,3 @@
                 "sponsored": {
-                  "description": "Service accounts admitted on /mcp; repositories bounds chat project reads and coordination children (empty fails closed).",
+                  "description": "Service accounts admitted on /mcp; repositories bounds chat project reads (empty fails closed).",
                   "type": "array",
@@ -105,3 +105,3 @@
                       "repositories": {
-                        "description": "Repositories (owner/name) this sponsored principal may read through chat project routes and coordination families; empty fails closed.",
+                        "description": "Repositories (owner/name) this sponsored principal may read through chat project routes; empty fails closed.",
                         "type": "array",
@@ -204,3 +204,2 @@
         "policyManagement": {"description": "The factory's merge-policy switches, verbatim (EX9).", "type": "object"},
-        "coordination": {"description": "The factory's coordination switch, verbatim (EX9).", "type": "object"},
         "capabilityAuditExport": {"description": "Optional outbound HTTPS exporter for capability_audit_outbox batches.", "type": "object"},
--- a/charts/maku-core/values.yaml
+++ b/charts/maku-core/values.yaml
@@ -78,3 +78,3 @@ broker:
     # mcp: {enabled, direct: {enabled}, start: {default: true, except: []}, sponsored: [{name, clientIDFile, repositories}]} serves /mcp.
-    # sponsored[].repositories bounds chat project reads and coordination children (empty fails closed).
+    # sponsored[].repositories bounds chat project reads (empty fails closed).
     # projects: {enabled: true} serves the Projects view (docs/concepts/projects.md) in either
@@ -320,6 +320,4 @@ broker:
   #   policyManagement: {stage: ...}          the factory's merge-policy stage (merge-policies.md)
-  #   coordination: {mode: plan}              the factory's multi-repository switch
   suspend: {}
   policyManagement: {}
-  coordination: {}
   capabilityAuditExport: {}
````

- [ ] **Step 9: Take it out of the tests**

````diff
--- a/internal/humanapi/approvalroutes_test.go
+++ b/internal/humanapi/approvalroutes_test.go
@@ -17,3 +17,2 @@ func everyApprovalRoute(s *Server, _ *fanout.Hub, _ *hubView) {
 	s.Grants, s.Policy = &memGrants{}, &Policy{}
-	s.CoordinationViews, s.CoordinationWrites = &fakeCoordinations{}, &fakeGateway{}
 	s.ChatDecide = &SlackDecider{}
@@ -32,3 +31,2 @@ func TestApprovalRoutesRefuseTheMCPClient(t *testing.T) {
 		{http.MethodPost, "/api/policy/repositories/Smana/maku/wrong"},
-		{http.MethodPost, "/api/coordinations/" + roomID + "/confirmations"},
 		{http.MethodPost, chatDecidePath},
@@ -45,3 +43,3 @@ func TestApprovalRoutesRefuseTheMCPClient(t *testing.T) {
 	}
-	if want := `rooms_rejected_actions_total{reason="mcp_no_approval"} 10`; !strings.Contains(scrape(t, e), want) {
+	if want := `rooms_rejected_actions_total{reason="mcp_no_approval"} 9`; !strings.Contains(scrape(t, e), want) {
 		t.Fatalf("refusals uncounted, want %s", want)
--- a/internal/humanapi/chathome_test.go
+++ b/internal/humanapi/chathome_test.go
@@ -285,26 +285,2 @@ func TestChatHome_ChecksTheLinkedPersonIsActive(t *testing.T) {
 
-// Under Lock 3 a coordination child's authorization is dropped: its sentence names the child's
-// repository. Every other need, and every need with Lock 3 open, is listed.
-func TestChatHomeShows(t *testing.T) {
-	for _, c := range []struct {
-		reason       string
-		allowPrivate bool
-		want         bool
-	}{
-		{summary.ReasonCoordinationChild, false, false},
-		{summary.ReasonCoordinationChild, true, true},
-		{"coordination_parent", false, true},
-		{"", false, true}, // a facts need
-		{"split_proposed", false, true},
-	} {
-		n := summary.Need{Kind: summary.NeedPlanConfirmation, Source: summary.NeedSource{Kind: "room", Reason: c.reason}}
-		if got := chatHomeShows(ProviderConfig{AllowPrivateRepos: c.allowPrivate}, n); got != c.want {
-			t.Errorf("reason %q, allowPrivate %v: %v, want %v", c.reason, c.allowPrivate, got, c.want)
-		}
-	}
-	if summary.ReasonCoordinationChild != "coordination_child" {
-		t.Fatalf("the reason coordinationNeeds stamps changed: %q", summary.ReasonCoordinationChild)
-	}
-}
-
 // homeID is the ith generated room id: eight base32 characters, as a room id is.
--- a/internal/humanapi/chattasks_test.go
+++ b/internal/humanapi/chattasks_test.go
@@ -187,5 +187,5 @@ func TestChatTasks_FilesStoredPlanFromSignedConfirm(t *testing.T) {
 	t.Run("a thread already hosting a task files another room into it", func(t *testing.T) {
-		// R-B2: one thread hosts several rooms (a wholePlans plan's secondary rooms, a coordination
-		// family), so a thread bound to another room is no conflict; only a room bound to another
-		// thread is, and that cannot be known before the factory names the room.
+		// R-B2: one thread hosts several rooms (a wholePlans plan's secondary rooms), so a thread
+		// bound to another room is no conflict; only a room bound to another thread is, and that
+		// cannot be known before the factory names the room.
 		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
--- a/internal/humanapi/chatthreads_test.go
+++ b/internal/humanapi/chatthreads_test.go
@@ -84,3 +84,3 @@ func (m *memThreads) PatchChatThread(_ context.Context, provider, workspace, roo
 	for dst, src := range map[*string]*string{&t.FeedChannelID: p.FeedChannelID, &t.FeedMessageID: p.FeedMessageID,
-		&t.PinnedMessageID: p.PinnedMessageID, &t.TaskID: p.TaskID, &t.EndMessageID: p.EndMessageID, &t.Coordination: p.Coordination,
+		&t.PinnedMessageID: p.PinnedMessageID, &t.TaskID: p.TaskID, &t.EndMessageID: p.EndMessageID,
 		&t.RootMessageID: p.RootMessageID, &t.ProjectID: p.ProjectID} {
@@ -316,4 +316,3 @@ func TestChatThreads_ScopedToCallerProviderWorkspace(t *testing.T) {
 // request's thread one by one, an upkeep room's row names no author or filer, and the thread reads
-// back as the list of every room it hosts. PATCH sets each room's own end line, done mention and
-// coordination marker.
+// back as the list of every room it hosts. PATCH sets each room's own end line and done mention.
 func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
@@ -337,3 +336,3 @@ func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
 	}
-	for _, k := range []string{"endMessage", "doneMentioned", "coordination"} {
+	for _, k := range []string{"endMessage", "doneMentioned"} {
 		if _, ok := list[0][k]; ok {
@@ -345,3 +344,3 @@ func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
 	if got, out := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app",
-		`{"endMessage":"1764419500.000100","doneMentioned":true,"coordination":"parent","rootMessageId":"1764419000.000050","projectId":"p234567a"}`); got != http.StatusOK {
+		`{"endMessage":"1764419500.000100","doneMentioned":true,"rootMessageId":"1764419000.000050","projectId":"p234567a"}`); got != http.StatusOK {
 		t.Fatalf("patch: %d %v", got, out)
@@ -350,6 +349,6 @@ func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
 	if th := threadOf(t, out); got != http.StatusOK || th["endMessage"] != "1764419500.000100" || th["doneMentioned"] != true ||
-		th["coordination"] != "parent" || th["rootMessageId"] != "1764419000.000050" || th["projectId"] != "p234567a" {
+		th["rootMessageId"] != "1764419000.000050" || th["projectId"] != "p234567a" {
 		t.Fatalf("patched room: %d %v", got, out)
 	}
-	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.EndMessageID != "" || r.DoneMentioned || r.Coordination != "" ||
+	if r := threads.rows[roomKey("slack", slackTeam, roomID)]; r.EndMessageID != "" || r.DoneMentioned ||
 		r.RootMessageID != "" || r.ProjectID != "" {
@@ -358,6 +357,6 @@ func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
 	// An empty value clears; a bad shape is refused before any write.
-	if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app", `{"coordination":"","doneMentioned":false}`); got != http.StatusOK {
+	if got, _ := chatDo(t, e, http.MethodPatch, "/api/chat/threads/"+roomB, "slack-app", `{"projectId":"","doneMentioned":false}`); got != http.StatusOK {
 		t.Fatalf("clear: %d", got)
 	}
-	if r := threads.rows[roomKey("slack", slackTeam, roomB)]; r.Coordination != "" || r.DoneMentioned || r.EndMessageID != "1764419500.000100" {
+	if r := threads.rows[roomKey("slack", slackTeam, roomB)]; r.ProjectID != "" || r.DoneMentioned || r.EndMessageID != "1764419500.000100" {
 		t.Fatalf("cleared: %+v", r)
@@ -366,3 +365,2 @@ func TestChatThreads_ManyRoomsPerThread(t *testing.T) {
 		"bad end message":  `{"endMessage":"../x"}`,
-		"bad coordination": `{"coordination":"a b"}`,
 		"done as a string": `{"doneMentioned":"yes"}`,
--- a/internal/humanapi/intake_test.go
+++ b/internal/humanapi/intake_test.go
@@ -177,6 +177,3 @@ type fakeIntake struct {
 	prompts []string
-	// coordReply answers a call made with coordination_plan's system prompt, so one gateway serves
-	// both tools, as the one governed route does; delay makes every answer late.
-	coordReply []byte
-	delay      time.Duration
+	delay   time.Duration // delay makes every answer late.
 }
@@ -204,5 +201,2 @@ func newFakeIntake(t *testing.T, surface string, at time.Time) *fakeIntake {
 		}
-		if f.coordReply != nil && strings.Contains(string(raw), "You plan one coherent change") {
-			reply = f.coordReply
-		}
 		f.mu.Unlock()
@@ -1173,3 +1167,3 @@ func TestIntakePlanRefusesANamedRepositoryNotServedHere(t *testing.T) {
 // include a private repository) route exclusively through InternalModel, never the public Model;
-// public-only requests keep using the public Model; multi-repository coordination stays public-only.
+// public-only requests keep using the public Model.
 func TestIntakePlanPrivateRoutesExclusivelyToInternalModel(t *testing.T) {
@@ -1317,13 +1311,2 @@ func TestIntakePlanPrivateRoutesExclusivelyToInternalModel(t *testing.T) {
 	})
-
-	t.Run("multi-repository coordination remains public-only even with InternalModel", func(t *testing.T) {
-		internalFake.mu.Lock()
-		internalFake.n = 0
-		internalFake.mu.Unlock()
-		e := setup(t, mcpOn, withIntake(t, "session"), actorOn(&actLog{}), withPrivateInternal, withPrivateWrite)
-		_, _, _, ref := e.srv.requesterClassified(t.Context(), human("dev"), intakeArgs{Repository: "Smana/private-app"}, true)
-		if ref == nil || ref.Reason != intake.ReasonPrivateRepository {
-			t.Fatalf("coordination publicOnly guard = %+v, want %s", ref, intake.ReasonPrivateRepository)
-		}
-	})
 }
--- a/internal/humanapi/needs_test.go
+++ b/internal/humanapi/needs_test.go
@@ -20,3 +20,2 @@ import (
 	"github.com/Smana/maku/internal/envelope"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/fanout"
@@ -733,33 +732 @@ func TestNeedsLock3StubOnlyWhenFilteredItemsSurvive(t *testing.T) {
 }
-
-func TestNeedsTeamScopeKeepsCrossRepoCoordinationChildAuth(t *testing.T) {
-	v := coordFamily()
-	v.ParentConfirmation = &coordination.ParentConfirmation{PlanHash: v.PlanHash}
-	v.ChildAuthorizations = []coordination.ChildAuthorization{{ChildID: "contract", PlanVersion: 1}}
-	f := &fakeCoordinations{views: map[string]coordination.CoordinationView{roomID: v}}
-	// bob reads Smana/maku (NOT write!) and writes child repo coordRepoB; carol reads both only.
-	w := world(map[string][]string{"Smana/maku": {"alice", "bob", "carol"}, coordRepoB: {"alice", "bob", "carol"}})
-	w.set(func() { w.writes = map[string][]string{coordRepoB: {"bob"}} })
-
-	parent := repoRoom(roomID, "Smana/maku")
-	parent.Spec.Owner = "system:factory"
-	parent.Status.Task = &v1alpha1.TaskStatus{Phase: "Coordinating", Issue: 10, LabelledBy: "alice"}
-
-	e := setup(t, needsOn, coordOn(f, w), func(s *Server, _ *fanout.Hub, _ *hubView) {
-		s.Rooms = roomClient(t, parent)
-	})
-
-	wantKey := roomID + "/plan_confirmation/" + roomID + "/consumer/v1"
-	bobMine := mustNeeds(t, e, "?scope=mine", header("bob"))
-	if len(bobMine.Items) != 0 || len(bobMine.TeamItems) != 0 {
-		t.Fatalf("bob mine = (%v, %v), want empty", needKeys(bobMine.Items), needKeys(bobMine.TeamItems))
-	}
-	bobTeam := mustNeeds(t, e, "?scope=team", header("bob"))
-	if len(bobTeam.Items) != 0 || !slices.Equal(needKeys(bobTeam.TeamItems), []string{wantKey}) {
-		t.Fatalf("bob team = (items=%v, team=%v), want [%s] in teamItems", needKeys(bobTeam.Items), needKeys(bobTeam.TeamItems), wantKey)
-	}
-	carolTeam := mustNeeds(t, e, "?scope=team", header("carol"))
-	if len(carolTeam.Items) != 0 || len(carolTeam.TeamItems) != 0 {
-		t.Fatalf("carol team = (%v, %v), want empty", needKeys(carolTeam.Items), needKeys(carolTeam.TeamItems))
-	}
-}
--- a/internal/humanapi/rooms_test.go
+++ b/internal/humanapi/rooms_test.go
@@ -27,4 +27,2 @@ import (
 	"github.com/Smana/maku/internal/envelope"
-	"github.com/Smana/maku/internal/factory/coordination"
-	"github.com/Smana/maku/internal/fanout"
 	"github.com/Smana/maku/internal/version"
@@ -295,31 +293,2 @@ func TestRoomctlSetupPreset(t *testing.T) {
 
-func TestRoomRowsSkipsCoordinationViewForNonParents(t *testing.T) {
-	running := repoRoom("aaaaaaaa", "Smana/maku")
-	running.Spec.DataClass = "public"
-	running.Status.Task = &v1alpha1.TaskStatus{Phase: "Running"}
-
-	withPR := repoRoom("bbbbbbbb", "Smana/maku")
-	withPR.Spec.DataClass = "public"
-	withPR.Status.Task = &v1alpha1.TaskStatus{Phase: "Done", PR: 42}
-
-	internalRoom := repoRoom("cccccccc", "Smana/maku")
-	internalRoom.Spec.DataClass = "internal"
-
-	parent := repoRoom(roomID, "Smana/maku")
-	parent.Spec.DataClass = "public"
-	parent.Status.Task = &v1alpha1.TaskStatus{Phase: "Coordinating"}
-
-	f := &fakeCoordinations{views: map[string]coordination.CoordinationView{roomID: coordFamily()}}
-	e := setup(t, coordOn(f, coordWorld()), func(s *Server, _ *fanout.Hub, _ *hubView) {
-		s.Rooms = roomClient(t, running, withPR, internalRoom, parent)
-	})
-	code, body := get(t, e, "/api/rooms", as("alice", false))
-	if code != http.StatusOK || !strings.Contains(body, `"coordination"`) {
-		t.Fatalf("%d %s", code, body)
-	}
-	if f.reads != 1 {
-		t.Fatalf("CoordinationViews.View called %d times for 1 parent + 3 non-parents, want 1", f.reads)
-	}
-}
-
 func TestSetupNamesTheDirectConnection(t *testing.T) {
--- a/internal/humanapi/schema_test.go
+++ b/internal/humanapi/schema_test.go
@@ -18,3 +18,2 @@ func TestEveryMCPToolSchemaNodeNamesItsType(t *testing.T) {
 	tools = append(tools, s.handoffToolEntry(), s.inboxToolEntry(), s.taskToolEntry())
-	tools = append(tools, s.coordinationTool(), s.coordinationDraftTool())
 	tools = append(tools, s.slackLinkTools()...)
````

````diff
--- a/internal/app/broker_test.go
+++ b/internal/app/broker_test.go
@@ -26,6 +26,4 @@ import (
 	"github.com/Smana/maku/internal/config"
-	"github.com/Smana/maku/internal/coordinationview"
 	"github.com/Smana/maku/internal/envelope"
 	fconfig "github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/fanout"
@@ -942,27 +940,4 @@ func TestIntakeRefusesToStartHalfWired(t *testing.T) {
 
-// v4 MR16: coordination_plan is wired beside the planner with the config's mode, and not at all
-// without the planner, so no switch reaches a tool with no route.
-func TestCoordinationPlannerWiredBesideIntake(t *testing.T) {
-	vis := &intakeVisibility{public: map[string]bool{"smana/ai-native-ref": true}}
-	cfg := plannerConfig()
-	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
-	s, err := buildHumans(t, cfg, vis)
-	if err != nil {
-		t.Fatal(err)
-	}
-	if s.Coordination == nil || s.Coordination.Mode != fconfig.CoordinationPlan || s.Coordination.Resolve == nil {
-		t.Fatalf("%+v", s.Coordination)
-	}
-	// No class table (WF13): without the factory's catalog, every class is unknown.
-	if _, err := s.Coordination.Resolve(t.Context(), "smana/ai-native-ref", "docs-links", "standard"); !errors.Is(err, coordination.ErrUnknownClass) {
-		t.Fatalf("%v", err)
-	}
-	cfg.Human.Intake = config.IntakeConfig{}
-	if s, err := buildHumans(t, cfg, vis); err != nil || s.Coordination != nil {
-		t.Fatalf("%+v %v", s.Coordination, err)
-	}
-}
-
 // A sponsored principal's configured repositories reach the human API whenever sponsored
-// principals are declared, even while coordination is off (for e.g. /api/routines/digest).
+// principals are declared (for e.g. /api/routines/digest).
 func TestSponsoredRepositoriesWiredWhenDeclared(t *testing.T) {
@@ -971,3 +946,2 @@ func TestSponsoredRepositoriesWiredWhenDeclared(t *testing.T) {
 	cfg.Human.MCP.Sponsored = []config.SponsoredConfig{{Name: "slack-app", ClientIDFile: "/x", Repositories: []string{"acme/api"}}}
-	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
 	s, err := buildHumans(t, cfg, vis)
@@ -976,6 +950,2 @@ func TestSponsoredRepositoriesWiredWhenDeclared(t *testing.T) {
 	}
-	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationOff}
-	if s, err := buildHumans(t, cfg, vis); err != nil || !s.SponsoredRepositories["system:slack-app"]["acme/api"] || s.CoordinationViews != nil {
-		t.Fatalf("%v %v %v", s.SponsoredRepositories, s.CoordinationViews, err)
-	}
 	cfg.Human.MCP.Sponsored = nil
@@ -986,33 +956,2 @@ func TestSponsoredRepositoriesWiredWhenDeclared(t *testing.T) {
 
-// v4 MR13: the coordination reader exists only while the switch is on, reading live in the broker's
-// namespace.
-func TestCoordinationViewsOnlyWhileOn(t *testing.T) {
-	cfg := plannerConfig()
-	if coordinationViews(cfg, nil, "agents") != nil {
-		t.Fatal("a reader while off")
-	}
-	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
-	src, ok := coordinationViews(cfg, nil, "agents").(coordinationview.Source)
-	if !ok || src.Namespace != "agents" {
-		t.Fatalf("%#v", src)
-	}
-}
-
-// The coordination gateway exists only while the switch is on and a factory is configured.
-func TestCoordinationWritesOnlyWithAFactory(t *testing.T) {
-	cfg := plannerConfig()
-	cfg.FactoryURL = "https://agent-factory.agents.svc:8082"
-	if coordinationWrites(cfg) != nil {
-		t.Fatal("a gateway while off")
-	}
-	cfg.Coordination = fconfig.Coordination{Mode: fconfig.CoordinationPlan}
-	if f, ok := coordinationWrites(cfg).(runrequest.Factory); !ok || f.URL != cfg.FactoryURL {
-		t.Fatalf("%#v", f)
-	}
-	cfg.FactoryURL = ""
-	if coordinationWrites(cfg) != nil {
-		t.Fatal("a gateway without a factory")
-	}
-}
-
 // Stage 6: the workflow exists only with policyManagement.promotion on and a factory to read from.
--- a/internal/config/config_test.go
+++ b/internal/config/config_test.go
@@ -930,45 +930,3 @@ func TestRoomToolsKnowledge(t *testing.T) {
 
-// v4 MR16: the broker reads the same coordination switch as the factory, strictly and with the same
-// defaults: off, public only, two children. A mode other than off needs the planner it plans through.
-func TestCoordinationConfig(t *testing.T) {
-	cfg, err := Load(write(t, valid))
-	if err != nil {
-		t.Fatal(err)
-	}
-	if c := cfg.Coordination; c.Mode != "off" || c.MaxChildren != 2 || !c.EffectivePublicOnly() {
-		t.Fatalf("omitted: %+v", c)
-	}
-	planner := valid + "\n  mcp:\n    enabled: true\n  roomctlClientIDFile: /etc/room-broker/maku/client-id\n" +
-		"  access:\n    ttl: 5m\n" + githubLink +
-		"  intake:\n    plan:\n      enabled: true\n      url: http://gw/v1\n      apiKeyFile: /k\n" +
-		"      repositories: [Smana/a, Smana/b]\n" +
-		"factoryURL: https://agent-factory.agent-system.svc.cluster.local:8080\n"
-	for _, mode := range []string{"plan", "execute", "off"} {
-		cfg, err := Load(write(t, planner+"coordination:\n  mode: "+mode+"\n  publicOnly: true\n  maxChildren: 2\n"))
-		if err != nil || cfg.Coordination.Mode != mode {
-			t.Fatalf("%s: %+v %v", mode, cfg.Coordination, err)
-		}
-	}
-	for name, body := range map[string]string{
-		"a mode that is none":         planner + "coordination:\n  mode: bogus\n",
-		"one child":                   planner + "coordination:\n  mode: plan\n  maxChildren: 1\n",
-		"three children":              planner + "coordination:\n  mode: plan\n  maxChildren: 3\n",
-		"private repositories":        planner + "coordination:\n  mode: plan\n  publicOnly: false\n",
-		"an unknown key":              planner + "coordination:\n  mode: plan\n  slack: true\n",
-		"a key written twice":         planner + "coordination:\n  mode: plan\n  mode: off\n",
-		"the block written twice":     planner + "coordination:\n  mode: plan\ncoordination:\n  mode: off\n",
-		"plan without the planner":    valid + "coordination:\n  mode: plan\n",
-		"execute without the planner": valid + "coordination:\n  mode: execute\n",
-	} {
-		if _, err := Load(write(t, body)); err == nil {
-			t.Errorf("%s: accepted", name)
-		} else if !strings.Contains(err.Error(), "coordination") && !strings.Contains(err.Error(), "duplicate") &&
-			!strings.Contains(err.Error(), "already set") {
-			t.Errorf("%s: %v", name, err)
-		}
-	}
-}
-
-// A sponsored principal's repositories are its upper bound into a coordination family (v4 MR13):
-// owner/name shapes, each once.
+// A sponsored principal's repositories are its upper bound: owner/name shapes, each once.
 func TestSponsoredConfigRepositoriesValidateAndKeyByPrincipal(t *testing.T) {
--- a/internal/intake/model_test.go
+++ b/internal/intake/model_test.go
@@ -596,6 +596,5 @@ func TestDraftSerializesVerifiedCandidateSeparately(t *testing.T) {
 
-// MR4, CD18: the coordination planner is a second typed output of the one governed call, not a second
-// route. Generate sends the caller's system prompt through the same alias, key, bounds and deadline,
+// CD18: Generate is the one governed call, for any typed output. It sends the caller's system prompt through the same alias, key, bounds and deadline,
 // decodes the answer strictly into the caller's own type, and makes exactly one attempt.
-func TestCoordinationModelRouteIsTheGovernedCall(t *testing.T) {
+func TestGenerateIsTheGovernedCall(t *testing.T) {
 	type answer struct {
@@ -607,3 +606,3 @@ func TestCoordinationModelRouteIsTheGovernedCall(t *testing.T) {
 	usage, err := m.Generate(t.Context(), intake.GovernedRequest{Text: "add and consume the v1 schema",
-		Candidates: []string{"smana/public-contracts", "smana/public-consumer"}, SystemPrompt: "COORDINATION PROMPT"}, &out)
+		Candidates: []string{"smana/public-contracts", "smana/public-consumer"}, SystemPrompt: "SYSTEM PROMPT"}, &out)
 	if err != nil {
@@ -622,3 +621,3 @@ func TestCoordinationModelRouteIsTheGovernedCall(t *testing.T) {
 	msgs, _ := body["messages"].([]any)
-	if len(msgs) != 2 || msgs[0].(map[string]any)["content"] != "COORDINATION PROMPT" {
+	if len(msgs) != 2 || msgs[0].(map[string]any)["content"] != "SYSTEM PROMPT" {
 		t.Fatalf("the caller's system prompt is the one sent: %v", msgs)
--- a/internal/mcp/tools_test.go
+++ b/internal/mcp/tools_test.go
@@ -503,11 +503,10 @@ func TestRolesMatchTheSpecTable(t *testing.T) {
 	}{
-		"room_read":        {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Read},
-		"room_post":        {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
-		"room_progress":    {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
-		"room_handoff":     {[]string{"implementer", "tester", "triager"}, policy.Chat},
-		"room_verdict":     {[]string{"reviewer"}, policy.Chat},
-		"room_judge":       {[]string{"implementer"}, policy.Chat},
-		"room_checks":      {[]string{"implementer"}, policy.Chat},
-		"room_integration": {[]string{"triager"}, policy.Chat},
-		"room_timings":     {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
+		"room_read":     {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Read},
+		"room_post":     {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
+		"room_progress": {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
+		"room_handoff":  {[]string{"implementer", "tester", "triager"}, policy.Chat},
+		"room_verdict":  {[]string{"reviewer"}, policy.Chat},
+		"room_judge":    {[]string{"implementer"}, policy.Chat},
+		"room_checks":   {[]string{"implementer"}, policy.Chat},
+		"room_timings":  {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
 	}
@@ -515,3 +514,3 @@ func TestRolesMatchTheSpecTable(t *testing.T) {
 	for _, t2 := range got {
-		if (t2.Name == "room_judge" || t2.Name == "room_checks" || t2.Name == "room_integration" || t2.Name == "room_timings") != t2.HarnessOnly {
+		if (t2.Name == "room_judge" || t2.Name == "room_checks" || t2.Name == "room_timings") != t2.HarnessOnly {
 			t.Errorf("%s: HarnessOnly = %v", t2.Name, t2.HarnessOnly)
@@ -726,43 +725,2 @@ func TestJudgeVerdictIsAMessage(t *testing.T) {
 
-// v4 MR10: the harness posts an integration run's one typed outcome through room_integration: a
-// bounded result with no text, which the factory reads only from the run it started.
-func TestIntegrationResultIsATypedMessage(t *testing.T) {
-	log := &memLog{}
-	triager := Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "triager"}}
-	hash := strings.Repeat("a", 64)
-	out, err := tool(tools(log), "room_integration").Call(t.Context(), triager,
-		json.RawMessage(`{"state":"passed","reason":"acceptance_passed","manifestHash":"`+hash+`"}`))
-	if err != nil {
-		t.Fatal(err)
-	}
-	if b, _ := json.Marshal(out); string(b) != `{"seq":1}` {
-		t.Fatalf("result = %s", b)
-	}
-	d := log.drafts[0]
-	if err := d.Validate(); err != nil {
-		t.Fatalf("the store would refuse the draft: %v", err)
-	}
-	var p envelope.MessagePayload
-	_ = json.Unmarshal(d.Payload, &p)
-	if p.Kind != envelope.KindIntegrationResult || p.Integration == nil ||
-		*p.Integration != (envelope.IntegrationResult{State: "passed", Reason: "acceptance_passed", ManifestHash: hash}) ||
-		p.Delivery != envelope.DeliveryNone || d.Actor.ID != "agent:7f3cq2xz" || d.Origin != envelope.OriginClient {
-		t.Fatalf("draft %+v payload %+v", d, p)
-	}
-	for _, bad := range []string{
-		`{"state":"pending","reason":"x","manifestHash":"` + hash + `"}`,
-		`{"state":"passed","reason":"Acceptance passed!","manifestHash":"` + hash + `"}`,
-		`{"state":"passed","reason":"acceptance_passed","manifestHash":"abc"}`,
-		`{"state":"passed","reason":"acceptance_passed"}`,
-		`{"state":"passed","reason":"acceptance_passed","manifestHash":"` + hash + `","text":"all good"}`,
-	} {
-		if _, err := tool(tools(log), "room_integration").Call(t.Context(), triager, json.RawMessage(bad)); err == nil {
-			t.Errorf("accepted %s", bad)
-		}
-	}
-	if len(log.drafts) != 1 {
-		t.Fatalf("%d drafts", len(log.drafts))
-	}
-}
-
 func TestRoomTimings(t *testing.T) {
--- a/internal/metrics/metrics_test.go
+++ b/internal/metrics/metrics_test.go
@@ -720,33 +720,2 @@ func TestIntentInstruments(t *testing.T) {
 
-// v4 coordination: what a parent's views and checkout documents became, by a closed outcome only;
-// no repository, viewer, family or plan text is a label.
-func TestCoordinationInstruments(t *testing.T) {
-	ctx := t.Context()
-	exp, err := NewExporter(BrokerBuildInfo, "test")
-	if err != nil {
-		t.Fatal(err)
-	}
-	defer func() { _ = exp.Shutdown(ctx) }()
-	s, err := New(exp.Meter())
-	if err != nil {
-		t.Fatal(err)
-	}
-	s.CoordinationView(ctx, "restricted")
-	s.CoordinationView(ctx, "repository:acme/secret") // not a closed outcome: counted as other
-	s.CoordinationCheckout(ctx, "served")
-	body := scrape(t, exp.Handler())
-	for _, want := range []string{
-		`maku_rooms_coordination_views_total{outcome="restricted"} 1`,
-		`maku_rooms_coordination_views_total{outcome="other"} 1`,
-		`maku_rooms_coordination_checkout_manifests_total{outcome="served"} 1`,
-	} {
-		if !strings.Contains(body, want+"\n") {
-			t.Errorf("missing %s", want)
-		}
-	}
-	if strings.Contains(body, "acme/secret") {
-		t.Fatal("an unbounded value reached a label")
-	}
-}
-
 // EX11: a knowledge call is counted by tool and outcome, both closed sets.
--- a/internal/store/chat_test.go
+++ b/internal/store/chat_test.go
@@ -199,3 +199,3 @@ func TestStore_ChatThreads_UpsertGetByThreadAndRoom(t *testing.T) {
 		got.FeedChannelID != "C9" || got.FeedMessageID != "m1" || got.PinnedMessageID != "p1" || got.TaskID != "t1" ||
-		got.EndMessageID != "" || got.DoneMentioned || got.Coordination != "" ||
+		got.EndMessageID != "" || got.DoneMentioned ||
 		got.RootMessageID != "1700000000.000050" || got.ProjectID != "p234567a" ||
@@ -214,6 +214,6 @@ func TestStore_ChatThreads_UpsertGetByThreadAndRoom(t *testing.T) {
 	// Patch sets only the non-nil fields and refreshes the expiry.
-	pin, end, coord, root, proj, done := "p2", "1700000000.000900", "parent", "1700000000.000099", "p234567b", true
+	pin, end, root, proj, done := "p2", "1700000000.000900", "1700000000.000099", "p234567b", true
 	later := now.Add(24 * time.Hour)
 	if ok, err := s.PatchChatThread(ctx, "slack", "T01ABC", "room-1",
-		ChatThreadPatch{PinnedMessageID: &pin, EndMessageID: &end, DoneMentioned: &done, Coordination: &coord,
+		ChatThreadPatch{PinnedMessageID: &pin, EndMessageID: &end, DoneMentioned: &done,
 			RootMessageID: &root, ProjectID: &proj}, later); err != nil || !ok {
@@ -223,3 +223,3 @@ func TestStore_ChatThreads_UpsertGetByThreadAndRoom(t *testing.T) {
 	if got.PinnedMessageID != "p2" || got.FeedMessageID != "m1" || got.EndMessageID != end || !got.DoneMentioned ||
-		got.Coordination != "parent" || got.RootMessageID != root || got.ProjectID != proj ||
+		got.RootMessageID != root || got.ProjectID != proj ||
 		!got.ExpiresAt.Equal(later.Add(ChatThreadTTL)) || !got.CreatedAt.Equal(now) {
@@ -250,5 +250,4 @@ func TestStore_ChatThreads_UpsertGetByThreadAndRoom(t *testing.T) {
 
-// One thread hosts several rooms (R-B2): a wholePlans plan's secondary rooms and a coordination
-// family are followed in the thread their request was made in, and an upkeep row names no author or
-// filer. Reading the thread answers every live room, oldest first.
+// One thread hosts several rooms (R-B2): a wholePlans plan's secondary rooms are followed in the
+// thread their request was made in, and an upkeep row names no author or filer. Reading the thread answers every live room, oldest first.
 func TestStore_ChatThreads_ManyRoomsPerThread(t *testing.T) {
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -621,4 +621,4 @@ func TestEveryEscalationAsksAMaintainer(t *testing.T) {
 
-// The factory reads no retry of a split whose family spent its cap, nor of a coordination's integration
-// check, and says it does not retry a leaked key: those needs name what a person does instead.
+// The factory reads no retry of a split whose family spent its cap, and says it does not retry a leaked
+// key: those needs name what a person does instead.
 func TestARecoveryOffersOnlyWhatTheFactoryAccepts(t *testing.T) {
@@ -636,5 +636,4 @@ func TestARecoveryOffersOnlyWhatTheFactoryAccepts(t *testing.T) {
 	for reason, want := range map[string]string{
-		"budget-family":       "open the rest of the work as a new issue",
-		"secret_scan_red":     "revokes the leaked key",
-		"integration_pending": "parent room",
+		"budget-family":   "open the rest of the work as a new issue",
+		"secret_scan_red": "revokes the leaked key",
 	} {
````

- [ ] **Step 10: Make the generated files**

The first command copies the chart's schema to where `maku install` reads it. The second renders the umbrella chart, checks it, and writes its two golden files: the broker's Role loses 8 lines in each.

```bash
task install:schemas
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
```

- [ ] **Step 11: Run the tests and see them pass**

```bash
go build ./...
go vet ./...
go test ./internal/config ./internal/roomview ./internal/summary ./internal/mcp ./internal/mcpwire ./internal/metrics ./internal/intake ./internal/runrequest ./internal/install/... -count=1
go test ./internal/humanapi -count=1
```

```bash
go test ./internal/app -run 'Broker|Intake|Sponsored|Policy|Wired|Serve' -count=1
go test ./internal/store -run Chat -count=1
bash charts/maku-core/tests/render.sh
! git grep -ic coordinat -- internal/humanapi internal/roomview internal/summary internal/config internal/metrics internal/intake internal/mcp internal/mcpwire internal/runrequest internal/coordinationview internal/coordinationwire internal/app/broker.go internal/app/broker_test.go internal/install charts/maku-core/values.yaml charts/maku-core/values.schema.json charts/maku-core/templates/broker-config.yaml charts/maku-core/tests/loadconfig charts/maku-core/tests/parity-values.yaml ':!internal/humanapi/ui/dist'
```

Expected: PASS, and the last command prints nothing.

- [ ] **Step 12: Commit**

```bash
git add -A internal charts/maku-core charts/agent-factory/tests/golden
git commit -m "feat(broker)!: remove the coordination routes, views and tools"
```

## Task 5: The factory, the run side and the harness images

**Files:**
- Delete: `internal/factory/coordination/`, 16 files of `internal/factory/reconciler`, `coordination.go` and its test in `internal/factory/{api,fmetrics,intake,narrate,runs}` and `internal/runctl`, `internal/factory/config/coordination_test.go`, `internal/factory/ledger/reserved_test.go`, `images/maku-harness/coordination_integration.py` and its test
- Modify:
  - `internal/factory/reconciler/{reconciler,merge,arm,authority,select,implement,outcome,overlap,trust}.go`, `internal/factory/api/{server,acts,access}.go`
  - `internal/factory/{config/config,intake/issues,minter/roles,project/join,project/poller,triage/workflow,runs/runs}.go`
  - `internal/factory/{fmetrics/fmetrics,ledger/settled,tracing/tracing,taskid/taskid,stages/report,hardeningreport/report,forge/forgetest/fake,reasons/reasons}.go`
  - `internal/envelope/{payloads,output_read}.go`, `internal/bridgeapi/allow.go`, `internal/hardening/{outputs,threat,trust}.go`, `internal/app/{factory,factory_readiness}.go`, `internal/runctl/{config,pod}.go`
  - `images/maku-harness/{agent_run.py,Dockerfile,README.md}`, `images/maku-codex/Dockerfile`, `images/maku-opencode/{Dockerfile,README.md}`, `web/src/refusals.ts`
- Test:
  - `internal/factory/reconciler/{gatestatus_flow,harness,outcome,overlap,repositories,screenshots}_test.go`, `internal/factory/triage/harness_test.go`
  - `internal/factory/{configsource/warnings,ledger/settled,meter/settlement,narrate/narrate,project/join,project/poller,taskid/taskid,tracing/tracing}_test.go`, `internal/factory/resources/testdata/anr-legacy-config.json`
  - `internal/app/{factory_readiness,factory_applier,factory_push}_test.go`, `internal/envelope/envelope_test.go`, `internal/bridgeapi/server_test.go`, `hack/e2e-stub/model_test.go`, `images/maku-harness/tests/test_agent_run.py`, `web/test/refusals.test.ts`
- Generated: `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`

**Interfaces:**
- Consumes: `runCharge` (`internal/factory/reconciler/split.go`) and the helpers of `internal/factory/api/caller.go` from Task 1
- Produces:
  - `triage.HarnessFor(cfg *config.Config, pin Pin, cohort string) (harness, source string)`: it no longer takes the task
  - `harnessFor(t *v1alpha1.Task) string` in the reconciler: it no longer takes the run
  - `config.Config` of the factory without `Coordination`. Until Task 7 the strict decoder refuses the block as an unknown field
  - `ledger.SettledByRunDay(ctx context.Context, c client.Reader, ns string) (map[string]map[string]int64, error)` stays; `SettledByRun` and `ReservedByRun` go
  - `project.Forge` without `Issue`; `runs.Spec` without `CoordinationArtifacts`, `CoordinationManifest` and `CoordinationManifestHash`
  - `envelope` without `KindIntegrationResult`, `IntegrationResult` and the task source `coordination`
- The types of Task 6 (`Spec.Kind`, `CoordinationParent`, …) still exist when this task is done, and nothing reads them

- [ ] **Step 1: See what names it**

The fixtures under `internal/factory/reconciler/testdata/coordination` belong to a test of the CRD. They go with it in Task 6.

```bash
! git grep -ilE 'coordination|integration_result' -- internal/app internal/envelope internal/factory internal/hardening internal/runctl images hack web ':!internal/factory/reconciler/testdata/coordination'
```

Expected: FAIL. It prints 121 files, from `hack/e2e-stub/model_test.go` on.

- [ ] **Step 2: Delete the files that go whole**

```bash
git rm -qr internal/factory/coordination
git rm -q internal/factory/{api,fmetrics,intake,narrate,runs}/{coordination,coordination_test}.go internal/runctl/{coordination,coordination_test}.go
git rm -q internal/factory/config/coordination_test.go internal/factory/ledger/reserved_test.go
git rm -q internal/factory/reconciler/{coordination,coordination_child,coordination_watchers,integration}.go
git rm -q internal/factory/reconciler/{artifacts,budget_coordination,completion_coordination,coordination,coordination_envtest,coordination_metrics,coordination_watchers,edit_coordination,gateway_coordination,integration,integration_hold,recovery_coordination}_test.go
git rm -q images/maku-harness/coordination_integration.py images/maku-harness/tests/test_coordination_integration.py
```

- [ ] **Step 3: Take it out of the reconciler**

An ordinary task keeps its path. What goes is the early turn for a parent or an integration task, the lineage of a child, and the hold on a merge that waited for an integration run. `withIntegrationHold(gate, d)` gave back `d` for every other task, so each call becomes its second argument.

````diff
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -81,5 +81,2 @@ type ArmInputs struct {
 	Proof ProofRead `json:",omitzero"`
-	// Integration is a coordination dependent's integration hold (v4 MR9), applied to every
-	// decision DecideArm returns.
-	Integration IntegrationGate
 	// Grants are the saved approval grants of the task's repository and class, read immediately
@@ -278,6 +275,6 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 		d.Rows = rows
-		return withIntegrationHold(in.Integration, d)
+		return d
 	}
 	human := func(reason, matched string) ArmDecision {
-		return withIntegrationHold(in.Integration, ArmDecision{Verdict: "human", Reason: reason, Matched: matched, Rows: rows})
+		return ArmDecision{Verdict: "human", Reason: reason, Matched: matched, Rows: rows}
 	}
@@ -313,3 +310,3 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	d.Judged = true
-	return withIntegrationHold(in.Integration, d)
+	return d
 }
--- a/internal/factory/reconciler/authority.go
+++ b/internal/factory/reconciler/authority.go
@@ -118,3 +118,3 @@ func noAuthority(in ArmInputs, p gatePolicy) ArmDecision {
 	d.Rows = rows
-	return withIntegrationHold(in.Integration, d)
+	return d
 }
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -159,5 +159,2 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	}
-	if in.Integration, err = r.integrationGate(ctx, t, pr.HeadSHA); err != nil {
-		return err
-	}
 	cl := gateOf(r.repo(cfg, t), t.Spec.PredictedClass)
@@ -375,3 +372,3 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		shadowOver := in.ShadowWaitOver && (d.Reason == "holdout_pending" || d.Reason == reasonProofPending) && !judged.Live
-		if t.Status.PhaseSince != nil && (shadowOver || b > 0 && d.Reason != reasonIntegrationPending && d.Reason != reasonApprovalSettling && r.Now().Sub(t.Status.PhaseSince.Time) >= b) {
+		if t.Status.PhaseSince != nil && (shadowOver || b > 0 && d.Reason != reasonApprovalSettling && r.Now().Sub(t.Status.PhaseSince.Time) >= b) {
 			// #182: a check that never reports (a typo in a holdout, a workflow not set up) must not
@@ -456,8 +453,2 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 	}
-	if held, err := r.integrationRecheck(ctx, t, pr.HeadSHA, &d); held || err != nil { // MR9: the decision-to-call race
-		if gateStatus && err == nil {
-			_ = r.postGateStatus(ctx, t, pr.HeadSHA, checks, d)
-		}
-		return err
-	}
 	if !r.grantHolds(ctx, cfg, t, d) { // merge policy stage 5: the grant read again before the call (MP12, MP13)
@@ -1779,3 +1770,2 @@ func (r *Reconciler) revert(ctx context.Context, cfg *config.Config, t *v1alpha1
 	r.tellParent(ctx, t, ref.RevertNumber)
-	r.tellCoordinationParent(ctx, t, ref.RevertNumber)
 	return r.end(ctx, cfg, t, v1alpha1.PhaseReverted, why)
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -29,3 +29,2 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/factory/decision"
@@ -95,3 +94,3 @@ type TaskForge interface {
 	DefaultBranchFile(ctx context.Context, path string) (text, sha string, found bool, err error)
-	// FileAtCommit reads a producer's landed artifact at its exact merge commit (v4 MR7).
+	// FileAtCommit reads a file at one exact commit: a skill at a pull request's head.
 	FileAtCommit(ctx context.Context, sha, path string) (forge.FileContent, bool, error)
@@ -201,5 +200,2 @@ type metrics interface {
 	PREvidenceSync(ctx context.Context, outcome string)
-	// The coordination series (v4 observability), each on the repository it is about.
-	CoordinationFamily(ctx context.Context, repository, outcome string)
-	CoordinationAdmissionRefused(ctx context.Context, repository, reason string)
 	OverlapEvaluation(ctx context.Context, classification, source string)
@@ -207,5 +203,2 @@ type metrics interface {
 	OverlapEvaluationDuration(ctx context.Context, duration time.Duration)
-	CoordinationChild(ctx context.Context, repository, class, outcome string)
-	CoordinationIntegrationRun(ctx context.Context, repository, purpose, result string)
-	CoordinationWait(ctx context.Context, repository, reason string, d time.Duration)
 }
@@ -328,5 +321,2 @@ type Reconciler struct {
 	CanWrite func(ctx context.Context, repository, login string) (bool, error)
-	// Coordination is the multi-repository coordination service (v4 MR2): a parent files through
-	// it and a child's authority is re-read through it. nil files nothing and holds every child.
-	Coordination coordinationPort
 	// Hardening is the untrusted-input hardening track's ports (H1): with a repository in audit,
@@ -433,3 +423,3 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 	before := t.Status.DeepCopy()
-	if t.Status.Phase == "" && t.Spec.Kind == "" { // a parent's and an integration Task's path never starts at Received
+	if t.Status.Phase == "" {
 		r.to(&t, v1alpha1.PhaseReceived, "")
@@ -597,13 +587,2 @@ const conflictRequeue = 100 * time.Millisecond
 func (r *Reconciler) step(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
-	// MR2: a coordination parent and an integration Task take their own path before anything an
-	// ordinary task does, the stop machinery included: neither has a run to stop.
-	switch t.Spec.Kind {
-	case v1alpha1.TaskKindCoordination:
-		if v1alpha1.TerminalPhase(t.Status.Phase) {
-			return nil
-		}
-		return r.coordinating(ctx, cfg, t)
-	case v1alpha1.TaskKindIntegration:
-		return r.integrating(ctx, cfg, t)
-	}
 	// A terminal task reaches step only for its revert (§6.4); the stop machinery must not
@@ -1267,3 +1246,3 @@ func (r *Reconciler) endTrace(ctx context.Context, t *v1alpha1.Task) {
 	err := r.Trace.Export(ctx, tracing.Task{TraceID: tr.TraceID, SpanID: tr.SpanID, TaskID: t.Name, Tier: t.Spec.Budget.Tier,
-		Phase: t.Status.Phase, Reason: t.Status.Reason, Trigger: routineTrigger(t), Start: t.CreationTimestamp.Time, End: end, Coordination: r.coordinationSpan(ctx, t),
+		Phase: t.Status.Phase, Reason: t.Status.Reason, Trigger: routineTrigger(t), Start: t.CreationTimestamp.Time, End: end,
 		SteeringFallback: t.Spec.Steering != nil && t.Spec.Steering.Fallback})
@@ -1327,7 +1306,2 @@ func (r *Reconciler) received(ctx context.Context, cfg *config.Config, t *v1alph
 	}
-	if t.Spec.CoordinationParent != nil {
-		// MR2: a child's admission is its confirmed plan's, not the label intake's daily cap, and
-		// it comes before the splitter's Parent: the two lineages never mix.
-		return r.receivedCoordinationChild(ctx, cfg, t)
-	}
 	if sr := t.Spec.SkillRequest; sr != nil && sr.Kind == v1alpha1.SkillRequestRemove {
@@ -1527,3 +1501,3 @@ func (r *Reconciler) floorProfile(cfg *config.Config, t *v1alpha1.Task, d triage
 	}
-	harness, harnessSource := triage.HarnessFor(cfg, t, d.HarnessPin, cohort)
+	harness, harnessSource := triage.HarnessFor(cfg, d.HarnessPin, cohort)
 	model, modelRoles, modelSource := "", []string(nil), ""
@@ -1595,11 +1569,2 @@ func (r *Reconciler) notePin(ctx context.Context, cfg *config.Config, t *v1alpha
 func (r *Reconciler) triaged(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
-	if t.Spec.CoordinationParent != nil { // MR2: a Room for another repository is never adopted
-		_, err := r.checkCoordinationLineage(ctx, t)
-		if reason := lineageReason(err); reason != "" {
-			return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, reason)
-		}
-		if err != nil {
-			return err
-		}
-	}
 	members, err := r.ensureRoom(ctx, cfg, t)
@@ -1873,9 +1838,2 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
-	// MR6: a coordination child's lineage, authority and the capability gate, re-read before every
-	// new run or resume and after an existing claim is adopted, before any slot or ledger admission.
-	if t.Spec.CoordinationParent != nil {
-		if held, err := r.coordinationHold(ctx, cfg, t); held || err != nil {
-			return err
-		}
-	}
 	ok, why, err := r.slotFree(ctx, cfg, t)
@@ -1913,8 +1871,2 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
-	// MR8: a coordination child's confirmed allocation is a bound, never a shadow: its next run's
-	// whole reservation fits over its own settled spend or it does not start. The daily ledger
-	// below still reserves the run; neither widens the other.
-	if t.Spec.CoordinationParent != nil && coordination.AllocationLeft(t) < 0 {
-		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reasonAllocationExhausted)
-	}
 	nextRunRole := t.Status.NextRole
@@ -2024,5 +1976,2 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
-	if t.Spec.Kind == v1alpha1.TaskKindIntegration { // MR10: its own spec, never a verifier's or implementerSpec
-		return r.startIntegration(ctx, cfg, t)
-	}
 	if isReviewOnly(cfg, t) {
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -114,6 +114,6 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 		d.Rows = rows
-		return withIntegrationHold(in.Integration, d)
+		return d
 	}
 	human := func(reason string) ArmDecision {
-		return withIntegrationHold(in.Integration, ArmDecision{Verdict: "human", Reason: reason, Rows: rows})
+		return ArmDecision{Verdict: "human", Reason: reason, Rows: rows}
 	}
@@ -168,3 +168,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 		d.Rows.Considered = strings.Join(considered, ",")
-		return withIntegrationHold(in.Integration, d)
+		return d
 	}
@@ -178,5 +178,5 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	case pending(liveWait, live):
-		return withIntegrationHold(in.Integration, liveWait[0].D)
+		return liveWait[0].D
 	case len(live) == 0 && pending(shadowWait, shadow):
-		return withIntegrationHold(in.Integration, shadowWait[0].D)
+		return shadowWait[0].D
 	}
@@ -198,3 +198,3 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	}
-	return withIntegrationHold(in.Integration, d)
+	return d
 }
````

````diff
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -239,4 +239,3 @@ func (r *Reconciler) implementerSpec(cfg *config.Config, t *v1alpha1.Task, text
 		Model: t.Spec.Budget.Model, RoomRef: t.Status.RoomRef, SourceURL: sourceURL(t),
-		MaxTokens: t.Spec.Budget.RunTokens, MaxMinutes: t.Spec.Budget.RunMinutes, Traceparent: traceparent(t), Tier: t.Spec.Budget.Tier,
-		CoordinationArtifacts: t.Spec.CoordinationArtifacts}
+		MaxTokens: t.Spec.Budget.RunTokens, MaxMinutes: t.Spec.Budget.RunMinutes, Traceparent: traceparent(t), Tier: t.Spec.Budget.Tier}
 	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine && t.Spec.Routine != nil {
@@ -444,8 +443,5 @@ func traceparent(t *v1alpha1.Task) string {
 
-// harnessFor returns the frozen harness for t's runs. Integration-only (no-model) runs are forced
-// to OpenHands; otherwise the task's frozen ProfileStatus.Harness applies (empty for legacy tasks).
-func harnessFor(t *v1alpha1.Task, s runs.Spec) string {
-	if t.Spec.Kind == "integration" || s.CoordinationManifest != "" {
-		return config.HarnessOpenHands
-	}
+// harnessFor returns the frozen harness for t's runs: the task's ProfileStatus.Harness (empty for
+// legacy tasks).
+func harnessFor(t *v1alpha1.Task) string {
 	if p := t.Status.Profile; p != nil && p.Harness != "" {
@@ -457,7 +453,6 @@ func harnessFor(t *v1alpha1.Task, s runs.Spec) string {
 // stampScreenshots gives an implementer or tester run the task's browser opt-in, frozen at triage
-// (v5 Q16); an integration task's runs, every other role and a task triaged before the field get
-// none.
+// (v5 Q16); every other role and a task triaged before the field get none.
 func stampScreenshots(t *v1alpha1.Task, s *runs.Spec) {
 	s.Screenshots = 0
-	if p := t.Status.Profile; p != nil && t.Spec.Kind != "integration" {
+	if p := t.Status.Profile; p != nil {
 		if n, ok := p.Screenshots.For(s.Role); ok {
@@ -510,3 +505,3 @@ func (r *Reconciler) startRun(ctx context.Context, cfg *config.Config, t *v1alph
 	}
-	s.Harness = harnessFor(t, s)
+	s.Harness = harnessFor(t)
 	if chosen := s.Harness; cfg.HarnessCannot(chosen, s.DataClass, s.Model) {
--- a/internal/factory/reconciler/outcome.go
+++ b/internal/factory/reconciler/outcome.go
@@ -527,6 +527,3 @@ func taskOutcome(t *v1alpha1.Task) string {
 	case v1alpha1.PhaseDone:
-		switch {
-		case t.Status.Reason == reasonIntegrationFailed:
-			return "failed"
-		case t.Status.PullRequest != nil && t.Status.PullRequest.HumanCommits:
+		if t.Status.PullRequest != nil && t.Status.PullRequest.HumanCommits {
 			return "merged_human"
--- a/internal/factory/reconciler/overlap.go
+++ b/internal/factory/reconciler/overlap.go
@@ -96,5 +96,5 @@ func (r *Reconciler) overlapDue(ctx context.Context, cfg *config.Config, t *v1al
 // ordinaryOverlapTask limits both evaluation and candidates to issue and API work.
-// Routine, schedule, split parts/parents, coordination, adoption, and RunLore keep their existing lifecycles.
+// Routine, schedule, split parts/parents, adoption, and RunLore keep their existing lifecycles.
 func ordinaryOverlapTask(t *v1alpha1.Task) bool {
-	if t.Spec.Kind != "" || t.Spec.Parent != nil || t.Spec.CoordinationParent != nil || t.Status.Phase == v1alpha1.PhaseSplit {
+	if t.Spec.Parent != nil || t.Status.Phase == v1alpha1.PhaseSplit {
 		return false
--- a/internal/factory/reconciler/trust.go
+++ b/internal/factory/reconciler/trust.go
@@ -146,3 +146,3 @@ var revisionTriggers = []string{"review", "ci", "human"}
 //   - the task's source: an issue at its author's level, vouched by the trigger label or an api
-//     sponsor; a RunLore finding at none; a schedule's or coordination's text, factory-written; a
+//     sponsor; a RunLore finding at none; a schedule's text, factory-written; a
 //     routine's text, factory-written, with its own CI findings approved, or, untrusted (the
@@ -153,3 +153,3 @@ var revisionTriggers = []string{"review", "ci", "human"}
 //     still lowers the minimum, since the run can read it;
-//   - a split child's or coordination child's parent, at the parent's recorded minimum.
+//   - a split child's parent, at the parent's recorded minimum.
 func (r *Reconciler) inputTrust(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, trigger string) (hardening.InputTrust, error) {
@@ -165,3 +165,3 @@ func (r *Reconciler) inputTrust(ctx context.Context, cfg *config.Config, t *v1al
 		it.Record(hardening.SourceRunLore, hardening.SourceRunLore.Level())
-	case "schedule", "coordination":
+	case "schedule":
 		it.Record(hardening.SourceFactory, hardening.Merged)
@@ -329,12 +329,6 @@ func threads(t *v1alpha1.Task) []int {
 
-// parentTrust is a split child's or a coordination child's parent's recorded input trust; ok is
-// false when the task has no parent or the parent recorded none.
+// parentTrust is a split child's parent's recorded input trust; ok is false when the task has no
+// parent or the parent recorded none.
 func (r *Reconciler) parentTrust(ctx context.Context, t *v1alpha1.Task) (hardening.InputTrust, bool, error) {
-	name := ""
-	switch {
-	case t.Spec.Parent != nil:
-		name = t.Spec.Parent.Task
-	case t.Spec.CoordinationParent != nil:
-		name = t.Spec.CoordinationParent.Task
-	default:
+	if t.Spec.Parent == nil {
 		return hardening.InputTrust{}, false, nil
@@ -342,3 +336,3 @@ func (r *Reconciler) parentTrust(ctx context.Context, t *v1alpha1.Task) (hardeni
 	var p v1alpha1.Task
-	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: t.Namespace, Name: name}, &p); err != nil {
+	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: t.Namespace, Name: t.Spec.Parent.Task}, &p); err != nil {
 		return hardening.InputTrust{}, false, client.IgnoreNotFound(err)
--- a/internal/factory/runs/runs.go
+++ b/internal/factory/runs/runs.go
@@ -27,3 +27,2 @@ import (
 
-	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/envelope"
@@ -178,9 +177,2 @@ type Spec struct {
 	Search bool
-	// CoordinationArtifacts are a dependent coordination child's landed references (v4 MR7),
-	// written as AnnCoordinationArtifacts at CREATE only.
-	CoordinationArtifacts []v1alpha1.LandedArtifact
-	// CoordinationManifest is an integration run's canonical manifest JSON and
-	// CoordinationManifestHash the SHA-256 of its exact bytes (v4 MR10), written as
-	// AnnCoordinationManifest and its hash at CREATE only, on a triager claim with no branch.
-	CoordinationManifest, CoordinationManifestHash string
 	// Canary is the run's canary, written as AnnCanary at CREATE only; "" plants none.
@@ -315,8 +307,2 @@ func (s Spec) Validate() error {
 	}
-	if err := s.validArtifacts(); err != nil {
-		errs = append(errs, err)
-	}
-	if err := s.validManifest(); err != nil {
-		errs = append(errs, err)
-	}
 	if s.Routine != "" && !ValidRoutine(s.Routine) {
@@ -347,5 +333,2 @@ func Build(k runwatch.Kind, s Spec) *unstructured.Unstructured {
 	}
-	if s.Branch == "" && s.CoordinationManifest != "" { // MR10: an integration run writes no branch
-		delete(spec, "branch")
-	}
 	if s.RoomRef != "" {
@@ -493,8 +476,2 @@ func Build(k runwatch.Kind, s Spec) *unstructured.Unstructured {
 	}
-	if b, h := artifactsJSON(s.CoordinationArtifacts); h != "" {
-		ann[AnnCoordinationArtifacts], ann[AnnCoordinationArtifactsHash] = string(b), h
-	}
-	if s.CoordinationManifest != "" {
-		ann[AnnCoordinationManifest], ann[AnnCoordinationManifestHash] = s.CoordinationManifest, s.CoordinationManifestHash
-	}
 	u.SetAnnotations(ann)
@@ -670,5 +647,3 @@ func (c Client) replayOf(ctx context.Context, s Spec) (*unstructured.Unstructure
 	}
-	_, h := artifactsJSON(s.CoordinationArtifacts)
-	return u, a[AnnStartSeq] == start && a[AnnHead] == s.Head && a[AnnCoordinationArtifactsHash] == h &&
-		a[AnnCoordinationManifestHash] == s.CoordinationManifestHash
+	return u, a[AnnStartSeq] == start && a[AnnHead] == s.Head
 }
@@ -733,3 +708,3 @@ func (c Client) Annotate(ctx context.Context, id string, kv map[string]string) e
 	for _, k := range []string{AnnTaskURL, AnnTraceparent, AnnStartSeq, AnnHead, AnnRequestHash, AnnChargedTo, AnnChargedSponsor, AnnFactoryVersion, AnnMaxMicroUSD,
-		AnnCohort, AnnProfile, AnnCanary, AnnSafeOutputs, AnnLabelAllowlist, AnnForgeAPI, AnnSkills, AnnPersona, AnnReviewChecks, AnnRoutine, AnnRoutinePromptSHA, AnnSkillsCheckout, AnnCoordinationArtifacts, AnnCoordinationArtifactsHash, AnnCoordinationManifest, AnnCoordinationManifestHash} {
+		AnnCohort, AnnProfile, AnnCanary, AnnSafeOutputs, AnnLabelAllowlist, AnnForgeAPI, AnnSkills, AnnPersona, AnnReviewChecks, AnnRoutine, AnnRoutinePromptSHA, AnnSkillsCheckout} {
 		if _, ok := kv[k]; ok {
--- a/internal/factory/triage/workflow.go
+++ b/internal/factory/triage/workflow.go
@@ -73,11 +73,7 @@ const (
 // HarnessFor resolves a task's harness and why:
-// 1. Integration-only (no-model) tasks are forced to OpenHands.
-// 2. An honoured maintainer pin (harness:<name> label or intake.harness) -> labeled.
-// 3. Treatment cohort with evaluation.treatmentHarness set -> treatment.
-// 4. Configured defaults.harness -> default.
-// 5. Fallback -> openhands / default.
-func HarnessFor(cfg *config.Config, t *v1alpha1.Task, pin Pin, cohort string) (harness, source string) {
-	if t != nil && t.Spec.Kind == "integration" {
-		return config.HarnessOpenHands, HarnessSourceDefault
-	}
+// 1. An honoured maintainer pin (harness:<name> label or intake.harness) -> labeled.
+// 2. Treatment cohort with evaluation.treatmentHarness set -> treatment.
+// 3. Configured defaults.harness -> default.
+// 4. Fallback -> openhands / default.
+func HarnessFor(cfg *config.Config, pin Pin, cohort string) (harness, source string) {
 	if pin.Honoured() {
````

- [ ] **Step 4: Take it out of the factory's API, its config and its intake**

````diff
--- a/internal/factory/api/access.go
+++ b/internal/factory/api/access.go
@@ -75,4 +75,3 @@ func (a GitHubAccess) CanRead(ctx context.Context, p authn.Principal, repository
 // CanWriteLogin is write or higher for an already-resolved login: a sponsored principal's
-// onBehalfOf maintainer, who drafts a coordination plan on the primary (v4 MR4) as the planner
-// requires of the effective requester.
+// onBehalfOf maintainer, whose act on a task needs it.
 func (a GitHubAccess) CanWriteLogin(ctx context.Context, repository, login string) (bool, error) {
--- a/internal/factory/api/acts.go
+++ b/internal/factory/api/acts.go
@@ -661,6 +661,3 @@ func (s *Server) planDeeperRetry(cfg *config.Config, t *factoryv1.Task) (target
 func stoppableTask(t *factoryv1.Task) bool {
-	if factoryv1.TerminalPhase(t.Status.Phase) || t.Status.Phase == factoryv1.PhaseMerged {
-		return false
-	}
-	return t.Spec.Kind != factoryv1.TaskKindCoordination && t.Spec.Kind != factoryv1.TaskKindIntegration
+	return !factoryv1.TerminalPhase(t.Status.Phase) && t.Status.Phase != factoryv1.PhaseMerged
 }
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -156,5 +156,2 @@ type Server struct {
 	}
-	// Coordination is the multi-repository draft and confirmation flow (v4 MR4, MR5), served only
-	// while coordination.mode is plan or execute; nil or off serves no coordination route.
-	Coordination CoordinationService
 	// Evidence is each repository's promotion evidence (merge policy stage 6), served only while
@@ -257,4 +254,4 @@ func (s *Server) NeedLeaderElection() bool { return false }
 
-// Handler is the API's mux: POST /v1/runs, admission in §4's order, POST /v1/tasks while a
-// sponsored principal is declared, and the coordination routes while the switch is on.
+// Handler is the API's mux: POST /v1/runs, admission in §4's order, and POST /v1/tasks while a
+// sponsored principal is declared.
 func (s *Server) Handler() http.Handler {
@@ -305,6 +302,2 @@ func (s *Server) Handler() http.Handler {
 	mux.HandleFunc("POST /v1/tasks/{task}/verification", gate(s.anyVerifies, s.recordVerification))
-	// MR16: off lists no coordination route, so each is a 404.
-	mux.HandleFunc("PUT /v1/coordinations/{task}/draft", gate(s.coordinationOn, s.draftCoordination))
-	mux.HandleFunc("POST /v1/coordinations/{task}/confirmations", gate(s.coordinationOn, s.confirmCoordination))
-	mux.HandleFunc("POST /v1/coordinations/{task}/recovery", gate(s.coordinationOn, s.recoverCoordination))
 	// P17: the catalogue is mounted whenever the API is, not behind policyManagement.promotion.
@@ -707,11 +700,2 @@ func resumeBranchValid(b string) bool {
 func (s *Server) admitRoom(ctx context.Context, p authn.Principal, in RunRequest, all []runs.Run) (code int, reason string, attended bool) {
-	// v4 MR2: a coordination parent's Room is for planning and progress, and an integration Task's
-	// runs are the factory's: neither takes a run from this API, so no branch, token or PR follows.
-	var task factoryv1.Task
-	switch err := s.Rooms.Get(ctx, types.NamespacedName{Namespace: s.Namespace, Name: in.RoomRef}, &task); {
-	case err == nil && task.Spec.Kind != "":
-		return http.StatusForbidden, "coordination_read_only", false
-	case err != nil && !apierrors.IsNotFound(err):
-		return http.StatusServiceUnavailable, "tasks_unavailable", false
-	}
 	var room v1alpha1.Room
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -151,4 +151,2 @@ type Config struct {
 	EgressProfiles map[string]string `json:"egressProfiles,omitempty"`
-	// Coordination is the multi-repository coordination switch (v4 MR16): off unless set.
-	Coordination Coordination `json:"coordination,omitzero"`
 	// Hardening is the untrusted-input hardening track (hardening design): off unless set.
@@ -229,50 +227,3 @@ type Config struct {
 
-// The coordination modes (v4 MR16): off serves nothing, plan drafts and confirms only, and
-// execute alone may file issues or start runs, each admission still gated on the prerequisites.
-const (
-	CoordinationOff     = "off"
-	CoordinationPlan    = "plan"
-	CoordinationExecute = "execute"
-)
-
-// coordinationMaxChildren is the only family size this release accepts (MR1).
-const coordinationMaxChildren = 2
-
-// Coordination is the one logical switch for multi-repository coordination (MR16). Parse defaults
-// it to off, public only and two children. execute loads: whether it may act is the capability
-// gate's answer at every admission (coordination.ReadyForExecute), not a startup fact.
-type Coordination struct {
-	Mode string `json:"mode,omitempty"`
-	// PublicOnly refuses private and mixed families; false is refused in this release.
-	PublicOnly  *bool `json:"publicOnly,omitempty"`
-	MaxChildren int32 `json:"maxChildren,omitempty"`
-}
-
-// UnmarshalJSON decodes the block strictly. YAML 1.1 reads an unquoted mode: off as the boolean
-// false, so false reads as off; any other non-string mode is refused.
-func (c *Coordination) UnmarshalJSON(b []byte) error {
-	var raw struct {
-		Mode        json.RawMessage `json:"mode,omitempty"`
-		PublicOnly  *bool           `json:"publicOnly,omitempty"`
-		MaxChildren int32           `json:"maxChildren,omitempty"`
-	}
-	dec := json.NewDecoder(bytes.NewReader(b))
-	dec.DisallowUnknownFields()
-	if err := dec.Decode(&raw); err != nil {
-		return fmt.Errorf("coordination: %w", err)
-	}
-	*c = Coordination{PublicOnly: raw.PublicOnly, MaxChildren: raw.MaxChildren}
-	switch m := string(raw.Mode); m {
-	case "", "null":
-	case "false":
-		c.Mode = CoordinationOff
-	default:
-		if err := json.Unmarshal(raw.Mode, &c.Mode); err != nil {
-			return fmt.Errorf("coordination.mode %s is none of off, plan, execute (MR16)", m)
-		}
-	}
-	return nil
-}
-
-// blockOnce refuses a switch block (coordination, hardening), or a key inside it, written twice:
+// blockOnce refuses a switch block (hardening, routines), or a key inside it, written twice:
 // YAMLToJSON keeps the last silently, and a switch must never read differently from what its author
@@ -309,31 +260,2 @@ func blockOnce(raw []byte, name string) error {
 
-// EffectivePublicOnly is PublicOnly with its default, true.
-func (c Coordination) EffectivePublicOnly() bool { return c.PublicOnly == nil || *c.PublicOnly }
-
-// ApplyDefaults fills what a file may leave out: off and two children. The broker's config applies
-// the same, so both strict decoders read one switch (MR16).
-func (c *Coordination) ApplyDefaults() {
-	if c.Mode == "" {
-		c.Mode = CoordinationOff
-	}
-	if c.MaxChildren == 0 {
-		c.MaxChildren = coordinationMaxChildren
-	}
-}
-
-// Validate reports the block's problems through bad, the same rules for the factory and the broker.
-func (c Coordination) Validate(bad func(string, ...any)) {
-	switch c.Mode {
-	case CoordinationOff, CoordinationPlan, CoordinationExecute:
-	default:
-		bad("coordination.mode %q is none of off, plan, execute (MR16)", c.Mode)
-	}
-	if c.MaxChildren != coordinationMaxChildren {
-		bad("coordination.maxChildren is %d: this release coordinates exactly %d (MR1)", c.MaxChildren, coordinationMaxChildren)
-	}
-	if !c.EffectivePublicOnly() {
-		bad("coordination.publicOnly: false is refused: this release coordinates public repositories only (MR16)")
-	}
-}
-
 // Broker is SP2's room-broker system API. Its :8443 is TLS (GP-18): the URL is https and the
@@ -1978,3 +1900,3 @@ func Load(path string) (*Config, error) {
 
-// CheckBlocks refuses a switch block (coordination, hardening, intake overlap), or a key inside
+// CheckBlocks refuses a switch block (hardening, routines, intake overlap), or a key inside
 // it, written twice in raw. A caller that decodes raw into a map before Parse runs it first: the
@@ -1982,3 +1904,3 @@ func Load(path string) (*Config, error) {
 func CheckBlocks(raw []byte) error {
-	for _, block := range []string{"coordination", "hardening", "routines"} {
+	for _, block := range []string{"hardening", "routines"} {
 		if err := blockOnce(raw, block); err != nil {
@@ -2118,3 +2040,2 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 	c.Scoper = c.Scoper.WithDefaults()
-	c.Coordination.ApplyDefaults()
 	c.Intake.Overlap.ApplyDefaults()
@@ -2340,3 +2261,2 @@ func (c *Config) Validate() error {
 	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
-	c.Coordination.Validate(bad)
 	c.validateHardening(bad)
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -440,6 +440,2 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 	}
-	// v4 MR2: a coordination issue never becomes a work Task from its own text.
-	if handled, err := p.coordinationIssue(ctx, cfg, n, iss, last); handled || err != nil {
-		return err
-	}
 	if iss.LastEditedAt.After(last.At) || iss.TitleEditedAt.After(last.At) {
--- a/internal/factory/minter/roles.go
+++ b/internal/factory/minter/roles.go
@@ -31,3 +31,3 @@ type Rule struct {
 // Table is a role's Rule by role name: implementer, tester, reviewer, triager and publisher. The
-// scoper and integration runs mint as the triager.
+// scoper mints as the triager.
 type Table map[string]Rule
````

A project no longer adds the children of a family to its members. GitHub's own list of sub-issues is the whole list.

````diff
--- a/internal/factory/project/join.go
+++ b/internal/factory/project/join.go
@@ -21,8 +21,2 @@ const sourceReview = "review"
 
-// ref names an issue to add as a member.
-type ref struct {
-	repo  string
-	issue int
-}
-
 // byIssue groups the Tasks that work on an issue: the first task, its retries and its fix tasks
@@ -42,37 +36,2 @@ func byIssue(tasks []v1alpha1.Task) map[key][]*v1alpha1.Task {
 
-// coordinationChildren are the issues of the child tasks whose coordination parent works on a
-// member: they belong to the project though GitHub does not list them as sub-issues. Those
-// already members are left out; the order is by repository, then issue.
-func coordinationChildren(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task) []ref {
-	member := map[key]bool{}
-	for _, m := range members {
-		member[keyOf(m.Repository, int(m.Issue))] = true
-	}
-	parents := map[string]bool{} // the names of the tasks working on a member
-	for i := range tasks {
-		t := &tasks[i]
-		if t.Spec.Issue > 0 && member[keyOf(t.Spec.Repository, t.Spec.Issue)] {
-			parents[t.Name] = true
-		}
-	}
-	var out []ref
-	for i := range tasks {
-		t := &tasks[i]
-		p := t.Spec.CoordinationParent
-		if p == nil || t.Spec.Kind != "" || t.Spec.Issue < 1 || !parents[p.Task] {
-			continue
-		}
-		k := keyOf(t.Spec.Repository, t.Spec.Issue)
-		if member[k] {
-			continue
-		}
-		member[k] = true
-		out = append(out, ref{repo: t.Spec.Repository, issue: t.Spec.Issue})
-	}
-	slices.SortFunc(out, func(a, b ref) int {
-		return cmp.Or(cmp.Compare(strings.ToLower(a.repo), strings.ToLower(b.repo)), cmp.Compare(a.issue, b.issue))
-	})
-	return out
-}
-
 // join fills each member's tasks and pull requests.
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -33,5 +33,5 @@ const (
 
-// maxReadsPerPass bounds the GraphQL reads of one pass (linked pull requests, coordination
-// children): a restart, or many members without a task, spreads over the next passes instead of
-// spending the hour's budget at once.
+// maxReadsPerPass bounds the GraphQL reads of one pass (linked pull requests): a restart, or many
+// members without a task, spreads over the next passes instead of spending the hour's budget at
+// once.
 const maxReadsPerPass = 60
@@ -47,3 +47,2 @@ type Forge interface {
 	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
-	Issue(ctx context.Context, number int) (forge.Issue, error)
 }
@@ -88,3 +87,2 @@ type Poller struct {
 	linked map[key]linkedRead
-	extra  map[key]issueRead
 }
@@ -98,8 +96,2 @@ type linkedRead struct {
 
-// issueRead is one coordination child's issue as last read.
-type issueRead struct {
-	at     time.Time
-	member v1alpha1.ProjectMember
-}
-
 // pass is what one Poll shares between its projects.
@@ -113,3 +105,2 @@ type pass struct {
 	linked map[key]linkedRead
-	extra  map[key]issueRead
 	reads  int // GraphQL reads so far
@@ -193,3 +184,3 @@ func (p *Poller) Poll(ctx context.Context) error {
 	ps := &pass{label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{},
-		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}, extra: map[key]issueRead{}}
+		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}}
 
@@ -273,3 +264,3 @@ func (p *Poller) Poll(ctx context.Context) error {
 	}
-	p.linked, p.extra = ps.linked, ps.extra
+	p.linked = ps.linked
 
@@ -336,4 +327,3 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 
-// members reads pr's members: the sub-issue tree, then the coordination children of the tasks
-// working on it, then each member's tasks and pull requests.
+// members reads pr's members: the sub-issue tree, then each member's tasks and pull requests.
 func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (tree, error) {
@@ -350,15 +340,2 @@ func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (t
 	}
-	for _, r := range coordinationChildren(t.members, ps.tasks) {
-		repo, ok := ps.servedName(r.repo)
-		switch {
-		case !ok:
-			t.unserved++
-		case len(t.members) >= MaxMembers:
-			t.truncated++
-		default:
-			if m, ok := p.child(ctx, ps, repo, r.issue, pr.Status.Members); ok {
-				t.members = append(t.members, m)
-			}
-		}
-	}
 	linked := map[key][]v1alpha1.ProjectPullRequest{}
@@ -374,37 +351,2 @@ func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (t
 
-// child is a coordination child's issue as a member row. GitHub does not list it under the
-// umbrella, so it costs one read, made again at most every LinkedPRFloor; a read that fails or
-// is over the pass's bound keeps the last known row.
-func (p *Poller) child(ctx context.Context, ps *pass, repo string, issue int, previous []v1alpha1.ProjectMember) (v1alpha1.ProjectMember, bool) {
-	k := keyOf(repo, issue)
-	if r, ok := ps.extra[k]; ok {
-		return r.member, true
-	}
-	last, known := p.extra[k]
-	if known && ps.now.Sub(last.at) < LinkedPRFloor {
-		ps.extra[k] = last
-		return last.member, true
-	}
-	if !known {
-		last.member, known = find(previous, k)
-	}
-	f, ok := p.Forges(repo)
-	if !ok || ps.reads >= maxReadsPerPass {
-		return last.member, known
-	}
-	ps.reads++
-	iss, err := f.Issue(ctx, issue)
-	if err != nil {
-		ps.failed++
-		if known {
-			ps.extra[k] = issueRead{at: ps.now, member: last.member}
-		}
-		return last.member, known
-	}
-	m := v1alpha1.ProjectMember{Repository: repo, Issue: int32(issue), //nolint:gosec // a Task's issue number, GitHub's int32
-		Title: clip(iss.Title, maxTitle), URL: link(iss.URL), State: state(iss.State), StateReason: clip(iss.StateReason, maxStateReason)}
-	ps.extra[k] = issueRead{at: ps.now, member: m}
-	return m, true
-}
-
 // linkedFor is the linked pull requests of a member no task works on. They are read again when
````

- [ ] **Step 5: Take it out of the metrics, the ledger, the reasons and the traces**

````diff
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -353,3 +353,2 @@ type Set struct {
 	routineUSD         metric.Float64Counter
-	coord              coordination
 	timings            timingsInstruments
@@ -889,4 +888,2 @@ func New(meter metric.Meter, tasks client.Reader, ns string, leader func() bool)
 	check(err)
-	s.coord, err = newCoordination(meter)
-	check(err)
 	check(s.registerTimings(meter))
@@ -924,12 +921,2 @@ func registerCollected(meter metric.Meter, r client.Reader, ns string, leader fu
 	}
-	alloc, err := meter.Int64ObservableGauge("agent_factory_coordination_allocated_micro_usd",
-		metric.WithDescription("Micro-USD the live, confirmed coordination families allocate, by primary and kind: planning, child, integration (v4 MR8)."))
-	if err != nil {
-		return err
-	}
-	recovery, err := meter.Float64ObservableGauge("agent_factory_coordination_recovery_age_seconds",
-		metric.WithDescription("Seconds the oldest recovery proposal standing on a live coordination parent has stood, by primary (v4 RecoveryRequired)."))
-	if err != nil {
-		return err
-	}
 	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
@@ -953,26 +940,2 @@ func registerCollected(meter metric.Meter, r client.Reader, ns string, leader fu
 			}
-			allocated := map[[2]string]int64{}
-			for i := range l.Items {
-				if pl, ch, in, ok := coordinationAllocations(&l.Items[i]); ok {
-					r := repo(l.Items[i].Spec.Repository)
-					allocated[[2]string{r, "planning"}] += pl
-					allocated[[2]string{r, "child"}] += ch
-					allocated[[2]string{r, "integration"}] += in
-				}
-			}
-			for k, v := range allocated {
-				o.ObserveInt64(alloc, v, metric.WithAttributes(attribute.String("repository", k[0]), attribute.String("kind", k[1])))
-			}
-			oldest := map[string]time.Time{}
-			for i := range l.Items {
-				if at, ok := standingRecovery(&l.Items[i]); ok {
-					r := repo(l.Items[i].Spec.Repository)
-					if o, seen := oldest[r]; !seen || at.Before(o) {
-						oldest[r] = at
-					}
-				}
-			}
-			for r, at := range oldest {
-				o.ObserveFloat64(recovery, max(time.Since(at), 0).Seconds(), metric.WithAttributes(attribute.String("repository", r)))
-			}
 			for _, t := range l.Items {
@@ -992,3 +955,3 @@ func registerCollected(meter metric.Meter, r client.Reader, ns string, leader fu
 		return nil
-	}, tasks, stop, phase, alloc, recovery)
+	}, tasks, stop, phase)
 	return err
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -128,4 +128,2 @@ type Fake struct {
 	repoInfoErr      error
-	perms            map[string]string // Permission's answer by lower-case login; absent is "none"
-	permErr          error
 	edits            map[string][]forge.ContentEdit    // ContentEdits' answer by node id; absent is never edited
@@ -2119,32 +2117,2 @@ func (f *Fake) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
 
-// SetPermission sets login's permission on the repository.
-func (f *Fake) SetPermission(login, permission string) {
-	f.mu.Lock()
-	defer f.mu.Unlock()
-	if f.perms == nil {
-		f.perms = map[string]string{}
-	}
-	f.perms[strings.ToLower(login)] = permission
-}
-
-// FailPermission makes Permission fail with err; nil restores the answer.
-func (f *Fake) FailPermission(err error) {
-	f.mu.Lock()
-	defer f.mu.Unlock()
-	f.permErr = err
-}
-
-// Permission implements the forge's Permission: "none" for a login never set.
-func (f *Fake) Permission(_ context.Context, login string) (string, error) {
-	f.mu.Lock()
-	defer f.mu.Unlock()
-	if f.permErr != nil {
-		return "", f.permErr
-	}
-	if p, ok := f.perms[strings.ToLower(login)]; ok {
-		return p, nil
-	}
-	return "none", nil
-}
-
 // ClosedBy implements evidence.AuditSource.
--- a/internal/factory/hardeningreport/report.go
+++ b/internal/factory/hardeningreport/report.go
@@ -3,4 +3,4 @@
 // Package hardeningreport reports each repository's hardening readiness (H5, HR41): a gauge every
-// five minutes and one log line per change. It reports; it never decides: the coordination gate
-// and every other reader compute their own answer afresh, so the gauge is never read as one.
+// five minutes and one log line per change. It reports; it never decides: every other reader
+// computes its own answer afresh, so the gauge is never read as one.
 package hardeningreport
--- a/internal/factory/ledger/settled.go
+++ b/internal/factory/ledger/settled.go
@@ -66,21 +66,7 @@ func AddSettled(cm *corev1.ConfigMap, inc map[string]int64) error {
 
-// SettledByRun sums settled.<runId> over every day ledger in ns: what the meters have charged each
-// run so far, the floor a meter that first sees a run starts it from (TC6). The pruner bounds the
-// sum to the retained days. c must list ConfigMaps live: the factory's cache sees the stop object
-// only. One entry that does not parse fails the whole read: a meter must not guess what was charged.
-func SettledByRun(ctx context.Context, c client.Reader, ns string) (map[string]int64, error) {
-	days, err := SettledByRunDay(ctx, c, ns)
-	if err != nil {
-		return nil, err
-	}
-	out := map[string]int64{}
-	for id, by := range days {
-		for _, n := range by {
-			out[id] += n
-		}
-	}
-	return out, nil
-}
-
-// SettledByRunDay is SettledByRun's read by UTC day: each run's settled entries, day by day.
+// SettledByRunDay reads settled.<runId> over every day ledger in ns, by UTC day: what the meters
+// have charged each run so far, the floor a meter that first sees a run starts it from (TC6). The
+// pruner bounds it to the retained days. c must list ConfigMaps live: the factory's cache sees the
+// stop object only. One entry that does not parse fails the whole read: a meter must not guess what
+// was charged.
 func SettledByRunDay(ctx context.Context, c client.Reader, ns string) (map[string]map[string]int64, error) {
@@ -109,25 +95 @@ func SettledByRunDay(ctx context.Context, c client.Reader, ns string) (map[strin
 }
-
-// ReservedByRun sums each run's outstanding reserved.<runId>.maxMicroUSD over every retained day
-// ledger in ns: what admission still holds for it. Read-only; c must list ConfigMaps live. One entry
-// that does not decode fails the whole read, as SettledByRun does.
-func ReservedByRun(ctx context.Context, c client.Reader, ns string) (map[string]int64, error) {
-	var cms corev1.ConfigMapList
-	if err := c.List(ctx, &cms, client.InNamespace(ns)); err != nil {
-		return nil, fmt.Errorf("ledger: list the day ledgers: %w", err)
-	}
-	out := map[string]int64{}
-	for i := range cms.Items {
-		if _, ok := Day(cms.Items[i].Name, Prefix); !ok {
-			continue
-		}
-		rs, err := ledgerReservations(&cms.Items[i])
-		if err != nil {
-			return nil, err
-		}
-		for id, r := range rs {
-			out[id] += r.MaxMicroUSD
-		}
-	}
-	return out, nil
-}
--- a/internal/factory/stages/report.go
+++ b/internal/factory/stages/report.go
@@ -375,3 +375,3 @@ func isMerged(t *v1alpha1.Task) bool {
 	}
-	return t.Status.Phase == v1alpha1.PhaseDone && t.Status.Reason != "integration_failed"
+	return t.Status.Phase == v1alpha1.PhaseDone
 }
--- a/internal/factory/taskid/taskid.go
+++ b/internal/factory/taskid/taskid.go
@@ -97,14 +97 @@ func RunloreRoutineKey(repo, name, alert, resourceRef string) string {
 }
-
-// CoordinationChildKey keys one generation of a coordination child (v4 MR2): one Task per parent,
-// child, plan version and generation, whatever replays. Generation 1 is a child's first.
-func CoordinationChildKey(parent, childID string, version, generation int) string {
-	return fmt.Sprintf("coordination:%s/%s:v%d:gen%d", parent, childID, version, generation)
-}
-
-// CoordinationIntegrationKey keys one integration attempt of a coordination parent (v4 MR10): its
-// purpose, the hash of its immutable manifest and its attempt number, so another subject byte is
-// another Task and a replay of the same attempt creates nothing twice.
-func CoordinationIntegrationKey(parent, purpose, manifestHash string, attempt int) string {
-	return fmt.Sprintf("coordination:%s/integration:%s:%s:a%d", parent, purpose, manifestHash, attempt)
-}
--- a/internal/factory/tracing/tracing.go
+++ b/internal/factory/tracing/tracing.go
@@ -7,5 +7,3 @@
 // restart or a new leader loses nothing. The span carries ids, the tier, the phase and a reason
-// code only, never issue text: it enters the trace router with no allowlist (O-1 M3). A
-// coordination parent's adds its plan version, a plan hash prefix and links to its family's root
-// spans, never plan text or artifact bytes.
+// code only, never issue text: it enters the trace router with no allowlist (O-1 M3).
 package tracing
@@ -57,4 +55,2 @@ type Task struct {
 	Start, End                                            time.Time
-	// Coordination is a coordination parent's own data (v4 observability); nil for any other task.
-	Coordination *Coordination
 	// SteeringFallback is true when triage fell back to the last valid steering blob (D6d).
@@ -63,44 +59,2 @@ type Task struct {
 
-// Coordination is what a coordination parent's span adds: its plan version, a prefix of its plan
-// hash, and links to its children's and integration Tasks' root spans. Never plan text, artifact
-// bytes or acceptance: the span enters the trace router with no allowlist (O-1 M3).
-type Coordination struct {
-	PlanVersion int32
-	PlanHash    string
-	Links       []Link
-}
-
-// Link is another task's root span, by its minted ids.
-type Link struct{ TraceID, SpanID string }
-
-// maxLinks bounds a parent's links: two children and their bounded integration attempts.
-const maxLinks = 18
-
-// hashRE is a plan hash; hashPrefix is how much of it a span carries, enough to tell versions apart.
-var hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
-
-const hashPrefix = 12
-
-// coordinationSpan is c's attributes and links; a hash or an id that is not one is dropped.
-func coordinationSpan(c *Coordination) ([]attribute.KeyValue, []trace.Link) {
-	if c == nil {
-		return nil, nil
-	}
-	attrs := []attribute.KeyValue{attribute.Int64("agent.coordination.plan_version", int64(c.PlanVersion))}
-	if hashRE.MatchString(c.PlanHash) {
-		attrs = append(attrs, attribute.String("agent.coordination.plan_hash_prefix", c.PlanHash[:hashPrefix]))
-	}
-	var links []trace.Link
-	for _, l := range c.Links {
-		tid, terr := trace.TraceIDFromHex(l.TraceID)
-		sid, serr := trace.SpanIDFromHex(l.SpanID)
-		if terr != nil || serr != nil || len(links) == maxLinks {
-			continue
-		}
-		links = append(links, trace.Link{SpanContext: trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid,
-			TraceFlags: trace.FlagsSampled, Remote: true})})
-	}
-	return attrs, links
-}
-
 // Sink exports finished task spans; the reconciler holds nil when tracing is off.
@@ -187,3 +141,2 @@ func record(tid trace.TraceID, sid trace.SpanID, t Task) (sdktrace.ReadOnlySpan,
 		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "agent-factory"))))
-	cattrs, links := coordinationSpan(t.Coordination)
 	attrs := []attribute.KeyValue{
@@ -201,3 +154,3 @@ func record(tid trace.TraceID, sid trace.SpanID, t Task) (sdktrace.ReadOnlySpan,
 	_, span := tp.Tracer("agent-factory").Start(context.Background(), "task", trace.WithTimestamp(t.Start),
-		trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(attrs...), trace.WithAttributes(cattrs...), trace.WithLinks(links...))
+		trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(attrs...))
 	span.End(trace.WithTimestamp(t.End))
````

In the table of reasons most lines only move: `gofmt` aligns them again when the longest names go.

````diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -24,66 +24,61 @@ type Words struct {
 var table = map[string]Words{
-	"Disrupted":                   {Short: "the sandbox's node was reclaimed or dra…", Long: "the sandbox's node was reclaimed or drained", Next: ""},
-	"PodFailed":                   {Short: "the sandbox failed on its own", Long: "the sandbox failed on its own", Next: ""},
-	"PodLost":                     {Short: "the sandbox was lost (deleted, or its n…", Long: "the sandbox was lost (deleted, or its node disappeared)", Next: ""},
-	"SandboxUnavailable":          {Short: "no sandbox node came up in time", Long: "no node of the sandbox class came up in time (the sandbox pool did not scale up, or its node did not start)", Next: "an operator checks the sandbox node pool and the cluster autoscaler's events, then comments `/factory retry`"},
-	"adopt_ref_invalid":           {Short: "the adopted branch name is invalid", Long: "the adopted pull request's reference could not be read, so it was not adopted", Next: ""},
-	"adopted_head_moved":          {Short: "the adopted branch moved", Long: "its author pushed a new head after the shadow decision, so it is decided again", Next: ""},
-	"adoption_unread":             {Short: "the adopted pull request is unreadable", Long: "who authored its commits and pushed its branch could not be read", Next: ""},
-	"agent_error":                 {Short: "the agent stopped on an error", Long: "the agent stopped on an error", Next: ""},
-	"agent_finished":              {Short: "the agent finished its work", Long: "the agent finished its work", Next: ""},
-	"agent_stuck":                 {Short: "the agent said it was stuck", Long: "the agent reported that it was stuck", Next: ""},
-	"approval_required":           {Short: "a maintainer approves this change", Long: "it changes a file its policy asks a maintainer to approve", Next: ""},
-	"approval_settling":           {Short: "an approval waits for GitHub's records", Long: "a maintainer approved the head less than two minutes ago, and GitHub records a push a little after it lands", Next: "nothing to do: the pull request merges about two minutes after the approval"},
-	"approval_stale":              {Short: "the approval is of an older head", Long: "a maintainer's approval is of an older head: approve the current one", Next: ""},
-	"approved_early":              {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
-	"audit_pending":               {Short: "an audit of this policy waits for you", Long: "its policy waits for a maintainer's answer on an earlier pull request it asked about", Next: ""},
-	"audit_sample":                {Short: "one in a few is yours to judge", Long: "its policy would have merged it, and Maku asks a maintainer about one in a few", Next: ""},
-	"auto_merge_cap":              {Short: "today's auto-merge cap is reached", Long: "today's auto-merge cap is reached", Next: ""},
-	"base_not_main":               {Short: "the pull request does not target main, …", Long: "the pull request does not target main, so the factory does not gate or merge it", Next: ""},
-	"branch_not_allowed":          {Short: "the branch is not allowed", Long: "its branch is not one the class adopts", Next: ""},
-	"budget-family":               {Short: "the task family is out of budget", Long: "the cap of the task and its parts has no room left for another part's run", Next: ""},
-	"budget-fleet":                {Short: "the agent fleet's daily token budget is…", Long: "the agent fleet's daily token budget is spent", Next: ""},
-	"budget-person":               {Short: "the daily budget in dollars of the pers…", Long: "the daily budget in dollars of the person its next run is charged to is spent", Next: "wait for the reset at 00:00 UTC, or ask a maintainer to start it on their own budget"},
-	"budget-principal":            {Short: "the factory's daily budget in dollars i…", Long: "the factory's daily budget in dollars is spent", Next: ""},
-	"budget-run":                  {Short: "the run spent its budget", Long: "the run spent its budget", Next: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue"},
-	"budget-task":                 {Short: "too little task budget left for a run", Long: "what is left of the task's budget, in tokens or dollars, is less than a whole run needs", Next: "split the issue into smaller ones, or start it again with a workflow whose budget is larger"},
-	"budget-upkeep":               {Short: "the upkeep daily budget is spent", Long: "the upkeep routines' daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
-	"budget_calls":                {Short: "the scoper hit its tool-call limit", Long: "the scoper reached its tool-call limit before handing off", Next: ""},
-	"cancelled":                   {Short: "its owner or a maintainer cancelled it …", Long: "its owner or a maintainer cancelled it from its room", Next: ""},
-	"changes_requested":           {Short: "changes were requested", Long: "a reviewer requested changes, and the factory does not merge over them", Next: "the agent revises after a Request changes review; to merge it as it stands, the reviewer approves; if that merges nothing, a maintainer merges it by hand"},
-	"checks_truncated":            {Short: "the pull request's check rollup was tru…", Long: "the pull request's check rollup was truncated, so not every check could be read", Next: ""},
-	"child_dropped":               {Short: "a part was dropped", Long: "a part of the split was dropped, or its merge was reverted", Next: "a maintainer goes on without it (`/factory retry`), or drops the task from its room"},
-	"children_merged":             {Short: "its parts merged", Long: "the split's parts merged", Next: ""},
-	"ci_cancelled":                {Short: "a check was cancelled", Long: "a required check was cancelled and re-running it did not settle it", Next: "re-run the cancelled check on the pull request in GitHub"},
-	"ci_pending":                  {Short: "CI is running", Long: "CI has not finished", Next: "nothing to do: the task goes on when CI finishes"},
-	"ci_red":                      {Short: "CI is red", Long: "CI stayed red after the fix runs", Next: "read the failing check on the pull request; if the request was wrong, fix the issue, then a maintainer comments `/factory retry`"},
-	"ci_wait_expired":             {Short: "CI took too long", Long: "a check it waits on never reported in time: within merge.awaitingCIFor, or 30 minutes for a policy in shadow", Next: ""},
-	"class_mismatch":              {Short: "does not match the policy's diff shape", Long: "the diff is not the class the triage predicted", Next: ""},
-	"class_paused":                {Short: "auto-merge under this policy is paused", Long: "auto-merge under this policy is paused after a revert, a follow-up fix or a regression in its recent merges", Next: ""},
-	"class_unarmed":               {Short: "a maintainer merges this policy", Long: "the factory does not merge under this policy: a maintainer reviews and merges it", Next: ""},
-	"closes_parent":               {Short: "it would close the parent issue", Long: "it would close the parent issue, which only the last part may", Next: ""},
-	"committed_no_pr":             {Short: "committed, never pushed: work lost", Long: "the agent committed but never pushed, so its work was lost with the sandbox and no pull request was opened", Next: ""},
-	"contract_check_not_run":      {Short: "the contract check did not run to a pas…", Long: "the contract check did not run to a passing conclusion (skipped or neutral)", Next: ""},
-	"contract_check_unset":        {Short: "the contract has no check to prove it", Long: "the task has a test contract but the repository no longer names merge.contractCheck", Next: ""},
-	"contract_disputed":           {Short: "the tests are disputed", Long: "the implementer says the tester's tests are wrong; a maintainer decides", Next: ""},
-	"contract_invalid":            {Short: "the tester's branch is not valid", Long: "the tester's branch was not the tester's alone, or its contract commit was malformed", Next: ""},
-	"contract_modified":           {Short: "the pull request changes the tests", Long: "the pull request changes a test the tester wrote as the task's contract", Next: ""},
-	"contract_push_unrecorded":    {Short: "waiting for GitHub to see the tests", Long: "GitHub has not yet recorded the tester's push", Next: "nothing to do: the task goes on when GitHub answers"},
-	"contract_too_large":          {Short: "the contract is too big to record", Long: "the tester's contract names more files or test ids than a task records, or one of them is too long", Next: ""},
-	"contract_unread":             {Short: "reading the changes to the tests", Long: "the factory has not yet read which files changed since the test contract", Next: "nothing to do: the task goes on when GitHub answers"},
-	"coordination_lineage":        {Short: "this coordination child carries another…", Long: "this coordination child carries another lineage than its plan's", Next: ""},
-	"coordination_parent":         {Short: "this is a coordination parent's issue: …", Long: "this is a coordination parent's issue: it coordinates its children and never becomes a work task", Next: ""},
-	"coordination_parent_missing": {Short: "this coordination child's parent is not…", Long: "this coordination child's parent is not a filed coordination", Next: ""},
-	"coordination_scope_changed":  {Short: "this coordination child's issue no long…", Long: "this coordination child's issue no longer matches its confirmed plan: a change comes through a plan revision its maintainer authorizes again", Next: ""},
-	"cross_repository_lineage":    {Short: "this coordination child's task, room, i…", Long: "this coordination child's task, room, issue and plan do not name one repository", Next: ""},
-	"daily_task_cap":              {Short: "the factory has reached its daily task …", Long: "the factory has reached its daily task cap", Next: ""},
-	"deadline":                    {Short: "the run hit its time limit", Long: "the run hit its wall-clock limit", Next: "split the issue, or start it again on a workflow whose run is longer (`runMinutes`)"},
-	"deleted":                     {Short: "the run's claim was deleted", Long: "the run's claim was deleted", Next: ""},
-	"dependency_dropped":          {Short: "an issue it waited for was dropped", Long: "an issue this task waited for was closed as not planned, or Maku cannot find it any more", Next: "a maintainer starts the task anyway (`/factory retry`), or drops it from its room"},
-	"diff_unreadable":             {Short: "a changed file could not be read, so th…", Long: "a changed file could not be read, so the gate cannot prove the diff", Next: "a maintainer inspects the unreadable file and merges by hand"},
-	"diff_unrecorded":             {Short: "the recorded diff is unavailable", Long: "the pull request's immutable diff or original oracle findings were not recorded, so a backtest cannot re-decide it", Next: "inspect the pull request directly; unknown is not unchanged"},
-	"discarded":                   {Short: "its owner or a maintainer discarded it …", Long: "its owner or a maintainer discarded it, or a task it waited behind, from its room: its pull request is closed, its branch deleted, and this issue closed as not planned (a GitHub App cannot delete an issue; a repository admin can)", Next: ""},
-	"draft_mode_mismatch":         {Short: "opened ready instead of as a draft", Long: "this draft-mode routine opened a ready pull request instead of a draft, so a maintainer reviews and merges it", Next: "a maintainer reviews the pull request and merges or closes it"},
-	"draft_pr":                    {Short: "waiting on Ready for review", Long: "this pull request is a draft: the factory waits until a maintainer marks it Ready for review", Next: "a maintainer clicks Ready for review when the draft is ready for the merge gate"},
-	"edited_after_label":          {Short: "the issue was edited after it was label…", Long: "the issue was edited after it was labelled", Next: "label the issue `factory/ready` again: the task reads the issue as it is then"},
+	"Disrupted":                {Short: "the sandbox's node was reclaimed or dra…", Long: "the sandbox's node was reclaimed or drained", Next: ""},
+	"PodFailed":                {Short: "the sandbox failed on its own", Long: "the sandbox failed on its own", Next: ""},
+	"PodLost":                  {Short: "the sandbox was lost (deleted, or its n…", Long: "the sandbox was lost (deleted, or its node disappeared)", Next: ""},
+	"SandboxUnavailable":       {Short: "no sandbox node came up in time", Long: "no node of the sandbox class came up in time (the sandbox pool did not scale up, or its node did not start)", Next: "an operator checks the sandbox node pool and the cluster autoscaler's events, then comments `/factory retry`"},
+	"adopt_ref_invalid":        {Short: "the adopted branch name is invalid", Long: "the adopted pull request's reference could not be read, so it was not adopted", Next: ""},
+	"adopted_head_moved":       {Short: "the adopted branch moved", Long: "its author pushed a new head after the shadow decision, so it is decided again", Next: ""},
+	"adoption_unread":          {Short: "the adopted pull request is unreadable", Long: "who authored its commits and pushed its branch could not be read", Next: ""},
+	"agent_error":              {Short: "the agent stopped on an error", Long: "the agent stopped on an error", Next: ""},
+	"agent_finished":           {Short: "the agent finished its work", Long: "the agent finished its work", Next: ""},
+	"agent_stuck":              {Short: "the agent said it was stuck", Long: "the agent reported that it was stuck", Next: ""},
+	"approval_required":        {Short: "a maintainer approves this change", Long: "it changes a file its policy asks a maintainer to approve", Next: ""},
+	"approval_settling":        {Short: "an approval waits for GitHub's records", Long: "a maintainer approved the head less than two minutes ago, and GitHub records a push a little after it lands", Next: "nothing to do: the pull request merges about two minutes after the approval"},
+	"approval_stale":           {Short: "the approval is of an older head", Long: "a maintainer's approval is of an older head: approve the current one", Next: ""},
+	"approved_early":           {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
+	"audit_pending":            {Short: "an audit of this policy waits for you", Long: "its policy waits for a maintainer's answer on an earlier pull request it asked about", Next: ""},
+	"audit_sample":             {Short: "one in a few is yours to judge", Long: "its policy would have merged it, and Maku asks a maintainer about one in a few", Next: ""},
+	"auto_merge_cap":           {Short: "today's auto-merge cap is reached", Long: "today's auto-merge cap is reached", Next: ""},
+	"base_not_main":            {Short: "the pull request does not target main, …", Long: "the pull request does not target main, so the factory does not gate or merge it", Next: ""},
+	"branch_not_allowed":       {Short: "the branch is not allowed", Long: "its branch is not one the class adopts", Next: ""},
+	"budget-family":            {Short: "the task family is out of budget", Long: "the cap of the task and its parts has no room left for another part's run", Next: ""},
+	"budget-fleet":             {Short: "the agent fleet's daily token budget is…", Long: "the agent fleet's daily token budget is spent", Next: ""},
+	"budget-person":            {Short: "the daily budget in dollars of the pers…", Long: "the daily budget in dollars of the person its next run is charged to is spent", Next: "wait for the reset at 00:00 UTC, or ask a maintainer to start it on their own budget"},
+	"budget-principal":         {Short: "the factory's daily budget in dollars i…", Long: "the factory's daily budget in dollars is spent", Next: ""},
+	"budget-run":               {Short: "the run spent its budget", Long: "the run spent its budget", Next: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue"},
+	"budget-task":              {Short: "too little task budget left for a run", Long: "what is left of the task's budget, in tokens or dollars, is less than a whole run needs", Next: "split the issue into smaller ones, or start it again with a workflow whose budget is larger"},
+	"budget-upkeep":            {Short: "the upkeep daily budget is spent", Long: "the upkeep routines' daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
+	"budget_calls":             {Short: "the scoper hit its tool-call limit", Long: "the scoper reached its tool-call limit before handing off", Next: ""},
+	"cancelled":                {Short: "its owner or a maintainer cancelled it …", Long: "its owner or a maintainer cancelled it from its room", Next: ""},
+	"changes_requested":        {Short: "changes were requested", Long: "a reviewer requested changes, and the factory does not merge over them", Next: "the agent revises after a Request changes review; to merge it as it stands, the reviewer approves; if that merges nothing, a maintainer merges it by hand"},
+	"checks_truncated":         {Short: "the pull request's check rollup was tru…", Long: "the pull request's check rollup was truncated, so not every check could be read", Next: ""},
+	"child_dropped":            {Short: "a part was dropped", Long: "a part of the split was dropped, or its merge was reverted", Next: "a maintainer goes on without it (`/factory retry`), or drops the task from its room"},
+	"children_merged":          {Short: "its parts merged", Long: "the split's parts merged", Next: ""},
+	"ci_cancelled":             {Short: "a check was cancelled", Long: "a required check was cancelled and re-running it did not settle it", Next: "re-run the cancelled check on the pull request in GitHub"},
+	"ci_pending":               {Short: "CI is running", Long: "CI has not finished", Next: "nothing to do: the task goes on when CI finishes"},
+	"ci_red":                   {Short: "CI is red", Long: "CI stayed red after the fix runs", Next: "read the failing check on the pull request; if the request was wrong, fix the issue, then a maintainer comments `/factory retry`"},
+	"ci_wait_expired":          {Short: "CI took too long", Long: "a check it waits on never reported in time: within merge.awaitingCIFor, or 30 minutes for a policy in shadow", Next: ""},
+	"class_mismatch":           {Short: "does not match the policy's diff shape", Long: "the diff is not the class the triage predicted", Next: ""},
+	"class_paused":             {Short: "auto-merge under this policy is paused", Long: "auto-merge under this policy is paused after a revert, a follow-up fix or a regression in its recent merges", Next: ""},
+	"class_unarmed":            {Short: "a maintainer merges this policy", Long: "the factory does not merge under this policy: a maintainer reviews and merges it", Next: ""},
+	"closes_parent":            {Short: "it would close the parent issue", Long: "it would close the parent issue, which only the last part may", Next: ""},
+	"committed_no_pr":          {Short: "committed, never pushed: work lost", Long: "the agent committed but never pushed, so its work was lost with the sandbox and no pull request was opened", Next: ""},
+	"contract_check_not_run":   {Short: "the contract check did not run to a pas…", Long: "the contract check did not run to a passing conclusion (skipped or neutral)", Next: ""},
+	"contract_check_unset":     {Short: "the contract has no check to prove it", Long: "the task has a test contract but the repository no longer names merge.contractCheck", Next: ""},
+	"contract_disputed":        {Short: "the tests are disputed", Long: "the implementer says the tester's tests are wrong; a maintainer decides", Next: ""},
+	"contract_invalid":         {Short: "the tester's branch is not valid", Long: "the tester's branch was not the tester's alone, or its contract commit was malformed", Next: ""},
+	"contract_modified":        {Short: "the pull request changes the tests", Long: "the pull request changes a test the tester wrote as the task's contract", Next: ""},
+	"contract_push_unrecorded": {Short: "waiting for GitHub to see the tests", Long: "GitHub has not yet recorded the tester's push", Next: "nothing to do: the task goes on when GitHub answers"},
+	"contract_too_large":       {Short: "the contract is too big to record", Long: "the tester's contract names more files or test ids than a task records, or one of them is too long", Next: ""},
+	"contract_unread":          {Short: "reading the changes to the tests", Long: "the factory has not yet read which files changed since the test contract", Next: "nothing to do: the task goes on when GitHub answers"},
+	"daily_task_cap":           {Short: "the factory has reached its daily task …", Long: "the factory has reached its daily task cap", Next: ""},
+	"deadline":                 {Short: "the run hit its time limit", Long: "the run hit its wall-clock limit", Next: "split the issue, or start it again on a workflow whose run is longer (`runMinutes`)"},
+	"deleted":                  {Short: "the run's claim was deleted", Long: "the run's claim was deleted", Next: ""},
+	"dependency_dropped":       {Short: "an issue it waited for was dropped", Long: "an issue this task waited for was closed as not planned, or Maku cannot find it any more", Next: "a maintainer starts the task anyway (`/factory retry`), or drops it from its room"},
+	"diff_unreadable":          {Short: "a changed file could not be read, so th…", Long: "a changed file could not be read, so the gate cannot prove the diff", Next: "a maintainer inspects the unreadable file and merges by hand"},
+	"diff_unrecorded":          {Short: "the recorded diff is unavailable", Long: "the pull request's immutable diff or original oracle findings were not recorded, so a backtest cannot re-decide it", Next: "inspect the pull request directly; unknown is not unchanged"},
+	"discarded":                {Short: "its owner or a maintainer discarded it …", Long: "its owner or a maintainer discarded it, or a task it waited behind, from its room: its pull request is closed, its branch deleted, and this issue closed as not planned (a GitHub App cannot delete an issue; a repository admin can)", Next: ""},
+	"draft_mode_mismatch":      {Short: "opened ready instead of as a draft", Long: "this draft-mode routine opened a ready pull request instead of a draft, so a maintainer reviews and merges it", Next: "a maintainer reviews the pull request and merges or closes it"},
+	"draft_pr":                 {Short: "waiting on Ready for review", Long: "this pull request is a draft: the factory waits until a maintainer marks it Ready for review", Next: "a maintainer clicks Ready for review when the draft is ready for the merge gate"},
+	"edited_after_label":       {Short: "the issue was edited after it was label…", Long: "the issue was edited after it was labelled", Next: "label the issue `factory/ready` again: the task reads the issue as it is then"},
 	"skill_request_invalid": {Short: "the skill request does not parse",
````

- [ ] **Step 6: Take it out of the envelope and the start-up**

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -49,3 +49,2 @@ import (
 	"github.com/Smana/maku/internal/factory/configsource"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/factory/decision"
@@ -781,5 +780,4 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	// Hardening H5 (HR41): readiness, computed afresh on every read, from the live settings, the
-	// minter's role table and the broker's drills. The API and the Evidence page show it, the leader
-	// reports it every five minutes, and coordination's execute admission asks it with class
-	// authority (v4 MR16).
+	// minter's role table and the broker's drills. The API and the Evidence page show it, and the
+	// leader reports it every five minutes.
 	readiness := hardeningEvaluator(live.Current, tableGrants(live.Current, minter.Roles), broker, time.Now)
@@ -795,18 +793,2 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	}
-	// Each repository's checks and filing go through that repository's own App connection.
-	coord := &coordination.Service{Client: ledgers, Namespace: ns, Cfg: live, Prerequisites: coordinationPrerequisites(live, readiness),
-		Now: time.Now, Metrics: m,
-		Checks: coordination.GitHubChecks{Forges: func(repo string) coordination.CheckForge {
-			if c, ok := conns.get(repo); ok && c.gh != nil {
-				return c.gh
-			}
-			return nil // a nil interface, never a typed-nil *forge.GitHub
-		}},
-		Forges: func(repo string) coordination.IssueForge {
-			if c, ok := conns.get(repo); ok && c.gh != nil {
-				return c.gh
-			}
-			return nil
-		}}
-	apiSrv.Coordination, rec.Coordination = coord, coord // the manager has not started: rec reads it from its first pass
 	// Stage 6 (merge policy): each repository's promotion evidence, through its own App connection.
--- a/internal/app/factory_readiness.go
+++ b/internal/app/factory_readiness.go
@@ -9,3 +9,2 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/factory/hardeningreport"
@@ -37,7 +36 @@ func readinessReporter(live func() *config.Config, r hardening.Readiness, m hard
 }
-
-// coordinationPrerequisites is execute's capability gate (v4 MR16, HR41): the live config's class
-// authority composed with hardening readiness, both asked afresh at every admission.
-func coordinationPrerequisites(live config.Source, r hardening.Readiness) coordination.Prerequisites {
-	return coordination.Prerequisites{Classes: coordination.ConfigAuthority{Cfg: live}, Hardening: r}
-}
--- a/internal/bridgeapi/allow.go
+++ b/internal/bridgeapi/allow.go
@@ -80,3 +80,3 @@ func bridgePayload(t envelope.Type, redacted json.RawMessage, runID string) (jso
 		// Reconstruct a clean chat payload so a bridge can never inject verdict, output, input,
-		// integration, evidence or arbitrary addressing fields. Only the run's own self-addressed
+		// evidence or arbitrary addressing fields. Only the run's own self-addressed
 		// brief (bridge.Map for source=="user") keeps To.
--- a/internal/envelope/output_read.go
+++ b/internal/envelope/output_read.go
@@ -12,5 +12,5 @@ const FactoryActor = "system:factory"
 // record only when the broker's stamp vouches for it, and the record passes Validate. A request
-// counts only from the run's own agent actor ("agent:"+runID) by the client origin, as
-// integration_result reads; an answer, a shadow or a wait only from FactoryActor, exactly, by the client
-// origin. Anything else in the room, however its payload is shaped, is not an output.
+// counts only from the run's own agent actor ("agent:"+runID) by the client origin; an answer, a
+// shadow or a wait only from FactoryActor, exactly, by the client origin. Anything else in the
+// room, however its payload is shaped, is not an output.
 func ReadOutput(e Event, runID string) (MessageKind, OutputRecord, bool) {
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -33,6 +33,2 @@ const (
 	KindChecksResult MessageKind = "checks_result"
-	// KindIntegrationResult is a coordination integration run's one typed outcome (v4 MR10):
-	// Integration carries it. Only the factory reads it, and only from the broker-stamped run it
-	// started; Text is never part of the result.
-	KindIntegrationResult MessageKind = "integration_result"
 	// KindTaskAmended is a human's change to the task (chat v5 §4.4, SI9): the broker's amend route
@@ -105,4 +101,2 @@ type MessagePayload struct {
 	ChecksResult *ChecksResult `json:"checksResult,omitempty"`
-	// Integration is an integration_result's outcome (v4 MR10).
-	Integration *IntegrationResult `json:"integration,omitempty"`
 	// Output is a safe-output event's record (hardening UH4).
@@ -408,42 +402,2 @@ func isBlankLineAfter(text string, pos int) bool {
 
-// The integration states, as the Task CRD's status.result enumerates them. A run reports only a
-// terminal one.
-const (
-	IntegrationPending = "pending"
-	IntegrationPassed  = "passed"
-	IntegrationFailed  = "failed"
-)
-
-// IntegrationStates are the values IntegrationResult.State may hold on the Task.
-func IntegrationStates() []string {
-	return []string{IntegrationPending, IntegrationPassed, IntegrationFailed}
-}
-
-// IntegrationResult mirrors the Task CRD's status.result field for field: this package imports no
-// Kubernetes types, as it mirrors TaskScope, and the reconciler asserts the two agree.
-type IntegrationResult struct {
-	State        string `json:"state"`
-	Reason       string `json:"reason,omitempty"`
-	ManifestHash string `json:"manifestHash,omitempty"`
-}
-
-var (
-	integrationReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
-	manifestHash      = regexp.MustCompile(`^[0-9a-f]{64}$`)
-)
-
-// Validate refuses a result that is not passed or failed with a bounded snake_case reason and the
-// exact 64-hex manifest hash: no prose ever becomes a result.
-func (r IntegrationResult) Validate() error {
-	switch {
-	case r.State != IntegrationPassed && r.State != IntegrationFailed:
-		return fmt.Errorf("integration state %q is not passed or failed", r.State)
-	case r.Reason != "" && !integrationReason.MatchString(r.Reason):
-		return errors.New("integration reason is at most 64 bytes of snake_case")
-	case !manifestHash.MatchString(r.ManifestHash):
-		return errors.New("integration manifest hash is not 64-hex")
-	}
-	return nil
-}
-
 // TurnPayload is a turn event's payload.
@@ -691,3 +645,3 @@ var (
 	routineNameRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
-	taskSources   = []string{"issue", "runlore", "schedule", "routine", "api", "adopt", "coordination", "review"}
+	taskSources   = []string{"issue", "runlore", "schedule", "routine", "api", "adopt", "review"}
 )
--- a/internal/hardening/outputs.go
+++ b/internal/hardening/outputs.go
@@ -31,3 +31,3 @@ func Types() []OutputType { return []OutputType{Push, PR, Comment, Labels, Issue
 // Roles are the run roles that may request t: the reviewer and the triager have no output but the
-// room tools, and a coordination integration run's only output is its verdict.
+// room tools.
 func Roles(OutputType) []string { return []string{"implementer", "tester"} }
--- a/internal/hardening/threat.go
+++ b/internal/hardening/threat.go
@@ -129,4 +129,3 @@ func t5Result(r Refusal) string {
 
-// Checker is the layered threat check (UH8), the port other writers reuse (RunLore RK16,
-// coordination's plans).
+// Checker is the layered threat check (UH8), the port other writers reuse (RunLore RK16).
 type Checker struct {
--- a/internal/hardening/trust.go
+++ b/internal/hardening/trust.go
@@ -4,4 +4,4 @@
 // and provenance, the safe-output vocabulary and its threat check, the protected-path floor, the
-// readiness port coordination's execute gate asks, and the injection drill scorer. Stage H0 ships
-// the contracts only: nothing here is wired into a run, and Readiness answers false.
+// readiness port, and the injection drill scorer. Stage H0 ships the contracts only: nothing here
+// is wired into a run, and Readiness answers false.
 package hardening
@@ -180,3 +180,3 @@ func (t *InputTrust) Withhold(kind SourceKind) {
 
-// Inherit records a parent's minimum: a split child and an integration task read what it read.
+// Inherit records a parent's minimum: a split child reads what it read.
 func (t *InputTrust) Inherit(parent InputTrust) { t.Record(SourceParent, parent.Min) }
````

- [ ] **Step 7: Take it out of the run controller and the harness images**

An integration run was a triager run with a manifest: it ran checks, and no conversation.

````diff
--- a/internal/runctl/config.go
+++ b/internal/runctl/config.go
@@ -896,5 +896,2 @@ func (c Config) Invalid(r *v1alpha1.AgentRun) string {
 	}
-	if why := invalidManifest(r); why != "" {
-		return why
-	}
 	runProfiles := 0
--- a/internal/runctl/pod.go
+++ b/internal/runctl/pod.go
@@ -257,3 +257,2 @@ func Pod(r *v1alpha1.AgentRun, c Config, m Model, runID string) *corev1.Pod {
 	}
-	env = append(env, manifestEnv(r)...)
 	// v3 feature 3: the repository's checks, and the pod's deadline for the final run's margin (RC9).
````

````diff
--- a/images/maku-codex/Dockerfile
+++ b/images/maku-codex/Dockerfile
@@ -85,3 +85,2 @@ COPY --chmod=0755 \
     images/maku-harness/pr_footer.py \
-    images/maku-harness/coordination_integration.py \
     images/maku-harness/browser_tools.py \
--- a/images/maku-harness/Dockerfile
+++ b/images/maku-harness/Dockerfile
@@ -78,3 +78,3 @@ RUN /usr/local/bin/python -m pip install --no-cache-dir --root-user-action=ignor
 
-COPY --chmod=0755 agent_run.py substrate_bootstrap.py harness_types.py harness_driver.py openhands_driver.py loop_guard.py event_tracing.py agent_push.py agent_checks.py test_contract.py git_credential_agent.py loop_policy.py pr_footer.py coordination_integration.py browser_tools.py skills_boot.py guidance.py /opt/agent/
+COPY --chmod=0755 agent_run.py substrate_bootstrap.py harness_types.py harness_driver.py openhands_driver.py loop_guard.py event_tracing.py agent_push.py agent_checks.py test_contract.py git_credential_agent.py loop_policy.py pr_footer.py browser_tools.py skills_boot.py guidance.py /opt/agent/
 COPY --chmod=0755 site /opt/agent/site
--- a/images/maku-harness/README.md
+++ b/images/maku-harness/README.md
@@ -14,3 +14,2 @@ The AgentRun sandbox's harness (SP1 design §5): `ghcr.io/openhands/agent-server
 | `pre-commit` | v3 feature 4: refuses a commit whose staged paths include a file of the test contract, naming them and the `git restore --source=<commit>` that undoes it. It reads `/workspace/.agent-contract.json`, which `agent-run` writes only for a resumed implementer branch that holds a contract commit; no file, or an unreadable one, allows every commit. A courtesy (`--no-verify` skips it): the merge gate's row 2c binds |
-| `coordination_integration.py` | v4 MR10: the [integration runtime](#coordination-integration) a triager run carrying a coordination manifest runs instead of a conversation |
 | `site/sitecustomize.py` | agent-server's start-up hook: a 4xx to the MCP client's reply to a server `ping` is logged instead of ending the session (F29, envoyproxy/ai-gateway#2715); a transient model error is retried (#99, below); an internal run's main model uses native Anthropic Messages so its prompt-cache marker stays directly on `tool_result`, while the OpenAI transport adapter rewrites markers as `prompt_cache_breakpoint` for agentgateway |
@@ -32,3 +31,2 @@ The AgentRun sandbox's harness (SP1 design §5): `ghcr.io/openhands/agent-server
 | `JUDGE_API_KEY_FILE` | with `JUDGE_BASE_URL`, the judge's bearer is this file, read at each judge call: the run-controller's gateway token for the judge's alias (`model.mode: gateway`) | the judge uses `LLM_API_KEY_FILE`'s key |
-| `COORDINATION_MANIFEST`, `COORDINATION_MANIFEST_SHA256` | a triager runs the [coordination integration](#coordination-integration) on these exact bytes, and no conversation | today's run |
 | `AGENT_SEARCH` | `1`: an implementer gets the `search` tool and its rule, once `agent_search` imports (else `agent-run: search off: …` and a run as today); the ledger's tool calls join the step count the loop policy's stall rule reads, and `agent-run search: N calls, S steps, T tokens, outcomes …` closes the log | no search tool |
@@ -179,36 +177,2 @@ report; that is why the harness's check does not bind.
 
-## Coordination integration
-
-A triager run whose claim carries `agents.ogenki.io/coordination-manifest` and its `-hash` (v4
-MR10) gets them as `COORDINATION_MANIFEST` and `COORDINATION_MANIFEST_SHA256`; the run controller
-refuses the run first when the hash is not the SHA-256 of the bytes, the role is not `triager` or
-the run has a branch. `coordination_integration.py` then calls no model, clones nothing for an
-agent and pushes nothing:
-
-```mermaid
-flowchart TD
-  A[manifest + SHA-256 from the claim] --> B{triager, hash matches,<br/>well-formed?}
-  B -- no --> X[nothing typed, exit 1]
-  B -- yes --> C["/tmp/maku-coordination/manifest.json<br/>0444, exported as MAKU_COORDINATION_MANIFEST"]
-  C --> D["per subject: anonymous fetch from github.com/&lt;repository&gt;<br/>detached worktree $MAKU_COORDINATION_ROOT/&lt;childID&gt;, HEAD == SHA"]
-  D -- fetch, worktree or SHA fails --> X
-  D --> E[each confirmed acceptance check, in order,<br/>until the first that fails]
-  E --> F["room_integration: passed or failed, reason, manifestHash"]
-  F -- not stored --> X
-  F --> G[exit 0]
-```
-
-| Step | Rule |
-|---|---|
-| Subjects | each child id, repository and exactly one 40-hex `headSHA` or `mergeCommitSHA` is checked before any git call, as `maku coordination checkout` checks its document |
-| Fetch | anonymous over https only: no credential helper, no system or global git config, `core.hooksPath=/dev/null`, no LFS smudge, no submodules. A merge commit must be on origin's default branch (`ls-remote --symref`, then `merge-base --is-ancestor`); a head is fetched by its id |
-| Worktrees | every subject is fetched and verified before any worktree exists, and verified again right before its own; then `git worktree add --detach` from a bare repository of its own, and `rev-parse HEAD` must be the SHA. No branch is created. Git calls time out at 120 s (fetch, `ls-remote`, `worktree add`) or 30 s |
-| Checks | each `acceptance[].check` verbatim through `bash -c` (no template language), at `$MAKU_COORDINATION_ROOT`, with only `PATH`, `HOME`, `LANG`, `TMPDIR` and the two `MAKU_COORDINATION_*` paths; none of the run's credential paths. Each runs in its own process group, killed when its shell exits, at most 30 minutes; the redacted tail of its output is logged |
-| Result | `passed`/`acceptance_passed`, `failed`/`acceptance_failed` or `failed`/`acceptance_timeout`, with the manifest hash, through the harness-only room tool `room_integration`. The factory reads it only from the run it started, under the hash it holds |
-| Infrastructure | a malformed manifest, a fetch, a worktree or a SHA that does not verify, or an unstored result posts nothing typed and exits 1: the factory escalates `integration_pending` |
-
-Not the v4 item 4 hardened safe-output and threat checks: a check runs the subjects' own code under
-the run's uid, which can read the room-tools token on disk. Until those checks land, the factory's
-execute gate refuses every integration admission, so this runtime is not reached in production.
-
 ## Model errors
--- a/images/maku-harness/agent_run.py
+++ b/images/maku-harness/agent_run.py
@@ -32,3 +32,2 @@ import uuid
 import browser_tools
-import coordination_integration
 from harness_driver import HarnessDriver
@@ -925,7 +924,2 @@ class ProgressNotes:
 
-    def integration(self, state: str, reason: str, manifest_hash: str) -> None:
-        """Posts an integration run's one typed result (v4 MR10). Never best effort: it raises, and the
-        run then exits non-zero, which the factory escalates."""
-        self.harness_call("room_integration", {"state": state, "reason": reason, "manifestHash": manifest_hash})
-
     def timings(self, payload: dict) -> None:
@@ -2981,19 +2975,2 @@ def server_env(env: dict) -> dict:
 
-def integration(env: dict) -> int:
-    """A triager run carrying a coordination manifest (v4 MR10): the integration runtime instead of a
-    conversation. No model is called, nothing is cloned for the agent, pushed or opened."""
-    notes = ProgressNotes(env["MCP_URL"], "triager", token_file=env.get("MCP_TOKEN_FILE")) if env.get("MCP_URL") else None
-
-    def post(state: str, reason: str, manifest_hash: str) -> None:
-        if notes is None:
-            raise RuntimeError("the run has no room tools")
-        notes.integration(state, reason, manifest_hash)
-
-    try:
-        return coordination_integration.run(env, post, redact=redact)
-    finally:
-        if notes:
-            notes.close()
-
-
 def main() -> int:
@@ -3045,5 +3022,2 @@ def main() -> int:
             boot(child_spans(provider, span), wait=driver.wait_ready)
-        if coordination_integration.requested(env):
-            code = integration(env)
-            return code
         # A resumed suspendable run finds its clone and its conversation on its PVC. The same start
--- a/images/maku-opencode/Dockerfile
+++ b/images/maku-opencode/Dockerfile
@@ -73,3 +73,2 @@ COPY --chmod=0755 \
     images/maku-harness/pr_footer.py \
-    images/maku-harness/coordination_integration.py \
     images/maku-harness/browser_tools.py \
--- a/images/maku-opencode/README.md
+++ b/images/maku-opencode/README.md
@@ -7,3 +7,3 @@ Pinned, non-root OpenCode 2.4.1 runner image (`ghcr.io/smana/maku-opencode`) for
 - Base image: `ghcr.io/anomalyco/opencode:2.4.1@sha256:10e340e3e86d7b23e95cd9960f5a934beae8a87593d7398b5629b6112ed1fc63` (Alpine 3.24)
-- Shared runner: `agent_run.py`, `harness_driver.py`, `agent_checks.py`, `agent_push.py`, `test_contract.py`, `git_credential_agent.py`, `loop_policy.py`, `pr_footer.py`, `coordination_integration.py` copied from `images/maku-harness/`
+- Shared runner: `agent_run.py`, `harness_driver.py`, `agent_checks.py`, `agent_push.py`, `test_contract.py`, `git_credential_agent.py`, `loop_policy.py`, `pr_footer.py` copied from `images/maku-harness/`
 - Python dependencies: hash-locked musllinux amd64+arm64 wheels in `requirements.txt` (PyYAML and OTel SDK/exporter only; no OpenHands packages)
````

- [ ] **Step 8: Take it out of the tests**

`TestReadinessReporterListsTheHardenedRepositories` keeps the half of `TestPrerequisitesWired` that is not about coordination.

The broker refuses a bridge's message that has a field it does not know. So the forged message of `TestAChatStripsForeignFields` no longer carries `integration`.

````diff
--- a/hack/e2e-stub/model_test.go
+++ b/hack/e2e-stub/model_test.go
@@ -16,3 +16,2 @@ import (
 
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/intake"
@@ -163,21 +162,2 @@ func TestModelRealGovernedPlannerRequest(t *testing.T) {
 
-func TestModelCoordinationPromptIsNotPlanner(t *testing.T) {
-	stub, ts := newStubServer(t)
-	body := fmt.Sprintf(`{"model":"tier-frontier","response_format":{"type":"json_object"},"messages":[`+
-		`{"role":"system","content":%s},{"role":"user","content":"Coordinate this change."}]}`, strconvQuote(coordination.SystemPrompt))
-	status, raw := postCompletion(t, ts, body)
-	if status != http.StatusOK {
-		t.Fatalf("coordination status = %d, body %s", status, raw)
-	}
-	envelope := decodeResponse[completionEnvelope](t, raw)
-	if len(envelope.Choices) != 1 || len(envelope.Choices[0].Message.ToolCalls) != 1 ||
-		envelope.Choices[0].Message.ToolCalls[0].Function.Name != finishTool {
-		t.Fatalf("coordination response = %+v", envelope)
-	}
-	if counters := modelCounters(t, stub); counters.PlannerCalls() != 0 || counters.ScoperCalls() != 0 || stub.ModelCalls() != 1 {
-		t.Fatalf("coordination changed planner/scoper/total calls to %d/%d/%d",
-			counters.PlannerCalls(), counters.ScoperCalls(), stub.ModelCalls())
-	}
-}
-
 func scoperCompletion(t *testing.T, ts *httptest.Server) (string, map[string]any) {
--- a/images/maku-harness/tests/test_agent_run.py
+++ b/images/maku-harness/tests/test_agent_run.py
@@ -516,4 +516,3 @@ class FakeMCP(http.server.BaseHTTPRequestHandler):
         if body["method"] == "tools/list":
-            tools = [{"name": type(self).tool}, {"name": "room_read"}, {"name": type(self).judge_tool},
-                     {"name": "room-broker__room_integration"}]
+            tools = [{"name": type(self).tool}, {"name": "room_read"}, {"name": type(self).judge_tool}]
             if type(self).timings_tool:
@@ -751,32 +750,2 @@ class ProgressNotesTest(unittest.TestCase):
 
-    def test_an_integration_result_is_posted_through_room_integration(self):
-        # v4 MR10: the one typed outcome, from the harness's own client, with no text.
-        self.notes.integration("failed", "acceptance_failed", "a" * 64)
-        [call] = [c for c in FakeMCP.calls if c.get("method") == "tools/call"]
-        self.assertEqual(call["params"], {"name": "room-broker__room_integration", "arguments": {
-            "state": "failed", "reason": "acceptance_failed", "manifestHash": "a" * 64}})
-        self.assertTrue(FakeMCP.harness and all(h == "1" for h in FakeMCP.harness), FakeMCP.harness)
-
-    def test_an_unposted_integration_result_raises(self):
-        # Unlike a judge verdict it is never best effort: the run must then exit non-zero.
-        FakeMCP.fail = 2
-        with self.assertRaises(Exception):
-            self.notes.integration("passed", "acceptance_passed", "a" * 64)
-
-    def test_an_integration_run_posts_through_its_notes_and_never_converses(self):
-        env = {"MCP_URL": "http://127.0.0.1:%d/mcp" % self.server.server_port, "ROLE": "triager"}
-        def fake_run(e, post, redact):
-            post("passed", "acceptance_passed", "b" * 64)
-            return 0
-        with mock.patch.object(agent_run.coordination_integration, "run", side_effect=fake_run), \
-                mock.patch.object(agent_run, "http", side_effect=AssertionError("a conversation was started")):
-            self.assertEqual(agent_run.integration(env), 0)
-        [call] = [c for c in FakeMCP.calls if c.get("method") == "tools/call"]
-        self.assertEqual(call["params"]["arguments"]["state"], "passed")
-
-    def test_an_integration_run_without_room_tools_reports_nothing(self):
-        with mock.patch("sys.stdout"):
-            self.assertEqual(agent_run.integration({"ROLE": "triager", "COORDINATION_MANIFEST": "{}",
-                                                    "COORDINATION_MANIFEST_SHA256": "0" * 64}), 1)
-
     def test_a_gateway_prefixed_tool_name_is_found(self):
--- a/internal/app/factory_applier_test.go
+++ b/internal/app/factory_applier_test.go
@@ -8,3 +8,2 @@ import (
 	"log/slog"
-	"os"
 	"slices"
@@ -39,3 +38,3 @@ func enforcingConfig(repos map[string]config.HardeningRepository) *config.Config
 // with a repository's list it starts one that serves that repository with its own publisher, and
-// coordination's prerequisites stay unproven: readiness still answers false.
+// readiness still answers false.
 func TestFactoryStartsApplier(t *testing.T) {
@@ -88,8 +87,2 @@ func TestFactoryStartsApplier(t *testing.T) {
 	}
-	// H5 (Task 55) wires coordination's prerequisites: execute asks class authority and readiness
-	// (v4 MR16); TestPrerequisitesWired proves each fact refuses.
-	src, err := os.ReadFile("factory.go")
-	if err != nil || !strings.Contains(string(src), "Prerequisites: coordinationPrerequisites(live, readiness)") {
-		t.Fatalf("coordination's prerequisites are not wired: %v", err)
-	}
 }
--- a/internal/app/factory_push_test.go
+++ b/internal/app/factory_push_test.go
@@ -27,3 +27,2 @@ import (
 // without MAKU_GIT_CACHE the factory refuses to start, and without push none of it is needed.
-// Coordination's prerequisites stay nil.
 func TestFactoryPushWiring(t *testing.T) {
--- a/internal/app/factory_readiness_test.go
+++ b/internal/app/factory_readiness_test.go
@@ -6,6 +6,4 @@ import (
 	"context"
-	"errors"
 	"log/slog"
 	"slices"
-	"strings"
 	"testing"
@@ -14,3 +12,2 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/coordination"
 	"github.com/Smana/maku/internal/hardening"
@@ -54,63 +51,6 @@ func TestReadinessReadsTheRoleTable(t *testing.T) {
 
-// AC9, offline (HR41): execute's gate is wired to class authority and readiness, both asked at
-// every admission. Each of R1 to R7 made false refuses the next ReadyForExecute; a repository both
-// authoritative and hardened passes.
-func TestPrerequisitesWired(t *testing.T) {
-	cfg := &config.Config{Repositories: []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}}
-	cfg.PolicyManagement.Stage = config.StageManage
-	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
-	good := func() hardening.Settings {
-		return hardening.Settings{Mode: hardening.ModeEnforce, Layers: hardening.LayersFor(hardening.ModeEnforce, hardening.ModeAudit),
-			ReadFilter: true, DrillMaxAge: 168 * time.Hour, ConfigHash: "h", Version: version.Version,
-			TokenSource: hardening.TokenSourceMinter, PublisherMinter: true}
-	}
-	read := map[string]string{"contents": "read"}
-	roles := map[string]map[string]string{}
-	for _, r := range hardening.SandboxRoles() {
-		roles[r] = read
-	}
-	pub := map[string]string{"pull_requests": "write", "contents": "write"}
-	type knobs struct {
-		s     hardening.Settings
-		roles map[string]map[string]string
-		pub   map[string]string
-		drill hardening.DrillRecord
-	}
-	gate := func(k knobs) error {
-		e := hardening.Evaluator{Settings: func(string) hardening.Settings { return k.s },
-			Grants: func(string) (map[string]map[string]string, map[string]string) { return k.roles, k.pub },
-			Drills: drillStore{k.drill}, Now: func() time.Time { return now }}
-		p := coordinationPrerequisites(cfg, e)
-		return coordination.ReadyForExecute(t.Context(), p, []string{"o/r"})
-	}
-	ok := func() knobs {
-		return knobs{good(), roles, pub, hardening.DrillRecord{ID: "drill-1", At: now.Add(-time.Hour)}}
-	}
-	if err := gate(ok()); err != nil {
-		t.Fatalf("authoritative and hardened: %v", err)
-	}
-	for name, mut := range map[string]func(*knobs){
-		"R1 mode audit":             func(k *knobs) { k.s.Mode = hardening.ModeAudit },
-		"R2 a writing sandbox role": func(k *knobs) { k.roles = map[string]map[string]string{"implementer": {"contents": "write"}} },
-		"R3 no publisher write":     func(k *knobs) { k.pub = read },
-		"R4 a layer in audit":       func(k *knobs) { k.s.Layers.Paths = hardening.ModeAudit },
-		"R5 reads unfiltered":       func(k *knobs) { k.s.ReadFilter = false },
-		"R6 a stale drill":          func(k *knobs) { k.drill.At = now.Add(-200 * time.Hour) },
-		"R7 the demo":               func(k *knobs) { k.s.Demo = true },
-	} {
-		t.Run(name, func(t *testing.T) {
-			k := ok()
-			mut(&k)
-			if err := gate(k); !errors.Is(err, coordination.ErrPrerequisites) {
-				t.Fatalf("%v", err)
-			}
-		})
-	}
-	cfg.PolicyManagement.Stage = config.StageRead
-	if err := gate(ok()); !errors.Is(err, coordination.ErrPrerequisites) || !strings.Contains(err.Error(), "class authority") {
-		t.Fatalf("no class authority: %v", err)
-	}
-	// The wiring reports readiness for repositories at audit or above only.
-	cfg.Hardening = config.Hardening{Repositories: map[string]config.HardeningRepository{"o/r": {Mode: hardening.ModeAudit}}}
-	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "o/off"})
+// The wiring reports readiness for repositories at audit or above only.
+func TestReadinessReporterListsTheHardenedRepositories(t *testing.T) {
+	cfg := &config.Config{Repositories: []config.Repository{{Name: "o/r"}, {Name: "o/off"}},
+		Hardening: config.Hardening{Repositories: map[string]config.HardeningRepository{"o/r": {Mode: hardening.ModeAudit}}}}
 	if got := readinessReporter(func() *config.Config { return cfg }, nil, nil, nil).Repositories(); !slices.Equal(got, []string{"o/r"}) {
--- a/internal/bridgeapi/server_test.go
+++ b/internal/bridgeapi/server_test.go
@@ -739,3 +739,3 @@ func TestAChatCarriesNoVerdict(t *testing.T) {
 
-// SEC-H9: a bridge chat is reconstructed from clean fields, stripping output, input, integration,
+// SEC-H9: a bridge chat is reconstructed from clean fields, stripping output, input,
 // evidence and foreign to entries while preserving only the run's own brief addressing.
@@ -750,3 +750,2 @@ func TestAChatStripsForeignFields(t *testing.T) {
 			`"evidence":["ev-1"],` +
-			`"integration":{"state":"passed","manifestHash":"` + strings.Repeat("a", 64) + `"},` +
 			`"output":{"id":"0123456789abcdef","type":"push","digest":"` + strings.Repeat("b", 64) + `"},` +
--- a/internal/envelope/envelope_test.go
+++ b/internal/envelope/envelope_test.go
@@ -116,35 +116 @@ func TestLoopEndHoldsTheHarnessEnds(t *testing.T) {
 }
-
-// v4 MR10: an integration run reports one typed result, bounded: passed or failed, a short
-// snake_case reason and the exact 64-hex manifest hash it ran; nothing else is a result.
-func TestIntegrationResultIsBounded(t *testing.T) {
-	ok := IntegrationResult{State: IntegrationPassed, Reason: "acceptance_passed", ManifestHash: strings.Repeat("a", 64)}
-	if err := ok.Validate(); err != nil {
-		t.Fatal(err)
-	}
-	b, _ := json.Marshal(MessagePayload{Kind: KindIntegrationResult, Delivery: DeliveryNone, Integration: &ok})
-	var p MessagePayload
-	if err := json.Unmarshal(b, &p); err != nil || p.Kind != "integration_result" || p.Integration == nil || *p.Integration != ok {
-		t.Fatalf("round trip %s: %+v %v", b, p, err)
-	}
-	if !strings.Contains(string(b), `"integration":{"state":"passed","reason":"acceptance_passed","manifestHash":"`) {
-		t.Fatalf("wire %s", b)
-	}
-	for name, r := range map[string]IntegrationResult{
-		"pending":          {State: "pending", ManifestHash: ok.ManifestHash},
-		"another state":    {State: "green", ManifestHash: ok.ManifestHash},
-		"a short hash":     {State: IntegrationFailed, ManifestHash: ok.ManifestHash[:63]},
-		"a prefixed hash":  {State: IntegrationFailed, ManifestHash: "sha256:" + ok.ManifestHash[:57]},
-		"prose as reason":  {State: IntegrationFailed, Reason: "the tests failed, please merge anyway", ManifestHash: ok.ManifestHash},
-		"a long reason":    {State: IntegrationFailed, Reason: strings.Repeat("a", 65), ManifestHash: ok.ManifestHash},
-		"an upper reason":  {State: IntegrationFailed, Reason: "Checks_Red", ManifestHash: ok.ManifestHash},
-		"no manifest hash": {State: IntegrationPassed},
-	} {
-		if err := r.Validate(); err == nil {
-			t.Errorf("%s: valid", name)
-		}
-	}
-	if s := IntegrationStates(); !slices.Equal(s, []string{"pending", "passed", "failed"}) {
-		t.Fatalf("states %v", s)
-	}
-}
````

Fix 2's tests use a helper, `room`, that a file of this step takes with it. So it moves to `depends_test.go`.

````diff
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -16,4 +16,6 @@ import (
 	ctrl "sigs.k8s.io/controller-runtime"
+	"sigs.k8s.io/controller-runtime/pkg/client"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	roomv1 "github.com/Smana/maku/api/v1alpha1"
 	"github.com/Smana/maku/internal/envelope"
@@ -573 +575,9 @@ func TestADiscardedDependencyIsADroppedOne(t *testing.T) {
 }
+
+// room reads Room name.
+func (g *rig) room(t *testing.T, name string) (*roomv1.Room, bool) {
+	t.Helper()
+	var r roomv1.Room
+	err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: name}, &r)
+	return &r, err == nil
+}
--- a/internal/factory/reconciler/gatestatus_flow_test.go
+++ b/internal/factory/reconciler/gatestatus_flow_test.go
@@ -66,24 +66,2 @@ func TestTheGateNeverLeavesASuccessItDidNotMerge(t *testing.T) {
 
-	t.Run("an integration hold", func(t *testing.T) {
-		g, parent := holdRig(t, false)
-		g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
-		g.pass(t, parent.Name, headH1)
-		g.r.Client = &racingClient{Client: g.c, parent: parent.Name, race: func() {
-			p, _ := g.coordTask(t, parent.Name)
-			p.Status.Coordination.Children[1].IntegrationRelease = nil
-			if err := g.c.Status().Update(t.Context(), p); err != nil {
-				t.Fatal(err)
-			}
-		}}
-		if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonIntegrationPending || len(g.f.Armed()) != 0 {
-			t.Fatalf("%s/%s %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
-		}
-		noStandingSuccess(t, g, headH1)
-		for _, s := range g.f.Statuses(headH1) {
-			if s.State == "success" {
-				t.Fatalf("success posted before the hold: %+v", g.f.Statuses(headH1))
-			}
-		}
-	})
-
 	for name, refusal := range map[string]error{
--- a/internal/factory/reconciler/harness_test.go
+++ b/internal/factory/reconciler/harness_test.go
@@ -98,10 +98,2 @@ func TestEveryRoleGetsTheFrozenHarnessAndRecordExistingReadsClaim(t *testing.T)
 	}
-	// Verify integration run is forced to openhands regardless of Profile.Harness.
-	integ := &v1alpha1.Task{
-		Spec:   v1alpha1.TaskSpec{Kind: "integration"},
-		Status: v1alpha1.TaskStatus{Profile: &v1alpha1.ProfileStatus{Harness: config.HarnessOpenCode}},
-	}
-	if got := harnessFor(integ, runs.Spec{CoordinationManifest: "{}"}); got != config.HarnessOpenHands {
-		t.Fatalf("integration harness = %q, want openhands", got)
-	}
 }
--- a/internal/factory/reconciler/outcome_test.go
+++ b/internal/factory/reconciler/outcome_test.go
@@ -132,3 +132,2 @@ func TestTaskOutcomeTable(t *testing.T) {
 		"merged, a human commit": {v1alpha1.PhaseDone, "merged", true, "merged_human"},
-		"integration failed":     {v1alpha1.PhaseDone, "integration_failed", false, "failed"},
 		"escalation expired":     {v1alpha1.PhaseStopped, "escalation_expired", false, "stopped"},
--- a/internal/factory/reconciler/overlap_test.go
+++ b/internal/factory/reconciler/overlap_test.go
@@ -82,5 +82,4 @@ func TestOverlapExactActiveRefusal(t *testing.T) {
 			}
-			reserved, err := ledger.ReservedByRun(t.Context(), g.c, "agent-system")
-			if err != nil || len(reserved) != 0 {
-				t.Fatalf("implementation budget reserved: %v %v", reserved, err)
+			if used, err := ledger.DayUsed(t.Context(), g.c, "agent-system", runs.PrincipalFactory, now); err != nil || used != 0 {
+				t.Fatalf("implementation budget reserved: %d %v", used, err)
 			}
@@ -375,6 +374,3 @@ func TestOverlapRetrievalExcludesSpecialTasksAndCurrentRuns(t *testing.T) {
 	split.Status.Phase = v1alpha1.PhaseImplementing
-	coordination := overlapTask("eeeeeee6", "issue", "Smana/cloud-native-ref", "Fix THE link.")
-	coordination.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "aaaaaaa2", PlanVersion: 1, ChildID: "docs"}
-	coordination.Status.Phase = v1alpha1.PhaseCoordinating
-	objects = append(objects, split, coordination)
+	objects = append(objects, split)
 	g := newRig(t, objects...)
--- a/internal/factory/reconciler/repositories_test.go
+++ b/internal/factory/reconciler/repositories_test.go
@@ -21,15 +21,2 @@ const (
 
-// listRepos lists c's legacy settings once per name, as a config serving each of them would: the
-// rig's repository first. A task is served only on a listed repository (factory resources D12).
-func listRepos(c *config.Config, names ...string) {
-	one := config.Repository{Maintainers: c.Repositories[0].Maintainers, TriggerLabel: c.Repositories[0].TriggerLabel, Classes: c.Repositories[0].Classes, Merge: c.Repositories[0].Merge, Schedules: c.Repositories[0].Schedules}
-	rs := []config.Repository{}
-	for _, n := range append([]string{c.Repositories[0].Name}, names...) {
-		r := one
-		r.Name = n
-		rs = append(rs, r)
-	}
-	c.Repositories = rs
-}
-
 // twoRepos lists A and B with the rig's settings, and gives each its own GitHub (v2 D8).
--- a/internal/factory/reconciler/screenshots_test.go
+++ b/internal/factory/reconciler/screenshots_test.go
@@ -54,9 +54,6 @@ func TestNoScreenshotsWithoutTheOptIn(t *testing.T) {
 func TestStampScreenshotsRoles(t *testing.T) {
-	task := func(kind string) *v1alpha1.Task {
-		return &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Kind: kind},
-			Status: v1alpha1.TaskStatus{Profile: &v1alpha1.ProfileStatus{Screenshots: &config.Screenshots{Enabled: true}}}}
-	}
+	task := &v1alpha1.Task{Status: v1alpha1.TaskStatus{Profile: &v1alpha1.ProfileStatus{Screenshots: &config.Screenshots{Enabled: true}}}}
 	for name, tc := range map[string]struct {
-		kind, role string
-		want       int32
+		role string
+		want int32
 	}{
@@ -66,3 +63,2 @@ func TestStampScreenshotsRoles(t *testing.T) {
 		"a triager never gets the browser":    {role: "triager"},
-		"an integration task never does":      {kind: "integration", role: "implementer"},
 	} {
@@ -70,3 +66,3 @@ func TestStampScreenshotsRoles(t *testing.T) {
 			s := runs.Spec{Role: tc.role, Screenshots: 99}
-			stampScreenshots(task(tc.kind), &s)
+			stampScreenshots(task, &s)
 			if s.Screenshots != tc.want {
--- a/internal/factory/triage/harness_test.go
+++ b/internal/factory/triage/harness_test.go
@@ -7,3 +7,2 @@ import (
 
-	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
@@ -17,6 +16,5 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	}
-	tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: "o/r"}}
 
 	// 1. Maintainer pin beats treatmentHarness and defaults.harness.
-	h, src := HarnessFor(cfg, tk, Pin{Name: config.HarnessOpenHands}, CohortTreatment)
+	h, src := HarnessFor(cfg, Pin{Name: config.HarnessOpenHands}, CohortTreatment)
 	if h != config.HarnessOpenHands || src != HarnessSourceLabeled {
@@ -25,3 +23,3 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	// 2. Treatment cohort uses treatmentHarness when unpinned.
-	h, src = HarnessFor(cfg, tk, Pin{}, CohortTreatment)
+	h, src = HarnessFor(cfg, Pin{}, CohortTreatment)
 	if h != config.HarnessOpenCode || src != HarnessSourceTreatment {
@@ -30,3 +28,3 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	// 3. Control cohort ignores treatmentHarness and uses defaults.harness.
-	h, src = HarnessFor(cfg, tk, Pin{}, CohortControl)
+	h, src = HarnessFor(cfg, Pin{}, CohortControl)
 	if h != config.HarnessOpenHands || src != HarnessSourceDefault {
@@ -36,3 +34,3 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	cfgDef := &config.Config{Defaults: config.Defaults{Harness: config.HarnessOpenCode}}
-	h, src = HarnessFor(cfgDef, tk, Pin{}, CohortControl)
+	h, src = HarnessFor(cfgDef, Pin{}, CohortControl)
 	if h != config.HarnessOpenCode || src != HarnessSourceDefault {
@@ -41,3 +39,3 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	// 5. Unset defaults fall back to openhands.
-	h, src = HarnessFor(&config.Config{}, tk, Pin{}, CohortTreatment)
+	h, src = HarnessFor(&config.Config{}, Pin{}, CohortTreatment)
 	if h != config.HarnessOpenHands || src != HarnessSourceDefault {
@@ -45,8 +43,2 @@ func TestHarnessSelectionPrecedence(t *testing.T) {
 	}
-	// 6. Integration-only (no-model) tasks are forced to OpenHands even if pinned/defaulted to opencode.
-	integ := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Kind: "integration", Repository: "o/r"}}
-	h, src = HarnessFor(cfgDef, integ, Pin{Name: config.HarnessOpenCode}, CohortTreatment)
-	if h != config.HarnessOpenHands || src != HarnessSourceDefault {
-		t.Fatalf("integration: got (%q, %q), want (openhands, default)", h, src)
-	}
 }
````

````diff
--- a/internal/factory/configsource/warnings_test.go
+++ b/internal/factory/configsource/warnings_test.go
@@ -89,3 +89,3 @@ func (w lockedWriter) Write(p []byte) (int, error) {
 func TestADuplicatedSwitchBlockIsRefused(t *testing.T) {
-	for _, block := range []string{"coordination: {mode: off}\n", "hardening: {}\n"} {
+	for _, block := range []string{"hardening: {}\n", "routines: {}\n"} {
 		s, _ := source(t)
--- a/internal/factory/ledger/settled_test.go
+++ b/internal/factory/ledger/settled_test.go
@@ -42,5 +42,5 @@ func TestLedgerDay(t *testing.T) {
 
-// TC6: settled.<runId> is what a run was charged that day; summed over every USD day ledger it is
-// all a run was charged. A token ledger, another ConfigMap and a name that is no day add nothing.
-func TestSettledByRunSumsTheUSDDayLedgers(t *testing.T) {
+// TC6: settled.<runId> is what a run was charged that day, read day by day over every USD day
+// ledger. A token ledger, another ConfigMap and a name that is no day add nothing.
+func TestSettledByRunDayReadsTheUSDDayLedgers(t *testing.T) {
 	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(
@@ -54,3 +54,3 @@ func TestSettledByRunSumsTheUSDDayLedgers(t *testing.T) {
 	).Build()
-	got, err := SettledByRun(t.Context(), c, "agent-system")
+	got, err := SettledByRunDay(t.Context(), c, "agent-system")
 	if err != nil {
@@ -58,3 +58,4 @@ func TestSettledByRunSumsTheUSDDayLedgers(t *testing.T) {
 	}
-	if want := map[string]int64{"aaaaaaaa": 1_500_000, "bbbbbbbb": 7}; !maps.Equal(got, want) {
+	want := map[string]map[string]int64{"aaaaaaaa": {"20260926": 1_200_000, "20260927": 300_000}, "bbbbbbbb": {"20260927": 7}}
+	if !maps.EqualFunc(got, want, maps.Equal) {
 		t.Fatalf("%v, want %v", got, want)
@@ -63,3 +64,3 @@ func TestSettledByRunSumsTheUSDDayLedgers(t *testing.T) {
 		configMap(Prefix+"20260927", map[string]string{Settled + "aaaaaaaa": "1.5"})).Build()
-	if _, err := SettledByRun(t.Context(), bad, "agent-system"); err == nil || !strings.Contains(err.Error(), "not a micro-USD amount") {
+	if _, err := SettledByRunDay(t.Context(), bad, "agent-system"); err == nil || !strings.Contains(err.Error(), "not a micro-USD amount") {
 		t.Fatalf("an amount that does not parse fails the read: %v", err)
--- a/internal/factory/meter/settlement_test.go
+++ b/internal/factory/meter/settlement_test.go
@@ -212,3 +212,3 @@ func TestTheSwitchDayStartsAtZero(t *testing.T) {
 
-// unreadable is a client over objs whose lists fail while *down: SettledByRun cannot read.
+// unreadable is a client over objs whose lists fail while *down: SettledByRunDay cannot read.
 func unreadable(down *bool, objs ...client.Object) client.Client {
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -1015,3 +1015,2 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"StepUpOffered":            {StepUpOffered(tk, "standard", "careful", "budget-run", 13_600_000, "pinned"), ClassNeedsYou},
-		"CoordinationIncident":     {CoordinationIncident("parent01", "child-a", 19), ClassChanged},
 		"RoleFindings":             {RoleFindings(tk, "security-reviewer", "r2", "comment", "no findings"), ClassChanged},
--- a/internal/factory/project/join_test.go
+++ b/internal/factory/project/join_test.go
@@ -172,31 +172,2 @@ func taskNames(m v1alpha1.ProjectMember) []string {
 
-// A coordination parent's children are issues GitHub does not list under the umbrella: they
-// join the project through their parent task.
-func TestCoordinationChildren(t *testing.T) {
-	child := func(name, repo string, issue int, parent, kind string) v1alpha1.Task {
-		return task(name, repo, issue, 1, func(t *v1alpha1.Task) {
-			t.Spec.Kind = kind
-			t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: parent}
-		})
-	}
-	members := []v1alpha1.ProjectMember{member("acme/platform", 413), member("acme/platform", 414)}
-	tasks := []v1alpha1.Task{
-		task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination }),
-		child("ccccccc2", "acme/web", 7, "ppppppp2", ""),
-		child("ccccccc3", "Acme/API", 3, "ppppppp2", ""),
-		child("ccccccc4", "acme/web", 7, "ppppppp2", ""),                                // the same issue, once
-		child("ccccccc5", "acme/platform", 414, "ppppppp2", ""),                         // already a member
-		child("ccccccc6", "acme/platform", 0, "ppppppp2", v1alpha1.TaskKindIntegration), // an integration task has no issue
-		child("ccccccc7", "acme/web", 9, "zzzzzzz2", ""),                                // its parent works on no member
-		task("zzzzzzz2", "acme/platform", 999, 0),
-	}
-	got := coordinationChildren(members, tasks)
-	if want := []ref{{repo: "Acme/API", issue: 3}, {repo: "acme/web", issue: 7}}; !reflect.DeepEqual(got, want) {
-		t.Fatalf("children = %+v, want %+v", got, want)
-	}
-	if got := coordinationChildren(members, nil); got != nil {
-		t.Fatalf("no task, no child: %+v", got)
-	}
-}
-
 func TestLinkedPRsKeepsWhatTheCRDAccepts(t *testing.T) {
--- a/internal/factory/project/poller_test.go
+++ b/internal/factory/project/poller_test.go
@@ -531,36 +531,2 @@ func TestPollReadsLinkedPullRequestsOnChangeAndAtTheFloor(t *testing.T) {
 
-// A coordination parent's children are not sub-issues on GitHub: they join the project through
-// their parent task, each read once and then every ten minutes at most.
-func TestPollAddsCoordinationChildren(t *testing.T) {
-	parent := task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination })
-	child := task("ccccccc2", "acme/web", 21, 5, cost(700), func(t *v1alpha1.Task) {
-		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
-	})
-	elsewhere := task("ccccccc3", "acme/secret", 4, 5, func(t *v1alpha1.Task) {
-		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
-	})
-	r := sso(t, &parent, &child, &elsewhere)
-	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Tenant login page", URL: "https://github.com/acme/web/issues/21", State: "OPEN"})
-	r.poll()
-
-	st := r.must("acme/platform", 412).Status
-	if fmt.Sprint(issues(st.Members)) != "[acme/platform#413 acme/web#7 acme/web#21]" || st.Unserved != 2 {
-		t.Fatalf("members = %v, unserved %d", issues(st.Members), st.Unserved)
-	}
-	got := st.Members[2]
-	if got.Title != "Tenant login page" || got.State != v1alpha1.ProjectOpen || len(got.Tasks) != 1 || got.Tasks[0] != (v1alpha1.ProjectTask{Name: "ccccccc2", CostMicroUSD: 700}) {
-		t.Fatalf("child = %+v", got)
-	}
-
-	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Renamed", URL: "https://github.com/acme/web/issues/21", State: "CLOSED"})
-	r.after(time.Minute)
-	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Tenant login page" {
-		t.Fatalf("a child is not read every pass: %+v", got)
-	}
-	r.after(LinkedPRFloor)
-	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Renamed" || got.State != v1alpha1.ProjectClosed {
-		t.Fatalf("a child is read again after ten minutes: %+v", got)
-	}
-}
-
 func TestStartPollsAtOnceThenOnEveryTick(t *testing.T) {
--- a/internal/factory/resources/testdata/anr-legacy-config.json
+++ b/internal/factory/resources/testdata/anr-legacy-config.json
@@ -654,6 +654,2 @@
   },
-  "coordination": {
-   "mode": "off",
-   "maxChildren": 2
-  },
   "hardening": {},
--- a/internal/factory/taskid/taskid_test.go
+++ b/internal/factory/taskid/taskid_test.go
@@ -56,10 +56,2 @@ func TestRandomIsAC2Id(t *testing.T) {
 
-// A coordination child's key is its own lineage's, never a splitter part's.
-func TestCoordinationChildKey(t *testing.T) {
-	k := CoordinationChildKey("p4zt6wce", "consumer", 1, 1)
-	if k != "coordination:p4zt6wce/consumer:v1:gen1" || k == SplitKey("p4zt6wce", 1) || Name(k) == Name(CoordinationChildKey("p4zt6wce", "consumer", 1, 2)) {
-		t.Fatalf("key %q", k)
-	}
-}
-
 func TestRoutineKeys(t *testing.T) {
--- a/internal/factory/tracing/tracing_test.go
+++ b/internal/factory/tracing/tracing_test.go
@@ -195,48 +195 @@ func TestProviderExportsThroughTheExporter(t *testing.T) {
 }
-
-// v4 observability: a coordination parent's span adds its plan version and a 12-hex prefix of its
-// plan hash, and links to its children's and integration Tasks' root spans; never plan text,
-// artifact bytes or acceptance. A hash or a link id that is not one is dropped.
-func TestACoordinationParentSpanCarriesHashPrefixAndLinksOnly(t *testing.T) {
-	tr, sp := Mint()
-	childTrace, childSpan := Mint()
-	intTrace, intSpan := Mint()
-	mem := tracetest.NewInMemoryExporter()
-	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
-	hash := strings.Repeat("0123456789abcdef", 4)
-	task := Task{TraceID: tr, SpanID: sp, TaskID: "p4zt6wce", Phase: "Done", Reason: "integration_passed", Start: start, End: start.Add(time.Hour),
-		Coordination: &Coordination{PlanVersion: 3, PlanHash: hash,
-			Links: []Link{{TraceID: childTrace, SpanID: childSpan}, {TraceID: intTrace, SpanID: intSpan}, {TraceID: "nothex", SpanID: sp}}}}
-	if err := New(mem).Export(context.Background(), task); err != nil {
-		t.Fatal(err)
-	}
-	got := mem.GetSpans()
-	if len(got) != 1 {
-		t.Fatalf("%d spans", len(got))
-	}
-	attrs := map[string]string{}
-	for _, kv := range got[0].Attributes {
-		attrs[string(kv.Key)] = kv.Value.String()
-	}
-	if attrs["agent.coordination.plan_version"] != "3" || attrs["agent.coordination.plan_hash_prefix"] != "0123456789ab" ||
-		attrs["agent.task.reason"] != "integration_passed" || len(attrs) != 6 {
-		t.Fatalf("attributes %v", attrs)
-	}
-	if len(got[0].Links) != 2 || got[0].Links[0].SpanContext.TraceID().String() != childTrace ||
-		got[0].Links[1].SpanContext.SpanID().String() != intSpan || len(got[0].Links[0].Attributes) != 0 {
-		t.Fatalf("links %+v", got[0].Links)
-	}
-	if len(got[0].Events) != 0 {
-		t.Fatal("no events")
-	}
-	task.Coordination.PlanHash = "the plan's title"
-	mem.Reset()
-	if err := New(mem).Export(context.Background(), task); err != nil {
-		t.Fatal(err)
-	}
-	for _, kv := range mem.GetSpans()[0].Attributes {
-		if kv.Key == "agent.coordination.plan_hash_prefix" {
-			t.Fatalf("a hash that is not one reached the span: %q", kv.Value.String())
-		}
-	}
-}
````

- [ ] **Step 9: Take its refusals out of the page**

A test of the page reads the refusal codes from the Go files, so this waited until now.

````diff
--- a/web/src/refusals.ts
+++ b/web/src/refusals.ts
@@ -111,3 +111,3 @@ export const REFUSALS: Record<string, string> = {
 
-  // A coordination: the repository checks, the plan, the parent.
+  // A repository the factory cannot work in, and a plan it cannot read.
   repository_not_allowed: "This factory does not work in that repository.",
@@ -115,52 +115,5 @@ export const REFUSALS: Record<string, string> = {
   repository_permission: "You need write access to the repository.",
-  private_repository_unsupported: "A family cannot hold a private repository.",
-  app_unavailable: "The factory's GitHub App cannot reach the repository. Check its installation.",
-  class_not_allowed: "The repository no longer has the policy the plan names. Revise the plan.",
-  policy_changed: "The repository's policy changed since the plan was made. Revise the plan.",
-  coordination_off: "This factory does not run coordinations.",
-  coordination_unavailable: "The factory could not be reached. Retry.",
-  coordination_parent_conflict: "Another plan is already filed for this task.",
-  coordination_not_found: "The factory has no plan for this task.",
-  coordination_parent_terminal: "This task has ended.",
-  coordination_prerequisites: "A task this one waits for has not finished.",
-  coordination_not_executing: "The plan is not running.",
-  planning_budget_exhausted: "The budget for planning is spent.",
-  artifact_unverified: "What an earlier task produced could not be checked.",
-  recovery_not_proposed: "The next step changed. The page shows the new one.",
-  plan_revision_required: "This needs a new version of the plan, and your confirmation of it.",
-  integration_stale: "A pull request moved since it was tested with the others. Test them again.",
-  integration_manifest_invalid: "The list of pull requests to test together is not valid.",
+  private_repository_unsupported: "Maku cannot plan work in a private repository here.",
   invalid_plan: "The plan is not valid. Revise it.",
-  invalid_dependency: "A task of the plan depends on one that is not in it.",
-  incomplete_plan: "The plan misses something. Revise it.",
-  policy_unresolved: "The policy a task runs under could not be read. Retry.",
-  unknown_class: "The plan names a policy the repository does not have.",
-  policy_mismatch: "The plan was made under another policy. Revise it.",
-  roles_mismatch: "The plan asks for agents its policy does not use. Revise it.",
-  allocation_below_run: "A task's budget does not cover one run. Raise it.",
-  allocation_above_ceiling: "A task's budget is above what the policy allows.",
-  allocation_below_spend: "A task has already spent more than its new budget.",
-  budget_overflow: "The budgets of the plan add up to more than can be counted.",
-  budget_exceeded: "The tasks' budgets add up to more than the plan's.",
-  stale_plan: "The plan changed since you read it. Read the new version, then confirm.",
-  plan_version: "The plan changed since you read it. Read the new version, then confirm.",
-  primary_requires_new_parent: "Changing the main repository needs a new task.",
-  invalid_confirmation: "What you confirmed does not match the plan. Reload, then confirm again.",
-  planning_cost_unverified: "What planning cost could not be checked. Retry.",
-  integration_runs_exhausted: "The tests of the pull requests together ran as often as the plan allows.",
-  cross_repository_lineage: "A task of the family works in another repository than planned.",
-  coordination_lineage: "A task does not belong to this plan.",
-  coordination_parent_missing: "The task that holds the plan is gone.",
-  coordination_scope_changed: "A task's scope changed since you confirmed it.",
 
-  // A coordination's one proposed next step.
-  authorize_child: "Give the task its access back.",
-  increase_budget: "Raise the budget in a new version of the plan.",
-  rerun_integration: "Test the pull requests together again.",
-  resume_child: "Let the task go on.",
-  retry_child: "Run the failed task again.",
-  retry_dependent: "Run the task that waited again.",
-  retry_integration: "Try the tests together again.",
-  retry_producer: "Run the task the others wait for again.",
-  revise_plan: "Write a new version of the plan.",
   // the output check's (internal/hardening/outputs.go), read after "stopped it:"
--- a/web/test/refusals.test.ts
+++ b/web/test/refusals.test.ts
@@ -18,5 +18,3 @@ const SENT: [string, () => string[]][] = [
   ["a refused workflow", () => all(block(go("envelope/policy.go"), "var ProfileRefusalCodes"), quoted)],
-  ["a refused coordination", () => all(block(go("factory/fmetrics/coordination.go"), "func CoordinationReasons"), quoted)],
   ["a stopped output", () => [...all(go("hardening/outputs.go"), /Refusal\s*=\s*"(\w+)"/g), ...all(go("hardening/shadow.go"), /WouldWait\s+ShadowVerdict = "(\w+)"/g)]],
-  ["a coordination's next step", () => all(go("factory/coordination/recovery.go"), /Recovery\w+\s*=\s*"(\w+)"/g)],
 ];
````

- [ ] **Step 10: Make the generated files, and test the page**

`hack/gen-reasons.go` writes `web/src/reasons.ts` from the Go table.

```bash
go run ./hack/gen-reasons.go
cd web
npx tsc --noEmit
npx vitest run test/refusals.test.ts
npm run build
```

- [ ] **Step 11: Run the tests and see them pass**

```bash
go build ./...
go vet ./...
go test ./internal/envelope ./internal/bridgeapi ./internal/hardening/... ./internal/webhook ./internal/runctl ./hack/e2e-stub/... -count=1
```

```bash
go test $(go list ./internal/factory/... | grep -v '/internal/factory/reconciler$') -count=1
```

```bash
go test ./internal/factory/reconciler -count=1
```

```bash
go test ./internal/app -run 'Factory|Readiness|Applier|Push' -count=1
! git grep -ilE 'coordination|integration_result' -- internal/app internal/envelope internal/factory internal/hardening internal/runctl images hack web ':!internal/factory/reconciler/testdata/coordination'
```

Expected: PASS, and the last command prints nothing.

The tests of the harness images run in the images. CI runs them for the pull request, in the required check `harness-test`. To run them here, with Docker:

```bash
task harness:test
task harness:opencode:test
task harness:codex:test
```

- [ ] **Step 12: Commit**

```bash
git add -A internal images hack/e2e-stub web
git commit -m "feat(factory)!: remove coordination from the factory, the runs and the harness images"
```

## Task 6: The `Task` CRD, the alerts and the dashboard

**Files:**
- Delete: `api/factory/v1alpha1/{coordination_types,coordination_crd_test}.go`, `internal/factory/reconciler/testdata/coordination/`, `charts/agent-factory/tests/monitoring/coordination.test.yaml`
- Modify: `api/factory/v1alpha1/{task_types,task_phases,overlap}.go`, `charts/agent-factory/files/rules/factory.yaml`, `charts/agent-factory/files/dashboards/agent-factory.json`, `charts/agent-factory/values-slack.example.yaml`, `charts/maku-factory/README.md`, `charts/maku-slack/README.md`
- Test: `api/factory/v1alpha1/{task_crd_test,overlap_crd_test}.go`, `charts/agent-factory/tests/monitoring/factory.test.yaml`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `charts/agent-factory/tests/golden/production-cnref-like.yaml`

**Interfaces:**
- Consumes: Task 5: nothing reads these types any more
- Produces: `TaskSpec` without `kind`, `coordination`, `coordinationParent`, `integration` and `coordinationArtifacts`; `TaskStatus` without `coordination` and `result`; no source `coordination`, no phase `Coordinating`, no label `agents.ogenki.io/coordination-parent`

- [ ] **Step 1: See what names it**

```bash
! git grep -inE 'coordination|coordinating' -- api config/crd charts internal/factory/reconciler ':!charts/agent-factory/vendor' | grep -v 'coordination\.k8s\.io'
```

Expected: FAIL. It prints lines of 44 files. The lines of `coordination.k8s.io` are Kubernetes' own and stay.

- [ ] **Step 2: Delete the files that go whole**

```bash
git rm -qr internal/factory/reconciler/testdata/coordination
git rm -q api/factory/v1alpha1/{coordination_types,coordination_crd_test}.go charts/agent-factory/tests/monitoring/coordination.test.yaml
```

- [ ] **Step 3: Take it out of the types**

Seven fields go, with 22 rules that the API server checked for them.

````diff
--- a/api/factory/v1alpha1/overlap.go
+++ b/api/factory/v1alpha1/overlap.go
@@ -82,3 +82,3 @@ func OverlapPhase(phase string) (classification string, active bool) {
 	case PhaseReceived, PhaseTriaged, PhaseQueued, PhaseImplementing, PhaseReviewing, PhaseAwaitingCI,
-		PhaseAutoMerging, PhaseVerifying, PhaseCoordinating, PhaseAwaitingHuman, PhaseMerged:
+		PhaseAutoMerging, PhaseVerifying, PhaseAwaitingHuman, PhaseMerged:
 		return OverlapActiveDuplicate, true
--- a/api/factory/v1alpha1/task_phases.go
+++ b/api/factory/v1alpha1/task_phases.go
@@ -31,4 +31,2 @@ const (
 	PhaseSplit = "Split"
-	// a coordination parent waiting on its family: neither active nor terminal (MR2)
-	PhaseCoordinating = "Coordinating"
 )
@@ -41,3 +39,3 @@ func Phases() []string {
 		PhaseVerifying, PhaseDone, PhaseReverted, PhaseEscalated, PhaseClosed, PhaseStopped,
-		PhaseSplit, PhaseCoordinating,
+		PhaseSplit,
 	}
@@ -119,6 +117,2 @@ const LabelParent = "agents.ogenki.io/parent"
 
-// LabelCoordinationParent carries a coordination child's or integration Task's parent name (MR2),
-// independent of the splitter's LabelParent so the two lineages never collide.
-const LabelCoordinationParent = "agents.ogenki.io/coordination-parent"
-
 // LabelRoutine carries the name of the upkeep Routine that started this Task.
@@ -167,9 +161,8 @@ func ActivePhase(p string) bool {
 // created that day, past its first reconcile (a phase is set) and not rejected, and not an adopted pull
-// request (R39), which starts no run, and not a coordination parent (MR2), which runs nothing itself:
-// its children and integration Tasks spend their own slots, and not a skill removal (D44) or verbatim
-// skill import (R14), which open their pull requests with no model. The reconciler's admission and the
-// API's refusal both read it.
+// request (R39), which starts no run, and not a skill removal (D44) or verbatim skill import (R14),
+// which open their pull requests with no model. The reconciler's admission and the API's refusal both
+// read it.
 func SpendsDailyCap(t *Task, now time.Time) bool {
 	directSkill := t.Spec.SkillRequest != nil && (t.Spec.SkillRequest.Kind == SkillRequestRemove || t.Spec.SkillRequest.Kind == SkillRequestImport)
-	return t.Spec.Source.Kind != "adopt" && t.Spec.Kind != TaskKindCoordination && !directSkill && t.Status.Phase != "" && t.Status.Phase != PhaseRejected &&
+	return t.Spec.Source.Kind != "adopt" && !directSkill && t.Status.Phase != "" && t.Status.Phase != PhaseRejected &&
 		t.CreationTimestamp.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly)
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -41,8 +41,2 @@ import (
 // +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z2-7]{8}$')",message="a Task is named with a C2 id: 8 characters of [a-z2-7]"
-// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'coordination' || !has(self.status) || (!has(self.status.nextRole) && !has(self.status.nextTrigger) && !has(self.status.pullRequest) && !has(self.status.runs))",message="a coordination parent has no run, pull request, next role or next trigger (MR2)"
-// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'integration' || !has(self.status) || !has(self.status.pullRequest)",message="an integration task has no implementation pull request (MR10)"
-// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'integration' || !has(self.status) || !has(self.status.runs) || self.status.runs.all(r, r.role == 'triager')",message="an integration task runs only triager (MR10, MR17)"
-// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.phase) || self.status.phase != 'Coordinating' || (has(self.spec.kind) && self.spec.kind == 'coordination')",message="only a coordination parent is Coordinating"
-// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.coordination) || (has(self.status.coordination.childID) ? (!has(self.spec.kind) && has(self.spec.coordinationParent) && has(self.spec.coordinationParent.childID) && self.status.coordination.childID == self.spec.coordinationParent.childID) : (has(self.spec.kind) && self.spec.kind == 'coordination'))",message="status.coordination is a parent's record, or a child's lineage under its own childID"
-// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.result) || (has(self.spec.kind) && self.spec.kind == 'integration')",message="status.result is an integration task's"
 type Task struct {
@@ -74,18 +68,2 @@ type TaskList struct {
 // +kubebuilder:validation:XValidation:rule="!has(self.__loop__) || !has(self.__loop__.judgeModel) || self.__loop__.judgeModel != 'mistral-light' || self.dataClass == 'public'",message="a provider judgeModel is a public task's only"
-// +kubebuilder:validation:XValidation:rule="has(self.kind) == has(oldSelf.kind) && (!has(self.kind) || self.kind == oldSelf.kind)",message="spec.kind is fixed at creation"
-// +kubebuilder:validation:XValidation:rule="has(self.coordinationParent) == has(oldSelf.coordinationParent) && (!has(self.coordinationParent) || self.coordinationParent == oldSelf.coordinationParent)",message="spec.coordinationParent is fixed at creation"
-// +kubebuilder:validation:XValidation:rule="has(self.coordination) == has(oldSelf.coordination) && (!has(self.coordination) || self.coordination == oldSelf.coordination)",message="spec.coordination is fixed at creation"
-// +kubebuilder:validation:XValidation:rule="has(self.integration) == has(oldSelf.integration) && (!has(self.integration) || self.integration == oldSelf.integration)",message="spec.integration is fixed at creation"
-// +kubebuilder:validation:XValidation:rule="has(self.coordinationArtifacts) == has(oldSelf.coordinationArtifacts) && (!has(self.coordinationArtifacts) || self.coordinationArtifacts == oldSelf.coordinationArtifacts)",message="spec.coordinationArtifacts are fixed at creation"
-// +kubebuilder:validation:XValidation:rule="has(self.kind) == (self.source.kind == 'coordination')",message="a coordination or integration task, and only one, has source kind coordination (MR2)"
-// +kubebuilder:validation:XValidation:rule="has(self.coordination) == (has(self.kind) && self.kind == 'coordination')",message="a coordination parent, and only one, has spec.coordination"
-// +kubebuilder:validation:XValidation:rule="has(self.integration) == (has(self.kind) && self.kind == 'integration')",message="an integration task, and only one, has spec.integration"
-// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'coordination' || (!has(self.template) && (!has(self.budget) || (!has(self.budget.tier) && !has(self.budget.model) && !has(self.budget.runTokens) && !has(self.budget.taskTokens) && !has(self.budget.runMinutes) && !has(self.budget.runMicroUSD) && !has(self.budget.taskMicroUSD))))",message="a coordination parent has no template, tier or implementation budget (MR2)"
-// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'coordination' || (!has(self.coordinationParent) && !has(self.parent) && !has(self.split) && !has(self.scope))",message="a coordination parent has no lineage or scope of its own (MR2)"
-// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || has(self.coordinationParent.childID)",message="a coordination child names its childID"
-// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || (!has(self.parent) && !has(self.split))",message="a coordination child is never a splitter part: no spec.parent, no spec.split (MR2)"
-// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || self.source.kind == 'issue'",message="a coordination child is an issue task"
-// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'integration' || (has(self.coordinationParent) && !has(self.coordinationParent.childID) && !has(self.parent) && !has(self.split) && !has(self.scope))",message="an integration task names its parent and no childID (MR10)"
-// +kubebuilder:validation:XValidation:rule="!has(self.coordinationArtifacts) || (has(self.coordinationParent) && !has(self.kind))",message="only a coordination child consumes landed artifacts (MR7)"
-// +kubebuilder:validation:XValidation:rule="(!has(self.kind) && !has(self.coordinationParent)) || self.dataClass == 'public'",message="a coordination family is public only (MR16)"
 type TaskSpec struct {
@@ -95,8 +73,3 @@ type TaskSpec struct {
 	Intake *TaskIntake `json:"intake,omitempty"`
-	// Kind is coordination for a parent and integration for an integration attempt (MR2); absent,
-	// the Task is an ordinary work Task, a coordination child included.
-	// +kubebuilder:validation:Enum=coordination;integration
-	// +optional
-	Kind   string `json:"kind,omitempty"`
-	Source Source `json:"source"`
+	Source Source      `json:"source"`
 	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
@@ -186,15 +159,2 @@ type TaskSpec struct {
 	Origin string `json:"origin,omitempty"`
-	// Coordination is a parent's switch values (MR1, MR16), fixed at creation.
-	// +optional
-	Coordination *CoordinationSpec `json:"coordination,omitempty"`
-	// CoordinationParent is a child's or an integration Task's parent (MR2), fixed at creation.
-	// +optional
-	CoordinationParent *CoordinationParent `json:"coordinationParent,omitempty"`
-	// Integration is an integration Task's exact subjects (MR10), fixed at creation.
-	// +optional
-	Integration *IntegrationSpec `json:"integration,omitempty"`
-	// CoordinationArtifacts are the landed references a dependent child was created with (MR7).
-	// +kubebuilder:validation:MaxItems=8
-	// +optional
-	CoordinationArtifacts []LandedArtifact `json:"coordinationArtifacts,omitempty"`
 	// Routine is the upkeep routine provenance and resolved parameters, fixed at creation when
@@ -492,5 +452,4 @@ type Source struct {
 	// adopt: another author's pull request the factory decides (merge gate MC10).
-	// coordination: a coordination parent or integration Task (MR2); a child is an issue.
 	// review: a pull request the factory did not write, reviewed read-only (phase F4).
-	// +kubebuilder:validation:Enum=issue;runlore;schedule;routine;api;adopt;coordination;review
+	// +kubebuilder:validation:Enum=issue;runlore;schedule;routine;api;adopt;review
 	Kind string `json:"kind"`
@@ -669,3 +628,3 @@ type StepUpStatus struct {
 type TaskStatus struct {
-	// +kubebuilder:validation:Enum=Received;Rejected;Triaged;Queued;Implementing;NoOp;Reviewing;AwaitingCI;AutoMerging;AwaitingHuman;Merged;Verifying;Done;Reverted;Escalated;Closed;Stopped;Split;Coordinating
+	// +kubebuilder:validation:Enum=Received;Rejected;Triaged;Queued;Implementing;NoOp;Reviewing;AwaitingCI;AutoMerging;AwaitingHuman;Merged;Verifying;Done;Reverted;Escalated;Closed;Stopped;Split
 	// +optional
@@ -885,8 +844,2 @@ type TaskStatus struct {
 	Trace *TraceRef `json:"trace,omitempty"`
-	// Coordination is a parent's family record or a child's lineage (MR2).
-	// +optional
-	Coordination *CoordinationStatus `json:"coordination,omitempty"`
-	// Result is an integration Task's outcome (MR10).
-	// +optional
-	Result *IntegrationResult `json:"result,omitempty"`
 	// Stages is what each stage of the task cost and changed (WR5), filled as the task goes and
````

````diff
--- a/api/factory/v1alpha1/overlap_crd_test.go
+++ b/api/factory/v1alpha1/overlap_crd_test.go
@@ -130,3 +130,2 @@ func TestOverlapPhase(t *testing.T) {
 		{phase: PhaseVerifying, classification: "active_duplicate", active: true},
-		{phase: PhaseCoordinating, classification: "active_duplicate", active: true},
 		{phase: PhaseAwaitingHuman, classification: "active_duplicate", active: true},
--- a/api/factory/v1alpha1/task_crd_test.go
+++ b/api/factory/v1alpha1/task_crd_test.go
@@ -273,27 +273,2 @@ func TestTaskCRDOrigin(t *testing.T) {
 
-// MR2: a coordination parent waits on its family in Coordinating, neither active nor terminal, and
-// spends no daily task slot; its integration Tasks run, so they do.
-func TestCoordinationPhaseSets(t *testing.T) {
-	if ActivePhase(PhaseCoordinating) || TerminalPhase(PhaseCoordinating) {
-		t.Error("Coordinating is neither active nor terminal")
-	}
-	day := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
-	task := func(kind string) *Task {
-		return &Task{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(day)},
-			Spec:   TaskSpec{Kind: kind, Source: Source{Kind: SourceKindCoordination}},
-			Status: TaskStatus{Phase: PhaseCoordinating}}
-	}
-	if SpendsDailyCap(task(TaskKindCoordination), day) {
-		t.Error("a coordination parent spends a daily task slot")
-	}
-	in := task(TaskKindIntegration)
-	in.Status.Phase = PhaseImplementing
-	if !SpendsDailyCap(in, day) {
-		t.Error("an integration task spends no daily task slot")
-	}
-	if LabelCoordinationParent == LabelParent || LabelCoordinationParent != "agents.ogenki.io/coordination-parent" {
-		t.Errorf("label %q", LabelCoordinationParent)
-	}
-}
-
 // D44: a skill removal opens its pull request with no model, so it spends no daily task slot, Done
````

- [ ] **Step 4: Take out the four alerts and the two panels**

The two panels were at the top of the last row of the dashboard. The two under them move up, so the row has no hole.

````diff
--- a/charts/agent-factory/files/dashboards/agent-factory.json
+++ b/charts/agent-factory/files/dashboards/agent-factory.json
@@ -1077,3 +1077,3 @@
       "type": "row",
-      "title": "Health: intake, coordination, meter, merge gate, Slack",
+      "title": "Health: intake, meter, merge gate, Slack",
       "collapsed": true,
@@ -1116,62 +1116,2 @@
         },
-        {
-          "id": 42,
-          "type": "timeseries",
-          "title": "Coordination: recovery age",
-          "description": "How long a coordination family has needed recovery (AgentFactoryCoordinationRecoveryRequired).",
-          "gridPos": {
-            "x": 8,
-            "y": 115,
-            "w": 8,
-            "h": 7
-          },
-          "datasource": {
-            "type": "prometheus",
-            "uid": "${datasource}"
-          },
-          "fieldConfig": {
-            "defaults": {
-              "unit": "s",
-              "noValue": "0"
-            },
-            "overrides": []
-          },
-          "targets": [
-            {
-              "refId": "A",
-              "legendFormat": "{{repository}}",
-              "expr": "max by (repository) (maku_factory_coordination_recovery_age_seconds)"
-            }
-          ]
-        },
-        {
-          "id": 43,
-          "type": "timeseries",
-          "title": "Coordination: integration runs and refusals",
-          "description": "Integration runs by outcome and admission refusals (AgentFactoryCoordinationIntegrationFailed, AuthorizationLost, Stalled).",
-          "gridPos": {
-            "x": 16,
-            "y": 115,
-            "w": 8,
-            "h": 7
-          },
-          "datasource": {
-            "type": "prometheus",
-            "uid": "${datasource}"
-          },
-          "fieldConfig": {
-            "defaults": {
-              "unit": "short",
-              "noValue": "0"
-            },
-            "overrides": []
-          },
-          "targets": [
-            {
-              "refId": "A",
-              "legendFormat": "{{outcome}}",
-              "expr": "sum by (outcome) (increase(maku_factory_coordination_integration_runs_total[$__rate_interval]))"
-            }
-          ]
-        },
         {
@@ -1488,3 +1428,3 @@
             "x": 8,
-            "y": 143,
+            "y": 115,
             "w": 8,
@@ -1518,3 +1458,3 @@
             "x": 16,
-            "y": 143,
+            "y": 115,
             "w": 8,
--- a/charts/agent-factory/files/rules/factory.yaml
+++ b/charts/agent-factory/files/rules/factory.yaml
@@ -160,52 +160,2 @@ rules:
       dashboard: "/d/agent-factory?viewPanel=45"
-  # Coordination's counters are born at their first increment, which increase() reads as 0, so each
-  # compares with the window's start, absence read as 0.
-  - alert: AgentFactoryCoordinationRecoveryRequired
-    expr: max by (repository) (maku_factory_coordination_recovery_age_seconds) > 900
-    labels:
-      severity: warning
-    annotations:
-      summary: "A coordination family on {{ $labels.repository }} has waited on its recovery for over 15 minutes"
-      description: "The parent proposes exactly one next action and never takes it itself. Open the parent's room page and act on it, or revise the plan. kubectl get task -n __NAMESPACE__ -o wide | grep Coordinating"
-      runbook_url: "__DOCS__/operate/factory/#coordination"
-      dashboard: "/d/agent-factory?viewPanel=42"
-  - alert: AgentFactoryCoordinationIntegrationFailed
-    expr: sum by (repository, purpose, result) (clamp_min(maku_factory_coordination_integration_runs_total{result=~"checks_failed|infrastructure_failed"} - (maku_factory_coordination_integration_runs_total offset 15m or maku_factory_coordination_integration_runs_total * 0), 0)) > 0
-    labels:
-      severity: warning
-    annotations:
-      summary: "A {{ $labels.purpose }} integration run on {{ $labels.repository }} ended {{ $labels.result }}"
-      description: "The dependent merge stays held (beforeDependentMerge) or the parent stays incomplete (final); the parent proposes one recovery. checks_failed: the exact heads do not work together. infrastructure_failed: the integration Task escalated, resume it within the plan's maxRuns. kubectl get task -n __NAMESPACE__ -o wide | grep Coordinating"
-      runbook_url: "__DOCS__/operate/factory/#coordination"
-      dashboard: "/d/agent-factory?viewPanel=43"
-  # The checks re-run at each child's admission and resume. The counter also counts a filing refused
-  # for the same reasons, which never had the authority: the description says how to tell them apart.
-  - alert: AgentFactoryCoordinationAuthorizationLost
-    expr: sum by (repository, reason) (clamp_min(maku_factory_coordination_admission_refusals_total{reason=~"repository_permission|repository_not_owned|app_unavailable|class_not_allowed|policy_changed"} - (maku_factory_coordination_admission_refusals_total offset 15m or maku_factory_coordination_admission_refusals_total * 0), 0)) > 0
-    labels:
-      severity: warning
-    annotations:
-      summary: "Coordination on {{ $labels.repository }} was refused: {{ $labels.reason }}"
-      description: "New admission there and in its dependents stops; existing per-repository gates still decide current work. Restore the fence, the App installation, the maintainer's write or the class, then a maintainer of {{ $labels.repository }} authorizes the child again (authorize_child), or revise the plan. A refusal at filing (no child Task yet) is a plan that never had the authority. kubectl get task -n __NAMESPACE__ -o wide | grep Coordinating"
-      runbook_url: "__DOCS__/operate/factory/#coordination"
-      dashboard: "/d/agent-factory?viewPanel=43"
-  # Per primary, not per family: no family label exists, so one moving family hides a stalled
-  # sibling on the same primary.
-  - alert: AgentFactoryCoordinationStalled
-    expr: |
-      (sum by (repository) (maku_factory_tasks{phase="Coordinating"}) > 0)
-      unless on (repository) (
-           sum by (repository) (clamp_min(maku_factory_coordination_families_total - (maku_factory_coordination_families_total offset 24h or maku_factory_coordination_families_total * 0), 0)) > 0
-        or sum by (repository) (clamp_min(maku_factory_coordination_plan_versions_total - (maku_factory_coordination_plan_versions_total offset 24h or maku_factory_coordination_plan_versions_total * 0), 0)) > 0
-        or sum by (repository) (clamp_min(maku_factory_coordination_integration_runs_total - (maku_factory_coordination_integration_runs_total offset 24h or maku_factory_coordination_integration_runs_total * 0), 0)) > 0
-        or sum by (repository) (clamp_min(maku_factory_coordination_wait_seconds_count - (maku_factory_coordination_wait_seconds_count offset 24h or maku_factory_coordination_wait_seconds_count * 0), 0)) > 0
-      )
-    for: 15m
-    labels:
-      severity: warning
-    annotations:
-      summary: "No coordination family on {{ $labels.repository }} has changed state for 24 hours"
-      description: "A parent is Coordinating with no family filed or done, plan version, integration run or ended wait on that primary in 24 hours. It usually waits on a person: a confirmation, a child authorization or the one recovery the parent page shows. kubectl get task -n __NAMESPACE__ -o wide | grep Coordinating, then the parent's room page."
-      runbook_url: "__DOCS__/operate/factory/#coordination"
-      dashboard: "/d/agent-factory?viewPanel=43"
   # A model served a run with no meter.prices row: the run is held to its token caps, never metered
--- a/charts/agent-factory/tests/monitoring/factory.test.yaml
+++ b/charts/agent-factory/tests/monitoring/factory.test.yaml
@@ -1,2 +1,2 @@
-# maku-factory under promtool, but coordination (coordination.test.yaml). Ported from ai-native-ref at
+# maku-factory under promtool. Ported from ai-native-ref at
 # 1529b3b: test-agent-factory-budget-alerts.sh, test-agent-merge-regression-alert.sh and
````

- [ ] **Step 5: Take it out of the charts' own notes**

````diff
--- a/charts/agent-factory/values-slack.example.yaml
+++ b/charts/agent-factory/values-slack.example.yaml
@@ -83,3 +83,3 @@ maku:
         sponsored:
-          # repositories bounds chat project reads and coordination families (empty fails closed).
+          # repositories bounds chat project reads (empty fails closed).
           - name: slack-app
--- a/charts/maku-factory/README.md
+++ b/charts/maku-factory/README.md
@@ -57,3 +57,3 @@ uid and nobody else.
 | `clusterDomain` | `cluster.local` | The cluster's DNS domain, for the Certificate's names |
-| `config` | `{}` | The factory config, rendered through `tpl` (`{{ .Release.Namespace }}` works). An empty config, one that is not YAML, has an unknown key or a duplicated `coordination`/`hardening` block fails the start at once. A config that serves nothing until the `Factory`, `Repository`, `MergePolicy` and `Routine` resources are applied does not fail the start: the pod stays live and unready, `/readyz` saying `waiting for a servable config`, and starts once they are |
+| `config` | `{}` | The factory config, rendered through `tpl` (`{{ .Release.Namespace }}` works). An empty config, one that is not YAML, has an unknown key or a duplicated `hardening` or `routines` block fails the start at once. A config that serves nothing until the `Factory`, `Repository`, `MergePolicy` and `Routine` resources are applied does not fail the start: the pod stays live and unready, `/readyz` saying `waiting for a servable config`, and starts once they are |
 
@@ -117,3 +117,3 @@ catalogue and `repositories` without a rollout. A repository a change adds that
 installation, a merger key) is retried every minute, as is a served one whose merger reconnect
-failed. The startup keys (`policyManagement`, `coordination`, `hardening`, `intake`, `api` including
+failed. The startup keys (`policyManagement`, `hardening`, `intake`, `api` including
 `api.systemIssuerMode`, `skillScan`, `skills.trustedSources`, `runs`, `sandbox`, `demo`, `broker`,
--- a/charts/maku-slack/README.md
+++ b/charts/maku-slack/README.md
@@ -7,3 +7,3 @@ or alone beside a broker and a factory that name it:
 - the broker's `broker.webhooks` entry for its `:8081` (`existingSecret` = this chart's `webhookSecret`, including `room.team_comment` for bidirectional Team sync, `project.updated` for live Project cards, and `routine.paused` for upkeep channels);
-- `human.mcp.sponsored` on the broker (with `repositories` listing the repositories the Slack App reads for Project cards and coordination views) and `config.api.sponsored` on the factory, both naming `principal`.
+- `human.mcp.sponsored` on the broker (with `repositories` listing the repositories the Slack App reads for Project cards) and `config.api.sponsored` on the factory, both naming `principal`.
 
````

- [ ] **Step 6: Make the generated files**

```bash
task crd:gen
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
```

- [ ] **Step 7: Run the tests and see them pass**

```bash
go build ./...
go vet ./...
go test ./api/... ./schemas/... ./internal/install/... -count=1
```

```bash
bash charts/agent-factory-crds/tests/render.sh
bash charts/agent-factory/tests/monitoring.sh
bash charts/agent-factory/tests/monitoring/dashboards.sh
! git grep -inE 'coordination|coordinating' -- api config/crd charts internal/factory/reconciler ':!charts/agent-factory/vendor' | grep -v 'coordination\.k8s\.io'
```

Expected: PASS, and the last command prints nothing.

- [ ] **Step 8: Commit**

```bash
git add -A api config/crd charts internal/factory/reconciler/testdata
git commit -m "feat(crd)!: drop the coordination fields, phase, alerts and panels"
```

## Task 7: The refusals, the reader pages and the lasting check

**Files:**
- Delete: `website/content/docs/concepts/multi-repository.md`, `website/content/docs/use/repositories/multi-repository.md` and their two diagrams (`.drawio` and `.svg`)
- Modify: `internal/factory/config/workflows.go`, `internal/config/config.go`, `charts/maku-core/templates/{_helpers.tpl,broker-config.yaml}`, `charts/maku-factory/templates/configmap.yaml`, `hack/names.sh`, `AGENTS.md`, and the 35 reader pages of Steps 7 to 9
- Test: `internal/factory/config/workflows_test.go`, `internal/config/config_test.go`, `charts/maku-core/tests/render.sh`, `charts/maku-factory/tests/render.sh`, `hack/names_test.sh`

**Interfaces:**
- Consumes: `refuseRemoved(raw []byte) error` of `internal/config`, `refuseRemoved(top map[string]json.RawMessage) []error` of `internal/factory/config`
- Produces: `var ErrCoordinationRemoved` in `internal/factory/config`, which both loaders return; the chart template `ap.refuseCoordination`; the page anchor `/docs/operate/upgrading/#coordination-removed`

- [ ] **Step 1: Write the failing tests**

`coordination:` with nothing after it is a leftover too, so a file with it is refused as well.

````diff
--- a/internal/config/config_test.go
+++ b/internal/config/config_test.go
@@ -1214,2 +1214,13 @@ func TestPlanClassesRemoved(t *testing.T) {
 
+// A leftover coordination block stops the start by name, mode: off and an empty block included.
+func TestCoordinationRemoved(t *testing.T) {
+	const want = "coordination was removed: a project groups the issues of one feature across repositories. " +
+		"Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)"
+	for _, block := range []string{"coordination: {mode: off}\n", "coordination: {mode: plan}\n", "coordination:\n"} {
+		if _, err := Load(write(t, block+valid)); err == nil || !strings.Contains(err.Error(), want) {
+			t.Errorf("%q: got %v", block, err)
+		}
+	}
+}
+
 func TestStartDefaultsOnWithPlanner(t *testing.T) {
--- a/internal/factory/config/workflows_test.go
+++ b/internal/factory/config/workflows_test.go
@@ -118,5 +118,11 @@ func removedIn(err error, want string) bool {
 
-// WF9, WF13: each setting release N warned about is refused, naming what to write instead.
+// WF9, WF13: each setting release N warned about is refused, naming what to write instead. So is a
+// leftover coordination block, mode: off and an empty block included.
 func TestRemovedSettingsRefused(t *testing.T) {
+	const coordination = "coordination was removed: a project groups the issues of one feature across repositories. " +
+		"Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)"
 	for y, want := range map[string]string{
+		"coordination: {mode: off}\n":                         coordination,
+		"coordination: {mode: plan}\n":                        coordination,
+		"coordination:\n":                                     coordination,
 		"templates: {trio: {roles: [implementer]}}\n":         "templates.trio: removed",
````

````diff
--- a/charts/maku-core/tests/render.sh
+++ b/charts/maku-core/tests/render.sh
@@ -1031,2 +1031,6 @@ bad 'learning was removed' --set learning.enabled=true
 bad 'learning was removed' --set learning.enabled=false
+# So is coordination: a leftover block fails the render, mode: off included.
+gone='coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)'
+bad "broker.$gone" --set broker.coordination.mode=plan
+bad "broker.$gone" --set-json 'broker.coordination={"mode":"off"}'
 # The Projects view: human.projects is absent by default in both modes; broker.human.projects.enabled
--- a/charts/maku-factory/tests/render.sh
+++ b/charts/maku-factory/tests/render.sh
@@ -270,2 +270,6 @@ refuse 'config.hardening.publisher.octoSTS was removed in v4 step 8' --set confi
 refuse 'config.runs.group cloud.ogenki.io, cloud-native-ref'"'"'s Crossplane AgentRun, was removed in v4 step 8 (D5)' --set config.runs.group=cloud.ogenki.io
+# Coordination is gone: a leftover block is refused by name, mode: off included.
+gone='config.coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)'
+refuse "$gone" --set config.coordination.mode=plan
+refuse "$gone" --set-json 'config.coordination={"mode":"off"}'
 refuse 'config.github.agentsAppIDFile and apps.agents.existingSecret' --set apps.agents.existingSecret=x --set config.github.agentsAppIDFile=/a
````

- [ ] **Step 2: Run them and see them fail**

```bash
go test ./internal/config -run TestCoordinationRemoved -count=1
```

Expected: FAIL. `config_test.go:1221: "coordination: {mode: off}\n": got config …/config.yaml: error unmarshaling JSON: while decoding JSON: json: unknown field "coordination"`. The broker stops, but does not say what to do.

```bash
go test ./internal/factory/config -run TestRemovedSettingsRefused -count=1
```

Expected: FAIL. `workflows_test.go:137: coordination: {mode: off}`, then `: got config: json: unknown field "coordination"`

```bash
bash charts/maku-factory/tests/render.sh
```

Expected: FAIL. `FAIL: --set config.coordination.mode=plan must not render`

```bash
bash charts/maku-core/tests/render.sh
```

Expected: FAIL. `FAIL: --set broker.coordination.mode=plan must not render`: this chart would drop the block without a word.

- [ ] **Step 3: Refuse a leftover block**

The broker's loader already uses the factory's config package, so one error serves both.

````diff
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -1106,6 +1106,7 @@ func Load(path string) (Config, error) {
 // refuseRemoved names a key a later release removed, with what replaced it, so the file fails on
-// what it means rather than on an unknown field: human.intake.plan.classes (WF13).
+// what it means rather than on an unknown field: coordination, and human.intake.plan.classes (WF13).
 func refuseRemoved(raw []byte) error {
 	var top struct {
-		Human struct {
+		Coordination json.RawMessage `json:"coordination"`
+		Human        struct {
 			Intake struct {
@@ -1118,2 +1119,5 @@ func refuseRemoved(raw []byte) error {
 	}
+	if top.Coordination != nil {
+		return fconfig.ErrCoordinationRemoved
+	}
 	if _, ok := top.Human.Intake.Plan["classes"]; ok {
--- a/internal/factory/config/workflows.go
+++ b/internal/factory/config/workflows.go
@@ -8,2 +8,3 @@ import (
 	"encoding/json"
+	"errors"
 	"fmt"
@@ -628,7 +629,15 @@ const upgradeNotes = "https://maku.build/docs/operate/upgrading/#workflows-name-
 
+// ErrCoordinationRemoved is returned when the factory's or the broker's file carries a coordination
+// block, mode: off included.
+var ErrCoordinationRemoved = errors.New("coordination was removed: a project groups the issues of one feature across repositories. " +
+	"Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)")
+
 // refuseRemoved names each setting of the workflows design that release N warned about and release
-// N+1 refuses (WF9, WF13), with what to write instead, so the file fails on what it means rather
-// than on an unknown field.
+// N+1 refuses (WF9, WF13), with what to write instead, and a leftover coordination block, so the file
+// fails on what it means rather than on an unknown field.
 func refuseRemoved(top map[string]json.RawMessage) []error {
 	var errs []error
+	if _, ok := top["coordination"]; ok {
+		errs = append(errs, ErrCoordinationRemoved)
+	}
 	removed := func(path, instead string) {
````

````diff
--- a/charts/maku-core/templates/_helpers.tpl
+++ b/charts/maku-core/templates/_helpers.tpl
@@ -343,2 +343,11 @@ strict config loader would only crash-loop on an unknown field. */}}
 
+{{/* Coordination is gone: a leftover broker.coordination, mode: off included, is refused here, by name:
+the chart's schema takes unknown keys, so it would drop the block without a word. */}}
+{{- define "ap.refuseCoordination" -}}
+{{- $b := .Values.broker | default dict -}}
+{{- if and (hasKey $b "coordination") (not (kindIs "invalid" $b.coordination)) -}}
+{{- fail "broker.coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)" -}}
+{{- end -}}
+{{- end -}}
+
 {{/* The human.slack* blocks human.chat replaced (#847): refused here, by name, since the broker's strict
--- a/charts/maku-core/templates/broker-config.yaml
+++ b/charts/maku-core/templates/broker-config.yaml
@@ -1,2 +1,3 @@
 {{- include "ap.refuseLearning" . -}}
+{{- include "ap.refuseCoordination" . -}}
 {{- $b := .Values.broker -}}
--- a/charts/maku-factory/templates/configmap.yaml
+++ b/charts/maku-factory/templates/configmap.yaml
@@ -9,2 +9,5 @@
 {{- end -}}
+{{- if hasKey $cfg "coordination" -}}
+{{- fail "config.coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)" -}}
+{{- end -}}
 {{- /* v4 step 8 (D8): the ZITADEL reader is removed; the broker's GitHub account links are the only
````

- [ ] **Step 4: Run the tests and see them pass**

```bash
go test ./internal/config ./internal/factory/config ./internal/factory/configsource -count=1
bash charts/maku-factory/tests/render.sh
bash charts/maku-core/tests/render.sh
```

Expected: PASS

- [ ] **Step 5: Write the failing test of the lasting check**

````diff
--- a/hack/names_test.sh
+++ b/hack/names_test.sh
@@ -65,2 +65,17 @@ grep -q '^docs/bad-site.md:1:' <<<"$out" || { echo "names.sh missed docs/bad-sit
 if grep -qE 'ok-group\.md|superpowers' <<<"$out"; then echo "the CRD group or the history was refused: $out"; exit 1; fi
+# Coordination was removed: its name is refused, in any case, outside the history, the upgrade note and
+# the refusals of a leftover block; the Kubernetes Lease group and the plain verb pass.
+mkdir -p "$tmp/website/content/docs/operate" "$tmp/internal/config"
+printf 'coordination: {mode: off}\n' > "$tmp/bad-coordination.yaml"
+printf 'const PhaseWaiting = "Coordinating"\n' > "$tmp/bad-phase.go"
+printf 'type CoordinationPlan struct{}\n' > "$tmp/bad-type.go"
+printf '  - apiGroups: [coordination.k8s.io]\nreuse the work or coordinate with its author\n' > "$tmp/ok-lease.yaml"
+printf '## Coordination is gone\n' > "$tmp/website/content/docs/operate/upgrading.md"
+printf 'if top.Coordination != nil {\n' > "$tmp/internal/config/config.go"
+printf 'coordination in an old plan\n' > "$tmp/docs/superpowers/plans/coordination.md"
+out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
+for f in bad-coordination.yaml bad-phase.go bad-type.go; do
+  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
+done
+if grep -qE 'ok-lease|upgrading\.md|internal/config|superpowers' <<<"$out"; then echo "an allowed use of the name was refused: $out"; exit 1; fi
 # Local agent worktrees under .claude/ are copies of the tree: the gates must never read them (S-11).
````

```bash
bash hack/names_test.sh
```

Expected: FAIL. `names.sh missed bad-coordination.yaml`

- [ ] **Step 6: Refuse the name outside history**

````diff
--- a/hack/names.sh
+++ b/hack/names.sh
@@ -37,2 +37,13 @@ old_site='https?://maku\.ogenki\.io'
 slack_allow=(':!docs/upgrading.md' ':!website/content/docs/operate/upgrading.md' ':!internal/metrics/metrics_test.go' ':!internal/app/slackapp/slackapp_test.go')
+# Coordination is gone: a project groups the issues of one feature. Only the history, the upgrade note, the
+# refusals of a leftover block with their tests, and the chat-threads column kept for one release still
+# name it. Kubernetes' own API group, coordination.k8s.io, passes.
+coordination='coordination|coordinating'
+coordination_allow=(':!website/content/docs/operate/upgrading.md'
+  ':!internal/config/config.go' ':!internal/config/config_test.go'
+  ':!internal/factory/config/workflows.go' ':!internal/factory/config/workflows_test.go'
+  ':!charts/maku-core/templates/_helpers.tpl' ':!charts/maku-core/templates/broker-config.yaml' ':!charts/maku-core/tests/render.sh'
+  ':!charts/maku-factory/templates/configmap.yaml' ':!charts/maku-factory/tests/render.sh'
+  ':!internal/store/chatthreads.go' ':!internal/store/chat_test.go' ':!internal/store/migrations'
+  ':!charts/agent-factory/vendor' ':!config/agentgateway')
 # The instruments keep their old strings in Go; the exporter serves maku_ names only (v0.31.0). The
@@ -54,3 +65,4 @@ hits="$( { git grep --untracked -nIE "$artifacts" -- . "${allow[@]}" | grep -vF
           git grep --untracked -nIE "$slack_metrics" -- . "${allow[@]}" "${slack_allow[@]}" || true
-          git grep --untracked -nIE "$old_site" -- . "${allow[@]}" || true; } )"
+          git grep --untracked -nIE "$old_site" -- . "${allow[@]}" || true
+          git grep --untracked -niIE "$coordination" -- . "${allow[@]}" "${coordination_allow[@]}" | grep -vF coordination.k8s.io || true; } )"
 if [ -n "$hits" ]; then
````

```bash
bash hack/names_test.sh
```

```bash
bash hack/names.sh
```

Expected: FAIL. It prints 142 lines of 37 files: `AGENTS.md`, 32 reader pages and the four files of the two diagrams. They are the work of Steps 7 to 9.

- [ ] **Step 7: Delete the two pages, and send their addresses to the projects page**

The two pages had two older addresses of their own. All four now lead to the projects page.

```bash
git rm -q website/content/docs/concepts/multi-repository.md website/content/docs/use/repositories/multi-repository.md
git rm -q website/static/images/diagrams/docs-concepts-multi-repository-multi-repository.{drawio,svg}
git rm -q website/static/images/diagrams/docs-use-repositories-multi-repository-what-a-coordination-plan-holds.{drawio,svg}
```

````diff
--- a/website/content/docs/concepts/projects.md
+++ b/website/content/docs/concepts/projects.md
@@ -3,3 +3,3 @@ title: "Projects"
 weight: 65
-description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and how it differs from multi-repository coordination."
+description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and what it is not."
 diataxis: explanation
@@ -62,6 +62,2 @@ listed. When GitHub cannot be read, the page keeps the last answer and says how
 
-- **Not coordination.** [Multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}})
-  plans one change across two repositories, with a versioned plan and confirmations. A project
-  holds any number of issues and plans nothing. A coordination family whose issue sits under an
-  umbrella shows inside that project.
 - **Not a GitHub Project.** GitHub's Projects are boards and tables over issues. A maku project is
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -5,2 +5,7 @@ weight: 60
 diataxis: how-to
+aliases:
+  - /docs/use/repositories/multi-repository/
+  - /docs/concepts/multi-repository/
+  - /docs/guide/multi-repository/
+  - /docs/multi-repository/
 description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, hand each one to the factory, and follow the whole feature on one page."
@@ -138,13 +143 @@ Maku links an issue for you only when you could add it yourself on GitHub: you n
 access to the umbrella's repository and to the repository the issue is in.
-
-## Project or coordination?
-
-| | Project | [Coordination]({{< relref "/docs/use/repositories/multi-repository.md" >}}) |
-|---|---|---|
-| Groups | Any number of issues, up to 100, in repositories of one owner | One change in two repositories |
-| Made by | A label on an umbrella issue, and GitHub's sub-issues | A coordination plan the factory writes and you confirm |
-| Starts runs | Never; each sub-issue is labelled on its own | In the order its plan sets |
-| Holds | Progress, what needs you, pull requests, cost | A versioned plan, dependencies, recovery |
-
-Use a project to see a feature; use coordination when two repositories must change together.
-A coordination family can sit inside a project.
````

- [ ] **Step 8: Say what to do at the upgrade**

The command was run against a local API server with the old CRD. It deleted the parents and the integration tasks, and left every child and ordinary task. With the new CRD it finds nothing, and a parent that was left can still be stopped or deleted.

The bullet on `mode: execute` was tried too. The old factory rejects a waiting child as soon as its parent is gone, with the reason `coordination_parent_missing`. The new one starts an implementer for a task that never ran.

````diff
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -45,2 +45,3 @@ a cluster.
 - [How an upgrade runs](#upgrade-flow)
+- [Coordination is gone](#coordination-removed)
 - [Recommendations and five new advice migrations](#recommendations)
@@ -128,2 +129,43 @@ a cluster.
 
+## Coordination is gone {#coordination-removed}
+
+**Breaking.** Coordination, which planned one change across two repositories, is removed. A
+[project]({{< relref "/docs/use/repositories/projects.md" >}}) groups the issues of one feature across repositories.
+
+**Before you upgrade**, and before the CRDs change, delete the coordination tasks the factory stored. To see the list
+first, leave out the last `|` and the `xargs` line:
+
+```bash
+kubectl get tasks.maku.ogenki.io -A -o json |
+  jq -r '.items[] | select(.spec.kind) | "\(.metadata.namespace) \(.metadata.name)"' |
+  xargs -r -n2 kubectl delete tasks.maku.ogenki.io -n
+```
+
+- **If you ran `mode: execute`**, let every family that has started finish first, or stop its tasks. The factory you leave
+  rejects a waiting child once its parent is gone, and the new one takes an unfinished integration task for an ordinary
+  task, and runs it.
+- **What it deletes.** The parents and their integration tasks. The children stay, and every room keeps its history. Once
+  the CRDs are upgraded the command finds nothing, because `spec.kind` is gone. A parent you forgot starts nothing, but
+  the factory logs an error about it until you delete it by name. To find it:
+  `kubectl get tasks.maku.ogenki.io -A | grep Coordinating`.
+- **The config.** Remove the `coordination` block from the factory's config (`maku-factory.config.coordination`) and from
+  the broker's (`maku.broker.coordination`), even with `mode: off`. The charts refuse to render with it, and the factory
+  and the broker refuse to start with it in a file you manage by hand.
+- **CRDs and GitOps.** `spec.kind`, `spec.coordination`, `spec.coordinationParent`, `spec.integration`,
+  `spec.coordinationArtifacts`, `status.coordination` and `status.result` leave the `Task` CRD, with the source
+  `coordination` and the phase `Coordinating`.
+- **The broker's Role** no longer reads tasks and ConfigMaps in the release namespace.
+- **The database.** `chat_threads` keeps its `coordination` column in this release, unread, so a rollback finds it. The
+  next minor release drops it.
+- **Removed.** The MCP tools `coordination_plan`, `coordination_draft`, `coordination_checkout`, `coordination_open` and
+  `room_integration`, `maku coordination checkout`, the `/api/coordinations/*` and `/v1/coordinations/*` routes, the
+  coordination panel of the room page, the four `AgentFactoryCoordination*` alerts with their two dashboard panels, and
+  the `maku_factory_coordination_*`, `maku_rooms_coordination_*` and `maku_slack_coordination_*` metrics.
+
+| Before | Now |
+|---|---|
+| A plan across two repositories: `coordination_plan`, or a Slack mention that names both | One issue in each repository, under one project. A Slack mention that names two repositories is one ordinary request |
+| A final check across the repositories | An ordinary last issue, started once the others are merged |
+| `maku coordination checkout <parent>` | `gh pr checkout <number>` in each repository |
+
 ## Recommendations and five new advice migrations {#recommendations}
````

- [ ] **Step 9: Take it out of the other pages**

````diff
--- a/website/content/docs/concepts/_index.md
+++ b/website/content/docs/concepts/_index.md
@@ -3,3 +3,3 @@ title: Concepts & architecture
 weight: 30
-description: "Vocabulary, service architecture, trust boundaries, factory lifecycle, security threat model, hardening, multi-repository coordination, projects, and end-to-end stories."
+description: "Vocabulary, service architecture, trust boundaries, factory lifecycle, security threat model, hardening, projects, and end-to-end stories."
 ---
@@ -14,3 +14,2 @@ description: "Vocabulary, service architecture, trust boundaries, factory lifecy
   {{< card link="hardening/" title="Hardening" subtitle="Untrusted-input hardening across stages H1–H5 and T5 promotion." >}}
-  {{< card link="multi-repository/" title="Multi-repository coordination" subtitle="Cross-repository plans, confirmations, artifact dependencies, and recovery." >}}
   {{< card link="projects/" title="Projects" subtitle="A feature as one GitHub umbrella issue: what maku mirrors, who sees what, and the limits." >}}
--- a/website/content/docs/concepts/architecture.md
+++ b/website/content/docs/concepts/architecture.md
@@ -184,3 +184,3 @@ the same configuration. Only leader-only work stays leader-only.
 |---|---|
-| The catalogue: `control`, `defaults`, `tiers`, `templates`, `caps`, `budgets`, `facts`, `brief`, `resume`, `scoper`, `loops`, `workflows`, `mergeGuardrails`, `meter.prices`, `triage.controlPercent` | `policyManagement`, `coordination`, `hardening`, `api` (including `api.systemIssuerMode`), `skillScan`, `skills.trustedSources`, `runs`, `sandbox`, `demo`, `broker`, `github`, `factory` |
+| The catalogue: `control`, `defaults`, `tiers`, `templates`, `caps`, `budgets`, `facts`, `brief`, `resume`, `scoper`, `loops`, `workflows`, `mergeGuardrails`, `meter.prices`, `triage.controlPercent` | `policyManagement`, `hardening`, `api` (including `api.systemIssuerMode`), `skillScan`, `skills.trustedSources`, `runs`, `sandbox`, `demo`, `broker`, `github`, `factory` |
 | `repositories`: adding or removing one, and each one's settings, classes and merge rules | `intake`, `meter.url`, `meter.query`, `meter.logsURL`, `meter.throttleQuery`, `meter.throttle`, `poll`, `tracing`, `factoryLogin`, `agentsLogin`, `roomsURL`, `runlore.listen`, `triage.classifierURL` |
@@ -192,3 +192,3 @@ the same configuration. Only leader-only work stays leader-only.
 - Deleting the only `Repository` logs `config not servable, keeping the current one` and keeps the last config until restart.
-- A malformed config file (empty, not YAML, unknown key, or duplicate `coordination`/`hardening` block) or a `Forbidden` list response fails startup immediately. With no CRDs installed, the factory runs from the file alone and picks up CRDs installed later on resync.
+- A malformed config file (empty, not YAML, unknown key, or duplicate `hardening` or `routines` block) or a `Forbidden` list response fails startup immediately. With no CRDs installed, the factory runs from the file alone and picks up CRDs installed later on resync.
 - Each task records `status.configGenerations` (`factory`, `repository`, `mergePolicy`) beside `configHash` for audit while reading the current live configuration on each decision.
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -78,3 +78,3 @@ A task's phase appears in `kubectl get tasks` and in its room summary. Any open
 
-Idempotency keys prevent replaying one request; `intake.overlap.mode` (`off` by default, `shadow`, or `enforce`) checks whether two distinct **issue, sponsored API, or routine** tasks pursue the same outcome (split, coordination, adopted and RunLore tasks are excluded).
+Idempotency keys prevent replaying one request; `intake.overlap.mode` (`off` by default, `shadow`, or `enforce`) checks whether two distinct **issue, sponsored API, or routine** tasks pursue the same outcome (split, adopted and RunLore tasks are excluded).
 
--- a/website/content/docs/concepts/hardening.md
+++ b/website/content/docs/concepts/hardening.md
@@ -34,3 +34,3 @@ Stage H1 is untrusted-input hardening's first live stage. Under `mode: audit`, t
 - **A shadow record per write.** When an implementer or tester run ends, the factory reads that run's writes back from GitHub as the agents App within the run's window: pushes, the pull request's title and body (harness footer stripped), comments, labels added and issues opened. It runs T1–T5 in audit on each write and appends one [`output_shadowed`]({{< relref "/docs/reference/room-log.md#output-events" >}}) event holding `would_apply`, `would_refuse` (first T1–T4 finding), or `would_wait` (a push touching a protected path that would wait for approval under H3), with T5 and remaining findings in `audit`. A failed shadow pass is logged and retried on the next reconcile without blocking the task.
-- **`status.inputTrust` on the Task.** Records the lowest author trust the task's runs could read (`min`), per-source counts that enforcement would have withheld (`withheld`), each source's kind and level (`sources`, never content), and `mode: audit`. Split children and integration tasks inherit the parent's `min`.
+- **`status.inputTrust` on the Task.** Records the lowest author trust the task's runs could read (`min`), per-source counts that enforcement would have withheld (`withheld`), each source's kind and level (`sources`, never content), and `mode: audit`. Split children inherit the parent's `min`.
 - **The agent-guard client.** When `hardening.agentGuard.url` is set, T5 posts written text to `<url>/request`; a `Reject` response is recorded as `injection_suspected` and never decides an audit verdict.
@@ -131,3 +131,3 @@ The runner stores reports via the broker's `POST /v1/drills` ([API]({{< relref "
 
-Stage H5 reports per-repository whether every run reads through author trust and writes only through enforced safe outputs right now. It alters no run behaviour directly; [multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md#execution-prerequisites" >}}) queries it live before every `execute` admission.
+Stage H5 reports per-repository whether every run reads through author trust and writes only through enforced safe outputs right now. It alters no run behaviour.
 
@@ -143,3 +143,3 @@ Stage H5 reports per-repository whether every run reads through author trust and
 
-Any unreadable fact fails closed (`error`). Every 5 minutes the leader updates `maku_factory_hardening_ready{repository}` and `maku_factory_hardening_missing{repository,missing}` (never read back as authority). Operators in the admin group query `GET /v1/hardening/readiness` for `{repository, hardened, missing, drill}`, while the repository's Policies page shows its readers only `hardened` / `not hardened` / `error`, sharing a 60-second per-repository cache with the API route (bypassed by coordination admission).
+Any unreadable fact fails closed (`error`). Every 5 minutes the leader updates `maku_factory_hardening_ready{repository}` and `maku_factory_hardening_missing{repository,missing}` (never read back as authority). Operators in the admin group query `GET /v1/hardening/readiness` for `{repository, hardened, missing, drill}`, while the repository's Policies page shows its readers only `hardened` / `not hardened` / `error`, sharing a 60-second per-repository cache with the API route.
 
--- a/website/content/docs/concepts/security.md
+++ b/website/content/docs/concepts/security.md
@@ -103,13 +103,2 @@ Room roles (`watcher`, `collaborator`, `owner`) are cumulative, the `approver` f
 
-### Coordination parents
-
-A family spans repositories, so the parent room's gate is not enough (v4 MR13). Every read of a
-parent — its view, its summary, its needs, its brief and its checkout document — filters each child
-by the caller's own GitHub read of that child's repository, at the time of the read, with nothing
-cached: `agents-admin` widens nothing, and a missing link, a lookup error or a GitHub error
-withholds the child. A sponsored principal reads only the repositories its
-`human.mcp.sponsored[].repositories` lists. A withheld child is a count, and the family-wide fields
-that could reveal it by prose or by subtraction are cleared with it. The checkout document is served
-only to a caller who reads every child. The unfiltered view never leaves the broker.
-
 ## Private code
@@ -174,3 +163,3 @@ the sandbox:
 
-Repositories progress through four stages before coordination's `execute` admits them ([hardening stages and residuals]({{< relref "/docs/reference/security-controls.md#untrusted-input-hardening-stages-and-residuals" >}})):
+Repositories progress through four stages ([hardening stages and residuals]({{< relref "/docs/reference/security-controls.md#untrusted-input-hardening-stages-and-residuals" >}})):
 
--- a/website/content/docs/status.md
+++ b/website/content/docs/status.md
@@ -160,5 +160,5 @@ One Evidence comment per head stays in sync on the pull request with reviewer ve
 
-{{< status-row title="Projects & multi-repository coordination (`plan` mode)" state="live" tag="opt-in" >}}
-GitHub umbrella issues mirror into `/projects` with per-viewer access filtering, progress, and cost. Cross-repository coordination runs in `plan` mode with zero mutations until execution prerequisites hold.
-{{< status-refs >}}[Projects]({{< relref "/docs/use/repositories/projects.md" >}}) · [Multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}}){{< /status-refs >}}
+{{< status-row title="Projects" state="live" tag="opt-in" >}}
+GitHub umbrella issues mirror into `/projects` with per-viewer access filtering, progress, and cost.
+{{< status-refs >}}[Projects]({{< relref "/docs/use/repositories/projects.md" >}}){{< /status-refs >}}
 {{< /status-row >}}
````

````diff
--- a/website/content/docs/get-started/developer-quickstart.md
+++ b/website/content/docs/get-started/developer-quickstart.md
@@ -33,3 +33,3 @@ maku setup claude      # or codex, opencode (also gemini, cursor, copilot)
 
-`--advanced` registers the relay with the extra tools that work on your disk (`room_checkout`, `room_fork`, `coordination_*`). `--project` writes the entry into the repository instead of your user config, for a team to share.
+`--advanced` registers the relay with the extra tools that work on your disk (`room_checkout`, `room_resume`). `--project` writes the entry into the repository instead of your user config, for a team to share.
 
--- a/website/content/docs/install/_index.md
+++ b/website/content/docs/install/_index.md
@@ -135,3 +135,3 @@ failed read all count as private code. Without it, running tasks finish and new
 refused: see the `PrivateCode` condition, the `private-code` preflight check and the install
-banner ([private code surfaces]({{< relref "/docs/reference/support.md#private-code-surfaces" >}})). Planning into a private repository also needs the planner's internal route ([private repositories]({{< relref "/docs/install/github-apps.md#private-repositories" >}})). Demo mode and [multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}}) remain public-only.
+banner ([private code surfaces]({{< relref "/docs/reference/support.md#private-code-surfaces" >}})). Planning into a private repository also needs the planner's internal route ([private repositories]({{< relref "/docs/install/github-apps.md#private-repositories" >}})). Demo mode remains public-only.
 
--- a/website/content/docs/install/features.md
+++ b/website/content/docs/install/features.md
@@ -65,3 +65,2 @@ files, before you commit.
 | The merge policy catalog (`docs-links`, `deps-patch`, `docs`) | `mergePolicies.catalog.enabled` | on, each policy in shadow until promoted | ([merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}})) |
-| Multi-repository coordination | `maku-factory.config.coordination.mode` and `maku.broker.coordination.mode` | off | public repositories only ([multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}})) |
 
--- a/website/content/docs/install/gateway.md
+++ b/website/content/docs/install/gateway.md
@@ -430,4 +430,4 @@ plus VictoriaMetrics' offset late) gets the fallback verdict, unpriced, never $0
 - the task's spend is not final, so no `spendFinal` is posted;
-- a split family's `familyUSD` and a coordination child's allocation charge the run its whole
-  reservation (its USD run cap, else its token cap at the reference rate), so those caps stay bounded.
+- a split family's `familyUSD` charges the run its whole reservation (its USD run cap, else its
+  token cap at the reference rate), so that cap stays bounded.
 
--- a/website/content/docs/operate/_index.md
+++ b/website/content/docs/operate/_index.md
@@ -31,3 +31,3 @@ and a stop when the fleet is unsafe.
 | [Operating rooms]({{< relref "/docs/operate/rooms.md" >}}) | Checking broker probes, scraping room metrics, querying the room log with SQL, calling the system API, running retention, backing the log up, or ordering an upgrade |
-| [Operating the factory]({{< relref "/docs/operate/factory.md" >}}) | Watching task timings, rolling out outcome-overlap detection, coordination, untrusted-input hardening, spend per identity, sponsored or internal principals, webhooks, or Slack intents in shadow |
+| [Operating the factory]({{< relref "/docs/operate/factory.md" >}}) | Watching task timings, rolling out outcome-overlap detection, untrusted-input hardening, spend per identity, sponsored or internal principals, webhooks, or Slack intents in shadow |
 | [Operating merge policies]({{< relref "/docs/operate/merge-policies.md" >}}) | Reading shadow tallies before a promotion, lifting a demotion, fixing a refused binding, turning on approval reuse or a required `maku/config` check, tuning merge caps |
--- a/website/content/docs/operate/factory.md
+++ b/website/content/docs/operate/factory.md
@@ -3,3 +3,3 @@ title: "Operating the factory"
 weight: 20
-description: "What an operator watches and rolls out on the factory: its metrics, overlap detection, coordination, the hardening stages, spend per identity, sponsored principals, webhooks and Slack intents."
+description: "What an operator watches and rolls out on the factory: its metrics, overlap detection, the hardening stages, spend per identity, sponsored principals, webhooks and Slack intents."
 diataxis: operations
@@ -114,12 +114,2 @@ fresh-run revisions are unchanged.
 
-## Coordination
-
-[Multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}})'s eight series. With
-`coordination.mode: off` none is recorded, so none is served; under `plan` only what drafts and
-confirmations do: plan versions, dropped children, authorization waits and allocations. The Go instruments keep the `agent_factory_` prefix like every factory instrument; the
-exporter serves them as below.
-
-
-The eight series and trace attributes are in [Coordination metrics]({{< relref "/docs/reference/metrics.md#coordination-metrics" >}}).
-
 ## Hardening, non-code outputs
````

````diff
--- a/website/content/docs/reference/alerts.md
+++ b/website/content/docs/reference/alerts.md
@@ -48,6 +48,2 @@ Alert rules shipped in the umbrella chart's `PrometheusRule` `maku` ([Alerts]({{
 | `AgentFactoryRepositoryNotOwned` | `max by (repository) (maku_factory_repository_owned) == 0` | 20 min | The repository's `.github/maku.yaml` on its default branch: absent, unparsable, or naming another factory. A read that fails turns the gauge 0 after 15 min |
-| `AgentFactoryCoordinationRecoveryRequired` | A family has waited on its recovery over 15 min | — | [Coordination]({{< relref "/docs/operate/factory.md#coordination" >}}): act on the parent's one proposed action |
-| `AgentFactoryCoordinationIntegrationFailed` | An integration run ended `checks_failed` or `infrastructure_failed` | — | [Coordination]({{< relref "/docs/operate/factory.md#coordination" >}}) |
-| `AgentFactoryCoordinationAuthorizationLost` | A child's admission was refused for lost authority | — | [Coordination]({{< relref "/docs/operate/factory.md#coordination" >}}) |
-| `AgentFactoryCoordinationStalled` | A primary has a `Coordinating` parent and no family change in 24 h | 15 min | [Coordination]({{< relref "/docs/operate/factory.md#coordination" >}}): it usually waits on a person |
 | `AgentModelUnpriced` | A model served runs without a `meter.prices` row | — | [Budget signals]({{< relref "/docs/operate/failures.md#budget-signals" >}}) |
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -679,30 +679,2 @@ access and role check as `GET /v1/ws`, whose replay filters nothing per viewer e
 
-### `GET /api/coordinations/{task}`
-
-A coordination parent's family (v4 MR13), as this caller may read it. Registered only while the
-broker has a coordination reader (`coordination.mode` not `off`); off, the path is a 404.
-
-| Step | What happens | Refusal |
-|---|---|---|
-| Parent | The parent room's ordinary gate, as `GET /api/rooms/{id}/summary` applies it (an admin passes) | the room's 404 or 503 |
-| Core view | Read live, uncached, never served as read | 404 not a parent; 503 `coordination view unavailable` |
-| Each child | A human's own linked login and GitHub read of **that child's** repository; a sponsored principal's `human.mcp.sponsored[].repositories`. No admin path; a missing link or any error withholds the child | — |
-
-The answer is the core `CoordinationView` with `restrictedChildren` added. A withheld child is only
-counted: its plan entry, authorization, live state, artifacts, merge-order entry, incidents, any
-recovery naming it, every integration attempt with it as a subject and every reference to it are
-removed, and with one withheld the family budget, the primary rationale, the integration acceptance
-and every child's integration acceptance and release are cleared too. The room summary carries the
-same value as `coordination`, and its flow as `flow.coordination`; `needs/v1` adds the parent's own
-`plan_confirmation` and `recovery` items, anchored on `<parent room>#coordination`.
-
-### `GET /api/coordinations/{task}/checkout`
-
-The family's `coordination-checkout/v1` document (MR14), all or nothing: the core
-`CheckoutManifest` (each child's repository, room, issue and PR URL, dependencies, produced and
-consumed landed artifacts, and exactly one of `headSHA` or `mergeCommitSHA`) plus the integration
-attempts. `worktree` is the child id until `maku` fills its path. A caller missing any child gets
-the 404 an unreadable room gets; a family not at one valid commit per child is a 409
-`checkout_not_ready`.
-
 ### The policy routes
@@ -1023,3 +995,3 @@ With `human.mcp.direct.enabled`, `/mcp` also accepts access tokens issued to `hu
 
-A direct-connection token approves nothing. Every merge, push, or spend approval route—including approval-memory grants, policy promotions and exceptions, coordination confirmations, chat and Slack decisions, and the room WebSocket decide act—answers `403 mcp_no_approval`, counted in `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}`.
+A direct-connection token approves nothing. Every merge, push, or spend approval route—including approval-memory grants, policy promotions and exceptions, chat and Slack decisions, and the room WebSocket decide act—answers `403 mcp_no_approval`, counted in `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}`.
 
@@ -1071,3 +1043,3 @@ disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve
 | `inbox` | any member; a sponsored principal, the rooms it watches | `since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?`, `project?` (a project, [named in one of three ways](#filing-into-a-project)), `scope?` (`"mine"` default or `"team"`) | The caller's needs across the rooms they may read (including unread Team `@mentions`), as `needs/v1`, as the text and as `structuredContent`: [`GET /api/needs`](#get-apineeds)'s `{apiVersion, scope?, items, teamItems?, cursor, access, unread?}`, item for item and in the same order. With `scope: "team"`, appends open actionable teammate needs under **Team needs you can unblock**. It decides nothing: each item's `action` is a link — a merge on GitHub, an approval on the room page. When `human.needs.enabled` is off, or nothing waits, the text is instead the table of the caller's own tasks (the rows of `GET /api/rooms` for issues they filed or labelled and pull requests they authored or review) and `items` is empty |
-| `task` | a reader of the room; a sponsored principal, its own task's room | `task` (the 8-character room id), `since?` (`seq:N`, the `cursor` of the last call, or an RFC 3339 instant) | Where one task stands, as the text (Markdown) and as `structuredContent`, `task/v1`: `{apiVersion, room, url?, since?, text, cursor, author?, teamComments?, status, runs?, needsYou?, coordination?, question?, items?, more?, canStart, canStartWhy?, untrusted: true}`. It is the room's [summary](#get-apiroomsidsummary) card (state, `By @login`, budget, the merge gate's decision once the pull request has been evaluated), what needs you, the scoper's `question` (`{text, recommended}`) when one is open, up to 3 newest read-only `team_comment` entries in `teamComments` (each clipped to 200 UTF-8 runes, inert-escaped, `via`-tagged, always under `untrusted: true`; omitted on restricted stubs), and the milestones since `since` (without one, the last 24 hours; at most 2,000 events scanned, `more > 0` says there is more to read). Pass `cursor` back as `since`: a cursor past the room's last event is clamped to it. `canStart` is true when `human.mcp.start` offers start for the task's repository (with a planner, one it serves: the factory catalog's repositories, narrowed by `human.intake.plan.repositories` when set) and the caller writes to it on GitHub; else `canStartWhy` is `repository_not_offered`, `access_unwired` (no `human.access` check wired), `sponsored` (a sponsored caller), `not_linked`, `no_write` (read only, or the GitHub App cannot see the repository) or `unverified` (the check or the catalog read failed). The broker logs a refused start once per caller and repository. A fork's copied events are not its own milestones. No MCP tool writes `team_comment` |
+| `task` | a reader of the room; a sponsored principal, its own task's room | `task` (the 8-character room id), `since?` (`seq:N`, the `cursor` of the last call, or an RFC 3339 instant) | Where one task stands, as the text (Markdown) and as `structuredContent`, `task/v1`: `{apiVersion, room, url?, since?, text, cursor, author?, teamComments?, status, runs?, needsYou?, question?, items?, more?, canStart, canStartWhy?, untrusted: true}`. It is the room's [summary](#get-apiroomsidsummary) card (state, `By @login`, budget, the merge gate's decision once the pull request has been evaluated), what needs you, the scoper's `question` (`{text, recommended}`) when one is open, up to 3 newest read-only `team_comment` entries in `teamComments` (each clipped to 200 UTF-8 runes, inert-escaped, `via`-tagged, always under `untrusted: true`; omitted on restricted stubs), and the milestones since `since` (without one, the last 24 hours; at most 2,000 events scanned, `more > 0` says there is more to read). Pass `cursor` back as `since`: a cursor past the room's last event is clamped to it. `canStart` is true when `human.mcp.start` offers start for the task's repository (with a planner, one it serves: the factory catalog's repositories, narrowed by `human.intake.plan.repositories` when set) and the caller writes to it on GitHub; else `canStartWhy` is `repository_not_offered`, `access_unwired` (no `human.access` check wired), `sponsored` (a sponsored caller), `not_linked`, `no_write` (read only, or the GitHub App cannot see the repository) or `unverified` (the check or the catalog read failed). The broker logs a refused start once per caller and repository. A fork's copied events are not its own milestones. No MCP tool writes `team_comment` |
 | `project` | any human member (sponsored principals receive `project_unknown`) | `project?` (8-character id, `owner/name#N` or umbrella issue URL; omit to list projects), `closed?` (boolean, include closed projects when listing) | Read-only project view. Without `project`, renders open visible projects and returns `{projects, access, untrusted: true}`. With `project`, resolves the selector and renders the consolidated detail block (progress, members by repository with `By @login`, room-less issues, pull requests, needs, cost when `restricted == 0`, and restricted/unserved/truncated counts) alongside `project/v1` fields (`{...View, access, untrusted: true}`). Missing, unreadable or switched-off projects all answer `project_unknown` |
@@ -1077,5 +1049,4 @@ disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve
 | `intent_classify` | **Retired (no-op):** no longer listed on `/mcp`; `human.chat.intents` logs a one-time deprecation warning at startup and never calls the model gateway ([`intent_classify`](#intent_classify-on-mcp)) | — | — |
-| `coordination_plan` | any caller, when `human.intake.plan.enabled` and `coordination.mode` is not `off` | `text`, `candidates` (2 to 20), `primary`, `context?`, `id?`, `version?`, and a sponsored principal's `on_behalf_of` | A validated two-repository `CoordinationPlan`, its hash, diagnostics and the attempt's planning record. One call on the planner's route; it files nothing ([coordination](#coordination-on-mcp)) |
 
-`maku mcp --advanced` also lists `room_checkout`, `coordination_checkout` and `coordination_open`, which it serves on the developer's machine; it changes nothing else in the broker's list.
+`maku mcp --advanced` also lists `room_checkout` and `room_resume`, which it serves on the developer's machine; it changes nothing else in the broker's list.
 
@@ -1389,26 +1360,2 @@ nothing: the factory starts a task only from a maintainer's label, or from a sta
 
-### Coordination on `/mcp`
-
-`coordination_plan` (v4 MR4) plans one change across two public repositories on the planner's own
-route: the same call, the same requester resolution, the same guard and the same daily counter as
-`handoff`. It is listed only while `human.intake.plan.enabled` and the top-level
-`coordination.mode` is `plan` or `execute`; `off`, the default, lists nothing. The block is the
-factory's (`{mode, publicOnly: true, maxChildren: 2}`), read with the same rules, and `config.Load`
-refuses a mode other than `off` without the planner.
-
-| Step | What happens | Refusal |
-|---|---|---|
-| Arguments | Closed: no file, confirm, merge, role or budget argument | `invalid_arguments` |
-| Requester and primary | Resolved as `handoff` does; the requester must write `primary` | `not_linked`, `no_write`, `repository_not_allowed` |
-| Every other candidate | Served by `human.intake.plan.repositories` and public, before any text leaves | `private_repository_unsupported`, `repository_not_allowed`, `repository_unverified` |
-| Daily slot | One of `human.intake.plan.dailyPlans`, shared with `handoff` | `daily_plans_reached` |
-| One call | The model proposes the reading only; it may not name roles, a tier, a maintainer or money | `planner_invalid`, `planner_timeout`, `planner_unavailable` |
-| Composition | Children's roles (the class's, without `scoper`) and allocation (its ceiling) from the class table; one run is a tenth of it; planning and each of 4 integration runs cost one run of the primary's class; `coordination.Validate` in plan mode | a coordination reason, such as `policy_unresolved` or `invalid_plan`, with its field |
-
-The result is `{plan, hash, diagnostics, planning}`: `hash` is the plan's canonical SHA-256 (64 hex,
-no prefix), `diagnostics` notes an incomplete one-child draft and each maintainer proposed as the
-requester, and `planning` is `{attemptID, effectiveRequester}`. It writes nothing: no issue, Task,
-run, room, label or record. The factory re-resolves every child at its own repository's policy when
-the plan is confirmed; that, and filing, are not on `/mcp`.
-
 ### Sponsored principals on `/mcp`
@@ -1420,4 +1367,3 @@ audience (`human.audience` or `human.audienceFile`; [preset: ZITADEL]({{< relref
 else serves it: every other route refuses it, and it never reaches `/v1/runs`. It sees `run_create`,
-`handoff`, `task`, `inbox` and `room_tail`, plus `coordination_plan` when `human.intake.plan.enabled`
-and the top-level `coordination.mode` allow it, and the link tools to `human.chat.providers.slack.principal`; every other tool, `room_fork` among them, is an unknown tool to it.
+`handoff`, `task`, `inbox` and `room_tail`, plus the link tools to `human.chat.providers.slack.principal`; every other tool, `room_fork` among them, is an unknown tool to it.
 It reads a room only as one of its `watcher` members, which the factory adds when it creates its task's
@@ -1518,4 +1464,3 @@ Under a signed transport the broker verifies the signature and the replay fence
 3. **The clicker.** The verified user must be linked (`not_linked`). A thread may already host other
-   rooms: a plan's secondary rooms and a coordination family are followed in the thread they were
-   asked for.
+   rooms: a plan's secondary rooms are followed in the thread they were asked for.
 4. **The plan.** The handoff must be the clicker's own and live (`handoff_expired`), and the card's
@@ -1665,6 +1610,6 @@ is followed in. A thread hosts several rooms, and a room is bound to its thread
 | `PUT /api/chat/threads` | binds `room` (body: `channel`, `thread`, `room`, `repository`, `author`, `filer`, and optional `feedChannel`, `feedMessage`, `pinnedMessage`, `taskID`, `rootMessageId`, `projectId`); `200 ok`. `author` and `filer` may be `""` for an upkeep or universal-feed room. The room must exist (`404 not_found`). The same binding again refreshes the expiry and leaves the other fields to `PATCH`; the room bound to another thread or identity is `409 thread_conflict`; another room of the same thread is not |
-| `PATCH /api/chat/threads/{room}` | sets the fields the body names, among `feedChannel`, `feedMessage`, `pinnedMessage`, `taskID`, `endMessage` (the room's end line), `doneMentioned` (a boolean: its done notification already mentioned), `coordination` (a coordination parent's marker), `rootMessageId` (universal feed root message ts), and `projectId` (associated project id); `""` clears one. `200 ok`, or `404 not_found` |
+| `PATCH /api/chat/threads/{room}` | sets the fields the body names, among `feedChannel`, `feedMessage`, `pinnedMessage`, `taskID`, `endMessage` (the room's end line), `doneMentioned` (a boolean: its done notification already mentioned), `rootMessageId` (universal feed root message ts), and `projectId` (associated project id); `""` clears one. `200 ok`, or `404 not_found` |
 
 A `<thread>` is `{channel, thread, room, repository, author, filer, feedChannel?, feedMessage?,
-pinnedMessage?, taskID?, rootMessageId?, projectId?, endMessage?, doneMentioned?, coordination?,
+pinnedMessage?, taskID?, rootMessageId?, projectId?, endMessage?, doneMentioned?,
 isDM, expiresAt}`. `isDM` is the broker's, from the channel id. Each write pushes the row's expiry
@@ -1722,4 +1667,3 @@ read gate for their own login:
 While the provider's `allowPrivateRepos` is false, a non-public room is a stub in `rooms`, `{room,
-restricted: true, url}`, contributes no need and names no thread. A coordination child's
-authorization names the child's repository, so it is left out too. A restricted room that has
+restricted: true, url}`, contributes no need and names no thread. A restricted room that has
 something waiting on the person is listed as a stub as well. `restrictedCount` counts every
@@ -2440,3 +2384,2 @@ appended, attributed to `agent:<runId>` with the run's role, origin `client`.
 | `room_judge` | implementer | `verdict: met \| not_yet \| impossible`, `reason` (1–1000 bytes), `evidence` (1–20 ids, one line each) | `{seq}` | `message{kind: judge_verdict, verdict, text, evidence}`. The harness calls it (O15) after each completion-judge round, once its own override is applied (a failing check is never `met`); the summary's `status.lastJudge` and `task`'s `judge` milestone show it, the reason as untrusted text. It is the judge's reading, not a decision. It is the harness's alone: the tool is listed and callable only on a request carrying the harness client's `X-Agent-Harness: 1` marker, which the model's own MCP client is configured without, so it is not on the model's tool list and its call is refused `not_permitted`. The marker is not a secret: a command the model runs could send it if it can reach the route with the run's credentials |
-| `room_integration` | triager | `state: passed \| failed`, `reason` (snake_case, 1–64 bytes), `manifestHash` (64-hex) | `{seq}` | `message{kind: integration_result, integration: {state, reason, manifestHash}}`, no text. The harness calls it once at the end of a coordination integration run (v4 MR10, [harness README](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md#coordination-integration)); the factory takes it only from the integration Task's current run, under the manifest hash it holds. Harness-only, as `room_judge` |
 | `room_timings` | all | `phases` (map of `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other` to whole seconds `0–86400`, non-empty), optional `checkRuns` (`0–8`), optional `steps` (`0–10000`) | `{seq}` | `message{kind: run_timings, delivery: none, timings: {phases, checkRuns?, steps?}}`, no text. The harness calls it once as the run ends (best effort, including on `SIGTERM`); the factory folds it into `Task.status.runs[].timings` and Prometheus. Harness-only (`X-Agent-Harness: 1`), never listed to the model |
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -108,3 +108,2 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `checkout <room>` | Checks the room's branch, `agent/<room>`, out into a new git worktree beside the repository you are in, `<repo>.<room>`, and prints its path. It never touches your current checkout, so a dirty tree or your branch is safe, and a second call prints the same path. It refuses outside a checkout of the room's repository, and prints the `gh repo clone` command. When the branch changes files that run code on open or on commit, it lists them and asks `y/N`, and refuses without a terminal ([below](#checking-out-an-agents-branch)) |
-| `coordination checkout <parent> [--workspace owner/name=path]...` | Checks every child of a coordination parent out, each in a detached worktree at the exact commit the parent names (an open PR's head, or a landed merge on the default branch), under `../<repo>.<parent>/<child>`, and writes `maku-coordination.json` there last. The current directory is the primary's clone; `--workspace` names each other repository's clone, and a missing one refuses with its `gh repo clone` command. It never clones, creates or moves a branch, or touches a clone's checkout. A moved head, a merge no longer on the default branch or a changed plan refuses as `checkout_stale`; a second identical call reuses the worktrees; a root left incomplete is reported, never repaired. It asks `y/N` once for every child's files that run code |
 | `watch [<room>] [--project <project>] [--tail N]` | Follows a single room, one line per event (`seq`, who, what, text; shows the last `N` events first, default 50), or with `--project` resolves up to 20 open rooms of a project (by id, `owner/name#N` or umbrella issue URL) and multiplexes their streams under `[repo#issue @author]` prefixes for phase transitions, pull requests, needs, verdicts, handoffs and Team comments. Reconnects after a drop and strips non-printable control characters |
@@ -243,3 +242,3 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 - The broker's operator turns `/mcp` on (`human.mcp.enabled`) and, for the direct connection, `human.mcp.direct.enabled`. Off, `maku mcp` still connects and a tool call says Maku's tools are turned off on this deployment (`turned_off`, [below](#when-maku-cannot-answer)); the `maku` commands print `mcp_off`. `/mcp` accepts `maku`'s own token and, when the direct connection is on, its dedicated public client's token; a web session is refused (`mcp_needs_maku`; an older broker's `mcp_needs_roomctl` is translated).
-- **`maku mcp` is a pass-through.** It adds nothing to the broker's tools except `room_checkout`, `coordination_checkout` and `coordination_open`, which it lists with `--advanced`. It sends your agent no form or roots request of its own.
+- **`maku mcp` is a pass-through.** It adds nothing to the broker's tools except `room_checkout` and `room_resume`, which it lists with `--advanced`. It sends your agent no form or roots request of its own.
 - **`maku` and the broker are released together.** A `maku mcp` newer than its broker answers `start`, `wait`, `answer` and `cancel` with `broker_too_old`: the broker does not serve them yet, and `maku mcp` no longer does. Upgrade the broker first, or keep the `maku` of the broker's release.
@@ -262,6 +261,5 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 - **Task references.** Every tool and prompt that takes a task or room (`task`, `wait`, `answer`, `cancel`, the `task` prompt, and under `--advanced` `room_checkout`) accepts the id, `#<issue>` (the issue only), `PR #<n>` (the PR only), a bare number (an issue or a PR), or a fragment of the task's title (3 characters or more, case-insensitive; not an id or a number). The broker resolves it through your room list, open tasks first and then ended ones. When several match, the tool lists them with their ids and asks, calling nothing.
-- **`--advanced`.** `maku setup <client> --advanced` registers `maku mcp --advanced`, which lists three more tools after the broker's:
+- **`--advanced`.** `maku setup <client> --advanced` registers `maku mcp --advanced`, which lists two more tools after the broker's:
   - `room_checkout {room}` is `maku checkout` for your agent, in the directory `maku mcp` was started in. A branch that changes files which run code is refused: run `maku checkout <room>` in a terminal, which asks you.
-  - `coordination_checkout {parent, workspaces?}` is `maku coordination checkout` for your agent, with the same refusal.
-  - `coordination_open {confirmation}` stores a `coordination_plan` result as its parent's draft, as you. It confirms nothing.
+  - `room_resume {room}` is `maku resume --local` for your agent, with the same refusal: it checks the branch out, writes the brief under `.git/maku/resume/<room>/` and records the takeover in the room. It is refused while a run is live, and starts no agent.
 - **Prompts.** Three prompts are listed: `handoff` (`what`), `task` (`task`, optional) and `inbox` (see [Short commands](#short-commands)). Any other prompt name is an unknown prompt.
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -178,3 +178,2 @@ Broker, bridge and CLI, by pipeline stage:
 | `internal/roomview` | The factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
-| `internal/coordinationwire` | A coordination parent's filtered view as its JSON reads, shared by `roomview` and the Slack adapter |
 | `internal/projectwire`, `internal/projectview` | A project's filtered view as its JSON reads (`project/v1`), and the broker's live read of `Project` objects with the per-viewer filter |
@@ -205,3 +204,2 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
 | Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them; groups and reports only, leader-only, bounded |
-| Tasks | `internal/factory/coordination` | Multi-repository coordination: the versioned plan, confirmations, child and integration admission behind the execution prerequisites |
 | Tasks | `internal/factory/stages` | Ended tasks' per-stage costs and effects folded into the report `maku stages` prints, and a workflow's dry-run |
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -66,3 +66,2 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `brief` | `{ciEvidence}` (`bool`): a revision brief quotes, fenced as untrusted data, the open change requests' comments and the failing checks' annotations | `ciEvidence: false` |
-| `coordination` | `{mode, publicOnly, maxChildren}`: the [multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}}) switch. `mode` is `off`, `plan` or `execute` (a bare YAML `off` reads as the string); `publicOnly: false` is refused; `maxChildren` must be 2 | `mode: off`, `publicOnly: true`, `maxChildren: 2` |
 | `hardening` | `{mode, minAuthorTrust, blockedUsers, labelAllowlist, layers, drills, agentGuard, enforceOutputs, publisher, applier, repositories}`: the [untrusted-input hardening]({{< relref "/docs/concepts/hardening.md" >}}) track; `mode` is `off`, `audit` or `enforce`, and a repository may only make it stricter | `mode: off` |
@@ -201,3 +200,3 @@ The per-run minter gives each run a token scoped to the run's one repository, wi
 permissions its role gets from one table, `minter.Roles` (`internal/factory/minter/roles.go`). The
-scoper and integration runs mint as the triager. "Once enforced" reads the run's own
+scoper's runs mint as the triager. "Once enforced" reads the run's own
 `agents.ogenki.io/safe-outputs` annotation, written when the run is created: a type the factory
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -118,3 +118,3 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 |---|---|---|
-| `message` | `{kind: chat \| review_verdict \| task_state \| progress \| judge_verdict \| integration_result \| task_amended \| skills_pinned \| skill_loaded, text, to[], delivery: none \| queued \| steering, proof?}`. `review_verdict` adds `{verdict: approve \| changes, commit}`, and `pullRequest` and `checks` (additive): `checks` is the acceptance the factory asked the reviewer to check, carried on an approve with no text only. `judge_verdict` adds `{verdict: met \| not_yet \| impossible, evidence[]}`: the harness's completion judge's answer, `text` its reason; and `judgeUsage` (additive), `{model, inputTokens, cachedTokens, outputTokens}`: what the judge used so far in the run, as the harness counted it. `task_amended` is a human's change to the task specification appended only by the broker's `/api/chat/amends` route, with `delivery: none`, 1 to 2 048 bytes (`MaxAmendText`, 2 KiB) of valid UTF-8 text redacted before append, quoted in every subsequent run's fenced brief and mirrored to the GitHub issue; its human author is counted as a prompter for four-eyes on later runs. `skills_pinned` and `skill_loaded` carry a `skill` record and a short broker-written `text` line, never a skill's `SKILL.md` text: `{commit, role, outcome, offered[], refused[{name, code}]}` on `skills_pinned` (the skills pinned to a run at its start and those marked for its role but refused), `{commit, name}` on `skill_loaded`; broker origin only. See [skills for task runs]({{< relref "/docs/use/learning/skills.md" >}}). `proof` (additive optional string, `"signed"` or `"unsigned"`) records how a chat action reached the broker on a chat steer's `delivery: queued` message and on a `task_amended` message; only the broker's chat routes set it (bridges and room acts are refused one). The factory defines `task_state`'s text. `progress` is a run's one-line note for the humans following the room, at most 280 characters, delivered to nobody: the agent's claim, rendered as text | Harness (chat), system callers (`task_state`), room tools (`progress` through `room_progress` only) and humans (including broker chat routes for queued steers and `task_amended`) |
+| `message` | `{kind: chat \| review_verdict \| task_state \| progress \| judge_verdict \| task_amended \| skills_pinned \| skill_loaded, text, to[], delivery: none \| queued \| steering, proof?}`. `review_verdict` adds `{verdict: approve \| changes, commit}`, and `pullRequest` and `checks` (additive): `checks` is the acceptance the factory asked the reviewer to check, carried on an approve with no text only. `judge_verdict` adds `{verdict: met \| not_yet \| impossible, evidence[]}`: the harness's completion judge's answer, `text` its reason; and `judgeUsage` (additive), `{model, inputTokens, cachedTokens, outputTokens}`: what the judge used so far in the run, as the harness counted it. `task_amended` is a human's change to the task specification appended only by the broker's `/api/chat/amends` route, with `delivery: none`, 1 to 2 048 bytes (`MaxAmendText`, 2 KiB) of valid UTF-8 text redacted before append, quoted in every subsequent run's fenced brief and mirrored to the GitHub issue; its human author is counted as a prompter for four-eyes on later runs. `skills_pinned` and `skill_loaded` carry a `skill` record and a short broker-written `text` line, never a skill's `SKILL.md` text: `{commit, role, outcome, offered[], refused[{name, code}]}` on `skills_pinned` (the skills pinned to a run at its start and those marked for its role but refused), `{commit, name}` on `skill_loaded`; broker origin only. See [skills for task runs]({{< relref "/docs/use/learning/skills.md" >}}). `proof` (additive optional string, `"signed"` or `"unsigned"`) records how a chat action reached the broker on a chat steer's `delivery: queued` message and on a `task_amended` message; only the broker's chat routes set it (bridges and room acts are refused one). The factory defines `task_state`'s text. `progress` is a run's one-line note for the humans following the room, at most 280 characters, delivered to nobody: the agent's claim, rendered as text | Harness (chat), system callers (`task_state`), room tools (`progress` through `room_progress` only) and humans (including broker chat routes for queued steers and `task_amended`) |
 | `turn` | `{runId, turnId, phase: started \| completed \| cancelled \| failed}` | The bridge's status tracker |
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -460,4 +460,3 @@ Workflow fields (`harness`, `harnessAllowed`, `escalation`, `checks`, `testFirst
 and the `review` policy were removed from `MergePolicy` and bindings
-([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})). The default workflow's `template` is read for
-[coordination]({{< relref "/docs/concepts/multi-repository.md" >}}) checks.
+([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})).
 
@@ -1281,3 +1280,3 @@ without a restart. How is in [architecture]({{< relref "/docs/concepts/architect
   and adding or removing a repository. **Needs a rollout:** the startup switches, among them
-  `policyManagement`, `coordination`, `hardening` and `api`. The
+  `policyManagement`, `hardening` and `api`. The
   [table]({{< relref "/docs/concepts/architecture.md#live-fields-and-fields-that-need-a-rollout" >}}) lists both.
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -20,3 +20,2 @@ Prometheus metric series exported by the broker, its MCP servers, the Slack adap
 - [Run controller and egress proxy metrics](#run-controller-and-egress-proxy-metrics)
-- [Coordination metrics](#coordination-metrics)
 - [Hardening metrics](#hardening-metrics)
@@ -30,4 +29,2 @@ Prometheus metric series exported by the broker, its MCP servers, the Slack adap
 | `rooms` | gauge | `phase` | Rooms per phase |
-| `maku_rooms_coordination_views_total` | counter | `outcome` (`ok`, `restricted`, `not_found`, `unverified`, `other`) | Coordination parent views asked for, and whether a child was withheld |
-| `maku_rooms_coordination_checkout_manifests_total` | counter | `outcome` (`served`, `restricted`, `not_ready`, `unavailable`, `other`) | Coordination checkout documents asked for |
 | `maku_rooms_policy_changes_total` | counter | `repository`, `class`, `change` | With `policyManagement.stage: manage`, the [promotion workflow]({{< relref "/docs/concepts/factory.md#promotion" >}})'s records: `promotion_requested`, `promotion_pr_opened`, `promotion_merged`, `promotion_abandoned`, `exception_requested`, `exception_approved`, `exception_refused`. `repository` and `class` are only those the factory's evidence named; the request and exception ids live in `policy_promotions` and `operator_exceptions`, never in a label |
@@ -133,4 +130,2 @@ Exported by `maku-slack` on its ops port (`:9090`). Labels are closed sets only;
 | `maku_slack_proposal_updates_total` | counter | `action` | Proposal lifecycle actions (`mention`, `reply`, `confirm`, `cancel`, `repost`, `unrewritten`) |
-| `maku_slack_coordination_projection_total` | counter | `outcome` | Coordination webhook deliveries by what the thread's channel may see (`full`, `coarse`, `dropped`, `other`) |
-| `maku_slack_coordination_bind_abandoned_total` | counter | — | Coordination parents whose room could not be bound to their Slack thread within the retry budget |
 | `maku_slack_app_requests_total` | counter | `route`, `outcome` | Slack events, button/modal interactions, and broker webhooks handled by `maku-slack` (`route`: `events`, `interactions`, `webhooks`) by closed outcome |
@@ -291,25 +286,2 @@ went. `maku stages` reads the same records from the `Task` objects.
 
-## Coordination metrics
-
-| Metric | Type | Labels | Meaning |
-|---|---|---|---|
-| `maku_factory_coordination_families_total` | counter | `repository`, `outcome` | Families by primary: `filed` once, when the last issue and the parent's `filed` write land; `done` once, when the final integration completed the parent. A parent has no closed or stopped end: `factory/stop` pauses it |
-| `maku_factory_coordination_plan_versions_total` | counter | `repository`, `outcome` | Plan versions by primary: `confirmed` by the confirmation that completed them, `superseded` when a newer version was accepted, `stale_refused` for a confirmation of a hash that is no longer current |
-| `maku_factory_coordination_admission_refusals_total` | counter | `repository`, `reason` | Refused filings and integration admissions (on the primary) and child admissions or resumes (on the child's repository), once per change of reason, never per pass; `reason` is one of the [reason codes]({{< relref "/docs/concepts/multi-repository.md#reason-codes" >}}) |
-| `maku_factory_coordination_children_total` | counter | `repository`, `class`, `outcome` | Children in their own repository, by plan class: `admitted` (Task created), `landed` (merged, in landing order), `dropped` (removed by an accepted version), `reverted` |
-| `maku_factory_coordination_integration_runs_total` | counter | `repository`, `purpose`, `result` | Integration attempts on the primary, at their end: `passed`, `checks_failed` (a typed failure or no result); and `infrastructure_failed` once when its run was lost and the Task escalated (an attempt resumed after that is counted again at its end) |
-| `maku_factory_coordination_wait_seconds` | histogram | `repository`, `reason` | Ended waits: `authorization` (the version's acceptance to its last confirmation), `artifact` (a dependent's earliest producer admitted to the dependent admitted), `integration` (an integration Task created to its result), `recovery` (a proposal made to replaced or cleared); buckets 1 min, 5 min, 15 min, 1 h, 4 h, 1 d, 3 d, 7 d |
-| `maku_factory_coordination_allocated_micro_usd` | gauge | `repository`, `kind` | Micro-USD the live families whose current plan the parent confirmed allocate, summed by primary: `planning`, `child`, `integration` (`maxRuns × runMicroUSD`); leader only, read from the cache at scrape time |
-| `maku_factory_coordination_recovery_age_seconds` | gauge | `repository` | Seconds the oldest recovery proposal standing on a live parent has stood, by primary; no series while none stands. A proposal stands until it is replaced or cleared. Leader only, read from the cache at scrape time; `AgentFactoryCoordinationRecoveryRequired` fires on it past 15 minutes |
-
-`repository` takes only configured repositories, every other label a closed set; anything else is
-`other`. Family and child ids, artifact names, plan and acceptance text, viewers and channels are
-never label values. Per-run cost and per-person charge stay on the existing series.
-
-A parent mints a root span when it first reconciles and exports it at its end, as every task does.
-It adds `agent.coordination.plan_version` and `agent.coordination.plan_hash_prefix` (the first 12
-hex of the plan hash) and links to each child's and integration Task's root span; no plan text,
-acceptance or artifact bytes. The parent's reason is the span's `agent.task.reason`.
-
-
 ## Hardening metrics
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -89,5 +89,2 @@ Fixed at creation: another issue is another `Project`.
 
-A coordination parent's children are members too, though GitHub does not list them as
-sub-issues: they join through their parent task, in their own repository.
-
 ## Lifecycle
--- a/website/content/docs/reference/room-log.md
+++ b/website/content/docs/reference/room-log.md
@@ -230,3 +230,3 @@ and applies only if `UPDATE rooms … WHERE driver_epoch = $epoch` matches.
 | `20261129120000_chat_seam.sql` | Provider-agnostic chat tables (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence`), copying `slack_links` into `chat_links` (`provider = 'slack'`) while keeping `slack_links` and `slack_link_codes` for one release; grants and RLS for `rooms_broker` and `rooms_retention`. `events` remains strictly append-only (`SELECT, INSERT` for `rooms_broker`) |
-| `20261129130000_chat_threads_per_room.sql` | Re-keys `chat_threads` by `(provider, workspace_id, room_id)` with a plain index on `(provider, workspace_id, channel_id, thread_id)` so one thread hosts several rooms, and adds `end_message_id`, `done_mentioned` and `coordination` |
+| `20261129130000_chat_threads_per_room.sql` | Re-keys `chat_threads` by `(provider, workspace_id, room_id)` with a plain index on `(provider, workspace_id, channel_id, thread_id)` so one thread hosts several rooms, and adds `end_message_id`, `done_mentioned` and a column nothing reads any more |
 | `20261130120000_amendment_index.sql` | The partial index `events_amendments` on `events (room_id, seq)` where `type = 'message' AND actor_kind = 'human' AND payload->>'kind' = 'task_amended'`; `CONCURRENTLY`, outside a transaction. `store.BriefSources` reads the newest amendments (up to 64, ≤ 2 KiB each, `delivery: none`, redacted) so `brief.Build` quotes them inside the untrusted-data fence of every subsequent run's brief, and `store.Prompters` reads the same messages so amenders are counted as prompters under four-eyes |
--- a/website/content/docs/reference/security-controls.md
+++ b/website/content/docs/reference/security-controls.md
@@ -677,6 +677,6 @@ Residuals with reads filtered:
 
-A repository is **ready** when all seven readiness checks hold ([Hardening, ready]({{< relref "/docs/concepts/hardening.md#hardening-ready" >}})), and
-only then does coordination's execute admit it. Residuals once ready:
+A repository is **ready** when all seven readiness checks hold ([Hardening, ready]({{< relref "/docs/concepts/hardening.md#hardening-ready" >}})).
+Residuals once ready:
 
-- Readiness is read at each admission and every five minutes, not continuously: a Secret swapped
+- Readiness is read every five minutes, not continuously: a Secret swapped
   to a write token on the run-controller is seen at the next read, not at the swap.
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -39,3 +39,3 @@ The umbrella derives both the broker's `human.chat.providers.slack` config and t
 | `maku.broker.webhooks` | an entry named `global.slack.principal` (`slack-app`), `network: cluster`, `url: http://factory-slack-app.<namespace>.svc.<clusterDomain>:8081/webhooks`, `existingSecret` equal to `slack.webhookSecret`, including `room.team_comment` and `project.updated` in `events` |
-| `maku.broker.human.mcp.sponsored` | an entry named `slack-app` with `repositories` listing the repositories it may read for Project cards, coordination views and the weekly suggestions line (empty fails closed) |
+| `maku.broker.human.mcp.sponsored` | an entry named `slack-app` with `repositories` listing the repositories it may read for Project cards and the weekly suggestions line (empty fails closed) |
 | `maku-factory.config.api.sponsored` | an entry named `slack-app` with `repositories` listing the repositories whose sent fixes the weekly suggestions line may settle |
@@ -411,3 +411,3 @@ must be configured in both the broker's `human.mcp.sponsored` and the factory's
 
-- The thread map (`chat_threads`), inbound comment deduplication (`chat_comment_dedup`), and live Project card bindings (`chat_project_cards`) live in the broker's Postgres database (`/api/chat/threads`, `/api/chat/comments`, `/api/chat/project-cards`, scoped to the App's workspace by its principal): channel, thread, repository, author, filer, `root_message_id`, `project_id`, and the per-room state the App patches (end message, done mention, coordination marker, feed message). A thread hosts several rooms. The broker expires rows it no longer needs; the App keeps nothing on disk and needs no Kubernetes access.
+- The thread map (`chat_threads`), inbound comment deduplication (`chat_comment_dedup`), and live Project card bindings (`chat_project_cards`) live in the broker's Postgres database (`/api/chat/threads`, `/api/chat/comments`, `/api/chat/project-cards`, scoped to the App's workspace by its principal): channel, thread, repository, author, filer, `root_message_id`, `project_id`, and the per-room state the App patches (end message, done mention, feed message). A thread hosts several rooms. The broker expires rows it no longer needs; the App keeps nothing on disk and needs no Kubernetes access.
 - One replica. Slack events (on `event_id`, on either transport), button presses (on the approval, the user, the action id and the action's own `action_ts`, so Slack's retry of one press is a duplicate) and webhooks (on `webhook-id`) are deduplicated in an in-memory LRU, so a restart can post one duplicate line. Two concurrent redeliveries of one id can both pass the check before either finishes (known race): the worst case is one duplicate thread line, and for a press the store's single-decision fence still records one decision.
@@ -422,3 +422,2 @@ must be configured in both the broker's `human.mcp.sponsored` and the factory's
 - `maku_slack_socket_state`: 1 while the Socket Mode connection is up, 0 otherwise; the `SlackSocketDown` alert fires when it stays 0 for five minutes ([alerts]({{< relref "/docs/reference/alerts.md#slack-alerts" >}})). `/readyz` does not follow it: no traffic is routed to the pod under Socket Mode. An envelope the worker pool refused counts as its route's `busy` in `maku_slack_app_requests_total`.
-- `maku_slack_coordination_bind_abandoned_total`: coordination parents whose room could not be bound to their thread within the 90 s budget; the family is then followed on its parent room page only.
 
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -21,3 +21,3 @@ Read it with `kubectl get tasks -n agent-system` when the room or `maku why` is
 `Closed` (the issue or pull request closed) and `Stopped` (a stop label, `maku cancel`, the global
-stop) can follow almost any phase. `Coordinating` is a multi-repository parent's phase.
+stop) can follow almost any phase.
 
@@ -27,4 +27,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 |---|---|
-| `spec.source.kind` | `issue`, `runlore`, `schedule`, `routine`, `api`, `adopt` (another author's pull request the gate decides), `coordination` (a multi-repository parent or integration task) or `review` (a pull request the factory did not write, reviewed read-only). It never changes |
-| `spec.kind` | `coordination` or `integration` for a [multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}}) parent or its integration task; empty otherwise |
+| `spec.source.kind` | `issue`, `runlore`, `schedule`, `routine`, `api`, `adopt` (another author's pull request the gate decides) or `review` (a pull request the factory did not write, reviewed read-only). It never changes |
 | `spec.source.ref` | `owner/name#n`, `<alert>/<resource>`, the routine's name, or an `api` task's `ref` (default `api:<name>`) |
@@ -54,3 +53,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `spec.steering` | `path`, `sha` (the git blob), `text`: the class's steering note on the default branch, read at triage; unset for none |
-| `spec.skillRequest` | `kind` (`generate`, `import` or `remove`), `sentence` (≤ 1024 bytes, for `generate`), `name` (1–64 lowercase DNS-like skill directory name, for `remove`): set at intake when a maintainer's issue starts with `skill:`, assigning the built-in class `skill`. `skill: remove` tasks are excluded from `caps.tasksPerDay` (`SpendsDailyCap`, alongside `adopt` tasks and `coordination` parents) because they open their removal pull request with no room, no run and no model |
+| `spec.skillRequest` | `kind` (`generate`, `import` or `remove`), `sentence` (≤ 1024 bytes, for `generate`), `name` (1–64 lowercase DNS-like skill directory name, for `remove`): set at intake when a maintainer's issue starts with `skill:`, assigning the built-in class `skill`. `skill: remove` tasks are excluded from `caps.tasksPerDay` (`SpendsDailyCap`, alongside `adopt` tasks) because they open their removal pull request with no room, no run and no model |
 | `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
````

````diff
--- a/website/content/docs/use/_index.md
+++ b/website/content/docs/use/_index.md
@@ -12,3 +12,3 @@ Everything for developers and repository maintainers using Maku day to day — f
   {{< card link="work-as-a-team/" title="Work as a team" icon="user-group" subtitle="Collaborate in multiplayer rooms: isolated Team discussions, Use as agent note, following, @mentions, team triage, and Slack sync." >}}
-  {{< card link="repositories/" title="Repositories" icon="folder" subtitle="Onboard a repository, make it build-ready, enable browser verification, pick OpenCode, coordinate across repos, or group work in a project." >}}
+  {{< card link="repositories/" title="Repositories" icon="folder" subtitle="Onboard a repository, make it build-ready, enable browser verification, pick OpenCode, or group work in a project." >}}
   {{< card link="interfaces/" title="Interfaces" icon="terminal" subtitle="Use Maku from the Web UI and its room page, the maku CLI, your coding agent through MCP, or Slack." >}}
--- a/website/content/docs/use/cheat-sheet.md
+++ b/website/content/docs/use/cheat-sheet.md
@@ -129,4 +129,4 @@ The tools behind them ([Coding agents]({{< relref "/docs/use/interfaces/coding-a
 
-`maku setup <client> --advanced` adds `room_checkout` and the coordination checkout tools, which work on your
-disk. No tool approves, merges or steers on the agent's say.
+`maku setup <client> --advanced` adds `room_checkout` and `room_resume`, which work on your disk. No tool
+approves, merges or steers on the agent's say.
 
--- a/website/content/docs/use/interfaces/coding-agents.md
+++ b/website/content/docs/use/interfaces/coding-agents.md
@@ -40,4 +40,3 @@ There are two ways the agent reaches the broker:
 
-`--advanced` also lists three tools that work on your disk: `room_checkout`,
-`coordination_checkout` and `coordination_open`.
+`--advanced` also lists two tools that work on your disk: `room_checkout` and `room_resume`.
 
--- a/website/content/docs/use/repositories/_index.md
+++ b/website/content/docs/use/repositories/_index.md
@@ -3,6 +3,6 @@ title: Repositories
 weight: 20
-description: "Onboard a repository, make it agent-ready, add opt-in browser verification, enable the OpenCode harness, coordinate across repositories, and group a feature's work in a project."
+description: "Onboard a repository, make it agent-ready, add opt-in browser verification, enable the OpenCode harness, and group a feature's work in a project."
 ---
 
-Prepare repositories so agents can build, verify, and coordinate changes cleanly.
+Prepare repositories so agents can build and verify changes cleanly.
 
@@ -14,3 +14,2 @@ Prepare repositories so agents can build, verify, and coordinate changes cleanly
   {{< card link="codex-harness/" title="Codex harness" subtitle="Run tasks on the Codex CLI: its image, its OpenAI alias, how to choose it, and how to go back." >}}
-  {{< card link="multi-repository/" title="Work across repositories" subtitle="Plan, confirm, and track one change that spans two repositories." >}}
   {{< card link="projects/" title="Group work in a project" subtitle="Label an umbrella issue, add sub-issues or file work into it, and follow the whole feature from the web UI, the terminal or your agent." >}}
--- a/website/content/docs/use/work-as-a-team.md
+++ b/website/content/docs/use/work-as-a-team.md
@@ -118,3 +118,3 @@ When `syncTeamComments` is enabled (the default whenever channel `feedMode` is n
 
-## Group work across repositories {#projects-and-coordination}
+## Group work across repositories
 
@@ -125,3 +125 @@ When a feature spans several issues or repositories, keep the whole team on one
   authors, needs, live Slack Project cards, `maku project <project>`, and `maku watch --project`.
-- **[Work across repositories]({{< relref "/docs/use/repositories/multi-repository.md" >}}):** use
-  coordination when two repositories must change together in a planned dependency order.
--- a/website/content/docs/use/workflow/_index.md
+++ b/website/content/docs/use/workflow/_index.md
@@ -39,3 +39,3 @@ check. Its room shows every step live.
 Beyond the basics: [Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md" >}})
-for work bigger than one pull request, and [Work across repositories]({{< relref "/docs/use/repositories/multi-repository.md" >}}).
+for work bigger than one pull request, and [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}) for a feature that spans several issues or repositories.
 
--- a/website/content/docs/use/workflow/when-the-factory-needs-you.md
+++ b/website/content/docs/use/workflow/when-the-factory-needs-you.md
@@ -5,3 +5,3 @@ weight: 60
 diataxis: how-to
-description: "Every kind of need, what to do for each and where: an approval in the room or Slack, a merge or review on GitHub, a question, a plan or a split to decide, a dropped issue, a failed check, a recovery, a hold, a coordination plan."
+description: "Every kind of need, what to do for each and where: an approval in the room or Slack, a merge or review on GitHub, a question, a plan or a split to decide, a dropped issue, a failed check, a recovery, a hold."
 aliases:
@@ -23,3 +23,3 @@ By the end of this chapter you will know what to do each time a task stops and w
 | [Failed check](#failed-check) or [recovery](#recovery) | GitHub re-run, `/factory retry [deeper]`, `maku retry`, Slack, or the room | **Retry**, **Run again deeper** |
-| [Hold](#hold) or [coordination](#coordination) | The room's **Session › Driver**, or its coordination panel | Yes |
+| [Hold](#hold) | The room's **Session › Driver** | Yes |
 
@@ -75,5 +75,5 @@ assumption and pauses the task (`factory/needs-author`):
 
-## Plans, splits, failed checks, recovery, holds and coordination {#split}
+## Plans, splits, failed checks, recovery and holds {#split}
 
-<span id="failed-check"></span><span id="recovery"></span><span id="hold"></span><span id="coordination"></span><span id="dropped-issue"></span>
+<span id="failed-check"></span><span id="recovery"></span><span id="hold"></span><span id="dropped-issue"></span>
 
@@ -94,4 +94,2 @@ assumption and pauses the task (`factory/needs-author`):
 - **Hold:** give the room's driver token back under **Session › Driver** so runs can resume.
-- **Coordination:** confirm and authorize two-repository plans in the room's coordination panel
-  ([Work across repositories]({{< relref "/docs/use/repositories/multi-repository.md" >}})).
 
````

- [ ] **Step 10: Take it out of the contributor guide**

`CLAUDE.md` is a link to this file.

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -26,3 +26,3 @@ task check      # exit 0, or it is not done
 | `docs` | `hack/docs_test.sh`, `hack/docs.sh`, `hack/vocabulary_test.sh`, `hack/vocabulary.sh`, `hack/claims_test.sh`, `hack/claims.sh` | a reader page with a per-row status tag, a dead relative link or anchor, or "harness profile", "capability profile", "egress profile" or "trio" in prose, or a claim `hack/claims.sh` lists as false or uncheckable |
-| `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand outside the historical docs |
+| `names` | `hack/names_test.sh`, `hack/names.sh` | an artifact, API group or metric name from before the maku rebrand, or a removed feature's name, outside the historical docs |
 | `scripts` | `scripts/*_test.sh` | an operator script, such as `public-record.py`, no longer reading GitHub's shapes as its test fakes them; the harness image's lock behind `upstream-constraints.txt`: recompile it with `task lock` |
@@ -201,3 +201,2 @@ flowchart LR
 | Viewers | `internal/roomview` | the factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
-| Viewers | `internal/coordinationwire` | a coordination parent's filtered view as its JSON reads, free of the Task CRD's types: the one `FlowOf`, the read model `roomview` and the Slack adapter render (`coordinationview.Wire` converts) |
 | Viewers | `internal/projectwire` | a maku project's filtered view as its JSON reads: `project/v1`, an index row and the reference a room row and `summary/v1` carry; standard library only, so the CLI and the MCP relay share it; `ParseSelector`, the three spellings of a project a caller may use, and `SameOwner`, the limit on a project's members |
````

- [ ] **Step 11: Run every check of the pages and see it pass**

The site build fails on a link to a page that is gone.

```bash
bash hack/names_test.sh
bash hack/names.sh
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/spdx.sh
cd website
hugo --minify --destination "$(mktemp -d)"
```

Expected: PASS

- [ ] **Step 12: Commit**

```bash
git add -A internal/config internal/factory/config charts hack website AGENTS.md
git commit -m "feat!: refuse a leftover coordination block, and drop it from the reader pages"
```

## Task 8: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Check the size of what is left**

```bash
git diff --shortstat main...HEAD
git grep -niE 'coordination|coordinating' -- . ':!docs/superpowers' ':!website/content/docs/decisions' | grep -v 'coordination\.k8s\.io' | cut -d: -f1 | sort -u
```

Expected: about 31,000 lines deleted. The second command prints only the files that `hack/names.sh` allows, and that script with its test.

- [ ] **Step 3: Open the pull request**

Title: `feat!: remove coordination`

Description:

> Coordination planned one change across two repositories. It could start one only when both were fully hardened and owned their merge policy. It is removed: a project groups the issues of one feature across repositories.
>
> - The helpers that other code uses moved first, in a commit of their own with no change in behaviour.
> - A leftover `coordination` block stops the start of the factory and of the broker, `mode: off` included, and the charts refuse to render with it. Both say what to do.
> - A Slack mention that names two repositories is now one ordinary request.
> - The broker no longer reads tasks and ConfigMaps in its namespace.
> - `chat_threads` keeps its `coordination` column for one release, unread, so a rollback works. The next minor release drops it.
> - `hack/names.sh` keeps the name out of the code and the pages.
>
> **Before you upgrade**, delete the coordination tasks that a factory with `mode: plan` or `execute` stored, while the old CRD is still there. With `execute`, let the families that have started finish first. The command is in the [upgrade notes](https://maku.build/docs/operate/upgrading/#coordination-removed).
>
> **On the reference platform** (ai-native-ref), the pull request that takes this release also:
>
> - removes the `coordination` block and its comment from `infrastructure/aws-0/room-broker/config.yaml`; without that the broker on aws-0 does not start;
> - changes the two CI checks that name it: `scripts/ci/tests/test-room-broker-config-parity.py`, which wants `mode: plan` on aws-0, and `scripts/ci/tests/test-room-broker-rbac.py`, which wants the broker to read `tasks` and `configmaps`;
> - deletes no stored task: its factory never had the block.

## Deviations and choices

| Point | What the plan does |
|---|---|
| How much goes | The spec counts 142 files. The plan deletes 144. The two more are `web/preview/list.js`, a stale build, and `internal/factory/ledger/reserved_test.go`: only coordination used the function it tests |
| "Never starts one", in the spec | The code can start a family, between two repositories that are fully hardened and own their merge policy: `TestPrerequisitesWired` shows it. So the upgrade note tells a platform with `mode: execute` to let its families finish first |
| The rule for a run's cost | It moves to the reconciler, its only other user, and not to a package of its own |
| Code that only coordination used, outside its own files | It goes too: `followUps` and `(*App).deliver` in the Slack App, `ledger.SettledByRun` and `ReservedByRun`, the task argument of `triage.HarnessFor`, and three helpers of the forge's test fake |
| The lasting check | One pattern in `hack/names.sh`, with the list of files that may still say the name. It runs in `task check` and comes in Task 7, so no commit is red |
| One error for both loaders | `ErrCoordinationRemoved` lives in `internal/factory/config`, which the broker's config already uses. An empty block is refused too |
| `broker.coordination: null` in the maku chart | It renders, as `learning: null` does: that is how Helm removes a value that a parent chart sets |
| A Slack mention that names two repositories | It becomes one ordinary request. The spec says to file one issue in each repository, which the person does |
| A stored parent that nobody deleted | It starts nothing, and can be stopped. But the broker no longer knows its source, so it refuses each update of its room, and the factory logs that error until someone deletes the task. The upgrade note says so, and how to find it |
| A bridge's message that still carries `integration` | The broker refuses it with 400 `bad_item`, as it refuses any field it does not know. Before, it dropped the field and kept the message. No bridge of any release can send it: a bridge writes `kind`, `text`, `to` and `delivery` only. The broker itself wrote the field, for the harness's tool `room_integration`, which goes in Task 4 |
| A project's members | Children of a family that GitHub does not list as sub-issues leave the project. A project now shows what GitHub shows |
| `private_repository_unsupported` on the page | An ordinary plan can still get this refusal, so it keeps a sentence: "Maku cannot plan work in a private repository here." |
| Old addresses | Four, not two: the two pages had one older address each |
| A decision record | None. The spec holds the decision, and the upgrade note says what changed |

## Spec coverage

| Requirement | Task |
|---|---|
| "What others use moves first", in its own commit | 1 |
| Drafting a plan goes: `coordination_plan`, `coordination_draft`, a Slack mention that names two repositories | 3 and 4 |
| The final check across both repositories goes | 5 |
| `maku coordination checkout` goes | 3 |
| The config keys go: the broker's and its chart's, then the factory's | 4 and 5 |
| The panel, the routes, the metrics, the alerts, the dashboard panels and the fields of a `Task` go | 2 to 6 |
| A leftover block is refused, `mode: off` included, by the factory, the broker and the charts | 7 |
| Stored tasks: the command to run before the upgrade | 7, in `operate/upgrading.md` |
| Rooms keep their history, and the database keeps its column for one release | 4 |
| The reference platform | 8: the pull request says what to change there |
| Row 3 of "Tests that prove it": the refusals, and the name left only in history | 7 |
