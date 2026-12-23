// SPDX-License-Identifier: Apache-2.0

// Package evidence is a class's promotion evidence (merge policy stage 6, MP7): the count
// scripts/shadow-merge-tally.sh makes, in Go, from the same pull request records. Shadow is the
// script's default mode (merged unchanged at the judged head, per reviewer model), Outcomes its
// --outcomes mode (bad mature outcomes and the Clopper-Pearson bound), Evaluate the eligibility
// MP7 sets: enough agreed decisions since the last wrong call. Pure: the caller reads GitHub, and the
// tests read the script's own fixtures.
package evidence

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// Actor is a GitHub login as gh prints it: {"login": ...}.
type Actor struct {
	Login string `json:"login"`
}

// Label is a label as gh prints it.
type Label struct {
	Name string `json:"name"`
	// At is when it was added, zero when not read.
	At time.Time `json:"-"`
}

// Comment is one issue comment of a pull request.
type Comment struct {
	Author    Actor     `json:"author"`
	CreatedAt time.Time `json:"createdAt"`
	Body      string    `json:"body"`
	// Node is its GraphQL id, which its versions are read by.
	Node string `json:"-"`
	// EditedAt and Editor are the last edit: zero when nobody edited it, "" for an account that is gone.
	EditedAt time.Time `json:"-"`
	Editor   string    `json:"-"`
	// Unread is SettleComments': what the factory wrote here cannot be read, so Body is empty.
	Unread bool `json:"-"`
}

// PR is a pull request in `gh pr list --json number,headRefOid,mergedBy,mergedAt,labels,comments`
// shape, the script's input.
type PR struct {
	Number int `json:"number"`
	// State is GitHub's, "" (a fixture's) read as MERGED.
	State          string    `json:"state,omitempty"`
	HeadRefOid     string    `json:"headRefOid"`
	BaseRefName    string    `json:"baseRefName,omitempty"`
	MergeCommitOid string    `json:"mergeCommitOid,omitempty"`
	MergedBy       *Actor    `json:"mergedBy"`
	MergedAt       time.Time `json:"mergedAt"`
	Labels         []Label   `json:"labels"`
	Comments       []Comment `json:"comments"`
	// Approvals are the approving reviews, each on the commit it approved.
	Approvals []Approval `json:"approvals,omitempty"`
	// Requests are the reviews that request changes, each on the commit it was made on; the settled
	// Source leaves out those a maintainer dismissed.
	Requests []Request `json:"requests,omitempty"`
	// LabelEvents are who added and removed its labels, oldest first. EventsCut: older events, or some
	// requests for changes, are unread.
	LabelEvents []LabelEvent `json:"-"`
	EventsCut   bool         `json:"-"`
	// Audit is SettleAudit's: what became of the audit of this ended pull request.
	Audit *Audit `json:"-"`
	// CommentsCut: more comments than are read, or one of the factory's is Unread, so a decision or a
	// follow-up may be missing.
	CommentsCut bool `json:"-"`
}

func (p PR) merged() bool { return p.State == "" || p.State == stateMerged }

// Approval is one approving review of a pull request.
type Approval struct {
	Login       string    `json:"login"`
	Commit      string    `json:"commit"`
	SubmittedAt time.Time `json:"submittedAt"`
}

// Request is one review of a pull request that requests changes, and who dismissed it, "" for an
// account that is gone.
type Request struct {
	Login       string    `json:"login"`
	Commit      string    `json:"commit"`
	SubmittedAt time.Time `json:"submittedAt"`
	Dismissed   bool      `json:"dismissed,omitempty"`
	DismissedBy string    `json:"dismissedBy,omitempty"`
}

// Revert is a pull request titled "Revert", any state: GitHub's revert body or the merger's
// factory/revert-of:#<n> label names what it reverts.
type Revert struct {
	Number   int       `json:"number"`
	Body     string    `json:"body"`
	Labels   []Label   `json:"labels"`
	State    string    `json:"state"`
	MergedAt time.Time `json:"mergedAt"`
	// EditedAt and Editor are the last edit of Body: zero when nobody edited it, "" for an account
	// that is gone.
	EditedAt time.Time `json:"lastEditedAt"`
	Editor   string    `json:"editor"`
	// LabelEvents and EventsCut are a PR's. Unread is SettleReverts': who changed it, or its text as it
	// was merged, cannot be read, so it may hide a wrong call.
	LabelEvents []LabelEvent `json:"-"`
	EventsCut   bool         `json:"-"`
	Unread      bool         `json:"-"`
}

// Logins are the factory App's full comment author, the merger App's merge actor, and the
// repository's maintainers. A nil Maintainers keeps the legacy replay's actor rule; a non-nil
// list admits only those maintainers' merges as clean evidence.
type Logins struct {
	Factory, Merger string
	Maintainers     []string
	// Bots are the logins an adopted class adopts (Renovate): a merge one of them makes itself is
	// nobody's decision, unless a maintainer had approved it.
	Bots []string
}

// login is the script's: lowercased, without app/ or [bot].
func login(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "app/")
	return strings.TrimSuffix(s, "[bot]")
}

func (p PR) labelled(name string) bool {
	return slices.ContainsFunc(p.Labels, func(l Label) bool { return l.Name == name })
}

// The labels and markers the script reads.
const (
	labelDrill       = "factory/drill"
	labelRevertOf    = "factory/revert-of:#"
	labelFollowUpOf  = "factory/follow-up-of:#"
	labelMerged      = "factory/merged:"
	labelAutoMerged  = "factory/auto-merged:"
	labelRegression  = "factory/monitor:regression"
	labelApproved    = "factory/approved-merge"
	stateClosed      = "CLOSED"
	stateMerged      = "MERGED"
	verdictHealthy   = "healthy"
	verdictRegressed = "regression"
)

// The factory writes each marker on a line of its own. One inside a line is text the comment quotes,
// such as a name from a rendered proof, and is none of the factory's.
var (
	wouldArm = regexp.MustCompile(`(?m)^<!-- agent-factory scope=[^ ]* event=would-arm-[0-9]+ head=([0-9a-f]+)`)
	// readyRecord is a decision record that merges or would have merged, and the commit it judged.
	readyRecord = regexp.MustCompile(`(?m)^<!-- agent-factory-decision head=([0-9a-f]+) class=[a-z0-9-]+ decision=(?:shadow:shadow_would_arm|arm:armed)`)
	monitor     = regexp.MustCompile(`(?m)^<!-- agent-factory scope=[^ ]* event=monitor-[0-9]+ verdict=([a-z]+)`)
	record      = regexp.MustCompile(`(?m)^<!-- agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+) files=([0-9]+|-)/([0-9]+) lines=([0-9]+|-)/([0-9]+) .*reviewer=([^ ]+)(?: [a-z_]+=[^ ]+)* -->`)
)

// revertLine is the line GitHub's Revert button writes in the body. scripts/public-record.py reads the
// same one: scripts/testdata/reverts/bodies.json holds the cases of both.
var revertLine = regexp.MustCompile(`(?m)^ *Reverts ([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([0-9]+)`)

// targets are the pull requests r reverts.
func (r Revert) targets(repo string) []int {
	var out []int
	for _, m := range revertLine.FindAllStringSubmatch(r.Body, -1) {
		if n, err := strconv.Atoi(m[2]); err == nil && strings.EqualFold(m[1], repo) {
			out = append(out, n)
		}
	}
	return append(out, numbered(r.Labels, labelRevertOf)...)
}

// numbered are the pull requests ls name after prefix.
func numbered(ls []Label, prefix string) []int {
	var out []int
	for _, l := range ls {
		if n, err := strconv.Atoi(strings.TrimPrefix(l.Name, prefix)); strings.HasPrefix(l.Name, prefix) && err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (r Revert) drill() bool {
	return slices.ContainsFunc(r.Labels, func(l Label) bool { return l.Name == labelDrill })
}

// Reverted are the pull requests of repo a merged revert took back, drills aside, and when: the
// newest time of several. The breaker reads GitHub's own reverts by this rule too.
func Reverted(reverts []Revert, repo string) map[int]time.Time {
	out := map[int]time.Time{}
	for _, r := range reverts {
		if r.State != stateMerged || r.drill() {
			continue
		}
		for _, n := range r.targets(repo) {
			if at, ok := out[n]; !ok || r.MergedAt.After(at) {
				out[n] = r.MergedAt
			}
		}
	}
	return out
}

// drills are the pull requests an open or merged drill reverts (AM6).
func drills(reverts []Revert, repo string) map[int]bool {
	out := map[int]bool{}
	for _, r := range reverts {
		if r.State == stateClosed || !r.drill() {
			continue
		}
		for _, n := range r.targets(repo) {
			out[n] = true
		}
	}
	return out
}

// by is whether author is the factory. A full configured bot login is compared exactly. The bare login
// accepted by legacy replay fixtures keeps the old normalized comparison; production configuration
// always supplies the full bot login.
func by(author, factory string) bool {
	if strings.HasSuffix(factory, "[bot]") {
		return strings.EqualFold(author, factory)
	}
	return login(author) == login(factory)
}

// own are the factory's comments of p matching re, oldest first; the newest is the last.
func own(p PR, factory string, re *regexp.Regexp) []Comment {
	var out []Comment
	for _, c := range p.Comments {
		if by(c.Author.Login, factory) && re.MatchString(c.Body) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

type classRecord struct {
	comment Comment
	marker  string
	match   []string
	// handOff is why the decision went to a person, by the event that carried it: on the deciding
	// policy's record only.
	handOff string
}

// newestRecord is the newest record for class in which the gate judged, wherever it sits in a
// comment's per-policy lines: the last of several in one comment. A maintainer_approved record (arm: or human:) says a person decided,
// not the gate, so it hides no earlier one.
func newestRecord(p PR, class, factory string) *classRecord {
	comments := own(p, factory, record)
	for i := len(comments) - 1; i >= 0; i-- {
		for _, e := range slices.Backward(decision.Entries(comments[i].Body)) {
			for j, r := range slices.Backward(e.Records) {
				m := record.FindStringSubmatch(r)
				if m == nil || m[2] != class || m[4] == "maintainer_approved" {
					continue
				}
				out := &classRecord{comment: comments[i], marker: m[0], match: m}
				if h := handOff.FindStringSubmatch(e.Event); h != nil && j == 0 {
					out.handOff = h[1]
				}
				return out
			}
		}
	}
	return nil
}

// wouldMerge: the policy would have merged the commit r judged: in shadow, or live.
func (r *classRecord) wouldMerge() bool {
	return r != nil && (r.match[3] == "shadow" && r.match[4] == "shadow_would_arm" || r.match[3] == "arm" && r.match[4] == "armed")
}

var resolved = regexp.MustCompile(` resolved=([0-9a-f]+)`)

func (r *classRecord) resolvedHash() string {
	if r == nil {
		return ""
	}
	m := resolved.FindStringSubmatch(r.marker)
	if m == nil {
		return ""
	}
	return m[1]
}

// Reviewer is one reviewer model's share of the judged pull requests (AM10).
type Reviewer struct {
	Model           string `json:"model"`
	MergedUnchanged int    `json:"mergedUnchanged"`
	Changed         int    `json:"changed"`
}

// WrongCall is a decision found wrong: the pull request it was made on, how, and when.
type WrongCall struct {
	PullRequest int       `json:"pullRequest"`
	Kind        string    `json:"kind"`
	At          time.Time `json:"at"`
}

// The kinds of a wrong call.
const (
	WrongReverted  = "reverted"
	WrongRequested = "changes_requested"
	WrongRegressed = "regression"
	WrongFollowUp  = "follow_up"
	WrongReported  = "reported" // a maintainer's factory/wrong (CS6)
	WrongAudit     = "audit"    // an audited pull request closed, or merged as another change (CS4)
)

// wrongCalls are class's wrong calls on p, each at its own time and whatever version of the policy
// made it. This is the one place that says what a wrong call is: a new kind (a label a maintainer
// sets, say) is one more block here, and an example in testdata/examples.json.
//
// A maintainer requested changes on a commit the policy would have merged: a later approval takes it
// back no more than a later push. Or the commit it would have merged, or merged alone, was merged,
// whoever merged it, and reverted. A follow-up fix or a regression of the main branch is one only for a
// merge the policy made alone: any other merge is judged by what a maintainer says of it (EP4).
// reverted and followed are when, by merge. A pull request closed, or merged at another commit, is none.
func wrongCalls(p PR, class string, l Logins, reverted, followed map[int]time.Time) []WrongCall {
	var out []WrongCall
	wrong := func(kind string, at time.Time) {
		out = append(out, WrongCall{PullRequest: p.Number, Kind: kind, At: at})
	}
	for _, r := range requested(p, class, l) {
		wrong(WrongRequested, r.SubmittedAt)
	}
	audit := p.auditOf(class)
	changed := audit.changed()
	if changed {
		wrong(WrongAudit, audit.At)
	}
	rec := newestRecord(p, class, l.Factory)
	alone := p.labelled(labelAutoMerged + class)
	its := alone || audit != nil || rec.wouldMerge() && rec.match[1] == p.HeadRefOid
	if !p.merged() { // a maintainer's call on an audit stands however it ended
		if i := slices.IndexFunc(p.Labels, func(l Label) bool { return l.Name == LabelWrong }); audit != nil && i >= 0 && !changed {
			wrong(WrongReported, p.Labels[i].At)
		}
		return out
	}
	if !its {
		return out
	}
	if at, ok := reverted[p.Number]; ok {
		wrong(WrongReverted, at)
	}
	if i := slices.IndexFunc(p.Labels, func(l Label) bool { return l.Name == LabelWrong }); i >= 0 && !changed {
		wrong(WrongReported, p.Labels[i].At) // when the call was made, as Settle leaves it
	}
	if !alone {
		return out
	}
	if at, ok := followed[p.Number]; ok {
		wrong(WrongFollowUp, at)
	}
	verdict, at := verdictOf(p, l)
	i := slices.IndexFunc(p.Labels, func(l Label) bool { return l.Name == labelRegression })
	if verdict != verdictRegressed && i >= 0 && !p.Labels[i].At.IsZero() {
		at = p.Labels[i].At // no verdict says when: the label does
	}
	if i >= 0 || verdict == verdictRegressed {
		wrong(WrongRegressed, at)
	}
	return out
}

// auditOf is class's audit of p, nil for none.
func (p PR) auditOf(class string) *Audit {
	if p.Audit == nil || p.Audit.Class != class {
		return nil
	}
	return p.Audit
}

// changed: the maintainer's answer disagreed, and they did not take that back.
func (a *Audit) changed() bool { return a != nil && a.Result == AuditChanged && !a.TakenBack }

// judged are the commits of p class would have merged, in any of its records.
func judged(p PR, class string, l Logins) map[string]bool {
	out := map[string]bool{}
	for _, c := range own(p, l.Factory, record) {
		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
			if m[2] == class && (&classRecord{match: m}).wouldMerge() {
				out[m[1]] = true
			}
		}
	}
	return out
}

// asksAbout is whether a record on p asks a maintainer about class's merge (CS4).
func asksAbout(p PR, class string, l Logins) bool {
	return slices.ContainsFunc(own(p, l.Factory, record), func(c Comment) bool {
		return slices.ContainsFunc(record.FindAllStringSubmatch(c.Body, -1), func(m []string) bool {
			return m[2] == class && m[3] == "human" && m[4] == auditReason
		})
	})
}

// requested are the maintainers' requests for changes on a commit of p class would have merged.
func requested(p PR, class string, l Logins) []Request {
	var out []Request
	commits := judged(p, class, l)
	for _, r := range p.Requests {
		if commits[r.Commit] && l.maintainer(r.Login) {
			out = append(out, r)
		}
	}
	return out
}

// verdictOf is the newest verdict of the watch on p's merge and when it was posted, "none" at the
// merge when there is none.
func verdictOf(p PR, l Logins) (string, time.Time) {
	v := own(p, l.Factory, monitor)
	if len(v) == 0 {
		return "none", p.MergedAt
	}
	last := v[len(v)-1]
	return monitor.FindStringSubmatch(last.Body)[1], last.CreatedAt
}

// Agreement is a pull request whose merge agreed with the policy, and when it merged.
type Agreement struct {
	PullRequest int
	At          time.Time
}

// ShadowTally is what became of the pull requests a policy would have merged, over the whole
// lookback: Evaluate counts from the last wrong call.
type ShadowTally struct {
	// MergedUnchanged are the agreed decisions; Reverted the ones reverted since. Changed merged at
	// another commit and Closed did not merge: neither costs the policy anything, unless Maku asked about
	// it (CS4), when either is a wrong call and counts as Changed.
	MergedUnchanged int `json:"mergedUnchanged"`
	Changed         int `json:"changed"`
	// Audited are the MergedUnchanged a maintainer was asked about, of a policy that was live.
	Audited  int `json:"audited,omitempty"`
	Closed   int `json:"closed,omitempty"`
	Reverted int `json:"reverted"`
	// Reported merged as judged and was then called wrong by a maintainer: no agreement either.
	Reported int `json:"reported,omitempty"`
	// Requested merged unchanged after a maintainer requested changes on that very commit: a wrong call,
	// so no agreement.
	Requested  int        `json:"requested,omitempty"`
	AutoMerged int        `json:"autoMerged"`
	Drill      int        `json:"drill"`
	Reviewers  []Reviewer `json:"reviewers"`
	// Refused and RefusedMergedUnchanged are --strictness: the newest decisions a class row refused
	// (approval records skipped, as newestRecord does),
	// and those a human then merged unchanged at that head (the gate's too-strict side).
	Refused                int `json:"refused"`
	RefusedMergedUnchanged int `json:"refusedMergedUnchanged"`
	// UnknownVersion is the agreed decisions left out, a maintainer's merges and approvals alike,
	// because the version of the policy they were made under is not known.
	UnknownVersion int `json:"unknownVersion,omitempty"`
	// ByGeneration splits MergedUnchanged and Changed by the policy generation each decision was
	// made under (Q6): a bound class's records, newest generation first, then the ones made
	// before the binding (no repogen=, PR13). The card shows it; Evaluate counts them all.
	ByGeneration []GenerationCount `json:"byGeneration,omitempty"`
	// Judged and Drilled are the pull request numbers, for the drill check.
	Judged  []int `json:"-"`
	Drilled []int `json:"-"`
	// Agreed are the MergedUnchanged pull requests, Wrong the wrong calls on the ones read here.
	Agreed []Agreement `json:"-"`
	Wrong  []WrongCall `json:"-"`
	// Unread are the pull requests this policy judged or merged, and the follow-ups of its merges, whose
	// events or comments are not all read.
	Unread []int `json:"-"`
}

// GenerationCount is one policy generation's share of the shadow decisions, or, Before, the share
// decided before the class was bound.
type GenerationCount struct {
	Generation      int64 `json:"generation,omitempty"`
	Before          bool  `json:"before,omitempty"`
	MergedUnchanged int   `json:"mergedUnchanged"`
	Changed         int   `json:"changed"`
}

var (
	policyGen = regexp.MustCompile(` policygen=([0-9]+)`)
	repoGen   = regexp.MustCompile(` repogen=[0-9]+`)
)

// generationOf is the bucket a would-arm comment's record falls in: its policygen= when the record
// names repogen= (a bound class's decision), before otherwise.
func generationOf(body string) GenerationCount {
	m := record.FindString(body)
	if m == "" || !repoGen.MatchString(m) {
		return GenerationCount{Before: true}
	}
	g := policyGen.FindStringSubmatch(m)
	if g == nil {
		return GenerationCount{Before: true}
	}
	n, _ := strconv.ParseInt(g[1], 10, 64)
	return GenerationCount{Generation: n}
}

// Shadow counts prs as the legacy tally does, without a resolved-policy comparison.
func Shadow(prs []PR, reverts []Revert, class, repo string, l Logins) ShadowTally {
	return shadow(prs, reverts, class, repo, l, policyVersion{})
}

// ShadowUnder counts only evidence earned under current or a version at least as loose. known maps
// previously observed resolved hashes to their classes; an unknown hash fails closed. A wrong call
// counts whatever version made it.
func ShadowUnder(prs []PR, reverts []Revert, class, repo string, current config.Class, known map[string]config.Class, l Logins) ShadowTally {
	return shadow(prs, reverts, class, repo, l, policyVersion{current: current, known: known, check: true})
}

type policyVersion struct {
	current config.Class
	known   map[string]config.Class
	check   bool
}

// allows is whether r was made under the current policy or a version at least as loose; unknown,
// that the version it was made under is not known.
func (v policyVersion) allows(r *classRecord) (ok, unknown bool) {
	if !v.check {
		return true, false
	}
	h := r.resolvedHash()
	if h != "" && h == config.ShortHash(config.ResolvedHash(v.current)) {
		return true, false
	}
	old, known := v.known[h]
	if !known {
		return false, true
	}
	old.Live, old.Shadow = v.current.Live, v.current.Shadow // the hash leaves the mode out, so does this
	return mergepolicy.ClassChange(old, v.current).Kind != mergepolicy.KindRelaxation, false
}

func (l Logins) maintainer(login string) bool {
	return slices.ContainsFunc(l.Maintainers, func(m string) bool { return strings.EqualFold(login, m) })
}

func maintainerMerge(p PR, l Logins) bool {
	return p.MergedBy != nil && l.maintainer(p.MergedBy.Login)
}

// approvedMerge: the merger made p's merge on a maintainer's approval (maintainerApproved) and
// labelled it so.
func approvedMerge(p PR, l Logins) bool {
	return p.MergedBy != nil && login(p.MergedBy.Login) == login(l.Merger) && p.labelled(labelApproved) && maintainerApproved(p, l)
}

// maintainerApproved: a maintainer approved the very commit merged, before the merge. An approval of
// an earlier commit is not one, nor is one given after: nobody judged this head when it merged.
func maintainerApproved(p PR, l Logins) bool {
	return slices.ContainsFunc(p.Approvals, func(a Approval) bool {
		return a.Commit == p.HeadRefOid && !a.SubmittedAt.IsZero() && !a.SubmittedAt.After(p.MergedAt) && l.maintainer(a.Login)
	})
}

// unattended: nobody decided p's merge. The merger made it with no maintainer's approval, or an
// adopted author merged its own pull request, with no maintainer's approval, at a commit the gate
// would have merged. Merged at another commit, it says nothing about the gate.
func unattended(p PR, l Logins) bool {
	if p.MergedBy == nil || p.labelled(labelApproved) {
		return false
	}
	if login(p.MergedBy.Login) == login(l.Merger) {
		return !maintainerApproved(p, l)
	}
	return botMerged(p, l) && judgedReady(p, l) && !maintainerApproved(p, l)
}

// botMerged: an adopted author merged its own pull request.
func botMerged(p PR, l Logins) bool {
	return p.MergedBy != nil && slices.ContainsFunc(l.Bots, func(b string) bool { return login(p.MergedBy.Login) == login(b) })
}

// judgedReady: the gate would have merged p at the very commit merged, by a decision record or by a
// would-arm comment from before the records.
func judgedReady(p PR, l Logins) bool {
	for _, re := range []*regexp.Regexp{readyRecord, wouldArm} {
		for _, c := range own(p, l.Factory, re) {
			for _, m := range re.FindAllStringSubmatch(c.Body, -1) {
				if m[1] == p.HeadRefOid {
					return true
				}
			}
		}
	}
	return false
}

func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version policyVersion) ShadowTally {
	rev, drilled := Reverted(reverts, repo), drills(reverts, repo)
	var t ShadowTally
	models := map[string]*Reviewer{}
	gens := map[GenerationCount]*GenerationCount{}
	seen := map[int]bool{}
	for _, p := range prs {
		if seen[p.Number] { // two author searches can return one
			continue
		}
		seen[p.Number] = true
		t.Wrong = append(t.Wrong, wrongCalls(p, class, l, rev, nil)...)
		if p.CommentsCut || p.EventsCut && (p.labelled(labelAutoMerged+class) || len(judged(p, class, l)) > 0 || asksAbout(p, class, l) || p.labelled(auditLabelPrefix+class)) {
			t.Unread = append(t.Unread, p.Number)
		}
		if p.CommentsCut { // its newest decision may be the one missing: no agreement
			continue
		}
		if a := p.auditOf(class); a != nil {
			t.audit(p, a, l, version, rev, drilled, models, gens)
			continue
		}
		if !p.merged() {
			if rec := newestRecord(p, class, l.Factory); p.State == stateClosed && rec.wouldMerge() {
				ok, _ := version.allows(rec)
				t.Closed += b2i(ok)
			}
			continue
		}
		t.strictness(p, class, l)
		by := ""
		if p.MergedBy != nil {
			by = login(p.MergedBy.Login)
		}
		auto := by == login(l.Merger) && !approvedMerge(p, l)
		theirs := by == login(l.Merger) || l.Maintainers == nil || maintainerMerge(p, l)
		// An adopted author's merge a maintainer approved is their decision too, on the commit judged.
		if !theirs && (!botMerged(p, l) || !maintainerApproved(p, l)) {
			continue
		}
		rec := newestRecord(p, class, l.Factory)
		var last Comment
		var head, model, marker string
		if rec != nil {
			if rec.match[3] != "shadow" || rec.match[4] != "shadow_would_arm" {
				continue
			}
			if ok, unknown := version.allows(rec); !ok {
				_, undone := rev[p.Number]
				undone = undone || p.labelled(LabelWrong)
				t.UnknownVersion += b2i(unknown && !auto && !undone && p.HeadRefOid == rec.match[1])
				continue
			}
			last, head, model, marker = rec.comment, rec.match[1], rec.match[9], rec.marker
		} else {
			if version.check {
				continue
			}
			mine := own(p, l.Factory, wouldArm)
			if len(mine) == 0 {
				continue
			}
			last = mine[len(mine)-1]
			if !strings.Contains(last.Body, "would auto-merge: `"+class+"`") {
				continue
			}
			head, marker = wouldArm.FindStringSubmatch(last.Body)[1], last.Body
			model = "-"
			if m := record.FindStringSubmatch(last.Body); m != nil {
				model = m[9]
			}
		}
		if !theirs && p.HeadRefOid != head {
			continue
		}
		t.Judged = append(t.Judged, p.Number)
		if drilled[p.Number] {
			t.Drill++
			t.Drilled = append(t.Drilled, p.Number)
		}
		r := models[model]
		if r == nil {
			r = &Reviewer{Model: model}
			models[model] = r
		}
		_, undone := rev[p.Number]
		switch {
		case auto:
			t.AutoMerged++
		case undone:
			t.Reverted++
		case p.HeadRefOid == head && p.labelled(LabelWrong):
			t.Reported++
		case p.HeadRefOid == head && slices.ContainsFunc(requested(p, class, l), func(r Request) bool { return r.Commit == head }):
			t.Requested++
		case p.HeadRefOid == head:
			t.MergedUnchanged++
			r.MergedUnchanged++
			bucket(gens, marker).MergedUnchanged++
			t.Agreed = append(t.Agreed, Agreement{PullRequest: p.Number, At: p.MergedAt})
		default:
			t.Changed++
			r.Changed++
			bucket(gens, marker).Changed++
		}
	}
	for _, g := range gens {
		t.ByGeneration = append(t.ByGeneration, *g)
	}
	slices.SortFunc(t.ByGeneration, func(a, b GenerationCount) int { // newest first, before last
		if a.Before != b.Before {
			if a.Before {
				return 1
			}
			return -1
		}
		return cmp.Compare(b.Generation, a.Generation)
	})
	for _, m := range slices.Sorted(maps.Keys(models)) {
		if m != "-" {
			t.Reviewers = append(t.Reviewers, *models[m])
		}
	}
	return t
}

// audit counts an audited pull request on the first thing Maku asked about it: agreed, a disagreement,
// or nothing. A disagreement needs no merge; an agreement is a merge of that commit nobody calls wrong.
func (t *ShadowTally) audit(p PR, a *Audit, l Logins, version policyVersion, rev map[int]time.Time, drilled map[int]bool,
	models map[string]*Reviewer, gens map[GenerationCount]*GenerationCount) {
	_, undone := rev[p.Number]
	undone = undone && p.merged()
	wrong := undone || p.labelled(LabelWrong)
	if len(a.Records) == 0 {
		// Somebody deleted Maku's question: it may hide the answer of a merge that would be one. A wrong call,
		// taken back or not, is said without it, and a question posted late about that very change excuses it.
		if a.ByMerger && a.Answerable && !wrong && !a.TakenBack && !a.Excused {
			t.Unread = append(t.Unread, p.Number)
		}
		return
	}
	first := a.Records[0]
	rec := &classRecord{comment: first.comment, marker: first.Line, match: first.match}
	if !a.changed() && !wrong && (a.Result != AuditAgreed || !p.merged()) {
		return
	}
	if ok, unknown := version.allows(rec); !ok {
		t.UnknownVersion += b2i(unknown && !a.changed() && !wrong)
		return
	}
	t.Judged = append(t.Judged, p.Number)
	if drilled[p.Number] {
		t.Drill++
		t.Drilled = append(t.Drilled, p.Number)
	}
	model := rec.match[9]
	r := models[model]
	if r == nil {
		r = &Reviewer{Model: model}
		models[model] = r
	}
	switch {
	case a.changed():
		t.Changed++
		r.Changed++
		bucket(gens, first.Line).Changed++
	case undone:
		t.Reverted++
	case p.labelled(LabelWrong):
		t.Reported++
	default: // a request for changes is no answer: what is merged or closed in the end is (CS4)
		t.MergedUnchanged++
		t.Audited++
		r.MergedUnchanged++
		bucket(gens, first.Line).MergedUnchanged++
		t.Agreed = append(t.Agreed, Agreement{PullRequest: p.Number, At: p.MergedAt})
	}
}

func bucket(gens map[GenerationCount]*GenerationCount, body string) *GenerationCount {
	k := generationOf(body)
	if gens[k] == nil {
		c := k
		gens[k] = &c
	}
	return gens[k]
}

// strictRows are the class rows whose refusal --strictness counts.
var strictRows = []string{"patch_too_large", "file_not_allowed", "file_protected", "file_added_or_deleted", "class_mismatch",
	"holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red",
	"proof_red", "proof_unreadable", "proof_unseen", "proof_fields"}

var handOff = regexp.MustCompile(`(?m)^<!-- agent-factory scope=[^ ]* event=human-([a-z_]+)-[0-9]+`)

// strictness counts p as --strictness does: its newest factory decision record, maintainer_approved
// ones skipped (a person decided there, not the gate; the script's --replay skips them too), when it is
// class's, refused by a class row (a hand-off takes the reason its event names).
func (t *ShadowTally) strictness(p PR, class string, l Logins) {
	r := newestRecord(p, class, l.Factory)
	if r == nil {
		return
	}
	m := r.match
	verdict, reason := m[3], m[4]
	if r.handOff != "" {
		verdict, reason = "human", r.handOff
	}
	if verdict != "human" || !slices.Contains(strictRows, reason) {
		return
	}
	t.Refused++
	if p.HeadRefOid == m[1] && (p.MergedBy == nil || login(p.MergedBy.Login) != login(l.Merger)) {
		t.RefusedMergedUnchanged++
	}
}

// OutcomeTally is the script's --outcomes mode: what became of the class's merges.
type OutcomeTally struct {
	Merges int `json:"merges"`
	// Alone are the Merges nobody decided, of any age.
	Alone        *int `json:"alone,omitempty"`
	Mature       int  `json:"mature"`
	Conclusive   int  `json:"conclusive"`
	Inconclusive int  `json:"inconclusive"`
	Bad          int  `json:"bad"`
	Reverted     int  `json:"reverted"`
	FollowUp     int  `json:"followUp"`
	Regression   int  `json:"regression"`
	Drill        int  `json:"drill"`
	// Unattended is the share of these merges that nobody decided, drills apart.
	Unattended Unattended `json:"unattended"`
	// Numbers and Drilled are the merges' numbers, for the drill check.
	Numbers []int `json:"-"`
	Drilled []int `json:"-"`
	// Silent are the mature merges with no verdict comment, not reverted and not drilled: no watch
	// finished, and the reconciler recovers their verdict from GitHub. A follow-up or regression label
	// keeps a merge here: it is bad already and still owed its comment. A merge reported wrong is not
	// one, since a person has judged it and a recovered "quiet" would say otherwise; take the report
	// back and it returns. An adopted author's merge of a commit the gate never judged is not the
	// class's, so it is not one.
	Silent []SilentMerge `json:"-"`
	// Wrong are the wrong calls among these merges, at once: no window applies.
	Wrong []WrongCall `json:"-"`
}

// Unattended is what became of the merges nobody decided: Quiet and Bad are mature, Waiting are
// immature, or mature without a verdict that says either.
type Unattended struct {
	Quiet   int `json:"quiet"`
	Bad     int `json:"bad"`
	Waiting int `json:"waiting"`
}

// SilentMerge is a merge whose monitor verdict is missing.
type SilentMerge struct {
	Number         int
	MergeCommitOid string
	MergedAt       time.Time
	// Regressed: it carries the regression label already, so its verdict can be no other.
	Regressed bool
	// Followed: a later pull request is labelled its follow-up, so it is counted bad.
	Followed bool
	// Approved: the merger merged it on a maintainer's approval, not on a policy's.
	Approved bool
}

// Outcomes counts the class's merges (labelled factory/merged:<class> or factory/auto-merged:<class>,
// one per number) as `--outcomes --window window` does at now; followed is when the last merged pull
// request labelled factory/follow-up-of:#<n> merged, for each merge n that has one.
func Outcomes(merges []PR, reverts []Revert, followed map[int]time.Time, class, repo string, l Logins, now time.Time, window time.Duration) OutcomeTally {
	rev, drilled := Reverted(reverts, repo), drills(reverts, repo)
	cutoff := now.Add(-window)
	t := OutcomeTally{Alone: new(int)}
	seen := map[int]bool{}
	for _, p := range merges {
		if seen[p.Number] {
			continue
		}
		seen[p.Number] = true
		t.Merges++
		t.Numbers = append(t.Numbers, p.Number)
		calls := wrongCalls(p, class, l, rev, followed)
		t.Wrong = append(t.Wrong, calls...)
		reported := p.labelled(LabelWrong) // the raw fact, as a revert is: whatever its records say
		verdict, _ := verdictOf(p, l)
		_, isRev := rev[p.Number]
		_, isFollow := followed[p.Number]
		isReg := p.labelled(labelRegression) || verdict == verdictRegressed
		bad := isRev || isFollow || isReg || reported
		if drilled[p.Number] {
			t.Drill++
			t.Drilled = append(t.Drilled, p.Number)
		}
		alone := unattended(p, l) && !drilled[p.Number]
		*t.Alone += b2i(unattended(p, l))
		if p.MergedAt.After(cutoff) {
			t.Unattended.Waiting += b2i(alone)
			continue // immature: neither counts nor blocks
		}
		t.Mature++
		// Unread label changes may hide a report: nothing is recovered as quiet over them.
		if verdict == "none" && !isRev && !reported && !p.EventsCut && !drilled[p.Number] && (!botMerged(p, l) || judgedReady(p, l)) {
			t.Silent = append(t.Silent, SilentMerge{Number: p.Number, MergeCommitOid: p.MergeCommitOid, MergedAt: p.MergedAt,
				Regressed: p.labelled(labelRegression), Followed: isFollow,
				Approved: p.labelled(labelApproved)})
		}
		if verdict != verdictHealthy && verdict != verdictRegressed && !bad {
			t.Inconclusive++
			t.Unattended.Waiting += b2i(alone)
			continue
		}
		t.Conclusive++
		if bad {
			t.Bad++
		}
		t.Unattended.Bad += b2i(alone && bad)
		t.Unattended.Quiet += b2i(alone && !bad)
		t.Reverted += b2i(isRev)
		t.FollowUp += b2i(isFollow)
		t.Regression += b2i(isReg)
	}
	return t
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpperBound is clopper-pearson.py's one-sided 95% upper bound on a failure rate after bad
// failures in n: the p at which P(X <= bad) = 0.05, X ~ Binomial(n, p), by the same 60 bisections.
// n == 0 bounds nothing: 1.
func UpperBound(bad, n int) float64 {
	if n == 0 {
		return 1
	}
	lo, hi := 0.0, 1.0
	for range 60 {
		p := (lo + hi) / 2
		if cdf(bad, n, p) > 0.05 {
			lo = p
		} else {
			hi = p
		}
	}
	return hi
}

// cdf is P(X <= k), X ~ Binomial(n, p), each term in log space so a large n never overflows.
func cdf(k, n int, p float64) float64 {
	sum := 0.0
	for i := 0; i <= k; i++ {
		ln, _ := math.Lgamma(float64(n + 1))
		li, _ := math.Lgamma(float64(i + 1))
		lni, _ := math.Lgamma(float64(n - i + 1))
		sum += math.Exp(ln - li - lni + float64(i)*math.Log(p) + float64(n-i)*math.Log1p(-p))
	}
	return sum
}

// RateMinimum is how many decisions a rate needs before its worst case is worth a number: under it,
// even a clean record leaves more than half of what follows unknown.
const RateMinimum = 5

// Rate is one of a class's two measured error rates. The two are never added up: Agreement is what
// maintainers decided, Outcome what became of the merges nobody decided.
type Rate struct {
	Right int `json:"right"`
	Wrong int `json:"wrong"`
	// Worst is UpperBound, absent under RateMinimum decisions.
	Worst *float64 `json:"worst,omitempty"`
}

// NewRate is right and wrong with their worst case.
func NewRate(right, wrong int) Rate {
	r := Rate{Right: right, Wrong: wrong}
	if right+wrong >= RateMinimum {
		w := UpperBound(wrong, right+wrong)
		r.Worst = &w
	}
	return r
}

// Budget is the class bad-rate budget the widening bound is compared with (MP7's 10%).
const Budget = 0.10

// The drill states: a factory/drill revert (AM6) of one of the class's pull requests merged, one
// still open, or none.
const (
	DrillPassed = "passed"
	DrillOpen   = "open"
	DrillNone   = "none"
)

// The reasons a class is not eligible, in this order.
const (
	BlockBelowMinimum = "below_minimum"
	// BlockBadOutcome blocks no class: it is the reason of a promotion a wrong call vetoed.
	BlockBadOutcome = "bad_outcome"
	BlockNoDrill    = "no_drill"
	// BlockLiveRefused is a binding the factory would refuse once its mode is live; Refusal says why.
	BlockLiveRefused = "live_refused"
	// BlockUnread: who changed a pull request, or its text as it was merged, cannot be read, so it may
	// hide a wrong call. Evidence.Unread names it.
	BlockUnread = "history_unread"
)

// Step is one rung of the widening ladder (MP7): Merges mature, conclusive merges with at most
// MaxBad bad bound the bad rate under Budget.
type Step struct {
	Merges  int  `json:"merges"`
	MaxBad  int  `json:"maxBad"`
	Reached bool `json:"reached"`
}

// PaceWindow is the lookback window over which agreed merges are counted to estimate promotion ETA.
const PaceWindow = 28 * 24 * time.Hour

// Evidence is a class's promotion evidence and MP7's verdict on it.
type Evidence struct {
	Shadow   ShadowTally  `json:"shadow"`
	Outcomes OutcomeTally `json:"outcomes"`
	// Clean is the agreed decisions merged since Wrong; Bad the pull requests with a wrong call in
	// the lookback; Immature the merges younger than the follow-up window; Pending the mature ones
	// with no verdict yet.
	Clean    int      `json:"clean"`
	Bad      int      `json:"bad"`
	Immature int      `json:"immature"`
	Pending  int      `json:"pending"`
	Bound    float64  `json:"bound"`
	Budget   float64  `json:"budget"`
	Widen    bool     `json:"widen"`
	Ladder   []Step   `json:"ladder"`
	Drill    string   `json:"drill"`
	Minimum  int      `json:"minimum"`
	Eligible bool     `json:"eligible"`
	Blockers []string `json:"blockers,omitempty"`
	// Refusal is why the factory would refuse the binding live, in config's words (BlockLiveRefused).
	Refusal string `json:"refusal,omitempty"`
	// Pace is the agreed merges in the last 28 days (PaceWindow). ETAWeeks is
	// ceil((Minimum - Clean) / (Pace / 4)), absent (0) when Pace is zero or Minimum is met.
	Pace     int `json:"pace"`
	ETAWeeks int `json:"etaWeeks,omitempty"`
	// Wrong is the last wrong call, from which the count restarted; nil when there is none.
	Wrong *WrongCall `json:"wrong,omitempty"`
	// Unread are the pull requests that may hide a wrong call (BlockUnread).
	Unread []int `json:"unread,omitempty"`
	// Counted are the pull requests Clean counts.
	Counted []int `json:"-"`
	// Agreement and Outcome are the two measured error rates, beside Bound, which mixes every
	// conclusive merge. Neither gates anything. Nil is not measured, as from an older factory.
	Agreement *Rate `json:"agreement,omitempty"`
	Outcome   *Rate `json:"outcome,omitempty"`
}

// RepoDrilled reports whether a factory/drill revert of one of repo's pull requests merged: the
// drill is per repository (merge policies review MR4), so one passed drill counts for every class.
func RepoDrilled(reverts []Revert, repo string) bool {
	return slices.ContainsFunc(reverts, func(r Revert) bool {
		return r.drill() && r.State == stateMerged && len(r.targets(repo)) > 0
	})
}

// Evaluate is MP7 on one class: eligible with at least minimum agreed decisions merged after its last
// wrong call, every history read, and a passed drill: on one of its pull requests, or, repoDrilled, on
// any of the repository's (RepoDrilled). now is the clock for the 28-day promotion pace and ETA.
func Evaluate(sh ShadowTally, out OutcomeTally, reverts []Revert, repo string, minimum int, repoDrilled bool, now time.Time) Evidence {
	agreement, outcome := NewRate(sh.MergedUnchanged, sh.Changed+sh.Reverted+sh.Requested+sh.Reported), NewRate(out.Unattended.Quiet, out.Unattended.Bad)
	e := Evidence{Shadow: sh, Outcomes: out,
		Immature: out.Merges - out.Mature, Pending: out.Inconclusive,
		Bound: UpperBound(out.Bad, out.Conclusive), Budget: Budget, Minimum: minimum, Drill: DrillNone,
		Agreement: &agreement, Outcome: &outcome}
	wrong := map[int]bool{}
	for _, w := range slices.Concat(sh.Wrong, out.Wrong) {
		wrong[w.PullRequest] = true
		if e.Wrong == nil || w.At.After(e.Wrong.At) {
			e.Wrong = &w
		}
	}
	e.Bad = len(wrong)
	for _, a := range sh.Agreed {
		if e.Wrong != nil && !a.At.After(e.Wrong.At) {
			continue
		}
		e.Clean++
		e.Counted = append(e.Counted, a.PullRequest)
		if !now.IsZero() && !a.At.Before(now.Add(-PaceWindow)) && !a.At.After(now) {
			e.Pace++
		}
	}
	if e.Clean < minimum && e.Pace > 0 {
		weeklyPace := float64(e.Pace) / (PaceWindow.Hours() / (7 * 24))
		e.ETAWeeks = int(math.Ceil(float64(minimum-e.Clean) / weeklyPace))
	}
	e.Widen = e.Bound < Budget
	for i, n := range []int{29, 46, 61} {
		e.Ladder = append(e.Ladder, Step{Merges: n, MaxBad: i, Reached: out.Conclusive >= n && out.Bad <= i})
	}
	mine := map[int]bool{}
	for _, n := range slices.Concat(sh.Judged, out.Numbers) {
		mine[n] = true
	}
	for _, r := range reverts {
		if !r.drill() || r.State == stateClosed || !slices.ContainsFunc(r.targets(repo), func(n int) bool { return mine[n] }) {
			continue
		}
		if r.State == stateMerged {
			e.Drill = DrillPassed
		} else if e.Drill != DrillPassed {
			e.Drill = DrillOpen
		}
	}
	if repoDrilled {
		e.Drill = DrillPassed
	}
	if e.Clean < minimum {
		e.Blockers = append(e.Blockers, BlockBelowMinimum)
	}
	if e.Drill != DrillPassed {
		e.Blockers = append(e.Blockers, BlockNoDrill)
	}
	e.Unread = slices.Clone(sh.Unread)
	for _, r := range reverts {
		if r.Unread && r.MergedAt.After(now.Add(-Lookback)) { // an older one took back no merge read here
			e.Unread = append(e.Unread, r.Number)
		}
	}
	slices.Sort(e.Unread)
	if e.Unread = slices.Compact(e.Unread); len(e.Unread) > 0 {
		e.Blockers = append(e.Blockers, BlockUnread)
	}
	e.Eligible = len(e.Blockers) == 0
	return e
}
