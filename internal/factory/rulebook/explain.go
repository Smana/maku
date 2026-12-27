// SPDX-License-Identifier: Apache-2.0

package rulebook

import (
	"errors"
	"fmt"
)

// Explain is err as a person reads it on GitHub, in a room and in a terminal: its code, one sentence,
// and whether it is an answer rather than a failure worth logging and trying again.
func Explain(err error) (code, message string, known bool) {
	var text *RefusedError
	var large *FileTooLargeError
	var linked *LinkedError
	switch {
	case errors.As(err, &text):
		switch text.Code {
		case TextEmpty:
			return string(text.Code), "Write the rule's text.", true
		case TextTooLong:
			return string(text.Code), fmt.Sprintf("The rule is %s. Shorten it.", text.Detail), true
		case TextHasSecret:
			return string(text.Code), "The rule looks like it contains a secret, so it was not proposed.", true
		default:
			return string(text.Code), "Write the rule as one plain paragraph: no headings, HTML comments or code fences.", true
		}
	case errors.As(err, &large):
		return "file_too_large", fmt.Sprintf("%s would be %d bytes, and a run reads the first %d. Shorten the file first.", large.File, large.Size, MaxFileBytes), true
	case errors.As(err, &linked):
		if len(linked.Files) == 1 {
			return "guidance_linked", fmt.Sprintf("%s is a link here, so Maku cannot add a rule. Make it a regular file.", linked.Files[0]), true
		}
		return "guidance_linked", "AGENTS.md and CLAUDE.md are links here, so Maku cannot add a rule. Make one of them a regular file.", true
	case errors.Is(err, ErrLinked):
		return "guidance_linked", "AGENTS.md and CLAUDE.md are links here, so Maku cannot add a rule. Make one of them a regular file.", true
	case errors.Is(err, ErrNoConnection):
		return "no_connection", "Maku's GitHub App cannot write to this repository.", true
	case errors.Is(err, ErrBusy):
		return "busy", "The file changed at the same time. Try again in a moment.", true
	}
	return "rules_unavailable", "The rule could not be proposed right now. Try again in a moment.", false
}

// Sentence is a Result as a person reads it.
func (r Result) Sentence() string {
	switch r.Status {
	case AlreadyMerged:
		return fmt.Sprintf("Already in %s.", r.File)
	case AlreadyProposed:
		return fmt.Sprintf("Already proposed in #%d.", r.Number)
	}
	return fmt.Sprintf("Proposed in #%d: %q. Runs follow it once that pull request is merged.", r.Number, r.Text)
}
