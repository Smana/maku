// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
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
	// FirstFile is a demotion made on the first valid file this process read: its Hash may be of a
	// later file than the one a promotion merged before the process started.
	FirstFile bool
}

type demotedClass struct {
	hash      string
	why       []string
	firstRead time.Time
	firstFile bool
}

// proof is why a class may be served live: the class last served live, which a later version may
// tighten and never relax, or, for a promotion recorded before this process started, the Digest of
// the one version it took live. The zero proof covers nothing.
type proof struct {
	class  *Resolved
	digest string
}

// covers is whether next may be served live under p, and why not.
func (p proof) covers(next Resolved) (bool, []string) {
	switch {
	case p.class != nil:
		c := resolvedChange(*p.class, next)
		return c.Kind != KindRelaxation, c.Why
	case p.digest != "":
		return p.digest == Digest(next), []string{"not the version its promotion took live"}
	}
	return false, []string{"never served live: promote it"}
}

// same is whether p and q prove the same version.
func (p proof) same(q proof) bool {
	if p.class == nil || q.class == nil {
		return p == q
	}
	return resolvedChange(*p.class, *q.class).Kind == KindUnchanged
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
//
// It owns the proofs a repository's own file is served live over (EP7), and drops one for three
// reasons only: a valid file no longer binds the class live, as when the file is gone; a promotion
// recorded before this process started does not cover the version read; or the platform's own
// classes, which replace every proof while they decide. A read that failed, a file that does not
// parse, a binding that does not resolve and a repository not served say nothing about a proof, and
// keep it.
type Watch struct {
	Cfg     config.Source
	Metrics Recorder
	Log     *slog.Logger
	Now     func() time.Time
	// Stale is how old a cut-over repository's last read may be and still decide (the fence's
	// staleness window); 0 never ages.
	Stale time.Duration
	// OnDemotionChange is called outside the lock when a class is demoted or lifted, or when the
	// version it was last served live in changes, so the status writer can persist
	// Repository.status.classes[] promptly: a restart before that brings the older proof back.
	OnDemotionChange func()
	// OnConfigState is called outside the lock after each Observe with the policy parse/validation
	// error (nil when valid) and whether a last valid snapshot is serving in shadow (D6b).
	OnConfigState func(ctx context.Context, repository string, err error, fallback bool)

	mu          sync.RWMutex
	state       map[string]Snapshot
	valid       map[string]Snapshot                // each repository's last valid snapshot with classes
	lastBinding map[string]map[string]Resolved     // each repository's bindings' last resolved classes (B9)
	demoted     map[string]map[string]demotedClass // a cut-over repository's live classes held in shadow
	live        map[string]map[string]proof        // each repository's classes last served live
	settled     map[string]Snapshot                // the last read that settled each repository's proofs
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
		reproved     []string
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
	if w.live == nil {
		w.live = map[string]map[string]proof{}
	}
	if w.settled == nil {
		w.settled = map[string]Snapshot{}
	}
	if cur, ok := w.state[key]; ok && read.Before(cur.Read) {
		w.mu.Unlock()
		return
	}
	w.state[key] = s
	proofs := maps.Clone(w.live[key])
	switch {
	case !cfg.RepositoryAuthoritative(rc):
		// Whatever the file says: the platform's own classes are the proof a move to the file starts from.
		lifted = w.reprove(key, liveOf(rc.Classes))
		w.settled[key] = Snapshot{}
	case s.Err != nil: // it says nothing of what was proven
	case !s.HasClasses:
		lifted = w.reprove(key, map[string]proof{}) // every binding is gone
		w.settled[key] = s
	default:
		// The file is compared again under a new config too: a policy edit changes its classes.
		prior, ok := w.valid[key]
		if ok && (prior.Hash != s.Hash || prior.cfgHash != s.cfgHash) {
			changes = slices.DeleteFunc(StructuralResolved(prior.Classes, s.Classes), func(c Change) bool { return c.Kind == KindUnchanged })
		}
		_, read := w.settled[key] // a seeded file was never read here
		newlyDemoted, lifted = w.prove(key, s, changes, !read)
		w.settled[key] = s
	}
	reproved = changedProofs(proofs, w.live[key])
	if s.Err == nil && s.HasClasses {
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
	}
	w.announce(ctx, repository, s.Hash, newlyDemoted, lifted, reproved)
	if !seen || prev.Hash != s.Hash || prev.cfgHash != s.cfgHash {
		w.log().Info("repository merge policy read", "repository", repository, "hash", s.Hash,
			"classes", s.HasClasses, "err", s.Err, "divergences", s.Divergences, "refused", refusedNames(s))
	}
}

// ObserveAbsent observes that repository has no policy file: one that declares nothing, so what its
// own policies were proved by goes, and their demotions with it. It is for GitHub's answer that the
// file is gone, never for a read that failed, which says nothing.
func (w *Watch) ObserveAbsent(ctx context.Context, repository string) {
	cfg := w.Cfg.Current()
	rc := w.listed(cfg, repository)
	if rc == nil {
		return
	}
	next := map[string]proof{}
	if !cfg.RepositoryAuthoritative(rc) {
		next = liveOf(rc.Classes) // as observe: the platform's own classes are the proof while they decide
	}
	key := strings.ToLower(repository)
	w.mu.Lock()
	if w.live == nil {
		w.live = map[string]map[string]proof{}
	}
	if w.settled == nil {
		w.settled = map[string]Snapshot{}
	}
	prev, seen := w.state[key]
	delete(w.state, key) // the last file read decides nothing any more
	reproved := changedProofs(w.live[key], next)
	lifted := w.reprove(key, next)
	w.settled[key] = Snapshot{}
	w.mu.Unlock()
	w.Metrics.ForgetPolicyDivergence(repository)
	w.announce(ctx, repository, prev.Hash, nil, lifted, reproved)
	if seen {
		w.log().Info("repository merge policy file gone", "repository", repository, "hash", prev.Hash)
	}
}

// announce counts and logs the classes a read demoted and lifted, and has the status written when it
// changed one of them or what a class was last served live in (reproved). hash is the file's.
func (w *Watch) announce(ctx context.Context, repository, hash string, newlyDemoted, lifted, reproved []string) {
	for _, class := range newlyDemoted {
		w.Metrics.PolicyDemoted(ctx, repository, class, true)
		w.log().Warn("repository merge policy relaxed: the class runs in shadow", "repository", repository,
			"class", class, "hash", hash, "why", w.Demotions(repository)[class].Why)
	}
	for _, class := range lifted {
		w.Metrics.PolicyDemoted(ctx, repository, class, false)
		w.log().Info("repository merge policy demotion lifted", "repository", repository, "class", class, "hash", hash)
	}
	w.warnUnkept(repository, reproved)
	if len(newlyDemoted)+len(lifted)+len(reproved) > 0 && w.OnDemotionChange != nil {
		w.OnDemotionChange()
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
			refusal.Reason == config.ReasonUnchecked || // already served, in shadow (CS2)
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

// SeedLive restores, at startup, the classes repository's status says were last served live, and
// the Digest of each version a recorded promotion took live where the status names no class: what
// the first read is compared with. A class with neither is served live only once promoted.
func (w *Watch) SeedLive(repository string, served map[string]config.Class, promoted map[string]string) {
	proofs := liveOf(served)
	for class, digest := range promoted {
		if _, ok := proofs[class]; !ok && digest != "" {
			proofs[class] = proof{digest: digest}
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.live == nil {
		w.live = map[string]map[string]proof{}
	}
	w.live[strings.ToLower(repository)] = proofs
}

// Settled is the last read of this process that settled what repository's policies are proved by:
// its valid file, or an empty snapshot while it has none or the platform's own classes decide.
// False until there is one: Repository.status then says more than this process knows.
func (w *Watch) Settled(repository string) (Snapshot, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	s, ok := w.settled[strings.ToLower(repository)]
	return s, ok
}

// LastLive are repository's classes as last served live, a demoted one's included: what
// Repository.status keeps for the next start.
func (w *Watch) LastLive(repository string) map[string]config.Class {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := map[string]config.Class{}
	for name, p := range w.live[strings.ToLower(repository)] {
		if p.class != nil {
			out[name] = p.class.Class
		}
	}
	return out
}

// liveOf are the proofs of classes, the live ones.
func liveOf(classes map[string]config.Class) map[string]proof {
	out := map[string]proof{}
	for name, cl := range classes {
		if cl.Live {
			r := resolvedOf(cl)
			out[name] = proof{class: &r}
		}
	}
	return out
}

// changedProofs are the classes next proves in another version than old, or old no longer.
func changedProofs(old, next map[string]proof) []string {
	names := map[string]bool{}
	for name, p := range next {
		if q, ok := old[name]; !ok || !p.same(q) {
			names[name] = true
		}
	}
	for name := range old {
		if _, ok := next[name]; !ok {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// warnUnkept says which of classes, just served live, Repository.status has no room for.
func (w *Watch) warnUnkept(repository string, classes []string) {
	if len(classes) == 0 {
		return
	}
	live := w.LastLive(repository)
	for _, class := range classes {
		if cl, ok := live[class]; ok && ClassJSON(cl) == "" {
			w.log().Warn("repository merge policy too long for Repository.status: a restart serves it live only as its promotion took it",
				"repository", repository, "class", class, "max_bytes", maxClassJSON)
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
		out[class] = Demotion{Hash: d.hash, Why: slices.Clone(d.why), FirstRead: d.firstRead, FirstFile: d.firstFile}
	}
	return out
}

// LiftDemotion lifts class's demotion when, and only when, the class the current read resolves
// hashes to want (RP10): the promotion's recognizer calls it once the merge is verified. A
// demotion seeded from status (no relaxed class yet) compares against the current read too, and
// waits while there is none. It returns whether a demotion was lifted; it does nothing when the
// class is not demoted. The class it lifts becomes the one last served live.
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
		w.live[key][class] = proof{class: &r} // a demoted class was read, so prove made the map
	}
	w.mu.Unlock()
	if !ok {
		return false
	}
	if w.Metrics != nil {
		w.Metrics.PolicyDemoted(ctx, repository, class, false)
	}
	w.log().Info("repository merge policy demotion lifted", "repository", repository, "class", class, "hash", s.Hash)
	w.warnUnkept(repository, []string{class})
	if w.OnDemotionChange != nil {
		w.OnDemotionChange()
	}
	return true
}

// reprove makes proofs all that covers key's classes, under w.mu, and returns the demotions it
// lifts: every one, since the file no longer declares what they hold in shadow, or no longer decides.
func (w *Watch) reprove(key string, proofs map[string]proof) (lifted []string) {
	lifted = slices.Sorted(maps.Keys(w.demoted[key]))
	delete(w.demoted, key)
	w.live[key] = proofs
	return lifted
}

// prove decides, under w.mu, which of the classes next writes live are served live: those the
// class last served live covers (it is the same version or a tighter one). Any other runs in shadow
// until such a version, or a promotion, lifts it, whatever the edits between and whether this
// process read them. A class next no longer writes live loses its demotion and its proof, so
// raising it again by hand proves nothing. One it writes live that does not resolve is served by
// nothing, and keeps both: a MergePolicy deleted and created again is no edit of the file. changes
// are next's from the previous file; firstFile is whether next is the first valid file this process
// read.
func (w *Watch) prove(key string, next Snapshot, changes []Change, firstFile bool) (newlyDemoted, lifted []string) {
	if w.live[key] == nil {
		w.live[key] = map[string]proof{}
	}
	if w.demoted[key] == nil {
		w.demoted[key] = map[string]demotedClass{}
	}
	proofs, demoted := w.live[key], w.demoted[key]
	written := map[string]bool{} // the classes next writes live
	for _, b := range next.File.MergePolicies {
		if b.Mode == config.ModeLive {
			written[b.Name] = true
		}
	}
	for class := range demoted {
		if !written[class] {
			delete(demoted, class)
			lifted = append(lifted, class)
		}
	}
	for class := range proofs {
		if !written[class] {
			delete(proofs, class)
		}
	}
	for _, class := range slices.Sorted(maps.Keys(written)) {
		r, p := next.Classes[class], proofs[class]
		if !r.Class.Live && p != (proof{}) {
			continue // it does not resolve: its proof waits for a version to cover
		}
		d, held := demoted[class]
		covered, why := p.covers(r)
		if covered {
			proofs[class] = proof{class: &r}
			if held {
				delete(demoted, class)
				lifted = append(lifted, class)
			}
			continue
		}
		if p.class == nil {
			delete(proofs, class) // a recorded promotion covers its version on the first read only
		}
		i := slices.IndexFunc(changes, func(c Change) bool { return c.Class == class && c.Kind == KindRelaxation })
		if held && i < 0 {
			continue // demoted already, and this file relaxes nothing more
		}
		if i >= 0 && p.class == nil {
			why = changes[i].Why // what this edit did, rather than that no version was ever live
		}
		at, first := next.Read, firstFile
		if held && d.hash == next.Hash && !d.firstRead.IsZero() {
			at, first = d.firstRead, d.firstFile // the same file demoted again (a config re-comparison): first read then
		}
		demoted[class] = demotedClass{hash: next.Hash, why: slices.Clone(why), firstRead: at, firstFile: first}
		newlyDemoted = append(newlyDemoted, class)
	}
	return newlyDemoted, lifted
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
