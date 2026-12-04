// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
)

// conformanceSuite is the official MCP conformance suite, by its exact npm version: the first
// line with requirement sets for both revisions. Bump it on purpose, with the baselines.
const conformanceSuite = "@modelcontextprotocol/conformance@0.2.0-alpha.12"

// conformanceRevisions are the requirement sets /mcp is held to, one per protocol generation.
var conformanceRevisions = []string{"2025-11-25", "2026-07-28"}

// openAuth admits every request as dev through maku's client: the suite cannot send a bearer, and
// what it checks is the wire, not who may use it. The token lasts the whole run.
type openAuth struct{}

func (openAuth) Authenticate(r *http.Request) (authn.Principal, error) {
	c := r.Clone(r.Context())
	c.Header = viaRoomctl("dev", "X-Test-TTL", "24h")
	return headerAuth{}.Authenticate(c)
}

// TestMCPConformance runs the official suite against a /mcp this test starts, once per revision,
// each at its own wire. A scenario or a check that fails without being in that revision's
// baseline fails the test, and so does one that is in the baseline and passes
// (testdata/README.md). It needs node and the network, so it runs only when asked:
// task mcp:conformance, and CI's mcp-conformance job.
func TestMCPConformance(t *testing.T) {
	if os.Getenv("MAKU_MCP_CONFORMANCE") != "1" {
		t.Skip("set MAKU_MCP_CONFORMANCE=1 (task mcp:conformance): the suite needs node and the network")
	}
	// The suite sends bursts; the per-principal limit is the broker's, not the protocol's. Each
	// reading of the clock is 200 ms later, so the bucket refills faster than the suite spends it.
	start := time.Now()
	var reads atomic.Int64
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = openAuth{}
		s.Now = func() time.Time { return start.Add(time.Duration(reads.Add(1)) * 200 * time.Millisecond) }
	})
	for _, rev := range conformanceRevisions {
		t.Run(rev, func(t *testing.T) {
			baseline, err := filepath.Abs(filepath.Join("testdata", "mcp-conformance", rev+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "npx", "--yes", conformanceSuite, "server",
				"--url", e.ts.URL+"/mcp", "--requirements", rev,
				"--expected-failures", baseline, "--output-dir", t.TempDir())
			cmd.Dir = t.TempDir() // the suite writes results/ where it runs
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fatalf("%s against %s: %v (an unlisted failure, or a baseline entry that now passes)", conformanceSuite, rev, err)
			}
		})
	}
}
