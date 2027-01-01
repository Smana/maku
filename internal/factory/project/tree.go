// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

// key names an issue or a pull request across repositories; GitHub compares names without case.
type key struct {
	repo   string
	number int
}

func keyOf(repository string, number int) key {
	return key{repo: strings.ToLower(repository), number: number}
}

// walker reads one umbrella's tree.
type walker struct {
	// label is projects.label: a member carrying it is its own project.
	label string
	// served answers a repository's configured spelling, and whether this factory serves and owns it.
	served func(repository string) (string, bool)
	// list is one issue's direct sub-issues, read with that repository's own forge.
	list func(ctx context.Context, repository string, issue int) ([]forge.SubIssue, error)
}

// tree is what a walk found.
type tree struct {
	members []v1alpha1.ProjectMember
	// subs is each member as GitHub listed it.
	subs      map[key]forge.SubIssue
	unserved  int32
	truncated int32
}

type node struct {
	repo   string
	issue  int
	depth  int
	member int // its index among the members, -1 for the umbrella
}

// walk reads the tree under the umbrella breadth-first. It stops at a member that is itself a
// project (one row carrying that project's id, its descendants left to it), at a member in a
// repository this factory does not serve (counted, never stored: not even its title), at MaxDepth
// and at MaxMembers (the rest counted in truncated, a lower bound since they are not descended).
// A failed read fails the walk: a half tree is never a mirror.
func (w walker) walk(ctx context.Context, repository string, issue int) (tree, error) {
	out := tree{subs: map[key]forge.SubIssue{}}
	seen := map[key]bool{keyOf(repository, issue): true}
	queue := []node{{repo: repository, issue: issue, member: -1}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		subs, err := w.list(ctx, at.repo, at.issue)
		if err != nil {
			return tree{}, err
		}
		if at.member >= 0 && len(subs) > 0 {
			out.members[at.member].Parent = true
		}
		for _, s := range subs {
			k := keyOf(s.Repository, s.Number)
			if seen[k] || s.Number < 1 {
				continue
			}
			seen[k] = true
			repo, ok := w.served(s.Repository)
			if !ok {
				out.unserved++
				continue
			}
			if len(out.members) >= MaxMembers {
				out.truncated++
				continue
			}
			m := v1alpha1.ProjectMember{
				Repository:  repo,
				Issue:       int32(s.Number), //nolint:gosec // an issue number, GitHub's int32
				Title:       clip(s.Title, maxTitle),
				URL:         link(s.URL),
				State:       state(s.State),
				StateReason: clip(s.StateReason, maxStateReason),
			}
			nested := hasLabel(s.Labels, w.label)
			if nested {
				m.Project = taskid.Name(taskid.ProjectKey(repo, s.Number))
			} else {
				m.Parent = s.Children > 0
			}
			out.members = append(out.members, m)
			out.subs[k] = s
			if !nested && s.Children != 0 && at.depth+1 < MaxDepth {
				queue = append(queue, node{repo: repo, issue: s.Number, depth: at.depth + 1, member: len(out.members) - 1})
			}
		}
	}
	return out, nil
}

func hasLabel(labels []string, label string) bool {
	for _, l := range labels {
		if strings.EqualFold(l, label) {
			return true
		}
	}
	return false
}

// state is GitHub's issue state as the Project CRD spells it.
func state(s string) string {
	if strings.EqualFold(s, v1alpha1.ProjectClosed) {
		return v1alpha1.ProjectClosed
	}
	return v1alpha1.ProjectOpen
}

// clip is s as one line of at most n characters: valid UTF-8, no control character.
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// link is an https URL that fits the CRD's bound, or nothing: half a URL is a wrong link.
func link(u string) string {
	if len(u) > maxURL || !strings.HasPrefix(u, "https://") || strings.ContainsFunc(u, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return ""
	}
	return u
}
