// SPDX-License-Identifier: Apache-2.0

//go:build ignore

// Command gen-schemas extracts JSON Schema (draft 2020-12) documents for CRD-backed
// factory manifests (Routine, Repository) from config/crd/ into schemas/v1alpha1/ and
// mirrors all schemas/v1alpha1/*.schema.json files into website/static/schemas/v1alpha1/.
// Run via `task crd:gen`; `task crd:check` fails on drift.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

const (
	draft202012 = "https://json-schema.org/draft/2020-12/schema"
	baseID      = "https://maku.build/schemas/v1alpha1/"
	schemasDir  = "schemas/v1alpha1"
	staticDir   = "website/static/schemas/v1alpha1"
)

type crdSpec struct {
	crdPath    string
	schemaFile string
	kind       string
	docURL     string
	annotate   func(root map[string]any)
}

func main() {
	crds := []crdSpec{
		{
			crdPath:    "config/crd/maku.ogenki.io_routines.yaml",
			schemaFile: "routine.schema.json",
			kind:       "Routine",
			docURL:     "https://maku.build/docs/reference/config/#the-routine-crd",
		},
		{
			crdPath:    "config/crd/maku.ogenki.io_repositories.yaml",
			schemaFile: "repository.schema.json",
			kind:       "Repository",
			docURL:     "https://maku.build/docs/reference/config/#keys",
			annotate: func(root map[string]any) {
				appendDesc(root, []string{"properties", "spec", "properties", "routines"},
					"See https://maku.build/docs/reference/config/#the-routine-crd.")
				appendDesc(root, []string{"properties", "spec", "properties", "workflow"},
					"See https://maku.build/docs/reference/config/#loops.")
			},
		},
	}

	if err := os.MkdirAll(schemasDir, 0o755); err != nil {
		fail(err)
	}
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		fail(err)
	}

	for _, c := range crds {
		out, err := extractCRD(c)
		if err != nil {
			fail(fmt.Errorf("%s: %w", c.crdPath, err))
		}
		dst := filepath.Join(schemasDir, c.schemaFile)
		if err := os.WriteFile(dst, out, 0o644); err != nil { //nolint:gosec // published schema
			fail(err)
		}
	}

	entries, err := os.ReadDir(schemasDir)
	if err != nil {
		fail(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".schema.json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(schemasDir, e.Name()))
		if err != nil {
			fail(err)
		}
		if err := os.WriteFile(filepath.Join(staticDir, e.Name()), raw, 0o644); err != nil { //nolint:gosec // published static schema
			fail(err)
		}
		if e.Name() != "maku.schema.json" {
			continue
		}
		// Its address before the rename, which editors still fetch: until v0.80.
		old := strings.Replace(string(raw), baseID+"maku.schema.json", baseID+"agent-factory.schema.json", 1)
		if err := os.WriteFile(filepath.Join(staticDir, "agent-factory.schema.json"), []byte(old), 0o644); err != nil { //nolint:gosec // published static schema
			fail(err)
		}
	}
}

func extractCRD(c crdSpec) ([]byte, error) {
	raw, err := os.ReadFile(c.crdPath)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	spec, _ := doc["spec"].(map[string]any)
	group, _ := spec["group"].(string)
	versions, _ := spec["versions"].([]any)
	var openAPI map[string]any
	for _, v := range versions {
		vm, _ := v.(map[string]any)
		if vm["name"] == "v1alpha1" {
			sc, _ := vm["schema"].(map[string]any)
			openAPI, _ = sc["openAPIV3Schema"].(map[string]any)
			break
		}
	}
	if openAPI == nil {
		return nil, fmt.Errorf("v1alpha1 openAPIV3Schema not found")
	}

	cleanNode(openAPI, "")
	openAPI["$schema"] = draft202012
	openAPI["$id"] = baseID + c.schemaFile
	openAPI["title"] = c.kind
	if d, _ := openAPI["description"].(string); d != "" {
		openAPI["description"] = strings.TrimSpace(d) + " See " + c.docURL + "."
	} else {
		openAPI["description"] = "See " + c.docURL + "."
	}
	openAPI["required"] = []string{"apiVersion", "kind", "metadata", "spec"}

	if props, ok := openAPI["properties"].(map[string]any); ok {
		if av, ok := props["apiVersion"].(map[string]any); ok {
			av["const"] = group + "/v1alpha1"
		}
		if kd, ok := props["kind"].(map[string]any); ok {
			kd["const"] = c.kind
		}
	}
	if c.annotate != nil {
		c.annotate(openAPI)
	}

	b, err := json.MarshalIndent(openAPI, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// cleanNode strips Kubernetes OpenAPI extensions and enforces additionalProperties: false on
// object schemas that declare explicit properties (except metadata and status).
func cleanNode(node map[string]any, name string) {
	for k := range node {
		if strings.HasPrefix(k, "x-kubernetes-") {
			delete(node, k)
		}
	}
	if props, ok := node["properties"].(map[string]any); ok {
		if name != "metadata" && name != "status" {
			if _, hasAP := node["additionalProperties"]; !hasAP {
				node["additionalProperties"] = false
			}
		}
		for pk, pv := range props {
			if pm, ok := pv.(map[string]any); ok {
				cleanNode(pm, pk)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		cleanNode(items, "")
	}
	if ap, ok := node["additionalProperties"].(map[string]any); ok {
		cleanNode(ap, "")
	}
}

func appendDesc(root map[string]any, path []string, suffix string) {
	cur := root
	for _, seg := range path {
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return
		}
		cur = next
	}
	if d, _ := cur["description"].(string); d != "" {
		cur["description"] = strings.TrimSpace(d) + " " + suffix
	} else {
		cur["description"] = suffix
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen-schemas:", err)
	os.Exit(1)
}
