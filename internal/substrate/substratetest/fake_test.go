// SPDX-License-Identifier: Apache-2.0

package substratetest

import (
	"errors"
	"testing"

	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

func TestFakeLifecycleAndInvariants(t *testing.T) {
	ctx := t.Context()
	f := NewFake()

	// Pre-seeded Atespaces and Workers.
	if _, err := f.GetAtespace(ctx, &ateapiv1.GetAtespaceRequest{Atespace: &ateapiv1.ObjectRef{Name: "maku-public"}}); err != nil {
		t.Fatalf("GetAtespace maku-public: %v", err)
	}
	if _, err := f.GetAtespace(ctx, &ateapiv1.GetAtespaceRequest{Atespace: &ateapiv1.ObjectRef{Name: "missing"}}); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("GetAtespace missing: err = %v, want ErrNotFound", err)
	}
	workers, err := f.ListWorkers(ctx, &ateapiv1.ListWorkersRequest{})
	if err != nil || len(workers.Workers) != 2 {
		t.Fatalf("ListWorkers = %d, err=%v", len(workers.Workers), err)
	}

	// Immutable ActorTemplate.
	tplReq := &ateapiv1.CreateActorTemplateRequest{
		ActorTemplate: &ateapiv1.ActorTemplate{
			Metadata: &ateapiv1.ResourceMetadata{Atespace: "maku-public", Name: "maku-opencode-small-1234"},
		},
	}
	tpl, err := f.CreateActorTemplate(ctx, tplReq)
	if err != nil || tpl.GetMetadata().GetUid() == "" {
		t.Fatalf("CreateActorTemplate: %v", err)
	}
	if _, err := f.CreateActorTemplate(ctx, tplReq); !errors.Is(err, substrate.ErrAlreadyExists) {
		t.Fatalf("duplicate CreateActorTemplate: err = %v, want ErrAlreadyExists", err)
	}

	// CreateActor enforces unique (atespace, name).
	actReq := &ateapiv1.CreateActorRequest{
		Actor: &ateapiv1.Actor{
			Metadata:      &ateapiv1.ResourceMetadata{Atespace: "maku-public", Name: "run-abcdefgh"},
			ActorTemplate: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "maku-opencode-small-1234"},
			WorkerSelector: &ateapiv1.Selector{
				MatchLabels: map[string]string{"maku.ogenki.io/pool": "public-gvisor"},
			},
		},
	}
	act, err := f.CreateActor(ctx, actReq)
	if err != nil || act.GetStatus().GetState() != ateapiv1.ActorState_ACTOR_STATE_SUSPENDED {
		t.Fatalf("CreateActor: %+v, err=%v", act, err)
	}
	if _, err := f.CreateActor(ctx, actReq); !errors.Is(err, substrate.ErrAlreadyExists) {
		t.Fatalf("duplicate CreateActor: err = %v, want ErrAlreadyExists", err)
	}

	// EgressPolicy CRUD.
	actRef := &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "run-abcdefgh"}
	ep, err := f.CreateActorEgressPolicy(ctx, &ateapiv1.CreateActorEgressPolicyRequest{
		Actor:        actRef,
		EgressPolicy: &ateapiv1.EgressPolicy{Metadata: &ateapiv1.ResourceMetadata{Atespace: "maku-public", Name: "default"}},
	})
	if err != nil || ep.GetMetadata().GetVersion() != 1 {
		t.Fatalf("CreateActorEgressPolicy: %+v, err=%v", ep, err)
	}
	ep2, err := f.UpdateActorEgressPolicy(ctx, &ateapiv1.UpdateActorEgressPolicyRequest{
		Actor:        actRef,
		EgressPolicy: &ateapiv1.EgressPolicy{Metadata: &ateapiv1.ResourceMetadata{Atespace: "maku-public", Name: "default"}},
	})
	if err != nil || ep2.GetMetadata().GetVersion() != 2 {
		t.Fatalf("UpdateActorEgressPolicy: %+v, err=%v", ep2, err)
	}

	// Exhausted injection fails ResumeActor with ErrResourceExhausted.
	f.SetExhausted("maku-public", true)
	if _, err := f.ResumeActor(ctx, &ateapiv1.ResumeActorRequest{Actor: actRef}); !errors.Is(err, substrate.ErrResourceExhausted) {
		t.Fatalf("ResumeActor while exhausted: err = %v, want ErrResourceExhausted", err)
	}
	f.SetExhausted("maku-public", false)

	// ResumeActor succeeds and assigns worker with gvisor sandbox class.
	res, err := f.ResumeActor(ctx, &ateapiv1.ResumeActorRequest{Actor: actRef})
	if err != nil || !res.Resumed || res.Actor.GetStatus().GetWorkerAssignment().GetSandboxRuntime().GetSandboxClass() != "gvisor" {
		t.Fatalf("ResumeActor: %+v, err=%v", res, err)
	}

	// Router Start idempotency and 409 conflict.
	boot := wire.BootstrapRequest{RunID: "abcdefgh", Role: "implementer", Repository: "org/repo", WaitInstallClose: true}
	if err := f.Start(ctx, "maku-public", "run-abcdefgh", boot); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := f.Start(ctx, "maku-public", "run-abcdefgh", boot); err != nil {
		t.Fatalf("idempotent Start: %v", err)
	}
	bootOther := boot
	bootOther.RunID = "zzzzzzzz"
	if err := f.Start(ctx, "maku-public", "run-abcdefgh", bootOther); !errors.Is(err, substrate.ErrAlreadyStarted) {
		t.Fatalf("conflicting Start: err = %v, want ErrAlreadyStarted", err)
	}

	// Phase transitions and BeginAgent / Stop.
	f.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{RunID: "abcdefgh", Phase: wire.HarnessPhaseInstallDone})
	if err := f.BeginAgent(ctx, "maku-public", "run-abcdefgh"); err != nil {
		t.Fatalf("BeginAgent: %v", err)
	}
	if !f.BeginAgentCalled("maku-public", "run-abcdefgh") {
		t.Fatal("BeginAgentCalled = false")
	}
	st, err := f.Status(ctx, "maku-public", "run-abcdefgh")
	if err != nil || st.Phase != wire.HarnessPhaseRunning {
		t.Fatalf("Status after BeginAgent = %+v, err=%v", st, err)
	}
	if err := f.Stop(ctx, "maku-public", "run-abcdefgh"); err != nil || !f.StopCalled("maku-public", "run-abcdefgh") {
		t.Fatalf("Stop: err=%v called=%v", err, f.StopCalled("maku-public", "run-abcdefgh"))
	}

	// CreateTag requires SUSPENDED state.
	tagReq := &ateapiv1.CreateTagRequest{
		Tag: &ateapiv1.Tag{
			Metadata:    &ateapiv1.ResourceMetadata{Atespace: "maku-public", Name: "tag-abcdefgh"},
			SourceActor: actRef,
		},
	}
	if _, err := f.CreateTag(ctx, tagReq); err == nil {
		t.Fatal("CreateTag on RUNNING actor should fail")
	}
	if _, err := f.SuspendActor(ctx, &ateapiv1.SuspendActorRequest{Actor: actRef}); err != nil {
		t.Fatalf("SuspendActor: %v", err)
	}
	tag, err := f.CreateTag(ctx, tagReq)
	if err != nil || tag.GetStatus().GetActorTemplateUid() == "" {
		t.Fatalf("CreateTag: %+v, err=%v", tag, err)
	}
	tags, err := f.ListTags(ctx, &ateapiv1.ListTagsRequest{Atespace: "maku-public"})
	if err != nil || len(tags.Tags) != 1 {
		t.Fatalf("ListTags = %d, err=%v", len(tags.Tags), err)
	}

	// CrashActor moves Actor to ACTOR_STATE_CRASHED.
	if err := f.CrashActor("maku-public", "run-abcdefgh", "worker drained"); err != nil {
		t.Fatalf("CrashActor: %v", err)
	}
	crashed, err := f.GetActor(ctx, &ateapiv1.GetActorRequest{Actor: actRef})
	if err != nil || crashed.GetStatus().GetState() != ateapiv1.ActorState_ACTOR_STATE_CRASHED {
		t.Fatalf("crashed actor = %+v, err=%v", crashed, err)
	}

	// DeleteActorEgressPolicy, DeleteActor, DeleteTag.
	if _, err := f.DeleteActorEgressPolicy(ctx, &ateapiv1.DeleteActorEgressPolicyRequest{Actor: actRef, Name: "default"}); err != nil {
		t.Fatalf("DeleteActorEgressPolicy: %v", err)
	}
	if _, err := f.DeleteActor(ctx, &ateapiv1.DeleteActorRequest{Actor: actRef}); err != nil {
		t.Fatalf("DeleteActor: %v", err)
	}
	if _, err := f.DeleteTag(ctx, &ateapiv1.DeleteTagRequest{Tag: &ateapiv1.ObjectRef{Atespace: "maku-public", Name: "tag-abcdefgh"}}); err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}
}
