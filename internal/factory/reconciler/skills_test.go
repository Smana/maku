// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/skillpin"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillReader struct {
	pin   skills.Pin
	err   error
	roles []string
}

func (f *fakeSkillReader) Pin(_ context.Context, _, role string) (skills.Pin, error) {
	f.roles = append(f.roles, role)
	return f.pin, f.err
}

type fakeSkillPins struct {
	got []rooms.SkillPinRequest
	res rooms.SkillPinResult
	err error
}

func (f *fakeSkillPins) PinSkills(_ context.Context, in rooms.SkillPinRequest) (rooms.SkillPinResult, error) {
	f.got = append(f.got, in)
	return f.res, f.err
}

func TestPinSkills(t *testing.T) {
	commit := strings.Repeat("a", 40)
	pinned := skills.Pin{Commit: commit, Outcome: skills.OutcomePinned}
	for _, tc := range []struct {
		name       string
		role, pers string
		reader     *fakeSkillReader
		pins       *fakeSkillPins
		wantCommit string
		wantPosted string // the outcome posted, "" for none
		wantMetric string
	}{
		{"offered", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: "pinned", Offered: []string{"a"}}}, commit, "pinned", "skill_read pinned"},
		{"nothing marked", "reviewer", "reviewer", &fakeSkillReader{pin: skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty}},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: "empty"}}, "", "empty", "skill_read empty"},
		{"GitHub fails: posted unavailable, run starts", "tester", "tester", &fakeSkillReader{err: errors.New("502")},
			&fakeSkillPins{res: rooms.SkillPinResult{Outcome: "unavailable"}}, "", "unavailable", "skill_read unavailable"},
		{"a truncated listing: posted unavailable", "implementer", "implementer", &fakeSkillReader{err: skillpin.ErrTruncated},
			&fakeSkillPins{res: rooms.SkillPinResult{Outcome: "unavailable"}}, "", "unavailable", "skill_read unavailable"},
		{"the broker fails: no annotation", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{err: errors.New("503")}, "", "pinned", "skill_read pinned"},
		{"the broker keeps an earlier pin", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: strings.Repeat("b", 40), Outcome: "pinned", Offered: []string{"a"}}}, strings.Repeat("b", 40), "pinned", "skill_read pinned"},
		{"the broker answers pinned with nothing offered", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: "pinned"}}, "", "pinned", "skill_read pinned"},
		{"the broker answers a commit that is not a sha", "implementer", "implementer", &fakeSkillReader{pin: pinned},
			&fakeSkillPins{res: rooms.SkillPinResult{Commit: "main", Outcome: "pinned", Offered: []string{"a"}}}, "", "pinned", "skill_read pinned"},
		{"a scoper never reads", "triager", "scoper", &fakeSkillReader{pin: pinned}, &fakeSkillPins{}, "", "", ""},
		{"a judge never reads", "reviewer", "judge", &fakeSkillReader{pin: pinned}, &fakeSkillPins{}, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, "fix it")
			tk.Status.RoomRef = "3buqdlot"
			g := newRig(t, tk)
			g.r.Skills, g.r.SkillPins = tc.reader, tc.pins
			s := runs.Spec{RunID: rid(0), Role: tc.role, Persona: tc.pers, Repository: tk.Spec.Repository}
			g.r.pinSkills(t.Context(), tk, &s)
			if s.SkillsCommit != tc.wantCommit {
				t.Fatalf("SkillsCommit %q, want %q", s.SkillsCommit, tc.wantCommit)
			}
			switch {
			case tc.wantPosted == "" && len(tc.pins.got) != 0:
				t.Fatalf("posted %+v", tc.pins.got)
			case tc.wantPosted != "" && (len(tc.pins.got) != 1 || tc.pins.got[0].Pin.Outcome != tc.wantPosted || tc.pins.got[0].RunID != rid(0) || tc.pins.got[0].RoomID != "3buqdlot"):
				t.Fatalf("posted %+v, want outcome %s", tc.pins.got, tc.wantPosted)
			}
			if tc.wantPosted == "unavailable" && (tc.pins.got[0].Pin.Commit != "" || len(tc.pins.got[0].Pin.Entries) != 0) {
				t.Fatalf("an unavailable pin is not bare: %+v", tc.pins.got[0].Pin)
			}
			if tc.wantMetric != "" && !slices.Contains(g.metrics.recorded, tc.wantMetric) {
				t.Fatalf("metric %q not recorded: %q", tc.wantMetric, g.metrics.recorded)
			}
			if tc.wantMetric == "" && len(tc.reader.roles) != 0 {
				t.Fatalf("read for %v", tc.reader.roles)
			}
		})
	}
	t.Run("off when unwired", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		g := newRig(t, tk)
		s := runs.Spec{RunID: rid(0), Role: "implementer"}
		g.r.pinSkills(t.Context(), tk, &s)
		if s.SkillsCommit != "" {
			t.Fatal("pinned without a reader")
		}
	})
	t.Run("a slow read is bounded", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		tk.Status.RoomRef = "3buqdlot"
		g := newRig(t, tk)
		pins := &fakeSkillPins{}
		g.r.Skills, g.r.SkillPins = deadlineReader{}, pins
		s := runs.Spec{RunID: rid(0), Role: "implementer"}
		g.r.pinSkills(t.Context(), tk, &s)
		if s.SkillsCommit != "" || len(pins.got) != 1 || pins.got[0].Pin.Outcome != skills.OutcomeUnavailable {
			t.Fatalf("%q %+v", s.SkillsCommit, pins.got)
		}
	})
}

// deadlineReader fails as a read does when its context ends, and checks one was set.
type deadlineReader struct{}

func (deadlineReader) Pin(ctx context.Context, _, _ string) (skills.Pin, error) {
	if _, ok := ctx.Deadline(); !ok {
		return skills.Pin{}, errors.New("no deadline")
	}
	return skills.Pin{}, context.DeadlineExceeded
}

// A task's first implementer claim carries the commit its skills were pinned at.
func TestStartRunPinsSkills(t *testing.T) {
	commit := strings.Repeat("a", 40)
	g := newRig(t, issueTask("3buqdlot", 7, "# Fix the link"))
	g.f.SetIssue(forge.Issue{Number: 7, Author: "smana", Association: "OWNER"})
	pins := &fakeSkillPins{res: rooms.SkillPinResult{Commit: commit, Outcome: skills.OutcomePinned, Offered: []string{"go-tests"}}}
	g.r.Skills, g.r.SkillPins = &fakeSkillReader{pin: skills.Pin{Commit: commit, Outcome: skills.OutcomePinned}}, pins
	got := g.reconcile(t, "3buqdlot", 3)
	if got.Status.Phase != v1alpha1.PhaseImplementing || g.runs.specs[rid(0)].SkillsCommit != commit {
		t.Fatalf("%s %+v", got.Status.Phase, g.runs.specs[rid(0)])
	}
	if len(pins.got) == 0 || pins.got[0].RunID != rid(0) || pins.got[0].Role != "implementer" || pins.got[0].RoomID != got.Status.RoomRef {
		t.Fatalf("posted %+v", pins.got)
	}
}
