// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/maku/skill"
)

// Agent is one coding agent maku setup knows: how to register `maku mcp` with it, and where
// its Agent Skills live. (Not Client: that is the broker client.) Paths starting with ~/ are
// relative to the home directory, the others to the repository. Add is the agent's own CLI, which
// edits its config; nil means the CLI prompts or does not exist, and setup prints Snippet for the
// developer to paste. {CMD} is the maku command.
type Agent struct {
	Name                            string
	Add, AddProject                 []string
	Snippet, SnippetProject         string
	SnippetPath, SnippetProjectPath string
	SkillDir, SkillProjectDir       string
	// CommandDir and CommandProjectDir hold the agent's custom slash commands, where setup writes
	// /factory; empty for an agent with none.
	CommandDir, CommandProjectDir string
	Note                          string // printed after setup: what the agent still needs
	// Remove and RemoveProject drop the factory entry through the agent's CLI; nil means the
	// developer deletes it from the config file.
	Remove, RemoveProject []string
	// Direct and DirectProject register the broker's /mcp itself, with no maku in between, through
	// the agent's CLI: {MCP} is the broker's /mcp URL and {CLIENT_ID} the public client's id. nil
	// means the direct connection is not proven for this agent: setup registers maku mcp.
	Direct, DirectProject []string
	// DirectSnippet is the direct connection's config entry, printed when the CLI is missing.
	DirectSnippet string
	// SkillOverMCP is whether the agent loads maku-handoff from the broker: a direct setup then
	// writes no copy on disk, which could only lag the broker.
	SkillOverMCP bool
}

const (
	mcpServersJSON = "{\n  \"mcpServers\": {\n    \"maku\": {\n      \"command\": \"{CMD}\",\n      \"args\": [\"mcp\"]\n    }\n  }\n}\n"
	// claudeDirectJSON is Claude Code's entry for a remote server with a pre-registered client.
	claudeDirectJSON = "{\n  \"mcpServers\": {\n    \"maku\": {\n      \"type\": \"http\",\n      \"url\": \"{MCP}\",\n      \"oauth\": {\"clientId\": \"{CLIENT_ID}\"}\n    }\n  }\n}\n"
	copilotJSON      = "{\n  \"mcpServers\": {\n    \"maku\": {\n      \"type\": \"local\",\n      \"command\": \"{CMD}\",\n      \"args\": [\"mcp\"],\n      \"tools\": [\"*\"]\n    }\n  }\n}\n"
	cursorJSON       = "{\n  \"mcpServers\": {\n    \"maku\": {\n      \"type\": \"stdio\",\n      \"command\": \"{CMD}\",\n      \"args\": [\"mcp\"]\n    }\n  }\n}\n"
	// opencodeJSON is what opencode 2.0.22's own `mcp add` writes to ./opencode.json (observed):
	// mcp.servers.<name>, not the mcp.<name> its docs show. The CLI is the authority for the version
	// we target.
	// timeout.execution (ms) outlives start's form: OpenCode v2 otherwise cuts the tool (O10).
	// "codemode": false keeps the server's tools on the native list: OpenCode v2 otherwise exposes
	// them through Code Mode, which an `execute` deny rule turns off, hiding the server.
	opencodeJSON = "{\n  \"mcp\": {\n    \"servers\": {\n      \"maku\": {\n        \"type\": \"local\",\n        \"command\": [\"{CMD}\", \"mcp\"],\n        \"codemode\": false,\n        \"timeout\": {\"execution\": 900000}\n      }\n    }\n  }\n}\n"
	codexTOML    = "[mcp_servers.maku]\ncommand = \"{CMD}\"\nargs = [\"mcp\"]\ntool_timeout_sec = 900\n"
)

// Agents is keyed by the maku setup argument. Sources, read at build time:
//   - claude: https://code.claude.com/docs/en/mcp (scopes, ~/.claude.json, .mcp.json) and
//     https://code.claude.com/docs/en/skills (~/.claude/skills, .claude/skills); `claude mcp add --help`
//   - opencode: https://opencode.ai/docs/mcp-servers/ and https://opencode.ai/docs/skills/;
//     `opencode mcp add --help` (2.0.22) takes `--global` and `-- cmd args`, so it never prompts; without
//     --global it writes ./opencode.json in the working directory (run in a temp dir)
//   - codex: https://learn.chatgpt.com/docs/extend/mcp?surface=cli (`codex mcp add NAME -- CMD`, user config only;
//     the project's .codex/config.toml is read for trusted projects) and
//     https://learn.chatgpt.com/docs/build-skills (~/.agents/skills, .agents/skills)
//   - gemini: https://geminicli.com/docs/tools/mcp-server/ (`gemini mcp add --scope user|project`)
//     and https://geminicli.com/docs/cli/skills/ (~/.gemini/skills, .gemini/skills)
//   - cursor: https://cursor.com/docs/context/mcp (~/.cursor/mcp.json, .cursor/mcp.json) and
//     https://cursor.com/docs/context/skills (.cursor/skills, ~/.cursor/skills)
//   - copilot: https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers
//     (~/.copilot/mcp-config.json; the CLI reads .github/mcp.json in a project, not VS Code's
//     .vscode/mcp.json, whose key is "servers") and https://docs.github.com/en/copilot/concepts/agents/about-agent-skills
//     (.github/skills, ~/.copilot/skills)
var Agents = map[string]Agent{
	"claude": {Name: "claude",
		Remove:        []string{"claude", "mcp", "remove", "--scope", "user", "factory"},
		RemoveProject: []string{"claude", "mcp", "remove", "--scope", "project", "factory"},
		Add:           []string{"claude", "mcp", "add", "--scope", "user", "maku", "--", "{CMD}", "mcp"},
		AddProject:    []string{"claude", "mcp", "add", "--scope", "project", "maku", "--", "{CMD}", "mcp"},
		Direct:        []string{"claude", "mcp", "add", "--transport", "http", "--scope", "user", "--client-id", "{CLIENT_ID}", "--callback-port", "8976", "maku", "{MCP}"},
		DirectProject: []string{"claude", "mcp", "add", "--transport", "http", "--scope", "project", "--client-id", "{CLIENT_ID}", "--callback-port", "8976", "maku", "{MCP}"},
		DirectSnippet: claudeDirectJSON, SkillOverMCP: true,
		Snippet: mcpServersJSON, SnippetProject: mcpServersJSON,
		SnippetPath: "~/.claude.json", SnippetProjectPath: ".mcp.json",
		SkillDir: "~/.claude/skills", SkillProjectDir: ".claude/skills",
		CommandDir: "~/.claude/commands", CommandProjectDir: ".claude/commands"},
	"opencode": {Name: "opencode",
		Add:        []string{"opencode", "mcp", "add", "--global", "maku", "--", "{CMD}", "mcp"},
		AddProject: []string{"opencode", "mcp", "add", "maku", "--", "{CMD}", "mcp"},
		Snippet:    opencodeJSON, SnippetProject: opencodeJSON,
		SnippetPath: "~/.config/opencode/opencode.json", SnippetProjectPath: "opencode.json",
		SkillDir: "~/.agents/skills", SkillProjectDir: ".agents/skills",
		CommandDir: "~/.config/opencode/commands", CommandProjectDir: ".opencode/commands"},
	"codex": {Name: "codex",
		Remove:  []string{"codex", "mcp", "remove", "factory"},
		Add:     []string{"codex", "mcp", "add", "maku", "{ENV}", "--", "{CMD}", "mcp"},
		Snippet: codexTOML, SnippetProject: codexTOML,
		SnippetPath: "~/.codex/config.toml", SnippetProjectPath: ".codex/config.toml",
		SkillDir: "~/.agents/skills", SkillProjectDir: ".agents/skills"},
	"gemini": {Name: "gemini",
		Remove:        []string{"gemini", "mcp", "remove", "--scope", "user", "factory"},
		RemoveProject: []string{"gemini", "mcp", "remove", "--scope", "project", "factory"},
		Add:           []string{"gemini", "mcp", "add", "--scope", "user", "maku", "{CMD}", "mcp"},
		AddProject:    []string{"gemini", "mcp", "add", "--scope", "project", "maku", "{CMD}", "mcp"},
		Snippet:       mcpServersJSON, SnippetProject: mcpServersJSON,
		SnippetPath: "~/.gemini/settings.json", SnippetProjectPath: ".gemini/settings.json",
		SkillDir: "~/.gemini/skills", SkillProjectDir: ".gemini/skills",
		Note: "gemini connects a stdio server only in a trusted folder: accept its trust dialog the first time you run gemini there (saved in ~/.gemini/trustedFolders.json)."},
	"cursor": {Name: "cursor",
		Snippet: cursorJSON, SnippetProject: cursorJSON,
		SnippetPath: "~/.cursor/mcp.json", SnippetProjectPath: ".cursor/mcp.json",
		SkillDir: "~/.cursor/skills", SkillProjectDir: ".cursor/skills"},
	"copilot": {Name: "copilot",
		Snippet: copilotJSON, SnippetProject: copilotJSON,
		SnippetPath: "~/.copilot/mcp-config.json", SnippetProjectPath: ".github/mcp.json",
		SkillDir: "~/.copilot/skills", SkillProjectDir: ".github/skills"},
}

// LookupAgent finds the agent a setup argument names, or names the six.
func LookupAgent(name string) (Agent, error) {
	if a, ok := Agents[name]; ok {
		return a, nil
	}
	return Agent{}, fmt.Errorf("unknown client %q: one of %s", name, strings.Join(slices.Sorted(maps.Keys(Agents)), ", "))
}

func (a Agent) skillDir(project bool) string {
	if project {
		return a.SkillProjectDir
	}
	return a.SkillDir
}

func (a Agent) commandDir(project bool) string {
	if project {
		return a.CommandProjectDir
	}
	return a.CommandDir
}

// SkillDir is one directory agents read skills from, and the setup command that rewrites the
// maku-handoff copy in it: a doctor line names the client, not "<client>" (#627).
type SkillDir struct {
	Path  string
	Setup string // "maku setup opencode", or "maku setup codex (or opencode) --project" for a shared one
}

// SkillDirs is every directory an agent reads skills from, each once: every agent's SkillDir under
// home and SkillProjectDir under dir; an empty dir (no repository) has no project scope.
func SkillDirs(home, dir string) []SkillDir {
	var paths []string
	clients := map[string][]string{}
	project := map[string]bool{}
	for _, k := range slices.Sorted(maps.Keys(Agents)) {
		for _, p := range []string{Agents[k].SkillDir, Agents[k].SkillProjectDir} {
			if dir == "" && !strings.HasPrefix(p, "~/") {
				continue
			}
			s := Setup{Home: home, Dir: dir}.resolve(p)
			if _, seen := clients[s]; !seen {
				paths = append(paths, s)
			}
			clients[s] = append(clients[s], k)
			project[s] = !strings.HasPrefix(p, "~/")
		}
	}
	out := make([]SkillDir, 0, len(paths))
	for _, p := range paths {
		c := clients[p]
		cmd := "maku setup " + c[0]
		if len(c) > 1 {
			cmd += " (or " + strings.Join(c[1:], ", ") + ")"
		}
		if project[p] {
			cmd += " --project"
		}
		out = append(out, SkillDir{Path: p, Setup: cmd})
	}
	return out
}

// OpenCodeConfigs are the user-level OpenCode config files setup writes and the doctor reads.
func OpenCodeConfigs(home string) []string {
	return []string{filepath.Join(home, ".config", "opencode", "opencode.json"), filepath.Join(home, ".config", "opencode", "opencode.jsonc")}
}

// SetupCmd is the command the agent will run: maku when the PATH finds it, else the absolute path
// of this executable, so a binary that is not installed still works.
func SetupCmd(lookPath func(string) (string, error), executable func() (string, error)) string {
	if _, err := lookPath("maku"); err == nil {
		return "maku"
	}
	if p, err := executable(); err == nil {
		return p
	}
	return "maku"
}

// Setup is one `maku setup <agent>`: it registers `maku mcp` (or `maku mcp --advanced`) as `maku`
// through the agent's own CLI when that exists, rewrites an older `factory` entry in the agent's
// config to `maku`, sets the codemode flag on OpenCode's entry, else prints the snippet. Print
// writes and runs nothing.
type Setup struct {
	Agent             Agent
	Advanced, Project bool
	Print             bool
	Home, Dir         string // the home directory, and the repository
	Cmd, Version      string
	LookPath          func(string) (string, error)
	Run               func(ctx context.Context, argv []string) error
	Out               io.Writer
	// Capture runs argv and returns its output; nil skips the OpenCode service check.
	Capture func(ctx context.Context, argv []string) (string, error)
	// Ask puts a yes/no question to the developer; nil when there is no terminal.
	Ask func(prompt string) (bool, error)
	// RestartService restarts OpenCode's background service without asking (--restart-service).
	RestartService bool
	// Relay registers maku mcp even where the direct connection is proven and offered (--relay).
	Relay bool
	// MCPURL and MCPClientID are the broker's direct connection: its /mcp URL, and the public
	// client's id from its setup answer. An empty id means the broker does not offer it.
	MCPURL, MCPClientID string
	// XDGConfigHome, when absolute, is passed to Codex's stdio server (Codex scrubs it by default).
	XDGConfigHome string
}

// SkillPath is the directory this setup installs the maku-handoff skill in.
func (s Setup) SkillPath() string { return s.resolve(s.Agent.skillDir(s.Project)) }

// direct is whether this setup registers the broker's /mcp itself: the agent has a proven command,
// the broker offers the connection, and nothing asked for the relay. --advanced asks for it: the
// tools that work on the developer's disk live in maku mcp.
func (s Setup) direct() bool {
	return !s.Relay && !s.Advanced && s.MCPURL != "" && s.MCPClientID != "" && len(s.Agent.Direct) > 0
}

// fill replaces a direct command's or snippet's placeholders.
func (s Setup) fill(v string, quote bool) string {
	u, id := s.MCPURL, s.MCPClientID
	if quote {
		u, id = quoted(u), quoted(id)
	}
	return strings.ReplaceAll(strings.ReplaceAll(v, "{MCP}", u), "{CLIENT_ID}", id)
}

// resolve places a ~/ path under home and any other under dir.
func (s Setup) resolve(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(s.Home, rest)
	}
	return filepath.Join(s.Dir, p)
}

// quoted escapes cmd for the inside of a JSON or TOML basic string.
func quoted(cmd string) string {
	q := strconv.Quote(cmd)
	return q[1 : len(q)-1]
}

// Do runs the setup.
func (s Setup) Do(ctx context.Context) error {
	a := s.Agent
	argv, snippet, path := a.Add, a.Snippet, a.SnippetPath
	if s.Project {
		argv, snippet, path = a.AddProject, a.SnippetProject, a.SnippetProjectPath
	}
	direct := s.direct()
	if direct {
		argv, snippet = a.Direct, s.fill(a.DirectSnippet, true)
		if s.Project {
			argv = a.DirectProject
		}
	}
	if s.Advanced {
		snippet = strings.ReplaceAll(snippet, `["mcp"]`, `["mcp", "--advanced"]`)
		snippet = strings.ReplaceAll(snippet, `["{CMD}", "mcp"]`, `["{CMD}", "mcp", "--advanced"]`)
	}
	snippet = strings.ReplaceAll(snippet, "{CMD}", quoted(s.Cmd))
	if a.Name == "codex" {
		if xdg := s.codexXDG(); xdg != "" {
			snippet += fmt.Sprintf("env = { XDG_CONFIG_HOME = \"%s\" }\n", quoted(xdg))
		}
	}
	expanded := make([]string, 0, len(argv)+2)
	for _, v := range argv {
		switch v {
		case "{CMD}":
			expanded = append(expanded, s.Cmd)
		case "{ENV}":
			if xdg := s.codexXDG(); xdg != "" {
				expanded = append(expanded, "--env", "XDG_CONFIG_HOME="+xdg)
			}
		default:
			if direct {
				expanded = append(expanded, s.fill(v, false))
			} else {
				expanded = append(expanded, v)
			}
		}
	}
	argv = expanded
	if len(argv) > 0 && s.Advanced {
		argv = append(argv, "--advanced")
	}
	skillDir := a.skillDir(s.Project)
	warn := s.warning(path)
	if s.Print {
		if err := s.print(argv, snippet, path, skillDir, warn, direct); err != nil {
			return err
		}
		return s.printLegacy()
	}
	if direct && a.SkillOverMCP {
		if _, err := fmt.Fprintf(s.Out, "%s loads the maku-handoff skill from the broker: no copy is written\n", a.Name); err != nil {
			return err
		}
	} else {
		if fi, err := os.Lstat(s.resolve(skillDir)); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink: refusing to install the skill through it", s.resolve(skillDir))
		}
		// The skill first: a failed install leaves nothing half set up, and a second run refreshes it.
		paths, err := skill.Install(s.resolve(skillDir), s.Version)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(s.Out, "installed the maku-handoff skill in %s (%d files)\n", s.resolve(skillDir), len(paths)); err != nil {
			return err
		}
	}
	if cd := a.commandDir(s.Project); cd != "" {
		p, err := skill.InstallCommand(s.resolve(cd))
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(s.Out, "installed the /maku command in %s: /maku handoff, /maku task, /maku inbox\n", p); err != nil {
			return err
		}
	}
	if err := s.removeLegacy(); err != nil {
		return err
	}
	rewritten, err := s.rewriteFactory(s.resolve(path))
	if err != nil {
		return err
	}
	if len(argv) > 0 {
		if _, err := s.LookPath(argv[0]); err != nil {
			if _, err := fmt.Fprintf(s.Out, "%s is not on the PATH, so nothing registered the server.\n", argv[0]); err != nil {
				return err
			}
			argv = nil
		}
	}
	if len(argv) > 0 {
		line := "registered the maku MCP server: " + strings.Join(argv, " ")
		if direct {
			line = "registered the maku MCP server (direct, no maku in between): " + strings.Join(argv, " ") +
				"\nyour agent opens the browser to sign in on its first call"
		}
		if p := s.resolve(path); !direct && s.opencodeRegistered(p, argv) {
			// `opencode mcp add` rewrites the entry every time, dropping codemode and the timeout,
			// so running it again would rewrite a config that needs no change (#627).
			line = "the maku MCP server is already registered in " + p
		} else if err := s.Run(ctx, argv); err != nil {
			if !alreadyRegistered(err) {
				return fmt.Errorf("%s: %w", strings.Join(argv, " "), err)
			}
			line = "the maku MCP server is already registered: " + strings.Join(argv, " ") + " refused a duplicate, which is fine"
			if p := s.resolve(path); legacyCommand(p) {
				line = LegacyEntry{Agent: a, Project: s.Project, Path: p}.Fix()
			}
		}
		if _, err := fmt.Fprintln(s.Out, line); err != nil {
			return err
		}
		if !direct {
			if err := s.opencodeCodeMode(snippetPath(s, path)); err != nil {
				return err
			}
			if err := s.opencodeService(ctx); err != nil {
				return err
			}
		}
		if err := s.codexTimeout(s.resolve(path), path); err != nil {
			return err
		}
	} else if !rewritten {
		if err := s.printSnippet(snippet, path); err != nil {
			return err
		}
	}
	if len(a.Direct) > 0 && !s.Relay && !s.Advanced && s.MCPClientID == "" {
		if _, err := fmt.Fprintf(s.Out, "to connect %s to the broker itself, run maku configure --url <rooms URL> again once its operator has turned the direct connection on\n", a.Name); err != nil {
			return err
		}
	}
	_, err = io.WriteString(s.Out, s.notes(warn))
	return err
}

// legacyDirs are the skill and command directories this setup writes to, resolved: where an
// install from before the rename may still sit. The command directory is empty for an agent with
// no slash commands.
func (s Setup) legacyDirs() (skillDir, commandDir string) {
	if cd := s.Agent.commandDir(s.Project); cd != "" {
		commandDir = s.resolve(cd)
	}
	return s.resolve(s.Agent.skillDir(s.Project)), commandDir
}

// removeLegacy removes the factory-handoff skill and the /factory command maku setup wrote before
// the rename, in the directories this setup just wrote to, and prints one line per path: removed,
// or left because maku did not write it.
func (s Setup) removeLegacy() error {
	removed, kept, err := skill.RemoveLegacy(s.legacyDirs())
	if err != nil {
		return fmt.Errorf("remove the factory-handoff skill and the /factory command: %w", err)
	}
	for _, p := range removed {
		if _, err := fmt.Fprintf(s.Out, "removed %s\n", p); err != nil {
			return err
		}
	}
	for _, p := range kept {
		if _, err := fmt.Fprintf(s.Out, "left %s: not written by maku\n", p); err != nil {
			return err
		}
	}
	return nil
}

// printLegacy is removeLegacy under --print: it names what setup would remove, and removes nothing.
func (s Setup) printLegacy() error {
	ours, _, err := skill.FindLegacy(s.legacyDirs())
	if err != nil {
		return err
	}
	for _, p := range ours {
		if _, err := fmt.Fprintf(s.Out, "setup removes %s (installed before maku's rename)\n", p); err != nil {
			return err
		}
	}
	return nil
}

// clientAgents maps the name a coding client gives itself at initialize to the agent maku setup
// knows it as, where the two differ: Claude Code says claude-code, Codex says codex-mcp-client,
// and OpenCode before 2.3.0 said cli.
var clientAgents = map[string]string{"claude-code": "claude", "codex-mcp-client": "codex", "cli": "opencode"}

// AgentForClient is the agent a `maku doctor --client` value names: a setup name, or the name the
// client gives itself at initialize. false: maku setup knows no such client.
func AgentForClient(name string) (Agent, bool) {
	if alias, ok := clientAgents[name]; ok {
		name = alias
	}
	a, ok := Agents[name]
	return a, ok
}

// rewriteFactory rewrites a legacy `factory` MCP server entry in resolvedPath to `maku` and prints
// a note; when resolvedPath is absent, not plain JSON/TOML, or holds no `factory` entry, it leaves
// the file untouched and reports false.
func (s Setup) rewriteFactory(resolvedPath string) (bool, error) {
	b, err := os.ReadFile(filepath.Clean(resolvedPath))
	if err != nil {
		return false, nil //nolint:nilerr // absent or unreadable config is left alone
	}
	if strings.HasSuffix(resolvedPath, ".toml") {
		out, ok := s.rewriteFactoryTOML(string(b))
		if !ok {
			return false, nil
		}
		if err := os.WriteFile(resolvedPath, []byte(out), 0o644); err != nil { //nolint:gosec // a config the developer owns
			return false, err
		}
		_, err := fmt.Fprintf(s.Out, "rewrote the factory MCP server entry in %s to maku\n", resolvedPath)
		return true, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var cfg map[string]any
	if err := dec.Decode(&cfg); err != nil {
		return false, nil //nolint:nilerr // commented JSON is not ours to rewrite
	}
	servers := mapAt(cfg, "mcpServers")
	if s.Agent.Name == "opencode" {
		servers = mapAt(mapAt(cfg, "mcp"), "servers")
	}
	if servers == nil {
		return false, nil
	}
	raw, hasFactory := servers["factory"]
	if !hasFactory {
		return false, nil
	}
	entry := map[string]any{}
	if prev, ok := raw.(map[string]any); ok {
		maps.Copy(entry, prev)
	}
	if s.Agent.Name == "opencode" {
		cmd := []string{s.Cmd, "mcp"}
		if s.Advanced {
			cmd = append(cmd, "--advanced")
		}
		entry["type"] = "local"
		entry["command"] = cmd
		entry["codemode"] = false
		if executionTimeout(entry) < opencodeExecutionTimeout {
			t := map[string]any{}
			if old, ok := entry["timeout"].(map[string]any); ok {
				maps.Copy(t, old)
			}
			t["execution"] = opencodeExecutionTimeout
			entry["timeout"] = t
		}
	} else {
		args := []string{"mcp"}
		if s.Advanced {
			args = append(args, "--advanced")
		}
		entry["command"] = s.Cmd
		entry["args"] = args
	}
	servers["maku"] = entry
	delete(servers, "factory")
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(resolvedPath, append(out, '\n'), 0o644); err != nil { //nolint:gosec // a config the developer owns
		return false, err
	}
	_, err = fmt.Fprintf(s.Out, "rewrote the factory MCP server entry in %s to maku\n", resolvedPath)
	return true, err
}

func (s Setup) rewriteFactoryTOML(doc string) (string, bool) {
	lines := strings.Split(doc, "\n")
	var kept []string
	inFactory, hasFactory, hasMaku := false, false, false
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "[") {
			switch {
			case trimmed == "[mcp_servers.factory]" || strings.HasPrefix(trimmed, "[mcp_servers.factory."):
				inFactory, hasFactory = true, true
				continue
			case trimmed == "[mcp_servers.maku]":
				inFactory, hasMaku = false, true
			default:
				inFactory = false
			}
		}
		if !inFactory {
			kept = append(kept, l)
		}
	}
	if !hasFactory {
		return "", false
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if !hasMaku {
		args := `["mcp"]`
		if s.Advanced {
			args = `["mcp", "--advanced"]`
		}
		block := fmt.Sprintf("[mcp_servers.maku]\ncommand = %q\nargs = %s\n", s.Cmd, args)
		if out == "" {
			return block, true
		}
		return out + "\n\n" + block, true
	}
	return out + "\n", true
}

// snippetPath is the resolved config file a setup edits or tells the developer about.
func snippetPath(s Setup, path string) string { return s.resolve(path) }

// opencodeExecutionTimeout is the tool execution timeout (ms) setup writes: the form issue_file shows
// waits for a human, and OpenCode cut it with "context deadline exceeded".
const opencodeExecutionTimeout = 900000

// executionTimeout is mcp.servers.<factory>.timeout.execution in ms, 0 when absent.
func executionTimeout(factory map[string]any) float64 {
	t, _ := factory["timeout"].(map[string]any)
	switch v := t["execution"].(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// opencodeCodeMode sets "codemode": false on mcp.servers.maku of the config `opencode mcp add`
// just wrote, keeping the rest of the file. It refuses a file that is not plain JSON (comments),
// telling the developer what to add instead.
func (s Setup) opencodeCodeMode(path string) error {
	if s.Agent.Name != "opencode" {
		return nil
	}
	tell := func(why string) error {
		_, err := fmt.Fprintf(s.Out, "%s: %s: add \"codemode\": false and \"timeout\": {\"execution\": 900000} to mcp.servers.maku yourself, or OpenCode's Code Mode (which an execute deny rule turns off) may hide Maku's tools, and its tool timeout may cut start's form\n", path, why)
		return err
	}
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return tell("not found")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var cfg map[string]any
	if err := dec.Decode(&cfg); err != nil {
		return tell("not plain JSON, left untouched")
	}
	servers := mapAt(mapAt(cfg, "mcp"), "servers")
	entry, ok := servers["maku"].(map[string]any)
	if !ok {
		return tell("no mcp.servers.maku")
	}
	changed := false
	if entry["codemode"] != false {
		entry["codemode"], changed = false, true
	}
	if executionTimeout(entry) < opencodeExecutionTimeout {
		t := map[string]any{}
		switch old := entry["timeout"].(type) {
		case map[string]any:
			t = old
		case json.Number: // a v1-style number: the catalog's
			t["catalog"] = old
		}
		t["execution"], changed = opencodeExecutionTimeout, true
		entry["timeout"] = t
	}
	if !changed {
		return nil
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil { //nolint:gosec // a config the developer owns
		return err
	}
	_, err = fmt.Fprintf(s.Out, "set \"codemode\": false and timeout.execution %d on mcp.servers.maku in %s: its tools stay on OpenCode's native list, and start's form can wait for you\n", opencodeExecutionTimeout, path)
	return err
}

// opencodeRegistered is whether OpenCode's config at path already holds mcp.servers.maku running the
// command argv registers (what follows its "--"), with codemode off and the execution timeout set:
// then the add would change nothing setup keeps.
func (s Setup) opencodeRegistered(path string, argv []string) bool {
	if s.Agent.Name != "opencode" {
		return false
	}
	i := slices.Index(argv, "--")
	if i < 0 {
		return false
	}
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return false
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) != nil {
		return false
	}
	entry := mapAt(mapAt(mapAt(cfg, "mcp"), "servers"), "maku")
	cmd, _ := entry["command"].([]any)
	if entry["type"] != "local" || entry["codemode"] != false || executionTimeout(entry) < opencodeExecutionTimeout || len(cmd) != len(argv)-i-1 {
		return false
	}
	for j, a := range argv[i+1:] {
		if cmd[j] != a {
			return false
		}
	}
	return true
}

// mapAt is m[key] as an object, nil when it is not one.
func mapAt(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

// opencodeService tells a developer whose OpenCode background service is running that it keeps the
// config it started with: sessions attached to it have no factory tools, though `opencode mcp list`
// says connected. It restarts the service only on a yes, never silently, since other sessions may be
// attached. Without the binary's service subcommand it prints the hint alone.
func (s Setup) opencodeService(ctx context.Context) error {
	if s.Agent.Name != "opencode" || s.Capture == nil {
		return nil
	}
	const restart = "opencode service restart"
	out, err := s.Capture(ctx, []string{"opencode", "service", "status"})
	if err != nil {
		_, err = fmt.Fprintf(s.Out, "could not check %q: if you use OpenCode's background service, run `%s` so its sessions see the factory tools\n", "opencode service status", restart)
		return err
	}
	if !strings.Contains(out, "://") { // status prints the service's URL while it runs
		return nil
	}
	if _, err := fmt.Fprintf(s.Out, "OpenCode's background service is running (%s) and keeps the config it started with: sessions attached to it have no factory tools until it restarts (`%s`, which also disconnects them).\n", OneLine(out), restart); err != nil {
		return err
	}
	yes := s.RestartService
	if !yes && s.Ask != nil {
		var aerr error
		if yes, aerr = s.Ask("Restart it now? Other OpenCode sessions attached to it will be disconnected. [y/N] "); aerr != nil {
			return aerr
		}
	}
	if !yes {
		_, err := fmt.Fprintln(s.Out, "not restarted: run it yourself when no session needs the service")
		return err
	}
	if err := s.Run(ctx, []string{"opencode", "service", "restart"}); err != nil {
		return fmt.Errorf("opencode service restart: %w", err)
	}
	_, err = fmt.Fprintln(s.Out, "restarted OpenCode's background service")
	return err
}

// alreadyRegistered reads the CLI's refusal of a duplicate name. The CLIs have no scope-exact
// "is it there" query (claude mcp get ignores the scope), so the add's own answer decides.
func alreadyRegistered(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "already exists") || strings.Contains(m, "already configured")
}

// warning is set when the snippet to commit names this machine's executable.
func (s Setup) warning(path string) string {
	if !s.Project || !filepath.IsAbs(s.Cmd) {
		return ""
	}
	return fmt.Sprintf("warning: %s names %s, which your teammates' checkouts will not have: put maku on the PATH and run setup again, or keep this file out of git.\n", path, s.Cmd)
}

// notes is what follows the setup: the warning, then the agent's own note.
func (s Setup) notes(warn string) string {
	if s.Agent.Note == "" {
		return warn
	}
	return warn + s.Agent.Note + "\n"
}

func (s Setup) printSnippet(snippet, path string) error {
	_, err := fmt.Fprintf(s.Out, "add this to %s (maku setup never edits a config):\n\n%s", path, snippet)
	return err
}

func (s Setup) print(argv []string, snippet, path, skillDir, warn string, direct bool) error {
	var errs []error
	if len(argv) > 0 {
		codexNote := ""
		if s.Agent.Name == "codex" {
			codexNote = fmt.Sprintf("\n  and sets tool_timeout_sec = %d in [mcp_servers.maku] in %s", codexToolTimeoutSec, path)
		}
		_, err := fmt.Fprintf(s.Out, "with %s on the PATH, setup runs:\n  %s%s\n\notherwise: ", argv[0], strings.Join(argv, " "), codexNote)
		errs = append(errs, err)
	}
	errs = append(errs, s.printSnippet(snippet, path))
	extra := ""
	if cd := s.Agent.commandDir(s.Project); cd != "" {
		extra = fmt.Sprintf("and the /maku command (handoff, task, inbox) in %s\n", cd)
	}
	skillLine := fmt.Sprintf("setup installs the maku-handoff skill in %s", skillDir)
	if direct && s.Agent.SkillOverMCP {
		skillLine = fmt.Sprintf("setup writes no skill copy: %s loads maku-handoff from the broker", s.Agent.Name)
	}
	_, err := fmt.Fprintf(s.Out, "\n%s\n%s%s", skillLine, extra, s.notes(warn))
	return errors.Join(append(errs, err)...)
}

// LegacyEntry is an agent's factory MCP entry that still runs roomctl. `maku setup` cannot replace
// it, since the agent's CLI refuses a duplicate name, and it breaks once the old binary is gone.
type LegacyEntry struct {
	Agent   Agent
	Project bool
	Path    string // the config file that holds it
}

// Fix is one line: where the stale entry is, and the commands that replace it with maku's.
func (e LegacyEntry) Fix() string {
	rm := e.Agent.Remove
	if e.Project {
		rm = e.Agent.RemoveProject
	}
	step := "delete the factory entry from " + e.Path
	if len(rm) > 0 {
		step = "run " + strings.Join(rm, " ")
	}
	setup := "maku setup " + e.Agent.Name
	if e.Project {
		setup += " --project"
	}
	return fmt.Sprintf("%s: the factory MCP server still runs roomctl, maku's old name: %s, then %s", e.Path, step, setup)
}

// LegacyEntries is every agent config, under home and under the repository top dir (skipped when
// empty), whose factory entry still runs roomctl.
func LegacyEntries(home, dir string) []LegacyEntry {
	var out []LegacyEntry
	for _, k := range slices.Sorted(maps.Keys(Agents)) {
		a := Agents[k]
		for _, project := range []bool{false, true} {
			p := a.SnippetPath
			if project {
				p = a.SnippetProjectPath
			}
			s := Setup{Home: home, Dir: dir}
			if p == "" || (dir == "" && !strings.HasPrefix(p, "~/")) {
				continue
			}
			if r := s.resolve(p); legacyCommand(r) {
				out = append(out, LegacyEntry{Agent: a, Project: project, Path: r})
			}
		}
	}
	return out
}

// legacyCommand reports whether the agent config at path has a factory entry whose command is
// legacyName, in any of the shapes setup writes: mcpServers.factory.command (claude, gemini, cursor,
// copilot), mcp.servers.factory.command as an array (opencode), or [mcp_servers.factory] (codex).
// A file it cannot read or parse (JSON with comments) is not one.
func legacyCommand(path string) bool {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return false
	}
	if strings.HasSuffix(path, ".toml") {
		return legacyTOML(string(b))
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) != nil {
		return false
	}
	for _, f := range []map[string]any{mapAt(mapAt(cfg, "mcpServers"), "factory"), mapAt(mapAt(mapAt(cfg, "mcp"), "servers"), "factory")} {
		switch c := f["command"].(type) {
		case string:
			if isRoomctl(c) {
				return true
			}
		case []any:
			if len(c) > 0 {
				if s, ok := c[0].(string); ok && isRoomctl(s) {
					return true
				}
			}
		}
	}
	return false
}

// legacyTOML reads `command` in codex's [mcp_servers.factory] table, the one shape setup writes.
func legacyTOML(doc string) bool {
	in := false
	for line := range strings.SplitSeq(doc, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == "[mcp_servers.factory]"
			continue
		}
		if k, v, ok := strings.Cut(line, "="); in && ok && strings.TrimSpace(k) == "command" {
			if c, err := strconv.Unquote(strings.TrimSpace(v)); err == nil {
				return isRoomctl(c)
			}
		}
	}
	return false
}

// isRoomctl is whether cmd runs the roomctl binary, by name or by path.
func isRoomctl(cmd string) bool { return filepath.Base(cmd) == legacyName }
