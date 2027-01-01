// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

const projectLabel = "maku/project"

// forest is a fake GitHub: each issue's direct sub-issues, and how often each was listed.
type forest struct {
	subs  map[key][]forge.SubIssue
	lists map[key]int
	err   error
}

func newForest() *forest { return &forest{subs: map[key][]forge.SubIssue{}, lists: map[key]int{}} }

func (f *forest) add(repo string, parent int, subs ...forge.SubIssue) {
	f.subs[keyOf(repo, parent)] = append(f.subs[keyOf(repo, parent)], subs...)
}

func (f *forest) list(_ context.Context, repo string, issue int) ([]forge.SubIssue, error) {
	f.lists[keyOf(repo, issue)]++
	if f.err != nil {
		return nil, f.err
	}
	return f.subs[keyOf(repo, issue)], nil
}

func (f *forest) walker(served ...string) walker {
	return walker{label: projectLabel, list: f.list, served: func(repo string) (string, bool) {
		for _, s := range served {
			if strings.EqualFold(s, repo) {
				return s, true
			}
		}
		return "", false
	}}
}

func sub(repo string, n, children int, labels ...string) forge.SubIssue {
	return forge.SubIssue{Repository: repo, Number: n, Title: fmt.Sprintf("issue %d", n), State: "open",
		URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), Children: children, Labels: labels, NodeID: fmt.Sprintf("%s#%d", repo, n)}
}

func issues(members []v1alpha1.ProjectMember) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, fmt.Sprintf("%s#%d", m.Repository, m.Issue))
	}
	return out
}

func TestWalkIsBreadthFirstAcrossRepositories(t *testing.T) {
	f := newForest()
	f.add("acme/platform", 412, sub("acme/platform", 413, 1), sub("Acme/Web", 7, 0), sub("acme/platform", 414, -1))
	f.add("acme/platform", 413, sub("acme/web", 8, 0))
	got, err := f.walker("acme/platform", "acme/web").walk(t.Context(), "acme/platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	// Level by level, each repository in the config's spelling.
	want := []string{"acme/platform#413", "acme/web#7", "acme/platform#414", "acme/web#8"}
	if fmt.Sprint(issues(got.members)) != fmt.Sprint(want) {
		t.Fatalf("members = %v, want %v", issues(got.members), want)
	}
	if got.unserved != 0 || got.truncated != 0 {
		t.Fatalf("unserved %d, truncated %d", got.unserved, got.truncated)
	}
	// A member GitHub says has no sub-issue is never listed; one it said nothing about is.
	if f.lists[keyOf("acme/web", 7)] != 0 || f.lists[keyOf("acme/platform", 414)] != 1 {
		t.Fatalf("lists = %v", f.lists)
	}
	if m := got.members[0]; m.Title != "issue 413" || m.URL != "https://github.com/acme/platform/issues/413" || m.State != "open" {
		t.Fatalf("member = %+v", m)
	}
}

// An issue with sub-issues of its own does no work itself, whether GitHub counts them or only lists them.
func TestWalkSaysWhichMembersAreParents(t *testing.T) {
	f := newForest()
	f.add("acme/platform", 412, sub("acme/platform", 413, 1), sub("acme/platform", 414, -1), sub("acme/platform", 415, -1), sub("acme/platform", 416, 2, projectLabel))
	f.add("acme/platform", 413, sub("acme/platform", 420, 0))
	f.add("acme/platform", 414, sub("acme/platform", 421, 0))
	got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	var parents []int32
	for _, m := range got.members {
		if m.Parent {
			parents = append(parents, m.Issue)
		}
	}
	if fmt.Sprint(parents) != "[413 414]" {
		t.Fatalf("parents = %v, want 413 and 414: 415 has none, and 416 is a project", parents)
	}
}

func TestWalkStops(t *testing.T) {
	t.Run("at a member that is itself a project", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/platform", 500, 3, "Maku/Project"))
		f.add("acme/platform", 500, sub("acme/platform", 501, 0))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != 1 || got.members[0].Project != taskid.Name(taskid.ProjectKey("acme/platform", 500)) {
			t.Fatalf("members = %+v", got.members)
		}
		if f.lists[keyOf("acme/platform", 500)] != 0 {
			t.Fatal("a nested project's members are its own: never listed here")
		}
	})
	t.Run("at a repository this factory does not serve, storing nothing of it", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/secret", 9, 2), sub("acme/platform", 413, 0))
		f.add("acme/secret", 9, sub("acme/platform", 999, 0))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil {
			t.Fatal(err)
		}
		if got.unserved != 1 || fmt.Sprint(issues(got.members)) != "[acme/platform#413]" {
			t.Fatalf("unserved %d, members %v", got.unserved, issues(got.members))
		}
		if f.lists[keyOf("acme/secret", 9)] != 0 {
			t.Fatal("an unserved member is never read")
		}
	})
	t.Run("at depth 8", func(t *testing.T) {
		f := newForest()
		parent := 1000
		for n := 1; n <= 10; n++ { // a chain: 1 under the umbrella, 2 under 1, ...
			f.add("acme/platform", parent, sub("acme/platform", n, 1))
			parent = n
		}
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != MaxDepth || got.members[MaxDepth-1].Issue != MaxDepth {
			t.Fatalf("members = %v, want the first %d levels", issues(got.members), MaxDepth)
		}
		if f.lists[keyOf("acme/platform", MaxDepth)] != 0 {
			t.Fatal("the deepest member is never listed")
		}
	})
	t.Run("at 100 members, counting the rest", func(t *testing.T) {
		f := newForest()
		for n := 1; n <= MaxMembers+7; n++ {
			f.add("acme/platform", 5000, sub("acme/platform", n, 0))
		}
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 5000)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != MaxMembers || got.truncated != 7 {
			t.Fatalf("%d members, %d truncated", len(got.members), got.truncated)
		}
	})
	t.Run("on a cycle", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/platform", 413, 1))
		f.add("acme/platform", 413, sub("acme/platform", 412, 1), sub("acme/platform", 413, 1))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil || len(got.members) != 1 {
			t.Fatalf("members = %v, %v", issues(got.members), err)
		}
	})
	t.Run("on a failed read, with no half tree", func(t *testing.T) {
		f := newForest()
		f.err = errors.New("github is down")
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if !errors.Is(err, f.err) || len(got.members) != 0 {
			t.Fatalf("got %v, %v", got.members, err)
		}
	})
}

func TestWalkBoundsGitHubsText(t *testing.T) {
	f := newForest()
	s := sub("acme/platform", 413, 0)
	s.Title = "  a title\nwith a break " + strings.Repeat("é", 300)
	s.URL = "https://github.com/" + strings.Repeat("x", 600)
	s.State, s.StateReason, s.UpdatedAt = "CLOSED", strings.Repeat("r", 40), time.Unix(1700000000, 0)
	f.add("acme/platform", 412, s)
	got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	m := got.members[0]
	if n := len([]rune(m.Title)); n != maxTitle || strings.ContainsAny(m.Title, "\n\r") || !strings.HasPrefix(m.Title, "a title with a break") {
		t.Errorf("title = %d runes, %q", n, m.Title)
	}
	if m.URL != "" || m.State != "closed" || len(m.StateReason) != maxStateReason {
		t.Errorf("member = %+v", m)
	}
	if !got.subs[keyOf("acme/platform", 413)].UpdatedAt.Equal(time.Unix(1700000000, 0)) {
		t.Errorf("subs = %v", got.subs)
	}
}

func TestLink(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/platform/issues/1": "https://github.com/acme/platform/issues/1",
		"http://github.com/acme/platform/issues/1":  "",
		"javascript:alert(1)":                       "",
		"https://github.com/a b":                    "",
		"":                                          "",
	} {
		if got := link(in); got != want {
			t.Errorf("link(%q) = %q, want %q", in, got, want)
		}
	}
}
