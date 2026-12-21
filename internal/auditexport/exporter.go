// SPDX-License-Identifier: Apache-2.0

// Package auditexport delivers bounded capability audit outbox batches to an external HTTPS sink
// signed with HMAC-SHA256, applying exponential backoff on transient failures.
package auditexport

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

// Entry is one pending audit outbox record ready for external export.
type Entry struct {
	ID        int64           `json:"id"`
	AuditID   int64           `json:"auditID"`
	Priority  int16           `json:"priority"`
	Payload   json.RawMessage `json:"payload"`
	Attempts  int             `json:"attempts"`
	CreatedAt time.Time       `json:"createdAt"`
}

// Outbox is the consumer-side store contract for reading and acknowledging outbox batches.
type Outbox interface {
	Next(ctx context.Context, now time.Time, limit int) ([]Entry, error)
	MarkDelivered(ctx context.Context, ids []int64, now time.Time) error
	Retry(ctx context.Context, id int64, nextAttempt time.Time) error
}

// Exporter flushes pending audit outbox batches to an external HTTPS endpoint.
type Exporter struct {
	Outbox        Outbox
	Endpoint      string
	HTTP          *http.Client
	SigningSecret func() ([]byte, error)
	BatchSize     int
	Interval      time.Duration
	Now           func() time.Time
	Log           *slog.Logger
}

func (e *Exporter) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// FlushOnce reads one pending batch and POSTs it to e.Endpoint. Returns the number of delivered entries.
func (e *Exporter) FlushOnce(ctx context.Context) (int, error) {
	if e.Outbox == nil || e.Endpoint == "" || e.HTTP == nil {
		return 0, nil
	}
	limit := e.BatchSize
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	now := e.now()
	entries, err := e.Outbox.Next(ctx, now, limit)
	if err != nil || len(entries) == 0 {
		return 0, err
	}

	raw, err := json.Marshal(struct {
		APIVersion string  `json:"apiVersion"`
		SentAt     string  `json:"sentAt"`
		Entries    []Entry `json:"entries"`
	}{
		APIVersion: "capability-audit-export/v1",
		SentAt:     now.Format(time.RFC3339),
		Entries:    entries,
	})
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.Endpoint, bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Maku-Audit-Timestamp", ts)
	if e.SigningSecret != nil {
		key, kerr := e.SigningSecret()
		if kerr != nil {
			return 0, fmt.Errorf("auditexport: signing secret: %w", kerr)
		}
		if len(key) > 0 {
			mac := hmac.New(sha256.New, key)
			_, _ = mac.Write([]byte(ts + "."))
			_, _ = mac.Write(raw)
			req.Header.Set("X-Maku-Audit-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
	}

	resp, err := e.HTTP.Do(req)
	if err == nil {
		_, _ = httpx.ReadBody(resp.Body, 4<<10)
		_ = resp.Body.Close()
	}
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		for _, item := range entries {
			backoff := min(time.Duration(1<<min(item.Attempts, 6))*5*time.Second, 15*time.Minute)
			_ = e.Outbox.Retry(ctx, item.ID, now.Add(backoff))
		}
		if err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("auditexport: sink returned HTTP %d", resp.StatusCode)
	}

	ids := make([]int64, len(entries))
	for i, item := range entries {
		ids[i] = item.ID
	}
	if err := e.Outbox.MarkDelivered(ctx, ids, now); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// Run flushes pending batches on e.Interval until ctx is cancelled.
func (e *Exporter) Run(ctx context.Context) error {
	interval := e.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if _, err := e.FlushOnce(ctx); err != nil && e.Log != nil {
				e.Log.Warn("capability audit export failed", "err", err)
			}
		}
	}
}
