// SPDX-License-Identifier: Apache-2.0

package skillsource

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

func sha(c byte) string { return strings.Repeat(string(c), 40) }

func skillMD(name, desc string) []byte {
	return []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\nbody\n")
}

type fakeReader struct {
	shas    map[string]string // repo -> resolved sha
	dirs    map[string][]string
	files   map[string][]byte // repo@sha:path
	treeErr bool
	resolve int
	reads   int
	opened  []string // repos any method touched
}

func (f *fakeReader) ResolveRef(_ context.Context, repo, _ string) (string, error) {
	f.opened = append(f.opened, repo)
	f.resolve++
	s, ok := f.shas[repo]
	if !ok {
		return "", errors.New("no ref")
	}
	return s, nil
}

func (f *fakeReader) Tree(_ context.Context, repo, _, dir string) ([]string, error) {
	f.opened = append(f.opened, repo)
	if f.treeErr {
		return nil, errors.New("boom")
	}
	return slices.Clone(f.dirs[repo+":"+dir]), nil
}

func (f *fakeReader) File(_ context.Context, repo, sha, path string) ([]byte, bool, error) {
	f.opened = append(f.opened, repo)
	f.reads++
	b, ok := f.files[repo+"@"+sha+":"+path]
	return b, ok, nil
}

// failOnce makes the first SKILL.md read fail, as a transient GitHub error does.
type flaky struct {
	*fakeReader
	failed bool
}

func (f *flaky) File(ctx context.Context, repo, sha, path string) ([]byte, bool, error) {
	if !f.failed {
		f.failed = true
		return nil, false, errors.New("transient")
	}
	return f.fakeReader.File(ctx, repo, sha, path)
}

func TestAFailedReadIsNeverCached(t *testing.T) {
	f := newFake()
	manySkills(f, "acme/a", 1, 'a')
	r := &Resolver{Reader: &flaky{fakeReader: f}, Public: fakePublic{public: map[string]bool{"acme/a": true}}}
	if got := r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")}); len(got[0].Entries) != 0 {
		t.Fatalf("first: %+v", got)
	}
	if got := r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")}); len(got[0].Entries) != 1 {
		t.Fatalf("second: %+v", got)
	}
}

func TestTreeIsCappedBeforeItIsSorted(t *testing.T) {
	f := newFake()
	manySkills(f, "acme/a", 1, 'a')
	for i := range 1000 {
		f.dirs["acme/a:skills"] = append(f.dirs["acme/a:skills"], fmt.Sprintf("x%04d", i))
	}
	(&Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}).
		Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	if f.reads > maxScanned {
		t.Fatalf("%d reads", f.reads)
	}
}

type fakePublic struct {
	public map[string]bool
	err    error
}

func (p fakePublic) Public(_ context.Context, repo string) (bool, error) {
	return p.public[repo], p.err
}

// a repo with n skills s00.. under skills/
func manySkills(f *fakeReader, repo string, n int, c byte) {
	f.shas[repo] = sha(c)
	for i := range n {
		name := fmt.Sprintf("s%02d", i)
		f.dirs[repo+":skills"] = append(f.dirs[repo+":skills"], name)
		f.files[repo+"@"+sha(c)+":skills/"+name+"/SKILL.md"] = skillMD(name, "does "+name)
	}
}

func newFake() *fakeReader {
	return &fakeReader{shas: map[string]string{}, dirs: map[string][]string{}, files: map[string][]byte{}}
}

func src(repo string) config.TrustedSource { return config.TrustedSource{Repo: repo, Path: "skills"} }

func TestResolveAPublicSource(t *testing.T) {
	f := newFake()
	f.shas["acme/a"] = sha('a')
	f.dirs["acme/a:skills"] = []string{"zeta", "alpha", "Bad_Name", "broken", "bidi", "mismatch", "nofile"}
	pre := "acme/a@" + sha('a') + ":skills/"
	f.files[pre+"zeta/SKILL.md"] = skillMD("zeta", "last one")
	f.files[pre+"alpha/SKILL.md"] = []byte("---\nname: alpha\ndescription: first one\nmetadata:\n  maku-roles: wizard\n---\n")
	f.files[pre+"broken/SKILL.md"] = []byte("no frontmatter")
	f.files[pre+"bidi/SKILL.md"] = skillMD("bidi", "hello \u202e evil")
	f.files[pre+"mismatch/SKILL.md"] = skillMD("other", "wrong dir")
	f.files[pre+"Bad_Name/SKILL.md"] = skillMD("Bad_Name", "x")
	r := &Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}
	got := r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	want := []Entry{
		{Repo: "acme/a", SHA: sha('a'), Path: "skills/alpha", Name: "alpha", Description: "first one"},
		{Repo: "acme/a", SHA: sha('a'), Path: "skills/zeta", Name: "zeta", Description: "last one"},
	}
	if len(got) != 1 || got[0].Unavailable || got[0].SHA != sha('a') || !slices.Equal(got[0].Entries, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveUnavailable(t *testing.T) {
	for name, tc := range map[string]struct {
		pub     fakePublic
		mutate  func(*fakeReader)
		why     string
		touched bool
	}{
		"private":              {pub: fakePublic{public: map[string]bool{"acme/a": false}}, why: WhyNotPublic},
		"visibility unread":    {pub: fakePublic{public: map[string]bool{"acme/a": true}, err: errors.New("x")}, why: WhyVisibility},
		"ref does not resolve": {pub: fakePublic{public: map[string]bool{"acme/a": true}}, mutate: func(f *fakeReader) { delete(f.shas, "acme/a") }, why: WhyRef, touched: true},
		"tree unreadable":      {pub: fakePublic{public: map[string]bool{"acme/a": true}}, mutate: func(f *fakeReader) { f.treeErr = true }, why: WhyTree, touched: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			manySkills(f, "acme/a", 2, 'a')
			if tc.mutate != nil {
				tc.mutate(f)
			}
			got := (&Resolver{Reader: f, Public: tc.pub}).Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
			if len(got) != 1 || !got[0].Unavailable || got[0].Why != tc.why || len(got[0].Entries) != 0 {
				t.Fatalf("got %+v", got)
			}
			if !tc.touched && len(f.opened) != 0 {
				t.Fatalf("a non-public source was read: %v", f.opened)
			}
			if f.reads != 0 {
				t.Fatalf("%d SKILL.md reads", f.reads)
			}
		})
	}
}

func TestResolveFailsClosedWithoutAVisibilityCheck(t *testing.T) {
	f := newFake()
	manySkills(f, "acme/a", 1, 'a')
	got := (&Resolver{Reader: f}).Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	if !got[0].Unavailable || got[0].Why != WhyNotPublic || len(f.opened) != 0 {
		t.Fatalf("got %+v, opened %v", got, f.opened)
	}
}

func TestResolveCachesPerCommitAndIsBounded(t *testing.T) {
	f := newFake()
	manySkills(f, "acme/a", 3, 'a')
	r := &Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}
	first := r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	reads := f.reads
	second := r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	if reads != 3 || f.reads != reads || len(second[0].Entries) != 3 || f.resolve != 2 {
		t.Fatalf("reads %d then %d, resolves %d", reads, f.reads, f.resolve)
	}
	second[0].Entries[0].Name = "mutated"
	if first[0].Entries[0].Name == "mutated" || r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})[0].Entries[0].Name == "mutated" {
		t.Fatal("a caller reached the cache")
	}
	// A moved ref is a new commit: read again.
	manySkills(f, "acme/a", 3, 'b')
	f.reads = 0
	r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	if f.reads != 3 {
		t.Fatalf("reads after the commit moved = %d", f.reads)
	}
	// 20 more commits: the cache holds 16.
	for i := range 20 {
		f.shas["acme/a"] = fmt.Sprintf("%040x", i+1)
		for n := range 3 {
			f.files["acme/a@"+f.shas["acme/a"]+fmt.Sprintf(":skills/s%02d/SKILL.md", n)] = skillMD(fmt.Sprintf("s%02d", n), "d")
		}
		r.Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
	}
	if len(r.cache) != cacheCommits || len(r.order) != cacheCommits {
		t.Fatalf("cache holds %d, order %d", len(r.cache), len(r.order))
	}
}

func TestResolveBounds(t *testing.T) {
	t.Run("70 skills in a source", func(t *testing.T) {
		f := newFake()
		manySkills(f, "acme/a", 70, 'a')
		got := (&Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}).
			Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
		if len(got[0].Entries) != MaxPerSource || f.reads != MaxPerSource {
			t.Fatalf("%d entries, %d reads", len(got[0].Entries), f.reads)
		}
	})
	t.Run("four sources of 64", func(t *testing.T) {
		f := newFake()
		pub := fakePublic{public: map[string]bool{}}
		var cfg []config.TrustedSource
		for i := range 4 {
			repo := fmt.Sprintf("acme/r%d", i)
			manySkills(f, repo, 64, byte('a'+i))
			pub.public[repo] = true
			cfg = append(cfg, src(repo))
		}
		got := (&Resolver{Reader: f, Public: pub}).Resolve(t.Context(), cfg)
		total := 0
		for _, s := range got {
			total += len(s.Entries)
		}
		if total != MaxEntries || len(got[3].Entries) != MaxEntries-3*MaxPerSource {
			t.Fatalf("total %d, last source %d", total, len(got[3].Entries))
		}
	})
	t.Run("more than eight sources", func(t *testing.T) {
		f := newFake()
		var cfg []config.TrustedSource
		for i := range 10 {
			cfg = append(cfg, src(fmt.Sprintf("acme/r%d", i)))
		}
		if got := (&Resolver{Reader: f, Public: fakePublic{}}).Resolve(t.Context(), cfg); len(got) != MaxSources {
			t.Fatalf("%d sources", len(got))
		}
	})
	t.Run("the ref is resolved once per source", func(t *testing.T) {
		f := newFake()
		manySkills(f, "acme/a", 5, 'a')
		(&Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}).
			Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
		if f.resolve != 1 {
			t.Fatalf("%d resolves", f.resolve)
		}
	})
	t.Run("an oversized SKILL.md is left out", func(t *testing.T) {
		f := newFake()
		manySkills(f, "acme/a", 1, 'a')
		f.files["acme/a@"+sha('a')+":skills/s00/SKILL.md"] = append(skillMD("s00", "d"), make([]byte, 40<<10)...)
		got := (&Resolver{Reader: f, Public: fakePublic{public: map[string]bool{"acme/a": true}}}).
			Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
		if len(got[0].Entries) != 0 {
			t.Fatalf("%+v", got)
		}
	})
}

// errReader answers every read with err.
type errReader struct{ err error }

func (e errReader) ResolveRef(context.Context, string, string) (string, error) { return "", e.err }
func (e errReader) Tree(context.Context, string, string, string) ([]string, error) {
	return nil, e.err
}

func (e errReader) File(context.Context, string, string, string) ([]byte, bool, error) {
	return nil, false, e.err
}

// A failed read is transient unless the reader marks it ErrPermanent: then a retry gets the same
// answer, and the caller does not try again.
func TestAFailureIsTransientUnlessPermanent(t *testing.T) {
	transient := errors.New("502")
	permanent := fmt.Errorf("%w: 404", ErrPermanent)
	public := fakePublic{public: map[string]bool{"acme/a": true}}
	for name, tc := range map[string]struct {
		rd   Reader
		pub  Publicity
		want bool
		why  string
	}{
		"visibility unread":           {rd: errReader{transient}, pub: fakePublic{err: transient}, want: true, why: WhyVisibility},
		"visibility refused for good": {rd: errReader{transient}, pub: fakePublic{err: permanent}, why: WhyVisibility},
		"private":                     {rd: errReader{transient}, pub: fakePublic{public: map[string]bool{}}, why: WhyNotPublic},
		"ref unread":                  {rd: errReader{transient}, pub: public, want: true, why: WhyRef},
		"ref not found":               {rd: errReader{permanent}, pub: public, why: WhyRef},
		"tree unread":                 {rd: &fakeReader{shas: map[string]string{"acme/a": sha('a')}, treeErr: true}, pub: public, want: true, why: WhyTree},
		"a skill read failed":         {rd: &flaky{fakeReader: oneSkill()}, pub: public, want: true},
		"a good source":               {rd: oneSkill(), pub: public},
	} {
		t.Run(name, func(t *testing.T) {
			got := (&Resolver{Reader: tc.rd, Public: tc.pub}).Resolve(t.Context(), []config.TrustedSource{src("acme/a")})
			if got[0].Transient != tc.want || got[0].Why != tc.why {
				t.Fatalf("got %+v, want transient %v why %q", got[0], tc.want, tc.why)
			}
		})
	}
}

func oneSkill() *fakeReader {
	f := newFake()
	manySkills(f, "acme/a", 1, 'a')
	return f
}
