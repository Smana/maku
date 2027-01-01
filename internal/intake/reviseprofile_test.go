// SPDX-License-Identifier: Apache-2.0

package intake_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/intake"
)

// finalBase is a plan with every gap answered: the only plan a profile is pinned on.
func finalBase() intake.Plan {
	p := intake.Plan{
		APIVersion: intake.APIVersion,
		Rev:        3,
		Round:      2,
		RoundsLeft: 8,
		Repository: "owner/repository",
		Budget:     intake.Budget{CeilingUSD: 8, Source: "catalogue:review.ceilingUSD"},
		Issues: []intake.Issue{
			{Index: 1, Title: "docs: owner is unclear", Class: "review", Roles: []string{},
				Body:       "## What is wrong\nThe owner is unclear.\n## What it should be\nThe owner is documented.\n## Acceptance check\nThe owner is named.\n\n## Decisions\nD2 [g1]: docs team",
				Suggestion: &intake.Suggestion{Profile: "review-frontier", Why: "several files"}},
			{Index: 2, Title: "docs: API is unclear", Class: "review", Roles: []string{}, DependsOn: []int{1},
				Body: "## What is wrong\nThe API is unclear.\n## What it should be\nThe API is explicit.\n## Acceptance check\nThe API contract is explicit."},
		},
	}
	p.Hash = intake.Hash(p)
	return p
}

// Review Focus 2: a profile revision changes nothing but issues[].profile and the one record it
// appends; rounds, gaps and every other material field stay as the base had them.
func TestReviseProfileOnly(t *testing.T) {
	base := finalBase()
	candidate := cloneRevisionPlan(base)
	candidate.Issues[1].Profile = "review-frontier"
	candidate.Round, candidate.Gaps = 99, []intake.Gap{{ID: "forged"}} // display input is not trusted

	got, err := intake.Revise(base, base.Hash, candidate, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.Issues[1].Profile != "review-frontier" || got.Issues[0].Profile != "" {
		t.Fatalf("profiles = %q, %q", got.Issues[0].Profile, got.Issues[1].Profile)
	}
	if got.Round != base.Round || got.RoundsLeft != base.RoundsLeft || got.Rev != base.Rev || len(got.Gaps) != 0 {
		t.Fatalf("display changed: %+v", got)
	}
	if got.Issues[0].Body != base.Issues[0].Body {
		t.Fatalf("unpinned issue body changed: %q", got.Issues[0].Body)
	}
	wantBody := base.Issues[1].Body + "\n\n## Decisions\nD3: workflow: review-frontier, pinned by the developer"
	if got.Issues[1].Body != wantBody {
		t.Fatalf("body = %q\nwant %q", got.Issues[1].Body, wantBody)
	}
	for i := range got.Issues {
		b, g := base.Issues[i], got.Issues[i]
		if g.Title != b.Title || g.Class != b.Class || !slices.Equal(g.Roles, b.Roles) || !slices.Equal(g.DependsOn, b.DependsOn) {
			t.Fatalf("issue %d material changed: %+v", i+1, g)
		}
	}
	if got.Hash == base.Hash || got.Hash != intake.Hash(got) {
		t.Fatalf("hash not renewed: %s", got.Hash)
	}
	if r := intake.CheckFinal(got, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r != nil {
		t.Fatalf("pinned plan does not hold CheckFinal: %v", r)
	}

	t.Run("back to the factory's choice is a decision too", func(t *testing.T) {
		again := cloneRevisionPlan(got)
		again.Issues[1].Profile = ""
		next, err := intake.Revise(got, got.Hash, again, 10)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(next.Issues[1].Body, "\nD4: workflow: factory's choice, chosen by the developer") {
			t.Fatalf("body = %q", next.Issues[1].Body)
		}
	})
}

// A profile revision is a profile revision only: any other edit beside it is refused whole, and a
// profile is pinned only once every gap is answered.
func TestReviseProfileRejectsOtherEdits(t *testing.T) {
	for name, mutate := range map[string]func(*intake.Plan){
		"title":    func(p *intake.Plan) { p.Issues[0].Title = "docs: rewritten" },
		"home":     func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" },
		"project":  func(p *intake.Plan) { p.NewProject.Body = "For something else." },
		"ceiling":  func(p *intake.Plan) { p.Issues[0].CeilingUSD = 9 },
		"body":     func(p *intake.Plan) { p.Issues[0].Body += "\nD3: sneaked in" },
		"class":    func(p *intake.Plan) { p.Issues[0].Class = "docs-links" },
		"roles":    func(p *intake.Plan) { p.Issues[0].Roles = []string{"implementer"} },
		"bad name": func(p *intake.Plan) { p.Issues[0].Profile = "Review Frontier\n## Decisions" },
	} {
		t.Run(name, func(t *testing.T) {
			base := finalBase()
			candidate := cloneRevisionPlan(base)
			candidate.Issues[0].Profile = "review-frontier"
			mutate(&candidate)
			_, err := intake.Revise(base, base.Hash, candidate, 10)
			requireRevisionRefusal(t, err, intake.ReasonPlannerInvalid)
		})
	}
	t.Run("gaps left", func(t *testing.T) {
		base := revisionBase()
		candidate := cloneRevisionPlan(base)
		candidate.Issues[0].Profile = "review-frontier"
		_, err := intake.Revise(base, base.Hash, candidate, 10)
		requireRevisionRefusal(t, err, intake.ReasonPlannerInvalid)
	})
}

// A kept factory's choice with a named suggestion is written down as an Assumption, once, in the
// closed record grammar; a pinned issue and a plan without a suggestion gain nothing.
func TestProfileRecord(t *testing.T) {
	base := finalBase()
	got := intake.RecordProfiles(base)
	want := base.Issues[0].Body + "\nA3: workflow: factory's choice; suggested review-frontier"
	if got.Issues[0].Body != want {
		t.Fatalf("body = %q\nwant %q", got.Issues[0].Body, want)
	}
	if got.Issues[1].Body != base.Issues[1].Body {
		t.Fatalf("an issue without a suggestion gained a record: %q", got.Issues[1].Body)
	}
	if got.Hash != intake.Hash(got) || got.Hash == base.Hash {
		t.Fatalf("hash = %s", got.Hash)
	}
	if again := intake.RecordProfiles(got); again.Hash != got.Hash {
		t.Fatal("RecordProfiles is not idempotent")
	}
	for _, is := range got.Issues {
		if _, err := sanitize.CheckFinalDraft(is.Title, is.Body); err != nil {
			t.Fatalf("record grammar: %v", err)
		}
	}

	pinned := cloneRevisionPlan(base)
	pinned.Issues[0].Profile = "review-frontier"
	pinned.Hash = intake.Hash(pinned)
	if got := intake.RecordProfiles(pinned); got.Hash != pinned.Hash {
		t.Fatal("a pinned issue gained an Assumption")
	}
	if !intake.IsProfileRevision(base, pinned) || intake.IsProfileRevision(base, base) {
		t.Fatal("IsProfileRevision")
	}
}

// A pin replaces the factory's-choice Assumption: the body never says both.
func TestReviseProfileReplacesTheAssumption(t *testing.T) {
	base := intake.RecordProfiles(finalBase())
	candidate := cloneRevisionPlan(base)
	candidate.Issues[0].Profile = "review-frontier"
	got, err := intake.Revise(base, base.Hash, candidate, 10)
	if err != nil {
		t.Fatal(err)
	}
	body := got.Issues[0].Body
	if strings.Contains(body, "factory's choice; suggested") || !strings.HasSuffix(body, "\nD3: workflow: review-frontier, pinned by the developer") {
		t.Fatalf("body = %q", body)
	}
	if !strings.Contains(body, "D2 [g1]: docs team") {
		t.Fatalf("a settled record was removed: %q", body)
	}
	if r := intake.CheckFinal(got, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r != nil {
		t.Fatal(r)
	}
}

func TestReviseProfileNumbersD1AfterStrippingFactorysChoice(t *testing.T) {
	p := intake.Plan{
		APIVersion: intake.APIVersion,
		Rev:        1,
		Round:      1,
		RoundsLeft: 9,
		Repository: "owner/repository",
		Budget:     intake.Budget{CeilingUSD: 4, Source: "catalogue:review.ceilingUSD"},
		Issues: []intake.Issue{
			{Index: 1, Title: "docs: owner is unclear", Class: "review", Roles: []string{},
				Body:       "## What is wrong\nThe owner is unclear.\n## What it should be\nThe owner is documented.\n## Acceptance check\nThe owner is named.",
				Suggestion: &intake.Suggestion{Profile: "review-frontier", Why: "several files"}},
		},
	}
	p.Hash = intake.Hash(p)
	base := intake.RecordProfiles(p)
	if !strings.HasSuffix(base.Issues[0].Body, "\n## Decisions\nA1: workflow: factory's choice; suggested review-frontier") {
		t.Fatalf("recorded base = %q", base.Issues[0].Body)
	}

	candidate := cloneRevisionPlan(base)
	candidate.Issues[0].Profile = "review-frontier"
	got, err := intake.Revise(base, base.Hash, candidate, 10)
	if err != nil {
		t.Fatal(err)
	}
	wantSuffix := "\n\n## Decisions\nD1: workflow: review-frontier, pinned by the developer"
	if strings.Contains(got.Issues[0].Body, "factory's choice; suggested") || strings.Contains(got.Issues[0].Body, "D2:") ||
		!strings.HasSuffix(got.Issues[0].Body, wantSuffix) {
		t.Fatalf("body = %q, want suffix %q", got.Issues[0].Body, wantSuffix)
	}
	if r := intake.CheckFinal(got, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r != nil {
		t.Fatal(r)
	}

	t.Run("multi-issue pin stays monotonic past untouched issues", func(t *testing.T) {
		two := intake.Plan{
			APIVersion: intake.APIVersion,
			Rev:        1,
			Round:      1,
			RoundsLeft: 9,
			Repository: "owner/repository",
			Budget:     intake.Budget{CeilingUSD: 8, Source: "catalogue:review.ceilingUSD"},
			Issues: []intake.Issue{
				{Index: 1, Title: "docs: owner is unclear", Class: "review", Roles: []string{},
					Body:       "## What is wrong\nThe owner is unclear.\n## What it should be\nThe owner is documented.\n## Acceptance check\nThe owner is named.",
					Suggestion: &intake.Suggestion{Profile: "review-frontier", Why: "several files"}},
				{Index: 2, Title: "docs: API is unclear", Class: "review", Roles: []string{}, DependsOn: []int{1},
					Body:       "## What is wrong\nThe API is unclear.\n## What it should be\nThe API is explicit.\n## Acceptance check\nThe API contract is explicit.",
					Suggestion: &intake.Suggestion{Profile: "review-frontier", Why: "several files"}},
			},
		}
		two.Hash = intake.Hash(two)
		recorded := intake.RecordProfiles(two)

		// Pinning only issue 1 keeps issue 2's A2, so issue 1 gets D3.
		pinOne := cloneRevisionPlan(recorded)
		pinOne.Issues[0].Profile = "review-frontier"
		gotOne, err := intake.Revise(recorded, recorded.Hash, pinOne, 10)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(gotOne.Issues[0].Body, "\n## Decisions\nD3: workflow: review-frontier, pinned by the developer") {
			t.Fatalf("issue 1 body = %q", gotOne.Issues[0].Body)
		}

		// Pinning both issues strips both A1 and A2 first, so they get D1 and D2.
		pinBoth := cloneRevisionPlan(recorded)
		pinBoth.Issues[0].Profile = "review-frontier"
		pinBoth.Issues[1].Profile = "review-frontier"
		gotBoth, err := intake.Revise(recorded, recorded.Hash, pinBoth, 10)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(gotBoth.Issues[0].Body, "\n## Decisions\nD1: workflow: review-frontier, pinned by the developer") ||
			!strings.HasSuffix(gotBoth.Issues[1].Body, "\n## Decisions\nD2: workflow: review-frontier, pinned by the developer") {
			t.Fatalf("pinBoth bodies = %q / %q", gotBoth.Issues[0].Body, gotBoth.Issues[1].Body)
		}
	})
}

// A pinned issue carries the Decision record that pinned it: one without is refused.
func TestCheckFinalNeedsThePinRecord(t *testing.T) {
	p := finalBase()
	p.Issues[0].Profile = "review-frontier"
	if r := intake.CheckFinal(p, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r == nil || r.Reason != intake.ReasonPlannerInvalid {
		t.Fatalf("a pin without its record: %+v", r)
	}
	other := finalBase()
	other.Issues[0].Body += "\nD3: profile: review-pair, pinned by the developer"
	other.Issues[0].Profile = "review-frontier"
	if r := intake.CheckFinal(other, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r == nil {
		t.Fatal("a record for another profile was taken")
	}
}

// G3: the material roles follow the pin: the pinned profile's template, else the floor's.
func TestMaterialRoles(t *testing.T) {
	classes := map[string]intake.Class{"review": {Mode: "off", Floor: "review-floor", Roles: nil,
		Offered: []string{"review-frontier"}, ProfileRoles: map[string][]string{"review-frontier": {"implementer", "tester", "reviewer"}}}}
	p := finalBase()
	p.Issues[0].Profile = "review-frontier"
	got := intake.MaterialRoles(p, classes)
	if !slices.Equal(got.Issues[0].Roles, []string{"implementer", "tester", "reviewer"}) || len(got.Issues[1].Roles) != 0 {
		t.Fatalf("%+v", got.Issues)
	}
	if got.Hash != intake.Hash(got) || got.Hash == intake.Hash(p) {
		t.Fatal("the roles are material: the hash covers them")
	}
	got.Issues[0].Profile = ""
	if back := intake.MaterialRoles(got, classes); len(back.Issues[0].Roles) != 0 {
		t.Fatalf("unpinned roles %v, want the floor's", back.Issues[0].Roles)
	}
}

// WF1: records are written with workflow:, and a plan recorded before that, with profile:, still
// reads: its pin holds CheckFinal, its factory's-choice Assumption counts and a pin replaces it.
func TestRevisePlanReadsBothSpellings(t *testing.T) {
	for _, word := range []string{"profile", "workflow"} {
		t.Run(word, func(t *testing.T) {
			pinned := finalBase()
			pinned.Issues[0].Body += "\nD3: " + word + ": review-frontier, pinned by the developer"
			pinned.Issues[0].Profile = "review-frontier"
			if r := intake.CheckFinal(pinned, []string{"owner/repository"}, map[string]intake.Class{"review": {}}); r != nil {
				t.Fatalf("the pin's record is not read: %v", r)
			}

			kept := finalBase()
			kept.Issues[0].Body += "\nA3: " + word + ": factory's choice; suggested review-frontier"
			kept.Hash = intake.Hash(kept)
			if again := intake.RecordProfiles(kept); again.Hash != kept.Hash {
				t.Fatalf("a second Assumption was written: %q", again.Issues[0].Body)
			}
			candidate := cloneRevisionPlan(kept)
			candidate.Issues[0].Profile = "review-frontier"
			got, err := intake.Revise(kept, kept.Hash, candidate, 10)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got.Issues[0].Body, "factory's choice; suggested") {
				t.Fatalf("the Assumption was kept beside the pin: %q", got.Issues[0].Body)
			}
		})
	}
}
