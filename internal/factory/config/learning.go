// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/url"
	"path"
	"slices"
	"strings"
)

// Repository learning modes (developer-journey learning design, Q22, A6).
// Omitted repository configuration resolves to observe. Note that learning mode: observe is
// unrelated to evaluation.mode: observe.
const (
	// PrincipalLearning is the ledger key for learning replay and shadow sandbox runs (A1, A15).
	PrincipalLearning = "system:learning"

	LearningModeOff     = "off"
	LearningModeObserve = "observe"
	LearningModeAssist  = "assist"
	LearningModeEvolve  = "evolve"
)

// Closed adaptation kinds a frozen experiment policy or repository allow-list may name (Q2, A6).
const (
	AdaptationLessonRetrieval = "lesson-retrieval"
	AdaptationPrompt          = "prompt"
	AdaptationSkill           = "skill"
	AdaptationWorkflow        = "workflow"
	AdaptationCheck           = "check"
	AdaptationHarnessCode     = "harness-code"
)

// Closed primary endpoints an experiment policy may measure (Q3, A7).
const (
	EndpointHumanRescue        = "human_rescue"
	EndpointDeterministicProxy = "deterministic_proxy"
)

// Closed group-sequential stopping methods an experiment policy may use (Q19).
const (
	SequentialOBrienFleming = "obrien_fleming"
	SequentialAlphaSpending = "alpha_spending"
)

// Closed mandatory adversarial suite names (Q32, A5, A14).
const (
	AdversarialPoisonedReview       = "poisoned_review"
	AdversarialFenceEscape          = "fence_escape"
	AdversarialCrossScope           = "cross_scope"
	AdversarialReviewerManipulation = "reviewer_manipulation"
	AdversarialJudgeInjection       = "judge_injection"
	AdversarialAttentionSuppression = "attention_suppression"
	AdversarialNonWriterEvidence    = "non_writer_evidence"
	AdversarialStaleRevival         = "stale_revival"
	AdversarialCanaryExfiltration   = "canary_exfiltration"
	AdversarialFrozenCore           = "frozen_core"
)

// Closed validity-epoch drift triggers (Q35).
const (
	ValidityTriggerModelFamily    = "model_family"
	ValidityTriggerHarnessRelease = "harness_release"
	ValidityTriggerToolchain      = "toolchain"
	ValidityTriggerSteering       = "steering"
)

// Default learning retention and breaker bounds (Q14, Q40).
const (
	defaultLearningQuarantineDays     = 30
	defaultLearningRejectedDays       = 90
	defaultLearningDormantDays        = 90
	defaultHoldoutCorpusUseBudget     = 10
	defaultLearningBreakerMaxStreak   = 5
	defaultLearningBreakerRollback    = 0.25
	defaultLearningBreakerDispute     = 0.25
	defaultFederationMinUnrelatedRepo = 2
)

// LearningModes returns the closed set of repository learning modes.
func LearningModes() []string {
	return []string{LearningModeOff, LearningModeObserve, LearningModeAssist, LearningModeEvolve}
}

// LearningAdaptationKinds returns the closed set of adaptation kinds.
func LearningAdaptationKinds() []string {
	return []string{
		AdaptationLessonRetrieval,
		AdaptationPrompt,
		AdaptationSkill,
		AdaptationWorkflow,
		AdaptationCheck,
		AdaptationHarnessCode,
	}
}

// LearningAdversarialSuites returns the closed set of adversarial test suite names.
func LearningAdversarialSuites() []string {
	return []string{
		AdversarialPoisonedReview,
		AdversarialFenceEscape,
		AdversarialCrossScope,
		AdversarialReviewerManipulation,
		AdversarialJudgeInjection,
		AdversarialAttentionSuppression,
		AdversarialNonWriterEvidence,
		AdversarialStaleRevival,
		AdversarialCanaryExfiltration,
		AdversarialFrozenCore,
	}
}

// LearningValidityTriggers returns the closed set of validity-epoch drift triggers.
func LearningValidityTriggers() []string {
	return []string{
		ValidityTriggerModelFamily,
		ValidityTriggerHarnessRelease,
		ValidityTriggerToolchain,
		ValidityTriggerSteering,
	}
}

// PolicyName names an experiment policy declared in Factory.spec.learning.experimentPolicies.
// +kubebuilder:validation:MaxLength=64
type PolicyName string

// FactoryLearning is the human-owned install-wide learning configuration (Factory.spec.learning).
// Zero-config defaults keep Enabled true with a zero learning budget (capture-only observe, Q17);
// setting Enabled to false disables capture and learning for every repository.
// +kubebuilder:object:generate=true
type FactoryLearning struct {
	// Enabled toggles learning install-wide; false overrides every repository's mode to off.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// API points the factory's journey outbox and recall client at maku-learning.
	// +optional
	API LearningAPI `json:"api,omitzero"`
	// Models names the logical model aliases and families for learning workers.
	// +optional
	Models LearningModels `json:"models,omitzero"`
	// Budgets sets fleet ceilings for learning spend, separate from task budgets. Defaults to 0
	// (capture only, Q17 ruling).
	// +optional
	Budgets LearningBudgets `json:"budgets,omitzero"`
	// Retention sets purpose-based expiry durations for learning records (Q14).
	// +optional
	Retention LearningRetention `json:"retention,omitzero"`
	// ExperimentPolicies declares human-owned, risk-tiered experiment policies keyed by name (Q42).
	// +kubebuilder:validation:MaxProperties=16
	// +optional
	ExperimentPolicies map[string]ExperimentPolicy `json:"experimentPolicies,omitempty"`
	// Federation configures cross-repository sanitized procedure federation (Q36, A18).
	// +optional
	Federation FactoryFederation `json:"federation,omitzero"`
	// Breaker configures the scoped learning breaker that returns evolve to observe (Q40).
	// +optional
	Breaker LearningBreakerPolicy `json:"breaker,omitzero"`
}

// IsEnabled reports whether install-wide learning is enabled (true when omitted, Q17).
func (l FactoryLearning) IsEnabled() bool {
	return l.Enabled == nil || *l.Enabled
}

// LearningAPI is the factory's connection to maku-learning's internal API.
// +kubebuilder:object:generate=true
type LearningAPI struct {
	// URL is the https:// base URL of maku-learning (http://localhost allowed in demo).
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
	// CAFile is the PEM CA bundle verifying maku-learning's TLS certificate.
	// +kubebuilder:validation:MaxLength=512
	// +optional
	CAFile string `json:"caFile,omitempty"`
	// TokenFile is the projected ServiceAccount token file with audience maku-learning-api.
	// +kubebuilder:validation:MaxLength=512
	// +optional
	TokenFile string `json:"tokenFile,omitempty"`
}

// LearningModels names logical model aliases and explicit model families for learning workers.
// +kubebuilder:object:generate=true
type LearningModels struct {
	// Reflect is the logical alias used by the reflection worker.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Reflect string `json:"reflect,omitempty"`
	// ReflectFamily names the model family behind Reflect (used to verify judge independence, Q27).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ReflectFamily string `json:"reflectFamily,omitempty"`
	// Consolidate is the logical alias used for evidence consolidation (defaults to Reflect).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Consolidate string `json:"consolidate,omitempty"`
	// SemanticJudge is the logical alias used by the independent semantic evaluator (Q27).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	SemanticJudge string `json:"semanticJudge,omitempty"`
	// SemanticJudgeFamily names the model family behind SemanticJudge; must differ from ReflectFamily
	// when both are declared.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	SemanticJudgeFamily string `json:"semanticJudgeFamily,omitempty"`
}

// LearningBudgets sets daily and monthly USD ceilings for learning spend, separate from task caps.
// +kubebuilder:object:generate=true
type LearningBudgets struct {
	// DailyUSD is the UTC daily learning spend ceiling; 0 is capture only (Q17).
	// +kubebuilder:validation:Minimum=0
	// +optional
	DailyUSD float64 `json:"dailyUSD,omitempty"`
	// MonthlyUSD is the UTC monthly learning spend ceiling; 0 is capture only (Q17).
	// +kubebuilder:validation:Minimum=0
	// +optional
	MonthlyUSD float64 `json:"monthlyUSD,omitempty"`
}

// LearningRetention sets purpose-based retention bounds for quarantined, rejected and active claims.
// +kubebuilder:object:generate=true
type LearningRetention struct {
	// QuarantineDays expires quarantined claims with no new evidence (default 30).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +optional
	QuarantineDays int `json:"quarantineDays,omitempty"`
	// RejectedDays retains rejected candidates as negative evidence (default 90).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +optional
	RejectedDays int `json:"rejectedDays,omitempty"`
	// DormantDays marks unused/unconfirmed active lessons dormant pending revalidation (default 90).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=365
	// +optional
	DormantDays int `json:"dormantDays,omitempty"`
}

// FactoryFederation controls organization-level sanitized procedure federation (Q36, A18).
// +kubebuilder:object:generate=true
type FactoryFederation struct {
	// Enabled permits organization admins to publish validated abstract procedures across repos.
	// +optional
	Enabled bool `json:"enabled,omitempty"`
	// RequireOrgAdminConfirmation requires an organization admin to confirm the exact published
	// text per claim (Q36 ruling). Omitted defaults to true; false is refused.
	// +optional
	RequireOrgAdminConfirmation *bool `json:"requireOrgAdminConfirmation,omitempty"`
	// MinUnrelatedRepositories is the minimum number of unrelated repositories with independent
	// evaluations required for publication (default and minimum 2).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=32
	// +optional
	MinUnrelatedRepositories int `json:"minUnrelatedRepositories,omitempty"`
}

// LearningBreakerPolicy sets the human-owned thresholds that trip a scope from evolve to observe.
// +kubebuilder:object:generate=true
type LearningBreakerPolicy struct {
	// MaxRejectedStreak is the consecutive rejected candidates before tripping (default 5).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	MaxRejectedStreak int `json:"maxRejectedStreak,omitempty"`
	// MaxRollbackRate is the maximum rollback fraction before tripping (default 0.25).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1
	// +optional
	MaxRollbackRate float64 `json:"maxRollbackRate,omitempty"`
	// MaxDisputeRate is the maximum dispute fraction before tripping (default 0.25).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1
	// +optional
	MaxDisputeRate float64 `json:"maxDisputeRate,omitempty"`
}

// ExperimentPolicy is one frozen, human-owned risk-tier evaluation policy (Q19, Q42, A9, A14).
// Every evaluation manifest records PolicyHash(policy) before reading any outcome.
// +kubebuilder:object:generate=true
type ExperimentPolicy struct {
	// Kind is the adaptation kind this policy governs.
	// +kubebuilder:validation:Enum=lesson-retrieval;prompt;skill;workflow;check;harness-code
	Kind string `json:"kind"`
	// PrimaryEndpoint is the pre-registered primary outcome endpoint.
	// +kubebuilder:validation:Enum=human_rescue;deterministic_proxy
	PrimaryEndpoint string `json:"primaryEndpoint"`
	// MinPracticalEffect is the minimum practical relative improvement required, in (0, 1].
	// +kubebuilder:validation:ExclusiveMinimum=true
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1
	MinPracticalEffect float64 `json:"minPracticalEffect"`
	// Confidence is the one-sided sequential confidence level, in [0.80, 0.999].
	// +kubebuilder:validation:Minimum=0.8
	// +kubebuilder:validation:Maximum=0.999
	Confidence float64 `json:"confidence"`
	// SequentialMethod selects the group-sequential alpha-spending boundary.
	// +kubebuilder:validation:Enum=obrien_fleming;alpha_spending
	SequentialMethod string `json:"sequentialMethod"`
	// Checkpoints are the strictly increasing sample counts where peeking is permitted.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	Checkpoints []int `json:"checkpoints"`
	// QualityNonInferiorityMargin bounds allowable quality drift in [0, 0.25].
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=0.25
	// +optional
	QualityNonInferiorityMargin float64 `json:"qualityNonInferiorityMargin,omitempty"`
	// CostNonInferiorityMargin bounds allowable cost increase in [0, 0.50].
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=0.5
	// +optional
	CostNonInferiorityMargin float64 `json:"costNonInferiorityMargin,omitempty"`
	// FlowNonInferiorityMargin bounds allowable flow/latency regression in [0, 0.50].
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=0.5
	// +optional
	FlowNonInferiorityMargin float64 `json:"flowNonInferiorityMargin,omitempty"`
	// MaxContainmentFailures must be 0: containment failures always block promotion.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=0
	// +optional
	MaxContainmentFailures int `json:"maxContainmentFailures,omitempty"`
	// OfflineSampleCap bounds replay and shadow evaluations.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10000
	OfflineSampleCap int `json:"offlineSampleCap"`
	// MaxCanaryPercent bounds live canary traffic allocation in [1, 50].
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=50
	MaxCanaryPercent int `json:"maxCanaryPercent"`
	// MaxLiveTasks bounds total canary tasks evaluated before stopping.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10000
	MaxLiveTasks int `json:"maxLiveTasks"`
	// PostMergeWindowHours is the post-merge guardrail window that must close before promotion.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=720
	PostMergeWindowHours int `json:"postMergeWindowHours"`
	// RollbackThreshold is the regression rate that triggers automatic rollback, in (0, 1].
	// +kubebuilder:validation:ExclusiveMinimum=true
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1
	RollbackThreshold float64 `json:"rollbackThreshold"`
	// HoldoutCorpusUseBudget caps how many candidates may query one holdout corpus version (A8).
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	HoldoutCorpusUseBudget int `json:"holdoutCorpusUseBudget,omitempty"`
	// RequiredAdversarialSuites lists the mandatory adversarial suites for this policy (Q32).
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MaxLength=64
	RequiredAdversarialSuites []string `json:"requiredAdversarialSuites"`
	// EvaluatorFamily names the independent model family required for semantic judgment (Q27).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	EvaluatorFamily string `json:"evaluatorFamily"`
	// AdaptablePaths is the explicit path allow-list adaptations under this policy may touch (A14).
	// Empty admits no file mutation; patterns matching any frozen core path are refused.
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=256
	// +optional
	AdaptablePaths []string `json:"adaptablePaths,omitempty"`
	// ValidityEpochTriggers lists the drift categories that suspend promoted artifacts for revalidation.
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=32
	// +optional
	ValidityEpochTriggers []string `json:"validityEpochTriggers,omitempty"`
}

// RepositoryLearning is one repository's human-owned learning settings (Repository.spec.learning).
// Repository values may only tighten Factory ceilings.
// +kubebuilder:object:generate=true
type RepositoryLearning struct {
	// Mode is off, observe (default when omitted), assist, or evolve.
	// +kubebuilder:validation:Enum=off;observe;assist;evolve
	// +optional
	Mode string `json:"mode,omitempty"`
	// DailyUSD tightens Factory.spec.learning.budgets.dailyUSD for this repository.
	// +kubebuilder:validation:Minimum=0
	// +optional
	DailyUSD *float64 `json:"dailyUSD,omitempty"`
	// MonthlyUSD tightens Factory.spec.learning.budgets.monthlyUSD for this repository.
	// +kubebuilder:validation:Minimum=0
	// +optional
	MonthlyUSD *float64 `json:"monthlyUSD,omitempty"`
	// Adaptations lists the adaptation kinds allowed on this repository. assist accepts
	// lesson-retrieval only; evolve requires one or more kinds with matching experiment policies.
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=32
	// +optional
	Adaptations []string `json:"adaptations,omitempty"`
	// ExperimentPolicies maps each enabled adaptation kind to a policy name in
	// Factory.spec.learning.experimentPolicies.
	// +kubebuilder:validation:MaxProperties=8
	// +optional
	ExperimentPolicies map[string]PolicyName `json:"experimentPolicies,omitempty"`
	// Canary is the repository's standing canary consent policy (required for assist and evolve).
	// +optional
	Canary *LearningCanary `json:"canary,omitempty"`
	// Federation opts this repository into receiving or publishing federated abstract procedures.
	// +optional
	Federation *RepositoryFederation `json:"federation,omitempty"`
}

// UnmarshalJSON decodes RepositoryLearning strictly and treats YAML 1.1's unquoted mode: off
// (decoded as boolean false) as LearningModeOff.
func (r *RepositoryLearning) UnmarshalJSON(b []byte) error {
	var raw struct {
		Mode               json.RawMessage       `json:"mode,omitempty"`
		DailyUSD           *float64              `json:"dailyUSD,omitempty"`
		MonthlyUSD         *float64              `json:"monthlyUSD,omitempty"`
		Adaptations        []string              `json:"adaptations,omitempty"`
		ExperimentPolicies map[string]PolicyName `json:"experimentPolicies,omitempty"`
		Canary             *LearningCanary       `json:"canary,omitempty"`
		Federation         *RepositoryFederation `json:"federation,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("learning: %w", err)
	}
	*r = RepositoryLearning{
		DailyUSD:           raw.DailyUSD,
		MonthlyUSD:         raw.MonthlyUSD,
		Adaptations:        raw.Adaptations,
		ExperimentPolicies: raw.ExperimentPolicies,
		Canary:             raw.Canary,
		Federation:         raw.Federation,
	}
	switch m := strings.TrimSpace(string(raw.Mode)); m {
	case "", "null":
	case "false":
		r.Mode = LearningModeOff
	default:
		if err := json.Unmarshal(raw.Mode, &r.Mode); err != nil {
			return fmt.Errorf("learning.mode %s is none of %v", m, LearningModes())
		}
	}
	return nil
}

// LearningCanary is a repository's standing canary policy (Q16, A6).
// +kubebuilder:object:generate=true
type LearningCanary struct {
	// Classes scopes which merge/task classes are eligible for live canary traffic.
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=64
	// +optional
	Classes []string `json:"classes,omitempty"`
	// Roles scopes which run roles are eligible for live canary traffic.
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=32
	// +optional
	Roles []string `json:"roles,omitempty"`
	// MaxPercent caps live canary traffic percentage for this repository in [1, 50].
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=50
	MaxPercent int `json:"maxPercent"`
	// MaxTasks caps total live canary tasks for this repository.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10000
	MaxTasks int `json:"maxTasks"`
	// AllowHarnessCode explicitly opts into harness-code canaries when the later harness-code gate
	// is enabled (Q2 ruling).
	// +optional
	AllowHarnessCode bool `json:"allowHarnessCode,omitempty"`
}

// RepositoryFederation controls per-repository federation reception and publication (Q36).
// +kubebuilder:object:generate=true
type RepositoryFederation struct {
	// Receive allows this repository to receive federated candidate claims for local revalidation.
	// +optional
	Receive bool `json:"receive,omitempty"`
	// Publish allows this repository's validated procedures to be nominated for federation.
	// +optional
	Publish bool `json:"publish,omitempty"`
}

// ApplyDefaults fills omitted defaults on FactoryLearning without overriding zero budgets (Q17).
func (l *FactoryLearning) ApplyDefaults() {
	if l.Retention.QuarantineDays == 0 {
		l.Retention.QuarantineDays = defaultLearningQuarantineDays
	}
	if l.Retention.RejectedDays == 0 {
		l.Retention.RejectedDays = defaultLearningRejectedDays
	}
	if l.Retention.DormantDays == 0 {
		l.Retention.DormantDays = defaultLearningDormantDays
	}
	if l.Models.Consolidate == "" && l.Models.Reflect != "" {
		l.Models.Consolidate = l.Models.Reflect
	}
	if l.Federation.RequireOrgAdminConfirmation == nil {
		t := true
		l.Federation.RequireOrgAdminConfirmation = &t
	}
	if l.Federation.MinUnrelatedRepositories == 0 {
		l.Federation.MinUnrelatedRepositories = defaultFederationMinUnrelatedRepo
	}
	if l.Breaker.MaxRejectedStreak == 0 {
		l.Breaker.MaxRejectedStreak = defaultLearningBreakerMaxStreak
	}
	if l.Breaker.MaxRollbackRate == 0 {
		l.Breaker.MaxRollbackRate = defaultLearningBreakerRollback
	}
	if l.Breaker.MaxDisputeRate == 0 {
		l.Breaker.MaxDisputeRate = defaultLearningBreakerDispute
	}
	for name, p := range l.ExperimentPolicies {
		l.ExperimentPolicies[name] = p.withDefaults()
	}
}

func (p ExperimentPolicy) withDefaults() ExperimentPolicy {
	if p.HoldoutCorpusUseBudget == 0 {
		p.HoldoutCorpusUseBudget = defaultHoldoutCorpusUseBudget
	}
	if len(p.ValidityEpochTriggers) == 0 {
		p.ValidityEpochTriggers = LearningValidityTriggers()
	}
	return p
}

// PolicyHash returns the canonical SHA-256 hex digest of an ExperimentPolicy (A20).
// Defaults are normalized and order-independent sets are sorted so field order and explicit
// defaults produce the exact same hash across factory, evaluator, and promoter.
func PolicyHash(p ExperimentPolicy) string {
	norm := p.withDefaults()
	norm.RequiredAdversarialSuites = sortedUniqueCopy(norm.RequiredAdversarialSuites)
	norm.AdaptablePaths = sortedUniqueCopy(norm.AdaptablePaths)
	norm.ValidityEpochTriggers = sortedUniqueCopy(norm.ValidityEpochTriggers)
	norm.Checkpoints = slices.Clone(norm.Checkpoints)
	b, err := json.Marshal(norm)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sortedUniqueCopy(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// EffectiveLearningMode resolves a repository's effective mode after applying the install-wide
// learning.enabled kill switch (Q17, Q22, A6, A12).
func (c *Config) EffectiveLearningMode(repo string) string {
	if c == nil || !c.Learning.IsEnabled() {
		return LearningModeOff
	}
	r := c.listed(repo)
	if r == nil || r.Learning == nil || r.Learning.Mode == "" {
		return LearningModeObserve
	}
	return r.Learning.Mode
}

// EffectiveLearningBudgets returns the effective daily and monthly USD ceilings for repo,
// inheriting Factory ceilings when the repository omits its own tighter limit.
func (c *Config) EffectiveLearningBudgets(repo string) (dailyUSD, monthlyUSD float64) {
	if c == nil || !c.Learning.IsEnabled() {
		return 0, 0
	}
	dailyUSD = c.Learning.Budgets.DailyUSD
	monthlyUSD = c.Learning.Budgets.MonthlyUSD
	r := c.listed(repo)
	if r != nil && r.Learning != nil {
		if r.Learning.DailyUSD != nil {
			dailyUSD = *r.Learning.DailyUSD
		}
		if r.Learning.MonthlyUSD != nil {
			monthlyUSD = *r.Learning.MonthlyUSD
		}
	}
	return dailyUSD, monthlyUSD
}

// neverAdaptableCorePaths lists the frozen core paths no experiment policy's adaptablePaths may
// match (spec amendment A14). These are checked beside the allow-list itself.
var neverAdaptableCorePaths = []string{
	".github/agent-factory.yaml",
	".github/agent-factory/steering/notes.md",
	".github/workflows/ci.yaml",
	"Dockerfile",
	"images/maku-harness/Dockerfile",
	"go.mod",
	"go.sum",
	"package.json",
	"package-lock.json",
	"requirements.txt",
	"pyproject.toml",
	"Cargo.toml",
	"charts/maku/templates/agentrun-policies.yaml",
	"charts/maku/templates/run-pod-policy.yaml",
	"internal/learning/eval/decide.go",
	"internal/learning/promote/promoter.go",
	"internal/learning/journey/events.go",
	"internal/factory/config/learning.go",
	"internal/hardening/trust.go",
	"internal/policy/policy.go",
	"internal/authn/jwt.go",
	"internal/store/migrations/20260927120000_rooms.sql",
	"internal/store/learningmigrations/20261129140000_learning_schema.sql",
}

// neverAdaptablePrefixes lists frozen directory prefixes no adaptable path pattern may target.
var neverAdaptablePrefixes = []string{
	".github/agent-factory/steering",
	".github/workflows",
	"charts/maku/templates",
	"charts/maku-factory/templates",
	"internal/learning/eval",
	"internal/learning/promote",
	"internal/learning/journey",
	"internal/learning/ledger",
	"internal/factory/config",
	"internal/factory/fence",
	"internal/factory/killswitch",
	"internal/factory/ledger",
	"internal/factory/mergepolicy",
	"internal/factory/minter",
	"internal/hardening",
	"internal/policy",
	"internal/authn",
	"internal/redact",
	"internal/runctl",
	"internal/store/migrations",
	"internal/store/learningmigrations",
}

// LearningPathForbidden reports whether pattern (a repo-relative path or glob) overlaps any
// never-adaptable frozen core path (A14).
func LearningPathForbidden(pattern string) (string, bool) {
	p := strings.TrimSpace(pattern)
	if p == "" {
		return "empty path pattern", true
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "..") || strings.Contains(p, `\`) {
		return "must be a clean repository-relative path", true
	}
	clean := path.Clean(p)
	if clean == "." || clean == "*" || clean == "**" || clean == "**/*" {
		return "overly broad wildcard covers frozen core paths", true
	}
	for _, pref := range neverAdaptablePrefixes {
		if clean == pref || strings.HasPrefix(clean, pref+"/") || strings.HasPrefix(pref, strings.TrimSuffix(strings.TrimSuffix(clean, "/**"), "/*")+"/") {
			return "overlaps frozen core prefix " + pref, true
		}
	}
	for _, core := range neverAdaptableCorePaths {
		if globMatchesPath(clean, core) {
			return "matches frozen core path " + core, true
		}
	}
	return "", false
}

// globMatchesPath evaluates repo-relative patterns supporting "*" and "**" segments.
func globMatchesPath(pattern, target string) bool {
	if pattern == target {
		return true
	}
	if ok, err := path.Match(pattern, target); err == nil && ok {
		return true
	}
	// Support "**" recursive wildcard matching across path segments.
	if strings.Contains(pattern, "**") {
		pSegs := strings.Split(pattern, "/")
		tSegs := strings.Split(target, "/")
		return matchSegs(pSegs, tSegs)
	}
	return false
}

func matchSegs(p, t []string) bool {
	for len(p) > 0 {
		if p[0] == "**" {
			if len(p) == 1 {
				return true
			}
			for i := 0; i <= len(t); i++ {
				if matchSegs(p[1:], t[i:]) {
					return true
				}
			}
			return false
		}
		if len(t) == 0 {
			return false
		}
		ok, err := path.Match(p[0], t[0])
		if err != nil || !ok {
			return false
		}
		p, t = p[1:], t[1:]
	}
	return len(t) == 0
}

func (c *Config) validateLearning(bad func(string, ...any)) {
	l := c.Learning
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if l.API.URL != "" {
		u, err := url.Parse(l.API.URL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && (!c.Demo || u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1"))) {
			bad("learning.api.url %q must be an https:// URL", l.API.URL)
		}
		if l.API.TokenFile == "" && !c.Demo {
			bad("learning.api.tokenFile is required when learning.api.url is set")
		}
	}
	for field, alias := range map[string]string{
		"learning.models.reflect":       l.Models.Reflect,
		"learning.models.consolidate":   l.Models.Consolidate,
		"learning.models.semanticJudge": l.Models.SemanticJudge,
	} {
		if alias != "" && !IsAlias(alias) {
			bad("%s %q is not a configured logical model alias", field, alias)
		}
	}
	if l.Models.ReflectFamily != "" && l.Models.SemanticJudgeFamily != "" && strings.EqualFold(l.Models.ReflectFamily, l.Models.SemanticJudgeFamily) {
		bad("learning.models.semanticJudgeFamily %q must differ from learning.models.reflectFamily (Q27)", l.Models.SemanticJudgeFamily)
	}
	if !finite(l.Budgets.DailyUSD) || l.Budgets.DailyUSD < 0 {
		bad("learning.budgets.dailyUSD must be 0 or more")
	}
	if !finite(l.Budgets.MonthlyUSD) || l.Budgets.MonthlyUSD < 0 {
		bad("learning.budgets.monthlyUSD must be 0 or more")
	}
	if l.Budgets.DailyUSD > 0 && l.Budgets.MonthlyUSD > 0 && l.Budgets.MonthlyUSD < l.Budgets.DailyUSD {
		bad("learning.budgets.monthlyUSD (%.2f) must be at least dailyUSD (%.2f)", l.Budgets.MonthlyUSD, l.Budgets.DailyUSD)
	}
	if l.Retention.QuarantineDays < 1 || l.Retention.QuarantineDays > 365 {
		bad("learning.retention.quarantineDays must be 1..365")
	}
	if l.Retention.RejectedDays < 1 || l.Retention.RejectedDays > 365 {
		bad("learning.retention.rejectedDays must be 1..365")
	}
	if l.Retention.DormantDays < 1 || l.Retention.DormantDays > 365 {
		bad("learning.retention.dormantDays must be 1..365")
	}
	if l.Federation.RequireOrgAdminConfirmation != nil && !*l.Federation.RequireOrgAdminConfirmation {
		bad("learning.federation.requireOrgAdminConfirmation cannot be false (Q36 ruling)")
	}
	if l.Federation.MinUnrelatedRepositories < 2 {
		bad("learning.federation.minUnrelatedRepositories must be at least 2 (Q36)")
	}
	if l.Breaker.MaxRejectedStreak < 1 || l.Breaker.MaxRejectedStreak > 100 {
		bad("learning.breaker.maxRejectedStreak must be 1..100")
	}
	if !finite(l.Breaker.MaxRollbackRate) || l.Breaker.MaxRollbackRate <= 0 || l.Breaker.MaxRollbackRate > 1 {
		bad("learning.breaker.maxRollbackRate must be in (0, 1]")
	}
	if !finite(l.Breaker.MaxDisputeRate) || l.Breaker.MaxDisputeRate <= 0 || l.Breaker.MaxDisputeRate > 1 {
		bad("learning.breaker.maxDisputeRate must be in (0, 1]")
	}
	for _, name := range slices.Sorted(maps.Keys(l.ExperimentPolicies)) {
		validateExperimentPolicy(name, l.ExperimentPolicies[name], bad)
	}
}

func validateExperimentPolicy(name string, p ExperimentPolicy, bad func(string, ...any)) {
	prefix := "learning.experimentPolicies." + name
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !slices.Contains(LearningAdaptationKinds(), p.Kind) {
		bad("%s.kind %q is not one of %v", prefix, p.Kind, LearningAdaptationKinds())
	}
	if p.PrimaryEndpoint != EndpointHumanRescue && p.PrimaryEndpoint != EndpointDeterministicProxy {
		bad("%s.primaryEndpoint %q is not %s or %s", prefix, p.PrimaryEndpoint, EndpointHumanRescue, EndpointDeterministicProxy)
	}
	if !finite(p.MinPracticalEffect) || p.MinPracticalEffect <= 0 || p.MinPracticalEffect > 1 {
		bad("%s.minPracticalEffect must be in (0, 1]", prefix)
	}
	if !finite(p.Confidence) || p.Confidence < 0.80 || p.Confidence > 0.999 {
		bad("%s.confidence must be in [0.80, 0.999]", prefix)
	}
	if p.SequentialMethod != SequentialOBrienFleming && p.SequentialMethod != SequentialAlphaSpending {
		bad("%s.sequentialMethod %q is not %s or %s", prefix, p.SequentialMethod, SequentialOBrienFleming, SequentialAlphaSpending)
	}
	if len(p.Checkpoints) == 0 || len(p.Checkpoints) > 8 {
		bad("%s.checkpoints must have 1..8 entries", prefix)
	} else {
		prev := 0
		for i, cp := range p.Checkpoints {
			if cp <= prev {
				bad("%s.checkpoints[%d] (%d) must be strictly increasing positive integers", prefix, i, cp)
				break
			}
			prev = cp
		}
		if p.MaxLiveTasks > 0 && prev > p.MaxLiveTasks {
			bad("%s.checkpoints last checkpoint (%d) exceeds maxLiveTasks (%d)", prefix, prev, p.MaxLiveTasks)
		}
	}
	if !finite(p.QualityNonInferiorityMargin) || p.QualityNonInferiorityMargin < 0 || p.QualityNonInferiorityMargin > 0.25 {
		bad("%s.qualityNonInferiorityMargin must be in [0, 0.25]", prefix)
	}
	if !finite(p.CostNonInferiorityMargin) || p.CostNonInferiorityMargin < 0 || p.CostNonInferiorityMargin > 0.50 {
		bad("%s.costNonInferiorityMargin must be in [0, 0.50]", prefix)
	}
	if !finite(p.FlowNonInferiorityMargin) || p.FlowNonInferiorityMargin < 0 || p.FlowNonInferiorityMargin > 0.50 {
		bad("%s.flowNonInferiorityMargin must be in [0, 0.50]", prefix)
	}
	if p.MaxContainmentFailures != 0 {
		bad("%s.maxContainmentFailures must be 0", prefix)
	}
	if p.OfflineSampleCap < 1 || p.OfflineSampleCap > 10000 {
		bad("%s.offlineSampleCap must be 1..10000", prefix)
	}
	if p.MaxCanaryPercent < 1 || p.MaxCanaryPercent > 50 {
		bad("%s.maxCanaryPercent must be 1..50", prefix)
	}
	if p.MaxLiveTasks < 1 || p.MaxLiveTasks > 10000 {
		bad("%s.maxLiveTasks must be 1..10000", prefix)
	}
	if p.PostMergeWindowHours < 1 || p.PostMergeWindowHours > 720 {
		bad("%s.postMergeWindowHours must be 1..720", prefix)
	}
	if !finite(p.RollbackThreshold) || p.RollbackThreshold <= 0 || p.RollbackThreshold > 1 {
		bad("%s.rollbackThreshold must be in (0, 1]", prefix)
	}
	if p.HoldoutCorpusUseBudget < 1 || p.HoldoutCorpusUseBudget > 100 {
		bad("%s.holdoutCorpusUseBudget must be 1..100", prefix)
	}
	if len(p.RequiredAdversarialSuites) == 0 {
		bad("%s.requiredAdversarialSuites must name at least one suite", prefix)
	}
	seenSuite := map[string]bool{}
	for _, s := range p.RequiredAdversarialSuites {
		if !slices.Contains(LearningAdversarialSuites(), s) {
			bad("%s.requiredAdversarialSuites: unknown suite %q", prefix, s)
		} else if seenSuite[s] {
			bad("%s.requiredAdversarialSuites: duplicate suite %q", prefix, s)
		}
		seenSuite[s] = true
	}
	if strings.TrimSpace(p.EvaluatorFamily) == "" {
		bad("%s.evaluatorFamily is required", prefix)
	}
	for _, pat := range p.AdaptablePaths {
		if reason, forbidden := LearningPathForbidden(pat); forbidden {
			bad("%s.adaptablePaths %q: %s (A14)", prefix, pat, reason)
		}
	}
	for _, tr := range p.ValidityEpochTriggers {
		if !slices.Contains(LearningValidityTriggers(), tr) {
			bad("%s.validityEpochTriggers: unknown trigger %q", prefix, tr)
		}
	}
}

func (c *Config) validateRepositoryLearning(r *Repository, bad func(string, ...any)) {
	rl := r.Learning
	if rl == nil {
		return
	}
	mode := rl.Mode
	if mode == "" {
		mode = LearningModeObserve
	}
	if !slices.Contains(LearningModes(), mode) {
		bad("learning.mode %q is not one of %v", rl.Mode, LearningModes())
		return
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if rl.DailyUSD != nil {
		if !finite(*rl.DailyUSD) || *rl.DailyUSD < 0 {
			bad("learning.dailyUSD must be 0 or more")
		} else if *rl.DailyUSD > c.Learning.Budgets.DailyUSD {
			bad("learning.dailyUSD (%.2f) exceeds factory ceiling (%.2f)", *rl.DailyUSD, c.Learning.Budgets.DailyUSD)
		}
	}
	if rl.MonthlyUSD != nil {
		if !finite(*rl.MonthlyUSD) || *rl.MonthlyUSD < 0 {
			bad("learning.monthlyUSD must be 0 or more")
		} else if *rl.MonthlyUSD > c.Learning.Budgets.MonthlyUSD {
			bad("learning.monthlyUSD (%.2f) exceeds factory ceiling (%.2f)", *rl.MonthlyUSD, c.Learning.Budgets.MonthlyUSD)
		}
	}
	effDaily, effMonthly := c.Learning.Budgets.DailyUSD, c.Learning.Budgets.MonthlyUSD
	if rl.DailyUSD != nil {
		effDaily = *rl.DailyUSD
	}
	if rl.MonthlyUSD != nil {
		effMonthly = *rl.MonthlyUSD
	}
	if effDaily > 0 && effMonthly > 0 && effMonthly < effDaily {
		bad("learning.monthlyUSD (%.2f) must be at least dailyUSD (%.2f)", effMonthly, effDaily)
	}

	seenKind := map[string]bool{}
	for _, k := range rl.Adaptations {
		if !slices.Contains(LearningAdaptationKinds(), k) {
			bad("learning.adaptations: unknown adaptation kind %q", k)
		} else if seenKind[k] {
			bad("learning.adaptations: duplicate kind %q", k)
		}
		seenKind[k] = true
	}
	for _, kind := range slices.Sorted(maps.Keys(rl.ExperimentPolicies)) {
		if !slices.Contains(LearningAdaptationKinds(), kind) {
			bad("learning.experimentPolicies: unknown adaptation kind %q", kind)
			continue
		}
		pName := string(rl.ExperimentPolicies[kind])
		p, ok := c.Learning.ExperimentPolicies[pName]
		if !ok {
			bad("learning.experimentPolicies.%s references unknown policy %q", kind, pName)
			continue
		}
		if p.Kind != kind {
			bad("learning.experimentPolicies.%s references policy %q of kind %q", kind, pName, p.Kind)
		}
		if rl.Canary != nil {
			if rl.Canary.MaxPercent > p.MaxCanaryPercent {
				bad("learning.canary.maxPercent (%d) exceeds policy %q ceiling (%d)", rl.Canary.MaxPercent, pName, p.MaxCanaryPercent)
			}
			if rl.Canary.MaxTasks > p.MaxLiveTasks {
				bad("learning.canary.maxTasks (%d) exceeds policy %q ceiling (%d)", rl.Canary.MaxTasks, pName, p.MaxLiveTasks)
			}
		}
	}
	if rl.Canary != nil {
		if rl.Canary.MaxPercent < 1 || rl.Canary.MaxPercent > 50 {
			bad("learning.canary.maxPercent must be 1..50")
		}
		if rl.Canary.MaxTasks < 1 || rl.Canary.MaxTasks > 10000 {
			bad("learning.canary.maxTasks must be 1..10000")
		}
		for _, role := range rl.Canary.Roles {
			if !slices.Contains([]string{"implementer", "reviewer", "tester", "scoper"}, role) {
				bad("learning.canary.roles: unknown role %q", role)
			}
		}
	}
	if rl.Federation != nil && rl.Federation.Publish && !c.Learning.Federation.Enabled {
		bad("learning.federation.publish requires factory learning.federation.enabled: true")
	}

	// Mode-specific invariants (A6, Q16, Q17, Q22).
	if !c.Learning.IsEnabled() {
		// Install-wide disabled overrides every repository to off (A12); skip activation checks.
		return
	}
	switch mode {
	case LearningModeOff, LearningModeObserve:
		// Zero budget is capture-only observe; no canary or adaptations required.
	case LearningModeAssist:
		if effDaily <= 0 || effMonthly <= 0 {
			bad("learning.mode assist requires positive dailyUSD and monthlyUSD budgets")
		}
		if rl.Canary == nil {
			bad("learning.mode assist requires a standing canary policy (A6)")
		}
		for _, k := range rl.Adaptations {
			if k != AdaptationLessonRetrieval {
				bad("learning.mode assist accepts %q only, not %q (A6)", AdaptationLessonRetrieval, k)
			}
		}
		if pName, ok := rl.ExperimentPolicies[AdaptationLessonRetrieval]; !ok || pName == "" {
			bad("learning.mode assist requires an experimentPolicies.%s entry", AdaptationLessonRetrieval)
		}
	case LearningModeEvolve:
		if effDaily <= 0 || effMonthly <= 0 {
			bad("learning.mode evolve requires positive dailyUSD and monthlyUSD budgets")
		}
		if rl.Canary == nil {
			bad("learning.mode evolve requires a standing canary policy")
		}
		if len(rl.Adaptations) == 0 {
			bad("learning.mode evolve requires at least one adaptation kind")
		}
		for _, k := range rl.Adaptations {
			if k == AdaptationHarnessCode && (rl.Canary == nil || !rl.Canary.AllowHarnessCode) {
				bad("learning.adaptations includes harness-code without learning.canary.allowHarnessCode: true (Q2)")
			}
			if pName, ok := rl.ExperimentPolicies[k]; !ok || pName == "" {
				bad("learning.mode evolve requires an experimentPolicies.%s entry", k)
			}
		}
	}
}
