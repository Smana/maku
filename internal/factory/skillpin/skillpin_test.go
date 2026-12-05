// SPDX-License-Identifier: Apache-2.0

package skillpin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// fakeSource is a repository whose .agents/skills holds dirs, each a map of path to content; a
// path ending in "@link" is a symlink.
type fakeSource struct {
	head                  string
	dirs                  map[string]map[string]string
	trees                 int // recursive tree reads: the cache's effect
	blobs                 int
	heads                 int // default-branch head reads: the memo's effect
	fail                  error
	truncate, truncateTop bool // the recursive per-skill reads, the skills directory listing
}

func (f *fakeSource) DefaultBranchHead(context.Context) (string, error) {
	f.heads++
	return f.head, f.fail
}

func (f *fakeSource) SubtreeSHA(_ context.Context, commit, dir string) (string, bool, error) {
	if commit != f.head || f.dirs == nil {
		return "", false, nil
	}
	if dir == skills.Dir {
		return "skills-tree", true, nil
	}
	if files, ok := f.dirs[strings.TrimPrefix(dir, skills.Dir+"/")]; ok {
		return treeSHA(files), true, nil
	}
	return "", false, nil
}

func (f *fakeSource) Tree(_ context.Context, sha string, _ bool) ([]forge.TreeEntry, bool, error) {
	if sha == "skills-tree" {
		var out []forge.TreeEntry
		for name := range f.dirs {
			out = append(out, forge.TreeEntry{Path: name, Mode: "040000", Type: "tree", SHA: treeSHA(f.dirs[name])})
		}
		out = append(out, forge.TreeEntry{Path: "README.md", Mode: "100644", Type: "blob", SHA: "readme"})
		return out, f.truncateTop, nil
	}
	f.trees++
	for name, files := range f.dirs {
		if treeSHA(files) != sha {
			continue
		}
		var out []forge.TreeEntry
		for p, c := range files {
			mode := "100644"
			if strings.HasSuffix(p, ".sh") {
				mode = "100755"
			}
			if target, ok := strings.CutSuffix(p, "@link"); ok {
				p, mode = target, "120000"
			}
			out = append(out, forge.TreeEntry{Path: p, Mode: mode, Type: "blob", SHA: name + "/" + p, Size: int64(len(c))})
		}
		return out, f.truncate, nil
	}
	return nil, false, errors.New("no such tree")
}

func (f *fakeSource) Blob(_ context.Context, sha string) ([]byte, error) {
	f.blobs++
	name, p, _ := strings.Cut(sha, "/")
	return []byte(f.dirs[name][p]), nil
}

// treeSHA changes whenever a directory's content does, as git's does.
func treeSHA(files map[string]string) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k+"="+files[k])
	}
	slices.Sort(keys)
	return skills.SHA256Hex([]byte(strings.Join(keys, ";")))
}

func md(name, roles string) string {
	meta := ""
	if roles != "" {
		meta = "metadata:\n  maku-roles: \"" + roles + "\"\n"
	}
	return "---\nname: " + name + "\ndescription: Use for " + name + ".\n" + meta + "---\nSteps.\n"
}

func reader(src *fakeSource) *Reader {
	return &Reader{Sources: func(string) (Source, bool) { return src, true }}
}

func TestPinOffersMarkedSkillsForTheRole(t *testing.T) {
	head := strings.Repeat("a", 40)
	src := &fakeSource{head: head, dirs: map[string]map[string]string{
		"db-migration": {"SKILL.md": md("db-migration", "implementer tester"), "scripts/check.sh": "#!/bin/sh\necho ok\n"},
		"review-sql":   {"SKILL.md": md("review-sql", "reviewer")},
		"release":      {"SKILL.md": md("release", "")},                              // a developer's skill: never shown
		"broken":       {"SKILL.md": "---\nname: broken\nmaku-roles: implementer\n"}, // marked, unparsable: refused to every role
		"big":          {"SKILL.md": md("big", "implementer"), "data.md": strings.Repeat("x", skills.MaxFileBytes+1)},
		"binary":       {"SKILL.md": md("binary", "implementer"), "x.pyc": "\x00"},
		"linked":       {"SKILL.md": md("linked", "implementer"), "run.sh@link": "/etc/passwd"},
		"misnamed":     {"SKILL.md": md("other-name", "implementer")},
		"no-skill-md":  {"notes.md": "x"},
	}}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil {
		t.Fatal(err)
	}
	if p.Commit != head || p.Outcome != skills.OutcomePinned {
		t.Fatalf("pin %+v", p)
	}
	got := map[string]string{}
	for _, e := range p.Entries {
		got[e.Name] = e.Refusal
	}
	want := map[string]string{"db-migration": "", "broken": skills.RefusedFrontmatter, "big": skills.RefusedFile,
		"binary": skills.RefusedType, "linked": skills.RefusedNotAFile, "misnamed": skills.RefusedFrontmatter}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	off := p.Offered()
	if len(off) != 1 || off[0].Text != md("db-migration", "implementer tester") || off[0].SHA256 != skills.SHA256Hex([]byte(off[0].Text)) ||
		len(off[0].Files) != 1 || off[0].Files[0].Path != "scripts/check.sh" || !off[0].Files[0].Executable {
		t.Fatalf("offered %+v", off)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("the pin the broker receives must validate: %v", err)
	}
}

func TestPinOutcomes(t *testing.T) {
	head := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name, role string
		src        *fakeSource
		want       string
		err        bool
	}{
		{"no skills directory", "implementer", &fakeSource{head: head}, skills.OutcomeEmpty, false},
		{"nothing for this role", "tester", &fakeSource{head: head, dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "reviewer")}}}, skills.OutcomeEmpty, false},
		{"a role that never gets skills", "triager", &fakeSource{head: head, dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "implementer")}}}, skills.OutcomeEmpty, false},
		{"GitHub fails", "implementer", &fakeSource{fail: errors.New("502")}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := reader(tc.src).Pin(t.Context(), "o/r", tc.role)
			if (err != nil) != tc.err || (!tc.err && p.Outcome != tc.want) {
				t.Fatalf("Pin = %+v, %v", p, err)
			}
		})
	}
	if _, err := (&Reader{Sources: func(string) (Source, bool) { return nil, false }}).Pin(t.Context(), "o/r", "implementer"); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no source: %v", err)
	}
}

func TestPinCapsTwentyByName(t *testing.T) {
	dirs := map[string]map[string]string{}
	for i := range 22 {
		n := fmt.Sprintf("s%02d", i)
		dirs[n] = map[string]string{"SKILL.md": md(n, "implementer")}
	}
	p, err := reader(&fakeSource{head: strings.Repeat("c", 40), dirs: dirs}).Pin(t.Context(), "o/r", "implementer")
	if err != nil {
		t.Fatal(err)
	}
	off := p.Offered()
	if len(off) != skills.MaxOffered || off[0].Name != "s00" || off[19].Name != "s19" {
		t.Fatalf("offered %d, first %s", len(off), off[0].Name)
	}
	if last := p.Entries[len(p.Entries)-1]; last.Name != "s21" || last.Refusal != skills.RefusedOverLimit {
		t.Fatalf("last %+v", last)
	}
}

func TestPinReadsAnUnchangedSkillOnce(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("d", 40), dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "implementer"), "x.md": "x"}}}
	r := reader(src)
	for range 3 {
		if _, err := r.Pin(t.Context(), "o/r", "implementer"); err != nil {
			t.Fatal(err)
		}
	}
	if src.trees != 1 || src.blobs != 2 {
		t.Fatalf("trees %d blobs %d: an unchanged skill is validated once", src.trees, src.blobs)
	}
	src.dirs["a"]["x.md"] = "changed"
	if _, err := r.Pin(t.Context(), "o/r", "implementer"); err != nil || src.trees != 2 {
		t.Fatalf("a changed skill is read again: trees %d, %v", src.trees, err)
	}
}

func TestPinKeysTheCacheByDirectoryName(t *testing.T) {
	same := map[string]string{"SKILL.md": md("foo", "implementer")}
	src := &fakeSource{head: strings.Repeat("e", 40), dirs: map[string]map[string]string{"foo": same, "bar": same}}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range p.Entries {
		got[e.Name] = e.Refusal
	}
	if fmt.Sprint(got) != fmt.Sprint(map[string]string{"foo": "", "bar": skills.RefusedFrontmatter}) {
		t.Fatalf("entries %v", got)
	}
}

func TestPinOversizedSkillMD(t *testing.T) {
	pad := strings.Repeat("x", skills.MaxSkillMD)
	src := &fakeSource{head: strings.Repeat("f", 40), dirs: map[string]map[string]string{
		"marked":   {"SKILL.md": md("marked", "implementer") + pad},
		"unmarked": {"SKILL.md": md("unmarked", "") + pad},
	}}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil || len(p.Entries) != 1 || p.Entries[0].Name != "marked" || p.Entries[0].Refusal != skills.RefusedSkillMD {
		t.Fatalf("%+v, %v", p, err)
	}
}

func TestPinSkipsUnreadableSkillMDWithoutReadingIt(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("9", 40), dirs: map[string]map[string]string{
		"huge":   {"SKILL.md": md("huge", "implementer") + strings.Repeat("x", skills.MaxSkillBytes)},
		"linked": {"SKILL.md@link": "/etc/passwd"},
	}}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil || len(p.Entries) != 0 || src.blobs != 0 {
		t.Fatalf("%+v, %v, blobs %d", p, err, src.blobs)
	}
}

func TestPinFailsClosedOnTruncatedTrees(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("1", 40), dirs: map[string]map[string]string{"a": {"SKILL.md": md("a", "implementer")}}, truncate: true}
	p, err := reader(src).Pin(t.Context(), "o/r", "implementer")
	if err != nil || len(p.Entries) != 1 || p.Entries[0].Refusal != skills.RefusedFiles {
		t.Fatalf("per-skill: %+v, %v", p, err)
	}
	src.truncateTop = true
	if _, err := reader(src).Pin(t.Context(), "o/r", "implementer"); !errors.Is(err, ErrTruncated) {
		t.Fatalf("top: %v", err)
	}
}
func TestMarkedSkillsListsEveryMarkedSkill(t *testing.T) {
	cc := md("chart-check", "implementer tester")
	src := &fakeSource{head: strings.Repeat("c", 40), dirs: map[string]map[string]string{
		"chart-check": {"SKILL.md": cc, "scripts/run.sh": "#!/bin/sh\ntask chart:check\n"},
		"big":         {"SKILL.md": md("big", "implementer") + strings.Repeat("x", 40<<10)},
		"dev-only":    {"SKILL.md": md("dev-only", "")},
	}}
	commit, got, err := reader(src).MarkedSkills(t.Context(), "o/r")
	if err != nil || commit != src.head || len(got) != 2 {
		t.Fatalf("MarkedSkills = (%s, %+v, %v), want the two marked skills", commit, got, err)
	}
	big, chart := got[0], got[1] // name order
	if big.Name != "big" || big.Refusal != skills.RefusedSkillMD || big.Text != "" || len(big.Files) != 0 {
		t.Fatalf("big = %+v", big)
	}
	if chart.Name != "chart-check" || chart.Refusal != "" || !slices.Equal(chart.Roles, []string{"implementer", "tester"}) ||
		len(chart.Files) != 1 || chart.Files[0].Path != "scripts/run.sh" || chart.SkillMDSize != int64(len(cc)) || chart.Text != cc {
		t.Fatalf("chart-check = %+v", chart)
	}
}

func TestMarkedSkillsFlagsTheCapPerRole(t *testing.T) {
	dirs := map[string]map[string]string{}
	for i := range 22 {
		n := fmt.Sprintf("s%02d", i)
		dirs[n] = map[string]string{"SKILL.md": md(n, "implementer")}
	}
	_, got, err := reader(&fakeSource{head: strings.Repeat("c", 40), dirs: dirs}).MarkedSkills(t.Context(), "o/r")
	if err != nil || len(got) != 22 {
		t.Fatalf("MarkedSkills = (%d, %v)", len(got), err)
	}
	if len(got[19].OverLimit) != 0 || !slices.Equal(got[20].OverLimit, []string{"implementer"}) || got[20].Refusal != "" {
		t.Fatalf("s19 %+v, s20 %+v: past 20 a valid skill is over the limit, not refused", got[19].Listed, got[20].Listed)
	}
}

func TestMarkedSkillsMemoisesTheHeadReadsForThirtySeconds(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("a", 40), dirs: map[string]map[string]string{"release": {"SKILL.md": md("release", "reviewer")}}}
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	r := reader(src)
	r.Now = func() time.Time { return now }

	if _, _, err := r.MarkedSkills(t.Context(), "o/r"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(29 * time.Second)
	if _, m, err := r.MarkedSkills(t.Context(), "o/r"); err != nil || len(m) != 1 {
		t.Fatalf("second read = (%v, %v)", m, err)
	}
	if src.heads != 1 {
		t.Fatalf("head reads within 30 s = %d, want 1", src.heads)
	}

	// Pin reads "now": never the memo.
	if _, err := r.Pin(t.Context(), "o/r", "reviewer"); err != nil {
		t.Fatal(err)
	}
	if src.heads != 2 {
		t.Fatalf("head reads after Pin = %d, want 2", src.heads)
	}

	now = now.Add(2 * time.Second)
	if _, _, err := r.MarkedSkills(t.Context(), "o/r"); err != nil {
		t.Fatal(err)
	}
	if src.heads != 3 {
		t.Fatalf("head reads after 30 s = %d, want 3", src.heads)
	}
}

func TestMarkedSkillsDoesNotMemoiseAFailure(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("a", 40), fail: errors.New("boom")}
	r := reader(src)
	r.Now = time.Now
	for range 2 {
		if _, _, err := r.MarkedSkills(t.Context(), "o/r"); err == nil {
			t.Fatal("want the failure")
		}
	}
	if src.heads != 2 {
		t.Fatalf("head reads = %d, want 2", src.heads)
	}
}

func TestCheckAtValidatesOneSkillAtACommit(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("c", 40), dirs: map[string]map[string]string{
		"good":     {"SKILL.md": md("good", "implementer")},
		"misnamed": {"SKILL.md": md("other", "implementer")},
		"unmarked": {"SKILL.md": md("unmarked", "")},
		"binary":   {"SKILL.md": md("binary", "implementer"), "tool.zip": "PK"},
	}}
	for name, tc := range map[string]struct {
		commit, skill, refusal string
		err                    error
	}{
		"a valid skill":                 {commit: src.head, skill: "good"},
		"a name its frontmatter denies": {commit: src.head, skill: "misnamed", refusal: skills.RefusedFrontmatter},
		"a refused file":                {commit: src.head, skill: "binary", refusal: skills.RefusedType},
		"a skill not marked for runs":   {commit: src.head, skill: "unmarked", err: ErrNotMarked},
		"no such directory":             {commit: src.head, skill: "absent", err: ErrNotMarked},
		"a name no skill can have":      {commit: src.head, skill: "../good", err: ErrNotMarked},
	} {
		t.Run(name, func(t *testing.T) {
			refusal, err := CheckAt(t.Context(), src, tc.commit, tc.skill)
			if refusal != tc.refusal || !errors.Is(err, tc.err) {
				t.Fatalf("got %q, %v; want %q, %v", refusal, err, tc.refusal, tc.err)
			}
		})
	}
}

func TestCheckAtReportsAFailedRead(t *testing.T) {
	src := &fakeSource{head: strings.Repeat("c", 40), dirs: map[string]map[string]string{"good": {"SKILL.md": md("good", "implementer")}}}
	if _, err := CheckAt(t.Context(), &failingTree{src}, src.head, "good"); err == nil || errors.Is(err, ErrNotMarked) {
		t.Fatalf("err %v, want a read failure", err)
	}
}

// failingTree fails every per-skill tree read.
type failingTree struct{ *fakeSource }

func (f *failingTree) Tree(context.Context, string, bool) ([]forge.TreeEntry, bool, error) {
	return nil, false, errors.New("tree read failed")
}
