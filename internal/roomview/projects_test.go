// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
)

func projectRows() []projectwire.Row {
	return []projectwire.Row{
		{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412", Repository: "acme/platform", Issue: 412,
			State: "open", Repositories: 2, Progress: projectwire.Progress{Done: 3, Total: 7}, NeedsYou: 2, Open: 4},
		{ID: "n5h7c4sb", Title: "Billing export", URL: "https://github.com/acme/billing/issues/9", Repository: "acme/billing", Issue: 9,
			State: "open", Repositories: 1, Progress: projectwire.Progress{Done: 0, Total: 0}},
		{ID: "m4g7b3ra", Title: "Audit log", URL: "https://github.com/acme/platform/issues/300", Repository: "acme/platform", Issue: 300,
			State: "closed", Repositories: 1, Progress: projectwire.Progress{Done: 5, Total: 5}},
	}
}

func projects1(t *testing.T, rows []projectwire.Row, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := Projects(&b, rows, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProjectsGolden(t *testing.T) {
	md := projects1(t, projectRows(), Options{Format: Markdown, Now: now, Rooms: rooms})
	golden(t, "projects.md", md)
	golden(t, "projects.txt", projects1(t, projectRows(), textOpts(now)))
	assertInert(t, md, rooms, nil)
}

func TestProjectsView(t *testing.T) {
	text := projects1(t, projectRows(), textOpts(now))
	for _, want := range []string{
		"Projects · 2 open · 2 need you\n",
		"PROJECT", "REPOSITORIES", "PROGRESS", "NEEDS YOU", "OPEN", "ID",
		"SSO for tenants", "3/7", "k3f7a2qz",
		"Audit log (closed)", "5/5",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text view lacks %q:\n%s", want, text)
		}
	}
	if got := projects1(t, nil, textOpts(now)); got != "Projects · 0 open\n" {
		t.Fatalf("no project: %q", got)
	}
}

// A title is GitHub's text: it cannot break the table, start a link or carry a control sequence.
func TestProjectsViewKeepsATitleInert(t *testing.T) {
	rows := []projectwire.Row{{ID: "k3f7a2qz", Title: "a | b [x](https://evil.example) \x1b[2J<b>", State: "open"}}
	md := projects1(t, rows, Options{Format: Markdown, Now: now, Rooms: rooms})
	assertInert(t, md, rooms, nil)
	if text := projects1(t, rows, textOpts(now)); strings.ContainsRune(text, '\x1b') {
		t.Fatalf("the text view carries an escape sequence: %q", text)
	}
	if lines := strings.Split(strings.TrimRight(md, "\n"), "\n"); len(lines) != 5 {
		t.Fatalf("a hostile title changed the table's shape: %d lines\n%s", len(lines), md)
	}
}
