// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"strings"
	"testing"
)

func TestAdviceMetricsUseClosedLabelsAndMakuNames(t *testing.T) {
	ctx := t.Context()
	var nilSet *Set
	nilSet.AdviceAsked(ctx)
	nilSet.AdviceAnswered(ctx, "off_course")
	nilSet.AdviceTip(ctx, "scope", "offered")
	nilSet.AdviceFix(ctx, "rule", "sent")

	exp, err := NewExporter(BrokerBuildInfo, "v1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.AdviceAsked(ctx)
	s.AdviceAnswered(ctx, "off_course")
	s.AdviceAnswered(ctx, "secret-user-text")
	s.AdviceTip(ctx, "scope", "offered")
	s.AdviceTip(ctx, "unknown-entry", "bogus-result")
	s.AdviceFix(ctx, "rule", "sent")
	s.AdviceFix(ctx, "rule", "already")
	s.AdviceFix(ctx, "issue", "dismissed")
	s.AdviceFix(ctx, "issue", "closed")
	s.AdviceFix(ctx, "weird-kind", "weird-result")

	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_rooms_advice_questions_total 1`,
		`maku_rooms_advice_answers_total{answer="off_course"} 1`,
		`maku_rooms_advice_answers_total{answer="other"} 1`,
		`maku_rooms_advice_tips_total{entry="scope",result="offered"} 1`,
		`maku_rooms_advice_tips_total{entry="other",result="other"} 1`,
		`maku_rooms_advice_fixes_total{kind="rule",result="sent"} 1`,
		`maku_rooms_advice_fixes_total{kind="rule",result="already"} 1`,
		`maku_rooms_advice_fixes_total{kind="issue",result="dismissed"} 1`,
		`maku_rooms_advice_fixes_total{kind="issue",result="closed"} 1`,
		`maku_rooms_advice_fixes_total{kind="other",result="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"secret-user-text", "unknown-entry", "bogus-result", "weird-kind", "weird-result"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("unbounded value %q leaked into metrics", forbidden)
		}
	}
}
