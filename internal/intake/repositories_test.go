// SPDX-License-Identifier: Apache-2.0

package intake_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/intake"
)

// acrossPlan is a plan on owner/repository whose second issue is filed in owner/web, and the class
// table that holds it: owner/web's one class is site, live, with a workflow of its own.
func acrossPlan() (intake.Plan, map[string]intake.Class) {
	p := finalBase()
	p.Issues[1].Repository, p.Issues[1].Class = "owner/web", "site"
	p.Hash = intake.Hash(p)
	web := intake.ClassesFromCatalogue(catalogue.Catalogue{Repository: "owner/web", DefaultWorkflow: "careful",
		Classes:  []catalogue.Class{{Name: "site", Mode: catalogue.ModeLive, CeilingUSD: 5}},
		Profiles: map[string]catalogue.Profile{"careful": {Roles: []string{"planner", "implementer"}, Offered: true}}})
	own := intake.ClassesFromCatalogue(docsCatalogue("owner/repository", false))
	return p, intake.WithClasses(own, "Owner/web", web)
}

func TestAPlanOverSeveralRepositories(t *testing.T) {
	p, classes := acrossPlan()
	both := []string{"owner/repository", "owner/web"}
	if got := p.Repositories(); !slices.Equal(got, both) {
		t.Fatalf("repositories = %q, want %q", got, both)
	}
	if p.Home(p.Issues[0]) != both[0] || p.Home(p.Issues[1]) != both[1] {
		t.Fatalf("homes = %q, %q", p.Home(p.Issues[0]), p.Home(p.Issues[1]))
	}
	if r := intake.Check(p, both, classes); r != nil {
		t.Fatalf("the plan does not hold: %v", r)
	}
	if r := intake.Check(p, both[:1], classes); r == nil || r.Reason != intake.ReasonRepositoryNotInCandidates || strings.Contains(r.Sentence, "web") {
		t.Fatalf("an issue outside the candidates: %+v", r)
	}

	// Each issue is held to its own repository's classes, and takes its roles and outcome from them.
	for i, class := range []string{"site", "review"} {
		moved := cloneRevisionPlan(p)
		moved.Issues[i].Class = class
		if r := intake.Check(moved, both, classes); r == nil || r.Reason != intake.ReasonInvalidClass {
			t.Fatalf("issue %d takes the other repository's class %s: %+v", i+1, class, r)
		}
	}
	got := intake.Resuggest(intake.MaterialRoles(p, classes), classes)
	if !slices.Equal(got.Issues[0].Roles, []string{"implementer"}) || !slices.Equal(got.Issues[1].Roles, []string{"planner", "implementer"}) {
		t.Fatalf("roles = %q, %q", got.Issues[0].Roles, got.Issues[1].Roles)
	}
	if a, b := got.Issues[0].Suggestion.Merge.Outcome, got.Issues[1].Suggestion.Merge.Outcome; a != catalogue.OutcomeMaintainer || b != catalogue.OutcomeAuto {
		t.Fatalf("merge outcomes = %s, %s", a, b)
	}
}

// Each issue of a plan in a project has an amount of its own, and the plan's is their sum, to the cent.
func TestPriced(t *testing.T) {
	p, _ := acrossPlan()
	p.Budget.StepUpCeilingUSD = 12
	got := intake.Priced(p, []float64{5.1, 10.2})
	if got.Issues[0].CeilingUSD != 5.1 || got.Issues[1].CeilingUSD != 10.2 || got.Budget.CeilingUSD != 15.3 || got.Budget.StepUpCeilingUSD != 0 {
		t.Fatalf("issues = %v and %v, budget = %+v", got.Issues[0].CeilingUSD, got.Issues[1].CeilingUSD, got.Budget)
	}
	if got.Hash != intake.Hash(got) || got.Hash == p.Hash || p.Issues[0].CeilingUSD != 0 {
		t.Fatalf("hash = %s, of a plan whose hash was %s", got.Hash, p.Hash)
	}
}
