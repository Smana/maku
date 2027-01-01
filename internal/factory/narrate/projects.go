// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"fmt"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

// ProjectStarted says on project's umbrella issue that someone started issues of it, and with how much, or added to
// its amount. named are the issues that every reader of the umbrella may know of. others counts the rest: with one of
// those the amount stays on the project's page, which shows each reader what they may read.
func ProjectStarted(project string, s v1alpha1.ProjectStart, named []string, others int, roomsURL string) Event {
	page := fmt.Sprintf("[The project page](%s/projects/%s) says ", strings.TrimSuffix(roomsURL, "/"), project)
	e := Event{Key: fmt.Sprintf("project-start-%d", s.At.Unix()), Class: ClassChanged}
	switch {
	case len(s.Issues) == 0 && others > 0:
		e.Body = fmt.Sprintf("@%s added to this project's amount. %swhat is left.", s.By, page)
		return e
	case len(s.Issues) == 0:
		e.Body = fmt.Sprintf("@%s added %s to this project's amount. %swhat is left.", s.By, USD(s.AmountMicroUSD), page)
		return e
	}
	amount, tail := ", with up to "+USD(s.AmountMicroUSD), "what that is."
	switch {
	case others == 1:
		named = append(named[:len(named):len(named)], "1 issue in another repository")
	case others > 1:
		named = append(named[:len(named):len(named)], fmt.Sprintf("%d issues of other repositories", others))
	}
	if others > 0 {
		amount, tail = "", "what that is, and the amount."
	}
	each := "Each one"
	if len(s.Issues) == 1 {
		each = "It"
	}
	e.Body = fmt.Sprintf("@%s started %s%s. %s runs once everything it waits for is done. %s%s", s.By, projectwire.AndList(named), amount, each, page, tail)
	return e
}
