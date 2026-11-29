// SPDX-License-Identifier: Apache-2.0

// Package runs builds and drives AgentRun claims (C3). The claim is the one SP1's
// scripts/ops/k8s/agent-run.sh builds, plus the fields only the factory sets. Status has one
// writer, the composition: this package writes annotations, never status.
package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/version"
)

// The claim's labels, annotations, principal and queues. The namespace and AnnRevoked are the
// broker's own (runwatch), so the two readers of a claim never disagree.
const (
	LabelTask         = "agents.ogenki.io/task"
	LabelRole         = "agents.ogenki.io/role"
	LabelPrincipal    = "agents.ogenki.io/principal" // ":" is not valid in a label value: written "."
	AnnUsage          = "agents.ogenki.io/usage-tokens"
	AnnPullRequest    = "agents.ogenki.io/pull-request"
	AnnRevoked        = runwatch.RevokedAnnotation
	PrincipalFactory  = config.PrincipalFactory
	PrincipalUpkeep   = config.PrincipalUpkeep
	PrincipalLearning = config.PrincipalLearning
	AnnTraceparent    = "agents.ogenki.io/traceparent" // W3C, set at CREATE; the composition hands it to the harness (R46)
	LabelTier         = "agents.ogenki.io/tier"        // fixed per run, never re-routed within it (R47)
	AnnTaskURL        = "agents.ogenki.io/task-url"    // set at CREATE; the harness footer's Agent-Task for a text task (SF)
	// Both set at CREATE only (R48), so a replay that finds the claim reads back what its run was
	// given, never what the replay would give a run now.
	AnnStartSeq = "agents.ogenki.io/start-seq" // the room's lastSeq when the run was created
	AnnHead     = runwatch.HeadAnnotation      // the pull request head a verifier was given
	// The run API's fingerprint of the request that made the run, so a replay of its
	// Idempotency-Key with another body is told apart from a retry. CREATE only.
	AnnRequestHash = "agents.ogenki.io/request-hash"
	// The person the run is charged to beside the fleet (v2 per-person caps D2): the meter
	// settles its tokens to both keys. CREATE only; absent, the run's principal pays alone.
	AnnChargedTo = "agents.ogenki.io/charged-to"
	// The chat principal a linked human's run is also charged to (chat v5 §2.4): the meter settles
	// the run to it beside the fleet and the person, its aggregate day the outer breaker. CREATE
	// only; absent, the run has no sponsor key.
	AnnChargedSponsor = "agents.ogenki.io/charged-sponsor"
	// The run's own USD cap in micro-USD (F4, C-1): an api task's run is held to a third of its
	// ceiling, which AgentRun's spec.budget (maxTokens only) cannot carry. The meter reads it
	// beside its tier's cap and takes the lower. CREATE only; absent, the tier's cap alone applies.
	AnnMaxMicroUSD = "agents.ogenki.io/max-micro-usd"
	// The factory build that created the claim (R10): version.Version, CREATE only, so a replay
	// that finds the claim reads back the build that made it, not its own.
	AnnFactoryVersion = "agents.ogenki.io/factory-version"
	// The task's evaluation cohort and harness profile when the run started (R34): the meter
	// labels the run's cost with them. CREATE only; absent on a task without a profile.
	AnnCohort  = "agents.ogenki.io/cohort"
	AnnProfile = "agents.ogenki.io/profile"
	// The run's canary (hardening T3, HR7), planted in its brief under hardening audit or
	// enforce: the shadow pass and the applier check the run's outputs against it. CREATE only.
	AnnCanary = "agents.ogenki.io/canary"
	// The run's enforced output types and label allowlist (hardening H2, HR14): the broker
	// serves output_<type> for each, and the harness turns gh's writes away. CREATE only.
	AnnSafeOutputs    = runwatch.SafeOutputsAnnotation
	AnnLabelAllowlist = runwatch.LabelAllowlistAnnotation
	// AnnForgeAPI, "deny", marks every run of a repository in hardening mode enforce (HR36): the
	// run-controller gives it no api.github.com egress and the broker serves it forge_read. CREATE only.
	AnnForgeAPI = runwatch.ForgeAPIAnnotation
	// AnnPersona records the run's persona (e.g. scoper, security-reviewer) when it differs from
	// spec.role (WR11): spec.role stays one of the four run roles. CREATE only.
	AnnPersona = "agents.ogenki.io/persona"
	// AnnReviewChecks is what a reviewer run was asked to check (runwatch.ReviewChecksAnnotation):
	// the broker quotes it in an approve's comment that carries no summary. CREATE only.
	AnnReviewChecks = runwatch.ReviewChecksAnnotation
	// AnnScreenshots is the run's screenshot cap (runwatch.ScreenshotsAnnotation), written at CREATE
	// beside spec.screenshots: the broker accepts screenshot uploads for such a run only (v5 Q16).
	AnnScreenshots = runwatch.ScreenshotsAnnotation
	// AnnRoutine and AnnRoutinePromptSHA carry the routine name and 12-hex prompt fingerprint for
	// PR provenance footers (Agent-Routine, Agent-Routine-Prompt-SHA, UP13). CREATE only.
	AnnRoutine          = "agents.ogenki.io/routine"
	AnnRoutinePromptSHA = "agents.ogenki.io/routine-prompt-sha"
	// AnnLearningManifestSHA, AnnLearningVariantSHA, and AnnLearningArm pin the immutable learning
	// recall snapshot, factory variant, and experiment arm at CREATE only (A12, A20).
	AnnLearningManifestSHA     = "agents.ogenki.io/learning-manifest-sha"
	AnnLearningVariantSHA      = "agents.ogenki.io/learning-variant-sha"
	AnnLearningArm             = "agents.ogenki.io/learning-arm"
	AnnLearningJobID           = "agents.ogenki.io/learning-job-id"
	AnnLearningCandidateBranch = "agents.ogenki.io/learning-candidate-branch"
	AnnLearningImageDigest     = "agents.ogenki.io/learning-image-digest"
)

// safeOutputTypes are the types a claim may name as safe outputs: H2's four, and push from stage H3.
var safeOutputTypes = []string{"comment", "issue", "labels", "pr", "push"}

// canaryRE is hardening.NewCanary's shape.
var canaryRE = regexp.MustCompile(`^mkc-[0-9a-f]{20}$`)

// ScoperMarkerPrefix opens a scoping run's brief (harness roles HR2): its first line is this prefix,
// then "nudgeAt=N maxToolCalls=M -->". The harness reads the bounds from it, and a reader of a
// claim tells a scoping run apart by it, at offset 0 only: the rest of a brief carries untrusted
// issue text, which could write the same line.
const ScoperMarkerPrefix = "<!-- agent-factory scoper "

// The AgentRun's status.reason for a run's pod (disruption design §3). The factory resumes a run
// lost to its infrastructure (Disrupted, PodLost), never one whose pod failed on its own.
const (
	ReasonDisrupted = "Disrupted"
	ReasonPodLost   = "PodLost"
	ReasonPodFailed = "PodFailed"
	// ReasonSandboxUnavailable: the run-controller ended the run before its pod, the sandbox's nodes
	// unavailable for its whole wait. The factory runs it again once.
	ReasonSandboxUnavailable = "SandboxUnavailable"
)

// Scheme registers k's AgentRun as an unstructured kind (the XRD has no Go types). The portable
// AgentRun (maku.ogenki.io, the demo's kind) has Go types the scheme may already hold: it is left
// typed, since registering it again panics, and the factory's unstructured reads and writes do not
// need it registered.
func Scheme(s *runtime.Scheme, k runwatch.Kind) {
	for gvk, obj := range map[schema.GroupVersionKind]runtime.Object{
		k.GVK(): &unstructured.Unstructured{},
		k.GVK().GroupVersion().WithKind("AgentRunList"): &unstructured.UnstructuredList{},
	} {
		if !s.Recognizes(gvk) {
			s.AddKnownTypeWithName(gvk, obj)
		}
	}
}

// Spec is what the factory decides about one run. TaskText and TaskURL are exclusive, as the
// AgentRun CRD's CEL requires, a URL winning, except for a reviewer: its claim carries both, the
// brief (harness roles HR4) and the pull request it reviews. A schema from before HR4 (the host's
// XRD until it takes the same rule) refuses that claim; the reconciler then creates it URL-only. SourceURL is the GitHub issue or PR the task narrates on
// (R28), and is written as AnnTaskURL whatever the task field holds. StartSeq and Head are the
// CREATE-only annotations' sources (R48).
type Spec struct {
	RunID, TaskID, Role, Persona, Repository, BaseRef, Branch, TaskText, TaskURL, Principal, DataClass, Model, RoomRef, Traceparent, Tier string
	SourceURL, Head, RequestHash, ChargedTo, Cohort, Profile                                                                              string
	// ChargedSponsor is AnnChargedSponsor's source: set only beside a ChargedTo.
	ChargedSponsor                               string
	MaxTokens, MaxMinutes, StartSeq, MaxMicroUSD int64
	EgressProfiles                               []string
	// Suspendable is spec.suspendable (v2 suspend), written only when true: it is immutable.
	Suspendable bool
	// MeteredBy is spec.meteredBy, written only when set: MeteredByGateway when the factory prices
	// the run from the gateway's per-run identity (runs.gatewayIdentity). Client.Create fills it.
	MeteredBy string
	// Effort is spec.effort (CP9), low, medium or high; empty keeps the harness's default.
	Effort string
	// Harness is spec.harness (openhands or opencode); written only when non-empty so existing
	// claim fixtures keep their exact shape.
	Harness string
	// Loop is spec.loop (loops design L2, L3), written only when set: it is immutable.
	Loop *Loop
	// Checks is spec.loop.checks (v3 feature 3), written only when true, so every other claim is
	// today's byte for byte. It joins Loop's keys in the one spec.loop. The composition turns it
	// into the harness's AGENT_CHECKS=1.
	Checks bool
	// Search is spec.loop.search (v3 feature 5), written only when true, beside Loop's and Checks'
	// keys. The composition turns it into the harness's AGENT_SEARCH=1.
	Search bool
	// CoordinationArtifacts are a dependent coordination child's landed references (v4 MR7),
	// written as AnnCoordinationArtifacts at CREATE only.
	CoordinationArtifacts []v1alpha1.LandedArtifact
	// CoordinationManifest is an integration run's canonical manifest JSON and
	// CoordinationManifestHash the SHA-256 of its exact bytes (v4 MR10), written as
	// AnnCoordinationManifest and its hash at CREATE only, on a triager claim with no branch.
	CoordinationManifest, CoordinationManifestHash string
	// Canary is the run's canary, written as AnnCanary at CREATE only; "" plants none.
	Canary string
	// SafeOutputs are the run's enforced output types, written sorted as AnnSafeOutputs, and
	// LabelAllowlist as AnnLabelAllowlist beside it; neither is written when SafeOutputs is empty.
	SafeOutputs    []string
	LabelAllowlist []string
	// ForgeAPIDeny writes AnnForgeAPI: deny, on a run of a repository in mode enforce (HR36).
	ForgeAPIDeny bool
	// ReviewChecks is a reviewer's acceptance, written as AnnReviewChecks at CREATE only, clipped
	// to runwatch.MaxReviewChecks bytes; "" writes none.
	ReviewChecks string
	// Screenshots is spec.screenshots (v5 Q16): the run's screenshot cap, written as
	// {enabled: true, maxScreenshots: N} only when above 0; 0 gives the run no browser.
	Screenshots int32
	// PRDraft is spec.prDraft (UP14, P2-R3), written only when true: immutable once set.
	PRDraft bool
	// Routine and RoutinePromptSHA are written as AnnRoutine / AnnRoutinePromptSHA at CREATE only.
	Routine, RoutinePromptSHA string
	// Size is spec.size, small when empty; Image is spec.image, the harness image when empty: the
	// repository's runtime (developer review gap 2).
	Size, Image string
	// Services are spec.services: the loopback service sidecars of the repository's runtime.
	Services []string
	// LearningManifestSHA, LearningVariantSHA, LearningArm, LearningJobID, LearningCandidateBranch,
	// LearningImageDigest, and LearningArtifactOnly pin CREATE-only learning provenance and sandbox
	// confinement; empty writes none.
	LearningManifestSHA, LearningVariantSHA, LearningArm string
	LearningJobID, LearningCandidateBranch               string
	LearningImageDigest                                  string
	LearningArtifactOnly                                 bool
}

// Loop is the claim's spec.loop; JudgeModel "" writes no judgeModel, which the composition reads
// as none.
type Loop struct {
	StallSteps, Continuations int32
	JudgeModel                string
}

var (
	// githubURL is the one shape GitHub writes as an issue's or a PR's html_url. It is matched on
	// the raw string, so nothing url.Parse would decode or tolerate gets through: a control
	// character, a percent-escape, userinfo, a port, a query or a fragment.
	githubURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/(?:issues|pull)/[1-9][0-9]*$`)
	// traceparent is W3C Trace Context version 00 in lower-case hex. Any flags byte: level 2
	// adds the random-trace-id bit (0x02), and refusing it would fail every CREATE.
	traceparent      = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)
	routinePromptSHA = regexp.MustCompile(`^[0-9a-f]{12}(?:[0-9a-f]{52})?$`)
)

// ValidRoutine reports whether name is a safe routine name for run annotations and AGENT_ROUTINE.
func ValidRoutine(name string) bool { return config.ValidRoutineName(name) }

// ValidRoutinePromptSHA reports whether sha is a 12-hex or 64-hex lowercase routine prompt digest.
func ValidRoutinePromptSHA(sha string) bool { return routinePromptSHA.MatchString(sha) }

// ValidTraceparent reports whether tp is a W3C Trace Context version 00 header the harness can
// parent on: lower-case hex, and neither the trace id nor the parent id all zero, which W3C calls
// invalid.
func ValidTraceparent(tp string) bool {
	return traceparent.MatchString(tp) && tp[3:35] != strings.Repeat("0", 32) && tp[36:52] != strings.Repeat("0", 16)
}

// Validate refuses what the claim cannot carry safely. The task URL ends in the harness footer
// as `Agent-Task: <URL>` (SF), so a newline in it would forge a trailer, Agent-Run included
// (review I4); it must be an issue or a PR of the run's own repository.
func (s Spec) Validate() error {
	var errs []error
	if s.MeteredBy != "" && s.MeteredBy != MeteredByGateway {
		errs = append(errs, fmt.Errorf("meteredBy %q is %s or empty", s.MeteredBy, MeteredByGateway))
	}
	if !envelope.ValidID(s.RunID) {
		errs = append(errs, fmt.Errorf("run id %q is not a C2 id", s.RunID))
	}
	for _, u := range []struct{ field, value string }{{"source URL", s.SourceURL}, {"task URL", s.TaskURL}} {
		if u.value == "" {
			continue
		}
		if m := githubURL.FindStringSubmatch(u.value); m == nil || !strings.EqualFold(m[1], s.Repository) {
			errs = append(errs, fmt.Errorf("%s %q is not an issue or a pull request of %s on https://github.com", u.field, u.value, s.Repository))
		}
	}
	if s.Traceparent != "" && !ValidTraceparent(s.Traceparent) {
		errs = append(errs, fmt.Errorf("traceparent %q is not W3C version 00", s.Traceparent))
	}
	if s.Tier != "" && !slices.Contains([]string{"light", "standard", "frontier"}, s.Tier) {
		errs = append(errs, fmt.Errorf("tier %q is not light, standard or frontier", s.Tier))
	}
	if s.Effort != "" && !slices.Contains([]string{"low", "medium", "high"}, s.Effort) {
		errs = append(errs, fmt.Errorf("effort %q is low, medium, high or empty", s.Effort))
	}
	if s.Persona != "" && !envelope.ValidPersona(s.Persona) {
		errs = append(errs, fmt.Errorf("persona %q is not a valid persona name", s.Persona))
	}
	if s.Harness != "" && !config.ValidHarness(s.Harness) {
		errs = append(errs, fmt.Errorf("harness %q is openhands, opencode or empty", s.Harness))
	}
	for _, v := range s.Services {
		if !slices.Contains(config.Services, config.Service(v)) {
			errs = append(errs, fmt.Errorf("service %q is not one of %v", v, config.Services))
		}
	}
	if s.Size != "" && !slices.Contains(config.RunSizes, s.Size) {
		errs = append(errs, fmt.Errorf("size %q is not one of %v", s.Size, config.RunSizes))
	}
	if s.Screenshots < 0 || s.Screenshots > config.MaxScreenshotsCeiling {
		errs = append(errs, fmt.Errorf("screenshots %d is not between 0 and %d", s.Screenshots, config.MaxScreenshotsCeiling))
	}
	if s.Screenshots > 0 && !slices.Contains(config.ScreenshotRoles, s.Role) {
		errs = append(errs, fmt.Errorf("screenshots on a %s run: implementer or tester only (VS5)", s.Role))
	}
	// v3 F15, F4: Moonshot processes in China and Mistral in the EU. Every claim, the factory's and
	// the API's, passes here, so no internal run names a provider alias, as its model or its judge's.
	judge := ""
	if s.Loop != nil {
		judge = s.Loop.JudgeModel
	}
	if s.DataClass != "public" && (config.PublicOnly(s.Model) || config.PublicOnly(judge)) {
		errs = append(errs, fmt.Errorf("a provider alias (model %q, judge %q) is for public runs only, not a %q one", s.Model, judge, s.DataClass))
	}
	if s.Canary != "" && !canaryRE.MatchString(s.Canary) {
		errs = append(errs, errors.New("the canary is not mkc- and 20 hex digits"))
	}
	for _, t := range s.SafeOutputs {
		if !slices.Contains(safeOutputTypes, t) {
			errs = append(errs, fmt.Errorf("safe output %q is none of %s", t, strings.Join(safeOutputTypes, ", ")))
		}
	}
	if err := s.validArtifacts(); err != nil {
		errs = append(errs, err)
	}
	if err := s.validManifest(); err != nil {
		errs = append(errs, err)
	}
	if s.Routine != "" && !ValidRoutine(s.Routine) {
		errs = append(errs, fmt.Errorf("routine %q is not a valid routine name", s.Routine))
	}
	if s.RoutinePromptSHA != "" && !ValidRoutinePromptSHA(s.RoutinePromptSHA) {
		errs = append(errs, fmt.Errorf("routinePromptSHA %q is not 12 or 64 lowercase hex digits", s.RoutinePromptSHA))
	}
	for _, f := range []struct{ name, val string }{
		{"learningManifestSHA", s.LearningManifestSHA},
		{"learningVariantSHA", s.LearningVariantSHA},
		{"learningArm", s.LearningArm},
		{"learningJobID", s.LearningJobID},
		{"learningCandidateBranch", s.LearningCandidateBranch},
		{"learningImageDigest", s.LearningImageDigest},
	} {
		if f.val != "" && (len(f.val) > 128 || strings.ContainsAny(f.val, "\r\n\t ")) {
			errs = append(errs, fmt.Errorf("%s %q must be at most 128 non-whitespace bytes", f.name, f.val))
		}
	}
	if s.LearningCandidateBranch != "" {
		if !strings.HasPrefix(s.LearningCandidateBranch, "learning/candidates/") {
			errs = append(errs, fmt.Errorf("learningCandidateBranch %q must sit under learning/candidates/", s.LearningCandidateBranch))
		}
		if s.Principal != PrincipalLearning || s.RoomRef != "" {
			errs = append(errs, errors.New("learningCandidateBranch requires principal system:learning and empty roomRef"))
		}
	}
	if s.LearningArtifactOnly && s.Principal != PrincipalLearning {
		errs = append(errs, errors.New("learningArtifactOnly requires principal system:learning"))
	}
	return errors.Join(errs...)
}

// Build is the claim for s, of kind k. It does not validate: Create does, before the claim exists.
func Build(k runwatch.Kind, s Spec) *unstructured.Unstructured {
	task := map[string]any{"text": s.TaskText}
	if s.TaskURL != "" {
		task = map[string]any{"url": s.TaskURL}
		if s.Role == "reviewer" && s.TaskText != "" { // HR4: the factory's brief beside the pull request
			task["text"] = s.TaskText
		}
	}
	spec := map[string]any{
		"role": s.Role, "repository": s.Repository, "principal": s.Principal, "dataClass": s.DataClass,
		"size": cmp.Or(s.Size, "small"), "model": s.Model, "baseRef": s.BaseRef, "branch": s.Branch, "task": task,
		"budget": map[string]any{"maxTokens": s.MaxTokens, "maxMinutes": s.MaxMinutes},
	}
	if s.Branch == "" && s.CoordinationManifest != "" { // MR10: an integration run writes no branch
		delete(spec, "branch")
	}
	if s.RoomRef != "" {
		spec["roomRef"] = s.RoomRef
	}
	if s.Suspendable {
		spec["suspendable"] = true
	}
	if s.MeteredBy != "" {
		spec["meteredBy"] = s.MeteredBy
	}
	if s.Effort != "" {
		spec["effort"] = s.Effort
	}
	if s.Harness != "" {
		spec["harness"] = s.Harness
	}
	if s.Image != "" {
		spec["image"] = s.Image
	}
	if len(s.Services) > 0 {
		svcs := make([]any, len(s.Services))
		for i, v := range s.Services {
			svcs[i] = v
		}
		spec["services"] = svcs
	}
	if s.Screenshots > 0 {
		spec["screenshots"] = map[string]any{"enabled": true, "maxScreenshots": int64(s.Screenshots)}
	}
	if s.PRDraft {
		spec["prDraft"] = true
	}
	if l := s.Loop; l != nil || s.Checks || s.Search {
		loop := map[string]any{}
		if l != nil {
			loop["stallSteps"], loop["continuations"] = int64(l.StallSteps), int64(l.Continuations)
			if l.JudgeModel != "" {
				loop["judgeModel"] = l.JudgeModel
			}
		}
		if s.Checks {
			loop["checks"] = true
		}
		if s.Search {
			loop["search"] = true
		}
		spec["loop"] = loop
	}
	if len(s.EgressProfiles) > 0 {
		profiles := make([]any, 0, len(s.EgressProfiles))
		for _, p := range s.EgressProfiles {
			profiles = append(profiles, p)
		}
		spec["egress"] = map[string]any{"profiles": profiles}
	}
	u := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
	u.SetGroupVersionKind(k.GVK())
	u.SetNamespace(k.Namespace)
	u.SetName(k.ClaimName(s.RunID))
	labels := map[string]string{LabelRole: s.Role, LabelPrincipal: strings.ReplaceAll(s.Principal, ":", ".")}
	if s.TaskID != "" {
		labels[LabelTask] = s.TaskID // the composition copies it onto every composed object
	}
	if s.Tier != "" {
		labels[LabelTier] = s.Tier
	}
	u.SetLabels(labels)
	// All are written at CREATE only: the phase-5 patch limit never has to admit them.
	ann := map[string]string{AnnFactoryVersion: version.Version}
	if s.Traceparent != "" {
		ann[AnnTraceparent] = s.Traceparent
	}
	if s.SourceURL != "" {
		ann[AnnTaskURL] = s.SourceURL
	}
	// A start seq of 0 is an empty room's lastSeq, and 0 is what an absent annotation reads back.
	if s.StartSeq != 0 {
		ann[AnnStartSeq] = strconv.FormatInt(s.StartSeq, 10)
	}
	if s.Head != "" {
		ann[AnnHead] = s.Head
	}
	if s.RequestHash != "" {
		ann[AnnRequestHash] = s.RequestHash
	}
	if s.ChargedTo != "" {
		ann[AnnChargedTo] = s.ChargedTo
	}
	if s.ChargedSponsor != "" {
		ann[AnnChargedSponsor] = s.ChargedSponsor
	}
	if s.MaxMicroUSD > 0 {
		ann[AnnMaxMicroUSD] = strconv.FormatInt(s.MaxMicroUSD, 10)
	}
	if s.Cohort != "" {
		ann[AnnCohort] = s.Cohort
	}
	if s.Profile != "" {
		ann[AnnProfile] = s.Profile
	}
	if s.Canary != "" {
		ann[AnnCanary] = s.Canary
	}
	if s.ForgeAPIDeny {
		ann[AnnForgeAPI] = runwatch.ForgeAPIDeny
	}
	if s.Persona != "" && s.Persona != s.Role {
		ann[AnnPersona] = s.Persona
	}
	if s.Screenshots > 0 {
		ann[AnnScreenshots] = strconv.FormatInt(int64(s.Screenshots), 10)
	}
	if s.ReviewChecks != "" {
		ann[AnnReviewChecks] = clipUTF8(s.ReviewChecks, runwatch.MaxReviewChecks)
	}
	if s.Routine != "" {
		ann[AnnRoutine] = s.Routine
	}
	if s.RoutinePromptSHA != "" {
		ann[AnnRoutinePromptSHA] = s.RoutinePromptSHA
	}
	if s.LearningManifestSHA != "" {
		ann[AnnLearningManifestSHA] = s.LearningManifestSHA
	}
	if s.LearningVariantSHA != "" {
		ann[AnnLearningVariantSHA] = s.LearningVariantSHA
	}
	if s.LearningArm != "" {
		ann[AnnLearningArm] = s.LearningArm
	}
	if s.LearningJobID != "" {
		ann[AnnLearningJobID] = s.LearningJobID
	}
	if s.LearningCandidateBranch != "" {
		ann[AnnLearningCandidateBranch] = s.LearningCandidateBranch
	}
	if s.LearningImageDigest != "" {
		ann[AnnLearningImageDigest] = s.LearningImageDigest
	}
	if s.LearningJobID != "" || s.LearningVariantSHA != "" || s.LearningManifestSHA != "" || s.LearningArm != "" || s.LearningCandidateBranch != "" || s.LearningArtifactOnly {
		learningSpec := map[string]any{}
		if s.LearningJobID != "" {
			learningSpec["jobId"] = s.LearningJobID
		}
		if s.LearningVariantSHA != "" {
			learningSpec["variantSha"] = s.LearningVariantSHA
		}
		if s.LearningManifestSHA != "" {
			learningSpec["manifestSha"] = s.LearningManifestSHA
		}
		if s.LearningArm != "" {
			learningSpec["arm"] = s.LearningArm
		}
		if s.LearningCandidateBranch != "" {
			learningSpec["candidateBranch"] = s.LearningCandidateBranch
		}
		if s.LearningArtifactOnly {
			learningSpec["artifactOutputOnly"] = true
		}
		spec["learning"] = learningSpec
	}
	if len(s.SafeOutputs) > 0 {
		types := slices.Clone(s.SafeOutputs)
		slices.Sort(types)
		ann[AnnSafeOutputs] = strings.Join(slices.Compact(types), ",")
		labels := s.LabelAllowlist
		if labels == nil {
			labels = []string{}
		}
		b, _ := json.Marshal(labels) // a slice of strings: Marshal cannot fail
		ann[AnnLabelAllowlist] = string(b)
	}
	if b, h := artifactsJSON(s.CoordinationArtifacts); h != "" {
		ann[AnnCoordinationArtifacts], ann[AnnCoordinationArtifactsHash] = string(b), h
	}
	if s.CoordinationManifest != "" {
		ann[AnnCoordinationManifest], ann[AnnCoordinationManifestHash] = s.CoordinationManifest, s.CoordinationManifestHash
	}
	u.SetAnnotations(ann)
	return u
}

// Terminal reports whether an AgentRun phase is final: the broker's own set.
func Terminal(phase string) bool { return runwatch.Terminal(phase) }

// Run is the part of a claim the factory reads back.
type Run struct {
	ID, TaskID, Role, Persona, Principal, Phase, Reason, PullRequest, Revoked, Branch, RoomRef, Repository string
	Head, TaskText, RequestHash, Tier, Model, Harness, ChargedTo, Cohort, Profile, Canary                  string
	// ChargedSponsor is the chat principal the run is charged to beside ChargedTo (chat v5 §2.4).
	ChargedSponsor string
	// What the run ran on (R10): the factory build that created the claim, the
	// CompositionRevision Crossplane bound it to, and the harness image the composition read
	// from its pod. Empty until known.
	FactoryVersion, CompositionRevision, HarnessImage string
	// Screenshots is the claim's spec.screenshots.maxScreenshots when enabled, else 0 (v5 Q16).
	Screenshots                              int32
	Tokens, MaxTokens, StartSeq, MaxMicroUSD int64
	Created, Finished                        time.Time
	// Deleting: the claim carries a deletion timestamp. Its finalizers can keep it listed, in
	// whatever phase it had, long after the run itself was stopped (#55).
	Deleting bool
	// PRDraft, Routine and RoutinePromptSHA mirror spec.prDraft and the CREATE-only routine
	// provenance annotations.
	PRDraft                   bool
	Routine, RoutinePromptSHA string
	// LearningManifestSHA, LearningVariantSHA, LearningArm, LearningJobID, LearningCandidateBranch,
	// and LearningImageDigest mirror the CREATE-only learning provenance annotations.
	LearningManifestSHA, LearningVariantSHA, LearningArm string
	LearningJobID, LearningCandidateBranch               string
	LearningImageDigest                                  string
}

// FromUnstructured reads a claim. ok is false for one that is not a run: not named
// <prefix><C2 id> (runs.namePrefix), or outside runs.namespace, as runwatch's Kind decides.
func FromUnstructured(k runwatch.Kind, u *unstructured.Unstructured) (Run, bool) {
	id, ok := strings.CutPrefix(u.GetName(), k.NamePrefix)
	if !ok || !envelope.ValidID(id) || u.GetNamespace() != k.Namespace {
		return Run{}, false
	}
	str := func(path ...string) string { v, _, _ := unstructured.NestedString(u.Object, path...); return v }
	r := Run{ID: id, TaskID: u.GetLabels()[LabelTask], Created: u.GetCreationTimestamp().Time, Deleting: u.GetDeletionTimestamp() != nil,
		Role: str("spec", "role"), Persona: u.GetAnnotations()[AnnPersona], Principal: str("spec", "principal"), Branch: str("spec", "branch"),
		RoomRef: str("spec", "roomRef"), Repository: str("spec", "repository"), Phase: str("status", "phase"), Reason: str("status", "reason"),
		PullRequest: str("status", "pullRequest"), Revoked: u.GetAnnotations()[AnnRevoked], Head: u.GetAnnotations()[AnnHead],
		RequestHash: u.GetAnnotations()[AnnRequestHash], Tier: u.GetLabels()[LabelTier], Model: str("spec", "model"),
		Harness:  str("spec", "harness"),
		TaskText: str("spec", "task", "text"), ChargedTo: u.GetAnnotations()[AnnChargedTo],
		ChargedSponsor: u.GetAnnotations()[AnnChargedSponsor],
		Cohort:         u.GetAnnotations()[AnnCohort], Profile: u.GetAnnotations()[AnnProfile], Canary: u.GetAnnotations()[AnnCanary],
		FactoryVersion: u.GetAnnotations()[AnnFactoryVersion], CompositionRevision: str("spec", "crossplane", "compositionRevisionRef", "name"),
		HarnessImage: str("status", "harnessImage"), Routine: u.GetAnnotations()[AnnRoutine],
		RoutinePromptSHA:        u.GetAnnotations()[AnnRoutinePromptSHA],
		LearningManifestSHA:     u.GetAnnotations()[AnnLearningManifestSHA],
		LearningVariantSHA:      u.GetAnnotations()[AnnLearningVariantSHA],
		LearningArm:             u.GetAnnotations()[AnnLearningArm],
		LearningJobID:           u.GetAnnotations()[AnnLearningJobID],
		LearningCandidateBranch: u.GetAnnotations()[AnnLearningCandidateBranch],
		LearningImageDigest:     u.GetAnnotations()[AnnLearningImageDigest]}
	r.PRDraft, _, _ = unstructured.NestedBool(u.Object, "spec", "prDraft")
	// The CREATE-only start seq (R48): absent means the room was empty when the run was created.
	if v, err := strconv.ParseInt(u.GetAnnotations()[AnnStartSeq], 10, 64); err == nil {
		r.StartSeq = v
	}
	r.MaxTokens, _, _ = unstructured.NestedInt64(u.Object, "spec", "budget", "maxTokens")
	if on, _, _ := unstructured.NestedBool(u.Object, "spec", "screenshots", "enabled"); on {
		n, _, _ := unstructured.NestedInt64(u.Object, "spec", "screenshots", "maxScreenshots")
		r.Screenshots = int32(min(max(n, 0), int64(config.MaxScreenshotsCeiling))) // #nosec G115 -- clamped to 0..25
	}
	// Absent is 0; present but unreadable or not positive is -1, so the meter can tell a run
	// that never had a cap from one whose cap was damaged: both are revoked when sponsored.
	if raw, ok := u.GetAnnotations()[AnnMaxMicroUSD]; ok {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			r.MaxMicroUSD = v
		} else {
			r.MaxMicroUSD = -1
		}
	}
	// The annotation is the run's monotonic high-water mark (R12); status is the fallback.
	if v, err := strconv.ParseInt(u.GetAnnotations()[AnnUsage], 10, 64); err == nil {
		r.Tokens = v
	} else {
		r.Tokens, _, _ = unstructured.NestedInt64(u.Object, "status", "usage", "tokens")
	}
	if f := str("status", "finishedAt"); f != "" {
		r.Finished, _ = time.Parse(time.RFC3339, f)
	}
	return r, true
}

// Client creates, reads, annotates and deletes claims of Kind, in its namespace.
type Client struct {
	C client.Client
	// Kind is the runs kind, required: every claim read or written is one of its runs.
	Kind runwatch.Kind
	// Created, when set, is called with the claim after Create made it, and after a replay that
	// found it: the minter applies the run's first token there (v4 D10, plan PR5).
	Created func(ctx context.Context, claim *unstructured.Unstructured)
	// MeteredBy is stamped on every claim Create makes (spec.meteredBy): MeteredByGateway under
	// runs.gatewayIdentity, so a run-controller that cannot meter the run refuses it; "" stamps none.
	MeteredBy string
}

// MeteredByGateway is spec.meteredBy for a run the factory prices from the model gateway's per-run
// identity (review #518): only a run-controller in model.mode gateway starts it.
const MeteredByGateway = "gateway"

// check refuses a Client whose Kind is not a valid runs kind, the zero Kind included: its claims
// would carry no group, namespace or name prefix, and a caller that forgot to wire the configured
// kind would silently read and write some other kind's runs.
func (c Client) check(op string) error {
	if err := c.Kind.Validate(); err != nil {
		return fmt.Errorf("%s run: runs kind: %w", op, err)
	}
	return nil
}

func (c Client) empty() *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(c.Kind.GVK())
	return u
}

func (c Client) named(id string) *unstructured.Unstructured {
	u := c.empty()
	u.SetNamespace(c.Kind.Namespace)
	u.SetName(c.Kind.ClaimName(id))
	return u
}

// Create validates s, then creates its claim: the CREATE-only values are checked once, here.
// An AlreadyExists for the same run (R48's replay, checked against the claim's CREATE-only
// values) is success, not an error: the caller's own first attempt landed.
func (c Client) Create(ctx context.Context, s Spec) error {
	if err := c.check("create"); err != nil {
		return err
	}
	if s.MeteredBy == "" {
		s.MeteredBy = c.MeteredBy
	}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("create run %s: %w", s.RunID, err)
	}
	// A claim carrying a newer spec field is created under Strict field validation: an old schema
	// would prune it and run with defaults while the Task records the requested policy; refuse instead.
	var opts []client.CreateOption
	if s.Loop != nil || s.Checks || s.Search || s.Effort != "" || s.Harness != "" || s.Screenshots > 0 || s.PRDraft {
		opts = append(opts, client.FieldValidation("Strict"))
	}
	claim := Build(c.Kind, s)
	if err := c.C.Create(ctx, claim, opts...); err != nil {
		u, ok := c.replayOf(ctx, s)
		if !apierrors.IsAlreadyExists(err) || !ok {
			return fmt.Errorf("create run %s: %w", s.RunID, err)
		}
		claim = u
	}
	if c.Created != nil {
		c.Created(ctx, claim)
	}
	return nil
}

// replayOf returns the claim under s's id when it is this same run. The derived id is the
// identity (R48), so equality is what only CREATE could have written: start seq and head.
// Everything else on a live claim is the composition's or the meter's to change.
func (c Client) replayOf(ctx context.Context, s Spec) (*unstructured.Unstructured, bool) {
	u := c.empty()
	if err := c.C.Get(ctx, types.NamespacedName{Namespace: c.Kind.Namespace, Name: c.Kind.ClaimName(s.RunID)}, u); err != nil {
		return nil, false
	}
	a := u.GetAnnotations()
	start := ""
	if s.StartSeq != 0 {
		start = strconv.FormatInt(s.StartSeq, 10)
	}
	_, h := artifactsJSON(s.CoordinationArtifacts)
	return u, a[AnnStartSeq] == start && a[AnnHead] == s.Head && a[AnnCoordinationArtifactsHash] == h &&
		a[AnnCoordinationManifestHash] == s.CoordinationManifestHash
}

// validID refuses an id that names no run, before it reaches the API as <prefix><id>.
func validID(op, id string) error {
	if !envelope.ValidID(id) {
		return fmt.Errorf("%s run %q: not a C2 id", op, id)
	}
	return nil
}

// Get reads run id; found is false when it does not exist.
func (c Client) Get(ctx context.Context, id string) (Run, bool, error) {
	if err := c.check("get"); err != nil {
		return Run{}, false, err
	}
	if err := validID("get", id); err != nil {
		return Run{}, false, err
	}
	u := c.empty()
	err := c.C.Get(ctx, types.NamespacedName{Namespace: c.Kind.Namespace, Name: c.Kind.ClaimName(id)}, u)
	if apierrors.IsNotFound(err) {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, fmt.Errorf("get run %s: %w", id, err)
	}
	r, ok := FromUnstructured(c.Kind, u)
	return r, ok, nil
}

// List reads every run in the kind's namespace (Kind.Namespace).
func (c Client) List(ctx context.Context) ([]Run, error) {
	if err := c.check("list"); err != nil {
		return nil, err
	}
	l := &unstructured.UnstructuredList{}
	l.SetGroupVersionKind(c.Kind.GVK().GroupVersion().WithKind("AgentRunList"))
	if err := c.C.List(ctx, l, client.InNamespace(c.Kind.Namespace)); err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	out := make([]Run, 0, len(l.Items))
	for i := range l.Items {
		if r, ok := FromUnstructured(c.Kind, &l.Items[i]); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// Annotate merge-patches annotations only: the Kyverno patch-limit rule (phase 5) refuses
// anything else from the factory's ServiceAccount. It refuses the CREATE-only keys itself, so
// that rule is never their only guard.
func (c Client) Annotate(ctx context.Context, id string, kv map[string]string) error {
	if err := c.check("annotate"); err != nil {
		return err
	}
	if err := validID("annotate", id); err != nil {
		return err
	}
	for _, k := range []string{AnnTaskURL, AnnTraceparent, AnnStartSeq, AnnHead, AnnRequestHash, AnnChargedTo, AnnChargedSponsor, AnnFactoryVersion, AnnMaxMicroUSD,
		AnnCohort, AnnProfile, AnnCanary, AnnSafeOutputs, AnnLabelAllowlist, AnnForgeAPI, AnnPersona, AnnReviewChecks, AnnRoutine, AnnRoutinePromptSHA, AnnCoordinationArtifacts, AnnCoordinationArtifactsHash, AnnCoordinationManifest, AnnCoordinationManifestHash} {
		if _, ok := kv[k]; ok {
			return fmt.Errorf("annotate run %s: %s is set at CREATE only", id, k)
		}
	}
	body, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": kv}})
	if err != nil {
		return fmt.Errorf("annotate run %s: %w", id, err)
	}
	if err := c.C.Patch(ctx, c.named(id), client.RawPatch(types.MergePatchType, body)); err != nil {
		return fmt.Errorf("annotate run %s: %w", id, err)
	}
	return nil
}

// Delete deletes run id; a run already gone is not an error.
func (c Client) Delete(ctx context.Context, id string) error {
	if err := c.check("delete"); err != nil {
		return err
	}
	if err := validID("delete", id); err != nil {
		return err
	}
	if err := client.IgnoreNotFound(c.C.Delete(ctx, c.named(id))); err != nil {
		return fmt.Errorf("delete run %s: %w", id, err)
	}
	return nil
}

// clipUTF8 is s cut to at most n bytes on a rune boundary.
func clipUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
