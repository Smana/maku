// SPDX-License-Identifier: Apache-2.0

package catalogue

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// live is shaped like ai-native-ref's config: docs-links live, review off, three workflows and none.
func live() *config.Config {
	return &config.Config{
		Defaults: config.Defaults{DataClass: "public"},
		Tiers:    map[string]config.Tier{"light": {TaskUSD: 2}, "standard": {TaskUSD: 4}, "frontier": {TaskUSD: 8}},
		Templates: map[string]config.Template{
			"solo": {Roles: []string{"implementer"}},
			"pair": {Roles: []string{"implementer", "reviewer"}},
		},
		HarnessProfiles: map[string]config.HarnessProfile{
			"quick":    {Template: "solo", Tier: "light", Description: "One implementer"},
			"standard": {Checks: new(true), Description: "The default: triage picks the template"},
			"careful": {Template: "pair", Tier: "frontier", Checks: new(true), Description: "Changes across several files",
				Escalation: &config.Escalation{NotConverged: "standard"}},
			"none": {Template: config.TemplateNone},
		},
		Loops:      map[string]config.Loop{"careful": {Tests: true}},
		Evaluation: config.Evaluation{Mode: "observe", ControlPercent: 20, Treatment: "careful"},
		Repositories: []config.Repository{{
			Name:        "Smana/cloud-native-ref",
			Maintainers: []string{"Smana"},
			Merge:       config.Merge{ApproveToMerge: true, ContractCheck: "contract"},
			Workflow:    config.RepositoryWorkflow{Default: "careful", TestFirst: true},
			Classes: map[string]config.Class{
				"docs-links": {Description: "Dead links in docs", Live: true},
				"review":     {Description: "Anything else: a maintainer merges"},
				"revert":     {Shadow: true},
				"deps-patch": {Shadow: true, Author: &config.Author{Adopt: &config.Adopt{Logins: []string{"renovate[bot]"}}}},
				"oracled":    {Oracle: &config.Oracle{}},
			},
		}},
	}
}

func names(c Catalogue) []string {
	var out []string
	for _, cl := range c.Classes {
		out = append(out, cl.Name)
	}
	return out
}

func TestBuildOffersClasses(t *testing.T) {
	c, ok := Build(live(), "smana/CLOUD-native-ref", true)
	if !ok {
		t.Fatal("served repository: not built")
	}
	if got := names(c); !slices.Equal(got, []string{"docs-links", "review"}) {
		t.Fatalf("offered = %v: want docs-links, review (no revert, adopted or oracle class)", got)
	}
	if c.Repository != "Smana/cloud-native-ref" {
		t.Fatalf("repository = %q: want the configured spelling", c.Repository)
	}
	// Every class's ceiling is the default workflow's tier's (careful, frontier).
	if dl, _ := c.Class("docs-links"); dl != (Class{Name: "docs-links", Description: "Dead links in docs", Mode: ModeLive, CeilingUSD: 8}) {
		t.Fatalf("docs-links = %+v", dl)
	}
	if rv, _ := c.Class("review"); rv.Mode != ModeOff || rv.CeilingUSD != 8 {
		t.Fatalf("review = %+v", rv)
	}
	if !c.ApproveToMerge || !c.Maintainer || c.DefaultWorkflow != "careful" || c.Evaluation != (Evaluation{Mode: "observe", ControlPercent: 20, Treatment: "careful"}) {
		t.Fatalf("catalogue = %+v", c)
	}

	t.Run("review comes from the factory default when the repository omits it", func(t *testing.T) {
		cfg := live()
		delete(cfg.Repositories[0].Classes, "review")
		c, _ := Build(cfg, "Smana/cloud-native-ref", false)
		rv, ok := c.Class("review")
		if !ok || rv.Mode != ModeOff || c.Maintainer {
			t.Fatalf("review = %+v, %t", rv, ok)
		}
	})
	t.Run("a repository with no classes offers review", func(t *testing.T) {
		cfg := live()
		cfg.Repositories[0].Classes = nil
		c, _ := Build(cfg, "Smana/cloud-native-ref", false)
		if got := names(c); !slices.Equal(got, []string{"review"}) {
			t.Fatalf("offered = %v", got)
		}
	})
}

// WF4: every workflow is offered on every class, the repository's default first; none never is.
func TestProfileOffered(t *testing.T) {
	c, _ := Build(live(), "Smana/cloud-native-ref", false)
	if p := c.Profiles["quick"]; !p.Offered || p.NotOffered != "" || !slices.Equal(p.Roles, []string{"implementer"}) || p.Tier != "light" || p.TestFirst {
		t.Fatalf("quick = %+v", p)
	}
	if p := c.Profiles["careful"]; !p.Offered || !p.TestFirst || p.Escalation == nil || p.Escalation.NotConverged != "standard" {
		t.Fatalf("careful = %+v: the repository's testFirst runs in careful (WF7)", p)
	}
	if p := c.Profiles["standard"]; p.Offered || p.NotOffered != "no_template" || p.Roles != nil {
		t.Fatalf("standard = %+v: a workflow with no template is not offered (P15)", p)
	}
	if _, ok := c.Profiles["none"]; ok {
		t.Fatal("none is offered: it runs nothing")
	}
	for _, class := range []string{"review", "docs-links"} {
		if got := c.OfferedProfiles(class); !slices.Equal(got, []string{"careful", "quick"}) {
			t.Fatalf("OfferedProfiles(%s) = %v: the default first, the unoffered one left out", class, got)
		}
	}
	if got := c.OfferedProfiles("nope"); got != nil {
		t.Fatalf("OfferedProfiles(nope) = %v", got)
	}
	cfg := live()
	cfg.Repositories[0].Workflow = config.RepositoryWorkflow{}
	c, _ = Build(cfg, "Smana/cloud-native-ref", false)
	if c.DefaultWorkflow != "standard" || c.Profiles["careful"].TestFirst {
		t.Fatalf("a repository without a workflow block: default %q, careful %+v", c.DefaultWorkflow, c.Profiles["careful"])
	}
	if got := c.Workflows(); !slices.Equal(got, []string{"careful", "quick"}) {
		t.Fatalf("Workflows = %v: an unoffered default is left out, the rest by name", got)
	}

	t.Run("the default says where it comes from", func(t *testing.T) {
		if c.DefaultFrom != offer.FromPlatform {
			t.Fatalf("the platform's default is from %q", c.DefaultFrom)
		}
		cfg.SetWorkflowSource(func(string) (config.WorkflowChoice, bool) {
			return config.WorkflowChoice{Default: "careful", File: ".github/maku.yaml"}, true
		})
		if c, _ := Build(cfg, "Smana/cloud-native-ref", false); c.DefaultWorkflow != "careful" || c.DefaultFrom != ".github/maku.yaml" {
			t.Fatalf("the repository's own choice: %q from %q", c.DefaultWorkflow, c.DefaultFrom)
		}
	})

	t.Run("step-up target and ceiling", func(t *testing.T) {
		cfg := live()
		cfg.HarnessProfiles["standard"] = config.HarnessProfile{Template: "pair", StepUp: "careful"}
		cfg.HarnessProfiles["quick"] = config.HarnessProfile{Template: "solo", Tier: "light", StepUp: "standard"}
		c, _ := Build(cfg, "Smana/cloud-native-ref", false)
		if p := c.Profiles["standard"]; p.StepUp != "careful" || p.StepUpCeilingUSD != 8 {
			t.Fatalf("standard = %+v, want stepUp careful ($8)", p)
		}
		if p := c.Profiles["quick"]; p.StepUp != "standard" || p.StepUpCeilingUSD != 4 {
			t.Fatalf("quick = %+v, want stepUp standard ($4)", p)
		}
		if p := c.Profiles["careful"]; p.StepUp != "" || p.StepUpCeilingUSD != 0 {
			t.Fatalf("careful = %+v, want no stepUp", p)
		}
	})
}

func TestModeOf(t *testing.T) {
	for _, tc := range []struct {
		name   string
		class  config.Class
		gateOn bool
		want   string
	}{
		{"live", config.Class{Live: true}, true, ModeLive},
		{"shadow", config.Class{Shadow: true}, true, ModeShadow},
		{"neither, gate on", config.Class{}, true, ModeOff},
		{"live with the gate off", config.Class{Live: true}, false, ModeUnarmed},
		{"neither, gate off", config.Class{}, false, ModeUnarmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ModeOf(tc.class, tc.gateOn); got != tc.want {
				t.Fatalf("ModeOf = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOutcome(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		approve bool
		want    string
	}{
		{ModeLive, false, OutcomeAuto},
		{ModeLive, true, OutcomeAuto},
		{ModeShadow, true, OutcomeShadow},
		{ModeOff, true, OutcomeApproval},
		{ModeOff, false, OutcomeMaintainer},
		{ModeUnarmed, true, OutcomeMaintainer},
		{ModeUnarmed, false, OutcomeMaintainer},
	} {
		if got := Outcome(tc.mode, tc.approve); got != tc.want {
			t.Errorf("Outcome(%s, %t) = %q, want %q", tc.mode, tc.approve, got, tc.want)
		}
	}
}

func TestBuildUnservedRepository(t *testing.T) {
	if _, ok := Build(live(), "someone/else", true); ok {
		t.Fatal("an unserved repository was built")
	}
}

func TestBuildGateOff(t *testing.T) {
	cfg := live()
	cfg.Repositories[0].Classes = map[string]config.Class{"review": {}}
	c, _ := Build(cfg, "Smana/cloud-native-ref", false)
	rv, _ := c.Class("review")
	if rv.Mode != ModeUnarmed || c.ApproveToMerge {
		t.Fatalf("gate off: review %+v, approveToMerge %t: want unarmed and no approval", rv, c.ApproveToMerge)
	}
}

func TestBuildRepositoryAuthority(t *testing.T) {
	cfg := live()
	cfg.PolicyManagement.Stage = config.StageManage
	cfg.Repositories[0].ClassAuthority = config.ClassAuthorityRepository
	cfg.Repositories[0].Classes = map[string]config.Class{"stale": {}}
	cfg.SetClassSource(func(string) (map[string]config.Class, bool) {
		return map[string]config.Class{"from-file": {Description: "from the repository's file"}}, true
	})
	c, _ := Build(cfg, "Smana/cloud-native-ref", false)
	if got := names(c); !slices.Equal(got, []string{"from-file", "review"}) {
		t.Fatalf("offered = %v: want the repository file's classes", got)
	}
}

func TestBuildGenerations(t *testing.T) {
	cfg := live()
	cfg.Generations = config.Generations{Factory: 12, Repos: map[string]config.RepoGenerations{
		"smana/cloud-native-ref": {Repository: 4}}}
	c, _ := Build(cfg, "Smana/cloud-native-ref", false)
	if !reflect.DeepEqual(c.Generations, Generations{Factory: 12, Repository: 4}) {
		t.Fatalf("generations = %+v", c.Generations)
	}
}

// B19, plan PR1: a bound repository's generations are per class; the single mergePolicy is gone (B8).
func TestBuildGenerationsPerClass(t *testing.T) {
	cfg := live()
	cfg.Generations = config.Generations{Factory: 12, Repos: map[string]config.RepoGenerations{
		"smana/cloud-native-ref": {Repository: 4, Classes: map[string]config.ClassGeneration{"dead-links": {Policy: 4, PolicyName: "dead-links"}}}}}
	c, _ := Build(cfg, "Smana/cloud-native-ref", false)
	if c.Generations.MergePolicies["dead-links"] != 4 || len(c.Generations.MergePolicies) != 1 {
		t.Fatalf("generations = %+v", c.Generations)
	}
	b, err := json.Marshal(c.Generations)
	if err != nil || !strings.Contains(string(b), `"mergePolicies":{"dead-links":4}`) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestCatalogueJSON(t *testing.T) {
	c, _ := Build(live(), "Smana/cloud-native-ref", true)
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"ceilingUSD":8`, `"defaultWorkflow":"careful"`, `"escalation":{"outOfBudget":"","notConverged":"standard"}`,
		`"generations":{"factory":0,"repository":0}`, `"notOffered":"no_template"`, `"approveToMerge":true`,
		`"maintainer":true`, `"controlPercent":20`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON lacks %s:\n%s", want, b)
		}
	}
}

func cfgWith(repos ...config.Repository) *config.Config {
	return &config.Config{Repositories: repos}
}

func publicRepo(name string) config.Repository {
	return config.Repository{Name: name}
}

func privateUnacknowledged(name string) config.Repository {
	return config.Repository{Name: name, PrivateCode: &config.PrivateCode{Acknowledged: false}}
}

func privateAcknowledged(name string) config.Repository {
	return config.Repository{Name: name, PrivateCode: &config.PrivateCode{Acknowledged: true}}
}

func TestRepositoriesServed(t *testing.T) {
	got := Repositories(cfgWith(publicRepo("acme/b"), publicRepo("acme/a"), privateUnacknowledged("acme/secret")))
	if !slices.Equal(got, []string{"acme/a", "acme/b"}) {
		t.Fatalf("got %v", got)
	}
	t.Run("acknowledged private included, runtime refused excluded", func(t *testing.T) {
		cfg := cfgWith(publicRepo("acme/c"), privateAcknowledged("acme/acked"), publicRepo("acme/runtime-private"), publicRepo("acme/a"))
		cfg.SetPrivateRefused(func(repo string) bool { return strings.EqualFold(repo, "acme/runtime-private") })
		if got := Repositories(cfg); !slices.Equal(got, []string{"acme/a", "acme/acked", "acme/c"}) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("nil config", func(t *testing.T) {
		if got := Repositories(nil); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestAProfileCarriesItsCeilingAndPath(t *testing.T) {
	cfg := live()
	cfg.Repositories[0].Workflow.TestFirst = false
	cfg.Loops = map[string]config.Loop{"careful": {Scope: config.ScopeScoper}}
	c, ok := Build(cfg, "Smana/cloud-native-ref", true)
	if !ok {
		t.Fatal("not built")
	}
	careful := c.Profiles["careful"]
	if careful.CeilingUSD != 8 || !slices.Equal(careful.Path, []string{"scoper", "implementer", "reviewer", "CI", "merge gate"}) {
		t.Fatalf("careful = %+v", careful)
	}
	quick := c.Profiles["quick"]
	if quick.CeilingUSD != 4 || !slices.Equal(quick.Path, []string{"implementer", "CI", "merge gate"}) {
		t.Fatalf("quick = %+v", quick)
	}
}

// A list-form workflow's path is its resolved stages: the scoper first, the tester on a testFirst repository whose tasks
// are public, then implementer, reviewer and every active custom read role (Maku #698, #704).
func TestProfilePathListFormWithCustomRole(t *testing.T) {
	cfg := live()
	cfg.Roles = map[string]config.RoleDef{"security-reviewer": {Capability: config.CapabilityRead}}
	cfg.HarnessProfiles["thorough"] = config.HarnessProfile{Description: "Tests first, then two reviews", Stages: []config.StageDef{
		{Role: "scoper"},
		{Role: "tester", When: config.TestWhenRepositoryTestFirst},
		{Role: "implementer"},
		{Role: "reviewer"},
		{Role: "security-reviewer"},
	}}
	c, ok := Build(cfg, "Smana/cloud-native-ref", true)
	if !ok {
		t.Fatal("served repository: not built")
	}
	p := c.Profiles["thorough"]
	want := []string{"scoper", "tester", "implementer", "reviewer", "security-reviewer", "CI", "merge gate"}
	if !p.Offered || !slices.Equal(p.Path, want) {
		t.Fatalf("thorough: offered %v path %v, want %v", p.Offered, p.Path, want)
	}
	if !slices.Equal(p.Roles, []string{"implementer", "reviewer"}) {
		t.Fatalf("thorough: roles %v, want the template's", p.Roles)
	}
	cfg.Defaults.DataClass = "internal"
	c, _ = Build(cfg, "Smana/cloud-native-ref", true)
	if got, want := c.Profiles["thorough"].Path, slices.Delete(want, 1, 2); !slices.Equal(got, want) {
		t.Fatalf("thorough, on tasks that are not public: path %v, want %v: no tester runs", got, want)
	}
	if c.Profiles["thorough"].TestFirst {
		t.Fatalf("thorough, on tasks that are not public: TestFirst = true, want false")
	}
}

// Every ceiling the catalogue shows is the one a task gets: the repository's cap beats the workflow's budget.
func TestACatalogueShowsTheCapATaskGets(t *testing.T) {
	cfg := live()
	cfg.Tiers["light"] = config.Tier{TaskUSD: 1}
	standard := cfg.HarnessProfiles["standard"]
	standard.StepUp = "careful"
	cfg.HarnessProfiles["standard"] = standard
	for budget, want := range map[string][3]float64{"": {4, 8, 8}, "light": {1, 1, 1}} { // the workflow, its step, the class
		cfg.Repositories[0].Workflow.Budget = budget
		c, ok := Build(cfg, "Smana/cloud-native-ref", true)
		if !ok {
			t.Fatal("not built")
		}
		p := c.Profiles["standard"]
		if got := [3]float64{p.CeilingUSD, p.StepUpCeilingUSD, c.Classes[0].CeilingUSD}; got != want {
			t.Errorf("workflow.budget %q: ceilings %v, want %v", budget, got, want)
		}
	}
}

// F8: each workflow carries its stages as this repository runs them, one case per setting.
func TestAWorkflowCarriesItsStages(t *testing.T) {
	planner := config.StageDef{Role: "scoper", Split: &config.SplitDef{MaxParts: 4}, Gate: &config.GateDef{When: config.GateWhenPlanFirst}}
	testsFirst := config.StageDef{Role: "tester", When: config.TestWhenRepositoryTestFirst}
	for name, tc := range map[string]struct {
		workflow config.HarnessProfile
		repo     config.RepositoryWorkflow
		internal bool // the factory's tasks are not public
		want     []Stage
	}{
		"an implementer": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Stall: true}}},
			want:     []Stage{{Role: "implementer"}},
		},
		"a plan in up to four parts, which a person approves": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{planner, {Role: "implementer"}}},
			want:     []Stage{{Role: "scoper", MaxParts: 4, Approval: true}, {Role: "implementer"}},
		},
		"a plan that is approved at once": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{planner, {Role: "implementer"}}},
			repo:     config.RepositoryWorkflow{PlanGate: "auto"},
			want:     []Stage{{Role: "scoper", MaxParts: 4}, {Role: "implementer"}},
		},
		"a plan that is never split": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "scoper"}, {Role: "implementer"}}},
			want:     []Stage{{Role: "scoper", Approval: true}, {Role: "implementer"}},
		},
		"tests first, where the repository asks for them": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{testsFirst, {Role: "implementer"}}},
			repo:     config.RepositoryWorkflow{TestFirst: true},
			want:     []Stage{{Role: "tester", When: config.TestWhenRepositoryTestFirst}, {Role: "implementer"}},
		},
		"tests first, where it does not": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{testsFirst, {Role: "implementer"}}},
			want:     []Stage{{Role: "implementer"}},
		},
		"tests first everywhere": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "tester"}, {Role: "implementer"}}},
			want:     []Stage{{Role: "tester"}, {Role: "implementer"}},
		},
		"tests first, on tasks that are not public": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "tester"}, {Role: "implementer"}}},
			internal: true,
			want:     []Stage{{Role: "implementer"}},
		},
		"code search": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Search: true}}},
			want:     []Stage{{Role: "implementer", Search: true}},
		},
		"a judge, with the rounds it has by default": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Judge: config.JudgeEvidence}}},
			want:     []Stage{{Role: "implementer", Judge: "evidence", Rounds: 2}},
		},
		"a judge's model and its rounds": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", Judge: "tier-standard", MaxRounds: 3}}},
			want:     []Stage{{Role: "implementer", Judge: "tier-standard", Rounds: 3}},
		},
		"rounds that no judge starts": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer", MaxRounds: 3}}},
			want:     []Stage{{Role: "implementer"}},
		},
		"rounds of review, and a role of the platform's own": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer"}, {Role: "reviewer", MaxRounds: 2}, {Role: "security-reviewer", MaxRounds: 1}}},
			want:     []Stage{{Role: "implementer"}, {Role: "reviewer", Rounds: 2}, {Role: "security-reviewer", Rounds: 1}},
		},
		"a model and an effort": {
			workflow: config.HarnessProfile{Stages: []config.StageDef{{Role: "implementer"}, {Role: "reviewer"}},
				Models: map[string]config.ModelAlias{"reviewer": "gemini-standard"}, Effort: map[string]config.Effort{"reviewer": "medium"}},
			want: []Stage{{Role: "implementer"}, {Role: "reviewer", Model: "gemini-standard", Effort: "medium"}},
		},
		"a workflow written as a row of loops": {
			workflow: config.HarnessProfile{Template: "pair", Loop: "whole"},
			repo:     config.RepositoryWorkflow{TestFirst: true},
			want: []Stage{{Role: "scoper", MaxParts: 3, Approval: true}, {Role: "tester", When: config.TestWhenRepositoryTestFirst},
				{Role: "implementer", Search: true, Judge: config.DefaultJudge, Rounds: 2}, {Role: "reviewer", Rounds: 2}},
		},
		"a workflow whose stages triage chooses": {workflow: config.HarnessProfile{Description: "No template"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := live()
			if tc.internal {
				cfg.Defaults.DataClass = "internal"
			}
			cfg.Roles = map[string]config.RoleDef{"security-reviewer": {Capability: config.CapabilityRead}}
			cfg.Templates["pair"] = config.Template{Roles: []string{"implementer", "reviewer"}, MaxReviewRounds: 2}
			cfg.Loops = map[string]config.Loop{"whole": {Scope: config.ScopeScoper, Split: &config.SplitPolicy{MaxChildren: 3}, Tests: true, Search: true, StallSteps: new(int32(60))}}
			cfg.HarnessProfiles["mine"] = tc.workflow
			cfg.Repositories[0].Workflow = tc.repo
			c, ok := Build(cfg, "Smana/cloud-native-ref", false)
			if !ok {
				t.Fatal("not built")
			}
			if got := c.Profiles["mine"].Stages; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("stages\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}

// F8: what the catalogue says of the next workflow is what a failed task does here: nothing where step-ups are off, and
// a maintainer's word where the repository asks for one. A terminal workflow with no step-up or escalation never sets StepUpAsks.
func TestTheNextWorkflowIsTheRepositorysOwn(t *testing.T) {
	for mode, want := range map[string]Profile{
		"":     {StepUp: "careful", StepUpCeilingUSD: 8},
		"auto": {StepUp: "careful", StepUpCeilingUSD: 8},
		"ask":  {StepUp: "careful", StepUpCeilingUSD: 8, StepUpAsks: true},
		"off":  {},
	} {
		t.Run("stepUp "+mode, func(t *testing.T) {
			cfg := live()
			cfg.HarnessProfiles["standard"] = config.HarnessProfile{Template: "pair", StepUp: "careful"}
			cfg.Repositories[0].Workflow.StepUp = mode
			c, _ := Build(cfg, "Smana/cloud-native-ref", false)
			p := c.Profiles["standard"]
			if got := (Profile{StepUp: p.StepUp, StepUpCeilingUSD: p.StepUpCeilingUSD, StepUpAsks: p.StepUpAsks}); !reflect.DeepEqual(got, want) {
				t.Errorf("standard steps up as %+v, want %+v", got, want)
			}
			if e := c.Profiles["careful"].Escalation; (e == nil) != (mode == "off") {
				t.Errorf("careful's escalation is %+v", e)
			}
			if got, wantAsks := c.Profiles["careful"].StepUpAsks, mode == "ask"; got != wantAsks {
				t.Errorf("careful StepUpAsks = %v, want %v", got, wantAsks)
			}
			if c.Profiles["quick"].StepUpAsks {
				t.Errorf("quick (terminal workflow) StepUpAsks = true, want false")
			}
		})
	}
}
