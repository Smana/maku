// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestBootstrapAndMigrateLearningIsolation(t *testing.T) {
	t.Run("bootstrap without learning creates only the three rooms roles and broker migrates unchanged", func(t *testing.T) {
		adminURL := startFreshPostgres(t)
		res, err := Bootstrap(t.Context(), adminURL, BootstrapOptions{})
		if err != nil {
			t.Fatalf("Bootstrap(): %v", err)
		}
		if !slices.Equal(res.RolesCreated, fixedRoles) {
			t.Fatalf("RolesCreated = %v, want %v", res.RolesCreated, fixedRoles)
		}
		assertRolesWorkEndToEnd(t, adminURL, "rooms", res)
	})

	t.Run("bootstrap with learning creates nine roles and isolated learning schema", func(t *testing.T) {
		adminURL := startFreshPostgres(t)
		res, err := Bootstrap(t.Context(), adminURL, BootstrapOptions{IncludeLearning: true})
		if err != nil {
			t.Fatalf("Bootstrap(IncludeLearning): %v", err)
		}
		wantRoles := append(append([]Role(nil), fixedRoles...), LearningRoles()...)
		if !slices.Equal(res.RolesCreated, wantRoles) {
			t.Fatalf("RolesCreated = %v, want %v", res.RolesCreated, wantRoles)
		}

		// Broker migrations run independently and record only public.room_broker_revisions.
		assertRolesWorkEndToEnd(t, adminURL, "rooms", res)

		// MigrateLearning refuses non-owner roles (e.g. rooms_owner and learning_api).
		roomsOwnerDSN, err := BuildRoleDSN(adminURL, "", 0, "rooms", RoleOwner, res.Passwords[RoleOwner], "disable", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateLearning(t.Context(), roomsOwnerDSN, slog.New(slog.DiscardHandler)); !errors.Is(err, ErrWrongRole) {
			t.Fatalf("MigrateLearning as rooms_owner = %v, want ErrWrongRole", err)
		}
		apiDSN, err := BuildRoleDSN(adminURL, "", 0, "rooms", RoleLearningAPI, res.Passwords[RoleLearningAPI], "disable", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateLearning(t.Context(), apiDSN, slog.New(slog.DiscardHandler)); !errors.Is(err, ErrWrongRole) {
			t.Fatalf("MigrateLearning as learning_api = %v, want ErrWrongRole", err)
		}

		// MigrateLearning as learning_owner succeeds and is idempotent.
		lOwnerDSN, err := BuildRoleDSN(adminURL, "", 0, "rooms", RoleLearningOwner, res.Passwords[RoleLearningOwner], "disable", "")
		if err != nil {
			t.Fatal(err)
		}
		n, err := MigrateLearning(t.Context(), lOwnerDSN, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("MigrateLearning: %v", err)
		}
		if n == 0 {
			t.Fatal("expected at least one learning migration applied")
		}
		n2, err := MigrateLearning(t.Context(), lOwnerDSN, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("second MigrateLearning: %v", err)
		}
		if n2 != 0 {
			t.Fatalf("second MigrateLearning applied %d, want 0", n2)
		}

		// Every learning login role passes OpenLearning and SchemaCurrent, and refuses wrong-role DSN.
		for _, role := range LearningLoginRoles() {
			dsn, err := BuildRoleDSN(adminURL, "", 0, "rooms", role, res.Passwords[role], "disable", "")
			if err != nil {
				t.Fatal(err)
			}
			ls, err := OpenLearning(t.Context(), dsn, role)
			if err != nil {
				t.Fatalf("OpenLearning(%s): %v", role, err)
			}
			if err := ls.SchemaCurrent(t.Context()); err != nil {
				ls.Close()
				t.Fatalf("SchemaCurrent(%s): %v", role, err)
			}
			ls.Close()

			// Wrong role must fail closed on current_user.
			wrong := RoleLearningEvaluate
			if role == RoleLearningEvaluate {
				wrong = RoleLearningReflect
			}
			if _, err := OpenLearning(t.Context(), dsn, wrong); !errors.Is(err, ErrWrongRole) {
				t.Fatalf("OpenLearning(%s with %s DSN) = %v, want ErrWrongRole", wrong, role, err)
			}
		}

		// Verify public.room_broker_revisions was untouched by MigrateLearning.
		conn, err := pgx.Connect(t.Context(), inDB(adminURL, "rooms"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(t.Context()) }()
		var lrCount int
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM learning.revisions`).Scan(&lrCount); err != nil {
			t.Fatal(err)
		}
		if lrCount != n {
			t.Fatalf("learning.revisions rows = %d, want %d", lrCount, n)
		}
		var rrHasLearning bool
		if err := conn.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM public.room_broker_revisions WHERE version = '20261129140000')`).Scan(&rrHasLearning); err != nil {
			t.Fatal(err)
		}
		if rrHasLearning {
			t.Fatal("public.room_broker_revisions must not record learning migrations")
		}
	})

	t.Run("MigrateLearning refuses when a learning login role is missing", func(t *testing.T) {
		adminURL := startFreshPostgres(t)
		exec(t, adminURL, `CREATE ROLE learning_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD 'pw'`)
		exec(t, adminURL, `CREATE DATABASE ltest OWNER learning_owner`)
		ownerDSN := as(inDB(adminURL, "ltest"), "learning_owner", "pw")
		if _, err := MigrateLearning(t.Context(), ownerDSN, slog.New(slog.DiscardHandler)); !errors.Is(err, ErrMissingRoles) {
			t.Fatalf("MigrateLearning with missing login roles = %v, want ErrMissingRoles", err)
		}
	})
}
