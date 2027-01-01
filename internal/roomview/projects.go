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

// ProjectDetail writes one project's consolidated view (project/v1), in the web page's order: title, progress,
// needs count and the amount, or the cost (omitted while any member is restricted); what holds the whole project;
// what needs the caller; the steps, a finished one on one line, and before each what has to be released for it;
// what is not started, and who starts it; and a single footer line for restricted, unserved, and truncated counts
// when non-zero. The members of a broker from before the steps are listed by repository. All GitHub and member
// text is made inert.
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
	if money := projectMoney(view); money != "" {
		head += " · " + money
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

	projectStands(view, c)
	projectNeeds(view, c)
	for _, s := range view.Steps {
		for _, r := range s.Releases {
			c.line("")
			c.line(c.bold(c.text(r.Title, false)) + " " + c.text(r.Text, false))
		}
		projectStep(view.Repository, s, c)
	}
	projectNotStarted(view, c)
	if len(view.Steps) == 0 {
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
				c.line("- " + projectMemberLine(view.Repository, m, c))
			}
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

// projectNeeds is what the project, the releases and the members ask of the caller, in the steps' order, or nothing.
func projectNeeds(view projectwire.View, c *card) {
	var lines []string
	if amount := projectAmountNeed(view, c); amount != "" {
		lines = append(lines, amount)
	}
	waits := func(n int) string {
		if n == 0 {
			return ""
		}
		return " · " + plural(n, "issue waits for it", "issues wait for it")
	}
	for _, s := range view.Steps {
		for _, r := range s.Releases {
			if r.Need != "" {
				lines = append(lines, "- "+c.text(r.Need, false)+waits(r.WaitedBy))
			}
		}
		for _, m := range s.Members {
			if m.Need == nil {
				continue
			}
			line := "- " + c.text(m.Need.Text, false) + " · " + projectMemberName(view.Repository, m, c)
			if clean(m.Title) != "" {
				line += " " + c.text(m.Title, false)
			}
			lines = append(lines, line+waits(m.WaitedBy)+projectRoom(m.Need.Room, c))
		}
	}
	if len(lines) == 0 {
		return
	}
	c.line("")
	c.line(c.head("Needs you"))
	for _, l := range lines {
		c.line(l)
	}
}

// projectStep is one step: a heading and a line for each issue, or one line when it is finished.
func projectStep(home string, s projectwire.Step, c *card) {
	if len(s.Members) == 0 && s.Restricted == 0 {
		return
	}
	head := "Step " + strconv.Itoa(s.Number)
	if s.State == projectwire.StepDone || s.State == projectwire.StepNow {
		head += " · " + s.State
	}
	unread := ""
	if s.Restricted > 0 {
		unread = plural(s.Restricted, "issue you can't see", "issues you can't see")
	}
	c.line("")
	if s.State == projectwire.StepDone {
		var names []string
		for _, m := range s.Members {
			names = append(names, projectMemberName(home, m, c))
		}
		if unread != "" {
			names = append(names, unread)
		}
		if len(s.Members) == 1 && unread == "" {
			names = []string{projectMemberLine(home, s.Members[0], c)}
		}
		c.line(c.head(head) + " · " + projectwire.AndList(names))
		return
	}
	c.line(c.head(head))
	for _, m := range s.Members {
		c.line("- " + projectMemberLine(home, m, c))
	}
	if unread != "" {
		c.line("- " + unread)
	}
}

// projectMemberName is m's issue on a page that spans repositories, as the web page names it: platform#413. A
// broker from before the steps names no repository: the member stands below its own.
func projectMemberName(home string, m projectwire.Member, c *card) string {
	name := projectwire.IssueName(home, m.Repository, m.Issue)
	at := strings.LastIndex(name, "#")
	if at == 0 {
		return name
	}
	return c.token(name[:at], false) + name[at:]
}

// projectRoom is a room's id and its page after what came before, or nothing for no room.
func projectRoom(room string, c *card) string {
	if clean(room) == "" {
		return ""
	}
	id := c.token(room, false)
	if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
		id = c.url(id, base+"/r/"+room)
	}
	return " · " + id
}

func projectMemberLine(home string, m projectwire.Member, c *card) string {
	var subject []string
	if m.Issue > 0 {
		subject = append(subject, projectMemberName(home, m, c))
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
	return strings.Join(parts, " · ") + projectRoom(m.Room, c)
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
