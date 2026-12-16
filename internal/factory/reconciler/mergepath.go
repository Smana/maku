// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
)

// byDesignReasons are the hand-offs no approval merges by design: a person with the ruleset's
// bypass merges them after reading them. A merge of one is by_hand_merged, never a bypass.
var byDesignReasons = map[string]bool{"skill_path": true, skillscan.HoldReason: true, "gate_path": true,
	"upkeep_path": true, "steering_path": true}

// approvedMergedHead: a maintainer's APPROVED review names the merged head.
func approvedMergedHead(rc *config.Repository, pr forge.PR) bool {
	for _, rv := range pr.Reviews {
		if rv.State == "APPROVED" && rv.Commit != "" && rv.Commit == pr.HeadSHA && rc.IsMaintainer(rv.Author) {
			return true
		}
	}
	return false
}

// countMerge counts a merge's outcome and records its path on the Task, the one place both are set.
func (r *Reconciler) countMerge(ctx context.Context, t *v1alpha1.Task, class, outcome string) {
	if ref := t.Status.PullRequest; ref != nil && strings.HasSuffix(outcome, "_merged") {
		ref.MergePath = strings.TrimSuffix(outcome, "_merged")
	}
	record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, outcome) })
}
