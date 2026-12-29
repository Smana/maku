// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Smana/maku/internal/envelope"
)

func TestTheBuiltInCatalogueIsValid(t *testing.T) {
	all, err := Catalogue(nil)
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, e := range all {
		if e.When == "always" {
			covered[e.Pain] = true
		}
	}
	for _, pain := range []string{OffCourse, NotDone, HardToReview, Stopped} {
		if !covered[pain] {
			t.Errorf("no entry always answers %s", pain)
		}
	}
	some, err := Catalogue([]string{"scope"})
	if err != nil || len(some) != len(all)-1 {
		t.Errorf("without scope: %d of %d entries, %v", len(some), len(all), err)
	}
	if _, err := Catalogue([]string{"typo"}); err == nil {
		t.Error("an unknown id is accepted")
	}
	extra := fstest.MapFS{"90-local.yaml": {Data: []byte("id: local-tip\npain: not_done\nwhen: always\nline: Check the local case.\ninsert: \"Local case: \"\nsource: https://example.com/local\n")}}
	withExtra, err := CatalogueFrom(extra, nil)
	if err != nil || len(withExtra) != len(all)+1 {
		t.Errorf("with overlay: %d of %d entries, %v", len(withExtra), len(all)+1, err)
	}
	dup := fstest.MapFS{"90-dup.yaml": {Data: []byte("id: scope\npain: off_course\nwhen: always\nline: Duplicate.\ninsert: \"Again: \"\nsource: https://example.com/dup\n")}}
	if _, err := CatalogueFrom(dup, nil); err == nil {
		t.Error("an overlay reusing a built-in id is accepted")
	}
}

func TestAnEntryIsRefused(t *testing.T) {
	const good = "id: a-tip\npain: not_done\nwhen: always\nline: Try this.\ninsert: \"Try: \"\nsource: https://example.com/a\n"
	for name, change := range map[string][2]string{
		"an unknown field":     {"line:", "extra: x\nline:"},
		"an unknown pain":      {"not_done", "sad"},
		"a pain with no tips":  {"not_done", "other"},
		"nothing went wrong":   {"not_done", "fine"},
		"an unknown condition": {"always", "sometimes"},
		"a line too long":      {"Try this.", strings.Repeat("a", 121)},
		"no words to add":      {"insert: \"Try: \"\n", ""},
		"markup in a line":     {"Try this.", "Try <b>this</b>."},
		"a source not https":   {"https://", "http://"},
		"Maku's own name":      {"a-tip", RepeatedEntry(OffCourse)},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(good, change[0], change[1], 1)
			if _, err := load(fstest.MapFS{"catalogue/a.yaml": {Data: []byte(raw)}}); err == nil {
				t.Errorf("accepted:\n%s", raw)
			}
		})
	}
	two := fstest.MapFS{"catalogue/a.yaml": {Data: []byte(good)}, "catalogue/b.yaml": {Data: []byte(good)}}
	if _, err := load(two); err == nil {
		t.Error("one id twice is accepted")
	}
}

func TestJudge(t *testing.T) {
	pr := func(human bool) *envelope.PRFact { return &envelope.PRFact{Number: 12, HumanCommits: human} }
	for name, tc := range map[string]struct {
		task Task
		want Outcome
	}{
		"merged as it was":              {Task{Facts: envelope.TaskFacts{Phase: "Merged", Source: "issue", PR: pr(false)}}, Nothing},
		"still running":                 {Task{Facts: envelope.TaskFacts{Phase: "Implementing"}, Steered: 5}, Nothing},
		"closed without merging":        {Task{Facts: envelope.TaskFacts{Phase: "Closed", PR: pr(false)}}, Ask},
		"closed with no pull request":   {Task{Facts: envelope.TaskFacts{Phase: "Closed"}}, Nothing},
		"a person asked for changes":    {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false), Runs: []envelope.RunFact{{Trigger: "initial"}, {Trigger: "human"}}}}, Ask},
		"a person pushed commits":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(true)}}, Ask},
		"one message to a run":          {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 1}, Nothing},
		"two messages to one run":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 2}, Ask},
		"handed back, not met":          {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_met"}}, Ask},
		"handed back, checks red":       {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "ci_red", PR: pr(false)}}, Ask},
		"handed back, review rounds":    {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "review_rounds_exhausted", PR: pr(false)}}, Ask},
		"a conflict is nobody's fault":  {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_mergeable", PR: pr(false)}}, Nothing},
		"stopped on its budget":         {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "budget-task", PR: pr(true)}}, Known},
		"a routine someone had to redo": {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "routine", PR: pr(true)}}, Nothing},
		"an adopted dependency update":  {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "adopt", PR: pr(true)}}, Nothing},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Judge(tc.task); got != tc.want {
				t.Errorf("Judge = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestChoose(t *testing.T) {
	all, err := Catalogue(nil)
	if err != nil {
		t.Fatal(err)
	}
	bare := Task{Facts: envelope.TaskFacts{Request: &envelope.RequestFact{}, PR: &envelope.PRFact{ChangedFiles: 3}}}
	full := Task{Facts: envelope.TaskFacts{Request: &envelope.RequestFact{Scope: true, Acceptance: true}, PR: &envelope.PRFact{ChangedFiles: 11}}}
	for name, tc := range map[string]struct {
		pain      string
		task      Task
		dismissed []string
		want      string
	}{
		"no scope in the request":       {OffCourse, bare, nil, "scope"},
		"a scope, and a large change":   {OffCourse, full, nil, "plan-first"},
		"the first one dismissed":       {OffCourse, bare, []string{"scope"}, "one-outcome"},
		"no acceptance check":           {NotDone, bare, nil, "acceptance-check"},
		"it had an acceptance check":    {NotDone, full, nil, "edge-case"},
		"a request nothing is known of": {OffCourse, Task{}, nil, "one-outcome"},
		"a small change hard to review": {HardToReview, bare, nil, "why"},
		"something else":                {Other, bare, nil, ""},
		"every one dismissed":           {Stopped, bare, []string{"smaller"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := Choose(all, tc.pain, tc.task, tc.dismissed)
			if got.ID != tc.want || ok != (tc.want != "") {
				t.Errorf("Choose = %q %v, want %q", got.ID, ok, tc.want)
			}
		})
	}
}

func TestWhyNamesTheFirstSignal(t *testing.T) {
	pr := &envelope.PRFact{Number: 12, HumanCommits: true}
	for want, task := range map[string]Task{
		WhyClosed:       {Facts: envelope.TaskFacts{Phase: "Closed", PR: pr}, Steered: 3},
		WhyReverted:     {Facts: envelope.TaskFacts{Phase: "Reverted", PR: pr}},
		WhyHandedBack:   {Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "not_met"}},
		WhyChangesAsked: {Facts: envelope.TaskFacts{Phase: "Merged", PR: pr, Runs: []envelope.RunFact{{Trigger: "human"}}}},
		WhyHumanCommits: {Facts: envelope.TaskFacts{Phase: "Merged", PR: pr}},
		WhySteered:      {Facts: envelope.TaskFacts{Phase: "Merged"}, Steered: 2},
		"":              {Facts: envelope.TaskFacts{Phase: "Merged"}},
	} {
		if got := Why(task); got != want {
			t.Errorf("Why = %q, want %q", got, want)
		}
	}
}
