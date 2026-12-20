// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestCredProviderRequestMetric(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(scheme()).Build()
	m, scrape := rig(t, c, func() bool { return false })

	// Nil receiver is a no-op.
	var nilSet *Set
	nilSet.CredProviderRequest(t.Context(), "bearer", "implementer", "ok")

	m.CredProviderRequest(t.Context(), "bearer", "implementer", "ok")
	m.CredProviderRequest(t.Context(), "git-basic", "reviewer", "denied")
	m.CredProviderRequest(t.Context(), "bogus", "weird", "unlisted")

	body := scrape()
	for _, want := range []string{
		`maku_factory_cred_provider_requests_total{format="bearer",result="ok",role="implementer"} 1`,
		`maku_factory_cred_provider_requests_total{format="git_basic",result="denied",role="reviewer"} 1`,
		`maku_factory_cred_provider_requests_total{format="other",result="other",role="unknown"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
}
