// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

type rec struct {
	reasons []string
	gauge   []int
	changes []string
	demoted []string
	forgot  int // ForgetPolicyDivergence calls
}

func (r *rec) PolicyLoadError(_ context.Context, _, reason string) {
	r.reasons = append(r.reasons, reason)
}
func (r *rec) PolicyDivergence(_ context.Context, _ string, n int) { r.gauge = append(r.gauge, n) }
func (r *rec) ForgetPolicyDivergence(string)                       { r.forgot++ }
func (r *rec) PolicyDemoted(_ context.Context, _, class string, demoted bool) {
	if demoted {
		r.demoted = append(r.demoted, class+":1")
	} else {
		r.demoted = append(r.demoted, class+":0")
	}
}

func watchRig() (*Watch, *rec) {
	c := central()
	links := config.Class{Live: true}
	config.ApplyGuardrails(&links, c.MergeGuardrails.WithDefaults()) // as config.Parse leaves it
	c.Repositories = []config.Repository{{Name: "o/r", Merge: config.Merge{PolicyBot: new(true)}, Classes: map[string]config.Class{
		"docs-links": links, "revert": {Live: true},
	}}}
	r := &rec{}
	return &Watch{Cfg: c, Metrics: r}, r
}

const same = "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live}\n  - {name: revert, mode: live}\n"

func TestObserve(t *testing.T) {
	for name, tc := range map[string]struct {
		body    string
		reasons []string
		gauge   []int
		classes bool
	}{
		"no policy":         {"factory: aws-0\n", nil, nil, false},
		"the classes shape": {"factory: aws-0\nclasses:\n  docs-links: {mode: live}\n", []string{ReasonInvalid}, nil, false},
		"equivalent":        {same, nil, []int{0}, true},
		"divergent":         {"factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow}\n  - {name: revert, mode: live}\n", nil, []int{1}, true},
		"invalid":           {"factory: aws-0\nclasses: [no]\n", []string{ReasonInvalid}, nil, false},
		"a single policy":   {"factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n", nil, []int{1}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w, r := watchRig()
			w.Observe(t.Context(), "o/r", []byte(tc.body))
			if len(r.reasons) != len(tc.reasons) || (len(tc.reasons) == 1 && r.reasons[0] != tc.reasons[0]) {
				t.Fatalf("reasons %v", r.reasons)
			}
			if len(r.gauge) != len(tc.gauge) || (len(tc.gauge) == 1 && r.gauge[0] != tc.gauge[0]) {
				t.Fatalf("gauge %v", r.gauge)
			}
			s, ok := w.Snapshot("o/r")
			if !ok || s.Hash == "" || s.HasClasses != tc.classes || (s.Err != nil) != (len(tc.reasons) > 0) {
				t.Fatalf("%+v", s)
			}
		})
	}
}

// A divergence alert clears once the repository's file is no longer compared: a valid file that
// stops declaring classes, or a repository cut over to its own file. A failed read keeps the last
// comparison's value.
func TestTheDivergenceSeriesLeavesWhenTheFileIsNoLongerCompared(t *testing.T) {
	divergent := "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n"
	for name, tc := range map[string]struct {
		next    string
		cutOver bool
		forgot  bool
	}{
		"a fence-only file":     {next: "factory: aws-0\n", forgot: true},
		"a cut-over":            {next: divergent, cutOver: true, forgot: true},
		"an invalid file":       {next: "factory: aws-0\nclasses: [no]\n"},
		"a still-divergent one": {next: divergent},
	} {
		t.Run(name, func(t *testing.T) {
			w, r := watchRig()
			w.Observe(t.Context(), "o/r", []byte(divergent))
			if r.forgot != 0 || len(r.gauge) != 1 || r.gauge[0] != 1 {
				t.Fatalf("first read: %+v", r)
			}
			if tc.cutOver {
				w.Cfg.(*config.Config).Repositories[0].ClassAuthority = config.ClassAuthorityRepository
				w.Cfg.(*config.Config).Hash = "cut-over"
			}
			w.Observe(t.Context(), "o/r", []byte(tc.next))
			if (r.forgot > 0) != tc.forgot {
				t.Fatalf("forgot %d, want %v", r.forgot, tc.forgot)
			}
		})
	}
}

// A repository the config does not list has nothing to compare with, and its name must not reach
// a metric through this path.
func TestObserveIgnoresAnUnlistedRepository(t *testing.T) {
	w, r := watchRig()
	w.Observe(t.Context(), "o/other", []byte(same))
	if len(r.reasons)+len(r.gauge) != 0 {
		t.Fatalf("%+v", r)
	}
	if _, ok := w.Snapshot("o/other"); ok {
		t.Fatal("no snapshot")
	}
}

// REL-M1: an older snapshot must not overwrite a newer concurrent Observe or run demote backwards.
func TestObserveRejectsStaleCommit(t *testing.T) {
	w, _ := watchRig()
	cfg := w.Cfg.(*config.Config)
	cfg.Repositories[0].ClassAuthority = config.ClassAuthorityRepository

	t1 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	// Older policy had a looser maxPatchFiles (10), newer policy tightened it to 3.
	older := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxPatchFiles: 10}\n  - {name: revert, mode: live}\n"
	newer := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxPatchFiles: 3}\n  - {name: revert, mode: live}\n"

	// Commit the newer snapshot first (t2), then an older snapshot arrives late (t1 < t2).
	w.SeedLive("o/r", liveIn(w, newer), nil)
	w.observe(t.Context(), "o/r", []byte(newer), t2)
	sBefore, ok := w.Snapshot("o/r")
	if !ok {
		t.Fatal("expected newer snapshot")
	}

	w.observe(t.Context(), "o/r", []byte(older), t1)
	sAfter, ok := w.Snapshot("o/r")
	if !ok {
		t.Fatal("expected snapshot after stale observe")
	}
	if sAfter.Hash != sBefore.Hash || !sAfter.Read.Equal(t2) {
		t.Fatalf("stale observe overwrote state: got hash=%s read=%v, want hash=%s read=%v",
			sAfter.Hash, sAfter.Read, sBefore.Hash, t2)
	}
	w.mu.RLock()
	demoted := w.demoted["o/r"]
	w.mu.RUnlock()
	if len(demoted) != 0 {
		t.Fatalf("stale observe ran demote backwards: %v", demoted)
	}
}

// D10: a relaxation sets the demoted gauge and records the relaxed file hash; a restart (new
// Watch seeded with that hash and the version last served live) keeps the class in shadow on the
// same file or a comment edit, and lifts it on a version no looser than the one served live.
func TestDemotionPersistsAcrossRestartAndLiftsOnTightening(t *testing.T) {
	w1, r1, _ := authorityRig()
	kicks := 0
	w1.OnDemotionChange = func() { kicks++ }

	w1.Observe(t.Context(), "o/r", []byte(liveDocs))
	w1.Observe(t.Context(), "o/r", []byte(looserDocs))

	dems := w1.Demotions("o/r")
	if len(dems) != 1 || dems["docs-links"].Hash == "" || len(dems["docs-links"].Why) == 0 {
		t.Fatalf("expected demotion with hash and why, got %+v", dems)
	}
	if kicks != 1 {
		t.Fatalf("expected 1 OnDemotionChange kick, got %d", kicks)
	}
	if len(r1.demoted) != 1 || r1.demoted[0] != "docs-links:1" {
		t.Fatalf("expected docs-links:1 gauge, got %v", r1.demoted)
	}
	persistedHash := dems["docs-links"].Hash

	// Simulate a process restart: a fresh Watch seeded from Repository.status.classes[].demotedHash.
	w2, r2, _ := authorityRig()
	kicks2 := 0
	w2.OnDemotionChange = func() { kicks2++ }
	w2.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": persistedHash})
	if len(r2.demoted) != 1 || r2.demoted[0] != "docs-links:1" {
		t.Fatalf("seeded demotion must set gauge to 1, got %v", r2.demoted)
	}

	// Observing the same relaxed file after restart keeps the class in shadow.
	w2.Observe(t.Context(), "o/r", []byte(looserDocs))
	if s, err := w2.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live || !s.Classes["docs-links"].Class.Shadow {
		t.Fatalf("after restart, relaxed file must stay in shadow: err=%v class=%+v", err, s.Classes["docs-links"])
	}

	// A comment-only edit changes the file hash but does not tighten docs-links: stays demoted.
	w2.Observe(t.Context(), "o/r", []byte("# comment\n"+looserDocs))
	if s, err := w2.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live {
		t.Fatalf("comment-only edit must not lift demotion: err=%v class=%+v", err, s.Classes["docs-links"])
	}

	// Tightening the relaxed class in a new file lifts the demotion and clears the gauge.
	w2.Observe(t.Context(), "o/r", []byte(liveDocs))
	if s, err := w2.Authority("o/r"); err != nil || !s.Classes["docs-links"].Class.Live {
		t.Fatalf("tightening must lift demotion: err=%v class=%+v", err, s.Classes["docs-links"])
	}
	if got := w2.Demotions("o/r"); len(got) != 0 {
		t.Fatalf("expected no remaining demotions, got %+v", got)
	}
	if len(r2.demoted) != 2 || r2.demoted[1] != "docs-links:0" {
		t.Fatalf("expected docs-links:0 gauge after lift, got %v", r2.demoted)
	}
	if kicks2 != 1 {
		t.Fatalf("expected 1 OnDemotionChange kick on lift, got %d", kicks2)
	}
}

// D10: explicitly lifting a demotion (e.g. promotion PR) or switching the class to shadow clears it.
func TestDemotionLiftsOnShadowOrExplicitLift(t *testing.T) {
	w, r, _ := authorityRig()
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	if len(w.Demotions("o/r")) != 1 {
		t.Fatalf("expected demoted")
	}
	want, err := w.DigestOf("o/r", []byte(looserDocs), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	if !w.LiftDemotion(t.Context(), "o/r", "docs-links", want) {
		t.Fatal("LiftDemotion of the served class did not lift")
	}
	if len(w.Demotions("o/r")) != 0 {
		t.Fatalf("expected LiftDemotion to clear demotion")
	}
	if len(r.demoted) != 2 || r.demoted[1] != "docs-links:0" {
		t.Fatalf("expected docs-links:0 after LiftDemotion, got %v", r.demoted)
	}

	// Re-demote, then switch the file to mode: shadow.
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	shadowDocs := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow, maxModifiedLines: 50}\n  - {name: revert, mode: shadow}\n"
	w.Observe(t.Context(), "o/r", []byte(shadowDocs))
	if len(w.Demotions("o/r")) != 0 {
		t.Fatalf("expected shadow mode to clear demotion, got %+v", w.Demotions("o/r"))
	}
}

// D6b: an invalid policy file after a valid one serves the old bindings in shadow only,
// Authority returns ErrInvalid so no live merge happens, and SeedValid restores that across restarts.
func TestInvalidPolicyFallsBackToShadowAndPausesLiveMerge(t *testing.T) {
	w, _, _ := authorityRig()
	type stateEvent struct {
		err      bool
		fallback bool
	}
	var events []stateEvent
	w.OnConfigState = func(_ context.Context, _ string, err error, fallback bool) {
		events = append(events, stateEvent{err: err != nil, fallback: fallback})
	}

	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	if s, err := w.Authority("o/r"); err != nil || !s.Classes["docs-links"].Class.Live {
		t.Fatalf("valid file must be live: err=%v class=%+v", err, s.Classes["docs-links"])
	}

	// Corrupt the policy file: Authority returns ErrInvalid, Classes serves last valid in shadow only.
	w.Observe(t.Context(), "o/r", []byte("factory: aws-0\nmergePolicies: [broken\n"))
	if _, err := w.Authority("o/r"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Authority after invalid file = %v, want ErrInvalid", err)
	}
	classes, ok := w.Classes("o/r")
	if !ok {
		t.Fatal("Classes must still serve last valid bindings in shadow")
	}
	if cl := classes["docs-links"]; cl.Live || !cl.Shadow {
		t.Fatalf("fallback class must run in shadow only, got %+v", cl)
	}
	if len(events) != 2 || events[0].err || !events[1].err || !events[1].fallback {
		t.Fatalf("OnConfigState events = %+v, want [valid, invalid+fallback]", events)
	}

	// Restart: SeedValid restores last valid snapshot, then observing invalid file serves shadow only.
	w2, _, _ := authorityRig()
	var fallback2 bool
	w2.OnConfigState = func(_ context.Context, _ string, err error, fallback bool) {
		if err != nil {
			fallback2 = fallback
		}
	}
	w2.SeedValid(t.Context(), "o/r", []byte(liveDocs))
	w2.Observe(t.Context(), "o/r", []byte("factory: aws-0\nmergePolicies: [broken\n"))
	if _, err := w2.Authority("o/r"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Authority after restart + invalid = %v, want ErrInvalid", err)
	}
	classes2, ok := w2.Classes("o/r")
	if !ok || classes2["docs-links"].Live || !classes2["docs-links"].Shadow {
		t.Fatalf("Classes after restart + invalid = (%+v, %v), want shadow only", classes2, ok)
	}
	if !fallback2 {
		t.Fatal("expected OnConfigState fallback=true after SeedValid + invalid Observe")
	}
}
