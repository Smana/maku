// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
)

// taskRefRE reads `#12`, `12`, `PR #12`, `pr 12`: the optional PR marker, then the number.
var taskRefRE = regexp.MustCompile(`(?i)^(pr|pull request|pull)?\s*#?\s*([1-9][0-9]{0,8})$`)

const minTaskRefFragment = 3

type refMatch struct {
	row  roomRow
	kind string // "issue", "PR" or "title"
}

func matchTaskRef(ref string, rows []roomRow) (matches []refMatch, isRef bool) {
	ref = strings.TrimSpace(ref)
	if m := taskRefRE.FindStringSubmatch(ref); m != nil {
		n, _ := strconv.Atoi(m[2])
		hash := strings.Contains(ref, "#")
		pr := m[1] != ""
		seen := map[string]bool{}
		for _, row := range rows {
			if row.ID == "" {
				continue
			}
			if !pr && row.Issue == n && !seen["i"+row.ID] {
				seen["i"+row.ID] = true
				matches = append(matches, refMatch{row, "issue"})
			}
			if (pr || !hash) && row.PR == n && !seen["p"+row.ID] {
				seen["p"+row.ID] = true
				matches = append(matches, refMatch{row, "PR"})
			}
		}
		return matches, true
	}
	if utf8.RuneCountInString(ref) < minTaskRefFragment {
		return nil, false
	}
	low := strings.ToLower(ref)
	for _, row := range rows {
		if row.ID != "" && strings.Contains(strings.ToLower(row.Title), low) {
			matches = append(matches, refMatch{row, "title"})
		}
	}
	return matches, true
}

// resolveTaskRef resolves a task reference (room id, `#<issue>`, `PR #<n>`, bare number, or title
// fragment) to a room id visible to p. Text that is not a reference passes through unchanged so the
// caller's ValidID check returns its usual invalid_arguments error.
func (s *Server) resolveTaskRef(ctx context.Context, p authn.Principal, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if envelope.ValidID(ref) && !taskRefRE.MatchString(ref) {
		return ref, nil
	}
	if _, isRef := matchTaskRef(ref, nil); !isRef {
		return ref, nil
	}
	var matches []refMatch
	openRows, _, err := s.roomRows(ctx, p, &roomFilter{bare: true})
	if err != nil {
		return "", err
	}
	if envelope.ValidID(ref) { // eight digits of 2 to 7 are an id if one exists
		for _, row := range openRows {
			if row.ID == ref {
				return ref, nil
			}
		}
	}
	matches, _ = matchTaskRef(ref, openRows)
	if len(matches) == 0 {
		if closed, _, cerr := s.closedRows(ctx, p, "", nil, nil, false); cerr == nil {
			if envelope.ValidID(ref) {
				for _, row := range closed {
					if row.ID == ref {
						return ref, nil
					}
				}
			}
			matches, _ = matchTaskRef(ref, closed)
		}
	}
	switch len(matches) {
	case 0:
		if !taskRefRE.MatchString(ref) {
			return ref, nil
		}
		return "", toolError("unknown_room: no room you can see is for " + taskClean(ref) + "; inbox shows the tasks")
	case 1:
		return matches[0].row.ID, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ambiguous_room: %s matches %d rooms. Ask the developer which one, never guess, then call again with its room id", taskClean(ref), len(matches))
	if m := taskRefRE.FindStringSubmatch(ref); m != nil && !strings.Contains(ref, "#") && m[1] == "" {
		fmt.Fprintf(&b, " (or say `#%s` for the issue, `PR #%s` for the PR)", m[2], m[2])
	}
	b.WriteString(":\n")
	for _, m := range matches {
		fmt.Fprintf(&b, "- %s: #%d %s · %s · room %s\n", m.kind, m.row.Issue, taskClean(m.row.Title), taskClean(m.row.Repository), m.row.ID)
	}
	return "", ambiguousRef{msg: strings.TrimRight(b.String(), "\n"), matches: matches}
}

// ambiguousRef is a reference that matched more than one task: its text for a sponsored caller, and
// the matches, which a developer's refusal block lists (task_ambiguous).
type ambiguousRef struct {
	msg     string
	matches []refMatch
}

func (e ambiguousRef) Error() string { return e.msg }
