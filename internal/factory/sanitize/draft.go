// SPDX-License-Identifier: Apache-2.0

package sanitize

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxDraftTitle = 256 // runes
	// MaxDraftText is the maximum byte length of "# " + title + "\n\n" + body (14 KiB, aligned to
	// factory admission's MaxTextCeiling so a validated draft never bounces as text_too_long).
	MaxDraftText = 14 << 10
)

// draftTitleRE is the template's title: `<area>: <what is wrong>`, as `docs(agents): …`. A first
// letter or digit also keeps the title from reading as one of gh's flags.
var draftTitleRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*(\([A-Za-z0-9._/-]+\))?: \S`)

// Draft is a checked issue draft: hidden characters stripped, the template held.
type Draft struct {
	Title, Body string
	// Stripped counts the hidden and control characters removed (F8): what is filed is what is shown.
	Stripped int
}

// CheckDraft holds a draft to the default issue template: issue_draft's rules, which the factory's
// intake api shares. Its errors are the messages issue_draft shows, each starting invalid_draft. It
// does not look for secrets: the broker's redactor does, before a draft leaves it.
func CheckDraft(title, body string) (Draft, error) {
	t, tr := Hidden(strings.TrimSpace(title))
	b, br := Hidden(strings.TrimSpace(body))
	if strings.Contains(t, "\n") || utf8.RuneCountInString(t) > maxDraftTitle || !draftTitleRE.MatchString(t) {
		return Draft{}, errors.New("invalid_draft: the title is one line, `<area>: <what is wrong>`, at most 256 characters")
	}
	if len("# ")+len(t)+len("\n\n")+len(b) > MaxDraftText {
		return Draft{}, errors.New("invalid_draft: the body is at most 14 KiB (including title)")
	}
	if err := checkSections(b); err != nil {
		return Draft{}, err
	}
	return Draft{Title: t, Body: b, Stripped: tr.Invisible + tr.Control + br.Invisible + br.Control}, nil
}

// CheckProject holds a new project's umbrella issue to its rules: a title of one line and a body, in
// CheckDraft's bounds, with no template. Like CheckDraft, it does not look for secrets.
func CheckProject(title, body string) (Draft, error) {
	t, tr := Hidden(strings.TrimSpace(title))
	b, br := Hidden(strings.TrimSpace(body))
	t, b = strings.TrimSpace(t), strings.TrimSpace(b)
	if t == "" || b == "" || strings.Contains(t, "\n") || utf8.RuneCountInString(t) > maxDraftTitle ||
		len("# ")+len(t)+len("\n\n")+len(b) > MaxDraftText {
		return Draft{}, errors.New("invalid_draft: newProject needs a title of one line, at most 256 characters, and a body that says what it is for, at most 14 KiB with the title")
	}
	return Draft{Title: t, Body: b, Stripped: tr.Invisible + tr.Control + br.Invisible + br.Control}, nil
}

const (
	slotIntent     = 0 // ## What is wrong | ## Goal (required)
	slotRequire    = 1 // ## What it should be | ## Requirements (required)
	slotScope      = 2 // ## Scope (optional)
	slotChecklist  = 3 // ## Checklist (optional)
	slotAcceptance = 4 // ## Acceptance check (required)
	slotDecisions  = 5 // ## Decisions (optional)
	slotCount      = 6
)

func canonicalSlot(heading string) (slot int, required, ok bool) {
	switch heading {
	case "## What is wrong", "## Goal":
		return slotIntent, true, true
	case "## What it should be", "## Requirements":
		return slotRequire, true, true
	case "## Scope":
		return slotScope, false, true
	case "## Checklist":
		return slotChecklist, false, true
	case "## Acceptance check":
		return slotAcceptance, true, true
	case "## Decisions":
		return slotDecisions, false, true
	default:
		return 0, false, false
	}
}

// checkSections verifies the default spec's canonical headings, ignoring headings inside fenced
// code blocks. Required slots (intent, requirements, acceptance) must appear in order; optional
// slots (Scope, Checklist, Decisions) must appear in their canonical positions; no canonical slot
// may repeat.
func checkSections(body string) error {
	var seen [slotCount]bool
	lastSlot := -1
	fenced := false
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		slot, required, ok := canonicalSlot(trimmed)
		if !ok {
			continue
		}
		if seen[slot] {
			return errors.New("invalid_draft: duplicate section " + trimmed)
		}
		if slot < lastSlot {
			if required {
				return errors.New("invalid_draft: the body needs the template's sections, in order: (## What is wrong | ## Goal), (## What it should be | ## Requirements), ## Acceptance check; out of order: " + trimmed)
			}
			return errors.New("invalid_draft: section " + trimmed + " is out of order")
		}
		seen[slot] = true
		lastSlot = slot
	}
	var missing []string
	if !seen[slotIntent] {
		missing = append(missing, "## What is wrong / ## Goal")
	}
	if !seen[slotRequire] {
		missing = append(missing, "## What it should be / ## Requirements")
	}
	if !seen[slotAcceptance] {
		missing = append(missing, "## Acceptance check")
	}
	if len(missing) > 0 {
		return errors.New("invalid_draft: the body needs the template's sections, in order: (## What is wrong | ## Goal), (## What it should be | ## Requirements), ## Acceptance check; missing or out of order: " +
			strings.Join(missing, ", "))
	}
	return nil
}
