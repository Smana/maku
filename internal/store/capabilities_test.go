// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
)

func sampleProposal(now time.Time, reqID, approval string) capwire.Proposal {
	scope := capwire.Scope{
		Repository:  "acme/payments-api",
		Task:        "3kq7x2ma",
		TaskUID:     "uid-task-1",
		Room:        room,
		RoomUID:     "uid-room-1",
		BindingID:   "payments-health-v1",
		Environment: capwire.EnvProduction,
		Target:      "payments-prod",
		Provider:    "aws-prod",
		Operation:   capwire.OpDatabaseHealth,
		Audience:    capwire.AudienceRoomHistoryV1,
	}
	scopeDigest := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	inputs := map[string]string{}
	return capwire.Proposal{
		RequestID:    reqID,
		OriginIssuer: "https://auth.example.test",
		OriginSub:    "alice",
		OriginKind:   "human",
		BindingID:    "payments-health-v1",
		Grant: capwire.Grant{
			Scope:          scope,
			Requester:      capwire.Subject{Issuer: "https://auth.example.test", Sub: "alice", Kind: "human"},
			Inputs:         inputs,
			ScopeDigest:    scopeDigest,
			InputDigest:    capwire.InputDigest(scope, inputs),
			Approval:       approval,
			ReviewGroups:   []string{"payments-oncall"},
			Output:         capwire.SchemaHealthStatusV1,
			MaxDuration:    5 * time.Minute,
			MaxCalls:       1,
			MaxConcurrent:  1,
			MaxResultBytes: 256,
			ExpiresAt:      now.Add(5 * time.Minute),
		},
	}
}

func TestCapabilityProposalAndLifecycle(t *testing.T) {
	s, _, _, _ := open(t)
	ctx := context.Background()
	now := time.Now().UTC()

	prop := sampleProposal(now, "req-1", capwire.ApprovalReview)
	if err := s.EnrollCapability(ctx, prop.BindingID, prop.Grant.ScopeDigest); err != nil {
		t.Fatalf("EnrollCapability: %v", err)
	}
	// Identical re-enrollment succeeds; changed digest fails with conflict.
	if err := s.EnrollCapability(ctx, prop.BindingID, prop.Grant.ScopeDigest); err != nil {
		t.Fatalf("EnrollCapability replay: %v", err)
	}
	if err := s.EnrollCapability(ctx, prop.BindingID, "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"); !errors.Is(err, ErrCapabilityConflict) {
		t.Fatalf("EnrollCapability changed digest err = %v, want ErrCapabilityConflict", err)
	}

	first, err := s.ProposeCapability(ctx, prop)
	if err != nil {
		t.Fatalf("ProposeCapability: %v", err)
	}
	if !first.Created || first.State != capwire.GrantPending || first.Version != 1 {
		t.Fatalf("unexpected receipt: %+v", first)
	}
	// Replay returns same receipt with Created == false.
	replay, err := s.ProposeCapability(ctx, prop)
	if err != nil {
		t.Fatalf("ProposeCapability replay: %v", err)
	}
	if replay.ID != first.ID || replay.Created {
		t.Fatalf("replay = %+v, want ID=%s Created=false", replay, first.ID)
	}
	// Different issuer with same RequestID gets a distinct grant.
	other := prop
	other.OriginIssuer = "https://other.example.test"
	other.Grant.Requester.Issuer = other.OriginIssuer
	otherRec, err := s.ProposeCapability(ctx, other)
	if err != nil || otherRec.ID == first.ID {
		t.Fatalf("other issuer receipt = %+v, err = %v", otherRec, err)
	}
	// Conflicting input digest under same RequestID returns conflict.
	changed := prop
	changed.Grant.InputDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := s.ProposeCapability(ctx, changed); !errors.Is(err, ErrCapabilityConflict) {
		t.Fatalf("changed proposal err = %v, want ErrCapabilityConflict", err)
	}
	// Room log stays completely untouched until release.
	evs, err := s.Range(ctx, room, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Type == envelope.Message {
			t.Fatalf("unexpected message event before release: %+v", e)
		}
	}

	// Broker role cannot update or delete capability_audit.
	if _, err := s.pool.Exec(ctx, `DELETE FROM capability_audit`); err == nil {
		t.Fatal("rooms_broker deleted from capability_audit, want refusal")
	}

	// Approve, reserve, complete, and release once into room history.
	appRec, err := s.MoveCapability(ctx, capwire.Move{
		GrantID:            first.ID,
		ExpectedVersion:    1,
		Action:             capwire.MoveApprove,
		ActorIssuer:        "https://auth.example.test",
		ActorSub:           "carol",
		ActorKind:          "human",
		RequestID:          "confirm-1",
		ConfirmationDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		ScopeDigest:        prop.Grant.ScopeDigest,
		InputDigest:        prop.Grant.InputDigest,
	})
	if err != nil || !appRec.Created || appRec.State != capwire.GrantActive {
		t.Fatalf("approve = (%+v, %v)", appRec, err)
	}
	// Reusing confirm-1 on another grant fails with conflict.
	if _, err := s.MoveCapability(ctx, capwire.Move{
		GrantID:            otherRec.ID,
		ExpectedVersion:    1,
		Action:             capwire.MoveApprove,
		ActorIssuer:        "https://auth.example.test",
		ActorSub:           "carol",
		ActorKind:          "human",
		RequestID:          "confirm-1",
		ConfirmationDigest: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
	}); !errors.Is(err, ErrCapabilityConflict) {
		t.Fatalf("reused confirmation err = %v, want ErrCapabilityConflict", err)
	}

	// Race two workers on the same operation ID: exactly one wins.
	var winners atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, rerr := s.MoveCapability(ctx, capwire.Move{
				GrantID:     first.ID,
				Action:      capwire.MoveReserve,
				ActorKind:   "system",
				ActorSub:    "factory",
				OperationID: "op-race-0001",
				AttemptID:   "att-1",
				ProviderID:  "aws-prod",
				ScopeDigest: prop.Grant.ScopeDigest,
				InputDigest: prop.Grant.InputDigest,
			})
			if rerr == nil && r.Created {
				winners.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("winners = %d, want 1", winners.Load())
	}

	finding, err := capwire.DecodeFinding(capwire.SchemaHealthStatusV1, []byte(`{"status":"above_threshold"}`), 256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveCapability(ctx, capwire.Move{
		GrantID:       first.ID,
		Action:        capwire.MoveComplete,
		ActorKind:     "system",
		ActorSub:      "factory",
		OperationID:   "op-race-0001",
		AttemptID:     "att-1",
		ProviderID:    "aws-prod",
		OutcomeState:  capwire.OpCompleted,
		Schema:        finding.Schema,
		FindingDigest: finding.Digest,
		CorrelationID: "cw-req-123",
	}); err != nil {
		t.Fatalf("complete: %v", err)
	}

	rel1, err := s.ReleaseCapability(ctx, capwire.Move{
		GrantID:       first.ID,
		Action:        capwire.MoveRelease,
		ActorKind:     "system",
		ActorSub:      "factory",
		OperationID:   "op-race-0001",
		FindingDigest: finding.Digest,
		Destination:   room,
	}, finding, finding.Sentence("payments-prod"))
	if err != nil || !rel1.Created {
		t.Fatalf("ReleaseCapability = (%+v, %v)", rel1, err)
	}
	// Duplicate release is idempotent and appends no second event.
	rel2, err := s.ReleaseCapability(ctx, capwire.Move{
		GrantID:       first.ID,
		Action:        capwire.MoveRelease,
		ActorKind:     "system",
		ActorSub:      "factory",
		OperationID:   "op-race-0001",
		FindingDigest: finding.Digest,
		Destination:   room,
	}, finding, finding.Sentence("payments-prod"))
	if err != nil || rel2.Created {
		t.Fatalf("ReleaseCapability duplicate = (%+v, %v)", rel2, err)
	}
}
