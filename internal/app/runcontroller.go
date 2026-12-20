// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	"github.com/prometheus/otlptranslator"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	crmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/preflight"
	"github.com/Smana/maku/internal/runctl"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/version"
)

const defaultRunControllerConfig = "/etc/run-controller/config.yaml"

// RunController runs the run-controller (adoption 3a) until ctx ends. Its cache holds runs and
// pods in the runs' namespace only (runs only in substrate mode); Secrets are read uncached, so it
// never lists them.
func RunController(ctx context.Context, logger *slog.Logger, getenv func(string) string) error {
	path := getenv("RUN_CONTROLLER_CONFIG")
	if path == "" {
		path = defaultRunControllerConfig
	}
	cfg, err := runctl.LoadConfig(path)
	if err != nil {
		return err
	}
	for _, w := range cfg.Warnings() {
		logger.Warn("run-controller config", "warning", w)
	}
	if cfg.EffectiveRuntimeMode() == runctl.RuntimeModeSubstrate {
		return runSubstrateController(ctx, cfg, logger, getenv)
	}
	return runPodController(ctx, cfg, logger, getenv)
}

func runPodController(ctx context.Context, cfg runctl.Config, logger *slog.Logger, getenv func(string) string) error {
	lr := logr.FromSlogHandler(logger.Handler()) // as the broker and the factory do
	ctrl.SetLogger(lr)
	klog.SetLogger(lr)
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return err
	}
	if err := v1alpha1.AddToScheme(s); err != nil {
		return err
	}
	ns := map[string]cache.Config{cfg.Namespace: {}}
	drain := 30 * time.Second
	// GET /preflight (v4 D24) on the metrics port: the preflight's last result, once it exists.
	var pfRef atomic.Pointer[runctl.Preflight]
	pfHandler := preflight.Handler("run-controller", version.Version, runControllerSource(pfRef.Load, cfg.NetworkPolicy, logger), nil)
	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: s, LeaderElection: true, LeaderElectionID: "run-controller", LeaderElectionNamespace: cfg.Namespace,
		LeaderElectionReleaseOnCancel: true, GracefulShutdownTimeout: &drain,
		Metrics: metricsserver.Options{BindAddress: ":9090", ExtraHandlers: runControllerExtraHandlers(preflightOn(getenv), pfHandler)}, HealthProbeBindAddress: ":9091",
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&v1alpha1.AgentRun{}: {Namespaces: ns}, &corev1.Pod{}: {Namespaces: ns},
		}},
	})
	if err != nil {
		return fmt.Errorf("run-controller: manager: %w", err)
	}
	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	// The preflight (v4 D18, D6): new runs wait for its first result and are refused while it fails. It
	// reads the RuntimeClass uncached, so the controller needs get on that one name, never a watch; in
	// kubernetes mode it also runs a probe pod (Kube writes it).
	passed, err := metrics.NewPreflightGauge(crmetrics.Registry)
	if err != nil {
		return err
	}
	pf := &runctl.Preflight{Client: mgr.GetAPIReader(), Kube: mgr.GetClient(), Cfg: cfg, Every: runctl.DefaultPreflightEvery, Log: logger, Passed: passed,
		Self: runctl.PodRef{Name: getenv("POD_NAME"), UID: getenv("POD_UID")}}
	if err := mgr.Add(pf); err != nil {
		return err
	}
	pfRef.Store(pf)
	r := &runctl.Reconciler{Client: mgr.GetClient(), APIReader: mgr.GetAPIReader(), Cfg: cfg, Now: time.Now, Log: logger, Preflight: pf}
	if err := r.SetupWithManager(mgr); err != nil {
		return err
	}
	logger.Info("run-controller starting", "runtimeMode", runctl.RuntimeModePod, "namespace", cfg.Namespace, "prefix", cfg.NamePrefix, "runtimeClass", cfg.RuntimeClassName)
	return mgr.Start(ctx)
}

func runSubstrateController(ctx context.Context, cfg runctl.Config, logger *slog.Logger, getenv func(string) string) error {
	// Fail fast if Substrate CA or client certificate cannot be loaded.
	subCtl, err := substrate.NewClient(substrate.ClientConfig{
		Endpoint:       cfg.Substrate.APIEndpoint,
		CAFile:         cfg.Substrate.CAFile,
		ClientCertFile: cfg.Substrate.ClientCertFile,
		ClientKeyFile:  cfg.Substrate.ClientKeyFile,
		Log:            logger,
	})
	if err != nil {
		return fmt.Errorf("run-controller: substrate client: %w", err)
	}
	defer func() { _ = subCtl.Close() }()

	subRouter, err := substrate.NewRouter(substrate.RouterConfig{
		RouterURL:      cfg.Substrate.RouterURL,
		CAFile:         cfg.Substrate.CAFile,
		ClientCertFile: cfg.Substrate.ClientCertFile,
		ClientKeyFile:  cfg.Substrate.ClientKeyFile,
		Log:            logger,
	})
	if err != nil {
		return fmt.Errorf("run-controller: substrate router: %w", err)
	}

	lr := logr.FromSlogHandler(logger.Handler())
	ctrl.SetLogger(lr)
	klog.SetLogger(lr)
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return err
	}
	if err := v1alpha1.AddToScheme(s); err != nil {
		return err
	}

	reader, err := otelprom.New(
		otelprom.WithRegisterer(crmetrics.Registry),
		otelprom.WithTranslationStrategy(otlptranslator.UnderscoreEscapingWithoutSuffixes),
		otelprom.WithoutScopeInfo(),
		otelprom.WithoutTargetInfo(),
	)
	if err != nil {
		return fmt.Errorf("run-controller: substrate metrics exporter: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	defer func() { _ = mp.Shutdown(context.Background()) }()
	subMetrics, err := metrics.NewSubstrate(mp.Meter("github.com/Smana/maku"))
	if err != nil {
		return fmt.Errorf("run-controller: substrate metrics: %w", err)
	}

	ns := map[string]cache.Config{cfg.Namespace: {}}
	drain := 30 * time.Second
	var pfRef atomic.Pointer[runctl.SubstratePreflight]
	pfHandler := preflight.Handler("run-controller", version.Version, substratePreflightSource(pfRef.Load, logger), nil)

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: s, LeaderElection: true, LeaderElectionID: "run-controller", LeaderElectionNamespace: cfg.Namespace,
		LeaderElectionReleaseOnCancel: true, GracefulShutdownTimeout: &drain,
		Metrics: metricsserver.Options{BindAddress: ":9090", ExtraHandlers: runControllerExtraHandlers(preflightOn(getenv), pfHandler)}, HealthProbeBindAddress: ":9091",
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&v1alpha1.AgentRun{}: {Namespaces: ns},
		}},
	})
	if err != nil {
		return fmt.Errorf("run-controller: manager: %w", err)
	}
	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("ping", healthz.Ping); err != nil {
		return err
	}

	passed, err := metrics.NewPreflightGauge(crmetrics.Registry)
	if err != nil {
		return err
	}
	pf := &runctl.SubstratePreflight{
		Control: subCtl,
		Router:  subRouter,
		Cfg:     cfg,
		Every:   runctl.DefaultPreflightEvery,
		Log:     logger,
		Passed:  passed,
	}
	if err := mgr.Add(pf); err != nil {
		return err
	}
	pfRef.Store(pf)

	gc := &runctl.OrphanGC{
		Client:  mgr.GetClient(),
		Control: subCtl,
		Cfg:     cfg,
		Every:   runctl.DefaultOrphanGCEvery,
		Now:     time.Now,
		Log:     logger,
		Metrics: subMetrics,
	}
	if err := mgr.Add(gc); err != nil {
		return err
	}

	r := &runctl.SubstrateReconciler{
		Client:    mgr.GetClient(),
		Control:   subCtl,
		Router:    subRouter,
		Cfg:       cfg,
		Now:       time.Now,
		Log:       logger,
		Preflight: pf,
		Metrics:   subMetrics,
	}
	if err := r.SetupWithManager(mgr); err != nil {
		return err
	}
	logger.Info("run-controller starting",
		"runtimeMode", runctl.RuntimeModeSubstrate,
		"namespace", cfg.Namespace,
		"prefix", cfg.NamePrefix,
		"publicAtespace", cfg.Substrate.Atespaces.Public.Name,
		"internalAtespace", cfg.Substrate.Atespaces.Internal.Name,
	)
	return mgr.Start(ctx)
}

func substratePreflightSource(pf func() *runctl.SubstratePreflight, log *slog.Logger) preflight.Source {
	var (
		mu   sync.Mutex
		last runctl.Result
	)
	return func(context.Context) []preflight.Result {
		res := runctl.Result{State: runctl.PreflightUnknown}
		var warns []runctl.SubstrateWarning
		if p := pf(); p != nil {
			res = p.Result()
			warns = p.Warnings()
		}
		if log != nil && res.State == runctl.PreflightFailed {
			mu.Lock()
			if res.State != last.State || res.Check != last.Check || res.Message != last.Message {
				log.Warn("preflight: substrate run-path refused", "check", res.Check, "detail", res.Message)
			}
			last = res
			mu.Unlock()
		}
		run := preflight.Result{Check: "run-path"}
		switch res.State {
		case runctl.PreflightPassed:
			run.Outcome, run.Message = preflight.Pass, "the Substrate run-controller preflight passed"
			if len(warns) > 0 {
				run.Outcome, run.Code, run.Message = preflight.Warn, warns[0].Code, warns[0].Message
			}
		case runctl.PreflightFailed:
			run.Outcome, run.Code, run.Message = preflight.Fail, preflight.Undecided, "a Substrate preflight check refused runs: see the run-controller's log"
		default:
			run.Outcome, run.Code, run.Message = preflight.Fail, preflight.Undecided,
				"the run-controller's preflight has not finished, or this replica does not lead"
		}
		return []preflight.Result{run}
	}
}
