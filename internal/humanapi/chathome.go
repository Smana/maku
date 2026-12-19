// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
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

// The Home's bounds: the needs it answers (the rest are counted in needsMore) and the rooms.
const (
	chatHomeMaxNeeds = 20
	chatHomeMaxRooms = 10
)

// chatHomeNeed is one needs/v1 item with the chat thread its room is followed in, when the room has
// a binding for the caller's provider and workspace.
type chatHomeNeed struct {
	summary.Need
	Channel string `json:"channel,omitempty"`
	Thread  string `json:"thread,omitempty"`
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
	Linked    bool           `json:"linked"`
	Login     string         `json:"login,omitempty"`
	Needs     []chatHomeNeed `json:"needs"`
	NeedsMore int            `json:"needsMore,omitempty"`
	Rooms     []chatHomeRoom `json:"rooms"`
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
	threads := map[string][2]string{}
	for _, n := range items {
		if !chatHomeShows(cfg, n) {
			continue
		}
		if len(out.Needs) == chatHomeMaxNeeds {
			out.NeedsMore++
			continue
		}
		hn := chatHomeNeed{Need: n}
		hn.Channel, hn.Thread = s.chatThreadOfRoom(ctx, cfg, n.Room, threads)
		out.Needs = append(out.Needs, hn)
	}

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
	var through []chatRepo
	if loginRepo != "" {
		through = []chatRepo{{Repository: loginRepo}}
	}
	out.Login = s.chatLinkedLogin(ctx, sub, through)
	writeJSON(w, out)
}

// chatHomeShows is whether the Home lists n for cfg's provider. A coordination child's authorization
// names the child's repository, which may be private while its parent is public: under Lock 3 it is
// left out, as a restricted room's need is.
func chatHomeShows(cfg ProviderConfig, n summary.Need) bool {
	return cfg.AllowPrivateRepos || n.Source.Reason != summary.ReasonCoordinationChild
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
