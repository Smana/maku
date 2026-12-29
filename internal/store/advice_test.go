// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
)

func tipOf(t *testing.T, s *Store, principal, entry string) (Tip, bool) {
	t.Helper()
	all, err := s.Tips(t.Context(), principal)
	if err != nil {
		t.Fatal(err)
	}
	for _, tip := range all {
		if tip.Entry == entry {
			return tip, true
		}
	}
	return Tip{}, false
}

func TestAnswersBelongToOnePerson(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for i, want := range []bool{true, false} {
		if first, err := s.AskAdvice(ctx, "human:alice", room); err != nil || first != want {
			t.Fatalf("ask %d: first %v, %v", i, first, err)
		}
	}
	for _, answer := range []string{"off_course", "fine", "not_done"} { // an answer can be changed
		if err := s.AnswerAdvice(ctx, "human:alice", room, answer); err != nil {
			t.Fatal(err)
		}
	}
	if got, asked, err := s.AdviceAnswer(ctx, "human:alice", room); got.Answer != "not_done" || !asked || err != nil {
		t.Fatalf("alice's answer: %q %v %v", got, asked, err)
	}
	if got, asked, err := s.AdviceAnswer(ctx, "human:bob", room); got != (AdviceAnswer{}) || asked || err != nil {
		t.Fatalf("bob reads alice's answer: %q %v %v", got, asked, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", room, "sad"); err == nil {
		t.Fatal("an answer outside the closed list is stored")
	}
}

func TestATaskRemembersTheTipItBrought(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if err := s.AnswerAdvice(ctx, "human:alice", room, "off_course"); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}); err != nil || !changed {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if got, _, err := s.AdviceAnswer(ctx, "human:alice", room); err != nil || got.Entry != "scope" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", room, "not_done"); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.AdviceAnswer(ctx, "human:alice", room)
	if _, still := tipOf(t, s, "human:alice", "scope"); err != nil || got.Entry != "" || still {
		t.Fatalf("a changed answer keeps the earlier tip: %+v, tip %v, %v", got, still, err)
	}
}

func TestChangingAnAnswerPreservesPriorShownHistory(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ActOnTip(ctx, "human:alice", "acme/web", "scope", "shown"); err != nil || !ok {
		t.Fatalf("shown: %v %v", ok, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", "k3f7a2qz", "off_course"); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: "k3f7a2qz"}); err != nil || !changed {
		t.Fatalf("re-offer: changed %v, %v", changed, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", "k3f7a2qz", "not_done"); err != nil {
		t.Fatal(err)
	}
	got, ok := tipOf(t, s, "human:alice", "scope")
	if !ok || got.Shown != 1 || got.RoomID != "" || got.Fresh || got.Kept || !got.Seen || got.AtStart() {
		t.Fatalf("changing answer wiped prior shown history: ok=%v %+v", ok, got)
	}
}

func TestATipGoesQuiet(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	tip := Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}
	offer := func(in string, wantChanged bool) {
		t.Helper()
		tip.RoomID = in
		if changed, err := s.OfferTip(ctx, tip); err != nil || changed != wantChanged {
			t.Fatalf("offer %s: changed %v (want %v), %v", in, changed, wantChanged, err)
		}
	}
	act := func(what string) {
		t.Helper()
		if ok, err := s.ActOnTip(ctx, "human:alice", "acme/web", "scope", what); err != nil || !ok {
			t.Fatalf("%s: %v %v", what, ok, err)
		}
	}
	check := func(when string, atStart bool) {
		t.Helper()
		if got, ok := tipOf(t, s, "human:alice", "scope"); !ok || got.AtStart() != atStart {
			t.Fatalf("%s: %+v, want at start %v", when, got, atStart)
		}
	}
	offer(room, true)
	check("new", true)
	if got, _ := tipOf(t, s, "human:alice", "scope"); got.Seen {
		t.Fatalf("new tip should be unseen: %+v", got)
	}
	before, _ := tipOf(t, s, "human:alice", "scope")
	if err := s.MarkTipsSeen(ctx, "human:alice"); err != nil {
		t.Fatal(err)
	}
	if after, _ := tipOf(t, s, "human:alice", "scope"); !after.Seen || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("mark seen: before %+v, after %+v", before, after)
	}
	act("shown")
	check("shown once", false)
	offer(room, false)
	check("the same task read again", false)
	offer("k3f7a2qz", true)
	check("the same pain on another task", true)
	if got, _ := tipOf(t, s, "human:alice", "scope"); got.Seen {
		t.Fatalf("re-offered tip should reset seen: %+v", got)
	}
	act("shown")
	offer("m2n3p4q5", true)
	check("ignored twice", false)
	act("kept")
	check("kept for the next task", true)
	act("shown")
	check("kept tip shown once", false)
	act("kept")
	check("kept again", true)
	act("used")
	check("used", false)
	act("dismissed")
	offer("a2b3c4d5", false)
	got, _ := tipOf(t, s, "human:alice", "scope")
	if got.State != "dismissed" || got.RoomID != "" {
		t.Fatalf("a dismissed tip came back, or names its task: %+v", got)
	}
	if ok, err := s.ActOnTip(ctx, "human:bob", "acme/web", "scope", "used"); ok || err != nil {
		t.Fatalf("bob acts on alice's tip: %v %v", ok, err)
	}
}

// The bell's line about a problem that repeats is kept as a tip is, from no one task: it stays as the
// person left it, whatever is offered again.
func TestARepeatedProblemKeepsItsMarks(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for _, pain := range []string{advice.OffCourse, advice.NotDone, advice.HardToReview, advice.Stopped} {
		line := Tip{Principal: "human:alice", Repository: "acme/web", Entry: advice.RepeatedEntry(pain), Pain: pain}
		if changed, err := s.OfferTip(ctx, line); err != nil || !changed {
			t.Fatalf("%s: changed %v, %v", pain, changed, err)
		}
		if err := s.MarkTipsSeen(ctx, line.Principal); err != nil {
			t.Fatal(err)
		}
		if changed, err := s.OfferTip(ctx, line); err != nil || changed {
			t.Fatalf("%s offered again: changed %v, %v", pain, changed, err)
		}
		if got, ok := tipOf(t, s, line.Principal, line.Entry); !ok || !got.Seen || got.State != "open" {
			t.Fatalf("%s: %+v", pain, got)
		}
	}
}

func TestTipsAreDeletedAfterNinetyDays(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	for _, entry := range []string{"scope", "split"} {
		if _, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: entry, Pain: "off_course", RoomID: room}); err != nil {
			t.Fatal(err)
		}
	}
	forge(t, super, `UPDATE advice_tips SET updated_at = now() - interval '91 days' WHERE entry = 'scope'`)
	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if n, err := r.PurgeTips(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if _, ok := tipOf(t, s, "human:alice", "split"); !ok {
		t.Fatal("a recent tip was purged")
	}
}

func TestSwitchesAreOnUntilTurnedOff(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || !got.Ask || !got.Start {
		t.Fatalf("with no row: %+v %v", got, err)
	}
	for _, c := range []struct {
		name       string
		ask, start *bool
		want       AdvicePrefs
	}{
		{"the question off", new(false), nil, AdvicePrefs{Start: true}},
		{"then the tip at a start too", nil, new(false), AdvicePrefs{}},
		{"the question on again", new(true), nil, AdvicePrefs{Ask: true}},
		{"both on", new(true), new(true), AdvicePrefs{Ask: true, Start: true}},
	} {
		if err := s.SetAdvicePrefs(ctx, "human:alice", c.ask, c.start); err != nil {
			t.Fatal(err)
		}
		if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || got != c.want {
			t.Fatalf("%s: %+v %v, want %+v", c.name, got, err, c.want)
		}
	}
}
