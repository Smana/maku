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
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// Chat project reads and project-card bindings (Slack v6, D11):
//   - GET /api/chat/projects/{id}: Lock-3 filtered project/v1 view for a chat provider's sponsored
//     principal. Private repositories (or members whose Room CR is non-public) collapse into
//     restricted counts/stubs when allowPrivateRepos is false.
//   - GET /api/chat/projects?selector=<id|owner/name#N|url>[&user=<u>][&repo=<r>...]: server-side
//     selector resolution with optional per-user chat_links + GitHub CanRead authorization (for DM
//     lookups) and optional repository scope narrowing (for channel lookups).
//   - GET /api/chat/project-cards?project=<id>[&channel=<ch>] and PUT /api/chat/project-cards:
//     per-workspace card message bindings stored in Postgres chat_project_cards.

const (
	chatProjectsPath     = "/api/chat/projects"
	chatProjectCardsPath = "/api/chat/project-cards"
	maxChatProjectRepos  = 64
)

// ChatProjectCardStore persists per-channel live-edited Project card message ids; *store.Store has it.
type ChatProjectCardStore interface {
	UpsertChatProjectCard(ctx context.Context, c store.ChatProjectCard, now time.Time) error
	GetChatProjectCard(ctx context.Context, provider, workspace, projectID, channelID string, now time.Time) (store.ChatProjectCard, bool, error)
	ListChatProjectCards(ctx context.Context, provider, workspace, projectID string, now time.Time) ([]store.ChatProjectCard, error)
}

var _ ChatProjectCardStore = (*store.Store)(nil)

type chatProjectOut struct {
	projectwire.View
	// Private is true when Lock 3 collapsed the project's umbrella itself into a restricted stub.
	Private bool `json:"private,omitempty"`
}

type chatProjectCardIn struct {
	Project string `json:"project"`
	Channel string `json:"channel"`
	Message string `json:"message"`
}

type chatProjectCardOut struct {
	Project   string    `json:"project"`
	Channel   string    `json:"channel"`
	Message   string    `json:"message"`
	UpdatedAt time.Time `json:"updatedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func chatProjectCardOutOf(c store.ChatProjectCard) chatProjectCardOut {
	return chatProjectCardOut{
		Project:   c.ProjectID,
		Channel:   c.ChannelID,
		Message:   c.MessageID,
		UpdatedAt: c.UpdatedAt,
		ExpiresAt: c.ExpiresAt,
	}
}

func (s *Server) chatProjectCardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+chatProjectCardsPath, s.chatProjectCardsGet)
	mux.HandleFunc("PUT "+chatProjectCardsPath, s.chatProjectCardsPut)
}

// chatProjectGet serves GET /api/chat/projects/{id} to a configured chat provider's sponsored
// principal under Lock 3 and the principal's configured repository scope.
func (s *Server) chatProjectGet(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	id := r.PathValue("id")
	if !envelope.ValidID(id) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	if s.Projects == nil {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	project, err := s.Projects.Get(ctx, id)
	switch {
	case errors.Is(err, projectview.ErrNoProject):
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	case err != nil:
		s.log().WarnContext(ctx, "chat project unreadable", "project", id, errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	s.serveChatProject(ctx, w, p, cfg, project, nil, nil)
}

// chatProjectQuery serves GET /api/chat/projects?selector=<id|owner/name#N|url>[&user=<u>][&repo=<r>...]
// for on-demand chat lookups. Selector resolution runs server-side against mirrored Projects using
// projectwire.Selector.Matches (case-insensitive repository matching). When user is supplied, active
// chat_links and GitHub CanRead authorization are enforced before returning any project or stub.
func (s *Server) chatProjectQuery(w http.ResponseWriter, r *http.Request) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	if !s.take(&s.readLimits, p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		chatAnswer(w, http.StatusTooManyRequests, slackRateLimited)
		return
	}
	q := r.URL.Query()
	if (q.Has("provider") && q.Get("provider") != cfg.Name) || (q.Has("workspace") && q.Get("workspace") != cfg.WorkspaceID) {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	}
	sel, err := projectwire.ParseSelector(q.Get("selector"))
	if err != nil {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	user := q.Get("user")
	if user != "" && !chatUserShaped(cfg.Name, user) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	repos := q["repo"]
	if len(repos) > maxChatProjectRepos {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	for _, repo := range repos {
		if !repositoryRE.MatchString(repo) {
			chatAnswer(w, http.StatusBadRequest, slackBadRequest)
			return
		}
	}
	if s.Projects == nil {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	var personPtr *authn.Principal
	if user != "" {
		if s.ChatLinks == nil {
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		sub, found, lerr := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, user)
		if lerr != nil {
			s.log().WarnContext(ctx, "chat project query unreadable", "read", "chat link", errAttr(lerr))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		if !found || sub == "" {
			chatAnswer(w, http.StatusForbidden, slackNotLinked)
			return
		}
		person := authn.Principal{Kind: envelope.ActorHuman, ID: "human:" + sub, Sub: sub}
		if s.Groups.Member != "" {
			person.Groups = []string{s.Groups.Member}
		}
		if aerr := s.active(ctx, person); aerr != nil {
			if errors.Is(aerr, ghidentity.ErrInactive) {
				chatAnswer(w, http.StatusForbidden, slackNotLinked)
				return
			}
			s.log().WarnContext(ctx, "chat project query unreadable", "read", "active", errAttr(aerr))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		personPtr = &person
	}

	var project factoryv1.Project
	if sel.ID != "" {
		project, err = s.Projects.Get(ctx, sel.ID)
		switch {
		case errors.Is(err, projectview.ErrNoProject):
			chatAnswer(w, http.StatusNotFound, slackNotFound)
			return
		case err != nil:
			s.log().WarnContext(ctx, "chat project unreadable", "project", sel.ID, errAttr(err))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
	} else {
		all, lerr := s.projects(ctx)
		if lerr != nil {
			s.log().WarnContext(ctx, "chat projects unreadable", errAttr(lerr))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		matched := false
		for i := range all {
			if sel.Matches(all[i].Name, all[i].Spec.Repository, int(all[i].Spec.Issue)) {
				project = all[i]
				matched = true
				break
			}
		}
		if !matched {
			chatAnswer(w, http.StatusNotFound, slackNotFound)
			return
		}
	}

	s.serveChatProject(ctx, w, p, cfg, project, personPtr, repos)
}

func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p authn.Principal, cfg ProviderConfig, project factoryv1.Project, person *authn.Principal, allowedRepos []string) {
	if !s.sponsoredRepoAllowed(p.ID, project.Spec.Repository) {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	if len(allowedRepos) > 0 && !slices.ContainsFunc(allowedRepos, func(r string) bool { return strings.EqualFold(r, project.Spec.Repository) }) {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}

	var userViewer projectview.Viewer
	if person != nil {
		repos := projectRepos([]factoryv1.Project{project})
		seen := make(map[string]bool, len(repos))
		for _, r := range repos {
			seen[r] = true
		}
		for _, m := range project.Status.Members {
			for _, pr := range m.PullRequests {
				if pr.Repository != "" && !seen[pr.Repository] {
					seen[pr.Repository] = true
					repos = append(repos, pr.Repository)
				}
			}
		}
		var access string
		var unverified map[string]bool
		userViewer, access, unverified = s.projectViewer(ctx, *person, repos, nil)
		if !userViewer.CanRead(project.Spec.Repository) {
			switch {
			case access == accessUnlinked:
				chatAnswer(w, http.StatusForbidden, slackNotLinked)
			case unverified[project.Spec.Repository]:
				chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			default:
				chatAnswer(w, http.StatusNotFound, slackNotFound)
			}
			return
		}
	}

	// Resolve Lock 3, sponsored-scope, and optional user-CanRead visibility once per distinct
	// repository across the umbrella, every member, and every cross-repo linked pull request.
	repoVisible := make(map[string]bool)
	resolveRepo := func(repo string) {
		if repo == "" {
			return
		}
		key := strings.ToLower(repo)
		if _, seen := repoVisible[key]; seen {
			return
		}
		if !s.sponsoredRepoAllowed(p.ID, repo) {
			repoVisible[key] = false
			return
		}
		if person != nil && !userViewer.CanRead(repo) {
			repoVisible[key] = false
			return
		}
		if cfg.AllowPrivateRepos {
			repoVisible[key] = true
			return
		}
		pub, verr := s.chatRepoPublic(ctx, repo)
		if verr != nil {
			s.log().WarnContext(ctx, "chat project visibility unverified, held private", "project", project.Name, "repository", repo, errAttr(verr))
		}
		repoVisible[key] = verr == nil && pub
	}
	resolveRepo(project.Spec.Repository)
	for _, m := range project.Status.Members {
		resolveRepo(m.Repository)
		for _, pr := range m.PullRequests {
			resolveRepo(pr.Repository)
		}
	}
	isRepoVisible := func(repo string) bool {
		if repo == "" {
			return false
		}
		return repoVisible[strings.ToLower(repo)]
	}

	w.Header().Set("Cache-Control", "no-store")
	if !isRepoVisible(project.Spec.Repository) {
		state := factoryv1.ProjectOpen
		if project.Status.State == factoryv1.ProjectClosed {
			state = factoryv1.ProjectClosed
		}
		writeJSON(w, chatProjectOut{
			View: projectwire.View{
				Schema:     projectwire.Schema,
				ID:         project.Name,
				URL:        s.PublicURL + "/projects/" + project.Name,
				State:      state,
				Restricted: len(project.Status.Members),
				Groups:     []projectwire.Group{},
			},
			Private: true,
		})
		return
	}

	// Inspect live rooms for visible members, applying Room CR DataClass Lock 3 checks across
	// every task (not only the newest) and stripping non-visible cross-repo linked PRs.
	filtered := *project.DeepCopy()
	kept := make([]factoryv1.ProjectMember, 0, len(filtered.Status.Members))
	live := make(map[string]projectview.Live)
	extraRestricted := 0
	for _, m := range filtered.Status.Members {
		if !isRepoVisible(m.Repository) {
			kept = append(kept, m) // projectview.Filter counts it in Restricted
			continue
		}
		if len(m.Tasks) > 0 {
			if !cfg.AllowPrivateRepos && s.Rooms == nil {
				extraRestricted++
				continue
			}
			if s.Rooms != nil {
				memberRestricted := false
				for i, task := range m.Tasks {
					roomCR, found, rerr := s.room(ctx, task.Name)
					if rerr != nil {
						s.log().WarnContext(ctx, "chat project member room unreadable", "project", project.Name, "room", task.Name, errAttr(rerr))
						if !cfg.AllowPrivateRepos {
							memberRestricted = true
							break
						}
						continue
					}
					if !found {
						continue
					}
					if roomCR.Spec.Repository != "" {
						resolveRepo(roomCR.Spec.Repository)
						if !isRepoVisible(roomCR.Spec.Repository) {
							memberRestricted = true
							break
						}
					}
					if !cfg.AllowPrivateRepos && roomCR.Spec.DataClass != "public" {
						memberRestricted = true
						break
					}
					if i == 0 {
						live[roomCR.Name] = s.chatProjectRoomLive(ctx, roomCR)
					}
				}
				if memberRestricted {
					extraRestricted++
					continue
				}
			}
		}
		if len(m.PullRequests) > 0 {
			prs := make([]factoryv1.ProjectPullRequest, 0, len(m.PullRequests))
			for _, pr := range m.PullRequests {
				if isRepoVisible(cmp.Or(pr.Repository, m.Repository)) {
					prs = append(prs, pr)
				}
			}
			m.PullRequests = prs
		}
		kept = append(kept, m)
	}
	filtered.Status.Members = kept

	viewer := projectview.Viewer{CanRead: isRepoVisible}
	view, ok := projectview.Filter(filtered, viewer, live)
	if !ok {
		chatAnswer(w, http.StatusNotFound, slackNotFound)
		return
	}
	if extraRestricted > 0 {
		view.Restricted += extraRestricted
		view.CostMicroUSD = nil
	}
	writeJSON(w, chatProjectOut{View: view})
}

func (s *Server) sponsoredRepoAllowed(principalID, repo string) bool {
	if repo == "" || s.SponsoredRepositories == nil {
		return false
	}
	allowed := s.SponsoredRepositories[principalID]
	for r, ok := range allowed {
		if ok && strings.EqualFold(r, repo) {
			return true
		}
	}
	return false
}

func (s *Server) chatProjectRoomLive(ctx context.Context, roomCR *v1alpha1.Room) projectview.Live {
	taskPhase, issue, pr := "", 0, 0
	if t := roomCR.Status.Task; t != nil {
		taskPhase, issue, pr = t.Phase, int(t.Issue), int(t.PR)
	}
	state := summary.Coarse(taskPhase, roomCR.Status.Phase, s.nextRun(roomCR.Name))
	in := summary.StatusIn{
		State:    state,
		Phase:    cmp.Or(taskPhase, roomCR.Status.Phase),
		PR:       pr,
		Issue:    issue,
		Now:      s.now(),
		WaitsFor: waitsFor(taskPhase, s.taskFacts(ctx, roomCR)),
	}
	in.MergedByHand = roomCR.Status.Task != nil && roomCR.Status.Task.MergedByHand
	if roomCR.Status.Phase == "Closed" || roomCR.Status.Phase == "Sealed" {
		in.Phase = roomCR.Status.Phase
	}
	live := projectview.Live{Author: s.roomAuthorFor(roomCR)}
	if st := summary.StatusLine(in); st.Kind != "" {
		live.Status = &projectwire.Status{Kind: st.Kind, Icon: st.Icon, Text: st.Words}
	}
	return live
}

// chatProjectCardsGet serves GET /api/chat/project-cards?project=<id>[&channel=<ch>], strictly
// scoped to the caller's configured (provider, workspace).
func (s *Server) chatProjectCardsGet(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if (q.Has("provider") && q.Get("provider") != cfg.Name) || (q.Has("workspace") && q.Get("workspace") != cfg.WorkspaceID) {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return
	}
	projectID := q.Get("project")
	channelID := q.Get("channel")
	if !envelope.ValidID(projectID) || (channelID != "" && !chatChannelShaped(cfg.Name, channelID)) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	out := []chatProjectCardOut{}
	if channelID != "" {
		c, found, err := s.ChatProjectCards.GetChatProjectCard(ctx, cfg.Name, cfg.WorkspaceID, projectID, channelID, s.now())
		if err != nil {
			s.log().WarnContext(ctx, "chat project card unreadable", errAttr(err))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		if found {
			out = append(out, chatProjectCardOutOf(c))
		}
	} else {
		rows, err := s.ChatProjectCards.ListChatProjectCards(ctx, cfg.Name, cfg.WorkspaceID, projectID, s.now())
		if err != nil {
			s.log().WarnContext(ctx, "chat project cards unreadable", errAttr(err))
			chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
			return
		}
		for _, c := range rows {
			out = append(out, chatProjectCardOutOf(c))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Cards []chatProjectCardOut `json:"cards"`
	}{Cards: out})
}

// chatProjectCardsPut serves PUT /api/chat/project-cards, strictly scoped to the caller's
// configured (provider, workspace).
func (s *Server) chatProjectCardsPut(w http.ResponseWriter, r *http.Request) {
	_, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	var in chatProjectCardIn
	if !decodeChatBody(w, r, &in) || !envelope.ValidID(in.Project) ||
		!chatChannelShaped(cfg.Name, in.Channel) || !chatThreadShaped(cfg.Name, in.Message) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	if err := s.ChatProjectCards.UpsertChatProjectCard(ctx, store.ChatProjectCard{
		Provider:  cfg.Name,
		Workspace: cfg.WorkspaceID,
		ProjectID: in.Project,
		ChannelID: in.Channel,
		MessageID: in.Message,
	}, s.now()); err != nil {
		s.log().WarnContext(ctx, "chat project card unwritable", errAttr(err))
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	chatAnswer(w, http.StatusOK, "ok")
}
