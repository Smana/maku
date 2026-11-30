// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/sponsored"
)

// GET /api/chat/repos (v5 §2.3): the repositories a linked chat user may file into, so a DM needs
// no static channel binding. The list is the intersection of what the factory serves the caller
// (planRepositories, the New task picker's list: for a sponsored caller the factory already holds
// it to the principal's repositories, an exact list with no wildcard) and the repositories where the
// linked person may start a task (the factory's catalogue standing for them); a private repository
// is marked with the three-lock gate's verdict (v5 §2.2). The principal's caps are the factory's
// too, read from the same catalogue: the broker holds none (v5 §2.3). A linked caller's answer also
// names the person's GitHub login (ruling R11), display only: App Home shows the handle it is
// linked as.

// chatReposPath is the route.
const chatReposPath = "/api/chat/repos"

// chatReposMax bounds the catalogue reads one request may cost.
const chatReposMax = 50

// The private-repository gate's reasons, one per lock (v5 §2.2). A visibility the broker could not
// read is reasonAccessUnverified, the spec's word for it.
const (
	reasonPrivateCodeUnacknowledged = "private_code_unacknowledged"
	reasonPrivatePlannerUnavailable = "private_planner_unavailable"
	reasonChatPrivateReposDisabled  = "chat_private_repos_disabled"
)

// ChatPrivateLocks are the three locks a private repository needs before chat may file into it
// (v5 §2.2): all three must hold.
type ChatPrivateLocks struct {
	// Acknowledged is Lock 1: the Repository's spec.privateCode.acknowledged.
	Acknowledged bool
	// InternalPlanner is Lock 2: human.intake.plan.internal is configured, so private text never
	// crosses a public model route.
	InternalPlanner bool
	// ProviderAllows is Lock 3: the provider's allowPrivateRepos.
	ProviderAllows bool
}

// Eligible is the gate's verdict: true when every lock holds, else false and the first failing
// lock's reason, in lock order.
func (l ChatPrivateLocks) Eligible() (ok bool, reason string) {
	switch {
	case !l.Acknowledged:
		return false, reasonPrivateCodeUnacknowledged
	case !l.InternalPlanner:
		return false, reasonPrivatePlannerUnavailable
	case !l.ProviderAllows:
		return false, reasonChatPrivateReposDisabled
	}
	return true, ""
}

// chatPrivateLocks is the gate's input for cfg's provider: Locks 2 and 3 from the broker's own
// config, Lock 1 as the caller read it (acknowledged).
func (s *Server) chatPrivateLocks(cfg ProviderConfig, acknowledged bool) ChatPrivateLocks {
	return ChatPrivateLocks{Acknowledged: acknowledged, InternalPlanner: s.Intake != nil && s.Intake.InternalModel != nil,
		ProviderAllows: cfg.AllowPrivateRepos}
}

// chatRepo is one repository as /api/chat/repos answers it.
type chatRepo struct {
	Repository string `json:"repository"`
	Private    bool   `json:"private"`
	// Eligible is whether chat may file into it; Reason says why not.
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason,omitempty"`
	// AllowChatPrivate is a private repository every lock admits.
	AllowChatPrivate bool   `json:"allowChatPrivate"`
	DefaultWorkflow  string `json:"defaultWorkflow,omitempty"`
	// MaxCostUSD is the lower of the default workflow's ceiling and the principal's maxCostUSD;
	// DailyUSD the principal's daily breaker. Both are the factory's.
	MaxCostUSD float64 `json:"maxCostUSD,omitempty"`
	DailyUSD   float64 `json:"dailyUSD,omitempty"`
}

// chatRepos is GET /api/chat/repos?user=<u>[&provider=<p>&workspace=<w>]: the provider and the
// workspace are the caller's configured ones, and a query naming others is refused. The answer is
// {"linked", "login"?, "repositories"}.
func (s *Server) chatRepos(w http.ResponseWriter, r *http.Request) {
	p, cfg, user, ok := s.chatUserRead(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	sub, found, err := s.ChatLinks.ChatLink(ctx, cfg.Name, cfg.WorkspaceID, user)
	if err != nil {
		s.log().WarnContext(ctx, "chat repos unreadable", "read", "chat link", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	type answer struct {
		Linked       bool       `json:"linked"`
		Login        string     `json:"login,omitempty"`
		Repositories []chatRepo `json:"repositories"`
	}
	w.Header().Set("Cache-Control", "no-store")
	if !found || sub == "" {
		writeJSON(w, answer{Repositories: []chatRepo{}})
		return
	}
	repos, err := s.chatEligibleRepos(ctx, p, cfg, sponsored.FormatChatIdentity(cfg.Name, cfg.WorkspaceID, user))
	if err != nil {
		s.log().WarnContext(ctx, "chat repos unreadable", "read", "catalogue", "err", err)
		chatAnswer(w, http.StatusServiceUnavailable, slackUnavailable)
		return
	}
	writeJSON(w, answer{Linked: true, Login: s.chatLinkedLogin(ctx, sub, repos), Repositories: repos})
}

// chatUserRead is the caller and the chat user of a per-user chat read: ?user=<u>, and provider and
// workspace, when given, the caller's own (403 not_permitted otherwise). It answers the refusal itself.
func (s *Server) chatUserRead(w http.ResponseWriter, r *http.Request) (authn.Principal, ProviderConfig, string, bool) {
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return authn.Principal{}, ProviderConfig{}, "", false
	}
	q := r.URL.Query()
	if (q.Has("provider") && q.Get("provider") != cfg.Name) || (q.Has("workspace") && q.Get("workspace") != cfg.WorkspaceID) {
		chatAnswer(w, http.StatusForbidden, slackNotPermitted)
		return authn.Principal{}, ProviderConfig{}, "", false
	}
	user := q.Get("user")
	if !chatUserShaped(cfg.Name, user) {
		chatAnswer(w, http.StatusBadRequest, slackBadRequest)
		return authn.Principal{}, ProviderConfig{}, "", false
	}
	return p, cfg, user, true
}

// chatLinkedLogin is the linked person's GitHub login, read through an installation repository:
// the first one answered, else the self-serve link's. It is display only, so a person with no
// GitHub link, no repository to read through or an identity that cannot be read answers "", logged.
func (s *Server) chatLinkedLogin(ctx context.Context, sub string, repos []chatRepo) string {
	repository := ""
	if len(repos) > 0 {
		repository = repos[0].Repository
	} else if s.SlackLink != nil {
		repository = s.SlackLink.Repository
	}
	if repository == "" {
		return ""
	}
	login, err := s.viewerGitHubLogin(ctx, authn.Principal{Sub: sub}, repository)
	if err != nil {
		s.log().WarnContext(ctx, "chat repos: GitHub login unreadable, left out", "err", err)
		return ""
	}
	return login
}

// chatEligibleRepos is the intersection for onBehalfOf. A repository whose standing the factory
// refuses or cannot answer is left out: standing fails closed. A private one the factory serves has
// Lock 1, since the factory serves no private repository without spec.privateCode.acknowledged
// (v4 D3); its visibility is the planner's read, and one it cannot read is not eligible.
func (s *Server) chatEligibleRepos(ctx context.Context, p authn.Principal, cfg ProviderConfig, onBehalfOf string) ([]chatRepo, error) {
	if s.Catalogue == nil {
		return nil, errCatalogueUnavailable
	}
	served, err := s.planRepositories(ctx, p)
	if err != nil {
		return nil, err
	}
	out := []chatRepo{}
	for _, repo := range served {
		if len(out) == chatReposMax {
			break
		}
		cat, err := s.Catalogue.Get(ctx, p, repo, onBehalfOf)
		if err != nil {
			if errors.Is(err, errCatalogueUnavailable) {
				s.log().WarnContext(ctx, "chat repos: standing unreadable, repository left out", "repository", repo, "err", err)
			}
			continue
		}
		if !cat.Maintainer && !cat.Starter {
			continue
		}
		c := chatRepo{Repository: repo, DefaultWorkflow: cat.DefaultWorkflow, MaxCostUSD: dmCeiling(cat, cat.DefaultWorkflow)}
		if pc := cat.Principal; pc != nil {
			c.DailyUSD = pc.DailyUSD
		}
		public, err := s.chatRepoPublic(ctx, repo)
		switch {
		case err != nil:
			c.Private, c.Reason = true, reasonAccessUnverified
		case public:
			c.Eligible = true
		default:
			c.Private = true
			c.Eligible, c.Reason = s.chatPrivateLocks(cfg, true).Eligible()
			c.AllowChatPrivate = c.Eligible
		}
		out = append(out, c)
	}
	return out, nil
}

// dmCeiling is a DM's max_cost for workflow (v5 §2.4): the lower of the workflow's ceiling and the
// principal's maxCostUSD, whichever are set; 0 when neither is.
func dmCeiling(cat catalogue.Catalogue, workflow string) float64 {
	ceiling := cat.Profiles[workflow].CeilingUSD
	if pc := cat.Principal; pc != nil && pc.MaxCostUSD > 0 && (ceiling == 0 || pc.MaxCostUSD < ceiling) {
		ceiling = pc.MaxCostUSD
	}
	return ceiling
}

// chatRepoPublic is the broker's visibility read (Server.Visibility), else the planner's; without
// either nothing can say, and the caller fails closed.
func (s *Server) chatRepoPublic(ctx context.Context, repo string) (bool, error) {
	vis := s.Visibility
	if vis == nil && s.Intake != nil {
		vis = s.Intake.Public
	}
	if vis == nil {
		return false, errors.New("no visibility read: the factory App is not configured")
	}
	return vis.Public(ctx, repo)
}
