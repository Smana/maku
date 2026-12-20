// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	corev1 "k8s.io/api/core/v1"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

const (
	substrateTrustBundleDir  = "/run/ate/egress-trust-bundle"
	substrateTrustBundleFile = "trust-bundle.pem"
	substrateWakeupTimeout   = 60
)

var digestPinnedRE = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)

type substrateSize struct {
	cpuMillicores int64
	memoryBytes   int64
}

var substrateSizes = map[string]substrateSize{
	"small":  {cpuMillicores: 2000, memoryBytes: 4 << 30},
	"medium": {cpuMillicores: 4000, memoryBytes: 8 << 30},
	"large":  {cpuMillicores: 8000, memoryBytes: 16 << 30},
}

func isDigestPinned(img string) bool {
	return digestPinnedRE.MatchString(strings.TrimSpace(img))
}

func substrateSecurityContext() *ateapiv1.SecurityContext {
	uid := int32(runUID)
	return &ateapiv1.SecurityContext{
		RunAsUser:  &uid,
		RunAsGroup: &uid,
		Capabilities: &ateapiv1.Capabilities{
			Drop: []string{"ALL"},
		},
	}
}

func resourceLimits(rr corev1.ResourceRequirements, defaultCPU, defaultMem int64) *ateapiv1.Resources {
	cpu := defaultCPU
	if q, ok := rr.Limits[corev1.ResourceCPU]; ok && q.MilliValue() > 0 {
		cpu = q.MilliValue()
	}
	mem := defaultMem
	if q, ok := rr.Limits[corev1.ResourceMemory]; ok && q.Value() > 0 {
		mem = q.Value()
	}
	return &ateapiv1.Resources{
		CpuMillicores: cpu,
		MemoryBytes:   mem,
	}
}

// BuildActorTemplate constructs a deterministic, generic Substrate ActorTemplate for run.
// It never embeds credentials, task text, repository names, or runIDs so templates stay bounded
// and shareable across repositories via Substrate golden snapshots.
func BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (string, *ateapiv1.ActorTemplate, error) {
	atCfg, ok := cfg.Substrate.AtespaceFor(class(run))
	if !ok {
		return "", nil, fmt.Errorf("substrate template: unsupported dataClass %q", run.Spec.DataClass)
	}
	harness := cfg.harnessOf(run)
	sizeName := cmp.Or(run.Spec.Size, "small")
	sz, ok := substrateSizes[sizeName]
	if !ok {
		return "", nil, fmt.Errorf("substrate template: unsupported size %q", sizeName)
	}

	var harnessImage string
	switch {
	case run.Spec.Image != "":
		if harness == "opencode" {
			return "", nil, errors.New("substrate template: spec.image is not supported with spec.harness opencode")
		}
		if !slices.ContainsFunc(cfg.Runtime.AllowedImages, func(p string) bool { return p != "" && strings.HasPrefix(run.Spec.Image, p) }) {
			return "", nil, fmt.Errorf("substrate template: spec.image %q is under no runtime.allowedImages prefix", run.Spec.Image)
		}
		harnessImage = run.Spec.Image
	case harness == "opencode":
		if cfg.Images.Opencode == "" {
			return "", nil, errors.New("substrate template: spec.harness opencode requires images.opencode")
		}
		harnessImage = cfg.Images.Opencode
	default:
		harnessImage = cfg.Images.Harness
	}
	if !isDigestPinned(harnessImage) {
		return "", nil, fmt.Errorf("substrate template: harness image %q must be pinned by @sha256 digest", harnessImage)
	}

	harnessEnv := []*ateapiv1.EnvVar{
		{Name: "SUBSTRATE_MODE", Value: "1"},
		{Name: "HOME", Value: "/workspace"},
		{Name: "SSL_CERT_FILE", Value: wire.SubstrateTrustBundlePath},
		{Name: "REQUESTS_CA_BUNDLE", Value: wire.SubstrateTrustBundlePath},
		{Name: "NODE_EXTRA_CA_CERTS", Value: wire.SubstrateTrustBundlePath},
	}
	if harness == "opencode" {
		harnessEnv = append(harnessEnv, &ateapiv1.EnvVar{Name: "AGENT_HARNESS", Value: "opencode"})
	}

	harnessRes := &ateapiv1.Resources{
		CpuMillicores: sz.cpuMillicores,
		MemoryBytes:   sz.memoryBytes,
	}
	containers := []*ateapiv1.Container{
		{
			Name:  "harness",
			Image: harnessImage,
			Env:   harnessEnv,
			WakeupProbe: &ateapiv1.WakeupProbe{
				HttpGet: &ateapiv1.HttpGetAction{
					Path: "/maku/readyz",
					Port: wire.SubstrateControlPort,
				},
				TimeoutSeconds: substrateWakeupTimeout,
			},
			VolumeMounts: []*ateapiv1.VolumeMount{
				{Name: "workspace", MountPath: "/workspace"},
				{Name: "egress-trust", MountPath: substrateTrustBundleDir},
			},
			SecurityContext: substrateSecurityContext(),
			Resources:       &ateapiv1.ResourceRequirements{Limits: harnessRes},
		},
	}

	totalCPU := harnessRes.CpuMillicores
	totalMem := harnessRes.MemoryBytes

	if screenshotsOn(run) {
		if cfg.Images.Browser == "" {
			return "", nil, errors.New("substrate template: spec.screenshots requires images.browser")
		}
		if !isDigestPinned(cfg.Images.Browser) {
			return "", nil, fmt.Errorf("substrate template: browser image %q must be pinned by @sha256 digest", cfg.Images.Browser)
		}
		bRes := resourceLimits(cfg.Browser.Resources, 2000, 2<<30)
		containers = append(containers, &ateapiv1.Container{
			Name:            "browser",
			Image:           cfg.Images.Browser,
			SecurityContext: substrateSecurityContext(),
			Resources:       &ateapiv1.ResourceRequirements{Limits: bRes},
		})
		totalCPU += bRes.CpuMillicores
		totalMem += bRes.MemoryBytes
	}

	services := slices.Clone(run.Spec.Services)
	slices.Sort(services)
	services = slices.Compact(services)
	for _, svc := range services {
		switch svc {
		case "postgres":
			if cfg.Images.Postgres == "" {
				return "", nil, errors.New("substrate template: spec.services postgres requires images.postgres")
			}
			if !isDigestPinned(cfg.Images.Postgres) {
				return "", nil, fmt.Errorf("substrate template: postgres image %q must be pinned by @sha256 digest", cfg.Images.Postgres)
			}
			sRes := resourceLimits(cfg.Services.Resources, 1000, 1<<30)
			containers = append(containers, &ateapiv1.Container{
				Name:  "postgres",
				Image: cfg.Images.Postgres,
				Args:  []string{"-c", "listen_addresses=127.0.0.1", "-c", "fsync=off", "-c", "full_page_writes=off"},
				Env: []*ateapiv1.EnvVar{
					{Name: "POSTGRES_USER", Value: "maku"},
					{Name: "POSTGRES_DB", Value: "maku"},
					{Name: "POSTGRES_HOST_AUTH_METHOD", Value: "trust"},
					{Name: "PGDATA", Value: "/var/lib/postgresql/data/pgdata"},
				},
				SecurityContext: substrateSecurityContext(),
				Resources:       &ateapiv1.ResourceRequirements{Limits: sRes},
			})
			totalCPU += sRes.CpuMillicores
			totalMem += sRes.MemoryBytes
		case "redis":
			if cfg.Images.Redis == "" {
				return "", nil, errors.New("substrate template: spec.services redis requires images.redis")
			}
			if !isDigestPinned(cfg.Images.Redis) {
				return "", nil, fmt.Errorf("substrate template: redis image %q must be pinned by @sha256 digest", cfg.Images.Redis)
			}
			sRes := resourceLimits(cfg.Services.Resources, 1000, 1<<30)
			containers = append(containers, &ateapiv1.Container{
				Name:            "redis",
				Image:           cfg.Images.Redis,
				Args:            []string{"redis-server", "--bind", "127.0.0.1", "--protected-mode", "yes", "--save", "", "--appendonly", "no", "--dir", "/data"},
				SecurityContext: substrateSecurityContext(),
				Resources:       &ateapiv1.ResourceRequirements{Limits: sRes},
			})
			totalCPU += sRes.CpuMillicores
			totalMem += sRes.MemoryBytes
		default:
			return "", nil, fmt.Errorf("substrate template: unsupported service %q", svc)
		}
	}

	volumes := []*ateapiv1.Volume{
		{
			Name:       "workspace",
			DurableDir: &ateapiv1.DurableDirVolumeSource{},
		},
		{
			Name: "egress-trust",
			SystemInfo: &ateapiv1.SystemInfoVolumeSource{
				DataSources: []*ateapiv1.SystemInfoDataSource{
					{
						TrustBundle: &ateapiv1.TrustBundleDataSource{
							Names: []string{"egress-mitm.ate.dev", "system-roots.ate.dev"},
							Path:  substrateTrustBundleFile,
						},
					},
				},
			},
		},
	}

	tpl := &ateapiv1.ActorTemplate{
		WorkerSelector: &ateapiv1.Selector{
			MatchLabels: maps.Clone(atCfg.WorkerSelector),
		},
		Containers: containers,
		Volumes:    volumes,
		SnapshotConfig: &ateapiv1.SnapshotConfig{
			PreferredFidelity: ateapiv1.SnapshotFidelity_SNAPSHOT_FIDELITY_MEMORY,
			GoldenSnapshotConfig: &ateapiv1.GoldenSnapshotConfig{
				Mode: ateapiv1.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_ENABLED,
			},
		},
		Resources: &ateapiv1.ResourceRequirements{
			Limits: &ateapiv1.Resources{
				CpuMillicores: totalCPU,
				MemoryBytes:   totalMem,
			},
		},
	}

	// Deterministic hash over the canonical serialized spec (before Metadata is stamped).
	canonical, err := proto.MarshalOptions{Deterministic: true}.Marshal(tpl)
	if err != nil {
		return "", nil, fmt.Errorf("substrate template: marshal canonical spec: %w", err)
	}
	sum := sha256.Sum256(canonical)
	name := fmt.Sprintf("maku-%s-%s-%s", harness, sizeName, hex.EncodeToString(sum[:])[:12])
	tpl.Metadata = &ateapiv1.ResourceMetadata{
		Atespace: atCfg.Name,
		Name:     name,
	}
	if got := path.Join(substrateTrustBundleDir, substrateTrustBundleFile); got != wire.SubstrateTrustBundlePath {
		return "", nil, fmt.Errorf("substrate template: trust bundle path mismatch %q != %q", got, wire.SubstrateTrustBundlePath)
	}
	return name, tpl, nil
}
