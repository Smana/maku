// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

func sampleFacts(now time.Time) Facts {
	binding := capwire.Binding{
		ID:         "payments-health-v1",
		Repository: "acme/payments-api",
		Target:     "payments-prod",
		TargetSpec: capwire.Target{
			Name:          "payments-prod",
			Provider:      "aws-prod",
			Origin:        "https://cap-aws-prod.maku-system.svc.cluster.local:8443",
			PeerIdentity:  "spiffe://cluster.local/ns/maku-system/sa/cap-aws-prod",
			Environment:   capwire.EnvProduction,
			MappingDigest: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			MaxConcurrent: 1,
		},
		Operation:      capwire.OpDatabaseHealth,
		Allow:          []string{"payments-team"},
		Approval:       capwire.ApprovalPreauthorized,
		Output:         capwire.SchemaHealthStatusV1,
		Audience:       capwire.AudienceRoomHistoryV1,
		MaxDuration:    5 * time.Minute,
		MaxCalls:       1,
		MaxConcurrent:  1,
		MaxResultBytes: 256,
	}
	return Facts{
		Factory: "production",
		Subject: capwire.Subject{
			Issuer: "https://auth.example.test",
			Sub:    "alice",
			Kind:   "human",
			Groups: []string{"payments-team"},
		},
		Binding:    binding,
		ProofValid: true,
		Proof: capwire.Proof{
			Factory: "production",
			Head:    "1111111111111111111111111111111111111111",
			IDs:     []string{"payments-health-v1"},
		},
		RepoAccess:  true,
		RoomAccess:  true,
		TaskLive:    true,
		RoomOpen:    true,
		Outcome:     "report",
		Workflow:    "standard",
		RunDeadline: now.Add(10 * time.Minute),
		Scope: capwire.Scope{
			Repository:  "acme/payments-api",
			Task:        "3kq7x2ma",
			TaskUID:     "uid-task-1",
			Room:        "3kq7x2ma",
			RoomUID:     "uid-room-1",
			BindingID:   "payments-health-v1",
			Environment: capwire.EnvProduction,
			Target:      "payments-prod",
			Provider:    "aws-prod",
			Operation:   capwire.OpDatabaseHealth,
			Audience:    capwire.AudienceRoomHistoryV1,
		},
		KnownBinding: func(id string) bool { return id == "payments-health-v1" },
	}
}

func TestResolve(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)

	t.Run("alice receives bounded grant without taskClass", func(t *testing.T) {
		f := sampleFacts(now)
		grant, err := Resolve(f, now)
		if err != nil {
			t.Fatalf("Resolve error: %v", err)
		}
		if !grant.ExpiresAt.Equal(now.Add(5 * time.Minute)) {
			t.Fatalf("ExpiresAt = %v, want %v", grant.ExpiresAt, now.Add(5*time.Minute))
		}
		if grant.ScopeDigest != capwire.ScopeDigest(f.Binding) {
			t.Fatalf("ScopeDigest mismatch")
		}
	})

	t.Run("run deadline caps grant expiry", func(t *testing.T) {
		f := sampleFacts(now)
		f.RunDeadline = now.Add(2 * time.Minute)
		grant, err := Resolve(f, now)
		if err != nil {
			t.Fatalf("Resolve error: %v", err)
		}
		if !grant.ExpiresAt.Equal(now.Add(2 * time.Minute)) {
			t.Fatalf("ExpiresAt = %v, want %v", grant.ExpiresAt, now.Add(2*time.Minute))
		}
	})

	deniedCases := map[string]func(*Facts){
		"bob missing group": func(f *Facts) {
			f.Subject.Sub = "bob"
			f.Subject.Groups = []string{"other-team"}
		},
		"sponsored chat identity": func(f *Facts) {
			f.Subject.Sponsored = true
		},
		"missing repo opt-in": func(f *Facts) {
			f.Proof.IDs = nil
		},
		"unknown sibling id in opt-in": func(f *Facts) {
			f.Proof.IDs = []string{"payments-health-v1", "unknown-v1"}
		},
		"unverified proof": func(f *Facts) {
			f.ProofValid = false
		},
		"wrong factory": func(f *Facts) {
			f.Proof.Factory = "staging"
		},
		"cross-repo scope": func(f *Facts) {
			f.Scope.Repository = "acme/other-repo"
		},
		"outcome filter mismatch": func(f *Facts) {
			f.Binding.Outcomes = []string{"change"}
			f.Outcome = "report"
		},
		"workflow filter mismatch": func(f *Facts) {
			f.Binding.Workflows = []string{"careful"}
			f.Workflow = "standard"
		},
		"room closed": func(f *Facts) {
			f.RoomOpen = false
		},
		"no repo access": func(f *Facts) {
			f.RepoAccess = false
		},
		"changed target": func(f *Facts) {
			f.Scope.Target = "other-prod"
		},
	}

	for name, mutate := range deniedCases {
		t.Run(name, func(t *testing.T) {
			f := sampleFacts(now)
			mutate(&f)
			_, err := Resolve(f, now)
			if !errors.Is(err, ErrDenied) {
				t.Fatalf("err = %v, want ErrDenied", err)
			}
		})
	}

	t.Run("kill switch returns ErrUnavailable", func(t *testing.T) {
		f := sampleFacts(now)
		f.KillSwitch = true
		_, err := Resolve(f, now)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	})
}
