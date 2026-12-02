// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Smana/maku/internal/factory/codify"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/lessons"
)

const maxCodifyBody = 16 << 10

type codifyRefusalBody struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	Current   int    `json:"current,omitempty"`
	Resulting int    `json:"resulting,omitempty"`
}

// codifyLesson handles POST /v1/lessons/codify for human repository maintainers.
func (s *Server) codifyLesson(w http.ResponseWriter, r *http.Request) {
	p, ok := s.policyReader(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository  string `json:"repository"`
		Class       string `json:"class"`
		LessonID    string `json:"lessonID"`
		Text        string `json:"text"`
		Source      string `json:"source,omitempty"`
		RecallCount int    `json:"recallCount,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCodifyBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	if strings.TrimSpace(in.Repository) == "" {
		refuse(w, http.StatusBadRequest, "repository_required")
		return
	}
	repo := s.policyMaintainer(w, r, p, in.Repository)
	if repo == "" {
		return
	}
	if _, ok := lessons.ParseID(in.LessonID); !ok {
		refuse(w, http.StatusBadRequest, "bad_lesson_id")
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		refuse(w, http.StatusBadRequest, "text_required")
		return
	}

	var meta []codify.Meta
	if in.Source != "" || in.RecallCount != 0 {
		meta = append(meta, codify.Meta{Source: in.Source, RecallCount: in.RecallCount})
	}
	out, err := s.Codify.Open(r.Context(), repo, in.Class, in.LessonID, in.Text, meta...)
	if err != nil {
		var tooLarge codify.ErrTooLarge
		switch {
		case errors.Is(err, codify.ErrNoClass):
			reply(w, http.StatusUnprocessableEntity, codifyRefusalBody{
				Error:   "codify_no_class",
				Message: "Assign a task class to the lesson before codifying it.",
			})
		case errors.As(err, &tooLarge):
			reply(w, http.StatusUnprocessableEntity, codifyRefusalBody{
				Error:     "codify_too_large",
				Message:   fmt.Sprintf("The %s steering note would be %d bytes, over its %d-byte limit.", in.Class, tooLarge.Resulting, steering.MaxBytes),
				Current:   tooLarge.Current,
				Resulting: tooLarge.Resulting,
			})
		case errors.Is(err, codify.ErrInvalidNote):
			reply(w, http.StatusUnprocessableEntity, codifyRefusalBody{
				Error:   "codify_invalid_note",
				Message: fmt.Sprintf("The %s steering note failed validation; fix the steering file before codifying.", in.Class),
			})
		case errors.Is(err, codify.ErrNoConnection), errors.Is(err, promote.ErrNoConnection):
			reply(w, http.StatusServiceUnavailable, codifyRefusalBody{
				Error:   "codify_no_connection",
				Message: "The repository has no GitHub App connection; retry in a moment.",
			})
		default:
			if s.Log != nil {
				s.Log.ErrorContext(r.Context(), "codify lesson failed", "repository", repo, "lesson", in.LessonID, "error", err)
			}
			reply(w, http.StatusServiceUnavailable, codifyRefusalBody{
				Error:   "codify_unavailable",
				Message: "Could not open the codify pull request right now; retry in a moment.",
			})
		}
		return
	}
	reply(w, http.StatusOK, out)
}
