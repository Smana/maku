// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

// Ledger is the subset of the broker capability ledger Coordinator requires (*rooms.Client implements it).
type Ledger interface {
	Capability(ctx context.Context, id string) (capwire.Record, error)
	MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error)
	OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error)
	ReleaseCapability(ctx context.Context, m capwire.Move, findingBytes []byte) (capwire.Receipt, error)
}

// Rechecker re-verifies live platform config, repo opt-in, task liveness, and kill switch before
// dispatch, redemption, renewal, and release.
type Rechecker interface {
	Recheck(ctx context.Context, g capwire.Grant) (capwire.Binding, error)
}

// Coordinator manages provider dispatch, online grant redemption & 10-second lease renewal,
// cancellation, and recovery reconciliation for uncertain outcomes.
type Coordinator struct {
	Ledger    Ledger
	Rechecker Rechecker
	// ProviderFor resolves the mTLS client for a registered provider ID.
	ProviderFor func(providerID string) (Provider, bool)
	Now         func() time.Time
	Lease       time.Duration
	Logger      *slog.Logger
}

func (c *Coordinator) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *Coordinator) lease() time.Duration {
	if c.Lease > 0 {
		return c.Lease
	}
	return capwire.DefaultLeaseDuration
}

func (c *Coordinator) log() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func newOperationID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("capability: generate operation id: %w", err)
	}
	return "op_" + hex.EncodeToString(buf[:]), nil
}

// Redeem verifies the calling provider's mTLS peer identity, rechecks live grant facts, and
// atomically reserves the operation in the broker ledger. Only a winning reservation (Created == true)
// yields a Permit.
func (c *Coordinator) Redeem(ctx context.Context, peer string, d capwire.Dispatch) (capwire.Permit, error) {
	if peer == "" || d.GrantID == "" || d.OperationID == "" {
		return capwire.Permit{}, ErrDenied
	}
	rec, err := c.Ledger.Capability(ctx, d.GrantID)
	if err != nil {
		return capwire.Permit{}, err
	}
	now := c.now()
	if rec.Receipt.State != capwire.GrantActive || !rec.Grant.ExpiresAt.After(now) {
		return capwire.Permit{}, ErrDenied
	}
	if rec.Grant.ScopeDigest != d.ScopeDigest || rec.Grant.InputDigest != d.InputDigest {
		return capwire.Permit{}, ErrConflict
	}
	binding, err := c.Rechecker.Recheck(ctx, rec.Grant)
	if err != nil {
		return capwire.Permit{}, err
	}
	if binding.TargetSpec.PeerIdentity != peer {
		return capwire.Permit{}, ErrPeerMismatch
	}
	if binding.TargetSpec.MappingDigest != d.MappingDigest {
		return capwire.Permit{}, ErrConflict
	}
	if capwire.ScopeDigest(binding) != rec.Grant.ScopeDigest {
		return capwire.Permit{}, ErrConflict
	}

	receipt, err := c.Ledger.MoveCapability(ctx, capwire.Move{
		GrantID:     d.GrantID,
		Action:      capwire.MoveReserve,
		ActorKind:   "system",
		ActorSub:    peer,
		OperationID: d.OperationID,
		ProviderID:  binding.TargetSpec.Provider,
		ScopeDigest: rec.Grant.ScopeDigest,
		InputDigest: rec.Grant.InputDigest,
	})
	if err != nil {
		return capwire.Permit{}, err
	}
	if !receipt.Created {
		return capwire.Permit{}, ErrConflict
	}

	leaseUntil := now.Add(c.lease())
	if rec.Grant.ExpiresAt.Before(leaseUntil) {
		leaseUntil = rec.Grant.ExpiresAt
	}
	return capwire.Permit{
		OperationID:    d.OperationID,
		LeaseUntil:     leaseUntil,
		Deadline:       rec.Grant.ExpiresAt,
		MaxResultBytes: rec.Grant.MaxResultBytes,
	}, nil
}

// Renew extends an active reserved operation's execution lease (capped at Grant.ExpiresAt)
// without consuming another call or extending the grant deadline.
func (c *Coordinator) Renew(ctx context.Context, peer, grantID, operationID string) (capwire.Permit, error) {
	if peer == "" || grantID == "" || operationID == "" {
		return capwire.Permit{}, ErrDenied
	}
	rec, err := c.Ledger.Capability(ctx, grantID)
	if err != nil {
		return capwire.Permit{}, err
	}
	now := c.now()
	if rec.Receipt.State != capwire.GrantActive || !rec.Grant.ExpiresAt.After(now) {
		return capwire.Permit{}, ErrDenied
	}
	var opFound bool
	for _, op := range rec.Operations {
		if op.OperationID == operationID && op.State == capwire.OpReserved {
			opFound = true
			break
		}
	}
	if !opFound {
		return capwire.Permit{}, ErrDenied
	}
	binding, err := c.Rechecker.Recheck(ctx, rec.Grant)
	if err != nil {
		return capwire.Permit{}, err
	}
	if binding.TargetSpec.PeerIdentity != peer || capwire.ScopeDigest(binding) != rec.Grant.ScopeDigest {
		return capwire.Permit{}, ErrDenied
	}
	leaseUntil := now.Add(c.lease())
	if rec.Grant.ExpiresAt.Before(leaseUntil) {
		leaseUntil = rec.Grant.ExpiresAt
	}
	return capwire.Permit{
		OperationID:    operationID,
		LeaseUntil:     leaseUntil,
		Deadline:       rec.Grant.ExpiresAt,
		MaxResultBytes: rec.Grant.MaxResultBytes,
	}, nil
}

// Handler returns the dedicated factory mTLS HTTP handler serving provider online redemption and renewal.
func (c *Coordinator) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/capabilities/redeem", c.handleRedeem)
	mux.HandleFunc("POST /v1/capabilities/renew", c.handleRenew)
	return mux
}

func (c *Coordinator) handleRedeem(w http.ResponseWriter, r *http.Request) {
	peer := PeerIdentityFromRequest(r)
	if peer == "" {
		http.Error(w, "client certificate required", http.StatusUnauthorized)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, capwire.MaxProviderBodyBytes+1))
	if err != nil || len(raw) > capwire.MaxProviderBodyBytes {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var d capwire.Dispatch
	if err := decodeStrictJSON(raw, &d); err != nil {
		http.Error(w, "invalid dispatch", http.StatusBadRequest)
		return
	}
	permit, err := c.Redeem(r.Context(), peer, d)
	if err != nil {
		writeCoordError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(permit)
}

func (c *Coordinator) handleRenew(w http.ResponseWriter, r *http.Request) {
	peer := PeerIdentityFromRequest(r)
	if peer == "" {
		http.Error(w, "client certificate required", http.StatusUnauthorized)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, capwire.MaxProviderBodyBytes+1))
	if err != nil || len(raw) > capwire.MaxProviderBodyBytes {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var req capwire.RenewRequest
	if err := decodeStrictJSON(raw, &req); err != nil {
		http.Error(w, "invalid renewal", http.StatusBadRequest)
		return
	}
	permit, err := c.Renew(r.Context(), peer, req.GrantID, req.OperationID)
	if err != nil {
		writeCoordError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(permit)
}

func writeCoordError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrPeerMismatch), errors.Is(err, ErrDenied):
		http.Error(w, "denied", http.StatusForbidden)
	case errors.Is(err, ErrConflict):
		http.Error(w, "conflict", http.StatusConflict)
	case errors.Is(err, ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	default:
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}
}

// Start loads grantID, rechecks live facts, dispatches one opaque operation ID to its configured
// provider, records the outcome (or unknown on uncertain delivery), and releases a schema-checked
// finding to the room when the grant remains active.
func (c *Coordinator) Start(ctx context.Context, grantID string) error {
	rec, err := c.Ledger.Capability(ctx, grantID)
	if err != nil {
		return err
	}
	now := c.now()
	if rec.Receipt.State != capwire.GrantActive || !rec.Grant.ExpiresAt.After(now) {
		return ErrDenied
	}
	binding, err := c.Rechecker.Recheck(ctx, rec.Grant)
	if err != nil {
		return err
	}
	if capwire.ScopeDigest(binding) != rec.Grant.ScopeDigest {
		return ErrConflict
	}
	prov, ok := c.ProviderFor(binding.TargetSpec.Provider)
	if !ok {
		return fmt.Errorf("capability: no provider registered for %q: %w", binding.TargetSpec.Provider, ErrUnavailable)
	}
	opID, err := newOperationID()
	if err != nil {
		return err
	}
	dispatch := capwire.Dispatch{
		GrantID:       grantID,
		OperationID:   opID,
		Scope:         rec.Grant.Scope,
		Inputs:        rec.Grant.Inputs,
		InputDigest:   rec.Grant.InputDigest,
		ScopeDigest:   rec.Grant.ScopeDigest,
		MappingDigest: binding.TargetSpec.MappingDigest,
		Deadline:      rec.Grant.ExpiresAt,
	}

	res, execErr := prov.Execute(ctx, dispatch)
	if execErr != nil {
		// Distinguish pre-reservation failure from uncertain post-reservation delivery.
		latest, gerr := c.Ledger.Capability(ctx, grantID)
		if gerr == nil {
			for _, op := range latest.Operations {
				if op.OperationID == opID && op.State == capwire.OpReserved {
					_, _ = c.Ledger.MoveCapability(ctx, capwire.Move{
						GrantID:     grantID,
						Action:      capwire.MoveUnknown,
						ActorKind:   "system",
						ActorSub:    "factory",
						OperationID: opID,
						ProviderID:  binding.TargetSpec.Provider,
						Reason:      "dispatch_uncertain",
					})
				}
			}
		}
		return execErr
	}

	return c.settleResult(ctx, rec, binding, res, false)
}

// Stop revokes grantID in the broker ledger and immediately requests cancellation at the provider.
// Repeated calls are safe and idempotent.
func (c *Coordinator) Stop(ctx context.Context, grantID string, actor capwire.Subject, reason string) error {
	rec, err := c.Ledger.Capability(ctx, grantID)
	if err != nil {
		return err
	}
	actorKind := actor.Kind
	if actorKind == "" {
		actorKind = "system"
	}
	_, revokeErr := c.Ledger.MoveCapability(ctx, capwire.Move{
		GrantID:     grantID,
		Action:      capwire.MoveRevoke,
		ActorIssuer: actor.Issuer,
		ActorSub:    actor.Sub,
		ActorKind:   actorKind,
		Reason:      reason,
	})
	var cancelErr error
	if prov, ok := c.ProviderFor(rec.Grant.Scope.Provider); ok {
		cancelErr = prov.Cancel(ctx, grantID)
	}
	return errors.Join(revokeErr, cancelErr)
}

// Recover sweeps open capability grants in pages of 100, expires past-deadline grants, and
// reconciles reserved/unknown operations by calling Provider.Observe. Late results for revoked or
// expired grants are recorded as settled outcomes but never released to the room.
func (c *Coordinator) Recover(ctx context.Context) error {
	var errs []error
	after := ""
	now := c.now()
	for {
		recs, err := c.Ledger.OpenCapabilities(ctx, after, 100)
		if err != nil {
			return err
		}
		if len(recs) == 0 {
			break
		}
		for _, rec := range recs {
			after = rec.Receipt.ID
			if (rec.Receipt.State == capwire.GrantPending || rec.Receipt.State == capwire.GrantActive) && !rec.Grant.ExpiresAt.After(now) {
				if _, err := c.Ledger.MoveCapability(ctx, capwire.Move{
					GrantID:   rec.Receipt.ID,
					Action:    capwire.MoveExpire,
					ActorKind: "system",
					ActorSub:  "factory",
					Reason:    "expired",
				}); err != nil {
					errs = append(errs, err)
				} else {
					rec.Receipt.State = capwire.GrantExpired
				}
			}
			prov, ok := c.ProviderFor(rec.Grant.Scope.Provider)
			if !ok {
				continue
			}
			for _, op := range rec.Operations {
				if op.State != capwire.OpReserved && op.State != capwire.OpUnknown {
					continue
				}
				res, oerr := prov.Observe(ctx, op.OperationID)
				if oerr != nil {
					errs = append(errs, oerr)
					continue
				}
				if res.State == capwire.OpReserved || res.State == "" {
					continue
				}
				binding, berr := c.Rechecker.Recheck(ctx, rec.Grant)
				if berr != nil && rec.Receipt.State == capwire.GrantActive {
					// Record terminal outcome even if policy recheck failed, withholding release.
					_, merr := c.Ledger.MoveCapability(ctx, capwire.Move{
						GrantID:       rec.Receipt.ID,
						Action:        capwire.MoveReconcile,
						ActorKind:     "system",
						ActorSub:      "factory",
						OperationID:   op.OperationID,
						AttemptID:     res.AttemptID,
						ProviderID:    rec.Grant.Scope.Provider,
						OutcomeState:  res.State,
						Reason:        res.Reason,
						CorrelationID: res.CorrelationID,
						Schema:        res.Schema,
						FindingDigest: res.FindingDigest,
					})
					if merr != nil {
						errs = append(errs, merr)
					}
					continue
				}
				if serr := c.settleResult(ctx, rec, binding, res, true); serr != nil {
					errs = append(errs, serr)
				}
			}
		}
		if len(recs) < 100 {
			break
		}
	}
	return errors.Join(errs...)
}

func (c *Coordinator) settleResult(ctx context.Context, rec capwire.Record, binding capwire.Binding, res capwire.Result, reconcile bool) error {
	action := capwire.MoveComplete
	if reconcile {
		action = capwire.MoveReconcile
	}
	outcomeState := res.State
	if outcomeState == "" {
		outcomeState = capwire.OpFailed
	}

	var validFinding bool
	var findingDigest string
	if outcomeState == capwire.OpCompleted && len(res.FindingBytes) > 0 {
		f, err := capwire.DecodeFinding(rec.Grant.Output, res.FindingBytes, rec.Grant.MaxResultBytes)
		if err != nil {
			c.log().Warn("capability finding rejected by factory validation", "grant", rec.Receipt.ID, "op", res.OperationID, "err", err)
			outcomeState = capwire.OpHeld
			res.Reason = "invalid_finding"
		} else {
			validFinding = true
			findingDigest = f.Digest
		}
	}

	if _, err := c.Ledger.MoveCapability(ctx, capwire.Move{
		GrantID:       rec.Receipt.ID,
		Action:        action,
		ActorKind:     "system",
		ActorSub:      "factory",
		OperationID:   res.OperationID,
		AttemptID:     res.AttemptID,
		ProviderID:    rec.Grant.Scope.Provider,
		OutcomeState:  outcomeState,
		Reason:        res.Reason,
		CorrelationID: res.CorrelationID,
		Schema:        rec.Grant.Output,
		FindingDigest: findingDigest,
	}); err != nil {
		return err
	}

	if !validFinding {
		return nil
	}
	// Reload latest grant state so a revocation or expiry during dispatch blocks release.
	latest, err := c.Ledger.Capability(ctx, rec.Receipt.ID)
	if err != nil {
		return err
	}
	if latest.Receipt.State != capwire.GrantActive || !latest.Grant.ExpiresAt.After(c.now()) {
		return nil
	}
	// Re-verify live policy before releasing to the shared room.
	if binding.ID == "" {
		if b, err := c.Rechecker.Recheck(ctx, latest.Grant); err != nil || capwire.ScopeDigest(b) != latest.Grant.ScopeDigest {
			return nil
		}
	}
	_, err = c.Ledger.ReleaseCapability(ctx, capwire.Move{
		GrantID:       rec.Receipt.ID,
		Action:        capwire.MoveRelease,
		ActorKind:     "system",
		ActorSub:      "factory",
		OperationID:   res.OperationID,
		FindingDigest: findingDigest,
		Destination:   rec.Grant.Scope.Room,
	}, res.FindingBytes)
	if err != nil && !strings.Contains(err.Error(), "conflict") {
		return err
	}
	return nil
}
