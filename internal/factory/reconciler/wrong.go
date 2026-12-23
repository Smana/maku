// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

const (
	// wrongCounts is how long after its report a wrong call counts, in the window or past it (CS6).
	wrongCounts = 30 * 24 * time.Hour
	// wrongKept is how long one read of a repository's wrong calls serves.
	wrongKept = time.Minute
)

// wrongCache keeps each repository's last read of its wrong calls: GitHub's answers, never a verdict,
// so write access is checked on every read, though that check's own answer may be up to five minutes
// old (api.access.ttl). Its lock is held over no request.
type wrongCache struct {
	mu     sync.Mutex
	byRepo map[string]*wrongRead
}

type wrongRead struct {
	at        time.Time
	pulls     []forge.LabelledPull       // never changed once stored
	histories map[int][]forge.LabelEvent // under wrongCache.mu
	unasked   map[auditKey]bool          // the audits nobody trusted asked for, under wrongCache.mu
}

// dropWrong makes the next read of rc's wrong calls ask GitHub.
func (r *Reconciler) dropWrong(rc *config.Repository) {
	r.wrong.mu.Lock()
	defer r.wrong.mu.Unlock()
	delete(r.wrong.byRepo, rc.Name)
}

// wrongList is rc's pull requests under WrongLabel, at most wrongKept old.
func (r *Reconciler) wrongList(ctx context.Context, rc *config.Repository) (*wrongRead, error) {
	now := r.Now()
	r.wrong.mu.Lock()
	read := r.wrong.byRepo[rc.Name]
	r.wrong.mu.Unlock()
	if read != nil && now.Sub(read.at) < wrongKept {
		return read, nil
	}
	ps, err := r.merger(ctx).PullsWithLabel(ctx, WrongLabel)
	if errors.Is(err, forge.ErrPagesTruncated) {
		r.wrongUnread(ctx, rc, "too many wrong calls")
	}
	if err != nil {
		return nil, fmt.Errorf("read the wrong calls: %w", err)
	}
	read = &wrongRead{at: now, pulls: ps, histories: map[int][]forge.LabelEvent{}, unasked: map[auditKey]bool{}}
	r.wrong.mu.Lock()
	defer r.wrong.mu.Unlock()
	if r.wrong.byRepo == nil {
		r.wrong.byRepo = map[string]*wrongRead{}
	}
	r.wrong.byRepo[rc.Name] = read
	return read, nil
}

// wrongHistory is pull request n's history of WrongLabel, kept with its list. A history that ends
// with a removal while the list still shows the label is behind it, and is asked for again; so is one
// that failed or is empty.
func (r *Reconciler) wrongHistory(ctx context.Context, rc *config.Repository, read *wrongRead, n int) ([]forge.LabelEvent, error) {
	r.wrong.mu.Lock()
	history, ok := read.histories[n]
	r.wrong.mu.Unlock()
	if ok {
		return history, nil
	}
	history, err := r.gh(ctx).LabelHistory(ctx, n, WrongLabel)
	if err == nil && len(history) == 0 {
		err = errors.New("the label's history is empty")
	}
	if err != nil {
		r.wrongUnread(ctx, rc, "label history", "pr", n, "err", err)
		return nil, err
	}
	if !history[len(history)-1].Removed {
		r.wrong.mu.Lock()
		defer r.wrong.mu.Unlock()
		read.histories[n] = history
	}
	return history, nil
}

// wrongAudit is whether pull request n of read is an audit of class. That nobody trusted asked is kept with
// the list.
func (r *Reconciler) wrongAudit(ctx context.Context, rc *config.Repository, read *wrongRead, class string, n int) (bool, error) {
	key := auditKey{repo: rc.Name, label: AuditLabel(class), n: n}
	r.wrong.mu.Lock()
	unasked := read.unasked[key]
	r.wrong.mu.Unlock()
	if unasked {
		return false, nil
	}
	_, asked, err := r.askedAt(ctx, rc, n, key.label)
	if err != nil {
		return false, fmt.Errorf("read the audit of #%d: %w", n, err)
	}
	if !asked {
		r.wrong.mu.Lock()
		defer r.wrong.mu.Unlock()
		read.unasked[key] = true
	}
	return asked, nil
}

// markWrong marks class's merges that carry a standing WrongLabel, and adds the audits that carry one
// and are not among them: one a maintainer closed merged nothing and is a wrong call all the same.
// The label events say which are audits: taking the audit's label off cancels no wrong call. For a class
// CS4 no longer audits only its labelled ones are looked into, which spares the others' reads.
// Read beside the ledger, not from it: the label arrives at any time. Whatever cannot be read is an
// error, never "not wrong", and the pass retries. audited is whether the class is one CS4 audits.
func (r *Reconciler) markWrong(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, audited bool, merges []Merge) ([]Merge, error) {
	if len(merges) == 0 && !audited {
		return merges, nil
	}
	read, err := r.wrongList(ctx, rc)
	if err != nil {
		return nil, err
	}
	newestFirst(merges)
	window, label := rc.Merge.Breaker.Window, AuditLabel(class)
	var added []Merge // apart, so the window is read on the merges alone
	for _, p := range read.pulls {
		i := slices.IndexFunc(merges, func(m Merge) bool { return m.Number == p.Number })
		if i < 0 && !audited && !p.LabelsTruncated && !slices.Contains(p.Labels, label) {
			continue
		}
		// Past the window a call counts only while its report is fresh, and the report touched the
		// pull request. An audit that merged nothing takes its place in the window at its report.
		past := i >= window || i < 0 && window > 0 && len(merges) >= window && merges[window-1].At.After(p.UpdatedAt)
		if past && !p.UpdatedAt.IsZero() && r.Now().Sub(p.UpdatedAt) > wrongCounts {
			continue
		}
		if i < 0 { // before its history: one GitHub cannot show whole, on no audit, stops no policy
			if asked, err := r.wrongAudit(ctx, rc, read, class, p.Number); err != nil {
				return nil, err
			} else if !asked {
				continue
			}
		}
		history, err := r.wrongHistory(ctx, rc, read, p.Number)
		if err != nil {
			return nil, fmt.Errorf("read the wrong call on #%d: %w", p.Number, err)
		}
		at, _, stands, err := evidence.WrongStands(history,
			func(by string) (bool, error) { return evidence.Trusted(ctx, rc, by, r.CanWrite) }, cfg.FactoryLogin, r.Now())
		if err != nil {
			return nil, fmt.Errorf("read the wrong call on #%d: %w", p.Number, err)
		}
		if i >= 0 {
			merges[i].Wrong, merges[i].WrongAt = stands, at
			continue
		}
		if stands {
			added = append(added, Merge{Number: p.Number, At: at, Wrong: true, WrongAt: at})
		}
	}
	return append(merges, added...), nil
}

// wrongUnread logs and counts a read of the wrong calls that cannot be taken whole.
func (r *Reconciler) wrongUnread(ctx context.Context, rc *config.Repository, why string, args ...any) {
	r.log().Warn("wrong calls not read: no policy arms until they are", append([]any{"repository", rc.Name, "why", why}, args...)...)
	r.Metrics.LabelEventsTruncated(ctx, WrongLabel)
}
