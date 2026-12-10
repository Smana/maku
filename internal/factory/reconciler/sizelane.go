// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/issuebody"
	"github.com/Smana/maku/internal/factory/triage"
)

const (
	sizeOutcomeHeld    = "held"
	sizeOutcomeOutgrew = "outgrew"
	sizeOutcomeFits    = "fits"
	sizeOutcomeExceeds = "exceeds"
)

// recordSizeDecision ensures Classification.Size is populated when workflow.small.mode is not off
// and counts the triage verdict once (D4, D6).
func (r *Reconciler) recordSizeDecision(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pin triage.Pin) {
	if t.Status.Classification == nil {
		return
	}
	rc := r.repo(cfg, t)
	mode := rc.SmallMode()
	if mode == config.SmallModeOff {
		t.Status.Classification.Size = nil
		return
	}
	if t.Status.Classification.Size == nil {
		v := triage.SizeRule(cfg, rc, t, pin)
		t.Status.Classification.Size = &v1alpha1.SizeVerdict{
			Mode:   mode,
			Small:  v.Small,
			Reason: v.Reason,
		}
	}
	sz := t.Status.Classification.Size
	record(ctx, func(ctx context.Context) { r.Metrics.SizeLaneDecision(ctx, sz.Mode, sz.Reason) })
}

// checkSizeDiff evaluates a small-verdict task's first PR diff against workflow.small.maxLines
// and its declared ## Files, latching Classification.Size.DiffOutcome and counting held or outgrew
// once per task (D5, D6). In Slice 2 this records shadow/live outcomes without mutating the template.
func (r *Reconciler) checkSizeDiff(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	if t.Status.Classification == nil || t.Status.Classification.Size == nil {
		return nil
	}
	sz := t.Status.Classification.Size
	if !sz.Small || sz.DiffOutcome != "" {
		return nil
	}
	if t.Status.PullRequest == nil {
		return nil
	}
	// The merger App is the repository's, bound on ctx (v2 D8): r.Merger may be nil.
	m := r.merger(ctx)
	if m == nil {
		return nil
	}
	head := t.Status.PullRequest.HeadSHA
	if head == "" {
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return err
		}
		head = pr.HeadSHA
	}
	if head == "" {
		return nil
	}
	diff, err := m.Diff(ctx, "main", head)
	if errors.Is(err, forge.ErrNoMerger) {
		return nil
	}
	if err != nil {
		return err
	}
	declared := issuebody.ProposalPaths(t.Spec.Text)
	maxLines := r.repo(cfg, t).SmallMaxLines()
	res := sizeDiffResult(diff, declared, maxLines)
	sz.DiffOutcome = res
	record(ctx, func(ctx context.Context) { r.Metrics.SizeLaneOutcome(ctx, sz.Mode, "diff", res) })
	return nil
}

func sizeDiffResult(diff forge.Diff, declared []string, maxLines int) string {
	total := 0
	for _, f := range diff.Files {
		total += f.Additions + f.Deletions
		if f.Path != "" && !slices.Contains(declared, f.Path) {
			return sizeOutcomeOutgrew
		}
		if f.Previous != "" && !slices.Contains(declared, f.Previous) {
			return sizeOutcomeOutgrew
		}
	}
	if total > maxLines {
		return sizeOutcomeOutgrew
	}
	return sizeOutcomeHeld
}

// recordSizeBudgetOutcome compares each implementer run's tokens and duration against cfg.Tiers["light"]
// at task end, latching Classification.Size.BudgetOutcome and counting fits or exceeds once (D6).
func (r *Reconciler) recordSizeBudgetOutcome(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) {
	if t.Status.Classification == nil || t.Status.Classification.Size == nil {
		return
	}
	sz := t.Status.Classification.Size
	if !sz.Small || sz.BudgetOutcome != "" {
		return
	}
	light, ok := cfg.Tiers["light"]
	if !ok {
		return
	}
	res := sizeBudgetResult(t.Status.Runs, light)
	if res == "" {
		return
	}
	sz.BudgetOutcome = res
	record(ctx, func(ctx context.Context) { r.Metrics.SizeLaneOutcome(ctx, sz.Mode, "budget", res) })
}

func sizeBudgetResult(runs []v1alpha1.RunRecord, light config.Tier) string {
	implementers := 0
	for _, run := range runs {
		if run.Role != "implementer" {
			continue
		}
		implementers++
		if light.RunTokens > 0 && run.Tokens > light.RunTokens {
			return sizeOutcomeExceeds
		}
		if light.RunMinutes > 0 && run.Started != nil && run.Finished != nil {
			if run.Finished.Sub(run.Started.Time) > time.Duration(light.RunMinutes)*time.Minute {
				return sizeOutcomeExceeds
			}
		}
	}
	if implementers == 0 {
		return ""
	}
	return sizeOutcomeFits
}
