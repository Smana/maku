// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/configsource"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/killswitch"
	"github.com/Smana/maku/internal/factory/meter"
	"github.com/Smana/maku/internal/factory/tracing"
	"github.com/Smana/maku/internal/runwatch"
)

func TestGitHubAPIURL(t *testing.T) {
	t.Setenv("ROOMS_GITHUB_API_URL", "")
	if got := githubAPIURL(); got != "https://api.github.com/" {
		t.Fatalf("default API root = %q", got)
	}
	t.Setenv("ROOMS_GITHUB_API_URL", "https://e2e-stub.e2e.svc.cluster.local/")
	if got := githubAPIURL(); got != "https://e2e-stub.e2e.svc.cluster.local/" {
		t.Fatalf("API root = %q", got)
	}
	t.Setenv("ROOMS_GITHUB_API_URL", "http://e2e-stub.e2e.svc.cluster.local/")
	_, err := factoryApp(t.TempDir()).UserLogin(t.Context(), "Smana", "demo", 583231)
	if err == nil || !strings.Contains(err.Error(), "the API URL must be https://<host>/") {
		t.Fatalf("invalid API root: %v, want the existing client validation", err)
	}
}

func TestRunFactoryRefuses(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		name   string
		getenv func(string) string
		want   string
	}{
		{"without its environment names every missing variable", env(), "FACTORY_CONFIG is not set\nPOD_NAMESPACE is not set"},
		// A bad config fails the rollout (§4): the pod never starts.
		{"with a config it cannot read", env("FACTORY_CONFIG", filepath.Join(t.TempDir(), "absent.yaml"), "POD_NAMESPACE", "agent-system"),
			"no such file or directory"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := RunFactory(ctx, slog.New(slog.DiscardHandler), c.getenv)
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "agent-factory: ") {
				t.Fatalf("RunFactory = %v, want an error naming %q", err, c.want)
			}
		})
	}
}

func TestFactoryManagerOptions(t *testing.T) {
	native := runwatch.Kind{Group: "maku.ogenki.io", Namespace: "runs", NamePrefix: "run-"}
	for _, tc := range []struct {
		name    string
		ns      string
		rk      runwatch.Kind // the runs kind: the loop below has its own kind
		uiWrite bool
	}{
		{"agent-system_uiWrite_false", "agent-system", runwatch.DefaultKind, false},
		{"factory-test_uiWrite_false", "factory-test", native, false},
		{"agent-system_uiWrite_true", "agent-system", runwatch.DefaultKind, true},
	} {
		ns, rk, uiWrite := tc.ns, tc.rk, tc.uiWrite
		t.Run(tc.name, func(t *testing.T) {
			o := factoryManagerOptions(ns, rk, configsource.Kinds(), uiWrite)
			if !o.LeaderElection || o.LeaderElectionID != "agent-factory.agents.ogenki.io" || o.LeaderElectionNamespace != ns ||
				!o.LeaderElectionReleaseOnCancel {
				t.Fatalf("leader election: %+v", o)
			}
			if o.GracefulShutdownTimeout == nil || *o.GracefulShutdownTimeout != managerDrain {
				t.Fatalf("the manager's drain must fit the pod's grace: %v", o.GracefulShutdownTimeout)
			}
			if o.Metrics.BindAddress != "0" || o.HealthProbeBindAddress != "0" {
				t.Fatal(":9090 serves metrics and probes; the manager's own listeners stay off")
			}
			if o.Client.Cache == nil || o.Client.Cache.Unstructured {
				t.Fatal("unstructured reads (a stop's run list) must reach the API server")
			}
			// The chart's Roles grant exactly these namespaces: a cluster-wide informer is refused.
			want := map[string][]string{"Task": {ns}, "Room": {ns}, "ConfigMap": {ns}, rk.GVK().Kind: {rk.Namespace},
				"Factory": {ns}, "Repository": {ns}, "MergePolicy": {ns}, "Routine": {ns}}
			if len(o.Cache.ByObject) != len(want) || o.Cache.DefaultNamespaces != nil {
				t.Fatalf("cached kinds: %v, default namespaces %v", o.Cache.ByObject, o.Cache.DefaultNamespaces)
			}
			for obj, by := range o.Cache.ByObject {
				var kind string
				switch x := obj.(type) {
				case *factoryv1.Task:
					kind = "Task"
				case *v1alpha1.Room:
					kind = "Room"
				case *corev1.ConfigMap:
					kind = "ConfigMap"
					if uiWrite {
						if by.Field != nil {
							t.Fatalf("uiWrite=true ConfigMaps must be namespace-scoped without field selector, got %v", by.Field)
						}
					} else {
						// Only the stop object: the factory never lists the namespace's ConfigMaps.
						if by.Field == nil || by.Field.String() != "metadata.name="+killswitch.ConfigMap {
							t.Fatalf("ConfigMaps cached by %v", by.Field)
						}
					}
				case *factoryv1.Factory:
					kind = "Factory"
				case *factoryv1.Repository:
					kind = "Repository"
				case *factoryv1.MergePolicy:
					kind = "MergePolicy"
				case *factoryv1.Routine:
					kind = "Routine"
				case *unstructured.Unstructured:
					kind = x.GroupVersionKind().Kind
					if x.GroupVersionKind() != rk.GVK() {
						t.Fatalf("watches %v, want the AgentRun GVK", x.GroupVersionKind())
					}
				default:
					t.Fatalf("caches %T", obj)
				}
				var got []string
				for n := range by.Namespaces {
					got = append(got, n)
				}
				if !slices.Equal(got, want[kind]) {
					t.Fatalf("%s cached in %v, want %v", kind, got, want[kind])
				}
			}
		})
	}
}

// Every replica pings GitHub at once and then every period, so the token stays warm on a replica
// that is not leading and makes no other call.
func TestPingerPingsAtOnceThenEveryPeriod(t *testing.T) {
	ticks := make(chan time.Time)
	var calls atomic.Int32
	pinged := make(chan struct{}, 8)
	var period time.Duration
	p := &pinger{ping: func(context.Context) error {
		calls.Add(1)
		pinged <- struct{}{}
		return errors.New("a failed ping is only a stale token: the pinger goes on")
	}, every: time.Minute, ticker: func(d time.Duration) (<-chan time.Time, func()) { period = d; return ticks, func() {} }}
	if p.NeedLeaderElection() {
		t.Fatal("every replica pings")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- p.Start(ctx) }()
	<-pinged
	ticks <- time.Time{}
	<-pinged
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || period != time.Minute {
		t.Fatalf("%d pings, period %s", calls.Load(), period)
	}
}

// R46: no tracing block, no sink, and a nil interface rather than a typed nil, which the
// reconciler would call. A configured endpoint gives an exporter without dialling it: an
// unreachable collector loses spans, never the factory's start.
func TestTaskSink(t *testing.T) {
	sink, tp, shutdown, err := taskSink(t.Context(), "")
	if err != nil || sink != nil || tp != nil {
		t.Fatalf("tracing off: %v %v %v", sink, tp, err)
	}
	shutdown(t.Context())
	sink, tp, shutdown, err = taskSink(t.Context(), "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sink.(*tracing.Exporter); !ok {
		t.Fatalf("tracing on: %T", sink)
	}
	if tp == nil { // F15: the rooms client's provider, or its spans are dead
		t.Fatal("tracing on: no tracer provider for the rooms client")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	shutdown(ctx)
}

func TestDemoStartupChoices(t *testing.T) {
	demo := &config.Config{Demo: true, Broker: config.Broker{URL: "https://broker:8443"}}
	hc, err := brokerClient(demo)
	if err != nil || hc == nil {
		t.Fatalf("brokerClient without a CA = %v, %v; want system roots", hc, err)
	}
	src, err := usageSource(demo)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := src.(meter.Off); !ok {
		t.Fatalf("usageSource = %T, want meter.Off", src)
	}
	if th, err := throttle(demo); th != nil || err != nil {
		t.Fatalf("no throttle source, no throttle reader: %v %v", th, err)
	}
	v, err := humanVerifier(t.Context(), demo)
	if v != nil || err != nil {
		t.Fatalf("humanVerifier in demo = %v, %v; want none and no error", v, err)
	}
	a := &api.Authenticator{ClientIDs: func() []string { return nil }}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer x.y.z")
	if _, err := a.Authenticate(r); err == nil || !strings.Contains(err.Error(), "demo_no_human_tokens") ||
		!errors.Is(err, authn.ErrUnauthenticated) {
		t.Fatalf("Authenticate = %v, want demo_no_human_tokens", err)
	}
}

// Review #518: runs.gatewayIdentity stamps every run spec.meteredBy gateway; without it, none.
func TestMeteredByFollowsTheGatewayIdentity(t *testing.T) {
	cfg := &config.Config{}
	if got := meteredBy(cfg); got != "" {
		t.Fatalf("no identity: %q", got)
	}
	cfg.Runs.GatewayIdentity = true
	if got := meteredBy(cfg); got != "gateway" {
		t.Fatalf("with the identity: %q, want gateway", got)
	}
}

// Outside demo mode today's path holds: an unreadable CA, a bad meter.url and an unreachable
// JWKS fail at start.
func TestNonDemoStartupStillFailsFast(t *testing.T) {
	cfg := &config.Config{Broker: config.Broker{CAFile: filepath.Join(t.TempDir(), "absent.pem")},
		API: config.API{HumanIssuer: "http://127.0.0.1:1", HumanJWKS: "http://127.0.0.1:1/keys"}}
	if _, err := brokerClient(cfg); err == nil {
		t.Fatal("a set but unreadable caFile must fail")
	}
	cfg.Meter.URL = "ftp://vm"
	if _, err := usageSource(cfg); err == nil {
		t.Fatal("a bad meter.url must fail")
	}
	cfg.Meter.Throttle.PromQuery = "q"
	if _, err := throttle(cfg); err == nil {
		t.Fatal("a bad meter.url must fail the PromQL throttle too")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := humanVerifier(ctx, cfg); err == nil {
		t.Fatal("an unreachable JWKS must fail construction")
	}
	// v4 D8: without humanJWKS the issuer's discovery document names it, fetched as eagerly.
	cfg.API.HumanIssuer, cfg.API.HumanJWKS = "https://127.0.0.1:1", ""
	if _, err := humanVerifier(ctx, cfg); err == nil {
		t.Fatal("an unreachable discovery document must fail construction")
	}
}

// v4 D8: the audience a generic token must hold is api.audience, or the file api.audienceFile
// names, read at use; the zitadel preset's is api.projectIDFile.
func TestAPIAudience(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "audience")
	writeID(t, file, "api://rooms")
	for name, c := range map[string]struct {
		api  config.API
		want string
	}{
		"zitadel: the project id file": {config.API{ProjectIDFile: file}, "api://rooms"},
		"generic: the literal":         {config.API{Preset: config.PresetGeneric, Audience: "https://api.rooms"}, "https://api.rooms"},
		"generic: the file":            {config.API{Preset: config.PresetGeneric, AudienceFile: file}, "api://rooms"},
		"generic: none":                {config.API{Preset: config.PresetGeneric}, ""},
		"zitadel: an unreadable file":  {config.API{ProjectIDFile: filepath.Join(dir, "absent")}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := apiAudience(c.api)(); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// v4 D10: runTokens.perRun builds the per-run minter, on the leader, for repositories of any
// owner; without it the factory writes no run token (v4 step 8 removed the shared writer).
func TestPerRunTokens(t *testing.T) {
	cfg := &config.Config{Runs: config.Runs{Kind: runwatch.Kind{Group: "maku.ogenki.io", Namespace: "runs", NamePrefix: "maku-run-"}},
		Repositories: []config.Repository{{Name: "Smana/a"}, {Name: "Other/c"}},
		RunTokens:    config.RunTokens{Enabled: true},
		GitHub:       config.GitHub{AgentsAppIDFile: "/x/app_id", AgentsKeyFile: "/x/private_key"}}
	if rt := perRunTokens(cfg, func() *config.Config { return cfg }, nil, nil, nil, "agent-factory", nil, slog.New(slog.DiscardHandler)); rt != nil {
		t.Fatal("perRun off: no minter")
	}
	cfg.RunTokens.PerRun = true
	rt := perRunTokens(cfg, func() *config.Config { return cfg }, nil, nil, nil, "agent-factory", nil, slog.New(slog.DiscardHandler))
	if rt == nil || !rt.NeedLeaderElection() || rt.Kind != cfg.Runs.Kind || rt.TaskNamespace != "agent-factory" || rt.Reserved == nil || rt.Enforced == nil {
		t.Fatalf("%+v", rt)
	}
	cfg.RunTokens.Enabled = false
	if rt := perRunTokens(cfg, func() *config.Config { return cfg }, nil, nil, nil, "agent-factory", nil, slog.New(slog.DiscardHandler)); rt != nil {
		t.Fatal("perRun without runTokens.enabled (outside the demo): no App, no minter")
	}
}

// Demo mode serves public repositories only: one private repository stops the start, naming it;
// a failed read stops it too (fail closed).
func TestDemoRequiresPublicRepositories(t *testing.T) {
	answers := map[string]bool{"o/open": true, "o/closed": false}
	pub := func(_ context.Context, name string) (bool, error) {
		if name == "o/broken" {
			return false, errors.New("boom")
		}
		return answers[name], nil
	}
	if err := requirePublic(t.Context(), []string{"o/open"}, pub); err != nil {
		t.Fatal(err)
	}
	err := requirePublic(t.Context(), []string{"o/open", "o/closed"}, pub)
	if err == nil || err.Error() != "demo: o/closed is private; the demo serves public repositories only" {
		t.Fatalf("private: %v", err)
	}
	if err := requirePublic(t.Context(), []string{"o/broken"}, pub); err == nil || !strings.Contains(err.Error(), "o/broken") {
		t.Fatalf("broken: %v", err)
	}
}

// The demo's one App: with the merger files naming the factory App's own, connectMerger takes the
// connect path (no Absent merger) and reads the same key. The context is cancelled so no request
// leaves; the error is the cancelled mint, past the key and id reads.
func TestConnectMergerOverTheFactoryAppsFiles(t *testing.T) {
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idFile, keyFile := filepath.Join(dir, "app_id"), filepath.Join(dir, "private_key")
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(idFile, []byte("12345\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pemKey, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Demo: true,
		GitHub:       config.GitHub{AppIDFile: idFile, PrivateKeyFile: keyFile, MergerAppIDFile: idFile, MergerKeyFile: keyFile},
		Repositories: []config.Repository{{Classes: map[string]config.Class{"docs": {Shadow: true}}}}}
	if !cfg.NeedsMerger() {
		t.Fatal("a shadow class must need the merger")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m, err := connectMerger(ctx, slog.New(slog.DiscardHandler), cfg, "Smana/demo")
	if _, absent := m.(forge.Absent); absent {
		t.Fatal("connectMerger returned Absent over the factory App's files")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancelled mint (the key and id were read and signed)", err)
	}
}

// stubManager is the one method serveFactory calls on a manager.Manager; the rest stay unset.
type stubManager struct {
	manager.Manager
	start func(context.Context) error
}

func (m stubManager) Start(ctx context.Context) error { return m.start(ctx) }

// serveFactory ends when the context, the manager or an auxiliary loop ends, cancels the others
// so they stop too, marks the drain, and returns the one failure: the manager's wrapped, an
// auxiliary loop's as it was.
func TestServeFactory(t *testing.T) {
	errManager, errExtra := errors.New("manager"), errors.New("extra")
	// loop is a serving loop: it signals once it runs, serves until its context ends, then
	// reports what it saw and returns nil as a manager does on a signal.
	loop := func() (serve func(context.Context) error, started <-chan struct{}, seen <-chan error) {
		up := make(chan struct{}, 1)
		seenCh := make(chan error, 1)
		return func(ctx context.Context) error {
			up <- struct{}{}
			<-ctx.Done()
			seenCh <- ctx.Err()
			return nil
		}, up, seenCh
	}
	for name, c := range map[string]struct {
		fails   string // the loop that ends the run first: none, "manager" or "extra"
		want    error
		wrapped bool // the manager's error is wrapped as "manager: …"; an auxiliary loop's is not
	}{
		"the context ended, and the manager and the loops stopped with it": {fails: "none"},
		"the manager failed, and its loops were cancelled":                 {fails: "manager", want: errManager, wrapped: true},
		"an auxiliary loop failed, and the manager was cancelled":          {fails: "extra", want: errExtra},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			down := newDrainFlag(t.Context())
			mgr, mgrStarted, mgrSeen := loop()
			var extras []func(context.Context) error
			var started []<-chan struct{}
			var seen []<-chan error
			extra, extraStarted, extraSeen := loop()
			switch c.fails {
			case "none":
				extras, started, seen = append(extras, extra), append(started, mgrStarted, extraStarted), append(seen, mgrSeen, extraSeen)
				// The run ends by a signal once every loop serves.
				go func() {
					for _, up := range started {
						<-up
					}
					cancel()
				}()
			case "manager":
				mgr = func(context.Context) error { return errManager }
				extras, seen = append(extras, extra), append(seen, extraSeen)
			case "extra":
				extras = append(extras, func(context.Context) error { return errExtra })
				seen = append(seen, mgrSeen)
			}
			err := serveFactory(ctx, slog.New(slog.DiscardHandler), stubManager{start: mgr}, down, "agent-factory", extras...)
			if !errors.Is(err, c.want) || strings.HasPrefix(fmt.Sprint(err), "manager: ") != c.wrapped {
				t.Fatalf("err = %v, want %v (wrapped %v)", err, c.want, c.wrapped)
			}
			// Each loop that was not the failure saw its context end: that is what stops it.
			for _, s := range seen {
				if got := <-s; !errors.Is(got, context.Canceled) {
					t.Fatalf("a stopped loop saw %v, want its context cancelled", got)
				}
			}
			// The drain begins from the context's own callback: a bounded wait, no sleep.
			for !down.Draining() {
				select {
				case <-time.After(time.Millisecond):
				case <-t.Context().Done():
					t.Fatal("the drain never began")
				}
			}
		})
	}
}

// servedKinds keeps only the kinds the API server serves, in configsource.Kinds' order: a kind
// with no CRD at all, or none at the scheme's version, is skipped, one with a root scope is kept,
// and any other lookup failure names the factory's resources. The fake client's RESTMapper stands
// in for the server's discovery through the real IsObjectNamespaced path.
func TestServedKinds(t *testing.T) {
	gv := factoryv1.GroupVersion
	namespaced, root := meta.RESTScopeNamespace, meta.RESTScopeRoot
	// noScope is a mapping discovery could return whose scope cannot be read.
	noScope := scopeFunc("")
	mapper := func(served map[schema.GroupVersionKind]meta.RESTScope) meta.RESTMapper {
		m := meta.NewDefaultRESTMapper([]schema.GroupVersion{gv})
		for gvk, scope := range served {
			m.Add(gvk, scope)
		}
		return m
	}
	// The objects come back as given, their TypeMeta empty: the scheme, not the object, holds
	// the kind, so compare types.
	kindOf := func(objs []client.Object) []string {
		out := make([]string, 0, len(objs))
		for _, o := range objs {
			out = append(out, strings.TrimPrefix(fmt.Sprintf("%T", o), "*"))
		}
		return out
	}
	factory, repository, mergePolicy, routine := gv.WithKind("Factory"), gv.WithKind("Repository"), gv.WithKind("MergePolicy"), gv.WithKind("Routine")
	for name, tc := range map[string]struct {
		served map[schema.GroupVersionKind]meta.RESTScope
		want   []string // the types kept, in configsource.Kinds' order; nil when nothing is served
		err    string
	}{
		"a server serving none of the factory's kinds yields none, not an error": {served: map[schema.GroupVersionKind]meta.RESTScope{}},
		"a kind without a CRD at the scheme's version is skipped, the others kept in order": {
			served: map[schema.GroupVersionKind]meta.RESTScope{
				factory: namespaced, repository: namespaced,
				schema.GroupVersion{Group: gv.Group, Version: "v9"}.WithKind("MergePolicy"): namespaced, routine: namespaced,
			},
			want: []string{"v1alpha1.Factory", "v1alpha1.Repository", "v1alpha1.Routine"},
		},
		"a kind the server scopes at the root is served too": {
			served: map[schema.GroupVersionKind]meta.RESTScope{factory: namespaced, repository: root, mergePolicy: namespaced, routine: root},
			want:   []string{"v1alpha1.Factory", "v1alpha1.Repository", "v1alpha1.MergePolicy", "v1alpha1.Routine"},
		},
		"a mapping whose scope cannot be read fails the start, naming the factory's resources": {
			served: map[schema.GroupVersionKind]meta.RESTScope{factory: namespaced, repository: namespaced, mergePolicy: noScope, routine: namespaced},
			err:    "factory resources: scope cannot be identified",
		},
	} {
		t.Run(name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := factoryv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			cl := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper(tc.served)).Build()
			got, err := servedKinds(cl)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want one containing %q", err, tc.err)
				}
				if got != nil {
					t.Fatalf("kinds = %v with an error, want none", kindOf(got))
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want none", err)
			}
			if want, have := tc.want, kindOf(got); !slices.Equal(have, want) {
				t.Fatalf("kinds = %v, want %v", have, want)
			}
		})
	}
	// A client that knows none of the kinds cannot answer for any of them: a failure that is
	// not a missing CRD fails the start rather than caching nothing.
	c := fake.NewClientBuilder().WithScheme(runtime.NewScheme()).Build()
	if _, err := servedKinds(c); err == nil || !strings.Contains(err.Error(), "factory resources: ") {
		t.Fatalf("err = %v, want one naming the factory's resources", err)
	}
}

// scopeFunc is a RESTScope with the name it is given; discovery returning an empty one is the
// failure servedKinds must report.
type scopeFunc string

func (s scopeFunc) Name() meta.RESTScopeName { return meta.RESTScopeName(s) }
