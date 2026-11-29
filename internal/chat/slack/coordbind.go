// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/Smana/maku/internal/chat"
)

// A coordination parent's room is minted from its draft by the factory and the Room reconciler, a
// moment after the proposal is posted: the binding of that room to the thread waits for it here, off
// the event workers, under a total budget. A bind that cannot land in the budget, or that the broker
// refuses for good (another binding holds the room), is counted as abandoned: the family's deliveries
// to that thread are then dropped, and the parent room page is where it is followed.
const (
	// coordBindBudget is how long a parent's binding keeps trying, from the proposal's post.
	coordBindBudget = 90 * time.Second
	// coordBindMin and coordBindMax bound the step between attempts, which doubles; each wait is a random
	// point in its step's upper half, so the first is 0.5-1 s and the longest 7.5-15 s.
	coordBindMin = time.Second
	coordBindMax = 15 * time.Second
	// coordBindAttempt bounds one broker call.
	coordBindAttempt = 10 * time.Second
	// maxCoordBinds caps the bindings waiting at once; coordination is rare, so past it one is abandoned.
	maxCoordBinds = 16
)

// binder owns the bindings in flight: their goroutines (wg), the stop Wait closes, and the seams a
// test sets. The zero value is ready.
type binder struct {
	mu      sync.Mutex
	stopped bool
	stopCh  chan struct{}
	n       int
	wg      sync.WaitGroup

	// after and jitter are test seams: time.After and math/rand/v2's Int64N when nil.
	after  func(time.Duration) <-chan time.Time
	jitter func(n int64) int64
}

func (b *binder) stopChan() chan struct{} {
	if b.stopCh == nil {
		b.stopCh = make(chan struct{})
	}
	return b.stopCh
}

// stop ends every binding's wait and refuses new ones; safe to call more than once.
func (b *binder) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.stopped {
		b.stopped = true
		close(b.stopChan())
	}
}

// start takes a slot, false when stopped or full.
func (b *binder) start() (chan struct{}, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped || b.n >= maxCoordBinds {
		return nil, false
	}
	b.n++
	b.wg.Add(1)
	return b.stopChan(), true
}

func (b *binder) done() {
	b.mu.Lock()
	b.n--
	b.mu.Unlock()
	b.wg.Done()
}

func (b *binder) wait(d time.Duration) <-chan time.Time {
	if b.after != nil {
		return b.after(d)
	}
	return time.After(d)
}

// backoff is the wait before attempt n (from 1): doubling from coordBindMin to coordBindMax, a random
// point in its upper half.
func (b *binder) backoff(n int) time.Duration {
	step := coordBindMin << min(n-1, 5)
	step = min(step, coordBindMax)
	half := int64(step / 2)
	j := rand.Int64N
	if b.jitter != nil {
		j = b.jitter
	}
	return time.Duration(half + j(half+1))
}

// bindCoordination binds the parent's room to th's thread and marks it a coordination parent, in a
// goroutine the App owns (Wait stops and waits for it), retrying a room the broker does not have yet
// and a mark that failed, until coordBindBudget.
func (a *App) bindCoordination(ctx context.Context, parent string, th Thread) {
	stop, ok := a.binds.start()
	if !ok {
		a.bindAbandoned(ctx, parent, errors.New("no binding slot"))
		return
	}
	bctx := context.WithoutCancel(ctx)
	deadline := a.now().Add(coordBindBudget)
	go func() {
		defer a.binds.done()
		bound := false
		for attempt := 1; ; attempt++ {
			err := a.coordBindOnce(bctx, parent, th, &bound)
			pause := a.binds.backoff(attempt)
			switch {
			case err == nil:
				return
			case finalBindErr(err):
				a.bindAbandoned(bctx, parent, err) // another binding holds the room, or the row is refused
				return
			case !a.now().Add(pause).Before(deadline):
				a.bindAbandoned(bctx, parent, err)
				return
			}
			select {
			case <-stop:
				a.bindAbandoned(bctx, parent, errors.New("shutting down"))
				return
			case <-a.binds.wait(pause):
			}
		}
	}()
}

// coordBindOnce is one attempt: the binding when it has not landed yet, then the parent mark.
func (a *App) coordBindOnce(ctx context.Context, parent string, th Thread, bound *bool) error {
	actx, cancel := context.WithTimeout(ctx, coordBindAttempt)
	defer cancel()
	if !*bound {
		if err := a.Threads.Put(actx, parent, th); err != nil {
			return err
		}
		*bound = true
	}
	marker := coordinationParent
	err := a.Threads.Patch(actx, parent, chat.ThreadPatch{Coordination: &marker})
	if errors.Is(err, errNoBinding) {
		*bound = false // the row went between the two calls: bind it again
	}
	return err
}

// finalBindErr is a refusal no retry changes: another binding holds the room (409), or the broker
// refused the request itself (any other 4xx but 404, which is a room not minted yet, 408 and 429).
// A 5xx, a timeout and a transport error are transient and retried within the budget.
func finalBindErr(err error) bool {
	if errors.Is(err, chat.ErrThreadConflict) {
		return true
	}
	var re *chat.RouteError
	if errors.As(err, &re) {
		return re.Status >= 400 && re.Status < 500 && re.Status != http.StatusNotFound &&
			re.Status != http.StatusRequestTimeout && re.Status != http.StatusTooManyRequests
	}
	return false
}

// CoordinationBindRecorder counts slack_coordination_bind_abandoned_total; a Recorder that is not one
// counts nothing.
type CoordinationBindRecorder interface {
	CoordinationBindAbandoned(ctx context.Context)
}

func (a *App) bindAbandoned(ctx context.Context, parent string, err error) {
	a.log().Warn("coordination parent not followed in its thread", "room", parent, "err", err)
	if r, ok := a.Metrics.(CoordinationBindRecorder); ok {
		r.CoordinationBindAbandoned(ctx)
	}
}
