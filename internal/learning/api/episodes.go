// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"

	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/store"
)

type episodeResponse struct {
	ID       string `json:"id"`
	Inserted bool   `json:"inserted"`
}

func (s *Server) handlePostEpisode(w http.ResponseWriter, r *http.Request, _ Caller) {
	if s.episodes == nil {
		writeError(w, http.StatusNotImplemented, "episodes_unconfigured")
		return
	}
	var ev journey.Event
	if err := decodeStrictJSON(r, &ev); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := ev.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_episode")
		return
	}
	att := ev.Attestation
	if len(att) == 0 {
		att = json.RawMessage(`{}`)
	}
	if s.redactor != nil {
		clean, _, err := s.redactor.Payload(r.Context(), att)
		if err != nil {
			writeError(w, http.StatusBadRequest, "redaction_failed")
			return
		}
		att = clean
	}
	inserted, err := s.episodes.InsertEpisode(r.Context(), ev.Repository, store.LearningEpisode{
		ID:               ev.ID,
		Repository:       ev.Repository,
		DataClass:        ev.DataClass,
		Stage:            ev.Stage,
		EventType:        ev.EventType,
		ActorStanding:    ev.ActorStanding,
		TaskID:           ev.TaskID,
		RoomID:           ev.RoomID,
		RunID:            ev.RunID,
		SourceRef:        ev.SourceRef,
		SourceHash:       ev.SourceHash,
		DuplicateCluster: ev.DuplicateCluster,
		FailureKind:      ev.FailureKind,
		IsHoldout:        ev.IsHoldout,
		Attestation:      att,
	})
	if err != nil {
		s.log.Error("insert learning episode failed", "id", ev.ID, "type", ev.EventType, "err", err)
		writeError(w, http.StatusInternalServerError, "episode_store_error")
		return
	}
	status := http.StatusOK
	if inserted {
		status = http.StatusCreated
	}
	writeJSON(w, status, episodeResponse{ID: ev.ID, Inserted: inserted})
}
