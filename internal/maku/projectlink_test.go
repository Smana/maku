// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

var ssoProject = &HandoffProject{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
	Repository: "acme/platform", Issue: 412}

// linkBroker answers handoff_link with links by issue number, and records what it was asked.
type linkBroker struct {
	links map[int]string
	err   error
	asked []map[string]any
}

func (b *linkBroker) call(_ context.Context, tool string, args any) (string, json.RawMessage, bool, error) {
	if tool != "handoff_link" {
		return "", nil, true, nil
	}
	a, _ := args.(map[string]any)
	b.asked = append(b.asked, a)
	if b.err != nil {
		return "", nil, false, b.err
	}
	out := HandoffLinks{Project: ssoProject, Repository: "acme/web"}
	for _, n := range a["issues"].([]int) {
		out.Issues = append(out.Issues, HandoffLinkIssue{Issue: n, Link: b.links[n]})
	}
	raw, _ := json.Marshal(out)
	return "", raw, false, nil
}

func filedResult(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	out, err := mcpwire.ToolResult(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func lastText(t *testing.T, out any) string {
	t.Helper()
	content, _ := out.(map[string]any)["content"].([]map[string]string)
	if len(content) == 0 {
		t.Fatalf("no content: %v", out)
	}
	return content[len(content)-1]["text"]
}

func TestStampProjectLinks(t *testing.T) {
	one := "https://github.com/acme/web/issues/7"
	two := []FiledIssue{{Index: 1, URL: "https://github.com/acme/web/issues/7", Issue: 7}, {Index: 2, URL: "https://github.com/acme/web/issues/8", Issue: 8, DependsOn: []int{7}}}
	for _, tc := range []struct {
		name      string
		broker    *linkBroker
		result    map[string]any
		wantAsked []int
		wantLink  string   // structuredContent's link
		wantEach  []string // each of issues' link, for a whole plan
		wantText  string   // a fragment of the added text part
	}{
		{name: "one issue, linked", broker: &linkBroker{links: map[int]string{7: ProjectLinked}},
			result: map[string]any{"filed": true, "url": one, "started": true}, wantAsked: []int{7},
			wantLink: ProjectLinked, wantText: "project: linked under acme/platform#412."},
		{name: "one issue, the broker says the link failed", broker: &linkBroker{links: map[int]string{7: ProjectLinkFailed}},
			result: map[string]any{"filed": true, "url": one, "started": false}, wantAsked: []int{7},
			wantLink: ProjectLinkFailed, wantText: "project_link_failed: filed, but not linked under acme/platform#412: " + one},
		{name: "a whole plan, one of two linked", broker: &linkBroker{links: map[int]string{7: ProjectLinked, 8: ProjectLinkFailed}},
			result:    map[string]any{"filed": true, "url": one, "issues": slices.Clone(two), "started": true},
			wantAsked: []int{7, 8}, wantLink: ProjectLinked, wantEach: []string{ProjectLinked, ProjectLinkFailed},
			wantText: "https://github.com/acme/web/issues/8. Tell the developer to add each as a sub-issue of https://github.com/acme/platform/issues/412"},
		{name: "the broker cannot be reached: every issue reads as not linked", broker: &linkBroker{err: errors.New("down")},
			result:    map[string]any{"filed": true, "url": one, "issues": slices.Clone(two), "started": true},
			wantAsked: []int{7, 8}, wantLink: ProjectLinkFailed, wantEach: []string{ProjectLinkFailed, ProjectLinkFailed},
			wantText: "project_link_failed:"},
		{name: "a URL that is no issue of the repository is not linked, and nothing is asked", broker: &linkBroker{},
			result:   map[string]any{"filed": true, "url": "https://github.com/other/x/issues/7", "started": false},
			wantLink: ProjectLinkFailed, wantText: "project_link_failed:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := stampProjectLinks(t.Context(), tc.broker.call, "h1", "acme/web", ssoProject, filedResult(t, tc.result))
			sc := out.(map[string]any)["structuredContent"].(map[string]any)
			if sc["link"] != tc.wantLink || sc["project"] != ssoProject {
				t.Fatalf("link %v, project %v", sc["link"], sc["project"])
			}
			var asked []int
			if len(tc.broker.asked) == 1 {
				asked = tc.broker.asked[0]["issues"].([]int)
				if tc.broker.asked[0]["id"] != "h1" {
					t.Fatalf("asked %v", tc.broker.asked[0])
				}
			}
			if !slices.Equal(asked, tc.wantAsked) {
				t.Fatalf("asked %v, want %v", asked, tc.wantAsked)
			}
			if tc.wantEach != nil {
				var each []string
				for _, is := range sc["issues"].([]FiledIssue) {
					each = append(each, is.Link)
				}
				if !slices.Equal(each, tc.wantEach) {
					t.Fatalf("each %v, want %v", each, tc.wantEach)
				}
			}
			if text := lastText(t, out); !strings.Contains(text, tc.wantText) || strings.Contains(text, ssoProject.Title) {
				t.Fatalf("text %q, want %q and never the title", text, tc.wantText)
			}
		})
	}
}

func TestStampProjectLinksLeavesOtherResultsAlone(t *testing.T) {
	b := &linkBroker{}
	notFiled := filedResult(t, map[string]any{"filed": false, "why": "the developer did not confirm (decline)"})
	refused := mcpwire.ToolError("not_filed: gh is not logged in")
	filed := filedResult(t, map[string]any{"filed": true, "url": "https://github.com/acme/web/issues/7"})
	for name, tc := range map[string]struct {
		project *HandoffProject
		out     any
	}{
		"nothing was filed":          {ssoProject, notFiled},
		"a refusal":                  {ssoProject, refused},
		"a handoff with no project":  {nil, filed},
		"a result that is not a map": {ssoProject, "text"},
	} {
		before, _ := json.Marshal(tc.out)
		got := stampProjectLinks(t.Context(), b.call, "h1", "acme/web", tc.project, tc.out)
		if after, _ := json.Marshal(got); string(after) != string(before) {
			t.Errorf("%s: changed to %s", name, after)
		}
	}
	if len(b.asked) != 0 {
		t.Fatalf("asked the broker %d times", len(b.asked))
	}
}

func TestHandoffLinksLink(t *testing.T) {
	l := HandoffLinks{Issues: []HandoffLinkIssue{{Issue: 7, Link: ProjectLinked}, {Issue: 8, Link: ProjectLinkFailed}, {Issue: 9, Link: "anything"}}}
	for issue, want := range map[int]string{7: ProjectLinked, 8: ProjectLinkFailed, 9: ProjectLinkFailed, 10: ProjectLinkFailed, 0: ProjectLinkFailed} {
		if got := l.Link(issue); got != want {
			t.Errorf("issue %d: %q, want %q", issue, got, want)
		}
	}
}

func TestHandoffsProjectArgument(t *testing.T) {
	tool := map[string]any{"inputSchema": map[string]any{"properties": map[string]any{
		"text": map[string]any{"type": "string"}, "project": map[string]any{"type": "string"}}}}
	guideHandoffEntry(tool)
	props := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if d, _ := props["project"].(map[string]any)["description"].(string); !strings.Contains(d, "only when the developer named a project") {
		t.Fatalf("project is described as %q", d)
	}
	// A model that sends the project again with its answer is answering: the broker keeps the stored one.
	args := map[string]any{"id": "h1", "answer": "yes", "project": "acme/platform#412"}
	if !tidyHandoffArgs(args) {
		t.Fatal("a continuation with project was left as it came")
	}
	if _, ok := args["project"]; ok {
		t.Fatalf("project survives beside an id: %v", args)
	}
}
