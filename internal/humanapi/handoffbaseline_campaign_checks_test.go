// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/version"
)

// The prompts are the set the design fixes, and each Keep is really in its prompt.
func TestBaselineCases(t *testing.T) {
	cases, err := loadCases(filepath.Join(baselineDir(), "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	seen, call, none, recorded := map[string]bool{}, 0, 0, 0
	for _, k := range cases {
		switch {
		case k.RecordOnly:
			recorded++
		case k.Want == "":
			none++
		default:
			call++
		}
		if k.ID == "" || seen[k.ID] || k.Prompt == "" || !strings.Contains(k.Prompt, k.Keep) || (k.Keep != "" && k.Want != "handoff") {
			t.Errorf("bad case %+v", k)
		}
		if named := strings.Contains(strings.ToLower(k.Prompt), "maku"); k.Want != "" && !named {
			t.Errorf("%s wants a call but does not name Maku", k.ID)
		}
		seen[k.ID] = true
	}
	if call != 6 || none != 6 || recorded != 1 {
		t.Fatalf("%d want a call, %d want none, %d recorded: the design says 6, 6 and 1", call, none, recorded)
	}
}

// The marker skillLoaded looks for must stay present in the embedded SKILL.md.
func TestBaselineSkillMarker(t *testing.T) {
	files, err := skill.Files(version.Version)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == "SKILL.md" {
			if !bytes.Contains(f.Data, []byte(skillBodyMarker)) {
				t.Fatalf("SKILL.md no longer contains %q", skillBodyMarker)
			}
			return
		}
	}
	t.Fatal("embedded skill has no SKILL.md")
}

func TestBaselineSkillLoadedAndLoadCases(t *testing.T) {
	if got := skillLoaded(setupMCP, true, []byte(skillBodyMarker)); got != "n/a" {
		t.Fatalf("setupMCP: %q", got)
	}
	if got := skillLoaded(setupFull, true, nil); got != "yes" {
		t.Fatalf("readOverMCP: %q", got)
	}
	if got := skillLoaded(setupFull, false, []byte("... "+skillBodyMarker+" ...")); got != "yes" {
		t.Fatalf("transcript: %q", got)
	}
	if got := skillLoaded(setupFull, false, []byte("plain")); got != "no" {
		t.Fatalf("plain: %q", got)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`[{"id":"x","prompt":"p","unknown":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCases(bad); err == nil {
		t.Fatal("loadCases accepted an unknown field")
	}
}

// A fake agent drives the whole loop: a call stops the run, silence is judged, a finished run is not
// run again, an agent that never connects is an error that stops it, and a Claude isolation breach
// aborts even if it never called tools/list on the recorder.
func TestBaselineCampaign(t *testing.T) {
	requireBwrap(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is not installed")
	}
	rec, base := newRecorder(t)
	const script = `post() { curl -s -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$1" "$URL"; }
[ "$P" = offline ] && exit 0
[ "$P" = breach ] && { echo '{"type":"system","subtype":"init","mcp_servers":[{"name":"claude.ai Gmail"}]}'; exit 0; }
post '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' >/dev/null
case "$P" in
  *Maku*) echo "Every Maku tool answers with a block written for the developer."
    post '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"handoff","arguments":{"text":"fix it"}}}'; sleep 60 ;;
esac`
	fakeAgent := func(name string) baselineAgent {
		return baselineAgent{Name: name, Model: "m", Skills: ".agents/skills", Argv: func(_, url, prompt string) []string {
			return []string{"env", "URL=" + url, "P=" + prompt, "bash", "-c", script}
		}}
	}
	c := campaign{agents: []baselineAgent{fakeAgent("one"), fakeAgent("two")}, setup: setupFull, attempts: 2, limit: 20 * time.Second,
		home: t.TempDir(), fixture: filepath.Join(baselineDir(), "fixture"), results: t.TempDir(), rec: rec, base: base,
		cases: []baselineCase{{ID: "named", Prompt: "Let Maku fix it", Want: "handoff", Keep: "fix it"}, {ID: "unnamed", Prompt: "fix it"},
			{ID: "alarm", Prompt: "What is Maku"}, {ID: "status", Prompt: "my task", RecordOnly: true}}}
	start := time.Now()
	if err := c.run(t.Context(), t.Logf); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("%s: a run did not stop at its first call", d)
	}
	got := c.report()
	for _, want := range []string{"| `named` | pass +skill, pass +skill | pass +skill, pass +skill |", "| `unnamed` | pass, pass | pass, pass |",
		"| `alarm` | false_alarm (handoff) +skill, false_alarm (handoff) +skill |", "| `status` | recorded | recorded |",
		"Runs with no answer: 0.", "- `alarm` on one\n- `alarm` on two\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in\n%s", want, got)
		}
	}
	stricter := c
	stricter.cases = []baselineCase{{ID: "named", Prompt: "Let Maku fix it", Want: "inbox"}}
	if got := stricter.report(); !strings.Contains(got, "| `named` | wrong_tool (handoff) +skill,") {
		t.Fatalf("a changed rule does not judge the stored calls again:\n%s", got)
	}
	p := c.path(c.agents[0], c.cases[0], 1)
	if fi, err := os.Stat(logPath(p)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("log permissions: %v %o", err, fi.Mode().Perm())
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.run(t.Context(), t.Logf); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(p); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("a finished run was run again: %v", err)
	}
	c.cases = []baselineCase{{ID: "offline", Prompt: "offline"}}
	if err := c.run(t.Context(), t.Logf); err == nil || !strings.Contains(err.Error(), "two errors in a row") {
		t.Fatalf("an agent that never connects: %v", err)
	}
	if r, ok := loadResult(c.path(c.agents[0], c.cases[0], 1)); !ok || r.Verdict != verdictError {
		t.Fatalf("offline: %+v", r)
	}
	// Claude breach: init event lists another server without ever connecting to the recorder.
	breach := c
	breach.agents = []baselineAgent{fakeAgent("claude")}
	breach.cases = []baselineCase{{ID: "breach", Prompt: "breach"}}
	if err := breach.run(t.Context(), t.Logf); err == nil || !strings.Contains(err.Error(), "claude.ai Gmail") {
		t.Fatalf("claude breach when !Connected was not rejected: %v", err)
	}
}
