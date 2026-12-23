// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/statuswriter"
)

const (
	recognizeEvery = 5 * time.Minute // the fence period
	// settle is how long after a merge the watcher's read may still be the file before it: past it,
	// a served class that is not the proposed one changed on the default branch.
	settle = 10 * time.Minute
	// orphanAfter is how long an intent may wait for its pull request (RP12).
	orphanAfter = time.Hour
	// clockSkew is how far the factory's clock, which stamps EvidenceAt, may run ahead of GitHub's,
	// which stamps MergedAt: evidence counts as read after a merge only past it.
	clockSkew = 30 * time.Second
	// undecidedAfter is how long a merge may wait for a decision before each pass says so at warn.
	undecidedAfter = time.Hour
	// liftSettle is how long after a recognised decision a replica's demotion may have been first
	// read and still be lifted by it: it covers followers reading the merged file after the leader
	// decides (one or two fence periods). A demotion first read later is a later edit of the
	// default branch, even one that restores the recognised file byte for byte: it stays demoted.
	liftSettle = 15 * time.Minute
)

// The comments a changed promotion gets, once (RP8): the intent's head and class, never the pull
// request's text.
const (
	openChanged   = "This pull request changed after maku opened it at `%s`. Merging it will not promote `%s`: the policy will run in shadow. Close it and promote again."
	mergedChanged = "This pull request did not merge the change maku proposed at `%s`: `%s` was not promoted and runs in shadow. Promote it again."
)

// LiftWatch is the watcher's side of recognition (RP10).
type LiftWatch interface {
	Served(repository, class string) (mergepolicy.Served, bool)
	Demotions(repository string) map[string]mergepolicy.Demotion
	LiftDemotion(ctx context.Context, repository, class, want string) bool
}

var _ LiftWatch = (*mergepolicy.Watch)(nil)

// EvidenceReads asks for a repository's evidence as read at or after since, in the background;
// evidence.Service.ReadSince.
type EvidenceReads interface {
	ReadSince(ctx context.Context, repository string, since time.Time) bool
}

var _ EvidenceReads = (*evidence.Service)(nil)

// PRForge reads a promotion pull request, the policy file at its merge commit, and comments on
// it, as the factory App.
type PRForge interface {
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
	Comment(ctx context.Context, number int, body string) error
}

var _ PRForge = (*forge.GitHub)(nil)

// errNoConnection is an intent left for a later pass because its repository has no factory
// connection: RecognizeOnce says so once per pass, as a count.
var errNoConnection = errors.New("the repository has no factory connection")

// errAwaitsEvidence is a merge left for a later pass until evidence read after it: RecognizeOnce
// remembers its repository, so the read's completion kicks a pass (EvidenceRead).
var errAwaitsEvidence = errors.New("the merge awaits an evidence read after it")

// verdict is what a pass writes on an intent and counts.
type verdict struct {
	State, Reason, LiftedHash, Outcome string
}

// Recognizer lifts a demotion once a promotion pull request the factory opened merged as it was
// opened, by a maintainer, with no veto since (RP1, RP2, RP6, RP8). Nothing is read from the pull
// request's title, body, branch name, labels or trailers. It runs on every replica: only the
// leader reads GitHub, moves an intent's state, comments and counts, and every replica lifts its
// own demotion of the file the leader recognised (LiftedHash), because each replica's watcher
// demotes on its own read.
type Recognizer struct {
	Cfg     config.Source
	Intents Intents
	Watch   LiftWatch
	Reports Reports
	// Evidence is asked for a read when the report's evidence predates a merge; nil waits for the
	// next scheduled read.
	Evidence EvidenceReads
	// Forge is the repository's factory App connection; false leaves its intents for a later pass.
	Forge   func(repository string) (PRForge, bool)
	Metrics Recorder
	Log     *slog.Logger
	Now     func() time.Time
	// Leader reports whether this replica leads; nil leads.
	Leader func() bool
	// Every is the pass period; recognizeEvery when zero.
	Every time.Duration

	kick chan struct{}
	once sync.Once

	mu sync.Mutex
	// awaiting are the lower-cased repositories whose merges wait on an evidence read: added as a
	// pass finds one, so a read completing before the pass ends still kicks, and reset to that
	// pass's own at its end.
	awaiting map[string]bool
	// lifted are the recognised decisions (liftKey) this replica has lifted for: each lifts at most
	// once here. Pruned each pass to the recognised intents on status.
	lifted map[string]bool
	// pass are the liftKeys of the recognised intents the running pass met; lifted keeps only these.
	pass map[string]bool
}

func (r *Recognizer) init() { r.once.Do(func() { r.kick = make(chan struct{}, 1) }) }

// Kick asks for a pass soon; kicks coalesce. The watcher kicks it on each demotion change.
func (r *Recognizer) Kick() {
	r.init()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// EvidenceRead hears of a good evidence read of repository (evidence.Service.OnRead): it kicks a
// pass when the last pass left a merge of repository waiting on one, and does nothing otherwise.
// It never blocks.
func (r *Recognizer) EvidenceRead(repository string) {
	r.mu.Lock()
	waits := r.awaiting[strings.ToLower(repository)]
	r.mu.Unlock()
	if waits {
		r.Kick()
	}
}

// await records at once that repository's merge waits on an evidence read, before the read is
// asked for: a read that completes before the pass ends still finds it.
func (r *Recognizer) await(repository string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.awaiting == nil {
		r.awaiting = map[string]bool{}
	}
	r.awaiting[strings.ToLower(repository)] = true
}

// NeedLeaderElection is false: every replica re-applies recognised lifts, and RecognizeOnce does
// the leader's part only where Leader says so.
func (*Recognizer) NeedLeaderElection() bool { return false }

// Start runs a pass at once, then every period and on each kick, until ctx ends.
func (r *Recognizer) Start(ctx context.Context) error {
	r.init()
	every := r.Every
	if every <= 0 {
		every = recognizeEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := r.RecognizeOnce(ctx); err != nil {
			r.log().Warn("repository merge policy promotions: pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case <-r.kick:
		}
	}
}

// RecognizeOnce is one pass over every Repository's intents, for the repositories whose own file
// holds the classes (RP9). An intent that fails is retried by the next pass; the others go on.
func (r *Recognizer) RecognizeOnce(ctx context.Context) error {
	all, err := r.Intents.AllPromotions(ctx)
	if err != nil {
		return fmt.Errorf("read promotion intents: %w", err)
	}
	cfg := r.Cfg.Current()
	leader := r.Leader == nil || r.Leader()
	var errs []error
	unconnected := map[string]bool{}
	waiting := map[string]bool{}
	r.mu.Lock()
	r.pass = map[string]bool{}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.awaiting = waiting
		for k := range r.lifted { // forget the lifts of intents gone or no longer recognised
			if !r.pass[k] {
				delete(r.lifted, k)
			}
		}
		r.pass = nil
		r.mu.Unlock()
	}()
	for repository, intents := range all {
		if repository == "" {
			continue // RepositoryFor would answer a one-entry list's repository
		}
		rc := cfg.RepositoryFor(repository)
		if rc == nil || !cfg.RepositoryAuthoritative(rc) {
			continue
		}
		for _, in := range intents {
			switch {
			case in.State == factoryv1.PromotionRecognized:
				r.reapply(ctx, rc.Name, in)
			case in.State == factoryv1.PromotionOpen && leader:
				switch err := r.recognize(ctx, rc, in); {
				case errors.Is(err, errNoConnection):
					unconnected[rc.Name] = true
				case errors.Is(err, errAwaitsEvidence):
					waiting[strings.ToLower(rc.Name)] = true
				case err != nil:
					errs = append(errs, err)
				}
			}
		}
	}
	if len(unconnected) > 0 {
		r.log().Warn("repository merge policy promotions: no factory connection, intents left open", "repositories", len(unconnected))
	}
	return errors.Join(errs...)
}

// reapply lifts this replica's demotion of the very file a recognised promotion lifted, and of no
// other: a later relaxation is another file, and LiftDemotion still checks want. A demotion made on
// this process's first file is lifted on want alone: a replica started since the merge may have read
// a later file first. It lifts only a demotion first read no later than liftSettle after the
// decision: the intent stays on status, and a file restored to the same bytes later (a tighten, then
// a revert) is a new hand edit no earlier decision covers. An intent with no decision time lifts
// nothing.
//
// It also lifts at most once per decision on this replica: once it has lifted for one, a later
// demotion of the same file, even inside the window, is a later edit and stays demoted.
func (r *Recognizer) reapply(ctx context.Context, repository string, in factoryv1.PromotionIntent) {
	if in.LiftedHash == "" || in.DecidedAt == nil || in.DecidedAt.IsZero() {
		return
	}
	key := liftKey(repository, in)
	r.mu.Lock()
	if r.pass != nil {
		r.pass[key] = true
	}
	done := r.lifted[key]
	r.mu.Unlock()
	if done {
		return
	}
	d, ok := r.Watch.Demotions(repository)[in.Class]
	if !ok || (d.Hash != in.LiftedHash && !d.FirstFile) || d.FirstRead.After(in.DecidedAt.Add(liftSettle)) {
		return
	}
	if !r.Watch.LiftDemotion(ctx, repository, in.Class, in.Want) {
		return
	}
	r.mu.Lock()
	if r.lifted == nil {
		r.lifted = map[string]bool{}
	}
	r.lifted[key] = true
	r.mu.Unlock()
}

// liftKey names one recognised decision: the repository, the class and the decision time in whole
// seconds, as Repository.status keeps it.
func liftKey(repository string, in factoryv1.PromotionIntent) string {
	return strings.ToLower(repository) + "\x00" + in.Class + "\x00" + strconv.FormatInt(in.DecidedAt.Unix(), 10)
}

// recognize moves one open intent (RP2, RP6, RP8, RP12); a state it cannot settle yet it leaves.
func (r *Recognizer) recognize(ctx context.Context, rc *config.Repository, in factoryv1.PromotionIntent) error {
	repository := rc.Name
	if in.PullRequest == 0 {
		if r.now().Sub(in.OpenedAt.Time) < orphanAfter {
			return nil
		}
		dropped, err := r.drop(ctx, repository, in)
		if err != nil || !dropped {
			return err
		}
		r.log().Info("repository merge policy promotion dropped: no pull request", "repository", repository, "class", in.Class, "head", in.Head)
		return nil
	}
	if r.Forge == nil {
		return errNoConnection
	}
	f, ok := r.Forge(repository)
	if !ok {
		return errNoConnection
	}
	pr, err := f.PullRequest(ctx, in.PullRequest)
	if err != nil {
		return fmt.Errorf("read %s#%d: %w", repository, in.PullRequest, err)
	}
	switch pr.State {
	case "CLOSED":
		if dropped, err := r.drop(ctx, repository, in); err != nil || !dropped {
			return err
		}
		r.count(ctx, repository, in, OutcomeClosed, pr)
		return nil
	case "OPEN":
		if pr.HeadSHA != in.Head {
			return r.changed(ctx, f, repository, in, pr, openChanged)
		}
		return nil
	case "MERGED":
	default:
		return nil
	}
	var stuck string // why this pass leaves a verified merge undecided, a code for warnUndecided
	defer func() { r.warnUndecided(repository, in, pr, stuck) }()
	// RP2.2-RP2.4: the commit the factory wrote, authored by the writer App, from this repository.
	if pr.CrossRepository || pr.HeadSHA != in.Head || in.OpenedBy == "" || !forge.SameLogin(pr.Author, in.OpenedBy) {
		return r.changed(ctx, f, repository, in, pr, mergedChanged)
	}
	rep, err := r.Reports.Report(ctx, repository)
	if err != nil || rep.DefaultBranch == "" {
		r.count(ctx, repository, in, OutcomeUnreadable, pr) // RP6: retried next pass, never lifted
		stuck = OutcomeUnreadable
		return nil
	}
	if pr.BaseRef != rep.DefaultBranch {
		return r.changed(ctx, f, repository, in, pr, mergedChanged)
	}
	if pr.MergedBy == "" || !rc.IsMaintainer(pr.MergedBy) { // RP2.5
		_, _, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionVetoed, Reason: OutcomeMergedByOther, Outcome: OutcomeMergedByOther}, pr)
		return err
	}
	ev, ok := classEvidence(rep, in.Class)
	if !ok {
		r.count(ctx, repository, in, OutcomeUnreadable, pr)
		stuck = OutcomeUnreadable
		return nil
	}
	// A veto that landed between open and merge is in no evidence read before the merge: decide
	// nothing on it, ask for a read, and come back (RP6).
	// A merge GitHub gives no time waits for the next pass: no evidence read can settle it, so it is
	// not awaited and no read is asked for.
	if pr.MergedAt.IsZero() {
		r.log().Debug("repository merge policy promotion waits for the merge's time", "repository", repository,
			"class", in.Class, "pr", in.PullRequest, "head", in.Head)
		return nil
	}
	if rep.EvidenceAt.Before(pr.MergedAt.Add(clockSkew)) {
		r.await(repository)
		if r.Evidence != nil {
			r.Evidence.ReadSince(ctx, repository, pr.MergedAt.Add(clockSkew))
		}
		r.log().Debug("repository merge policy promotion waits for evidence read after the merge", "repository", repository,
			"class", in.Class, "pr", in.PullRequest, "head", in.Head)
		stuck = "awaits_evidence"
		return errAwaitsEvidence
	}
	if veto := vetoOf(ev, in.Threshold); veto != "" { // RP6: the vetoes again, not the count
		_, _, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionVetoed, Reason: veto, Outcome: OutcomeVetoed}, pr)
		return err
	}
	if len(ev.Unread) > 0 { // it may hide a veto: neither lifted nor refused until it can be read
		r.count(ctx, repository, in, OutcomeUnreadable, pr)
		stuck = OutcomeUnreadable
		return nil
	}
	// RP2.6: the class as the watcher serves it hashes to want. Decided on reads alone: nothing is
	// lifted before recognized is written, so a lost or failed write leaves the demotion in place
	// and the next pass decides again with the same hash.
	served, ok := r.Watch.Served(repository, in.Class)
	if !ok {
		stuck = "class_unresolved"
		return nil // no valid read resolves the class yet
	}
	var lifted string
	switch {
	case served.Digest == in.Want && served.Live:
		if lifted, stuck, err = r.demotedFile(ctx, f, repository, in, pr, served.Demoted); lifted == "" {
			return err // decide nothing: the next pass reads it again
		}
	case served.Digest != in.Want && served.Read.After(pr.MergedAt.Add(settle)):
		_, _, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionClassChanged, Outcome: OutcomeClassChanged}, pr)
		return err
	default:
		stuck = "not_read_yet"
		return nil // the watcher has not read the merged file yet
	}
	stored, wrote, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionRecognized, LiftedHash: lifted, Outcome: OutcomeRecognized}, pr)
	if err != nil || !wrote {
		return err
	}
	r.reapply(ctx, repository, stored) // the lift every replica makes, the leader's first, on the intent as written
	return nil
}

// demotedFile is the SHA-256 of the file whose demotion a verified promotion lifts on every replica,
// or "" and why it is not known yet. It is the file this replica demoted when it saw the policy file
// change. One that serves the class live already, or started since the merge, names what the others
// demoted: the relaxed file a lift was opened against, or the file a raise's merge produced, which a
// later commit may have moved on from.
func (r *Recognizer) demotedFile(ctx context.Context, f PRForge, repository string, in factoryv1.PromotionIntent, pr forge.PR, demoted bool) (hash, stuck string, err error) {
	if demoted {
		d, ok := r.Watch.Demotions(repository)[in.Class]
		if !ok {
			return "", "", nil // lifted between the two reads: the next pass reads the class served
		}
		if !d.FirstFile {
			return d.Hash, "", nil
		}
	}
	if in.Kind == factoryv1.PromotionKindLift {
		if !isSHA256(in.DemotedHash) {
			return "", "no_demoted_file", nil // nothing a follower could lift
		}
		return in.DemotedHash, "", nil
	}
	hash, err = mergedFile(ctx, f, pr)
	if err != nil || hash == "" {
		return "", "merged_file_unread", err
	}
	return hash, "", nil
}

// warnUndecided says at warn that a verified merge is still undecided more than undecidedAfter
// after GitHub merged it, once per pass, with a reason code: an intent that never settles (an
// invalid file never resolves the class) would otherwise wait silently. Ids and codes only.
func (r *Recognizer) warnUndecided(repository string, in factoryv1.PromotionIntent, pr forge.PR, reason string) {
	if reason == "" || pr.MergedAt.IsZero() || r.now().Sub(pr.MergedAt) <= undecidedAfter {
		return
	}
	r.log().Warn("repository merge policy promotion merged but undecided", "repository", repository, "class", in.Class,
		"pr", in.PullRequest, "head", in.Head, "reason", reason)
}

// isSHA256 is whether h reads as a SHA-256 in lower-case hex, as a policy file's hash is written.
func isSHA256(h string) bool {
	if len(h) != sha256.Size*2 {
		return false
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// mergedFile is the SHA-256 of the policy file at pr's merge commit, "" when GitHub names no merge
// commit or holds no policy file there.
func mergedFile(ctx context.Context, f PRForge, pr forge.PR) (string, error) {
	if pr.MergeCommitSHA == "" {
		return "", nil
	}
	_, raw, _, found, err := policyFile(ctx, f, pr.MergeCommitSHA)
	if err != nil {
		return "", fmt.Errorf("read the policy file at the merge commit %s: %w", short(pr.MergeCommitSHA), err)
	}
	if !found {
		return "", nil
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:]), nil
}

// changed marks in changed and says so once on the pull request (RP8): the state is written first,
// so a later pass never comments again, and a pass that lost the write comments not at all.
func (r *Recognizer) changed(ctx context.Context, f PRForge, repository string, in factoryv1.PromotionIntent, pr forge.PR, words string) error {
	_, wrote, err := r.finish(ctx, repository, in, verdict{State: factoryv1.PromotionChanged, Outcome: OutcomeChanged}, pr)
	if err != nil || !wrote {
		return err
	}
	if err := f.Comment(ctx, in.PullRequest, fmt.Sprintf(words, short(in.Head), in.Class)); err != nil {
		return fmt.Errorf("comment on %s#%d: %w", repository, in.PullRequest, err)
	}
	return nil
}

// drop removes read, the intent as this pass read it, only while the stored intent is still read
// (same state, head and pull request): a resume that recorded a pull request meanwhile keeps it. An
// object deleted meanwhile took the intent with it.
func (r *Recognizer) drop(ctx context.Context, repository string, read factoryv1.PromotionIntent) (bool, error) {
	dropped, err := r.Intents.DropPromotionIf(ctx, repository, read.Class, func(old *factoryv1.PromotionIntent) bool {
		return sameIntent(old, read)
	})
	if errors.Is(err, statuswriter.ErrNoRepositoryObject) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("drop the promotion of %s in %s: %w", read.Class, repository, err)
	}
	if !dropped {
		r.log().Debug("repository merge policy promotion moved on during the pass", "repository", repository, "class", read.Class,
			"pr", read.PullRequest, "head", read.Head)
	}
	return dropped, nil
}

// sameIntent is whether old, the stored intent, is still read as this pass read it.
func sameIntent(old *factoryv1.PromotionIntent, read factoryv1.PromotionIntent) bool {
	return old != nil && old.State == read.State && old.Head == read.Head && old.PullRequest == read.PullRequest
}

// finish moves read, the intent as this pass read it, to v, and counts v.Outcome once; it returns
// the intent it wrote, or would have written, and whether it wrote. The write
// is a compare-and-set: it holds only while the stored intent is still read (same state, head and
// pull request), so an intent a newer request or another writer moved on is never overwritten, and
// nothing is counted. An object deleted meanwhile took the intent with it. A failed write is
// retried by the next pass.
func (r *Recognizer) finish(ctx context.Context, repository string, read factoryv1.PromotionIntent, v verdict, pr forge.PR) (factoryv1.PromotionIntent, bool, error) {
	next := read
	next.State, next.Reason, next.LiftedHash = v.State, v.Reason, v.LiftedHash
	// reapply's window starts at the decision; whole seconds, as the status round trip keeps it, so
	// the intent this pass returns and the one later passes read name the same decision.
	next.DecidedAt = &metav1.Time{Time: r.now().UTC().Truncate(time.Second)}
	wrote, err := r.Intents.PutPromotionIf(ctx, repository, next, func(old *factoryv1.PromotionIntent) bool {
		return sameIntent(old, read)
	})
	if errors.Is(err, statuswriter.ErrNoRepositoryObject) {
		return next, false, nil
	}
	if err != nil {
		return next, false, fmt.Errorf("record the promotion of %s in %s: %w", read.Class, repository, err)
	}
	if !wrote {
		r.log().Debug("repository merge policy promotion moved on during the pass", "repository", repository, "class", read.Class,
			"pr", read.PullRequest, "head", read.Head)
		return next, false, nil
	}
	r.count(ctx, repository, next, v.Outcome, pr)
	return next, true, nil
}

// count counts outcome and logs it: ids, logins and codes only, never pull request text.
func (r *Recognizer) count(ctx context.Context, repository string, in factoryv1.PromotionIntent, outcome string, pr forge.PR) {
	if r.Metrics != nil {
		r.Metrics.PolicyPromotion(ctx, repository, in.Class, outcome)
	}
	if outcome == OutcomeRecognized {
		r.log().Info("repository merge policy promotion recognized", "repository", repository, "class", in.Class,
			"pr", in.PullRequest, "head", in.Head, "merged_by", pr.MergedBy, "lifted_hash", in.LiftedHash)
		return
	}
	r.log().Info("repository merge policy promotion not recognized", "repository", repository, "class", in.Class,
		"pr", in.PullRequest, "head", in.Head, "outcome", outcome, "reason", in.Reason)
}

// classEvidence is class's evidence in rep; false while it is unread.
func classEvidence(rep evidence.Report, class string) (evidence.Evidence, bool) {
	if rep.EvidenceAt == nil {
		return evidence.Evidence{}, false
	}
	for _, c := range rep.Classes {
		if c.Class == class && c.Evidence != nil {
			return *c.Evidence, true
		}
	}
	return evidence.Evidence{}, false
}

// vetoOf is the veto e carries (RP6), "" when none: a wrong call that took the count below the
// threshold the promotion was opened at, a drill not passed. A count below it with no wrong call
// is none: records age out of the lookback.
func vetoOf(e evidence.Evidence, threshold int) string {
	switch {
	case e.Wrong != nil && e.Clean < cmp.Or(threshold, e.Minimum):
		return evidence.BlockBadOutcome
	case e.Drill != evidence.DrillPassed || slices.Contains(e.Blockers, evidence.BlockNoDrill):
		return evidence.BlockNoDrill
	}
	return ""
}

func (r *Recognizer) now() time.Time {
	if r.Now == nil {
		return time.Now()
	}
	return r.Now()
}

func (r *Recognizer) log() *slog.Logger {
	if r.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return r.Log
}
