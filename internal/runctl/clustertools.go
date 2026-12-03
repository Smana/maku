// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
)

// ClusterTools is the opt-in second MCP server: a gateway that federates read-only tools and
// authorizes each call itself. A run whose role and data class are both listed, and which has a
// room, gets the server with its own token of audience <audiencePrefix>.<role>.<class>.
type ClusterTools struct {
	// URL is the gateway's MCP endpoint, http(s)://<service>.<namespace>.svc.<cluster-domain>:<port>/<path>.
	URL string `json:"url,omitempty"`
	// AudiencePrefix starts the token's audience. It is never the model gateway's.
	AudiencePrefix string `json:"audiencePrefix,omitempty"`
	// Roles and Classes select the runs: both must hold the run's.
	Roles   []string `json:"roles,omitempty"`
	Classes []string `json:"classes,omitempty"`
	// Gateway selects the gateway's pods in each matching run's policy.
	Gateway ClusterToolsGateway `json:"gateway,omitzero"`
	// ReadOnlyTools are the tool names as the gateway serves them. Any other tool stays mcp.write.
	ReadOnlyTools []string `json:"readOnlyTools,omitempty"`
}

// ClusterToolsGateway is where a matching run's egress is opened.
type ClusterToolsGateway struct {
	Namespace string            `json:"namespace,omitempty"`
	PodLabels map[string]string `json:"podLabels,omitempty"`
	Port      int               `json:"port,omitempty"`
}

const mcpClusterServer = "cluster"

var clusterToolRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (t ClusterTools) enabled() bool { return !reflect.ValueOf(t).IsZero() }

func (t ClusterTools) host() string {
	u, _ := url.Parse(t.URL)
	return u.Hostname()
}

func (t ClusterTools) validate(clusterDomain, modelPrefix string) []error {
	if !t.enabled() {
		return nil
	}
	var errs []error
	u, err := url.Parse(t.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !validPort(u.Port()) || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Path == "" || u.Path == "/" || !brokerHostRE.MatchString(u.Hostname()) ||
		!strings.HasSuffix(u.Hostname(), ".svc."+clusterDomain) {
		return []error{fmt.Errorf("clusterTools.url %q must be http(s)://<service>.<namespace>.svc.%s:<port>/<path>: runs reach the gateway in the cluster only", t.URL, clusterDomain)}
	}
	switch {
	case !audiencePrefixRE.MatchString(t.AudiencePrefix):
		errs = append(errs, fmt.Errorf("clusterTools.audiencePrefix %q must be dot-separated lowercase labels", t.AudiencePrefix))
	case t.AudiencePrefix == modelPrefix:
		errs = append(errs, fmt.Errorf("clusterTools.audiencePrefix %q is the model gateway's: a tool token would open a model listener", t.AudiencePrefix))
	}
	if len(t.Roles) == 0 {
		errs = append(errs, errors.New("clusterTools.roles is empty: name the roles that get the server"))
	}
	for _, r := range t.Roles {
		if !aliasRE.MatchString(r) {
			errs = append(errs, fmt.Errorf("clusterTools.roles: %q is not a role name", r))
		}
	}
	if len(t.Classes) == 0 {
		errs = append(errs, errors.New("clusterTools.classes is empty: name the data classes that get the server"))
	}
	for _, c := range t.Classes {
		if c != "public" && c != "internal" {
			errs = append(errs, fmt.Errorf("clusterTools.classes: %q is not public or internal", c))
		}
	}
	g := t.Gateway
	for k := range g.PodLabels {
		if strings.TrimPrefix(k, "k8s:") == "io.kubernetes.pod.namespace" {
			errs = append(errs, fmt.Errorf("clusterTools.gateway.podLabels: %q is not a pod label: name the namespace in clusterTools.gateway.namespace", k))
		}
	}
	if len(g.PodLabels) == 0 {
		errs = append(errs, errors.New("clusterTools.gateway.podLabels: name the gateway's pods so each run's policy selects only them"))
	}
	if ns, _ := inClusterNamespace(u.Hostname()); ns != g.Namespace {
		errs = append(errs, fmt.Errorf("clusterTools.gateway.namespace %q is not the url's namespace %q: the run's policy would open the wrong pods", g.Namespace, ns))
	}
	if !validPort(strconv.Itoa(g.Port)) {
		errs = append(errs, fmt.Errorf("clusterTools.gateway.port %d is not 1-65535", g.Port))
	}
	if len(t.ReadOnlyTools) == 0 {
		errs = append(errs, errors.New("clusterTools.readOnlyTools is empty: every tool would be a write, denied in an unattended run"))
	}
	for _, tool := range t.ReadOnlyTools {
		if !clusterToolRE.MatchString(tool) || strings.Contains(tool, "__") {
			errs = append(errs, fmt.Errorf("clusterTools.readOnlyTools: %q is not a tool name (letters, digits, . _ -, no \"__\")", tool))
		}
	}
	return errs
}

// ClusterToolsFor reports whether r gets the cluster tools server.
func (c Config) ClusterToolsFor(r *v1alpha1.AgentRun) bool {
	t := c.ClusterTools
	return t.enabled() && r.Spec.RoomRef != "" && slices.Contains(t.Roles, r.Spec.Role) && slices.Contains(t.Classes, class(r))
}

func (c Config) clusterAudience(r *v1alpha1.AgentRun) string {
	return c.ClusterTools.AudiencePrefix + "." + r.Spec.Role + "." + class(r)
}

const clusterToolsDir = "/var/run/secrets/agents/cluster-tools"

func clusterToolsPod(r *v1alpha1.AgentRun, c Config, deadline int64, mode *int32) ([]corev1.EnvVar, corev1.VolumeMount, corev1.Volume) {
	ttl := deadline + gatewayTokenSlack
	env := []corev1.EnvVar{{Name: "CLUSTER_MCP_URL", Value: c.ClusterTools.URL},
		{Name: "CLUSTER_MCP_TOKEN_FILE", Value: clusterToolsDir + "/token"}}
	mount := corev1.VolumeMount{Name: "cluster-tools-token", MountPath: clusterToolsDir, ReadOnly: true}
	vol := corev1.Volume{Name: "cluster-tools-token", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{DefaultMode: mode,
		Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: c.clusterAudience(r), ExpirationSeconds: &ttl, Path: "token"}}}}}}
	return env, mount, vol
}
