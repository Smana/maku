// SPDX-License-Identifier: Apache-2.0

package rulebook

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// Heading opens the one section of the file Maku writes to.
	Heading = "## Rules taught in Maku"
	// MaxSectionBytes bounds that section, heading included.
	MaxSectionBytes = 2 << 10
	// MaxFileBytes is how much of the file a run reads (guidance.MAX_BYTES in the harness image).
	MaxFileBytes = 32 << 10
)

// FileTooLargeError reports a file a new rule would push past MaxFileBytes: no run would read its end.
type FileTooLargeError struct {
	File string
	Size int
}

// Error implements error.
func (e *FileTooLargeError) Error() string {
	return fmt.Sprintf("rulebook: %s would be %d bytes, over the %d a run reads", e.File, e.Size, MaxFileBytes)
}

// refSuffix is the issue or pull request a rule was taught on, at the end of its line.
var refSuffix = regexp.MustCompile(` \(#\d+\)$`)

// line is rule as the section holds it; ref 0 is a rule taught on no issue or pull request.
func line(rule string, ref int) string {
	if ref > 0 {
		return fmt.Sprintf("- %s (#%d)", rule, ref)
	}
	return "- " + rule
}

// ruleOf is the rule a section line holds, without its bullet and its reference.
func ruleOf(l string) string {
	return refSuffix.ReplaceAllString(strings.TrimSpace(strings.TrimPrefix(l, "- ")), "")
}

// split is text around the section: what precedes the heading, the section's lines after it, and
// what follows. found is false when text has no section.
func split(text string) (before string, body []string, after string, found bool) {
	lines := strings.Split(text, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " \t\r") == Heading })
	if at < 0 {
		return text, nil, "", false
	}
	end := at + 1
	for end < len(lines) && !strings.HasPrefix(lines[end], "# ") && !strings.HasPrefix(lines[end], "## ") {
		end++
	}
	return strings.Join(lines[:at], "\n"), lines[at+1 : end], strings.Join(lines[end:], "\n"), true
}

// has reports whether text's section already holds rule.
func has(text, rule string) bool {
	_, body, _, _ := split(text)
	return slices.ContainsFunc(body, func(l string) bool { return strings.HasPrefix(l, "- ") && ruleOf(l) == rule })
}

// add is text with rule appended to its section, and the oldest rules it removed to keep the section
// within MaxSectionBytes. A line a person wrote under a rule goes with that rule.
func add(text, rule string, ref int) (updated string, removed []string) {
	return addWithPriority(text, rule, ref, nil)
}

// addWithPriority is add, preferring to remove any existing rule whose text appears in replaceFirst
// (R12: a rule that did not help is replaced before older rules) when the section exceeds MaxSectionBytes.
func addWithPriority(text, rule string, ref int, replaceFirst []string) (updated string, removed []string) {
	before, body, after, _ := split(text)
	var intro []string // what a person wrote above the first rule
	var rules [][]string
	for _, l := range body {
		switch {
		case strings.HasPrefix(l, "- "):
			rules = append(rules, []string{l})
		case strings.TrimSpace(l) == "":
		case len(rules) == 0:
			intro = append(intro, l)
		default:
			rules[len(rules)-1] = append(rules[len(rules)-1], l)
		}
	}
	rules = append(rules, []string{line(rule, ref)})
	render := func() string {
		out := []string{Heading, ""}
		if len(intro) > 0 {
			out = append(append(out, intro...), "")
		}
		for _, r := range rules {
			out = append(out, r...)
		}
		return strings.Join(out, "\n") + "\n"
	}
	unhelpful := make(map[string]bool, len(replaceFirst))
	for _, u := range replaceFirst {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			unhelpful[trimmed] = true
		}
	}
	for len(rules) > 1 && len(render()) > MaxSectionBytes {
		evict := 0
		if len(unhelpful) > 0 {
			for i := 0; i < len(rules)-1; i++ {
				if unhelpful[ruleOf(rules[i][0])] {
					evict = i
					break
				}
			}
		}
		removed = append(removed, ruleOf(rules[evict][0]))
		rules = slices.Delete(rules, evict, evict+1)
	}
	if before = strings.TrimRight(before, "\n"); before != "" {
		before += "\n\n"
	}
	if after = strings.TrimLeft(after, "\n"); after != "" {
		after = "\n" + after
	}
	return before + render() + after, removed
}
