// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mdlinks"
)

type linksMerger struct {
	runs      []forge.WorkflowRun
	artifacts map[int64][]LinkFinding
	files     map[string]string
}

func (m *linksMerger) WorkflowRuns(context.Context, string) ([]forge.WorkflowRun, error) {
	return m.runs, nil
}

func (m *linksMerger) RunArtifact(_ context.Context, id int64, _, _ string) ([]byte, error) {
	fs, ok := m.artifacts[id]
	if !ok {
		return nil, fmt.Errorf("run %d has no artifact", id)
	}
	return json.Marshal(fs)
}

func (m *linksMerger) FileAt(_ context.Context, p, _ string) (string, error) { return m.files[p], nil }

func linksClass() config.Class {
	return config.Class{AllowedFiles: []string{`^(docs|website/content)/.+\.md$`},
		ProtectedFiles: []string{`^docs/(superpowers|specs)/`, `^website/content/docs/decisions/`},
		Oracle:         &config.Oracle{Probe: "dead-links", Workflow: "dead-links.yaml", MaxFindings: 10}}
}

const goneURL = "https://example.com/gone"

// Offline proof 8: a finding is kept only when both runs report it, the class may change its
// file, and it is a link target there on main.
func TestTheDeadLinksProbe(t *testing.T) {
	both := []LinkFinding{
		{File: "docs/a.md", Line: 3, URL: goneURL, Status: "404", Archive: "https://web.archive.org/web/20261011195309/" + goneURL},
		{File: "docs/specs/x.md", Line: 1, URL: goneURL, Status: "404"},                 // protected
		{File: "docs/a.md", Line: 9, URL: "https://example.com/prose", Status: "410"},   // prose, not a link target
		{File: "docs/a.md", Line: 4, URL: "https://example.com/fenced", Status: "404"},  // inside a fence
		{File: "docs/a.md", Line: 5, URL: "https://example.com/limited", Status: "429"}, // never a finding
		{File: "docs/a.md", Line: 6, URL: "http://example.com/plain", Status: "404"},    // R52 cannot retarget http
		{File: "../etc/passwd", Line: 1, URL: goneURL, Status: "404"},                   // not a clean path
	}
	once := LinkFinding{File: "docs/a.md", Line: 7, URL: "https://example.com/once", Status: "404"}
	m := &linksMerger{
		runs: []forge.WorkflowRun{
			{ID: 30, Event: "pull_request", Branch: "agent/abcdefgh", Conclusion: "success"}, // a pull request's run
			{ID: 20, Event: "schedule", Branch: "main", Conclusion: "success"},
			{ID: 15, Event: "workflow_dispatch", Branch: "main", Actor: "stranger", Conclusion: "success"},
			{ID: 10, Event: "workflow_dispatch", Branch: "main", Actor: "Smana", Conclusion: "success"},
		},
		artifacts: map[int64][]LinkFinding{20: append(both, once), 10: both, 30: {once}, 15: {once}},
		files: map[string]string{"docs/a.md": "[a](" + goneURL + ") and [b](https://example.com/once).\n" +
			"See https://example.com/prose.\n```\n[c](https://example.com/fenced)\n```\n[d](https://example.com/limited) [e](http://example.com/plain)\n"},
	}
	rc := &config.Repository{Name: "Smana/cloud-native-ref", Maintainers: []string{"Smana"}}
	got, err := deadLinks(t.Context(), m, rc, linksClass())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].File != "docs/a.md" || got[0].URL != goneURL || got[0].Archive == "" {
		t.Fatalf("got %+v", got)
	}
	text, spec, _ := deadLinksTask(got, 0)
	golden := filepath.Join("testdata", "dead-links-task.golden")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		_ = os.MkdirAll("testdata", 0o755)
		_ = os.WriteFile(golden, []byte(text), 0o644)
	}
	if want, err := os.ReadFile(golden); err != nil || string(want) != text {
		t.Fatalf("task text differs from %s:\n%s", golden, text)
	}
	if len(spec) != 1 || spec[0].URL != goneURL {
		t.Fatalf("%+v", spec)
	}
	// A failed run among the newest two: nothing, not a half-agreed set.
	m.runs[1].Conclusion = "failure"
	if got, err := deadLinks(t.Context(), m, rc, linksClass()); err != nil || len(got) != 0 {
		t.Fatalf("a failed run finds nothing: %+v %v", got, err)
	}
}

func TestParseFindingsIsStrict(t *testing.T) {
	if _, err := ParseFindings([]byte(`[{"file":"a.md","url":"https://x","status":"404","line":1,"note":"x"}]`)); err == nil {
		t.Fatal("an unknown key refuses the file")
	}
	if _, err := ParseFindings([]byte(`[] []`)); err == nil {
		t.Fatal("trailing data refuses the file")
	}
}

// A run's findings that break a bound are refused whole: a missing field, an
// archive that is no Wayback snapshot of the URL, a URL carrying whitespace.
func TestAnUntrustworthyRunFindsNothing(t *testing.T) {
	good := LinkFinding{File: "docs/a.md", Line: 3, URL: goneURL, Status: "404"}
	two := LinkFinding{File: "docs/a.md", Line: 4, URL: "https://example.com/two", Status: "404"}
	cl := linksClass()
	cl.Oracle.MaxFindings = 1
	for name, bad := range map[string][]LinkFinding{
		"no URL":          {good, {File: "docs/a.md", Line: 1, Status: "404"}},
		"no line":         {good, {File: "docs/a.md", URL: "https://example.com/x", Status: "404"}},
		"foreign archive": {{File: "docs/a.md", Line: 3, URL: "https://example.com/three", Status: "404", Archive: "https://evil.example/web/1/https://example.com/three"}},
		"archive of another page": {{File: "docs/a.md", Line: 3, URL: "https://example.com/three", Status: "404",
			Archive: "https://web.archive.org/web/2026/https://example.com/other"}},
		"space in URL": {{File: "docs/a.md", Line: 3, URL: "https://example.com/a b", Status: "404"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := cl
			c.Oracle = &config.Oracle{Probe: "dead-links", Workflow: "dead-links.yaml", MaxFindings: 10}
			m := &linksMerger{
				runs:      []forge.WorkflowRun{{ID: 2, Event: "schedule", Branch: "main", Conclusion: "success"}, {ID: 1, Event: "schedule", Branch: "main", Conclusion: "success"}},
				artifacts: map[int64][]LinkFinding{2: append([]LinkFinding{good, two}, bad...), 1: append([]LinkFinding{good, two}, bad...)},
				files:     map[string]string{"docs/a.md": "[a](" + goneURL + ") [b](https://example.com/two) [c](https://example.com/three)"},
			}
			rc := &config.Repository{Name: "Smana/cloud-native-ref", Maintainers: []string{"Smana"}}
			got, err := deadLinks(t.Context(), m, rc, c)
			if len(got) != 0 || !errors.Is(err, ErrFindingsRefused) {
				t.Fatalf("a refused run finds nothing, and says why: %+v %v", got, err)
			}
		})
	}
}

// The same finding repeated is one; a run of another workflow's actor or a pull request is ignored.
func TestDeadLinksDedupes(t *testing.T) {
	f := LinkFinding{File: "docs/a.md", Line: 3, URL: goneURL, Status: "404", Archive: "https://web.archive.org/web/2026/" + goneURL}
	m := &linksMerger{
		runs:      []forge.WorkflowRun{{ID: 2, Event: "schedule", Branch: "main", Conclusion: "success"}, {ID: 1, Event: "schedule", Branch: "main", Conclusion: "success"}},
		artifacts: map[int64][]LinkFinding{2: {f, f, f}, 1: {f}},
		files:     map[string]string{"docs/a.md": "[a](" + goneURL + ")"},
	}
	cl := linksClass()
	cl.Oracle.MaxFindings = 1
	got, err := deadLinks(t.Context(), m, &config.Repository{Name: "r"}, cl)
	if err != nil || len(got) != 1 {
		t.Fatalf("three copies are one, within a cap of one: %+v %v", got, err)
	}
}

func runPair(a2, a1 []LinkFinding, file string) *linksMerger {
	return &linksMerger{
		runs:      []forge.WorkflowRun{{ID: 2, Event: "schedule", Branch: "main", Conclusion: "success"}, {ID: 1, Event: "schedule", Branch: "main", Conclusion: "success"}},
		artifacts: map[int64][]LinkFinding{2: a2, 1: a1},
		files:     map[string]string{"docs/a.md": file},
	}
}

// Past the cap the first findings in file-then-URL order are kept, with no error.
func TestDeadLinksTruncatesAtTheCap(t *testing.T) {
	var fs []LinkFinding
	body := ""
	for _, n := range []string{"c", "a", "b"} {
		u := "https://example.com/" + n
		fs = append(fs, LinkFinding{File: "docs/a.md", Line: 1, URL: u, Status: "404", Archive: "https://web.archive.org/web/2026/" + u})
		body += "[" + n + "](" + u + ") "
	}
	cl := linksClass()
	cl.Oracle.MaxFindings = 2
	got, err := deadLinks(t.Context(), runPair(fs, fs, body), &config.Repository{Name: "r"}, cl)
	if err != nil || len(got) != 2 || got[0].URL != "https://example.com/a" || got[1].URL != "https://example.com/b" {
		t.Fatalf("%+v %v", got, err)
	}
}

// MC5: both runs must say gone; a 429 in either run, or a 429 then a 404 in one, decides it.
func TestAFindingIsGoneInBothRuns(t *testing.T) {
	at := func(s string) LinkFinding {
		return LinkFinding{File: "docs/a.md", Line: 1, URL: goneURL, Status: s, Archive: "https://web.archive.org/web/2026/" + goneURL}
	}
	for name, c := range map[string]struct {
		newest, prev []LinkFinding
		want         int
	}{
		"429 before, 404 now":  {[]LinkFinding{at("404")}, []LinkFinding{at("429")}, 0},
		"404 before, 503 now":  {[]LinkFinding{at("503")}, []LinkFinding{at("404")}, 0},
		"404 in both":          {[]LinkFinding{at("404")}, []LinkFinding{at("404")}, 1},
		"429 then 404 in one":  {[]LinkFinding{at("429"), at("404")}, []LinkFinding{at("410")}, 1},
		"404 then 429 in prev": {[]LinkFinding{at("404")}, []LinkFinding{at("404"), at("429")}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := deadLinks(t.Context(), runPair(c.newest, c.prev, "[a]("+goneURL+")"), &config.Repository{Name: "r"}, linksClass())
			if err != nil || len(got) != c.want {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

// A malformed finding refuses the run wherever it sorts: past the cap too.
func TestAMalformedFindingPastTheCapStillRefusesTheRun(t *testing.T) {
	good := LinkFinding{File: "docs/a.md", Line: 3, URL: goneURL, Status: "404", Archive: "https://web.archive.org/web/2026/" + goneURL}
	bad := LinkFinding{File: "docs/z.md", Line: 1, URL: "https://example.com/zzz b", Status: "404"}
	m := runPair([]LinkFinding{good, bad}, []LinkFinding{good, bad}, "[a]("+goneURL+")")
	cl := linksClass()
	cl.Oracle.MaxFindings = 1
	got, err := deadLinks(t.Context(), m, &config.Repository{Name: "r"}, cl)
	if len(got) != 0 || !errors.Is(err, ErrFindingsRefused) {
		t.Fatalf("a malformed finding after the cap refuses the run: %+v %v", got, err)
	}
}

// A finding with no snapshot can never pass the oracle: the probe drops it, and a run whose
// findings all lack one is the no-findings outcome.
func TestAFindingWithNoSnapshotIsDropped(t *testing.T) {
	with := LinkFinding{File: "docs/a.md", Line: 3, URL: goneURL, Status: "404", Archive: "https://web.archive.org/web/2026/" + goneURL}
	without := LinkFinding{File: "docs/a.md", Line: 4, URL: "https://example.com/two", Status: "404"}
	file := "[a](" + goneURL + ") [b](https://example.com/two)"
	cl := linksClass()
	got, err := deadLinks(t.Context(), runPair([]LinkFinding{with, without}, []LinkFinding{with, without}, file), &config.Repository{Name: "r"}, cl)
	if err != nil || len(got) != 1 || got[0].URL != goneURL {
		t.Fatalf("only the finding with a snapshot stays: %+v %v", got, err)
	}
	got, err = deadLinks(t.Context(), runPair([]LinkFinding{without}, []LinkFinding{without}, file), &config.Repository{Name: "r"}, cl)
	if err != nil || len(got) != 0 {
		t.Fatalf("none left is no finding: %+v %v", got, err)
	}
}

// The gate's links-only shape refuses some repairs. The probe asks for none of them: a run could only fail.
func TestAFindingTheGateWouldRefuseIsDropped(t *testing.T) {
	const day = "https://web.archive.org/web/20261011195309/"
	for name, c := range map[string]struct {
		url, archive string // archive is day's copy of url unless set
		page         string // links url once unless set
		keep         bool
	}{
		"a plain URL":                   {url: goneURL, keep: true},
		"a character that is not plain": {url: "https://example.com/a,b"},
		"a port":                        {url: "https://example.com:8080/a"},
		"a path that leaves its owner":  {url: "https://example.com/a/../b"},
		"a snapshot with no full year":  {url: goneURL, archive: "https://web.archive.org/web/1/" + goneURL},
		"written with an entity":        {url: "https://example.com/?a=1&b=2", page: "[a](https://example.com/?a=1&amp;b=2)"},
		"written both ways":             {url: "https://example.com/?a=1&b=2", page: "[a](https://example.com/?a=1&amp;b=2) [b](https://example.com/?a=1&b=2)"},
	} {
		t.Run(name, func(t *testing.T) {
			f := LinkFinding{File: "docs/a.md", Line: 1, URL: c.url, Status: "404", Archive: cmp.Or(c.archive, day+c.url)}
			page := cmp.Or(c.page, "[a]("+c.url+")")
			got, err := deadLinks(t.Context(), runPair([]LinkFinding{f}, []LinkFinding{f}, page), &config.Repository{Name: "r"}, linksClass())
			if err != nil || (len(got) == 1) != c.keep {
				t.Fatalf("kept %+v %v, want kept %v", got, err, c.keep)
			}
			fixed := strings.ReplaceAll(strings.ReplaceAll(page, "&amp;", "&"), c.url, f.Archive)
			if m := mdlinks.Judge(map[string]string{f.File: page}, map[string]string{f.File: fixed}); (m.Violation == "" && !m.External) != c.keep {
				t.Fatalf("the gate says %q of the repair", m.Violation)
			}
		})
	}
}

// Nothing repairs a dead link the gate would refuse to move, so the log names it for a maintainer.
func TestADroppedRepairIsNamedInTheLog(t *testing.T) {
	const day, entity = "https://web.archive.org/web/20261011195309/", "https://example.com/?a=1&b=2"
	var fs []LinkFinding
	for _, u := range []string{goneURL, "https://example.com/a,b", entity, "https://example.com/prose,x"} {
		fs = append(fs, LinkFinding{File: "docs/a.md", Line: 1, URL: u, Status: "404", Archive: day + u})
	}
	m := runPair(fs, fs, "[a]("+goneURL+") [b](https://example.com/a,b) [c](https://example.com/?a=1&amp;b=2) https://example.com/prose,x")
	var logged strings.Builder
	got, err := evaluateRuns(t.Context(), m, m.runs, linksClass(), slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	var urls []string
	for line := range strings.Lines(logged.String()) {
		var l struct{ Level, File, URL string }
		if err := json.Unmarshal([]byte(line), &l); err != nil || l.Level != "WARN" || l.File != "docs/a.md" {
			t.Fatalf("%q %v", line, err)
		}
		urls = append(urls, l.URL)
	}
	slices.Sort(urls)
	if want := []string{entity, "https://example.com/a,b"}; !slices.Equal(urls, want) {
		t.Fatalf("the log names %q, want %q", urls, want)
	}
}

// The task text stays under caps.maxTextBytes: findings that would pass it are left out whole.
func TestTheTaskTextStopsAtTheTextCap(t *testing.T) {
	var fs []LinkFinding
	for _, n := range []string{"a", "b", "c"} {
		u := "https://example.com/" + n
		fs = append(fs, LinkFinding{File: "docs/a.md", Line: 1, URL: u, Status: "404", Archive: "https://web.archive.org/web/2026/" + u})
	}
	full, _, _ := deadLinksTask(fs, 0)
	text, spec, left := deadLinksTask(fs, len(full)-1)
	if len(spec) != 2 || left != 1 || len(text) > len(full)-1 || spec[1].URL != "https://example.com/b" {
		t.Fatalf("two fit, one is left out, within the bound: %d findings, %d left, %d bytes of %d", len(spec), left, len(text), len(full)-1)
	}
}

// MR3: a finding outside a binding's narrowing is no finding of the class.
func TestAFindingOutsideTheNarrowingIsDropped(t *testing.T) {
	cl := config.Class{AllowedFiles: []string{`^.+\.md$`}, NarrowedFiles: []string{`^website/content/.+\.md$`}}
	for file, want := range map[string]string{"docs/a.md": "path_not_allowed", "website/content/a.md": ""} {
		_, drop, err := keepable(LinkFinding{File: file, Line: 1, URL: "https://example.com/x", Status: "404"}, cl)
		if err != nil || drop != want {
			t.Errorf("%s: drop %q err %v, want %q", file, drop, err, want)
		}
	}
}
