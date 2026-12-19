// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/repoaccess"
)

// accessWait bounds one request's GitHub checks inside routeTimeout, so a slow GitHub still
// leaves time to write the refusal.
var accessWait = 10 * time.Second

// reasonAccessUnverified is the 503 when ZITADEL or GitHub cannot answer past the cache. It never
// names the repository: the caller may not be allowed to know which one the room is on.
const reasonAccessUnverified = "access_unverified"

// verdict is D7's answer for one caller and one room.
type verdict int

const (
	denied   verdict = iota // GitHub says no, or the room is admins-only
	admitted                // an admin, or a reader of the room's repository
	unlinked                // denied: the caller has no GitHub link to check
)

// admits applies D7 before any standing rule: an admin sees every room; anyone else sees a room
// only if they can read its repository on GitHub. A room without a repository is admins-only, as
// is every room while the GitHub check is not wired. An error means the check could not be made,
// and the caller fails closed. A repository the App cannot see is unreadable, not an error.
func (s *Server) admits(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (bool, error) {
	v, err := s.gate(ctx, room, p)
	return v == admitted, err
}

// gate is admits, saying also when the caller is denied for having no GitHub link.
func (s *Server) gate(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (verdict, error) {
	if p.Sponsored {
		if slices.ContainsFunc(room.Spec.Members, func(m v1alpha1.Member) bool {
			return m.Principal == p.ID && policy.ParseRole(m.Role) >= policy.Watcher
		}) {
			return admitted, nil
		}
		// D8: a configured chat provider's sponsored principal reads rooms in its configured
		// repositories without needing explicit Room.spec.members (Lock 3 chatStubOf still collapses
		// non-public rooms when allowPrivateRepos is false).
		if s.chatSponsoredRepoAllowed(p, room.Spec.Repository) {
			return admitted, nil
		}
		return denied, nil
	}
	if s.Groups.IsAdmin(p) {
		return admitted, nil
	}
	if room.Spec.Repository == "" || s.Access == nil || s.Identity == nil {
		return denied, nil
	}
	login, err := s.Identity.Login(ctx, p.Sub, room.Spec.Repository)
	switch {
	case errors.Is(err, repoaccess.ErrNoRepository):
		return denied, nil
	case err != nil:
		return denied, err
	case login == "":
		return unlinked, nil
	}
	ok, err := s.Access.CanRead(ctx, room.Spec.Repository, login)
	if !ok {
		return denied, err
	}
	return admitted, err
}

// chatSponsoredRepoAllowed reports whether p is a configured chat provider's sponsored principal
// whose explicit SponsoredRepositories upper bound covers repo (D8, D11). Non-chat sponsored
// principals, empty repositories, and nil/empty allowlists fail closed.
func (s *Server) chatSponsoredRepoAllowed(p authn.Principal, repo string) bool {
	if !p.Sponsored || repo == "" || s.SponsoredRepositories == nil {
		return false
	}
	if _, isChat := s.chatProviderOf(p.ID); !isChat {
		return false
	}
	allowed := s.SponsoredRepositories[p.ID]
	for r, ok := range allowed {
		if ok && (r == "*" || strings.EqualFold(r, repo)) {
			return true
		}
	}
	return false
}

// writes reports whether p may write room's repository on GitHub, through the same Identity and
// Access the Slack route reads (HR28). No admin standing short-cuts it, as on Slack: a room with
// no repository, an unwired check, a sponsored principal or an unlinked caller writes nothing.
func (s *Server) writes(ctx context.Context, room *v1alpha1.Room, p authn.Principal) (bool, error) {
	return s.writesRepository(ctx, room.Spec.Repository, p)
}

// writesRepository is writes' rule for a repository that is no room's: a project's umbrella.
func (s *Server) writesRepository(ctx context.Context, repository string, p authn.Principal) (bool, error) {
	if p.Sponsored || repository == "" || s.Access == nil || s.Identity == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	login, err := s.Identity.Login(ctx, p.Sub, repository)
	switch {
	case errors.Is(err, repoaccess.ErrNoRepository):
		return false, nil
	case err != nil:
		return false, err
	case login == "":
		return false, nil
	}
	return s.Access.CanWrite(ctx, repository, login)
}

// The X-Rooms-Access header of GET /api/rooms (ruling R21): why a list may be short, about the
// caller alone, so it tells no room's existence. maku turns it into a hint.
const (
	accessHeader     = "X-Rooms-Access"
	accessOK         = "ok"
	accessUnlinked   = "unlinked"   // not an admin, and no GitHub link on the ZITADEL user
	accessUnverified = "unverified" // a check failed past the cache, or none is wired
)
