// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"context"
	"fmt"
	"slices"
)

// BlockedBy implements the forge's BlockedBy, recorded in Calls as "blocked-by <n>": the ids AddBlockedBy
// took for issue n.
func (f *Fake) BlockedBy(_ context.Context, n int) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("blocked-by %d", n))
	return slices.Clone(f.blockedBy[n]), nil
}

// AddBlockedBy implements the forge's AddBlockedBy: "add-blocked-by <n> <id>" in Calls, then BlockedBy
// has the id. FailBlockedBy's error keeps it out.
func (f *Fake) AddBlockedBy(_ context.Context, n int, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("add-blocked-by %d %d", n, id))
	if f.blockedByErr != nil {
		return f.blockedByErr
	}
	if f.blockedBy == nil {
		f.blockedBy = map[int][]int64{}
	}
	f.blockedBy[n] = append(f.blockedBy[n], id)
	return nil
}

// FailBlockedBy makes every AddBlockedBy fail with err; nil heals it.
func (f *Fake) FailBlockedBy(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockedByErr = err
}
