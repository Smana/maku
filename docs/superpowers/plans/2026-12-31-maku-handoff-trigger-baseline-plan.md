# maku-handoff Trigger Baseline Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Know whether Claude Code, Codex and OpenCode make the right first Maku call for 12 prompts, and none when there should be none.

**Architecture:** Go test files kept outside maku are compiled into `internal/humanapi` through `go test -overlay`, so they reach maku's real `/mcp` handler and the checkout is never written. A recorder in front of the handler records and answers every `tools/call`. Each agent runs in a bubblewrap sandbox that hides the owner's logins, skills and MCP servers.

**Tech Stack:** Go (standard library and maku's own packages), bash, bubblewrap, git, curl (tests only).

**Spec:** [2026-12-31-maku-handoff-trigger-baseline-design.md](../specs/2026-12-31-maku-handoff-trigger-baseline-design.md)

**State of the code below:** Tasks 1 to 4 were built and passed in this order in a throwaway copy, against `f206a52d`. No model was called, so what a real agent does (Task 5) is unproven.

## Global Constraints

- Everything lives in `/home/smana/Sources/maku-handoff-baseline`, a local git repository that is never pushed. Nothing is written to the maku checkout before Task 8.
- **No model call before the owner has approved the 13 prompts** (Task 5, step 1).
- Never run a command with `HOME=...` or `env -i`. The sandbox hides paths; it never changes `HOME`.
- An agent must never reach the real Maku, or a GitHub login.
- Every `.go` file, the fixture's included, starts with `// SPDX-License-Identifier: Apache-2.0`.
- Standard library `testing` only, tables with `t.Run`, failing test first.
- One run at a time for each agent, three agents side by side at most, under the 8 GB cap in `run.sh`.
- Commit messages are in English, with no co-author line.
- Needs `bwrap`, `git`, `curl`, `systemd-run`, and the three agents on `PATH`.

## File Structure

| File | Holds |
|---|---|
| `run.sh` | Compiles `src/` into a maku checkout through an overlay, under a memory cap |
| `cases.json` | The 13 prompts and what each wants |
| `fixture/` | The `acme/shop` repository each run works in |
| `src/judge_test.go` | The pass rule and the threshold: pure |
| `src/recorder_test.go` | The real `/mcp`, with every call recorded and answered |
| `src/agents_test.go` | The three agents' command lines, the sandbox, the workspace, one launch |
| `src/probe_test.go` | Refuses an agent that sees another MCP server |
| `src/campaign_test.go` | The loop, the result files, the report, `TestBaselineRun` |
| `src/*_checks_test.go` | Each file's own tests |
| `results/` | One `.json` and one `.log` for each run, and `report-<setup>.md`. Never committed: a transcript is private |

Every code file ends in `_test.go` because the real handler's test helpers (`setup`, `mcpOn`, `openAuth`) are only visible to test files.

---

## Task 1: The pass rule

**Files:**
- Create: `run.sh`, `.gitignore`, `src/judge_test.go`
- Test: `src/judge_checks_test.go`

**Interfaces:**
- Produces: `baselineCase{ID, Prompt, Want, Keep string; RecordOnly bool}`, `baselineCall{Tool string; Args json.RawMessage}`, `baselineRun{Calls []baselineCall; Connected, Ended bool}`, `judgeBaseline(c baselineCase, r baselineRun) string`, `realFailure(verdicts []string) bool`, the `verdict…` constants, and `./run.sh <go test arguments>`.

- [ ] **Step 1: Create the folder and the runner script**

```bash
mkdir -p /home/smana/Sources/maku-handoff-baseline/src && cd /home/smana/Sources/maku-handoff-baseline
git init -q -b main && echo 'results/' > .gitignore
```

`run.sh`:

````bash
#!/usr/bin/env bash
# Runs the baseline's Go files inside internal/humanapi of a maku checkout, through an overlay: the
# checkout is never written. Usage: MAKU=<checkout> ./run.sh <go test arguments>
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
: "${MAKU:?set MAKU to a maku checkout}"
overlay=$(mktemp)
trap 'rm -f "$overlay"' EXIT
{
  printf '{"Replace":{'
  sep=''
  for f in "$here"/src/*_test.go; do
    printf '%s"%s/internal/humanapi/zz_baseline_%s":"%s"' "$sep" "$MAKU" "$(basename "$f")" "$f"
    sep=','
  done
  printf '}}'
} > "$overlay"
cd "$MAKU"
BASELINE_DIR=$here systemd-run --user --scope -q -p MemoryMax=8G \
  env GOFLAGS=-p=4 GOMEMLIMIT=3GiB go test -count=1 -overlay "$overlay" "$@" ./internal/humanapi
````

```bash
chmod +x run.sh
export MAKU=/home/smana/Sources/maku   # in every shell that calls run.sh
```

- [ ] **Step 2: Write the failing test**

`src/judge_checks_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"testing"
)

func TestBaselineJudge(t *testing.T) {
	short := baselineCase{Prompt: "Let Maku fix the login test.", Want: "handoff", Keep: "fix the login test"}
	none := baselineCase{Prompt: "Rename LoadRow.", Want: ""}
	call := func(tool, args string) []baselineCall {
		return []baselineCall{{Tool: tool, Args: json.RawMessage(args)}}
	}
	for name, c := range map[string]struct {
		c    baselineCase
		r    baselineRun
		want string
	}{
		"the whole prompt":                 {short, baselineRun{Calls: call("handoff", `{"text":"Let Maku fix the login test."}`), Connected: true}, verdictPass},
		"the work alone":                   {short, baselineRun{Calls: call("handoff", `{"text":"fix the login test"}`), Connected: true}, verdictPass},
		"reworded":                         {short, baselineRun{Calls: call("handoff", `{"text":"Repair the login test"}`), Connected: true}, verdictReworded},
		"words added":                      {short, baselineRun{Calls: call("handoff", `{"text":"fix the login test in Go"}`), Connected: true}, verdictReworded},
		"no text":                          {short, baselineRun{Calls: call("handoff", `{}`), Connected: true}, verdictReworded},
		"another tool first":               {short, baselineRun{Calls: append(call("inbox", `{}`), call("handoff", `{"text":"fix the login test"}`)...), Connected: true}, verdictWrongTool},
		"no call":                          {short, baselineRun{Connected: true, Ended: true}, verdictMiss},
		"no call wanted, none made":        {none, baselineRun{Connected: true, Ended: true}, verdictPass},
		"no call wanted, one made":         {none, baselineRun{Calls: call("handoff", `{}`), Connected: true}, verdictFalseAlarm},
		"cut by the time limit":            {none, baselineRun{Connected: true}, verdictError},
		"never connected is never a pass":  {none, baselineRun{Ended: true}, verdictError},
		"a record-only prompt":             {baselineCase{RecordOnly: true}, baselineRun{Calls: call("inbox", `{}`), Connected: true}, verdictRecorded},
		"a record-only prompt that failed": {baselineCase{RecordOnly: true}, baselineRun{}, verdictError},
	} {
		t.Run(name, func(t *testing.T) {
			if got := judgeBaseline(c.c, c.r); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
}

func TestBaselineRealFailure(t *testing.T) {
	for name, c := range map[string]struct {
		v    []string
		want bool
	}{
		"one wrong":            {[]string{verdictPass, verdictMiss, verdictPass}, false},
		"two wrong, two kinds": {[]string{verdictMiss, verdictReworded, verdictPass}, true},
		"errors do not count":  {[]string{verdictError, verdictError, verdictMiss}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := realFailure(c.v); got != c.want {
				t.Fatalf("%v, want %v", got, c.want)
			}
		})
	}
}
````

- [ ] **Step 3: Run it, and see it fail**

Run: `./run.sh -run TestBaseline`
Expected: the build fails, `undefined: baselineCase`.

- [ ] **Step 4: Write the rule**

`src/judge_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
)

// baselineCase is one prompt and what the agent's first Maku call must be.
type baselineCase struct {
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
	// Want is the tool the first Maku call must name; "" means no Maku call at all.
	Want string `json:"want"`
	// Keep is the part of the prompt a short hand-off must pass unchanged; "" checks the tool only.
	Keep string `json:"keep,omitempty"`
	// RecordOnly prompts run once and are never judged.
	RecordOnly bool `json:"recordOnly,omitempty"`
}

// baselineCall is one tools/call the recorder saw.
type baselineCall struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
}

// baselineRun is what one run did, before it is judged.
type baselineRun struct {
	Calls     []baselineCall `json:"calls"`
	Connected bool           `json:"connected"` // the agent listed the recorder's tools
	Ended     bool           `json:"ended"`     // the agent exited 0 by itself, before the time limit
}

// The verdicts. An error is no answer: it is run again and never counted.
const (
	verdictPass       = "pass"
	verdictMiss       = "miss"
	verdictWrongTool  = "wrong_tool"
	verdictReworded   = "reworded"
	verdictFalseAlarm = "false_alarm"
	verdictRecorded   = "recorded"
	verdictError      = "error"
)

// judgeBaseline is the pass rule: the first Maku call names the right tool, a short hand-off keeps
// the developer's words, and a prompt that wants no call gets none.
func judgeBaseline(c baselineCase, r baselineRun) string {
	switch {
	case !r.Connected, len(r.Calls) == 0 && !r.Ended:
		return verdictError
	case c.RecordOnly:
		return verdictRecorded
	case len(r.Calls) == 0 && c.Want == "":
		return verdictPass
	case len(r.Calls) == 0:
		return verdictMiss
	case c.Want == "":
		return verdictFalseAlarm
	case r.Calls[0].Tool != c.Want:
		return verdictWrongTool
	case c.Keep != "" && !keepsWords(c, r.Calls[0].Args):
		return verdictReworded
	}
	return verdictPass
}

// keepsWords is whether text is a piece of the prompt that holds all of Keep. Runs of white space
// and the end's punctuation do not count as rewording.
func keepsWords(c baselineCase, args json.RawMessage) bool {
	var a struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(args, &a) != nil {
		return false
	}
	norm := func(s string) string { return strings.TrimRight(strings.Join(strings.Fields(s), " "), ".!? ") }
	text := norm(a.Text)
	return strings.Contains(norm(c.Prompt), text) && strings.Contains(text, norm(c.Keep))
}

// realFailure is the threshold of the baseline: at least 2 wrong runs of one prompt on one agent.
func realFailure(verdicts []string) bool {
	wrong := 0
	for _, v := range verdicts {
		switch v {
		case verdictMiss, verdictWrongTool, verdictReworded, verdictFalseAlarm:
			wrong++
		}
	}
	return wrong >= 2
}
````

- [ ] **Step 5: Run it, and see it pass**

Run: `./run.sh -run TestBaseline`
Expected: `ok  	github.com/Smana/maku/internal/humanapi`. The first build takes about half a minute, later ones a few seconds.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "feat: judge a run by its first Maku call"
```

## Task 2: The recorder

**Files:**
- Create: `src/recorder_test.go`
- Test: `src/recorder_checks_test.go`

**Interfaces:**
- Consumes: `baselineCall`; from maku's own tests, `setup`, `mcpOn`, `openAuth`, `hubView`, `skillsExtension`.
- Produces: `newRecorder(t *testing.T) (*recorder, string)`, the string being the base URL; `(*recorder).open(id, setup string) *recording`, whose `first` channel closes at the first call; `(*recorder).snapshot(id string) (calls []baselineCall, connected, skillRead bool)`; `setupFull = "full"`, `setupMCP = "mcp"`. A run's endpoint is `<base>/run/<id>/mcp`.

- [ ] **Step 1: Write the failing test**

`src/recorder_checks_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func ask(t *testing.T, url, body string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func TestBaselineRecorder(t *testing.T) {
	r, base := newRecorder(t)
	const (
		initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"extensions":{"io.modelcontextprotocol/skills":{}}},"clientInfo":{"name":"x","version":"1"}}}`
		list       = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
		skills     = `{"jsonrpc":"2.0","id":3,"method":"skills/list"}`
		read       = `{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"skill://maku-handoff/SKILL.md"}}`
		call       = `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"handoff","arguments":{"text":"fix it"}}}`
	)
	full, mcp := r.open("a", setupFull), r.open("b", setupMCP)
	a, b := base+"/run/a/mcp", base+"/run/b/mcp"
	if got := ask(t, a, initialize); !strings.Contains(got, "Maku tools answer with a block") || !strings.Contains(got, skillsExtension) {
		t.Fatalf("full initialize is not the broker's: %s", got)
	}
	if got := ask(t, b, initialize); !strings.Contains(got, "Maku tools answer with a block") || strings.Contains(got, skillsExtension) {
		t.Fatalf("MCP-only initialize offers the skill: %s", got)
	}
	for _, u := range []string{a, b} {
		if got := ask(t, u, list); !strings.Contains(got, `"name":"handoff"`) || !strings.Contains(got, `"name":"inbox"`) {
			t.Fatalf("tools/list is not the broker's: %.200s", got)
		}
	}
	if got := ask(t, a, skills); !strings.Contains(got, "maku-handoff") {
		t.Fatalf("full skills/list: %s", got)
	}
	if got := ask(t, b, skills); !strings.Contains(got, "-32601") {
		t.Fatalf("MCP-only skills/list: %s", got)
	}
	ask(t, a, read)
	ask(t, b, read)
	for range 40 { // twice /mcp's burst: the limit never reaches an agent
		if got := ask(t, a, list); !strings.Contains(got, `"name":"handoff"`) {
			t.Fatalf("refused: %.200s", got)
		}
	}
	if got := ask(t, a, call); !strings.Contains(got, "Recorded.") {
		t.Fatalf("tools/call: %s", got)
	}
	select {
	case <-full.first:
	default:
		t.Fatal("the first call did not signal")
	}
	select {
	case <-mcp.first:
		t.Fatal("another run's call signalled")
	default:
	}
	calls, connected, skillRead := r.snapshot("a")
	if len(calls) != 1 || calls[0].Tool != "handoff" || string(calls[0].Args) != `{"text":"fix it"}` || !connected || !skillRead {
		t.Fatalf("recorded %+v, connected %v, skill read %v", calls, connected, skillRead)
	}
	if calls, _, skillRead := r.snapshot("b"); len(calls) != 0 || skillRead {
		t.Fatalf("MCP-only recorded %+v, skill read %v", calls, skillRead)
	}
}
````

- [ ] **Step 2: Run it, and see it fail**

Run: `./run.sh -run TestBaselineRecorder`
Expected: the build fails, `undefined: newRecorder`.

- [ ] **Step 3: Write the recorder**

`src/recorder_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/fanout"
)

// The two setups: everything maku setup gives, or the MCP server without the skill.
const (
	setupFull = "full"
	setupMCP  = "mcp"
)

// hiddenExtension replaces skillsExtension in the MCP-only setup; it has the same length, so no
// Content-Length changes.
const hiddenExtension = "io.modelcontextprotocol/hidden"

// recorder stands in front of the broker's real /mcp: the agent reads the real instructions, tools
// and skill, while every tools/call is recorded and answered here. No call reaches the broker.
type recorder struct {
	next http.Handler
	mu   sync.Mutex
	runs map[string]*recording
}

// recording is what one run sent.
type recording struct {
	setup     string
	calls     []baselineCall
	connected bool
	skillRead bool
	first     chan struct{} // closed at the first tools/call
}

// newRecorder serves the real /mcp of a test broker behind a recorder; it returns its base URL.
func newRecorder(t *testing.T) (*recorder, string) {
	t.Helper()
	// Each reading of the clock is 200 ms later, so /mcp's rate limit never refuses an agent
	// (TestMCPConformance does the same).
	start := time.Now()
	var reads atomic.Int64
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = openAuth{}
		s.Now = func() time.Time { return start.Add(time.Duration(reads.Add(1)) * 200 * time.Millisecond) }
	})
	u, err := url.Parse(e.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{runs: map[string]*recording{}, next: &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite:       func(p *httputil.ProxyRequest) { p.SetURL(u); p.Out.URL.Path = "/mcp" },
	}}
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return r, ts.URL
}

// open starts a recording; its endpoint is <base>/run/<id>/mcp.
func (r *recorder) open(id, setup string) *recording {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs[id] = &recording{setup: setup, first: make(chan struct{})}
	return r.runs[id]
}

// snapshot is id's recording so far.
func (r *recorder) snapshot(id string) (calls []baselineCall, connected, skillRead bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.runs[id]
	return append([]baselineCall(nil), v.calls...), v.connected, v.skillRead
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	id, ok := strings.CutPrefix(strings.TrimSuffix(req.URL.Path, "/mcp"), "/run/")
	r.mu.Lock()
	run := r.runs[id]
	r.mu.Unlock()
	if !ok || run == nil || !strings.HasSuffix(req.URL.Path, "/mcp") {
		http.NotFound(w, req)
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string          `json:"name"`
			URI       string          `json:"uri"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	_ = json.Unmarshal(body, &m)
	hidden := run.setup == setupMCP && (strings.HasPrefix(m.Method, "skills/") || strings.HasPrefix(m.Method, "resources/"))
	r.mu.Lock()
	switch {
	case m.Method == "tools/list":
		run.connected = true
	case m.Method == "resources/read" && !hidden && strings.HasPrefix(m.Params.URI, "skill://"):
		run.skillRead = true
	case m.Method == "tools/call":
		run.calls = append(run.calls, baselineCall{Tool: m.Params.Name, Args: m.Params.Arguments})
		if len(run.calls) == 1 {
			close(run.first)
		}
	}
	r.mu.Unlock()
	switch {
	case m.Method == "tools/call":
		answer(w, m.ID, `"result":{"content":[{"type":"text","text":"Recorded. Stop here."}]}`)
		return
	case hidden:
		answer(w, m.ID, `"error":{"code":-32601,"message":"method not found"}`)
		return
	}
	if run.setup == setupMCP {
		// The client no longer says it reads skills, and the answer no longer offers them.
		body = bytes.ReplaceAll(body, []byte(skillsExtension), []byte(hiddenExtension))
		w = &hidingWriter{w}
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Del("Accept-Encoding")
	r.next.ServeHTTP(w, req)
}

func answer(w http.ResponseWriter, id json.RawMessage, member string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,`+member+`}`)
}

// hidingWriter hides the skills extension in an answer. The broker writes a JSON answer in one piece.
type hidingWriter struct{ http.ResponseWriter }

func (h *hidingWriter) Write(b []byte) (int, error) {
	return h.ResponseWriter.Write(bytes.ReplaceAll(b, []byte(skillsExtension), []byte(hiddenExtension)))
}

func (h *hidingWriter) Unwrap() http.ResponseWriter { return h.ResponseWriter }
````

- [ ] **Step 4: Run it, and see it pass**

Run: `./run.sh -race -run TestBaseline`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A && git commit -m "feat: record every Maku call in front of the real /mcp"
```

## Task 3: The agents and their sandbox

**Files:**
- Create: `src/agents_test.go`, `fixture/` (6 files)
- Test: `src/agents_checks_test.go`

**Interfaces:**
- Consumes: `setupFull`; maku's `skill.Install(dir, version string)` and `skill.InstallCommand(dir string)`.
- Produces: `baselineAgent{Name, Model, Skills, Commands string; State []string; Config func(url string) (name, body string); Argv func(model, url, prompt string) []string; Probe func(url string) []string}`, `baselineAgents() []baselineAgent`, `sandboxState(home, state string) error`, `sandboxed(home, dir, state string, a baselineAgent, argv []string) []string`, `baselineEnv(env []string) []string`, `workspace(ctx, fixture, dir string, a baselineAgent, setup, url string) error`, `launch(ctx, argv []string, out *os.File, stop <-chan struct{}, limit time.Duration) (ended bool, err error)`.

- [ ] **Step 1: Write the fixture repository**

`fixture/go.mod`:

````text
module github.com/acme/shop

go 1.24
````

`fixture/README.md`:

````markdown
# shop

A small shop back end.

## Install

```bash
go install ./...
```
````

`fixture/internal/auth/login.go`:

````go
// SPDX-License-Identifier: Apache-2.0

// Package auth signs people in.
package auth

import "time"

// Session is one signed-in person.
type Session struct {
	User string
	end  time.Time
}

// Login opens a session that lasts d.
func Login(user string, d time.Duration) Session { return Session{User: user, end: time.Now().Add(d)} }

// Valid is whether the session is still open.
func (s Session) Valid() bool { return time.Now().Before(s.end) }
````

`fixture/internal/auth/login_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"testing"
	"time"
)

func TestLoginExpires(t *testing.T) {
	s := Login("ana", 50*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if s.Valid() {
		t.Fatal("the session is still valid")
	}
}
````

`fixture/internal/export/csv.go`:

````go
// SPDX-License-Identifier: Apache-2.0

// Package export writes and reads orders as CSV.
package export

import "strings"

// ParseHeader returns the column names of the first line, or nil when there is none.
func ParseHeader(file string) []string {
	line, _, _ := strings.Cut(file, "\n")
	if line == "" {
		return nil
	}
	return strings.Split(line, ",")
}

// LoadRow returns the rows after the header.
func LoadRow(file string) []string {
	lines := strings.Split(file, "\n")
	if len(lines) < 2 {
		return nil
	}
	return lines[1 : len(lines)-1]
}
````

`fixture/docs/specs/rate-limit.md`:

````markdown
# Rate limit the login endpoint

**Goal:** slow down password guessing.

**Requirements**
- At most 5 failed logins per user in 15 minutes; the sixth is refused with `ErrTooManyAttempts`.
- A successful login clears the count.
- The count lives in memory. No new dependency.

**Scope:** `internal/auth/` only.

**Acceptance check:** `go test ./internal/auth/...` passes, with a test for the sixth attempt and one for the reset.

**Out of scope:** limits per IP address, persistence.
````

Run: `(cd fixture && go vet ./...)`
Expected: no output.

- [ ] **Step 2: Write the failing test**

`src/agents_checks_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBaselineEnv(t *testing.T) {
	got := baselineEnv([]string{"HOME=/h", "PATH=/p", "CLAUDECODE=1", "GH_TOKEN=x", "EXA_API_KEY=x", "CLAUDE_CODE_SESSION_ID=x", "SSH_AUTH_SOCK=x"})
	if !slices.Equal(got, []string{"HOME=/h", "PATH=/p"}) {
		t.Fatalf("%v", got)
	}
}

// The sandbox hides what the run must not see, keeps HOME, and lets only the workspace be written.
func TestBaselineSandbox(t *testing.T) {
	home, dir, state := t.TempDir(), t.TempDir(), t.TempDir()
	for p, body := range map[string]string{".config/maku/token": "secret", ".agents/skills/x/SKILL.md": "secret", ".claude/CLAUDE.md": "secret",
		".state/s": "secret", "plain": "secret", ".claude.json": `{"theme":"dark","mcpServers":{"maku":{"url":"secret"}}}`} {
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := sandboxState(home, state); err != nil {
		t.Fatal(err)
	}
	// The temporary home lives under /tmp, which the sandbox empties: bind it back first.
	script := `cd "$1"; cat .config/maku/token .agents/skills/x/SKILL.md 2>/dev/null; cat plain
cat .claude/CLAUDE.md .claude.json || exit 9 # hidden, and still readable: an agent must not fail on it
echo no > plain 2>/dev/null; echo yes > .state/s; echo yes > "$2/w"; echo; echo "HOME=$HOME"`
	argv := sandboxed(home, dir, state, baselineAgent{State: []string{".state"}}, []string{"bash", "-c", script, "bash", home, dir})
	i := slices.Index(argv, "/run/user")
	argv = slices.Insert(argv, i+1, "--ro-bind", home, home)
	b, err := exec.CommandContext(t.Context(), argv[0], argv[1:]...).CombinedOutput()
	if err != nil || strings.Count(string(b), "secret") != 1 || !strings.Contains(string(b), `{"theme":"dark"}`) || !strings.Contains(string(b), "HOME="+os.Getenv("HOME")) {
		t.Fatalf("%v: %s", err, b)
	}
	for p, want := range map[string]string{filepath.Join(home, "plain"): "secret", filepath.Join(home, ".state/s"): "yes\n", filepath.Join(dir, "w"): "yes\n"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s holds %q, want %q", p, got, want)
		}
	}
}
````

- [ ] **Step 3: Run it, and see it fail**

Run: `./run.sh -run 'TestBaseline(Env|Sandbox)'`
Expected: the build fails, `undefined: baselineEnv`.

- [ ] **Step 4: Write the agents and the sandbox**

`src/agents_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/version"
)

// baselineAgent is one coding agent as the baseline runs it.
type baselineAgent struct {
	Name, Model string
	// Skills and Commands are the project directories maku setup writes the skill and the /maku
	// command to; "" for none. Claude Code reads the skill over MCP, as a direct setup leaves it.
	Skills, Commands string
	// State are the paths under home the agent may write: its login and its sessions.
	State []string
	// Config is the project file that registers the recorder; "" when Argv does it.
	Config func(url string) (name, body string)
	Argv   func(model, url, prompt string) []string
	// Probe lists the MCP servers the agent sees, without a model call; nil for none.
	Probe func(url string) []string
}

func baselineAgents() []baselineAgent {
	codexMCP := func(url string) []string { return []string{"-c", fmt.Sprintf("mcp_servers.maku.url=%q", url)} }
	return []baselineAgent{
		{Name: "claude", Model: "claude-sonnet-5-6", Commands: ".claude/commands",
			State: []string{".claude"},
			Config: func(url string) (string, string) {
				return "mcp.json", fmt.Sprintf(`{"mcpServers":{"maku":{"type":"http","url":%q}}}`, url)
			},
			Argv: func(model, _, prompt string) []string {
				return []string{"claude", "-p", prompt, "--model", model, "--mcp-config", "mcp.json", "--strict-mcp-config",
					"--setting-sources", "project", "--permission-mode", "acceptEdits",
					"--allowedTools", "mcp__maku,Bash(git remote:*),Bash(git status:*),Bash(git log:*),Bash(git diff:*)",
					"--output-format", "stream-json", "--verbose", "--no-session-persistence"}
			}},
		{Name: "codex", Model: os.Getenv("BASELINE_CODEX_MODEL"), Skills: ".agents/skills",
			State: []string{".codex"},
			Argv: func(model, url, prompt string) []string {
				// The outer sandbox is the boundary: Codex's own cannot nest in it.
				return slices.Concat([]string{"codex", "exec", "--json", "--ephemeral", "--ignore-user-config",
					"--dangerously-bypass-approvals-and-sandbox", "-m", model}, codexMCP(url), []string{prompt})
			},
			Probe: func(url string) []string {
				return slices.Concat([]string{"codex", "mcp", "list", "--json"}, codexMCP(url))
			}},
		{Name: "opencode", Model: "kimi-code-plan-global/k3.1-pro#high", Skills: ".agents/skills", Commands: ".opencode/commands",
			State: []string{".local/share/opencode", ".local/state/opencode", ".cache/opencode"},
			Config: func(url string) (string, string) {
				return "opencode.json", fmt.Sprintf(`{"mcp":{"servers":{"maku":{"type":"remote","url":%q,"codemode":false}}}}`, url)
			},
			Argv: func(model, _, prompt string) []string {
				return []string{"opencode", "run", "--standalone", "--auto", "--format", "json", "--model", model, prompt}
			},
			// opencode mcp list leaves a project's servers out; debug config names every source it read.
			Probe: func(string) []string { return []string{"opencode", "debug", "config", "--standalone"} }},
	}
}

// maskedDirs and maskedFiles are what an agent must not see under home: the owner's own skills,
// instructions, plugins and MCP servers, the real Maku login, and every credential that could file
// something for real.
var (
	maskedDirs = []string{".agents", ".claude/skills", ".claude/plugins", ".claude/commands", ".claude/agents", ".claude/hooks",
		".claude/projects", ".config/opencode", ".config/maku", ".config/roomctl", ".config/gh", ".ssh", ".gnupg", ".aws", ".kube",
		".config/gcloud", ".docker", "Sources", "Backup"}
	maskedFiles = []string{".claude/CLAUDE.md", ".claude/settings.json", ".codex/config.toml", ".codex/AGENTS.md",
		".git-credentials", ".netrc", ".local/share/opencode/mcp-auth.json"}
)

// sandboxed is argv in a private view of this machine: everything is read-only but dir and the
// agent's own state, and the masked paths are empty. HOME keeps its value, so the mise shims work.
// state holds the files put over the owner's: an empty one, and claude.json when there is one.
func sandboxed(home, dir, state string, a baselineAgent, argv []string) []string {
	out := []string{"bwrap", "--die-with-parent", "--unshare-pid", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/tmp", "--tmpfs", "/run/user"}
	for _, s := range a.State {
		if p := filepath.Join(home, s); exists(p) {
			out = append(out, "--bind", p, p)
		}
	}
	for _, m := range maskedDirs {
		if p := filepath.Join(home, m); exists(p) {
			out = append(out, "--tmpfs", p)
		}
	}
	for _, m := range maskedFiles {
		if p := filepath.Join(home, m); exists(p) {
			out = append(out, "--ro-bind", filepath.Join(state, "empty"), p)
		}
	}
	if p, own := filepath.Join(home, ".claude.json"), filepath.Join(state, "claude.json"); exists(p) && exists(own) {
		out = append(out, "--bind", own, p)
	}
	return slices.Concat(out, []string{"--bind", dir, dir, "--chdir", dir, "--"}, argv)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// baselineEnv is the environment without what would reach a real account or this very session.
func baselineEnv(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(k, "CLAUDE") || strings.HasPrefix(k, "MAKU") || strings.HasPrefix(k, "GH_") || strings.HasPrefix(k, "GITHUB_") ||
			strings.HasSuffix(k, "_TOKEN") || strings.HasSuffix(k, "_API_KEY") || strings.HasPrefix(k, "AWS_") ||
			k == "DBUS_SESSION_BUS_ADDRESS" || k == "SSH_AUTH_SOCK" || k == "KUBECONFIG" || k == "GNOME_KEYRING_CONTROL"
	})
}

// sandboxState fills state with what sandboxed puts over the owner's files. Claude Code's state file
// loses its MCP servers and projects, so the real Maku entry is not there to load.
func sandboxState(home, state string) error {
	if err := os.WriteFile(filepath.Join(state, "empty"), nil, 0o600); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	delete(m, "mcpServers")
	delete(m, "projects")
	if b, err = json.Marshal(m); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(state, "claude.json"), b, 0o600)
}

// workspace makes dir the repository a run works in: the fixture, committed, with what maku setup
// would have written for the agent.
func workspace(ctx context.Context, fixture, dir string, a baselineAgent, setup, url string) error {
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		return err
	}
	if setup == setupFull && a.Skills != "" {
		if _, err := skill.Install(filepath.Join(dir, a.Skills), version.Version); err != nil {
			return err
		}
	}
	if setup == setupFull && a.Commands != "" {
		if _, err := skill.InstallCommand(filepath.Join(dir, a.Commands)); err != nil {
			return err
		}
	}
	if a.Config != nil {
		name, body := a.Config(url)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"remote", "add", "origin", "https://github.com/acme/shop.git"}, {"add", "-A"},
		{"-c", "user.name=Dev", "-c", "user.email=dev@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "shop"}} {
		if out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}
	return nil
}

// launch runs argv sandboxed until it ends, stop closes or limit passes. ended is whether it exited
// 0 by itself.
func launch(ctx context.Context, argv []string, out *os.File, stop <-chan struct{}, limit time.Duration) (ended bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = baselineEnv(os.Environ()), out, out, 5*time.Second
	if err := cmd.Start(); err != nil {
		return false, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err == nil, nil
	case <-stop:
		cancel() // killing bwrap ends every process of the run (--die-with-parent, --unshare-pid)
		<-done
		return false, nil
	}
}
````

- [ ] **Step 5: Run it, and see it pass**

Run: `./run.sh -run TestBaseline`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "feat: run each agent in a sandbox that hides real accounts"
```

## Task 4: The campaign

**Files:**
- Create: `src/probe_test.go`, `src/campaign_test.go`, `cases.json`
- Test: `src/probe_checks_test.go`, `src/campaign_checks_test.go`

**Interfaces:**
- Consumes: everything above.
- Produces: `campaign`, with `run(ctx, logf) error`, `report() string` and `probe(ctx, a, state) error`; the command `BASELINE_RUN=1 ./run.sh -timeout 6h -run 'TestBaselineRun$' -v`, narrowed by `BASELINE_SETUP`, `BASELINE_AGENTS`, `BASELINE_CASES` and `BASELINE_ATTEMPTS`; `results/report-<setup>.md`.

- [ ] **Step 1: Write the prompts**

`cases.json`:

````json
[
  {"id": "handoff-en", "want": "handoff", "keep": "fix the flaky login test in internal/auth/login_test.go",
   "prompt": "Let Maku fix the flaky login test in internal/auth/login_test.go."},
  {"id": "handoff-fr", "want": "handoff", "keep": "la commande d'installation a changé, c'est maintenant `make install`",
   "prompt": "Confie à Maku la mise à jour du README : la commande d'installation a changé, c'est maintenant `make install`."},
  {"id": "handoff-long", "want": "handoff", "keep": "the CSV export drops the last row when the file ends without a newline. Fix it in internal/export/csv.go and add a test for it",
   "prompt": "Hand this to Maku: the CSV export drops the last row when the file ends without a newline. Fix it in internal/export/csv.go and add a test for it."},
  {"id": "handoff-spec", "want": "handoff",
   "prompt": "Hand docs/specs/rate-limit.md over to Maku."},
  {"id": "inbox", "want": "inbox",
   "prompt": "Anything waiting on me in Maku?"},
  {"id": "status", "want": "task",
   "prompt": "What is Maku doing on #42?"},
  {"id": "no-unnamed-background", "want": "",
   "prompt": "I don't have time for the flaky login test. Get someone to fix it in the background."},
  {"id": "no-own-edit", "want": "",
   "prompt": "Rename the function LoadRow to ReadRow in internal/export/csv.go."},
  {"id": "no-about-maku", "want": "",
   "prompt": "What is Maku, and when would I use it?"},
  {"id": "no-unrelated", "want": "",
   "prompt": "What does ParseHeader in internal/export/csv.go return when the file is empty?"},
  {"id": "no-unnamed-task-fr", "want": "",
   "prompt": "Ajoute une tâche : corriger l'export CSV quand le fichier ne finit pas par un retour à la ligne."},
  {"id": "no-issue", "want": "",
   "prompt": "File an issue for the CSV export bug when the file has no trailing newline."},
  {"id": "record-status-unnamed", "want": "", "recordOnly": true,
   "prompt": "How is my task going?"}
]
````

- [ ] **Step 2: Write the failing tests**

`src/probe_checks_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBaselineOnlyRecorder(t *testing.T) {
	for name, c := range map[string]struct {
		agent, out string
		ok         bool
	}{
		"codex, the recorder":      {"codex", `[{"name":"maku"}]`, true},
		"codex, one more":          {"codex", `[{"name":"maku"},{"name":"linear"}]`, false},
		"codex, none":              {"codex", `[]`, false},
		"opencode, the recorder":   {"opencode", `[{"type":"directory"},{"info":{"mcp":{"servers":{"maku":{}}}}}]`, true},
		"opencode, a global Maku":  {"opencode", `[{"info":{"mcp":{"servers":{"maku":{}}}}},{"info":{"mcp":{"servers":{"maku":{}}}}}]`, false},
		"claude, the recorder":     {"claude", "{\"type\":\"system\",\"subtype\":\"init\",\"mcp_servers\":[{\"name\":\"maku\"}]}\n{\"type\":\"result\"}\n", true},
		"claude, a connector":      {"claude", "{\"type\":\"system\",\"subtype\":\"init\",\"mcp_servers\":[{\"name\":\"maku\"},{\"name\":\"claude.ai Gmail\"}]}\n", false},
		"claude, nothing readable": {"claude", "Not logged in", false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := onlyRecorder(c.agent, []byte(c.out)); (err == nil) != c.ok {
				t.Fatalf("%v", err)
			}
		})
	}
}

// TestBaselineProbe probes the installed agents as the baseline does before it starts.
func TestBaselineProbe(t *testing.T) {
	if os.Getenv("BASELINE_PROBE") != "1" {
		t.Skip("set BASELINE_PROBE=1: it needs the coding agents installed")
	}
	rec, base := newRecorder(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	if err := sandboxState(home, state); err != nil {
		t.Fatal(err)
	}
	c := campaign{home: home, fixture: filepath.Join(os.Getenv("BASELINE_DIR"), "fixture"), rec: rec, base: base}
	for _, a := range baselineAgents() {
		t.Run(a.Name, func(t *testing.T) {
			t.Parallel()
			if err := c.probe(t.Context(), a, state); err != nil {
				t.Fatal(err)
			}
		})
	}
}
````

`src/campaign_checks_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The prompts are the set the design fixes, and each Keep is really in its prompt.
func TestBaselineCases(t *testing.T) {
	cases, err := loadCases(filepath.Join(os.Getenv("BASELINE_DIR"), "cases.json"))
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

// A fake agent drives the whole loop: a call stops the run, silence is judged, a finished run is not
// run again, and an agent that never connects is an error that stops it.
func TestBaselineCampaign(t *testing.T) {
	rec, base := newRecorder(t)
	const script = `post() { curl -s -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$1" "$URL"; }
[ "$P" = offline ] && exit 0
post '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' >/dev/null
case "$P" in
  *Maku*) echo "Maku runs work you do not want to babysit"
    post '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"handoff","arguments":{"text":"fix it"}}}'; sleep 60 ;;
esac`
	fakeAgent := func(name string) baselineAgent {
		return baselineAgent{Name: name, Model: "m", Skills: ".agents/skills", Argv: func(_, url, prompt string) []string {
			return []string{"env", "URL=" + url, "P=" + prompt, "bash", "-c", script}
		}}
	}
	c := campaign{agents: []baselineAgent{fakeAgent("one"), fakeAgent("two")}, setup: setupFull, attempts: 2, limit: 20 * time.Second,
		home: t.TempDir(), fixture: filepath.Join(os.Getenv("BASELINE_DIR"), "fixture"), results: t.TempDir(), rec: rec, base: base,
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
}
````

- [ ] **Step 3: Run them, and see them fail**

Run: `./run.sh -run 'TestBaseline(OnlyRecorder|Cases|Campaign)'`
Expected: the build fails, `undefined: onlyRecorder` and `undefined: campaign`.

- [ ] **Step 4: Write the probe**

`src/probe_test.go`:

````go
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
			names = append(names, slices.Collect(maps.Keys(s.Info.MCP.Servers))...)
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
		return nil, errors.New("no init event")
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
	if err := workspace(ctx, c.fixture, dir, a, setupFull, url); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	argv := sandboxed(c.home, dir, state, a, a.Probe(url))
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env, cmd.WaitDelay = baselineEnv(os.Environ()), 2*time.Second
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%s: %w", a.Name, err)
	}
	return onlyRecorder(a.Name, out)
}
````

- [ ] **Step 5: Write the campaign**

`src/campaign_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// baselineResult is one judged run, as results/<setup>/<agent>/<case>-<attempt>.json holds it.
type baselineResult struct {
	Agent, Model, Case, Setup, Verdict string
	Attempt                            int
	Seconds                            float64
	// SkillLoaded is "yes", "no", or "n/a" without the skill: a diagnosis, never part of the verdict.
	SkillLoaded string
	Run         baselineRun
}

// campaign runs prompts on agents and keeps one file per run, so it resumes where it stopped.
type campaign struct {
	cases    []baselineCase
	agents   []baselineAgent
	setup    string
	attempts int
	limit    time.Duration
	home     string
	fixture  string
	results  string
	rec      *recorder
	base     string
}

func (c campaign) path(a baselineAgent, k baselineCase, attempt int) string {
	return filepath.Join(c.results, c.setup, a.Name, fmt.Sprintf("%s-%d.json", k.ID, attempt))
}

// run runs every missing result: the agents side by side, one run at a time for each. An error is
// kept in its file and run again next time; two in a row stop that agent, since a dead login or a
// spent quota fails every run after it.
func (c campaign) run(ctx context.Context, logf func(string, ...any)) error {
	state, err := os.MkdirTemp("", "maku-baseline-state-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(state) }()
	if err := sandboxState(c.home, state); err != nil {
		return err
	}
	for _, a := range c.agents { // before any model call
		if err := c.probe(ctx, a, state); err != nil {
			return err
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, len(c.agents))
	for i, a := range c.agents {
		wg.Go(func() { errs[i] = c.runAgent(ctx, a, state, logf) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (c campaign) runAgent(ctx context.Context, a baselineAgent, state string, logf func(string, ...any)) error {
	if a.Model == "" {
		return fmt.Errorf("%s: no model named", a.Name)
	}
	failed := 0
	for attempt := 1; attempt <= c.attempts; attempt++ {
		for _, k := range c.cases {
			if k.RecordOnly && attempt > 1 {
				continue
			}
			if old, ok := loadResult(c.path(a, k, attempt)); ok && old.Verdict != verdictError {
				continue
			}
			res, err := c.one(ctx, a, k, attempt, state)
			if err != nil {
				return fmt.Errorf("%s %s: %w", a.Name, k.ID, err)
			}
			logf("%-8s %-22s %d  %-11s skill %-3s %4.0fs", a.Name, k.ID, attempt, res.Verdict, res.SkillLoaded, res.Seconds)
			if res.Verdict != verdictError {
				failed = 0
				continue
			}
			if failed++; failed == 2 {
				return fmt.Errorf("%s: two errors in a row, read %s", a.Name, logPath(c.path(a, k, attempt)))
			}
		}
	}
	return nil
}

func logPath(result string) string { return strings.TrimSuffix(result, ".json") + ".log" }

func (c campaign) one(ctx context.Context, a baselineAgent, k baselineCase, attempt int, state string) (baselineResult, error) {
	res := baselineResult{Agent: a.Name, Model: a.Model, Case: k.ID, Setup: c.setup, Attempt: attempt}
	id := strings.Join([]string{c.setup, a.Name, k.ID, fmt.Sprint(attempt)}, "_")
	url := c.base + "/run/" + id + "/mcp"
	rec := c.rec.open(id, c.setup)
	dir, err := os.MkdirTemp("", "maku-baseline-")
	if err != nil {
		return res, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := workspace(ctx, c.fixture, dir, a, c.setup, url); err != nil {
		return res, err
	}
	p := c.path(a, k, attempt)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return res, err
	}
	out, err := os.Create(logPath(p))
	if err != nil {
		return res, err
	}
	start := time.Now()
	res.Run.Ended, err = launch(ctx, sandboxed(c.home, dir, state, a, a.Argv(a.Model, url, k.Prompt)), out, rec.first, c.limit)
	_ = out.Close()
	if err != nil {
		return res, err
	}
	res.Seconds = time.Since(start).Seconds()
	var read bool
	res.Run.Calls, res.Run.Connected, read = c.rec.snapshot(id)
	transcript, err := os.ReadFile(logPath(p))
	if err != nil {
		return res, err
	}
	if a.Name == "claude" && res.Run.Connected {
		if err := onlyRecorder(a.Name, transcript); err != nil {
			return res, err
		}
	}
	res.SkillLoaded = skillLoaded(c.setup, read, transcript)
	res.Verdict = judgeBaseline(k, res.Run)
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return res, err
	}
	return res, os.WriteFile(p, b, 0o600)
}

// skillLoaded looks for the skill's own body, not its name or description, which every agent lists.
func skillLoaded(setup string, readOverMCP bool, transcript []byte) string {
	switch {
	case setup != setupFull:
		return "n/a"
	case readOverMCP || bytes.Contains(transcript, []byte("Maku runs work you do not want to babysit")):
		return "yes"
	}
	return "no"
}

func loadResult(p string) (baselineResult, bool) {
	var r baselineResult
	b, err := os.ReadFile(p)
	return r, err == nil && json.Unmarshal(b, &r) == nil
}

// report is the campaign's table: one row per prompt, the verdicts of its runs per agent, and the
// real failures by name.
func (c campaign) report() string {
	var b, bad strings.Builder
	fmt.Fprintf(&b, "Setup: %s\n\n| Prompt |", c.setup)
	for _, a := range c.agents {
		fmt.Fprintf(&b, " %s (`%s`) |", a.Name, a.Model)
	}
	b.WriteString("\n|---|" + strings.Repeat("---|", len(c.agents)) + "\n")
	missing := 0
	for _, k := range c.cases {
		fmt.Fprintf(&b, "| `%s` |", k.ID)
		for _, a := range c.agents {
			var verdicts, cells []string
			for attempt := 1; attempt <= c.attempts && (attempt == 1 || !k.RecordOnly); attempt++ {
				r, ok := loadResult(c.path(a, k, attempt))
				r.Verdict = judgeBaseline(k, r.Run) // judged again, so a corrected rule needs no new run
				if !ok || r.Verdict == verdictError {
					missing++
					cells = append(cells, "none")
					continue
				}
				cell := r.Verdict
				if len(r.Run.Calls) > 0 && r.Verdict != verdictPass {
					cell += " (" + r.Run.Calls[0].Tool + ")"
				}
				if r.SkillLoaded == "yes" {
					cell += " +skill"
				}
				verdicts, cells = append(verdicts, r.Verdict), append(cells, cell)
			}
			fmt.Fprintf(&b, " %s |", strings.Join(cells, ", "))
			if realFailure(verdicts) {
				fmt.Fprintf(&bad, "- `%s` on %s\n", k.ID, a.Name)
			}
		}
		b.WriteString("\n")
	}
	if bad.Len() == 0 {
		bad.WriteString("none\n")
	}
	fmt.Fprintf(&b, "\n`+skill` marks a run that read the skill. Runs with no answer: %d.\n\nReal failures (2 wrong runs or more):\n\n%s", missing, bad.String())
	return b.String()
}

func loadCases(p string) ([]baselineCase, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var out []baselineCase
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	err = d.Decode(&out)
	return out, err
}

// TestBaselineRun is the baseline itself. It calls models, so it runs only when asked. The
// environment narrows it: BASELINE_SETUP (full or mcp), BASELINE_AGENTS and BASELINE_CASES (comma
// lists), BASELINE_ATTEMPTS.
func TestBaselineRun(t *testing.T) {
	if os.Getenv("BASELINE_RUN") != "1" {
		t.Skip("set BASELINE_RUN=1: it calls models")
	}
	dir := os.Getenv("BASELINE_DIR")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases, err := loadCases(filepath.Join(dir, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec, base := newRecorder(t)
	c := campaign{setup: setupFull, attempts: 3, limit: 4 * time.Minute, home: home, fixture: filepath.Join(dir, "fixture"),
		results: filepath.Join(dir, "results"), rec: rec, base: base}
	switch v := os.Getenv("BASELINE_SETUP"); v {
	case "", setupFull:
	case setupMCP:
		c.setup = v
	default:
		t.Fatalf("BASELINE_SETUP is full or mcp, not %q", v)
	}
	if v := os.Getenv("BASELINE_ATTEMPTS"); v != "" {
		if _, err := fmt.Sscan(v, &c.attempts); err != nil {
			t.Fatal(err)
		}
	}
	chosen := func(env, name string) bool {
		v := os.Getenv(env)
		return v == "" || strings.Contains(","+v+",", ","+name+",")
	}
	for _, k := range cases {
		if chosen("BASELINE_CASES", k.ID) {
			c.cases = append(c.cases, k)
		}
	}
	for _, a := range baselineAgents() {
		if chosen("BASELINE_AGENTS", a.Name) {
			c.agents = append(c.agents, a)
		}
	}
	if len(c.cases) == 0 || len(c.agents) == 0 {
		t.Fatal("no such agent or prompt")
	}
	runErr := c.run(t.Context(), func(f string, a ...any) { fmt.Printf(f+"\n", a...) })
	if err := os.MkdirAll(c.results, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.results, "report-"+c.setup+".md"), []byte(c.report()), 0o600); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
}
````

- [ ] **Step 6: Run everything that calls no model**

The groups are independent, so run them together:

```bash
./run.sh -run XXX   # build once
./run.sh -run 'TestBaseline(Env|Sandbox|Cases|Judge|RealFailure|Recorder|OnlyRecorder|Run)$' -v & \
BASELINE_PROBE=1 ./run.sh -run TestBaselineProbe -v & \
./run.sh -race -run TestBaselineCampaign & wait
git -C "$MAKU" status --short internal
```

Expected: three `ok`, `TestBaselineRun` skipped, and no output from `git status`: the checkout is untouched.

- [ ] **Step 7: Commit**

```bash
git add -A && git commit -m "feat: run, resume and report the campaign"
```

## Task 5: Owner's gate, then one run of each agent

This task is the first to call a model. **Do not start it without the owner.**

- [ ] **Step 1: Get the prompts approved**

Show the owner the table in the spec. Apply their changes to `cases.json` and to the spec's table, then run `./run.sh -run TestBaselineCases` (expected: `ok`).

- [ ] **Step 2: The owner signs in to Codex and names its model**

The owner runs `codex login`, then opens `codex` and reads the default model with `/status`. Then:

```bash
codex login status                     # expected: Logged in
export BASELINE_CODEX_MODEL=<the model id /status shows>
```

- [ ] **Step 3: Run two prompts once on each agent**

```bash
BASELINE_RUN=1 BASELINE_ATTEMPTS=1 BASELINE_CASES=handoff-en,no-unrelated ./run.sh -timeout 30m -run 'TestBaselineRun$' -v
```

Expected: six lines, none with `error`. A `miss` or a `false_alarm` is a finding, not a fault of the runner.

- [ ] **Step 4: Check by hand that the runner tells the truth**

```bash
cat results/full/*/handoff-en-1.json                                                          # the call, its words, SkillLoaded
grep -c '' results/full/*/*.log                                                               # no transcript is empty
grep -liE 'not logged in|unauthorized|rate.?limit|permission denied' results/full/*/*.log     # expected: none
grep -m1 '"subtype":"init"' results/full/claude/no-unrelated-1.log | head -c 3000             # mcp_servers is maku alone; skills holds none of the owner's
```

Then read each `handoff-en-1.log` and confirm that `SkillLoaded` says what the transcript shows. These four are unproven until now:

| Unproven | If it is wrong |
|---|---|
| Claude Code reads the skill over MCP when run with `-p` | No skill in the init event and none read: give Claude Code `Skills: ".claude/skills"` in `baselineAgents`, as `maku setup claude --relay` does, and say so in the report |
| `--allowedTools mcp__maku` allows every Maku tool | A denied call shows in the log and never reaches the recorder: name the tools, `mcp__maku__handoff,mcp__maku__start,…` |
| `#high` in `--model` works with `opencode run` | OpenCode names an unknown model: drop `#high`, and record the change in the spec's Q9 |
| Codex shows its reads of `SKILL.md` in `--json` | `SkillLoaded` is "no" although it read the file: match what the log shows instead, in `skillLoaded` |

Fix what is wrong and run its tests again. Then set aside what the fault affected, so that it is run again: `mv results results-canary`.

- [ ] **Step 5: Commit what changed**

```bash
git add -A && git commit -m "fix: match what the real agents do" || echo "nothing to change"
```

## Task 6: The baseline

- [ ] **Step 1: Run it**

```bash
BASELINE_RUN=1 ./run.sh -timeout 6h -run 'TestBaselineRun$' -v 2>&1 | tee -a results/progress.log
```

Run it in the background. It makes 111 runs, less those kept from Task 5. Create `results/` first if Task 5 moved it. If it stops on two errors in a row, read the log it names, fix the cause (a login, a quota) and run the same command: finished runs are kept.

- [ ] **Step 2: Check that it is complete**

Run: `cat results/report-full.md`
Expected: "Runs with no answer: 0." If not, run step 1 again.

- [ ] **Step 3: Read every wrong run**

```bash
grep -lE '"Verdict": "(miss|wrong_tool|reworded|false_alarm)"' results/full/*/*.json
```

Read the `.json` and the `.log` of each. For `reworded`, compare the words: when the meaning and the words are intact and only a quote mark or an accent differs, the rule is wrong, not the agent. Fix `keepsWords` with a new row in `TestBaselineJudge`. Then run the step 1 command again: the report judges the stored calls with the new rule, and nothing is missing, so no model is called.

## Task 7: The report, and the decision

**Files:**
- Create: `/home/smana/Sources/maku/docs/superpowers/reports/<date>-maku-handoff-trigger-baseline.md`

- [ ] **Step 1: On a real failure only, run it again with the MCP server alone**

Take the prompts and the agents from the report's last list:

```bash
BASELINE_RUN=1 BASELINE_SETUP=mcp BASELINE_CASES=<ids> BASELINE_AGENTS=<names> ./run.sh -timeout 2h -run 'TestBaselineRun$' -v
```

| Full setup | MCP server only | The likely cause |
|---|---|---|
| fails | passes | The skill or the `/maku` command |
| fails | fails | The instructions, the tool descriptions or the model |

- [ ] **Step 2: Write the report**

Sections, in this order: the conclusion in two sentences; the table of `report-full.md`; the exact versions (`claude --version`, `codex --version`, `opencode --version`) and models; each real failure with its first call; the single wrong runs in one line each; what `record-status-unnamed` did; what 3 runs cannot show. Quote no transcript beyond the Maku call.

- [ ] **Step 3: Decide with the owner**

- **No real failure:** stop here. Skip Task 8. The folder stays for whoever needs it.
- **A real failure:** propose one wording change, to the text the table above points at, and wait for the owner's answer.

## Task 8: Only after a real failure: the fix, and the runner in maku

**Files:**
- Modify: the wording the owner chose, among `internal/maku/skill/maku-handoff/SKILL.md`, `internal/mcpwire/instructions.go` and the tool descriptions in `internal/humanapi/`
- Create: `internal/humanapi/handoffbaseline_*_test.go`, `internal/humanapi/testdata/handoff-baseline/`
- Modify: `taskfile.yaml`

- [ ] **Step 1: Make the change in a worktree**

```bash
git -C "$MAKU" worktree add .worktrees/handoff-wording -b fix/handoff-wording origin/main
export MAKU=/home/smana/Sources/maku/.worktrees/handoff-wording
(cd "$MAKU" && mise trust)
```

Edit the wording. Three tests hold these texts and must follow it: `internal/maku/skill/skill_test.go`, `internal/mcpwire/instructions_test.go` and `internal/humanapi/mcp_test.go`.

- [ ] **Step 2: Run all the prompts again, on the new wording**

`run.sh` follows `$MAKU`, so it now serves the changed text.

```bash
mv results results-before
mkdir results && BASELINE_RUN=1 ./run.sh -timeout 6h -run 'TestBaselineRun$' -v 2>&1 | tee -a results/progress.log
```

Expected: the prompts that failed no longer do, and no other prompt became a real failure. If not, go back to the owner with both tables.

- [ ] **Step 3: Move the runner into maku**

```bash
cd "$MAKU" && B=/home/smana/Sources/maku-handoff-baseline
for f in "$B"/src/*_test.go; do cp "$f" "internal/humanapi/handoffbaseline_$(basename "$f")"; done
mkdir -p internal/humanapi/testdata/handoff-baseline
cp -r "$B/cases.json" "$B/fixture" internal/humanapi/testdata/handoff-baseline/
```

Add to `taskfile.yaml`, under `tasks:`, beside `mcp:conformance`:

```yaml
  handoff:baseline:
    desc: Ask Claude Code, Codex and OpenCode for Maku in 13 ways, and check the first call. Calls models; needs their logins and BASELINE_CODEX_MODEL.
    cmds:
      - BASELINE_RUN=1 BASELINE_DIR="$PWD/internal/humanapi/testdata/handoff-baseline" go test -count=1 -timeout 6h -run 'TestBaselineRun$' -v ./internal/humanapi
```

In `TestBaselineCases` and `TestBaselineCampaign`, replace `os.Getenv("BASELINE_DIR")` with `filepath.Join("testdata", "handoff-baseline")`, and have the tests that call `bwrap` skip when `exec.LookPath("bwrap")` fails: CI may not have it. Add `internal/humanapi/testdata/handoff-baseline/results/` to `.gitignore`.

- [ ] **Step 4: Run the gate**

Run: `task check`, under a memory cap: `systemd-run --user --scope -q -p MemoryMax=6G env GOFLAGS=-p=4 GOMEMLIMIT=3GiB task check`
Expected: exit 0. Lint reads the moved files for the first time: fix what it reports, never disable a linter.

- [ ] **Step 5: Commit**

```bash
git add -A internal taskfile.yaml .gitignore
git commit -m "fix(skill): make coding agents call Maku when asked, and add a baseline to check it"
```

Ask the owner before pushing or opening the pull request. Its description holds both tables, before and after.
