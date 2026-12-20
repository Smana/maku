// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Smana/maku/internal/tlsreload"
)

func buildTLSConfig(certFile, keyFile, clientCAFile string, allowedSPIFFEIDs []string, log *slog.Logger) (*tls.Config, error) {
	if len(allowedSPIFFEIDs) == 0 {
		return nil, errors.New("credprovider: allowedSPIFFEIDs must not be empty")
	}
	if clientCAFile == "" {
		return nil, errors.New("credprovider: clientCAFile is required")
	}

	tlsCfg, err := tlsreload.Config(certFile, keyFile, log)
	if err != nil {
		return nil, fmt.Errorf("credprovider: server tls: %w", err)
	}

	caPEM, err := os.ReadFile(filepath.Clean(clientCAFile))
	if err != nil {
		return nil, fmt.Errorf("credprovider: read clientCAFile: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("credprovider: parse clientCAFile %q: no certificates found", clientCAFile)
	}

	allowed := make(map[string]struct{}, len(allowedSPIFFEIDs))
	for _, id := range allowedSPIFFEIDs {
		allowed[id] = struct{}{}
	}

	tlsCfg.ClientCAs = pool
	tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	// VerifyConnection runs on both full and resumed TLS 1.3 handshakes (gosec G123).
	tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
		for _, chain := range cs.VerifiedChains {
			if len(chain) == 0 {
				continue
			}
			for _, u := range chain[0].URIs {
				if _, ok := allowed[u.String()]; ok {
					return nil
				}
			}
		}
		return errors.New("credprovider: client certificate SPIFFE ID is not allowed")
	}
	return tlsCfg, nil
}
