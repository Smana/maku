// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
)

type stubLearningAuth struct{ p authn.Principal }

func (a stubLearningAuth) Authenticate(*http.Request) (authn.Principal, error) { return a.p, nil }

type fakeLearningAccess struct {
	readers     map[string]bool
	maintainers map[string]bool
	orgAdmins   map[string]bool
	chatLinks   map[string]string
}

func (f fakeLearningAccess) CanReadRepo(_ context.Context, p authn.Principal, _ string) bool {
	return f.readers[p.ID] || f.maintainers[p.ID] || f.orgAdmins[p.ID]
}
func (f fakeLearningAccess) IsMaintainer(_ context.Context, p authn.Principal, _ string) bool {
	return f.maintainers[p.ID] || f.orgAdmins[p.ID]
}
func (f fakeLearningAccess) IsOrgAdmin(_ context.Context, p authn.Principal, _ string) bool {
	return f.orgAdmins[p.ID]
}
func (f fakeLearningAccess) ResolveLinkedChatSubject(_ context.Context, onBehalfOf string) (string, bool) {
	sub, ok := f.chatLinks[onBehalfOf]
	return sub, ok
}

type fakeLearningBackend struct {
	disputeAuthors map[string]string
	lastAct        LearningActionRequest
	claims         map[string]store.LearningClaim
}

func (f *fakeLearningBackend) List(_ context.Context, filter LearningListFilter) (LearningHomeResponse, error) {
	return LearningHomeResponse{Repository: filter.Repository, Mode: "assist"}, nil
}

func (f *fakeLearningBackend) Explain(_ context.Context, _, lessonID string) (LearningExplainResponse, error) {
	c, ok := f.claims[lessonID]
	if !ok {
		return LearningExplainResponse{}, store.ErrLearningNotFound
	}
	return LearningExplainResponse{Claim: c}, nil
}

func (f *fakeLearningBackend) RoomProvenance(_ context.Context, roomID string) (RoomLearningProvenance, error) {
	var list []store.LearningClaim
	for _, c := range f.claims {
		list = append(list, c)
	}
	return RoomLearningProvenance{
		RoomID: roomID, Repository: "Smana/maku", Mode: "assist",
		VariantID: "v1", VariantSHA: "sha256:v1", PriorLessons: list,
	}, nil
}

func (f *fakeLearningBackend) DisputeAuthor(_ context.Context, _, disputeID string) (string, error) {
	return f.disputeAuthors[disputeID], nil
}

func (f *fakeLearningBackend) Act(_ context.Context, req LearningActionRequest) (LearningActionResponse, error) {
	f.lastAct = req
	return LearningActionResponse{
		Action: req.Action, Repository: req.Repository, TargetID: req.TargetID,
		DisputeID: "disp_new", ResultStatus: "applied", ContainmentApplied: "immediate",
	}, nil
}

func TestHumanAPILearningAuthorizationAndProofSplit(t *testing.T) {
	access := fakeLearningAccess{
		readers:     map[string]bool{"oidc:reader": true},
		maintainers: map[string]bool{"oidc:maint": true},
		orgAdmins:   map[string]bool{"oidc:orgadmin": true},
		chatLinks:   map[string]string{"slack:T123/U01": "oidc:maint", "slack:T123/U02": "oidc:reader"},
	}
	backend := &fakeLearningBackend{
		disputeAuthors: map[string]string{"disp_1": "oidc:reader"},
		claims: map[string]store.LearningClaim{
			"les_shared":   {ID: "les_shared", Repository: "Smana/maku", ScopeType: "repository", Status: "active"},
			"les_personal": {ID: "les_personal", Repository: "Smana/maku", ScopeType: "personal", OwnerSubject: "oidc:maint", Status: "active"},
		},
	}

	makeSrv := func(p authn.Principal) *Server {
		return &Server{
			Humans:         stubLearningAuth{p: p},
			Groups:         policy.Groups{Admin: "admins", Member: "members"},
			WebClient:      func() string { return "web-ui" },
			Learning:       backend,
			LearningAccess: access,
		}
	}

	postAction := func(s *Server, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/learning/actions", bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		s.Routes().ServeHTTP(rec, req)
		return rec
	}

	t.Run("personal memory is strictly owner-only", func(t *testing.T) {
		readerSrv := makeSrv(authn.Principal{Kind: envelope.ActorHuman, ID: "oidc:reader", Groups: []string{"members"}, ClientID: "web-ui"})
		rec := httptest.NewRecorder()
		readerSrv.Routes().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/learning/lessons/les_personal?repo=Smana/maku", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("other user reading personal lesson: got %d, want 403", rec.Code)
		}
		// Room provenance strips another user's personal claim while keeping shared repo claim.
		rec2 := httptest.NewRecorder()
		readerSrv.Routes().ServeHTTP(rec2, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/rooms/3kq7x2ma/learning", nil))
		if rec2.Code != http.StatusOK {
			t.Fatalf("room provenance got %d", rec2.Code)
		}
		var prov RoomLearningProvenance
		_ = json.Unmarshal(rec2.Body.Bytes(), &prov)
		if len(prov.PriorLessons) != 1 || prov.PriorLessons[0].ID != "les_shared" {
			t.Fatalf("personal claim leaked into room provenance: %+v", prov.PriorLessons)
		}
	})

	t.Run("sponsored chat proof split (A16)", func(t *testing.T) {
		chatSrv := makeSrv(authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack", Sponsored: true})

		// Unlinked user is refused.
		rec := postAction(chatSrv, map[string]any{
			"action": lclient.ActionStopLesson, "repository": "Smana/maku", "targetID": "les_shared",
			"onBehalfOf": "slack:T123/U999",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("unlinked chat user: got %d, want 403", rec.Code)
		}

		// Linked user MAY issue autonomy-reducing stop_lesson without broker-verified proof.
		rec = postAction(chatSrv, map[string]any{
			"action": lclient.ActionStopLesson, "repository": "Smana/maku", "targetID": "les_shared",
			"onBehalfOf": "slack:T123/U02",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("linked chat stop_lesson: got %d (%s), want 200", rec.Code, rec.Body.String())
		}

		// Linked maintainer CANNOT undo_dispute or resume_learning over chat WITHOUT broker-verified proof!
		rec = postAction(chatSrv, map[string]any{
			"action": lclient.ActionUndoDispute, "repository": "Smana/maku", "targetID": "les_shared",
			"originalDisputeID": "disp_1", "onBehalfOf": "slack:T123/U01",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("unverified chat undo_dispute: got %d, want 403", rec.Code)
		}

		// With broker-verified proof, linked maintainer CAN undo_dispute.
		rec = postAction(chatSrv, map[string]any{
			"action": lclient.ActionUndoDispute, "repository": "Smana/maku", "targetID": "les_shared",
			"originalDisputeID": "disp_1", "onBehalfOf": "slack:T123/U01", "brokerVerifiedProof": true,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("verified chat undo_dispute: got %d (%s), want 200", rec.Code, rec.Body.String())
		}
	})

	t.Run("raw claim editing is not an accepted action and broad pause requires confirmation", func(t *testing.T) {
		maintSrv := makeSrv(authn.Principal{Kind: envelope.ActorHuman, ID: "oidc:maint", Groups: []string{"members"}, ClientID: "web-ui"})
		if rec := postAction(maintSrv, map[string]any{"action": "edit_claim", "repository": "Smana/maku"}); rec.Code != http.StatusBadRequest {
			t.Fatalf("raw edit_claim must be 400, got %d", rec.Code)
		}
		if rec := postAction(maintSrv, map[string]any{"action": lclient.ActionPauseLearning, "repository": "Smana/maku"}); rec.Code != http.StatusConflict {
			t.Fatalf("unconfirmed pause_learning must be 409, got %d", rec.Code)
		}
		if rec := postAction(maintSrv, map[string]any{"action": lclient.ActionPauseLearning, "repository": "Smana/maku", "confirmed": true}); rec.Code != http.StatusOK {
			t.Fatalf("confirmed pause_learning must be 200, got %d", rec.Code)
		}
		// Maintainer cannot publish federation (org admin only).
		if rec := postAction(maintSrv, map[string]any{"action": lclient.ActionFederationPublish, "repository": "Smana/maku", "confirmed": true}); rec.Code != http.StatusForbidden {
			t.Fatalf("maintainer federation_publish must be 403, got %d", rec.Code)
		}
		// Org admin can publish federation from Web UI.
		orgSrv := makeSrv(authn.Principal{Kind: envelope.ActorHuman, ID: "oidc:orgadmin", Groups: []string{"members"}, ClientID: "web-ui"})
		if rec := postAction(orgSrv, map[string]any{"action": lclient.ActionFederationPublish, "repository": "Smana/maku", "confirmed": true}); rec.Code != http.StatusOK {
			t.Fatalf("org admin federation_publish must be 200, got %d", rec.Code)
		}
	})
}
