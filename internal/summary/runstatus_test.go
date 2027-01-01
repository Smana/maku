// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
)

type statusCase struct {
	Name string `json:"name"`
	In   struct {
		State, Phase string
		ReasonCode   string `json:"reasonCode"`
		RunRole      string `json:"runRole"`
		RunStartedAt string `json:"runStartedAt"`
		RunPresent   bool   `json:"runPresent"`
		PR, Issue    int
		Mine, Others int
		MergedByHand bool `json:"mergedByHand"`
		Step         *Step
		Now          string
		WaitsFor     *envelope.WaitsForFact `json:"waitsFor"`
	} `json:"in"`
	Want RunStatus `json:"want"`
}

// The cases are shared with the page (web/test/run-status.test.ts): both sides say the same words.
func TestStatusLineCases(t *testing.T) {
	raw, err := os.ReadFile("runstatus_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []statusCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			in := StatusIn{State: c.In.State, Phase: c.In.Phase, ReasonCode: c.In.ReasonCode, RunRole: c.In.RunRole,
				RunPresent: c.In.RunPresent, PR: c.In.PR, Issue: c.In.Issue, Mine: c.In.Mine, Others: c.In.Others, Step: c.In.Step, MergedByHand: c.In.MergedByHand, WaitsFor: c.In.WaitsFor}
			in.RunStart, _ = time.Parse(time.RFC3339, c.In.RunStartedAt)
			in.Now, _ = time.Parse(time.RFC3339, c.In.Now)
			if got := StatusLine(in); got != c.Want {
				t.Errorf("got %#v, want %#v", got, c.Want)
			}
		})
	}
}

func TestStatusOfReadsTheSummary(t *testing.T) {
	var s Summary
	s.Status.Phase = "Implementing"
	run := envelope.RunFact{ID: "r1", Role: "implementer", StartedAt: time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)}
	s.Status.Run = &run
	s.NeedsYou = []Need{{Kind: "approval"}}
	if got := StatusOf(s, time.Now()); got.Kind != KindWaitingYou {
		t.Errorf("an approval for the viewer leads: %+v", got)
	}
	s.NeedsYou = nil
	if got := StatusOf(s, run.StartedAt.Add(4*time.Minute)); got.Words != "Running — implementer, 4 min" {
		t.Errorf("the coarse state is read from the phase: %+v", got)
	}
}

// #942: a person merged when the login is no App's and the factory names no ground of its own.
func TestMergedByHand(t *testing.T) {
	for name, c := range map[string]struct {
		by, how string
		want    bool
	}{
		"a maintainer":                 {"ada", "", true},
		"the factory's merger":         {"maku[bot]", "class", false},
		"the merger, on an approval":   {"maku[bot]", "approved", false},
		"another App":                  {"renovate[bot]", "", false},
		"not known, or not merged":     {"", "", false},
		"a login beside Maku's ground": {"ada", "approved", false},
	} {
		f := &envelope.TaskFacts{Phase: "Done", PR: &envelope.PRFact{Number: 7, MergedBy: c.by}}
		if c.how != "" {
			f.Policy = &envelope.PolicyFact{MergedHow: c.how}
		}
		if got := MergedByHand(f); got != c.want {
			t.Errorf("%s: %t, want %t", name, got, c.want)
		}
		v := View(State{Facts: f, Pending: map[string]Approval{}}, "r", "u", policy.Subject{}, GitHubStanding{}, 0, time.Now())
		v.Status.State = StateDone
		if got := StatusOf(v, time.Now()).Words == "Done — merged by hand"; got != c.want {
			t.Errorf("%s: the summary's status line: %q", name, StatusOf(v, time.Now()).Words)
		}
	}
	if MergedByHand(nil) || MergedByHand(&envelope.TaskFacts{}) {
		t.Error("no pull request was merged by hand")
	}
}

// The summary carries the factory's raw reason code beside its prose, so the status line reads the
// code on every surface: the page, maku status and the room list.
func TestViewCarriesTheReasonCode(t *testing.T) {
	st := State{Facts: &envelope.TaskFacts{Phase: "Rejected", Reason: "ci_red"}, Pending: map[string]Approval{}}
	v := View(st, "r", "u", policy.Subject{}, GitHubStanding{}, 0, time.Now())
	if v.Status.ReasonCode != "ci_red" {
		t.Fatalf("reasonCode = %q", v.Status.ReasonCode)
	}
	v.Status.State = StateFailed
	if got := StatusOf(v, time.Now()); got.Words != "Failed — CI stayed red" {
		t.Fatalf("StatusOf reads the code: %+v", got)
	}
}

func TestClosedLineSaysWhoStoppedItAndWhy(t *testing.T) {
	for _, c := range []struct {
		name string
		in   StatusIn
		by   string
		want RunStatus
	}{
		{"a person, out of budget", StatusIn{State: StateStopped, Phase: "Closed", ReasonCode: "budget-task"}, "ada", RunStatus{KindStopped, "■", "Stopped by @ada, budget spent"}},
		{"a person, no reason known", StatusIn{State: StateStopped, Phase: "Closed", ReasonCode: "free text"}, "ada", RunStatus{KindStopped, "■", "Stopped by @ada"}},
		{"nobody named, cancelled", StatusIn{State: StateStopped, Phase: "Closed", ReasonCode: "cancelled"}, "", RunStatus{KindStopped, "■", "Stopped — cancelled"}},
		{"nobody named, CI red", StatusIn{State: StateStopped, Phase: "Closed", ReasonCode: "ci_red"}, "", RunStatus{KindStopped, "■", "Stopped — CI stayed red"}},
		{"nothing known", StatusIn{State: StateStopped, Phase: "Closed"}, "", RunStatus{KindStopped, "■", "Stopped"}},
		{"done is the status line's, whoever closed the room", StatusIn{State: StateDone, Phase: "Done", PR: 7}, "ada", RunStatus{KindDone, "✓", "Done — merged"}},
		{"failed too", StatusIn{State: StateFailed, Phase: "Rejected", ReasonCode: "ci_red"}, "ada", RunStatus{KindFailed, "✗", "Failed — CI stayed red"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ClosedLine(c.in, c.by); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
