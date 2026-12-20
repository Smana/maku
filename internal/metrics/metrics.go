// SPDX-License-Identifier: Apache-2.0

// Package metrics is the SP2 §9 metric set, plus the gauges the alerts need,
// on the OpenTelemetry metric API. NewExporter serves a MeterProvider in the
// Prometheus text format; New makes the broker's instruments on any Meter, a
// no-op one in tests.
//
// Names are exposed exactly as written here: the exporter adds no unit or
// counter suffix, so counters carry their own _total and the VMRules query
// these strings byte for byte.
//
// Each rooms_* and agent_factory_* family is served under its maku_ name (MakuName); the
// instruments keep their old strings, which the exporter renames on every scrape (the rebrand,
// v0.31.0).
package metrics

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/otlptranslator"
	"go.opentelemetry.io/otel/attribute"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// scope names the instrumentation scope; WithoutScopeInfo keeps it off the series.
const scope = "github.com/Smana/maku"

// Bucket bounds sit on the thresholds that matter: SC-12's 0.5 s fan-out p95,
// and the approval timeouts (15 min alert, 30 min attended, 4 h unattended).
var (
	appendBuckets   = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}
	fanoutBuckets   = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}
	decisionBuckets = []float64{1, 5, 15, 30, 60, 120, 300, 900, 1800, 3600, 14400}
	// intakeBuckets straddle the planner's 20 s deadline: the bound is the product decision, and a
	// plan over it is the one the caller had already given up on.
	intakeBuckets = []float64{0.25, 0.5, 1, 2, 5, 10, 15, 20, 30}
)

// Each binary's build-info gauge carries its own prefix (rooms_ for room-broker, agent_factory_ for
// agent-factory, slack_app_ for the Slack App), so no two share a series.
const (
	BrokerBuildInfo  = "rooms_build_info"
	FactoryBuildInfo = "agent_factory_build_info"
	SlackBuildInfo   = "slack_app_build_info"
	BridgeBuildInfo  = "rooms_bridge_build_info"
)

// Exporter is a MeterProvider whose metrics Handler serves in the Prometheus
// text format. It exposes its binary's build-info gauge {version} = 1 from the start.
type Exporter struct {
	provider *sdkmetric.MeterProvider
	handler  http.Handler
}

// MakuName is name's maku_ spelling: rooms and rooms_x become maku_rooms and maku_rooms_x, needs_x
// becomes maku_needs_x, intake_x becomes maku_intake_x, revision_x becomes maku_revision_x, slack_x
// becomes maku_slack_x, mcp_x becomes maku_mcp_x, and agent_factory_x becomes maku_factory_x. It is
// "" for any other name, which keeps only its own.
func MakuName(name string) string {
	switch {
	case name == "rooms" || strings.HasPrefix(name, "rooms_"):
		return "maku_" + name
	case strings.HasPrefix(name, "needs_"):
		// needs/v1's own family (CD21): the spec's dashboard queries maku_needs_*, which a rooms_needs_*
		// instrument would have been served as maku_rooms_needs_* — not the name either.
		return "maku_" + name
	case strings.HasPrefix(name, "agent_factory_"):
		return "maku_factory_" + strings.TrimPrefix(name, "agent_factory_")
	case strings.HasPrefix(name, "intake_"):
		// The planner's family is intake_*, served as maku_intake_*: the spec's series name, which
		// an instrument spelled rooms_intake_* could not produce (it would read
		// maku_rooms_intake_*), and which the dashboard queries byte for byte.
		return "maku_" + name
	case strings.HasPrefix(name, "intent_"):
		// The classifier's family (natural-language intents, SI3) is intent_classify_*, served as
		// maku_intent_classify_*: the spec's series names, byte for byte.
		return "maku_" + name
	case strings.HasPrefix(name, "revision_"):
		// CD22's counter is maku_revision_deferred_total, as the design's table and its live proof
		// write it: an agent_factory_* instrument would be served as maku_factory_revision_deferred_*.
		return "maku_" + name
	case strings.HasPrefix(name, "slack_"):
		// The Slack App's proposal families (CD7, CD25) are slack_*, served as maku_slack_*: the
		// dashboard queries maku_slack_proposal_updates_total{action} and
		// maku_slack_thread_answers_total{question} byte for byte. Its request counter and build
		// info are slack_app_*, served as maku_slack_app_* (v4 step 8, R5).
		return "maku_" + name
	case strings.HasPrefix(name, "learning_"):
		// The learning control plane's instruments are learning_*, served as maku_learning_* (A19).
		return "maku_" + name
	case strings.HasPrefix(name, "mcp_"):
		// Both MCP servers' family is mcp_*, served as maku_mcp_*: the series the direct-connection
		// design names, which a rooms_mcp_* instrument would have served as maku_rooms_mcp_*.
		return "maku_" + name
	}
	return ""
}

// makuGatherer serves each family reg gathers under its maku_ name (MakuName), and a family with
// none (go_*) under its own. A real family that already has the maku_ name wins
// and the renamed one is dropped: Prometheus refuses two families of one name.
type makuGatherer struct{ reg prometheus.Gatherer }

func (g makuGatherer) Gather() ([]*dto.MetricFamily, error) {
	mfs, err := g.reg.Gather()
	taken := make(map[string]bool, len(mfs))
	for _, mf := range mfs {
		taken[mf.GetName()] = true
	}
	out := make([]*dto.MetricFamily, 0, len(mfs))
	for _, mf := range mfs {
		switch n := MakuName(mf.GetName()); {
		case n == "":
			out = append(out, mf)
		case !taken[n]:
			out = append(out, &dto.MetricFamily{Name: &n, Help: mf.Help, Type: mf.Type, Metric: mf.Metric})
		}
	}
	slices.SortFunc(out, func(a, b *dto.MetricFamily) int { return strings.Compare(a.GetName(), b.GetName()) })
	return out, err
}

// NewExporter builds a provider on its own registry: no global state, so two
// in one process (tests) never collide, served under the maku_ names. buildInfo is BrokerBuildInfo, FactoryBuildInfo or SlackBuildInfo.
func NewExporter(buildInfo, version string) (*Exporter, error) {
	if buildInfo != BrokerBuildInfo && buildInfo != FactoryBuildInfo && buildInfo != SlackBuildInfo && buildInfo != BridgeBuildInfo {
		return nil, fmt.Errorf("metrics: %q is no binary's build-info gauge", buildInfo)
	}
	reg := prometheus.NewRegistry()
	reader, err := otelprom.New(otelprom.WithRegisterer(reg),
		otelprom.WithTranslationStrategy(otlptranslator.UnderscoreEscapingWithoutSuffixes),
		otelprom.WithoutScopeInfo(), otelprom.WithoutTargetInfo())
	if err != nil {
		return nil, fmt.Errorf("metrics: prometheus exporter: %w", err)
	}
	e := &Exporter{provider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
		handler: promhttp.HandlerFor(makuGatherer{reg: reg}, promhttp.HandlerOpts{})}
	if _, err := e.Meter().Int64ObservableGauge(buildInfo,
		metric.WithDescription("The running build: always 1, labelled with its version."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(1, metric.WithAttributes(attribute.String("version", version)))
			return nil
		})); err != nil {
		return nil, fmt.Errorf("metrics: %s: %w", buildInfo, err)
	}
	return e, nil
}

// Meter makes instruments exposed by Handler.
func (e *Exporter) Meter() metric.Meter { return e.provider.Meter(scope) }

// Handler serves GET /metrics.
func (e *Exporter) Handler() http.Handler { return e.handler }

// Shutdown releases the provider.
func (e *Exporter) Shutdown(ctx context.Context) error { return e.provider.Shutdown(ctx) }

// Set is the broker's instruments. The exported ones have no phase-1 caller;
// the phase that feeds each is named beside it. Label values stay bounded:
// never a payload field, and room only on the gauge of rooms with a Running run.
type Set struct {
	// Participants is rooms_participants: live participants, by kind (run: a live
	// run naming a room, counted by every replica's informer, so aggregate with
	// max, not sum; human: an open viewer WebSocket on this replica).
	Participants metric.Int64UpDownCounter
	// Connections is rooms_connections{kind}: open viewer connections (phase 2).
	Connections metric.Int64UpDownCounter
	// FanoutLag is rooms_fanout_lag_seconds: append to delivery on a viewer connection (phase 2).
	FanoutLag metric.Float64Histogram
	// ApprovalsOldest is rooms_approvals_oldest_pending_seconds (phase 5).
	ApprovalsOldest metric.Float64Gauge
	// DecisionSeconds is rooms_approval_decision_seconds: request to decision (phase 5).
	DecisionSeconds metric.Float64Histogram
	// DriverChanges is rooms_driver_changes_total (phase 2).
	DriverChanges metric.Int64Counter
	// Rejected is rooms_rejected_actions_total{reason} (phase 2).
	Rejected metric.Int64Counter
	// Dropped is rooms_connections_dropped_total{reason} (phase 2).
	Dropped metric.Int64Counter
	// VerdictPosts is rooms_verdict_posts_total{result}: posted, not_posted or error (phase 3).
	VerdictPosts metric.Int64Counter
	// MCPCalls is rooms_human_mcp_calls_total{tool, outcome}: the /mcp tool calls, ok, refused or
	// error (factory interfaces F2). tool is one of the server's own names.
	MCPCalls metric.Int64Counter
	// SlackLinks is rooms_slack_links_total{outcome}: the Slack self-serve link's steps and
	// refusals, from humanapi's closed list.
	SlackLinks metric.Int64Counter
	// GitHubLinks is rooms_github_links_total{outcome}: the GitHub account link's steps and refusals,
	// from humanapi's closed list (v4 D8).
	GitHubLinks metric.Int64Counter
	// ApproveFlows is rooms_approve_flows_total{surface, outcome}: exact-head GitHub PR approval
	// flows from the room page or Slack, by surface (web, slack) and closed outcome.
	ApproveFlows metric.Int64Counter
	// SlackDecisions is rooms_slack_decisions_total{result, decision}: the one route the Slack App
	// decides through, by the closed code it answered with and the decision it recorded (empty when
	// it recorded none).
	SlackDecisions metric.Int64Counter
	// needsList is needs_list_total{surface,principal,outcome}, counted by NeedsList: the needs/v1 lists
	// served, by the door they came through (GET /api/needs or the needs_list tool), the caller and what
	// became of them. Served as maku_needs_list_total (MakuName's needs_ case).
	needsList metric.Int64Counter
	// coordViews and coordCheckouts are rooms_coordination_views_total{outcome} and
	// rooms_coordination_checkout_manifests_total{outcome} (v4): a parent's filtered views and
	// checkout documents, by a closed outcome.
	coordViews, coordCheckouts metric.Int64Counter
	// policyChanges is rooms_policy_changes_total{repository,class,change} (merge policy stage 6):
	// the promotion workflow's records, by a closed change.
	policyChanges metric.Int64Counter
	// knowledgeCalls is rooms_knowledge_calls_total{tool,outcome} (EX11): the knowledge endpoint's
	// kb_search and kb_get calls on :8090, by a closed outcome.
	knowledgeCalls metric.Int64Counter
	// mcpCalls, mcpCallSeconds, mcpWaits and mcpQuestions are both MCP servers' series, mcp_* in
	// Go and maku_mcp_* on scrape (mcp.go): unexported, since every label is a closed list.
	mcpCalls, mcpWaits, mcpQuestions metric.Int64Counter
	mcpCallSeconds                   metric.Float64Histogram
	// chatProofs, chatActions and chatVerifySeconds are rooms_chat_proof_total{provider,transport,
	// result}, rooms_chat_actions_total{provider,action,result} and
	// rooms_chat_verify_duration_seconds{provider} (v5 chat): the broker's verification of a chat
	// adapter's proof, the actions it relayed, and the edge route's latency. Every label is closed.
	chatProofs, chatActions metric.Int64Counter
	chatVerifySeconds       metric.Float64Histogram
	// steers is rooms_steers_total{via,outcome} (steer now): via web or slack, outcome delivered,
	// queued or refused. No room label.
	steers metric.Int64Counter
	// steerLinks is rooms_steer_links_total{outcome} (MCP steer link drafts): drafted, opened,
	// sent or expired. No room label.
	steerLinks metric.Int64Counter
	// subscriptions is rooms_subscriptions_total{target,action}: room or project follow, mute or
	// delete actions. Closed label sets only.
	subscriptions metric.Int64Counter
	// teamComments is rooms_team_comments_total{via,outcome}: team discussion writes by surface and
	// closed outcome. Closed label sets only.
	teamComments metric.Int64Counter
	// mentions is rooms_mentions_total{via,outcome}: @mention recordings and reads by surface and
	// closed outcome. Closed label sets only.
	mentions metric.Int64Counter

	meter             metric.Meter
	appended          metric.Int64Counter
	appendSeconds     metric.Float64Histogram
	appendErrors      metric.Int64Counter
	redactions        metric.Int64Counter
	bridgeStalls      metric.Int64Counter
	bridgeStubs       metric.Int64Counter
	bridgeActiveRuns  metric.Int64Gauge
	webhookDeliveries metric.Int64Counter
	webhookDisabled   metric.Int64Gauge
	dbTLS             metric.Int64Gauge

	// The planner's three series (IntakePlan and its two siblings): intake_* in Go, maku_intake_* on
	// scrape. They are unexported because every label vocabulary is closed, and the methods below are
	// the only way a caller may spell one.
	intakePlans       metric.Int64Counter
	intakePlanSeconds metric.Float64Histogram
	intakePlanTokens  metric.Int64Counter
	intakeCatalogue   metric.Int64Counter
	intakePinRefusals metric.Int64Counter
	intakeChoices     metric.Int64Counter

	// The classifier's two series: intent_classify_total{outcome} and its duration, intent_* in Go,
	// maku_intent_* on scrape, with the closed outcome list intent.Outcome names.
	intentClassifies      metric.Int64Counter
	intentClassifySeconds metric.Float64Histogram

	// rooms_human_roles_claim_refused_total{reason}: human tokens whose roles claim gave no group
	// (v4 D8), by the closed reason authn.RolesClaim* names.
	rolesClaimRefused metric.Int64Counter

	learningActions       metric.Int64Counter
	learningRecalls       metric.Int64Counter
	learningRecallOmitted metric.Int64Counter
	skillPins             metric.Int64Counter
	skillLoads            metric.Int64Counter
	skillStopActions      metric.Int64Counter
	taskEvidence          metric.Int64Counter
	recDismissals         metric.Int64Counter
	recPasses             metric.Int64Counter
	recTokens             metric.Int64Counter

	// slack is the Slack App's two proposal families (CD7, CD25). The broker's Set carries them so their
	// names, descriptions and label vocabularies have one spelling; only the App records on them, and
	// it makes its own with NewSlackProposals rather than building a Set, whose room gauges are the
	// broker's alone.
	slack *SlackProposals

	mu    sync.Mutex
	rooms map[string]roomGauge
	runs  map[string]string // run -> the effort its harness reported
	// needsKinds is the copy Needs left: what the last needs list held, by kind (needs_items reads it).
	needsKinds map[string]int
	// watch is the claim's model of a run and whether it is still live (TrackRuns).
	watch          func(run string) (model string, live bool)
	runInfoDropped metric.Int64Counter
}

// maxRunInfo caps the runs rooms_run_info holds: far above the live runs a cluster schedules, so
// it only bounds a fault.
const maxRunInfo = 1024

type roomGauge struct {
	phase   string
	running bool
	pending int
	last    time.Time
}

// New makes the instruments on meter; nil means a no-op meter.
func New(meter metric.Meter) (*Set, error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	s := &Set{meter: meter, rooms: map[string]roomGauge{}, runs: map[string]string{}}
	var errs []error
	check := func(err error) { errs = append(errs, err) }
	var err error
	s.Participants, err = meter.Int64UpDownCounter("rooms_participants", metric.WithDescription("Live participants, by kind."))
	check(err)
	s.Connections, err = meter.Int64UpDownCounter("rooms_connections", metric.WithDescription("Open connections, by kind."))
	check(err)
	s.appended, err = meter.Int64Counter("rooms_events_appended_total", metric.WithDescription("Durable events appended, by type and origin."))
	check(err)
	s.appendSeconds, err = meter.Float64Histogram("rooms_append_seconds", metric.WithDescription("Append latency, failures included."),
		metric.WithExplicitBucketBoundaries(appendBuckets...))
	check(err)
	s.appendErrors, err = meter.Int64Counter("rooms_append_errors_total", metric.WithDescription("Appends that failed on the database."))
	check(err)
	s.FanoutLag, err = meter.Float64Histogram("rooms_fanout_lag_seconds", metric.WithDescription("Append to delivery on a viewer connection."),
		metric.WithExplicitBucketBoundaries(fanoutBuckets...))
	check(err)
	s.ApprovalsOldest, err = meter.Float64Gauge("rooms_approvals_oldest_pending_seconds", metric.WithDescription("Age of the oldest undecided approval."))
	check(err)
	s.DecisionSeconds, err = meter.Float64Histogram("rooms_approval_decision_seconds", metric.WithDescription("Approval request to decision."),
		metric.WithExplicitBucketBoundaries(decisionBuckets...))
	check(err)
	s.DriverChanges, err = meter.Int64Counter("rooms_driver_changes_total", metric.WithDescription("Driver token changes."))
	check(err)
	s.redactions, err = meter.Int64Counter("rooms_redactions_total", metric.WithDescription("Secrets redacted, by rule."))
	check(err)
	s.Rejected, err = meter.Int64Counter("rooms_rejected_actions_total", metric.WithDescription("Actions refused, by reason."))
	check(err)
	s.Dropped, err = meter.Int64Counter("rooms_connections_dropped_total", metric.WithDescription("Connections the broker closed, by reason."))
	check(err)
	s.VerdictPosts, err = meter.Int64Counter("rooms_verdict_posts_total", metric.WithDescription("Verdict comments, by result."))
	check(err)
	s.MCPCalls, err = meter.Int64Counter("rooms_human_mcp_calls_total", metric.WithDescription("Tool calls on the human MCP server, by tool and outcome."))
	check(err)
	s.SlackLinks, err = meter.Int64Counter("rooms_slack_links_total", metric.WithDescription("Slack self-serve link steps and refusals, by outcome."))
	check(err)
	s.GitHubLinks, err = meter.Int64Counter("rooms_github_links_total", metric.WithDescription("GitHub account link steps and refusals, by outcome."))
	check(err)
	s.ApproveFlows, err = meter.Int64Counter("rooms_approve_flows_total", metric.WithDescription("Exact-head GitHub PR approval flows, by surface and outcome."))
	check(err)
	s.SlackDecisions, err = meter.Int64Counter("rooms_slack_decisions_total",
		metric.WithDescription("Slack decisions on forge.push approvals, by the closed result code and the decision."))
	check(err)
	if s.slack, err = NewSlackProposals(meter); err != nil {
		check(fmt.Errorf("slack proposals: %w", err))
	}
	// intake_plan_total{surface,outcome,reason}: whether the planner works. A rising asked means the
	// allowlist or the evidence is weak, degraded means the route is down, and a refused plan names
	// the one reason of the closed list.
	s.intakePlans, err = meter.Int64Counter("intake_plan_total", metric.WithDescription("Plans the intake boundary produced, asked, degraded or refused."))
	check(err)
	// intake_plan_seconds{surface,outcome}: the 20 s bound is a product decision, so the buckets
	// straddle it.
	s.intakePlanSeconds, err = meter.Float64Histogram("intake_plan_seconds", metric.WithDescription("One intake_plan, its model call included."),
		metric.WithExplicitBucketBoundaries(intakeBuckets...))
	check(err)
	// intake_plan_tokens{surface,kind}: the call's cost, from the response's own usage.
	s.intakePlanTokens, err = meter.Int64Counter("intake_plan_tokens", metric.WithDescription("Tokens the planner spent, by kind."))
	check(err)
	// intake_catalogue_reads_total{outcome}: the broker's reads of the factory's catalogue; hit came
	// from its cache, miss from the factory, error is a read that failed (never cached).
	s.intakeCatalogue, err = meter.Int64Counter("intake_catalogue_reads_total", metric.WithDescription("Catalogue reads by the broker, from cache, from the factory or failed."))
	check(err)
	// intake_profile_refusals_total{surface,reason}: pins refused at intake, by the closed reason.
	s.intakePinRefusals, err = meter.Int64Counter("intake_profile_refusals_total", metric.WithDescription("Profile pins refused at intake, by reason."))
	check(err)
	// intake_profile_choices_total{surface,class,choice}: confirmed plans by what the person did
	// with the profile: kept the factory's choice, took the suggestion, or pinned another.
	s.intakeChoices, err = meter.Int64Counter("intake_profile_choices_total", metric.WithDescription("Confirmed plans by the profile chosen: factory, suggested or other."))
	check(err)
	// intent_classify_total{outcome} and intent_classify_duration_seconds: whether the classifier
	// works and how long a reply waits for it. The 5 s deadline is the top bucket's neighbour.
	s.intentClassifies, err = meter.Int64Counter("intent_classify_total",
		metric.WithDescription("Classifications the broker made of a Slack reply, by the closed outcome."))
	check(err)
	s.intentClassifySeconds, err = meter.Float64Histogram("intent_classify_duration_seconds",
		metric.WithDescription("One intent_classify, its model call included."),
		metric.WithExplicitBucketBoundaries(0.05, 0.1, 0.25, 0.5, 1, 2, 3, 5, 10))
	check(err)
	s.rolesClaimRefused, err = meter.Int64Counter("rooms_human_roles_claim_refused_total",
		metric.WithDescription("Human tokens whose roles claim gave no group, by the closed reason: missing, type or bounds."))
	check(err)
	// needs_list_total{surface,principal,outcome} -> maku_needs_list_total (MakuName's needs_ case):
	// needs/v1's adoption, per door and per caller.
	s.needsList, err = meter.Int64Counter("needs_list_total", metric.WithDescription("Needs lists served, by surface, principal and outcome."))
	check(err)
	check(s.registerNeeds())
	s.policyChanges, err = meter.Int64Counter("rooms_policy_changes_total",
		metric.WithDescription("Merge policy promotion records, by repository, class and change: a promotion requested, its pull request opened, merged or abandoned; an exception requested, approved or refused."))
	check(err)
	s.coordViews, err = meter.Int64Counter("rooms_coordination_views_total", metric.WithDescription("Coordination parent views served, by outcome."))
	check(err)
	s.knowledgeCalls, err = meter.Int64Counter("rooms_knowledge_calls_total",
		metric.WithDescription("Knowledge tool calls forwarded from :8090, by tool and outcome."))
	check(err)
	check(s.registerMCP())
	s.chatProofs, err = meter.Int64Counter("rooms_chat_proof_total",
		metric.WithDescription("Chat adapter proofs the broker verified, by provider, transport and the closed result."))
	check(err)
	s.chatActions, err = meter.Int64Counter("rooms_chat_actions_total",
		metric.WithDescription("Chat actions relayed by an adapter, by provider, action and result."))
	check(err)
	// The SLO is p99 under 25 ms: a local HMAC and a file read, inside Slack's 3 s ACK.
	s.chatVerifySeconds, err = meter.Float64Histogram("rooms_chat_verify_duration_seconds",
		metric.WithDescription("One POST /api/chat/verify, the signing secret's read included."),
		metric.WithExplicitBucketBoundaries(0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2))
	check(err)
	s.steers, err = meter.Int64Counter("rooms_steers_total",
		metric.WithDescription("Steer-now attempts, by via and outcome. No room label."))
	check(err)
	s.steerLinks, err = meter.Int64Counter("rooms_steer_links_total",
		metric.WithDescription("MCP steer link draft outcomes, by outcome (drafted, opened, sent, expired). No room label."))
	check(err)
	s.subscriptions, err = meter.Int64Counter("rooms_subscriptions_total",
		metric.WithDescription("Room and project subscription changes, by target and action."))
	check(err)
	s.teamComments, err = meter.Int64Counter("rooms_team_comments_total",
		metric.WithDescription("Team comment write attempts, by surface and closed outcome."))
	check(err)
	s.mentions, err = meter.Int64Counter("rooms_mentions_total",
		metric.WithDescription("Team comment @mentions recorded and marked read, by surface and closed outcome."))
	check(err)
	s.coordCheckouts, err = meter.Int64Counter("rooms_coordination_checkout_manifests_total",
		metric.WithDescription("Coordination checkout documents asked for, by outcome."))
	check(err)
	// Ruling AP: counted by the broker from the events bridges append, since
	// nothing dials into a sandbox to scrape a bridge.
	s.bridgeStalls, err = meter.Int64Counter("rooms_bridge_harness_stalls_total",
		metric.WithDescription("Stalls on a harness log that bridges told their rooms, by reason; each bridge's cursor held."))
	check(err)
	s.bridgeStubs, err = meter.Int64Counter("rooms_bridge_items_stubbed_total",
		metric.WithDescription("Harness items kept as a stub in their slot, by reason."))
	check(err)
	s.bridgeActiveRuns, err = meter.Int64Gauge("rooms_bridge_active_runs",
		metric.WithDescription("Live runs currently mirrored by the external bridge."))
	check(err)
	s.webhookDeliveries, err = meter.Int64Counter("rooms_webhook_deliveries_total",
		metric.WithDescription("Webhook delivery attempts, by subscriber and outcome."))
	check(err)
	s.webhookDisabled, err = meter.Int64Gauge("rooms_webhook_disabled",
		metric.WithDescription("1 while a webhook subscriber is disabled."))
	check(err)
	s.dbTLS, err = meter.Int64Gauge("rooms_db_tls",
		metric.WithDescription("1 while the database connection of a role is encrypted, 0 while it is plain."))
	check(err)
	check(s.registerRoomGauges())
	s.runInfoDropped, err = meter.Int64Counter("rooms_run_info_dropped_total",
		metric.WithDescription("Runs rooms_run_info left out: its cap was full of live runs."))
	check(err)
	check(s.registerRunInfo())
	s.learningActions, err = meter.Int64Counter("learning_actions_total",
		metric.WithDescription("Repository lesson actions taken, by repository and action."))
	check(err)
	s.learningRecalls, err = meter.Int64Counter("learning_recalls_total",
		metric.WithDescription("Repository lesson recall outcomes, by repository and outcome."))
	check(err)
	s.learningRecallOmitted, err = meter.Int64Counter("learning_recall_omitted_total",
		metric.WithDescription("Active repository lessons omitted by the recall cap, by repository."))
	check(err)
	s.skillPins, err = meter.Int64Counter("rooms_skill_pins_total",
		metric.WithDescription("Run skill pins stored, by outcome: pinned, empty or unavailable (skills for task runs)."))
	check(err)
	s.skillLoads, err = meter.Int64Counter("rooms_skill_loads_total",
		metric.WithDescription("skill_load calls, by outcome: served, stopped, unknown or error (skills for task runs)."))
	check(err)
	s.skillStopActions, err = meter.Int64Counter("rooms_skill_stop_actions_total",
		metric.WithDescription("Run skill stops and resumes, by action: stop or resume (skills for task runs)."))
	check(err)
	s.taskEvidence, err = meter.Int64Counter("rooms_task_evidence_total",
		metric.WithDescription("Task evidence posts from the factory, by kind and outcome. No repository or item label."))
	check(err)
	s.recDismissals, err = meter.Int64Counter("rooms_skill_recommendation_dismissals_total",
		metric.WithDescription("Skill recommendation dismissals, by rule. No repository, key or evidence label."))
	check(err)
	s.recPasses, err = meter.Int64Counter("rooms_skill_recommendation_passes_total",
		metric.WithDescription("Find more passes, by outcome. No repository or model text label."))
	check(err)
	s.recTokens, err = meter.Int64Counter("rooms_skill_recommendation_tokens_total",
		metric.WithDescription("Find more's model tokens, by kind: prompt or completion."))
	check(err)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("metrics: %w", err)
	}
	return s, nil
}

// registerRoomGauges exposes rooms{phase}, rooms_approvals_pending and
// rooms_last_event_timestamp_seconds{room} from what ObserveRoom last recorded.
func (s *Set) registerRoomGauges() error {
	phases, err := s.meter.Int64ObservableGauge("rooms", metric.WithDescription("Rooms, by phase."))
	if err != nil {
		return err
	}
	pending, err := s.meter.Int64ObservableGauge("rooms_approvals_pending", metric.WithDescription("Undecided approvals."))
	if err != nil {
		return err
	}
	last, err := s.meter.Float64ObservableGauge("rooms_last_event_timestamp_seconds",
		metric.WithDescription("Last durable event of each room with a Running run, in Unix seconds."))
	if err != nil {
		return err
	}
	_, err = s.meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		byPhase, total := map[string]int64{}, int64(0)
		for id, r := range s.rooms {
			byPhase[r.phase]++
			total += int64(r.pending)
			if r.running {
				o.ObserveFloat64(last, float64(r.last.UnixMilli())/1e3, metric.WithAttributes(attribute.String("room", id)))
			}
		}
		for p, n := range byPhase {
			o.ObserveInt64(phases, n, metric.WithAttributes(attribute.String("phase", p)))
		}
		o.ObserveInt64(pending, total)
		return nil
	}, phases, pending, last)
	return err
}

// registerRunInfo exposes rooms_run_info{run, model, effort} = 1 for each run RunInfo recorded
// that is still live. Each label's source: run, the AgentRun the watch holds; model, that claim's
// spec.model (runwatch.Run.Model, bounded by envelope.ValidModel), never the sandbox's; effort, the
// run's harness, through its bridge's harness_status: agent-controlled, but one of the seven
// envelope.Efforts. A run's series sits on the replica its bridge appended to, and a bridge that
// reconnects may append to another, so dashboards aggregate with max by (run, model, effort).
func (s *Set) registerRunInfo() error {
	info, err := s.meter.Int64ObservableGauge("rooms_run_info",
		metric.WithDescription("1 for each live run, labelled with its claim's model and the reasoning effort its harness reported."))
	if err != nil {
		return err
	}
	_, err = s.meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.pruneRuns()
		for run, effort := range s.runs {
			model := ""
			if s.watch != nil {
				model, _ = s.watch(run)
			}
			o.ObserveInt64(info, 1, metric.WithAttributes(attribute.String("run", run),
				attribute.String("model", model), attribute.String("effort", effort)))
		}
		return nil
	}, info)
	return err
}

// registerNeeds exposes needs_items{kind} = what the last needs list held, by kind: the inbox's
// composition, which is how a kind that no longer appears at all is seen (CD21).
func (s *Set) registerNeeds() error {
	items, err := s.meter.Int64ObservableGauge("needs_items", metric.WithDescription("Items the last needs list held, by kind."))
	if err != nil {
		return err
	}
	_, err = s.meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		for kind, n := range s.needsKinds {
			o.ObserveInt64(items, int64(n), metric.WithAttributes(attribute.String("kind", kind)))
		}
		return nil
	}, items)
	return err
}

// Needs records what the list just served is made of, by kind. The copy replaces the last list's
// wholesale, so a kind no list holds any more has no series: the gauge is the last list, not a total.
func (s *Set) Needs(kinds map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.needsKinds = maps.Clone(kinds)
}

// The closed outcomes of the coordination counters; any other value is counted as other.
var (
	coordViewOutcomes     = map[string]bool{"ok": true, "restricted": true, "not_found": true, "unverified": true}
	coordCheckoutOutcomes = map[string]bool{"served": true, "restricted": true, "not_ready": true, "unavailable": true}
	chatProviders         = map[string]bool{"slack": true, "teams": true, "matrix": true}
	chatTransports        = map[string]bool{"socket": true, "events": true}
	// chatProofResults is the spec's closed list (v5 Observability): every refusal of §3.3, the
	// scope refusal of §1.2 (not_permitted, a foreign provider or workspace, verified or claimed) and
	// the thread binding's conflict of §1.1.
	chatProofResults = map[string]bool{"ok": true, "invalid_sig": true, "stale": true, "replay": true,
		"text_hash_mismatch": true, "action_mismatch": true, "target_mismatch": true, "not_requester": true,
		"confirm_expired": true, "downgrade_refused": true, "unsigned_refused": true, "too_large": true,
		"malformed": true, "unavailable": true, "not_permitted": true, "thread_conflict": true}
	chatActionNames     = map[string]bool{"task": true, "plan": true, "split": true, "answer": true, "stop": true, "retry": true, "steer": true, "amend": true, "decide": true}
	chatActionResults   = map[string]bool{"ok": true, "refused": true, "error": true}
	chatActionProofs    = map[string]bool{"signed": true, "unsigned": true}
	steerVias           = map[string]bool{"web": true, "slack": true}
	steerOutcomes       = map[string]bool{"delivered": true, "queued": true, "refused": true}
	steerLinkOutcomes   = map[string]bool{"drafted": true, "opened": true, "sent": true, "expired": true}
	subscriptionTargets = map[string]bool{"room": true, "project": true}
	subscriptionActions = map[string]bool{"follow": true, "mute": true, "delete": true}
	teamCommentVias     = map[string]bool{"web": true, "slack": true, "cli": true}
	teamCommentOutcomes = map[string]bool{"accepted": true, "refused": true, "duplicate": true, "restricted": true}
	mentionVias         = map[string]bool{"web": true, "slack": true, "cli": true}
	mentionOutcomes     = map[string]bool{"recorded": true, "read": true}
	knowledgeToolNames  = map[string]bool{"kb_search": true, "kb_get": true}
	knowledgeOutcomes   = map[string]bool{"ok": true, "clipped": true, "refused": true, "timeout": true,
		"upstream_error": true, "bad_answer": true, "invalid_arguments": true}
	lessonStates = map[string]bool{"active": true, "proposed": true, "stopped": true, "suspended": true,
		"dormant": true, "codified": true, "dismissed": true}
	lessonActions = map[string]bool{"teach": true, "accept": true, "edit": true, "stop": true, "resume": true,
		"not_relevant": true, "dismiss": true, "codify": true, "suspend": true, "dormant": true}
	lessonRecallOutcomes = map[string]bool{"served": true, "empty": true, "skipped": true, "unavailable": true}
	skillPinOutcomes     = map[string]bool{"pinned": true, "empty": true, "unavailable": true}
	skillLoadOutcomes    = map[string]bool{"served": true, "stopped": true, "unknown": true, "error": true}
	skillStopActions     = map[string]bool{"stop": true, "resume": true}

	taskEvidenceKinds    = map[string]bool{"ci_failure": true, "changed_path": true}
	taskEvidenceOutcomes = map[string]bool{"stored": true, "refused": true}

	// recPassOutcomes are Find more's request outcomes.
	recPassOutcomes = map[string]bool{"ok": true, "empty": true, "rate_limited": true, "private": true,
		"timeout": true, "invalid": true, "unavailable": true}
	// recRules are skillrec's seven rule names, a model card's included.
	recRules = map[string]bool{"lessons_class": true, "lessons_paths": true, "lesson_recalled": true,
		"ci_check": true, "remove_unloaded": true, "remove_worse": true, "model": true}
)

// KnowledgeCall counts one knowledge tool call: kb_search or kb_get, and ok, clipped, refused,
// timeout, upstream_error, bad_answer or invalid_arguments.
func (s *Set) KnowledgeCall(ctx context.Context, tool, outcome string) {
	s.knowledgeCalls.Add(ctx, 1, metric.WithAttributes(attribute.String("tool", closed(knowledgeToolNames, tool)),
		attribute.String("outcome", closed(knowledgeOutcomes, outcome))))
}

func closed(set map[string]bool, v string) string {
	if set[v] {
		return v
	}
	return "other"
}

// PolicyChanges are rooms_policy_changes_total's change values.
func PolicyChanges() []string {
	return []string{"promotion_requested", "promotion_pr_opened", "promotion_merged", "promotion_abandoned",
		"exception_requested", "exception_approved", "exception_refused"}
}

// PolicyChange counts one promotion record. repository and class are bounded by the caller: a
// configured repository and a class its evidence named (MP18); a change off the list is not counted.
func (s *Set) PolicyChange(ctx context.Context, repository, class, change string) {
	if !slices.Contains(PolicyChanges(), change) {
		return
	}
	s.policyChanges.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", repository),
		attribute.String("class", class), attribute.String("change", change)))
}

// CoordinationView counts one coordination view served: ok (every child readable), restricted (at
// least one withheld), not_found or unverified.
func (s *Set) CoordinationView(ctx context.Context, outcome string) {
	s.coordViews.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(coordViewOutcomes, outcome))))
}

// ChatProof counts one chat request's verification, once: provider slack, teams or matrix;
// transport socket or events (the provider's configured one); result ok or the closed refusal of
// chatProofResults (invalid_sig, stale, replay, text_hash_mismatch, action_mismatch,
// target_mismatch, not_requester, confirm_expired, downgrade_refused, unsigned_refused, too_large,
// malformed, unavailable, not_permitted, thread_conflict). Anything else is counted as other.
func (s *Set) ChatProof(ctx context.Context, provider, transport, result string) {
	s.chatProofs.Add(ctx, 1, metric.WithAttributes(attribute.String("provider", closed(chatProviders, provider)),
		attribute.String("transport", closed(chatTransports, transport)), attribute.String("result", closed(chatProofResults, result))))
}

// ChatAction counts one chat action: action is task, plan, split, answer, stop, retry, steer, amend
// or decide, proof signed or unsigned (whether the broker verified the click), result ok, refused
// or error.
func (s *Set) ChatAction(ctx context.Context, provider, action, proof, result string) {
	s.chatActions.Add(ctx, 1, metric.WithAttributes(attribute.String("provider", closed(chatProviders, provider)),
		attribute.String("action", closed(chatActionNames, action)), attribute.String("proof", closed(chatActionProofs, proof)),
		attribute.String("result", closed(chatActionResults, result))))
}

// ChatVerifySeconds records one POST /api/chat/verify's duration.
func (s *Set) ChatVerifySeconds(ctx context.Context, provider string, d time.Duration) {
	s.chatVerifySeconds.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("provider", closed(chatProviders, provider))))
}

// Steer counts one steer-now attempt: via web or slack, outcome delivered, queued or refused.
// Any other value is counted as other so the label stays closed.
func (s *Set) Steer(ctx context.Context, via, outcome string) {
	s.steers.Add(ctx, 1, metric.WithAttributes(attribute.String("via", closed(steerVias, via)),
		attribute.String("outcome", closed(steerOutcomes, outcome))))
}

// SteerLink counts one MCP steer link draft outcome: drafted, opened, sent or expired.
// Any other value is counted as other so the label stays closed.
func (s *Set) SteerLink(ctx context.Context, outcome string) {
	s.steerLinks.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(steerLinkOutcomes, outcome))))
}

// Subscription counts one room or project subscription change: target is room or project,
// action is follow, mute or delete. Any other value is counted as other so labels stay closed.
func (s *Set) Subscription(ctx context.Context, target, action string) {
	s.subscriptions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("target", closed(subscriptionTargets, target)),
		attribute.String("action", closed(subscriptionActions, action))))
}

// TeamComment counts one team_comment write attempt: via is web, slack or cli, and outcome is
// accepted, refused, duplicate or restricted. Any other value is counted as other so labels stay closed.
func (s *Set) TeamComment(ctx context.Context, via, outcome string) {
	s.teamComments.Add(ctx, 1, metric.WithAttributes(
		attribute.String("via", closed(teamCommentVias, via)),
		attribute.String("outcome", closed(teamCommentOutcomes, outcome))))
}

// Mention counts @mention records or reads: via is web, slack or cli, and outcome is recorded or
// read. Non-positive count is a no-op; any other label value is counted as other so labels stay closed.
func (s *Set) Mention(ctx context.Context, via, outcome string, count int64) {
	if count <= 0 {
		return
	}
	s.mentions.Add(ctx, count, metric.WithAttributes(
		attribute.String("via", closed(mentionVias, via)),
		attribute.String("outcome", closed(mentionOutcomes, outcome))))
}

// CoordinationCheckout counts one checkout document asked for: served, restricted, not_ready or
// unavailable.
func (s *Set) CoordinationCheckout(ctx context.Context, outcome string) {
	s.coordCheckouts.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(coordCheckoutOutcomes, outcome))))
}

// NeedsList counts one needs list served: surface is the door it came through (api, tool), principal
// the caller, and outcome ok, unread, refused or error.
func (s *Set) NeedsList(ctx context.Context, surface, principal, outcome string) {
	s.needsList.Add(ctx, 1, metric.WithAttributes(attribute.String("surface", surface),
		attribute.String("principal", principal), attribute.String("outcome", outcome)))
}

// pruneRuns drops the runs the watch says are no longer live. The caller holds s.mu.
func (s *Set) pruneRuns() {
	if s.watch == nil {
		return
	}
	for run := range s.runs {
		if _, live := s.watch(run); !live {
			delete(s.runs, run)
		}
	}
}

// RunInfo records the reasoning effort a run's harness reported, the latest winning. The caller
// passes one of envelope.Efforts, never a raw payload field. At the cap, the runs no longer live
// make room; with every held run live, a new one is left out and counted.
func (s *Set) RunInfo(ctx context.Context, run, effort string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.runs[run]; !known && len(s.runs) >= maxRunInfo {
		s.pruneRuns()
		if len(s.runs) >= maxRunInfo {
			s.runInfoDropped.Add(ctx, 1)
			return
		}
	}
	s.runs[run] = effort
}

// TrackRuns installs the watch rooms_run_info reads: a run's claim model, and whether it is still
// live. A run the watch says has ended drops out at the next collection, or when the cap is full.
// Without it, a run is never dropped and has no model.
func (s *Set) TrackRuns(watch func(run string) (model string, live bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watch = watch
}

// ObserveRoom records a reconciled room: its phase, whether a run of it is
// Running, its undecided approvals and its last durable event. The last event is
// exposed for a room with a Running run whatever its phase: 30 silent minutes
// turn such a room AwaitingHuman, which is exactly when RoomStalled reads it
// (S1 review I-3). The values hold until the next successful reconcile,
// so a database outage keeps them rather than emptying the gauges (review M1).
// Only the leader reconciles, and a replica that loses the lease exits, so a
// follower never serves stale values.
func (s *Set) ObserveRoom(room, phase string, running bool, pendingApprovals int, lastEventAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rooms[room] = roomGauge{phase: phase, running: running, pending: pendingApprovals, last: lastEventAt}
}

// ForgetRoom takes a room whose CR is gone out of the gauges.
func (s *Set) ForgetRoom(room string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rooms, room)
}

// AppendTook records one append's latency, whatever its outcome.
func (s *Set) AppendTook(ctx context.Context, d time.Duration) {
	s.appendSeconds.Record(ctx, d.Seconds())
}

// IntakePlan counts one plan attempt: surface is the one it was asked on, outcome planned, asked,
// degraded, refused, or retried (a refused draft sent back to the planner once), and reason the
// closed refusal's own when it refused or retried (empty otherwise). The three labels are bounded by their callers: a plan's text, a repository and a hash never label a
// series.
func (s *Set) IntakePlan(ctx context.Context, surface, outcome, reason string) {
	attrs := []attribute.KeyValue{attribute.String("surface", surface), attribute.String("outcome", outcome)}
	if reason != "" {
		attrs = append(attrs, attribute.String("reason", reason))
	}
	s.intakePlans.Add(ctx, 1, metric.WithAttributes(attrs...))
}

// The outcomes of a catalogue read: the closed vocabulary of intake_catalogue_reads_total.
const (
	CatalogueHit   = "hit"
	CatalogueMiss  = "miss"
	CatalogueError = "error"
)

// IntakeCatalogueRead counts one read of the factory's catalogue by outcome (CatalogueHit,
// CatalogueMiss or CatalogueError); any other spelling is counted as an error, so the label stays
// closed.
func (s *Set) IntakeCatalogueRead(ctx context.Context, outcome string) {
	switch outcome {
	case CatalogueHit, CatalogueMiss, CatalogueError:
	default:
		outcome = CatalogueError
	}
	s.intakeCatalogue.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

// The choices a confirmed plan made with an issue's profile: the closed vocabulary of
// intake_profile_choices_total.
const (
	ChoiceFactory   = "factory"
	ChoiceSuggested = "suggested"
	ChoiceOther     = "other"
)

// IntakeProfileRefusal counts one pin refused at intake: surface is the plan's, reason a code of
// intake's closed profile list, bounded by the caller as IntakePlan's reason is.
func (s *Set) IntakeProfileRefusal(ctx context.Context, surface, reason string) {
	s.intakePinRefusals.Add(ctx, 1, metric.WithAttributes(attribute.String("surface", surface), attribute.String("reason", reason)))
}

// IntakeProfileChoice counts one confirmed issue by what its profile is: ChoiceFactory (no pin),
// ChoiceSuggested (the suggested profile pinned) or ChoiceOther; class is a config name the
// catalogue checked. Any other choice spelling is counted as other, so the label stays closed.
func (s *Set) IntakeProfileChoice(ctx context.Context, surface, class, choice string) {
	switch choice {
	case ChoiceFactory, ChoiceSuggested, ChoiceOther:
	default:
		choice = ChoiceOther
	}
	s.intakeChoices.Add(ctx, 1, metric.WithAttributes(attribute.String("surface", surface),
		attribute.String("class", class), attribute.String("choice", choice)))
}

// IntakePlanSeconds records one plan attempt's duration, the model call included.
func (s *Set) IntakePlanSeconds(ctx context.Context, surface, outcome string, d time.Duration) {
	s.intakePlanSeconds.Record(ctx, d.Seconds(),
		metric.WithAttributes(attribute.String("surface", surface), attribute.String("outcome", outcome)))
}

// IntakePlanTokens adds the tokens a plan's call spent, by kind (prompt, completion), from the
// response's usage. Nothing spent records nothing: a zero series would read as a call that cost
// nothing rather than as no call.
func (s *Set) IntakePlanTokens(ctx context.Context, surface, kind string, n int64) {
	if n <= 0 {
		return
	}
	s.intakePlanTokens.Add(ctx, n,
		metric.WithAttributes(attribute.String("surface", surface), attribute.String("kind", kind)))
}

// IntentClassify counts one classification: outcome is ok, low_confidence, invalid_output, timeout,
// capped or error. The reply, the person and the label never label a series.
func (s *Set) IntentClassify(ctx context.Context, outcome string) {
	s.intentClassifies.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

// HumanRolesClaimRefused counts one human token whose roles claim gave no group: reason is
// missing, type or bounds. The claim's value and the person never label a series.
func (s *Set) HumanRolesClaimRefused(ctx context.Context, reason string) {
	s.rolesClaimRefused.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

// IntentClassifySeconds records one classification's duration, the model call included.
func (s *Set) IntentClassifySeconds(ctx context.Context, d time.Duration) {
	s.intentClassifySeconds.Record(ctx, d.Seconds())
}

// SlackProposals is the Slack App's two proposal families (CD7, CD25), on whatever meter the binary
// serves: what the proposal flows did, slack_proposal_updates_total{action}, and what a filed
// proposal's thread answered, slack_thread_answers_total{question}. The instrument names carry the
// whole served name minus the maku_ prefix MakuName adds, because this exporter appends no suffix of
// its own; the exporter's renames are why the registered names are not the served ones.
//
// The App makes one with NewSlackProposals rather than building a Set: Set is the broker's, and a meter
// that carries it serves maku_rooms_approvals_pending 0 even with no room at all.
type SlackProposals struct {
	updates          metric.Int64Counter
	answers          metric.Int64Counter
	projections      metric.Int64Counter
	intents          metric.Int64Counter
	abandoned        metric.Int64Counter
	feedThreads      metric.Int64Counter
	modalSubmissions metric.Int64Counter
	projectCards     metric.Int64Counter
}

// NewSlackProposals makes both proposal families on meter.
func NewSlackProposals(meter metric.Meter) (*SlackProposals, error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	var p SlackProposals
	var err error
	if p.updates, err = meter.Int64Counter("slack_proposal_updates_total",
		metric.WithDescription("Proposal actions the Slack App took, by the closed action (CD7).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_proposal_updates_total: %w", err)
	}
	// The label is a set of questions, which is why the served name is plural even though the design's
	// prose once spelled it singular.
	if p.answers, err = meter.Int64Counter("slack_thread_answers_total",
		metric.WithDescription("Answers a proposal's thread gave, by the closed question (CD25).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_thread_answers_total: %w", err)
	}
	if p.intents, err = meter.Int64Counter("slack_intents_total",
		metric.WithDescription("Replies read by tier and intent, by the closed outcome (natural-language intents).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_intents_total: %w", err)
	}
	if p.projections, err = meter.Int64Counter("slack_coordination_projection_total",
		metric.WithDescription("Coordination deliveries, by what the thread's channel may see: full, coarse or dropped (v4).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_coordination_projection_total: %w", err)
	}
	if p.abandoned, err = meter.Int64Counter("slack_coordination_bind_abandoned_total",
		metric.WithDescription("Coordination parents whose room could not be bound to their Slack thread within the budget.")); err != nil {
		return nil, fmt.Errorf("metrics: slack_coordination_bind_abandoned_total: %w", err)
	}
	if p.feedThreads, err = meter.Int64Counter("slack_feed_threads_total",
		metric.WithDescription("Universal repository channel feed thread operations, by feedMode and closed outcome (D8).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_feed_threads_total: %w", err)
	}
	if p.modalSubmissions, err = meter.Int64Counter("slack_modal_submissions_total",
		metric.WithDescription("Native Slack modal submissions handled, by closed action and outcome (D10).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_modal_submissions_total: %w", err)
	}
	if p.projectCards, err = meter.Int64Counter("slack_project_cards_total",
		metric.WithDescription("Live Project card updates in Slack umbrella channels, by closed outcome (D11).")); err != nil {
		return nil, fmt.Errorf("metrics: slack_project_cards_total: %w", err)
	}
	return &p, nil
}

// projectionOutcome is outcome when slack_coordination_projection_total knows it, else "other".
func projectionOutcome(outcome string) string {
	switch outcome {
	case "full", "coarse", "dropped":
		return outcome
	}
	return "other"
}

// CoordinationProjection counts one coordination delivery by its channel's projection.
func (p *SlackProposals) CoordinationProjection(ctx context.Context, outcome string) {
	p.projections.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", projectionOutcome(outcome))))
}

// ProposalUpdate counts one proposal action (CD7): mention, reply, confirm, cancel, repost or
// unrewritten. It refuses nothing — the six are a closed set the caller passes, and no refusal code, plan
// field, hash, repository or person's word ever labels the series.
func (p *SlackProposals) ProposalUpdate(ctx context.Context, action string) {
	p.updates.Add(ctx, 1, metric.WithAttributes(attribute.String("action", action)))
}

// ThreadAnswer counts one reply a filed proposal's thread read (CD25): its tier 0 reading, one word of
// intent.All per reply (status, needs, changes, pr, stop, retry, retry_deeper, answer, the plan and
// split decisions, steer, amend or unknown).
func (p *SlackProposals) ThreadAnswer(ctx context.Context, question string) {
	p.answers.Add(ctx, 1, metric.WithAttributes(attribute.String("question", question)))
}

// SlackIntent counts one reply read by the second tier (natural-language intents): tier is "1",
// intent one of intent.All's sixteen labels, outcome from the closed list (shadowed, refused,
// not_enabled, answered, proposed, hinted, act_off). No reply text ever labels a series.
func (p *SlackProposals) SlackIntent(ctx context.Context, tier, intent, outcome string) {
	p.intents.Add(ctx, 1, metric.WithAttributes(attribute.String("tier", tier),
		attribute.String("intent", intent), attribute.String("outcome", outcome)))
}

// ProposalUpdate counts one proposal action on the broker's set, where the families are carried so
// their names have one spelling (CD7).
func (s *Set) ProposalUpdate(ctx context.Context, action string) { s.slack.ProposalUpdate(ctx, action) }

// ThreadAnswer counts one answer of a filed proposal's thread on the broker's set (CD25).
func (s *Set) ThreadAnswer(ctx context.Context, question string) { s.slack.ThreadAnswer(ctx, question) }

// Appended counts a new durable event and the redaction rules it matched.
func (s *Set) Appended(ctx context.Context, typ, origin string, rules []string) {
	s.appended.Add(ctx, 1, metric.WithAttributes(attribute.String("type", typ), attribute.String("origin", origin)))
	for _, r := range rules {
		s.redactions.Add(ctx, 1, metric.WithAttributes(attribute.String("rule", r)))
	}
}

// AppendFailed counts an append the database failed.
func (s *Set) AppendFailed(ctx context.Context) { s.appendErrors.Add(ctx, 1) }

// BridgeStalled counts a stall a bridge told its room; reason is one of a fixed set.
func (s *Set) BridgeStalled(ctx context.Context, reason string) {
	s.bridgeStalls.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

// BridgeStubbed counts a harness item stored as a stub; reason is one of a fixed set.
func (s *Set) BridgeStubbed(ctx context.Context, reason string) {
	s.bridgeStubs.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

// WatchFanout exposes rooms_fanout_listener_up from up (fanout.Hub.Healthy): 1
// while the hub LISTENs. It never gates readiness: while it is 0 the hub polls
// every second, so viewers are still served (review M3).
func (s *Set) WatchFanout(up func() bool) error {
	_, err := s.meter.Int64ObservableGauge("rooms_fanout_listener_up",
		metric.WithDescription("1 while the fan-out hub LISTENs; 0 while it polls every second instead."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			var v int64
			if up() {
				v = 1
			}
			o.Observe(v)
			return nil
		}))
	if err != nil {
		return fmt.Errorf("metrics: rooms_fanout_listener_up: %w", err)
	}
	return nil
}

// WatchJWKS exposes rooms_authn_jwks_last_refresh_timestamp_seconds{issuer}: when
// each issuer's keys were last fetched. Held keys stop verifying 24 h after it
// (Ruling AF), so an alert well before that catches an unreachable issuer. An
// issuer never fetched has no series.
func (s *Set) WatchJWKS(lastRefresh map[string]func() time.Time) error {
	_, err := s.meter.Float64ObservableGauge("rooms_authn_jwks_last_refresh_timestamp_seconds",
		metric.WithDescription("When each token issuer's JWKS was last fetched, in Unix seconds."),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			for issuer, at := range lastRefresh {
				if t := at(); !t.IsZero() {
					o.Observe(float64(t.UnixMilli())/1e3, metric.WithAttributes(attribute.String("issuer", issuer)))
				}
			}
			return nil
		}))
	if err != nil {
		return fmt.Errorf("metrics: rooms_authn_jwks_last_refresh_timestamp_seconds: %w", err)
	}
	return nil
}

// WebhookDelivery counts one delivery attempt: delivered, retried, failed, no_key, unresolved or
// mismatch. subscriber is a configured name, so the label stays bounded. unresolved is a closed
// room whose repository nothing names: its events moved past, undelivered. mismatch is a room
// whose log and Room name different repositories: held, counted once.
func (s *Set) WebhookDelivery(ctx context.Context, subscriber, outcome string) {
	s.webhookDeliveries.Add(ctx, 1, metric.WithAttributes(attribute.String("subscriber", subscriber),
		attribute.String("outcome", outcome)))
}

// DBTLS sets rooms_db_tls for the database role the binary connected as (store.Check): a plain
// connection is reported, not refused, since the demo's in-cluster hop is plain.
func (s *Set) DBTLS(role string, tls bool) {
	var v int64
	if tls {
		v = 1
	}
	s.dbTLS.Record(context.Background(), v, metric.WithAttributes(attribute.String("role", role)))
}

// WebhookDisabled sets the subscriber's disabled gauge (RoomWebhookDisabled reads it).
func (s *Set) WebhookDisabled(ctx context.Context, subscriber string, disabled bool) {
	var v int64
	if disabled {
		v = 1
	}
	s.webhookDisabled.Record(ctx, v, metric.WithAttributes(attribute.String("subscriber", subscriber)))
}

// CoordinationBindAbandoned counts one coordination parent the Slack App gave up binding to its thread
// (slack_coordination_bind_abandoned_total).
func (p *SlackProposals) CoordinationBindAbandoned(ctx context.Context) { p.abandoned.Add(ctx, 1) }

func feedModeLabel(mode string) string {
	switch mode {
	case "all", "quiet":
		return mode
	}
	return "other"
}

func feedOutcomeLabel(outcome string) string {
	switch outcome {
	case "opened", "updated", "restricted", "error":
		return outcome
	}
	return "other"
}

// FeedThread counts one universal repository channel feed thread operation under
// maku_slack_feed_threads_total{mode, outcome} (D8).
func (p *SlackProposals) FeedThread(ctx context.Context, mode, outcome string) {
	p.feedThreads.Add(ctx, 1, metric.WithAttributes(
		attribute.String("mode", feedModeLabel(mode)),
		attribute.String("outcome", feedOutcomeLabel(outcome)),
	))
}

func modalActionLabel(action string) string {
	switch action {
	case "answer", "plan_revise", "queue":
		return action
	}
	return "other"
}

func modalOutcomeLabel(outcome string) string {
	switch outcome {
	case "ok", "refused", "error":
		return outcome
	}
	return "other"
}

// ModalSubmission counts one native Slack modal submission under
// maku_slack_modal_submissions_total{action, outcome} (D10).
func (p *SlackProposals) ModalSubmission(ctx context.Context, action, outcome string) {
	p.modalSubmissions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("action", modalActionLabel(action)),
		attribute.String("outcome", modalOutcomeLabel(outcome)),
	))
}

func projectCardOutcomeLabel(outcome string) string {
	switch outcome {
	case "opened", "updated", "restricted", "error":
		return outcome
	}
	return "other"
}

// ProjectCard counts one live Project card update in Slack under
// maku_slack_project_cards_total{outcome} (D11).
func (p *SlackProposals) ProjectCard(ctx context.Context, outcome string) {
	p.projectCards.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", projectCardOutcomeLabel(outcome)),
	))
}

// LessonCount is one repository and state observation for learning_lessons.
type LessonCount struct {
	Repository string
	State      string
	Count      int64
}

// WatchLessons exposes learning_lessons{repository, state} (served as maku_learning_lessons)
// from counts, which is queried at each scrape.
func (s *Set) WatchLessons(counts func(context.Context) ([]LessonCount, error)) error {
	gauge, err := s.meter.Int64ObservableGauge("learning_lessons",
		metric.WithDescription("Repository lessons, by repository and state."))
	if err != nil {
		return fmt.Errorf("metrics: learning_lessons: %w", err)
	}
	_, err = s.meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		if counts == nil {
			return nil
		}
		rows, err := counts(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			o.ObserveInt64(gauge, row.Count, metric.WithAttributes(
				attribute.String("repository", strings.ToLower(row.Repository)),
				attribute.String("state", closed(lessonStates, row.State)),
			))
		}
		return nil
	}, gauge)
	if err != nil {
		return fmt.Errorf("metrics: learning_lessons callback: %w", err)
	}
	return nil
}

// LearningAction counts one typed lesson action on repository.
func (s *Set) LearningAction(ctx context.Context, repository, action string) {
	s.learningActions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", strings.ToLower(repository)),
		attribute.String("action", closed(lessonActions, action)),
	))
}

// SkillPin counts one run's pin as the broker stored it. No skill or repository label.
func (s *Set) SkillPin(ctx context.Context, outcome string) {
	s.skillPins.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(skillPinOutcomes, outcome))))
}

// SkillLoad counts one skill_load call. No skill or repository label.
func (s *Set) SkillLoad(ctx context.Context, outcome string) {
	s.skillLoads.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(skillLoadOutcomes, outcome))))
}

// SkillStopAction counts one stop or resume of a run skill. No skill or repository label.
func (s *Set) SkillStopAction(ctx context.Context, action string) {
	s.skillStopActions.Add(ctx, 1, metric.WithAttributes(attribute.String("action", closed(skillStopActions, action))))
}

// LearningRecall counts one recall outcome (served, empty, skipped, or unavailable) and any
// active lessons omitted by the recall cap for repository.
func (s *Set) LearningRecall(ctx context.Context, repository, outcome string, omitted int) {
	repo := strings.ToLower(repository)
	s.learningRecalls.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", repo),
		attribute.String("outcome", closed(lessonRecallOutcomes, outcome)),
	))
	if omitted > 0 {
		s.learningRecallOmitted.Add(ctx, int64(omitted), metric.WithAttributes(
			attribute.String("repository", repo),
		))
	}
}

// RecommendationDismissal counts one maintainer's dismissal of a skill recommendation, by its rule.
// No repository, key or evidence label.
func (s *Set) RecommendationDismissal(ctx context.Context, rule string) {
	s.recDismissals.Add(ctx, 1, metric.WithAttributes(attribute.String("rule", closed(recRules, rule))))
}

// RecommendationPass counts one Find more request by its outcome, the closed set recPassOutcomes.
// No repository label.
func (s *Set) RecommendationPass(ctx context.Context, outcome string) {
	s.recPasses.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", closed(recPassOutcomes, outcome))))
}

// RecommendationTokens adds one Find more call's prompt and completion tokens.
func (s *Set) RecommendationTokens(ctx context.Context, prompt, completion int) {
	if prompt > 0 {
		s.recTokens.Add(ctx, int64(prompt), metric.WithAttributes(attribute.String("kind", "prompt")))
	}
	if completion > 0 {
		s.recTokens.Add(ctx, int64(completion), metric.WithAttributes(attribute.String("kind", "completion")))
	}
}

// TaskEvidence counts one task evidence post by kind and outcome. No repository or item label.
func (s *Set) TaskEvidence(ctx context.Context, kind, outcome string) {
	s.taskEvidence.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", closed(taskEvidenceKinds, kind)),
		attribute.String("outcome", closed(taskEvidenceOutcomes, outcome))))
}
