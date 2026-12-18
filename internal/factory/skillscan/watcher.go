// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skilllint"
	"github.com/Smana/maku/internal/skills"
)

// DefaultEvery is the watcher's pass interval, the adopt poller's (preflight R7).
const DefaultEvery = time.Minute

// MaxDirs bounds the skill directories one head's scan reads; past it the head fails closed.
const MaxDirs = 4

// maxCache bounds each memory cache; the oldest entry goes first.
const maxCache = 1024

// The backoff of a head whose status could not be posted or whose files could not be listed.
const (
	backoffMin = time.Minute
	backoffMax = time.Hour
)

// noContent is the status of a head whose touched skill directories are all gone at the head.
const noContent = "no skill content at head"

// noSkill is the status of a head whose files touch no path under .agents/skills/.
const noSkill = "no skill files changed"

// Forge is what the watcher reads and writes through the factory App.
type Forge interface {
	OpenPullRequests(ctx context.Context) ([]forge.PRSummary, error)
	// PullRequest is read after the file list, so a head that moved meanwhile posts nothing.
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	// RepositoryInfo names the default branch: the one base every head's file list is read against.
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	// CompareFiles is the head's file list, bound to the head: the only list a verdict comes from.
	CompareFiles(ctx context.Context, base, head string) ([]forge.FilePatch, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	FileAtCommit(ctx context.Context, sha, path string) (forge.FileContent, bool, error)
	CommentWithID(ctx context.Context, number int, body string) (int64, error)
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	BranchRules(ctx context.Context, branch string) ([]forge.RequiredStatus, error)
}

// Merger is what the watcher reads and posts through the merger App: the one identity whose
// maku/skill-scan counts (C2).
type Merger interface {
	CommitStatus(ctx context.Context, sha, statusContext string) (forge.Status, bool, error)
	SetStatus(ctx context.Context, sha, state, statusContext, description, targetURL string) error
}

// Scanner scans one head's skill files; *Runner implements it.
type Scanner interface {
	Scan(ctx context.Context, in Input) (Report, *Failure)
}

// Counter counts the watcher's outcomes; *fmetrics.Set implements it.
type Counter interface {
	SkillScan(ctx context.Context, outcome string)
	SkillScanDuration(ctx context.Context, seconds float64)
}

// Watcher scans every open pull request that changes .agents/skills/, at each new head, and posts
// maku/skill-scan through the merger App and one comment through the factory App (D45, S1–S3). The
// status is the only record: the watcher keeps two bounded memory caches, heads that touch no
// skill (quiet) and heads whose status could not be posted or whose files could not be listed
// (backoff), lost on restart. Each pass
// walks repositories and pull requests in order on the Start goroutine, one scan at a time; the
// Runner's slots bound any overlap. It never writes a Task.
//
// A status is recorded per head, and one head can be the head of pull requests into several
// bases, so every head is judged by what it changes since the default branch, whatever base its
// pull request names: a verdict earned against one base holds for every other.
//
// Clients answers false for a repository the factory does not own. Required reads whether the
// base branch's rules require maku/skill-scan from the merger App. FactoryLogin is the factory
// App's login: only its marker comment records a head's scan.
type Watcher struct {
	Clients      func(repo string) (Forge, Merger, bool)
	Required     func(rules []forge.RequiredStatus) (bool, error)
	Repos        func() []config.Repository
	FactoryLogin func() string
	Runner       Scanner
	Every        time.Duration
	Metrics      Counter
	Now          func() time.Time
	Log          *slog.Logger

	backoff *bounded[backoffEntry]
	quiet   *bounded[struct{}]
	unwired map[string]bool // lowercased repository → reported; bounded by the configured repositories
}

type backoffEntry struct {
	until time.Time
	delay time.Duration
}

// NeedLeaderElection keeps the watcher on the leader: one poster per head.
func (w *Watcher) NeedLeaderElection() bool { return true }

// Start runs a pass now and then every Every (DefaultEvery when unset) until ctx ends.
func (w *Watcher) Start(ctx context.Context) error {
	every := w.Every
	if every <= 0 {
		every = DefaultEvery
	}
	for {
		w.pass(ctx)
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
}

func (w *Watcher) init() {
	if w.backoff == nil {
		w.backoff = newBounded[backoffEntry](maxCache)
		w.quiet = newBounded[struct{}](maxCache)
		w.unwired = map[string]bool{}
	}
}

// pass walks every owned repository's open pull requests once.
func (w *Watcher) pass(ctx context.Context) {
	w.init()
	for _, rc := range w.Repos() {
		if ctx.Err() != nil {
			return
		}
		w.repository(ctx, &rc)
	}
}

func (w *Watcher) repository(ctx context.Context, rc *config.Repository) {
	f, m, ok := w.Clients(rc.Name)
	if !ok {
		return
	}
	if _, absent := m.(forge.Absent); m == nil || absent {
		w.unwire(ctx, rc.Name, "no merger App connection")
		return
	}
	if rc.Merge.MergerLogin == "" { // no status could be told the merger's: post none
		w.unwire(ctx, rc.Name, "merge.mergerLogin is unset")
		return
	}
	prs, err := f.OpenPullRequests(ctx)
	if err != nil {
		w.Log.Warn("skill scan: open pull requests unreadable", "repository", rc.Name, "err", err)
		return
	}
	if len(prs) >= forge.MaxOpenPullRequests {
		w.Log.Warn("skill scan: the open pull requests fill the list read; the rest are not scanned this pass",
			"repository", rc.Name, "code", "open_pull_requests_truncated", "read", len(prs))
	}
	def := &defaultRef{}
	for _, pr := range prs {
		if ctx.Err() != nil {
			return
		}
		h := &head{w: w, rc: rc, f: f, m: m, pr: pr, def: def, key: strings.ToLower(rc.Name) + "@" + pr.HeadSHA}
		h.run(ctx)
	}
}

// unwire reports, once per repository and process, that its scans cannot be posted.
func (w *Watcher) unwire(ctx context.Context, repo, cause string) {
	key := strings.ToLower(repo)
	if w.unwired[key] {
		return
	}
	w.unwired[key] = true
	w.Log.Warn("skill scan unwired: maku/skill-scan cannot be posted", "repository", repo, "cause", cause)
	w.count(ctx, "unwired")
}

func (w *Watcher) count(ctx context.Context, outcome string) {
	if w.Metrics != nil {
		w.Metrics.SkillScan(ctx, outcome)
	}
}

// backOff delays key's next attempt: one minute, doubling to an hour.
func (w *Watcher) backOff(key string) {
	e, ok := w.backoff.get(key)
	switch {
	case !ok:
		e.delay = backoffMin
	default:
		e.delay = min(2*e.delay, backoffMax)
	}
	e.until = w.Now().Add(e.delay)
	w.backoff.put(key, e)
}

// defaultRef is a repository's default branch as a fully qualified ref, read at most once a pass
// and only when a head needs its file list.
type defaultRef struct {
	ref  string
	err  error
	read bool
}

// get is refs/heads/<default branch>: fully qualified, so a tag of the same name is never the
// base. A read that fails or names no branch is an error for the rest of the pass.
func (d *defaultRef) get(ctx context.Context, f Forge) (string, error) {
	if !d.read {
		d.read = true
		info, err := f.RepositoryInfo(ctx)
		switch {
		case err != nil:
			d.err = fmt.Errorf("read the default branch: %w", err)
		case info.DefaultBranch == "":
			d.err = errors.New("read the default branch: the repository names none")
		default:
			d.ref = "refs/heads/" + info.DefaultBranch
		}
	}
	return d.ref, d.err
}

// head is one pass over one pull request at its head.
type head struct {
	w      *Watcher
	rc     *config.Repository
	f      Forge
	m      Merger
	pr     forge.PRSummary
	def    *defaultRef
	key    string
	cs     []forge.Comment
	csRead bool
}

func (h *head) log() *slog.Logger {
	return h.w.Log.With("repository", h.rc.Name, "number", h.pr.Number, "head", h.pr.HeadSHA[:min(len(h.pr.HeadSHA), 12)])
}

func (h *head) run(ctx context.Context) {
	w := h.w
	if _, quiet := w.quiet.get(h.key); quiet {
		return
	}
	if e, ok := w.backoff.get(h.key); ok && w.Now().Before(e.until) {
		return
	}
	if !skills.ValidCommit(h.pr.HeadSHA) {
		h.log().Warn("skill scan: the head is not a commit id")
		return
	}
	st, _, err := h.m.CommitStatus(ctx, h.pr.HeadSHA, StatusContext) // bound to the head, never the PR's current one
	if err != nil {
		h.log().Warn("skill scan: status unreadable", "err", err)
		return
	}
	raw := st.State
	state := raw
	if !forge.SameLogin(st.Creator, h.rc.Merge.MergerLogin) {
		state = "" // C2: only the merger App's status is a record
	}
	switch state {
	case "failure":
		h.override(ctx)
		return
	case "":
		if raw != "" && h.repost(ctx) {
			return
		}
	case "pending": // a restart left the scan unfinished: scan again, the Runner reuses its Job
	case "success":
		w.quiet.put(h.key, struct{}{}) // final for this head: not read again, also after a restart's first read
		return
	default:
		return // the merger's verdict stands
	}
	h.scan(ctx)
}

// comments reads the pull request's recent comments once per pass, newest first.
func (h *head) comments(ctx context.Context) ([]forge.Comment, error) {
	if !h.csRead {
		cs, err := h.f.RecentComments(ctx, h.pr.Number)
		if err != nil {
			return nil, err
		}
		h.cs, h.csRead = cs, true
	}
	return h.cs, nil
}

// marker is the factory App's newest scan comment for this head, the record of its verdict: a
// marker anyone else posts is no record, and neither is one edited since, whose verdict line is
// whatever its editor wrote.
func (h *head) marker(cs []forge.Comment) (forge.Comment, bool) {
	return h.scanComment(cs, false)
}

// scanComment finds the factory App's newest scan comment for this head; edited comments are
// ignored unless edited is true.
func (h *head) scanComment(cs []forge.Comment, edited bool) (forge.Comment, bool) {
	login := ""
	if h.w.FactoryLogin != nil {
		login = h.w.FactoryLogin()
	}
	for _, c := range cs {
		if login != "" && forge.SameLogin(c.Author, login) && strings.HasPrefix(c.Body, Marker(h.pr.HeadSHA)) && (edited || !c.Edited) {
			return c, true
		}
	}
	return forge.Comment{}, false
}

// overrider is the maintainer whose /factory skill-override names this head in full: unedited, and newer
// than the head's scan comment mk (S2, I1). cs is newest first.
func (h *head) overrider(cs []forge.Comment, mk forge.Comment) (string, bool) {
	for _, c := range cs {
		if !c.At.After(mk.At) {
			break // the rest predate the scan
		}
		named, _, ok := ParseOverride(c.Body)
		if ok && !c.Edited && h.rc.IsMaintainer(c.Author) && named == h.pr.HeadSHA { // the full head, never a prefix
			return c.Author, true
		}
	}
	return "", false
}

// verdictRE is the hidden line a scan comment records its verdict in.
var verdictRE = regexp.MustCompile(`(?m)^<!-- maku:skill-scan-verdict ([a-z]+) ([a-z_]+|-) -->$`)

func verdictLine(o Outcome, code string) string {
	if code == "" {
		code = "-"
	}
	return fmt.Sprintf("\n<!-- maku:skill-scan-verdict %s %s -->\n", o, code)
}

// repost answers a foreign status on the head (C2): the merger's verdict, as this head's scan
// comment records it, posted again. False when no comment records one, an edited one included:
// the head is scanned. A failure a maintainer has overridden since comes back as the override's
// success, which was acknowledged when it was first recorded.
func (h *head) repost(ctx context.Context) bool {
	cs, err := h.comments(ctx)
	if err != nil {
		h.log().Warn("skill scan: comments unreadable", "err", err)
		return true // retried next pass
	}
	mk, ok := h.marker(cs)
	if !ok {
		return false
	}
	m := verdictRE.FindStringSubmatch(mk.Body)
	if m == nil {
		return false
	}
	o, code := Outcome(m[1]), strings.TrimPrefix(m[2], "-")
	switch o {
	case OutcomeClean, OutcomeFindings, OutcomeHigh, OutcomeFailed:
	default:
		return false
	}
	state, desc := Status(o, code, "")
	if state == "failure" {
		if by, ok := h.overrider(cs, mk); ok {
			o = OutcomeOverridden
			state, desc = Status(o, "", by)
		}
	}
	h.log().Info("skill scan: a foreign status replaced by the merger's verdict", "outcome", string(o))
	h.post(ctx, state, desc)
	return true
}

// override lifts the merger's failure on a maintainer's /factory skill-override naming this head:
// unedited, newer than the head's scan comment (S2, I1).
func (h *head) override(ctx context.Context) {
	cs, err := h.comments(ctx)
	if err != nil {
		h.log().Warn("skill scan: comments unreadable", "err", err)
		return
	}
	mk, ok := h.scanComment(cs, false)
	if !ok {
		return // no unedited scan comment to be newer than
	}
	by, ok := h.overrider(cs, mk)
	if !ok {
		return
	}
	state, desc := Status(OutcomeOverridden, "", by)
	if !h.post(ctx, state, desc) {
		return
	}
	if _, err := h.f.CommentWithID(ctx, h.pr.Number, fmt.Sprintf("Override by @%s recorded for %s.", by, h.pr.HeadSHA[:12])); err != nil {
		h.log().Warn("skill scan: override acknowledgement not posted", "err", err)
	}
	h.log().Info("skill scan overridden", "maintainer", by)
	h.w.count(ctx, string(OutcomeOverridden))
}

// post sets the merger's status on the head; a refusal backs the head off and reports the
// repository unwired once (I3, R14: the merger App may lack statuses: write).
func (h *head) post(ctx context.Context, state, desc string) bool {
	if err := h.m.SetStatus(ctx, h.pr.HeadSHA, state, StatusContext, desc, ""); err != nil {
		h.log().Warn("skill scan: status not posted; backing off", "state", state, "err", err)
		h.w.backOff(h.key)
		h.w.unwire(ctx, h.rc.Name, "the merger App cannot post statuses: it needs statuses: write")
		return false
	}
	h.w.backoff.del(h.key)
	return true
}

// scan reads the head's skill directories, scans them, comments and posts the verdict.
func (h *head) scan(ctx context.Context) {
	w := h.w
	// Only a list read at the head judges it: no list by pull request number, which reads whatever
	// head the pull request has now, so a push away and back cannot lend one head another's files.
	// And only a list against the default branch: the status is per head, not per base, so a list
	// against the pull request's own base would pass a head that adds one commit to a branch
	// already carrying a skill change, and that success would stand when the head is proposed to
	// the default branch.
	var files []forge.FilePatch
	base, err := h.def.get(ctx, h.f)
	if err == nil {
		files, err = h.f.CompareFiles(ctx, base, h.pr.HeadSHA)
	}
	var fail *Failure
	switch {
	case errors.Is(err, forge.ErrDiffTooLarge):
		fail = &Failure{Code: FailInputTooLarge} // a cut list cannot show no skill is touched
	case err != nil:
		// A read that failed says nothing about the head, and a failure status is never scanned
		// again: post nothing and retry after the backoff. The required status stays missing
		// meanwhile, which blocks the merge as a failure would.
		h.log().Warn("skill scan: the head's files cannot be listed; retried after the backoff", "err", err)
		w.backOff(h.key)
		return
	}
	// A head that moved since the listing gets nothing this pass; the new head is judged next pass.
	if cur, err := h.f.PullRequest(ctx, h.pr.Number); err != nil || cur.HeadSHA != h.pr.HeadSHA {
		h.log().Info("skill scan: the head moved during the pass; retried next pass", "code", "head_moved")
		return
	}
	dirs, touched, shape := skillDirs(files)
	if fail == nil && shape {
		fail = &Failure{Code: FailInputUnreadable} // a skill path that is no directory
	}
	if fail == nil && !touched {
		// A ruleset cannot scope a required check by path: without this pass, a required
		// maku/skill-scan would block every pull request that changes no skill.
		if h.post(ctx, "success", noSkill) {
			w.quiet.put(h.key, struct{}{})
		}
		return
	}
	if _, err := h.comments(ctx); err != nil {
		h.log().Warn("skill scan: comments unreadable", "err", err)
		return
	}
	started := w.Now()
	if !h.post(ctx, "pending", "scanning") {
		return // no Job starts while no verdict could be posted: retried after the backoff
	}
	extra := max(len(dirs)-MaxDirs, 0)
	dirs = dirs[:min(len(dirs), MaxDirs)]
	var in map[string][]byte
	var lint map[string][]skilllint.Note
	if fail == nil {
		in, lint, fail = h.collect(ctx, dirs)
	}
	if fail == nil && len(in) == 0 && extra == 0 {
		h.post(ctx, "success", noContent)
		return
	}
	var rep *Report
	if fail == nil {
		r, f := w.Runner.Scan(ctx, Input{Repo: h.rc.Name, Number: h.pr.Number, Head: h.pr.HeadSHA, Files: in})
		if ctx.Err() != nil {
			return // stopping: the pending status stays, and the next leader scans again
		}
		if f != nil && f.Code == FailNotRun {
			// The scan could not be started or followed: that says nothing about the head, and a
			// failure status is never scanned again. Post no verdict and retry after the backoff;
			// the pending status keeps a required check unmet meanwhile. Counted, so a deny policy
			// that is missing does not block every skill pull request in silence.
			h.log().Warn("skill scan: the scan did not run; retried after the backoff", "code", FailNotRun)
			w.count(ctx, FailNotRun)
			w.backOff(h.key)
			return
		}
		rep, fail = &r, f
	}
	outcome, code := OutcomeFailed, ""
	switch {
	case fail != nil:
		code = fail.Code
	case rep.Outcome() == OutcomeFailed:
		code = FailLogUnreadable
	default:
		outcome = rep.Outcome()
	}
	if extra > 0 {
		outcome, code = OutcomeFailed, FailInputTooLarge
	}
	h.comment(ctx, rep, fail, lint, extra, outcome, code)
	state, desc := Status(outcome, code, "")
	if !h.post(ctx, state, desc) {
		return
	}
	h.log().Info("skill scan posted", "outcome", string(outcome), "code", code)
	w.count(ctx, string(outcome))
	if w.Metrics != nil {
		w.Metrics.SkillScanDuration(ctx, w.Now().Sub(started).Seconds())
	}
}

// comment posts the head's scan comment unless the factory already did.
func (h *head) comment(ctx context.Context, rep *Report, fail *Failure, lint map[string][]skilllint.Note, extra int, o Outcome, code string) {
	if _, ok := h.marker(h.cs); ok {
		return
	}
	if fail != nil {
		rep = nil
	}
	body := Comment(h.pr.HeadSHA, rep, fail, lint, h.required(ctx), h.pr.BaseRef)
	if extra > 0 {
		dirs, was := "directories", "were"
		if extra == 1 {
			dirs, was = "directory", "was"
		}
		body += fmt.Sprintf("\n%d skill %s past the first %d %s not scanned: scan failed: `%s`.\n", extra, dirs, MaxDirs, was, FailInputTooLarge)
		if fail == nil && rep != nil && rep.Outcome() != OutcomeHigh && rep.Outcome() != OutcomeFailed {
			body += fmt.Sprintf("Held (`%s`): a maintainer who has read them overrides with `%s %s <reason>`.\n", HoldReason, overrideCmd, h.pr.HeadSHA)
		}
	}
	body += verdictLine(o, code)
	if _, err := h.f.CommentWithID(ctx, h.pr.Number, body); err != nil {
		h.log().Warn("skill scan: comment not posted", "err", err)
	}
}

// required is whether the base branch's rules require maku/skill-scan from the merger App (S3).
func (h *head) required(ctx context.Context) Required {
	if h.w.Required == nil {
		return RequiredUnknown
	}
	rules, err := h.f.BranchRules(ctx, h.pr.BaseRef)
	if err != nil {
		return RequiredUnknown
	}
	ok, err := h.w.Required(rules)
	switch {
	case err != nil:
		return RequiredUnknown
	case ok:
		return RequiredPinned
	}
	return RequiredNo
}

// collect reads every file of dirs at the head: the scan input keyed <skill>/<path>, and each
// directory's lint. A directory gone at the head adds nothing. Anything that cannot be read as a
// plain file, or a directory over the skill limits, fails closed.
func (h *head) collect(ctx context.Context, dirs []string) (map[string][]byte, map[string][]skilllint.Note, *Failure) {
	if len(dirs) == 0 {
		return nil, nil, nil
	}
	entries, truncated, err := h.f.Tree(ctx, h.pr.HeadSHA, true)
	if err != nil || truncated {
		h.log().Warn("skill scan: the head's tree is unreadable", "truncated", truncated, "err", err)
		return nil, nil, &Failure{Code: FailInputUnreadable}
	}
	in := map[string][]byte{}
	lint := map[string][]skilllint.Note{}
	atHead := make(map[string]bool, len(entries))
	for _, e := range entries {
		atHead[e.Path] = true
	}
	inRepo := func(p string) bool { return atHead[p] } // a cited script may be the repository's
	for _, name := range dirs {
		prefix := skills.Dir + "/" + name + "/"
		var paths []string
		var size int64
		for _, e := range entries {
			if e.Path == skills.Dir+"/"+name && e.Type != "tree" {
				return nil, nil, &Failure{Code: FailInputUnreadable} // the skill's own path is a file or a link
			}
			if !strings.HasPrefix(e.Path, prefix) || e.Type == "tree" {
				continue
			}
			if e.Type != "blob" || e.Mode == "120000" || e.Mode == "160000" {
				return nil, nil, &Failure{Code: FailInputUnreadable} // a symlink or a submodule
			}
			paths = append(paths, e.Path)
			size += e.Size
		}
		if len(paths) > skills.MaxFiles || size > skills.MaxSkillBytes {
			return nil, nil, &Failure{Code: FailInputTooLarge}
		}
		files := map[string][]byte{}
		var read int
		for _, p := range paths {
			fc, found, err := h.f.FileAtCommit(ctx, h.pr.HeadSHA, p)
			if err != nil || !found {
				h.log().Warn("skill scan: a skill file is unreadable", "found", found, "err", err)
				return nil, nil, &Failure{Code: FailInputUnreadable}
			}
			if read += len(fc.Bytes); read > skills.MaxSkillBytes { // the tree's sizes are GitHub's word
				return nil, nil, &Failure{Code: FailInputTooLarge}
			}
			rel := strings.TrimPrefix(p, prefix)
			files[rel] = fc.Bytes
			in[name+"/"+rel] = fc.Bytes
		}
		if len(files) > 0 {
			lint[name] = skilllint.Lint(files, inRepo)
		}
	}
	return in, lint, nil
}

// skillDirs is the sorted skill directory names files touch (a rename's old path included), valid
// names only; whether any path is .agents/skills or under it (as the gate's touchesSkills reads);
// and whether a changed path has a shape no scan reads: .agents, .agents/skills or
// .agents/skills/<name> itself (a directory is never listed as changed, so that path is a file, a
// link or a submodule on one side), or a path under a directory whose name is no skill name.
func skillDirs(files []forge.FilePatch) (dirs []string, touched, shape bool) {
	for _, f := range files {
		for _, p := range []string{f.Path, f.Previous} {
			if p == path.Dir(skills.Dir) || p == skills.Dir {
				touched, shape = true, true
				continue
			}
			rest, ok := strings.CutPrefix(p, skills.Dir+"/")
			if !ok {
				continue
			}
			touched = true
			name, _, nested := strings.Cut(rest, "/")
			if !nested {
				shape = true
				continue
			}
			if !skills.ValidName(name) || path.Clean(rest) != rest {
				shape = true // no skill a run could load, and no directory the scanner is given
				continue
			}
			if !slices.Contains(dirs, name) {
				dirs = append(dirs, name)
			}
		}
	}
	slices.Sort(dirs)
	return dirs, touched, shape
}

// bounded is a map of at most max keys; inserting past it evicts the oldest key.
type bounded[V any] struct {
	m     map[string]V
	order []string
	max   int
}

func newBounded[V any](n int) *bounded[V] { return &bounded[V]{m: map[string]V{}, max: n} }

func (b *bounded[V]) get(k string) (V, bool) {
	v, ok := b.m[k]
	return v, ok
}

func (b *bounded[V]) put(k string, v V) {
	if _, ok := b.m[k]; !ok {
		if len(b.order) >= b.max {
			delete(b.m, b.order[0])
			b.order = b.order[1:]
		}
		b.order = append(b.order, k)
	}
	b.m[k] = v
}

func (b *bounded[V]) del(k string) {
	if _, ok := b.m[k]; !ok {
		return
	}
	delete(b.m, k)
	b.order = slices.DeleteFunc(b.order, func(o string) bool { return o == k })
}
