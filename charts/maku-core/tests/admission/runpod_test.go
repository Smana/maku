// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	nodev1 "k8s.io/api/node/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/runctl"
)

const (
	controllerUser  = "system:serviceaccount:" + release + ":run-controller"
	proxyUser       = "system:serviceaccount:" + release + ":egress-proxy"
	egressKey       = "maku.ogenki.io/egress"
	installKey      = "maku.ogenki.io/egress-install"
	installUntilKey = "maku.ogenki.io/egress-install-until"
	closedKey       = "maku.ogenki.io/egress-install-closed"
	lessonsKey      = "agents.ogenki.io/lessons"
)

// podEnv is an API server enforcing the chart's run-pod policy, with an admin, the run-controller and
// the egress proxy.
type podEnv struct {
	admin, ctl, proxy client.Client
}

func startPodEnv(t *testing.T, sets ...string) podEnv {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS unset: run `task test`, which sets it")
	}
	policy := render(t, "templates/run-pod-policy.yaml", 2, sets...)
	ctrl.SetLogger(logr.Discard())
	e := &envtest.Environment{CRDDirectoryPaths: []string{filepath.Join("..", "..", "..", "agent-factory-crds", "files")}, ErrorIfCRDPathMissing: true}
	cfg, err := e.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Stop() })
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	admin, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	// system:masters passes RBAC, never admission: the policy alone decides.
	u, err := e.AddUser(envtest.User{Name: controllerUser, Groups: []string{"system:masters"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl, err := client.New(u.Config(), client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	pu, err := e.AddUser(envtest.User{Name: proxyUser, Groups: []string{"system:masters"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := client.New(pu.Config(), client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, o := range []client.Object{
		// Pod Security comes before the policy in the admission chain: TestRunPodPolicyUnderPodSecurity
		// labels the namespace once the policy's own refusals are proven.
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: runsNS}},
		&nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "gvisor"}, Handler: "runsc"},
		&nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "runc"}, Handler: "runc"},
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS}},
	} {
		if err := admin.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range policy {
		if err := admin.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	pe := podEnv{admin: admin, ctl: ctl, proxy: proxy}
	pe.waitEnforced(t)
	return pe
}

// waitEnforced returns once the API server enforces the policy: an admin's pod is refused.
func (pe podEnv) waitEnforced(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		err := pe.admin.Create(t.Context(), runPod(t, true, false), client.DryRunAll)
		if deniedByPolicy(err) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run-pod policy was not enforced within 30 s (last: %v)", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// runPod is the run-controller's own pod for a run, as runctl builds it, under the chart's images.
func runPod(t *testing.T, room, sandboxed bool) *corev1.Pod {
	t.Helper()
	c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", ModelSecret: "agent-model", GitSecret: "agent-git",
		Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
			Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
		Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest}}
	if sandboxed {
		c.RuntimeClassName = "gvisor"
	} else {
		c.AllowUnsandboxed = true
	}
	r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
		Spec: v1alpha1.AgentRunSpec{Role: "implementer", Repository: "o/r", BaseRef: "main", Principal: "human:a",
			DataClass: "public", Task: v1alpha1.AgentRunTask{Text: "fix it"}, Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
	if room {
		r.Spec.RoomRef = "roomroom"
		c.RoomToolsURL = "http://room-broker." + release + ".svc.cluster.local:8090/mcp"
	}
	m := runctl.Model{BaseURL: "https://api.anthropic.com/v1", Name: "claude", Host: "api.anthropic.com", Port: 443}
	return runctl.Pod(r, c, m, "abcdefgh")
}

// probePod is the network preflight's pod in kubernetes mode, from the run-controller's image.
func probePod(t *testing.T, sandboxed bool) *corev1.Pod {
	t.Helper()
	c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", NetworkPolicy: runctl.NetworkPolicyKubernetes,
		Broker:      runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release},
		EgressProxy: runctl.EgressProxy{URL: "http://egress-proxy." + release + ".svc.cluster.local:3128"},
		Images:      runctl.Images{Probe: "ghcr.io/smana/maku-run-controller:" + digest}}
	if sandboxed {
		c.RuntimeClassName = "gvisor"
	}
	return runctl.ProbePod(c, "abcdefgh")
}

func TestRunPodPolicy(t *testing.T) {
	pe := startPodEnv(t)
	ctx := t.Context()
	yes, no := true, false
	sc := func(p *corev1.Pod) *corev1.SecurityContext { return p.Spec.Containers[0].SecurityContext }

	for _, room := range []bool{true, false} {
		if err := pe.ctl.Create(ctx, runPod(t, room, true), client.DryRunAll); err != nil {
			t.Fatalf("the run-controller's own pod (room %v) is refused: %v", room, err)
		}
	}
	// The network preflight's probe pod (kubernetes mode) is a run-controller pod like any other.
	if err := pe.ctl.Create(ctx, probePod(t, true), client.DryRunAll); err != nil {
		t.Fatalf("the preflight's probe pod is refused: %v", err)
	}

	for _, tc := range []struct {
		name, want string
		as         client.Client
		mut        func(*corev1.Pod)
	}{
		{"no runtimeClassName", `RuntimeClass "gvisor"`, nil, func(p *corev1.Pod) { p.Spec.RuntimeClassName = nil }},
		{"another runtimeClassName", `RuntimeClass "gvisor"`, nil, func(p *corev1.Pod) { p.Spec.RuntimeClassName = new("runc") }},
		{"the token automounted", "automountServiceAccountToken", nil, func(p *corev1.Pod) { p.Spec.AutomountServiceAccountToken = nil }},
		{"hostNetwork", "no host namespace", nil, func(p *corev1.Pod) { p.Spec.HostNetwork = true }},
		{"hostPID", "no host namespace", nil, func(p *corev1.Pod) { p.Spec.HostPID = true }},
		{"hostIPC", "no host namespace", nil, func(p *corev1.Pod) { p.Spec.HostIPC = true }},
		{"shareProcessNamespace", "shareProcessNamespace", nil, func(p *corev1.Pod) { p.Spec.ShareProcessNamespace = &yes }},
		{"a hostPath volume", "no hostPath", nil, func(p *corev1.Pod) {
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "host", VolumeSource: corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{Path: "/"}}})
		}},
		{"a persistentVolumeClaim volume", "no persistentVolumeClaim", nil, func(p *corev1.Pod) {
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "pvc", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "x"}}})
		}},
		{"a privileged container", "never privileged", nil, func(p *corev1.Pod) {
			sc(p).Privileged, sc(p).AllowPrivilegeEscalation = &yes, &yes
		}},
		{"allowPrivilegeEscalation unset", "allowPrivilegeEscalation: false", nil, func(p *corev1.Pod) { sc(p).AllowPrivilegeEscalation = nil }},
		{"capabilities not dropped", "drops ALL capabilities", nil, func(p *corev1.Pod) { sc(p).Capabilities = &corev1.Capabilities{} }},
		{"a capability added", "drops ALL capabilities", nil, func(p *corev1.Pod) { sc(p).Capabilities.Add = []corev1.Capability{"NET_RAW"} }},
		{"readOnlyRootFilesystem unset", "readOnlyRootFilesystem: true", nil, func(p *corev1.Pod) { sc(p).ReadOnlyRootFilesystem = nil }},
		{"no runAsNonRoot", "runAsNonRoot: true", nil, func(p *corev1.Pod) {
			p.Spec.SecurityContext.RunAsNonRoot = nil
			for i := range p.Spec.Containers {
				p.Spec.Containers[i].SecurityContext.RunAsNonRoot = nil
			}
			for i := range p.Spec.InitContainers {
				p.Spec.InitContainers[i].SecurityContext.RunAsNonRoot = nil
			}
		}},
		{"runAsNonRoot false on a container", "runAsNonRoot: true", nil, func(p *corev1.Pod) { sc(p).RunAsNonRoot = &no }},
		{"no seccomp profile", "seccomp profile", nil, func(p *corev1.Pod) {
			p.Spec.SecurityContext.SeccompProfile = nil
			sc(p).SeccompProfile = nil
		}},
		{"an Unconfined seccomp profile", "seccomp profile", nil, func(p *corev1.Pod) {
			sc(p).SeccompProfile = &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeUnconfined}
		}},
		{"an init container without limits.cpu", "limits.cpu", nil, func(p *corev1.Pod) {
			delete(p.Spec.InitContainers[0].Resources.Limits, corev1.ResourceCPU)
			delete(p.Spec.InitContainers[0].Resources.Requests, corev1.ResourceCPU)
		}},
		{"a container without limits.memory", "limits.memory", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Resources.Limits = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")}
			delete(p.Spec.Containers[0].Resources.Requests, corev1.ResourceMemory)
		}},
		{"an image outside the allow-list", "images come from", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "docker.io/library/busybox:" + digest
		}},
		{"a look-alike repository", "images come from", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness-evil:" + digest
		}},
		{"an allow-listed repository without a digest", "pinned by digest", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness:v0.0.0"
		}},
		{"a short sha256 digest", "pinned by digest", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness:v0.0.0@sha256:0000"
		}},
		{"a non-hex sha256 digest", "pinned by digest", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness:v0.0.0@sha256:" + strings.Repeat("g", 64)
		}},
		{"a digest with trailing characters", "pinned by digest", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness:" + digest + ":latest"
		}},
		{"a digest with an extra @", "pinned by digest", nil, func(p *corev1.Pod) {
			p.Spec.Containers[0].Image = "ghcr.io/smana/maku-harness@sha256:0000@sha256:" + strings.Repeat("0", 64)
		}},
		{"a disallowed projected SA token audience in secret mode", "projected ServiceAccount tokens", nil, func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: "https://kubernetes.default.svc", ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}},
		{"an empty projected SA token audience in secret mode", "projected ServiceAccount tokens", nil, func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: "", ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}},
		{"a gateway token audience in secret mode", "projected ServiceAccount tokens", nil, func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: "maku-gateway.public.tier-light", ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}},
		{"a pod created by another user", "only the run-controller", pe.admin, func(*corev1.Pod) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := runPod(t, true, true)
			tc.mut(p)
			as := tc.as
			if as == nil {
				as = pe.ctl
			}
			err := as.Create(ctx, p, client.DryRunAll)
			if !deniedByPolicy(err) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want the policy's refusal naming %q, got %v", tc.want, err)
			}
		})
	}

	// A real pod: its egress annotation is fixed at create, and no ephemeral container is added.
	p := runPod(t, true, true)
	p.Annotations[egressKey] = "github.com:443"
	p.Annotations[installKey] = "release-assets.githubusercontent.com:443"
	p.Annotations[installUntilKey] = "2026-11-26T12:15:00Z"
	p.Annotations[lessonsKey] = "L-12,L-15"
	if err := pe.ctl.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	mergePatch := func(as client.Client, body map[string]any) error {
		b, _ := json.Marshal(body)
		return as.Patch(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: runsNS}}, client.RawPatch(types.MergePatchType, b))
	}
	t.Run("an unrelated label change", func(t *testing.T) {
		if err := mergePatch(pe.admin, map[string]any{"metadata": map[string]any{"labels": map[string]any{"example.com/x": "y"}}}); err != nil {
			t.Fatalf("refused: %v", err)
		}
	})
	t.Run("an UPDATE that changes the egress annotation", func(t *testing.T) {
		err := mergePatch(pe.ctl, map[string]any{"metadata": map[string]any{"annotations": map[string]any{egressKey: "example.com:443"}}})
		if !deniedByPolicy(err) || !strings.Contains(err.Error(), "never changes") {
			t.Fatalf("want the policy's refusal, got %v", err)
		}
	})
	t.Run("an UPDATE that drops the egress annotation", func(t *testing.T) {
		err := mergePatch(pe.admin, map[string]any{"metadata": map[string]any{"annotations": map[string]any{egressKey: nil}}})
		if !deniedByPolicy(err) || !strings.Contains(err.Error(), "never changes") {
			t.Fatalf("want the policy's refusal, got %v", err)
		}
	})
	annotate := func(as client.Client, k string, v any) error {
		return mergePatch(as, map[string]any{"metadata": map[string]any{"annotations": map[string]any{k: v}}})
	}
	refused := func(t *testing.T, err error, want string) {
		t.Helper()
		if !deniedByPolicy(err) || !strings.Contains(err.Error(), want) {
			t.Fatalf("want the policy's refusal naming %q, got %v", want, err)
		}
	}
	t.Run("the install set and its deadline never change", func(t *testing.T) {
		refused(t, annotate(pe.ctl, installKey, "example.com:443"), "never change")
		refused(t, annotate(pe.admin, installUntilKey, "2030-01-01T00:00:00Z"), "never change")
		refused(t, annotate(pe.admin, installKey, nil), "never change")
	})
	t.Run("the lessons annotation never changes after create", func(t *testing.T) {
		refused(t, annotate(pe.ctl, lessonsKey, "L-99"), "never changes")
		refused(t, annotate(pe.admin, lessonsKey, "L-99"), "never changes")
		refused(t, annotate(pe.admin, lessonsKey, nil), "never changes")
		noLessons := runPod(t, true, true)
		noLessons.Name = "run-nolesson"
		if err := pe.ctl.Create(ctx, noLessons); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": map[string]any{lessonsKey: "L-12"}}})
		err := pe.admin.Patch(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: noLessons.Name, Namespace: runsNS}}, client.RawPatch(types.MergePatchType, b))
		refused(t, err, "never changes")
	})
	t.Run("the egress proxy changes nothing but the closed annotation", func(t *testing.T) {
		refused(t, annotate(pe.proxy, "example.com/x", "y"), "nothing else")
		refused(t, mergePatch(pe.proxy, map[string]any{"metadata": map[string]any{"labels": map[string]any{"example.com/proxy": "set"}}}), "nothing else")
		refused(t, mergePatch(pe.proxy, map[string]any{"metadata": map[string]any{"finalizers": []string{"example.com/hold"}}}), "nothing else")
		refused(t, mergePatch(pe.proxy, map[string]any{"metadata": map[string]any{"annotations": map[string]any{closedKey: "true", "example.com/x": "y"}}}), "nothing else")
	})
	t.Run("only true closes", func(t *testing.T) {
		refused(t, annotate(pe.proxy, closedKey, "false"), "never reopens")
	})
	t.Run("the egress proxy closes the set, under the pod's UID", func(t *testing.T) {
		got := &corev1.Pod{}
		if err := pe.admin.Get(ctx, client.ObjectKeyFromObject(p), got); err != nil {
			t.Fatal(err)
		}
		err := mergePatch(pe.proxy, map[string]any{"metadata": map[string]any{"uid": "not-the-pod", "annotations": map[string]any{closedKey: "true"}}})
		if err == nil || deniedByPolicy(err) {
			t.Fatalf("another UID is the API server's conflict, before the policy: %v", err)
		}
		if err := mergePatch(pe.proxy, map[string]any{"metadata": map[string]any{"uid": string(got.UID), "annotations": map[string]any{closedKey: "true"}}}); err != nil {
			t.Fatalf("refused: %v", err)
		}
		if err := annotate(pe.proxy, closedKey, "true"); err != nil {
			t.Fatalf("closing twice: %v", err)
		}
	})
	t.Run("a closed set never reopens", func(t *testing.T) {
		refused(t, annotate(pe.admin, closedKey, nil), "never reopens")
		refused(t, annotate(pe.proxy, closedKey, nil), "never reopens")
		refused(t, annotate(pe.admin, closedKey, "false"), "never reopens")
	})
	t.Run("a pods/ephemeralcontainers update", func(t *testing.T) {
		got := &corev1.Pod{}
		if err := pe.admin.Get(ctx, client.ObjectKeyFromObject(p), got); err != nil {
			t.Fatal(err)
		}
		got.Spec.EphemeralContainers = []corev1.EphemeralContainer{{EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name: "debug", Image: "ghcr.io/smana/maku-harness:" + digest}}}
		err := pe.admin.SubResource("ephemeralcontainers").Update(ctx, got)
		if !deniedByPolicy(err) || !strings.Contains(err.Error(), "no kubectl debug") {
			t.Fatalf("want the policy's refusal, got %v", err)
		}
	})
}

// The chart labels the runs namespace Pod Security restricted (templates/agents-namespace.yaml): the
// run-controller's pods pass it, and it refuses what the policy does not hold, such as a hostPort.
func TestRunPodPolicyUnderPodSecurity(t *testing.T) {
	pe := startPodEnv(t)
	ctx := t.Context()
	ns := &corev1.Namespace{}
	if err := pe.admin.Get(ctx, client.ObjectKey{Name: runsNS}, ns); err != nil {
		t.Fatal(err)
	}
	ns.Labels["pod-security.kubernetes.io/enforce"] = "restricted"
	if err := pe.admin.Update(ctx, ns); err != nil {
		t.Fatal(err)
	}
	for _, room := range []bool{true, false} {
		for _, sandboxed := range []bool{true, false} {
			if err := pe.ctl.Create(ctx, runPod(t, room, sandboxed), client.DryRunAll); err != nil && !strings.Contains(err.Error(), "RuntimeClass") {
				t.Fatalf("the run-controller's pod (room %v, sandboxed %v) fails Pod Security restricted: %v", room, sandboxed, err)
			}
		}
	}
	if err := pe.ctl.Create(ctx, probePod(t, true), client.DryRunAll); err != nil {
		t.Fatalf("the preflight's probe pod fails Pod Security restricted: %v", err)
	}
	p := runPod(t, true, true)
	p.Spec.Containers[0].Ports = []corev1.ContainerPort{{ContainerPort: 8000, HostPort: 8000}}
	if err := pe.ctl.Create(ctx, p, client.DryRunAll); err == nil || !strings.Contains(err.Error(), "violates PodSecurity") || !strings.Contains(err.Error(), "hostPort") {
		t.Fatalf("a hostPort must be refused by Pod Security restricted, got %v", err)
	}
}

// With sandbox.unsafeAllowRunc the policy renders no RuntimeClass rule: the demo's pod passes.
func TestRunPodPolicyUnsafeAllowRunc(t *testing.T) {
	pe := startPodEnv(t, "sandbox.unsafeAllowRunc=true", "sandbox.runtimeClassName=", "runController.createRuntimeClass=false")
	if err := pe.ctl.Create(t.Context(), runPod(t, true, false), client.DryRunAll); err != nil {
		t.Fatalf("an unsandboxed run pod under unsafeAllowRunc is refused: %v", err)
	}
}

// gatewayRunPod is the run-controller's pod in model.mode gateway: the run's own tokens for the
// gateway's aliases, and no model Secret.
func gatewayRunPod(t *testing.T) *corev1.Pod {
	t.Helper()
	c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", GitSecret: "agent-git", RuntimeClassName: "gvisor",
		Model: runctl.ModelConfig{Mode: runctl.ModelModeGateway, Gateway: runctl.Gateway{URL: "http://model-gateway." + release + ".svc.cluster.local",
			Ports: runctl.GatewayPorts{Public: 8080, Internal: 8081}, AudiencePrefix: "maku-gateway"}},
		Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
			Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
		RoomToolsURL: "http://room-broker." + release + ".svc.cluster.local:8090/mcp",
		Images:       runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest}}
	r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
		Spec: v1alpha1.AgentRunSpec{Role: "implementer", Repository: "o/r", BaseRef: "main", Principal: "human:a", Model: "tier-light",
			DataClass: "public", RoomRef: "roomroom", Task: v1alpha1.AgentRunTask{Text: "fix it"}, Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small",
			Loop: v1alpha1.AgentRunLoop{JudgeModel: "tier-light"}}}
	return runctl.Pod(r, c, c.GatewayModel(r), "abcdefgh")
}

// v4 step 4 (GW3): in model.mode gateway a run holds tokens for the broker, its room tools and the
// gateway's aliases only, and never the model Secret.
func TestRunPodPolicyGatewayTokens(t *testing.T) {
	pe := startPodEnv(t, "runController.model.mode=gateway", "runController.model.gateway.aliases.public={tier-light}")
	ctx := t.Context()
	if err := pe.ctl.Create(ctx, gatewayRunPod(t), client.DryRunAll); err != nil {
		t.Fatalf("the run-controller's gateway-mode pod is refused: %v", err)
	}
	token := func(aud string) func(*corev1.Pod) {
		return func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: aud, ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}
	}
	for _, tc := range []struct {
		name, want string
		mut        func(*corev1.Pod)
	}{
		{"the apiserver's audience", "projected ServiceAccount tokens", token("https://kubernetes.default.svc")},
		{"no audience (the apiserver's)", "projected ServiceAccount tokens", token("")},
		{"another prefix", "projected ServiceAccount tokens", token("maku-gatewayx.public.tier-light")},
		// The broker's client listener and the preflight's audience are not a run's.
		{"the planner's audience", "projected ServiceAccount tokens", token("maku-gateway.client.planner")},
		{"the preflight's audience", "projected ServiceAccount tokens", token("maku-gateway.preflight")},
		{"the model Secret", "never reads the model Secret agent-model", func(p *corev1.Pod) {
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "model", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "agent-model"}}})
		}},
		{"the model Secret, projected", "never reads the model Secret agent-model", func(p *corev1.Pod) {
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "model", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "agent-model"}}}}}}})
		}},
		{"the model Secret, in a harness env var", "never reads the model Secret agent-model", func(p *corev1.Pod) {
			p.Spec.Containers[0].Env = append(p.Spec.Containers[0].Env, corev1.EnvVar{Name: "K", ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "agent-model"}, Key: "api_key"}}})
		}},
		{"the model Secret, in an init container's envFrom", "never reads the model Secret agent-model", func(p *corev1.Pod) {
			p.Spec.InitContainers[0].EnvFrom = append(p.Spec.InitContainers[0].EnvFrom, corev1.EnvFromSource{
				SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "agent-model"}}})
		}},
	} {
		p := gatewayRunPod(t)
		tc.mut(p)
		if err := pe.ctl.Create(ctx, p, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want a denial naming %q", tc.name, err, tc.want)
		}
	}
	allowed := gatewayRunPod(t)
	token("maku-gateway.public.tier-light")(allowed)
	if err := pe.ctl.Create(ctx, allowed, client.DryRunAll); err != nil {
		t.Errorf("a maku-gateway.public.tier-light token is refused: %v", err)
	}
	// secret mode (the default) keeps today's policy: the same pod with the model Secret passes there.
	if err := startPodEnv(t).ctl.Create(ctx, runPod(t, true, true), client.DryRunAll); err != nil {
		t.Fatalf("secret mode: %v", err)
	}
}

func TestRunPodPolicyOpenCode(t *testing.T) {
	ctx := t.Context()
	opencodeImage := "ghcr.io/smana/maku-opencode:" + digest
	ocPod := func() *corev1.Pod {
		c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", ModelSecret: "agent-model", GitSecret: "agent-git",
			RuntimeClassName: "gvisor",
			Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
				Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
			Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest, Opencode: opencodeImage}}
		r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
			Spec: v1alpha1.AgentRunSpec{Role: "implementer", Repository: "o/r", BaseRef: "main", Principal: "human:a",
				DataClass: "public", RoomRef: "roomroom", Harness: "opencode", Task: v1alpha1.AgentRunTask{Text: "fix it"},
				Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
		m := runctl.Model{BaseURL: "https://api.anthropic.com/v1", Name: "claude", Host: "api.anthropic.com", Port: 443}
		return runctl.Pod(r, c, m, "abcdefgh")
	}

	// Without runController.images.opencode.tag, maku-opencode is not in the allow-list.
	peDefault := startPodEnv(t)
	if err := peDefault.ctl.Create(ctx, ocPod(), client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "images come from") {
		t.Fatalf("default policy must refuse maku-opencode, got %v", err)
	}

	// With runController.images.opencode.tag set, maku-opencode by digest is admitted; bare tag and other repos are refused.
	pe := startPodEnv(t, "runController.images.opencode.tag="+digest)
	if err := pe.ctl.Create(ctx, ocPod(), client.DryRunAll); err != nil {
		t.Fatalf("opencode pod by digest is refused: %v", err)
	}
	bare := ocPod()
	bare.Spec.Containers[0].Image = "ghcr.io/smana/maku-opencode:v0.0.0"
	if err := pe.ctl.Create(ctx, bare, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "pinned by digest") {
		t.Fatalf("opencode bare tag must be refused, got %v", err)
	}
	other := ocPod()
	other.Spec.Containers[0].Image = "ghcr.io/smana/maku-opencode-evil:" + digest
	if err := pe.ctl.Create(ctx, other, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "images come from") {
		t.Fatalf("look-alike opencode repo must be refused, got %v", err)
	}
}

// TestRunPodPolicyBrowser: the opt-in browser sidecar (v5 Q16) is admitted on implementer and tester
// pods only, from the chart's browser repository, holding only its own /tmp and cache, and no env
// from a source.
func TestRunPodPolicyBrowser(t *testing.T) {
	ctx := t.Context()
	browserImage := "ghcr.io/smana/maku-browser:" + digest
	always := corev1.ContainerRestartPolicyAlways
	withBrowser := func(role string, mut func(*corev1.Container, *corev1.Pod)) *corev1.Pod {
		p := runPod(t, true, true)
		p.Labels[runctl.LabelRole] = role
		sc := p.Spec.InitContainers[0].SecurityContext.DeepCopy()
		b := corev1.Container{Name: "browser", Image: browserImage, RestartPolicy: &always, SecurityContext: sc,
			Env: []corev1.EnvVar{{Name: "MAX_SCREENSHOTS", Value: "10"}, {Name: "VISION", Value: "0"}},
			Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{
				corev1.ResourceCPU: resource.MustParse("2"), corev1.ResourceMemory: resource.MustParse("2Gi")}},
			VolumeMounts: []corev1.VolumeMount{{Name: "browser-tmp", MountPath: "/tmp"}, {Name: "browser-cache", MountPath: "/home/browser/.cache"}}}
		p.Spec.Volumes = append(p.Spec.Volumes,
			corev1.Volume{Name: "browser-tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
			corev1.Volume{Name: "browser-cache", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}})
		if mut != nil {
			mut(&b, p)
		}
		p.Spec.InitContainers = append(p.Spec.InitContainers, b)
		return p
	}

	// Without runController.images.browser.tag, maku-browser is not in the allow-list.
	if err := startPodEnv(t).ctl.Create(ctx, withBrowser("implementer", nil), client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "images come from") {
		t.Fatalf("the default policy must refuse maku-browser, got %v", err)
	}

	pe := startPodEnv(t, "runController.images.browser.tag="+digest)
	for _, role := range []string{"implementer", "tester"} {
		if err := pe.ctl.Create(ctx, withBrowser(role, nil), client.DryRunAll); err != nil {
			t.Fatalf("a browser on a %s pod is refused: %v", role, err)
		}
	}
	for name, p := range map[string]*corev1.Pod{
		"on a reviewer pod": withBrowser("reviewer", nil),
		"mounting the workspace": withBrowser("implementer", func(b *corev1.Container, _ *corev1.Pod) {
			b.VolumeMounts = append(b.VolumeMounts, corev1.VolumeMount{Name: "workspace", MountPath: "/workspace"})
		}),
		"reading env from a secret": withBrowser("tester", func(b *corev1.Container, _ *corev1.Pod) {
			b.Env = append(b.Env, corev1.EnvVar{Name: "X", ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "agent-git"}, Key: "token"}}})
		}),
		"with envFrom": withBrowser("tester", func(b *corev1.Container, _ *corev1.Pod) {
			b.EnvFrom = []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "x"}}}}
		}),
	} {
		if err := pe.ctl.Create(ctx, p, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "browser sidecar") {
			t.Errorf("a browser %s must be refused by the browser rule, got %v", name, err)
		}
	}
}

var clusterToolsSets = []string{
	"runController.model.mode=gateway", "runController.model.gateway.aliases.public={tier-light}",
	"runController.model.gateway.aliases.internal={tier-light}",
	"runController.clusterTools.url=http://agent-router.agent-gateway.svc.cluster.local:8081/mcp",
	"runController.clusterTools.audiencePrefix=agent-router",
	"runController.clusterTools.roles={triager}", "runController.clusterTools.classes={internal}",
	"runController.clusterTools.gateway.namespace=agent-gateway", "runController.clusterTools.gateway.port=8081",
	"runController.clusterTools.gateway.podLabels.app=agent-router",
	"runController.clusterTools.readOnlyTools={mcp-victoriametrics_query}",
}

func clusterRunPod(t *testing.T, role string) *corev1.Pod {
	t.Helper()
	c := runctl.Config{Namespace: runsNS, NamePrefix: "run-", GitSecret: "agent-git", RuntimeClassName: "gvisor",
		Model: runctl.ModelConfig{Mode: runctl.ModelModeGateway, Gateway: runctl.Gateway{URL: "http://model-gateway." + release + ".svc.cluster.local",
			Ports: runctl.GatewayPorts{Public: 8080, Internal: 8081}, AudiencePrefix: "maku-gateway", LightAlias: "tier-light"}},
		Broker: runctl.Broker{URL: "https://room-broker." + release + ".svc.cluster.local:8443", Namespace: release,
			Labels: map[string]string{"app.kubernetes.io/name": "room-broker"}, CASecret: "room-broker-ca"},
		RoomToolsURL: "http://room-broker." + release + ".svc.cluster.local:8090/mcp",
		ClusterTools: runctl.ClusterTools{URL: "http://agent-router.agent-gateway.svc.cluster.local:8081/mcp", AudiencePrefix: "agent-router",
			Roles: []string{"triager"}, Classes: []string{"internal"}, ReadOnlyTools: []string{"mcp-victoriametrics_query"},
			Gateway: runctl.ClusterToolsGateway{Namespace: "agent-gateway", PodLabels: map[string]string{"app": "agent-router"}, Port: 8081}},
		Images: runctl.Images{Harness: "ghcr.io/smana/maku-harness:" + digest, Bridge: "ghcr.io/smana/maku-bridge:" + digest}}
	r := &v1alpha1.AgentRun{ObjectMeta: metav1.ObjectMeta{Name: runName, Namespace: runsNS, UID: "uid-1"},
		Spec: v1alpha1.AgentRunSpec{Role: role, Repository: "o/r", BaseRef: "main", Principal: "human:a", Model: "tier-light",
			DataClass: "internal", RoomRef: "roomroom", Task: v1alpha1.AgentRunTask{Text: "look into it"}, Budget: v1alpha1.AgentRunBudget{MaxMinutes: 30}, Size: "small"}}
	return runctl.Pod(r, c, c.GatewayModel(r), "abcdefgh")
}

func TestRunPodPolicyClusterTools(t *testing.T) {
	ctx := t.Context()
	pe := startPodEnv(t, clusterToolsSets...)
	if err := pe.ctl.Create(ctx, clusterRunPod(t, "triager"), client.DryRunAll); err != nil {
		t.Fatalf("a triager's pod with its cluster tools token is refused: %v", err)
	}
	if err := pe.ctl.Create(ctx, clusterRunPod(t, "implementer"), client.DryRunAll); err != nil {
		t.Fatalf("an implementer's pod, which holds no cluster token, is refused: %v", err)
	}
	token := func(aud string) func(*corev1.Pod) {
		return func(p *corev1.Pod) {
			ttl := int64(3600)
			p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "extra", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: aud, ExpirationSeconds: &ttl, Path: "t"}}}}}})
		}
	}
	for _, tc := range []struct{ name, role, aud string }{
		{"an implementer asking for the triager's audience", "implementer", "agent-router.triager.internal"},
		{"a triager asking for another role's audience", "triager", "agent-router.implementer.internal"},
		{"a triager asking for the public class", "triager", "agent-router.triager.public"},
		{"a triager asking for a longer audience", "triager", "agent-router.triager.internal.x"},
	} {
		p := clusterRunPod(t, tc.role)
		token(tc.aud)(p)
		if err := pe.ctl.Create(ctx, p, client.DryRunAll); !deniedByPolicy(err) || !strings.Contains(err.Error(), "projected ServiceAccount tokens") {
			t.Errorf("%s: %v, want a denial naming the projected tokens", tc.name, err)
		}
	}
	off := startPodEnv(t, clusterToolsSets[:3]...)
	if err := off.ctl.Create(ctx, clusterRunPod(t, "triager"), client.DryRunAll); !deniedByPolicy(err) {
		t.Fatalf("block unset: %v, want the cluster tools token refused", err)
	}
}
