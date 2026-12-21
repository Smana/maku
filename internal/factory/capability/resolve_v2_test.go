// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

func TestResolveV2CommitPinningIndependentReviewAndProdDeny(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	commit := strings.Repeat("a", 40)

	base := Facts{
		Factory: "maku-prod",
		Subject: capwire.Subject{Issuer: "https://idp.example", Sub: "alice", Kind: "human", Groups: []string{"platform-eng"}},
		Proof: capwire.Proof{
			Factory:    "maku-prod",
			IDs:        []string{"tf-plan-v1", "int-test-v1"},
			Merge:      strings.Repeat("b", 40),
			ReviewedAt: now.Add(-time.Hour),
		},
		ProofValid: true,
		RepoAccess: true,
		RoomAccess: true,
		TaskLive:   true,
		RoomOpen:   true,
	}

	planBinding := capwire.Binding{
		ID:         "tf-plan-v1",
		Repository: "acme/infra",
		Target:     "prod-tf",
		TargetSpec: capwire.Target{
			Name:          "prod-tf",
			Provider:      "tf-exec",
			Origin:        "https://exec.example",
			PeerIdentity:  "spiffe://maku/ns/maku-exec/sa/tf",
			Environment:   capwire.EnvProduction,
			MappingDigest: "sha256:" + strings.Repeat("c", 64),
			MaxConcurrent: 1,
		},
		Operation:         capwire.OpInfraPlan,
		Allow:             []string{"platform-eng"},
		Approval:          capwire.ApprovalIndependentReview,
		IndependentReview: []string{"sec-approvers"},
		Output:            capwire.SchemaPlanSummaryV1,
		Audience:          capwire.AudienceRoomHistoryV1,
		MaxDuration:       10 * time.Minute,
		MaxCalls:          1,
		MaxConcurrent:     1,
		MaxResultBytes:    512,
	}
	base.Binding = planBinding
	base.Scope = capwire.Scope{
		Repository:  "acme/infra",
		Task:        "3buqdlot",
		TaskUID:     "t-uid",
		Room:        "3buqdlot",
		RoomUID:     "r-uid",
		BindingID:   "tf-plan-v1",
		Environment: capwire.EnvProduction,
		Target:      "prod-tf",
		Provider:    "tf-exec",
		Operation:   capwire.OpInfraPlan,
		Audience:    capwire.AudienceRoomHistoryV1,
	}

	// Missing commit SHA must fail closed.
	if _, err := Resolve(base, now); !errors.Is(err, ErrDenied) {
		t.Fatalf("missing commit = %v, want ErrDenied", err)
	}

	// Valid 40-hex commit succeeds.
	base.Inputs = map[string]string{"commit": commit}
	g, err := Resolve(base, now)
	if err != nil {
		t.Fatalf("valid infra.plan resolve: %v", err)
	}
	if g.Approval != capwire.ApprovalIndependentReview || g.Inputs["commit"] != commit {
		t.Fatalf("unexpected grant: %+v", g)
	}

	// Independent review denies requester-group member even if also in sec-approvers.
	both := capwire.Subject{Issuer: "https://idp.example", Sub: "dave", Kind: "human", Groups: []string{"platform-eng", "sec-approvers"}}
	if CanReview(both, planBinding) {
		t.Fatal("independent_review must refuse reviewer who is also in allow group")
	}
	indep := capwire.Subject{Issuer: "https://idp.example", Sub: "carol", Kind: "human", Groups: []string{"sec-approvers"}}
	if !CanReview(indep, planBinding) {
		t.Fatal("independent_review should admit independent sec-approvers reviewer")
	}

	// integration.test is always denied in production.
	testFacts := base
	testFacts.Binding.ID = "int-test-v1"
	testFacts.Binding.Operation = capwire.OpIntegrationTest
	testFacts.Binding.Output = capwire.SchemaTestSummaryV1
	testFacts.Scope.BindingID = "int-test-v1"
	testFacts.Scope.Operation = capwire.OpIntegrationTest
	if _, err := Resolve(testFacts, now); !errors.Is(err, ErrDenied) {
		t.Fatalf("production integration.test = %v, want ErrDenied", err)
	}
}
