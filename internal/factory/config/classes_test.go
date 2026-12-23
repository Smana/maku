// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

const classesLine = "classes: {docs-links: {shadow: true}, revert: {shadow: true}, docs: {}, tests: {}, dashboards: {}}"

const deadLinks = `dead-links: {allowedFiles: ['^(docs|website/content)/.+\.md$'], protectedFiles: ['^docs/(superpowers|specs)/'],
    modifyOnly: true, maxPatchFiles: 3, maxModifiedLines: 20, diffShape: links-only, holdoutChecks: ["External links 🔗"], maxPerDay: 1}`

func withClasses(t *testing.T, classes string) string {
	t.Helper()
	if !strings.Contains(good, classesLine) {
		t.Fatal("the fixture's classes line moved")
	}
	// The entry's keys sit four spaces in: each line of classes moves in with them.
	return strings.Replace(good, classesLine, "classes:\n      "+strings.ReplaceAll(classes, "\n", "\n    "), 1)
}

// MC1: a class declares its conditions by name; absent, it is decided as before.
func TestDeclaredConditionsParse(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {shadow: true}\n  revert: {shadow: true}\n  "+deadLinks)))
	if err != nil {
		t.Fatal(err)
	}
	cl := c.RepositoryFor("Smana/cloud-native-ref").Classes["dead-links"]
	if !cl.ModifyOnly || cl.MaxModifiedLines != 20 || cl.DiffShape != "links-only" || cl.HoldoutChecks[0] != "External links 🔗" || cl.Live || cl.Shadow {
		t.Fatalf("%+v", cl)
	}
	if len(cl.AllowedFiles) != 1 || cl.AllowedFiles[0] != `^(docs|website/content)/.+\.md$` || len(cl.ProtectedFiles) != 1 || cl.ProtectedFiles[0] != `^docs/(superpowers|specs)/` ||
		cl.MaxPatchFiles != 3 || cl.MaxPerDay != 1 {
		t.Fatalf("allowed, protected, maxPatchFiles or maxPerDay decoded into the wrong field: %+v", cl)
	}
	if !cl.ReadsDiff("dead-links") || !(Class{}).ReadsDiff("docs-links") || (Class{Shadow: true}).ReadsDiff("docs") {
		t.Fatal("ReadsDiff: a declared file condition or a built-in shape reads the diff, nothing else does")
	}
}

// Offline proof 3: an unknown condition fails the strict decoder; a bad value fails Validate.
func TestBadConditionsFail(t *testing.T) {
	for name, c := range map[string]struct{ classes, err string }{
		"gh-aw's spelling":    {"docs-links: {live: true, max-patch-size: 3}\n  revert: {}", `unknown field "max-patch-size"`},
		"an unknown key":      {"docs-links: {live: true, maxPatchSize: 3}\n  revert: {}", `unknown field "maxPatchSize"`},
		"an unanchored allow": {"docs-links: {}\n  revert: {}\n  x: {allowedFiles: ['^docs/.+']}", `class x: allowedFiles "^docs/.+" must start with ^ and end with $`},
		"an unanchored start": {"docs-links: {}\n  revert: {}\n  x: {allowedFiles: ['docs/.+$']}", `class x: allowedFiles "docs/.+$" must start with ^ and end with $`},
		"a bad pattern":       {"docs-links: {}\n  revert: {}\n  x: {allowedFiles: ['(']}", `class x: allowedFiles "(" is not a regular expression`},
		"an empty pattern":    {"docs-links: {}\n  revert: {}\n  x: {protectedFiles: ['']}", `class x: protectedFiles "" is not a regular expression`},
		"a negative cap":      {"docs-links: {}\n  revert: {}\n  x: {maxModifiedLines: -1}", "class x: maxModifiedLines must be 0 (no cap) or more"},
		"an unknown shape":    {"docs-links: {}\n  revert: {}\n  x: {diffShape: semver-major}", `class x: diffShape "semver-major" is not one of [links-only semver-patch semver-minor added-entry]`},
		"a holdout twice":     {"docs-links: {}\n  revert: {}\n  x: {holdoutChecks: [a, a]}", `class x: holdoutChecks names "a" empty or twice`},
		"live and shadow":     {"docs-links: {live: true, shadow: true}\n  revert: {}", "class docs-links: live and shadow never together (R32)"},
		"a negative per day":  {"docs-links: {}\n  revert: {}\n  x: {maxPerDay: -2}", "class x: maxPerDay must be 0 (no cap) or more"},
		"an oracle without a holdout": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}",
			"class x: an oracle needs holdoutChecks, or the head goes unproven (MC5)"},
		"an oracle off links-only": {"docs-links: {}\n  revert: {}\n  x: {holdoutChecks: [h], oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}",
			"class x: an oracle reads link targets: diffShape must be links-only"},
		"too many findings": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 17}}",
			"class x: oracle.maxFindings must be 1..16"},
		"an oracle without modifyOnly": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], allowedFiles: ['^docs/.+$'], oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}",
			"class x: an oracle needs modifyOnly: true, or an added or deleted empty file would pass"},
		"an oracle without allowedFiles": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], modifyOnly: true, oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}",
			"class x: an oracle needs allowedFiles, or the probe drops every finding"},
		"an oracle with a patch too small": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], modifyOnly: true, allowedFiles: ['^docs/.+$'], maxModifiedLines: 19, oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}",
			"class x: maxModifiedLines 19 is under 2 x oracle.maxFindings (20): one retarget changes two lines"},
		"an unknown probe": {"docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], oracle: {probe: trivy, workflow: t.yaml, maxFindings: 1}}",
			`class x: oracle.probe "trivy" is not dead-links`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(withClasses(t, c.classes)))
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("got %v, want %q", err, c.err)
			}
		})
	}
}

// A complete oracle class passes, with a patch limit that holds every retarget.
func TestAnOracleClassWithItsConditionsIsValid(t *testing.T) {
	c := "docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], modifyOnly: true, allowedFiles: ['^docs/.+$'], maxModifiedLines: 20, oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}}"
	if _, err := Parse([]byte(withClasses(t, c))); err != nil {
		t.Fatal(err)
	}
}

// MC7, MC8: a class declares its monitor; the breaker counts follow-ups when maxFollowUps > 0.
func TestMonitorParses(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  "+deadLinks[:len(deadLinks)-1]+
		", oracle: {probe: dead-links, workflow: dead-links.yaml, maxFindings: 10}, modifyOnly: true,"+
		" monitor: {oracleRuns: 2, followUpWindow: 168h, flux: {source: flux-system/flux-system, within: 1h}}}")))
	if err != nil {
		t.Fatal(err)
	}
	m := c.RepositoryFor("Smana/cloud-native-ref").Classes["dead-links"].Monitor
	if m == nil || m.OracleRuns != 2 || m.FollowUpWindow.Duration != 168*time.Hour || m.Flux.Namespace() != "flux-system" ||
		m.Flux.Name() != "flux-system" || m.Flux.Within.Duration != time.Hour {
		t.Fatalf("%+v", m)
	}
}

func TestBadMonitorFails(t *testing.T) {
	for name, c := range map[string]struct{ classes, err string }{
		"no window":              {"docs-links: {}\n  revert: {}\n  x: {monitor: {}}", "class x: monitor.followUpWindow must be 1h..720h"},
		"oracle runs, no oracle": {"docs-links: {}\n  revert: {}\n  x: {monitor: {oracleRuns: 2, followUpWindow: 168h}}", "class x: monitor.oracleRuns needs an oracle"},
		"too many runs":          {"docs-links: {}\n  revert: {}\n  x: {monitor: {oracleRuns: 9, followUpWindow: 168h}}", "class x: monitor.oracleRuns must be 0..5"},
		"a bad source":           {"docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, flux: {source: flux-system, within: 1h}}}", `class x: monitor.flux.source "flux-system" is not namespace/name`},
		"no within":              {"docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, flux: {source: a/b}}}", "class x: monitor.flux.within must be 5m..6h"},
		"an unknown key":         {"docs-links: {}\n  revert: {}\n  x: {monitor: {followUps: 1}}", `unknown field "followUps"`},
		"verification within 0":  {"docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, verification: {within: 0s}}}", "class x: monitor.verification.within must be 1m..followUpWindow"},
		"verification too long":  {"docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, verification: {within: 169h}}}", "class x: monitor.verification.within must be 1m..followUpWindow"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(withClasses(t, c.classes))); err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("got %v, want %q", err, c.err)
			}
		})
	}
}

// B1: a monitored class needs the merger's label permission even while no class is live.
func TestAnyMonitored(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h}}")))
	if err != nil {
		t.Fatal(err)
	}
	if !c.AnyMonitored() || c.AnyLive() {
		t.Fatalf("monitored %v, live %v", c.AnyMonitored(), c.AnyLive())
	}
	if c, err = Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}"))); err != nil || c.AnyMonitored() {
		t.Fatalf("no monitor declared: %v %v", c.AnyMonitored(), err)
	}
}

// The Flux reader is built only when a class declares monitor.flux.
func TestAnyFlux(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, flux: {source: flux-system/flux-system, within: 1h}}}")))
	if err != nil || !c.AnyFlux() {
		t.Fatalf("flux declared: %v %v", c.AnyFlux(), err)
	}
	if c, err = Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h}}"))); err != nil || c.AnyFlux() {
		t.Fatalf("monitor without flux: %v %v", c.AnyFlux(), err)
	}
}

const depsPatch = `deps-patch: {author: {adopt: {logins: ["renovate[bot]"], branches: ['^renovate/']}}, diffShape: semver-patch,
    allowedFiles: ['^(apps|flux|infrastructure|observability|security|tooling)/.+\.ya?ml$'], protectedFiles: ['^security/base/zitadel/'],
    modifyOnly: true, maxPatchFiles: 3, maxModifiedLines: 10, releaseAgeCheck: renovate/stability-days, maxPerDay: 2}`

// MC10, MC11: an adopted class parses; author absent is the agents mode.
func TestAdoptedClassParses(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  "+depsPatch)))
	if err != nil {
		t.Fatal(err)
	}
	cl := c.RepositoryFor("Smana/cloud-native-ref").Classes["deps-patch"]
	if !cl.Adopted() || cl.Author.Adopt.Logins[0] != "renovate[bot]" || cl.ReleaseAgeCheck != "renovate/stability-days" || cl.DiffShape != "semver-patch" {
		t.Fatalf("%+v", cl)
	}
	if (Class{}).Adopted() {
		t.Fatal("no author is the agents mode")
	}
}

func TestBadAdoptionFails(t *testing.T) {
	base := "docs-links: {}\n  revert: {}\n  "
	for name, c := range map[string]struct{ classes, err string }{
		"semver without adopt":      {base + "x: {diffShape: semver-patch, modifyOnly: true}", "class x: diffShape semver-patch needs author.adopt (MC10)"},
		"adopt without semver":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}}", "class x: author.adopt needs diffShape semver-patch, semver-minor or added-entry"},
		"no logins":                 {base + "x: {author: {adopt: {logins: [], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true}", "class x: author.adopt needs logins and branches"},
		"an unanchored branch":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['renovate/']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "renovate/" must be ^ and a literal prefix`},
		"semver without modifyOnly": {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch}", "class x: a semver shape needs modifyOnly: true"},
		"a proof of another kind":   {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: test, check: p, workflow: .github/workflows/p.yaml, allow: none}}", `class x: proof.kind "test" is not rendered`},
		"a proof with no check":     {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, workflow: .github/workflows/p.yaml, allow: none}}", "class x: proof.check names no check"},
		"a proof from elsewhere":    {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, check: p, workflow: ci/p.yaml, allow: none}}", `class x: proof.workflow "ci/p.yaml" is not a file under .github/workflows/`},
		"a proof that allows more":  {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, proof: {kind: rendered, check: p, workflow: .github/workflows/p.yaml, allow: all}}", `class x: proof.allow "all" is none or versions`},
		"a proof of a prose class":  {base + "x: {allowedFiles: ['^docs/.+$'], proof: {kind: rendered, check: p, workflow: .github/workflows/p.yaml, allow: none}}", "class x: proof needs diffShape semver-patch or semver-minor"},
		"a login with no [bot]":     {base + "x: {author: {adopt: {logins: ['renovate'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.logins "renovate" must end in [bot]`},
		"a branch alternation":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^renovate/|.*']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "^renovate/|.*" must be ^ and a literal prefix`},
		"a branch wildcard":         {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^renovate/.*']}}, diffShape: semver-patch, modifyOnly: true}", `class x: author.adopt.branches "^renovate/.*" must be ^ and a literal prefix`},
		"release age, agents":       {base + "x: {releaseAgeCheck: renovate/stability-days}", "class x: releaseAgeCheck needs author.adopt"},
		"adopt with an oracle":      {base + "x: {author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: semver-patch, modifyOnly: true, holdoutChecks: [h], oracle: {probe: dead-links, workflow: d.yaml, maxFindings: 1}}", "class x: an oracle reads link targets: diffShape must be links-only"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(withClasses(t, c.classes))); err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("got %v, want %q", err, c.err)
			}
		})
	}
}

// A class the config file declares skips finish, so the two proof rules serve it here: a live
// version update that needs a rendered proof and has none runs in shadow, with a warning, and the
// factory still starts.
func TestALiveInlineClassWithoutItsProofIsServedInShadow(t *testing.T) {
	const proof = ", proof: {kind: rendered, check: p, workflow: .github/workflows/p.yaml, allow: versions}"
	for name, c := range map[string]struct {
		shape, flux, extra string
		live               bool
		warning            string
	}{
		"patch, Flux, no proof": {shape: "semver-patch", flux: "flux-system/flux-system", warning: "Flux delivers this repository (merge.fluxSource), so a live semver-patch class needs a rendered proof"},
		"patch, Flux, a proof":  {shape: "semver-patch", flux: "flux-system/flux-system", extra: proof, live: true},
		"patch, no Flux":        {shape: "semver-patch", live: true},
		"minor, no proof":       {shape: "semver-minor", warning: "a live semver-minor class needs a rendered proof"},
		"minor, a proof":        {shape: "semver-minor", extra: proof, live: true},
		"minor, Flux, no proof": {shape: "semver-minor", flux: "flux-system/flux-system", warning: "a live semver-minor class needs a rendered proof"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := withClasses(t, "docs-links: {}\n  revert: {}\n  x: {live: true, author: {adopt: {logins: ['a[bot]'], branches: ['^r/']}}, diffShape: "+
				c.shape+", modifyOnly: true"+c.extra+"}")
			if c.flux != "" {
				raw = strings.Replace(raw, "      maxPerDay: 10\n", "      maxPerDay: 10\n      fluxSource: "+c.flux+"\n", 1)
			}
			cfg, err := Parse([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			cl := cfg.RepositoryFor("Smana/cloud-native-ref").Classes["x"]
			if cl.Live != c.live || cl.Shadow == c.live {
				t.Fatalf("live %v shadow %v, want live %v", cl.Live, cl.Shadow, c.live)
			}
			var got []string
			for _, w := range cfg.Warnings {
				if strings.Contains(w, "rendered proof") {
					got = append(got, w)
				}
			}
			if c.warning == "" && len(got) != 0 || c.warning != "" && (len(got) != 1 || !strings.Contains(got[0], c.warning) || !strings.Contains(got[0], "Smana/cloud-native-ref") || !strings.Contains(got[0], "class x")) {
				t.Fatalf("warnings %q, want %q", got, c.warning)
			}
		})
	}
}

// RA11: a class declares the verification window; it parses within followUpWindow.
func TestMonitorVerificationParses(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 168h, verification: {within: 2h}}}")))
	if err != nil {
		t.Fatal(err)
	}
	if v := c.RepositoryFor("Smana/cloud-native-ref").Classes["x"].Monitor.Verification; v == nil || v.Within.Duration != 2*time.Hour {
		t.Fatalf("%+v", v)
	}
}

const kbEntries = `kb-entries: {shadow: true, author: {adopt: {logins: ["runlore[bot]"], branches: ['^runlore/kb-']}},
    diffShape: added-entry, allowedFiles: ['^incidents/[^/]+\.md$'], companionFiles: ['^index\.md$', '^log\.md$'],
    requiredLabel: ready-to-merge, holdoutChecks: [validate], maxPerDay: 5}`

// K10, K11: an added-entry class parses beside the entry classes.
func TestACatalogClassParses(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  "+kbEntries)))
	if err != nil {
		t.Fatal(err)
	}
	cl := c.RepositoryFor("Smana/cloud-native-ref").Classes["kb-entries"]
	if !cl.Adopted() || cl.DiffShape != "added-entry" || len(cl.CompanionFiles) != 2 || cl.RequiredLabel != "ready-to-merge" {
		t.Fatalf("%+v", cl)
	}
}

func TestBadCatalogClassFails(t *testing.T) {
	base := "docs-links: {}\n  revert: {}\n  "
	with := func(old, repl string) string { return base + strings.Replace(kbEntries, old, repl, 1) }
	for name, c := range map[string]struct{ classes, err string }{
		"modifyOnly":           {with("maxPerDay", "modifyOnly: true, maxPerDay"), "class kb-entries: added-entry adds a file: modifyOnly must be false"},
		"no allowedFiles":      {with("allowedFiles: ['^incidents/[^/]+\\.md$'],", ""), "class kb-entries: added-entry needs allowedFiles: the entries' paths"},
		"no holdout":           {with("holdoutChecks: [validate],", ""), "class kb-entries: added-entry needs holdoutChecks: the validator's check"},
		"no label":             {with("requiredLabel: ready-to-merge,", ""), "class kb-entries: added-entry needs requiredLabel"},
		"no author":            {with(`author: {adopt: {logins: ["runlore[bot]"], branches: ['^runlore/kb-']}},`, ""), "class kb-entries: diffShape added-entry needs author.adopt (MC10)"},
		"unanchored companion": {with(`'^index\.md$'`, `'index\.md'`), `class kb-entries: companionFiles "index\\.md" must start with ^ and end with $`},
		"companion off shape":  {base + "x: {companionFiles: ['^a$']}", "class x: companionFiles needs diffShape added-entry"},
		"label off adopt":      {base + "x: {requiredLabel: l}", "class x: requiredLabel needs author.adopt"},
		"a long label":         {with("ready-to-merge", strings.Repeat("l", 51)), "class kb-entries: requiredLabel is 1..50 characters, GitHub's bound"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(withClasses(t, c.classes))); err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("got %v, want %q", err, c.err)
			}
		})
	}
}

func TestValidateClassDescription(t *testing.T) {
	for _, tc := range []struct {
		name string
		desc string
		bad  bool
	}{
		{"empty is fine", "", false},
		{"280 runes is fine", strings.Repeat("é", 280), false},
		{"281 runes is refused", strings.Repeat("a", 281), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			ValidateClass("docs", Class{Description: tc.desc}, func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
			hit := slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "description") })
			if hit != tc.bad {
				t.Fatalf("problems %q, want a description problem: %t", got, tc.bad)
			}
		})
	}
}

// GitHub's labels hold 50 characters and factory/auto-merged: takes 20: a live policy whose name does not
// fit could not have its merges counted. In shadow it merges nothing, and keeps working.
func TestALivePolicysNameFitsItsLabel(t *testing.T) {
	for _, tc := range []struct {
		n    int
		live bool
		bad  bool
	}{{30, true, false}, {31, true, true}, {31, false, false}} {
		var got []string
		ValidateClass(strings.Repeat("a", tc.n), Class{Live: tc.live, Shadow: !tc.live, AllowedFiles: []string{`^docs/.+\.md$`}},
			func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
		if hit := slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "at most 30 characters") }); hit != tc.bad {
			t.Errorf("%d characters, live %v: %q", tc.n, tc.live, got)
		}
		// A binding, of the Repository object or of a repository's own file, meets the same rule.
		b := Binding{Name: strings.Repeat("a", tc.n), Mode: ModeShadow}
		if tc.live {
			b.Mode = ModeLive
		}
		if _, refusal := Resolve(b.Name, PolicySpec{MergeClass: MergeClass{AllowedFiles: []string{`^docs/.+\.md$`}}}, b, PolicyContext{}, Merge{}); (refusal != nil) != tc.bad {
			t.Errorf("binding of %d characters, live %v: %+v", tc.n, tc.live, refusal)
		}
	}
}

// A factory that ran such a policy before the limit still starts after an upgrade: the policy is served in
// shadow, and a warning says why.
func TestALongLiveNameOfTheConfigFileIsHeldInShadow(t *testing.T) {
	long := strings.Repeat("a", 31)
	for name, modes := range map[string]struct {
		mode string
		warn bool
	}{"live": {"live: true", true}, "shadow": {"shadow: true", false}} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(withClasses(t, "docs-links: {shadow: true}\n  revert: {shadow: true}\n  "+long+": {"+modes.mode+`, allowedFiles: ['^docs/.+\.md$'], holdoutChecks: ["lint"]}`)))
			if err != nil {
				t.Fatal(err)
			}
			if cl := c.RepositoryFor("Smana/cloud-native-ref").Classes[long]; cl.Live || !cl.Shadow {
				t.Fatalf("live %v, shadow %v", cl.Live, cl.Shadow)
			}
			want := "Smana/cloud-native-ref: runs in shadow: " + LiveNameRefusal(long)
			if got := slices.Contains(c.Warnings, want); got != modes.warn {
				t.Fatalf("warned %v: %q", got, c.Warnings)
			}
		})
	}
}

// Reusable merge policies PR2: a class carries requiresApproval, so a resolved binding's approval
// paths reach the central gate.
func TestClassRequiresApproval(t *testing.T) {
	for name, tc := range map[string]struct{ class, err string }{
		"a path":          {"x: {requiresApproval: [{changedFiles: ['^infra/']}]}", ""},
		"no path":         {"x: {requiresApproval: [{changedFiles: []}]}", "class x: a requiresApproval's changedFiles is empty: it asks about nothing"},
		"a bad pattern":   {"x: {requiresApproval: [{changedFiles: ['(']}]}", `class x: requiresApproval "(" is not a regular expression`},
		"an empty string": {"x: {requiresApproval: [{changedFiles: ['']}]}", `class x: requiresApproval "" is not a regular expression`},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(withClasses(t, "docs-links: {}\n  revert: {}\n  "+tc.class)))
			if tc.err == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got := c.RepositoryFor("Smana/cloud-native-ref").Classes["x"].RequiresApproval; len(got) != 1 || got[0].ChangedFiles[0] != "^infra/" {
					t.Fatalf("requiresApproval = %+v", got)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("got %v, want %q", err, tc.err)
			}
		})
	}
}

// PR2: oracle.workflow and monitor.flux.source are optional in the type (a policy leaves them to
// the binding and the repository) and still required on a class, with today's messages.
func TestOracleWorkflowStillRequiredOnAClass(t *testing.T) {
	c := "docs-links: {}\n  revert: {}\n  x: {diffShape: links-only, holdoutChecks: [h], modifyOnly: true, allowedFiles: ['^docs/.+$'], oracle: {probe: dead-links, maxFindings: 10}}"
	_, err := Parse([]byte(withClasses(t, c)))
	if want := `class x: oracle.workflow "" is not a workflow file name`; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
	c = "docs-links: {}\n  revert: {}\n  x: {monitor: {followUpWindow: 24h, flux: {within: 30m}}}"
	_, err = Parse([]byte(withClasses(t, c)))
	if want := `class x: monitor.flux.source "" is not namespace/name`; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// B2, Q14: the repository names the Flux source that delivers it, once, in merge.
func TestMergeFluxSource(t *testing.T) {
	const at = "      policyBotLogin: ogenki-merge-gate[bot]\n"
	if !strings.Contains(good, at) {
		t.Fatal("the fixture's policyBotLogin line moved")
	}
	c, err := Parse([]byte(strings.Replace(good, at, at+"      fluxSource: flux-system/flux-system\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RepositoryFor("Smana/cloud-native-ref").Merge.FluxSource; got != "flux-system/flux-system" {
		t.Fatalf("fluxSource = %q", got)
	}
	_, err = Parse([]byte(strings.Replace(good, at, at+"      fluxSource: nope\n", 1)))
	if want := `merge.fluxSource "nope" is not namespace/name`; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// MR4: a policy's evidence level sets the clean decisions its promotion needs.
func TestEvidenceLevels(t *testing.T) {
	if got := (Class{Evidence: EvidenceLow, DiffShape: "links-only"}).MinClean("x"); got != MinCleanLow {
		t.Fatalf("low = %d", got)
	}
	if got := (Class{}).MinClean("x"); got != DefaultMinPromotionEvidence {
		t.Fatalf("default = %d", got)
	}
	if got := (Class{Evidence: EvidenceStandard}).MinClean("x"); got != 20 {
		t.Fatalf("standard = %d", got)
	}
	if got := (Class{Evidence: EvidenceLow}).MinClean("docs-links"); got != 5 {
		t.Fatalf("built-in shape = %d", got)
	}
}

// MR4: low evidence is for a policy whose diff a shape or an oracle checks mechanically.
func TestEvidenceLowNeedsShapeOrOracle(t *testing.T) {
	for _, tc := range []struct {
		name string
		cl   Class
		want string
	}{
		{"docs", Class{Evidence: EvidenceLow, AllowedFiles: []string{`^.+\.md$`}}, "evidence: low needs a diffShape or an oracle"},
		{"docs", Class{Evidence: "high"}, `evidence "high" is low or standard`},
		{"docs-links", Class{Evidence: EvidenceLow}, ""},
		{"docs", Class{Evidence: EvidenceStandard, AllowedFiles: []string{`^.+\.md$`}}, ""},
	} {
		var got []string
		validateClass(tc.name, tc.cl, func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
		if tc.want == "" && len(got) > 0 || tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
			t.Errorf("%s %+v: %v, want %q", tc.name, tc.cl, got, tc.want)
		}
	}
}
