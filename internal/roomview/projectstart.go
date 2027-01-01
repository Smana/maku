// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
)

// What a person decides about a project, in the words of its page (web/src/project-start.ts), which has the buttons.

// projectMoney is how much of the amount approved is spent, or what the work cost when no Start is in force. Empty
// when the viewer may not know.
func projectMoney(view projectwire.View) string {
	switch {
	case view.Amount != nil:
		return dollars(view.Amount.SpentMicroUSD) + " of " + dollars(view.Amount.ApprovedMicroUSD)
	case view.Restricted == 0 && view.CostMicroUSD != nil && *view.CostMicroUSD > 0:
		return dollars(*view.CostMicroUSD)
	}
	return ""
}

// projectStands is what holds the whole project or, before a Start, what there is to start. Nothing for a closed one.
func projectStands(view projectwire.View, c *card) {
	if view.State == "closed" {
		return
	}
	var lines []string
	who := whoMayStart(c, view.Repository)
	if p := view.Paused; p != nil {
		then := who + " resumes it."
		if view.MayControl {
			then = "you resume it on " + projectPage(view.ID, c) + "."
		}
		lines = append(lines, "Paused by "+formatAuthor(p.By, c.md(), false)+": nothing new starts until "+then)
	}
	if usedUp(view) && !view.MayControl {
		lines = append(lines, "The amount is used up: "+leftOf(view.Amount)+". It takes "+who+" to add to it.")
	}
	if view.Amount == nil && len(view.NotStarted) == 0 {
		lines = append(lines, projectStart(view, c)...)
	}
	if len(lines) > 0 {
		c.line("")
		c.line(strings.Join(lines, "\n"))
	}
}

func usedUp(view projectwire.View) bool { return view.Amount != nil && view.Amount.MoreMicroUSD > 0 }

func leftOf(a *projectwire.Amount) string {
	return dollars(a.LeftMicroUSD) + " of " + dollars(a.ApprovedMicroUSD) + " left"
}

// projectAmountNeed asks whoever controls a project whose amount is used up. Empty for anyone else.
func projectAmountNeed(view projectwire.View, c *card) string {
	if !usedUp(view) || !view.MayControl {
		return ""
	}
	return fmt.Sprintf("- The amount is used up · %s · %s · add %s or stop here on %s", leftOf(view.Amount),
		plural(view.Pending, "issue waits for more", "issues wait for more"), dollars(view.Amount.MoreMicroUSD), projectPage(view.ID, c))
}

// projectNotStarted is the issues that no Start covers once the project runs, under who starts them.
func projectNotStarted(view projectwire.View, c *card) {
	if len(view.NotStarted) == 0 {
		return
	}
	c.line("")
	c.line(c.head("Not started"))
	for _, l := range projectStart(view, c) {
		c.line(l)
	}
	for _, m := range view.NotStarted {
		line := projectMemberName(view.Repository, m, c) + " " + c.text(m.Title, false)
		if m.Reason != projectwire.ReasonNotStarted { // the heading does not say it
			line = projectMemberLine(view.Repository, m, c)
		}
		c.line("- " + line)
	}
}

// projectStart is what the viewer may start and for how much, then what waits for someone else.
func projectStart(view projectwire.View, c *card) []string {
	s := view.Start
	if s == nil {
		return nil
	}
	var lines []string
	mine := len(s.Issues)
	switch issues := plural(mine, "issue", "issues") + ", up to " + dollars(s.AmountMicroUSD); {
	case mine == 0:
	case view.Paused != nil:
		lines = append(lines, "Once it is resumed, you can start "+issues+".")
	default:
		lines = append(lines, "Start "+issues+", on "+projectPage(view.ID, c)+".")
	}
	others, repos := 0, make([]string, 0, len(s.Others))
	for _, o := range s.Others {
		others += o.Issues
		repos = append(repos, o.Repository)
	}
	switch {
	case others == 0:
	case mine > 0:
		lines = append(lines, plural(others, "more waits", "more wait")+" for "+whoMayStart(c, repos...)+".")
	default:
		lines = append(lines, plural(others, "issue waits", "issues wait")+" for "+whoMayStart(c, repos...)+".")
	}
	return lines
}

func whoMayStart(c *card, repos ...string) string {
	names := make([]string, len(repos))
	for i, r := range repos {
		names[i] = c.token(r, false)
	}
	return "someone who may start tasks in " + projectwire.AndList(names)
}

// projectPage is the project's page, where a person presses.
func projectPage(id string, c *card) string {
	if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
		return c.url("its page", base+"/projects/"+id)
	}
	return "its page"
}
