// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/store/learningmigrations"
)

// learningMigrateLock is the dedicated advisory lock id for learning migrations, distinct from
// migrateLock ("rooms") so room and learning migrators never block each other (A2).
const learningMigrateLock = 0x6c6561726e696e67 // "learning"

const (
	createLearningRevisions = `CREATE TABLE IF NOT EXISTS learning.revisions (
		version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`
	grantLearningRevisions = `GRANT USAGE ON SCHEMA learning TO learning_api, learning_reflect, learning_evaluate, learning_promote, learning_retention;
		GRANT SELECT (version) ON learning.revisions TO learning_api, learning_reflect, learning_evaluate, learning_promote, learning_retention`
	recordLearningSQL        = `INSERT INTO learning.revisions (version, checksum) VALUES ($1, $2)`
	newestLearningVersionSQL = `SELECT coalesce(max(version), '') FROM learning.revisions`
)

// MigrateLearning applies the embedded learning migrations as learning_owner into the learning
// schema, recording each file's SHA-256 in learning.revisions under its own advisory lock (A2).
// It never touches public.room_broker_revisions or any room table.
func MigrateLearning(ctx context.Context, dsn string, log *slog.Logger) (int, error) {
	files, err := learningmigrations.Files()
	if err != nil {
		return 0, fmt.Errorf("migrate learning: %w", err)
	}
	return migrateLearning(ctx, dsn, files, log)
}

func migrateLearning(ctx context.Context, dsn string, files []learningmigrations.File, log *slog.Logger) (int, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return 0, fmt.Errorf("migrate learning: connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	if _, err := CheckLearning(ctx, conn, RoleLearningOwner); err != nil {
		return 0, fmt.Errorf("migrate learning: %w", err)
	}
	if err := lockLearning(ctx, conn, log); err != nil {
		return 0, err
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", learningMigrateLock)
	}()

	var schemaExists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'learning')`).Scan(&schemaExists); err != nil {
		return 0, fmt.Errorf("migrate learning: check schema: %w", err)
	}
	if !schemaExists {
		if _, err := conn.Exec(ctx, `CREATE SCHEMA learning AUTHORIZATION learning_owner`); err != nil {
			return 0, fmt.Errorf("migrate learning: create schema learning (run maku db bootstrap --learning first): %w", err)
		}
	}

	applied, err := recordedLearning(ctx, conn)
	if err != nil {
		return 0, err
	}
	pending, err := validateLearningFiles(files, applied)
	if err != nil {
		return 0, err
	}
	if _, err := conn.Exec(ctx, createLearningRevisions); err != nil {
		return 0, fmt.Errorf("migrate learning: revisions table: %w", err)
	}
	if _, err := conn.Exec(ctx, grantLearningRevisions); err != nil {
		return 0, fmt.Errorf("migrate learning: revisions grant: %w", err)
	}
	n := 0
	for _, f := range pending {
		if err := applyLearning(ctx, conn, f); err != nil {
			return n, fmt.Errorf("migrate learning: %s: %w", f.Name, err)
		}
		log.Info("learning migration applied", "file", f.Name)
		n++
	}
	return n, nil
}

func lockLearning(ctx context.Context, conn *pgx.Conn, log *slog.Logger) error {
	waited := false
	for {
		var got bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", learningMigrateLock).Scan(&got); err != nil {
			return fmt.Errorf("migrate learning: lock: %w", err)
		}
		if got {
			return nil
		}
		if !waited {
			log.Info("waiting for another learning migrator")
			waited = true
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("migrate learning: lock: %w", ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

func recordedLearning(ctx context.Context, conn *pgx.Conn) (map[string]string, error) {
	applied := map[string]string{}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('learning.revisions') IS NOT NULL").Scan(&exists); err != nil {
		return nil, fmt.Errorf("migrate learning: revisions: %w", err)
	}
	if !exists {
		return applied, nil
	}
	rows, err := conn.Query(ctx, "SELECT version, checksum FROM learning.revisions")
	if err != nil {
		return nil, fmt.Errorf("migrate learning: revisions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v, c string
		if err := rows.Scan(&v, &c); err != nil {
			return nil, fmt.Errorf("migrate learning: revisions: %w", err)
		}
		applied[v] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate learning: revisions: %w", err)
	}
	return applied, nil
}

func validateLearningFiles(files []learningmigrations.File, applied map[string]string) ([]learningmigrations.File, error) {
	shipped := map[string]bool{}
	var pending []learningmigrations.File
	for _, f := range files {
		shipped[f.Version] = true
		c, ok := applied[f.Version]
		if !ok {
			pending = append(pending, f)
			continue
		}
		if sum := checksum(f.Body); c != sum {
			return nil, fmt.Errorf("migrate learning: %s (version %s) changed after it was applied: recorded checksum %s, now %s",
				f.Name, f.Version, c, sum)
		}
	}
	newest := ""
	for v := range applied {
		if !shipped[v] {
			return nil, fmt.Errorf("migrate learning: the database has version %s, which this binary does not ship: it is newer than the code", v)
		}
		newest = max(newest, v)
	}
	for _, f := range pending {
		if f.Version < newest {
			return nil, fmt.Errorf("migrate learning: %s is pending but version %s is already applied: history must stay linear", f.Name, newest)
		}
	}
	return pending, nil
}

func applyLearning(ctx context.Context, conn *pgx.Conn, f learningmigrations.File) error {
	sum := checksum(f.Body)
	if !f.NoTx {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, f.Body); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if _, err := tx.Exec(ctx, recordLearningSQL, f.Version, sum); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		return tx.Commit(ctx)
	}
	for _, stmt := range splitTxModeNoneStatements(f.Body) {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	_, err := conn.Exec(context.WithoutCancel(ctx), recordLearningSQL, f.Version, sum)
	return err
}

// LearningSchemaCurrent verifies that learning.revisions matches the newest embedded learning
// migration shipped by this binary.
func (s *LearningStore) SchemaCurrent(ctx context.Context) error {
	files, err := learningmigrations.Files()
	if err != nil {
		return fmt.Errorf("learning schema check: %w", err)
	}
	if len(files) == 0 {
		return nil
	}
	want := files[len(files)-1].Version
	var exists, readable bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('learning.revisions') IS NOT NULL,
		coalesce(has_column_privilege(to_regclass('learning.revisions'), 'version', 'SELECT'), false)`).Scan(&exists, &readable); err != nil {
		return fmt.Errorf("learning schema check: %w", err)
	}
	if !exists {
		return tag(ErrSchemaBehind, fmt.Errorf("learning schema is at none, binary needs %s: run maku-learning migrate", want))
	}
	if !readable {
		return fmt.Errorf("learning schema check: %s cannot read learning.revisions", s.role)
	}
	var have string
	if err := s.pool.QueryRow(ctx, newestLearningVersionSQL).Scan(&have); err != nil {
		return fmt.Errorf("learning schema check: %w", err)
	}
	shipped := false
	for _, f := range files {
		shipped = shipped || f.Version == have
	}
	switch {
	case have == "":
		return tag(ErrSchemaBehind, fmt.Errorf("learning schema is at none, binary needs %s: run maku-learning migrate", want))
	case !shipped || have > want:
		return tag(ErrSchemaAhead, fmt.Errorf("learning database has version %s, newer than binary %s", have, want))
	case have < want:
		return tag(ErrSchemaBehind, fmt.Errorf("learning schema is at %s, binary needs %s: run maku-learning migrate", have, want))
	}
	return nil
}
