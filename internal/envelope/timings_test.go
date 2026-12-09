// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"encoding/json"
	"testing"
)

func TestRunTimingsValidate(t *testing.T) {
	for name, c := range map[string]struct {
		in      RunTimings
		wantErr bool
	}{
		"valid subset of phases": {RunTimings{
			Phases:    map[string]int{"boot": 12, "clone": 8, "conversation": 180, "other": 2},
			CheckRuns: 1,
			Steps:     14,
		}, false},
		"all seven phases at bounds": {RunTimings{
			Phases:    map[string]int{"boot": 0, "clone": 1, "install": 2, "conversation": 86400, "checks": 3, "fix": 4, "other": 5},
			CheckRuns: 8,
			Steps:     10000,
		}, false},
		"empty phases rejected":       {RunTimings{}, true},
		"unknown phase rejected":      {RunTimings{Phases: map[string]int{"waiting": 5}}, true},
		"negative phase rejected":     {RunTimings{Phases: map[string]int{"boot": -1}}, true},
		"oversize phase rejected":     {RunTimings{Phases: map[string]int{"boot": 86401}}, true},
		"negative checkRuns rejected": {RunTimings{Phases: map[string]int{"boot": 1}, CheckRuns: -1}, true},
		"oversize checkRuns rejected": {RunTimings{Phases: map[string]int{"boot": 1}, CheckRuns: 9}, true},
		"negative steps rejected":     {RunTimings{Phases: map[string]int{"boot": 1}, Steps: -1}, true},
		"oversize steps rejected":     {RunTimings{Phases: map[string]int{"boot": 1}, Steps: 10001}, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.in.Validate()
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate() = %v, wantErr = %v", err, c.wantErr)
			}
		})
	}
}

func TestMessagePayloadTimingsRoundTrip(t *testing.T) {
	in := MessagePayload{
		Kind:     KindRunTimings,
		Delivery: DeliveryNone,
		Timings:  &RunTimings{Phases: map[string]int{"boot": 5, "conversation": 40}, CheckRuns: 1, Steps: 4},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got MessagePayload
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindRunTimings || got.Timings == nil || got.Timings.Phases["boot"] != 5 || got.Timings.Steps != 4 {
		t.Fatalf("round-trip = %+v", got)
	}
}
