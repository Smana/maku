// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// AutoMergedLabel marks a pull request the merger App merged, by class (v2 D1): with
// RevertOfLabel, the breaker's and the daily cap's record on GitHub, which a rebuild that loses
// every Task keeps.
func AutoMergedLabel(class string) string { return "factory/auto-merged:" + class }

// RevertOfLabel marks the merger's revert PR of pull request n (v2 D1).
func RevertOfLabel(n int) string { return fmt.Sprintf("factory/revert-of:#%d", n) }

// MergedLabel marks a merged pull request of a class whoever merged it (the merger, a maintainer,
// Renovate): the monitor's record, so the breaker's window sees merges the factory did not issue.
func MergedLabel(class string) string { return "factory/merged:" + class }

// WrongLabel marks a wrong call (CS4, CS6): a merged pull request a maintainer says should not have
// merged, or an audited one they closed or changed. The merger's or a maintainer's, read as
// factory/hold is; a maintainer who removes it takes the call back (see markWrong).
const WrongLabel = "factory/wrong"

// ApprovedMergeLabel marks a merge the merger made on a maintainer's approval (human path AM1),
// beside MergedLabel: a human merge in the breaker's window, outside the daily caps.
const ApprovedMergeLabel = "factory/approved-merge"

// DrillLabel marks a pull request a maintainer reverts as a drill (human path AM6): the merger
// copies it to the revert PR, and a revert carrying it is no revert to the breaker. Maintainer-only,
// read as factory/revert is.
const DrillLabel = "factory/drill"

// FollowUpOfLabel marks a pull request that fixes pull request n after it merged (MC8).
func FollowUpOfLabel(n int) string { return fmt.Sprintf("factory/follow-up-of:#%d", n) }

// RegressionLabel marks a merged pull request the monitor found regressed (MC7).
const RegressionLabel = "factory/monitor:regression"

// ledgerPage is how many pull requests one labelled read returns (forge.GitHub.PullsWithLabel).
const ledgerPage = 100

// errLedgerTruncated: a labelled read filled its page and the oldest pull request on it is still
// inside what the ledger counts, so older ones may be missing. An incomplete ledger must never
// under-count: the class does not arm (ledger_truncated). Not paginated.
var errLedgerTruncated = errors.New("ledger_truncated: a labelled read filled its page of 100 and the oldest is still inside the window")

// pageTruncated reports whether a full page's oldest merged pull request is still inside the
// breaker's window (among the page's newest window merges) or merged today, for the caps.
func (r *Reconciler) pageTruncated(ps []forge.LabelledPull, window int) bool {
	if len(ps) < ledgerPage {
		return false
	}
	var merged []time.Time
	oldest := time.Time{}
	for _, p := range ps { // newest created first: the last merged one is the oldest
		if p.State == "MERGED" && !p.MergedAt.IsZero() {
			merged = append(merged, p.MergedAt)
			oldest = p.MergedAt
		}
	}
	if len(merged) == 0 {
		return false
	}
	if sameUTCDay(oldest, r.Now()) {
		return true
	}
	newer := 0
	for _, at := range merged {
		if at.After(oldest) {
			newer++
		}
	}
	return newer < window
}

// Merge is one merged pull request of a class as the breaker counts it: when it merged, and
// whether a revert of it was opened.
//
// FollowUp: a later merge fixed it (MC8). Regression: the monitor found one (MC7). Auto: the
// merger merged it, so it counts against the daily caps. Mature: merged longer ago than the
// class's follow-up window (or the revert window without a monitor): its outcome is known (AM7).
// Wrong: a maintainer called it wrong, by label or by their answer to an audit (CS4, CS6), at
// WrongAt; ReportFresh: that report is recent enough to count outside the window.
type Merge struct {
	Number     int
	At         time.Time
	Reverted   bool
	FollowUp   bool
	Regression bool
	Wrong      bool
	Auto       bool
	Mature     bool

	WrongAt     time.Time
	ReportFresh bool
}

// repoLedger caches one repository's GitHub-labelled merges per loaded class.
type repoLedger struct {
	ext     bool
	classes map[string][]Merge // presence of key means that class was loaded
	native  map[int]bool       // the merges GitHub's own reverts took back
	readAt  time.Time          // native's
}

// nativeRevertsEvery is how long the breaker keeps its read of GitHub's own reverts: nothing on a
// Task tells it of one, as of the factory's.
const nativeRevertsEvery = 5 * time.Minute

// mergeLedger is GitHub's labelled merges per class, read once per class per process: everything
// the factory merges or reverts after the read is on its Tasks, which the breaker unites with it. A
// recovered verdict is on no Task, so it drops its repository's ledger (recover.go).
// An unread ledger is an error, so no decision is made on a breaker that might be tripped.
type mergeLedger struct {
	mu     sync.Mutex
	byRepo map[string]*repoLedger // by repository; a repository absent until read
	drops  map[string]int         // by repository, so a read that overlaps a drop is not kept
}

// drop forgets repository's ledger: a label written for a merge no Task holds is read at the next
// decision.
func (l *mergeLedger) drop(repository string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byRepo, repository)
	if l.drops == nil {
		l.drops = map[string]int{}
	}
	l.drops[repository]++
}

// githubLedger reads the ledger at the first decision (and for any newly added classes) and keeps
// it. A class's newest merge.breaker.window merges are each asked for a revert and for a merged
// follow-up: the window never reaches older ones, since a Task's merge only pushes them further
// out. The newest 100 pull requests of each label are all a read sees: a full page that may hide a
// merge the ledger counts is errLedgerTruncated, not a short count.
func (r *Reconciler) githubLedger(ctx context.Context, rc *config.Repository) (map[string][]Merge, error) {
	// Off by default: without a monitor or maxFollowUps the ledger reads what it always read, the
	// auto-merged list per class and each merge's revert; nothing below is asked of GitHub.
	ext := rc.AnyMonitored() || rc.Merge.Breaker.MaxFollowUps > 0
	want := slices.Sorted(maps.Keys(rc.Classes))

	r.ledger.mu.Lock()
	rl, drops := r.ledger.byRepo[rc.Name], r.ledger.drops[rc.Name]
	var missing []string
	if rl == nil || (ext && !rl.ext) {
		missing = want
	} else {
		for _, class := range want {
			if _, ok := rl.classes[class]; !ok {
				missing = append(missing, class)
			}
		}
		if len(missing) == 0 {
			out := maps.Clone(rl.classes)
			r.ledger.mu.Unlock()
			return out, nil
		}
	}
	r.ledger.mu.Unlock()

	var rg []forge.LabelledPull
	regressionPageFull := false
	if ext {
		var err error
		if rg, err = r.merger(ctx).PullsWithLabel(ctx, RegressionLabel); err != nil {
			return nil, fmt.Errorf("read the merge ledger: %w", err)
		}
		regressionPageFull = len(rg) >= ledgerPage
		if rg, err = r.trustedLabels(ctx, rc, rg, RegressionLabel); err != nil {
			return nil, fmt.Errorf("read the merge ledger: %w", err)
		}
	}
	regressed, oldestRegressed := make(map[int]bool, len(rg)), 0
	for _, p := range rg {
		regressed[p.Number] = true
		if oldestRegressed == 0 || p.Number < oldestRegressed {
			oldestRegressed = p.Number
		}
	}
	fetched := make(map[string][]Merge, len(missing))
	for _, class := range missing {
		autoLabel := AutoMergedLabel(class)
		auto, err := r.merger(ctx).PullsWithLabel(ctx, autoLabel)
		if err != nil {
			return nil, fmt.Errorf("read the merge ledger: %w", err)
		}
		if r.pageTruncated(auto, rc.Merge.Breaker.Window) {
			return nil, errLedgerTruncated
		}
		if auto, err = r.trustedLabels(ctx, rc, auto, autoLabel); err != nil {
			return nil, fmt.Errorf("read the merge ledger: %w", err)
		}
		var all []forge.LabelledPull
		if ext {
			mergedLabel := MergedLabel(class)
			if all, err = r.merger(ctx).PullsWithLabel(ctx, mergedLabel); err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
			if r.pageTruncated(all, rc.Merge.Breaker.Window) {
				return nil, errLedgerTruncated
			}
			if all, err = r.trustedLabels(ctx, rc, all, mergedLabel); err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
		}
		var ms []Merge
		at := map[int]int{}
		for k, ps := range [][]forge.LabelledPull{auto, all} { // a merger merge carries both labels: one entry
			for _, p := range ps {
				if p.State != "MERGED" || p.MergedAt.IsZero() {
					continue
				}
				isAuto := k == 0 // listed under AutoMergedLabel
				if i, ok := at[p.Number]; ok {
					ms[i].Auto = ms[i].Auto || isAuto
					continue
				}
				at[p.Number] = len(ms)
				ms = append(ms, Merge{Number: p.Number, At: p.MergedAt, Auto: isAuto})
			}
		}
		newestFirst(ms)
		for i := range ms[:min(len(ms), rc.Merge.Breaker.Window)] {
			if ext && regressionPageFull && ms[i].Number < oldestRegressed {
				return nil, errLedgerTruncated // its regression label may be past the page
			}
			// A revert PR counts, as a Task counts from the revert's opening: a rebuild must not
			// change the breaker's verdict. A drill's does not (AM6).
			revertLabel := RevertOfLabel(ms[i].Number)
			rv, err := r.merger(ctx).PullsWithLabel(ctx, revertLabel)
			if err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
			if rv, err = r.trustedLabels(ctx, rc, rv, revertLabel); err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
			for _, p := range rv {
				drill, err := r.drill(ctx, rc, p)
				if err != nil {
					return nil, fmt.Errorf("read the merge ledger: %w", err)
				}
				ms[i].Reverted = ms[i].Reverted || !drill
			}
			if !ext {
				continue
			}
			// A fix in review is not yet a fix: only a merged follow-up counts.
			followUpLabel := FollowUpOfLabel(ms[i].Number)
			fu, err := r.merger(ctx).PullsWithLabel(ctx, followUpLabel)
			if err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
			if fu, err = r.trustedLabels(ctx, rc, fu, followUpLabel); err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
			ms[i].FollowUp = slices.ContainsFunc(fu, func(p forge.LabelledPull) bool { return p.State == "MERGED" })
			ms[i].Regression = regressed[ms[i].Number]
			if err := r.unlabelled(ctx, rc, &ms[i]); err != nil {
				return nil, fmt.Errorf("read the merge ledger: %w", err)
			}
		}
		fetched[class] = ms
	}
	r.ledger.mu.Lock()
	if r.ledger.drops[rc.Name] != drops { // what was just read may lack the new label
		r.ledger.mu.Unlock()
		return r.githubLedger(ctx, rc)
	}
	if r.ledger.byRepo == nil {
		r.ledger.byRepo = map[string]*repoLedger{}
	}
	rl = r.ledger.byRepo[rc.Name]
	if rl == nil {
		rl = &repoLedger{classes: map[string][]Merge{}}
		r.ledger.byRepo[rc.Name] = rl
	}
	if ext {
		rl.ext = true
	}
	maps.Copy(rl.classes, fetched)
	out := maps.Clone(rl.classes)
	r.ledger.mu.Unlock()
	r.log().Info("merge ledger read from GitHub", "classes", len(fetched))
	return out, nil
}

// unlabelled marks what the searches by label miss of m once an outsider removed the label: its
// regression, and the follow-ups the factory's comments name. One read of m, and one of each follow-up;
// one more of each whose label changes are too many for it.
func (r *Reconciler) unlabelled(ctx context.Context, rc *config.Repository, m *Merge) error {
	if m.FollowUp && m.Regression {
		return nil
	}
	read := func(n int, label string) (p evidence.PR, held bool, err error) {
		if p, err = r.gh(ctx).Record(ctx, n); err != nil {
			return p, false, err
		}
		if p, err = evidence.SettleComments(ctx, p, r.Cfg.Current().FactoryLogin, r.gh(ctx).CommentVersions); err != nil {
			return p, false, err
		}
		held, decided, _, err := evidence.TrustedLabel(ctx, rc, p.LabelEvents, label, r.CanWrite)
		if err != nil || decided || !p.EventsCut {
			return p, held, err
		}
		// Older label events are unread: label's own history decides. One past its cap counts against
		// the policy, as in trustedLabels.
		h, err := r.gh(ctx).LabelHistory(ctx, n, label)
		if errors.Is(err, forge.ErrEventsTruncated) {
			return p, true, nil
		}
		if err != nil {
			return p, false, err
		}
		held, _, _, err = evidence.TrustedLabel(ctx, rc, h, label, r.CanWrite)
		return p, held, err
	}
	p, held, err := read(m.Number, RegressionLabel)
	if err != nil {
		return err
	}
	m.Regression = m.Regression || held
	m.FollowUp = m.FollowUp || p.CommentsCut // an unread comment may name one
	for _, later := range evidence.NarratedFollowUps(p, r.Cfg.Current().FactoryLogin) {
		if m.FollowUp {
			break
		}
		f, held, err := read(later, FollowUpOfLabel(m.Number))
		if err != nil {
			return err
		}
		m.FollowUp = held && f.State == "MERGED"
	}
	return nil
}

// nativeReverts are the pull requests a merged revert took back, whoever opened it: GitHub's Revert
// button puts no factory label on it, so it is found as the evidence finds it, by its body. A drill
// is excluded on the word of a maintainer or the merger only, as the factory's own is, and a body edited
// after the merge by anybody else reads as it was merged (evidence.SettleReverts). merges is the ledger,
// which says how far back a revert counts.
func (r *Reconciler) nativeReverts(ctx context.Context, rc *config.Repository, merges map[string][]Merge) (map[int]bool, error) {
	r.ledger.mu.Lock()
	if rl := r.ledger.byRepo[rc.Name]; rl != nil && !rl.readAt.IsZero() && r.Now().Sub(rl.readAt) < nativeRevertsEvery {
		defer r.ledger.mu.Unlock()
		return rl.native, nil
	}
	r.ledger.mu.Unlock()
	rs, err := r.gh(ctx).MergedReverts(ctx, revertsSince(r.Now(), merges, rc.Merge.Breaker.Window))
	if errors.Is(err, forge.ErrRecordsTruncated) || errors.Is(err, forge.ErrLabelsTruncated) {
		return nil, fmt.Errorf("%w: %w", errLedgerTruncated, err)
	}
	if err != nil {
		return nil, fmt.Errorf("read the reverts: %w", err)
	}
	for i := range rs {
		if err := r.wholeHistory(ctx, &rs[i]); err != nil {
			return nil, fmt.Errorf("read the reverts: %w", err)
		}
	}
	if err := evidence.SettleReverts(ctx, rc, rs, r.gh(ctx).BodyVersions, r.CanWrite); err != nil {
		return nil, fmt.Errorf("read the reverts: %w", err)
	}
	for _, rv := range rs {
		if rv.Unread {
			r.log().Warn("a revert's history is unread: the promotion waits for a maintainer to edit it", "repository", rc.Name, "pr", rv.Number)
		}
	}
	native := map[int]bool{}
	for n := range evidence.Reverted(rs, rc.Name) {
		native[n] = true
	}
	r.ledger.mu.Lock()
	defer r.ledger.mu.Unlock()
	if rl := r.ledger.byRepo[rc.Name]; rl != nil { // githubLedger, which the breaker reads first, made it
		rl.native, rl.readAt = native, r.Now()
	}
	return native, nil
}

// revertsSince is how far back the breaker looks for a revert: the evidence's look-back, or the oldest merge
// that a class's window still holds. A revert merges after what it takes back.
func revertsSince(now time.Time, merges map[string][]Merge, window int) time.Time {
	since := now.Add(-evidence.Lookback)
	for _, ms := range merges { // each newest first
		if n := min(len(ms), window); n > 0 && ms[n-1].At.Before(since) {
			since = ms[n-1].At
		}
	}
	return since
}

// wholeHistory reads who added each label rv carries, past what its search read, so that an outsider's
// label under many changes pauses nothing. A history past this read's cap too stays cut.
func (r *Reconciler) wholeHistory(ctx context.Context, rv *evidence.Revert) error {
	if !rv.EventsCut {
		return nil
	}
	evs := slices.Clone(rv.LabelEvents)
	for _, l := range rv.Labels {
		h, err := r.gh(ctx).LabelHistory(ctx, rv.Number, l.Name)
		if errors.Is(err, forge.ErrEventsTruncated) {
			return nil
		}
		if err != nil {
			return err
		}
		evs = append(evs, h...) // whole, so it decides before what the search read
	}
	rv.LabelEvents, rv.EventsCut = evs, false
	return nil
}

// uniteMerges is the Tasks' merges and GitHub's, one per pull request: a revert either side
// knows of counts, and GitHub's merge time wins. A merge without a number is kept as is.
func uniteMerges(tasks, github []Merge) []Merge {
	out := slices.Clone(tasks)
	at := make(map[int]int, len(out))
	for i, m := range out {
		if m.Number > 0 {
			at[m.Number] = i
		}
	}
	for _, m := range github {
		i, ok := at[m.Number]
		if !ok {
			out = append(out, m)
			continue
		}
		out[i].At, out[i].Reverted = m.At, out[i].Reverted || m.Reverted
		out[i].FollowUp, out[i].Regression = out[i].FollowUp || m.FollowUp, out[i].Regression || m.Regression
		out[i].Auto = out[i].Auto || m.Auto
	}
	return out
}

func newestFirst(ms []Merge) {
	slices.SortFunc(ms, func(x, y Merge) int { return y.At.Compare(x.At) })
}

// label adds l to the pull request through the merger App unless it already carries it. A
// failure is logged, not returned: the label is the record, and the merge or revert it records
// must not wait on it. Each caller re-tries on its next pass where it reads the pull request again.
func (r *Reconciler) label(ctx context.Context, pr forge.PR, l string) {
	if slices.Contains(pr.Labels, l) {
		return
	}
	if err := r.merger(ctx).AddLabels(ctx, pr.Number, l); err != nil {
		r.log().Error("label the merge ledger", "pr", pr.Number, "label", l, "err", err)
	}
}

// trustedLabel reports whether the merger or a maintainer added label and did not remove it, whoever
// touched it since (evidence.TrustedLabel). Missing history, and a maintainer whose write access cannot
// be verified, fail closed. A history past the page cap is forge.ErrEventsTruncated: who added the label
// last is unread.
func (r *Reconciler) trustedLabel(ctx context.Context, rc *config.Repository, p forge.LabelledPull, label string) (bool, error) {
	evs, err := r.gh(ctx).LabelHistory(ctx, p.Number, label)
	if err != nil {
		return false, err
	}
	held, _, _, err := evidence.TrustedLabel(ctx, rc, evs, label, r.CanWrite)
	return held, err
}

// trustedLabels are the pulls whose label is trusted, and those whose history cannot say: dropped,
// one would hide a merge or its revert, and the ledger must never under-count.
func (r *Reconciler) trustedLabels(ctx context.Context, rc *config.Repository, pulls []forge.LabelledPull, label string) ([]forge.LabelledPull, error) {
	out := make([]forge.LabelledPull, 0, len(pulls))
	for _, p := range pulls {
		ok, err := r.trustedLabel(ctx, rc, p, label)
		truncated := errors.Is(err, forge.ErrEventsTruncated)
		if err != nil && !truncated {
			return nil, err
		}
		if ok || truncated {
			out = append(out, p)
		}
	}
	return out, nil
}

// drill reports whether a revert PR is a maintainer-authorized drill (AM6). One whose history cannot
// say is a revert.
func (r *Reconciler) drill(ctx context.Context, rc *config.Repository, p forge.LabelledPull) (bool, error) {
	ok, err := r.trustedLabel(ctx, rc, p, DrillLabel)
	if errors.Is(err, forge.ErrEventsTruncated) {
		return false, nil
	}
	return ok, err
}
