// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"testing"
	"time"
)

// CS6: a reported merge is a bad outcome whatever its records say, as a reverted one is, and no
// verdict is recovered for it.
func TestAReportedMergeIsNeverQuiet(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Bots: []string{"renovate[bot]"}}
	older := factoryComment(1, "Agent factory: would auto-merge: `deps-patch`, checks green.\n\n<!-- agent-factory scope=x event=would-arm-0 head=a1 -->")
	healthy := factoryComment(3, "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->")
	for name, records := range map[string][]Comment{
		"judged by a would-arm comment only": {older},
		"judged ready, then refused":         {factoryComment(1, recordLine("a1", "deps-patch", "arm:armed")), factoryComment(2, recordLine("a1", "deps-patch", "human:patch_too_large"))},
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "renovate[bot]"}, MergedAt: now.Add(-10 * 24 * time.Hour),
				Labels: []Label{{Name: LabelWrong}}, Comments: append(records, healthy)}
			got := Outcomes([]PR{p}, nil, nil, "deps-patch", repo, l, now, 168*time.Hour)
			if got.Bad != 1 || got.Unattended.Quiet != 0 {
				t.Fatalf("%+v", got)
			}
		})
	}
	t.Run("no verdict yet", func(t *testing.T) {
		p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "m[bot]"}, MergedAt: now.Add(-10 * 24 * time.Hour),
			Labels: []Label{{Name: LabelWrong}, {Name: "factory/auto-merged:docs"}}}
		got := Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour)
		// A person has judged it: no watch's verdict is recovered over theirs.
		if len(got.Silent) != 0 || got.Bad != 1 || got.Conclusive != 1 {
			t.Fatalf("%+v", got)
		}
		p.Labels = p.Labels[1:] // taken back
		if got = Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour); len(got.Silent) != 1 {
			t.Fatalf("taken back: %+v", got)
		}
	})
}

func TestACutHistoryKeepsTheReportWhateverItsCase(t *testing.T) {
	p := PR{Number: 1, Labels: []Label{{Name: "Factory/Wrong"}}, EventsCut: true}
	if _, stands, err := settleWrong(t.Context(), boundCfg().RepositoryFor("Smana/cloud-native-ref"), p, nil, "f[bot]", time.Now()); err != nil || !stands {
		t.Fatal(stands, err)
	}
}
