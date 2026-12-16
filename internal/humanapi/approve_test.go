// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"testing"
)

type fakeApprovals struct {
	fakeCancels
	heads []string
}

func (f *fakeApprovals) ApproveTaskHuman(_ context.Context, task, head, token string) (string, error) {
	f.heads = append(f.heads, task+" "+head+" "+token)
	return f.result, f.err
}

// D16: a room member's approve is forwarded with their own token and the head they read; the
// factory decides whether they may.
func TestTheApproveActIsForwarded(t *testing.T) {
	head := "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	a, _, _ := fixture("system:factory")
	fa := &fakeApprovals{fakeCancels: fakeCancels{result: "approve_noted"}}
	a.Cancels = fa
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: head}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if len(fa.heads) != 1 || fa.heads[0] != "3kq7x2ma "+head+" tok-human:own" {
		t.Fatalf("calls %v", fa.heads)
	}
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: "abc"}); f.Rejected != rejectBadAction {
		t.Fatalf("a short head: %+v", f)
	}
	fa.result = "not_maintainer"
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: head}); f.Rejected != "not_maintainer" {
		t.Fatalf("the factory's refusal: %+v", f)
	}
}
