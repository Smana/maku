// SPDX-License-Identifier: Apache-2.0

package config

import (
	"math"
	"strings"
	"testing"
)

func TestResolveRoutineOnTriggers(t *testing.T) {
	rt := RoutineSpec{
		DefaultPrompt: "Investigate and fix.",
		Probe:         ProbeSpec{Kind: ProbeNone},
	}
	rc := &Repository{Name: "Smana/maku"}
	minConf := 0.7
	negConf := -0.1
	overConf := 1.2
	nanConf := math.NaN()

	cases := []struct {
		name       string
		binding    RoutineBinding
		wantReason string
		wantSub    string
		check      func(t *testing.T, rr ResolvedRoutine)
	}{
		{
			name: "defaultBranchRed without cron accepted",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On: []RoutineTrigger{
					{DefaultBranchRed: &DefaultBranchRedTrigger{Checks: []string{"check"}, Consecutive: 2}},
				},
			},
			check: func(t *testing.T, rr ResolvedRoutine) {
				if rr.Cron != "" {
					t.Fatalf("expected empty cron, got %q", rr.Cron)
				}
				if len(rr.On) != 1 || rr.On[0].DefaultBranchRed == nil {
					t.Fatalf("expected defaultBranchRed trigger, got %+v", rr.On)
				}
				if rr.On[0].DefaultBranchRed.Consecutive != 2 {
					t.Fatalf("consecutive = %d, want 2", rr.On[0].DefaultBranchRed.Consecutive)
				}
			},
		},
		{
			name: "defaultBranchRed defaults consecutive to 1",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModePR,
				On:   []RoutineTrigger{{DefaultBranchRed: &DefaultBranchRedTrigger{}}},
			},
			check: func(t *testing.T, rr ResolvedRoutine) {
				if rr.On[0].DefaultBranchRed.Consecutive != 1 {
					t.Fatalf("consecutive = %d, want 1", rr.On[0].DefaultBranchRed.Consecutive)
				}
			},
		},
		{
			name: "runlore trigger with cron accepted",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				Cron: "0 4 * * 1",
				On: []RoutineTrigger{
					{RunLore: &RunLoreTrigger{Alerts: []string{`^KubePodCrashLooping$`, `^Flux.*NotReady$`}, MinConfidence: &minConf}},
				},
			},
			check: func(t *testing.T, rr ResolvedRoutine) {
				if rr.Cron != "0 4 * * 1" || len(rr.On) != 1 || rr.On[0].RunLore == nil {
					t.Fatalf("unexpected resolved routine: %+v", rr)
				}
				if rr.On[0].RunLore.MinConfidence == nil || *rr.On[0].RunLore.MinConfidence != 0.7 {
					t.Fatalf("minConfidence = %v, want 0.7", rr.On[0].RunLore.MinConfidence)
				}
			},
		},
		{
			name: "neither cron nor on refused for non-disabled",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
			},
			wantReason: ReasonMissingParameter,
			wantSub:    "cron or on is required",
		},
		{
			name: "neither cron nor on allowed for disabled",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDisabled,
			},
		},
		{
			name: "more than 4 on entries refused",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On: []RoutineTrigger{
					{DefaultBranchRed: &DefaultBranchRedTrigger{}},
					{DefaultBranchRed: &DefaultBranchRedTrigger{}},
					{DefaultBranchRed: &DefaultBranchRedTrigger{}},
					{DefaultBranchRed: &DefaultBranchRedTrigger{}},
					{DefaultBranchRed: &DefaultBranchRedTrigger{}},
				},
			},
			wantReason: ReasonInvalid,
			wantSub:    "at most 4",
		},
		{
			name: "empty trigger entry refused",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On:   []RoutineTrigger{{}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "exactly one trigger kind",
		},
		{
			name: "both trigger kinds in one entry refused",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On: []RoutineTrigger{{
					DefaultBranchRed: &DefaultBranchRedTrigger{},
					RunLore:          &RunLoreTrigger{Alerts: []string{"^Foo$"}},
				}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "exactly one trigger kind",
		},
		{
			name: "defaultBranchRed consecutive over 3 refused",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On:   []RoutineTrigger{{DefaultBranchRed: &DefaultBranchRedTrigger{Consecutive: 4}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "consecutive must be 1..3",
		},
		{
			name: "defaultBranchRed duplicate check refused",
			binding: RoutineBinding{
				Name: "main-red",
				Mode: RoutineModeDraft,
				On:   []RoutineTrigger{{DefaultBranchRed: &DefaultBranchRedTrigger{Checks: []string{"ci", "ci"}}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "listed twice",
		},
		{
			name: "runlore empty alerts refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On:   []RoutineTrigger{{RunLore: &RunLoreTrigger{}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "alerts must have 1..8",
		},
		{
			name: "runlore too many alerts refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On: []RoutineTrigger{{RunLore: &RunLoreTrigger{
					Alerts: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"},
				}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "alerts must have 1..8",
		},
		{
			name: "runlore invalid regex refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On:   []RoutineTrigger{{RunLore: &RunLoreTrigger{Alerts: []string{"[unclosed"}}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "not a valid RE2",
		},
		{
			name: "runlore negative minConfidence refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On:   []RoutineTrigger{{RunLore: &RunLoreTrigger{Alerts: []string{"^Foo$"}, MinConfidence: &negConf}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "minConfidence must be 0..1",
		},
		{
			name: "runlore minConfidence above 1 refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On:   []RoutineTrigger{{RunLore: &RunLoreTrigger{Alerts: []string{"^Foo$"}, MinConfidence: &overConf}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "minConfidence must be 0..1",
		},
		{
			name: "runlore NaN minConfidence refused",
			binding: RoutineBinding{
				Name: "alert-triage",
				Mode: RoutineModePropose,
				On:   []RoutineTrigger{{RunLore: &RunLoreTrigger{Alerts: []string{"^Foo$"}, MinConfidence: &nanConf}}},
			},
			wantReason: ReasonInvalid,
			wantSub:    "minConfidence must be 0..1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr, reason, err := ResolveRoutine(tc.binding.Name, rt, tc.binding, rc, nil)
			if tc.wantReason != "" {
				if reason != tc.wantReason {
					t.Fatalf("reason = %q (err=%v), want %q", reason, err, tc.wantReason)
				}
				if tc.wantSub != "" && (err == nil || !strings.Contains(err.Error(), tc.wantSub)) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantSub)
				}
				return
			}
			if reason != "" || err != nil {
				t.Fatalf("unexpected refusal: reason=%q err=%v", reason, err)
			}
			if tc.check != nil {
				tc.check(t, rr)
			}
		})
	}
}
