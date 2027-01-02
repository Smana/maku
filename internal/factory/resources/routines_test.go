// SPDX-License-Identifier: Apache-2.0

package resources

import (
	"os"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

func routineObj(t *testing.T, name string, gen int64, catalog bool, spec string) Object {
	t.Helper()
	return Object{Kind: KindRoutine, Name: name, Generation: gen, Catalog: catalog, Spec: y(t, spec)}
}

func routineOutcome(r Result, repository, name string) *RoutineOutcome {
	for i, b := range r.RoutineBindings {
		if b.Repository == repository && b.Name == name {
			return &r.RoutineBindings[i]
		}
	}
	return nil
}

func TestDecodeRoutine(t *testing.T) {
	objs, err := Decode([]byte(`apiVersion: maku.ogenki.io/v1alpha1
kind: Routine
metadata:
  name: dead-links
  namespace: agent-system
  generation: 2
  labels:
    maku.ogenki.io/catalog: "true"
spec:
  description: Fix dead links
  workflow: quick
  defaultPrompt: Fix the dead external links listed below.
  probe:
    kind: dead-links
    requireConsecutive: 2
    maxFindings: 10
  requires: [oracleClass]
  maxOpenPRs: 1
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || objs[0].Kind != KindRoutine || !objs[0].Catalog || objs[0].Generation != 2 {
		t.Fatalf("unexpected decoded Routine: %+v", objs)
	}

	_, err = Decode([]byte(`apiVersion: maku.ogenki.io/v1alpha1
kind: Routine
metadata:
  name: dead-links
spec:
  defaultPrompt: Fix links.
  unknownField: true
`))
	if err == nil || !strings.Contains(err.Error(), "unknownField") {
		t.Fatalf("unknown field must be refused: %v", err)
	}
}

func TestAssembleRoutineIsolationAndCatalogInert(t *testing.T) {
	validRT := routineObj(t, "dead-links", 3, false, `
workflow: quick
defaultPrompt: Fix dead links.
probe: {kind: dead-links, requireConsecutive: 2, maxFindings: 10}
requires: [oracleClass]
maxOpenPRs: 2
maxCostUSD: 3
`)
	catalogRT := routineObj(t, "doc-drift", 1, true, `
workflow: standard
defaultPrompt: Check docs drift.
probe: {kind: none}
maxOpenPRs: 1
`)
	invalidRT := routineObj(t, "bad-routine", 4, false, `
defaultPrompt: ""
probe: {kind: bogus}
`)

	t.Run("standalone invalid Routine is refused without failing valid Repository", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
		repoObj.Spec["routines"] = []any{
			map[string]any{"name": "dead-links", "mode": "pr", "cron": "0 7 * * *", "oracleClass": "dead-links"},
			map[string]any{"name": "bad-routine", "mode": "pr", "cron": "0 8 * * *"},
		}
		objs := append(specPolicies(t), validRT, catalogRT, invalidRT, repoObj)
		r, err := Assemble(file(t), objs)
		if err != nil {
			t.Fatal(err)
		}
		if got := refused(r, KindRoutine, "bad-routine"); got != v1alpha1.ReasonInvalid {
			t.Fatalf("bad-routine refusal = %q, want %s (%+v)", got, v1alpha1.ReasonInvalid, r.Refused)
		}
		if got := refused(r, KindRepository, "ai-native-ref"); got != "" {
			t.Fatalf("Repository should not be refused: %s", got)
		}
		if ro := routineOutcome(r, "ai-native-ref", "dead-links"); ro == nil || !ro.Accepted || !ro.Served || ro.RoutineGeneration != 3 {
			t.Fatalf("dead-links outcome = %+v", ro)
		}
		if ro := routineOutcome(r, "ai-native-ref", "bad-routine"); ro == nil || ro.Accepted || ro.Served || ro.Reason != v1alpha1.ReasonMissingRef {
			t.Fatalf("bad-routine binding outcome = %+v", ro)
		}
		rc := r.Config.RepositoryFor("Smana/ai-native-ref")
		if rc == nil || len(rc.ResolvedRoutines) != 1 {
			t.Fatalf("expected exactly 1 resolved routine, got %+v", rc)
		}
		// UP2: unbound catalog Routine produces zero resolved routines.
		if _, ok := rc.ResolvedRoutines["doc-drift"]; ok {
			t.Fatal("unbound catalog Routine must never be resolved onto Repository")
		}
	})

	t.Run("invalid binding isolated and LastResolvedRoutines restored", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
		repoObj.Spec["checks"] = map[string]any{"egress": []any{"pypi"}}
		repoObj.Spec["routines"] = []any{
			map[string]any{"name": "dead-links", "mode": "pr", "cron": "0 7 * * *", "oracleClass": "dead-links"},
			map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 4 * * 1"},
			map[string]any{"name": "disabled-one", "mode": "disabled"},
		}
		objs := append(specPolicies(t), validRT, catalogRT, repoObj)
		first, err := Assemble(file(t), objs)
		if err != nil || len(first.Refused) != 0 {
			t.Fatalf("first assemble: %v %+v", err, first.Refused)
		}
		if ro := routineOutcome(first, "ai-native-ref", "disabled-one"); ro == nil || !ro.Accepted || ro.Served {
			t.Fatalf("disabled binding without CR should be Accepted & !Served: %+v", ro)
		}

		// Now break doc-drift binding (bad workflow) and dead-links binding (OverRoutine maxOpenPRs),
		// plus add a bad egress binding without a last-good fallback.
		brokenRepo := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 3, anrBindings)
		brokenRepo.Spec["checks"] = map[string]any{"egress": []any{"pypi"}}
		brokenRepo.Spec["routines"] = []any{
			map[string]any{"name": "dead-links", "mode": "pr", "cron": "0 7 * * *", "oracleClass": "dead-links", "maxOpenPRs": 4, "paused": true},
			map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 4 * * 1", "workflow": "nonexistent-wf"},
			map[string]any{"name": "extra-egress", "mode": "pr", "cron": "0 4 * * 1", "egress": []any{"golang"}},
		}
		extraRT := routineObj(t, "extra-egress", 1, false, `
defaultPrompt: Extra.
probe: {kind: none}
`)
		objs2 := append(specPolicies(t), validRT, catalogRT, extraRT, brokenRepo)
		second, err := Assemble(file(t), objs2, Options{LastResolvedRoutines: first.ResolvedRoutines})
		if err != nil {
			t.Fatalf("Repository should stay served when individual routine bindings fail: %v (%+v)", err, second.Refused)
		}
		if got := refused(second, KindRepository, "ai-native-ref"); got != "" {
			t.Fatalf("Repository refused: %s", got)
		}
		// dead-links falls back to LastResolvedRoutines with current Paused=true preserved.
		dl := routineOutcome(second, "ai-native-ref", "dead-links")
		if dl == nil || dl.Accepted || !dl.Served || dl.RoutineGeneration != 3 || dl.Reason != config.ReasonOverRoutine || !dl.Paused {
			t.Fatalf("dead-links fallback outcome = %+v", dl)
		}
		// doc-drift falls back to LastResolvedRoutines (workflow was bad in new edit, last resolved had standard).
		dd := routineOutcome(second, "ai-native-ref", "doc-drift")
		if dd == nil || dd.Accepted || !dd.Served || dd.RoutineGeneration != 1 || dd.Reason != config.ReasonInvalid {
			t.Fatalf("doc-drift fallback outcome = %+v", dd)
		}
		// extra-egress has no LastResolvedRoutines -> dropped cleanly without failing Repository.
		ee := routineOutcome(second, "ai-native-ref", "extra-egress")
		if ee == nil || ee.Accepted || ee.Served || ee.Reason != config.ReasonInvalid {
			t.Fatalf("extra-egress outcome = %+v", ee)
		}
		rc := second.Config.RepositoryFor("Smana/ai-native-ref")
		if rc == nil || len(rc.ResolvedRoutines) != 2 || !rc.ResolvedRoutines["dead-links"].Paused {
			t.Fatalf("resolved routines after fallback = %+v", rc.ResolvedRoutines)
		}

		// Unknown mode (bogus) must never widen by falling back to pr, while draft mode resolves cleanly.
		badModeRepo := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 4, anrBindings)
		badModeRepo.Spec["routines"] = []any{
			map[string]any{"name": "doc-drift", "mode": "bogus", "cron": "0 4 * * 1"},
		}
		third, err := Assemble(file(t), append(specPolicies(t), catalogRT, badModeRepo), Options{LastResolvedRoutines: first.ResolvedRoutines})
		if err != nil {
			t.Fatalf("unknown mode refusal should isolate binding without failing Repository: %v", err)
		}
		if ro := routineOutcome(third, "ai-native-ref", "doc-drift"); ro == nil || ro.Accepted || ro.Served || ro.Reason != config.ReasonInvalid {
			t.Fatalf("unknown mode outcome = %+v", ro)
		}

		draftRepo := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 5, anrBindings)
		draftRepo.Spec["routines"] = []any{
			map[string]any{"name": "doc-drift", "mode": "draft", "cron": "0 4 * * 1"},
		}
		fourth, err := Assemble(file(t), append(specPolicies(t), catalogRT, draftRepo), Options{LastResolvedRoutines: first.ResolvedRoutines})
		if err != nil {
			t.Fatalf("draft mode should resolve cleanly: %v", err)
		}
		if ro := routineOutcome(fourth, "ai-native-ref", "doc-drift"); ro == nil || !ro.Accepted || !ro.Served {
			t.Fatalf("draft mode outcome = %+v", ro)
		}
		if rc := fourth.Config.RepositoryFor("Smana/ai-native-ref"); rc == nil || rc.ResolvedRoutines["doc-drift"].Mode != config.RoutineModeDraft {
			t.Fatalf("resolved doc-drift mode = %+v", rc)
		}
	})

	t.Run("duplicate across schedules and routines refuses only the routine binding with DefinedTwice", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
		repoObj.Spec["schedules"] = []any{
			map[string]any{"name": "dead-links", "cron": "0 7 * * *", "class": "dead-links", "probe": "dead-links", "text": "Fix dead links."},
		}
		repoObj.Spec["routines"] = []any{
			map[string]any{"name": "dead-links", "mode": "pr", "cron": "0 7 * * *", "oracleClass": "dead-links"},
			map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 4 * * 1"},
			map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 5 * * 1"},
		}
		objs := append(specPolicies(t), validRT, catalogRT, repoObj)
		prev := map[BindingKey]config.ResolvedRoutine{
			{Repository: "ai-native-ref", Name: "dead-links"}: {Name: "dead-links", Mode: config.RoutineModePR, Cron: "0 7 * * *", RoutineGeneration: 3},
		}
		r, err := Assemble(file(t), objs, Options{LastResolvedRoutines: prev})
		if err != nil {
			t.Fatalf("Repository should remain served: %v (%+v)", err, r.Refused)
		}
		if got := refused(r, KindRepository, "ai-native-ref"); got != "" {
			t.Fatalf("Repository refused: %s", got)
		}
		// Conflicting dead-links routine binding is refused DefinedTwice with NO fallback.
		dl := routineOutcome(r, "ai-native-ref", "dead-links")
		if dl == nil || dl.Accepted || dl.Served || dl.Reason != config.ReasonDefinedTwice {
			t.Fatalf("dead-links conflict outcome = %+v", dl)
		}
		// First doc-drift succeeds; second doc-drift is refused DefinedTwice.
		var ddOutcomes []RoutineOutcome
		for _, ro := range r.RoutineBindings {
			if ro.Name == "doc-drift" {
				ddOutcomes = append(ddOutcomes, ro)
			}
		}
		if len(ddOutcomes) != 2 || !ddOutcomes[0].Accepted || ddOutcomes[1].Accepted || ddOutcomes[1].Served || ddOutcomes[1].Reason != config.ReasonDefinedTwice {
			t.Fatalf("duplicate doc-drift outcomes = %+v", ddOutcomes)
		}
		rc := r.Config.RepositoryFor("Smana/ai-native-ref")
		if len(rc.Schedules) != 1 || len(rc.ResolvedRoutines) != 1 || rc.ResolvedRoutines["doc-drift"].Cron != "0 4 * * 1" {
			t.Fatalf("schedules=%+v resolvedRoutines=%+v", rc.Schedules, rc.ResolvedRoutines)
		}
	})
}

func TestMigrateSchedulesAndEqual(t *testing.T) {
	repos := []config.Repository{
		{
			Name: "Smana/cloud-native-ref",
			Classes: map[string]config.Class{
				"dead-links": {Oracle: &config.Oracle{Probe: config.ProbeDeadLinks, MaxFindings: 10}},
			},
			Schedules: []config.Schedule{
				{Name: "dead-links", Cron: "0 7 * * *", Class: "dead-links", Probe: config.ProbeDeadLinks, ProbeAuthor: "renovate[bot]", Text: "Fix dead links."},
				{Name: "renovate-red", Cron: "0 */6 * * *", Probe: config.ProbeRenovateRed, ProbeAuthor: "mend[bot]", Workflow: "standard", DataClass: "internal", Text: "Fix red renovate PRs."},
				{Name: "weekly-docs", Cron: "0 6 * * 1", Text: "Review docs."},
			},
		},
		{
			Name: "Smana/ai-native-ref",
			Classes: map[string]config.Class{
				"dead-links": {Oracle: &config.Oracle{Probe: config.ProbeDeadLinks, MaxFindings: 10}},
			},
			Schedules: []config.Schedule{
				{Name: "dead-links", Cron: "15 7 * * *", Class: "dead-links", Probe: config.ProbeDeadLinks, ProbeAuthor: "renovate[bot]", Text: "Fix dead links."},
			},
		},
	}

	routines, bindings, err := MigrateSchedules(repos)
	if err != nil {
		t.Fatal(err)
	}
	if len(routines) != 3 {
		t.Fatalf("got %d routines (expected shared dead-links deduped), want 3: %+v", len(routines), routines)
	}
	var names []string
	byName := map[string]v1alpha1.Routine{}
	for _, rt := range routines {
		names = append(names, rt.Name)
		byName[rt.Name] = rt
	}
	if !slices.Equal(names, []string{"dead-links", "renovate-red", "weekly-docs"}) {
		t.Fatalf("sorted routine names = %v", names)
	}
	dl := byName["dead-links"].Spec
	if dl.Workflow != config.WorkflowQuick || dl.Probe.Kind != config.ProbeDeadLinks || dl.Probe.RequireConsecutive != 2 ||
		dl.Probe.MaxFindings != 10 || !slices.Equal(dl.Requires, []string{"oracleClass"}) || dl.MaxOpenPRs != 1 {
		t.Fatalf("dead-links RoutineSpec = %+v", dl)
	}
	rr := byName["renovate-red"].Spec
	if rr.Workflow != config.WorkflowStandard || rr.DataClass != "internal" || rr.Probe.Kind != config.ProbeRenovateRed || rr.MaxOpenPRs != 1 {
		t.Fatalf("renovate-red RoutineSpec = %+v", rr)
	}
	wd := byName["weekly-docs"].Spec
	if wd.Workflow != config.WorkflowQuick || wd.Probe.Kind != config.ProbeNone || wd.MaxOpenPRs != 1 {
		t.Fatalf("weekly-docs RoutineSpec = %+v", wd)
	}
	if b := bindings["Smana/cloud-native-ref"]; len(b) != 3 || b[0].OracleClass != "dead-links" || b[1].ProbeAuthor != "mend[bot]" || b[2].Cron != "0 6 * * 1" {
		t.Fatalf("cloud-native-ref bindings = %+v", b)
	}
	if b := bindings["Smana/ai-native-ref"]; len(b) != 1 || b[0].Cron != "15 7 * * *" || b[0].OracleClass != "dead-links" {
		t.Fatalf("ai-native-ref bindings = %+v", b)
	}

	// Verify end-to-end equivalence via Assemble + Equal.
	basePolicies := specPolicies(t)
	cnr := boundRepo(t, "cnr", "Smana/cloud-native-ref", 1, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: dead-links, mode: shadow, oracleWorkflow: dead-links.yaml, allowedFiles: ['^docs/.+\.md$'], holdoutChecks: [validate]}
`)
	cnrLegacy := cnr
	cnrLegacy.Spec = map[string]any{}
	for k, v := range cnr.Spec {
		cnrLegacy.Spec[k] = v
	}
	cnrLegacy.Spec["schedules"] = []any{
		map[string]any{"name": "dead-links", "cron": "0 7 * * *", "class": "dead-links", "probe": "dead-links", "text": "Fix dead links."},
		map[string]any{"name": "renovate-red", "cron": "0 */6 * * *", "probe": "renovate-red", "probeAuthor": "mend[bot]", "workflow": "standard", "dataClass": "internal", "text": "Fix red renovate PRs."},
		map[string]any{"name": "weekly-docs", "cron": "0 6 * * 1", "text": "Review docs."},
	}

	// Build a minimal config file without repositories for Assemble.
	var fileMap map[string]any
	if err := yaml.Unmarshal(file(t), &fileMap); err != nil {
		t.Fatal(err)
	}
	delete(fileMap, "repositories")
	baseFile, err := yaml.Marshal(fileMap)
	if err != nil {
		t.Fatal(err)
	}
	beforeRes, err := Assemble(baseFile, append(slices.Clone(basePolicies), cnrLegacy))
	if err != nil || len(beforeRes.Refused) != 0 {
		t.Fatalf("before assemble: %v %+v", err, beforeRes.Refused)
	}

	migratedRoutines, migratedBindings, err := MigrateSchedules(beforeRes.Config.Repos())
	if err != nil {
		t.Fatal(err)
	}
	var afterObjs []Object
	afterObjs = append(afterObjs, basePolicies...)
	for _, rt := range migratedRoutines {
		m, err := toMap(rt.Spec)
		if err != nil {
			t.Fatal(err)
		}
		afterObjs = append(afterObjs, Object{Kind: KindRoutine, Name: rt.Name, Generation: 1, Spec: m})
	}
	cnrMigrated := boundRepo(t, "cnr", "Smana/cloud-native-ref", 1, `
- {name: docs-links, mode: shadow, holdoutChecks: [validate]}
- {name: revert, mode: shadow, holdoutChecks: [validate]}
- {name: dead-links, mode: shadow, oracleWorkflow: dead-links.yaml, allowedFiles: ['^docs/.+\.md$'], holdoutChecks: [validate]}
`)
	var rawBindings []any
	for _, b := range migratedBindings["Smana/cloud-native-ref"] {
		m, err := toMap(b)
		if err != nil {
			t.Fatal(err)
		}
		rawBindings = append(rawBindings, m)
	}
	cnrMigrated.Spec["routines"] = rawBindings
	afterObjs = append(afterObjs, cnrMigrated)

	afterRes, err := Assemble(baseFile, afterObjs)
	if err != nil || len(afterRes.Refused) != 0 {
		t.Fatalf("after assemble: %v %+v", err, afterRes.Refused)
	}
	if diffs := Equal(beforeRes.Config, afterRes.Config); len(diffs) != 0 {
		t.Fatalf("Equal found diffs after MigrateSchedules: %v", diffs)
	}

	// Mutating a migrated routine's cron must be detected by Equal.
	drifted := *afterRes.Config
	drifted.Repositories = slices.Clone(afterRes.Config.Repositories)
	rrCopy := mapsClone(drifted.Repositories[0].ResolvedRoutines)
	entry := rrCopy["weekly-docs"]
	entry.Cron = "0 0 * * *"
	rrCopy["weekly-docs"] = entry
	drifted.Repositories[0].ResolvedRoutines = rrCopy
	if diffs := Equal(beforeRes.Config, &drifted); len(diffs) == 0 {
		t.Fatal("Equal failed to detect migrated routine cron drift")
	}

	// Conflicting shared schedule across repos returns an error.
	repos[1].Schedules[0].Text = "Different prompt."
	if _, _, err := MigrateSchedules(repos); err == nil {
		t.Fatal("expected error when two repos define same schedule name differently")
	}
}

func TestMigratePreservesRoutinesAndEqualDetectsDroppedRoutines(t *testing.T) {
	raw := strings.Replace(string(file(t)),
		"    classes: {docs-links: {shadow: true}, revert: {shadow: true}, docs: {}}\n",
		"    classes: {docs-links: {shadow: true}, revert: {shadow: true}, docs: {}}\n    routines:\n      - name: extra-routine\n        mode: disabled\n        cron: \"0 4 * * 1\"\n",
		1)
	if !strings.Contains(raw, "extra-routine") {
		t.Fatal("failed to construct config with pre-existing routines")
	}
	before, err := config.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	manifests, residual, err := Migrate([]byte(raw), "agent-system")
	if err != nil {
		t.Fatal(err)
	}
	objs, err := Decode(manifests)
	if err != nil {
		t.Fatal(err)
	}
	repoObj := object(objs, KindRepository, "cloud-native-ref")
	if repoObj == nil {
		t.Fatal("missing Repository object")
	}
	if _, ok := repoObj.Spec["routines"]; !ok {
		t.Fatalf("Migrate dropped pre-existing routines[] from Repository spec: %+v", repoObj.Spec)
	}

	after, err := Assemble(residual, objs)
	if err != nil || len(after.Refused) != 0 {
		t.Fatalf("Assemble failed: %v %+v", err, after.Refused)
	}
	if diffs := Equal(before, after.Config); len(diffs) != 0 {
		t.Fatalf("Equal reported unexpected diffs when routines[] preserved: %v", diffs)
	}

	// Dropping routines[] from after must be detected by Equal even when before came from config.Parse.
	dropped := *after.Config
	dropped.Repositories = slices.Clone(after.Config.Repositories)
	dropped.Repositories[0].Routines = nil
	if diffs := Equal(before, &dropped); len(diffs) == 0 {
		t.Fatal("Equal failed to detect dropped pre-existing routines[] when before came from config.Parse")
	}

	// Also verify when before has BOTH schedules and pre-existing routines, Equal detects dropped routine binding.
	beforeWithSched := *before
	beforeWithSched.Repositories = slices.Clone(before.Repositories)
	beforeWithSched.Repositories[0].Schedules = []config.Schedule{
		{Name: "weekly-docs", Cron: "0 6 * * 1", Text: "Review docs."},
	}
	afterWithSched := *after.Config
	afterWithSched.Repositories = slices.Clone(after.Config.Repositories)
	afterWithSched.Repositories[0].ResolvedRoutines = map[string]config.ResolvedRoutine{
		"weekly-docs": {
			Name:          "weekly-docs",
			Mode:          config.RoutineModePR,
			Cron:          "0 6 * * 1",
			DefaultPrompt: "Review docs.",
			Workflow:      config.WorkflowQuick,
			DataClass:     before.Defaults.DataClass,
			Probe:         config.ProbeSpec{Kind: config.ProbeNone},
			MaxOpenPRs:    1,
		},
	}
	afterWithSched.Repositories[0].Routines = append(slices.Clone(afterWithSched.Repositories[0].Routines), config.RoutineBinding{
		Name: "weekly-docs",
		Mode: config.RoutineModePR,
		Cron: "0 6 * * 1",
	})
	if diffs := Equal(&beforeWithSched, &afterWithSched); len(diffs) != 0 {
		t.Fatalf("Equal reported unexpected diffs when both schedule and pre-existing routine preserved: %v", diffs)
	}
	afterMissingPreExisting := afterWithSched
	afterMissingPreExisting.Repositories = slices.Clone(afterWithSched.Repositories)
	afterMissingPreExisting.Repositories[0].Routines = []config.RoutineBinding{
		{Name: "weekly-docs", Mode: config.RoutineModePR, Cron: "0 6 * * 1"},
	}
	if diffs := Equal(&beforeWithSched, &afterMissingPreExisting); len(diffs) == 0 {
		t.Fatal("Equal failed to detect dropped pre-existing routine binding alongside migrated schedules")
	}
}

func mapsClone[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func TestChartCatalogRoutinesAssembleAndInertWhenUnbound(t *testing.T) {
	raw, err := os.ReadFile("../../../charts/agent-factory/tests/golden/routines-catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	objs, err := Decode(raw)
	if err != nil {
		t.Fatalf("decode routines-catalog.yaml: %v", err)
	}
	if len(objs) != 11 {
		t.Fatalf("got %d catalog routines, want 11", len(objs))
	}
	var names []string
	for i := range objs {
		if objs[i].Kind != KindRoutine || !objs[i].Catalog {
			t.Fatalf("catalog routine %d = %+v, want KindRoutine with Catalog=true", i, objs[i])
		}
		objs[i].Generation = 1
		names = append(names, objs[i].Name)
	}
	slices.Sort(names)
	wantNames := []string{
		"ci-optimize", "codegen-drift", "dead-code", "dead-links", "doc-drift",
		"dup-unifier", "flaky-tests", "kb-gaps", "renovate-red", "tests-coverage-gaps", "vuln-triage",
	}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("catalog routine names = %v, want %v", names, wantNames)
	}

	// Unbound: all 7 catalog Routine objects are accepted by Assemble and remain completely inert.
	unboundRepo := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, anrBindings)
	res, err := Assemble(file(t), append(slices.Concat(specPolicies(t), objs), unboundRepo))
	if err != nil {
		t.Fatalf("assemble unbound catalog routines: %v (refused: %+v)", err, res.Refused)
	}
	if len(res.Refused) != 0 {
		t.Fatalf("unexpected refusals for catalog routines: %+v", res.Refused)
	}
	rc := res.Config.RepositoryFor("Smana/ai-native-ref")
	if rc == nil || len(rc.ResolvedRoutines) != 0 {
		t.Fatalf("unbound catalog routines must stay inert, got %+v", rc)
	}

	// Explicitly binding two catalog routines resolves only those two.
	bound := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
	bound.Spec["routines"] = []any{
		map[string]any{"name": "dead-code", "mode": "pr", "cron": "0 3 * * 1", "probeWorkflow": "deadcode.yaml"},
		map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 4 * * 1"},
	}
	res2, err := Assemble(file(t), append(slices.Concat(specPolicies(t), objs), bound))
	if err != nil {
		t.Fatalf("assemble bound catalog routines: %v (refused: %+v)", err, res2.Refused)
	}
	if len(res2.Refused) != 0 {
		t.Fatalf("unexpected refusals with bound catalog routines: %+v", res2.Refused)
	}
	rc2 := res2.Config.RepositoryFor("Smana/ai-native-ref")
	if rc2 == nil || len(rc2.ResolvedRoutines) != 2 || rc2.ResolvedRoutines["dead-code"].ProbeWorkflow != "deadcode.yaml" {
		t.Fatalf("unexpected resolved routines: %+v", rc2)
	}
}

func TestAssembleUIBindingsAndDefinedTwice(t *testing.T) {
	validRT := routineObj(t, "dead-links", 3, true, `
workflow: quick
defaultPrompt: Fix dead links.
probe: {kind: dead-links, requireConsecutive: 2, maxFindings: 10}
requires: [oracleClass]
`)
	catalogRT := routineObj(t, "doc-drift", 2, true, `
workflow: standard
defaultPrompt: Check docs drift.
probe: {kind: none}
`)
	thirdRT := routineObj(t, "dead-code", 1, false, `
workflow: standard
defaultPrompt: Remove dead code.
probe: {kind: none}
`)
	uiMap := map[string][]config.RoutineBinding{
		"smana/ai-native-ref": {
			{Name: "doc-drift", Mode: config.RoutineModePropose, Cron: "0 4 * * 1"},
			{Name: "dead-code", Mode: config.RoutineModeDraft, Cron: "0 5 * * 1"},
		},
	}

	t.Run("UIWrite false ignores UIBindings completely", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, anrBindings)
		objs := append(specPolicies(t), validRT, catalogRT, thirdRT, repoObj)
		res, err := Assemble(file(t), objs, Options{UIWrite: false, UIBindings: uiMap})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Config.ServedRoutines) != 3 || !res.Config.ServedRoutines["dead-links"].Catalog || res.Config.ServedRoutines["dead-code"].Catalog {
			t.Fatalf("ServedRoutines = %+v", res.Config.ServedRoutines)
		}
		rc := res.Config.RepositoryFor("Smana/ai-native-ref")
		if len(rc.ResolvedRoutines) != 0 || len(rc.UIRoutines) != 0 || len(res.RoutineBindings) != 0 {
			t.Fatalf("UIBindings must be ignored when UIWrite=false: resolved=%+v ui=%+v outcomes=%+v", rc.ResolvedRoutines, rc.UIRoutines, res.RoutineBindings)
		}
	})

	t.Run("UIWrite true merges into Repository with nil spec.routines", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 1, anrBindings)
		delete(repoObj.Spec, "routines")
		objs := append(specPolicies(t), validRT, catalogRT, thirdRT, repoObj)
		res, err := Assemble(file(t), objs, Options{UIWrite: true, UIBindings: uiMap})
		if err != nil {
			t.Fatal(err)
		}
		rc := res.Config.RepositoryFor("Smana/ai-native-ref")
		if len(rc.ResolvedRoutines) != 2 || rc.ResolvedRoutines["doc-drift"].Mode != config.RoutineModePropose || rc.ResolvedRoutines["dead-code"].Mode != config.RoutineModeDraft {
			t.Fatalf("resolved routines = %+v", rc.ResolvedRoutines)
		}
		if !rc.UIRoutines["doc-drift"] || !rc.UIRoutines["dead-code"] || rc.UIRoutines["dead-links"] {
			t.Fatalf("UIRoutines = %+v", rc.UIRoutines)
		}
	})

	t.Run("DefinedTwice refuses UI collision with GitOps routines and schedules without overwriting or falling back", func(t *testing.T) {
		repoObj := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
		repoObj.Spec["schedules"] = []any{
			map[string]any{"name": "dead-code", "cron": "0 6 * * 1", "text": "Remove dead code."},
		}
		repoObj.Spec["routines"] = []any{
			map[string]any{"name": "doc-drift", "mode": "pr", "cron": "0 2 * * 1"},
		}
		objs := append(specPolicies(t), validRT, catalogRT, thirdRT, repoObj)
		prev := map[BindingKey]config.ResolvedRoutine{
			{Repository: "ai-native-ref", Name: "doc-drift"}: {Name: "doc-drift", Mode: config.RoutineModePropose, Cron: "0 9 * * 1"},
			{Repository: "ai-native-ref", Name: "dead-code"}: {Name: "dead-code", Mode: config.RoutineModePR, Cron: "0 9 * * 1"},
		}
		collideUI := map[string][]config.RoutineBinding{
			"smana/ai-native-ref": {
				{Name: "doc-drift", Mode: config.RoutineModeDraft, Cron: "0 4 * * 1"},
				{Name: "dead-code", Mode: config.RoutineModeDraft, Cron: "0 5 * * 1"},
				{Name: "dead-links", Mode: config.RoutineModePR, Cron: "0 7 * * *", OracleClass: "dead-links"},
			},
		}
		res, err := Assemble(file(t), objs, Options{UIWrite: true, UIBindings: collideUI, LastResolvedRoutines: prev})
		if err != nil {
			t.Fatalf("Assemble failed: %v", err)
		}
		rc := res.Config.RepositoryFor("Smana/ai-native-ref")
		// GitOps doc-drift stays intact (pr, 0 2 * * 1), NOT overwritten by UI draft.
		if rc.ResolvedRoutines["doc-drift"].Mode != config.RoutineModePR || rc.ResolvedRoutines["doc-drift"].Cron != "0 2 * * 1" {
			t.Fatalf("GitOps doc-drift overwritten: %+v", rc.ResolvedRoutines["doc-drift"])
		}
		// Non-colliding UI dead-links resolves and is marked UI-owned.
		if rc.ResolvedRoutines["dead-links"].Mode != config.RoutineModePR || !rc.UIRoutines["dead-links"] || rc.UIRoutines["doc-drift"] {
			t.Fatalf("resolved=%+v ui=%+v", rc.ResolvedRoutines, rc.UIRoutines)
		}
		// Both colliding UI bindings produce DefinedTwice outcomes with Served=false.
		var dupReasons []string
		for _, o := range res.RoutineBindings {
			if !o.Accepted && o.Reason == config.ReasonDefinedTwice && !o.Served {
				dupReasons = append(dupReasons, o.Name)
			}
		}
		slices.Sort(dupReasons)
		if !slices.Equal(dupReasons, []string{"dead-code", "doc-drift"}) {
			t.Fatalf("DefinedTwice outcomes = %v, all outcomes = %+v", dupReasons, res.RoutineBindings)
		}
	})
}

// A routine whose workflow always runs the tester needs merge.contractCheck, its own or mergeDefaults': without one,
// every task of it would end contract_check_unset.
func TestARoutineThatAlwaysTestsNeedsAContractCheck(t *testing.T) {
	var base map[string]any
	if err := yaml.Unmarshal(file(t), &base); err != nil {
		t.Fatal(err)
	}
	workflows, _ := base["workflows"].(map[string]any)
	if workflows == nil {
		workflows = map[string]any{}
		base["workflows"] = workflows
	}
	workflows["tdd"] = map[string]any{"budget": "standard", "stages": []any{
		map[string]any{"role": "tester"}, map[string]any{"role": "implementer"}, map[string]any{"role": "reviewer", "maxRounds": 2}}}
	raw, err := yaml.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	const want = "routine tidy: workflow tdd always runs the tester: set merge.contractCheck"
	assembled := func(t *testing.T, workflow, mode, check string, opts Options) (Result, *RoutineOutcome) {
		t.Helper()
		rt := routineObj(t, "tidy", 1, false, "workflow: "+workflow+"\ndefaultPrompt: Tidy.\nprobe: {kind: none}\n")
		o := boundRepo(t, "ai-native-ref", "Smana/ai-native-ref", 2, anrBindings)
		merge := o.Spec["merge"].(map[string]any)
		delete(merge, "contractCheck")
		if check != "" {
			merge["contractCheck"] = check
		}
		o.Spec["routines"] = []any{map[string]any{"name": "tidy", "mode": mode, "cron": "0 4 * * 1"}}
		r, err := Assemble(raw, append(specPolicies(t), rt, o), opts)
		if err != nil || refused(r, KindRepository, "ai-native-ref") != "" {
			t.Fatalf("the Repository is not served: %v %+v", err, r.Refused)
		}
		return r, routineOutcome(r, "ai-native-ref", "tidy")
	}
	for name, tc := range map[string]struct {
		workflow, mode, check string
		ok                    bool
	}{
		"no check":                      {"tdd", "pr", "", false},
		"a check":                       {"tdd", "pr", "contract", true},
		"a workflow without a tester":   {"standard", "pr", "", true},
		"propose, which writes nothing": {"tdd", "propose", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			_, ro := assembled(t, tc.workflow, tc.mode, tc.check, Options{})
			if ro == nil || ro.Accepted != tc.ok || ro.Served != tc.ok || (!tc.ok && !strings.Contains(ro.Message, want)) {
				t.Fatalf("outcome %+v", ro)
			}
		})
	}
	t.Run("the last resolved routine is not put back", func(t *testing.T) {
		first, _ := assembled(t, "tdd", "pr", "contract", Options{})
		if _, ro := assembled(t, "tdd", "pr", "", Options{LastResolvedRoutines: first.ResolvedRoutines}); ro.Accepted || ro.Served {
			t.Fatalf("outcome %+v", ro)
		}
	})
}
