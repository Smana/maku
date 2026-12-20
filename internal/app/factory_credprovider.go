// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/credprovider"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/hardening"
)

// factoryCredProvider builds the all-replica mTLS gRPC CredentialProvider server
// when cfg.CredProvider.Listen is configured, or returns (nil, nil) when disabled.
func factoryCredProvider(cfg *config.Config, current func() *config.Config, runsCache, tasks, ledgers client.Reader, ns string, met *fmetrics.Set, log *slog.Logger) (*credprovider.Server, error) {
	if cfg.CredProvider.Listen == "" {
		return nil, nil
	}
	mt := agentsMinter(cfg, met, log)
	if mt == nil {
		return nil, fmt.Errorf("credProvider.listen is set (%s) but no run-token GitHub App is configured (enable runTokens or demo)", cfg.CredProvider.Listen)
	}
	var cm credprovider.Metrics
	if met != nil {
		cm = met
	}
	cp := cfg.CredProvider
	return &credprovider.Server{
		Listen:           cp.Listen,
		CertFile:         cp.TLS.CertFile,
		KeyFile:          cp.TLS.KeyFile,
		ClientCAFile:     cp.ClientCAFile,
		AllowedSPIFFEIDs: cp.AllowedSPIFFEIDs,
		ProviderName:     cp.ProviderName,
		ActorTrustDomain: cp.ActorTrustDomain,
		Minter:           mt,
		Runs:             runsCache,
		Tasks:            tasks,
		Kind:             cfg.Runs.Kind,
		AtespaceFor:      cfg.Runs.AtespaceFor,
		TaskNamespace:    ns,
		Reserved: func(ctx context.Context, id string) (string, string, bool, error) {
			r, ok, err := ledger.Held(ctx, ledgers, ns, time.Now(), id)
			return r.Repository, r.Role, ok, err
		},
		Enforced: func(repo string) []hardening.OutputType { return current().Hardening.EnforcedFor(repo) },
		Metrics:  cm,
		Log:      log,
		Now:      time.Now,
	}, nil
}
