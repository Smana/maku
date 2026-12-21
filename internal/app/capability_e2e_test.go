// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/bridgeapi"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/envelope"
	fapi "github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/capability"
	fconfig "github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// e2eBrokerStore backs both bridgeapi.Capabilities (:8443) and humanapi.Log (:8080) so released
// findings land in the room event log and fold into summary/v1 exactly as PostgreSQL does.
type e2eBrokerStore struct {
	mu       sync.Mutex
	enrolled map[string]string
	records  map[string]capwire.Record
	byReq    map[string]string
	seq      int
	events   map[string][]envelope.Event
	nextSeq  map[string]int64
	now      func() time.Time
}

func newE2EBrokerStore(now func() time.Time) *e2eBrokerStore {
	return &e2eBrokerStore{
		enrolled: map[string]string{},
		records:  map[string]capwire.Record{},
		byReq:    map[string]string{},
		events:   map[string][]envelope.Event{},
		nextSeq:  map[string]int64{},
		now:      now,
	}
}

func (s *e2eBrokerStore) EnrollCapability(_ context.Context, id, digest string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.enrolled[id]; ok && prev != digest {
		return store.ErrCapabilityConflict
	}
	s.enrolled[id] = digest
	return nil
}

func (s *e2eBrokerStore) ProposeCapability(_ context.Context, p capwire.Proposal) (capwire.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enrolled[p.BindingID] != p.Grant.ScopeDigest {
		return capwire.Receipt{}, store.ErrCapabilityConflict
	}
	rk := p.OriginIssuer + "|" + p.OriginSub + "|" + p.RequestID
	if id, ok := s.byReq[rk]; ok {
		r := s.records[id].Receipt
		r.Created = false
		return r, nil
	}
	s.seq++
	id := fmt.Sprintf("cap%024d", s.seq)
	state := capwire.GrantPending
	if p.Grant.Approval == capwire.ApprovalPreauthorized {
		state = capwire.GrantActive
	}
	rec := capwire.Record{
		Receipt:   capwire.Receipt{ID: id, State: state, Version: 1, Created: true},
		Grant:     p.Grant,
		CreatedAt: s.now(),
	}
	s.records[id] = rec
	s.byReq[rk] = id
	return rec.Receipt, nil
}

func (s *e2eBrokerStore) Capability(_ context.Context, id string) (capwire.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[id]
	if !ok {
		return capwire.Record{}, store.ErrNoCapability
	}
	return rec, nil
}

func (s *e2eBrokerStore) MoveCapability(_ context.Context, m capwire.Move) (capwire.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	if m.ExpectedVersion > 0 && rec.Receipt.Version != m.ExpectedVersion {
		return capwire.Receipt{}, store.ErrCapabilityConflict
	}
	switch m.Action {
	case capwire.MoveApprove:
		if rec.Receipt.State != capwire.GrantPending {
			return capwire.Receipt{}, store.ErrCapabilityState
		}
		rec.Receipt.State = capwire.GrantActive
	case capwire.MoveDeny, capwire.MoveRevoke:
		rec.Receipt.State = capwire.GrantRevoked
	case capwire.MoveReserve:
		if rec.Receipt.State != capwire.GrantActive {
			return capwire.Receipt{}, store.ErrCapabilityState
		}
		for _, op := range rec.Operations {
			if op.OperationID == m.OperationID {
				r := rec.Receipt
				r.Created = false
				return r, nil
			}
		}
		if rec.CallsSpent >= rec.Grant.MaxCalls {
			return capwire.Receipt{}, store.ErrCapabilityConflict
		}
		rec.CallsSpent++
		rec.Operations = append(rec.Operations, capwire.OperationRecord{
			OperationID: m.OperationID,
			State:       capwire.OpReserved,
			ProviderID:  m.ProviderID,
		})
	case capwire.MoveComplete, capwire.MoveUnknown, capwire.MoveHold:
		for i := range rec.Operations {
			if rec.Operations[i].OperationID == m.OperationID {
				switch m.Action {
				case capwire.MoveComplete:
					rec.Operations[i].State = m.OutcomeState
				case capwire.MoveHold:
					rec.Operations[i].State = capwire.OpHeld
				case capwire.MoveUnknown:
					rec.Operations[i].State = capwire.OpUnknown
				}
				rec.Operations[i].Reason = m.Reason
			}
		}
	}
	rec.Receipt.Version++
	rec.Receipt.Created = true
	s.records[m.GrantID] = rec
	return rec.Receipt, nil
}

func (s *e2eBrokerStore) OpenCapabilities(_ context.Context, _ string, _ int) ([]capwire.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []capwire.Record
	for _, r := range s.records {
		if r.Receipt.State == capwire.GrantPending || r.Receipt.State == capwire.GrantActive {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *e2eBrokerStore) CapabilitiesByRoom(_ context.Context, roomID string, _ int) ([]capwire.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []capwire.Record
	for _, r := range s.records {
		if r.Grant.Scope.Room == roomID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *e2eBrokerStore) ReleaseCapability(_ context.Context, m capwire.Move, f capwire.Finding, sentence string) (capwire.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[m.GrantID]
	if !ok {
		return capwire.Receipt{}, store.ErrNoCapability
	}
	for i := range rec.Operations {
		if rec.Operations[i].OperationID == m.OperationID {
			rec.Operations[i].State = capwire.OpCompleted
			rec.Operations[i].FindingDigest = m.FindingDigest
		}
	}
	rec.Receipt.Version++
	rec.Receipt.Created = true
	s.records[m.GrantID] = rec

	room := rec.Grant.Scope.Room
	s.nextSeq[room]++
	payload, _ := json.Marshal(envelope.MessagePayload{
		Kind: envelope.KindCapabilityFinding,
		Text: sentence,
		CapabilityFinding: &envelope.CapabilityFindingRecord{
			GrantID:       rec.Receipt.ID,
			OperationID:   m.OperationID,
			BindingID:     rec.Grant.Scope.BindingID,
			Operation:     rec.Grant.Scope.Operation,
			Target:        rec.Grant.Scope.Target,
			Environment:   rec.Grant.Scope.Environment,
			Schema:        f.Schema,
			Status:        f.Status,
			FindingDigest: m.FindingDigest,
		},
	})
	s.events[room] = append(s.events[room], envelope.Event{
		V:       1,
		Seq:     s.nextSeq[room],
		RoomID:  room,
		TS:      s.now(),
		Origin:  envelope.OriginBroker,
		Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"},
		Type:    envelope.Message,
		Payload: payload,
	})
	return rec.Receipt, nil
}

// humanapi.Log implementation over s.events.
func (s *e2eBrokerStore) Range(_ context.Context, roomID string, afterSeq int64, limit int) ([]envelope.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []envelope.Event
	for _, ev := range s.events[roomID] {
		if ev.Seq > afterSeq {
			out = append(out, ev)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *e2eBrokerStore) Room(_ context.Context, id string) (store.RoomState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return store.RoomState{ID: id, LastSeq: s.nextSeq[id]}, nil
}

func (s *e2eBrokerStore) Queue(context.Context, string) ([]store.Queued, error) { return nil, nil }
func (s *e2eBrokerStore) OpenApprovals(context.Context, string) ([]store.Approval, error) {
	return nil, nil
}
func (s *e2eBrokerStore) LastTaskState(context.Context, string, int64) (json.RawMessage, error) {
	return nil, nil
}
func (s *e2eBrokerStore) TaskStateAt(context.Context, string, int64, int64) (json.RawMessage, error) {
	return nil, nil
}
func (s *e2eBrokerStore) TaskReasons(context.Context, map[string]int64) (map[string]string, error) {
	return map[string]string{}, nil
}
func (s *e2eBrokerStore) LastEventAt(context.Context, []string) (map[string]time.Time, error) {
	return map[string]time.Time{}, nil
}
func (s *e2eBrokerStore) SealedSince(context.Context, time.Time, int) ([]store.RoomState, error) {
	return nil, nil
}

type e2eHub struct{}

func (e2eHub) Subscribe(context.Context, string) (*fanout.Sub, error) { return nil, nil }
func (e2eHub) SubscribeWithViewer(context.Context, string, fanout.Viewer) (*fanout.Sub, error) {
	return nil, nil
}
func (e2eHub) Presence(string) []fanout.Viewer { return nil }
func (e2eHub) Unsubscribe(*fanout.Sub)         {}

type e2eRuns struct{}

func (e2eRuns) InRoom(string) []runwatch.Run { return nil }

type e2eTokenAuth map[string]authn.Principal

func (a e2eTokenAuth) Authenticate(r *http.Request) (authn.Principal, error) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	p, ok := a[tok]
	if !ok {
		return authn.Principal{}, authn.ErrUnauthenticated
	}
	p.AccessToken = tok
	p.Expiry = time.Now().Add(time.Hour)
	return p, nil
}

func newE2EPKI(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, string, *x509.CertPool) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "e2e-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	caFile := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return caCert, caKey, caFile, pool
}

func issueE2ECert(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, serial int64, spiffeURI string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(spiffeURI)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: spiffeURI},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		URIs:         []*url.URL{u},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestCapabilityMultiplayerEndToEnd(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const (
		roomID       = "3buqdlot"
		repoName     = "Smana/orders-api"
		factoryName  = "maku-prod"
		providerPeer = "spiffe://cluster.local/ns/maku-providers/sa/aws-diag"
		factoryPeer  = "spiffe://cluster.local/ns/agent-system/sa/agent-factory"
		secretMarker = "SECRET_MARKER_E2E_998877"
		mappingDig   = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)

	caCert, caKey, caFile, pool := newE2EPKI(t)
	brokerCert := issueE2ECert(t, caCert, caKey, 2, "spiffe://cluster.local/ns/agent-system/sa/room-broker")
	factoryCert := issueE2ECert(t, caCert, caKey, 3, factoryPeer)
	providerCert := issueE2ECert(t, caCert, caKey, 4, providerPeer)

	// 1. Broker :8443 (bridgeapi) over TLS backed by shared e2eBrokerStore.
	bs := newE2EBrokerStore(func() time.Time { return now })
	bridgeSrv := &bridgeapi.Server{
		Systems: e2eTokenAuth{
			"factory-sys-tok": {Kind: envelope.ActorSystem, ID: fconfig.PrincipalFactory},
		},
		Capabilities:     bs,
		CapabilityClient: fconfig.PrincipalFactory,
		Limits:           bridgeapi.Limits{Rate: 1000, Burst: 1000, InFlight: 100},
	}
	bridgeTS := httptest.NewUnstartedServer(bridgeSrv.Routes())
	bridgeTS.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{brokerCert}}
	bridgeTS.StartTLS()
	defer bridgeTS.Close()

	// 2. Factory rooms.Client talking to Broker :8443 over TLS.
	tokFile := filepath.Join(t.TempDir(), "factory.tok")
	if err := os.WriteFile(tokFile, []byte("factory-sys-tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roomsClient, err := rooms.New(bridgeTS.URL, tokFile, httpx.New(5*time.Second, pool), nil)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Isolated diagnostic provider over mTLS (verifies factory client cert, redeems permit over
	//    mTLS back to coordinator, and returns a bounded health-status-v1 finding).
	var providerCalls atomic.Int32
	var coordURL atomic.Value
	providerHTTP := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:   tls.VersionTLS13,
				RootCAs:      pool,
				Certificates: []tls.Certificate{providerCert},
			},
		},
	}
	providerMux := http.NewServeMux()
	providerMux.HandleFunc("POST /v1/operations", func(w http.ResponseWriter, r *http.Request) {
		var d capwire.Dispatch
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			http.Error(w, "bad dispatch", http.StatusBadRequest)
			return
		}
		// Online redemption back to the factory coordinator over mTLS.
		rawD, _ := json.Marshal(d)
		redeemReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, coordURL.Load().(string)+"/v1/capabilities/redeem", bytes.NewReader(rawD))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		redeemReq.Header.Set("Content-Type", "application/json")
		redeemResp, err := providerHTTP.Do(redeemReq)
		if err != nil {
			http.Error(w, "redeem failed: "+secretMarker, http.StatusBadGateway)
			return
		}
		_ = redeemResp.Body.Close()
		if redeemResp.StatusCode != http.StatusOK {
			http.Error(w, "redeem refused: "+secretMarker, http.StatusForbidden)
			return
		}
		providerCalls.Add(1)
		// Construct bounded finding without secretMarker (raw telemetry stays strictly inside provider).
		findingBytes := []byte(`{"status":"` + capwire.StatusAboveThreshold + `"}`)
		sum := sha256.Sum256(findingBytes)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(capwire.Result{
			OperationID:   d.OperationID,
			State:         capwire.OpCompleted,
			Schema:        capwire.SchemaHealthStatusV1,
			FindingBytes:  findingBytes,
			FindingDigest: "sha256:" + hex.EncodeToString(sum[:]),
		})
	})
	providerTS := httptest.NewUnstartedServer(providerMux)
	providerTS.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{providerCert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	providerTS.StartTLS()
	defer providerTS.Close()

	// 4. Factory config, coordinator + mTLS listener, and factory API (:8082 over TLS).
	cfg := &fconfig.Config{
		Factory:      factoryName,
		Repositories: []fconfig.Repository{{Name: repoName, Maintainers: []string{"alice"}}},
		API:          fconfig.API{HumanIssuer: "https://idp.example"},
		CapabilityTargets: map[string]fconfig.CapabilityTarget{
			"prod-orders-db": {
				Provider:      "aws-diag",
				Origin:        providerTS.URL,
				PeerIdentity:  providerPeer,
				Environment:   capwire.EnvProduction,
				MappingDigest: mappingDig,
				MaxConcurrent: 2,
			},
		},
		Capabilities: map[string]fconfig.CapabilityBinding{
			"prod-rds-health-v1": {
				Repository:     repoName,
				Target:         "prod-orders-db",
				Operation:      capwire.OpDatabaseHealth,
				Allow:          []string{"sre-oncall"},
				Approval:       capwire.ApprovalPreauthorized,
				Output:         capwire.SchemaHealthStatusV1,
				Audience:       capwire.AudienceRoomHistoryV1,
				MaxDuration:    fconfig.Duration{Duration: 2 * time.Minute},
				MaxCalls:       1,
				MaxConcurrent:  1,
				MaxResultBytes: capwire.DefaultMaxResultBytes,
			},
			"prod-rds-reviewed-v1": {
				Repository:     repoName,
				Target:         "prod-orders-db",
				Operation:      capwire.OpDatabaseHealth,
				Allow:          []string{"sre-oncall"},
				Approval:       capwire.ApprovalReview,
				Review:         []string{"db-approvers"},
				Output:         capwire.SchemaHealthStatusV1,
				Audience:       capwire.AudienceRoomHistoryV1,
				MaxDuration:    fconfig.Duration{Duration: 2 * time.Minute},
				MaxCalls:       1,
				MaxConcurrent:  1,
				MaxResultBytes: capwire.DefaultMaxResultBytes,
			},
		},
	}

	// Enroll configured bindings with the broker ledger over TLS.
	for id := range cfg.Capabilities {
		b, ok := cfg.Capability(id)
		if !ok {
			t.Fatalf("missing binding %s", id)
		}
		if err := roomsClient.EnrollCapability(t.Context(), b.ID, capwire.ScopeDigest(b)); err != nil {
			t.Fatalf("EnrollCapability(%s): %v", b.ID, err)
		}
	}

	provClient, err := capability.NewClient(capability.ClientOptions{
		Origin:       providerTS.URL,
		PeerIdentity: providerPeer,
		Roots:        pool,
		ClientCert:   func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &factoryCert, nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	scheme := runtime.NewScheme()
	_ = factoryv1.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	taskObj := &factoryv1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: "agent-system", UID: types.UID("task-uid-e2e")},
		Spec:       factoryv1.TaskSpec{Repository: repoName, DataClass: "public"},
		Status:     factoryv1.TaskStatus{Phase: factoryv1.PhaseImplementing, RoomRef: roomID},
	}
	roomObj := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: "agent-system", UID: types.UID("room-uid-e2e")},
		Spec:       v1alpha1.RoomSpec{Repository: repoName, Owner: "human:alice", DataClass: "public"},
		Status:     v1alpha1.RoomStatus{Phase: "Open"},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(taskObj, roomObj).Build()

	proofFn := func(_ context.Context, _ string, _ []string) (capwire.Proof, error) {
		return capwire.Proof{
			Factory:    factoryName,
			IDs:        []string{"prod-rds-health-v1", "prod-rds-reviewed-v1"},
			Merge:      strings.Repeat("c", 40),
			ReviewedAt: now.Add(-time.Hour),
		}, nil
	}
	coord := &capability.Coordinator{
		Ledger: roomsClient,
		Rechecker: &factoryCapabilityRechecker{
			cur:    func() *fconfig.Config { return cfg },
			proof:  proofFn,
			reader: k8sClient,
			ns:     "agent-system",
		},
		ProviderFor: func(id string) (capability.Provider, bool) {
			if id == "aws-diag" {
				return provClient, true
			}
			return nil, false
		},
		Now: func() time.Time { return now },
	}
	coordTS := httptest.NewUnstartedServer(coord.Handler())
	coordTS.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{factoryCert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	coordTS.StartTLS()
	defer coordTS.Close()
	coordURL.Store(coordTS.URL)

	users := e2eTokenAuth{
		"tok-alice": {Kind: envelope.ActorHuman, ID: "human:alice", Sub: "alice", Groups: []string{"agents-admin", "sre-oncall"}, ClientID: "web-ui"},
		"tok-bob":   {Kind: envelope.ActorHuman, ID: "human:bob", Sub: "bob", Groups: []string{"agents-admin"}, ClientID: "web-ui"},
		"tok-carol": {Kind: envelope.ActorHuman, ID: "human:carol", Sub: "carol", Groups: []string{"agents-admin", "db-approvers"}, ClientID: "web-ui"},
		"tok-cli":   {Kind: envelope.ActorHuman, ID: "human:alice", Sub: "alice", Groups: []string{"agents-admin", "sre-oncall"}, ClientID: "maku-cli"},
		"tok-mcp":   {Kind: envelope.ActorHuman, ID: "human:alice", Sub: "alice", Groups: []string{"agents-admin", "sre-oncall"}, ClientID: "mcp-cli"},
	}

	previewKeyFile := filepath.Join(t.TempDir(), "preview.key")
	if err := os.WriteFile(previewKeyFile, []byte("e2e-preview-hmac-key-at-least-32-bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	factorySrv := &fapi.Server{
		Auth:      users,
		Cfg:       cfg,
		Rooms:     k8sClient,
		Namespace: "agent-system",
		Now:       func() time.Time { return now },
		Capabilities: &fapi.CapabilityBackend{
			Ledger:        roomsClient,
			Coordinator:   coord,
			ReviewedProof: proofFn,
			RoomOpen: func(_ context.Context, _ string) (string, bool, error) {
				return string(roomObj.UID), true, nil
			},
			PreviewKey:   fapi.FilePreviewKey(previewKeyFile),
			WebClientIDs: func() []string { return []string{"web-ui"} },
		},
	}
	factoryTS := httptest.NewUnstartedServer(factorySrv.Handler())
	factoryTS.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{factoryCert}}
	factoryTS.StartTLS()
	defer factoryTS.Close()

	// 5. Broker :8080 (humanapi) proxying to factoryTS over TLS.
	humanSrv := &humanapi.Server{
		Humans:       users,
		Groups:       policy.Groups{Admin: "agents-admin", Member: "agents-member"},
		WebClient:    func() string { return "web-ui" },
		PublicURL:    "https://rooms.example",
		Rooms:        k8sClient,
		Namespace:    "agent-system",
		Log:          bs,
		Hub:          e2eHub{},
		Runs:         e2eRuns{},
		Needs:        true,
		MCPDirect:    true,
		MCPClient:    func() string { return "mcp-cli" },
		Capabilities: runrequest.Factory{URL: factoryTS.URL, CAFile: caFile},
		Now:          func() time.Time { return now },
	}
	humanTS := httptest.NewServer(humanSrv.Routes())
	defer humanTS.Close()

	postCap := func(tok, origin string, act capwire.Action) (int, []byte) {
		raw, _ := json.Marshal(act)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, humanTS.URL+"/api/rooms/"+roomID+"/capabilities", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := humanTS.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}

	getJSON := func(tok, path string) (int, []byte) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, humanTS.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := humanTS.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}

	// --- Act 1: Alice lists and executes one-click preauthorized check ---
	code, body := postCap("tok-alice", "https://rooms.example", capwire.Action{Kind: capwire.ActionList})
	if code != http.StatusOK {
		t.Fatalf("alice list = %d %s", code, body)
	}
	var aliceList capwire.View
	_ = json.Unmarshal(body, &aliceList)
	var preauth, reviewed capwire.ActionItem
	for _, a := range aliceList.Actions {
		switch a.BindingID {
		case "prod-rds-health-v1":
			preauth = a
		case "prod-rds-reviewed-v1":
			reviewed = a
		}
	}
	if preauth.Preview == nil || reviewed.Preview == nil {
		t.Fatalf("expected both pre-signed previews for Alice, got %+v", aliceList.Actions)
	}

	code, body = postCap("tok-alice", "https://rooms.example", *preauth.Preview)
	if code != http.StatusOK {
		t.Fatalf("alice one-click run = %d %s", code, body)
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("providerCalls = %d, want 1", providerCalls.Load())
	}

	// Summary folds the broker-originated capability finding with zero secret leakage.
	code, sumBody := getJSON("tok-alice", "/api/rooms/"+roomID+"/summary")
	if code != http.StatusOK {
		t.Fatalf("GET summary = %d %s", code, sumBody)
	}
	if strings.Contains(string(sumBody), secretMarker) {
		t.Fatalf("summary leaked raw provider secret marker")
	}
	var sum summary.Summary
	_ = json.Unmarshal(sumBody, &sum)
	if len(sum.Capabilities) != 1 || sum.Capabilities[0].Status != capwire.StatusAboveThreshold || sum.Capabilities[0].Target != "prod-orders-db" {
		t.Fatalf("summary.Capabilities = %+v", sum.Capabilities)
	}

	// --- Act 2: Bob takes over; unauthorized human, CLI, MCP, and cross-origin are all refused ---
	code, bobBody := postCap("tok-bob", "https://rooms.example", capwire.Action{Kind: capwire.ActionList})
	if code != http.StatusOK {
		t.Fatalf("bob list = %d %s", code, bobBody)
	}
	var bobView capwire.View
	_ = json.Unmarshal(bobBody, &bobView)
	if len(bobView.Actions) != 0 || len(bobView.Grants) != 0 {
		t.Fatalf("unauthorized bob saw capabilities: %+v", bobView)
	}
	if code, _ := postCap("tok-bob", "https://rooms.example", *preauth.Preview); code != http.StatusConflict {
		t.Fatalf("bob replay of alice preview = %d, want 409", code)
	}
	if code, _ := postCap("tok-cli", "https://rooms.example", capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("cli client = %d, want 403", code)
	}
	if code, _ := postCap("tok-mcp", "https://rooms.example", capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("mcp client = %d, want 403", code)
	}
	if code, _ := postCap("tok-alice", "https://evil.example", capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("cross-origin = %d, want 403", code)
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("refused calls must never reach provider: got %d, want 1", providerCalls.Load())
	}

	// --- Act 3: Reviewed capability surfaces in Carol's Needs you inbox and completes on approval ---
	code, revBody := postCap("tok-alice", "https://rooms.example", *reviewed.Preview)
	if code != http.StatusOK {
		t.Fatalf("alice reviewed request = %d %s", code, revBody)
	}
	var revView capwire.View
	_ = json.Unmarshal(revBody, &revView)
	if revView.Receipt == nil || revView.Receipt.State != capwire.GrantPending {
		t.Fatalf("expected pending receipt, got %+v", revView.Receipt)
	}
	grantID := revView.Receipt.ID

	// Carol sees the review in GET /api/needs; Alice does not.
	code, carolNeedsRaw := getJSON("tok-carol", "/api/needs")
	if code != http.StatusOK {
		t.Fatalf("carol /api/needs = %d %s", code, carolNeedsRaw)
	}
	var carolNeeds struct {
		Items []summary.Need `json:"items"`
	}
	_ = json.Unmarshal(carolNeedsRaw, &carolNeeds)
	foundNeed := false
	for _, n := range carolNeeds.Items {
		if n.Kind == summary.NeedCapabilityApproval && n.ID == grantID && strings.HasSuffix(n.URL, "#capability-"+grantID) {
			foundNeed = true
		}
	}
	if !foundNeed {
		t.Fatalf("carol /api/needs missing capability_approval %s: %+v", grantID, carolNeeds.Items)
	}

	code, aliceNeedsRaw := getJSON("tok-alice", "/api/needs")
	if code != http.StatusOK {
		t.Fatalf("alice /api/needs = %d %s", code, aliceNeedsRaw)
	}
	if strings.Contains(string(aliceNeedsRaw), grantID) {
		t.Fatalf("requester alice must not see self-approval in /api/needs: %s", aliceNeedsRaw)
	}

	// Carol loads her capability view, Alice cannot use Carol's approve preview, Carol approves -> runs!
	_, carolCapRaw := postCap("tok-carol", "https://rooms.example", capwire.Action{Kind: capwire.ActionList})
	var carolView capwire.View
	_ = json.Unmarshal(carolCapRaw, &carolView)
	var pendingGrant capwire.GrantView
	for _, g := range carolView.Grants {
		if g.GrantID == grantID {
			pendingGrant = g
		}
	}
	if !pendingGrant.CanApprove || pendingGrant.ApprovePreview == nil {
		t.Fatalf("carol missing approve preview for %s: %+v", grantID, carolView.Grants)
	}
	if code, _ := postCap("tok-alice", "https://rooms.example", *pendingGrant.ApprovePreview); code != http.StatusForbidden {
		t.Fatalf("alice self-approve = %d, want 403", code)
	}
	code, appBody := postCap("tok-carol", "https://rooms.example", *pendingGrant.ApprovePreview)
	if code != http.StatusOK {
		t.Fatalf("carol approve = %d %s", code, appBody)
	}
	if providerCalls.Load() != 2 {
		t.Fatalf("providerCalls after approval = %d, want 2 (body=%s)", providerCalls.Load(), appBody)
	}

	// Second finding appears in summary/v1 and disappears from Carol's /api/needs.
	_, sumBody2 := getJSON("tok-carol", "/api/rooms/"+roomID+"/summary")
	var sum2 summary.Summary
	_ = json.Unmarshal(sumBody2, &sum2)
	if len(sum2.Capabilities) != 2 {
		t.Fatalf("expected 2 folded findings after approved run, got %+v", sum2.Capabilities)
	}
	_, carolNeedsAfter := getJSON("tok-carol", "/api/needs")
	if strings.Contains(string(carolNeedsAfter), grantID) {
		t.Fatalf("approved review %s must disappear from /api/needs: %s", grantID, carolNeedsAfter)
	}
}
