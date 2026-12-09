// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"errors"
	"fmt"
	"slices"
)

// KindRunTimings is a harness-reported numeric summary of where a run's wall-clock went.
// No text field exists; only the factory reads it from the run it started.
const KindRunTimings MessageKind = "run_timings"

// Bounds on a RunTimings payload.
const (
	MaxPhaseSeconds = 86400
	MaxCheckRuns    = 8
	MaxTimingSteps  = 10000
)

// TimingPhases is the closed list of harness phase names.
func TimingPhases() []string {
	return []string{"boot", "clone", "install", "conversation", "checks", "fix", "other"}
}

// RunTimings is the numeric-only timings summary published by the harness as a run ends.
type RunTimings struct {
	Phases    map[string]int `json:"phases"`
	CheckRuns int            `json:"checkRuns,omitempty"`
	Steps     int            `json:"steps,omitempty"`
}

// Validate refuses unknown phases, empty phase maps, or out-of-range counts.
func (t RunTimings) Validate() error {
	if len(t.Phases) == 0 {
		return errors.New("timings phases must not be empty")
	}
	allowed := TimingPhases()
	for k, v := range t.Phases {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown timings phase %q", k)
		}
		if v < 0 || v > MaxPhaseSeconds {
			return fmt.Errorf("timings phase %q = %d out of range [0,%d]", k, v, MaxPhaseSeconds)
		}
	}
	if t.CheckRuns < 0 || t.CheckRuns > MaxCheckRuns {
		return fmt.Errorf("timings checkRuns = %d out of range [0,%d]", t.CheckRuns, MaxCheckRuns)
	}
	if t.Steps < 0 || t.Steps > MaxTimingSteps {
		return fmt.Errorf("timings steps = %d out of range [0,%d]", t.Steps, MaxTimingSteps)
	}
	return nil
}
