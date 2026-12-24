// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/capability"
	"github.com/Smana/maku/internal/factory/config"
)

// CapabilityRoutes registers the factory's human-web capability action and pending-review routes.
const (
	CapabilitiesRoute        = "POST /v1/tasks/{task}/capabilities"
	PendingCapabilitiesRoute = "GET /v1/capabilities/pending"
	maxCapActionBody         = 32 << 10
)

// CapabilityBackend bundles the ledger, coordinator, opt-in verifier, and signing key needed by
// the factory's capability routes. When nil on Server, capability routes return 404.
type CapabilityBackend struct {
	Ledger interface {
		ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error)
		Capability(ctx context.Context, id string) (capwire.Record, error)
		MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error)
		OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error)
		CapabilitiesByRoom(ctx context.Context, roomID string, limit int) ([]capwire.Record, error)
	}
	Coordinator interface {
		Start(ctx context.Context, grantID string) error
		Stop(ctx context.Context, grantID string, actor capwire.Subject, reason string) error
	}
	// ReviewedProof returns the repository's verified default-branch opt-in proof.
	ReviewedProof func(ctx context.Context, repo string, maintainers []string) (capwire.Proof, error)
	// RoomOpen reports whether roomID exists, is unsealed, and returns its immutable room UID.
	RoomOpen func(ctx context.Context, roomID string) (roomUID string, open bool, err error)
	// RepoReadable reports whether principal p currently has read access to repository on GitHub.
	RepoReadable func(ctx context.Context, p authn.Principal, repository string) (bool, error)
	// PreviewKey returns the mounted HMAC signing key shared across factory replicas.
	PreviewKey func() ([]byte, error)
	// WebClientIDs returns client IDs allowed to submit browser-originated capability actions.
	// When nil/empty, any non-sponsored human principal verified by Auth is accepted.
	WebClientIDs func() []string
	// Issuer names the verified human OIDC issuer recorded on grants and previews.
	Issuer func() string
}

// FilePreviewKey reads a mounted HMAC signing key at use so rotations require no restart.
func FilePreviewKey(path string) func() ([]byte, error) {
	return func() ([]byte, error) {
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return nil, err
		}
		key := []byte(strings.TrimSpace(string(raw)))
		if len(key) < 16 {
			return nil, errors.New("capability preview key must be at least 16 bytes")
		}
		return key, nil
	}
}

func (s *Server) capNow() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) capIssuer() string {
	if s.Capabilities != nil && s.Capabilities.Issuer != nil {
		if iss := s.Capabilities.Issuer(); iss != "" {
			return iss
		}
	}
	if s.Cfg != nil {
		if iss := s.Cfg.Current().API.HumanIssuer; iss != "" {
			return iss
		}
	}
	return "human"
}

func taskRoomID(t *factoryv1.Task) string {
	if t.Status.RoomRef != "" {
		return t.Status.RoomRef
	}
	return t.Name
}

func taskWorkflow(t *factoryv1.Task) string {
	if t.Status.Profile != nil {
		return t.Status.Profile.Name
	}
	return ""
}

func (s *Server) authenticateCapHuman(w http.ResponseWriter, r *http.Request) (authn.Principal, capwire.Subject, bool) {
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return authn.Principal{}, capwire.Subject{}, false
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return authn.Principal{}, capwire.Subject{}, false
	}
	if p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal {
		refuse(w, http.StatusForbidden, "web_human_required")
		return authn.Principal{}, capwire.Subject{}, false
	}
	if s.Capabilities.WebClientIDs != nil {
		allowed := s.Capabilities.WebClientIDs()
		if len(allowed) > 0 && !slices.Contains(allowed, p.ClientID) {
			refuse(w, http.StatusForbidden, "web_client_required")
			return authn.Principal{}, capwire.Subject{}, false
		}
	}
	sub := capwire.Subject{
		Issuer:    s.capIssuer(),
		Sub:       p.Sub,
		Kind:      "human",
		Groups:    slices.Clone(p.Groups),
		Sponsored: p.Sponsored,
	}
	return p, sub, true
}

func (s *Server) capabilityAction(w http.ResponseWriter, r *http.Request) {
	if s.Capabilities == nil {
		http.NotFound(w, r)
		return
	}
	p, subject, ok := s.authenticateCapHuman(w, r)
	if !ok {
		return
	}
	var in capwire.Action
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCapActionBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	taskName := r.PathValue("task")
	if !envelope.ValidID(taskName) {
		refuse(w, http.StatusNotFound, "unknown_task")
		return
	}

	ctx := r.Context()
	t, found, err := s.existing(ctx, taskName)
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "tasks_unavailable")
		return
	}
	if !found {
		refuse(w, http.StatusNotFound, "unknown_task")
		return
	}
	cfg := s.Cfg.Current()
	rc := cfg.RepositoryFor(t.Spec.Repository)
	if rc == nil {
		refuse(w, http.StatusNotFound, "unknown_task")
		return
	}
	if s.Capabilities.RepoReadable != nil {
		readable, err := s.Capabilities.RepoReadable(ctx, p, t.Spec.Repository)
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, "access_unverified")
			return
		}
		if !readable {
			refuse(w, http.StatusNotFound, "unknown_task")
			return
		}
	}

	roomID := taskRoomID(t)
	roomUID, roomOpen := string(t.UID), true
	if s.Capabilities.RoomOpen != nil {
		var rerr error
		roomUID, roomOpen, rerr = s.Capabilities.RoomOpen(ctx, roomID)
		if rerr != nil {
			refuse(w, http.StatusServiceUnavailable, "room_unavailable")
			return
		}
	}

	if s.Capabilities.Ledger == nil || s.Capabilities.PreviewKey == nil {
		refuse(w, http.StatusServiceUnavailable, "capabilities_unavailable")
		return
	}
	key, err := s.Capabilities.PreviewKey()
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "preview_key_unavailable")
		return
	}

	killEngaged := s.Stopped != nil && s.Stopped(ctx)
	var proof capwire.Proof
	var proofErr error
	if s.Capabilities.ReviewedProof != nil {
		proof, proofErr = s.Capabilities.ReviewedProof(ctx, t.Spec.Repository, rc.Maintainers)
	} else {
		proofErr = errors.New("opt-in verifier not configured")
	}
	proofValid := proofErr == nil && proof.Factory == cfg.Factory

	switch in.Kind {
	case capwire.ActionList:
		view, err := s.buildCapabilityView(ctx, cfg, t, roomID, roomUID, roomOpen, killEngaged, proof, proofValid, subject, key)
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, "capabilities_unavailable")
			return
		}
		reply(w, http.StatusOK, view)

	case capwire.ActionRequest:
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(6 * time.Minute))
		if killEngaged {
			refuse(w, http.StatusServiceUnavailable, "kill_switch")
			return
		}
		b, ok := cfg.Capability(in.BindingID)
		if !ok || !strings.EqualFold(b.Repository, t.Spec.Repository) {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		scope := buildScope(t, roomID, roomUID, b)
		scopeDigest := capwire.ScopeDigest(b)
		inputDigest := capwire.InputDigest(scope, in.Inputs)
		if !verifyCapabilityPreview(key, in, subject.Issuer, subject.Sub, scope, scopeDigest, inputDigest, s.capNow()) {
			refuse(w, http.StatusConflict, "stale_preview")
			return
		}
		facts := capability.Facts{
			Factory:     cfg.Factory,
			Subject:     subject,
			Binding:     b,
			Proof:       proof,
			ProofValid:  proofValid,
			RepoAccess:  true,
			RoomAccess:  true,
			TaskLive:    !factoryv1.TerminalPhase(t.Status.Phase),
			RoomOpen:    roomOpen,
			KillSwitch:  killEngaged,
			Outcome:     t.Spec.Outcome,
			Workflow:    taskWorkflow(t),
			Scope:       scope,
			Inputs:      in.Inputs,
			RunDeadline: time.Time{},
			KnownBinding: func(id string) bool {
				cand, exists := cfg.Capability(id)
				return exists && strings.EqualFold(cand.Repository, t.Spec.Repository)
			},
		}
		grant, err := capability.Resolve(facts, s.capNow())
		if errors.Is(err, capability.ErrUnavailable) {
			refuse(w, http.StatusServiceUnavailable, "capabilities_unavailable")
			return
		}
		if err != nil {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		receipt, err := s.Capabilities.Ledger.ProposeCapability(ctx, capwire.Proposal{
			Grant:         grant,
			RequestID:     in.RequestID,
			OriginIssuer:  subject.Issuer,
			OriginSub:     subject.Sub,
			OriginKind:    "human",
			BindingID:     b.ID,
			ReviewedMerge: proof.Merge,
			ReviewedAt:    proof.ReviewedAt,
		})
		if err != nil {
			s.Metrics.CapabilityAction(ctx, "request", "conflict")
			refuse(w, http.StatusConflict, "capability_conflict")
			return
		}
		s.Metrics.CapabilityAction(ctx, "request", "ok")
		msg := "Waiting on review before running."
		if receipt.State == capwire.GrantActive {
			msg = "Check started."
			if receipt.Created && s.Capabilities.Coordinator != nil {
				if serr := s.Capabilities.Coordinator.Start(ctx, receipt.ID); serr != nil {
					s.Metrics.CapabilityOperation(ctx, b.Operation, "failed")
					msg = "Check could not complete — ask your platform team."
				} else {
					s.Metrics.CapabilityOperation(ctx, b.Operation, "completed")
					msg = "Check complete — finding posted to the room."
				}
			}
		}
		view, _ := s.buildCapabilityView(ctx, cfg, t, roomID, roomUID, roomOpen, killEngaged, proof, proofValid, subject, key)
		view.Receipt = &receipt
		view.Message = msg
		reply(w, http.StatusOK, view)

	case capwire.ActionApprove, capwire.ActionReject:
		if in.Kind == capwire.ActionApprove {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(6 * time.Minute))
		}
		if killEngaged && in.Kind == capwire.ActionApprove {
			refuse(w, http.StatusServiceUnavailable, "kill_switch")
			return
		}
		if in.GrantID == "" || in.Version < 1 {
			refuse(w, http.StatusBadRequest, "bad_action")
			return
		}
		rec, err := s.Capabilities.Ledger.Capability(ctx, in.GrantID)
		if err != nil {
			refuse(w, http.StatusNotFound, "no_capability")
			return
		}
		if rec.Grant.Scope.Task != t.Name || rec.Grant.Scope.Room != roomID {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		b, ok := cfg.Capability(rec.Grant.Scope.BindingID)
		if !ok || !capability.CanReview(subject, b) {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		// Prevent self-approval on reviewed capabilities.
		if in.Kind == capwire.ActionApprove && rec.Grant.Requester.ActorKey() == subject.ActorKey() {
			s.Metrics.CapabilityAction(ctx, "approve", "refused")
			refuse(w, http.StatusForbidden, "self_approval_refused")
			return
		}
		if !verifyCapabilityPreview(key, in, subject.Issuer, subject.Sub, rec.Grant.Scope, rec.Grant.ScopeDigest, rec.Grant.InputDigest, s.capNow()) {
			refuse(w, http.StatusConflict, "stale_preview")
			return
		}
		moveAction := capwire.MoveApprove
		if in.Kind == capwire.ActionReject {
			moveAction = capwire.MoveDeny
		}
		receipt, err := s.Capabilities.Ledger.MoveCapability(ctx, capwire.Move{
			GrantID:            rec.Receipt.ID,
			ExpectedVersion:    in.Version,
			Action:             moveAction,
			ActorIssuer:        subject.Issuer,
			ActorSub:           subject.Sub,
			ActorKind:          "human",
			RequestID:          in.RequestID,
			ConfirmationDigest: in.Proof,
			ScopeDigest:        rec.Grant.ScopeDigest,
			InputDigest:        rec.Grant.InputDigest,
		})
		if err != nil {
			s.Metrics.CapabilityAction(ctx, in.Kind, "conflict")
			refuse(w, http.StatusConflict, "capability_conflict")
			return
		}
		s.Metrics.CapabilityAction(ctx, in.Kind, "ok")
		msg := "Request declined."
		if in.Kind == capwire.ActionApprove {
			msg = "Approved — check running."
			if receipt.Created && s.Capabilities.Coordinator != nil {
				if serr := s.Capabilities.Coordinator.Start(ctx, receipt.ID); serr != nil {
					s.Metrics.CapabilityOperation(ctx, b.Operation, "failed")
					msg = "Approved, but check could not complete — ask your platform team."
				} else {
					s.Metrics.CapabilityOperation(ctx, b.Operation, "completed")
					msg = "Approved — finding posted to the room."
				}
			}
		}
		view, _ := s.buildCapabilityView(ctx, cfg, t, roomID, roomUID, roomOpen, killEngaged, proof, proofValid, subject, key)
		view.Receipt = &receipt
		view.Message = msg
		reply(w, http.StatusOK, view)

	case capwire.ActionStop:
		if in.GrantID == "" {
			refuse(w, http.StatusBadRequest, "bad_action")
			return
		}
		rec, err := s.Capabilities.Ledger.Capability(ctx, in.GrantID)
		if err != nil {
			refuse(w, http.StatusNotFound, "no_capability")
			return
		}
		if rec.Grant.Scope.Task != t.Name || rec.Grant.Scope.Room != roomID {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		b, hasB := cfg.Capability(rec.Grant.Scope.BindingID)
		allowed := rec.Grant.Requester.ActorKey() == subject.ActorKey() || (hasB && capability.CanReview(subject, b))
		if !allowed {
			refuse(w, http.StatusForbidden, "not_permitted")
			return
		}
		if s.Capabilities.Coordinator != nil {
			_ = s.Capabilities.Coordinator.Stop(ctx, rec.Receipt.ID, subject, "user_stop")
		}
		s.Metrics.CapabilityAction(ctx, "stop", "ok")
		view, _ := s.buildCapabilityView(ctx, cfg, t, roomID, roomUID, roomOpen, killEngaged, proof, proofValid, subject, key)
		view.Message = "Cancellation requested."
		reply(w, http.StatusOK, view)

	default:
		refuse(w, http.StatusBadRequest, "bad_action")
	}
}

func (s *Server) pendingCapabilities(w http.ResponseWriter, r *http.Request) {
	if s.Capabilities == nil {
		reply(w, http.StatusOK, map[string]any{"items": []capwire.PendingReview{}})
		return
	}
	p, subject, ok := s.authenticateCapHuman(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cfg := s.Cfg.Current()
	if s.Capabilities.Ledger == nil {
		reply(w, http.StatusOK, map[string]any{"items": []capwire.PendingReview{}})
		return
	}
	open, err := s.Capabilities.Ledger.OpenCapabilities(ctx, "", 100)
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "capabilities_unavailable")
		return
	}
	now := s.capNow()
	items := []capwire.PendingReview{}
	for _, rec := range open {
		if rec.Receipt.State != capwire.GrantPending || !rec.Grant.ExpiresAt.After(now) {
			continue
		}
		b, exists := cfg.Capability(rec.Grant.Scope.BindingID)
		if !exists || !capability.CanReview(subject, b) {
			continue
		}
		if rec.Grant.Requester.ActorKey() == subject.ActorKey() {
			continue
		}
		if s.Capabilities.RepoReadable != nil {
			readable, rerr := s.Capabilities.RepoReadable(ctx, p, rec.Grant.Scope.Repository)
			if rerr != nil || !readable {
				continue
			}
		}
		opSpec, _ := capwire.LookupOperation(b.Operation)
		label := opSpec.ActionLabel
		if label == "" {
			label = b.Operation
		}
		items = append(items, capwire.PendingReview{
			GrantID:     rec.Receipt.ID,
			Room:        rec.Grant.Scope.Room,
			Repository:  rec.Grant.Scope.Repository,
			BindingID:   b.ID,
			Operation:   b.Operation,
			Target:      b.Target,
			Environment: b.TargetSpec.Environment,
			What:        fmt.Sprintf("Approve %s on %s (%s)", strings.ToLower(label), b.Target, b.TargetSpec.Environment),
			Why:         fmt.Sprintf("Requested by %s in room %s", rec.Grant.Requester.Sub, rec.Grant.Scope.Room),
			RequestedBy: rec.Grant.Requester.Sub,
			ExpiresAt:   rec.Grant.ExpiresAt,
			CreatedAt:   rec.CreatedAt,
		})
	}
	reply(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) buildCapabilityView(
	ctx context.Context,
	cfg *config.Config,
	t *factoryv1.Task,
	roomID, roomUID string,
	roomOpen, killEngaged bool,
	proof capwire.Proof,
	proofValid bool,
	subject capwire.Subject,
	key []byte,
) (capwire.View, error) {
	view := capwire.View{
		Actions: []capwire.ActionItem{},
		Grants:  []capwire.GrantView{},
	}
	bindings := cfg.CapabilitiesForRepo(t.Spec.Repository)
	if len(bindings) == 0 {
		return view, nil
	}

	records, err := s.Capabilities.Ledger.CapabilitiesByRoom(ctx, roomID, 50)
	if err != nil {
		return view, err
	}

	now := s.capNow()
	previewExp := now.Add(previewTTL)

	// Index existing grants per binding so eligible callers get plain disabled states.
	byBinding := map[string][]capwire.Record{}
	for _, rec := range records {
		byBinding[rec.Grant.Scope.BindingID] = append(byBinding[rec.Grant.Scope.BindingID], rec)
	}

	wf := taskWorkflow(t)
	for _, b := range bindings {
		if !capability.CanRequest(subject, b) {
			continue
		}
		if !proofValid || !slices.Contains(proof.IDs, b.ID) {
			continue
		}
		// Optional outcome/workflow filters.
		if len(b.Outcomes) > 0 {
			o := t.Spec.Outcome
			if o == "" {
				o = config.OutcomeChange
			}
			if !slices.Contains(b.Outcomes, o) {
				continue
			}
		}
		if len(b.Workflows) > 0 && !slices.Contains(b.Workflows, wf) {
			continue
		}

		opSpec, _ := capwire.LookupOperation(b.Operation)
		actionLabel := opSpec.ActionLabel
		if (b.Approval == capwire.ApprovalReview || b.Approval == capwire.ApprovalIndependentReview) && opSpec.RequestLabel != "" {
			actionLabel = opSpec.RequestLabel
		}
		item := capwire.ActionItem{
			BindingID:   b.ID,
			Operation:   b.Operation,
			Target:      b.Target,
			Environment: b.TargetSpec.Environment,
			Approval:    b.Approval,
			ActionLabel: actionLabel,
			Summary:     fmt.Sprintf(opSpec.SummaryTemplate, b.Target),
			Audience:    b.Audience,
		}

		switch {
		case killEngaged:
			item.DisabledReason = "Paused by the platform kill switch."
		case !roomOpen || factoryv1.TerminalPhase(t.Status.Phase):
			item.DisabledReason = "This task is closed."
		default:
			if reason := existingGrantDisabledReason(byBinding[b.ID], b.MaxCalls, now); reason != "" {
				item.DisabledReason = reason
			}
		}

		var inputs map[string]string
		if opSpec.RequiresCommit {
			head := ""
			if t.Status.PullRequest != nil {
				head = t.Status.PullRequest.HeadSHA
			}
			if !capwire.ValidCommitSHA(head) {
				if item.DisabledReason == "" {
					item.DisabledReason = "Waiting for a pull request commit to pin."
				}
			} else {
				inputs = map[string]string{"commit": head}
			}
		}

		if item.DisabledReason == "" {
			reqID, err := newPreviewRequestID()
			if err != nil {
				return view, err
			}
			scope := buildScope(t, roomID, roomUID, b)
			scopeDigest := capwire.ScopeDigest(b)
			inputDigest := capwire.InputDigest(scope, inputs)
			preview := capwire.Action{
				Kind:      capwire.ActionRequest,
				RequestID: reqID,
				Room:      roomID,
				BindingID: b.ID,
				Inputs:    inputs,
				ExpiresAt: previewExp,
			}
			preview.Proof = signCapabilityPreview(key, preview, subject.Issuer, subject.Sub, scope, scopeDigest, inputDigest)
			item.Preview = &preview
		}
		view.Actions = append(view.Actions, item)
	}

	for _, rec := range records {
		b, ok := cfg.Capability(rec.Grant.Scope.BindingID)
		if !ok {
			continue
		}
		canReq := capability.CanRequest(subject, b)
		canRev := capability.CanReview(subject, b)
		isOwn := rec.Grant.Requester.ActorKey() == subject.ActorKey()
		if !canReq && !canRev && !isOwn {
			continue
		}
		opSpec, _ := capwire.LookupOperation(rec.Grant.Scope.Operation)
		gv := capwire.GrantView{
			ActionLabel: opSpec.ActionLabel,
			GrantID:     rec.Receipt.ID,
			BindingID:   rec.Grant.Scope.BindingID,
			Operation:   rec.Grant.Scope.Operation,
			Target:      rec.Grant.Scope.Target,
			Environment: rec.Grant.Scope.Environment,
			State:       rec.Receipt.State,
			Version:     rec.Receipt.Version,
			CallsSpent:  rec.CallsSpent,
			MaxCalls:    rec.Grant.MaxCalls,
			RequestedBy: rec.Grant.Requester.Sub,
			Audience:    rec.Grant.Scope.Audience,
			ScopeDigest: rec.Grant.ScopeDigest,
			InputDigest: rec.Grant.InputDigest,
			ExpiresAt:   rec.Grant.ExpiresAt,
			CanStop:     (isOwn || canRev) && (rec.Receipt.State == capwire.GrantPending || rec.Receipt.State == capwire.GrantActive),
		}
		if len(rec.Operations) > 0 {
			last := rec.Operations[len(rec.Operations)-1]
			gv.LatestStatus = last.State
			gv.LatestReason = last.Reason
		}
		if rec.Receipt.State == capwire.GrantPending && rec.Grant.ExpiresAt.After(now) && canRev && !isOwn {
			gv.CanApprove = true
			exp := previewExp
			if rec.Grant.ExpiresAt.Before(exp) {
				exp = rec.Grant.ExpiresAt
			}
			if appReqID, err := newPreviewRequestID(); err == nil {
				ap := capwire.Action{
					Kind:      capwire.ActionApprove,
					RequestID: appReqID,
					Room:      roomID,
					BindingID: rec.Grant.Scope.BindingID,
					GrantID:   rec.Receipt.ID,
					Version:   rec.Receipt.Version,
					ExpiresAt: exp,
				}
				ap.Proof = signCapabilityPreview(key, ap, subject.Issuer, subject.Sub, rec.Grant.Scope, rec.Grant.ScopeDigest, rec.Grant.InputDigest)
				gv.ApprovePreview = &ap
			}
			if rejReqID, err := newPreviewRequestID(); err == nil {
				rj := capwire.Action{
					Kind:      capwire.ActionReject,
					RequestID: rejReqID,
					Room:      roomID,
					BindingID: rec.Grant.Scope.BindingID,
					GrantID:   rec.Receipt.ID,
					Version:   rec.Receipt.Version,
					ExpiresAt: exp,
				}
				rj.Proof = signCapabilityPreview(key, rj, subject.Issuer, subject.Sub, rec.Grant.Scope, rec.Grant.ScopeDigest, rec.Grant.InputDigest)
				gv.RejectPreview = &rj
			}
		}
		view.Grants = append(view.Grants, gv)
	}

	return view, nil
}

func existingGrantDisabledReason(records []capwire.Record, maxCalls int, now time.Time) string {
	totalSpent := 0
	for _, r := range records {
		totalSpent += r.CallsSpent
		for _, op := range r.Operations {
			switch op.State {
			case capwire.OpReserved:
				return "A check is currently running."
			case capwire.OpUnknown:
				return "Waiting for a previous check to settle."
			}
		}
		if r.Receipt.State == capwire.GrantPending && r.Grant.ExpiresAt.After(now) {
			return "Waiting on review before running."
		}
	}
	if maxCalls > 0 && totalSpent >= maxCalls {
		return fmt.Sprintf("Already ran (%d/%d calls used).", totalSpent, maxCalls)
	}
	return ""
}

func buildScope(t *factoryv1.Task, roomID, roomUID string, b capwire.Binding) capwire.Scope {
	return capwire.Scope{
		Repository:  b.Repository,
		Task:        t.Name,
		TaskUID:     string(t.UID),
		Room:        roomID,
		RoomUID:     roomUID,
		BindingID:   b.ID,
		Environment: b.TargetSpec.Environment,
		Target:      b.Target,
		Provider:    b.TargetSpec.Provider,
		Operation:   b.Operation,
		Audience:    b.Audience,
	}
}

// cancelTaskCapabilities revokes any open capability grants belonging to roomID when a task is
// cancelled or stopped through the existing room stop control.
func (s *Server) cancelTaskCapabilities(ctx context.Context, roomID string, actor capwire.Subject) {
	if s.Capabilities == nil || s.Capabilities.Ledger == nil || s.Capabilities.Coordinator == nil {
		return
	}
	recs, err := s.Capabilities.Ledger.CapabilitiesByRoom(ctx, roomID, 50)
	if err != nil {
		return
	}
	for _, r := range recs {
		if r.Receipt.State == capwire.GrantPending || r.Receipt.State == capwire.GrantActive {
			_ = s.Capabilities.Coordinator.Stop(ctx, r.Receipt.ID, actor, "task_cancelled")
		}
	}
}
