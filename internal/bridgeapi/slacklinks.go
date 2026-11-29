// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"net/http"
	"regexp"

	"github.com/Smana/maku/internal/sponsored"
	"github.com/Smana/maku/internal/wire"
)

// SlackLinks reads the Slack self-serve link records; *store.Store implements it.
type SlackLinks interface {
	SlackLink(ctx context.Context, team, user string) (sub string, found bool, err error)
}

// ChatLinks reads the chat self-serve link records of any provider; *store.Store implements it.
type ChatLinks interface {
	ChatLink(ctx context.Context, provider, workspace, user string) (sub string, found bool, err error)
}

var (
	slackTeamRE = regexp.MustCompile(`^T[A-Z0-9]{2,20}$`)
	slackUserRE = regexp.MustCompile(`^[UW][A-Z0-9]{2,20}$`)
)

// slackLink: GET /v1/links/slack?team=&user=, the link reader's only (LinkReader, the
// factory). The answer is the ZITADEL sub the Slack user linked, never a login: the factory resolves
// that itself. A Slack user with no link is a 404 not_linked.
func (s *Server) slackLink(w http.ResponseWriter, r *http.Request) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return
	}
	if s.SlackLinks == nil || s.LinkReader == "" || p.ID != s.LinkReader {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return
	}
	release, ok := s.admit(w, p.ID)
	if !ok {
		return
	}
	defer release()
	team, user := r.URL.Query().Get("team"), r.URL.Query().Get("user")
	if !slackTeamRE.MatchString(team) || !slackUserRE.MatchString(user) {
		fail(w, http.StatusBadRequest, wire.ReasonBadSlackUser)
		return
	}
	sub, found, err := s.SlackLinks.SlackLink(r.Context(), team, user)
	switch {
	case err != nil:
		s.logFailure(w, err, "read a slack link")
	case !found:
		fail(w, http.StatusNotFound, wire.ReasonNotLinked)
	default:
		reply(w, http.StatusOK, map[string]string{"sub": sub})
	}
}

// chatLink: GET /v1/links/chat?identity= (chat:<provider>:<workspace>/<user>, or the slack:<team>/<user>
// alias) or ?provider=&workspace=&user=, the link reader's only. Like slackLink, the answer is the
// sub, never a login. A user with no link is a 404 not_linked.
func (s *Server) chatLink(w http.ResponseWriter, r *http.Request) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return
	}
	if s.ChatLinks == nil || s.LinkReader == "" || p.ID != s.LinkReader {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return
	}
	release, ok := s.admit(w, p.ID)
	if !ok {
		return
	}
	defer release()
	q := r.URL.Query()
	id := sponsored.ChatIdentity{Provider: q.Get("provider"), Workspace: q.Get("workspace"), User: q.Get("user")}
	if raw := q.Get("identity"); raw != "" {
		var err error
		if id, err = sponsored.ParseChatIdentity(raw); err != nil {
			fail(w, http.StatusBadRequest, wire.ReasonBadChatUser)
			return
		}
	} else if !sponsored.ValidChatParts(id.Provider, id.Workspace, id.User) {
		fail(w, http.StatusBadRequest, wire.ReasonBadChatUser)
		return
	}
	sub, found, err := s.ChatLinks.ChatLink(r.Context(), id.Provider, id.Workspace, id.User)
	switch {
	case err != nil:
		s.logFailure(w, err, "read a chat link")
	case !found:
		fail(w, http.StatusNotFound, wire.ReasonNotLinked)
	default:
		reply(w, http.StatusOK, map[string]string{"sub": sub})
	}
}
