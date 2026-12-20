// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrate/substratetest"
	"github.com/Smana/maku/internal/wire"
)

func TestSubstrateEnvtestLifecycle(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS unset: run `task test`, which sets it")
	}
	ctrl.SetLogger(logr.Discard())
	e := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd")},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := e.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Stop() })

	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = v1alpha1.AddToScheme(s)
	c, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := c.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "agents"}}); err != nil {
		t.Fatal(err)
	}

	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	sf := substratetest.NewFake()
	sf.Now = func() time.Time { return clock }
	r := &SubstrateReconciler{
		Client:       c,
		Control:      sf,
		Router:       sf,
		Cfg:          substrateTestConfig(t),
		Now:          func() time.Time { return clock },
		Log:          slog.New(slog.DiscardHandler),
		PollInterval: time.Second,
	}

	ar := run("run-abcdefgh")
	ar.UID = "" // let envtest assign UID
	if err := c.Create(ctx, ar); err != nil {
		t.Fatal(err)
	}

	req := ctrl.Request{NamespacedName: key("run-abcdefgh")}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	got := getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Running" || got.Status.ActorUID == "" || got.Status.Atespace != "maku-public" || got.Status.SandboxClass != "gvisor" {
		t.Fatalf("unexpected running status in envtest: %+v", got.Status)
	}

	// Finish cleanly and capture snapshotTag, then release via annotation.
	sf.SetHarnessStatus("maku-public", "run-abcdefgh", wire.HarnessStatus{RunID: "abcdefgh", Phase: wire.HarnessPhaseFinished, ExitCode: 0})
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("finish reconcile: %v", err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.Phase != "Succeeded" || got.Status.SnapshotTag != "tag-abcdefgh" {
		t.Fatalf("unexpected succeeded status in envtest: %+v", got.Status)
	}

	got.Annotations = map[string]string{runwatch.ReleaseTagAnnotation: "true"}
	if err := c.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("release tag reconcile: %v", err)
	}
	got = getRun(t, c, "run-abcdefgh")
	if got.Status.SnapshotTag != "" {
		t.Fatalf("expected snapshotTag cleared, got %q", got.Status.SnapshotTag)
	}
}
