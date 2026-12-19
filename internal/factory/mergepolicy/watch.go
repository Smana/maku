// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// The reasons a policy fails to load. Unreadable and stale are counted by the gate of a cut-over
// repository (stage 4), the one reader that depends on a fresh policy.
const (
	ReasonInvalid    = "invalid"
	ReasonUnreadable = "unreadable"
	ReasonStale      = "stale"
)

// Why a cut-over repository's policy gives no authority (stage 4, MP13): the gate pauses its
// auto-merge on each.
var (
	ErrUnreadable = errors.New("the repository policy has not been read")
	ErrStale      = errors.New("the repository policy's last read is older than the fence's staleness window")
	ErrInvalid    = errors.New("the repository policy is invalid or declares no class")
)

// Recorder is the part of the factory's metrics Watch writes.
type Recorder interface {
	PolicyLoadError(ctx context.Context, repository, reason string)
	PolicyDivergence(ctx context.Context, repository string, n int)
	ForgetPolicyDivergence(repository string)
	PolicyChange(ctx context.Context, repository, class, change string)
	PolicyDemoted(ctx context.Context, repository, class string, demoted bool)
}

// Demotion is a cut-over repository's relaxed live class held in shadow.
// Hash is the SHA-256 hex digest of the relaxed file; Why names the structural relaxations.
// FirstRead is when this process first read the file it demotes (or seeded the demotion): a
// recognised promotion lifts only a demotion first read close to its decision, so a later
// byte-identical restore of the file is a new hand edit, never covered by an old decision.
type Demotion struct {
	Hash      string
	Why       []string
	FirstRead time.Time
}

type demotedClass struct {
	hash      string
	why       []string
	relaxed   *Resolved // nil when seeded from Repository.status until the relaxed file is observed
	firstRead time.Time
}

// Snapshot is the last file read for a repository, and what it came to: what a decision binds to
// (MP12). Classes holds the resolved classes of a valid file, nil otherwise. HasClasses is true
// when the file declares a policy, in either shape.
type Snapshot struct {
	Hash        string
	HasClasses  bool
	Err         error
	Divergences []string
	Classes     map[string]Resolved
	// Refused are a binding file's bindings that do not resolve (B9, B15): each is absent from
	// Classes, or serves its last resolved class while the process runs.
	Refused map[string]config.BindingRefusal
	Read    time.Time
	// File is the parsed file of a valid snapshot, for the next one's structural comparison.
	File *File
	// cfgHash is the hash of the config the file was evaluated under: the cache key's second half.
	cfgHash string
	// body is the file as read, so Authority can evaluate it again under a newer config.
	body []byte
}

// Watch observes each owned repository's file as the fence reads it. It decides nothing: the gate
// keeps reading the central config, and dual evaluation reads Snapshot beside it.
type Watch struct {
	Cfg     config.Source
	Metrics Recorder
	Log     *slog.Logger
	Now     func() time.Time
	// Stale is how old a cut-over repository's last read may be and still decide (the fence's
	// staleness window); 0 never ages.
	Stale time.Duration
	// OnDemotionChange is called outside the lock when a class is demoted or lifted, so the
	// status writer can persist Repository.status.classes[] promptly.
	OnDemotionChange func()
	// OnConfigState is called outside the lock after each Observe with the policy parse/validation
	// error (nil when valid) and whether a last valid snapshot is serving in shadow (D6b).
	OnConfigState func(ctx context.Context, repository string, err error, fallback bool)

	mu          sync.RWMutex
	state       map[string]Snapshot
	valid       map[string]Snapshot                // each repository's last valid snapshot with classes
	lastBinding map[string]map[string]Resolved     // each repository's bindings' last resolved classes (B9)
	demoted     map[string]map[string]demotedClass // a cut-over repository's relaxed live classes
	evaluations int                                // files parsed and validated, for the cache's test
}

// Observe reads one file. A valid file with no classes has no policy, and a cut-over repository's
// file is compared with nothing: either drops the repository's divergence series, so an alert on
// it clears. A failed read records none: the gauge keeps the last comparison's value, and a
// repository not compared has no series, so 0 is never "nothing to compare". It logs only when the file or
// its result changes: the fence reads every five minutes. The load-error counter counts every
// failed read, so a rate shows it is still bad. A file whose hash is the last read's is not
// evaluated again under the same config (its Hash): a published config re-evaluates it.
func (w *Watch) Observe(ctx context.Context, repository string, body []byte) {
	w.observe(ctx, repository, body, w.now())
}

// observe is Observe of a file read at read.
func (w *Watch) observe(ctx context.Context, repository string, body []byte, read time.Time) {
	cfg := w.Cfg.Current()
	rc := w.listed(cfg, repository)
	if rc == nil {
		return
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	key := strings.ToLower(repository)
	w.mu.RLock()
	prev, seen := w.state[key]
	last := w.lastBinding[key]
	w.mu.RUnlock()
	s := prev
	evaluated := !seen || prev.Hash != hash || prev.cfgHash != cfg.Hash
	if evaluated {
		s = w.evaluate(cfg, rc, hash, body, last)
	}
	s.Read, s.body = read, body
	switch {
	case s.Err != nil:
		w.Metrics.PolicyLoadError(ctx, repository, ReasonInvalid)
	case s.HasClasses && !cfg.RepositoryAuthoritative(rc):
		w.Metrics.PolicyDivergence(ctx, repository, len(s.Divergences))
	default:
		w.Metrics.ForgetPolicyDivergence(repository)
	}
	var (
		changes      []Change
		newlyDemoted []string
		lifted       []string
		hasValid     bool
	)
	w.mu.Lock()
	if w.state == nil {
		w.state = map[string]Snapshot{}
	}
	if w.valid == nil {
		w.valid = map[string]Snapshot{}
	}
	if w.lastBinding == nil {
		w.lastBinding = map[string]map[string]Resolved{}
	}
	if w.demoted == nil {
		w.demoted = map[string]map[string]demotedClass{}
	}
	if cur, ok := w.state[key]; ok && read.Before(cur.Read) {
		w.mu.Unlock()
		return
	}
	w.state[key] = s
	if s.Err == nil && s.HasClasses {
		if cfg.RepositoryAuthoritative(rc) {
			for class, d := range w.demoted[key] {
				nextRes, present := s.Classes[class]
				switch {
				case !present || !nextRes.Class.Live:
					delete(w.demoted[key], class)
					lifted = append(lifted, class)
				case d.relaxed == nil && s.Hash == d.hash:
					res := nextRes
					d.relaxed = &res
					w.demoted[key][class] = d
				}
			}
			// A binding file is compared again under a new config too: a policy edit changes its classes.
			if prior, ok := w.valid[key]; ok && (prior.Hash != s.Hash || (s.File.Bound() && prior.cfgHash != s.cfgHash)) {
				var liftedCmp []string
				changes, newlyDemoted, liftedCmp = w.demote(cfg, rc, key, prior, s)
				lifted = append(lifted, liftedCmp...)
			}
		}
		w.valid[key] = s
		if evaluated && s.File.Bound() {
			w.lastBinding[key] = lastResolved(s, last)
		}
	}
	_, hasValid = w.valid[key]
	w.mu.Unlock()
	if w.OnConfigState != nil {
		w.OnConfigState(ctx, repository, s.Err, s.Err != nil && hasValid)
	}
	for _, c := range changes {
		w.Metrics.PolicyChange(ctx, repository, c.Class, c.Kind)
		if c.Kind == KindRelaxation {
			w.log().Warn("repository merge policy relaxed: the class runs in shadow", "repository", repository,
				"class", c.Class, "hash", s.Hash, "why", c.Why)
		}
	}
	for _, class := range newlyDemoted {
		w.Metrics.PolicyDemoted(ctx, repository, class, true)
	}
	for _, class := range lifted {
		w.Metrics.PolicyDemoted(ctx, repository, class, false)
		w.log().Info("repository merge policy demotion lifted", "repository", repository, "class", class, "hash", s.Hash)
	}
	if (len(newlyDemoted) > 0 || len(lifted) > 0) && w.OnDemotionChange != nil {
		w.OnDemotionChange()
	}
	if !seen || prev.Hash != s.Hash || prev.cfgHash != s.cfgHash {
		w.log().Info("repository merge policy read", "repository", repository, "hash", s.Hash,
			"classes", s.HasClasses, "err", s.Err, "divergences", s.Divergences, "refused", refusedNames(s))
	}
}

// refusedNames are a snapshot's refused bindings, as "name (Reason)", in file order.
func refusedNames(s Snapshot) []string {
	if s.File == nil {
		return nil
	}
	var out []string
	for _, b := range s.File.MergePolicies {
		if r, ok := s.Refused[b.Name]; ok {
			out = append(out, b.Name+" ("+r.Reason+")")
		}
	}
	return out
}

// lastResolved is each evaluated binding's last resolved class after s: the one resolved now, else
// the one kept before. A disabled binding or one the file no longer names keeps none.
func lastResolved(s Snapshot, last map[string]Resolved) map[string]Resolved {
	out := map[string]Resolved{}
	for _, b := range s.File.MergePolicies {
		if config.Disabled(b.Mode) {
			continue
		}
		if _, refused := s.Refused[b.Name]; !refused {
			out[b.Name] = s.Classes[b.Name]
		} else if r, ok := last[b.Name]; ok {
			out[b.Name] = r
		}
	}
	return out
}

// evaluate parses, validates, resolves and compares one file. A binding that does not resolve
// serves last's class at the written mode or stricter, checked again under cfg and rc's merge:
// never for a missing policy, an ambiguous adoption, or a disabled binding.
func (w *Watch) evaluate(cfg *config.Config, rc *config.Repository, hash string, body []byte, last map[string]Resolved) Snapshot {
	w.mu.Lock()
	w.evaluations++
	w.mu.Unlock()
	s := Snapshot{Hash: hash, cfgHash: cfg.Hash}
	f, err := Parse(body)
	var rep Report
	if err == nil {
		s.HasClasses = f.Declares()
		rep, err = ValidateFile(f, rc, cfg)
	}
	s.Err = err
	if err != nil || !s.HasClasses {
		return s
	}
	s.File = f
	if !cfg.RepositoryAuthoritative(rc) { // a cut-over repository has no central classes to compare with
		s.Divergences = Compare(rc, f, cfg)
	}
	s.Classes, s.Refused = rep.Classes, rep.BindingErrors
	for _, b := range f.MergePolicies {
		refusal, refused := s.Refused[b.Name]
		prior, ok := last[b.Name]
		if config.Disabled(b.Mode) || !refused || !ok || refusal.Reason == config.ReasonAmbiguousAdoption ||
			refusal.Reason == v1alpha1.ReasonMissingRef {
			continue
		}
		served := map[string]config.Class{}
		for name, r := range s.Classes {
			served[name] = r.Class
		}
		if config.AmbiguousWithAny(prior.Class, served) {
			continue
		}
		limited, modeOK := config.LimitMode(prior.Class, b.Mode)
		if !modeOK {
			continue
		}
		if cl, again := config.Recheck(b.Name, limited, policyContext(cfg, rc), rc.Merge); again == nil {
			r := resolvedOf(cl)
			r.PolicyGeneration = prior.PolicyGeneration
			s.Classes[b.Name] = r
		}
	}
	return s
}

func (w *Watch) now() time.Time {
	if w.Now == nil {
		return time.Now()
	}
	return w.Now()
}

// Snapshot is the last read of repository.
func (w *Watch) Snapshot(repository string) (Snapshot, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	s, ok := w.state[strings.ToLower(repository)]
	return s, ok
}

// SeedValid restores a repository's last valid policy snapshot from its persisted blob at startup
// so a restart while the current file is invalid still evaluates the old bindings in shadow only (D6b).
func (w *Watch) SeedValid(_ context.Context, repository string, body []byte) {
	if len(body) == 0 || w.Cfg == nil {
		return
	}
	cfg := w.Cfg.Current()
	rc := w.listed(cfg, repository)
	if rc == nil {
		return
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	s := w.evaluate(cfg, rc, hash, body, nil)
	if s.Err != nil || !s.HasClasses {
		return
	}
	s.body = body
	key := strings.ToLower(repository)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.valid == nil {
		w.valid = map[string]Snapshot{}
	}
	if _, exists := w.valid[key]; !exists {
		w.valid[key] = s
	}
}

// SeedDemotions restores persisted demotions (class -> relaxed file SHA-256 hash) from
// Repository.status.classes[] at startup so a restart does not silently lift a demotion.
func (w *Watch) SeedDemotions(ctx context.Context, repository string, demoted map[string]string) {
	if len(demoted) == 0 {
		return
	}
	key := strings.ToLower(repository)
	var seeded []string
	w.mu.Lock()
	if w.demoted == nil {
		w.demoted = map[string]map[string]demotedClass{}
	}
	if w.demoted[key] == nil {
		w.demoted[key] = map[string]demotedClass{}
	}
	for class, hash := range demoted {
		if class == "" || hash == "" {
			continue
		}
		if _, exists := w.demoted[key][class]; exists {
			continue
		}
		w.demoted[key][class] = demotedClass{hash: hash, firstRead: w.now()}
		seeded = append(seeded, class)
	}
	w.mu.Unlock()
	if w.Metrics != nil {
		for _, class := range seeded {
			w.Metrics.PolicyDemoted(ctx, repository, class, true)
		}
	}
}

// Demotions returns a snapshot of the classes currently demoted for repository.
func (w *Watch) Demotions(repository string) map[string]Demotion {
	w.mu.RLock()
	defer w.mu.RUnlock()
	m := w.demoted[strings.ToLower(repository)]
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]Demotion, len(m))
	for class, d := range m {
		out[class] = Demotion{Hash: d.hash, Why: slices.Clone(d.why), FirstRead: d.firstRead}
	}
	return out
}

// LiftDemotion lifts class's demotion when, and only when, the class the current read resolves
// hashes to want (RP10): the promotion's recognizer calls it once the merge is verified. A
// demotion seeded from status (no relaxed class yet) compares against the current read too, and
// waits while there is none. It returns whether a demotion was lifted; it does nothing when the
// class is not demoted. The tightening lift (demote) and the "no longer live" lift (observe)
// are unchanged: each ends in the same delete, and the first one wins.
func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string) bool {
	if want == "" {
		return false
	}
	key := strings.ToLower(repository)
	w.mu.Lock()
	_, demoted := w.demoted[key][class]
	s, read := w.state[key]
	r, resolved := s.Classes[class]
	ok := demoted && read && s.Err == nil && resolved && Digest(r) == want
	if ok {
		delete(w.demoted[key], class)
	}
	w.mu.Unlock()
	if !ok {
		return false
	}
	if w.Metrics != nil {
		w.Metrics.PolicyDemoted(ctx, repository, class, false)
	}
	w.log().Info("repository merge policy demotion lifted", "repository", repository, "class", class, "hash", s.Hash)
	if w.OnDemotionChange != nil {
		w.OnDemotionChange()
	}
	return true
}

// demote compares a cut-over repository's new valid file with its last (MP8), under w.mu: a
// relaxation of a class the new file declares live runs that class in shadow until a promotion PR
// or a file whose hash differs and tightens the relaxed class lifts it. It returns the changes
// that are not unchanged, plus the classes newly demoted or lifted. A comparison that fails is a
// relaxation of every live class: uncertainty fails toward shadow.
func (w *Watch) demote(cfg *config.Config, rc *config.Repository, key string, last, next Snapshot) (out []Change, newlyDemoted, lifted []string) {
	var changes []Change
	var err error
	if last.File.Bound() || next.File.Bound() {
		changes = StructuralResolved(last.Classes, next.Classes) // each under the config it was read under
	} else {
		changes, err = Structural(last.File, next.File, rc, cfg)
	}
	if err != nil {
		changes = nil
		for name := range next.Classes {
			changes = append(changes, Change{Class: name, Kind: KindRelaxation, Why: []string{err.Error()}})
		}
	}
	for _, c := range changes {
		if c.Kind == KindUnchanged {
			continue
		}
		out = append(out, c)
		switch {
		case c.Kind == KindRelaxation && next.Classes[c.Class].Class.Live:
			if w.demoted[key] == nil {
				w.demoted[key] = map[string]demotedClass{}
			}
			res := next.Classes[c.Class]
			first := next.Read
			if d, ok := w.demoted[key][c.Class]; ok && d.hash == next.Hash && !d.firstRead.IsZero() {
				first = d.firstRead // the same file demoted again (a config re-comparison): first read then
			}
			w.demoted[key][c.Class] = demotedClass{hash: next.Hash, why: slices.Clone(c.Why), relaxed: &res, firstRead: first}
			newlyDemoted = append(newlyDemoted, c.Class)
		case c.Kind == KindTightening:
			if d, ok := w.demoted[key][c.Class]; ok && next.Hash != d.hash {
				nextRes, exists := next.Classes[c.Class]
				if !exists || !nextRes.Class.Live || d.relaxed == nil || resolvedChange(*d.relaxed, nextRes).Kind == KindTightening {
					delete(w.demoted[key], c.Class)
					lifted = append(lifted, c.Class)
				}
			}
		}
	}
	return out, newlyDemoted, lifted
}

// Authority is a cut-over repository's policy as the gate decides on it (stage 4): its current
// snapshot, fresh within Stale, valid and declaring classes, with each relaxed class in shadow.
// Anything else is an error the gate pauses on (MP13): ErrUnreadable, ErrStale or ErrInvalid.
//
// A snapshot evaluated under another config than the current one is evaluated again first, as the
// fence read it: a published config (a MergePolicy edit, the guardrails) reaches the decision at
// once, not at the next read. One that still cannot be evaluated under it is ErrStale.
func (w *Watch) Authority(repository string) (Snapshot, error) { return w.authority(repository, true) }

// authority is Authority; current false skips the config check, for Classes: its readers decide
// no merge, and evaluating from there would recurse (observe lists the repositories, which reads
// Classes through the class source).
func (w *Watch) authority(repository string, current bool) (Snapshot, error) {
	key := strings.ToLower(repository)
	var cfg *config.Config
	if current {
		cfg = w.Cfg.Current()
		w.mu.RLock()
		s, ok := w.state[key]
		w.mu.RUnlock()
		if ok && s.cfgHash != cfg.Hash {
			w.observe(context.Background(), repository, s.body, s.Read)
		}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	s, ok := w.state[key]
	switch {
	case !ok:
		return Snapshot{}, ErrUnreadable
	case current && s.cfgHash != cfg.Hash:
		return s, ErrStale
	case w.Stale > 0 && w.now().Sub(s.Read) >= w.Stale:
		return s, ErrStale
	case s.Err != nil || !s.HasClasses:
		return s, ErrInvalid
	}
	s.Classes = w.shadowed(s.Classes, w.demoted[key], false)
	return s, nil
}

// Classes are a cut-over repository's classes for every reader but the gate's decision
// (config.SetClassSource): the last valid file's, with relaxed classes in shadow, and every live
// class in shadow while the current file gives no authority, so nothing merges on it.
func (w *Watch) Classes(repository string) (map[string]config.Class, bool) {
	_, authErr := w.authority(repository, false)
	key := strings.ToLower(repository)
	w.mu.RLock()
	defer w.mu.RUnlock()
	s, ok := w.valid[key]
	if !ok {
		return nil, false
	}
	out := map[string]config.Class{}
	for name, r := range w.shadowed(s.Classes, w.demoted[key], authErr != nil) {
		out[name] = r.Class
	}
	return out, true
}

// shadowed is classes with each demoted class, or every class when all is set, live no more:
// a live class runs in shadow, every variant of it.
func (w *Watch) shadowed(classes map[string]Resolved, demoted map[string]demotedClass, all bool) map[string]Resolved {
	if !all && len(demoted) == 0 {
		return classes
	}
	out := make(map[string]Resolved, len(classes))
	for name, r := range classes {
		if _, d := demoted[name]; all || d {
			r = r.inShadow()
		}
		out[name] = r
	}
	return out
}

func (w *Watch) listed(cfg *config.Config, repository string) *config.Repository {
	for _, r := range cfg.Repos() {
		if strings.EqualFold(r.Name, repository) {
			return &r
		}
	}
	return nil
}

func (w *Watch) log() *slog.Logger {
	if w.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return w.Log
}
