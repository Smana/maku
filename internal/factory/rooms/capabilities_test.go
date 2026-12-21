// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"bytes"
	"context"
	"crypto/x509"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Smana/maku/internal/bridgeapi"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/store"
)

type memCapabilities struct {
	enrolled map[string]string
	records  map[string]capwire.Record
	released [][]byte
}

func (m *memCapabilities) EnrollCapability(_ context.Context, id, digest string) error {
	if prev, ok := m.enrolled[id]; ok && prev != digest {
		return store.ErrCapabilityConflict
	}
	m.enrolled[id] = digest
	return nil
}

func (m *memCapabilities) ProposeCapability(_ context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	id := "cap0123456789abcdef012345"
	r := capwire.Receipt{ID: id, State: capwire.GrantActive, Version: 1, Created: true}
	m.records[id] = capwire.Record{Grant: p.Grant, Receipt: r}
	return r, nil
}

func (m *memCapabilities) Capability(_ context.Context, id string) (capwire.Record, error) {
	r, ok := m.records[id]
	if !ok {
		return capwire.Record{}, store.ErrNoCapability
	}
	return r, nil
}

func (m *memCapabilities) MoveCapability(_ context.Context, mv capwire.Move) (capwire.Receipt, error) {
	r, ok := m.records[mv.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	r.Receipt.Version++
	r.Receipt.Created = true
	m.records[mv.GrantID] = r
	return r.Receipt, nil
}

func (m *memCapabilities) OpenCapabilities(_ context.Context, _ string, _ int) ([]capwire.Record, error) {
	out := make([]capwire.Record, 0, len(m.records))
	for _, r := range m.records {
		out = append(out, r)
	}
	return out, nil
}

func (m *memCapabilities) CapabilitiesByRoom(_ context.Context, room string, _ int) ([]capwire.Record, error) {
	var out []capwire.Record
	for _, r := range m.records {
		if r.Grant.Scope.Room == room {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memCapabilities) ReleaseCapability(_ context.Context, mv capwire.Move, f capwire.Finding, _ string) (capwire.Receipt, error) {
	r, ok := m.records[mv.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	m.released = append(m.released, bytes.Clone(f.RawBytes))
	return capwire.Receipt{ID: mv.GrantID, State: r.Receipt.State, Version: r.Receipt.Version, Created: true}, nil
}

func TestCapabilityContract(t *testing.T) {
	mc := &memCapabilities{enrolled: map[string]string{}, records: map[string]capwire.Record{}}
	srv := &bridgeapi.Server{
		Log:              &memLog{events: map[string][]envelope.Event{"3kq7x2ma": {}}, keys: map[string]envelope.Event{}},
		Redactor:         noRedact{},
		Runs:             systems{},
		Systems:          systems{},
		Watch:            noRuns{},
		Capabilities:     mc,
		CapabilityClient: "system:factory",
	}
	ts := httptest.NewTLSServer(srv.Routes())
	t.Cleanup(ts.Close)

	roots := x509.NewCertPool()
	roots.AddCert(ts.Certificate())
	tok := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tok, []byte("factory-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := New(ts.URL, tok, httpx.New(5*time.Second, roots), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	digest := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	if err := c.EnrollCapability(ctx, "payments-health-v1", digest); err != nil {
		t.Fatalf("EnrollCapability: %v", err)
	}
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
	rec, err := c.ProposeCapability(ctx, prop)
	if err != nil || !rec.Created {
		t.Fatalf("ProposeCapability = (%+v, %v)", rec, err)
	}
	got, err := c.Capability(ctx, rec.ID)
	if err != nil || got.Receipt.ID != rec.ID {
		t.Fatalf("Capability = (%+v, %v)", got, err)
	}
	openRecs, err := c.OpenCapabilities(ctx, "", 10)
	if err != nil || len(openRecs) != 1 {
		t.Fatalf("OpenCapabilities = (%+v, %v)", openRecs, err)
	}
	roomRecs, err := c.CapabilitiesByRoom(ctx, "3kq7x2ma", 10)
	if err != nil || len(roomRecs) != 1 {
		t.Fatalf("CapabilitiesByRoom = (%+v, %v)", roomRecs, err)
	}
	rawFinding := []byte("  {\"status\":\"normal\"} ")
	rel, err := c.ReleaseCapability(ctx, capwire.Move{
		GrantID: rec.ID, OperationID: "op-12345678", ActorKind: "system", FindingDigest: capwire.FindingDigest(rawFinding),
	}, rawFinding)
	if err != nil || !rel.Created || len(mc.released) != 1 || !bytes.Equal(mc.released[0], rawFinding) {
		t.Fatalf("ReleaseCapability = (%+v, %v) released=%q", rel, err, mc.released)
	}
	if _, err := c.OpenCapabilities(ctx, "", 101); err == nil {
		t.Fatal("limit 101 succeeded, want error")
	}
}
