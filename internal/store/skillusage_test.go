// SPDX-License-Identifier: Apache-2.0

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/skills"
)

func TestNeverLoaded(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	old := now.Add(-22 * 24 * time.Hour)
	young := now.Add(-20 * 24 * time.Hour)
	load := now.Add(-time.Hour)
	cases := []struct {
		name string
		u    SkillUsage
		want bool
	}{
		{"twenty offers over 21 days with no load is flagged", SkillUsage{Offered: 20, FirstOffered: &old}, true},
		{"nineteen offers is not enough", SkillUsage{Offered: 19, FirstOffered: &old}, false},
		{"younger than 21 days is not flagged", SkillUsage{Offered: 50, FirstOffered: &young}, false},
		{"one served load clears the flag", SkillUsage{Offered: 50, Loaded: 1, FirstOffered: &old, LastLoad: &load}, false},
		{"never offered is not flagged", SkillUsage{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeverLoaded(tc.u, now); got != tc.want {
				t.Fatalf("NeverLoaded = %v, want %v", got, tc.want)
			}
		})
	}
}

// offered is a valid offered pin entry for name: its text and its hash agree, as the schema checks.
func offered(name string) skills.Entry {
	text := "---\nname: " + name + "\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nSteps.\n"
	return skills.Entry{Name: name, Description: name + " desc", Offered: true, Text: text, SHA256: skills.SHA256Hex([]byte(text))}
}

func TestSkillUsageAndRoomSkills(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	pin := func(run string, entries ...skills.Entry) {
		t.Helper()
		p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: entries}
		if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: run, RoomID: room, Repository: "smana/maku", Role: "implementer", Pin: p}); err != nil {
			t.Fatal(err)
		}
	}
	pin("aaaaaaa6", offered("chart-check"), offered("release"), skills.Entry{Name: "too-big", Refusal: skills.RefusedSkillMD})
	pin("aaaaaaa7", offered("chart-check"), skills.Entry{Name: "leaky", Refusal: skills.RefusedSecret})
	for _, l := range []struct{ run, outcome string }{
		{"aaaaaaa6", "served"}, {"aaaaaaa6", "served"}, // a second load in the same run
		{"aaaaaaa7", "unknown"},
	} {
		if err := s.RecordSkillLoad(ctx, l.run, "chart-check", l.outcome); err != nil {
			t.Fatal(err)
		}
	}

	u, err := s.SkillUsage(ctx, "Smana/Maku")
	if err != nil {
		t.Fatal(err)
	}
	if c := u["chart-check"]; c.Offered != 2 || c.Loaded != 1 || c.LastLoad == nil || c.FirstOffered == nil || c.LastRefusal != "" {
		t.Fatalf("chart-check usage = %+v, want offered 2, loaded 1", c)
	}
	if r := u["release"]; r.Offered != 1 || r.Loaded != 0 || r.LastLoad != nil {
		t.Fatalf("release usage = %+v", r)
	}
	if b := u["too-big"]; b.Offered != 0 || b.LastRefusal != "" {
		t.Fatalf("too-big usage = %+v, want never offered and no broker refusal", b)
	}
	if l := u["leaky"]; l.Offered != 0 || l.LastRefusal != skills.RefusedSecret {
		t.Fatalf("leaky usage = %+v, want LastRefusal secret_found", l)
	}

	runs, err := s.SkillLoadRuns(ctx, "smana/maku", "chart-check", 50)
	if err != nil || len(runs) != 1 || runs[0].RunID != "aaaaaaa6" || runs[0].RoomID != room {
		t.Fatalf("SkillLoadRuns = (%+v, %v)", runs, err)
	}

	if _, err := s.ActOnSkill(ctx, SkillStopAction{Repository: "smana/maku", Name: "chart-check", Action: "stop", Actor: "bob", Reason: "wrong target"}); err != nil {
		t.Fatal(err)
	}
	rs, err := s.RoomSkills(ctx, room)
	if err != nil || len(rs) != 2 {
		t.Fatalf("RoomSkills = (%+v, %v)", rs, err)
	}
	var a RoomSkillRun
	for _, r := range rs {
		if r.RunID == "aaaaaaa6" {
			a = r
		}
	}
	if len(a.Loaded) != 1 || a.Loaded[0] != "chart-check" || len(a.StoppedAfterLoad) != 1 || a.Refused["too-big"] != skills.RefusedSkillMD ||
		len(a.Offered) != 2 {
		t.Fatalf("run aaaaaaa6 = %+v", a)
	}

	// updated_at is the stop transaction's start: a load served between that start and the commit
	// carries a later timestamp, and is still a load of a stopped skill.
	if _, err := s.pool.Exec(ctx, `UPDATE skill_stops SET updated_at = updated_at - interval '1 hour' WHERE name = 'chart-check'`); err != nil {
		t.Fatalf("cannot backdate the stop: %v", err)
	}
	rs, err = s.RoomSkills(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.RunID == "aaaaaaa6" && len(r.StoppedAfterLoad) != 1 {
			t.Fatalf("a load newer than the stop's updated_at: StoppedAfterLoad = %v, want chart-check", r.StoppedAfterLoad)
		}
	}
}
