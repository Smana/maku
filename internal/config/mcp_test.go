// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

// Factory interfaces F2, behind a switch (D4): /mcp is off unless enabled, and on it needs the
// maku client, whose tokens are the only ones it takes.
func TestLoadMCP(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil || c.Human.MCP.Enabled {
		t.Fatalf("off by default: %+v, %v", c.Human.MCP, err)
	}
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	c, err = Load(write(t, maku+"  mcp:\n    enabled: true\n"))
	if err != nil || !c.Human.MCP.Enabled {
		t.Fatalf("on: %+v, %v", c.Human.MCP, err)
	}
	if _, err := Load(write(t, valid+"  mcp:\n    enabled: true\n")); err == nil || !strings.Contains(err.Error(), "human.mcp.enabled") {
		t.Fatalf("on without the maku client: %v", err)
	}
}

func TestLoadMCPDirect(t *testing.T) {
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	on := "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n      clientIDFile: /etc/room-broker/oidc/mcp-client-id\n"
	c, err := Load(write(t, maku+"  mcp:\n    enabled: true\n"))
	if err != nil || c.Human.MCP.Direct.Enabled {
		t.Fatalf("off by default: %+v, %v", c.Human.MCP.Direct, err)
	}
	c, err = Load(write(t, maku+on))
	if err != nil || !c.Human.MCP.Direct.Enabled || c.Human.MCP.Direct.ClientIDFile != "/etc/room-broker/oidc/mcp-client-id" {
		t.Fatalf("on: %+v, %v", c.Human.MCP.Direct, err)
	}
	for name, tc := range map[string]struct{ body, want string }{
		"without /mcp":               {maku + "  mcp:\n    direct:\n      enabled: true\n      clientIDFile: /x\n", "human.mcp.direct.enabled needs human.mcp.enabled"},
		"without its client id":      {maku + "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n", "human.mcp.direct.clientIDFile is required"},
		"the CLI's id file again":    {maku + "  mcp:\n    enabled: true\n    direct:\n      enabled: true\n      clientIDFile: /etc/room-broker/roomctl/client-id\n", "human.mcp.direct.clientIDFile must differ"},
		"a client id file while off": {maku + "  mcp:\n    enabled: true\n    direct:\n      clientIDFile: /x\n", "human.mcp.direct.clientIDFile needs human.mcp.direct.enabled"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	local := localConfig + "  mcp:\n    direct:\n      enabled: true\n      clientIDFile: /x\n"
	if _, err := Load(write(t, local)); err == nil || !strings.Contains(err.Error(), "human.mcp.direct: mode local") {
		t.Fatalf("local mode: %v", err)
	}
}

func TestLoadMCPSessionStart(t *testing.T) {
	maku := strings.Replace(valid, "  projectIDFile:", "  roomctlClientIDFile: /etc/room-broker/roomctl/client-id\n  projectIDFile:", 1)
	if _, err := Load(write(t, maku+access+"  mcp:\n    enabled: true\n    sessionStart: [Smana/a]\n")); err == nil || !strings.Contains(err.Error(), "human.mcp.sessionStart was removed: use human.mcp.start") {
		t.Fatalf("want removal error, got %v", err)
	}
	if c, err := Load(write(t, maku+"  mcp:\n    enabled: true\n")); err != nil || c.Human.MCP.SessionStart != nil {
		t.Fatalf("absent by default: %+v, %v", c.Human.MCP, err)
	}
}
