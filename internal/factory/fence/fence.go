// SPDX-License-Identifier: Apache-2.0

// Package fence is the single-owner fence of the v2 second-repository design (D7): a repository is
// acted on only by the factory its default branch names, in `.github/maku.yaml`
// (`factory: <name>`). Absent, unreadable, or naming another factory, the repository is not this
// factory's: no intake, no schedules, no API runs, no merges. Two clusters reading the same file
// can never both own it, whatever their pins say.
package fence

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/repopath"
)

// nameRE is a factory name: a DNS label, as cluster names are.
var nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidName reports whether name can be a factory's name in the fence file.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Parse reads a fence file's ownership: factory, and the names of the other keys the file may hold,
// which it does not read. Any other key is an error, and the caller treats the repository as not owned.
func Parse(raw []byte) (string, error) {
	j, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return "", errors.New("fence: not YAML")
	}
	dec := json.NewDecoder(bytes.NewReader(j))
	dec.DisallowUnknownFields()
	var f struct {
		Factory string `json:"factory"`
		// Classes is the repository's merge policy (mergepolicy), which never decides ownership: a
		// class this factory cannot read pauses that class's automation, not the repository's intake.
		Classes json.RawMessage `json:"classes"`
		// MergePolicies is the same policy in the binding shape (B15), and decides ownership no more.
		MergePolicies json.RawMessage `json:"mergePolicies"`
		// Hardening extends the repository's protected paths and trust floor (hardening.
		// ParseRepositoryBlock), which never decides ownership either: a block that does not parse
		// reads as the strictest policy, never as a repository this factory does not own.
		Hardening json.RawMessage `json:"hardening"`
		// Capabilities is the repository's opted-in capability binding IDs (fence.CapabilityIDs),
		// validated independently so malformed entries never change ownership.
		Capabilities json.RawMessage `json:"capabilities"`
		// Workflow is the repository's choice among the platform's workflows (config.WorkflowChoice): a
		// block that does not parse leaves the last valid one in place, and the owner with it.
		Workflow json.RawMessage `json:"workflow"`
		// Releases is the pattern of the tags the repository publishes as versions (config.Releases), and
		// keeps its last valid value the same way.
		Releases json.RawMessage `json:"releases"`
	}
	if err := dec.Decode(&f); err != nil {
		return "", errors.New("fence: not {factory: <name>}")
	}
	if !ValidName(f.Factory) {
		return "", fmt.Errorf("fence: %q is not a factory name", f.Factory)
	}
	return f.Factory, nil
}

// Fence knows which listed repositories name this factory. Every replica runs one: the API serves
// on all of them.
type Fence struct {
	// Name is this factory's name, the one a fence file must give.
	Name string
	// Read is the fence file on repository's default branch and the name it has there; found is
	// false when GitHub has none, and only then: a read that says nothing is an error.
	// repopath.ErrBoth is a file under both names, which disowns.
	Read func(ctx context.Context, repository string) (path string, body []byte, found bool, err error)
	// Repositories are the served repositories, read at each pass: the config is live (factory
	// resources D12), so a pass reads a repository a publish added and forgets one it removed.
	Repositories func() []string
	// Every is the read period (5 minutes in the factory). Stale bounds how long a failed read
	// keeps the last answer: past it, a repository is not owned until a read succeeds.
	Every, Stale time.Duration
	Now          func() time.Time
	// OnState hears each repository's state after every refresh (agent_factory_repository_owned).
	OnState func(ctx context.Context, repository string, owned bool)
	// OnFile hears the fence file of a repository this factory owns, after each successful read
	// (including when an invalid file fell back to the last valid owner, so mergepolicy pauses live merges).
	OnFile func(ctx context.Context, repository string, body []byte)
	// OnAbsent hears a repository GitHub has no fence file for, under either name: after OnDisowned,
	// and never for a failed read or a file under both names.
	OnAbsent func(ctx context.Context, repository string)
	// OnValid hears a valid fence file naming this factory (D6).
	OnValid func(ctx context.Context, repository string, body []byte)
	// OnInvalid hears a present fence file that failed Parse (D6a). fallback is true when the last
	// valid owner kept the repository owned.
	OnInvalid func(ctx context.Context, repository string, body []byte, err error, fallback bool)
	// OnDisowned hears a repository whose fence file is absent or names another factory (D6a).
	OnDisowned func(ctx context.Context, repository string)
	// OnForget hears, once and lowercased, each repository a pass finds no longer listed: its
	// per-repository series and state go with it.
	OnForget func(ctx context.Context, repository string)
	Log      *slog.Logger

	mu    sync.RWMutex
	state map[string]entry

	kickOnce sync.Once
	kick     chan struct{}
}

func (f *Fence) kickCh() chan struct{} {
	f.kickOnce.Do(func() { f.kick = make(chan struct{}, 1) })
	return f.kick
}

// Kick asks Start for a refresh now, without blocking and coalesced: a publish that adds a
// repository has it read at once, not at the next period.
func (f *Fence) Kick() {
	select {
	case f.kickCh() <- struct{}{}:
	default:
	}
}

type entry struct {
	owned          bool
	lastValidOwned bool
	absent         bool
	fallback       bool
	path           string
	at             time.Time
}

// SeedLastValid restores persisted ownership for repository from Repository.status.config.lastValid[]
// at startup so a restart keeps the last valid owner when the current fence file is invalid (D6a).
func (f *Fence) SeedLastValid(repository string) {
	if repository == "" {
		return
	}
	key := strings.ToLower(repository)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == nil {
		f.state = map[string]entry{}
	}
	e := f.state[key]
	e.lastValidOwned = true
	f.state[key] = e
}

// Owned reports whether repository's fence file names this factory, as last read within Stale.
// A repository never read, or not listed, is not owned.
func (f *Fence) Owned(repository string) bool {
	f.mu.RLock()
	e, ok := f.state[strings.ToLower(repository)]
	f.mu.RUnlock()
	return ok && e.owned && f.Now().Sub(e.at) < f.Stale
}

// Unread reports whether no fence read within Stale says whose repository is: it is not owned, and the next read may
// say that it is.
func (f *Fence) Unread(repository string) bool {
	f.mu.RLock()
	at := f.state[strings.ToLower(repository)].at
	f.mu.RUnlock()
	return f.Now().Sub(at) >= f.Stale
}

// FenceMissing reports whether repository's last fresh fence read found no .github/maku.yaml
// file at all (#784, D11). A repository never read, or one whose fence names another factory,
// returns false.
func (f *Fence) FenceMissing(repository string) bool {
	f.mu.RLock()
	e, ok := f.state[strings.ToLower(repository)]
	f.mu.RUnlock()
	return ok && e.absent && f.Now().Sub(e.at) < f.Stale
}

// File is the name repository's fence file had at its last read, the current one before any.
func (f *Fence) File(repository string) string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return cmp.Or(f.state[strings.ToLower(repository)].path, repopath.File)
}

// Refresh reads every listed repository's fence file once. A read that fails leaves that
// repository's last answer in place, to age out at Stale; the errors are returned together. A
// repository no longer listed is forgotten: it is not owned.
func (f *Fence) Refresh(ctx context.Context) error {
	repos := f.Repositories()
	for _, gone := range f.forget(repos) {
		if f.OnForget != nil {
			f.OnForget(ctx, gone)
		}
	}
	var errs []error
	for _, repo := range repos {
		path, body, found, err := f.Read(ctx, repo)
		both := errors.Is(err, repopath.ErrBoth)
		if err != nil && !both {
			errs = append(errs, fmt.Errorf("fence %s: %w", repo, err))
		} else {
			key := strings.ToLower(repo)
			owner := ""
			var parseErr error
			if found {
				if owner, parseErr = Parse(body); parseErr != nil {
					f.log().Warn("fence file unreadable", "repository", repo, "err", parseErr)
				}
			}
			var (
				owned    bool
				fallback bool
			)
			f.mu.Lock()
			if f.state == nil {
				f.state = map[string]entry{}
			}
			prev := f.state[key]
			switch {
			case both:
				// Neither file is read, so nothing says who owns the repository: disowned at once, with
				// no fallback to the last valid owner, and not absent (its fix is not onboarding).
				f.state[key] = entry{path: path, at: f.Now()}
			case !found:
				// Deliberate removal disowns at once (D6a).
				f.state[key] = entry{owned: false, lastValidOwned: false, absent: true, at: f.Now()}
			case parseErr != nil:
				// Invalid fence: last valid owner stands indefinitely while reads succeed (D6a, A2).
				owned = prev.lastValidOwned
				fallback = owned
				f.state[key] = entry{owned: owned, lastValidOwned: prev.lastValidOwned, absent: false, fallback: fallback, path: path, at: f.Now()}
			default:
				owned = owner == f.Name
				f.state[key] = entry{owned: owned, lastValidOwned: owned, absent: false, path: path, at: f.Now()}
			}
			f.mu.Unlock()

			switch {
			case both:
				f.log().Warn("fence file present under both its names", "repository", repo, "err", err)
				if f.OnDisowned != nil {
					f.OnDisowned(ctx, repo)
				}
				if f.OnInvalid != nil {
					f.OnInvalid(ctx, repo, nil, err, false)
				}
			case !found:
				if f.OnDisowned != nil {
					f.OnDisowned(ctx, repo)
				}
				if f.OnAbsent != nil {
					f.OnAbsent(ctx, repo)
				}
			case parseErr != nil:
				if f.OnInvalid != nil {
					f.OnInvalid(ctx, repo, body, parseErr, fallback)
				}
			case owned:
				if f.OnValid != nil {
					f.OnValid(ctx, repo, body)
				}
			default:
				if f.OnDisowned != nil {
					f.OnDisowned(ctx, repo)
				}
			}
			if f.OnFile != nil && owned {
				f.OnFile(ctx, repo, body)
			}
		}
		if f.OnState != nil {
			f.OnState(ctx, repo, f.Owned(repo))
		}
	}
	return errors.Join(errs...)
}

// forget drops the state of every repository repos does not list, and returns their keys.
func (f *Fence) forget(repos []string) (gone []string) {
	listed := make(map[string]bool, len(repos))
	for _, r := range repos {
		listed[strings.ToLower(r)] = true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.state {
		if !listed[k] {
			delete(f.state, k)
			gone = append(gone, k)
		}
	}
	slices.Sort(gone)
	return gone
}

// NeedLeaderElection is false: every replica's API asks it.
func (*Fence) NeedLeaderElection() bool { return false }

// Start refreshes at once, then every Every, until ctx ends.
func (f *Fence) Start(ctx context.Context) error {
	if f.Every <= 0 {
		return fmt.Errorf("fence: the read period %s is not positive", f.Every)
	}
	t := time.NewTicker(f.Every)
	defer t.Stop()
	for {
		if err := f.Refresh(ctx); err != nil {
			f.log().Warn("fence read failed: the last answer stands until it is stale", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case <-f.kickCh():
		}
	}
}

func (f *Fence) log() *slog.Logger {
	if f.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return f.Log
}
