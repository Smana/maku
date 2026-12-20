// SPDX-License-Identifier: Apache-2.0

// Package substratetest provides a thread-safe in-memory fake of Agent Substrate's
// Control RPCs and atenet-router harness control server (/maku/{start,status,begin-agent,stop})
// enforcing Substrate's core invariants for deterministic unit and envtest suites.
package substratetest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

type key struct {
	atespace string
	name     string
}

type actorHarness struct {
	started   bool
	bootstrap wire.BootstrapRequest
	status    wire.HarnessStatus
	begun     bool
	stopped   bool
}

// Fake is a thread-safe in-memory fake implementing all Control methods of
// *substrate.Client and all harness control methods of *substrate.Router.
type Fake struct {
	mu sync.Mutex

	// Now overrides the fake's clock; defaults to time.Now.
	Now func() time.Time

	// Exhausted causes every ResumeActor call to fail with substrate.ErrResourceExhausted.
	Exhausted bool
	// ExhaustedAtespaces causes ResumeActor in the named Atespace to fail with ErrResourceExhausted.
	ExhaustedAtespaces map[string]bool
	// CreateTagErr, when non-nil, forces CreateTag to return this error.
	CreateTagErr error

	atespaces map[string]*ateapiv1.Atespace
	workers   []*ateapiv1.Worker
	templates map[key]*ateapiv1.ActorTemplate
	actors    map[key]*ateapiv1.Actor
	egress    map[key]*ateapiv1.EgressPolicy
	tags      map[key]*ateapiv1.Tag
	harness   map[key]*actorHarness

	seq int64
}

// NewFake returns a Fake pre-seeded with the standard maku-public and maku-internal
// Atespaces and two active Workers (gvisor for public, microvm for internal).
func NewFake() *Fake {
	f := &Fake{
		Now:                time.Now,
		ExhaustedAtespaces: map[string]bool{},
		atespaces:          map[string]*ateapiv1.Atespace{},
		templates:          map[key]*ateapiv1.ActorTemplate{},
		actors:             map[key]*ateapiv1.Actor{},
		egress:             map[key]*ateapiv1.EgressPolicy{},
		tags:               map[key]*ateapiv1.Tag{},
		harness:            map[key]*actorHarness{},
	}
	f.AddAtespace("maku-public")
	f.AddAtespace("maku-internal")
	f.SetWorkers([]*ateapiv1.Worker{
		{
			Metadata:        &ateapiv1.ResourceMetadata{Name: "worker-public-1", Uid: "w-uid-pub-1", Version: 1},
			WorkerNamespace: "ate-system",
			WorkerPool:      "public-gvisor",
			WorkerPod:       "worker-public-1",
			NodeName:        "node-public-1",
			Labels:          map[string]string{"maku.ogenki.io/pool": "public-gvisor"},
			Status: &ateapiv1.WorkerStatus{
				State: ateapiv1.WorkerState_WORKER_STATE_ACTIVE,
				SandboxClasses: []*ateapiv1.WorkerSandboxClass{
					{SandboxClass: "gvisor"},
				},
			},
		},
		{
			Metadata:        &ateapiv1.ResourceMetadata{Name: "worker-internal-1", Uid: "w-uid-int-1", Version: 1},
			WorkerNamespace: "ate-system",
			WorkerPool:      "internal-microvm",
			WorkerPod:       "worker-internal-1",
			NodeName:        "node-internal-1",
			Labels:          map[string]string{"maku.ogenki.io/pool": "internal-microvm"},
			Status: &ateapiv1.WorkerStatus{
				State: ateapiv1.WorkerState_WORKER_STATE_ACTIVE,
				SandboxClasses: []*ateapiv1.WorkerSandboxClass{
					{SandboxClass: "microvm"},
				},
			},
		},
	})
	return f
}

func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Fake) nextUID(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%08d", prefix, f.seq)
}

// AddAtespace registers an Atespace in the fake.
func (f *Fake) AddAtespace(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := timestamppb.New(f.now())
	f.atespaces[name] = &ateapiv1.Atespace{
		Metadata: &ateapiv1.ResourceMetadata{
			Name:       name,
			Uid:        f.nextUID("ate"),
			Version:    1,
			CreateTime: now,
			UpdateTime: now,
		},
	}
}

// RemoveAtespace deletes an Atespace from the fake (useful for negative preflight tests).
func (f *Fake) RemoveAtespace(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.atespaces, name)
}

// SetWorkers replaces the fake's Worker list.
func (f *Fake) SetWorkers(workers []*ateapiv1.Worker) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.workers = make([]*ateapiv1.Worker, 0, len(workers))
	for _, w := range workers {
		f.workers = append(f.workers, proto.Clone(w).(*ateapiv1.Worker))
	}
}

// SetExhausted toggles ErrResourceExhausted injection for a specific Atespace (or globally when empty).
func (f *Fake) SetExhausted(atespace string, exhausted bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if atespace == "" {
		f.Exhausted = exhausted
		return
	}
	if exhausted {
		f.ExhaustedAtespaces[atespace] = true
	} else {
		delete(f.ExhaustedAtespaces, atespace)
	}
}

// CrashActor transitions the named Actor to ACTOR_STATE_CRASHED with reason.
func (f *Fake) CrashActor(atespace, name, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.actors[key{atespace: atespace, name: name}]
	if !ok {
		return fmt.Errorf("crash actor %s/%s: %w", atespace, name, substrate.ErrNotFound)
	}
	a.Metadata.Version++
	a.Metadata.UpdateTime = timestamppb.New(f.now())
	a.Status.State = ateapiv1.ActorState_ACTOR_STATE_CRASHED
	a.Status.WorkerAssignment = nil
	a.Status.Crash = &ateapiv1.ActorCrash{
		Message:   reason,
		CrashTime: timestamppb.New(f.now()),
	}
	return nil
}

// SetHarnessStatus overrides the wire.HarnessStatus returned by Status for an Actor.
func (f *Fake) SetHarnessStatus(atespace, name string, st wire.HarnessStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key{atespace: atespace, name: name}
	h := f.harness[k]
	if h == nil {
		h = &actorHarness{}
		f.harness[k] = h
	}
	h.status = st
}

// HarnessBootstrap returns the BootstrapRequest recorded by Start for an Actor.
func (f *Fake) HarnessBootstrap(atespace, name string) (wire.BootstrapRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.harness[key{atespace: atespace, name: name}]
	if h == nil || !h.started {
		return wire.BootstrapRequest{}, false
	}
	return h.bootstrap, true
}

// BeginAgentCalled reports whether BeginAgent was called for an Actor.
func (f *Fake) BeginAgentCalled(atespace, name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.harness[key{atespace: atespace, name: name}]
	return h != nil && h.begun
}

// StopCalled reports whether Stop was called for an Actor.
func (f *Fake) StopCalled(atespace, name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.harness[key{atespace: atespace, name: name}]
	return h != nil && h.stopped
}

// EgressPolicy returns a copy of the Actor's current EgressPolicy, if present.
func (f *Fake) EgressPolicy(atespace, name string) (*ateapiv1.EgressPolicy, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ep, ok := f.egress[key{atespace: atespace, name: name}]
	if !ok {
		return nil, false
	}
	return proto.Clone(ep).(*ateapiv1.EgressPolicy), true
}

// GetAtespace returns the named Atespace or substrate.ErrNotFound.
func (f *Fake) GetAtespace(_ context.Context, req *ateapiv1.GetAtespaceRequest) (*ateapiv1.Atespace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := req.GetAtespace().GetName()
	a, ok := f.atespaces[name]
	if !ok {
		return nil, fmt.Errorf("substrate GetAtespace %q: %w", name, substrate.ErrNotFound)
	}
	return proto.Clone(a).(*ateapiv1.Atespace), nil
}

// ListWorkers returns all registered Workers.
func (f *Fake) ListWorkers(_ context.Context, _ *ateapiv1.ListWorkersRequest) (*ateapiv1.ListWorkersResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*ateapiv1.Worker, 0, len(f.workers))
	for _, w := range f.workers {
		out = append(out, proto.Clone(w).(*ateapiv1.Worker))
	}
	return &ateapiv1.ListWorkersResponse{Workers: out}, nil
}

// CreateActorTemplate creates an immutable ActorTemplate. Duplicate (atespace, name) returns
// substrate.ErrAlreadyExists.
func (f *Fake) CreateActorTemplate(_ context.Context, req *ateapiv1.CreateActorTemplateRequest) (*ateapiv1.ActorTemplate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tpl := req.GetActorTemplate()
	atespace := tpl.GetMetadata().GetAtespace()
	name := tpl.GetMetadata().GetName()
	if _, ok := f.atespaces[atespace]; !ok {
		return nil, fmt.Errorf("substrate CreateActorTemplate atespace %q: %w", atespace, substrate.ErrNotFound)
	}
	k := key{atespace: atespace, name: name}
	if existing, ok := f.templates[k]; ok {
		a := proto.Clone(existing).(*ateapiv1.ActorTemplate)
		b := proto.Clone(tpl).(*ateapiv1.ActorTemplate)
		a.Metadata, a.Status = nil, nil
		b.Metadata, b.Status = nil, nil
		if !proto.Equal(a, b) {
			return nil, fmt.Errorf("substrate CreateActorTemplate %s/%s (immutable spec mismatch): %w", atespace, name, substrate.ErrAlreadyExists)
		}
		return nil, fmt.Errorf("substrate CreateActorTemplate %s/%s: %w", atespace, name, substrate.ErrAlreadyExists)
	}
	stored := proto.Clone(tpl).(*ateapiv1.ActorTemplate)
	now := timestamppb.New(f.now())
	stored.Metadata = &ateapiv1.ResourceMetadata{
		Atespace:   atespace,
		Name:       name,
		Uid:        f.nextUID("tpl"),
		Version:    1,
		CreateTime: now,
		UpdateTime: now,
	}
	f.templates[k] = stored
	return proto.Clone(stored).(*ateapiv1.ActorTemplate), nil
}

// GetActorTemplate returns the named ActorTemplate or substrate.ErrNotFound.
func (f *Fake) GetActorTemplate(_ context.Context, req *ateapiv1.GetActorTemplateRequest) (*ateapiv1.ActorTemplate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActorTemplate()
	tpl, ok := f.templates[key{atespace: ref.GetAtespace(), name: ref.GetName()}]
	if !ok {
		return nil, fmt.Errorf("substrate GetActorTemplate %s/%s: %w", ref.GetAtespace(), ref.GetName(), substrate.ErrNotFound)
	}
	return proto.Clone(tpl).(*ateapiv1.ActorTemplate), nil
}

// ListActorTemplates lists ActorTemplates filtered by Atespace (or all when empty).
func (f *Fake) ListActorTemplates(_ context.Context, req *ateapiv1.ListActorTemplatesRequest) (*ateapiv1.ListActorTemplatesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ateapiv1.ActorTemplate
	for k, tpl := range f.templates {
		if req.GetAtespace() != "" && k.atespace != req.GetAtespace() {
			continue
		}
		out = append(out, proto.Clone(tpl).(*ateapiv1.ActorTemplate))
	}
	slices.SortFunc(out, func(a, b *ateapiv1.ActorTemplate) int {
		if a.Metadata.Atespace != b.Metadata.Atespace {
			if a.Metadata.Atespace < b.Metadata.Atespace {
				return -1
			}
			return 1
		}
		if a.Metadata.Name < b.Metadata.Name {
			return -1
		}
		if a.Metadata.Name > b.Metadata.Name {
			return 1
		}
		return 0
	})
	return &ateapiv1.ListActorTemplatesResponse{ActorTemplates: out}, nil
}

// CreateActor creates a new Actor in SUSPENDED state, enforcing Atespace, template, optional
// source_tag, and unique (atespace, name) invariants.
func (f *Fake) CreateActor(_ context.Context, req *ateapiv1.CreateActorRequest) (*ateapiv1.Actor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	in := req.GetActor()
	atespace := in.GetMetadata().GetAtespace()
	name := in.GetMetadata().GetName()
	if _, ok := f.atespaces[atespace]; !ok {
		return nil, fmt.Errorf("substrate CreateActor atespace %q: %w", atespace, substrate.ErrNotFound)
	}
	k := key{atespace: atespace, name: name}
	if _, exists := f.actors[k]; exists {
		return nil, fmt.Errorf("substrate CreateActor %s/%s: %w", atespace, name, substrate.ErrAlreadyExists)
	}
	tplRef := in.GetActorTemplate()
	if _, ok := f.templates[key{atespace: tplRef.GetAtespace(), name: tplRef.GetName()}]; !ok {
		return nil, fmt.Errorf("substrate CreateActor template %s/%s: %w", tplRef.GetAtespace(), tplRef.GetName(), substrate.ErrNotFound)
	}
	if st := in.GetSourceTag(); st != nil && st.GetName() != "" {
		tagAtespace := st.GetAtespace()
		if tagAtespace == "" {
			tagAtespace = atespace
		}
		if _, ok := f.tags[key{atespace: tagAtespace, name: st.GetName()}]; !ok {
			return nil, fmt.Errorf("substrate CreateActor sourceTag %s/%s: %w", tagAtespace, st.GetName(), substrate.ErrNotFound)
		}
	}
	stored := proto.Clone(in).(*ateapiv1.Actor)
	now := timestamppb.New(f.now())
	stored.Metadata = &ateapiv1.ResourceMetadata{
		Atespace:   atespace,
		Name:       name,
		Uid:        f.nextUID("act"),
		Version:    1,
		CreateTime: now,
		UpdateTime: now,
	}
	stored.Status = &ateapiv1.ActorStatus{
		State: ateapiv1.ActorState_ACTOR_STATE_SUSPENDED,
	}
	f.actors[k] = stored
	if _, ok := f.harness[k]; !ok {
		f.harness[k] = &actorHarness{
			status: wire.HarnessStatus{Phase: wire.HarnessPhaseIdle},
		}
	}
	return proto.Clone(stored).(*ateapiv1.Actor), nil
}

// GetActor returns the named Actor or substrate.ErrNotFound.
func (f *Fake) GetActor(_ context.Context, req *ateapiv1.GetActorRequest) (*ateapiv1.Actor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	a, ok := f.actors[key{atespace: ref.GetAtespace(), name: ref.GetName()}]
	if !ok {
		return nil, fmt.Errorf("substrate GetActor %s/%s: %w", ref.GetAtespace(), ref.GetName(), substrate.ErrNotFound)
	}
	return proto.Clone(a).(*ateapiv1.Actor), nil
}

// ListActors lists Actors filtered by Atespace (or all when empty).
func (f *Fake) ListActors(_ context.Context, req *ateapiv1.ListActorsRequest) (*ateapiv1.ListActorsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ateapiv1.Actor
	for k, a := range f.actors {
		if req.GetAtespace() != "" && k.atespace != req.GetAtespace() {
			continue
		}
		out = append(out, proto.Clone(a).(*ateapiv1.Actor))
	}
	slices.SortFunc(out, func(a, b *ateapiv1.Actor) int {
		if a.Metadata.Atespace != b.Metadata.Atespace {
			if a.Metadata.Atespace < b.Metadata.Atespace {
				return -1
			}
			return 1
		}
		if a.Metadata.Name < b.Metadata.Name {
			return -1
		}
		if a.Metadata.Name > b.Metadata.Name {
			return 1
		}
		return 0
	})
	return &ateapiv1.ListActorsResponse{Actors: out}, nil
}

// ResumeActor activates a suspended Actor on a matching active Worker.
func (f *Fake) ResumeActor(_ context.Context, req *ateapiv1.ResumeActorRequest) (*ateapiv1.ResumeActorResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	a, ok := f.actors[k]
	if !ok {
		return nil, fmt.Errorf("substrate ResumeActor %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	if a.Status.State == ateapiv1.ActorState_ACTOR_STATE_RUNNING {
		return &ateapiv1.ResumeActorResponse{
			Actor:   proto.Clone(a).(*ateapiv1.Actor),
			Resumed: false,
		}, nil
	}
	if f.Exhausted || f.ExhaustedAtespaces[k.atespace] {
		return nil, fmt.Errorf("substrate ResumeActor %s/%s: %w", k.atespace, k.name, substrate.ErrResourceExhausted)
	}
	worker := f.pickWorkerLocked(a)
	if worker == nil {
		return nil, fmt.Errorf("substrate ResumeActor %s/%s: no matching active worker: %w", k.atespace, k.name, substrate.ErrResourceExhausted)
	}
	sandboxClass := "gvisor"
	if scs := worker.GetStatus().GetSandboxClasses(); len(scs) > 0 && scs[0].GetSandboxClass() != "" {
		sandboxClass = scs[0].GetSandboxClass()
	}
	a.Metadata.Version++
	a.Metadata.UpdateTime = timestamppb.New(f.now())
	a.Status.State = ateapiv1.ActorState_ACTOR_STATE_RUNNING
	a.Status.WorkerAssignment = &ateapiv1.WorkerAssignment{
		Worker:          &ateapiv1.ObjectRef{Name: worker.GetMetadata().GetName()},
		WorkerNamespace: worker.GetWorkerNamespace(),
		WorkerPool:      worker.GetWorkerPool(),
		WorkerPod:       worker.GetWorkerPod(),
		NodeName:        worker.GetNodeName(),
		SandboxRuntime:  &ateapiv1.ActorSandboxRuntime{SandboxClass: sandboxClass},
	}
	return &ateapiv1.ResumeActorResponse{
		Actor:   proto.Clone(a).(*ateapiv1.Actor),
		Resumed: true,
	}, nil
}

func (f *Fake) pickWorkerLocked(a *ateapiv1.Actor) *ateapiv1.Worker {
	want := map[string]string{}
	if tpl := f.templates[key{atespace: a.GetActorTemplate().GetAtespace(), name: a.GetActorTemplate().GetName()}]; tpl != nil {
		maps.Copy(want, tpl.GetWorkerSelector().GetMatchLabels())
	}
	maps.Copy(want, a.GetWorkerSelector().GetMatchLabels())
	for _, w := range f.workers {
		if w.GetStatus().GetState() != ateapiv1.WorkerState_WORKER_STATE_ACTIVE {
			continue
		}
		if matchesLabels(w.GetLabels(), want) {
			return w
		}
	}
	return nil
}

func matchesLabels(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

// SuspendActor checkpoints a running Actor to a snapshot and moves it to SUSPENDED.
func (f *Fake) SuspendActor(_ context.Context, req *ateapiv1.SuspendActorRequest) (*ateapiv1.SuspendActorResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	a, ok := f.actors[k]
	if !ok {
		return nil, fmt.Errorf("substrate SuspendActor %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	if a.Status.State != ateapiv1.ActorState_ACTOR_STATE_SUSPENDED {
		a.Metadata.Version++
		a.Metadata.UpdateTime = timestamppb.New(f.now())
		a.Status.State = ateapiv1.ActorState_ACTOR_STATE_SUSPENDED
		a.Status.WorkerAssignment = nil
		a.Status.LastAssignedGeneration++
		gen := a.Status.LastAssignedGeneration
		tplUID := ""
		if tpl := f.templates[key{atespace: a.GetActorTemplate().GetAtespace(), name: a.GetActorTemplate().GetName()}]; tpl != nil {
			tplUID = tpl.GetMetadata().GetUid()
		}
		a.Status.Snapshots = append(a.Status.Snapshots, &ateapiv1.Snapshot{
			Uuid:             f.nextUID("snap"),
			Generation:       gen,
			Fidelity:         ateapiv1.SnapshotFidelity_SNAPSHOT_FIDELITY_VOLUMES,
			ActorTemplateUid: tplUID,
		})
	}
	return &ateapiv1.SuspendActorResponse{Actor: proto.Clone(a).(*ateapiv1.Actor)}, nil
}

// DeleteActor removes an Actor and its nested EgressPolicy.
func (f *Fake) DeleteActor(_ context.Context, req *ateapiv1.DeleteActorRequest) (*ateapiv1.Actor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	a, ok := f.actors[k]
	if !ok {
		return nil, fmt.Errorf("substrate DeleteActor %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	delete(f.actors, k)
	delete(f.egress, k)
	return proto.Clone(a).(*ateapiv1.Actor), nil
}

// GetActorEgressPolicy returns the Actor's singleton EgressPolicy or substrate.ErrNotFound.
func (f *Fake) GetActorEgressPolicy(_ context.Context, req *ateapiv1.GetActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	ep, ok := f.egress[k]
	if !ok {
		return nil, fmt.Errorf("substrate GetActorEgressPolicy %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	return proto.Clone(ep).(*ateapiv1.EgressPolicy), nil
}

// CreateActorEgressPolicy creates the Actor's singleton "default" EgressPolicy.
func (f *Fake) CreateActorEgressPolicy(_ context.Context, req *ateapiv1.CreateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	if _, ok := f.actors[k]; !ok {
		return nil, fmt.Errorf("substrate CreateActorEgressPolicy actor %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	if _, exists := f.egress[k]; exists {
		return nil, fmt.Errorf("substrate CreateActorEgressPolicy %s/%s: %w", k.atespace, k.name, substrate.ErrAlreadyExists)
	}
	ep := proto.Clone(req.GetEgressPolicy()).(*ateapiv1.EgressPolicy)
	now := timestamppb.New(f.now())
	name := ep.GetMetadata().GetName()
	if name == "" {
		name = "default"
	}
	ep.Metadata = &ateapiv1.ResourceMetadata{
		Atespace:   k.atespace,
		Name:       name,
		Uid:        f.nextUID("ep"),
		Version:    1,
		CreateTime: now,
		UpdateTime: now,
	}
	f.egress[k] = ep
	return proto.Clone(ep).(*ateapiv1.EgressPolicy), nil
}

// UpdateActorEgressPolicy replaces an existing Actor's EgressPolicy.
func (f *Fake) UpdateActorEgressPolicy(_ context.Context, req *ateapiv1.UpdateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	existing, ok := f.egress[k]
	if !ok {
		return nil, fmt.Errorf("substrate UpdateActorEgressPolicy %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	ep := proto.Clone(req.GetEgressPolicy()).(*ateapiv1.EgressPolicy)
	ep.Metadata = &ateapiv1.ResourceMetadata{
		Atespace:   existing.Metadata.Atespace,
		Name:       existing.Metadata.Name,
		Uid:        existing.Metadata.Uid,
		Version:    existing.Metadata.Version + 1,
		CreateTime: existing.Metadata.CreateTime,
		UpdateTime: timestamppb.New(f.now()),
	}
	f.egress[k] = ep
	return proto.Clone(ep).(*ateapiv1.EgressPolicy), nil
}

// DeleteActorEgressPolicy deletes an Actor's EgressPolicy.
func (f *Fake) DeleteActorEgressPolicy(_ context.Context, req *ateapiv1.DeleteActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetActor()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	ep, ok := f.egress[k]
	if !ok {
		return nil, fmt.Errorf("substrate DeleteActorEgressPolicy %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	delete(f.egress, k)
	return proto.Clone(ep).(*ateapiv1.EgressPolicy), nil
}

// CreateTag creates a snapshot Tag from a suspended Actor in the same Atespace.
func (f *Fake) CreateTag(_ context.Context, req *ateapiv1.CreateTagRequest) (*ateapiv1.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.CreateTagErr != nil {
		return nil, f.CreateTagErr
	}
	in := req.GetTag()
	atespace := in.GetMetadata().GetAtespace()
	name := in.GetMetadata().GetName()
	if _, ok := f.atespaces[atespace]; !ok {
		return nil, fmt.Errorf("substrate CreateTag atespace %q: %w", atespace, substrate.ErrNotFound)
	}
	tk := key{atespace: atespace, name: name}
	if _, exists := f.tags[tk]; exists {
		return nil, fmt.Errorf("substrate CreateTag %s/%s: %w", atespace, name, substrate.ErrAlreadyExists)
	}
	src := in.GetSourceActor()
	actor, ok := f.actors[key{atespace: src.GetAtespace(), name: src.GetName()}]
	if !ok {
		return nil, fmt.Errorf("substrate CreateTag source actor %s/%s: %w", src.GetAtespace(), src.GetName(), substrate.ErrNotFound)
	}
	if actor.GetStatus().GetState() != ateapiv1.ActorState_ACTOR_STATE_SUSPENDED {
		return nil, fmt.Errorf("substrate CreateTag source actor %s/%s must be SUSPENDED (state=%s)", src.GetAtespace(), src.GetName(), actor.GetStatus().GetState())
	}
	var snap *ateapiv1.Snapshot
	if snaps := actor.GetStatus().GetSnapshots(); len(snaps) > 0 {
		snap = proto.Clone(snaps[len(snaps)-1]).(*ateapiv1.Snapshot)
	}
	tplUID := ""
	if tpl := f.templates[key{atespace: actor.GetActorTemplate().GetAtespace(), name: actor.GetActorTemplate().GetName()}]; tpl != nil {
		tplUID = tpl.GetMetadata().GetUid()
	}
	stored := proto.Clone(in).(*ateapiv1.Tag)
	now := timestamppb.New(f.now())
	stored.Metadata = &ateapiv1.ResourceMetadata{
		Atespace:   atespace,
		Name:       name,
		Uid:        f.nextUID("tag"),
		Version:    1,
		CreateTime: now,
		UpdateTime: now,
	}
	stored.Status = &ateapiv1.TagStatus{
		Snapshot:         snap,
		ActorTemplateUid: tplUID,
	}
	f.tags[tk] = stored
	return proto.Clone(stored).(*ateapiv1.Tag), nil
}

// GetTag returns the named Tag or substrate.ErrNotFound.
func (f *Fake) GetTag(_ context.Context, req *ateapiv1.GetTagRequest) (*ateapiv1.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetTag()
	tag, ok := f.tags[key{atespace: ref.GetAtespace(), name: ref.GetName()}]
	if !ok {
		return nil, fmt.Errorf("substrate GetTag %s/%s: %w", ref.GetAtespace(), ref.GetName(), substrate.ErrNotFound)
	}
	return proto.Clone(tag).(*ateapiv1.Tag), nil
}

// ListTags lists Tags filtered by Atespace (or all when empty).
func (f *Fake) ListTags(_ context.Context, req *ateapiv1.ListTagsRequest) (*ateapiv1.ListTagsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ateapiv1.Tag
	for k, tag := range f.tags {
		if req.GetAtespace() != "" && k.atespace != req.GetAtespace() {
			continue
		}
		out = append(out, proto.Clone(tag).(*ateapiv1.Tag))
	}
	slices.SortFunc(out, func(a, b *ateapiv1.Tag) int {
		if a.Metadata.Atespace != b.Metadata.Atespace {
			if a.Metadata.Atespace < b.Metadata.Atespace {
				return -1
			}
			return 1
		}
		if a.Metadata.Name < b.Metadata.Name {
			return -1
		}
		if a.Metadata.Name > b.Metadata.Name {
			return 1
		}
		return 0
	})
	return &ateapiv1.ListTagsResponse{Tags: out}, nil
}

// DeleteTag removes the named Tag or returns substrate.ErrNotFound.
func (f *Fake) DeleteTag(_ context.Context, req *ateapiv1.DeleteTagRequest) (*ateapiv1.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ref := req.GetTag()
	k := key{atespace: ref.GetAtespace(), name: ref.GetName()}
	tag, ok := f.tags[k]
	if !ok {
		return nil, fmt.Errorf("substrate DeleteTag %s/%s: %w", k.atespace, k.name, substrate.ErrNotFound)
	}
	delete(f.tags, k)
	return proto.Clone(tag).(*ateapiv1.Tag), nil
}

// Start simulates POST /maku/start over atenet-router. It is idempotent on identical runID
// and returns substrate.ErrAlreadyStarted on a conflicting runID.
func (f *Fake) Start(_ context.Context, atespace, actorName string, req wire.BootstrapRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key{atespace: atespace, name: actorName}
	a, ok := f.actors[k]
	if !ok {
		return fmt.Errorf("substrate router start %s/%s: %w", atespace, actorName, substrate.ErrNotFound)
	}
	if a.GetStatus().GetState() != ateapiv1.ActorState_ACTOR_STATE_RUNNING {
		return fmt.Errorf("substrate router start %s/%s: actor not running (state=%s)", atespace, actorName, a.GetStatus().GetState())
	}
	h := f.harness[k]
	if h == nil {
		h = &actorHarness{}
		f.harness[k] = h
	}
	if h.started {
		if h.bootstrap.RunID == req.RunID {
			return nil
		}
		return fmt.Errorf("substrate router start %s/%s: %w", atespace, actorName, substrate.ErrAlreadyStarted)
	}
	h.started = true
	h.bootstrap = req
	phase := wire.HarnessPhaseRunning
	if req.WaitInstallClose {
		phase = wire.HarnessPhaseInstalling
	}
	if h.status.Phase == "" || h.status.Phase == wire.HarnessPhaseIdle {
		h.status = wire.HarnessStatus{RunID: req.RunID, Phase: phase}
	}
	return nil
}

// Status simulates GET /maku/status over atenet-router.
func (f *Fake) Status(_ context.Context, atespace, actorName string) (wire.HarnessStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key{atespace: atespace, name: actorName}
	if _, ok := f.actors[k]; !ok {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status %s/%s: %w", atespace, actorName, substrate.ErrNotFound)
	}
	h := f.harness[k]
	if h == nil {
		return wire.HarnessStatus{Phase: wire.HarnessPhaseIdle}, nil
	}
	return h.status, nil
}

// BeginAgent simulates POST /maku/begin-agent over atenet-router.
func (f *Fake) BeginAgent(_ context.Context, atespace, actorName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key{atespace: atespace, name: actorName}
	if _, ok := f.actors[k]; !ok {
		return fmt.Errorf("substrate router begin-agent %s/%s: %w", atespace, actorName, substrate.ErrNotFound)
	}
	h := f.harness[k]
	if h == nil {
		h = &actorHarness{}
		f.harness[k] = h
	}
	h.begun = true
	if h.status.Phase == wire.HarnessPhaseInstallDone {
		h.status.Phase = wire.HarnessPhaseRunning
	}
	return nil
}

// Stop simulates POST /maku/stop over atenet-router.
func (f *Fake) Stop(_ context.Context, atespace, actorName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key{atespace: atespace, name: actorName}
	if _, ok := f.actors[k]; !ok {
		return fmt.Errorf("substrate router stop %s/%s: %w", atespace, actorName, substrate.ErrNotFound)
	}
	h := f.harness[k]
	if h == nil {
		h = &actorHarness{}
		f.harness[k] = h
	}
	h.stopped = true
	return nil
}
