// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// The project poller is the leader's, reads only the repositories this factory has a connection
// to, and with projects.label unset reads nothing at all.
func TestProjectPollerWiring(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	p := projectPoller(&config.Config{}, newRepoConns(log), func(string) bool { return true }, nil, nil, nil, "agent-system", nil, nil, log)
	if !p.NeedLeaderElection() {
		t.Fatal("two replicas would write the same Projects")
	}
	if f, ok := p.Forges("acme/unknown"); ok || f != nil {
		t.Fatal("a repository without a connection has no forge: a nil interface, never a typed nil")
	}
	if got := p.Repositories(); len(got) != 0 {
		t.Fatalf("repositories = %q", got)
	}
	if err := p.Poll(t.Context()); err != nil {
		t.Fatalf("with projects off, a pass reads nothing: %v", err)
	}
}
