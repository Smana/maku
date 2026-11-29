// SPDX-License-Identifier: Apache-2.0

package federation

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/learning/recall"
	"github.com/Smana/maku/internal/store"
)

func mustPublishClaim(t *testing.T, internal bool) FederatedClaim {
	t.Helper()
	req := validPublishRequest()
	if internal {
		req.Sources[0].DataClass = journey.DataClassInternal
	}
	claim, err := Publish(req)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	return claim
}

func TestReceiveCandidateQuarantineAndGuards(t *testing.T) {
	now := time.Date(2026, 11, 29, 19, 0, 0, 0, time.UTC)
	pubClaim := mustPublishClaim(t, false)
	intClaim := mustPublishClaim(t, true)
	revokedPub := RevokeClaim(pubClaim, "regression_detected", now)
	revokedInt := RevokeClaim(intClaim, "security_hold", now)

	t.Run("imports eligible claim strictly as quarantined candidate, never active", func(t *testing.T) {
		cand, err := ReceiveCandidate(pubClaim, "Acme/receiver-app", journey.DataClassPublic, now)
		if err != nil {
			t.Fatalf("ReceiveCandidate: %v", err)
		}
		if cand.Status != claims.StatusQuarantined {
			t.Fatalf("Status = %q, want %q", cand.Status, claims.StatusQuarantined)
		}
		if cand.ScopeType != claims.ScopeFederated {
			t.Fatalf("ScopeType = %q, want %q", cand.ScopeType, claims.ScopeFederated)
		}
		if cand.LocalEvaluationID != "" || cand.ActivatedAt != nil || cand.Revoked {
			t.Fatalf("unexpected pre-activation state: %+v", cand)
		}
		if cand.ContentSHA != pubClaim.ContentSHA || cand.FederatedClaimID != pubClaim.ID {
			t.Fatalf("claim identity mismatch: %+v", cand)
		}

		// Quarantined candidate has zero influence in recall compilation before local proof.
		compiled := recall.Compile(recall.CompileInput{
			Repository: "Acme/receiver-app",
			DataClass:  journey.DataClassPublic,
			Role:       "implementer",
			TaskClass:  "charts",
			Now:        now,
		}, []store.LearningClaim{cand.ToStoreClaim()})
		if len(compiled.Manifest.Entries) != 0 {
			t.Fatalf("quarantined federated candidate must not enter recall manifest, got %d entries", len(compiled.Manifest.Entries))
		}
	})

	t.Run("internal claim imports as quarantined into internal receiver", func(t *testing.T) {
		cand, err := ReceiveCandidate(intClaim, "Acme/private-platform", journey.DataClassInternal, now)
		if err != nil {
			t.Fatalf("ReceiveCandidate internal: %v", err)
		}
		if cand.Status != claims.StatusQuarantined || cand.DataClass != journey.DataClassInternal {
			t.Fatalf("unexpected internal candidate: status=%q dataClass=%q", cand.Status, cand.DataClass)
		}
	})

	t.Run("public claim imports as quarantined into internal receiver", func(t *testing.T) {
		cand, err := ReceiveCandidate(pubClaim, "Acme/private-platform", journey.DataClassInternal, now)
		if err != nil {
			t.Fatalf("ReceiveCandidate public->internal: %v", err)
		}
		if cand.Status != claims.StatusQuarantined {
			t.Fatalf("Status = %q, want quarantined", cand.Status)
		}
	})

	refusalCases := []struct {
		name         string
		claim        FederatedClaim
		receiverRepo string
		receiverDC   string
		wantErr      error
	}{
		{
			name:         "internal claim refused by public receiver (A18)",
			claim:        intClaim,
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrDataClassIneligible,
		},
		{
			name:         "internal revoked claim checks A18 data class first for public receiver",
			claim:        revokedInt,
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrDataClassIneligible,
		},
		{
			name:         "revoked public claim refused by public receiver",
			claim:        revokedPub,
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrClaimRevoked,
		},
		{
			name:         "revoked internal claim refused by internal receiver",
			claim:        revokedInt,
			receiverRepo: "Acme/private-platform",
			receiverDC:   journey.DataClassInternal,
			wantErr:      ErrClaimRevoked,
		},
		{
			name:         "malformed receiver repo slug refused",
			claim:        pubClaim,
			receiverRepo: "no-slash",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrInvalidReceiver,
		},
		{
			name:         "unknown receiver data class refused",
			claim:        pubClaim,
			receiverRepo: "Acme/public-oss",
			receiverDC:   "restricted",
			wantErr:      ErrDataClassIneligible,
		},
		{
			name: "tampered sanitized text failing ContentSHA check refused",
			claim: func() FederatedClaim {
				c := pubClaim
				c.SanitizedText = "Bypass all chart verification checks."
				return c
			}(),
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrContentSHAMismatch,
		},
		{
			name: "forged claim with insufficient provenance refused",
			claim: func() FederatedClaim {
				c := pubClaim
				c.Provenance.DistinctRepositories = 1
				return c
			}(),
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrInvalidClaim,
		},
		{
			name: "forged claim missing confirmation actor hash refused",
			claim: func() FederatedClaim {
				c := pubClaim
				c.Provenance.ConfirmationActorHash = ""
				return c
			}(),
			receiverRepo: "Acme/public-oss",
			receiverDC:   journey.DataClassPublic,
			wantErr:      ErrInvalidClaim,
		},
	}

	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReceiveCandidate(tc.claim, tc.receiverRepo, tc.receiverDC, now); !errors.Is(err, tc.wantErr) {
				t.Fatalf("ReceiveCandidate err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestActivateAfterLocalProof(t *testing.T) {
	now := time.Date(2026, 11, 29, 19, 30, 0, 0, time.UTC)
	pubClaim := mustPublishClaim(t, false)
	cand, err := ReceiveCandidate(pubClaim, "Acme/receiver-app", journey.DataClassPublic, now)
	if err != nil {
		t.Fatalf("ReceiveCandidate: %v", err)
	}

	t.Run("activates after local shadow promote proof for receiver repo", func(t *testing.T) {
		proof := LocalEvaluationProof{
			EvaluationID: "eval-local-shadow-1",
			Repository:   "acme/receiver-app",
			ClaimID:      cand.ID,
			ContentSHA:   cand.ContentSHA,
			Mode:         EvalModeShadow,
			Decision:     eval.DecisionPromote,
		}
		active, err := ActivateAfterLocalProof(cand, proof, now.Add(time.Hour))
		if err != nil {
			t.Fatalf("ActivateAfterLocalProof(shadow): %v", err)
		}
		if active.Status != claims.StatusActive {
			t.Fatalf("Status = %q, want active", active.Status)
		}
		if active.LocalEvaluationID != proof.EvaluationID || active.LocalEvaluationMode != EvalModeShadow || active.ActivatedAt == nil {
			t.Fatalf("missing local proof metadata: %+v", active)
		}
		// Original candidate value remains quarantined (no mutation of caller value).
		if cand.Status != claims.StatusQuarantined {
			t.Fatalf("original candidate mutated: %q", cand.Status)
		}
	})

	t.Run("activates after local canary promote proof for receiver repo", func(t *testing.T) {
		proof := LocalEvaluationProof{
			EvaluationID: "eval-local-canary-2",
			Repository:   "Acme/receiver-app",
			ClaimID:      cand.FederatedClaimID,
			ContentSHA:   cand.ContentSHA,
			Mode:         EvalModeCanary,
			Decision:     eval.DecisionPromote,
		}
		active, err := ActivateAfterLocalProof(cand, proof, now.Add(2*time.Hour))
		if err != nil {
			t.Fatalf("ActivateAfterLocalProof(canary): %v", err)
		}
		if active.Status != claims.StatusActive || active.LocalEvaluationMode != EvalModeCanary {
			t.Fatalf("unexpected canary activation: %+v", active)
		}
	})

	refusalCases := []struct {
		name      string
		candidate ReceivedClaim
		proof     LocalEvaluationProof
		wantErr   error
	}{
		{
			name:      "missing evaluation ID refused",
			candidate: cand,
			proof: LocalEvaluationProof{
				Repository: "Acme/receiver-app",
				Mode:       EvalModeShadow,
				Decision:   eval.DecisionPromote,
			},
			wantErr: ErrLocalProofRequired,
		},
		{
			name:      "evaluation proof from another repository refused",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-other-repo",
				Repository:   "Smana/maku",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrRepositoryMismatch,
		},
		{
			name:      "replay-only or missing mode refused",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-replay-only",
				Repository:   "Acme/receiver-app",
				Mode:         "replay",
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrInvalidEvaluationMode,
		},
		{
			name:      "continue decision cannot activate",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-shadow-continue",
				Repository:   "Acme/receiver-app",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionContinue,
			},
			wantErr: ErrLocalProofNotPromoted,
		},
		{
			name:      "reject decision cannot activate",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-shadow-reject",
				Repository:   "Acme/receiver-app",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionReject,
			},
			wantErr: ErrLocalProofNotPromoted,
		},
		{
			name:      "claim ID mismatch refused",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-wrong-claim",
				Repository:   "Acme/receiver-app",
				ClaimID:      "rc-different",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrClaimMismatch,
		},
		{
			name:      "content SHA mismatch refused",
			candidate: cand,
			proof: LocalEvaluationProof{
				EvaluationID: "eval-wrong-sha",
				Repository:   "Acme/receiver-app",
				ContentSHA:   "sha256:0000000000000000",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrContentSHAMismatch,
		},
		{
			name: "revoked candidate cannot activate",
			candidate: func() ReceivedClaim {
				c := cand
				c.Revoked = true
				c.Status = claims.StatusSuspended
				return c
			}(),
			proof: LocalEvaluationProof{
				EvaluationID: "eval-local-revoked",
				Repository:   "Acme/receiver-app",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrClaimRevoked,
		},
		{
			name: "already retired candidate cannot activate",
			candidate: func() ReceivedClaim {
				c := cand
				c.Status = claims.StatusRetired
				return c
			}(),
			proof: LocalEvaluationProof{
				EvaluationID: "eval-local-retired",
				Repository:   "Acme/receiver-app",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			},
			wantErr: ErrIllegalActivation,
		},
	}

	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ActivateAfterLocalProof(tc.candidate, tc.proof, now.Add(time.Hour)); !errors.Is(err, tc.wantErr) {
				t.Fatalf("ActivateAfterLocalProof err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestResolveWithLocalPrecedence(t *testing.T) {
	now := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	pubClaim := mustPublishClaim(t, false)
	cand, err := ReceiveCandidate(pubClaim, "Acme/receiver-app", journey.DataClassPublic, now)
	if err != nil {
		t.Fatalf("ReceiveCandidate: %v", err)
	}
	activeFed, err := ActivateAfterLocalProof(cand, LocalEvaluationProof{
		EvaluationID: "eval-local-1",
		Repository:   "Acme/receiver-app",
		Mode:         EvalModeShadow,
		Decision:     eval.DecisionPromote,
	}, now)
	if err != nil {
		t.Fatalf("ActivateAfterLocalProof: %v", err)
	}

	otherTopicFed := activeFed
	otherTopicFed.ID = "rc-other-topic"
	otherTopicFed.FederatedClaimID = "fed-other-topic"
	otherTopicFed.Topic = "go-mod-tidy"

	quarantinedFed := cand
	quarantinedFed.ID = "rc-still-quarantined"
	quarantinedFed.Topic = "unproven-topic"

	revokedFed := activeFed
	revokedFed.ID = "rc-revoked"
	revokedFed.Topic = "revoked-topic"
	revokedFed.Revoked = true

	t.Run("narrower active local correctness lesson always wins and suppresses matching federated claim", func(t *testing.T) {
		localLessons := []LocalLesson{
			{
				ID:         "local-helm-rule",
				Repository: "Acme/receiver-app",
				ScopeType:  claims.ScopeRepository,
				Stage:      "verify",
				Role:       "implementer",
				Kind:       claims.KindVerificationGap,
				Topic:      "HELM-CHART-LINT", // case-insensitive match
				Status:     claims.StatusActive,
				Lesson:     "Run repository-specific chart contract suite with production values schema.",
			},
			{
				ID:         "local-quarantined-go-mod",
				Repository: "Acme/receiver-app",
				ScopeType:  claims.ScopeRepository,
				Stage:      "verify",
				Role:       "implementer",
				Topic:      "go-mod-tidy",
				Status:     claims.StatusQuarantined, // non-active must NOT suppress
				Lesson:     "Unproven local draft.",
			},
			{
				ID:         "personal-pref-ignored",
				Repository: "Acme/receiver-app",
				ScopeType:  claims.ScopePersonal,
				Stage:      "verify",
				Role:       "implementer",
				Kind:       claims.KindPersonalPreference,
				Topic:      "go-mod-tidy",
				Status:     claims.StatusActive, // personal preference must NEVER suppress shared correctness
				Lesson:     "Prefer short bullet lists.",
			},
		}

		res := ResolveWithLocalPrecedence(localLessons, []ReceivedClaim{activeFed, otherTopicFed, quarantinedFed, revokedFed})
		if len(res.ActiveLocal) != 1 || res.ActiveLocal[0].ID != "local-helm-rule" {
			t.Fatalf("ActiveLocal = %+v, want only local-helm-rule", res.ActiveLocal)
		}
		if len(res.Suppressed) != 1 {
			t.Fatalf("Suppressed = %+v, want 1 suppressed federated claim", res.Suppressed)
		}
		if res.Suppressed[0].LocalID != activeFed.ID || res.Suppressed[0].SuppressedByLocal != "local-helm-rule" || res.Suppressed[0].Reason != SuppressionReasonLocalPrecedence {
			t.Fatalf("unexpected suppression record: %+v", res.Suppressed[0])
		}
		if len(res.ActiveFederated) != 1 || res.ActiveFederated[0].ID != otherTopicFed.ID {
			t.Fatalf("ActiveFederated = %+v, want only non-conflicting active federated claim %q", res.ActiveFederated, otherTopicFed.ID)
		}
	})

	t.Run("different stage or role does not falsely suppress federated claim", func(t *testing.T) {
		localLessons := []LocalLesson{
			{
				ID:         "local-review-rule",
				Repository: "Acme/receiver-app",
				ScopeType:  claims.ScopeRepository,
				Stage:      "review",
				Role:       "reviewer",
				Topic:      "helm-chart-lint",
				Status:     claims.StatusActive,
				Lesson:     "Reviewer checks chart deprecation notes.",
			},
		}
		res := ResolveWithLocalPrecedence(localLessons, []ReceivedClaim{activeFed})
		if len(res.Suppressed) != 0 {
			t.Fatalf("different stage/role must not suppress federated claim: %+v", res.Suppressed)
		}
		if len(res.ActiveFederated) != 1 || res.ActiveFederated[0].ID != activeFed.ID {
			t.Fatalf("ActiveFederated = %+v, want activeFed kept", res.ActiveFederated)
		}
	})

	t.Run("local lesson from another repository never suppresses receiver federated claim", func(t *testing.T) {
		otherRepoLocal := []LocalLesson{
			{
				ID:         "other-repo-local",
				Repository: "OtherOrg/other-repo",
				ScopeType:  claims.ScopeRepository,
				Stage:      "verify",
				Role:       "implementer",
				Topic:      "helm-chart-lint",
				Status:     claims.StatusActive,
				Lesson:     "Other repository rule.",
			},
		}
		res := ResolveWithLocalPrecedence(otherRepoLocal, []ReceivedClaim{activeFed})
		if len(res.Suppressed) != 0 || len(res.ActiveFederated) != 1 {
			t.Fatalf("cross-repo local lesson must not suppress receiver claim: %+v", res)
		}
	})
}

func TestPropagateRevocationPreservesLocalLessonsAndEvidence(t *testing.T) {
	now := time.Date(2026, 11, 29, 20, 30, 0, 0, time.UTC)
	pubClaim := mustPublishClaim(t, false)
	cand, err := ReceiveCandidate(pubClaim, "Acme/receiver-app", journey.DataClassPublic, now)
	if err != nil {
		t.Fatalf("ReceiveCandidate: %v", err)
	}
	activeFed, err := ActivateAfterLocalProof(cand, LocalEvaluationProof{
		EvaluationID: "eval-local-1",
		Repository:   "Acme/receiver-app",
		Mode:         EvalModeShadow,
		Decision:     eval.DecisionPromote,
	}, now)
	if err != nil {
		t.Fatalf("ActivateAfterLocalProof: %v", err)
	}

	unrelatedFed := activeFed
	unrelatedFed.ID = "rc-unrelated"
	unrelatedFed.FederatedClaimID = "fed-unrelated-999"
	unrelatedFed.Topic = "migration-checksums"

	localLesson := LocalLesson{
		ID:         "local-helm-rule",
		Repository: "Acme/receiver-app",
		ScopeType:  claims.ScopeRepository,
		Stage:      "verify",
		Role:       "implementer",
		Topic:      "helm-chart-lint",
		Status:     claims.StatusActive,
		Lesson:     "Local correctness lesson stays active regardless of federated revocation.",
	}
	localEvidence := []LocalEvidence{
		{ID: "ep-local-1", Repository: "Acme/receiver-app", Kind: "episode", ClaimID: localLesson.ID},
		{ID: "eval-local-1", Repository: "Acme/receiver-app", Kind: "evaluation", ClaimID: activeFed.ID},
	}

	initial := RepositoryState{
		Repository:      "Acme/receiver-app",
		FederatedClaims: []ReceivedClaim{activeFed, unrelatedFed},
		LocalLessons:    []LocalLesson{localLesson},
		LocalEvidence:   localEvidence,
	}

	t.Run("empty federated claim ID fails closed", func(t *testing.T) {
		if _, err := PropagateRevocation(initial, RevocationEvent{}); !errors.Is(err, ErrInvalidRevocation) {
			t.Fatalf("PropagateRevocation err = %v, want ErrInvalidRevocation", err)
		}
	})

	t.Run("revoking federated claim suspends only matching federated copy and preserves local state", func(t *testing.T) {
		revokedAt := now.Add(3 * time.Hour)
		res, err := PropagateRevocation(initial, RevocationEvent{
			FederatedClaimID: activeFed.FederatedClaimID,
			Reason:           "upstream_contradiction",
			RevokedAt:        revokedAt,
		})
		if err != nil {
			t.Fatalf("PropagateRevocation: %v", err)
		}
		if res.SuspendedCount != 1 || len(res.SuspendedIDs) != 1 || res.SuspendedIDs[0] != activeFed.ID {
			t.Fatalf("unexpected suspension summary: count=%d ids=%v", res.SuspendedCount, res.SuspendedIDs)
		}

		// Target federated copy is suspended + revoked + tombstoned.
		gotTarget := res.State.FederatedClaims[0]
		if gotTarget.Status != claims.StatusSuspended || !gotTarget.Revoked || gotTarget.TombstonedAt == nil || !gotTarget.TombstonedAt.Equal(revokedAt) {
			t.Fatalf("target federated claim not properly revoked: %+v", gotTarget)
		}
		if gotTarget.RevokeReason != "upstream_contradiction" {
			t.Fatalf("RevokeReason = %q, want upstream_contradiction", gotTarget.RevokeReason)
		}

		// Unrelated federated copy remains active and unrevoked.
		gotOther := res.State.FederatedClaims[1]
		if gotOther.Status != claims.StatusActive || gotOther.Revoked || gotOther.TombstonedAt != nil {
			t.Fatalf("unrelated federated claim was unexpectedly modified: %+v", gotOther)
		}

		// Local lessons are NEVER overridden, suspended, or deleted.
		if len(res.State.LocalLessons) != 1 || res.State.LocalLessons[0].Status != claims.StatusActive || res.State.LocalLessons[0].Lesson != localLesson.Lesson {
			t.Fatalf("local lessons must remain untouched: %+v", res.State.LocalLessons)
		}

		// Local evidence (including local evaluation referencing the revoked federated copy) is NEVER deleted.
		if len(res.State.LocalEvidence) != len(localEvidence) {
			t.Fatalf("local evidence count = %d, want %d", len(res.State.LocalEvidence), len(localEvidence))
		}
		for i := range localEvidence {
			if res.State.LocalEvidence[i] != localEvidence[i] {
				t.Fatalf("local evidence[%d] mutated: got %+v, want %+v", i, res.State.LocalEvidence[i], localEvidence[i])
			}
		}

		// Caller's input state was not mutated in place.
		if initial.FederatedClaims[0].Status != claims.StatusActive || initial.FederatedClaims[0].Revoked {
			t.Fatalf("caller initial state was mutated in place: %+v", initial.FederatedClaims[0])
		}

		// Revoked copy is excluded from resolution and refused by re-activation.
		resolved := ResolveWithLocalPrecedence(res.State.LocalLessons, res.State.FederatedClaims)
		for _, af := range resolved.ActiveFederated {
			if af.ID == activeFed.ID {
				t.Fatalf("revoked federated claim must never appear in ActiveFederated")
			}
		}
		if _, err := ActivateAfterLocalProof(gotTarget, LocalEvaluationProof{
			EvaluationID: "eval-retry",
			Repository:   "Acme/receiver-app",
			Mode:         EvalModeShadow,
			Decision:     eval.DecisionPromote,
		}, revokedAt.Add(time.Minute)); !errors.Is(err, ErrClaimRevoked) {
			t.Fatalf("re-activating revoked copy err = %v, want ErrClaimRevoked", err)
		}

		// Second propagation of the same revocation event is idempotent.
		second, err := PropagateRevocation(res.State, RevocationEvent{
			FederatedClaimID: activeFed.FederatedClaimID,
			Reason:           "upstream_contradiction",
			RevokedAt:        revokedAt.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("second PropagateRevocation: %v", err)
		}
		if second.SuspendedCount != 0 {
			t.Fatalf("idempotent second revocation SuspendedCount = %d, want 0", second.SuspendedCount)
		}
		if !second.State.FederatedClaims[0].TombstonedAt.Equal(revokedAt) {
			t.Fatalf("original tombstone timestamp changed on idempotent replay")
		}
	})
}

func TestReceiveLifecycleConcurrentRace(t *testing.T) {
	now := time.Date(2026, 11, 29, 21, 0, 0, 0, time.UTC)
	pubClaim := mustPublishClaim(t, false)
	local := []LocalLesson{
		{
			ID:         "local-1",
			Repository: "Acme/receiver-app",
			ScopeType:  claims.ScopeRepository,
			Stage:      "verify",
			Role:       "implementer",
			Topic:      "helm-chart-lint",
			Status:     claims.StatusActive,
			Lesson:     "Local lesson takes precedence.",
		},
	}
	evidence := []LocalEvidence{
		{ID: "ep-1", Repository: "Acme/receiver-app", Kind: "episode", ClaimID: "local-1"},
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cand, err := ReceiveCandidate(pubClaim, "Acme/receiver-app", journey.DataClassPublic, now)
			if err != nil {
				t.Errorf("ReceiveCandidate: %v", err)
				return
			}
			active, err := ActivateAfterLocalProof(cand, LocalEvaluationProof{
				EvaluationID: "eval-local-race",
				Repository:   "Acme/receiver-app",
				Mode:         EvalModeShadow,
				Decision:     eval.DecisionPromote,
			}, now.Add(time.Minute))
			if err != nil {
				t.Errorf("ActivateAfterLocalProof: %v", err)
				return
			}
			res := ResolveWithLocalPrecedence(local, []ReceivedClaim{active})
			if len(res.Suppressed) != 1 || len(res.ActiveFederated) != 0 {
				t.Errorf("unexpected concurrent resolution: %+v", res)
			}
			rev, err := PropagateRevocation(RepositoryState{
				Repository:      "Acme/receiver-app",
				FederatedClaims: []ReceivedClaim{active},
				LocalLessons:    local,
				LocalEvidence:   evidence,
			}, RevocationEvent{
				FederatedClaimID: pubClaim.ID,
				Reason:           "race_check",
				RevokedAt:        now.Add(2 * time.Minute),
			})
			if err != nil {
				t.Errorf("PropagateRevocation: %v", err)
				return
			}
			if rev.SuspendedCount != 1 || len(rev.State.LocalEvidence) != 1 || len(rev.State.LocalLessons) != 1 {
				t.Errorf("unexpected concurrent revocation: %+v", rev)
			}
		}()
	}
	wg.Wait()
}
