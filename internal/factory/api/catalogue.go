// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
)

// catalogueListRoute is the served repository list's path: GET /v1/catalogue.
const catalogueListRoute = "GET /v1/catalogue"

// catalogueRoute is the catalogue's path: GET /v1/catalogue/{owner}/{name}.
const catalogueRoute = "GET /v1/catalogue/{owner}/{name}"

// catalogueRepositories is GET /v1/catalogue: the names of the repositories this factory serves that
// the caller reads.
func (s *Server) catalogueRepositories(w http.ResponseWriter, r *http.Request) {
	out, ok, _ := s.readableRepositories(w, r, s.Cfg.Current(), true)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, map[string][]string{"repositories": out})
}

// readableRepositories are the names of the repositories this factory serves (public ones and
// private ones whose acknowledgement is set, sorted, WF12), for a caller with the
// member role or, when allowSponsored is true, a declared sponsored principal narrowed to its own
// repositories. The broker's own system token (D33, for a local-mode human) reads every one this
// factory owns: it has no human to check on GitHub, and has already checked the human's standing
// itself. It writes the refusal of any other caller, and ok is false. err is a check GitHub did
// not answer: its repository is left out.
func (s *Server) readableRepositories(w http.ResponseWriter, r *http.Request, cfg *config.Config, allowSponsored bool) (out []string, ok bool, err error) {
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return nil, false, nil
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return nil, false, nil
	}
	var sp *config.Sponsored
	broker := false
	switch {
	case brokerRead(p):
		broker = true
	case p.Internal:
		refuse(w, http.StatusForbidden, "human_only")
		return nil, false, nil
	case p.Sponsored:
		if !allowSponsored {
			refuse(w, http.StatusForbidden, "human_only")
			return nil, false, nil
		}
		sp = cfg.SponsoredBy(p.ID)
		if sp == nil {
			refuse(w, http.StatusForbidden, "human_only")
			return nil, false, nil
		}
	case p.Kind != envelope.ActorHuman || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
		return nil, false, nil
	}
	served := catalogue.Repositories(cfg)
	keep := make([]bool, len(served))
	var g errgroup.Group
	g.SetLimit(repoCheckLimit)
	for i, name := range served {
		if s.PrivateRefused != nil && s.PrivateRefused(name) && !cfg.RepositoryFor(name).PrivateCodeAcknowledged() {
			continue
		}
		if s.Owned != nil && !s.Owned(name) { // v2 D7: another factory's repositories are not this one's to list
			continue
		}
		if broker {
			keep[i] = s.Owned != nil
			continue
		}
		if sp != nil {
			keep[i] = slices.ContainsFunc(sp.Repositories, func(allowed string) bool {
				return strings.EqualFold(allowed, name)
			})
			continue
		}
		g.Go(func() error {
			can, err := s.reads(r.Context(), p, name)
			keep[i] = err == nil && can
			return err
		})
	}
	err = g.Wait()
	out = make([]string, 0, len(served))
	for i, name := range served {
		if keep[i] {
			out = append(out, name)
		}
	}
	return out, true, err
}

// catalogue is GET /v1/catalogue/{owner}/{name}[?onBehalfOf=slack:<team>/<user>]: what the
// repository offers at intake, from the accepted config snapshot (P2). It reads nothing on GitHub
// but the caller's own access. A human reads it as themselves; a sponsored principal reads it for
// the Slack user it names, resolved as POST /v1/tasks resolves it (P17). A repository the config
// does not serve, or the caller cannot read, is a 404 that names nothing. The route is mounted
// whenever the API is: it is not behind policyManagement.promotion.
func (s *Server) catalogue(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, err := s.Auth.Authenticate(r)
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	asked := r.PathValue("owner") + "/" + r.PathValue("name")
	var login string
	switch {
	case p.Internal:
		refuse(w, http.StatusForbidden, "human_only")
		return
	case p.Sponsored:
		repo, code, reason := "", 0, ""
		if login, repo, code, reason = s.catalogueSponsored(r.Context(), cfg, p, asked, r.URL.Query().Get("onBehalfOf")); reason != "" {
			refuse(w, code, reason)
			return
		}
		asked = repo
	case p.Kind != envelope.ActorHuman || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
		return
	default:
		repo := s.readable(cfg, w, r, p, asked)
		if repo == "" {
			return
		}
		asked = repo
		if s.Logins != nil {
			if login, err = s.Logins.Login(r.Context(), p.Sub, repo); err != nil {
				refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
				return
			}
		}
	}
	rc := cfg.RepositoryFor(asked)
	if rc == nil {
		refuse(w, http.StatusNotFound, "not_found")
		return
	}
	c, ok := catalogue.Build(cfg, asked, login != "" && rc.IsMaintainer(login))
	if !ok {
		refuse(w, http.StatusNotFound, "not_found")
		return
	}
	c.Starter = login != "" && rc.MayStart(login, cfg.Budgets)
	if !c.Starter && !p.Sponsored {
		c.Starters = rc.Maintainers
	}
	if s.Releases != nil {
		c.Releases = s.Releases(rc.Name)
	}
	if p.Sponsored {
		if sp := cfg.SponsoredBy(p.ID); sp != nil {
			c.Principal = &catalogue.PrincipalCaps{MaxCostUSD: sp.MaxCostUSD, DailyUSD: sp.DailyUSD}
		}
	}
	if s.StagesCache != nil {
		for i := range c.Classes {
			if usd, of, ok := s.StagesCache.Typical(asked, c.Classes[i].Name); ok {
				c.Classes[i].TypicalUSD = usd
				c.Classes[i].TypicalOf = of
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, c)
}

// catalogueSponsored is a sponsored principal's reading: the login its onBehalfOf resolves to and
// the repository as the config spells it. Without onBehalfOf there is no one to be a maintainer
// for, so the answer is human_only; a repository outside the principal's list is a 404.
func (s *Server) catalogueSponsored(ctx context.Context, cfg *config.Config, p authn.Principal, asked, onBehalfOf string) (login, repo string, code int, reason string) {
	sp := cfg.SponsoredBy(p.ID)
	if sp == nil || onBehalfOf == "" {
		return "", "", http.StatusForbidden, "human_only"
	}
	repo = canonicalRepository(sp.Repositories, asked)
	if !slices.Contains(sp.Repositories, repo) {
		return "", "", http.StatusNotFound, "not_found"
	}
	login, code, reason = s.onBehalfLogin(ctx, sp, onBehalfOf, repo)
	return login, repo, code, reason
}
