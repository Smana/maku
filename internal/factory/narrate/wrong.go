// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/sanitize"
)

// PolicyOf is the policy a pull request's labels name, "" for none, and whether Maku audited it.
// A label is anybody's text: a caller passes only those it trusts, and as its repository spells them
// (config.Repository.FactoryLabel) when it looks the policy up.
func PolicyOf(labels []string) (policy string, audited bool) {
	for _, prefix := range []string{"factory/audit:", "factory/auto-merged:", "factory/merged:"} {
		for _, l := range labels {
			if name, ok := strings.CutPrefix((*config.Repository)(nil).FactoryLabel(l), prefix); ok {
				return name, prefix == "factory/audit:"
			}
		}
	}
	return "", false
}

// WrongCall says a merge should not have been made (correctness signals CS6): on the pull request
// and on the control issue. mergedAt and now date the report; an audited pull request was never
// merged alone, so its sentence says what the maintainer did instead. counts is whether the call
// counts toward the policy's pause.
func WrongCall(labels []string, n int, mergedAt, now time.Time, counts bool) Event {
	policy, audited := PolicyOf(labels)
	policy = sanitize.Inert(policy)
	what := "Wrong call"
	if policy != "" {
		what += fmt.Sprintf(" on `%s`", policy)
	}
	body := fmt.Sprintf("%s: #%d", what, n)
	switch days := int(now.Sub(mergedAt) / (24 * time.Hour)); {
	case audited:
		body += ". Maku asked a maintainer about it, and they changed it before the merge, closed it, or labelled it `factory/wrong`."
	case days < 1:
		body += ", reported by a maintainer the day it merged."
	case days == 1:
		body += ", reported by a maintainer 1 day after the merge."
	default:
		body += fmt.Sprintf(", reported by a maintainer %d days after the merge.", days)
	}
	body += "\n\n"
	switch {
	case policy == "":
		body += "No current policy made this merge, so nothing is counted. "
	case counts:
		body += "If the policy would have merged it, the count toward promotion restarts, and the call counts toward its pause. "
	default:
		body += "If the policy would have merged it, the count toward promotion restarts. `breaker.maxFollowUps` is 0: recorded, but not counted toward a pause. "
	}
	return Event{Key: wrongKey(n), Class: ClassChanged, Body: body + "A maintainer who removes `factory/wrong` takes it back."}
}

// ShownReason is a wrong call's reason as it is shown: a person's text, made inert, on one line.
func ShownReason(reason string) string {
	return strings.Join(strings.Fields(sanitize.Inert(reason)), " ")
}

// ReasonRefusal is why reason cannot be posted, "" when it can: nothing is left of it once shown, or
// it is longer than MaxWrongReason as shown.
func ReasonRefusal(reason string) string {
	switch n := utf8.RuneCountInString(ShownReason(reason)); {
	case n == 0:
		return "reason_required"
	case n > MaxWrongReason:
		return "reason_too_long"
	}
	return ""
}

// WrongReason is a maintainer's reason for calling pull request n wrong (`maku policy wrong`), beside
// the announcement and under a key of its own text, so that a later reason is said too.
func WrongReason(n int, reason string) Event {
	reason = cut(ShownReason(reason), MaxWrongReason)
	sum := sha256.Sum256([]byte(reason))
	return Event{Key: fmt.Sprintf("wrong-reason-%d-%x", n, sum[:6]), Class: ClassChanged,
		Body: fmt.Sprintf("A maintainer called #%d wrong.\n\nReason: %s", n, reason)}
}

// WrongOnOpen answers factory/wrong on a pull request that has not merged.
func WrongOnOpen(n int) Event {
	return Event{Key: fmt.Sprintf("wrong-open-%d", n), Class: ClassNeedsYou,
		Body: "`factory/wrong` is for a merged pull request. You can label this one once it has merged; the label is removed until then."}
}

// WrongRestored says the label of pull request n's wrong call, made at called, is back.
func WrongRestored(n int, called time.Time) Event {
	return Event{Key: fmt.Sprintf("wrong-restored-%d-%d", n, called.Unix()), Class: ClassChanged,
		Body: "`factory/wrong` was removed by someone who may not take it back, so it is on again. A maintainer who removes it takes the call back."}
}

func wrongKey(n int) string { return fmt.Sprintf("wrong-%d", n) }

// Said reports whether the factory's comments among cs carry e's marker on pull request n, made after
// after. unedited counts only a comment nobody changed since.
func Said(cs []forge.Comment, login string, n int, e Event, after time.Time, unedited bool) bool {
	marker := Marker(fmt.Sprintf("pr-%d", n), e.Key)
	return slices.ContainsFunc(cs, func(c forge.Comment) bool {
		return login != "" && strings.EqualFold(c.Author, login) && strings.Contains(c.Body, marker) &&
			(!unedited || !c.Edited) && (after.IsZero() || c.At.After(after))
	})
}

// WrongAnnounced reports whether the factory said, after after, that pull request n is a wrong call.
// An announcement keeps its label from being taken off and lets a removal be undone; whether the
// call counts is the label events' alone.
func WrongAnnounced(cs []forge.Comment, login string, n int, after time.Time) bool {
	return Said(cs, login, n, Event{Key: wrongKey(n)}, after, true)
}

// MaxWrongReason bounds a wrong call's reason, in runes, as it is shown.
const MaxWrongReason = 300

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
