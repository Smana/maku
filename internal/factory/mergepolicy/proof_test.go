// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

const (
	shadowDocs  = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow, maxModifiedLines: 10}\n  - {name: revert, mode: shadow}\n"
	loosestDocs = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 100}\n  - {name: revert, mode: shadow}\n"
	almostDocs  = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 99}\n  - {name: revert, mode: shadow}\n"
	noDocs      = "factory: aws-0\nmergePolicies:\n  - {name: revert, mode: shadow}\n"
	// brokenDocs names its factory, so the fence keeps it as the last valid file, and binds no valid policy.
	brokenDocs = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadwo}\n"
)

// A repository's own file takes a policy live only over the version last served live, or through a
// promotion: whatever the order of the edits, on the first read and across a restart too.
func TestOnlyAProvenVersionIsServedLive(t *testing.T) {
	served := func(body string) func(*testing.T, *Watch) {
		return func(_ *testing.T, w *Watch) { w.SeedLive("o/r", liveIn(w, body), nil) }
	}
	for name, tc := range map[string]struct {
		seed  func(*testing.T, *Watch) // the status a starting factory reads; nil has none
		files []string
		live  bool
	}{
		"raised by hand":                                    {nil, []string{shadowDocs, liveDocs}, false},
		"raised by hand, then one line tighter":             {nil, []string{shadowDocs, liveDocs, tighterDocs}, false},
		"the first read":                                    {nil, []string{liveDocs}, false},
		"the first read, then tighter":                      {nil, []string{liveDocs, tighterDocs}, false},
		"served live before the restart":                    {served(liveDocs), []string{liveDocs}, true},
		"tightened during the restart":                      {served(liveDocs), []string{tighterDocs}, true},
		"loosened during the restart":                       {served(liveDocs), []string{looserDocs}, false},
		"relaxed, then one line under it":                   {served(liveDocs), []string{loosestDocs, almostDocs}, false},
		"relaxed, then restored":                            {served(liveDocs), []string{looserDocs, liveDocs}, true},
		"relaxed, then tighter than before":                 {served(liveDocs), []string{looserDocs, tighterDocs}, true},
		"back to shadow, then raised by hand":               {served(liveDocs), []string{shadowDocs, liveDocs}, false},
		"removed, then added back live":                     {served(liveDocs), []string{noDocs, liveDocs}, false},
		"the section removed, then added back":              {served(liveDocs), []string{liveDocs, "factory: aws-0\n", liveDocs}, false},
		"the section removed on the first read":             {served(liveDocs), []string{"factory: aws-0\n", liveDocs}, false},
		"demoted, the section removed, then back as it was": {served(liveDocs), []string{looserDocs, "factory: aws-0\n", liveDocs}, false},
		"invalid, then as it was":                           {served(liveDocs), []string{brokenDocs, liveDocs}, true},
		"restarted while invalid, then raised":              {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(brokenDocs)) }, []string{brokenDocs, liveDocs}, false},
		"the last valid file alone is no proof":             {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(liveDocs)) }, []string{liveDocs}, false},
		"demoted before the restart, no version": {func(t *testing.T, w *Watch) {
			w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
		}, []string{liveDocs, tighterDocs}, false},
		"demoted before the restart, then tighter": {func(t *testing.T, w *Watch) {
			served(liveDocs)(t, w)
			w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
		}, []string{looserDocs, tighterDocs}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			if tc.seed != nil {
				tc.seed(t, w)
			}
			for _, f := range tc.files {
				w.Observe(t.Context(), "o/r", []byte(f))
			}
			s, err := w.Authority("o/r")
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Classes["docs-links"].Class.Live; got != tc.live {
				t.Fatalf("live %v, want %v; demotions %+v", got, tc.live, w.Demotions("o/r"))
			}
			if _, demoted := w.Demotions("o/r")["docs-links"]; demoted == tc.live {
				t.Fatalf("live %v with demotions %+v", tc.live, w.Demotions("o/r"))
			}
		})
	}
}

// A promotion recorded before the restart proves the very version it took live, on the first read
// only: the same line restored by hand later is a new raise.
func TestARecordedPromotionProvesItsVersionOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		files []string
		live  bool
	}{
		"the promoted version":           {[]string{liveDocs}, true},
		"another version":                {[]string{looserDocs}, false},
		"shadow, then the same by hand":  {[]string{shadowDocs, liveDocs}, false},
		"another version, then the same": {[]string{looserDocs, liveDocs}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			want, err := w.DigestOf("o/r", []byte(liveDocs), "docs-links")
			if err != nil {
				t.Fatal(err)
			}
			w.SeedLive("o/r", nil, map[string]string{"docs-links": want})
			for _, f := range tc.files {
				w.Observe(t.Context(), "o/r", []byte(f))
			}
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}

// While the platform's own classes decide, each read makes them the proof, whatever the file says: a
// policy the platform set back to shadow is not served live once its repository's file decides.
func TestACentralReadIsTheProof(t *testing.T) {
	for name, file := range map[string]string{"the file declares nothing": "factory: aws-0\n", "the file is invalid": brokenDocs, "the file says live": liveDocs} {
		for mode, live := range map[string]bool{"live": true, "shadow": false} {
			t.Run(name+", the platform says "+mode, func(t *testing.T) {
				w, r, _ := unprovenRig()
				w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"}) // from before the platform decided
				first := w.Cfg.(*config.Config)
				at := func(hash, authority string, classes map[string]config.Class) {
					c := *first
					c.Hash, c.Repositories = hash, []config.Repository{{Name: "o/r", Merge: first.Repositories[0].Merge, ClassAuthority: authority, Classes: classes}}
					c.SetClassSource(w.Classes)
					w.Cfg = &c
				}
				classes := liveIn(w, liveDocs)
				at("one", config.ClassAuthorityCentral, classes)
				w.Observe(t.Context(), "o/r", []byte(liveDocs))
				if !live {
					classes = map[string]config.Class{"docs-links": resolvedOf(classes["docs-links"]).inShadow().Class}
				}
				at("two", config.ClassAuthorityCentral, classes)
				w.Observe(t.Context(), "o/r", []byte(file))
				if d := w.Demotions("o/r"); len(d) != 0 || !slices.Equal(r.demoted, []string{"docs-links:1", "docs-links:0"}) {
					t.Fatalf("a demotion of the file's outlives its authority: %v, gauge %v", d, r.demoted)
				}
				at("three", config.ClassAuthorityRepository, nil)
				w.Observe(t.Context(), "o/r", []byte(liveDocs))
				if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != live {
					t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], live)
				}
			})
		}
	}
}

// A repository whose file is gone declares nothing: it decides nothing at once, keeps no proof and no
// demotion, and the status hears of it once. While the platform's own classes decide, they stay the proof.
func TestAnAbsentFileDeclaresNothing(t *testing.T) {
	w, r, _ := unprovenRig()
	w.SeedLive("o/r", liveIn(w, liveDocs), nil)
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	kicks, reads := 0, 0
	w.OnDemotionChange = func() { kicks++ }
	w.OnConfigState = func(context.Context, string, error, bool) { reads++ }
	w.ObserveAbsent(t.Context(), "O/R")
	w.ObserveAbsent(t.Context(), "o/r")
	w.ObserveAbsent(t.Context(), "o/other")
	if s, err := w.Authority("o/r"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("a file that is gone still decides: %+v %v", s, err)
	}
	if s, ok := w.Settled("o/r"); !ok || s.File != nil || len(w.LastLive("o/r")) != 0 || len(w.Demotions("o/r")) != 0 {
		t.Fatalf("settled %v %+v, last live %v, demotions %v", ok, s, w.LastLive("o/r"), w.Demotions("o/r"))
	}
	if kicks != 1 || reads != 0 || !slices.Equal(r.demoted, []string{"docs-links:1", "docs-links:0"}) {
		t.Fatalf("%d kicks, %d config states, gauge %v", kicks, reads, r.demoted)
	}

	c := *w.Cfg.(*config.Config)
	c.Repositories = []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityCentral, Classes: liveIn(w, liveDocs)}}
	w.Cfg = &c
	w.ObserveAbsent(t.Context(), "o/r")
	if _, ok := w.LastLive("o/r")["docs-links"]; !ok {
		t.Fatal("the platform's own live class is no proof while the file is gone")
	}
}

// A binding that stops resolving serves nothing live, and keeps what it was served live over: its
// MergePolicy deleted and created again is no edit of the file. The file's edits meanwhile count.
func TestAnUnresolvedBindingKeepsItsProof(t *testing.T) {
	const loose, tight, shadow = "  - {name: paths, mode: live, maxModifiedLines: 9}\n", "  - {name: paths, mode: live, maxModifiedLines: 3}\n", "  - {name: paths, mode: shadow, maxModifiedLines: 9}\n"
	spec := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`}}}
	wider := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`, `^b/.+\.md$`}}}
	for name, tc := range map[string]struct {
		before    string   // what was served live before this process, "" for nothing
		promotion bool     // before is a recorded promotion, not a version the status keeps
		meanwhile []string // the reads while the MergePolicy is gone
		after     string
		spec      config.PolicySpec // as created again
		live      bool
	}{
		"as it was":                     {loose, false, []string{loose}, loose, spec, true},
		"a recorded promotion":          {loose, true, []string{loose, loose}, loose, spec, true},
		"the file tightened meanwhile":  {loose, false, []string{tight}, tight, spec, true},
		"the file loosened meanwhile":   {tight, false, []string{loose}, loose, spec, false},
		"shadow meanwhile, then raised": {loose, false, []string{shadow, loose}, loose, spec, false},
		"never served live":             {"", false, []string{loose}, loose, spec, false},
		"created again wider":           {loose, false, []string{loose}, loose, wider, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, src := boundAuthorityRig()
			republish(w, src, "with", "paths", spec)
			if tc.before != "" {
				if tc.promotion {
					want, err := w.DigestOf("o/r", []byte(bindingFile+tc.before), "paths")
					if err != nil {
						t.Fatal(err)
					}
					w.SeedLive("o/r", nil, map[string]string{"paths": want})
				} else {
					w.SeedLive("o/r", liveIn(w, bindingFile+tc.before), nil)
					w.Observe(t.Context(), "o/r", []byte(bindingFile+tc.before))
				}
			}
			unpublish(w, src, "without", "paths")
			for _, f := range tc.meanwhile {
				w.Observe(t.Context(), "o/r", []byte(bindingFile+f))
				if s, err := w.Authority("o/r"); err != nil || s.Classes["paths"].Class.Live {
					t.Fatalf("%v: live with no MergePolicy: %+v", err, s.Classes["paths"])
				}
			}
			republish(w, src, "again", "paths", tc.spec)
			w.Observe(t.Context(), "o/r", []byte(bindingFile+tc.after))
			s, err := w.Authority("o/r")
			if err != nil || s.Classes["paths"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v; demotions %+v", err, s.Classes["paths"], tc.live, w.Demotions("o/r"))
			}
			if _, demoted := w.Demotions("o/r")["paths"]; demoted == tc.live {
				t.Fatalf("live %v, demoted %v", tc.live, demoted)
			}
		})
	}
}

// unpublish is republish of a config that serves name's policy no more.
func unpublish(w *Watch, src *swapSource, hash, name string) {
	next := *src.c
	next.Hash, next.Policies = hash, maps.Clone(src.c.Policies)
	delete(next.Policies, name)
	next.SetClassSource(w.Classes)
	src.c = &next
}

// Each class says for itself whether its demotion was made on the first file this process read: one
// demoted then says nothing of another demoted later.
func TestFirstFileIsPerClass(t *testing.T) {
	w, _, src := boundAuthorityRig()
	spec := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`}, MaxModifiedLines: 10}}
	republish(w, src, "one", "early", spec)
	republish(w, src, "one-b", "late", spec)
	body := []byte("factory: aws-0\nmergePolicies:\n  - {name: early, mode: live}\n  - {name: late, mode: live}\n")
	served := liveIn(w, string(body))
	delete(served, "early")
	w.SeedLive("o/r", served, nil)
	w.Observe(t.Context(), "o/r", body)
	looser := config.PolicySpec{MergeClass: config.MergeClass{AllowedFiles: []string{`^a/.+\.md$`}, MaxModifiedLines: 20}}
	republish(w, src, "two", "early", looser)
	republish(w, src, "two-b", "late", looser)
	w.Observe(t.Context(), "o/r", body)
	if d := w.Demotions("o/r"); len(d) != 2 || !d["early"].FirstFile || d["late"].FirstFile {
		t.Fatalf("%+v", d)
	}
}

// The status writer hears at once of a proof that changed: a restart before its next pass would
// otherwise read the older one back.
func TestAChangedProofIsWrittenAtOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		file  string
		kicks int
	}{
		"unchanged":  {liveDocs, 0},
		"a comment":  {"# a comment\n" + liveDocs, 0},
		"tightened":  {tighterDocs, 1},
		"shadow":     {shadowDocs, 1},
		"removed":    {noDocs, 1},
		"no section": {"factory: aws-0\n", 1},
		"invalid":    {brokenDocs, 0},
		"a demotion": {looserDocs, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := authorityRig()
			w.Observe(t.Context(), "o/r", []byte(liveDocs))
			kicks := 0
			w.OnDemotionChange = func() { kicks++ }
			w.Observe(t.Context(), "o/r", []byte(tc.file))
			w.Observe(t.Context(), "o/r", []byte(tc.file))
			if kicks != tc.kicks {
				t.Fatalf("%d kicks, want %d", kicks, tc.kicks)
			}
		})
	}
}

// A class served live that is too long for the status is said once, by name: after a restart only
// its promotion proves it.
func TestAClassTooLongForTheStatusIsLogged(t *testing.T) {
	w, _, src := boundAuthorityRig()
	spec := config.PolicySpec{}
	for i := range 60 {
		spec.AllowedFiles = append(spec.AllowedFiles, fmt.Sprintf(`^docs/%d/%s\.md$`, i, strings.Repeat("a", 400)))
	}
	republish(w, src, "one", "long", spec)
	body := []byte("factory: aws-0\nmergePolicies: [{name: long, mode: live}]\n")
	want, err := w.DigestOf("o/r", body, "long")
	if err != nil {
		t.Fatal(err)
	}
	w.SeedLive("o/r", nil, map[string]string{"long": want})
	var logs bytes.Buffer
	w.Log = slog.New(slog.NewTextHandler(&logs, nil))
	w.Observe(t.Context(), "o/r", body)
	w.Observe(t.Context(), "o/r", body)
	if s, err := w.Authority("o/r"); err != nil || !s.Classes["long"].Class.Live {
		t.Fatalf("setup: %v %+v", err, s.Classes["long"])
	}
	if n := strings.Count(logs.String(), "too long for Repository.status"); n != 1 || !strings.Contains(logs.String(), "class=long") || strings.Contains(logs.String(), "aaaa") {
		t.Fatalf("%d lines: %s", n, logs.String())
	}
}

// Settled is false until a read of this process says what the policies are proved by: an invalid
// file does not, one that declares nothing does.
func TestSettled(t *testing.T) {
	w, _, _ := authorityRig()
	w.SeedValid(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(brokenDocs))
	if s, ok := w.Settled("o/r"); ok {
		t.Fatalf("settled by an invalid file: %+v", s)
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(brokenDocs))
	if s, ok := w.Settled("O/R"); !ok || s.File == nil || len(s.File.MergePolicies) != 2 {
		t.Fatalf("not the last valid read: %+v %v", s, ok)
	}
	w.Observe(t.Context(), "o/r", []byte("factory: aws-0\n"))
	if s, ok := w.Settled("o/r"); !ok || s.File != nil {
		t.Fatalf("a file that declares nothing: %+v %v", s, ok)
	}
}

// LastLive is what the status keeps: the version served live, kept through a demotion, gone with
// the mode.
func TestLastLive(t *testing.T) {
	w, _, _ := authorityRig()
	for _, step := range []struct {
		file  string
		lines int // 0: none
	}{{liveDocs, 10}, {tighterDocs, 5}, {looserDocs, 5}, {shadowDocs, 0}} {
		w.Observe(t.Context(), "o/r", []byte(step.file))
		cl, ok := w.LastLive("O/R")["docs-links"]
		if ok != (step.lines > 0) || cl.MaxModifiedLines != step.lines {
			t.Fatalf("after %s: %+v %v, want %d lines", step.file, cl, ok, step.lines)
		}
	}
}

// Moving a repository from its central bindings to its own file keeps a live policy live when the
// file is no looser than the binding the platform served.
func TestAMoveToTheRepositorysFileKeepsALivePolicy(t *testing.T) {
	for name, tc := range map[string]struct {
		file string
		live bool
	}{"as exported": {liveDocs, true}, "looser than the binding": {looserDocs, false}} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := unprovenRig()
			c := w.Cfg.(*config.Config)
			c.Repositories[0].ClassAuthority = config.ClassAuthorityCentral
			c.Repositories[0].Classes = liveIn(w, liveDocs)
			w.Observe(t.Context(), "o/r", []byte(tc.file))
			moved := *c
			moved.Hash = "moved"
			moved.Repositories = []config.Repository{c.Repositories[0]}
			moved.Repositories[0].ClassAuthority, moved.Repositories[0].Classes = config.ClassAuthorityRepository, nil
			moved.SetClassSource(w.Classes)
			w.Cfg = &moved
			if s, err := w.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}
