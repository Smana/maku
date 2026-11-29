// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Sink is the consumer-side interface that reconciler and broker hooks call to emit journey events
// without blocking on the learning service's availability.
type Sink interface {
	Enqueue(ev Event) bool
}

// Sender delivers one validated journey event to maku-learning's internal API.
type Sender interface {
	SendEpisode(ctx context.Context, ev Event) error
}

// Outbox buffers id-only journey events in memory with a hard capacity and delivers them
// asynchronously in oldest-first order. When the learning API is unreachable or the queue is full,
// Enqueue never blocks and drops with a counter so ordinary task reconciliation is unaffected (Q20, A12).
type Outbox struct {
	sender        Sender
	log           *slog.Logger
	cap           int
	retryInterval time.Duration
	now           func() time.Time

	mu      sync.Mutex
	queue   []Event
	seenIDs map[string]struct{}
	notify  chan struct{}

	dropped   atomic.Int64
	delivered atomic.Int64
	failed    atomic.Int64

	wg sync.WaitGroup
}

// OutboxOptions configures a bounded Outbox.
type OutboxOptions struct {
	Sender        Sender
	Logger        *slog.Logger
	Capacity      int
	RetryInterval time.Duration
	Now           func() time.Time
}

// NewOutbox creates an asynchronous bounded Outbox. Call Run(ctx) in an owned goroutine and wait
// on Close() / ctx cancellation.
func NewOutbox(opts OutboxOptions) *Outbox {
	capN := opts.Capacity
	if capN <= 0 {
		capN = 256
	}
	retry := opts.RetryInterval
	if retry <= 0 {
		retry = 5 * time.Second
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Outbox{
		sender:        opts.Sender,
		log:           log,
		cap:           capN,
		retryInterval: retry,
		now:           now,
		seenIDs:       make(map[string]struct{}, capN),
		notify:        make(chan struct{}, 1),
	}
}

// Enqueue validates ev and appends it to the bounded FIFO buffer without blocking.
// Returns false if ev is invalid, already queued, or dropped because the outbox is at capacity.
func (o *Outbox) Enqueue(ev Event) bool {
	if err := ev.Validate(); err != nil {
		o.dropped.Add(1)
		o.log.Warn("journey outbox rejected invalid event", "id", ev.ID, "type", ev.EventType, "err", err)
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, dup := o.seenIDs[ev.ID]; dup {
		return true
	}
	if len(o.queue) >= o.cap {
		o.dropped.Add(1)
		o.log.Warn("journey outbox full; dropping event", "id", ev.ID, "type", ev.EventType, "capacity", o.cap)
		return false
	}
	o.queue = append(o.queue, ev)
	o.seenIDs[ev.ID] = struct{}{}
	select {
	case o.notify <- struct{}{}:
	default:
	}
	return true
}

// Start launches the owned delivery goroutine until ctx is cancelled.
func (o *Outbox) Start(ctx context.Context) {
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		o.run(ctx)
	}()
}

// Wait blocks until the owned delivery goroutine exits after ctx cancellation.
func (o *Outbox) Wait() { o.wg.Wait() }

// Flush attempts to deliver all currently queued events in oldest-first order, stopping at the
// first delivery error to preserve ordering.
func (o *Outbox) Flush(ctx context.Context) error {
	for {
		o.mu.Lock()
		if len(o.queue) == 0 {
			o.mu.Unlock()
			return nil
		}
		head := o.queue[0]
		o.mu.Unlock()

		if o.sender == nil {
			return nil
		}
		if err := o.sender.SendEpisode(ctx, head); err != nil {
			o.failed.Add(1)
			return err
		}
		o.delivered.Add(1)
		o.mu.Lock()
		if len(o.queue) > 0 && o.queue[0].ID == head.ID {
			o.queue = o.queue[1:]
			delete(o.seenIDs, head.ID)
		}
		o.mu.Unlock()
	}
}

func (o *Outbox) run(ctx context.Context) {
	timer := time.NewTimer(o.retryInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-o.notify:
			_ = o.Flush(ctx)
		case <-timer.C:
			_ = o.Flush(ctx)
			timer.Reset(o.retryInterval)
		}
	}
}

// Stats returns (queued, delivered, dropped, failed) counters for observability and tests.
func (o *Outbox) Stats() (queued int, delivered, dropped, failed int64) {
	o.mu.Lock()
	queued = len(o.queue)
	o.mu.Unlock()
	return queued, o.delivered.Load(), o.dropped.Load(), o.failed.Load()
}
