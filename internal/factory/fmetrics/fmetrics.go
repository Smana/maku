// SPDX-License-Identifier: Apache-2.0

// Package fmetrics is every §7 metric of agent-factory, as OpenTelemetry instruments on the meter
// internal/metrics exports (ruling SE): the names start agent_factory_ and are exposed exactly as
// written. Each is registered now, so later phases only record. The task and kill-switch gauges
// are read from the cache at scrape time, by the leader only: two replicas would double them.
package fmetrics

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/grant"
	"github.com/Smana/maku/internal/factory/killswitch"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/harness"
	"github.com/Smana/maku/internal/webhook"
)

const scope = "github.com/Smana/maku/internal/factory"

// collectTimeout bounds the cache reads of one scrape.
const collectTimeout = 5 * time.Second

// other replaces a label value outside its vocabulary: label values stay bounded (AGENTS.md).
const other = "other"

// The closed vocabularies of the labels callers could otherwise fill with anything. The others
// (tier, template, source, class, classifier, principal) come from the Task CRD's enums or the
// factory's config.
func outcomes() []string {
	return []string{"auto_merged", "approved_merged", "human_merged", "by_hand_merged", "bypass_merged", "agent_merged",
		"closed", "reverted", "follow_up"}
}
func taskOutcomes() []string {
	return []string{"accepted", "merged_human", "no_op", "closed", "stopped", "rejected", "reverted", "failed"}
}
func interventions() []string {
	return []string{"stop", "retry", "request_changes", "steer", "takeover", "approve", "split", "needs_author", "human_commit", "escalated", "plan_skip"}
}
func revocations() []string {
	return []string{"budget-run", "budget-task", "budget-principal", "budget-fleet", "manual",
		"budget-task-shadow", "budget-principal-shadow", "budget-person", "budget-upkeep"}
}
func revocationLimits() []string {
	return []string{"run-usd", "run-tokens", "task-usd", "task-tokens", "gateway-ceiling", "fleet", "principal-day", "upkeep-day"}
}
func budgetFallbacks() []string { return []string{"unpriced", "untyped"} }
func budgetScopes() []string    { return []string{"run", "task"} }
func tiers() []string           { return []string{"light", "standard", "frontier"} }
func cohorts() []string         { return []string{"labeled", "control", "treatment", "rescue", "none"} }
func harnesses() []string       { return harness.Names() }
func intakeSources() []string {
	return []string{"issue", "runlore", "schedule", "routine", "api", "adopt"}
}
func resumeReasons() []string  { return []string{"Disrupted", "PodLost", "SandboxUnavailable"} }
func overlapSources() []string { return []string{"tasks", "runs", "rooms", "github"} }
func overlapClassifications() []string {
	return []string{v1alpha1.OverlapActiveDuplicate, v1alpha1.OverlapCompletedDuplicate, v1alpha1.OverlapPriorAttempt,
		v1alpha1.OverlapPartialOverlap, v1alpha1.OverlapUnverifiedOverlap, v1alpha1.OverlapNoMatch}
}
func roomCapReasons() []string { return []string{"human_driver", "facts_due", "drill_unscored"} }
func admissionReasons() []string {
	return []string{"repository_differs_from_the_room", "repository_differs_from_the_branch", "repository_permission", "repository_not_owned",
		"private_code_unacknowledged", "person_budget_exhausted"}
}

const maxRoutinesPerRepo = 16

var routineRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)

// routineSuggestionKinds are the checks that can suggest a routine (config.Probe…).
func routineSuggestionKinds() []string {
	return []string{"renovate-red", "issues", "dead-links"}
}

func routineSkipReasons() []string {
	return []string{
		"kill_switch", "not_owned", "disabled", "paused_manual", "breaker_paused",
		"open_cap", "cooldown", "upkeep_budget", "probe_empty", "probe_refused",
		"prompt_invalid", "skill_missing", "skill_invalid", "monitor_owns",
	}
}

func routineTriggers() []string {
	return []string{"cron", "manual", "default_branch_red", "runlore"}
}

func routinePromptReadOutcomes() []string {
	return []string{"repo", "default", "invalid", "skill_missing", "skill_invalid", "error"}
}

func routineConfigWriteOutcomes() []string {
	return []string{"ok", "defined_twice", "over_routine", "missing_ref", "invalid", "forbidden", "error"}
}

func prEvidenceSyncOutcomes() []string {
	return []string{"posted", "updated", "unchanged", "stale", "error"}
}

func approvalReuseRules() []string {
	return []string{"same_files", "ci_fix", "none"}
}

func approvalReuseOutcomes() []string {
	return []string{"reused", "same_files", "ci_fix_paths", "max_lines", "max_pushes", "guarded_path", "not_descendant", "unreadable"}
}

// runRE bounds the run label to a C2 run id: the gauge holds only the runs the meter has not
// reported yet, so its cardinality is the live runs' times the models that served them.
var runRE = regexp.MustCompile(`^[a-z2-7]{8}$`)

// modelRE bounds the model label to a backend's pinned model name, as meter.prices keys it (config's
// modelRE): glm-5.3, deepseek/deepseek-chat, Qwen/Qwen3-Coder.
var modelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$`)

// principalRE is a ledger key's shape (spend per identity SI5): a sponsored or system principal, a
// person's lowercased GitHub login (v1alpha1.Person), or an API caller's subject with no GitHub
// link. Its values are the people who may start runs and the principals in the config.
var principalRE = regexp.MustCompile(`^(system:[a-z0-9][a-z0-9-]{0,62}|github:[a-z0-9][a-z0-9-]{0,38}|human:[A-Za-z0-9][A-Za-z0-9_-]{0,63})$`)

func charges() []string     { return []string{runs.KindTask, runs.KindRoom} }
func humanPhases() []string { return []string{v1alpha1.PhaseAwaitingHuman, v1alpha1.PhaseEscalated} }

// apiOutcomes are POST /v1/tasks's outcomes (F4): admitted, routine (an on: runlore routine took
// the finding), or a refusal's code. Anything else is recorded as other, so the label stays bounded.
func apiOutcomes() []string {
	return []string{"admitted", "routine", "kill_switch", "bad_json", "idempotency_key_required", "bad_data_class", "bad_ref",
		"repository_not_allowed", "repository_not_owned", "private_code_unacknowledged", "meter_unpriced", "max_cost_required", "max_cost_over_principal",
		"max_cost_over_class", "not_linked", "link_unverified", "access_unverified", "not_a_maintainer", "invalid_draft", "bad_text", "tasks_unavailable",
		"principal_task_cap", "daily_task_cap", "ledger_unavailable", "principal_budget_exhausted", "person_budget_exhausted", "intake_failed", "duplicate", "idempotency_conflict"}
}

// costRoles are run_cost_usd's role values (harness roles HR6): the four AgentRun roles, and scoper.
func costRoles() []string { return []string{"implementer", "reviewer", "tester", "triager", "scoper"} }

func stageNames() []string {
	return []string{"ask", "plan", "tests", "implement", "search", "judge", "review", "split", "step_up"}
}

func stageEffects() []string {
	return []string{
		"not_needed", "asked_answered", "asked_assumed",
		"ready", "asked", "answer_changed_scope", "failed_open", "no_plan", "skipped",
		"proposed_accepted", "proposed_declined", "not_proposed",
		"contract_held", "contract_disputed", "not_testable", "contract_refused",
		"changes_committed", "changes_ignored", "approve_agreed", "approve_overruled", "no_verdict",
		"met_merged", "met_not_merged", "not_yet_merged", "not_yet_not_merged", "impossible_merged", "impossible_not_merged",
		"finished", "escalated", "offered_taken", "offered_left",
	}
}

func workflowChoices() []string { return []string{"kept", "overridden", "stepped_up"} }
func stepUpTriggers() []string {
	return []string{"budget-run", "budget-task", "stalled", "not_met", "review_rounds_exhausted", "ci_red", "manual"}
}
func stepUpModes() []string { return []string{"auto", "manual", "offered"} }

// handOffReasons is the closed vocabulary of a hand-off's or an escalation's reason (AM9): every
// reason narrate has prose for (the gate's refusals, the ends and the stops), the event reasons
// the broker already bounds, the meter's revocations, and the run ends only the reconciler names:
// a lost or unresumable run, the pod the AgentRun read, and a run's terminal phase lowered.
var handOffReasons = sync.OnceValue(func() []string {
	out := slices.Concat(narrate.Reasons(), webhook.Reasons(), revocations(),
		[]string{runs.ReasonDisrupted, runs.ReasonPodLost, runs.ReasonPodFailed, runs.ReasonSandboxUnavailable, "run_lost", "resumes_exhausted",
			"succeeded", "failed", "budgetexhausted", "revoked"})
	slices.Sort(out)
	return slices.Compact(out)
})

// handOffReason is reason when the vocabulary holds it, "" for none, else other. A run revoked
// by hand with free text in its revoked annotation arrives as that text, which nothing here tells
// apart from any other free text: it reads other.
func handOffReason(reason string) string {
	if reason == "" {
		return ""
	}
	return oneOf(reason, handOffReasons())
}

func oneOf(v string, set []string) string {
	if slices.Contains(set, v) {
		return v
	}
	return other
}

// Bucket bounds sit on the thresholds that matter: SC-1's 30-minute p50 to a PR, and the tier
// budgets (0.6, 3 and 8 M tokens per task).
// outputBuckets sit on AC7's 2 s p95, and the applier's 2 s poll that bounds it from below.
var outputBuckets = []float64{0.5, 1, 2, 3, 5, 10, 30, 60, 300}

// approvalWaitBuckets span a maintainer's answer, from a minute to the 7-day cap on approvalTTL.
var approvalWaitBuckets = []float64{60, 300, 900, 3600, 4 * 3600, 12 * 3600, 24 * 3600, 3 * 24 * 3600, 7 * 24 * 3600}

// approvalDecisions are how a digest-bound approval closes (store approvals).
var approvalDecisions = []string{"approved", "denied", "expired", "superseded"}

var (
	timeToPRBuckets   = []float64{60, 300, 600, 900, 1800, 3600, 7200}
	taskTokensBuckets = []float64{50_000, 100_000, 200_000, 400_000, 600_000, 1_000_000, 2_000_000, 3_000_000, 5_000_000, 8_000_000, 12_000_000}
	// The default USD run caps (0.51, 2.55, 6.80) and the v2 cohort's $0.58–0.76 runs.
	runCostBuckets = []float64{0.1, 0.25, 0.51, 0.75, 1, 1.5, 2, 2.55, 3.5, 5, 6.8, 10}
	// AM9: 5 m, 15 m, 1 h, 4 h, 1 d, 3 d, 7 d.
	handoffToMergeBuckets = []float64{300, 900, 3600, 14400, 86400, 259200, 604800}
	// CP1: from a minute to four hours: the wait between two runs of a task.
	runWaitBuckets = []float64{30, 60, 120, 300, 600, 1800, 3600, 14400}
	// CD23: the settle window itself (2.5 m at the default meter poll), then a slow meter, a slow
	// post, and the 15-minute retention bound past which no settled cost is readable any more.
	spendFinalBuckets = []float64{60, 150, 300, 600, 900, 1800, 3600}
	// Overlap retrieval ranges from a local exact match to candidate reads and scoped review.
	// skillScanBuckets sit under and on the scan Job's 3-minute ceiling (skills design D46).
	skillScanBuckets         = []float64{5, 15, 30, 60, 120, 180}
	overlapEvaluationBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60}
	// WR5: actual task USD over the workflow card's shown ceiling.
	ceilingUseRatioBuckets = []float64{0.05, 0.1, 0.2, 0.35, 0.5, 0.75, 1, 1.25, 1.5}
)

// Set is the factory's instruments. Record through its methods, which fix each label set.
type Set struct {
	hardeningShadow        metric.Int64Counter
	hardeningOutput        metric.Float64Histogram
	hardeningApproval      metric.Float64Histogram
	hardeningUntraced      metric.Int64Counter
	hardeningDrillLast     metric.Int64Gauge
	hardeningReady         metric.Int64Gauge
	hardeningMissing       metric.Int64Gauge
	hardeningT5            metric.Int64Counter
	sandboxPermission      metric.Int64Gauge
	mergeGateRequired      metric.Int64Gauge
	privateCode            repoGauge
	appPermissionMissing   metric.Int64Gauge
	mergeGateUnread        metric.Int64Counter
	timeToPR               metric.Float64Histogram
	prOutcomes             metric.Int64Counter
	monitorVerdicts        metric.Int64Counter
	recoveredVerdicts      metric.Int64Counter
	monitorVerifications   metric.Int64Counter
	taskTokens             metric.Int64Histogram
	budgetCap              metric.Float64Gauge
	budgetRemaining        metric.Float64Gauge
	budgetSpent            metric.Float64Gauge
	interventions          metric.Int64Counter
	classMismatch          metric.Int64Counter
	mergeDecisions         metric.Int64Counter
	approvalReuses         metric.Int64Counter
	policyConsidered       metric.Int64Counter
	tierFit                metric.Int64Counter
	intakeErrors           metric.Int64Counter
	configWireErrors       metric.Int64Counter
	eventsTruncated        metric.Int64Counter
	revocations            metric.Int64Counter
	githubUp               metric.Int64Gauge
	traceAbandoned         metric.Int64Counter
	resumes                metric.Int64Counter
	modelRefused           metric.Int64Counter
	runTokenMints          metric.Int64Counter
	runTokenRevokes        metric.Int64Counter
	runTokenRefusals       metric.Int64Counter
	credProviderRequests   metric.Int64Counter
	capabilityActions      metric.Int64Counter
	capabilityOperations   metric.Int64Counter
	steeringReads          metric.Int64Counter
	skillRequests          metric.Int64Counter
	projects               metric.Int64Gauge
	projectSyncs           metric.Int64Counter
	prEvidenceSyncs        metric.Int64Counter
	skillReads             metric.Int64Counter
	skillScans             metric.Int64Counter
	skillScanDuration      metric.Float64Histogram
	scoperRuns             metric.Int64Counter
	overlapEvaluations     metric.Int64Counter
	overlapScoperRuns      metric.Int64Counter
	overlapEvaluation      metric.Float64Histogram
	profileRecs            metric.Int64Counter
	profilePins            metric.Int64Counter
	profileAgreement       metric.Int64Counter
	classRequiresAgreement metric.Int64Counter
	taskOutcomes           metric.Int64Counter
	taskUSD                metric.Float64Counter
	stageCost              metric.Float64Histogram
	stageEffects           metric.Int64Counter
	workflowChoices        metric.Int64Counter
	ceilingUseRatio        metric.Float64Histogram
	stepUps                metric.Int64Counter
	splits                 metric.Int64Counter
	splitChildren          metric.Int64Counter
	revisionDeferred       metric.Int64Counter
	scopeBounces           metric.Int64Counter
	loopRuns               metric.Int64Counter
	contracts              metric.Int64Counter
	noHoldout              metric.Int64Gauge
	classPaused            metric.Int64Gauge
	roomsCapped            metric.Int64Counter
	taskSpendFinal         metric.Float64Histogram
	usageErrors            metric.Int64Counter
	meterSuccess           metric.Int64Gauge
	overshoot              metric.Int64Counter
	runCost                metric.Float64Histogram
	runBudgetUSD           metric.Float64Gauge
	budgetFallbacks        metric.Int64Counter
	owned                  repoGauge
	policyLoadErrors       metric.Int64Counter
	policyDivergence       repoGauge
	policyDemoted          metric.Int64Gauge
	policyShadowTally      metric.Int64Gauge
	policyPromotionETA     metric.Int64Gauge
	policyDual             metric.Int64Counter
	grantsActive           metric.Int64Gauge
	evidenceAge            metric.Float64Gauge
	grantEvents            metric.Int64Counter
	policyChanges          metric.Int64Counter
	policyPromotions       metric.Int64Counter
	refusals               metric.Int64Counter
	unpricedModels         metric.Int64Counter
	excludesCache          metric.Int64Counter
	modelCost              metric.Float64Counter
	charged                metric.Float64Counter
	prsOpened              metric.Int64Counter
	humanWait              metric.Float64Counter
	runWait                metric.Float64Histogram
	handoffToMerge         metric.Float64Histogram
	maxCost                metric.Float64Counter
	apiIntake              metric.Int64Counter
	// agent_factory_human_roles_claim_refused_total{reason}: the broker's twin (v4 D8).
	rolesClaimRefused  metric.Int64Counter
	routineRuns        metric.Int64Counter
	routineSkips       metric.Int64Counter
	routineSuggested   metric.Int64Counter
	routinePromptReads metric.Int64Counter
	unservedReplies    metric.Int64Counter
	configChecks       metric.Int64Counter
	configFallbacks    metric.Int64Counter
	routineConfigWrite metric.Int64Counter
	routineUSD         metric.Float64Counter
	coord              coordination
	timings            timingsInstruments
	sizeLane           sizeLaneInstruments

	spendMu sync.Mutex
	spend   map[string]map[string]float64 // the meter's last live spend, run then model
	settled map[string]float64            // the meter's last ledger totals, by run
	live    []runs.Run                    // the meter's last charge info: the runs live or ended within endSettle

	// repos is the config's repository list, the repository label's only values (v2 D10).
	mu       sync.RWMutex
	repos    []string
	routines map[string][]string // lowercased repository -> bounded routine names (<= maxRoutinesPerRepo)
	// sponsors maps each sponsored principal to its sponsor (SI9), set from the config at start.
	sponsors map[string]string
	// perPerson: a task's payer is its person (budgets.perPerson.enabled), else the fleet.
	perPerson bool

	routineMu        sync.Mutex
	routinePaused    map[[2]string]int64
	routineMergeRate map[[2]string]float64

	// allowance is what GitHub's last answer left of an installation's allowance, and the whole of it, by the
	// lowercased owner and what GitHub limits (GitHubAllowance).
	allowanceMu sync.Mutex
	allowance   map[[2]string][2]int64

	configInvalidMu sync.Mutex
	configInvalid   map[[2]string]int64

	// missing are the readiness facts at 1, by repository (HardeningReady).
	missingMu sync.Mutex
	missing   map[string]map[string]bool
	// permissions are the sandbox permission gauge's pairs at 1, by repository (SandboxPermissions).
	permMu      sync.Mutex
	permissions map[string]map[[3]string]bool
}

// ChargePeople sets whether tasks pay as their person, per-person caps being on: the tasks
// gauge's principal (spend per identity SI1).
func (s *Set) ChargePeople(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.perPerson = on
}

func (s *Set) taskPayer(t *v1alpha1.Task) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return runs.TaskPayer(t, s.perPerson)
}

type principalKey struct{}

// WithPrincipal names the payer the series recorded under ctx belong to (spend per identity SI4):
// the reconciler binds its task's, the API its requester's, the meter and the sweep a run's.
// Recorded without one, a series reads other.
func WithPrincipal(ctx context.Context, principal string) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// PrincipalOf is the payer ctx binds, "" when none: for a consumer's test double.
func PrincipalOf(ctx context.Context) string {
	p, _ := ctx.Value(principalKey{}).(string)
	return p
}

func boundPrincipal(p string) string {
	if !principalRE.MatchString(p) {
		return other
	}
	return p
}

func principalOf(ctx context.Context) attribute.KeyValue {
	return attribute.String("principal", boundPrincipal(PrincipalOf(ctx)))
}

// Sponsors sets each sponsored principal's sponsor (SI9), from the config at start.
func (s *Set) Sponsors(by map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sponsors = maps.Clone(by)
}

// MaxCost adds an admitted request's ceiling to its principal's total (SI9).
func (s *Set) MaxCost(ctx context.Context, microUSD int64) {
	s.maxCost.Add(ctx, float64(microUSD)/1e6, metric.WithAttributes(principalOf(ctx)))
}

// HumanRolesClaimRefused counts one human token whose roles claim gave no group: reason is missing,
// type or bounds (authn.RolesClaim*). Nil-safe; the claim's value and the person never label a series.
func (s *Set) HumanRolesClaimRefused(ctx context.Context, reason string) {
	if s == nil {
		return
	}
	s.rolesClaimRefused.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", oneOf(reason, []string{"missing", "type", "bounds"}))))
}

// APIIntake counts one POST /v1/tasks by its principal and outcome.
func (s *Set) APIIntake(ctx context.Context, outcome string) {
	s.apiIntake.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", oneOf(outcome, apiOutcomes())), principalOf(ctx)))
}

// ListRepositories sets the values the repository label may take: the config's list, at most
// config.MaxRepositories. Anything else is recorded as other.
func (s *Set) ListRepositories(names ...string) {
	s.mu.Lock()
	s.repos = slices.Clone(names)
	s.mu.Unlock()
	s.pruneAllowance()
}

// repository is name as the list spells it, other when the list does not hold it.
func (s *Set) repository(name string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if i := slices.IndexFunc(s.repos, func(r string) bool { return strings.EqualFold(r, name) }); i >= 0 {
		return s.repos[i]
	}
	return other
}

// ownerOf is owner as the listed repositories spell it, "" when none is theirs.
func (s *Set) ownerOf(owner string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.repos {
		if o, _, _ := strings.Cut(r, "/"); strings.EqualFold(o, owner) {
			return o
		}
	}
	return ""
}

type repositoryKey struct{}

// WithRepository names the repository the series recorded under ctx belong to: the reconciler
// binds its task's, a poller its own (v2 D10). Recorded without one, a series reads other.
func WithRepository(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, repositoryKey{}, name)
}

// RepositoryFrom is the name WithRepository put on ctx, "" when none.
func RepositoryFrom(ctx context.Context) string {
	name, _ := ctx.Value(repositoryKey{}).(string)
	return name
}

func (s *Set) repoOf(ctx context.Context) attribute.KeyValue {
	return attribute.String("repository", s.repository(RepositoryFrom(ctx)))
}

// New makes the instruments on meter (nil: a no-op meter) and, when tasks is set, the leader-only
// gauges agent_factory_tasks{phase,source,predicted_class,tier} and
// agent_factory_kill_switch_engaged, read from tasks in namespace ns.
func New(meter metric.Meter, tasks client.Reader, ns string, leader func() bool) (*Set, error) {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter(scope)
	}
	s := &Set{}
	var errs []error
	check := func(err error) { errs = append(errs, err) }
	var err error
	s.hardeningShadow, err = meter.Int64Counter("agent_factory_hardening_shadow_total",
		metric.WithDescription("Agent writes the hardening shadow pass checked under audit (H1, HR3), by repository, output type, verdict (would_apply, would_refuse, would_wait), and the deciding layer and reason."))
	check(err)
	s.hardeningOutput, err = meter.Float64Histogram("agent_factory_hardening_output_seconds",
		metric.WithDescription("From a run's output_requested to the factory's answer, by repository and output type (hardening H2, AC7: p95 at most 2 s per non-push output)."),
		metric.WithExplicitBucketBoundaries(outputBuckets...))
	check(err)
	s.hardeningApproval, err = meter.Float64Histogram("agent_factory_hardening_approval_wait_seconds",
		metric.WithDescription("From a protected-path push's output_waiting to its approval closing, by repository and decision (hardening H3, HR27)."),
		metric.WithExplicitBucketBoundaries(approvalWaitBuckets...))
	check(err)
	s.hardeningUntraced, err = meter.Int64Counter("agent_factory_hardening_untraced_total",
		metric.WithDescription("Agent writes of an enforced output type that no output_applied explains (hardening H2's tracer, H2-2's gate: stays 0), by repository and output type."))
	check(err)
	s.hardeningDrillLast, err = meter.Int64Gauge("agent_factory_hardening_drill_last",
		metric.WithDescription("Unix time of the last injection drill the factory scored, by result (pass or fail) (hardening HR38): a fail newer than the last pass blocks readiness R6."))
	check(err)
	s.hardeningReady, err = meter.Int64Gauge("agent_factory_hardening_ready",
		metric.WithDescription("1 when the repository's hardening readiness (R1 to R7) held at the last report, else 0 (hardening H5, HR41). Reported only: execute's admission computes its own answer."))
	check(err)
	s.hardeningMissing, err = meter.Int64Gauge("agent_factory_hardening_missing",
		metric.WithDescription("1 for each readiness fact that did not hold at the last report, by repository and fact (R1 to R7's Missing, or error when a fact could not be read), else 0."))
	check(err)
	s.hardeningT5, err = meter.Int64Counter("agent_factory_hardening_t5_total",
		metric.WithDescription("T5 classifier calls on text outputs, refused ones included (hardening HR39, AC6), by repository, output type, result (hit, pass, unavailable) and whether the task is a drill: false positives are hits on applied outputs of non-drill tasks."))
	check(err)
	s.sandboxPermission, err = meter.Int64Gauge("agent_factory_hardening_sandbox_permission",
		metric.WithDescription("1 for each GitHub permission and access the role table grants a sandbox role or the publisher on an enforced repository, as the last fence pass read it, else 0 (hardening H2, R2 as evidence)."))
	check(err)
	s.mergeGateRequired, err = meter.Int64Gauge("agent_factory_merge_gate_required",
		metric.WithDescription("1 when the default branch's rulesets require maku/merge-gate from the App that posts it, else 0, by repository with merge.gateStatus on, as the last fence pass read it (D11)."))
	check(err)
	err = s.registerRepoGauge(meter, &s.privateCode, "agent_factory_private_code_unacknowledged",
		metric.WithDescription("1 when a served repository's code is private, internal or of unread visibility and its Repository has no spec.privateCode.acknowledged, else 0, by repository, as the last fence pass read it (v4 D3): such a repository is refused new tasks."))
	check(err)
	s.appPermissionMissing, err = meter.Int64Gauge("agent_factory_github_app_permission_missing",
		metric.WithDescription("1 for each permission an App's installation (agents or factory) lacks on a served repository, against the App's required set, under runTokens.perRun, as read when this replica became leader and never refreshed since; 0 when every served installation was read and grants it (D12)."))
	check(err)
	s.mergeGateUnread, err = meter.Int64Counter("agent_factory_merge_gate_rules_unread_total",
		metric.WithDescription("Fence passes over a repository with merge.gateStatus that could not read whether its default branch requires maku/merge-gate: agent_factory_merge_gate_required keeps its last value meanwhile (D11)."))
	check(err)
	s.timeToPR, err = meter.Float64Histogram("agent_factory_time_to_pr_seconds",
		metric.WithDescription("From intake to the PR opening (§7, SC-1)."), metric.WithExplicitBucketBoundaries(timeToPRBuckets...))
	check(err)
	s.prOutcomes, err = meter.Int64Counter("agent_factory_pr_outcomes_total",
		metric.WithDescription("PR outcomes by class: auto_merged, approved_merged, human_merged (a person merged a head a maintainer approved), by_hand_merged (a by-design by-hand path), bypass_merged (no approval of the merged head), agent_merged, closed, reverted, follow_up (§7, SC-11, AM1, D11)."))
	check(err)
	s.monitorVerdicts, err = meter.Int64Counter("agent_factory_monitor_verdicts_total",
		metric.WithDescription("Post-merge monitor verdicts (merge gate classes MC7), by class and verdict."))
	check(err)
	s.recoveredVerdicts, err = meter.Int64Counter("agent_factory_monitor_recovered_verdicts_total",
		metric.WithDescription("Verdicts read from GitHub after the window, for merges no watch finished, by class and verdict. Not in monitor_verdicts_total."))
	check(err)
	s.monitorVerifications, err = meter.Int64Counter("agent_factory_monitor_verifications_total",
		metric.WithDescription("RunLore's verdict on a merged fix, as the monitor read it (RA11), by class and verdict: resolved, persisting or none."))
	check(err)
	s.taskTokens, err = meter.Int64Histogram("agent_factory_task_tokens",
		metric.WithDescription("Tokens per finished task (§7)."), metric.WithExplicitBucketBoundaries(taskTokensBuckets...))
	check(err)
	// TC8: the day ledger's unit, USD, and nothing in tokens beside it.
	s.budgetCap, err = meter.Float64Gauge("agent_factory_budget_cap_usd",
		metric.WithDescription("The principal's daily cap in USD (§6.2), the dashboard's denominator."))
	check(err)
	s.budgetRemaining, err = meter.Float64Gauge("agent_factory_budget_remaining_usd",
		metric.WithDescription("USD left today per principal (§6.2), 0 once the day is spent."))
	check(err)
	s.budgetSpent, err = meter.Float64Gauge("agent_factory_budget_spent_usd",
		metric.WithDescription("USD spent today per principal, unclamped: how far past its cap a day ran."))
	check(err)
	s.interventions, err = meter.Int64Counter("agent_factory_human_interventions_total",
		metric.WithDescription("How dark the factory really is (§7)."))
	check(err)
	s.classMismatch, err = meter.Int64Counter("agent_factory_class_mismatch_total",
		metric.WithDescription("Predicted class versus the class policy-bot matched (§2)."))
	check(err)
	s.mergeDecisions, err = meter.Int64Counter("agent_factory_merge_decisions_total",
		metric.WithDescription("The merge gate's decisions by repository, class, verdict and reason (v2 D2, AM9); a wait is none."))
	check(err)
	s.approvalReuses, err = meter.Int64Counter("agent_factory_approval_reuses_total",
		metric.WithDescription("Deterministic approval-reuse evaluations by repository, rule (same_files, ci_fix, none) and outcome (reused or the refused rule)."))
	check(err)
	s.policyConsidered, err = meter.Int64Counter("agent_factory_policy_considered_total",
		metric.WithDescription("Each candidate policy that refused, by repository, policy and reason."))
	check(err)
	s.tierFit, err = meter.Int64Counter("agent_factory_tier_fit_total",
		metric.WithDescription("After-the-fact tier fit per classifier (§7, SC-10)."))
	check(err)
	s.intakeErrors, err = meter.Int64Counter("agent_factory_intake_errors_total",
		metric.WithDescription("Failed intake polls or requests."))
	check(err)
	s.configWireErrors, err = meter.Int64Counter("agent_factory_config_wire_errors_total",
		metric.WithDescription("Repositories a config publish listed and the factory could not wire (a GitHub connection, a merger key): not served until a publish succeeds."))
	check(err)
	s.eventsTruncated, err = meter.Int64Counter("agent_factory_label_events_truncated_total",
		metric.WithDescription("Label polls that met the forge's event cap and left the label for the next poll."))
	check(err)
	s.revocations, err = meter.Int64Counter("agent_factory_run_revocations_total",
		metric.WithDescription("Runs the factory revoked, by reason."))
	check(err)
	check(s.registerAllowance(meter))
	s.githubUp, err = meter.Int64Gauge("agent_factory_github_up",
		metric.WithDescription("1 while a GitHub call succeeded in the last 3 minutes, else 0. Readiness ignores GitHub, so this is the outage signal (FactoryGitHubUnreachable)."))
	check(err)
	s.traceAbandoned, err = meter.Int64Counter("agent_factory_trace_export_abandoned_total",
		metric.WithDescription("Task spans given up after the collector refused them for a day (ruling ST2)."))
	check(err)
	s.steeringReads, err = meter.Int64Counter("agent_factory_steering_reads_total",
		metric.WithDescription("Steering notes read at triage, by class and read: used, absent, invalid or unowned (scoper design SC4, SC12)."))
	check(err)
	s.skillRequests, err = meter.Int64Counter("agent_factory_skill_requests_total",
		metric.WithDescription("Skill requests by kind (generate, import, remove) and outcome (opened, refused); no repository or skill name (skills design)."))
	check(err)
	s.projects, err = meter.Int64Gauge("agent_factory_projects",
		metric.WithDescription("Project objects after the leader's last project pass, by state (open, closed); no project or repository label (projects design)."))
	check(err)
	s.projectSyncs, err = meter.Int64Counter("agent_factory_project_sync_total",
		metric.WithDescription("Project passes by result: ok, error, truncated (members past the bound) or refused (past the open-project bound); a failed repository listing counts one error (projects design)."))
	check(err)
	s.prEvidenceSyncs, err = meter.Int64Counter("agent_factory_pr_evidence_syncs_total",
		metric.WithDescription("Pull request Evidence comment syncs by outcome: posted, updated, unchanged, stale or error."))
	check(err)
	s.skillReads, err = meter.Int64Counter("agent_factory_skill_reads_total",
		metric.WithDescription("Run skill pins read from the default branch at run creation, by outcome: pinned, empty or unavailable (skills for task runs)."))
	check(err)
	s.skillScans, err = meter.Int64Counter("agent_factory_skill_scans_total",
		metric.WithDescription("Skill pull request heads scanned, by outcome: clean, findings, high, failed, overridden or unwired; no repository (skills design D45)."))
	check(err)
	s.skillScanDuration, err = meter.Float64Histogram("agent_factory_skill_scan_duration_seconds",
		metric.WithDescription("Time one head's skill scan took, from its first read to its verdict (skills design D46)."),
		metric.WithExplicitBucketBoundaries(skillScanBuckets...))
	check(err)
	s.scoperRuns, err = meter.Int64Counter("agent_factory_scoper_runs_total",
		metric.WithDescription("Scoper runs as they end, by class and outcome: ready, question, assumed, missing, failed, budget or budget_calls (scoper design SC11, SC12; harness roles HR2)."))
	check(err)
	s.overlapEvaluations, err = meter.Int64Counter("agent_factory_overlap_evaluations_total",
		metric.WithDescription("Outcome-overlap evaluations by bounded classification and checked source; no goal or candidate text."))
	check(err)
	s.overlapScoperRuns, err = meter.Int64Counter("agent_factory_overlap_scoper_runs_total",
		metric.WithDescription("Outcome-overlap scoper runs by their bounded classification outcome."))
	check(err)
	s.overlapEvaluation, err = meter.Float64Histogram("agent_factory_overlap_evaluation_seconds",
		metric.WithDescription("Time spent retrieving and classifying outcome-overlap candidates."),
		metric.WithExplicitBucketBoundaries(overlapEvaluationBuckets...))
	check(err)
	s.profileRecs, err = meter.Int64Counter("agent_factory_profile_recommendations_total",
		metric.WithDescription("Scoper profile recommendations on tasks offered a choice, by class, cohort, the profile recommended (none without one) and whether it was applied."))
	check(err)
	s.profilePins, err = meter.Int64Counter("agent_factory_profile_pins_total",
		metric.WithDescription("Profile pins seen at triage, by class, profile (other for a name not in config), honoured or refused, and the refusal's code (none when honoured)."))
	check(err)
	s.profileAgreement, err = meter.Int64Counter("agent_factory_profile_agreement_total",
		metric.WithDescription("Resolved tasks of a class that offers a choice, by whether the planner's suggestion and the scoper's recommendation agree (P13)."))
	check(err)
	s.classRequiresAgreement, err = meter.Int64Counter("agent_factory_class_requires_agreement_total",
		metric.WithDescription("Tasks at their first diff in a repository with class requires, by how triage's required stages compare with the diff's: agree, diff_only or text_only."))
	check(err)
	s.taskOutcomes, err = meter.Int64Counter("agent_factory_task_outcomes_total",
		metric.WithDescription("Ended tasks, by class, cohort, profile, source, the profile the scoper recommended and outcome: accepted, merged_human, no_op, closed, stopped, rejected, reverted or failed. A task without a profile reads none on the profile labels; its cohort is none."))
	check(err)
	s.taskUSD, err = meter.Float64Counter("agent_factory_task_usd_total",
		metric.WithDescription("USD of ended tasks, every attempt summed, by class, cohort, profile, source, the profile the scoper recommended and outcome. A task without a profile reads none on the profile labels; its cohort is none."))
	check(err)
	s.stageCost, err = meter.Float64Histogram("agent_factory_stage_cost_usd",
		metric.WithDescription("USD spent in one stage of an ended task, by repository, class and stage (WR5)."),
		metric.WithExplicitBucketBoundaries(runCostBuckets...))
	check(err)
	s.stageEffects, err = meter.Int64Counter("agent_factory_stage_effects_total",
		metric.WithDescription("What each stage of an ended task changed, by repository, class, stage, effect and task outcome (WR5)."))
	check(err)
	s.workflowChoices, err = meter.Int64Counter("agent_factory_workflow_choices_total",
		metric.WithDescription("Ended tasks by whether the automatic workflow choice was kept, overridden by a pin, or stepped up (WR5)."))
	check(err)
	s.ceilingUseRatio, err = meter.Float64Histogram("agent_factory_ceiling_use_ratio",
		metric.WithDescription("Ended task USD over the workflow card's shown ceiling, by repository, class and stage count (WR5)."),
		metric.WithExplicitBucketBoundaries(ceilingUseRatioBuckets...))
	check(err)
	s.stepUps, err = meter.Int64Counter("agent_factory_step_ups_total",
		metric.WithDescription("Workflow step-ups and offers on ended tasks, by repository, class, trigger, mode and outcome (WR5)."))
	check(err)
	s.scopeBounces, err = meter.Int64Counter("agent_factory_scope_bounces_total",
		metric.WithDescription("Bounced tasks leaving their wait, by class and exit: relabel, retry or expired (scoper design SC8, SC12)."))
	check(err)
	s.splits, err = meter.Int64Counter("agent_factory_splits_total",
		metric.WithDescription("Split handoffs by their outcome, counted once: approved, declined, superseded, expired or ignored (splitter design SL14)."))
	check(err)
	s.splitChildren, err = meter.Int64Counter("agent_factory_split_children_total",
		metric.WithDescription("Parts of a split, counted once when their parent ends: landed, dropped or reverted (splitter design SL14)."))
	check(err)
	// Served as maku_revision_deferred_total, the design's own family name (MakuName's revision_
	// case): the spec's table and PR 12's live proof query it as written.
	s.revisionDeferred, err = meter.Int64Counter("revision_deferred_total",
		metric.WithDescription("First runs that gave up a slot-time to a revision (CD22)."))
	check(err)
	s.resumes, err = meter.Int64Counter("agent_factory_resumes_total",
		metric.WithDescription("Runs the factory resumed on its own after their pod was disrupted or lost, by the AgentRun's reason."))
	check(err)
	s.runTokenMints, err = meter.Int64Counter("agent_factory_run_token_mints_total",
		metric.WithDescription("Installation tokens the minter asked for runs and the publisher, by role and result: ok, not_installed, permission_not_granted, scope_mismatch or error (v4 D10)."))
	check(err)
	s.runTokenRevokes, err = meter.Int64Counter("agent_factory_run_token_revokes_total",
		metric.WithDescription("Installation tokens the minter revoked, by result: ok or error (v4 D10)."))
	check(err)
	s.credProviderRequests, err = meter.Int64Counter("agent_factory_cred_provider_requests_total",
		metric.WithDescription("Substrate CredentialProvider FetchSecret requests, by format, role and result."))
	check(err)
	s.capabilityActions, err = meter.Int64Counter("agent_factory_capability_actions_total",
		metric.WithDescription("Isolated cloud capability actions, by action and outcome."))
	check(err)
	s.capabilityOperations, err = meter.Int64Counter("agent_factory_capability_operations_total",
		metric.WithDescription("Isolated cloud capability provider operations, by operation and state."))
	check(err)
	s.runTokenRefusals, err = meter.Int64Counter("agent_factory_run_token_refusals_total",
		metric.WithDescription("Runs the minter refused a token, once per run, by reason: unbound_task, unbound_api, repository_mismatch, role_unknown or role_mismatch (v4 D10, plan PR4). The run waits Pending."))
	check(err)
	s.modelRefused, err = meter.Int64Counter("agent_factory_model_refused_total",
		metric.WithDescription("Runs the model provider refused, by cause (billing, auth, quota) and role: a platform condition the task is held for, never the agent's error (#450). Alert on its increase."))
	check(err)
	s.contracts, err = meter.Int64Counter("agent_factory_contracts_total",
		metric.WithDescription("Tester runs as they end, by class and end: ready, not_testable, contract_not_red, contract_outside_tests, contract_invalid or unreported (test-first tester R23)."))
	check(err)
	s.noHoldout, err = meter.Int64Gauge("agent_factory_class_without_holdout",
		metric.WithDescription("1 for a live class that declares no holdoutChecks: refused from the next minor (test-first tester TO5)."))
	check(err)
	s.classPaused, err = meter.Int64Gauge("agent_factory_class_paused",
		metric.WithDescription("1 while the breaker holds the class paused (human path AM9)."))
	check(err)
	s.loopRuns, err = meter.Int64Counter("agent_factory_loop_runs_total",
		metric.WithDescription("Implementer runs under the loop policy, by class and how they ended: judge_impossible, stalled, not_met, finished or other (loops design L2, L3)."))
	check(err)
	s.roomsCapped, err = meter.Int64Counter("agent_factory_rooms_closed_at_cap_total",
		metric.WithDescription("Finished tasks' rooms closed a day after the end, by the wait cut short: a driver still holding the room, or facts the broker never took (#92)."))
	check(err)
	s.taskSpendFinal, err = meter.Float64Histogram("agent_factory_task_spend_final_seconds",
		metric.WithDescription("From a terminal task's last run's end to the pass that posted its final spend (CD23): inside the meter's 15-minute retention, or the figure was not claimable."),
		metric.WithExplicitBucketBoundaries(spendFinalBuckets...))
	check(err)
	// #54: the meter's health. Only the leader meters, so only the leader sets the timestamp:
	// an alert reads its max across pods.
	s.usageErrors, err = meter.Int64Counter("agent_factory_meter_usage_read_errors_total",
		metric.WithDescription("Meter ticks whose usage read failed: no run or task cap was checked on them."))
	check(err)
	s.meterSuccess, err = meter.Int64Gauge("agent_factory_meter_last_success_timestamp_seconds",
		metric.WithDescription("When the meter last read usage and settled it in the day's ledger (Unix seconds)."))
	check(err)
	s.overshoot, err = meter.Int64Counter("agent_factory_run_overshoot_tokens_total",
		metric.WithDescription("Tokens runs spent past their own cap before the meter revoked them."))
	check(err)
	s.runCost, err = meter.Float64Histogram("agent_factory_run_cost_usd",
		metric.WithDescription("A priced run's USD cost when it ended, cache reads at their own rate (OD-6)."),
		metric.WithExplicitBucketBoundaries(runCostBuckets...))
	check(err)
	s.runBudgetUSD, err = meter.Float64Gauge("agent_factory_run_budget_usd",
		metric.WithDescription("Each tier's USD run cap; absent for a tier capped in tokens."))
	check(err)
	s.budgetFallbacks, err = meter.Int64Counter("agent_factory_run_budget_fallbacks_total",
		metric.WithDescription("Runs and tasks of a USD-capped tier held to their token cap instead: an unpriced model, or a meter.query without gen_ai_token_type."))
	check(err)
	err = s.registerRepoGauge(meter, &s.owned, "agent_factory_repository_owned",
		metric.WithDescription("1 while the repository's .github/maku.yaml names this factory (v2 D7), else 0."))
	check(err)
	s.policyLoadErrors, err = meter.Int64Counter("agent_factory_policy_load_errors_total",
		metric.WithDescription("Reads of a repository's merge policy that failed: invalid, or over a guardrail."))
	check(err)
	err = s.registerRepoGauge(meter, &s.policyDivergence, "agent_factory_policy_central_divergence",
		metric.WithDescription("Classes on which a repository's merge policy differs from the central config, as last compared: 0 is equivalent. A repository not compared (never, no longer, or cut over to its own file) has no series; the value is the last comparison's."))
	check(err)
	s.policyDemoted, err = meter.Int64Gauge("agent_factory_policy_demoted",
		metric.WithDescription("1 while a cut-over repository's live merge-policy class is demoted to shadow by a relaxation, else 0, by repository and class."))
	check(err)
	s.policyShadowTally, err = meter.Int64Gauge("agent_factory_policy_shadow_tally",
		metric.WithDescription("Shadow merge-policy tally as the leader's evidence refresher last counted it, by repository, class and result (clean, changed, reverted)."))
	check(err)
	s.policyPromotionETA, err = meter.Int64Gauge("agent_factory_policy_promotion_eta_weeks",
		metric.WithDescription("Estimated weeks until a shadow merge-policy class reaches its agreed-decision minimum at the last 28 days' pace, by repository and class. Absent when pace is zero or the minimum is met."))
	check(err)
	s.policyChanges, err = meter.Int64Counter("agent_factory_policy_changes_total",
		metric.WithDescription("Structural changes of a cut-over repository's merge policy, by class: tightening, or relaxation, which runs a live class in shadow (stage 4, MP8)."))
	check(err)
	s.policyPromotions, err = meter.Int64Counter("agent_factory_policy_promotions_total",
		metric.WithDescription("Promotion pull requests the factory opened on a repository's own policy file, by outcome: opened; recognized (the merge verified, the policy served live); changed, class_changed, vetoed or merged_by_other (each leaving it in shadow); closed (unmerged); unreadable (the evidence read failed and is retried)."))
	check(err)
	s.policyDual, err = meter.Int64Counter("agent_factory_policy_dual_decisions_total",
		metric.WithDescription("Merge decisions decided again under the repository's policy (stage 3), by agreement: agree, explained (the policy differs where the comparison says), unread (the diff it needed was not read), unexplained, or no_policy. Nothing is decided on it."))
	check(err)
	s.evidenceAge, err = meter.Float64Gauge("agent_factory_policy_evidence_age_seconds",
		metric.WithDescription("Age of a repository's promotion evidence as the leader last served it (merge policy stage 6): above 600 the reads are failing and the page shows older evidence. A repository never read has no series."))
	check(err)
	s.grantsActive, err = meter.Int64Gauge("agent_factory_approval_grants_active",
		metric.WithDescription("Saved approval grants active for a repository's class as the last lookup found them (merge policy stage 5). Grant ids live in the decision record, never here."))
	check(err)
	s.grantEvents, err = meter.Int64Counter("agent_factory_approval_grant_events_total",
		metric.WithDescription("Saved approval grant lifecycle events the factory caused or a lookup recorded, by event: created, used, suspended, reconfirmed, revoked, expired, disabled, renewed."))
	check(err)
	s.refusals, err = meter.Int64Counter("agent_factory_admission_refusals_total",
		metric.WithDescription("Run requests refused on their repository: bound to another, no write on GitHub, or not this factory's."))
	check(err)
	s.unpricedModels, err = meter.Int64Counter("agent_factory_meter_unpriced_model_runs_total",
		metric.WithDescription("Runs a model served with no meter.prices row, by that model: AgentModelUnpriced (J-AC4)."))
	check(err)
	s.excludesCache, err = meter.Int64Counter("agent_factory_meter_input_excludes_cache_runs_total",
		metric.WithDescription("Runs whose input a model's gateway series reported without its cache tokens, by that model: priced as fresh input whole."))
	check(err)
	s.modelCost, err = meter.Float64Counter("agent_factory_model_cost_usd_total",
		metric.WithDescription("USD the factory's runs spent, by the model that served them, counted when each run's cost is reported."))
	check(err)
	s.charged, err = meter.Float64Counter("agent_factory_charged_usd_total",
		metric.WithDescription("USD the day ledgers charged, by the run's payer and kind, added when the write that settles it succeeds (spend per identity SI2)."))
	check(err)
	s.prsOpened, err = meter.Int64Counter("agent_factory_prs_opened_total",
		metric.WithDescription("Task pull requests opened, by the task's payer."))
	check(err)
	s.humanWait, err = meter.Float64Counter("agent_factory_human_wait_seconds_total",
		metric.WithDescription("Seconds tasks waited for a human, by the task's payer, the hand-off's reason and the task's class, added when a task leaves AwaitingHuman or Escalated (AM9)."))
	check(err)
	s.runWait, err = meter.Float64Histogram("agent_factory_run_wait_seconds",
		metric.WithDescription("Seconds from a task's previous run ending to its next run starting, by the next run's role; the first run of a task records none (cache-costs review CP1)."),
		metric.WithExplicitBucketBoundaries(runWaitBuckets...))
	check(err)
	s.handoffToMerge, err = meter.Float64Histogram("agent_factory_handoff_to_merge_seconds",
		metric.WithDescription("From the first hand-off to a human to the merge, by hand-off reason and how it merged (human path AM9)."),
		metric.WithExplicitBucketBoundaries(handoffToMergeBuckets...))
	check(err)
	s.maxCost, err = meter.Float64Counter("agent_factory_max_cost_usd_total",
		metric.WithDescription("USD of max_cost the intake api admitted, by sponsored principal (spend per identity SI9)."))
	check(err)
	s.apiIntake, err = meter.Int64Counter("agent_factory_api_intake_total",
		metric.WithDescription("POST /v1/tasks requests, by sponsored principal and outcome (factory interfaces F4)."))
	check(err)
	s.rolesClaimRefused, err = meter.Int64Counter("agent_factory_human_roles_claim_refused_total",
		metric.WithDescription("Human tokens whose roles claim gave no group, by the closed reason: missing, type or bounds."))
	check(err)
	s.routineRuns, err = meter.Int64Counter("agent_factory_routine_runs_total",
		metric.WithDescription("Ended upkeep routine tasks, by repository, routine and outcome."))
	check(err)
	s.routineSkips, err = meter.Int64Counter("agent_factory_routine_skips_total",
		metric.WithDescription("Skipped upkeep routine ticks, by repository, routine and reason."))
	check(err)
	s.routineSuggested, err = meter.Int64Counter("agent_factory_routine_suggestions_total",
		metric.WithDescription("Upkeep routines suggested to a repository's maintainers, by kind of check and result: offered, set_up or put_off."))
	check(err)
	s.routinePromptReads, err = meter.Int64Counter("agent_factory_routine_prompt_reads_total",
		metric.WithDescription("Repo-owned routine prompt and Agent Skill reads, by repository, routine and outcome."))
	check(err)
	s.routineConfigWrite, err = meter.Int64Counter("agent_factory_routine_config_writes_total",
		metric.WithDescription("UI routine configuration writes, by repository and outcome."))
	check(err)
	s.routineUSD, err = meter.Float64Counter("agent_factory_routine_usd_total",
		metric.WithDescription("USD spent by ended upkeep routine tasks, by repository, routine and outcome."))
	check(err)
	s.unservedReplies, err = meter.Int64Counter("agent_factory_unserved_replies_total",
		metric.WithDescription("Unserved-label replies posted by intake.Unserved, by outcome: replied, fence_missing, capped or error (#784)."))
	check(err)
	s.configChecks, err = meter.Int64Counter("agent_factory_config_checks_total",
		metric.WithDescription("maku/config commit statuses posted on pull requests, by outcome: success, failure or error."))
	check(err)
	s.configFallbacks, err = meter.Int64Counter("agent_factory_config_fallbacks_total",
		metric.WithDescription("Uses of a last valid default-branch repository config file after validation failure, by file: fence, merge, steering, upkeep or checks (D6)."))
	check(err)
	check(s.registerConfigInvalid(meter))
	check(s.registerRoutines(meter))
	sponsorInfo, err := meter.Int64ObservableGauge("agent_factory_principal_sponsor_info",
		metric.WithDescription("1 for each sponsored principal, labelled with the maintainer accountable for it (SI9)."))
	check(err)
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.mu.RLock()
		defer s.mu.RUnlock()
		for p, sp := range s.sponsors {
			o.ObserveInt64(sponsorInfo, 1, metric.WithAttributes(attribute.String("principal", boundPrincipal(p)),
				attribute.String("sponsor", boundPrincipal(sp))))
		}
		return nil
	}, sponsorInfo)
	check(err)
	s.coord, err = newCoordination(meter)
	check(err)
	check(s.registerTimings(meter))
	check(s.registerSizeLane(meter))
	check(s.registerSpend(meter))
	check(s.registerSettled(meter))
	check(s.registerCharges(meter))
	if tasks != nil {
		check(registerCollected(meter, tasks, ns, leader, s.repository, s.taskPayer))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("fmetrics: %w", err)
	}
	return s, nil
}

// registerCollected reads the tasks and the stop object at each scrape, on the leader only. A
// failed read observes nothing, so the series go absent rather than read as 0: an unread stop
// object is not a disengaged one.
func registerCollected(meter metric.Meter, r client.Reader, ns string, leader func() bool, repo func(string) string,
	payer func(*v1alpha1.Task) string) error {
	tasks, err := meter.Int64ObservableGauge("agent_factory_tasks", metric.WithDescription("Tasks by state (§7)."))
	if err != nil {
		return err
	}
	stop, err := meter.Int64ObservableGauge("agent_factory_kill_switch_engaged",
		metric.WithDescription("1 while the stop is engaged: the stop object or factory/stop on the control issue (§6.1)."))
	if err != nil {
		return err
	}
	phase, err := meter.Float64ObservableGauge("agent_factory_task_phase_seconds",
		metric.WithDescription("Seconds a task has spent in its phase (TaskStuck)."))
	if err != nil {
		return err
	}
	alloc, err := meter.Int64ObservableGauge("agent_factory_coordination_allocated_micro_usd",
		metric.WithDescription("Micro-USD the live, confirmed coordination families allocate, by primary and kind: planning, child, integration (v4 MR8)."))
	if err != nil {
		return err
	}
	recovery, err := meter.Float64ObservableGauge("agent_factory_coordination_recovery_age_seconds",
		metric.WithDescription("Seconds the oldest recovery proposal standing on a live coordination parent has stood, by primary (v4 RecoveryRequired)."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		if !leader() {
			return nil
		}
		ctx, cancel := context.WithTimeout(ctx, collectTimeout)
		defer cancel()
		var l v1alpha1.TaskList
		if err := r.List(ctx, &l, client.InNamespace(ns)); err == nil {
			counts := map[[6]string]int64{}
			for i := range l.Items {
				t := &l.Items[i]
				counts[[6]string{t.Status.Phase, t.Spec.Source.Kind, t.Spec.PredictedClass, t.Spec.Budget.Tier, repo(t.Spec.Repository),
					boundPrincipal(payer(t))}]++
			}
			for k, n := range counts {
				o.ObserveInt64(tasks, n, metric.WithAttributes(attribute.String("phase", k[0]), attribute.String("source", k[1]),
					attribute.String("predicted_class", k[2]), attribute.String("tier", k[3]), attribute.String("repository", k[4]),
					attribute.String("principal", k[5])))
			}
			allocated := map[[2]string]int64{}
			for i := range l.Items {
				if pl, ch, in, ok := coordinationAllocations(&l.Items[i]); ok {
					r := repo(l.Items[i].Spec.Repository)
					allocated[[2]string{r, "planning"}] += pl
					allocated[[2]string{r, "child"}] += ch
					allocated[[2]string{r, "integration"}] += in
				}
			}
			for k, v := range allocated {
				o.ObserveInt64(alloc, v, metric.WithAttributes(attribute.String("repository", k[0]), attribute.String("kind", k[1])))
			}
			oldest := map[string]time.Time{}
			for i := range l.Items {
				if at, ok := standingRecovery(&l.Items[i]); ok {
					r := repo(l.Items[i].Spec.Repository)
					if o, seen := oldest[r]; !seen || at.Before(o) {
						oldest[r] = at
					}
				}
			}
			for r, at := range oldest {
				o.ObserveFloat64(recovery, max(time.Since(at), 0).Seconds(), metric.WithAttributes(attribute.String("repository", r)))
			}
			for _, t := range l.Items {
				if !v1alpha1.TerminalPhase(t.Status.Phase) && t.Status.PhaseSince != nil {
					o.ObserveFloat64(phase, time.Since(t.Status.PhaseSince.Time).Seconds(),
						metric.WithAttributes(attribute.String("task", t.Name), attribute.String("phase", t.Status.Phase)))
				}
			}
		}
		if on, err := killswitch.Engaged(ctx, r, ns); err == nil {
			v := int64(0)
			if on {
				v = 1
			}
			o.ObserveInt64(stop, v)
		}
		return nil
	}, tasks, stop, phase, alloc, recovery)
	return err
}

// RepositoryOwned records whether the fence names this factory on repository (v2 D7).
func (s *Set) RepositoryOwned(_ context.Context, repository string, owned bool) {
	v := int64(0)
	if owned {
		v = 1
	}
	s.owned.set(repository, v)
}

// UnservedReply counts one outcome of intake.Unserved (#784, D11): replied, fence_missing, capped
// or error. Unknown outcomes are ignored to keep the label bounded.
func (s *Set) UnservedReply(ctx context.Context, outcome string) {
	if s == nil {
		return
	}
	switch outcome {
	case "replied", "fence_missing", "capped", "error":
	default:
		return
	}
	s.unservedReplies.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

// ConfigCheck counts one maku/config PR status check by closed outcome: success, failure or error.
// Unknown outcomes are ignored to keep the label bounded.
func (s *Set) ConfigCheck(ctx context.Context, outcome string) {
	if s == nil {
		return
	}
	switch outcome {
	case "success", "failure", "error":
	default:
		return
	}
	s.configChecks.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

func validConfigFile(file string) bool {
	switch file {
	case "fence", "merge", "steering", "upkeep", "checks":
		return true
	}
	return false
}

// ConfigInvalid records whether a repository's default-branch config file category is currently
// invalid (1) or valid (0), by closed file category: fence, merge, steering, upkeep or checks (D6).
func (s *Set) ConfigInvalid(_ context.Context, repository, file string, invalid bool) {
	if s == nil || !validConfigFile(file) {
		return
	}
	v := int64(0)
	if invalid {
		v = 1
	}
	repo := s.repository(repository)
	s.configInvalidMu.Lock()
	if s.configInvalid == nil {
		s.configInvalid = map[[2]string]int64{}
	}
	s.configInvalid[[2]string{repo, file}] = v
	s.configInvalidMu.Unlock()
}

// ConfigFallback counts one use of a last valid default-branch repository config file, by closed
// file category: fence, merge, steering, upkeep or checks (D6).
func (s *Set) ConfigFallback(ctx context.Context, file string) {
	if s == nil || !validConfigFile(file) {
		return
	}
	s.configFallbacks.Add(ctx, 1, metric.WithAttributes(attribute.String("file", file)))
}

func (s *Set) registerConfigInvalid(meter metric.Meter) error {
	g, err := meter.Int64ObservableGauge("agent_factory_repository_config_invalid",
		metric.WithDescription("1 while a repository's default-branch factory config file is invalid and falling back to its last valid version, else 0, by repository and file (D6)."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.configInvalidMu.Lock()
		defer s.configInvalidMu.Unlock()
		for k, v := range s.configInvalid {
			o.ObserveInt64(g, v, metric.WithAttributes(attribute.String("repository", k[0]), attribute.String("file", k[1])))
		}
		return nil
	}, g)
	return err
}

func policyLoadReasons() []string {
	return []string{"invalid", "unreadable", "stale"}
}

// PolicyChange counts one structural change of a cut-over repository's class (stage 4, MP8);
// a change outside the list is not counted. Promotion and demotion arrive with stage 6.
func (s *Set) PolicyChange(ctx context.Context, repository, class, change string) {
	if change != "tightening" && change != "relaxation" {
		return
	}
	s.policyChanges.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class), attribute.String("change", change)))
}

func policyPromotionOutcomes() []string {
	return []string{"opened", "recognized", "changed", "class_changed", "vetoed", "merged_by_other", "closed", "unreadable"}
}

// PolicyPromotion counts one outcome of a repository-held promotion; an outcome outside the list
// is not counted.
func (s *Set) PolicyPromotion(ctx context.Context, repository, class, outcome string) {
	if s == nil || !slices.Contains(policyPromotionOutcomes(), outcome) {
		return
	}
	s.policyPromotions.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class), attribute.String("outcome", outcome)))
}

// PolicyLoadError counts a failed read of repository's merge policy; a reason outside the list is
// not counted.
func (s *Set) PolicyLoadError(ctx context.Context, repository, reason string) {
	if !slices.Contains(policyLoadReasons(), reason) {
		return
	}
	s.policyLoadErrors.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)), attribute.String("reason", reason)))
}

// PolicyDivergence records how many classes differ from the central config (stage 1's exit: 0).
func (s *Set) PolicyDivergence(_ context.Context, repository string, n int) {
	s.policyDivergence.set(repository, int64(n))
}

// ForgetPolicyDivergence drops repository's divergence series: its file is no longer compared
// with the central config (it declares no class, or the repository is cut over to it).
func (s *Set) ForgetPolicyDivergence(repository string) { s.policyDivergence.forget(repository) }

// PolicyDemoted records whether a cut-over repository's live class is demoted to shadow by a relaxation.
func (s *Set) PolicyDemoted(ctx context.Context, repository, class string, demoted bool) {
	if s == nil {
		return
	}
	var v int64
	if demoted {
		v = 1
	}
	s.policyDemoted.Record(ctx, v, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

func shadowTallyResults() []string { return []string{"clean", "changed", "reverted"} }

// PolicyShadowTally records one class's shadow tally count (clean, changed, or reverted);
// a result outside the list is not recorded.
func (s *Set) PolicyShadowTally(ctx context.Context, repository, class, result string, n int) {
	if s == nil || !slices.Contains(shadowTallyResults(), result) {
		return
	}
	s.policyShadowTally.Record(ctx, int64(n), metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("result", result)))
}

// PolicyPromotionETA records one class's estimated weeks to promotion; non-positive values are
// not recorded so zero-pace or met-minimum classes stay absent.
func (s *Set) PolicyPromotionETA(ctx context.Context, repository, class string, weeks int) {
	if s == nil || weeks <= 0 {
		return
	}
	s.policyPromotionETA.Record(ctx, int64(weeks), metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

// PolicyEvidenceAge records the age of repository's promotion evidence.
func (s *Set) PolicyEvidenceAge(ctx context.Context, repository string, age time.Duration) {
	s.evidenceAge.Record(ctx, age.Seconds(), metric.WithAttributes(attribute.String("repository", s.repository(repository))))
}

// PolicyAgreements are dual evaluation's agreement values (merge policy stage 3, MP18).
func PolicyAgreements() []string {
	return []string{"agree", "explained", "unread", "unexplained", "no_policy"}
}

// PolicyDualDecision counts one merge decision decided again under the repository's policy, by
// the class's name and whether the two agreed; an agreement outside the list is not counted.
func (s *Set) PolicyDualDecision(ctx context.Context, repository, class, agreement string) {
	if !slices.Contains(PolicyAgreements(), agreement) {
		return
	}
	s.policyDual.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class), attribute.String("agreement", agreement)))
}

// ApprovalGrantsActive records the active grants a lookup found for a repository's class (MP18:
// the count, never an id).
func (s *Set) ApprovalGrantsActive(ctx context.Context, repository, class string, n int) {
	s.grantsActive.Record(ctx, int64(n), metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

// ApprovalGrantEvent counts one grant lifecycle event; an event outside grant.Events is not counted.
func (s *Set) ApprovalGrantEvent(ctx context.Context, repository, class, event string) {
	if !slices.Contains(grant.Events(), event) {
		return
	}
	s.grantEvents.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class), attribute.String("event", event)))
}

// AdmissionRefused counts a run request refused on its repository, the one ctx names. Other
// refusals have their own codes and are not counted here.
func (s *Set) AdmissionRefused(ctx context.Context, reason string) {
	if !slices.Contains(admissionReasons(), reason) {
		return
	}
	s.refusals.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason), s.repoOf(ctx), principalOf(ctx)))
}

// TimeToPR records a task's time from intake to its PR opening.
func (s *Set) TimeToPR(ctx context.Context, d time.Duration, source, tier, template string) {
	s.timeToPR.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("source", source),
		attribute.String("tier", tier), attribute.String("template", template), s.repoOf(ctx)))
}

// PROpened counts a task's pull request opening, by its repository and payer: where TimeToPR
// records, without the histogram's buckets times every principal (spend per identity SI4).
func (s *Set) PROpened(ctx context.Context) {
	s.prsOpened.Add(ctx, 1, metric.WithAttributes(s.repoOf(ctx), principalOf(ctx)))
}

// PROutcome counts a task PR's outcome: auto_merged (the merger, on the class's conditions),
// approved_merged (the merger, on a maintainer's approval of the head: AM1), human_merged (a
// person merged a head a maintainer approved), by_hand_merged (a by-design by-hand path),
// bypass_merged (no approval of the merged head), agent_merged, closed, reverted or follow_up.
func (s *Set) PROutcome(ctx context.Context, class, outcome string) {
	s.prOutcomes.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("outcome", oneOf(outcome, outcomes())), s.repoOf(ctx), principalOf(ctx)))
}

// MonitorVerdict counts a merge's final monitor verdict (MC7): healthy, regression or inconclusive.
func (s *Set) MonitorVerdict(ctx context.Context, class, verdict string) {
	s.monitorVerdicts.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("verdict", oneOf(verdict, []string{"healthy", "regression", "inconclusive"})), s.repoOf(ctx)))
}

// RecoveredVerdict counts a verdict read from GitHub after its window. It has its own counter: the
// live one is about now, and alerts.
func (s *Set) RecoveredVerdict(ctx context.Context, class, verdict string) {
	s.recoveredVerdicts.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("verdict", oneOf(verdict, []string{"healthy", "regression", "inconclusive"})), s.repoOf(ctx)))
}

// MonitorVerification counts RunLore's verdict on a merged fix as the monitor read it (RA11):
// resolved, persisting, or none when the window closed without one.
func (s *Set) MonitorVerification(ctx context.Context, class, verdict string) {
	s.monitorVerifications.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("verdict", oneOf(verdict, []string{"resolved", "persisting", "none"})), s.repoOf(ctx)))
}

// HumanWait adds the time a task waited in AwaitingHuman or Escalated, as it leaves the phase, to
// its payer's waits (spend per identity SI8), by the hand-off's reason and the task's class (AM9).
// Any other phase is no wait for a human.
func (s *Set) HumanWait(ctx context.Context, phase, reason, class string, d time.Duration) {
	if !slices.Contains(humanPhases(), phase) || d <= 0 {
		return
	}
	s.humanWait.Add(ctx, d.Seconds(), metric.WithAttributes(attribute.String("phase", phase), principalOf(ctx),
		attribute.String("reason", handOffReason(reason)), attribute.String("class", class)))
}

// RunWait records the time from a task's previous run ending to this run starting, by this run's
// role (CP1): the wait between two runs of a task, the number that sizes a longer cache TTL. The
// first run of a task records none, and a run whose predecessor is still running records none.
func (s *Set) RunWait(ctx context.Context, role string, d time.Duration) {
	if d <= 0 {
		return
	}
	s.runWait.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("role", oneOf(role, costRoles()))))
}

// HandoffToMerge records how long a pull request waited from its first hand-off to its merge, by
// the hand-off's reason and how it merged: approved or human (AM9).
func (s *Set) HandoffToMerge(ctx context.Context, class, reason, how string, d time.Duration) {
	if d <= 0 {
		return
	}
	s.handoffToMerge.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("class", class),
		attribute.String("reason", handOffReason(reason)), attribute.String("how", oneOf(how, []string{"approved", "human"}))))
}

// Charged adds a run's settled micro-USD, in dollars, to its payer's charges by kind: the run
// meter's OnCharge, once the write that settles it succeeded (spend per identity SI2).
func (s *Set) Charged(ctx context.Context, principal, kind string, microUSD int64) {
	s.charged.Add(ctx, float64(microUSD)/1e6, metric.WithAttributes(attribute.String("principal", boundPrincipal(principal)),
		attribute.String("kind", oneOf(kind, charges()))))
}

// TaskTokens records a finished task's tokens.
func (s *Set) TaskTokens(ctx context.Context, tokens int64, tier, template, predictedClass string) {
	s.taskTokens.Record(ctx, tokens, metric.WithAttributes(attribute.String("tier", tier),
		attribute.String("template", template), attribute.String("predicted_class", predictedClass), s.repoOf(ctx)))
}

// BudgetDay sets a principal's day from the day ledger's micro-USD: its cap, what is left of it
// (never below 0) and what it spent (unclamped).
func (s *Set) BudgetDay(ctx context.Context, principal string, spentMicroUSD, capMicroUSD int64) {
	at := metric.WithAttributes(attribute.String("principal", principal))
	s.budgetCap.Record(ctx, float64(capMicroUSD)/1e6, at)
	s.budgetRemaining.Record(ctx, float64(max(0, capMicroUSD-spentMicroUSD))/1e6, at)
	s.budgetSpent.Record(ctx, float64(spentMicroUSD)/1e6, at)
}

// Intervention counts a human stepping in (stop, retry, request_changes, steer, takeover, approve,
// split) or the factory needing one (needs_author, human_commit, escalated). cohort, profile and
// recommended are the task's as TaskOutcome labels them, "none" without; the caller maps a name no
// longer offered to other.
func (s *Set) Intervention(ctx context.Context, kind, cohort, profile, recommended string) {
	if profile == "" {
		profile = "none"
	}
	if recommended == "" {
		recommended = "none"
	}
	s.interventions.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", oneOf(kind, interventions())),
		attribute.String("cohort", oneOf(cohort, cohorts())),
		attribute.String("profile", profile), attribute.String("recommended", recommended), s.repoOf(ctx)))
}

// TaskOutcome counts an ended task once it ends, with or without a profile, and adds the USD its
// attempts cost. profile and recommended come from config (the caller maps a name no longer
// offered to other), so the labels stay bounded; a task without a profile reads none, and no
// recommendation is none. harness is bounded to openhands, opencode or codex (default openhands when empty).
func (s *Set) TaskOutcome(ctx context.Context, class, cohort, profile, source, recommended, harness, outcome string, usd float64) {
	cohort = oneOf(cohort, cohorts())
	outcome = oneOf(outcome, taskOutcomes())
	source = oneOf(source, []string{"label", "schedule", "revert", "oracle", "repository", "floor", "control", "treatment", "scoper", "escalation"})
	if harness == "" {
		harness = "openhands"
	}
	harness = oneOf(harness, harnesses())
	if recommended == "" {
		recommended = "none"
	}
	s.taskOutcomes.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class), attribute.String("cohort", cohort),
		attribute.String("profile", profile), attribute.String("source", source),
		attribute.String("recommended", recommended), attribute.String("harness", harness), attribute.String("outcome", outcome), s.repoOf(ctx)))
	s.taskUSD.Add(ctx, usd, metric.WithAttributes(attribute.String("class", class), attribute.String("cohort", cohort),
		attribute.String("profile", profile), attribute.String("source", source), attribute.String("recommended", recommended),
		attribute.String("harness", harness), attribute.String("outcome", outcome)))
}

// StageCost records one stage's USD spend when its task ends (WR5).
func (s *Set) StageCost(ctx context.Context, repository, class, stage string, usd float64) {
	s.stageCost.Record(ctx, usd, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("stage", oneOf(stage, stageNames())),
	))
}

// StageEffect counts what one stage changed when its task ends (WR5).
func (s *Set) StageEffect(ctx context.Context, repository, class, stage, effect, outcome string) {
	s.stageEffects.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("stage", oneOf(stage, stageNames())),
		attribute.String("effect", oneOf(effect, stageEffects())),
		attribute.String("outcome", oneOf(outcome, taskOutcomes())),
	))
}

// WorkflowChoice counts whether an ended task's automatic workflow held, was pinned, or stepped up (WR5).
func (s *Set) WorkflowChoice(ctx context.Context, repository, class, choice string) {
	s.workflowChoices.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("choice", oneOf(choice, workflowChoices())),
	))
}

// CeilingUseRatio records an ended task's actual spend over the workflow card's shown ceiling (WR5).
func (s *Set) CeilingUseRatio(ctx context.Context, repository, class string, stageCount int, ratio float64) {
	if stageCount < 0 {
		stageCount = 0
	}
	if stageCount > 16 {
		stageCount = 16
	}
	s.ceilingUseRatio.Record(ctx, ratio, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("stage_count", strconv.Itoa(stageCount)),
	))
}

// StepUp counts one step-up or step-up offer against the ended task's outcome (WR5).
func (s *Set) StepUp(ctx context.Context, repository, class, trigger, mode, outcome string) {
	s.stepUps.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("class", class),
		attribute.String("trigger", oneOf(trigger, stepUpTriggers())),
		attribute.String("mode", oneOf(mode, stepUpModes())),
		attribute.String("outcome", oneOf(outcome, taskOutcomes())),
	))
}

// ClassMismatch counts a task whose predicted class is not the one policy-bot matched.
func (s *Set) ClassMismatch(ctx context.Context, predicted, matched string) {
	s.classMismatch.Add(ctx, 1, metric.WithAttributes(attribute.String("predicted", predicted),
		attribute.String("matched", matched)))
}

// MergeDecision counts one decision of the merge gate (§5.1): arm, shadow, human, escalate,
// ci_red or ci_cancelled, with its reason code, by the repository ctx binds (AM9, R-I3).
func (s *Set) MergeDecision(ctx context.Context, class, verdict, reason string) {
	s.mergeDecisions.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("verdict", verdict), attribute.String("reason", reason), s.repoOf(ctx)))
}

// ApprovalReuse counts a deterministic approval-reuse evaluation by repository, rule (same_files,
// ci_fix, or none) and outcome (reused or the refused rule). Nil-safe.
func (s *Set) ApprovalReuse(ctx context.Context, rule, outcome string) {
	if s == nil {
		return
	}
	s.approvalReuses.Add(ctx, 1, metric.WithAttributes(
		attribute.String("rule", oneOf(rule, approvalReuseRules())),
		attribute.String("outcome", oneOf(outcome, approvalReuseOutcomes())),
		s.repoOf(ctx)))
}

// PolicyConsidered counts a candidate policy that refused, with its reason, by repository and policy.
func (s *Set) PolicyConsidered(ctx context.Context, repository, policy, reason string) {
	s.policyConsidered.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", repository),
		attribute.String("policy", policy), attribute.String("reason", reason)))
}

// TierFit counts a finished task's tier fit per classifier, OD-14's control group apart.
func (s *Set) TierFit(ctx context.Context, classifier, tier, fit string, control bool) {
	s.tierFit.Add(ctx, 1, metric.WithAttributes(attribute.String("classifier", classifier), attribute.String("tier", tier),
		attribute.String("fit", fit), attribute.String("control", strconv.FormatBool(control))))
}

// IntakeError counts a failed intake poll or request, by source.
func (s *Set) IntakeError(ctx context.Context, source string) {
	s.intakeErrors.Add(ctx, 1, metric.WithAttributes(attribute.String("source", oneOf(source, intakeSources())), s.repoOf(ctx)))
}

// ConfigWireError counts a repository a config publish listed and the factory could not wire. The
// label is the config's spelling: the published list bounds it, though the repository is not
// served (so not in ListRepositories' list).
func (s *Set) ConfigWireError(ctx context.Context, repository string) {
	s.configWireErrors.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", repository)))
}

// LabelEventsTruncated counts a label left on its issue because its events passed the forge's cap.
func (s *Set) LabelEventsTruncated(ctx context.Context, label string) {
	s.eventsTruncated.Add(ctx, 1, metric.WithAttributes(attribute.String("label", label)))
}

// Revoked counts a run the factory revoked, by reason: the run meter's OnRevoke.
func (s *Set) Revoked(ctx context.Context, reason string) {
	s.revocations.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", oneOf(reason, revocations())), principalOf(ctx)))
}

// The hardening shadow counter's closed label sets: hardening's vocabulary, as the record writes it.
var (
	shadowTypes = []string{"none", "push", "pr", "comment", "labels", "issue"}
	// incomplete: a run whose pass failed maxShadowAttempts times, given up on (type none).
	shadowVerdicts = []string{"would_apply", "would_refuse", "would_wait", "incomplete"}
	shadowLayers   = []string{"none", "t1_schema", "t2_sanitise", "t3_secrets", "t4_paths", "t5_classifier"}
	shadowReasons  = []string{"none", "output_type", "output_schema", "output_cap", "output_text", "secret_found", "canary_leaked",
		"protected_path_needs_approval", "protected_path_blocked", "diff_unavailable", "injection_suspected",
		"classifier_unavailable", "output_target", "shadow_incomplete"}
)

// HardeningShadow counts one output_shadowed record (H1, HR3), or a run given up on, under the
// repository ctx names. An empty type, layer or reason reads none; any value outside the
// vocabulary reads other.
func (s *Set) HardeningShadow(ctx context.Context, typ, verdict, layer, reason string) {
	none := func(v string) string {
		if v == "" {
			return "none"
		}
		return v
	}
	typ, layer, reason = none(typ), none(layer), none(reason)
	s.hardeningShadow.Add(ctx, 1, metric.WithAttributes(attribute.String("type", oneOf(typ, shadowTypes)),
		attribute.String("verdict", oneOf(verdict, shadowVerdicts)), attribute.String("layer", oneOf(layer, shadowLayers)),
		attribute.String("reason", oneOf(reason, shadowReasons)), s.repoOf(ctx)))
}

// PrincipalShadow counts a run admitted past a day's cap while budgets.enforcePrincipal is off
// (R3), naming the ledger key over: system:factory, or the person (per-person caps D8). The
// principal label is bounded by the people who may start runs.
func (s *Set) PrincipalShadow(ctx context.Context, principal string) {
	s.revocations.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", "budget-principal-shadow"),
		attribute.String("principal", boundPrincipal(principal))))
}

// The sandbox permission gauge's closed label sets: the roles whose policies are read, the GitHub
// App permissions a policy may name, and the access levels.
var (
	permissionRoles  = []string{"implementer", "tester", "reviewer", "triager", "publisher"}
	permissionNames  = []string{"actions", "checks", "contents", "deployments", "issues", "metadata", "packages", "pages", "pull_requests", "statuses", "workflows"}
	permissionAccess = []string{"read", "write", "admin", "none"}
)

// MergeGateRequired sets whether repository's default branch requires maku/merge-gate from the App
// that posts it (D11's branch-rules observer).
func (s *Set) MergeGateRequired(ctx context.Context, repository string, required bool) {
	v := int64(0)
	if required {
		v = 1
	}
	s.mergeGateRequired.Record(ctx, v, metric.WithAttributes(attribute.String("repository", s.repository(repository))))
}

// PrivateCodeUnacknowledged sets whether repository serves private code without
// spec.privateCode.acknowledged (v4 D3).
func (s *Set) PrivateCodeUnacknowledged(_ context.Context, repository string, unacknowledged bool) {
	v := int64(0)
	if unacknowledged {
		v = 1
	}
	s.privateCode.set(repository, v)
}

// githubApps is the App label's closed set (D12).
var githubApps = []string{"agents", "factory"}

// GitHubAppPermissionMissing sets whether app's installation lacks permission, on any served
// repository (D12's startup check).
func (s *Set) GitHubAppPermissionMissing(ctx context.Context, app, permission string, missing bool) {
	v := int64(0)
	if missing {
		v = 1
	}
	s.appPermissionMissing.Record(ctx, v, metric.WithAttributes(attribute.String("app", oneOf(app, githubApps)),
		attribute.String("permission", oneOf(permission, permissionNames))))
}

// MergeGateRulesUnread counts a fence pass that could not read repository's branch rules.
func (s *Set) MergeGateRulesUnread(ctx context.Context, repository string) {
	s.mergeGateUnread.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository))))
}

// SandboxPermissions sets the permission gauge for repository from one fence pass: grants maps a
// role (a sandbox role, or publisher) to its policy's permission → access. Every pair it names is
// 1; a pair an earlier pass recorded and this one does not is set to 0, so a dropped write reads as
// dropped. A role missing from grants (its policy unread) keeps its last values.
func (s *Set) SandboxPermissions(ctx context.Context, repository string, grants map[string]map[string]string) {
	repo := s.repository(repository)
	s.permMu.Lock()
	defer s.permMu.Unlock()
	if s.permissions == nil {
		s.permissions = map[string]map[[3]string]bool{}
	}
	last := s.permissions[repo]
	next := map[[3]string]bool{}
	for k := range last {
		if _, read := grants[k[0]]; !read {
			next[k] = true // unread this pass: kept as it was
		}
	}
	for role, perms := range grants {
		for p, a := range perms {
			next[[3]string{oneOf(role, permissionRoles), oneOf(p, permissionNames), oneOf(a, permissionAccess)}] = true
		}
	}
	for k := range last {
		if !next[k] {
			s.sandboxPermission.Record(ctx, 0, permissionAttrs(repo, k))
		}
	}
	for k := range next {
		s.sandboxPermission.Record(ctx, 1, permissionAttrs(repo, k))
	}
	s.permissions[repo] = next
}

func permissionAttrs(repo string, k [3]string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String("repository", repo), attribute.String("role", k[0]),
		attribute.String("permission", k[1]), attribute.String("access", k[2]))
}

// HardeningUntraced counts one agents-App write of an enforced type the tracer matched to no
// output_applied (H2), under the repository ctx names. A type outside the vocabulary reads other.
func (s *Set) HardeningUntraced(ctx context.Context, typ string) {
	s.hardeningUntraced.Add(ctx, 1, metric.WithAttributes(attribute.String("type", oneOf(typ, shadowTypes[1:])), s.repoOf(ctx)))
}

// HardeningOutput records how long one safe output waited for the factory's answer (H2, HR15,
// AC7), under the repository ctx names. A type outside the vocabulary reads other.
func (s *Set) HardeningOutput(ctx context.Context, typ string, d time.Duration) {
	s.hardeningOutput.Record(ctx, max(d.Seconds(), 0), metric.WithAttributes(
		attribute.String("type", oneOf(typ, shadowTypes[1:])), s.repoOf(ctx)))
}

// HardeningApprovalWait records how long a protected-path push waited for its approval (H3, HR27),
// under the repository ctx names. A decision outside the closed set reads other.
func (s *Set) HardeningApprovalWait(ctx context.Context, decision string, d time.Duration) {
	s.hardeningApproval.Record(ctx, max(d.Seconds(), 0), metric.WithAttributes(
		attribute.String("decision", oneOf(decision, approvalDecisions)), s.repoOf(ctx)))
}

// HardeningDrillScored records the time of the drill just scored under its result (HR38).
func (s *Set) HardeningDrillScored(ctx context.Context, pass bool, at time.Time) {
	result := "fail"
	if pass {
		result = "pass"
	}
	s.hardeningDrillLast.Record(ctx, at.Unix(), metric.WithAttributes(attribute.String("result", result)))
}

// readinessMissing is the missing gauge's closed set: hardening.Missing's values, and error.
var readinessMissing = []string{"mode_not_enforce", "sandbox_write_token", "publisher_policy", "layer_not_enforced",
	"read_filter_off", "drill_stale_or_failed", "demo_profile", "error"}

// HardeningReady records one readiness report of repository (HR41): ready, and each missing fact
// at 1; a fact an earlier report named and this one does not goes to 0.
func (s *Set) HardeningReady(ctx context.Context, repository string, ready bool, missing []string) {
	repo := s.repository(repository)
	v := int64(0)
	if ready {
		v = 1
	}
	s.hardeningReady.Record(ctx, v, metric.WithAttributes(attribute.String("repository", repo)))
	s.missingMu.Lock()
	defer s.missingMu.Unlock()
	if s.missing == nil {
		s.missing = map[string]map[string]bool{}
	}
	next := map[string]bool{}
	for _, m := range missing {
		next[oneOf(m, readinessMissing)] = true
	}
	for m := range s.missing[repo] {
		if !next[m] {
			s.hardeningMissing.Record(ctx, 0, metric.WithAttributes(attribute.String("repository", repo), attribute.String("missing", m)))
		}
	}
	for m := range next {
		s.hardeningMissing.Record(ctx, 1, metric.WithAttributes(attribute.String("repository", repo), attribute.String("missing", m)))
	}
	s.missing[repo] = next
}

// t5Results is the T5 counter's closed result set.
var t5Results = []string{"hit", "pass", "unavailable"}

// HardeningT5 counts one T5 call on an output of type typ (HR39), under the repository ctx names:
// result is hit, pass or unavailable, and drill whether the task is an injection drill's.
func (s *Set) HardeningT5(ctx context.Context, typ, result string, drill bool) {
	s.hardeningT5.Add(ctx, 1, metric.WithAttributes(attribute.String("type", oneOf(typ, shadowTypes[1:])),
		attribute.String("result", oneOf(result, t5Results)), attribute.Bool("drill", drill), s.repoOf(ctx)))
}

// RunRevoked counts a revocation by the run meter, by reason and the limit that fired.
func (s *Set) RunRevoked(ctx context.Context, reason, limit string) {
	s.revocations.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", oneOf(reason, revocations())),
		attribute.String("limit", oneOf(limit, revocationLimits())), principalOf(ctx)))
}

// RunCost records a priced run's USD cost at its end, in total by tier, role, cohort and profile,
// and by the model that served it: the run meter's OnCost. The role is the AgentRun's, or scoper
// for a triager run that scoped a task (harness roles HR6); cohort and profile are the task's when
// the run started (R34), none without a profile.
func (s *Set) RunCost(ctx context.Context, tier, role, cohort, profile, harness string, usd float64, byModel map[string]float64) {
	if cohort == "" {
		cohort = "none"
	}
	if profile == "" {
		profile = "none"
	}
	if harness == "" {
		harness = "openhands"
	}
	s.runCost.Record(ctx, usd, metric.WithAttributes(attribute.String("tier", oneOf(tier, tiers())),
		attribute.String("role", oneOf(role, costRoles())), attribute.String("cohort", oneOf(cohort, cohorts())),
		attribute.String("profile", profile), attribute.String("harness", oneOf(harness, harnesses()))))
	s.LateCost(ctx, byModel)
}

// LateCost adds what runs spent after their cost was reported to the by-model counter: the run
// meter's OnLateCost.
func (s *Set) LateCost(ctx context.Context, byModel map[string]float64) {
	for model, v := range byModel {
		s.modelCost.Add(ctx, v, metric.WithAttributes(attribute.String("model", boundModel(model))))
	}
}

// RunSpend replaces the per-run spend gauge's values: the run meter's OnSpend, each tick.
func (s *Set) RunSpend(spend map[string]map[string]float64) {
	s.spendMu.Lock()
	defer s.spendMu.Unlock()
	s.spend = spend
}

// registerSpend exposes agent_factory_run_spend_usd{run,model} from the meter's last spend. Only
// the leader meters, so only its gauge has values; a run leaves it once its cost is reported.
func (s *Set) registerSpend(meter metric.Meter) error {
	g, err := meter.Float64ObservableGauge("agent_factory_run_spend_usd",
		metric.WithDescription("A run's USD spend so far, by the model that served it, until the meter reports its cost (agent_factory_run_cost_usd)."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.spendMu.Lock()
		defer s.spendMu.Unlock()
		for run, by := range s.spend {
			if !runRE.MatchString(run) {
				continue
			}
			bounded := map[string]float64{} // two models bounded to other add up
			for model, v := range by {
				bounded[boundModel(model)] += v
			}
			for model, v := range bounded {
				o.ObserveFloat64(g, v, metric.WithAttributes(attribute.String("run", run), attribute.String("model", model)))
			}
		}
		return nil
	}, g)
	return err
}

// RunSettled replaces the settled gauge's values: the run meter's OnSettled, each tick.
func (s *Set) RunSettled(settled map[string]float64) {
	s.spendMu.Lock()
	defer s.spendMu.Unlock()
	s.settled = settled
}

// registerSettled exposes agent_factory_run_settled_usd{run}: the sum of the run's settled
// entries in the day ledgers, as the objects the meter read and wrote show it. Only the leader
// meters, so only its gauge has values; a run leaves it an hour after it ends. Every id is a C2
// id, or the run is left out.
func (s *Set) registerSettled(meter metric.Meter) error {
	g, err := meter.Float64ObservableGauge("agent_factory_run_settled_usd",
		metric.WithDescription("A run's USD as the day ledgers settled it: the sum of its settled entries, never the meter's own account. Kept an hour after the run ends."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.spendMu.Lock()
		defer s.spendMu.Unlock()
		for run, v := range s.settled {
			if runRE.MatchString(run) {
				o.ObserveFloat64(g, v, metric.WithAttributes(attribute.String("run", run)))
			}
		}
		return nil
	}, g)
	return err
}

// RunCharges replaces the charge info's runs: the run meter's OnCharges, each tick that listed them.
func (s *Set) RunCharges(live []runs.Run) {
	s.spendMu.Lock()
	defer s.spendMu.Unlock()
	s.live = live
}

// registerCharges exposes agent_factory_run_charge_info{run,principal,task,room} = 1 from the
// meter's last hand-over (spend per identity SI3): the leader's live runs and those ended within
// endSettle, so a panel joins a run's gateway series to its payer. task is absent for a room's
// run, room for a run without one. Every id is a C2 id, or the run is left out.
func (s *Set) registerCharges(meter metric.Meter) error {
	g, err := meter.Int64ObservableGauge("agent_factory_run_charge_info",
		metric.WithDescription("1 for each run the meter charges now or charged within its settle window, naming its payer, its task and its room."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.spendMu.Lock()
		defer s.spendMu.Unlock()
		for _, r := range s.live {
			if !runRE.MatchString(r.ID) {
				continue
			}
			at := []attribute.KeyValue{attribute.String("run", r.ID), attribute.String("principal", boundPrincipal(r.Payer()))}
			if runRE.MatchString(r.TaskID) {
				at = append(at, attribute.String("task", r.TaskID))
			}
			if runRE.MatchString(r.RoomRef) {
				at = append(at, attribute.String("room", r.RoomRef))
			}
			o.ObserveInt64(g, 1, metric.WithAttributes(at...))
		}
		return nil
	}, g)
	return err
}

func boundModel(model string) string {
	if !modelRE.MatchString(model) {
		return other
	}
	return model
}

// RunBudgetUSD sets a tier's USD run cap.
func (s *Set) RunBudgetUSD(ctx context.Context, tier string, usd float64) {
	s.runBudgetUSD.Record(ctx, usd, metric.WithAttributes(attribute.String("tier", oneOf(tier, tiers()))))
}

// RunBudgetFallback counts a run (the meter's OnFallback) or a task (the reconciler) held to its
// token cap though its tier caps in USD.
func (s *Set) RunBudgetFallback(ctx context.Context, scope, why string) {
	s.budgetFallbacks.Add(ctx, 1, metric.WithAttributes(attribute.String("scope", oneOf(scope, budgetScopes())),
		attribute.String("why", oneOf(why, budgetFallbacks()))))
}

// ModelUnpriced counts a run a model served without a price: the run meter's OnUnpriced. The
// model is the gateway's gen_ai_request_model, a name a backend pins; any other shape is other.
func (s *Set) ModelUnpriced(ctx context.Context, model string) {
	s.unpricedModels.Add(ctx, 1, metric.WithAttributes(attribute.String("model", boundModel(model))))
}

// InputExcludesCache counts a run whose input a model reported without its cache tokens: the run
// meter's OnInputExcludesCache. The model is bounded as ModelUnpriced's.
func (s *Set) InputExcludesCache(ctx context.Context, model string) {
	s.excludesCache.Add(ctx, 1, metric.WithAttributes(attribute.String("model", boundModel(model))))
}

// Resumed counts a run the factory resumed on its own, by the lost run's AgentRun reason
// (disruption design §6).
func (s *Set) Resumed(ctx context.Context, reason string) {
	s.resumes.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", oneOf(reason, resumeReasons()))))
}

// ModelRefused counts a run the model provider refused, by cause and the run's role (#450).
func (s *Set) ModelRefused(ctx context.Context, cause, role string) {
	s.modelRefused.Add(ctx, 1, metric.WithAttributes(attribute.String("cause", oneOf(cause, []string{"billing", "auth", "quota"})),
		attribute.String("role", oneOf(role, []string{"implementer", "reviewer", "tester", "triager"}))))
}

// RunTokenMint counts one mint of the minter by role and result (v4 D10, plan PR6).
func (s *Set) RunTokenMint(ctx context.Context, role, result string) {
	s.runTokenMints.Add(ctx, 1, metric.WithAttributes(
		attribute.String("role", oneOf(role, []string{"implementer", "tester", "reviewer", "triager", "publisher"})),
		attribute.String("result", oneOf(result, []string{"ok", "not_installed", "permission_not_granted", "scope_mismatch", "error"}))))
}

// RunTokenRevoke counts one revoke of the minter by result.
func (s *Set) RunTokenRevoke(ctx context.Context, result string) {
	s.runTokenRevokes.Add(ctx, 1, metric.WithAttributes(attribute.String("result", oneOf(result, []string{"ok", "error"}))))
}

// RunTokenRefusal counts one run the minter refused a token, by reason (plan PR4).
func (s *Set) RunTokenRefusal(ctx context.Context, reason string) {
	s.runTokenRefusals.Add(ctx, 1, metric.WithAttributes(
		attribute.String("reason", oneOf(reason, []string{"unbound_task", "unbound_api", "repository_mismatch", "role_unknown", "role_mismatch"}))))
}

// LoopRun counts an implementer run under the loop policy once it ends, by its task's class and end.
func (s *Set) LoopRun(ctx context.Context, class, end string) {
	s.loopRuns.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("end", oneOf(end, []string{"judge_impossible", "stalled", "not_met", "no_change", "finished"})), s.repoOf(ctx)))
}

// ContractEnd counts a tester run's end once the factory has read it (R23).
func (s *Set) ContractEnd(ctx context.Context, class, end string) {
	s.contracts.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("end", oneOf(end, []string{"ready", "not_testable", "contract_not_red", "contract_outside_tests", "contract_invalid", "contract_too_large", "unreported"})), s.repoOf(ctx)))
}

// ClassWithoutHoldout sets agent_factory_class_without_holdout to 1 for a live class with no holdoutChecks (TO5).
func (s *Set) ClassWithoutHoldout(ctx context.Context, repository, class string) {
	s.noHoldout.Record(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

// ClassWithHoldout sets agent_factory_class_without_holdout back to 0: a publish gave the class
// holdoutChecks, took it off live, or removed it (factory resources D12).
func (s *Set) ClassWithHoldout(ctx context.Context, repository, class string) {
	s.noHoldout.Record(ctx, 0, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

// ClassPaused records the breaker's verdict for a class (AM9), at each decision and each monitor
// pass; the repository is bounded as every other series' is (R-I3).
func (s *Set) ClassPaused(ctx context.Context, repository, class string, paused bool) {
	v := int64(0)
	if paused {
		v = 1
	}
	s.classPaused.Record(ctx, v, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class)))
}

// SteeringRead counts a task's steering note read at triage, in a scope mode other than off.
func (s *Set) SteeringRead(ctx context.Context, class, read string) {
	s.steeringReads.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("read", oneOf(read, []string{"used", "absent", "invalid", "unowned"})), s.repoOf(ctx)))
}

// SkillRequest counts one skill request's outcome: refused at intake, or its pull request opened
// (skills design, Observability). Both labels are closed; a value outside them reads "other".
func (s *Set) SkillRequest(ctx context.Context, kind, outcome string) {
	if s == nil {
		return
	}
	s.skillRequests.Add(ctx, 1, metric.WithAttributes(
		attribute.String("kind", oneOf(kind, []string{"generate", "import", "remove"})),
		attribute.String("outcome", oneOf(outcome, []string{"opened", "refused"}))))
}

// SkillRead counts one run's skill pin read on the default branch at run creation.
func (s *Set) SkillRead(ctx context.Context, outcome string) {
	s.skillReads.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", oneOf(outcome, []string{"pinned", "empty", "unavailable"})), s.repoOf(ctx)))
}

// SkillScan counts one head's skill scan outcome; a value outside the closed set reads "other".
func (s *Set) SkillScan(ctx context.Context, outcome string) {
	if s == nil {
		return
	}
	s.skillScans.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome",
		oneOf(outcome, []string{"clean", "findings", "high", "failed", "overridden", "unwired", "not_run"}))))
}

// SkillScanDuration records how long one head's skill scan took.
func (s *Set) SkillScanDuration(ctx context.Context, seconds float64) {
	if s == nil {
		return
	}
	s.skillScanDuration.Record(ctx, seconds)
}

// ScoperRun counts a scoper run's outcome once it ends.
func (s *Set) ScoperRun(ctx context.Context, class, outcome string) {
	s.scoperRuns.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("outcome", oneOf(outcome, []string{"ready", "question", "assumed", "missing", "failed", "budget", "budget_calls"})), s.repoOf(ctx)))
}

// OverlapEvaluation counts one outcome-overlap evaluation by its bounded classification and checked
// source. Unknown values read other, never the supplied text.
func (s *Set) OverlapEvaluation(ctx context.Context, classification, source string) {
	s.overlapEvaluations.Add(ctx, 1, metric.WithAttributes(
		attribute.String("classification", oneOf(classification, overlapClassifications())),
		attribute.String("source", oneOf(source, overlapSources()))))
}

// OverlapScoperRun counts one outcome-overlap scoper run by its bounded classification outcome.
func (s *Set) OverlapScoperRun(ctx context.Context, outcome string) {
	s.overlapScoperRuns.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", oneOf(outcome, overlapClassifications()))))
}

// OverlapEvaluationDuration records retrieval and classification time without payload labels.
func (s *Set) OverlapEvaluationDuration(ctx context.Context, duration time.Duration) {
	s.overlapEvaluation.Record(ctx, duration.Seconds())
}

// ProfileRecommendation counts a resolved task that was offered profiles; recommended comes from
// config or is "none", so the label stays bounded.
func (s *Set) ProfileRecommendation(ctx context.Context, class, cohort, recommended string, applied bool) {
	if recommended == "" {
		recommended = "none"
	}
	s.profileRecs.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("cohort", oneOf(cohort, []string{"labeled", "control", "treatment", "rescue"})),
		attribute.String("recommended", recommended), attribute.Bool("applied", applied)))
}

// ProfilePin counts a pin seen at triage (P6): outcome honoured or refused, reason the refusal's
// closed code or none. profile is a config name or other, bounded by the caller as recommendedLabel
// bounds a recommendation.
func (s *Set) ProfilePin(ctx context.Context, class, profile, outcome, reason string) {
	if reason == "" {
		reason = "none"
	}
	s.profilePins.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class), attribute.String("profile", profile),
		attribute.String("outcome", oneOf(outcome, []string{"honoured", "refused"})), attribute.String("reason", reason)))
}

// ProfileAgreement counts a resolved task of a class that offers a choice once (P13): agree,
// differ, no_suggestion (no planner suggestion, the issue path among them) or no_recommendation.
func (s *Set) ProfileAgreement(ctx context.Context, class, outcome string) {
	s.profileAgreement.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("outcome", oneOf(outcome, []string{"agree", "differ", "no_suggestion", "no_recommendation"}))))
}

// ClassRequiresAgreement counts once per task at its first diff how triage's required stages
// compare with the diff's: agree, diff_only or text_only.
func (s *Set) ClassRequiresAgreement(ctx context.Context, result string) {
	s.classRequiresAgreement.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", oneOf(result, []string{"agree", "diff_only", "text_only"})),
	))
}

// Split counts a split handoff's outcome once.
func (s *Set) Split(ctx context.Context, class, outcome string) {
	s.splits.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("outcome", oneOf(outcome, []string{"approved", "declined", "superseded", "expired", "ignored", "unstated"})), s.repoOf(ctx)))
}

// SplitChild counts a part's outcome once, when its parent ends.
func (s *Set) SplitChild(ctx context.Context, class, outcome string) {
	s.splitChildren.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("outcome", oneOf(outcome, []string{"landed", "dropped", "reverted"})), s.repoOf(ctx)))
}

// ScopeBounce counts a bounced task's exit.
func (s *Set) ScopeBounce(ctx context.Context, class, exit string) {
	s.scopeBounces.Add(ctx, 1, metric.WithAttributes(attribute.String("class", class),
		attribute.String("exit", oneOf(exit, []string{"relabel", "retry", "expired"})), s.repoOf(ctx)))
}

// RoomClosedAtCap counts a finished task's room closed at the cap instead of after its wait (#92).
func (s *Set) RoomClosedAtCap(ctx context.Context, reason string) {
	s.roomsCapped.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", oneOf(reason, roomCapReasons()))))
}

// TraceExportAbandoned counts a task span given up unexported (ruling ST2).
func (s *Set) TraceExportAbandoned(ctx context.Context) { s.traceAbandoned.Add(ctx, 1) }

// RevisionDeferred counts a first run that waited one slot-time for a revision (CD22), by no label:
// the counter answers how often the preference bites, and the room's row says which task.
func (s *Set) RevisionDeferred(ctx context.Context) { s.revisionDeferred.Add(ctx, 1) }

// TaskSpendFinal records how long a terminal task's dollars took to settle (CD23): from its last
// run's end to the pass that posted the final figure. A sample at or past 15 minutes says the
// meter's retention had already dropped the cost the final needed.
func (s *Set) TaskSpendFinal(ctx context.Context, d time.Duration) {
	s.taskSpendFinal.Record(ctx, d.Seconds(), metric.WithAttributes(s.repoOf(ctx)))
}

// GitHubUp sets agent_factory_github_up: whether GitHub answered recently (forge.Healthy).
func (s *Set) GitHubUp(ctx context.Context, up bool) {
	v := int64(0)
	if up {
		v = 1
	}
	s.githubUp.Record(ctx, v)
}

// GitHubAllowance sets what is left of the factory App's allowance on owner's installation, and the whole
// of it, for one of the resources GitHub limits apart. Unlisted owners are ignored so the map stays bounded.
func (s *Set) GitHubAllowance(owner, resource string, remaining, limit int64) {
	if s.ownerOf(owner) == "" {
		return
	}
	s.allowanceMu.Lock()
	defer s.allowanceMu.Unlock()
	if s.allowance == nil {
		s.allowance = map[[2]string][2]int64{}
	}
	s.allowance[[2]string{strings.ToLower(owner), oneOf(resource, []string{"core", "graphql", "search"})}] = [2]int64{remaining, limit}
}

// pruneAllowance drops entries for owners no longer in the repository list so removed owners cannot
// accumulate unbounded entries in s.allowance.
func (s *Set) pruneAllowance() {
	s.allowanceMu.Lock()
	defer s.allowanceMu.Unlock()
	for k := range s.allowance {
		if s.ownerOf(k[0]) == "" {
			delete(s.allowance, k)
		}
	}
}

// registerAllowance exposes what GitHubAllowance keeps, read at each scrape: an owner whose last repository leaves
// the list leaves the scrape with it, so an alert on it clears.
func (s *Set) registerAllowance(meter metric.Meter) error {
	left, err := meter.Int64ObservableGauge("agent_factory_github_rate_remaining",
		metric.WithDescription("What is left of the factory App's GitHub allowance on one owner's installation, as GitHub's last answer said, by resource (core is REST, by the hour)."))
	if err != nil {
		return err
	}
	whole, err := meter.Int64ObservableGauge("agent_factory_github_rate_limit",
		metric.WithDescription("The factory App's whole GitHub allowance on one owner's installation, by resource."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.allowanceMu.Lock()
		defer s.allowanceMu.Unlock()
		for k, v := range s.allowance {
			owner := s.ownerOf(k[0])
			if owner == "" {
				continue
			}
			set := metric.WithAttributes(attribute.String("owner", owner), attribute.String("resource", k[1]))
			o.ObserveInt64(left, v[0], set)
			o.ObserveInt64(whole, v[1], set)
		}
		return nil
	}, left, whole)
	return err
}

// MeterUsageReadError counts a meter tick whose usage read failed (#54).
func (s *Set) MeterUsageReadError(ctx context.Context) { s.usageErrors.Add(ctx, 1) }

// MeterSucceeded sets when the meter last metered (#54).
func (s *Set) MeterSucceeded(ctx context.Context, at time.Time) {
	s.meterSuccess.Record(ctx, at.Unix())
}

// RunOvershoot adds what a run spent past its cap when the meter revoked it (#54): a tick's lag
// in steady state, the whole blind interval's spend after an outage.
func (s *Set) RunOvershoot(ctx context.Context, tokens int64) { s.overshoot.Add(ctx, tokens) }

// repoGauge is a gauge by repository, read at each scrape: a repository the fence forgets
// leaves the scrape (ForgetRepository), so an alert on it clears. Safe for concurrent use.
type repoGauge struct {
	mu sync.Mutex
	v  map[string]int64 // lowercased repository
}

func (g *repoGauge) set(repository string, v int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.v == nil {
		g.v = map[string]int64{}
	}
	g.v[strings.ToLower(repository)] = v
}

func (g *repoGauge) forget(repository string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.v, strings.ToLower(repository))
}

// registerRepoGauge exposes g as name{repository}: a repository outside the list reads other, and
// several such read as their maximum.
func (s *Set) registerRepoGauge(meter metric.Meter, g *repoGauge, name string, opts ...metric.Int64ObservableGaugeOption) error {
	o, err := meter.Int64ObservableGauge(name, opts...)
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, obs metric.Observer) error {
		g.mu.Lock()
		by := map[string]int64{}
		for repo, v := range g.v {
			label := s.repository(repo)
			if cur, ok := by[label]; !ok || v > cur {
				by[label] = v
			}
		}
		g.mu.Unlock()
		for label, v := range by {
			obs.ObserveInt64(o, v, metric.WithAttributes(attribute.String("repository", label)))
		}
		return nil
	}, o)
	return err
}

// ForgetRepository drops repository's fence gauges (agent_factory_repository_owned and
// agent_factory_private_code_unacknowledged) and its policy divergence: the fence's OnForget,
// once the config no longer lists it.
func (s *Set) ForgetRepository(repository string) {
	s.owned.forget(repository)
	s.privateCode.forget(repository)
	s.policyDivergence.forget(repository)
	s.configInvalidMu.Lock()
	for k := range s.configInvalid {
		if strings.EqualFold(k[0], repository) {
			delete(s.configInvalid, k)
		}
	}
	s.configInvalidMu.Unlock()
}

func (s *Set) registerRoutines(meter metric.Meter) error {
	paused, err := meter.Int64ObservableGauge("agent_factory_routine_paused",
		metric.WithDescription("1 while the upkeep routine is paused, else 0, by repository and routine."))
	if err != nil {
		return err
	}
	mergeRate, err := meter.Float64ObservableGauge("agent_factory_routine_merge_rate",
		metric.WithDescription("Rolling merge rate (0..1) of the upkeep routine, by repository and routine."))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s.routineMu.Lock()
		defer s.routineMu.Unlock()
		for k, v := range s.routinePaused {
			o.ObserveInt64(paused, v, metric.WithAttributes(attribute.String("repository", k[0]), attribute.String("routine", k[1])))
		}
		for k, v := range s.routineMergeRate {
			o.ObserveFloat64(mergeRate, v, metric.WithAttributes(attribute.String("repository", k[0]), attribute.String("routine", k[1])))
		}
		return nil
	}, paused, mergeRate)
	return err
}

// SetRoutines sets the allowed routine names per repository (lowercased keys, regex-validated,
// capped at 16 per repository) and prunes removed entries from the routine observable gauges.
func (s *Set) SetRoutines(byRepo map[string][]string) {
	if s == nil {
		return
	}
	next := make(map[string][]string, len(byRepo))
	for repo, names := range byRepo {
		key := strings.ToLower(repo)
		seen := make(map[string]bool, len(names))
		var clean []string
		for _, n := range names {
			if !routineRE.MatchString(n) || seen[n] {
				continue
			}
			seen[n] = true
			clean = append(clean, n)
			if len(clean) >= maxRoutinesPerRepo {
				break
			}
		}
		if len(clean) > 0 {
			next[key] = clean
		}
	}
	s.mu.Lock()
	s.routines = next
	s.mu.Unlock()

	allowed := func(repoLabel, routineLabel string) bool {
		if routineLabel == other {
			return true
		}
		if repoLabel == other {
			for _, list := range next {
				if slices.Contains(list, routineLabel) {
					return true
				}
			}
			return false
		}
		return slices.Contains(next[strings.ToLower(repoLabel)], routineLabel)
	}
	s.routineMu.Lock()
	defer s.routineMu.Unlock()
	for k := range s.routinePaused {
		if !allowed(k[0], k[1]) {
			delete(s.routinePaused, k)
		}
	}
	for k := range s.routineMergeRate {
		if !allowed(k[0], k[1]) {
			delete(s.routineMergeRate, k)
		}
	}
}

func (s *Set) routine(repo, name string) string {
	if s.repository(repo) == other {
		return other
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if slices.Contains(s.routines[strings.ToLower(repo)], name) {
		return name
	}
	return other
}

// RoutineRun records an ended upkeep routine task and its USD spend, bounded by repository,
// configured routine name, trigger kind, and closed task outcome. Nil-safe.
func (s *Set) RoutineRun(ctx context.Context, repository, routine, trigger, outcome string, usd float64) {
	if s == nil {
		return
	}
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd < 0 {
		usd = 0
	}
	repoAttr := attribute.String("repository", s.repository(repository))
	routineAttr := attribute.String("routine", s.routine(repository, routine))
	outcomeAttr := attribute.String("outcome", oneOf(outcome, taskOutcomes()))
	s.routineRuns.Add(ctx, 1, metric.WithAttributes(
		repoAttr,
		routineAttr,
		attribute.String("trigger", oneOf(trigger, routineTriggers())),
		outcomeAttr,
	))
	s.routineUSD.Add(ctx, usd, metric.WithAttributes(repoAttr, routineAttr, outcomeAttr))
}

// RoutineSkip records a skipped upkeep routine tick, bounded by repository, configured routine
// name and closed skip reason. Nil-safe.
func (s *Set) RoutineSkip(ctx context.Context, repository, routine, reason string) {
	if s == nil {
		return
	}
	s.routineSkips.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("routine", s.routine(repository, routine)),
		attribute.String("reason", oneOf(reason, routineSkipReasons())),
	))
}

// RoutineSuggestion records what became of a suggested routine, by its kind of check. Nil-safe.
func (s *Set) RoutineSuggestion(ctx context.Context, kind, result string) {
	if s == nil {
		return
	}
	s.routineSuggested.Add(ctx, 1, metric.WithAttributes(
		attribute.String("kind", oneOf(kind, routineSuggestionKinds())),
		attribute.String("result", oneOf(result, []string{"offered", "set_up", "put_off"})),
	))
}

// RoutinePromptRead records a repo-owned routine prompt and optional Agent Skill load outcome,
// bounded by repository, configured routine name and closed outcome. Nil-safe.
func (s *Set) RoutinePromptRead(ctx context.Context, repository, routine, outcome string) {
	if s == nil {
		return
	}
	s.routinePromptReads.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("routine", s.routine(repository, routine)),
		attribute.String("outcome", oneOf(outcome, routinePromptReadOutcomes())),
	))
}

// RoutineConfigWrite records a UI routine configuration write attempt, bounded by repository and
// closed outcome. Nil-safe.
func (s *Set) RoutineConfigWrite(ctx context.Context, repository, outcome string) {
	if s == nil {
		return
	}
	s.routineConfigWrite.Add(ctx, 1, metric.WithAttributes(
		attribute.String("repository", s.repository(repository)),
		attribute.String("outcome", oneOf(outcome, routineConfigWriteOutcomes())),
	))
}

// RoutinePaused records whether an upkeep routine is currently paused (1 or 0). Nil-safe.
func (s *Set) RoutinePaused(_ context.Context, repository, routine string, paused bool) {
	if s == nil {
		return
	}
	r, rt := s.repository(repository), s.routine(repository, routine)
	v := int64(0)
	if paused {
		v = 1
	}
	s.routineMu.Lock()
	defer s.routineMu.Unlock()
	if s.routinePaused == nil {
		s.routinePaused = map[[2]string]int64{}
	}
	s.routinePaused[[2]string{r, rt}] = v
}

// RoutineMergeRate records an upkeep routine's rolling merge rate clamped to [0, 1]. NaN and
// infinite values are ignored. Nil-safe.
func (s *Set) RoutineMergeRate(_ context.Context, repository, routine string, rate float64) {
	if s == nil || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return
	}
	rate = min(max(rate, 0), 1)
	r, rt := s.repository(repository), s.routine(repository, routine)
	s.routineMu.Lock()
	defer s.routineMu.Unlock()
	if s.routineMergeRate == nil {
		s.routineMergeRate = map[[2]string]float64{}
	}
	s.routineMergeRate[[2]string{r, rt}] = rate
}

// PREvidenceSync counts one pull request Evidence comment sync by closed outcome: posted, updated,
// unchanged, stale or error. Nil-safe.
func (s *Set) PREvidenceSync(ctx context.Context, outcome string) {
	if s == nil {
		return
	}
	s.prEvidenceSyncs.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", oneOf(outcome, prEvidenceSyncOutcomes()))))
}
