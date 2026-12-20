// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrate/substratetest"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
)

func seedActorAndTag(t *testing.T, sf *substratetest.Fake, cfg Config, atespace, actorName, tagName string) {
	t.Helper()
	ar := run(actorName)
	if atespace == "maku-internal" {
		ar.Spec.DataClass = "internal"
		ar.Spec.Model = "tier-standard"
	}
	tplName, tpl, err := BuildActorTemplate(cfg, ar)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sf.CreateActorTemplate(t.Context(), &ateapiv1.CreateActorTemplateRequest{ActorTemplate: tpl})
	if err != nil && !errors.Is(err, substrate.ErrAlreadyExists) {
		t.Fatal(err)
	}
	_, err = sf.CreateActor(t.Context(), &ateapiv1.CreateActorRequest{
		Actor: &ateapiv1.Actor{
			Metadata:      &ateapiv1.ResourceMetadata{Atespace: atespace, Name: actorName},
			ActorTemplate: &ateapiv1.ObjectRef{Atespace: atespace, Name: tplName},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if tagName != "" {
		_, err = sf.CreateTag(t.Context(), &ateapiv1.CreateTagRequest{
			Tag: &ateapiv1.Tag{
				Metadata:    &ateapiv1.ResourceMetadata{Atespace: atespace, Name: tagName},
				Scope:       ateapiv1.TagScope_TAG_SCOPE_ATESPACE,
				SourceActor: &ateapiv1.ObjectRef{Atespace: atespace, Name: actorName},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestOrphanGCSweepActorsAndTags(t *testing.T) {
	cfg := substrateTestConfig(t)
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	sf := substratetest.NewFake()
	sf.Now = func() time.Time { return clock }

	// Seed actors at T=0:
	// 1. run-liveaaaa: live AgentRun -> must survive.
	// 2. run-termaaaa: terminal AgentRun -> must be deleted after grace.
	// 3. run-orphanaa: no AgentRun -> must be deleted after grace.
	seedActorAndTag(t, sf, cfg, "maku-public", "run-liveaaaa", "tag-liveaaaa")
	seedActorAndTag(t, sf, cfg, "maku-public", "run-termaaaa", "tag-termaaaa")
	seedActorAndTag(t, sf, cfg, "maku-public", "run-orphanaa", "tag-orphanaa")
	// 4. Tag with ReleaseTagAnnotation == "true" on an existing run.
	seedActorAndTag(t, sf, cfg, "maku-internal", "run-reltaaaa", "tag-reltaaaa")

	// Advance 30s and create a fresh orphan within the 2-min grace window.
	clock = clock.Add(30 * time.Second)
	seedActorAndTag(t, sf, cfg, "maku-public", "run-youngaaa", "")

	// Advance to T=3m (old actors past 2-min grace; young actor only 2m30s? Wait: 30s + 1m30s = 2m, so advance 1m40s -> old=2m10s, young=1m40s).
	clock = time.Date(2026, 12, 20, 12, 2, 10, 0, time.UTC)

	liveRun := run("run-liveaaaa")
	liveRun.Status.Phase = "Running"
	termRun := run("run-termaaaa")
	termRun.Status.Phase = "Succeeded"
	relRun := run("run-reltaaaa", func(r *v1alpha1.AgentRun) {
		r.Spec.DataClass = "internal"
		r.Annotations = map[string]string{runwatch.ReleaseTagAnnotation: "true"}
	})
	relRun.Status.Phase = "Succeeded"

	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = v1alpha1.AddToScheme(s)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(liveRun, termRun, relRun).Build()
	m, err := metrics.NewSubstrate(nil)
	if err != nil {
		t.Fatal(err)
	}

	gc := &OrphanGC{
		Client:  c,
		Control: sf,
		Cfg:     cfg,
		Now:     func() time.Time { return clock },
		Log:     slog.New(slog.DiscardHandler),
		Metrics: m,
	}
	if !gc.NeedLeaderElection() {
		t.Fatal("OrphanGC must require leader election")
	}

	if err := gc.Sweep(t.Context()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	assertActor := func(atespace, name string, wantExists bool) {
		t.Helper()
		_, err := sf.GetActor(t.Context(), &ateapiv1.GetActorRequest{Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: name}})
		if wantExists && err != nil {
			t.Errorf("actor %s/%s: expected to exist, got %v", atespace, name, err)
		}
		if !wantExists && !errors.Is(err, substrate.ErrNotFound) {
			t.Errorf("actor %s/%s: expected deleted, got %v", atespace, name, err)
		}
	}
	assertTag := func(atespace, name string, wantExists bool) {
		t.Helper()
		_, err := sf.GetTag(t.Context(), &ateapiv1.GetTagRequest{Tag: &ateapiv1.ObjectRef{Atespace: atespace, Name: name}})
		if wantExists && err != nil {
			t.Errorf("tag %s/%s: expected to exist, got %v", atespace, name, err)
		}
		if !wantExists && !errors.Is(err, substrate.ErrNotFound) {
			t.Errorf("tag %s/%s: expected deleted, got %v", atespace, name, err)
		}
	}

	assertActor("maku-public", "run-liveaaaa", true)
	assertActor("maku-public", "run-youngaaa", true) // within 2-min grace
	assertActor("maku-public", "run-termaaaa", false)
	assertActor("maku-public", "run-orphanaa", false)
	assertActor("maku-internal", "run-reltaaaa", false)

	assertTag("maku-public", "tag-liveaaaa", true)
	assertTag("maku-public", "tag-termaaaa", true)    // AgentRun exists, not released, within TTL
	assertTag("maku-public", "tag-orphanaa", false)   // AgentRun missing
	assertTag("maku-internal", "tag-reltaaaa", false) // ReleaseTagAnnotation == true

	// Advance past TagTTL (168h + 1m): remaining tags must expire and be deleted.
	clock = clock.Add(DefaultTagTTL + time.Minute)
	if err := gc.Sweep(t.Context()); err != nil {
		t.Fatalf("Sweep after TTL: %v", err)
	}
	assertTag("maku-public", "tag-liveaaaa", false)
	assertTag("maku-public", "tag-termaaaa", false)
}
