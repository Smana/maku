// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
)

// Projects reads the factory's Project objects: an uncached, read-only reader. Its errors wrap
// projectview.ErrNoProject or projectview.ErrProjectsUnavailable. What it returns is unfiltered
// and never leaves this package: every caller goes through projectview.Filter or RefFor.
type Projects interface {
	List(ctx context.Context) ([]factoryv1.Project, error)
	Get(ctx context.Context, id string) (factoryv1.Project, error)
}

// A project route's two refusals. The first is the answer for a missing project and for one the
// caller may not see alike, so neither tells that a project exists.
var (
	errNoSuchProject       = errors.New("no such project")
	errProjectsUnavailable = errors.New("projects unavailable")
)

// projectsTTL is how long one replica keeps the Project list: the room list refreshes every few
// seconds per viewer and stamps a chip per row, and the factory rewrites a Project once a minute
// at most. Visibility is not cached here: it is decided on every request.
var projectsTTL = 5 * time.Second

// projectCache is the Project list as last read. Safe for concurrent use; mu is never held
// across the read. A failed read is not kept.
type projectCache struct {
	mu    sync.Mutex
	at    time.Time
	items []factoryv1.Project
	ok    bool
}

// projects is every Project, at most projectsTTL old. The slice is shared: callers never change
// it. Its one error is errProjectsUnavailable.
func (s *Server) projects(ctx context.Context) ([]factoryv1.Project, error) {
	now := s.now()
	s.projectList.mu.Lock()
	if s.projectList.ok && now.Sub(s.projectList.at) < projectsTTL {
		items := s.projectList.items
		s.projectList.mu.Unlock()
		return items, nil
	}
	s.projectList.mu.Unlock()
	items, err := s.Projects.List(ctx)
	if err != nil {
		s.log().Warn("projects unreadable", "err", err)
		return nil, errProjectsUnavailable
	}
	s.projectList.mu.Lock()
	s.projectList.at, s.projectList.items, s.projectList.ok = now, items, true
	s.projectList.mu.Unlock()
	return items, nil
}

// projectRepos is every repository projects name, once each: the umbrellas', the members' and toRelease's.
func projectRepos(projects []factoryv1.Project) []string {
	seen := map[string]bool{}
	var out []string
	add := func(repo string) {
		if repo != "" && !seen[repo] {
			seen[repo] = true
			out = append(out, repo)
		}
	}
	for i := range projects {
		add(projects[i].Spec.Repository)
		for _, m := range projects[i].Status.Members {
			add(m.Repository)
		}
	}
	for _, repo := range toRelease(projects) {
		add(repo)
	}
	return out
}

// toRelease is every repository that has to publish a version before an issue of projects can start, once each.
func toRelease(projects []factoryv1.Project) (out []string) {
	seen := map[string]bool{}
	for i := range projects {
		for _, m := range projects[i].Status.Members {
			for _, b := range m.BlockedBy {
				if b.Release == nil || b.Done() {
					continue
				}
				lower := strings.ToLower(b.Repository)
				if !seen[lower] {
					seen[lower] = true
					out = append(out, b.Repository)
				}
			}
		}
	}
	return out
}

// releaser is whether p may push a tag to a repository that projects wait for, which is what makes a release:
// write access on GitHub, bounded by accessWait and roomRepoCheckLimit. What GitHub cannot say is no.
func (s *Server) releaser(ctx context.Context, p authn.Principal, projects []factoryv1.Project) func(repository string) bool {
	repos := toRelease(projects)
	if len(repos) == 0 {
		return func(string) bool { return false }
	}
	actx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	allowed := make([]bool, len(repos))
	var g errgroup.Group
	g.SetLimit(roomRepoCheckLimit)
	for i, repo := range repos {
		g.Go(func() error {
			ok, err := s.writesRepository(actx, repo, p)
			if err != nil {
				s.log().Warn("who may release is unverified, so nobody is asked", "repository", logSafe(repo), errAttr(err))
			}
			allowed[i] = ok
			return nil
		})
	}
	_ = g.Wait()
	may := make(map[string]bool, len(repos))
	for i, repo := range repos {
		may[strings.ToLower(repo)] = allowed[i]
	}
	return func(repo string) bool {
		return may[strings.ToLower(repo)]
	}
}

// namedRepos is every repository p's page may name: projectRepos', then those of the issues its members wait
// for and of the pull requests that carry them.
func namedRepos(p factoryv1.Project) []string {
	out := projectRepos([]factoryv1.Project{p})
	add := func(repo string) {
		if repo != "" && !slices.Contains(out, repo) {
			out = append(out, repo)
		}
	}
	for _, m := range p.Status.Members {
		for _, b := range m.BlockedBy {
			add(b.Repository)
		}
		for _, pr := range m.PullRequests {
			add(pr.Repository)
		}
	}
	return out
}

// projectViewer is p's standing over repos, for projectview: an admin reads all; anyone else is
// asked about each repository once, through the room gate (D7) on a Room that carries only the
// repository, at most roomRepoCheckLimit at a time. known holds answers this request already has.
// A sponsored principal is a member of no such Room, so it reads none. access is X-Rooms-Access's
// value for p; unverified names the repositories whose check failed, which read as unreadable.
func (s *Server) projectViewer(ctx context.Context, p authn.Principal, repos []string, known map[string]bool) (projectview.Viewer, string, map[string]bool) {
	if p.Sponsored {
		cfg, isChat := s.chatProviderOf(p.ID)
		reads := make(map[string]bool, len(repos))
		if isChat {
			actx, cancel := context.WithTimeout(ctx, accessWait)
			defer cancel()
			for _, repo := range repos {
				if !s.chatSponsoredRepoAllowed(p, repo) {
					continue
				}
				if cfg.AllowPrivateRepos {
					reads[repo] = true
					continue
				}
				pub, err := s.chatRepoPublic(actx, repo)
				if err != nil {
					s.log().Warn("chat project visibility unverified, held private", "repository", repo, errAttr(err))
					continue
				}
				reads[repo] = pub
			}
		}
		return projectview.Viewer{CanRead: func(repo string) bool { return reads[repo] }}, accessOK, nil
	}
	if s.Groups.IsAdmin(p) {
		return projectview.Viewer{Admin: true}, accessOK, nil
	}
	access := accessOK
	if s.Access == nil || s.Identity == nil {
		access = accessUnverified
	}
	reads := make(map[string]bool, len(repos))
	var ask []string
	for _, repo := range repos {
		if ok, seen := known[repo]; seen {
			reads[repo] = ok
			continue
		}
		ask = append(ask, repo)
	}
	type answer struct {
		v   verdict
		err error
	}
	answers := make([]answer, len(ask))
	actx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	var g errgroup.Group
	g.SetLimit(roomRepoCheckLimit)
	for i, repo := range ask {
		g.Go(func() error {
			answers[i].v, answers[i].err = s.gate(actx, &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Repository: repo}}, p)
			return nil
		})
	}
	_ = g.Wait()
	unverified := map[string]bool{}
	for i, repo := range ask {
		switch {
		case answers[i].v == unlinked:
			access = accessUnlinked
		case answers[i].err != nil:
			s.log().Warn("project access unverified", "repository", repo, "err", answers[i].err)
			unverified[repo] = true
			if access == accessOK {
				access = accessUnverified
			}
		}
		reads[repo] = answers[i].v == admitted
	}
	return projectview.Viewer{CanRead: func(repo string) bool { return reads[repo] }}, access, unverified
}

// projectLive is what only a live room knows of projects' visible members, keyed by room: its
// status line, whether it waits on p and what for. It reads them through roomRows, the room list's own
// builder, so a project page and the room list cannot disagree. Rooms that cannot be read leave
// their members without a status; they never fail the project.
func (s *Server) projectLive(ctx context.Context, p authn.Principal, projects []factoryv1.Project, viewer projectview.Viewer) map[string]projectview.Live {
	only := map[string]bool{}
	for room := range projectview.RefFor(projects, viewer) {
		only[room] = true
	}
	live := map[string]projectview.Live{}
	if len(only) == 0 {
		return live
	}
	rows, _, err := s.roomRows(ctx, p, &roomFilter{only: only, bare: true})
	if err != nil {
		s.log().Warn("project members' rooms unread", "err", err)
		return live
	}
	for i := range rows {
		l := projectview.Live{NeedsYou: rows[i].NeedsYou > 0, Author: rows[i].Author}
		if st := rows[i].Status; st != nil {
			l.Status = &projectwire.Status{Kind: st.Kind, Icon: st.Icon, Text: st.Text}
		}
		if n := rows[i].Need; n != nil {
			label, text := n.Ask()
			l.Need = &projectwire.Need{Room: rows[i].ID, Kind: n.Kind, ID: n.ID, Label: label, Text: text}
		}
		live[rows[i].ID] = l
	}
	return live
}

// projectIndex returns every project p may see as index rows (open only unless withClosed),
// sorted in index order, along with X-Rooms-Access's value.
func (s *Server) projectIndex(ctx context.Context, p authn.Principal, withClosed bool) ([]projectwire.Row, string, error) {
	all, err := s.projects(ctx)
	if err != nil {
		return nil, "", err
	}
	var kept []factoryv1.Project
	for i := range all {
		if withClosed || all[i].Status.State != factoryv1.ProjectClosed {
			kept = append(kept, all[i])
		}
	}
	viewer, access, _ := s.projectViewer(ctx, p, projectRepos(kept), nil)
	viewer.MayStart = s.projectStarters(ctx, p, amountsUsedUp(kept))
	viewer.CanRelease = s.releaser(ctx, p, kept)
	live := s.projectLive(ctx, p, kept, viewer)
	subs, _ := s.loadSubscriptions(ctx, p)
	rows := []projectwire.Row{}
	for i := range kept {
		if view, ok := projectview.Filter(kept[i], viewer, live); ok {
			view.Following = subs.followsProject(view.ID)
			rows = append(rows, projectview.RowOf(view))
		}
	}
	sortProjectRows(rows)
	return rows, access, nil
}

// listProjects is GET /api/projects: one row per project the caller may see, the open ones
// unless closed=1 asks for the closed too. X-Rooms-Access says why the list may be short, about
// the caller alone.
func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	rows, access, err := s.projectIndex(ctx, p, r.URL.Query().Get("closed") == "1")
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set(accessHeader, access)
	writeJSON(w, rows)
}

// sortProjectRows is the index's order: open before closed, then what needs the caller most,
// then by title.
func sortProjectRows(rows []projectwire.Row) {
	closedLast := func(state string) int {
		if state == factoryv1.ProjectClosed {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b projectwire.Row) int {
		return cmp.Or(
			cmp.Compare(closedLast(a.State), closedLast(b.State)),
			cmp.Compare(b.NeedsYou, a.NeedsYou),
			cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)),
			cmp.Compare(a.ID, b.ID),
		)
	})
}

// projectRoute is GET /api/projects/{id}: project/v1 as the caller may read it.
func (s *Server) projectRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	view, access, err := s.projectFor(ctx, r.PathValue("id"), p)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, errNoSuchProject) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set(accessHeader, access)
	writeJSON(w, view)
}

// projectFor is project id as p may read it, and X-Rooms-Access's value. It reads the object
// live, never from the list's memo. Its errors: errNoSuchProject for an id that is none, a
// missing project and one whose umbrella p may not read, all alike; errAccessUnverified when the
// check on the umbrella's repository could not run; errProjectsUnavailable.
func (s *Server) projectFor(ctx context.Context, id string, p authn.Principal) (projectwire.View, string, error) {
	if !envelope.ValidID(id) {
		return projectwire.View{}, "", errNoSuchProject
	}
	project, err := s.Projects.Get(ctx, id)
	switch {
	case errors.Is(err, projectview.ErrNoProject):
		return projectwire.View{}, "", errNoSuchProject
	case err != nil:
		s.log().Warn("project unreadable", "project", id, "err", err)
		return projectwire.View{}, "", errProjectsUnavailable
	}
	one := []factoryv1.Project{project}
	viewer, access, unverified := s.projectViewer(ctx, p, namedRepos(project), nil)
	viewer.MayStart = s.projectStarters(ctx, p, projectview.StartRepos(project))
	viewer.CanRelease = s.releaser(ctx, p, one)
	view, ok := projectview.Filter(project, viewer, s.projectLive(ctx, p, one, viewer))
	switch {
	case ok:
		subs, _ := s.loadSubscriptions(ctx, p)
		view.Following = subs.followsProject(view.ID)
		return view, access, nil
	case unverified[project.Spec.Repository]:
		return projectwire.View{}, "", errAccessUnverified
	}
	return projectwire.View{}, "", errNoSuchProject
}

// projectScope is what a room list needs of the projects for p: refs, the project each room
// belongs to as p may see it, and only, the rooms of project's visible members when one is named
// (nil when none is). A project that is unknown, invisible to p or unreadable names no room, so
// the list is empty rather than an error that would tell it exists, as repo= with an unreadable
// repository does. known holds the repository answers the caller already has. With the Projects
// view off there are no refs, and a named project names no room.
func (s *Server) projectScope(ctx context.Context, p authn.Principal, project string, known map[string]bool) (map[string]projectwire.Ref, map[string]bool) {
	var only map[string]bool
	if project != "" {
		only = map[string]bool{}
	}
	if s.Projects == nil {
		return nil, only
	}
	all, err := s.projects(ctx)
	if err != nil {
		return nil, only
	}
	viewer, _, _ := s.projectViewer(ctx, p, projectRepos(all), known)
	// project is an id, owner/name#N or the umbrella's URL. A spelling that is none names no room.
	sel, selErr := projectwire.ParseSelector(project)
	for i := range all {
		if project == "" || selErr != nil || !sel.Matches(all[i].Name, all[i].Spec.Repository, int(all[i].Spec.Issue)) {
			continue
		}
		for room := range projectview.RefFor(all[i:i+1], viewer) {
			only[room] = true
		}
	}
	return projectview.RefFor(all, viewer), only
}

// projectRefFor is the project room belongs to, as p may see it. Only the projects that hold the
// room are checked, so a summary costs the checks of its own project's repositories.
func (s *Server) projectRefFor(ctx context.Context, room string, p authn.Principal) (projectwire.Ref, bool) {
	if s.Projects == nil {
		return projectwire.Ref{}, false
	}
	all, err := s.projects(ctx)
	if err != nil {
		return projectwire.Ref{}, false
	}
	var holding []factoryv1.Project
	for i := range all {
		if slices.ContainsFunc(all[i].Status.Members, func(m factoryv1.ProjectMember) bool {
			return slices.ContainsFunc(m.Tasks, func(t factoryv1.ProjectTask) bool { return t.Name == room })
		}) {
			holding = append(holding, all[i])
		}
	}
	if len(holding) == 0 {
		return projectwire.Ref{}, false
	}
	viewer, _, _ := s.projectViewer(ctx, p, projectRepos(holding), nil)
	ref, ok := projectview.RefFor(holding, viewer)[room]
	return ref, ok
}

// projectSpelled is whether s is empty or one of a project's three spellings.
func projectSpelled(s string) bool {
	if s == "" {
		return true
	}
	_, err := projectwire.ParseSelector(s)
	return err == nil
}
