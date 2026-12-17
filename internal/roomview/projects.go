// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
)

// Projects writes the project index, one row per project in the order GET /api/projects gave:
// its title, the repositories its visible members span, the closed members over the visible
// ones, what needs the caller, the open members, and last the id that --project takes. A title
// is GitHub's text and is made inert as a task's title is.
func Projects(w io.Writer, rows []projectwire.Row, o Options) error {
	md := o.Format == Markdown
	open, needs := 0, 0
	for _, r := range rows {
		if r.State != "closed" {
			open++
		}
		needs += r.NeedsYou
	}
	head := fmt.Sprintf("Projects · %d open", open)
	if md {
		head = fmt.Sprintf("**Projects** · %d open", open)
	}
	if needs > 0 {
		head += fmt.Sprintf(" · %d need you", needs)
	}
	var b strings.Builder
	b.WriteString(head + "\n")
	if len(rows) > 0 {
		b.WriteString("\n")
		cols := []string{"Project", "Repositories", "Progress", "Needs you", "Open", "ID"}
		table := make([][]string, 0, len(rows))
		for _, r := range rows {
			table = append(table, projectRow(r, md))
		}
		if md {
			writeTable(&b, cols, table)
		} else {
			writeColumns(&b, cols, table, o.Format == TextColor)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func projectRow(r projectwire.Row, md bool) []string {
	dash := "-"
	if md {
		dash = "—"
	}
	title := dash
	switch {
	case clean(r.Title) != "" && md:
		title = escapeTitle(r.Title, true)
	case clean(r.Title) != "":
		title = clean(r.Title)
	}
	if r.State == "closed" {
		title += " (closed)"
	}
	needs := dash
	if r.NeedsYou > 0 {
		needs = strconv.Itoa(r.NeedsYou)
	}
	id := clean(r.ID)
	if md {
		id = code(r.ID, true)
	}
	return []string{title, strconv.Itoa(r.Repositories), strconv.Itoa(r.Progress.Done) + "/" + strconv.Itoa(r.Progress.Total),
		needs, strconv.Itoa(r.Open), id}
}
