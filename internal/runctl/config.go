// SPDX-License-Identifier: Apache-2.0

// Package runctl is the run-controller (adoption 3a): it reconciles maku.ogenki.io AgentRuns
// into the pod, ServiceAccount, ConfigMaps and CiliumNetworkPolicy that cloud-native-ref's
// Crossplane composition builds, minus the gateway, octo-sts, Kueue and suspend.
package runctl

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/harness"
	"github.com/Smana/maku/internal/runwatch"
)

// The values of Config.RuntimeMode.
const (
	// RuntimeModePod runs each AgentRun as a Kubernetes Pod (transitional default).
	RuntimeModePod = "pod"
	// RuntimeModeSubstrate runs each AgentRun as an Agent Substrate Actor.
	RuntimeModeSubstrate = "substrate"
)

// The values of Config.NetworkPolicy.
const (
	NetworkPolicyCilium = "cilium"
	NetworkPolicyNone   = "none"
	// NetworkPolicyKubernetes: each run gets a networking.k8s.io/v1 NetworkPolicy, and its harness
	// reaches the web only through the egress proxy, which holds it to its own hosts (v4 D6).
	NetworkPolicyKubernetes = "kubernetes"
)

// Config is the run-controller's file, from the chart.
type Config struct {
	Namespace        string `json:"namespace"`
	NamePrefix       string `json:"namePrefix"`
	RuntimeMode      string `json:"runtimeMode,omitempty"`
	RuntimeClassName string `json:"runtimeClassName,omitempty"`
	// Substrate configures Agent Substrate when RuntimeMode == RuntimeModeSubstrate.
	Substrate SubstrateConfig `json:"substrate,omitzero"`
	// AllowUnsandboxed places pods without a RuntimeClass; each run then carries condition
	// Unsandboxed, so the room can say so (3a R5).
	AllowUnsandboxed bool `json:"allowUnsandboxed,omitempty"`
	// NetworkPolicy is "cilium" (default: each run gets a CiliumNetworkPolicy), "kubernetes" (a
	// NetworkPolicy, and the harness behind EgressProxy) or "none", for a cluster that enforces
	// neither: no policy is created, so nothing confines a run's network.
	NetworkPolicy string `json:"networkPolicy,omitempty"`
	// EgressProxy is the in-cluster CONNECT proxy, required in kubernetes mode.
	EgressProxy EgressProxy `json:"egressProxy,omitempty"`
	// DNS selects the cluster DNS pods a kubernetes-mode run's NetworkPolicy opens on 53.
	DNS DNS `json:"dns,omitempty"`
	// ModelSecret holds the provider key and model the harness calls directly (model.mode secret, the
	// default). It is refused in gateway mode, where the gateway holds the keys.
	ModelSecret string `json:"modelSecret,omitempty"`
	// Model is how runs reach a model: secret (ModelSecret) or gateway (v4 step 4, D7).
	Model ModelConfig `json:"model,omitzero"`
	// GitSecret is a laptop's one PAT, which every role mounts (the chart admits it only with
	// demoValues, v4 step 8 Q14). Empty, the product path: each run mounts its own Secret,
	// <run name>-git, which the factory mints for its repository and role (D10).
	GitSecret      string                   `json:"gitSecret,omitempty"`
	Broker         Broker                   `json:"broker"`
	Images         Images                   `json:"images"`
	EgressProfiles map[string]EgressProfile `json:"egressProfiles,omitempty"`
	// InstallEgress is a check-enabled run's install set: hosts it reaches only while its toolchain
	// installs, before the agent starts (GitHub egress tightening, 2026-11-26).
	InstallEgress InstallEgress `json:"installEgress,omitzero"`
	// RoomToolsURL is the broker's :8090 room tools, by broker.url's host, for a broker serving
	// roomTools.auth tokenreview. Set, a run with a room gets MCP_URL and a projected token of audience
	// room-tools for the harness alone. Unset, the harness wires no MCP server.
	RoomToolsURL string `json:"roomToolsURL,omitempty"`
	// Tracing hands each run's harness the OTLP/HTTP endpoint it exports its span to, under the
	// task's trace (v4 D21). Unset, runs export nothing and their policies are unchanged.
	Tracing Tracing `json:"tracing,omitzero"`
	// Browser is the sidecar a run with spec.screenshots gets (v5 Q16); its image is images.browser.
	Browser BrowserConfig `json:"browser,omitzero"`
	// Runtime is what a run's spec.image may name (developer review gap 2).
	Runtime RuntimeConfig `json:"runtime,omitzero"`
	// Services are the loopback service sidecars' resources (developer review gap 3).
	Services ServicesConfig `json:"services,omitzero"`
	// ClusterTools is the opt-in second MCP server for named roles and data classes. Unset, every
	// run is unchanged.
	ClusterTools ClusterTools `json:"clusterTools,omitzero"`
}

// RuntimeConfig is the platform's list of image prefixes a repository's runtime image must start
// with, such as "ghcr.io/acme/maku-harness-": empty refuses every spec.image.
type RuntimeConfig struct {
	AllowedImages []string `json:"allowedImages,omitempty"`
}

// Tracing is where runs export their span, and the collector pods their policy opens its port to:
// the one addition to D6's run egress, made only when configured (step 6 R1).
type Tracing struct {
	// OTLPEndpoint is the OTLP/HTTP base URL, http(s)://<service>.<namespace>.svc.<cluster-domain>:<port>:
	// the harness posts to <endpoint>/v1/traces.
	OTLPEndpoint string `json:"otlpEndpoint,omitempty"`
	// Collector selects the collector's pods, in the endpoint's namespace.
	Collector Collector `json:"collector,omitzero"`
}

// Collector is the OTLP collector's namespace and pod labels.
type Collector struct {
	Namespace string            `json:"namespace,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// enabled is that runs export their span.
func (t Tracing) enabled() bool { return t.OTLPEndpoint != "" }

// host is OTLPEndpoint's host (validated at load).
func (t Tracing) host() string {
	u, _ := url.Parse(t.OTLPEndpoint)
	return u.Hostname()
}

// port is OTLPEndpoint's port, which the URL must name (validated at load): the policies open the
// collector's backend port, and a guessed 80 or 443 would drop every span silently.
func (t Tracing) port() int {
	u, _ := url.Parse(t.OTLPEndpoint)
	n, _ := strconv.Atoi(u.Port())
	return n
}

// validate checks the endpoint: an in-cluster Service by its fully qualified name, as the run's DNS
// allowlist and ndots:1 resolver need, in clusterDomain, which the harness's NO_PROXY keeps direct,
// with an explicit port; and the collector's selector, in the endpoint's namespace, which the run's
// policy opens that port to. A namespace label would replace the CNP's namespace selector.
func (t Tracing) validate(clusterDomain string) []error {
	if !t.enabled() {
		if !reflect.ValueOf(t.Collector).IsZero() {
			return []error{errors.New("tracing.collector is set without tracing.otlpEndpoint: set both, or neither")}
		}
		return nil
	}
	var errs []error
	u, err := url.Parse(t.OTLPEndpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !validPort(u.Port()) || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || !brokerHostRE.MatchString(u.Hostname()) ||
		!strings.HasSuffix(u.Hostname(), ".svc."+clusterDomain) {
		return []error{fmt.Errorf("tracing.otlpEndpoint %q must be http(s)://<service>.<namespace>.svc.%s:<port>, the collector's OTLP/HTTP port in the broker's cluster domain", t.OTLPEndpoint, clusterDomain)}
	}
	for k := range t.Collector.Labels {
		if strings.TrimPrefix(k, "k8s:") == "io.kubernetes.pod.namespace" {
			errs = append(errs, fmt.Errorf("tracing.collector.labels: %q is not a pod label: name the namespace in tracing.collector.namespace", k))
		}
	}
	if t.Collector.Namespace == "" || len(t.Collector.Labels) == 0 {
		errs = append(errs, errors.New("tracing.collector: name the collector's pods (namespace, labels) so the run's policy can reach it"))
	} else if ns, _ := inClusterNamespace(u.Hostname()); ns != t.Collector.Namespace {
		errs = append(errs, fmt.Errorf("tracing.collector.namespace %q is not the endpoint's namespace %q: the run's policy would open the wrong pods", t.Collector.Namespace, ns))
	}
	return errs
}

// Broker is where the bridge connects, and what the CNP lets it reach.
type Broker struct {
	URL       string            `json:"url"`
	Namespace string            `json:"namespace"`
	Labels    map[string]string `json:"labels"`
	CASecret  string            `json:"caSecret"`
}

// EgressProxy is where a kubernetes-mode harness sends HTTPS, and what its NetworkPolicy lets it
// reach. DenyCIDRs are the proxy's own: addresses it never dials, beyond the non-public ones.
type EgressProxy struct {
	URL       string            `json:"url"`
	Namespace string            `json:"namespace"`
	Labels    map[string]string `json:"labels"`
	DenyCIDRs []string          `json:"denyCIDRs,omitempty"`
}

// The values of ModelConfig.Mode.
const (
	// ModelModeSecret: the harness calls the provider named by modelSecret with its key (3a R4).
	ModelModeSecret = "secret"
	// ModelModeGateway: the harness calls the model gateway with the run's own projected token, on its
	// data class's listener and its claim's alias (v4 step 4, GW3). No provider key enters the pod.
	ModelModeGateway = "gateway"
)

// ModelConfig is the run-controller's model mode.
type ModelConfig struct {
	Mode    string  `json:"mode,omitempty"`
	Gateway Gateway `json:"gateway,omitzero"`
}

// Gateway is the model gateway (agentgateway, maku-gateway) that gateway-mode runs call.
type Gateway struct {
	// URL is http://<service>.<namespace>.svc.<cluster-domain>, with no port or path: the port is the
	// run's data class's listener, the path its alias.
	URL   string       `json:"url,omitempty"`
	Ports GatewayPorts `json:"ports,omitzero"`
	// PodLabels selects the model gateway's proxy pods in each run's CiliumNetworkPolicy and
	// NetworkPolicy. Omitted, LoadConfig defaults it to gateway.networking.k8s.io/gateway-name=<service>.
	PodLabels map[string]string `json:"podLabels,omitempty"`
	// AudiencePrefix starts every token audience: <prefix>.<dataClass>.<alias>.
	AudiencePrefix string `json:"audiencePrefix,omitempty"`
	// Aliases are the aliases each listener serves (maku-gateway aliases.<class>'s keys): a run whose
	// alias its listener does not serve is refused before its pod exists.
	Aliases GatewayAliases `json:"aliases,omitzero"`
	// Vision are the aliases, per listener, that accept images (v5 Q16, C4): each one a subset of
	// Aliases. It decides only whether a run's screenshots reach its model (VisionFor).
	Vision GatewayAliases `json:"vision,omitzero"`
	// LightAlias is the alias the light jobs run on (CP12): an internal run's condenser summary
	// and a search implementer's child. Every non-empty listener must serve it, so no pod is
	// created with a dead LIGHT_BASE_URL.
	LightAlias string `json:"lightAlias,omitempty"`
	// Prices are an alias's USD per million tokens (Gemini plan A6), the served model's meter.prices
	// row: a run on a priced alias tells its harness, so OpenHands' own counter prices the model the
	// alias reaches and not GLM. An alias without one keeps the harness's defaults.
	Prices map[string]AliasPrice `json:"prices,omitempty"`
	// ServiceAccount is the run-controller's own, which the gateway-token-ttl preflight requests a
	// token for, at the longest run's lifetime (GW9).
	ServiceAccount ServiceAccountRef `json:"serviceAccount,omitzero"`
}

// ServiceAccountRef names a ServiceAccount.
type ServiceAccountRef struct {
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
}

// GatewayPorts are the listeners' ports, one per data class.
type GatewayPorts struct {
	Public   int `json:"public,omitempty"`
	Internal int `json:"internal,omitempty"`
}

// AliasPrice is one alias's input, output and cache-read rates, USD per million tokens, as decimal
// strings. CacheRead is optional: unset, the harness prices a cache read at the input rate.
type AliasPrice struct {
	Input     string `json:"input"`
	Output    string `json:"output"`
	CacheRead string `json:"cacheRead,omitempty"`
}

// GatewayAliases are the aliases served per data class.
type GatewayAliases struct {
	Public   []string `json:"public,omitempty"`
	Internal []string `json:"internal,omitempty"`
}

// Gateway reports whether runs call the model gateway.
func (c Config) Gateway() bool { return c.Model.Mode == ModelModeGateway }

// gatewayServiceName extracts the Service name from an in-cluster gateway URL
// (http://<service>.<namespace>.svc.<cluster-domain>), or "" when rawURL is not one.
func gatewayServiceName(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || !brokerHostRE.MatchString(u.Hostname()) {
		return ""
	}
	svc, _, _ := strings.Cut(u.Hostname(), ".")
	return svc
}

// modelPodLabels returns the pod labels that confine an in-cluster model egress rule in gateway
// mode. Secret-mode in-cluster stubs have no configured pod labels.
func (c Config) modelPodLabels() map[string]string {
	if !c.Gateway() {
		return nil
	}
	if len(c.Model.Gateway.PodLabels) > 0 {
		return c.Model.Gateway.PodLabels
	}
	if svc := gatewayServiceName(c.Model.Gateway.URL); svc != "" {
		return map[string]string{"gateway.networking.k8s.io/gateway-name": svc}
	}
	return nil
}

// aliasRE is a gateway alias: a path segment, and an audience's last label.
var aliasRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// priceRE is a non-negative decimal, such as 3.30 or 15.
var priceRE = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// audiencePrefixRE is dot-separated alias-like labels.
var audiencePrefixRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// model checks the model mode: modelSecret in secret mode; in gateway mode, the gateway's in-cluster
// URL, its ports, its audience prefix and its aliases, and no modelSecret.
func (c Config) model() []error {
	g := c.Model.Gateway
	switch c.Model.Mode {
	case ModelModeSecret:
		var errs []error
		if c.ModelSecret == "" {
			errs = append(errs, errors.New("modelSecret is required"))
		}
		if !reflect.ValueOf(g).IsZero() {
			errs = append(errs, errors.New("model.gateway is set but model.mode is secret: set model.mode gateway, or remove model.gateway"))
		}
		return errs
	case ModelModeGateway:
	default:
		return []error{fmt.Errorf("model.mode %q must be %q or %q", c.Model.Mode, ModelModeSecret, ModelModeGateway)}
	}
	var errs []error
	if c.ModelSecret != "" {
		errs = append(errs, errors.New("model.mode gateway and modelSecret: choose one (the gateway holds the keys)"))
	}
	u, err := url.Parse(g.URL)
	if err != nil || u.Scheme != "http" || u.Port() != "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || !brokerHostRE.MatchString(u.Hostname()) {
		errs = append(errs, fmt.Errorf("model.gateway.url %q must be http://<service>.<namespace>.svc.<cluster-domain>, with no port or path: the run's data class picks the port", g.URL))
	}
	for _, p := range []struct {
		class string
		port  int
	}{{"public", g.Ports.Public}, {"internal", g.Ports.Internal}} {
		if !validPort(strconv.Itoa(p.port)) {
			errs = append(errs, fmt.Errorf("model.gateway.ports.%s %d is not 1-65535", p.class, p.port))
		}
	}
	if !audiencePrefixRE.MatchString(g.AudiencePrefix) {
		errs = append(errs, fmt.Errorf("model.gateway.audiencePrefix %q must be dot-separated lowercase labels", g.AudiencePrefix))
	}
	for k := range g.PodLabels {
		if strings.TrimPrefix(k, "k8s:") == "io.kubernetes.pod.namespace" {
			errs = append(errs, fmt.Errorf("model.gateway.podLabels: %q is not a pod label: the namespace comes from model.gateway.url", k))
		}
	}
	if c.EffectiveRuntimeMode() != RuntimeModeSubstrate {
		if len(g.PodLabels) == 0 {
			errs = append(errs, errors.New("model.gateway.podLabels: name the gateway's pods so each run's policy selects only them"))
		}
		if g.ServiceAccount.Namespace == "" || g.ServiceAccount.Name == "" {
			errs = append(errs, errors.New("model.gateway.serviceAccount.namespace and .name are required: the run-controller's own ServiceAccount, for the gateway-token-ttl preflight"))
		}
	}
	if len(g.Aliases.Public) == 0 {
		errs = append(errs, errors.New("model.gateway.aliases.public is required: the aliases the gateway's public listener serves"))
	}
	for _, cl := range []struct {
		class   string
		aliases []string
	}{{"public", g.Aliases.Public}, {"internal", g.Aliases.Internal}} {
		for _, a := range cl.aliases {
			if !aliasRE.MatchString(a) {
				errs = append(errs, fmt.Errorf("model.gateway.aliases.%s: %q is not an alias", cl.class, a))
			}
		}
	}
	if !aliasRE.MatchString(g.LightAlias) {
		errs = append(errs, fmt.Errorf("model.gateway.lightAlias %q is not an alias", g.LightAlias))
	}
	for _, cl := range []struct {
		class   string
		aliases []string
	}{{"public", g.Aliases.Public}, {"internal", g.Aliases.Internal}} {
		if len(cl.aliases) > 0 && !slices.Contains(cl.aliases, g.LightAlias) {
			errs = append(errs, fmt.Errorf("model.gateway.lightAlias %s is not served on the %s listener (maku-gateway aliases.%s)", g.LightAlias, cl.class, cl.class))
		}
	}
	for a, p := range g.Prices {
		if !slices.Contains(g.Aliases.Public, a) && !slices.Contains(g.Aliases.Internal, a) {
			errs = append(errs, fmt.Errorf("model.gateway.prices.%s: no listener serves this alias", a))
		}
		for _, v := range []string{p.Input, p.Output} {
			if !priceRE.MatchString(v) {
				errs = append(errs, fmt.Errorf("model.gateway.prices.%s: %q is not a decimal USD per million tokens", a, v))
			}
		}
		if p.CacheRead != "" && !priceRE.MatchString(p.CacheRead) {
			errs = append(errs, fmt.Errorf("model.gateway.prices.%s: %q is not a decimal USD per million tokens", a, p.CacheRead))
		}
	}
	for _, cl := range []struct {
		class          string
		vision, served []string
	}{{"public", g.Vision.Public, g.Aliases.Public}, {"internal", g.Vision.Internal, g.Aliases.Internal}} {
		for _, a := range cl.vision {
			if !slices.Contains(cl.served, a) {
				errs = append(errs, fmt.Errorf("model.gateway.vision.%s: %q is not an alias the listener serves", cl.class, a))
			}
		}
	}
	return errs
}

// Port is URL's port (validated at load).
func (p EgressProxy) Port() int {
	u, err := url.Parse(p.URL)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(u.Port())
	return n
}

// DNS is the cluster DNS's namespace and pod labels.
type DNS struct {
	Namespace string            `json:"namespace"`
	Labels    map[string]string `json:"labels"`
}

// Images are the run pod's images, pinned by the chart.
type Images struct {
	Harness string `json:"harness"`
	Bridge  string `json:"bridge"`
	// Opencode is the opt-in OpenCode runner image, required when a run sets spec.harness: opencode.
	Opencode string `json:"opencode,omitempty"`
	// Codex is the opt-in Codex runner image, required when a run sets spec.harness: codex.
	Codex string `json:"codex,omitempty"`
	// Probe runs the preflight's netprobe pod: the run-controller's own image, required in
	// kubernetes mode.
	Probe string `json:"probe,omitempty"`
	// Browser is the maku-browser sidecar image (v5 Q16), required when a run sets spec.screenshots.
	Browser string `json:"browser,omitempty"`
	// Postgres and Redis are the service sidecar images, each required when a run asks for it.
	Postgres string `json:"postgres,omitempty"`
	Redis    string `json:"redis,omitempty"`
}

// For is the image of the harness called name, "" when it is not configured.
func (i Images) For(name string) string {
	switch name {
	case harness.OpenHands:
		return i.Harness
	case harness.OpenCode:
		return i.Opencode
	case harness.Codex:
		return i.Codex
	}
	return ""
}

// InstallEgress is the install set and its window. In networkPolicy kubernetes the egress proxy allows
// the set until the harness closes it or the window ends; in cilium mode the run's CNP holds it for the
// whole run, since a CNP cannot narrow itself on the pod's signal.
type InstallEgress struct {
	// Hosts are reached on 443 during the install. Unset: defaultInstallHosts.
	Hosts []string `json:"hosts,omitempty"`
	// HookProfiles are profiles whose hosts the install also reaches, for pre-commit's hook
	// environments, when the run does not request them for the whole run. Unset: pypi, npm and crates,
	// those of them egressProfiles configures.
	HookProfiles []string `json:"hookProfiles,omitempty"`
	// WindowSeconds is the install set's ceiling from the pod's creation: image pull, clone and the
	// install (agent-checks' bound, twice: tools, then hook environments) with a margin. Unset: 1200.
	WindowSeconds int `json:"windowSeconds,omitempty"`
}

// defaultInstallHosts are GitHub's release asset hosts, new then old assets, then sigstore's TUF
// repository: mise verifies the attestation a release carries (golangci-lint's, among others) through
// the trust root it fetches from there, and refuses the tool when the host is refused (#1175). The
// verification stays on; only the host joins the set, and closes with it. raw.githubusercontent.com
// is in no set: M1's install-phase raw calls were LiteLLM's price map at boot, which the harness images
// now read from their bundled copy (gcp-0 drill, 2026-11-27).
var defaultInstallHosts = []string{"release-assets.githubusercontent.com", "objects.githubusercontent.com", "tuf-repo-cdn.sigstore.dev"}

// installProfileHosts are hosts the install alone reaches, for a run that requests the profile: mise
// resolves a Java version from metadata at mise-java.jdx.dev, a host the maven profile's wrappers never
// need once the toolchain is in place, so it is not in the profile (open the whole run) but here
// (open during the install). The JDK itself comes from GitHub's release hosts.
var installProfileHosts = map[string][]string{"maven": {"mise-java.jdx.dev"}}

// installSpec names the design a warning points at.
const installSpec = "docs/superpowers/specs/2026-11-26-github-egress-tightening-design.md"

// EgressProfileKind values: when a profile's hosts are reachable (toolchain egress design D1).
const (
	// EgressProfileRun is open for the whole run (in EgressAnnotation / CNP).
	EgressProfileRun = "run"
	// EgressProfileInstall is open only during the install window (in EgressInstallAnnotation,
	// never in EgressAnnotation; omitted in cilium mode, D6).
	EgressProfileInstall = "install"
)

// MaxRunEgressProfiles is the most run-kind profiles one AgentRun may request (D1).
const MaxRunEgressProfiles = 4

// EgressProfile is one named egress profile in runctl's config (D1). It decodes either as a bare
// list of hosts (kind "run", the legacy shape) or as an object {kind, hosts}.
type EgressProfile struct {
	Kind  string   `json:"kind,omitempty"`
	Hosts []string `json:"hosts"`
}

// EffectiveKind is the profile's kind, defaulting empty to EgressProfileRun.
func (p EgressProfile) EffectiveKind() string {
	return cmp.Or(p.Kind, EgressProfileRun)
}

// UnmarshalJSON accepts either a JSON array of host strings (kind "run") or an object {kind, hosts}.
func (p *EgressProfile) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var hosts []string
		if err := json.Unmarshal(trimmed, &hosts); err != nil {
			return err
		}
		*p = EgressProfile{Kind: EgressProfileRun, Hosts: hosts}
		return nil
	}
	type rawProfile struct {
		Kind  string   `json:"kind,omitempty"`
		Hosts []string `json:"hosts"`
	}
	var raw rawProfile
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	*p = EgressProfile{Kind: cmp.Or(raw.Kind, EgressProfileRun), Hosts: raw.Hosts}
	return nil
}

// MarshalJSON writes a bare host list for run-kind profiles and an object for install-kind profiles.
func (p EgressProfile) MarshalJSON() ([]byte, error) {
	if p.EffectiveKind() == EgressProfileRun {
		return json.Marshal(p.Hosts)
	}
	type rawProfile struct {
		Kind  string   `json:"kind,omitempty"`
		Hosts []string `json:"hosts"`
	}
	return json.Marshal(rawProfile(p))
}

// profileNameRE is the name pattern for egress profiles, matching AgentRunEgressProfile.
var profileNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// hostRE is a DNS name: what an install host must be (no port, no scheme).
var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// defaultProfiles are the composition's _EGRESS_PROFILES (crossplane-configuration v0.9.17) plus
// RC7's Go archive host, minus GitHub's release and raw hosts (which only the install reaches), plus
// the built-in install-only profiles (toolchain egress design D2).
var defaultProfiles = map[string]EgressProfile{
	// git and the forge API for the whole run; GitHub's release and raw hosts are defaultInstallHosts.
	"github": {Kind: EgressProfileRun, Hosts: []string{"github.com", "api.github.com"}},
	"pypi":   {Kind: EgressProfileRun, Hosts: []string{"pypi.org", "files.pythonhosted.org"}},
	"npm":    {Kind: EgressProfileRun, Hosts: []string{"registry.npmjs.org"}},
	// vuln.go.dev is govulncheck's database. storage.googleapis.com is where proxy.golang.org redirects
	// a large module's zip and a toolchain module (golang.org/toolchain, the go command's toolchain
	// switch), both verified against sum.golang.org. The proxy matches a host, never a path, so the
	// whole of it is open to a run with this profile, not only /proxy-golang-org-prod/: any public
	// object on Google Cloud Storage, the same class of reach as pypi's files host.
	"golang": {Kind: EgressProfileRun, Hosts: []string{"proxy.golang.org", "sum.golang.org", "dl.google.com", "vuln.go.dev", "storage.googleapis.com"}},
	"crates": {Kind: EgressProfileRun, Hosts: []string{"index.crates.io", "static.crates.io"}},
	// Developer review gap 2 (owner decision D2): Maven Central, and Gradle's plugin portal and
	// distributions, which the Maven and Gradle wrappers download; Node's release host, where mise
	// installs Node from. Reviewed by the platform; none is a GitHub host (Maku #742).
	"maven": {Kind: EgressProfileRun, Hosts: []string{"repo.maven.apache.org", "repo1.maven.org", "plugins.gradle.org", "plugins-artifacts.gradle.org", "services.gradle.org", "downloads.gradle.org"}},
	// unofficial-builds.nodejs.org serves precompiled musl Node tarballs and SHASUMS256.txt for
	// Alpine sandboxes (maku-opencode) when MISE_ALL_COMPILE=0; nodejs.org serves dist/index.json.
	"node": {Kind: EgressProfileRun, Hosts: []string{"nodejs.org", "unofficial-builds.nodejs.org"}},
	// Built-in install-only profiles (toolchain egress design D2): reachable only during the install
	// window in kubernetes mode, never by the agent, and omitted in cilium mode (D6).
	"terraform": {Kind: EgressProfileInstall, Hosts: []string{"releases.hashicorp.com", "registry.terraform.io"}},
	"opentofu":  {Kind: EgressProfileInstall, Hosts: []string{"registry.opentofu.org"}},
	"jsdelivr":  {Kind: EgressProfileInstall, Hosts: []string{"cdn.jsdelivr.net"}},
}

// The broker host must be the fully qualified service name: the pod's ndots:1 resolver
// would otherwise try search-path expansions that the CNP's DNS allowlist refuses.
var brokerHostRE = regexp.MustCompile(`^[a-z0-9-]+\.[a-z0-9-]+\.svc\.[a-z0-9.-]+$`)

// LoadConfig reads, strictly decodes, defaults and validates the file at path.
func LoadConfig(path string) (Config, error) {
	var c Config
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	if err := refuseRemoved(raw); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	if err := yaml.UnmarshalStrict(raw, &c); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	if c.EgressProfiles == nil {
		c.EgressProfiles = defaultProfiles
	}
	if c.InstallEgress.Hosts == nil {
		c.InstallEgress.Hosts = slices.Clone(defaultInstallHosts)
	}
	if c.InstallEgress.HookProfiles == nil { // the defaults the profiles configure: an override may drop some
		for _, p := range []string{"pypi", "npm", "crates"} {
			if _, ok := c.EgressProfiles[p]; ok {
				c.InstallEgress.HookProfiles = append(c.InstallEgress.HookProfiles, p)
			}
		}
	}
	if c.InstallEgress.WindowSeconds == 0 {
		c.InstallEgress.WindowSeconds = 1200
	}
	if c.NetworkPolicy == "" {
		c.NetworkPolicy = NetworkPolicyCilium
	}
	if c.DNS.Namespace == "" && len(c.DNS.Labels) == 0 {
		c.DNS = DNS{Namespace: "kube-system", Labels: map[string]string{"k8s-app": "kube-dns"}}
	}
	c.Model.Mode = cmp.Or(c.Model.Mode, ModelModeSecret)
	c.Browser.applyDefaults()
	c.Services.applyDefaults()
	if c.Gateway() {
		g := &c.Model.Gateway
		g.Ports.Public, g.Ports.Internal = cmp.Or(g.Ports.Public, 8080), cmp.Or(g.Ports.Internal, 8081)
		g.AudiencePrefix = cmp.Or(g.AudiencePrefix, "maku-gateway")
		g.LightAlias = cmp.Or(g.LightAlias, "tier-light")
		if g.PodLabels == nil {
			if svc := gatewayServiceName(g.URL); svc != "" {
				g.PodLabels = map[string]string{"gateway.networking.k8s.io/gateway-name": svc}
			}
		}
	}
	if c.EffectiveRuntimeMode() == RuntimeModeSubstrate {
		c.Substrate.applyDefaults()
	}
	if err := c.validate(); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

// EffectiveRuntimeMode returns c.RuntimeMode, defaulting empty to RuntimeModePod.
func (c Config) EffectiveRuntimeMode() string {
	return cmp.Or(c.RuntimeMode, RuntimeModePod)
}

func (c Config) validate() error {
	var errs []error
	req := func(name, v string) {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	switch c.EffectiveRuntimeMode() {
	case RuntimeModePod:
		if !reflect.ValueOf(c.Substrate).IsZero() {
			errs = append(errs, errors.New("substrate is set but runtimeMode is pod: set runtimeMode substrate, or remove substrate"))
		}
		switch c.NetworkPolicy {
		case NetworkPolicyCilium, NetworkPolicyNone:
		case NetworkPolicyKubernetes:
			errs = append(errs, c.egressProxy()...)
		default:
			errs = append(errs, fmt.Errorf("networkPolicy %q must be %q, %q or %q", c.NetworkPolicy, NetworkPolicyCilium, NetworkPolicyKubernetes, NetworkPolicyNone))
		}
		req("broker.namespace", c.Broker.Namespace)
		req("broker.caSecret", c.Broker.CASecret)
		req("images.bridge", c.Images.Bridge)
		u, err := url.Parse(c.Broker.URL)
		switch {
		case err != nil || u.Scheme != "https" || u.Hostname() == "":
			errs = append(errs, fmt.Errorf("broker.url %q must be an https URL", c.Broker.URL))
		case !brokerHostRE.MatchString(u.Hostname()):
			errs = append(errs, fmt.Errorf("broker.url host %q must be <service>.<namespace>.svc.<cluster-domain>, e.g. room-broker.agent-platform.svc.cluster.local", u.Hostname()))
		}
		if len(c.Broker.Labels) == 0 {
			errs = append(errs, errors.New("broker.labels: the CNP needs at least one to select the broker"))
		}
	case RuntimeModeSubstrate:
		errs = append(errs, c.validateSubstrate()...)
	default:
		errs = append(errs, fmt.Errorf("runtimeMode %q must be %q or %q", c.RuntimeMode, RuntimeModePod, RuntimeModeSubstrate))
	}
	req("namespace", c.Namespace)
	errs = append(errs, c.model()...)
	req("images.harness", c.Images.Harness)
	if err := runwatch.ValidatePrefix(c.NamePrefix); err != nil {
		errs = append(errs, err)
	}
	if c.Broker.URL != "" {
		errs = append(errs, c.roomToolsURL()...)
		errs = append(errs, c.Tracing.validate(c.clusterDomain())...)
		errs = append(errs, c.ClusterTools.validate(c.clusterDomain(), c.Model.Gateway.AudiencePrefix)...)
	} else if c.EffectiveRuntimeMode() == RuntimeModeSubstrate {
		errs = append(errs, c.substrateRoomToolsURL()...)
	}
	errs = append(errs, c.Browser.validate()...)
	if len(c.EgressProfiles["github"].Hosts) == 0 {
		errs = append(errs, errors.New("egressProfiles.github is required: every run clones from GitHub"))
	} else if c.EgressProfiles["github"].EffectiveKind() != EgressProfileRun {
		errs = append(errs, errors.New("egressProfiles.github must have kind \"run\""))
	}
	for name, ep := range c.EgressProfiles {
		if !profileNameRE.MatchString(name) {
			errs = append(errs, fmt.Errorf("egressProfiles.%s: name must match %s", name, profileNameRE.String()))
		}
		switch ep.EffectiveKind() {
		case EgressProfileRun, EgressProfileInstall:
		default:
			errs = append(errs, fmt.Errorf("egressProfiles.%s: kind %q must be %q or %q", name, ep.Kind, EgressProfileRun, EgressProfileInstall))
		}
		for _, h := range ep.Hosts {
			if !hostRE.MatchString(h) {
				errs = append(errs, fmt.Errorf("egressProfiles.%s: %q is not a host name", name, h))
			}
		}
	}
	errs = append(errs, c.installEgress()...)
	return errors.Join(errs...)
}

// installEgress checks the install set: names without a port, configured hook profiles, a positive
// window.
func (c Config) installEgress() []error {
	var errs []error
	for _, h := range c.InstallEgress.Hosts {
		if !hostRE.MatchString(h) {
			errs = append(errs, fmt.Errorf("installEgress.hosts: %q is not a host name (no scheme, no port: the install reaches it on 443)", h))
		}
	}
	for _, p := range c.InstallEgress.HookProfiles {
		if _, ok := c.EgressProfiles[p]; !ok {
			errs = append(errs, fmt.Errorf("installEgress.hookProfiles: profile %q is not configured", p))
		}
	}
	if c.InstallEgress.WindowSeconds < 0 {
		errs = append(errs, fmt.Errorf("installEgress.windowSeconds %d must be positive", c.InstallEgress.WindowSeconds))
	}
	return errs
}

// Warnings are what a valid config should still change: an install set host listed in the github
// profile stays open for the whole run.
func (c Config) Warnings() []string {
	var out []string
	var open []string
	for _, h := range c.InstallEgress.Hosts {
		if slices.Contains(c.EgressProfiles["github"].Hosts, h) {
			open = append(open, h)
		}
	}
	if len(open) > 0 {
		out = append(out, fmt.Sprintf("egressProfiles.github lists %s: every run reaches them for its whole run, not only while its toolchain installs. Drop them from the github profile (%s)",
			strings.Join(open, ", "), installSpec))
	}
	if c.EffectiveRuntimeMode() == RuntimeModeSubstrate {
		out = append(out, c.substrateWarnings()...)
	}
	return out
}

// egressProxy checks kubernetes mode's proxy and DNS: an http URL with a port on a fully qualified
// in-cluster Service name, and the selectors a run's NetworkPolicy needs.
func (c Config) egressProxy() []error {
	var errs []error
	p := c.EgressProxy
	u, err := url.Parse(p.URL)
	if err != nil || u.Scheme != "http" || !validPort(u.Port()) || u.User != nil || (u.Path != "" && u.Path != "/") || !brokerHostRE.MatchString(u.Hostname()) {
		errs = append(errs, fmt.Errorf("egressProxy.url %q must be http://<service>.<namespace>.svc.<cluster-domain>:<port>: networkPolicy kubernetes sends every run's HTTPS through it", p.URL))
	}
	if p.Namespace == "" || len(p.Labels) == 0 {
		errs = append(errs, errors.New("egressProxy.namespace and egressProxy.labels are required: a run's NetworkPolicy selects the proxy by them"))
	}
	for _, cidr := range p.DenyCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			errs = append(errs, fmt.Errorf("egressProxy.denyCIDRs: %q is not a CIDR", cidr))
		}
	}
	if c.DNS.Namespace == "" || len(c.DNS.Labels) == 0 {
		errs = append(errs, errors.New("dns.namespace and dns.labels are required together"))
	}
	if c.Images.Probe == "" {
		errs = append(errs, errors.New("images.probe is required with egressProxy: the preflight's probe pod proves the CNI enforces NetworkPolicy"))
	}
	return errs
}

// clusterDomain is broker.url's domain, after .svc. (validated at load).
func (c Config) clusterDomain() string {
	_, d, _ := strings.Cut(brokerHost(c), ".svc.")
	return d
}

// roomToolsURL checks roomToolsURL: the broker's own host, so the run CNP's broker rule and DNS
// allowlist cover it, and a path, the MCP endpoint. http is for an in-cluster listener with no TLS.
func (c Config) roomToolsURL() []error {
	if c.RoomToolsURL == "" {
		return nil
	}
	b, _ := url.Parse(c.Broker.URL)
	u, err := url.Parse(c.RoomToolsURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || (u.Port() != "" && !validPort(u.Port())) || u.User != nil || u.Path == "" || u.Path == "/" ||
		b == nil || u.Hostname() != b.Hostname() || !brokerHostRE.MatchString(u.Hostname()) {
		return []error{fmt.Errorf("roomToolsURL %q must be an http(s) URL with a path on broker.url's host", c.RoomToolsURL)}
	}
	return nil
}

// roomToolsPort is roomToolsURL's port, by its scheme when the URL names none.
func (c Config) roomToolsPort() int {
	u, _ := url.Parse(c.RoomToolsURL) // validated at load
	if p, err := strconv.Atoi(u.Port()); err == nil {
		return p
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// RunID is the run's C2 id, or "" for a name this controller does not own.
func (c Config) RunID(r *v1alpha1.AgentRun) string {
	id, ok := strings.CutPrefix(r.Name, c.NamePrefix)
	if !ok || !envelope.ValidID(id) {
		return ""
	}
	return id
}

// harnessOf is r's effective harness: explicit spec.harness when set, else opencode when
// images.opencode is configured (unless spec.image overrides the OpenHands image), else openhands.
func (c Config) harnessOf(r *v1alpha1.AgentRun) string {
	if r.Spec.Harness != "" {
		return r.Spec.Harness
	}
	if c.Images.Opencode != "" && r.Spec.Image == "" {
		return harness.OpenCode
	}
	return harness.OpenHands
}

// agentHarness is r's AGENT_HARNESS: its effective harness, or "" for OpenHands, whose run carries none.
func (c Config) agentHarness(r *v1alpha1.AgentRun) string {
	if h := c.harnessOf(r); h != harness.OpenHands {
		return h
	}
	return ""
}

// ephemeral reports whether r's harness keeps its conversation in its process only.
func (c Config) ephemeral(r *v1alpha1.AgentRun) bool {
	h, _ := harness.ByName(c.harnessOf(r))
	return h.Ephemeral
}

// Invalid says why the controller refuses r, or "" when it accepts it (3a R6, R7).
func (c Config) Invalid(r *v1alpha1.AgentRun) string {
	switch {
	case c.RunID(r) == "":
		return fmt.Sprintf("the name must be namePrefix %q followed by 8 characters of [a-z2-7]", c.NamePrefix)
	case r.Namespace != c.Namespace:
		return fmt.Sprintf("runs live in namespace %q", c.Namespace)
	case r.Spec.Suspendable && c.EffectiveRuntimeMode() != RuntimeModeSubstrate:
		return "spec.suspendable runs need cloud-native-ref's runtime"
	case r.Spec.Suspendable && c.ephemeral(r):
		return fmt.Sprintf("spec.suspendable: a run on %s cannot be suspended, its conversation ends with its pod", c.harnessOf(r))
	case r.Spec.MeteredBy == "gateway" && !c.Gateway():
		return "spec.meteredBy gateway needs model.mode gateway: in model.mode secret the run makes no ar_agent series, so the factory's meter would price it at $0"
	case r.Spec.DataClass == "internal" && !c.Gateway():
		return "spec.dataClass internal needs the model gateway, which this runtime does not have"
	case r.Spec.DataClass == "internal" && len(c.Model.Gateway.Aliases.Internal) == 0:
		return "spec.dataClass internal needs the model gateway's internal listener, which this runtime does not serve: set model.gateway.aliases.internal"
	case c.EffectiveRuntimeMode() != RuntimeModeSubstrate && c.RuntimeClassName == "" && !c.AllowUnsandboxed:
		return "runtimeClassName is empty and allowUnsandboxed is false: refusing to run unsandboxed"
	case r.Spec.Harness != "" && c.Images.For(r.Spec.Harness) == "":
		h, _ := harness.ByName(r.Spec.Harness)
		return fmt.Sprintf("spec.harness %s needs images.%s configured", r.Spec.Harness, h.ImageKey)
	case screenshotsOn(r) && r.Spec.Role != "implementer" && r.Spec.Role != "tester":
		return "spec.screenshots is for an implementer or tester run only (v5 Q16, VS5)"
	case screenshotsOn(r) && c.Images.Browser == "":
		return "spec.screenshots needs images.browser configured"
	case slices.Contains(r.Spec.Services, "postgres") && c.Images.Postgres == "":
		return "spec.services postgres needs images.postgres configured"
	case slices.Contains(r.Spec.Services, "redis") && c.Images.Redis == "":
		return "spec.services redis needs images.redis configured"
	case r.Spec.Image != "" && r.Spec.Harness != "" && r.Spec.Harness != harness.OpenHands:
		return fmt.Sprintf("spec.image replaces the OpenHands harness image: a run with spec.harness %s takes none", r.Spec.Harness)
	case r.Spec.Image != "" && !slices.ContainsFunc(c.Runtime.AllowedImages, func(p string) bool { return p != "" && strings.HasPrefix(r.Spec.Image, p) }):
		return fmt.Sprintf("spec.image %s is under no runtime.allowedImages prefix", r.Spec.Image)
	}
	if c.Gateway() {
		if why := c.gatewayInvalid(r); why != "" {
			return why
		}
	}
	if scoperRun(r) && c.RoomToolsURL == "" {
		return "a scoper hands off with room_handoff: set broker.roomTools.auth tokenreview"
	}
	if scoperRun(r) && r.Spec.RoomRef == "" { // the harness gets MCP only for a run with a room (Pod)
		return "a scoper hands off with room_handoff: it needs a room (spec.roomRef)"
	}
	if why := invalidManifest(r); why != "" {
		return why
	}
	runProfiles := 0
	for _, p := range r.Spec.Egress.Profiles {
		ep, ok := c.EgressProfiles[string(p)]
		if !ok {
			return fmt.Sprintf("spec.egress.profiles: profile %q is not configured", p)
		}
		if ep.EffectiveKind() == EgressProfileRun {
			runProfiles++
		}
	}
	if runProfiles > MaxRunEgressProfiles {
		return fmt.Sprintf("spec.egress.profiles: at most %d run profiles (got %d)", MaxRunEgressProfiles, runProfiles)
	}
	return ""
}

// scoperRun is a triager whose brief opens with the factory's scoper marker (harness roles HR2).
func scoperRun(r *v1alpha1.AgentRun) bool {
	return r.Spec.Role == "triager" && strings.HasPrefix(r.Spec.Task.Text, runs.ScoperMarkerPrefix)
}

// PerRun is that each run mounts its own token Secret: no laptop PAT is configured.
func (c Config) PerRun() bool { return c.GitSecret == "" }

// GitSecretFor is the git Secret run mounts: the run's own, <run name>-git, whatever the role (the
// factory minted it for that role), or the laptop's one PAT, gitSecret, which every role shares.
func (c Config) GitSecretFor(r *v1alpha1.AgentRun) string {
	if c.PerRun() {
		return runwatch.RunTokenSecret(r.Name)
	}
	return c.GitSecret
}

// removedKeys are the shared-token keys removed in v4 step 8, each with what replaced it.
var removedKeys = [][2]string{
	{"gitTokens", "each run mounts its own token; drop the key"},
	{"gitReadSecret", "each run mounts its own token, minted for its role; drop the key"},
	{"unsafeSharedGitToken", "a laptop's one PAT is gitSecret alone"},
}

// refuseRemoved names each removed key raw sets, so a stale file fails on what it meant rather
// than on an unknown field.
func refuseRemoved(raw []byte) error {
	var top map[string]any
	if yaml.Unmarshal(raw, &top) != nil {
		return nil // the strict decode reports it
	}
	var errs []error
	for _, k := range removedKeys {
		if _, ok := top[k[0]]; ok {
			errs = append(errs, fmt.Errorf("%s was removed in v4 step 8: %s (https://maku.build/docs/operate/upgrading/#the-shared-git-token)", k[0], k[1]))
		}
	}
	return errors.Join(errs...)
}

// ForgeAPIHost is GitHub's API, which a run annotated forge-api: deny never reaches (HR36): it reads
// forge text through forge_read, and git keeps github.com.
const ForgeAPIHost = "api.github.com"

// forgeAPIDenied reports whether the factory annotated r forge-api: deny (hardening mode enforce).
func forgeAPIDenied(r *v1alpha1.AgentRun) bool {
	return r.Annotations[runwatch.ForgeAPIAnnotation] == runwatch.ForgeAPIDeny
}

// FQDNs are the hosts the run may reach on 443: github, then its run-kind profiles, deduplicated,
// without ForgeAPIHost for a run annotated forge-api: deny. Install-kind profiles never enter FQDNs
// (D1). Both the CNP and the egress proxy's allow-list derive from it.
func (c Config) FQDNs(r *v1alpha1.AgentRun) []string {
	out := slices.Clone(c.EgressProfiles["github"].Hosts)
	for _, p := range r.Spec.Egress.Profiles {
		ep := c.EgressProfiles[string(p)]
		if ep.EffectiveKind() != EgressProfileRun {
			continue
		}
		for _, h := range ep.Hosts {
			out = addUnique(out, h)
		}
	}
	if forgeAPIDenied(r) {
		out = slices.DeleteFunc(out, func(h string) bool { return strings.EqualFold(h, ForgeAPIHost) })
	}
	return out
}

// InstallFQDNs are the hosts a check-enabled run reaches while its toolchain installs: the install
// hosts, its hook profiles' hosts, the install-only hosts of requested run profiles, and (outside
// cilium mode, D6) the hosts of requested install-kind profiles (D1), less any the run reaches for
// its whole run. A run without checks installs nothing and has none.
func (c Config) InstallFQDNs(r *v1alpha1.AgentRun) []string {
	if !r.Spec.Loop.Checks {
		return nil
	}
	run := c.FQDNs(r)
	var out []string
	add := func(h string) {
		if !slices.Contains(run, h) {
			out = addUnique(out, h)
		}
	}
	for _, h := range c.InstallEgress.Hosts {
		add(h)
	}
	for _, p := range c.InstallEgress.HookProfiles {
		for _, h := range c.EgressProfiles[p].Hosts {
			add(h)
		}
	}
	for _, p := range r.Spec.Egress.Profiles {
		for _, h := range installProfileHosts[string(p)] {
			add(h)
		}
		if c.NetworkPolicy != NetworkPolicyCilium {
			if ep, ok := c.EgressProfiles[string(p)]; ok && ep.EffectiveKind() == EgressProfileInstall {
				for _, h := range ep.Hosts {
					add(h)
				}
			}
		}
	}
	return out
}

// OmittedInstallProfiles returns the install-kind profiles r requested that cilium mode leaves out
// (D6): a CNP cannot narrow itself when the install window closes, so install profiles are not opened
// in cilium mode.
func (c Config) OmittedInstallProfiles(r *v1alpha1.AgentRun) []string {
	if c.NetworkPolicy != NetworkPolicyCilium {
		return nil
	}
	var out []string
	for _, p := range r.Spec.Egress.Profiles {
		if ep, ok := c.EgressProfiles[string(p)]; ok && ep.EffectiveKind() == EgressProfileInstall {
			out = append(out, string(p))
		}
	}
	return out
}

// addUnique appends h unless list already holds it.
func addUnique(list []string, h string) []string {
	if slices.Contains(list, h) {
		return list
	}
	return append(list, h)
}

// Model is the provider the harness calls directly (3a R4), from modelSecret. Judge is the
// optional judge_model: the completion judge's model on the same endpoint, "" for the run's own.
// In gateway mode (GatewayModel), Name and Judge are the run's aliases, and JudgeBaseURL the judge
// alias's path on the same listener.
// Model is the run's model: its endpoint, name, the gateway listener's host and port, the judge's
// endpoint when a judge runs, and the light alias's when the run can use it (CP12).
type Model struct {
	BaseURL, Name, Host, Judge string
	JudgeBaseURL               string
	Light, LightBaseURL        string
	Port                       int
	// Aliases are the aliases the run's listener serves, and Price the run's alias's rates when
	// model.gateway.prices names it: gateway mode only (Gemini plan A5, A6).
	Aliases []string
	Price   *AliasPrice
}

// defaultAlias is spec.model's CRD default.
const defaultAlias = "agent-default"

// class is the run's data class, public unless internal: the gateway listener and the audience's middle label.
func class(r *v1alpha1.AgentRun) string {
	if r.Spec.DataClass == "internal" {
		return "internal"
	}
	return "public"
}

// alias is the run's model alias, its CRD default when unset.
func alias(r *v1alpha1.AgentRun) string { return cmp.Or(r.Spec.Model, defaultAlias) }

// lightOn: the run can spend the light alias (CP12) — an internal run, or an implementer with
// search on: the condenser (CP6) and the search child (CP7) then run on it.
func lightOn(r *v1alpha1.AgentRun) bool {
	return class(r) == "internal" || (r.Spec.Loop.Search && r.Spec.Role == "implementer")
}

// GatewayModel is a gateway-mode run's model: the gateway's listener for the run's data class, under
// /m/<alias>/v1 for the run's alias, its judge's and the light alias's (GW5, CP12). Host and Port are
// the listener's, so the run's policies admit the gateway's namespace on it as for any in-cluster model.
func (c Config) GatewayModel(r *v1alpha1.AgentRun) Model {
	g := c.Model.Gateway
	u, _ := url.Parse(g.URL) // validated at load
	port := g.Ports.Public
	if class(r) == "internal" {
		port = g.Ports.Internal
	}
	base := fmt.Sprintf("http://%s:%d/m/", u.Hostname(), port)
	served := g.Aliases.Public
	if class(r) == "internal" {
		served = g.Aliases.Internal
	}
	m := Model{BaseURL: base + alias(r) + "/v1", Name: alias(r), Host: u.Hostname(), Port: port, Aliases: served}
	if p, ok := g.Prices[alias(r)]; ok {
		m.Price = &p
	}
	if lightOn(r) {
		m.Light, m.LightBaseURL = g.LightAlias, base+g.LightAlias+"/v1"
	}
	if j := r.Spec.Loop.JudgeModel; j != "" {
		m.Judge, m.JudgeBaseURL = j, base+j+"/v1"
	}
	return m
}

// audience is a gateway token's audience for alias on the run's listener: <prefix>.<class>.<alias> (GW3).
func (c Config) audience(r *v1alpha1.AgentRun, alias string) string {
	return c.Model.Gateway.AudiencePrefix + "." + class(r) + "." + alias
}

// gatewayInvalid refuses a gateway-mode run whose alias, or judge alias, its listener does not serve (GW6).
func (c Config) gatewayInvalid(r *v1alpha1.AgentRun) string {
	served := c.Model.Gateway.Aliases.Public
	if class(r) == "internal" {
		served = c.Model.Gateway.Aliases.Internal
	}
	for _, a := range []struct{ field, alias string }{{"spec.model", alias(r)}, {"spec.loop.judgeModel", r.Spec.Loop.JudgeModel}} {
		if a.alias != "" && !slices.Contains(served, a.alias) {
			return fmt.Sprintf("%s %s is not served on the %s listener (maku-gateway aliases.%s)", a.field, a.alias, class(r), class(r))
		}
	}
	return ""
}

const defaultBaseURL = "https://api.anthropic.com/v1"

// ModelFrom reads modelSecret's data: api_key and model required, base_url defaulted, judge_model
// optional.
func ModelFrom(data map[string][]byte) (Model, error) {
	if len(data["api_key"]) == 0 {
		return Model{}, errors.New("modelSecret has no api_key")
	}
	m := Model{BaseURL: strings.TrimSpace(string(data["base_url"])), Name: strings.TrimSpace(string(data["model"])),
		Judge: strings.TrimSpace(string(data["judge_model"]))}
	if m.Name == "" {
		return Model{}, errors.New("modelSecret has no model")
	}
	if m.BaseURL == "" {
		m.BaseURL = defaultBaseURL
	}
	u, err := url.Parse(m.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return Model{}, fmt.Errorf("modelSecret base_url %q is not an http(s) URL", m.BaseURL)
	}
	// Plain http would send the provider key in cleartext and open port 80: only an in-cluster
	// service (a stub, a gateway) may be reached that way, by its fully qualified name: the run's
	// DNS allowlist cannot resolve a short <svc>.<ns>.svc, which only a search domain completes.
	if u.Scheme == "http" && !brokerHostRE.MatchString(u.Hostname()) {
		return Model{}, fmt.Errorf("modelSecret base_url %q: http is only allowed for an in-cluster service, as <service>.<namespace>.svc.<cluster-domain>; use https otherwise", m.BaseURL)
	}
	m.Host, m.Port = u.Hostname(), 443
	if u.Scheme == "http" {
		m.Port = 80
	}
	if p := u.Port(); p != "" {
		if !validPort(p) {
			return Model{}, fmt.Errorf("modelSecret base_url %q: port %s is not 1-65535", m.BaseURL, p)
		}
		m.Port, _ = strconv.Atoi(p)
	}
	return m, nil
}

// validPort is a TCP port, 1-65535: every port that reaches a NetworkPolicy is checked once, here.
func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= math.MaxUint16
}
