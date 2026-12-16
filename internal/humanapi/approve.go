// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
)

// approve forwards maku approve's "read it now" to POST /v1/tasks/{task}/approvals as p (D16). The
// approval itself is on GitHub, posted by the developer's own gh.
func (a *Actor) approve(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	if len(act.Head) != 40 || !envelope.ValidCommit(act.Head) {
		return nil, rejectBadAction
	}
	approver, _ := a.Cancels.(TaskApprover)
	if approver == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := approver.ApproveTaskHuman(ctx, room.Name, act.Head, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res == "approve_noted":
		return envelope.Must(map[string]any{"result": res}), ""
	}
	return nil, res
}
