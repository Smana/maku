// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

func (r *rec) PolicyChange(_ context.Context, _, class, change string) {
	r.changes = append(r.changes, class+" "+change)
}

// authorityRig is a Watch over one repository cut over to its own file (stage 4), at a clock the
// test moves, whose status says docs-links was served live as liveDocs declares it.
func authorityRig() (*Watch, *rec, *time.Time) {
	w, r, now := unprovenRig()
	w.SeedLive("o/r", liveIn(w, liveDocs), nil)
	return w, r, now
}

// liveIn are the classes body declares live, as o/r resolves them: what a status that says they
// were served live seeds. None for an invalid file.
func liveIn(w *Watch, body string) map[string]config.Class {
	out := map[string]config.Class{}
	f, err := Parse([]byte(body))
	if err != nil {
		return out
	}
	classes, _ := ResolveBindings(f, w.Cfg.Current().RepositoryFor("o/r"), w.Cfg.Current())
	for name, r := range classes {
		if r.Class.Live {
			out[name] = r.Class
		}
	}
	return out
}

// unprovenRig is authorityRig with nothing served live before.
func unprovenRig() (*Watch, *rec, *time.Time) {
	c := central()
	c.PolicyManagement = config.PolicyManagement{Stage: config.StageManage}
	c.Repositories = []config.Repository{{Name: "o/r", Merge: config.Merge{PolicyBot: new(true)}, ClassAuthority: config.ClassAuthorityRepository}}
	r := &rec{}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	w := &Watch{Cfg: c, Metrics: r, Stale: 15 * time.Minute, Now: func() time.Time { return now }}
	c.SetClassSource(w.Classes)
	return w, r, &now
}

const (
	liveDocs    = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 10}\n  - {name: revert, mode: shadow}\n"
	tighterDocs = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 5}\n  - {name: revert, mode: shadow}\n"
	looserDocs  = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 50}\n  - {name: revert, mode: shadow}\n"
)

// Stage 4's fail-closed rule: no read yet, a stale read, an invalid file or one with no classes
// gives no authority; a fresh valid file does.
func TestAuthority(t *testing.T) {
	for name, tc := range map[string]struct {
		body string // "" reads nothing
		age  time.Duration
		want error
	}{
		"never read":       {"", 0, ErrUnreadable},
		"a valid file":     {liveDocs, 0, nil},
		"a stale read":     {liveDocs, 15 * time.Minute, ErrStale},
		"an invalid file":  {"factory: aws-0\nclasses: [no]\n", 0, ErrInvalid},
		"a fence-only one": {"factory: aws-0\n", 0, ErrInvalid},
		"without revert":   {"factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n", 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, now := unprovenRig()
			w.SeedLive("o/r", liveIn(w, tc.body), nil)
			if tc.body != "" {
				w.Observe(t.Context(), "o/r", []byte(tc.body))
			}
			*now = now.Add(tc.age)
			s, err := w.Authority("O/R")
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && !s.Classes["docs-links"].Class.Live {
				t.Fatalf("%+v", s.Classes)
			}
		})
	}
}

// A cut-over repository is compared with nothing: its central classes are gone by design.
func TestACutOverRepositoryRecordsNoDivergence(t *testing.T) {
	w, r, _ := authorityRig()
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	if s, _ := w.Snapshot("o/r"); len(s.Divergences) != 0 || len(r.gauge) != 0 {
		t.Fatalf("%v %v", s.Divergences, r.gauge)
	}
}

// Every other reader gets the last valid classes; while the file gives no authority, each live
// class reads as shadow, so nothing merges on it (MP13), and the monitor and triage keep working.
func TestClassesPauseWhileThePolicyGivesNoAuthority(t *testing.T) {
	w, _, _ := authorityRig()
	if _, ok := w.Classes("o/r"); ok {
		t.Fatal("never read: no classes")
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	if cl, _ := w.Classes("o/r"); !cl["docs-links"].Live || !w.Cfg.Current().RepositoryFor("o/r").Classes["docs-links"].Live {
		t.Fatalf("%+v", cl)
	}
	w.Observe(t.Context(), "o/r", []byte("factory: aws-0\nclasses: [no]\n"))
	cl, ok := w.Classes("o/r")
	if !ok || cl["docs-links"].Live || !cl["docs-links"].Shadow || cl["docs-links"].MaxModifiedLines != 10 {
		t.Fatalf("paused, as last valid: %+v", cl)
	}
}

// MP8, D10: a valid file relaxing a live class runs that class in shadow, a tightening keeps it
// live, and both are counted. Only a version no looser than the one last served live lifts it.
func TestARelaxationReturnsTheClassToShadow(t *testing.T) {
	w, r, _ := authorityRig()
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	before, _ := w.Snapshot("o/r")
	nextFile, _ := Parse([]byte(tighterDocs))
	nextClasses, _ := ResolveBindings(nextFile, w.Cfg.Current().RepositoryFor("o/r"), w.Cfg.Current())
	if change := ClassChange(before.Classes["docs-links"].Class, nextClasses["docs-links"].Class); change.Kind != KindTightening {
		t.Fatalf("direct structural comparison: %+v; before %+v; next %+v", change, before.Classes["docs-links"], nextClasses["docs-links"])
	}
	w.Observe(t.Context(), "o/r", []byte(tighterDocs))
	if s, err := w.Authority("o/r"); err != nil || !s.Classes["docs-links"].Class.Live {
		t.Fatalf("a tightening stays live: %v %+v; changes %q", err, s.Classes["docs-links"], r.changes)
	}
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	s, err := w.Authority("o/r")
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Classes["docs-links"]; d.Class.Live || !d.Class.Shadow {
		t.Fatalf("relaxed: %+v", d)
	}
	if cl, _ := w.Classes("o/r"); cl["docs-links"].Live {
		t.Fatal("every reader sees the demotion")
	}
	w.Observe(t.Context(), "o/r", []byte("# still relaxed\n"+looserDocs))
	if s, _ := w.Authority("o/r"); s.Classes["docs-links"].Class.Live {
		t.Fatal("a non-tightening edit must not lift a demotion")
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs)) // tighter than the relaxed file, looser than the one served live
	if s, _ := w.Authority("o/r"); s.Classes["docs-links"].Class.Live {
		t.Fatal("a tightening of the relaxed file alone must not lift the demotion")
	}
	w.Observe(t.Context(), "o/r", []byte(tighterDocs))
	if s, _ := w.Authority("o/r"); !s.Classes["docs-links"].Class.Live {
		t.Fatal("the version last served live lifts the demotion")
	}
	if want := []string{"docs-links tightening", "docs-links relaxation", "docs-links tightening", "docs-links tightening"}; !slices.Equal(r.changes, want) {
		t.Fatalf("%q", r.changes)
	}
}
