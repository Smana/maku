// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
)

// EgressAnnotation is a kubernetes-mode run pod's allow-list, host:port joined by commas. The egress
// proxy trusts it: the run-pod policy lets only the run-controller create pods in the runs namespace,
// and refuses any change to it after create.
const EgressAnnotation = "maku.ogenki.io/egress"

// The install set (GitHub egress tightening, 2026-11-26): hosts a check-enabled run reaches only while
// its toolchain installs, before the agent starts. The run-controller writes the set and its deadline
// at create; the egress proxy writes EgressInstallClosedAnnotation ("true") when the harness closes
// the set, and the run-pod policy lets none of the three change afterwards.
const (
	EgressInstallAnnotation       = "maku.ogenki.io/egress-install"
	EgressInstallUntilAnnotation  = "maku.ogenki.io/egress-install-until"
	EgressInstallClosedAnnotation = "maku.ogenki.io/egress-install-closed"
)

// nsSelector selects a namespace by its immutable name label.
func nsSelector(ns string) *metav1.LabelSelector {
	return &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": ns}}
}

// tcp is TCP rules for ports. Every port is checked at load (validPort); one outside 1-65535 is
// dropped here too, so the int32 conversion is bounded where it happens.
func tcp(ports ...int) []networkingv1.NetworkPolicyPort {
	out := make([]networkingv1.NetworkPolicyPort, 0, len(ports))
	for _, p := range ports {
		if p < 1 || p > math.MaxUint16 {
			continue
		}
		proto, port := corev1.ProtocolTCP, intstr.FromInt32(int32(p))
		out = append(out, networkingv1.NetworkPolicyPort{Protocol: &proto, Port: &port})
	}
	return out
}

// dnsRule opens 53 on the cluster DNS pods.
func dnsRule(c Config) networkingv1.NetworkPolicyEgressRule {
	udp, tcpP, port := corev1.ProtocolUDP, corev1.ProtocolTCP, intstr.FromInt32(53)
	return networkingv1.NetworkPolicyEgressRule{
		To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(c.DNS.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: c.DNS.Labels}}},
		Ports: []networkingv1.NetworkPolicyPort{{Protocol: &udp, Port: &port}, {Protocol: &tcpP, Port: &port}},
	}
}

// KubeNetworkPolicy is a kubernetes-mode run's policy (plan PR6): DNS to the cluster DNS, the egress
// proxy on its port, the broker on 8443 (and roomToolsURL's port) when the run has a room, the model's
// namespace on its port when the model is in-cluster, the OTLP collector's pods on its port when tracing
// is configured, and the cluster tools gateway's pods on their port for a run that gets the server.
// No ingress at all. The web is reached only through the proxy, which holds
// the run to Egress; DNS stays open, so DNS tunnelling is this mode's residual risk (docs/security.md).
func KubeNetworkPolicy(r *v1alpha1.AgentRun, c Config, m Model, runID string) *networkingv1.NetworkPolicy {
	egress := []networkingv1.NetworkPolicyEgressRule{dnsRule(c), {
		To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(c.EgressProxy.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: c.EgressProxy.Labels}}},
		Ports: tcp(c.EgressProxy.Port()),
	}}
	if ns, inCluster := inClusterNamespace(m.Host); inCluster {
		peer := networkingv1.NetworkPolicyPeer{NamespaceSelector: nsSelector(ns)}
		if labels := c.modelPodLabels(); len(labels) > 0 {
			peer.PodSelector = &metav1.LabelSelector{MatchLabels: maps.Clone(labels)}
		}
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{
			To: []networkingv1.NetworkPolicyPeer{peer}, Ports: tcp(m.Port)})
	}
	if r.Spec.RoomRef != "" {
		ports := []int{8443}
		if c.RoomToolsURL != "" {
			ports = append(ports, c.roomToolsPort())
		}
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{
			To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(c.Broker.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: c.Broker.Labels}}},
			Ports: tcp(ports...)})
	}
	if c.Tracing.enabled() { // the collector's OTLP port, and only when tracing is configured (step 6 R1)
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{
			To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(c.Tracing.Collector.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: c.Tracing.Collector.Labels}}},
			Ports: tcp(c.Tracing.port())})
	}
	if c.ClusterToolsFor(r) {
		g := c.ClusterTools.Gateway
		egress = append(egress, networkingv1.NetworkPolicyEgressRule{
			To:    []networkingv1.NetworkPolicyPeer{{NamespaceSelector: nsSelector(g.Namespace), PodSelector: &metav1.LabelSelector{MatchLabels: maps.Clone(g.PodLabels)}}},
			Ports: tcp(g.Port)})
	}
	// No ingress rule (review of #492): NetworkPolicy always admits node-local traffic, so the
	// kubelet's probe of the bridge needs none, and nothing else may reach a run.
	return &networkingv1.NetworkPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "NetworkPolicy"},
		ObjectMeta: meta(r, runID, r.Name),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{LabelRunID: runID}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress},
			Egress:      egress,
		},
	}
}

// proxyEnv is a kubernetes-mode harness's proxy variables, both cases: git and curl read the lower,
// Python's libraries either. NO_PROXY keeps loopback (the bridge) and in-cluster Services direct.
// The JVM reads none of them: MAVEN_OPTS names the proxy, and has Maven's resolver read the JVM's
// properties, which it ignores by default.
func proxyEnv(c Config) []corev1.EnvVar {
	noProxy := strings.Join([]string{"127.0.0.1", "localhost", ".svc." + c.clusterDomain()}, ",")
	env := []corev1.EnvVar{
		{Name: "HTTPS_PROXY", Value: c.EgressProxy.URL}, {Name: "https_proxy", Value: c.EgressProxy.URL},
		{Name: "NO_PROXY", Value: noProxy}, {Name: "no_proxy", Value: noProxy},
	}
	if u, err := url.Parse(c.EgressProxy.URL); err == nil && u.Port() != "" {
		env = append(env, corev1.EnvVar{Name: "MAVEN_OPTS", Value: fmt.Sprintf(
			"-Dhttps.proxyHost=%s -Dhttps.proxyPort=%s -Daether.connector.http.useSystemProperties=true", u.Hostname(), u.Port())})
	}
	return env
}

// installEnv is a kubernetes-mode check run's harness's close of its install set: the proxy's
// endpoint (NO_PROXY keeps its in-cluster Service direct) and the pod's UID, which the close names.
func installEnv(c Config) []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "EGRESS_INSTALL_CLOSE_URL", Value: strings.TrimSuffix(c.EgressProxy.URL, "/") + "/v1/close-install"},
		{Name: "POD_UID", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.uid"}}},
	}
}

// hostPorts443 is hosts on 443, joined for an annotation.
func hostPorts443(hosts []string) string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, h+":443")
	}
	return strings.Join(out, ",")
}

// StampInstallDeadline writes the install set's deadline on a pod that has one: now, the pod's
// create, plus the window. The reconciler calls it right before the create; the proxy treats a set
// without a readable deadline as closed.
func StampInstallDeadline(p *corev1.Pod, now time.Time, c Config) {
	if _, ok := p.Annotations[EgressInstallAnnotation]; !ok {
		return
	}
	p.Annotations[EgressInstallUntilAnnotation] = now.UTC().Add(time.Duration(c.InstallEgress.WindowSeconds) * time.Second).Format(time.RFC3339)
}

// egressAnnotation is Egress joined, for EgressAnnotation.
func egressAnnotation(r *v1alpha1.AgentRun, c Config, m Model) string {
	return strings.Join(Egress(r, c, m), ",")
}
