// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// Capabilities is the broker-side capability ledger contract owned by the factory alone;
// *store.Store implements it.
type Capabilities interface {
	EnrollCapability(ctx context.Context, bindingID, scopeDigest string) error
	ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error)
	Capability(ctx context.Context, id string) (capwire.Record, error)
	MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error)
	OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error)
	CapabilitiesByRoom(ctx context.Context, roomID string, limit int) ([]capwire.Record, error)
	ReleaseCapability(ctx context.Context, m capwire.Move, f capwire.Finding, sentence string) (capwire.Receipt, error)
}

const maxCapabilityBody = 32 << 10

func (s *Server) capabilityCaller(w http.ResponseWriter, r *http.Request) (func(), bool) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return nil, false
	}
	if s.Capabilities == nil || s.CapabilityClient == "" || p.ID != s.CapabilityClient {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return nil, false
	}
	return s.admit(w, p.ID)
}

func decodeStrictNoTrailing(r io.Reader, dst any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON")
	}
	return nil
}

func decodeCapJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := decodeStrictNoTrailing(r.Body, dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, wire.ReasonBatchTooLarge)
			return false
		}
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return false
	}
	return true
}

func (s *Server) capEnroll(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in struct {
		BindingID   string `json:"bindingID"`
		ScopeDigest string `json:"scopeDigest"`
	}
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if !capwire.ValidID(in.BindingID) || !capwire.ValidDigest(in.ScopeDigest) {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	if err := s.Capabilities.EnrollCapability(r.Context(), in.BindingID, in.ScopeDigest); err != nil {
		s.capabilityFailure(w, err, "enroll capability")
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) capPropose(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in capwire.Proposal
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.RequestID == "" || !capwire.ValidID(in.BindingID) {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	rec, err := s.Capabilities.ProposeCapability(r.Context(), in)
	if err != nil {
		s.capabilityFailure(w, err, "propose capability")
		return
	}
	reply(w, http.StatusOK, rec)
}

func (s *Server) capGet(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in struct {
		ID string `json:"id"`
	}
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.ID == "" {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	rec, err := s.Capabilities.Capability(r.Context(), in.ID)
	if err != nil {
		s.capabilityFailure(w, err, "get capability")
		return
	}
	reply(w, http.StatusOK, rec)
}

func (s *Server) capMove(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in capwire.Move
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.GrantID == "" || in.Action == "" || in.Action == capwire.MoveRelease {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	rec, err := s.Capabilities.MoveCapability(r.Context(), in)
	if err != nil {
		s.capabilityFailure(w, err, "move capability")
		return
	}
	reply(w, http.StatusOK, rec)
}

func (s *Server) capOpen(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in struct {
		After string `json:"after"`
		Limit int    `json:"limit"`
	}
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.Limit < 0 || in.Limit > store.MaxOpenCapabilities {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	if in.Limit == 0 {
		in.Limit = store.MaxOpenCapabilities
	}
	recs, err := s.Capabilities.OpenCapabilities(r.Context(), in.After, in.Limit)
	if err != nil {
		s.capabilityFailure(w, err, "list open capabilities")
		return
	}
	if recs == nil {
		recs = []capwire.Record{}
	}
	reply(w, http.StatusOK, map[string]any{"records": recs})
}

func (s *Server) capByRoom(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in struct {
		Room  string `json:"room"`
		Limit int    `json:"limit"`
	}
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.Room == "" || in.Limit < 0 || in.Limit > store.MaxOpenCapabilities {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	if in.Limit == 0 {
		in.Limit = store.MaxOpenCapabilities
	}
	recs, err := s.Capabilities.CapabilitiesByRoom(r.Context(), in.Room, in.Limit)
	if err != nil {
		s.capabilityFailure(w, err, "list room capabilities")
		return
	}
	if recs == nil {
		recs = []capwire.Record{}
	}
	reply(w, http.StatusOK, map[string]any{"records": recs})
}

// capRelease re-validates the exact raw finding bytes against the stored grant's schema, byte
// ceiling, and finding digest BEFORE calling ReleaseCapability to append the fixed sentence.
func (s *Server) capRelease(w http.ResponseWriter, r *http.Request) {
	release, ok := s.capabilityCaller(w, r)
	if !ok {
		return
	}
	defer release()
	var in struct {
		Move         capwire.Move `json:"move"`
		FindingBytes []byte       `json:"findingBytes"`
	}
	if !decodeCapJSON(w, r, &in) {
		return
	}
	if in.Move.GrantID == "" || in.Move.OperationID == "" || len(in.FindingBytes) == 0 {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	rec, err := s.Capabilities.Capability(r.Context(), in.Move.GrantID)
	if err != nil {
		s.capabilityFailure(w, err, "load capability for release")
		return
	}
	if rec.Grant.Scope.Audience != capwire.AudienceRoomHistoryV1 {
		fail(w, http.StatusConflict, wire.ReasonCapabilityState)
		return
	}
	finding, err := capwire.DecodeFinding(rec.Grant.Output, in.FindingBytes, rec.Grant.MaxResultBytes)
	if err != nil {
		fail(w, http.StatusBadRequest, wire.ReasonBadCapability)
		return
	}
	if in.Move.FindingDigest != "" && in.Move.FindingDigest != finding.Digest {
		fail(w, http.StatusConflict, wire.ReasonCapabilityState)
		return
	}
	in.Move.Action = capwire.MoveRelease
	in.Move.FindingDigest = finding.Digest
	sentence := finding.Sentence(rec.Grant.Scope.Target)
	out, err := s.Capabilities.ReleaseCapability(r.Context(), in.Move, finding, sentence)
	if err != nil {
		s.capabilityFailure(w, err, "release capability finding")
		return
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) capabilityFailure(w http.ResponseWriter, err error, op string) {
	switch {
	case errors.Is(err, store.ErrNoCapability):
		fail(w, http.StatusNotFound, wire.ReasonNoCapability)
	case errors.Is(err, store.ErrCapabilityConflict), errors.Is(err, store.ErrCapabilityState):
		fail(w, http.StatusConflict, wire.ReasonCapabilityState)
	case errors.Is(err, store.ErrSealed):
		fail(w, http.StatusGone, wire.ReasonSealed)
	case errors.Is(err, store.ErrNoRoom):
		fail(w, http.StatusNotFound, wire.ReasonNoRoom)
	default:
		s.logFailure(w, err, op)
	}
}
