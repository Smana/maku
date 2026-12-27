// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/rulebook"
)

// RuleProposed answers a `/factory remember` with where the rule is now.
func RuleProposed(commentID int64, res rulebook.Result) Event {
	return Event{Key: fmt.Sprintf("rule-proposed-%d", commentID), Class: ClassChanged, Body: res.Sentence()}
}

// RuleRefused says why a rule was not proposed.
func RuleRefused(commentID int64, author, why string) Event {
	if login := strings.TrimPrefix(strings.TrimSpace(author), "@"); login != "" {
		why = fmt.Sprintf("@%s: %s", login, why)
	}
	return Event{Key: fmt.Sprintf("rule-refused-%d", commentID), Class: ClassNeedsYou, Body: why}
}

// RuleForget answers a `/factory forget`: a rule is removed where it lives.
func RuleForget(commentID int64, repository string) Event {
	return Event{
		Key: fmt.Sprintf("rule-forget-%d", commentID), Class: ClassChanged,
		Body: fmt.Sprintf("Rules live in [`AGENTS.md`](https://github.com/%s/blob/HEAD/AGENTS.md) now: delete the line there to remove one.", repository),
	}
}
