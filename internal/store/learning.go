// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LearningStore accesses the isolated learning schema under one of the five non-owner learning
// login roles (A3). Each binary role opens its own pool with its own DSN; PostgreSQL grants and
// triggers enforce the authority boundaries.
type LearningStore struct {
	pool   *pgxpool.Pool
	role   Role
	Server Server
	Now    func() time.Time
}

// OpenLearning connects to PostgreSQL as role with bounded session timeouts and pool caps, and
// refuses any server below Postgres 16, wrong login role, or RLS/isolation violation (A25).
func OpenLearning(ctx context.Context, dsn string, role Role) (*LearningStore, error) {
	if !IsLearningRole(role) {
		return nil, fmt.Errorf("learning store: %q is not a learning role", role)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("learning store: parse database url: %w", err)
	}
	if !strings.Contains(cfg.ConnString(), "pool_max_conns") {
		cfg.MaxConns = defaultMaxConns
	}
	for param, value := range map[string]string{
		"statement_timeout":                   "15s",
		"lock_timeout":                        "5s",
		"idle_in_transaction_session_timeout": "30s",
	} {
		if _, set := cfg.ConnConfig.RuntimeParams[param]; !set {
			cfg.ConnConfig.RuntimeParams[param] = value
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("learning store: connect: %w", err)
	}
	server, err := CheckLearning(ctx, pool, role)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("learning store: %w", err)
	}
	return &LearningStore{pool: pool, role: role, Server: server, Now: time.Now}, nil
}

// Close releases the pool.
func (s *LearningStore) Close() { s.pool.Close() }

// Role returns the database role this store connected as.
func (s *LearningStore) Role() Role { return s.role }

// Recheck re-verifies the role and server invariants on the pool.
func (s *LearningStore) Recheck(ctx context.Context) error {
	_, err := CheckLearning(ctx, s.pool, s.role)
	return err
}

func requireRepo(repo string) error {
	if strings.TrimSpace(repo) == "" {
		return ErrRepositoryScope
	}
	return nil
}

func jsonOrEmpty(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}

// InsertEpisode idempotently inserts a sanitized journey episode scoped to repository.
// Returns (true, nil) if inserted, (false, nil) if deduplicated on (repository, event_type, source_ref, source_hash).
func (s *LearningStore) InsertEpisode(ctx context.Context, repository string, ep LearningEpisode) (bool, error) {
	if err := requireRepo(repository); err != nil {
		return false, err
	}
	ep.Repository = repository
	var insertedID string
	err := s.pool.QueryRow(ctx, `INSERT INTO learning.episodes (
		id, repository, data_class, stage, event_type, actor_standing,
		task_id, room_id, run_id, source_ref, source_hash,
		duplicate_cluster, failure_kind, is_holdout, attestation, expires_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
	ON CONFLICT (repository, event_type, source_ref, source_hash) DO NOTHING
	RETURNING id`,
		ep.ID, ep.Repository, ep.DataClass, ep.Stage, ep.EventType, ep.ActorStanding,
		ep.TaskID, ep.RoomID, ep.RunID, ep.SourceRef, ep.SourceHash,
		ep.DuplicateCluster, ep.FailureKind, ep.IsHoldout, jsonOrEmpty(ep.Attestation), ep.ExpiresAt,
	).Scan(&insertedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert learning episode: %w", err)
	}
	return true, nil
}

// ListEpisodes lists episodes for repository, newest first, bounded by limit.
func (s *LearningStore) ListEpisodes(ctx context.Context, repository string, limit int) ([]LearningEpisode, error) {
	if err := requireRepo(repository); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id, repository, data_class, stage, event_type, actor_standing,
		task_id, room_id, run_id, source_ref, source_hash,
		duplicate_cluster, failure_kind, is_holdout, attestation, created_at, expires_at, tombstoned_at
		FROM learning.episodes WHERE repository = $1 ORDER BY created_at DESC LIMIT $2`, repository, limit)
	if err != nil {
		return nil, fmt.Errorf("list learning episodes: %w", err)
	}
	defer rows.Close()
	var out []LearningEpisode
	for rows.Next() {
		var ep LearningEpisode
		if err := rows.Scan(
			&ep.ID, &ep.Repository, &ep.DataClass, &ep.Stage, &ep.EventType, &ep.ActorStanding,
			&ep.TaskID, &ep.RoomID, &ep.RunID, &ep.SourceRef, &ep.SourceHash,
			&ep.DuplicateCluster, &ep.FailureKind, &ep.IsHoldout, &ep.Attestation, &ep.CreatedAt, &ep.ExpiresAt, &ep.TombstonedAt,
		); err != nil {
			return nil, fmt.Errorf("scan learning episode: %w", err)
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

// CreateClaim inserts a new claim (version 1) and its initial append-only claim_history row.
func (s *LearningStore) CreateClaim(ctx context.Context, repository string, c LearningClaim, reasonCode string) (LearningClaim, error) {
	if err := requireRepo(repository); err != nil {
		return LearningClaim{}, err
	}
	c.Repository = repository
	if c.Version <= 0 {
		c.Version = 1
	}
	if c.Paths == nil {
		c.Paths = []string{}
	}
	if c.Symbols == nil {
		c.Symbols = []string{}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningClaim{}, fmt.Errorf("create learning claim: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	err = tx.QueryRow(ctx, `INSERT INTO learning.claims (
		id, repository, scope_type, owner_subject, data_class, stage, role, kind,
		paths, symbols, task_class, friction, lesson, verification, content_sha,
		status, version, validity_epoch, last_evaluation_id, expires_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
	RETURNING created_at, updated_at`,
		c.ID, c.Repository, c.ScopeType, c.OwnerSubject, c.DataClass, c.Stage, c.Role, c.Kind,
		c.Paths, c.Symbols, c.TaskClass, c.Friction, c.Lesson, c.Verification, c.ContentSHA,
		c.Status, c.Version, c.ValidityEpoch, c.LastEvaluationID, c.ExpiresAt,
	).Scan(&c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return LearningClaim{}, fmt.Errorf("create learning claim: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.claim_history (
		claim_id, repository, version, status, content_sha, lesson, verification, actor_role, evaluation_id, reason_code
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		c.ID, c.Repository, c.Version, c.Status, c.ContentSHA, c.Lesson, c.Verification, string(s.role), c.LastEvaluationID, reasonCode,
	); err != nil {
		return LearningClaim{}, fmt.Errorf("create learning claim history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningClaim{}, fmt.Errorf("create learning claim: commit: %w", err)
	}
	return c, nil
}

// GetClaim fetches one claim scoped to repository.
func (s *LearningStore) GetClaim(ctx context.Context, repository, id string) (LearningClaim, error) {
	if err := requireRepo(repository); err != nil {
		return LearningClaim{}, err
	}
	var c LearningClaim
	err := s.pool.QueryRow(ctx, `SELECT id, repository, scope_type, owner_subject, data_class, stage, role, kind,
		paths, symbols, task_class, friction, lesson, verification, content_sha,
		status, version, validity_epoch, last_evaluation_id,
		created_at, updated_at, last_confirmed_at, last_used_at, expires_at, tombstoned_at
		FROM learning.claims WHERE repository = $1 AND id = $2`, repository, id).Scan(
		&c.ID, &c.Repository, &c.ScopeType, &c.OwnerSubject, &c.DataClass, &c.Stage, &c.Role, &c.Kind,
		&c.Paths, &c.Symbols, &c.TaskClass, &c.Friction, &c.Lesson, &c.Verification, &c.ContentSHA,
		&c.Status, &c.Version, &c.ValidityEpoch, &c.LastEvaluationID,
		&c.CreatedAt, &c.UpdatedAt, &c.LastConfirmedAt, &c.LastUsedAt, &c.ExpiresAt, &c.TombstonedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningClaim{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningClaim{}, fmt.Errorf("get learning claim: %w", err)
	}
	return c, nil
}

// ListClaims returns claims for repository filtered optionally by status (empty returns all).
func (s *LearningStore) ListClaims(ctx context.Context, repository, status string, limit int) ([]LearningClaim, error) {
	if err := requireRepo(repository); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var (
		rows pgx.Rows
		err  error
	)
	if status == "" {
		rows, err = s.pool.Query(ctx, `SELECT id, repository, scope_type, owner_subject, data_class, stage, role, kind,
			paths, symbols, task_class, friction, lesson, verification, content_sha,
			status, version, validity_epoch, last_evaluation_id,
			created_at, updated_at, last_confirmed_at, last_used_at, expires_at, tombstoned_at
			FROM learning.claims WHERE repository = $1 ORDER BY updated_at DESC, id ASC LIMIT $2`, repository, limit)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT id, repository, scope_type, owner_subject, data_class, stage, role, kind,
			paths, symbols, task_class, friction, lesson, verification, content_sha,
			status, version, validity_epoch, last_evaluation_id,
			created_at, updated_at, last_confirmed_at, last_used_at, expires_at, tombstoned_at
			FROM learning.claims WHERE repository = $1 AND status = $2 ORDER BY updated_at DESC, id ASC LIMIT $3`, repository, status, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list learning claims: %w", err)
	}
	defer rows.Close()
	var out []LearningClaim
	for rows.Next() {
		var c LearningClaim
		if err := rows.Scan(
			&c.ID, &c.Repository, &c.ScopeType, &c.OwnerSubject, &c.DataClass, &c.Stage, &c.Role, &c.Kind,
			&c.Paths, &c.Symbols, &c.TaskClass, &c.Friction, &c.Lesson, &c.Verification, &c.ContentSHA,
			&c.Status, &c.Version, &c.ValidityEpoch, &c.LastEvaluationID,
			&c.CreatedAt, &c.UpdatedAt, &c.LastConfirmedAt, &c.LastUsedAt, &c.ExpiresAt, &c.TombstonedAt,
		); err != nil {
			return nil, fmt.Errorf("scan learning claim: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// TransitionClaimStatus updates a claim's status with optimistic version checking and appends a
// learning.claim_history row in the same transaction.
func (s *LearningStore) TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (LearningClaim, error) {
	if err := requireRepo(repository); err != nil {
		return LearningClaim{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningClaim{}, fmt.Errorf("transition learning claim: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var c LearningClaim
	err = tx.QueryRow(ctx, `UPDATE learning.claims
		SET status = $3,
			version = version + 1,
			last_evaluation_id = CASE WHEN $4 <> '' THEN $4 ELSE last_evaluation_id END,
			updated_at = now()
		WHERE repository = $1 AND id = $2 AND version = $5
		RETURNING id, repository, scope_type, owner_subject, data_class, stage, role, kind,
			paths, symbols, task_class, friction, lesson, verification, content_sha,
			status, version, validity_epoch, last_evaluation_id,
			created_at, updated_at, last_confirmed_at, last_used_at, expires_at, tombstoned_at`,
		repository, id, newStatus, evaluationID, expectedVersion,
	).Scan(
		&c.ID, &c.Repository, &c.ScopeType, &c.OwnerSubject, &c.DataClass, &c.Stage, &c.Role, &c.Kind,
		&c.Paths, &c.Symbols, &c.TaskClass, &c.Friction, &c.Lesson, &c.Verification, &c.ContentSHA,
		&c.Status, &c.Version, &c.ValidityEpoch, &c.LastEvaluationID,
		&c.CreatedAt, &c.UpdatedAt, &c.LastConfirmedAt, &c.LastUsedAt, &c.ExpiresAt, &c.TombstonedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if qErr := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM learning.claims WHERE repository = $1 AND id = $2)`, repository, id).Scan(&exists); qErr == nil && exists {
			return LearningClaim{}, ErrVersionConflict
		}
		return LearningClaim{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningClaim{}, fmt.Errorf("transition learning claim: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.claim_history (
		claim_id, repository, version, status, content_sha, lesson, verification, actor_role, evaluation_id, reason_code
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		c.ID, c.Repository, c.Version, c.Status, c.ContentSHA, c.Lesson, c.Verification, string(s.role), evaluationID, reasonCode,
	); err != nil {
		return LearningClaim{}, fmt.Errorf("append learning claim history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningClaim{}, fmt.Errorf("transition learning claim: commit: %w", err)
	}
	return c, nil
}

// MarkClaimRetention updates a claim's status, expires_at, and/or tombstoned_at under optimistic
// concurrency without deleting the row; physical deletion happens exclusively under
// learning_retention + RLS (two-half retention, Q14, A3).
func (s *LearningStore) MarkClaimRetention(ctx context.Context, repository, id string, expectedVersion int, newStatus string, expiresAt, tombstonedAt *time.Time, reasonCode string) (LearningClaim, error) {
	if err := requireRepo(repository); err != nil {
		return LearningClaim{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningClaim{}, fmt.Errorf("mark claim retention: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var c LearningClaim
	err = tx.QueryRow(ctx, `UPDATE learning.claims
		SET status = CASE WHEN $3 <> '' THEN $3 ELSE status END,
			expires_at = COALESCE($4, expires_at),
			tombstoned_at = COALESCE($5, tombstoned_at),
			version = version + 1,
			updated_at = now()
		WHERE repository = $1 AND id = $2 AND version = $6
		RETURNING id, repository, scope_type, owner_subject, data_class, stage, role, kind,
			paths, symbols, task_class, friction, lesson, verification, content_sha,
			status, version, validity_epoch, last_evaluation_id,
			created_at, updated_at, last_confirmed_at, last_used_at, expires_at, tombstoned_at`,
		repository, id, newStatus, expiresAt, tombstonedAt, expectedVersion,
	).Scan(
		&c.ID, &c.Repository, &c.ScopeType, &c.OwnerSubject, &c.DataClass, &c.Stage, &c.Role, &c.Kind,
		&c.Paths, &c.Symbols, &c.TaskClass, &c.Friction, &c.Lesson, &c.Verification, &c.ContentSHA,
		&c.Status, &c.Version, &c.ValidityEpoch, &c.LastEvaluationID,
		&c.CreatedAt, &c.UpdatedAt, &c.LastConfirmedAt, &c.LastUsedAt, &c.ExpiresAt, &c.TombstonedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if qErr := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM learning.claims WHERE repository = $1 AND id = $2)`, repository, id).Scan(&exists); qErr == nil && exists {
			return LearningClaim{}, ErrVersionConflict
		}
		return LearningClaim{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningClaim{}, fmt.Errorf("mark claim retention: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.claim_history (
		claim_id, repository, version, status, content_sha, lesson, verification, actor_role, evaluation_id, reason_code
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'',$9)`,
		c.ID, c.Repository, c.Version, c.Status, c.ContentSHA, c.Lesson, c.Verification, string(s.role), reasonCode,
	); err != nil {
		return LearningClaim{}, fmt.Errorf("append retention history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningClaim{}, fmt.Errorf("mark claim retention: commit: %w", err)
	}
	return c, nil
}

// TombstoneClaim marks a claim tombstoned for later deletion by learning_retention (A13).
func (s *LearningStore) TombstoneClaim(ctx context.Context, repository, id string, expectedVersion int, reasonCode string) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("tombstone learning claim: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var version int
	var contentSHA, lesson, verification string
	err = tx.QueryRow(ctx, `UPDATE learning.claims
		SET status = 'retired', version = version + 1, tombstoned_at = now(), updated_at = now()
		WHERE repository = $1 AND id = $2 AND version = $3
		RETURNING version, content_sha, lesson, verification`,
		repository, id, expectedVersion,
	).Scan(&version, &contentSHA, &lesson, &verification)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrVersionConflict
	}
	if err != nil {
		return fmt.Errorf("tombstone learning claim: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.claim_history (
		claim_id, repository, version, status, content_sha, lesson, verification, actor_role, reason_code
	) VALUES ($1,$2,$3,'retired',$4,$5,$6,$7,$8)`,
		id, repository, version, contentSHA, lesson, verification, string(s.role), reasonCode,
	); err != nil {
		return fmt.Errorf("tombstone learning claim history: %w", err)
	}
	return tx.Commit(ctx)
}

// ListClaimHistory returns the append-only version history for a claim in ascending version order.
func (s *LearningStore) ListClaimHistory(ctx context.Context, repository, claimID string) ([]LearningClaimHistory, error) {
	if err := requireRepo(repository); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT seq, claim_id, repository, version, status, content_sha, lesson, verification, actor_role, evaluation_id, reason_code, created_at
		FROM learning.claim_history WHERE repository = $1 AND claim_id = $2 ORDER BY version ASC`, repository, claimID)
	if err != nil {
		return nil, fmt.Errorf("list claim history: %w", err)
	}
	defer rows.Close()
	var out []LearningClaimHistory
	for rows.Next() {
		var h LearningClaimHistory
		if err := rows.Scan(&h.Seq, &h.ClaimID, &h.Repository, &h.Version, &h.Status, &h.ContentSHA, &h.Lesson, &h.Verification, &h.ActorRole, &h.EvaluationID, &h.ReasonCode, &h.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan claim history: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// AddEdge idempotently records a typed evidence graph edge scoped to repository.
func (s *LearningStore) AddEdge(ctx context.Context, repository string, e LearningEdge) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.edges (
		id, repository, from_type, from_id, to_type, to_id, relation, actor_role, evaluation_id
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	ON CONFLICT (repository, from_type, from_id, to_type, to_id, relation) DO NOTHING`,
		e.ID, repository, e.FromType, e.FromID, e.ToType, e.ToID, e.Relation, string(s.role), e.EvaluationID,
	)
	if err != nil {
		return fmt.Errorf("add learning edge: %w", err)
	}
	return nil
}

// ListEdges returns graph edges touching node (from_id or to_id) within repository.
func (s *LearningStore) ListEdges(ctx context.Context, repository, nodeID string) ([]LearningEdge, error) {
	if err := requireRepo(repository); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, repository, from_type, from_id, to_type, to_id, relation, actor_role, evaluation_id, created_at
		FROM learning.edges WHERE repository = $1 AND (from_id = $2 OR to_id = $2) ORDER BY created_at ASC`, repository, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list learning edges: %w", err)
	}
	defer rows.Close()
	var out []LearningEdge
	for rows.Next() {
		var e LearningEdge
		if err := rows.Scan(&e.ID, &e.Repository, &e.FromType, &e.FromID, &e.ToType, &e.ToID, &e.Relation, &e.ActorRole, &e.EvaluationID, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan learning edge: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RecordRetrieval inserts one bounded recall audit record in learning.retrievals.
func (s *LearningStore) RecordRetrieval(ctx context.Context, repository string, r LearningRetrieval) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	if r.SelectedIDs == nil {
		r.SelectedIDs = []string{}
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.retrievals (
		id, repository, run_id, task_id, stage, manifest_sha, variant_sha, policy_hash,
		outcome, abstention_reason, candidate_count, selected_ids, scores, expires_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		r.ID, repository, r.RunID, r.TaskID, r.Stage, r.ManifestSHA, r.VariantSHA, r.PolicyHash,
		r.Outcome, r.AbstentionReason, r.CandidateCount, r.SelectedIDs, jsonOrEmpty(r.Scores), r.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("record learning retrieval: %w", err)
	}
	return nil
}

// InsertEvaluation inserts an append-only evaluation decision. PostgreSQL grants allow only
// learning_evaluate to execute this statement (A3, A20).
func (s *LearningStore) InsertEvaluation(ctx context.Context, repository string, ev LearningEvaluation) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.evaluations (
		id, repository, candidate_type, candidate_id, phase, data_class, baseline_sha,
		corpus_version, experiment_policy_hash, manifest_sha, manifest, primary_endpoint,
		samples_candidate, samples_control, effect_estimate, ci_low, ci_high,
		guardrails_passed, adversarial_passed, decision, reason_code, evaluator_role, evaluator_model_family
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		ev.ID, repository, ev.CandidateType, ev.CandidateID, ev.Phase, ev.DataClass, ev.BaselineSHA,
		ev.CorpusVersion, ev.ExperimentPolicyHash, ev.ManifestSHA, jsonOrEmpty(ev.Manifest), ev.PrimaryEndpoint,
		ev.SamplesCandidate, ev.SamplesControl, ev.EffectEstimate, ev.CILow, ev.CIHigh,
		ev.GuardrailsPassed, ev.AdversarialPassed, ev.Decision, ev.ReasonCode, string(s.role), ev.EvaluatorModelFamily,
	)
	if err != nil {
		return fmt.Errorf("insert learning evaluation: %w", err)
	}
	return nil
}

// GetEvaluation reads one evaluation row scoped to repository.
func (s *LearningStore) GetEvaluation(ctx context.Context, repository, id string) (LearningEvaluation, error) {
	if err := requireRepo(repository); err != nil {
		return LearningEvaluation{}, err
	}
	var ev LearningEvaluation
	err := s.pool.QueryRow(ctx, `SELECT id, repository, candidate_type, candidate_id, phase, data_class, baseline_sha,
		corpus_version, experiment_policy_hash, manifest_sha, manifest, primary_endpoint,
		samples_candidate, samples_control, effect_estimate, ci_low, ci_high,
		guardrails_passed, adversarial_passed, decision, reason_code, evaluator_role, evaluator_model_family, created_at
		FROM learning.evaluations WHERE repository = $1 AND id = $2`, repository, id).Scan(
		&ev.ID, &ev.Repository, &ev.CandidateType, &ev.CandidateID, &ev.Phase, &ev.DataClass, &ev.BaselineSHA,
		&ev.CorpusVersion, &ev.ExperimentPolicyHash, &ev.ManifestSHA, &ev.Manifest, &ev.PrimaryEndpoint,
		&ev.SamplesCandidate, &ev.SamplesControl, &ev.EffectEstimate, &ev.CILow, &ev.CIHigh,
		&ev.GuardrailsPassed, &ev.AdversarialPassed, &ev.Decision, &ev.ReasonCode, &ev.EvaluatorRole, &ev.EvaluatorModelFamily, &ev.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningEvaluation{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningEvaluation{}, fmt.Errorf("get learning evaluation: %w", err)
	}
	return ev, nil
}

// GetVariant reads the current variant pointer for (repository, scopeKey).
func (s *LearningStore) GetVariant(ctx context.Context, repository, scopeKey string) (LearningVariant, error) {
	if err := requireRepo(repository); err != nil {
		return LearningVariant{}, err
	}
	var v LearningVariant
	err := s.pool.QueryRow(ctx, `SELECT scope_key, repository, task_class, role, current_sha, previous_sha,
		canary_sha, canary_evaluation_id, current_evaluation_id, experiment_policy_hash, validity_epoch,
		version, updated_at, updated_by_role
		FROM learning.variants WHERE repository = $1 AND scope_key = $2`, repository, scopeKey).Scan(
		&v.ScopeKey, &v.Repository, &v.TaskClass, &v.Role, &v.CurrentSHA, &v.PreviousSHA,
		&v.CanarySHA, &v.CanaryEvaluationID, &v.CurrentEvaluationID, &v.ExperimentPolicyHash, &v.ValidityEpoch,
		&v.Version, &v.UpdatedAt, &v.UpdatedByRole,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningVariant{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningVariant{}, fmt.Errorf("get learning variant: %w", err)
	}
	return v, nil
}

// PromoteVariant atomically moves a scope's current_sha forward with compare-and-swap on
// expectedBaseSHA (empty inserts an initial variant row) and appends a learning.promotions row.
// PostgreSQL grants/triggers allow only learning_promote to move a pointer forward (A3).
func (s *LearningStore) PromoteVariant(ctx context.Context, repository string, v LearningVariant, expectedBaseSHA, triggeredBy, reasonCode string) (LearningVariant, error) {
	if err := requireRepo(repository); err != nil {
		return LearningVariant{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningVariant{}, fmt.Errorf("promote variant: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var out LearningVariant
	if expectedBaseSHA == "" {
		err = tx.QueryRow(ctx, `INSERT INTO learning.variants (
			scope_key, repository, task_class, role, current_sha, previous_sha,
			canary_sha, canary_evaluation_id, current_evaluation_id, experiment_policy_hash, validity_epoch,
			version, updated_by_role
		) VALUES ($1,$2,$3,$4,$5,'','','',$6,$7,$8,1,$9)
		RETURNING scope_key, repository, task_class, role, current_sha, previous_sha,
			canary_sha, canary_evaluation_id, current_evaluation_id, experiment_policy_hash, validity_epoch,
			version, updated_at, updated_by_role`,
			v.ScopeKey, repository, v.TaskClass, v.Role, v.CurrentSHA,
			v.CurrentEvaluationID, v.ExperimentPolicyHash, v.ValidityEpoch, string(s.role),
		).Scan(
			&out.ScopeKey, &out.Repository, &out.TaskClass, &out.Role, &out.CurrentSHA, &out.PreviousSHA,
			&out.CanarySHA, &out.CanaryEvaluationID, &out.CurrentEvaluationID, &out.ExperimentPolicyHash, &out.ValidityEpoch,
			&out.Version, &out.UpdatedAt, &out.UpdatedByRole,
		)
	} else {
		err = tx.QueryRow(ctx, `UPDATE learning.variants
			SET previous_sha = current_sha,
				current_sha = $3,
				canary_sha = '',
				canary_evaluation_id = '',
				current_evaluation_id = $4,
				experiment_policy_hash = $5,
				validity_epoch = $6,
				version = version + 1,
				updated_at = now(),
				updated_by_role = $7
			WHERE repository = $1 AND scope_key = $2 AND current_sha = $8
			RETURNING scope_key, repository, task_class, role, current_sha, previous_sha,
				canary_sha, canary_evaluation_id, current_evaluation_id, experiment_policy_hash, validity_epoch,
				version, updated_at, updated_by_role`,
			repository, v.ScopeKey, v.CurrentSHA, v.CurrentEvaluationID, v.ExperimentPolicyHash, v.ValidityEpoch, string(s.role), expectedBaseSHA,
		).Scan(
			&out.ScopeKey, &out.Repository, &out.TaskClass, &out.Role, &out.CurrentSHA, &out.PreviousSHA,
			&out.CanarySHA, &out.CanaryEvaluationID, &out.CurrentEvaluationID, &out.ExperimentPolicyHash, &out.ValidityEpoch,
			&out.Version, &out.UpdatedAt, &out.UpdatedByRole,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return LearningVariant{}, ErrBaseMismatch
		}
	}
	if err != nil {
		return LearningVariant{}, fmt.Errorf("promote variant: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.promotions (
		repository, scope_key, action, from_sha, to_sha, evaluation_id, experiment_policy_hash, triggered_by, actor_role, reason_code
	) VALUES ($1,$2,'promote',$3,$4,$5,$6,$7,$8,$9)`,
		repository, out.ScopeKey, expectedBaseSHA, out.CurrentSHA, out.CurrentEvaluationID, out.ExperimentPolicyHash, triggeredBy, string(s.role), reasonCode,
	); err != nil {
		return LearningVariant{}, fmt.Errorf("record promotion: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningVariant{}, fmt.Errorf("promote variant: commit: %w", err)
	}
	return out, nil
}

// RollbackVariant atomically restores current_sha to its recorded previous_sha, clears any canary,
// inserts the rollback dispute record, and appends a rollback promotion row in one transaction.
// Both learning_promote and learning_api may execute this (under the rollback trigger, A3).
func (s *LearningStore) RollbackVariant(ctx context.Context, repository, scopeKey string, dispute LearningDispute, reasonCode string) (LearningVariant, error) {
	if err := requireRepo(repository); err != nil {
		return LearningVariant{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var prevCurrent, targetPrev string
	err = tx.QueryRow(ctx, `SELECT current_sha, previous_sha FROM learning.variants WHERE repository = $1 AND scope_key = $2 FOR UPDATE`,
		repository, scopeKey).Scan(&prevCurrent, &targetPrev)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningVariant{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: read: %w", err)
	}
	if targetPrev == "" {
		return LearningVariant{}, ErrBaseMismatch
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.disputes (
		id, repository, scope, target_id, action, actor_subject, reason_code, sanitized_reason, containment_applied
	) VALUES ($1,$2,$3,$4,'rollback_adaptation',$5,$6,$7,$8)`,
		dispute.ID, repository, dispute.Scope, dispute.TargetID, dispute.ActorSubject, reasonCode, dispute.SanitizedReason, "variant_rolled_back",
	); err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: insert dispute: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('maku.rollback_dispute_id', $1, true)`, dispute.ID); err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: stage dispute id: %w", err)
	}
	var out LearningVariant
	if err := tx.QueryRow(ctx, `UPDATE learning.variants
		SET current_sha = previous_sha,
			canary_sha = '',
			canary_evaluation_id = '',
			version = version + 1,
			updated_at = now(),
			updated_by_role = $3
		WHERE repository = $1 AND scope_key = $2
		RETURNING scope_key, repository, task_class, role, current_sha, previous_sha,
			canary_sha, canary_evaluation_id, current_evaluation_id, experiment_policy_hash, validity_epoch,
			version, updated_at, updated_by_role`,
		repository, scopeKey, string(s.role),
	).Scan(
		&out.ScopeKey, &out.Repository, &out.TaskClass, &out.Role, &out.CurrentSHA, &out.PreviousSHA,
		&out.CanarySHA, &out.CanaryEvaluationID, &out.CurrentEvaluationID, &out.ExperimentPolicyHash, &out.ValidityEpoch,
		&out.Version, &out.UpdatedAt, &out.UpdatedByRole,
	); err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: update: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.promotions (
		repository, scope_key, action, from_sha, to_sha, dispute_id, experiment_policy_hash, triggered_by, actor_role, reason_code
	) VALUES ($1,$2,'rollback',$3,$4,$5,$6,$7,$8,$9)`,
		repository, scopeKey, prevCurrent, out.CurrentSHA, dispute.ID, out.ExperimentPolicyHash, dispute.ActorSubject, string(s.role), reasonCode,
	); err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: log promotion: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningVariant{}, fmt.Errorf("rollback variant: commit: %w", err)
	}
	return out, nil
}

// InsertDispute appends one human dispute record to learning.disputes.
func (s *LearningStore) InsertDispute(ctx context.Context, repository string, d LearningDispute) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.disputes (
		id, repository, scope, target_id, action, actor_subject, reason_code, sanitized_reason, containment_applied, undone_dispute_id
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		d.ID, repository, d.Scope, d.TargetID, d.Action, d.ActorSubject, d.ReasonCode, d.SanitizedReason, d.ContainmentApplied, d.UndoneDisputeID,
	)
	if err != nil {
		return fmt.Errorf("insert learning dispute: %w", err)
	}
	return nil
}

// ReserveLearningBudget atomically reserves amountMicroUSD against the UTC day ceiling for
// (repository, worker) in one SQL transaction (A3, Q18).
func (s *LearningStore) ReserveLearningBudget(ctx context.Context, repository, utcDay, worker string, amountMicroUSD, dailyLimitMicroUSD int64) (LearningBudgetDay, error) {
	if err := requireRepo(repository); err != nil {
		return LearningBudgetDay{}, err
	}
	if amountMicroUSD < 0 || dailyLimitMicroUSD <= 0 {
		return LearningBudgetDay{}, ErrBudgetExceeded
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || '|' || $2))`, utcDay, repository); err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO learning.budget_days (utc_day, repository, worker)
		VALUES ($1, $2, $3) ON CONFLICT (utc_day, repository, worker) DO NOTHING`, utcDay, repository, worker); err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: ensure row: %w", err)
	}
	var totalUsed int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(reserved_micro_usd + spent_micro_usd), 0)
		FROM learning.budget_days WHERE utc_day = $1 AND repository = $2`, utcDay, repository).Scan(&totalUsed); err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: read total: %w", err)
	}
	if totalUsed+amountMicroUSD > dailyLimitMicroUSD {
		return LearningBudgetDay{}, ErrBudgetExceeded
	}
	var row LearningBudgetDay
	if err := tx.QueryRow(ctx, `UPDATE learning.budget_days
		SET reserved_micro_usd = reserved_micro_usd + $4, updated_at = now()
		WHERE utc_day = $1 AND repository = $2 AND worker = $3
		RETURNING utc_day, repository, worker, reserved_micro_usd, spent_micro_usd, settled_micro_usd, updated_at`,
		utcDay, repository, worker, amountMicroUSD,
	).Scan(&row.UTCDay, &row.Repository, &row.Worker, &row.ReservedMicroUSD, &row.SpentMicroUSD, &row.SettledMicroUSD, &row.UpdatedAt); err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: update: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return LearningBudgetDay{}, fmt.Errorf("reserve learning budget: commit: %w", err)
	}
	return row, nil
}

// SettleLearningBudget releases a reservation and records actual settled micro-USD spend.
func (s *LearningStore) SettleLearningBudget(ctx context.Context, repository, utcDay, worker string, reservedReleaseMicroUSD, actualSpentMicroUSD int64) (LearningBudgetDay, error) {
	if err := requireRepo(repository); err != nil {
		return LearningBudgetDay{}, err
	}
	var row LearningBudgetDay
	err := s.pool.QueryRow(ctx, `UPDATE learning.budget_days
		SET reserved_micro_usd = GREATEST(0, reserved_micro_usd - $4),
			spent_micro_usd = spent_micro_usd + $5,
			settled_micro_usd = settled_micro_usd + $5,
			updated_at = now()
		WHERE utc_day = $1 AND repository = $2 AND worker = $3
		RETURNING utc_day, repository, worker, reserved_micro_usd, spent_micro_usd, settled_micro_usd, updated_at`,
		utcDay, repository, worker, reservedReleaseMicroUSD, actualSpentMicroUSD,
	).Scan(&row.UTCDay, &row.Repository, &row.Worker, &row.ReservedMicroUSD, &row.SpentMicroUSD, &row.SettledMicroUSD, &row.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningBudgetDay{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningBudgetDay{}, fmt.Errorf("settle learning budget: %w", err)
	}
	return row, nil
}

// InsertHoldoutTask appends a holdout task whose membership is fixed at ingestion (A8).
func (s *LearningStore) InsertHoldoutTask(ctx context.Context, repository string, h LearningHoldoutTask) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	if h.MaxUses <= 0 {
		h.MaxUses = 10
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.holdout_tasks (
		id, repository, corpus_version, data_class, task_id, duplicate_cluster, failure_kind, base_commit, payload, max_uses
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	ON CONFLICT DO NOTHING`,
		h.ID, repository, h.CorpusVersion, h.DataClass, h.TaskID, h.DuplicateCluster, h.FailureKind, h.BaseCommit, jsonOrEmpty(h.Payload), h.MaxUses,
	)
	if err != nil {
		return fmt.Errorf("insert holdout task: %w", err)
	}
	return nil
}

// ListHoldoutTasks reads holdout tasks for (repository, corpusVersion). Only learning_evaluate has
// SELECT on learning.holdout_tasks (A3, A8).
func (s *LearningStore) ListHoldoutTasks(ctx context.Context, repository, corpusVersion string) ([]LearningHoldoutTask, error) {
	if err := requireRepo(repository); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, repository, corpus_version, data_class, task_id, duplicate_cluster, failure_kind,
		base_commit, payload, use_count, max_uses, created_at, retired_at
		FROM learning.holdout_tasks WHERE repository = $1 AND corpus_version = $2 AND retired_at IS NULL
		ORDER BY created_at ASC`, repository, corpusVersion)
	if err != nil {
		return nil, fmt.Errorf("list holdout tasks: %w", err)
	}
	defer rows.Close()
	var out []LearningHoldoutTask
	for rows.Next() {
		var h LearningHoldoutTask
		if err := rows.Scan(&h.ID, &h.Repository, &h.CorpusVersion, &h.DataClass, &h.TaskID, &h.DuplicateCluster, &h.FailureKind,
			&h.BaseCommit, &h.Payload, &h.UseCount, &h.MaxUses, &h.CreatedAt, &h.RetiredAt); err != nil {
			return nil, fmt.Errorf("scan holdout task: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// IncrementHoldoutUse atomically increments use_count for a holdout corpus version if under max_uses (A8).
func (s *LearningStore) IncrementHoldoutUse(ctx context.Context, repository, id string) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE learning.holdout_tasks
		SET use_count = use_count + 1
		WHERE repository = $1 AND id = $2 AND retired_at IS NULL AND use_count < max_uses`, repository, id)
	if err != nil {
		return fmt.Errorf("increment holdout use: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrHoldoutExhausted
	}
	return nil
}

// UpsertBreaker stores or updates one scope's learning breaker state (learning_promote only).
func (s *LearningStore) UpsertBreaker(ctx context.Context, repository string, b LearningBreaker) error {
	if err := requireRepo(repository); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO learning.breakers (
		scope_key, repository, task_class, role, state, reason_code, rejected_streak,
		rollback_rate, dispute_rate, validity_epoch, tripped_at, recovered_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	ON CONFLICT (scope_key) DO UPDATE SET
		state = EXCLUDED.state,
		reason_code = EXCLUDED.reason_code,
		rejected_streak = EXCLUDED.rejected_streak,
		rollback_rate = EXCLUDED.rollback_rate,
		dispute_rate = EXCLUDED.dispute_rate,
		validity_epoch = EXCLUDED.validity_epoch,
		tripped_at = EXCLUDED.tripped_at,
		recovered_at = EXCLUDED.recovered_at,
		updated_at = now()`,
		b.ScopeKey, repository, b.TaskClass, b.Role, b.State, b.ReasonCode, b.RejectedStreak,
		b.RollbackRate, b.DisputeRate, b.ValidityEpoch, b.TrippedAt, b.RecoveredAt,
	)
	if err != nil {
		return fmt.Errorf("upsert learning breaker: %w", err)
	}
	return nil
}

// PruneExpiredLearning deletes only expired or tombstoned learning rows visible through RLS to
// learning_retention (A13).
func (s *LearningStore) PruneExpiredLearning(ctx context.Context) (PruneLearningResult, error) {
	var res PruneLearningResult
	t1, err := s.pool.Exec(ctx, `DELETE FROM learning.episodes`)
	if err != nil {
		return res, fmt.Errorf("prune learning episodes: %w", err)
	}
	res.EpisodesDeleted = t1.RowsAffected()

	t2, err := s.pool.Exec(ctx, `DELETE FROM learning.claims`)
	if err != nil {
		return res, fmt.Errorf("prune learning claims: %w", err)
	}
	res.ClaimsDeleted = t2.RowsAffected()

	t3, err := s.pool.Exec(ctx, `DELETE FROM learning.retrievals`)
	if err != nil {
		return res, fmt.Errorf("prune learning retrievals: %w", err)
	}
	res.RetrievalsDeleted = t3.RowsAffected()
	return res, nil
}

// MaxAdaptationMetadataBytes caps the bounded JSON metadata indexed alongside an immutable Git
// adaptation artifact in learning.adaptations. Git remains authoritative for artifact bytes.
const MaxAdaptationMetadataBytes = 32 << 10

// InsertAdaptation stores immutable adaptation metadata indexed by ID and content SHA.
// Only learning_reflect holds INSERT on learning.adaptations.
func (s *LearningStore) InsertAdaptation(ctx context.Context, repository string, a LearningAdaptation) (LearningAdaptation, error) {
	if err := requireRepo(repository); err != nil {
		return LearningAdaptation{}, err
	}
	meta := jsonOrEmpty(a.Metadata)
	if len(meta) > MaxAdaptationMetadataBytes {
		return LearningAdaptation{}, fmt.Errorf("insert learning adaptation: metadata %d bytes exceeds %d", len(meta), MaxAdaptationMetadataBytes)
	}
	if a.Status == "" {
		a.Status = "draft"
	}
	var out LearningAdaptation
	err := s.pool.QueryRow(ctx, `INSERT INTO learning.adaptations (
		id, repository, kind, data_class, base_commit, commit_sha, content_sha,
		image_digest, experiment_policy_hash, validity_epoch, status, metadata
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	RETURNING id, repository, kind, data_class, base_commit, commit_sha, content_sha,
		image_digest, experiment_policy_hash, validity_epoch, status, metadata, created_at, updated_at`,
		a.ID, repository, a.Kind, a.DataClass, a.BaseCommit, a.CommitSHA, a.ContentSHA,
		a.ImageDigest, a.ExperimentPolicyHash, a.ValidityEpoch, a.Status, meta,
	).Scan(
		&out.ID, &out.Repository, &out.Kind, &out.DataClass, &out.BaseCommit, &out.CommitSHA, &out.ContentSHA,
		&out.ImageDigest, &out.ExperimentPolicyHash, &out.ValidityEpoch, &out.Status, &out.Metadata, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return LearningAdaptation{}, fmt.Errorf("insert learning adaptation: %w", err)
	}
	return out, nil
}

// GetAdaptation reads one adaptation metadata record by ID scoped to repository.
func (s *LearningStore) GetAdaptation(ctx context.Context, repository, id string) (LearningAdaptation, error) {
	if err := requireRepo(repository); err != nil {
		return LearningAdaptation{}, err
	}
	var out LearningAdaptation
	err := s.pool.QueryRow(ctx, `SELECT id, repository, kind, data_class, base_commit, commit_sha, content_sha,
		image_digest, experiment_policy_hash, validity_epoch, status, metadata, created_at, updated_at
		FROM learning.adaptations WHERE repository = $1 AND id = $2`, repository, id,
	).Scan(
		&out.ID, &out.Repository, &out.Kind, &out.DataClass, &out.BaseCommit, &out.CommitSHA, &out.ContentSHA,
		&out.ImageDigest, &out.ExperimentPolicyHash, &out.ValidityEpoch, &out.Status, &out.Metadata, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningAdaptation{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningAdaptation{}, fmt.Errorf("get learning adaptation: %w", err)
	}
	return out, nil
}

// GetAdaptationByContentSHA reads one adaptation metadata record by exact content SHA scoped to repository.
func (s *LearningStore) GetAdaptationByContentSHA(ctx context.Context, repository, contentSHA string) (LearningAdaptation, error) {
	if err := requireRepo(repository); err != nil {
		return LearningAdaptation{}, err
	}
	var out LearningAdaptation
	err := s.pool.QueryRow(ctx, `SELECT id, repository, kind, data_class, base_commit, commit_sha, content_sha,
		image_digest, experiment_policy_hash, validity_epoch, status, metadata, created_at, updated_at
		FROM learning.adaptations WHERE repository = $1 AND content_sha = $2
		ORDER BY created_at DESC LIMIT 1`, repository, contentSHA,
	).Scan(
		&out.ID, &out.Repository, &out.Kind, &out.DataClass, &out.BaseCommit, &out.CommitSHA, &out.ContentSHA,
		&out.ImageDigest, &out.ExperimentPolicyHash, &out.ValidityEpoch, &out.Status, &out.Metadata, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningAdaptation{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningAdaptation{}, fmt.Errorf("get learning adaptation by sha: %w", err)
	}
	return out, nil
}

// UpdateAdaptationStatus transitions an adaptation's status (e.g. draft -> evaluating -> current/rolled_back).
func (s *LearningStore) UpdateAdaptationStatus(ctx context.Context, repository, id, status string) (LearningAdaptation, error) {
	if err := requireRepo(repository); err != nil {
		return LearningAdaptation{}, err
	}
	var out LearningAdaptation
	err := s.pool.QueryRow(ctx, `UPDATE learning.adaptations
		SET status = $3, updated_at = now()
		WHERE repository = $1 AND id = $2
		RETURNING id, repository, kind, data_class, base_commit, commit_sha, content_sha,
			image_digest, experiment_policy_hash, validity_epoch, status, metadata, created_at, updated_at`,
		repository, id, status,
	).Scan(
		&out.ID, &out.Repository, &out.Kind, &out.DataClass, &out.BaseCommit, &out.CommitSHA, &out.ContentSHA,
		&out.ImageDigest, &out.ExperimentPolicyHash, &out.ValidityEpoch, &out.Status, &out.Metadata, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LearningAdaptation{}, ErrLearningNotFound
	}
	if err != nil {
		return LearningAdaptation{}, fmt.Errorf("update learning adaptation status: %w", err)
	}
	return out, nil
}
