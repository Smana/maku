// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // git blob object id, not a security digest
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/repopath"
)

// The closed set of file categories reported on agent_factory_repository_config_invalid and
// agent_factory_config_fallbacks_total (Observability).
const (
	FileFence    = "fence"
	FileWorkflow = "workflow"
	FileReleases = "releases"
	FileMerge    = "merge"
	FileSteering = "steering"
	FileUpkeep   = "upkeep"
	FileChecks   = "checks"

	// MaxLastValidEntries matches RepositoryConfigStatus.lastValid MaxItems (64).
	MaxLastValidEntries = 64
	maxInvalidMsgBytes  = 512
)

// LastValid is the newest valid default-branch revision recorded for one factory-managed file (D6).
type LastValid struct {
	Path    string
	BlobSHA string
	Commit  string
	ReadAt  time.Time
}

// InvalidEntry describes one currently invalid factory-managed file on a repository's default branch.
type InvalidEntry struct {
	Category string
	Path     string
	Message  string
}

// Tracker holds each served repository's last valid default-branch file revisions and current
// validation failures (D6). It is safe for concurrent use by the fence loop, mergepolicy watch,
// reconciler, intake scheduler, and status writer.
type Tracker struct {
	Now func() time.Time
	// Redact scrubs finding messages before storing them in condition messages (Security).
	Redact func(string) string
	// OnInvalidGauge records agent_factory_repository_config_invalid{repository, file}.
	OnInvalidGauge func(ctx context.Context, repository, file string, invalid bool)
	// OnFallback counts agent_factory_config_fallbacks_total{file}.
	OnFallback func(ctx context.Context, file string)
	// OnChange is called outside the lock when persisted status state changes (e.g. statusWriter.Kick).
	OnChange func()

	mu sync.RWMutex
	// Both maps are keyed by a file's current name (repopath.Current), so what was recorded under
	// the old name still answers after a move; the entries keep the name that was read.
	lastValid map[string]map[string]LastValid    // lower(repo) -> path -> LastValid
	invalid   map[string]map[string]InvalidEntry // lower(repo) -> cat+"\x00"+path -> InvalidEntry
}

// BlobSHA returns git's blob SHA-1 hex digest of b, matching GitHub's contents API blob SHA.
func BlobSHA(b []byte) string {
	h := sha1.New() //nolint:gosec // git blob object id, not a security digest
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(b))
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

func (t *Tracker) now() time.Time {
	if t.Now != nil {
		return t.Now().UTC()
	}
	return time.Now().UTC()
}

func (t *Tracker) scrub(msg string) string {
	msg = strings.TrimSpace(msg)
	if t.Redact != nil {
		msg = t.Redact(msg)
	}
	return truncateUTF8(msg, maxInvalidMsgBytes)
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := maxBytes
	for b > 0 && !utf8.RuneStart(s[b]) {
		b--
	}
	return s[:b]
}

// Seed restores persisted lastValid entries from Repository.status.config.lastValid[] at startup
// so a restart keeps the last valid versions without triggering a status rewrite.
func (t *Tracker) Seed(repository string, entries []LastValid) {
	if len(entries) == 0 {
		return
	}
	key := strings.ToLower(repository)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastValid == nil {
		t.lastValid = map[string]map[string]LastValid{}
	}
	if t.lastValid[key] == nil {
		t.lastValid[key] = map[string]LastValid{}
	}
	for _, e := range entries {
		p := filepath.ToSlash(e.Path)
		if p == "" {
			continue
		}
		if _, exists := t.lastValid[key][repopath.Current(p)]; exists {
			continue
		}
		e.Path = p
		t.lastValid[key][repopath.Current(p)] = e
	}
}

// RecordValid records a valid default-branch read for (repository, category, path), clearing any
// prior invalid state for that (category, path) and updating the invalid gauge.
func (t *Tracker) RecordValid(ctx context.Context, repository, category, path, blobSHA, commit string) {
	key := strings.ToLower(repository)
	p := filepath.ToSlash(path)
	invKey := category + "\x00" + repopath.Current(p)
	now := t.now()

	var (
		changed      bool
		stillInvalid bool
	)
	t.mu.Lock()
	if blobSHA != "" || commit != "" {
		if t.lastValid == nil {
			t.lastValid = map[string]map[string]LastValid{}
		}
		if t.lastValid[key] == nil {
			t.lastValid[key] = map[string]LastValid{}
		}
		prev, hadPrev := t.lastValid[key][repopath.Current(p)]
		next := LastValid{
			Path:    p,
			BlobSHA: blobSHA,
			Commit:  commit,
			ReadAt:  now,
		}
		if next.Commit == "" && hadPrev && prev.BlobSHA == blobSHA {
			next.Commit = prev.Commit
		}
		if !hadPrev || prev.Path != next.Path || prev.BlobSHA != next.BlobSHA || prev.Commit != next.Commit {
			t.lastValid[key][repopath.Current(p)] = next
			changed = true
		}
	}
	if m := t.invalid[key]; m != nil {
		if _, wasInvalid := m[invKey]; wasInvalid {
			delete(m, invKey)
			changed = true
		}
		stillInvalid = hasCategoryInvalid(m, category)
	}
	t.mu.Unlock()

	if t.OnInvalidGauge != nil {
		t.OnInvalidGauge(ctx, repository, category, stillInvalid)
	}
	if changed && t.OnChange != nil {
		t.OnChange()
	}
}

// RecordAbsent clears invalid state when a file is deliberately absent (or owned by another factory).
// For fence and checks files, it also clears lastValid so restarts do not keep stale ownership or checks.
func (t *Tracker) RecordAbsent(ctx context.Context, repository, category, path string) {
	key := strings.ToLower(repository)
	p := filepath.ToSlash(path)
	invKey := category + "\x00" + repopath.Current(p)

	var (
		changed      bool
		stillInvalid bool
	)
	t.mu.Lock()
	if m := t.invalid[key]; m != nil {
		if _, wasInvalid := m[invKey]; wasInvalid {
			delete(m, invKey)
			changed = true
		}
		stillInvalid = hasCategoryInvalid(m, category)
	}
	if category == FileFence || category == FileChecks {
		if m := t.lastValid[key]; m != nil {
			if _, had := m[repopath.Current(p)]; had {
				delete(m, repopath.Current(p))
				changed = true
			}
		}
	}
	t.mu.Unlock()

	if t.OnInvalidGauge != nil {
		t.OnInvalidGauge(ctx, repository, category, stillInvalid)
	}
	if changed && t.OnChange != nil {
		t.OnChange()
	}
}

// RecordInvalid records that (repository, category, path) failed validation on the default branch.
// When fallback is true, it also increments the fallback counter for category.
func (t *Tracker) RecordInvalid(ctx context.Context, repository, category, path, message string, fallback bool) {
	key := strings.ToLower(repository)
	p := filepath.ToSlash(path)
	invKey := category + "\x00" + repopath.Current(p)
	entry := InvalidEntry{
		Category: category,
		Path:     p,
		Message:  t.scrub(message),
	}

	var changed bool
	t.mu.Lock()
	if t.invalid == nil {
		t.invalid = map[string]map[string]InvalidEntry{}
	}
	if t.invalid[key] == nil {
		t.invalid[key] = map[string]InvalidEntry{}
	}
	if prev, ok := t.invalid[key][invKey]; !ok || prev != entry {
		t.invalid[key][invKey] = entry
		changed = true
	}
	t.mu.Unlock()

	if t.OnInvalidGauge != nil {
		t.OnInvalidGauge(ctx, repository, category, true)
	}
	if fallback && t.OnFallback != nil {
		t.OnFallback(ctx, category)
	}
	if changed && t.OnChange != nil {
		t.OnChange()
	}
}

// LastValid returns the last valid entry recorded for (repository, path).
func (t *Tracker) LastValid(repository, path string) (LastValid, bool) {
	if t == nil {
		return LastValid{}, false
	}
	key := strings.ToLower(repository)
	p := filepath.ToSlash(path)
	t.mu.RLock()
	defer t.mu.RUnlock()
	lv, ok := t.lastValid[key][repopath.Current(p)]
	return lv, ok
}

// LastValidChecksCommit returns the commit SHA where the last valid .github/agent-checks.yaml
// was read for repository, or "" if none is recorded.
func (t *Tracker) LastValidChecksCommit(repository string) string {
	lv, ok := t.LastValid(repository, ChecksPath)
	if !ok {
		return ""
	}
	return lv.Commit
}

// LastValidList returns a sorted copy of repository's lastValid entries, capped at MaxLastValidEntries.
func (t *Tracker) LastValidList(repository string) []LastValid {
	if t == nil {
		return nil
	}
	key := strings.ToLower(repository)
	t.mu.RLock()
	m := t.lastValid[key]
	if len(m) == 0 {
		t.mu.RUnlock()
		return nil
	}
	out := make([]LastValid, 0, len(m))
	for _, e := range m {
		out = append(out, e)
	}
	t.mu.RUnlock()
	slices.SortFunc(out, func(a, b LastValid) int { return cmp.Compare(a.Path, b.Path) })
	if len(out) > MaxLastValidEntries {
		out = out[:MaxLastValidEntries]
	}
	return out
}

// Invalid returns a sorted copy of repository's currently invalid file entries.
func (t *Tracker) Invalid(repository string) []InvalidEntry {
	if t == nil {
		return nil
	}
	key := strings.ToLower(repository)
	t.mu.RLock()
	m := t.invalid[key]
	if len(m) == 0 {
		t.mu.RUnlock()
		return nil
	}
	out := make([]InvalidEntry, 0, len(m))
	for _, e := range m {
		out = append(out, e)
	}
	t.mu.RUnlock()
	slices.SortFunc(out, func(a, b InvalidEntry) int {
		if c := cmp.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return cmp.Compare(a.Category, b.Category)
	})
	return out
}

// Forget drops all tracked state for an unlisted repository.
func (t *Tracker) Forget(repository string) {
	if t == nil {
		return
	}
	key := strings.ToLower(repository)
	t.mu.Lock()
	delete(t.lastValid, key)
	delete(t.invalid, key)
	t.mu.Unlock()
}

func hasCategoryInvalid(m map[string]InvalidEntry, category string) bool {
	for _, e := range m {
		if e.Category == category {
			return true
		}
	}
	return false
}
