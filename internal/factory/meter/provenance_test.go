// SPDX-License-Identifier: Apache-2.0

package meter

import (
	"slices"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/runs"
)

// R10: the served models are the model labels with tokens in a typed reading; a reading without
// that label, or an untyped one, names none.
func TestServedModelsAreTheReadingsModelLabels(t *testing.T) {
	for name, c := range map[string]struct {
		u    Usage
		want []string
	}{
		"two models":     {byModel(map[string]ModelUsage{"glm-5.3": {Input: 10, Output: 1}, "claude-opus-5-5": {Input: 5, Output: 1}}), []string{"claude-opus-5-5", "glm-5.3"}},
		"a zero series":  {byModel(map[string]ModelUsage{"glm-5.3": {Input: 10, Output: 1}, "glm-5.3-flash": {}}), []string{"glm-5.3"}},
		"no model label": {typedUsage(Usage{Input: 10, Output: 1}), nil},
		"untyped":        {Usage{Tokens: 11}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			st := &store{patches: map[string]map[string]string{}, runs: []runs.Run{standardRun("aaaaaaaa")}}
			var revoked []revocation
			var fell []string
			m := usdMeter(st, typed{"aaaaaaaa": c.u}, &revoked, &fell)
			with(m, func(c *config.Config) { c.Meter.Prices = served })
			m.Costs = &Costs{}
			if err := m.Tick(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got, _ := m.Costs.Get("aaaaaaaa"); !slices.Equal(got.Served, c.want) {
				t.Errorf("served %v, want %v", got.Served, c.want)
			}
		})
	}
}

// WS13: beside its cost, a run's tokens by kind over every model that served it. Input holds the cached tokens and the
// cache writes, whichever way the gateway counts them, and a counter that restarts takes nothing away.
func TestTheCostCarriesTheTokensByKind(t *testing.T) {
	st := &store{patches: map[string]map[string]string{}, runs: []runs.Run{standardRun("aaaaaaaa")}}
	src := typed{}
	var revoked []revocation
	var fell []string
	m := usdMeter(st, src, &revoked, &fell)
	with(m, func(c *config.Config) { c.Meter.Prices = served })
	m.Costs = &Costs{}
	for _, tick := range []struct {
		name string
		u    Usage
		want ModelUsage
	}{
		{"untyped", Usage{Tokens: 11}, ModelUsage{}},
		{"two models, one that leaves the cache out of its input", byModel(map[string]ModelUsage{
			"glm-5.3":         {Input: 100_000, CacheRead: 90_000, Output: 1_000},
			"claude-opus-5-5": {Input: 18, CacheRead: 2_000, CacheWrite: 1_000, Output: 500},
		}), ModelUsage{Input: 103_018, CacheRead: 92_000, CacheWrite: 1_000, Output: 1_500}},
		{"the gateway restarts", byModel(map[string]ModelUsage{"glm-5.3": {Input: 10_000, CacheRead: 9_000, Output: 100}}),
			ModelUsage{Input: 103_018, CacheRead: 92_000, CacheWrite: 1_000, Output: 1_500}},
		{"and counts on, with a model that has no price", byModel(map[string]ModelUsage{
			"glm-5.3": {Input: 30_000, CacheRead: 19_000, Output: 300}, "mystery-1": {Input: 1_000, Output: 50},
		}), ModelUsage{Input: 124_018, CacheRead: 102_000, CacheWrite: 1_000, Output: 1_750}},
	} {
		src["aaaaaaaa"] = tick.u
		if err := m.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got, _ := m.Costs.Get("aaaaaaaa"); got.Kinds != tick.want {
			t.Errorf("%s: %+v, want %+v", tick.name, got.Kinds, tick.want)
		}
	}
}
