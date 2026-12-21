// SPDX-License-Identifier: Apache-2.0

package auditexport

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeOutbox struct {
	entries   []Entry
	delivered []int64
	retried   map[int64]time.Time
}

func (f *fakeOutbox) Next(_ context.Context, _ time.Time, _ int) ([]Entry, error) {
	return f.entries, nil
}
func (f *fakeOutbox) MarkDelivered(_ context.Context, ids []int64, _ time.Time) error {
	f.delivered = append(f.delivered, ids...)
	return nil
}
func (f *fakeOutbox) Retry(_ context.Context, id int64, next time.Time) error {
	if f.retried == nil {
		f.retried = map[int64]time.Time{}
	}
	f.retried[id] = next
	return nil
}

func TestExporterSignsAndRetries(t *testing.T) {
	now := time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC)
	secret := []byte("super-secret-audit-signing-key-32b")

	var gotSig, gotTS string
	var gotBody []byte
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Maku-Audit-Signature")
		gotTS = r.Header.Get("X-Maku-Audit-Timestamp")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	ob := &fakeOutbox{
		entries: []Entry{{ID: 7, AuditID: 99, Priority: 2, Payload: json.RawMessage(`{"action":"release"}`), CreatedAt: now}},
	}
	exp := &Exporter{
		Outbox:        ob,
		Endpoint:      srv.URL,
		HTTP:          srv.Client(),
		SigningSecret: func() ([]byte, error) { return secret, nil },
		Now:           func() time.Time { return now },
	}

	// Happy path: signed and marked delivered.
	n, err := exp.FlushOnce(t.Context())
	if err != nil || n != 1 || len(ob.delivered) != 1 || ob.delivered[0] != 7 {
		t.Fatalf("FlushOnce = (%d, %v), delivered=%v", n, err, ob.delivered)
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(gotTS + "."))
	_, _ = mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("signature = %q, want %q", gotSig, wantSig)
	}

	// Sink 503 schedules backoff retry.
	status = http.StatusServiceUnavailable
	if _, err := exp.FlushOnce(t.Context()); err == nil {
		t.Fatal("expected error on 503")
	}
	if next, ok := ob.retried[7]; !ok || !next.After(now) {
		t.Fatalf("expected retry timestamp after now, got %v", ob.retried)
	}
}
