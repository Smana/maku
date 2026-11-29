// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"

	"github.com/Smana/maku/internal/learning/journey"
)

// EvidenceViewItem is one minimal sanitized attestation returned by POST /v1/learning/evidence:view.
type EvidenceViewItem struct {
	EpisodeID         string          `json:"episodeID"`
	Repository        string          `json:"repository"`
	DataClass         string          `json:"dataClass"`
	Stage             string          `json:"stage"`
	EventType         string          `json:"eventType"`
	ActorStanding     string          `json:"actorStanding"`
	CorrectiveAllowed bool            `json:"correctiveAllowed"`
	SourceRef         string          `json:"sourceRef"`
	SourceHash        string          `json:"sourceHash"`
	Attestation       json.RawMessage `json:"attestation"`
}

// EvidenceViewResponse is the response of POST /v1/learning/evidence:view.
type EvidenceViewResponse struct {
	Repository      string             `json:"repository"`
	Purpose         string             `json:"purpose"`
	EffectiveClass  string             `json:"effectiveDataClass"`
	Items           []EvidenceViewItem `json:"items"`
}

// RegisterEvidenceRoutes registers POST /v1/learning/evidence:view for reflect and evaluate roles.
func (s *Server) RegisterEvidenceRoutes() {
	s.Handle("POST /v1/learning/evidence:view", s.handlePostEvidenceView, "reflect", "evaluate")
}

func (s *Server) handlePostEvidenceView(w http.ResponseWriter, r *http.Request, caller Caller) {
	if s.episodes == nil {
		writeError(w, http.StatusNotImplemented, "episodes_unconfigured")
		return
	}
	var req journey.EvidenceViewRequest
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := req.Validate(caller.Role); err != nil {
		writeError(w, http.StatusForbidden, "evidence_view_refused")
		return
	}
	eps, err := s.episodes.ListEpisodes(r.Context(), req.Repository, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "evidence_read_failed")
		return
	}
	want := make(map[string]bool, len(req.EpisodeIDs))
	for _, id := range req.EpisodeIDs {
		want[id] = true
	}
	var items []EvidenceViewItem
	effectiveClass := journey.DataClassPublic
	for _, ep := range eps {
		if !want[ep.ID] {
			continue
		}
		if caller.Role == "reflect" && ep.IsHoldout {
			// Defense-in-depth alongside Postgres RLS: holdout episodes never reach reflect.
			continue
		}
		effectiveClass = journey.TightenDataClass(effectiveClass, ep.DataClass)
		if !journey.RoutePermitsEvidence(req.ModelRouteClass, ep.DataClass) {
			writeError(w, http.StatusForbidden, "data_class_route_mismatch")
			return
		}
		att := ep.Attestation
		if s.redactor != nil && len(att) > 0 {
			clean, _, err := s.redactor.Payload(r.Context(), att)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "redaction_failed")
				return
			}
			att = clean
		}
		items = append(items, EvidenceViewItem{
			EpisodeID:         ep.ID,
			Repository:        ep.Repository,
			DataClass:         ep.DataClass,
			Stage:             ep.Stage,
			EventType:         ep.EventType,
			ActorStanding:     ep.ActorStanding,
			CorrectiveAllowed: journey.CorrectiveEvidenceEligible(journey.Event{ActorStanding: ep.ActorStanding, EventType: ep.EventType}),
			SourceRef:         ep.SourceRef,
			SourceHash:        ep.SourceHash,
			Attestation:       att,
		})
	}
	writeJSON(w, http.StatusOK, EvidenceViewResponse{
		Repository:     req.Repository,
		Purpose:        req.Purpose,
		EffectiveClass: effectiveClass,
		Items:          items,
	})
}
