// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ErrSelector is a project spelling that is none of the three a caller may use.
var ErrSelector = errors.New("project is an 8-character id, owner/name#N or the umbrella issue's URL")

// MaxSelector bounds a project spelling, in bytes.
const MaxSelector = 512

// Selector names one project as a caller spelled it: by its id, or by its umbrella issue. Exactly
// one of ID and Repository is set. The repository keeps the case it was typed in: a project's id
// hashes the factory's own spelling, so a selector is matched against the projects (Matches),
// never hashed.
type Selector struct {
	ID         string
	Repository string
	Issue      int
}

var (
	selectorID   = regexp.MustCompile(`^[a-z2-7]{8}$`)
	selectorRef  = regexp.MustCompile(`^([A-Za-z0-9-]+/[A-Za-z0-9._-]+)#([1-9][0-9]{0,8})$`)
	selectorPath = regexp.MustCompile(`^/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/([1-9][0-9]{0,8})/?$`)
)

// ParseSelector reads the three spellings of a project: its 8-character id, owner/name#N, or the
// umbrella issue's URL (https, any host, /owner/name/issues/N; a query and a fragment are
// ignored). Anything else is ErrSelector. It reads no project: whether one exists is the
// caller's to find out.
func ParseSelector(s string) (Selector, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > MaxSelector {
		return Selector{}, ErrSelector
	}
	if selectorID.MatchString(s) {
		return Selector{ID: s}, nil
	}
	if m := selectorRef.FindStringSubmatch(s); m != nil {
		return byIssue(m[1], m[2])
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return Selector{}, ErrSelector
	}
	if m := selectorPath.FindStringSubmatch(u.Path); m != nil {
		return byIssue(m[1], m[2])
	}
	return Selector{}, ErrSelector
}

func byIssue(repository, number string) (Selector, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Selector{}, ErrSelector
	}
	return Selector{Repository: repository, Issue: n}, nil
}

// Matches reports whether the selector names the project with this id and this umbrella issue.
// A repository compares as GitHub does, without regard to case.
func (s Selector) Matches(id, repository string, issue int) bool {
	if s.ID != "" {
		return s.ID == id
	}
	return s.Repository != "" && s.Issue == issue && strings.EqualFold(s.Repository, repository)
}

// SameOwner is the limit on a project's members: an umbrella and its members share one GitHub
// owner. The broker and the factory both ask it before an issue is linked, so it is the one
// function to change if GitHub is shown to link sub-issues across owners.
func SameOwner(umbrella, member string) bool {
	a, _, okA := strings.Cut(umbrella, "/")
	b, _, okB := strings.Cut(member, "/")
	return okA && okB && a != "" && strings.EqualFold(a, b)
}
