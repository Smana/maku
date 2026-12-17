// SPDX-License-Identifier: Apache-2.0

package resources

import "testing"

// A Factory's projects block reaches the config as the file's would: it is no catalogue key, so
// the Factory's value replaces the file's.
func TestAssembleFactorySetsProjects(t *testing.T) {
	spec := fileCatalogue(t)
	spec["projects"] = map[string]any{"label": "maku/project"}
	r, err := Assemble(file(t), []Object{{Kind: KindFactory, Name: "aws-0", Generation: 1, Spec: spec}})
	if err != nil {
		t.Fatal(err)
	}
	if reason := refused(r, KindFactory, "aws-0"); reason != "" {
		t.Fatalf("the Factory was refused: %s", reason)
	}
	if !r.Config.Projects.Enabled() || r.Config.Projects.Label != "maku/project" {
		t.Fatalf("projects = %+v", r.Config.Projects)
	}
}
