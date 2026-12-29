// SPDX-License-Identifier: Apache-2.0

package store

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOneQuestionByMessageADay(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	start := time.Now().UTC().Truncate(time.Second)
	claim := func(principal, room string, after time.Duration) bool {
		t.Helper()
		got, err := s.ClaimAdviceDM(ctx, principal, room, start.Add(after))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, c := range []struct {
		name, principal, room string
		after                 time.Duration
		want                  bool
	}{
		{"the first task that went badly", "human:alice", "aaaaaaaa", 0, true},
		{"the same task, delivered twice", "human:alice", "aaaaaaaa", time.Minute, false},
		{"a second task the same day", "human:alice", "bbbbbbbb", 23 * time.Hour, false},
		{"somebody else, the same day", "human:bob", "aaaaaaaa", time.Hour, true},
		{"another task the next day", "human:alice", "cccccccc", 24 * time.Hour, true},
		{"a task already asked about, days later", "human:alice", "aaaaaaaa", 72 * time.Hour, false},
	} {
		if got := claim(c.principal, c.room, c.after); got != c.want {
			t.Errorf("%s: claimed %v, want %v", c.name, got, c.want)
		}
	}
	if _, asked, err := s.AdviceAnswer(ctx, "human:alice", "bbbbbbbb"); err != nil || asked {
		t.Errorf("a refused message counts as asked: %v %v", asked, err)
	}
	if _, asked, err := s.AdviceAnswer(ctx, "human:alice", "cccccccc"); err != nil || !asked {
		t.Errorf("a claimed message does not count as asked: %v %v", asked, err)
	}
	// A task whose question they met on its page brings no message, and leaves the day free.
	if _, err := s.AskAdvice(ctx, "human:carol", "aaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if claim("human:carol", "aaaaaaaa", 0) || !claim("human:carol", "bbbbbbbb", time.Minute) {
		t.Error("a question met on the page used the day's message")
	}
}

func TestTasksThatEndTogetherBringOneMessage(t *testing.T) {
	s, _, _, _ := open(t)
	now := time.Now()
	var sent atomic.Int32
	var wg sync.WaitGroup
	for _, room := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd", "eeeeeeee", "ffffffff"} {
		wg.Go(func() {
			got, err := s.ClaimAdviceDM(t.Context(), "human:alice", room, now)
			if err != nil {
				t.Error(err)
			}
			if got {
				sent.Add(1)
			}
		})
	}
	wg.Wait()
	if sent.Load() != 1 {
		t.Fatalf("%d messages, want 1", sent.Load())
	}
}

func TestClaimAdviceDMRacingAskAdviceNeverBurnsBudget(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	for i := range 20 {
		principal := fmt.Sprintf("human:race-%d", i)
		var dmClaimed, webAsked bool
		var dmErr, webErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			dmClaimed, dmErr = s.ClaimAdviceDM(ctx, principal, "aaaaaaaa", now)
		})
		wg.Go(func() {
			webAsked, webErr = s.AskAdvice(ctx, principal, "aaaaaaaa")
		})
		wg.Wait()
		if dmErr != nil || webErr != nil {
			t.Fatalf("round %d: dmErr=%v webErr=%v", i, dmErr, webErr)
		}
		if dmClaimed == webAsked {
			t.Fatalf("round %d: dmClaimed=%v webAsked=%v, want exactly one true", i, dmClaimed, webAsked)
		}
		next, err := s.ClaimAdviceDM(ctx, principal, "bbbbbbbb", now.Add(time.Minute))
		if err != nil {
			t.Fatalf("round %d next claim: %v", i, err)
		}
		if !dmClaimed && !next {
			t.Fatalf("round %d: refused ClaimAdviceDM burned the 24h DM budget", i)
		}
		if dmClaimed && next {
			t.Fatalf("round %d: claimed two DMs within 24h", i)
		}
	}
}

func TestTheMessageFollowsThePersonsSwitches(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for _, c := range []struct {
		name, principal string
		prefs           AdvicePrefs
		want            bool
	}{
		{"the question is off", "human:alice", AdvicePrefs{Start: true}, false},
		{"only the tip at a start is off", "human:bob", AdvicePrefs{Ask: true}, true},
	} {
		if err := s.SetAdvicePrefs(ctx, c.principal, &c.prefs.Ask, &c.prefs.Start); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ClaimAdviceDM(ctx, c.principal, "aaaaaaaa", time.Now()); err != nil || got != c.want {
			t.Errorf("%s: claimed %v, %v; want %v", c.name, got, err, c.want)
		}
		if got, err := s.AdvicePrefs(ctx, c.principal); err != nil || got != c.prefs {
			t.Errorf("%s: the claim changed the switches to %+v (%v)", c.name, got, err)
		}
	}
}
