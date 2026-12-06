// SPDX-License-Identifier: Apache-2.0

package reasons

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEveryReasonHasShortLongAndNextWords(t *testing.T) {
	if len(Codes()) < 100 {
		t.Fatalf("only %d reasons migrated", len(Codes()))
	}
	for _, code := range Codes() {
		w := For(code)
		if w.Short == "" || w.Long == "" || w.Next == "" {
			t.Errorf("%s: %+v", code, w)
		}
		if !utf8.ValidString(w.Short) || utf8.RuneCountInString(w.Short) > 40 {
			t.Errorf("%s: short label %q is invalid or too long", code, w.Short)
		}
		if !strings.Contains(w.Long, "policy-bot") {
			continue
		}
		t.Errorf("%s mentions policy-bot with policy-bot off: %q", code, w.Long)
	}
}

func TestPolicyBotWordsRequireTheSwitch(t *testing.T) {
	if got := For("policy_absent").Long; strings.Contains(got, "policy-bot") {
		t.Fatalf("default wording names policy-bot: %q", got)
	}
	if got := For("policy_absent", true).Long; !strings.Contains(got, "policy-bot") {
		t.Fatalf("legacy policy-bot wording lost its name: %q", got)
	}
}

func TestMarkdownComesFromTheTable(t *testing.T) {
	got := Markdown("no_policy_matched")
	for _, want := range []string{"| Reason | Means | Next step |", "`no_policy_matched`", For("no_policy_matched").Next} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// Developer review gap 8: the reasons a developer meets most each name one thing a developer or a
// maintainer does next, without kubectl. Taken from the reasons the review names; with no live
// metrics to rank them, the plan records the choice.
func TestTheCommonReasonsNameANextStep(t *testing.T) {
	for _, code := range DeveloperReasons {
		w := For(code)
		if w.Next == "" || w.Next == "a maintainer reviews the task and chooses the next step" || strings.Contains(w.Next, "kubectl") {
			t.Errorf("%s: %q", code, w.Next)
		}
	}
	if len(DeveloperReasons) != 20 {
		t.Errorf("%d reasons", len(DeveloperReasons))
	}
}

func TestSkillSecurityIncludesOverrideReason(t *testing.T) {
	w := For("skill_security")
	const want = "/factory skill-override <head> <reason>"
	if !strings.Contains(w.Long, want) || !strings.Contains(w.Next, want) {
		t.Fatalf("skill_security = %+v, want %q in Long and Next", w, want)
	}
}
