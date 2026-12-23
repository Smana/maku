// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"testing"
	"time"
)

// CS6: the rule is pure, so the evidence decides a wrong call as the breaker does; and a restore by
// a merger that is the factory App does not move the report's time.
func TestARestoreKeepsTheReportsTime(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ev := func(actor string, after time.Duration, removed bool) LabelEvent {
		return LabelEvent{Actor: actor, At: t0.Add(after), Removed: removed}
	}
	at, _, ok, err := WrongStands([]LabelEvent{ev("smana", 0, false), ev("mallory", time.Minute, true), ev("maku", time.Hour, false)},
		func(by string) (bool, error) { return by != "mallory", nil }, "maku", t0.Add(48*time.Hour))
	if err != nil || !ok || !at.Equal(t0) {
		t.Fatal(at, ok, err)
	}
}

// CS6: a report a maintainer renews takes the new date.
func TestARenewedReportTakesTheNewDate(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ev := func(actor string, after time.Duration, removed bool) LabelEvent {
		return LabelEvent{Actor: actor, At: t0.Add(after), Removed: removed}
	}
	at, _, ok, err := WrongStands([]LabelEvent{ev("smana", 0, false), ev("mallory", time.Minute, true), ev("smana", time.Hour, false)},
		func(by string) (bool, error) { return by != "mallory", nil }, "maku", t0.Add(48*time.Hour))
	if err != nil || !ok || !at.Equal(t0.Add(time.Hour)) {
		t.Fatal(at, ok, err)
	}
}
