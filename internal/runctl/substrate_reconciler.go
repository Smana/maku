// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/equality"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

const (
	// ReasonDisrupted is the status.reason written when a Substrate Actor crashes or disappears
	// unexpectedly, matching maku-factory's auto-resume trigger.
	ReasonDisrupted = "Disrupted"
	// ReasonPoolCapacity is the Pending Ready-condition reason when maxConcurrentActors or
	// Substrate RESOURCE_EXHAUSTED defers starting an Actor.
	ReasonPoolCapacity = "PoolCapacity"
	// ReasonDeadlineExceeded is the status.reason written when a run reaches its hard deadline.
	ReasonDeadlineExceeded = "DeadlineExceeded"

	poolCapacityRetry          = 15 * time.Second
	defaultSubstratePoll       = 5 * time.Second
	stopGraceTimeout           = 5 * time.Second
	minSuspendRemainingSeconds = 60
	defaultMaxMinutes          = 120
)

// SubstrateControl is the minimal consumer-owned Substrate Control client interface used by
// SubstrateReconciler, OrphanGC, and SubstratePreflight. Implemented by *substrate.Client and
// *substratetest.Fake.
type SubstrateControl interface {
	GetAtespace(ctx context.Context, req *ateapiv1.GetAtespaceRequest) (*ateapiv1.Atespace, error)
	ListWorkers(ctx context.Context, req *ateapiv1.ListWorkersRequest) (*ateapiv1.ListWorkersResponse, error)
	CreateActorTemplate(ctx context.Context, req *ateapiv1.CreateActorTemplateRequest) (*ateapiv1.ActorTemplate, error)
	GetActorTemplate(ctx context.Context, req *ateapiv1.GetActorTemplateRequest) (*ateapiv1.ActorTemplate, error)
	ListActorTemplates(ctx context.Context, req *ateapiv1.ListActorTemplatesRequest) (*ateapiv1.ListActorTemplatesResponse, error)
	CreateActor(ctx context.Context, req *ateapiv1.CreateActorRequest) (*ateapiv1.Actor, error)
	GetActor(ctx context.Context, req *ateapiv1.GetActorRequest) (*ateapiv1.Actor, error)
	ListActors(ctx context.Context, req *ateapiv1.ListActorsRequest) (*ateapiv1.ListActorsResponse, error)
	ResumeActor(ctx context.Context, req *ateapiv1.ResumeActorRequest) (*ateapiv1.ResumeActorResponse, error)
	SuspendActor(ctx context.Context, req *ateapiv1.SuspendActorRequest) (*ateapiv1.SuspendActorResponse, error)
	DeleteActor(ctx context.Context, req *ateapiv1.DeleteActorRequest) (*ateapiv1.Actor, error)
	CreateActorEgressPolicy(ctx context.Context, req *ateapiv1.CreateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error)
	UpdateActorEgressPolicy(ctx context.Context, req *ateapiv1.UpdateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error)
	DeleteActorEgressPolicy(ctx context.Context, req *ateapiv1.DeleteActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error)
	CreateTag(ctx context.Context, req *ateapiv1.CreateTagRequest) (*ateapiv1.Tag, error)
	GetTag(ctx context.Context, req *ateapiv1.GetTagRequest) (*ateapiv1.Tag, error)
	ListTags(ctx context.Context, req *ateapiv1.ListTagsRequest) (*ateapiv1.ListTagsResponse, error)
	DeleteTag(ctx context.Context, req *ateapiv1.DeleteTagRequest) (*ateapiv1.Tag, error)
}

// HarnessRouter is the consumer-owned interface to an Actor's loopback :8084 harness control
// server over atenet-router. Implemented by *substrate.Router and *substratetest.Fake.
type HarnessRouter interface {
	Start(ctx context.Context, atespace, actorName string, req wire.BootstrapRequest) error
	Status(ctx context.Context, atespace, actorName string) (wire.HarnessStatus, error)
	BeginAgent(ctx context.Context, atespace, actorName string) error
	Stop(ctx context.Context, atespace, actorName string) error
}

// SubstrateReconciler reconciles AgentRuns into Agent Substrate Actors, EgressPolicies, and
// VOLUMES snapshot Tags.
type SubstrateReconciler struct {
	Client       client.Client
	Control      SubstrateControl
	Router       HarnessRouter
	Cfg          Config
	Now          func() time.Time
	Log          *slog.Logger
	Preflight    interface{ Result() Result }
	Metrics      *metrics.Substrate
	PollInterval time.Duration

	tplMu    sync.Mutex
	tplCache map[string]bool
}

// SetupWithManager watches AgentRuns only (no Pod watch).
func (r *SubstrateReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).Named("run-controller-substrate").
		For(&v1alpha1.AgentRun{}).Complete(r)
}

func (r *SubstrateReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *SubstrateReconciler) log() *slog.Logger {
	if r.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return r.Log
}

func (r *SubstrateReconciler) pollInterval() time.Duration {
	if r.PollInterval > 0 {
		return r.PollInterval
	}
	return defaultSubstratePoll
}

func (r *SubstrateReconciler) recordOp(ctx context.Context, atespaceClass, op string, err error) {
	if r.Metrics == nil {
		return
	}
	r.Metrics.ActorOp(ctx, atespaceClass, op, substrateMetricResult(err))
}

func substrateMetricResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, substrate.ErrAlreadyExists):
		return "already_exists"
	case errors.Is(err, substrate.ErrNotFound):
		return "not_found"
	case errors.Is(err, substrate.ErrResourceExhausted):
		return "resource_exhausted"
	case errors.Is(err, substrate.ErrPermissionDenied):
		return "permission_denied"
	default:
		return "error"
	}
}

func (r *SubstrateReconciler) ensureTemplateCached(ctx context.Context, tpl *ateapiv1.ActorTemplate) error {
	r.tplMu.Lock()
	if r.tplCache == nil {
		r.tplCache = map[string]bool{}
	}
	key := tpl.GetMetadata().GetAtespace() + "/" + tpl.GetMetadata().GetName()
	cached := r.tplCache[key]
	r.tplMu.Unlock()
	if cached {
		return nil
	}
	_, err := r.Control.CreateActorTemplate(ctx, &ateapiv1.CreateActorTemplateRequest{ActorTemplate: tpl})
	if err != nil && !errors.Is(err, substrate.ErrAlreadyExists) {
		return fmt.Errorf("create actor template %s: %w", key, err)
	}
	r.tplMu.Lock()
	r.tplCache[key] = true
	r.tplMu.Unlock()
	return nil
}

// Reconcile drives one AgentRun through its Agent Substrate lifecycle.
func (r *SubstrateReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	run := &v1alpha1.AgentRun{}
	if err := r.Client.Get(ctx, req.NamespacedName, run); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	now := r.now()
	st := run.Status.DeepCopy()
	atespaceClass := class(run)
	atCfg, atOK := r.Cfg.Substrate.AtespaceFor(atespaceClass)

	// Tag release applies even after the run is terminal (patched by maku-factory or roomctrl).
	if run.Annotations[runwatch.ReleaseTagAnnotation] == "true" && st.SnapshotTag != "" {
		tagAtespace := cmp.Or(st.Atespace, atCfg.Name)
		err := r.deleteTag(ctx, tagAtespace, st.SnapshotTag)
		if err != nil {
			return ctrl.Result{}, err
		}
		st.SnapshotTag = ""
		if err := r.writeStatus(ctx, run, *st); err != nil {
			return ctrl.Result{}, err
		}
		if runwatch.Terminal(st.Phase) {
			return ctrl.Result{}, nil
		}
	}

	if runwatch.Terminal(run.Status.Phase) {
		return ctrl.Result{}, nil
	}

	revoked := run.Annotations[runwatch.RevokedAnnotation]

	// Brand new run validation & preflight gate (never refuse a run whose Actor already started).
	if st.ActorUID == "" && st.StartedAt == "" {
		if why := r.Cfg.Invalid(run); why != "" {
			fail(st, now, "Refused", why)
			return ctrl.Result{}, r.writeStatus(ctx, run, *st)
		}
		if !atOK {
			fail(st, now, "Refused", fmt.Sprintf("unsupported dataClass %q", run.Spec.DataClass))
			return ctrl.Result{}, r.writeStatus(ctx, run, *st)
		}
		if r.Preflight != nil {
			switch res := r.Preflight.Result(); res.State {
			case PreflightPassed:
			case PreflightFailed:
				fail(st, now, "PreflightFailed", res.Check+": "+res.Message)
				setCond(st, "Ready", metav1.ConditionFalse, "PreflightFailed", res.Check+": "+res.Message)
				return ctrl.Result{}, r.writeStatus(ctx, run, *st)
			default:
				why := "waiting for the run-controller's preflight"
				if res.Message != "" {
					why += ": " + res.Check + ": " + res.Message
				}
				pending(st, "PreflightPending", why)
				return ctrl.Result{RequeueAfter: preflightRetry}, r.writeStatus(ctx, run, *st)
			}
		}
	}

	if !atOK {
		fail(st, now, "Refused", fmt.Sprintf("unsupported dataClass %q", run.Spec.DataClass))
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}

	runID := r.Cfg.RunID(run)
	atespace := atCfg.Name
	actorName := run.Name
	st.RunID, st.Branch, st.ConversationID = runID, Branch(run, runID), string(run.UID)
	st.Atespace = atespace

	// Immediate revocation: cut egress and delete Actor without /maku/stop.
	if RevokeEnds(revoked) {
		r.cleanupActor(ctx, atespace, actorName, atespaceClass)
		phase := "Revoked"
		if slices.Contains(budgetReasons, revoked) {
			phase = "BudgetExhausted"
		}
		st.Phase, st.Reason, st.FinishedAt = phase, revoked, now.UTC().Format(time.RFC3339)
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}

	// VOLUMES approval suspend/resume (Phase 4 Task 1).
	if run.Spec.Suspendable {
		opMode := run.Annotations[runwatch.OperatingModeAnnotation]
		if opMode == "Suspended" {
			if st.Phase == "Suspended" {
				return ctrl.Result{}, nil
			}
			if st.ActorUID != "" {
				_, err := r.Control.SuspendActor(ctx, &ateapiv1.SuspendActorRequest{
					Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
					Options: &ateapiv1.SuspendOptions{
						Mode: ateapiv1.DurabilityMode_DURABILITY_MODE_SYNCHRONOUS,
					},
				})
				r.recordOp(ctx, atespaceClass, "suspend", err)
				if err != nil && !errors.Is(err, substrate.ErrNotFound) {
					return ctrl.Result{}, fmt.Errorf("suspend actor %s/%s: %w", atespace, actorName, err)
				}
				st.Phase = "Suspended"
				return ctrl.Result{}, r.writeStatus(ctx, run, *st)
			}
		}
		if opMode == "Running" && st.Phase == "Suspended" {
			return r.resumeSuspendedRun(ctx, run, st, runID, atespace, atespaceClass, atCfg, now)
		}
	}

	actor, err := r.Control.GetActor(ctx, &ateapiv1.GetActorRequest{
		Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
	})
	if errors.Is(err, substrate.ErrNotFound) {
		if st.ActorUID != "" || st.StartedAt != "" {
			st.Phase, st.Reason, st.FinishedAt = "Failed", ReasonDisrupted, now.UTC().Format(time.RFC3339)
			return ctrl.Result{}, r.writeStatus(ctx, run, *st)
		}
		return r.provisionActor(ctx, run, st, runID, atespace, atespaceClass, atCfg, now)
	}
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("get actor %s/%s: %w", atespace, actorName, err)
	}

	if st.ActorUID == "" {
		st.ActorUID = actor.GetMetadata().GetUid()
	}

	switch actor.GetStatus().GetState() {
	case ateapiv1.ActorState_ACTOR_STATE_SUSPENDED:
		// Created previously, but not yet resumed (e.g. previous RESOURCE_EXHAUSTED or restart).
		return r.activateAndBootstrap(ctx, run, st, runID, atespace, atespaceClass, atCfg, now, false)

	case ateapiv1.ActorState_ACTOR_STATE_CRASHED:
		r.cleanupActor(ctx, atespace, actorName, atespaceClass)
		st.Phase, st.Reason, st.FinishedAt = "Failed", ReasonDisrupted, now.UTC().Format(time.RFC3339)
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}

	// Enforce hard deadline.
	if deadlineExceeded(run, st, now) {
		r.deleteEgress(ctx, atespace, actorName, atespaceClass)
		stopCtx, cancel := context.WithTimeout(ctx, stopGraceTimeout)
		stopErr := r.Router.Stop(stopCtx, atespace, actorName)
		cancel()
		r.recordOp(ctx, atespaceClass, "stop", stopErr)
		if stopErr != nil {
			r.log().Warn("substrate deadline stop failed", "run", run.Name, "err", stopErr)
		}
		r.deleteActor(ctx, atespace, actorName, atespaceClass)
		st.Phase, st.Reason, st.FinishedAt = "Failed", ReasonDeadlineExceeded, now.UTC().Format(time.RFC3339)
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}

	// Observe harness status over atenet-router.
	hs, err := r.Router.Status(ctx, atespace, actorName)
	if err != nil {
		r.log().Warn("substrate harness status poll failed", "run", run.Name, "err", err)
		return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)
	}

	switch hs.Phase {
	case wire.HarnessPhaseIdle:
		installOpen := run.Spec.Loop.Checks && run.Spec.SourceTag == ""
		if err := r.startHarness(ctx, run, runID, atespace, atespaceClass, false, installOpen); err != nil {
			return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)
		}
		return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)

	case wire.HarnessPhaseInstallDone:
		ep, err := BuildEgressPolicy(r.Cfg, run, runID, false)
		if err != nil {
			return ctrl.Result{}, err
		}
		_, err = r.Control.UpdateActorEgressPolicy(ctx, &ateapiv1.UpdateActorEgressPolicyRequest{
			Actor:        &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
			EgressPolicy: ep,
		})
		r.recordOp(ctx, atespaceClass, "egress_update", err)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("update egress policy %s/%s: %w", atespace, actorName, err)
		}
		err = r.Router.BeginAgent(ctx, atespace, actorName)
		r.recordOp(ctx, atespaceClass, "begin_agent", err)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("begin-agent %s/%s: %w", atespace, actorName, err)
		}
		return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)

	case wire.HarnessPhaseFinished:
		if hs.ExitCode == 0 {
			if run.Spec.Role == "implementer" {
				r.captureImplementerTag(ctx, st, runID, atespace, actorName, atespaceClass)
			}
			r.cleanupActor(ctx, atespace, actorName, atespaceClass)
			st.Phase, st.Reason, st.FinishedAt = "Succeeded", "", now.UTC().Format(time.RFC3339)
			return ctrl.Result{}, r.writeStatus(ctx, run, *st)
		}
		r.cleanupActor(ctx, atespace, actorName, atespaceClass)
		st.Phase, st.Reason, st.FinishedAt = "Failed", cmp.Or(hs.EndReason, "PodFailed"), now.UTC().Format(time.RFC3339)
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)

	case wire.HarnessPhaseFailed:
		r.cleanupActor(ctx, atespace, actorName, atespaceClass)
		st.Phase, st.Reason, st.FinishedAt = "Failed", cmp.Or(hs.EndReason, "PodFailed"), now.UTC().Format(time.RFC3339)
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)

	default:
		st.Phase = "Running"
		if st.StartedAt == "" {
			st.StartedAt = now.UTC().Format(time.RFC3339)
		}
		return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)
	}
}

func (r *SubstrateReconciler) provisionActor(
	ctx context.Context,
	run *v1alpha1.AgentRun,
	st *v1alpha1.AgentRunStatus,
	runID, atespace, atespaceClass string,
	atCfg SubstrateAtespaceConfig,
	now time.Time,
) (ctrl.Result, error) {
	if atCfg.IsRequireMicroVM() {
		ok, err := r.hasMicroVMWorker(ctx, atCfg.WorkerSelector)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("check microvm workers: %w", err)
		}
		if !ok {
			fail(st, now, "Refused", fmt.Sprintf("atespace %s requires microvm workers matching %v, but none are available", atespace, atCfg.WorkerSelector))
			return ctrl.Result{}, r.writeStatus(ctx, run, *st)
		}
	}

	atCap, err := r.atCapacity(ctx, run.Name, atespace, atespaceClass)
	if err != nil {
		return ctrl.Result{}, err
	}
	if atCap {
		pending(st, ReasonPoolCapacity, fmt.Sprintf("active actors in %s reached maxConcurrentActors (%d)", atespace, r.Cfg.Substrate.MaxConcurrentActors))
		return ctrl.Result{RequeueAfter: poolCapacityRetry}, r.writeStatus(ctx, run, *st)
	}

	tplName, tpl, err := BuildActorTemplate(r.Cfg, run)
	if err != nil {
		fail(st, now, "Refused", err.Error())
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}
	if err := r.ensureTemplateCached(ctx, tpl); err != nil {
		return ctrl.Result{}, err
	}

	actorReq := &ateapiv1.Actor{
		Metadata: &ateapiv1.ResourceMetadata{
			Atespace: atespace,
			Name:     run.Name,
		},
		ActorTemplate: &ateapiv1.ObjectRef{
			Atespace: atespace,
			Name:     tplName,
		},
		WorkerSelector: &ateapiv1.Selector{
			MatchLabels: maps.Clone(atCfg.WorkerSelector),
		},
	}
	if run.Spec.SourceTag != "" {
		actorReq.SourceTag = &ateapiv1.ObjectRef{
			Atespace: atespace,
			Name:     run.Spec.SourceTag,
		}
	}

	actor, err := r.Control.CreateActor(ctx, &ateapiv1.CreateActorRequest{Actor: actorReq})
	r.recordOp(ctx, atespaceClass, "create", err)
	if errors.Is(err, substrate.ErrAlreadyExists) {
		actor, err = r.Control.GetActor(ctx, &ateapiv1.GetActorRequest{
			Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: run.Name},
		})
	}
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("create actor %s/%s: %w", atespace, run.Name, err)
	}
	st.ActorUID = actor.GetMetadata().GetUid()

	installOpen := run.Spec.Loop.Checks && run.Spec.SourceTag == ""
	ep, err := BuildEgressPolicy(r.Cfg, run, runID, installOpen)
	if err != nil {
		r.deleteActor(ctx, atespace, run.Name, atespaceClass)
		fail(st, now, "Refused", err.Error())
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}
	_, err = r.Control.CreateActorEgressPolicy(ctx, &ateapiv1.CreateActorEgressPolicyRequest{
		Actor:        &ateapiv1.ObjectRef{Atespace: atespace, Name: run.Name},
		EgressPolicy: ep,
	})
	r.recordOp(ctx, atespaceClass, "egress_create", err)
	if err != nil && !errors.Is(err, substrate.ErrAlreadyExists) {
		r.deleteActor(ctx, atespace, run.Name, atespaceClass)
		return ctrl.Result{}, fmt.Errorf("create egress policy %s/%s: %w", atespace, run.Name, err)
	}

	return r.activateAndBootstrap(ctx, run, st, runID, atespace, atespaceClass, atCfg, now, false)
}

func (r *SubstrateReconciler) resumeSuspendedRun(
	ctx context.Context,
	run *v1alpha1.AgentRun,
	st *v1alpha1.AgentRunStatus,
	runID, atespace, atespaceClass string,
	atCfg SubstrateAtespaceConfig,
	now time.Time,
) (ctrl.Result, error) {
	atCap, err := r.atCapacity(ctx, run.Name, atespace, atespaceClass)
	if err != nil {
		return ctrl.Result{}, err
	}
	if atCap {
		pending(st, ReasonPoolCapacity, fmt.Sprintf("active actors in %s reached maxConcurrentActors (%d)", atespace, r.Cfg.Substrate.MaxConcurrentActors))
		return ctrl.Result{RequeueAfter: poolCapacityRetry}, r.writeStatus(ctx, run, *st)
	}
	return r.activateAndBootstrap(ctx, run, st, runID, atespace, atespaceClass, atCfg, now, true)
}

func (r *SubstrateReconciler) activateAndBootstrap(
	ctx context.Context,
	run *v1alpha1.AgentRun,
	st *v1alpha1.AgentRunStatus,
	runID, atespace, atespaceClass string,
	atCfg SubstrateAtespaceConfig,
	now time.Time,
	resumed bool,
) (ctrl.Result, error) {
	startT := r.now()
	res, err := r.Control.ResumeActor(ctx, &ateapiv1.ResumeActorRequest{
		Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: run.Name},
	})
	r.recordOp(ctx, atespaceClass, "resume", err)
	if errors.Is(err, substrate.ErrResourceExhausted) {
		pending(st, ReasonPoolCapacity, err.Error())
		return ctrl.Result{RequeueAfter: poolCapacityRetry}, r.writeStatus(ctx, run, *st)
	}
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("resume actor %s/%s: %w", atespace, run.Name, err)
	}

	sandboxClass := res.GetActor().GetStatus().GetWorkerAssignment().GetSandboxRuntime().GetSandboxClass()
	if atCfg.IsRequireMicroVM() && sandboxClass != "" && sandboxClass != "microvm" {
		r.cleanupActor(ctx, atespace, run.Name, atespaceClass)
		fail(st, now, "Refused", fmt.Sprintf("atespace %s requires microvm, worker assigned %q", atespace, sandboxClass))
		return ctrl.Result{}, r.writeStatus(ctx, run, *st)
	}
	if sandboxClass != "" {
		st.SandboxClass = sandboxClass
	}

	installOpen := !resumed && run.Spec.Loop.Checks && run.Spec.SourceTag == ""
	if err := r.startHarness(ctx, run, runID, atespace, atespaceClass, resumed, installOpen); err != nil {
		return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)
	}

	if r.Metrics != nil && !resumed {
		src := "golden"
		if run.Spec.SourceTag != "" {
			src = "tag"
		}
		r.Metrics.ActorStart(ctx, atespaceClass, src, r.now().Sub(startT))
	}

	st.Phase = "Running"
	if st.StartedAt == "" {
		st.StartedAt = now.UTC().Format(time.RFC3339)
	}
	if !apimeta.IsStatusConditionTrue(st.Conditions, "Ready") {
		setCond(st, "Ready", metav1.ConditionTrue, "Created", "")
	}
	return ctrl.Result{RequeueAfter: r.pollInterval()}, r.writeStatus(ctx, run, *st)
}

func (r *SubstrateReconciler) startHarness(
	ctx context.Context,
	run *v1alpha1.AgentRun,
	runID, atespace, atespaceClass string,
	resumed, waitInstallClose bool,
) error {
	req := buildBootstrapRequest(r.Cfg, run, runID, resumed, waitInstallClose)
	err := r.Router.Start(ctx, atespace, run.Name, req)
	r.recordOp(ctx, atespaceClass, "bootstrap", err)
	if err != nil && !errors.Is(err, substrate.ErrAlreadyStarted) {
		return fmt.Errorf("bootstrap %s/%s: %w", atespace, run.Name, err)
	}
	return nil
}

func (r *SubstrateReconciler) captureImplementerTag(
	ctx context.Context,
	st *v1alpha1.AgentRunStatus,
	runID, atespace, actorName, atespaceClass string,
) {
	_, err := r.Control.SuspendActor(ctx, &ateapiv1.SuspendActorRequest{
		Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
		Options: &ateapiv1.SuspendOptions{
			Mode: ateapiv1.DurabilityMode_DURABILITY_MODE_SYNCHRONOUS,
		},
	})
	r.recordOp(ctx, atespaceClass, "suspend", err)
	if err != nil {
		r.log().Warn("substrate implementer tag suspend failed; proceeding without snapshotTag", "run", actorName, "err", err)
		return
	}
	tagName := "tag-" + runID
	_, err = r.Control.CreateTag(ctx, &ateapiv1.CreateTagRequest{
		Tag: &ateapiv1.Tag{
			Metadata: &ateapiv1.ResourceMetadata{
				Atespace: atespace,
				Name:     tagName,
			},
			Scope:       ateapiv1.TagScope_TAG_SCOPE_ATESPACE,
			SourceActor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
		},
	})
	r.recordOp(ctx, atespaceClass, "tag_create", err)
	if err != nil && !errors.Is(err, substrate.ErrAlreadyExists) {
		r.log().Warn("substrate implementer CreateTag failed; proceeding without snapshotTag", "run", actorName, "tag", tagName, "err", err)
		return
	}
	st.SnapshotTag = tagName
}

func (r *SubstrateReconciler) deleteTag(ctx context.Context, atespace, tagName string) error {
	_, err := r.Control.DeleteTag(ctx, &ateapiv1.DeleteTagRequest{
		Tag: &ateapiv1.ObjectRef{Atespace: atespace, Name: tagName},
	})
	r.recordOp(ctx, r.Cfg.Substrate.AtespaceClassOf(atespace), "tag_delete", err)
	if err != nil && !errors.Is(err, substrate.ErrNotFound) {
		return fmt.Errorf("delete tag %s/%s: %w", atespace, tagName, err)
	}
	return nil
}

func (r *SubstrateReconciler) deleteEgress(ctx context.Context, atespace, actorName, atespaceClass string) {
	_, err := r.Control.DeleteActorEgressPolicy(ctx, &ateapiv1.DeleteActorEgressPolicyRequest{
		Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
		Name:  egressPolicySingletonName,
	})
	r.recordOp(ctx, atespaceClass, "egress_delete", err)
	if err != nil && !errors.Is(err, substrate.ErrNotFound) {
		r.log().Warn("substrate delete egress policy failed", "actor", atespace+"/"+actorName, "err", err)
	}
}

func (r *SubstrateReconciler) deleteActor(ctx context.Context, atespace, actorName, atespaceClass string) {
	_, err := r.Control.DeleteActor(ctx, &ateapiv1.DeleteActorRequest{
		Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
	})
	r.recordOp(ctx, atespaceClass, "delete", err)
	if err != nil && !errors.Is(err, substrate.ErrNotFound) {
		r.log().Warn("substrate delete actor failed", "actor", atespace+"/"+actorName, "err", err)
	}
}

func (r *SubstrateReconciler) cleanupActor(ctx context.Context, atespace, actorName, atespaceClass string) {
	r.deleteEgress(ctx, atespace, actorName, atespaceClass)
	r.deleteActor(ctx, atespace, actorName, atespaceClass)
}

func (r *SubstrateReconciler) hasMicroVMWorker(ctx context.Context, selector map[string]string) (bool, error) {
	resp, err := r.Control.ListWorkers(ctx, &ateapiv1.ListWorkersRequest{})
	if err != nil {
		return false, err
	}
	for _, w := range resp.GetWorkers() {
		if w.GetStatus().GetState() != ateapiv1.WorkerState_WORKER_STATE_ACTIVE {
			continue
		}
		if !workerMatches(w.GetLabels(), selector) {
			continue
		}
		for _, sc := range w.GetStatus().GetSandboxClasses() {
			if sc.GetSandboxClass() == "microvm" {
				return true, nil
			}
		}
	}
	return false, nil
}

func workerMatches(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

func (r *SubstrateReconciler) atCapacity(ctx context.Context, selfName, atespace, atespaceClass string) (bool, error) {
	maxConc := r.Cfg.Substrate.MaxConcurrentActors
	if maxConc <= 0 {
		return false, nil
	}
	var list v1alpha1.AgentRunList
	if err := r.Client.List(ctx, &list, client.InNamespace(r.Cfg.Namespace)); err != nil {
		return false, fmt.Errorf("list agentruns for capacity: %w", err)
	}
	active := 0
	for i := range list.Items {
		item := &list.Items[i]
		if item.Name == selfName {
			continue
		}
		if runwatch.Terminal(item.Status.Phase) || item.Status.Phase == "Suspended" {
			continue
		}
		if item.Status.ActorUID == "" && item.Status.Phase != "Running" {
			continue
		}
		itemAt := item.Status.Atespace
		if itemAt == "" {
			if ac, ok := r.Cfg.Substrate.AtespaceFor(class(item)); ok {
				itemAt = ac.Name
			}
		}
		if itemAt == atespace {
			active++
		}
	}
	if r.Metrics != nil {
		r.Metrics.ActiveActors(ctx, atespaceClass, "gvisor", int64(active))
	}
	return active >= maxConc, nil
}

func deadlineExceeded(run *v1alpha1.AgentRun, st *v1alpha1.AgentRunStatus, now time.Time) bool {
	maxMins := run.Spec.Budget.MaxMinutes
	if maxMins <= 0 {
		maxMins = defaultMaxMinutes
	}
	maxDur := time.Duration(maxMins) * time.Minute

	if run.Spec.Suspendable {
		resumedStr := run.Annotations[runwatch.ResumedAtAnnotation]
		remStr := run.Annotations[runwatch.RemainingSecondsAnnotation]
		if resumedStr != "" && remStr != "" {
			if resumedAt, err := time.Parse(time.RFC3339, resumedStr); err == nil {
				if remSec, err := strconv.ParseInt(remStr, 10, 64); err == nil {
					if remSec < minSuspendRemainingSeconds {
						remSec = minSuspendRemainingSeconds
					}
					remDur := min(time.Duration(remSec)*time.Second, maxDur)
					return !now.Before(resumedAt.Add(remDur))
				}
			}
		}
	}

	if st.StartedAt == "" {
		return false
	}
	startedAt, err := time.Parse(time.RFC3339, st.StartedAt)
	if err != nil {
		return false
	}
	return !now.Before(startedAt.Add(maxDur))
}

// buildBootstrapRequest constructs the one-shot JSON payload posted to /maku/start.
// It never carries real credentials: atenet-egress injects them outside the sandbox.
func buildBootstrapRequest(cfg Config, run *v1alpha1.AgentRun, runID string, resumed, waitInstallClose bool) wire.BootstrapRequest {
	m := cfg.GatewayModel(run)
	taskText := run.Spec.Task.Text
	if taskText == "" && run.Spec.Task.URL != "" {
		taskText = fmt.Sprintf("Work on %s.\n", run.Spec.Task.URL)
	}

	var labels []string
	if raw := run.Annotations[runwatch.LabelAllowlistAnnotation]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &labels)
	}
	var lessons []string
	if ls := run.Annotations[runs.AnnLessons]; runs.ValidLessons(ls) {
		for _, part := range strings.Split(ls, ",") {
			if p := strings.TrimSpace(part); p != "" {
				lessons = append(lessons, p)
			}
		}
	}
	var maxMicroUSD int64
	if usd, err := strconv.ParseInt(run.Annotations[runs.AnnMaxMicroUSD], 10, 64); err == nil && usd > 0 {
		maxMicroUSD = usd
	}
	var services []string
	for _, s := range run.Spec.Services {
		services = append(services, string(s))
	}

	req := wire.BootstrapRequest{
		RunID:           runID,
		Role:            run.Spec.Role,
		Repository:      run.Spec.Repository,
		BaseRef:         run.Spec.BaseRef,
		Branch:          Branch(run, runID),
		Model:           m.Name,
		LightModel:      m.Light,
		JudgeModel:      m.Judge,
		Effort:          run.Spec.Effort,
		DataClass:       class(run),
		ConversationID:  string(run.UID),
		RoomID:          run.Spec.RoomRef,
		TaskID:          run.Labels[LabelTask],
		TaskURL:         run.Spec.Task.URL,
		Task:            taskText,
		Rules:           Rules(run, runID),
		Harness:         cfg.harnessOf(run),
		GatewayURL:      m.BaseURL,
		LightGatewayURL: m.LightBaseURL,
		JudgeGatewayURL: m.JudgeBaseURL,
		Services:        services,
		Loop: wire.BootstrapLoop{
			Checks:        run.Spec.Loop.Checks,
			Search:        run.Spec.Loop.Search,
			StallSteps:    run.Spec.Loop.StallSteps,
			Continuations: run.Spec.Loop.Continuations,
			JudgeModel:    run.Spec.Loop.JudgeModel,
		},
		SafeOutputs:      safeOutputs(run),
		LabelAllowlist:   labels,
		ForgeRead:        forgeAPIDenied(run),
		Lessons:          lessons,
		SkillsCheckout:   run.Annotations[runs.AnnSkillsCheckout] == "1",
		PRDraft:          run.Spec.PRDraft,
		MaxTokens:        run.Spec.Budget.MaxTokens,
		MaxMicroUSD:      maxMicroUSD,
		MaxMinutes:       run.Spec.Budget.MaxMinutes,
		Resumed:          resumed,
		WaitInstallClose: waitInstallClose,
	}
	if run.Spec.RoomRef != "" && cfg.RoomToolsURL != "" {
		req.RoomToolsURL = cfg.RoomToolsURL
	}
	if cfg.ClusterToolsFor(run) {
		req.ClusterToolsURL = cfg.ClusterTools.URL
	}
	if cfg.Tracing.enabled() {
		req.OTLPEndpoint = cfg.Tracing.OTLPEndpoint
		req.Traceparent = run.Annotations["agents.ogenki.io/traceparent"]
	}
	if screenshotsOn(run) {
		req.BrowserGateURL = browserGateURL + "/mcp"
	}
	if rt := run.Annotations[runs.AnnRoutine]; runs.ValidRoutine(rt) {
		req.Routine = rt
	}
	if sha := run.Annotations[runs.AnnRoutinePromptSHA]; runs.ValidRoutinePromptSHA(sha) {
		req.RoutinePromptSHA = sha
	}
	return req
}

func (r *SubstrateReconciler) writeStatus(ctx context.Context, run *v1alpha1.AgentRun, st v1alpha1.AgentRunStatus) error {
	if equality.Semantic.DeepEqual(run.Status, st) {
		return nil
	}
	run.Status = st
	return r.Client.Status().Update(ctx, run)
}
