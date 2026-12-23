// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
)

const policyConfig = "testdata/policy-factory.yaml"

func policyRepo(t *testing.T) string {
	t.Helper()
	c, err := config.Load(policyConfig)
	if err != nil {
		t.Fatal(err)
	}
	return c.Repos()[0].Name
}

// boundManifests is cloud-native-ref served from its bindings: a config file without its
// repositories, and the manifests serving the repository.
func boundManifests(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../factory/resources/testdata/file.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var base map[string]any
	if err := yaml.Unmarshal(raw, &base); err != nil {
		t.Fatal(err)
	}
	delete(base, "repositories")
	if raw, err = yaml.Marshal(base); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "factory.yaml")
	if err := os.WriteFile(cfg, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"--config", cfg, "--manifests", "../factory/mergepolicy/testdata/bound-cloud-native-ref.yaml", "--repository", "Smana/cloud-native-ref"}
}

// B15, B16: export writes the bound repository's file in the binding shape, and check proves it
// equivalent to the bindings the factory serves.
func TestPolicyExportThenCheck(t *testing.T) {
	args := boundManifests(t)
	var out, errOut bytes.Buffer
	m := Maku{Dir: t.TempDir(), Out: &out, Err: &errOut}
	if err := m.run(t.Context(), append([]string{"policy", "export"}, args...)); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "mergePolicies:") || strings.Contains(out.String(), "classes:") {
		t.Fatalf("%s", out.String())
	}
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := m.run(t.Context(), append(append([]string{"policy", "check"}, args...), file)); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "equivalent") {
		t.Fatalf("%s", out.String())
	}
}

// validate answers whether the file is one the factory serves; only check also asks that it changes
// nothing, which is for a migration. An edit is why a person validates.
func TestPolicyValidateAcceptsAnEdit(t *testing.T) {
	args := boundManifests(t)
	var out, errOut bytes.Buffer
	m := Maku{Dir: t.TempDir(), Out: &out, Err: &errOut}
	run := func(verb string, body []byte, extra ...string) (string, error) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "maku.yaml")
		if err := os.WriteFile(file, body, 0o600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		err := m.run(t.Context(), append(append(append([]string{"policy", verb}, extra...), args...), file))
		return out.String(), err
	}
	if err := m.run(t.Context(), append([]string{"policy", "export"}, args...)); err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	if err := yaml.Unmarshal(out.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	first := f["mergePolicies"].([]any)[0].(map[string]any)
	first["maxPerDay"] = 1
	edited, _ := yaml.Marshal(f)
	if got, err := run("validate", edited); err != nil || !strings.HasSuffix(got, "valid\n") {
		t.Errorf("validate refuses an edit: %v\n%s", err, got)
	}
	if _, err := run("validate", edited, "--output", "json"); err != nil {
		t.Errorf("validate --output json refuses an edit: %v", err)
	}
	if _, err := run("check", edited); err == nil || !strings.Contains(err.Error(), "not equivalent") {
		t.Errorf("check accepts an edit: %v", err)
	}
	first["maxPerDya"] = 1
	typo, _ := yaml.Marshal(f)
	if _, err := run("validate", typo); err == nil {
		t.Error("validate accepts a typo")
	}
	delete(first, "maxPerDya")
	first["name"] = "no-such-policy"
	unbound, _ := yaml.Marshal(f)
	if got, err := run("validate", unbound); err == nil {
		t.Errorf("validate accepts a binding that names no policy:\n%s", got)
	}
}

// validate refuses a file whose binding the factory would refuse, printed as lines or as JSON, so that a
// script reads the answer from the exit status or from "valid".
func TestPolicyValidateRefusesARefusedBinding(t *testing.T) {
	args := boundManifests(t)
	served, err := os.ReadFile(args[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(args[1], append(served, "mergeGuardrails: {maxPerDay: 1}\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	for reason, binding := range map[string]string{
		"MissingRef":        "{name: foo, mode: shadow}",
		"GuardrailMismatch": "{name: docs-links, mode: shadow, holdoutChecks: ['Check the documentation links 🔗'], maxPerDay: 2}",
	} {
		file := filepath.Join(t.TempDir(), "maku.yaml")
		body := "factory: aws-0\nmergePolicies:\n" +
			"  - {name: revert, mode: shadow, holdoutChecks: ['Check the documentation links 🔗']}\n  - " + binding + "\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"text", "json"} {
			var out bytes.Buffer
			cmd := append([]string{"policy", "validate"}, args...)
			if format == "json" {
				cmd = append(cmd, "--output", "json")
			}
			err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), append(cmd, file))
			if err == nil || !strings.Contains(err.Error(), "1 binding(s) refused") {
				t.Errorf("%s, %s: got %v", reason, format, err)
			}
			if !strings.Contains(out.String(), reason) {
				t.Errorf("%s, %s: the reason is not printed:\n%s", reason, format, out.String())
			}
			if format != "json" {
				continue
			}
			var got struct{ Valid *bool }
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Valid == nil || *got.Valid {
				t.Errorf("%s: valid is not false (%v):\n%s", reason, err, out.String())
			}
		}
	}
}

// A repository served from the per-repository shape is migrated before its file binds policies.
func TestPolicyExportRefusesALegacyServedRepository(t *testing.T) {
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), []string{"policy", "export", "--config", policyConfig, "--repository", policyRepo(t)})
	if err == nil || !strings.Contains(err.Error(), "migrate the repository first: maku config migrate") {
		t.Fatalf("got %v", err)
	}
}

// check prints the bindings that do not resolve and the deprecations; the file stays valid, and a
// refused binding is a divergence.
func TestPolicyCheckPrintsTheBindingErrors(t *testing.T) {
	args := boundManifests(t)
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	body := "factory: aws-0\nmergePolicies:\n" +
		"  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}\n" +
		"  - {name: revert, mode: shadow, holdoutChecks: ['Check the documentation links 🔗']}\n" +
		"  - {name: foo, mode: shadow}\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), append(append([]string{"policy", "check"}, args...), file))
	if err == nil || !strings.Contains(err.Error(), "foo: refused, MissingRef") {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(out.String(), "binding foo: MissingRef: the factory serves no MergePolicy foo") {
		t.Fatalf("%s", out.String())
	}
}

// B8, Q13: check refuses a file in the removed classes shape, naming the way out.
func TestPolicyCheckRefusesTheClassesShape(t *testing.T) {
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, []byte("factory: aws-0\nclasses: {docs-links: {mode: live, author: agents, harness: plain}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), []string{"policy", "check", "--config", policyConfig, "--repository", policyRepo(t), file})
	if err == nil || !strings.Contains(err.Error(), "write mergePolicies with maku policy export") {
		t.Fatalf("got %v", err)
	}
}

func TestPolicyCheckNamesWhatIsWrong(t *testing.T) {
	repo := policyRepo(t)
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, []byte("factory: aws-0\nmergePolicies: [{name: docs-links, mode: live}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), []string{"policy", "check", "--config", policyConfig, "--repository", repo, file})
	if err == nil || !strings.Contains(err.Error(), "revert") {
		t.Fatalf("got %v", err)
	}
}

func TestPolicyRefusesAnUnlistedRepository(t *testing.T) {
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), []string{"policy", "export", "--config", policyConfig, "--repository", "o/nope"})
	if err == nil || !strings.Contains(err.Error(), "not listed") {
		t.Fatalf("got %v", err)
	}
}

// check is for a repository's own CI: a file naming another factory gives the repository away.
func TestPolicyCheckRefusesAnotherFactory(t *testing.T) {
	repo := policyRepo(t)
	file := filepath.Join(t.TempDir(), "agent-factory.yaml")
	if err := os.WriteFile(file, []byte("factory: gcp-0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Maku{Dir: t.TempDir(), Out: &out, Err: &out}.run(t.Context(), []string{"policy", "check", "--config", policyConfig, "--repository", repo, file})
	if err == nil || !strings.Contains(err.Error(), "gcp-0") || !strings.Contains(err.Error(), "aws-0") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(out.String(), "equivalent") {
		t.Fatalf("%s", out.String())
	}
}
