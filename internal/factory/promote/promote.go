// SPDX-License-Identifier: Apache-2.0

// Package promote opens policy-promotion pull requests and rollback drills, and recognises the merge of a repository-held promotion. It never merges one.
package promote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/statuswriter"
)

// Git is the repository connection needed for a promotion, status check, or drill.
type Git interface {
	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
	CreateBranch(ctx context.Context, branch, base string) error
	UpdateFile(ctx context.Context, path, branch, message string, content []byte, blob string) error
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranch(ctx context.Context, branch string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

// PolicyGit is the GitOps repository's connection: a central promotion is cut at one commit and
// looks for the policy's open pull request, never a closed one.
type PolicyGit interface {
	Git
	ResolveRef(ctx context.Context, ref string) (string, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	OpenPullRequests(ctx context.Context) ([]forge.PRSummary, error)
}

// Reverter is the merger's side of a drill: it opens the revert and labels it. A revert creates a
// branch and a commit, which needs contents: write; with a separate merger App the factory App holds
// contents: read only, so a drill through the factory App always failed (R16: reverts are merge-side
// calls, made with the merger's key, as the reconciler's own reverts are).
type Reverter interface {
	RevertPR(ctx context.Context, of forge.RevertOf) (forge.Revert, error)
	AddLabels(ctx context.Context, number int, labels ...string) error
	LabelHistory(ctx context.Context, number int, label string) ([]forge.LabelEvent, error)
	RemoveLabel(ctx context.Context, number int, label string) error
}

// ErrReasonNotPosted is a wrong call that stands and whose reason could not be said on it.
var ErrReasonNotPosted = errors.New("the wrong call's reason was not posted")

// Commenter posts a wrong call's reason once.
type Commenter interface {
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	Comment(ctx context.Context, number int, body string) error
}

// RepoGit is a repository's write connection for a promotion on its own policy file: the writer
// App, the merger when connected, else the factory App (RP2.4).
type RepoGit interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	DefaultBranchHead(ctx context.Context) (string, error)
	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	CommitFile(ctx context.Context, path, branch, message string, content []byte, blob string) (string, error)
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ RepoGit = (*forge.GitHub)(nil)

// PolicyWatch is the fence read a repository-held promotion is decided on (RP5): the snapshot the
// gate serves, its demotions, and the digest of a proposed class.
type PolicyWatch interface {
	Snapshot(repository string) (mergepolicy.Snapshot, bool)
	Demotions(repository string) map[string]mergepolicy.Demotion
	DigestOf(repository string, body []byte, class string) (string, error)
}

// Intents keeps promotion intents on Repository.status (RP11); the bool of Promotions is false
// when no Repository object names the repository. PutPromotionIf and DropPromotionIf are
// compare-and-sets: ok decides on the class's stored intent as the write reads it, and the bool
// says whether it wrote.
type Intents interface {
	Promotions(ctx context.Context, repository string) ([]factoryv1.PromotionIntent, bool, error)
	AllPromotions(ctx context.Context) (map[string][]factoryv1.PromotionIntent, error)
	PutPromotionIf(ctx context.Context, repository string, p factoryv1.PromotionIntent, ok func(old *factoryv1.PromotionIntent) bool) (bool, error)
	DropPromotionIf(ctx context.Context, repository, class string, ok func(old *factoryv1.PromotionIntent) bool) (bool, error)
}

var _ Intents = (*statuswriter.Writer)(nil)

// Recorder counts a repository-held promotion's outcomes.
type Recorder interface {
	PolicyPromotion(ctx context.Context, repository, class, outcome string)
}

// A repository-held promotion's refusals (RP5, RP12, RP13), each a distinct reason on
// POST /v1/policy/promote. ErrNotEligible is the central path's too, carried by a
// *NotEligibleError. ErrPromotionSuperseded refuses a request another request or the recognizer
// overtook: an open intent recorded first, the stored intent moved on, or a pull request, read back
// or recorded, that is closed or not on the intent's head; an open intent's pull request that is
// open on its head is answered, never refused.
var (
	ErrNotEligible         = errors.New("promotion is not eligible")
	ErrNotPromotable       = errors.New("the policy is neither in shadow nor demoted in the repository's file")
	ErrPolicyMoving        = errors.New("the policy file is not the one the factory last read")
	ErrNoWriteConnection   = errors.New("the repository has no connection that can write")
	ErrPromotionBranch     = errors.New("a promotion branch of that name is left on the repository")
	ErrNoRepositoryObject  = errors.New("no Repository object records the repository's promotions")
	ErrRequesterTooLong    = errors.New("the requester's principal is longer than a promotion intent keeps")
	ErrPromotionSuperseded = errors.New("another request or the recognizer moved the promotion on while this one opened it")
	// ErrEvidencePending is a class whose evidence (or proposal) is not read yet: retry once it is.
	ErrEvidencePending = errors.New("promotion evidence is pending")
)

// maxRequestedBy is PromotionIntent.requestedBy's MaxLength, which counts characters, not bytes.
const maxRequestedBy = 64

// NotEligibleError is ErrNotEligible with the evidence's blockers, in evidence's order: the codes
// evidence.Block* name, at most one each.
type NotEligibleError struct {
	Blockers []string
	// Refusal is why the factory would refuse the binding live (evidence.BlockLiveRefused).
	Refusal string
}

func (e *NotEligibleError) Error() string {
	if e.Refusal != "" {
		return ErrNotEligible.Error() + ": " + e.Refusal
	}
	return ErrNotEligible.Error()
}

// Unwrap is ErrNotEligible, so callers keep matching the sentinel.
func (e *NotEligibleError) Unwrap() error { return ErrNotEligible }

// The outcomes of a repository-held promotion: the metric's closed label values.
const (
	OutcomeOpened        = "opened"
	OutcomeRecognized    = "recognized"
	OutcomeChanged       = "changed"
	OutcomeClassChanged  = "class_changed"
	OutcomeVetoed        = "vetoed"
	OutcomeMergedByOther = "merged_by_other"
	OutcomeClosed        = "closed"
	OutcomeUnreadable    = "unreadable"
)

// Drill's refusals, each a distinct reason on POST /v1/policy/drill.
var (
	ErrUnknownRepository = errors.New("the repository is not served by this factory")
	ErrNoConnection      = errors.New("the repository has no factory connection")
	ErrNoMerger          = errors.New("the repository has no merger connection")
	ErrNotMerged         = errors.New("a rollback drill needs a merged pull request")
)

// Reports is the repository's current evidence report.
type Reports interface {
	Report(ctx context.Context, repository string) (evidence.Report, error)
}

// Service opens promotions from the served config and evidence.
type Service struct {
	Cfg     config.Source
	Reports Reports
	Git     func(repository string) (PolicyGit, bool)
	// Merger is the repository's merger connection, which opens and labels a drill's revert.
	Merger func(repository string) (Reverter, bool)
	// Comments is the repository's factory App connection, whose login a wrong call's reason must
	// carry to be found again.
	Comments func(repository string) (Commenter, bool)
	// CanWrite reports whether a GitHub login may write repository: whose factory/wrong counts.
	CanWrite func(ctx context.Context, repository, login string) (bool, error)
	// Watch, Intents and Writer serve a repository-held class (classAuthority: repository): the
	// fence read it is decided on (RP5), where its intent is kept (RP11), and the repository's
	// write connection with the login it writes as (RP2.4). Metrics counts opened; Now stamps
	// the intent.
	Watch   PolicyWatch
	Intents Intents
	Writer  func(repository string) (RepoGit, string, bool)
	Metrics Recorder
	Now     func() time.Time
	// Evidence, when set, is asked for a fresh evidence read when a promotion is refused because
	// the evidence was read against an older file, so a retry soon after can be decided.
	Evidence EvidenceReads
}

// Result is a promotion PR, or the command to open it when gitops is not configured. Kind and Head
// are a repository-held promotion's: raise or lift, and the commit maku recognises.
type Result struct {
	Proposal       evidence.Proposal `json:"proposal"`
	Command        string            `json:"command,omitempty"`
	PullRequest    int               `json:"pullRequest,omitempty"`
	PullRequestURL string            `json:"pullRequestURL,omitempty"`
	Branch         string            `json:"branch,omitempty"`
	Kind           string            `json:"kind,omitempty"`
	Head           string            `json:"head,omitempty"`
}

// Status is the PR and served-mode facts that close a promotion record; Intent is a repository-held
// promotion's state, when its intent is for this pull request.
type Status struct {
	PullRequestState string `json:"pullRequestState"`
	ServedMode       string `json:"servedMode"`
	Intent           string `json:"intent,omitempty"`
}

func (s *Service) currentClass(ctx context.Context, repository, class string) (*config.Config, evidence.ClassReport, evidence.Report, error) {
	cfg := s.Cfg.Current()
	rep, err := s.Reports.Report(ctx, repository)
	if err != nil {
		return nil, evidence.ClassReport{}, evidence.Report{}, err
	}
	for _, c := range rep.Classes {
		if c.Class == class {
			return cfg, c, rep, nil
		}
	}
	return nil, evidence.ClassReport{}, evidence.Report{}, errors.New("no such policy")
}

func (s *Service) class(ctx context.Context, repository, class string) (*config.Config, evidence.ClassReport, evidence.Report, error) {
	cfg, c, rep, err := s.currentClass(ctx, repository, class)
	if err != nil {
		return nil, evidence.ClassReport{}, evidence.Report{}, err
	}
	if c.Proposal == nil || c.Evidence == nil || rep.EvidenceAt == nil {
		return nil, evidence.ClassReport{}, evidence.Report{}, ErrEvidencePending
	}
	return cfg, c, rep, nil
}

// openCentral creates the one-line promotion PR on the GitOps repository, or returns the policy's
// open one, or the command to open it when gitops is not configured. A closed one is over: the next
// request opens another.
func (s *Service) openCentral(ctx context.Context, repository, class string, minimum int) (Result, error) {
	cfg, c, rep, err := s.class(ctx, repository, class)
	if err != nil {
		return Result{}, err
	}
	minimum, err = thresholdOf(minimum, c, rep)
	if err != nil {
		return Result{}, err
	}
	if err := notEligible(*c.Evidence, minimum); err != nil {
		return Result{}, err
	}
	if len(cfg.GitOps) == 0 {
		return Result{Proposal: *c.Proposal, Command: fmt.Sprintf("gh pr create --repo %s --base main --head %s --title %s --body %s",
			shellQuote(repository), shellQuote(branchName(repository, class)), shellQuote(titleFor(repository, class)),
			shellQuote(bodyFor(cfg, repository, class, c, rep, *c.Proposal, nil)))}, nil
	}
	var target factoryv1.GitOps
	if err := json.Unmarshal(cfg.GitOps, &target); err != nil {
		return Result{}, fmt.Errorf("factory gitops: %w", err)
	}
	if s.Git == nil {
		return Result{}, errors.New("the GitOps repository has no factory connection")
	}
	git, ok := s.Git(target.Repository)
	if !ok {
		return Result{}, errors.New("the GitOps repository has no factory connection")
	}
	base := target.Branch
	if base == "" {
		base = "main"
	}
	sha, err := git.ResolveRef(ctx, base)
	if err != nil {
		return Result{}, fmt.Errorf("read the GitOps branch: %w", err)
	}
	raw, blob, found, err := git.BranchFile(ctx, target.Path, sha)
	if err != nil {
		return Result{}, fmt.Errorf("read GitOps manifest: %w", err)
	}
	if !found {
		return Result{}, errors.New("the GitOps manifest does not exist")
	}
	updated, line, err := proposalFor(raw, repository, class)
	if err != nil {
		return Result{}, err
	}
	branch := branchName(repository, class) + "-" + short(sha)
	result := Result{Proposal: evidence.Proposal{Path: target.Path, File: string(updated), Line: line}, Branch: branch}
	open, err := git.OpenPullRequests(ctx)
	if err != nil {
		return Result{}, err
	}
	for _, p := range open {
		if p.BaseRef == base && !p.CrossRepository && promotes(p.HeadRef, repository, class) {
			result.PullRequest, result.PullRequestURL, result.Branch = p.Number, p.URL, p.HeadRef
			return result, nil
		}
	}
	err = git.CreateBranchAt(ctx, branch, sha)
	if errors.Is(err, forge.ErrBranchExists) { // a closed promotion's, or a call cut short: its pull request shows a person all it holds
		raw, blob, _, err = git.BranchFile(ctx, target.Path, branch)
	}
	if err != nil {
		return Result{}, err
	}
	message := titleFor(repository, class)
	if raw != string(updated) {
		if err := git.UpdateFile(ctx, target.Path, branch, message, updated, blob); err != nil {
			return Result{}, err
		}
	}
	pr, err := git.CreatePR(ctx, base, branch, message, bodyFor(cfg, repository, class, c, rep, *c.Proposal, nil), false)
	if err != nil {
		return Result{}, err
	}
	result.PullRequest, result.PullRequestURL = pr.Number, pr.URL
	return result, nil
}

// Request is a promotion request as the factory API forwards it.
type Request struct {
	Repository, Class string
	// Minimum is the threshold the broker checked: an approved exception's, or 0 for the class's own.
	Minimum int
	// RequestedBy is the maintainer's principal, kept on a repository-held promotion's intent.
	RequestedBy string
}

// Open is OpenFor with no requester, as the central path's callers ask it.
func (s *Service) Open(ctx context.Context, repository, class string, minimum int) (Result, error) {
	return s.OpenFor(ctx, Request{Repository: repository, Class: class, Minimum: minimum})
}

// OpenFor opens req's promotion: on the repository itself when its own file holds the classes
// (classAuthority: repository, RP9), else the central path's GitOps pull request or command.
func (s *Service) OpenFor(ctx context.Context, req Request) (Result, error) {
	cfg := s.Cfg.Current()
	if rc := cfg.RepositoryFor(req.Repository); rc != nil && cfg.RepositoryAuthoritative(rc) {
		return s.openInRepository(ctx, cfg, rc, req)
	}
	return s.openCentral(ctx, req.Repository, req.Class, req.Minimum)
}

// openInRepository opens a repository-held class's promotion on the repository itself (RP5,
// RP11-RP13): the branch and commit, then the intent, then the pull request, so every failure
// leaves the class in shadow (RP12). It never answers a command: a pull request a person opens is
// never recognised.
func (s *Service) openInRepository(ctx context.Context, cfg *config.Config, rc *config.Repository, req Request) (Result, error) {
	if utf8.RuneCountInString(req.RequestedBy) > maxRequestedBy {
		return Result{}, ErrRequesterTooLong // the intent keeps the whole principal or refuses it
	}
	_, c, rep, err := s.currentClass(ctx, rc.Name, req.Class)
	if err != nil {
		return Result{}, err
	}
	if c.Evidence == nil || rep.EvidenceAt == nil {
		return Result{}, ErrEvidencePending
	}
	threshold, err := thresholdOf(req.Minimum, c, rep)
	if err != nil {
		return Result{}, err
	}
	if err := notEligible(*c.Evidence, threshold); err != nil {
		return Result{}, err
	}
	kind := factoryv1.PromotionKindRaise
	switch {
	case c.Reason == "relaxed":
		kind = factoryv1.PromotionKindLift // RP7: served live as written, after a verified merge
	case c.Mode != config.ModeShadow:
		return Result{}, ErrNotPromotable
	}
	if s.Writer == nil {
		return Result{}, ErrNoWriteConnection
	}
	git, login, ok := s.Writer(rc.Name)
	if !ok {
		return Result{}, ErrNoWriteConnection
	}
	if s.Intents == nil {
		return Result{}, ErrNoRepositoryObject
	}
	intents, found, err := s.Intents.Promotions(ctx, rc.Name)
	if err != nil {
		return Result{}, fmt.Errorf("read promotion intents: %w", err)
	}
	if !found {
		return Result{}, ErrNoRepositoryObject
	}
	info, err := git.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the repository: %w", err)
	}
	base := info.DefaultBranch
	if base == "" {
		return Result{}, errors.New("the repository names no default branch")
	}
	if prior, ok := intentFor(intents, req.Class); ok && prior.State == factoryv1.PromotionOpen {
		return s.resume(ctx, cfg, git, rc, base, c, rep, prior)
	}
	if s.Watch == nil {
		return Result{}, ErrPolicyMoving
	}
	sha, err := git.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the default branch: %w", err)
	}
	path, raw, blob, exists, err := policyFile(ctx, git, sha)
	if err != nil {
		return Result{}, fmt.Errorf("read the policy file: %w", err)
	}
	snap, read := s.Watch.Snapshot(rc.Name)
	sum := sha256.Sum256([]byte(raw))
	if !exists || !read || snap.Err != nil || snap.Hash != hex.EncodeToString(sum[:]) {
		return Result{}, ErrPolicyMoving // RP5: decide on the very file the gate serves
	}
	if rep.EvidenceFileHash != snap.Hash { // and on evidence read against it
		if s.Evidence != nil {
			s.Evidence.ReadSince(ctx, rc.Name, s.now()) // so a retry soon after is decided
		}
		return Result{}, ErrPolicyMoving
	}
	held, err := s.heldFor(rc.Name, req.Class, kind)
	if err != nil {
		return Result{}, err
	}
	var out []byte
	var line int
	if kind == factoryv1.PromotionKindLift {
		out, line, err = evidence.ProposeLift([]byte(raw), req.Class, held.hash)
	} else {
		out, line, err = evidence.Propose([]byte(raw), req.Class)
	}
	switch {
	case errors.Is(err, evidence.ErrNotShadow), errors.Is(err, evidence.ErrNotLive), errors.Is(err, evidence.ErrNoClass), errors.Is(err, evidence.ErrLiftUnsafe):
		return Result{}, ErrNotPromotable
	case err != nil:
		return Result{}, fmt.Errorf("propose %s: %w", req.Class, err)
	}
	want, err := s.Watch.DigestOf(rc.Name, out, req.Class)
	if err != nil {
		return Result{}, fmt.Errorf("resolve the proposed %s: %w", req.Class, err)
	}
	branch := repositoryBranch(req.Class, sha)
	if err := git.CreateBranchAt(ctx, branch, sha); errors.Is(err, forge.ErrBranchExists) {
		return Result{}, ErrPromotionBranch // RP13: a leftover branch is never reused
	} else if err != nil {
		return Result{}, fmt.Errorf("create %s: %w", branch, err)
	}
	head, err := git.CommitFile(ctx, path, branch, titleFor(rc.Name, req.Class), out, blob)
	if err != nil {
		return Result{}, fmt.Errorf("commit the promotion: %w", err)
	}
	in := factoryv1.PromotionIntent{Class: req.Class, Kind: kind, DemotedHash: held.hash, Branch: branch, Head: head, Want: want, OpenedBy: login,
		RequestedBy: req.RequestedBy, Threshold: threshold, OpenedAt: metav1.NewTime(s.now()), State: factoryv1.PromotionOpen}
	if err := s.recordIntent(ctx, rc.Name, in); err != nil {
		return Result{}, err
	}
	held.head = head
	return s.openPR(ctx, cfg, git, rc, base, c, rep, in, evidence.Proposal{Path: path, Line: line, File: string(out)}, held)
}

// recordIntent writes in, a fresh open intent, unless the class's stored intent is open: a compare-
// and-set, so of two opens that race, the first to record wins and the other is refused
// (ErrPromotionSuperseded), its branch and commit left behind as any failure before the intent leaves
// them (RP12, RP13). An object that vanished since Promotions read it is no_repository_object.
func (s *Service) recordIntent(ctx context.Context, repository string, in factoryv1.PromotionIntent) error {
	wrote, err := s.Intents.PutPromotionIf(ctx, repository, in, func(old *factoryv1.PromotionIntent) bool {
		return old == nil || old.State != factoryv1.PromotionOpen
	})
	if err := intentErr(err, "record the promotion intent"); err != nil {
		return err
	}
	if !wrote {
		return ErrPromotionSuperseded
	}
	return nil
}

// intentErr is an intent write's error as promote refuses it: the object's absence is
// no_repository_object, anything else is wrapped with what the write was for.
func intentErr(err error, what string) error {
	if errors.Is(err, statuswriter.ErrNoRepositoryObject) {
		return ErrNoRepositoryObject
	}
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// openPR opens in's pull request and records its number on the intent; an earlier call's lost
// answer is read back (forge.ErrPRExists), and kept only while it is open on the intent's head.
// The number is recorded, and opened counted, only through a compare-and-set on the stored intent:
// still open, on the same head, with no pull request. Another request that recorded this pull
// request meanwhile answers it uncounted; an intent the recognizer or a newer request moved on
// refuses.
func (s *Service) openPR(ctx context.Context, cfg *config.Config, git RepoGit, rc *config.Repository, base string,
	c evidence.ClassReport, rep evidence.Report, in factoryv1.PromotionIntent, p evidence.Proposal, held *heldPR) (Result, error) {
	pr, err := git.CreatePR(ctx, base, in.Branch, titleFor(rc.Name, in.Class), bodyFor(cfg, rc.Name, in.Class, c, rep, p, held), false)
	if errors.Is(err, forge.ErrPRExists) {
		n, ferr := git.PullRequestForBranchInto(ctx, in.Branch, base)
		switch {
		case ferr != nil:
			return Result{}, fmt.Errorf("find the promotion pull request: %w", ferr)
		case n > 0:
			if pr, err = git.PullRequest(ctx, n); err == nil && (pr.State != "OPEN" || pr.HeadSHA != in.Head) {
				return Result{}, ErrPromotionSuperseded // RP13: a pushed-to or closed branch PR is never adopted
			}
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("open the promotion pull request: %w", err)
	}
	in.PullRequest = pr.Number
	var stored *factoryv1.PromotionIntent // the intent as the write's last attempt read it
	wrote, err := s.Intents.PutPromotionIf(ctx, rc.Name, in, func(old *factoryv1.PromotionIntent) bool {
		stored = old
		return old != nil && old.State == factoryv1.PromotionOpen && old.Head == in.Head && old.PullRequest == 0
	})
	if err := intentErr(err, "record the promotion pull request"); err != nil {
		return Result{}, err
	}
	if !wrote {
		if stored != nil && stored.State == factoryv1.PromotionOpen && stored.Head == in.Head && stored.PullRequest == pr.Number {
			return resultOf(*stored, pr, p), nil // another request recorded and counted it
		}
		return Result{}, ErrPromotionSuperseded
	}
	if s.Metrics != nil {
		s.Metrics.PolicyPromotion(ctx, rc.Name, in.Class, OutcomeOpened)
	}
	return resultOf(in, pr, p), nil
}

// resume answers a request while the class's intent is open (RP13): its pull request while it is
// open on the intent's head, the pull request a cut-short call never opened, else
// ErrPromotionSuperseded.
func (s *Service) resume(ctx context.Context, cfg *config.Config, git RepoGit, rc *config.Repository, base string,
	c evidence.ClassReport, rep evidence.Report, in factoryv1.PromotionIntent) (Result, error) {
	p := committedProposal(ctx, git, in.Class, in.Head, rep.FilePath)
	held, err := s.heldFor(rc.Name, in.Class, in.Kind)
	if err != nil || held.hash != in.DemotedHash {
		held = &heldPR{kind: in.Kind} // the demotion moved on: the body names no other relaxation
	}
	held.head = in.Head
	if in.PullRequest == 0 {
		return s.openPR(ctx, cfg, git, rc, base, c, rep, in, p, held)
	}
	pr, err := git.PullRequest(ctx, in.PullRequest)
	if err != nil {
		return Result{}, fmt.Errorf("read #%d: %w", in.PullRequest, err)
	}
	if pr.State == "OPEN" && pr.HeadSHA == in.Head {
		return resultOf(in, pr, p), nil
	}
	return Result{}, ErrPromotionSuperseded // closed or pushed to: the recognizer moves the intent on
}

// policyFile is the repository's policy file at one commit, under the name it has there: a
// promotion edits that name, and a merge is read under it, whichever side of a move they fall on.
func policyFile(ctx context.Context, git interface {
	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
}, ref string) (path, text, blob string, found bool, err error) {
	type file struct{ text, blob string }
	path, f, found, err := repopath.Read(repopath.File, func(p string) (file, bool, error) {
		text, blob, found, err := git.BranchFile(ctx, p, ref)
		return file{text, blob}, found, err
	})
	return path, f.text, f.blob, found, err
}

// committedProposal is the one-line change as the commit maku wrote reads it: the file at head and
// the line of class's mode in it, or servedAs, the name the default branch has, and no line when
// that file cannot be read: never the report's line, which is the base's.
func committedProposal(ctx context.Context, git RepoGit, class, head, servedAs string) evidence.Proposal {
	path, raw, _, ok, err := policyFile(ctx, git, head)
	if err != nil || !ok {
		return evidence.Proposal{Path: servedAs}
	}
	p := evidence.Proposal{Path: path}
	p.File = raw
	if line, err := evidence.ModeLine([]byte(raw), class); err == nil {
		p.Line = line
	}
	return p
}

func resultOf(in factoryv1.PromotionIntent, pr forge.PR, p evidence.Proposal) Result {
	return Result{Proposal: p, PullRequest: pr.Number, PullRequestURL: pr.URL, Branch: in.Branch, Kind: in.Kind, Head: in.Head}
}

func intentFor(ps []factoryv1.PromotionIntent, class string) (factoryv1.PromotionIntent, bool) {
	for _, p := range ps {
		if p.Class == class {
			return p, true
		}
	}
	return factoryv1.PromotionIntent{}, false
}

// thresholdOf is the agreed-decision minimum a request is checked against: the broker's, else the
// class's, else the repository's.
func thresholdOf(minimum int, c evidence.ClassReport, rep evidence.Report) (int, error) {
	if minimum < 0 {
		return 0, errors.New("promotion minimum must not be negative")
	}
	if minimum == 0 {
		minimum = c.Evidence.Minimum
	}
	if minimum == 0 {
		minimum = rep.Minimum
	}
	return minimum, nil
}

// notEligible is RP5's gate: agreed decisions at the threshold, a passed drill, every history read and
// a binding the factory would serve live; nil when every one holds, else a *NotEligibleError naming
// each that does not, as the broker does.
func notEligible(e evidence.Evidence, threshold int) error {
	var blockers []string
	if e.Clean < threshold {
		blockers = append(blockers, evidence.BlockBelowMinimum)
	}
	if e.Drill != evidence.DrillPassed {
		blockers = append(blockers, evidence.BlockNoDrill)
	}
	if len(e.Unread) > 0 {
		blockers = append(blockers, evidence.BlockUnread)
	}
	if slices.Contains(e.Blockers, config.ReasonUnchecked) {
		blockers = append(blockers, config.ReasonUnchecked)
	}
	if e.Refusal != "" {
		blockers = append(blockers, evidence.BlockLiveRefused)
	}
	if len(blockers) == 0 {
		return nil
	}
	return &NotEligibleError{Blockers: blockers, Refusal: e.Refusal}
}

// repositoryBranch is a repository-held promotion's branch (RP13): one per class and base commit.
func repositoryBranch(class, base string) string {
	return "factory/promote-" + class + "-" + short(base)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Status reads the facts that close a promotion record without trusting a button.
func (s *Service) Status(ctx context.Context, repository, class string, number int) (Status, error) {
	live := s.Cfg.Current()
	if rc := live.RepositoryFor(repository); rc != nil && live.RepositoryAuthoritative(rc) {
		return s.statusInRepository(ctx, rc, class, number)
	}
	cfg, c, _, err := s.currentClass(ctx, repository, class)
	if err != nil {
		return Status{}, err
	}
	var target factoryv1.GitOps
	if len(cfg.GitOps) == 0 || json.Unmarshal(cfg.GitOps, &target) != nil {
		return Status{}, errors.New("gitops is not configured")
	}
	if s.Git == nil {
		return Status{}, errors.New("the GitOps repository has no factory connection")
	}
	git, ok := s.Git(target.Repository)
	if !ok {
		return Status{}, errors.New("the GitOps repository has no factory connection")
	}
	pr, err := git.PullRequest(ctx, number)
	if err != nil {
		return Status{}, err
	}
	return Status{PullRequestState: pr.State, ServedMode: c.Mode}, nil
}

// statusInRepository reads a repository-held promotion's pull request, the mode the watcher serves
// the class in (live only once no demotion holds it), and its intent's state for this pull request.
func (s *Service) statusInRepository(ctx context.Context, rc *config.Repository, class string, number int) (Status, error) {
	if s.Writer == nil {
		return Status{}, ErrNoWriteConnection
	}
	git, _, ok := s.Writer(rc.Name)
	if !ok {
		return Status{}, ErrNoWriteConnection
	}
	pr, err := git.PullRequest(ctx, number)
	if err != nil {
		return Status{}, err
	}
	out := Status{PullRequestState: pr.State, ServedMode: config.ModeShadow}
	if s.Watch != nil {
		if snap, ok := s.Watch.Snapshot(rc.Name); ok && snap.Err == nil {
			if r, ok := snap.Classes[class]; ok && r.Class.Live {
				if _, demoted := s.Watch.Demotions(rc.Name)[class]; !demoted {
					out.ServedMode = config.ModeLive
				}
			}
		}
	}
	if s.Intents != nil {
		if intents, _, err := s.Intents.Promotions(ctx, rc.Name); err == nil {
			if in, ok := intentFor(intents, class); ok && in.PullRequest == number {
				out.Intent = in.State
			}
		}
	}
	return out, nil
}

// Drill opens a labelled revert of a merged pull request, leaving its merge to a maintainer. Any
// merged pull request of a served repository qualifies, whoever merged it: the factory reads it with
// the factory App and opens the revert with the merger, as the merger's own reverts are opened.
func (s *Service) Drill(ctx context.Context, repository string, number int) (forge.Revert, error) {
	cfg := s.Cfg.Current()
	rc := cfg.RepositoryFor(repository)
	if rc == nil {
		return forge.Revert{}, ErrUnknownRepository
	}
	if s.Git == nil {
		return forge.Revert{}, ErrNoConnection
	}
	git, ok := s.Git(rc.Name)
	if !ok {
		return forge.Revert{}, ErrNoConnection
	}
	if s.Merger == nil {
		return forge.Revert{}, ErrNoMerger
	}
	merger, ok := s.Merger(rc.Name)
	if !ok {
		return forge.Revert{}, ErrNoMerger
	}
	pr, err := git.PullRequest(ctx, number)
	if err != nil {
		return forge.Revert{}, fmt.Errorf("read #%d: %w", number, err)
	}
	if pr.State != "MERGED" {
		return forge.Revert{}, ErrNotMerged
	}
	revert, err := merger.RevertPR(ctx, forge.RevertOf{Number: pr.Number, NodeID: pr.NodeID,
		Title: "Revert " + pr.Title, Body: fmt.Sprintf("Reverts %s#%d\n\nRollback drill requested through maku policy drill.", rc.Name, pr.Number), By: rc.Merge.MergerLogin})
	if err != nil {
		return forge.Revert{}, fmt.Errorf("open the revert of #%d: %w", number, err)
	}
	if err := merger.AddLabels(ctx, revert.Number, "factory/drill"); err != nil {
		return revert, fmt.Errorf("label the revert #%d factory/drill: %w", revert.Number, err)
	}
	return revert, nil
}

// Wrong labels a merged or audited pull request factory/wrong for a maintainer (correctness signals
// CS6) through the merger, then says their reason on it. Success means the call counts: a label that
// does not stand is taken off first, and a standing one is left alone. The reason follows the label:
// none is said of a call that was not made, a retry says it once, and a failure there is
// ErrReasonNotPosted. The issue poller announces the call itself.
func (s *Service) Wrong(ctx context.Context, repository string, number int, reason string) (forge.PR, error) {
	cfg := s.Cfg.Current()
	rc := cfg.RepositoryFor(repository)
	if rc == nil {
		return forge.PR{}, ErrUnknownRepository
	}
	if s.Git == nil || s.Comments == nil {
		return forge.PR{}, ErrNoConnection
	}
	git, ok := s.Git(rc.Name)
	comments, okc := s.Comments(rc.Name)
	if !ok || !okc {
		return forge.PR{}, ErrNoConnection
	}
	if s.Merger == nil {
		return forge.PR{}, ErrNoMerger
	}
	merger, ok := s.Merger(rc.Name)
	if !ok {
		return forge.PR{}, ErrNoMerger
	}
	pr, err := git.PullRequest(ctx, number)
	if err != nil {
		return forge.PR{}, fmt.Errorf("read #%d: %w", number, err)
	}
	// A label is anybody's text: only the name of a class the repository has shows an audit.
	var known []string
	for _, l := range pr.Labels {
		l = rc.FactoryLabel(l)
		name, _ := narrate.PolicyOf([]string{l})
		if _, ok := rc.Classes[name]; ok {
			known = append(known, l)
		}
	}
	if _, audited := narrate.PolicyOf(known); pr.State != "MERGED" && (!audited || pr.State == "OPEN") {
		return forge.PR{}, ErrNotMerged
	}
	if err := s.dropIdleWrong(ctx, cfg.FactoryLogin, rc, merger, number); err != nil {
		return forge.PR{}, err
	}
	if err := merger.AddLabels(ctx, number, "factory/wrong"); err != nil {
		return forge.PR{}, fmt.Errorf("label #%d factory/wrong: %w", number, err)
	}
	n := narrate.Narrator{Forge: comments, Login: cfg.FactoryLogin}
	if err := n.PostOnce(ctx, number, fmt.Sprintf("pr-%d", number), narrate.WrongReason(number, reason)); err != nil {
		return forge.PR{}, fmt.Errorf("%w: comment on #%d: %w", ErrReasonNotPosted, number, err)
	}
	return pr, nil
}

// dropIdleWrong takes off a factory/wrong that is on number and does not count, so that the merger's
// own addition makes the call. A history or a write check that cannot be read is an error.
func (s *Service) dropIdleWrong(ctx context.Context, factory string, rc *config.Repository, merger Reverter, number int) error {
	history, err := merger.LabelHistory(ctx, number, "factory/wrong")
	if err != nil {
		return fmt.Errorf("read factory/wrong on #%d: %w", number, err)
	}
	if len(history) == 0 || history[len(history)-1].Removed {
		return nil
	}
	_, _, stands, err := evidence.WrongStands(history, func(by string) (bool, error) {
		return evidence.Trusted(ctx, rc, by, s.CanWrite)
	}, factory, s.Now())
	if err != nil {
		return fmt.Errorf("read factory/wrong on #%d: %w", number, err)
	}
	if stands {
		return nil
	}
	if err := merger.RemoveLabel(ctx, number, "factory/wrong"); err != nil {
		return fmt.Errorf("remove factory/wrong from #%d: %w", number, err)
	}
	return nil
}

func proposalFor(raw, repository, class string) ([]byte, int, error) {
	data := []byte(raw)
	var object struct {
		Kind string `json:"kind"`
		Spec struct {
			Repository string `json:"repository"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal(data, &object); err != nil {
		return nil, 0, err
	}
	if object.Kind == "Repository" {
		if !strings.EqualFold(object.Spec.Repository, repository) {
			return nil, 0, fmt.Errorf("GitOps manifest is for %s, not %s", object.Spec.Repository, repository)
		}
		return evidence.ProposeInManifest(data, class)
	}
	return evidence.Propose(data, class)
}

// branchName is a central promotion's branch without its base commit's sha7, which openCentral adds.
func branchName(repository, class string) string {
	return "factory/promote-" + strings.ReplaceAll(repository, "/", "-") + "-" + class
}

var sha7 = regexp.MustCompile(`^-[0-9a-f]{7}$`)

// promotes reports whether branch is a central promotion of class, from any base commit, or from
// before branches carried one.
func promotes(branch, repository, class string) bool {
	rest, ok := strings.CutPrefix(branch, branchName(repository, class))
	return ok && (rest == "" || sha7.MatchString(rest))
}

// shellQuote is s as one word of a shell command.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func titleFor(repository, class string) string {
	return fmt.Sprintf("Promote %s to live in %s", class, repository)
}

// heldPR is what a repository-held promotion's body adds (RP7, RP12): the commit maku recognises
// and, for a lift, the demoted file's hash and the relaxation it serves live.
type heldPR struct {
	head string
	kind string
	hash string
	why  []string
}

// heldFor is a promotion's kind facts: a lift names its demotion, which must still hold on this
// replica's watcher, else the report and the watcher disagree for one read (policy_moving).
func (s *Service) heldFor(repository, class, kind string) (*heldPR, error) {
	h := &heldPR{kind: kind}
	if kind != factoryv1.PromotionKindLift {
		return h, nil
	}
	if s.Watch == nil {
		return nil, ErrPolicyMoving
	}
	d, ok := s.Watch.Demotions(repository)[class]
	if !ok {
		return nil, ErrPolicyMoving
	}
	h.hash, h.why = d.Hash, d.Why
	return h, nil
}

// bodyFor is the promotion pull request's body: what the policy will do once live and what checks
// its meaning (correctness signals CS7), then the evidence with its judge, never "clean". p is the
// one-line change; held, for a repository-held class, says what merging recognises.
func bodyFor(cfg *config.Config, repository, class string, c evidence.ClassReport, rep evidence.Report, p evidence.Proposal, held *heldPR) string {
	e := c.Evidence
	var body strings.Builder
	fmt.Fprintf(&body, "%s.\n\n", titleFor(repository, class))
	in, ok := meaning.For(cfg.RepositoryFor(repository), class, meaning.RulesOf(cfg))
	if !ok {
		in = meaning.Input{Name: class, Rules: meaning.RulesOf(cfg)}
	}
	in.Mode = config.ModeLive
	fmt.Fprintf(&body, "Once merged: %s\n\n", meaning.Build(in).Text)
	fmt.Fprintf(&body, "Evidence read at %s:\n\n", rep.EvidenceAt.UTC().Format("2006-01-02 15:04 UTC"))
	since := ""
	if e.Wrong != nil {
		since = fmt.Sprintf(" since the wrong call on #%d (%s)", e.Wrong.PullRequest, meaning.WrongKind(e.Wrong.Kind))
	}
	fmt.Fprintf(&body, "- %d agreed decisions (minimum %d)%s: a maintainer merged, or approved, exactly the commit the policy would have merged\n- rollback drill %s\n",
		e.Clean, e.Minimum, since, meaning.DrillWords(e.Drill))
	if len(e.Counted) > 0 {
		body.WriteString("\nAgreed decisions:\n")
		for _, n := range e.Counted {
			fmt.Fprintf(&body, "- https://github.com/%s/pull/%d\n", repository, n)
		}
	}
	where := fmt.Sprintf("`%s`", p.Path)
	if p.Line > 0 {
		where = fmt.Sprintf("`%s` line %d", p.Path, p.Line)
	}
	if held != nil && held.kind == factoryv1.PromotionKindLift {
		fmt.Fprintf(&body, "\nOnly the comment of %s changes: the policy stays `mode: live` and is served live over the relaxation it was demoted for", where)
		if len(held.why) > 0 {
			fmt.Fprintf(&body, " (%s)", strings.Join(held.why, "; "))
		}
		body.WriteString(".\n")
	} else {
		fmt.Fprintf(&body, "\nOnly %s changes, from `mode: shadow` to `mode: live`.\n", where)
	}
	if held != nil {
		fmt.Fprintf(&body, "Merge this pull request unchanged. Maku recognises the commit `%s`; a push to it, or editing `mode` by hand, runs the policy in shadow.\n", short(held.head))
	}
	body.WriteString("The factory opens this pull request and never merges it. A maintainer reviews and merges it.")
	return body.String()
}
