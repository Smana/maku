// SPDX-License-Identifier: Apache-2.0

package schemas_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"sigs.k8s.io/yaml"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/repopath"
)

const schemaBaseURL = "https://maku.build/schemas/v1alpha1/"

func loadSchemas(t *testing.T) map[string]*jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	names := []string{
		"agent-factory.schema.json",
		"agent-checks.schema.json",
		"routine.schema.json",
		"repository.schema.json",
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join("v1alpha1", name))
		if err != nil {
			t.Fatalf("read schema %s: %v", name, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("unmarshal schema %s: %v", name, err)
		}
		if err := c.AddResource(schemaBaseURL+name, doc); err != nil {
			t.Fatalf("add resource %s: %v", name, err)
		}
	}
	out := make(map[string]*jsonschema.Schema, len(names))
	for _, name := range names {
		sch, err := c.Compile(schemaBaseURL + name)
		if err != nil {
			t.Fatalf("compile schema %s: %v", name, err)
		}
		out[strings.TrimSuffix(name, ".schema.json")] = sch
	}
	return out
}

func TestStaticMirrorMatchesSchemas(t *testing.T) {
	entries, err := os.ReadDir("v1alpha1")
	if err != nil {
		t.Fatalf("readdir v1alpha1: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".schema.json") {
			continue
		}
		src, err := os.ReadFile(filepath.Join("v1alpha1", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		dstPath := filepath.Join("..", "website", "static", "schemas", "v1alpha1", e.Name())
		dst, err := os.ReadFile(dstPath)
		if err != nil {
			t.Fatalf("read static mirror %s: %v (run `go run ./hack/gen-schemas.go`)", dstPath, err)
		}
		if !bytes.Equal(src, dst) {
			t.Fatalf("static mirror %s drifted from schemas/v1alpha1/%s", dstPath, e.Name())
		}
	}
}

func TestCorpusParity(t *testing.T) {
	compiled := loadSchemas(t)

	parsers := map[string]func([]byte) error{
		"agent-factory": func(raw []byte) error {
			if fs := repofiles.Lint(map[string][]byte{repopath.OldFile: raw}, nil); len(fs) > 0 {
				return fmt.Errorf("%s: %s", fs[0].Code, fs[0].Message)
			}
			return nil
		},
		"agent-checks": func(raw []byte) error {
			_, err := repofiles.ValidateChecks(raw)
			return err
		},
		"routine": func(raw []byte) error {
			var rt factoryv1.Routine
			if err := yaml.UnmarshalStrict(raw, &rt); err != nil {
				return err
			}
			if rt.Spec.DefaultPrompt == "" {
				return errors.New("spec.defaultPrompt is required")
			}
			return nil
		},
		"repository": func(raw []byte) error {
			var repo factoryv1.Repository
			if err := yaml.UnmarshalStrict(raw, &repo); err != nil {
				return err
			}
			if !strings.Contains(repo.Spec.Repository, "/") {
				return errors.New("spec.repository must be owner/name")
			}
			return nil
		},
	}

	for name, parse := range parsers {
		sch := compiled[name]
		if sch == nil {
			t.Fatalf("missing compiled schema for %s", name)
		}
		for _, verdict := range []string{"accept", "refuse"} {
			wantAccept := verdict == "accept"
			dir := filepath.Join("testdata", name, verdict)
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("readdir %s: %v", dir, err)
			}
			if len(entries) == 0 {
				t.Fatalf("no fixtures in %s", dir)
			}
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
					continue
				}
				t.Run(name+"/"+verdict+"/"+e.Name(), func(t *testing.T) {
					raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
					if err != nil {
						t.Fatal(err)
					}
					schemaErr := validateSchema(sch, raw)
					parserErr := parse(raw)
					if (schemaErr == nil) != wantAccept {
						t.Errorf("schema verdict: err=%v, want accept=%v", schemaErr, wantAccept)
					}
					if (parserErr == nil) != wantAccept {
						t.Errorf("parser verdict: err=%v, want accept=%v", parserErr, wantAccept)
					}
				})
			}
		}
	}
}

func TestRepoOwnFilesValidate(t *testing.T) {
	compiled := loadSchemas(t)
	for _, tc := range []struct {
		schema string
		path   string
		key    string
	}{
		{"agent-factory", filepath.Join("..", ".github", "agent-factory.yaml"), repopath.OldFile},
		{"agent-checks", filepath.Join("..", ".github", "agent-checks.yaml"), repofiles.ChecksPath},
	} {
		t.Run(tc.schema, func(t *testing.T) {
			raw, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateSchema(compiled[tc.schema], raw); err != nil {
				t.Errorf("schema rejected %s: %v", tc.path, err)
			}
			if fs := repofiles.Lint(map[string][]byte{tc.key: raw}, nil); len(fs) > 0 {
				t.Errorf("repofiles.Lint rejected %s: %+v", tc.path, fs)
			}
		})
	}
}

func validateSchema(sch *jsonschema.Schema, rawYAML []byte) error {
	j, err := yaml.YAMLToJSONStrict(rawYAML)
	if err != nil {
		return err
	}
	var inst any
	dec := json.NewDecoder(bytes.NewReader(j))
	dec.UseNumber()
	if err := dec.Decode(&inst); err != nil {
		return err
	}
	return sch.Validate(inst)
}
