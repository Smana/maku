// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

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

func withClusterTools(t *testing.T) Config {
	t.Helper()
	c, err := cfgFrom(t, gatewayConfig+"roomToolsURL: "+roomToolsURL+"\n"+clusterToolsConfig)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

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
	withoutTools, _, _ := strings.Cut(clusterToolsConfig, "  readOnlyTools:")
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
		{"no read-only tools", withoutTools, "clusterTools.readOnlyTools is empty"},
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

func kubeClusterTools(t *testing.T) Config {
	t.Helper()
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
