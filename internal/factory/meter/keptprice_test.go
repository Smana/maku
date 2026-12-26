// SPDX-License-Identifier: Apache-2.0

package meter

import (
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/runs"
)

// repriced sets the live config's price of GLM-5.3 input, per million tokens; 0 removes the price.
func repriced(m *Meter, input float64) {
	with(m, func(c *config.Config) {
		c.Meter.Prices = map[string]config.Price{}
		if input > 0 {
			c.Meter.Prices["glm-5.3"] = config.Price{Input: input}
		}
	})
}

// #1176: a run is charged at the prices it was first charged at. aws-0's 66zjt25e ended at
// $0.0075; its model's price then left meter.prices, and the ledger charged its 753 k tokens
// again at the reference rate, $1.28.
func TestAPriceChangeNeverRechargesARun(t *testing.T) {
	for name, tc := range map[string]struct {
		phase string  // the run's, once the price changes
		price float64 // the new one, per M; 0: removed
		later int64   // the run's input after the change
		want  int64   // micro-USD, after 1 M tokens at $1.40
	}{
		"an ended run whose price is removed":              {"Succeeded", 0, 1_000_000, 1_400_000},
		"an ended run whose price is raised":               {"Succeeded", 14, 1_000_000, 1_400_000},
		"an ended run's late tokens, its price removed":    {"Succeeded", 0, 1_100_000, 1_540_000},
		"a live run whose price is removed keeps spending": {"Running", 0, 1_200_000, 1_680_000},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
			c := fake.NewClientBuilder().WithScheme(cmScheme()).Build()
			st := &store{patches: map[string]map[string]string{}, runs: []runs.Run{glmRun("aaaaaaaa", now)}}
			src := typed{"aaaaaaaa": glmUsage(1_000_000)}
			m := usdLedgerMeter(st, src, c, &now)
			repriced(m, 1.4)
			if err := m.Tick(t.Context()); err != nil {
				t.Fatal(err)
			}
			st.runs[0].Phase = tc.phase
			repriced(m, tc.price)
			src["aaaaaaaa"] = glmUsage(tc.later)
			for range 2 {
				if err := m.Tick(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if spent, _ := spentOf(t, c, "20261022"); spent[runs.PrincipalFactory] != tc.want {
				t.Errorf("spent %v, want %d", spent, tc.want)
			}
			if got, _ := m.Costs.Get("aaaaaaaa"); got.MicroUSD != tc.want || got.Why != "" {
				t.Errorf("cost %+v, want %d priced", got, tc.want)
			}
		})
	}
}

// #1176 across a restart: a new leader has no memory of the price. The tokens the run is annotated
// with are settled already, so only those beyond them are charged at the reference rate.
func TestANewLeaderChargesAnUnpricedRunOnlyItsNewTokens(t *testing.T) {
	const settled = 140_000 // 1 M tokens at a price since removed
	for name, tc := range map[string]struct {
		phase string
		input int64
		want  int64
	}{
		"an ended run":               {"Succeeded", 1_000_000, settled},
		"an ended run's late tokens": {"Succeeded", 1_100_000, settled + 170_000},
		"a live run":                 {"Running", 1_100_000, settled + 170_000},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
			c := fake.NewClientBuilder().WithScheme(cmScheme()).WithObjects([]client.Object{halfSettled(t, settled)}...).Build()
			run := glmRun("aaaaaaaa", now)
			run.Phase, run.Tokens = tc.phase, 1_000_000
			m := usdLedgerMeter(&store{patches: map[string]map[string]string{}, runs: []runs.Run{run}},
				typed{"aaaaaaaa": glmUsage(tc.input)}, c, &now)
			repriced(m, 0)
			for range 2 {
				if err := m.Tick(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if spent, _ := spentOf(t, c, "20261022"); spent[runs.PrincipalFactory] != tc.want {
				t.Errorf("spent %v, want %d", spent, tc.want)
			}
		})
	}
}
