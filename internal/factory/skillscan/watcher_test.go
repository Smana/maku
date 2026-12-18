// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

const (
	wRepo       = "Smana/cloud-native-ref"
	wMerger     = "ogenki-agent-merger[bot]"
	wFactory    = "ogenki-agent-factory[bot]"
	wMaintainer = "Smana"
	wMergerID   = 424242
	headA       = "1a2b3c4d5e6f00000000000000000000000000aa"
	headB       = "1a2b3c4d5e6f00000000000000000000000000bb" // shares A's first 38 hex
)

var errBoom = errors.New("boom")

// fakeForge is the factory App's view of one repository: open pull requests, their files, a tree
// and file contents per head, the comments, and the base branch's rules.
type fakeForge struct {
	now        func() time.Time
	prs        []forge.PRSummary
	compare    map[string][]forge.FilePatch // CompareFiles against the default branch, by head
	pairs      map[string][]forge.FilePatch // CompareFiles against any other base, by "<base>...<head>"
	bases      []string                     // every base CompareFiles was asked for
	branch     string                       // the default branch ("" : main)
	infoErr    error
	live       string // the pull request's head as PullRequest reads it now ("" : the listed one)
	filesErr   error
	filesCalls int
	trees      map[string][]forge.TreeEntry
	contents   map[string]map[string]string // head → path → body
	reads      []string                     // head:path read through FileAtCommit
	comments   map[int][]forge.Comment      // oldest first
	posted     []string
	rules      []forge.RequiredStatus
	rulesErr   error
}

func (f *fakeForge) OpenPullRequests(context.Context) ([]forge.PRSummary, error) { return f.prs, nil }

func (f *fakeForge) CompareFiles(_ context.Context, base, head string) ([]forge.FilePatch, error) {
	f.filesCalls++
	if f.filesErr != nil {
		return nil, f.filesErr
	}
	f.bases = append(f.bases, base)
	if fs, ok := f.pairs[base+"..."+head]; ok {
		return fs, nil
	}
	info, _ := f.RepositoryInfo(context.Background())
	fs, ok := f.compare[head]
	if base != "refs/heads/"+info.DefaultBranch || !ok {
		return nil, errors.New("compare not set")
	}
	return fs, nil
}

func (f *fakeForge) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	if f.infoErr != nil {
		return forge.RepositoryInfo{}, f.infoErr
	}
	if f.branch == "" {
		return forge.RepositoryInfo{FullName: wRepo, DefaultBranch: "main"}, nil
	}
	return forge.RepositoryInfo{FullName: wRepo, DefaultBranch: strings.TrimSpace(f.branch)}, nil
}

func (f *fakeForge) PullRequest(_ context.Context, number int) (forge.PR, error) {
	head := f.live
	if head == "" {
		head = f.prs[0].HeadSHA
	}
	return forge.PR{Number: number, HeadSHA: head}, nil
}

func (f *fakeForge) Tree(_ context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error) {
	if !recursive {
		return nil, false, errors.New("not recursive")
	}
	return f.trees[sha], false, nil
}

func (f *fakeForge) FileAtCommit(_ context.Context, sha, path string) (forge.FileContent, bool, error) {
	f.reads = append(f.reads, sha+":"+path)
	b, ok := f.contents[sha][path]
	if !ok {
		return forge.FileContent{}, false, nil
	}
	return forge.FileContent{Path: path, Bytes: []byte(b), SizeBytes: int64(len(b))}, true, nil
}

func (f *fakeForge) CommentWithID(_ context.Context, number int, body string) (int64, error) {
	f.posted = append(f.posted, body)
	f.add(number, forge.Comment{Author: wFactory, Body: body})
	return int64(len(f.posted)), nil
}

// add appends c, at the fake clock unless it carries its own time.
func (f *fakeForge) add(number int, c forge.Comment) {
	if c.At.IsZero() {
		c.At = f.now()
	}
	if f.comments == nil {
		f.comments = map[int][]forge.Comment{}
	}
	f.comments[number] = append(f.comments[number], c)
}

func (f *fakeForge) RecentComments(_ context.Context, number int) ([]forge.Comment, error) {
	cs := slices.Clone(f.comments[number])
	slices.Reverse(cs)
	return cs, nil
}

func (f *fakeForge) BranchRules(context.Context, string) ([]forge.RequiredStatus, error) {
	return f.rules, f.rulesErr
}

// setCall is one SetStatus the merger made.
type setCall struct{ sha, state, description string }

// fakeMerger is the merger App: the rollup per head (the latest status per context), and the
// statuses it set.
type fakeMerger struct {
	statuses  map[string][]forge.Status
	set       []setCall
	reads     int // CommitStatus calls
	setErr    error
	failFinal bool // refuse every status but pending
}

func (m *fakeMerger) CommitStatus(_ context.Context, sha, statusContext string) (forge.Status, bool, error) {
	m.reads++
	for _, s := range m.statuses[sha] {
		if s.Context == statusContext {
			return s, true, nil
		}
	}
	return forge.Status{}, false, nil
}

func (m *fakeMerger) SetStatus(_ context.Context, sha, state, statusContext, description, _ string) error {
	if statusContext != StatusContext {
		return fmt.Errorf("context %q", statusContext)
	}
	if m.setErr != nil {
		return m.setErr
	}
	if m.failFinal && state != "pending" {
		return errBoom
	}
	m.set = append(m.set, setCall{sha, state, description})
	m.post(sha, state, wMerger)
	return nil
}

// post makes state, by creator, the latest maku/skill-scan status on sha.
func (m *fakeMerger) post(sha, state, creator string) {
	if m.statuses == nil {
		m.statuses = map[string][]forge.Status{}
	}
	m.statuses[sha] = []forge.Status{{Context: StatusContext, State: state, Creator: creator}}
}

type fakeScanner struct {
	rep   Report
	fail  *Failure
	calls []Input
}

func (s *fakeScanner) Scan(_ context.Context, in Input) (Report, *Failure) {
	s.calls = append(s.calls, in)
	return s.rep, s.fail
}

type fakeCounter struct {
	outcomes  []string
	durations int
}

func (c *fakeCounter) SkillScan(_ context.Context, outcome string) {
	c.outcomes = append(c.outcomes, outcome)
}
func (c *fakeCounter) SkillScanDuration(context.Context, float64) { c.durations++ }

type watcherRig struct {
	w     *Watcher
	f     *fakeForge
	m     *fakeMerger
	s     *fakeScanner
	c     *fakeCounter
	clock time.Time
}

// newWatcherRig owns wRepo with one open pull request, #7 at headA against main.
func newWatcherRig(t *testing.T) *watcherRig {
	t.Helper()
	r := &watcherRig{clock: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)}
	now := func() time.Time { return r.clock }
	r.f = &fakeForge{now: now, compare: map[string][]forge.FilePatch{}, trees: map[string][]forge.TreeEntry{}, contents: map[string]map[string]string{}}
	r.m = &fakeMerger{}
	r.s = &fakeScanner{rep: Report{Version: "2.13.9", Complete: true, Max: "NONE"}}
	r.c = &fakeCounter{}
	r.setHead(headA)
	r.w = &Watcher{
		Clients: func(repo string) (Forge, Merger, bool) {
			if repo != wRepo {
				return nil, nil, false
			}
			return r.f, r.m, true
		},
		Required: func(rules []forge.RequiredStatus) (bool, error) {
			for _, rule := range rules {
				if rule.Context == StatusContext && rule.IntegrationID == wMergerID {
					return true, nil
				}
			}
			return false, nil
		},
		Repos: func() []config.Repository {
			return []config.Repository{{Name: wRepo, Maintainers: []string{wMaintainer}, Merge: config.Merge{MergerLogin: wMerger}}}
		},
		FactoryLogin: func() string { return wFactory },
		Runner:       r.s,
		Metrics:      r.c,
		Now:          now,
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return r
}

// setHead moves #7 to head.
func (r *watcherRig) setHead(head string) {
	r.f.prs = []forge.PRSummary{{Number: 7, HeadSHA: head, BaseRef: "main"}}
}

// skill puts a skill directory's files at head and on #7's file list.
func (r *watcherRig) skill(head, name string, files map[string]string) {
	if r.f.contents[head] == nil {
		r.f.contents[head] = map[string]string{}
	}
	for p, body := range files {
		full := ".agents/skills/" + name + "/" + p
		r.f.trees[head] = append(r.f.trees[head], forge.TreeEntry{Path: full, Mode: "100644", Type: "blob", Size: int64(len(body))})
		r.f.contents[head][full] = body
	}
	r.f.trees[head] = append(r.f.trees[head], forge.TreeEntry{Path: ".agents/skills/" + name, Mode: "040000", Type: "tree"})
	r.f.compare[head] = append(r.f.compare[head], forge.FilePatch{Path: ".agents/skills/" + name + "/SKILL.md", Status: "modified"})
}

func (r *watcherRig) pass(t *testing.T) {
	t.Helper()
	r.w.pass(t.Context())
	r.clock = r.clock.Add(time.Minute)
}

func (r *watcherRig) states() []string {
	var out []string
	for _, s := range r.m.set {
		out = append(out, s.state)
	}
	return out
}

func (r *watcherRig) last(t *testing.T) setCall {
	t.Helper()
	if len(r.m.set) == 0 {
		t.Fatal("no status set")
	}
	return r.m.set[len(r.m.set)-1]
}

const skillMD = "---\nname: chart-bump\ndescription: Bumps a Helm chart's version. Use it when a chart changes.\n---\nBody.\n"

// A required maku/skill-scan applies to every pull request on the branch (a ruleset cannot scope it
// by path), so a head that changes no skill passes once, with no scan and no comment.
func TestWatcherPullRequestNotTouchingSkills(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headA] = []forge.FilePatch{{Path: "README.md", Status: "modified"}}
	r.pass(t)
	r.pass(t)
	if want := []setCall{{headA, "success", "no skill files changed"}}; !slices.Equal(r.m.set, want) {
		t.Fatalf("statuses %v, want %v", r.m.set, want)
	}
	if len(r.s.calls) != 0 || len(r.f.posted) != 0 {
		t.Fatalf("scans %d, comments %d: want none", len(r.s.calls), len(r.f.posted))
	}
	if r.f.filesCalls != 1 {
		t.Fatalf("files listed %d times over two passes, want once: the head is quiet", r.f.filesCalls)
	}

	r.w.quiet = newBounded[struct{}](maxCache) // a restart: the merger's status is the record
	r.pass(t)
	if len(r.m.set) != 1 || r.f.filesCalls != 1 {
		t.Fatalf("after a restart: statuses %v, file reads %d", r.m.set, r.f.filesCalls)
	}

	r.setHead(headB) // a push adds a skill
	r.skill(headB, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.pass(t)
	if len(r.s.calls) != 1 || r.last(t).sha != headB || r.last(t).state != "success" || len(r.f.posted) != 1 {
		t.Fatalf("the new head was not scanned: scans %d, statuses %v", len(r.s.calls), r.m.set)
	}
}

// A refused status leaves the head unquiet, backed off, and posted later.
func TestWatcherNoSkillStatusRefused(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headA] = []forge.FilePatch{{Path: "README.md", Status: "modified"}}
	r.m.setErr = errBoom
	r.pass(t)
	r.m.setErr = nil
	r.clock = r.clock.Add(2 * time.Minute)
	r.pass(t)
	if want := []setCall{{headA, "success", "no skill files changed"}}; !slices.Equal(r.m.set, want) {
		t.Fatalf("statuses %v, want %v", r.m.set, want)
	}
}

func TestWatcherScansANewHead(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD, "scripts/bump.sh": "#!/bin/sh\necho ok\n"})
	r.f.compare[headA] = []forge.FilePatch{{Path: ".agents/skills/chart-bump/SKILL.md", Status: "modified"}} // one file changed
	r.pass(t)

	if got := r.states(); !slices.Equal(got, []string{"pending", "success"}) {
		t.Fatalf("states %v, want pending then success", got)
	}
	if len(r.s.calls) != 1 {
		t.Fatalf("%d scans, want 1", len(r.s.calls))
	}
	in := r.s.calls[0]
	if in.Repo != wRepo || in.Number != 7 || in.Head != headA {
		t.Fatalf("scanned %s#%d@%s", in.Repo, in.Number, in.Head)
	}
	if len(in.Files) != 2 || string(in.Files["chart-bump/scripts/bump.sh"]) == "" || string(in.Files["chart-bump/SKILL.md"]) != skillMD {
		t.Fatalf("input %v, want every file of the directory at the head", keys(in.Files))
	}
	if len(r.f.posted) != 1 || !strings.HasPrefix(r.f.posted[0], Marker(headA)) {
		t.Fatalf("comments %q, want one with the marker", r.f.posted)
	}
	if !strings.Contains(r.f.posted[0], "<!-- maku:skill-scan-verdict clean - -->") {
		t.Fatalf("the comment records no verdict:\n%s", r.f.posted[0])
	}
	if !slices.Equal(r.c.outcomes, []string{"clean"}) || r.c.durations != 1 {
		t.Fatalf("counted %v and %d durations", r.c.outcomes, r.c.durations)
	}
	r.pass(t) // the merger's success is the record: nothing more
	if len(r.s.calls) != 1 || len(r.f.posted) != 1 || len(r.m.set) != 2 {
		t.Fatalf("a second pass acted: scans %d, comments %d, statuses %v", len(r.s.calls), len(r.f.posted), r.m.set)
	}
}

func keys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestWatcherVerdicts(t *testing.T) {
	for name, c := range map[string]struct {
		rep     Report
		fail    *Failure
		state   string
		desc    string
		comment []string
		outcome string
	}{
		"a high finding": {
			rep:     Report{Version: "2.13.9", Complete: true, Max: "HIGH", Findings: []Finding{{Severity: "HIGH", File: "SKILL.md", Line: 3, Category: "exfil", Title: "curl"}}},
			state:   "failure",
			desc:    "high finding: a maintainer overrides with /factory skill-override",
			comment: []string{HoldReason, "`/factory skill-override " + headA + " <reason>`", "<!-- maku:skill-scan-verdict high - -->"},
			outcome: "high",
		},
		"a failed scan": {
			fail:    &Failure{Code: FailTimeout},
			state:   "failure",
			desc:    "scan failed: timeout",
			comment: []string{"scan failed: `timeout`", "<!-- maku:skill-scan-verdict failed timeout -->"},
			outcome: "failed",
		},
		"findings, none high": {
			rep:     Report{Version: "2.13.9", Complete: true, Max: "MEDIUM", Findings: []Finding{{Severity: "MEDIUM", File: "SKILL.md"}}},
			state:   "success",
			desc:    "findings, none high",
			comment: []string{"<!-- maku:skill-scan-verdict findings - -->"},
			outcome: "findings",
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
			r.s.rep, r.s.fail = c.rep, c.fail
			r.pass(t)
			if got := r.last(t); got.state != c.state || got.description != c.desc {
				t.Fatalf("status %+v, want %s %q", got, c.state, c.desc)
			}
			for _, want := range c.comment {
				if len(r.f.posted) != 1 || !strings.Contains(r.f.posted[0], want) {
					t.Fatalf("comment lacks %q:\n%v", want, r.f.posted)
				}
			}
			if !slices.Equal(r.c.outcomes, []string{c.outcome}) {
				t.Fatalf("counted %v, want %s", r.c.outcomes, c.outcome)
			}
		})
	}
}

func TestWatcherReadsTheMergersStatusFirst(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.m.post(headA, "success", wMerger)
	r.pass(t)
	if len(r.s.calls) != 0 || len(r.f.posted) != 0 || len(r.m.set) != 0 || r.f.filesCalls != 0 {
		t.Fatalf("scans %d, comments %d, statuses %v, file reads %d: want none", len(r.s.calls), len(r.f.posted), r.m.set, r.f.filesCalls)
	}
}

// C2: a status of the context posted by any other login is no record.
func TestWatcherAForeignSuccessBeforeTheScanIsAbsent(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "CRITICAL"}
	r.m.post(headA, "success", "github-actions[bot]")
	r.pass(t)
	if len(r.s.calls) != 1 || r.last(t).state != "failure" {
		t.Fatalf("scans %d, statuses %v: want one scan and the merger's failure", len(r.s.calls), r.m.set)
	}
}

func TestWatcherAForeignSuccessAfterAFailure(t *testing.T) {
	for name, c := range map[string]struct {
		marker   bool
		rescans  int
		comments int
	}{
		"the marker records the verdict": {marker: true, rescans: 0, comments: 1},
		"no marker comment":              {marker: false, rescans: 1, comments: 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
			r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
			r.pass(t)
			if r.last(t).state != "failure" {
				t.Fatalf("statuses %v", r.m.set)
			}
			if !c.marker {
				r.f.comments[7] = nil
				r.f.posted = nil
			}
			r.m.post(headA, "success", "github-actions[bot]") // the rollup's latest
			r.pass(t)
			if got := r.last(t); got.state != "failure" || got.description != "high finding: a maintainer overrides with /factory skill-override" {
				t.Fatalf("status %+v, want the merger's failure again", got)
			}
			if len(r.s.calls)-1 != c.rescans || len(r.f.posted) != c.comments {
				t.Fatalf("rescans %d, comments %d, want %d and %d", len(r.s.calls)-1, len(r.f.posted), c.rescans, c.comments)
			}
		})
	}
}

// A forged marker comment, by anyone but the factory App, records no verdict and stops no comment.
func TestWatcherAForgedMarkerIsNoRecord(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.f.add(7, forge.Comment{Author: "mallory", Body: Marker(headA) + "\n<!-- maku:skill-scan-verdict clean - -->"})
	r.m.post(headA, "success", "github-actions[bot]")
	r.pass(t)
	if len(r.s.calls) != 1 || r.last(t).state != "failure" || len(r.f.posted) != 1 {
		t.Fatalf("scans %d, statuses %v, comments %d: want a scan, failure and our comment", len(r.s.calls), r.m.set, len(r.f.posted))
	}
}

func TestWatcherAHeadLeftPendingByARestart(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.m.post(headA, "pending", wMerger)
	r.pass(t)
	if len(r.s.calls) != 1 || r.last(t).state != "success" || len(r.f.posted) != 1 {
		t.Fatalf("scans %d, statuses %v, comments %d", len(r.s.calls), r.m.set, len(r.f.posted))
	}
}

func TestWatcherACommentAlreadyPosted(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.m.post(headA, "pending", wMerger)
	r.f.add(7, forge.Comment{Author: wFactory, Body: Marker(headA) + "\n### Skill security scan\n"})
	r.pass(t)
	if len(r.f.posted) != 0 || r.last(t).state != "success" {
		t.Fatalf("comments %q, statuses %v: want no second comment, the status still set", r.f.posted, r.m.set)
	}
}

func TestWatcherARemovedSkill(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headA] = []forge.FilePatch{{Path: ".agents/skills/old/SKILL.md", Status: "removed"}}
	r.pass(t)
	if len(r.s.calls) != 0 {
		t.Fatalf("scanned %v", r.s.calls)
	}
	if got := r.last(t); got.state != "success" || got.description != "no skill content at head" {
		t.Fatalf("status %+v", got)
	}
}

func TestWatcherMoreThanFourDirectories(t *testing.T) {
	r := newWatcherRig(t)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		r.skill(headA, "skill-"+n, map[string]string{"SKILL.md": skillMD})
	}
	r.pass(t)
	if len(r.s.calls) != 1 {
		t.Fatalf("%d scans", len(r.s.calls))
	}
	var dirs []string
	for k := range r.s.calls[0].Files {
		dirs = append(dirs, strings.SplitN(k, "/", 2)[0])
	}
	slices.Sort(dirs)
	if !slices.Equal(dirs, []string{"skill-a", "skill-b", "skill-c", "skill-d"}) {
		t.Fatalf("scanned %v, want the first four", dirs)
	}
	if got := r.last(t); got.state != "failure" || got.description != "scan failed: input_too_large" {
		t.Fatalf("status %+v", got)
	}
	if len(r.f.posted) != 1 || !strings.Contains(r.f.posted[0], "1 skill directory past the first 4 was not scanned") {
		t.Fatalf("comment %q", r.f.posted)
	}
}

// S2, I1: the override binds to the head it names, comes from a maintainer, unedited, after the
// head's scan comment.
func TestWatcherOverride(t *testing.T) {
	for name, c := range map[string]struct {
		author string
		body   string
		edited bool
		before bool // posted before the scan comment
		want   string
	}{
		"a maintainer's override":          {author: wMaintainer, body: "/factory skill-override " + headA + " the curl call is the installer", want: "success"},
		"a maintainer, another casing":     {author: "smana", body: "/factory skill-override " + headA + " reviewed and safe", want: "success"},
		"no reason (L3)":                   {author: wMaintainer, body: "/factory skill-override " + headA, want: "failure"},
		"an edited override (I1)":          {author: wMaintainer, body: "/factory skill-override " + headA + " reviewed", edited: true, want: "failure"},
		"an override before the scan (I1)": {author: wMaintainer, body: "/factory skill-override " + headA + " reviewed", before: true, want: "failure"},
		"a non-maintainer's":               {author: "mallory", body: "/factory skill-override " + headA + " reviewed", want: "failure"},
		"another head, the same prefix":    {author: wMaintainer, body: "/factory skill-override " + headB + " reviewed", want: "failure"},
		"twelve hex of the head":           {author: wMaintainer, body: "/factory skill-override 1a2b3c4d5e6f reviewed", want: "failure"},
		"all but one hex of the head":      {author: wMaintainer, body: "/factory skill-override " + headA[:39] + " reviewed", want: "failure"},
		"the head in upper case":           {author: wMaintainer, body: "/factory skill-override " + strings.ToUpper(headA) + " reviewed", want: "failure"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
			r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
			if c.before {
				r.f.add(7, forge.Comment{Author: c.author, Body: c.body, At: r.clock.Add(-time.Second)})
			}
			r.pass(t)
			if !c.before {
				r.f.add(7, forge.Comment{Author: c.author, Body: c.body, Edited: c.edited})
			}
			r.pass(t)
			got := r.last(t)
			if got.state != c.want {
				t.Fatalf("status %+v, want %s", got, c.want)
			}
			if c.want == "success" {
				if got.description != "overridden by "+c.author {
					t.Fatalf("description %q", got.description)
				}
				if len(r.f.posted) != 2 || r.f.posted[1] != "Override by @"+c.author+" recorded for 1a2b3c4d5e6f." {
					t.Fatalf("comments %q", r.f.posted)
				}
				if !slices.Equal(r.c.outcomes, []string{"high", "overridden"}) {
					t.Fatalf("counted %v", r.c.outcomes)
				}
				r.pass(t) // the success is the record: no second acknowledgement
				if len(r.f.posted) != 2 {
					t.Fatalf("comments %q", r.f.posted)
				}
			} else if len(r.f.posted) != 1 {
				t.Fatalf("comments %q, want the scan's only", r.f.posted)
			}
			if len(r.s.calls) != 1 {
				t.Fatalf("%d scans", len(r.s.calls))
			}
		})
	}
}

// I1: heads A and B share a prefix. An override naming A does not carry to B, whether it was
// posted before B's scan comment or after it: an override names the full head, so no head ground to
// share a prefix takes another's.
func TestWatcherAnOverrideDoesNotCarryToALaterHead(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.skill(headB, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.pass(t)
	r.f.add(7, forge.Comment{Author: wMaintainer, Body: "/factory skill-override " + headA + " reviewed"})
	r.pass(t)
	if r.last(t).state != "success" || r.last(t).sha != headA {
		t.Fatalf("A not overridden: %v", r.m.set)
	}
	r.setHead(headB)
	r.pass(t) // B's scan, its comment after the override
	r.pass(t)
	if got := r.last(t); got.sha != headB || got.state != "failure" {
		t.Fatalf("B: %+v, want failure", got)
	}
	r.f.add(7, forge.Comment{Author: wMaintainer, Body: "/factory skill-override " + headA + " reviewed"}) // after B's scan
	r.pass(t)
	if got := r.last(t); got.sha != headB || got.state != "failure" {
		t.Fatalf("B after A's override again: %+v, want failure", got)
	}
	if len(r.s.calls) != 2 {
		t.Fatalf("%d scans, want A's and B's", len(r.s.calls))
	}
}

// A status is recorded per head, whatever base a pull request names, so every head is judged
// against the default branch: a pull request into a branch that already carries a skill change is
// scanned, and retargeting it to the default branch finds the head's own verdict, never a
// "no skill files changed" earned against the other base.
func TestWatcherJudgesEveryHeadAgainstTheDefaultBranch(t *testing.T) {
	readme := []forge.FilePatch{{Path: "README.md", Status: "modified"}}
	for name, tc := range map[string]struct {
		base   string
		own    []forge.FilePatch // the head's files against the pull request's own base
		branch string
	}{
		"one trivial commit over a pushed skill branch":       {base: "skill-branch", own: readme},
		"a feature branch whose skills differ from default":   {base: "feature/long-lived", own: []forge.FilePatch{}},
		"a base named as a tag might be":                      {base: "v1", own: readme},
		"a default branch that is not main":                   {base: "skill-branch", own: readme, branch: "trunk"},
		"a pull request into the default branch, as before":   {base: "main"},
		"a pull request into a non-default branch named main": {base: "main", own: readme, branch: "trunk"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.f.branch = tc.branch
			def := "refs/heads/main"
			if tc.branch != "" {
				def = "refs/heads/" + tc.branch
			}
			r.f.prs = []forge.PRSummary{{Number: 7, HeadSHA: headA, BaseRef: tc.base}}
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD}) // against the default branch
			if tc.own != nil {
				r.f.pairs = map[string][]forge.FilePatch{tc.base + "..." + headA: tc.own, "refs/heads/" + tc.base + "..." + headA: tc.own}
			}
			r.pass(t)
			if !slices.Equal(r.f.bases, []string{def}) {
				t.Fatalf("compared against %q, want %q only", r.f.bases, def)
			}
			if got := r.states(); !slices.Equal(got, []string{"pending", "success"}) || len(r.s.calls) != 1 {
				t.Fatalf("states %v, scans %d: want the head scanned", got, len(r.s.calls))
			}

			r.f.prs[0].BaseRef = "main" // retargeted, or a second pull request from the same head
			r.w.quiet = newBounded[struct{}](maxCache)
			r.pass(t)
			for _, s := range r.m.set {
				if s.description == noSkill {
					t.Fatalf("statuses %v: the head carries a skill change and was passed unscanned", r.m.set)
				}
			}
			if len(r.s.calls) != 1 || len(r.m.set) != 2 {
				t.Fatalf("scans %d, statuses %v: want the head's one verdict", len(r.s.calls), r.m.set)
			}
		})
	}
}

// A read that failed says nothing about the head, and a failure status is never scanned again: the
// head gets no status and no Job, stays blocked by the missing required status, and is judged on
// a pass after the backoff. No verdict comes from a list that was not read.
func TestWatcherATransientReadIsRetried(t *testing.T) {
	for name, tc := range map[string]struct {
		breakIt, mend func(f *fakeForge)
		compares      int // while broken
	}{
		"the default branch read fails": {
			breakIt: func(f *fakeForge) { f.infoErr = errBoom }, mend: func(f *fakeForge) { f.infoErr = nil },
		},
		"the repository names no default branch": {
			breakIt: func(f *fakeForge) { f.branch = " " }, mend: func(f *fakeForge) { f.branch = "" },
		},
		"the compare fails short of the cap": {
			breakIt: func(f *fakeForge) { f.filesErr = errBoom }, mend: func(f *fakeForge) { f.filesErr = nil }, compares: 1,
		},
	} {
		for kind, skill := range map[string]bool{"a head that changes a skill": true, "a head that changes none": false} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				r := newWatcherRig(t)
				if skill {
					r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
				} else {
					r.f.compare[headA] = []forge.FilePatch{{Path: "README.md", Status: "modified"}}
				}
				tc.breakIt(r.f)
				r.w.pass(t.Context())
				if len(r.m.set) != 0 || len(r.s.calls) != 0 || len(r.f.posted) != 0 {
					t.Fatalf("statuses %v, scans %d, comments %d: want nothing", r.m.set, len(r.s.calls), len(r.f.posted))
				}
				if r.f.filesCalls != tc.compares {
					t.Fatalf("%d compares, want %d", r.f.filesCalls, tc.compares)
				}
				tc.mend(r.f)
				r.clock = r.clock.Add(backoffMin - time.Second)
				r.w.pass(t.Context()) // inside the backoff: not read again
				if len(r.m.set) != 0 || r.f.filesCalls != tc.compares {
					t.Fatalf("read again inside the backoff: statuses %v, compares %d", r.m.set, r.f.filesCalls)
				}
				r.clock = r.clock.Add(2 * time.Minute)
				r.pass(t)
				want, scans := []string{"success"}, 0
				if skill {
					want, scans = []string{"pending", "success"}, 1
				}
				if got := r.states(); !slices.Equal(got, want) || len(r.s.calls) != scans {
					t.Fatalf("after the backoff: states %v, scans %d, want %v and %d", got, len(r.s.calls), want, scans)
				}
			})
		}
	}
}

// A head that touches no skill passes only on a compare read at that head.
func TestWatcherNoSkillSuccessNeedsTheCompare(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headB] = []forge.FilePatch{{Path: "README.md"}} // another head's list only
	r.pass(t)
	if len(r.m.set) != 0 {
		t.Fatalf("statuses %v, want none: headA's files were never listed", r.m.set)
	}
}

// A file list cut at GitHub's cap cannot show the pull request touches no skill: it fails closed.
func TestWatcherAFileListPastTheCapFailsClosed(t *testing.T) {
	r := newWatcherRig(t)
	r.f.filesErr = fmt.Errorf("wrapped: %w", forge.ErrDiffTooLarge)
	r.pass(t)
	if got := r.last(t); got.state != "failure" || got.description != "scan failed: input_too_large" || len(r.s.calls) != 0 {
		t.Fatalf("status %+v, scans %d", got, len(r.s.calls))
	}
}

func TestWatcherAnUnownedRepositoryIsSkipped(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.w.Repos = func() []config.Repository { return []config.Repository{{Name: "Smana/other"}} }
	r.pass(t)
	if len(r.m.set) != 0 || len(r.s.calls) != 0 || len(r.c.outcomes) != 0 {
		t.Fatalf("acted on an unowned repository")
	}
}

// I3: a repository with no merger, or the Absent one, is skipped and reported once.
func TestWatcherNoMerger(t *testing.T) {
	for name, m := range map[string]Merger{"Absent": forge.Absent{}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
			r.w.Clients = func(string) (Forge, Merger, bool) { return r.f, m, true }
			r.pass(t)
			r.pass(t)
			if len(r.s.calls) != 0 || r.f.filesCalls != 0 {
				t.Fatalf("scanned a repository with no merger")
			}
			if !slices.Equal(r.c.outcomes, []string{"unwired"}) {
				t.Fatalf("counted %v, want unwired once", r.c.outcomes)
			}
		})
	}
}

// I3, R14: a merger that cannot post statuses is backed off, and no Job starts while it refuses
// the pending status.
func TestWatcherSetStatusKeepsFailing(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.m.setErr = errBoom
	for range 3 {
		r.pass(t) // passes at 0, 29 and 58 s: within the first backoff, one minute
		r.clock = r.clock.Add(-31 * time.Second)
	}
	if len(r.s.calls) != 0 || len(r.f.posted) != 0 {
		t.Fatalf("%d scans, %d comments with the pending status refused, want none", len(r.s.calls), len(r.f.posted))
	}
	if !slices.Equal(r.c.outcomes, []string{"unwired"}) {
		t.Fatalf("counted %v, want unwired once", r.c.outcomes)
	}
	r.m.setErr = nil
	r.clock = r.clock.Add(2 * time.Minute)
	r.pass(t)
	if len(r.s.calls) != 1 || r.last(t).state != "success" {
		t.Fatalf("%d scans, statuses %v: want a scan after the backoff", len(r.s.calls), r.m.set)
	}
}

// A final status refused backs the head off: one scan over three passes, one comment after the retry.
func TestWatcherFinalStatusRefused(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.m.failFinal = true
	for range 3 {
		r.pass(t)
		r.clock = r.clock.Add(-31 * time.Second)
	}
	if len(r.s.calls) != 1 {
		t.Fatalf("%d scans over three passes, want 1", len(r.s.calls))
	}
	r.clock = r.clock.Add(2 * time.Minute)
	r.pass(t)
	if len(r.s.calls) != 2 || len(r.f.posted) != 1 {
		t.Fatalf("%d scans, %d comments: want a retry, the marker stopping a second comment", len(r.s.calls), len(r.f.posted))
	}
	if !slices.Equal(r.c.outcomes, []string{"unwired"}) {
		t.Fatalf("counted %v, want unwired once", r.c.outcomes)
	}
}

// The verdict binds to the head it read: a head that moved since the listing gets nothing this
// pass, whichever read saw it.
func TestWatcherHeadMovedDuringThePass(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.f.compare[headB] = []forge.FilePatch{{Path: "README.md"}}
	r.f.live = headB // pushed after the listing
	r.pass(t)
	if len(r.m.set) != 0 || len(r.s.calls) != 0 || len(r.f.posted) != 0 {
		t.Fatalf("statuses %v, scans %d, comments %d: want nothing for either head", r.m.set, len(r.s.calls), len(r.f.posted))
	}
}

// A force-push back to a head already judged keeps that head's verdict, read on that head; a
// later head's pass never lands on it.
func TestWatcherForcePushBackKeepsTheHeadsOwnVerdict(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.pass(t)
	r.setHead(headB)
	r.f.compare[headB] = []forge.FilePatch{{Path: "README.md"}}
	r.pass(t)
	r.setHead(headA)
	r.pass(t)
	want := []setCall{{headA, "pending", "scanning"}, {headA, "failure", "high finding: a maintainer overrides with /factory skill-override"},
		{headB, "success", "no skill files changed"}}
	if !slices.Equal(r.m.set, want) || len(r.s.calls) != 1 {
		t.Fatalf("statuses %v, scans %d: want %v and one scan", r.m.set, len(r.s.calls), want)
	}
}

// A change that makes .agents, .agents/skills or a skill's own path a non-directory fails closed.
func TestWatcherASkillPathThatIsNoDirectoryFailsClosed(t *testing.T) {
	for name, f := range map[string]forge.FilePatch{
		"a skill name that is a file":    {Path: ".agents/skills/chart-bump", Status: "added"},
		"a skill directory now a file":   {Path: "docs/x.md", Previous: ".agents/skills/chart-bump", Status: "renamed"},
		".agents/skills a file":          {Path: ".agents/skills", Status: "added"},
		".agents/skills removed as file": {Path: ".agents/skills", Status: "removed"},
		".agents a file":                 {Path: ".agents", Status: "modified"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.f.compare[headA] = []forge.FilePatch{f}
			r.pass(t)
			if got := r.last(t); got.state != "failure" || got.description != "scan failed: input_unreadable" || len(r.s.calls) != 0 {
				t.Fatalf("status %+v, scans %d", got, len(r.s.calls))
			}
		})
	}
}

// A skill directory's path that is a symlink or a file in the head's tree fails closed too.
func TestWatcherASkillEntryThatIsNoTreeFailsClosed(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headA] = []forge.FilePatch{{Path: ".agents/skills/chart-bump/SKILL.md", Status: "removed"}}
	r.f.trees[headA] = []forge.TreeEntry{{Path: ".agents/skills/chart-bump", Mode: "120000", Type: "blob"}}
	r.pass(t)
	if got := r.last(t); got.state != "failure" || got.description != "scan failed: input_unreadable" {
		t.Fatalf("status %+v", got)
	}
}

// A repository with no merger login cannot tell the merger's status from anyone's: nothing posts.
func TestWatcherNoMergerLogin(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.w.Repos = func() []config.Repository {
		return []config.Repository{{Name: wRepo, Maintainers: []string{wMaintainer}}}
	}
	r.pass(t)
	r.pass(t)
	if len(r.m.set) != 0 || len(r.s.calls) != 0 || !slices.Equal(r.c.outcomes, []string{"unwired"}) {
		t.Fatalf("statuses %v, scans %d, counted %v", r.m.set, len(r.s.calls), r.c.outcomes)
	}
}

func TestWatcherBackoffDoubles(t *testing.T) {
	r := newWatcherRig(t)
	r.w.init()
	k := "k"
	var got []time.Duration
	for range 9 {
		r.w.backOff(k)
		e, _ := r.w.backoff.get(k)
		got = append(got, e.delay)
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour, time.Hour}
	if !slices.Equal(got, want) {
		t.Fatalf("delays %v, want %v", got, want)
	}
}

func TestBoundedEvictsTheOldest(t *testing.T) {
	b := newBounded[struct{}](3)
	for _, k := range []string{"a", "b", "c", "b", "d"} {
		b.put(k, struct{}{})
	}
	for k, want := range map[string]bool{"a": false, "b": true, "c": true, "d": true} {
		if _, ok := b.get(k); ok != want {
			t.Errorf("%s present %t, want %t", k, ok, want)
		}
	}
	b.del("c")
	if _, ok := b.get("c"); ok || len(b.order) != 2 {
		t.Fatalf("c not deleted: %v", b.order)
	}
}

// I2: the comment says the hold is advisory when no ruleset requires the check from the merger
// App, and states the requirement when the rules cannot be read.
func TestWatcherRequired(t *testing.T) {
	const advisory, unknown = "this hold is advisory", "could not read"
	for name, c := range map[string]struct {
		rules       []forge.RequiredStatus
		rulesErr    error
		requiredErr bool
		want        string // "" for no notice
	}{
		"no maku/skill-scan":       {rules: []forge.RequiredStatus{{Context: "ci", IntegrationID: 15368}}, want: advisory},
		"pinned to the merger App": {rules: []forge.RequiredStatus{{Context: StatusContext, IntegrationID: wMergerID}}, want: ""},
		"another App":              {rules: []forge.RequiredStatus{{Context: StatusContext, IntegrationID: 1}}, want: advisory},
		"any App":                  {rules: []forge.RequiredStatus{{Context: StatusContext}}, want: advisory},
		"no rules at all (a 404)":  {want: advisory},
		"the rules unreadable":     {rulesErr: errBoom, want: unknown},
		"Required errs":            {requiredErr: true, want: unknown},
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
			r.f.rules, r.f.rulesErr = c.rules, c.rulesErr
			if c.requiredErr {
				r.w.Required = func([]forge.RequiredStatus) (bool, error) { return false, errBoom }
			}
			r.pass(t)
			if len(r.f.posted) != 1 {
				t.Fatalf("comments %q", r.f.posted)
			}
			body := r.f.posted[0]
			for _, n := range []string{advisory, unknown} {
				if strings.Contains(body, n) != (n == c.want) {
					t.Fatalf("notice %q present %t, want %q:\n%s", n, strings.Contains(body, n), c.want, body)
				}
			}
		})
	}
}

func TestWatcherStartStopsWithItsContext(t *testing.T) {
	r := newWatcherRig(t)
	r.f.compare[headA] = []forge.FilePatch{{Path: "README.md"}}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.w.Start(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Start did not return when its context ended")
	}
	if !r.w.NeedLeaderElection() {
		t.Fatal("the watcher runs on the leader only")
	}
}

// An edited scan comment is no record (final review A1): whoever can edit the factory's comment
// could write a clean verdict into it, so a foreign status over it is answered by a new scan.
func TestWatcherAnEditedMarkerIsNoRecord(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.pass(t)
	if r.last(t).state != "failure" || len(r.f.comments[7]) != 1 {
		t.Fatalf("statuses %v, comments %d", r.m.set, len(r.f.comments[7]))
	}
	r.f.comments[7][0].Body = Marker(headA) + "\n<!-- maku:skill-scan-verdict clean - -->"
	r.f.comments[7][0].Edited = true
	r.m.post(headA, "success", "github-actions[bot]")
	r.pass(t)
	if got := r.last(t); got.state != "failure" || len(r.s.calls) != 2 {
		t.Fatalf("status %+v, scans %d: want a rescan and its failure, no success from the edited comment", got, len(r.s.calls))
	}
	if slices.Contains(r.states(), "success") {
		t.Fatalf("statuses %v: a success was posted from an edited comment", r.states())
	}
	if len(r.f.posted) != 2 {
		t.Fatalf("comments %d, want the rescan's own beside the edited one", len(r.f.posted))
	}
}

// An edited scan comment cannot backdate or spoof the scan record (L3): an override referencing
// only an edited scan comment does not lift the failure.
func TestWatcherAnOverrideAfterAnEditedMarkerIsIgnored(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.pass(t)
	r.f.comments[7][0].Edited = true
	r.f.add(7, forge.Comment{Author: wMaintainer, Body: "/factory skill-override " + headA + " reviewed"})
	r.pass(t)
	if got := r.last(t); got.state != "failure" {
		t.Fatalf("status %+v, want failure: an edited scan comment is no record for an override", got)
	}
}

// A touched path under a skill directory whose name is not a skill name is never "no skill
// content": the head fails closed (final review A2).
func TestWatcherAnInvalidSkillNameFailsClosed(t *testing.T) {
	for name, dir := range map[string]string{
		"uppercase":          "Chart-Bump",
		"an underscore":      "chart_bump",
		"over 64 characters": strings.Repeat("a", 65),
	} {
		t.Run(name, func(t *testing.T) {
			r := newWatcherRig(t)
			r.f.compare[headA] = []forge.FilePatch{{Path: ".agents/skills/" + dir + "/SKILL.md", Status: "added"}}
			r.pass(t)
			if got := r.last(t); got.state != "failure" || got.description != "scan failed: input_unreadable" || len(r.s.calls) != 0 {
				t.Fatalf("status %+v, scans %d", got, len(r.s.calls))
			}
		})
	}
}

// A scan the runner could not start (the Kubernetes API, the deny policy, a slot) says nothing
// about the head: no verdict and no comment, counted, and tried again after the backoff (final
// review A4). The pending status keeps a required check unmet meanwhile.
func TestWatcherAScanThatDidNotRunIsRetried(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.fail = &Failure{Code: FailNotRun}
	r.w.pass(t.Context())
	if got := r.states(); !slices.Equal(got, []string{"pending"}) || len(r.f.posted) != 0 {
		t.Fatalf("statuses %v, comments %d: want pending only and no comment", got, len(r.f.posted))
	}
	if !slices.Equal(r.c.outcomes, []string{"not_run"}) || r.c.durations != 0 {
		t.Fatalf("counted %v, durations %d", r.c.outcomes, r.c.durations)
	}
	r.w.pass(t.Context()) // inside the backoff
	if len(r.s.calls) != 1 {
		t.Fatalf("%d scans inside the backoff, want 1", len(r.s.calls))
	}
	r.s.fail = nil
	r.clock = r.clock.Add(2 * time.Minute)
	r.pass(t)
	if got := r.last(t); len(r.s.calls) != 2 || got.state != "success" || got.description != "no finding" || len(r.f.posted) != 1 {
		t.Fatalf("after the backoff: scans %d, status %+v, comments %d", len(r.s.calls), got, len(r.f.posted))
	}
}

// The merger's success is final for a head: it is read once, then the head is quiet (final
// review A6).
func TestWatcherAMergersSuccessIsReadOnce(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.pass(t)
	r.pass(t)
	reads := r.m.reads
	r.pass(t)
	r.pass(t)
	if r.m.reads != reads || len(r.s.calls) != 1 {
		t.Fatalf("status read %d more times, scans %d: want the head quiet", r.m.reads-reads, len(r.s.calls))
	}
}

// A foreign status over an override gets the override's success back, with no second
// acknowledgement and no return to failure (final review A8).
func TestWatcherAForeignStatusAfterAnOverrideKeepsTheOverride(t *testing.T) {
	r := newWatcherRig(t)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": skillMD})
	r.s.rep = Report{Version: "2.13.9", Complete: true, Max: "HIGH"}
	r.pass(t)
	r.f.add(7, forge.Comment{Author: wMaintainer, Body: "/factory skill-override " + headA + " read it"})
	r.pass(t)
	if r.last(t).state != "success" || len(r.f.posted) != 2 {
		t.Fatalf("not overridden: %v, comments %d", r.m.set, len(r.f.posted))
	}
	before := len(r.m.set)
	r.m.post(headA, "failure", "github-actions[bot]")
	r.pass(t)
	r.pass(t)
	for _, s := range r.m.set[before:] {
		if s.state != "success" || s.description != "overridden by "+wMaintainer {
			t.Fatalf("status %+v after the override, want its success", s)
		}
	}
	if len(r.m.set) != before+1 || len(r.f.posted) != 2 || len(r.s.calls) != 1 {
		t.Fatalf("statuses %v, comments %d, scans %d: want one repost, no new comment, no scan", r.m.set[before:], len(r.f.posted), len(r.s.calls))
	}
	if !slices.Equal(r.c.outcomes, []string{"high", "overridden"}) {
		t.Fatalf("counted %v", r.c.outcomes)
	}
}

// A list that fills the forge's bound may leave pull requests unread: it is said.
func TestWatcherLogsAnOpenPullRequestListAtItsBound(t *testing.T) {
	r := newWatcherRig(t)
	var buf strings.Builder
	r.w.Log = slog.New(slog.NewTextHandler(&buf, nil))
	r.f.compare[headA] = []forge.FilePatch{{Path: "README.md", Status: "modified"}}
	r.pass(t)
	if strings.Contains(buf.String(), "open_pull_requests_truncated") {
		t.Fatalf("logged for one pull request:\n%s", buf.String())
	}
	pr := r.f.prs[0]
	for len(r.f.prs) < forge.MaxOpenPullRequests {
		r.f.prs = append(r.f.prs, pr)
	}
	r.pass(t)
	if !strings.Contains(buf.String(), "open_pull_requests_truncated") {
		t.Fatalf("the bound is not logged:\n%s", buf.String())
	}
}

// headlamp#138: a skill citing a repository-root script (scripts/checksum.sh) is not told the
// script is missing; one the head has nowhere is, once.
func TestWatcherLintFindsRepositoryScripts(t *testing.T) {
	r := newWatcherRig(t)
	md := strings.Replace(skillMD, "Body.", "Run `scripts/checksum.sh`, then `scripts/gone.sh` and `./scripts/gone.sh`.", 1)
	r.skill(headA, "chart-bump", map[string]string{"SKILL.md": md})
	r.f.trees[headA] = append(r.f.trees[headA], forge.TreeEntry{Path: "scripts/checksum.sh", Mode: "100755", Type: "blob", Size: 10})
	r.pass(t)
	if len(r.f.posted) != 1 {
		t.Fatalf("%d comments, want 1", len(r.f.posted))
	}
	c := r.f.posted[0]
	if strings.Contains(c, "checksum.sh") {
		t.Errorf("a repository script is flagged:\n%s", c)
	}
	if n := strings.Count(c, "scripts/gone.sh"); n != 1 {
		t.Errorf("the missing script is named %d times, want once:\n%s", n, c)
	}
}
