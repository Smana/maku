// SPDX-License-Identifier: Apache-2.0

package federation

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/store"
)

// Closed local evaluation modes allowed to activate a quarantined federated candidate.
const (
	EvalModeShadow = "shadow"
	EvalModeCanary = "canary"

	// SuppressionReasonLocalPrecedence records why a broader federated claim was suppressed by
	// a narrower active repository correctness lesson (Q24).
	SuppressionReasonLocalPrecedence = "local_correctness_precedence"
)

// Closed error sentinels for federation reception, local activation, and revocation propagation.
var (
	// ErrInvalidReceiver indicates a missing or malformed receiving repository identifier.
	ErrInvalidReceiver = errors.New("federation: invalid receiving repository")
	// ErrInvalidClaim indicates a malformed or unverified federated claim payload.
	ErrInvalidClaim = errors.New("federation: invalid federated claim")
	// ErrContentSHAMismatch indicates a claim's content SHA does not match its canonical fields.
	ErrContentSHAMismatch = errors.New("federation: content SHA mismatch")
	// ErrDataClassIneligible indicates the receiving repository cannot receive the claim's data class (A18).
	ErrDataClassIneligible = errors.New("federation: claim data class is not eligible for receiver")
	// ErrClaimRevoked indicates the federated claim is revoked and cannot be imported or activated.
	ErrClaimRevoked = errors.New("federation: federated claim is revoked")
	// ErrIllegalActivation indicates the received candidate cannot transition to active from its current status.
	ErrIllegalActivation = errors.New("federation: candidate cannot be activated from current status")
	// ErrLocalProofRequired indicates a local shadow or canary evaluation ID is missing.
	ErrLocalProofRequired = errors.New("federation: local evaluation proof is required for activation")
	// ErrRepositoryMismatch indicates the local evaluation proof belongs to a different repository.
	ErrRepositoryMismatch = errors.New("federation: local evaluation repository does not match receiver")
	// ErrInvalidEvaluationMode indicates the local evaluation mode is neither shadow nor canary.
	ErrInvalidEvaluationMode = errors.New("federation: local evaluation mode must be shadow or canary")
	// ErrLocalProofNotPromoted indicates the local evaluation did not conclude with promote.
	ErrLocalProofNotPromoted = errors.New("federation: local evaluation decision must be promote")
	// ErrClaimMismatch indicates the local evaluation proof references a different claim.
	ErrClaimMismatch = errors.New("federation: local evaluation claim ID does not match candidate")
	// ErrInvalidRevocation indicates a malformed revocation event.
	ErrInvalidRevocation = errors.New("federation: revocation requires a federated claim ID")
)

// ReceivedClaim is a receiving repository's local copy of a FederatedClaim. It is always imported
// with Status == "quarantined" and remains inert until ActivateAfterLocalProof succeeds (Q36).
type ReceivedClaim struct {
	ID                  string     `json:"id"`
	FederatedClaimID    string     `json:"federatedClaimID"`
	Repository          string     `json:"repository"`
	ScopeType           string     `json:"scopeType"`
	DataClass           string     `json:"dataClass"`
	Stage               string     `json:"stage"`
	Role                string     `json:"role"`
	Kind                string     `json:"kind"`
	Topic               string     `json:"topic,omitempty"`
	TaskClass           string     `json:"taskClass,omitempty"`
	SanitizedText       string     `json:"sanitizedText"`
	Verification        string     `json:"verification,omitempty"`
	ContentSHA          string     `json:"contentSHA"`
	Status              string     `json:"status"`
	Provenance          Provenance `json:"provenance"`
	LocalEvaluationID   string     `json:"localEvaluationID,omitempty"`
	LocalEvaluationMode string     `json:"localEvaluationMode,omitempty"`
	Revoked             bool       `json:"revoked,omitempty"`
	RevokeReason        string     `json:"revokeReason,omitempty"`
	ReceivedAt          time.Time  `json:"receivedAt"`
	ActivatedAt         *time.Time `json:"activatedAt,omitempty"`
	TombstonedAt        *time.Time `json:"tombstonedAt,omitempty"`
}

// ToStoreClaim projects r into a store.LearningClaim for persistence or recall compilation.
// Federated claims never carry source paths, symbols, or personal owner subjects.
func (r ReceivedClaim) ToStoreClaim() store.LearningClaim {
	friction := strings.TrimSpace(r.Topic)
	if friction == "" {
		friction = "federated_procedure"
	}
	return store.LearningClaim{
		ID:               r.ID,
		Repository:       r.Repository,
		ScopeType:        claims.ScopeFederated,
		DataClass:        r.DataClass,
		Stage:            r.Stage,
		Role:             r.Role,
		Kind:             r.Kind,
		TaskClass:        r.TaskClass,
		Friction:         friction,
		Lesson:           r.SanitizedText,
		Verification:     r.Verification,
		ContentSHA:       r.ContentSHA,
		Status:           r.Status,
		Version:          1,
		LastEvaluationID: r.LocalEvaluationID,
		CreatedAt:        r.ReceivedAt,
		UpdatedAt:        r.ReceivedAt,
		TombstonedAt:     cloneTimePtr(r.TombstonedAt),
	}
}

// LocalEvaluationProof records the receiving repository's own independent shadow or canary
// evaluation verdict required before a quarantined federated candidate may activate.
type LocalEvaluationProof struct {
	EvaluationID string    `json:"evaluationID"`
	Repository   string    `json:"repository"`
	ClaimID      string    `json:"claimID,omitempty"`
	ContentSHA   string    `json:"contentSHA,omitempty"`
	Mode         string    `json:"mode"`     // "shadow" or "canary"
	Decision     string    `json:"decision"` // must be "promote"
	CompletedAt  time.Time `json:"completedAt,omitempty"`
}

// LocalLesson represents a repository-local correctness lesson used for scope precedence checks.
type LocalLesson struct {
	ID           string     `json:"id"`
	Repository   string     `json:"repository"`
	ScopeType    string     `json:"scopeType"`
	Stage        string     `json:"stage"`
	Role         string     `json:"role"`
	Kind         string     `json:"kind,omitempty"`
	Topic        string     `json:"topic"`
	TaskClass    string     `json:"taskClass,omitempty"`
	Status       string     `json:"status"`
	Lesson       string     `json:"lesson"`
	ContentSHA   string     `json:"contentSHA,omitempty"`
	TombstonedAt *time.Time `json:"tombstonedAt,omitempty"`
}

// LocalEvidence represents one repository-local evidence record (episode, attestation, or local
// evaluation) that belongs solely to the receiving repository and must never be removed by
// federated revocation propagation.
type LocalEvidence struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Kind       string `json:"kind"`
	ClaimID    string `json:"claimID,omitempty"`
}

// RepositoryState holds a receiving repository's local federated copies alongside its own
// repository lessons and local evidence.
type RepositoryState struct {
	Repository      string          `json:"repository"`
	FederatedClaims []ReceivedClaim `json:"federatedClaims"`
	LocalLessons    []LocalLesson   `json:"localLessons"`
	LocalEvidence   []LocalEvidence `json:"localEvidence"`
}

// SuppressedClaim records a broader federated claim suppressed by a narrower active local lesson.
type SuppressedClaim struct {
	FederatedClaimID  string `json:"federatedClaimID"`
	LocalID           string `json:"localID"`
	SuppressedByLocal string `json:"suppressedByLocal"`
	Reason            string `json:"reason"`
}

// ResolutionResult is the deterministic output of ResolveWithLocalPrecedence.
type ResolutionResult struct {
	ActiveLocal     []LocalLesson     `json:"activeLocal"`
	ActiveFederated []ReceivedClaim   `json:"activeFederated"`
	Suppressed      []SuppressedClaim `json:"suppressed,omitempty"`
}

// RevocationEvent instructs a receiving repository to suspend and tombstone a revoked federated
// claim copy without touching repository-local lessons or evidence.
type RevocationEvent struct {
	FederatedClaimID string    `json:"federatedClaimID"`
	Reason           string    `json:"reason,omitempty"`
	RevokedAt        time.Time `json:"revokedAt,omitempty"`
}

// RevocationResult reports the updated repository state and counts of suspended federated copies.
type RevocationResult struct {
	State          RepositoryState `json:"state"`
	SuspendedCount int             `json:"suspendedCount"`
	SuspendedIDs   []string        `json:"suspendedIDs,omitempty"`
}

// ReceiveCandidate imports a FederatedClaim into receiverRepo STRICTLY as a quarantined candidate
// (status = "quarantined", never "active"). Data-class eligibility (A18) is verified first,
// followed by revocation and integrity checks.
func ReceiveCandidate(claim FederatedClaim, receiverRepo, receiverDataClass string, now time.Time) (ReceivedClaim, error) {
	trimmedRepo := strings.TrimSpace(receiverRepo)
	normRepo := normalizeRepo(trimmedRepo)
	if !isValidRepoSlug(normRepo) {
		return ReceivedClaim{}, ErrInvalidReceiver
	}

	// Spec amendment A18: enforce data-class eligibility first.
	if !dataClassPermits(claim.DataClass, strings.TrimSpace(receiverDataClass)) {
		return ReceivedClaim{}, ErrDataClassIneligible
	}

	// Refuse revoked claims before import.
	if claim.Revoked {
		return ReceivedClaim{}, ErrClaimRevoked
	}

	// Verify claim integrity and provenance minimums so forged/unverified claims fail closed.
	if err := validateIncomingClaim(claim); err != nil {
		return ReceivedClaim{}, err
	}

	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	return ReceivedClaim{
		ID:               receivedClaimID(claim.ID, normRepo),
		FederatedClaimID: strings.TrimSpace(claim.ID),
		Repository:       trimmedRepo,
		ScopeType:        claims.ScopeFederated,
		DataClass:        claim.DataClass,
		Stage:            claim.Stage,
		Role:             claim.Role,
		Kind:             claim.Kind,
		Topic:            claim.Topic,
		TaskClass:        claim.TaskClass,
		SanitizedText:    claim.SanitizedText,
		Verification:     claim.Verification,
		ContentSHA:       claim.ContentSHA,
		Status:           claims.StatusQuarantined,
		Provenance:       claim.Provenance,
		ReceivedAt:       ts,
	}, nil
}

func validateIncomingClaim(claim FederatedClaim) error {
	if strings.TrimSpace(claim.ID) == "" || len(claim.ID) > MaxClaimIDBytes {
		return fmt.Errorf("%w: missing or oversized claim id", ErrInvalidClaim)
	}
	if strings.TrimSpace(claim.SanitizedText) == "" {
		return fmt.Errorf("%w: sanitized text is required", ErrInvalidClaim)
	}
	if claim.Kind == claims.KindPersonalPreference || !slices.Contains(claims.AllKinds(), claim.Kind) {
		return fmt.Errorf("%w: invalid kind %q", ErrInvalidClaim, claim.Kind)
	}
	if !slices.Contains(validStages, claim.Stage) {
		return fmt.Errorf("%w: invalid stage %q", ErrInvalidClaim, claim.Stage)
	}
	if !slices.Contains(validRoles, claim.Role) {
		return fmt.Errorf("%w: invalid role %q", ErrInvalidClaim, claim.Role)
	}
	if claim.Provenance.DistinctRepositories < MinUnrelatedRepositories || strings.TrimSpace(claim.Provenance.ConfirmationActorHash) == "" {
		return fmt.Errorf("%w: incomplete non-sensitive provenance", ErrInvalidClaim)
	}
	if expected := ClaimContentSHA(claim); claim.ContentSHA != expected {
		return ErrContentSHAMismatch
	}
	return nil
}

// ActivateAfterLocalProof transitions a received federated candidate to "active" ONLY after the
// receiving repository completes its own local shadow or canary evaluation with Decision == "promote".
func ActivateAfterLocalProof(candidate ReceivedClaim, proof LocalEvaluationProof, now time.Time) (ReceivedClaim, error) {
	if candidate.Revoked || candidate.Status == claims.StatusSuspended || candidate.TombstonedAt != nil {
		return ReceivedClaim{}, ErrClaimRevoked
	}
	if candidate.Status != claims.StatusQuarantined && candidate.Status != claims.StatusEvaluating {
		return ReceivedClaim{}, fmt.Errorf("%w: status %q", ErrIllegalActivation, candidate.Status)
	}
	evalID := strings.TrimSpace(proof.EvaluationID)
	if evalID == "" {
		return ReceivedClaim{}, ErrLocalProofRequired
	}
	if normalizeRepo(proof.Repository) != normalizeRepo(candidate.Repository) {
		return ReceivedClaim{}, ErrRepositoryMismatch
	}
	mode := strings.TrimSpace(proof.Mode)
	if mode != EvalModeShadow && mode != EvalModeCanary {
		return ReceivedClaim{}, fmt.Errorf("%w: got %q", ErrInvalidEvaluationMode, proof.Mode)
	}
	if strings.TrimSpace(proof.Decision) != eval.DecisionPromote {
		return ReceivedClaim{}, fmt.Errorf("%w: got %q", ErrLocalProofNotPromoted, proof.Decision)
	}
	if cid := strings.TrimSpace(proof.ClaimID); cid != "" && cid != candidate.ID && cid != candidate.FederatedClaimID {
		return ReceivedClaim{}, ErrClaimMismatch
	}
	if sha := strings.TrimSpace(proof.ContentSHA); sha != "" && sha != candidate.ContentSHA {
		return ReceivedClaim{}, ErrContentSHAMismatch
	}

	ts := now.UTC()
	switch {
	case !ts.IsZero():
	case !proof.CompletedAt.IsZero():
		ts = proof.CompletedAt.UTC()
	default:
		ts = time.Now().UTC()
	}

	activated := cloneReceivedClaim(candidate)
	activated.Status = claims.StatusActive
	activated.LocalEvaluationID = evalID
	activated.LocalEvaluationMode = mode
	activated.ActivatedAt = &ts
	return activated, nil
}

// ResolveWithLocalPrecedence enforces narrowest-scope conflict suppression (Q24): if the receiving
// repository has an active local repository correctness lesson on the same stage, role, and topic,
// the local lesson ALWAYS wins and suppresses the broader federated claim. Quarantined, suspended,
// revoked, tombstoned, and personal-scope entries never participate in shared correctness resolution.
func ResolveWithLocalPrecedence(localLessons []LocalLesson, federatedClaims []ReceivedClaim) ResolutionResult {
	var activeLocal []LocalLesson
	for _, l := range localLessons {
		if l.Status != claims.StatusActive || l.TombstonedAt != nil {
			continue
		}
		if l.ScopeType == claims.ScopePersonal || l.Kind == claims.KindPersonalPreference {
			continue
		}
		if l.ScopeType != "" && l.ScopeType != claims.ScopeRepository {
			continue
		}
		activeLocal = append(activeLocal, cloneLocalLesson(l))
	}
	slices.SortFunc(activeLocal, func(a, b LocalLesson) int {
		return cmp.Compare(a.ID, b.ID)
	})

	localSlots := make(map[string]string, len(activeLocal))
	for _, l := range activeLocal {
		k := conflictSlotKey(l.Repository, l.Stage, l.Role, l.Topic, l.Kind, l.TaskClass)
		if _, exists := localSlots[k]; !exists {
			localSlots[k] = l.ID
		}
	}

	var candidates []ReceivedClaim
	for _, fc := range federatedClaims {
		if fc.Status != claims.StatusActive || fc.Revoked || fc.TombstonedAt != nil {
			continue
		}
		if fc.ScopeType != "" && fc.ScopeType != claims.ScopeFederated {
			continue
		}
		candidates = append(candidates, cloneReceivedClaim(fc))
	}
	slices.SortFunc(candidates, func(a, b ReceivedClaim) int {
		return cmp.Compare(a.ID, b.ID)
	})

	res := ResolutionResult{
		ActiveLocal: activeLocal,
	}
	for _, fc := range candidates {
		winner, suppressed := findLocalWinner(localSlots, fc)
		if suppressed {
			res.Suppressed = append(res.Suppressed, SuppressedClaim{
				FederatedClaimID:  fc.FederatedClaimID,
				LocalID:           fc.ID,
				SuppressedByLocal: winner,
				Reason:            SuppressionReasonLocalPrecedence,
			})
			continue
		}
		res.ActiveFederated = append(res.ActiveFederated, fc)
	}
	return res
}

func findLocalWinner(localSlots map[string]string, fc ReceivedClaim) (string, bool) {
	exactKey := conflictSlotKey(fc.Repository, fc.Stage, fc.Role, fc.Topic, fc.Kind, fc.TaskClass)
	if id, ok := localSlots[exactKey]; ok {
		return id, true
	}
	// If the caller supplied single-repo LocalLessons with empty Repository, allow matching them
	// without ever letting a lesson from a different named repository collide.
	if normalizeRepo(fc.Repository) != "" {
		unscopedKey := conflictSlotKey("", fc.Stage, fc.Role, fc.Topic, fc.Kind, fc.TaskClass)
		if id, ok := localSlots[unscopedKey]; ok {
			return id, true
		}
	}
	return "", false
}

func conflictSlotKey(repo, stage, role, topic, kind, taskClass string) string {
	r := normalizeRepo(repo)
	st := strings.ToLower(strings.TrimSpace(stage))
	ro := strings.ToLower(strings.TrimSpace(role))
	t := strings.ToLower(strings.TrimSpace(topic))
	if t != "" {
		return r + "|" + st + "|" + ro + "|topic:" + t
	}
	k := strings.ToLower(strings.TrimSpace(kind))
	tc := strings.ToLower(strings.TrimSpace(taskClass))
	return r + "|" + st + "|" + ro + "|kind:" + k + "|task:" + tc
}

// PropagateRevocation suspends and tombstones ONLY matching federated claim copies in state
// (status = "suspended", Revoked = true). The receiving repository's local lessons and local
// evidence are never modified, overridden, or deleted (PR 9 Task 11).
func PropagateRevocation(state RepositoryState, ev RevocationEvent) (RevocationResult, error) {
	targetID := strings.TrimSpace(ev.FederatedClaimID)
	if targetID == "" {
		return RevocationResult{}, ErrInvalidRevocation
	}
	ts := ev.RevokedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	reason := strings.TrimSpace(ev.Reason)

	outState := RepositoryState{
		Repository:      state.Repository,
		FederatedClaims: make([]ReceivedClaim, len(state.FederatedClaims)),
		LocalLessons:    make([]LocalLesson, len(state.LocalLessons)),
		LocalEvidence:   slices.Clone(state.LocalEvidence),
	}
	for i, l := range state.LocalLessons {
		outState.LocalLessons[i] = cloneLocalLesson(l)
	}

	var (
		suspendedCount int
		suspendedIDs   []string
	)
	for i, fc := range state.FederatedClaims {
		copied := cloneReceivedClaim(fc)
		isFederated := copied.ScopeType == "" || copied.ScopeType == claims.ScopeFederated
		if isFederated && (copied.FederatedClaimID == targetID || copied.ID == targetID) {
			alreadyRevoked := copied.Revoked && copied.Status == claims.StatusSuspended && copied.TombstonedAt != nil
			copied.Status = claims.StatusSuspended
			copied.Revoked = true
			if copied.TombstonedAt == nil {
				tomb := ts
				copied.TombstonedAt = &tomb
			}
			if reason != "" && copied.RevokeReason == "" {
				copied.RevokeReason = reason
			}
			if !alreadyRevoked {
				suspendedCount++
				suspendedIDs = append(suspendedIDs, copied.ID)
			}
		}
		outState.FederatedClaims[i] = copied
	}

	return RevocationResult{
		State:          outState,
		SuspendedCount: suspendedCount,
		SuspendedIDs:   suspendedIDs,
	}, nil
}

func receivedClaimID(federatedClaimID, normRepo string) string {
	sum := sha256.Sum256([]byte(normRepo + "|" + strings.TrimSpace(federatedClaimID)))
	return "rc-" + hex.EncodeToString(sum[:8])
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func cloneReceivedClaim(r ReceivedClaim) ReceivedClaim {
	r.ActivatedAt = cloneTimePtr(r.ActivatedAt)
	r.TombstonedAt = cloneTimePtr(r.TombstonedAt)
	return r
}

func cloneLocalLesson(l LocalLesson) LocalLesson {
	l.TombstonedAt = cloneTimePtr(l.TombstonedAt)
	return l
}
