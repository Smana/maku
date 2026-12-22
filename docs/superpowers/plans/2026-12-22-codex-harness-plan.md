# Codex harness implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A task can run on OpenAI's Codex CLI, opt-in, on an alias the gateway serves from the `openai` preset, with the same room, approvals, role limits and dollar cap as the other harnesses.

**Architecture:** One Go package, `internal/harness`, lists the harnesses, and tests hold every literal copy to it. The gateway serves `/v1/responses` for `openai` aliases. A Python driver, `images/maku-codex/codex_driver.py`, is the parent of `codex-app-server`: it speaks JSON-RPC on stdio and serves the bridge the loopback HTTP that agent-server serves today. The Go bridge therefore reads Codex with its existing `Harness` adapter. The factory learns which images are configured and which gateway preset is behind each alias, and picks the harness by that.

**Tech Stack:** Go (stdlib `testing`), Python 3.14 stdlib (`unittest`), `codex-app-server` 0.179.0 (Apache-2.0), agentgateway v1.8.1, Helm, k3d.

**Spec:** [`docs/superpowers/specs/2026-12-22-codex-and-claude-code-harness-design.md`](../specs/2026-12-22-codex-and-claude-code-harness-design.md), decisions H1 to H6 and H9.

**Depends on:** no other plan's code. The [positioning plan](2026-12-22-positioning-and-compare-plan.md) lands first and renames `concepts/alternatives.md` to `concepts/design-choices.md`, the name used here. The Claude Code plan ([`2026-12-22-claude-code-harness-plan.md`](2026-12-22-claude-code-harness-plan.md)) depends on this one. The finish-rename plan moves `charts/agent-factory*` and `.github/agent-factory.yaml`: whichever merges second rebases its paths, `internal/harness/copies_test.go` included.

## Global Constraints

- `task check` passes before every pull request is opened. Lint with `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Go tests use the stdlib only, table-driven, run with `-race -count=1`.
- Codex is pinned: `rust-v0.179.0`, `codex-app-server` musl assets, by sha256. The base image is pinned by digest.
- The run's approval policy is `untrusted` and its sandbox `danger-full-access`. The driver refuses to run if Codex answers with another policy.
- `features.unified_exec_tty = false` and `allow_login_shell = false` in every Codex home.
- No default changes: nobody's run moves to Codex unless they configure and choose it.
- Commits: Conventional Commits, in English, no co-author trailer and no "Generated with" line.
- Line numbers are those of `0249a9b3`. Find the passage by its text.
- Steps marked **OWNER** need the owner: a registry, a model key or a live cluster.

## Pull requests

| PR | Tasks | Ships alone because |
|---|---|---|
| (a) `refactor(harness): one list of the harnesses` | 1 to 3 | No behaviour change |
| (b) `feat(gateway): serve the Responses API for openai aliases` | 4 | One more exact route, for runs only |
| (c) `test(harness): prove Codex through the gateway on k3d` | 5 to 7 | Test code and one unpublished image target. **Stop gate** |
| (d) `feat(harness): the Codex image and driver` | 8 to 10 | `Unreleased` in the list: no claim, label or config can name it |
| (e) `feat(bridge): read a Codex session` | 11 | Same |
| (f) `feat(factory): choose Codex where its alias allows it` | 12 to 14 | Opt-in: needs an image tag and a config key |
| (g) `docs(harness): the Codex harness and ADR-0065` | 15, 16 | Docs, then the live evaluation |

```mermaid
flowchart LR
  a["(a) list"] --> b["(b) route"] --> c{"(c) proof"}
  c -->|passes| d["(d) image, driver"] --> e["(e) bridge"] --> f["(f) selection"] --> g["(g) docs, evaluation"]
  c -->|fails| stop["stop: (a) and (b) stay,<br/>Compare page keeps the gap"]
```

---

## Verified before planning (read at 0249a9b3)

| Question | Answer |
|---|---|
| Does agentgateway v1.8.1 route Responses? | Yes, as a typed route `Responses`. The chart already does the same for Anthropic: `charts/maku-gateway/templates/backends.yaml` (`/v1/messages: Messages`) and `routes.yaml` (exact paths per alias) |
| Can a native `openai` backend be pointed at a stub? | Yes: `spec.ai.provider.host` and `port` override the provider's, and a host override drops the default TLS (agentgateway v1.8.1, `crates/agentgateway/src/proxy/httpproxy.rs`). Not run on a cluster yet: Task 7 is that run |
| Is there a dollar proof to extend? | Yes: `charts/agent-factory/tests/intake.sh` with `USD=1`, `task chart:usd:k3d`, nightly job `usd` in `.github/workflows/demo-e2e.yaml` |
| Which HTTP does the bridge read? | `internal/bridge/harness.go`: `GET /api/conversations/<id>`, `GET …/events/search`, `POST …/events`, `…/events/respond_to_confirmation`, `…/run`, `…/interrupt`, `…/confirmation_policy` |
| Which surface of Codex streams, steers, interrupts and asks? | `codex app-server`, JSON-RPC over stdio, one message a line, no `jsonrpc` field. `codex exec` cannot be steered |
| Does Codex speak Chat Completions? | No: `wire_api = "responses"` only |
| Does Codex contact another host? | Not with this plan's configuration. One full session under `strace` opened one connection, to the model provider, and made no DNS query |
| Do approvals cover everything? | Only with `untrusted`. With `danger-full-access` alone nothing is asked. With the `unified_exec_tty` feature on, `write_stdin` typed a command into an approved shell and nothing was asked |
| Does an interrupted turn keep a steered message? | No: Codex drops it. The driver queues it again |
| Does a command see the run's `PATH`? | Not in a login shell: Alpine's `/etc/profile` resets it. `allow_login_shell = false` fixes it |
| Can a Codex run be suspended? | No. Suspension keeps the volume and starts a new pod; the driver's log and turn state die with the old one |

### Protocol shapes (`rust-v0.179.0`)

Source: `https://github.com/openai/codex/tree/rust-v0.179.0/codex-rs/app-server-protocol/schema/json/`, files `codex_app_server_protocol.v2.schemas.json`, `ServerRequest.json`, `CommandExecutionRequestApprovalResponse.json` and `FileChangeRequestApprovalResponse.json`. The same files come from `codex app-server generate-json-schema --out <dir>`.

| Direction | Message |
|---|---|
| → | `initialize {clientInfo: {name, version}}`, then the notification `initialized` |
| → | `thread/start {model, modelProvider, cwd, approvalPolicy: "untrusted", sandbox: "danger-full-access", developerInstructions}` ⇒ `{thread: {id}, approvalPolicy, modelProvider, …}` |
| → | `turn/start {threadId, effort, input: [{type: "text", text}]}` |
| → | `turn/steer {threadId, expectedTurnId, input, clientUserMessageId}` |
| → | `turn/interrupt {threadId, turnId}` |
| ← | `turn/started`, `turn/completed {turn: {status: completed, interrupted or failed, error}}` |
| ← | `item/started`, `item/completed {item}`: `commandExecution`, `fileChange`, `mcpToolCall`, `agentMessage`, `userMessage` (with `clientId`) |
| ← | `thread/tokenUsage/updated {tokenUsage: {last, total}}`, `serverRequest/resolved {requestId}` |
| ← request | `item/commandExecution/requestApproval {itemId, kind}` ⇒ `{decision: "accept"}` or `{decision: "decline"}` |
| ← request | `item/fileChange/requestApproval {itemId}` ⇒ the same |
| ← request | `mcpServer/elicitation/request {serverName, _meta: {codex_approval_kind: "mcp_tool_call", tool_name}}` ⇒ `{action: "accept", content: null}` or `{action: "decline", content: null}` |

## Spec deviations (whole plan)

1. **H3, approvals.** `danger-full-access` alone asks for nothing. The driver sets `approvalPolicy: "untrusted"` too, and turns `unified_exec_tty` off.
2. **H3, generated types.** No generated protocol file is kept in the repository. The driver uses eleven message types, listed above, and `test_codex_contract.py` runs it against the pinned binary itself, which holds an upgrade better than types would.
3. **H3, event mapping.** It is in the Python driver, not in Go. Go registers the name and tests a recorded session.
4. **H5, "refused at startup".** The factory's configuration and the run-controller's images are two files. So `runs.harnesses` tells the factory which images exist: it refuses to start on a name without one, the umbrella chart refuses the render, and the run-controller refuses the claim.
5. **H5, "cannot use the alias".** The factory does not know which provider is behind an alias such as `tier-standard`. New key `runs.aliasPresets`, held to the gateway's values by the umbrella chart. An unknown preset counts as "cannot".
6. **H5, scope.** The whole task moves to the default harness at its first run on an alias Codex cannot call, not one role: a harness per role is out of the spec's scope.
7. **H6, matrix.** Four roles × one provider (`openai`), and web search is asserted absent instead of run.
8. **H1, proof bed.** The proof extends the k3d dollar proof that already exists for OpenHands. A preset owns its endpoint, so the script points the rendered `openai` backends at the stub with `kubectl patch`.
9. **New rule, not in the spec.** A Codex run is never suspendable (`Ephemeral` in the list).
10. **New field, not in the spec.** `Unreleased` in the list lets (d) and (e) merge before (f). It is removed in (f).

---

# PR (a): the list

## Task 1: `internal/harness`

**Files:**
- Create: `internal/harness/harness.go`
- Test: `internal/harness/harness_test.go`

**Interfaces:**
- Produces: `harness.OpenHands`, `harness.OpenCode` (string constants); `type Harness struct{Name, ImageKey, Image string; Only, Never []string; OpenSource bool}`; `All() []Harness`, `Names() []string`, `ByName(string) (Harness, bool)`, `Valid(string) bool`, `OneOf() string`, `(Harness).CanCall(provider string) bool`.

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package harness_test

import (
	"testing"

	"github.com/Smana/maku/internal/harness"
)

func TestValid(t *testing.T) {
	for name, want := range map[string]bool{"openhands": true, "opencode": true, "": false, "OpenHands": false, "codex": false} {
		if got := harness.Valid(name); got != want {
			t.Errorf("Valid(%q) = %v", name, got)
		}
	}
}

func TestOneOf(t *testing.T) {
	if got := harness.OneOf(); got != "openhands or opencode" {
		t.Errorf("OneOf() = %q", got)
	}
}

func TestCanCall(t *testing.T) {
	only := harness.Harness{Only: []string{"openai"}}
	never := harness.Harness{Never: []string{"vertex"}}
	for name, c := range map[string]struct {
		h        harness.Harness
		provider string
		want     bool
	}{
		"any provider":                          {harness.Harness{}, "vertex", true},
		"any provider, unknown":                 {harness.Harness{}, "", true},
		"only openai, openai":                   {only, "openai", true},
		"only openai, another":                  {only, "anthropic", false},
		"only openai, unknown fails closed":     {only, "", false},
		"never vertex, vertex":                  {never, "vertex", false},
		"never vertex, unknown stays permitted": {never, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.h.CanCall(c.provider); got != c.want {
				t.Fatalf("CanCall(%q) = %v", c.provider, got)
			}
		})
	}
}
```

- [ ] **Step 2: Run it, and see it fail**

Run: `go test -race -count=1 ./internal/harness/`
Expected: FAIL, `no required module provides package` or `undefined: harness.Valid`.

- [ ] **Step 3: Write the package**

```go
// SPDX-License-Identifier: Apache-2.0

// Package harness is the one list of the coding agents a run may use: the name a claim, a label and
// a config carry, the image it runs, the model providers it can call and whether it is open source.
// Go asks this package; what cannot import it (CRD markers, Python, chart values, workflows,
// dashboards) keeps a literal copy that copies_test.go compares with it. It links no Kubernetes.
package harness

import (
	"slices"
	"strings"
)

// The names spec.harness, harness:<name> labels and AGENT_HARNESS carry.
const (
	OpenHands = "openhands"
	OpenCode  = "opencode"
)

// Harness is one coding agent.
type Harness struct {
	Name string
	// ImageKey is its image's key under the maku chart's runController.images, and the
	// run-controller config's images.
	ImageKey string
	// Image is the last element of its image's repository.
	Image string
	// Only are the gateway provider presets it can call; empty means any.
	Only []string
	// Never are the presets it cannot call, whatever Only says.
	Never []string
	// OpenSource is whether its licence is an open source one. Only an open source harness may have
	// an image Maku publishes.
	OpenSource bool
}

// All returns every harness, the fallback first.
func All() []Harness {
	return []Harness{
		{Name: OpenHands, ImageKey: "harness", Image: "maku-harness", OpenSource: true},
		// Vertex refuses OpenCode's tool schemas through the gateway: a 400 on exclusiveMinimum
		// (agentgateway#4242, maku#798).
		{Name: OpenCode, ImageKey: "opencode", Image: "maku-opencode", Never: []string{"vertex"}, OpenSource: true},
	}
}

// Names returns every harness's name, in All's order.
func Names() []string {
	all := All()
	names := make([]string, len(all))
	for i, h := range all {
		names[i] = h.Name
	}
	return names
}

// ByName returns the harness called name.
func ByName(name string) (Harness, bool) {
	all := All()
	if i := slices.IndexFunc(all, func(h Harness) bool { return h.Name == name }); i >= 0 {
		return all[i], true
	}
	return Harness{}, false
}

// Valid reports whether name is a harness.
func Valid(name string) bool {
	_, ok := ByName(name)
	return ok
}

// OneOf spells the names for an error message: "openhands or opencode".
func OneOf() string {
	names := Names()
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// CanCall reports whether h can call a model served by provider, a gateway provider preset. An
// unknown provider ("") is refused only by a harness that names the ones it can call.
func (h Harness) CanCall(provider string) bool {
	if slices.Contains(h.Never, provider) {
		return false
	}
	return len(h.Only) == 0 || slices.Contains(h.Only, provider)
}
```

- [ ] **Step 4: Run it, and see it pass**

Run: `go test -race -count=1 ./internal/harness/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/harness
git commit -m "refactor(harness): list the coding agents in one package"
```

## Task 2: hold every literal copy to the list

What cannot import Go keeps a literal copy: CRD enums, chart values and templates, workflows, scripts, the taskfile, Python and a dashboard.

**Files:**
- Create: `internal/harness/copies_test.go`

**Interfaces:**
- Consumes: Task 1's `All`, `Names`, `OneOf`.

- [ ] **Step 1: Write the comparison tests**

```go
// SPDX-License-Identifier: Apache-2.0

package harness_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/harness"
)

const root = "../.."

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path)) //nolint:gosec // a repository file named by this test
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// same fails unless got holds exactly want, in any order.
func same(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("this copy holds %v, internal/harness lists %v", got, want)
	}
}

// enums collects the enum of every property called harness or treatmentHarness under node.
func enums(node any, found *[][]string) {
	switch n := node.(type) {
	case map[string]any:
		for key, v := range n {
			if m, ok := v.(map[string]any); ok && (key == "harness" || key == "treatmentHarness") && m["type"] == "string" {
				var values []string
				list, _ := m["enum"].([]any)
				for _, e := range list {
					s, _ := e.(string)
					values = append(values, s)
				}
				*found = append(*found, values)
			}
			enums(v, found)
		}
	case []any:
		for _, v := range n {
			enums(v, found)
		}
	}
}

// The CRD markers, through the CRDs crd:gen writes (crd:check holds those to the markers).
func TestCRDEnums(t *testing.T) {
	for file, count := range map[string]int{"agentruns": 1, "factories": 2, "tasks": 3} {
		for _, dir := range []string{"config/crd", "charts/agent-factory-crds/files"} {
			path := dir + "/maku.ogenki.io_" + file + ".yaml"
			t.Run(path, func(t *testing.T) {
				var doc any
				if err := yaml.Unmarshal([]byte(read(t, path)), &doc); err != nil {
					t.Fatal(err)
				}
				var found [][]string
				enums(doc, &found)
				if len(found) != count {
					t.Fatalf("%d harness enums, want %d: update this test's count with the CRD", len(found), count)
				}
				for _, got := range found {
					same(t, got, harness.Names())
				}
			})
		}
	}
}

// harnessImages are the directories under images/ whose Dockerfile ships the harness entrypoint.
func harnessImages(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "images/*/Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		dir := filepath.Base(filepath.Dir(f))
		if strings.Contains(read(t, "images/"+dir+"/Dockerfile"), "agent_run.py") {
			out = append(out, dir)
		}
	}
	return out
}

func listed(field func(harness.Harness) string, keep func(harness.Harness) bool) []string {
	var out []string
	for _, h := range harness.All() {
		if keep(h) {
			out = append(out, field(h))
		}
	}
	return out
}

func image(h harness.Harness) string   { return h.Image }
func key(h harness.Harness) string     { return h.ImageKey }
func every(harness.Harness) bool       { return true }
func published(h harness.Harness) bool { return h.OpenSource }

// matches returns each file's first capture of re, kept when it is a harness image.
func matches(t *testing.T, text, re string, images []string) []string {
	t.Helper()
	var out []string
	for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(text, -1) {
		if slices.Contains(images, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

func TestImages(t *testing.T) {
	images := harnessImages(t)
	t.Run("images/*/Dockerfile", func(t *testing.T) { same(t, images, listed(image, every)) })
	for _, path := range []string{".github/workflows/ci.yaml", ".github/workflows/release.yaml"} {
		text := read(t, path)
		t.Run(path+" test stages", func(t *testing.T) {
			same(t, matches(t, text, `(?:file|context): images/(maku-[a-z]+)`, images), listed(image, every))
		})
		lists := regexp.MustCompile(`(?m)^\s+(?:image: \[)?(maku-broker,? .*maku-slack)\]?$`).FindAllStringSubmatch(text, -1)
		if len(lists) != 2 {
			t.Fatalf("%s: %d image lists, want 2: update this test with the workflow", path, len(lists))
		}
		for _, l := range lists {
			t.Run(path+" "+l[1][:20], func(t *testing.T) {
				same(t, matches(t, l[1], `(maku-[a-z-]+)`, images), listed(image, published))
			})
		}
	}
	t.Run("hack/ci-changes.sh", func(t *testing.T) {
		same(t, matches(t, read(t, "hack/ci-changes.sh"), `images/(maku-[a-z]+)/\*`, images), listed(image, every))
	})
	t.Run("taskfile.yaml", func(t *testing.T) {
		same(t, matches(t, read(t, "taskfile.yaml"), `docker build --target test (?:-f )?images/(maku-[a-z]+)`, images), listed(image, every))
	})
}

func TestChartImageKeys(t *testing.T) {
	images := harnessImages(t)
	var values struct {
		RunController struct {
			Images map[string]struct {
				Repository string `json:"repository"`
			} `json:"images"`
		} `json:"runController"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "charts/maku/values.yaml")), &values); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k, v := range values.RunController.Images {
		if v.Repository == "" || slices.Contains(images, filepath.Base(v.Repository)) {
			keys = append(keys, k)
		}
	}
	t.Run("charts/maku/values.yaml", func(t *testing.T) { same(t, keys, listed(key, every)) })
	for _, path := range []string{"charts/maku/templates/run-controller-config.yaml", "charts/maku/templates/run-pod-policy.yaml"} {
		t.Run(path, func(t *testing.T) {
			var got []string
			for _, m := range regexp.MustCompile(`\$c\.images\.([a-zA-Z]+)`).FindAllStringSubmatch(read(t, path), -1) {
				if slices.Contains(keys, m[1]) {
					got = append(got, m[1])
				}
			}
			same(t, got, listed(key, every))
		})
	}
}

func TestPythonDriverSelection(t *testing.T) {
	body := read(t, "images/maku-harness/agent_run.py")
	_, body, ok := strings.Cut(body, "def driver_for(")
	if !ok {
		t.Fatal("agent_run.py has no driver_for: find where AGENT_HARNESS is read now")
	}
	body, _, _ = strings.Cut(body, "raise ValueError('unsupported AGENT_HARNESS")
	var got []string
	for _, m := range regexp.MustCompile(`kind (?:==|in) (?:\("", )?"([a-z-]+)"`).FindAllStringSubmatch(body, -1) {
		got = append(got, m[1])
	}
	same(t, got, harness.Names())
}

func TestDashboardNamesEveryHarness(t *testing.T) {
	if want := "harness label (" + harness.OneOf() + ")"; !strings.Contains(read(t, "charts/agent-factory/files/dashboards/agent-factory.json"), want) {
		t.Errorf("the cost panel's description does not say %q", want)
	}
}
```

- [ ] **Step 2: See them pass on today's tree**

Run: `go test -race -count=1 ./internal/harness/`
Expected: `ok`. The copies agree today; these tests keep it so.

- [ ] **Step 3: See each copy fail (acceptance 4)**

Comment out OpenCode's line in `All()`, then:

Run: `go test -count=1 ./internal/harness/ 2>&1 | grep -c -- '--- FAIL'`
Expected: more than 10. The output names six CRD files, the Dockerfiles, both workflows (test stages and image lists), `hack/ci-changes.sh`, `taskfile.yaml`, the three chart files, the Python switch and the dashboard. Restore the line.

- [ ] **Step 4: Commit**

```bash
git add internal/harness/copies_test.go
git commit -m "test(harness): compare every literal copy with the list"
```

## Task 3: Go asks the list

**Files:**
- Modify: `internal/bridge/harness.go:100-104`, `internal/factory/config/config.go:732-740,1785-1788,2442`, `internal/factory/config/evaluation.go:233`, `internal/factory/fmetrics/fmetrics.go:67`, `internal/factory/runs/runs.go:301`, `internal/runctl/config.go`, `internal/runctl/pod.go`, `internal/runctl/substrate_template.go`, `AGENTS.md` (the package map; `CLAUDE.md` is a link to it)
- Create: `internal/bridge/harness_kind_test.go`
- Test: `internal/runctl/config_test.go`

**Interfaces:**
- Produces: `func (i runctl.Images) For(name string) string`; `func (c runctl.Config) agentHarness(r) string`, `""` for OpenHands, whose pod carries no `AGENT_HARNESS` today and must not start to.

- [ ] **Step 1: Write the failing tests**

`internal/bridge/harness_kind_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"testing"

	"github.com/Smana/maku/internal/harness"
)

// The bridge speaks to every listed harness, for a pod's run and for an actor's, and to nothing else.
func TestAnAdapterForEveryHarness(t *testing.T) {
	for _, name := range harness.Names() {
		t.Run(name, func(t *testing.T) {
			if _, err := NewHarnessForKind(name, "http://127.0.0.1:8000", "c"); err != nil {
				t.Error(err)
			}
			if _, err := defaultActorHarness(LiveActor{Harness: name, ConversationID: "c"}, nil, nil); err != nil {
				t.Error(err)
			}
		})
	}
	if _, err := NewHarnessForKind("stranger", "http://127.0.0.1:8000", "c"); err == nil {
		t.Error("an unlisted harness has an adapter")
	}
	if _, err := defaultActorHarness(LiveActor{Harness: "stranger"}, nil, nil); err == nil {
		t.Error("an unlisted harness has an actor adapter")
	}
}
```

`internal/runctl/config_test.go`:

```diff
--- a/internal/runctl/config_test.go
+++ b/internal/runctl/config_test.go
@@ -4,4 +4,5 @@ package runctl
 
 import (
+	"encoding/json"
 	"os"
 	"path/filepath"
@@ -13,4 +14,5 @@ import (
 
 	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
+	"github.com/Smana/maku/internal/harness"
 )
 
@@ -343,2 +345,24 @@ func TestInstallProfileConfigAndRunCap(t *testing.T) {
 	}
 }
+
+// Every harness's image is configured under the key internal/harness gives it, and an explicit
+// harness without its image is refused with that key.
+func TestImagesForEveryHarness(t *testing.T) {
+	for _, name := range harness.Names() {
+		t.Run(name, func(t *testing.T) {
+			h, _ := harness.ByName(name)
+			var i Images
+			if err := json.Unmarshal([]byte(`{"`+h.ImageKey+`": "img"}`), &i); err != nil {
+				t.Fatal(err)
+			}
+			if got := i.For(h.Name); got != "img" {
+				t.Fatalf("Images.For(%q) = %q with images.%s set", h.Name, got, h.ImageKey)
+			}
+			c, r := testConfig(t), run("run-aaaaaaaa")
+			c.Images, r.Spec.Harness = Images{}, h.Name
+			if got, want := c.Invalid(r), "spec.harness "+h.Name+" needs images."+h.ImageKey+" configured"; got != want {
+				t.Fatalf("Invalid = %q, want %q", got, want)
+			}
+		})
+	}
+}
```

- [ ] **Step 2: Run them, and see them fail**

Run: `go test -race -count=1 ./internal/bridge/ ./internal/runctl/ -run 'Harness'`
Expected: FAIL in `runctl` with `i.For undefined`. The bridge test passes: it pins what exists.

- [ ] **Step 3: Replace the literals in the bridge and the factory**

```diff
--- a/internal/bridge/harness.go
+++ b/internal/bridge/harness.go
@@ -18,4 +18,5 @@ import (
 	"time"
 
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/httpx"
 )
@@ -100,6 +101,6 @@ func (e *StatusError) Error() string {
 // Harness names accepted by NewHarnessForKind and AGENT_HARNESS.
 const (
-	HarnessOpenHands = "openhands"
-	HarnessOpenCode  = "opencode"
+	HarnessOpenHands = harness.OpenHands
+	HarnessOpenCode  = harness.OpenCode
 )
 
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -30,4 +30,5 @@ import (
 
 	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/runwatch"
 	"github.com/Smana/maku/internal/sponsored"
@@ -731,12 +732,10 @@ type Unserved struct {
 // Harness names accepted by AgentRun, factory config, intake, and API requests.
 const (
-	HarnessOpenHands = "openhands"
-	HarnessOpenCode  = "opencode"
+	HarnessOpenHands = harness.OpenHands
+	HarnessOpenCode  = harness.OpenCode
 )
 
 // ValidHarness reports whether h is a supported harness name.
-func ValidHarness(h string) bool {
-	return h == HarnessOpenHands || h == HarnessOpenCode
-}
+func ValidHarness(h string) bool { return harness.Valid(h) }
 
 // Defaults apply when triage leaves a value open. A workflow names the template and the tier: the
@@ -1783,8 +1782,10 @@ func IsAlias(model string) bool {
 func ProviderOf(model string) string { return providerModels()[model].provider }
 
-// OpenCodeCannot reports whether the OpenCode harness cannot run model: a Vertex alias, whose
-// tool schemas Vertex refuses through the gateway with a 400 on exclusiveMinimum
-// (agentgateway#4242, maku#798). A task resolved to OpenCode on one runs on OpenHands.
-func OpenCodeCannot(model string) bool { return ProviderOf(model) == "vertex" }
+// OpenCodeCannot reports whether the OpenCode harness cannot run model (harness.All says why). A
+// task resolved to OpenCode on one runs on OpenHands.
+func OpenCodeCannot(model string) bool {
+	h, _ := harness.ByName(HarnessOpenCode)
+	return !h.CanCall(ProviderOf(model))
+}
 
 // PublicOnly reports whether model is a provider alias, which only a public run may name.
@@ -2440,5 +2441,5 @@ func (c *Config) Validate() error {
 	}
 	if c.Defaults.Harness != "" && !ValidHarness(c.Defaults.Harness) {
-		bad("defaults.harness %q is not openhands or opencode", c.Defaults.Harness)
+		bad("defaults.harness %q is not %s", c.Defaults.Harness, harness.OneOf())
 	}
 	if c.Triage.ControlPercent < 0 || c.Triage.ControlPercent > 100 {
--- a/internal/factory/config/evaluation.go
+++ b/internal/factory/config/evaluation.go
@@ -10,4 +10,6 @@ import (
 	"slices"
 	"strings"
+
+	"github.com/Smana/maku/internal/harness"
 )
 
@@ -231,5 +233,5 @@ func (c *Config) validateEvaluation(bad func(string, ...any)) {
 	}
 	if h := c.Evaluation.TreatmentHarness; h != "" && !ValidHarness(h) {
-		bad("evaluation.treatmentHarness %q is not openhands or opencode", h)
+		bad("evaluation.treatmentHarness %q is not %s", h, harness.OneOf())
 	}
 	e := c.Evaluation
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -30,4 +30,5 @@ import (
 	"github.com/Smana/maku/internal/factory/narrate"
 	"github.com/Smana/maku/internal/factory/runs"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/webhook"
 )
@@ -65,5 +66,5 @@ func budgetScopes() []string    { return []string{"run", "task"} }
 func tiers() []string           { return []string{"light", "standard", "frontier"} }
 func cohorts() []string         { return []string{"labeled", "control", "treatment", "rescue", "none"} }
-func harnesses() []string       { return []string{"openhands", "opencode"} }
+func harnesses() []string       { return harness.Names() }
 func intakeSources() []string {
 	return []string{"issue", "runlore", "schedule", "routine", "api", "adopt"}
--- a/internal/factory/runs/runs.go
+++ b/internal/factory/runs/runs.go
@@ -29,4 +29,5 @@ import (
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/lessons"
 	"github.com/Smana/maku/internal/runwatch"
@@ -299,5 +300,5 @@ func (s Spec) Validate() error {
 	}
 	if s.Harness != "" && !config.ValidHarness(s.Harness) {
-		errs = append(errs, fmt.Errorf("harness %q is openhands, opencode or empty", s.Harness))
+		errs = append(errs, fmt.Errorf("harness %q is not %s", s.Harness, harness.OneOf()))
 	}
 	for _, v := range s.Services {
```

- [ ] **Step 4: Replace them in the run-controller**

```diff
--- a/internal/runctl/config.go
+++ b/internal/runctl/config.go
@@ -28,4 +28,5 @@ import (
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/runs"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/runwatch"
 )
@@ -428,4 +429,15 @@ type Images struct {
 }
 
+// For is the image of the harness called name, "" when it is not configured.
+func (i Images) For(name string) string {
+	switch name {
+	case harness.OpenHands:
+		return i.Harness
+	case harness.OpenCode:
+		return i.Opencode
+	}
+	return ""
+}
+
 // InstallEgress is the install set and its window. In networkPolicy kubernetes the egress proxy allows
 // the set until the harness closes it or the window ends; in cilium mode the run's CNP holds it for the
@@ -810,7 +822,15 @@ func (c Config) harnessOf(r *v1alpha1.AgentRun) string {
 	}
 	if c.Images.Opencode != "" && r.Spec.Image == "" {
-		return "opencode"
+		return harness.OpenCode
 	}
-	return "openhands"
+	return harness.OpenHands
+}
+
+// agentHarness is r's AGENT_HARNESS: its effective harness, or "" for OpenHands, whose run carries none.
+func (c Config) agentHarness(r *v1alpha1.AgentRun) string {
+	if h := c.harnessOf(r); h != harness.OpenHands {
+		return h
+	}
+	return ""
 }
 
@@ -832,6 +852,7 @@ func (c Config) Invalid(r *v1alpha1.AgentRun) string {
 	case c.EffectiveRuntimeMode() != RuntimeModeSubstrate && c.RuntimeClassName == "" && !c.AllowUnsandboxed:
 		return "runtimeClassName is empty and allowUnsandboxed is false: refusing to run unsandboxed"
-	case r.Spec.Harness == "opencode" && c.Images.Opencode == "":
-		return "spec.harness opencode needs images.opencode configured"
+	case r.Spec.Harness != "" && c.Images.For(r.Spec.Harness) == "":
+		h, _ := harness.ByName(r.Spec.Harness)
+		return fmt.Sprintf("spec.harness %s needs images.%s configured", r.Spec.Harness, h.ImageKey)
 	case screenshotsOn(r) && r.Spec.Role != "implementer" && r.Spec.Role != "tester":
 		return "spec.screenshots is for an implementer or tester run only (v5 Q16, VS5)"
@@ -842,6 +863,6 @@ func (c Config) Invalid(r *v1alpha1.AgentRun) string {
 	case slices.Contains(r.Spec.Services, "redis") && c.Images.Redis == "":
 		return "spec.services redis needs images.redis configured"
-	case r.Spec.Image != "" && r.Spec.Harness == "opencode":
-		return "spec.image replaces the OpenHands harness image: a run with spec.harness opencode takes none"
+	case r.Spec.Image != "" && r.Spec.Harness != "" && r.Spec.Harness != harness.OpenHands:
+		return fmt.Sprintf("spec.image replaces the OpenHands harness image: a run with spec.harness %s takes none", r.Spec.Harness)
 	case r.Spec.Image != "" && !slices.ContainsFunc(c.Runtime.AllowedImages, func(p string) bool { return p != "" && strings.HasPrefix(r.Spec.Image, p) }):
 		return fmt.Sprintf("spec.image %s is under no runtime.allowedImages prefix", r.Spec.Image)
--- a/internal/runctl/pod.go
+++ b/internal/runctl/pod.go
@@ -18,4 +18,5 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
 	"github.com/Smana/maku/internal/factory/runs"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/runwatch"
 )
@@ -177,5 +178,6 @@ func Pod(r *v1alpha1.AgentRun, c Config, m Model, runID string) *corev1.Pod {
 		grace = roomGraceSeconds
 	}
-	isOpenCode := c.harnessOf(r) == "opencode"
+	kind, agentHarness := c.harnessOf(r), c.agentHarness(r)
+	isOpenCode := kind == harness.OpenCode
 	homeDir := "/home/openhands"
 	if isOpenCode {
@@ -193,6 +195,6 @@ func Pod(r *v1alpha1.AgentRun, c Config, m Model, runID string) *corev1.Pod {
 		{Name: "HOME", Value: homeDir},
 	}
-	if isOpenCode {
-		env = append(env, corev1.EnvVar{Name: "AGENT_HARNESS", Value: "opencode"})
+	if agentHarness != "" {
+		env = append(env, corev1.EnvVar{Name: "AGENT_HARNESS", Value: agentHarness})
 	}
 	// Gemini plan A5, A6: the aliases the run's listener serves, which OpenCode lists as its models
@@ -315,8 +317,7 @@ func Pod(r *v1alpha1.AgentRun, c Config, m Model, runID string) *corev1.Pod {
 	}
 	env = append(env, tracingEnv(r, c)...)
-	harnessImage := cmp.Or(r.Spec.Image, c.Images.Harness) // admitted against runtime.allowedImages
+	harnessImage := cmp.Or(r.Spec.Image, c.Images.For(kind)) // admitted against runtime.allowedImages
 	readyCmd, healthCmd := localGet("/ready"), localGet("/health")
 	if isOpenCode {
-		harnessImage = c.Images.Opencode
 		readyCmd, healthCmd = opencodeProbe(), opencodeProbe()
 	}
@@ -356,6 +357,6 @@ func Pod(r *v1alpha1.AgentRun, c Config, m Model, runID string) *corev1.Pod {
 			{Name: "EGRESS_PROFILES", Value: egressProfiles(r)}, {Name: "FLUSH_GRACE", Value: bridgeFlushGrace},
 		}
-		if isOpenCode {
-			bridgeEnv = append(bridgeEnv, corev1.EnvVar{Name: "AGENT_HARNESS", Value: "opencode"})
+		if agentHarness != "" {
+			bridgeEnv = append(bridgeEnv, corev1.EnvVar{Name: "AGENT_HARNESS", Value: agentHarness})
 		}
 		if searchOn {
--- a/internal/runctl/substrate_template.go
+++ b/internal/runctl/substrate_template.go
@@ -80,5 +80,5 @@ func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.A
 		return "", nil, fmt.Errorf("substrate template: unsupported dataClass %q", run.Spec.DataClass)
 	}
-	harness := cfg.harnessOf(run)
+	kind, agentHarness := cfg.harnessOf(run), cfg.agentHarness(run)
 	sizeName := cmp.Or(run.Spec.Size, "small")
 	sz, ok := substrateSizes[sizeName]
@@ -90,6 +90,6 @@ func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.A
 	switch {
 	case run.Spec.Image != "":
-		if harness == "opencode" {
-			return "", nil, errors.New("substrate template: spec.image is not supported with spec.harness opencode")
+		if agentHarness != "" {
+			return "", nil, fmt.Errorf("substrate template: spec.image is not supported with spec.harness %s", agentHarness)
 		}
 		if !slices.ContainsFunc(cfg.Runtime.AllowedImages, func(p string) bool { return p != "" && strings.HasPrefix(run.Spec.Image, p) }) {
@@ -97,11 +97,8 @@ func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.A
 		}
 		harnessImage = run.Spec.Image
-	case harness == "opencode":
-		if cfg.Images.Opencode == "" {
-			return "", nil, errors.New("substrate template: spec.harness opencode requires images.opencode")
-		}
-		harnessImage = cfg.Images.Opencode
 	default:
-		harnessImage = cfg.Images.Harness
+		if harnessImage = cfg.Images.For(kind); harnessImage == "" {
+			return "", nil, fmt.Errorf("substrate template: spec.harness %s has no image configured", kind)
+		}
 	}
 	if !isDigestPinned(harnessImage) {
@@ -116,6 +113,6 @@ func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.A
 		{Name: "NODE_EXTRA_CA_CERTS", Value: wire.SubstrateTrustBundlePath},
 	}
-	if harness == "opencode" {
-		harnessEnv = append(harnessEnv, &ateapiv1.EnvVar{Name: "AGENT_HARNESS", Value: "opencode"})
+	if agentHarness != "" {
+		harnessEnv = append(harnessEnv, &ateapiv1.EnvVar{Name: "AGENT_HARNESS", Value: agentHarness})
 	}
 
@@ -262,5 +259,5 @@ func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.A
 	}
 	sum := sha256.Sum256(canonical)
-	name := fmt.Sprintf("maku-%s-%s-%s", harness, sizeName, hex.EncodeToString(sum[:])[:12])
+	name := fmt.Sprintf("maku-%s-%s-%s", kind, sizeName, hex.EncodeToString(sum[:])[:12])
 	tpl.Metadata = &ateapiv1.ResourceMetadata{
 		Atespace: atCfg.Name,
```

- [ ] **Step 5: Add the package to the map in `AGENTS.md`**, above the `internal/runctl` row:

```markdown
| Runs | `internal/harness` | the one list of the coding agents a run may use: name, image, the model providers it can call, whether it is open source; `copies_test.go` compares every literal copy (CRD enums, charts, workflows, Python, dashboards) with it; Kubernetes-free |
```

- [ ] **Step 6: Run the packages, then the check that no literal was missed**

Run: `go test -race -count=1 ./internal/harness/ ./internal/bridge/ ./internal/runctl/ ./internal/factory/...`
Expected: `ok` for each.

Run: `git grep -nE '"(openhands|opencode)"' -- 'internal/*.go' 'cmd/*.go' ':!*_test.go' ':!internal/harness'`
Expected: the two `harness = "openhands"` fallbacks in `fmetrics.go`, one doc comment in `internal/bridge/harness.go`, and lines of `internal/maku/`, `internal/mcpobs/` and `internal/metrics/mcp.go`. The last three name the developer's own tool, not a run's harness: leave them.

- [ ] **Step 7: Commit, then `task check` and open PR (a)**

```bash
git add internal AGENTS.md
git commit -m "refactor(harness): ask the list instead of repeating the names"
```

---

# PR (b): the gateway's Responses route

## Task 4: `/v1/responses` for `openai` aliases

**Files:**
- Modify: `charts/maku-gateway/templates/routes.yaml:13`, `charts/maku-gateway/templates/backends.yaml:60-62`, `website/content/docs/install/gateway.md:300-301`
- Test: `charts/maku-gateway/tests/render.sh`

**Interfaces:**
- Produces: `http://model-gateway.<ns>.svc:<port>/m/<alias>/v1/responses` for each alias of an `openai` provider. Same token audience, same model rewrite, same price as the alias's Chat Completions route: the price catalog is keyed by provider and model, not by route.

- [ ] **Step 1: Write the failing assertions**

```diff
--- a/charts/maku-gateway/tests/render.sh
+++ b/charts/maku-gateway/tests/render.sh
@@ -268,4 +268,19 @@ rejects 'a region that is none' 'region' "${minimal[@]}" "${vtx[@]}" --set provi
 rejects 'an endpoint on vertex' 'providers.vertex.host: only preset custom takes an endpoint' "${minimal[@]}" "${vtx[@]}" --set providers.vertex.host=x.test
 rejects 'gemini without existingSecret (D14)' 'providers.gemini.existingSecret is required' "${minimal[@]}" --set providers.gemini.preset=gemini
+# An alias of the openai preset serves the Responses API beside Chat Completions, for runs only; the
+# catalog prices its model under the provider's name, whatever the route.
+out="$(render "${minimal[@]}" --set providers.openai.preset=openai --set providers.openai.existingSecret=openai-key \
+  --set aliases.public.tier-standard.provider=openai --set aliases.public.tier-standard.model=m-responses \
+  --set clients.planner.enabled=true --set clients.planner.provider=openai --set clients.planner.model=m-responses \
+  --set-json 'modelCatalog.prices.m-responses={"input": 3, "output": 15, "cacheRead": 0.3}')"
+yeq "$(route maku-models-public-tier-standard) | [.spec.rules[] | .matches[0].path.value + \">\" + .filters[0].urlRewrite.path.replaceFullPath] | join(\",\")" \
+  '/m/tier-standard/v1/chat/completions>/v1/chat/completions,/m/tier-standard/v1/responses>/v1/responses' 'an openai alias also serves Responses, exactly'
+yeq "$(be openai-tier-standard) | (.spec.policies.ai.routes | to_entries | map(.key + \"=\" + .value) | join(\",\")) + \" \" + .spec.policies.ai.modelAliases.\"tier-standard\"" \
+  '/v1/chat/completions=Completions,/v1/responses=Responses m-responses' 'its backend types the route, on the same model'
+yeq "$(route maku-clients-planner) | [.spec.rules[].matches[0].path.value] | join(\",\")" '/clients/planner/v1/chat/completions' 'a client of the broker speaks Chat Completions only'
+yeq "[select(.kind == \"HTTPRoute\") | .spec.rules[].matches[].path.value | select(test(\"/m/.*/v1/responses\"))] | join(\",\")" '/m/tier-standard/v1/responses' 'no other alias serves Responses'
+cat="$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog") | .data."catalog.json"' - <<<"$out")"
+[[ "$(jq -c '.providers.openai.models."m-responses".rates' <<<"$cat")" == '{"cacheRead":"0.30","input":"3.00","output":"15.00"}' ]] \
+  || { echo "FAIL: the openai model has no price under the provider agentgateway names in its cost lookup (got: $cat)" >&2; fail=1; }
 rejects 'a classifier on gemini (Gemini 4 always reasons)' 'clients.classifier: vertex/gemini-4-hydrogen always reasons' \
   "${minimal[@]}" "${vtx[@]}" --set clients.classifier.enabled=true --set clients.classifier.provider=vertex --set clients.classifier.model=gemini-4-hydrogen
```

- [ ] **Step 2: Run them, and see them fail**

Run: `bash charts/maku-gateway/tests/render.sh`
Expected: three `FAIL` lines: `an openai alias also serves Responses, exactly`, `its backend types the route, on the same model`, `no other alias serves Responses`. The price and the planner assertions pass already.

- [ ] **Step 3: Add the route and its type**

```diff
--- a/charts/maku-gateway/templates/backends.yaml
+++ b/charts/maku-gateway/templates/backends.yaml
@@ -61,4 +61,7 @@ spec:
         /v1/messages: Messages
         {{- end }}
+        {{- if eq $preset.provider "openai" }}
+        /v1/responses: Responses
+        {{- end }}
       modelAliases:
         {{ $b.alias }}: {{ $b.model | quote }}
--- a/charts/maku-gateway/templates/routes.yaml
+++ b/charts/maku-gateway/templates/routes.yaml
@@ -11,5 +11,7 @@ P6). Each matches the backend's typed paths exactly, so the gateway's key reache
 {{- range $alias, $t := (index $v.aliases $class) | default dict }}
 {{- $paths := list "/v1/chat/completions" }}
-{{- if eq (index $presets (index $v.providers $t.provider).preset).provider "anthropic" }}{{ $paths = append $paths "/v1/messages" }}{{ end }}
+{{- $native := (index $presets (index $v.providers $t.provider).preset).provider }}
+{{- if eq $native "anthropic" }}{{ $paths = append $paths "/v1/messages" }}{{ end }}
+{{- if eq $native "openai" }}{{ $paths = append $paths "/v1/responses" }}{{ end }}
 {{- $routes = append $routes (dict "name" (printf "maku-models-%s-%s" $class $alias) "section" $class "prefix" (printf "/m/%s" $alias) "backend" (printf "%s-%s" $t.provider $alias) "audience" (printf "%s.%s.%s" $v.audiencePrefix $class $alias) "sub" $runSub "paths" $paths) }}
 {{- end }}
```

- [ ] **Step 4: Run them, and see them pass**

Run: `bash charts/maku-gateway/tests/render.sh && task chart:check`
Expected: `maku-gateway chart render checks passed`, and every golden unchanged.

- [ ] **Step 5: Say so in `website/content/docs/install/gateway.md`**

```diff
--- a/website/content/docs/install/gateway.md
+++ b/website/content/docs/install/gateway.md
@@ -298,6 +298,6 @@ that drops `extra_content` gets a 400 on its second tool turn.
 - **The route** for an alias requires its own audience, and the listener's subject again. A caller that
   rewrites its path to another alias holds no token for it, and gets 403. That pins each run to its
-  claim's model and judge. Each route matches exact paths (`/m/<alias>/v1/chat/completions`, and
-  `/v1/messages` for an `anthropic` provider), so the provider key reaches no other provider endpoint.
+  claim's model and judge. Each route matches exact paths (`/m/<alias>/v1/chat/completions`, with
+  `/v1/messages` for an `anthropic` provider and `/v1/responses` for an `openai` one), so the provider key reaches no other provider endpoint.
 - **The headers.** The gateway strips any incoming `x-ar-agent`, `x-ar-human`, `x-ai-gateway-client-id`
   and `agent-session-id`, sets `x-ar-agent` to the verified sub, and removes the token before the provider.
```

- [ ] **Step 6: Commit and open PR (b)**

```bash
git add charts/maku-gateway website/content/docs/install/gateway.md
git commit -m "feat(gateway): serve the Responses API for openai aliases"
```

Metrics need no code: agentgateway counts tokens and cost for a typed route itself. Task 7 reads `agentgateway_gen_ai_client_cost_usd_total` for this route.

---

# PR (c): the proof, and the stop gate

## Task 5: the stub answers Responses

**Files:**
- Create: `hack/e2e-stub/responses.go`
- Modify: `hack/e2e-stub/server.go` (`New`)
- Test: `hack/e2e-stub/responses_test.go`

**Interfaces:**
- Produces: `POST /v1/responses` on the stub: one command, then `e2e-stub: done`; a command for ever when the input holds `e2e-stub: never finish`. Each answer reports 1000 input tokens, 200 of them cached, and 100 output tokens.

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The three events the Codex CLI reads, and what each input gets: one command, then a last message; for
// ever a command under endlessMarker. Every answer reports the usage the USD proof prices.
func TestResponses(t *testing.T) {
	const output = `{"type":"function_call_output","call_id":"call_resp_1","output":"ok"}`
	for name, c := range map[string]struct{ input, item, args string }{
		"a first request":           {`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`, "function_call", `{"cmd":"true"}`},
		"after its command":         {`[` + output + `]`, "message", ""},
		"the endless marker":        {`[{"type":"message","role":"user","content":[{"type":"input_text","text":"` + endlessMarker + `"}]},` + output + `]`, "function_call", `{"cmd":"sleep 1"}`},
		"a string input is a start": {`"hi"`, "function_call", `{"cmd":"true"}`},
	} {
		t.Run(name, func(t *testing.T) {
			stub, ts := newStubServer(t)
			status, raw := request(t, ts, http.MethodPost, "/v1/responses", []byte(`{"model":"m","stream":true,"input":`+c.input+`}`))
			if status != http.StatusOK {
				t.Fatalf("status %d: %s", status, raw)
			}
			var types []string
			var last struct {
				Response struct {
					Output []struct{ Type, Name, Arguments string }
					Usage  struct {
						InputTokens        int `json:"input_tokens"`
						OutputTokens       int `json:"output_tokens"`
						InputTokensDetails struct {
							CachedTokens int `json:"cached_tokens"`
						} `json:"input_tokens_details"`
					}
				}
			}
			for _, line := range strings.Split(string(raw), "\n") {
				if name, ok := strings.CutPrefix(line, "event: "); ok {
					types = append(types, name)
				}
				if data, ok := strings.CutPrefix(line, "data: "); ok {
					if err := json.Unmarshal([]byte(data), &last); err != nil {
						t.Fatal(err)
					}
				}
			}
			if got, want := strings.Join(types, " "), "response.created response.output_item.done response.completed"; got != want {
				t.Fatalf("events %q, want %q", got, want)
			}
			if o := last.Response.Output; len(o) != 1 || o[0].Type != c.item || o[0].Arguments != c.args {
				t.Fatalf("output %+v, want %s %s", o, c.item, c.args)
			}
			if u := last.Response.Usage; u.InputTokens != stubPromptTokens || u.OutputTokens != stubCompletionTokens || u.InputTokensDetails.CachedTokens != cachedTokens {
				t.Fatalf("usage %+v", u)
			}
			if got := stub.Received(); len(got) != 1 || got[0].Path != "/v1/responses" || got[0].Model != "m" {
				t.Fatalf("received %+v", got)
			}
		})
	}
	_, ts := newStubServer(t)
	if status, _ := request(t, ts, http.MethodPost, "/v1/responses", []byte(`{}`)); status != http.StatusBadRequest {
		t.Fatalf("a request with no input: status %d", status)
	}
}
```

- [ ] **Step 2: Run it, and see it fail**

Run: `go test -race -count=1 ./hack/e2e-stub/ -run Responses`
Expected: FAIL, `undefined: endlessMarker`.

- [ ] **Step 3: Write the handler and register it**

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// endlessMarker, in a request's input, makes the stub ask for one more command for ever: the USD
// proof reads that the factory's meter ends the run at its dollar cap.
const endlessMarker = "e2e-stub: never finish"

// cachedTokens is the share of stubPromptTokens a Responses answer reports as read from the cache, so
// the proof sees input and cacheRead priced apart.
const cachedTokens = 200

type responsesRequest struct {
	Input json.RawMessage `json:"input"`
}

// answered reports whether the input already carries a command's output.
func (r responsesRequest) answered() bool {
	var items []struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(r.Input, &items) // a string input has no output
	for _, item := range items {
		if item.Type == "function_call_output" {
			return true
		}
	}
	return false
}

// responses is OpenAI's Responses API as the Codex CLI reads it, streamed: response.created, one
// output item, response.completed with the usage. It asks for one command, then says it is done.
func (s *Stub) responses(w http.ResponseWriter, r *http.Request) {
	raw, ok := readBody(w, r)
	if !ok {
		return
	}
	var request responsesRequest
	if err := json.Unmarshal(raw, &request); err != nil || len(request.Input) == 0 {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	n := s.modelCalls.Add(1)
	s.record(otherRole, r, raw)
	id := fmt.Sprintf("resp_%d", n)
	item := map[string]any{"type": "message", "role": "assistant", "id": "msg_" + id,
		"content": []any{map[string]any{"type": "output_text", "text": "e2e-stub: done", "annotations": []any{}}}}
	command := ""
	switch {
	case strings.Contains(string(request.Input), endlessMarker):
		command = "sleep 1"
	case !request.answered():
		command = "true"
	}
	if command != "" {
		arguments, err := json.Marshal(map[string]any{"cmd": command})
		if err != nil {
			panic("e2e-stub: marshal fixed command: " + err.Error())
		}
		item = map[string]any{"type": "function_call", "id": "fc_" + id, "call_id": "call_" + id,
			"name": "exec_command", "arguments": string(arguments)}
	}
	usage := map[string]any{
		"input_tokens": stubPromptTokens, "input_tokens_details": map[string]any{"cached_tokens": cachedTokens},
		"output_tokens": stubCompletionTokens, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
		"total_tokens": stubPromptTokens + stubCompletionTokens,
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for i, event := range []map[string]any{
		{"type": "response.created", "response": map[string]any{"id": id, "object": "response", "status": "in_progress", "model": "e2e-stub", "output": []any{}}},
		{"type": "response.output_item.done", "output_index": 0, "item": item},
		{"type": "response.completed", "response": map[string]any{"id": id, "object": "response", "status": "completed", "model": "e2e-stub", "output": []any{item}, "usage": usage}},
	} {
		event["sequence_number"] = i
		data, err := json.Marshal(event)
		if err != nil {
			panic("e2e-stub: marshal fixed stream: " + err.Error())
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}
```

```diff
--- a/hack/e2e-stub/server.go
+++ b/hack/e2e-stub/server.go
@@ -94,4 +94,5 @@ func New() *Stub {
 	s.registerRepoRoutes(mux)
 	mux.HandleFunc("POST /v1/chat/completions", s.completion)
+	mux.HandleFunc("POST /v1/responses", s.responses)
 	mux.HandleFunc("POST /mcp", s.mcp.serve)
 	mux.HandleFunc("GET /__mcp", s.mcp.received)
```

- [ ] **Step 4: Run it, and see it pass**

Run: `go test -race -count=1 ./hack/e2e-stub/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add hack/e2e-stub
git commit -m "test(e2e-stub): answer the Responses API"
```

## Task 6: the pinned binary, its home and a probe

The probe stands in for the harness in the proof, so the proof needs no product code. It uses the same configuration and JSON-RPC client as the driver will.

**Files:**
- Create: `images/maku-codex/codex_config.py`, `images/maku-codex/codex_rpc.py`, `images/maku-codex/probe.py`, `images/maku-codex/Dockerfile`
- Test: `images/maku-codex/tests/test_codex_config.py`

**Interfaces:**
- Produces: `codex_config.write_home(home, *, model, base_url, token_file, mcp_servers)`, `codex_config.effort_of(env) -> str`, `codex_config.PROVIDER == "gateway"`, `codex_config.CODEX_HOME == "/workspace/.codex"`; `codex_rpc.AppServer(cmd, on_message, on_exit)` with `start(cwd=, env=)`, `call(method, params, timeout)`, `post(method, params)`, `notify(method)`, `answer(id, result)`, `refuse(id, message)`, `stop(timeout) -> str`; `codex_rpc.RpcError`.

- [ ] **Step 1: Write the failing test**

```python
"""codex_config: the Codex home a run gets."""
import os
import stat
import tempfile
import tomllib
import unittest

import codex_config


class ConfigTest(unittest.TestCase):
    def write(self, **more):
        home = os.path.join(tempfile.mkdtemp(), "home")
        codex_config.write_home(home, **{"model": "tier-standard", "base_url": "http://gw:8080/m/tier-standard/v1",
                                         "token_file": "/run/agent/model/token", "mcp_servers": {}, **more})
        with open(os.path.join(home, "config.toml"), "rb") as f:
            return home, tomllib.load(f)

    def test_one_provider_and_nothing_that_calls_home(self):
        _, cfg = self.write()
        self.assertEqual((cfg["model"], cfg["model_provider"], cfg["web_search"]), ("tier-standard", "gateway", "disabled"))
        self.assertEqual(cfg["model_providers"], {"gateway": {
            "name": "gateway", "base_url": "http://gw:8080/m/tier-standard/v1", "wire_api": "responses", "supports_websockets": False,
            "auth": {"command": "/bin/cat", "args": ["/run/agent/model/token"], "refresh_interval_ms": 60000}}})
        self.assertFalse(cfg["analytics"]["enabled"] or cfg["feedback"]["enabled"] or cfg["check_for_update_on_startup"])
        self.assertEqual(cfg["otel"], {"exporter": "none", "trace_exporter": "none", "metrics_exporter": "none"})

    def test_a_command_never_runs_in_a_login_shell(self):
        _, cfg = self.write()
        self.assertIs(cfg["allow_login_shell"], False)

    def test_a_shell_can_never_be_fed_after_its_approval(self):
        _, cfg = self.write()
        self.assertIs(cfg["features"]["unified_exec_tty"], False)

    def test_every_mcp_server_asks_for_every_call(self):
        _, cfg = self.write(mcp_servers={"platform": "http://127.0.0.1:1/mcp", "cluster": "http://127.0.0.1:2/mcp"})
        self.assertEqual({n: s["default_tools_approval_mode"] for n, s in cfg["mcp_servers"].items()},
                         {"platform": "prompt", "cluster": "prompt"})

    def test_files_are_the_runs_alone(self):
        home, _ = self.write()
        for name in ("config.toml", "models.json"):
            self.assertEqual(stat.S_IMODE(os.stat(os.path.join(home, name)).st_mode), 0o600)


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 2: Run it, and see it fail**

Run: `(cd images/maku-codex && PYTHONPATH=. python3 -m unittest tests/test_codex_config.py)`
Expected: FAIL, `ModuleNotFoundError: No module named 'codex_config'`.

- [ ] **Step 3: Write the configuration**

```python
"""The Codex home of one run: config.toml, the model catalog and where they live (Codex harness design H2, H3)."""
import json
import os
import tempfile

CODEX_HOME = "/workspace/.codex"
PROVIDER = "gateway"
EFFORTS = ("low", "medium", "high")
CONTEXT_WINDOW = 200_000
TOKEN_REFRESH_MS = 60_000

# Codex features a run never uses. Each adds a tool the room cannot classify, or a request outside the
# run's allow-list. unified_exec_tty is the one that must never come back: with it, write_stdin feeds a
# shell the room approved once, and nothing asks again (tests/test_codex_contract.py pins both halves).
DISABLED_FEATURES = (
    "apps", "browser_use", "browser_use_external", "computer_use", "goals", "hooks", "image_generation",
    "in_app_browser", "model_catalog_lookup", "plugin_sharing", "plugins", "remote_plugin",
    "shell_snapshot", "skill_mcp_dependency_install", "sleep_tool", "tool_suggest", "unified_exec_tty",
    "view_image", "workspace_dependencies",
)


def _s(value: str) -> str:
    """A TOML basic string: JSON's escapes are a subset of TOML's."""
    return json.dumps(value, ensure_ascii=False)


def effort_of(env: dict) -> str:
    effort = (env.get("LLM_REASONING_EFFORT") or "high").strip().lower()
    return effort if effort in EFFORTS else "high"


def model_catalog(model: str) -> dict:
    """The one model Codex may name: the run's gateway alias."""
    return {"models": [{
        "slug": model,
        "display_name": model,
        "base_instructions": "You are a coding agent working in a repository clone.",
        "supported_reasoning_levels": [{"effort": e, "description": e} for e in EFFORTS],
        "default_reasoning_level": "high",
        "shell_type": "unified_exec",
        "apply_patch_tool_type": "freeform",
        "visibility": "list",
        "supported_in_api": True,
        "priority": 0,
        "support_verbosity": False,
        "truncation_policy": {"mode": "tokens", "limit": 10_000},
        "supports_parallel_tool_calls": False,
        "context_window": CONTEXT_WINDOW,
        "experimental_supported_tools": [],
    }]}


def config_toml(model: str, base_url: str, token_file: str, catalog_path: str, mcp_servers: dict[str, str]) -> str:
    """config.toml: one provider, the gateway, whose bearer a command re-reads from token_file."""
    lines = [
        f"model = {_s(model)}",
        f"model_provider = {_s(PROVIDER)}",
        f"model_catalog_json = {_s(catalog_path)}",
        'web_search = "disabled"',
        "check_for_update_on_startup = false",
        # A login shell reads /etc/profile, and Alpine's resets PATH: the run's own tools would be gone.
        "allow_login_shell = false",
        "",
        "[analytics]",
        "enabled = false",
        "",
        "[feedback]",
        "enabled = false",
        "",
        "[otel]",
        'exporter = "none"',
        'trace_exporter = "none"',
        'metrics_exporter = "none"',
        "",
        "[features]",
        *(f"{name} = false" for name in DISABLED_FEATURES),
        "",
        "[agents]",
        "enabled = false",
        "",
        "[skills]",
        "include_instructions = false",
        "bundled = {enabled = false}",
        "",
        f"[model_providers.{PROVIDER}]",
        f"name = {_s(PROVIDER)}",
        f"base_url = {_s(base_url)}",
        'wire_api = "responses"',
        "supports_websockets = false",
        "",
        f"[model_providers.{PROVIDER}.auth]",
        'command = "/bin/cat"',
        f"args = [{_s(token_file)}]",
        f"refresh_interval_ms = {TOKEN_REFRESH_MS}",
    ]
    for name, url in sorted(mcp_servers.items()):
        lines += ["", f"[mcp_servers.{name}]", f"url = {_s(url)}", 'default_tools_approval_mode = "prompt"']
    return "\n".join(lines) + "\n"


def _write(path: str, text: str) -> None:
    fd, tmp = tempfile.mkstemp(prefix=".tmp-", dir=os.path.dirname(path))
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write(text)
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)


def write_home(home: str, *, model: str, base_url: str, token_file: str, mcp_servers: dict[str, str]) -> None:
    """Write CODEX_HOME. No secret is in it: the token stays in its mounted file."""
    os.makedirs(home, mode=0o700, exist_ok=True)
    catalog = os.path.join(home, "models.json")
    _write(catalog, json.dumps(model_catalog(model), indent=2) + "\n")
    _write(os.path.join(home, "config.toml"), config_toml(model, base_url, token_file, catalog, mcp_servers))
```

- [ ] **Step 4: Run it, and see it pass**

Run: `(cd images/maku-codex && PYTHONPATH=. python3 -m unittest tests/test_codex_config.py)`
Expected: `Ran 5 tests`, `OK`.

- [ ] **Step 5: Write the JSON-RPC client**

```python
"""JSON-RPC over the stdio of `codex app-server` (Codex harness design H3): one message per line, no "jsonrpc" field."""
import itertools
import json
import subprocess
import sys
import threading


class RpcError(Exception):
    """The app-server refused a request, or ended before it answered."""


class AppServer:
    """Owns the process and its pipes. on_message gets every notification and server request, on the reader thread."""

    def __init__(self, cmd: list[str], on_message, on_exit):
        self.cmd = cmd
        self.on_message = on_message
        self.on_exit = on_exit
        self.process: subprocess.Popen | None = None
        self._ids = itertools.count(1)
        self._lock = threading.Lock()
        self._waiting: dict[int, dict] = {}
        self._closed = False

    def start(self, *, cwd: str, env: dict) -> None:
        # stderr is inherited for the pod's log; the protocol owns stdout.
        self.process = subprocess.Popen(self.cmd, cwd=cwd, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        text=True, encoding="utf-8", bufsize=1, start_new_session=True)
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self) -> None:
        for line in self.process.stdout:
            try:
                message = json.loads(line)
            except ValueError:
                print("agent-run: codex app-server wrote a line that is not JSON", file=sys.stderr, flush=True)
                continue
            if "method" in message:
                try:
                    self.on_message(message)
                except Exception as exc:  # noqa: BLE001 -- one message must not end the session's reader
                    print("agent-run: codex message %s failed: %s" % (message["method"], exc), file=sys.stderr, flush=True)
                    if "id" in message:
                        self.refuse(message["id"], "the driver failed on this request")
                continue
            with self._lock:
                slot = self._waiting.pop(message.get("id"), None)
            if slot is not None:
                slot["reply"] = message
                slot["done"].set()
        with self._lock:
            self._closed = True
            slots, self._waiting = list(self._waiting.values()), {}
        for slot in slots:
            slot["done"].set()
        self.on_exit()

    def _write(self, message: dict) -> None:
        data = json.dumps(message, ensure_ascii=False) + "\n"
        with self._lock:
            if self._closed or self.process is None:
                raise RpcError("the codex app-server is not running")
            try:
                self.process.stdin.write(data)
                self.process.stdin.flush()
            except OSError as exc:
                raise RpcError("the codex app-server closed its input") from exc

    def call(self, method: str, params: dict, timeout: float = 30) -> dict:
        """Send a request and wait for its result. Never from on_message: the reader would wait for itself."""
        rid, slot = next(self._ids), {"done": threading.Event(), "reply": None}
        with self._lock:
            self._waiting[rid] = slot
        try:
            self._write({"method": method, "id": rid, "params": params})
            if not slot["done"].wait(timeout):
                raise RpcError("%s was not answered in %ss" % (method, timeout))
        finally:
            with self._lock:
                self._waiting.pop(rid, None)
        reply = slot["reply"]
        if reply is None:
            raise RpcError("the codex app-server ended during %s" % method)
        if "error" in reply:
            raise RpcError("%s: %s" % (method, (reply["error"] or {}).get("message", "refused")))
        return reply.get("result") or {}

    def post(self, method: str, params: dict) -> None:
        """Send a request whose answer nobody waits for: safe from on_message."""
        self._write({"method": method, "id": next(self._ids), "params": params})

    def notify(self, method: str) -> None:
        self._write({"method": method})

    def answer(self, request_id, result: dict) -> None:
        self._write({"id": request_id, "result": result})

    def refuse(self, request_id, message: str) -> None:
        self._write({"id": request_id, "error": {"code": -32601, "message": message}})

    def stop(self, timeout: float) -> str:
        if self.process is None:
            return "not started"
        self.process.terminate()
        try:
            self.process.wait(max(0.5, timeout - 1))
            return "stopped"
        except subprocess.TimeoutExpired:
            self.process.kill()
        try:
            self.process.wait(1)
            return "killed"
        except subprocess.TimeoutExpired:
            return "killed, not yet reaped"
```

- [ ] **Step 6: Write the probe**

```python
#!/usr/bin/env python3
"""Stands in for the harness in the H1 proof (intake.sh HARNESS=codex): one Codex thread, one turn, every call accepted.

It reads the run pod's own environment and writes the same Codex home as the driver, so what the proof
sees on the gateway and at the egress is what a real run does. Test only: the image's `probe` target.
"""
import http.server
import os
import shutil
import sys
import threading

import codex_config
from codex_rpc import AppServer

ANSWERS = {
    "item/commandExecution/requestApproval": {"decision": "accept"},
    "item/fileChange/requestApproval": {"decision": "accept"},
}


class Health(http.server.BaseHTTPRequestHandler):
    def do_GET(self) -> None:  # noqa: N802
        self.send_response(200 if self.path in ("/ready", "/health") else 404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *args) -> None:
        pass


def main(env=os.environ, home: str = codex_config.CODEX_HOME, repo: str = "/workspace/repo", port: int = 8000) -> int:
    codex_config.write_home(home, model=env["MODEL"], base_url=env["LLM_BASE_URL"], token_file=env["LLM_API_KEY_FILE"], mcp_servers={})
    os.makedirs(repo, exist_ok=True)
    with open(env["TASK_FILE"], encoding="utf-8") as f:
        task = f.read()
    health = http.server.ThreadingHTTPServer(("127.0.0.1", port), Health)
    threading.Thread(target=health.serve_forever, daemon=True).start()
    done, outcome = threading.Event(), {"status": "exited"}

    def on_message(message: dict) -> None:
        if "id" in message:
            answer = ANSWERS.get(message["method"])
            server.answer(message["id"], answer) if answer else server.refuse(message["id"], "not answered")
        elif message["method"] == "turn/completed":
            outcome.update(message["params"]["turn"])
            done.set()

    server = AppServer([shutil.which("codex-app-server") or "/usr/local/bin/codex-app-server"], on_message, done.set)
    server.start(cwd=repo, env={**env, "CODEX_HOME": home})
    server.call("initialize", {"clientInfo": {"name": "maku-probe", "version": "1"}}, timeout=60)
    server.notify("initialized")
    thread = server.call("thread/start", {"model": env["MODEL"], "modelProvider": codex_config.PROVIDER, "cwd": repo,
                                          "approvalPolicy": "untrusted", "sandbox": "danger-full-access"}, timeout=60)["thread"]["id"]
    server.call("turn/start", {"threadId": thread, "input": [{"type": "text", "text": task}]}, timeout=60)
    done.wait()
    server.stop(5)
    print("codex-probe: turn %s" % outcome["status"], flush=True)
    if outcome.get("error"):
        print("codex-probe: %s" % outcome["error"], flush=True)
    return 0 if outcome["status"] == "completed" else 1


if __name__ == "__main__":
    sys.exit(main())
```

- [ ] **Step 7: Write the image's first stages**

Do not write the name of the harness entrypoint in this file yet: `copies_test.go` counts a Dockerfile that names it as a harness image, and that is Task 10.

```dockerfile
# syntax=docker/dockerfile:1
# Maku Codex runner image (Codex harness design H3). Built from the repository root:
#   docker build -f images/maku-codex/Dockerfile .
# The base is images/maku-opencode's Alpine release, so its Python lock serves both.
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS base

# Downloads happen in a stage of their own: nothing of them stays in the image but what is copied out.
FROM base AS fetch
# openai/codex release (Apache-2.0): the app-server alone, a static musl binary. Move the version and
# both sums together, then run the `test` target: tests/test_codex_contract.py is what holds an upgrade.
ARG CODEX_VERSION=0.179.0
ARG CODEX_SHA256_AMD64=c1a06842aa3831c2f30ad5bb7412e343aebad5681c77a3396fdee2ee01d9245d
ARG CODEX_SHA256_ARM64=14985dc943510244af525d94217615dbf343669d87d2f234155c1b692a6adf57
ARG TARGETARCH
COPY images/maku-harness/fetch_release.py /tmp/fetch_release.py
RUN set -eux; \
    apk add --no-cache python3 ca-certificates; \
    case "${TARGETARCH}" in \
      amd64) csum="${CODEX_SHA256_AMD64}" carch=x86_64 ;; \
      arm64) csum="${CODEX_SHA256_ARM64}" carch=aarch64 ;; \
      *) exit 1 ;; \
    esac; \
    asset="codex-app-server-${carch}-unknown-linux-musl"; \
    python3 /tmp/fetch_release.py openai/codex "rust-v${CODEX_VERSION}" "${asset}.tar.gz" /tmp/codex.tgz; \
    echo "${csum}  /tmp/codex.tgz" | sha256sum -c -; \
    tar -xzf /tmp/codex.tgz -C /tmp; \
    install -D -m 0755 "/tmp/${asset}" /out/codex-app-server

FROM base AS codex
# The harness userland contract (images/maku-harness/tests/userland-contract.sh), as in maku-opencode. Codex
# runs the model's commands in the user's own shell: bash, never BusyBox ash.
RUN set -eux; \
    apk add --no-cache python3 py3-pip git rsync ripgrep ca-certificates tini \
      bash coreutils findutils grep sed diffutils make tar gzip xz curl jq gcompat libstdc++ py3-yaml; \
    addgroup -g 10001 -S agent; \
    adduser -u 10001 -S -G agent -h /home/openhands -s /bin/bash agent; \
    mkdir -p /workspace /opt/agent/bin /etc/agent/git-hooks; \
    chown 10001:10001 /workspace; \
    find / -xdev -type f -perm /6000 -exec chmod ug-s {} +
COPY --from=fetch /out/codex-app-server /usr/local/bin/codex-app-server
COPY --chmod=0755 images/maku-codex/codex_config.py images/maku-codex/codex_rpc.py /opt/agent/

# The H1 proof's harness (charts/agent-factory/tests/intake.sh HARNESS=codex). Never published.
FROM codex AS probe
COPY --chmod=0755 images/maku-codex/probe.py /opt/agent/
USER 10001
ENTRYPOINT ["tini", "--", "python3", "/opt/agent/probe.py"]
```

- [ ] **Step 8: Build it for both architectures**

Run: `docker build --target probe -f images/maku-codex/Dockerfile -t codex-probe:dev . && docker build --target fetch --platform linux/arm64 -f images/maku-codex/Dockerfile .`
Expected: both succeed, and each log holds `/tmp/codex.tgz: OK`. The arm64 sum was read from the release's metadata and never checked against a download: this step is that check.

- [ ] **Step 9: Commit**

```bash
git add images/maku-codex
git commit -m "test(harness): build a probe on the pinned Codex binary"
```

## Task 7: the k3d leg

**Files:**
- Modify: `charts/agent-factory/tests/intake.sh`, `taskfile.yaml`, `.github/workflows/demo-e2e.yaml`
- Create: `charts/agent-factory/tests/codex-values.yaml`, `charts/agent-factory/tests/codex-egress.yaml`

**Interfaces:**
- Consumes: Task 4's route, Task 5's stub, Task 6's `probe` target.
- Produces: `task chart:codex:k3d`; the shell function `settles_like_the_gateway RUN`, used by both dollar proofs.

- [ ] **Step 1: Write the leg's values and its egress limit**

```yaml
# Test only: intake.sh HARNESS=codex, layered after usd-values.yaml. The runs' aliases move to a
# provider of the openai preset, the only one the gateway serves /v1/responses for. A preset owns its
# endpoint, so intake.sh points the rendered backends at the stub after the install.
maku-factory:
  config:
    # A stub call costs 800 x 1000/1e6 + 200 x 100/1e6 + 100 x 2000/1e6 = 1.02 USD: a session's two
    # calls fit under the run cap, and a session that never finishes passes it on its fifth.
    tiers:
      light: {runUSD: 5, taskUSD: 50}
      standard: {runUSD: 5, taskUSD: 50}
      frontier: {runUSD: 5, taskUSD: 50}
    meter:
      prices:
        stub-responses: {input: 1000, cacheRead: 100, output: 2000}

maku-gateway:
  providers:
    openai: {preset: openai, existingSecret: e2e-provider-key}
  aliases:
    public:
      agent-default: {provider: openai, model: stub-responses}
      tier-light: {provider: openai, model: stub-responses}
```

```yaml
# Test only: intake.sh HARNESS=codex. The runs reach the cluster DNS and the release namespace (the
# model gateway and the broker) and nothing else, so a session that completes needed nothing else.
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: codex-proof-egress
  namespace: agents
spec:
  podSelector: {}
  policyTypes: [Egress]
  egress:
    - to:
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}
          podSelector: {matchLabels: {k8s-app: kube-dns}}
      ports: [{port: 53, protocol: UDP}, {port: 53, protocol: TCP}]
    - to:
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: maku}}
```

- [ ] **Step 2: Extend `intake.sh`**

The existing dollar assertions move into `settles_like_the_gateway` unchanged. The Codex leg runs before the scoper's question, because the probe hands nothing off.

```diff
--- a/charts/agent-factory/tests/intake.sh
+++ b/charts/agent-factory/tests/intake.sh
@@ -16,4 +16,8 @@
 # counter for that run (max_over_time: the run's series is born at its first priced call), within 1 %,
 # with no unpriced catalog lookup and no unpriced model in the meter. Then the script stops.
+#
+# USD=1 HARNESS=codex (task chart:codex:k3d) is the Codex proof (Codex harness design H1): the same
+# settlement for a session of the pinned Codex binary on /v1/responses, a session that never finishes
+# stopped by the run's dollar cap, and both with the runs' egress limited to the gateway and the broker.
 set -euo pipefail
 cd "$(dirname "${BASH_SOURCE[0]}")/../../.."
@@ -22,6 +26,12 @@ cd "$(dirname "${BASH_SOURCE[0]}")/../../.."
 
 USD="${USD:-}"
+HARNESS="${HARNESS:-openhands}"
 NAME=maku-intake-k3d
 [[ -z $USD ]] || NAME=maku-usd-k3d
+case $HARNESS in
+  openhands) ;;
+  codex) [[ -n $USD ]] || { echo 'FAIL: HARNESS=codex is a USD proof: set USD=1' >&2; exit 2; }; NAME=maku-codex-k3d ;;
+  *) echo "FAIL: HARNESS=$HARNESS is not openhands or codex" >&2; exit 2 ;;
+esac
 NS=maku
 # TAG: the local images' tag; parallel runs on one Docker host set their own.
@@ -289,4 +299,5 @@ data:
   maku-intake.override: |
     rewrite name exact github.com e2e-stub.e2e.svc.cluster.local.
+    log
 EOF
 kubectl apply -f "$work/coredns-custom.yaml"
@@ -305,5 +316,10 @@ ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
 USER 10001
 EOF
-docker build -q -f "$work/harness.Dockerfile" -t "ghcr.io/smana/maku-harness:$TAG" "$work" >/dev/null
+if [[ $HARNESS == codex ]]; then
+  # No claim may name codex before its release, so the probe takes the OpenHands image's place.
+  docker build -q -f images/maku-codex/Dockerfile --target probe -t "ghcr.io/smana/maku-harness:$TAG" . >/dev/null
+else
+  docker build -q -f "$work/harness.Dockerfile" -t "ghcr.io/smana/maku-harness:$TAG" "$work" >/dev/null
+fi
 k3d image import -c "$NAME" "ghcr.io/smana/maku-harness:$TAG"
 
@@ -323,4 +339,5 @@ values=(-f charts/agent-factory/values-demo.yaml
 values+=(-f "$VALUES" --set "maku-gateway.identity.issuer=$(kubectl get --raw /.well-known/openid-configuration | jq -r .issuer)")
 [[ -z $USD ]] || values+=(-f charts/agent-factory/tests/usd-values.yaml)
+[[ $HARNESS != codex ]] || values+=(-f charts/agent-factory/tests/codex-values.yaml)
 # The system roots, not the throwaway CA this script trusts elsewhere (SSL_CERT_FILE).
 (unset SSL_CERT_FILE; curl -fsSL "https://github.com/kubernetes-sigs/gateway-api/releases/download/$GATEWAY_API/standard-install.yaml") |
@@ -334,4 +351,12 @@ helm install intake-crds charts/agent-factory-crds -n "$NS" --create-namespace -
 kubectl wait --for=condition=Established crd -l app.kubernetes.io/part-of=agent-factory --timeout=120s
 helm install intake charts/agent-factory -n "$NS" --create-namespace "${values[@]}" --timeout 5m
+if [[ $HARNESS == codex ]]; then
+  # An overridden host drops the preset's TLS (agentgateway 1.8.1, proxy/httpproxy.rs), so plain http.
+  for alias in agent-default tier-light; do
+    kubectl -n "$NS" patch agentgatewaybackend "openai-$alias" --type=json -p '[
+      {"op":"add","path":"/spec/ai/provider/host","value":"e2e-stub.e2e.svc.cluster.local"},
+      {"op":"add","path":"/spec/ai/provider/port","value":8080}]' >/dev/null
+  done
+fi
 
 step "wait for the database, the controllers and the model gateway"
@@ -524,4 +549,44 @@ if [[ -z $USD ]]; then
 fi
 
+# settles_like_the_gateway RUN: the run's USD in the factory's ledger is the gateway's own cost for it,
+# within 1 %, with no unpriced lookup and no unpriced model. Sets gwsel, the run's series.
+vmq() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
+vmval() { vmq "$1" | jq -r '.data.result[0].value[1] // empty'; }
+factory_metrics() {
+  local pod
+  pod=$(kubectl -n "$NS" get pods -l app.kubernetes.io/name=agent-factory -o jsonpath='{.items[0].metadata.name}')
+  kubectl get --raw "/api/v1/namespaces/$NS/pods/$pod:9090/proxy/metrics"
+}
+settles_like_the_gateway() {
+  local run=$1 id subject settled='' gw='' unpriced
+  id=${run#run-}
+  jq -e '.spec.meteredBy == "gateway"' <<<"$(kubectl -n agents get agentruns.maku.ogenki.io "$run" -o json)" >/dev/null ||
+    die "$run is not metered by the gateway (spec.meteredBy)"
+  subject="system:serviceaccount:agents:$run"
+  gwsel="job=\"model-gateway\", namespace=\"$NS\", ar_agent=\"$subject\""
+  for _ in $(seq 90); do
+    settled=$(factory_metrics 2>/dev/null | sed -nE "s/^[a-z_]*run_settled_usd\{[^}]*run=\"$id\"[^}]*\} ([0-9.e+-]+)$/\1/p" | head -1)
+    gw=$(vmval "sum(max_over_time(agentgateway_gen_ai_client_cost_usd_total{$gwsel}[1h]))" 2>/dev/null || true)
+    if [[ -n $settled && -n $gw ]] && awk -v s="$settled" 'BEGIN { exit !(s > 0) }'; then break; fi
+    sleep 5
+  done
+  if [[ -z $gw ]] || ! awk -v g="$gw" 'BEGIN { exit !(g > 0) }'; then
+    vmq "count by (__name__, job, namespace) ({__name__=~\"agentgateway_gen_ai.*\", ar_agent=\"$subject\"})" >&2 || true
+    die "the gateway priced nothing for $run (agentgateway_gen_ai_client_cost_usd_total: '$gw')"
+  fi
+  if [[ -z $settled ]] || ! awk -v s="$settled" 'BEGIN { exit !(s > 0) }'; then
+    die "the factory settled no USD for $run (run_settled_usd: '$settled')"
+  fi
+  awk -v s="$settled" -v g="$gw" 'BEGIN { d = s - g; if (d < 0) d = -d; t = 0.01 * g; if (t < 0.0001) t = 0.0001; exit !(d <= t) }' ||
+    die "$run settled $settled USD in the factory's ledger, but the gateway priced it $gw USD (over 1 %)"
+  echo "ok: $run settled $settled USD; the gateway's cost counter reads $gw USD"
+  # Not unpriced: every catalog lookup for the run found its model, and the meter priced every model.
+  unpriced=$(vmval "sum(max_over_time(agentgateway_cost_catalog_lookups_total{$gwsel, status!=\"Exact\"}[1h]))" || true)
+  [[ -z $unpriced || $unpriced == 0 ]] || die "the gateway's catalog missed $unpriced lookups for $run: $(vmq "max_over_time(agentgateway_cost_catalog_lookups_total{$gwsel}[1h])")"
+  ! factory_metrics | grep -E '^[a-z_]*meter_unpriced_model_runs_total\{' | grep -vE ' 0$' ||
+    die "the factory's meter left a model unpriced"
+  echo "ok: no unpriced catalog lookup for $run, and no unpriced model in the meter"
+}
+
 issue_body=$(cat <<'EOF'
 # Document the verification command
@@ -535,4 +600,73 @@ EOF
 )
 
+if [[ $HARNESS == codex ]]; then
+  # The Codex proof (Codex harness design H1). The run is the factory's own scoper; its image is the
+  # probe, which drives the pinned Codex through one turn and hands nothing off.
+  kubectl apply -f charts/agent-factory/tests/codex-egress.yaml
+  kubectl -n metrics rollout status deploy/vmsingle --timeout=120s >/dev/null
+  run_of_issue() { # run_of_issue ISSUE: the first run of the issue's task, once it exists
+    local task run
+    for _ in $(seq 90); do
+      task=$(kubectl get tasks.maku.ogenki.io -A -o json | jq -r --argjson n "$1" '[.items[] | select(.spec.issue == $n)][0].metadata.name // empty')
+      run=$(kubectl -n agents get agentruns.maku.ogenki.io -l "agents.ogenki.io/task=$task" -o json |
+        jq -r '.items | sort_by(.metadata.creationTimestamp) | .[0].metadata.name // empty')
+      if [[ -n $task && $run =~ ^run-[a-z2-7]{8}$ ]]; then printf '%s\n' "$run"; return 0; fi
+      sleep 2
+    done
+    die "issue #$1 started no run"
+  }
+  run_field() { kubectl -n agents get agentruns.maku.ogenki.io "$1" -o json | jq -r "$2 // empty"; }
+
+  step "H1: a Codex session through the gateway, its egress limited to the gateway, completes"
+  issue=$(new_issue 'docs: the Codex session' "$issue_body")
+  run=$(run_of_issue "$issue")
+  kubectl -n agents wait --for=condition=Ready "pod/$run" --timeout=180s >/dev/null || true # it may already be over
+  kubectl -n agents logs -f "$run" -c harness --pod-running-timeout=180s >"$work/codex.log" 2>&1 || true
+  grep -qx 'codex-probe: turn completed' "$work/codex.log" || { cat "$work/codex.log" >&2; die 'the Codex session did not complete'; }
+  got=$(curl_stub "$stub_url/__received" | jq -c '[.[] | select(.path == "/v1/responses")] | last')
+  jq -e --arg auth "$key_digest" '.model == "stub-responses" and .authorization == $auth' <<<"$got" >/dev/null ||
+    die "the provider did not receive Codex's call through the gateway: $got"
+
+  step "H1: the session settles in the factory's ledger at the gateway's cost for it"
+  settles_like_the_gateway "$run"
+
+  step "H1: a session that never finishes ends at the run's dollar cap"
+  issue=$(new_issue 'docs: the endless Codex session' "$issue_body
+
+e2e-stub: never finish")
+  run=$(run_of_issue "$issue")
+  for _ in $(seq 90); do
+    ip=$(kubectl -n agents get pod "$run" -o jsonpath='{.status.podIP}' 2>/dev/null || true)
+    [[ -n $ip ]] && break
+    sleep 1
+  done
+  [[ -n $ip ]] || die "$run has no pod address"
+  for _ in $(seq 90); do
+    [[ -n $(run_field "$run" '.metadata.annotations["agents.ogenki.io/revoked"]') ]] && break
+    sleep 5
+  done
+  revoked=$(run_field "$run" '.metadata.annotations["agents.ogenki.io/revoked"]')
+  [[ -n $revoked ]] || die "the endless run $run was never revoked"
+  kubectl -n "$NS" logs deploy/agent-factory >"$work/factory.log"
+  grep -E "run revoked.*${run#run-}.*run-usd" "$work/factory.log" || die "$run was revoked ($revoked), but not by its dollar cap"
+  for _ in $(seq 60); do
+    [[ $(kubectl -n agents get pod "$run" -o jsonpath='{.status.phase}' 2>/dev/null || true) == Running ]] || break
+    sleep 2
+  done
+  [[ $(kubectl -n agents get pod "$run" -o jsonpath='{.status.phase}' 2>/dev/null || true) != Running ]] ||
+    die "$run was revoked and its pod still runs"
+  echo "ok: $run ended at its dollar cap ($revoked)"
+
+  step "H1: the hosts the sessions asked for, which their egress refused"
+  # CoreDNS logs each name with the pod that asked (coredns-custom, above).
+  kubectl -n kube-system logs deploy/coredns --tail=-1 >"$work/dns.log"
+  grep -F "[INFO] $ip:" "$work/dns.log" | grep -oE '"(A|AAAA) IN [^ ]+' | awk '{print $3}' | sort -u >"$work/names"
+  [[ -s $work/names ]] || die "CoreDNS logged no name from the run's pod $ip: this step read nothing"
+  grep -v '\.cluster\.local\.$' "$work/names" >"$work/refused" || true
+  [[ ! -s $work/refused ]] || { cat "$work/refused" >&2; die 'Codex asked for these hosts: turn each off in codex_config.py, or list it in the docs and here'; }
+  echo "ok: no host outside the cluster"
+  exit 0
+fi
+
 step "TestStatusCommentGeneration: scoper question has one status and separate events"
 issue=$(new_issue 'docs: answer the scoper question' "$issue_body")
@@ -562,41 +696,7 @@ if [[ -n $USD ]]; then
   step "USD: the scoper run settles in the factory's ledger at the gateway's cost for it"
   kubectl -n metrics rollout status deploy/vmsingle --timeout=120s >/dev/null
-  vmq() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
-  vmval() { vmq "$1" | jq -r '.data.result[0].value[1] // empty'; }
-  factory_metrics() {
-    local pod
-    pod=$(kubectl -n "$NS" get pods -l app.kubernetes.io/name=agent-factory -o jsonpath='{.items[0].metadata.name}')
-    kubectl get --raw "/api/v1/namespaces/$NS/pods/$pod:9090/proxy/metrics"
-  }
   run=$(kubectl -n agents get agentruns.maku.ogenki.io -o json | jq -r '[.items[] | select(.spec.role == "triager")] | sort_by(.metadata.creationTimestamp) | .[0].metadata.name // empty')
   [[ $run =~ ^run-[a-z2-7]{8}$ ]] || die "no scoper AgentRun in agents: '$run'"
-  id=${run#run-}
-  jq -e '.spec.meteredBy == "gateway"' <<<"$(kubectl -n agents get agentruns.maku.ogenki.io "$run" -o json)" >/dev/null ||
-    die "$run is not metered by the gateway (spec.meteredBy)"
-  subject="system:serviceaccount:agents:$run"
-  gwsel="job=\"model-gateway\", namespace=\"$NS\", ar_agent=\"$subject\""
-  settled='' gw=''
-  for _ in $(seq 90); do
-    settled=$(factory_metrics 2>/dev/null | sed -nE "s/^[a-z_]*run_settled_usd\{[^}]*run=\"$id\"[^}]*\} ([0-9.e+-]+)$/\1/p" | head -1)
-    gw=$(vmval "sum(max_over_time(agentgateway_gen_ai_client_cost_usd_total{$gwsel}[1h]))" 2>/dev/null || true)
-    if [[ -n $settled && -n $gw ]] && awk -v s="$settled" 'BEGIN { exit !(s > 0) }'; then break; fi
-    sleep 5
-  done
-  if [[ -z $gw ]] || ! awk -v g="$gw" 'BEGIN { exit !(g > 0) }'; then
-    vmq "count by (__name__, job, namespace) ({__name__=~\"agentgateway_gen_ai.*\", ar_agent=\"$subject\"})" >&2 || true
-    die "the gateway priced nothing for $run (agentgateway_gen_ai_client_cost_usd_total: '$gw')"
-  fi
-  if [[ -z $settled ]] || ! awk -v s="$settled" 'BEGIN { exit !(s > 0) }'; then
-    die "the factory settled no USD for $run (run_settled_usd: '$settled')"
-  fi
-  awk -v s="$settled" -v g="$gw" 'BEGIN { d = s - g; if (d < 0) d = -d; t = 0.01 * g; if (t < 0.0001) t = 0.0001; exit !(d <= t) }' ||
-    die "$run settled $settled USD in the factory's ledger, but the gateway priced it $gw USD (over 1 %)"
-  echo "ok: $run settled $settled USD; the gateway's cost counter reads $gw USD"
-  # Not unpriced: every catalog lookup for the run found its model, and the meter priced every model.
-  unpriced=$(vmval "sum(max_over_time(agentgateway_cost_catalog_lookups_total{$gwsel, status!=\"Exact\"}[1h]))" || true)
-  [[ -z $unpriced || $unpriced == 0 ]] || die "the gateway's catalog missed $unpriced lookups for $run: $(vmq "max_over_time(agentgateway_cost_catalog_lookups_total{$gwsel}[1h])")"
-  ! factory_metrics | grep -E '^[a-z_]*meter_unpriced_model_runs_total\{' | grep -vE ' 0$' ||
-    die "the factory's meter left a model unpriced"
-  echo "ok: no unpriced catalog lookup for $run, and no unpriced model in the meter"
+  settles_like_the_gateway "$run"
   # The labels the dashboards split by, on the real agentgateway (step 6 PR C's open question).
   series() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/series?match%5B%5D=$(jq -rn --arg q "$1" '$q|@uri')"; }
```

- [ ] **Step 3: Add the task and the nightly leg**

```diff
--- a/.github/workflows/demo-e2e.yaml
+++ b/.github/workflows/demo-e2e.yaml
@@ -21,4 +21,5 @@
 #   usd:     on the nightly schedule, `task chart:usd:k3d`: the factory-level USD proof, a gateway-mode
 #            run that must settle in the factory's ledger at agentgateway's own cost for it. No secret.
+#            Its codex leg, `task chart:codex:k3d`, proves the same for the pinned Codex binary.
 #   install-upgrade: on the nightly schedule, `task install:upgrade` (v4 step 7, PR G; D23, IN11): the
 #            newest release, installed from its own `maku install --print` and cosign-verified charts on
@@ -299,9 +300,14 @@ jobs:
   # the identity provider and the model provider, a gateway-mode scoper run is priced by agentgateway's
   # catalog and must settle in the factory's ledger at the gateway's own cost counter for it, with
-  # nothing unpriced (intake.sh USD=1). It needs no secret, so it always runs.
+  # nothing unpriced (intake.sh USD=1). The codex leg proves the same for the pinned Codex binary on
+  # /v1/responses, and that its run ends at its dollar cap. It needs no secret, so it always runs.
   usd:
     if: github.event_name != 'pull_request' && inputs.only != 'install'
     runs-on: ubuntu-latest
     timeout-minutes: 45
+    strategy:
+      fail-fast: false
+      matrix:
+        proof: [usd, codex]
     permissions:
       contents: read
@@ -315,5 +321,5 @@ jobs:
       - run: mise use -g aqua:k3d-io/k3d@5.9.0
       - uses: docker/setup-buildx-action@8d2750c68a42422c14e847fe6c8ac0403b4cbd6f # v3.12.0
-      - run: task chart:usd:k3d
+      - run: task chart:${{ matrix.proof }}:k3d
 
   # The nightly install jobs (v4 step 7, PR G; D23, IN11): an upgrade from the newest release to this
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -274,4 +274,9 @@ tasks:
       - USD=1 bash charts/agent-factory/tests/intake.sh
 
+  chart:codex:k3d:
+    desc: "The Codex proof on k3d: a session of the pinned Codex binary through the gateway settles in the factory's ledger, one that never finishes ends at its dollar cap, and neither asks for another host (intake.sh USD=1 HARNESS=codex)"
+    cmds:
+      - USD=1 HARNESS=codex bash charts/agent-factory/tests/intake.sh
+
   chart:identity:k3d:
     desc: Prove the broker in preset generic against the in-cluster stub issuer on throwaway k3d (docker, k3d; not part of check)
```

- [ ] **Step 4: Check the scripts**

Run: `shellcheck -x charts/agent-factory/tests/intake.sh && task lint`
Expected: no output from shellcheck.

- [ ] **Step 5: The OpenHands proof still passes**

Run: `task chart:usd:k3d`
Expected: `ok: run-… settled … USD; the gateway's cost counter reads … USD`. This proves the refactor of Step 2.

- [ ] **Step 6: Run the Codex proof**

Run: `task chart:codex:k3d`
Expected, in this order:

```text
codex-probe: turn completed            (read from the run's log)
ok: run-… settled … USD; the gateway's cost counter reads … USD
ok: no unpriced catalog lookup for run-…, and no unpriced model in the meter
ok: run-… ended at its dollar cap (…)
ok: no host outside the cluster
```

- [ ] **Step 7: Commit, push, and run it in CI**

```bash
git add charts/agent-factory/tests taskfile.yaml .github/workflows/demo-e2e.yaml
git commit -m "test(harness): prove Codex's cost, cap and hosts on k3d"
gh workflow run demo-e2e.yaml --ref "$(git branch --show-current)" -f only=all
```

Expected: the job `usd (codex)` is green. Link the run in PR (c).

### Stop gate

PRs (d) to (g) start only when Step 7 is green. If a proof fails:

| Proof | First thing to check | If it cannot be fixed |
|---|---|---|
| Cost within 1 % | Whether agentgateway counts cached input in `input` on this route. The two numbers differ by the cached share | Stop. Report it upstream with the two readings |
| Dollar cap | Whether the meter saw the run's series (`ar_agent`), then whether the revocation reached the pod | Stop |
| Hosts | The names the step prints. Turn each off in `codex_config.py` | A host that cannot be turned off and that Codex does not need: list it in the docs and in the script. One that it needs: stop |

To stop means: do not merge (d) to (g), leave Codex out of `internal/harness`, and keep the gap on the Compare page with one line that says why. (a) and (b) stay: they change nothing for anybody. (c) stays as the test that will say when it is fixed, with its CI leg removed.

---

# PR (d): the image and the driver

## Task 8: events and roles

**Files:**
- Create: `images/maku-codex/codex_events.py`, `images/maku-codex/codex_roles.py`
- Test: `images/maku-codex/tests/test_codex_units.py`

**Interfaces:**
- Produces: `codex_events.started(item) -> dict | None`, `completed(item, rejected) -> dict | None`, `usage(last) -> dict`, `unwrap(command) -> str`, `clip(text) -> str`, `EventLog.append(event)`, `EventLog.page(page_id, limit, *, hide=()) -> (items, next_id)`; `codex_roles.denial(role, tool, action, repo_dir) -> str | None`. Tools are named `shell`, `patch` and `<server>_<tool>`, which `internal/bridge/classify_tables.go` already classifies.

- [ ] **Step 1: Write the failing test**

```python
"""codex_events and codex_roles, without the Codex binary."""
import tempfile
import unittest

import codex_events
import codex_roles


class EventsTest(unittest.TestCase):
    def test_unwrap_gives_the_script_the_model_wrote(self):
        cases = {
            "/bin/bash -lc 'git push origin HEAD'": "git push origin HEAD",
            "/bin/bash -lc \"echo \\\"it's \"'$HOME'\"\\\"\"": 'echo "it\'s $HOME"',
            "/bin/bash -lc bash": "bash",
            "/bin/bash -c 'task check'": "task check",
            "git status": "git status",
            "python3 -c 'print(1)'": "python3 -c 'print(1)'",
            "/bin/bash -lc 'unterminated": "/bin/bash -lc 'unterminated",
        }
        for command, want in cases.items():
            with self.subTest(command=command):
                self.assertEqual(codex_events.unwrap(command), want)

    def test_results(self):
        shell = {"type": "commandExecution", "id": "c1", "command": "/bin/bash -lc true"}
        cases = [
            ({**shell, "status": "completed", "aggregatedOutput": "ok"}, None, "ObservationEvent", False),
            ({**shell, "status": "failed", "aggregatedOutput": "no", "exitCode": 1}, None, "ObservationEvent", True),
            ({**shell, "status": "declined"}, "why", "UserRejectObservation", None),
            ({"type": "fileChange", "id": "c1", "changes": [], "status": "failed"}, None, "AgentErrorEvent", None),
            ({"type": "mcpToolCall", "id": "c1", "server": "s", "tool": "t", "status": "failed", "error": {"message": "x"}}, "why",
             "UserRejectObservation", None),
        ]
        for item, rejected, kind, is_error in cases:
            with self.subTest(item=item):
                got = codex_events.completed(item, rejected)
                self.assertEqual((got["kind"], got["tool_call_id"]), (kind, "c1"))
                self.assertEqual(got.get("observation", {}).get("is_error"), is_error)

    def test_items_the_room_does_not_show(self):
        for kind in ("reasoning", "plan", "contextCompaction", "somethingNew"):
            self.assertIsNone(codex_events.started({"type": kind, "id": "x"}))
            self.assertIsNone(codex_events.completed({"type": kind, "id": "x"}, None))

    def test_pages_are_inclusive_and_hide_without_moving_a_cursor(self):
        log = codex_events.EventLog()
        for kind in ("A", "UsageEvent", "B", "C"):
            log.append({"kind": kind})
        hide = ("UsageEvent",)
        first, following = log.page("", 2, hide=hide)
        self.assertEqual(([e["kind"] for e in first], following), (["A", "B"], "codex-00000003"))
        last, following = log.page(first[-1]["id"], 100, hide=hide)
        self.assertEqual(([e["kind"] for e in last], following), (["B", "C"], ""))
        self.assertEqual(log.page("unknown", 100), ([], ""))


class RolesTest(unittest.TestCase):
    def test_denials(self):
        inside, outside = {"changes": [{"path": "a.txt"}]}, {"changes": [{"path": "/etc/passwd"}]}
        moved = {"changes": [{"path": "a.txt", "to": "../a.txt"}]}
        cases = [
            ("implementer", "patch", inside, False), ("implementer", "patch", outside, True), ("implementer", "patch", moved, True),
            ("implementer", "shell", {"command": "git push"}, False), ("tester", "shell", {"command": "cd x && git  push"}, True),
            ("reviewer", "patch", inside, True), ("triager", "patch", inside, True), ("tester", "patch", inside, True),
            ("reviewer", "shell", {"command": "git diff"}, False), ("reviewer", "platform_room_read", {}, False),
            ("", "shell", {"command": "true"}, True), ("stranger", "platform_room_read", {}, True),
        ]
        repo = tempfile.mkdtemp()
        for role, tool, action, denied in cases:
            with self.subTest(role=role, tool=tool, action=action):
                self.assertEqual(codex_roles.denial(role, tool, action, repo) is not None, denied)


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 2: Run it, and see it fail**

Run: `(cd images/maku-codex && PYTHONPATH=. python3 -m unittest tests/test_codex_units.py)`
Expected: FAIL, `ModuleNotFoundError: No module named 'codex_events'`.

- [ ] **Step 3: Write the event mapping and the log**

```python
"""Codex thread items as Maku's normalized harness events, and the log the bridge pages (Codex harness design H3)."""
import os
import shlex
import threading

MAX_TEXT = 64 << 10
SHELLS = ("bash", "sh", "zsh")
TOOL_ITEMS = ("commandExecution", "fileChange", "mcpToolCall")


def clip(text) -> str:
    text = str(text or "")
    return text if len(text) <= MAX_TEXT else text[:MAX_TEXT] + "\n[cut: %d more characters]" % (len(text) - MAX_TEXT)


def unwrap(command: str) -> str:
    """The script the model wrote: Codex runs it as `/bin/bash -lc '<script>'`, and the room classifies the script."""
    try:
        argv = shlex.split(command)
    except ValueError:
        return command
    if len(argv) == 3 and os.path.basename(argv[0]) in SHELLS and argv[1] in ("-lc", "-c"):
        return argv[2]
    return command


def tool_call(item: dict) -> tuple[str, dict]:
    """The tool name and arguments the room classifies: OpenCode's names for the shell and the patch tool."""
    kind = item.get("type")
    if kind == "commandExecution":
        return "shell", {"command": unwrap(str(item.get("command") or ""))}
    if kind == "fileChange":
        changes = []
        for c in item.get("changes") or []:
            how = c.get("kind") or {}
            changes.append({"path": str(c.get("path") or ""), "kind": how.get("type", ""), "diff": clip(c.get("diff")),
                            **({"to": str(how["move_path"])} if how.get("move_path") else {})})
        return "patch", {"path": changes[0]["path"] if changes else "", "changes": changes}
    arguments = item.get("arguments")
    return "%s_%s" % (item.get("server"), item.get("tool")), arguments if isinstance(arguments, dict) else {}


def _text(text) -> list[dict]:
    return [{"type": "text", "text": clip(text)}]


def _result_text(item: dict) -> str:
    parts = (item.get("result") or {}).get("content") or []
    return "\n".join(str(p.get("text") or "") for p in parts if isinstance(p, dict) and p.get("type") == "text")


def started(item: dict) -> dict | None:
    if item.get("type") not in TOOL_ITEMS:
        return None
    name, action = tool_call(item)
    return {"kind": "ActionEvent", "source": "agent", "tool_name": name, "tool_call_id": str(item.get("id") or ""), "action": action}


def completed(item: dict, rejected: str | None) -> dict | None:
    """The event of a finished item; rejected is why the driver declined it, None when it did not."""
    kind = item.get("type")
    if kind == "userMessage":
        text = "\n".join(str(p.get("text") or "") for p in item.get("content") or [] if p.get("type") == "text")
        return {"kind": "MessageEvent", "source": "user", "llm_message": {"content": _text(text)}}
    if kind == "agentMessage":
        return {"kind": "MessageEvent", "source": "agent", "llm_message": {"content": _text(item.get("text"))}} if item.get("text") else None
    if kind not in TOOL_ITEMS:
        return None
    base = {"source": "environment", "tool_name": tool_call(item)[0], "tool_call_id": str(item.get("id") or "")}
    status = item.get("status")
    if rejected is not None or status == "declined":
        return {**base, "kind": "UserRejectObservation", "rejection_reason": rejected or "declined"}
    if kind == "commandExecution":
        return {**base, "kind": "ObservationEvent",
                "observation": {"content": _text(item.get("aggregatedOutput")), "is_error": status != "completed"}}
    if status == "failed":
        detail = (item.get("error") or {}).get("message") if kind == "mcpToolCall" else "the patch did not apply"
        return {**base, "kind": "AgentErrorEvent", "error": clip(detail or "tool error")}
    return {**base, "kind": "ObservationEvent",
            "observation": {"content": _text(_result_text(item) if kind == "mcpToolCall" else "applied"), "is_error": False}}


def usage(last: dict) -> dict:
    """One response's tokens in the shape agent-run's budget reads: input without cache reads, output without reasoning."""
    cached, reasoning = int(last.get("cachedInputTokens") or 0), int(last.get("reasoningOutputTokens") or 0)
    return {"kind": "UsageEvent", "source": "agent", "usage": {
        "input": max(0, int(last.get("inputTokens") or 0) - cached),
        "output": max(0, int(last.get("outputTokens") or 0) - reasoning),
        "reasoning": reasoning, "cache": {"read": cached}}}


class EventLog:
    """Append-only, in memory: it lives as long as the conversation, and a restarted bridge reads it again."""

    def __init__(self):
        self._lock = threading.Lock()
        self._events: list[dict] = []

    def append(self, event: dict) -> None:
        with self._lock:
            self._events.append({"id": "codex-%08d" % len(self._events), **event})

    def page(self, page_id: str, limit: int, *, hide: tuple[str, ...] = ()) -> tuple[list[dict], str]:
        """Up to limit events from page_id, inclusive, and the first id of the next page ("" on the last)."""
        with self._lock:
            events = [e for e in self._events if e["kind"] not in hide]
        start = 0
        if page_id:
            start = next((i for i, e in enumerate(events) if e["id"] == page_id), len(events))
        end = start + max(1, limit)
        return events[start:end], events[end]["id"] if end < len(events) else ""
```

- [ ] **Step 4: Write the role limits**

```python
"""What each Maku role may never do in Codex, whatever the room answers (Codex harness design H3)."""
import os

READ_ONLY_EDITS = "Denied: a %s does not edit files. Say what should change instead."
OUTSIDE = "Denied: %s is outside the repository clone."
UNKNOWN = "Denied: this run's role has no tools."
NO_PUSH = "Denied: a tester does not push."
ROLES = ("implementer", "reviewer", "tester", "triager")


def denial(role: str, tool: str, action: dict, repo_dir: str) -> str | None:
    """Why role may not make this call, or None: the room decides the rest."""
    if role not in ROLES:
        return UNKNOWN
    if tool == "patch":
        if role != "implementer":
            return READ_ONLY_EDITS % role
        root = os.path.realpath(repo_dir)
        for change in action.get("changes") or []:
            for target in (change["path"], change.get("to") or change["path"]):
                if os.path.commonpath([root, os.path.realpath(os.path.join(root, target))]) != root:
                    return OUTSIDE % target
    if tool == "shell" and role == "tester" and "git push" in " ".join(action.get("command", "").split()):
        return NO_PUSH
    return None
```

- [ ] **Step 5: Run it, and see it pass**

Run: `(cd images/maku-codex && PYTHONPATH=. python3 -m unittest tests/test_codex_units.py)`
Expected: `Ran 5 tests`, `OK`.

- [ ] **Step 6: Commit**

```bash
git add images/maku-codex
git commit -m "feat(harness): map Codex items to room events"
```

## Task 9: the driver, against the real binary

**Files:**
- Create: `images/maku-codex/codex_driver.py`, `images/maku-codex/codex_api.py`, `images/maku-codex/tests/stubs.py`
- Test: `images/maku-codex/tests/test_codex_contract.py`

**Interfaces:**
- Consumes: Tasks 6 and 8; `HarnessDriver`, `ConversationRequest(env, task, rules, span)` and `EventPage(items, next_cursor)` of `images/maku-harness/`; `MCPCredentialProxy` and `LLMTraceparentProxy` of `images/maku-opencode/`.
- Produces: `codex_driver.CodexDriver(env, *, trace_env=None, runner=None, home=…, repo_dir=…, port=8000, command=None)`.

Behaviour to keep in mind while reading the code:

- With a room (`BRIDGE_URL` is set), every call waits for it from the first one. Without a room nobody can answer, so every call the role allows is accepted.
- A role's denial comes first and the room never sees that call as pending.
- Codex's answer to an approval has no field for a reason. The driver steers the reason in first, under a `clientUserMessageId` it then hides from the log.
- A steered message is kept until Codex records it. If the turn ends before that, it opens the next turn.
- `POST /run` answers 409 while a call waits. It never accepts one.

- [ ] **Step 1: Write the scripted servers**

```python
"""A scripted Responses provider and MCP server on loopback, for the tests that run the pinned Codex binary."""
import http.server
import json
import threading


def message(text: str) -> dict:
    return {"type": "message", "role": "assistant", "id": "msg", "content": [{"type": "output_text", "text": text}]}


def command(call_id: str, cmd: str, **more) -> dict:
    return {"type": "function_call", "id": "fc_" + call_id, "call_id": call_id, "name": "exec_command",
            "arguments": json.dumps({"cmd": cmd, **more})}


def function(call_id: str, name: str, arguments: dict, namespace: str | None = None) -> dict:
    return {"type": "function_call", "id": "fc_" + call_id, "call_id": call_id, "name": name,
            **({"namespace": namespace} if namespace else {}), "arguments": json.dumps(arguments)}


def patch(call_id: str, text: str) -> dict:
    return {"type": "custom_tool_call", "id": "ct_" + call_id, "call_id": call_id, "name": "apply_patch", "input": text}


def add_file(path: str) -> str:
    return "*** Begin Patch\n*** Add File: %s\n+hello\n*** End Patch" % path


class _Server:
    def __init__(self, handler):
        self._server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
        self._server.daemon_threads = True
        self.port = self._server.server_address[1]
        threading.Thread(target=self._server.serve_forever, daemon=True).start()

    def close(self) -> None:
        self._server.shutdown()
        self._server.server_close()


class _Quiet(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args) -> None:
        pass

    def reply(self, code: int, data: bytes, content_type: str = "application/json", **headers) -> None:
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        for key, value in headers.items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(data)


class Provider(_Server):
    """Answers the n-th POST /responses with script[n], a list of output items, a callable(body), or an HTTP status."""

    USAGE = {"input_tokens": 1000, "input_tokens_details": {"cached_tokens": 200}, "output_tokens": 100,
             "output_tokens_details": {"reasoning_tokens": 40}, "total_tokens": 1100}

    def __init__(self, script: list):
        self.script, self.requests, self.other = script, [], []
        self.gates: dict[int, threading.Event] = {}
        self.arrived: dict[int, threading.Event] = {}
        lock, stub = threading.Lock(), self

        class Handler(_Quiet):
            def do_GET(self) -> None:  # noqa: N802
                stub.other.append("GET " + self.path)
                self.reply(404, b"{}")

            def do_POST(self) -> None:  # noqa: N802
                body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
                if not self.path.endswith("/responses"):
                    stub.other.append("POST " + self.path)
                    self.reply(404, b"{}")
                    return
                with lock:
                    n = len(stub.requests)
                    stub.requests.append({"path": self.path, "authorization": self.headers.get("Authorization"), "body": body})
                if n in stub.arrived:
                    stub.arrived[n].set()
                if n in stub.gates:
                    stub.gates[n].wait(20)
                step = stub.script[n] if n < len(stub.script) else [message("done")]
                if callable(step):
                    step = step(body)
                if isinstance(step, int):
                    self.reply(step, json.dumps({"error": {"message": "stub says %d" % step}}).encode())
                    return
                events = [{"type": "response.created", "response": {"id": "r%d" % n}}]
                events += [{"type": "response.output_item.done", "output_index": i, "item": item} for i, item in enumerate(step)]
                events += [{"type": "response.completed", "response": {"id": "r%d" % n, "usage": stub.USAGE}}]
                data = "".join("event: %s\ndata: %s\n\n" % (e["type"], json.dumps(e)) for e in events)
                try:
                    self.reply(200, data.encode(), "text/event-stream")
                except (BrokenPipeError, ConnectionResetError):
                    pass

        super().__init__(Handler)

    def hold(self, n: int) -> tuple[threading.Event, threading.Event]:
        """Make the n-th request wait: (set when it arrives, set to let it be answered)."""
        self.arrived[n], self.gates[n] = threading.Event(), threading.Event()
        return self.arrived[n], self.gates[n]

    def tools(self, n: int = 0) -> list[str]:
        return sorted(t.get("name") or t.get("type") for t in self.requests[n]["body"].get("tools") or [])

    def text(self, n: int) -> str:
        return json.dumps(self.requests[n]["body"]["input"], ensure_ascii=False)


class MCP(_Server):
    """A streamable-HTTP MCP server with one tool, echo, that records its calls."""

    def __init__(self):
        self.calls: list[dict] = []
        stub = self

        class Handler(_Quiet):
            def do_GET(self) -> None:  # noqa: N802
                self.reply(405, b"")

            def do_DELETE(self) -> None:  # noqa: N802
                self.reply(200, b"")

            def do_POST(self) -> None:  # noqa: N802
                msg = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)))
                method = msg.get("method")
                if "id" not in msg:
                    self.reply(202, b"")
                    return
                if method == "initialize":
                    result = {"protocolVersion": msg["params"]["protocolVersion"], "capabilities": {"tools": {}},
                              "serverInfo": {"name": "stub", "version": "1"}}
                elif method == "tools/list":
                    result = {"tools": [{"name": "echo", "description": "echo", "inputSchema": {
                        "type": "object", "properties": {"text": {"type": "string"}}}}]}
                elif method == "tools/call":
                    stub.calls.append(msg["params"])
                    result = {"content": [{"type": "text", "text": "echo: " + msg["params"]["arguments"].get("text", "")}]}
                else:
                    self.reply(200, json.dumps({"jsonrpc": "2.0", "id": msg["id"], "error": {"code": -32601, "message": "no"}}).encode())
                    return
                self.reply(200, json.dumps({"jsonrpc": "2.0", "id": msg["id"], "result": result}).encode())

        super().__init__(Handler)
```

- [ ] **Step 2: Write the failing contract suite**

`MatrixTest` is the role × provider matrix (H6): it fails when a cell is missing.

```python
"""The pinned Codex binary, driven by CodexDriver over its loopback API against scripted servers. No network, no model."""
import json
import os
import tempfile
import time
import unittest
import urllib.error
import urllib.request

import stubs
from codex_driver import CodexDriver
from harness_types import ConversationRequest

BINARY = os.environ.get("CODEX_APP_SERVER", "/usr/local/bin/codex-app-server")
CID = "11111111-2222-3333-4444-555555555555"


def commands() -> list[list[str]]:
    """The argv of every live process, from /proc: BusyBox's ps has no -e."""
    found = []
    for pid in filter(str.isdigit, os.listdir("/proc")):
        try:
            with open("/proc/%s/cmdline" % pid, encoding="utf-8", errors="replace") as f:
                found.append(f.read().rstrip("\0").split("\0"))
        except OSError:
            pass  # it ended meanwhile
    return found


class Session(unittest.TestCase):
    def begin(self, script: list, *, role: str = "implementer", room: bool = True, mcp: bool = False, env: dict | None = None):
        self.dir = tempfile.mkdtemp()
        self.repo = os.path.join(self.dir, "repo")
        self.token = os.path.join(self.dir, "token")
        self.set_token("token-one")
        self.provider = stubs.Provider(script)
        self.addCleanup(self.provider.close)
        environ = {**{k: os.environ[k] for k in ("PATH", "HOME") if k in os.environ}, "ROLE": role, "MODEL": "tier-standard", "CONVERSATION_ID": CID,
                   "LLM_BASE_URL": "http://127.0.0.1:%d/m/tier-standard/v1" % self.provider.port, "LLM_API_KEY_FILE": self.token,
                   **({"BRIDGE_URL": "http://127.0.0.1:1"} if room else {}), **(env or {})}
        if mcp:
            self.mcp = stubs.MCP()
            self.addCleanup(self.mcp.close)
            environ |= {"MCP_URL": "http://127.0.0.1:%d/mcp" % self.mcp.port, "MCP_TOKEN_FILE": self.token}
        self.driver = CodexDriver(environ, home=os.path.join(self.dir, "home"), repo_dir=self.repo, port=0, command=[BINARY])
        self.driver.start()
        self.addCleanup(self.driver.stop, 5)
        self.driver.wait_ready(20)
        self.driver.create_conversation(ConversationRequest(env=environ, task="the task", rules="the rules"))

    def set_token(self, value: str) -> None:
        with open(self.token, "w", encoding="utf-8") as f:
            f.write(value)

    def http(self, method: str, path: str = "", body: dict | None = None):
        url = "http://127.0.0.1:%d/api/conversations/%s%s" % (self.driver.api.port, CID, path)
        req = urllib.request.Request(url, method=method, data=None if body is None else json.dumps(body).encode())
        with urllib.request.urlopen(req, timeout=15) as resp:
            return json.loads(resp.read())

    def status(self) -> str:
        return self.http("GET")["execution_status"]

    def until(self, *wanted: str, within: float = 20) -> str:
        end = time.monotonic() + within
        while (got := self.status()) not in wanted:
            self.assertLess(time.monotonic(), end, "still %s, want %s; events %s" % (got, wanted, self.kinds()))
            time.sleep(0.02)
        return got

    def events(self) -> list[dict]:
        return self.http("GET", "/events/search?limit=100&sort_order=TIMESTAMP")["items"]

    def kinds(self) -> list[str]:
        return [e["kind"] for e in self.events()]

    def answer(self, accept: bool, reason: str = "") -> None:
        self.http("POST", "/events/respond_to_confirmation", {"accept": accept, "reason": reason})


class ContractTest(Session):
    def test_a_command_gets_the_runs_environment(self):
        # PATH holds the tools mise installed, GIT_TOKEN_FILE is what git's credential helper reads.
        path = "/run-tools:" + os.environ["PATH"]
        self.begin([[stubs.command("c1", 'echo "[$PATH] [$GIT_TOKEN_FILE]"; shopt login_shell')]], room=False,
                   env={"PATH": path, "GIT_TOKEN_FILE": "/run/agent/git/token"})
        self.until("finished")
        said = next(e for e in self.events() if e["kind"] == "ObservationEvent")["observation"]["content"][0]["text"]
        self.assertIn("[%s] [/run/agent/git/token]" % path, said)
        self.assertRegex(said, r"login_shell\s+off")

    def test_offers_only_the_tools_a_room_can_classify(self):
        self.begin([], mcp=True)
        self.until("finished")
        # Codex adds the three resource readers beside any MCP server. The run's servers offer no resource, and
        # the credential proxy is the only way to them.
        self.assertEqual(self.provider.tools(), [
            "apply_patch", "exec_command", "list_mcp_resource_templates", "list_mcp_resources", "mcp__platform",
            "message_user", "read_mcp_resource", "write_stdin"])

    def test_a_question_to_the_user_is_refused_and_the_turn_goes_on(self):
        ask = {"questions": [{"id": "q", "header": "h", "question": "which?", "options": [
            {"label": "a", "description": "a"}, {"label": "b", "description": "b"}]}]}
        self.begin([[stubs.function("c1", "request_user_input", ask, namespace="message_user")]])
        self.until("finished")
        self.assertEqual(len(self.provider.requests), 2)

    def test_calls_only_the_responses_route_with_the_mounted_token(self):
        self.begin([])
        self.until("finished")
        self.assertEqual(self.provider.other, [])
        got = self.provider.requests[0]
        self.assertEqual((got["path"], got["authorization"]), ("/m/tier-standard/v1/responses", "Bearer token-one"))
        self.assertEqual((got["body"]["model"], got["body"]["store"]), ("tier-standard", False))
        self.assertIn("the rules", self.provider.text(0))

    def test_rereads_the_token_after_a_401(self):
        def expired(_body):
            self.set_token("token-two")
            return 401
        self.begin([expired])
        self.until("finished")
        self.assertEqual([r["authorization"] for r in self.provider.requests], ["Bearer token-one", "Bearer token-two"])

    def test_holds_a_command_until_the_room_accepts(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))
        action = self.events()[-1]
        self.assertEqual((action["kind"], action["tool_name"], action["action"]), ("ActionEvent", "shell", {"command": "echo hi > made"}))
        self.answer(True)
        self.until("finished")
        self.assertTrue(os.path.exists(os.path.join(self.repo, "made")))
        self.assertEqual(self.kinds(), ["MessageEvent", "ActionEvent", "ObservationEvent", "MessageEvent"])

    def test_holds_a_patch_until_the_room_accepts(self):
        self.begin([[stubs.patch("c1", stubs.add_file("a.txt"))]])
        self.until("waiting_for_confirmation")
        action = self.events()[-1]
        self.assertEqual((action["tool_name"], os.path.basename(action["action"]["path"])), ("patch", "a.txt"))
        self.answer(True)
        self.until("finished")
        self.assertTrue(os.path.exists(os.path.join(self.repo, "a.txt")))

    def test_a_rejection_stops_the_call_and_its_reason_reaches_the_model(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.answer(False, "use the README instead")
        self.until("finished")
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))
        rejected = next(e for e in self.events() if e["kind"] == "UserRejectObservation")
        self.assertEqual((rejected["tool_call_id"], rejected["rejection_reason"]), ("c1", "use the README instead"))
        self.assertIn("use the README instead", self.provider.text(1))
        self.assertEqual(self.kinds().count("MessageEvent"), 2, "the reason is not a second user message")

    def test_answers_every_call_of_a_step_at_once(self):
        self.begin([[stubs.command("c1", "echo a > a"), stubs.command("c2", "echo b > b")]])
        end = time.monotonic() + 20
        while self.kinds().count("ActionEvent") < 2 or len(self.driver._held) < 2:
            self.assertLess(time.monotonic(), end)
            time.sleep(0.02)
        self.answer(True)
        self.until("finished")
        self.assertEqual(sorted(os.listdir(self.repo)), ["a", "b"])

    def test_a_shell_cannot_be_fed_after_its_approval(self):
        def feed(body):
            session = json.dumps(body["input"]).split("session ID ")[1].split("\\n")[0]
            return [stubs.function("c2", "write_stdin", {"session_id": int(session), "chars": "echo no > made\n", "yield_time_ms": 300})]
        self.begin([[stubs.command("c1", "sleep 3; cat", yield_time_ms=300)], feed])
        self.until("waiting_for_confirmation")
        self.answer(True)
        self.until("finished")
        self.assertIn("stdin is closed for this session", self.provider.text(2))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))

    def test_a_terminal_is_refused(self):
        self.begin([[stubs.command("c1", "bash", tty=True)]])
        self.until("finished")
        self.assertIn("TTY execution is disabled", self.provider.text(1))
        self.assertNotIn("ActionEvent", self.kinds())

    def test_steers_a_running_turn(self):
        self.begin([[stubs.command("c1", "true")]], room=False)
        # request 1 is the one after the command: the message sent while request 0 waits is in it.
        self.until("finished")
        arrived, gate = self.provider.hold(2)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        gate.set()
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(3))

    def test_interrupts_and_continues(self):
        self.begin([])
        self.until("finished")
        arrived, gate = self.provider.hold(1)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        self.assertEqual(self.kinds()[-1], "InterruptEvent")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")

    def test_a_message_steered_into_an_interrupted_turn_opens_the_next_one(self):
        self.begin([])
        self.until("finished")
        arrived, gate = self.provider.hold(1)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        self.http("POST", "/interrupt")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")
        self.assertEqual(self.provider.text(2).count("and look at X"), 1)
        said = [e["llm_message"]["content"][0]["text"] for e in self.events() if e["kind"] == "MessageEvent" and e["source"] == "user"]
        self.assertEqual(said, ["the task", "go on", "and look at X"])

    def test_an_interrupt_ends_a_running_command(self):
        self.begin([[stubs.command("c1", "sleep 30; echo late > made")]], room=False)
        end = time.monotonic() + 10
        while "ActionEvent" not in self.kinds():
            self.assertLess(time.monotonic(), end)
            time.sleep(0.02)
        self.assertTrue([c for c in commands() if c[:2] == ["sleep", "30"]], "the command never ran")
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        self.assertEqual([c for c in commands() if c[:2] == ["sleep", "30"]], [])

    def test_a_run_while_a_call_waits_never_accepts_it(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        with self.assertRaises(urllib.error.HTTPError) as refused:
            self.http("POST", "/run")
        refused.exception.close()
        self.assertEqual((refused.exception.code, self.status()), (409, "waiting_for_confirmation"))

    def test_a_restarted_bridge_finds_the_same_log_and_the_held_call(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        before = self.events()
        self.http("POST", "/confirmation_policy", {"policy": {"kind": "AlwaysConfirm"}})  # what a starting bridge sends
        self.assertEqual((self.events(), self.status()), (before, "waiting_for_confirmation"))
        self.answer(True)
        self.until("finished")
        self.assertEqual(self.events()[:len(before)], before)
        self.assertTrue(os.path.exists(os.path.join(self.repo, "made")))

    def test_a_steering_message_supersedes_a_held_call(self):
        self.begin([[stubs.command("c1", "echo hi > made")]])
        self.until("waiting_for_confirmation")
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "stop that"}], "run": False})
        self.answer(False, "superseded")
        self.until("finished")
        self.assertIn("stop that", self.provider.text(1))
        self.assertFalse(os.path.exists(os.path.join(self.repo, "made")))

    def test_mcp_calls_are_held_like_commands(self):
        for accept in (True, False):
            with self.subTest(accept=accept):
                self.begin([[stubs.function("c1", "echo", {"text": "hi"}, namespace="mcp__platform")]], mcp=True)
                self.until("waiting_for_confirmation")
                action = self.events()[-1]
                self.assertEqual((action["tool_name"], action["action"]), ("platform_echo", {"text": "hi"}))
                self.answer(accept, "no")
                self.until("finished")
                self.assertEqual(len(self.mcp.calls), 1 if accept else 0)
                last = self.events()[2]
                self.assertEqual(last["kind"], "ObservationEvent" if accept else "UserRejectObservation")

    def test_roles_are_held_without_a_room(self):
        cases = {"implementer": True, "reviewer": False, "triager": False, "tester": False, "stranger": False}
        for role, edits in cases.items():
            with self.subTest(role=role):
                self.begin([[stubs.patch("c1", stubs.add_file("a.txt"))]], role=role, room=False)
                self.until("finished")
                self.assertEqual(os.path.exists(os.path.join(self.repo, "a.txt")), edits)

    def test_a_patch_outside_the_clone_is_denied(self):
        self.begin([[stubs.patch("c1", stubs.add_file("../out.txt"))]], room=False)
        self.until("finished")
        self.assertFalse(os.path.exists(os.path.join(self.dir, "out.txt")))
        self.assertIn("outside the repository clone", self.provider.text(1))

    def test_a_refused_model_call_ends_the_turn_as_an_error(self):
        self.begin([403] * 20)
        self.until("error")
        self.assertLessEqual(len(self.provider.requests), 6, "a refused run must not hammer the gateway")
        self.assertEqual(self.kinds()[-1], "ConversationErrorEvent")

    def test_counts_each_response_once(self):
        self.begin([[stubs.command("c1", "true")]], room=False)
        self.until("finished")
        got = [e["usage"] for e in self.driver.events(CID).items if e["kind"] == "UsageEvent"]
        self.assertEqual(got, [{"input": 800, "output": 60, "reasoning": 40, "cache": {"read": 200}}] * 2)

    def test_a_dead_server_is_an_error_not_a_wait(self):
        self.begin([[stubs.command("c1", "true")]])
        self.until("waiting_for_confirmation")
        self.driver.server.process.kill()
        self.until("error")
        self.assertEqual(self.events()[-1]["code"], "harness_exited")


ROLES = ("implementer", "reviewer", "tester", "triager")
PROVIDERS = ("openai",)  # internal/harness lists the same: Codex speaks the Responses API only
CAPABILITIES = ("tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read")


class MatrixTest(Session):
    """Every role on every provider Codex may use, one session each: no cell is skipped."""

    def test_matrix(self):
        covered = set()
        for provider in PROVIDERS:
            for role in ROLES:
                with self.subTest(provider=provider, role=role):
                    covered |= {(provider, role, c) for c in self.cells(role)}
        self.assertEqual(covered, {(p, r, c) for p in PROVIDERS for r in ROLES for c in CAPABILITIES})

    def cells(self, role: str) -> list[str]:
        self.begin([
            [stubs.command("c1", "echo ran")], [stubs.patch("c2", stubs.add_file("a.txt"))],
            [stubs.function("c3", "echo", {"text": "hi"}, namespace="mcp__platform")], [stubs.message("first turn done")],
        ], role=role, mcp=True)
        for _ in range(3 if role == "implementer" else 2):  # the others' patch is denied before the room sees it
            self.until("waiting_for_confirmation")
            self.answer(True)
        self.until("finished")
        results = {e["tool_call_id"]: e["kind"] for e in self.events() if e.get("source") == "environment"}
        edited = role == "implementer"
        self.assertEqual(results, {"c1": "ObservationEvent", "c2": "ObservationEvent" if edited else "UserRejectObservation",
                                   "c3": "ObservationEvent"})
        self.assertEqual((os.path.exists(os.path.join(self.repo, "a.txt")), len(self.mcp.calls)), (edited, 1))
        self.assertEqual(self.events()[-1]["llm_message"]["content"][0]["text"], "first turn done")
        self.assertEqual(sum(e["kind"] == "UsageEvent" for e in self.driver.events(CID).items), 4)
        arrived, gate = self.provider.hold(4)
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "go on"}], "run": True})
        self.assertTrue(arrived.wait(10))
        self.http("POST", "/events", {"role": "user", "content": [{"type": "text", "text": "and look at X"}], "run": False})
        self.http("POST", "/interrupt")
        self.assertEqual(self.status(), "paused")
        gate.set()
        self.http("POST", "/run")
        self.until("finished")
        self.assertIn("and look at X", self.provider.text(5))
        return ["tools", "edit", "mcp", "steer", "interrupt", "resume", "usage", "final_read"]


if __name__ == "__main__":
    unittest.main()
```

- [ ] **Step 3: Get the binary on the host, and see the suite fail**

```bash
docker build --target fetch -f images/maku-codex/Dockerfile -t codex-fetch:dev .
id=$(docker create codex-fetch:dev true) && docker cp "$id:/out/codex-app-server" /tmp/codex-app-server && docker rm "$id"
export CODEX_APP_SERVER=/tmp/codex-app-server PYTHONPATH=images/maku-codex:images/maku-codex/tests:images/maku-harness:images/maku-opencode
python3 -m unittest images/maku-codex/tests/test_codex_contract.py
```

Expected: FAIL, `ModuleNotFoundError: No module named 'codex_driver'`.

- [ ] **Step 4: Write the loopback API**

```python
"""The loopback HTTP the bridge reads: agent-server's conversation routes, over a CodexDriver (design H3)."""
import http.server
import json
import threading
import urllib.parse

from codex_rpc import RpcError

MAX_BODY = 1 << 20
MAX_LIMIT = 100
# agent-run counts these for the budget; the room has no use for them.
HIDDEN = ("UsageEvent",)


class LoopbackAPI:
    def __init__(self, driver, host: str, port: int):
        api = self
        self.driver = driver

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def do_GET(self) -> None:  # noqa: N802
                self._send(*api.get(self.path))

            def do_POST(self) -> None:  # noqa: N802
                length = int(self.headers.get("Content-Length") or 0)
                if length > MAX_BODY:
                    self.close_connection = True
                    self._send(413, {})
                    return
                raw = self.rfile.read(length)
                try:
                    body = json.loads(raw) if raw.strip() else {}
                except ValueError:
                    self._send(400, {})
                    return
                self._send(*api.post(self.path, body))

            def _send(self, code: int, body: dict) -> None:
                data = json.dumps(body, ensure_ascii=False).encode("utf-8")
                self.send_response(code)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def log_message(self, *args) -> None:
                pass

        self._server = http.server.ThreadingHTTPServer((host, port), Handler)
        self._server.daemon_threads = True
        self.port = self._server.server_address[1]

    def start(self) -> None:
        threading.Thread(target=self._server.serve_forever, daemon=True).start()

    def stop(self) -> None:
        self._server.shutdown()
        self._server.server_close()

    def _route(self, path: str) -> str | None:
        """What follows this run's conversation, or None for another path or before it exists."""
        cid = self.driver.conversation_id()
        base = "/api/conversations/" + urllib.parse.quote(cid, safe="")
        if not cid or not (path == base or path.startswith(base + "/")):
            return None
        return path[len(base):]

    def get(self, target: str) -> tuple[int, dict]:
        url = urllib.parse.urlsplit(target)
        if url.path in ("/health", "/ready"):
            return (200, {}) if self.driver.ready() else (503, {})
        route, cid = self._route(url.path), self.driver.conversation_id()
        if route == "":
            return 200, {"id": cid, "execution_status": self.driver.status(cid), "tags": {"effort": self.driver.effort}}
        if route == "/events/search":
            query = urllib.parse.parse_qs(url.query)
            try:
                limit = min(MAX_LIMIT, max(1, int(query.get("limit", [MAX_LIMIT])[0])))
            except ValueError:
                return 400, {}
            items, following = self.driver.log.page(query.get("page_id", [""])[0], limit, hide=HIDDEN)
            return 200, {"items": items, "next_page_id": following or None}
        return 404, {}

    def post(self, path: str, body) -> tuple[int, dict]:
        route, cid = self._route(path), self.driver.conversation_id()
        if route is None or not isinstance(body, dict):
            return 404 if route is None else 400, {}
        try:
            if route == "/events":
                text = "\n".join(str(p.get("text") or "") for p in body.get("content") or [] if isinstance(p, dict))
                self.driver.send(cid, text, run=body.get("run") is True)
            elif route == "/events/respond_to_confirmation":
                self.driver.respond(body.get("accept") is True, str(body.get("reason") or ""))
            elif route == "/run":
                return (200, {}) if self.driver.run() else (409, {})
            elif route == "/interrupt":
                self.driver.interrupt(cid)
            elif route == "/confirmation_policy":
                if (body.get("policy") or {}).get("kind") != "AlwaysConfirm":
                    return 400, {}
                self.driver.always_confirm()
            else:
                return 404, {}
        except RpcError:
            return 502, {}
        return 200, {}
```

- [ ] **Step 5: Write the driver**

```python
"""Codex app-server driver for agent-run (Codex harness design H3).

Codex speaks JSON-RPC on stdio, which only its parent process can reach. This driver is that parent: it
keeps the thread, the turn and the approvals, and serves the bridge the loopback HTTP it already reads.
"""
import os
import shutil
import sys
import threading
import time

import browser_tools
import codex_api
import codex_config
import codex_events
import codex_roles
from codex_rpc import AppServer, RpcError
from harness_driver import HarnessDriver
from harness_types import ConversationRequest, EventPage

REPO_DIR = "/workspace/repo"
DEFAULT_PORT = 8000
CONTINUE = "Continue."
DENIAL_ID = "maku-denial"
STEER_ID = "maku-steer"
MCP_APPROVAL = "mcp_tool_call"
PAGE = 100


class CodexDriver(HarnessDriver):
    """Drives one Codex thread for one run."""

    def __init__(self, env: dict, *, trace_env: dict | None = None, runner=None, home: str = codex_config.CODEX_HOME,
                 repo_dir: str = REPO_DIR, port: int = DEFAULT_PORT, command: list[str] | None = None):
        self.env = dict(env)
        self.trace_env = dict(trace_env or {})
        self.runner = runner
        self.home, self.repo_dir, self.port = home, repo_dir, port
        self.command = command or [shutil.which("codex-app-server") or "/usr/local/bin/codex-app-server"]
        self.role = (env.get("ROLE") or "").strip()
        self.model = (env.get("MODEL") or "agent-default").strip()
        self.effort = codex_config.effort_of(env)
        self.log = codex_events.EventLog()
        self.api: codex_api.LoopbackAPI | None = None
        self.server: AppServer | None = None
        self.proxies: list = []
        self._lock = threading.RLock()
        # A run with a room holds every call for the bridge from the first one; without a room nobody can answer.
        self._confirm = bool(env.get("BRIDGE_URL"))
        self._ready = self._starting = self._stopping = False
        self._cid = self._thread = self._turn = ""
        self._ended = ""  # how the last turn ended: completed, interrupted or failed
        self._stuck = ""
        self._calls: dict[str, tuple[str, dict]] = {}  # item id -> the tool and arguments shown to the room
        self._held: dict = {}  # JSON-RPC request id -> (item id, how to accept, how to decline)
        self._rejected: dict[str, str] = {}  # item id -> why
        self._queue: list[str] = []
        self._notes = 0
        self._steered: dict[str, str] = {}  # client id -> a message Codex took but has not yet put in the thread
        self._loop_events: list[dict] = []
        self._seen: set[str] = set()
        self._tracer = None

    # --- lifecycle -------------------------------------------------------------------------------------------

    def _traceparent(self) -> str | None:
        return self.trace_env.get("AGENT_RUN_TRACEPARENT") or self.env.get("TRACEPARENT") or self.trace_env.get("TRACEPARENT")

    def _mcp_servers(self) -> dict[str, str]:
        """The run's MCP servers behind the credential proxy, which re-reads each token for each request."""
        import mcp_proxy
        placeholder = self.env.get("MCP_TOKEN") or "maku-egress-injected" if self.env.get("SUBSTRATE_MODE") == "1" else None
        servers = {}
        for name, url, token in (("platform", self.env.get("MCP_URL"), self.env.get("MCP_TOKEN_FILE")),
                                 ("cluster", self.env.get("CLUSTER_MCP_URL"), self.env.get("CLUSTER_MCP_TOKEN_FILE"))):
            if not url or not (token or placeholder):
                continue
            proxy = mcp_proxy.MCPCredentialProxy(upstream_url=url, token_file=token or None, traceparent=self._traceparent(),
                                                 vision=self.env.get("SCREENSHOTS_VISION") == "1", placeholder_token=placeholder)
            servers[name] = proxy.start()
            self.proxies.append(proxy)
        if browser := browser_tools.browser_url(self.env):
            servers["browser"] = browser
        return servers

    def _model_url(self) -> str:
        url, traceparent = self.env["LLM_BASE_URL"], self._traceparent()
        if not traceparent:
            return url
        import llm_proxy
        proxy = llm_proxy.LLMTraceparentProxy(url, traceparent)
        self.proxies.append(proxy)
        return proxy.start()

    def _token_file(self) -> str:
        if path := self.env.get("LLM_API_KEY_FILE"):
            return path
        # Substrate injects the credential at the egress: Codex only needs something to send.
        os.makedirs(self.home, mode=0o700, exist_ok=True)
        path = os.path.join(self.home, "placeholder")
        with open(path, "w", encoding="utf-8") as f:
            f.write(self.env.get("LLM_API_KEY") or "maku-egress-injected")
        return path

    def _server_env(self) -> dict[str, str]:
        out = {k: v for k, v in self.env.items() if not k.startswith("OTEL_")}
        out.setdefault("PATH", os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"))
        out["CODEX_HOME"] = self.home
        return out

    def start(self) -> None:
        codex_config.write_home(self.home, model=self.model, base_url=self._model_url(), token_file=self._token_file(),
                                mcp_servers=self._mcp_servers())
        os.makedirs(self.repo_dir, exist_ok=True)  # agent-run clones into it after the start
        self.server = AppServer(self.command, self._on_message, self._on_exit)
        self.server.start(cwd=self.repo_dir, env=self._server_env())
        host = "0.0.0.0" if self.env.get("SUBSTRATE_MODE") == "1" else "127.0.0.1"
        self.api = codex_api.LoopbackAPI(self, host, self.port)
        self.api.start()

    def wait_ready(self, deadline_s: int = 120) -> None:
        self.server.call("initialize", {"clientInfo": {"name": "maku", "version": "1"}}, timeout=deadline_s)
        self.server.notify("initialized")
        self._ready = True

    def ready(self) -> bool:
        return self._ready

    def create_conversation(self, request: ConversationRequest) -> str:
        cid = request.env.get("CONVERSATION_ID") or self.env.get("CONVERSATION_ID") or "codex"
        # "untrusted" is the only policy that asks for every command and patch when Codex's own sandbox is off.
        started = self.server.call("thread/start", {
            "model": self.model, "modelProvider": codex_config.PROVIDER, "cwd": self.repo_dir,
            "approvalPolicy": "untrusted", "sandbox": "danger-full-access", "developerInstructions": request.rules,
        }, timeout=60)
        if started.get("approvalPolicy") != "untrusted" or started.get("modelProvider") != codex_config.PROVIDER:
            raise RuntimeError("codex did not take the run's approval policy or provider: refusing to run")
        with self._lock:
            self._thread, self._cid = started["thread"]["id"], cid
        self._attach_tracer(request.span)
        self.send(cid, request.task, run=True)
        return cid

    def close(self, conversation_id: str) -> None:
        if self._tracer is not None:
            self._tracer.flush()

    def stop(self, timeout: float = 10) -> str:
        self._stopping = True
        outcome = self.server.stop(timeout) if self.server is not None else "not started"
        for part in [self.api, *self.proxies]:
            if part is not None:
                part.stop()
        return outcome

    # --- what Codex says -------------------------------------------------------------------------------------

    def _on_exit(self) -> None:
        with self._lock:
            self._turn, self._starting, self._ended = "", False, "failed"
            self._held.clear()
        if not self._stopping:
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": "harness_exited",
                             "detail": "the codex app-server ended"})

    def _on_message(self, message: dict) -> None:
        method, params = message["method"], message.get("params") or {}
        if "id" in message:
            self._on_request(message["id"], method, params)
            return
        if params.get("threadId") != self._thread:
            return
        if method == "turn/started":
            with self._lock:
                self._turn, self._starting, self._ended = params["turn"]["id"], False, ""
        elif method == "turn/completed":
            self._turn_completed(params["turn"])
        elif method == "item/started":
            if event := codex_events.started(params["item"]):
                with self._lock:
                    self._calls[event["tool_call_id"]] = (event["tool_name"], event["action"])
                self.log.append(event)
        elif method == "item/completed":
            self._item_completed(params["item"])
        elif method == "thread/tokenUsage/updated":
            self.log.append(codex_events.usage(params["tokenUsage"]["last"]))
        elif method == "serverRequest/resolved":
            with self._lock:
                self._held.pop(params.get("requestId"), None)

    def _item_completed(self, item: dict) -> None:
        client_id = str(item.get("clientId") or "") if item.get("type") == "userMessage" else ""
        if client_id.startswith(DENIAL_ID):
            return  # the driver's own note: the rejection event carries it
        with self._lock:
            self._steered.pop(client_id, None)
            self._calls.pop(item.get("id"), None)
            rejected = self._rejected.pop(item.get("id"), None)
        if event := codex_events.completed(item, rejected):
            self.log.append(event)

    def _turn_completed(self, turn: dict) -> None:
        status = turn.get("status") or "failed"
        if status == "failed":
            error = turn.get("error") or {}
            info = error.get("codexErrorInfo")
            code = info if isinstance(info, str) else next(iter(info), "error") if isinstance(info, dict) else "error"
            self.log.append({"kind": "ConversationErrorEvent", "source": "environment", "code": code,
                             "detail": codex_events.clip(error.get("message"))})
        elif status == "interrupted":
            self.log.append({"kind": "InterruptEvent", "source": "environment"})
        with self._lock:
            self._turn, self._starting, self._ended = "", False, status
            self._held.clear()
            # Codex drops a steered message its turn ended before reading: it opens the next turn instead.
            self._queue, self._steered = list(self._steered.values()) + self._queue, {}

    def _on_request(self, request_id, method: str, params: dict) -> None:
        """An approval. What the driver does not know, it refuses: a new kind of request never runs unread."""
        if method in ("item/commandExecution/requestApproval", "item/fileChange/requestApproval"):
            item_id, yes, no = params.get("itemId"), {"decision": "accept"}, {"decision": "decline"}
            known = params.get("kind", "command") == "command"
        elif method == "mcpServer/elicitation/request":
            item_id = self._mcp_item(params)
            yes, no = {"action": "accept", "content": None}, {"action": "decline", "content": None}
            known = bool(item_id)
        else:
            self.server.refuse(request_id, "maku does not answer %s" % method)
            return
        with self._lock:
            call = self._calls.get(item_id)
        if not known or call is None:
            self.server.answer(request_id, no)
            return
        why = codex_roles.denial(self.role, call[0], call[1], self.repo_dir)
        if why:
            self._reject(request_id, item_id, no, why)
        elif self._confirm:
            with self._lock:
                self._held[request_id] = (item_id, yes, no)
        else:
            self.server.answer(request_id, yes)

    def _mcp_item(self, params: dict) -> str:
        """The started MCP call this approval is for; "" for a server's own question."""
        meta = params.get("_meta") or {}
        if meta.get("codex_approval_kind") != MCP_APPROVAL:
            return ""
        name = "%s_%s" % (params.get("serverName"), meta.get("tool_name"))
        with self._lock:
            held = {item for item, _, _ in self._held.values()}
            return next((i for i, (tool, _) in self._calls.items() if tool == name and i not in held), "")

    def _reject(self, request_id, item_id: str, no: dict, why: str) -> None:
        """Decline, with the reason: Codex's answer has no field for one, so it goes in first as a message."""
        with self._lock:
            self._rejected[item_id] = why
            self._notes += 1
            note = {"threadId": self._thread, "expectedTurnId": self._turn, "input": [{"type": "text", "text": why}],
                    "clientUserMessageId": "%s-%d" % (DENIAL_ID, self._notes)}
        self.server.post("turn/steer", note)
        self.server.answer(request_id, no)

    # --- what the bridge and agent-run ask -------------------------------------------------------------------

    def conversation_id(self) -> str:
        return self._cid

    def always_confirm(self) -> None:
        self._confirm = True

    def respond(self, accept: bool, reason: str) -> None:
        """Answer every held call at once, as the bridge's confirmer expects."""
        with self._lock:
            held, self._held = self._held, {}
        for request_id, (item_id, yes, no) in held.items():
            if accept:
                self.server.answer(request_id, yes)
            else:
                self._reject(request_id, item_id, no, reason or "Declined.")

    def status(self, conversation_id: str) -> str:
        with self._lock:
            if self._stuck:
                return "stuck"
            if self._held:
                return "waiting_for_confirmation"
            if self._turn or self._starting:
                return "running"
            return {"completed": "finished", "interrupted": "paused", "failed": "error"}.get(self._ended, "idle")

    def events(self, conversation_id: str, cursor: str = "") -> EventPage:
        items, following = self.log.page(cursor, PAGE)
        return EventPage(items=items, next_cursor=following)

    def send(self, conversation_id: str, text: str, run: bool = True) -> None:
        with self._lock:
            turn = self._turn
            self._notes += 1
            client_id = "%s-%d" % (STEER_ID, self._notes)
            if turn:
                self._steered[client_id] = text
            else:
                self._queue.append(text)
        if turn:
            try:
                self.server.call("turn/steer", {"threadId": self._thread, "expectedTurnId": turn, "clientUserMessageId": client_id,
                                                "input": [{"type": "text", "text": text}]})
                return
            except RpcError:  # the turn ended under it: the message opens the next one
                with self._lock:
                    if self._steered.pop(client_id, None) is not None:
                        self._queue.append(text)
        if run:
            self.run()

    def run(self) -> bool:
        """Start a turn with the queued messages. False while one runs: it never answers a held call."""
        with self._lock:
            if self._turn or self._starting:
                return False
            texts, self._queue = self._queue or [CONTINUE], []
            self._starting = True
        try:
            self.server.call("turn/start", {"threadId": self._thread, "effort": self.effort,
                                            "input": [{"type": "text", "text": t} for t in texts]})
        except RpcError:
            with self._lock:
                self._starting, self._queue = False, texts + self._queue
            raise
        return True

    def interrupt(self, conversation_id: str, timeout: float = 10) -> None:
        with self._lock:
            turn = self._turn
        if not turn:
            return
        self.server.call("turn/interrupt", {"threadId": self._thread, "turnId": turn}, timeout=timeout)
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            with self._lock:
                if self._turn != turn:
                    return
            time.sleep(0.05)

    # --- agent-run's own observers ---------------------------------------------------------------------------

    def _attach_tracer(self, span) -> None:
        if span is not None:
            import event_tracing
            self._tracer = event_tracing.EventTracer(root_span=span)

    def on_event(self, event: dict) -> None:
        """Feed each event once to the tracer and the stuck detector."""
        if event["id"] in self._seen:
            return
        self._seen.add(event["id"])
        if self._tracer is not None:
            self._tracer.consume(event)
        self._loop_events.append(event)
        if self._stuck:
            return
        import loop_guard
        if pattern := loop_guard.detect(self._loop_events):
            with self._lock:
                self._stuck = pattern
            try:
                self.interrupt(self._cid, timeout=5)
            except RpcError as exc:
                print("agent-run: codex stuck interrupt failed: %s" % exc, file=sys.stderr, flush=True)
```

- [ ] **Step 6: Run the suite, and see it pass**

Run: `python3 -m unittest images/maku-codex/tests/test_codex_contract.py` (with Step 3's two variables)
Expected: `Ran 25 tests`, `OK`, in about 45 s.

- [ ] **Step 7: See the suite catch the dangerous setting**

Take `"unified_exec_tty"` out of `DISABLED_FEATURES` and run `test_codex_contract.ContractTest.test_a_shell_cannot_be_fed_after_its_approval` and `test_a_terminal_is_refused`.
Expected: at least one FAIL. Put it back.

- [ ] **Step 8: Commit**

```bash
git add images/maku-codex
git commit -m "feat(harness): drive Codex over app-server"
```

## Task 10: the image, and the places that must know it

**Files:**
- Modify: `images/maku-codex/Dockerfile`, `images/maku-harness/agent_run.py:470-481`, `internal/harness/harness.go`, `internal/harness/copies_test.go`, `.github/workflows/ci.yaml`, `.github/workflows/release.yaml`, `hack/ci-changes.sh:45`, `hack/ci-changes_test.sh:34`, `taskfile.yaml`
- Create: `images/maku-codex/tests/runsc-contract.sh`, `images/maku-codex/tests/record.py`

**Interfaces:**
- Produces: `harness.Codex`; the field `Harness.Unreleased`; `harness.Released()`. `Names`, `ByName`, `Valid` and `OneOf` now cover released harnesses only, so nothing can name Codex yet.

- [ ] **Step 1: Add Codex to the list as unreleased, and teach the tests the difference**

```diff
--- a/internal/harness/copies_test.go
+++ b/internal/harness/copies_test.go
@@ -111,8 +111,10 @@ func listed(field func(harness.Harness) string, keep func(harness.Harness) bool)
 }
 
+func name(h harness.Harness) string    { return h.Name }
 func image(h harness.Harness) string   { return h.Image }
 func key(h harness.Harness) string     { return h.ImageKey }
 func every(harness.Harness) bool       { return true }
-func published(h harness.Harness) bool { return h.OpenSource }
+func released(h harness.Harness) bool  { return !h.Unreleased }
+func published(h harness.Harness) bool { return h.OpenSource && !h.Unreleased }
 
 // matches returns each file's first capture of re, kept when it is a harness image.
@@ -172,5 +174,5 @@ func TestChartImageKeys(t *testing.T) {
 		}
 	}
-	t.Run("charts/maku/values.yaml", func(t *testing.T) { same(t, keys, listed(key, every)) })
+	t.Run("charts/maku/values.yaml", func(t *testing.T) { same(t, keys, listed(key, released)) })
 	for _, path := range []string{"charts/maku/templates/run-controller-config.yaml", "charts/maku/templates/run-pod-policy.yaml"} {
 		t.Run(path, func(t *testing.T) {
@@ -181,5 +183,5 @@ func TestChartImageKeys(t *testing.T) {
 				}
 			}
-			same(t, got, listed(key, every))
+			same(t, got, listed(key, released))
 		})
 	}
@@ -197,5 +199,5 @@ func TestPythonDriverSelection(t *testing.T) {
 		got = append(got, m[1])
 	}
-	same(t, got, harness.Names())
+	same(t, got, listed(name, every))
 }
 
--- a/internal/harness/harness.go
+++ b/internal/harness/harness.go
@@ -16,4 +16,5 @@ const (
 	OpenHands = "openhands"
 	OpenCode  = "opencode"
+	Codex     = "codex"
 )
 
@@ -33,7 +34,10 @@ type Harness struct {
 	// an image Maku publishes.
 	OpenSource bool
+	// Unreleased is a harness being built: its image and driver exist, and no claim, label or config
+	// may name it yet.
+	Unreleased bool
 }
 
-// All returns every harness, the fallback first.
+// All returns every harness, the fallback first, those being built included.
 func All() []Harness {
 	return []Harness{
@@ -42,10 +46,17 @@ func All() []Harness {
 		// (agentgateway#4242, maku#798).
 		{Name: OpenCode, ImageKey: "opencode", Image: "maku-opencode", Never: []string{"vertex"}, OpenSource: true},
+		// Codex speaks the Responses API only, which the gateway serves for the openai preset alone.
+		{Name: Codex, ImageKey: "codex", Image: "maku-codex", Only: []string{"openai"}, OpenSource: true, Unreleased: true},
 	}
 }
 
-// Names returns every harness's name, in All's order.
+// Released returns the harnesses a run may name, in All's order.
+func Released() []Harness {
+	return slices.DeleteFunc(All(), func(h Harness) bool { return h.Unreleased })
+}
+
+// Names returns every released harness's name, in All's order.
 func Names() []string {
-	all := All()
+	all := Released()
 	names := make([]string, len(all))
 	for i, h := range all {
@@ -55,7 +66,7 @@ func Names() []string {
 }
 
-// ByName returns the harness called name.
+// ByName returns the released harness called name.
 func ByName(name string) (Harness, bool) {
-	all := All()
+	all := Released()
 	if i := slices.IndexFunc(all, func(h Harness) bool { return h.Name == name }); i >= 0 {
 		return all[i], true
```

- [ ] **Step 2: Run the tests, and see what they ask for**

Run: `go test -count=1 ./internal/harness/`
Expected: FAIL for `images/*/Dockerfile`, both workflows' test stages, `hack/ci-changes.sh`, `taskfile.yaml` and the Python switch. Not for the CRDs, the charts, the published image lists or the dashboard: those wait for the release in Task 12.

- [ ] **Step 3: Complete the Dockerfile**

```dockerfile
# syntax=docker/dockerfile:1
# Maku Codex runner image (Codex harness design H3). Built from the repository root:
#   docker build -f images/maku-codex/Dockerfile .
# The base is images/maku-opencode's Alpine release, so its Python lock serves both.
FROM docker.io/library/alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS base

# Downloads happen in a stage of their own: nothing of them stays in the image but what is copied out.
FROM base AS fetch
# openai/codex release (Apache-2.0): the app-server alone, a static musl binary. Move the version and
# both sums together, then run the `test` target: tests/test_codex_contract.py is what holds an upgrade.
ARG CODEX_VERSION=0.179.0
ARG CODEX_SHA256_AMD64=c1a06842aa3831c2f30ad5bb7412e343aebad5681c77a3396fdee2ee01d9245d
ARG CODEX_SHA256_ARM64=14985dc943510244af525d94217615dbf343669d87d2f234155c1b692a6adf57
# cli/cli release: move GH_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG GH_VERSION=2.101.0
ARG GH_SHA256_AMD64=9bca2d1c16825f109907a23307628a2f0698fbf99662b73a5cf0b020293072b8
ARG GH_SHA256_ARM64=b57e8063f18862647c9d22727c32e9da1b963f8bf9db648fe123a6975695640f
# jdx/mise musl release: move MISE_VERSION and both sums together with images/maku-harness/Dockerfile.
ARG MISE_VERSION=2026.10.3
ARG MISE_SHA256_AMD64=23c45c76567f8f1e4cfc40efff3f19e3352d3745e6c25e74891102765d1cdc3c
ARG MISE_SHA256_ARM64=0af3379b7a8060b047416576a746078daee3c9d2bf57fa8f6ba07d3cdf5f47aa
ARG TARGETARCH
COPY images/maku-harness/fetch_release.py /tmp/fetch_release.py
RUN set -eux; \
    apk add --no-cache python3 ca-certificates; \
    case "${TARGETARCH}" in \
      amd64) csum="${CODEX_SHA256_AMD64}" gsum="${GH_SHA256_AMD64}" msum="${MISE_SHA256_AMD64}" carch=x86_64 march=x64 ;; \
      arm64) csum="${CODEX_SHA256_ARM64}" gsum="${GH_SHA256_ARM64}" msum="${MISE_SHA256_ARM64}" carch=aarch64 march=arm64 ;; \
      *) exit 1 ;; \
    esac; \
    asset="codex-app-server-${carch}-unknown-linux-musl"; \
    python3 /tmp/fetch_release.py openai/codex "rust-v${CODEX_VERSION}" "${asset}.tar.gz" /tmp/codex.tgz; \
    python3 /tmp/fetch_release.py cli/cli "v${GH_VERSION}" "gh_${GH_VERSION}_linux_${TARGETARCH}.tar.gz" /tmp/gh.tgz; \
    python3 /tmp/fetch_release.py jdx/mise "v${MISE_VERSION}" "mise-v${MISE_VERSION}-linux-${march}-musl.tar.gz" /tmp/mise.tgz; \
    printf '%s  %s\n' "${csum}" /tmp/codex.tgz "${gsum}" /tmp/gh.tgz "${msum}" /tmp/mise.tgz | sha256sum -c -; \
    for f in codex gh mise; do tar -xzf "/tmp/$f.tgz" -C /tmp; done; \
    install -D -m 0755 "/tmp/${asset}" /out/codex-app-server; \
    install -D -m 0755 "/tmp/gh_${GH_VERSION}_linux_${TARGETARCH}/bin/gh" /out/gh-real; \
    install -D -m 0755 /tmp/mise/bin/mise /out/mise

FROM base AS codex
# The harness userland contract (images/maku-harness/tests/userland-contract.sh), as in maku-opencode. Codex
# runs the model's commands in the user's own shell: bash, never BusyBox ash.
RUN set -eux; \
    apk add --no-cache python3 py3-pip git rsync ripgrep ca-certificates tini \
      bash coreutils findutils grep sed diffutils make tar gzip xz curl jq gcompat libstdc++ py3-yaml; \
    addgroup -g 10001 -S agent; \
    adduser -u 10001 -S -G agent -h /home/openhands -s /bin/bash agent; \
    mkdir -p /workspace /opt/agent/bin /etc/agent/git-hooks; \
    chown 10001:10001 /workspace; \
    find / -xdev -type f -perm /6000 -exec chmod ug-s {} +
COPY --from=fetch /out/codex-app-server /usr/local/bin/codex-app-server
COPY --chmod=0755 images/maku-codex/codex_config.py images/maku-codex/codex_rpc.py /opt/agent/

# The H1 proof's harness (charts/agent-factory/tests/intake.sh HARNESS=codex). Never published.
FROM codex AS probe
COPY --chmod=0755 images/maku-codex/probe.py /opt/agent/
USER 10001
ENTRYPOINT ["tini", "--", "python3", "/opt/agent/probe.py"]

FROM codex AS harness
COPY --from=fetch /out/gh-real /usr/local/lib/gh-real
COPY --from=fetch /out/mise /opt/agent/bin/mise

# The venv lives where agent_run.py's shebang names it (images/maku-opencode/Dockerfile says why).
COPY images/maku-opencode/requirements.txt /opt/agent/requirements.txt
RUN python3 -m venv /agent-server/.venv \
 && /agent-server/.venv/bin/pip install --no-cache-dir --require-hashes --only-binary=:all: -r /opt/agent/requirements.txt \
 && ln -s /agent-server/.venv /opt/agent/.venv

# Shared runner modules and git/gh wrappers from images/maku-harness/, both proxies from maku-opencode.
COPY --chmod=0755 \
    images/maku-harness/agent_run.py \
    images/maku-harness/substrate_bootstrap.py \
    images/maku-harness/harness_types.py \
    images/maku-harness/harness_driver.py \
    images/maku-harness/openhands_driver.py \
    images/maku-harness/loop_guard.py \
    images/maku-harness/event_tracing.py \
    images/maku-harness/agent_push.py \
    images/maku-harness/agent_checks.py \
    images/maku-harness/test_contract.py \
    images/maku-harness/git_credential_agent.py \
    images/maku-harness/loop_policy.py \
    images/maku-harness/pr_footer.py \
    images/maku-harness/coordination_integration.py \
    images/maku-harness/browser_tools.py \
    images/maku-harness/skills_boot.py \
    images/maku-opencode/mcp_proxy.py \
    images/maku-opencode/llm_proxy.py \
    images/maku-codex/codex_api.py \
    images/maku-codex/codex_events.py \
    images/maku-codex/codex_roles.py \
    images/maku-codex/codex_driver.py \
    /opt/agent/
COPY --chmod=0755 images/maku-harness/gh /usr/local/bin/gh
COPY --chmod=0755 images/maku-harness/git /usr/local/bin/git
COPY --chmod=0755 images/maku-harness/commit-msg /etc/agent/git-hooks/commit-msg
COPY --chmod=0755 images/maku-harness/pre-commit /etc/agent/git-hooks/pre-commit
COPY images/maku-harness/gitconfig /etc/gitconfig
RUN ln -s /opt/agent/agent_run.py /usr/local/bin/agent-run \
 && ln -s /opt/agent/agent_push.py /usr/local/bin/agent-push \
 && ln -s /opt/agent/agent_checks.py /usr/local/bin/agent-checks \
 && ln -s /opt/agent/test_contract.py /usr/local/bin/test-contract \
 && ln -s /opt/agent/git_credential_agent.py /usr/local/bin/git-credential-agent

ENV AGENT_HARNESS=codex
ENV GIT_TERMINAL_PROMPT=0
USER 10001
ENTRYPOINT ["tini", "--", "/bin/sh", "-c", "if [ \"${SUBSTRATE_MODE:-}\" = \"1\" ]; then exec /agent-server/.venv/bin/python /opt/agent/substrate_bootstrap.py \"$@\"; else exec /usr/local/bin/agent-run \"$@\"; fi", "--"]

FROM harness AS test
COPY --chown=10001:10001 images/maku-codex/tests /opt/agent/tests
# The harness userland contract, shared with the other images' test stages.
COPY --chown=10001:10001 images/maku-harness/tests/userland-contract.sh /opt/agent/tests/
RUN sh /opt/agent/tests/userland-contract.sh
RUN rg --version \
 && /usr/local/lib/gh-real --version \
 && /opt/agent/bin/mise --version \
 && [ "$(command -v git)" = /usr/local/bin/git ] && [ -x /usr/bin/git ] \
 && cd /opt/agent && /opt/agent/.venv/bin/python -m unittest discover -s tests -v

FROM harness
```

- [ ] **Step 4: Select the driver, and add the image to CI**

```diff
--- a/.github/workflows/ci.yaml
+++ b/.github/workflows/ci.yaml
@@ -212,4 +212,11 @@ jobs:
           target: test
           push: false
+      - if: steps.c.outputs.harness == 'true'
+        uses: docker/build-push-action@10e90e3645eae34f1e60eeb005ba3a3d33f178e8 # v6.19.2
+        with:
+          context: .
+          file: images/maku-codex/Dockerfile
+          target: test
+          push: false
 
   # v3 feature 3, offline proof 4: the harness image under gVisor, behind a proxy allowing exactly a
@@ -220,5 +227,5 @@ jobs:
   # Also runs ai-native-ref's checks in the OpenCode image, and verifies its readiness, recovery, and full offline parity matrix
   # under gVisor (runsc) with SKIP_GO=1 (check-test already runs the Go suites).
-  # On a pull request, only when it touches images/maku-harness/ or images/maku-opencode/; main's pushes always run it.
+  # On a pull request, only when it touches images/maku-harness/, maku-opencode/ or maku-codex/; main's pushes always run it.
   harness-checks:
     needs: changes
@@ -270,4 +277,18 @@ jobs:
           SKIP_GO: "1"
         run: images/maku-opencode/tests/runsc-contract.sh
+      - uses: docker/build-push-action@10e90e3645eae34f1e60eeb005ba3a3d33f178e8 # v6.19.2
+        with:
+          context: .
+          file: images/maku-codex/Dockerfile
+          target: harness
+          load: true
+          push: false
+          tags: maku-codex:runsc-contract
+      - run: images/maku-harness/tests/checks/run.sh maku-codex:runsc-contract Smana/ai-native-ref golang,pypi "$RUNNER_TEMP/token"
+      - name: Codex gVisor (runsc) contract
+        env:
+          MAKU_CODEX_IMAGE: maku-codex:runsc-contract
+          SKIP_BUILD: "1"
+        run: images/maku-codex/tests/runsc-contract.sh
 
   # v5 Q16 (screenshots): the maku-browser sidecar image's contract (images/maku-browser/tests/
--- a/.github/workflows/release.yaml
+++ b/.github/workflows/release.yaml
@@ -68,4 +68,10 @@ jobs:
           target: test
           push: false
+      - uses: docker/build-push-action@10e90e3645eae34f1e60eeb005ba3a3d33f178e8 # v6.19.2
+        with:
+          context: .
+          file: images/maku-codex/Dockerfile
+          target: test
+          push: false
 
   # The MCP conformance suite, before anything is pushed (task mcp:conformance).
--- a/hack/ci-changes.sh
+++ b/hack/ci-changes.sh
@@ -43,5 +43,5 @@ while IFS= read -r f; do
   [[ -n $f ]] || continue
   case "$f" in
-    images/maku-harness/* | images/maku-opencode/* | .github/workflows/ci.yaml | hack/ci-changes.sh) harness=true ;;
+    images/maku-harness/* | images/maku-opencode/* | images/maku-codex/* | .github/workflows/ci.yaml | hack/ci-changes.sh) harness=true ;;
   esac
   case "$f" in
--- a/hack/ci-changes_test.sh
+++ b/hack/ci-changes_test.sh
@@ -33,4 +33,5 @@ want internal/x.go -- deployable=true harness=false
 want images/maku-harness/x.py -- deployable=true harness=true
 want images/maku-opencode/x.py -- deployable=true harness=true
+want images/maku-codex/x.py -- deployable=true harness=true
 # The maku-browser image and the gate it carries (ci.yaml's browser-contract).
 want images/maku-browser/Dockerfile -- deployable=true browser=true harness=false
--- a/images/maku-harness/agent_run.py
+++ b/images/maku-harness/agent_run.py
@@ -479,4 +479,10 @@ def driver_for(env: dict, *, trace_env: dict | None = None) -> HarnessDriver:
             raise ValueError('AGENT_HARNESS "opencode" is not available in this image') from exc
         return opencode_driver.OpenCodeDriver(env, trace_env=trace_env, runner=sys.modules[__name__])
+    if kind == "codex":
+        try:
+            import codex_driver
+        except ImportError as exc:
+            raise ValueError('AGENT_HARNESS "codex" is not available in this image') from exc
+        return codex_driver.CodexDriver(env, trace_env=trace_env, runner=sys.modules[__name__])
     raise ValueError('unsupported AGENT_HARNESS "%s"' % kind)
 
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -367,4 +367,9 @@ tasks:
       - docker build --target test -f images/maku-opencode/Dockerfile .
 
+  harness:codex:test:
+    desc: The Codex harness image's test stage against the pinned Codex binary (needs docker; kept out of check)
+    cmds:
+      - docker build --target test -f images/maku-codex/Dockerfile .
+
   harness:checks:
     desc: "v3 feature 3, offline proof 4: the harness under runsc runs both repositories' checks behind an allowlist proxy (docker with runsc; TOKEN_FILE=<a GitHub token file>)"
```

- [ ] **Step 5: Write the gVisor run and the recorder**

```bash
#!/usr/bin/env bash
# The Codex contract suite, the role x provider matrix in it, as a run's container runs it: read-only,
# uid 10001, no capability, no network, under gVisor. Set DOCKER_RUNTIME='' on a host without runsc.
# Set SKIP_BUILD=1 when MAKU_CODEX_IMAGE is already built and loaded.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
image="${MAKU_CODEX_IMAGE:-maku-codex:runsc-contract}"
runtime="${DOCKER_RUNTIME-runsc}"

[[ ${SKIP_BUILD:-} == 1 ]] || docker build --load --target harness -t "$image" -f "$root/images/maku-codex/Dockerfile" "$root"
echo "==> $image: $(($(docker image inspect "$image" --format '{{.Size}}') / 1024 / 1024)) MiB"

# shellcheck disable=SC2054 # the commas are tmpfs options
args=(--rm --network=none --read-only --user 10001:10001 --cap-drop=ALL --security-opt=no-new-privileges
  --tmpfs /tmp:rw,nosuid,nodev,size=256m -v "$root/images/maku-codex/tests:/opt/agent/tests:ro" -w /opt/agent
  --entrypoint /opt/agent/.venv/bin/python)
if [[ -n $runtime ]]; then
  docker info --format '{{.Runtimes}}' | grep -w "$runtime" >/dev/null ||
    { echo "error: docker has no runtime '$runtime' (set DOCKER_RUNTIME='' for the default one)" >&2; exit 1; }
  args+=("--runtime=$runtime")
fi

log="$(mktemp)"
trap 'rm -f "$log"' EXIT
docker run "${args[@]}" "$image" -m unittest discover -s tests -v 2>&1 | tee "$log"
grep '^test_matrix .*ok$' "$log" >/dev/null || { echo 'error: the role x provider matrix did not run' >&2; exit 1; }
! grep -i 'skipped' "$log" || { echo 'error: a case was skipped' >&2; exit 1; }
```

```python
"""Record one session's events as the bridge reads them: record.py OUT. The Go bridge's contract test maps the file."""
import json
import sys

import stubs
import test_codex_contract


class Record(test_codex_contract.Session):
    def runTest(self):  # noqa: N802
        self.begin([
            [stubs.command("c1", "echo hi > made")], [stubs.command("c2", "git push --force")],
            [stubs.patch("c3", stubs.add_file("a.txt"))], [stubs.function("c4", "echo", {"text": "hi"}, namespace="mcp__platform")],
        ], mcp=True)
        for accept in (True, False, True, True):
            self.until("waiting_for_confirmation")
            self.answer(accept, "not on this branch")
        self.until("finished")
        text = json.dumps(self.http("GET", "/events/search?limit=100&sort_order=TIMESTAMP"), indent=1, ensure_ascii=False)
        with open(sys.argv[1], "w", encoding="utf-8") as f:
            f.write(text.replace(self.dir, "/workspace") + "\n")


if __name__ == "__main__":
    test_codex_contract.unittest.TextTestRunner().run(Record())
```

Run: `chmod +x images/maku-codex/tests/runsc-contract.sh && shellcheck images/maku-codex/tests/runsc-contract.sh`

- [ ] **Step 6: Run everything**

```bash
go test -race -count=1 ./internal/harness/ ./internal/runctl/ ./internal/bridge/
bash hack/ci-changes_test.sh
task harness:codex:test
docker build --target test images/maku-harness
images/maku-codex/tests/runsc-contract.sh        # DOCKER_RUNTIME='' without gVisor
```

Expected: all pass. The two harness images still build: `agent_run.py` is shared.

- [ ] **Step 7: Commit, `task check`, open PR (d)**

```bash
git add images internal/harness .github hack taskfile.yaml
git commit -m "feat(harness): build the Codex image, not yet released"
```

Expected in CI: `harness-test` and `harness-checks` green, the gVisor contract among their steps.

---

# PR (e): the bridge

## Task 11: read a Codex session

**Files:**
- Modify: `internal/bridge/harness.go:128-140`, `internal/bridge/manager.go:375-380`
- Create: `internal/bridge/testdata/codex-session.json` (generated), `internal/bridge/codex_test.go`

**Interfaces:**
- Consumes: `harness.Codex`, Task 10's image and `record.py`.
- Produces: `bridge.HarnessCodex`; `NewHarnessForKind("codex", …)` returns the `*Harness` that reads agent-server.

- [ ] **Step 1: Record a session of the pinned binary**

```bash
docker build --target test -f images/maku-codex/Dockerfile -t maku-codex:test .
mkdir -p internal/bridge/testdata
id=$(docker create -e PYTHONPATH=/opt/agent:/opt/agent/tests --entrypoint /opt/agent/.venv/bin/python maku-codex:test /opt/agent/tests/record.py /tmp/session.json)
docker start -a "$id" && docker cp "$id:/tmp/session.json" internal/bridge/testdata/codex-session.json && docker rm "$id"
jq '[.items[] | .kind] | length' internal/bridge/testdata/codex-session.json
```

Expected: `10`: the task, four calls with their four results, and the last message.

- [ ] **Step 2: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/envelope"
)

// testdata/codex-session.json is one session of the pinned Codex binary behind codex_driver.py
// (images/maku-codex/tests/record.py writes it): an accepted command, a rejected one, a patch and an
// MCP call. The OpenHands adapter reads it, and the room sees every call with its class and its end.
func TestTheRoomReadsACodexSession(t *testing.T) {
	page, err := os.ReadFile("testdata/codex-session.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/conversations/c/events/search" {
			t.Errorf("the adapter asked for %s", r.URL.Path)
		}
		_, _ = w.Write(page)
	}))
	defer srv.Close()
	api, err := NewHarnessForKind(HarnessCodex, srv.URL, "c")
	if err != nil {
		t.Fatal(err)
	}
	h, ok := api.(*Harness)
	if !ok {
		t.Fatalf("codex is read by %T", api)
	}
	h.hc = srv.Client()
	events, _, err := h.Next(t.Context(), Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events {
		for _, m := range Map(e, runID) {
			switch m.Type {
			case envelope.ToolCall:
				var p envelope.ToolCallPayload
				if err := json.Unmarshal(m.Payload, &p); err != nil {
					t.Fatal(err)
				}
				got = append(got, p.CallID+" "+p.Tool+" "+string(Classifier{}.Classify(p.Tool, p.Args, p.Risk)))
			case envelope.ToolResult:
				var p envelope.ToolResultPayload
				if err := json.Unmarshal(m.Payload, &p); err != nil {
					t.Fatal(err)
				}
				got = append(got, p.CallID+" "+p.Status)
			default:
				got = append(got, string(m.Type))
			}
		}
	}
	want := []string{
		"message",
		"c1 shell " + string(Plain), "c1 ok",
		"c2 shell " + string(ForgeOther), "c2 rejected", // a force push
		"c3 patch " + string(Plain), "c3 ok",
		"c4 platform_echo " + string(MCPWrite), "c4 ok",
		"message",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the room reads\n%q, want\n%q", got, want)
	}
}
```

- [ ] **Step 3: Run it, and see it fail**

Run: `go test -race -count=1 ./internal/bridge/ -run Codex`
Expected: FAIL, `undefined: HarnessCodex`.

- [ ] **Step 4: Register the name**

```diff
--- a/internal/bridge/harness.go
+++ b/internal/bridge/harness.go
@@ -103,4 +103,5 @@ const (
 	HarnessOpenHands = harness.OpenHands
 	HarnessOpenCode  = harness.OpenCode
+	HarnessCodex     = harness.Codex
 )
 
@@ -125,9 +126,9 @@ type HarnessAPI interface {
 var _ HarnessAPI = (*Harness)(nil)
 
-// NewHarnessForKind constructs the loopback adapter for kind ("" or
-// "openhands", or "opencode"). Unknown harness names fail closed.
+// NewHarnessForKind constructs the loopback adapter for kind, "" being OpenHands. Unknown harness
+// names fail closed.
 func NewHarnessForKind(kind, base, conversationID string) (HarnessAPI, error) {
 	switch kind {
-	case "", HarnessOpenHands:
+	case "", HarnessOpenHands, HarnessCodex: // codex_driver.py serves agent-server's routes
 		return NewHarness(base, conversationID), nil
 	case HarnessOpenCode:
--- a/internal/bridge/manager.go
+++ b/internal/bridge/manager.go
@@ -375,5 +375,5 @@ func (m *Manager) watchStatus(ctx context.Context, w *runWorker, actor LiveActor
 func defaultActorHarness(actor LiveActor, hc *http.Client, statusFn func(context.Context) (string, string, bool, error)) (HarnessAPI, error) {
 	switch actor.Harness {
-	case "", HarnessOpenHands:
+	case "", HarnessOpenHands, HarnessCodex:
 		h := NewHarness(defaultActorHarnessURL, actor.ConversationID)
 		h.hc = hc
```

- [ ] **Step 5: Run it, and see it pass**

Run: `go test -race -count=1 ./internal/bridge/`
Expected: `ok`. The force push is read as `forge.other` and shown as rejected; the MCP call as a write.

- [ ] **Step 6: Commit, `task check`, open PR (e)**

```bash
git add internal/bridge
git commit -m "feat(bridge): read a Codex session"
```

---

# PR (f): selection

## Task 12: release the name

Removing one field makes the comparison tests list everything that is left. This task answers them.

**Files:**
- Modify: `internal/harness/harness.go`, `internal/harness/harness_test.go`, `internal/runctl/config.go`, `internal/runctl/config_test.go`, `charts/maku/values.yaml`, `charts/maku/templates/run-controller-config.yaml`, `charts/maku/templates/run-pod-policy.yaml`
- Modify, mechanical: `api/v1alpha1/agentrun_types.go:90`, `api/factory/v1alpha1/task_types.go:553,555,1269,1270,1596,1597`, `internal/factory/config/config.go:752`, `internal/factory/config/evaluation.go:28`, `internal/factory/api/tasks.go:66`, `internal/factory/fmetrics/fmetrics.go:1287`, `internal/factory/runs/runs.go:167`, `.github/workflows/ci.yaml:392,444`, `.github/workflows/release.yaml:111,129`, `charts/agent-factory/files/dashboards/agent-factory.json:1049`
- Generated: `config/crd/`, `charts/agent-factory-crds/files/`
- Test: `charts/maku/tests/render.sh`, `charts/maku/tests/admission/runpod_test.go`

**Interfaces:**
- Produces: `Harness.Title`, `Harness.Limit` (for the issue's sentence), `Harness.Ephemeral`; `runctl.Images.Codex` (`images.codex`); chart value `runController.images.codex`.

- [ ] **Step 1: Release Codex in the list**

```diff
--- a/internal/harness/harness.go
+++ b/internal/harness/harness.go
@@ -22,4 +22,6 @@ const (
 type Harness struct {
 	Name string
+	// Title is the name a person reads.
+	Title string
 	// ImageKey is its image's key under the maku chart's runController.images, and the
 	// run-controller config's images.
@@ -31,7 +33,12 @@ type Harness struct {
 	// Never are the presets it cannot call, whatever Only says.
 	Never []string
+	// Limit is why Only or Never is set, for the task's comment.
+	Limit string
 	// OpenSource is whether its licence is an open source one. Only an open source harness may have
 	// an image Maku publishes.
 	OpenSource bool
+	// Ephemeral is a harness whose conversation lives in its process: a run on it is never suspended,
+	// since its new pod would start the task again.
+	Ephemeral bool
 	// Unreleased is a harness being built: its image and driver exist, and no claim, label or config
 	// may name it yet.
@@ -42,10 +49,12 @@ type Harness struct {
 func All() []Harness {
 	return []Harness{
-		{Name: OpenHands, ImageKey: "harness", Image: "maku-harness", OpenSource: true},
+		{Name: OpenHands, Title: "OpenHands", ImageKey: "harness", Image: "maku-harness", OpenSource: true},
 		// Vertex refuses OpenCode's tool schemas through the gateway: a 400 on exclusiveMinimum
 		// (agentgateway#4242, maku#798).
-		{Name: OpenCode, ImageKey: "opencode", Image: "maku-opencode", Never: []string{"vertex"}, OpenSource: true},
+		{Name: OpenCode, Title: "OpenCode", ImageKey: "opencode", Image: "maku-opencode", OpenSource: true,
+			Never: []string{"vertex"}, Limit: "#798"},
 		// Codex speaks the Responses API only, which the gateway serves for the openai preset alone.
-		{Name: Codex, ImageKey: "codex", Image: "maku-codex", Only: []string{"openai"}, OpenSource: true, Unreleased: true},
+		{Name: Codex, Title: "Codex", ImageKey: "codex", Image: "maku-codex", OpenSource: true, Ephemeral: true,
+			Only: []string{"openai"}, Limit: "it needs an alias the gateway serves from the openai preset"},
 	}
 }
--- a/internal/harness/harness_test.go
+++ b/internal/harness/harness_test.go
@@ -10,5 +10,5 @@ import (
 
 func TestValid(t *testing.T) {
-	for name, want := range map[string]bool{"openhands": true, "opencode": true, "": false, "OpenHands": false, "codex": false} {
+	for name, want := range map[string]bool{"openhands": true, "opencode": true, "codex": true, "": false, "OpenHands": false} {
 		if got := harness.Valid(name); got != want {
 			t.Errorf("Valid(%q) = %v", name, got)
@@ -18,5 +18,5 @@ func TestValid(t *testing.T) {
 
 func TestOneOf(t *testing.T) {
-	if got := harness.OneOf(); got != "openhands or opencode" {
+	if got := harness.OneOf(); got != "openhands, opencode or codex" {
 		t.Errorf("OneOf() = %q", got)
 	}
```

- [ ] **Step 2: Run the tests, and see the list of copies**

Run: `go test -count=1 ./internal/harness/ ./internal/runctl/`
Expected: FAIL for six CRD files, the four published image lists, the three `charts/maku` files, the dashboard, and `TestImagesForEveryHarness/codex`.

- [ ] **Step 3: The run-controller's image and its suspend refusal**

```diff
--- a/internal/runctl/config.go
+++ b/internal/runctl/config.go
@@ -419,4 +419,6 @@ type Images struct {
 	// Opencode is the opt-in OpenCode runner image, required when a run sets spec.harness: opencode.
 	Opencode string `json:"opencode,omitempty"`
+	// Codex is the opt-in Codex runner image, required when a run sets spec.harness: codex.
+	Codex string `json:"codex,omitempty"`
 	// Probe runs the preflight's netprobe pod: the run-controller's own image, required in
 	// kubernetes mode.
@@ -436,4 +438,6 @@ func (i Images) For(name string) string {
 	case harness.OpenCode:
 		return i.Opencode
+	case harness.Codex:
+		return i.Codex
 	}
 	return ""
@@ -835,4 +839,10 @@ func (c Config) agentHarness(r *v1alpha1.AgentRun) string {
 }
 
+// ephemeral reports whether r's harness keeps its conversation in its process only.
+func (c Config) ephemeral(r *v1alpha1.AgentRun) bool {
+	h, _ := harness.ByName(c.harnessOf(r))
+	return h.Ephemeral
+}
+
 // Invalid says why the controller refuses r, or "" when it accepts it (3a R6, R7).
 func (c Config) Invalid(r *v1alpha1.AgentRun) string {
@@ -844,4 +854,6 @@ func (c Config) Invalid(r *v1alpha1.AgentRun) string {
 	case r.Spec.Suspendable && c.EffectiveRuntimeMode() != RuntimeModeSubstrate:
 		return "spec.suspendable runs need cloud-native-ref's runtime"
+	case r.Spec.Suspendable && c.ephemeral(r):
+		return fmt.Sprintf("spec.suspendable: a run on %s cannot be suspended, its conversation ends with its pod", c.harnessOf(r))
 	case r.Spec.MeteredBy == "gateway" && !c.Gateway():
 		return "spec.meteredBy gateway needs model.mode gateway: in model.mode secret the run makes no ar_agent series, so the factory's meter would price it at $0"
--- a/internal/runctl/config_test.go
+++ b/internal/runctl/config_test.go
@@ -367,2 +367,16 @@ func TestImagesForEveryHarness(t *testing.T) {
 	}
 }
+
+// A run whose conversation lives in its process is refused as suspendable: its new pod would start over.
+func TestAnEphemeralHarnessIsNeverSuspendable(t *testing.T) {
+	c := testConfig(t)
+	c.RuntimeMode = RuntimeModeSubstrate
+	c.Images.Opencode, c.Images.Codex = "oc", "cx"
+	for _, name := range harness.Names() {
+		h, _ := harness.ByName(name)
+		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Suspendable, r.Spec.Harness = true, name })
+		if got := strings.Contains(c.Invalid(r), "cannot be suspended"); got != h.Ephemeral {
+			t.Errorf("%s: refused as suspendable = %v, want %v (%s)", name, got, h.Ephemeral, c.Invalid(r))
+		}
+	}
+}
```

- [ ] **Step 4: The chart's key**

```diff
--- a/charts/maku/templates/run-controller-config.yaml
+++ b/charts/maku/templates/run-controller-config.yaml
@@ -129,4 +129,7 @@ data:
       opencode: {{ include "ap.image" (dict "root" . "image" $c.images.opencode) | quote }}
       {{- end }}
+      {{- if and $c.images.codex $c.images.codex.tag }}
+      codex: {{ include "ap.image" (dict "root" . "image" $c.images.codex) | quote }}
+      {{- end }}
       {{- if and $c.images.browser $c.images.browser.tag }}
       browser: {{ include "ap.image" (dict "root" . "image" $c.images.browser) | quote }}
--- a/charts/maku/templates/run-pod-policy.yaml
+++ b/charts/maku/templates/run-pod-policy.yaml
@@ -16,4 +16,5 @@
 {{- $images := list $c.images.harness.repository $c.images.bridge.repository $c.image.repository -}}
 {{- if and $c.images.opencode $c.images.opencode.tag }}{{ $images = append $images $c.images.opencode.repository }}{{ end -}}
+{{- if and $c.images.codex $c.images.codex.tag }}{{ $images = append $images $c.images.codex.repository }}{{ end -}}
 {{- if and $c.images.browser $c.images.browser.tag }}{{ $images = append $images $c.images.browser.repository }}{{ end -}}
 {{- range $svc := list "postgres" "redis" }}{{ $img := index $c.images $svc }}{{ if and $img $img.tag }}{{ $images = append $images $img.repository }}{{ end }}{{ end -}}
--- a/charts/maku/values.yaml
+++ b/charts/maku/values.yaml
@@ -393,4 +393,7 @@ runController:
     # Optional opt-in OpenCode runner image (same "<version>@sha256:<digest>" rule when tag is set).
     opencode: {repository: ghcr.io/smana/maku-opencode, tag: ""}
+    # Optional opt-in Codex runner image (same rule). A run uses it only when its label, its cohort or
+    # the default names codex, on an alias maku-gateway serves from the openai preset.
+    codex: {repository: ghcr.io/smana/maku-codex, tag: ""}
     # Optional browser sidecar image (v5 Q16, docs/browser-verification.md): set it to let a
     # Repository with spec.screenshots run its implementer and tester with a loopback-only browser.
```

- [ ] **Step 5: The mechanical copies**

```bash
sed -i 's/Enum=openhands;opencode$/Enum=openhands;opencode;codex/' api/v1alpha1/agentrun_types.go api/factory/v1alpha1/task_types.go internal/factory/config/config.go internal/factory/config/evaluation.go
sed -i 's/(openhands or opencode)/(openhands, opencode or codex)/; s/bounded to openhands or opencode (/bounded to openhands, opencode or codex (/' api/factory/v1alpha1/task_types.go internal/factory/api/tasks.go internal/factory/fmetrics/fmetrics.go internal/factory/runs/runs.go
sed -i 's/harness label (openhands or opencode)/harness label (openhands, opencode or codex)/' charts/agent-factory/files/dashboards/agent-factory.json
sed -i 's/maku-browser, maku-factory/maku-browser, maku-codex, maku-factory/; s/maku-browser maku-factory/maku-browser maku-codex maku-factory/' .github/workflows/ci.yaml .github/workflows/release.yaml
task crd:gen
```

- [ ] **Step 6: The check that none was missed**

Run: `go test -race -count=1 ./internal/harness/ ./internal/runctl/ ./api/... && git grep -n 'openhands or opencode' -- '*.go' '*.yaml' '*.json'`
Expected: `ok` for each package. The grep prints one line, `OneOf`'s doc comment in `internal/harness/harness.go`: write `"openhands, opencode or codex"` there too.

- [ ] **Step 7: Extend the chart tests to both opt-in images**

```diff
--- a/charts/maku/tests/admission/runpod_test.go
+++ b/charts/maku/tests/admission/runpod_test.go
@@ -487,41 +487,41 @@ func TestRunPodPolicyGatewayTokens(t *testing.T) {
 }
 
-func TestRunPodPolicyOpenCode(t *testing.T) {
-	ctx := t.Context()
-	opencodeImage := "ghcr.io/smana/maku-opencode:" + digest
-	ocPod := func() *corev1.Pod {
-		c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", ModelSecret: "agent-model", GitSecret: "agent-git",
-			RuntimeClassName: "gvisor",
-			Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
-				Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
-			Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest, Opencode: opencodeImage}}
-		r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
-			Spec: v1alpha1.AgentRunSpec{Role: "implementer", Repository: "o/r", BaseRef: "main", Principal: "human:a",
-				DataClass: "public", RoomRef: "roomroom", Harness: "opencode", Task: v1alpha1.AgentRunTask{Text: "fix it"},
-				Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
-		m := runctl.Model{BaseURL: "https://api.anthropic.com/v1", Name: "claude", Host: "api.anthropic.com", Port: 443}
-		return runctl.Pod(r, c, m, "abcdefgh")
-	}
-
-	// Without runController.images.opencode.tag, maku-opencode is not in the allow-list.
-	peDefault := startPodEnv(t)
-	if err := peDefault.ctl.Create(ctx, ocPod(), client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "images come from") {
-		t.Fatalf("default policy must refuse maku-opencode, got %v", err)
-	}
-
-	// With runController.images.opencode.tag set, maku-opencode by digest is admitted; bare tag and other repos are refused.
-	pe := startPodEnv(t, "runController.images.opencode.tag="+digest)
-	if err := pe.ctl.Create(ctx, ocPod(), client.DryRunAll); err != nil {
-		t.Fatalf("opencode pod by digest is refused: %v", err)
-	}
-	bare := ocPod()
-	bare.Spec.Containers[0].Image = "ghcr.io/smana/maku-opencode:v0.0.0"
-	if err := pe.ctl.Create(ctx, bare, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "pinned by digest") {
-		t.Fatalf("opencode bare tag must be refused, got %v", err)
-	}
-	other := ocPod()
-	other.Spec.Containers[0].Image = "ghcr.io/smana/maku-opencode-evil:" + digest
-	if err := pe.ctl.Create(ctx, other, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "images come from") {
-		t.Fatalf("look-alike opencode repo must be refused, got %v", err)
+// TestRunPodPolicyHarnessImages: a harness beside OpenHands is admitted only once its image is
+// configured, by digest, from its own repository.
+func TestRunPodPolicyHarnessImages(t *testing.T) {
+	for name, set := range map[string]func(*runctl.Images, string){
+		"opencode": func(i *runctl.Images, image string) { i.Opencode = image },
+		"codex":    func(i *runctl.Images, image string) { i.Codex = image },
+	} {
+		t.Run(name, func(t *testing.T) {
+			ctx, repository := t.Context(), "ghcr.io/smana/maku-"+name
+			pod := func(image string) *corev1.Pod {
+				c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", ModelSecret: "agent-model", GitSecret: "agent-git",
+					RuntimeClassName: "gvisor",
+					Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
+						Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
+					Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest}}
+				set(&c.Images, image)
+				r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
+					Spec: v1alpha1.AgentRunSpec{Role: "implementer", Repository: "o/r", BaseRef: "main", Principal: "human:a",
+						DataClass: "public", RoomRef: "roomroom", Harness: name, Task: v1alpha1.AgentRunTask{Text: "fix it"},
+						Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
+				m := runctl.Model{BaseURL: "https://api.anthropic.com/v1", Name: "claude", Host: "api.anthropic.com", Port: 443}
+				return runctl.Pod(r, c, m, "abcdefgh")
+			}
+			refused := func(pe podEnv, image, why string) {
+				t.Helper()
+				if err := pe.ctl.Create(ctx, pod(image), client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), why) {
+					t.Fatalf("%s must be refused (%s), got %v", image, why, err)
+				}
+			}
+			refused(startPodEnv(t), repository+":"+digest, "images come from")
+			pe := startPodEnv(t, "runController.images."+name+".tag="+digest)
+			if err := pe.ctl.Create(ctx, pod(repository+":"+digest), client.DryRunAll); err != nil {
+				t.Fatalf("the %s pod by digest is refused: %v", name, err)
+			}
+			refused(pe, repository+":v0.0.0", "pinned by digest")
+			refused(pe, repository+"-evil:"+digest, "images come from")
+		})
 	}
 }
--- a/charts/maku/tests/render.sh
+++ b/charts/maku/tests/render.sh
@@ -1014,11 +1014,14 @@ ykind ConfigMap 'select(.metadata.name=="room-broker-config") | (.data."config.y
 yq 'select(.metadata.name=="room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/pilot-db.yaml"
 go run ./tests/loadconfig broker "$tmp/pilot-db.yaml" || fail=1
-# OpenCode runner image is opt-in: absent by default, rendered by digest and admitted when tag is set.
-out="$q"
-ynone 'select(.kind=="ConfigMap" and .metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images | select(has("opencode"))' 'default: images.opencode is absent'
-out="$(helm template ap . -n maku -f values-quickstart.yaml "${imgs[@]}" --set runController.images.opencode.tag=$digest)"
-ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images.opencode == "ghcr.io/smana/maku-opencode:'"$digest"'"' 'opencode image reaches run-controller config'
-ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-maku-run-pods") | (.spec.variables[] | select(.name == "images") | .expression) == "['"'"'ghcr.io/smana/maku-harness'"'"', '"'"'ghcr.io/smana/maku-bridge'"'"', '"'"'ghcr.io/smana/maku-run-controller'"'"', '"'"'ghcr.io/smana/maku-opencode'"'"']"' 'opencode repository joins run-pod policy allow-list when configured'
-bad 'image.tag is <version>@sha256:<digest>, never a bare tag' --set runController.images.opencode.tag=v1
+# The other harnesses' runner images are opt-in: absent by default, rendered by digest and admitted
+# when their tag is set, refused by bare tag.
+for h in opencode codex; do
+  out="$q"
+  ynone 'select(.kind=="ConfigMap" and .metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images | select(has("'$h'"))' "default: images.$h is absent"
+  out="$(helm template ap . -n maku -f values-quickstart.yaml "${imgs[@]}" --set runController.images.$h.tag=$digest)"
+  ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images.'$h' == "ghcr.io/smana/maku-'$h':'"$digest"'"' "$h image reaches run-controller config"
+  ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-maku-run-pods") | (.spec.variables[] | select(.name == "images") | .expression) == "['"'"'ghcr.io/smana/maku-harness'"'"', '"'"'ghcr.io/smana/maku-bridge'"'"', '"'"'ghcr.io/smana/maku-run-controller'"'"', '"'"'ghcr.io/smana/maku-'"$h'"']"' "$h repository joins run-pod policy allow-list when configured"
+  bad 'image.tag is <version>@sha256:<digest>, never a bare tag' --set runController.images.$h.tag=v1
+done
 # The browser sidecar image is opt-in (v5 Q16): absent by default; with its tag, it reaches the
 # controller's config with its resources, joins the run-pod policy's images, and the vision aliases
```

- [ ] **Step 8: Run them**

Run: `bash charts/maku/tests/render.sh && go test -race -count=1 ./charts/maku/tests/admission/` (the second needs `task test`'s envtest assets)
Expected: pass.

- [ ] **Step 9: Commit**

```bash
git add internal api config charts .github
git commit -m "feat(harness): release the codex harness, opt-in"
```

## Task 13: the factory's rules

**Files:**
- Modify: `internal/factory/config/config.go`, `internal/factory/triage/pin.go:108`, `internal/factory/triage/workflow.go:68`, `internal/factory/reconciler/implement.go:503`, `internal/factory/reconciler/held.go:138`, `internal/factory/reconciler/watch.go:417,584`, `internal/factory/reconciler/outcome.go:189`, `internal/factory/narrate/narrate.go:1504-1513`, `internal/factory/api/server.go:517,648`
- Test: `internal/factory/config/harness_test.go`, `internal/factory/reconciler/harness_model_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/factory/api/harness_test.go`, `internal/factory/api/server_test.go`

**Interfaces:**
- Produces: `Runs.Harnesses []string` (`runs.harnesses`), `Runs.AliasPresets map[string]map[string]string` (`runs.aliasPresets`); `(*Config).ServesHarness(name) bool`, `(*Config).HarnessCannot(name, dataClass, model) bool`, `(*Config).HarnessInstead(dataClass, model) string`; `narrate.HarnessForModel(chosen, instead, model string) Event`. `config.OpenCodeCannot` is removed. New API codes `harness_not_configured` and `harness_cannot_use_model`.

| Case | Result |
|---|---|
| Label or field `codex`, alias of the `openai` preset | Codex |
| `codex` on another alias, or on one whose preset is not known | The default harness; OpenHands if the default cannot call it either. The issue says why, once |
| `runs.harnesses` unset | OpenHands and OpenCode, as today. A `codex` label is refused and the issue says so |
| `defaults` or `evaluation` names a harness outside `runs.harnesses` | The factory refuses to start and names the key to set |

- [ ] **Step 1: Write the failing tests**

```diff
--- a/internal/factory/api/harness_test.go
+++ b/internal/factory/api/harness_test.go
@@ -3,5 +3,9 @@
 package api
 
-import "testing"
+import (
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/config"
+)
 
 func TestRunRequestHarnessValidation(t *testing.T) {
@@ -22,2 +26,21 @@ func TestRunRequestHarnessValidation(t *testing.T) {
 	}
 }
+
+func TestRunRequestHarnessNeedsItsImageAndItsProvider(t *testing.T) {
+	cfg := &config.Config{Runs: config.Runs{Harnesses: []string{"openhands", "codex"},
+		AliasPresets: map[string]map[string]string{"public": {"tier-standard": "openai"}}}}
+	for name, c := range map[string]struct{ harness, model, want string }{
+		"codex on an openai alias":       {"codex", "tier-standard", ""},
+		"codex on another":               {"codex", "tier-light", "harness_cannot_use_model"},
+		"a harness without its image":    {"opencode", "tier-standard", "harness_not_configured"},
+		"openhands calls every provider": {"openhands", "tier-light", ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			in := RunRequest{Role: "implementer", DataClass: "public", Harness: c.harness, Model: c.model}
+			in.Task.Text = "fix it"
+			if got := validateWith(in, cfg); got != c.want {
+				t.Fatalf("validate = %q, want %q", got, c.want)
+			}
+		})
+	}
+}
--- a/internal/factory/api/server_test.go
+++ b/internal/factory/api/server_test.go
@@ -205,11 +205,14 @@ func TestRunsInAttendedRoomsAreSuspendable(t *testing.T) {
 		profile   string
 		roomRef   string
+		harness   string
 		suspended bool
 	}{
-		{"flag on, attended room", true, "attended", "3kq7x2ma", true},
-		{"flag on, the default profile is attended", true, "", "3kq7x2ma", true},
-		{"flag on, unattended room", true, "unattended", "3kq7x2ma", false},
-		{"flag on, no room", true, "", "", false},
-		{"flag off", false, "attended", "3kq7x2ma", false},
+		{"flag on, attended room", true, "attended", "3kq7x2ma", "", true},
+		{"flag on, the default profile is attended", true, "", "3kq7x2ma", "", true},
+		{"flag on, unattended room", true, "unattended", "3kq7x2ma", "", false},
+		{"flag on, no room", true, "", "", "", false},
+		{"flag off", false, "attended", "3kq7x2ma", "", false},
+		{"flag on, a harness that keeps its conversation", true, "attended", "3kq7x2ma", "opencode", true},
+		{"flag on, a harness whose conversation dies with its pod", true, "attended", "3kq7x2ma", "codex", false},
 	} {
 		t.Run(tc.name, func(t *testing.T) {
@@ -220,8 +223,13 @@ func TestRunsInAttendedRoomsAreSuspendable(t *testing.T) {
 				body["roomRef"] = tc.roomRef
 			}
+			if tc.harness != "" {
+				body["harness"] = tc.harness
+			}
 			st := &store{}
 			c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(room).Build()
 			srv := mkServer(t, st, c, false, false, "7f3cq2xz", 5_000_000)
 			srv.Cfg.Current().Sandbox.Suspend.Enabled = tc.enabled
+			srv.Cfg.Current().Runs.Harnesses = []string{"openhands", "opencode", "codex"}
+			srv.Cfg.Current().Runs.AliasPresets = map[string]map[string]string{"public": {"agent-default": "openai"}}
 			if w := post(srv.Handler(), "alice", body); w.Code != http.StatusCreated || st.created[0].Suspendable != tc.suspended {
 				t.Fatalf("%d %+v", w.Code, st.created)
--- a/internal/factory/config/harness_test.go
+++ b/internal/factory/config/harness_test.go
@@ -64,2 +64,47 @@ func TestTreatmentModelValidation(t *testing.T) {
 	}
 }
+
+// H5: a harness the config names has its image, a preset names an alias, and OpenHands stays.
+func TestRunsHarnessesValidation(t *testing.T) {
+	const def = "defaults: {dataClass: public, predictedClass: review}"
+	withDefault := func(h string) string {
+		return strings.Replace(good, def, "defaults: {dataClass: public, predictedClass: review, harness: "+h+"}", 1)
+	}
+	for name, c := range map[string]struct{ yaml, want string }{
+		"unset serves the two before it":   {withDefault("opencode"), ""},
+		"unset does not serve codex":       {withDefault("codex"), "defaults.harness codex needs its image: set maku's runController.images.codex and add codex to runs.harnesses"},
+		"named":                            {withDefault("codex") + "\nruns: {harnesses: [openhands, codex]}\n", ""},
+		"the treatment harness not named":  {good + "\nruns: {harnesses: [openhands, opencode]}\nevaluation: {treatmentHarness: codex}\n", "evaluation.treatmentHarness codex needs its image"},
+		"a default the list leaves out":    {withDefault("opencode") + "\nruns: {harnesses: [openhands, codex]}\n", "defaults.harness opencode needs its image"},
+		"the fallback left out":            {good + "\nruns: {harnesses: [codex]}\n", "runs.harnesses must hold openhands"},
+		"an unknown harness":               {good + "\nruns: {harnesses: [openhands, vim]}\n", `runs.harnesses: "vim" is not openhands, opencode or codex`},
+		"presets":                          {good + "\nruns: {aliasPresets: {public: {tier-standard: openai}, internal: {tier-standard: anthropic}}}\n", ""},
+		"a preset of an unknown alias":     {good + "\nruns: {aliasPresets: {public: {gpt: openai}}}\n", `runs.aliasPresets.public: "gpt" is not a gateway alias`},
+		"a preset of an unknown dataclass": {good + "\nruns: {aliasPresets: {secret: {tier-standard: openai}}}\n", `runs.aliasPresets: "secret" is not public or internal`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			_, err := Parse([]byte(c.yaml))
+			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
+				t.Fatalf("err %v, want %q", err, c.want)
+			}
+		})
+	}
+}
+
+func TestHarnessCannot(t *testing.T) {
+	c := &Config{Runs: Runs{AliasPresets: map[string]map[string]string{"public": {"tier-standard": "openai"}, "internal": {"tier-standard": "anthropic"}}}}
+	for _, k := range []struct {
+		harness, class, model string
+		want                  bool
+	}{
+		{HarnessOpenCode, "public", "gemini-standard", true}, {HarnessOpenCode, "public", "gemini-light", true},
+		{HarnessOpenCode, "public", "mistral-standard", false}, {HarnessOpenCode, "public", "agent-default", false},
+		{HarnessCodex, "public", "tier-standard", false}, {HarnessCodex, "internal", "tier-standard", true},
+		{HarnessCodex, "public", "tier-light", true}, {HarnessCodex, "public", "kimi-frontier", true},
+		{HarnessOpenHands, "public", "gemini-standard", false}, {"", "public", "gemini-standard", false},
+	} {
+		if got := c.HarnessCannot(k.harness, k.class, k.model); got != k.want {
+			t.Errorf("HarnessCannot(%q, %q, %q) = %v", k.harness, k.class, k.model, got)
+		}
+	}
+}
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -940,5 +940,5 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"ProfileRefused":           {ProfileRefused("careful", "Only a maintainer can pin."), ClassChanged},
 		"HarnessRefused":           {HarnessRefused("opencode", "not_maintainer"), ClassChanged},
-		"HarnessForModel":          {HarnessForModel("gemini-standard"), ClassChanged},
+		"HarnessForModel":          {HarnessForModel("opencode", "openhands", "gemini-standard"), ClassChanged},
 		"ModelRefused":             {ModelRefused("gemini-standard", "model_public_only"), ClassChanged},
 		"TriageNote":               {TriageNote(0, "note"), ClassChanged},
--- a/internal/factory/reconciler/harness_model_test.go
+++ b/internal/factory/reconciler/harness_model_test.go
@@ -76,10 +76,68 @@ func TestOpenCodeNeverRunsAVertexAlias(t *testing.T) {
 }
 
-func TestOpenCodeCannot(t *testing.T) {
-	for model, want := range map[string]bool{"gemini-standard": true, "gemini-light": true, "mistral-standard": false,
-		"kimi-frontier": false, "agent-default": false, "": false} {
-		if got := config.OpenCodeCannot(model); got != want {
-			t.Errorf("%q: %v", model, got)
-		}
+// A harness that calls one provider only (Codex, the openai preset) leaves a task whose model another
+// one serves to the default harness, and to OpenHands when the default cannot call it either; the
+// issue says why once. An alias whose preset is unknown is one it cannot call.
+func TestCodexRunsOnlyWhatTheOpenAIPresetServes(t *testing.T) {
+	presets := map[string]map[string]string{"public": {"tier-standard": "openai", "agent-default": "openai", "tier-light": "openai", "tier-frontier": "openai"}}
+	for name, c := range map[string]struct {
+		def, label, model string
+		presets           map[string]map[string]string
+		harness, source   string
+	}{
+		"an openai alias":                        {"", "harness:codex", "", presets, config.HarnessCodex, triage.HarnessSourceLabeled},
+		"another provider's alias":               {"", "harness:codex", "model:kimi-frontier", presets, config.HarnessOpenHands, triage.HarnessSourceModel},
+		"another provider's, the default can":    {config.HarnessOpenCode, "harness:codex", "model:kimi-frontier", presets, config.HarnessOpenCode, triage.HarnessSourceModel},
+		"a Vertex alias, the default cannot":     {config.HarnessOpenCode, "harness:codex", "model:gemini-standard", presets, config.HarnessOpenHands, triage.HarnessSourceModel},
+		"Codex is the default, another's alias":  {config.HarnessCodex, "", "model:mistral-standard", presets, config.HarnessOpenHands, triage.HarnessSourceModel},
+		"an alias whose preset nobody has named": {"", "harness:codex", "", nil, config.HarnessOpenHands, triage.HarnessSourceModel},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := newRig(t, issueTask("3buqdlot", 7, "fix it"))
+			cf := g.r.Cfg.Current()
+			if cf.HarnessProfiles == nil {
+				cf.HarnessProfiles = map[string]config.HarnessProfile{}
+			}
+			cf.HarnessProfiles[config.WorkflowStandard] = config.HarnessProfile{Template: "solo"}
+			cf.Defaults.Harness = c.def
+			cf.Runs.Harnesses = []string{config.HarnessOpenHands, config.HarnessOpenCode, config.HarnessCodex}
+			cf.Runs.AliasPresets = c.presets
+			g.r.Triage = triage.Classify{Forge: g.f}
+			var labels []string
+			var evs []forge.LabelEvent
+			for _, l := range []string{c.label, c.model} {
+				if l != "" {
+					labels = append(labels, l)
+					evs = append(evs, forge.LabelEvent{Actor: "Smana", Label: l, At: now})
+				}
+			}
+			g.f.SetIssue(forge.Issue{Number: 7, Labels: labels})
+			g.f.SetEvents(7, evs...)
+			tk := g.reconcile(t, "3buqdlot", 3)
+			s, ok := g.runs.specs[rid(0)]
+			if !ok || s.Harness != c.harness {
+				t.Fatalf("the implementer run %+v, want harness %q", s, c.harness)
+			}
+			if p := tk.Status.Profile; p.Harness != c.harness || p.HarnessSource != c.source {
+				t.Fatalf("profile %s/%s, want %s/%s", p.Harness, p.HarnessSource, c.harness, c.source)
+			}
+			said := 0
+			for _, m := range g.f.Comments(7) {
+				if strings.Contains(m, "Codex can't use `"+s.Model+"` yet (it needs an alias the gateway serves from the openai preset); this task runs on ") {
+					said++
+				}
+			}
+			if want := map[bool]int{true: 1}[c.source == triage.HarnessSourceModel]; said != want {
+				t.Fatalf("said %d times, want %d: %v", said, want, g.f.Comments(7))
+			}
+		})
+	}
+}
+
+func TestAHarnessWithoutItsImageIsNotServed(t *testing.T) {
+	g := newRig(t, issueTask("3buqdlot", 7, "fix it"))
+	cf := g.r.Cfg.Current()
+	if pin := triage.ResolveHarnessPin(cf, "", []triage.LabelPin{{Name: config.HarnessCodex, Actor: "Smana"}}, "", ""); pin.Honoured() {
+		t.Fatalf("a harness:codex label is honoured with runs.harnesses unset: %+v", pin)
 	}
 }
```

- [ ] **Step 2: Run them, and see them fail**

Run: `go test -count=1 ./internal/factory/config/ ./internal/factory/reconciler/ ./internal/factory/narrate/ ./internal/factory/api/ -run 'Harness|Codex|Narration|Suspendable'`
Expected: FAIL to compile: `Runs` has no field `Harnesses`, `HarnessCannot` undefined.

- [ ] **Step 3: The configuration**

The enum marker in this diff is already there, from Task 12.

```diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -734,4 +734,5 @@ const (
 	HarnessOpenHands = harness.OpenHands
 	HarnessOpenCode  = harness.OpenCode
+	HarnessCodex     = harness.Codex
 )
 
@@ -749,5 +750,5 @@ type Defaults struct {
 	// Harness is the default harness for new tasks when no maintainer label or treatment arm overrides it.
 	// Empty defaults to openhands.
-	// +kubebuilder:validation:Enum=openhands;opencode
+	// +kubebuilder:validation:Enum=openhands;opencode;codex
 	// +optional
 	Harness string `json:"harness,omitempty"`
@@ -1208,4 +1209,11 @@ type Runs struct {
 	// run-controller's model.mode gateway is what makes it true; the umbrella checks they agree.
 	GatewayIdentity bool `json:"gatewayIdentity,omitempty"`
+	// Harnesses are the harnesses whose image the run-controller has (runController.images): a label,
+	// a config key or a request naming another is refused. Unset, the two that came before this key.
+	Harnesses []string `json:"harnesses,omitempty"`
+	// AliasPresets is the gateway provider preset behind each alias, by data class, for a harness that
+	// cannot call every provider. The umbrella checks it against maku-gateway's aliases. An alias it
+	// omits has the preset ProviderOf knows, or none.
+	AliasPresets map[string]map[string]string `json:"aliasPresets,omitempty"`
 }
 
@@ -1782,9 +1790,56 @@ func IsAlias(model string) bool {
 func ProviderOf(model string) string { return providerModels()[model].provider }
 
-// OpenCodeCannot reports whether the OpenCode harness cannot run model (harness.All says why). A
-// task resolved to OpenCode on one runs on OpenHands.
-func OpenCodeCannot(model string) bool {
-	h, _ := harness.ByName(HarnessOpenCode)
-	return !h.CanCall(ProviderOf(model))
+// ServesHarness reports whether a task may run on the harness called name here: its image is
+// configured (runs.harnesses).
+func (c *Config) ServesHarness(name string) bool {
+	if len(c.Runs.Harnesses) == 0 {
+		return name == HarnessOpenHands || name == HarnessOpenCode
+	}
+	return slices.Contains(c.Runs.Harnesses, name)
+}
+
+// HarnessCannot reports whether the harness called name cannot call model for dataClass
+// (harness.All says why); "" is the claim's own default, which this cannot judge.
+func (c *Config) HarnessCannot(name, dataClass, model string) bool {
+	h, ok := harness.ByName(name)
+	return ok && !h.CanCall(cmp.Or(c.Runs.AliasPresets[dataClass][model], ProviderOf(model)))
+}
+
+// HarnessInstead is the harness of a task whose own cannot call model: the default, else OpenHands,
+// which calls every provider.
+func (c *Config) HarnessInstead(dataClass, model string) string {
+	if d := c.DefaultHarness(); !c.HarnessCannot(d, dataClass, model) {
+		return d
+	}
+	return HarnessOpenHands
+}
+
+// validateHarnesses: a harness the config names has its image, and an alias preset names an alias.
+func (c *Config) validateHarnesses(bad func(string, ...any)) {
+	for _, name := range c.Runs.Harnesses {
+		if !ValidHarness(name) {
+			bad("runs.harnesses: %q is not %s", name, harness.OneOf())
+		}
+	}
+	if len(c.Runs.Harnesses) > 0 && !slices.Contains(c.Runs.Harnesses, HarnessOpenHands) {
+		bad("runs.harnesses must hold %s, which runs what another harness cannot", HarnessOpenHands)
+	}
+	for _, f := range []struct{ key, name string }{
+		{"defaults.harness", c.Defaults.Harness}, {"evaluation.treatmentHarness", c.Evaluation.TreatmentHarness},
+	} {
+		if h, ok := harness.ByName(f.name); ok && !c.ServesHarness(f.name) {
+			bad("%s %s needs its image: set maku's runController.images.%s and add %s to runs.harnesses", f.key, f.name, h.ImageKey, f.name)
+		}
+	}
+	for _, class := range slices.Sorted(maps.Keys(c.Runs.AliasPresets)) {
+		if class != "public" && class != "internal" {
+			bad("runs.aliasPresets: %q is not public or internal", class)
+		}
+		for _, alias := range slices.Sorted(maps.Keys(c.Runs.AliasPresets[class])) {
+			if !IsAlias(alias) {
+				bad("runs.aliasPresets.%s: %q is not a gateway alias", class, alias)
+			}
+		}
+	}
 }
 
@@ -2443,4 +2498,5 @@ func (c *Config) Validate() error {
 		bad("defaults.harness %q is not %s", c.Defaults.Harness, harness.OneOf())
 	}
+	c.validateHarnesses(bad)
 	if c.Triage.ControlPercent < 0 || c.Triage.ControlPercent > 100 {
 		bad("triage.controlPercent must be 0..100")
```

- [ ] **Step 4: Triage, the fallback and what the issue says**

```diff
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -31,4 +31,5 @@ import (
 	"github.com/Smana/maku/internal/factory/taskid"
 	"github.com/Smana/maku/internal/github"
+	"github.com/Smana/maku/internal/harness"
 	summ "github.com/Smana/maku/internal/summary"
 )
@@ -1502,14 +1503,16 @@ func HarnessRefused(name, code string) Event {
 		sentence = "More than one harness was requested; using the default harness."
 	case "profile_unknown":
-		sentence = "The requested harness is not supported; using the default harness."
+		sentence = "The requested harness is not supported, or its image is not configured here; using the default harness."
 	}
 	return Event{Key: "harness-refused", Class: ClassChanged, Body: fmt.Sprintf("Agent factory: the pinned harness `%s` was not applied: %s", name, sentence)}
 }
 
-// HarnessForModel says a task that resolved to OpenCode runs on OpenHands because its model is one
-// OpenCode cannot use yet (maku#798). One per task: the task stays on OpenHands from then on.
-func HarnessForModel(model string) Event {
+// HarnessForModel says a task runs on the harness instead, because its model is one the chosen
+// harness cannot call. One per task: the task stays on instead from then on.
+func HarnessForModel(chosen, instead, model string) Event {
+	from, _ := harness.ByName(chosen)
+	to, _ := harness.ByName(instead)
 	return Event{Key: "harness-model", Class: ClassChanged,
-		Body: fmt.Sprintf("Agent factory: OpenCode can't use `%s` yet (#798); this task runs on OpenHands.", model)}
+		Body: fmt.Sprintf("Agent factory: %s can't use `%s` yet (%s); this task runs on %s.", from.Title, model, from.Limit, to.Title)}
 }
 
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -501,12 +501,11 @@ func (r *Reconciler) startRun(ctx context.Context, cfg *config.Config, t *v1alph
 	}
 	s.Harness = harnessFor(t, s)
-	if s.Harness == config.HarnessOpenCode && config.OpenCodeCannot(s.Model) {
-		// #798 (interim): OpenCode cannot run a Vertex alias, whichever choice made it OpenCode. The
-		// whole task moves to OpenHands, recorded and said once.
-		s.Harness = config.HarnessOpenHands
+	if chosen := s.Harness; cfg.HarnessCannot(chosen, s.DataClass, s.Model) {
+		// Whichever choice made it that harness, the whole task moves, recorded and said once.
+		s.Harness = cfg.HarnessInstead(s.DataClass, s.Model)
 		if p := t.Status.Profile; p != nil {
-			p.Harness, p.HarnessSource = config.HarnessOpenHands, triage.HarnessSourceModel
+			p.Harness, p.HarnessSource = s.Harness, triage.HarnessSourceModel
 		}
-		narrateLater(t, narrate.HarnessForModel(s.Model))
+		narrateLater(t, narrate.HarnessForModel(chosen, s.Harness, s.Model))
 	}
 	stampScreenshots(t, &s)
--- a/internal/factory/triage/pin.go
+++ b/internal/factory/triage/pin.go
@@ -106,5 +106,5 @@ func ResolveHarnessPin(cfg *config.Config, repo string, labels []LabelPin, field
 	case !maintainer:
 		pin.Refused = intake.NotMaintainer
-	case !config.ValidHarness(pin.Name):
+	case !cfg.ServesHarness(pin.Name):
 		pin.Refused = intake.ProfileUnknown
 	}
--- a/internal/factory/triage/workflow.go
+++ b/internal/factory/triage/workflow.go
@@ -66,6 +66,6 @@ const (
 	HarnessSourceDefault   = "default"
 	HarnessSourceRescue    = "rescue"
-	// HarnessSourceModel is OpenHands because the run's model is one OpenCode cannot use
-	// (config.OpenCodeCannot), whatever had chosen OpenCode: the default, the treatment or a label.
+	// HarnessSourceModel is the default harness, or OpenHands, because the run's model is one the
+	// chosen harness cannot call (Config.HarnessCannot), whatever had chosen it.
 	HarnessSourceModel = "model"
 )
```

- [ ] **Step 5: The rescue, for any harness**

```diff
--- a/internal/factory/reconciler/held.go
+++ b/internal/factory/reconciler/held.go
@@ -136,6 +136,6 @@ func notApplicable(t *v1alpha1.Task, name string) string {
 	}
 	if name == "retry-openhands" {
-		if p := t.Status.Profile; p == nil || p.Harness != config.HarnessOpenCode {
-			return "the rescue onto OpenHands applies only to a task running on OpenCode"
+		if p := t.Status.Profile; p == nil || p.Harness == "" || p.Harness == config.HarnessOpenHands {
+			return "the rescue onto OpenHands applies only to a task running on another harness"
 		}
 	}
--- a/internal/factory/reconciler/outcome.go
+++ b/internal/factory/reconciler/outcome.go
@@ -187,5 +187,5 @@ func harnessOf(t *v1alpha1.Task) string {
 }
 
-// countRescueOriginalFailure records the failed original OpenCode attempt under its original
+// countRescueOriginalFailure records the failed original attempt under its original
 // cohort and harness before a maintainer's `/factory retry harness=openhands` moves the task to
 // the rescue cohort. Checking OutcomeCountedCohorts makes crash-replays idempotent.
--- a/internal/factory/reconciler/watch.go
+++ b/internal/factory/reconciler/watch.go
@@ -415,5 +415,5 @@ const retrySkew = time.Minute
 
 // cmdRetry asks for a fresh run of an escalated task (§6.3); cmdRetryDeeper steps it up once (WR4);
-// cmdRetryRescue explicitly rescues an escalated OpenCode task onto OpenHands in the rescue cohort.
+// cmdRetryRescue explicitly rescues an escalated task of another harness onto OpenHands in the rescue cohort.
 const (
 	cmdRetry       = "/factory retry"
@@ -579,8 +579,8 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 		return nil
 	}
-	// Explicit maintainer OpenHands rescue on an escalated OpenCode task: record the failed
+	// Explicit maintainer OpenHands rescue on an escalated task of another harness: record the failed
 	// original attempt under its original cohort/harness, then move to the rescue cohort on
 	// OpenHands while preserving workflow, branch, and room.
-	if p := t.Status.Profile; p != nil && p.Harness == config.HarnessOpenCode {
+	if p := t.Status.Profile; p != nil && p.Harness != "" && p.Harness != config.HarnessOpenHands {
 		if rc, okR, err := r.command(ctx, cfg, t, pr, cmdRetryRescue); err != nil {
 			return err
```

- [ ] **Step 6: The run-request API**

```diff
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -38,4 +38,5 @@ import (
 	"github.com/Smana/maku/internal/factory/upkeep"
 	"github.com/Smana/maku/internal/hardening"
+	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/policy"
 	"github.com/Smana/maku/internal/tlsreload"
@@ -515,5 +516,6 @@ func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
 		branch = "agent/" + in.RoomRef // a room's runs share one branch (C3)
 		// v2 suspend: only an attended room has a human whose approval a run may wait on.
-		suspendable = attended && cfg.Sandbox.Suspend.Enabled
+		h, _ := harness.ByName(in.Harness)
+		suspendable = attended && cfg.Sandbox.Suspend.Enabled && !h.Ephemeral
 	}
 	// R37 (owner default): internal data and triagers are the admins'. After the room checks
@@ -648,4 +650,8 @@ func validateWith(in RunRequest, cfg *config.Config) string {
 	case in.Harness != "" && !config.ValidHarness(in.Harness):
 		return "bad_harness"
+	case in.Harness != "" && cfg != nil && !cfg.ServesHarness(in.Harness):
+		return "harness_not_configured"
+	case in.Harness != "" && in.Model != "" && cfg != nil && cfg.HarnessCannot(in.Harness, in.DataClass, in.Model):
+		return "harness_cannot_use_model"
 	case in.DataClass == "internal" && config.PublicOnly(in.Model): // Moonshot processes in China, Mistral in the EU (F4)
 		return "provider_alias_is_public_only"
```

- [ ] **Step 7: Run the factory's packages**

Run: `go test -race -count=1 ./internal/factory/...`
Expected: `ok` for each. OpenCode's sentence on a Vertex alias is unchanged: `TestOpenCodeNeverRunsAVertexAlias` still passes as it was.

- [ ] **Step 8: Commit**

```bash
git add internal/factory
git commit -m "feat(factory): run Codex only on the aliases it can call"
```

## Task 14: the umbrella refuses a half-configured harness

**Files:**
- Modify: `charts/agent-factory/templates/_helpers.tpl:275`, `internal/harness/copies_test.go`
- Test: `charts/agent-factory/tests/render.sh`

**Interfaces:**
- Consumes: Task 12's chart key, Task 13's config keys.
- Produces: the template `afumbrella.harnesses`, called after `afumbrella.runsGateway` when `maku.enabled`.

- [ ] **Step 1: Write the failing cases, and the comparison for the template's own copy**

```diff
--- a/charts/agent-factory/tests/render.sh
+++ b/charts/agent-factory/tests/render.sh
@@ -558,4 +558,21 @@ bad 'maku.broker.human.groups.member "agents-member" and maku-factory.config.api
 bad 'maku.broker.human.audience "" and maku-factory.config.api.audience "https://api.rooms" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.audience=https://api.rooms
 bad 'maku.broker.human.mcp.sponsoredClientClaim "cid" and maku-factory.config.api.sponsoredClientClaim "" must be equal' "${idv[@]}" "${fapi[@]}" --set maku.broker.human.mcp.sponsoredClientClaim=cid
+# A harness is offered only with its image, and Codex only where the factory knows which aliases reach
+# the openai preset (concepts: the factory chooses a harness by its config, not by the gateway's).
+cdx=("${gwd[@]}" --set maku-gateway.providers.openai.preset=openai --set maku-gateway.providers.openai.existingSecret=openai-key
+     --set maku-gateway.aliases.public.tier-light.provider=openai --set maku.runController.images.codex.tag=$digest
+     --set-json 'maku-factory.config.runs.harnesses=["openhands","codex"]')
+presets='{"public":{"agent-default":"custom","tier-light":"openai"}}'
+out="$(helm template af . -n maku "${cdx[@]}" --set-json "maku-factory.config.runs.aliasPresets=$presets")" ||
+  { echo 'FAIL: a configured Codex does not render' >&2; fail=1; out=''; }
+ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images.codex == "ghcr.io/smana/maku-codex:'"$digest"'"' 'Codex: its image reaches the run-controller'
+jkind HTTPRoute 'select(.metadata.name=="maku-models-public-tier-light") | [.spec.rules[].matches[].path.value] == ["/m/tier-light/v1/chat/completions", "/m/tier-light/v1/responses"]' 'Codex: the openai alias serves /v1/responses'
+for where in defaults.harness evaluation.treatmentHarness; do
+  bad "maku-factory.config.$where names codex, whose image is not configured: set maku.runController.images.codex.tag" "${gwd[@]}" --set maku-factory.config.$where=codex
+done
+bad 'maku-factory.config.runs.harnesses names codex, whose image is not configured' "${cdx[@]}" --set maku.runController.images.codex.tag=
+bad 'maku-factory.config.runs.aliasPresets.public {} must be the presets behind maku-gateway.aliases.public' "${cdx[@]}"
+bad 'maku-factory.config.runs.aliasPresets.public {"agent-default":"openai","tier-light":"openai"} must be the presets' "${cdx[@]}" \
+  --set-json 'maku-factory.config.runs.aliasPresets={"public":{"agent-default":"openai","tier-light":"openai"}}'
 # v4 D24 (step 7 PR B): the maku preflight collects the factory's checks, which need its route grant.
 # Both are on by default since step 8 (the demo's golden holds them).
--- a/internal/harness/copies_test.go
+++ b/internal/harness/copies_test.go
@@ -188,4 +188,22 @@ func TestChartImageKeys(t *testing.T) {
 }
 
+// The umbrella refuses a harness whose image is not set, so it holds each harness's image key.
+func TestUmbrellaImageKeys(t *testing.T) {
+	m := regexp.MustCompile(`(?s)define "afumbrella.harnesses" -}}\n\{\{- \$keys := dict (.*?) -}}`).FindStringSubmatch(read(t, "charts/agent-factory/templates/_helpers.tpl"))
+	if m == nil {
+		t.Fatal("afumbrella.harnesses has no $keys dict on its first line")
+	}
+	var got, want []string
+	for _, pair := range regexp.MustCompile(`"([^"]+)" "([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
+		got = append(got, pair[1]+"="+pair[2])
+	}
+	for _, h := range harness.All() {
+		if released(h) {
+			want = append(want, h.Name+"="+h.ImageKey)
+		}
+	}
+	same(t, got, want)
+}
+
 func TestPythonDriverSelection(t *testing.T) {
 	body := read(t, "images/maku-harness/agent_run.py")
```

- [ ] **Step 2: Run them, and see them fail**

Run: `go test -count=1 ./internal/harness/ -run Umbrella; bash charts/agent-factory/tests/render.sh`
Expected: FAIL, `afumbrella.harnesses has no $keys dict on its first line`, and one `FAIL` line for each of the five `bad` cases.

- [ ] **Step 3: Write the check**

```diff
--- a/charts/agent-factory/templates/_helpers.tpl
+++ b/charts/agent-factory/templates/_helpers.tpl
@@ -274,4 +274,5 @@ the broker maku runs, so both must name the same ones. */}}
 {{- if (.Values.maku | default dict).enabled -}}
 {{- include "afumbrella.runsGateway" . -}}
+{{- include "afumbrella.harnesses" . -}}
 {{- end -}}
 {{- end }}
@@ -388,4 +389,37 @@ names, or an external gateway named by maku.runController.model.gateway.service
 {{- end }}
 
+{{/* The harnesses the factory may name and the images the run-controller has (Codex harness design H5):
+a harness named without its image, or an alias whose preset the factory has wrong, is refused here, at
+render, and not at the first run. $keys is internal/harness's list, which copies_test.go holds it to. */}}
+{{- define "afumbrella.harnesses" -}}
+{{- $keys := dict "openhands" "harness" "opencode" "opencode" "codex" "codex" -}}
+{{- $cfg := dig "config" dict (index .Values "maku-factory") -}}
+{{- $images := dig "runController" "images" dict .Values.maku -}}
+{{- $listed := dig "runs" "harnesses" list $cfg -}}
+{{- $named := dict "maku-factory.config.defaults.harness" (list (dig "defaults" "harness" "" $cfg)) "maku-factory.config.evaluation.treatmentHarness" (list (dig "evaluation" "treatmentHarness" "" $cfg)) "maku-factory.config.runs.harnesses" $listed -}}
+{{- range $where, $names := $named -}}
+{{- range $name := $names -}}
+{{- $key := get $keys $name -}}
+{{- if and $key (not (dig $key "tag" "" $images)) -}}
+{{- fail (printf "%s names %s, whose image is not configured: set maku.runController.images.%s.tag" $where $name $key) -}}
+{{- end -}}
+{{- end -}}
+{{- end -}}
+{{- $gw := index .Values "maku-gateway" -}}
+{{- $presets := dig "runs" "aliasPresets" dict $cfg -}}
+{{- if and $gw.enabled (or $presets (has "codex" $listed)) -}}
+{{- range $class := list "public" "internal" -}}
+{{- $want := dict -}}
+{{- range $alias, $t := index $gw.aliases $class | default dict -}}
+{{- $_ := set $want $alias (index $gw.providers $t.provider).preset -}}
+{{- end -}}
+{{- $got := index $presets $class | default dict -}}
+{{- if ne (toJson $got) (toJson $want) -}}
+{{- fail (printf "maku-factory.config.runs.aliasPresets.%s %s must be the presets behind maku-gateway.aliases.%s %s: the factory chooses a harness by them" $class (toJson $got) $class (toJson $want)) -}}
+{{- end -}}
+{{- end -}}
+{{- end -}}
+{{- end }}
+
 {{/* maku's networkPolicies mode, as its ap.netMode reads it: kubernetes by default. maku's own
 helper validates the value. */}}
```

- [ ] **Step 4: Run them, and see them pass**

Run: `go test -count=1 ./internal/harness/ && bash charts/agent-factory/tests/render.sh`
Expected: `ok`, and exit 0.

- [ ] **Step 5: See that one value moves nobody**

Run: `git diff origin/main --stat -- charts/agent-factory/tests/golden charts/maku/tests/golden charts/maku-gateway/tests/golden`
Expected: no golden changed.

- [ ] **Step 6: Commit, `task check`, open PR (f)**

```bash
git add charts/agent-factory internal/harness
git commit -m "feat(chart): refuse a harness whose image or alias is not configured"
```

- [ ] **Step 7 (OWNER): publish the image**

Merging adds `maku-codex` to the published images. The first push creates the package `ghcr.io/smana/maku-codex`: make it public in the registry's settings, or no cluster can pull it. `.github/workflows/ghcr-cleanup.yaml` lists the packages it prunes and has no `maku-opencode` today: adding both deletes old pull-request tags in the registry, so it is a separate decision.

---

# PR (g): the decision, the docs, the evaluation

## Task 15: ADR-0065 and the pages

**Files:**
- Create: `website/content/docs/decisions/0065-harnesses-that-are-not-open-source.md`, `website/content/docs/use/repositories/codex-harness.md`, `images/maku-codex/README.md`
- Modify: the pages in Step 3's table

- [ ] **Step 1: Write the decision record**

```markdown
---
title: A harness that is not open source may be added by a user, never shipped by Maku
linkTitle: 0065 · Harnesses that are not open source
weight: 650
description: Accepted. Amends the harness part of ADR-0041. Open source stays the rule for what Maku ships and for its defaults. A user may add a harness that is not open source when Maku does not distribute it, it is off by default, and its model calls pass through the gateway with the same budget as any other run. OpenAI's Codex CLI is open source and is shipped as an opt-in harness.
lastVerified: 2026-12-22
---

**Status**: Accepted\
**Date**: 2026-12-22\
**Deciders**: Smana (Platform Owner)\
**Amends**: the harness part of [ADR-0041]({{< relref "/docs/decisions/0041-agent-sandbox-gvisor-al2023.md" >}}). Its runtime decision is unchanged\
**Related**: [Codex and Claude Code harness design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-22-codex-and-claude-code-harness-design.md), [Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})

---

## Context

ADR-0041 chose OpenHands over headless Claude Code because Claude Code is not open source. OpenCode
came later as a second open source harness. Many teams already work with Codex or Claude Code, and a
factory that runs neither asks them to change agents before they can try it.

The two are not in the same position. The Codex CLI is Apache-2.0: Maku can build it into an image and
publish that image. Claude Code is under its vendor's commercial terms: whether an image that contains
it may be published is the vendor's answer to give.

ADR-0041's rule says nothing about a harness that a user adds to their own installation.

---

## Decision Drivers

- What Maku publishes can be read, rebuilt and redistributed by anyone
- A user's choice of agent is theirs, in their own cluster and under their own licence
- A dollar cap holds for every run, whichever agent makes the model calls

---

## Decision Outcome

> Open source stays the rule for what Maku ships and for its defaults. A user may add a harness that is not open source when Maku does not distribute it, it is off by default, and its model calls pass through the gateway with the same budget as any other run.

The images Maku publishes for Kubernetes stay fully open source: every program in them has an open
source licence. A test holds this: a harness that the code lists as not open source may be in no list
of published images.

Codex ships under this rule as an ordinary opt-in harness. It is never a default, and it runs only on
a model alias the gateway serves from the `openai` preset, because it speaks the Responses API only.

---

## Consequences

**Positive**:
- A team can keep the agent it knows, with Maku's rooms, approvals and budgets around it
- The rule for what Maku publishes is now checked by a test instead of by memory

**Negative**:
- Each harness adds an image to build, a protocol to follow and a row in the test matrix
- Codex reaches one provider's models only, until the gateway serves the Responses API for others

**Reconsider when** a harness that is not open source changes its licence, or its vendor allows an
image that contains it to be published.
```

- [ ] **Step 2: Write the page and the image's README**

````markdown
---
title: "Opt-in Codex harness"
linkTitle: "Codex harness"
weight: 41
description: "Run tasks on OpenAI's Codex CLI: set up its image and an OpenAI alias, choose it for a task, a cohort or a factory, what the room sees, its limits, and how to go back."
diataxis: how-to
---

Maku can run its agents on the Codex CLI, beside OpenHands and [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}). Codex is never a default: nothing runs on it until you complete the three steps below and choose it.

Codex speaks one model API, OpenAI's Responses. The [model gateway]({{< relref "/docs/install/gateway.md" >}}) serves that API for the aliases of its `openai` preset only. A task on any other alias runs on another harness, and its issue says why.

You need the model gateway (`maku-gateway.enabled: true`) and an OpenAI API key. A ChatGPT sign-in does not work.

## Set it up

1. Give the gateway an `openai` provider and point an alias at it, with its price. Without a price the install is refused, because the dollar cap could not hold:

   ```yaml
   maku-gateway:
     providers:
       openai: {preset: openai, existingSecret: openai-api-key}
     aliases:
       public:
         tier-standard: {provider: openai, model: <an OpenAI model>}
   maku-factory:
     config:
       meter:
         prices:
           <an OpenAI model>: {input: 0, cacheRead: 0, output: 0} # USD per million tokens, from the price list
   ```

2. Pin the image by digest:

   ```yaml
   maku:
     runController:
       images:
         codex:
           repository: ghcr.io/smana/maku-codex
           tag: "<version>@sha256:<digest>"
   ```

3. Tell the factory that Codex is available, and which preset serves each alias:

   ```yaml
   maku-factory:
     config:
       runs:
         harnesses: [openhands, codex]
         aliasPresets:
           public: {agent-default: zai, tier-standard: openai}
   ```

`aliasPresets` lists every alias of the gateway. If it differs from the gateway's own values, `helm upgrade` fails and prints what it should be. A harness named in `defaults`, `evaluation` or `runs.harnesses` without its image also fails there, never at the first run.

## Choose it

| Scope | How |
|---|---|
| One task | The label `harness:codex` on the issue, by a maintainer, or `"harness": "codex"` in `POST /v1/tasks` |
| One run | `"harness": "codex"` in `POST /v1/runs` |
| Half of the tasks, to compare | `evaluation.treatmentHarness: codex` ([team evaluation]({{< relref "/docs/get-started/team-evaluation.md" >}})) |
| Every task | `defaults.harness: codex` |

The first match wins, in that order, and the choice is fixed when the task starts. Every role of the task needs an alias of the `openai` preset. At the first run without one, the whole task moves to the default harness, and its issue says so.

## What the room sees

- Each command, each file change and each MCP call waits for the room, as with the other harnesses. A rejection reaches Codex with its reason.
- A message sent while Codex works reaches it before its next step. A message sent just before an interruption opens the next turn.
- A reviewer, a tester or a triager cannot edit files, and a tester cannot push, whatever the room answers.

## Limits

- **One provider.** Only `openai` aliases, until the gateway serves the Responses API for the others.
- **No terminal.** Codex cannot start an interactive program, and cannot type into a command that is already approved.
- **No web search.** The provider's own search tool is off: it would run outside the room and its approvals.
- **Hosts.** With Maku's configuration Codex calls the model gateway only. Its analytics, metrics, feedback and update checks are off. The run's other hosts are those of its [egress allow-list]({{< relref "/docs/concepts/sandboxing.md" >}}).
- **No suspension.** A run on Codex keeps its sandbox while it waits for an approval, even where [suspension]({{< relref "/docs/reference/config.md" >}}) is on: its conversation ends with its pod.
- **Loopback.** As with OpenHands, a command that was approved can reach the harness's own port inside the run's sandbox.

## Go back

1. Set `defaults.harness` and `evaluation.treatmentHarness` to `openhands`, or remove them.
2. Remove `codex` from `runs.harnesses` and empty `runController.images.codex.tag`.
3. Move an escalated Codex task to OpenHands with a comment of its own line on the issue: `/factory retry harness=openhands`.

## Check the image

```bash
docker build --target test -f images/maku-codex/Dockerfile .   # the contract with the pinned Codex binary
images/maku-codex/tests/runsc-contract.sh                      # the same under gVisor (DOCKER_RUNTIME='' without it)
```
````

```markdown
# maku-codex

Pinned, non-root Codex CLI runner image (`ghcr.io/smana/maku-codex`) for opt-in `AgentRun.spec.harness: codex`.
How to use it: [Codex harness](https://maku.build/docs/use/repositories/codex-harness/).

## What is in it

- `codex-app-server` 0.179.0 (Apache-2.0), from the `openai/codex` release, checked by sha256
- `codex_driver.py`: the parent of that process. It keeps the thread, the turn and the approvals, and
  serves the bridge the same loopback HTTP as agent-server
- the shared runner and wrappers of `images/maku-harness/`, both proxies and the Python lock of
  `images/maku-opencode/`

## Move the version

1. Change `CODEX_VERSION` and both sums in the Dockerfile.
2. `docker build --target test -f images/maku-codex/Dockerfile .` If a case fails, read the protocol of
   that version (`codex app-server generate-json-schema --out <dir>`) before you change the driver.
3. `images/maku-codex/tests/runsc-contract.sh`
4. Record the bridge's session again, and run `go test ./internal/bridge/ -run Codex`:
   `PYTHONPATH=/opt/agent:tests python tests/record.py codex-session.json` inside the test image.
```

- [ ] **Step 3: Update the pages that name the harnesses**

````diff
--- a/website/content/docs/_index.md
+++ b/website/content/docs/_index.md
@@ -14,5 +14,5 @@ Documentation for **Maku** — the open-source software factory for Kubernetes (
   {{< card link="operate/" title="Operate" icon="shield-check" subtitle="The daily loop, the factory and its budgets, routines, merge-policy demotions, rooms, skills, failure triage, drills, and upgrades." >}}
   {{< card link="reference/" title="Reference" icon="book-open" subtitle="HTTP/MCP API, CLI & MCP, Slack, merge policies, CRDs, config, event envelope, room log, learning, metrics, alerts, and security controls." >}}
-  {{< card link="decisions/" title="Architecture decisions" icon="scale" subtitle="Maku product ADRs (0041–0064): choices, rejected alternatives, and reconsideration triggers." >}}
+  {{< card link="decisions/" title="Architecture decisions" icon="scale" subtitle="Maku product ADRs (0041–0065): choices, rejected alternatives, and reconsideration triggers." >}}
   {{< card link="status/" title="Status & roadmap" icon="map" subtitle="What is proven live, what awaits validation, and what comes next." >}}
 {{< /cards >}}
--- a/website/content/docs/concepts/architecture.md
+++ b/website/content/docs/concepts/architecture.md
@@ -20,6 +20,6 @@ only the hosts it was given (via Substrate's egress gateway, or the **egress pro
 client and the stdio relay for coding agents.
 
-The run pod holds one of two harness images, **`maku-harness`** (OpenHands) or **`maku-opencode`**
-(OpenCode), and, when a repository opts in, **`maku-browser`** (Playwright MCP behind
+The run pod holds one of three harness images, **`maku-harness`** (OpenHands), **`maku-opencode`**
+(OpenCode) or **`maku-codex`** (Codex), and, when a repository opts in, **`maku-browser`** (Playwright MCP behind
 `maku-browser-gate`). **`maku-skillspector`** runs zero-network scan Jobs for pull requests that
 change `.agents/skills/`. Every model call crosses the **model gateway** (agentgateway), which
--- a/website/content/docs/concepts/glossary.md
+++ b/website/content/docs/concepts/glossary.md
@@ -82,5 +82,5 @@ Everything that happens in a room is an event in its log, assigned a gapless seq
 | **Sandbox** | Isolated Agent Substrate sandbox (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`; `pod` mode retained as fallback) behind default-deny network policy and an explicit egress allow-list |
 | **Run role** | A run's role is one of four: `implementer`, `reviewer`, `tester`, `triager`. The scoper is a `triager` run; the judge is a model call inside the implementer's run, not a run |
-| **Harness** | The agent loop inside the run container on `127.0.0.1:8000`: OpenHands agent-server by default, OpenCode when opted in ([OpenCode harness]({{< relref "/docs/use/repositories/opencode-harness.md" >}})) |
+| **Harness** | The agent loop inside the run container on `127.0.0.1:8000`: OpenHands agent-server by default, [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) or [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) when opted in |
 | **Bridge** | `maku-bridge` (external bridge in Agent Substrate mode; sidecar `room-bridge` in `pod` mode): pushes harness events to the broker and delivers steering, interrupts and decisions back |
 | **Broker** | `maku-broker` (`room-broker`, see [naming](https://github.com/Smana/maku/blob/main/docs/superpowers/naming.md#technical-names)): authenticates writers, redacts, sequences and stores events, and serves the UI and APIs |
--- a/website/content/docs/concepts/sandboxing.md
+++ b/website/content/docs/concepts/sandboxing.md
@@ -49,5 +49,5 @@ flowchart TB
 
   subgraph sandbox["Sandbox Actor (gVisor / microVM · zero secrets)"]
-    har["maku-harness / maku-opencode"]
+    har["maku-harness / maku-opencode / maku-codex"]
   end
 
--- a/website/content/docs/decisions/0041-agent-sandbox-gvisor-al2023.md
+++ b/website/content/docs/decisions/0041-agent-sandbox-gvisor-al2023.md
@@ -10,4 +10,5 @@ lastVerified: 2026-11-11
 **Partly superseded** (2026-11-14): the agent-sandbox `Sandbox`. Since R3, Maku's run-controller runs each run as its own pod. gVisor, the dedicated spot pool per cloud and the OpenHands harness stand.\
 **Partly superseded** (2026-12-20): direct **Agent Substrate** (`v1.1.0+`) is now the default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), with `pod` mode (`gvisor`) retained as fallback; see [Alternatives considered]({{< relref "/docs/concepts/alternatives.md#agent-substrate" >}}). OpenHands remains the default harness.\
+**Amended** (2026-12-22): the rule that a harness must be open source now binds what Maku ships and its defaults, not what a user adds; see [ADR-0065]({{< relref "/docs/decisions/0065-harnesses-that-are-not-open-source.md" >}}).\
 **Date**: 2026-09-26\
 **Deciders**: Smana (Platform Owner)\
--- a/website/content/docs/decisions/_index.md
+++ b/website/content/docs/decisions/_index.md
@@ -3,5 +3,5 @@ title: Architecture decisions
 linkTitle: Decisions
 weight: 70
-description: "Maku's architecture decision records (0041–0064) — what was chosen, what was rejected, and what would reopen each decision."
+description: "Maku's architecture decision records (0041–0065) — what was chosen, what was rejected, and what would reopen each decision."
 ---
 
@@ -33,2 +33,3 @@ Because ADRs are immutable historical records, the entries below preserve their
 | [0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}) | Lessons are taught first; evaluation-gated self-evolution is withdrawn | Accepted | 2026-12-01 |
 | [0064]({{< relref "/docs/decisions/0064-skills-for-task-runs.md" >}}) | Run skills are pinned from the default branch, loaded through the broker, and changed only by human pull requests | Accepted | 2026-12-06 |
+| [0065]({{< relref "/docs/decisions/0065-harnesses-that-are-not-open-source.md" >}}) | A harness that is not open source may be added by a user, never shipped by Maku | Accepted | 2026-12-22 |
--- a/website/content/docs/get-started/team-evaluation.md
+++ b/website/content/docs/get-started/team-evaluation.md
@@ -106,10 +106,11 @@ maku-factory:
       mode: apply
       controlPercent: 50              # half the tasks stay on the control
-      treatmentModel: tier-frontier   # a gateway alias; or treatmentHarness: opencode
+      treatmentModel: tier-frontier   # a gateway alias; or treatmentHarness: opencode, or codex
       treatmentRoles: [implementer]   # the default; up to four roles
 ```
 
 `treatmentModel` moves only the listed roles to another gateway alias (a provider alias applies to
-public tasks only); `treatmentHarness` runs the treatment on OpenCode instead of OpenHands. The
+public tasks only); `treatmentHarness` runs the treatment on another harness, OpenCode or
+[Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}). The
 factory refuses `treatmentModel` beside `treatmentHarness` or a treatment workflow, so a model
 trial answers one question. Compare the two cohorts with `maku_factory_task_outcomes_total` and `maku stages
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -105,4 +105,10 @@ Not in a tagged release yet. Upgrade `agent-factory-crds` first, then the broker
 status field only, but an older CRD drops what the factory writes there.
 
+- **Codex, an opt-in harness.** Nothing changes until you configure it
+  ([Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})). An alias of the gateway's
+  `openai` preset now also serves `/v1/responses`, for runs only.
+- **A harness without its image is refused at install.** `defaults.harness` or
+  `evaluation.treatmentHarness` naming a harness whose `runController.images` tag is empty now fails
+  `helm upgrade` with the value to set. Before, the first run failed.
 - **Promotion under repository authority.** On a repository under `classAuthority: repository`, a
   shadow policy is now promoted, and a demoted one lifted, through a one-line pull request maku opens
--- a/website/content/docs/use/repositories/_index.md
+++ b/website/content/docs/use/repositories/_index.md
@@ -12,4 +12,5 @@ Prepare repositories so agents can build, verify, and coordinate changes cleanly
   {{< card link="browser-verification/" title="Browser verification" subtitle="Opt-in loopback Playwright sidecar, vision aliases, and room screenshot strips." >}}
   {{< card link="opencode-harness/" title="OpenCode harness" subtitle="Run tasks on OpenCode: how a run's harness is chosen, what its image carries, and how to go back." >}}
+  {{< card link="codex-harness/" title="Codex harness" subtitle="Run tasks on the Codex CLI: its image, its OpenAI alias, how to choose it, and how to go back." >}}
   {{< card link="multi-repository/" title="Work across repositories" subtitle="Plan, confirm, and track one change that spans two repositories." >}}
   {{< card link="projects/" title="Group work in a project" subtitle="Label an umbrella issue, add sub-issues or file work into it, and follow the whole feature from the web UI, the terminal or your agent." >}}
````

These have lines too long to quote. Make each replacement once:

| Page | Find | Replace with |
|---|---|---|
| `concepts/design-choices.md`, row **Harness** | ``a `harness:opencode` label) \| Headless Claude Code,`` | ``a `harness:opencode` label), [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) opt-in on `openai` aliases \| Headless Claude Code ([ADR-0065]({{< relref "/docs/decisions/0065-harnesses-that-are-not-open-source.md" >}})),`` |
| the same row | `Both are open source, headless, work with any OpenAI-compatible model, and support MCP.` | `All three are open source, headless and support MCP; OpenHands and OpenCode work with any OpenAI-compatible model.` |
| `concepts/providers.md` | ``sets `defaults.harness: opencode` ([OpenCode harness]({{< relref "/docs/use/repositories/opencode-harness.md" >}})).`` | the same, then ``[Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) runs on the aliases of the `openai` preset only.`` |
| `install/observability.md` | ``label (`openhands` or `opencode`)`` | ``label (`openhands`, `opencode` or `codex`)`` |
| `reference/metrics.md`, twice | ``bounded to `openhands` or `opencode` `` | ``bounded to `openhands`, `opencode` or `codex` `` |
| `reference/api.md`, `POST /v1/runs` | ``(optional: `openhands` or `opencode`,`` | ``(optional: `openhands`, `opencode` or `codex`,`` |
| the same table, row `400` | ``(`bad_role`, `exactly_one_of_task_text_or_url`, …)`` | ``(`bad_role`, `exactly_one_of_task_text_or_url`, `harness_not_configured`, `harness_cannot_use_model`, …)`` |
| `reference/config.md`, row `runs` | ``model overrides and `split` are accepted. `group` is`` | ``model overrides and `split` are accepted; `harnesses`: the harnesses whose image the run-controller has (default `[openhands, opencode]`; `openhands` is always one), and a `defaults`, `evaluation` or label choice outside it is refused; `aliasPresets`: `{public: {<alias>: <preset>}, internal: {…}}`, the gateway preset behind each alias, which decides where [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) may run. `group` is`` |
| `use/repositories/opencode-harness.md` | `on one of two harnesses: OpenHands or OpenCode.` | `on OpenHands, OpenCode or [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}).` |

- [ ] **Step 4: Run the docs checks**

Run: `task docs && git grep -nE 'one of two harness|openhands. or .opencode' -- website/content/docs ':!website/content/docs/decisions' ':!website/content/docs/operate/upgrading.md'`
Expected: the checks pass. The grep prints only passages about choosing OpenCode itself.

- [ ] **Step 5: Commit, `task check`, open PR (g)**

```bash
git add website images/maku-codex/README.md
git commit -m "docs(harness): add the Codex harness and ADR-0065"
```

The Compare page does not change here. It changes after Task 16.

## Task 16: the live evaluation (OWNER)

This needs an OpenAI key, a live cluster and money. Nothing in it can run in CI.

- [ ] **Step 1 (OWNER): configure the trial**

The two arms must differ in the harness only, so the alias of the trial's tier is an `openai` one for both.

```yaml
maku:
  runController:
    images:
      codex: {repository: ghcr.io/smana/maku-codex, tag: "<version>@sha256:<digest>"}
maku-gateway:
  providers:
    openai: {preset: openai, existingSecret: openai-api-key}
  aliases:
    public:
      tier-standard: {provider: openai, model: <the model>}
maku-factory:
  config:
    defaults: {harness: opencode}
    evaluation: {mode: apply, controlPercent: 50, treatmentHarness: codex}
    runs:
      harnesses: [openhands, opencode, codex]
      aliasPresets: {public: {<each alias of the gateway>: <its preset>}}
```

Expected: `helm upgrade` succeeds. A wrong `aliasPresets` fails it and prints the right one.

- [ ] **Step 2 (OWNER): one session by hand (acceptance 2)**

Label an issue `harness:codex`. In its room: send a message while it works, interrupt it once, continue it, reject one command with a reason, approve the push.
Expected: a pull request, and a reviewer's verdict on it. The room shows the rejection's reason. The bridge restart of acceptance 2 is held by `test_a_restarted_bridge_finds_the_same_log_and_the_held_call`: the image has no shell from which to restart the sidecar.

- [ ] **Step 3 (OWNER): the fallback, live (acceptance 3)**

Label an issue `harness:codex` and `model:mistral-light`.
Expected: one comment, ``Codex can't use `mistral-light` yet (it needs an alias the gateway serves from the openai preset); this task runs on OpenCode.``

- [ ] **Step 4 (OWNER): ten tasks without a harness label**

Choose the ten issues before the first one starts, and write their numbers down. Then read, once all have ended:

```promql
sum by (harness, outcome) (increase(maku_factory_task_outcomes_total{cohort=~"control|treatment"}[30d]))
sum by (harness) (increase(maku_factory_task_usd_total{cohort=~"control|treatment"}[30d]))
```

`maku_factory_loop_runs_total{end="stalled"}` has no harness label: count stalls by hand, from the end of each implementer run in the ten rooms.

- [ ] **Step 5: publish the result, whatever it is**

One table: for each harness, tasks, merged pull requests, USD per merged pull request, stalls. Give the issue numbers, the model and the image digest. Ten tasks show a gross difference, not a small one: say so. It goes beside the earlier paired trial's result, linked from `concepts/design-choices.md`.

- [ ] **Step 6: the Compare page**

Only now does the "Agents that do the work" row in `website/data/compare.json` change to include Codex, with a link to the result and its date.

---

## Self-review

| Spec | Where |
|---|---|
| H1, three proofs, stop rule | Tasks 5 to 7, Stop gate |
| H2, Responses for `openai` only | Task 4 |
| H3, driver, pin, roles, telemetry off, token by command | Tasks 6, 8 to 10; deviations 1 to 3 |
| H4, one list, compared copies | Tasks 1 to 3, 10, 12, 14 |
| H5, three rules | Tasks 12 to 14; deviations 4 to 6. "Never chosen by presence" is `harnessOf`, which Task 3 leaves as it was: OpenCode if configured, else OpenHands |
| H6, order of the tests | Tasks 9 and 10 (unit, contract, matrix, gVisor), then 16; deviation 7 |
| H9, ADR-0065 | Task 15 |
| Acceptance 1 | Task 7, Step 7 |
| Acceptance 2 | Task 9 (steer, interrupt, approve, bridge restart), Task 16 Step 2 |
| Acceptance 3 | Task 13 (`TestCodexRunsOnlyWhatTheOpenAIPresetServes`), Task 16 Step 3 |
| Acceptance 4 | Task 2 Step 3, Task 12 Step 2 |
| Acceptance 5 | `published()` in `copies_test.go`; the Claude Code plan completes it |

What was run while planning, on a scratch copy of `0249a9b3`: the Go tests above and the linter on the changed packages, each expected failure included; the three charts' `render.sh`; the 25 contract tests and the recorder on the real amd64 binary, offline; the probe against the built stub. What was not run: any Docker build, k3d cluster or gVisor run (so none of H1's three proofs), the admission envtest of Task 12, the arm64 binary, a real model call, the full `task check`.
