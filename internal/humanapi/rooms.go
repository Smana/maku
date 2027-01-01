// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/coordinationview"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomctrl"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/version"
	"github.com/Smana/maku/internal/wire"
)

func roleName(r policy.Role) string {
	switch r {
	case policy.Watcher:
		return "watcher"
	case policy.Collaborator:
		return "collaborator"
	case policy.Owner:
		return "owner"
	}
	return "none"
}

// isWebUI reports whether p authenticated through the web client. An unreadable client id ("")
// makes nobody one.
func (s *Server) isWebUI(p authn.Principal) bool {
	web := s.WebClient()
	return web != "" && p.ClientID == web
}

// you resolves p's standing in room, combining OIDC groups, Room CR overrides, and verified
// GitHub standing. Only the web client is the web UI; an unreadable client id ("") makes nobody one.
func (s *Server) you(ctx context.Context, room *v1alpha1.Room, p authn.Principal, driver string) (policy.Subject, wire.You) {
	sub := s.resolveSubject(ctx, room, p, driver, s.isWebUI(p))
	return sub, wire.You{Principal: p.ID, Role: roleName(sub.Role), Approver: sub.Approver, Driver: sub.Driver, WebUI: sub.WebUI}
}

// repositoryRE is the Room CRD's repository pattern.
var repositoryRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// createRoom is POST /api/rooms: an agents member creates a room, owned and
// driven by them (§1 Groups), on a repository they can read (D7). A
// state-changing POST on a cookie session: oauth2-proxy's SameSite=Strict
// cookie and the Origin check (T9) stop a cross-site form posting it.
func (s *Server) createRoom(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in struct {
		DataClass  string `json:"dataClass"`
		Repository string `json:"repository"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || (in.DataClass != "public" && in.DataClass != "internal") ||
		!repositoryRE.MatchString(in.Repository) || !memberPrincipal.MatchString(p.ID) {
		http.Error(w, "dataClass is public or internal; repository is owner/name", http.StatusBadRequest)
		return
	}
	if s.Actor == nil || s.Actor.Rooms == nil {
		http.Error(w, "rooms cannot be created here", http.StatusServiceUnavailable)
		return
	}
	// Each room is a Room CR and a database row: the same per-human budget as
	// acts (§4, review 4.4 M4).
	if s.Actor.limited(p.ID) {
		if s.Actor.OnReject != nil {
			s.Actor.OnReject(r.Context(), rejectRateLimited)
		}
		http.Error(w, rejectRateLimited, http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	// No retention: the CRD's default applies (OD-17).
	room := &v1alpha1.Room{ObjectMeta: metav1.ObjectMeta{Name: runrequest.NewID(), Namespace: s.Namespace},
		Spec: v1alpha1.RoomSpec{Owner: p.ID, Driver: p.ID, DataClass: in.DataClass, Repository: in.Repository}}
	actx, acancel := context.WithTimeout(ctx, accessWait)
	ok, err := s.admits(actx, room, p)
	acancel()
	if err != nil {
		s.log().Warn("room access unverified", "repository", in.Repository, "err", err)
		http.Error(w, reasonAccessUnverified, http.StatusServiceUnavailable)
		return
	}
	if !ok {
		http.Error(w, "no such repository", http.StatusNotFound)
		return
	}
	if err := s.Actor.Rooms.Create(ctx, room); err != nil {
		s.log().Warn("room not created", "room", room.Name, "repository", in.Repository, "err", err)
		http.Error(w, "could not create the room", createStatus(err))
		return
	}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]string{"id": room.Name})
}

// createStatus maps a Room Create error to a status that says whether a retry can help (#146):
// 503 only when the API server is unreachable or overloaded. Forbidden is the broker's own
// grant missing, so it is a 500 like any other error a retry will not fix.
func createStatus(err error) int {
	var netErr net.Error
	switch {
	case apierrors.IsInvalid(err):
		return http.StatusBadRequest
	case apierrors.IsAlreadyExists(err):
		return http.StatusConflict
	case apierrors.IsServerTimeout(err), apierrors.IsTimeout(err), apierrors.IsTooManyRequests(err),
		apierrors.IsServiceUnavailable(err), errors.As(err, &netErr), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// roomctlSetup is GET /api/roomctl: the values of `maku configure` and the broker's
// version, whose maku release the UI's CLI setup view installs. clientID is "" while the broker has no maku client.
// Under the zitadel preset maku asks for the project's audience with projectID: ZITADEL adds the
// project to aud only then, and the broker refuses a token without it (ruling AS). Any other
// issuer is signed in to from preset, tokenUse, scopes and audience, and projectID is empty.
// It also carries the room page's dashboard templates, unfilled: not secrets, but of no use to
// maku configure, so the unauthenticated route leaves them out.
func (s *Server) roomctlSetup(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.principal(w, r); !ok {
		return
	}
	s.writeSetup(w, s.Dashboards, s.effectiveRoomActs(), s.GitHubApprove != nil)
}

// publicSetup is GET /.well-known/maku: the same
// values with no sign-in, so `maku setup` and `maku configure --url` need nothing else (#48). The
// issuer, the client id and the project id are public by design (a native app has no secret) and
// the CLI setup view shows them to any member. The proxy in front must let this path through
// unauthenticated.
func (s *Server) publicSetup(w http.ResponseWriter, _ *http.Request) {
	s.writeSetup(w, nil, nil, false)
}

func (s *Server) effectiveRoomActs() []string {
	if s.RoomActs != nil {
		return s.RoomActs
	}
	if s.Actor != nil && s.Actor.RoomActs != nil {
		return s.Actor.RoomActs
	}
	return slices.Clone(config.DefaultRoomActs)
}

// Dashboard is one link template the room page fills with a room's ids (human.dashboards):
// {room}, {run}, {task}, {created} and {ended}, each URL-encoded, and a link whose value is missing hidden.
type Dashboard struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

func (s *Server) writeSetup(w http.ResponseWriter, dashboards []Dashboard, roomActs []string, githubApprove bool) {
	read := func(f func() string) string {
		if f == nil {
			return ""
		}
		return f()
	}
	writeJSON(w, struct {
		URL       string `json:"url"`
		Issuer    string `json:"issuer"`
		ClientID  string `json:"clientID"`
		ProjectID string `json:"projectID"`
		Version   string `json:"version"`
		// HumanMode says whether maku needs an IdP and a token. Additive: a broker without the
		// field, and a maku that ignores it, read each other as before (OIDC).
		HumanMode string `json:"humanMode"`
		// Dashboards are the templates, absent when none is configured.
		Dashboards []Dashboard `json:"dashboards,omitempty"`
		// RoomActs are the phase-G room acts enabled on this broker (human.roomActs), served to
		// signed-in callers only.
		RoomActs []string `json:"roomActs,omitempty"`
		// GitHubApprove says whether the room page's exact-head Approve button is enabled
		// (human.githubApprove), served to signed-in callers only.
		GitHubApprove bool `json:"githubApprove,omitempty"`
		// Preset and TokenUse say how maku signs in (v4 D8): additive, so an older maku reads the
		// zitadel answer it always did. Scopes and Audience are left out when empty.
		Preset      string   `json:"preset"`
		TokenUse    string   `json:"tokenUse"`
		Scopes      []string `json:"scopes,omitempty"`
		Audience    string   `json:"audience,omitempty"`
		MCPURL      string   `json:"mcpURL,omitempty"`
		MCPClientID string   `json:"mcpClientID,omitempty"`
	}{s.PublicURL, s.Issuer, read(s.RoomctlClient), read(s.ProjectID), version.Version, cmp.Or(s.HumanMode, config.HumanModeOIDC), dashboards, roomActs, githubApprove,
		cmp.Or(s.Preset, config.PresetZITADEL), cmp.Or(s.TokenUse, config.TokenUseAccess), s.Scopes, read(s.Audience), func() string {
			if s.mcpClient() != "" {
				return s.mcpResource()
			}
			return ""
		}(), s.mcpClient()})
}

// roomRow is one row of GET /api/rooms.
type roomRow struct {
	ID    string `json:"id"`
	URL   string `json:"url"` // the room's page
	Phase string `json:"phase"`
	// State is the coarse state (summary.Coarse) of the task's phase, else the room's.
	State     string `json:"state,omitempty"`
	Owner     string `json:"owner"`
	Driver    string `json:"driver"`
	DataClass string `json:"dataClass"`
	LastSeq   int64  `json:"lastSeq"`
	// LastEventAt is when the room's log last moved; absent when the room has no events or it could not be read.
	LastEventAt time.Time `json:"lastEventAt,omitzero"`
	// ClosedAt is when a closed room's log was sealed: set on the closed view's rows alone.
	ClosedAt   *time.Time `json:"closedAt,omitempty"`
	Repository string     `json:"repository"`
	NeedsMe    bool       `json:"needsMe"`
	// The task the room works on (#50): Phase above is the room's, Task the task's.
	Issue int    `json:"issue,omitempty"`
	Title string `json:"title,omitempty"`
	// Author is the GitHub login that started the room's task (LabelledBy, else IssueAuthor).
	Author string `json:"author,omitempty"`
	Task   string `json:"task,omitempty"`
	PR     int    `json:"pr,omitempty"`
	// PRURL is that pull request on GitHub: the row's own repository and number, so it says nothing
	// the row did not. A row is built only for a room that passed the repository gate and Read.
	PRURL string `json:"prURL,omitempty"`
	// Following is true when the caller follows this room (directly or via a followed project).
	Following bool `json:"following,omitempty"`
	// Reason is why the task waits, from its last facts: only while it waits, as the summary's.
	Reason   string `json:"reason,omitempty"`
	NeedsYou int    `json:"needsYou"` // how many things wait for this caller
	// Need is the first of them, in the summary's order: absent when none waits.
	Need *summary.Need `json:"need,omitempty"`
	// Step is the one thing to do for the room and where: approve on its page, or merge or close
	// the PR on GitHub. Absent when nothing waits for a human.
	Step *summary.Step `json:"step,omitempty"`
	// Status is the room page's status line (summary.StatusLine) for the caller, from this row's
	// data: fixed words and numbers, never agent text. A closed row's also names the GitHub login that
	// closed it. Absent when the state is unknown.
	Status *rowStatus `json:"status,omitempty"`
	You    wire.You   `json:"you"`
	// Coordination is a coordination parent's family as this caller may read it (v4): each visible
	// child's state, the restricted count and the one recovery. Absent for any other room.
	Coordination *summary.CoordinationOverview `json:"coordination,omitempty"`
	// Project is the maku project the room's issue belongs to, as this caller may see it
	// (human.projects.enabled). Absent for a room in no project, or in one the caller may not see.
	Project *projectwire.Ref `json:"project,omitempty"`
}

// rowStatus is a row's status line: the kind the page colours by, its icon and its words.
type rowStatus struct {
	Kind string `json:"kind"`
	Icon string `json:"icon"`
	Text string `json:"text"`
}

// roomFilter is the query of GET /api/rooms. The caller's GitHub login is read at most once per
// request once it succeeds, on the first room that needs it. A failure is retried on a later
// room (the App may see one repository and not another), at most maxLoginTries times, so a
// broken GitHub never costs a call per room.
type roomFilter struct {
	repo                     string
	mine, needsMe, following bool
	login                    string
	resolved                 bool
	tries                    int
	// only, when set, keeps the rooms it names: a project route reads its members' rooms.
	only map[string]bool
	// project, when set, keeps the rooms of that project's members the caller may see.
	project string
	// bare skips the projects altogether: the project routes read rows for their status alone.
	bare bool
	// skipMentions leaves unread team_mentions out of needsFor: wait tracks mentions via its own
	// monotonic seq cursor so an unread mention never shadows non-mention task needs.
	skipMentions bool
}

const maxLoginTries = 3

// isMine reports whether the caller's linked GitHub login is on the room's task. Without a
// login, or when ZITADEL cannot say, nothing is theirs.
func (f *roomFilter) isMine(ctx context.Context, s *Server, p authn.Principal, room *v1alpha1.Room) bool {
	if !f.resolved && s.Identity != nil && room.Spec.Repository != "" && f.tries < maxLoginTries {
		f.tries++
		login, err := s.Identity.Login(ctx, p.Sub, room.Spec.Repository)
		if err != nil {
			s.log().Warn("mine filter: login unresolved", "err", err)
		} else {
			f.login, f.resolved = login, true
		}
	}
	t := room.Status.Task
	if f.login == "" || t == nil {
		return false
	}
	return slices.ContainsFunc(append([]string{t.IssueAuthor, t.LabelledBy, t.PRAuthor}, t.PRReviewers...),
		func(u string) bool { return strings.EqualFold(u, f.login) })
}

// factsFn is a room's last task facts, read at most once however many callers ask: the hold, the
// answer, the wait reason and the first need all want them, and a row that needs none reads none.
type factsFn func() *envelope.TaskFacts

// taskFacts is room's last task facts: one indexed read, which carries what the Room status does
// not project (the wait reason). The returned func reads on its first call; its value is nil when
// the facts cannot be read: the room's summary still says it.
func (s *Server) taskFacts(ctx context.Context, room *v1alpha1.Room) factsFn {
	var once sync.Once
	var facts *envelope.TaskFacts
	return func() *envelope.TaskFacts {
		once.Do(func() {
			raw, err := s.Log.LastTaskState(ctx, room.Name, roomctrl.ForkSeq(room))
			if err != nil {
				s.log().Warn("room row: task facts unread", "room", room.Name, "err", err)
				return
			}
			var f envelope.TaskFacts
			if raw != nil && json.Unmarshal(raw, &f) == nil {
				facts = &f
			}
		})
		return facts
	}
}

// standing is the caller's GitHub standing in room's repository (CD26): their login, whether they may write
// it, and the pull request's requested reviewers as the room projects them. The rows, the summary and the
// needs all take it from here, so a merge need cannot exist on one surface and not another (B1).
func (s *Server) standing(ctx context.Context, room *v1alpha1.Room, p authn.Principal) summary.GitHubStanding {
	var gh summary.GitHubStanding
	if t := room.Status.Task; t != nil {
		gh.Reviewers = t.PRReviewers
	}
	if p.Sponsored || s.Identity == nil || room.Spec.Repository == "" {
		return gh // a sponsored principal has no login, and GitHub decides nothing for it
	}
	if login, err := s.Identity.Login(ctx, p.Sub, room.Spec.Repository); err == nil {
		gh.Login = login
	} else {
		s.log().Warn("room needs: login unresolved", "room", room.Name, "err", err)
	}
	if gh.Login != "" && s.Access != nil {
		gh.MayWrite, _ = s.Access.CanWrite(ctx, room.Spec.Repository, gh.Login)
	}
	return gh
}

// needsFor is room's needs for this caller, from the one derivation (CD21). read is false when the room's
// facts could not be read: its other needs still stand, and its state is not guessed. A caller that has
// already read the room hands the same facts and approvals in (needsRead), so one request reads them once.
//
// roomScoped is the door's (CD28). A login's door (the room rows, the room summary and GET /api/needs)
// passes false and leaves summary.Caller.RoomScoped false, so a sponsored caller's row and room_summary
// answer as View does, with no action need (R13, I1), and one sponsored principal cannot see a merge in its
// room's row and none in its room's summary (B1). needs_list asks for the App when its caller is sponsored:
// its read is the room's, not a login's, and the merge, failed-check, recovery and question clauses accept
// it without a GitHub standing — giving a link, never a decision.
func (s *Server) needsFor(ctx context.Context, room *v1alpha1.Room, p authn.Principal, sub policy.Subject,
	roomScoped bool, got ...needsRead) (items []summary.Need, read bool) {
	var r needsRead
	// Deciding happens in the web UI: judge it as the web UI would, as the summary's needsYou does.
	web := sub
	web.WebUI = true
	if len(got) > 0 {
		r = got[0]
	}
	if r.facts == nil {
		r.facts = s.taskFacts(ctx, room) // one indexed read, which reads on its first call
	}
	if !r.hasLive {
		r.live, _ = s.liveApprovals(ctx, room, web)
	}
	if r.coord == nil {
		if mayBeCoordinationParent(room) {
			r.coord = s.coordinationOnce(ctx, room.Name, p)
		} else {
			r.coord = noCoordination
		}
	}
	var standing summary.GitHubStanding
	if r.standing != nil {
		standing = *r.standing
	} else {
		standing = s.standing(ctx, room, p)
	}
	ended := room.Status.Phase == "Closed" || room.Status.Phase == "Sealed" ||
		(room.Status.Task != nil && summary.IsTerminalPhase(room.Status.Task.Phase))
	var decidable []store.Approval
	for _, a := range r.live {
		if summary.Decidable(web, room.Spec.Approvals.FourEyes, a.Prompters) {
			decidable = append(decidable, a)
		}
	}
	in := summary.NeedsIn{Room: room.Name, URL: s.PublicURL + "/r/" + room.Name, Repository: room.Spec.Repository,
		Sealed:    ended,
		FactsRead: true, Facts: r.facts(), FactsAt: s.foldFactsAt(room), Approvals: approvalsOf(decidable), Now: s.now(),
		GitHub: standing,
		Caller: summary.Caller{WebUI: web.WebUI, CanDecide: policy.Allowed(web, policy.Decide),
			CanClose: policy.Allowed(sub, policy.Close), CanRelease: policy.Allowed(sub, policy.StartRun),
			RoomScoped: roomScoped}}
	if !in.Sealed {
		in.Coordination, in.CoordinationStanding = s.coordinationNeedsIn(ctx, r.coord, p)
	}
	items = summary.Items(in)
	if !in.Sealed && (in.Facts == nil || !summary.IsTerminalPhase(in.Facts.Phase)) && !roomScoped && len(r.mentions) > 0 {
		if mn, ok := mentionNeed(room, in.URL, r.mentions); ok {
			items = append(items, mn)
		}
	}
	return summary.Ordered(items), r.facts() != nil
}

// needsRead is the room data a caller of needsFor already holds: the room list reads a room's facts and its
// approvals once, for the reason, the count, the first need and the status line alike. A nil coord is read
// by needsFor.
type needsRead struct {
	facts    factsFn
	live     []store.Approval
	hasLive  bool
	coord    coordFn
	standing *summary.GitHubStanding
	mentions []store.TeamMention
}

// foldFactsAt is when the room's task facts last landed, from the fold this broker already keeps for it: an
// item is dated as the room summary dates it (State.FactsAt). A room folded here no longer has no date, and
// an item without one leaves the field out rather than guessing it.
func (s *Server) foldFactsAt(room *v1alpha1.Room) time.Time {
	st, _ := s.folds.get(room.Name, string(room.UID))
	return st.FactsAt
}

// approvalsOf is the store's live approvals as needs/v1 reads them: the conversion is the boundary, so the
// derivation never takes the store's type (R3) and liveApprovals' read is unchanged.
func approvalsOf(live []store.Approval) []summary.Approval {
	if len(live) == 0 {
		return nil
	}
	out := make([]summary.Approval, len(live))
	for i, a := range live {
		out[i] = summary.Approval{ID: a.ID, What: summary.DescribeBound(a.Class, a.BindingBranch, a.BindingDigest, a.Action),
			ExpiresAt: a.ExpiresAt, At: a.RequestedAt, Prompters: a.Prompters}
	}
	return out
}

// rowStep is the row's one step, read from the first of the caller's needs (CD21): needs/v1's item says what
// the action is and where, so a row cannot name a step while its need names another, and StepFor keeps the
// sentence. A need whose action is none of these happens where its own action says, and has no step here.
func rowStep(row roomRow, repo string, first *summary.Need) *summary.Step {
	if first == nil {
		return nil
	}
	in := summary.StepIn{Phase: row.Task, Reason: row.Reason, PR: first.PR, PRURL: prURLOf(repo, first.PR),
		Issue: first.Issue, IssueURL: first.URL, RoomURL: row.URL}
	switch first.Action.Kind {
	case "decide":
		in.Approvals = true // the room page: the item is an approval the caller may decide there
	case "merge":
		in.CanClose, in.MergeByApproval = true, first.Approve // GitHub: merge, or approve the head (AM3)
	case "answer":
		in.CanClose = true // GitHub: the issue's question (SC8)
	}
	return summary.StepFor(in)
}

// prURLOf is the pull request's URL in repo, "" when either is unknown.
func prURLOf(repo string, n int) string {
	if repo == "" || n <= 0 {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n)
}

// liveApprovals are the approvals of room that sub could decide in the web UI and whose deadline
// has not passed: a lapsed one the sweep's approval_decided{expired} has not landed on is no need,
// as the summary drops it. The table is read only for a room with one pending that web could decide.
// expired is how many it dropped: the room's own count, which the sweep has not caught up with,
// less those is what waits. An unread table drops none.
func (s *Server) liveApprovals(ctx context.Context, room *v1alpha1.Room, web policy.Subject) (live []store.Approval, expired int) {
	if room.Status.PendingApprovals <= 0 || !policy.Allowed(web, policy.Decide) {
		return nil, 0
	}
	open, err := s.Log.OpenApprovals(ctx, room.Name)
	if err != nil {
		s.log().Warn("room row: approvals unread", "room", room.Name, "err", err)
		return nil, 0
	}
	now := s.now()
	for _, a := range open {
		if !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt) {
			expired++
			continue
		}
		live = append(live, a)
	}
	return live, expired
}

// listRooms is GET /api/rooms: every room of the namespace the caller may read
// (D7, then §1 Groups), from the Room CRs' projected status. A room whose access
// cannot be verified is left out like an unreadable one: neither the count nor
// an error may tell that it exists. X-Rooms-Access says why, about the caller.
func (s *Server) listRooms(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	q := r.URL.Query()
	project := q.Get("project")
	following := q.Get("following") == "1"
	// One filter per read: it memoises the caller's login.
	filter := func() *roomFilter {
		return &roomFilter{repo: q.Get("repo"), mine: q.Get("mine") == "1", needsMe: q.Get("needs_me") == "1",
			following: following, project: project}
	}
	wantClosedCount := q.Get("closed") != "1" && q.Get("closed_count") == "1"
	var (
		rows      []roomRow
		access    string
		err       error
		closedN   int
		closedErr error
	)
	switch {
	case q.Get("closed") == "1": // the sealed rooms, whose Room objects are gone: closedRows
		refs, only := s.projectScope(ctx, p, project, nil)
		rows, access, err = s.closedRows(ctx, p, q.Get("repo"), refs, only, following)
	case wantClosedCount:
		// closed_count=1 on the default view asks how many rooms the closed view would list (the page's
		// first load, or a new repository filter, not every refresh: each costs the closed view's gates).
		// Run it concurrently with roomRows; a count that cannot be read is left out, never a failed list.
		var g errgroup.Group
		g.Go(func() error {
			rows, access, err = s.roomRows(ctx, p, filter())
			return nil
		})
		g.Go(func() error {
			var only map[string]bool
			if project != "" { // the count is the closed view's under the same project
				_, only = s.projectScope(ctx, p, project, nil)
			}
			closedN, closedErr = s.closedCount(ctx, p, q.Get("repo"), only)
			return nil
		})
		_ = g.Wait()
	default:
		rows, access, err = s.roomRows(ctx, p, filter())
	}
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	w.Header().Set(accessHeader, access)
	if wantClosedCount && closedErr == nil {
		w.Header().Set(closedHeader, strconv.Itoa(closedN))
	}
	writeJSON(w, rows)
}

// closedHeader is the default list's count of the rooms closed in the last closedWindow that the
// caller may open, set when the request asks with closed_count=1.
const closedHeader = "X-Rooms-Closed"

const roomRepoCheckLimit = 8

func noCoordination() (coordinationview.View, bool) { return coordinationview.View{}, false }

// mayBeCoordinationParent reports whether room could be a coordination parent Task's room, so
// roomRows and needsFor skip the uncached CoordinationViews.View read for ordinary rooms. A
// coordination parent is always public (MR16), never opens a pull request (MR2), and only holds
// Coordinating or a coordination terminal phase (Done, Rejected, Stopped, Closed), or an unset
// Task status before its first projection.
func mayBeCoordinationParent(room *v1alpha1.Room) bool {
	if room.Spec.DataClass != "" && room.Spec.DataClass != "public" {
		return false
	}
	t := room.Status.Task
	if t == nil {
		return true
	}
	if t.PR > 0 {
		return false
	}
	switch t.Phase {
	case "", "Coordinating", "Done", "Rejected", "Stopped", "Closed":
		return true
	default:
		return false
	}
}

// roomRows is the room list p reads under f, and the X-Rooms-Access value that says why it may be
// short. Its one error is errRoomsUnavailable.
func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter) ([]roomRow, string, error) {
	var rooms v1alpha1.RoomList
	if err := s.Rooms.List(ctx, &rooms, client.InNamespace(s.Namespace)); err != nil {
		return nil, "", errRoomsUnavailable
	}
	actx, acancel := context.WithTimeout(ctx, accessWait)
	defer acancel()
	access := accessOK
	if !s.Groups.IsAdmin(p) && (s.Access == nil || s.Identity == nil) {
		access = accessUnverified
	}
	// For a login the gate depends on the repository alone, and a failed check is not cached:
	// once per repository, so rooms sharing an unreachable one cost one timeout, not one each. A
	// sponsored principal is the exception (R13): its gate is its membership of *this* room, so
	// two rooms on one repository answer differently and the room is the key.
	readable := map[string]bool{}
	if !p.Sponsored && !s.Groups.IsAdmin(p) && s.Access != nil && s.Identity != nil {
		type repoProbe struct {
			repo string
			room *v1alpha1.Room
			v    verdict
			err  error
		}
		var probes []repoProbe
		seenRepo := map[string]bool{}
		for i := range rooms.Items {
			repo := rooms.Items[i].Spec.Repository
			if repo == "" || seenRepo[repo] {
				continue
			}
			seenRepo[repo] = true
			probes = append(probes, repoProbe{repo: repo, room: &rooms.Items[i]})
		}
		var g errgroup.Group
		g.SetLimit(roomRepoCheckLimit)
		for i := range probes {
			g.Go(func() error {
				probes[i].v, probes[i].err = s.gate(actx, probes[i].room, p)
				return nil
			})
		}
		_ = g.Wait()
		for _, pr := range probes {
			switch {
			case pr.v == unlinked:
				access = accessUnlinked
			case pr.err != nil:
				s.log().Warn("room access unverified", "repository", pr.repo, "err", pr.err)
				if access == accessOK {
					access = accessUnverified
				}
			}
			readable[pr.repo] = pr.v == admitted
		}
	}
	// The projects, after the repositories' probes: readable already answers for the rooms'
	// repositories (it is empty for an admin and for a sponsored principal, who are not probed).
	var refs map[string]projectwire.Ref
	var inProject map[string]bool
	if !f.bare {
		refs, inProject = s.projectScope(ctx, p, f.project, readable)
	}
	var subs subscriptionSet
	var followedProjRooms map[string]bool
	if !f.bare || f.following {
		var subErr error
		subs, subErr = s.loadSubscriptions(ctx, p)
		if subErr != nil && f.following {
			return nil, "", subErr
		}
		if subErr == nil && subs.hasFollowedProjects() {
			followedProjRooms = s.followedProjectRooms(ctx, p, subs, readable)
		}
	}
	standings := map[string]summary.GitHubStanding{}
	var mentions *mentionLoader
	if !f.bare && !f.skipMentions && s.Mentions != nil {
		mentions = &mentionLoader{s: s, p: p}
	}
	out := []roomRow{}
	var ins []summary.StatusIn   // each row's status line input, out's twin
	failed := map[string]int64{} // the failed rows' fork points: their reason codes are read in one call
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
		sub, you := s.you(ctx, room, p, room.Status.Driver)
		if !policy.Allowed(sub, policy.Read) {
			continue
		}
		// Filters run after the gate and the Read check, so one never reveals an unreadable room.
		if f.repo != "" && !strings.EqualFold(repo, f.repo) {
			continue
		}
		if f.only != nil && !f.only[room.Name] {
			continue
		}
		if inProject != nil && !inProject[room.Name] {
			continue
		}
		following := subs.followsRoom(room.Name, followedProjRooms[room.Name])
		if f.following && !following {
			continue
		}
		// Deciding happens in the web UI: judge it as the web UI would, as the summary's needsYou does.
		web := sub
		web.WebUI = true
		if f.mine && !f.isMine(ctx, s, p, room) {
			continue
		}
		// After mine: a row filtered out never costs the facts' store read.
		facts := s.taskFacts(ctx, room) // one read serves the reason and the needs (CD21)
		live, expired := s.liveApprovals(ctx, room, web)
		// false: a login's door (needsFor's roomScoped), so a sponsored caller's row keeps no action need.
		var coord coordFn = noCoordination
		if mayBeCoordinationParent(room) {
			coord = s.coordinationOnce(ctx, room.Name, p) // one read serves the family and the needs
		}
		st, seenSt := standings[repo]
		if !seenSt {
			st = s.standing(ctx, room, p)
			standings[repo] = st
		}
		items, read := s.needsFor(ctx, room, p, sub, false, needsRead{
			facts: facts, live: live, hasLive: true, coord: coord, standing: &st,
			mentions: mentions.forRoom(ctx, room),
		})
		if !read && room.Status.Task != nil { // one line for a room whose state could not be read, as PR 3's list says it
			s.log().Warn("room row: needs without facts", "room", room.Name)
		}
		count := len(items)
		if f.needsMe && count == 0 {
			continue
		}
		row := roomRow{ID: room.Name, URL: s.PublicURL + "/r/" + room.Name, Phase: room.Status.Phase, Owner: room.Spec.Owner,
			Driver: room.Status.Driver, DataClass: room.Spec.DataClass, LastSeq: room.Status.LastSeq, Repository: repo,
			Author: s.roomAuthorFor(room), Following: following,
			NeedsMe: count > 0, NeedsYou: count, You: you}
		if t := room.Status.Task; t != nil {
			row.Task, row.Issue, row.Title, row.PR = t.Phase, int(t.Issue), t.IssueTitle, int(t.PR)
			row.PRURL = prURLOf(repo, row.PR)
		}
		row.State = summary.Coarse(row.Task, row.Phase, s.nextRun(room.Name))
		if waits[row.Task] {
			row.Reason = waitReason(facts)
		}
		var first *summary.Need // the row's one need: the first of the list, in the summary's order
		if count > 0 {
			first = &items[0]
		}
		row.Need = first
		row.Step = rowStep(row, repo, first)
		if ref, ok := refs[room.Name]; ok {
			row.Project = &ref
		}
		if v, ok := coord(); ok {
			o := coordinationview.OverviewOf(v)
			row.Coordination = &o
		}
		in := s.statusIn(room, row, web, live, expired)
		in.WaitsFor = waitsFor(row.Task, facts)
		ins = append(ins, in)
		if row.State == summary.StateFailed || row.Task == "Escalated" { // an escalation names its reason too
			failed[row.ID] = roomctrl.ForkSeq(room)
		}
		out = append(out, row)
	}
	s.stampLastEvent(ctx, out)
	s.stampStatus(ctx, out, ins, failed)
	return out, access, nil
}

// statusIn is the row's status line input, as the room's summary gives it to the caller: the
// row's projected data, with no store read of its own; a failed row's reason code is stampStatus's.
// live are the approvals a decider's row read, expired those it dropped (nil for a viewer who cannot decide, whose every
// pending one is others'); an unswept expired approval a non-decider's row cannot tell from a live
// one reads as waiting on another approver until the sweep decides it.
func (s *Server) statusIn(room *v1alpha1.Room, row roomRow, web policy.Subject, live []store.Approval, expired int) summary.StatusIn {
	in := summary.StatusIn{State: row.State, Phase: cmp.Or(row.Task, row.Phase), PR: row.PR, Issue: row.Issue,
		Step: row.Step, Now: s.now()}
	if row.Phase == "Closed" || row.Phase == "Sealed" {
		in.Phase = row.Phase // as the summary of a sealed log says its seal, not the task it stopped
	}
	for _, a := range live {
		if summary.Decidable(web, room.Spec.Approvals.FourEyes, a.Prompters) {
			in.Mine++
		}
	}
	in.Others = max(0, int(room.Status.PendingApprovals)-expired-in.Mine)
	in.MergedByHand = room.Status.Task != nil && room.Status.Task.MergedByHand
	// The page's run is the factory's facts' run while an agent is in the room, so a room without a
	// task has none. runwatch's live Running claim stands in for both: its start can differ from the
	// facts' by the seconds the factory takes to record it.
	if room.Status.Task != nil {
		for _, r := range s.Runs.InRoom(room.Name) {
			if r.Live() && r.Phase == "Running" {
				in.RunRole, in.RunStart, in.RunPresent = r.Role, r.StartedAt, true
				break
			}
		}
	}
	return in
}

// stampStatus sets each row's status line from its input, reading the failed rows' reason codes
// (failed: their fork points) in one store read. An unread code leaves the phase's words.
func (s *Server) stampStatus(ctx context.Context, rows []roomRow, ins []summary.StatusIn, failed map[string]int64) {
	codes := map[string]string{}
	if len(failed) > 0 {
		c, err := s.Log.TaskReasons(ctx, failed)
		if err != nil {
			s.log().Warn("room list: failure reasons unread", "err", err)
		} else {
			codes = c
		}
	}
	for i := range rows {
		in := ins[i]
		if _, ok := failed[rows[i].ID]; ok {
			in.ReasonCode = summary.ReasonCode(&envelope.TaskFacts{Reason: codes[rows[i].ID]})
		}
		if st := summary.StatusLine(in); st.Kind != "" {
			rows[i].Status = &rowStatus{Kind: st.Kind, Icon: st.Icon, Text: st.Words}
		}
	}
}

// waits are the task phases whose rows carry a reason, as the summary's status does.
var waits = map[string]bool{"Triaged": true, "Queued": true, "AwaitingCI": true, "AwaitingHuman": true, "Escalated": true}

// waitsFor is the issue a task in phase waits for or asks about, from its room's last facts: read only while
// it may do either.
func waitsFor(phase string, facts factsFn) *envelope.WaitsForFact {
	if phase != "Triaged" && phase != "Escalated" {
		return nil
	}
	if f := facts(); f != nil {
		return f.WaitsFor
	}
	return nil
}

// maxRowReason bounds a row's reason, in runes: the factory writes a code.
const maxRowReason = 64

// waitReason is the reason in room's last task facts, "" when they cannot be read.
func waitReason(facts factsFn) string {
	f := facts()
	if f == nil {
		return ""
	}
	if r := []rune(f.Reason); len(r) > maxRowReason {
		return string(r[:maxRowReason])
	}
	return f.Reason
}

// nextRun reports a live run in room that is not running yet: requested, pending or suspended.
func (s *Server) nextRun(room string) bool {
	for _, r := range s.Runs.InRoom(room) {
		if r.Live() && r.Phase != "Running" {
			return true
		}
	}
	return false
}

// stampLastEvent sets each row's LastEventAt from one store read for every listed room. The list
// does not fail on it: an unread time leaves the field zero.
func (s *Server) stampLastEvent(ctx context.Context, rows []roomRow) {
	if len(rows) == 0 {
		return
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	at, err := s.Log.LastEventAt(ctx, ids)
	if err != nil {
		s.log().Warn("room list: last event unread", "err", err)
		return
	}
	for i := range rows {
		rows[i].LastEventAt = at[rows[i].ID]
	}
}
