// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/roomview"
)

// maxPresses bounds how often startProject asks for more: each press files one issue at least, and a plan has 20.
const maxPresses = 60

// startProject starts a plan whose issues go into a project (checked.Approval). It shows the plan by step, asks once,
// and has Maku file the issues, link them and start them: the developer's gh is not used, and each press of the
// broker's start goes on where the last one ended.
func (r Maku) startProject(ctx context.Context, c maku.Client, planID string, checked maku.HandoffCheckResponse) error {
	plan := *checked.Approval
	base := strings.TrimRight(c.URL, "/")
	o := roomview.Options{Format: textFormat(r.Out), Now: time.Now(), Rooms: base}
	if err := roomview.ProjectPlan(r.Out, plan, base+"/plans/"+planID, o); err != nil {
		return err
	}
	if tip := maku.HandoffTip(checked); tip != "" {
		_, _ = fmt.Fprintln(r.Out, tip)
	}
	switch {
	case plan.Started:
		_, err := fmt.Fprintf(r.Out, "This plan is filed and started already: %s/projects/%s\n", base, maku.SafeText(plan.Project.ID))
		return err
	case plan.Label == "":
		return errors.New("start: you may start none of these tasks, so nothing was filed")
	}
	if ok, err := r.confirmStart(maku.SafeText(plan.Label) + "? [y/N] "); err != nil || !ok {
		return err
	}
	again := "(run maku start --plan " + planID + " to go on)"
	for range maxPresses {
		got, err := c.HandoffStart(ctx, planID, maku.HandoffStartRequest{Hash: checked.Hash})
		switch {
		case err != nil:
			return fmt.Errorf("start: %w %s", err, again)
		case got.More:
			_, _ = fmt.Fprintln(r.Out, maku.SafeText(got.Text))
			continue
		case got.Project == nil || got.Project.ID == "":
			return errors.New("start: the broker names no project " + again)
		}
		return roomview.ProjectStarted(r.Out, plan, base+"/projects/"+got.Project.ID, o)
	}
	return errors.New("start: Maku still files this plan " + again)
}
