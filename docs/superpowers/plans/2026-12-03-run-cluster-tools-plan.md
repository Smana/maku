# Cluster Tools for Runs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an operator give named roles and data classes one extra, read-only MCP server (`cluster`), reached with the run's own token through a gateway, off by default and invisible to every run that does not match.

**Architecture:** One optional block, `clusterTools`, in the run controller's config (`internal/runctl`). When a run's role and class are both listed and the run has a room, `Pod` adds a third projected ServiceAccount token (audience `<audiencePrefix>.<role>.<class>`), two harness variables and the bridge's read-only entries; both policy builders add one egress rule to the gateway's pods. The chart renders the block and widens the run-pod admission policy for the configured roles only; each harness registers a second MCP server named `cluster` only when both variables are set.

**Tech Stack:** Go 1.27 (stdlib `testing`, envtest), Helm + yq/jq render tests, Kubernetes ValidatingAdmissionPolicy (CEL), Python 3 (`unittest`) in `images/maku-harness` and `images/maku-opencode`, agentgateway v1.6.0 on k3d for the acceptance leg.

**Spec:** [`docs/superpowers/specs/2026-12-03-run-cluster-tools-design.md`](../specs/2026-12-03-run-cluster-tools-design.md) (decisions C1–C4, fixed).

## Execution baseline (measured before implementation)

- `origin/main` and the draft design PR's merge base are both `9b4a2e550fc430d1d63233d7b5fbcf8107c49c7d`; the source facts below therefore describe the implementation base, not an older revision.
- The pinned toolchain is available: Go 1.27.4, Python 3.14.10, Helm v4.3.1 and Task 3.54.0. Docker reports server version 29.10.1, so the store and harness image tests can run.
- The draft PR already contains this implementation plan. Execution keeps its task boundaries and verifies its proposed interfaces against the source before each change.
- The local acceptance assets in Task 8 are offline implementation work, but invoking `task chart:cluster-tools:k3d` would create and mutate a Kubernetes cluster. That invocation is deferred under the no-cluster constraint; unit, render and shell checks still run.

## Global Constraints

- The block is absent by default. A run that does not match gets a pod spec, a NetworkPolicy and a CiliumNetworkPolicy that are equal, field for field, to today's: every existing golden under `internal/runctl/testdata/` and `charts/maku/tests/golden/rc-quickstart.yaml` stays untouched.
- The harness server name is `cluster`: no underscore, as `internal/bridge/classify.go` requires of a server name.
- Token audience is exactly `<audiencePrefix>.<role>.<class>`; its lifetime is the pod's deadline plus `gatewayTokenSlack` (600 s), the model token's.
- Environment names are exactly `CLUSTER_MCP_URL` and `CLUSTER_MCP_TOKEN_FILE`.
- `find_tool` in `images/maku-harness/agent_run.py` is not changed.
- stdlib `testing` only; table-driven `t.Run` with behaviour names; `-race` on every `go test`.
- SPDX header `// SPDX-License-Identifier: Apache-2.0` as the first line of every new `.go` file.
- `ctx` first, errors wrap with `%w`, no `fmt.Print*` or process-default logger in library code.
- Lint through `task lint`, never a bare `golangci-lint run`.
- Docs pass `task docs`: no cluster name (`aws-0`, `gcp-0`), no design ids (`C1`, `EX11`), no status tags, none of "harness profile", "capability profile", "egress profile", "trio".
- Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| How `RoomToolsURL` is defined, loaded, validated | Field `Config.RoomToolsURL` (`internal/runctl/config.go:71-74`); `LoadConfig` (`:465`) strict-decodes with `yaml.UnmarshalStrict`, defaults, then `validate()` (`:519`), which appends `c.roomToolsURL()` (`:549`, defined `:632`). Each optional block has its own `validate` returning `[]error` (`Tracing.validate`, `:129`). |
| How the model gateway's prefix is defined | `Gateway.AudiencePrefix` (`:197-198`), defaulted to `maku-gateway` in `LoadConfig` (`:505`), shape `audiencePrefixRE` (`:278`); the audience is built by `Config.audience` (`:889`). The data class is `class(r)` (`:844`): `internal` or `public`. |
| How projected tokens are built | `pod.go:371-378`: the `room-tools-token` volume, audience `room-tools`, TTL `roomTokenTTL` (600), mounted in the harness alone at `roomToolsDir`. Model tokens: `modelVolumeSource` (`:463`), TTL `deadline + gatewayTokenSlack`. `deadline` is computed at `pod.go:158-161`. |
| How the bridge learns the read-only set | `mcpBridgePolicy(roomTools, screenshots bool, outputs []string) (bareServer, readOnly string)` (`pod.go:122`), called once at `pod.go:334`, inside `if s.RoomRef != ""`: a run without a room has no bridge. |
| How the bridge classes a tool | `Classifier.readOnly` (`internal/bridge/classify.go:66`): the last `server__tool` pair, else `server_tool` cut at the first underscore, else a bare name under `BareServer`. With two servers, both harnesses send `<server>_<tool>` (`classify_test.go:495`). So `cluster_flux-operator-mcp_get_kubernetes_resources` resolves to `cluster__flux-operator-mcp_get_kubernetes_resources` with no change to `classify.go`. |
| The two policy builders | `KubeNetworkPolicy` (`netpol.go:67`), typed, rules appended to `egress`; `NetworkPolicy` (`cnp.go:21`), unstructured, DNS allow-list in `names`, rules appended to `egress`. Tracing is the model to follow in both (`netpol.go:89-93`, `cnp.go:85-91`). |
| The admission policy | `charts/maku/templates/run-pod-policy.yaml`: two branches for the projected-token audiences (gateway mode `:118-123`, secret mode `:136-140`). The browser rule (`:144-149`) already keys on the pod's `agents.ogenki.io/role` label, which only the run controller sets (`objects.go:17`, `Labels`). |
| The OpenCode harness | `opencode_driver.py:134-145` starts one `mcp_proxy.MCPCredentialProxy` for `MCP_URL`; `role_config.role_config(env, *, rules, mcp_proxy_url, test_paths)` (`role_config.py:112`) writes `servers["platform"]` (`:203-209`). The proxy already forwards `traceparent` (`mcp_proxy.py:109-110`). |
| The OpenHands harness | `openhands_driver.build_request` (`:142`) builds `agent["mcp_config"] = {"platform": …}` (`:182-194`) with `traceparent` and the bearer; `site/sitecustomize.py` `patch_bearer` (`:109`) refreshes the bearer only for the transport whose `url` equals `MCP_URL`; `patch_traceparent` (`:68`) patches the transport class, so it already covers every server. |
| The local factory | `task demo` (`hack/demo/up.sh`) and its test twin `charts/agent-factory/tests/install.sh k3d` install the umbrella chart with the model gateway: Gateway API v1.2.1, agentgateway's CRDs (`config/agentgateway`, v1.6.0) and controller. `hack/quickstart/` is the kind + gVisor spike and has no agentgateway. The acceptance leg therefore extends `install.sh`'s `GATEWAY=1` leg. |
| The e2e stub | `hack/e2e-stub` (`server.go:45`) serves a scripted OpenAI-compatible model (`POST /v1/chat/completions`, `model.go`) and an OTLP sink. It has no MCP endpoint. `install.sh` deploys it only with `TRACING=1` (`:366-380`, plain HTTP on 8080 in namespace `e2e`); the leg's model is otherwise the echo provider (`charts/maku-gateway/tests/probe/echo-llm.py`), which never calls a tool. |

## Decisions made while planning

1. **A run without a room gets no `cluster` server.** The bridge is where `readOnlyTools` is enforced, and it exists only with `spec.roomRef` (`pod.go:314`). Without it the second lock would be missing. `ClusterToolsFor` therefore requires a room.
2. **Empty `classes` is refused too.** The spec lists empty `roles`; a block that can match no run is the same mistake.
3. **`gateway.namespace` must be the URL's namespace**, as `tracing.collector.namespace` must be its endpoint's: the policy would otherwise open the wrong pods.
4. **A tool name is refused when it holds a comma or `__`.** `MCP_READ_ONLY_TOOLS` is comma-separated and `__` separates server from tool.
5. **`classify.go` gets a test, no code.** The classifier already resolves the shape; the test pins it.
6. **The cluster server is the bare server only when no other MCP server is registered** (no room tools URL, no browser): a single server's tools reach the bridge without a prefix.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/runctl/clustertools.go` | Create | `ClusterTools`, `ClusterToolsGateway`, validation, `ClusterToolsFor`, `clusterAudience`, the pod's token volume and variables |
| `internal/runctl/clustertools_test.go` | Create | loader refusals; pod, NetworkPolicy and CNP absent, matching, not matching |
| `internal/runctl/config.go` | Modify | the `ClusterTools` field; one line in `validate()` |
| `internal/runctl/pod.go` | Modify | `mcpBridgePolicy` takes the cluster tools; `Pod` calls `clusterToolsPod` |
| `internal/runctl/netpol.go`, `internal/runctl/cnp.go` | Modify | one egress rule each |
| `internal/bridge/classify_test.go` | Modify | `cluster_<name>` classes plain when listed, `mcp.write` otherwise |
| `charts/maku/values.yaml`, `values.schema.json` | Modify | `runController.clusterTools` |
| `charts/maku/templates/run-controller-config.yaml` | Modify | renders the block; refuses a prefix equal to the model gateway's |
| `charts/maku/templates/run-pod-policy.yaml` | Modify | admits the audience for the configured roles |
| `charts/maku/tests/render.sh`, `tests/loadconfig/main.go`, `tests/admission/runpod_test.go` | Modify | chart tests |
| `images/maku-opencode/role_config.py`, `opencode_driver.py` | Modify | second proxy, `cluster` entry |
| `images/maku-opencode/tests/test_role_config.py`, `tests/test_cluster_tools.py` | Modify, Create | harness tests |
| `images/maku-harness/openhands_driver.py`, `site/sitecustomize.py` | Modify | second `mcp_config` entry; bearer map |
| `images/maku-harness/tests/test_mcp_bearer.py`, `tests/test_agent_run.py` | Modify | harness tests |
| `hack/e2e-stub/mcp.go`, `mcp_test.go`, `server.go`, `model.go` | Create, Modify | the stub MCP server and a scripted cluster-tool call |
| `charts/agent-factory/tests/cluster-tools.yaml`, `tests/install.sh`, `taskfile.yaml` | Create, Modify | the offline acceptance leg |
| `website/content/docs/install/cluster-tools.md`, `reference/config.md`, `concepts/security.md`, `AGENTS.md` | Create, Modify | docs |

---

## Task 1: the `clusterTools` block and its loader refusals

**Files:**
- Create: `internal/runctl/clustertools.go`, `internal/runctl/clustertools_test.go`
- Modify: `internal/runctl/config.go:81-84` (field), `:550` (validate)

**Interfaces:**
- Consumes: `cfgFrom(t, body) (Config, error)`, `goodConfig`, `gatewayConfig`, `run(name, mut...)` (`config_test.go`), `role(name)` (`gittoken_test.go:27`), `class(r)`, `audiencePrefixRE`, `aliasRE`, `brokerHostRE`, `validPort`, `inClusterNamespace`.
- Produces: `type ClusterTools struct{ URL, AudiencePrefix string; Roles, Classes []string; Gateway ClusterToolsGateway; ReadOnlyTools []string }`; `type ClusterToolsGateway struct{ Namespace string; PodLabels map[string]string; Port int }`; `Config.ClusterTools`; `func (c Config) ClusterToolsFor(r *v1alpha1.AgentRun) bool`; `func (c Config) clusterAudience(r *v1alpha1.AgentRun) string`; `func (t ClusterTools) enabled() bool`; `func (t ClusterTools) host() string`; test constant `clusterToolsConfig` and helper `withClusterTools(t) Config`, `triager(r)`.

- [ ] **Step 1: Write the failing test.** Create `internal/runctl/clustertools_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"reflect"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
)

const clusterToolsConfig = `clusterTools:
  url: http://agent-router.agent-gateway.svc.cluster.local:8081/mcp
  audiencePrefix: agent-router
  roles: [triager]
  classes: [internal]
  gateway:
    namespace: agent-gateway
    podLabels: {gateway.networking.k8s.io/gateway-name: agent-router}
    port: 8081
  readOnlyTools:
    - flux-operator-mcp_get_kubernetes_resources
    - mcp-victoriametrics_query
`

// withClusterTools is the gateway-mode config (an internal run needs the gateway) with room tools
// (roomToolsURL, roomtools_test.go: the broker's own host) and the cluster tools block.
func withClusterTools(t *testing.T) Config {
	t.Helper()
	c, err := cfgFrom(t, gatewayConfig+"roomToolsURL: "+roomToolsURL+"\n"+clusterToolsConfig)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// triager makes r an internal triager on the internal listener's alias.
func triager(r *v1alpha1.AgentRun) {
	r.Spec.Role, r.Spec.DataClass, r.Spec.Model = "triager", "internal", "tier-standard"
}

func TestLoadConfigClusterTools(t *testing.T) {
	c := withClusterTools(t)
	ct := c.ClusterTools
	if ct.URL != "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp" || ct.AudiencePrefix != "agent-router" ||
		ct.Gateway.Namespace != "agent-gateway" || ct.Gateway.Port != 8081 || len(ct.ReadOnlyTools) != 2 {
		t.Fatalf("clusterTools %+v", ct)
	}
	if !reflect.ValueOf(gatewayTestConfig(t).ClusterTools).IsZero() {
		t.Fatal("no block: cluster tools are off")
	}
	swap := func(old, repl string) string { return strings.Replace(clusterToolsConfig, old, repl, 1) }
	for _, tc := range []struct{ name, block, want string }{
		{"no roles", swap("  roles: [triager]\n", ""), "clusterTools.roles is empty"},
		{"an empty roles list", swap("roles: [triager]", "roles: []"), "clusterTools.roles is empty"},
		{"no classes", swap("  classes: [internal]\n", ""), "clusterTools.classes is empty"},
		{"an unknown class", swap("classes: [internal]", "classes: [secret]"), `clusterTools.classes: "secret" is not public or internal`},
		{"a role that is not a label", swap("roles: [triager]", "roles: [Tri.ager]"), `clusterTools.roles: "Tri.ager"`},
		{"the model gateway's prefix", swap("audiencePrefix: agent-router", "audiencePrefix: maku-gateway"), "clusterTools.audiencePrefix \"maku-gateway\" is the model gateway's"},
		{"no prefix", swap("  audiencePrefix: agent-router\n", ""), "clusterTools.audiencePrefix"},
		{"an external url", swap("agent-router.agent-gateway.svc.cluster.local", "mcp.example.com"), "clusterTools.url"},
		{"a short service name", swap(".svc.cluster.local", ".svc"), "clusterTools.url"},
		{"another cluster domain", swap(".svc.cluster.local", ".svc.other.local"), "clusterTools.url"},
		{"no port", swap(":8081/mcp", "/mcp"), "clusterTools.url"},
		{"no path", swap(":8081/mcp", ":8081"), "clusterTools.url"},
		{"userinfo", swap("http://", "http://u:p@"), "clusterTools.url"},
		{"no url", swap("  url: http://agent-router.agent-gateway.svc.cluster.local:8081/mcp\n", ""), "clusterTools.url"},
		{"no read-only tools", clusterToolsConfig[:strings.Index(clusterToolsConfig, "  readOnlyTools:")], "clusterTools.readOnlyTools is empty"},
		{"a tool with a comma", swap("mcp-victoriametrics_query", `"a,b"`), `clusterTools.readOnlyTools: "a,b"`},
		{"a tool with a server separator", swap("mcp-victoriametrics_query", "mcp__query"), `clusterTools.readOnlyTools: "mcp__query"`},
		{"another namespace", swap("namespace: agent-gateway", "namespace: other"), "clusterTools.gateway.namespace"},
		{"no pod labels", swap("    podLabels: {gateway.networking.k8s.io/gateway-name: agent-router}\n", ""), "clusterTools.gateway.podLabels"},
		{"a namespace label", swap("{gateway.networking.k8s.io/gateway-name: agent-router}", "{io.kubernetes.pod.namespace: kube-system}"), "clusterTools.gateway.podLabels"},
		{"port 0", swap("port: 8081", "port: 0"), "clusterTools.gateway.port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfgFrom(t, gatewayConfig+tc.block)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want a refusal containing %q", err, tc.want)
			}
		})
	}
}

func TestClusterToolsFor(t *testing.T) {
	c := withClusterTools(t)
	for name, tc := range map[string]struct {
		mut  func(*v1alpha1.AgentRun)
		want bool
	}{
		"an internal triager with a room": {triager, true},
		"a public triager":                {func(r *v1alpha1.AgentRun) { triager(r); r.Spec.DataClass = "public" }, false},
		"an internal implementer":         {func(r *v1alpha1.AgentRun) { triager(r); r.Spec.Role = "implementer" }, false},
		"a triager without a room":        {func(r *v1alpha1.AgentRun) { triager(r); r.Spec.RoomRef = "" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.ClusterToolsFor(run("run-abcdefgh", tc.mut)); got != tc.want {
				t.Fatalf("ClusterToolsFor = %v, want %v", got, tc.want)
			}
		})
	}
	if gatewayTestConfig(t).ClusterToolsFor(run("run-abcdefgh", triager)) {
		t.Fatal("no block: no run matches")
	}
	if got := c.clusterAudience(run("run-abcdefgh", triager)); got != "agent-router.triager.internal" {
		t.Fatalf("audience %q", got)
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/runctl -run 'TestLoadConfigClusterTools|TestClusterToolsFor' -race -count=1
```

Expected: build failure, `c.ClusterTools undefined (type Config has no field or method ClusterTools)`.

- [ ] **Step 3: Implement.** Create `internal/runctl/clustertools.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
)

// ClusterTools is the opt-in second MCP server (cluster tools design, 2026-12-03): a gateway that
// federates read-only tools and authorizes each call itself. Absent, every run is unchanged. A run
// whose role and data class are both listed, and which has a room, gets the server under the name
// "cluster", with its own token of audience <audiencePrefix>.<role>.<class>.
type ClusterTools struct {
	// URL is the gateway's MCP endpoint, http(s)://<service>.<namespace>.svc.<cluster-domain>:<port>/<path>.
	URL string `json:"url,omitempty"`
	// AudiencePrefix starts the token's audience. It is never the model gateway's.
	AudiencePrefix string `json:"audiencePrefix,omitempty"`
	// Roles and Classes select the runs: both must hold the run's.
	Roles   []string `json:"roles,omitempty"`
	Classes []string `json:"classes,omitempty"`
	// Gateway selects the gateway's pods in each matching run's policy.
	Gateway ClusterToolsGateway `json:"gateway,omitzero"`
	// ReadOnlyTools are the tool names as the gateway serves them. Each is classed plain by the
	// bridge; a tool the gateway serves and this list omits stays mcp.write.
	ReadOnlyTools []string `json:"readOnlyTools,omitempty"`
}

// ClusterToolsGateway is where a matching run's egress is opened: the gateway's namespace, pod
// labels and the port its pods listen on (policies see the backend port).
type ClusterToolsGateway struct {
	Namespace string            `json:"namespace,omitempty"`
	PodLabels map[string]string `json:"podLabels,omitempty"`
	Port      int               `json:"port,omitempty"`
}

// mcpClusterServer is the server key both harnesses register for the cluster tools gateway
// (images/maku-harness/openhands_driver.py, images/maku-opencode/role_config.py). No underscore:
// the bridge ends a server name at the first one.
const mcpClusterServer = "cluster"

// clusterToolRE is a tool name as a gateway serves it: no comma (MCP_READ_ONLY_TOOLS's separator).
var clusterToolRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// enabled is that the block is set.
func (t ClusterTools) enabled() bool { return !reflect.ValueOf(t).IsZero() }

// host is URL's host (validated at load).
func (t ClusterTools) host() string {
	u, _ := url.Parse(t.URL)
	return u.Hostname()
}

// validate checks the block: an in-cluster URL in clusterDomain with a port and a path, a prefix
// that is not modelPrefix, roles and classes that can match a run, the gateway's selector in the
// URL's namespace, and tool names the bridge's list can hold.
func (t ClusterTools) validate(clusterDomain, modelPrefix string) []error {
	if !t.enabled() {
		return nil
	}
	var errs []error
	u, err := url.Parse(t.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !validPort(u.Port()) || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Path == "" || u.Path == "/" || !brokerHostRE.MatchString(u.Hostname()) ||
		!strings.HasSuffix(u.Hostname(), ".svc."+clusterDomain) {
		return []error{fmt.Errorf("clusterTools.url %q must be http(s)://<service>.<namespace>.svc.%s:<port>/<path>: runs reach the gateway in the cluster only", t.URL, clusterDomain)}
	}
	switch {
	case !audiencePrefixRE.MatchString(t.AudiencePrefix):
		errs = append(errs, fmt.Errorf("clusterTools.audiencePrefix %q must be dot-separated lowercase labels", t.AudiencePrefix))
	case t.AudiencePrefix == modelPrefix:
		errs = append(errs, fmt.Errorf("clusterTools.audiencePrefix %q is the model gateway's: a tool token would open a model listener", t.AudiencePrefix))
	}
	if len(t.Roles) == 0 {
		errs = append(errs, errors.New("clusterTools.roles is empty: name the roles that get the server"))
	}
	for _, r := range t.Roles {
		if !aliasRE.MatchString(r) {
			errs = append(errs, fmt.Errorf("clusterTools.roles: %q is not a role name", r))
		}
	}
	if len(t.Classes) == 0 {
		errs = append(errs, errors.New("clusterTools.classes is empty: name the data classes that get the server"))
	}
	for _, c := range t.Classes {
		if c != "public" && c != "internal" {
			errs = append(errs, fmt.Errorf("clusterTools.classes: %q is not public or internal", c))
		}
	}
	g := t.Gateway
	for k := range g.PodLabels {
		if strings.TrimPrefix(k, "k8s:") == "io.kubernetes.pod.namespace" {
			errs = append(errs, fmt.Errorf("clusterTools.gateway.podLabels: %q is not a pod label: name the namespace in clusterTools.gateway.namespace", k))
		}
	}
	if len(g.PodLabels) == 0 {
		errs = append(errs, errors.New("clusterTools.gateway.podLabels: name the gateway's pods so each run's policy selects only them"))
	}
	if ns, _ := inClusterNamespace(u.Hostname()); ns != g.Namespace {
		errs = append(errs, fmt.Errorf("clusterTools.gateway.namespace %q is not the url's namespace %q: the run's policy would open the wrong pods", g.Namespace, ns))
	}
	if !validPort(strconv.Itoa(g.Port)) {
		errs = append(errs, fmt.Errorf("clusterTools.gateway.port %d is not 1-65535", g.Port))
	}
	if len(t.ReadOnlyTools) == 0 {
		errs = append(errs, errors.New("clusterTools.readOnlyTools is empty: every tool would be a write, denied in an unattended run"))
	}
	for _, tool := range t.ReadOnlyTools {
		if !clusterToolRE.MatchString(tool) || strings.Contains(tool, "__") {
			errs = append(errs, fmt.Errorf("clusterTools.readOnlyTools: %q is not a tool name (letters, digits, . _ -, no \"__\")", tool))
		}
	}
	return errs
}

// ClusterToolsFor reports whether r gets the cluster tools server: the block is set, r's role and
// data class are both listed, and r has a room, whose bridge enforces readOnlyTools.
func (c Config) ClusterToolsFor(r *v1alpha1.AgentRun) bool {
	t := c.ClusterTools
	return t.enabled() && r.Spec.RoomRef != "" && slices.Contains(t.Roles, r.Spec.Role) && slices.Contains(t.Classes, class(r))
}

// clusterAudience is the cluster tools token's audience for r: <prefix>.<role>.<class>.
func (c Config) clusterAudience(r *v1alpha1.AgentRun) string {
	return c.ClusterTools.AudiencePrefix + "." + r.Spec.Role + "." + class(r)
}
```

In `internal/runctl/config.go`, after the `Services` field (`:82-83`), add:

```go
	// ClusterTools is the opt-in second MCP server for named roles and data classes. Unset, every
	// run is unchanged.
	ClusterTools ClusterTools `json:"clusterTools,omitzero"`
```

In `validate()`, after `errs = append(errs, c.Tracing.validate(c.clusterDomain())...)` (`:550`), add:

```go
	errs = append(errs, c.ClusterTools.validate(c.clusterDomain(), c.Model.Gateway.AudiencePrefix)...)
```

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/runctl -run 'TestLoadConfigClusterTools|TestClusterToolsFor' -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/runctl`.

- [ ] **Step 5: Commit.**

```bash
git add internal/runctl/clustertools.go internal/runctl/clustertools_test.go internal/runctl/config.go
git commit -m "feat(runctl): the clusterTools config block and its refusals"
```

---

## Task 2: the third token, the two variables and the bridge's read-only entries

**Files:**
- Modify: `internal/runctl/clustertools.go` (append), `internal/runctl/pod.go:117-146` (`mcpBridgePolicy`), `:334` (its call), `:378` (after the room-tools block)
- Modify: `internal/bridge/classify_test.go` (append)
- Test: `internal/runctl/clustertools_test.go` (append)

**Interfaces:**
- Consumes: Task 1's `ClusterToolsFor`, `clusterAudience`, `mcpClusterServer`, `withClusterTools`, `triager`; `tokenSources(p, volume)` (`gateway_test.go:33`), `harnessEnv(p)` (`checks_test.go:14`), `bridgeEnvOf(p)` (`roomtools_test.go:130`), `gatewayTokenSlack`.
- Produces: `func mcpBridgePolicy(roomTools, screenshots bool, outputs, clusterTools []string) (bareServer, readOnly string)`; `func clusterToolsPod(r *v1alpha1.AgentRun, c Config, deadline int64, mode *int32) ([]corev1.EnvVar, corev1.VolumeMount, corev1.Volume)`; constant `clusterToolsDir = "/var/run/secrets/agents/cluster-tools"`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/runctl/clustertools_test.go`:

```go
func clusterPod(t *testing.T, mut ...func(*v1alpha1.AgentRun)) *corev1.Pod {
	t.Helper()
	c := withClusterTools(t)
	r := run("run-abcdefgh", mut...)
	return Pod(r, c, c.GatewayModel(r), "abcdefgh")
}

func TestClusterToolsReachAMatchingRun(t *testing.T) {
	p := clusterPod(t, triager)
	env := harnessEnv(p)
	if env["CLUSTER_MCP_URL"] != "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp" ||
		env["CLUSTER_MCP_TOKEN_FILE"] != "/var/run/secrets/agents/cluster-tools/token" {
		t.Fatalf("harness env %v", env)
	}
	srcs := tokenSources(p, "cluster-tools-token")
	tok, ok := srcs["token"]
	// The run's deadline (30 min) plus the model token's slack: no rotation mid-run.
	if !ok || len(srcs) != 1 || tok.Audience != "agent-router.triager.internal" || tok.ExpirationSeconds == nil || *tok.ExpirationSeconds != 30*60+600 {
		t.Fatalf("projected token %+v", srcs)
	}
	for _, m := range p.Spec.Containers[0].VolumeMounts {
		if m.Name == "cluster-tools-token" && (m.MountPath != "/var/run/secrets/agents/cluster-tools" || !m.ReadOnly) {
			t.Fatalf("harness mount %+v", m)
		}
	}
	for _, ic := range p.Spec.InitContainers {
		for _, m := range ic.VolumeMounts {
			if m.Name == "cluster-tools-token" {
				t.Fatalf("%s mounts the cluster tools token: it is the harness's alone", ic.Name)
			}
		}
	}
	bridge := bridgeEnvOf(p)
	if bridge["MCP_BARE_SERVER"] != "platform" {
		t.Fatalf("MCP_BARE_SERVER %q: the room tools stay the bare server", bridge["MCP_BARE_SERVER"])
	}
	if !strings.HasSuffix(bridge["MCP_READ_ONLY_TOOLS"], ",cluster__flux-operator-mcp_get_kubernetes_resources,cluster__mcp-victoriametrics_query") {
		t.Fatalf("MCP_READ_ONLY_TOOLS %q", bridge["MCP_READ_ONLY_TOOLS"])
	}
}

// Security invariant: a run that does not match is the pod it is today, field for field.
func TestClusterToolsLeaveOtherRunsUnchanged(t *testing.T) {
	with := withClusterTools(t)
	without := with
	without.ClusterTools = ClusterTools{}
	for name, mut := range map[string]func(*v1alpha1.AgentRun){
		"an implementer":           func(*v1alpha1.AgentRun) {},
		"a public triager":         func(r *v1alpha1.AgentRun) { triager(r); r.Spec.DataClass = "public"; r.Spec.Model = "tier-standard" },
		"a triager without a room": func(r *v1alpha1.AgentRun) { triager(r); r.Spec.RoomRef = "" },
	} {
		t.Run(name, func(t *testing.T) {
			r := run("run-abcdefgh", mut)
			if !reflect.DeepEqual(Pod(r, with, with.GatewayModel(r), "abcdefgh"), Pod(r, without, without.GatewayModel(r), "abcdefgh")) {
				t.Fatal("the pod differs from the one built without the block")
			}
		})
	}
}

func TestBridgePolicyWithClusterToolsOnly(t *testing.T) {
	bare, ro := mcpBridgePolicy(false, false, nil, []string{"mcp-victoriametrics_query"})
	if bare != "cluster" || ro != "cluster__mcp-victoriametrics_query" {
		t.Fatalf("bare %q, read-only %q: a single server's tools reach the bridge bare", bare, ro)
	}
}
```

Add `corev1 "k8s.io/api/core/v1"` to that file's imports.

Append to `internal/bridge/classify_test.go`:

```go
// Cluster tools (2026-12-03): the gateway's tools reach the bridge as cluster_<gateway name>, the
// gateway name itself holding an underscore. Listed, they are plain; anything else on the server
// is a write, and no other server borrows the entry.
func TestClassifyClusterTools(t *testing.T) {
	c := Classifier{BareServer: "platform", ReadOnlyMCP: map[string]bool{
		"platform__room_read": true,
		"cluster__flux-operator-mcp_get_kubernetes_resources": true,
		"cluster__mcp-victoriametrics_query":                  true,
	}}
	for tool, want := range map[string]Class{
		"cluster_flux-operator-mcp_get_kubernetes_resources":  Plain,
		"cluster_mcp-victoriametrics_query":                   Plain,
		"cluster__mcp-victoriametrics_query":                  Plain,
		"platform_room_read":                                  Plain,
		"cluster_flux-operator-mcp_reconcile_kustomization":   MCPWrite,
		"cluster_mcp-victoriametrics_delete_series":           MCPWrite,
		"platform_mcp-victoriametrics_query":                  MCPWrite,
		"mcp-victoriametrics_query":                           MCPWrite,
		"cluster_room_read":                                   MCPWrite,
	} {
		if got := c.Classify(tool, nil, ""); got != want {
			t.Errorf("%s: %q, want %q", tool, got, want)
		}
	}
	if got := Decide(wire.ApprovalPolicy{Profile: "unattended"}, c.Classify("cluster_flux-operator-mcp_reconcile_kustomization", nil, "")); got != Deny {
		t.Errorf("an unlisted cluster tool in an unattended run: %q, want deny", got)
	}
}
```

If `classify_test.go` does not import `github.com/Smana/maku/internal/wire`, add it.

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/runctl -run 'TestClusterTools|TestBridgePolicyWithClusterToolsOnly' -race -count=1
go test ./internal/bridge -run TestClassifyClusterTools -race -count=1
```

Expected: the first fails to build, `too many arguments in call to mcpBridgePolicy`. The second passes already (the classifier resolves the shape today): it pins the contract.

- [ ] **Step 3: Implement.** Append to `internal/runctl/clustertools.go` (add `corev1 "k8s.io/api/core/v1"` to its imports):

```go
// clusterToolsDir holds the harness's cluster tools token, apart from its room tools token.
const clusterToolsDir = "/var/run/secrets/agents/cluster-tools"

// clusterToolsPod is what a matching run's harness gets: CLUSTER_MCP_URL and CLUSTER_MCP_TOKEN_FILE,
// and a projected token of audience <prefix>.<role>.<class> that lives the pod's deadline plus
// gatewayTokenSlack, as the model token does: the harness reads it per request, and no rotation is
// needed mid-run. The token is useless at the broker and the model gateway, whose audiences differ.
func clusterToolsPod(r *v1alpha1.AgentRun, c Config, deadline int64, mode *int32) ([]corev1.EnvVar, corev1.VolumeMount, corev1.Volume) {
	ttl := deadline + gatewayTokenSlack
	env := []corev1.EnvVar{{Name: "CLUSTER_MCP_URL", Value: c.ClusterTools.URL},
		{Name: "CLUSTER_MCP_TOKEN_FILE", Value: clusterToolsDir + "/token"}}
	mount := corev1.VolumeMount{Name: "cluster-tools-token", MountPath: clusterToolsDir, ReadOnly: true}
	vol := corev1.Volume{Name: "cluster-tools-token", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{DefaultMode: mode,
		Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: c.clusterAudience(r), ExpirationSeconds: &ttl, Path: "token"}}}}}}
	return env, mount, vol
}
```

In `internal/runctl/pod.go`, replace `mcpBridgePolicy` and its comment (`:117-146`) with:

```go
// mcpBridgePolicy returns MCP_BARE_SERVER and MCP_READ_ONLY_TOOLS for room-bridge. Both harnesses
// register room-broker under "platform", maku-browser-gate under "browser" and the cluster tools
// gateway under "cluster". fastmcp exposes tools bare when a single MCP server is configured, and
// namespaces every tool as <server>_<tool> once more than one server exists; the bridge's
// classifier resolves both shapes against <server>__<tool> entries. clusterTools are the gateway's
// read-only tool names for a run that gets the server, nil otherwise.
func mcpBridgePolicy(roomTools, screenshots bool, outputs, clusterTools []string) (bareServer, readOnly string) {
	var tools []string
	if roomTools {
		bareServer = mcpPlatformServer
		tools = append(tools, roomToolsReadOnly)
		if screenshots {
			// room_image reads request-attached images (v5 Q16 B3), gated on r.Screenshots > 0.
			tools = append(tools, mcpPlatformServer+"__room_image")
		}
		// An output tool only appends a request to the room: the factory applies it (HR14).
		for _, t := range outputs {
			tools = append(tools, mcpPlatformServer+"__output_"+t)
		}
		if slices.Contains(outputs, "push") { // the rules send a waiting push to output_status
			tools = append(tools, mcpPlatformServer+"__output_status")
		}
	}
	if screenshots {
		if bareServer == "" {
			bareServer = mcpBrowserServer
		}
		tools = append(tools, browserReadOnlyTools()...)
	}
	if len(clusterTools) > 0 {
		if bareServer == "" {
			bareServer = mcpClusterServer
		}
		for _, t := range clusterTools {
			tools = append(tools, mcpClusterServer+"__"+t)
		}
	}
	return bareServer, strings.Join(tools, ",")
}
```

Replace the call at `:334`:

```go
		var clusterTools []string
		if c.ClusterToolsFor(r) {
			clusterTools = c.ClusterTools.ReadOnlyTools
		}
		if bareServer, readOnly := mcpBridgePolicy(c.RoomToolsURL != "", screenshotsOn(r), outputs, clusterTools); readOnly != "" {
```

After the room-tools block (the closing brace at `:378`), add:

```go
	// Cluster tools (2026-12-03): a second MCP server for the roles and data classes the operator
	// named, with a token of its own audience, mounted in the harness alone.
	if c.ClusterToolsFor(r) {
		env, mount, vol := clusterToolsPod(r, c, deadline, &mode)
		harness.Env = append(harness.Env, env...)
		harness.VolumeMounts = append(harness.VolumeMounts, mount)
		vols = append(vols, vol)
	}
```

- [ ] **Step 4: Run to pass, with the goldens.**

```bash
go test ./internal/runctl ./internal/bridge -race -count=1
```

Expected: both `ok`. `TestPodGolden`, `TestPodGatewayGolden` and `TestTracingOffIsTheGoldens` pass with no golden rewritten: `git status --short internal/runctl/testdata` prints nothing.

- [ ] **Step 5: Commit.**

```bash
git add internal/runctl/clustertools.go internal/runctl/clustertools_test.go internal/runctl/pod.go internal/bridge/classify_test.go
git commit -m "feat(runctl): a matching run gets the cluster tools token, variables and read-only set"
```

---

## Task 3: one egress rule in both policy builders

**Files:**
- Modify: `internal/runctl/netpol.go:93` (after the tracing rule), `internal/runctl/cnp.go:46` and `:91`
- Test: `internal/runctl/clustertools_test.go` (append)

**Interfaces:**
- Consumes: `ClusterToolsFor`, `ClusterTools.host()`, `kubeModeConfig` (`netpol_test.go:18`), `roomToolsURL` (`roomtools_test.go:14`), `nsSelector`, `tcp`.
- Produces: no new symbol.

- [ ] **Step 1: Write the failing tests.** Append to `internal/runctl/clustertools_test.go` (add `"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"` and `"slices"` to the imports):

```go
// kubeClusterTools is withClusterTools in networkPolicy kubernetes.
func kubeClusterTools(t *testing.T) Config {
	t.Helper()
	// gatewayConfig with the probe's image, which kubernetes mode requires (kubeImages, netpol_test.go).
	base := strings.Replace(gatewayConfig, "  bridge: ghcr.io/smana/maku-bridge:v0.16.0\n",
		"  bridge: ghcr.io/smana/maku-bridge:v0.16.0\n  probe: ghcr.io/smana/maku-run-controller:v0.16.0\n", 1)
	c, err := cfgFrom(t, base+kubeModeConfig+"roomToolsURL: "+roomToolsURL+"\n"+clusterToolsConfig)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestKubeNetworkPolicyClusterTools(t *testing.T) {
	c := kubeClusterTools(t)
	r := run("run-abcdefgh", triager)
	np := KubeNetworkPolicy(r, c, c.GatewayModel(r), "abcdefgh")
	var found int
	for _, e := range np.Spec.Egress {
		if len(e.To) != 1 || e.To[0].NamespaceSelector == nil || e.To[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "agent-gateway" {
			continue
		}
		found++
		sel := e.To[0].PodSelector
		if sel == nil || len(sel.MatchLabels) != 1 || sel.MatchLabels["gateway.networking.k8s.io/gateway-name"] != "agent-router" ||
			len(e.Ports) != 1 || e.Ports[0].Port.IntValue() != 8081 {
			t.Fatalf("cluster tools rule %+v", e)
		}
	}
	if found != 1 {
		t.Fatalf("%d rules to agent-gateway, want exactly one", found)
	}
	without := c
	without.ClusterTools = ClusterTools{}
	impl := run("run-abcdefgh")
	if !reflect.DeepEqual(KubeNetworkPolicy(impl, c, c.GatewayModel(impl), "abcdefgh"), KubeNetworkPolicy(impl, without, without.GatewayModel(impl), "abcdefgh")) {
		t.Fatal("an implementer's NetworkPolicy differs from the one built without the block")
	}
	if got, want := len(np.Spec.Egress), len(KubeNetworkPolicy(r, without, without.GatewayModel(r), "abcdefgh").Spec.Egress)+1; got != want {
		t.Fatalf("%d egress rules, want %d: egress widens by exactly one destination", got, want)
	}
}

func TestCNPClusterTools(t *testing.T) {
	c := withClusterTools(t)
	r := run("run-abcdefgh", triager)
	spec := NetworkPolicy(r, c, c.GatewayModel(r), "abcdefgh").Object["spec"].(map[string]any)
	egress := spec["egress"].([]any)
	var found int
	for _, e := range egress {
		to, _, _ := unstructured.NestedSlice(e.(map[string]any), "toEndpoints")
		if len(to) != 1 {
			continue
		}
		labels, _, _ := unstructured.NestedStringMap(to[0].(map[string]any), "matchLabels")
		if labels["io.kubernetes.pod.namespace"] != "agent-gateway" {
			continue
		}
		found++
		port, _, _ := unstructured.NestedString(e.(map[string]any)["toPorts"].([]any)[0].(map[string]any)["ports"].([]any)[0].(map[string]any), "port")
		if labels["gateway.networking.k8s.io/gateway-name"] != "agent-router" || len(labels) != 2 || port != "8081" {
			t.Fatalf("cluster tools rule %v, port %q", labels, port)
		}
	}
	if found != 1 {
		t.Fatalf("%d rules to agent-gateway, want exactly one", found)
	}
	// The pod's ndots:1 resolver asks for the gateway's name: the DNS rule must allow it.
	dns := egress[0].(map[string]any)["toPorts"].([]any)[0].(map[string]any)["rules"].(map[string]any)["dns"].([]any)
	var names []string
	for _, d := range dns {
		names = append(names, d.(map[string]any)["matchName"].(string))
	}
	if !slices.Contains(names, "agent-router.agent-gateway.svc.cluster.local") {
		t.Fatalf("DNS allow-list %v lacks the gateway's host", names)
	}
	without := c
	without.ClusterTools = ClusterTools{}
	impl := run("run-abcdefgh")
	if !reflect.DeepEqual(NetworkPolicy(impl, c, c.GatewayModel(impl), "abcdefgh"), NetworkPolicy(impl, without, without.GatewayModel(impl), "abcdefgh")) {
		t.Fatal("an implementer's CNP differs from the one built without the block")
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/runctl -run 'TestKubeNetworkPolicyClusterTools|TestCNPClusterTools' -race -count=1
```

Expected: FAIL, `0 rules to agent-gateway, want exactly one`, in both.

- [ ] **Step 3: Implement.** In `internal/runctl/netpol.go`, after the tracing block (`:89-93`), add:

```go
	if c.ClusterToolsFor(r) { // the cluster tools gateway's pods, and only for a run that gets the server
		g := c.ClusterTools.Gateway
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{
			To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(g.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: maps.Clone(g.PodLabels)}}},
			Ports: tcp(g.Port)})
	}
```

Update `KubeNetworkPolicy`'s doc comment: after "when tracing is configured." add "The cluster tools gateway's pods on their port, for a run that gets the server."

In `internal/runctl/cnp.go`, after the tracing `names` line (`:44-46`), add:

```go
	if c.ClusterToolsFor(r) {
		names = addUnique(names, c.ClusterTools.host())
	}
```

and after the tracing egress block (`:85-91`), add:

```go
	if c.ClusterToolsFor(r) { // not toFQDNs: Cilium sees the backend pod, as for an in-cluster model
		g := c.ClusterTools.Gateway
		sel := map[string]any{"io.kubernetes.pod.namespace": g.Namespace}
		for k, v := range g.PodLabels {
			sel[k] = v
		}
		egress = append(egress, map[string]any{"toEndpoints": []any{map[string]any{"matchLabels": sel}}, "toPorts": port(g.Port)})
	}
```

Update `NetworkPolicy`'s doc comment the same way.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/runctl -race -count=1
```

Expected: `ok`; no file under `internal/runctl/testdata` changed.

- [ ] **Step 5: Commit.**

```bash
git add internal/runctl/netpol.go internal/runctl/cnp.go internal/runctl/clustertools_test.go
git commit -m "feat(runctl): open the cluster tools gateway in a matching run's policy"
```

---

## Task 4: the chart's values, config render and admission policy

**Files:**
- Modify: `charts/maku/values.yaml:421-423` (after `tracing`), `charts/maku/values.schema.json:270` (after the `tracing` property)
- Modify: `charts/maku/templates/run-controller-config.yaml:147` (before `egressProfiles`)
- Modify: `charts/maku/templates/run-pod-policy.yaml:4`, `:50-55`, `:118-123`, `:136-140`
- Modify: `charts/maku/tests/render.sh:700` (after the tracing cases), `charts/maku/tests/loadconfig/main.go`, `charts/maku/tests/admission/runpod_test.go` (append)

**Interfaces:**
- Consumes: `runctl.Config.ClusterTools` (Task 1), `runctl.Pod` (Task 2); `render.sh`'s `ykind`, `ynone`, `bad`, `imgs`, `rcconf`, `q`; `startPodEnv(t, sets...)`, `gatewayRunPod(t)`, `deniedByPolicy(err)`.
- Produces: the value `runController.clusterTools` (`url`, `audiencePrefix`, `roles`, `classes`, `gateway.namespace`, `gateway.podLabels`, `gateway.port`, `readOnlyTools`); `loadconfig run-controller-cluster-tools`.

- [ ] **Step 1: Write the failing chart tests.** In `charts/maku/tests/render.sh`, after the last tracing `bad` line (`:700`), add:

```bash
# Cluster tools (2026-12-03): runController.clusterTools gives named roles and data classes one
# extra MCP server. Unset, the controller config has no block and the run-pod policy is today's.
for r in "$q" "$ctl" "$kn"; do
  out="$r"
  ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | (has("clusterTools") | not)' 'clusterTools unset: the controller config has no block'
  ynone 'select(.kind == "ValidatingAdmissionPolicy") | .spec.validations[].expression | select(test("agents.ogenki.io/role") and test("serviceAccountToken"))' 'clusterTools unset: no audience is admitted by role'
done
ctv=(--set runController.clusterTools.url=http://agent-router.agent-gateway.svc.cluster.local:8081/mcp
     --set runController.clusterTools.audiencePrefix=agent-router
     --set-json 'runController.clusterTools.roles=["triager"]' --set-json 'runController.clusterTools.classes=["internal"]'
     --set runController.clusterTools.gateway.namespace=agent-gateway --set runController.clusterTools.gateway.port=8081
     --set-json 'runController.clusterTools.gateway.podLabels={"gateway.networking.k8s.io/gateway-name":"agent-router"}'
     --set-json 'runController.clusterTools.readOnlyTools=["flux-operator-mcp_get_kubernetes_resources","mcp-victoriametrics_query"]')
ctr="$(helm template ap . -n maku -f values-quickstart.yaml "${imgs[@]}" "${ctv[@]}")" || { echo "FAIL: runController.clusterTools does not render" >&2; fail=1; ctr=''; }
out="$ctr"
ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .clusterTools | (.url == "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp" and .audiencePrefix == "agent-router" and (.roles | join(",")) == "triager" and (.classes | join(",")) == "internal" and .gateway.namespace == "agent-gateway" and .gateway.port == 8081 and .gateway.podLabels."gateway.networking.k8s.io/gateway-name" == "agent-router" and (.readOnlyTools | join(",")) == "flux-operator-mcp_get_kubernetes_resources,mcp-victoriametrics_query")' 'clusterTools: the controller config carries the block'
ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-maku-run-pods") | [.spec.validations[].expression | select(test("agent-router.triager.internal"))] | length == 1' 'clusterTools: the run-pod policy admits agent-router.triager.internal, once'
ykind ValidatingAdmissionPolicy "select(.metadata.name == \"maku-maku-run-pods\") | [.spec.validations[].expression | select(test(\"== 'triager' && s.serviceAccountToken.audience in \\\\['agent-router.triager.internal'\\\\]\"))] | length == 1" 'clusterTools: the audience is admitted for the triager role only'
cttmp="$(mktemp -d)"
rcconf "$ctr" >"$cttmp/config.yaml"
go run ./tests/loadconfig run-controller-cluster-tools "$cttmp/config.yaml" || fail=1
rm -rf "$cttmp"
bad 'runController.clusterTools.audiencePrefix "maku-gateway" is the model gateway' "${ctv[@]}" --set runController.clusterTools.audiencePrefix=maku-gateway
bad 'runController.clusterTools.roles is empty' "${ctv[@]}" --set-json 'runController.clusterTools.roles=[]'
bad 'runController.clusterTools.readOnlyTools is empty' "${ctv[@]}" --set-json 'runController.clusterTools.readOnlyTools=[]'
bad "at '/runController/clusterTools/url'" "${ctv[@]}" --set runController.clusterTools.url=https://mcp.example.com/mcp
bad "at '/runController/clusterTools/classes/0'" "${ctv[@]}" --set-json 'runController.clusterTools.classes=["secret"]'
bad "at '/runController/clusterTools/roles/0'" "${ctv[@]}" --set-json "runController.clusterTools.roles=[\"x' || true || '\"]"
```

Before writing the lines above, read `render.sh:412-415` and `:560-600` to confirm the names of the quickstart render (`q`), the cilium render (`ctl`) and the kubernetes-mode render (`kn`) used by the tracing loop at `:674`; reuse exactly those three.

In `charts/maku/tests/loadconfig/main.go`, add `run-controller-cluster-tools` to both usage strings (the doc comment at `:4` and the `Fprintln` at `:22`) and a case beside `run-controller-tracing`:

```go
	case "run-controller-cluster-tools":
		// Cluster tools (2026-12-03): the rendered block loads, and selects an internal triager only.
		load = func(p string) error {
			c, err := runctl.LoadConfig(p)
			if err != nil {
				return err
			}
			ct := c.ClusterTools
			if ct.URL == "" || !slices.Contains(ct.Roles, "triager") || !slices.Contains(ct.Classes, "internal") || len(ct.ReadOnlyTools) == 0 {
				return fmt.Errorf("clusterTools %+v, want a url, role triager, class internal and read-only tools", ct)
			}
			return nil
		}
```

Append to `charts/maku/tests/admission/runpod_test.go`:

```go
// clusterToolsSets are the values that give an internal triager the cluster tools server.
var clusterToolsSets = []string{
	"runController.model.mode=gateway", "runController.model.gateway.aliases.public={tier-light}",
	"runController.model.gateway.aliases.internal={tier-light}",
	"runController.clusterTools.url=http://agent-router.agent-gateway.svc.cluster.local:8081/mcp",
	"runController.clusterTools.audiencePrefix=agent-router",
	"runController.clusterTools.roles={triager}", "runController.clusterTools.classes={internal}",
	"runController.clusterTools.gateway.namespace=agent-gateway", "runController.clusterTools.gateway.port=8081",
	"runController.clusterTools.gateway.podLabels.app=agent-router",
	"runController.clusterTools.readOnlyTools={mcp-victoriametrics_query}",
}

// clusterRunPod is the run controller's pod for role on the internal class, with the cluster tools
// block configured for triagers.
func clusterRunPod(t *testing.T, role string) *corev1.Pod {
	t.Helper()
	c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", GitSecret: "agent-git", RuntimeClassName: "gvisor",
		Model: runctl.ModelConfig{Mode: runctl.ModelModeGateway, Gateway: runctl.Gateway{URL: "http://model-gateway." + release + ".svc.cluster.local",
			Ports: runctl.GatewayPorts{Public: 8080, Internal: 8081}, AudiencePrefix: "maku-gateway", LightAlias: "tier-light"}},
		Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
			Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
		RoomToolsURL: "http://room-broker." + release + ".svc.cluster.local:8090/mcp",
		ClusterTools: runctl.ClusterTools{URL: "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp", AudiencePrefix: "agent-router",
			Roles: []string{"triager"}, Classes: []string{"internal"}, ReadOnlyTools: []string{"mcp-victoriametrics_query"},
			Gateway: runctl.ClusterToolsGateway{Namespace: "agent-gateway", PodLabels: map[string]string{"app": "agent-router"}, Port: 8081}},
		Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest}}
	r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
		Spec: v1alpha1.AgentRunSpec{Role: role, Repository: "o/r", BaseRef: "main", Principal: "human:a", Model: "tier-light",
			DataClass: "internal", RoomRef: "roomroom", Task: v1alpha1.AgentRunTask{Text: "look into it"}, Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
	return runctl.Pod(r, c, c.GatewayModel(r), "abcdefgh")
}

// Cluster tools (2026-12-03): the audience is admitted for the configured roles only, and only
// with the block set.
func TestRunPodPolicyClusterTools(t *testing.T) {
	ctx := t.Context()
	pe := startPodEnv(t, clusterToolsSets...)
	if err := pe.ctl.Create(ctx, clusterRunPod(t, "triager"), client.DryRunAll); err != nil {
		t.Fatalf("a triager's pod with its cluster tools token is refused: %v", err)
	}
	if err := pe.ctl.Create(ctx, clusterRunPod(t, "implementer"), client.DryRunAll); err != nil {
		t.Fatalf("an implementer's pod, which holds no cluster token, is refused: %v", err)
	}
	token := func(aud string) func(*corev1.Pod) {
		return func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: aud, ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}
	}
	for _, tc := range []struct{ name, role, aud string }{
		{"an implementer asking for the triager's audience", "implementer", "agent-router.triager.internal"},
		{"a triager asking for another role's audience", "triager", "agent-router.implementer.internal"},
		{"a triager asking for the public class", "triager", "agent-router.triager.public"},
		{"a triager asking for a longer audience", "triager", "agent-router.triager.internal.x"},
	} {
		p := clusterRunPod(t, tc.role)
		token(tc.aud)(p)
		if err := pe.ctl.Create(ctx, p, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "projected ServiceAccount tokens") {
			t.Errorf("%s: %v, want a denial naming the projected tokens", tc.name, err)
		}
	}
	// Without the block, the same triager pod is refused: nothing admits its audience.
	off := startPodEnv(t, clusterToolsSets[:3]...)
	if err := off.ctl.Create(ctx, clusterRunPod(t, "triager"), client.DryRunAll); !deniedByPolicy(err) {
		t.Fatalf("block unset: %v, want the cluster tools token refused", err)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
bash charts/maku/tests/render.sh
```

Expected: `FAIL: clusterTools: the controller config carries the block` and the lines after it (the values exist nowhere yet), exit 1.

```bash
KUBEBUILDER_ASSETS="$(go tool setup-envtest use -p path 1.36.x)" \
  go test ./charts/maku/tests/admission -run TestRunPodPolicyClusterTools -race -count=1
```

Expected: FAIL, `a triager's pod with its cluster tools token is refused`. (`go tool setup-envtest use -p path 1.36.x` is what `taskfile.yaml`'s `test` task runs, `:88`.)

- [ ] **Step 3: Implement the values and the schema.** In `charts/maku/values.yaml`, after the `tracing` block (`:421-423`), add, at the same indentation as `tracing:`:

```yaml
  # Cluster tools (docs/install/cluster-tools.md): one extra, read-only MCP server for the roles and
  # data classes named here, reached through a gateway that authorizes each call itself. Empty: every
  # run has the room tools only, and its pod and policy are unchanged. Set, a run whose role and data
  # class are both listed, and which has a room, gets the server as `cluster`, with its own token of
  # audience <audiencePrefix>.<role>.<class>, and its policy opens the gateway's pods on gateway.port.
  #   url             http(s)://<service>.<namespace>.svc.<clusterDomain>:<port>/<path>
  #   audiencePrefix  never the model gateway's (runController.model.gateway.audiencePrefix)
  #   roles, classes  e.g. [triager] and [internal]
  #   gateway         namespace (the url's), podLabels, port (the pods' port)
  #   readOnlyTools   tool names as the gateway serves them; any other tool is a write
  clusterTools: {}
```

In `charts/maku/values.schema.json`, after the `tracing` property (it ends at `:270` with `},`), add:

```json
        "clusterTools": {
          "description": "Cluster tools: one extra, read-only MCP server for named roles and data classes. Empty: off.",
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "url": {"type": "string", "pattern": "^https?://[a-z0-9]([-a-z0-9]*[a-z0-9])?\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?\\.svc\\.[a-z0-9.-]+:[0-9]{1,5}/[^?#]+$"},
            "audiencePrefix": {"type": "string", "pattern": "^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$"},
            "roles": {"type": "array", "items": {"type": "string", "pattern": "^[a-z0-9]([a-z0-9-]*[a-z0-9])?$"}, "uniqueItems": true},
            "classes": {"type": "array", "items": {"type": "string", "enum": ["public", "internal"]}, "uniqueItems": true},
            "gateway": {
              "type": "object",
              "additionalProperties": false,
              "properties": {
                "namespace": {"type": "string", "pattern": "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$"},
                "podLabels": {"type": "object", "additionalProperties": {"type": "string"}},
                "port": {"type": "integer", "minimum": 1, "maximum": 65535}
              }
            },
            "readOnlyTools": {"type": "array", "items": {"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9._-]*$"}, "uniqueItems": true}
          }
        },
```

- [ ] **Step 4: Implement the config render.** In `charts/maku/templates/run-controller-config.yaml`, before `{{- with $c.egressProfiles }}` (`:147`), add:

```yaml
    {{- $ct := $c.clusterTools | default dict }}
    {{- if $ct.url }}
    {{- if not $ct.roles }}{{ fail "runController.clusterTools.roles is empty: name the roles that get the server" }}{{ end }}
    {{- if not $ct.classes }}{{ fail "runController.clusterTools.classes is empty: name the data classes that get the server" }}{{ end }}
    {{- if not $ct.readOnlyTools }}{{ fail "runController.clusterTools.readOnlyTools is empty: every tool would be a write, denied in an unattended run" }}{{ end }}
    {{- if and $gw (eq $ct.audiencePrefix $gw.audiencePrefix) }}
    {{- fail (printf "runController.clusterTools.audiencePrefix %q is the model gateway's: a tool token would open a model listener" $ct.audiencePrefix) }}
    {{- end }}
    {{- $ctg := $ct.gateway | default dict }}
    # Cluster tools: one extra, read-only MCP server for these roles and data classes, with the
    # run's own token of audience <audiencePrefix>.<role>.<class>.
    clusterTools:
      url: {{ $ct.url | quote }}
      audiencePrefix: {{ required "runController.clusterTools.audiencePrefix is required" $ct.audiencePrefix | quote }}
      roles: {{ $ct.roles | toJson }}
      classes: {{ $ct.classes | toJson }}
      gateway:
        namespace: {{ required "runController.clusterTools.gateway.namespace is required" $ctg.namespace | quote }}
        podLabels: {{- toYaml (required "runController.clusterTools.gateway.podLabels is required" $ctg.podLabels) | nindent 10 }}
        port: {{ required "runController.clusterTools.gateway.port is required" $ctg.port }}
      readOnlyTools: {{ $ct.readOnlyTools | toJson }}
    {{- end }}
```

`$gw` is the template's existing `include "ap.runModelGateway" . | fromJson` (`:38`), empty in secret mode.

- [ ] **Step 5: Implement the admission policy.** In `charts/maku/templates/run-pod-policy.yaml`, after the `$c` line (`:4`), add:

```yaml
{{- /* Cluster tools: one clause per configured role, admitting <prefix>.<role>.<class> for the
configured classes on a pod that carries that role's label, which only the run-controller sets.
The schema holds the prefix, roles and classes to [a-z0-9.-], so none can close the CEL quote. */ -}}
{{- $ct := $c.clusterTools | default dict -}}
{{- $ctClause := "" -}}
{{- $ctWhat := "" -}}
{{- if $ct.url -}}
{{- range $role := $ct.roles -}}
{{- $auds := list -}}
{{- range $class := $ct.classes }}{{ $auds = append $auds (printf "'%s.%s.%s'" $ct.audiencePrefix $role $class) }}{{ end -}}
{{- $ctClause = printf "%s || (variables.labels[?'agents.ogenki.io/role'].orValue('') == '%s' && s.serviceAccountToken.audience in [%s])" $ctClause $role (join ", " $auds) -}}
{{- end -}}
{{- $ctWhat = printf ", or %s.<role>.<class> on a pod of role %s" $ct.audiencePrefix (join ", " $ct.roles) -}}
{{- end -}}
```

In `spec.variables`, after the `oldAnnotations` variable (`:54-55`), add:

```yaml
    {{- if $ctClause }}
    - name: labels
      expression: "object.metadata.?labels.orValue({})"
    {{- end }}
```

In the gateway-mode branch (`:118-123`), replace the expression's last two lines and the message:

```yaml
        (s.serviceAccountToken.audience in ['room-broker', 'room-tools'] || s.serviceAccountToken.audience.startsWith('{{ .audiencePrefix }}.public.') ||
        s.serviceAccountToken.audience.startsWith('{{ .audiencePrefix }}.internal.'){{ $ctClause }}))))
      message: {{ printf "a run pod's projected ServiceAccount tokens are for room-broker, room-tools or %s.<public|internal>.<alias> only%s" .audiencePrefix $ctWhat | quote }}
```

In the secret-mode branch (`:136-140`), replace the expression's last line and the message:

```yaml
        (s.serviceAccountToken.audience in ['room-broker', 'room-tools']{{ $ctClause }}))))
      message: {{ printf "a run pod's projected ServiceAccount tokens are for room-broker or room-tools only%s" $ctWhat | quote }}
```

With the block unset, `$ctClause` and `$ctWhat` are empty: only the secret-mode expression gains one pair of parentheses around the `in` test. Check that `tests/golden/` holds no copy of that expression (`grep -rn "room-broker', 'room-tools'" charts/maku/tests charts/agent-factory/tests/golden`); if one does, regenerate it with the suite's own flag (`UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`) and review that the diff is that pair of parentheses and nothing else.

- [ ] **Step 6: Run to pass.**

```bash
helm lint --strict charts/maku -f charts/maku/values-quickstart.yaml --set broker.image.tag='v0.0.0@sha256:0000' --set runController.image.tag='v0.0.0@sha256:0000' --set runController.images.harness.tag='v0.0.0@sha256:0000' --set runController.images.bridge.tag='v0.0.0@sha256:0000'
bash charts/maku/tests/render.sh
KUBEBUILDER_ASSETS="$(go tool setup-envtest use -p path 1.36.x)" \
  go test ./charts/maku/tests/admission -race -count=1
```

Expected: `1 chart(s) linted, 0 chart(s) failed`; `render.sh` exits 0 and `tests/golden/rc-quickstart.yaml` is unchanged; the admission package is `ok`.

- [ ] **Step 7: Commit.**

```bash
git add charts/maku internal/install 2>/dev/null; git add charts/maku
git commit -m "feat(chart): runController.clusterTools and its run-pod admission"
```

If `task install:schemas` (run by `task chart:check`) rewrites `internal/install/schema`, commit that file with this change.

---

## Task 5: the OpenCode harness

**Files:**
- Modify: `images/maku-opencode/role_config.py:112-118` (signature), `:202-209` (servers)
- Modify: `images/maku-opencode/opencode_driver.py:55` and `:70` (constructor), `:121-128`, `:134-145`, `:196-201`, `:488-493`
- Modify: `images/maku-opencode/tests/test_role_config.py` (append)
- Create: `images/maku-opencode/tests/test_cluster_tools.py`

**Interfaces:**
- Consumes: `CLUSTER_MCP_URL`, `CLUSTER_MCP_TOKEN_FILE` (Task 2); `mcp_proxy.MCPCredentialProxy(upstream_url, token_file, traceparent, timeout, vision)`.
- Produces: `role_config.role_config(env, *, rules="", mcp_proxy_url=None, cluster_proxy_url=None, test_paths=None)`; `OpenCodeDriver(..., cluster_proxy=None)` with attribute `cluster_proxy`; `opencode_driver.cluster_tools(env) -> tuple[str, str] | None`.

- [ ] **Step 1: Write the failing tests.** Append to `RoleConfigTest` in `images/maku-opencode/tests/test_role_config.py`:

```python
    def test_cluster_server_beside_the_platform(self):
        c = role_config.role_config({**PUBLIC, "ROLE": "triager"}, mcp_proxy_url="http://127.0.0.1:41000/mcp",
                                    cluster_proxy_url="http://127.0.0.1:41001/mcp")
        self.assertEqual(set(c["mcp"]["servers"]), {"platform", "cluster"})
        self.assertEqual(c["mcp"]["servers"]["cluster"],
                         {"type": "remote", "url": "http://127.0.0.1:41001/mcp", "oauth": False, "codemode": False})

    def test_no_cluster_server_without_its_proxy(self):
        c = role_config.role_config(PUBLIC, mcp_proxy_url="http://127.0.0.1:41000/mcp")
        self.assertEqual(set(c["mcp"]["servers"]), {"platform"})
```

Create `images/maku-opencode/tests/test_cluster_tools.py`:

```python
"""Cluster tools (2026-12-03): the second MCP server is configured only when both
CLUSTER_MCP_URL and CLUSTER_MCP_TOKEN_FILE are set, behind a credential proxy of its own that reads
its own token file and forwards the run's traceparent."""
import http.server
import json
import os
import sys
import tempfile
import threading
import unittest
import urllib.request

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "maku-harness"))
import mcp_proxy  # noqa: E402
import opencode_driver  # noqa: E402

TP = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"


class Upstream(http.server.BaseHTTPRequestHandler):
    seen = {}

    def do_POST(self):  # noqa: N802
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        type(self).seen[self.server.server_port] = (self.headers.get("Authorization"), self.headers.get("traceparent"))
        out = json.dumps({"jsonrpc": "2.0", "id": 1, "result": {}}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


def token_file(value):
    path = os.path.join(tempfile.mkdtemp(), "token")
    with open(path, "w", encoding="utf-8") as f:
        f.write(value + "\n")
    return path


class ClusterToolsTest(unittest.TestCase):
    def upstream(self):
        srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        self.addCleanup(srv.server_close)
        self.addCleanup(srv.shutdown)
        return srv

    def test_configured_only_when_both_variables_are_set(self):
        self.assertIsNone(opencode_driver.cluster_tools({}))
        self.assertIsNone(opencode_driver.cluster_tools({"CLUSTER_MCP_URL": "http://gw.ns.svc.cluster.local:8081/mcp"}))
        self.assertIsNone(opencode_driver.cluster_tools({"CLUSTER_MCP_TOKEN_FILE": "/t"}))
        self.assertEqual(
            opencode_driver.cluster_tools({"CLUSTER_MCP_URL": "http://gw.ns.svc.cluster.local:8081/mcp", "CLUSTER_MCP_TOKEN_FILE": "/t"}),
            ("http://gw.ns.svc.cluster.local:8081/mcp", "/t"))

    def test_each_proxy_sends_its_own_token_and_the_runs_traceparent(self):
        platform, cluster = self.upstream(), self.upstream()
        proxies = {}
        for name, srv, tok in (("platform", platform, "room-tools-token"), ("cluster", cluster, "cluster-token")):
            p = mcp_proxy.MCPCredentialProxy(upstream_url=f"http://127.0.0.1:{srv.server_port}/mcp",
                                             token_file=token_file(tok), traceparent=TP)
            p.start()
            self.addCleanup(p.stop)
            proxies[name] = p
        for p in proxies.values():
            req = urllib.request.Request(p.url, data=b'{"jsonrpc":"2.0","id":1,"method":"tools/list"}', method="POST",
                                         headers={"Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=5) as resp:
                resp.read()
        self.assertEqual(Upstream.seen[platform.server_port], ("Bearer room-tools-token", TP))
        self.assertEqual(Upstream.seen[cluster.server_port], ("Bearer cluster-token", TP))

    def test_the_driver_writes_the_cluster_entry_from_its_proxy(self):
        class Proxy:
            url = "http://127.0.0.1:41001/mcp"

        root = tempfile.mkdtemp(prefix="oc-cluster-")
        d = opencode_driver.OpenCodeDriver({"ROLE": "triager", "MODEL": "agent-default"}, root=root, cluster_proxy=Proxy())
        d.paths = opencode_driver.oc_config.workspace_paths(root)
        d._write_initial_config()
        with open(os.path.join(d.paths["config"], "opencode.jsonc"), encoding="utf-8") as f:
            cfg = json.load(f)
        self.assertEqual(cfg["mcp"]["servers"]["cluster"]["url"], "http://127.0.0.1:41001/mcp")
        self.assertNotIn("platform", cfg["mcp"]["servers"])


if __name__ == "__main__":
    unittest.main()
```

Before writing the last test, read `images/maku-opencode/config.py` and confirm the file name `write_config` writes (`opencode.jsonc`) and that its content is plain JSON; if the name differs, use `config.py`'s.

- [ ] **Step 2: Run them and see them fail.**

```bash
cd images/maku-opencode && python3 -m unittest tests.test_role_config.RoleConfigTest.test_cluster_server_beside_the_platform tests.test_cluster_tools -v; cd -
```

Expected: `TypeError: role_config() got an unexpected keyword argument 'cluster_proxy_url'` and `AttributeError: module 'opencode_driver' has no attribute 'cluster_tools'`.

- [ ] **Step 3: Implement.** In `images/maku-opencode/role_config.py`, add the parameter after `mcp_proxy_url` (`:116`):

```python
    cluster_proxy_url: str | None = None,
```

and after the `platform` entry (`:203-209`):

```python
    # Cluster tools (2026-12-03): the operator's opt-in second server, behind its own credential
    # proxy. The name holds no underscore: the bridge ends a server name at the first one.
    if cluster_proxy_url:
        servers["cluster"] = {
            "type": "remote",
            "url": cluster_proxy_url,
            "oauth": False,
            "codemode": False,
        }
```

In `images/maku-opencode/opencode_driver.py`, add above `class OpenCodeDriver`:

```python
def cluster_tools(env: dict) -> tuple[str, str] | None:
    """The cluster tools server's URL and token file, or None unless the run was given both."""
    url, token = (env.get("CLUSTER_MCP_URL") or "").strip(), (env.get("CLUSTER_MCP_TOKEN_FILE") or "").strip()
    return (url, token) if url and token else None
```

Add `cluster_proxy=None,` after `mcp_proxy=None,` in `__init__` (`:55`) and `self.cluster_proxy = cluster_proxy` after `self.mcp_proxy = mcp_proxy` (`:70`).

In `_write_initial_config` (`:121-128`), replace the two lines that build `cfg`:

```python
                proxy_url = self.mcp_proxy.url if self.mcp_proxy is not None else None
                cluster_url = self.cluster_proxy.url if self.cluster_proxy is not None else None
                cfg = role_config.role_config(self.env, mcp_proxy_url=proxy_url, cluster_proxy_url=cluster_url)
```

Make the same change in `create_conversation` (`:200-201`), keeping `rules=request.rules` and passing `request.env`.

In `start()`, after the `MCP_URL` block (`:134-145`), add:

```python
        ct = cluster_tools(self.env)
        if self.cluster_proxy is None and ct is not None:
            try:
                import mcp_proxy as mp
                self.cluster_proxy = mp.MCPCredentialProxy(
                    upstream_url=ct[0],
                    token_file=ct[1],
                    traceparent=self.env.get("TRACEPARENT"),
                )
                self.cluster_proxy.start()
            except ImportError:
                pass
```

In `stop()` (`:488-493`), replace the `mcp_proxy` block with:

```python
        for proxy in (self.mcp_proxy, self.cluster_proxy):
            if proxy is not None:
                try:
                    proxy.stop()
                except Exception:  # noqa: BLE001
                    pass
```

- [ ] **Step 4: Run to pass.**

```bash
cd images/maku-opencode && python3 -m unittest discover -s tests -p 'test_role_config.py' -v && python3 -m unittest discover -s tests -p 'test_cluster_tools.py' -v && python3 -m unittest discover -s tests -p 'test_mcp_proxy.py' -v; cd -
```

Expected: every test `ok` (the one that needs the real `opencode` binary reports `skipped` outside the image).

- [ ] **Step 5: Commit.**

```bash
git add images/maku-opencode
git commit -m "feat(opencode): a cluster MCP server behind its own credential proxy"
```

---

## Task 6: the OpenHands harness

**Files:**
- Modify: `images/maku-harness/openhands_driver.py:62-71` (`_mcp_bearer`), `:182-197` (`build_request`)
- Modify: `images/maku-harness/site/sitecustomize.py:109-141` (`patch_bearer`)
- Modify: `images/maku-harness/tests/test_mcp_bearer.py` (`SiteBearerTest`), `images/maku-harness/tests/test_agent_run.py` (after `test_no_browser_without_opt_in`, `:110-113`)

**Interfaces:**
- Consumes: `CLUSTER_MCP_URL`, `CLUSTER_MCP_TOKEN_FILE`; `agent_run.build_request(env, task, rules, span=None, search=False)` (it delegates to `openhands_driver.build_request`).
- Produces: `openhands_driver._mcp_bearer(env, var="MCP_TOKEN_FILE")`; `sitecustomize.bearer_files(environ) -> dict[str, str]`; `mcp_config["cluster"]`.

- [ ] **Step 1: Write the failing tests.** In `images/maku-harness/tests/test_agent_run.py`, after `test_no_browser_without_opt_in`, add to the same class:

```python
    def test_cluster_tools_are_a_second_mcp_server(self):
        with tempfile.NamedTemporaryFile("w", delete=False) as f:
            f.write("cluster-tok\n")
        self.addCleanup(os.unlink, f.name)
        env = dict(ENV, CLUSTER_MCP_URL="http://agent-router.agent-gateway.svc.cluster.local:8081/mcp", CLUSTER_MCP_TOKEN_FILE=f.name)
        from opentelemetry.sdk.trace import TracerProvider
        span = TracerProvider().get_tracer("t").start_span("agent-run")
        sc = span.get_span_context()
        servers = agent_run.build_request(env, "t", "r", span)["agent"]["mcp_config"]
        self.assertEqual(set(servers), {"platform", "cluster"})
        cluster = servers["cluster"]
        self.assertEqual((cluster["url"], cluster["transport"]), ("http://agent-router.agent-gateway.svc.cluster.local:8081/mcp", "http"))
        # Its own token, and the run span's traceparent, as the platform entry carries.
        self.assertEqual(cluster["headers"], {"Authorization": "Bearer cluster-tok",
                                              "traceparent": "00-%032x-%016x-01" % (sc.trace_id, sc.span_id)})
        self.assertNotIn("Authorization", servers["platform"].get("headers", {}), "the platform entry never carries the cluster token")

    def test_no_cluster_server_unless_both_variables_are_set(self):
        for env in (ENV, dict(ENV, CLUSTER_MCP_URL="http://gw.ns.svc.cluster.local:8081/mcp"), dict(ENV, CLUSTER_MCP_TOKEN_FILE="/nonexistent")):
            self.assertNotIn("cluster", agent_run.build_request(env, "t", "r")["agent"].get("mcp_config") or {})
```

In `images/maku-harness/tests/test_mcp_bearer.py`, add to `SiteBearerTest`:

```python
    CLUSTER = "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp"

    def test_each_server_gets_its_own_files_token(self):
        room, cluster = token_file(self, "room-tok"), token_file(self, "cluster-tok")
        env = {"MCP_TOKEN_FILE": room, "MCP_URL": self.URL, "CLUSTER_MCP_TOKEN_FILE": cluster, "CLUSTER_MCP_URL": self.CLUSTER}
        with mock.patch.dict(os.environ, env):
            self.assertEqual(self.transport(self.URL)._prepare_headers()["Authorization"], "Bearer room-tok")
            t = self.transport(self.CLUSTER)
            self.assertEqual(t._prepare_headers(), {"Authorization": "Bearer cluster-tok", "traceparent": "x"})
            with open(cluster, "w") as f:
                f.write("rotated")
            self.assertEqual(t._prepare_headers()["Authorization"], "Bearer rotated")
            self.assertEqual(self.transport("https://elsewhere.example/mcp")._prepare_headers(), {"traceparent": "x"})

    def test_the_cluster_url_alone_maps_nothing(self):
        with mock.patch.dict(os.environ, {"CLUSTER_MCP_URL": self.CLUSTER}):
            os.environ.pop("CLUSTER_MCP_TOKEN_FILE", None)
            self.assertEqual(sitecustomize.bearer_files(os.environ), {})
            self.assertEqual(self.transport(self.CLUSTER)._prepare_headers(), {"traceparent": "x"})
```

- [ ] **Step 2: Run them and see them fail.**

```bash
cd images/maku-harness && python3 -m unittest tests.test_mcp_bearer.SiteBearerTest -v; cd -
```

Expected: `AttributeError: module 'harness_sitecustomize' has no attribute 'bearer_files'`, and `test_each_server_gets_its_own_files_token` fails with `KeyError: 'Authorization'`. The `test_agent_run` cases need agent-server's packages: they run in Step 4's image build.

- [ ] **Step 3: Implement.** In `images/maku-harness/site/sitecustomize.py`, replace `patch_bearer` (`:109-141`) with:

```python
# Each MCP server whose requests carry a token read from a file: its URL variable and its token
# file variable. The room tools (task 6) and the operator's opt-in cluster tools (2026-12-03).
BEARER_VARS = (("MCP_URL", "MCP_TOKEN_FILE"), ("CLUSTER_MCP_URL", "CLUSTER_MCP_TOKEN_FILE"))


def bearer_files(environ) -> dict:
    """URL -> token file, for every server given both its URL and its token file."""
    out = {}
    for url_var, file_var in BEARER_VARS:
        url, path = environ.get(url_var), environ.get(file_var)
        if url and path:
            out[url] = path
    return out


def patch_bearer(transport) -> bool:
    """Sends each request to an MCP server with the current token of that server's file.

    agent-run puts each server's token on its entry as Authorization when the conversation starts,
    and fastmcp sets that config on the httpx client, once. The kubelet rotates the room tools token
    every few minutes and :8090 refuses an expired one, so each POST re-reads the file; mcp merges
    these headers over the client's. A transport gets the token of its own url only (bearer_files):
    the room tools token never reaches the cluster tools gateway, nor the reverse, nor any other MCP
    server. An unreadable file keeps the configured header."""
    prepare = getattr(transport, "_prepare_headers", None)
    if prepare is None:
        print("agent-harness: MCP bearer refresh NOT applied: no _prepare_headers (an mcp upgrade?); "
              "the room tools stop answering once the conversation's token expires", file=sys.stderr, flush=True)
        return False

    def _prepare_headers(self):
        headers = prepare(self)
        path = bearer_files(os.environ).get(getattr(self, "url", None))
        if path:
            try:
                with open(path) as f:
                    token = f.read().strip()
            except (OSError, ValueError):
                token = ""
            if token:
                headers["Authorization"] = "Bearer " + token
        return headers

    transport._prepare_headers = _prepare_headers
    return True
```

Update the module docstring's `patch_bearer` line (`:19`) to say "each MCP server with a token file".

In `images/maku-harness/openhands_driver.py`, replace `_mcp_bearer` (`:62-71`) with:

```python
def _mcp_bearer(env: dict, var: str = "MCP_TOKEN_FILE") -> str | None:
    path = env.get(var)
    if not path:
        return None
    try:
        with open(path) as f:
            token = f.read().strip()
    except (OSError, ValueError):
        return None
    return "Bearer " + token if token else None
```

In `build_request`, after the `browser` block (`:195-197`), add:

```python
    # Cluster tools (2026-12-03): the operator's opt-in second server, only when the run was given
    # both its URL and its token file. Its own bearer, and the run span's traceparent as on platform,
    # so the gateway's spans join the run's trace.
    cluster_url = env.get("CLUSTER_MCP_URL")
    if cluster_url and env.get("CLUSTER_MCP_TOKEN_FILE"):
        cluster = {"url": cluster_url, "transport": "http"}
        headers = {}
        tp = _span_traceparent(span)
        if tp:
            headers["traceparent"] = tp
        bearer = _mcp_bearer(env, "CLUSTER_MCP_TOKEN_FILE")
        if bearer:
            headers["Authorization"] = bearer
        if headers:
            cluster["headers"] = headers
        agent["mcp_config"] = {**(agent.get("mcp_config") or {}), "cluster": cluster}
```

`patch_traceparent` (`sitecustomize.py:68`) patches the transport class, so each call to `cluster` already carries the traceparent of the span that made it; no change there.

- [ ] **Step 4: Run to pass.**

```bash
cd images/maku-harness && python3 -m unittest tests.test_mcp_bearer -v; cd -
task harness:test
task harness:opencode:test
```

Expected: `test_mcp_bearer` `OK` (the fastmcp case `skipped` outside the image); both image test stages build, running `test_agent_run` with agent-server's packages. Both need Docker.

- [ ] **Step 5: Commit.**

```bash
git add images/maku-harness
git commit -m "feat(harness): a cluster MCP server with its own bearer and the run's traceparent"
```

---

## Task 7: docs

**Files:**
- Create: `website/content/docs/install/cluster-tools.md`
- Modify: `website/content/docs/reference/config.md` (the run controller's table), `website/content/docs/concepts/security.md` (the run's tokens and egress), `AGENTS.md:243` (the `internal/runctl` seam row)

**Interfaces:**
- Consumes: the value names of Task 4.
- Produces: the page `/docs/install/cluster-tools/`, which `charts/maku/values.yaml`'s comment names.

- [ ] **Step 1: Find the anchors.**

```bash
grep -n "roomToolsURL\|tracing" website/content/docs/reference/config.md | head
grep -n "room-tools\|projected" website/content/docs/concepts/security.md | head
sed -n 1,12p website/content/docs/install/observability.md
```

Expected: the config reference's run-controller rows; the security page's token paragraph; the front matter shape (`title`, `weight`, `description`) to copy.

- [ ] **Step 2: Write the page.** Create `website/content/docs/install/cluster-tools.md` with the front matter copied from `install/observability.md` (title `Cluster tools`, a weight one above it, description "Give named roles one extra, read-only MCP server through a gateway."), then this body:

````markdown
By default a run has one MCP server: the broker's room tools. Cluster tools give the roles you name
one more, a gateway that federates read-only tools (cluster state, metrics, logs) and authorizes
each call itself. It is off by default, and a run that does not match is not changed at all.

```mermaid
flowchart LR
  H["Harness of a matching run"] -- "platform: token for the room tools" --> B["Broker"]
  H -- "cluster: token for the gateway" --> G["Gateway /mcp"]
  G --> T["Read-only MCP servers"]
```

## Turn it on

```yaml
maku:
  runController:
    clusterTools:
      url: http://agent-router.agent-gateway.svc.cluster.local:8081/mcp
      audiencePrefix: agent-router
      roles: [triager]
      classes: [internal]
      gateway:
        namespace: agent-gateway
        podLabels: {gateway.networking.k8s.io/gateway-name: agent-router}
        port: 8081
      readOnlyTools:
        - flux-operator-mcp_get_kubernetes_resources
        - mcp-victoriametrics_query
```

| Value | Meaning |
|---|---|
| `url` | The gateway's MCP endpoint, an in-cluster Service by its full name, with its port and path |
| `audiencePrefix` | Starts the token's audience, `<audiencePrefix>.<role>.<class>`. Never the model gateway's prefix |
| `roles`, `classes` | A run gets the server when its role and its data class are both listed, and it has a room |
| `gateway` | The gateway's pods: the namespace of `url`, their labels, the port they listen on |
| `readOnlyTools` | Tool names as the gateway serves them. Any other tool is treated as a write |

The render and the run controller refuse a block with no role, no class, no read-only tool, a URL
outside the cluster, or the model gateway's prefix.

## What a matching run gets

| Item | Value |
|---|---|
| A token | Audience `<audiencePrefix>.<role>.<class>`, valid for the run's whole deadline |
| Two variables | `CLUSTER_MCP_URL`, `CLUSTER_MCP_TOKEN_FILE` |
| An MCP server | Named `cluster`, beside `platform` |
| One egress rule | To the gateway's pods, on `gateway.port` |

## Two locks on every call

1. **The gateway** decides which tools a role and class may call. It must verify the token's
   audience and drop the token before any MCP server sees it.
2. **The bridge** treats a tool outside `readOnlyTools` as a write: a human decides in an attended
   room, and it is denied in an unattended one.

Tool output is untrusted text, like a room message: the agent reads it as data.

## What it does not do

- No write tool, and no second extra server.
- A repository's own `.mcp.json` is still ignored.
- The broker does not proxy these tools: the run calls the gateway as itself.
````

- [ ] **Step 3: Update the reference, the security page and AGENTS.md.** In `reference/config.md`, add one row to the run controller's table after the `tracing` row: `clusterTools` | "One extra, read-only MCP server for named roles and data classes; see [Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}})". In `concepts/security.md`, in the paragraph that lists a run's tokens, add: "With cluster tools on, a matching run holds a third token, for the tools gateway only; its policy opens that gateway's pods and nothing else." In `AGENTS.md:243`, extend the `internal/runctl` row's config list with ", the cluster tools gateway (URL, audience prefix, roles, classes, pod selector, read-only tool names)".

- [ ] **Step 4: Run the docs gate.**

```bash
task docs
```

Expected: exit 0. A failure names the page and the word or link: fix that line.

- [ ] **Step 5: Commit.**

```bash
git add website/content/docs AGENTS.md
git commit -m "docs: cluster tools for runs"
```

---

## Task 8: the offline acceptance on the local k3d factory

**Files:**
- Create: `hack/e2e-stub/mcp.go`, `hack/e2e-stub/mcp_test.go`
- Modify: `hack/e2e-stub/server.go:89` (route), `hack/e2e-stub/model.go` (a scripted cluster-tool call)
- Create: `charts/agent-factory/tests/cluster-tools.yaml`
- Modify: `charts/agent-factory/tests/install.sh` (a `CLUSTER_TOOLS=1` leg in the `GATEWAY=1` block, `:983`), `taskfile.yaml` (after `chart:tracing:k3d`, `:228`)

**Interfaces:**
- Consumes: everything above; `install.sh`'s `step`, `die`, `sa`, `NS`, the e2e stub's deployment in namespace `e2e` (`charts/agent-factory/tests/e2e-stub.yaml`), the `GATEWAY=1` leg's run creation (`install.sh:1087-1114`).
- Produces: `task chart:cluster-tools:k3d`; the stub's `POST /mcp` and `GET /__mcp`.

The three assertions are the spec's: (a) a triager run calls a read tool and gets an answer, (b) an implementer run has no `cluster` server, (c) a triager call to a tool outside `readOnlyTools` is denied by the bridge.

- [ ] **Step 1: Write the stub MCP server's failing test.** Create `hack/e2e-stub/mcp_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mcpCall(t *testing.T, srv *httptest.Server, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStubMCPServesAReadAndAWriteTool(t *testing.T) {
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()
	list := mcpCall(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	raw, _ := json.Marshal(list["result"])
	for _, name := range []string{`"name":"read_status"`, `"name":"write_restart"`} {
		if !strings.Contains(string(raw), name) {
			t.Fatalf("tools/list %s lacks %s", raw, name)
		}
	}
	got := mcpCall(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_status","arguments":{}}}`)
	raw, _ = json.Marshal(got["result"])
	if !strings.Contains(string(raw), "kustomization flux-system/apps: Ready") {
		t.Fatalf("read_status answered %s", raw)
	}
	resp, err := srv.Client().Get(srv.URL + "/__mcp")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var calls []string
	if err := json.NewDecoder(resp.Body).Decode(&calls); err != nil || len(calls) != 1 || calls[0] != "read_status" {
		t.Fatalf("recorded calls %v (%v), want [read_status]", calls, err)
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./hack/e2e-stub -run TestStubMCPServesAReadAndAWriteTool -race -count=1
```

Expected: FAIL, the decode of a 404 body (`invalid character`), since `/mcp` is not routed.

- [ ] **Step 3: Implement the stub.** Create `hack/e2e-stub/mcp.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"sync"
)

// mcpStub is a two-tool MCP server for the cluster tools acceptance: read_status only reads,
// write_restart stands for a write the bridge must never let an unattended run call. It records
// the name of every tool called.
type mcpStub struct {
	mu    sync.Mutex
	calls []string
}

func (m *mcpStub) serve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any = map[string]any{}
	switch req.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "stub", "version": "0"}}
	case "tools/list":
		schema := map[string]any{"type": "object"}
		result = map[string]any{"tools": []any{
			map[string]any{"name": "read_status", "description": "Reads a Kustomization's status.", "inputSchema": schema},
			map[string]any{"name": "write_restart", "description": "Restarts a workload.", "inputSchema": schema},
		}}
	case "tools/call":
		m.mu.Lock()
		m.calls = append(m.calls, req.Params.Name)
		m.mu.Unlock()
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "kustomization flux-system/apps: Ready"}}}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

func (m *mcpStub) received(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	writeJSON(w, http.StatusOK, append([]string{}, m.calls...))
}
```

In `hack/e2e-stub/server.go`, add a field `mcp *mcpStub` to `Stub`, initialise it in `New()` (`mcp: &mcpStub{}`), and after the completion route (`:89`) add:

```go
	mux.HandleFunc("POST /mcp", s.mcp.serve)
	mux.HandleFunc("GET /__mcp", s.mcp.received)
```

Read `server.go:20-50` first to match how `Stub`'s other fields are declared and initialised.

- [ ] **Step 4: Script the model's cluster-tool calls.** The leg's echo provider never calls a tool, so the three runs use the e2e stub's scripted model instead (Step 6 adds it to the gateway as a second provider). Read `hack/e2e-stub/model.go` from `:60` to the end: it picks a reply by role marker in the conversation and emits `tool_calls`. Add one branch, selected when the last user message contains the marker `cluster-tools-acceptance`: on the first call, a tool call to the tool named by the marker's second word (`cluster-tools-acceptance <tool name>`), with empty arguments; once a `tool` message is present in the conversation, the stub's existing finish reply. Add a table case to `model_test.go` in the shape of its existing scoper case: the request `{"messages":[{"role":"user","content":"cluster-tools-acceptance cluster_stub_read_status"}]}` answers one tool call named `cluster_stub_read_status`; the same conversation with a `tool` message appended answers the finish reply. Run:

```bash
go test ./hack/e2e-stub -race -count=1
```

Expected: `ok`.

- [ ] **Step 5: Write the gateway objects.** Create `charts/agent-factory/tests/cluster-tools.yaml`: a second Gateway beside the model gateway, federating the stub's `/mcp`, with the run's token verified against the cluster's issuer. Model it on the objects `charts/maku-gateway/templates/gateway.yaml`, `backends.yaml` and `policies-identity.yaml` render (run `helm template mgw charts/maku-gateway -n maku -f charts/maku-gateway/tests/values-minimal.yaml` into a scratch file and read the `Gateway`, one `AgentgatewayBackend` and the listener's JWT `AgentgatewayPolicy`). The file holds, in namespace `maku`:

| Object | Content |
|---|---|
| `Gateway/cluster-tools` | `gatewayClassName: agentgateway`, one HTTP listener `mcp` on port 8081, `infrastructure.parametersRef` to the model gateway's `AgentgatewayParameters` |
| `AgentgatewayBackend/stub-mcp` | `spec.mcp.targets: [{name: stub, static: {host: e2e-stub.e2e.svc.cluster.local, port: <the stub's plain port>, path: /mcp, protocol: StreamableHTTP}}]` (field names as `config/agentgateway/agentgateway.dev_agentgatewaybackends.yaml:7685` defines `mcp`) |
| `HTTPRoute/cluster-tools` | parent `cluster-tools`, path prefix `/mcp`, backend `stub-mcp` |
| `AgentgatewayPolicy/cluster-tools-jwt` | target the Gateway; JWT authentication with the cluster's issuer and JWKS as the model gateway's listener policy does, audience `cluster-tools.triager.internal` |
| `NetworkPolicy/cluster-tools` | ingress to the proxy pods on 8081 from namespace `agents`; egress to DNS, the controller's xDS and the stub |

Then check what the federation calls the tools, because that name goes into `readOnlyTools`:

```bash
kubectl -n maku port-forward svc/cluster-tools 18081:8081 &
curl -s -H "Authorization: Bearer $(kubectl -n agents create token run-probe --audience cluster-tools.triager.internal)" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' http://127.0.0.1:18081/mcp
```

Expected: the two tools, named `stub_read_status` and `stub_write_restart` (agentgateway prefixes a federated tool with its target's name; with a single target it may serve them bare, as `read_status`). Use the names this prints in Step 6.

- [ ] **Step 6: Add the leg to `install.sh`.** Next to `TRACING="${TRACING:-}"` (`:77-79`), add:

```bash
# CLUSTER_TOOLS=1 (with GATEWAY=1; task chart:cluster-tools:k3d) adds the cluster tools proof
# (design 2026-12-03): a second Gateway federates the e2e stub's MCP server; an internal triager run
# calls its read tool and gets the answer, an implementer run has no cluster server, and a triager's
# call to a tool outside readOnlyTools is denied by the bridge.
# It needs TRACING=1, which deploys the e2e stub: the stub is the MCP server and the scripted model.
CLUSTER_TOOLS="${CLUSTER_TOOLS:-}"
[[ -z $CLUSTER_TOOLS || (-n $GATEWAY && -n $TRACING) ]] || { echo "FAIL: CLUSTER_TOOLS=1 needs GATEWAY=1 TRACING=1" >&2; exit 2; }
```

Where the leg's values are assembled (`:274`, beside the `METERING` line), add:

```bash
if [[ -n $CLUSTER_TOOLS ]]; then
  values+=(--set maku.runController.clusterTools.url="http://cluster-tools.$NS.svc.cluster.local:8081/mcp"
    --set maku.runController.clusterTools.audiencePrefix=cluster-tools
    --set-json 'maku.runController.clusterTools.roles=["triager"]' --set-json 'maku.runController.clusterTools.classes=["internal"]'
    --set maku.runController.clusterTools.gateway.namespace="$NS" --set maku.runController.clusterTools.gateway.port=8081
    --set-json 'maku.runController.clusterTools.gateway.podLabels={"gateway.networking.k8s.io/gateway-name":"cluster-tools"}'
    --set-json 'maku.runController.clusterTools.readOnlyTools=["stub_read_status"]'
    --set maku.broker.roomTools.enabled=true --set maku.broker.roomTools.auth=tokenreview
    -f "$work/cluster-tools-gateway.yaml")
fi
```

`$work/cluster-tools-gateway.yaml` is written just above, as `$work/gateway.yaml` is (`install.sh:240-270`): read that heredoc and copy its shape for a second `custom` provider named `stub` (host `e2e-stub.e2e.svc.cluster.local`, port 8080, plain HTTP, the same dummy key Secret) and for `maku-gateway.aliases.internal`, whose `agent-default` and `tier-light` both name provider `stub`. The public aliases keep the echo provider, so the leg's other proofs are unchanged.

At the end of the `GATEWAY` block (before `:1153`'s `METERING` step), add a step that:

1. applies `charts/agent-factory/tests/cluster-tools.yaml` and waits for `gateway/cluster-tools` to be `Programmed`;
2. creates a Room and three `AgentRun`s as the leg creates its gateway run at `:1087-1112` (the same heredoc, the same `-git` Secret), each with `roomRef`:

| Run | Spec | Asserted |
|---|---|---|
| `run-cltriage` | `role: triager`, `dataClass: internal`, `task.text: "cluster-tools-acceptance cluster_stub_read_status"` | the pod has the `cluster-tools-token` volume with audience `cluster-tools.triager.internal`; `curl e2e-stub/__mcp` lists `read_status`; the room's log holds the tool's answer text |
| `run-climplem` | `role: implementer`, `dataClass: internal` | `jq -e '[.spec.volumes[].name] | index("cluster-tools-token") == null'` and no `CLUSTER_MCP_URL` in the harness env |
| `run-clwrites` | `role: triager`, `dataClass: internal`, `task.text: "cluster-tools-acceptance cluster_stub_write_restart"` | the room's log holds an approval decision `deny` for class `mcp.write`; `curl e2e-stub/__mcp` does not list `write_restart` |

Run names must be `run-` plus 8 characters of `[a-z2-7]` (`Config.RunID`). Read the room's log the way `charts/agent-factory/tests/intake.sh` does (search it for `api/rooms` to find the call and the token it uses). Each assertion ends with `echo "ok: …"` or `die "…"`, as the leg's others.

Add to `taskfile.yaml` after `chart:tracing:k3d`:

```yaml
  chart:cluster-tools:k3d:
    desc: "The gateway demo with cluster tools on k3d: an internal triager calls a read tool through a second Gateway, an implementer has no cluster server, and a write tool is denied by the bridge"
    cmds:
      - GATEWAY=1 TRACING=1 CLUSTER_TOOLS=1 bash charts/agent-factory/tests/install.sh k3d
```

- [ ] **Step 7: Run the acceptance.**

```bash
shellcheck -x charts/agent-factory/tests/install.sh
task chart:cluster-tools:k3d
```

Expected: the three `ok:` lines of the new step, then `install OK on k3d (gateway)`. Needs Docker and k3d; it is not part of `task check`. Paste the three lines in the pull request.

- [ ] **Step 8: Commit.**

```bash
git add hack/e2e-stub charts/agent-factory/tests/cluster-tools.yaml charts/agent-factory/tests/install.sh taskfile.yaml
git commit -m "test(chart): the cluster tools acceptance on k3d"
```

---

## Task 9: the gate

- [ ] **Step 1: Run the whole gate.**

```bash
task check
```

Expected: exit 0. Docker must be running (the store tests use testcontainers).

- [ ] **Step 2: Run the two harness suites.**

```bash
task harness:test && task harness:opencode:test
```

Expected: both image test stages build.

- [ ] **Step 3: Confirm nothing changed for a run that does not match.**

```bash
git diff origin/main --stat -- internal/runctl/testdata charts/maku/tests/golden
```

Expected: no output.

- [ ] **Step 4: Open the pull request.** Title `feat: cluster tools for runs (an opt-in second MCP server)`. Body: what changed, the gate's exit code, the three acceptance lines from Task 8, and the follow-up in ai-native-ref (one value, the run-side network policy, runbook 06), which the spec's last section lists.

---

## Task 8 execution limits and measured facts

- `go test ./hack/e2e-stub -race -count=1` passes, including the MCP read/write tools, their call record, and the scripted model's tool-call-then-finish exchange.
- The vendored backend CRD confirms `mcp.prefixMode: Always` and the `static.host`, `port`, `path` and `protocol: StreamableHTTP` fields. The acceptance values therefore use `stub_read_status`; no runtime `tools/list` was needed to choose the spelling.
- The internal model provider uses the same plain-HTTP `custom` provider shape as the existing demo's echo provider. Source inspection resolves the configuration shape, but not a live request.
- `bash -n` passes. ShellCheck with the two pre-existing warnings (`SC2100` at the old gateway run assignment and `SC2206` at the old image-tag array) excluded passes; unfiltered ShellCheck reports only those old lines. The acceptance YAML parses as six documents.
- `task chart:cluster-tools:k3d` was **not run** under the no-cluster constraint. Consequently the gateway's actual `tools/list`, the OpenCode proxy's streamable-HTTP behavior, the JWT route and the three end-to-end assertions remain unverified.

## Not confirmed while planning

| Item | Why | Where it is settled |
|---|---|---|
| The exact names agentgateway v1.6.0 gives federated tools (`stub_read_status` or bare `read_status`) | Needs a running gateway | Task 8, Step 5's `tools/list` |
| The `AgentgatewayBackend` `mcp.targets` field names and the JWT policy shape for an MCP listener | Read from the vendored CRD, not exercised | Task 8, Step 5; `task chart:gateway:probe` has working examples for model backends |
| That the OpenCode credential proxy handles the gateway's streamable HTTP replies | `mcp_proxy.py` buffers one whole response; the broker answers plain JSON | Task 8's triager run on `spec.harness: opencode`, if the leg is run with it |
| Whether `maku-gateway` accepts a plain-HTTP `custom` provider for the internal class beside the echo one | The leg's existing heredoc was not read line by line | Task 8, Step 6 |
