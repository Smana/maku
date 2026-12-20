// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrate/substratetest"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

func newSubstrateTestHarness(t *testing.T, cfg Config, objs ...client.Object) (*SubstrateReconciler, client.Client, *substratetest.Fake, *time.Time) {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.AgentRun{}).WithObjects(objs...).Build()
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	sf := substratetest.NewFake()
	sf.Now = func() time.Time { return clock }
	m, err := metrics.NewSubstrate(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &SubstrateReconciler{
		Client:       c,
		Control:      sf,
		Router:       sf,
		Cfg:          cfg,
		Now:          func() time.Time { return clock },
		Log:          slog.New(slog.DiscardHandler),
		Metrics:      m,
		PollInterval: time.Second,
	}
	return r, c, sf, &clock
}

func getRun(t *testing.T, c client.Client, name string) *v1alpha1.AgentRun {
	t.Helper()
	out := &v1alpha1.AgentRun{}
	if err := c.Get(t.Context(), key(name), out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSubstrateReconcileHappyPathAndImplementerTag(t *testing.T) {
	cfg := substrateTestConfig(t)
	ar := run("run-abcdefgh")
	r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
	req := ctrl.Request{NamespacedName: key("run-abcdefgh")}

	// 1. Provision Actor, EgressPolicy, ResumeActor, POST /maku/start.
	res, err := r.Reconcile(t.Context(), req)
	if err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	if res.RequeueAfter != time.Second {
		t.Fatalf("RequeueAfter = %s, want 1s", res.RequeueAfter)
	}
	got := getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Running" || got.Status.ActorUID == "" || got.Status.Atespace != "maku-public" || got.Status.SandboxClass != "gvisor" {
		t.Fatalf("unexpected running status: %+v", got.Status)
	}
	boot, ok := sf.HarnessBootstrap("maku-public", "run-abcdefgh")
	if !ok {
		t.Fatal("expected /maku/start bootstrap")
	}
	rawBoot, _ := json.Marshal(boot)
	for _, secret := range []string{"ghp_", "sk-", "Authorization"} {
		if strings.Contains(string(rawBoot), secret) {
			t.Errorf("bootstrap payload must not contain %q", secret)
		}
	}

	// 2. Harness finishes cleanly (exitCode=0) -> implementer captures VOLUMES Tag tag-abcdefgh.
	sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{
		RunID:    "abcdefgh",
		Phase:    wire.HarnessPhaseFinished,
		ExitCode: 0,
	})
	res, err = r.Reconcile(t.Context(), req)
	if err != nil {
		t.Fatalf("finish reconcile: %v", err)
	}
	if res.RequeueAfter != 0 {
		t.Fatalf("terminal run should not requeue, got %s", res.RequeueAfter)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Succeeded" || got.Status.FinishedAt == "" || got.Status.SnapshotTag != "tag-abcdefgh" {
		t.Fatalf("unexpected finished status: %+v", got.Status)
	}
	if _, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-abcdefgh"}}); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("expected actor deleted, got %v", err)
	}
	if _, err := sf.GetTag(t.Context(), &ateapiv1.GetTagRequest{Tag: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "tag-abcdefgh"}}); err != nil {
		t.Fatalf("expected tag-abcdefgh to exist: %v", err)
	}

	// 3. Patching ReleaseTagAnnotation == "true" deletes the Tag and clears status.snapshotTag.
	got.Annotations = map[string]string{runwatch.ReleaseTagAnnotation: "true"}
	if err := c.Update(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(t.Context(), req); err != nil {
		t.Fatalf("release tag reconcile: %v", err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.SnapshotTag != "" {
		t.Fatalf("expected snapshotTag cleared, got %q", got.Status.SnapshotTag)
	}
	if _, err := sf.GetTag(t.Context(), &ateapiv1.GetTagRequest{Tag: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "tag-abcdefgh"}}); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("expected tag deleted, got %v", err)
	}
}

func TestSubstrateReconcileReviewerNoTagAndTagErrorNonFatal(t *testing.T) {
	t.Run("reviewer does not capture tag", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Role = "reviewer" })
		r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
		req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{Phase: wire.HarnessPhaseFinished, ExitCode: 0})
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Succeeded" || got.Status.SnapshotTag != "" {
			t.Fatalf("reviewer status = %+v", got.Status)
		}
	})

	t.Run("implementer CreateTag failure still succeeds", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh")
		r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
		sf.CreateTagErr = errors.New("storage timeout")
		req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{Phase: wire.HarnessPhaseFinished, ExitCode: 0})
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Succeeded" || got.Status.SnapshotTag != "" {
			t.Fatalf("status = %+v, want Succeeded with empty snapshotTag", got.Status)
		}
	})
}

func TestSubstrateReconcileTwoPhaseInstallClose(t *testing.T) {
	cfg := substrateTestConfig(t)
	ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Spec.Loop.Checks = true
		r.Spec.Egress.Profiles = []v1alpha1.AgentRunEgressProfile{"golang"}
	})
	r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
	req := ctrl.Request{NamespacedName: key("run-abcdefgh")}

	// Phase 1: install window open, sentinel present.
	if _, err := r.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	ep1, ok := sf.EgressPolicy("maku-public", "run-abcdefgh")
	if !ok || !slices.Contains(findPassthroughHosts(ep1), wire.SubstrateSentinelHost) {
		t.Fatalf("expected sentinel in phase 1 egress: %+v", ep1)
	}
	boot, _ := sf.HarnessBootstrap("maku-public", "run-abcdefgh")
	if !boot.WaitInstallClose {
		t.Fatal("expected WaitInstallClose=true on checks run")
	}

	// Harness signals install_done -> controller narrows egress and calls BeginAgent.
	sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{RunID: "abcdefgh", Phase: wire.HarnessPhaseInstallDone})
	if _, err := r.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	ep2, _ := sf.EgressPolicy("maku-public", "run-abcdefgh")
	if slices.Contains(findPassthroughHosts(ep2), wire.SubstrateSentinelHost) {
		t.Fatalf("sentinel must be stripped in phase 2: %v", findPassthroughHosts(ep2))
	}
	if !sf.BeginAgentCalled("maku-public", "run-abcdefgh") {
		t.Fatal("expected BeginAgent called after egress update")
	}

	// Finish cleanly.
	sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{RunID: "abcdefgh", Phase: wire.HarnessPhaseFinished, ExitCode: 0})
	if _, err := r.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if got := getRun(t, c, "run-abcdefgh"); got.Status.Phase != "Succeeded" {
		t.Fatalf("phase = %q, want Succeeded", got.Status.Phase)
	}
}

func TestSubstrateReconcileSourceTag(t *testing.T) {
	cfg := substrateTestConfig(t)
	r1 := run("run-aaaaaaaa")
	r2 := run("run-bbbbbbbb", func(r *v1alpha1.AgentRun) {
		r.Spec.Loop.Checks = true
		r.Spec.SourceTag = "tag-aaaaaaaa"
	})
	rec, _, sf, _ := newSubstrateTestHarness(t, cfg, r1, r2)

	// Run 1 finishes and creates tag-aaaaaaaa.
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-aaaaaaaa")}); err != nil {
		t.Fatal(err)
	}
	sf.SetHarnessStatus("maku-public", "run-aaaaaaaa", wire.HarnessStatus{Phase: wire.HarnessPhaseFinished, ExitCode: 0})
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-aaaaaaaa")}); err != nil {
		t.Fatal(err)
	}

	// Run 2 starts from sourceTag tag-aaaaaaaa and skips install window.
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-bbbbbbbb")}); err != nil {
		t.Fatalf("reconcile run 2: %v", err)
	}
	actor, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-bbbbbbbb"}})
	if err != nil {
		t.Fatal(err)
	}
	if actor.GetSourceTag().GetName() != "tag-aaaaaaaa" {
		t.Fatalf("actor sourceTag = %+v, want tag-aaaaaaaa", actor.GetSourceTag())
	}
	boot, _ := sf.HarnessBootstrap("maku-public", "run-bbbbbbbb")
	if boot.WaitInstallClose || boot.Resumed {
		t.Fatalf("expected WaitInstallClose=false, Resumed=false for sourceTag start, got %+v", boot)
	}
}

func TestSubstrateReconcileInternalRequireMicroVM(t *testing.T) {
	cfg := substrateTestConfig(t)
	ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Spec.DataClass = "internal"
		r.Spec.Model = "tier-standard"
	})

	t.Run("succeeds with microvm worker", func(t *testing.T) {
		r, c, _, _ := newSubstrateTestHarness(t, cfg, ar.DeepCopy())
		if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-abcdefgh")}); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Running" || got.Status.Atespace != "maku-internal" || got.Status.SandboxClass != "microvm" {
			t.Fatalf("status = %+v", got.Status)
		}
	})

	t.Run("refuses when internal pool only has gvisor", func(t *testing.T) {
		r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar.DeepCopy())
		sf.SetWorkers([]*ateapiv1.Worker{
			{
				Metadata: &ateapiv1.ResourceMetadata{Name: "w-gvisor"},
				Labels:   map[string]string{"maku.ogenki.io/pool": "internal-microvm"},
				Status: &ateapiv1.WorkerStatus{
					State:          ateapiv1.WorkerState_WORKER_STATE_ACTIVE,
					SandboxClasses: []*ateapiv1.WorkerSandboxClass{{SandboxClass: "gvisor"}},
				},
			},
		})
		if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-abcdefgh")}); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Failed" {
			t.Fatalf("phase = %q, want Failed", got.Status.Phase)
		}
		cond := apimeta.FindStatusCondition(got.Status.Conditions, "Invalid")
		if cond == nil || cond.Reason != "Refused" {
			t.Fatalf("Invalid condition = %+v, want Refused", cond)
		}
	})
}

func TestSubstrateReconcileDeadlineAndRevocation(t *testing.T) {
	t.Run("hard deadline stops and deletes actor", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Budget.MaxMinutes = 10 })
		r, c, sf, clock := newSubstrateTestHarness(t, cfg, ar)
		req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		*clock = clock.Add(10 * time.Minute)
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Failed" || got.Status.Reason != ReasonDeadlineExceeded {
			t.Fatalf("status = %+v, want Failed/DeadlineExceeded", got.Status)
		}
		if !sf.StopCalled("maku-public", "run-abcdefgh") {
			t.Fatal("expected /maku/stop called on deadline")
		}
		if _, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-abcdefgh"}}); !errors.Is(err, substrate.ErrNotFound) {
			t.Fatalf("expected actor deleted, got %v", err)
		}
	})

	t.Run("manual revoke deletes egress and actor without stop", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh")
		r, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
		req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		got.Annotations = map[string]string{runwatch.RevokedAnnotation: "manual"}
		if err := c.Update(t.Context(), got); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got = getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Revoked" || got.Status.Reason != "manual" {
			t.Fatalf("status = %+v, want Revoked/manual", got.Status)
		}
		if sf.StopCalled("maku-public", "run-abcdefgh") {
			t.Fatal("manual revoke must skip /maku/stop")
		}
	})
}

func TestSubstrateReconcileCapacityAndCrash(t *testing.T) {
	t.Run("maxConcurrentActors holds Pending/PoolCapacity", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		cfg.Substrate.MaxConcurrentActors = 1
		r1 := run("run-aaaaaaaa")
		r2 := run("run-bbbbbbbb")
		rec, c, _, _ := newSubstrateTestHarness(t, cfg, r1, r2)
		if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-aaaaaaaa")}); err != nil {
			t.Fatal(err)
		}
		res, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-bbbbbbbb")})
		if err != nil {
			t.Fatal(err)
		}
		if res.RequeueAfter != poolCapacityRetry {
			t.Fatalf("RequeueAfter = %s, want %s", res.RequeueAfter, poolCapacityRetry)
		}
		got := getRun(t, c, "run-bbbbbbbb")
		if got.Status.Phase != "Pending" {
			t.Fatalf("phase = %q, want Pending", got.Status.Phase)
		}
		cond := apimeta.FindStatusCondition(got.Status.Conditions, "Ready")
		if cond == nil || cond.Reason != ReasonPoolCapacity {
			t.Fatalf("Ready condition = %+v, want PoolCapacity", cond)
		}
	})

	t.Run("ErrResourceExhausted holds Pending/PoolCapacity", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh")
		rec, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
		sf.SetExhausted("maku-public", true)
		res, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-abcdefgh")})
		if err != nil {
			t.Fatal(err)
		}
		if res.RequeueAfter != poolCapacityRetry {
			t.Fatalf("RequeueAfter = %s, want %s", res.RequeueAfter, poolCapacityRetry)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Pending" {
			t.Fatalf("phase = %q, want Pending", got.Status.Phase)
		}
		// Pool recovers -> next reconcile resumes and runs.
		sf.SetExhausted("maku-public", false)
		if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-abcdefgh")}); err != nil {
			t.Fatal(err)
		}
		if got := getRun(t, c, "run-abcdefgh"); got.Status.Phase != "Running" {
			t.Fatalf("phase after recovery = %q, want Running", got.Status.Phase)
		}
	})

	t.Run("ACTOR_STATE_CRASHED maps to Failed/Disrupted", func(t *testing.T) {
		cfg := substrateTestConfig(t)
		ar := run("run-abcdefgh")
		rec, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
		req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
		if _, err := rec.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if err := sf.CrashActor("maku-public", "run-abcdefgh", "worker node lost"); err != nil {
			t.Fatal(err)
		}
		if _, err := rec.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		got := getRun(t, c, "run-abcdefgh")
		if got.Status.Phase != "Failed" || got.Status.Reason != ReasonDisrupted {
			t.Fatalf("status = %+v, want Failed/Disrupted", got.Status)
		}
	})
}

func TestSubstrateReconcileVolumesSuspendResume(t *testing.T) {
	cfg := substrateTestConfig(t)
	cfg.Substrate.MaxConcurrentActors = 1
	ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Spec.Suspendable = true
		r.Spec.Budget.MaxMinutes = 60
	})
	other := run("run-cccccccc")
	rec, c, sf, clock := newSubstrateTestHarness(t, cfg, ar, other)
	req := ctrl.Request{NamespacedName: key("run-abcdefgh")}

	// Start run-abcdefgh.
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}

	// Suspend via OperatingModeAnnotation.
	got := getRun(t, c, "run-abcdefgh")
	got.Annotations = map[string]string{
		runwatch.OperatingModeAnnotation:    "Suspended",
		runwatch.RemainingSecondsAnnotation: "600",
	}
	if err := c.Update(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Suspended" {
		t.Fatalf("phase = %q, want Suspended", got.Status.Phase)
	}
	actor, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-abcdefgh"}})
	if err != nil || actor.GetStatus().GetState() != ateapiv1.ActorState_ACTOR_STATE_SUSPENDED {
		t.Fatalf("actor state = %v, err = %v", actor.GetStatus().GetState(), err)
	}

	// Advance clock past original maxMinutes while Suspended: must NOT deadline-expire.
	*clock = clock.Add(2 * time.Hour)
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if got := getRun(t, c, "run-abcdefgh"); got.Status.Phase != "Suspended" {
		t.Fatalf("suspended run must not expire, got phase %q", got.Status.Phase)
	}

	// Suspended run must NOT count against maxConcurrentActors=1 (other run can start, then finish).
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-cccccccc")}); err != nil {
		t.Fatal(err)
	}
	if got := getRun(t, c, "run-cccccccc"); got.Status.Phase != "Running" {
		t.Fatalf("expected other run to start while first is Suspended, got %q", got.Status.Phase)
	}
	sf.SetHarnessStatus("maku-public", "run-cccccccc", wire.HarnessStatus{Phase: wire.HarnessPhaseFinished, ExitCode: 0})
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-cccccccc")}); err != nil {
		t.Fatal(err)
	}

	// Resume via OperatingModeAnnotation=Running + ResumedAtAnnotation.
	resumedAt := *clock
	got = getRun(t, c, "run-abcdefgh")
	got.Annotations[runwatch.OperatingModeAnnotation] = "Running"
	got.Annotations[runwatch.ResumedAtAnnotation] = resumedAt.Format(time.RFC3339)
	if err := c.Update(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Running" {
		t.Fatalf("phase after resume = %q, want Running", got.Status.Phase)
	}

	// RemainingSeconds=600 -> after 10 min from resumedAt, deadline triggers.
	*clock = resumedAt.Add(10 * time.Minute)
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Failed" || got.Status.Reason != ReasonDeadlineExceeded {
		t.Fatalf("after remaining-seconds elapsed: status = %+v, want Failed/DeadlineExceeded", got.Status)
	}
}

func TestSubstrateReconcileRevokeWhileSuspended(t *testing.T) {
	cfg := substrateTestConfig(t)
	ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Suspendable = true })
	rec, c, sf, _ := newSubstrateTestHarness(t, cfg, ar)
	req := ctrl.Request{NamespacedName: key("run-abcdefgh")}

	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got := getRun(t, c, "run-abcdefgh")
	got.Annotations = map[string]string{runwatch.OperatingModeAnnotation: "Suspended"}
	if err := c.Update(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}

	got = getRun(t, c, "run-abcdefgh")
	got.Annotations[runwatch.RevokedAnnotation] = "manual"
	if err := c.Update(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Revoked" {
		t.Fatalf("phase = %q, want Revoked", got.Status.Phase)
	}
	if _, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-abcdefgh"}}); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("expected actor deleted, got %v", err)
	}
}

func TestSubstrateReconcileNonSuspendableIgnoresOperatingMode(t *testing.T) {
	cfg := substrateTestConfig(t)
	ar := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Spec.Suspendable = false
		r.Annotations = map[string]string{runwatch.OperatingModeAnnotation: "Suspended"}
	})
	rec, c, _, _ := newSubstrateTestHarness(t, cfg, ar)
	if _, err := rec.Reconcile(t.Context(), ctrl.Request{NamespacedName: key("run-abcdefgh")}); err != nil {
		t.Fatal(err)
	}
	if got := getRun(t, c, "run-abcdefgh"); got.Status.Phase != "Running" {
		t.Fatalf("non-suspendable run should stay Running, got %q", got.Status.Phase)
	}
}
