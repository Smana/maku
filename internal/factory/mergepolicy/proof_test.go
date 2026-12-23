// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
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
		"raised by hand":                        {nil, []string{shadowDocs, liveDocs}, false},
		"raised by hand, then one line tighter": {nil, []string{shadowDocs, liveDocs, tighterDocs}, false},
		"the first read":                        {nil, []string{liveDocs}, false},
		"the first read, then tighter":          {nil, []string{liveDocs, tighterDocs}, false},
		"served live before the restart":        {served(liveDocs), []string{liveDocs}, true},
		"tightened during the restart":          {served(liveDocs), []string{tighterDocs}, true},
		"loosened during the restart":           {served(liveDocs), []string{looserDocs}, false},
		"relaxed, then one line under it":       {served(liveDocs), []string{loosestDocs, almostDocs}, false},
		"relaxed, then restored":                {served(liveDocs), []string{looserDocs, liveDocs}, true},
		"relaxed, then tighter than before":     {served(liveDocs), []string{looserDocs, tighterDocs}, true},
		"back to shadow, then raised by hand":   {served(liveDocs), []string{shadowDocs, liveDocs}, false},
		"removed, then added back live":         {served(liveDocs), []string{noDocs, liveDocs}, false},
		"invalid, then as it was":               {served(liveDocs), []string{brokenDocs, liveDocs}, true},
		"restarted while invalid, then raised":  {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(brokenDocs)) }, []string{brokenDocs, liveDocs}, false},
		"the last valid file alone is no proof": {func(t *testing.T, w *Watch) { w.SeedValid(t.Context(), "o/r", []byte(liveDocs)) }, []string{liveDocs}, false},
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
