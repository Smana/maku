// SPDX-License-Identifier: Apache-2.0

package store

import (
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type learningTestEnv struct {
	super     string
	roomsBkr  string
	roomsRet  string
	lOwner    string
	lAPI      *LearningStore
	lReflect  *LearningStore
	lEvaluate *LearningStore
	lPromote  *LearningStore
	lRetent   *LearningStore
	dsns      map[Role]string
}

func setupLearningEnv(t *testing.T) *learningTestEnv {
	t.Helper()
	adminURL := startFreshPostgres(t)
	res, err := Bootstrap(t.Context(), adminURL, BootstrapOptions{IncludeLearning: true})
	if err != nil {
		t.Fatalf("Bootstrap(IncludeLearning): %v", err)
	}
	dsns := map[Role]string{}
	for _, r := range append(append([]Role(nil), fixedRoles...), LearningRoles()...) {
		u, err := BuildRoleDSN(adminURL, "", 0, "rooms", r, res.Passwords[r], "disable", "")
		if err != nil {
			t.Fatalf("BuildRoleDSN(%s): %v", r, err)
		}
		dsns[r] = u
	}
	if _, err := Migrate(t.Context(), dsns[RoleOwner], slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("Migrate rooms: %v", err)
	}
	if _, err := MigrateLearning(t.Context(), dsns[RoleLearningOwner], slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("MigrateLearning: %v", err)
	}
	open := func(r Role) *LearningStore {
		s, err := OpenLearning(t.Context(), dsns[r], r)
		if err != nil {
			t.Fatalf("OpenLearning(%s): %v", r, err)
		}
		t.Cleanup(s.Close)
		return s
	}
	return &learningTestEnv{
		super:     inDB(adminURL, "rooms"),
		roomsBkr:  dsns[RoleBroker],
		roomsRet:  dsns[RoleRetention],
		lOwner:    dsns[RoleLearningOwner],
		lAPI:      open(RoleLearningAPI),
		lReflect:  open(RoleLearningReflect),
		lEvaluate: open(RoleLearningEvaluate),
		lPromote:  open(RoleLearningPromote),
		lRetent:   open(RoleLearningRetention),
		dsns:      dsns,
	}
}

func expectDenied(t *testing.T, dsn, desc, sql string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatalf("%s: connect: %v", desc, err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), sql); err == nil {
		t.Fatalf("%s: expected permission/trigger refusal, but SQL succeeded:\n%s", desc, sql)
	}
}

func TestLearningRoleGrantsAndAuthorityBoundaries(t *testing.T) {
	env := setupLearningEnv(t)

	// Seed a room row as rooms_broker to prove learning roles cannot read or mutate room tables.
	exec(t, env.roomsBkr, `INSERT INTO rooms (room_id, driver, fallback_driver, retention) VALUES ('3kq7x2ma', 'system:factory', 'system:factory', '7 days')`)

	t.Run("no learning role can touch public.rooms or public.events", func(t *testing.T) {
		for _, role := range LearningRoles() {
			dsn := env.dsns[role]
			expectDenied(t, dsn, string(role)+" select public.rooms", `SELECT * FROM public.rooms`)
			expectDenied(t, dsn, string(role)+" select public.events", `SELECT * FROM public.events`)
			expectDenied(t, dsn, string(role)+" delete public.rooms", `DELETE FROM public.rooms`)
		}
	})

	t.Run("rooms_broker and rooms_retention have zero access to learning schema", func(t *testing.T) {
		for _, role := range []Role{RoleBroker, RoleRetention} {
			dsn := env.dsns[role]
			expectDenied(t, dsn, string(role)+" select learning.claims", `SELECT * FROM learning.claims`)
			expectDenied(t, dsn, string(role)+" delete learning.episodes", `DELETE FROM learning.episodes`)
		}
	})

	t.Run("end-to-end authority boundaries across api, reflect, evaluate, promote, retention", func(t *testing.T) {
		repo := "acme/app"
		// 1. learning_api ingests normal and holdout episodes idempotently.
		ep := LearningEpisode{
			ID: "ep_01", Repository: repo, DataClass: "public", Stage: "verify",
			EventType: "check_failed", ActorStanding: "maintainer", SourceRef: "pr:12", SourceHash: "h1",
			DuplicateCluster: "cluster-1", FailureKind: "chart_render",
			Attestation: json.RawMessage(`{"check":"chart-render"}`),
		}
		inserted, err := env.lAPI.InsertEpisode(t.Context(), repo, ep)
		if err != nil || !inserted {
			t.Fatalf("InsertEpisode first: inserted=%v err=%v", inserted, err)
		}
		inserted2, err := env.lAPI.InsertEpisode(t.Context(), repo, ep)
		if err != nil || inserted2 {
			t.Fatalf("InsertEpisode duplicate: inserted=%v err=%v", inserted2, err)
		}
		holdoutEp := LearningEpisode{
			ID: "ep_holdout", Repository: repo, DataClass: "public", Stage: "verify",
			EventType: "check_failed", ActorStanding: "system", SourceRef: "pr:99", SourceHash: "h99",
			DuplicateCluster: "cluster-99", FailureKind: "chart_render", IsHoldout: true,
			Attestation: json.RawMessage(`{"secret_eval":"holdout"}`),
		}
		if _, err := env.lAPI.InsertEpisode(t.Context(), repo, holdoutEp); err != nil {
			t.Fatalf("InsertEpisode holdout: %v", err)
		}
		// learning_reflect must NOT see holdout episodes (RLS policy, A8).
		reflectEps, err := env.lReflect.ListEpisodes(t.Context(), repo, 50)
		if err != nil {
			t.Fatalf("reflect ListEpisodes: %v", err)
		}
		if len(reflectEps) != 1 || reflectEps[0].ID != "ep_01" {
			t.Fatalf("reflect saw %d episodes (%+v), want only non-holdout ep_01", len(reflectEps), reflectEps)
		}

		// 2. learning_api inserts holdout task (write-only) and cannot SELECT it back.
		ht := LearningHoldoutTask{
			ID: "ht_01", Repository: repo, CorpusVersion: "v1", DataClass: "public",
			TaskID: "task-99", DuplicateCluster: "cluster-99", FailureKind: "chart_render",
			BaseCommit: "abc123", Payload: json.RawMessage(`{"expected":"pass"}`), MaxUses: 1,
		}
		if err := env.lAPI.InsertHoldoutTask(t.Context(), repo, ht); err != nil {
			t.Fatalf("api InsertHoldoutTask: %v", err)
		}
		for _, role := range []Role{RoleLearningAPI, RoleLearningReflect, RoleLearningPromote, RoleLearningRetention} {
			expectDenied(t, env.dsns[role], string(role)+" select holdout_tasks", `SELECT * FROM learning.holdout_tasks`)
		}
		// learning_evaluate CAN read holdout_tasks and enforce use budget.
		hts, err := env.lEvaluate.ListHoldoutTasks(t.Context(), repo, "v1")
		if err != nil || len(hts) != 1 || hts[0].ID != "ht_01" {
			t.Fatalf("evaluate ListHoldoutTasks = (%+v, %v)", hts, err)
		}
		if err := env.lEvaluate.IncrementHoldoutUse(t.Context(), repo, "ht_01"); err != nil {
			t.Fatalf("IncrementHoldoutUse first: %v", err)
		}
		if err := env.lEvaluate.IncrementHoldoutUse(t.Context(), repo, "ht_01"); !errors.Is(err, ErrHoldoutExhausted) {
			t.Fatalf("IncrementHoldoutUse past max_uses = %v, want ErrHoldoutExhausted", err)
		}

		// 3. learning_reflect creates quarantined claim, cannot activate it, cannot delete anything.
		claim := LearningClaim{
			ID: "les_01", Repository: repo, ScopeType: "repository", DataClass: "public",
			Stage: "verify", Role: "implementer", Kind: "verification_gap",
			Paths: []string{"charts/**"}, Friction: "Missing chart render", Lesson: "Run chart render suite",
			Verification: "render exits 0", ContentSHA: "sha_v1", Status: "quarantined", Version: 1,
		}
		if _, err := env.lAPI.CreateClaim(t.Context(), repo, claim, "forged"); err == nil {
			t.Fatal("learning_api must not be able to create claims")
		}
		created, err := env.lReflect.CreateClaim(t.Context(), repo, claim, "reflection")
		if err != nil {
			t.Fatalf("reflect CreateClaim: %v", err)
		}
		if _, err := env.lReflect.TransitionClaimStatus(t.Context(), repo, created.ID, 1, "active", "ev_fake", "self_promote"); err == nil {
			t.Fatal("learning_reflect must not be able to activate a claim")
		}
		expectDenied(t, env.dsns[RoleLearningReflect], "reflect delete claims", `DELETE FROM learning.claims`)
		expectDenied(t, env.dsns[RoleLearningReflect], "reflect delete episodes", `DELETE FROM learning.episodes`)

		// 4. Only learning_evaluate inserts evaluations; evaluations are append-only; reflect cannot read manifest column.
		ev := LearningEvaluation{
			ID: "ev_01", Repository: repo, CandidateType: "claim", CandidateID: "les_01",
			Phase: "canary", DataClass: "public", BaselineSHA: "base0", CorpusVersion: "v1",
			ExperimentPolicyHash: "pol1", ManifestSHA: "man1", Manifest: json.RawMessage(`{"perTask":[1,0]}`),
			PrimaryEndpoint: "human_rescue", SamplesCandidate: 100, SamplesControl: 100,
			EffectEstimate: 0.2, CILow: 0.05, CIHigh: 0.35, GuardrailsPassed: true, AdversarialPassed: true,
			Decision: "promote", ReasonCode: "passed", EvaluatorModelFamily: "google",
		}
		for _, badStore := range []*LearningStore{env.lAPI, env.lReflect, env.lPromote} {
			if err := badStore.InsertEvaluation(t.Context(), repo, ev); err == nil {
				t.Fatalf("%s must not insert into learning.evaluations", badStore.Role())
			}
		}
		if err := env.lEvaluate.InsertEvaluation(t.Context(), repo, ev); err != nil {
			t.Fatalf("evaluate InsertEvaluation: %v", err)
		}
		expectDenied(t, env.dsns[RoleLearningEvaluate], "evaluate update evaluations", `UPDATE learning.evaluations SET decision = 'reject'`)
		expectDenied(t, env.dsns[RoleLearningReflect], "reflect read evaluation manifest", `SELECT manifest FROM learning.evaluations`)

		// 5. learning_promote activates claim with optimistic version check and promotes variants via CAS.
		if _, err := env.lPromote.TransitionClaimStatus(t.Context(), repo, "les_01", 99, "active", "ev_01", "promoted"); !errors.Is(err, ErrVersionConflict) {
			t.Fatalf("stale version transition = %v, want ErrVersionConflict", err)
		}
		if _, err := env.lPromote.TransitionClaimStatus(t.Context(), repo, "les_01", 1, "active", "", "missing_eval"); err == nil {
			t.Fatal("promoting claim without last_evaluation_id must fail")
		}
		active, err := env.lPromote.TransitionClaimStatus(t.Context(), repo, "les_01", 1, "active", "ev_01", "promoted")
		if err != nil || active.Status != "active" || active.Version != 2 {
			t.Fatalf("promote claim: got (%+v, %v)", active, err)
		}

		// Variant CAS promotion + api rollback trigger enforcement (A3).
		scopeKey := repo + "|docs|implementer"
		v1, err := env.lPromote.PromoteVariant(t.Context(), repo, LearningVariant{
			ScopeKey: scopeKey, TaskClass: "docs", Role: "implementer",
			CurrentSHA: "sha_v1", CurrentEvaluationID: "ev_01", ExperimentPolicyHash: "pol1",
		}, "", "system:promote", "initial")
		if err != nil || v1.CurrentSHA != "sha_v1" {
			t.Fatalf("initial PromoteVariant: (%+v, %v)", v1, err)
		}
		// Stale base CAS fails closed.
		if _, err := env.lPromote.PromoteVariant(t.Context(), repo, LearningVariant{
			ScopeKey: scopeKey, CurrentSHA: "sha_v2", CurrentEvaluationID: "ev_01",
		}, "wrong_base", "system:promote", "stale"); !errors.Is(err, ErrBaseMismatch) {
			t.Fatalf("stale PromoteVariant = %v, want ErrBaseMismatch", err)
		}
		v2, err := env.lPromote.PromoteVariant(t.Context(), repo, LearningVariant{
			ScopeKey: scopeKey, CurrentSHA: "sha_v2", CurrentEvaluationID: "ev_01", ExperimentPolicyHash: "pol1",
		}, "sha_v1", "system:promote", "upgrade")
		if err != nil || v2.CurrentSHA != "sha_v2" || v2.PreviousSHA != "sha_v1" {
			t.Fatalf("second PromoteVariant: (%+v, %v)", v2, err)
		}
		// learning_api CANNOT promote forward.
		expectDenied(t, env.dsns[RoleLearningAPI], "api forward promote variant",
			`UPDATE learning.variants SET current_sha = 'sha_evil', canary_sha = '' WHERE scope_key = '`+scopeKey+`'`)
		// learning_api CAN roll back to previous_sha with dispute record in the same transaction.
		rolled, err := env.lAPI.RollbackVariant(t.Context(), repo, scopeKey, LearningDispute{
			ID: "disp_rb1", Scope: "adaptation", TargetID: scopeKey, ActorSubject: "oidc:alice",
		}, "human_rollback")
		if err != nil || rolled.CurrentSHA != "sha_v1" {
			t.Fatalf("api RollbackVariant: (%+v, %v)", rolled, err)
		}

		// 6. UTC budget reservation and settlement.
		b1, err := env.lReflect.ReserveLearningBudget(t.Context(), repo, "20261129", "reflect", 400_000, 1_000_000)
		if err != nil || b1.ReservedMicroUSD != 400_000 {
			t.Fatalf("ReserveLearningBudget 1: (%+v, %v)", b1, err)
		}
		if _, err := env.lEvaluate.ReserveLearningBudget(t.Context(), repo, "20261129", "evaluate", 700_000, 1_000_000); !errors.Is(err, ErrBudgetExceeded) {
			t.Fatalf("ReserveLearningBudget over ceiling = %v, want ErrBudgetExceeded", err)
		}
		settled, err := env.lReflect.SettleLearningBudget(t.Context(), repo, "20261129", "reflect", 400_000, 350_000)
		if err != nil || settled.ReservedMicroUSD != 0 || settled.SpentMicroUSD != 350_000 {
			t.Fatalf("SettleLearningBudget: (%+v, %v)", settled, err)
		}

		// 7. learning_retention deletes ONLY expired or tombstoned rows under RLS, never active ones.
		past := time.Now().Add(-time.Hour)
		expEp := LearningEpisode{
			ID: "ep_expired", Repository: repo, DataClass: "public", Stage: "verify",
			EventType: "ci_fix", ActorStanding: "system", SourceRef: "pr:old", SourceHash: "hold",
			ExpiresAt: &past,
		}
		if _, err := env.lAPI.InsertEpisode(t.Context(), repo, expEp); err != nil {
			t.Fatalf("InsertEpisode expired: %v", err)
		}
		pruned, err := env.lRetent.PruneExpiredLearning(t.Context())
		if err != nil {
			t.Fatalf("PruneExpiredLearning: %v", err)
		}
		if pruned.EpisodesDeleted != 1 || pruned.ClaimsDeleted != 0 {
			t.Fatalf("PruneExpiredLearning = %+v, want EpisodesDeleted=1 ClaimsDeleted=0", pruned)
		}
		// Active claim must still exist!
		if _, err := env.lAPI.GetClaim(t.Context(), repo, "les_01"); err != nil {
			t.Fatalf("active claim les_01 disappeared after retention prune: %v", err)
		}

		// 8. Adaptation metadata isolation: learning_reflect inserts draft, learning_promote cannot
		// insert but can update status, and learning_api/learning_evaluate are read-only.
		ad, err := env.lReflect.InsertAdaptation(t.Context(), repo, LearningAdaptation{
			ID: "ad_01", Kind: "prompt", DataClass: "public",
			BaseCommit:           "0123456789abcdef0123456789abcdef01234567",
			CommitSHA:            "fedcba9876543210fedcba9876543210fedcba98",
			ContentSHA:           "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			ExperimentPolicyHash: "pol1", ValidityEpoch: "ep1", Status: "draft",
			Metadata: []byte(`{"scope":"charts"}`),
		})
		if err != nil || ad.Status != "draft" {
			t.Fatalf("InsertAdaptation: (%+v, %v)", ad, err)
		}
		if _, err := env.lPromote.InsertAdaptation(t.Context(), repo, LearningAdaptation{
			ID: "ad_promote_insert", Kind: "prompt", DataClass: "public",
			BaseCommit: ad.BaseCommit, CommitSHA: ad.CommitSHA, ContentSHA: ad.ContentSHA,
			ExperimentPolicyHash: "pol1", Status: "draft",
		}); err == nil {
			t.Fatal("learning_promote unexpectedly inserted into learning.adaptations")
		}
		gotBySHA, err := env.lPromote.GetAdaptationByContentSHA(t.Context(), repo, ad.ContentSHA)
		if err != nil || gotBySHA.ID != "ad_01" {
			t.Fatalf("GetAdaptationByContentSHA: (%+v, %v)", gotBySHA, err)
		}
		upd, err := env.lPromote.UpdateAdaptationStatus(t.Context(), repo, "ad_01", "current")
		if err != nil || upd.Status != "current" {
			t.Fatalf("UpdateAdaptationStatus: (%+v, %v)", upd, err)
		}
		expectDenied(t, env.dsns[RoleLearningEvaluate], "evaluate update adaptation",
			`UPDATE learning.adaptations SET status = 'current' WHERE id = 'ad_01'`)
	})
}
