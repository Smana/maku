// SPDX-License-Identifier: Apache-2.0

package intake_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/intake"
)

// planFixture is a golden plan, decoded: the same bytes every task in this package reads, and this
// file is the only one that knows where they live.
func planFixture(t *testing.T, name string) intake.Plan {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "plan", name+".json"))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var p intake.Plan
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return p
}

// classes is the one-row class table the broker's config would carry for a docs repository: the
// roles and the ceiling a plan takes from config, never from a model.
func classes() map[string]intake.Class {
	return map[string]intake.Class{
		"docs-links": {Roles: []string{"scoper", "implementer", "reviewer"}, CeilingUSD: 2, Source: "class:docs-links.taskUSD"},
	}
}

// CD27: the hash covers every material field and nothing else. A display-only change keeps it.
func TestPlanHashCoversTheMaterialSetOnly(t *testing.T) {
	base := planFixture(t, "single")
	m := intake.Hash(base)
	for name, change := range map[string]func(*intake.Plan){
		"apiVersion": func(p *intake.Plan) { p.APIVersion = "plan/v3" },
		"profile":    func(p *intake.Plan) { p.Issues[0].Profile = "links-solo" },
		"repository": func(p *intake.Plan) { p.Repository = "owner/other" },
		"home":       func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" },
		"new project": func(p *intake.Plan) {
			p.NewProject = intake.NewProject{Title: "Ship the importer", Body: "What it is for."}
		},
		"ceiling":    func(p *intake.Plan) { p.Budget.CeilingUSD = 2.5 },
		"its share":  func(p *intake.Plan) { p.Issues[0].CeilingUSD = 2.5 },
		"budget src": func(p *intake.Plan) { p.Budget.Source = "channel:C1.maxCostUSD" },
		"index":      func(p *intake.Plan) { p.Issues[0].Index = 2 },
		"title":      func(p *intake.Plan) { p.Issues[0].Title = "docs: another" },
		"body":       func(p *intake.Plan) { p.Issues[0].Body += "\n" },
		"acceptance": func(p *intake.Plan) {
			p.Issues[0].Body = strings.Replace(p.Issues[0].Body, "## Acceptance check", "## Acceptance check\n- one", 1)
		},
		"class":     func(p *intake.Plan) { p.Issues[0].Class = "docs" },
		"outcome":   func(p *intake.Plan) { p.Issues[0].Outcome = intake.OutcomePlanFirst },
		"roles":     func(p *intake.Plan) { p.Issues[0].Roles = []string{"implementer", "reviewer"} },
		"dependsOn": func(p *intake.Plan) { p.Issues[0].DependsOn = []int{1} },
	} {
		p := base
		p.Issues = slices.Clone(base.Issues)
		change(&p)
		if intake.Hash(p) == m {
			t.Errorf("%s: the hash did not move", name)
		}
	}
	// Display, and only display: a promise about what will be filed is unaffected.
	for name, change := range map[string]func(*intake.Plan){
		"evidence": func(p *intake.Plan) {
			p.RepositoryEvidence = append(p.RepositoryEvidence, intake.Evidence{Kind: "path", Text: "a.md"})
		},
		"alternative": func(p *intake.Plan) {
			p.Alternatives = []intake.Alternative{{Repository: "o/d", Why: "also serves"}}
		},
		"rev": func(p *intake.Plan) { p.Rev = 3 },
		"question": func(p *intake.Plan) {
			p.Question = &intake.Question{Text: "which?", Recommended: intake.Answer{Answer: "a", Why: "b"}}
		},
		"planner at": func(p *intake.Plan) { p.Planner.At = time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC) },
		"hash field": func(p *intake.Plan) { p.Hash = "sha256:00" },
	} {
		p := base
		p.Issues = slices.Clone(base.Issues)
		change(&p)
		if intake.Hash(p) != m {
			t.Errorf("%s: the hash moved on a field the design does not hash", name)
		}
	}
}

// Ranked gaps and their round are display: the clarification markers in the issue bodies are already
// material, so adding the ranked view cannot change what a person confirmed. WithGaps also owns its
// slice and keeps the legacy single-question view pointed at the highest-ranked gap.
func TestPlanGapsStayDisplayOnly(t *testing.T) {
	p := planFixture(t, "single")
	before := intake.Hash(p)
	gaps := []intake.Gap{
		{ID: "g1", Section: "what-is-wrong", Text: "first", Recommended: intake.Answer{Answer: "use one"}},
		{ID: "g2", Section: "acceptance-check", Text: "second"},
	}
	p = intake.WithGaps(p, gaps)
	p.Round, p.RoundsLeft = 2, 8
	if got := intake.Hash(p); got != before {
		t.Fatalf("display fields changed hash: %s != %s", got, before)
	}
	if p.Question == nil || p.Question.Text != "first" {
		t.Fatalf("first gap not mapped: %+v", p.Question)
	}
	gaps[0].Text = "changed by caller"
	if p.Gaps[0].Text != "first" {
		t.Fatalf("WithGaps aliased its input: %+v", p.Gaps)
	}
	p = intake.WithGaps(p, nil)
	if p.Gaps != nil || p.Question != nil {
		t.Fatalf("no gaps must clear both views: %+v %+v", p.Gaps, p.Question)
	}
}

// The canonical bytes are stable, and the ceiling is an integer: 2000000 micro-dollars for $2.00,
// never `2.0000000000000004` or `2` — the deliberate deviation from the spec's `ceilingUSD`.
func TestPlanHashIsStable(t *testing.T) {
	p := planFixture(t, "three")
	for i := 0; i < 5; i++ {
		if intake.Hash(p) != intake.Hash(planFixture(t, "three")) {
			t.Fatal("unstable")
		}
	}
	m, err := intake.Material(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"apiVersion":"plan/v2","repository":"Smana/ai-native-ref","budget":{"ceilingMicroUSD":2000000,"source":"class:docs-links.taskUSD"},"issues":[{"index":1,`
	if !strings.HasPrefix(string(m), want) {
		t.Fatalf("%s", m)
	}
	if !strings.Contains(string(m), `"roles":[`) || strings.Index(string(m), `"dependsOn"`) < strings.Index(string(m), `"roles"`) {
		t.Fatalf("field order: %s", m)
	}
}

// Review Focus 1: a repository outside the candidate set is refused whole, and the outsider is
// never named in the refusal.
func TestPlanRefusesARepositoryOutsideTheCandidates(t *testing.T) {
	p := planFixture(t, "single")
	p.Repository = "owner/secret-repo"
	if r := intake.Check(p, []string{"Smana/ai-native-ref"}, classes()); r == nil || r.Reason != intake.ReasonRepositoryNotInCandidates {
		t.Fatalf("%+v", r)
	} else if strings.Contains(r.Sentence, "secret-repo") {
		t.Fatalf("the refusal names the outsider: %s", r.Sentence)
	}
}

// Every rule Check applies, one row each, in the order Check applies them: a rule that stops firing,
// or that fires on a plan that holds, is a plan filed under no rule at all.
func TestCheckRefusesEachRule(t *testing.T) {
	const accepted = "Smana/ai-native-ref"
	for _, c := range []struct {
		name string
		// candidates overrides the accepted set; the zero value asks for the one repository.
		candidates []string
		change     func(*intake.Plan)
		// want is the refusal's reason; empty means the plan holds.
		want string
		// detail is a fragment of the diagnostic a reader must see: the field and the bound.
		detail string
		// forbidden must appear in no sentence: Check never echoes what it refused to plan for.
		forbidden string
	}{
		{name: "the fixture holds"},
		{name: "a candidate in another case is the same repository",
			candidates: []string{"smana/AI-NATIVE-REF"}},
		{name: "apiVersion",
			change: func(p *intake.Plan) { p.APIVersion = "plan/v0" },
			want:   intake.ReasonPlannerInvalid, detail: `apiVersion "plan/v0", the contract's is plan/v2`},
		{name: "no issues",
			change: func(p *intake.Plan) { p.Issues = nil },
			want:   intake.ReasonPlannerInvalid, detail: "issues: 0, the contract asks for 1 to 20"},
		{name: "twenty issues accepted",
			change: func(p *intake.Plan) {
				base := p.Issues[0]
				p.Issues = make([]intake.Issue, 20)
				for i := range p.Issues {
					is := base
					is.Index = i + 1
					if i > 0 {
						is.DependsOn = []int{i}
					}
					p.Issues[i] = is
				}
			}},
		{name: "twenty-one issues",
			change: func(p *intake.Plan) { p.Issues = slices.Repeat(p.Issues, 21) },
			want:   intake.ReasonPlannerInvalid, detail: "issues: 21, the contract asks for 1 to 20"},
		{name: "a draft CheckDraft refuses, verbatim",
			change: func(p *intake.Plan) { p.Issues[0].Title = "no area prefix" },
			want:   intake.ReasonInvalidDraft, detail: "invalid_draft: the title is one line"},
		// The indices are the contract's numbering, not a label the plan carries: a consumer files by
		// them, so a duplicate, a zero and a gap are three ways one issue is filed twice or out of
		// order.
		{name: "an index that is not its position",
			change: func(p *intake.Plan) { p.Issues[0].Index = 2 },
			want:   intake.ReasonPlannerInvalid, detail: "issue 1: index 2, the contract numbers its issues from 1 in order"},
		{name: "a zero index",
			change: func(p *intake.Plan) { p.Issues[0].Index = 0 },
			want:   intake.ReasonPlannerInvalid, detail: "issue 1: index 0"},
		{name: "two issues of one index",
			change: func(p *intake.Plan) { p.Issues = append(p.Issues, p.Issues[0]) },
			want:   intake.ReasonPlannerInvalid, detail: "issue 2: index 1"},
		{name: "a dependency on a later issue",
			change: func(p *intake.Plan) { p.Issues[0].DependsOn = []int{2} },
			want:   intake.ReasonPlannerInvalid, detail: "dependsOn 2, which is not an earlier issue"},
		{name: "a dependency on issue zero",
			change: func(p *intake.Plan) { p.Issues[0].DependsOn = []int{0} },
			want:   intake.ReasonPlannerInvalid, detail: "dependsOn 0, which is not an earlier issue"},
		{name: "a class the config does not define",
			change: func(p *intake.Plan) { p.Issues[0].Class = "admin" },
			want:   intake.ReasonInvalidClass, detail: `issue 1: class "admin" is not in the class table`},
		{name: "six evidence items",
			change: func(p *intake.Plan) {
				p.RepositoryEvidence = slices.Repeat([]intake.Evidence{{Kind: "path", Text: "README.md"}}, 6)
			},
			want: intake.ReasonPlanTooLarge, detail: "repositoryEvidence: 6 items, the bound is 5"},
		{name: "an evidence item over 280 runes",
			change: func(p *intake.Plan) {
				// 281 runes and 562 bytes: the bound counts what a reader sees, not what it costs.
				p.RepositoryEvidence = []intake.Evidence{{Kind: "thread", Text: strings.Repeat("é", 281)}}
			},
			want: intake.ReasonPlanTooLarge, detail: "repositoryEvidence[0].text: 281 characters, the bound is 280"},
		{name: "a question with nothing to answer",
			change: func(p *intake.Plan) { p.Question = &intake.Question{Text: "which repository?"} },
			want:   intake.ReasonPlannerInvalid, detail: "question: it carries text and a recommended answer"},
		{name: "a repository outside the candidates",
			change: func(p *intake.Plan) { p.Repository = "owner/secret-repo" },
			want:   intake.ReasonRepositoryNotInCandidates, detail: "outside the ones this request may use",
			forbidden: "secret-repo"},
		{name: "an alternative outside the candidates",
			change: func(p *intake.Plan) {
				p.Alternatives = []intake.Alternative{{Repository: "owner/secret-repo", Why: "also fits"}}
			},
			want: intake.ReasonRepositoryNotInCandidates, detail: "outside the ones this request may use",
			forbidden: "secret-repo"},
		{name: "malformed Decisions",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n\n## Decisions\nD2: later\nD1: earlier"
			},
			want: intake.ReasonInvalidDecisions, detail: "Decisions section is not valid"},
		{name: "marker inside Decisions",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n\n## Decisions\n[NEEDS CLARIFICATION: g1 secret detail]"
			},
			want: intake.ReasonPlannerInvalid, detail: "before ## Decisions", forbidden: "secret detail"},
		{name: "marker inside a Decision record",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n\n## Decisions\nD1: [NEEDS CLARIFICATION: g1 secret detail]"
			},
			want: intake.ReasonPlannerInvalid, detail: "before ## Decisions", forbidden: "secret detail"},
		{name: "marker after Decisions",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n\n## Decisions\nD1: keep\n## Notes\n[NEEDS CLARIFICATION: g1 secret detail]"
			},
			want: intake.ReasonPlannerInvalid, detail: "before ## Decisions", forbidden: "secret detail"},
		{name: "malformed clarification marker",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n[NEEDS CLARIFICATION: g0 secret detail]"
			},
			want: intake.ReasonPlannerInvalid, detail: "malformed clarification marker", forbidden: "secret detail"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := planFixture(t, "single")
			p.Issues = slices.Clone(p.Issues)
			if c.change != nil {
				c.change(&p)
			}
			candidates := c.candidates
			if candidates == nil {
				candidates = []string{accepted}
			}
			r := intake.Check(p, candidates, classes())
			if c.want == "" {
				if r != nil {
					t.Fatalf("a plan that holds was refused: %+v", r)
				}
				return
			}
			if r == nil || r.Reason != c.want {
				t.Fatalf("%s: %+v", c.want, r)
			}
			if !strings.Contains(r.Sentence, c.detail) {
				t.Fatalf("the diagnostic does not name %q: %s", c.detail, r.Sentence)
			}
			if strings.Contains(r.Sentence, "%") {
				t.Fatalf("an unfilled or broken format reached the reader: %s", r.Sentence)
			}
			if c.forbidden != "" && strings.Contains(r.Error(), c.forbidden) {
				t.Fatalf("the refusal echoes %q: %s", c.forbidden, r.Error())
			}
			if c.want == intake.ReasonInvalidDraft {
				// The one message that is not this package's: CheckDraft's own, shown once.
				if _, err := sanitize.CheckDraft(p.Issues[0].Title, p.Issues[0].Body); err == nil || r.Sentence != err.Error() || r.Error() != r.Sentence {
					t.Fatalf("not the validator's message, verbatim: %q", r.Error())
				}
				return
			}
			if !strings.HasPrefix(r.Error(), c.want+": ") {
				t.Fatalf("the error does not open with its reason: %q", r.Error())
			}
		})
	}
}

// The three-issue fixture is the contract at its count: consecutive indices, dependencies on earlier
// issues only. Check holds it, which is what makes the numbering rows above rules and not accidents
// of a one-issue golden.
func TestCheckHoldsTheThreeIssueFixture(t *testing.T) {
	p := planFixture(t, "three")
	if r := intake.Check(p, []string{"smana/ai-native-ref", "smana/cloud-native-ref"}, classes()); r != nil {
		t.Fatalf("%+v", r)
	}
}

// Final validation adds the no-open-clarifications rule without making intermediate plans invalid:
// markers and ranked gaps are legal while composing, but neither may cross a filing door.
func TestCheckFinalRequiresNoGaps(t *testing.T) {
	const accepted = "Smana/ai-native-ref"
	for _, c := range []struct {
		name   string
		change func(*intake.Plan)
		want   string
	}{
		{name: "final plan"},
		{name: "display gap without a marker",
			change: func(p *intake.Plan) {
				*p = intake.WithGaps(*p, []intake.Gap{{ID: "g1", Text: "which command?", Recommended: intake.Answer{Answer: "task check"}}})
			},
			want: intake.ReasonUnresolvedMarker},
		{name: "marker in an issue body",
			change: func(p *intake.Plan) {
				p.Issues[0].Body = strings.Replace(p.Issues[0].Body, "The install link", "[NEEDS CLARIFICATION: g1 which page?]\nThe install link", 1)
			},
			want: intake.ReasonUnresolvedMarker},
		{name: "malformed Decisions",
			change: func(p *intake.Plan) {
				p.Issues[0].Body += "\n\n## Decisions\nD2: later\nD1: earlier"
			},
			want: intake.ReasonInvalidDecisions},
		{name: "intermediate Check errors take precedence",
			change: func(p *intake.Plan) {
				p.Repository = "owner/outside"
				p.Issues[0].Body += "\n[NEEDS CLARIFICATION: g1 which page?]"
			},
			want: intake.ReasonRepositoryNotInCandidates},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := planFixture(t, "single")
			p.Issues = slices.Clone(p.Issues)
			if c.change != nil {
				c.change(&p)
			}
			if c.want != intake.ReasonRepositoryNotInCandidates && c.want != intake.ReasonInvalidDecisions {
				if r := intake.Check(p, []string{accepted}, classes()); r != nil {
					t.Fatalf("intermediate Check refused a composable plan: %+v", r)
				}
			} else if c.want == intake.ReasonInvalidDecisions {
				if r := intake.Check(p, []string{accepted}, classes()); r == nil || r.Reason != intake.ReasonInvalidDecisions {
					t.Fatalf("intermediate Check() = %+v, want %s", r, intake.ReasonInvalidDecisions)
				}
			}
			r := intake.CheckFinal(p, []string{accepted}, classes())
			if c.want == "" {
				if r != nil {
					t.Fatalf("CheckFinal() = %+v", r)
				}
				return
			}
			if r == nil || r.Reason != c.want {
				t.Fatalf("CheckFinal() = %+v, want %s", r, c.want)
			}
			if c.want == intake.ReasonUnresolvedMarker || c.want == intake.ReasonInvalidDecisions {
				if want := intake.ReasonRefusal(c.want).Sentence; r.Sentence != want {
					t.Fatalf("CheckFinal() sentence = %q, want %q", r.Sentence, want)
				}
			}
		})
	}
}

// The closed list is closed: one sentence per reason, and no sentence a reader sees carries a
// placeholder. A reason whose sentence has a diagnostic slot is never emitted without one — "(%s)"
// in a person's line is the same defect as a reason nobody can label.
func TestNoRefusalSentenceEmitsAPlaceholder(t *testing.T) {
	sentences := intake.Sentences()
	declared := []string{
		intake.ReasonPrivateRepository, intake.ReasonRepositoryNotAllowed, intake.ReasonNoWrite,
		intake.ReasonInvalidDraft, intake.ReasonPlannerInvalid, intake.ReasonPlannerUnavailable,
		intake.ReasonPlannerTimeout, intake.ReasonPlanChanged, intake.ReasonRepositoryUnverified,
		intake.ReasonRepositoryNotInCandidates, intake.ReasonRepositoryNotServedHere, intake.ReasonRepositoryServedElsewhere, intake.ReasonInvalidClass, intake.ReasonNotLinked,
		intake.ReasonDailyPlansReached, intake.ReasonPlanTooLarge,
		intake.ReasonUnresolvedMarker, intake.ReasonInvalidDecisions,
	}
	for _, reason := range declared {
		s, ok := sentences[reason]
		if !ok {
			t.Fatalf("%s: declared with no sentence", reason)
		}
		if !strings.Contains(s, "%s") {
			got := intake.RefusalFor(reason, "").Sentence
			if strings.Contains(got, "%") || got != s {
				t.Fatalf("%s: %q", reason, got)
			}
			continue
		}
		// A diagnostic slot: filled, it leaves no placeholder; unfilled, the emitter refuses to emit.
		if got := intake.RefusalFor(reason, "field: 1, the bound is 2").Sentence; strings.Contains(got, "%") {
			t.Fatalf("%s: %q", reason, got)
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s: a sentence with a diagnostic slot was emitted unfilled", reason)
				}
			}()
			_ = intake.RefusalFor(reason, "")
		}()
	}
	if len(sentences) != len(declared) {
		t.Fatalf("%d sentences for %d reasons: one is not in the closed list", len(sentences), len(declared))
	}
}

// P4, P14: plan/v2's `profile` is material: a pin is another promise, so it is another hash.
func TestPlanV2HashCoversProfile(t *testing.T) {
	p := planFixture(t, "single")
	before := intake.Hash(p)
	p.Issues = slices.Clone(p.Issues)
	p.Issues[0].Profile = "links-solo"
	if intake.Hash(p) == before {
		t.Fatal("the hash did not move on profile")
	}
}

// P3: the suggestion is display: the broker's reading and the model's why, never a promise.
func TestSuggestionIsDisplay(t *testing.T) {
	p := planFixture(t, "single")
	before := intake.Hash(p)
	p.Issues = slices.Clone(p.Issues)
	p.Issues[0].Suggestion = &intake.Suggestion{Profile: "links-solo", Roles: []string{"implementer"},
		Merge: intake.MergeShown{Outcome: "auto"}, Why: "one file of links"}
	if intake.Hash(p) != before {
		t.Fatal("the suggestion moved the hash")
	}
}

// apiVersion is material: the same issues under plan/v1 and plan/v2 are two plans, and a v1 plan
// keeps the bytes it was hashed under (it has no profile).
func TestV1AndV2HashDiffer(t *testing.T) {
	v1, v2 := planFixture(t, "v1-single"), planFixture(t, "single")
	if intake.Hash(v1) == intake.Hash(v2) {
		t.Fatal("v1 and v2 hash alike")
	}
	m, err := intake.Material(v1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(m), `"profile"`) {
		t.Fatalf("a plan/v1 hashes a profile: %s", m)
	}
}

// P14: Check knows plan/v2 only; a plan/v1 is upgraded and shown again, never filed.
func TestCheckRefusesV1(t *testing.T) {
	r := intake.Check(planFixture(t, "v1-single"), []string{"Smana/ai-native-ref"}, classes())
	if r == nil || r.Reason != intake.ReasonPlannerInvalid {
		t.Fatalf("%+v", r)
	}
}

// The suggestion's why is untrusted model text bounded at 200 characters; one more is refused,
// never truncated.
func TestWhyBound(t *testing.T) {
	for n, want := range map[int]string{200: "", 201: intake.ReasonPlanTooLarge} {
		p := planFixture(t, "single")
		p.Issues = slices.Clone(p.Issues)
		p.Issues[0].Suggestion = &intake.Suggestion{Why: strings.Repeat("é", n)}
		r := intake.Check(p, []string{"Smana/ai-native-ref"}, classes())
		if (r == nil && want != "") || (r != nil && r.Reason != want) {
			t.Fatalf("%d runes: %+v, want %q", n, r, want)
		}
	}
}

// A pin passes Check when it is a profile's name: whether it holds is CheckPin's, against the
// catalogue. Anything else, which would land in a body and a label, is refused.
func TestCheckTakesAPinShapedLikeAName(t *testing.T) {
	for profile, want := range map[string]string{"links-solo": "", "Links Solo": intake.ReasonPlannerInvalid, "x\n## Decisions": intake.ReasonPlannerInvalid} {
		p := planFixture(t, "single")
		p.Issues = slices.Clone(p.Issues)
		p.Issues[0].Profile = profile
		r := intake.Check(p, []string{"Smana/ai-native-ref"}, classes())
		if (r == nil && want != "") || (r != nil && r.Reason != want) {
			t.Fatalf("%q: %+v, want %q", profile, r, want)
		}
	}
}

func TestTheOutcomeIsInferredFromTheRequest(t *testing.T) {
	offered := intake.AllOutcomes()
	for _, tc := range []struct {
		name        string
		text        string
		modelChoice string
		want        string
		inferred    bool
	}{
		{"investigate lead", "Investigate why the broker memory grows overnight", "", intake.OutcomeReport, true},
		{"why question", "Why does the reconciler requeue every minute?", "", intake.OutcomeReport, true},
		{"find out", "Can you find out what broke the nightly link check?", "", intake.OutcomeReport, true},
		{"please investigate", "Please investigate the flaky e2e test in k3d", "", intake.OutcomeReport, true},
		{"pr url with review", "Please review https://github.com/Smana/maku/pull/42 before we merge", "", intake.OutcomeReview, true},
		{"review pr url", "Review this PR: https://github.com/Smana/ai-native-ref/pull/108", "", intake.OutcomeReview, true},
		{"plan first", "Plan first: split the reconciler into two packages", "", intake.OutcomePlanFirst, true},
		{"show me the plan", "Refactor the storage layer, show me the plan before editing", "", intake.OutcomePlanFirst, true},
		{"ordinary fix", "Fix the broken link in docs/factory.md", "", intake.OutcomeChange, false},
		{"fix mentioning investigate", "Update the investigate template docs to mention timeouts", "", intake.OutcomeChange, false},
		{"pr url without review", "Fix the typo mentioned in https://github.com/Smana/maku/pull/42", "", intake.OutcomeChange, false},
		{"model choice applies when offered", "Look closely at the Helm chart values for memory limits", intake.OutcomeReport, intake.OutcomeReport, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, inferred, note := intake.ResolveOutcome(tc.text, tc.modelChoice, offered)
			if got != tc.want || inferred != tc.inferred || note != "" {
				t.Fatalf("ResolveOutcome(%q, %q) = (%q, %v, %q), want (%q, %v, \"\")",
					tc.text, tc.modelChoice, got, inferred, note, tc.want, tc.inferred)
			}
		})
	}
}

func TestAnOutcomeNotOfferedFallsBackToChange(t *testing.T) {
	d := intake.Draft{
		Repository: "Smana/ai-native-ref",
		Issues:     []intake.DraftIssue{{Title: "docs: investigate broken link", Body: validBody, Class: "docs-links", Outcome: intake.OutcomeReport}},
	}
	in := composeIn()
	in.Text = "Investigate why the install link 404s"
	in.Outcomes = []string{intake.OutcomeChange}
	p, err := intake.Compose(d, in)
	if err != nil {
		t.Fatal(err)
	}
	if intake.NormalizeOutcome(p.Issues[0].Outcome) != intake.OutcomeChange {
		t.Fatalf("Outcome = %q, want change", p.Issues[0].Outcome)
	}
	if p.Issues[0].OutcomeNote == "" {
		t.Fatalf("expected fallback OutcomeNote when report is not offered")
	}
	// When report is offered, it is kept and marked inferred with no fallback note.
	in.Outcomes = []string{intake.OutcomeChange, intake.OutcomeReport}
	p, err = intake.Compose(d, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Issues[0].Outcome != intake.OutcomeReport || !p.Issues[0].OutcomeInferred || p.Issues[0].OutcomeNote != "" {
		t.Fatalf("offered report: outcome=%q inferred=%v note=%q", p.Issues[0].Outcome, p.Issues[0].OutcomeInferred, p.Issues[0].OutcomeNote)
	}
}

func TestTheOutcomeChangesThePlansHash(t *testing.T) {
	base := planFixture(t, "single")
	hDefault := intake.Hash(base)

	// Unset and explicit "change" represent the same outcome and hash identically.
	asChange := base
	asChange.Issues = slices.Clone(base.Issues)
	asChange.Issues[0].Outcome = intake.OutcomeChange
	if got := intake.Hash(asChange); got != hDefault {
		t.Fatalf("explicit change hash %s != unset hash %s", got, hDefault)
	}

	seen := map[string]string{hDefault: "change"}
	for _, outcome := range []string{intake.OutcomePlanFirst, intake.OutcomeReview, intake.OutcomeReport} {
		p := base
		p.Issues = slices.Clone(base.Issues)
		p.Issues[0].Outcome = outcome
		h := intake.Hash(p)
		if prev, dup := seen[h]; dup {
			t.Fatalf("outcome %q collided with %q (%s)", outcome, prev, h)
		}
		seen[h] = outcome
	}
}
