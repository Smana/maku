// SPDX-License-Identifier: Apache-2.0

// Command maku-slack is Maku's Slack adapter: a mention or a DM plans a task, its author confirms it,
// and the broker's webhooks narrate the thread. `maku-slack --config <file>` runs it; its wiring is
// slackapp.RunSlackApp.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Smana/maku/internal/app/slackapp"
	"github.com/Smana/maku/internal/logging"
)

func main() { os.Exit(run()) }

func run() int {
	log, err := logging.New(os.Stdout, os.Getenv("LOG_FORMAT"), os.Getenv("LOG_LEVEL"))
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "maku-slack:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := slackapp.RunSlackApp(ctx, log, os.Args[1:], os.Getenv); err != nil {
		log.Error("maku-slack stopped", "err", err)
		return 1
	}
	return 0
}
