// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/resources"
)

// tunedWorkflows tune quick and careful, leave standard alone and add a workflow of the platform's own.
const tunedWorkflows = `
quick: {budget: light}
careful:
  models: {reviewer: tier-frontier}
  effort: {scoper: low}
  overrides: {implementer: {judge: none}}
mine:
  budget: light
  stages: [{role: implementer}]
`

// workflowShow runs maku workflow show on a machine where maku is not configured, over ai-native-ref's objects with
// tunedWorkflows added and no loops.
func workflowShow(t *testing.T, args ...string) (string, error) {
	t.Helper()
	objects := splitANR(t, func(objs []resources.Object) {
		for i := range objs {
			if objs[i].Kind != resources.KindFactory {
				continue
			}
			workflows := objs[i].Spec["workflows"].(map[string]any)
			if err := yaml.Unmarshal([]byte(tunedWorkflows), &workflows); err != nil {
				t.Fatal(err)
			}
			delete(objs[i].Spec, "loops")
		}
	})
	var out bytes.Buffer
	args = append(append([]string{"workflow", "show"}, args...), "--config", anrResidual(t), objects)
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), args)
	return out.String(), err
}

// WS1, WS2: each setting of a workflow, its value, and whether it is the platform's or Maku's.
func TestMakuWorkflowShow(t *testing.T) {
	out, err := workflowShow(t, "careful")
	if err != nil {
		t.Fatal(err)
	}
	want := `careful, up to $13.60
  description                Planned first, judged before review. For wide or unclear tasks.   shipped
  budget                     frontier                                shipped
  stepUp                     none                                    shipped
  models.reviewer            tier-frontier                           yours
  effort.scoper              low                                     yours
  stages                     scoper, tester, implementer, reviewer   shipped
  scoper.split.maxParts      4                                       shipped
  scoper.gate.when           plan-first                              shipped
  tester.when                repository.testFirst                    shipped
  implementer.checks         true                                    shipped
  implementer.search         true                                    shipped
  implementer.stall          true                                    shipped
  implementer.judge          none                                    yours
  reviewer.maxRounds         2                                       shipped
  loops.default.stallSteps   80                                      shipped
`
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}

	if out, err = workflowShow(t); err != nil {
		t.Fatal(err)
	}
	var heads []string
	for _, l := range strings.Split(out, "\n") {
		if l != "" && !strings.HasPrefix(l, " ") {
			heads = append(heads, l)
		}
	}
	// A workflow's budget only raises what a task may spend: with a light one, quick and mine say what standard says.
	if got := strings.Join(heads, "; "); got != "quick, up to $5.10; standard, up to $5.10; careful, up to $13.60; checked, up to $5.10; mine, up to $5.10; plain, up to $5.10" {
		t.Errorf("with no name: %s\n%s", got, out)
	}

	// A relative manifest path with no dot or slash (such as "manifests") is treated as a manifest, not a workflow name.
	work := t.TempDir()
	objects := splitANR(t, nil)
	raw, err := os.ReadFile(objects)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "manifests"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	residual := anrResidual(t)
	t.Chdir(work)
	var fileOut bytes.Buffer
	if err := (Maku{Dir: t.TempDir(), Out: &fileOut, Err: &fileOut}).run(t.Context(), []string{"workflow", "show", "--config", residual, "manifests"}); err != nil {
		t.Fatalf("extensionless manifest file: %v\n%s", err, &fileOut)
	}
	if !strings.Contains(fileOut.String(), "careful, up to $13.60") {
		t.Errorf("extensionless manifest file output:\n%s", &fileOut)
	}
}

// WS2: --since prints only what an upgrade from that release changes in the settings taken from Maku.
func TestMakuWorkflowShowSince(t *testing.T) {
	out, err := workflowShow(t, "--since", "v0.67.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "quick     stepUp        none -> standard  ") {
		t.Errorf("quick, which only sets a budget, gets its step-up back, and it is not said:\n%s", out)
	}
	const line = "careful   description   Scoped first, judged before review. For wide or unclear tasks. -> "
	if !strings.Contains(out, line) || strings.Contains(out, "implementer.judge") || strings.Contains(out, "mine") {
		t.Errorf("got\n%s\nwant %s...", out, line)
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.Contains(l, " -> ") || !strings.Contains(l, "   shipped, changed in v0.") {
			t.Errorf("line %q", l)
		}
	}
	if out, err = workflowShow(t, "mine", "--since", "v0.67.0"); err != nil || out != "Nothing you take from the shipped workflows changed since v0.67.0.\n" {
		t.Errorf("a workflow of the platform's own: %v\n%s", err, out)
	}
}

// A loops row that still replaces a shipped workflow is said where the platform checks its files, not in the log alone.
func TestALoopsRowThatReplacesAWorkflowIsSaid(t *testing.T) {
	objects := splitANR(t, func(objs []resources.Object) {
		for i := range objs {
			if objs[i].Kind == resources.KindFactory {
				delete(objs[i].Spec["workflows"].(map[string]any), "careful")
				objs[i].Spec["loops"] = map[string]any{"careful": map[string]any{"judge": "none"}}
			}
		}
	})
	const want = "warning: loops.careful replaces the shipped careful workflow, which loses "
	for _, args := range [][]string{{"config", "validate"}, {"workflow", "show", "careful"}} {
		var out bytes.Buffer
		if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), append(args, "--config", anrResidual(t), objects)); err != nil {
			t.Fatal(err)
		}
		if strings.Count(out.String(), want) != 1 {
			t.Errorf("maku %s says\n%s\nwant %q once", strings.Join(args, " "), &out, want)
		}
	}
	var out bytes.Buffer
	if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), []string{"workflow", "show", "quick", "--config", anrResidual(t), objects}); err != nil || strings.Contains(out.String(), "warning") {
		t.Errorf("quick is not replaced: %v\n%s", err, &out)
	}
}

func TestMakuWorkflowShowRefuses(t *testing.T) {
	dir := t.TempDir()
	missing, orphan := filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "orphan.yaml")
	if err := os.WriteFile(orphan, []byte(orphanPolicy), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"an unknown workflow":          {[]string{"deep"}, `workflow show: no workflow is called "deep": quick, standard, careful, checked, mine, plain`},
		"a release it does not know":   {[]string{"--since", "v0.60.0"}, "workflow show: the shipped workflows are recorded from v0.67.0 on, and v0.60.0 is older: use --since v0.67.0"},
		"a manifest that is not there": {[]string{missing}, "workflow show: open " + missing},
		"one that the factory refuses": {[]string{orphan}, "workflow show: the factory would refuse:\nRepository/orphan: NotThisFactory"},
	} {
		t.Run(name, func(t *testing.T) {
			if out, err := workflowShow(t, tc.args...); err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s\n%s", err, tc.want, out)
			}
		})
	}
	var out bytes.Buffer
	if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out}).run(t.Context(), []string{"workflow", "show"}); err == nil || err.Error() != "workflow show: --config is required, the factory's config file" {
		t.Errorf("without --config: %v", err)
	}
}
