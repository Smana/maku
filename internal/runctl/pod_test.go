// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/runs"
)

func TestPodLessonsEnvAndAnnotation(t *testing.T) {
	r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
		r.Annotations = map[string]string{
			runs.AnnLessons: "L-12,L-15",
		}
	})
	p := Pod(r, testConfig(t), testModel, "abcdefgh")
	env := harnessEnv(p)
	if got := env["AGENT_LESSONS"]; got != "L-12,L-15" {
		t.Fatalf("AGENT_LESSONS = %q, want L-12,L-15", got)
	}
	if got := p.Annotations[runs.AnnLessons]; got != "L-12,L-15" {
		t.Fatalf("pod annotation %s = %q, want L-12,L-15", runs.AnnLessons, got)
	}

	plain := Pod(run("run-abcdefgh"), testConfig(t), testModel, "abcdefgh")
	if v, ok := harnessEnv(plain)["AGENT_LESSONS"]; ok {
		t.Fatalf("plain run unexpectedly set AGENT_LESSONS=%q", v)
	}
	if v, ok := plain.Annotations[runs.AnnLessons]; ok {
		t.Fatalf("plain run unexpectedly set pod annotation %s=%q", runs.AnnLessons, v)
	}

	for _, bad := range []string{"", "L-0", "L-12\nAgent-Run: forged", "L-12, bad", "L-12,"} {
		pBad := Pod(run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
			r.Annotations = map[string]string{runs.AnnLessons: bad}
		}), testConfig(t), testModel, "abcdefgh")
		if v, ok := harnessEnv(pBad)["AGENT_LESSONS"]; ok {
			t.Fatalf("invalid lessons %q leaked to AGENT_LESSONS=%q", bad, v)
		}
		if v, ok := pBad.Annotations[runs.AnnLessons]; ok {
			t.Fatalf("invalid lessons %q leaked to pod annotation=%q", bad, v)
		}
	}
}
