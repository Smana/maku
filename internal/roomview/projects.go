// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/envelope"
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

// ProjectDetail writes one project's consolidated view (project/v1): title, progress, needs count,
// cost (omitted while any member is restricted), repository-grouped members with author, status or
// issue state, PR link, and room link, and a single footer line for restricted, unserved, and
// truncated counts when non-zero. All GitHub and member text is made inert.
func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
	c := &card{o: o}
	title := c.text(view.Title, false)
	if clean(view.Title) == "" {
		switch {
		case view.Repository != "" && view.Issue > 0:
			title = c.token(view.Repository, false) + "#" + strconv.Itoa(view.Issue)
		case view.ID != "":
			title = c.token(view.ID, false)
		default:
			title = "Project"
		}
	}
	head := c.bold(title)
	if view.State == "closed" {
		head += " (closed)"
	}
	head += fmt.Sprintf(" · %d of %d", view.Progress.Done, view.Progress.Total)
	switch {
	case view.NeedsYou == 1:
		head += " · 1 needs you"
	case view.NeedsYou > 1:
		head += fmt.Sprintf(" · %d need you", view.NeedsYou)
	}
	if view.Restricted == 0 && view.CostMicroUSD != nil && *view.CostMicroUSD > 0 {
		head += " · " + dollars(*view.CostMicroUSD)
	}
	c.line(head)

	var meta []string
	if view.Repository != "" && view.Issue > 0 {
		ref := c.token(view.Repository, false) + "#" + strconv.Itoa(view.Issue)
		meta = append(meta, c.url(ref, view.URL))
	}
	if id := clean(view.ID); id != "" {
		if c.md() {
			meta = append(meta, code(view.ID, false))
		} else {
			meta = append(meta, id)
		}
	}
	if len(meta) > 0 {
		c.line(strings.Join(meta, " · "))
	}

	for _, g := range view.Groups {
		c.line("")
		repo := c.token(g.Repository, false)
		if clean(g.Repository) == "" {
			repo = "-"
			if c.md() {
				repo = "—"
			}
		}
		c.line(c.head(repo))
		for _, m := range g.Members {
			c.line("- " + projectMemberLine(m, c))
		}
	}

	var footer []string
	if view.Restricted > 0 {
		footer = append(footer, fmt.Sprintf("%d restricted", view.Restricted))
	}
	if view.Unserved > 0 {
		footer = append(footer, fmt.Sprintf("%d unserved", view.Unserved))
	}
	if view.Truncated > 0 {
		footer = append(footer, fmt.Sprintf("%d truncated", view.Truncated))
	}
	if len(footer) > 0 {
		c.line("")
		c.line(strings.Join(footer, " · "))
	}

	_, err := io.WriteString(w, c.b.String())
	return err
}

func projectMemberLine(m projectwire.Member, c *card) string {
	var subject []string
	if m.Issue > 0 {
		subject = append(subject, "#"+strconv.Itoa(m.Issue))
	}
	if clean(m.Title) != "" {
		subject = append(subject, c.text(m.Title, false))
	}
	parts := []string{}
	if len(subject) > 0 {
		parts = append(parts, strings.Join(subject, " "))
	}
	if a := projectMemberAuthor(m.Author, c); a != "" {
		parts = append(parts, a)
	}
	if st := projectMemberStatus(m, c); st != "" {
		parts = append(parts, st)
	}
	var prs []string
	for _, pr := range m.PullRequests {
		if pr.Number > 0 {
			prs = append(prs, c.url("PR #"+strconv.Itoa(pr.Number), pr.URL))
		}
	}
	if len(prs) > 0 {
		parts = append(parts, strings.Join(prs, ", "))
	}
	if clean(m.Room) != "" {
		id := c.token(m.Room, false)
		if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
			parts = append(parts, c.url(id, base+"/r/"+m.Room))
		} else {
			parts = append(parts, id)
		}
	}
	return strings.Join(parts, " · ")
}

// formatAuthor formats a GitHub login as "@login", inert-escaping hostile or non-human values in
// Markdown (and pipes when cell is true), or returns "" when empty.
func formatAuthor(author string, md, cell bool) string {
	a := strings.TrimPrefix(clean(author), "@")
	if a == "" {
		return ""
	}
	if !md {
		return "@" + a
	}
	if envelope.ValidLogin(a) && !strings.HasSuffix(a, "[bot]") {
		return "@" + a
	}
	return escapeTitle("@"+a, cell)
}

func projectMemberAuthor(author string, c *card) string {
	if c.slack() {
		a := strings.TrimPrefix(clean(author), "@")
		if a == "" {
			return ""
		}
		return "by @" + slackEscaper.Replace(a)
	}
	if a := formatAuthor(author, c.md(), false); a != "" {
		return "by " + a
	}
	return ""
}

func projectMemberStatus(m projectwire.Member, c *card) string {
	if m.Status != nil && clean(m.Status.Text) != "" {
		return c.text(m.Status.Text, false)
	}
	if clean(m.Room) == "" {
		if m.State == "closed" {
			return "closed"
		}
		return "not started"
	}
	if m.NeedsYou {
		return "needs you"
	}
	if st := clean(m.State); st != "" {
		return c.text(st, false)
	}
	return "open"
}
