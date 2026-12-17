// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/maku/skill"
)

// agent checks what the coding agent --client names sees (rows server, gh and legacy): a maku server
// entry in its configuration, a gh that is signed in, since start files issues through it, and no
// skill or command left from before maku's rename. Each failure names its one fix. A --client that
// names no agent maku setup knows is said so, and nothing is checked for it.
func (d Doctor) agent(ctx context.Context, report func(bool, string, string), warn, skip func(string, string)) {
	if d.Agent == nil {
		if d.Client != "" {
			skip("server", fmt.Sprintf("%s is not a client maku setup knows (%s): its configuration is not checked",
				capsField(d.Client), strings.Join(slices.Sorted(maps.Keys(Agents)), ", ")))
		}
		return
	}
	a, fix := *d.Agent, "maku setup "+d.Agent.Name
	// Inside maku setup, a gap is a warning: setup prints a snippet to paste for an agent with no CLI,
	// and it cleans only the scope it ran for, so neither may fail the setup that just ran.
	bad := func(name, msg string) { report(false, name, msg) }
	if d.SetupSkillDir != "" {
		bad = warn
	}
	d.serverEntry(a, fix, report, warn, bad)
	if d.GHAuth != nil {
		if err := d.GHAuth(ctx); err != nil {
			report(false, "gh", "gh is not signed in (or not installed), and start files issues through it: run gh auth login")
		} else {
			report(true, "gh", "gh is signed in")
		}
	}
	d.legacyInstall(a, fix, report, warn, bad)
}

// agentConfigs are the files agent a reads its MCP servers from, the ones maku setup names: under
// home, and under the repository when there is one. OpenCode also reads a .jsonc beside each.
func (d Doctor) agentConfigs(a Agent) []string {
	s := Setup{Home: d.Home, Dir: d.Dir}
	out := []string{s.resolve(a.SnippetPath)}
	if d.Dir != "" {
		out = append(out, s.resolve(a.SnippetProjectPath))
	}
	if a.Name == "opencode" {
		for _, p := range slices.Clone(out) {
			out = append(out, p+"c")
		}
	}
	return out
}

// serverEntry looks for a maku server entry in the agent's configuration files. One is enough. A
// file that is not plain JSON (comments) cannot be read, and is a warning rather than a verdict.
func (d Doctor) serverEntry(a Agent, fix string, report func(bool, string, string), warn, bad func(string, string)) {
	var looked, unread []string
	for _, p := range d.agentConfigs(a) {
		switch serverEntryIn(p) {
		case entryFound:
			report(true, "server", p+" has a maku server entry")
			return
		case entryUnread:
			unread = append(unread, p)
		default:
			looked = append(looked, p)
		}
	}
	if len(unread) > 0 {
		warn("server", fmt.Sprintf("%s cannot be read as plain JSON, so its maku server entry is not checked: if Maku is missing from %s, run %s",
			strings.Join(unread, ", "), a.Name, fix))
		return
	}
	bad("server", fmt.Sprintf("no maku server entry in %s: run %s, and paste the snippet it prints when it registers nothing itself",
		strings.Join(looked, " or "), fix))
}

// What serverEntryIn found in one configuration file.
const (
	entryAbsent = iota // no file, or a file with no maku entry
	entryFound
	entryUnread // a file maku cannot parse
)

// serverEntryIn reads one agent configuration for a maku server entry, in the shapes maku setup
// writes: mcpServers.maku (claude, gemini, cursor, copilot), mcp.servers.maku (opencode) or
// [mcp_servers.maku] (codex).
func serverEntryIn(path string) int {
	b, err := os.ReadFile(filepath.Clean(path))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return entryAbsent
	case err != nil:
		return entryUnread
	}
	if strings.HasSuffix(path, ".toml") {
		for line := range strings.SplitSeq(string(b), "\n") {
			if t := strings.TrimSpace(line); t == "[mcp_servers.maku]" || strings.HasPrefix(t, "[mcp_servers.maku.") {
				return entryFound
			}
		}
		return entryAbsent
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) != nil {
		return entryUnread
	}
	if mapAt(mapAt(cfg, "mcpServers"), "maku") != nil || mapAt(mapAt(mapAt(cfg, "mcp"), "servers"), "maku") != nil {
		return entryFound
	}
	return entryAbsent
}

// legacyInstall looks in the agent's skill and command directories, under home and under the
// repository, for what maku setup wrote before the rename: the same test setup removes by.
func (d Doctor) legacyInstall(a Agent, fix string, report func(bool, string, string), warn, bad func(string, string)) {
	s := Setup{Home: d.Home, Dir: d.Dir}
	clean := true
	for _, project := range []bool{false, true} {
		if project && d.Dir == "" {
			continue
		}
		commandDir, scoped := "", fix
		if cd := a.commandDir(project); cd != "" {
			commandDir = s.resolve(cd)
		}
		if project {
			scoped += " --project"
		}
		ours, _, err := skill.FindLegacy(s.resolve(a.skillDir(project)), commandDir)
		switch {
		case err != nil:
			clean = false
			warn("legacy", fmt.Sprintf("%v: not checked", err))
		case len(ours) > 0:
			clean = false
			bad("legacy", fmt.Sprintf("%s left from before maku's rename: run %s, which removes them", strings.Join(ours, ", "), scoped))
		}
	}
	if clean {
		report(true, "legacy", "no skill or command from before maku's rename")
	}
}
