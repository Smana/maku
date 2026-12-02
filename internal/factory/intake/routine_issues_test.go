// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// A routine's own text is trusted; the issues probe's carries an issue written outside the
// platform, so its task is untrusted (spec §1, v2).
func TestBuildRoutineTaskTrustFollowsTheProbe(t *testing.T) {
	rr := config.ResolvedRoutine{Name: "kb-gaps", Mode: config.RoutineModePR, DefaultPrompt: "p", MaxCostUSD: 1}
	cfg := baseRoutineCfg(rr)
	rc := &cfg.Repositories[0]
	sch := &Scheduler{Namespace: "maku"}
	for name, tc := range map[string]struct{ trust, want string }{
		"a probe that sets none is trusted":    {"", "trusted"},
		"the issues probe's text is untrusted": {"untrusted", "untrusted"},
	} {
		t.Run(name, func(t *testing.T) {
			res := routineProbeResult{found: true, text: "t", trust: tc.trust}
			tk := sch.buildRoutineTask(cfg, rc, &rr, rr.Mode, "aaaaaaaa", "k", "system:scheduler", res, upkeep.LoadedPrompt{})
			if tk.Spec.Source.Trust != tc.want {
				t.Fatalf("trust %q, want %q", tk.Spec.Source.Trust, tc.want)
			}
		})
	}
}
