// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// wrongs reads factory/wrong (CS6), a maintainer's or the merger's (an audit answered with a
// disagreement, `maku policy wrong`): it is said once on the control issue and once on the pull
// request. The label stays, so each is handled once per process, and the comments hold across
// restarts. A call that leaves the list is looked into.
func (p *IssuePoller) wrongs(ctx context.Context, cfg *config.Config) error {
	items, err := p.Forge.Labeled(ctx, LabelWrong)
	if errors.Is(err, forge.ErrPagesTruncated) {
		p.wrongUnread(ctx, "too many wrong calls")
	}
	if err != nil {
		return err
	}
	next, listed := map[int]time.Time{}, map[int]bool{}
	var errs []error
	for _, it := range items {
		n := it.Number
		if !it.PullRequest {
			continue
		}
		listed[n] = true
		if _, ok := p.wrong[n]; ok {
			next[n] = time.Time{}
			continue
		}
		said, err := p.wrongCall(ctx, cfg, n)
		if err != nil {
			errs = append(errs, fmt.Errorf("wrong call #%d: %w", n, err))
		} else if said {
			next[n] = time.Time{}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(p.wrong)) {
		if listed[n] {
			continue
		}
		keep, since, err := p.wrongGone(ctx, cfg, n, p.wrong[n])
		if err != nil {
			errs = append(errs, fmt.Errorf("wrong call #%d, unlisted: %w", n, err))
		}
		if keep || err != nil {
			next[n] = since
		}
	}
	p.wrong = next
	return errors.Join(errs...)
}

// wrongHistory is factory/wrong's additions and removals on n. A truncated or empty one is an error:
// the listing says the label is, or was, there.
func (p *IssuePoller) wrongHistory(ctx context.Context, n int) ([]forge.LabelEvent, error) {
	evs, err := p.Forge.LabelHistory(ctx, n, LabelWrong)
	if err == nil && len(evs) == 0 {
		err = errors.New("the label's history is empty")
	}
	if err != nil {
		p.wrongUnread(ctx, "label history", "pr", n, "err", err)
		return nil, err
	}
	return evs, nil
}

// wrongUnread logs and counts a read of the wrong calls that cannot be taken whole.
func (p *IssuePoller) wrongUnread(ctx context.Context, why string, args ...any) {
	p.log().Warn("wrong calls not read: the poll retries", append([]any{"why", why}, args...)...)
	if p.Errors != nil {
		p.Errors.LabelEventsTruncated(ctx, LabelWrong)
	}
}

// trustedActor is evidence.Trusted with this poller's write check.
func (p *IssuePoller) trustedActor(ctx context.Context, rc *config.Repository, by string) (bool, error) {
	return evidence.Trusted(ctx, rc, by, func(ctx context.Context, _, login string) (bool, error) { return p.writer(ctx, login) })
}

// wrongCall says pull request n is a wrong call, or takes the label off: one that does not stand, or
// on a pull request that neither merged nor was audited. One already announced is left alone. False
// leaves it for the next poll.
func (p *IssuePoller) wrongCall(ctx context.Context, cfg *config.Config, n int) (bool, error) {
	history, err := p.wrongHistory(ctx, n)
	if err != nil {
		return false, err
	}
	rc := p.repo(cfg)
	at, takenBack, stands, err := evidence.WrongStands(history,
		func(by string) (bool, error) { return p.trustedActor(ctx, rc, by) }, cfg.FactoryLogin, p.now())
	if err != nil {
		return false, err
	}
	// All of them: an announcement buried under later comments is still one.
	cs, err := p.Forge.AllComments(ctx, n)
	if err != nil {
		return false, err
	}
	if !stands {
		if narrate.WrongAnnounced(cs, cfg.FactoryLogin, n, takenBack) {
			return true, nil
		}
		return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
	}
	if narrate.WrongAnnounced(cs, cfg.FactoryLogin, n, takenBack) {
		return true, nil
	}
	pr, err := p.Forge.PullRequest(ctx, n)
	if err != nil {
		return false, err
	}
	if pr.LabelsTruncated {
		return false, errors.New("the pull request's labels are truncated")
	}
	labels, err := p.policyLabels(ctx, rc, n, pr.Labels)
	if err != nil {
		return false, err
	}
	scope := fmt.Sprintf("pr-%d", n)
	_, audited := narrate.PolicyOf(labels)
	switch {
	case pr.State == "OPEN":
		if err := p.narrator(cfg).PostOnce(ctx, n, scope, narrate.WrongOnOpen(n)); err != nil {
			return false, err
		}
		return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
	case pr.State != "MERGED" && !audited:
		return false, p.Forge.RemoveLabel(ctx, n, LabelWrong)
	}
	ev := narrate.WrongCall(labels, n, pr.MergedAt, at, wrongCounts(rc, labels))
	// The control issue first: the pull request's comment acknowledges the call, and marks both done.
	if ctl := p.controlIssue(cfg); ctl > 0 && len(labels) > 0 {
		if err := p.narrator(cfg).PostSince(ctx, ctl, scope, ev, takenBack); err != nil {
			return false, err
		}
	}
	if err := p.narrator(cfg).PostSince(ctx, n, scope, ev, takenBack); err != nil {
		return false, err
	}
	return true, nil
}

// wrongCounts is whether a wrong call on a pull request with labels counts toward its policy's pause:
// always for a live policy that nothing checks for meaning (CS4), else when maxFollowUps is set.
func wrongCounts(rc *config.Repository, labels []string) bool {
	name, _ := narrate.PolicyOf(labels)
	cl := rc.Classes[name]
	return rc.Merge.Breaker.MaxFollowUps > 0 || cl.Live && config.Unchecked(name, cl)
}

// policyLabels are the labels, as rc spells them, that name one of the repository's own policies, put by the merger or a
// maintainer, as the ledger reads them. The label an audit was asked under is read from its events, whoever
// took it off or put it back since (CS4): Maku asked, and that stays so.
func (p *IssuePoller) policyLabels(ctx context.Context, rc *config.Repository, n int, labels []string) ([]string, error) {
	policy := func(l string) (name string, audit, ours bool) {
		name, audit = narrate.PolicyOf([]string{l})
		_, ours = rc.Classes[name]
		return name, audit, ours
	}
	var out []string
	put, err := p.Forge.LabelEventsBy(ctx, n, rc.Merge.MergerLogin, time.Time{})
	if err != nil {
		return nil, fmt.Errorf("read what the merger labelled: %w", err)
	}
	for _, e := range put {
		l := rc.FactoryLabel(e.Label)
		if _, audit, ours := policy(l); audit && ours && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, l := range labels {
		l = rc.FactoryLabel(l)
		name, audit, ours := policy(l)
		if !ours || slices.Contains(out, l) {
			continue
		}
		evs, err := p.Forge.LabelEvents(ctx, n, l)
		if err != nil {
			return nil, fmt.Errorf("read who put %q: %w", name, err)
		}
		if !audit {
			evs = evs[max(len(evs)-1, 0):]
		}
		for _, e := range evs {
			ok, err := p.trustedActor(ctx, rc, e.Actor)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, l)
				break
			}
		}
	}
	return out, nil
}

// restoreEvery is how often at most Maku puts a removed label back on a pull request.
const restoreEvery = time.Hour

// wrongGone looks into a call the list no longer holds: the label goes back only when the call was
// announced and still stands without it, which no removal older than evidence.WrongRemovalEnds leaves.
// keep is whether to go on watching it; since is when it was first found off the list with no removal,
// and such a call is watched for that same limit.
func (p *IssuePoller) wrongGone(ctx context.Context, cfg *config.Config, n int, since time.Time) (keep bool, _ time.Time, err error) {
	history, err := p.wrongHistory(ctx, n)
	if err != nil {
		return true, since, err
	}
	if !history[len(history)-1].Removed {
		if since.IsZero() {
			p.log().Warn("wrong call unlisted with no removal", "pr", n)
			since = p.now()
		}
		return p.now().Sub(since) < evidence.WrongRemovalEnds, since, nil
	}
	rc := p.repo(cfg)
	at, _, stands, err := evidence.WrongStands(history,
		func(by string) (bool, error) { return p.trustedActor(ctx, rc, by) }, cfg.FactoryLogin, p.now())
	if err != nil || !stands {
		return false, time.Time{}, err
	}
	cs, err := p.Forge.AllComments(ctx, n)
	if err != nil || !narrate.WrongAnnounced(cs, cfg.FactoryLogin, n, time.Time{}) {
		return false, time.Time{}, err
	}
	// The history is the record of Maku's own additions, so a restart does not reset the hour.
	if slices.ContainsFunc(history, func(e forge.LabelEvent) bool {
		return !e.Removed && forge.SameLogin(e.Actor, cfg.FactoryLogin) && p.now().Sub(e.At) < restoreEvery
	}) {
		return true, time.Time{}, nil
	}
	if err := p.Forge.AddLabels(ctx, n, LabelWrong); err != nil {
		return true, time.Time{}, err
	}
	ev := narrate.WrongRestored(n, at)
	if narrate.Said(cs, cfg.FactoryLogin, n, ev, time.Time{}, false) {
		return true, time.Time{}, nil
	}
	return true, time.Time{}, p.Forge.Comment(ctx, n, ev.Body+"\n\n"+narrate.Marker(fmt.Sprintf("pr-%d", n), ev.Key))
}
