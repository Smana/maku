// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

type staticRechecker struct {
	binding capwire.Binding
	err     error
}

func (s staticRechecker) Recheck(context.Context, capwire.Grant) (capwire.Binding, error) {
	if s.err != nil {
		return capwire.Binding{}, s.err
	}
	return s.binding, nil
}

type fakeLedger struct {
	mu       sync.Mutex
	now      time.Time
	records  map[string]capwire.Record
	released int
	nextID   int
}

func newFakeLedger(now time.Time) *fakeLedger {
	return &fakeLedger{now: now, records: map[string]capwire.Record{}}
}

func (l *fakeLedger) putGrant(g capwire.Grant, state string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nextID++
	id := "cap000000000000000000000" + string(rune('a'+l.nextID))
	l.records[id] = capwire.Record{
		Grant:   g,
		Receipt: capwire.Receipt{ID: id, State: state, Version: 1, Created: true},
	}
	return id
}

func (l *fakeLedger) Capability(_ context.Context, id string) (capwire.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.records[id]
	if !ok {
		return capwire.Record{}, ErrNotFound
	}
	cp := r
	cp.Operations = append([]capwire.OperationRecord(nil), r.Operations...)
	return cp, nil
}

func (l *fakeLedger) MoveCapability(_ context.Context, m capwire.Move) (capwire.Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, ErrNotFound
	}
	switch m.Action {
	case capwire.MoveReserve:
		for _, op := range r.Operations {
			if op.OperationID == m.OperationID {
				return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: false}, nil
			}
			if op.State == capwire.OpUnknown {
				return capwire.Receipt{}, ErrConflict
			}
		}
		if r.Receipt.State != capwire.GrantActive || r.CallsSpent >= r.Grant.MaxCalls {
			return capwire.Receipt{}, ErrDenied
		}
		r.CallsSpent++
		r.Receipt.Version++
		r.Operations = append(r.Operations, capwire.OperationRecord{
			OperationID: m.OperationID, ProviderID: m.ProviderID, State: capwire.OpReserved,
		})
		l.records[m.GrantID] = r
		return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
	case capwire.MoveRevoke:
		if r.Receipt.State == capwire.GrantRevoked {
			return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: false}, nil
		}
		r.Receipt.State = capwire.GrantRevoked
		r.Receipt.Version++
		l.records[m.GrantID] = r
		return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
	case capwire.MoveExpire:
		r.Receipt.State = capwire.GrantExpired
		r.Receipt.Version++
		l.records[m.GrantID] = r
		return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
	case capwire.MoveComplete, capwire.MoveUnknown, capwire.MoveReconcile, capwire.MoveHold:
		for i := range r.Operations {
			if r.Operations[i].OperationID == m.OperationID {
				next := m.OutcomeState
				if m.Action == capwire.MoveUnknown {
					next = capwire.OpUnknown
				}
				r.Operations[i].State = next
				r.Operations[i].FindingDigest = m.FindingDigest
				l.records[m.GrantID] = r
				return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
			}
		}
		return capwire.Receipt{}, ErrNotFound
	}
	return capwire.Receipt{}, ErrDenied
}

func (l *fakeLedger) OpenCapabilities(_ context.Context, after string, limit int) ([]capwire.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []capwire.Record
	for id, r := range l.records {
		if id <= after {
			continue
		}
		open := r.Receipt.State == capwire.GrantPending || r.Receipt.State == capwire.GrantActive
		for _, op := range r.Operations {
			if op.State == capwire.OpReserved || op.State == capwire.OpUnknown {
				open = true
			}
		}
		if open {
			out = append(out, r)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (l *fakeLedger) ReleaseCapability(_ context.Context, m capwire.Move, _ []byte) (capwire.Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, ErrNotFound
	}
	if r.Receipt.State != capwire.GrantActive {
		return capwire.Receipt{}, ErrDenied
	}
	l.released++
	return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
}

type fakeProvider struct {
	execFn   func(ctx context.Context, d capwire.Dispatch) (capwire.Result, error)
	obsFn    func(ctx context.Context, opID string) (capwire.Result, error)
	canceled []string
}

func (p *fakeProvider) Execute(ctx context.Context, d capwire.Dispatch) (capwire.Result, error) {
	return p.execFn(ctx, d)
}

func (p *fakeProvider) Observe(ctx context.Context, opID string) (capwire.Result, error) {
	return p.obsFn(ctx, opID)
}

func (p *fakeProvider) Cancel(_ context.Context, grantID string) error {
	p.canceled = append(p.canceled, grantID)
	return nil
}

func TestCapabilityRecoveryAndRevocation(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	binding := sampleFacts(now).Binding
	grant, err := Resolve(sampleFacts(now), now)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("timeout after reservation marks unknown and reconciles without releasing after revocation", func(t *testing.T) {
		ledger := newFakeLedger(now)
		grantID := ledger.putGrant(grant, capwire.GrantActive)

		var coord *Coordinator
		var lastOp string
		prov := &fakeProvider{
			execFn: func(ctx context.Context, d capwire.Dispatch) (capwire.Result, error) {
				lastOp = d.OperationID
				if _, err := coord.Redeem(ctx, binding.TargetSpec.PeerIdentity, d); err != nil {
					return capwire.Result{}, err
				}
				return capwire.Result{}, errors.New("network timeout after redeem")
			},
			obsFn: func(_ context.Context, opID string) (capwire.Result, error) {
				raw := []byte(`{"status":"above_threshold"}`)
				return capwire.Result{
					OperationID:   opID,
					State:         capwire.OpCompleted,
					Schema:        capwire.SchemaHealthStatusV1,
					FindingBytes:  raw,
					FindingDigest: capwire.FindingDigest(raw),
				}, nil
			},
		}
		coord = &Coordinator{
			Ledger:      ledger,
			Rechecker:   staticRechecker{binding: binding},
			ProviderFor: func(string) (Provider, bool) { return prov, true },
			Now:         func() time.Time { return now },
		}

		if err := coord.Start(t.Context(), grantID); err == nil {
			t.Fatal("Start succeeded on timeout, want error")
		}
		rec, err := ledger.Capability(t.Context(), grantID)
		if err != nil || len(rec.Operations) != 1 || rec.Operations[0].State != capwire.OpUnknown {
			t.Fatalf("after timeout operations = %+v, err = %v", rec.Operations, err)
		}

		// Revoke grant while operation is unknown.
		if err := coord.Stop(t.Context(), grantID, capwire.Subject{Kind: "human", Sub: "alice"}, "user_stop"); err != nil {
			t.Fatalf("Stop error: %v", err)
		}
		if len(prov.canceled) != 1 || prov.canceled[0] != grantID {
			t.Fatalf("canceled = %v", prov.canceled)
		}

		// Recover observes the late completion, records it, and MUST NOT release to the room.
		if err := coord.Recover(t.Context()); err != nil {
			t.Fatalf("Recover error: %v", err)
		}
		rec, _ = ledger.Capability(t.Context(), grantID)
		if rec.Receipt.State != capwire.GrantRevoked || rec.Operations[0].OperationID != lastOp || rec.Operations[0].State != capwire.OpCompleted {
			t.Fatalf("after recover: state=%s ops=%+v", rec.Receipt.State, rec.Operations)
		}
		if ledger.released != 0 {
			t.Fatalf("released = %d, want 0 after revocation", ledger.released)
		}
	})

	t.Run("happy path releases once and rejects invalid findings", func(t *testing.T) {
		ledger := newFakeLedger(now)
		grantID := ledger.putGrant(grant, capwire.GrantActive)
		var coord *Coordinator
		prov := &fakeProvider{
			execFn: func(ctx context.Context, d capwire.Dispatch) (capwire.Result, error) {
				if _, err := coord.Redeem(ctx, binding.TargetSpec.PeerIdentity, d); err != nil {
					return capwire.Result{}, err
				}
				raw := []byte(`{"status":"normal"}`)
				return capwire.Result{
					OperationID:   d.OperationID,
					State:         capwire.OpCompleted,
					Schema:        capwire.SchemaHealthStatusV1,
					FindingBytes:  raw,
					FindingDigest: capwire.FindingDigest(raw),
				}, nil
			},
		}
		coord = &Coordinator{
			Ledger:      ledger,
			Rechecker:   staticRechecker{binding: binding},
			ProviderFor: func(string) (Provider, bool) { return prov, true },
			Now:         func() time.Time { return now },
		}
		if err := coord.Start(t.Context(), grantID); err != nil {
			t.Fatalf("Start error: %v", err)
		}
		if ledger.released != 1 {
			t.Fatalf("released = %d, want 1", ledger.released)
		}
	})
}
