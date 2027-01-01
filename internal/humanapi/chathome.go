// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/summary"
)

// GET /api/chat/home (v5 App Home): one linked chat user's dashboard, read for the provider's
// sponsored principal. The App's own reads are per room (R13), so the Home reads as the person the
// chat link names: their needs across every room they may read, as GET /api/needs derives them, and
// their open rooms, as rooms_list {mine} selects them. The person is read as an agents member, the
// standing the link page required when they linked, and never as an admin: every room still passes
// the GitHub read gate for their own login. Lock 3 is the provider's: with allowPrivateRepos off, a
// non-public room is a stub {room, restricted, url}, contributes no need, and names no thread.

// chatHomePath is the route.
const chatHomePath = "/api/chat/home"

// The Home's bounds: the needs it answers (the rest are counted in needsMore), the projects and the rooms.
const (
	chatHomeMaxNeeds    = 20
	chatHomeMaxProjects = 5
	chatHomeMaxRooms    = 10
)

// chatHomeNeed is one needs/v1 item with its room's repository and the chat thread its room is
// followed in, when the room has a binding for the caller's provider and workspace.
type chatHomeNeed struct {
	summary.Need
	Repository string `json:"repository,omitempty"`
	Channel    string `json:"channel,omitempty"`
	Thread     string `json:"thread,omitempty"`
}

// chatHomeProject is one open project visible to the linked viewer; under Lock 3 (allowPrivateRepos
// off), a project whose umbrella or any member is non-public carries only id, url and restricted.
type chatHomeProject struct {
	ID               string `json:"id"`
	Title            string `json:"title,omitempty"`
	Repository       string `json:"repository,omitempty"`
	Done             int    `json:"done,omitempty"`
	Total            int    `json:"total,omitempty"`
	NeedsYou         int    `json:"needsYou,omitempty"`
	SpentMicroUSD    int64  `json:"spentMicroUSD,omitempty"`
	ApprovedMicroUSD int64  `json:"approvedMicroUSD,omitempty"`
	URL              string `json:"url"`
	Restricted       bool   `json:"restricted,omitempty"`
}

// chatHomeRoom is one open room; a restricted one carries only room, restricted and url.
type chatHomeRoom struct {
	Room       string `json:"room"`
	Repository string `json:"repository,omitempty"`
	Title      string `json:"title,omitempty"`
	Phase      string `json:"phase,omitempty"`
	URL        string `json:"url"`
	Restricted bool   `json:"restricted,omitempty"`
}

// chatHomeAnswer is the route's answer.
type chatHomeAnswer struct {
	Linked    bool              `json:"linked"`
	Login     string            `json:"login,omitempty"`
	Needs     []chatHomeNeed    `json:"needs"`
	NeedsMore int               `json:"needsMore,omitempty"`
	Projects  []chatHomeProject `json:"projects,omitempty"`
	Rooms     []chatHomeRoom    `json:"rooms"`
	// RestrictedCount is every restricted room of the person's, open or with a need waiting on
	// them, whether or not its stub fit in Rooms: the Home's "N on a private repository" line.
	RestrictedCount int `json:"restrictedCount,omitempty"`
}

// chatHome is GET /api/chat/home?user=<u>[&provider=<p>&workspace=<w>].
func (s *Server) chatHome(w http.ResponseWriter, r *http.Request) {
	p, cfg, user, ok := s.chatUserRead(w, r)
	if !ok {
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, rejectRateLimited)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, user)
	if err != nil {
		s.log().WarnContext(ctx, "chat home unreadable", "read", "chat link", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	unlinked := chatHomeAnswer{Needs: []chatHomeNeed{}, Rooms: []chatHomeRoom{}}
	if !found || sub == "" {
		writeJSON(w, unlinked)
		return
	}
	// The agents-group standing is the one the link page required when they linked: no live group
	// check exists, so it is assumed, never re-checked (disclosed in the API reference). ZITADEL's
	// active state is checked here, as every delegated chat path checks it.
	person := authn.Principal{Kind: envelope.ActorHuman, ID: "human:" + sub, Sub: sub}
	if s.Groups.Member != "" {
		person.Groups = []string{s.Groups.Member}
	}
	if err := s.active(ctx, person); err != nil {
		if errors.Is(err, ghidentity.ErrInactive) {
			writeJSON(w, unlinked)
			return
		}
		s.log().WarnContext(ctx, "chat home unreadable", "read", "active", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	res, err := s.needsScan(ctx, person, needsFilter{stubAs: &p})
	if err != nil {
		s.log().WarnContext(ctx, "chat home unreadable", "read", "needs", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	items, restricted := res.items, res.restricted
	rows, _, err := s.roomRows(ctx, person, &roomFilter{mine: true})
	if err != nil {
		s.log().WarnContext(ctx, "chat home unreadable", "read", "rooms", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	out := chatHomeAnswer{Linked: true, Needs: []chatHomeNeed{}, Rooms: []chatHomeRoom{}}
	roomRepos := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.Repository != "" {
			roomRepos[row.ID] = row.Repository
		}
	}
	threads := map[string][2]string{}
	for _, n := range items {
		if len(out.Needs) == chatHomeMaxNeeds {
			out.NeedsMore++
			continue
		}
		hn := chatHomeNeed{Need: n}
		hn.Repository = s.chatHomeNeedRepo(ctx, p, n.Room, roomRepos)
		hn.Channel, hn.Thread = s.chatThreadOfRoom(ctx, cfg, n.Room, threads)
		out.Needs = append(out.Needs, hn)
	}

	out.Projects = s.chatHomeProjects(ctx, p, cfg, person, rows)

	// The most recently moved rooms first; an ended task is no open room. Restricted rooms are
	// counted separately and appended only into leftover slots after public open rooms, so
	// restricted stubs never hide public rooms.
	slices.SortStableFunc(rows, func(a, b roomRow) int { return b.LastEventAt.Compare(a.LastEventAt) })
	stubbed := map[string]bool{}
	var restrictedStubs []chatHomeRoom
	stub := func(st chatStub) {
		if stubbed[st.Room] {
			return
		}
		stubbed[st.Room] = true
		out.RestrictedCount++
		restrictedStubs = append(restrictedStubs, chatHomeRoom{Room: st.Room, URL: st.URL, Restricted: true})
	}
	loginRepo := ""
	for _, row := range rows {
		if row.Phase == "Closed" || row.Phase == "Sealed" || summary.IsTerminalPhase(row.Task) {
			continue
		}
		if st, ok := s.chatStubFor(p, row.ID, row.DataClass); ok {
			stub(st)
			continue
		}
		if len(out.Rooms) == chatHomeMaxRooms {
			continue
		}
		if loginRepo == "" {
			loginRepo = row.Repository
		}
		out.Rooms = append(out.Rooms, chatHomeRoom{Room: row.ID, Repository: row.Repository, Title: row.Title,
			Phase: cmp.Or(row.Task, row.Phase), URL: row.URL})
	}
	// A restricted room with something waiting on the person is named too, as a stub: its need is
	// not listed, so the Home's restricted count is where they learn of it.
	for _, st := range restricted {
		stub(st)
	}
	for _, rs := range restrictedStubs {
		if len(out.Rooms) == chatHomeMaxRooms {
			break
		}
		out.Rooms = append(out.Rooms, rs)
	}
	if loginRepo == "" {
		for _, proj := range out.Projects {
			if !proj.Restricted && proj.Repository != "" {
				loginRepo = proj.Repository
				break
			}
		}
	}
	var through []chatRepo
	if loginRepo != "" {
		through = []chatRepo{{Repository: loginRepo}}
	}
	out.Login = s.chatLinkedLogin(ctx, sub, through)
	writeJSON(w, out)
}

// chatHomeNeedRepo resolves a need's room repository from the person's room rows or the Room CR,
// caching each lookup in seen. Restricted rooms under Lock 3 return "".
func (s *Server) chatHomeNeedRepo(ctx context.Context, p authn.Principal, room string, seen map[string]string) string {
	if room == "" {
		return ""
	}
	if repo, ok := seen[room]; ok {
		return repo
	}
	repo := ""
	if s.Rooms != nil {
		if rm, found, err := s.room(ctx, room); err == nil && found {
			if _, stubbed := s.chatStubOf(p, rm); !stubbed {
				repo = rm.Spec.Repository
			}
		}
	}
	seen[room] = repo
	return repo
}

// chatHomeProjects returns up to chatHomeMaxProjects open projects visible to person, filtered
// through projectview.Filter and Lock 3 (allowPrivateRepos). Under Lock 3 off, any project whose
// umbrella or member repository is non-public (or whose member Room CR is refused by chatStubFor)
// collapses into a restricted stub {id, url, restricted: true}. Public projects fill slots ahead
// of restricted stubs, sorted most-urgent (NeedsYou) and most-recent (ObservedAt) first.
func (s *Server) chatHomeProjects(ctx context.Context, p authn.Principal, cfg ProviderConfig, person authn.Principal, rows []roomRow) []chatHomeProject {
	if s.Projects == nil {
		return nil
	}
	all, err := s.projects(ctx)
	if err != nil {
		s.log().WarnContext(ctx, "chat home: projects unreadable, left out", errAttr(err))
		return nil
	}
	var open []factoryv1.Project
	for i := range all {
		if all[i].Status.State != factoryv1.ProjectClosed {
			open = append(open, all[i])
		}
	}
	if len(open) == 0 {
		return nil
	}
	viewer, _, _ := s.projectViewer(ctx, person, projectRepos(open), nil)
	viewer.MayStart = s.projectStarters(ctx, person, amountsUsedUp(open))
	viewer.CanRelease = s.releaser(ctx, person, open)
	live := s.projectLive(ctx, person, open, viewer)

	repoPub := map[string]bool{}
	isRepoPublic := func(repo string) bool {
		if cfg.AllowPrivateRepos {
			return true
		}
		if repo == "" {
			return false
		}
		key := strings.ToLower(repo)
		if pub, seen := repoPub[key]; seen {
			return pub
		}
		actx, cancel := context.WithTimeout(ctx, accessWait)
		defer cancel()
		pub, verr := s.chatRepoPublic(actx, repo)
		if verr != nil {
			s.log().WarnContext(ctx, "chat home: project visibility unverified, held private", "repository", logSafe(repo), errAttr(verr))
		}
		ok := verr == nil && pub
		repoPub[key] = ok
		return ok
	}

	roomDataClass := make(map[string]string, len(rows))
	roomRepo := make(map[string]string, len(rows))
	for _, row := range rows {
		roomDataClass[row.ID] = row.DataClass
		roomRepo[row.ID] = row.Repository
	}
	projectRestricted := func(proj factoryv1.Project) bool {
		if cfg.AllowPrivateRepos {
			return false
		}
		if !isRepoPublic(proj.Spec.Repository) {
			return true
		}
		for _, m := range proj.Status.Members {
			if !isRepoPublic(m.Repository) {
				return true
			}
			for _, t := range m.Tasks {
				if dc, ok := roomDataClass[t.Name]; ok {
					if r := roomRepo[t.Name]; r != "" && !isRepoPublic(r) {
						return true
					}
					if _, stubbed := s.chatStubFor(p, t.Name, dc); stubbed {
						return true
					}
					continue
				}
				if s.Rooms == nil {
					return true
				}
				rm, found, rerr := s.room(ctx, t.Name)
				if rerr != nil {
					s.log().WarnContext(ctx, "chat home: project member room unreadable, held private", "project", proj.Name, "room", t.Name, errAttr(rerr))
					return true
				}
				if !found {
					continue
				}
				roomDataClass[t.Name] = rm.Spec.DataClass
				roomRepo[t.Name] = rm.Spec.Repository
				if rm.Spec.Repository != "" && !isRepoPublic(rm.Spec.Repository) {
					return true
				}
				if _, stubbed := s.chatStubFor(p, rm.Name, rm.Spec.DataClass); stubbed {
					return true
				}
			}
		}
		return false
	}

	type entry struct {
		proj chatHomeProject
		at   time.Time
	}
	var visible, restricted []entry
	baseURL := strings.TrimSuffix(s.PublicURL, "/")
	for i := range open {
		proj := open[i]
		view, ok := projectview.Filter(proj, viewer, live)
		if !ok {
			continue
		}
		at := proj.CreationTimestamp.Time
		if view.ObservedAt != nil {
			at = *view.ObservedAt
		}
		projURL := baseURL + "/projects/" + proj.Name
		if projectRestricted(proj) {
			restricted = append(restricted, entry{
				proj: chatHomeProject{ID: proj.Name, URL: projURL, Restricted: true},
				at:   at,
			})
			continue
		}
		var spent, approved int64
		if view.Amount != nil {
			spent = view.Amount.SpentMicroUSD
			approved = view.Amount.ApprovedMicroUSD
		} else if view.CostMicroUSD != nil {
			spent = *view.CostMicroUSD
		}
		visible = append(visible, entry{
			proj: chatHomeProject{
				ID:               view.ID,
				Title:            view.Title,
				Repository:       view.Repository,
				Done:             view.Progress.Done,
				Total:            view.Progress.Total,
				NeedsYou:         view.NeedsYou,
				SpentMicroUSD:    spent,
				ApprovedMicroUSD: approved,
				URL:              projURL,
			},
			at: at,
		})
	}
	slices.SortStableFunc(visible, func(a, b entry) int {
		return cmp.Or(
			cmp.Compare(b.proj.NeedsYou, a.proj.NeedsYou),
			b.at.Compare(a.at),
			cmp.Compare(strings.ToLower(a.proj.Title), strings.ToLower(b.proj.Title)),
			cmp.Compare(a.proj.ID, b.proj.ID),
		)
	})
	slices.SortStableFunc(restricted, func(a, b entry) int {
		return cmp.Or(b.at.Compare(a.at), cmp.Compare(a.proj.ID, b.proj.ID))
	})
	out := make([]chatHomeProject, 0, min(chatHomeMaxProjects, len(visible)+len(restricted)))
	for _, e := range visible {
		if len(out) == chatHomeMaxProjects {
			break
		}
		out = append(out, e.proj)
	}
	for _, e := range restricted {
		if len(out) == chatHomeMaxProjects {
			break
		}
		out = append(out, e.proj)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// chatThreadOfRoom is room's thread binding for cfg's provider and workspace, read once per room
// into seen; none, or one that cannot be read, is "" (display only, logged).
func (s *Server) chatThreadOfRoom(ctx context.Context, cfg ProviderConfig, room string, seen map[string][2]string) (channel, thread string) {
	if s.ChatThreads == nil || room == "" {
		return "", ""
	}
	if t, ok := seen[room]; ok {
		return t[0], t[1]
	}
	t, found, err := s.ChatThreads.ChatThreadByRoom(ctx, cfg.Name, cfg.WorkspaceID, room, s.now())
	if err != nil {
		s.log().WarnContext(ctx, "chat home: thread binding unreadable, left out", "room", room, "err", err)
	}
	if err != nil || !found {
		seen[room] = [2]string{}
		return "", ""
	}
	seen[room] = [2]string{t.Channel, t.Thread}
	return t.Channel, t.Thread
}
