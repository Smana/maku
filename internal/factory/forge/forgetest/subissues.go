// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
)

// SetSubIssues sets the direct sub-issues SubIssues returns for issue parent.
func (f *Fake) SetSubIssues(parent int, subs ...forge.SubIssue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subIssues == nil {
		f.subIssues = map[int][]forge.SubIssue{}
	}
	f.subIssues[parent] = slices.Clone(subs)
}

// SubIssues implements the forge's SubIssues, recorded in Calls as "sub-issues <n>": what
// SetSubIssues stored, none for an issue it was never given, or FailSubIssueLists' error.
func (f *Fake) SubIssues(_ context.Context, n int) ([]forge.SubIssue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("sub-issues %d", n))
	if f.subListErr != nil {
		return nil, f.subListErr
	}
	return slices.Clone(f.subIssues[n]), nil
}

// FailSubIssueLists makes every SubIssues fail with err; nil heals it.
func (f *Fake) FailSubIssueLists(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subListErr = err
}

// SetBlockers sets what Blockers returns for the issue whose node id is id.
func (f *Fake) SetBlockers(id string, by ...forge.Blocker) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blockers == nil {
		f.blockers = map[string][]forge.Blocker{}
	}
	f.blockers[id] = slices.Clone(by)
}

// Blockers implements the forge's Blockers, recorded in Calls as "blockers <id> <id>...": what
// SetBlockers stored for each id, or FailBlockers' error.
func (f *Fake) Blockers(_ context.Context, ids []string) (map[string][]forge.Blocker, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "blockers "+strings.Join(ids, " "))
	if f.blockersErr != nil {
		return nil, f.blockersErr
	}
	out := map[string][]forge.Blocker{}
	for _, id := range ids {
		if by := f.blockers[id]; len(by) > 0 {
			out[id] = slices.Clone(by)
		}
	}
	return out, nil
}

// FailBlockers makes every Blockers fail with err; nil heals it.
func (f *Fake) FailBlockers(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockersErr = err
}

// SetLinkedPRs sets the pull requests LinkedPullRequests returns for issue n.
func (f *Fake) SetLinkedPRs(n int, prs ...forge.LinkedPR) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked == nil {
		f.linked = map[int][]forge.LinkedPR{}
	}
	f.linked[n] = slices.Clone(prs)
}

// LinkedPullRequests implements the forge's LinkedPullRequests, recorded in Calls as
// "linked-prs <n>": what SetLinkedPRs stored, or FailLinkedPRs' error.
func (f *Fake) LinkedPullRequests(_ context.Context, n int) ([]forge.LinkedPR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("linked-prs %d", n))
	if f.linkedErr != nil {
		return nil, f.linkedErr
	}
	return slices.Clone(f.linked[n]), nil
}

// FailLinkedPRs makes every LinkedPullRequests fail with err; nil heals it.
func (f *Fake) FailLinkedPRs(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linkedErr = err
}

// FailLabeled makes every Labeled fail with err; nil heals it.
func (f *Fake) FailLabeled(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labeledErr = err
}
