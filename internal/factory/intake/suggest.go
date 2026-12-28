// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/upkeep"
)

const (
	suggestMin     = 2                // findings below which a routine is not worth suggesting
	suggestRefs    = 5                // pull requests or issues a suggestion names
	suggestTTL     = 6 * time.Hour    // how long one look at a repository is kept
	suggestRetry   = 10 * time.Minute // how long a failed look is
	suggestTimeout = 20 * time.Second // one look at one repository
)

// Suggester finds the served routines that would have work on a repository that has not bound them. It
// looks when asked, never on a timer, reads GitHub only, and starts nothing.
type Suggester struct {
	Scheduler *Scheduler

	flight singleflight.Group
	mu     sync.Mutex
	kept   map[string]suggestLook
}

type suggestLook struct {
	found []upkeep.Suggestion
	err   error
	until time.Time
}

// Suggest is what repository could turn on, from a look at most suggestTTL old.
func (g *Suggester) Suggest(ctx context.Context, repository string) ([]upkeep.Suggestion, error) {
	key := strings.ToLower(repository)
	g.mu.Lock()
	look, ok := g.kept[key]
	g.mu.Unlock()
	if ok && g.Scheduler.Now().Before(look.until) {
		return look.found, look.err
	}
	v, err, _ := g.flight.Do(key, func() (any, error) {
		// One caller leaving must not cost the others their answer.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), suggestTimeout)
		defer cancel()
		found, err := g.look(ctx, repository)
		keep := suggestTTL
		if err != nil {
			keep = suggestRetry
		}
		g.mu.Lock()
		if g.kept == nil {
			g.kept = map[string]suggestLook{}
		}
		g.kept[key] = suggestLook{found, err, g.Scheduler.Now().Add(keep)}
		g.mu.Unlock()
		return found, err
	})
	found, _ := v.([]upkeep.Suggestion)
	return found, err
}

func (g *Suggester) look(ctx context.Context, repository string) ([]upkeep.Suggestion, error) {
	s := g.Scheduler
	cfg := s.Cfg.Current()
	rc := cfg.RepositoryFor(repository)
	if rc == nil || s.Stopped(ctx) || !s.Owned(rc.Name) {
		return nil, nil
	}
	var out []upkeep.Suggestion
	for _, name := range slices.Sorted(maps.Keys(cfg.ServedRoutines)) {
		if rc.HasRoutine(name) {
			continue
		}
		spec := cfg.ServedRoutines[name].Spec
		n, refs, err := s.wouldFind(ctx, rc, spec)
		if err != nil {
			return nil, err
		}
		if n >= suggestMin {
			out = append(out, upkeep.Suggestion{Repository: rc.Name, Routine: name, Description: spec.Description,
				ProbeKind: spec.Probe.Kind, Count: n, Refs: refs[:min(len(refs), suggestRefs)]})
		}
	}
	return out, nil
}

// wouldFind counts what spec's own probe would work on rc now. A probe that proves nothing before it runs
// (none) or that needs a workflow the repository must name first (actions-findings) counts nothing.
func (s *Scheduler) wouldFind(ctx context.Context, rc *config.Repository, spec config.RoutineSpec) (int, []int, error) {
	gh, merger, err := s.conns(rc)
	if err != nil || gh == nil {
		return 0, nil, err
	}
	var refs []int
	switch spec.Probe.Kind {
	case config.ProbeRenovateRed:
		if merger == nil {
			return 0, nil, nil
		}
		red, err := s.renovateRedPRs(ctx, gh, merger, cmp.Or(spec.ProbeAuthor, "renovate[bot]"))
		if err != nil {
			return 0, nil, noMerger(err)
		}
		for _, p := range red {
			refs = append(refs, p.number)
		}
	case config.ProbeIssues:
		ir, ok := gh.(issuesProbeForge)
		if !ok {
			return 0, nil, nil
		}
		issues, err := ir.OpenIssuesBy(ctx, spec.ProbeAuthor)
		if err != nil && !errors.Is(err, forge.ErrIssuesTruncated) {
			return 0, nil, err
		}
		cands := gapCandidates(issues, spec.ProbeAuthor, spec.ProbeTitlePrefix, nil)
		if len(cands) < suggestMin {
			return 0, nil, nil
		}
		covered, err := kbResources(ctx, gh, ir)
		if err != nil {
			return 0, nil, err
		}
		for _, c := range cands {
			if !covered[c.resource] {
				refs = append(refs, c.issue.Number)
			}
		}
	case config.ProbeDeadLinks:
		if merger == nil {
			return 0, nil, nil
		}
		for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
			cl := rc.Classes[name]
			if (!cl.Live && !cl.Shadow) || cl.Oracle == nil || cl.Oracle.Probe != config.ProbeDeadLinks {
				continue
			}
			two, err := detectorRuns(ctx, merger, rc, cl)
			if err != nil || two == nil {
				return 0, nil, noMerger(err)
			}
			links, err := evaluateRuns(ctx, merger, two, cl, s.log())
			if errors.Is(err, ErrFindingsRefused) {
				return 0, nil, nil
			}
			return len(links), nil, err
		}
	}
	return len(refs), refs, nil
}

// noMerger drops the error of a repository with no merger App: there is nothing to read with.
func noMerger(err error) error {
	if errors.Is(err, forge.ErrNoMerger) {
		return nil
	}
	return err
}
