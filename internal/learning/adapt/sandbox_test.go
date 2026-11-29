// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/minter"
)

func validSandboxSpec() AdaptationSandboxSpec {
	return AdaptationSandboxSpec{
		JobID:            "job-chart-01",
		Repository:       "Smana/maku",
		BaseCommit:       strings.Repeat("a", 40),
		DataClass:        "public",
		Model:            "tier-standard",
		CandidateBranch:  "learning/candidates/job-chart-01",
		AllowedPaths:     []string{".maku/learning/**"},
		AllowedEgress:    []string{"golang"},
		MaxDiffBytes:     64 << 10,
		MaxMinutes:       15,
		MaxMicroUSD:      500_000,
		ExperimentPolicy: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		VariantSHA:       "sha256:2222222222222222222222222222222222222222222222222222222222222222",
		TaskPrompt:       "Propose a bounded prompt verification rule for Helm chart schema edits.",
		RequestedRoles:   []string{minter.Learning},
	}
}

func TestAdaptationSandboxConfinement(t *testing.T) {
	t.Run("builds CREATE-only confined AgentRun claim and learning ledger reservation", func(t *testing.T) {
		s := validSandboxSpec()
		runSpec, err := s.BuildRunSpec()
		if err != nil {
			t.Fatalf("BuildRunSpec: %v", err)
		}
		if runSpec.Principal != config.PrincipalLearning || runSpec.RoomRef != "" {
			t.Fatalf("unexpected principal/room: %+v", runSpec)
		}
		if runSpec.LearningCandidateBranch != "learning/candidates/job-chart-01" || !runSpec.LearningArtifactOnly || !runSpec.Checks {
			t.Fatalf("missing confinement flags: %+v", runSpec)
		}
		res := s.LedgerReservation()
		if res.Principal != config.PrincipalLearning || res.Person != "" || res.Role != minter.Learning {
			t.Fatalf("unexpected ledger reservation: %+v", res)
		}
	})

	t.Run("refuses holdout, learning DB, promote, production branch, room steering, and foreign task branches", func(t *testing.T) {
		cases := map[string]func(*AdaptationSandboxSpec){
			"holdout read":     func(s *AdaptationSandboxSpec) { s.AllowHoldoutRead = true },
			"learning DB":      func(s *AdaptationSandboxSpec) { s.AllowLearningDB = true },
			"promote cap":      func(s *AdaptationSandboxSpec) { s.AllowPromote = true },
			"prod branch":      func(s *AdaptationSandboxSpec) { s.AllowProdBranch = true },
			"cluster write":    func(s *AdaptationSandboxSpec) { s.AllowClusterWrite = true },
			"room steering":    func(s *AdaptationSandboxSpec) { s.RoomRef = "3kq7x2ma" },
			"prod role":        func(s *AdaptationSandboxSpec) { s.RequestedRoles = []string{minter.Publisher} },
			"other task ref":   func(s *AdaptationSandboxSpec) { s.CandidateBranch = "agent/other123" },
			"frozen allowpath": func(s *AdaptationSandboxSpec) { s.AllowedPaths = []string{"internal/learning/eval/**"} },
			"internal egress":  func(s *AdaptationSandboxSpec) { s.DataClass = "internal"; s.AllowedEgress = []string{"pypi"} },
		}
		for name, mutate := range cases {
			t.Run(name, func(t *testing.T) {
				s := validSandboxSpec()
				mutate(&s)
				if _, err := s.BuildRunSpec(); err == nil {
					t.Fatalf("%s: expected confinement refusal, got nil", name)
				}
			})
		}
	})
}
