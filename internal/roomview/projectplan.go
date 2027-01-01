// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"io"
	"strconv"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
)

// ProjectPlan writes a plan as the project that it will be, in its page's order: the steps, what is released between
// them, each issue with its repository, its workflow and the most it may cost, then what Start does and for how much.
// page is where a person reads each issue and starts the plan. A title is a coding agent's text and is made inert.
func ProjectPlan(w io.Writer, p projectwire.Plan, page string, o Options) error {
	c := &card{o: o}
	where := c.token(p.Project.Repository, false)
	if p.Project.Issue > 0 {
		where = c.url(where+"#"+strconv.Itoa(p.Project.Issue), p.Project.URL)
	}
	switch {
	case p.Project.ID != "":
	case p.Project.Issue > 0:
		where = "a new project, " + where
	default:
		where = "a new project in " + where
	}
	c.line(c.bold(c.text(p.Project.Title, false)) + " · " + where)
	for _, s := range p.Steps {
		for _, r := range s.Releases {
			c.line("")
			c.line(c.bold(c.text(r.Title, false)) + " " + c.text(r.Text, false))
		}
		c.line("")
		c.line(c.head("Step " + strconv.Itoa(s.Number)))
		for _, is := range s.Issues {
			c.line("- " + planIssueLine(p, is, c))
		}
	}
	if len(p.Does) > 0 {
		c.line("")
	}
	for _, d := range p.Does {
		c.line(strip(d)) // the broker's own words, and longer than a title
	}
	c.line("")
	if p.Label == "" {
		c.line(c.url("Read each issue", page))
	} else {
		c.line(c.bold(strip(p.Label)) + " · " + c.url("Read each issue, or change its workflow", page))
	}
	_, err := io.WriteString(w, c.b.String())
	return err
}

func planIssueLine(p projectwire.Plan, is projectwire.PlanIssue, c *card) string {
	parts := []string{c.text(is.Title, false)}
	switch f := is.Filed; {
	case f != nil: // its name says its repository
		parts[0] = c.url(projectwire.IssueName(p.Project.Repository, is.Repository, f.Issue), f.URL) + " " + parts[0]
	case len(p.Repositories) > 1:
		parts = append(parts, c.token(projectwire.RepositoryName(p.Project.Repository, is.Repository), false))
	}
	workflow := c.token(is.Workflow, false)
	if is.Outcome != "" {
		workflow += ", " + c.text(strings.ReplaceAll(is.Outcome, "-", " "), false)
	}
	return strings.Join(append(parts, workflow, dollars(is.MicroUSD)), " · ")
}

// ProjectStarted says what a plan's Start began, what waits for someone else, and where its project is followed: page.
func ProjectStarted(w io.Writer, p projectwire.Plan, page string, o Options) error {
	c := &card{o: o}
	c.line(c.bold("Started: " + c.text(p.Project.Title, false)))
	c.line(plural(p.Issues, "issue", "issues") + ", up to " + dollars(p.MicroUSD) + ". Each one starts when its turn comes: " + c.url("follow the project", page) + ".")
	for i, d := range p.Does {
		if i > 0 { // the first is what Start did
			c.line(strip(d))
		}
	}
	_, err := io.WriteString(w, c.b.String())
	return err
}
