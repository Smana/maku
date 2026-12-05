// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/skills"
)

func skillPin() skills.Pin {
	text := "---\nname: db-migration\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nSteps.\n"
	return skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		{Name: "db-migration", Description: "d", Offered: true, Text: text, SHA256: skills.SHA256Hex([]byte(text)),
			Files: []skills.File{{Path: "scripts/check.sh", Size: 3, SHA256: strings.Repeat("b", 64), Executable: true}}},
		{Name: "big", Refusal: skills.RefusedFile},
	}}
}

func TestPinSkillsKeepsTheFirstPin(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	in := SkillPinInput{RunID: "aaaaaaa2", RoomID: room, Repository: "Smana/Skills", Role: "implementer", Pin: skillPin()}
	got, inserted, err := s.PinSkills(ctx, in)
	if err != nil || !inserted || got.Commit != in.Pin.Commit || len(got.Offered()) != 1 || got.Offered()[0].Text != "" {
		t.Fatalf("first pin = %+v %v %v (texts are not returned)", got, inserted, err)
	}
	later := in
	later.Pin = skills.Pin{Commit: strings.Repeat("c", 40), Outcome: skills.OutcomeEmpty}
	got, inserted, err = s.PinSkills(ctx, later)
	if err != nil || inserted || got.Commit != in.Pin.Commit {
		t.Fatalf("a second pin for the run = %+v %v %v, want the first (D23)", got, inserted, err)
	}
	p, found, err := s.SkillPin(ctx, "aaaaaaa2")
	if err != nil || !found || len(p.Entries) != 2 || p.Entries[0].Name != "big" || p.Entries[1].Files[0].Path != "scripts/check.sh" {
		t.Fatalf("SkillPin = %+v %v %v", p, found, err)
	}
	text, sha, found, err := s.SkillText(ctx, "aaaaaaa2", "db-migration")
	if err != nil || !found || text != in.Pin.Entries[0].Text || sha != in.Pin.Entries[0].SHA256 {
		t.Fatalf("SkillText = %q %q %v %v", text, sha, found, err)
	}
	if _, _, found, _ := s.SkillText(ctx, "aaaaaaa2", "big"); found {
		t.Fatal("a refused skill has no text")
	}
	if _, found, _ := s.SkillPin(ctx, "bbbbbbb2"); found {
		t.Fatal("an unknown run has a pin")
	}
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "ccccccc2", RoomID: "zzzzzzz2", Repository: "o/r", Role: "implementer", Pin: skillPin()}); !errors.Is(err, ErrNoRoom) {
		t.Fatalf("an unknown room: %v", err)
	}
}

func TestRecordSkillLoad(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa3", RoomID: room, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}
	for _, o := range SkillLoadOutcomes {
		if err := s.RecordSkillLoad(ctx, "aaaaaaa3", "db-migration", o); err != nil {
			t.Fatalf("%s: %v", o, err)
		}
	}
	if err := s.RecordSkillLoad(ctx, "aaaaaaa3", "db-migration", "verdict"); err == nil {
		t.Fatal("an unknown outcome was stored")
	}
}

func TestSkillsLoadedIsTheServedNames(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for _, run := range []string{"aaaaaaa4", "bbbbbbb4"} {
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.SkillsLoaded(ctx, "aaaaaaa4"); err != nil || len(got) != 0 {
		t.Fatalf("before any load = %v %v", got, err)
	}
	for _, l := range [][3]string{
		{"aaaaaaa4", "big", "unknown"}, {"aaaaaaa4", "zed", "error"}, {"aaaaaaa4", "zed", "stopped"},
		{"aaaaaaa4", "db-migration", "served"}, {"aaaaaaa4", "db-migration", "served"}, {"bbbbbbb4", "other", "served"},
	} {
		if err := s.RecordSkillLoad(ctx, l[0], l[1], l[2]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.SkillsLoaded(ctx, "aaaaaaa4")
	if err != nil || len(got) != 1 || got[0] != "db-migration" {
		t.Fatalf("SkillsLoaded = %v %v, want the served name once, this run's only", got, err)
	}
}

// SC-10: the broker appends and reads; it never rewrites a pin or a load.
func TestBrokerCannotRewriteSkillPins(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa4", RoomID: room, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE skill_pin_entries SET text = 'forged'`, `DELETE FROM skill_pin_entries`,
		`UPDATE skill_pins SET commit_sha = ''`, `DELETE FROM skill_pins`,
		`UPDATE skill_loads SET outcome = 'served'`, `DELETE FROM skill_loads`, `TRUNCATE skill_pins`,
	} {
		t.Run(sql, func(t *testing.T) {
			var pg *pgconn.PgError
			if err := inTx(ctx, s, sql); !errors.As(err, &pg) || pg.Code != "42501" {
				t.Fatalf("want SQLSTATE 42501, got %v", err)
			}
		})
	}
}

func TestSkillRefusalsMatchTheSchema(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for i, code := range skills.Refusals {
		run := "aaaaab" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomeEmpty, Entries: []skills.Entry{{Name: "x", Refusal: code}}}
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "o/r", Role: "tester", Pin: p}); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}

// Skill pins go with their room, when retention purges it, and not before.
func TestPurgeExpiredDeletesSkillPins(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	const live = "livelive"
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: live, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	for run, roomID := range map[string]string{"aaaaaaa5": room, "aaaaaaa6": live} {
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: roomID, Repository: "o/r", Role: "implementer", Pin: skillPin()}); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordSkillLoad(ctx, run, "db-migration", "served"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CloseRoom(ctx, room, "done"); err != nil {
		t.Fatal(err)
	}
	forge(t, super, `UPDATE rooms SET closed_at = now() - interval '91 days' WHERE room_id = '`+room+`'`)
	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if n, _, err := r.PurgeExpired(ctx); err != nil || n != 1 {
		t.Fatalf("purged %d rooms (%v), want 1", n, err)
	}
	for table, want := range map[string]string{"skill_pins": "1", "skill_pin_entries": "2", "skill_loads": "1"} {
		if got := query(t, super, `SELECT count(*)::text FROM `+table); got != want {
			t.Errorf("%s: %s rows left, want %s (the live room's)", table, got, want)
		}
	}
}

// A refused entry's error names the skill, the constraint and the code, never the SKILL.md text.
func TestPinSkillsErrorCarriesNoSkillText(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	secret := "SECRET-SKILL-BODY"
	p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		{Name: "x", Offered: true, Text: secret, SHA256: "not-a-hash"}}}
	_, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa7", RoomID: room, Repository: "o/r", Role: "implementer", Pin: p})
	if err == nil {
		t.Fatal("a malformed entry was stored")
	}
	if got := fmt.Sprintf("%+v", err); strings.Contains(got, secret) || !strings.Contains(got, `"x"`) || !strings.Contains(got, "23514") {
		t.Fatalf("error = %s", got)
	}
}
