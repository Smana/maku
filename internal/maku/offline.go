// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/version"
)

// cause is why the broker did not answer a request, as the relay tells the developer: one of a
// closed set, so a result never carries a transport's own words.
type cause string

const (
	causeNone        cause = ""            // the broker answered, with a result or its own JSON-RPC error
	causeSignedOut   cause = "signed_out"  // no token to send, or the broker refused the one sent
	causeUnreachable cause = "unreachable" // no answer, or a 5xx from what sits in front of the broker
	causeTurnedOff   cause = "turned_off"  // the broker serves no /mcp
	causeWrongToken  cause = "wrong_token" // a token that is not maku's
	causeRefused     cause = "refused"     // any other refusal: said in the refusal's own words
)

// causeOf reads err, a relay's failure, as its cause.
func causeOf(err error) cause {
	var refused *Refusal
	var rel relayed
	switch {
	case err == nil, errors.As(err, &rel):
		return causeNone
	case errors.Is(err, errToken):
		return causeSignedOut
	case !errors.As(err, &refused):
		return causeUnreachable
	case refused.Code == http.StatusUnauthorized && refused.Reason == "":
		return causeSignedOut
	case refused.Reason == mcpNeedsMaku || refused.Reason == mcpNeedsRoomctl:
		return causeWrongToken
	case refused.Code == http.StatusNotFound:
		return causeTurnedOff
	case refused.Code >= http.StatusInternalServerError:
		return causeUnreachable
	}
	return causeRefused
}

// The results the relay adds of its own: a code for the model, a sentence for the developer.
const (
	codeSignedOutTerminal = "signed_out_terminal"
	textSignedOutTerminal = "**You are signed out of Maku.** Run `maku login` in a terminal, then ask again. No restart is needed."
	textUnreachable       = "**Maku cannot be reached right now.** Try again in a moment. If it keeps failing, `maku doctor` says why."
	textTurnedOff         = "**Maku's tools are turned off on this deployment.** Ask whoever runs Maku to turn them on (setting: `human.mcp.enabled`)."
	textWrongToken        = "**This login cannot use Maku's tools.** Run `maku login` in a terminal to sign in again." //nolint:gosec // user-facing message, not a credential
)

// said is a tools/call result the developer reads: isError, the sentence, and its code as
// structuredContent. next, when there is one, is the model's one step: in structuredContent and as
// a last text block, as handoff's results carry it.
func said(code, text, next string) map[string]any {
	sc := map[string]string{"code": code}
	content := []map[string]string{{"type": "text", "text": text}}
	if next != "" {
		sc["next"] = next
		content = append(content, map[string]string{"type": "text", "text": "next: " + next})
	}
	return map[string]any{"isError": true, "content": content, "structuredContent": sc}
}

// causeResult is the tools/call result for a call the broker did not answer.
func causeResult(err error) map[string]any {
	switch c := causeOf(err); c {
	case causeSignedOut:
		return said(codeSignedOutTerminal, textSignedOutTerminal, "")
	case causeUnreachable:
		return said(string(c), textUnreachable, nextDoctor)
	case causeTurnedOff:
		return said(string(c), textTurnedOff, "")
	case causeWrongToken:
		return said(string(c), textWrongToken, "")
	}
	return mcpwire.ToolError(explainRelay(err))
}

// relayProtocols are the initialize-based revisions the relay answers a handshake in itself,
// oldest first: the two the broker's /mcp serves.
var relayProtocols = []string{"2025-06-18", urlMode}

// localInitialize is the handshake the relay answers when the broker did not: the client's revision
// when the relay knows it, else the oldest; the tool list declared changeable, so the client reads
// it again once the broker is back; and the instructions the broker gives.
func localInitialize(asked string) map[string]any {
	v := relayProtocols[0]
	if slices.Contains(relayProtocols, asked) {
		v = asked
	}
	return map[string]any{"protocolVersion": v,
		"capabilities": map[string]any{"tools": map[string]bool{"listChanged": true}},
		"serverInfo":   map[string]string{"name": "maku", "version": version.Version},
		"instructions": mcpwire.Instructions}
}

// wentOffline keeps why the relay answered for the broker, and logs the cause alone.
func (r *Relay) wentOffline(err error) {
	c := causeOf(err)
	if c == causeNone { // the broker's own JSON-RPC error to a handshake
		c = causeRefused
	}
	r.mu.Lock()
	changed := r.offline != c
	r.offline = c
	r.mu.Unlock()
	if changed {
		r.log().Info("offline", "cause", string(c))
	}
}

// backOnline forgets the offline cause on the broker's first answer. With notify it tells the
// client, once, that the tool list it holds may be the relay's own.
func (r *Relay) backOnline(notify bool) {
	r.mu.Lock()
	was := r.offline
	r.offline = causeNone
	r.mu.Unlock()
	if was != causeNone && notify {
		r.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
	}
}

// maxToolsFile bounds the saved tool list the relay reads back.
const maxToolsFile = 1 << 20

// toolsFile is where the relay keeps the last tool list the broker gave it, beside the capabilities
// record: one file per surface, since --advanced lists more.
func toolsFile(dir string, advanced bool) string {
	if advanced {
		return filepath.Join(dir, "tools-advanced.json")
	}
	return filepath.Join(dir, "tools-default.json")
}

// saveTools keeps the list just served, owner-only and renamed into place. A relay with no
// directory (a probe) keeps none, and a write error never fails the list.
func (r *Relay) saveTools(res json.RawMessage) {
	if r.Dir == "" {
		return
	}
	if err := writeFile(toolsFile(r.Dir, r.Advanced), res); err != nil {
		r.log().Warn("tool list not saved", "err", err)
	}
}

// offlineTools is the list served while the broker does not answer: the last one it gave, else the
// everyday tools by name.
func (r *Relay) offlineTools() json.RawMessage {
	if r.Dir != "" {
		b, err := os.ReadFile(filepath.Clean(toolsFile(r.Dir, r.Advanced)))
		var list struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if err == nil && len(b) <= maxToolsFile && json.Unmarshal(b, &list) == nil && len(list.Tools) > 0 {
			return b
		}
	}
	return stubTools(r.Advanced)
}

// stubDescriptions are the broker's everyday tools as the relay lists them before it has ever seen
// the broker's own list: a name and one line each, matching mcpwire.ToolOrder.
var stubDescriptions = [][2]string{
	{mcpwire.Start, "Start a planned task after the developer confirms."},
	{mcpwire.Wait, "Follow a task or project until it needs the developer, opens a pull request, mentions them, or ends."},
	{mcpwire.Answer, "Answer a task's question or leave a note for its next run."},
	{mcpwire.Cancel, "Stop one of your tasks after the developer confirms."},
	{mcpwire.Task, "Use to see where one task stands, what it needs and what changed since you last asked."},
	{mcpwire.Inbox, "Use to see what is waiting for the developer across their tasks or team."},
	{mcpwire.Handoff, "Use ONLY when the developer explicitly asks Maku to do a piece of work — never for generic background work, unnamed tasks/TODOs, or plain GitHub issues."},
	{mcpwire.Project, "List open projects or inspect one project's progress, members, authors, pull requests, and needs."},
}

// stubTools lists the everyday tools with no saved list to serve: each takes any object, so a call
// with any arguments reaches the relay and can start the sign-in. With --advanced the local tools
// are appended.
func stubTools(advanced bool) json.RawMessage {
	tools := make([]any, 0, len(stubDescriptions))
	for _, d := range stubDescriptions {
		tools = append(tools, map[string]any{"name": d[0], "description": d[1], "inputSchema": map[string]any{"type": "object"}})
	}
	raw, _ := json.Marshal(map[string]any{"tools": tools})
	if advanced {
		if res, err := withLocalTools(raw); err == nil {
			return res
		}
	}
	return raw
}
