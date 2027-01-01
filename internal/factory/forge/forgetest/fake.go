// SPDX-License-Identifier: Apache-2.0

// Package forgetest holds the in-memory forge fake for the tests of the packages that consume
// one. Only tests import it: the factory binary never links it.
package forgetest

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // git's blob id is SHA-1: the fake computes it as GitHub does
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// The fake has the Merger's method set too.
var _ forge.Merger = (*Fake)(nil)

// Fake is an in-memory forge for the tests of the packages that consume one. It has GitHub's
// method set; Now stamps its comments (time.Now when nil).
type Fake struct {
	Now func() time.Time
	// Author is the login its writes carry: comments, issues and pull requests. "" is the factory
	// App's, ogenki-agent-factory[bot]; a fake standing for the publisher sets the agents App's.
	Author string

	mu              sync.Mutex
	labeled         map[string][]forge.Item
	labeledErr      error
	subIssues       map[int][]forge.SubIssue
	subListErr      error
	linked          map[int][]forge.LinkedPR
	linkedErr       error
	events          map[int][]forge.LabelEvent
	issues          map[int]forge.Issue
	prs             map[int]forge.PR
	branches        map[string]int
	comments        map[int][]forge.Comment
	added           map[int][]string
	removed         map[int][]string
	cut             map[int]bool
	nativeReverts   []evidence.Revert
	bodies          map[int][]evidence.BodyVersion
	revertsErr      error
	revertsSince    time.Time
	closed          map[int]bool
	agentPulls      []forge.AgentPull
	checks          map[int]forge.Checks
	checksErr       map[int]error
	commitChecks    map[string][]forge.Check
	annotations     map[int64][]forge.Annotation
	annotationErr   map[int64]error
	runSummaries    map[int64]string
	runSummaryReads []int64
	ancestors       map[string][]string
	commits         map[int][]forge.Commit
	commitsCut      map[int]bool
	bySHA           map[string]forge.Commit
	changed         map[string]changedFiles
	activity        map[string][]forge.Push
	activityErr     map[string]error
	filesBase       map[string]string
	filesHead       map[string]string
	fileStats       []forge.FileStat
	runs            []forge.WorkflowRun
	artifacts       map[int64][]byte
	jobRuns         map[int64]forge.WorkflowRun
	forkJobs        []int64
	proofErr        error
	mainFiles       map[string]string
	diffErr         error
	open            []forge.PRSummary
	created         []string
	armed           []string
	reruns          []int64
	statuses        map[string][]forge.Status
	statusErr       error
	gateSeq         []string // "status <sha> <state>" and "merge <nodeID> <sha>", in call order
	branchRules     map[string]branchRules
	branchRuleReads int
	rerunFail       map[int64]error
	disarmed        []string
	reverts         []string
	refused         map[string]error
	labelErr        error
	labelErrFor     map[string]error
	closedBy        map[int]string
	updatedAt       map[int]time.Time // SetUpdatedAt
	labelEvents     bool              // SetLabelEvents
	files           map[string]string // default-branch files by path; "!" fails the read
	blobs           map[string][]byte // git blobs by sha, populated by SetFile and SetBlob
	// atCommit is the files at exact commits, keyed "<sha>:<path>"; fileReads the reads, in order.
	atCommit         map[string]forge.FileContent
	fileReads        []string
	calls            []string
	merged           []forge.MergedPull
	pullFiles        map[int][]forge.FilePatch
	compareFiles     map[string][]forge.FilePatch // CompareFiles' answer, keyed "<base>...<head>"
	changedFileStats map[string]changedFileStats  // ChangedFileStats' answer, keyed "<base>..<head>"
	blame            map[string][]forge.BlameRange
	blameCalls       int
	mergedErr        error
	labelReads       []string  // the labels PullsWithLabel was asked for, in order
	mergedCutoff     time.Time // MergedSince truncates a read that starts before it
	mergedPage       int       // MergedBetween truncates a window holding more
	filesErr         map[int]error
	blameErr         map[string]error
	subErr           error
	createErr        error
	private          bool  // Public answers false when set; a Fake is public by default
	publicErr        error // Public fails with it
	publicCalls      int
	render           func(string) (string, error)
	rendered         []string
	listErr          error
	closeErr         error
	nextID           int64
	repoInfo         *forge.RepositoryInfo // RepositoryInfo's answer; nil answers a public "owner/repo"
	repoInfoErr      error
	perms            map[string]string // Permission's answer by lower-case login; absent is "none"
	permErr          error
	edits            map[string][]forge.ContentEdit    // ContentEdits' answer by node id; absent is never edited
	versions         map[string][]evidence.BodyVersion // a comment's texts by node id, newest first
	versionsGone     map[string]bool
	editsCut         map[string]bool // ContentEdits on the node reports its page cap
	deleted          map[int]bool    // issues DeleteIssue removed: IssueGone, and writes refused 404
	moved            map[int]bool    // issues MoveIssue transferred to another repository
}

// SetEdits sets the recorded edits of node's body, newest first, as ContentEdits returns them.
func (f *Fake) SetEdits(node string, es ...forge.ContentEdit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.edits == nil {
		f.edits = map[string][]forge.ContentEdit{}
	}
	f.edits[node] = slices.Clone(es)
}

// SetEditsTruncated makes ContentEdits on node return its edits with ErrEditsTruncated.
func (f *Fake) SetEditsTruncated(node string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.editsCut == nil {
		f.editsCut = map[string]bool{}
	}
	f.editsCut[node] = true
}

// ContentEdits implements the forge's ContentEdits.
func (f *Fake) ContentEdits(_ context.Context, node string) ([]forge.ContentEdit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.editsCut[node] {
		return slices.Clone(f.edits[node]), forge.ErrEditsTruncated
	}
	return slices.Clone(f.edits[node]), nil
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{labeled: map[string][]forge.Item{}, events: map[int][]forge.LabelEvent{}, issues: map[int]forge.Issue{},
		prs: map[int]forge.PR{}, branches: map[string]int{}, comments: map[int][]forge.Comment{}, added: map[int][]string{},
		removed: map[int][]string{}, cut: map[int]bool{}, closed: map[int]bool{},
		checks: map[int]forge.Checks{}, checksErr: map[int]error{}, commitChecks: map[string][]forge.Check{}, annotations: map[int64][]forge.Annotation{},
		annotationErr: map[int64]error{}, ancestors: map[string][]string{}, commits: map[int][]forge.Commit{}, commitsCut: map[int]bool{},
		bySHA: map[string]forge.Commit{}, changed: map[string]changedFiles{},
		activity: map[string][]forge.Push{}, activityErr: map[string]error{}}
}

// SetLabeled sets the items Labeled returns for label.
func (f *Fake) SetLabeled(label string, items ...forge.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labeled[label] = items
}

// SetEvents sets issue n's label events.
func (f *Fake) SetEvents(n int, evs ...forge.LabelEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events[n] = evs
}

// SetLabelEvents makes AddLabels record the merger's label event, as GitHub does.
func (f *Fake) SetLabelEvents(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labelEvents = on
}

// SetIssue stores an issue under its number.
func (f *Fake) SetIssue(i forge.Issue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issues[i.Number] = i
}

// SetPR stores a pull request under its number. Ledger labels get a merger label event by default,
// as the real merger writes them; SetEvents can replace that history to exercise actor checks.
func (f *Fake) SetPR(p forge.PR) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prs[p.Number] = p
	for _, label := range p.Labels {
		if strings.HasPrefix(label, "factory/auto-merged:") || strings.HasPrefix(label, "factory/merged:") ||
			strings.HasPrefix(label, "factory/revert-of:#") || strings.HasPrefix(label, "factory/follow-up-of:#") ||
			strings.HasPrefix(label, "factory/audit:") || label == "factory/wrong" || label == "factory/monitor:regression" {
			f.events[p.Number] = append(f.events[p.Number], forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: label, At: p.MergedAt})
		}
	}
}

// SetBranch makes n the pull request of branch.
func (f *Fake) SetBranch(branch string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branches[branch] = n
}

// SetAgentPulls sets the open agent-branch pull requests AgentPulls returns (R51's orphan scan).
func (f *Fake) SetAgentPulls(ps ...forge.AgentPull) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentPulls = slices.Clone(ps)
}

// AgentPulls implements the forge's AgentPulls.
func (f *Fake) AgentPulls(context.Context) ([]forge.AgentPull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.agentPulls), nil
}

// Comments are the bodies posted on n, oldest first.
func (f *Fake) Comments(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.comments[n] {
		out = append(out, c.Body)
	}
	return out
}

// Added are the labels added to n.
func (f *Fake) Added(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.added[n])
}

// Removed are the labels removed from n.
func (f *Fake) Removed(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removed[n])
}

// Labeled implements the forge's Labeled.
func (f *Fake) Labeled(_ context.Context, label string) ([]forge.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.labeledErr != nil {
		return nil, f.labeledErr
	}
	return slices.Clone(f.labeled[label]), nil
}

// LabelEvents implements the forge's LabelEvents.
func (f *Fake) LabelEvents(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	evs, err := f.LabelHistory(ctx, n, label)
	return slices.DeleteFunc(evs, func(e forge.LabelEvent) bool { return e.Removed }), err
}

// LabelHistory implements the forge's LabelHistory. SetEvents stores additions and removals alike.
func (f *Fake) LabelHistory(_ context.Context, n int, label string) ([]forge.LabelEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []forge.LabelEvent
	for _, e := range f.events[n] {
		if strings.EqualFold(e.Label, label) {
			out = append(out, e)
		}
	}
	if f.cut[n] {
		return out, forge.ErrEventsTruncated
	}
	return out, nil
}

// LabelEventsBy implements the forge's LabelEventsBy: n's stored events by actor at or after
// since, oldest first, truncated as LabelEvents is.
func (f *Fake) LabelEventsBy(_ context.Context, n int, actor string, since time.Time) ([]forge.LabelEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []forge.LabelEvent
	for _, e := range f.events[n] {
		if forge.SameLogin(e.Actor, actor) && !e.At.Before(since) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b forge.LabelEvent) int { return a.At.Compare(b.At) })
	if f.cut[n] {
		return out, forge.ErrEventsTruncated
	}
	return out, nil
}

// SetEventsTruncated makes issue n's LabelEvents and LabelEventsBy report the page cap, as GitHub
// does past it.
func (f *Fake) SetEventsTruncated(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cut[n] = true
}

// Issue implements the forge's Issue.
func (f *Fake) Issue(_ context.Context, n int) (forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.issues[n]
	if !ok {
		return forge.Issue{}, fmt.Errorf("issue %d not found", n)
	}
	return i, nil
}

// EditIssueBody implements the forge's EditIssueBody: sets issue n's body and stamps LastEditedAt.
func (f *Fake) EditIssueBody(_ context.Context, n int, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.issues[n]
	if !ok {
		return fmt.Errorf("issue %d not found", n)
	}
	i.Body = body
	i.LastEditedAt = f.now()
	f.issues[n] = i
	f.calls = append(f.calls, fmt.Sprintf("edit-issue %d", n))
	return nil
}

// now is Now's reading, time.Now's when Now is nil.
func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// author is Author, the factory App's login when unset.
func (f *Fake) author() string {
	if f.Author != "" {
		return f.Author
	}
	return "ogenki-agent-factory[bot]"
}

// CreatePR implements the forge's CreatePR: the pull request is stored open as Author's, numbered
// from 101 above every stored one, with a github.com URL, and becomes the head branch's. A head
// whose pull request is still open answers forge.ErrPRExists, as GitHub's 422 does.
func (f *Fake) CreatePR(_ context.Context, base, head, title, body string, draft bool) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return forge.PR{}, f.createErr
	}
	if n, ok := f.branches[head]; ok && f.prs[n].State == "OPEN" {
		return forge.PR{}, forge.ErrPRExists
	}
	n := 101
	for k := range f.prs {
		n = max(n, k+1)
	}
	f.calls = append(f.calls, fmt.Sprintf("create-pr %s %s draft=%t", base, head, draft))
	p := forge.PR{Number: n, NodeID: fmt.Sprintf("PR_%d", n), URL: fmt.Sprintf("https://github.com/owner/repo/pull/%d", n),
		Title: title, Body: body, State: "OPEN", Draft: draft, Author: f.author(), BaseRef: base, HeadRef: head}
	f.prs[n], f.branches[head] = p, n
	return p, nil
}

// EditPR implements the forge's EditPR: the stored pull request's title and body change.
func (f *Fake) EditPR(_ context.Context, n int, title, body string) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.prs[n]
	if !ok {
		return forge.PR{}, fmt.Errorf("pull request %d not found", n)
	}
	f.calls = append(f.calls, fmt.Sprintf("edit-pr %d", n))
	p.Title, p.Body = title, body
	f.prs[n] = p
	return p, nil
}

// Comment implements the forge's Comment, as the factory App.
func (f *Fake) Comment(ctx context.Context, n int, body string) error {
	_, err := f.CommentWithID(ctx, n, body)
	return err
}

// CommentWithID implements the forge's CommentWithID, allocating monotonically increasing ids.
func (f *Fake) CommentWithID(_ context.Context, n int, body string) (int64, error) {
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleted[n] {
		return 0, &forge.PermanentError{Status: 404, Err: fmt.Errorf("issue %d was deleted", n)}
	}
	f.nextID++
	c := forge.Comment{ID: f.nextID, NodeID: fmt.Sprintf("IC_%d", f.nextID), Author: f.author(), Body: body, At: now}
	f.comments[n] = append(f.comments[n], c)
	return f.nextID, nil
}

// EditComment implements the forge's EditComment, changing only the matching comment's body.
func (f *Fake) EditComment(_ context.Context, id int64, body string) error {
	return f.EditCommentAs(f.author(), id, body)
}

// EditCommentAs is an edit by login: anyone with write access can edit any comment.
func (f *Fake) EditCommentAs(login string, id int64, body string) error {
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, cs := range f.comments {
		for i := range cs {
			if cs[i].ID == id {
				node := cmp.Or(cs[i].NodeID, fmt.Sprintf("IC_%d", id))
				if f.versions == nil {
					f.versions = map[string][]evidence.BodyVersion{}
				}
				if len(f.versions[node]) == 0 { // GitHub keeps the first text from the first edit on
					f.versions[node] = []evidence.BodyVersion{{At: cs[i].At, Editor: cs[i].Author, Text: cs[i].Body}}
				}
				f.versions[node] = append([]evidence.BodyVersion{{At: now, Editor: login, Text: body}}, f.versions[node]...)
				cs[i].NodeID, cs[i].Body, cs[i].Edited = node, body, true
				return nil
			}
		}
	}
	return fmt.Errorf("comment %d not found", id)
}

// CommentVersions implements the forge's CommentVersions: newest first. A comment nobody edited has none.
func (f *Fake) CommentVersions(_ context.Context, node string) ([]evidence.BodyVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.versionsGone[node] {
		return nil, errors.New("forge: fake: the comment's history is unread")
	}
	return slices.Clone(f.versions[node]), nil
}

// LoseCommentVersions makes CommentVersions fail on node.
func (f *Fake) LoseCommentVersions(node string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.versionsGone == nil {
		f.versionsGone = map[string]bool{}
	}
	f.versionsGone[node] = true
}

// CommentEditor implements the forge's CommentEditor.
func (f *Fake) CommentEditor(_ context.Context, node string) (string, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if vs := f.versions[node]; len(vs) > 0 {
		return vs[0].Editor, vs[0].At, nil
	}
	return "", time.Time{}, nil
}

// RecentComments implements the forge's RecentComments: the newest 50, newest first.
func (f *Fake) RecentComments(_ context.Context, n int) ([]forge.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return newestComments(f.comments[n], 50), nil
}

// AllComments implements the forge's AllComments: every comment, newest first.
func (f *Fake) AllComments(_ context.Context, n int) ([]forge.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return newestComments(f.comments[n], len(f.comments[n])), nil
}

// newestComments returns at most limit comments from the end of an oldest-first store, newest first.
func newestComments(cs []forge.Comment, limit int) []forge.Comment {
	cs = cs[max(len(cs)-limit, 0):]
	out := slices.Clone(cs)
	slices.Reverse(out)
	return out
}

// AddLabels implements the forge's AddLabels, and the labels show on the stored agent pulls, as
// they do on GitHub — a scan that re-reads what an earlier one labelled.
func (f *Fake) AddLabels(_ context.Context, n int, labels ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added[n] = append(f.added[n], labels...)
	f.calls = append(f.calls, fmt.Sprintf("add-labels %d %s", n, strings.Join(labels, ",")))
	if f.labelEvents {
		for _, l := range labels {
			f.events[n] = append(f.events[n], forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: l, At: f.now()})
		}
	}
	if p, ok := f.prs[n]; ok {
		p.Labels = append(slices.Clone(p.Labels), labels...)
		f.prs[n] = p
	}
	for i := range f.agentPulls {
		if f.agentPulls[i].Number == n {
			f.agentPulls[i].Labels = append(f.agentPulls[i].Labels, labels...)
		}
	}
	return nil
}

// RemoveLabel implements the forge's RemoveLabel, and takes n off that label's listing.
func (f *Fake) RemoveLabel(_ context.Context, n int, label string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed[n] = append(f.removed[n], label)
	f.calls = append(f.calls, fmt.Sprintf("remove-label %d %s", n, label))
	f.labeled[label] = slices.DeleteFunc(f.labeled[label], func(i forge.Item) bool { return i.Number == n })
	return nil
}

// PullRequestForBranch implements the forge's PullRequestForBranch.
func (f *Fake) PullRequestForBranch(_ context.Context, branch string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.branches[branch], nil
}

// PullRequestForBranchInto implements the forge's PullRequestForBranchInto: the fake keeps one pull
// request per branch, whatever its base.
func (f *Fake) PullRequestForBranchInto(ctx context.Context, branch, _ string) (int, error) {
	return f.PullRequestForBranch(ctx, branch)
}

// ClosePR implements the forge's ClosePR. The stored pull request, if any, reads CLOSED after it.
func (f *Fake) ClosePR(_ context.Context, n int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed[n] = true
	f.calls = append(f.calls, fmt.Sprintf("close %d", n))
	if p, ok := f.prs[n]; ok {
		p.State = "CLOSED"
		if p.ClosedAt.IsZero() {
			p.ClosedAt = f.now()
		}
		f.prs[n] = p
	}
	return nil
}

// CreateIssue implements the forge's CreateIssue: it records "title\nbody\nlabels: a,b", stores the
// issue as Author's, open, created at Now, numbered from 501 with an id 9000 more, and returns it.
func (f *Fake) CreateIssue(_ context.Context, title, body string, labels []string) (forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return forge.Issue{}, f.createErr
	}
	f.created = append(f.created, title+"\n"+body+"\nlabels: "+strings.Join(labels, ","))
	n := 500 + len(f.created)
	for k := range f.issues { // above every seeded issue: a number is never reused
		n = max(n, k+1)
	}
	i := forge.Issue{Number: n, ID: int64(9000 + n), Title: title, Body: body, State: "OPEN", CreatedAt: f.now(),
		Author: f.author(), Labels: slices.Clone(labels)}
	f.issues[n] = i
	return i, nil
}

// IssuesLabelled implements the forge's IssuesLabelled: every stored issue carrying label, by number.
func (f *Fake) IssuesLabelled(_ context.Context, label string) ([]forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []forge.Issue
	for _, n := range slices.Sorted(maps.Keys(f.issues)) {
		if slices.Contains(f.issues[n].Labels, label) {
			out = append(out, f.issues[n])
		}
	}
	return out, nil
}

// OpenIssuesLabelled implements OpenIssuesLabelled: open stored issues carrying every label in labels.
func (f *Fake) OpenIssuesLabelled(_ context.Context, labels ...string) ([]forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []forge.Issue
	for _, n := range slices.Sorted(maps.Keys(f.issues)) {
		iss := f.issues[n]
		if iss.State != "" && !strings.EqualFold(iss.State, "OPEN") {
			continue
		}
		all := true
		for _, lbl := range labels {
			if !slices.Contains(iss.Labels, lbl) {
				all = false
				break
			}
		}
		if all {
			out = append(out, iss)
		}
	}
	return out, nil
}

// IssuesLabelledSince implements the forge's IssuesLabelledSince; the fake keeps no times, so it
// answers as IssuesLabelled, unless FailLists made it fail.
func (f *Fake) IssuesLabelledSince(ctx context.Context, label string, _ time.Time) ([]forge.Issue, error) {
	f.mu.Lock()
	err := f.listErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.IssuesLabelled(ctx, label)
}

// IssuesByAuthorSince implements the forge's IssuesByAuthorSince: the stored issues login opened
// at or after since (by CreatedAt), oldest first, unless FailLists made it fail.
func (f *Fake) IssuesByAuthorSince(_ context.Context, login string, since time.Time) ([]forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []forge.Issue
	for _, i := range f.issues {
		if i.Author == login && !i.CreatedAt.Before(since) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b forge.Issue) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	return out, nil
}

// OpenIssuesBy implements the forge's OpenIssuesBy: the stored open issues creator opened (anyone
// when ""), oldest created first, unless FailLists made it fail.
func (f *Fake) OpenIssuesBy(_ context.Context, creator string) ([]forge.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []forge.Issue
	for _, i := range f.issues {
		if (i.State == "" || strings.EqualFold(i.State, "OPEN")) && (creator == "" || forge.SameLogin(i.Author, creator)) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b forge.Issue) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	return out, nil
}

// FailLists makes every IssuesLabelledSince and IssuesByAuthorSince fail with err.
func (f *Fake) FailLists(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

// AddSubIssue implements the forge's AddSubIssue: "sub-issue <parent> <id>" in Calls, or FailSubIssues' error.
func (f *Fake) AddSubIssue(_ context.Context, parent int, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("sub-issue %d %d", parent, id))
	return f.subErr
}

// FailSubIssues makes every AddSubIssue fail with err.
func (f *Fake) FailSubIssues(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subErr = err
}

// IssueID implements the forge's IssueID: the stored issue's numeric id, recorded in Calls as
// "issue-id <n>". An issue never stored, or stored without an id, is an error.
func (f *Fake) IssueID(_ context.Context, n int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("issue-id %d", n))
	if i, ok := f.issues[n]; ok && i.ID != 0 {
		return i.ID, nil
	}
	return 0, fmt.Errorf("issue %d: no numeric id", n)
}

// RenderMarkdown implements the forge's RenderMarkdown: an inert page of the escaped text, unless
// SetRender says otherwise. It records what it was asked.
func (f *Fake) RenderMarkdown(_ context.Context, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rendered = append(f.rendered, text)
	if f.render != nil {
		return f.render(text)
	}
	return "<p>" + html.EscapeString(text) + "</p>", nil
}

// SetRender sets what RenderMarkdown answers.
func (f *Fake) SetRender(render func(text string) (string, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.render = render
}

// Rendered is what RenderMarkdown was asked, in order.
func (f *Fake) Rendered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.rendered)
}

// FailCreates makes every CreateIssue fail with err.
func (f *Fake) FailCreates(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createErr = err
}

// FailCloses makes every CloseIssue fail with err.
func (f *Fake) FailCloses(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeErr = err
}

// CloseIssue implements the forge's CloseIssue: the stored issue reads CLOSED, "close-issue n" in Calls.
func (f *Fake) CloseIssue(_ context.Context, n int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closeErr != nil {
		return f.closeErr
	}
	f.calls = append(f.calls, fmt.Sprintf("close-issue %d", n))
	if i, ok := f.issues[n]; ok {
		i.State = "CLOSED"
		i.StateReason = "completed"
		i.ClosedAt = f.now()
		f.issues[n] = i
	}
	return nil
}

// DeleteIssue deletes issue n, as a repository admin does on GitHub: IssueGone answers true for
// it, and a comment or a close on it is refused for good (404).
func (f *Fake) DeleteIssue(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleted == nil {
		f.deleted = map[int]bool{}
	}
	f.deleted[n] = true
	delete(f.issues, n)
}

// MoveIssue transfers issue n to another repository: IssueState then answers Moved.
func (f *Fake) MoveIssue(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.moved == nil {
		f.moved = map[int]bool{}
	}
	f.moved[n] = true
}

// SetClosedBy sets who closed issue or pull request n, as IssueState reports it.
func (f *Fake) SetClosedBy(n int, login string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closedBy == nil {
		f.closedBy = map[int]string{}
	}
	f.closedBy[n] = login
}

// IssueState implements the forge's IssueState: Gone for an issue DeleteIssue removed, Moved for one
// MoveIssue transferred, Closed for an issue whose State is CLOSED and for a pull request that ended.
func (f *Fake) IssueState(_ context.Context, n int) (forge.IssueStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleted[n] {
		return forge.IssueStatus{Gone: true}, nil
	}
	if f.moved[n] {
		return forge.IssueStatus{Moved: true}, nil
	}
	if i, ok := f.issues[n]; ok && strings.EqualFold(i.State, "closed") {
		return forge.IssueStatus{Closed: true, Reason: strings.ToLower(i.StateReason), ClosedAt: i.ClosedAt, ClosedBy: f.closedBy[n]}, nil
	}
	if p, ok := f.prs[n]; ok && p.State != "" && p.State != "OPEN" {
		st := forge.IssueStatus{Closed: true, Reason: "not_planned", ClosedAt: p.ClosedAt, ClosedBy: f.closedBy[n]}
		if p.State == "MERGED" {
			st.Reason, st.ClosedAt = "completed", cmp.Or(p.ClosedAt, p.MergedAt)
		}
		return st, nil
	}
	return forge.IssueStatus{}, nil
}

// CloseIssueNotPlanned implements the forge's CloseIssueNotPlanned, recorded in Calls as
// "close-issue-not-planned <n>"; a deleted issue is refused for good (404).
func (f *Fake) CloseIssueNotPlanned(_ context.Context, n int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleted[n] {
		return &forge.PermanentError{Status: 404, Err: fmt.Errorf("issue %d was deleted", n)}
	}
	f.calls = append(f.calls, fmt.Sprintf("close-issue-not-planned %d", n))
	if i, ok := f.issues[n]; ok {
		i.State = "CLOSED"
		i.StateReason = "not_planned"
		i.ClosedAt = f.now()
		f.issues[n] = i
	}
	return nil
}

// DeleteBranch implements the forge's DeleteBranch, recorded in Calls as "delete-branch <branch>".
func (f *Fake) DeleteBranch(_ context.Context, branch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "delete-branch "+branch)
	delete(f.branches, branch)
	return nil
}

// DeleteFiles implements the forge's DeleteFiles, recorded in Calls as "delete-files <base> <paths,>
// <message>"; it answers the fixed sha DeletedCommit.
func (f *Fake) DeleteFiles(_ context.Context, base string, paths []string, message string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "delete-files "+base+" "+strings.Join(paths, ",")+" "+message)
	return DeletedCommit, nil
}

// DeletedCommit is the commit sha the fake's DeleteFiles answers.
const DeletedCommit = "4444444444444444444444444444444444444444"

// WrittenCommit is the commit sha the fake's WriteFiles answers.
const WrittenCommit = "5555555555555555555555555555555555555555"

// WriteFiles implements the forge's WriteFiles, recorded in Calls as "write-files <base> <paths,>
// <message>"; it answers the fixed sha WrittenCommit.
func (f *Fake) WriteFiles(_ context.Context, base string, files []forge.SkillFile, message string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	paths := make([]string, 0, len(files))
	for _, sf := range files {
		paths = append(paths, sf.Path)
	}
	f.calls = append(f.calls, "write-files "+base+" "+strings.Join(paths, ",")+" "+message)
	return WrittenCommit, nil
}

// CreateBranchAt implements the forge's CreateBranchAt, recorded in Calls as "create-branch-at
// <branch> <sha>"; a branch that already exists answers forge.ErrBranchExists.
func (f *Fake) CreateBranchAt(_ context.Context, branch, sha string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "create-branch-at "+branch+" "+sha)
	if _, ok := f.branches[branch]; ok {
		return forge.ErrBranchExists
	}
	if f.branches == nil {
		f.branches = map[string]int{}
	}
	f.branches[branch] = 0
	return nil
}

// Created are the issues CreateIssue recorded, in order, for tests of what the factory proposed.
func (f *Fake) Created() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.created)
}

// Calls are the label and close calls made, in order ("add-labels 12 a,b", "remove-label 12 a",
// "close 12"), for tests of what must happen before what.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// Closed is whether ClosePR closed n.
func (f *Fake) Closed(n int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed[n]
}

// SetComments replaces a thread's comments, for commands written by other users.
func (f *Fake) SetComments(n int, cs ...forge.Comment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments[n] = slices.Clone(cs)
}

// PullRequest implements the forge's PullRequest.
func (f *Fake) PullRequest(_ context.Context, n int) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.prs[n]
	if !ok {
		return forge.PR{}, fmt.Errorf("pull request %d not found", n)
	}
	return p, nil
}

// SetDraft toggles a stored pull request's Draft flag, simulating "Ready for review" or converting to draft.
func (f *Fake) SetDraft(n int, draft bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.prs[n]; ok {
		p.Draft = draft
		f.prs[n] = p
	}
}

// SetCommits sets pull request n's commits, oldest first, as PullRequestCommits returns them.
func (f *Fake) SetCommits(n int, cs ...forge.Commit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commits[n] = slices.Clone(cs)
}

// SetCommitsTruncated makes PullRequestCommits on n report GitHub's 250-commit cap.
func (f *Fake) SetCommitsTruncated(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commitsCut[n] = true
}

// PullRequestCommits implements the forge's PullRequestCommits. Unset, a pull request's commits
// are its head alone, so a test that never pushes more reads what GitHub would.
func (f *Fake) PullRequestCommits(_ context.Context, n int) ([]forge.Commit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cs, ok := f.commits[n]
	if !ok {
		p, found := f.prs[n]
		if !found {
			return nil, fmt.Errorf("pull request %d not found", n)
		}
		cs = []forge.Commit{{SHA: p.HeadSHA, Author: p.Author, Message: p.HeadMessage}}
	}
	if f.commitsCut[n] {
		return slices.Clone(cs), forge.ErrCommitsTruncated
	}
	return slices.Clone(cs), nil
}

// SetCommit sets the commit Commit returns for sha, with message as its whole message.
func (f *Fake) SetCommit(sha, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bySHA[sha] = forge.Commit{SHA: sha, Message: message}
}

// SetCommitFull sets the commit Commit returns for c.SHA, parents and files included.
func (f *Fake) SetCommitFull(c forge.Commit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bySHA[c.SHA] = c
}

// Commit implements the TaskForge's Commit: an unset sha is an error, as GitHub's 404.
func (f *Fake) Commit(_ context.Context, sha string) (forge.Commit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Commit "+sha)
	c, ok := f.bySHA[sha]
	if !ok {
		return forge.Commit{}, fmt.Errorf("commit %s not found", sha)
	}
	return c, nil
}

type changedFiles struct {
	files []string
	err   error
}

type changedFileStats struct {
	stats []forge.FileStat
	err   error
}

// SetChangedFileStats sets what ChangedFileStats returns for base..head.
func (f *Fake) SetChangedFileStats(base, head string, stats []forge.FileStat, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changedFileStats == nil {
		f.changedFileStats = map[string]changedFileStats{}
	}
	f.changedFileStats[base+".."+head] = changedFileStats{slices.Clone(stats), err}
}

// ChangedFileStats implements the Merger's ChangedFileStats. If SetChangedFileStats was not
// called for base..head, it falls back to SetChangedFiles (0-line modified FileStats).
func (f *Fake) ChangedFileStats(_ context.Context, base, head string) ([]forge.FileStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "ChangedFileStats "+base+".."+head)
	if c, ok := f.changedFileStats[base+".."+head]; ok {
		return slices.Clone(c.stats), c.err
	}
	if c, ok := f.changed[base+".."+head]; ok {
		if c.err != nil {
			return nil, c.err
		}
		out := make([]forge.FileStat, 0, len(c.files))
		for _, p := range c.files {
			out = append(out, forge.FileStat{Path: p, Status: "modified"})
		}
		return out, nil
	}
	return nil, nil
}

// SetChangedFiles sets what ChangedFiles returns for base..head.
func (f *Fake) SetChangedFiles(base, head string, files []string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed[base+".."+head] = changedFiles{slices.Clone(files), err}
}

// ChangedFiles implements the Merger's ChangedFiles: unset, nothing changed.
func (f *Fake) ChangedFiles(_ context.Context, base, head string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "ChangedFiles "+base+".."+head)
	c := f.changed[base+".."+head]
	return slices.Clone(c.files), c.err
}

// SetActivity sets branch's activity, newest first, as BranchActivity returns it.
func (f *Fake) SetActivity(branch string, ps ...forge.Push) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activity[branch] = slices.Clone(ps)
}

// SetActivityErr makes BranchActivity on branch fail with err (ErrActivityTruncated: past the cap).
func (f *Fake) SetActivityErr(branch string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activityErr[branch] = err
}

// BranchActivity implements the forge's BranchActivity. Unset, a branch is its pull request's
// head, created by the pull request's author — the agents App in the reconciler's rigs — at the
// head's committer date, so the push check passes: a test that never calls SetActivity does not
// exercise it (#76's tests do).
func (f *Fake) BranchActivity(_ context.Context, branch string) ([]forge.Push, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.activityErr[branch]; err != nil {
		return slices.Clone(f.activity[branch]), err
	}
	if ps, ok := f.activity[branch]; ok {
		return slices.Clone(ps), nil
	}
	for _, p := range f.prs {
		if p.HeadRef == branch {
			return []forge.Push{{Type: "branch_creation", Actor: p.Author, Before: strings.Repeat("0", 40), After: p.HeadSHA,
				At: p.HeadCommittedAt}}, nil
		}
	}
	return nil, nil
}

// SetChecks sets pull request n's head-commit rollup, as PullRequestChecks returns it.
func (f *Fake) SetChecks(n int, c forge.Checks) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks[n] = c
}

// SetChecksError sets the error PullRequestChecks answers with for pull request n, nil to read the
// rollup again: a merger App that cannot read the checks at all (CD12, fast-follow 6).
func (f *Fake) SetChecksError(n int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.checksErr, n)
		return
	}
	f.checksErr[n] = err
}

// SetCommitChecks sets the check runs sha carries, as CommitChecks returns them.
func (f *Fake) SetCommitChecks(sha string, cs ...forge.Check) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commitChecks[sha] = cs
}

// SetCheckAnnotations sets what CheckAnnotations answers for the check run id, and the error it
// fails with (nil reads them): a revision brief's evidence read, and a merger that cannot make it.
func (f *Fake) SetCheckAnnotations(id int64, as []forge.Annotation, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.annotations[id] = slices.Clone(as)
	if err == nil {
		delete(f.annotationErr, id)
		return
	}
	f.annotationErr[id] = err
}

// SetFiles sets what Files returns: only the files a compare says changed, the base side as of
// the merge base, each side "" when the file is absent there, as an added or deleted file reads
// on GitHub.
func (f *Fake) SetFiles(base, head map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filesBase, f.filesHead = maps.Clone(base), maps.Clone(head)
}

// SetDiffError makes Diff fail with err, such as forge.ErrDiffTooLarge.
func (f *Fake) SetDiffError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.diffErr = err
}

// SetRuns sets the workflow runs WorkflowRuns returns, and each run's findings artifact.
func (f *Fake) SetRuns(runs []forge.WorkflowRun, artifacts map[int64][]byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs, f.artifacts = slices.Clone(runs), maps.Clone(artifacts)
}

// SetMainFiles sets the files FileAt reads, at any ref.
func (f *Fake) SetMainFiles(files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mainFiles = maps.Clone(files)
}

// WorkflowRuns implements the Merger's WorkflowRuns.
func (f *Fake) WorkflowRuns(context.Context, string) ([]forge.WorkflowRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runs), nil
}

// artifactFiles is the file each artifact the factory reads holds.
var artifactFiles = map[string]string{"findings": "findings.json", forge.ProofArtifact: "proof.json"}

// RunArtifact implements the Merger's RunArtifact: the run's artifact as SetRuns gave it, asked
// for by one of artifactFiles' names and its file.
func (f *Fake) RunArtifact(_ context.Context, id int64, name, file string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.proofErr != nil {
		return nil, f.proofErr
	}
	b, ok := f.artifacts[id]
	if !ok || file == "" || artifactFiles[name] != file {
		return nil, fmt.Errorf("forgetest: run %d has no artifact %q: %w", id, name, forge.ErrArtifact)
	}
	return b, nil
}

// FailProofReads makes JobRun and RunArtifact answer err, an outage a retry may get past; nil
// clears it.
func (f *Fake) FailProofReads(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proofErr = err
}

// SetJobRuns sets the workflow run JobRun returns for each Actions job id.
func (f *Fake) SetJobRuns(runs map[int64]forge.WorkflowRun) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobRuns = maps.Clone(runs)
}

// SetForkJobs sets the Actions jobs whose run is a fork's.
func (f *Fake) SetForkJobs(ids ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forkJobs = slices.Clone(ids)
}

// JobRun implements the Merger's JobRun.
func (f *Fake) JobRun(_ context.Context, id int64) (forge.WorkflowRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.proofErr != nil {
		return forge.WorkflowRun{}, f.proofErr
	}
	if slices.Contains(f.forkJobs, id) {
		return forge.WorkflowRun{}, fmt.Errorf("forgetest: job %d: %w", id, forge.ErrForkRun)
	}
	r, ok := f.jobRuns[id]
	if !ok {
		return forge.WorkflowRun{}, fmt.Errorf("forgetest: no job %d: %w", id, forge.ErrArtifact)
	}
	return r, nil
}

// FileAt implements the Merger's FileAt.
func (f *Fake) FileAt(_ context.Context, path, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mainFiles[path], nil
}

// SetFileStats sets the changed-file list Diff returns in place of the one SetFiles implies.
func (f *Fake) SetFileStats(fs ...forge.FileStat) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fileStats = slices.Clone(fs)
}

// Diff implements the Merger's Diff: SetFiles' two sides, and SetFileStats' list, or else the
// one they imply: a side "" is an added or removed file, and each line that differs at its
// position counts as one addition and one deletion. These stats are approximate: tests that
// depend on exact counts set them with SetFileStats.
func (f *Fake) Diff(context.Context, string, string) (forge.Diff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.diffErr != nil {
		return forge.Diff{}, f.diffErr
	}
	d := forge.Diff{Base: maps.Clone(f.filesBase), Head: maps.Clone(f.filesHead), Files: slices.Clone(f.fileStats)}
	if d.Files != nil {
		return d, nil
	}
	paths := slices.Sorted(maps.Keys(d.Base))
	for p := range d.Head {
		if _, ok := d.Base[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	for _, p := range paths {
		b, h := d.Base[p], d.Head[p]
		st := forge.FileStat{Path: p, Status: "modified"}
		switch {
		case b == "":
			st.Status = "added"
		case h == "":
			st.Status = "removed"
		}
		bl, hl := strings.Split(b, "\n"), strings.Split(h, "\n")
		for i := range max(len(bl), len(hl)) {
			if i < len(bl) && i < len(hl) && bl[i] == hl[i] {
				continue
			}
			if i < len(hl) && h != "" {
				st.Additions++
			}
			if i < len(bl) && b != "" {
				st.Deletions++
			}
		}
		d.Files = append(d.Files, st)
	}
	return d, nil
}

// SetOpenPRs sets the open pull requests OpenPullRequests returns.
func (f *Fake) SetOpenPRs(ps ...forge.PRSummary) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open = ps
}

// Armed are the mergings and arming recorded, in order: Merge appends "nodeID sha" — the head
// its merge was pinned to — and EnableAutoMerge the bare nodeID it armed (a revert, §6.4).
func (f *Fake) Armed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.armed)
}

// Disarmed are the node ids DisableAutoMerge was called with, in order.
func (f *Fake) Disarmed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.disarmed)
}

// Reverts are the "<nodeID> <title>" pairs RevertPR was called with, in order.
func (f *Fake) Reverts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reverts)
}

// RefuseMerge makes the next Merge of nodeID fail with err — the race GitHub's merge-time check
// catches between reading the pull request and merging it (R52). One-shot: the merge after it
// runs the fake's own head check.
func (f *Fake) RefuseMerge(nodeID string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refused == nil {
		f.refused = map[string]error{}
	}
	f.refused[nodeID] = err
}

// Merge implements the Merger's Merge. Like GitHub checking the head at merge time (R52), a
// stored pull request whose head is no longer head is refused and stays open: nothing merges
// on a moved head.
func (f *Fake) Merge(_ context.Context, nodeID, head string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.refused[nodeID]; ok {
		delete(f.refused, nodeID)
		return err
	}
	for n, p := range f.prs {
		if p.NodeID != nodeID {
			continue
		}
		if p.HeadSHA != head {
			return fmt.Errorf("forge: fake: %w: %s is at %s, not %s", forge.ErrHeadMoved, nodeID, p.HeadSHA, head)
		}
		p.State, p.MergeCommitSHA, p.MergedBy, p.MergedAt = "MERGED", head, "ogenki-agent-merger[bot]", f.now()
		f.prs[n] = p
		break
	}
	f.armed = append(f.armed, nodeID+" "+head)
	f.gateSeq = append(f.gateSeq, "merge "+nodeID+" "+head)
	return nil
}

// GateSequence is the successful SetStatus and Merge calls, in order: "status <sha> <state>" and
// "merge <nodeID> <sha>", for tests of what the gate posts before it merges.
func (f *Fake) GateSequence() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.gateSeq)
}

// PullRequestChecks implements the Merger's PullRequestChecks.
func (f *Fake) PullRequestChecks(_ context.Context, n int) (forge.Checks, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checksErr[n]; err != nil {
		return forge.Checks{}, err
	}
	c := f.checks[n]
	// A status SetStatus posted on the pull request's head reads back as GitHub's rollup does:
	// state in capitals, the latest of a context replacing the one it supersedes.
	posted := f.statuses[f.prs[n].HeadSHA]
	if len(posted) == 0 {
		return c, nil
	}
	c.Statuses = slices.Clone(c.Statuses)
	for _, s := range posted {
		s.State = strings.ToUpper(s.State)
		if i := slices.IndexFunc(c.Statuses, func(x forge.Status) bool { return x.Context == s.Context }); i >= 0 {
			c.Statuses[i] = s
		} else {
			c.Statuses = append(c.Statuses, s)
		}
	}
	return c, nil
}

// SetStatus implements the Merger's SetStatus: it records the status on sha, and
// PullRequestChecks reads it back on that head; SetStatusError makes it fail.
func (f *Fake) SetStatus(_ context.Context, sha, state, statusContext, description, targetURL string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statusErr != nil {
		return f.statusErr
	}
	if f.statuses == nil {
		f.statuses = map[string][]forge.Status{}
	}
	f.statuses[sha] = append(f.statuses[sha], forge.Status{Context: statusContext, State: state, Description: description, TargetURL: targetURL})
	f.gateSeq = append(f.gateSeq, "status "+sha+" "+state)
	return nil
}

// SetStatusError makes SetStatus fail with err; nil clears it.
func (f *Fake) SetStatusError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusErr = err
}

// Statuses are the commit statuses SetStatus posted on sha, in order.
func (f *Fake) Statuses(sha string) []forge.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.statuses[sha])
}

// CommitChecks implements the Merger's CommitChecks.
func (f *Fake) CommitChecks(_ context.Context, sha string) ([]forge.Check, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.commitChecks[sha]), nil
}

// CheckAnnotations implements the Merger's CheckAnnotations: SetCheckAnnotations' list, or its error.
func (f *Fake) CheckAnnotations(_ context.Context, id int64) ([]forge.Annotation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.annotations[id]), f.annotationErr[id]
}

// CheckRunSummary implements the Merger's CheckRunSummary: SetCheckRunSummary's text, else an error.
func (f *Fake) CheckRunSummary(_ context.Context, id int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runSummaryReads = append(f.runSummaryReads, id)
	s, ok := f.runSummaries[id]
	if !ok {
		return "", fmt.Errorf("forgetest: no check run %d", id)
	}
	return s, nil
}

// SetCheckRunSummary sets what CheckRunSummary answers for the check run id.
func (f *Fake) SetCheckRunSummary(id int64, summary string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.runSummaries == nil {
		f.runSummaries = map[int64]string{}
	}
	f.runSummaries[id] = summary
}

// CheckRunSummaryReads is the check run ids CheckRunSummary was asked for, in order.
func (f *Fake) CheckRunSummaryReads() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.runSummaryReads)
}

// SetAncestors sets the commits each sha descends from (or is), as IsAncestor answers.
func (f *Fake) SetAncestors(sha string, ancestors ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ancestors[sha] = ancestors
}

// IsAncestor implements the Merger's IsAncestor: true when ancestor is sha or one SetAncestors gave.
func (f *Fake) IsAncestor(_ context.Context, ancestor, sha string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ancestor == sha || slices.Contains(f.ancestors[sha], ancestor), nil
}

// RerunCheck implements the Merger's RerunCheck, recording the check run id.
func (f *Fake) RerunCheck(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reruns = append(f.reruns, id)
	return f.rerunFail[id]
}

// FailReruns makes RerunCheck answer err for these check run ids; with none it clears them.
func (f *Fake) FailReruns(err error, ids ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rerunFail = map[int64]error{}
	for _, id := range ids {
		f.rerunFail[id] = err
	}
}

// Reruns are the check run ids RerunCheck was called with, in order.
func (f *Fake) Reruns() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reruns)
}

// EnableAutoMerge implements the Merger's EnableAutoMerge, recording the arming. The expected
// head is the caller's decision, not state the fake keeps.
func (f *Fake) EnableAutoMerge(_ context.Context, nodeID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed = append(f.armed, nodeID)
	return nil
}

// DisableAutoMerge implements the Merger's DisableAutoMerge, recording the disarming.
func (f *Fake) DisableAutoMerge(_ context.Context, nodeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disarmed = append(f.disarmed, nodeID)
	return nil
}

// RevertPR implements the Merger's RevertPR: every call opens the next numbered revert.
func (f *Fake) RevertPR(_ context.Context, of forge.RevertOf) (forge.Revert, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reverts = append(f.reverts, of.NodeID+" "+of.Title)
	n := 900 + len(f.reverts)
	if _, ok := f.prs[n]; !ok { // the revert is a pull request GitHub reads back, as a replay does
		f.prs[n] = forge.PR{Number: n, NodeID: "PR_revert", State: "OPEN", Author: of.By, BaseRef: "main",
			HeadRef: fmt.Sprintf("revert-%d-head", of.Number), HeadSHA: "revhead", Title: of.Title}
	}
	return forge.Revert{Number: n, URL: "https://github.com/Smana/cloud-native-ref/pull/901", NodeID: "PR_revert", HeadSHA: f.prs[n].HeadSHA}, nil
}

// FailLabelReads makes PullsWithLabel answer err; nil clears it.
func (f *Fake) FailLabelReads(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labelErr = err
}

// FailLabelReadsFor makes PullsWithLabel answer err for label alone; nil clears it.
func (f *Fake) FailLabelReadsFor(label string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.labelErrFor == nil {
		f.labelErrFor = map[string]error{}
	}
	f.labelErrFor[label] = err
}

// SetUpdatedAt sets when pull request n last changed, as PullsWithLabel reports it.
func (f *Fake) SetUpdatedAt(n int, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updatedAt == nil {
		f.updatedAt = map[int]time.Time{}
	}
	f.updatedAt[n] = at
}

// PullsWithLabel implements the Merger's PullsWithLabel over the stored pull requests, newest
// number first.
func (f *Fake) PullsWithLabel(_ context.Context, label string) ([]forge.LabelledPull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labelReads = append(f.labelReads, label)
	if f.labelErr != nil {
		return nil, f.labelErr
	}
	if err := f.labelErrFor[label]; err != nil {
		return nil, err
	}
	var out []forge.LabelledPull
	for _, n := range slices.Sorted(maps.Keys(f.prs)) {
		if p := f.prs[n]; slices.ContainsFunc(p.Labels, func(l string) bool { return strings.EqualFold(l, label) }) {
			out = append(out, forge.LabelledPull{Number: n, State: p.State, MergedAt: p.MergedAt, UpdatedAt: f.updatedAt[n], Labels: slices.Clone(p.Labels), LabelsTruncated: p.LabelsTruncated})
		}
	}
	slices.Reverse(out)
	return out, nil
}

// SetReverts sets the repository's pull requests titled Revert: MergedReverts returns the merged.
func (f *Fake) SetReverts(rs ...evidence.Revert) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nativeReverts = rs
}

// RevertsSince is the bound MergedReverts was last asked for.
func (f *Fake) RevertsSince() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.revertsSince
}

// SetRevertsError makes MergedReverts fail with err.
func (f *Fake) SetRevertsError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revertsErr = err
}

// Record implements the forge's Record from n's pull request, comments and label events.
func (f *Fake) Record(_ context.Context, n int) (evidence.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.prs[n]
	if !ok {
		return evidence.PR{}, fmt.Errorf("pull request %d not found", n)
	}
	out := evidence.PR{Number: n, State: p.State, MergedAt: p.MergedAt, LabelEvents: slices.Clone(f.events[n]), EventsCut: f.cut[n]}
	for _, l := range p.Labels {
		out.Labels = append(out.Labels, evidence.Label{Name: l})
	}
	for _, c := range f.comments[n] {
		e := evidence.Comment{Node: c.NodeID, Author: evidence.Actor{Login: c.Author}, CreatedAt: c.At, Body: c.Body}
		if vs := f.versions[c.NodeID]; len(vs) > 0 {
			e.EditedAt, e.Editor = vs[0].At, vs[0].Editor
		}
		out.Comments = append(out.Comments, e)
	}
	return out, nil
}

// SetBodyVersions sets the texts of pull request n, one per edit; unset, reading them fails.
func (f *Fake) SetBodyVersions(n int, vs ...evidence.BodyVersion) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bodies == nil {
		f.bodies = map[int][]evidence.BodyVersion{}
	}
	f.bodies[n] = vs
}

// BodyVersions implements the forge's BodyVersions.
func (f *Fake) BodyVersions(_ context.Context, n int) ([]evidence.BodyVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vs, ok := f.bodies[n]
	if !ok {
		return nil, errors.New("forge: fake: the edit history is unread")
	}
	return slices.Clone(vs), nil
}

// MergedReverts implements the forge's MergedReverts.
func (f *Fake) MergedReverts(_ context.Context, since time.Time) ([]evidence.Revert, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revertsSince = since
	if f.revertsErr != nil {
		return nil, f.revertsErr
	}
	out := slices.DeleteFunc(slices.Clone(f.nativeReverts), func(r evidence.Revert) bool {
		return r.State != "MERGED" || !r.MergedAt.IsZero() && r.MergedAt.Before(since)
	})
	for i := range out {
		out[i].Labels = slices.Clone(out[i].Labels)
		out[i].LabelEvents, out[i].EventsCut = slices.Clone(f.events[out[i].Number]), out[i].EventsCut || f.cut[out[i].Number]
	}
	return out, nil
}

// LabelReads are the labels PullsWithLabel was asked for, in order.
func (f *Fake) LabelReads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.labelReads)
}

// OpenPullRequests implements the forge's OpenPullRequests.
func (f *Fake) OpenPullRequests(context.Context) ([]forge.PRSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.open), nil
}

// NotAFile as a SetFile text makes the read fail with forge.ErrNotAFile (a directory, a symlink).
const NotAFile = "<not-a-file>"

// SetFile sets path's text on the default branch; "!" makes its read fail, NotAFile makes it unreadable for good.
func (f *Fake) SetFile(path, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files == nil {
		f.files = map[string]string{}
	}
	f.files[path] = text
	if text != "!" && text != NotAFile {
		if f.blobs == nil {
			f.blobs = map[string][]byte{}
		}
		f.blobs[fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:40]] = []byte(text)
		f.blobs[BlobSHA([]byte(text))] = []byte(text)
	}
}

// SetBlob registers raw bytes for Blob(ctx, sha).
func (f *Fake) SetBlob(sha string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blobs == nil {
		f.blobs = map[string][]byte{}
	}
	f.blobs[sha] = append([]byte(nil), data...)
}

// Blob returns the bytes previously stored for sha via SetFile or SetBlob.
func (f *Fake) Blob(_ context.Context, sha string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.blobs[sha]
	if !ok {
		return nil, fmt.Errorf("forgetest: blob %s not found", sha)
	}
	return append([]byte(nil), b...), nil
}

// DefaultBranchFile is path's text on the default branch, with a sha derived from it.
func (f *Fake) DefaultBranchFile(_ context.Context, path string) (string, string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	text, ok := f.files[path]
	switch {
	case !ok:
		return "", "", false, nil
	case text == "!":
		return "", "", false, errors.New("forgetest: read failed")
	case text == NotAFile:
		return "", "", false, forge.ErrNotAFile
	}
	return text, fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:40], true, nil
}

// DefaultBranchDir implements the forge's DefaultBranchDir over SetFile's files: the files and
// directories directly under dir ("" is the root), by path. found is false for a directory no
// file is under, the root excepted.
func (f *Fake) DefaultBranchDir(_ context.Context, dir string) ([]forge.DirEntry, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	prefix := ""
	if dir != "" {
		prefix = strings.TrimSuffix(dir, "/") + "/"
	}
	seen := map[string]bool{}
	var out []forge.DirEntry
	for _, p := range slices.Sorted(maps.Keys(f.files)) {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			continue
		}
		e := forge.DirEntry{Path: p, Type: "file"}
		if sub, _, nested := strings.Cut(rest, "/"); nested {
			e = forge.DirEntry{Path: prefix + sub, Type: "dir"}
		}
		if !seen[e.Path] {
			seen[e.Path] = true
			out = append(out, e)
		}
	}
	return out, dir == "" || len(out) > 0, nil
}

// DefaultBranchHead is a sha over SetFile's files: it moves when a file changes, as a commit would.
func (f *Fake) DefaultBranchHead(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := sha256.New()
	for _, p := range slices.Sorted(maps.Keys(f.files)) {
		_, _ = fmt.Fprintf(h, "%d:%s%d:%s", len(p), p, len(f.files[p]), f.files[p])
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:40], nil
}

// BlobSHA is git's blob id of b, as GitHub reports a file's sha.
func BlobSHA(b []byte) string {
	h := sha1.New() //nolint:gosec // git's object id, not a security digest
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(b))
	_, _ = h.Write(b)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// SetFileAt sets path's text at commit sha, with its git blob id; "!" makes its read fail and
// NotAFile makes it unreadable for good, as SetFile's.
func (f *Fake) SetFileAt(sha, path, text string) {
	f.SetFileContentAt(sha, forge.FileContent{Path: path, BlobSHA: BlobSHA([]byte(text)), Bytes: []byte(text), SizeBytes: int64(len(text))})
}

// SetFileContentAt sets fc as what a read of fc.Path at sha answers, verbatim: a test tampers a
// digest, a size or a path with it.
func (f *Fake) SetFileContentAt(sha string, fc forge.FileContent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.atCommit == nil {
		f.atCommit = map[string]forge.FileContent{}
	}
	f.atCommit[sha+":"+fc.Path] = fc
}

// FileAtCommit is path at commit sha: a 40-hex sha only, as GitHub's.
func (f *Fake) FileAtCommit(_ context.Context, sha, path string) (forge.FileContent, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fileReads = append(f.fileReads, sha+":"+path)
	if len(sha) != 40 || strings.Trim(sha, "0123456789abcdef") != "" {
		return forge.FileContent{}, false, fmt.Errorf("forgetest: %q is not a 40-hex commit", sha)
	}
	fc, ok := f.atCommit[sha+":"+path]
	switch {
	case !ok:
		return forge.FileContent{}, false, nil
	case string(fc.Bytes) == "!":
		return forge.FileContent{}, false, errors.New("forgetest: read failed")
	case string(fc.Bytes) == NotAFile:
		return forge.FileContent{}, false, forge.ErrNotAFile
	}
	fc.Bytes = slices.Clone(fc.Bytes)
	return fc, true, nil
}

// FileReads are the FileAtCommit reads, "<sha>:<path>", in order.
func (f *Fake) FileReads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.fileReads)
}

// SetMerged sets the pull requests MergedSince filters by time.
func (f *Fake) SetMerged(ps ...forge.MergedPull) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.merged = ps
}

// FailMergedSince makes MergedSince answer err (forge.ErrMergedTruncated, say); nil clears it.
func (f *Fake) FailMergedSince(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mergedErr = err
}

// TruncateMergedBefore makes MergedSince answer forge.ErrMergedTruncated for a read that starts
// before at, as a busy repository's search of 100 does, and answer from at on; the zero time clears it.
func (f *Fake) TruncateMergedBefore(at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mergedCutoff = at
}

// MergedSince implements the Merger's MergedSince: the set pull requests merged at or after since,
// which the search takes to the second.
func (f *Fake) MergedSince(_ context.Context, since time.Time) ([]forge.MergedPull, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mergedErr != nil {
		return nil, f.mergedErr
	}
	if !f.mergedCutoff.IsZero() && since.Before(f.mergedCutoff) {
		return nil, forge.ErrMergedTruncated
	}
	since = since.Truncate(time.Second)
	var out []forge.MergedPull
	for _, p := range f.merged {
		if !p.MergedAt.Before(since) {
			out = append(out, p)
		}
	}
	return out, nil
}

// MergedBetween implements the Merger's MergedBetween: MergedSince's answer up to to.
// TruncateMergedOver makes a window holding more pull requests answer forge.ErrMergedTruncated.
func (f *Fake) MergedBetween(ctx context.Context, from, to time.Time) ([]forge.MergedPull, error) {
	all, err := f.MergedSince(ctx, from)
	if err != nil {
		return nil, err
	}
	var out []forge.MergedPull
	for _, p := range all {
		if !p.MergedAt.After(to) {
			out = append(out, p)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mergedPage > 0 && len(out) > f.mergedPage {
		return nil, forge.ErrMergedTruncated
	}
	return out, nil
}

// TruncateMergedOver sets the largest window MergedBetween answers; 0 is no bound.
func (f *Fake) TruncateMergedOver(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mergedPage = n
}

// SetPullFiles sets the files of pull request n.
func (f *Fake) SetPullFiles(n int, fs ...forge.FilePatch) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pullFiles == nil {
		f.pullFiles = map[int][]forge.FilePatch{}
	}
	f.pullFiles[n] = fs
}

// FailPullFiles makes PullFiles of pull request n answer err; nil clears it.
func (f *Fake) FailPullFiles(n int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.filesErr == nil {
		f.filesErr = map[int]error{}
	}
	f.filesErr[n] = err
}

// PullFiles implements the Merger's PullFiles; a pull request never set is an error, as
// PullRequest's is.
func (f *Fake) PullFiles(_ context.Context, n int) ([]forge.FilePatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.filesErr[n]; err != nil {
		return nil, err
	}
	fs, ok := f.pullFiles[n]
	if !ok {
		return nil, fmt.Errorf("pull request %d files not set", n)
	}
	return slices.Clone(fs), nil
}

// SetCompareFiles sets what CompareFiles answers for base...head.
func (f *Fake) SetCompareFiles(base, head string, fs ...forge.FilePatch) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.compareFiles == nil {
		f.compareFiles = map[string][]forge.FilePatch{}
	}
	f.compareFiles[base+"..."+head] = fs
}

// CompareFiles implements GitHub's CompareFiles; a pair never set is an error.
func (f *Fake) CompareFiles(_ context.Context, base, head string) ([]forge.FilePatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fs, ok := f.compareFiles[base+"..."+head]
	if !ok {
		return nil, fmt.Errorf("compare %s...%s not set", base, head)
	}
	return slices.Clone(fs), nil
}

// CommitStatus implements GitHub's CommitStatus: the newest status of statusContext SetStatus
// recorded on sha.
func (f *Fake) CommitStatus(_ context.Context, sha, statusContext string) (forge.Status, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ss := f.statuses[sha]
	for i := len(ss) - 1; i >= 0; i-- {
		if ss[i].Context == statusContext {
			return ss[i], true, nil
		}
	}
	return forge.Status{}, false, nil
}

// SetBlame sets the blame ranges of path at the parent of mergeSHA.
func (f *Fake) SetBlame(mergeSHA, path string, rs ...forge.BlameRange) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blame == nil {
		f.blame = map[string][]forge.BlameRange{}
	}
	f.blame[mergeSHA+"\x00"+path] = rs
}

// FailBlame makes BlameAtParent of path at mergeSHA answer err (forge.ErrNoBlame, say); nil clears it.
func (f *Fake) FailBlame(mergeSHA, path string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blameErr == nil {
		f.blameErr = map[string]error{}
	}
	f.blameErr[mergeSHA+"\x00"+path] = err
}

// BlameAtParent implements the Merger's BlameAtParent and counts the call; a file never set has
// nothing to blame: forge.ErrNoBlame.
func (f *Fake) BlameAtParent(_ context.Context, mergeSHA, path string) ([]forge.BlameRange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blameCalls++
	k := mergeSHA + "\x00" + path
	if err := f.blameErr[k]; err != nil {
		return nil, err
	}
	rs, ok := f.blame[k]
	if !ok {
		return nil, forge.ErrNoBlame
	}
	return slices.Clone(rs), nil
}

// BlameCalls is how many times BlameAtParent was called.
func (f *Fake) BlameCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.blameCalls
}

// SetPublic sets what Public answers; a Fake is public until told otherwise.
func (f *Fake) SetPublic(public bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.private = !public
}

// FailPublic makes Public fail with err; nil restores the answer.
func (f *Fake) FailPublic(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publicErr = err
}

// PublicCalls counts the Public calls.
func (f *Fake) PublicCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.publicCalls
}

// Public implements the forge's Public.
func (f *Fake) Public(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publicCalls++
	if f.publicErr != nil {
		return false, f.publicErr
	}
	return !f.private, nil
}

// SetBranchRules sets the status checks BranchRules answers for branch, or its error.
func (f *Fake) SetBranchRules(branch string, rules []forge.RequiredStatus, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.branchRules == nil {
		f.branchRules = map[string]branchRules{}
	}
	f.branchRules[branch] = branchRules{rules: slices.Clone(rules), err: err}
}

// BranchRules implements the forge's BranchRules: a branch SetBranchRules never named has none.
func (f *Fake) BranchRules(_ context.Context, branch string) ([]forge.RequiredStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branchRuleReads++
	r := f.branchRules[branch]
	return slices.Clone(r.rules), r.err
}

// BranchRuleReads is how many times BranchRules was called.
func (f *Fake) BranchRuleReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.branchRuleReads
}

type branchRules struct {
	rules []forge.RequiredStatus
	err   error
}

// SetRepositoryInfo sets what RepositoryInfo answers.
func (f *Fake) SetRepositoryInfo(i forge.RepositoryInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repoInfo = &i
}

// FailRepositoryInfo makes RepositoryInfo fail with err, as an absent App installation does; nil
// restores the answer.
func (f *Fake) FailRepositoryInfo(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repoInfoErr = err
}

// RepositoryInfo implements the forge's RepositoryInfo.
func (f *Fake) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.repoInfoErr != nil {
		return forge.RepositoryInfo{}, f.repoInfoErr
	}
	if f.repoInfo != nil {
		return *f.repoInfo, nil
	}
	vis := "public"
	if f.private {
		vis = "private"
	}
	return forge.RepositoryInfo{FullName: "owner/repo", DefaultBranch: "main", Private: f.private, Visibility: vis}, nil
}

// SetPermission sets login's permission on the repository.
func (f *Fake) SetPermission(login, permission string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.perms == nil {
		f.perms = map[string]string{}
	}
	f.perms[strings.ToLower(login)] = permission
}

// FailPermission makes Permission fail with err; nil restores the answer.
func (f *Fake) FailPermission(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.permErr = err
}

// Permission implements the forge's Permission: "none" for a login never set.
func (f *Fake) Permission(_ context.Context, login string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.permErr != nil {
		return "", f.permErr
	}
	if p, ok := f.perms[strings.ToLower(login)]; ok {
		return p, nil
	}
	return "none", nil
}

// ClosedBy implements evidence.AuditSource.
func (f *Fake) ClosedBy(ctx context.Context, n int) (string, time.Time, error) {
	st, err := f.IssueState(ctx, n)
	return st.ClosedBy, st.ClosedAt, err
}

// Change implements evidence.AuditSource.
func (f *Fake) Change(ctx context.Context, n int) (string, error) {
	fs, err := f.PullFiles(ctx, n)
	if errors.Is(err, forge.ErrDiffTooLarge) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return forge.Fingerprint(fs), nil
}
