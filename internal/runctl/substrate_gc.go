// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
)

const (
	// DefaultOrphanGCEvery is the default periodic sweep interval for OrphanGC.
	DefaultOrphanGCEvery = 10 * time.Minute
	// DefaultOrphanGrace protects freshly created Actors from being treated as orphans
	// before their AgentRun status/cache catches up.
	DefaultOrphanGrace = 2 * time.Minute
)

// OrphanGC is a leader-only manager.Runnable that periodically sweeps orphaned Substrate
// Actors and expired/orphaned/released VOLUMES Tags across both Maku Atespaces.
type OrphanGC struct {
	Client  client.Reader
	Control SubstrateControl
	Cfg     Config
	Every   time.Duration
	Grace   time.Duration
	Now     func() time.Time
	Log     *slog.Logger
	Metrics *metrics.Substrate
}

// NeedLeaderElection returns true so only the elected leader sweeps Substrate resources.
func (g *OrphanGC) NeedLeaderElection() bool { return true }

// Start runs Sweep on every Every interval until ctx is cancelled.
func (g *OrphanGC) Start(ctx context.Context) error {
	every := g.Every
	if every <= 0 {
		every = DefaultOrphanGCEvery
	}
	for {
		if err := g.Sweep(ctx); err != nil && ctx.Err() == nil {
			g.log().Warn("substrate orphan GC sweep failed", "err", err)
		}
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
}

// Sweep executes one pass of orphan Actor and Tag garbage collection across public and internal
// Atespaces, updating rooms_substrate_active_tags.
func (g *OrphanGC) Sweep(ctx context.Context) error {
	var list v1alpha1.AgentRunList
	if err := g.Client.List(ctx, &list, client.InNamespace(g.Cfg.Namespace)); err != nil {
		return fmt.Errorf("orphan GC list agentruns: %w", err)
	}
	runsByName := make(map[string]*v1alpha1.AgentRun, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		runsByName[item.Name] = item
	}

	now := g.now()
	grace := g.Grace
	if grace <= 0 {
		grace = DefaultOrphanGrace
	}
	tagTTL := g.Cfg.Substrate.ParsedTagTTL()

	var errs []error
	for _, at := range []struct {
		class, name string
	}{
		{"public", g.Cfg.Substrate.Atespaces.Public.Name},
		{"internal", g.Cfg.Substrate.Atespaces.Internal.Name},
	} {
		if at.name == "" {
			continue
		}
		if err := g.sweepActors(ctx, at.class, at.name, runsByName, now, grace); err != nil {
			errs = append(errs, err)
		}
		if err := g.sweepTags(ctx, at.class, at.name, runsByName, now, tagTTL); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (g *OrphanGC) sweepActors(
	ctx context.Context,
	atespaceClass, atespace string,
	runsByName map[string]*v1alpha1.AgentRun,
	now time.Time,
	grace time.Duration,
) error {
	resp, err := g.Control.ListActors(ctx, &ateapiv1.ListActorsRequest{Atespace: atespace})
	if err != nil {
		return fmt.Errorf("orphan GC list actors %s: %w", atespace, err)
	}
	for _, a := range resp.GetActors() {
		name := a.GetMetadata().GetName()
		if !strings.HasPrefix(name, g.Cfg.NamePrefix) {
			continue
		}
		if ct := a.GetMetadata().GetCreateTime(); ct != nil && now.Sub(ct.AsTime()) < grace {
			continue
		}
		ar, exists := runsByName[name]
		if exists && !runwatch.Terminal(ar.Status.Phase) {
			continue
		}
		_, epErr := g.Control.DeleteActorEgressPolicy(ctx, &ateapiv1.DeleteActorEgressPolicyRequest{
			Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: name},
		})
		if g.Metrics != nil && epErr != nil && !errors.Is(epErr, substrate.ErrNotFound) {
			g.Metrics.ActorOp(ctx, atespaceClass, "egress_delete", substrateMetricResult(epErr))
		}
		_, delErr := g.Control.DeleteActor(ctx, &ateapiv1.DeleteActorRequest{
			Actor: &ateapiv1.ObjectRef{Atespace: atespace, Name: name},
		})
		if g.Metrics != nil {
			g.Metrics.ActorOp(ctx, atespaceClass, "delete", substrateMetricResult(delErr))
		}
		if delErr != nil && !errors.Is(delErr, substrate.ErrNotFound) {
			g.log().Warn("orphan GC delete actor failed", "atespace", atespace, "actor", name, "err", delErr)
			continue
		}
		g.log().Info("orphan GC deleted actor", "atespace", atespace, "actor", name, "runExists", exists)
	}
	return nil
}

func (g *OrphanGC) sweepTags(
	ctx context.Context,
	atespaceClass, atespace string,
	runsByName map[string]*v1alpha1.AgentRun,
	now time.Time,
	tagTTL time.Duration,
) error {
	resp, err := g.Control.ListTags(ctx, &ateapiv1.ListTagsRequest{Atespace: atespace})
	if err != nil {
		return fmt.Errorf("orphan GC list tags %s: %w", atespace, err)
	}
	var remaining int64
	for _, tag := range resp.GetTags() {
		name := tag.GetMetadata().GetName()
		runID, ok := strings.CutPrefix(name, "tag-")
		if !ok {
			continue
		}
		ar, exists := runsByName[g.Cfg.NamePrefix+runID]
		expired := false
		if ct := tag.GetMetadata().GetCreateTime(); ct != nil && now.Sub(ct.AsTime()) > tagTTL {
			expired = true
		}
		released := exists && ar.Annotations[runwatch.ReleaseTagAnnotation] == "true"
		if !expired && exists && !released {
			remaining++
			continue
		}
		_, delErr := g.Control.DeleteTag(ctx, &ateapiv1.DeleteTagRequest{
			Tag: &ateapiv1.ObjectRef{Atespace: atespace, Name: name},
		})
		if g.Metrics != nil {
			g.Metrics.ActorOp(ctx, atespaceClass, "tag_delete", substrateMetricResult(delErr))
		}
		if delErr != nil && !errors.Is(delErr, substrate.ErrNotFound) {
			g.log().Warn("orphan GC delete tag failed", "atespace", atespace, "tag", name, "err", delErr)
			remaining++
			continue
		}
		g.log().Info("orphan GC deleted tag", "atespace", atespace, "tag", name, "expired", expired, "released", released, "runExists", exists)
	}
	if g.Metrics != nil {
		g.Metrics.ActiveTags(ctx, atespaceClass, remaining)
	}
	return nil
}

func (g *OrphanGC) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *OrphanGC) log() *slog.Logger {
	if g.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return g.Log
}
