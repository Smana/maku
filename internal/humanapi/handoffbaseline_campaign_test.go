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
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// skillBodyMarker is a phrase unique to SKILL.md's body (not its front matter description) used to
// detect whether an agent loaded the skill from disk.
const skillBodyMarker = "Every Maku tool answers with a block written for the developer."

// baselineDir returns the baseline assets directory (BASELINE_DIR when running via overlay, else
// testdata/handoff-baseline once committed inside internal/humanapi).
func baselineDir() string {
	if d := os.Getenv("BASELINE_DIR"); d != "" {
		return d
	}
	return filepath.Join("testdata", "handoff-baseline")
}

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
	if err := sandboxState(ctx, c.home, state, c.agents); err != nil {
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
	runHome, err := os.MkdirTemp("", "maku-baseline-home-")
	if err != nil {
		return res, err
	}
	defer func() { _ = os.RemoveAll(runHome) }()
	if err := prepareRunHome(state, runHome, a); err != nil {
		return res, err
	}
	if err := workspace(ctx, c.fixture, dir, a, c.setup, url); err != nil {
		return res, err
	}
	p := c.path(a, k, attempt)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return res, err
	}
	out, err := os.OpenFile(logPath(p), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return res, err
	}
	start := time.Now()
	res.Run.Ended, err = launch(ctx, sandboxed(c.home, dir, runHome, a.Argv(a.Model, url, k.Prompt)), out, rec.first, c.limit)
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
	if a.Name == "claude" {
		if err := onlyRecorder(a.Name, transcript); err != nil && (res.Run.Connected || !errors.Is(err, errNoInitEvent)) {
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
	case readOverMCP || bytes.Contains(transcript, []byte(skillBodyMarker)):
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

func filterCSV[T any](envName string, all []T, nameOf func(T) string) ([]T, error) {
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return all, nil
	}
	want := map[string]bool{}
	for part := range strings.SplitSeq(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			want[s] = true
		}
	}
	var out []T
	seen := map[string]bool{}
	for _, item := range all {
		n := nameOf(item)
		if want[n] {
			out = append(out, item)
			seen[n] = true
		}
	}
	for k := range want {
		if !seen[k] {
			return nil, fmt.Errorf("%s: unknown entry %q", envName, k)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: empty selection", envName)
	}
	return out, nil
}

// TestBaselineRun is the baseline itself. It calls models, so it runs only when asked. The
// environment narrows it: BASELINE_SETUP (full or mcp), BASELINE_AGENTS and BASELINE_CASES (comma
// lists), BASELINE_ATTEMPTS.
func TestBaselineRun(t *testing.T) {
	if os.Getenv("BASELINE_RUN") != "1" {
		t.Skip("set BASELINE_RUN=1: it calls models")
	}
	requireBwrap(t)
	dir := baselineDir()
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
	if v := strings.TrimSpace(os.Getenv("BASELINE_ATTEMPTS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("BASELINE_ATTEMPTS must be a positive integer, not %q", v)
		}
		c.attempts = n
	}
	if c.cases, err = filterCSV("BASELINE_CASES", cases, func(k baselineCase) string { return k.ID }); err != nil {
		t.Fatal(err)
	}
	if c.agents, err = filterCSV("BASELINE_AGENTS", baselineAgents(), func(a baselineAgent) string { return a.Name }); err != nil {
		t.Fatal(err)
	}
	var logMu sync.Mutex
	runErr := c.run(t.Context(), func(f string, a ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		fmt.Printf(f+"\n", a...)
	})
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
