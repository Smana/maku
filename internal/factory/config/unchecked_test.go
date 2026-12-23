// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
)

// CS2 for the classes the config file declares: no binding serves them, so the parse does.
func TestALiveUncheckedConfigClassIsServedInShadow(t *testing.T) {
	c, err := Parse([]byte(withClasses(t, "docs-links: {live: true}\n  revert: {shadow: true}\n"+
		"  docs: {live: true, allowedFiles: ['^docs/.+\\.md$']}\n  alerts: {live: true, allowedFiles: ['^observability/.+\\.yaml$']}")))
	if err != nil {
		t.Fatal(err)
	}
	rc := c.RepositoryFor("Smana/cloud-native-ref")
	if cl := rc.Classes["alerts"]; cl.Live || !cl.Shadow {
		t.Fatalf("alerts served %+v", cl)
	}
	if !rc.Classes["docs"].Live || !rc.Classes["docs-links"].Live {
		t.Fatalf("a prose class and a shaped one stay live: %+v", rc.Classes)
	}
	if !slices.Equal(rc.Unchecked, []string{"alerts"}) || !slices.ContainsFunc(c.Warnings, func(w string) bool {
		return strings.Contains(w, "class alerts") && strings.Contains(w, "served in shadow")
	}) {
		t.Fatalf("held %v, warnings %v", rc.Unchecked, c.Warnings)
	}
	// The message says every way out, the prose one by its whole list.
	said := c.Warnings[slices.IndexFunc(c.Warnings, func(w string) bool { return strings.Contains(w, "class alerts") })]
	for _, way := range append([]string{"plan and tests", "diffShape"}, proseSuffixes...) {
		if !strings.Contains(said, way) {
			t.Fatalf("no %q in %q", way, said)
		}
	}
}
