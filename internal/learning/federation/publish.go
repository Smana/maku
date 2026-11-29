// SPDX-License-Identifier: Apache-2.0

// Package federation implements sanitized two-repository procedure federation and local
// receiver-side activation, conflict suppression, and revocation propagation (Q7, Q24, Q36, A18,
// PR 9 Task 11).
//
// Published federated claims contain only abstract, repository-independent procedures and
// non-sensitive provenance counts/digests. Receiving repositories import claims strictly as
// quarantined candidates and must complete their own local shadow or canary proof before use.
package federation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/learning/journey"
)

// Federation publication policy constants (Q36, A18).
const (
	// RoleOrgAdmin is the only actor role permitted to authorize federation publication.
	RoleOrgAdmin = "org_admin"
	// MinUnrelatedRepositories is the mandatory minimum count of unrelated source repositories.
	MinUnrelatedRepositories = 2
	// MaxProcedureBytes bounds published abstract procedural text.
	MaxProcedureBytes = 2048
	// MaxVerificationBytes bounds optional abstract verification guidance.
	MaxVerificationBytes = 1024
	// MaxTopicBytes bounds a claim's topic slug.
	MaxTopicBytes = 128
	// MaxClaimIDBytes bounds a federated claim identifier.
	MaxClaimIDBytes = 128
)

// Closed error sentinels for federation publication and leak scanning. Error messages never echo
// sensitive source identifiers, paths, symbols, or actor subjects.
var (
	// ErrInsufficientSources indicates fewer than the required minimum unrelated repositories.
	ErrInsufficientSources = errors.New("federation: at least two distinct repositories are required")
	// ErrRelatedRepositories indicates two or more source repositories share fork or lineage ancestry.
	ErrRelatedRepositories = errors.New("federation: source repositories must not be forks or share lineage")
	// ErrMissingHumanPrincipal indicates a source proof lacks a human principal subject.
	ErrMissingHumanPrincipal = errors.New("federation: each source requires a human principal")
	// ErrSameActorPrincipal indicates multiple source repositories rely on the same human principal.
	ErrSameActorPrincipal = errors.New("federation: source evidence must come from distinct human principals")
	// ErrUnverifiedSource indicates a source lacks its own completed promote evaluation.
	ErrUnverifiedSource = errors.New("federation: each source requires its own completed promote evaluation")
	// ErrPersonalMemoryForbidden indicates an attempt to federate personal memory or preferences.
	ErrPersonalMemoryForbidden = errors.New("federation: personal memory cannot be federated")
	// ErrSourceLeakDetected indicates the deterministic scanner found source-specific or prohibited content.
	ErrSourceLeakDetected = errors.New("federation: source leak or prohibited content detected")
	// ErrEmptyProcedure indicates the proposed abstract procedure is empty.
	ErrEmptyProcedure = errors.New("federation: abstract procedure text is required")
	// ErrProcedureTooLarge indicates the proposed abstract procedure exceeds MaxProcedureBytes.
	ErrProcedureTooLarge = errors.New("federation: abstract procedure exceeds byte cap")
	// ErrInvalidDataClass indicates an unknown or missing data class.
	ErrInvalidDataClass = errors.New("federation: data class must be public or internal")
	// ErrOrgAdminRequired indicates publication was attempted without org_admin authorization.
	ErrOrgAdminRequired = errors.New("federation: organization admin authorization is required")
	// ErrOrgAdminConfirmationMandatory indicates an attempt to disable Q36 org-admin confirmation.
	ErrOrgAdminConfirmationMandatory = errors.New("federation: org-admin confirmation cannot be disabled")
	// ErrConfirmationRequired indicates explicit per-claim text confirmation was omitted.
	ErrConfirmationRequired = errors.New("federation: explicit per-claim text confirmation is required")
	// ErrConfirmationMismatch indicates confirmed text does not exactly match the sanitized published text.
	ErrConfirmationMismatch = errors.New("federation: confirmed text does not match sanitized published text")
	// ErrInvalidRequest indicates missing or malformed request metadata.
	ErrInvalidRequest = errors.New("federation: invalid publish request")
)

var (
	validStages = []string{"scope", "implement", "verify", "review", "handoff"}
	validRoles  = []string{"implementer", "reviewer", "tester", "scoper"}

	fencedCodeRE     = regexp.MustCompile("(?:```|~~~)")
	issueOrPRRefRE   = regexp.MustCompile(`#\d+`)
	personalMarkerRE = regexp.MustCompile(`(?i)(?:\bpersonal_preference\b|\bpersonal_memory\b|\bpersonal\s+preference\b|\bscope(?:type|_type)?\s*[:=]\s*personal\b|\bowner_?subject\b|\boidc:[a-z0-9._:@/\-]+|\bchat:[a-z0-9._:@/\-]+)`)
	emailRE          = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	sourcePathRE     = regexp.MustCompile(`(?i)(?:^|[\s(` + "`" + `"'\[])(?:\.?/)?(?:[a-z0-9_.\-]+/)+(?:[a-z0-9_.\-]+\.(?:go|ts|tsx|js|jsx|mjs|cjs|py|rs|java|kt|rb|c|cc|cpp|h|hpp|cs|php|yaml|yml|json|toml|sql|sh|bash|tf|hcl|proto|md)|dockerfile|makefile)\b`)
)

// SourceProof records one source repository's independent validation for a candidate federated
// procedure. None of the repository-identifying fields in SourceProof are ever copied onto a
// published FederatedClaim.
type SourceProof struct {
	Repository     string   `json:"repository"`
	ForkOf         string   `json:"forkOf,omitempty"`
	LineageRoot    string   `json:"lineageRoot,omitempty"`
	DataClass      string   `json:"dataClass"`
	ScopeType      string   `json:"scopeType,omitempty"`
	Kind           string   `json:"kind,omitempty"`
	OwnerSubject   string   `json:"ownerSubject,omitempty"`
	ActorSubject   string   `json:"actorSubject"`
	EvaluationID   string   `json:"evaluationID"`
	Decision       string   `json:"decision"`
	Paths          []string `json:"paths,omitempty"`
	Symbols        []string `json:"symbols,omitempty"`
	EvidenceQuotes []string `json:"evidenceQuotes,omitempty"`
}

// PublishRequest supplies the candidate abstract procedure, independent multi-repository proofs,
// and explicit organization-admin confirmation required to publish a FederatedClaim (Q36, A18).
type PublishRequest struct {
	ID                          string        `json:"id,omitempty"`
	Stage                       string        `json:"stage"`
	Role                        string        `json:"role"`
	Kind                        string        `json:"kind"`
	Topic                       string        `json:"topic,omitempty"`
	TaskClass                   string        `json:"taskClass,omitempty"`
	AbstractProcedure           string        `json:"abstractProcedure"`
	Verification                string        `json:"verification,omitempty"`
	Sources                     []SourceProof `json:"sources"`
	ActorRole                   string        `json:"actorRole"`
	ActorSubject                string        `json:"actorSubject"`
	ConfirmedText               string        `json:"confirmedText"`
	ConfirmedVerification       string        `json:"confirmedVerification,omitempty"`
	RequireOrgAdminConfirmation *bool         `json:"requireOrgAdminConfirmation,omitempty"`
	MinUnrelatedRepositories    int           `json:"minUnrelatedRepositories,omitempty"`
	Now                         time.Time     `json:"now,omitempty"`
}

// Provenance holds strictly non-sensitive metadata for a published federated claim (Q36).
// Source repository names, file paths, symbols, raw actor subjects, and evidence quotes are
// intentionally excluded.
type Provenance struct {
	DistinctRepositories  int       `json:"distinctRepositories"`
	DistinctPrincipals    int       `json:"distinctPrincipals"`
	DataClass             string    `json:"dataClass"`
	ContentSHA            string    `json:"contentSHA"`
	ConfirmationActorHash string    `json:"confirmationActorHash"`
	PublishedAt           time.Time `json:"publishedAt"`
}

// FederatedClaim is an abstract, repository-independent procedural claim published after
// independent validation across at least two unrelated repositories (Q7, Q36, A18).
type FederatedClaim struct {
	ID            string     `json:"id"`
	DataClass     string     `json:"dataClass"`
	Stage         string     `json:"stage"`
	Role          string     `json:"role"`
	Kind          string     `json:"kind"`
	Topic         string     `json:"topic,omitempty"`
	TaskClass     string     `json:"taskClass,omitempty"`
	SanitizedText string     `json:"sanitizedText"`
	Verification  string     `json:"verification,omitempty"`
	ContentSHA    string     `json:"contentSHA"`
	Provenance    Provenance `json:"provenance"`
	Revoked       bool       `json:"revoked,omitempty"`
	RevokedAt     *time.Time `json:"revokedAt,omitempty"`
	RevokeReason  string     `json:"revokeReason,omitempty"`
}

// SanitizeProcedure normalizes and defuses hidden Unicode, control characters, images, and fence
// lookalikes in raw, refusing empty, oversized, or unsafe inputs. Callers may preview its output
// to an organization admin for exact-text confirmation before invoking Publish.
func SanitizeProcedure(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrEmptyProcedure
	}
	if len(trimmed) > MaxProcedureBytes {
		return "", fmt.Errorf("%w: max %d bytes", ErrProcedureTooLarge, MaxProcedureBytes)
	}
	clean, rep := sanitize.Text(trimmed)
	if rep.Withheld || rep.Invisible > 0 || rep.Control > 0 || rep.Images > 0 || rep.Fences > 0 {
		return "", fmt.Errorf("%w: unsafe_markup_or_control_chars", ErrSourceLeakDetected)
	}
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "", ErrEmptyProcedure
	}
	if len(clean) > MaxProcedureBytes {
		return "", fmt.Errorf("%w: max %d bytes", ErrProcedureTooLarge, MaxProcedureBytes)
	}
	return clean, nil
}

// ScanAbstractProcedure deterministically scans proposed abstract procedural text against every
// source repository's identifiers, paths, symbols, actor/owner subjects, evidence quotes, fenced
// code blocks, personal memory markers, and task-specific issue/PR references (A18).
// Returned errors carry closed category codes only and never echo sensitive values.
func ScanAbstractProcedure(text string, sources []SourceProof) error {
	clean, err := SanitizeProcedure(text)
	if err != nil {
		return err
	}
	return scanCleanText(clean, sources, "")
}

func scanCleanText(clean string, sources []SourceProof, extraActorSubject string) error {
	if fencedCodeRE.MatchString(clean) {
		return fmt.Errorf("%w: fenced_code_block", ErrSourceLeakDetected)
	}
	if issueOrPRRefRE.MatchString(clean) {
		return fmt.Errorf("%w: issue_or_pr_reference", ErrSourceLeakDetected)
	}
	if containsGitHubURL(clean) {
		return fmt.Errorf("%w: github_url", ErrSourceLeakDetected)
	}
	if personalMarkerRE.MatchString(clean) || emailRE.MatchString(clean) {
		return fmt.Errorf("%w: personal_memory_marker", ErrSourceLeakDetected)
	}
	if sourcePathRE.MatchString(clean) {
		return fmt.Errorf("%w: source_file_path", ErrSourceLeakDetected)
	}

	lower := strings.ToLower(clean)

	if err := scanSubjectLeak(lower, extraActorSubject, "actor_subject"); err != nil {
		return err
	}

	for _, src := range sources {
		if err := scanRepoLeak(lower, src.Repository); err != nil {
			return err
		}
		if err := scanRepoLeak(lower, src.ForkOf); err != nil {
			return err
		}
		if err := scanRepoLeak(lower, src.LineageRoot); err != nil {
			return err
		}
		for _, rawPath := range src.Paths {
			if err := scanPathLeak(lower, rawPath); err != nil {
				return err
			}
		}
		for _, rawSym := range src.Symbols {
			if err := scanSymbolLeak(lower, rawSym); err != nil {
				return err
			}
		}
		if err := scanSubjectLeak(lower, src.OwnerSubject, "owner_subject"); err != nil {
			return err
		}
		if err := scanSubjectLeak(lower, src.ActorSubject, "actor_subject"); err != nil {
			return err
		}
		for _, rawQuote := range src.EvidenceQuotes {
			q := strings.ToLower(strings.TrimSpace(rawQuote))
			if len(q) >= 6 && strings.Contains(lower, q) {
				return fmt.Errorf("%w: evidence_quote", ErrSourceLeakDetected)
			}
		}
	}
	return nil
}

func scanRepoLeak(lowerText, rawRepo string) error {
	repo := normalizeRepo(rawRepo)
	if repo == "" {
		return nil
	}
	if strings.Contains(lowerText, repo) {
		return fmt.Errorf("%w: source_repository_name", ErrSourceLeakDetected)
	}
	if _, short, ok := strings.Cut(repo, "/"); ok && short != "" {
		if containsToken(lowerText, short) {
			return fmt.Errorf("%w: source_repository_short_name", ErrSourceLeakDetected)
		}
	}
	return nil
}

func scanPathLeak(lowerText, rawPath string) error {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return nil
	}
	clean := path.Clean(strings.ReplaceAll(trimmed, `\`, "/"))
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || clean == ".." || clean == "*" || clean == "**" {
		return nil
	}
	lowerPath := strings.ToLower(clean)
	if strings.Contains(lowerText, lowerPath) {
		return fmt.Errorf("%w: source_file_path", ErrSourceLeakDetected)
	}
	if strings.HasSuffix(lowerPath, "/**") || strings.HasSuffix(lowerPath, "/*") {
		prefix := strings.TrimSuffix(strings.TrimSuffix(lowerPath, "/**"), "/*")
		if prefix != "" && strings.Contains(prefix, "/") && strings.Contains(lowerText, prefix) {
			return fmt.Errorf("%w: source_file_path", ErrSourceLeakDetected)
		}
	}
	if strings.Contains(lowerPath, "/") {
		base := path.Base(lowerPath)
		if base != "" && base != "." && base != ".." && !strings.Contains(base, "*") && strings.Contains(base, ".") {
			if containsToken(lowerText, base) {
				return fmt.Errorf("%w: source_file_path", ErrSourceLeakDetected)
			}
		}
	}
	return nil
}

func scanSymbolLeak(lowerText, rawSym string) error {
	sym := strings.ToLower(strings.TrimSpace(rawSym))
	if sym == "" {
		return nil
	}
	if strings.ContainsAny(sym, ".(/:") {
		if strings.Contains(lowerText, sym) {
			return fmt.Errorf("%w: source_symbol", ErrSourceLeakDetected)
		}
		return nil
	}
	if containsToken(lowerText, sym) {
		return fmt.Errorf("%w: source_symbol", ErrSourceLeakDetected)
	}
	return nil
}

func scanSubjectLeak(lowerText, rawSubj, category string) error {
	subj := strings.ToLower(strings.TrimSpace(rawSubj))
	if subj == "" {
		return nil
	}
	if strings.Contains(lowerText, subj) {
		return fmt.Errorf("%w: %s", ErrSourceLeakDetected, category)
	}
	if _, suffix, ok := strings.Cut(subj, ":"); ok {
		suffix = strings.TrimSpace(suffix)
		if len(suffix) >= 4 && containsToken(lowerText, suffix) {
			return fmt.Errorf("%w: %s", ErrSourceLeakDetected, category)
		}
	}
	return nil
}

// Publish validates eligibility, authorization, exact org-admin confirmation, data-class
// tightening, and deterministic leak scanning, returning a sanitized FederatedClaim carrying
// non-sensitive provenance metadata only (Q36, A18, PR 9 Task 11).
func Publish(req PublishRequest) (FederatedClaim, error) {
	// Q36 owner ruling: RequireOrgAdminConfirmation is unconditionally enforced and cannot be disabled.
	if req.RequireOrgAdminConfirmation != nil && !*req.RequireOrgAdminConfirmation {
		return FederatedClaim{}, ErrOrgAdminConfirmationMandatory
	}

	minRepos := req.MinUnrelatedRepositories
	if minRepos == 0 {
		minRepos = MinUnrelatedRepositories
	}
	if minRepos < MinUnrelatedRepositories {
		return FederatedClaim{}, fmt.Errorf("%w: minUnrelatedRepositories must be at least %d", ErrInvalidRequest, MinUnrelatedRepositories)
	}

	// Organization-admin authorization (Q29, Q36).
	if strings.TrimSpace(req.ActorRole) != RoleOrgAdmin || strings.TrimSpace(req.ActorSubject) == "" {
		return FederatedClaim{}, ErrOrgAdminRequired
	}

	// Closed vocabulary and personal-memory isolation checks.
	if err := validatePublishMetadata(req); err != nil {
		return FederatedClaim{}, err
	}

	// Multi-repository independence, lineage/fork separation, distinct human principals,
	// completed promote evaluations, and most-restrictive data class (A18).
	dataClass, distinctRepos, distinctPrincipals, err := validateSources(req.Sources, minRepos)
	if err != nil {
		return FederatedClaim{}, err
	}

	// Sanitize and deterministically scan the proposed abstract procedure.
	sanitizedText, err := SanitizeProcedure(req.AbstractProcedure)
	if err != nil {
		return FederatedClaim{}, err
	}
	if err := scanCleanText(sanitizedText, req.Sources, req.ActorSubject); err != nil {
		return FederatedClaim{}, err
	}

	// Scan optional verification text and require matching confirmation when present.
	var sanitizedVerification string
	if strings.TrimSpace(req.Verification) != "" {
		if len(strings.TrimSpace(req.Verification)) > MaxVerificationBytes {
			return FederatedClaim{}, fmt.Errorf("%w: verification exceeds %d bytes", ErrProcedureTooLarge, MaxVerificationBytes)
		}
		sanitizedVerification, err = SanitizeProcedure(req.Verification)
		if err != nil {
			return FederatedClaim{}, err
		}
		if len(sanitizedVerification) > MaxVerificationBytes {
			return FederatedClaim{}, fmt.Errorf("%w: verification exceeds %d bytes", ErrProcedureTooLarge, MaxVerificationBytes)
		}
		if err := scanCleanText(sanitizedVerification, req.Sources, req.ActorSubject); err != nil {
			return FederatedClaim{}, err
		}
	}

	// Scan topic and caller-supplied ID so no source identifier can smuggle through metadata.
	topic := strings.TrimSpace(req.Topic)
	if len(topic) > MaxTopicBytes {
		return FederatedClaim{}, fmt.Errorf("%w: topic exceeds %d bytes", ErrInvalidRequest, MaxTopicBytes)
	}
	if topic != "" {
		cleanTopic, rep := sanitize.Text(topic)
		if rep.Withheld || rep.Invisible > 0 || rep.Control > 0 || rep.Images > 0 || rep.Fences > 0 {
			return FederatedClaim{}, fmt.Errorf("%w: unsafe_topic", ErrSourceLeakDetected)
		}
		topic = strings.TrimSpace(cleanTopic)
		if err := scanCleanText(topic, req.Sources, req.ActorSubject); err != nil {
			return FederatedClaim{}, err
		}
	}

	claimID := strings.TrimSpace(req.ID)
	if len(claimID) > MaxClaimIDBytes {
		return FederatedClaim{}, fmt.Errorf("%w: id exceeds %d bytes", ErrInvalidRequest, MaxClaimIDBytes)
	}
	if claimID != "" {
		if err := scanCleanText(claimID, req.Sources, req.ActorSubject); err != nil {
			return FederatedClaim{}, err
		}
	}

	// Q36 explicit per-claim confirmation of the EXACT sanitized published text.
	if strings.TrimSpace(req.ConfirmedText) == "" {
		return FederatedClaim{}, ErrConfirmationRequired
	}
	if req.ConfirmedText != sanitizedText {
		return FederatedClaim{}, ErrConfirmationMismatch
	}
	if sanitizedVerification != "" && req.ConfirmedVerification != sanitizedVerification {
		return FederatedClaim{}, ErrConfirmationMismatch
	}

	now := req.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	claim := FederatedClaim{
		ID:            claimID,
		DataClass:     dataClass,
		Stage:         strings.TrimSpace(req.Stage),
		Role:          strings.TrimSpace(req.Role),
		Kind:          strings.TrimSpace(req.Kind),
		Topic:         topic,
		TaskClass:     strings.TrimSpace(req.TaskClass),
		SanitizedText: sanitizedText,
		Verification:  sanitizedVerification,
	}
	claim.ContentSHA = ClaimContentSHA(claim)
	if claim.ID == "" {
		claim.ID = "fed-" + strings.TrimPrefix(claim.ContentSHA, "sha256:")[:16]
	}
	claim.Provenance = Provenance{
		DistinctRepositories:  distinctRepos,
		DistinctPrincipals:    distinctPrincipals,
		DataClass:             dataClass,
		ContentSHA:            claim.ContentSHA,
		ConfirmationActorHash: hashConfirmationActor(req.ActorSubject),
		PublishedAt:           now,
	}
	return claim, nil
}

func validatePublishMetadata(req PublishRequest) error {
	kind := strings.TrimSpace(req.Kind)
	if kind == claims.KindPersonalPreference {
		return ErrPersonalMemoryForbidden
	}
	if !slices.Contains(claims.AllKinds(), kind) {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidRequest, req.Kind)
	}
	stage := strings.TrimSpace(req.Stage)
	if !slices.Contains(validStages, stage) {
		return fmt.Errorf("%w: invalid stage %q", ErrInvalidRequest, req.Stage)
	}
	role := strings.TrimSpace(req.Role)
	if !slices.Contains(validRoles, role) {
		return fmt.Errorf("%w: invalid role %q", ErrInvalidRequest, req.Role)
	}
	if kind == claims.KindReviewerPrecision && role != "reviewer" {
		return fmt.Errorf("%w: reviewer_precision requires role reviewer", ErrInvalidRequest)
	}
	if kind == claims.KindImplementerPrevention && role == "reviewer" {
		return fmt.Errorf("%w: implementer_prevention cannot target reviewer", ErrInvalidRequest)
	}
	return nil
}

func validateSources(sources []SourceProof, minRepos int) (dataClass string, distinctRepos, distinctPrincipals int, err error) {
	if len(sources) < minRepos {
		return "", 0, 0, ErrInsufficientSources
	}

	seenRepos := make(map[string]struct{}, len(sources))
	seenPrincipals := make(map[string]struct{}, len(sources))
	seenEvals := make(map[string]struct{}, len(sources))
	lineages := make([]map[string]struct{}, 0, len(sources))
	classes := make([]string, 0, len(sources))

	for _, src := range sources {
		if src.ScopeType == claims.ScopePersonal || src.Kind == claims.KindPersonalPreference || strings.TrimSpace(src.OwnerSubject) != "" {
			return "", 0, 0, ErrPersonalMemoryForbidden
		}

		repo := normalizeRepo(src.Repository)
		if !isValidRepoSlug(repo) {
			return "", 0, 0, fmt.Errorf("%w: source repository must be owner/name", ErrInvalidRequest)
		}

		dc := strings.TrimSpace(src.DataClass)
		if !isValidDataClass(dc) {
			return "", 0, 0, ErrInvalidDataClass
		}
		classes = append(classes, dc)

		actor := normalizePrincipal(src.ActorSubject)
		if actor == "" || strings.HasPrefix(actor, "system:") {
			return "", 0, 0, ErrMissingHumanPrincipal
		}

		evalID := strings.TrimSpace(src.EvaluationID)
		if evalID == "" || strings.TrimSpace(src.Decision) != eval.DecisionPromote {
			return "", 0, 0, ErrUnverifiedSource
		}
		if _, dupEval := seenEvals[evalID]; dupEval {
			return "", 0, 0, fmt.Errorf("%w: duplicate_evaluation_id", ErrUnverifiedSource)
		}
		seenEvals[evalID] = struct{}{}

		if _, dupRepo := seenRepos[repo]; dupRepo {
			continue
		}

		lin := lineageSet(repo, src.ForkOf, src.LineageRoot)
		for _, prev := range lineages {
			if setsIntersect(prev, lin) {
				return "", 0, 0, ErrRelatedRepositories
			}
		}

		if _, dupPrincipal := seenPrincipals[actor]; dupPrincipal {
			return "", 0, 0, ErrSameActorPrincipal
		}

		seenRepos[repo] = struct{}{}
		seenPrincipals[actor] = struct{}{}
		lineages = append(lineages, lin)
	}

	if len(seenRepos) < minRepos {
		return "", 0, 0, ErrInsufficientSources
	}

	return journey.TightenDataClass(classes...), len(seenRepos), len(seenPrincipals), nil
}

// EligibleForReceiver reports whether a receiving repository of receiverDataClass may receive
// claim under spec amendment A18. Internal claims are offered ONLY to internal repositories (never
// to public repositories); revoked or malformed claims are always refused.
func EligibleForReceiver(claim FederatedClaim, receiverDataClass string) bool {
	if claim.Revoked {
		return false
	}
	return dataClassPermits(claim.DataClass, receiverDataClass)
}

func dataClassPermits(claimDataClass, receiverDataClass string) bool {
	if !isValidDataClass(claimDataClass) || !isValidDataClass(receiverDataClass) {
		return false
	}
	return journey.RoutePermitsEvidence(receiverDataClass, claimDataClass)
}

// RevokeClaim returns a copy of claim marked revoked so it is no longer eligible for reception.
func RevokeClaim(claim FederatedClaim, reason string, now time.Time) FederatedClaim {
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	claim.Revoked = true
	claim.RevokedAt = &ts
	claim.RevokeReason = strings.TrimSpace(reason)
	return claim
}

// ClaimContentSHA computes the canonical SHA-256 hex digest over claim's published semantic fields.
func ClaimContentSHA(claim FederatedClaim) string {
	canonical := struct {
		DataClass     string `json:"dataClass"`
		Stage         string `json:"stage"`
		Role          string `json:"role"`
		Kind          string `json:"kind"`
		Topic         string `json:"topic,omitempty"`
		TaskClass     string `json:"taskClass,omitempty"`
		SanitizedText string `json:"sanitizedText"`
		Verification  string `json:"verification,omitempty"`
	}{
		DataClass:     strings.TrimSpace(claim.DataClass),
		Stage:         strings.TrimSpace(claim.Stage),
		Role:          strings.TrimSpace(claim.Role),
		Kind:          strings.TrimSpace(claim.Kind),
		Topic:         strings.TrimSpace(claim.Topic),
		TaskClass:     strings.TrimSpace(claim.TaskClass),
		SanitizedText: strings.TrimSpace(claim.SanitizedText),
		Verification:  strings.TrimSpace(claim.Verification),
	}
	b, err := json.Marshal(canonical)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func hashConfirmationActor(actorSubject string) string {
	sum := sha256.Sum256([]byte("federation-confirm:" + normalizePrincipal(actorSubject)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func normalizeRepo(repo string) string {
	return strings.ToLower(strings.TrimSpace(repo))
}

func normalizePrincipal(subject string) string {
	return strings.ToLower(strings.TrimSpace(subject))
}

func isValidRepoSlug(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && owner != "" && name != "" && !strings.Contains(name, "/") && len(repo) <= 140
}

func isValidDataClass(dc string) bool {
	return dc == journey.DataClassPublic || dc == journey.DataClassInternal
}

func lineageSet(repo, forkOf, lineageRoot string) map[string]struct{} {
	s := map[string]struct{}{repo: {}}
	if f := normalizeRepo(forkOf); f != "" {
		s[f] = struct{}{}
	}
	if r := normalizeRepo(lineageRoot); r != "" {
		s[r] = struct{}{}
	}
	return s
}

func setsIntersect(a, b map[string]struct{}) bool {
	for k := range a {
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

func containsToken(haystack, needle string) bool {
	if needle == "" || len(needle) > len(haystack) {
		return false
	}
	start := 0
	for {
		idx := strings.Index(haystack[start:], needle)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(needle)
		leftOK := pos == 0 || !isAlphaNum(haystack[pos-1])
		rightOK := end == len(haystack) || !isAlphaNum(haystack[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// containsGitHubURL reports whether text embeds a github.com URL or host/path reference. Parsing
// URL candidates with net/url and checking u.Hostname() avoids unanchored hostname regexes.
func containsGitHubURL(text string) bool {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '(', ')', '[', ']', '<', '>', '"', '\'', '`', ',', ';':
			return true
		default:
			return false
		}
	})
	for _, tok := range fields {
		tok = strings.TrimRight(tok, ".:!?")
		if tok == "" || !strings.Contains(tok, "/") {
			continue
		}
		candidate := tok
		if !strings.Contains(candidate, "://") {
			candidate = "https://" + candidate
		}
		u, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host == "github.com" || strings.HasSuffix(host, ".github.com") {
			return true
		}
	}
	return false
}
