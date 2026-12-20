// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/bridge"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/version"
)

const (
	defaultExternalBridgeConfig = "/etc/maku-bridge/config.yaml"
	defaultExternalBridgeOps    = ":9090"
	defaultExternalBridgeLease  = "maku-bridge"
	defaultRunsNamePrefix       = "run-"
	defaultRunsGroup            = "maku.ogenki.io"
	defaultRunsVersion          = "v1alpha1"
	defaultRunsKind             = "AgentRun"
)

// ExternalBridgeConfig is the strict configuration file for `maku-bridge serve`.
type ExternalBridgeConfig struct {
	Broker           ExternalBridgeBroker    `json:"broker"`
	Substrate        ExternalBridgeSubstrate `json:"substrate"`
	Runs             ExternalBridgeRuns      `json:"runs"`
	MaxRuns          int                     `json:"maxRuns,omitempty"`
	StatusInterval   string                  `json:"statusInterval,omitempty"`
	FlushGrace       string                  `json:"flushGrace,omitempty"`
	ReadOnlyMCPTools []string                `json:"readOnlyMCPTools,omitempty"`
	BareServer       string                  `json:"bareServer,omitempty"`
	OpsAddr          string                  `json:"opsAddr,omitempty"`
	LeaderNamespace  string                  `json:"leaderNamespace,omitempty"`
	LeaderID         string                  `json:"leaderID,omitempty"`
}

// ExternalBridgeBroker configures the broker :8443 connection.
type ExternalBridgeBroker struct {
	URL       string `json:"url"`
	CAFile    string `json:"caFile,omitempty"`
	TokenFile string `json:"tokenFile"`
}

// ExternalBridgeSubstrate configures the atenet-router mTLS connection.
type ExternalBridgeSubstrate struct {
	RouterURL      string `json:"routerURL"`
	CAFile         string `json:"caFile"`
	ClientCertFile string `json:"clientCertFile"`
	ClientKeyFile  string `json:"clientKeyFile,omitempty"`
}

// ExternalBridgeRuns configures which AgentRun resources the bridge watches.
type ExternalBridgeRuns struct {
	Namespace  string `json:"namespace"`
	NamePrefix string `json:"namePrefix,omitempty"`
	Group      string `json:"group,omitempty"`
	Version    string `json:"version,omitempty"`
	Kind       string `json:"kind,omitempty"`
}

// LoadExternalBridgeConfig decodes, defaults, and validates the external bridge YAML config.
func LoadExternalBridgeConfig(path string) (ExternalBridgeConfig, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ExternalBridgeConfig{}, fmt.Errorf("bridge config: %w", err)
	}
	js, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return ExternalBridgeConfig{}, fmt.Errorf("bridge config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.DisallowUnknownFields()
	var cfg ExternalBridgeConfig
	if err := dec.Decode(&cfg); err != nil {
		return ExternalBridgeConfig{}, fmt.Errorf("bridge config: %w", err)
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return ExternalBridgeConfig{}, fmt.Errorf("bridge config: %w", err)
	}
	return cfg, nil
}

// ApplyDefaults fills unset optional fields with their defaults.
func (c *ExternalBridgeConfig) ApplyDefaults() {
	if c.Broker.CAFile == "" {
		c.Broker.CAFile = defaultBrokerCA
	}
	if c.Runs.NamePrefix == "" {
		c.Runs.NamePrefix = defaultRunsNamePrefix
	}
	if c.Runs.Group == "" {
		c.Runs.Group = defaultRunsGroup
	}
	if c.Runs.Version == "" {
		c.Runs.Version = defaultRunsVersion
	}
	if c.Runs.Kind == "" {
		c.Runs.Kind = defaultRunsKind
	}
	if c.MaxRuns == 0 {
		c.MaxRuns = bridge.DefaultMaxRuns
	}
	if c.OpsAddr == "" {
		c.OpsAddr = defaultExternalBridgeOps
	}
	if c.LeaderID == "" {
		c.LeaderID = defaultExternalBridgeLease
	}
}

// Validate checks every required field and bound.
func (c *ExternalBridgeConfig) Validate() error {
	var errs []error
	if u, err := url.Parse(c.Broker.URL); err != nil || u.Scheme != "https" || u.Host == "" {
		errs = append(errs, fmt.Errorf("broker.url must be https://host[:port], got %q", c.Broker.URL))
	}
	if c.Broker.TokenFile == "" {
		errs = append(errs, errors.New("broker.tokenFile is required"))
	}
	if u, err := url.Parse(c.Substrate.RouterURL); err != nil || u.Scheme != "https" || u.Host == "" {
		errs = append(errs, fmt.Errorf("substrate.routerURL must be https://host[:port], got %q", c.Substrate.RouterURL))
	}
	if c.Substrate.CAFile == "" {
		errs = append(errs, errors.New("substrate.caFile is required"))
	}
	if c.Substrate.ClientCertFile == "" {
		errs = append(errs, errors.New("substrate.clientCertFile is required"))
	}
	if c.Runs.Namespace == "" {
		errs = append(errs, errors.New("runs.namespace is required"))
	}
	if c.MaxRuns < 1 {
		errs = append(errs, fmt.Errorf("maxRuns must be >= 1, got %d", c.MaxRuns))
	}
	if c.StatusInterval != "" {
		if d, err := time.ParseDuration(c.StatusInterval); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("statusInterval %q must be a positive duration", c.StatusInterval))
		}
	}
	if c.FlushGrace != "" {
		if d, err := time.ParseDuration(c.FlushGrace); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("flushGrace %q must be a positive duration", c.FlushGrace))
		}
	}
	if c.BareServer != "" && strings.Contains(c.BareServer, "_") {
		errs = append(errs, fmt.Errorf("bareServer %q must not contain underscores", c.BareServer))
	}
	return errors.Join(errs...)
}

func (c ExternalBridgeConfig) parsedStatusInterval() time.Duration {
	d, _ := time.ParseDuration(c.StatusInterval)
	return d
}

func (c ExternalBridgeConfig) parsedFlushGrace() time.Duration {
	d, _ := time.ParseDuration(c.FlushGrace)
	return d
}

func (c ExternalBridgeConfig) runsGVK() schema.GroupVersionKind {
	return schema.GroupVersionKind{Group: c.Runs.Group, Version: c.Runs.Version, Kind: c.Runs.Kind}
}

// RunBridgeExternal runs `maku-bridge serve`, the dedicated 2-replica leader-elected external
// bridge Deployment that mirrors live Substrate AgentRuns over atenet-router mTLS into
// maku-broker:8443 using an allowlisted AudienceBridge ("room-broker-bridge") token.
func RunBridgeExternal(ctx context.Context, log *slog.Logger, getenv func(string) string) error {
	cfgPath := getenv("BRIDGE_CONFIG")
	if cfgPath == "" {
		cfgPath = defaultExternalBridgeConfig
	}
	cfg, err := LoadExternalBridgeConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("maku-bridge serve: %w", err)
	}
	if cfg.LeaderNamespace == "" {
		cfg.LeaderNamespace = getenv("POD_NAMESPACE")
	}
	if cfg.LeaderNamespace == "" {
		return errors.New("maku-bridge serve: leaderNamespace or POD_NAMESPACE is required")
	}

	router, err := bridge.NewRouterClient(bridge.RouterConfig{
		URL:            cfg.Substrate.RouterURL,
		CAFile:         cfg.Substrate.CAFile,
		ClientCertFile: cfg.Substrate.ClientCertFile,
		ClientKeyFile:  cfg.Substrate.ClientKeyFile,
		Logger:         log,
	})
	if err != nil {
		return fmt.Errorf("maku-bridge serve: %w", err)
	}
	broker, err := bridge.NewBroker(cfg.Broker.URL, cfg.Broker.TokenFile, cfg.Broker.CAFile)
	if err != nil {
		return fmt.Errorf("maku-bridge serve: %w", err)
	}

	exp, err := metrics.NewExporter(metrics.BridgeBuildInfo, version.Version)
	if err != nil {
		return fmt.Errorf("maku-bridge serve: %w", err)
	}
	defer func() {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = exp.Shutdown(drainCtx)
	}()
	setActive, err := metrics.NewBridgeActiveRuns(exp.Meter())
	if err != nil {
		return fmt.Errorf("maku-bridge serve: %w", err)
	}

	readOnlyMCP := make(map[string]bool, len(cfg.ReadOnlyMCPTools))
	for _, t := range cfg.ReadOnlyMCPTools {
		if t = strings.TrimSpace(t); t != "" {
			readOnlyMCP[t] = true
		}
	}

	bm := &bridge.Manager{
		Router:         router,
		Broker:         broker,
		MaxRuns:        cfg.MaxRuns,
		StatusInterval: cfg.parsedStatusInterval(),
		FlushGrace:     cfg.parsedFlushGrace(),
		ReadOnlyMCP:    readOnlyMCP,
		BareServer:     cfg.BareServer,
		SetActiveRuns:  setActive,
		Logger:         log,
	}

	lr := logr.FromSlogHandler(log.Handler())
	ctrl.SetLogger(lr)
	klog.SetLogger(lr)

	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return fmt.Errorf("maku-bridge serve: scheme: %w", err)
	}
	gvk := cfg.runsGVK()
	runObj := &unstructured.Unstructured{}
	runObj.SetGroupVersionKind(gvk)

	drain := 30 * time.Second
	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                        s,
		LeaderElection:                true,
		LeaderElectionID:              cfg.LeaderID,
		LeaderElectionNamespace:       cfg.LeaderNamespace,
		LeaderElectionReleaseOnCancel: true,
		GracefulShutdownTimeout:       &drain,
		Cache: cache.Options{
			DefaultNamespaces: map[string]cache.Config{cfg.Runs.Namespace: {}},
		},
	})
	if err != nil {
		return fmt.Errorf("maku-bridge serve: manager: %w", err)
	}

	draining := newDrainFlag(ctx)
	var cacheSynced atomic.Bool
	opsMux := externalBridgeOpsHandler(exp.Handler(), draining.Draining, cacheSynced.Load)
	opsSrv := opsServer(opsMux, log)
	var lc net.ListenConfig
	opsLn, err := lc.Listen(ctx, "tcp", cfg.OpsAddr)
	if err != nil {
		return fmt.Errorf("maku-bridge serve: ops listener: %w", err)
	}
	var opsWG sync.WaitGroup
	opsWG.Go(func() {
		if err := opsSrv.Serve(opsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("ops server stopped", "err", err)
		}
	})
	defer func() {
		draining.Begin()
		dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = opsSrv.Shutdown(dctx)
		opsWG.Wait()
	}()

	runner := &externalBridgeRunner{
		client:     mgr.GetClient(),
		gvk:        gvk,
		namespace:  cfg.Runs.Namespace,
		namePrefix: cfg.Runs.NamePrefix,
		manager:    bm,
		log:        log,
		notifyCh:   make(chan struct{}, 1),
	}
	if err := mgr.Add(runner); err != nil {
		return fmt.Errorf("maku-bridge serve: add runner: %w", err)
	}
	if err := ctrl.NewControllerManagedBy(mgr).
		Named("external-bridge-runs").
		For(runObj).
		Complete(reconcile.Func(func(_ context.Context, _ reconcile.Request) (reconcile.Result, error) {
			runner.trigger()
			return reconcile.Result{}, nil
		})); err != nil {
		return fmt.Errorf("maku-bridge serve: controller: %w", err)
	}

	var syncWG sync.WaitGroup
	syncWG.Go(func() {
		if mgr.GetCache().WaitForCacheSync(ctx) {
			cacheSynced.Store(true)
		}
	})
	defer syncWG.Wait()

	log.Info("maku-bridge serve starting", "version", version.Version, "runsNamespace", cfg.Runs.Namespace,
		"leaderNamespace", cfg.LeaderNamespace, "maxRuns", cfg.MaxRuns)
	return mgr.Start(ctx)
}

func externalBridgeOpsHandler(metricsHandler http.Handler, draining, synced func() bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metricsHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok " + version.Version + "\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if draining() {
			http.Error(w, "shutting down", http.StatusServiceUnavailable)
			return
		}
		if !synced() {
			http.Error(w, "cache not synced", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready\n"))
	})
	return mux
}

// externalBridgeRunner is a leader-only manager.Runnable that owns bridge.Manager's
// long-lived context and syncs it whenever the AgentRun watch fires.
type externalBridgeRunner struct {
	client     client.Client
	gvk        schema.GroupVersionKind
	namespace  string
	namePrefix string
	manager    *bridge.Manager
	log        *slog.Logger
	notifyCh   chan struct{}
}

func (r *externalBridgeRunner) NeedLeaderElection() bool { return true }

func (r *externalBridgeRunner) trigger() {
	select {
	case r.notifyCh <- struct{}{}:
	default:
	}
}

func (r *externalBridgeRunner) Start(ctx context.Context) error {
	defer r.manager.Shutdown()
	r.syncOnce(ctx)
	resync := time.NewTicker(10 * time.Second)
	defer resync.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.notifyCh:
			r.syncOnce(ctx)
		case <-resync.C:
			r.syncOnce(ctx)
		}
	}
}

func (r *externalBridgeRunner) syncOnce(ctx context.Context) {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   r.gvk.Group,
		Version: r.gvk.Version,
		Kind:    r.gvk.Kind + "List",
	})
	if err := r.client.List(ctx, list, client.InNamespace(r.namespace)); err != nil {
		if ctx.Err() == nil {
			r.log.Warn("list AgentRuns for external bridge", "err", err)
		}
		return
	}
	actors := make([]bridge.LiveActor, 0, len(list.Items))
	for i := range list.Items {
		if a, ok := liveActorFromUnstructured(&list.Items[i], r.namePrefix); ok {
			actors = append(actors, a)
		}
	}
	r.manager.Sync(ctx, actors)
}

// liveActorFromUnstructured extracts a LiveActor from an unstructured AgentRun without
// depending on any specific typed CRD or runwatch field additions.
func liveActorFromUnstructured(u *unstructured.Unstructured, namePrefix string) (bridge.LiveActor, bool) {
	runID, ok := strings.CutPrefix(u.GetName(), namePrefix)
	if !ok || !envelope.ValidID(runID) {
		return bridge.LiveActor{}, false
	}
	str := func(path ...string) string {
		v, _, _ := unstructured.NestedString(u.Object, path...)
		return v
	}
	phase := str("status", "phase")
	if runwatch.Terminal(phase) {
		return bridge.LiveActor{}, false
	}
	ann := u.GetAnnotations()
	if ann[runwatch.RevokedAnnotation] != "" {
		return bridge.LiveActor{}, false
	}
	roomID := str("spec", "roomRef")
	actorUID := str("status", "actorUID")
	atespace := str("status", "atespace")
	if roomID == "" || actorUID == "" || atespace == "" {
		return bridge.LiveActor{}, false
	}
	branch := str("status", "branch")
	if branch == "" {
		branch = str("spec", "branch")
	}
	egress, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "egress", "profiles")
	suspendable, _, _ := unstructured.NestedBool(u.Object, "spec", "suspendable")
	searchBuiltin, _, _ := unstructured.NestedBool(u.Object, "spec", "loop", "search")
	screenshots, _, _ := unstructured.NestedBool(u.Object, "spec", "screenshots", "enabled")

	return bridge.LiveActor{
		RunID:          runID,
		ClaimName:      u.GetName(),
		RoomID:         roomID,
		Atespace:       atespace,
		ActorUID:       actorUID,
		Harness:        str("spec", "harness"),
		ConversationID: string(u.GetUID()),
		Branch:         branch,
		DataClass:      str("spec", "dataClass"),
		EgressProfiles: egress,
		Suspendable:    suspendable,
		OperatingMode:  ann[runwatch.OperatingModeAnnotation],
		SearchBuiltin:  searchBuiltin,
		Screenshots:    screenshots,
	}, true
}
