// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/runwatch"
)

const good = `
factory: aws-0
factoryLogin: ogenki-agent-factory[bot]
agentsLogin: ogenki-agents[bot]
roomsURL: https://rooms.priv.gcp.ogenki.io
broker: {url: "https://room-broker.agent-system.svc.cluster.local:8443", caFile: /etc/agent-factory/openbao-ca/ca.crt, tokenFile: /var/run/secrets/agents/rooms/token}
github: {appIDFile: /etc/agent-factory-github/app_id, privateKeyFile: /etc/agent-factory-github/private_key, mergerAppIDFile: /etc/agent-factory-merger/app_id, mergerKeyFile: /etc/agent-factory-merger/private_key}
poll: {issues: 60s, tasks: 30s, meter: 30s}
defaults: {dataClass: public, predictedClass: review}
triage: {controlPercent: 10}
tiers:
  light:    {model: agent-default, runTokens: 300000,  taskTokens: 600000,  runMinutes: 20}
  standard: {model: agent-default, runTokens: 1500000, taskTokens: 3000000, runMinutes: 45}
  frontier: {model: agent-default, runTokens: 4000000, taskTokens: 8000000, runMinutes: 90}
templates:
  solo: {roles: [implementer]}
  pair: {roles: [implementer, reviewer], maxReviewRounds: 2}
  investigate: {roles: [triager]}  # R38: proposes a public issue text, never writes
caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5}
budgets: {enforceTask: false, enforcePrincipal: false, factoryDailyUSD: 42.50, humanDailyUSD: 8.50}
api:
  listen: ":8443"
  humanIssuer: https://auth.ogenki.io
  humanJWKS: https://auth.ogenki.io/oauth/v2/keys
  clientIDFiles: [/etc/agent-factory-oidc/rooms-proxy-client-id, /etc/agent-factory-oidc/roomctl-client-id]
runlore:
  listen: ":8080"
  tokenFile: /etc/agent-factory-intake/token
  minConfidence: 0.75
  dailyCap: 5
meter:
  url: http://vmsingle-victoria-metrics-k8s-stack.observability.svc:8428
  query: 'sum by (ar_agent) (gen_ai_client_token_usage_sum{ar_agent=~"system:serviceaccount:agents:run-.+", gen_ai_token_type=~"input|output"})'
  logsURL: http://victoria-logs-victoria-logs-single-server.observability.svc:9428
  throttleQuery: '_time:2m kubernetes.pod_namespace:"agent-gateway" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:"agent-router" | unpack_json | filter log.http.status:429 AND log.reason:RateLimit | stats by (log.x_ar_agent) count() hits'
repositories:
  - name: Smana/cloud-native-ref
    maintainers: [Smana]
    triggerLabel: factory/ready
    classes: {docs-links: {shadow: true}, revert: {shadow: true}, docs: {}, tests: {}, dashboards: {}}
    merge:
      requiredChecks: ["Pre-commit checks 🛃", "Security scanning 🔒", "Kubernetes validation ☸", "Rendered manifest diff 📝", "Check the shell scripts 💻", "Check the documentation links 🔗", "Validate Vector Log Parsing Configuration (vlsingle)", "Validate Vector Log Parsing Configuration (vlcluster)"]
      verifyChecks: ["Pre-commit checks 🛃", "Security scanning 🔒", "Kubernetes validation ☸", "Check the shell scripts 💻", "Check the documentation links 🔗"]
      leakScanCheck: "Security scanning 🔒"
      policyBotLogin: ogenki-merge-gate[bot]
      mergerLogin: ogenki-agent-merger[bot]
      maxPerDay: 10
      fixRuns: 2
      checkReruns: 1
      verifyFor: 30m
      revertWindow: 168h
      breaker: {window: 10, maxReverts: 1}
`

func TestMergeMaxPerDayDefaultsToTheGuardrail(t *testing.T) {
	raw := strings.Replace(good, "      maxPerDay: 10\n", "", 1)
	raw = strings.Replace(raw, "repositories:", "mergeGuardrails: {maxPerDay: 2}\nrepositories:", 1)
	c, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Repositories[0].Merge.PerDay(); got != 2 {
		t.Fatalf("merge.maxPerDay = %d, want the guardrail's 2", got)
	}
}

func TestGoodConfigParses(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Poll.Issues.Seconds() != 60 || c.Tiers["standard"].RunTokens != 1_500_000 || c.Templates["pair"].MaxReviewRounds != 2 {
		t.Fatalf("%+v", c)
	}
	if c.Broker.CAFile != "/etc/agent-factory/openbao-ca/ca.crt" {
		t.Fatalf("broker.caFile = %q", c.Broker.CAFile)
	}
	if c.GitHub.MergerAppIDFile != "/etc/agent-factory-merger/app_id" || c.GitHub.MergerKeyFile != "/etc/agent-factory-merger/private_key" {
		t.Fatalf("github merger pair: %+v", c.GitHub)
	}
	r := c.Repos()[0]
	if !r.IsMaintainer("smana") || r.IsMaintainer("someone") {
		t.Fatal("maintainers match case-insensitively, and only listed logins")
	}
	if c.Caps.MaxPendingMinutes != 30 {
		t.Fatalf("an omitted Pending bound defaults to 30 (P): %d", c.Caps.MaxPendingMinutes)
	}
	if c.Caps.AwaitingHumanWIP != 5 {
		t.Fatalf("awaitingHumanWIP: %d", c.Caps.AwaitingHumanWIP)
	}
	if c.API.Listen != ":8443" || len(c.API.Repositories) != 1 || len(c.API.ClientIDFiles) != 2 ||
		c.API.HumanIssuer != "https://auth.ogenki.io" || c.API.HumanJWKS != "https://auth.ogenki.io/oauth/v2/keys" {
		t.Fatalf("api: %+v", c.API)
	}
	if c.RunLore.Listen != ":8080" || c.RunLore.TokenFile != "/etc/agent-factory-intake/token" ||
		c.RunLore.MinConfidence != 0.75 || c.RunLore.DailyCap != 5 {
		t.Fatalf("runlore: %+v", c.RunLore)
	}
	if len(c.Hash) != 64 {
		t.Fatal("the config hash stamps each task (breaker)")
	}
	// §5.1 and §6.4: the arming gate's own block, and the classes held in shadow (R32).
	if len(r.Merge.RequiredChecks) != 8 || len(r.Merge.VerifyChecks) != 5 ||
		r.Merge.PolicyBotLogin != "ogenki-merge-gate[bot]" || r.Merge.MergerLogin != "ogenki-agent-merger[bot]" ||
		r.Merge.MaxPerDay != 10 || r.Merge.FixRuns != 2 ||
		r.Merge.VerifyFor.Minutes() != 30 || r.Merge.RevertWindow.Hours() != 168 {
		t.Fatalf("merge: %+v", r.Merge)
	}
	if cl := r.Classes["docs-links"]; !cl.Shadow || cl.Live {
		t.Fatalf("docs-links is shadow until task 10.7, not live: %+v", cl)
	}
}

// OD-10: an omitted budgets block still carries the daily ceilings, the principal's unenforced
// (R3). The task cap is enforced unless the config says shadow (owner, 2026-10-07).
func TestBudgetDefaults(t *testing.T) {
	line := "budgets: {enforceTask: false, enforcePrincipal: false, factoryDailyUSD: 42.50, humanDailyUSD: 8.50}\n"
	for name, c := range map[string]struct {
		with    string
		enforce bool
	}{
		"omitted":             {"", true},
		"enforceTask omitted": {"budgets: {enforcePrincipal: false}\n", true},
		"shadow, written":     {line, false},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(good, line, c.with, 1)
			if !strings.Contains(good, line) {
				t.Fatal("the edit did not apply")
			}
			cfg, err := Parse([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if b := cfg.Budgets; b.FactoryDailyUSD != 42.50 || b.HumanDailyUSD != 8.50 || b.EnforceTask != c.enforce || b.EnforcePrincipal {
				t.Fatalf("defaults are $42.50 and $8.50, the principal's unenforced: %+v", b)
			}
		})
	}
}

// OD-6 (b): meter.prices turns every tier's run and task caps into USD, defaulting to their
// token caps in reference tokens; without prices a tier keeps its token caps, as before.
func TestUSDCaps(t *testing.T) {
	prices := "  prices: {agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40}}\n  logsURL:"
	priced := func(s string) string { return strings.Replace(s, "  logsURL:", prices, 1) }
	for name, c := range map[string]struct {
		edit func(string) string
		want map[string][2]float64 // runUSD, taskUSD
	}{
		"no prices: token caps":   {func(s string) string { return s }, map[string][2]float64{"light": {0, 0}, "standard": {0, 0}, "frontier": {0, 0}}},
		"prices: the REF default": {priced, map[string][2]float64{"light": {0.51, 1.02}, "standard": {2.55, 5.10}, "frontier": {6.80, 13.60}}},
		"served-model prices, a query by model": {func(s string) string {
			s = strings.Replace(s, "sum by (ar_agent)", "sum by (ar_agent, gen_ai_request_model, gen_ai_token_type)", 1)
			return strings.Replace(s, "  logsURL:", "  prices: {glm-5.3: {input: 1.40, cacheRead: 0.26, output: 4.40}, claude-opus-5-5: {input: 4, cacheRead: 0.20, cacheWrite: 5, output: 20}}\n  logsURL:", 1)
		}, map[string][2]float64{"light": {0.51, 1.02}, "standard": {2.55, 5.10}, "frontier": {6.80, 13.60}}},
		"an explicit cap wins": {func(s string) string {
			return strings.Replace(priced(s), "runTokens: 4000000,", "runUSD: 10, taskUSD: 20, runTokens: 4000000,", 1)
		}, map[string][2]float64{"light": {0.51, 1.02}, "standard": {2.55, 5.10}, "frontier": {10, 20}}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Parse([]byte(c.edit(good)))
			if err != nil {
				t.Fatal(err)
			}
			for tier, want := range c.want {
				if got := [2]float64{cfg.Tiers[tier].RunUSD, cfg.Tiers[tier].TaskUSD}; got != want {
					t.Errorf("tier %s: runUSD, taskUSD %v, want %v", tier, got, want)
				}
			}
		})
	}
}

func TestLoadReadsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.Repos()[0].Name != "Smana/cloud-native-ref" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatal("a missing file fails startup")
	}
}

// D2: awaitingCIFor left out, or written 0s, bounds the wait at a day; written, it is read.
func TestAwaitingCIForDefaultsToADay(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want time.Duration
	}{
		"omitted": {good, 24 * time.Hour},
		"zero":    {strings.Replace(good, "revertWindow: 168h", "revertWindow: 168h\n      awaitingCIFor: 0s", 1), 24 * time.Hour},
		"set":     {strings.Replace(good, "revertWindow: 168h", "revertWindow: 168h\n      awaitingCIFor: 6h", 1), 6 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			if name != "omitted" && c.raw == good {
				t.Fatal("the edit did not apply")
			}
			cfg, err := Parse([]byte(c.raw))
			if err != nil {
				t.Fatal(err)
			}
			if d := cfg.Repos()[0].Merge.AwaitingCIBound(); d != c.want {
				t.Fatalf("awaitingCIFor = %v, want %v", d, c.want)
			}
		})
	}
}

// The template names are exactly the Task CRD's enum: a config can name no template a Task refuses.
func TestTemplatesAreTheTaskCRDEnum(t *testing.T) {
	raw, err := os.ReadFile("../../../config/crd/maku.ogenki.io_tasks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(raw, &crd); err != nil {
		t.Fatal(err)
	}
	var enum []string
	for _, v := range crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"].Properties["template"].Enum {
		var s string
		if err := json.Unmarshal(v.Raw, &s); err != nil {
			t.Fatal(err)
		}
		enum = append(enum, s)
	}
	if !slices.Equal(enum, templates()) {
		t.Fatalf("CRD %v, config %v", enum, templates())
	}
}

// The rules refuse only what they name: each variant here is a valid config.
func TestGoodVariantsParse(t *testing.T) {
	for name, c := range map[string][2]string{
		"internal data":        {"dataClass: public", "dataClass: internal"},
		"implementer anywhere": {"pair: {roles: [implementer, reviewer]", "pair: {roles: [reviewer, implementer]"},
		// P: an explicit Pending bound, inside 5..480.
		"an explicit pending bound": {"caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5}",
			"caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5, maxPendingMinutes: 20}"},
		// R23: a system caller pairs issuer with JWKS (empty today: none exists).
		"api with a system caller": {"humanJWKS: https://auth.ogenki.io/oauth/v2/keys",
			"humanJWKS: https://auth.ogenki.io/oauth/v2/keys\n  systemIssuer: https://accounts.cluster.local\n  systemJWKS: https://accounts.cluster.local/keys"},
		// D33: a cluster whose issuer is unreachable (kind, k3d) has the apiserver review system tokens.
		"api with a reviewed system caller": {"humanJWKS: https://auth.ogenki.io/oauth/v2/keys",
			"humanJWKS: https://auth.ogenki.io/oauth/v2/keys\n  systemIssuerMode: tokenreview\n  systemPrincipals: {sa: system:broker}"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(good, c[0], c[1], 1)
			if raw == good {
				t.Fatal("the edit did not apply")
			}
			if _, err := Parse([]byte(raw)); err != nil {
				t.Error(err)
			}
		})
	}
}

// #61: omitted is a week, an explicit 0 is no limit, anything else is itself, a negative fails.
func TestEscalatedHours(t *testing.T) {
	caps := "caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5}"
	for name, c := range map[string]struct {
		with string
		want time.Duration
	}{
		"omitted":  {caps, 168 * time.Hour},
		"explicit": {strings.Replace(caps, "5}", "5, escalatedHours: 24}", 1), 24 * time.Hour},
		"zero":     {strings.Replace(caps, "5}", "5, escalatedHours: 0}", 1), 0},
	} {
		cfg, err := Parse([]byte(strings.Replace(good, caps, c.with, 1)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := cfg.EscalatedLimit(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if _, err := Parse([]byte(strings.Replace(good, caps, strings.Replace(caps, "5}", "5, escalatedHours: -1}", 1), 1))); err == nil ||
		!strings.Contains(err.Error(), "caps.escalatedHours") {
		t.Fatalf("a negative limit is refused: %v", err)
	}
}

// Disruption design §4: two automatic resumes per task unless the config says otherwise.
func TestResumeDefault(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Resume.MaxPerTask != 2 {
		t.Fatalf("an omitted resume.maxPerTask is 2: %+v", c.Resume)
	}
}

// Harness roles HR2: the scoper's exploration bounds live in the config, default 25/40, and a
// nudge at or past the limit, below one, or a limit over 200, is refused at start.
func TestScoperBoundsDefaultAndValidate(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Scoper != (Scoper{NudgeAt: 25, MaxToolCalls: 40}) {
		t.Fatalf("an omitted scoper is 25/40: %+v", c.Scoper)
	}
	if c, err = Parse([]byte(good + "scoper: {nudgeAt: 10, maxToolCalls: 200}\n")); err != nil || c.Scoper != (Scoper{NudgeAt: 10, MaxToolCalls: 200}) {
		t.Fatalf("the file's bounds: %+v, %v", c.Scoper, err)
	}
	if c, err = Parse([]byte(good + "scoper: {maxToolCalls: 60}\n")); err != nil || c.Scoper != (Scoper{NudgeAt: 25, MaxToolCalls: 60}) {
		t.Fatalf("an omitted bound is defaulted alone: %+v, %v", c.Scoper, err)
	}
	for name, s := range map[string]Scoper{
		"nudge at the limit": {NudgeAt: 40, MaxToolCalls: 40},
		"nudge past it":      {NudgeAt: 41, MaxToolCalls: 40},
		"limit over 200":     {NudgeAt: 25, MaxToolCalls: 201},
		"nudge zero":         {NudgeAt: 0, MaxToolCalls: 40},
		"negative nudge":     {NudgeAt: -1, MaxToolCalls: 40},
	} {
		v := *c
		v.Scoper = s
		if err := v.Validate(); err == nil || !strings.Contains(err.Error(), "scoper: 1 <= nudgeAt < maxToolCalls <= 200") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Parse([]byte(good + "scoper: {nudgeAt: 50}\n")); err == nil || !strings.Contains(err.Error(), "scoper") {
		t.Fatalf("a nudge past the default limit is refused: %v", err)
	}
	if c.Scoper.PlanTierOr() != "light" {
		t.Fatalf("unset planTier = %q, want light", c.Scoper.PlanTierOr())
	}
	for _, tier := range []string{"light", "standard", "frontier"} {
		if c, err = Parse([]byte(good + "scoper: {planTier: " + tier + "}\n")); err != nil || c.Scoper.PlanTier != tier || c.Scoper.PlanTierOr() != tier {
			t.Fatalf("planTier %s: %+v, %v", tier, c.Scoper, err)
		}
	}
	if _, err := Parse([]byte(good + "scoper: {planTier: huge}\n")); err == nil || !strings.Contains(err.Error(), "scoper.planTier") {
		t.Fatalf("unknown planTier refused: %v", err)
	}
}

// v2 suspend: runs are never made suspendable unless the file says so.
func TestSandboxSuspendIsOff(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil || c.Sandbox.Suspend.Enabled {
		t.Fatalf("off by default: %+v, %v", c.Sandbox, err)
	}
	if c, err = Parse([]byte(good + "sandbox:\n  suspend:\n    enabled: true\n")); err != nil || !c.Sandbox.Suspend.Enabled {
		t.Fatalf("%+v, %v", c.Sandbox, err)
	}
	if _, err = Parse([]byte(good + "sandbox:\n  suspend:\n    after: 5m\n")); err == nil {
		t.Fatal("the idle threshold is the broker's, so the factory refuses it")
	}
}

// A bad config fails its rollout (§4): unknown keys, caps above the platform's, gaps. Each
// case names the error its own rule reports, so no rule hides behind another that fires on
// the same edit (review I2: a rule deleted must fail a test).
func TestBadConfigsFail(t *testing.T) {
	for name, c := range map[string]struct{ from, to, err string }{
		"no factory name":                {"factory: aws-0\n", "", "factory is required: the name repositories' .github/maku.yaml give this factory (v2 D7)"},
		"a factory name not a DNS label": {"factory: aws-0", "factory: AWS_0", `factory "AWS_0" is not a DNS label`},
		"unknown key":                    {"triggerLabel: factory/ready", "triggerLabel: factory/ready\n    trigerLabel: x", `unknown field "trigerLabel"`},
		"run tokens > ceiling":           {"runTokens: 4000000", "runTokens: 6000000", "tier frontier: runTokens must be 1..5000000"},
		"run tokens below one":           {"runTokens: 300000,", "runTokens: 0,", "tier light: runTokens must be 1..5000000"},
		"task below run tokens":          {"taskTokens: 600000,", "taskTokens: 200000,", "tier light: taskTokens below runTokens"},
		"text above the XRD":             {"maxTextBytes: 14336", "maxTextBytes: 32768", "caps.maxTextBytes must be 1..14336"},
		"text below one byte":            {"maxTextBytes: 14336", "maxTextBytes: 0", "caps.maxTextBytes must be 1..14336"},
		// P: the Pending bound is 5..480 minutes; an omitted one defaults to 30.
		"pending minutes below five": {"maxTextBytes: 14336", "maxTextBytes: 14336, maxPendingMinutes: 4", "caps.maxPendingMinutes must be 5..480"},
		"pending minutes above 480":  {"maxTextBytes: 14336", "maxTextBytes: 14336, maxPendingMinutes: 481", "caps.maxPendingMinutes must be 5..480"},
		"resumes above five":         {"budgets: {enforceTask", "resume: {maxPerTask: 6}\nbudgets: {enforceTask", "resume.maxPerTask must be 1..5"},
		"negative resumes":           {"budgets: {enforceTask", "resume: {maxPerTask: -1}\nbudgets: {enforceTask", "resume.maxPerTask must be 1..5"},
		"unknown role":               {"roles: [implementer]}", "roles: [implementor]}", `template solo: unknown role "implementor"`},
		"missing tier":               {"  light:    {model: agent-default, runTokens: 300000,  taskTokens: 600000,  runMinutes: 20}\n", "", "tier light is missing"},
		"a fourth tier": {"tiers:\n", "tiers:\n  huge: {model: agent-default, runTokens: 1, taskTokens: 1, runMinutes: 1}\n",
			"tiers are exactly light, standard and frontier"},
		"minutes above 480":    {"runMinutes: 90", "runMinutes: 600", "tier frontier: runMinutes must be 1..480"},
		"minutes below one":    {"runMinutes: 90", "runMinutes: 0", "tier frontier: runMinutes must be 1..480"},
		"no maintainer":        {"maintainers: [Smana]", "maintainers: []", "maintainers is empty"},
		"a bot maintainer":     {"maintainers: [Smana]", `maintainers: [Smana, "renovate[bot]"]`, `maintainer "renovate[bot]" is an App`},
		"the factory App":      {"maintainers: [Smana]", `maintainers: ["Ogenki-Agent-Factory[BOT]"]`, `maintainer "Ogenki-Agent-Factory[BOT]" is an App`},
		"the agents App, bare": {"maintainers: [Smana]", "maintainers: [ogenki-agents]", `maintainer "ogenki-agents" is an App`},
		"bad duration":         {"issues: 60s", "issues: 60", "a duration is a string"},
		"unknown model":        {"model: agent-default, runTokens: 1500000", "model: gpt-5, runTokens: 1500000", `tier standard: model "gpt-5" is not a C5 logical name`},
		// Ruling SI: the reconciler creates Tasks from these names, and the Task CRD's enum refuses others.
		"a template off the CRD enum": {"  solo: {roles: [implementer]}\n", "  solo: {roles: [implementer]}\n  duo: {roles: [implementer]}\n",
			"template duo is not one of solo, pair, investigate"},
		"template without roles": {"solo: {roles: [implementer]}", "solo: {roles: []}", "template solo has no roles"},
		// R38 (owner default): only a lone triager may go without an implementer.
		"a reviewer without an implementer": {"investigate: {roles: [triager]}", "investigate: {roles: [reviewer]}",
			"template investigate: only an implementer writes"},
		"a triager with a reviewer": {"investigate: {roles: [triager]}", "investigate: {roles: [triager, reviewer]}",
			"template investigate: only an implementer writes"},
		"unknown data class": {"dataClass: public", "dataClass: secret", "defaults.dataClass is public or internal"},
		"no predicted class": {", predictedClass: review}", "}", "defaults.predictedClass is required"},
		// §5.2: C7's endpoint and the OD-14 share are required.
		"control percent above 100":  {"controlPercent: 10", "controlPercent: 101", "triage.controlPercent must be 0..100"},
		"control percent negative":   {"controlPercent: 10", "controlPercent: -1", "triage.controlPercent must be 0..100"},
		"review declared as a class": {"classes: {docs-links:", "classes: {review: {live: true}, docs-links:", "class review: review is not a policy"},
		// R32: a class is decided live or held in shadow, never both.
		"live and shadow": {"docs-links: {shadow: true}", "docs-links: {live: true, shadow: true}", "class docs-links: live and shadow never together"},
		// §5.1's arming and §6.4's rollback: the merge block is the gate's own config.
		"merge without required checks": {"requiredChecks: [\"Pre-commit checks 🛃\", \"Security scanning 🔒\", \"Kubernetes validation ☸\", \"Rendered manifest diff 📝\", \"Check the shell scripts 💻\", \"Check the documentation links 🔗\", \"Validate Vector Log Parsing Configuration (vlsingle)\", \"Validate Vector Log Parsing Configuration (vlcluster)\"]",
			"requiredChecks: []", "merge.requiredChecks is empty"},
		"merge without verify checks": {"verifyChecks: [\"Pre-commit checks 🛃\", \"Security scanning 🔒\", \"Kubernetes validation ☸\", \"Check the shell scripts 💻\", \"Check the documentation links 🔗\"]",
			"verifyChecks: []", "merge.verifyChecks is empty"},
		// R42 (review G6): the secret scan cannot be dropped from either list silently.
		"leak scan not required":     {"leakScanCheck: \"Security scanning 🔒\"", "leakScanCheck: \"Trivy\"", "merge.leakScanCheck"},
		"no leak scan":               {"      leakScanCheck: \"Security scanning 🔒\"\n", "", "merge.leakScanCheck"},
		"policy bot not a bot":       {"policyBotLogin: ogenki-merge-gate[bot]", "policyBotLogin: ogenki-merge-gate", "merge.policyBotLogin"},
		"merger not a bot":           {"mergerLogin: ogenki-agent-merger[bot]", "mergerLogin: ogenki-agent-merger", "merge.mergerLogin"},
		"negative auto merges":       {"maxPerDay: 10", "maxPerDay: -1", "merge.maxPerDay must be 0 or more"},
		"negative fix runs":          {"fixRuns: 2", "fixRuns: -1", "merge.fixRuns must be 0 or more"},
		"negative check reruns":      {"checkReruns: 1", "checkReruns: -1", "merge.checkReruns must be 0 or more"},
		"verify for not positive":    {"verifyFor: 30m", "verifyFor: 0s", "merge.verifyFor must be positive"},
		"revert window not positive": {"revertWindow: 168h", "revertWindow: 0s", "merge.revertWindow must be positive"},
		"follow-ups over the window": {"breaker: {window: 10, maxReverts: 1}", "breaker: {window: 10, maxReverts: 1, maxFollowUps: 11}", "merge.breaker needs 0 ≤ maxFollowUps ≤ window (MC8)"},
		"follow-ups negative":        {"breaker: {window: 10, maxReverts: 1}", "breaker: {window: 10, maxReverts: 1, maxFollowUps: -1}", "merge.breaker needs 0 ≤ maxFollowUps ≤ window (MC8)"},
		"await ci bound negative":    {"revertWindow: 168h", "revertWindow: 168h\n      awaitingCIFor: -1m", "merge.awaitingCIFor must be 0 (the default) or positive"},
		// R41 (review G5): the breaker's window must be able to trip: 1 ≤ maxReverts ≤ window.
		"breaker never trips":       {"maxReverts: 1}", "maxReverts: 0}", "merge.breaker needs 1 ≤ maxReverts ≤ window"},
		"breaker window 0":          {"breaker: {window: 10", "breaker: {window: 0", "merge.breaker needs 1 ≤ maxReverts ≤ window"},
		"no active tasks":           {"activeTasks: 3", "activeTasks: 0", "caps must be positive"},
		"no concurrent runs":        {"concurrentRuns: 4", "concurrentRuns: 0", "caps must be positive"},
		"no tasks per day":          {"tasksPerDay: 20", "tasksPerDay: 0", "caps must be positive"},
		"no awaiting human wip":     {"awaitingHumanWIP: 5", "awaitingHumanWIP: 0", "caps.awaitingHumanWIP must be positive"},
		"negative factory daily":    {"factoryDailyUSD: 42.50", "factoryDailyUSD: -1", "budgets.factoryDailyUSD must be a positive amount"},
		"negative human daily":      {"humanDailyUSD: 8.50", "humanDailyUSD: -1", "budgets.humanDailyUSD must be a positive amount"},
		"a day under a micro-USD":   {"humanDailyUSD: 8.50", "humanDailyUSD: 0.0000001", "budgets.humanDailyUSD must be a positive amount"},
		"issues poll not positive":  {"issues: 60s", "issues: 0s", "poll.issues must be positive"},
		"tasks poll negative":       {"tasks: 30s", "tasks: -1s", "poll.tasks must be positive"},
		"meter poll not positive":   {"meter: 30s", "meter: 0s", "poll.meter must be positive"},
		"repository not owner/name": {"name: Smana/cloud-native-ref", "name: ../x", `repository "../x" is not owner/name`},
		"repository with a path":    {"name: Smana/cloud-native-ref", "name: Smana/cloud-native-ref/x", "is not owner/name"},
		// Ruling SC: the broker's :8443 is TLS, verified against the mounted CA.
		"broker not https":       {`url: "https://room-broker`, `url: "http://room-broker`, "must be an https:// URL"},
		"broker without host":    {`"https://room-broker.agent-system.svc.cluster.local:8443"`, `"https://"`, `broker.url "https://" must be an https:// URL`},
		"no broker URL":          {`"https://room-broker.agent-system.svc.cluster.local:8443"`, `""`, "broker.url is required"},
		"broker without a CA":    {"caFile: /etc/agent-factory/openbao-ca/ca.crt, ", "", "broker.caFile is required"},
		"broker without a token": {", tokenFile: /var/run/secrets/agents/rooms/token", "", "broker.tokenFile is required"},
		"no trigger label":       {"triggerLabel: factory/ready", `triggerLabel: ""`, "triggerLabel is required"},
		"no factory login":       {"factoryLogin: ogenki-agent-factory[bot]", "factoryLogin: ''", "factoryLogin is required"},
		"no agents login":        {"agentsLogin: ogenki-agents[bot]", "agentsLogin: ''", "agentsLogin is required"},
		"no rooms URL":           {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: ''", "roomsURL is required"},
		// Narration posts it on public issues as the watch link: the tailnet UI over TLS, nothing else.
		"rooms URL not https":       {"roomsURL: https://rooms", "roomsURL: http://rooms", "roomsURL must be https://<host>"},
		"rooms URL without host":    {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: https://", "roomsURL must be https://<host>"},
		"rooms URL with userinfo":   {"roomsURL: https://rooms", "roomsURL: https://u:p@rooms", "roomsURL must be https://<host>"},
		"rooms URL with a query":    {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: https://rooms.priv.gcp.ogenki.io/?x=1", "roomsURL must be https://<host>"},
		"rooms URL with a path":     {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: https://rooms.priv.gcp.ogenki.io/r", "roomsURL must be https://<host>"},
		"rooms URL with markdown":   {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: 'https://rooms.priv.gcp.ogenki.io)'", "roomsURL must be https://<host>"},
		"rooms URL with a fragment": {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: 'https://rooms.priv.gcp.ogenki.io#x'", "roomsURL must be https://<host>"},
		"rooms URL with a tag":      {"roomsURL: https://rooms.priv.gcp.ogenki.io", "roomsURL: 'https://ro<img>ms'", "roomsURL must be https://<host>"},
		"no app id file":            {"appIDFile: /etc/agent-factory-github/app_id", "appIDFile: ''", "github.appIDFile is required"},
		"no private key file":       {"privateKeyFile: /etc/agent-factory-github/private_key", "privateKeyFile: ''", "github.privateKeyFile is required"},
		// R16: the merger App's key is both files or neither, and a live or shadow class reaches
		// for it: such a config without the pair fails its rollout.
		"a shadow class without the merger key": {", mergerAppIDFile: /etc/agent-factory-merger/app_id, mergerKeyFile: /etc/agent-factory-merger/private_key",
			"", "github.mergerAppIDFile: required by a live or shadow class"},
		"half a merger key pair": {"mergerAppIDFile: /etc/agent-factory-merger/app_id, mergerKeyFile: /etc/agent-factory-merger/private_key",
			"mergerAppIDFile: /etc/agent-factory-merger/app_id", "github.mergerAppIDFile and github.mergerKeyFile are both set or both empty"},
		"no meter URL": {"url: http://vmsingle-victoria-metrics-k8s-stack.observability.svc:8428", "url: ''", "meter.url is required"},
		"no meter query": {`query: 'sum by (ar_agent) (gen_ai_client_token_usage_sum{ar_agent=~"system:serviceaccount:agents:run-.+", gen_ai_token_type=~"input|output"})'`,
			"query: ''", "meter.query is required"},
		// R13: the 429 lookup needs its endpoint and its query.
		"no meter logs URL": {"logsURL: http://victoria-logs-victoria-logs-single-server.observability.svc:9428", "logsURL: ''", "meter.logsURL is required"},
		"no meter throttle query": {`throttleQuery: '_time:2m kubernetes.pod_namespace:"agent-gateway" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:"agent-router" | unpack_json | filter log.http.status:429 AND log.reason:RateLimit | stats by (log.x_ar_agent) count() hits'`,
			"throttleQuery: ''", "meter.throttleQuery is required"},
		// §4: what the run-request API binds, admits and authenticates against.
		// S-1, D6: TLS on the run-request API is the whole pair or nothing.
		"api tls without its key": {`  listen: ":8443"` + "\n", `  listen: ":8443"` + "\n  tls: {certFile: /etc/agent-factory-api-tls/tls.crt}\n",
			"api.tls needs certFile and keyFile both"},
		"api tls without its cert": {`  listen: ":8443"` + "\n", `  listen: ":8443"` + "\n  tls: {keyFile: /etc/agent-factory-api-tls/tls.key}\n",
			"api.tls needs certFile and keyFile both"},
		"an empty api tls": {`  listen: ":8443"` + "\n", `  listen: ":8443"` + "\n  tls: {}\n", "api.tls needs certFile and keyFile both"},
		"no api listen":    {`listen: ":8443"`, `listen: ''`, "api.listen is required"},
		"no api issuer":    {"humanIssuer: https://auth.ogenki.io", "humanIssuer: ''", "api.humanIssuer is required"},
		"no api jwks, an http issuer": {"humanIssuer: https://auth.ogenki.io\n  humanJWKS: https://auth.ogenki.io/oauth/v2/keys",
			"humanIssuer: http://auth.ogenki.io\n  humanJWKS: ''", "api.humanJWKS is required unless api.humanIssuer is https://"},
		"api without client ids":  {"clientIDFiles: [/etc/agent-factory-oidc/rooms-proxy-client-id, /etc/agent-factory-oidc/roomctl-client-id]", "clientIDFiles: []", "api.clientIDFiles is empty"},
		"api system issuer alone": {"humanIssuer: https://auth.ogenki.io", "humanIssuer: https://auth.ogenki.io\n  systemIssuer: https://accounts.example", "api.systemIssuer and api.systemJWKS are both set or both empty"},
		"api reviewed system tokens with an issuer": {"humanIssuer: https://auth.ogenki.io", "humanIssuer: https://auth.ogenki.io\n  systemIssuerMode: tokenreview\n  systemIssuer: https://accounts.example\n  systemJWKS: https://accounts.example/keys",
			"api.systemIssuerMode tokenreview takes no api.systemIssuer or api.systemJWKS"},
		"api reviewed system tokens map nobody": {"humanIssuer: https://auth.ogenki.io", "humanIssuer: https://auth.ogenki.io\n  systemIssuerMode: tokenreview",
			"api.systemIssuerMode tokenreview needs api.systemPrincipals"},
		"api unknown system issuer mode": {"humanIssuer: https://auth.ogenki.io", "humanIssuer: https://auth.ogenki.io\n  systemIssuerMode: oidc", `api.systemIssuerMode "oidc" is jwks or tokenreview`},
		// FA-8 §1: every replica serves the RunLore intake, so its block is as required as api's.
		"no runlore listen":       {`listen: ":8080"`, `listen: ''`, "runlore.listen is required"},
		"no runlore token file":   {"tokenFile: /etc/agent-factory-intake/token", "tokenFile: ''", "runlore.tokenFile is required"},
		"runlore confidence high": {"minConfidence: 0.75", "minConfidence: 1.25", "runlore.minConfidence must be in (0, 1]"},
		"runlore confidence zero": {"minConfidence: 0.75", "minConfidence: 0", "runlore.minConfidence must be in (0, 1]"},
		"runlore cap negative":    {"dailyCap: 5", "dailyCap: -1", "runlore.dailyCap must be 0 or more"},
		// §1 schedules: the name keys the task, the cron must fire, the class must be an oracle policy.
		"schedule name twice":       {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 * * 1\", text: fix links}, {name: a, cron: \"0 7 * * 1\", text: renovate}]\n", `schedule name "a" is used twice`},
		"schedule name uppercase":   {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: Link-Rot, cron: \"0 6 * * 1\", text: fix}]\n", `must match ^[a-z0-9-]{1,40}$`},
		"schedule cron unparsable":  {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 oops\", text: fix}]\n", `schedule a: cron "0 6 oops" does not parse`},
		"schedule class undeclared": {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 * * 1\", class: ops, text: fix}]\n", `schedule a: class "ops" is not a declared policy`},
		"schedule text empty":       {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 * * 1\", text: \"\"}]\n", "schedule a: text must be 1..14336 bytes"},
		"schedule probe unknown":    {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 * * 1\", text: fix, probe: dependabot-red}]\n", `schedule a: probe "dependabot-red" is not renovate-red`},
		// A run cap in USD: priced, or the rollout fails (never an unpriced model metered at $0).
		"runUSD without a price": {"runTokens: 1500000,", "runUSD: 2.55, runTokens: 1500000,", "tier standard: runUSD and taskUSD need meter.prices.agent-default"},
		"negative taskUSD":       {"runTokens: 1500000,", "taskUSD: -1, runTokens: 1500000,", "tier standard: taskUSD must be a positive amount"},
		"taskUSD below runUSD":   {"runTokens: 1500000,", "runUSD: 3, taskUSD: 2, runTokens: 1500000,", "tier standard: taskUSD below runUSD"},
		"negative runUSD":        {"runTokens: 1500000,", "runUSD: -1, runTokens: 1500000,", "tier standard: runUSD must be a positive amount"},
		"a tier's model unpriced": {"  logsURL:", "  prices: {tier-light: {input: 1.40, cacheRead: 0.26, output: 4.40}}\n  logsURL:",
			"tier light: runUSD and taskUSD need meter.prices.agent-default"},
		"a price key that names no model": {"  logsURL:", "  prices: {agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40}, 'GLM 5': {input: 1, cacheRead: 1, output: 1}}\n  logsURL:",
			`meter.prices: "GLM 5" is not a model name`},
		// A served model's price is read only from a query grouped by the model that served it.
		"a served model's price, a query not by model": {"  logsURL:", "  prices: {agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40}, glm-5.3: {input: 1, cacheRead: 1, output: 1}}\n  logsURL:",
			`meter.prices.glm-5.3: a served model's price needs meter.query grouped by gen_ai_request_model`},
		"a price without its cache-read rate": {"  logsURL:", "  prices: {agent-default: {input: 1.40, output: 4.40}}\n  logsURL:",
			"meter.prices.agent-default: input, cacheRead and output must be positive"},
		"an unknown price field":      {"  logsURL:", "  prices: {agent-default: {input: 1.40, cached: 0.26, output: 4.40}}\n  logsURL:", `unknown field "cached"`},
		"schedule data class unknown": {"      breaker: {window: 10, maxReverts: 1}\n", "      breaker: {window: 10, maxReverts: 1}\n    schedules: [{name: a, cron: \"0 6 * * 1\", text: fix, dataClass: secret}]\n", `schedule a: dataClass "secret" is public or internal`},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(good, c.from, c.to, 1)
			if raw == good {
				t.Fatal("the edit did not apply")
			}
			_, err := Parse([]byte(raw))
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("err = %v, want one naming %q", err, c.err)
			}
		})
	}
}

// §1: schedules start tasks from config. The block parses, and a trusted entry carries its
// workflow, data class and probe.
func TestSchedules(t *testing.T) {
	raw := good + `    schedules:
      - {name: link-rot, cron: "0 6 * * 1", text: Fix broken external links.}
      - {name: renovate-red, cron: "0 6 * * 1", workflow: careful, text: Fix red Renovate PRs., dataClass: internal, probe: renovate-red}
`
	c, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	scheds := c.Repos()[0].Schedules
	if len(scheds) != 2 {
		t.Fatalf("%+v", scheds)
	}
	s := scheds[1]
	if s.Name != "renovate-red" || s.Cron != "0 6 * * 1" || s.Workflow != "careful" || s.DataClass != "internal" || s.Probe != "renovate-red" {
		t.Fatalf("%+v", s)
	}
	if scheds[0].DataClass != "" || scheds[0].Probe != "" {
		t.Fatalf("an omitted dataClass falls back to the default at use; an omitted probe is none: %+v", scheds[0])
	}
}

// R16: the merger pair binds to live or shadow classes only: an all-prediction config needs
// no merger key, but dropping one half of a configured pair is refused by the pair rule.
func TestMergerPairFollowsClasses(t *testing.T) {
	raw := strings.Replace(good, ", mergerAppIDFile: /etc/agent-factory-merger/app_id, mergerKeyFile: /etc/agent-factory-merger/private_key", "", 1)
	raw = strings.Replace(raw, "classes: {docs-links: {shadow: true}, revert: {shadow: true},", "classes: {docs-links: {}, revert: {},", 1)
	if raw == good {
		t.Fatal("the edits did not apply")
	}
	if _, err := Parse([]byte(raw)); err != nil {
		t.Fatalf("no live or shadow class, no pair: %v", err)
	}
	if _, err := Parse([]byte(strings.Replace(raw, "classes: {docs-links: {},", "classes: {docs-links: {live: true},", 1))); err == nil {
		t.Fatal("a live class without the pair is refused")
	}
}

// R46: task spans go to the trace collector's platform port, host:port; no block, no tracing.
func TestTracingEndpoint(t *testing.T) {
	c, err := Parse([]byte(good + "tracing: {otlpEndpoint: agent-traces-collector.observability.svc.cluster.local:4317}\n"))
	if err != nil || c.Tracing.OTLPEndpoint != "agent-traces-collector.observability.svc.cluster.local:4317" {
		t.Fatalf("%v %+v", err, c)
	}
	for _, bad := range []string{`"http://collector:4317"`, "collector", "collector:", ":4317", "-collector:4317", "Collector:4317", "collector:123456"} {
		if _, err := Parse([]byte(good + "tracing: {otlpEndpoint: " + bad + "}\n")); err == nil {
			t.Errorf("%s is not host:port", bad)
		}
	}
	if c, err := Parse([]byte(good)); err != nil || c.Tracing.OTLPEndpoint != "" {
		t.Fatal("no tracing block: tracing off")
	}
}

// Deployment facts come from the file; an omitted key keeps the platform's value, so a file
// that predates the keys loads unchanged and hashes as before.
func TestDeploymentFactsDefaultAndOverride(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.API.Groups.Admin != "agents-admin" || c.API.Groups.Member != "agents-member" {
		t.Fatalf("omitted api.groups default to the platform's: %+v", c.API.Groups)
	}
	raw := strings.Replace(good, "api:", "api:\n  groups: {admin: ops-admin, member: ops-member}", 1)
	raw += "    schedules:\n      - {name: renovate-red, cron: \"0 6 * * 1\", text: Fix red PRs., probe: renovate-red}\n" +
		"      - {name: other, cron: \"0 6 * * 1\", text: Fix, probe: renovate-red, probeAuthor: \"mend[bot]\"}\n"
	if raw == good {
		t.Fatal("the edit did not apply")
	}
	o, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if o.API.Groups.Admin != "ops-admin" || o.API.Groups.Member != "ops-member" {
		t.Fatalf("api.groups: %+v", o.API.Groups)
	}
	if s := o.Repos()[0].Schedules; s[0].ProbeAuthor != "renovate[bot]" || s[1].ProbeAuthor != "mend[bot]" {
		t.Fatalf("probeAuthor defaults to renovate[bot]: %+v", s)
	}
}

func TestValidateNamesAMissingDeploymentFact(t *testing.T) {
	for name, edit := range map[string]struct {
		f   func(*Config)
		err string
	}{
		"member group": {func(c *Config) { c.API.Groups.Member = "" }, "api.groups.member is required"},
		"admin group":  {func(c *Config) { c.API.Groups.Admin = "" }, "api.groups.admin is required"},
		"probe author": {func(c *Config) { c.Repositories[0].Schedules[0].ProbeAuthor = "" }, "schedule a: probeAuthor is required"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(good + "    schedules:\n      - {name: a, cron: \"0 6 * * 1\", text: Fix, probe: renovate-red}\n"))
			if err != nil {
				t.Fatal(err)
			}
			edit.f(c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), edit.err) {
				t.Errorf("err = %v, want one naming %q", err, edit.err)
			}
		})
	}
}

// A reviewer's model is chosen per template, apart from the tiers (default: the other tier's).
func TestAReviewerModelParses(t *testing.T) {
	c, err := Parse([]byte(strings.Replace(good, "maxReviewRounds: 2}\n  investigate", "maxReviewRounds: 2, reviewerModel: tier-frontier}\n  investigate", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Templates["pair"].ReviewerModel != "tier-frontier" || c.Templates["solo"].ReviewerModel != "" {
		t.Fatalf("%+v", c.Templates)
	}
}

func TestRunsKind(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Runs.Kind != runwatch.DefaultKind {
		t.Fatalf("no runs block: %+v", c.Runs)
	}
	c, err = Parse([]byte(good + "runs:\n  group: maku.ogenki.io\n  namePrefix: run-\n"))
	if err != nil || c.Runs.Group != "maku.ogenki.io" || c.Runs.Namespace != "agents" {
		t.Fatalf("runs %+v err %v", c.Runs, err)
	}
	if _, err := Parse([]byte(good + "runs:\n  group: nodot\n")); err == nil {
		t.Fatal("want an error for a group without a dot")
	}
}

// MC8: maxFollowUps parses; absent it counts none.
func TestMaxFollowUpsParses(t *testing.T) {
	c, err := Parse([]byte(strings.Replace(good, "breaker: {window: 10, maxReverts: 1}", "breaker: {window: 10, maxReverts: 1, maxFollowUps: 1}", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RepositoryFor("Smana/cloud-native-ref").Merge.Breaker.MaxFollowUps; got != 1 {
		t.Fatalf("maxFollowUps = %d", got)
	}
	if c, err = Parse([]byte(good)); err != nil || c.RepositoryFor("Smana/cloud-native-ref").Merge.Breaker.MaxFollowUps != 0 {
		t.Fatalf("absent: %v", err)
	}
}

// AM7: recoverAfter parses; it must be 0 (off) or below the window, where the window rule alone
// would lift the pause first.
func TestRecoverAfterIsBelowTheWindow(t *testing.T) {
	with := func(b string) string {
		return strings.Replace(good, "breaker: {window: 10, maxReverts: 1}", b, 1)
	}
	c, err := Parse([]byte(with("breaker: {window: 10, maxReverts: 1, recoverAfter: 3}")))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RepositoryFor("Smana/cloud-native-ref").Merge.Breaker.RecoverAfter; got != 3 {
		t.Fatalf("recoverAfter = %d", got)
	}
	if c, err = Parse([]byte(good)); err != nil || c.RepositoryFor("Smana/cloud-native-ref").Merge.Breaker.RecoverAfter != 0 {
		t.Fatalf("absent: %v", err)
	}
	for _, b := range []string{"breaker: {window: 10, maxReverts: 1, recoverAfter: -1}",
		"breaker: {window: 10, maxReverts: 1, recoverAfter: 10}", "breaker: {window: 10, maxReverts: 1, recoverAfter: 11}"} {
		if _, err := Parse([]byte(with(b))); err == nil || !strings.Contains(err.Error(), "recoverAfter") {
			t.Errorf("%s: want a recoverAfter error, got %v", b, err)
		}
	}
}

// R14: a config with no runlore block parses, the intake is off, and RunLoreRepository still
// answers the primary repository.
func TestRunLoreBlockIsOptional(t *testing.T) {
	block := "runlore:\n  listen: \":8080\"\n  tokenFile: /etc/agent-factory-intake/token\n  minConfidence: 0.75\n  dailyCap: 5\n"
	if !strings.Contains(good, block) {
		t.Fatal("the fixture's runlore block moved")
	}
	c, err := Parse([]byte(strings.Replace(good, block, "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if c.RunLore.Listen != "" || c.RunLoreRepository() != c.Primary() {
		t.Fatalf("%+v %s", c.RunLore, c.RunLoreRepository())
	}
}

// v0.31.0 serves the maku_ names only, so the one-release switch is gone, and strict decode refuses it.
func TestParseRefusesTheMetricsSwitch(t *testing.T) {
	for _, raw := range []string{good + "metrics:\n  makuNames: true\n", good + "metrics:\n  makuNames: false\n"} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("parsed %q", raw)
		}
	}
}

// CD22: revision preference is a switch of its own, off unless the file sets it, and a misspelling
// fails its rollout like any other key.
func TestPreferRevisionsIsOffByDefault(t *testing.T) {
	caps := "caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 20, maxTextBytes: 14336, awaitingHumanWIP: 5}"
	c, err := Parse([]byte(good))
	if err != nil || c.Caps.PreferRevisions {
		t.Fatalf("off by default: %+v %v", c.Caps, err)
	}
	c, err = Parse([]byte(strings.Replace(good, caps, strings.Replace(caps, "5}", "5, preferRevisions: true}", 1), 1)))
	if err != nil || !c.Caps.PreferRevisions {
		t.Fatalf("set: %+v %v", c.Caps, err)
	}
	if _, err = Parse([]byte(strings.Replace(good, caps, strings.Replace(caps, "5}", "5, preferRevision: true}", 1), 1))); err == nil {
		t.Fatal("a misspelled switch must fail the rollout (§4)")
	}
}

// CD23, #279: an ended task's dollars settle unless the file says facts.finalSpend: false, and a
// misspelling fails its rollout like any other key.
func TestFinalSpendIsOnByDefault(t *testing.T) {
	for file, want := range map[string]bool{"": true, "facts: {}\n": true, "facts: {finalSpend: true}\n": true, "facts: {finalSpend: false}\n": false} {
		c, err := Parse([]byte(good + file))
		if err != nil || c.Facts.FinalSpend == nil || *c.Facts.FinalSpend != want {
			t.Fatalf("%q: %+v %v, want %t", file, c, err, want)
		}
	}
	if _, err := Parse([]byte(good + "facts: {finalSpend: true}\nfinalSpend: true\n")); err == nil {
		t.Fatal("a switch outside facts must fail the rollout (§4)")
	}
}

// S-1, D6: api.tls is optional; set, it carries the pair the API serves.
func TestAPITLSIsOptional(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil || c.API.TLS != nil {
		t.Fatalf("absent: %+v %v", c.API.TLS, err)
	}
	raw := strings.Replace(good, `  listen: ":8443"`+"\n",
		`  listen: ":8443"`+"\n  tls: {certFile: /etc/agent-factory-api-tls/tls.crt, keyFile: /etc/agent-factory-api-tls/tls.key}\n", 1)
	c, err = Parse([]byte(raw))
	if err != nil || c.API.TLS == nil || c.API.TLS.CertFile != "/etc/agent-factory-api-tls/tls.crt" ||
		c.API.TLS.KeyFile != "/etc/agent-factory-api-tls/tls.key" {
		t.Fatalf("set: %+v %v", c.API.TLS, err)
	}
}

// CD12: the revision brief's CI and review evidence is a switch of its own, off unless the file
// sets brief.ciEvidence, and a misspelling fails its rollout like any other key.
func TestCIEvidenceIsOffByDefault(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil || c.Brief.CIEvidence {
		t.Fatalf("off by default: %+v %v", c.Brief, err)
	}
	c, err = Parse([]byte(good + "brief: {ciEvidence: true}\n"))
	if err != nil || !c.Brief.CIEvidence {
		t.Fatalf("set: %+v %v", c.Brief, err)
	}
	if _, err = Parse([]byte(good + "brief: {ciEvidence: true}\nciEvidence: true\n")); err == nil {
		t.Fatal("a switch outside brief must fail the rollout (§4)")
	}
}

// CheckShape refuses what no resource can fix and passes what resources may complete.
func TestCheckShape(t *testing.T) {
	for name, tc := range map[string]struct {
		raw     string
		wantErr string
	}{
		"plumbing only, invalid as a whole": {"factory: aws-0\n", ""},
		"empty":                             {"", "the file is empty"},
		"null document":                     {"null\n", "the file is empty"},
		"not YAML":                          {"factory: [aws-0\n", "config:"},
		"unknown key":                       {"factory: aws-0\nbrokr: {}\n", "config:"},
		"hardening written twice":           {"hardening: {mode: off}\nhardening: {mode: off}\n", "config:"},
	} {
		t.Run(name, func(t *testing.T) {
			err := CheckShape([]byte(tc.raw))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("err %v, want none", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("err %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// v4 D8: the api block's presets mirror the broker's human block. No preset is zitadel, today's
// rules; generic reads any OIDC issuer, and humanJWKS is optional with an https issuer.
func TestAPIPresets(t *testing.T) {
	const zitadelAPI = "  humanJWKS: https://auth.ogenki.io/oauth/v2/keys\n"
	generic := strings.Replace(good, zitadelAPI, "  preset: generic\n  rolesClaim: /realm_access/roles\n", 1)
	t.Run("no preset is zitadel, token use access", func(t *testing.T) {
		c, err := Parse([]byte(good))
		if err != nil || c.API.EffectivePreset() != PresetZITADEL || c.API.EffectiveTokenUse() != TokenUseAccess {
			t.Fatalf("%v %+v", err, c.API)
		}
	})
	t.Run("an https issuer needs no humanJWKS", func(t *testing.T) {
		if _, err := Parse([]byte(strings.Replace(good, zitadelAPI, "", 1))); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("generic defaults to token use id", func(t *testing.T) {
		c, err := Parse([]byte(generic))
		if err != nil || c.API.EffectivePreset() != PresetGeneric || c.API.EffectiveTokenUse() != TokenUseID {
			t.Fatalf("%v %+v", err, c.API)
		}
	})
	t.Run("generic access with an audience file, and the sponsored client claim", func(t *testing.T) {
		if _, err := Parse([]byte(apiWith(generic, "  tokenUse: access\n  audienceFile: /etc/agent-factory-oidc/audience\n  sponsoredClientClaim: cid\n"))); err != nil {
			t.Fatal(err)
		}
	})
	for _, c := range []struct{ name, body, want string }{
		{"an unknown preset", apiWith(good, "  preset: okta\n"), `api.preset: "okta" is not zitadel or generic`},
		{"an unknown token use", apiWith(generic, "  tokenUse: refresh\n"), `api.tokenUse: "refresh" is not id or access`},
		{"generic without rolesClaim", strings.Replace(generic, "  rolesClaim: /realm_access/roles\n", "", 1),
			"api.rolesClaim is required with preset generic (the claim holding groups.admin and groups.member)"},
		{"generic with projectIDFile", apiWith(generic, "  projectIDFile: /p\n"), "api.projectIDFile: the zitadel preset's; use api.audienceFile with tokenUse access"},
		{"generic access without an audience", apiWith(generic, "  tokenUse: access\n"), "api.audience, api.audienceFile: tokenUse access needs exactly one"},
		{"generic with both audiences", apiWith(generic, "  audience: a\n  audienceFile: /a\n"), "api.audience, api.audienceFile: set one, not both"},
		{"zitadel with an audience", apiWith(good, "  audience: a\n"), "api.audience: the zitadel preset's audience is api.projectIDFile"},
		{"zitadel with an audience file", apiWith(good, "  audienceFile: /a\n"), "api.audienceFile: the zitadel preset's audience is api.projectIDFile"},
		{"zitadel with token use id", apiWith(good, "  tokenUse: id\n"), "api.tokenUse: the zitadel preset uses access"},
		{"a malformed pointer", strings.Replace(generic, "/realm_access/roles", "/realm~2access", 1), "api.rolesClaim: not a claim name or an RFC 6901 pointer"},
		{"a sponsored client claim under zitadel", apiWith(good, "  sponsoredClientClaim: cid\n"),
			"api.sponsoredClientClaim: the zitadel preset names the client in azp or client_id"},
		{"a sponsored client claim outside the allowlist", apiWith(generic, "  sponsoredClientClaim: sub\n"),
			`api.sponsoredClientClaim: "sub" is not cid, azp, client_id or appid`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
}

// apiWith adds lines to good's api block, which runlore follows.
func apiWith(base, lines string) string {
	return strings.Replace(base, "runlore:\n", lines+"runlore:\n", 1)
}

// A maintainer that is the factory's or the agents' App by its configured name is refused: the two
// logins sit far from the repository's maintainers, so each case edits both.
func TestAnAppByNameIsNoMaintainer(t *testing.T) {
	for name, c := range map[string]struct{ login, to, maintainer string }{
		"the factory App by name": {"factoryLogin: ogenki-agent-factory[bot]", "factoryLogin: my-factory", "My-Factory"},
		"the agents App by name":  {"agentsLogin: ogenki-agents[bot]", "agentsLogin: my-agents", "my-agents"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(strings.Replace(good, c.login, c.to, 1), "maintainers: [Smana]", "maintainers: ["+c.maintainer+"]", 1)
			if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), `maintainer "`+c.maintainer+`" is an App`) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestAnUnknownTemplateNamesTheThreeThatExist(t *testing.T) {
	_, err := Parse([]byte(strings.Replace(good, "  solo: {roles: [implementer]}", "  duo: {roles: [implementer]}\n  solo: {roles: [implementer]}", 1)))
	if err == nil || strings.Contains(err.Error(), "trio") || !strings.Contains(err.Error(), "solo, pair, investigate") {
		t.Fatalf("got %v", err)
	}
}

func TestMergePause(t *testing.T) {
	raw := strings.Replace(good, "      breaker:", "      paused: {reason: 'Freeze merges for the incident'}\n      breaker:", 1)
	c, err := Parse([]byte(raw))
	if err != nil || c.Repositories[0].Merge.Paused == nil || c.Repositories[0].Merge.Paused.Reason != "Freeze merges for the incident" {
		t.Fatalf("%+v %v", c.Repositories[0].Merge.Paused, err)
	}
	for name, reason := range map[string]string{"empty": "", "newline": "first\nsecond"} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(good, "      breaker:", "      paused: {reason: "+strconv.Quote(reason)+"}\n      breaker:", 1)
			if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), "merge.paused.reason") {
				t.Fatalf("%v", err)
			}
		})
	}
}

func TestSplitParallelPolicy(t *testing.T) {
	if MaxParallelParts != 2 {
		t.Fatalf("MaxParallelParts = %d, want 2", MaxParallelParts)
	}
	if got := (SplitPolicy{}).ParallelOr(); got != 1 {
		t.Fatalf("unset ParallelOr() = %d, want 1", got)
	}
	for _, tc := range []struct {
		name     string
		parallel int
		wantErr  string
	}{
		{"one", 1, ""},
		{"two", 2, ""},
		{"three rejected", 3, "parallel"},
		{"negative rejected", -1, "parallel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := priced + gatewayIdentity + "\nloops: {standard: {scope: scoper, split: {maxChildren: 4, parallel: " + strconv.Itoa(tc.parallel) + "}}}\n"
			c, err := Parse([]byte(raw))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got := c.Loops["standard"].Split.ParallelOr(); got != tc.parallel {
				t.Fatalf("ParallelOr() = %d, want %d", got, tc.parallel)
			}
		})
	}
}

func TestSpecLearningIsRefusedWithAPointer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		raw     string
		pointer string
	}{
		{
			name:    "Factory top-level learning",
			raw:     good + "\nlearning:\n  enabled: false\n",
			pointer: "spec.learning was removed (ADR-0063): delete it from Factory/aws-0",
		},
		{
			name:    "Unnamed Factory top-level learning",
			raw:     strings.Replace(good, "factory: aws-0\n", "", 1) + "\nlearning:\n  enabled: false\n",
			pointer: "spec.learning was removed (ADR-0063): delete it from Factory/config",
		},
		{
			name:    "Repository learning",
			raw:     strings.Replace(good, "    triggerLabel: factory/ready\n", "    triggerLabel: factory/ready\n    learning:\n      mode: observe\n", 1),
			pointer: "spec.learning was removed (ADR-0063): delete it from Repository/Smana/cloud-native-ref",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for fnName, fn := range map[string]func([]byte) error{
				"Parse":      func(b []byte) error { _, err := Parse(b); return err },
				"CheckShape": CheckShape,
			} {
				err := fn([]byte(tc.raw))
				if !errors.Is(err, ErrLearningRemoved) || !strings.Contains(err.Error(), tc.pointer) {
					t.Errorf("%s: err = %v, want ErrLearningRemoved containing %q", fnName, err, tc.pointer)
				}
			}
		})
	}
}

func TestUnservedConfigDefaultsAndValidation(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("Parse(good): %v", err)
	}
	if c.Poll.UnservedInterval() != 10*time.Minute {
		t.Errorf("default poll.unserved = %v, want 10m", c.Poll.UnservedInterval())
	}
	if c.Unserved.Label != "factory/ready" || c.Unserved.MaxRepositories != 50 {
		t.Errorf("default unserved = %+v, want {factory/ready 50}", c.Unserved)
	}

	offYAML := strings.Replace(good, "meter: 30s}", "meter: 30s, unserved: 0s}", 1) +
		"\nunserved:\n  label: custom/ready\n  maxRepositories: 25\n"
	c, err = Parse([]byte(offYAML))
	if err != nil {
		t.Fatalf("Parse(off): %v", err)
	}
	if c.Poll.UnservedInterval() != 0 {
		t.Errorf("explicit 0s poll.unserved = %v, want 0", c.Poll.UnservedInterval())
	}
	if c.Unserved.Label != "custom/ready" || c.Unserved.MaxRepositories != 25 {
		t.Errorf("custom unserved = %+v, want {custom/ready 25}", c.Unserved)
	}

	negPoll := strings.Replace(good, "meter: 30s}", "meter: 30s, unserved: -1m}", 1)
	if _, err := Parse([]byte(negPoll)); err == nil || !strings.Contains(err.Error(), "poll.unserved") {
		t.Errorf("negative poll.unserved: err = %v, want error mentioning poll.unserved", err)
	}
	negMax := good + "\nunserved:\n  maxRepositories: -1\n"
	if _, err := Parse([]byte(negMax)); err == nil || !strings.Contains(err.Error(), "unserved.maxRepositories") {
		t.Errorf("negative maxRepositories: err = %v, want error mentioning unserved.maxRepositories", err)
	}
}

func TestMergeConfigCheck(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("Parse(good): %v", err)
	}
	if got := c.Repositories[0].Merge.ConfigCheckMode(); got != ConfigCheckAdvisory {
		t.Fatalf("default ConfigCheckMode = %q, want %q", got, ConfigCheckAdvisory)
	}

	for _, mode := range []string{ConfigCheckAdvisory, ConfigCheckRequired} {
		raw := strings.Replace(good, "      maxPerDay: 10\n", "      maxPerDay: 10\n      configCheck: "+mode+"\n", 1)
		c, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("Parse(configCheck=%s): %v", mode, err)
		}
		if got := c.Repositories[0].Merge.ConfigCheckMode(); got != mode {
			t.Fatalf("ConfigCheckMode(%s) = %q, want %q", mode, got, mode)
		}
	}

	raw := strings.Replace(good, "      maxPerDay: 10\n", "      maxPerDay: 10\n      configCheck: strict\n", 1)
	if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), "merge.configCheck") {
		t.Fatalf("invalid configCheck: err = %v, want error mentioning merge.configCheck", err)
	}

	defYAML := strings.Replace(good, "repositories:", "mergeDefaults: {configCheck: required}\nrepositories:", 1)
	c, err = Parse([]byte(defYAML))
	if err != nil {
		t.Fatalf("Parse(mergeDefaults.configCheck): %v", err)
	}
	if got := c.Repositories[0].Merge.ConfigCheckMode(); got != ConfigCheckRequired {
		t.Fatalf("mergeDefaults ConfigCheckMode = %q, want %q", got, ConfigCheckRequired)
	}
}
