// SPDX-License-Identifier: Apache-2.0

package stages

import (
	"math"
	"slices"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// minMedian is the fewest merged tasks a workflow's typical cost or time comes from, as in the public record.
const minMedian = 10

// stint is a task's time in one workflow. A task that steps up has two.
type stint struct {
	task *v1alpha1.Task
	ran  time.Time // its first run there, zero when there is none
	left bool      // the task stepped up from there
}

// Results is how each workflow of cfg has done (WP2), over the tasks given: those of the repositories a person can read.
func Results(cfg *config.Config, tasks []v1alpha1.Task) map[string]offer.Results {
	stints, parts := map[string][]stint{}, map[string][]*v1alpha1.Task{}
	for i := range tasks {
		t := &tasks[i]
		switch p := t.Status.Profile; {
		case t.Spec.Parent != nil:
			parts[t.Spec.Parent.Task] = append(parts[t.Spec.Parent.Task], t)
		case p == nil, cfg.Investigates(t.Spec.Template), cfg.ReviewsOnly(t.Spec.Template): // it changes nothing
		case !steppedUp(t):
			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, 0)})
		default:
			stints[p.StepUp.From] = append(stints[p.StepUp.From], stint{task: t, ran: startOf(t, 0), left: true})
			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, int(t.Status.RunsBeforeStep))})
		}
	}
	out := map[string]offer.Results{}
	for _, name := range cfg.WorkflowNames() {
		out[name] = offer.Results{Figures: figuresOf(stints[name], parts)}
	}
	return out
}

// steppedUp is whether t left a workflow for its next one. A step that waits for a maintainer left nothing.
func steppedUp(t *v1alpha1.Task) bool {
	up := t.Status.Profile.StepUp
	return up != nil && up.Mode != "offered"
}

// startOf is when t's run i started, zero when it has none.
func startOf(t *v1alpha1.Task, i int) time.Time {
	if i >= len(t.Status.Runs) || t.Status.Runs[i].Started == nil {
		return time.Time{}
	}
	return t.Status.Runs[i].Started.Time
}

// figuresOf counts stints, all of one workflow. parts are the parts of each split task, by its name.
func figuresOf(stints []stint, parts map[string][]*v1alpha1.Task) offer.Figures {
	var f offer.Figures
	var usd, minutes []float64
	for _, s := range stints {
		switch {
		case s.ran.IsZero():
		case s.left:
			to := s.task.Status.Profile.StepUp.To
			if f.SteppedUp++; f.SteppedUp > 1 && to != f.SteppedUpTo {
				to = ""
			}
			f.SteppedUpTo = to
		case v1alpha1.TerminalPhase(s.task.Status.Phase):
			f.Tasks++
			if steppedUp(s.task) {
				f.SteppedIn++
			}
			if !isMerged(s.task) {
				continue
			}
			f.Merged++
			whole := append([]*v1alpha1.Task{s.task}, parts[s.task.Name]...)
			usd = append(usd, costOf(whole))
			if start, merged := startOf(s.task, 0), mergedAt(whole); !start.IsZero() && !merged.IsZero() {
				minutes = append(minutes, merged.Sub(start).Minutes())
			}
		}
	}
	f.TypicalUSD, f.TypicalMinutes = roundCents(median(usd)), int(math.Round(median(minutes)))
	return f
}

// costOf is what a task cost with its parts, 0 when nobody priced it all.
func costOf(whole []*v1alpha1.Task) float64 {
	var micro int64
	for _, t := range whole {
		if slices.ContainsFunc(t.Status.Runs, func(r v1alpha1.RunRecord) bool { return r.Unpriced != "" }) {
			return 0
		}
		micro += taskMicroUSD(t)
	}
	return float64(micro) / 1e6
}

// mergedAt is when a task merged, or the last of its parts, zero when none says.
func mergedAt(whole []*v1alpha1.Task) (at time.Time) {
	for _, t := range whole {
		if pr := t.Status.PullRequest; pr != nil && pr.MergedAt != nil && pr.MergedAt.After(at) {
			at = pr.MergedAt.Time
		}
	}
	return at
}

// median is the median of the known values of v, those above 0, and 0 when they are too few.
func median(v []float64) float64 {
	v = slices.DeleteFunc(v, func(x float64) bool { return x <= 0 })
	if len(v) < minMedian {
		return 0
	}
	slices.Sort(v)
	return percentile(v, 0.50)
}
