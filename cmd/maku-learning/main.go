// SPDX-License-Identifier: Apache-2.0

// Command maku-learning runs the isolated developer-journey learning control plane.
// One binary carries six role subcommands — api, reflect, evaluate, promote, retention, and
// migrate — each deployed with its own ServiceAccount, token audience, and PostgreSQL login role.
// Wiring lives in app.RunLearning.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Smana/maku/internal/app"
	"github.com/Smana/maku/internal/logging"
)

func main() { os.Exit(run()) }

func run() int {
	log, err := logging.New(os.Stdout, os.Getenv("LOG_FORMAT"), os.Getenv("LOG_LEVEL"))
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "maku-learning:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := app.RunLearning(ctx, log, os.Args[1:], os.Getenv); err != nil {
		log.Error("maku-learning stopped", "err", err)
		return 1
	}
	return 0
}
