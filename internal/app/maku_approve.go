// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/summary"
)

// How maku approve follows the task after the approval (D16): a summary read every approveEvery,
// for at most approveFollowFor; a task that sits with a person for approveStuckAfter after the
// approval (the gate's one-minute settle and its 30 s poll are inside it) ends the command with its
// reason. Variables so the tests run in milliseconds.
var (
	approveEvery      = 5 * time.Second
	approveFollowFor  = 15 * time.Minute
	approveStuckAfter = 3 * time.Minute
)

// approve runs `maku approve <room>` (D10, D16, D17): it shows the pull request's head and the
// evidence so far, asks, posts the developer's own approval of that exact head through gh, asks the
// factory to read the task now, then follows it until merged or until it says why it cannot merge.
func (r Maku) approve(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("approve", flag.ContinueOnError)
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("approve <room>: %w", errors.Join(err, errors.New("one room")))
	}
	room := pos[0]
	sum, err := r.readSummary(ctx, c, room)
	if err != nil {
		return err
	}
	st := sum.Status
	if st.PR == nil || st.PR.Number <= 0 || len(st.PR.Head) != 40 || !envelope.ValidCommit(st.PR.Head) || st.Repository == "" {
		return errors.New("approve: the room has no pull request with a known head")
	}
	if st.Run != nil && st.Run.Role == "implementer" && st.Run.Outcome == "" {
		return errors.New("approve: the implementer is still running: approve once it has ended")
	}
	head := st.PR.Head
	lines := []string{fmt.Sprintf("PR #%d %s", st.PR.Number, st.PR.URL), "head " + head}
	if st.Run != nil && st.Run.Role == "reviewer" && st.Run.Outcome == "" {
		lines = append(lines, "reviewer still running: approving stops it")
	} else if v := st.LastVerdict; v != nil {
		lines = append(lines, "reviewer: "+v.Verdict)
	}
	if ev := st.Evidence; ev != nil {
		if l := ev.ChecksLine(); l != "" {
			lines = append(lines, "checks: "+l)
		}
	}
	for _, l := range lines {
		if _, err := fmt.Fprintln(r.Out, maku.SafeText(l)); err != nil {
			return err
		}
	}
	ask := r.asker()
	if ask == nil {
		return errors.New("approve: a terminal is required to confirm; nothing was approved")
	}
	ok, err := ask(fmt.Sprintf("Approve head %s of PR #%d? [y/N] ", head[:12], st.PR.Number))
	if err != nil || !ok {
		return errors.Join(err, errors.New("approve: not confirmed; nothing was approved"))
	}
	post := r.Approve
	if post == nil {
		post = maku.GHApprove
	}
	if err := post(ctx, st.Repository, st.PR.Number, head); err != nil {
		return err
	}
	actCtx, cancel := context.WithTimeout(ctx, actTimeout)
	f, err := c.Act(actCtx, room, map[string]any{"kind": "approve", "head": head})
	cancel()
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("approved on GitHub, but the factory was not told: %s", maku.Explain(f.Rejected))
	}
	return r.followApproval(ctx, c, room)
}

// followApproval prints each new phase and reason until the task is merged, ends another way, or
// sits with a person for approveStuckAfter.
func (r Maku) followApproval(ctx context.Context, c maku.Client, room string) error {
	ctx, cancel := context.WithTimeout(ctx, approveFollowFor)
	defer cancel()
	approvedAt, seen := time.Now(), ""
	for {
		sum, err := r.readSummary(ctx, c, room)
		if err != nil {
			return err
		}
		st := sum.Status
		if line := st.Phase + " " + st.ReasonCode; line != seen {
			seen = line
			if _, err := fmt.Fprintln(r.Out, maku.SafeText(st.Phase+": "+st.Reason)); err != nil {
				return err
			}
		}
		switch {
		case st.Phase == factoryv1.PhaseDone && st.ReasonCode == "merged":
			_, err := fmt.Fprintln(r.Out, "merged")
			return err
		case factoryv1.TerminalPhase(st.Phase):
			return fmt.Errorf("not merged: %s (%s)", st.Reason, st.ReasonCode)
		case (st.Phase == factoryv1.PhaseAwaitingHuman || st.Phase == factoryv1.PhaseEscalated) && time.Since(approvedAt) > approveStuckAfter:
			if _, err := fmt.Fprintln(r.Out, maku.SafeText("What to do: "+st.Next)); err != nil {
				return err
			}
			return fmt.Errorf("not merged: %s (%s)", st.Reason, st.ReasonCode)
		}
		timer := time.NewTimer(approveEvery)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("not merged after %s: %s (%s)", approveFollowFor, st.Reason, st.ReasonCode)
		case <-timer.C:
		}
	}
}

// readSummary is the room's summary/v1.
func (r Maku) readSummary(ctx context.Context, c maku.Client, room string) (summary.Summary, error) {
	raw, err := c.Summary(ctx, room, 0)
	if err != nil {
		return summary.Summary{}, err
	}
	var sum summary.Summary
	if err := json.Unmarshal(raw, &sum); err != nil {
		return summary.Summary{}, fmt.Errorf("the broker's answer: %w", err)
	}
	return sum, nil
}
