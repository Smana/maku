// SPDX-License-Identifier: Apache-2.0

// Package humanapi is the broker's human listener, :8080, reached only through
// oauth2-proxy (§3): the UI, the room list, and one WebSocket per open room.
// Every API and WebSocket request is authenticated and admitted by group first;
// a room's reads then go through admits (D7: the caller can read the room's
// repository on GitHub) and policy.Allowed. The UI's static files are not:
// oauth2-proxy fronts the listener. Live events come from the fan-out hub.
package humanapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"golang.org/x/time/rate"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpobs"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
)

// Listener bounds. WriteTimeout is 0 for the WebSocket's sake: every other
// route gets routeTimeout in Routes, and each WebSocket write its own WriteWait.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 32 << 10 // two JWTs ride in the headers
	routeTimeout      = 30 * time.Second
)

// Authenticator maps a request to a human principal; *authn.Humans implements
// it, Origin check included. authn.ErrForbidden means a foreign Origin.
type Authenticator interface {
	Authenticate(*http.Request) (authn.Principal, error)
}

// Log is the part of the store the API reads.
type Log interface {
	Range(ctx context.Context, roomID string, afterSeq int64, limit int) ([]envelope.Event, error)
	Room(ctx context.Context, id string) (store.RoomState, error)
	// Queue is the room's still-queued messages, for the state frame: a page's tail
	// of events rarely reaches back to them (review 4.5 I1).
	Queue(ctx context.Context, roomID string) ([]store.Queued, error)
	// OpenApprovals is the room's pending approvals, for the state frame, likewise.
	OpenApprovals(ctx context.Context, roomID string) ([]store.Approval, error)
	// LastTaskState is the room's last task facts above seq after, for the room list's hold
	// need (#78): its wait reason is not projected into the Room status.
	LastTaskState(ctx context.Context, roomID string, after int64) (json.RawMessage, error)
	// TaskStateAt is the task facts as they stood at seq upTo, above after: room_changes' baseline.
	TaskStateAt(ctx context.Context, roomID string, after, upTo int64) (json.RawMessage, error)
	// TaskReasons is the reason code of each room's last task facts above its bound, in one
	// read: the room list's failed rows say why they failed.
	TaskReasons(ctx context.Context, after map[string]int64) (map[string]string, error)
	// LastEventAt is when each listed room's log last moved, for the room list.
	LastEventAt(ctx context.Context, roomIDs []string) (map[string]time.Time, error)
	// SealedSince is the rooms sealed at or after since, the last closed first, at most limit:
	// the room list's closed view.
	SealedSince(ctx context.Context, since time.Time, limit int) ([]store.RoomState, error)
}

// Hub is the fan-out hub's subscription side; *fanout.Hub implements it.
type Hub interface {
	Subscribe(ctx context.Context, roomID string) (*fanout.Sub, error)
	SubscribeWithViewer(ctx context.Context, roomID string, viewer fanout.Viewer) (*fanout.Sub, error)
	Presence(roomID string) []fanout.Viewer
	Unsubscribe(*fanout.Sub)
}

// Runs lists a room's runs; *runwatch.Watcher implements it.
type Runs interface {
	InRoom(room string) []runwatch.Run
}

// T10: markdown is rendered with HTML off, and nothing but this origin may run or load.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// Server is the :8080 API. Humans, Groups, WebClient, Rooms, Namespace, Log, Hub
// and Runs are required; the rest is optional.
type Server struct {
	// choices is the plan hashes plan_check already counted a profile choice for (nit 7).
	choices choiceLedger
	// Sponsored authenticates a sponsored principal's bearer on /mcp (factory interfaces F4, R13);
	// nil while human.mcp.sponsored is empty, and then every sponsored token is refused.
	Sponsored SponsoredAuthenticator
	// Tasks is run_create's factory; nil answers no_factory.
	Tasks TaskCreator

	Humans Authenticator
	Groups policy.Groups
	// HumanMode is the human listener's mode ("oidc", "local"), which maku's discovery reports so
	// `configure --url` knows whether an IdP and a token are needed. Empty reads as OIDC: the
	// deployment every broker before local mode carried.
	HumanMode string
	// Origins are the origins requests may come from, set in local mode alone (authn.LoopbackOrigins
	// of publicURL): there is no token there, so an every-route check on Origin is the only CSRF
	// gate, and it covers the public and static routes too. Nil installs no such gate; an OIDC
	// install relies on its authenticator's own Origin check, which every authenticated route calls.
	Origins []string
	// WebClient is the web UI's client id, read at use (Ruling AS-a): a session
	// through it is the web UI, which may steer and decide (ruling P18).
	WebClient func() string
	// PublicURL, Issuer, RoomctlClient and ProjectID are what `maku
	// configure` needs (GET /api/roomctl); the ids are read at use like WebClient.
	PublicURL     string
	Issuer        string
	RoomctlClient func() string
	ProjectID     func() string
	// Preset, TokenUse, Scopes and Audience are the human block's (v4 D8): maku signs in to any
	// OIDC issuer from them. An empty Preset or TokenUse reads as zitadel's, access.
	Preset   string
	TokenUse string
	Scopes   []string
	Audience func() string
	Rooms    client.Reader
	// FactoryPrincipal is the system principal whose task facts name a closed room's repository,
	// once the factory has deleted its Room; "" leaves a closed room unreadable.
	FactoryPrincipal string
	Namespace        string
	Log              Log
	// Screenshots reads the images runs' bridges relayed (harness screenshots phase B); nil serves
	// neither screenshot route.
	Screenshots ScreenshotReader
	Hub         Hub
	Runs        Runs
	Metrics     *metrics.Set
	UI          fs.FS  // Task 2.5; nil serves 404
	Actor       *Actor // serves act frames (phase 4); nil refuses every one
	// Identity and Access are D7's GitHub check: who the caller is on GitHub, and
	// whether they may read a room's repository. Either nil shows rooms to admins only.
	// StartDefault and StartExcept configure human.mcp.start (UX3): StartDefault offers start on
	// planner-served repositories (or every repository when no planner is configured), except those
	// lowercased owner/name entries in StartExcept.
	StartDefault bool
	StartExcept  map[string]bool
	// WholePlans overrides whole-plan filing when Intake is nil (draft-only handoff); nil defaults true.
	WholePlans *bool
	Identity   *ghidentity.Resolver
	Access     *repoaccess.Checker
	// CoordinationViews reads coordination parents' views (v4 MR13); nil while coordination is
	// off, which serves no coordination route and attaches no family to a summary.
	CoordinationViews CoordinationViews
	// Projects reads the factory's Project objects (human.projects.enabled). Nil while the
	// Projects view is off: no project route, no page, and no chip on a room.
	Projects Projects
	// Subscriptions persists per-principal follow/mute choices on rooms and projects.
	// Nil refuses subscription writes as unavailable and leaves Following false.
	Subscriptions SubscriptionStore
	// Advice persists per-principal recommendations answers, tips, switches and stage-2 fixes.
	// Nil turns off the routes and reports capabilities.recommendations as false.
	Advice        AdviceStore
	AdviceEntries []advice.Entry
	// Readiness keeps the maintainers' dismissals of the setup checks and counts finished tasks (R13).
	Readiness ReadinessStore
	// ReadinessCheck inspects a repository's default branch for R13 readiness files.
	ReadinessCheck ReadinessInspector
	// AdviceFixes sends anonymous stage-2 recurring-pain repository fixes through the factory (R11).
	AdviceFixes AdviceFixSender
	// Mentions persists per-login unread @mentions from team_comment events and reads recent team
	// comments. Nil refuses mark-read as unavailable and omits mention inbox items.
	Mentions MentionStore
	// SponsoredRepositories is each sponsored principal's repository upper bound, keyed by its
	// principal id system:<name> (human.mcp.sponsored[].repositories): the only reach it has into
	// a family's children.
	SponsoredRepositories map[string]map[string]bool
	// CoordinationWrites forwards a parent's draft and confirmations to the factory with the
	// caller's own token; nil serves neither route. Only beside CoordinationViews.
	CoordinationWrites CoordinationGateway
	Logger             *slog.Logger
	// Dashboards are the room page's link templates (human.dashboards), served on GET
	// /api/roomctl; none shows no group.
	Dashboards []Dashboard
	// MCP serves POST /mcp, the MCP server maku mcp relays (human.mcp.enabled). Off, /mcp is a 404.
	MCP bool
	// MCPDirect enables direct browser sign-in and its public bearer client.
	MCPDirect bool
	MCPClient func() string
	// MCPObserver gives each /mcp request its span and each tool call its count on the mcp_*
	// series; nil observes nothing. The older rooms_human_mcp_calls_total is counted either way.
	MCPObserver *mcpobs.Observer
	// Needs serves GET /api/needs, needs/v1's human door (CD28; human.needs.enabled, on unless a file
	// turns it off). Off, /api/needs is a 404 and the App's own door is needs_list on /mcp.
	Needs bool
	// SlackLink is the Slack self-serve link (human.chat.providers.slack): its two tools for the Slack App and
	// the /link/slack page. Nil serves neither.
	SlackLink *SlackLinker
	// GitHubLink is the GitHub account link (human.githubLink, v4 D8): /link/github and the admin's
	// DELETE /api/links/github/{sub}. Nil serves neither.
	GitHubLink *GitHubLinker
	// GitHubApprove is the exact-head PR approval flow (human.githubApprove, D2/D3): /approve/github/*.
	// Nil serves none: every path is the mux's 404.
	GitHubApprove *GitHubApprover
	// Grants is human.approvalMemory: the saved approval grants' page and API (merge policy stage
	// 5). Nil serves neither.
	Grants GrantStore
	// ChatProof is the broker-authoritative chat proof (v5 §3): every /api/chat/* action route
	// verifies through it, and POST /api/chat/verify is served when a provider runs a signed
	// transport. nil serves neither.
	ChatProof *ChatProof
	// ChatThreads is the chat thread bindings (/api/chat/threads), ChatLinks the chat links the
	// repos and action routes resolve a clicker through, and ChatDecide and ChatAct the cores
	// behind /api/chat/decisions and /api/chat/{stops,retries,answers,plans,splits,steers,amends}
	// (v5 §1.2; the loop's four write through Actor and read the Room through ChatAct). Each is served
	// only beside ChatProof, and a nil one serves nothing: its paths are the mux's 404.
	ChatThreads      ChatThreadStore
	ChatCommentDedup ChatCommentDedupStore
	ChatProjectCards ChatProjectCardStore
	ChatLinks        ChatLinkFinder
	ChatDecide       *SlackDecider
	ChatAct          *SlackActor
	// ChatAmendCheckWait bounds /api/chat/amends's factory check, and ChatAmendBudget the whole
	// route from the handler's entry, its mirror included; zero takes DefaultChatAmendCheckWait and
	// DefaultChatAmendBudget.
	ChatAmendCheckWait time.Duration
	ChatAmendBudget    time.Duration
	// Intake is the governed planner (human.intake.plan). Nil is the switch off: neither intake_plan
	// nor plan_check exists on any /mcp list, so the list a deployment sees is the list it has.
	Intake *Intake
	// Visibility is the broker's own GitHub visibility read (the factory App), set whether or not
	// the planner is on: a chat filing's dataClass and /api/chat/repos' private flag are derived from
	// it (v5 §2.2), so a broker without human.intake.plan still files public repositories from chat.
	// Nil falls back to the planner's read, and with neither every chat filing is access_unverified.
	Visibility intake.Publicity
	// Handoffs stores in-progress handoff plans for 24 hours; nil refuses handoff calls as unavailable.
	Handoffs HandoffStore
	// IssueStarter files a handoff's issue on GitHub and applies its labels for POST /api/handoffs/{id}/start.
	// Nil refuses web start as unavailable.
	IssueStarter IssueStarter
	// ProjectLinks asks the factory to show a filed issue under a project's umbrella issue, with
	// the caller's own token (Projects, phase 3). nil refuses a handoff's project
	// (project_unavailable). Only beside Projects.
	ProjectLinks ProjectLinker
	// HandoffStarts records each web start (broker-confirmed handoff): the factory accepts the App's
	// factory/ready on the filed issue only against that record. Nil refuses web start as unavailable.
	HandoffStarts HandoffStartRecorder
	// Intents is human.chat.intents: intent_classify, the Slack App's read-only classification of a
	// thread reply (natural-language intents). Nil is the switch off: the tool is on no list.
	Intents *IntentClassifier
	// Coordination is coordination_plan (v4 MR4): listed beside the planner while its mode is not
	// off. Nil, or off, lists nothing.
	Coordination *CoordinationPlanner
	// Catalogue reads what a repository offers at intake from the factory (classes_list and the
	// settings pages' Profiles row). Nil lists no classes_list and leaves the pages without it.
	Catalogue *CatalogueCache
	// Stages forwards GET /api/stages to the factory's GET /v1/stages (WR5). Nil serves 404.
	Stages StagesSource
	// Unsafe is the install's unsafe settings (config install.unsafe, v4 D18), which GET /api/install
	// shows every signed-in human and the web UI turns into a banner on every page.
	Unsafe []string
	// FactoryInstall is the factory's banner codes and environment metadata (GET /v1/install, v4 D3),
	// read with the caller's own token; nil, or a caller without one, reads none.
	FactoryInstall func(ctx context.Context, accessToken string) (runrequest.InstallInfo, error)
	// installCodes caches FactoryInstall's answer for installTTL.
	installCodes installCache
	projectList  projectCache // the Project list as last read (projects.go)
	// Policy is the promotion workflow (policyManagement.promotion, merge policy stage 6): the
	// settings pages and the policy API. Nil serves neither: each path is the mux's 404.
	Policy *Policy
	// Routines forwards /api/routines/* to the factory's /v1/routines* and serves the /routines*
	// SPA shell routes. Nil serves neither: each path is the mux's 404.
	Routines RoutinesGateway
	// RoomActs is human.roomActs (phase G): the room acts enabled over a room's connection.
	// Nil takes config.DefaultRoomActs ([answer, retry]).
	RoomActs []string
	// Rules proposes taught rules through the factory; nil serves none.
	Rules    RuleProposer
	Redactor *redact.Redactor
	// Skills is the run skills' stop and bookkeeping (run skills plan 2); nil turns the Skills tab off.
	Skills SkillStore
	// SkillCatalogue reads the default branch's run skills through the factory with the caller's
	// token, or LocalSkills' (D33); nil (no factoryURL) turns the Skills tab off.
	SkillCatalogue SkillCatalogue
	// TrustedSkills reads the skills of the maintainers' trusted sources (R14); nil suggests no import.
	TrustedSkills TrustedSkillCatalogue
	// LocalSkills is set under human.mode local (D33): the local human carries no token to forward,
	// so the catalogue is read with the broker's own system token. Nil, every read is the human's.
	LocalSkills *LocalSkillReads
	// Recommendations is what the Skills tab's Recommended section and each skill's outcome line
	// read, and where a maintainer's dismissal is kept (run skills plan 4); nil hides both.
	Recommendations RecommendationStore
	// FindMore is Find more's model routes and daily cap (human.skillRecommendations, D40); nil
	// turns the button off. RecPasses is its store; both are needed, with Recommendations.
	FindMore  *FindMore
	RecPasses RecPasses
	// Capabilities forwards same-origin human web capability actions and pending-review queries
	// to the factory; nil serves 404 on /api/rooms/{id}/capabilities.
	Capabilities CapabilityClient

	// Connection bounds; zero takes the default.
	HelloWait time.Duration // the first frame must arrive within it (10 s)
	WriteWait time.Duration // one frame to the socket (10 s)
	PingEvery time.Duration // the keep-alive period (30 s)
	PongWait  time.Duration // a ping's pong must arrive within it (10 s)
	// MaxLifetime caps a connection below its token's expiry (1 h): ZITADEL's
	// tokens live 12 h by default, and this bounds a revoked member's socket.
	MaxLifetime time.Duration
	// Now is the clock the token-expiry check and the summary read, and the session
	// lifetime is computed from it (min of the token's remaining life and MaxLifetime) before
	// being handed to Timer; nil means time.Now.
	// Deadlines handed to the runtime (the route's write deadline, a context's) stay on
	// its own clock: a fake one there would expire a request before it starts, or never.
	Now func() time.Time
	// Timer starts the lifetime cap and each ping's wait: it returns the channel that
	// fires after d and a stop. Nil means time.NewTimer; tests step their own.
	Timer func(d time.Duration) (fired <-chan time.Time, stop func() bool)

	mu      sync.Mutex
	perUser map[string]int
	perRoom map[string]map[string]int
	conns   map[*context.CancelCauseFunc]struct{}
	sockets sync.WaitGroup // one per tracked connection: the drain waits on it
	closing bool

	limitMu        sync.Mutex
	mcpLimits      map[string]*rate.Limiter // /mcp requests per principal, per replica
	forms          formLedger               // open forms of /mcp tools, per replica
	steerDrafts    steerDraftStore          // short-lived MCP steer link drafts, per replica (Steer D5)
	startRefused   startRefusals            // the (caller, repository, reason) a refused start was logged for
	readLimits     map[string]*rate.Limiter // room list and summary reads per principal, per replica
	callbackLimits map[string]*rate.Limiter // unauthenticated /link/github/callback per host, per replica

	folds foldCache // each recently read room's summary fold (audit S-9)

	touchMu sync.Mutex
	touched map[string]time.Time // each sub's last GitHub link touch, per replica
}

// Routes is the :8080 handler.
func (s *Server) Routes() http.Handler {
	if s.Actor != nil && s.Actor.Now == nil {
		s.Actor.Now = s.Now // one clock for the Server and its actions
	}
	if s.Actor != nil && s.Actor.Writes == nil {
		s.Actor.Writes = s.writes // HR28: the room page's digest-bound decisions, as Slack's step 10
	}
	if s.Actor != nil && s.Actor.Standing == nil {
		s.Actor.Standing = s.actorStanding // D2, D16: unified GitHub standing on room acts
	}
	if s.Actor != nil && s.Actor.ResolveGitHubLogin == nil {
		s.Actor.ResolveGitHubLogin = s.resolveGitHubLogin // D16: @github-login invites
	}
	if s.Actor != nil && s.Actor.Mentions == nil && s.Mentions != nil {
		s.Actor.Mentions = s.Mentions
	}
	if s.Actor != nil && s.Actor.AuthorLogin == nil {
		s.Actor.AuthorLogin = s.actorAuthorLogin
	}
	if s.Actor != nil && s.Actor.OnTeamComment == nil && s.Metrics != nil {
		s.Actor.OnTeamComment = s.Metrics.TeamComment
	}
	if s.Actor != nil && s.Actor.OnMention == nil && s.Metrics != nil {
		s.Actor.OnMention = s.Metrics.Mention
	}
	if s.Actor != nil && s.Actor.RoomActs == nil && s.RoomActs != nil {
		s.Actor.RoomActs = s.RoomActs
	}
	mux := http.NewServeMux()
	index, assets := http.NotFoundHandler(), http.NotFoundHandler()
	if s.UI != nil {
		indexAsset, assetMap := loadStaticAssets(s.UI)
		if indexAsset != nil {
			index = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				serveStaticAsset(w, r, indexAsset, indexCacheControl)
			})
		}
		if len(assetMap) > 0 {
			assets = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := r.PathValue("file")
				if !fs.ValidPath(name) {
					http.NotFound(w, r)
					return
				}
				a, ok := assetMap[name]
				if !ok {
					http.NotFound(w, r)
					return
				}
				serveStaticAsset(w, r, a, assetCacheControl)
			})
		}
	}
	mux.Handle("GET /{$}", withCSP(index))
	mux.Handle("GET /learning", withCSP(index)) // redirects client-side to the repository's Skills tab
	// Served with policies off too: a repository's page also holds its skills.
	mux.Handle("GET /policies", withCSP(index))
	mux.Handle("GET /policies/{owner}/{name}", withCSP(index))
	mux.Handle("GET /system", withCSP(index))
	mux.Handle("GET /settings", withCSP(index))
	mux.Handle("GET /r/{id}", withCSP(index))
	mux.Handle("GET /assets/{file...}", withCSP(assets))
	mux.Handle("GET /assets", withCSP(http.NotFoundHandler())) // not the mux's redirect to /assets/
	mux.HandleFunc("GET /api/rooms", s.listRooms)
	mux.HandleFunc("PUT /api/subscriptions/{kind}/{id}", s.putSubscription)
	mux.HandleFunc("DELETE /api/subscriptions/{kind}/{id}", s.deleteSubscription)
	if s.Advice != nil {
		mux.HandleFunc("GET /api/rooms/{id}/advice", s.roomAdviceRoute)
		mux.HandleFunc("POST /api/rooms/{id}/advice", s.roomAdviceRoute)
		mux.HandleFunc("POST /api/rooms/{id}/advice/dm", s.adviceDM)
		mux.HandleFunc("GET /api/advice", s.adviceList)
		mux.HandleFunc("GET /api/advice/digest", s.adviceDigest)
		mux.HandleFunc("POST /api/advice/tips", s.adviceAct)
		mux.HandleFunc("POST /api/advice/seen", s.adviceSeen)
		mux.HandleFunc("PUT /api/advice/switches", s.adviceSwitches)
		mux.HandleFunc("GET /api/advice/readiness", s.adviceReadiness)
		mux.HandleFunc("POST /api/advice/readiness/dismiss", s.adviceReadinessDismiss)
		mux.HandleFunc("GET /api/advice/fixes", s.adviceFixList)
		mux.HandleFunc("POST /api/advice/fixes", s.adviceFixAct)
	}
	if s.Projects != nil { // human.projects.enabled: off, the pages and the API are a 404
		mux.Handle("GET /projects", withCSP(index))
		mux.Handle("GET /projects/{id}", withCSP(index))
		mux.HandleFunc("GET /api/projects", s.listProjects)
		mux.HandleFunc("GET /api/projects/{id}", s.projectRoute)
	}
	if s.Stages != nil { // WR5, WR11: per-stage report and workflow dry-run forwarded from the factory.
		mux.HandleFunc("GET /api/stages", s.stagesRoute)
		mux.HandleFunc("POST /api/workflows/dry-run", s.workflowDryRunRoute)
	}
	if s.Needs { // needs/v1's human door (CD28; human.needs.enabled). Off, /api/needs is a 404.
		mux.HandleFunc("GET /api/needs", s.needsRoute)
	}
	mux.HandleFunc("POST /api/rooms", s.createRoom)
	mux.HandleFunc("POST /api/handoffs", s.handoffCreateRoute)
	mux.HandleFunc("GET /api/handoffs/repositories", s.handoffRepositoriesRoute)
	mux.HandleFunc("POST /api/handoffs/{id}/check", s.handoffCheckRoute)
	mux.HandleFunc("POST /api/handoffs/{id}/start", s.handoffStartRoute)
	mux.HandleFunc("POST /api/handoffs/{id}/filed", s.handoffFiledRoute)
	mux.HandleFunc("POST /api/handoffs/{id}/links", s.handoffLinksRoute)
	mux.HandleFunc("GET /api/rooms/{id}/summary", s.roomSummary)
	mux.HandleFunc("GET /api/rooms/{id}/brief", s.roomBriefRoute)
	mux.HandleFunc("GET /api/rooms/{id}/participants", s.roomParticipants)
	mux.HandleFunc("POST /api/rooms/{id}/mentions/read", s.markMentionsRead)
	mux.HandleFunc("GET /api/rooms/{id}/steer-drafts/{draft}", s.steerDraftGet)
	mux.HandleFunc("DELETE /api/rooms/{id}/steer-drafts/{draft}", s.steerDraftSent)
	mux.HandleFunc("POST /api/rooms/{id}/resume", s.roomResumeRoute)
	if s.Capabilities != nil {
		mux.HandleFunc("POST /api/rooms/{id}/capabilities", s.noMCPApproval(s.roomCapabilityRoute))
	}
	if s.CoordinationViews != nil { // coordination off registers no route (MR16)
		mux.HandleFunc("GET /api/coordinations/{task}", s.coordinationRoute)
		mux.HandleFunc("GET /api/coordinations/{task}/checkout", s.coordinationCheckoutRoute)
		if s.CoordinationWrites != nil { // the factory's coordination routes, forwarded (v4 MR4, MR5)
			mux.HandleFunc("PUT /api/coordinations/{task}/draft", s.coordinationDraftRoute)
			mux.HandleFunc("POST /api/coordinations/{task}/confirmations", s.noMCPApproval(s.coordinationConfirmRoute))
			mux.HandleFunc("POST /api/coordinations/{task}/recovery", s.coordinationRecoverRoute)
		}
	}
	mux.HandleFunc("GET /api/rooms/{id}/events", s.roomEvents)
	mux.HandleFunc("GET /api/rooms/{id}/rules", s.roomRules)
	mux.HandleFunc("POST /api/rules", s.teachRule)
	mux.HandleFunc("GET /api/skills", s.listSkills)
	mux.HandleFunc("GET /api/skills/recommendations", s.recommendations)
	mux.HandleFunc("POST /api/skills/recommendations/dismiss", s.dismissRecommendation)
	mux.HandleFunc("POST /api/skills/recommendations/find-more", s.findMore)
	mux.HandleFunc("GET /api/skills/{owner}/{name}/{skill}", s.skillDetail)
	mux.HandleFunc("POST /api/skills/{owner}/{name}/{skill}/actions", s.actOnSkill)
	mux.HandleFunc("GET /api/rooms/{id}/skills", s.roomSkills)
	if s.Screenshots != nil {
		mux.HandleFunc("GET /api/rooms/{id}/screenshots", s.screenshotList)
		mux.HandleFunc("GET /api/rooms/{id}/screenshots/{digest}", s.screenshotImage)
	}
	mux.HandleFunc("GET /api/roomctl", s.roomctlSetup)
	mux.HandleFunc("GET /api/install", s.install)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /.well-known/maku", s.publicSetup)
	mux.HandleFunc("GET /v1/ws", s.ws)
	if s.Policy != nil {
		s.policyRoutes(mux, index)
	}
	if s.Routines != nil {
		s.routineRoutes(mux, index)
	}
	if s.SlackLink != nil {
		s.slackLinkRoutes(mux)
	}
	if s.GitHubLink != nil {
		s.githubLinkRoutes(mux)
	}
	if s.GitHubApprove != nil {
		s.githubApproveRoutes(mux)
	}
	if s.Grants != nil { // human.approvalMemory (merge policy stage 5): off, every path is a 404
		s.grantRoutes(mux, index)
	}
	if s.ChatProof != nil && s.ChatProof.edge() {
		// POST only, no cookie: the provider's signature and the adapter's bearer are its whole surface.
		mux.HandleFunc("POST "+chatVerifyPath, s.chatVerify)
	}
	if s.ChatProof != nil { // v5 chat: a provider's sponsored bearer, scoped to its configured workspace
		s.chatRoutes(mux)
	}
	if s.MCP {
		mux.HandleFunc("POST /mcp", s.mcp)
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
			// No GET stream and no session to DELETE: every request is answered on its own POST.
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
		})
		if s.MCPDirect {
			mux.HandleFunc("GET "+mcpMetadataPath, s.mcpMetadata)
			mux.HandleFunc("GET "+mcpMetadataPath+mcpResourceSuffix, s.mcpMetadata)
		}
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every response has a write deadline; a hijacked WebSocket's is cleared
		// by net/http, and each of its frames gets WriteWait instead.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(routeTimeout))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// A room's page names the room in its path: no link out may carry it.
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
	if len(s.Origins) > 0 { // local mode only: see Origins' contract
		return sameOrigin(s.Origins, h)
	}
	return h
}

// sameOrigin refuses a request another site's page sent, before the route runs: local mode has no
// token, so nothing else stands between a foreign page and the user's port-forward. A request with
// no Origin (curl, maku, a same-origin GET) passes, and so does the configured origin's own.
func sameOrigin(origins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && !slices.Contains(origins, o) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

const (
	indexCacheControl = "no-cache"
	assetCacheControl = "public, max-age=60, stale-while-revalidate=300"
)

// staticAsset holds an embedded UI file's raw bytes, optional pre-gzipped bytes for compressible
// types, content type, and SHA-256 weak ETag so embed.FS's zero ModTime never disables caching.
type staticAsset struct {
	raw         []byte
	gzip        []byte
	etag        string
	contentType string
}

// loadStaticAssets reads index.html and every regular file under assets/ once at startup.
// Directories and files outside assets/ are excluded, so lookup by fs.ValidPath never lists
// directories or escapes assets/.
func loadStaticAssets(ui fs.FS) (*staticAsset, map[string]*staticAsset) {
	var index *staticAsset
	if raw, err := fs.ReadFile(ui, "index.html"); err == nil {
		index = buildStaticAsset("index.html", raw)
	}
	sub, err := fs.Sub(ui, "assets")
	if err != nil {
		return index, nil
	}
	assets := map[string]*staticAsset{}
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		raw, err := fs.ReadFile(sub, p)
		if err != nil {
			return nil
		}
		assets[p] = buildStaticAsset(p, raw)
		return nil
	})
	return index, assets
}

func buildStaticAsset(name string, raw []byte) *staticAsset {
	sum := sha256.Sum256(raw)
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	a := &staticAsset{
		raw:         raw,
		etag:        `W/"` + hex.EncodeToString(sum[:]) + `"`,
		contentType: ct,
	}
	if compressibleExt(name) {
		var buf bytes.Buffer
		if gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression); err == nil {
			if _, err := gz.Write(raw); err == nil && gz.Close() == nil {
				a.gzip = buf.Bytes()
			}
		}
	}
	return a
}

func compressibleExt(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".css", ".html", ".svg":
		return true
	}
	return false
}

func serveStaticAsset(w http.ResponseWriter, r *http.Request, a *staticAsset, cacheControl string) {
	h := w.Header()
	h.Set("ETag", a.etag)
	h.Set("Cache-Control", cacheControl)
	h.Set("Vary", "Accept-Encoding")
	if etagMatches(r.Header.Values("If-None-Match"), a.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", a.contentType)
	body := a.raw
	if len(a.gzip) > 0 && acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		body = a.gzip
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func etagMatches(headers []string, etag string) bool {
	target := strings.TrimPrefix(etag, "W/")
	for _, header := range headers {
		for part := range strings.SplitSeq(header, ",") {
			tag := strings.TrimSpace(part)
			if tag == "*" {
				return true
			}
			if tag != "" && strings.TrimPrefix(tag, "W/") == target {
				return true
			}
		}
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept-Encoding") {
		for part := range strings.SplitSeq(header, ",") {
			coding, params, _ := strings.Cut(part, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			rejected := false
			for param := range strings.SplitSeq(params, ";") {
				k, v, ok := strings.Cut(param, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
					continue
				}
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q == 0 {
					rejected = true
				}
			}
			return !rejected
		}
	}
	return false
}

func withCSP(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		h.ServeHTTP(w, r)
	})
}

// Serve serves the API on ln until ctx ends, then drains for at most drain.
// WebSockets end at once, 1001: their clients re-dial another replica.
func (s *Server) Serve(ctx context.Context, ln net.Listener, drain time.Duration) error {
	if s.Humans == nil || s.WebClient == nil || s.Rooms == nil || s.Log == nil || s.Hub == nil || s.Runs == nil {
		// Unchecked, each would panic on every request instead (review M6).
		return errors.New("humanapi: Humans, WebClient, Rooms, Log, Hub and Runs are required")
	}
	srv := &http.Server{Handler: s.Routes(),
		ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: readTimeout, WriteTimeout: 0,
		IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes,
		ErrorLog: slog.NewLogLogger(s.log().Handler(), slog.LevelWarn)}
	srv.RegisterOnShutdown(s.closeAll)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return fmt.Errorf("humanapi: serve %s: %w", ln.Addr(), err)
	case <-ctx.Done():
	}
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drain)
	defer cancel()
	shut := srv.Shutdown(dctx)
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		shut = errors.Join(shut, err)
	}
	// Shutdown does not wait for hijacked connections: wait for their handlers.
	select {
	case <-s.socketsGone():
	case <-dctx.Done():
	}
	// Past the drain the process exits under them: those viewers see 1006, not 1001.
	if n := s.open(); n > 0 {
		shut = errors.Join(shut, fmt.Errorf("%d WebSocket connection(s) outlasted the %s drain", n, drain))
	}
	if shut != nil {
		return fmt.Errorf("humanapi: shut down %s: %w", ln.Addr(), shut)
	}
	return nil
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) timer(d time.Duration) (<-chan time.Time, func() bool) {
	if s.Timer != nil {
		return s.Timer(d)
	}
	t := time.NewTimer(d)
	return t.C, t.Stop
}

func (s *Server) log() *slog.Logger {
	if s.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Logger
}

// principal authenticates and admits r, or writes the refusal.
func (s *Server) principal(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	p, err := s.Humans.Authenticate(r)
	if err == nil && !p.Expiry.After(s.now()) {
		// Inside the verifier's leeway: already past min(exp, 1 h) (review M9).
		err = fmt.Errorf("%w: expired", authn.ErrUnauthenticated)
	}
	if err != nil {
		code := http.StatusUnauthorized
		if errors.Is(err, authn.ErrForbidden) {
			code = http.StatusForbidden
		}
		http.Error(w, http.StatusText(code), code)
		return p, false
	}
	if !s.Groups.Admitted(p) {
		http.Error(w, "not in an agents group", http.StatusForbidden)
		return p, false
	}
	s.touchGitHub(r.Context(), p)
	switch err := s.active(r.Context(), p); {
	case errors.Is(err, ghidentity.ErrInactive):
		s.rejected(r.Context(), reasonUserInactive)
		http.Error(w, reasonUserInactive, http.StatusUnauthorized)
		return p, false
	case err != nil:
		s.log().Warn("user state unverified", "err", err)
		http.Error(w, reasonAccessUnverified, http.StatusServiceUnavailable)
		return p, false
	}
	return p, true
}

// reasonUserInactive refuses a ZITADEL user that is no longer active (#126): their token still
// verifies offline until it expires. It is about the caller alone, so it tells no room's existence.
const reasonUserInactive = "user_inactive"

// active is nil when p is an active ZITADEL user, admins included, against the access cache
// (human.access.ttl). Without the identity check wired, nothing can say, and a non-human
// principal has no ZITADEL user state.
func (s *Server) active(ctx context.Context, p authn.Principal) error {
	if s.Identity == nil || p.Kind != envelope.ActorHuman {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, accessWait)
	defer cancel()
	return s.Identity.CheckActive(ctx, p.Sub)
}

// rejected counts a refusal in rooms_rejected_actions_total{reason}.
func (s *Server) rejected(ctx context.Context, reason string) {
	if s.Metrics != nil {
		s.Metrics.Rejected.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
	}
}

// maxLimiterEntries bounds every per-principal / per-key rate-limiter map in humanapi (REL-M14).
const maxLimiterEntries = 4096

// takeBounded takes one token for key from limits (creating a limiter at r, burst when absent).
// At cap, idle limiters whose bucket has refilled to full are swept; if still at cap, fail closed.
func takeBounded(limits *map[string]*rate.Limiter, key string, r rate.Limit, burst int, now time.Time) bool {
	if *limits == nil {
		*limits = map[string]*rate.Limiter{}
	}
	l, ok := (*limits)[key]
	if !ok {
		if len(*limits) >= maxLimiterEntries {
			for k, lim := range *limits {
				if lim.TokensAt(now) >= float64(lim.Burst()) {
					delete(*limits, k)
				}
			}
		}
		if len(*limits) >= maxLimiterEntries {
			return false
		}
		l = rate.NewLimiter(r, burst)
		(*limits)[key] = l
	}
	return l.AllowN(now, 1)
}

// readAllowed takes one of p's room reads, GET /api/rooms or a summary: 10 a second, burst 20,
// per replica (audit S-9). The budget is apart from acts, so a page that refreshes never refuses its
// viewer's next act. A refusal answers 429 rate_limited and is counted.
func (s *Server) readAllowed(w http.ResponseWriter, r *http.Request, p authn.Principal) bool {
	if s.take(&s.readLimits, p.ID) {
		return true
	}
	s.rejected(r.Context(), rejectRateLimited)
	http.Error(w, rejectRateLimited, http.StatusTooManyRequests)
	return false
}

// readAllowedJSON is readAllowed for JSON APIs whose callers parse {"error": ...}.
func (s *Server) readAllowedJSON(w http.ResponseWriter, r *http.Request, p authn.Principal) bool {
	if s.take(&s.readLimits, p.ID) {
		return true
	}
	s.rejected(r.Context(), rejectRateLimited)
	refuseJSON(w, http.StatusTooManyRequests, rejectRateLimited)
	return false
}

// callbackAllowed rate-limits the unauthenticated GET /link/github/callback per client host (SEC-M12).
func (s *Server) callbackAllowed(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		host = r.RemoteAddr
	}
	s.limitMu.Lock()
	defer s.limitMu.Unlock()
	return takeBounded(&s.callbackLimits, host, 10, 20, s.now())
}

// take takes one request from principal's limiter in limits, made at 10 a second, burst 20.
func (s *Server) take(limits *map[string]*rate.Limiter, principal string) bool {
	s.limitMu.Lock()
	defer s.limitMu.Unlock()
	return takeBounded(limits, principal, 10, 20, s.now())
}

// room reads a Room CR of this namespace; found is false for none.
func (s *Server) room(ctx context.Context, id string) (room *v1alpha1.Room, found bool, err error) {
	if !envelope.ValidID(id) {
		return nil, false, nil
	}
	room = &v1alpha1.Room{}
	err = s.Rooms.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, room)
	if apierrors.IsNotFound(err) {
		return nil, false, nil
	}
	return room, err == nil, err
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// refuseJSON writes a refusal: its status and its one code.
func refuseJSON(w http.ResponseWriter, status int, reason string) {
	refuseJSONBody(w, status, map[string]string{"error": reason})
}

// refuseJSONBody writes a refusal whose body carries more than its code, such as a not_eligible's
// blockers; refuseJSON is its one-code shape.
func refuseJSONBody(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// logReplacer strips line breaks from request-derived values before they reach slog.
var logReplacer = strings.NewReplacer("\r", "", "\n", "")

func logSafe(s string) string { return logReplacer.Replace(s) }

// errAttr names a failure for the log. A database error's text can quote the
// value it refused, a payload, so only its SQLSTATE is logged.
func errAttr(err error) slog.Attr {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return slog.String("sqlstate", pg.Code)
	}
	return slog.String("err", logSafe(err.Error()))
}

// The metrics' kind and reasons: bounded label values.
const (
	kindHuman = "human"

	dropReauth         = "reauth"
	dropSlowConsumer   = "slow_consumer"
	dropWriteTimeout   = "write_timeout" // a live peer took no frame within WriteWait
	dropPingTimeout    = "ping_timeout"
	dropShutdown       = "shutdown"
	dropLogUnavailable = "log_unavailable"
	dropProtocol       = "protocol"             // a frame the client must not send (1007, 1008 hello first, 1009), or no hello
	dropRevoked        = "access_revoked"       // D7's re-check: the caller may no longer read the room
	dropUnverified     = reasonAccessUnverified // D7's re-check: ZITADEL or GitHub cannot answer past the cache
	dropInactive       = reasonUserInactive     // the re-check: the ZITADEL user is no longer active (#126)
	// dropClientGone is the peer leaving: not a drop, so never counted.
	dropClientGone = "client_gone"
)

func (s *Server) count(ctx context.Context, delta int64) {
	if s.Metrics != nil {
		kind := metric.WithAttributes(attribute.String("kind", kindHuman))
		s.Metrics.Connections.Add(ctx, delta, kind)
		s.Metrics.Participants.Add(ctx, delta, kind)
	}
}

func (s *Server) dropped(ctx context.Context, reason string) {
	if s.Metrics != nil {
		s.Metrics.Dropped.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
	}
}

func (s *Server) lag(ctx context.Context, ev envelope.Event) {
	if s.Metrics != nil {
		s.Metrics.FanoutLag.Record(ctx, s.now().Sub(ev.TS).Seconds())
	}
}

// SponsoredAuthenticator maps a bearer to its sponsored principal; *authn.Sponsored is the broker's.
type SponsoredAuthenticator interface {
	Authenticate(ctx context.Context, raw string) (authn.Principal, error)
}
