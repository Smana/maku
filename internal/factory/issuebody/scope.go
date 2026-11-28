// SPDX-License-Identifier: Apache-2.0

package issuebody

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxScopeItems     = 10
	maxScopeItemBytes = 200
)

// IssueScope holds the advisory path/component boundaries parsed from an issue's ## Scope section.
type IssueScope struct {
	Touches []string
	Leave   []string
}

// Empty reports whether the issue declared neither touches nor leave-alone entries.
func (s IssueScope) Empty() bool {
	return len(s.Touches) == 0 && len(s.Leave) == 0
}

// ParseScope extracts Touches and Leave alone / Out of scope entries from an issue body's
// ## Scope section. It ignores headings inside fenced code blocks, stops at the next ## heading
// or TASK-DATA- fence, deduplicates items in order, and bounds each list to 10 items of 200 bytes.
func ParseScope(text string) IssueScope {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	inScope := false
	fenced := false
	bucket := ""
	var out IssueScope

	add := func(target *[]string, raw string) {
		item := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
		if item == "" || len(*target) >= maxScopeItems {
			return
		}
		item = cutUTF8(item, maxScopeItemBytes)
		if slices.Contains(*target, item) {
			return
		}
		*target = append(*target, item)
	}
	addList := func(target *[]string, raw string) {
		for _, part := range splitTopLevelComma(raw) {
			add(target, part)
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if !inScope {
			if strings.EqualFold(trimmed, "## Scope") {
				inScope = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "TASK-DATA-") {
			break
		}
		if trimmed == "" {
			continue
		}
		if kind, rest, ok := parseScopeLabel(trimmed); ok {
			bucket = kind
			if rest != "" {
				if bucket == "touches" {
					addList(&out.Touches, rest)
				} else {
					addList(&out.Leave, rest)
				}
			}
			continue
		}
		if item, ok := stripBullet(trimmed); ok && bucket != "" {
			if bucket == "touches" {
				add(&out.Touches, item)
			} else {
				add(&out.Leave, item)
			}
		}
	}
	return out
}

func parseScopeLabel(line string) (kind, rest string, ok bool) {
	s := line
	if b, hadBullet := stripBullet(s); hadBullet {
		s = b
	}
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return "", "", false
	}
	label := strings.Trim(strings.TrimSpace(s[:colon]), "*_`")
	after := strings.TrimSpace(s[colon+1:])
	after = strings.TrimLeft(after, "*_")
	after = strings.TrimSpace(after)
	switch strings.ToLower(strings.Join(strings.Fields(label), " ")) {
	case "touches", "in scope":
		return "touches", after, true
	case "leave alone", "leave", "out of scope":
		return "leave", after, true
	default:
		return "", "", false
	}
}

func stripBullet(line string) (string, bool) {
	switch {
	case strings.HasPrefix(line, "- "):
		return strings.TrimSpace(line[2:]), true
	case strings.HasPrefix(line, "* "):
		return strings.TrimSpace(line[2:]), true
	default:
		return line, false
	}
}

// splitTopLevelComma splits s on commas that are not nested inside parentheses, so parenthetical
// notes like "internal/store/ (no schema, no RLS change)" remain one item.
func splitTopLevelComma(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func cutUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
