// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

func TestBuildActorTemplateDeterministicAndBounded(t *testing.T) {
	cfg := substrateTestConfig(t)

	r1 := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Spec.Repository = "acme/secret-repo"
		r.Spec.Task.Text = "TOP SECRET TASK PROMPT"
		r.Spec.Services = []v1alpha1.AgentRunService{"redis", "postgres"}
	})
	r2 := run("run-zzzzzzzz", func(r *v1alpha1.AgentRun) {
		r.Spec.Repository = "other/different-repo"
		r.Spec.Task.Text = "ANOTHER TASK PROMPT"
		r.Spec.Services = []v1alpha1.AgentRunService{"postgres", "redis"}
	})

	name1, tpl1, err := BuildActorTemplate(cfg, r1)
	if err != nil {
		t.Fatalf("BuildActorTemplate r1: %v", err)
	}
	name2, tpl2, err := BuildActorTemplate(cfg, r2)
	if err != nil {
		t.Fatalf("BuildActorTemplate r2: %v", err)
	}

	if name1 != name2 {
		t.Fatalf("template names differ across identical shape with different run/repo/service order: %q vs %q", name1, name2)
	}
	if !strings.HasPrefix(name1, "maku-opencode-small-") || len(name1) != len("maku-opencode-small-")+12 {
		t.Fatalf("unexpected template name format: %q", name1)
	}
	if !proto.Equal(tpl1, tpl2) {
		t.Fatalf("templates differ for identical shape")
	}

	// Verify zero runID, repository, or task text leaks into the template.
	raw, err := proto.Marshal(tpl1)
	if err != nil {
		t.Fatal(err)
	}
	blob := string(raw)
	for _, forbidden := range []string{"abcdefgh", "zzzzzzzz", "acme/secret-repo", "TOP SECRET", "sk-", "ghp_"} {
		if strings.Contains(blob, forbidden) {
			t.Errorf("template contains run-specific or sensitive string %q", forbidden)
		}
	}

	// Verify harness container properties.
	if len(tpl1.Containers) != 3 {
		t.Fatalf("containers = %d, want 3 (harness, postgres, redis)", len(tpl1.Containers))
	}
	h := tpl1.Containers[0]
	if h.Name != "harness" {
		t.Errorf("container[0].Name = %q, want harness", h.Name)
	}
	if h.WakeupProbe == nil || h.WakeupProbe.HttpGet.Path != "/maku/readyz" || h.WakeupProbe.HttpGet.Port != wire.SubstrateControlPort {
		t.Errorf("unexpected wakeup probe: %+v", h.WakeupProbe)
	}
	if h.SecurityContext == nil || h.SecurityContext.GetRunAsUser() != runUID || h.SecurityContext.GetRunAsGroup() != runUID {
		t.Errorf("unexpected securityContext: %+v", h.SecurityContext)
	}
	if tpl1.SnapshotConfig.GetPreferredFidelity() != ateapiv1.SnapshotFidelity_SNAPSHOT_FIDELITY_MEMORY ||
		tpl1.SnapshotConfig.GetGoldenSnapshotConfig().GetMode() != ateapiv1.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_ENABLED {
		t.Errorf("unexpected snapshotConfig: %+v", tpl1.SnapshotConfig)
	}
	// Verify volumes: workspace durableDir + egress-trust systemInfo trustBundle.
	if len(tpl1.Volumes) != 2 {
		t.Fatalf("volumes = %d, want 2", len(tpl1.Volumes))
	}
	if tpl1.Volumes[0].Name != "workspace" || tpl1.Volumes[0].DurableDir == nil {
		t.Errorf("volume[0] = %+v, want workspace durableDir", tpl1.Volumes[0])
	}
	tb := tpl1.Volumes[1].GetSystemInfo().GetDataSources()[0].GetTrustBundle()
	if tb == nil || len(tb.Names) != 2 || tb.Path != "trust-bundle.pem" {
		t.Errorf("volume[1] trustBundle = %+v", tb)
	}
	// Total resources = small harness (2000m, 4Gi) + postgres (1000m, 1Gi) + redis (1000m, 1Gi).
	if tpl1.Resources.Limits.CpuMillicores != 4000 || tpl1.Resources.Limits.MemoryBytes != 6<<30 {
		t.Errorf("total limits = %+v, want 4000m / 6Gi", tpl1.Resources.Limits)
	}
}

func TestBuildActorTemplateVariationsAndErrors(t *testing.T) {
	cfg := substrateTestConfig(t)
	cfg.Runtime.AllowedImages = []string{"ghcr.io/acme/maku-harness-"}

	baseName, _, err := BuildActorTemplate(cfg, run("run-abcdefgh"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("browser sidecar adds container and changes hash", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.Screenshots = &v1alpha1.AgentRunScreenshots{Enabled: true, MaxScreenshots: 10}
		})
		name, tpl, err := BuildActorTemplate(cfg, r)
		if err != nil {
			t.Fatal(err)
		}
		if name == baseName {
			t.Fatalf("expected different template name with browser enabled")
		}
		if len(tpl.Containers) != 2 || tpl.Containers[1].Name != "browser" {
			t.Fatalf("expected browser container, got %+v", tpl.Containers)
		}
	})

	t.Run("size change changes name and limits", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Size = "large" })
		name, tpl, err := BuildActorTemplate(cfg, r)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(name, "maku-opencode-large-") {
			t.Fatalf("name = %q", name)
		}
		if tpl.Resources.Limits.CpuMillicores != 8000 || tpl.Resources.Limits.MemoryBytes != 16<<30 {
			t.Fatalf("large limits = %+v", tpl.Resources.Limits)
		}
	})

	t.Run("allowed custom digest-pinned image succeeds", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.Image = "ghcr.io/acme/maku-harness-go@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		})
		name, tpl, err := BuildActorTemplate(cfg, r)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(name, "maku-openhands-small-") {
			t.Fatalf("custom spec.image should select openhands harness: %q", name)
		}
		if tpl.Containers[0].Image != r.Spec.Image {
			t.Fatalf("image = %q, want %q", tpl.Containers[0].Image, r.Spec.Image)
		}
	})

	t.Run("refuses unpinned harness image", func(t *testing.T) {
		bad := cfg
		bad.Images.Opencode = "ghcr.io/smana/maku-opencode:v0.16.0"
		if _, _, err := BuildActorTemplate(bad, run("run-abcdefgh")); err == nil || !strings.Contains(err.Error(), "@sha256") {
			t.Fatalf("expected digest error, got %v", err)
		}
	})

	t.Run("refuses unallowed custom spec.image", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Spec.Image = "ghcr.io/evil/custom@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		})
		if _, _, err := BuildActorTemplate(cfg, r); err == nil || !strings.Contains(err.Error(), "allowedImages") {
			t.Fatalf("expected allowedImages error, got %v", err)
		}
	})

	t.Run("internal dataClass selects internal atespace and workerSelector", func(t *testing.T) {
		r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.DataClass = "internal" })
		_, tpl, err := BuildActorTemplate(cfg, r)
		if err != nil {
			t.Fatal(err)
		}
		if tpl.Metadata.Atespace != "maku-internal" {
			t.Fatalf("atespace = %q, want maku-internal", tpl.Metadata.Atespace)
		}
		if tpl.WorkerSelector.MatchLabels["maku.ogenki.io/pool"] != "internal-microvm" {
			t.Fatalf("workerSelector = %+v", tpl.WorkerSelector)
		}
	})
}
