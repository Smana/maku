// SPDX-License-Identifier: Apache-2.0

package capwire

import (
	"testing"
	"time"
)

func TestScopeDigest(t *testing.T) {
	base := Binding{
		ID:         "payments-health-v1",
		Repository: "acme/payments-api",
		Target:     "payments-prod",
		TargetSpec: Target{
			Name:          "payments-prod",
			Provider:      "aws-prod",
			Origin:        "https://cap-aws-prod.maku-system.svc.cluster.local:8443",
			PeerIdentity:  "spiffe://cluster.local/ns/maku-system/sa/cap-aws-prod",
			Environment:   EnvProduction,
			MappingDigest: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			MaxConcurrent: 2,
		},
		Operation:      OpDatabaseHealth,
		Allow:          []string{"payments-team"},
		Approval:       ApprovalPreauthorized,
		Output:         SchemaHealthStatusV1,
		Audience:       AudienceRoomHistoryV1,
		MaxDuration:    5 * time.Minute,
		MaxCalls:       1,
		MaxConcurrent:  1,
		MaxResultBytes: 256,
	}

	orig := ScopeDigest(base)

	// Tightening maxDuration or changing repo casing keeps the same scope digest.
	tuned := base
	tuned.MaxDuration = 3 * time.Minute
	tuned.Repository = "Acme/Payments-API"
	if got := ScopeDigest(tuned); got != orig {
		t.Fatalf("ScopeDigest changed on non-widening tune: got %s, want %s", got, orig)
	}

	// Changing target mapping, peer identity, approval mode, or audience changes the digest.
	remapped := base
	remapped.TargetSpec.MappingDigest = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if got := ScopeDigest(remapped); got == orig {
		t.Fatal("ScopeDigest did not change on remapped target")
	}

	relaxed := base
	relaxed.Approval = ApprovalReview
	if got := ScopeDigest(relaxed); got == orig {
		t.Fatal("ScopeDigest did not change on approval mode change")
	}
}

func TestInputDigest(t *testing.T) {
	scope := Scope{
		Repository:  "acme/payments-api",
		Task:        "t1",
		TaskUID:     "uid-t1",
		Room:        "r1",
		RoomUID:     "uid-r1",
		BindingID:   "payments-health-v1",
		Environment: EnvProduction,
		Target:      "payments-prod",
		Provider:    "aws-prod",
		Operation:   OpDatabaseHealth,
		Audience:    AudienceRoomHistoryV1,
	}
	d1 := InputDigest(scope, map[string]string{"b": "2", "a": "1"})
	d2 := InputDigest(scope, map[string]string{"a": "1", "b": "2"})
	if d1 != d2 {
		t.Fatalf("InputDigest order-sensitive: %s != %s", d1, d2)
	}

	changed := scope
	changed.Target = "other-prod"
	if InputDigest(changed, map[string]string{"a": "1", "b": "2"}) == d1 {
		t.Fatal("InputDigest did not change when target changed")
	}
	if InputDigest(scope, map[string]string{"a": "1", "b": "3"}) == d1 {
		t.Fatal("InputDigest did not change when inputs changed")
	}
}
