// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// resumeHeadRE matches a lowercase hex commit SHA (short or full).
var resumeHeadRE = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// resumeRequest is POST /api/rooms/{id}/resume's body.
type resumeRequest struct {
	Head string `json:"head"`
}

// resumeResponse is POST /api/rooms/{id}/resume's 200 OK body.
type resumeResponse struct {
	Seq     int64  `json:"seq"`
	Login   string `json:"login"`
	Head    string `json:"head"`
	Message string `json:"message"`
}

// roomResumeRoute is POST /api/rooms/{id}/resume: records a local takeover of room id as the
// authenticated human (D15). Refused while a run is live, requires Chat standing (allowed to CLI
// bearers, refused to watchers and sponsored principals), and never moves the driver token (P18).
func (s *Server) roomResumeRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowedJSON(w, r, p) {
		return
	}
	var req resumeRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeResumeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if _, trailing := dec.Token(); !errors.Is(trailing, io.EOF) {
		writeResumeError(w, http.StatusBadRequest, "bad_request", "trailing data in body")
		return
	}
	head := strings.TrimSpace(req.Head)
	if !resumeHeadRE.MatchString(head) {
		writeResumeError(w, http.StatusBadRequest, "bad_request", "head must be a commit SHA")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	id := r.PathValue("id")
	room, row, sub, err := s.readRoom(ctx, id, p)
	if err != nil {
		writeResumeError(w, roomStatus(err), err.Error(), err.Error())
		return
	}
	if !policy.Allowed(sub, policy.Chat) {
		writeResumeError(w, http.StatusForbidden, rejectNotPermitted, "chat permission is required to record a local takeover")
		return
	}
	if s.Actor == nil || s.Actor.Log == nil || s.Actor.Redactor == nil {
		writeResumeError(w, http.StatusServiceUnavailable, rejectLogUnavailable, "room log is unavailable")
		return
	}
	fold, err := s.foldOf(ctx, room, row)
	if err != nil {
		writeResumeError(w, roomStatus(err), err.Error(), err.Error())
		return
	}
	if fold.Sealed != "" || row.Sealed {
		writeResumeError(w, http.StatusConflict, rejectSealed, "the room is sealed")
		return
	}
	if s.hasLiveRun(id, fold) {
		writeResumeError(w, http.StatusConflict, "run_live",
			fmt.Sprintf("a run is live in this room: maku cancel %s first, or wait for it to stop", id))
		return
	}

	login := s.resumeLogin(ctx, room, p)
	shortHead := head[:min(len(head), 7)]
	msg := fmt.Sprintf("Continued locally by %s at %s.", login, shortHead)

	payload := envelope.MessagePayload{
		Kind:     envelope.KindChat,
		Text:     msg,
		Delivery: envelope.DeliveryNone,
	}
	seq := s.now().UnixNano()
	if seq < 1 {
		seq = 1
	}
	d := envelope.Draft{
		RoomID:       room.Name,
		Actor:        envelope.Actor{Kind: envelope.ActorHuman, ID: p.ID},
		Type:         envelope.Message,
		Origin:       envelope.OriginClient,
		OriginClient: p.ID + ":resume",
		OriginSeq:    seq,
		Payload:      envelope.Must(payload),
	}
	d, err = s.Actor.redacted(ctx, d)
	if err != nil {
		writeResumeError(w, http.StatusServiceUnavailable, rejectLogUnavailable, "room log is unavailable")
		return
	}
	ev, _, err := s.Actor.Log.Append(ctx, d)
	switch {
	case errors.Is(err, store.ErrSealed):
		writeResumeError(w, http.StatusConflict, rejectSealed, "the room is sealed")
		return
	case err != nil:
		writeResumeError(w, http.StatusServiceUnavailable, rejectLogUnavailable, "room log is unavailable")
		return
	}
	writeJSON(w, resumeResponse{
		Seq:     ev.Seq,
		Login:   login,
		Head:    shortHead,
		Message: msg,
	})
}

func (s *Server) hasLiveRun(id string, fold summary.State) bool {
	if s.Runs != nil {
		for _, r := range s.Runs.InRoom(id) {
			if r.Live() {
				return true
			}
		}
	}
	return fold.Sealed == "" && len(fold.Agents) > 0
}

func (s *Server) resumeLogin(ctx context.Context, room *v1alpha1.Room, p authn.Principal) string {
	if s.Identity != nil && room.Spec.Repository != "" && p.Sub != "" {
		if login, err := s.Identity.Login(ctx, p.Sub, room.Spec.Repository); err == nil && login != "" {
			return login
		}
	}
	if p.Sub != "" {
		return p.Sub
	}
	return strings.TrimPrefix(p.ID, "human:")
}

func writeResumeError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":   code,
		"message": msg,
	})
}
