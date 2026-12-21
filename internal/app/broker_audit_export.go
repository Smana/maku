// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/Smana/maku/internal/auditexport"
	fconfig "github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/store"
)

type storeAuditOutbox struct {
	st *store.Store
}

func (s storeAuditOutbox) Next(ctx context.Context, now time.Time, limit int) ([]auditexport.Entry, error) {
	rows, err := s.st.NextCapabilityAuditOutbox(ctx, now, limit)
	if err != nil {
		return nil, err
	}
	out := make([]auditexport.Entry, len(rows))
	for i, r := range rows {
		out[i] = auditexport.Entry{
			ID:        r.ID,
			AuditID:   r.AuditID,
			Priority:  r.Priority,
			Payload:   r.Payload,
			Attempts:  r.Attempts,
			CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

func (s storeAuditOutbox) MarkDelivered(ctx context.Context, ids []int64, now time.Time) error {
	return s.st.MarkCapabilityAuditDelivered(ctx, ids, now)
}

func (s storeAuditOutbox) Retry(ctx context.Context, id int64, nextAttempt time.Time) error {
	return s.st.RetryCapabilityAuditOutbox(ctx, id, nextAttempt)
}

// brokerAuditExporter runs the leader-only capability_audit_outbox HTTPS exporter.
type brokerAuditExporter struct {
	exporter *auditexport.Exporter
}

var _ manager.LeaderElectionRunnable = (*brokerAuditExporter)(nil)

func (*brokerAuditExporter) NeedLeaderElection() bool { return true }

func (b *brokerAuditExporter) Start(ctx context.Context) error {
	return b.exporter.Run(ctx)
}

func newBrokerAuditExporter(cfg fconfig.CapabilityAuditExport, st *store.Store, log *slog.Logger) *brokerAuditExporter {
	var secretFn func() ([]byte, error)
	if cfg.SigningSecretFile != "" {
		path := filepath.Clean(cfg.SigningSecretFile)
		secretFn = func() ([]byte, error) {
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			return bytes.TrimSpace(raw), nil
		}
	}
	interval := cfg.Interval.Duration
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &brokerAuditExporter{
		exporter: &auditexport.Exporter{
			Outbox:        storeAuditOutbox{st: st},
			Endpoint:      cfg.Endpoint,
			HTTP:          httpx.New(15*time.Second, nil),
			SigningSecret: secretFn,
			BatchSize:     cfg.BatchSize,
			Interval:      interval,
			Now:           time.Now,
			Log:           log,
		},
	}
}
