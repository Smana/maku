// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"strings"
	"time"
)

// LabelWrong is a maintainer's report that a merge was wrong (CS6).
const LabelWrong = "factory/wrong"

// WrongRemovalEnds is how long any removal of factory/wrong stands before it ends the call, whoever
// made it: an old report never comes back under a later label.
const WrongRemovalEnds = 2 * time.Hour

// WrongStands reports whether a pull request's factory/wrong counts (CS6), and since when. history is
// the label's additions and removals, oldest first. An addition by somebody trusted makes the call, or
// renews it with its own time; the factory's own, which only puts the label back, keeps the call's.
// It ends on a removal by somebody trusted or by the factory, or by
// anybody when no addition followed within WrongRemovalEnds, up to now. Anybody else's events change
// nothing. takenBack is the newest removal that ended it.
func WrongStands(history []LabelEvent, trusted func(string) (bool, error), factory string, now time.Time,
) (at, takenBack time.Time, ok bool, err error) {
	for i, e := range history {
		counts := false
		if e.Removed {
			until := now
			for _, next := range history[i+1:] {
				if !next.Removed {
					until = next.At
					break
				}
			}
			counts = strings.EqualFold(e.Actor, factory) || until.Sub(e.At) >= WrongRemovalEnds
		}
		if !counts {
			if counts, err = trusted(e.Actor); err != nil {
				return time.Time{}, time.Time{}, false, err
			}
		}
		switch {
		case !counts:
		case e.Removed:
			at, ok, takenBack = time.Time{}, false, e.At
		case !ok || !strings.EqualFold(e.Actor, factory):
			at, ok = e.At, true
		}
	}
	return at, takenBack, ok, nil
}
