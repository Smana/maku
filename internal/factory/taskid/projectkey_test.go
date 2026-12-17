// SPDX-License-Identifier: Apache-2.0

package taskid

import "testing"

// A project's id is in URLs, arguments and other objects' status: pinned, as every name is.
func TestProjectKeyIsPinned(t *testing.T) {
	for name, tc := range map[string]struct {
		repo    string
		issue   int
		key, id string
	}{
		"the umbrella's repository and number": {"acme/platform", 412, "github:project:acme/platform#412", "zrhrt6hq"},
		"another repository, another id":       {"Smana/cloud-native-ref", 2112, "github:project:Smana/cloud-native-ref#2112", "peu4fog3"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ProjectKey(tc.repo, tc.issue); got != tc.key || Name(got) != tc.id {
				t.Fatalf("ProjectKey = %q, Name = %q, want %q and %q", got, Name(got), tc.key, tc.id)
			}
		})
	}
	// An umbrella and a task on the same issue never share a name.
	if Name(ProjectKey("acme/platform", 412)) == Name(IssueKey("acme/platform", 412, 1)) {
		t.Fatal("a project and its issue's task share a name")
	}
}
