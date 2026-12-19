// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

// RP10: LiftDemotion lifts only a demoted class whose current read resolves to want, and says so.
func TestLiftDemotionGuard(t *testing.T) {
	digest := func(t *testing.T, w *Watch, body string) string {
		t.Helper()
		d, err := w.DigestOf("o/r", []byte(body), "docs-links")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	relaxed := func(t *testing.T, w *Watch) {
		w.Observe(t.Context(), "o/r", []byte(liveDocs))
		w.Observe(t.Context(), "o/r", []byte(looserDocs))
	}
	for name, tc := range map[string]struct {
		setup   func(t *testing.T, w *Watch)
		want    func(t *testing.T, w *Watch) string
		lifted  bool
		demoted int
	}{
		"lifts when the served class equals want": {setup: relaxed,
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, lifted: true},
		"keeps it when want differs": {setup: relaxed,
			want: func(t *testing.T, w *Watch) string { return digest(t, w, liveDocs) }, demoted: 1},
		"an empty want never lifts": {setup: relaxed,
			want: func(*testing.T, *Watch) string { return "" }, demoted: 1},
		"a seeded demotion compares against the current read": {
			setup: func(t *testing.T, w *Watch) {
				w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
				w.Observe(t.Context(), "o/r", []byte(looserDocs))
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, lifted: true},
		"a seeded demotion before any read is kept": {
			setup: func(t *testing.T, w *Watch) {
				w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, demoted: 1},
		"an invalid latest read refuses the lift": {
			setup: func(t *testing.T, w *Watch) {
				relaxed(t, w)
				w.Observe(t.Context(), "o/r", []byte("factory: aws-0\nclasses: [no]\n"))
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, demoted: 1},
		"a read that is invalid yet carries classes refuses the lift": {
			setup: func(t *testing.T, w *Watch) {
				relaxed(t, w)
				w.mu.Lock()
				s := w.state["o/r"]
				s.Err = ErrInvalid
				w.state["o/r"] = s
				w.mu.Unlock()
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, demoted: 1},
		"no demotion is a no-op": {
			setup: func(t *testing.T, w *Watch) { w.Observe(t.Context(), "o/r", []byte(liveDocs)) },
			want:  func(t *testing.T, w *Watch) string { return digest(t, w, liveDocs) }},
	} {
		t.Run(name, func(t *testing.T) {
			w, r, _ := authorityRig()
			tc.setup(t, w)
			before := len(r.demoted)
			kicks := 0
			w.OnDemotionChange = func() { kicks++ }
			got := w.LiftDemotion(t.Context(), "o/r", "docs-links", tc.want(t, w))
			if got != tc.lifted || len(w.Demotions("o/r")) != tc.demoted {
				t.Fatalf("lifted %v, demotions %v; want lifted %v and %d demoted", got, w.Demotions("o/r"), tc.lifted, tc.demoted)
			}
			if tc.lifted && (kicks != 1 || len(r.demoted) != before+1 || r.demoted[len(r.demoted)-1] != "docs-links:0") {
				t.Fatalf("a lift is counted and kicked once: kicks %d, %v", kicks, r.demoted)
			}
			if !tc.lifted && (kicks != 0 || len(r.demoted) != before) {
				t.Fatalf("no lift, no count, no kick: kicks %d, %v", kicks, r.demoted)
			}
		})
	}
	// The tightening lift (demote, watch.go) is unchanged by the guard.
	w, _, _ := authorityRig()
	for _, body := range []string{liveDocs, looserDocs, tighterDocs} {
		w.Observe(t.Context(), "o/r", []byte(body))
	}
	if len(w.Demotions("o/r")) != 0 {
		t.Fatalf("a tightening edit no longer lifts: %v", w.Demotions("o/r"))
	}
}

// A demotion remembers when its file was first read: the read that demoted it, kept while the same
// file stays demoted, a new one once a lift is followed by a relaxation to the same bytes. A seeded
// demotion was first read, as far as this process knows, when it was seeded.
func TestDemotionFirstRead(t *testing.T) {
	w, _, now := authorityRig()
	t0 := *now
	first := func(t *testing.T) time.Time {
		t.Helper()
		d, ok := w.Demotions("o/r")["docs-links"]
		if !ok {
			t.Fatal("not demoted")
		}
		return d.FirstRead
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	*now = t0.Add(time.Minute)
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	if got := first(t); !got.Equal(t0.Add(time.Minute)) {
		t.Fatalf("first read %s, want the demoting read", got)
	}
	*now = t0.Add(2 * time.Minute)
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	if got := first(t); !got.Equal(t0.Add(time.Minute)) {
		t.Fatalf("a later read of the same file moved the first read to %s", got)
	}
	want, _ := w.DigestOf("o/r", []byte(looserDocs), "docs-links")
	if !w.LiftDemotion(t.Context(), "o/r", "docs-links", want) {
		t.Fatal("not lifted")
	}
	*now = t0.Add(time.Hour)
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	*now = t0.Add(time.Hour + time.Minute)
	w.Observe(t.Context(), "o/r", []byte(looserDocs)) // byte for byte the file lifted before
	if got := first(t); !got.Equal(t0.Add(time.Hour + time.Minute)) {
		t.Fatalf("a restored file kept the old first read %s", got)
	}
	s, _, now2 := authorityRig()
	*now2 = t0.Add(3 * time.Hour)
	s.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
	if d := s.Demotions("o/r")["docs-links"]; !d.FirstRead.Equal(t0.Add(3 * time.Hour)) {
		t.Fatalf("a seeded demotion's first read %s, want the seed time", d.FirstRead)
	}
}

// RP4: the digest is the served class's, never the file's: a comment does not change it, a cap does.
func TestDigestOfIsTheResolvedClass(t *testing.T) {
	w, _, _ := authorityRig()
	commented := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 10}  # meant\n  - {name: revert, mode: shadow}\n"
	a, err := w.DigestOf("o/r", []byte(liveDocs), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := w.DigestOf("o/r", []byte(commented), "docs-links"); b != a {
		t.Fatalf("a comment changed the digest: %s %s", a, b)
	}
	if c, _ := w.DigestOf("o/r", []byte(looserDocs), "docs-links"); c == a || len(c) != 64 {
		t.Fatalf("a cap did not change the digest: %s %s", a, c)
	}
	if _, err := w.DigestOf("o/r", []byte(liveDocs), "nope"); !errors.Is(err, ErrNotResolved) {
		t.Fatalf("an unbound class resolved: %v", err)
	}
}

// Served is the last valid read's class: its digest and file hash, live or not, demoted or not.
func TestServedIsTheLastRead(t *testing.T) {
	w, _, _ := authorityRig()
	if _, ok := w.Served("o/r", "docs-links"); ok {
		t.Fatal("served before any read")
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	s, ok := w.Served("O/R", "docs-links")
	want, _ := w.DigestOf("o/r", []byte(looserDocs), "docs-links")
	sum := sha256.Sum256([]byte(looserDocs))
	if !ok || s.Digest != want || s.Hash != hex.EncodeToString(sum[:]) || !s.Live || !s.Demoted {
		t.Fatalf("%+v %v", s, ok)
	}
}

// Served is false for an invalid last read and for a class the read does not resolve.
func TestServedRefusesInvalidAndUnresolved(t *testing.T) {
	w, _, _ := authorityRig()
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	if _, ok := w.Served("o/r", "nope"); ok {
		t.Fatal("an unresolved class was served")
	}
	w.Observe(t.Context(), "o/r", []byte("factory: aws-0\nclasses: [no]\n"))
	if s, ok := w.Served("o/r", "docs-links"); ok {
		t.Fatalf("an invalid last read was served: %+v", s)
	}
}

// Digest treats a nil and an empty approval subset alike, as resolvedChange does.
func TestDigestNilAndEmptyApprovalAgree(t *testing.T) {
	r := Resolved{}
	r.Approval = nil
	a := Digest(r)
	r.Approval = []string{}
	if b := Digest(r); a != b {
		t.Fatalf("nil and empty approval digest differently: %s %s", a, b)
	}
}
