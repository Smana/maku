// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/resources"
)

// Source is the part of a repository's GitHub connection the evidence reads; *forge.GitHub.
type Source interface {
	MergedRecords(ctx context.Context, filter string) ([]PR, error)
	UnmergedRecords(ctx context.Context, filter string) ([]PR, error)
	RevertRecords(ctx context.Context) ([]Revert, error)
	// Record is one pull request by its number.
	Record(ctx context.Context, number int) (PR, error)
	// BodyVersions are the texts of pull request number, one per edit.
	BodyVersions(ctx context.Context, number int) ([]BodyVersion, error)
	// CommentVersions are the texts of a comment, by its GraphQL id.
	CommentVersions(ctx context.Context, node string) ([]BodyVersion, error)
	AuditSource
	FenceFile(ctx context.Context) (path string, body []byte, found bool, err error)
	DefaultBranch(ctx context.Context) (string, error)
}

// The read's bounds. Lookback is how far back merges are read: the decision index's 180 days.
// TTL is how long a repository's evidence is served before GitHub is read again: the page may be
// reloaded at will, GitHub is searched at most once per TTL per repository and replica.
const (
	Lookback      = 180 * 24 * time.Hour
	TTL           = 10 * time.Minute
	DefaultWindow = 168 * time.Hour
	// DefaultParallel bounds the searches one read runs at once; DefaultDeadline bounds the read.
	DefaultParallel = 4
	DefaultDeadline = 3 * time.Minute
	// A failed read is tried again after retryAfter; a rate-limited one backs off, doubling, from
	// minBackoff to maxBackoff.
	retryAfter = time.Minute
	minBackoff = 2 * time.Minute
	maxBackoff = 30 * time.Minute
)

// Proposal is the promotion's one-line change: the file as it would be and the line it changes.
// Under central authority the factory opens it on the GitOps repository, or answers the command to
// open it; under repository authority it opens it on the repository itself and recognises its
// merge (RP1). EditURL is empty for a repository-held class: editing the file by hand demotes it.
type Proposal struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	File    string `json:"file"`
	EditURL string `json:"editURL"`
}

// ClassReport is one class: its mode where it is declared, its evidence, and, for a shadow class
// of the repository's own file, the promotion's proposal.
type ClassReport struct {
	Class string `json:"class"`
	// Source is where the class is declared: "repository" (the policy file) or "central".
	Source string `json:"source"`
	// Mode is the mode served, which a demotion holds below the one written.
	Mode string `json:"mode"`
	// Reason says why the served mode is not the one written: relaxed, no promotion covers the
	// version the file writes live, which runs in shadow until one does (D10).
	Reason string `json:"reason,omitempty"`
	// Evidence is nil while it is being read: the class was never read, or was added since.
	Evidence *Evidence `json:"evidence,omitempty"`
	Proposal *Proposal `json:"proposal,omitempty"`
	// Unproposed says why a class has no proposal: not_shadow, unchecked, not_in_repository_policy, relaxed,
	// lift_refused, unsupported_line_break.
	Unproposed string `json:"unproposed,omitempty"`
	// Meaning is the sentence of the class as this repository serves it: what it merges, what
	// checks its meaning (correctness signals CS7). Nil for a class the factory's config does not
	// resolve (one only the repository's file declares).
	Meaning *meaning.Sentence `json:"meaning,omitempty"`
}

// PolicyStatus is a MergePolicy's stored status as the leader wrote it, and the object's
// generation and namespace: what `kubectl get mergepolicy` shows.
type PolicyStatus struct {
	Namespace  string                      `json:"namespace"`
	Generation int64                       `json:"generation"`
	Status     factoryv1.MergePolicyStatus `json:"status"`
}

// RepositoryStatusView is a Repository's stored status as the leader wrote it, and the object's
// generation and namespace: what `kubectl get repository` shows.
type RepositoryStatusView struct {
	Namespace  string                     `json:"namespace"`
	Generation int64                      `json:"generation"`
	Status     factoryv1.RepositoryStatus `json:"status"`
}

// BindingView is one binding of a bound repository (B16): its policy, the mode and parameters
// this repository supplies, the generation of the policy its served class came from (0 when none
// is served), and whether it resolved, as the Repository's status says.
type BindingView struct {
	Name             string         `json:"name"`
	Mode             string         `json:"mode"`
	PolicyGeneration int64          `json:"policyGeneration,omitempty"`
	Parameters       config.Binding `json:"parameters"`
	Accepted         bool           `json:"accepted"`
	Reason           string         `json:"reason,omitempty"`
}

// PolicyReport is one class-shape MergePolicy (B16): its definition as served, its manifest and the
// file name to save it under, and its stored status, which lists its consumers.
type PolicyReport struct {
	Name         string                      `json:"name"`
	Generation   int64                       `json:"generation"`
	Spec         config.PolicySpec           `json:"spec"`
	Manifest     string                      `json:"manifest"`
	ManifestPath string                      `json:"manifestPath"`
	Status       factoryv1.MergePolicyStatus `json:"status"`
	// Meaning is the policy's sentence read alone, without a repository's binding (CS7).
	Meaning meaning.Sentence `json:"meaning"`
	// Bindings are the policy's consumers the caller reads, each with the sentence of its binding.
	Bindings []BindingMeaning `json:"bindings,omitempty"`
}

// BindingMeaning is one repository's binding of a policy, read-only on the policy's page: its
// mode, the sentence of the resolved class, and what the binding adds.
type BindingMeaning struct {
	Repository     string           `json:"repository"`
	Mode           string           `json:"mode"`
	Meaning        meaning.Sentence `json:"meaning"`
	HoldoutChecks  []string         `json:"holdoutChecks,omitempty"`
	ProtectedFiles []string         `json:"protectedFiles,omitempty"`
}

// Report is a repository's policy as read at ReadAt, and its classes' promotion evidence as read
// at EvidenceAt.
type Report struct {
	Repository  string        `json:"repository"`
	Minimum     int           `json:"minimum"`
	PolicyError string        `json:"policyError,omitempty"`
	Classes     []ClassReport `json:"classes"`
	ReadAt      time.Time     `json:"readAt"`
	// EvidenceAt is the last good read of the evidence, nil before the first. EvidenceError is the
	// reason the newest read failed (Reason), "" when it did not: the evidence shown is then older.
	EvidenceAt    *time.Time `json:"evidenceAt,omitempty"`
	EvidenceError string     `json:"evidenceError,omitempty"`
	// EvidenceFileHash is the SHA-256 of the policy file the evidence shown was read against, ""
	// before the first good read. File may be newer: the head is read again apart from the evidence,
	// so a promotion compares this, not File, with the file it decides on (RP5).
	EvidenceFileHash string `json:"-"`
	// The editor's inputs: the policy file as read ("" when absent), its parsed form when it
	// parses, the factory it must keep naming, the default branch its edit link opens, the central
	// harness profiles a class may reference, and the guardrails it is validated against.
	File string `json:"file,omitempty"`
	// FilePath is the name File has on the default branch, the current one when there is no file.
	FilePath        string            `json:"filePath"`
	Policy          *mergepolicy.File `json:"policy,omitempty"`
	Factory         string            `json:"factory"`
	DefaultBranch   string            `json:"defaultBranch"`
	HarnessProfiles []string          `json:"harnessProfiles"`
	// AdoptedProfiles are the profiles that run nothing (template none): an adopted class takes
	// only these, an agents class none of them (config.Resolve).
	AdoptedProfiles []string               `json:"adoptedProfiles"`
	Guardrails      config.MergeGuardrails `json:"guardrails"`
	// Hardening is the repository's hardening readiness (H5, HR41), computed afresh by the API for a
	// repository at mode audit or above; nil otherwise.
	Hardening *Readiness `json:"hardening,omitempty"`
	// For a repository served from its Repository's bindings (B3, B16): the object's name, its
	// manifest (spec.mergePolicies and its own merge keys, the Factory's defaults left out), the file
	// name to save it under, its stored status, and each binding with its policy's generation.
	RepositoryObject       string                `json:"repositoryObject,omitempty"`
	RepositoryManifest     string                `json:"repositoryManifest,omitempty"`
	RepositoryManifestPath string                `json:"repositoryManifestPath,omitempty"`
	RepositoryStatus       *RepositoryStatusView `json:"repositoryStatus,omitempty"`
	Bindings               []BindingView         `json:"bindings,omitempty"`
}

// Readiness is one repository's hardening readiness. The operators' route shows it whole: hardened,
// the facts that do not hold (hardening.Missing, or error), and the passing drill it relied on. The
// Evidence page shows a reader hardened, and error alone.
type Readiness struct {
	Repository string   `json:"repository"`
	Hardened   bool     `json:"hardened"`
	Missing    []string `json:"missing,omitempty"`
	Drill      string   `json:"drill,omitempty"`
}

var (
	// ErrUnknownRepository is a repository the config does not list.
	ErrUnknownRepository = errors.New("evidence: the repository is not configured")
	// ErrUnknownPolicy is a MergePolicy the factory does not serve.
	ErrUnknownPolicy = errors.New("evidence: no such MergePolicy is served")
	// ErrInFlight is a refresh asked while one of the same repository runs.
	ErrInFlight = errors.New("evidence: a read of the repository is running")
	// ErrTruncated is a search holding more pull request records than one read takes: the records
	// past the bound are unread, so the search is refused, never counted short. A Source returns it
	// (wrapped or not); collect splits the search's merge dates until each part fits.
	ErrTruncated = errors.New("forge: more pull request records than the evidence reads")
)

// The reasons a read failed, as logged and reported.
const (
	ReasonRateLimited = "rate_limited"
	ReasonDeadline    = "deadline_exceeded"
	ReasonCancelled   = "cancelled"
	ReasonUnreadable  = "unreadable"
)

// Reason names err for a log line and the page: never GitHub's text.
func Reason(err error) string {
	switch msg := strings.ToLower(err.Error()); {
	case strings.Contains(msg, "rate limit") || strings.Contains(msg, "rate_limited"):
		return ReasonRateLimited
	case errors.Is(err, context.DeadlineExceeded):
		return ReasonDeadline
	case errors.Is(err, context.Canceled):
		return ReasonCancelled
	}
	return ReasonUnreadable
}

// Service reads and caches each configured repository's report. Sources is the repository's
// connection, false without one.
//
// The report splits in two. The policy file and the default branch, two plain reads, are read on
// the caller's request when older than TTL. The evidence, one search per author and label of
// every class and one per merge, never is: a read of it runs on its own context, at most one per
// repository, started by the Refresher or by a report that finds it missing or older than TTL,
// and a report serves what the last good read left (live: a page load cancelled those searches).
type Service struct {
	Cfg     config.Source
	Sources func(repository string) (Source, bool)
	Now     func() time.Time
	// Namespace is the MergePolicy objects' namespace, for the manifest.
	Namespace string
	// PolicyStatus reads the named MergePolicy from the manager's cache; nil reports none.
	PolicyStatus func(ctx context.Context, name string) (PolicyStatus, bool)
	// RepositoryStatus reads the named Repository from the manager's cache; nil reports none.
	RepositoryStatus func(ctx context.Context, name string) (RepositoryStatusView, bool)
	// Demoted are a cut-over repository's live classes a relaxation runs in shadow
	// (mergepolicy.Watch.Demotions); nil reports none.
	Demoted func(repository string) map[string]mergepolicy.Demotion
	// CanWrite is whether login can write to repository (Trusted), as the breaker asks it; nil trusts
	// no maintainer.
	CanWrite CanWrite
	Log      *slog.Logger
	// OnRead, optional, hears of each good read of a repository's evidence, by its configured name,
	// once the read has released its claim and with no lock held; it must not block (the promotion
	// recognizer's Kick). A failed read says nothing.
	OnRead func(repository string)
	// Parallel bounds the searches one read runs at once, DefaultParallel when 0; Deadline bounds
	// the read, DefaultDeadline when 0.
	Parallel int
	Deadline time.Duration

	mu     sync.Mutex
	headSF singleflight.Group
	repos  map[string]*entry
	wg     sync.WaitGroup
}

// head is what the page needs at once: the policy file and the default branch.
type head struct {
	path   string // the policy file's name there
	body   []byte
	found  bool
	both   bool // present under both its names: neither is read
	branch string
	readAt time.Time
}

// entry is one repository's cache.
type entry struct {
	head    head
	classes map[string]Evidence
	// resolved remembers each policy version observed by this process, by its short hash, beside the
	// ones the Repository's status keeps (versions): a repository with no object has only these.
	resolved map[string]map[string]config.Class
	at       time.Time // the last good read of classes
	// evaluated is the SHA-256 of the policy file classes were read against.
	evaluated string
	reason    string    // the newest read's failure, "" after a success
	retry     time.Time // no read before
	backoff   time.Duration
	done      chan struct{} // open while a read runs
}

var closed = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

// idle is closed once no read runs.
func (e *entry) idle() <-chan struct{} {
	if e.done == nil {
		return closed
	}
	return e.done
}

func (e *entry) due(now time.Time) bool {
	return e.done == nil && !now.Before(e.retry) && (e.at.IsZero() || now.Sub(e.at) >= TTL)
}

func (s *Service) entry(name string) *entry {
	if s.repos == nil {
		s.repos = map[string]*entry{}
	}
	e := s.repos[name]
	if e == nil {
		e = &entry{}
		s.repos[name] = e
	}
	return e
}

func (s *Service) log() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

func (s *Service) resolve(cfg *config.Config, repository string) (*config.Repository, Source, error) {
	rc := s.repository(cfg, repository)
	if rc == nil {
		return nil, nil, ErrUnknownRepository
	}
	src, ok := s.Sources(rc.Name)
	if !ok {
		return nil, nil, ErrUnknownRepository
	}
	return rc, src, nil
}

// Report is repository's report: its policy, read again when older than TTL (an older one is
// served when that read fails), and the evidence as last read, whose read it starts when due.
func (s *Service) Report(ctx context.Context, repository string) (Report, error) {
	cfg := s.Cfg.Current()
	rc, src, err := s.resolve(cfg, repository)
	if err != nil {
		return Report{}, err
	}
	now := s.Now()
	s.mu.Lock()
	h := s.entry(rc.Name).head
	s.mu.Unlock()
	if h.readAt.IsZero() || now.Sub(h.readAt) >= TTL {
		fresh, err := s.refreshHead(ctx, rc.Name, src, now)
		switch {
		case err == nil:
			h = fresh
		case h.readAt.IsZero():
			return Report{}, err
		default:
			s.log().WarnContext(ctx, "policy unread, served as read before", "repository", rc.Name, "reason", Reason(err), "error", err)
		}
	}
	s.mu.Lock()
	e := s.entry(rc.Name)
	classes, evaluated, at, reason := e.classes, e.evaluated, e.at, e.reason
	start := e.due(now)
	if start {
		e.done = make(chan struct{})
	}
	s.mu.Unlock()
	if start {
		// The request's values, never its cancellation: the read outlives the page load.
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			_ = s.read(context.WithoutCancel(ctx), cfg, rc, src)
		}()
	}
	r, err := s.build(ctx, cfg, rc, h, classes, at, reason)
	r.EvidenceFileHash = evaluated
	return r, err
}

// ReadSince asks for repository's evidence as computed at or after since (EvidenceAt, the start of
// the last good read), without waiting for TTL: the promotion recognizer decides a merge only on
// evidence read after it. It starts one read in the background, as Report does, and says whether
// it did. It starts none while since is still ahead of now (a read started now could not satisfy
// it), while the last good read began at or after since, while a read runs, or while a failed
// read's backoff holds. Its rate is therefore bounded by its caller's (the recognizer's pass),
// one read in flight per repository and the failure backoff, not by TTL.
func (s *Service) ReadSince(ctx context.Context, repository string, since time.Time) bool {
	cfg := s.Cfg.Current()
	rc, src, err := s.resolve(cfg, repository)
	if err != nil {
		return false
	}
	s.mu.Lock()
	e := s.entry(rc.Name)
	now := s.Now()
	start := e.done == nil && !now.Before(e.retry) && e.at.Before(since) && !since.After(now)
	if start {
		e.done = make(chan struct{})
	}
	s.mu.Unlock()
	if !start {
		return false
	}
	// The caller's values, never its cancellation: the read outlives the pass that asked for it.
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_ = s.read(context.WithoutCancel(ctx), cfg, rc, src)
	}()
	return true
}

// Refresh reads repository's policy and every class's evidence now, unless a read of it runs
// (ErrInFlight). A failure keeps the evidence last read.
func (s *Service) Refresh(ctx context.Context, repository string) error {
	cfg := s.Cfg.Current()
	rc, src, err := s.resolve(cfg, repository)
	if err != nil {
		return err
	}
	s.mu.Lock()
	e := s.entry(rc.Name)
	if e.done != nil {
		s.mu.Unlock()
		return ErrInFlight
	}
	e.done = make(chan struct{})
	s.mu.Unlock()
	return s.read(ctx, cfg, rc, src)
}

// due is whether repository's evidence should be read again: missing or older than TTL, no read
// running, and past any backoff.
func (s *Service) due(repository string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entry(repository).due(s.Now())
}

// evidenceSnapshot is the last good read time and a copy of each class's Evidence for repository,
// false before the first good read.
func (s *Service) evidenceSnapshot(repository string) (time.Time, map[string]Evidence, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entry(repository)
	if e.at.IsZero() {
		return time.Time{}, nil, false
	}
	return e.at, maps.Clone(e.classes), true
}

func (s *Service) repository(cfg *config.Config, name string) *config.Repository {
	for _, r := range cfg.Repos() {
		if strings.EqualFold(r.Name, name) {
			return &r
		}
	}
	return nil
}

// class is what reading one class needs: its mode and source, the logins whose pull requests it
// judges, and its follow-up window.
type class struct {
	name, source, mode string
	// written is the mode the repository's file writes, for a class it declares (inFile).
	written string
	inFile  bool
	// manifest: a central binding, promoted in the Repository manifest (B5).
	manifest bool
	authors  []string
	window   time.Duration
	resolved config.Class
	// minimum is the clean decisions its promotion needs: its policy's evidence level (MR4).
	minimum int
	// served: the factory's config holds the class, so resolved is it and not the zero class.
	served bool
}

func (s *Service) refreshHead(ctx context.Context, repo string, src Source, now time.Time) (head, error) {
	if err := ctx.Err(); err != nil {
		return head{}, fmt.Errorf("evidence: %w", err)
	}
	ch := s.headSF.DoChan(repo, func() (any, error) {
		s.mu.Lock()
		h := s.entry(repo).head
		s.mu.Unlock()
		if !h.readAt.IsZero() && now.Sub(h.readAt) < TTL {
			return h, nil
		}
		fctx := context.WithoutCancel(ctx)
		var cancel context.CancelFunc
		if d, ok := ctx.Deadline(); ok {
			fctx, cancel = context.WithDeadline(fctx, d)
			defer cancel()
		}
		fresh, err := readHead(fctx, src, now)
		if err != nil {
			return head{}, err
		}
		s.mu.Lock()
		if e := s.entry(repo); e.head.readAt.Before(fresh.readAt) {
			e.head = fresh
		}
		s.mu.Unlock()
		return fresh, nil
	})
	select {
	case <-ctx.Done():
		return head{}, fmt.Errorf("evidence: %w", ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			return head{}, res.Err
		}
		h, _ := res.Val.(head)
		return h, nil
	}
}

func readHead(ctx context.Context, src Source, now time.Time) (head, error) {
	var (
		h      head
		branch string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		h.path, h.body, h.found, err = src.FenceFile(gctx)
		if h.both = errors.Is(err, repopath.ErrBoth); h.both {
			return nil
		}
		if err != nil {
			return fmt.Errorf("evidence: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		var err error
		branch, err = src.DefaultBranch(gctx)
		if err != nil {
			return fmt.Errorf("evidence: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return head{}, err
	}
	h.branch, h.readAt = branch, now
	return h, nil
}

// parse is the head's policy file, nil when absent, invalid ("invalid" is then its error) or under
// both its names.
func (h head) parse() (*mergepolicy.File, string) {
	if h.both {
		return nil, "present under both " + repopath.File + " and " + repopath.OldFile
	}
	if !h.found {
		return nil, ""
	}
	f, err := mergepolicy.Parse(h.body)
	if err != nil {
		return nil, "invalid" // the reason, never the parser's text: the file is the repository's
	}
	return f, ""
}

// read is one read of rc's policy and evidence, the caller having claimed the entry's done: it
// runs under the Service's deadline, its classes Parallel at a time, and releases the claim.
func (s *Service) read(ctx context.Context, cfg *config.Config, rc *config.Repository, src Source) error {
	released := false
	defer func() {
		if !released {
			s.mu.Lock()
			if e := s.entry(rc.Name); e.done != nil {
				close(e.done)
				e.done = nil
			}
			s.mu.Unlock()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(s.Deadline, DefaultDeadline))
	defer cancel()
	start := s.Now()
	h, classes, err := s.collectAll(ctx, cfg, rc, src, start)
	now := s.Now()
	// Deferred before the lock: it runs once the claim is released and the lock dropped.
	defer func() {
		if err == nil && s.OnRead != nil {
			s.OnRead(rc.Name)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entry(rc.Name)
	defer func() {
		close(e.done)
		e.done = nil
		released = true
	}()
	if err != nil {
		e.reason = Reason(err)
		if e.reason == ReasonRateLimited {
			e.backoff = min(max(2*e.backoff, minBackoff), maxBackoff)
		} else {
			e.backoff = retryAfter
		}
		e.retry = now.Add(e.backoff)
		args := []any{"repository", rc.Name, "reason", e.reason, "error", err, "retry_in", e.backoff}
		if !e.at.IsZero() {
			args = append(args, "served_age", now.Sub(e.at).Round(time.Second))
		}
		s.log().WarnContext(ctx, "policy evidence unread", args...)
		return err
	}
	if e.head.readAt.Before(h.readAt) {
		e.head = h
	}
	sum := sha256.Sum256(h.body)
	e.classes, e.evaluated, e.at, e.reason, e.backoff, e.retry = classes, hex.EncodeToString(sum[:]), start, "", 0, time.Time{}
	return nil
}

func (s *Service) collectAll(ctx context.Context, cfg *config.Config, rc *config.Repository, src Source, now time.Time) (head, map[string]Evidence, error) {
	h, err := readHead(ctx, src, now)
	if err != nil {
		return head{}, nil, err
	}
	file, _ := h.parse()
	reverts, err := src.RevertRecords(ctx)
	if err != nil {
		return head{}, nil, fmt.Errorf("evidence: %w", err)
	}
	if err := SettleReverts(ctx, rc, reverts, src.BodyVersions, s.CanWrite); err != nil {
		return head{}, nil, fmt.Errorf("evidence: who changed a revert: %w", err)
	}
	// Every policy that lists a pull request settles it again: its change is read once.
	src = settled{Source: &changesOnce{Source: src}, rc: rc, canWrite: s.CanWrite, factory: cfg.FactoryLogin, now: s.Now()}
	drilled := RepoDrilled(reverts, rc.Name)
	l := Logins{Factory: cfg.FactoryLogin, Merger: rc.Merge.MergerLogin, Maintainers: append([]string{}, rc.Maintainers...)}
	since := now.Add(-Lookback).UTC().Truncate(24 * time.Hour)
	cs := s.classes(cfg, rc, file)
	known := make(map[string]map[string]config.Class, len(cs))
	kept := s.versions(ctx, cfg, rc)
	s.mu.Lock()
	for _, c := range cs {
		known[c.name] = map[string]config.Class{}
		maps.Copy(known[c.name], kept[c.name])
		maps.Copy(known[c.name], s.entry(rc.Name).resolved[c.name])
	}
	s.mu.Unlock()
	out := make([]Evidence, len(cs))
	unmerged := map[string][]PR{} // by author: every class of one author reads the same
	for _, c := range cs {
		for _, a := range c.authors {
			if _, ok := unmerged[a]; ok {
				continue
			}
			prs, err := recordsSince(ctx, src.UnmergedRecords, func(updated string) string { return "author:" + a + " updated:" + updated + commentedBy(l.Factory) }, since, now)
			if err != nil {
				return head{}, nil, fmt.Errorf("evidence: %w", err)
			}
			unmerged[a] = prs
		}
	}
	fc := &followUpCache{at: map[int]time.Time{}, read: map[int]PR{}}
	// Each class reads serially, so Parallel classes at once is Parallel searches at once.
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(cmp.Or(s.Parallel, DefaultParallel))
	for i, c := range cs {
		g.Go(func() error {
			e, err := collect(gctx, src, c, reverts, rc.Name, drilled, l, now, since, fc, known[c.name], unmerged)
			out[i] = e
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return head{}, nil, err
	}
	m := make(map[string]Evidence, len(cs))
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entry(rc.Name)
	if e.resolved == nil {
		e.resolved = map[string]map[string]config.Class{}
	}
	for i, c := range cs {
		m[c.name] = out[i]
		if e.resolved[c.name] == nil {
			e.resolved[c.name] = map[string]config.Class{}
		}
		e.resolved[c.name][config.ShortHash(config.ResolvedHash(c.resolved))] = c.resolved
	}
	return h, m, nil
}

// build is the report of h, each class with its evidence in classes when read.
func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repository, h head, classes map[string]Evidence, at time.Time, reason string) (Report, error) {
	file, perr := h.parse()
	r := Report{Repository: rc.Name, Minimum: config.DefaultMinPromotionEvidence, ReadAt: h.readAt, PolicyError: perr,
		EvidenceError: reason}
	if !at.IsZero() {
		r.EvidenceAt = &at
	}
	r.File, r.Policy, r.Factory, r.DefaultBranch = string(h.body), file, cfg.Factory, h.branch
	r.FilePath = cmp.Or(h.path, repopath.File)
	r.HarnessProfiles = slices.Sorted(maps.Keys(cfg.HarnessProfiles))
	r.AdoptedProfiles = []string{}
	for _, n := range r.HarnessProfiles {
		if cfg.HarnessProfiles[n].Template == config.TemplateNone {
			r.AdoptedProfiles = append(r.AdoptedProfiles, n)
		}
	}
	r.Guardrails = cfg.MergeGuardrails
	// Served from its Repository object, whether it binds policies itself or, under repository
	// authority (MP15), its file does: only a repository the config file serves is not migrated.
	if _, repo := cfg.GenerationsFor(rc.Name); repo > 0 || rc.Bound != nil || rc.Bindings != nil {
		if err := s.bound(ctx, cfg, rc, &r); err != nil {
			return Report{}, err
		}
	}
	var demoted map[string]mergepolicy.Demotion
	if s.Demoted != nil && cfg.RepositoryAuthoritative(rc) {
		demoted = s.Demoted(rc.Name)
	}
	// A file maku cannot edit costs a policy its proposal, never the repository its report.
	lineBreak := func(cr *ClassReport, err error) {
		s.log().WarnContext(ctx, "policy not proposed", "repository", rc.Name, "class", cr.Class, "error", err)
		cr.Unproposed = "unsupported_line_break"
	}
	for _, c := range s.classes(cfg, rc, file) {
		cr := ClassReport{Class: c.name, Source: c.source, Mode: c.mode, Meaning: meaning.OfRepository(rc, c.name, meaning.RulesOf(cfg))}
		if e, ok := classes[c.name]; ok {
			cr.Evidence = &e
		}
		_, relaxed := demoted[c.name]
		// Written live and held in shadow for want of a signal (CS2): no lift and no promotion
		// changes that, so it says so instead of offering one.
		held := c.written == string(mergepolicy.ModeLive) && c.mode == string(mergepolicy.ModeShadow) &&
			config.Unchecked(c.name, c.resolved) && !c.resolved.Prose()
		switch {
		case held:
			relaxed, cr.Reason = false, config.ReasonUnchecked
		case relaxed:
			cr.Reason = "relaxed"
		}
		switch {
		case held:
			cr.Unproposed = "unchecked"
		case c.manifest && c.mode == string(mergepolicy.ModeShadow):
			// B5, central authority: the binding's mode, in the Repository manifest a GitOps pull
			// request changes.
			out, line, err := ProposeInManifest([]byte(r.RepositoryManifest), c.name)
			if errors.Is(err, ErrLineBreak) {
				lineBreak(&cr, err)
				break
			}
			if err != nil {
				return Report{}, fmt.Errorf("evidence: propose %s: %w", c.name, err)
			}
			cr.Proposal = &Proposal{Path: r.RepositoryManifestPath, Line: line, File: string(out)}
		case !c.inFile && !c.manifest:
			cr.Unproposed = "not_in_repository_policy"
		case relaxed:
			// RP7: a meant relaxation is served live by maku's one-line pull request annotating the
			// mode line; a line it cannot annotate safely is tightened by hand instead.
			out, line, err := ProposeLift(h.body, c.name, demoted[c.name].Hash)
			if err != nil {
				s.log().Debug("evidence: lift refused", "repository", rc.Name, "class", c.name, "cause", liftCause(err))
				cr.Unproposed = "lift_refused"
				break
			}
			cr.Proposal = &Proposal{Path: h.path, Line: line, File: string(out)}
		case c.mode != string(mergepolicy.ModeShadow) || c.written != string(mergepolicy.ModeShadow):
			cr.Unproposed = "not_shadow"
		default:
			out, line, err := Propose(h.body, c.name)
			if errors.Is(err, ErrLineBreak) {
				lineBreak(&cr, err)
				break
			}
			if err != nil {
				return Report{}, fmt.Errorf("evidence: propose %s: %w", c.name, err)
			}
			cr.Proposal = &Proposal{Path: h.path, Line: line, File: string(out)}
		}
		// A binding is resolved again as live before anyone is asked to merge that mode; one of the
		// repository's own file is not, but its name is held to the same limit.
		if cr.Proposal != nil && cr.Evidence != nil {
			why := config.LiveNameRefusal(c.name)
			if why == "" && c.served {
				why = mergepolicy.LiveRefusal(cfg, rc, c.name, c.resolved)
			}
			if why != "" {
				cr.Evidence.Refusal, cr.Evidence.Eligible = why, false
				cr.Evidence.Blockers = append(slices.Clip(cr.Evidence.Blockers), BlockLiveRefused)
			}
		}
		r.Classes = append(r.Classes, cr)
	}
	return r, nil
}

// objectName is the name of rc's Repository object.
func objectName(cfg *config.Config, rc *config.Repository) string {
	if name := cfg.Generations.Repos[strings.ToLower(rc.Name)].RepositoryName; name != "" {
		return name
	}
	names := make([]string, len(cfg.Repositories))
	for i, x := range cfg.Repositories {
		names[i] = x.Name
	}
	return resources.ObjectName(rc.Name, names)
}

// versions are the policy versions rc's Repository status keeps, by policy and short hash. One whose
// class does not parse, or is not the class its hash names, is left out and its decisions do not
// count: read as it stands, it could be looser than the version they were made under. So a release
// that changes the hash of an unchanged class hides the evidence made before it: that fails closed.
func (s *Service) versions(ctx context.Context, cfg *config.Config, rc *config.Repository) map[string]map[string]config.Class {
	if s.RepositoryStatus == nil {
		return nil
	}
	st, ok := s.RepositoryStatus(ctx, objectName(cfg, rc))
	if !ok {
		return nil
	}
	out := map[string]map[string]config.Class{}
	for _, b := range st.Status.Classes {
		out[b.Name] = map[string]config.Class{}
		skipped := 0
		for _, v := range b.Versions {
			cl, err := mergepolicy.ParseClass(v.Class)
			if err != nil || v.Hash != config.ShortHash(config.ResolvedHash(cl)) {
				skipped++
				continue
			}
			out[b.Name][v.Hash] = cl
		}
		if skipped > 0 {
			s.log().WarnContext(ctx, "policy versions skipped: the class does not match its hash", "repository", rc.Name, "class", b.Name, "skipped", skipped)
		}
	}
	return out
}

// bound fills a bound repository's report (B16): its Repository manifest, its status and bindings.
func (s *Service) bound(ctx context.Context, cfg *config.Config, rc *config.Repository, r *Report) error {
	g, name := cfg.Generations.Repos[strings.ToLower(rc.Name)], objectName(cfg, rc)
	m, err := resources.RepositoryManifest(name, s.Namespace, repositorySpec(cfg, rc))
	if err != nil {
		return fmt.Errorf("evidence: repository manifest: %w", err)
	}
	r.RepositoryObject, r.RepositoryManifest, r.RepositoryManifestPath = name, string(m), "repository-"+name+".yaml"
	var status map[string]factoryv1.BindingStatus
	if s.RepositoryStatus != nil {
		if st, ok := s.RepositoryStatus(ctx, name); ok {
			r.RepositoryStatus = &st
			status = map[string]factoryv1.BindingStatus{}
			for _, b := range st.Status.Classes {
				status[b.Name] = b
			}
		}
	}
	for _, b := range rc.Bindings {
		v := BindingView{Name: b.Name, Mode: b.Mode, Parameters: *b.DeepCopy()}
		if _, served := rc.Classes[b.Name]; served {
			v.PolicyGeneration, v.Accepted = g.Classes[b.Name].Policy, true
		}
		if st, ok := status[b.Name]; ok { // the status writer's verdict, when there is one
			v.Accepted, v.Reason = st.Accepted, st.Reason
		}
		r.Bindings = append(r.Bindings, v)
	}
	return nil
}

// repositorySpec is rc as its Repository object's spec: the merge keys the Factory's defaults
// filled are left out, so the manifest is what the author wrote.
func repositorySpec(cfg *config.Config, rc *config.Repository) map[string]any {
	spec := map[string]any{"factoryRef": cfg.Factory, "repository": rc.Name, "maintainers": rc.Maintainers, "triggerLabel": rc.TriggerLabel}
	var merge, defaults map[string]any
	if cfg.MergeDefaults != nil {
		if b, err := json.Marshal(cfg.MergeDefaults); err == nil {
			_ = json.Unmarshal(b, &defaults)
		}
	}
	if b, err := json.Marshal(rc.Merge); err == nil && json.Unmarshal(b, &merge) == nil {
		for _, k := range rc.MergeDefaulted {
			delete(merge, k)
		}
		// A zero value is what an omitted key reads as, so it is left out and a default added later
		// applies; one the Factory defaults to something else is the author's override, and stays.
		for k, v := range merge {
			if d, ok := defaults[k]; zero(v) && (!ok || zero(d)) {
				delete(merge, k)
			}
		}
		spec["merge"] = merge
	}
	if rc.Bindings != nil {
		spec["mergePolicies"] = rc.Bindings
	}
	if len(rc.Schedules) > 0 {
		spec["schedules"] = rc.Schedules
	}
	if len(rc.Checks.Egress) > 0 {
		spec["checks"] = rc.Checks
	}
	if rc.ClassAuthority != "" {
		spec["classAuthority"] = rc.ClassAuthority
	}
	return spec
}

// zero reports whether a decoded JSON value is its type's zero: 0, "", false, null, or an empty or
// all-zero list or map.
func zero(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case bool:
		return !v
	case float64:
		return v == 0
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		for _, e := range v {
			if !zero(e) {
				return false
			}
		}
		return true
	}
	return false
}

// Policies are the class-shape MergePolicies the factory serves (B16), by name.
func (s *Service) Policies(ctx context.Context) []PolicyReport {
	cfg := s.Cfg.Current()
	out := []PolicyReport{}
	for _, name := range slices.Sorted(maps.Keys(cfg.Policies)) {
		if p, err := s.Policy(ctx, name); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// Policy is the served MergePolicy name (B16), ErrUnknownPolicy when the factory serves none.
func (s *Service) Policy(ctx context.Context, name string) (PolicyReport, error) {
	cfg := s.Cfg.Current()
	p, ok := cfg.Policies[name]
	if !ok {
		return PolicyReport{}, ErrUnknownPolicy
	}
	m, err := resources.PolicyManifest(name, s.Namespace, p.Spec)
	if err != nil {
		return PolicyReport{}, fmt.Errorf("evidence: policy manifest: %w", err)
	}
	r := PolicyReport{Name: name, Generation: p.Generation, Spec: *p.Spec.DeepCopy(), Manifest: string(m), ManifestPath: "mergepolicy-" + name + ".yaml",
		Meaning: meaning.OfPolicy(name, p.Spec, meaning.RulesOf(cfg))}
	if s.PolicyStatus != nil {
		if st, ok := s.PolicyStatus(ctx, name); ok {
			r.Status = st.Status
		}
	}
	return r, nil
}

// EditURL is GitHub's edit page of repository's file at path on branch.
func EditURL(repository, branch, path string) string {
	return "https://github.com/" + repository + "/edit/" + branch + "/" + path
}

const (
	sourceRepository = "repository"
	sourceCentral    = "central"
)

// classes are, under central authority, a bound repository's bindings with the mode served (B5);
// otherwise the repository file's bindings when it declares any, else the served classes. A binding
// file is read only when it is authoritative (stage 4): under central authority its modes decide
// nothing. Every mode is the served one: a demotion, or a file that gives no authority, holds a
// live binding in shadow. Under repository authority every class is the file's (MP15), even while
// the file read here declares none.
func (s *Service) classes(cfg *config.Config, rc *config.Repository, f *mergepolicy.File) []class {
	agents := []string{SearchLogin(cfg.AgentsLogin)}
	var out []class
	policy := func(c *class) {
		c.resolved, c.served = rc.Classes[c.name]
		if p, ok := cfg.Policies[c.name]; ok {
			if p.Spec.Adopted() {
				c.authors = adopters(p.Spec.Author.Adopt.Logins)
			}
			if m := p.Spec.Monitor; m != nil && m.FollowUpWindow.Duration > 0 {
				c.window = m.FollowUpWindow.Duration
			}
			c.minimum = p.Spec.MinClean(c.name)
		}
	}
	served := func(b config.Binding) string {
		if cl, ok := rc.Classes[b.Name]; ok { // a last resolved class's (B9), or the watch's (stage 4)
			return classMode(cl)
		}
		return b.Mode
	}
	authoritative := cfg.RepositoryAuthoritative(rc)
	if !authoritative && rc.Bindings != nil {
		for _, b := range slices.SortedFunc(slices.Values(rc.Bindings), func(a, b config.Binding) int { return cmp.Compare(a.Name, b.Name) }) {
			c := class{name: b.Name, source: sourceCentral, mode: served(b), written: b.Mode, authors: agents, window: DefaultWindow, manifest: true,
				minimum: config.DefaultMinPromotionEvidence}
			policy(&c)
			out = append(out, c)
		}
		return out
	}
	if f != nil && f.Bound() && authoritative {
		// B5, B15: a binding's mode is promoted in the file; what it adopts and how long its merges
		// are watched are the policy's, as the factory serves it.
		for _, b := range slices.SortedFunc(slices.Values(f.MergePolicies), func(a, b config.Binding) int { return cmp.Compare(a.Name, b.Name) }) {
			c := class{name: b.Name, source: sourceRepository, mode: served(b), written: b.Mode, inFile: true, authors: agents, window: DefaultWindow,
				minimum: config.DefaultMinPromotionEvidence}
			policy(&c)
			out = append(out, c)
		}
		return out
	}
	source := sourceCentral
	if authoritative {
		source = sourceRepository
	}
	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
		cl := rc.Classes[name]
		c := class{name: name, source: source, mode: classMode(cl), authors: agents, window: DefaultWindow, resolved: cl, served: true, minimum: cl.MinClean(name)}
		if slices.Contains(rc.Unchecked, name) {
			c.written = string(mergepolicy.ModeLive)
		}
		if cl.Adopted() {
			c.authors = adopters(cl.Author.Adopt.Logins)
		}
		if cl.Monitor != nil && cl.Monitor.FollowUpWindow.Duration > 0 {
			c.window = cl.Monitor.FollowUpWindow.Duration
		}
		out = append(out, c)
	}
	return out
}

// classMode is a resolved class's mode: live, shadow, else off.
func classMode(cl config.Class) string {
	switch {
	case cl.Live:
		return string(mergepolicy.ModeLive)
	case cl.Shadow:
		return string(mergepolicy.ModeShadow)
	}
	return string(mergepolicy.ModeOff)
}

func adopters(logins []string) []string {
	out := make([]string, 0, len(logins))
	for _, l := range logins {
		out = append(out, SearchLogin(l))
	}
	return out
}

// SearchLogin is a login as GitHub's search names an author: an App's <slug>[bot] is app/<slug>.
func SearchLogin(l string) string {
	if s, ok := strings.CutSuffix(l, "[bot]"); ok {
		return "app/" + s
	}
	return l
}

// followUpBatchSize caps the comma-separated label OR list in one follow-up search so the full
// GitHub search query stays well under 256 characters.
const followUpBatchSize = 6

// followUpCache deduplicates follow-up lookups across classes within one collectAll pass: when each
// merge's last follow-up merged, zero for none, and the follow-ups already read, by number.
type followUpCache struct {
	mu   sync.Mutex
	at   map[int]time.Time
	read map[int]PR
}

// add counts the merged follow-up p, whatever merge it follows.
func (c *followUpCache) add(p PR) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read[p.Number] = p
	for _, n := range numbered(p.Labels, labelFollowUpOf) {
		if p.merged() && p.MergedAt.After(c.at[n]) {
			c.at[n] = p.MergedAt
		}
	}
}

func (c *followUpCache) known(number int) (PR, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.read[number]
	return p, ok
}

func (c *followUpCache) get(n int) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.at[n]
	return at, ok
}

// none marks n read: zero unless add already counted one.
func (c *followUpCache) none(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.at[n]; !ok {
		c.at[n] = time.Time{}
	}
}

func followUpFilter(nums []int) string {
	if len(nums) == 1 {
		return fmt.Sprintf(`label:"factory/follow-up-of:#%d"`, nums[0])
	}
	var b strings.Builder
	b.WriteString("label:")
	for i, n := range nums {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"factory/follow-up-of:#%d"`, n)
	}
	return b.String()
}

// followUps fills cache with when the last merged follow-up of each of nums merged, by one search.
func followUps(ctx context.Context, src Source, nums []int, cache *followUpCache) error {
	prs, err := src.MergedRecords(ctx, followUpFilter(nums))
	if err != nil {
		return err
	}
	for _, p := range prs {
		cache.add(p)
	}
	for _, n := range nums {
		cache.none(n)
	}
	return nil
}

// commentedBy narrows a search to the pull requests the factory commented on, when its login is
// known: the count reads no other, and a busy author's (Renovate's) would overflow the read.
func commentedBy(factory string) string {
	if factory == "" {
		return ""
	}
	return " commenter:" + SearchLogin(factory)
}

// collect reads one class: the pull requests it judged, merged or not, and its own merges.
func collect(ctx context.Context, src Source, c class, reverts []Revert, repo string, drilled bool, l Logins, now, since time.Time, cache *followUpCache,
	known map[string]config.Class, unmerged map[string][]PR) (Evidence, error) {
	var judged []PR
	for _, a := range c.authors {
		prs, err := recordsSince(ctx, src.MergedRecords, func(merged string) string { return "author:" + a + " merged:" + merged + commentedBy(l.Factory) }, since, now)
		if err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
		judged = append(append(judged, prs...), unmerged[a]...)
	}
	if config.Unchecked(c.name, c.resolved) && c.resolved.Prose() {
		// CS4: an audit whose record somebody deleted is found by its label alone.
		label := fmt.Sprintf(`label:"factory/audit:%s" `, c.name)
		merged, err := recordsSince(ctx, src.MergedRecords, func(at string) string { return label + "merged:" + at }, since, now)
		if err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
		closed, err := recordsSince(ctx, src.UnmergedRecords, func(at string) string { return label + "updated:" + at }, since, now)
		if err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
		judged = append(append(judged, merged...), closed...)
	}
	var merges []PR
	for _, label := range []string{labelMerged, labelAutoMerged} {
		prs, err := recordsSince(ctx, src.MergedRecords, func(merged string) string { return fmt.Sprintf(`label:"%s%s" merged:%s`, label, c.name, merged) }, since, now)
		if err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
		merges = append(merges, prs...)
	}
	for _, p := range judged { // no search finds a merge by a label somebody removed: its author's does
		if p.merged() && (p.labelled(labelMerged+c.name) || p.labelled(labelAutoMerged+c.name)) {
			merges = append(merges, p)
		}
	}
	followed := map[int]time.Time{}
	seen := map[int]bool{}
	var unread []int
	for _, p := range merges {
		if _, ok := cache.get(p.Number); !ok && !seen[p.Number] {
			unread = append(unread, p.Number)
		}
		seen[p.Number] = true
	}
	for batch := range slices.Chunk(unread, followUpBatchSize) {
		if err := followUps(ctx, src, batch, cache); err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
	}
	var hiding []int
	for _, p := range merges {
		ns, err := hidden(p, c.name, l.Factory, func(n int) (PR, error) {
			if f, ok := cache.known(n); ok {
				return f, nil
			}
			f, err := src.Record(ctx, n)
			if err == nil {
				cache.add(f)
			}
			return f, err
		})
		if err != nil {
			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
		}
		hiding = append(hiding, ns...)
	}
	for n := range seen {
		if at, _ := cache.get(n); !at.IsZero() {
			followed[n] = at
		}
	}
	if c.resolved.Adopted() {
		l.Bots = c.resolved.Author.Adopt.Logins
	}
	sh := ShadowUnder(judged, reverts, c.name, repo, c.resolved, known, l)
	sh.Unread = append(sh.Unread, hiding...)
	out := Outcomes(merges, reverts, followed, c.name, repo, l, now, c.window)
	if !c.served { // its adopted logins are unknown, so a bot's unjudged merge could be handed over
		out.Silent = nil
	}
	e := Evaluate(sh, out, reverts, repo, c.minimum, drilled, now)
	// CS2: a policy nothing checks, and not prose, would be served in shadow however it is written.
	if config.Unchecked(c.name, c.resolved) && !c.resolved.Prose() {
		e.Blockers, e.Eligible = append(e.Blockers, config.ReasonUnchecked), false
	}
	return e, nil
}

// hidden are the pull requests whose unread label changes or comments may hide a wrong call of class's merge p: p
// itself, and the follow-ups the factory's comments name, each read by followUp. Only a merge the policy
// made alone has one to hide. summarise in scripts/public-record.py says the same.
func hidden(p PR, class, factory string, followUp func(number int) (PR, error)) ([]int, error) {
	alone := p.labelled(labelAutoMerged + class)
	var out []int
	if alone && (p.EventsCut || p.CommentsCut) {
		out = append(out, p.Number)
	}
	for _, later := range NarratedFollowUps(p, factory) {
		f, err := followUp(later)
		if err != nil {
			return nil, err
		}
		if alone && f.merged() && f.EventsCut && !f.labelled(fmt.Sprintf("%s%d", labelFollowUpOf, p.Number)) {
			out = append(out, later)
		}
	}
	return out, nil
}

// recordsSince is every record search holds dated on or after the day since, by the filter
// query(">=since"). A search past the read's bound (ErrTruncated) is read again as two searches of
// disjoint, adjacent day ranges, since..mid and >=mid+1, each split again while it overflows: the
// parts' union is exactly the first search's records, so none is dropped. A single day still
// past the bound is refused with ErrTruncated.
func recordsSince(ctx context.Context, search func(context.Context, string) ([]PR, error), query func(dates string) string, since, now time.Time) ([]PR, error) {
	today := now.UTC().Truncate(24 * time.Hour)
	var read func(from time.Time, to *time.Time) ([]PR, error)
	read = func(from time.Time, to *time.Time) ([]PR, error) {
		dates, last := ">="+from.Format(time.DateOnly), today
		if to != nil {
			dates, last = from.Format(time.DateOnly)+".."+to.Format(time.DateOnly), *to
		}
		prs, err := search(ctx, query(dates))
		days := int(last.Sub(from) / (24 * time.Hour))
		if !errors.Is(err, ErrTruncated) || days < 1 {
			return prs, err
		}
		mid := from.AddDate(0, 0, (days-1)/2)
		lower, err := read(from, &mid)
		if err != nil {
			return nil, err
		}
		next := mid.AddDate(0, 0, 1)
		upper, err := read(next, to)
		if err != nil {
			return nil, err
		}
		return append(lower, upper...), nil
	}
	return read(since.UTC().Truncate(24*time.Hour), nil)
}

// liftCause names ProposeLift's refusal without its text, which could echo the file.
func liftCause(err error) string {
	switch {
	case errors.Is(err, ErrNotLive):
		return "not_live"
	case errors.Is(err, ErrNoClass):
		return "no_class"
	case errors.Is(err, ErrLiftUnsafe):
		return "unsafe"
	case errors.Is(err, ErrInvalidPolicy):
		return "invalid_policy"
	}
	return "other"
}

// changesOnce is a Source that reads each pull request's change once: one read of the evidence.
type changesOnce struct {
	Source
	read sync.Map // by number: func() (string, error)
}

func (s *changesOnce) Change(ctx context.Context, n int) (string, error) {
	f, _ := s.read.LoadOrStore(n, sync.OnceValues(func() (string, error) { return s.Source.Change(ctx, n) }))
	return f.(func() (string, error))()
}
