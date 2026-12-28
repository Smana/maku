// SPDX-License-Identifier: Apache-2.0

package upkeep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// StateConfigMap is the ConfigMap holding operational routine state in the factory namespace.
	StateConfigMap = "agent-factory-routine-state"
	// MaxSkipRecords caps stored skip diagnostics per (repository, routine) (P1-R5).
	MaxSkipRecords = 50
	// SkipTTL is the retention window for skip diagnostics (P1-R5).
	SkipTTL = 14 * 24 * time.Hour

	stateWriteAttempts = 8
)

// SkipRecord is one skipped tick diagnostic entry stored for Run History (P1-R5).
type SkipRecord struct {
	SlotKey string    `json:"slotKey,omitempty"`
	At      time.Time `json:"at"`
	Reason  string    `json:"reason"`
}

// BreakerEntry is one non-NoOp routine outcome persisted for rolling yield breaker evaluation.
type BreakerEntry struct {
	ID      string    `json:"id"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
}

// EventTriggerRecord records the last event-driven trigger fire for a routine binding (D13-D15).
type EventTriggerRecord struct {
	Trigger string    `json:"trigger"`
	Ref     string    `json:"ref,omitempty"`
	At      time.Time `json:"at"`
}

// DefaultBranchRedState tracks consecutive failing default-branch heads for a defaultBranchRed trigger (D14).
type DefaultBranchRedState struct {
	FirstRedSHA string   `json:"firstRedSHA,omitempty"`
	RedHeads    []string `json:"redHeads,omitempty"`
	FiredSHA    string   `json:"firedSHA,omitempty"`
}

// RoutineState holds persisted operational state and rolling yield circuit breaker state for one
// (repository, routine) pair, preserving any unknown future JSON fields.
type RoutineState struct {
	Paused       bool         `json:"paused,omitempty"`
	PausedReason string       `json:"pausedReason,omitempty"`
	PausedBy     string       `json:"pausedBy,omitempty"`
	PausedAt     *time.Time   `json:"pausedAt,omitempty"`
	Skips        []SkipRecord `json:"skips,omitempty"`

	// Phase 2 yield circuit breaker fields.
	BreakerState     string         `json:"breakerState,omitempty"`
	BreakerReason    string         `json:"breakerReason,omitempty"`
	TrippedPromptSHA string         `json:"trippedPromptSHA,omitempty"`
	TrippedAt        *time.Time     `json:"trippedAt,omitempty"`
	BreakerResetAt   *time.Time     `json:"breakerResetAt,omitempty"`
	BreakerHistory   []BreakerEntry `json:"breakerHistory,omitempty"`

	// Event trigger state (D13-D15).
	LastEventTrigger *EventTriggerRecord    `json:"lastEventTrigger,omitempty"`
	DefaultBranchRed *DefaultBranchRedState `json:"defaultBranchRed,omitempty"`

	// A person's "not now" to a suggested routine (Suggestion).
	SuggestionDismissedAt *time.Time `json:"suggestionDismissedAt,omitempty"`
	SuggestionDismissedBy string     `json:"suggestionDismissedBy,omitempty"`

	extra map[string]json.RawMessage
}

type routineStateAlias struct {
	Paused                bool                   `json:"paused,omitempty"`
	PausedReason          string                 `json:"pausedReason,omitempty"`
	PausedBy              string                 `json:"pausedBy,omitempty"`
	PausedAt              *time.Time             `json:"pausedAt,omitempty"`
	Skips                 []SkipRecord           `json:"skips,omitempty"`
	BreakerState          string                 `json:"breakerState,omitempty"`
	BreakerReason         string                 `json:"breakerReason,omitempty"`
	TrippedPromptSHA      string                 `json:"trippedPromptSHA,omitempty"`
	TrippedAt             *time.Time             `json:"trippedAt,omitempty"`
	BreakerResetAt        *time.Time             `json:"breakerResetAt,omitempty"`
	BreakerHistory        []BreakerEntry         `json:"breakerHistory,omitempty"`
	LastEventTrigger      *EventTriggerRecord    `json:"lastEventTrigger,omitempty"`
	DefaultBranchRed      *DefaultBranchRedState `json:"defaultBranchRed,omitempty"`
	SuggestionDismissedAt *time.Time             `json:"suggestionDismissedAt,omitempty"`
	SuggestionDismissedBy string                 `json:"suggestionDismissedBy,omitempty"`
}

var knownRoutineStateKeys = map[string]bool{
	"paused":                true,
	"pausedReason":          true,
	"pausedBy":              true,
	"pausedAt":              true,
	"skips":                 true,
	"breakerState":          true,
	"breakerReason":         true,
	"trippedPromptSHA":      true,
	"trippedAt":             true,
	"breakerResetAt":        true,
	"breakerHistory":        true,
	"lastEventTrigger":      true,
	"defaultBranchRed":      true,
	"suggestionDismissedAt": true,
	"suggestionDismissedBy": true,
}

// UnmarshalJSON decodes RoutineState while retaining unknown future JSON fields.
func (s *RoutineState) UnmarshalJSON(data []byte) error {
	var alias routineStateAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for k := range knownRoutineStateKeys {
		delete(raw, k)
	}
	*s = RoutineState{
		Paused:                alias.Paused,
		PausedReason:          alias.PausedReason,
		PausedBy:              alias.PausedBy,
		PausedAt:              alias.PausedAt,
		Skips:                 alias.Skips,
		BreakerState:          alias.BreakerState,
		BreakerReason:         alias.BreakerReason,
		TrippedPromptSHA:      alias.TrippedPromptSHA,
		TrippedAt:             alias.TrippedAt,
		BreakerResetAt:        alias.BreakerResetAt,
		BreakerHistory:        alias.BreakerHistory,
		LastEventTrigger:      alias.LastEventTrigger,
		DefaultBranchRed:      alias.DefaultBranchRed,
		SuggestionDismissedAt: alias.SuggestionDismissedAt,
		SuggestionDismissedBy: alias.SuggestionDismissedBy,
	}
	if len(raw) > 0 {
		s.extra = raw
	}
	return nil
}

// MarshalJSON encodes RoutineState while preserving any unknown future JSON fields.
func (s RoutineState) MarshalJSON() ([]byte, error) {
	alias := routineStateAlias{
		Paused:                s.Paused,
		PausedReason:          s.PausedReason,
		PausedBy:              s.PausedBy,
		PausedAt:              s.PausedAt,
		Skips:                 s.Skips,
		BreakerState:          s.BreakerState,
		BreakerReason:         s.BreakerReason,
		TrippedPromptSHA:      s.TrippedPromptSHA,
		TrippedAt:             s.TrippedAt,
		BreakerResetAt:        s.BreakerResetAt,
		BreakerHistory:        s.BreakerHistory,
		LastEventTrigger:      s.LastEventTrigger,
		DefaultBranchRed:      s.DefaultBranchRed,
		SuggestionDismissedAt: s.SuggestionDismissedAt,
		SuggestionDismissedBy: s.SuggestionDismissedBy,
	}
	if len(s.extra) == 0 {
		return json.Marshal(alias)
	}
	b, err := json.Marshal(alias)
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	for k, v := range s.extra {
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return json.Marshal(out)
}

func (s RoutineState) clone() RoutineState {
	out := s
	out.Skips = slices.Clone(s.Skips)
	out.BreakerHistory = slices.Clone(s.BreakerHistory)
	if s.PausedAt != nil {
		t := *s.PausedAt
		out.PausedAt = &t
	}
	if s.TrippedAt != nil {
		t := *s.TrippedAt
		out.TrippedAt = &t
	}
	if s.BreakerResetAt != nil {
		t := *s.BreakerResetAt
		out.BreakerResetAt = &t
	}
	if s.SuggestionDismissedAt != nil {
		t := *s.SuggestionDismissedAt
		out.SuggestionDismissedAt = &t
	}
	if s.LastEventTrigger != nil {
		cp := *s.LastEventTrigger
		out.LastEventTrigger = &cp
	}
	if s.DefaultBranchRed != nil {
		cp := *s.DefaultBranchRed
		cp.RedHeads = slices.Clone(s.DefaultBranchRed.RedHeads)
		out.DefaultBranchRed = &cp
	}
	if len(s.extra) > 0 {
		out.extra = maps.Clone(s.extra)
	}
	return out
}

type repoStateDoc struct {
	Repository string                  `json:"repository"`
	Routines   map[string]RoutineState `json:"routines,omitempty"`
}

// StateStore manages operational routine state in ConfigMap agent-factory-routine-state using
// optimistic concurrency on resourceVersion. Client must read and write ConfigMaps live (uncached),
// because the factory manager's cache only watches agent-factory-stop.
type StateStore struct {
	Client    client.Client
	Reader    client.Reader
	Namespace string
	Now       func() time.Time
	Log       *slog.Logger
}

func (s *StateStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *StateStore) reader() client.Reader {
	if s.Reader != nil {
		return s.Reader
	}
	return s.Client
}

func (s *StateStore) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.New(slog.DiscardHandler)
}

func repoStateKey(repo string) string {
	return strings.ReplaceAll(strings.ToLower(repo), "/", "__") + ".json"
}

// Get reads the persisted RoutineState for (repo, routine). A missing ConfigMap or entry
// returns a zero RoutineState with nil error.
func (s *StateStore) Get(ctx context.Context, repo, routine string) (RoutineState, error) {
	if repo == "" || routine == "" {
		return RoutineState{}, errors.New("upkeep state: repository and routine are required")
	}
	if s.reader() == nil || s.Namespace == "" {
		return RoutineState{}, errors.New("upkeep state: reader and namespace are required")
	}
	var cm corev1.ConfigMap
	err := s.reader().Get(ctx, types.NamespacedName{Namespace: s.Namespace, Name: StateConfigMap}, &cm)
	if apierrors.IsNotFound(err) {
		return RoutineState{}, nil
	}
	if err != nil {
		return RoutineState{}, fmt.Errorf("upkeep state get: %w", err)
	}
	raw, ok := cm.Data[repoStateKey(repo)]
	if !ok || raw == "" {
		return RoutineState{}, nil
	}
	var doc repoStateDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return RoutineState{}, fmt.Errorf("upkeep state decode %s: %w", repo, err)
	}
	st, ok := doc.Routines[routine]
	if !ok {
		return RoutineState{}, nil
	}
	return st.clone(), nil
}

// List reads all persisted RoutineState entries from ConfigMap agent-factory-routine-state in
// one Get, keyed by lowercased repository name then routine name.
func (s *StateStore) List(ctx context.Context) (map[string]map[string]RoutineState, error) {
	if s.reader() == nil || s.Namespace == "" {
		return nil, errors.New("upkeep state: reader and namespace are required")
	}
	var cm corev1.ConfigMap
	err := s.reader().Get(ctx, types.NamespacedName{Namespace: s.Namespace, Name: StateConfigMap}, &cm)
	if apierrors.IsNotFound(err) {
		return map[string]map[string]RoutineState{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("upkeep state list: %w", err)
	}
	out := map[string]map[string]RoutineState{}
	for key, raw := range cm.Data {
		if !strings.HasSuffix(key, ".json") || raw == "" {
			continue
		}
		var doc repoStateDoc
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, fmt.Errorf("upkeep state decode %s: %w", key, err)
		}
		repoKey := strings.ToLower(doc.Repository)
		if repoKey == "" {
			repoKey = strings.ReplaceAll(strings.TrimSuffix(key, ".json"), "__", "/")
		}
		if len(doc.Routines) == 0 {
			continue
		}
		routines := make(map[string]RoutineState, len(doc.Routines))
		for name, st := range doc.Routines {
			routines[name] = st.clone()
		}
		out[repoKey] = routines
	}
	return out, nil
}

// SetPaused updates the manual pause flags for (repo, routine), performing zero API writes when
// the state already matches. Resuming (paused=false) also resets a tripped yield breaker to "ok".
func (s *StateStore) SetPaused(ctx context.Context, repo, routine string, paused bool, reason, by string) error {
	return s.mutate(ctx, repo, routine, func(st *RoutineState, now time.Time) bool {
		if paused {
			if st.Paused && st.PausedReason == reason && st.PausedBy == by {
				return false
			}
			st.Paused = true
			st.PausedReason = reason
			st.PausedBy = by
			t := now
			st.PausedAt = &t
			return true
		}
		if !st.Paused && st.PausedReason == "" && st.PausedBy == "" && st.PausedAt == nil &&
			(st.BreakerState == "" || st.BreakerState == "ok") &&
			st.BreakerReason == "" && st.TrippedPromptSHA == "" && st.TrippedAt == nil {
			return false
		}
		st.Paused = false
		st.PausedReason = ""
		st.PausedBy = ""
		st.PausedAt = nil
		st.BreakerState = "ok"
		st.BreakerReason = ""
		st.TrippedPromptSHA = ""
		st.TrippedAt = nil
		st.BreakerHistory = nil
		t := now
		st.BreakerResetAt = &t
		return true
	})
}

// DismissSuggestion records that by does not want routine suggested on repo for now.
func (s *StateStore) DismissSuggestion(ctx context.Context, repo, routine, by string) error {
	return s.mutate(ctx, repo, routine, func(st *RoutineState, now time.Time) bool {
		st.SuggestionDismissedAt, st.SuggestionDismissedBy = &now, by
		return true
	})
}

// RecordSkip persists a bounded skip diagnostic entry deduplicated by slotKey, performing zero
// API writes when the same (slotKey, reason) is already recorded.
func (s *StateStore) RecordSkip(ctx context.Context, repo, routine, slotKey, reason string, at time.Time) error {
	if reason == "" {
		return errors.New("upkeep state: skip reason is required")
	}
	at = at.UTC()
	return s.mutate(ctx, repo, routine, func(st *RoutineState, _ time.Time) bool {
		cutoff := at.Add(-SkipTTL)
		kept := make([]SkipRecord, 0, len(st.Skips)+1)
		updated := false
		for _, e := range st.Skips {
			if e.At.Before(cutoff) {
				continue
			}
			if slotKey != "" && e.SlotKey == slotKey {
				if e.Reason == reason {
					return false
				}
				e.Reason = reason
				e.At = at
				updated = true
			}
			kept = append(kept, e)
		}
		if !updated {
			kept = append(kept, SkipRecord{SlotKey: slotKey, At: at, Reason: reason})
		}
		slices.SortStableFunc(kept, func(a, b SkipRecord) int {
			return a.At.Compare(b.At)
		})
		if len(kept) > MaxSkipRecords {
			kept = slices.Clone(kept[len(kept)-MaxSkipRecords:])
		}
		st.Skips = kept
		return true
	})
}

// RecordEventTrigger records the latest event-driven trigger firing for (repo, routine).
func (s *StateStore) RecordEventTrigger(ctx context.Context, repo, routine, trigger, ref string, at time.Time) error {
	if trigger == "" {
		return errors.New("upkeep state: event trigger is required")
	}
	at = at.UTC()
	return s.mutate(ctx, repo, routine, func(st *RoutineState, _ time.Time) bool {
		if st.LastEventTrigger != nil &&
			st.LastEventTrigger.Trigger == trigger &&
			st.LastEventTrigger.Ref == ref &&
			st.LastEventTrigger.At.Equal(at) {
			return false
		}
		st.LastEventTrigger = &EventTriggerRecord{Trigger: trigger, Ref: ref, At: at}
		return true
	})
}

// UpdateDefaultBranchRed persists the defaultBranchRed streak state for (repo, routine).
// A nil or empty next clears the persisted state.
func (s *StateStore) UpdateDefaultBranchRed(ctx context.Context, repo, routine string, next *DefaultBranchRedState) error {
	var normalized *DefaultBranchRedState
	if next != nil && (next.FirstRedSHA != "" || len(next.RedHeads) > 0 || next.FiredSHA != "") {
		normalized = &DefaultBranchRedState{
			FirstRedSHA: next.FirstRedSHA,
			RedHeads:    slices.Clone(next.RedHeads),
			FiredSHA:    next.FiredSHA,
		}
	}
	return s.mutate(ctx, repo, routine, func(st *RoutineState, _ time.Time) bool {
		if defaultBranchRedEqual(st.DefaultBranchRed, normalized) {
			return false
		}
		st.DefaultBranchRed = normalized
		return true
	})
}

func defaultBranchRedEqual(a, b *DefaultBranchRedState) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.FirstRedSHA == b.FirstRedSHA &&
		a.FiredSHA == b.FiredSHA &&
		slices.Equal(a.RedHeads, b.RedHeads)
}

// Mutate reads and updates (repo, routine)'s persisted RoutineState atomically using optimistic
// concurrency retries on resourceVersion. No API write occurs when fn returns false.
func (s *StateStore) Mutate(ctx context.Context, repo, routine string, fn func(st *RoutineState, now time.Time) bool) error {
	return s.mutate(ctx, repo, routine, fn)
}

func (s *StateStore) mutate(ctx context.Context, repo, routine string, fn func(st *RoutineState, now time.Time) bool) error {
	if repo == "" || routine == "" {
		return errors.New("upkeep state: repository and routine are required")
	}
	if s.Client == nil || s.Namespace == "" {
		return errors.New("upkeep state: client and namespace are required")
	}
	cmKey := types.NamespacedName{Namespace: s.Namespace, Name: StateConfigMap}
	repoKey := repoStateKey(repo)
	for range stateWriteAttempts {
		var cm corev1.ConfigMap
		err := s.reader().Get(ctx, cmKey, &cm)
		existed := true
		if apierrors.IsNotFound(err) {
			cm = corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: StateConfigMap}}
			existed = false
		} else if err != nil {
			return fmt.Errorf("upkeep state %s/%s: %w", repo, routine, err)
		}
		doc := repoStateDoc{
			Repository: repo,
			Routines:   map[string]RoutineState{},
		}
		if raw := cm.Data[repoKey]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &doc); err != nil {
				return fmt.Errorf("upkeep state decode %s: %w", repo, err)
			}
			if doc.Repository == "" {
				doc.Repository = repo
			}
			if doc.Routines == nil {
				doc.Routines = map[string]RoutineState{}
			}
		}
		st := doc.Routines[routine].clone()
		if !fn(&st, s.now()) {
			return nil
		}
		doc.Routines[routine] = st
		raw, err := json.Marshal(doc)
		if err != nil {
			return fmt.Errorf("upkeep state encode %s: %w", repo, err)
		}
		if cm.Data == nil {
			cm.Data = map[string]string{}
		}
		cm.Data[repoKey] = string(raw)
		if existed {
			err = s.Client.Update(ctx, &cm)
		} else {
			err = s.Client.Create(ctx, &cm)
		}
		switch {
		case err == nil:
			return nil
		case apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err):
			s.log().Debug("upkeep state conflict, retrying", "repository", repo, "routine", routine)
			continue
		default:
			return fmt.Errorf("upkeep state write %s/%s: %w", repo, routine, err)
		}
	}
	return fmt.Errorf("upkeep state %s/%s: too many conflicts", repo, routine)
}
