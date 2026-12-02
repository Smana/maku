// SPDX-License-Identifier: Apache-2.0

package lessons

import (
	"errors"
	"testing"
)

func TestTransitionFollowsTheDiagram(t *testing.T) {
	allowed := map[[2]string]State{
		{string(Active), string(Stop)}:        Stopped,
		{string(Stopped), string(Resume)}:     Active,
		{string(Suspended), string(Resume)}:   Active,
		{string(Dormant), string(Resume)}:     Active,
		{string(Proposed), string(Accept)}:    Active,
		{string(Proposed), string(Dismiss)}:   Dismissed,
		{string(Active), string(Suspend)}:     Suspended,
		{string(Active), string(MakeDormant)}: Dormant,
		{string(Active), string(Codify)}:      Codified,
	}

	if got := len(States()); got != 7 {
		t.Fatalf("len(States()) = %d, want 7", got)
	}
	if got := len(Actions()); got != 10 {
		t.Fatalf("len(Actions()) = %d, want 10", got)
	}

	for _, s := range States() {
		for _, a := range Actions() {
			t.Run(string(s)+"+"+string(a), func(t *testing.T) {
				got, err := Transition(s, a)
				want, ok := allowed[[2]string{string(s), string(a)}]
				if !ok {
					if !errors.Is(err, ErrBadTransition) {
						t.Fatalf("Transition(%q, %q) = (%q, %v), want ErrBadTransition", s, a, got, err)
					}
					return
				}
				if err != nil || got != want {
					t.Fatalf("Transition(%q, %q) = (%q, %v), want (%q, nil)", s, a, got, err, want)
				}
			})
		}
	}
}

func TestIDRoundTrip(t *testing.T) {
	if got := ID(12); got != "L-12" {
		t.Fatalf("ID(12) = %q, want L-12", got)
	}
	for _, tc := range []struct {
		in     string
		wantN  int
		wantOK bool
	}{
		{"L-12", 12, true},
		{"L-1", 1, true},
		{"L-200", 200, true},
		{"L-0", 0, false},
		{"L-01", 0, false},
		{"l-1", 0, false},
		{"L-1x", 0, false},
		{"L-", 0, false},
		{"L--1", 0, false},
		{"12", 0, false},
		{"", 0, false},
		{"L-99999999999999999999999999", 0, false},
	} {
		t.Run(tc.in, func(t *testing.T) {
			n, ok := ParseID(tc.in)
			if n != tc.wantN || ok != tc.wantOK {
				t.Fatalf("ParseID(%q) = (%d, %v), want (%d, %v)", tc.in, n, ok, tc.wantN, tc.wantOK)
			}
		})
	}
}

func TestRefusedErrorString(t *testing.T) {
	e1 := &RefusedError{Code: TextEmpty}
	if e1.Error() != "text_empty" {
		t.Fatalf("Error() = %q, want text_empty", e1.Error())
	}
	e2 := &RefusedError{Code: TextTooLong, Detail: "501 bytes, at most 500"}
	if e2.Error() != "text_too_long: 501 bytes, at most 500" {
		t.Fatalf("Error() = %q", e2.Error())
	}
}
