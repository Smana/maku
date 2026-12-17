// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// HandoffProject is the maku project a handoff files into, as the broker's results name it.
// Title is GitHub's text: print it through SafeText, and never put it in a tool's text.
type HandoffProject struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
}

// Ref is the project's umbrella issue as owner/name#N, on one line.
func (p HandoffProject) Ref() string { return OneLine(p.Repository) + "#" + strconv.Itoa(p.Issue) }

// A filed issue's link under its handoff's project, as every result says it.
const (
	ProjectLinked     = "linked"
	ProjectLinkFailed = "project_link_failed"
)

// HandoffLinkIssue is one issue's link under the project.
type HandoffLinkIssue struct {
	Issue int    `json:"issue"`
	Link  string `json:"link"`
}

// HandoffLinks is the broker's answer to handoff_link and to POST /api/handoffs/{id}/links.
type HandoffLinks struct {
	Project    *HandoffProject    `json:"project"`
	Repository string             `json:"repository"`
	Issues     []HandoffLinkIssue `json:"issues"`
}

// Link is issue's link: ProjectLinked only when the broker said so, ProjectLinkFailed for an
// issue it did not answer for or any other word.
func (l HandoffLinks) Link(issue int) string {
	for _, is := range l.Issues {
		if is.Issue == issue && is.Link == ProjectLinked {
			return ProjectLinked
		}
	}
	return ProjectLinkFailed
}

// brokerCall is Relay.callBroker's shape: one of the broker's tools, called as the developer.
type brokerCall func(ctx context.Context, tool string, args any) (text string, structured json.RawMessage, isError bool, err error)

// stampProjectLinks asks the broker to show what start just filed under the handoff's project,
// and says so in the result: link on the result and on each issue of a whole plan, the project,
// and one more text part for the model. The issues stay filed whatever the answer: a broker that
// cannot be reached reads as project_link_failed on each. A result that filed nothing, and a
// handoff with no project, pass through as they came. The text names the project by its umbrella
// reference and URL, never by its title.
func stampProjectLinks(ctx context.Context, call brokerCall, id, repo string, project *HandoffProject, out any) any {
	res, ok := out.(map[string]any)
	if project == nil || !ok {
		return out
	}
	sc, ok := res["structuredContent"].(map[string]any)
	if !ok || sc["filed"] != true {
		return out
	}
	entries, _ := sc["issues"].([]FiledIssue)
	url, _ := sc["url"].(string)
	var numbers []int
	for _, e := range entries {
		if e.Issue > 0 {
			numbers = append(numbers, e.Issue)
		}
	}
	single := 0
	if len(entries) == 0 {
		if n, err := issueNumber(url, repo); err == nil {
			single, numbers = n, []int{n}
		}
	}
	var links HandoffLinks
	if len(numbers) > 0 {
		if _, structured, isErr, err := call(ctx, "handoff_link", map[string]any{"id": id, "issues": numbers}); err == nil && !isErr {
			_ = json.Unmarshal(structured, &links) // unreadable: every issue reads as not linked
		}
	}
	var failed []string
	if len(entries) > 0 {
		stamped := slices.Clone(entries)
		for i := range stamped {
			if stamped[i].Link = links.Link(stamped[i].Issue); stamped[i].Link != ProjectLinked {
				failed = append(failed, OneLine(stamped[i].URL))
			}
		}
		sc["issues"], sc["link"] = stamped, stamped[0].Link
	} else {
		link := links.Link(single)
		if sc["link"] = link; link != ProjectLinked {
			failed = append(failed, OneLine(url))
		}
	}
	sc["project"] = project
	line := "project: linked under " + project.Ref() + "."
	if len(failed) > 0 {
		line = ProjectLinkFailed + ": filed, but not linked under " + project.Ref() + ": " + strings.Join(failed, ", ") +
			". Tell the developer to add each as a sub-issue of " + OneLine(project.URL) + " on GitHub. Do not file again."
	}
	content, _ := res["content"].([]map[string]string)
	res["content"] = append(slices.Clone(content), map[string]string{"type": "text", "text": line})
	return res
}
