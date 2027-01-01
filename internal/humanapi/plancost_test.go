// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/roomview"
)

// pricedCatalogue is a repository with the shipped workflows, standard the default, and what a task of each may spend.
type pricedCatalogue struct{ carefulCatalogue }

func (pricedCatalogue) Catalogue(context.Context, string, string, string) (catalogue.Catalogue, error) {
	cat := aiNativeRef(true)
	cat.DefaultWorkflow = "standard"
	for i := range cat.Classes {
		cat.Classes[i].CeilingUSD = 5.1
	}
	pair := catalogue.Profile{Template: "pair", Roles: []string{"implementer", "reviewer"}, Offered: true}
	quick, standard, careful := pair, pair, pair
	quick.CeilingUSD, quick.StepUp, quick.StepUpCeilingUSD = 1.02, "standard", 5.1
	standard.CeilingUSD, standard.StepUp, standard.StepUpCeilingUSD = 5.1, "careful", 13.6
	careful.CeilingUSD = 13.6
	cat.Profiles = map[string]catalogue.Profile{"quick": quick, "standard": standard, "careful": careful}
	return cat, nil
}

// askStart calls the coding agent's start, with the developer's answer to its form when there is one.
func (r planRig) askStart(t *testing.T, workflow string, answer map[string]any) map[string]any {
	t.Helper()
	in := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "smana/ai-native-ref", "workflow": workflow}}
	if answer != nil {
		in["inputResponses"] = map[string]any{formConfirm: answer}
	}
	_, out := rpc28(t, r.env, viaMCP("dev", "X-Test-Token", "tok-dev"), "tools/call", in, formCaps)
	res, _, _ := result28(out)
	return res
}

// formOf is the form res asks the developer to answer: its text and its fields.
func formOf(t *testing.T, res map[string]any) (message string, fields map[string]any) {
	t.Helper()
	asked, _ := res["inputRequests"].(map[string]any)
	form, _ := asked[formConfirm].(map[string]any)
	params, _ := form["params"].(map[string]any)
	schema, _ := params["requestedSchema"].(map[string]any)
	message, _ = params["message"].(string)
	fields, _ = schema["properties"].(map[string]any)
	if message == "" || fields == nil {
		t.Fatalf("no form: %v", res)
	}
	return message, fields
}

// A coding agent's form says what the New task page says: the ceiling of the workflow the plan runs, for each issue, and
// the same of every workflow that the developer may pick in it.
func TestAnAgentsFormPricesTheWorkflowThePlanRuns(t *testing.T) {
	for _, tc := range []struct {
		name, workflow string
		issues         int
		want, choices  string
	}{
		{"one issue", "", 1, "Workflow standard\nBudget up to $5.10 · up to $13.60 if it steps up\n",
			"standard up to $5.10 · up to $13.60 if it steps up; careful up to $13.60; quick up to $1.02 · up to $5.10 if it steps up"},
		{"three issues", "", 3, "Workflow standard\nBudget up to $15.30 · up to $40.80 if it steps up\n",
			"standard up to $15.30 · up to $40.80 if it steps up; careful up to $40.80; quick up to $3.06 · up to $15.30 if it steps up"},
		{"one issue on careful", "careful", 1, "Workflow careful\nBudget up to $13.60\n", "careful up to $13.60; "},
		{"three issues on careful", "careful", 3, "Workflow careful\nBudget up to $40.80\n", "careful up to $40.80; "},
		{"three issues on quick", "quick", 3, "Workflow quick\nBudget up to $3.06 · up to $15.30 if it steps up\n", "quick up to $3.06 · "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanRigOn(t, pricedCatalogue{}, threeSlices[:tc.issues]...)
			message, fields := formOf(t, r.askStart(t, tc.workflow, nil))
			if !strings.Contains(message, tc.want) {
				t.Errorf("the form lacks %q:\n%s", tc.want, message)
			}
			pick, _ := fields["workflow"].(map[string]any)
			if costs, _ := pick["description"].(string); !strings.Contains(costs, tc.choices) {
				t.Errorf("the workflows cost %q, want %q", costs, tc.choices)
			}
		})
	}
}

// The check's step-up is on the basis of what the issues may spend on the workflow they run.
func TestACheckPricesTheStepUpOfThePickedWorkflow(t *testing.T) {
	r := newPlanRigOn(t, pricedCatalogue{}, threeSlices...)
	for _, check := range []struct{ body, want string }{{`{}`, "$40.80"}, {`{"workflow":"quick"}`, "$15.30"}, {`{"workflow":"careful"}`, "$0.00"}} {
		checked := readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/check", check.body), http.StatusOK)
		if got := roomview.Dollars(checked.Plan.Budget.StepUpCeilingUSD); got != check.want {
			t.Errorf("check %s: a step-up may cost %s, want %s", check.body, got, check.want)
		}
	}
}

// Slack's channel has a ceiling of its own: no workflow goes above it, and a cheaper one stays below.
func TestAChannelsCeilingHoldsOnEveryWorkflow(t *testing.T) {
	plan := intake.Plan{Budget: intake.Budget{CeilingUSD: 2, Source: ceilingSource}, Issues: []intake.Issue{{Index: 1}}}
	for workflow, want := range map[float64]float64{5.1: 2, 1.02: 1.02} {
		if got, _ := new(Server).planCost(plan, WorkflowChoice{CeilingUSD: workflow}); got != want {
			t.Errorf("a workflow of $%v under a channel's $2 may spend $%v, want %v", workflow, got, want)
		}
	}
}

// Only a start that showed what a stepped-up task may cost lets its tasks step up by themselves: the record says which.
func TestAStartRecordsWhetherItShowedTheStepUp(t *testing.T) {
	shown := func(r planRig) []bool {
		var out []bool
		for _, rec := range r.starts.recs {
			out = append(out, rec.StepUpShown)
		}
		return out
	}
	for _, tc := range []struct {
		name, body string
		cat        CatalogueSource
		want       bool
	}{
		{"a workflow with a next one", `{}`, pricedCatalogue{}, true},
		{"a picked workflow with a next one", `{"workflow":"quick"}`, pricedCatalogue{}, true},
		{"the deepest workflow", `{"workflow":"careful"}`, pricedCatalogue{}, false},
		{"a factory that names no amount", `{}`, carefulCatalogue{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanRigOn(t, tc.cat, threeSlices[0])
			readAnswer[handoffStartResponse](t, r.post(t, "dev", "/start", tc.body), http.StatusCreated)
			if got := shown(r); !slices.Equal(got, []bool{tc.want}) {
				t.Fatalf("shown = %v, want %v", got, tc.want)
			}
		})
	}
	t.Run("a coding agent's form", func(t *testing.T) {
		r := newPlanRigOn(t, pricedCatalogue{}, threeSlices[0])
		r.askStart(t, "", map[string]any{"action": "accept", "content": map[string]any{"start": true}})
		if got := shown(r); !slices.Equal(got, []bool{true}) {
			t.Fatalf("shown = %v, want true", got)
		}
	})
	// GitHub stopped the first press, and the factory named no amount at the second: each issue keeps what its own press showed.
	t.Run("a start that goes on later", func(t *testing.T) {
		r := newPlanRigOn(t, pricedCatalogue{}, threeSlices...)
		r.github.down = func(title string) bool { return title == threeSlices[2] }
		r.start(t, http.StatusServiceUnavailable)
		r.github.down = nil
		r.srv.Catalogue = NewCatalogueCache(carefulCatalogue{}, nil, nil)
		r.start(t, http.StatusCreated)
		if got := shown(r); !slices.Equal(got, []bool{true, true, false}) {
			t.Fatalf("shown = %v, want the first two alone", got)
		}
	})
	// An earlier check saved the step-up ceiling, and the catalogue then fails: neither a later check nor a later start keeps it.
	t.Run("an unreachable catalogue after a priced check", func(t *testing.T) {
		down := &fakeFactoryCatalogue{byRepo: map[string]error{"smana/ai-native-ref": errors.New("factory down")}}

		r := newPlanRigOn(t, pricedCatalogue{}, threeSlices[0])
		r.srv.Intake = &Intake{Classes: intakeClasses()}
		checked := readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
		if got := roomview.Dollars(checked.Plan.Budget.StepUpCeilingUSD); got != "$13.60" {
			t.Fatalf("first check step-up = %s, want $13.60", got)
		}
		r.srv.Catalogue = NewCatalogueCache(down, nil, nil)
		checked = readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
		if checked.Plan.Budget.StepUpCeilingUSD != 0 {
			t.Fatalf("check while catalogue is down: step-up = %v, want 0", checked.Plan.Budget.StepUpCeilingUSD)
		}

		// Re-populate the stored step-up ceiling, then go straight to /start while the catalogue is down.
		r.srv.Catalogue = NewCatalogueCache(pricedCatalogue{}, nil, nil)
		checked = readAnswer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
		if got := roomview.Dollars(checked.Plan.Budget.StepUpCeilingUSD); got != "$13.60" {
			t.Fatalf("re-check step-up = %s, want $13.60", got)
		}
		r.srv.Catalogue = NewCatalogueCache(down, nil, nil)
		readAnswer[handoffStartResponse](t, r.post(t, "dev", "/start", `{}`), http.StatusCreated)
		if got := shown(r); !slices.Equal(got, []bool{false}) {
			t.Fatalf("shown = %v, want [false]", got)
		}
	})
}
