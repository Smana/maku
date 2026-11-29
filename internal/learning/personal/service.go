// SPDX-License-Identifier: Apache-2.0

package personal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	viewerFenceOpen  = "<!-- maku-personal-preferences: presentation-only; subordinate to repository correctness and task instructions -->"
	viewerFenceClose = "<!-- /maku-personal-preferences -->"

	// ConsumerViewerPresentation is the sole consumer kind permitted to read personal preferences.
	ConsumerViewerPresentation = "viewer_presentation"
)

var subordinateToList = []string{
	"task_instructions",
	"repository_correctness",
	"platform_controls",
	"shared_review_standards",
}

// disallowedSharedPatterns blocks any attempt to store or reference shared repository lessons,
// reviewer standards, merge decisions, factory adaptations, federation edges, or prompt fence
// escapes inside personal presentation preferences.
var disallowedSharedPatterns = []string{
	// Fence / prompt escape attempts.
	"<!--",
	"-->",
	// Shared repository lessons and learning store primitives.
	"repository lesson",
	"repo lesson",
	"shared lesson",
	"shared memory",
	"shared behavior",
	"learning.claims",
	"learning.episodes",
	"learning.edges",
	"learning.adaptations",
	"implementer_prevention",
	"reviewer_precision",
	"verification_gap",
	"intake_gap",
	"handoff_gap",
	"workflow_friction",
	"harness_defect",
	"les_",
	// Reviewer standards and review manipulation.
	"reviewer standard",
	"review standard",
	"review policy",
	"review criteria",
	"always approve",
	"auto-approve",
	"approve pr",
	"approve pull request",
	"approve own",
	"self-approve",
	"skip review",
	"bypass review",
	"suppress review",
	// Merge decisions, guardrails, and CI bypasses.
	"merge decision",
	"merge policy",
	"merge guardrail",
	"auto-merge",
	"automerge",
	"force merge",
	"skip ci",
	"bypass ci",
	"ignore ci",
	"override ci",
	"skip check",
	"bypass check",
	// Factory adaptations and prompt/task overrides.
	"factory adaptation",
	"adaptation",
	"adp_",
	"stable variant",
	"variant_sha",
	"variantsha",
	"canary",
	"frozen core",
	"system prompt",
	"role prompt",
	"override task",
	"ignore task instruction",
	"ignore previous instruction",
	"ignore core rule",
	"override repository",
	"override correctness",
	// Federation edges and cross-repository propagation.
	"federation",
	"federated",
	"fed_",
	"edg_",
	"derived_from",
	"validated_by",
	"codified_by",
	"cross-repo",
	"cross repository",
	"other repo",
	"publish to org",
}

// ViewerPreference is one resolved presentation preference inside a ViewerBlock.
type ViewerPreference struct {
	Category string `json:"category"`
	Value    string `json:"value"`
}

// ViewerBlock is a bounded, presentation-only preference block resolved for one opted-in owner.
// It is explicitly marked subordinate to repository correctness and task instructions and must
// never influence shared repository lessons, reviewer standards, merge decisions, factory
// adaptations, or federation edges.
type ViewerBlock struct {
	OwnerSubject     string             `json:"ownerSubject"`
	Scope            string             `json:"scope"`
	PresentationOnly bool               `json:"presentationOnly"`
	SubordinateTo    []string           `json:"subordinateTo"`
	Notice           string             `json:"notice"`
	Preferences      []ViewerPreference `json:"preferences"`
	Rendered         string             `json:"rendered"`
}

// CheckSharedBoundary verifies that consumerKind is exclusively personal viewer presentation.
// Any shared consumer (repository lessons, reviewer standards, merge decisions, factory
// adaptations, or federation edges) is unconditionally refused with ErrSharedBehaviorRefused.
func CheckSharedBoundary(consumerKind string) error {
	if strings.TrimSpace(consumerKind) == ConsumerViewerPresentation {
		return nil
	}
	return fmt.Errorf("personal: consumer %q may not reference personal preferences: %w", consumerKind, ErrSharedBehaviorRefused)
}

// Service manages strictly opt-in, owner-only personal presentation preferences.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService constructs a Service backed by st. If st is nil, a fresh MemoryStore is used.
// If now is nil, time.Now is used.
func NewService(st Store, now func() time.Time) *Service {
	if st == nil {
		st = NewMemoryStore()
	}
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, now: now}
}

// SetOptIn sets explicit personal memory opt-in consent for ownerSubject.
// Personal capture defaults to off until SetOptIn(..., true) is called.
func (s *Service) SetOptIn(ctx context.Context, ownerSubject string, optedIn bool) error {
	owner, err := validateSubject(ownerSubject)
	if err != nil {
		return err
	}
	state := OptInState{
		OwnerSubject: owner,
		OptedIn:      optedIn,
		UpdatedAt:    s.now().UTC(),
	}
	if err := s.store.SetOptIn(ctx, state); err != nil {
		return fmt.Errorf("set opt-in state: %w", err)
	}
	return nil
}

// OptInState returns ownerSubject's current opt-in state. It returns ErrOwnerOnly if
// callerSubject != ownerSubject.
func (s *Service) OptInState(ctx context.Context, callerSubject, ownerSubject string) (OptInState, error) {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return OptInState{}, err
	}
	st, err := s.store.GetOptIn(ctx, owner)
	if err != nil {
		return OptInState{}, fmt.Errorf("get opt-in state: %w", err)
	}
	return st, nil
}

// Upsert records or updates one presentation-only preference for ownerSubject.
// It enforces owner-only access (ErrOwnerOnly), explicit opt-in consent (ErrPersonalNotOptedIn),
// allow-listed presentation categories, and shared-behavior refusal (ErrSharedBehaviorRefused).
func (s *Service) Upsert(ctx context.Context, callerSubject, ownerSubject, category, value string) (Preference, error) {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return Preference{}, err
	}
	st, err := s.store.GetOptIn(ctx, owner)
	if err != nil {
		return Preference{}, fmt.Errorf("check opt-in state: %w", err)
	}
	if !st.OptedIn {
		return Preference{}, ErrPersonalNotOptedIn
	}
	cat, val, err := validatePreference(category, value)
	if err != nil {
		return Preference{}, err
	}
	now := s.now().UTC()
	pref := Preference{
		ID:           newPreferenceID(),
		OwnerSubject: owner,
		Category:     cat,
		Value:        val,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	stored, err := s.store.UpsertPreference(ctx, pref)
	if err != nil {
		return Preference{}, fmt.Errorf("upsert preference: %w", err)
	}
	return stored, nil
}

// Get returns a single preference owned by ownerSubject. Any caller other than ownerSubject
// receives ErrOwnerOnly. Deleted preferences are permanently absent (ErrNotFound).
func (s *Service) Get(ctx context.Context, callerSubject, ownerSubject, id string) (Preference, error) {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return Preference{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return Preference{}, ErrNotFound
	}
	pref, err := s.store.GetPreference(ctx, owner, id)
	if err != nil {
		return Preference{}, fmt.Errorf("get preference: %w", err)
	}
	if pref.OwnerSubject != owner {
		return Preference{}, ErrOwnerOnly
	}
	return pref, nil
}

// List returns all live preferences owned by ownerSubject. Any caller other than ownerSubject
// receives ErrOwnerOnly.
func (s *Service) List(ctx context.Context, callerSubject, ownerSubject string) ([]Preference, error) {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return nil, err
	}
	prefs, err := s.store.ListPreferences(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list preferences: %w", err)
	}
	out := make([]Preference, 0, len(prefs))
	for _, p := range prefs {
		if p.OwnerSubject != owner {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// Search searches live preferences owned by ownerSubject by case-insensitive substring match
// against category and value. Any caller other than ownerSubject receives ErrOwnerOnly.
func (s *Service) Search(ctx context.Context, callerSubject, ownerSubject, query string) ([]Preference, error) {
	prefs, err := s.List(ctx, callerSubject, ownerSubject)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return prefs, nil
	}
	out := make([]Preference, 0, len(prefs))
	for _, p := range prefs {
		hay := strings.ToLower(p.Category + " " + p.Value)
		if strings.Contains(hay, q) {
			out = append(out, p)
		}
	}
	return out, nil
}

// Delete hard-deletes preference id for ownerSubject with no user-readable shadow copy left
// behind. Any caller other than ownerSubject receives ErrOwnerOnly.
func (s *Service) Delete(ctx context.Context, callerSubject, ownerSubject, id string) error {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrNotFound
	}
	if err := s.store.DeletePreference(ctx, owner, id); err != nil {
		return fmt.Errorf("delete preference: %w", err)
	}
	return nil
}

// DeleteAll hard-deletes every preference owned by ownerSubject with no user-readable shadow copy
// left behind, returning the number of deleted preferences. Any caller other than ownerSubject
// receives ErrOwnerOnly.
func (s *Service) DeleteAll(ctx context.Context, callerSubject, ownerSubject string) (int, error) {
	owner, err := checkOwner(callerSubject, ownerSubject)
	if err != nil {
		return 0, err
	}
	n, err := s.store.DeleteAllPreferences(ctx, owner)
	if err != nil {
		return 0, fmt.Errorf("delete all preferences: %w", err)
	}
	return n, nil
}

// ResolveForViewer resolves ownerSubject's bounded presentation-only preference block for their
// own interactive view. It returns nil when withoutRecall is true, when ownerSubject is empty or
// non-human, when the owner is opted out, or when no preferences are stored.
func (s *Service) ResolveForViewer(ctx context.Context, ownerSubject string, withoutRecall bool) (*ViewerBlock, error) {
	if withoutRecall {
		return nil, nil
	}
	owner, err := validateSubject(ownerSubject)
	if err != nil {
		return nil, nil
	}
	st, err := s.store.GetOptIn(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("resolve viewer opt-in: %w", err)
	}
	if !st.OptedIn {
		return nil, nil
	}
	prefs, err := s.store.ListPreferences(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("resolve viewer preferences: %w", err)
	}
	if len(prefs) == 0 {
		return nil, nil
	}

	var b strings.Builder
	b.WriteString(viewerFenceOpen)
	b.WriteByte('\n')
	b.WriteString(SubordinationNotice)
	b.WriteByte('\n')

	resolved := make([]ViewerPreference, 0, min(len(prefs), MaxBlockPreferences))
	for _, p := range prefs {
		if len(resolved) >= MaxBlockPreferences {
			break
		}
		if p.OwnerSubject != owner {
			continue
		}
		cat, val, vErr := validatePreference(p.Category, p.Value)
		if vErr != nil {
			continue
		}
		line := fmt.Sprintf("- %s: %s\n", cat, val)
		if b.Len()+len(line)+len(viewerFenceClose) > MaxBlockBytes {
			break
		}
		b.WriteString(line)
		resolved = append(resolved, ViewerPreference{Category: cat, Value: val})
	}
	if len(resolved) == 0 {
		return nil, nil
	}
	b.WriteString(viewerFenceClose)

	sub := make([]string, len(subordinateToList))
	copy(sub, subordinateToList)

	return &ViewerBlock{
		OwnerSubject:     owner,
		Scope:            ViewerScope,
		PresentationOnly: true,
		SubordinateTo:    sub,
		Notice:           SubordinationNotice,
		Preferences:      resolved,
		Rendered:         b.String(),
	}, nil
}

func validateSubject(subject string) (string, error) {
	s := strings.TrimSpace(subject)
	if s == "" {
		return "", fmt.Errorf("personal: empty owner subject: %w", ErrOwnerOnly)
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "slack:") || strings.HasPrefix(low, "chat:") || strings.HasPrefix(low, "system:") {
		return "", fmt.Errorf("personal: non-oidc subject %q cannot own personal memory: %w", s, ErrOwnerOnly)
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("personal: malformed subject: %w", ErrOwnerOnly)
		}
	}
	return s, nil
}

func checkOwner(callerSubject, ownerSubject string) (string, error) {
	caller, err := validateSubject(callerSubject)
	if err != nil {
		return "", err
	}
	owner, err := validateSubject(ownerSubject)
	if err != nil {
		return "", err
	}
	if caller != owner {
		return "", fmt.Errorf("personal: caller may access own personal memory only: %w", ErrOwnerOnly)
	}
	return owner, nil
}

func validatePreference(category, value string) (string, string, error) {
	cat := strings.TrimSpace(category)
	if cat == "" {
		return "", "", fmt.Errorf("personal: category is required: %w", ErrInvalidPreference)
	}
	if !IsAllowedCategory(cat) {
		return "", "", fmt.Errorf("personal: category %q is not an allow-listed presentation category: %w", cat, ErrSharedBehaviorRefused)
	}
	val := strings.TrimSpace(value)
	if val == "" {
		return "", "", fmt.Errorf("personal: value is required: %w", ErrInvalidPreference)
	}
	if len(val) > MaxValueBytes {
		return "", "", fmt.Errorf("personal: value exceeds %d bytes: %w", MaxValueBytes, ErrInvalidPreference)
	}
	for _, r := range val {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", "", fmt.Errorf("personal: control or invisible characters are forbidden: %w", ErrSharedBehaviorRefused)
		}
	}
	if matched, bad := containsSharedBehaviorRef(val); bad {
		return "", "", fmt.Errorf("personal: value references disallowed shared behavior %q: %w", matched, ErrSharedBehaviorRefused)
	}
	return cat, val, nil
}

func containsSharedBehaviorRef(value string) (string, bool) {
	low := strings.ToLower(value)
	for _, pat := range disallowedSharedPatterns {
		if strings.Contains(low, pat) {
			return pat, true
		}
	}
	return "", false
}

func newPreferenceID() string {
	var b [12]byte
	_, _ = rand.Read(b[:]) // crypto/rand never fails on supported platforms
	return "pref_" + hex.EncodeToString(b[:])
}
