// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// needsVersion is the schema the door's answer carries, as summary/v1 names the summary's: one shape for
// the browser, the CLI and (PR 3's tool) the App, so a client reads a version and not a guess (CD21, CD28).
const needsVersion = "needs/v1"

// The needs scopes (D14): mine (default: caller's direct needs and unread mentions) or team
// (adds open actionable teammate needs the caller has standing to unblock).
const (
	needsScopeMine = "mine"
	needsScopeTeam = "team"
)

func parseNeedsScope(raw string) (string, bool) {
	switch raw {
	case "", needsScopeMine:
		return needsScopeMine, true
	case needsScopeTeam:
		return needsScopeTeam, true
	default:
		return "", false
	}
}

// The needs list's metric labels: bounded, as every label of the set is.
const (
	needsSurfaceAPI = "api" // GET /api/needs, the human token's door (CD28)
	needsOutcomeOK  = "ok"
	// needsOutcomeUnread is a list served with a room whose state could not be read: the items are the
	// readable rooms', and the caller is told so.
	needsOutcomeUnread = "unread"
	// needsOutcomeRefused is a caller or a cursor this route would not read: nothing is listed.
	needsOutcomeRefused = "refused"
	// needsOutcomeError is a list the broker could not read at all: no room was listed.
	needsOutcomeError = "error"
)

// needsEnvelope is GET /api/needs' answer: needs/v1's items across the rooms the caller may read, the
// cursor to ask from next, what a room whose state could not be read was, and why the list may be short
// (access, the X-Rooms-Access header the room list sets).
type needsEnvelope struct {
	APIVersion string `json:"apiVersion"`
	// Scope is the effective scope of this answer ("mine" or "team"). Additive.
	Scope string         `json:"scope,omitempty"`
	Items []summary.Need `json:"items"`
	// TeamItems holds open actionable teammate needs the caller has standing to unblock when
	// scope is "team" (D14); omitted under scope "mine" or when empty.
	TeamItems []summary.Need `json:"teamItems,omitempty"`
	// Cursor is this answer's instant, truncated to the second: ask with it as `since` for what moved after.
	Cursor string `json:"cursor"`
	Access string `json:"access"`
	// Unread names the rooms whose facts could not be read: they contribute no item, and the list says
	// so in one line rather than passing them off as quiet (Review Focus 1).
	Unread []string `json:"unread,omitempty"`
	// Restricted are the rooms a chat principal reads as stubs (Lock 3 on reads, v5 §2.2): each one's
	// id and link, in place of its items.
	Restricted []chatStub `json:"restricted,omitempty"`
}

// needsFilter narrows one needs read: to a room, to a repository, or to neither (both). roomScoped is the
// door's (CD28): needs_list answers for the App, which has no login, so each item's action is a link it
// cannot follow for anyone (summary.Caller.RoomScoped); GET /api/needs answers for a login, and leaves it
// false, as the room rows and the room summary do.
type needsFilter struct {
	room, repo string
	// project, when set, keeps the rooms of that project's members the caller may see.
	project string
	// scope is needsScopeMine (default when empty) or needsScopeTeam (D14).
	scope      string
	roomScoped bool
	// stubAs is the chat principal whose Lock 3 decides which rooms are stubs, when the scan reads as
	// another principal (the App Home reads as the linked person); nil means the scanning principal.
	stubAs *authn.Principal
}

// needsResult is one needsScan answer across readable rooms.
type needsResult struct {
	items      []summary.Need
	teamItems  []summary.Need
	unread     []string
	restricted []chatStub
	access     string
}

// needsScan is the one scan both doors read (CD21, CD28): every room p may read, its needs from needs/v1,
// in the one order across rooms — a deadline first, then the kind, then the room (summary.Ordered), so the
// route, the tool and the panel cannot disagree — and the rooms whose state could not be read. access is
// X-Rooms-Access' value for the caller: a list may be short, and the value says why without naming a room.
// Its one error is errRoomsUnavailable.
func (s *Server) needsScan(ctx context.Context, p authn.Principal, f needsFilter) (needsResult, error) {
	// A single-room query without an explicit scope (such as the Web UI room page polling
	// GET /api/needs?room=<id>) returns all caller-actionable needs for that room in items so it
	// preserves CD21 parity with summary.NeedsYou even on teammates' rooms.
	singleRoomDefault := f.room != "" && f.scope == ""
	scope := f.scope
	if scope == "" {
		scope = needsScopeMine
	}
	var rooms v1alpha1.RoomList
	if f.room != "" {
		room, found, err := s.room(ctx, f.room)
		if err != nil {
			return needsResult{}, errRoomsUnavailable
		}
		if found {
			rooms.Items = []v1alpha1.Room{*room}
		}
	} else {
		if err := s.Rooms.List(ctx, &rooms, client.InNamespace(s.Namespace)); err != nil {
			return needsResult{}, errRoomsUnavailable
		}
	}
	actx, acancel := context.WithTimeout(ctx, accessWait)
	defer acancel()
	access := accessOK
	if !s.Groups.IsAdmin(p) && (s.Access == nil || s.Identity == nil) {
		access = accessUnverified
	}
	// As the room list: for a login the gate depends on the repository alone, and a failed check is not
	// cached past this call, so rooms sharing an unreachable one cost one timeout, not one each. A
	// sponsored principal is the exception (R13): its gate is its membership of *this* room, so two rooms
	// on one repository answer differently and the room is the key.
	readable := map[string]bool{}
	items, unread := []summary.Need{}, []string{}
	var teamItems []summary.Need
	var restricted []chatStub
	stubAs := p
	if f.stubAs != nil {
		stubAs = *f.stubAs
	}
	var inProject map[string]bool
	if f.project != "" {
		_, inProject = s.projectScope(ctx, p, f.project, nil)
	}
	var mentions *mentionLoader
	if !f.roomScoped && s.Mentions != nil {
		mentions = &mentionLoader{s: s, p: p, roomFilter: f.room}
	}
	var subs subscriptionSet
	if !f.roomScoped && scope == needsScopeTeam {
		subs, _ = s.loadSubscriptions(ctx, p)
	}
	var capNeeds map[string][]summary.Need
	if !f.roomScoped {
		capNeeds = s.pendingCapabilityNeeds(ctx, p)
	}
	for i := range rooms.Items {
		room := &rooms.Items[i]
		repo := room.Spec.Repository
		key := repo
		if p.Sponsored {
			key = room.Name
		}
		ok, seen := readable[key]
		if !seen {
			v, err := s.gate(actx, room, p)
			switch {
			case v == unlinked:
				access = accessUnlinked // the hint that helps: no check can pass until they link
			case err != nil:
				s.log().Warn("room access unverified", "repository", repo, "err", err)
				if access == accessOK {
					access = accessUnverified
				}
			}
			ok = v == admitted
			readable[key] = ok
		}
		if !ok {
			continue
		}
		sub, _ := s.you(ctx, room, p, room.Status.Driver)
		if !policy.Allowed(sub, policy.Read) {
			continue
		}
		// Filters run after the gate and the Read check, so one never reveals an unreadable room.
		if f.room != "" && room.Name != f.room {
			continue
		}
		if f.repo != "" && !strings.EqualFold(repo, f.repo) {
			continue
		}
		if inProject != nil && !inProject[room.Name] {
			continue
		}
		facts := s.taskFacts(ctx, room)
		web := sub
		web.WebUI = true
		live, _ := s.liveApprovals(ctx, room, web)
		st := s.standing(ctx, room, p)
		var roomMentions []store.TeamMention
		if mentions != nil {
			roomMentions = mentions.forRoom(ctx, room)
		}
		need, read := s.needsFor(ctx, room, p, sub, f.roomScoped, needsRead{
			facts:    facts,
			live:     live,
			hasLive:  true,
			standing: &st,
			mentions: roomMentions,
		})
		if roomCaps := capNeeds[room.Name]; len(roomCaps) > 0 && room.Status.Phase != "Closed" && room.Status.Phase != "Sealed" {
			need = summary.Ordered(append(need, roomCaps...))
		}
		var roomMine, roomTeam []summary.Need
		switch {
		case f.roomScoped || singleRoomDefault:
			roomMine = need
		default:
			teammate, author := s.roomTeammate(room, facts(), live, p, st.Login)
			if !teammate {
				roomMine = need
			} else {
				muted := subs.roomMode[room.Name] == store.SubMute
				for _, n := range need {
					if n.Kind == summary.NeedMention || n.Kind == summary.NeedReview || n.Kind == summary.NeedCapabilityApproval {
						roomMine = append(roomMine, n)
						continue
					}
					if scope == needsScopeTeam && !muted && canUnblockTeammate(n, sub, web, st) {
						if n.Author == "" && validHumanGitHubLogin(author) {
							n.Author = strings.ToLower(author)
						}
						if n.Issue == 0 && room.Status.Task != nil && room.Status.Task.Issue > 0 {
							n.Issue = int(room.Status.Task.Issue)
						}
						roomTeam = append(roomTeam, n)
					}
				}
			}
		}
		if stub, ok := s.chatStubOf(stubAs, room); ok {
			// A restricted room is named, never described: its needs carry its title and repository.
			// Emit a stub only when at least one item survived for this caller and scope.
			if len(roomMine) > 0 || len(roomTeam) > 0 {
				restricted = append(restricted, stub)
			}
			continue
		}
		if !read && room.Status.Task != nil {
			// A room with no task has nothing to read, so it is quiet and not unread; one whose task's
			// facts cannot be read is named, and contributes no item (Review Focus 1).
			unread = append(unread, room.Name)
		}
		items = append(items, roomMine...)
		teamItems = append(teamItems, roomTeam...)
	}
	// The one inbox order, over each section: five closed types (question, plan, review, blocked,
	// failed) with at most one entry per task (phase G5).
	return needsResult{
		items:      summary.Inbox(items),
		teamItems:  summary.Inbox(teamItems),
		unread:     unread,
		restricted: restricted,
		access:     access,
	}, nil
}

// isOwnedByCaller reports whether room directly belongs to or assigns caller p (by room
// ownership, active driver, explicit human:<sub> membership, task attribution, or requested PR
// review). Repo-wide github:<login> approver entries are excluded so factory rooms authored by a
// teammate stay classified under team scope.
func isOwnedByCaller(room *v1alpha1.Room, facts *envelope.TaskFacts, p authn.Principal, login string) bool {
	if room.Spec.Owner == p.ID || room.Status.Driver == p.ID {
		return true
	}
	for _, m := range room.Spec.Members {
		if m.Principal == p.ID && strings.HasPrefix(m.Principal, "human:") {
			return true
		}
	}
	if login == "" {
		return false
	}
	if t := room.Status.Task; t != nil {
		for _, u := range []string{t.LabelledBy, t.IssueAuthor, t.PRAuthor} {
			if u != "" && strings.EqualFold(u, login) {
				return true
			}
		}
		for _, rev := range t.PRReviewers {
			if rev != "" && strings.EqualFold(rev, login) {
				return true
			}
		}
	}
	if facts != nil && facts.Issue != nil {
		for _, u := range []string{facts.Issue.LabelledBy, facts.Issue.Author} {
			if u != "" && strings.EqualFold(u, login) {
				return true
			}
		}
	}
	if facts != nil && facts.PR != nil {
		for _, rev := range facts.PR.Reviewers {
			if rev != "" && strings.EqualFold(rev, login) {
				return true
			}
		}
	}
	return false
}

// roomTeammate reports whether room is attributed to another teammate rather than caller p, and
// returns that teammate's GitHub login when known. Ad-hoc human-owned rooms classify
// deterministically by principal ID rather than Identity cache warmth; unattributed system-driven
// fixtures return false so existing single-user rooms keep their needs in "mine".
func (s *Server) roomTeammate(room *v1alpha1.Room, facts *envelope.TaskFacts, live []store.Approval, p authn.Principal, login string) (bool, string) {
	if isOwnedByCaller(room, facts, p, login) {
		return false, ""
	}
	author := roomAuthor(room.Status.Task)
	if author == "" && facts != nil {
		author = issueFactAuthor(facts.Issue)
	}
	if author != "" && !strings.EqualFold(author, login) {
		return true, author
	}
	if room.Status.Task == nil && strings.HasPrefix(room.Spec.Owner, "human:") && !strings.HasPrefix(room.Spec.Driver, "system:") {
		return true, s.roomAuthorFor(room)
	}
	if room.Spec.Approvals.FourEyes {
		for _, a := range live {
			for _, pr := range a.Prompters {
				if sub, ok := strings.CutPrefix(pr, "human:"); ok && pr != p.ID {
					var prLogin string
					if s.Identity != nil && sub != "" {
						if l, cached := s.Identity.CachedLogin(sub); cached && validHumanGitHubLogin(l) {
							prLogin = l
						}
					}
					return true, prLogin
				}
			}
		}
	}
	return false, ""
}

// canUnblockTeammate reports whether caller has standing to act on teammate need n. Most kinds are
// already standing-gated by summary.Items (four-eyes approvals by Decidable; coordination child
// authorizations by child-repo write standing); split_proposed additionally requires parent-repo
// write, close, or decide standing so read-only watchers are not asked to accept a split.
func canUnblockTeammate(n summary.Need, sub, web policy.Subject, st summary.GitHubStanding) bool {
	if n.Kind == summary.NeedPlanConfirmation && n.Source.Reason == "split_proposed" {
		return st.MayWrite || policy.Allowed(sub, policy.Close) || policy.Allowed(web, policy.Decide)
	}
	return true
}

// needsRoute is GET /api/needs: the human door onto needs/v1 (CD28), for the browser and the CLI. The
// caller's needs across every room they may read, in the one order (CD21), with a `since` cursor and one
// line naming a room whose state could not be read. It is a human token's route: a sponsored bearer is
// unauthenticated here, as on every route but /mcp (R13, C18), and the App reads through its own tool.
func (s *Server) needsRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	q := r.URL.Query()
	rawScope := q.Get("scope")
	scope, ok := parseNeedsScope(rawScope)
	if !ok {
		s.needsServed(ctx, p, needsOutcomeRefused)
		http.Error(w, "scope must be mine or team", http.StatusBadRequest)
		return
	}
	// Review Focus 3: a cursor that is not an instant, or one in the future, is refused with the format
	// the answer's own cursor has — never read as everything (a list nobody asked for), and never as
	// nothing (a future cursor would filter every dated item away and answer a quiet list nobody is in).
	var since time.Time
	if raw := q.Get("since"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil || t.After(s.now()) {
			s.needsServed(ctx, p, needsOutcomeRefused)
			http.Error(w, "since is an RFC 3339 instant, as this answer's cursor is, and never in the future", http.StatusBadRequest)
			return
		}
		since = t
	}
	res, err := s.needsScan(ctx, p, needsFilter{room: q.Get("room"), repo: q.Get("repo"), project: q.Get("project"), scope: rawScope})
	if err != nil {
		s.needsServed(ctx, p, needsOutcomeError)
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	outcome := needsOutcomeOK
	if len(res.unread) > 0 {
		outcome = needsOutcomeUnread
	}
	s.needsServed(ctx, p, outcome)
	items := newerThan(res.items, since)
	teamItems := newerThan(res.teamItems, since)
	s.needsItems(items, teamItems)
	w.Header().Set(accessHeader, res.access)
	writeJSON(w, needsEnvelope{
		APIVersion: needsVersion,
		Scope:      scope,
		Items:      items,
		TeamItems:  teamItems,
		Access:     res.access,
		Unread:     res.unread,
		Cursor:     s.now().UTC().Truncate(time.Second).Format(time.RFC3339),
	})
}

// newerThan keeps the items whose cause is newer than since. An item without a date is kept: a zero At
// says the broker cannot date it, not that it is old, and dropping it would hide work (Review Focus 3).
func newerThan(items []summary.Need, since time.Time) []summary.Need {
	if since.IsZero() {
		return items
	}
	out := make([]summary.Need, 0, len(items))
	for _, n := range items {
		if n.At.IsZero() || n.At.After(since) {
			out = append(out, n)
		}
	}
	return out
}

// needsServed counts one needs list by surface, principal and outcome (needs_list_total, served as
// maku_needs_list_total): needs/v1's adoption, per caller.
func (s *Server) needsServed(ctx context.Context, p authn.Principal, outcome string) {
	if s.Metrics != nil {
		s.Metrics.NeedsList(ctx, needsSurfaceAPI, p.ID, outcome)
	}
}

// needsItems records what the list just served is made of, by kind (needs_items, served as
// maku_needs_items): the split hole and the merge hole showed here first.
func (s *Server) needsItems(groups ...[]summary.Need) {
	if s.Metrics == nil {
		return
	}
	kinds := map[string]int{}
	for _, items := range groups {
		for _, n := range items {
			kinds[n.Kind]++
		}
	}
	s.Metrics.Needs(kinds)
}
