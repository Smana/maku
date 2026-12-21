// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	fconfig "github.com/Smana/maku/internal/factory/config"
)

func TestNewBrokerAuditExporter_LeaderElectedAndReadsSecretAtUse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "secret")
	if err := os.WriteFile(secretPath, []byte("first-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := newBrokerAuditExporter(fconfig.CapabilityAuditExport{
		Endpoint:          "https://siem.example.test/audit",
		SigningSecretFile: secretPath,
		BatchSize:         50,
		Interval:          fconfig.Duration{Duration: 10 * time.Second},
	}, nil, slog.New(slog.DiscardHandler))

	if !b.NeedLeaderElection() {
		t.Fatal("expected leader-elected runnable")
	}
	if b.exporter.BatchSize != 50 || b.exporter.Interval != 10*time.Second {
		t.Fatalf("unexpected exporter settings: batch=%d interval=%v", b.exporter.BatchSize, b.exporter.Interval)
	}
	got, err := b.exporter.SigningSecret()
	if err != nil || string(got) != "first-secret" {
		t.Fatalf("first secret = %q, %v", got, err)
	}
	if err := os.WriteFile(secretPath, []byte("rotated-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = b.exporter.SigningSecret()
	if err != nil || string(got) != "rotated-secret" {
		t.Fatalf("rotated secret = %q, %v", got, err)
	}
}
