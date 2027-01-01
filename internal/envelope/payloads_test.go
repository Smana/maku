// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTaskStatePayloadCarriesKindAndFacts(t *testing.T) {
	f := TaskFacts{Phase: "Implementing", Run: &RunFact{ID: "cf4ato2x", Role: "implementer", Trigger: "human"},
		Budget: &BudgetFact{UsedTokens: 189093, LimitTokens: 1500000},
		Issue:  &IssueFact{Number: 2238, URL: "https://github.com/Smana/cloud-native-ref/issues/2238", Author: "smana", LabelledBy: "smana"},
		PR:     &PRFact{Number: 2239, URL: "https://github.com/Smana/cloud-native-ref/pull/2239", Author: "ogenki-agent-factory[bot]", Reviewers: []string{"smana"}}}
	var got map[string]any
	if err := json.Unmarshal(TaskStatePayload(f), &got); err != nil {
		t.Fatal(err)
	}
	if got["kind"] != "task" || got["phase"] != "Implementing" || got["pr"].(map[string]any)["number"] != float64(2239) {
		t.Fatalf("payload %v", got)
	}
}

const prURL = "https://github.com/Smana/cloud-native-ref/pull/1"

func TestTaskFactsValidate(t *testing.T) {
	t0 := time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)
	runs := func(n int) []RunFact {
		r := make([]RunFact, n)
		for i := range r {
			r[i] = RunFact{ID: "r", Role: "implementer"}
		}
		return r
	}
	bad2 := runs(3)
	bad2[2].MicroUSD = -1
	for name, tc := range map[string]struct {
		f    TaskFacts
		want string // "" means any error
	}{
		"no phase":                 {TaskFacts{}, ""},
		"negative usage":           {TaskFacts{Phase: "Implementing", Budget: &BudgetFact{UsedTokens: -1}}, ""},
		"non-github pr":            {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: "https://evil.example/pull/1"}}, ""},
		"pr head not hex":          {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, Head: "`bad`"}}, "head"},
		"approver not a login":     {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedBy: "a b"}}, "approvedBy"},
		"approved commit not hex":  {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedBy: "smana", ApprovedCommit: "`x`"}}, "approvedCommit"},
		"commit without approver":  {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedCommit: "abc"}}, "approvedBy"},
		"stale without approver":   {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovalStale: ApprovalOlderCommit}}, "approvedBy"},
		"stale cause unknown":      {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, ApprovedBy: "smana", ApprovalStale: "yes"}}, "approvalStale"},
		"merged by no login":       {TaskFacts{Phase: "Done", PR: &PRFact{Number: 1, URL: prURL, MergedBy: "not a login"}}, "mergedBy"},
		"evidence comment bad url": {TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, EvidenceComment: "https://evil.example/pull/1#issuecomment-1"}}, "evidenceComment"},
		"negative used":            {TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: -1}}, "usedMicroUSD"},
		"negative limit":           {TaskFacts{Phase: "Queued", Spend: &SpendFact{LimitMicroUSD: -1}}, "limitMicroUSD"},
		"negative run":             {TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", MicroUSD: -1}}, "microUSD"},
		"negative runs 2":          {TaskFacts{Phase: "Queued", Runs: bad2}, "runs[2]"},
		"21 runs":                  {TaskFacts{Phase: "Queued", Runs: runs(21)}, "at most 20"},
		"waits for no issue":       {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Why: WaitOpen}}, "waitsFor"},
		"fewer than none behind":   {TaskFacts{Phase: "Escalated", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitDropped, Behind: -1}}, "waitsFor"},
		"waits, in other words":    {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: "soon"}}, "waitsFor"},
		"elsewhere, yet numbered":  {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Elsewhere: true, Why: WaitOpen}}, "waitsFor"},
		"hidden, yet numbered":     {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitHidden}}, "waitsFor"},
		"a release, of its own":    {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitRelease}}, "waitsFor"},
		"over cap used":            {TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: MaxMicroUSD + 1}}, "usedMicroUSD"},
		"over cap limit":           {TaskFacts{Phase: "Queued", Spend: &SpendFact{LimitMicroUSD: MaxMicroUSD + 1}}, "limitMicroUSD"},
		"over cap run":             {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", MicroUSD: MaxMicroUSD + 1}}}, "microUSD"},
		"bidi verdict":             {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: "ok\u202e"}}}, "verdict"},
		"zwsp verdict":             {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: "a\u200bb"}}}, "verdict"},
		"esc verdict":              {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: "a\x1b[0m"}}}, "verdict"},
		"newline verdict":          {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: "a\nb"}}}, "verdict"},
		"utf8 verdict":             {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: "a\xffb"}}}, "verdict"},
		"run stalled":              {TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", Outcome: "stalled"}}, "outcome"},
		"run verdict":              {TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", Verdict: strings.Repeat("v", 33)}}, "verdict"},
		"run ended first":          {TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", StartedAt: t0, EndedAt: t0.Add(-time.Second)}}, "endedAt"},
		"stalled":                  {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Outcome: "stalled"}}}, "outcome"},
		"long verdict":             {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Verdict: strings.Repeat("v", 33)}}}, "verdict"},
		"ended first":              {TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", StartedAt: t0, EndedAt: t0.Add(-time.Second)}}}, "endedAt"},
		"origin not an id":         {TaskFacts{Phase: "Received", Origin: "NOT AN ID"}, "origin"},
		"origin too long":          {TaskFacts{Phase: "Received", Origin: "abcdefghi"}, "origin"},
		"persona not a persona":    {TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", Persona: "Scoper"}}, "persona"},
		"plan of 9":                {TaskFacts{Phase: "Queued", Plan: strings.Split("a,a,a,a,a,a,a,a,a", ",")}, "plan is at most 8"},
		"plan entry not a persona": {TaskFacts{Phase: "Queued", Plan: []string{"x y"}}, "plan"},
		"split of 1":               {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 1}}, "split"},
		"split of 6":               {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 6}}, "split"},
		"part past of":             {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 2, Parts: []PartFact{{Index: 3, Issue: 1, Room: "k2mqx7ba"}}}}, "part"},
		"part room not an id":      {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 2, Parts: []PartFact{{Index: 1, Issue: 1, Room: "t-52"}}}}, "part"},
		"part outcome unknown":     {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 2, Parts: []PartFact{{Index: 1, Issue: 1, Room: "k2mqx7ba", Outcome: "merged"}}}}, "part"},
		"more parts than of": {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 2, Parts: []PartFact{
			{Index: 1, Issue: 1, Room: "k2mqx7ba"}, {Index: 2, Issue: 2, Room: "k2mqx7bb"}, {Index: 2, Issue: 3, Room: "k2mqx7bc"}}}}, "part"},
		"part issue 0":         {TaskFacts{Phase: "Queued", Split: &SplitFact{Of: 2, Parts: []PartFact{{Index: 1, Issue: 0, Room: "k2mqx7ba"}}}}, "part"},
		"parent issue 0":       {TaskFacts{Phase: "Queued", Parent: &ParentFact{Room: "k2mqx7ba", Issue: 0, Index: 1, Of: 2}}, "parent"},
		"parent index past of": {TaskFacts{Phase: "Queued", Parent: &ParentFact{Room: "k2mqx7ba", Issue: 1, Index: 3, Of: 2}}, "parent"},
	} {
		err := tc.f.Validate()
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not name %q", name, err, tc.want)
		}
	}
	rich := TaskFacts{Phase: "Queued", Run: &RunFact{ID: "r", Persona: "security-reviewer"},
		Plan:   strings.Split("a,b,c,d,e,f,g,h", ","),
		Split:  &SplitFact{Of: 3, Parts: []PartFact{{Index: 1, Issue: 5, Room: "k2mqx7ba", Outcome: "landed"}, {Index: 2, Issue: 6, Room: "k2mqx7bb"}}},
		Parent: &ParentFact{Room: "k2mqx7bc", Issue: 4, Index: 2, Of: 3}}
	if err := rich.Validate(); err != nil {
		t.Fatalf("persona, plan, split and parent refused: %v", err)
	}
	for _, w := range []WaitsForFact{{Issue: 12, Why: WaitOpen}, {Elsewhere: true, Why: WaitOpen}, {Elsewhere: true, Why: WaitRelease}, {Why: WaitHidden}} {
		if err := (TaskFacts{Phase: "Triaged", WaitsFor: &w}).Validate(); err != nil {
			t.Errorf("%+v refused: %v", w, err)
		}
	}
	if err := (TaskFacts{Phase: "Queued", Runs: runs(MaxRuns)}).Validate(); err != nil {
		t.Fatalf("%d runs refused: %v", MaxRuns, err)
	}
	if err := (TaskFacts{Phase: "Queued", Runs: []RunFact{{ID: "r", Outcome: OutcomeSucceeded, Verdict: strings.Repeat("v", 32), StartedAt: t0, EndedAt: t0}}}).Validate(); err != nil {
		t.Fatalf("valid run refused: %v", err)
	}
	// Deliberately loose: an EndedAt without StartedAt, an Outcome without EndedAt, and Used above
	// Limit (a cap overrun) are valid.
	loose := TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: 2, LimitMicroUSD: 1},
		Runs: []RunFact{{ID: "r", EndedAt: t0}, {ID: "s", Outcome: OutcomeEnded}}}
	if err := loose.Validate(); err != nil {
		t.Fatalf("loose facts refused: %v", err)
	}
	if err := (TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: MaxMicroUSD, LimitMicroUSD: MaxMicroUSD}}).Validate(); err != nil {
		t.Fatalf("facts at the cap refused: %v", err)
	}
	if err := (TaskFacts{Phase: "Queued"}).Validate(); err != nil {
		t.Fatalf("minimal facts refused: %v", err)
	}
	for _, c := range []string{"", "abc", strings.Repeat("f", 64)} { // an approval with no commit is an older commit's
		if err := (TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, Head: c, Approvable: true, ApprovedBy: "smana", ApprovedCommit: c}}).Validate(); err != nil {
			t.Fatalf("approval of %q refused: %v", c, err)
		}
	}
}

func TestTaskFactsPRLookFirstValidation(t *testing.T) {
	four := []string{
		"Outside the issue's scope: `go.mod`",
		"In a path the issue says to leave alone: `web/a.ts`",
		"Code changed and no test did",
		"Largest change: `cmd/main.go` (+12 −3)",
	}
	valid := TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, LookFirst: four}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid 4 lookFirst lines refused: %v", err)
	}
	b, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	var got TaskFacts
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, valid) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, valid)
	}
	for name, lines := range map[string][]string{
		"more than max lines": append(append([]string(nil), four...), "fifth line"),
		"blank line":          {"   "},
		"newline":             {"line1\nline2"},
		"tab":                 {"line1\tline2"},
		"control char":        {"line1\x1b[0m"},
		"over max bytes":      {strings.Repeat("a", MaxLookFirstBytes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			f := TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL, LookFirst: lines}}
			if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "lookFirst") {
				t.Fatalf("got %v, want lookFirst error", err)
			}
		})
	}
	bare, _ := json.Marshal(TaskFacts{Phase: "AwaitingHuman", PR: &PRFact{Number: 1, URL: prURL}})
	if strings.Contains(string(bare), "lookFirst") {
		t.Fatalf("empty lookFirst not omitted: %s", bare)
	}
}

func TestTaskFactsSourceAndRoutine(t *testing.T) {
	for _, src := range TaskSources() {
		f := TaskFacts{Phase: "Queued", Source: src}
		if err := f.Validate(); err != nil {
			t.Fatalf("source %q refused: %v", src, err)
		}
	}
	if !ValidTaskSource("routine") || ValidTaskSource("bogus") {
		t.Fatal("ValidTaskSource mismatch")
	}
	if !ValidRoutineName("dead-code") || ValidRoutineName("Dead_Code") || ValidRoutineName(strings.Repeat("a", 41)) || ValidRoutineName("") {
		t.Fatal("ValidRoutineName mismatch")
	}
	for name, tc := range map[string]struct {
		f    TaskFacts
		want string
	}{
		"unknown source":         {TaskFacts{Phase: "Queued", Source: "bogus"}, "source"},
		"invalid routine":        {TaskFacts{Phase: "Queued", Source: "routine", Routine: "Bad_Name"}, "routine"},
		"routine too long":       {TaskFacts{Phase: "Queued", Source: "routine", Routine: strings.Repeat("a", 41)}, "routine"},
		"routine without source": {TaskFacts{Phase: "Queued", Routine: "dead-code"}, "source routine"},
		"routine with issue src": {TaskFacts{Phase: "Queued", Source: "issue", Routine: "dead-code"}, "source routine"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.f.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want substring %q", err, tc.want)
			}
		})
	}
	want := TaskFacts{Phase: "Implementing", Source: "routine", Routine: "dead-code"}
	if err := want.Validate(); err != nil {
		t.Fatalf("valid routine facts refused: %v", err)
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var got TaskFacts
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip got %+v, want %+v", got, want)
	}
	bare, _ := json.Marshal(TaskFacts{Phase: "Queued"})
	if strings.Contains(string(bare), "source") || strings.Contains(string(bare), "routine") {
		t.Fatalf("unset source/routine not omitted: %s", bare)
	}
}

func TestTaskFactsRoundTripsRunsAndDollars(t *testing.T) {
	t0 := time.Date(2026, 10, 25, 10, 0, 0, 0, time.UTC)
	want := TaskFacts{Phase: "Done",
		Runs: []RunFact{
			{ID: "a", Role: "implementer", StartedAt: t0, EndedAt: t0.Add(time.Hour), Outcome: OutcomeSucceeded, MicroUSD: 1_250_000},
			{ID: "b", Role: "reviewer", StartedAt: t0.Add(time.Hour), EndedAt: t0.Add(2 * time.Hour), Outcome: OutcomeSucceeded, Verdict: "approve", MicroUSD: 40_000},
		},
		Budget: &BudgetFact{UsedTokens: 10, LimitTokens: 20},
		Spend:  &SpendFact{UsedMicroUSD: 1_290_000, LimitMicroUSD: 1_500_000}}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var got TaskFacts
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, want)
	}
}

// D5: a forge.push approval binds the run's branch, so the request payload carries it — and every
// other class, and every request written before the field existed, omits the key entirely.
func TestApprovalRequestedPayloadCarriesTheBranch(t *testing.T) {
	bound := ApprovalRequestedPayload{ApprovalID: "01J9X7K2ABCDEFGHJKMNPQRSTV", CallID: "c1", Class: "forge.push",
		Action: json.RawMessage(`{"kind":"push"}`), ExpiresAt: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC),
		Branch: "agent/26zfnuxm"}
	b, err := json.Marshal(bound)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"branch":"agent/26zfnuxm"`) {
		t.Fatalf("a bound request lacks its branch: %s", b)
	}
	var back ApprovalRequestedPayload
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&back); err != nil {
		t.Fatal(err)
	}
	if back.Branch != "agent/26zfnuxm" {
		t.Fatalf("branch round trip = %q", back.Branch)
	}
	unbound := bound
	unbound.Branch = ""
	b, err = json.Marshal(unbound)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "branch") {
		t.Fatalf("an unbound request carries the key: %s", b)
	}
}

func TestGitHubURL(t *testing.T) {
	if !GitHubURL("https://github.com/Smana/a/pull/7") {
		t.Error("a github.com pull request refused")
	}
	if GitHubURL("https://github.com.evil/Smana/a/pull/7") {
		t.Error("a lookalike host accepted")
	}
}

func TestOldTaskFactsStillDecodeAndValidate(t *testing.T) {
	old := `{"phase":"Implementing","run":{"id":"x","role":"implementer","startedAt":"2026-10-01T00:00:00Z"},"budget":{"usedTokens":1,"limitTokens":2}}`
	dec := json.NewDecoder(strings.NewReader(old))
	dec.DisallowUnknownFields()
	var f TaskFacts
	if err := dec.Decode(&f); err != nil {
		t.Fatal(err)
	}
	if err := f.Validate(); err != nil || f.Runs != nil || f.Spend != nil {
		t.Fatalf("old facts: %v %+v", err, f)
	}
}

// Facts posted before mergedBy existed still read, and those that carry it round-trip.
func TestTaskFactsCarryWhoMerged(t *testing.T) {
	old := `{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7"}}`
	for raw, want := range map[string]string{
		old: "",
		`{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7","mergedBy":"lea"}}`:           "lea",
		`{"phase":"Done","pr":{"number":7,"url":"https://github.com/o/r/pull/7","mergedBy":"maku-bot[bot]"}}`: "maku-bot[bot]",
	} {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		var f TaskFacts
		if err := dec.Decode(&f); err != nil {
			t.Fatal(err)
		}
		if err := f.Validate(); err != nil || f.PR.MergedBy != want {
			t.Fatalf("%s: mergedBy %q, %v", raw, f.PR.MergedBy, err)
		}
		if out, _ := json.Marshal(f.PR); want == "" && strings.Contains(string(out), "mergedBy") {
			t.Fatalf("an unknown merger is left out, got %s", out)
		}
	}
}

// The facts never refuse an author: GitHub has logins outside the view's rule, and refusing them
// would leave the room with no facts at all. ValidLogin is the view's check.
func TestIssueAuthorIsNeverRefused(t *testing.T) {
	for _, a := range []string{"", "alice", "a--b", "a-", "name_shortcode", "_www.evil.example", "dependabot[bot]"} {
		f := TaskFacts{Phase: "Escalated", Issue: &IssueFact{Number: 1, URL: "https://github.com/o/r/issues/1", Author: a}}
		if err := f.Validate(); err != nil {
			t.Errorf("%q refused: %v", a, err)
		}
	}
}

// ValidLogin is GitHub's user rule plus an App's "<slug>[bot]"; the view names only these.
func TestValidLogin(t *testing.T) {
	for _, ok := range []string{"a", "alice", "alice-b", "A1-b2-c3", strings.Repeat("a", 39)} {
		if !ValidLogin(ok) {
			t.Errorf("ValidLogin(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "-a", "a-", "a--b", strings.Repeat("a", 40), "a_b", "_x_", "a b", "a.b", "a@b", "a*", "a\u200b", "a\n", "é", "x[bot]x", "[bot]", "a[Bot]", "a[bot][bot]", "-a[bot]"} {
		if ValidLogin(bad) {
			t.Errorf("ValidLogin(%q) = true", bad)
		}
	}
}

// GitHub Apps author issues as <slug>[bot]: the factory's own App, Renovate, Dependabot.
func TestValidLoginAcceptsAnAppLogin(t *testing.T) {
	for _, good := range []string{"dependabot[bot]", "ogenki-agent-factory[bot]", "renovate[bot]", "smana"} {
		if !ValidLogin(good) {
			t.Errorf("ValidLogin(%q) = false, want true", good)
		}
	}
}

// RA10: the origin is a C2 id, and rides the facts under the broker's strict decoding.
func TestTaskFactsOrigin(t *testing.T) {
	f := TaskFacts{Phase: "Received", Origin: "abcdefgh"}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var back TaskFacts
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&back); err != nil || back.Origin != "abcdefgh" {
		t.Fatalf("%+v %v", back, err)
	}
	if b, _ := json.Marshal(TaskFacts{Phase: "Received"}); strings.Contains(string(b), "origin") {
		t.Fatalf("an unset origin is omitted: %s", b)
	}
}

func TestTaskFactsMonitor(t *testing.T) {
	for _, v := range MonitorVerdicts() {
		if err := (TaskFacts{Phase: "Done", Monitor: v}).Validate(); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	if err := (TaskFacts{Phase: "Done", Monitor: "fixed"}).Validate(); err == nil || !strings.Contains(err.Error(), "monitor") {
		t.Fatalf("an unknown verdict: %v", err)
	}
}

func TestPartFactEnrichedFieldsValidateAndRoundTrip(t *testing.T) {
	valid := TaskFacts{
		Phase: "Split",
		Split: &SplitFact{
			Of: 3,
			Parts: []PartFact{
				{
					Index: 1, Issue: 11, Room: "k2mqx7ba", Outcome: "landed",
					State: "merged", Phase: "Done", CostMicroUSD: 420_000,
					Strip: "implementer ✓ · reviewer ✓",
					Runs: []PartRunFact{
						{ID: "r1", Role: "implementer", Persona: "implementer", Outcome: OutcomeSucceeded, MicroUSD: 300_000},
						{ID: "r2", Role: "reviewer", Persona: "reviewer", Outcome: OutcomeSucceeded, Verdict: "approve", MicroUSD: 120_000},
					},
				},
				{
					Index: 2, Issue: 12, Room: "k2mqx7bb", State: "working", Phase: "Implementing",
					CostMicroUSD: 180_000, Strip: "implementer ● · reviewer ○",
					Runs: []PartRunFact{{ID: "r3", Role: "implementer", Persona: "implementer"}},
				},
				{
					Index: 3, Issue: 13, Room: "k2mqx7bc", State: "waiting", Phase: "Triaged",
					DependsOn: []int{12},
				},
			},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid enriched split refused: %v", err)
	}
	b, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	var got TaskFacts
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, valid) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, valid)
	}
	for name, bad := range map[string]PartFact{
		"negative cost":     {Index: 1, Issue: 11, Room: "k2mqx7ba", CostMicroUSD: -1},
		"over cap cost":     {Index: 1, Issue: 11, Room: "k2mqx7ba", CostMicroUSD: MaxMicroUSD + 1},
		"zero dep":          {Index: 1, Issue: 11, Room: "k2mqx7ba", DependsOn: []int{0}},
		"too many deps":     {Index: 1, Issue: 11, Room: "k2mqx7ba", DependsOn: []int{1, 2, 3, 4, 5, 6}},
		"control in strip":  {Index: 1, Issue: 11, Room: "k2mqx7ba", Strip: "a\nb"},
		"long strip":        {Index: 1, Issue: 11, Room: "k2mqx7ba", Strip: strings.Repeat("a", MaxPartStrip+1)},
		"bad run outcome":   {Index: 1, Issue: 11, Room: "k2mqx7ba", Runs: []PartRunFact{{ID: "r", Role: "implementer", Outcome: "bogus"}}},
		"bad run persona":   {Index: 1, Issue: 11, Room: "k2mqx7ba", Runs: []PartRunFact{{ID: "r", Role: "implementer", Persona: "Bad Persona"}}},
		"negative run cost": {Index: 1, Issue: 11, Room: "k2mqx7ba", Runs: []PartRunFact{{ID: "r", Role: "implementer", MicroUSD: -1}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := TaskFacts{Phase: "Split", Split: &SplitFact{Of: 2, Parts: []PartFact{bad}}}
			if err := f.Validate(); err == nil {
				t.Fatalf("accepted invalid part %+v", bad)
			}
		})
	}
}

// A task's chat act is one of three kinds and one of two proof words (v5 §3.1).
func TestTaskFactsChatAct(t *testing.T) {
	for _, c := range []struct {
		act *ChatActFact
		ok  bool
	}{
		{nil, true},
		{&ChatActFact{Kind: "stop", Proof: ProofSigned}, true},
		{&ChatActFact{Kind: "answer", Proof: ProofUnsigned}, true},
		{&ChatActFact{Kind: "merge", Proof: ProofSigned}, false},
		{&ChatActFact{Kind: "retry", Proof: "trusted"}, false},
		{&ChatActFact{Kind: "retry"}, false},
	} {
		if err := (TaskFacts{Phase: "Running", ChatAct: c.act}).Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: %v, want ok %v", c.act, err, c.ok)
		}
	}
}

// A task_amended message is the human's change to the task (chat v5 §4.4, SI9): never delivered to
// a running harness, never empty, at most MaxAmendText bytes.
func TestMessagePayload_KindTaskAmendedValidation(t *testing.T) {
	for _, c := range []struct {
		name string
		p    MessagePayload
		ok   bool
	}{
		{"an amendment delivered to no run", MessagePayload{Kind: KindTaskAmended, Text: "also cover the README", Delivery: DeliveryNone}, true},
		{"an amendment at the bound", MessagePayload{Kind: KindTaskAmended, Text: strings.Repeat("x", MaxAmendText), Delivery: DeliveryNone}, true},
		{"a steering amendment", MessagePayload{Kind: KindTaskAmended, Text: "x", Delivery: DeliverySteering}, false},
		{"a queued amendment", MessagePayload{Kind: KindTaskAmended, Text: "x", Delivery: DeliveryQueued}, false},
		{"an amendment with no delivery", MessagePayload{Kind: KindTaskAmended, Text: "x"}, false},
		{"an empty amendment", MessagePayload{Kind: KindTaskAmended, Text: "  \n", Delivery: DeliveryNone}, false},
		{"an oversized amendment", MessagePayload{Kind: KindTaskAmended, Text: strings.Repeat("x", MaxAmendText+1), Delivery: DeliveryNone}, false},
		{"an amendment that is not UTF-8", MessagePayload{Kind: KindTaskAmended, Text: "\xff", Delivery: DeliveryNone}, false},
		{"a chat message is no amendment", MessagePayload{Kind: KindChat, Text: "x", Delivery: DeliveryNone}, false},
		{"a signed amendment", MessagePayload{Kind: KindTaskAmended, Text: "x", Delivery: DeliveryNone, Proof: ProofSigned}, true},
		{"an unsigned amendment", MessagePayload{Kind: KindTaskAmended, Text: "x", Delivery: DeliveryNone, Proof: ProofUnsigned}, true},
		{"an amendment with another proof word", MessagePayload{Kind: KindTaskAmended, Text: "x", Delivery: DeliveryNone, Proof: "forged"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := c.p.ValidateTaskAmended(); (err == nil) != c.ok {
				t.Fatalf("ValidateTaskAmended() = %v, want ok %v", err, c.ok)
			}
		})
	}
}

// A message's proof word is additive: absent from every payload that does not set it, and kept
// as "proof" on one that does (v5 §3.1).
func TestMessagePayload_ProofIsAdditive(t *testing.T) {
	if got := string(Must(MessagePayload{Kind: KindChat, Text: "x", Delivery: DeliveryNone})); strings.Contains(got, "proof") {
		t.Fatalf("an unset proof was written: %s", got)
	}
	var back MessagePayload
	raw := Must(MessagePayload{Kind: KindChat, Text: "x", Delivery: DeliveryQueued, Proof: ProofUnsigned})
	if err := json.Unmarshal(raw, &back); err != nil || back.Proof != ProofUnsigned || !strings.Contains(string(raw), `"proof":"unsigned"`) {
		t.Fatalf("%s -> %+v %v", raw, back, err)
	}
}

// The plan and split routes record their chat proof like stop, retry and answer (R3).
func TestChatActKindsIncludePlanAndSplit(t *testing.T) {
	for _, k := range []string{"plan", "split"} {
		if err := (TaskFacts{Phase: "AwaitingHuman", ChatAct: &ChatActFact{Kind: k, Proof: ProofSigned}}).Validate(); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
}

// A team_comment message is human-only discussion (multiplayer D4, D5): never delivered to a run,
// bounded UTF-8 text, optional closed via, up to MaxTeamMentions valid user logins, bounded plain externalId.
func TestMessagePayload_KindTeamCommentValidation(t *testing.T) {
	tenMentions := []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7", "u8", "u9", "u10"}
	elevenMentions := append(append([]string(nil), tenMentions...), "u11")
	for _, c := range []struct {
		name string
		p    MessagePayload
		ok   bool
	}{
		{"minimal valid comment", MessagePayload{Kind: KindTeamComment, Text: "looks good", Delivery: DeliveryNone}, true},
		{"newlines tabs and crlf allowed", MessagePayload{Kind: KindTeamComment, Text: "line1\n\tline2\r\n✓ 日本語", Delivery: DeliveryNone}, true},
		{"at max human message bound", MessagePayload{Kind: KindTeamComment, Text: strings.Repeat("x", MaxHumanMessage), Delivery: DeliveryNone}, true},
		{"via web", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "web"}, true},
		{"via slack", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "slack"}, true},
		{"via cli", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "cli"}, true},
		{"invalid via", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "mcp"}, false},
		{"uppercase via refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "Web"}, false},
		{"ten valid mentions", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: tenMentions}, true},
		{"mixed case and hyphenated mention", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"Alice-1", strings.Repeat("a", 39)}}, true},
		{"eleven mentions refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: elevenMentions}, false},
		{"empty mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{""}}, false},
		{"leading hyphen mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"-alice"}}, false},
		{"trailing hyphen mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"alice-"}}, false},
		{"double hyphen mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"a--b"}}, false},
		{"oversized mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{strings.Repeat("a", 40)}}, false},
		{"mention with at sign refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"@alice"}}, false},
		{"mention with underscore refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"alice_b"}}, false},
		{"bot mention refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"dependabot[bot]"}}, false},
		{"valid externalId", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "slack:C0123:173456.000100"}, true},
		{"externalId at bound", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: strings.Repeat("x", MaxExternalID)}, true},
		{"externalId over bound", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: strings.Repeat("x", MaxExternalID+1)}, false},
		{"externalId with newline", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "slack:C1\n1"}, false},
		{"externalId with tab", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "slack:C1\t1"}, false},
		{"externalId with nul", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "slack:C1\x001"}, false},
		{"externalId with zwsp", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "slack:C1\u200b1"}, false},
		{"externalId invalid utf8", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, ExternalID: "\xff"}, false},
		{"queued delivery refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryQueued}, false},
		{"steering delivery refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliverySteering}, false},
		{"empty delivery refused", MessagePayload{Kind: KindTeamComment, Text: "hi"}, false},
		{"wrong kind refused", MessagePayload{Kind: KindChat, Text: "hi", Delivery: DeliveryNone}, false},
		{"empty text refused", MessagePayload{Kind: KindTeamComment, Text: "", Delivery: DeliveryNone}, false},
		{"whitespace text refused", MessagePayload{Kind: KindTeamComment, Text: " \t\n ", Delivery: DeliveryNone}, false},
		{"oversized text refused", MessagePayload{Kind: KindTeamComment, Text: strings.Repeat("x", MaxHumanMessage+1), Delivery: DeliveryNone}, false},
		{"invalid utf8 text refused", MessagePayload{Kind: KindTeamComment, Text: "\xff", Delivery: DeliveryNone}, false},
		{"text with nul refused", MessagePayload{Kind: KindTeamComment, Text: "hi\x00there", Delivery: DeliveryNone}, false},
		{"text with esc refused", MessagePayload{Kind: KindTeamComment, Text: "hi\x1b[31mred", Delivery: DeliveryNone}, false},
		{"text with del refused", MessagePayload{Kind: KindTeamComment, Text: "hi\x7fthere", Delivery: DeliveryNone}, false},
		{"text with c1 control refused", MessagePayload{Kind: KindTeamComment, Text: "hi\u009b31m", Delivery: DeliveryNone}, false},
		{"text with bidi override refused", MessagePayload{Kind: KindTeamComment, Text: "hi\u202ethere", Delivery: DeliveryNone}, false},
		{"text with zwsp refused", MessagePayload{Kind: KindTeamComment, Text: "hi\u200bthere", Delivery: DeliveryNone}, false},
		{"signed proof accepted", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Proof: ProofSigned}, true},
		{"unsigned proof accepted", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Proof: ProofUnsigned}, true},
		{"unknown proof refused", MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Proof: "forged"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := c.p.ValidateTeamComment(); (err == nil) != c.ok {
				t.Fatalf("ValidateTeamComment() = %v, want ok %v", err, c.ok)
			}
		})
	}
	// Error strings must stay closed and never echo untrusted via or mention values.
	if err := (MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Via: "UNTRUSTED_VIA"}).ValidateTeamComment(); err == nil || strings.Contains(err.Error(), "UNTRUSTED_VIA") {
		t.Fatalf("invalid via error echoed untrusted value or passed: %v", err)
	}
	if err := (MessagePayload{Kind: KindTeamComment, Text: "hi", Delivery: DeliveryNone, Mentions: []string{"UNTRUSTED_LOGIN!!"}}).ValidateTeamComment(); err == nil || strings.Contains(err.Error(), "UNTRUSTED_LOGIN") {
		t.Fatalf("invalid mention error echoed untrusted value or passed: %v", err)
	}
}

func TestMessagePayload_TeamCommentFieldsAdditive(t *testing.T) {
	bare := string(Must(MessagePayload{Kind: KindChat, Text: "x", Delivery: DeliveryNone}))
	for _, key := range []string{"via", "mentions", "externalId"} {
		if strings.Contains(bare, key) {
			t.Fatalf("unset %s was written: %s", key, bare)
		}
	}
	want := MessagePayload{
		Kind:       KindTeamComment,
		Text:       "ptal @alice",
		Delivery:   DeliveryNone,
		Via:        "slack",
		Mentions:   []string{"alice"},
		ExternalID: "slack:C0123:173456.000100",
	}
	raw := Must(want)
	var got MessagePayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, want)
	}
}

func TestExtractMentions(t *testing.T) {
	login39 := strings.Repeat("a", 39)
	login40 := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name string
		text string
		want []string
	}{
		{"empty", "", nil},
		{"no mentions", "just a normal comment", nil},
		{"single mention", "ptal @alice", []string{"alice"}},
		{"start of text", "@alice can you look?", []string{"alice"}},
		{"dedup and lowercase preserving order", "hi @Alice, cc @bob-2 and @ALICE then @Bob-2", []string{"alice", "bob-2"}},
		{"punctuation boundaries", "(@alice), [@bob]: @carol! @dave? @eve. @frank's **@grace**", []string{"alice", "bob", "carol", "dave", "eve", "frank", "grace"}},
		{"sentence period at end", "ask @alice.", []string{"alice"}},
		{"ignores emails", "email a@b.com, foo.bar@baz.io, user+tag@example.com, git@github.com:org/repo, tool@v1.2.3", nil},
		{"ignores email-like prefixes and double at", "foo_@alice foo-@bob foo.@carol foo/@dave @@eve", nil},
		{"ignores dotted host scoped team underscore and bot", "see @example.com @types/node @org/team @alice_bob @dependabot[bot]", nil},
		{"ignores nfd combining mark email and trailing combining mark", "jose\u0301@alice and @bob\u0301", nil},
		{"ignores invalid utf8 boundaries", "\xff@alice and @bob\xff", nil},
		{"ignores zero-width and bidi boundaries", "foo\u200b@alice and @bob\u200b and \u202e@carol", nil},
		{"ignores dotted non-ascii and dotted underscore", "see @alice.日本語 and @bob._foo", nil},
		{"ignores invalid logins", "bad @ @-alice @alice- @a--b @" + login40, nil},
		{"accepts 39-char login", "cc @" + login39, []string{login39}},
		{"ignores inline code spans", "check `@alice` and ``@bob`` and ```@carol``` and `` `@dave` `` then @eve", []string{"eve"}},
		{"unclosed inline backtick keeps later mention", "don't use ` here, ask @alice", []string{"alice"}},
		{"unclosed inline backtick stops at blank line", "oops `unclosed\n\nping @alice\n\nbacktick ` here", []string{"alice"}},
		{"strikethrough keeps mention", "~~@alice~~", []string{"alice"}},
		{"email beside mention keeps only mention", "mail a@b.com and ask @alice", []string{"alice"}},
		{"ignores fenced backtick code block", "before @alice\n```go\n// @bob\nfunc f() { // ``` not closing\n}\n```\nafter @carol", []string{"alice", "carol"}},
		{"ignores crlf fenced code block", "before @alice\r\n```\r\n@bob\r\n```\r\nafter @carol", []string{"alice", "carol"}},
		{"ignores indented fenced code block", "   ```\n@ignored\n   ```\n@kept", []string{"kept"}},
		{"ignores tilde fenced code block", "~~~\n@ignored\n~~~\n@kept", []string{"kept"}},
		{"ignores unclosed fenced code block", "@kept\n```\n@ignored\n@also-ignored", []string{"kept"}},
		{"caps at 10 unique mentions", "@u1 @u2 @u3 @u4 @u5 @u6 @u7 @u8 @u9 @u10 @u11 @u12", []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7", "u8", "u9", "u10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractMentions(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ExtractMentions(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
		})
	}
}
