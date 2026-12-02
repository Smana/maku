// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// The gallery and the configurator show what an issues Routine filters on.
func TestCatalogRoutineCarriesTheIssuesFilter(t *testing.T) {
	got := catalogRoutineFromSpec("kb-gaps", config.ServedRoutine{Catalog: true, Spec: config.RoutineSpec{
		DefaultPrompt:    "Follow CONTRIBUTING.md.",
		Probe:            config.ProbeSpec{Kind: config.ProbeIssues, MaxFindings: 1},
		ProbeAuthor:      "runlore[bot]",
		ProbeTitlePrefix: "knowledge-gap: ",
	}})
	if got.ProbeKind != config.ProbeIssues || got.ProbeAuthor != "runlore[bot]" || got.ProbeTitlePrefix != "knowledge-gap: " || got.MaxFindings != 1 {
		t.Fatalf("%+v", got)
	}
	b, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(b), `"probeTitlePrefix":"knowledge-gap: "`) {
		t.Fatalf("%s %v", b, err)
	}
}
