// SPDX-License-Identifier: Apache-2.0

package project

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

// A project's result in one pass, the sync counter's label.
const (
	resultOK        = "ok"
	resultError     = "error"
	resultTruncated = "truncated"
	resultRefused   = "refused"
)

// maxReadsPerPass bounds the GraphQL reads of one pass (linked pull requests, coordination
// children): a restart, or many members without a task, spreads over the next passes instead of
// spending the hour's budget at once.
const maxReadsPerPass = 60

// errNoForge is a read on a repository this factory has no connection to.
var errNoForge = errors.New("project: no forge for the repository")

// Forge is what the poller reads on one repository. *forge.GitHub implements it.
type Forge interface {
	Labeled(ctx context.Context, label string) ([]forge.Item, error)
	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
	Issue(ctx context.Context, number int) (forge.Issue, error)
}

// counter is the part of fmetrics.Set the poller counts on.
type counter interface {
	Projects(ctx context.Context, open, closed int)
	ProjectSync(ctx context.Context, result string)
}

// Poller mirrors every umbrella issue of the served, owned repositories into a Project, once per
// poll.projects. It is the leader's: two replicas would write the same objects twice.
type Poller struct {
	// Cfg is the live config: projects.label is read every pass, the period once at Start.
	Cfg config.Source
	// Repositories are the served repositories, in the config's order and spelling.
	Repositories func() []string
	// Forges is a repository's forge; false when this factory has no connection to it.
	Forges func(repository string) (Forge, bool)
	// Owned is the ownership fence: a repository another factory owns is never read.
	Owned func(repository string) bool
	// Tasks lists the namespace's Tasks: the manager's cached client.
	Tasks client.Reader
	// Projects reads and writes Projects: an uncached client, so no informer needs the CRD.
	Projects client.Client
	// Namespace is where Tasks and Projects live.
	Namespace string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Metrics counts passes; nil counts nothing.
	Metrics counter
	// Log is the poller's logger; nil discards.
	Log *slog.Logger
	// Ticker starts the period; nil means a time.Ticker.
	Ticker func(d time.Duration) (c <-chan time.Time, stop func())
	// NotifyProjectUpdated, when set, notifies the broker after a Project's visible status
	// changes (never on heartbeat observedAt rewrites or condition-only updates). Best-effort.
	NotifyProjectUpdated func(ctx context.Context, project, repository, state string) error

	// The last GraphQL reads, replaced each pass by the entries that pass used: at most
	// MaxOpenProjects x MaxMembers. Poll runs on one goroutine, so they need no lock.
	linked map[key]linkedRead
	extra  map[key]issueRead
}

// linkedRead is one member's linked pull requests as last read.
type linkedRead struct {
	at      time.Time // when they were read
	updated time.Time // the member's updated_at then
	prs     []v1alpha1.ProjectPullRequest
}

// issueRead is one coordination child's issue as last read.
type issueRead struct {
	at     time.Time
	member v1alpha1.ProjectMember
}

// pass is what one Poll shares between its projects.
type pass struct {
	label  string
	now    time.Time
	period time.Duration
	served map[string]string // lowercased name: the configured spelling, owned and connected
	tasks  []v1alpha1.Task
	live   map[key][]*v1alpha1.Task
	linked map[key]linkedRead
	extra  map[key]issueRead
	reads  int // GraphQL reads so far
	failed int // GraphQL reads that failed
}

func (ps *pass) servedName(repository string) (string, bool) {
	name, ok := ps.served[strings.ToLower(repository)]
	return name, ok
}

// NeedLeaderElection keeps the poller on the leader.
func (p *Poller) NeedLeaderElection() bool { return true }

// Start polls at once, then every poll.projects, until ctx ends. A failed pass is logged and the
// next one retries.
func (p *Poller) Start(ctx context.Context) error {
	every := p.Cfg.Current().Poll.ProjectsInterval()
	if every <= 0 {
		return fmt.Errorf("project: the poll period %s is not positive", every)
	}
	tick := p.Ticker
	if tick == nil {
		tick = func(d time.Duration) (<-chan time.Time, func()) { t := time.NewTicker(d); return t.C, t.Stop }
	}
	c, stop := tick(every)
	defer stop()
	for {
		if err := p.Poll(ctx); err != nil && ctx.Err() == nil {
			p.count(ctx, resultError)
			p.log().Warn("project poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c:
		}
	}
}

func (p *Poller) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}

func (p *Poller) count(ctx context.Context, result string) {
	if p.Metrics != nil {
		p.Metrics.ProjectSync(ctx, result)
	}
}

// umbrella is a labelled open issue found this pass.
type umbrella struct {
	repo string
	item forge.Item
}

// Poll is one pass. With projects.label unset it reads nothing. Otherwise: list the labelled
// issues of each owned repository, mirror the first MaxOpenProjects (by repository, then issue
// number), refuse the rest, then retire the Projects whose umbrella left the lists. One
// project's failure never keeps the others from being mirrored.
func (p *Poller) Poll(ctx context.Context) error {
	cfg := p.Cfg.Current()
	if !cfg.Projects.Enabled() {
		return nil
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	var stored v1alpha1.ProjectList
	if err := p.Projects.List(ctx, &stored, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list projects: %w", err)
	}
	var tasks v1alpha1.TaskList
	if err := p.Tasks.List(ctx, &tasks, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	ps := &pass{label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{},
		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}, extra: map[key]issueRead{}}

	var found []umbrella
	unread, full := map[string]bool{}, map[string]bool{}
	for _, repo := range p.Repositories() {
		f, ok := p.Forges(repo)
		if !ok || !p.Owned(repo) {
			continue
		}
		lower := strings.ToLower(repo)
		ps.served[lower] = repo
		items, err := f.Labeled(ctx, ps.label)
		if err != nil {
			unread[lower] = true
			p.count(ctx, resultError)
			p.log().Warn("project discovery failed", "repository", repo, "err", err)
			continue
		}
		full[lower] = len(items) >= labelledPage
		for _, it := range items {
			if !it.PullRequest && it.Number > 0 && it.Number <= math.MaxInt32 {
				found = append(found, umbrella{repo: repo, item: it})
			}
		}
	}
	slices.SortFunc(found, func(a, b umbrella) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.repo), strings.ToLower(b.repo)), cmp.Compare(a.item.Number, b.item.Number))
	})
	kept, refused := found, []umbrella(nil)
	if len(found) > MaxOpenProjects {
		kept, refused = found[:MaxOpenProjects], found[MaxOpenProjects:]
	}

	byName := map[string]*v1alpha1.Project{}
	states := map[string]string{} // each Project's state once this pass is over, for the gauge
	for i := range stored.Items {
		byName[stored.Items[i].Name] = &stored.Items[i]
		states[stored.Items[i].Name] = stored.Items[i].Status.State
	}
	handled := map[string]bool{}
	for _, u := range kept {
		name := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number))
		handled[name] = true
		pr, ok := byName[name]
		if !ok {
			var err error
			if pr, err = p.create(ctx, name, u); err != nil {
				p.count(ctx, resultError)
				p.log().Warn("project create failed", "project", name, "err", err)
				continue
			}
		}
		p.count(ctx, p.sync(ctx, ps, pr, u.item.Title, u.item.URL, v1alpha1.ProjectOpen, nil))
		states[name] = pr.Status.State
	}
	for _, u := range refused {
		name := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number))
		handled[name] = true
		p.count(ctx, resultRefused)
		if pr, ok := byName[name]; ok {
			p.mark(ctx, pr, v1alpha1.ReasonProjectOverLimit, ps.now)
		}
	}
	if len(refused) > 0 {
		p.log().Warn("more open projects than this factory mirrors: the rest are not mirrored", "refused", len(refused), "limit", MaxOpenProjects)
	}
	for i := range stored.Items {
		pr := &stored.Items[i]
		if handled[pr.Name] {
			continue
		}
		if p.retire(ctx, ps, pr, unread, full) {
			delete(states, pr.Name)
			continue
		}
		states[pr.Name] = pr.Status.State
	}
	if ps.failed > 0 {
		p.log().Warn("project detail reads failed: the last known values are kept", "failed", ps.failed)
	}
	p.linked, p.extra = ps.linked, ps.extra

	if p.Metrics != nil {
		open, closed := 0, 0
		for _, st := range states {
			if st == v1alpha1.ProjectClosed {
				closed++
			} else {
				open++
			}
		}
		p.Metrics.Projects(ctx, open, closed)
	}
	return nil
}

// create stores the Project of a new umbrella. Its name is the dedup: created twice, it is read.
func (p *Poller) create(ctx context.Context, name string, u umbrella) (*v1alpha1.Project, error) {
	pr := &v1alpha1.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: p.Namespace},
		Spec:       v1alpha1.ProjectSpec{Repository: u.repo, Issue: int32(u.item.Number)}, //nolint:gosec // Poll keeps numbers within int32
	}
	err := p.Projects.Create(ctx, pr)
	if apierrors.IsAlreadyExists(err) {
		err = p.Projects.Get(ctx, client.ObjectKeyFromObject(pr), pr)
	}
	if err != nil {
		return nil, fmt.Errorf("create project: %w", err)
	}
	return pr, nil
}

// sync mirrors one umbrella into pr's status and answers the pass's result for it. A failed
// read keeps the last mirror and says so in the Synced condition.
func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title, url, st string, closedAt *metav1.Time) string {
	t, err := p.members(ctx, ps, pr)
	if err != nil {
		p.log().Warn("project sync failed", "project", pr.Name, "err", err)
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return resultError
	}
	built := v1alpha1.ProjectStatus{Title: clip(title, maxTitle), URL: link(url), State: st, ClosedAt: closedAt,
		Members: t.members, Unserved: t.unserved, Truncated: t.truncated}
	changed := visibleChanged(pr.Status, built)
	next, write := synced(pr.Status, built, ps.now, ps.period)
	if write {
		pr.Status = next
		if err := p.Projects.Status().Update(ctx, pr); err != nil {
			p.log().Warn("project status write failed", "project", pr.Name, "err", err)
			return resultError
		}
		if changed && p.NotifyProjectUpdated != nil {
			if err := p.NotifyProjectUpdated(ctx, pr.Name, pr.Spec.Repository, pr.Status.State); err != nil {
				p.log().Warn("project updated notification failed", "project", pr.Name, "repository", pr.Spec.Repository, "err", err)
			}
		}
	}
	if built.Truncated > 0 {
		return resultTruncated
	}
	return resultOK
}

// members reads pr's members: the sub-issue tree, then the coordination children of the tasks
// working on it, then each member's tasks and pull requests.
func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (tree, error) {
	w := walker{label: ps.label, served: ps.servedName, list: func(ctx context.Context, repo string, issue int) ([]forge.SubIssue, error) {
		f, ok := p.Forges(repo)
		if !ok {
			return nil, errNoForge
		}
		return f.SubIssues(ctx, issue)
	}}
	t, err := w.walk(ctx, pr.Spec.Repository, int(pr.Spec.Issue))
	if err != nil {
		return tree{}, err
	}
	for _, r := range coordinationChildren(t.members, ps.tasks) {
		repo, ok := ps.servedName(r.repo)
		switch {
		case !ok:
			t.unserved++
		case len(t.members) >= MaxMembers:
			t.truncated++
		default:
			if m, ok := p.child(ctx, ps, repo, r.issue, pr.Status.Members); ok {
				t.members = append(t.members, m)
			}
		}
	}
	linked := map[key][]v1alpha1.ProjectPullRequest{}
	for _, m := range t.members {
		k := keyOf(m.Repository, int(m.Issue))
		if len(ps.live[k]) == 0 && m.Project == "" {
			linked[k] = p.linkedFor(ctx, ps, m, t.updated[k], pr.Status.Members)
		}
	}
	t.members = join(t.members, ps.tasks, pr.Status.Members, linked)
	return t, nil
}

// child is a coordination child's issue as a member row. GitHub does not list it under the
// umbrella, so it costs one read, made again at most every LinkedPRFloor; a read that fails or
// is over the pass's bound keeps the last known row.
func (p *Poller) child(ctx context.Context, ps *pass, repo string, issue int, previous []v1alpha1.ProjectMember) (v1alpha1.ProjectMember, bool) {
	k := keyOf(repo, issue)
	if r, ok := ps.extra[k]; ok {
		return r.member, true
	}
	last, known := p.extra[k]
	if known && ps.now.Sub(last.at) < LinkedPRFloor {
		ps.extra[k] = last
		return last.member, true
	}
	if !known {
		last.member, known = find(previous, k)
	}
	f, ok := p.Forges(repo)
	if !ok || ps.reads >= maxReadsPerPass {
		return last.member, known
	}
	ps.reads++
	iss, err := f.Issue(ctx, issue)
	if err != nil {
		ps.failed++
		if known {
			ps.extra[k] = issueRead{at: ps.now, member: last.member}
		}
		return last.member, known
	}
	m := v1alpha1.ProjectMember{Repository: repo, Issue: int32(issue), //nolint:gosec // a Task's issue number, GitHub's int32
		Title: clip(iss.Title, maxTitle), URL: link(iss.URL), State: state(iss.State), StateReason: clip(iss.StateReason, maxStateReason)}
	ps.extra[k] = issueRead{at: ps.now, member: m}
	return m, true
}

// linkedFor is the linked pull requests of a member no task works on. They are read again when
// the member changed (its updated_at moved) and, while it is open, every LinkedPRFloor; a read
// that fails or is over the pass's bound keeps the last known ones.
func (p *Poller) linkedFor(ctx context.Context, ps *pass, m v1alpha1.ProjectMember, updated time.Time, previous []v1alpha1.ProjectMember) []v1alpha1.ProjectPullRequest {
	k := keyOf(m.Repository, int(m.Issue))
	if r, ok := ps.linked[k]; ok {
		return r.prs
	}
	last, known := p.linked[k]
	if known && last.updated.Equal(updated) && (m.State == v1alpha1.ProjectClosed || ps.now.Sub(last.at) < LinkedPRFloor) {
		ps.linked[k] = last
		return last.prs
	}
	if !known {
		if was, ok := find(previous, k); ok {
			last.prs = was.PullRequests
		}
	}
	f, ok := p.Forges(m.Repository)
	if !ok || ps.reads >= maxReadsPerPass {
		if known {
			ps.linked[k] = last // still due: the next pass reads it
		}
		return last.prs
	}
	ps.reads++
	got, err := f.LinkedPullRequests(ctx, int(m.Issue))
	if err != nil {
		ps.failed++
		ps.linked[k] = linkedRead{at: ps.now, updated: updated, prs: last.prs}
		return last.prs
	}
	prs := linkedPRs(got)
	ps.linked[k] = linkedRead{at: ps.now, updated: updated, prs: prs}
	return prs
}

func find(members []v1alpha1.ProjectMember, k key) (v1alpha1.ProjectMember, bool) {
	for _, m := range members {
		if keyOf(m.Repository, int(m.Issue)) == k {
			return m, true
		}
	}
	return v1alpha1.ProjectMember{}, false
}

// retire handles a stored Project whose umbrella is in no labelled list this pass, and reports
// whether the Project was deleted. A closed one waits for ClosedRetention. An open one costs one
// read of its umbrella: gone or its label removed, the Project is deleted at once; closed, it is
// mirrored a last time and marked closed.
func (p *Poller) retire(ctx context.Context, ps *pass, pr *v1alpha1.Project, unread, full map[string]bool) bool {
	if pr.Status.State == v1alpha1.ProjectClosed {
		if at := pr.Status.ClosedAt; at != nil && !ps.now.Before(at.Add(ClosedRetention)) {
			return p.remove(ctx, pr)
		}
		return false
	}
	repo, ok := ps.servedName(pr.Spec.Repository)
	if !ok {
		p.mark(ctx, pr, v1alpha1.ReasonProjectUnserved, ps.now)
		return false
	}
	lower := strings.ToLower(repo)
	f, ok := p.Forges(repo)
	if !ok || unread[lower] {
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return false
	}
	st, err := f.IssueState(ctx, int(pr.Spec.Issue))
	switch {
	case err != nil:
		p.count(ctx, resultError)
		p.log().Warn("project umbrella read failed", "project", pr.Name, "err", err)
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return false
	case st.Gone:
		return p.remove(ctx, pr)
	case st.Closed:
		at := metav1.NewTime(ps.now.Truncate(time.Second))
		if !st.ClosedAt.IsZero() {
			at = metav1.NewTime(st.ClosedAt)
		}
		p.count(ctx, p.sync(ctx, ps, pr, pr.Status.Title, pr.Status.URL, v1alpha1.ProjectClosed, &at))
		return false
	case full[lower]:
		// The list's one page is full: the umbrella may still carry the label, unseen.
		p.mark(ctx, pr, v1alpha1.ReasonProjectOverLimit, ps.now)
		return false
	default:
		return p.remove(ctx, pr) // open, and its label is gone
	}
}

// mark records that pr was not refreshed and why, keeping its last mirror.
func (p *Poller) mark(ctx context.Context, pr *v1alpha1.Project, reason string, now time.Time) {
	next, write := unsynced(pr.Status, reason, now)
	if !write {
		return
	}
	pr.Status = next
	if err := p.Projects.Status().Update(ctx, pr); err != nil {
		p.log().Warn("project status write failed", "project", pr.Name, "err", err)
	}
}

func (p *Poller) remove(ctx context.Context, pr *v1alpha1.Project) bool {
	if err := p.Projects.Delete(ctx, pr); err != nil && !apierrors.IsNotFound(err) {
		p.log().Warn("project delete failed", "project", pr.Name, "err", err)
		return false
	}
	return true
}
