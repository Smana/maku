// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"encoding/json"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/bridge"
	"github.com/Smana/maku/internal/browsergate"
	"github.com/Smana/maku/internal/wire"
)

const browserImage = "ghcr.io/smana/maku-browser:v0.60.0@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func withScreenshots(r *v1alpha1.AgentRun) {
	r.Spec.Screenshots = &v1alpha1.AgentRunScreenshots{Enabled: true, MaxScreenshots: 10}
}

// v5 Q16, VS5: the controller refuses a browser on any role but implementer and tester, and a browser
// it has no image for.
func TestScreenshotsRefusals(t *testing.T) {
	c := testConfig(t)
	if why := c.Invalid(run("run-aaaaaaaa", withScreenshots)); !strings.Contains(why, "images.browser") {
		t.Errorf("no browser image: %q", why)
	}
	c.Images.Browser = browserImage
	for name, tc := range map[string]struct {
		mut  func(*v1alpha1.AgentRun)
		want string
	}{
		"an implementer is accepted":      {mut: func(*v1alpha1.AgentRun) {}},
		"a tester is accepted":            {mut: role("tester")},
		"a reviewer is refused":           {mut: role("reviewer"), want: "implementer or tester"},
		"a triager is refused":            {mut: role("triager"), want: "implementer or tester"},
		"a disabled opt-in is no browser": {mut: func(r *v1alpha1.AgentRun) { r.Spec.Role, r.Spec.Screenshots.Enabled = "reviewer", false }},
	} {
		t.Run(name, func(t *testing.T) {
			r := run("run-aaaaaaaa", withScreenshots, tc.mut)
			if r.Spec.Role == "reviewer" {
				r.Spec.Task = v1alpha1.AgentRunTask{URL: "https://github.com/o/r/pull/1"}
			}
			why := c.Invalid(r)
			if tc.want == "" && why != "" || tc.want != "" && !strings.Contains(why, tc.want) {
				t.Errorf("got %q, want %q", why, tc.want)
			}
		})
	}
}

// The browser's resources default to the spec's §4.1 values; a chart value overrides one key only.
func TestBrowserResourcesDefault(t *testing.T) {
	c := testConfig(t)
	r := c.Browser.Resources
	for name, tc := range map[string]struct{ got, want resource.Quantity }{
		"requests.cpu":    {r.Requests.Cpu().DeepCopy(), resource.MustParse("250m")},
		"requests.memory": {r.Requests.Memory().DeepCopy(), resource.MustParse("512Mi")},
		"limits.cpu":      {r.Limits.Cpu().DeepCopy(), resource.MustParse("2")},
		"limits.memory":   {r.Limits.Memory().DeepCopy(), resource.MustParse("2Gi")},
	} {
		if tc.got.Cmp(tc.want) != 0 {
			t.Errorf("%s %s, want %s", name, tc.got.String(), tc.want.String())
		}
	}
	c, err := cfgFrom(t, goodConfig+"browser:\n  resources:\n    limits: {memory: 3Gi}\n")
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Browser.Resources.Limits.Memory(); m.Cmp(resource.MustParse("3Gi")) != 0 {
		t.Errorf("limits.memory %s, want 3Gi", m)
	}
	if cpu := c.Browser.Resources.Limits.Cpu(); cpu.Cmp(resource.MustParse("2")) != 0 {
		t.Errorf("limits.cpu %s, want the default 2", cpu)
	}
	if _, err := cfgFrom(t, goodConfig+"browser:\n  resources:\n    requests: {memory: 4Gi}\n"); err == nil || !strings.Contains(err.Error(), "browser.resources") {
		t.Errorf("a request above its limit was accepted: %v", err)
	}
}

// C4: the vision list sits beside the aliases; it decides only whether images reach the model.
func TestVisionFor(t *testing.T) {
	c := gatewayTestConfig(t)
	c.Model.Gateway.Vision = GatewayAliases{Public: []string{"tier-standard"}, Internal: []string{"tier-light"}}
	pub := run("run-aaaaaaaa")
	if !c.VisionFor(pub, "tier-standard") || c.VisionFor(pub, "agent-default") || c.VisionFor(pub, "tier-light") {
		t.Error("public list")
	}
	in := run("run-aaaaaaaa", func(r *v1alpha1.AgentRun) { r.Spec.DataClass = "internal" })
	if !c.VisionFor(in, "tier-light") || c.VisionFor(in, "tier-standard") {
		t.Error("internal list")
	}
	if testConfig(t).VisionFor(pub, "tier-standard") {
		t.Error("model.mode secret: no alias is known to see images")
	}
}

func TestVisionAliasMustBeServed(t *testing.T) {
	c, err := cfgFrom(t, gatewayConfig+"    vision: {public: [tier-standard], internal: [tier-light]}\n")
	if err != nil {
		t.Fatalf("served vision aliases: %v", err)
	}
	if len(c.Model.Gateway.Vision.Public) != 1 {
		t.Fatalf("vision %+v", c.Model.Gateway.Vision)
	}
	for name, vision := range map[string]string{
		"public":   "    vision: {public: [not-served]}\n",
		"internal": "    vision: {internal: [kimi-frontier]}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := cfgFrom(t, gatewayConfig+vision)
			if err == nil || !strings.Contains(err.Error(), "model.gateway.vision."+name) {
				t.Fatalf("a vision alias the listener does not serve is refused at load: %v", err)
			}
		})
	}
}

func classifierFromBridgeEnv(env map[string]string) bridge.Classifier {
	set := map[string]bool{}
	for name := range strings.SplitSeq(env["MCP_READ_ONLY_TOOLS"], ",") {
		if name = strings.TrimSpace(name); name != "" {
			set[name] = true
		}
	}
	return bridge.Classifier{ReadOnlyMCP: set, BareServer: env["MCP_BARE_SERVER"]}
}

// #855: OpenHands registers room-broker under "platform" and maku-browser-gate under "browser".
// fastmcp exposes tools bare for one server and prefixes them with <server>_ once more than one
// server is configured. The bridge's allowlist must accept both shapes for allowlisted room and
// browser tools while failing closed on anything unlisted.
func TestScreenshotsBridgeMCPAllowlist(t *testing.T) {
	unattended := wire.ApprovalPolicy{Profile: "unattended"}
	empty := json.RawMessage(`{}`)

	t.Run("two servers: room tools and screenshots", func(t *testing.T) {
		c := withRoomTools(t)
		c.Images.Browser = browserImage
		r := run("run-abcdefgh", withScreenshots, func(r *v1alpha1.AgentRun) {
			r.Annotations = map[string]string{"agents.ogenki.io/safe-outputs": "pr,push"}
		})
		env := bridgeEnvOf(Pod(r, c, testModel, "abcdefgh"))
		if env["MCP_BARE_SERVER"] != "platform" {
			t.Fatalf("MCP_BARE_SERVER = %q, want platform", env["MCP_BARE_SERVER"])
		}
		cl := classifierFromBridgeEnv(env)

		allowed := []string{
			"platform_room_read", "platform_room_post", "platform_room_progress",
			"platform_room_handoff", "platform_room_verdict", "platform_kb_search",
			"platform_kb_get", "platform_room_image", "platform_output_pr",
			"platform_output_push", "platform_output_status",
			// Single-server bare room tools remain valid under MCP_BARE_SERVER=platform.
			"room_read", "room_verdict", "room_image",
		}
		for _, tool := range browsergate.Allowed {
			allowed = append(allowed, "browser_"+tool, "browser__"+tool)
		}
		for _, tool := range allowed {
			if got := cl.Classify(tool, empty, "LOW"); got != bridge.Plain {
				t.Errorf("Classify(%q) = %q, want plain", tool, got)
			} else if v := bridge.Decide(unattended, got); v != bridge.Allow {
				t.Errorf("Decide(unattended, %q) = %q, want allow", tool, v)
			}
		}

		denied := []string{
			"platform_room_delete", "platform_room_judge", "platform_output_merge",
			"browser_browser_evaluate", "browser_browser_run_code_unsafe",
			"browser_browser_file_upload", "browser_browser_drop", "browser_browser_drag",
			"other_room_read", "other_browser_navigate",
			"platform_browser_navigate", "browser_room_read",
			"room-broker_room_read", "browser_evaluate",
		}
		for _, tool := range denied {
			if got := cl.Classify(tool, empty, "LOW"); got != bridge.MCPWrite {
				t.Errorf("Classify(%q) = %q, want mcp.write", tool, got)
			} else if v := bridge.Decide(unattended, got); v != bridge.Deny {
				t.Errorf("Decide(unattended, %q) = %q, want deny", tool, v)
			}
		}
	})

	t.Run("single server: browser without room tools", func(t *testing.T) {
		env := bridgeEnvOf(browserPod(t))
		if env["MCP_BARE_SERVER"] != "browser" {
			t.Fatalf("MCP_BARE_SERVER = %q, want browser", env["MCP_BARE_SERVER"])
		}
		cl := classifierFromBridgeEnv(env)
		for _, tool := range browsergate.Allowed {
			for _, name := range []string{tool, "browser_" + tool, "browser__" + tool} {
				if got := cl.Classify(name, empty, "LOW"); got != bridge.Plain {
					t.Errorf("Classify(%q) = %q, want plain", name, got)
				}
			}
		}
		for _, tool := range []string{
			"browser_evaluate", "browser_browser_evaluate", "browser_run_code_unsafe",
			"browser_file_upload", "room_read", "platform_room_read",
		} {
			if got := cl.Classify(tool, empty, "LOW"); got != bridge.MCPWrite {
				t.Errorf("Classify(%q) = %q, want mcp.write", tool, got)
			}
		}
	})

	t.Run("single server: room tools without screenshots", func(t *testing.T) {
		env := bridgeEnvOf(Pod(run("run-abcdefgh"), withRoomTools(t), testModel, "abcdefgh"))
		if env["MCP_BARE_SERVER"] != "platform" {
			t.Fatalf("MCP_BARE_SERVER = %q, want platform", env["MCP_BARE_SERVER"])
		}
		cl := classifierFromBridgeEnv(env)
		for _, tool := range []string{"room_read", "room_verdict", "platform_room_read", "platform__room_verdict"} {
			if got := cl.Classify(tool, empty, "LOW"); got != bridge.Plain {
				t.Errorf("Classify(%q) = %q, want plain", tool, got)
			}
		}
		for _, tool := range []string{"browser_navigate", "browser_browser_navigate", "room_image", "platform_room_image"} {
			if got := cl.Classify(tool, empty, "LOW"); got != bridge.MCPWrite {
				t.Errorf("Classify(%q) = %q, want mcp.write", tool, got)
			}
		}
	})
}
