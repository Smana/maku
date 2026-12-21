// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/store"
)

type fakeCapabilities struct {
	enrolled map[string]string
	records  map[string]capwire.Record
	released []struct {
		move     capwire.Move
		finding  capwire.Finding
		sentence string
	}
	failErr error
}

func newFakeCapabilities() *fakeCapabilities {
	return &fakeCapabilities{
		enrolled: map[string]string{},
		records:  map[string]capwire.Record{},
	}
}

func (f *fakeCapabilities) EnrollCapability(_ context.Context, id, digest string) error {
	if f.failErr != nil {
		return f.failErr
	}
	if prev, ok := f.enrolled[id]; ok && prev != digest {
		return store.ErrCapabilityConflict
	}
	f.enrolled[id] = digest
	return nil
}

func (f *fakeCapabilities) ProposeCapability(_ context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	if f.failErr != nil {
		return capwire.Receipt{}, f.failErr
	}
	rec := capwire.Record{
		Grant:   p.Grant,
		Receipt: capwire.Receipt{ID: "cap0123456789abcdef012345", State: capwire.GrantActive, Version: 1, Created: true},
	}
	f.records[rec.Receipt.ID] = rec
	return rec.Receipt, nil
}

func (f *fakeCapabilities) Capability(_ context.Context, id string) (capwire.Record, error) {
	if f.failErr != nil {
		return capwire.Record{}, f.failErr
	}
	r, ok := f.records[id]
	if !ok {
		return capwire.Record{}, store.ErrNoCapability
	}
	return r, nil
}

func (f *fakeCapabilities) MoveCapability(_ context.Context, m capwire.Move) (capwire.Receipt, error) {
	if f.failErr != nil {
		return capwire.Receipt{}, f.failErr
	}
	r, ok := f.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	r.Receipt.Version++
	r.Receipt.Created = true
	f.records[m.GrantID] = r
	return r.Receipt, nil
}

func (f *fakeCapabilities) OpenCapabilities(_ context.Context, _ string, _ int) ([]capwire.Record, error) {
	if f.failErr != nil {
		return nil, f.failErr
	}
	out := make([]capwire.Record, 0, len(f.records))
	for _, r := range f.records {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeCapabilities) CapabilitiesByRoom(_ context.Context, room string, _ int) ([]capwire.Record, error) {
	if f.failErr != nil {
		return nil, f.failErr
	}
	var out []capwire.Record
	for _, r := range f.records {
		if r.Grant.Scope.Room == room {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeCapabilities) ReleaseCapability(_ context.Context, m capwire.Move, finding capwire.Finding, sentence string) (capwire.Receipt, error) {
	if f.failErr != nil {
		return capwire.Receipt{}, f.failErr
	}
	r, ok := f.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	f.released = append(f.released, struct {
		move     capwire.Move
		finding  capwire.Finding
		sentence string
	}{m, finding, sentence})
	return capwire.Receipt{ID: m.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
}

func TestCapabilitySystemRoutes(t *testing.T) {
	s, _, _ := newServer(t)
	fc := newFakeCapabilities()
	s.Capabilities, s.CapabilityClient = fc, factory
	// Merge approval memory intentionally disabled (s.Grants == nil).
	h := s.Routes()

	digest := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	// Enroll succeeds for factory, 403 for another system principal and agent.
	rec := call(t, h, http.MethodPost, "/v1/capabilities/enroll", "sys:"+factory,
		map[string]any{"bindingID": "payments-health-v1", "scopeDigest": digest})
	if rec.Code != http.StatusOK {
		t.Fatalf("enroll = %d %s", rec.Code, rec.Body)
	}
	if r := call(t, h, http.MethodPost, "/v1/capabilities/enroll", "sys:system:other",
		map[string]any{"bindingID": "payments-health-v1", "scopeDigest": digest}); r.Code != http.StatusForbidden {
		t.Fatalf("other system principal = %d, want 403", r.Code)
	}
	if r := call(t, h, http.MethodPost, "/v1/capabilities/enroll", "run:7f3cq2xz",
		map[string]any{"bindingID": "payments-health-v1", "scopeDigest": digest}); r.Code != http.StatusUnauthorized && r.Code != http.StatusForbidden {
		t.Fatalf("agent caller = %d, want 401/403", r.Code)
	}
	// Digest conflict returns 409.
	if r := call(t, h, http.MethodPost, "/v1/capabilities/enroll", "sys:"+factory,
		map[string]any{"bindingID": "payments-health-v1", "scopeDigest": "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); r.Code != http.StatusConflict {
		t.Fatalf("conflict = %d, want 409", r.Code)
	}

	// Unknown JSON field, trailing JSON, limit > 100, and >32 KiB body are rejected.
	if r := call(t, h, http.MethodPost, "/v1/capabilities/enroll", "sys:"+factory,
		map[string]any{"bindingID": "payments-health-v1", "scopeDigest": digest, "extra": 1}); r.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", r.Code)
	}
	reqTrailing := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/capabilities/open", bytes.NewBufferString(`{"limit":10}{"limit":10}`))
	reqTrailing.Header.Set("Authorization", "Bearer sys:"+factory)
	wTrailing := httptest.NewRecorder()
	h.ServeHTTP(wTrailing, reqTrailing)
	if wTrailing.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON = %d, want 400", wTrailing.Code)
	}
	if r := call(t, h, http.MethodPost, "/v1/capabilities/open", "sys:"+factory, map[string]any{"limit": 101}); r.Code != http.StatusBadRequest {
		t.Fatalf("limit 101 = %d, want 400", r.Code)
	}
	big := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/capabilities/enroll", bytes.NewBufferString(`{"bindingID":"`+strings.Repeat("a", 33<<10)+`"}`))
	big.Header.Set("Authorization", "Bearer sys:"+factory)
	wBig := httptest.NewRecorder()
	h.ServeHTTP(wBig, big)
	if wBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body > 32 KiB = %d, want 413", wBig.Code)
	}

	// Propose + release exact raw bytes (valid whitespace preserved, duplicate keys & 257 bytes refused).
	prop := capwire.Proposal{
		RequestID: "req-1", OriginIssuer: "https://auth.example.test", OriginSub: "alice", OriginKind: "human",
		BindingID: "payments-health-v1",
		Grant: capwire.Grant{
			Scope: capwire.Scope{
				Repository: "acme/payments-api", Task: "3kq7x2ma", TaskUID: "u1", Room: "3kq7x2ma", RoomUID: "r1",
				BindingID: "payments-health-v1", Environment: capwire.EnvProduction, Target: "payments-prod",
				Provider: "aws-prod", Operation: capwire.OpDatabaseHealth, Audience: capwire.AudienceRoomHistoryV1,
			},
			ScopeDigest: digest, InputDigest: digest, Approval: capwire.ApprovalPreauthorized,
			Output: capwire.SchemaHealthStatusV1, MaxDuration: 5 * time.Minute, MaxCalls: 1, MaxConcurrent: 1, MaxResultBytes: 256,
			ExpiresAt: time.Now().Add(5 * time.Minute),
		},
	}
	pRec := call(t, h, http.MethodPost, "/v1/capabilities/propose", "sys:"+factory, prop)
	if pRec.Code != http.StatusOK {
		t.Fatalf("propose = %d %s", pRec.Code, pRec.Body)
	}
	var gotReceipt capwire.Receipt
	if err := json.Unmarshal(pRec.Body.Bytes(), &gotReceipt); err != nil {
		t.Fatal(err)
	}

	// Generic /move rejects release.
	if r := call(t, h, http.MethodPost, "/v1/capabilities/move", "sys:"+factory,
		capwire.Move{GrantID: gotReceipt.ID, Action: capwire.MoveRelease, ActorKind: "system"}); r.Code != http.StatusBadRequest {
		t.Fatalf("move release = %d, want 400", r.Code)
	}

	// /release rejects duplicate keys and 257-byte padded finding.
	for name, rawFinding := range map[string][]byte{
		"duplicate keys": []byte(`{"status":"normal","status":"above_threshold"}`),
		"257 bytes":      []byte(`{"status":"normal"}` + strings.Repeat(" ", 238)),
	} {
		r := call(t, h, http.MethodPost, "/v1/capabilities/release", "sys:"+factory, map[string]any{
			"move":         capwire.Move{GrantID: gotReceipt.ID, OperationID: "op-12345678", ActorKind: "system"},
			"findingBytes": rawFinding,
		})
		if r.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want 400", name, r.Code)
		}
	}

	// Valid finding with whitespace succeeds and preserves exact bytes & digest.
	rawOK := []byte("  {\"status\": \"above_threshold\"} \n")
	r := call(t, h, http.MethodPost, "/v1/capabilities/release", "sys:"+factory, map[string]any{
		"move":         capwire.Move{GrantID: gotReceipt.ID, OperationID: "op-12345678", ActorKind: "system", FindingDigest: capwire.FindingDigest(rawOK)},
		"findingBytes": rawOK,
	})
	if r.Code != http.StatusOK || len(fc.released) != 1 || !bytes.Equal(fc.released[0].finding.RawBytes, rawOK) {
		t.Fatalf("release = %d %s released=%+v", r.Code, r.Body, fc.released)
	}

	// Store failure maps to 503.
	fc.failErr = errors.New("db down")
	if r := call(t, h, http.MethodPost, "/v1/capabilities/get", "sys:"+factory, map[string]any{"id": gotReceipt.ID}); r.Code != http.StatusServiceUnavailable {
		t.Fatalf("store error = %d, want 503", r.Code)
	}
}
