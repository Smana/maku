// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
)

type fakeCapLedger struct {
	mu      sync.Mutex
	records map[string]capwire.Record
	byReq   map[string]string
	seq     int
}

func newFakeCapLedger() *fakeCapLedger {
	return &fakeCapLedger{
		records: map[string]capwire.Record{},
		byReq:   map[string]string{},
	}
}

func (l *fakeCapLedger) ProposeCapability(_ context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rk := p.OriginIssuer + "|" + p.OriginSub + "|" + p.RequestID
	if id, ok := l.byReq[rk]; ok {
		r := l.records[id].Receipt
		r.Created = false
		return r, nil
	}
	l.seq++
	id := fmt.Sprintf("cap_%03d", l.seq)
	state := capwire.GrantPending
	if p.Grant.Approval == capwire.ApprovalPreauthorized {
		state = capwire.GrantActive
	}
	rec := capwire.Record{
		Receipt: capwire.Receipt{
			ID:      id,
			State:   state,
			Version: 1,
			Created: true,
		},
		Grant:     p.Grant,
		CreatedAt: actNow,
	}
	l.records[id] = rec
	l.byReq[rk] = id
	return rec.Receipt, nil
}

func (l *fakeCapLedger) Capability(_ context.Context, id string) (capwire.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[id]
	if !ok {
		return capwire.Record{}, errors.New("not found")
	}
	return rec, nil
}

func (l *fakeCapLedger) MoveCapability(_ context.Context, m capwire.Move) (capwire.Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, errors.New("not found")
	}
	if m.ExpectedVersion > 0 && rec.Receipt.Version != m.ExpectedVersion {
		return capwire.Receipt{}, errors.New("version conflict")
	}
	switch m.Action {
	case capwire.MoveApprove:
		if rec.Receipt.State != capwire.GrantPending {
			return capwire.Receipt{}, errors.New("not pending")
		}
		rec.Receipt.State = capwire.GrantActive
	case capwire.MoveDeny:
		if rec.Receipt.State != capwire.GrantPending {
			return capwire.Receipt{}, errors.New("not pending")
		}
		rec.Receipt.State = capwire.GrantRevoked
	case capwire.MoveRevoke:
		rec.Receipt.State = capwire.GrantRevoked
	}
	rec.Receipt.Version++
	rec.Receipt.Created = true
	l.records[m.GrantID] = rec
	return rec.Receipt, nil
}

func (l *fakeCapLedger) OpenCapabilities(_ context.Context, _ string, _ int) ([]capwire.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []capwire.Record
	for _, r := range l.records {
		if r.Receipt.State == capwire.GrantPending || r.Receipt.State == capwire.GrantActive {
			out = append(out, r)
		}
	}
	return out, nil
}

func (l *fakeCapLedger) CapabilitiesByRoom(_ context.Context, roomID string, _ int) ([]capwire.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []capwire.Record
	for _, r := range l.records {
		if r.Grant.Scope.Room == roomID {
			out = append(out, r)
		}
	}
	return out, nil
}

type fakeCapCoord struct {
	mu      sync.Mutex
	started []string
	stopped []string
	ledger  *fakeCapLedger
}

func (c *fakeCapCoord) Start(_ context.Context, grantID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.started = append(c.started, grantID)
	if c.ledger != nil {
		c.ledger.mu.Lock()
		rec := c.ledger.records[grantID]
		rec.CallsSpent++
		rec.Operations = append(rec.Operations, capwire.OperationRecord{
			OperationID: "op_" + grantID,
			State:       capwire.OpCompleted,
		})
		c.ledger.records[grantID] = rec
		c.ledger.mu.Unlock()
	}
	return nil
}

func (c *fakeCapCoord) Stop(ctx context.Context, grantID string, actor capwire.Subject, _ string) error {
	c.mu.Lock()
	c.stopped = append(c.stopped, grantID)
	c.mu.Unlock()
	if c.ledger != nil {
		_, _ = c.ledger.MoveCapability(ctx, capwire.Move{
			GrantID:     grantID,
			Action:      capwire.MoveRevoke,
			ActorIssuer: actor.Issuer,
			ActorSub:    actor.Sub,
			ActorKind:   actor.Kind,
		})
	}
	return nil
}

func setupCapAPIEnv(t *testing.T) (*actEnv, *fakeCapLedger, *fakeCapCoord) {
	t.Helper()
	tk := makeActTask("3buqdlot", factoryv1.PhaseImplementing, "")
	tk.UID = "task-uid-1"
	tk.Spec.IssueAuthor = "alice"
	env := newActEnv(t, tk)
	cfg := env.srv.Cfg.(*config.Config)
	cfg.Factory = "maku-prod"
	cfg.API.HumanIssuer = "https://idp.example"
	cfg.CapabilityTargets = map[string]config.CapabilityTarget{
		"prod-orders-db": {
			Provider:      "aws-diag",
			Origin:        "https://diag.example",
			PeerIdentity:  "spiffe://maku/ns/maku-providers/sa/aws-diag",
			Environment:   capwire.EnvProduction,
			MappingDigest: strings.Repeat("a", 64),
			MaxConcurrent: 2,
		},
	}
	cfg.Capabilities = map[string]config.CapabilityBinding{
		"prod-rds-health": {
			Repository:     actRepo,
			Target:         "prod-orders-db",
			Operation:      "database.health",
			Allow:          []string{"sre-oncall"},
			Approval:       capwire.ApprovalPreauthorized,
			Output:         capwire.SchemaHealthStatusV1,
			Audience:       capwire.AudienceRoomHistoryV1,
			MaxDuration:    config.Duration{Duration: 2 * time.Minute},
			MaxCalls:       1,
			MaxConcurrent:  1,
			MaxResultBytes: capwire.DefaultMaxResultBytes,
		},
		"prod-rds-reviewed": {
			Repository:     actRepo,
			Target:         "prod-orders-db",
			Operation:      "database.health",
			Allow:          []string{"sre-oncall"},
			Approval:       capwire.ApprovalReview,
			Review:         []string{"db-approvers"},
			Output:         capwire.SchemaHealthStatusV1,
			Audience:       capwire.AudienceRoomHistoryV1,
			MaxDuration:    config.Duration{Duration: 2 * time.Minute},
			MaxCalls:       1,
			MaxConcurrent:  1,
			MaxResultBytes: capwire.DefaultMaxResultBytes,
		},
	}
	env.srv.Auth = actTokens{
		"alice": {Kind: envelope.ActorHuman, ID: "human:alice", Sub: "alice", Groups: []string{"agents-member", "sre-oncall"}, ClientID: "web-ui"},
		"carol": {Kind: envelope.ActorHuman, ID: "human:carol", Sub: "carol", Groups: []string{"agents-member", "db-approvers"}, ClientID: "web-ui"},
		"bob":   {Kind: envelope.ActorHuman, ID: "human:bob", Sub: "bob", Groups: []string{"agents-member"}, ClientID: "web-ui"},
		"cli":   {Kind: envelope.ActorHuman, ID: "human:alice", Sub: "alice", Groups: []string{"agents-member", "sre-oncall"}, ClientID: "maku-cli"},
		"slack": {Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true},
	}
	env.srv.Logins = actLogins{"alice": "alice", "carol": "carol", "bob": "bob"}
	env.writers["alice"] = true

	led := newFakeCapLedger()
	coord := &fakeCapCoord{ledger: led}
	env.srv.Capabilities = &api.CapabilityBackend{
		Ledger:      led,
		Coordinator: coord,
		ReviewedProof: func(_ context.Context, _ string, _ []string) (capwire.Proof, error) {
			return capwire.Proof{
				Factory:    "maku-prod",
				IDs:        []string{"prod-rds-health", "prod-rds-reviewed"},
				Merge:      strings.Repeat("b", 40),
				ReviewedAt: actNow.Add(-time.Hour),
			}, nil
		},
		RoomOpen: func(_ context.Context, _ string) (string, bool, error) {
			return "room-uid-1", true, nil
		},
		PreviewKey:   func() ([]byte, error) { return []byte("0123456789abcdef0123456789abcdef"), nil },
		WebClientIDs: func() []string { return []string{"web-ui"} },
	}
	return env, led, coord
}

func doCapAction(t *testing.T, srv *api.Server, token, task string, act capwire.Action) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(act)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/tasks/"+task+"/capabilities", bytes.NewReader(raw))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestCapabilityAPIListOneClickAndAuthBoundaries(t *testing.T) {
	env, _, coord := setupCapAPIEnv(t)

	// Non-web CLI and sponsored tokens refused.
	if rec := doCapAction(t, env.srv, "cli", "3buqdlot", capwire.Action{Kind: capwire.ActionList}); rec.Code != http.StatusForbidden {
		t.Fatalf("cli client = %d, want 403", rec.Code)
	}
	if rec := doCapAction(t, env.srv, "slack", "3buqdlot", capwire.Action{Kind: capwire.ActionList}); rec.Code != http.StatusForbidden {
		t.Fatalf("sponsored = %d, want 403", rec.Code)
	}

	// Bob (unauthorized) sees empty list — zero capability leakage.
	bobRec := doCapAction(t, env.srv, "bob", "3buqdlot", capwire.Action{Kind: capwire.ActionList})
	if bobRec.Code != http.StatusOK {
		t.Fatalf("bob list = %d %s", bobRec.Code, bobRec.Body.String())
	}
	var bobView capwire.View
	_ = json.Unmarshal(bobRec.Body.Bytes(), &bobView)
	if len(bobView.Actions) != 0 || len(bobView.Grants) != 0 {
		t.Fatalf("bob should see 0 capabilities, got %+v", bobView)
	}

	// Alice sees both opted-in bindings with pre-signed one-click previews.
	aliceRec := doCapAction(t, env.srv, "alice", "3buqdlot", capwire.Action{Kind: capwire.ActionList})
	if aliceRec.Code != http.StatusOK {
		t.Fatalf("alice list = %d %s", aliceRec.Code, aliceRec.Body.String())
	}
	var aliceView capwire.View
	_ = json.Unmarshal(aliceRec.Body.Bytes(), &aliceView)
	if len(aliceView.Actions) != 2 {
		t.Fatalf("alice actions = %d, want 2", len(aliceView.Actions))
	}
	var preauthItem capwire.ActionItem
	for _, a := range aliceView.Actions {
		if a.BindingID == "prod-rds-health" {
			preauthItem = a
		}
	}
	if preauthItem.Preview == nil || preauthItem.Preview.Proof == "" {
		t.Fatalf("expected pre-signed preview for one-click check, got %+v", preauthItem)
	}

	// Bob cannot replay Alice's signed preview.
	if rec := doCapAction(t, env.srv, "bob", "3buqdlot", *preauthItem.Preview); rec.Code != http.StatusConflict {
		t.Fatalf("bob replay of alice preview = %d, want 409", rec.Code)
	}

	// Tampered preview fails with 409.
	tampered := *preauthItem.Preview
	tampered.Proof = strings.Repeat("0", 64)
	if rec := doCapAction(t, env.srv, "alice", "3buqdlot", tampered); rec.Code != http.StatusConflict {
		t.Fatalf("tampered preview = %d, want 409", rec.Code)
	}

	// Alice executes one-click preauthorized check.
	runRec := doCapAction(t, env.srv, "alice", "3buqdlot", *preauthItem.Preview)
	if runRec.Code != http.StatusOK {
		t.Fatalf("alice one-click request = %d %s", runRec.Code, runRec.Body.String())
	}
	var runView capwire.View
	_ = json.Unmarshal(runRec.Body.Bytes(), &runView)
	if runView.Receipt == nil || runView.Receipt.State != capwire.GrantActive || len(coord.started) != 1 {
		t.Fatalf("expected active grant and coordinator start, got receipt=%+v started=%v", runView.Receipt, coord.started)
	}

	// Subsequent list shows plain disabled reason once maxCalls (1) is spent.
	var afterPreauth capwire.ActionItem
	for _, a := range runView.Actions {
		if a.BindingID == "prod-rds-health" {
			afterPreauth = a
		}
	}
	if afterPreauth.Preview != nil || !strings.Contains(afterPreauth.DisabledReason, "Already ran") {
		t.Fatalf("expected exhausted disabled reason, got %+v", afterPreauth)
	}
}

func TestCapabilityAPIReviewFlowPendingInboxAndCancelHook(t *testing.T) {
	env, _, coord := setupCapAPIEnv(t)

	// Alice lists and submits a reviewed check.
	var aliceView capwire.View
	_ = json.Unmarshal(doCapAction(t, env.srv, "alice", "3buqdlot", capwire.Action{Kind: capwire.ActionList}).Body.Bytes(), &aliceView)
	var revItem capwire.ActionItem
	for _, a := range aliceView.Actions {
		if a.BindingID == "prod-rds-reviewed" {
			revItem = a
		}
	}
	reqRec := doCapAction(t, env.srv, "alice", "3buqdlot", *revItem.Preview)
	if reqRec.Code != http.StatusOK {
		t.Fatalf("reviewed request = %d %s", reqRec.Code, reqRec.Body.String())
	}
	var reqView capwire.View
	_ = json.Unmarshal(reqRec.Body.Bytes(), &reqView)
	if reqView.Receipt == nil || reqView.Receipt.State != capwire.GrantPending {
		t.Fatalf("expected pending grant, got %+v", reqView.Receipt)
	}
	grantID := reqView.Receipt.ID
	if len(reqView.Grants) != 1 || reqView.Grants[0].ActionLabel != "Investigate database health" {
		t.Fatalf("grants %+v: want the check's name on the grant", reqView.Grants)
	}

	// GET /v1/capabilities/pending shows item to Carol (reviewer), not Alice (requester) or Bob.
	fetchPending := func(token string) []capwire.PendingReview {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/capabilities/pending", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("pending(%s) = %d %s", token, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []capwire.PendingReview `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Items
	}
	if len(fetchPending("alice")) != 0 {
		t.Fatalf("requester alice should not see own review in pending")
	}
	if len(fetchPending("bob")) != 0 {
		t.Fatalf("unauthorized bob should not see pending review")
	}
	carolPending := fetchPending("carol")
	if len(carolPending) != 1 || carolPending[0].GrantID != grantID {
		t.Fatalf("carol pending = %+v, want %s", carolPending, grantID)
	}

	// Carol lists room capabilities and gets pre-signed ApprovePreview.
	var carolView capwire.View
	_ = json.Unmarshal(doCapAction(t, env.srv, "carol", "3buqdlot", capwire.Action{Kind: capwire.ActionList}).Body.Bytes(), &carolView)
	if len(carolView.Grants) != 1 || !carolView.Grants[0].CanApprove || carolView.Grants[0].ApprovePreview == nil {
		t.Fatalf("carol grants = %+v", carolView.Grants)
	}

	// Alice cannot self-approve even if she tries Carol's preview.
	if rec := doCapAction(t, env.srv, "alice", "3buqdlot", *carolView.Grants[0].ApprovePreview); rec.Code != http.StatusForbidden {
		t.Fatalf("self-approval = %d, want 403", rec.Code)
	}

	// Carol approves -> starts coordinator.
	appRec := doCapAction(t, env.srv, "carol", "3buqdlot", *carolView.Grants[0].ApprovePreview)
	if appRec.Code != http.StatusOK {
		t.Fatalf("carol approve = %d %s", appRec.Code, appRec.Body.String())
	}
	if len(coord.started) != 1 || coord.started[0] != grantID {
		t.Fatalf("expected coordinator start for %s, got %v", grantID, coord.started)
	}
	if len(fetchPending("carol")) != 0 {
		t.Fatalf("approved review must disappear from pending")
	}

	// Cancelling the task through the existing cancel route stops open capability grants.
	cancelRec := postAct(t, env.srv, "alice", "/v1/tasks/3buqdlot/cancellations", `{}`)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel task = %d %s", cancelRec.Code, cancelRec.Body.String())
	}
	if len(coord.stopped) != 1 || coord.stopped[0] != grantID {
		t.Fatalf("expected task cancel to stop grant %s, got %v", grantID, coord.stopped)
	}
}
