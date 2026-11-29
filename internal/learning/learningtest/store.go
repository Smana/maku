// SPDX-License-Identifier: Apache-2.0

// Package learningtest provides hand-written in-memory fakes and sanitized contract fixtures for
// developer-journey learning tests across packages without needing PostgreSQL.
package learningtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/store"
)

// FakeStore is a thread-safe in-memory learning store that enforces the same authority,
// optimistic version, CAS base-hash, holdout isolation, and budget invariants as PostgreSQL.
type FakeStore struct {
	mu           sync.Mutex
	role         store.Role
	now          func() time.Time
	episodes     map[string]store.LearningEpisode
	episodeDedup map[string]bool
	claims       map[string]store.LearningClaim
	claimHist    map[string][]store.LearningClaimHistory
	edges        map[string]store.LearningEdge
	retrievals   []store.LearningRetrieval
	adaptations  map[string]store.LearningAdaptation
	evaluations  map[string]store.LearningEvaluation
	variants     map[string]store.LearningVariant
	promotions   []store.LearningPromotion
	disputes     map[string]store.LearningDispute
	budgets      map[string]store.LearningBudgetDay
	holdouts     map[string]store.LearningHoldoutTask
	breakers     map[string]store.LearningBreaker
	seq          int64
}

// NewFakeStore creates an empty in-memory FakeStore connected as role (default RoleLearningPromote
// when empty for test setup; use AsRole to exercise role-restricted views over shared state).
func NewFakeStore(role store.Role) *FakeStore {
	if role == "" {
		role = store.RoleLearningAPI
	}
	return &FakeStore{
		role:         role,
		now:          time.Now,
		episodes:     map[string]store.LearningEpisode{},
		episodeDedup: map[string]bool{},
		claims:       map[string]store.LearningClaim{},
		claimHist:    map[string][]store.LearningClaimHistory{},
		edges:        map[string]store.LearningEdge{},
		adaptations:  map[string]store.LearningAdaptation{},
		evaluations:  map[string]store.LearningEvaluation{},
		variants:     map[string]store.LearningVariant{},
		disputes:     map[string]store.LearningDispute{},
		budgets:      map[string]store.LearningBudgetDay{},
		holdouts:     map[string]store.LearningHoldoutTask{},
		breakers:     map[string]store.LearningBreaker{},
	}
}

// SetClock overrides the fake's clock for deterministic retention and expiry tests.
func (f *FakeStore) SetClock(now func() time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

// RoleView returns a view over the same backing state acting as role.
type RoleView struct {
	root *FakeStore
	role store.Role
}

// As returns a RoleView acting as role over f's backing state.
func (f *FakeStore) As(role store.Role) *RoleView {
	return &RoleView{root: f, role: role}
}

// Role returns the active role of the view.
func (v *RoleView) Role() store.Role { return v.role }

// ErrForbiddenRole mirrors PostgreSQL permission/trigger refusals in unit tests.
var ErrForbiddenRole = errors.New("learningtest: role is not permitted to perform this operation")

func reqRepo(repo string) error {
	if strings.TrimSpace(repo) == "" {
		return store.ErrRepositoryScope
	}
	return nil
}

// InsertEpisode idempotently stores an episode.
func (v *RoleView) InsertEpisode(_ context.Context, repository string, ep store.LearningEpisode) (bool, error) {
	if err := reqRepo(repository); err != nil {
		return false, err
	}
	if v.role != store.RoleLearningAPI && v.role != store.RoleLearningReflect {
		return false, fmt.Errorf("%w: %s insert episode", ErrForbiddenRole, v.role)
	}
	if v.role == store.RoleLearningReflect && ep.IsHoldout {
		return false, fmt.Errorf("%w: learning_reflect cannot insert holdout episodes", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	ep.Repository = repository
	dedup := repository + "|" + ep.EventType + "|" + ep.SourceRef + "|" + ep.SourceHash
	if v.root.episodeDedup[dedup] {
		return false, nil
	}
	if ep.CreatedAt.IsZero() {
		ep.CreatedAt = v.root.now().UTC()
	}
	v.root.episodeDedup[dedup] = true
	v.root.episodes[ep.ID] = ep
	return true, nil
}

// ListEpisodes lists episodes for repository (hiding holdout episodes from learning_reflect).
func (v *RoleView) ListEpisodes(_ context.Context, repository string, limit int) ([]store.LearningEpisode, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningEpisode
	for _, ep := range v.root.episodes {
		if ep.Repository != repository {
			continue
		}
		if v.role == store.RoleLearningReflect && ep.IsHoldout {
			continue
		}
		out = append(out, ep)
	}
	slices.SortFunc(out, func(a, b store.LearningEpisode) int {
		if b.CreatedAt.After(a.CreatedAt) {
			return 1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// CreateClaim inserts a claim; mirrors learning_claims_authority trigger.
func (v *RoleView) CreateClaim(_ context.Context, repository string, c store.LearningClaim, reasonCode string) (store.LearningClaim, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningClaim{}, err
	}
	if v.role != store.RoleLearningReflect {
		return store.LearningClaim{}, fmt.Errorf("%w: %s cannot create claim", ErrForbiddenRole, v.role)
	}
	if c.Status == "active" || c.Status == "codified" {
		return store.LearningClaim{}, fmt.Errorf("%w: learning_reflect cannot create %s claim", ErrForbiddenRole, c.Status)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	now := v.root.now().UTC()
	c.Repository = repository
	if c.Version <= 0 {
		c.Version = 1
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	v.root.claims[c.ID] = c
	v.root.seq++
	v.root.claimHist[c.ID] = append(v.root.claimHist[c.ID], store.LearningClaimHistory{
		Seq: v.root.seq, ClaimID: c.ID, Repository: repository, Version: c.Version,
		Status: c.Status, ContentSHA: c.ContentSHA, Lesson: c.Lesson, Verification: c.Verification,
		ActorRole: string(v.role), EvaluationID: c.LastEvaluationID, ReasonCode: reasonCode, CreatedAt: now,
	})
	return c, nil
}

// GetClaim fetches one claim scoped to repository.
func (v *RoleView) GetClaim(_ context.Context, repository, id string) (store.LearningClaim, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningClaim{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	c, ok := v.root.claims[id]
	if !ok || c.Repository != repository {
		return store.LearningClaim{}, store.ErrLearningNotFound
	}
	return c, nil
}

// ListClaims returns claims scoped to repository and optional status.
func (v *RoleView) ListClaims(_ context.Context, repository, status string, limit int) ([]store.LearningClaim, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningClaim
	for _, c := range v.root.claims {
		if c.Repository != repository {
			continue
		}
		if status != "" && c.Status != status {
			continue
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b store.LearningClaim) int { return strings.Compare(a.ID, b.ID) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// TransitionClaimStatus enforces optimistic version and role authority rules.
func (v *RoleView) TransitionClaimStatus(_ context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningClaim{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	c, ok := v.root.claims[id]
	if !ok || c.Repository != repository {
		return store.LearningClaim{}, store.ErrLearningNotFound
	}
	if c.Version != expectedVersion {
		return store.LearningClaim{}, store.ErrVersionConflict
	}
	switch v.role {
	case store.RoleLearningReflect:
		if newStatus == "active" || newStatus == "codified" {
			return store.LearningClaim{}, fmt.Errorf("%w: reflect cannot set %s", ErrForbiddenRole, newStatus)
		}
	case store.RoleLearningAPI:
		if newStatus != "disputed" && newStatus != "suspended" && newStatus != "active" && newStatus != "retired" {
			return store.LearningClaim{}, fmt.Errorf("%w: api cannot set %s", ErrForbiddenRole, newStatus)
		}
		if newStatus == "active" && c.Status != "disputed" && c.Status != "suspended" {
			return store.LearningClaim{}, fmt.Errorf("%w: api cannot activate %s claim", ErrForbiddenRole, c.Status)
		}
	case store.RoleLearningPromote:
		if (newStatus == "active" || newStatus == "codified") && evaluationID == "" && c.LastEvaluationID == "" {
			return store.LearningClaim{}, fmt.Errorf("%w: promote requires evaluation_id", ErrForbiddenRole)
		}
	default:
		return store.LearningClaim{}, fmt.Errorf("%w: %s cannot transition claim", ErrForbiddenRole, v.role)
	}
	now := v.root.now().UTC()
	c.Status = newStatus
	c.Version++
	if evaluationID != "" {
		c.LastEvaluationID = evaluationID
	}
	c.UpdatedAt = now
	v.root.claims[id] = c
	v.root.seq++
	v.root.claimHist[id] = append(v.root.claimHist[id], store.LearningClaimHistory{
		Seq: v.root.seq, ClaimID: c.ID, Repository: repository, Version: c.Version,
		Status: c.Status, ContentSHA: c.ContentSHA, Lesson: c.Lesson, Verification: c.Verification,
		ActorRole: string(v.role), EvaluationID: evaluationID, ReasonCode: reasonCode, CreatedAt: now,
	})
	return c, nil
}

// MarkClaimRetention mirrors LearningStore.MarkClaimRetention without deleting any row.
func (v *RoleView) MarkClaimRetention(_ context.Context, repository, id string, expectedVersion int, newStatus string, expiresAt, tombstonedAt *time.Time, reasonCode string) (store.LearningClaim, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningClaim{}, err
	}
	if v.role != store.RoleLearningReflect && v.role != store.RoleLearningAPI && v.role != store.RoleLearningPromote {
		return store.LearningClaim{}, fmt.Errorf("%w: %s cannot mark claim retention", ErrForbiddenRole, v.role)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	c, ok := v.root.claims[id]
	if !ok || c.Repository != repository {
		return store.LearningClaim{}, store.ErrLearningNotFound
	}
	if c.Version != expectedVersion {
		return store.LearningClaim{}, store.ErrVersionConflict
	}
	if newStatus != "" {
		if v.role == store.RoleLearningReflect && (newStatus == "active" || newStatus == "codified") {
			return store.LearningClaim{}, fmt.Errorf("%w: reflect cannot set %s", ErrForbiddenRole, newStatus)
		}
		c.Status = newStatus
	}
	if expiresAt != nil {
		t := expiresAt.UTC()
		c.ExpiresAt = &t
	}
	if tombstonedAt != nil {
		t := tombstonedAt.UTC()
		c.TombstonedAt = &t
	}
	now := v.root.now().UTC()
	c.Version++
	c.UpdatedAt = now
	v.root.claims[id] = c
	v.root.seq++
	v.root.claimHist[id] = append(v.root.claimHist[id], store.LearningClaimHistory{
		Seq: v.root.seq, ClaimID: c.ID, Repository: repository, Version: c.Version,
		Status: c.Status, ContentSHA: c.ContentSHA, Lesson: c.Lesson, Verification: c.Verification,
		ActorRole: string(v.role), ReasonCode: reasonCode, CreatedAt: now,
	})
	return c, nil
}

// ListClaimHistory returns a copy of the claim's append-only history.
func (v *RoleView) ListClaimHistory(_ context.Context, repository, claimID string) ([]store.LearningClaimHistory, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningClaimHistory
	for _, h := range v.root.claimHist[claimID] {
		if h.Repository == repository {
			out = append(out, h)
		}
	}
	return out, nil
}

// AddEdge records a typed evidence edge.
func (v *RoleView) AddEdge(_ context.Context, repository string, e store.LearningEdge) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	e.Repository = repository
	e.ActorRole = string(v.role)
	if e.CreatedAt.IsZero() {
		e.CreatedAt = v.root.now().UTC()
	}
	key := repository + "|" + e.FromType + "|" + e.FromID + "|" + e.ToType + "|" + e.ToID + "|" + e.Relation
	v.root.edges[key] = e
	return nil
}

// ListEdges returns edges touching nodeID in repository.
func (v *RoleView) ListEdges(_ context.Context, repository, nodeID string) ([]store.LearningEdge, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningEdge
	for _, e := range v.root.edges {
		if e.Repository == repository && (e.FromID == nodeID || e.ToID == nodeID) {
			out = append(out, e)
		}
	}
	return out, nil
}

// RecordRetrieval records a retrieval audit event.
func (v *RoleView) RecordRetrieval(_ context.Context, repository string, r store.LearningRetrieval) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	r.Repository = repository
	if r.CreatedAt.IsZero() {
		r.CreatedAt = v.root.now().UTC()
	}
	v.root.retrievals = append(v.root.retrievals, r)
	return nil
}

// InsertEvaluation records an append-only evaluation (learning_evaluate only).
func (v *RoleView) InsertEvaluation(_ context.Context, repository string, ev store.LearningEvaluation) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	if v.role != store.RoleLearningEvaluate {
		return fmt.Errorf("%w: only learning_evaluate inserts evaluations", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	ev.Repository = repository
	ev.EvaluatorRole = string(v.role)
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = v.root.now().UTC()
	}
	v.root.evaluations[ev.ID] = ev
	return nil
}

// GetEvaluation reads an evaluation (manifest cleared for learning_reflect, A8).
func (v *RoleView) GetEvaluation(_ context.Context, repository, id string) (store.LearningEvaluation, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningEvaluation{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	ev, ok := v.root.evaluations[id]
	if !ok || ev.Repository != repository {
		return store.LearningEvaluation{}, store.ErrLearningNotFound
	}
	if v.role == store.RoleLearningReflect {
		ev.Manifest = nil
	}
	return ev, nil
}

// GetVariant reads one scope's variant pointer.
func (v *RoleView) GetVariant(_ context.Context, repository, scopeKey string) (store.LearningVariant, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningVariant{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	cur, ok := v.root.variants[scopeKey]
	if !ok || cur.Repository != repository {
		return store.LearningVariant{}, store.ErrLearningNotFound
	}
	return cur, nil
}

// PromoteVariant performs CAS forward promotion (learning_promote only).
func (v *RoleView) PromoteVariant(_ context.Context, repository string, val store.LearningVariant, expectedBaseSHA, triggeredBy, reasonCode string) (store.LearningVariant, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningVariant{}, err
	}
	if v.role != store.RoleLearningPromote {
		return store.LearningVariant{}, fmt.Errorf("%w: only learning_promote moves variants forward", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	now := v.root.now().UTC()
	cur, exists := v.root.variants[val.ScopeKey]
	if expectedBaseSHA == "" {
		if exists {
			return store.LearningVariant{}, store.ErrBaseMismatch
		}
		val.Repository = repository
		val.PreviousSHA = ""
		val.Version = 1
		val.UpdatedAt = now
		val.UpdatedByRole = string(v.role)
		v.root.variants[val.ScopeKey] = val
		cur = val
	} else {
		if !exists || cur.Repository != repository || cur.CurrentSHA != expectedBaseSHA {
			return store.LearningVariant{}, store.ErrBaseMismatch
		}
		cur.PreviousSHA = cur.CurrentSHA
		cur.CurrentSHA = val.CurrentSHA
		cur.CanarySHA = ""
		cur.CanaryEvaluationID = ""
		cur.CurrentEvaluationID = val.CurrentEvaluationID
		cur.ExperimentPolicyHash = val.ExperimentPolicyHash
		cur.ValidityEpoch = val.ValidityEpoch
		cur.Version++
		cur.UpdatedAt = now
		cur.UpdatedByRole = string(v.role)
		v.root.variants[val.ScopeKey] = cur
	}
	v.root.seq++
	v.root.promotions = append(v.root.promotions, store.LearningPromotion{
		Seq: v.root.seq, Repository: repository, ScopeKey: cur.ScopeKey, Action: "promote",
		FromSHA: expectedBaseSHA, ToSHA: cur.CurrentSHA, EvaluationID: cur.CurrentEvaluationID,
		ExperimentPolicyHash: cur.ExperimentPolicyHash, TriggeredBy: triggeredBy, ActorRole: string(v.role),
		ReasonCode: reasonCode, CreatedAt: now,
	})
	return cur, nil
}

// RollbackVariant restores previous_sha for learning_promote or learning_api.
func (v *RoleView) RollbackVariant(_ context.Context, repository, scopeKey string, dispute store.LearningDispute, reasonCode string) (store.LearningVariant, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningVariant{}, err
	}
	if v.role != store.RoleLearningAPI && v.role != store.RoleLearningPromote {
		return store.LearningVariant{}, fmt.Errorf("%w: %s cannot roll back variants", ErrForbiddenRole, v.role)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	cur, exists := v.root.variants[scopeKey]
	if !exists || cur.Repository != repository {
		return store.LearningVariant{}, store.ErrLearningNotFound
	}
	if cur.PreviousSHA == "" {
		return store.LearningVariant{}, store.ErrBaseMismatch
	}
	now := v.root.now().UTC()
	dispute.Repository = repository
	dispute.Action = "rollback_adaptation"
	dispute.ReasonCode = reasonCode
	dispute.CreatedAt = now
	v.root.disputes[dispute.ID] = dispute

	prev := cur.CurrentSHA
	cur.CurrentSHA = cur.PreviousSHA
	cur.CanarySHA = ""
	cur.CanaryEvaluationID = ""
	cur.Version++
	cur.UpdatedAt = now
	cur.UpdatedByRole = string(v.role)
	v.root.variants[scopeKey] = cur

	v.root.seq++
	v.root.promotions = append(v.root.promotions, store.LearningPromotion{
		Seq: v.root.seq, Repository: repository, ScopeKey: scopeKey, Action: "rollback",
		FromSHA: prev, ToSHA: cur.CurrentSHA, DisputeID: dispute.ID,
		ExperimentPolicyHash: cur.ExperimentPolicyHash, TriggeredBy: dispute.ActorSubject,
		ActorRole: string(v.role), ReasonCode: reasonCode, CreatedAt: now,
	})
	return cur, nil
}

// InsertHoldoutTask inserts a holdout task (learning_api write-only or learning_evaluate).
func (v *RoleView) InsertHoldoutTask(_ context.Context, repository string, h store.LearningHoldoutTask) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	if v.role != store.RoleLearningAPI && v.role != store.RoleLearningEvaluate {
		return fmt.Errorf("%w: %s cannot insert holdout tasks", ErrForbiddenRole, v.role)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	h.Repository = repository
	if h.MaxUses <= 0 {
		h.MaxUses = 10
	}
	if h.CreatedAt.IsZero() {
		h.CreatedAt = v.root.now().UTC()
	}
	v.root.holdouts[h.ID] = h
	return nil
}

// ListHoldoutTasks reads holdout tasks (learning_evaluate ONLY).
func (v *RoleView) ListHoldoutTasks(_ context.Context, repository, corpusVersion string) ([]store.LearningHoldoutTask, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	if v.role != store.RoleLearningEvaluate {
		return nil, fmt.Errorf("%w: only learning_evaluate may read holdout tasks", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningHoldoutTask
	for _, h := range v.root.holdouts {
		if h.Repository == repository && h.CorpusVersion == corpusVersion && h.RetiredAt == nil {
			out = append(out, h)
		}
	}
	return out, nil
}

// IncrementHoldoutUse increments use_count if under max_uses (learning_evaluate ONLY).
func (v *RoleView) IncrementHoldoutUse(_ context.Context, repository, id string) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	if v.role != store.RoleLearningEvaluate {
		return fmt.Errorf("%w: only learning_evaluate updates holdout use counts", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	h, ok := v.root.holdouts[id]
	if !ok || h.Repository != repository || h.RetiredAt != nil || h.UseCount >= h.MaxUses {
		return store.ErrHoldoutExhausted
	}
	h.UseCount++
	v.root.holdouts[id] = h
	return nil
}

// ReserveLearningBudget reserves micro-USD against the UTC daily ceiling.
func (v *RoleView) ReserveLearningBudget(_ context.Context, repository, utcDay, worker string, amountMicroUSD, dailyLimitMicroUSD int64) (store.LearningBudgetDay, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningBudgetDay{}, err
	}
	if amountMicroUSD < 0 || dailyLimitMicroUSD <= 0 {
		return store.LearningBudgetDay{}, store.ErrBudgetExceeded
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var total int64
	for _, b := range v.root.budgets {
		if b.UTCDay == utcDay && b.Repository == repository {
			total += b.ReservedMicroUSD + b.SpentMicroUSD
		}
	}
	if total+amountMicroUSD > dailyLimitMicroUSD {
		return store.LearningBudgetDay{}, store.ErrBudgetExceeded
	}
	key := utcDay + "|" + repository + "|" + worker
	b := v.root.budgets[key]
	b.UTCDay = utcDay
	b.Repository = repository
	b.Worker = worker
	b.ReservedMicroUSD += amountMicroUSD
	b.UpdatedAt = v.root.now().UTC()
	v.root.budgets[key] = b
	return b, nil
}

// SettleLearningBudget settles a budget reservation.
func (v *RoleView) SettleLearningBudget(_ context.Context, repository, utcDay, worker string, reservedReleaseMicroUSD, actualSpentMicroUSD int64) (store.LearningBudgetDay, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningBudgetDay{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	key := utcDay + "|" + repository + "|" + worker
	b, ok := v.root.budgets[key]
	if !ok {
		return store.LearningBudgetDay{}, store.ErrLearningNotFound
	}
	b.ReservedMicroUSD = max(0, b.ReservedMicroUSD-reservedReleaseMicroUSD)
	b.SpentMicroUSD += actualSpentMicroUSD
	b.SettledMicroUSD += actualSpentMicroUSD
	b.UpdatedAt = v.root.now().UTC()
	v.root.budgets[key] = b
	return b, nil
}

// InsertDispute appends a dispute record.
func (v *RoleView) InsertDispute(_ context.Context, repository string, d store.LearningDispute) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	d.Repository = repository
	if d.CreatedAt.IsZero() {
		d.CreatedAt = v.root.now().UTC()
	}
	v.root.disputes[d.ID] = d
	return nil
}

// ListDisputes returns all disputes for repository.
func (v *RoleView) ListDisputes(_ context.Context, repository string) ([]store.LearningDispute, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningDispute
	for _, d := range v.root.disputes {
		if d.Repository == repository {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b store.LearningDispute) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// UpsertBreaker stores a breaker row (learning_promote only).
func (v *RoleView) UpsertBreaker(_ context.Context, repository string, b store.LearningBreaker) error {
	if err := reqRepo(repository); err != nil {
		return err
	}
	if v.role != store.RoleLearningPromote {
		return fmt.Errorf("%w: only learning_promote updates breakers", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	b.Repository = repository
	b.UpdatedAt = v.root.now().UTC()
	v.root.breakers[b.ScopeKey] = b
	return nil
}

// ListBreakers returns breakers for repository.
func (v *RoleView) ListBreakers(_ context.Context, repository string) ([]store.LearningBreaker, error) {
	if err := reqRepo(repository); err != nil {
		return nil, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	var out []store.LearningBreaker
	for _, b := range v.root.breakers {
		if b.Repository == repository {
			out = append(out, b)
		}
	}
	return out, nil
}

// PruneExpiredLearning deletes only expired/tombstoned rows (learning_retention only).
func (v *RoleView) PruneExpiredLearning(_ context.Context) (store.PruneLearningResult, error) {
	if v.role != store.RoleLearningRetention {
		return store.PruneLearningResult{}, fmt.Errorf("%w: only learning_retention deletes rows", ErrForbiddenRole)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	now := v.root.now().UTC()
	expired := func(exp, tomb *time.Time) bool {
		return (exp != nil && !exp.After(now)) || tomb != nil
	}
	var res store.PruneLearningResult
	for id, ep := range v.root.episodes {
		if expired(ep.ExpiresAt, ep.TombstonedAt) {
			delete(v.root.episodes, id)
			res.EpisodesDeleted++
		}
	}
	for id, cl := range v.root.claims {
		if expired(cl.ExpiresAt, cl.TombstonedAt) {
			delete(v.root.claims, id)
			delete(v.root.claimHist, id)
			res.ClaimsDeleted++
		}
	}
	kept := v.root.retrievals[:0]
	for _, r := range v.root.retrievals {
		if expired(r.ExpiresAt, r.TombstonedAt) {
			res.RetrievalsDeleted++
			continue
		}
		kept = append(kept, r)
	}
	v.root.retrievals = kept
	return res, nil
}

// InsertAdaptation stores an adaptation metadata row (learning_reflect only).
func (v *RoleView) InsertAdaptation(_ context.Context, repository string, a store.LearningAdaptation) (store.LearningAdaptation, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningAdaptation{}, err
	}
	if v.role != store.RoleLearningReflect {
		return store.LearningAdaptation{}, fmt.Errorf("%w: only learning_reflect inserts adaptations", ErrForbiddenRole)
	}
	if len(a.Metadata) > store.MaxAdaptationMetadataBytes {
		return store.LearningAdaptation{}, fmt.Errorf("metadata exceeds %d bytes", store.MaxAdaptationMetadataBytes)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	a.Repository = repository
	if a.Status == "" {
		a.Status = "draft"
	}
	now := v.root.now().UTC()
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	v.root.adaptations[a.ID] = a
	return a, nil
}

// GetAdaptation reads one adaptation metadata row by ID.
func (v *RoleView) GetAdaptation(_ context.Context, repository, id string) (store.LearningAdaptation, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningAdaptation{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	a, ok := v.root.adaptations[id]
	if !ok || a.Repository != repository {
		return store.LearningAdaptation{}, store.ErrLearningNotFound
	}
	return a, nil
}

// GetAdaptationByContentSHA reads one adaptation metadata row by exact content SHA.
func (v *RoleView) GetAdaptationByContentSHA(_ context.Context, repository, contentSHA string) (store.LearningAdaptation, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningAdaptation{}, err
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	for _, a := range v.root.adaptations {
		if a.Repository == repository && a.ContentSHA == contentSHA {
			return a, nil
		}
	}
	return store.LearningAdaptation{}, store.ErrLearningNotFound
}

// UpdateAdaptationStatus transitions an adaptation's status (learning_reflect or learning_promote).
func (v *RoleView) UpdateAdaptationStatus(_ context.Context, repository, id, status string) (store.LearningAdaptation, error) {
	if err := reqRepo(repository); err != nil {
		return store.LearningAdaptation{}, err
	}
	if v.role != store.RoleLearningReflect && v.role != store.RoleLearningPromote {
		return store.LearningAdaptation{}, fmt.Errorf("%w: %s cannot update adaptations", ErrForbiddenRole, v.role)
	}
	v.root.mu.Lock()
	defer v.root.mu.Unlock()
	a, ok := v.root.adaptations[id]
	if !ok || a.Repository != repository {
		return store.LearningAdaptation{}, store.ErrLearningNotFound
	}
	a.Status = status
	a.UpdatedAt = v.root.now().UTC()
	v.root.adaptations[id] = a
	return a, nil
}
