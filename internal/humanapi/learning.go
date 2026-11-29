// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/store"
)

// Closed learning human-control actions (Q30, Q34, A16, Task 10).
// Raw claim text editing is deliberately absent from every human route.
var (
	autonomyReducingActions = []string{
		lclient.ActionNotRelevantHere,
		lclient.ActionStopLesson,
		lclient.ActionRollbackAdaptation,
		lclient.ActionPauseLearning,
	}
	autonomyRestoringActions = []string{
		lclient.ActionUndoDispute,
		lclient.ActionResumeLearning,
		lclient.ActionSetMode,
		lclient.ActionFederationPublish,
	}
)

// LearningListFilter filters the quiet Learning home view.
type LearningListFilter struct {
	Repository   string
	Status       string
	Stage        string
	ScopeType    string // "repository", "federated", "personal"
	OwnerSubject string // populated strictly from verified OIDC subject for personal scope
}

// LearningValueReport separates rescue and flow benefit from total learning spend (Task 11/13).
type LearningValueReport struct {
	WindowDays              int     `json:"windowDays"`
	HumanRescueDelta        float64 `json:"humanRescueDelta"`
	FlowDurationDeltaSec    float64 `json:"flowDurationDeltaSec"`
	LearningSpendUSD        float64 `json:"learningSpendUSD"`
	DailyBudgetUSD          float64 `json:"dailyBudgetUSD"`
	MonthlyBudgetUSD        float64 `json:"monthlyBudgetUSD"`
	CohortBiasDisclosure    string  `json:"cohortBiasDisclosure"`
	BaselineLabel           string  `json:"baselineLabel"`
}

// LearningHomeResponse is the structured payload returned by GET /api/learning.
type LearningHomeResponse struct {
	Repository  string                  `json:"repository"`
	Mode        string                  `json:"mode"`
	EvolveReady bool                    `json:"evolveReady"` // false until PRs 7–9 land
	Claims      []store.LearningClaim   `json:"claims"`
	Variants    []store.LearningVariant `json:"variants"`
	Evaluations []LearningEvalSummary   `json:"evaluations"`
	Breakers    []store.LearningBreaker `json:"breakers"`
	Disputes    []store.LearningDispute `json:"disputes"`
	Value       LearningValueReport     `json:"value"`
}

// LearningEvalSummary is the bounded, holdout-safe summary of one evaluation (zero holdout text).
type LearningEvalSummary struct {
	ID                   string    `json:"id"`
	CandidateID          string    `json:"candidateID"`
	Phase                string    `json:"phase"`
	BaselineSHA          string    `json:"baselineSHA"`
	CorpusVersion        string    `json:"corpusVersion"`
	ExperimentPolicyHash string    `json:"experimentPolicyHash"`
	PrimaryEndpoint      string    `json:"primaryEndpoint"`
	SamplesCandidate     int       `json:"samplesCandidate"`
	SamplesControl       int       `json:"samplesControl"`
	EffectEstimate       float64   `json:"effectEstimate"`
	CILow                float64   `json:"ciLow"`
	CIHigh               float64   `json:"ciHigh"`
	GuardrailsPassed     bool      `json:"guardrailsPassed"`
	AdversarialPassed    bool      `json:"adversarialPassed"`
	Decision             string    `json:"decision"`
	ReasonCode           string    `json:"reasonCode,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

// LearningEvidenceItem is one sanitized evidence citation rendered in the Evidence view.
type LearningEvidenceItem struct {
	EpisodeID         string   `json:"episodeID"`
	Relation          string   `json:"relation"`
	Stage             string   `json:"stage"`
	EventType         string   `json:"eventType"`
	ActorStanding     string   `json:"actorStanding"`
	CorrectiveAllowed bool     `json:"correctiveAllowed"`
	SourceRef         string   `json:"sourceRef"`
	Summary           string   `json:"summary"`
	ScopedPaths       []string `json:"scopedPaths,omitempty"`
}

// LearningVariantDiff describes what changed between the previous and current variant pointers.
type LearningVariantDiff struct {
	ScopeKey    string `json:"scopeKey"`
	PreviousSHA string `json:"previousSHA"`
	CurrentSHA  string `json:"currentSHA"`
	Summary     string `json:"summary"`
}

// LearningExplainResponse feeds the 5 compact explanation views (Lesson, Evidence, Evaluation,
// Diff, History). Private chain-of-thought is deliberately absent.
type LearningExplainResponse struct {
	Claim      store.LearningClaim          `json:"claim"`
	Evidence   []LearningEvidenceItem       `json:"evidence"`
	Evaluation *LearningEvalSummary         `json:"evaluation,omitempty"`
	Diff       *LearningVariantDiff         `json:"diff,omitempty"`
	History    []store.LearningClaimHistory `json:"history"`
	Disputes   []store.LearningDispute      `json:"disputes"`
}

// RoomLearningProvenance powers the quiet inline "N prior lessons" and "factory variant" links
// in the room view (never posting optimizer messages into the room timeline).
type RoomLearningProvenance struct {
	RoomID           string                `json:"roomID"`
	Repository       string                `json:"repository"`
	Mode             string                `json:"mode"`
	VariantID        string                `json:"variantID"`
	VariantSHA       string                `json:"variantSHA"`
	VariantLabel     string                `json:"variantLabel"` // e.g. "current stable" vs "built-in baseline"
	ManifestSHA      string                `json:"manifestSHA,omitempty"`
	WithoutRecall    bool                  `json:"withoutRecall"`
	FallbackBaseline bool                  `json:"fallbackBaseline"`
	PriorLessons     []store.LearningClaim `json:"priorLessons"`
}

// LearningActionRequest is the closed schema for POST /api/learning/actions across Web, Slack, CLI, and MCP.
type LearningActionRequest struct {
	Action               string `json:"action"`
	Repository           string `json:"repository"`
	TargetID             string `json:"targetID,omitempty"`
	ScopeKey             string `json:"scopeKey,omitempty"`
	Scope                string `json:"scope,omitempty"` // "run", "path", "lesson", "repository"
	Severity             string `json:"severity,omitempty"`
	OriginalDisputeID    string `json:"originalDisputeID,omitempty"`
	OriginalDisputer     string `json:"originalDisputer,omitempty"` // resolved by store, never trusted from body
	Mode                 string `json:"mode,omitempty"`
	Confirmed            bool   `json:"confirmed,omitempty"`
	OptionalReason       string `json:"optionalReason,omitempty"`
	OnBehalfOf           string `json:"onBehalfOf,omitempty"`
	BrokerVerifiedProof  bool   `json:"brokerVerifiedProof,omitempty"`
	ActorSubject         string `json:"-"`
}

// LearningActionResponse reports the immediate containment applied and the consistent evidence IDs
// returned identically across Web, Slack, CLI, and MCP.
type LearningActionResponse struct {
	Action             string    `json:"action"`
	Repository         string    `json:"repository"`
	TargetID           string    `json:"targetID"`
	DisputeID          string    `json:"disputeID,omitempty"`
	ResultStatus       string    `json:"resultStatus"`
	ContainmentApplied string    `json:"containmentApplied"`
	UndoWindowUntil    *time.Time `json:"undoWindowUntil,omitempty"`
}

// LearningBackend is the consumer-side interface wired onto humanapi.Server.
type LearningBackend interface {
	List(ctx context.Context, filter LearningListFilter) (LearningHomeResponse, error)
	Explain(ctx context.Context, repository, lessonID string) (LearningExplainResponse, error)
	RoomProvenance(ctx context.Context, roomID string) (RoomLearningProvenance, error)
	DisputeAuthor(ctx context.Context, repository, disputeID string) (string, error)
	Act(ctx context.Context, req LearningActionRequest) (LearningActionResponse, error)
}

// LearningAccessChecker optionally overrides repository read/maintainer/org-admin checks in tests
// or deployments wiring GitHub team checks.
type LearningAccessChecker interface {
	CanReadRepo(ctx context.Context, p authn.Principal, repo string) bool
	IsMaintainer(ctx context.Context, p authn.Principal, repo string) bool
	IsOrgAdmin(ctx context.Context, p authn.Principal, repo string) bool
	ResolveLinkedChatSubject(ctx context.Context, onBehalfOf string) (subject string, ok bool)
}

func (s *Server) learningRoutes(mux *http.ServeMux, index http.Handler) {
	mux.Handle("GET /learning", withCSP(index))
	mux.Handle("GET /learning/{rest...}", withCSP(index))
	mux.HandleFunc("GET /api/learning", s.learningListRoute)
	mux.HandleFunc("GET /api/learning/lessons/{id}", s.learningExplainRoute)
	mux.HandleFunc("GET /api/rooms/{id}/learning", s.roomLearningRoute)
	mux.HandleFunc("POST /api/learning/actions", s.learningActionRoute)
}

func (s *Server) learningAuth(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	if s.Humans == nil {
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return authn.Principal{}, false
	}
	p, err := s.Humans.Authenticate(r)
	if err != nil {
		if errors.Is(err, authn.ErrForbidden) {
			http.Error(w, "forbidden", http.StatusForbidden)
		} else {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
		}
		return authn.Principal{}, false
	}
	if !p.Sponsored && !s.Groups.Admitted(p) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return authn.Principal{}, false
	}
	return p, true
}

func (s *Server) isWebUI(p authn.Principal) bool {
	if p.Kind != envelope.ActorHuman || p.Sponsored {
		return false
	}
	if s.WebClient == nil {
		return true
	}
	wc := s.WebClient()
	return wc == "" || p.ClientID == wc
}

func (s *Server) canReadLearningRepo(ctx context.Context, p authn.Principal, repo string) bool {
	if s.Groups.IsAdmin(p) {
		return true
	}
	if s.LearningAccess != nil {
		return s.LearningAccess.CanReadRepo(ctx, p, repo)
	}
	return !p.Sponsored && s.Groups.Admitted(p)
}

func (s *Server) isLearningMaintainer(ctx context.Context, p authn.Principal, repo string) bool {
	if s.Groups.IsAdmin(p) {
		return true
	}
	if s.LearningAccess != nil {
		return s.LearningAccess.IsMaintainer(ctx, p, repo)
	}
	return false
}

func (s *Server) isLearningOrgAdmin(ctx context.Context, p authn.Principal, repo string) bool {
	if s.Groups.IsAdmin(p) {
		return true
	}
	if s.LearningAccess != nil {
		return s.LearningAccess.IsOrgAdmin(ctx, p, repo)
	}
	return false
}

func (s *Server) learningListRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.learningAuth(w, r)
	if !ok {
		return
	}
	if p.Sponsored {
		writeLearningError(w, http.StatusForbidden, "sponsored_read_forbidden")
		return
	}
	q := r.URL.Query()
	repo := strings.TrimSpace(q.Get("repo"))
	scopeType := strings.TrimSpace(q.Get("scope"))
	if scopeType == "personal" {
		// Personal memory is owner-only keyed strictly by verified OIDC subject (Task 10 step 1).
		if reqOwner := strings.TrimSpace(q.Get("owner")); reqOwner != "" && reqOwner != p.ID {
			writeLearningError(w, http.StatusForbidden, "personal_memory_owner_only")
			return
		}
	} else if repo != "" && !s.canReadLearningRepo(r.Context(), p, repo) {
		writeLearningError(w, http.StatusForbidden, "repository_access_denied")
		return
	}

	resp, err := s.Learning.List(r.Context(), LearningListFilter{
		Repository:   repo,
		Status:       strings.TrimSpace(q.Get("status")),
		Stage:        strings.TrimSpace(q.Get("stage")),
		ScopeType:    scopeType,
		OwnerSubject: p.ID,
	})
	if err != nil {
		writeLearningError(w, http.StatusBadGateway, "learning_unavailable")
		return
	}
	writeLearningJSON(w, http.StatusOK, resp)
}

func (s *Server) learningExplainRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.learningAuth(w, r)
	if !ok {
		return
	}
	lessonID := strings.TrimSpace(r.PathValue("id"))
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if lessonID == "" || repo == "" {
		writeLearningError(w, http.StatusBadRequest, "missing_lesson_or_repo")
		return
	}
	if !s.canReadLearningRepo(r.Context(), p, repo) {
		writeLearningError(w, http.StatusForbidden, "repository_access_denied")
		return
	}
	resp, err := s.Learning.Explain(r.Context(), repo, lessonID)
	if err != nil {
		if errors.Is(err, store.ErrLearningNotFound) {
			writeLearningError(w, http.StatusNotFound, "lesson_not_found")
			return
		}
		writeLearningError(w, http.StatusBadGateway, "learning_unavailable")
		return
	}
	// Enforce owner-only isolation if the requested claim is personal memory.
	if resp.Claim.ScopeType == "personal" && resp.Claim.OwnerSubject != p.ID {
		writeLearningError(w, http.StatusForbidden, "personal_memory_owner_only")
		return
	}
	writeLearningJSON(w, http.StatusOK, resp)
}

func (s *Server) roomLearningRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.learningAuth(w, r)
	if !ok {
		return
	}
	roomID := strings.TrimSpace(r.PathValue("id"))
	if !envelope.ValidID(roomID) {
		writeLearningError(w, http.StatusBadRequest, "invalid_room_id")
		return
	}
	prov, err := s.Learning.RoomProvenance(r.Context(), roomID)
	if err != nil {
		if errors.Is(err, store.ErrLearningNotFound) {
			writeLearningError(w, http.StatusNotFound, "room_learning_not_found")
			return
		}
		writeLearningError(w, http.StatusBadGateway, "learning_unavailable")
		return
	}
	if prov.Repository != "" && !s.canReadLearningRepo(r.Context(), p, prov.Repository) {
		writeLearningError(w, http.StatusForbidden, "repository_access_denied")
		return
	}
	// Strip any personal claims belonging to another OIDC subject.
	filtered := make([]store.LearningClaim, 0, len(prov.PriorLessons))
	for _, c := range prov.PriorLessons {
		if c.ScopeType == "personal" && c.OwnerSubject != p.ID {
			continue
		}
		filtered = append(filtered, c)
	}
	prov.PriorLessons = filtered
	writeLearningJSON(w, http.StatusOK, prov)
}

func (s *Server) learningActionRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.learningAuth(w, r)
	if !ok {
		return
	}
	var req LearningActionRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeLearningError(w, http.StatusBadRequest, "invalid_action_payload")
		return
	}
	if req.Repository == "" || req.Action == "" {
		writeLearningError(w, http.StatusBadRequest, "missing_required_fields")
		return
	}
	if !slices.Contains(autonomyReducingActions, req.Action) && !slices.Contains(autonomyRestoringActions, req.Action) {
		writeLearningError(w, http.StatusBadRequest, "unknown_learning_action")
		return
	}

	status, code, actorSubject := s.authorizeLearningAction(r.Context(), p, req)
	if code != "" {
		writeLearningError(w, status, code)
		return
	}
	// Broad pause/mode/federation require explicit confirmation (Task 10 step 2).
	if (req.Action == lclient.ActionPauseLearning || req.Action == lclient.ActionSetMode || req.Action == lclient.ActionFederationPublish) && !req.Confirmed {
		writeLearningError(w, http.StatusConflict, "confirmation_required")
		return
	}
	req.ActorSubject = actorSubject

	res, err := s.Learning.Act(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrLearningNotFound):
			writeLearningError(w, http.StatusNotFound, "target_not_found")
		case errors.Is(err, store.ErrBaseMismatch):
			writeLearningError(w, http.StatusConflict, "no_previous_variant")
		default:
			writeLearningError(w, http.StatusBadGateway, "learning_action_failed")
		}
		return
	}
	writeLearningJSON(w, http.StatusOK, res)
}

// authorizeLearningAction enforces A16's sponsored-chat proof split, maintainer/org-admin scopes,
// and disputer-or-maintainer undo_dispute standing.
func (s *Server) authorizeLearningAction(ctx context.Context, p authn.Principal, req LearningActionRequest) (int, string, string) {
	isRestoring := slices.Contains(autonomyRestoringActions, req.Action)
	actorSubject := p.ID
	effectivePrincipal := p

	if p.Sponsored {
		// Only a linked chat human may act via sponsored principal; any other sponsored principal or
		// unlinked chat user is refused (A16).
		if req.OnBehalfOf == "" || !onBehalfRE.MatchString(req.OnBehalfOf) || s.LearningAccess == nil {
			return http.StatusForbidden, "sponsored_chat_unlinked", ""
		}
		sub, linked := s.LearningAccess.ResolveLinkedChatSubject(ctx, req.OnBehalfOf)
		if !linked || sub == "" {
			return http.StatusForbidden, "sponsored_chat_unlinked", ""
		}
		if isRestoring && !req.BrokerVerifiedProof {
			return http.StatusForbidden, "broker_verified_proof_required", ""
		}
		actorSubject = sub
		effectivePrincipal = authn.Principal{Kind: envelope.ActorHuman, ID: sub}
	}

	switch req.Action {
	case lclient.ActionNotRelevantHere, lclient.ActionStopLesson:
		if !s.canReadLearningRepo(ctx, effectivePrincipal, req.Repository) {
			return http.StatusForbidden, "repository_access_denied", ""
		}
		return 0, "", actorSubject

	case lclient.ActionUndoDispute:
		if req.OriginalDisputeID == "" {
			return http.StatusBadRequest, "original_dispute_id_required", ""
		}
		if !p.Sponsored && !s.isWebUI(p) && !req.BrokerVerifiedProof {
			return http.StatusForbidden, "web_ui_or_verified_proof_required", ""
		}
		if s.isLearningMaintainer(ctx, effectivePrincipal, req.Repository) {
			return 0, "", actorSubject
		}
		author, err := s.Learning.DisputeAuthor(ctx, req.Repository, req.OriginalDisputeID)
		if err != nil || author == "" || author != actorSubject {
			return http.StatusForbidden, "undo_dispute_not_owner_or_maintainer", ""
		}
		return 0, "", actorSubject

	case lclient.ActionRollbackAdaptation, lclient.ActionPauseLearning:
		if !s.isLearningMaintainer(ctx, effectivePrincipal, req.Repository) {
			return http.StatusForbidden, "maintainer_required", ""
		}
		return 0, "", actorSubject

	case lclient.ActionResumeLearning, lclient.ActionSetMode:
		if !p.Sponsored && !s.isWebUI(p) && !req.BrokerVerifiedProof {
			return http.StatusForbidden, "web_ui_or_verified_proof_required", ""
		}
		if !s.isLearningMaintainer(ctx, effectivePrincipal, req.Repository) {
			return http.StatusForbidden, "maintainer_required", ""
		}
		return 0, "", actorSubject

	case lclient.ActionFederationPublish:
		if !p.Sponsored && !s.isWebUI(p) && !req.BrokerVerifiedProof {
			return http.StatusForbidden, "web_ui_or_verified_proof_required", ""
		}
		if !s.isLearningOrgAdmin(ctx, effectivePrincipal, req.Repository) {
			return http.StatusForbidden, "org_admin_required", ""
		}
		return 0, "", actorSubject
	}
	return http.StatusForbidden, "forbidden", ""
}

func writeLearningJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeLearningError(w http.ResponseWriter, status int, code string) {
	writeLearningJSON(w, status, map[string]string{"error": code})
}
