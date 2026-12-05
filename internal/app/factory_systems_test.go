// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"testing"

	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/config"
)

type acceptingReviews struct{}

func (acceptingReviews) Create(_ context.Context, tr *authv1.TokenReview, _ metav1.CreateOptions) (*authv1.TokenReview, error) {
	tr.Status = authv1.TokenReviewStatus{Authenticated: true, Audiences: tr.Spec.Audiences,
		User: authv1.UserInfo{Username: "system:serviceaccount:maku:room-broker"}}
	return tr, nil
}

// D33: api.systemIssuerMode tokenreview verifies system tokens through the apiserver; no system
// configuration verifies none.
func TestFactorySystems(t *testing.T) {
	reviews := func() (authn.TokenReviewer, error) { return acceptingReviews{}, nil }
	v, err := factorySystems(context.Background(), config.API{SystemIssuerMode: config.SystemIssuerTokenReview}, reviews)
	if err != nil || v == nil {
		t.Fatalf("tokenreview = %v, %v", v, err)
	}
	c, err := v.Verify(context.Background(), "a.b.c", "agent-factory")
	if err != nil || c.Subject != "system:serviceaccount:maku:room-broker" {
		t.Fatalf("a reviewed token = %+v, %v", c, err)
	}
	if v, err := factorySystems(context.Background(), config.API{}, reviews); err != nil || v != nil {
		t.Fatalf("no system issuer = %v, %v, want nil", v, err)
	}
	broken := func() (authn.TokenReviewer, error) { return nil, errors.New("no kubeconfig") }
	if _, err := factorySystems(context.Background(), config.API{SystemIssuerMode: config.SystemIssuerTokenReview}, broken); err == nil {
		t.Fatal("tokenreview without a client started")
	}
}
