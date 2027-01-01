// SPDX-License-Identifier: Apache-2.0

package catalogue

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// acme is testdata/workflows.yaml, a platform that changes a setting of each kind.
func acme(t *testing.T) *config.Config {
	t.Helper()
	raw, err := os.ReadFile("testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// The Workflows page: every workflow with what each stage runs on, what it does, and where each setting comes from.
func TestWorkflows(t *testing.T) {
	got := Workflows(acme(t), []string{"acme/docs", "acme/web"})
	var names []string
	for _, w := range got {
		names = append(names, w.Name)
	}
	if want := []string{"quick", "standard", "careful", "thorough"}; !slices.Equal(names, want) {
		t.Fatalf("workflows %v, want %v", names, want)
	}
	for i, want := range []string{
		`{"name":"quick","description":"One implementer. For changes a check can verify.","ceilingUSD":5.1,"stepUp":"standard","stepUpCeilingUSD":5.1,
		"stages":[
			{"role":"implementer","model":"agent-default","effort":"high","tier":"standard","checks":true,"stallSteps":80,
			"from":{"checks":"shipped","effort":"agent","judge":"shipped","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}}],
		"from":{"budget":"shipped","description":"shipped","stages":"shipped","stepUp":"shipped"}}`,
		`{"name":"standard","description":"An implementer and a reviewer. The default.","ceilingUSD":5.1,"stepUp":"careful","stepUpCeilingUSD":5.1,
		"stages":[
			{"role":"implementer","model":"agent-default","effort":"high","tier":"standard","checks":true,"stallSteps":80,
			"from":{"checks":"shipped","effort":"agent","judge":"shipped","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}},
			{"role":"reviewer","model":"gemini-standard","effort":"medium","rounds":2,"tier":"frontier","privateModel":"tier-frontier",
			"from":{"effort":"yours","maxRounds":"shipped","model":"yours"}}],
		"defaultIn":["acme/docs","acme/web"],
		"from":{"budget":"shipped","description":"shipped","stages":"shipped","stepUp":"shipped"}}`,
		`{"name":"careful","description":"Planned first, on a smaller budget.","ceilingUSD":5.1,
		"stages":[
			{"role":"scoper","model":"gemini-standard","effort":"low","maxParts":4,"tier":"standard","privateModel":"agent-default",
			"from":{"effort":"yours","model":"yours","split":"shipped"}},
			{"role":"tester","when":"repository.testFirst","model":"agent-default","effort":"high","tier":"standard",
			"from":{"effort":"agent","model":"budget","when":"shipped"}},
			{"role":"implementer","model":"agent-default","effort":"high","search":true,"tier":"standard","checks":true,"stallSteps":80,
			"from":{"checks":"shipped","effort":"agent","model":"budget","search":"shipped","stall":"shipped","stallSteps":"shipped"}},
			{"role":"judge","model":"mistral-light","rounds":2,"privateModel":"tier-light",
			"from":{"judge":"yours","maxRounds":"shipped"}},
			{"role":"reviewer","model":"tier-frontier","effort":"high","rounds":3,"tier":"frontier",
			"from":{"effort":"agent","maxRounds":"yours","model":"budget"}}],
		"from":{"budget":"yours","description":"yours","stages":"shipped","stepUp":"shipped"}}`,
		`{"name":"thorough","description":"Tests first, then two reviews.","ceilingUSD":13.6,
		"stages":[
			{"role":"tester","when":"repository.testFirst","model":"tier-frontier","effort":"high","tier":"frontier",
			"from":{"effort":"agent","model":"budget","when":"yours"}},
			{"role":"implementer","model":"kimi-frontier","effort":"high","tier":"frontier","privateModel":"tier-frontier",
			"from":{"checks":"yours","effort":"agent","judge":"yours","model":"yours","search":"yours","stall":"yours"}},
			{"role":"security-reviewer","model":"gemini-standard","effort":"medium","rounds":1,"tier":"standard","privateModel":"agent-default",
			"from":{"effort":"yours","maxRounds":"yours","model":"yours"}},
			{"role":"reviewer","model":"agent-default","effort":"high","rounds":2,"tier":"standard",
			"from":{"effort":"agent","maxRounds":"yours","model":"budget"}}],
		"from":{"budget":"yours","description":"yours","stages":"yours","stepUp":"yours"}}`,
	} {
		t.Run(names[i], func(t *testing.T) {
			raw, err := json.Marshal(got[i])
			if err != nil {
				t.Fatal(err)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, []byte(want)); err != nil {
				t.Fatal(err)
			}
			if string(raw) != compact.String() {
				t.Fatalf("got\n%s\nwant\n%s", raw, compact.String())
			}
		})
	}
}

// What the workflow leaves to another setting: a role of the platform's own, a template, and triage.
func TestAStageTakesWhatItsWorkflowLeavesOut(t *testing.T) {
	stage := func(cfg *config.Config, workflow, role string) (string, string) {
		for _, w := range Workflows(cfg, nil) {
			for _, s := range w.Stages {
				if w.Name == workflow && s.Role == role {
					return s.Model + " " + s.From["model"], s.Effort + " " + s.From["effort"]
				}
			}
		}
		return "", ""
	}
	cfg := acme(t)
	cfg.Roles["security-reviewer"] = config.RoleDef{Capability: config.CapabilityRead}
	cfg.HarnessProfiles["thorough"] = config.HarnessProfile{Budget: "frontier", Stages: cfg.HarnessProfiles["thorough"].Stages,
		Effort: map[string]config.Effort{"reviewer": "low"}, Models: map[string]config.ModelAlias{"reviewer": "tier-light"}}
	// It runs with a reviewer's token: a reviewer's effort is its own too, and a reviewer's model is not.
	if model, effort := stage(cfg, "thorough", "security-reviewer"); model != "agent-default budget" || effort != "low yours" {
		t.Fatalf("a role that names neither runs %s, %s", model, effort)
	}

	cfg = acme(t)
	cfg.Templates["pair"] = config.Template{Roles: []string{"implementer", "reviewer"}, ReviewerModel: "tier-standard"}
	if model, _ := stage(cfg, "careful", "reviewer"); model != "tier-standard yours" {
		t.Fatalf("a template's reviewerModel: %s", model)
	}

	cfg.HarnessProfiles["standard"], cfg.Loops = config.HarnessProfile{Description: "Triage chooses."}, nil
	if w := Workflows(cfg, nil)[1]; w.Name != "standard" || len(w.Stages) != 0 {
		t.Fatalf("triage chooses its stages: %+v", w)
	}
}
