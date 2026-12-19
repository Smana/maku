// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/webhook"
	"github.com/Smana/maku/internal/wire"
)

const maxProjectUpdatedBody = 4 << 10

// ProjectUpdatedEmitter enqueues an ID-only project.updated webhook event for matching subscribers.
type ProjectUpdatedEmitter interface {
	ProjectUpdated(ctx context.Context, project, repository, state string) bool
}

// projectUpdated: POST /v1/events/project-updated, system:* only. Validates closed project id,
// repository, and state fields (open|closed), then enqueues project.updated delivery on the broker.
func (s *Server) projectUpdated(w http.ResponseWriter, r *http.Request) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return
	}
	release, ok := s.admit(w, p.ID)
	if !ok {
		return
	}
	defer release()
	var in struct {
		Project    string `json:"project"`
		Repository string `json:"repository"`
		State      string `json:"state"`
	}
	if err := decodeStrict(r.Body, &in); err != nil {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	if !envelope.ValidID(in.Project) || len(in.Repository) > 140 || !handoffRepositoryRE.MatchString(in.Repository) ||
		!slices.Contains(webhook.ProjectStates(), in.State) {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	if s.ProjectUpdated == nil {
		reply(w, http.StatusOK, map[string]bool{"enqueued": false})
		return
	}
	enqueued := s.ProjectUpdated.ProjectUpdated(r.Context(), in.Project, in.Repository, in.State)
	reply(w, http.StatusAccepted, map[string]bool{"enqueued": enqueued})
}
