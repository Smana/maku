// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"time"
)

var errNoInitEvent = errors.New("no init event")

// serverNames reads the MCP servers from a probe's output or from Claude Code's first event.
func serverNames(agent string, out []byte) ([]string, error) {
	var names []string
	switch agent {
	case "codex":
		var list []struct{ Name string }
		if err := json.Unmarshal(out, &list); err != nil {
			return nil, err
		}
		for _, s := range list {
			names = append(names, s.Name)
		}
	case "opencode":
		var sources []struct {
			Info struct {
				MCP struct{ Servers map[string]json.RawMessage }
			}
		}
		if err := json.Unmarshal(out, &sources); err != nil {
			return nil, err
		}
		for _, s := range sources {
			names = append(names, slices.Sorted(maps.Keys(s.Info.MCP.Servers))...)
		}
	case "claude":
		for line := range bytes.Lines(out) {
			var ev struct {
				Type, Subtype string
				Servers       []struct{ Name string } `json:"mcp_servers"`
			}
			if json.Unmarshal(line, &ev) == nil && ev.Type == "system" && ev.Subtype == "init" {
				for _, s := range ev.Servers {
					names = append(names, s.Name)
				}
				return names, nil
			}
		}
		return nil, errNoInitEvent
	default:
		return nil, fmt.Errorf("unknown agent %q", agent)
	}
	return names, nil
}

// onlyRecorder refuses an agent that sees any MCP server but the recorder.
func onlyRecorder(agent string, out []byte) error {
	names, err := serverNames(agent, out)
	if err != nil {
		return fmt.Errorf("%s: unreadable MCP servers: %w: %.300s", agent, err, out)
	}
	if !slices.Equal(names, []string{"maku"}) {
		return fmt.Errorf("%s sees the MCP servers %v, want the recorder alone", agent, names)
	}
	return nil
}

// probe asks a which MCP servers it sees, with no model call. Claude Code has no such command that
// reads --mcp-config: its first event is checked on every run instead.
func (c campaign) probe(ctx context.Context, a baselineAgent, state string) error {
	if a.Probe == nil {
		return nil
	}
	c.rec.open("probe-"+a.Name, setupFull)
	url := c.base + "/run/probe-" + a.Name + "/mcp"
	dir, err := os.MkdirTemp("", "maku-baseline-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	runHome, err := os.MkdirTemp("", "maku-baseline-home-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(runHome) }()
	if err := prepareRunHome(state, runHome, a); err != nil {
		return err
	}
	if err := workspace(ctx, c.fixture, dir, a, setupFull, url); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	argv := sandboxed(c.home, dir, runHome, a.Probe(url))
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env, cmd.WaitDelay = baselineEnv(os.Environ()), 2*time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("%s: %w: %s", a.Name, err, bytesTrim(ee.Stderr))
		}
		return fmt.Errorf("%s: %w", a.Name, err)
	}
	return onlyRecorder(a.Name, out)
}
