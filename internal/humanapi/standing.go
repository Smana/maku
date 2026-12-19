// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/repoaccess"
)

// githubStanding resolves p's verified GitHub identity and repository access for room from the
// broker's cached Identity and Access readers. Sponsored principals, non-humans, admins, rooms
// without a repository, and installs without Identity or Access return the zero standing without
// consulting GitHub. Any lookup error (including ghidentity.ErrInactive) returns an error and zero
// standing so callers fail closed.
func (s *Server) githubStanding(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (policy.GitHubStanding, error) {
	if p.Sponsored || p.Kind != envelope.ActorHuman || s.Groups.IsAdmin(p) ||
		room == nil || room.Spec.Repository == "" || s.Identity == nil || s.Access == nil {
		return policy.GitHubStanding{}, nil
	}
	rctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := s.Identity.Login(rctx, p.Sub, room.Spec.Repository)
	switch {
	case errors.Is(err, repoaccess.ErrNoRepository):
		return policy.GitHubStanding{}, nil
	case err != nil:
		return policy.GitHubStanding{}, err
	case login == "":
		return policy.GitHubStanding{}, nil
	}
	canRead, err := s.Access.CanRead(rctx, room.Spec.Repository, login)
	if err != nil {
		return policy.GitHubStanding{}, err
	}
	if !canRead {
		return policy.GitHubStanding{Login: login}, nil
	}
	canWrite, err := s.Access.CanWrite(rctx, room.Spec.Repository, login)
	if err != nil {
		return policy.GitHubStanding{}, err
	}
	return policy.GitHubStanding{
		Login:        login,
		CanRead:      canRead,
		CanWrite:     canWrite,
		IsMaintainer: canWrite && policy.IsGitHubApprover(room, login),
	}, nil
}

// resolveSubject computes p's standing in room from OIDC groups, Room CR overrides, and verified
// GitHub standing. Any GitHub lookup failure fails closed to zero GitHub standing.
func (s *Server) resolveSubject(ctx context.Context, room *v1alpha1.Room, p authn.Principal, driver string, webUI bool) policy.Subject {
	gh, err := s.githubStanding(ctx, room, p)
	if err != nil {
		if !errors.Is(err, ghidentity.ErrInactive) {
			s.log().WarnContext(ctx, "room standing: GitHub access unverified", "room", room.Name, "err", err)
		}
		gh = policy.GitHubStanding{}
	}
	sub := s.Groups.ResolveWithGitHub(room, p, driver, webUI, gh)
	// D8: a configured chat provider's sponsored principal gets read-only Watcher standing on rooms
	// in its configured repositories. matrix.Allowed keeps sponsored principals strictly Read-only.
	if p.Sponsored && sub.Role < policy.Watcher && s.chatSponsoredRepoAllowed(p, room.Spec.Repository) {
		sub.Role = policy.Watcher
	}
	return sub
}

// actorStanding is Actor.Standing wired by Server.Routes: it resolves p's GitHub standing for room
// and propagates lookup errors (including ghidentity.ErrInactive) so HandleVia fails closed even
// for explicit Room CR owners or members on an open WebSocket.
func (s *Server) actorStanding(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (policy.GitHubStanding, error) {
	gh, err := s.githubStanding(ctx, room, p)
	if err != nil {
		if !errors.Is(err, ghidentity.ErrInactive) {
			s.log().WarnContext(ctx, "room act standing: GitHub access unverified", "room", room.Name, "err", err)
		}
		return policy.GitHubStanding{}, err
	}
	return gh, nil
}

// chatGitHubLogin resolves sub's active linked GitHub login for room's repository. On refusal it
// returns the closed chat/Slack code.
func chatGitHubLogin(ctx context.Context, id *ghidentity.Resolver, room *v1alpha1.Room, sub string) (string, string) {
	if room == nil || room.Spec.Repository == "" || id == nil {
		return "", slackNotPermitted
	}
	rctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := id.Login(rctx, sub, room.Spec.Repository)
	switch {
	case errors.Is(err, ghidentity.ErrInactive):
		return "", slackNotLinked
	case err != nil:
		return "", slackLinkUnverified
	case login == "":
		return "", slackNotLinked
	}
	return login, ""
}

// chatGitHubCanWrite checks whether login may write repo on GitHub. On failure it returns the
// closed chat/Slack code.
func chatGitHubCanWrite(ctx context.Context, access *repoaccess.Checker, repo, login string) (bool, string) {
	if repo == "" || access == nil {
		return false, slackNotPermitted
	}
	rctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	writes, err := access.CanWrite(rctx, repo, login)
	if err != nil {
		return false, slackLinkUnverified
	}
	return writes, ""
}

// chatGitHubStanding resolves sub's GitHub login and write access on room's repository for chat
// routes. CanRead is left false because chat write gates check CanWrite and never depend on read.
func chatGitHubStanding(ctx context.Context, id *ghidentity.Resolver, access *repoaccess.Checker,
	room *v1alpha1.Room, sub string) (policy.GitHubStanding, string) {
	if room == nil || room.Spec.Repository == "" || id == nil || access == nil {
		return policy.GitHubStanding{}, slackNotPermitted
	}
	login, reject := chatGitHubLogin(ctx, id, room, sub)
	if reject != "" {
		return policy.GitHubStanding{}, reject
	}
	writes, reject := chatGitHubCanWrite(ctx, access, room.Spec.Repository, login)
	if reject != "" {
		return policy.GitHubStanding{}, reject
	}
	return policy.GitHubStanding{
		Login:        login,
		CanWrite:     writes,
		IsMaintainer: writes && policy.IsGitHubApprover(room, login),
	}, ""
}

// resolveGitHubLogin resolves a GitHub login (from an "@login" invite, D16) on repo to a room
// principal ("human:<sub>"), returning a closed rejection code (not_linked or access_unverified)
// when the user is unlinked or the lookup fails.
func (s *Server) resolveGitHubLogin(ctx context.Context, repo, login string) (string, string) {
	if repo == "" || s.Identity == nil || s.Identity.IDOf == nil || s.GitHubLink == nil || s.GitHubLink.Store == nil {
		return "", slackNotLinked
	}
	rctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	id, err := s.Identity.UserID(rctx, repo, login)
	switch {
	case errors.Is(err, repoaccess.ErrNoRepository):
		return "", slackNotLinked
	case err != nil:
		s.log().WarnContext(ctx, "invite: GitHub user lookup failed", "err", err)
		return "", reasonAccessUnverified
	case id <= 0:
		return "", slackNotLinked
	}
	sub, found, err := s.GitHubLink.Store.SubByGitHubID(rctx, id)
	switch {
	case err != nil:
		s.log().WarnContext(ctx, "invite: GitHub link lookup failed", "err", err)
		return "", reasonAccessUnverified
	case !found || sub == "":
		return "", slackNotLinked
	}
	principal := "human:" + sub
	if !memberPrincipal.MatchString(principal) {
		return "", rejectBadAction
	}
	return principal, ""
}
