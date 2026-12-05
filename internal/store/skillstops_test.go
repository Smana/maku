// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/skills"
)

func TestSkillStopAndResume(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const run = "aaaaaaa5"
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "Smana/Maku", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}

	if stopped, err := s.SkillStopped(ctx, run, "db-migration"); err != nil || stopped {
		t.Fatalf("SkillStopped before any action = (%v, %v), want (false, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "db-migration", Action: "stop", Actor: "bob"}); !errors.Is(err, ErrSkillReasonRequired) {
		t.Fatalf("stop without reason err = %v, want ErrSkillReasonRequired", err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "resume", Actor: "bob"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("resume of an unstopped skill err = %v, want ErrSkillBadTransition", err)
	}

	got, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "Smana/Maku", Name: "db-migration", Action: "stop", Actor: "bob", Reason: "It runs the wrong target."})
	if err != nil {
		t.Fatal(err)
	}
	if got.Repository != "smana/maku" || got.State != "stopped" || got.By != "bob" || got.Reason != "It runs the wrong target." {
		t.Fatalf("stop = %+v", got)
	}
	if stopped, err := s.SkillStopped(ctx, run, "db-migration"); err != nil || !stopped {
		t.Fatalf("SkillStopped after stop = (%v, %v), want (true, nil)", stopped, err)
	}
	if stopped, err := s.SkillStopped(ctx, "aaaaaaa6", "db-migration"); err != nil || stopped {
		t.Fatalf("SkillStopped for a run with no pin = (%v, %v), want (false, nil)", stopped, err)
	}
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "stop", Actor: "bob", Reason: "again"}); !errors.Is(err, ErrSkillBadTransition) {
		t.Fatalf("second stop err = %v, want ErrSkillBadTransition", err)
	}

	all, err := s.StoppedSkills(ctx, "SMANA/MAKU")
	if err != nil || len(all) != 1 || all["db-migration"].State != "stopped" {
		t.Fatalf("StoppedSkills = (%+v, %v)", all, err)
	}

	got, err = s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "db-migration", Action: "resume", Actor: "alice"})
	if err != nil || got.State != "active" || got.By != "alice" {
		t.Fatalf("resume = (%+v, %v)", got, err)
	}
	if stopped, _ := s.SkillStopped(ctx, run, "db-migration"); stopped {
		t.Fatal("SkillStopped after resume = true")
	}
	if all, _ := s.StoppedSkills(ctx, "smana/maku"); len(all) != 0 {
		t.Fatalf("StoppedSkills after resume = %+v, want none", all)
	}

	hist, err := s.SkillStopHistory(ctx, "smana/maku", "db-migration")
	if err != nil || len(hist) != 2 || hist[0].Action != "resume" || hist[1].Action != "stop" || hist[1].Reason != "It runs the wrong target." {
		t.Fatalf("history = (%+v, %v), want resume then stop, newest first", hist, err)
	}
}

func TestSkillStopGuards(t *testing.T) {
	ctx := t.Context()
	s, broker, _, _ := open(t)
	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "x", Action: "stop", Actor: "bob", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, broker)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	cases := []struct {
		name string
		sql  string
	}{
		{"a state change without its action is refused", `UPDATE skill_stops SET state = 'active' WHERE repository = 'smana/maku' AND name = 'x'`},
		{"the action log refuses UPDATE", `UPDATE skill_stop_actions SET reason = 'edited'`},
		{"the action log refuses DELETE", `DELETE FROM skill_stop_actions`},
		{"the broker cannot DELETE a stop", `DELETE FROM skill_stops`},
		{"an unknown state is refused", `INSERT INTO skill_stops (repository, name, state) VALUES ('smana/maku', 'y', 'paused')`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := conn.Exec(ctx, tc.sql); err == nil {
				t.Fatalf("%s: succeeded, want an error", tc.sql)
			}
		})
	}
}

func TestPinEntryAcceptsTheStoppedRefusal(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	p := skillPin()
	p.Entries = append(p.Entries, skills.Entry{Name: "halted", Description: "d", Refusal: skills.RefusedStopped})
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa7", RoomID: room, Repository: "o/r", Role: "implementer", Pin: p}); err != nil {
		t.Fatalf("a pin with a stopped entry: %v", err)
	}
}
