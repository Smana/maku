// SPDX-License-Identifier: Apache-2.0

package learningmigrations

import (
	"strings"
	"testing"
)

func TestFilesListsOrderedSchemaMigrations(t *testing.T) {
	files, err := Files()
	if err != nil {
		t.Fatalf("Files(): %v", err)
	}
	if len(files) == 0 {
		t.Fatal("expected at least one learning migration file")
	}
	prev := ""
	for _, f := range files {
		if f.Version == "" || f.Version <= prev {
			t.Fatalf("non-increasing version %q after %q (%s)", f.Version, prev, f.Name)
		}
		prev = f.Version
		var sqlOnly strings.Builder
		for line := range strings.Lines(f.Body) {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				sqlOnly.WriteString(line)
			}
		}
		stmt := sqlOnly.String()
		if strings.Contains(stmt, "rooms_broker") || strings.Contains(stmt, "rooms_retention") || strings.Contains(stmt, "public.events") {
			t.Fatalf("learning migration %s must not touch rooms roles or public.events (A2)", f.Name)
		}
	}
}
