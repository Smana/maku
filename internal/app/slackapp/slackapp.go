// SPDX-License-Identifier: Apache-2.0

// Package slackapp is maku-slack's wiring: the adapter's config, its App over internal/chat and the
// Slack provider, the Socket Mode client or the Events API door, the broker's webhooks and the ops
// listener. It is internal/app's one-file-per-binary rule taken one step further, a package per binary,
// so the binary links none of the other binaries' wiring and none of their Kubernetes clients.
package slackapp

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/Smana/maku/internal/authn/discovery"
	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/chat/slack"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/version"
	"github.com/Smana/maku/internal/webhook"
)

const (
	slackTimeout = 15 * time.Second
	// slackBrokerTimeout bounds broker HTTP calls (matching chat.defaultBrokerHTTPClient and the
	// broker's 25 s MCP / 30 s route timeouts so intake_plan and POST /api/chat/tasks are not cut
	// short at slackTimeout).
	slackBrokerTimeout = 30 * time.Second
	// slackAmendTimeout bounds the App's one amend call, which outlasts slackTimeout: the broker's
	// amend route answers within humanapi.DefaultChatAmendBudget (27 s), check and mirror included.
	slackAmendTimeout = 30 * time.Second
	slackDrain        = 10 * time.Second
	// slackEventsDrain bounds the wait for events already answered 200; with slackDrain it stays
	// under the pod's 30 s grace.
	slackEventsDrain = 15 * time.Second
)

// slackRunning is a started App: the bound addresses (Events is nil under Socket Mode, which serves
// no Slack door) and Wait, which returns once the context ended and everything drained, or the first
// listener or the socket failed.
type slackRunning struct {
	Events, Webhooks, Ops net.Addr
	Wait                  func() error
}

// RunSlackApp runs maku-slack: Slack's Socket Mode connection or its Events API door, the broker's
// webhooks and the ops listener, until ctx ends. args is `--config <file>` (SLACK_APP_CONFIG when
// absent). It needs no cluster: the thread map is the broker's.
func RunSlackApp(ctx context.Context, log *slog.Logger, args []string, getenv func(string) string) error {
	run, err := startSlackApp(ctx, log, args, getenv, slackHooks{})
	if err != nil {
		return fmt.Errorf("maku-slack: %w", err)
	}
	return run.Wait()
}

// slackHooks are a test's seams; the zero value is production.
type slackHooks struct {
	// listen opens a listener; net.ListenConfig's when nil.
	listen func(ctx context.Context, network, address string) (net.Listener, error)
	// socketHC carries Socket Mode's apps.connections.open and WebSocket; nil is httpx's defaults.
	socketHC *http.Client
}

// startSlackApp reads the config, wires the App and returns once its listeners are bound and, under
// Socket Mode, its connection loop started.
func startSlackApp(ctx context.Context, log *slog.Logger, args []string, getenv func(string) string, hooks slackHooks) (*slackRunning, error) {
	listen := hooks.listen
	if listen == nil {
		var lc net.ListenConfig
		listen = lc.Listen
	}
	fs := flag.NewFlagSet("maku-slack", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", getenv("SLACK_APP_CONFIG"), "the App's config file")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *path == "" {
		return nil, errors.New("--config (or SLACK_APP_CONFIG) is required")
	}
	cfg, err := slack.LoadConfig(*path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	cfg.WarnDeprecated(log)
	if err := slackRequired(cfg); err != nil {
		return nil, err
	}
	if err := checkSlackInputs(cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	exp, err := metrics.NewExporter(metrics.SlackBuildInfo, version.Version)
	if err != nil {
		return nil, err
	}
	rec, err := newSlackRecorder(exp)
	if err != nil {
		return nil, err
	}
	a, feed := newSlackApp(cfg, rec, log)
	events := cfg.Transport == chat.TransportEvents

	// Under Socket Mode nothing public is served: the connection is outbound, so the events listener
	// is not even opened. Under the Events API it carries Slack's door, verified through the broker.
	addrs := []string{cfg.WebhooksAddr, cfg.OpsAddr}
	if events {
		addrs = append(addrs, cfg.EventsAddr)
	}
	lns := make([]net.Listener, 0, len(addrs))
	for _, addr := range addrs {
		ln, err := listen(ctx, "tcp", addr)
		if err != nil {
			for _, l := range lns {
				_ = l.Close()
			}
			return nil, fmt.Errorf("listen %s: %w", addr, err)
		}
		lns = append(lns, ln)
	}
	hooksLn, opsLn := lns[0], lns[1]
	runCtx, cancelRun := context.WithCancel(ctx)
	// A dead listener or socket loop cancels runCtx, not ctx: /readyz must say 503 for that drain too.
	down := newDrainFlag(ctx)
	context.AfterFunc(runCtx, down.Begin)
	ops := opsHandler(down.Draining, exp.Handler())

	opsCtx, stopOps := context.WithCancel(context.WithoutCancel(ctx))
	var (
		mu         sync.Mutex
		errs       []error
		front, bak sync.WaitGroup // what takes Slack's and the broker's traffic, then ops
	)
	fail := func(err error) {
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
		cancelRun() // one dead part takes the rest down: the pod would be half-working
	}
	serve := func(wg *sync.WaitGroup, c context.Context, h http.Handler, ln net.Listener) {
		wg.Go(func() {
			if err := serveHTTP(c, slackServer(h, log), ln, slackDrain); err != nil {
				fail(err)
			}
		})
	}
	out := &slackRunning{Webhooks: hooksLn.Addr(), Ops: opsLn.Addr()}
	if events {
		door := a.Events()
		mux := http.NewServeMux()
		mux.Handle("POST /slack/events", door)
		mux.Handle("POST /slack/interactions", door) // the same door: it tells a click by its content type
		serve(&front, runCtx, mux, lns[2])
		out.Events = lns[2].Addr()
	} else {
		runner := &slack.SocketRunner{BaseURL: cfg.APIBaseURL, AppTokenFile: cfg.AppTokenFile, HC: hooks.socketHC,
			OnEvent: a.SocketEvent, OnInteractive: a.SocketInteractive, Dispatch: a.SocketDispatch, OnDrop: a.SocketDropped,
			State: func(up bool) { rec.SocketState(context.WithoutCancel(ctx), up) }, Logger: log}
		front.Go(func() {
			if err := runner.Run(runCtx); err != nil {
				fail(fmt.Errorf("slack socket: %w", err))
			}
		})
	}
	serve(&front, runCtx, routed("POST /webhooks", a.WebhooksWithFeed(feed)), hooksLn)
	serve(&bak, opsCtx, ops, opsLn)
	a.StartDigest(runCtx)
	log.Info("maku-slack starting", "version", version.Version, "transport", a.Transport,
		"webhooks", hooksLn.Addr().String(), "ops", opsLn.Addr().String())

	out.Wait = func() error {
		front.Wait()
		// events already taken get slackEventsDrain to finish; Slack does not resend them
		wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), slackEventsDrain)
		werr := a.Wait(wctx)
		wcancel()
		if werr != nil {
			mu.Lock()
			errs = append(errs, werr)
			mu.Unlock()
		}
		stopOps() // :9090 stops last, so the drain's final counts are scraped and /readyz says 503 meanwhile
		bak.Wait()
		cancelRun()
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opsDrain)
		defer cancel()
		_ = exp.Shutdown(dctx)
		mu.Lock()
		defer mu.Unlock()
		return errors.Join(errs...)
	}
	return out, nil
}

// checkSlackInputs refuses to start on a file the App reads later and cannot: each secret file
// must be readable and non-empty, the webhook key must parse, the issuer must be an https URL
// (http only on loopback, for tests). It names the field, never the content.
func checkSlackInputs(cfg slack.Config) error {
	var errs []error
	files := []struct{ field, path string }{
		{"botTokenFile", cfg.BotTokenFile},
		{"webhookKeyFile", cfg.WebhookKeyFile}, {"clientIDFile", cfg.ClientIDFile},
		{"clientSecretFile", cfg.ClientSecretFile}, {"botUserIDFile", cfg.BotUserIDFile},
	}
	if cfg.Transport == chat.TransportSocket {
		files = append(files, struct{ field, path string }{"appTokenFile", cfg.AppTokenFile})
	}
	for _, f := range files {
		if fileValue(f.path) == "" {
			errs = append(errs, fmt.Errorf("%s is empty or unreadable", f.field))
		}
	}
	if cfg.EffectivePreset() == slack.PresetZITADEL && fileValue(cfg.ProjectIDFile) == "" {
		errs = append(errs, errors.New("projectIDFile is empty or unreadable"))
	}
	if _, err := webhook.ReadKeys(cfg.WebhookKeyFile); err != nil && fileValue(cfg.WebhookKeyFile) != "" {
		errs = append(errs, errors.New("webhookKeyFile does not hold one or two base64 keys of at least 32 bytes"))
	}
	u, err := url.Parse(cfg.IssuerURL)
	switch {
	case err != nil || u.Hostname() == "" || !u.IsAbs():
		errs = append(errs, errors.New("issuerURL must be an absolute https URL"))
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	default:
		errs = append(errs, errors.New("issuerURL must be an https URL (http only on a loopback host)"))
	}
	return errors.Join(errs...)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// routed serves h on exactly one route; anything else is a 404.
func routed(pattern string, h http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(pattern, h)
	return mux
}

// slackServer bounds a listener (nothing here streams). WriteTimeout outlasts the webhook
// handler's 30s context, so a slow delivery answers 200 or 502 instead of a cut connection.
func slackServer(h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}
}

// fileValue reads a one-line secret file at use, so a rotated Secret applies; "" when unreadable.
func fileValue(path string) string {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// slackRequired names the identity keys the App cannot start without: projectIDFile under the
// zitadel preset only (v4 D8).
func slackRequired(cfg slack.Config) error {
	if cfg.IssuerURL == "" || cfg.ClientIDFile == "" || cfg.ClientSecretFile == "" {
		return errors.New("config: issuerURL, clientIDFile and clientSecretFile are required")
	}
	if cfg.EffectivePreset() == slack.PresetZITADEL && cfg.ProjectIDFile == "" {
		return errors.New("config: projectIDFile is required under the zitadel preset")
	}
	return nil
}

// slackToken mints the App's sponsored token by client credentials. Under the zitadel preset it is
// today's request: ZITADEL's fixed token path and the project's audience scope. Under generic, the
// token endpoint is tokenURL, else the issuer's discovery document's, with the configured scopes
// and the audience as a parameter (Auth0). The ids are read at use, so a rotation applies.
func slackToken(ctx context.Context, hc *http.Client, cfg slack.Config) (*oauth2.Token, error) {
	cc := clientcredentials.Config{ClientID: fileValue(cfg.ClientIDFile), ClientSecret: fileValue(cfg.ClientSecretFile)}
	if cfg.EffectivePreset() == slack.PresetZITADEL {
		cc.TokenURL = strings.TrimSuffix(cfg.IssuerURL, "/") + "/oauth/v2/token"
		cc.Scopes = []string{"openid", "urn:zitadel:iam:org:project:id:" + fileValue(cfg.ProjectIDFile) + ":aud"}
	} else {
		cc.TokenURL, cc.Scopes = cfg.TokenURL, cfg.Scopes
		if cc.TokenURL == "" {
			d, err := discovery.Discover(ctx, hc, cfg.IssuerURL)
			if err != nil {
				return nil, fmt.Errorf("the issuer's discovery: %w", err)
			}
			if d.TokenEndpoint == "" {
				return nil, errors.New("the issuer's discovery document names no token_endpoint")
			}
			cc.TokenURL = d.TokenEndpoint
		}
		// Checked again at use: the client secret goes there.
		if !discovery.HTTPSEndpoint(cc.TokenURL) {
			return nil, errors.New("the token endpoint is not an https URL")
		}
		if cfg.Audience != "" {
			cc.EndpointParams = url.Values{"audience": {cfg.Audience}}
		}
	}
	return cc.Token(context.WithValue(ctx, oauth2.HTTPClient, hc))
}

// newSlackApp wires the App from its config, and the DM team feed its webhooks tell (AC6): one line
// per DM-filed room in dmFeedChannel, none when it is unset. TeamID must come from the config: an
// empty one drops every event.
func newSlackApp(cfg slack.Config, rec slack.Recorder, log *slog.Logger) (*slack.App, *chat.Feed) {
	hc := httpx.New(slackTimeout, nil)
	brokerHC := httpx.New(slackBrokerTimeout, nil)
	tokens := &slack.Tokens{Fetch: func(ctx context.Context) (*oauth2.Token, error) { return slackToken(ctx, hc, cfg) }}
	broker := chat.Broker{URL: cfg.BrokerURL, Tokens: tokens, HC: brokerHC, AmendHC: httpx.New(slackAmendTimeout, nil)}
	client := &slack.Client{BaseURL: cfg.APIBaseURL, Token: func() string { return fileValue(cfg.BotTokenFile) }, HC: hc, Logger: log}
	threads := chat.BrokerThreadStore{Broker: broker}
	a := &slack.App{
		Slack:   client,
		Broker:  slack.Broker{Broker: broker},
		Threads: slack.BrokerThreads{Store: threads},
		Repos:   broker,
		Home: slack.Home{Repos: broker, Reader: slack.BrokerHome{Broker: broker}, Publisher: client, RoomsURL: cfg.RoomsURL,
			Logger: log},
		WebhookKeys: func() ([][]byte, error) {
			return webhook.ReadKeys(cfg.WebhookKeyFile)
		},
		TeamID: cfg.TeamID, BotUserID: fileValue(cfg.BotUserIDFile), RoomsURL: cfg.RoomsURL, Channels: cfg.Channels,
		Transport: cfg.Transport, AllowUnsignedDecisions: cfg.AllowUnsignedDecisions, ConfirmTTL: cfg.ConfirmTTL,
		FeedChannel: cfg.DMFeedChannel, EscalatedHours: cfg.EscalatedHours,
		Now: time.Now, Metrics: rec, Logger: log,
	}
	feed := &chat.Feed{Channel: cfg.DMFeedChannel, Workspace: cfg.TeamID, RoomsURL: cfg.RoomsURL,
		Poster: &slack.Provider{Client: client}, Threads: threads, Facts: a, Logger: log}
	return a, feed
}

// slackRecorder is maku_slack_app_requests_total{route, outcome}, plus the App's two proposal families
// (CD7's maku_slack_proposal_updates_total{action}, CD25's maku_slack_thread_answers_total{question}),
// whose names, serving and closed label vocabularies metrics owns. The App holds those two and not a
// metrics.Set: the set is the broker's, and its room gauges are not the App's to serve.
type slackRecorder struct {
	requests  metric.Int64Counter
	proposals *metrics.SlackProposals
	socket    *metrics.SlackSocket
}

// The App finds these families on its Recorder by assertion: a missing method would count nothing.
var (
	_ slack.ProjectionRecorder       = (*slackRecorder)(nil)
	_ slack.CoordinationBindRecorder = (*slackRecorder)(nil)
	_ slack.FeedRecorder             = (*slackRecorder)(nil)
	_ slack.ModalRecorder            = (*slackRecorder)(nil)
	_ slack.ProjectCardRecorder      = (*slackRecorder)(nil)
)

func newSlackRecorder(exp *metrics.Exporter) (*slackRecorder, error) {
	c, err := exp.Meter().Int64Counter("slack_app_requests_total", // served as maku_slack_app_requests_total
		metric.WithDescription("Requests the Slack App handled, by route (events, webhooks) and outcome."))
	if err != nil {
		return nil, fmt.Errorf("metrics: slack_app_requests_total: %w", err)
	}
	proposals, err := metrics.NewSlackProposals(exp.Meter())
	if err != nil {
		return nil, fmt.Errorf("metrics: slack recorder: %w", err)
	}
	socket, err := metrics.NewSlackSocket(exp.Meter())
	if err != nil {
		return nil, fmt.Errorf("metrics: slack recorder: %w", err)
	}
	return &slackRecorder{requests: c, proposals: proposals, socket: socket}, nil
}

// CoordinationBindAbandoned counts one coordination parent not followed in its thread under
// maku_slack_coordination_bind_abandoned_total.
func (r *slackRecorder) CoordinationBindAbandoned(ctx context.Context) {
	r.proposals.CoordinationBindAbandoned(ctx)
}

// SocketState records maku_slack_socket_state: whether Socket Mode's connection is up.
func (r *slackRecorder) SocketState(ctx context.Context, up bool) { r.socket.State(ctx, up) }

func (r *slackRecorder) Request(ctx context.Context, route, outcome string) {
	r.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("route", route), attribute.String("outcome", outcome)))
}

// ProposalUpdate counts one proposal action under maku_slack_proposal_updates_total{action}.
func (r *slackRecorder) ProposalUpdate(ctx context.Context, action string) {
	r.proposals.ProposalUpdate(ctx, action)
}

// ThreadAnswer counts one answer of a filed proposal's thread under
// maku_slack_thread_answers_total{question}.
func (r *slackRecorder) ThreadAnswer(ctx context.Context, question string) {
	r.proposals.ThreadAnswer(ctx, question)
}

// SlackIntent counts one reply tier 1 read under maku_slack_intents_total{tier, intent, outcome}.
func (r *slackRecorder) SlackIntent(ctx context.Context, tier, intent, outcome string) {
	r.proposals.SlackIntent(ctx, tier, intent, outcome)
}

// CoordinationProjection counts one coordination delivery under
// maku_slack_coordination_projection_total{outcome}.
func (r *slackRecorder) CoordinationProjection(ctx context.Context, outcome string) {
	r.proposals.CoordinationProjection(ctx, outcome)
}

// FeedThread counts one universal repository channel feed operation under
// maku_slack_feed_threads_total{mode, outcome}.
func (r *slackRecorder) FeedThread(ctx context.Context, mode, outcome string) {
	r.proposals.FeedThread(ctx, mode, outcome)
}

// ModalSubmission counts one native Slack modal submission under
// maku_slack_modal_submissions_total{action, outcome}.
func (r *slackRecorder) ModalSubmission(ctx context.Context, action, outcome string) {
	r.proposals.ModalSubmission(ctx, action, outcome)
}

// ProjectCard counts one live Project card update in Slack under
// maku_slack_project_cards_total{outcome}.
func (r *slackRecorder) ProjectCard(ctx context.Context, outcome string) {
	r.proposals.ProjectCard(ctx, outcome)
}
