// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/learning/personal"
)

const (
	maxPersonalOptInBody = 4 << 10
	maxPersonalPrefBody  = 8 << 10
)

// PersonalLearningBackend is the consumer-side interface for strictly opt-in, owner-only
// personal presentation preferences (Q23, PR 9 Task 10). *personal.Service implements it.
type PersonalLearningBackend interface {
	OptInState(ctx context.Context, callerSubject, ownerSubject string) (personal.OptInState, error)
	SetOptIn(ctx context.Context, ownerSubject string, optedIn bool) error
	List(ctx context.Context, callerSubject, ownerSubject string) ([]personal.Preference, error)
	Search(ctx context.Context, callerSubject, ownerSubject, query string) ([]personal.Preference, error)
	Upsert(ctx context.Context, callerSubject, ownerSubject, category, value string) (personal.Preference, error)
	Delete(ctx context.Context, callerSubject, ownerSubject, id string) error
	DeleteAll(ctx context.Context, callerSubject, ownerSubject string) (int, error)
}

// PersonalLearningResponse is the GET /api/learning/personal payload returned exclusively for
// the authenticated human owner.
type PersonalLearningResponse struct {
	OwnerSubject        string                `json:"ownerSubject"`
	OptedIn             bool                  `json:"optedIn"`
	UpdatedAt           *time.Time            `json:"updatedAt,omitempty"`
	AllowedCategories   []string              `json:"allowedCategories"`
	SubordinationNotice string                `json:"subordinationNotice"`
	Preferences         []personal.Preference `json:"preferences"`
}

// PersonalDeleteResponse reports the outcome of a hard-delete on /api/learning/personal/preferences/{id}.
type PersonalDeleteResponse struct {
	Deleted bool   `json:"deleted"`
	ID      string `json:"id,omitempty"`
	Scope   string `json:"scope,omitempty"`
	Count   int    `json:"count"`
}

type personalOptInRequest struct {
	OptedIn *bool `json:"optedIn"`
}

type personalPreferenceRequest struct {
	Category string `json:"category"`
	Value    string `json:"value"`
}

func (s *Server) personalLearningRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/learning/personal", s.personalLearningGetRoute)
	mux.HandleFunc("PUT /api/learning/personal/opt-in", s.personalLearningOptInRoute)
	mux.HandleFunc("PUT /api/learning/personal/preferences", s.personalLearningUpsertRoute)
	mux.HandleFunc("DELETE /api/learning/personal/preferences/{id}", s.personalLearningDeleteRoute)
}

// personalLearningOwner authenticates the caller as a non-sponsored human OIDC subject and
// refuses any ?owner= override targeting another principal.
func (s *Server) personalLearningOwner(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := s.learningAuth(w, r)
	if !ok {
		return "", false
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || strings.TrimSpace(p.ID) == "" {
		writeLearningError(w, http.StatusForbidden, "personal_memory_owner_only")
		return "", false
	}
	if reqOwner := strings.TrimSpace(r.URL.Query().Get("owner")); reqOwner != "" && reqOwner != p.ID {
		writeLearningError(w, http.StatusForbidden, "personal_memory_owner_only")
		return "", false
	}
	return p.ID, true
}

func (s *Server) personalLearningGetRoute(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.personalLearningOwner(w, r)
	if !ok {
		return
	}
	st, err := s.PersonalLearning.OptInState(r.Context(), owner, owner)
	if err != nil {
		writePersonalError(w, err)
		return
	}
	var prefs []personal.Preference
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		prefs, err = s.PersonalLearning.Search(r.Context(), owner, owner, q)
	} else {
		prefs, err = s.PersonalLearning.List(r.Context(), owner, owner)
	}
	if err != nil {
		writePersonalError(w, err)
		return
	}
	filtered := make([]personal.Preference, 0, len(prefs))
	for _, pref := range prefs {
		if pref.OwnerSubject != owner {
			continue
		}
		filtered = append(filtered, pref)
	}
	resp := PersonalLearningResponse{
		OwnerSubject:        owner,
		OptedIn:             st.OptedIn,
		AllowedCategories:   personal.AllowedCategories(),
		SubordinationNotice: personal.SubordinationNotice,
		Preferences:         filtered,
	}
	if !st.UpdatedAt.IsZero() {
		ts := st.UpdatedAt
		resp.UpdatedAt = &ts
	}
	writeLearningJSON(w, http.StatusOK, resp)
}

func (s *Server) personalLearningOptInRoute(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.personalLearningOwner(w, r)
	if !ok {
		return
	}
	var req personalOptInRequest
	if !decodePersonalJSON(w, r, maxPersonalOptInBody, &req) {
		return
	}
	if req.OptedIn == nil {
		writeLearningError(w, http.StatusBadRequest, "missing_opted_in")
		return
	}
	if err := s.PersonalLearning.SetOptIn(r.Context(), owner, *req.OptedIn); err != nil {
		writePersonalError(w, err)
		return
	}
	st, err := s.PersonalLearning.OptInState(r.Context(), owner, owner)
	if err != nil {
		writePersonalError(w, err)
		return
	}
	writeLearningJSON(w, http.StatusOK, st)
}

func (s *Server) personalLearningUpsertRoute(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.personalLearningOwner(w, r)
	if !ok {
		return
	}
	var req personalPreferenceRequest
	if !decodePersonalJSON(w, r, maxPersonalPrefBody, &req) {
		return
	}
	pref, err := s.PersonalLearning.Upsert(r.Context(), owner, owner, req.Category, req.Value)
	if err != nil {
		writePersonalError(w, err)
		return
	}
	writeLearningJSON(w, http.StatusOK, pref)
}

func (s *Server) personalLearningDeleteRoute(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.personalLearningOwner(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeLearningError(w, http.StatusBadRequest, "missing_preference_id")
		return
	}
	if id == "all" {
		count, err := s.PersonalLearning.DeleteAll(r.Context(), owner, owner)
		if err != nil {
			writePersonalError(w, err)
			return
		}
		writeLearningJSON(w, http.StatusOK, PersonalDeleteResponse{
			Deleted: true,
			Scope:   "all",
			Count:   count,
		})
		return
	}
	if err := s.PersonalLearning.Delete(r.Context(), owner, owner, id); err != nil {
		writePersonalError(w, err)
		return
	}
	writeLearningJSON(w, http.StatusOK, PersonalDeleteResponse{
		Deleted: true,
		ID:      id,
		Count:   1,
	})
}

func decodePersonalJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeLearningError(w, http.StatusBadRequest, "invalid_json_payload")
		return false
	}
	var trailing struct{}
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeLearningError(w, http.StatusBadRequest, "invalid_json_payload")
		return false
	}
	return true
}

func writePersonalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, personal.ErrOwnerOnly):
		writeLearningError(w, http.StatusForbidden, "personal_memory_owner_only")
	case errors.Is(err, personal.ErrPersonalNotOptedIn):
		writeLearningError(w, http.StatusConflict, "personal_memory_not_opted_in")
	case errors.Is(err, personal.ErrSharedBehaviorRefused):
		writeLearningError(w, http.StatusBadRequest, "shared_behavior_refused")
	case errors.Is(err, personal.ErrInvalidPreference):
		writeLearningError(w, http.StatusBadRequest, "invalid_preference")
	case errors.Is(err, personal.ErrNotFound):
		writeLearningError(w, http.StatusNotFound, "preference_not_found")
	default:
		writeLearningError(w, http.StatusBadGateway, "personal_learning_unavailable")
	}
}
