// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Smana/maku/internal/version"
)

// opsDrain bounds the ops listener's own drain, after the App's.
const opsDrain = 2 * time.Second

// drainFlag is /readyz's "shutting down": true once the process context ended (a signal) or Begin
// ran. A serving listener that dies cancels the run's own context, not the process's, so the signal
// alone would leave /readyz answering 200 while the other listeners drain.
type drainFlag struct {
	process context.Context
	begun   atomic.Bool
}

func newDrainFlag(process context.Context) *drainFlag { return &drainFlag{process: process} }

// Begin marks the shutdown as started, whatever started it.
func (d *drainFlag) Begin() { d.begun.Store(true) }

// Draining reports whether the process has begun shutting down.
func (d *drainFlag) Draining() bool { return d.begun.Load() || d.process.Err() != nil }

// opsHandler serves :9090: /metrics, /healthz (the process answers) and /readyz (not draining). The
// App has no dependency it can probe cheaply: the broker and Slack are checked by use.
func opsHandler(draining func() bool, metrics http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok " + version.Version + "\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if draining() {
			http.Error(w, "shutting down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready\n"))
	})
	return mux
}

// serveHTTP serves srv on ln until ctx ends, then drains for at most drain.
func serveHTTP(ctx context.Context, srv *http.Server, ln net.Listener, drain time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve %s: %w", ln.Addr(), err)
	case <-ctx.Done():
	}
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drain)
	defer cancel()
	shut := srv.Shutdown(dctx)
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		shut = errors.Join(shut, err)
	}
	if shut != nil {
		return fmt.Errorf("shut down %s: %w", ln.Addr(), shut)
	}
	return nil
}
