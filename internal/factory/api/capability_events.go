// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/capability"
)

// CapabilityEventsRoute receives allowlisted automated diagnostic triggers (e.g. verified RunLore alerts).
const CapabilityEventsRoute = "POST /v1/capability-events"

// CapabilityEventRequest triggers one pre-authorized, read-only diagnostic binding on an open task.
type CapabilityEventRequest struct {
	EventID   string `json:"eventID"`
	Task      string `json:"task"`
	BindingID string `json:"bindingID"`
	AlertName string `json:"alertName,omitempty"`
}

func (s *Server) capabilityEvent(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	if s.Capabilities == nil || len(cfg.CapabilityEvents) == 0 {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	if p.Kind != envelope.ActorSystem && !p.Internal {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusForbidden, "system_principal_required")
		return
	}
	var in CapabilityEventRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCapActionBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() || strings.TrimSpace(in.EventID) == "" || !envelope.ValidID(in.Task) || !capwire.ValidID(in.BindingID) {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusBadRequest, "bad_event")
		return
	}

	matched := false
	for _, rule := range cfg.CapabilityEvents {
		if rule.Principal == p.ID && rule.BindingID == in.BindingID {
			if len(rule.AlertNames) == 0 || slices.Contains(rule.AlertNames, in.AlertName) {
				matched = true
				break
			}
		}
	}
	if !matched {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	}
	if s.Stopped != nil && s.Stopped(ctx) {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusServiceUnavailable, "kill_switch")
		return
	}
	t, found, err := s.existing(ctx, in.Task)
	if err != nil {
		s.Metrics.CapabilityAction(ctx, "event", "error")
		refuse(w, http.StatusServiceUnavailable, "tasks_unavailable")
		return
	}
	if !found {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusNotFound, "unknown_task")
		return
	}
	b, ok := cfg.Capability(in.BindingID)
	if !ok || !strings.EqualFold(b.Repository, t.Spec.Repository) {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	}
	rc := cfg.RepositoryFor(t.Spec.Repository)
	if rc == nil || s.Capabilities.ReviewedProof == nil || s.Capabilities.Ledger == nil {
		s.Metrics.CapabilityAction(ctx, "event", "error")
		refuse(w, http.StatusServiceUnavailable, "capabilities_unavailable")
		return
	}
	proof, proofErr := s.Capabilities.ReviewedProof(ctx, t.Spec.Repository, rc.Maintainers)
	proofValid := proofErr == nil && proof.Factory == cfg.Factory
	roomID := taskRoomID(t)
	roomUID, roomOpen := string(t.UID), true
	if s.Capabilities.RoomOpen != nil {
		var rerr error
		roomUID, roomOpen, rerr = s.Capabilities.RoomOpen(ctx, roomID)
		if rerr != nil {
			s.Metrics.CapabilityAction(ctx, "event", "error")
			refuse(w, http.StatusServiceUnavailable, "room_unavailable")
			return
		}
	}

	subject := capwire.Subject{Issuer: "system", Sub: p.ID, Kind: "system"}
	scope := buildScope(t, roomID, roomUID, b)
	grant, err := capability.ResolveEvent(capability.Facts{
		Factory:    cfg.Factory,
		Subject:    subject,
		Binding:    b,
		Proof:      proof,
		ProofValid: proofValid,
		TaskLive:   !factoryv1.TerminalPhase(t.Status.Phase),
		RoomOpen:   roomOpen,
		Scope:      scope,
	}, s.capNow())
	if err != nil {
		s.Metrics.CapabilityAction(ctx, "event", "refused")
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	}
	receipt, err := s.Capabilities.Ledger.ProposeCapability(ctx, capwire.Proposal{
		Grant:         grant,
		RequestID:     "evt:" + strings.TrimSpace(in.EventID),
		OriginIssuer:  subject.Issuer,
		OriginSub:     subject.Sub,
		OriginKind:    "system",
		BindingID:     b.ID,
		ReviewedMerge: proof.Merge,
		ReviewedAt:    proof.ReviewedAt,
	})
	if err != nil {
		s.Metrics.CapabilityAction(ctx, "event", "conflict")
		refuse(w, http.StatusConflict, "capability_conflict")
		return
	}
	if receipt.Created && s.Capabilities.Coordinator != nil {
		if err := s.Capabilities.Coordinator.Start(ctx, receipt.ID); err != nil {
			s.Metrics.CapabilityAction(ctx, "event", "error")
			reply(w, http.StatusAccepted, map[string]any{"receipt": receipt, "started": false})
			return
		}
	}
	s.Metrics.CapabilityAction(ctx, "event", "ok")
	reply(w, http.StatusOK, map[string]any{"receipt": receipt, "started": receipt.Created})
}
