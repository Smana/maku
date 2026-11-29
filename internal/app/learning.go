// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	learningapi "github.com/Smana/maku/internal/learning/api"
	lconfig "github.com/Smana/maku/internal/learning/config"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/tlsreload"
	"github.com/Smana/maku/internal/version"
)

// RunLearning executes one maku-learning subcommand: api, reflect, evaluate, promote, retention,
// or migrate. Every role reads only its own database DSN from env/file and fails closed on a
// mismatched PostgreSQL current_user (A3, A25).
func RunLearning(ctx context.Context, log *slog.Logger, args []string, getenv func(string) string) error {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if len(args) == 0 {
		return errors.New("maku-learning: expected subcommand (api|reflect|evaluate|promote|retention|migrate)")
	}
	role := args[0]
	storeRole, err := lconfig.StoreRoleForSubcommand(role)
	if err != nil {
		return fmt.Errorf("maku-learning: %w", err)
	}

	fs := flag.NewFlagSet("maku-learning "+role, flag.ContinueOnError)
	cfgPath := fs.String("config", getenv("LEARNING_CONFIG"), "path to maku-learning config file")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("maku-learning %s: %w", role, err)
	}

	var cfg *lconfig.Config
	if *cfgPath != "" {
		cfg, err = lconfig.Load(*cfgPath, role)
	} else {
		cfg, err = lconfig.Parse([]byte("{}"), role)
	}
	if err != nil {
		return fmt.Errorf("maku-learning %s: %w", role, err)
	}
	dsn, err := cfg.ResolveDSN(getenv)
	if err != nil {
		return fmt.Errorf("maku-learning %s: %w", role, err)
	}

	switch role {
	case lconfig.RoleMigrate:
		applied, err := store.MigrateLearning(ctx, dsn, log)
		if err != nil {
			return fmt.Errorf("maku-learning migrate: %w", err)
		}
		log.Info("learning migrations complete", "applied", applied)
		return nil

	case lconfig.RoleRetention:
		ls, err := store.OpenLearning(ctx, dsn, storeRole)
		if err != nil {
			return fmt.Errorf("maku-learning retention: %w", err)
		}
		defer ls.Close()
		if err := ls.SchemaCurrent(ctx); err != nil {
			return fmt.Errorf("maku-learning retention: %w", err)
		}
		res, err := ls.PruneExpiredLearning(ctx)
		if err != nil {
			return fmt.Errorf("maku-learning retention: %w", err)
		}
		log.Info("learning retention complete",
			"episodes_deleted", res.EpisodesDeleted,
			"claims_deleted", res.ClaimsDeleted,
			"retrievals_deleted", res.RetrievalsDeleted)
		return nil
	}

	// Long-running roles (api, reflect, evaluate, promote): open pool as exact role, verify schema,
	// and expose Prometheus metrics with maku_learning_build_info{version} = 1.
	ls, err := store.OpenLearning(ctx, dsn, storeRole)
	if err != nil {
		return fmt.Errorf("maku-learning %s: %w", role, err)
	}
	defer ls.Close()
	if err := ls.SchemaCurrent(ctx); err != nil {
		return fmt.Errorf("maku-learning %s: %w", role, err)
	}

	exp, err := metrics.NewExporter(metrics.LearningBuildInfo, version.Version)
	if err != nil {
		return fmt.Errorf("maku-learning %s: metrics: %w", role, err)
	}
	defer func() { _ = exp.Shutdown(context.WithoutCancel(ctx)) }()

	var wg sync.WaitGroup
	errCh := make(chan error, 2)

	var metricsSrv *http.Server
	if cfg.MetricsListen != "" {
		mux := http.NewServeMux()
		mux.Handle("/metrics", exp.Handler())
		metricsSrv = &http.Server{
			Addr:              cfg.MetricsListen,
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
		ml, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.MetricsListen)
		if err != nil {
			return fmt.Errorf("maku-learning %s: metrics listen: %w", role, err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := metricsSrv.Serve(ml); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("metrics server: %w", err)
			}
		}()
	}

	if role == lconfig.RoleAPI {
		red, err := redact.New()
		if err != nil {
			return fmt.Errorf("maku-learning api: redactor: %w", err)
		}
		var auth learningapi.Authenticator
		if cfg.Auth.SharedSecretFile != "" {
			auth = learningapi.FileTokenAuthenticator{
				TokenFile: cfg.Auth.SharedSecretFile,
				Role:      "factory",
				Principal: "system:factory",
			}
		}
		apiSrv := learningapi.NewServer(learningapi.Options{
			Logger:        log,
			Authenticator: auth,
			Health:        ls,
			Episodes:      ls,
			Rollbacks:     ls,
			Redactor:      red,
		})
		apiSrv.RegisterEvidenceRoutes()
		apiSrv.RegisterRecallRoutes(ls)
		httpSrv := apiSrv.NewHTTPServer(cfg.Listen)
		if cfg.TLS != nil {
			tlsCfg, err := tlsreload.Config(cfg.TLS.CertFile, cfg.TLS.KeyFile, log)
			if err != nil {
				return fmt.Errorf("maku-learning api: tls: %w", err)
			}
			httpSrv.TLSConfig = tlsCfg
		}
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
		if err != nil {
			return fmt.Errorf("maku-learning api: listen: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var srvErr error
			if cfg.TLS != nil {
				srvErr = httpSrv.ServeTLS(ln, "", "")
			} else {
				srvErr = httpSrv.Serve(ln)
			}
			if srvErr != nil && !errors.Is(srvErr, http.ErrServerClosed) {
				errCh <- fmt.Errorf("api server: %w", srvErr)
			}
		}()
		log.Info("maku-learning api listening", "addr", ln.Addr().String(), "tls", cfg.TLS != nil)

		var runErr error
		select {
		case <-ctx.Done():
		case runErr = <-errCh:
		}
		drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(drainCtx)
		if metricsSrv != nil {
			_ = metricsSrv.Shutdown(drainCtx)
		}
		wg.Wait()
		return runErr
	}

	// Worker roles (reflect, evaluate, promote): wait on ctx.Done() with bounded poll timer;
	// full reflection, evaluation, and promotion loops attach in PRs 4–5.
	log.Info("maku-learning worker started", "role", role, "audience", cfg.Auth.Audience)
	ticker := time.NewTicker(time.Duration(cfg.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()
	var runErr error
	for runErr == nil {
		select {
		case <-ctx.Done():
			goto shutdown
		case runErr = <-errCh:
			goto shutdown
		case <-ticker.C:
			if err := ls.Recheck(ctx); err != nil {
				log.Warn("learning worker database recheck failed", "role", role, "err", err)
			}
		}
	}

shutdown:
	drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(drainCtx)
	}
	wg.Wait()
	return runErr
}
