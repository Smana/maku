// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

func sampleOfflinePolicy() config.ExperimentPolicy {
	return config.ExperimentPolicy{
		Kind:                 config.AdaptationLessonRetrieval,
		PrimaryEndpoint:      config.EndpointDeterministicProxy,
		MinPracticalEffect:   0.25,
		Confidence:           0.95,
		SequentialMethod:     config.SequentialOBrienFleming,
		Checkpoints:          []int{10, 20, 40},
		OfflineSampleCap:     40,
		MaxCanaryPercent:     10,
		MaxLiveTasks:         40,
		PostMergeWindowHours: 24,
		RollbackThreshold:    0.10,
	}
}

func TestManifestPreRegistrationEndpointsPowerAndDigest(t *testing.T) {
	now := time.Date(2026, 11, 29, 17, 0, 0, 0, time.UTC)

	t.Run("offline phase refuses human_rescue endpoint (A7)", func(t *testing.T) {
		pol := sampleOfflinePolicy()
		pol.PrimaryEndpoint = config.EndpointHumanRescue
		_, err := Register(RegisterInput{
			EvaluationID: "eval_1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
			Phase: PhaseReplay, CandidateType: "claim", CandidateID: "les_1",
			CandidateArtifactSHA: "sha256:c1", BaselineSHA: "sha256:b1",
			CorpusVersion: "v1", CorpusHash: "sha256:corpus", Policy: pol, AllocationSalt: "salt1", Now: now,
		})
		if !errors.Is(err, ErrOfflineEndpointInvalid) {
			t.Fatalf("want ErrOfflineEndpointInvalid, got %v", err)
		}
	})

	t.Run("underpowered sample cap is refused and MDE is computed (A9)", func(t *testing.T) {
		pol := sampleOfflinePolicy()
		pol.OfflineSampleCap = 10
		pol.Checkpoints = []int{5, 10}
		pol.MinPracticalEffect = 0.05 // impossible to detect at n=10 with stdDev=0.5
		_, err := Register(RegisterInput{
			EvaluationID: "eval_2", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
			Phase: PhaseReplay, CandidateType: "claim", CandidateID: "les_1",
			CandidateArtifactSHA: "sha256:c1", BaselineSHA: "sha256:b1",
			CorpusVersion: "v1", CorpusHash: "sha256:corpus", Policy: pol, AllocationSalt: "salt1",
			Baseline: BaselineStats{Mean: 0.5, StdDev: 0.5}, Now: now,
		})
		if !errors.Is(err, ErrUnderpowered) {
			t.Fatalf("want ErrUnderpowered, got %v", err)
		}
	})

	t.Run("valid registration pins ManifestSHA and changes on any field mutation", func(t *testing.T) {
		pol := sampleOfflinePolicy()
		m, err := Register(RegisterInput{
			EvaluationID: "eval_3", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
			Phase: PhaseReplay, CandidateType: "claim", CandidateID: "les_1",
			CandidateArtifactSHA: "sha256:c1", BaselineSHA: "sha256:b1",
			CorpusVersion: "v1", CorpusHash: "sha256:corpus", Policy: pol, AllocationSalt: "salt1",
			Baseline: BaselineStats{Mean: 0.5, StdDev: 0.3}, Now: now,
		})
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		if m.ManifestSHA == "" || m.ComputedMDE <= 0 || m.ComputedMDE > pol.MinPracticalEffect {
			t.Fatalf("manifest = %+v", m)
		}
		tampered := m
		tampered.MinPracticalEffect = 0.01
		if ManifestDigest(tampered) == m.ManifestSHA {
			t.Fatal("mutating manifest field must invalidate ManifestSHA")
		}
	})
}
