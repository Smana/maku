// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"
)

// Refresher keeps the leader's evidence warm: every Every, it reads each owned repository whose
// evidence is due (Service.due), so a page load finds it read. A follower's own reports start
// their reads when they find the evidence missing.
type Refresher struct {
	Service *Service
	// Owned is v2 D7's fence; nil owns nothing.
	Owned func(repository string) bool
	// Every is the tick, a minute when 0.
	Every time.Duration
	// OnAge records a repository's evidence age after each tick; nil records nothing.
	OnAge func(ctx context.Context, repository string, age time.Duration)
	// OnShadowTally records each class's shadow tally counts (clean, changed, reverted) after
	// each tick; nil records nothing.
	OnShadowTally func(ctx context.Context, repository, class, result string, n int)
	// OnPromotionETA records each class's estimated weeks to promotion when pace is positive
	// and the agreed-decision minimum is not yet met; nil records nothing.
	OnPromotionETA func(ctx context.Context, repository, class string, weeks int)
	// OnSilent hears, after each tick, of each class's merges whose monitor verdict is missing; nil
	// recovers none.
	OnSilent func(ctx context.Context, repository, class string, merges []SilentMerge)
}

// NeedLeaderElection is true: one replica's reads are enough to bound GitHub.
func (r *Refresher) NeedLeaderElection() bool { return true }

// Start ticks until ctx ends.
func (r *Refresher) Start(ctx context.Context) error {
	t := time.NewTicker(cmp.Or(r.Every, time.Minute))
	defer t.Stop()
	for {
		r.Tick(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Tick reads the due owned repositories at once, each under the Service's deadline, then records
// their ages and shadow tallies. A failure is the Service's to log.
func (r *Refresher) Tick(ctx context.Context) {
	var owned []string
	for _, rc := range r.Service.Cfg.Current().Repos() {
		if r.Owned != nil && r.Owned(rc.Name) {
			owned = append(owned, rc.Name)
		}
	}
	var wg sync.WaitGroup
	for _, name := range owned {
		if r.Service.due(name) {
			wg.Go(func() { _ = r.Service.Refresh(ctx, name) })
		}
	}
	wg.Wait()
	if r.OnAge == nil && r.OnShadowTally == nil && r.OnPromotionETA == nil && r.OnSilent == nil {
		return
	}
	now := r.Service.Now()
	for _, name := range owned {
		at, classes, ok := r.Service.evidenceSnapshot(name)
		if !ok {
			continue
		}
		if r.OnAge != nil {
			r.OnAge(ctx, name, now.Sub(at))
		}
		if r.OnShadowTally != nil {
			for class, ev := range classes {
				r.OnShadowTally(ctx, name, class, "clean", ev.Shadow.MergedUnchanged)
				r.OnShadowTally(ctx, name, class, "changed", ev.Shadow.Changed)
				r.OnShadowTally(ctx, name, class, "reverted", ev.Shadow.Reverted)
			}
		}
		if r.OnSilent != nil {
			for _, class := range slices.Sorted(maps.Keys(classes)) {
				if s := classes[class].Outcomes.Silent; len(s) > 0 {
					r.OnSilent(ctx, name, class, s)
				}
			}
		}
		if r.OnPromotionETA != nil {
			for class, ev := range classes {
				if ev.ETAWeeks > 0 {
					r.OnPromotionETA(ctx, name, class, ev.ETAWeeks)
				}
			}
		}
	}
}
