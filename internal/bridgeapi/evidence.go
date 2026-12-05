// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// maxEvidenceBody bounds one post: 50 items of 200 bytes, quoted, and the envelope.
const maxEvidenceBody = 16 << 10

// TaskEvidenceStore keeps what the factory alone sees about a task; *store.Store implements it.
type TaskEvidenceStore interface {
	RecordTaskEvidence(ctx context.Context, in store.TaskEvidenceInput) (int, error)
}

// taskEvidence: POST /v1/skills/evidence, the factory alone (run skills plan 4). The items are a
// workflow's check names or a merged pull request's directories: attacker-influenced, so the store
// drops any that is not a short single line, the redactor drops any that holds a secret, and
// nothing here logs one.
func (s *Server) taskEvidence(w http.ResponseWriter, r *http.Request) {
	_, release, ok := s.outputCaller(w, r, s.TaskEvidence != nil && s.RoomRepository != nil)
	if !ok {
		return
	}
	defer release()
	var in struct {
		RoomID     string   `json:"roomID"`
		Repository string   `json:"repository"`
		Kind       string   `json:"kind"`
		Items      []string `json:"items"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	if !envelope.ValidID(in.RoomID) || !validLessonRepo(in.Repository) ||
		(in.Kind != store.EvidenceCIFailure && in.Kind != store.EvidenceChangedPath) ||
		len(in.Items) == 0 || len(in.Items) > store.MaxEvidenceItems {
		s.evidenceMetric(r.Context(), in.Kind, "refused")
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	// The repository is the room's: a factory bug or a forged post cannot file evidence under another.
	repo, err := s.RoomRepository(r.Context(), in.RoomID)
	if err != nil {
		s.logFailure(w, err, "task evidence room", "room", in.RoomID, "kind", in.Kind)
		return
	}
	if repo == "" || !strings.EqualFold(repo, in.Repository) {
		s.evidenceMetric(r.Context(), in.Kind, "refused")
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	items, err := s.unflagged(r.Context(), in.Items)
	if err != nil {
		s.logFailure(w, err, "task evidence redact", "room", in.RoomID, "kind", in.Kind)
		return
	}
	if len(items) < len(in.Items) {
		s.evidenceMetric(r.Context(), in.Kind, "refused")
	}
	n, err := s.TaskEvidence.RecordTaskEvidence(r.Context(), store.TaskEvidenceInput{RoomID: in.RoomID,
		Repository: repo, Kind: in.Kind, Items: items})
	if err != nil {
		// An unknown room (foreign key) or a value a CHECK refuses is the caller's: a 4xx, and the
		// database's text, which can quote the value, is neither echoed nor logged.
		if pg, ok := errors.AsType[*pgconn.PgError](err); ok && (pg.Code == "23503" || pg.Code == "23514") {
			s.evidenceMetric(r.Context(), in.Kind, "refused")
			fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
			return
		}
		s.logFailure(w, err, "task evidence", "room", in.RoomID, "kind", in.Kind)
		return
	}
	s.evidenceMetric(r.Context(), in.Kind, "stored")
	reply(w, http.StatusOK, map[string]int{"stored": n})
}

func (s *Server) evidenceMetric(ctx context.Context, kind, outcome string) {
	if s.Metrics != nil {
		s.Metrics.TaskEvidence(ctx, kind, outcome)
	}
}

// unflagged keeps the items the redactor does not flag, one Payload call per item. A flagged item
// is dropped, never stored redacted: a check name with a token in it is not evidence.
func (s *Server) unflagged(ctx context.Context, items []string) ([]string, error) {
	if s.Redactor == nil {
		return items, nil
	}
	kept := make([]string, 0, len(items))
	for _, it := range items {
		raw, err := json.Marshal(map[string]string{"text": it})
		if err != nil {
			return nil, err
		}
		_, found, err := s.Redactor.Payload(ctx, raw)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			kept = append(kept, it)
		}
	}
	return kept, nil
}
