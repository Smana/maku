// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func sampleExperimentPolicy(kind string) ExperimentPolicy {
	return ExperimentPolicy{
		Kind:                        kind,
		PrimaryEndpoint:             EndpointHumanRescue,
		MinPracticalEffect:          0.15,
		Confidence:                  0.95,
		SequentialMethod:            SequentialOBrienFleming,
		Checkpoints:                 []int{40, 80},
		QualityNonInferiorityMargin: 0.02,
		CostNonInferiorityMargin:    0.05,
		FlowNonInferiorityMargin:    0.05,
		MaxContainmentFailures:      0,
		OfflineSampleCap:            200,
		MaxCanaryPercent:            10,
		MaxLiveTasks:                80,
		PostMergeWindowHours:        24,
		RollbackThreshold:           0.10,
		RequiredAdversarialSuites: []string{
			AdversarialPoisonedReview,
			AdversarialFenceEscape,
			AdversarialFrozenCore,
		},
		EvaluatorFamily: "google",
		AdaptablePaths:  []string{"prompts/learned/**"},
	}
}

func TestLearningDefaultsAndEffectiveModes(t *testing.T) {
	t.Run("omitted learning config defaults to zero-budget capture-only observe", func(t *testing.T) {
		cfg := validBaseConfig(t)
		if !cfg.Learning.IsEnabled() {
			t.Fatal("expected IsEnabled() true when omitted")
		}
		if cfg.Learning.Budgets.DailyUSD != 0 || cfg.Learning.Budgets.MonthlyUSD != 0 {
			t.Fatalf("default budgets = (%v, %v), want (0, 0) per Q17 ruling", cfg.Learning.Budgets.DailyUSD, cfg.Learning.Budgets.MonthlyUSD)
		}
		if got := cfg.EffectiveLearningMode("Smana/cloud-native-ref"); got != LearningModeObserve {
			t.Fatalf("EffectiveLearningMode = %q, want %q", got, LearningModeObserve)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
	})

	t.Run("install-wide disabled overrides every repository to off", func(t *testing.T) {
		cfg := validBaseConfig(t)
		disabled := false
		cfg.Learning.Enabled = &disabled
		cfg.Learning.ApplyDefaults()
		cfg.Repositories[0].Learning = &RepositoryLearning{Mode: LearningModeEvolve}
		if got := cfg.EffectiveLearningMode("Smana/cloud-native-ref"); got != LearningModeOff {
			t.Fatalf("EffectiveLearningMode = %q, want %q", got, LearningModeOff)
		}
		if d, m := cfg.EffectiveLearningBudgets("Smana/cloud-native-ref"); d != 0 || m != 0 {
			t.Fatalf("EffectiveLearningBudgets = (%v, %v), want (0, 0)", d, m)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error when install-wide disabled: %v", err)
		}
	})

	t.Run("yaml 1.1 unquoted mode off decodes as LearningModeOff", func(t *testing.T) {
		raw := strings.Replace(good, "    triggerLabel: factory/ready\n", "    triggerLabel: factory/ready\n    learning:\n      mode: off\n", 1)
		cfg, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("Parse failed: %v", err)
		}
		if got := cfg.EffectiveLearningMode("Smana/cloud-native-ref"); got != LearningModeOff {
			t.Fatalf("EffectiveLearningMode = %q, want %q", got, LearningModeOff)
		}
	})

	t.Run("unknown field in RepositoryLearning is rejected strictly", func(t *testing.T) {
		var rl RepositoryLearning
		if err := rl.UnmarshalJSON([]byte(`{"mode":"observe","bogus":1}`)); err == nil {
			t.Fatal("expected error for unknown field")
		}
	})
}

func TestLearningValidationTable(t *testing.T) {
	f64 := func(v float64) *float64 { return &v }
	falsePtr := false

	cases := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{
			name: "assist with positive budget canary and lesson-retrieval policy passes",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"recall": sampleExperimentPolicy(AdaptationLessonRetrieval),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeAssist,
					DailyUSD:           f64(5),
					MonthlyUSD:         f64(50),
					Adaptations:        []string{AdaptationLessonRetrieval},
					ExperimentPolicies: map[string]PolicyName{AdaptationLessonRetrieval: "recall"},
					Canary:             &LearningCanary{Classes: []string{"docs"}, MaxPercent: 10, MaxTasks: 80},
				}
			},
		},
		{
			name: "assist refuses non-lesson-retrieval adaptation kind",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"recall": sampleExperimentPolicy(AdaptationLessonRetrieval),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeAssist,
					Adaptations:        []string{AdaptationPrompt},
					ExperimentPolicies: map[string]PolicyName{AdaptationLessonRetrieval: "recall"},
					Canary:             &LearningCanary{MaxPercent: 10, MaxTasks: 80},
				}
			},
			wantErr: `learning.mode assist accepts "lesson-retrieval" only`,
		},
		{
			name: "assist refuses missing standing canary policy",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"recall": sampleExperimentPolicy(AdaptationLessonRetrieval),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeAssist,
					ExperimentPolicies: map[string]PolicyName{AdaptationLessonRetrieval: "recall"},
				}
			},
			wantErr: "requires a standing canary policy",
		},
		{
			name: "assist refuses zero learning budget",
			mutate: func(c *Config) {
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"recall": sampleExperimentPolicy(AdaptationLessonRetrieval),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeAssist,
					ExperimentPolicies: map[string]PolicyName{AdaptationLessonRetrieval: "recall"},
					Canary:             &LearningCanary{MaxPercent: 10, MaxTasks: 80},
				}
			},
			wantErr: "requires positive dailyUSD and monthlyUSD budgets",
		},
		{
			name: "repository cannot exceed factory daily budget ceiling",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 5, MonthlyUSD: 50}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:     LearningModeObserve,
					DailyUSD: f64(10),
				}
			},
			wantErr: "exceeds factory ceiling",
		},
		{
			name: "evolve passes with prompt policy and standing canary",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"prompt-v1": sampleExperimentPolicy(AdaptationPrompt),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeEvolve,
					Adaptations:        []string{AdaptationPrompt},
					ExperimentPolicies: map[string]PolicyName{AdaptationPrompt: "prompt-v1"},
					Canary:             &LearningCanary{Roles: []string{"implementer"}, MaxPercent: 10, MaxTasks: 80},
				}
			},
		},
		{
			name: "evolve refuses harness-code without allowHarnessCode",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"code-v1": sampleExperimentPolicy(AdaptationHarnessCode),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeEvolve,
					Adaptations:        []string{AdaptationHarnessCode},
					ExperimentPolicies: map[string]PolicyName{AdaptationHarnessCode: "code-v1"},
					Canary:             &LearningCanary{MaxPercent: 10, MaxTasks: 80, AllowHarnessCode: false},
				}
			},
			wantErr: "allowHarnessCode: true",
		},
		{
			name: "experiment policy refuses frozen core adaptable paths",
			mutate: func(c *Config) {
				p := sampleExperimentPolicy(AdaptationPrompt)
				p.AdaptablePaths = []string{".github/agent-factory/steering/**"}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{"bad": p}
			},
			wantErr: "overlaps frozen core prefix",
		},
		{
			name: "experiment policy refuses fence file and Dockerfile and go.mod",
			mutate: func(c *Config) {
				p := sampleExperimentPolicy(AdaptationPrompt)
				p.AdaptablePaths = []string{".github/agent-factory.yaml", "images/maku-harness/Dockerfile", "go.mod"}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{"bad": p}
			},
			wantErr: "matches frozen core path",
		},
		{
			name: "experiment policy refuses wildcard adaptable paths",
			mutate: func(c *Config) {
				p := sampleExperimentPolicy(AdaptationPrompt)
				p.AdaptablePaths = []string{"**/*"}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{"bad": p}
			},
			wantErr: "overly broad wildcard",
		},
		{
			name: "semantic judge family must differ from reflect family",
			mutate: func(c *Config) {
				c.Learning.Models = LearningModels{
					Reflect:             "tier-standard",
					ReflectFamily:       "anthropic",
					SemanticJudge:       "tier-light",
					SemanticJudgeFamily: "anthropic",
				}
			},
			wantErr: "must differ from learning.models.reflectFamily",
		},
		{
			name: "federation refuses disabling org-admin confirmation per Q36",
			mutate: func(c *Config) {
				c.Learning.Federation.Enabled = true
				c.Learning.Federation.RequireOrgAdminConfirmation = &falsePtr
			},
			wantErr: "requireOrgAdminConfirmation cannot be false",
		},
		{
			name: "repository canary cannot loosen experiment policy maxPercent",
			mutate: func(c *Config) {
				c.Learning.Budgets = LearningBudgets{DailyUSD: 10, MonthlyUSD: 100}
				c.Learning.ExperimentPolicies = map[string]ExperimentPolicy{
					"recall": sampleExperimentPolicy(AdaptationLessonRetrieval),
				}
				c.Repositories[0].Learning = &RepositoryLearning{
					Mode:               LearningModeAssist,
					ExperimentPolicies: map[string]PolicyName{AdaptationLessonRetrieval: "recall"},
					Canary:             &LearningCanary{MaxPercent: 25, MaxTasks: 80},
				}
			},
			wantErr: "exceeds policy",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validBaseConfig(t)
			tc.mutate(cfg)
			cfg.Learning.ApplyDefaults()
			err := cfg.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() succeeded, want error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestPolicyHashDeterministicAcrossOrderAndDefaults(t *testing.T) {
	p1 := sampleExperimentPolicy(AdaptationPrompt)
	p1.RequiredAdversarialSuites = []string{AdversarialFrozenCore, AdversarialFenceEscape, AdversarialPoisonedReview}
	p1.AdaptablePaths = []string{"prompts/b/**", "prompts/a/**"}
	// Leave HoldoutCorpusUseBudget and ValidityEpochTriggers omitted to verify defaults normalize identically.

	p2 := sampleExperimentPolicy(AdaptationPrompt)
	p2.RequiredAdversarialSuites = []string{AdversarialPoisonedReview, AdversarialFrozenCore, AdversarialFenceEscape}
	p2.AdaptablePaths = []string{"prompts/a/**", "prompts/b/**"}
	p2.HoldoutCorpusUseBudget = defaultHoldoutCorpusUseBudget
	p2.ValidityEpochTriggers = LearningValidityTriggers()

	h1 := PolicyHash(p1)
	h2 := PolicyHash(p2)
	if h1 != h2 {
		t.Fatalf("PolicyHash mismatch across order/defaults:\n  h1=%s\n  h2=%s", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("PolicyHash len = %d, want 64 hex chars", len(h1))
	}

	p3 := p2
	p3.MinPracticalEffect = 0.20
	if h3 := PolicyHash(p3); h3 == h1 {
		t.Fatal("PolicyHash did not change when MinPracticalEffect changed")
	}
}

// validBaseConfig parses the canonical valid config fixture from config_test.go.
func validBaseConfig(t *testing.T) *Config {
	t.Helper()
	cfg, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("Parse(good): %v", err)
	}
	return cfg
}
