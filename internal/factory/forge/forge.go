// SPDX-License-Identifier: Apache-2.0

// Package forge is the factory's view of GitHub, through the factory's own App (C6): one
// repository per instance (OD-6). GitHub is the adapter, forgetest holds the test double for the packages that
// consume it; each consumer declares the interface it needs (AGENTS.md) — Merger is the one
// exception the owner ruled (2026-09-27; R16), because its key must reach only the factory, and a
// seam defined here keeps it out of every consumer's hands. Logins are REST-shaped: a bot is
// always "name[bot]", from REST or from GraphQL.
package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/evidence"
)

// ErrEventsTruncated is LabelEvents or LabelEventsBy reaching its page cap: the newest events are
// unread.
var ErrEventsTruncated = errors.New("forge: label events past the page cap are unread")

// ErrPagesTruncated is a labelled listing read whole (factory/wrong) past its page cap.
var ErrPagesTruncated = errors.New("forge: more labelled results than the pages read")

// ErrEditsTruncated is ContentEdits reaching its page cap: some edits are unread.
var ErrEditsTruncated = errors.New("forge: content edits past the page cap are unread")

// ContentEdit is one recorded edit of a body. Editor is its login (a bot's with "[bot]") and
// EditorType GraphQL's __typename (User, Bot...); both are "" for an account since deleted.
type ContentEdit struct {
	Editor     string
	EditorType string
	At         time.Time
}

// ErrIssuesTruncated is IssuesByAuthorSince or OpenIssuesBy reaching its page cap with every issue read still
// inside the window: the oldest ones are unread.
var ErrIssuesTruncated = errors.New("forge: issues past the page cap are unread")

// ErrCommitsTruncated is PullRequestCommits reaching GitHub's 250-commit cap: commits past it are
// never listed, so the list read is not known to be the whole pull request.
var ErrCommitsTruncated = errors.New("forge: a pull request's commits past GitHub's 250 are unread")

// ErrDiffTooLarge is a compare listing as many files as GitHub lists (maxChangedFiles, 300), or
// more commits than one page: the files past it are unseen, so the diff cannot be judged. The
// merge path hands such a pull request to a human (patch_too_large).
var ErrDiffTooLarge = errors.New("forge: a diff past what one compare lists, the rest unread")

// ErrNotDescendant is ChangedFiles on a head that GitHub does not call ahead of the base (behind,
// diverged, identical): the compare's file list says nothing about what changed since the base.
var ErrNotDescendant = errors.New("forge: the head is not a descendant of the base")

// ErrActivityTruncated is BranchActivity reaching its page cap before the branch's creation: the
// pushes before what was read are unknown.
var ErrActivityTruncated = errors.New("forge: a branch's activity past the page cap is unread")

// ErrHeadMoved and ErrNotMergeable are GitHub's refusals of a merge at merge time (ruling R52):
// expectedHeadOid is no longer the head — a push landed after the decision (HTTP 409) — or the
// pull request cannot be merged as it stands: protections, an approval it lacks (HTTP 405).
// Both are decisions the factory can make, so they are typed; anything else is a plain error.
var (
	ErrHeadMoved    = errors.New("forge: the pull request's head moved since the decision")
	ErrNotMergeable = errors.New("forge: GitHub does not allow the merge as it stands")
	// ErrMergeConflict is the ErrNotMergeable whose cause GitHub names: the pull request conflicts
	// with its base. A rebase can fix it, where a missing approval or protection cannot.
	ErrMergeConflict = fmt.Errorf("%w: it conflicts with its base", ErrNotMergeable)
)

// ErrNotAFile is DefaultBranchFile or FileAtCommit at a path that is never a readable file: a
// directory, a file over the contents API's 1 MB, a symlink or a submodule. It does not heal by
// retrying.
var ErrNotAFile = errors.New("forge: the path is not a readable file")

// FileContent is one file as the contents API served it at a ref: its path, git blob sha, bytes
// and the size GitHub declared (v4 MR7). A caller that needs proof recomputes the digests.
type FileContent struct {
	Path, BlobSHA string
	Bytes         []byte
	SizeBytes     int64
}

// DirEntry is one entry of a directory on the default branch: its path from the repository root,
// and GitHub's type for it (file, dir, symlink or submodule).
type DirEntry struct {
	Path string
	Type string
}

// TreeEntry is one entry of a git tree as GitHub's trees API gives it: its path relative to the tree
// read, its git mode (100644, 100755, 120000 for a symlink, 040000, 160000 for a submodule), its
// type (blob, tree, commit), its object sha, and a blob's size.
type TreeEntry struct {
	Path, Mode, Type, SHA string
	Size                  int64
}

// ErrMergedTruncated is MergedSince filling its window of 100: pull requests past it are unread,
// so the caller narrows since and reads again.
var ErrMergedTruncated = errors.New("forge: a window of 100 merged pull requests, the rest unread")

// PermanentError is GitHub refusing a write for good: the issue or pull request is gone (404, 410)
// or locked (a 403 saying so). A retry gets the same answer, so the caller drops the write (F-3).
type PermanentError struct {
	Status int
	Err    error
}

func (e *PermanentError) Error() string { return fmt.Sprintf("%v (permanent, %d)", e.Err, e.Status) }

// Unwrap returns the refusal as the client reported it.
func (e *PermanentError) Unwrap() error { return e.Err }

// Item is an open issue or pull request carrying a label.
type Item struct {
	Number      int
	PullRequest bool
	// Title and URL are the item's as the list carries them: untrusted text, for display only.
	Title string
	URL   string
}

// AgentPull is one open pull request from an `agent/` branch, as the orphan scan reads it (R51):
// the head branch, its labels, and whether that branch is this repository's own — a fork's never
// is, so its pull requests are never the factory's to judge.
type AgentPull struct {
	Number  int
	HeadRef string
	Labels  []string
	Fork    bool
}

// LabelEvent is one time a label was added or removed, and by whom (R4: only maintainers' count).
// Removed is false for an addition and true for a removal.
type LabelEvent = evidence.LabelEvent

// Comment is an issue or pull request comment. Edited: its body changed after it was posted,
// perhaps by someone other than its author, so a command in it is never acted on.
type Comment struct {
	ID int64
	// NodeID is the comment's GraphQL id, which ContentEdits reads; "" when read through GraphQL.
	NodeID string
	Author string
	// Association is the author's relation to the repository, as Review.Association (hardening
	// UH6: author trust reads it).
	Association string
	Body        string
	At          time.Time
	Edited      bool
}

// Issue is the snapshot's source (§1, R5).
type Issue struct {
	Number int
	// ID is REST's numeric id, which the sub-issues API takes (splitter SL8); 0 when read through
	// GraphQL (Issue).
	ID    int64
	URL   string
	Title string
	Body  string
	State string // OPEN | CLOSED
	// StateReason is GitHub's issue state_reason (completed | not_planned | reopened | ""), lowercased.
	StateReason string
	Author      string // a bot's with "[bot]", as REST writes it
	// Association is the author's relation to the repository, as Review.Association (UH6).
	Association string
	// CreatedAt is when the issue was opened.
	CreatedAt    time.Time
	ClosedAt     time.Time // zero while open or unknown
	Labels       []string
	LastEditedAt time.Time // the body's last edit; zero when never edited
	EditedBy     string    // who made it, a bot's with "[bot]"; "" for an account that is gone
	// The last title rename (a RenamedTitleEvent): lastEditedAt does not cover the title,
	// which is part of the snapshot (R5).
	TitleEditedAt time.Time
	TitleEditedBy string // as EditedBy
}

// EditedSince is who last changed the body, then the title, of those that changed after at; "" for someone
// GitHub no longer names. It is empty when neither changed.
func (i Issue) EditedSince(at time.Time) []string {
	var by []string
	if i.LastEditedAt.After(at) {
		by = append(by, i.EditedBy)
	}
	if i.TitleEditedAt.After(at) {
		by = append(by, i.TitleEditedBy)
	}
	return by
}

// ReviewComment is a review's comment on one line of the diff.
type ReviewComment struct {
	Path string
	Line int
	Body string
}

// Review is a pull request review.
type Review struct {
	ID     int64
	Author string
	State  string // APPROVED | CHANGES_REQUESTED | COMMENTED | DISMISSED
	// Association is the author's relation to the repository (GitHub's authorAssociation: OWNER,
	// MEMBER, COLLABORATOR, CONTRIBUTOR, FIRST_TIME_CONTRIBUTOR, FIRST_TIMER, MANNEQUIN, NONE); ""
	// when GitHub did not say.
	Association string
	// Commit is GitHub's review.commit: the head the review was submitted on, until a force push
	// moves it to an equivalent new head (ai-native-ref#250, REST's commit_id alike), and the head
	// at submission when the review named none. Row 3 arms on an approval of the current head only
	// (human path AM1), and only when the head's push dates it (reconciler approvesHead); "" never
	// matches a head.
	Commit   string
	Body     string
	At       time.Time
	Comments []ReviewComment
}

// PR is one GraphQL snapshot of a pull request. Checks and statuses are a separate query on the
// Merger: reading them needs checks and statuses read, which only the merger App holds (R16).
type PR struct {
	Number int
	NodeID string
	URL    string
	Title  string
	Body   string // the description: a claim by whoever wrote it
	// BodyEditedAt is the description's last edit, zero when never edited: a vouch given before it
	// does not cover it (forge_read, UH6).
	BodyEditedAt time.Time
	State        string // OPEN | CLOSED | MERGED
	Draft        bool
	Author       string
	BaseRef      string
	HeadRef      string
	HeadSHA      string
	HeadMessage  string
	// ReviewsTruncated: GitHub has more reviews than the page read, so one may be unseen.
	ReviewsTruncated bool
	// LabelsTruncated: GitHub has more labels than the page read, so one (such as factory/hold) may be unseen.
	LabelsTruncated bool
	// CrossRepository: the head is a branch of a fork, not of this repository.
	CrossRepository bool
	// The head commit's committer date: set by whoever committed, so a claim like Trailer's.
	HeadCommittedAt time.Time
	MergedBy        string
	MergedAt        time.Time // zero while unmerged
	ClosedAt        time.Time // zero while open or unknown
	MergeCommitSHA  string
	AutoMerge       bool
	// Additions and Deletions are the pull request's line counts from GraphQL.
	Additions int
	Deletions int
	// ChangedFiles is how many files it changes, from GraphQL.
	ChangedFiles int
	Labels       []string
	Reviews      []Review
	Comments     []Comment
}

// ChangedLines is the pull request's total changed lines (additions plus deletions).
func (p PR) ChangedLines() int { return p.Additions + p.Deletions }

// Trailer is what the head commit claims for a git trailer, "" when the exact key is absent; the
// last occurrence wins. Only the message's last paragraph holds trailers, as git reads them, and
// never its subject.
//
// It is a claim, never authentication (review B1). The harness's commit-msg hook marks every
// other Agent-* line, in any case, as the model's, then appends the real ones with
// `git interpret-trailers --if-exists add`, so the hook's own is the last occurrence. But an agent
// with a shell can skip or rewrite the hook, and anyone can copy a run's trailer: run IDs are
// public, and an amend or a cherry-pick keeps it (#76). Callers must fail closed on an absent,
// foreign, duplicated or case-variant Agent-Run, and a matching one proves only that the commit
// claims to be the run's.
func (p PR) Trailer(key string) string { return trailer(p.HeadMessage, key) }

// Commit is one commit of a pull request, as GitHub lists them.
type Commit struct {
	SHA     string
	Author  string // the login GitHub matched the author's email to, "" when none: never proof
	Message string
	// Parents and Stats are read only by Commit (one commit by sha): its parents' shas and the files
	// it changes against them, each with its status (added, modified, removed, renamed...). FilesTruncated is a full page of files.
	Parents        []string
	Stats          []FileStat
	FilesTruncated bool
}

// Subject is the message's first line.
func (c Commit) Subject() string {
	s, _, _ := strings.Cut(c.Message, "\n")
	return strings.TrimSpace(s)
}

// Push is one move of a branch, as GitHub's repository activity records it (#76): Actor is the
// account whose credential moved the ref from Before to After, "" when GitHub names none. Unlike
// a commit's author or trailer, the pusher is GitHub's record, not the pusher's claim.
type Push struct {
	Type   string // push | force_push | branch_creation | branch_deletion | pr_merge | merge_queue_merge
	Actor  string
	Before string
	After  string
	At     time.Time
}

// Trailer is what the commit claims for a git trailer, as PR.Trailer reads the head's.
func (c Commit) Trailer(key string) string { return trailer(c.Message, key) }

// Trailers is every value the commit claims for a git trailer, in order: one per line of the
// message's last paragraph, as Trailer reads it, and none from the body.
func (c Commit) Trailers(key string) []string { return trailers(c.Message, key) }

func trailers(message, key string) []string {
	msg := strings.TrimRight(strings.ReplaceAll(message, "\r\n", "\n"), " \t\n")
	i := strings.LastIndex(msg, "\n\n")
	if i < 0 {
		return nil
	}
	var out []string
	for _, line := range strings.Split(msg[i+2:], "\n") {
		if rest, ok := strings.CutPrefix(line, key+":"); ok {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

func trailer(message, key string) string {
	msg := strings.TrimRight(strings.ReplaceAll(message, "\r\n", "\n"), " \t\n")
	i := strings.LastIndex(msg, "\n\n")
	if i < 0 {
		return ""
	}
	v := ""
	for _, line := range strings.Split(msg[i+2:], "\n") {
		if rest, ok := strings.CutPrefix(line, key+":"); ok {
			v = strings.TrimSpace(rest)
		}
	}
	return v
}

// Check is one CI check run on a commit: SUCCESS, FAILURE, CANCELLED or PENDING. CANCELLED is
// apart from FAILURE because nothing failed: the runner or a concurrency group stopped the job.
type Check struct {
	ID    int64 // the check run's database id, which is its Actions job id
	Name  string
	State string // SUCCESS | FAILURE | CANCELLED | PENDING
	// App is the database id of the GitHub App whose check suite holds the run: GitHub Actions
	// is ActionsApp. 0 when GitHub did not say, and always 0 on the checks CommitChecks reads (main's
	// CI), which carry no App.
	App int64
	// Conclusion is the check run's raw conclusion (SUCCESS, NEUTRAL, SKIPPED, FAILURE…), "" while
	// it runs. State folds NEUTRAL and SKIPPED into SUCCESS, as classic protection does; a gate
	// that needs the job to have run reads this.
	Conclusion string
	// Summary is the check run's output title, on one line and cut to MaxCheckSummary bytes; ""
	// when it gave none (or CommitChecks). The rollup never reads a run's summary: CheckRunSummary
	// does, for a failing run. The check's own text: untrusted, evidence only.
	Summary string
	// URL is the check run's HTML URL on GitHub, when reported by CommitChecks.
	URL string
	// CompletedAt is when the run ended, on GitHub's clock: zero while it runs, when GitHub did not
	// say, and always on the checks CommitChecks reads.
	CompletedAt time.Time `json:",omitzero"`
}

// MaxCheckSummary bounds Check.Summary, in bytes.
const MaxCheckSummary = 200

// ActionsApp is GitHub Actions' App id on github.com, the one classic protection pins required
// checks to (15368).
const ActionsApp int64 = 15368

// Annotation is one line a check run annotated on a commit: GitHub's path and start line, its
// level (failure, warning, notice) and what it said.
//
// The message is the check's own text, and a check may write anything a workflow or a pull
// request's author makes it write, so it is untrusted: a revision brief quotes it as data, bounded
// by the read and made inert where it is rendered (CD12). StartLine is 0 when GitHub named none.
type Annotation struct {
	Path, Message, Level string
	StartLine            int
}

// FileStat is one changed file as GitHub's compare lists it: its status (added, removed,
// modified, renamed, copied, changed, unchanged), its previous name on a rename, and its line
// counts, which policy-bot's modified_lines sums.
type FileStat struct {
	Path      string
	Previous  string
	Status    string
	Additions int
	Deletions int
}

// Diff is what a squash merge of head applies (R52): each changed file's content at the merge
// base and at head, "" where it is absent, and GitHub's own list of the changed files.
type Diff struct {
	Base, Head map[string]string
	Files      []FileStat
}

// Status is one classic commit status, policy-bot's among them.
type Status struct {
	Context string
	State   string
	Creator string
	// Description is the status's own line, as its poster wrote it.
	Description string
	// TargetURL is the link the status's "Details" opens, empty when none was set.
	TargetURL string
}

// Checks is a head commit's rollup: check runs (CI) and commit statuses (policy-bot).
type Checks struct {
	Runs     []Check
	Statuses []Status
	// Truncated: the rollup has more contexts than the one page read, so a check may be unseen.
	Truncated bool
}

// DescriptionOf is the description of the named commit status; "" when it is absent.
func (c Checks) DescriptionOf(context string) string {
	for _, s := range c.Statuses {
		if s.Context == context {
			return s.Description
		}
	}
	return ""
}

// StatusOf is the state and creator of the named commit status; "", "" when it is absent.
func (c Checks) StatusOf(context string) (state, creator string) {
	for _, s := range c.Statuses {
		if s.Context == context {
			return s.State, s.Creator
		}
	}
	return "", ""
}

// WorkflowRun is one completed run of a workflow, as the dead-links probe reads it: what
// triggered it, on which branch, by whom, and how it ended.
type WorkflowRun struct {
	ID         int64
	RunAttempt int    // 1, then one more per re-run of the same run ID
	Event      string // schedule | workflow_dispatch | pull_request | push | …
	Branch     string // the run's head branch
	Actor      string // the login that triggered it
	Conclusion string // success | failure | cancelled | …
	Created    time.Time
	Path       string // the workflow's file, .github/workflows/x.yaml; JobRun alone reads it
}

// Revert is the pull request RevertPR opened.
type Revert struct {
	Number  int
	URL     string
	NodeID  string
	HeadSHA string
}

// RevertOf is what RevertPR reverts: the merged pull request (GitHub names the revert's branch
// revert-<Number>-<head>) and the merger App's login, the only author whose open revert is adopted.
type RevertOf struct {
	Number      int
	NodeID      string
	Title, Body string
	By          string
}

// LabelledPull is one pull request carrying a label, as the merge breaker's ledger reads it
// (v2 D1): its state, once merged when, and its labels (the first 30: a drill revert, AM6).
type LabelledPull struct {
	Number          int
	State           string // OPEN | CLOSED | MERGED
	MergedAt        time.Time
	UpdatedAt       time.Time // zero when not read
	Labels          []string
	LabelsTruncated bool
}

// MergedPull is one merged pull request, as the merge monitor's follow-up scan reads it: who
// authored it, from which branch, the commit it became on the default branch, when, and its
// labels.
type MergedPull struct {
	Number         int
	Author         string // REST-shaped: a bot's with "[bot]"
	HeadRef        string
	MergeCommitSHA string
	Title          string
	MergedAt       time.Time
	Labels         []string
	// Commits is how many commits the pull request had; ParentPulls the pull requests its merge
	// commit's first parent belongs to. Together they tell a rebase merge of several commits (the
	// first parent is then one of its own commits, not the base) from a squash.
	Commits     int
	ParentPulls []int
}

// MultiCommitRebase reports a pull request that may have been merged by rebasing more than one
// commit: its merge commit's first parent is a commit of the same pull request, or GitHub has not
// yet said which pull requests the parent belongs to (a lagging answer must not read as a squash). A single-commit rebase has the base
// for parent, as a squash does.
func (p MergedPull) MultiCommitRebase() bool {
	return p.Commits > 1 && (len(p.ParentPulls) == 0 || slices.Contains(p.ParentPulls, p.Number))
}

// FilePatch is one file a pull request changed: its path, its previous path on a rename, GitHub's
// status for it and its unified patch ("" for a binary, a rename alone or a patch GitHub omits).
type FilePatch struct {
	Path     string
	Previous string
	Status   string
	Patch    string
	// Additions and Deletions are GitHub's line counts.
	Additions, Deletions int
	// PatchMissing: GitHub omitted the patch although the file changed (a large or binary diff),
	// so BaseLines is unknown.
	PatchMissing bool
}

// Fingerprint names the change files make, so that the same change on another base has the same name
// (correctness signals CS4): each file's path, previous path and status, and the lines its patch adds
// and removes, in order. Line numbers and context stay out: a rebase moves them. "" for no file, or
// for a patch GitHub omitted, whose change is unknown.
func Fingerprint(files []FilePatch) string {
	if len(files) == 0 {
		return ""
	}
	sorted := slices.SortedFunc(slices.Values(files), func(a, b FilePatch) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	for _, f := range sorted {
		if f.PatchMissing {
			return ""
		}
		var lines []string
		changed := false // the line before is one of the change's: "\ No newline at end of file" is then about it
		for l := range strings.SplitSeq(f.Patch, "\n") {
			changed = strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") || changed && strings.HasPrefix(l, "\\")
			if changed {
				lines = append(lines, l)
			}
		}
		_, _ = fmt.Fprintf(h, "%q %q %q %q\n", f.Path, f.Previous, f.Status, lines) // quoted: no text reads as another field
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// BlameRange is a run of lines, Start to End inclusive, last changed by Commit.
type BlameRange struct {
	Start, End int
	Commit     string
}

// ErrNoPatch is the base lines of a file whose patch GitHub omitted (a large or binary diff): which
// lines changed is unknown, never "none".
var ErrNoPatch = errors.New("forge: GitHub omitted the file's patch, the lines it changed are unknown")

// ErrNoBlame is BlameAtParent finding nothing to blame: the path is not in the parent, or GitHub
// returned no blame for it. It is not "no overlap": the caller treats it as inconclusive.
var ErrNoBlame = errors.New("forge: nothing to blame at the parent for the path")

var hunkRE = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+\d+(?:,\d+)? @@`)

// BaseLines are the base-side line numbers a unified patch removes or rewrites: the lines of the
// file as it was that the pull request changed (merge gate R35). A pure addition changes none.
// The result is sorted and deduplicated, nil when there is none. A hunk header that does not parse
// is an error: dropping the hunk would read as "no change".
func BaseLines(patch string) ([]int, error) {
	var out []int
	base := 0
	for line := range strings.SplitSeq(patch, "\n") {
		if strings.HasPrefix(line, "@@") {
			m := hunkRE.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("forge: malformed hunk header %q", line)
			}
			base, _ = strconv.Atoi(m[1])
			if count := m[2]; base == 0 && count != "0" { // only a new file starts at line 0
				return nil, fmt.Errorf("forge: malformed hunk header %q", line)
			}
			continue
		}
		if line == "" { // a context line stripped of its leading space
			base++
			continue
		}
		switch line[0] {
		case ' ':
			base++
		case '-':
			out = append(out, base)
			base++
		}
	}
	if out == nil {
		return nil, nil
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// BaseLines is BaseLines of the file's patch, or ErrNoPatch when GitHub omitted it.
func (f FilePatch) BaseLines() ([]int, error) {
	if f.PatchMissing {
		return nil, ErrNoPatch
	}
	return BaseLines(f.Patch)
}

// BlamePath is the name to blame the file under at the parent: its previous name on a rename.
func (f FilePatch) BlamePath() string {
	if f.Previous != "" {
		return f.Previous
	}
	return f.Path
}

// PRSummary is one open pull request: enough to find the live ones without reading each in full.
type PRSummary struct {
	Number  int
	Author  string
	Created time.Time
	// HeadRef and HeadSHA are the head branch and commit as the list read them (the adopt
	// poller's membership read; the merge gate reads the pull request again).
	HeadRef string
	HeadSHA string
	// BaseRef and BaseSHA are the branch and commit the pull request targets; CrossRepository:
	// its head is a fork's (or a deleted one's), read from the head's repository against the
	// base's.
	BaseRef         string
	BaseSHA         string
	CrossRepository bool
	// NodeID and URL are the pull request's GraphQL id and page: an adopted revert needs no second read.
	NodeID string
	URL    string
	// Labels are the names of the labels the pull request carries, in GitHub's order.
	Labels []string
}

// Merger is GitHub through the merger App (owner, 2026-09-27; R16): the only identity that reads
// checks, statuses and the changed files of a decision, merges on a decision and opens and arms
// reverts. Its key lives in the factory alone; the factory App, whose key the broker shares,
// never gets these powers.
//
// Merge replaces arming auto-merge for the factory's decision (external review R02, ruling R52):
// GitHub checks the head at merge time here, while auto-merge's expectedHeadOid is only an
// enable-time check and a disarm-by-polling path fails open while the factory is down.
// EnableAutoMerge stays for one use — the revert PR of §6.4 — where waiting for green and
// merging without the factory is the point: main is red, the branch is the merger's own, and
// no push can move it after the arm.
type Merger interface {
	PullRequestChecks(ctx context.Context, number int) (Checks, error)
	// SetStatus posts a classic commit status on sha (state: error, failure, pending or success;
	// description at most 140 characters; targetURL optional). It needs statuses: write, asked
	// only with merge.gateStatus.
	SetStatus(ctx context.Context, sha, state, context, description, targetURL string) error
	CommitChecks(ctx context.Context, sha string) ([]Check, error)
	// IsAncestor reports whether ancestor is sha or one of its ancestors: the monitor asks it
	// whether a later main commit carries a merge.
	IsAncestor(ctx context.Context, ancestor, sha string) (bool, error)
	// RerunCheck re-runs the Actions job a check run is. It needs actions: write, beyond what
	// the merger App held until merge.checkReruns was turned on.
	RerunCheck(ctx context.Context, id int64) error
	// CheckAnnotations is what a check run annotated: the paths, lines and messages a revision
	// brief quotes as the evidence of a failure (CD12). It is evidence, never a gate, so it is
	// bounded — one page of annotations, and each message cut — and a caller that cannot read it
	// says so rather than failing the pass.
	CheckAnnotations(ctx context.Context, id int64) ([]Annotation, error)
	// CheckRunSummary is one check run's output title, else its summary's first non-empty line,
	// collapsed and cut to MaxCheckSummary bytes: a failing check's evidence (T4-6), read by id so
	// the hot rollup never carries a summary.
	CheckRunSummary(ctx context.Context, id int64) (string, error)
	Diff(ctx context.Context, base, head string) (Diff, error)
	// ChangedFiles is the path of every file changed between base and head, without contents
	// (a rename lists both names). A head not ahead of base is ErrNotDescendant; a full page of
	// files is ErrDiffTooLarge (R21: fail closed).
	ChangedFiles(ctx context.Context, base, head string) ([]string, error)
	// ChangedFileStats is ChangedFiles with per-file additions, deletions and status (for
	// deterministic approval reuse). A head not ahead of base is ErrNotDescendant; a full page
	// of files or commits is ErrDiffTooLarge.
	ChangedFileStats(ctx context.Context, base, head string) ([]FileStat, error)
	// CompareFiles is the files head changes since its merge base with base, bound to head.
	CompareFiles(ctx context.Context, base, head string) ([]FilePatch, error)
	Merge(ctx context.Context, nodeID, head string) error
	EnableAutoMerge(ctx context.Context, nodeID, expectedHeadSHA string) error
	DisableAutoMerge(ctx context.Context, nodeID string) error
	RevertPR(ctx context.Context, of RevertOf) (Revert, error)
	// AddLabels and PullsWithLabel are the merge breaker's ledger on GitHub (v2 D1): the merger
	// labels what it merged and the reverts it opened, so the breaker's state survives a rebuild
	// that loses every Task, and only the merger's key writes it. It needs issues: write, GitHub's
	// permission for a pull request's labels.
	AddLabels(ctx context.Context, number int, labels ...string) error
	// LabelHistory and RemoveLabel let a wrong call replace a factory/wrong that does not count.
	LabelHistory(ctx context.Context, number int, label string) ([]LabelEvent, error)
	RemoveLabel(ctx context.Context, number int, label string) error
	PullsWithLabel(ctx context.Context, label string) ([]LabelledPull, error)
	// WorkflowRuns, RunArtifact and FileAt are the dead-links probe's reads (merge gate MC5):
	// the detector's runs on main, their findings, and a finding's file there.
	WorkflowRuns(ctx context.Context, workflow string) ([]WorkflowRun, error)
	RunArtifact(ctx context.Context, runID int64, name, file string) ([]byte, error)
	// JobRun is the workflow run an Actions job belongs to, its file included: a check run's ID is
	// its job's (Check.ID), and its name alone says nothing about which workflow reported it.
	JobRun(ctx context.Context, jobID int64) (WorkflowRun, error)
	FileAt(ctx context.Context, path, ref string) (string, error)
	// MergedSince, PullFiles and BlameAtParent are the monitor's follow-up reads: the pull
	// requests merged since a time, one pull request's patches, and who last changed a file's
	// lines before a merge. MergedBetween is MergedSince for a closed window, both ends included.
	// All four fail closed: an incomplete answer is an error.
	//
	// BlameAtParent blames at mergeSHA's first parent, which is the base only for a squash merge
	// (the factory's); a rebase merge's first parent is the previous rebased commit. The caller
	// blames at the follow-up's own merge commit, with FilePatch.BlamePath, so a file the original
	// pull request created is blamed where it exists. ErrNoBlame means nothing could be blamed.
	MergedSince(ctx context.Context, since time.Time) ([]MergedPull, error)
	MergedBetween(ctx context.Context, from, to time.Time) ([]MergedPull, error)
	PullFiles(ctx context.Context, number int) ([]FilePatch, error)
	BlameAtParent(ctx context.Context, mergeSHA, path string) ([]BlameRange, error)
}

var _ Merger = (*GitHub)(nil)
