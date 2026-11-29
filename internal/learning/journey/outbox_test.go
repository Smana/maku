// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeSender struct {
	mu       sync.Mutex
	fail     bool
	received []string
}

func (f *fakeSender) SendEpisode(_ context.Context, ev Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("learning api unreachable")
	}
	f.received = append(f.received, ev.ID)
	return nil
}

func TestOutboxPreservesOrderCapsAndRecoversFromOutage(t *testing.T) {
	sender := &fakeSender{fail: true}
	ob := NewOutbox(OutboxOptions{
		Sender:        sender,
		Capacity:      2,
		RetryInterval: 10 * time.Millisecond,
	})

	mk := func(id string) Event {
		return Event{
			ID: id, Repository: "acme/app", DataClass: DataClassPublic,
			Stage: StageVerify, EventType: EventCheckFailed, ActorStanding: StandingSystem,
			SourceRef: "pr:" + id, SourceHash: SourceDigest(id),
			OccurredAt: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		}
	}

	if !ob.Enqueue(mk("e1")) || !ob.Enqueue(mk("e2")) {
		t.Fatal("first two events should enqueue")
	}
	// Duplicate ID dedupes cleanly without consuming extra slot.
	if !ob.Enqueue(mk("e1")) {
		t.Fatal("duplicate id should be accepted idempotently")
	}
	// Third distinct event drops cleanly without blocking when capacity=2.
	if ob.Enqueue(mk("e3")) {
		t.Fatal("third event should drop when outbox is full")
	}

	// Outage fails flush without dropping queued items.
	if err := ob.Flush(t.Context()); err == nil {
		t.Fatal("expected flush error during outage")
	}
	q, del, drop, fail := ob.Stats()
	if q != 2 || del != 0 || drop != 1 || fail != 1 {
		t.Fatalf("stats during outage = (q=%d del=%d drop=%d fail=%d), want (2,0,1,1)", q, del, drop, fail)
	}

	// Once recovered, flush replays oldest-first exactly once.
	sender.mu.Lock()
	sender.fail = false
	sender.mu.Unlock()
	if err := ob.Flush(t.Context()); err != nil {
		t.Fatalf("Flush after recovery: %v", err)
	}
	if !slices.Equal(sender.received, []string{"e1", "e2"}) {
		t.Fatalf("delivered order = %v, want [e1 e2]", sender.received)
	}
	q, del, _, _ = ob.Stats()
	if q != 0 || del != 2 {
		t.Fatalf("stats after recovery = (q=%d del=%d), want (0,2)", q, del)
	}
}
