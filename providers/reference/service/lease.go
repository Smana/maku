// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"sync"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

// Redeemer is the factory mTLS online redemption & renewal client used by the provider.
type Redeemer interface {
	Redeem(ctx context.Context, d capwire.Dispatch) (capwire.Permit, error)
	Renew(ctx context.Context, grantID, operationID string) (capwire.Permit, error)
}

// superviseLease runs fn under a context that renews every renewInterval and cancels immediately
// if the lease reaches LeaseUntil without a successful renewal, even while cached cloud
// credentials remain valid.
func superviseLease(
	parent context.Context,
	redeemer Redeemer,
	grantID, operationID string,
	initial capwire.Permit,
	renewInterval time.Duration,
	now func() time.Time,
	fn func(ctx context.Context) (capwire.Result, error),
) (capwire.Result, error) {
	if renewInterval <= 0 {
		renewInterval = capwire.DefaultRenewInterval
	}
	if now == nil {
		now = time.Now
	}

	execCtx, cancel := context.WithCancel(parent)
	defer cancel()

	remaining := initial.LeaseUntil.Sub(now().UTC())
	if remaining <= 0 {
		cancel()
		return fn(execCtx)
	}

	leaseUntil := initial.LeaseUntil
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(renewInterval)
		defer ticker.Stop()
		expiryTimer := time.NewTimer(remaining)
		defer expiryTimer.Stop()

		for {
			select {
			case <-done:
				return
			case <-execCtx.Done():
				return
			case <-expiryTimer.C:
				cancel()
				return
			case <-ticker.C:
				p, err := redeemer.Renew(execCtx, grantID, operationID)
				if err != nil {
					if !leaseUntil.After(now().UTC()) {
						cancel()
						return
					}
					continue
				}
				if p.LeaseUntil.After(leaseUntil) {
					leaseUntil = p.LeaseUntil
					nextRem := leaseUntil.Sub(now().UTC())
					if nextRem <= 0 {
						cancel()
						return
					}
					if !expiryTimer.Stop() {
						select {
						case <-expiryTimer.C:
						default:
						}
					}
					expiryTimer.Reset(nextRem)
				}
			}
		}
	}()

	res, err := fn(execCtx)
	close(done)
	wg.Wait()
	return res, err
}
