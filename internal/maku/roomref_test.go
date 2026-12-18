// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"fmt"
	"strings"
	"testing"
)

// O7: a room is named the way the developer says it, #<issue>, PR #<n> or a bare number, and
// resolved through the room list; the room id still works (used by room_checkout).
var refRooms = []map[string]any{
	{"id": "abcdefgh", "repository": "Smana/a", "issue": 7, "title": "docs: a dead link", "pr": 12},
	{"id": "bcdefghi", "repository": "Smana/a", "issue": 12, "title": "fix: the other one", "pr": 0},
	{"id": "cdefghij", "repository": "Smana/b", "issue": 30, "title": "feat: thirty", "pr": 7},
	{"id": "defghijk", "repository": "Smana/c", "issue": 40, "title": "chore: forty", "pr": 0},
	{"id": "efghijkl", "repository": "Smana/d", "issue": 40, "title": "chore: forty again", "pr": 0},
}

func TestRoomReferencesResolve(t *testing.T) {
	for name, tc := range map[string]struct{ ref, want string }{
		"id as is":                  {"abcdefgh", "abcdefgh"},
		"#issue":                    {"#7", "abcdefgh"},
		"#number is the issue only": {"#12", "bcdefghi"},
		"bare number, one room":     {"30", "cdefghij"},
		"title fragment":            {"THIRTY", "cdefghij"},
		"title fragment, spaces":    {"dead link", "abcdefgh"},
		"PR #n":                     {"PR #12", "abcdefgh"},
		"pr n lower case":           {"pr 7", "cdefghij"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newMCPBroker(t)
			b.rooms = refRooms
			r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
			got, refusal := r.resolveRef(t.Context(), tc.ref)
			if refusal != nil {
				t.Fatalf("refusal: %v", refusal)
			}
			if got != tc.want {
				t.Fatalf("resolveRef(%q) = %q, want %q", tc.ref, got, tc.want)
			}
		})
	}
}

func TestRoomReferenceKinds(t *testing.T) {
	rows := []map[string]any{{"id": "cdefghij", "repository": "Smana/b", "issue": 30, "title": "feat", "pr": 7}}
	for ref, want := range map[string]string{"7": "cdefghij", "PR 7": "cdefghij", "pr #7": "cdefghij", "#7": ""} {
		b := newMCPBroker(t)
		b.rooms = rows
		r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
		got, refusal := r.resolveRef(t.Context(), ref)
		if want == "" {
			if refusal == nil || !strings.Contains(fmt.Sprint(refusal), "unknown_room") {
				t.Errorf("%q: got %q refusal %v", ref, got, refusal)
			}
			continue
		}
		if refusal != nil || got != want {
			t.Errorf("%q: got %q refusal %v", ref, got, refusal)
		}
	}
}

func TestRoomReferenceBareNumberAcrossKindsAsks(t *testing.T) {
	b := newMCPBroker(t)
	b.rooms = refRooms
	r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
	_, refusal := r.resolveRef(t.Context(), "12")
	text := fmt.Sprint(refusal)
	for _, w := range []string{"ambiguous_room", "issue", "PR", "bcdefghi", "abcdefgh", "#12", "PR #12"} {
		if refusal == nil || !strings.Contains(text, w) {
			t.Fatalf("lacks %q: %v", w, refusal)
		}
	}
}

func TestRoomReferenceTitleFragment(t *testing.T) {
	b := newMCPBroker(t)
	b.rooms = refRooms
	r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
	_, refusal := r.resolveRef(t.Context(), "chore: forty")
	if text := fmt.Sprint(refusal); refusal == nil || !strings.Contains(text, "ambiguous_room") || !strings.Contains(text, "defghijk") || !strings.Contains(text, "efghijkl") {
		t.Fatalf("several titles: %v", refusal)
	}
	for _, frag := range []string{"no such title", "ab", "zz"} {
		got, refusal := r.resolveRef(t.Context(), frag)
		if refusal != nil || got != frag {
			t.Errorf("%q: got %q refusal %v", frag, got, refusal)
		}
	}
}

func TestRoomReferenceAmbiguousAsksAndNeverGuesses(t *testing.T) {
	b := newMCPBroker(t)
	b.rooms = refRooms
	r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
	for _, ref := range []string{"#40", "40"} {
		_, refusal := r.resolveRef(t.Context(), ref)
		text := fmt.Sprint(refusal)
		for _, w := range []string{"ambiguous_room", "defghijk", "efghijkl"} {
			if refusal == nil || !strings.Contains(text, w) {
				t.Errorf("%q lacks %q: %v", ref, w, refusal)
			}
		}
	}
}

func TestRoomReferenceUnknown(t *testing.T) {
	b := newMCPBroker(t)
	b.rooms = refRooms
	r := &Relay{URL: b.srv.URL, HC: b.srv.Client(), Token: tok}
	_, refusal := r.resolveRef(t.Context(), "#999")
	if refusal == nil || !strings.Contains(fmt.Sprint(refusal), "unknown_room") {
		t.Fatalf("got %v", refusal)
	}
}
