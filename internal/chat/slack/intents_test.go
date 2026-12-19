// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
)

// retiredRig is a filed thread in a channel with legacy Tier-1 config keys set.
func retiredRig(t *testing.T, ch Channel) (*appRig, *answerBroker) {
	t.Helper()
	rig, _ := withProposals(t)
	c := rig.app.Channels["C03"]
	c.Intents, c.CollectReplies = ch.Intents, ch.CollectReplies
	rig.app.Channels["C03"] = c
	filedThread(rig, answerRoom)
	rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
	sum := answerSummary()
	sum.Status.State = summary.StateRunning
	ab := &answerBroker{stubBroker: rig.broker, sum: sum}
	rig.app.Broker = ab
	rig.broker.intentResult = IntentResult{Intent: "stop", Confidence: 0.9, TextHash: intent.TextHash("")}
	return rig, ab
}

func intentCounts(rig *appRig) map[string]int { return rig.metrics.counted("intent") }

// D7: Tier-0 phrases via @maku never reach any classifier.
func TestTierZeroNeverReachesTheClassifier(t *testing.T) {
	for _, phrase := range chat.Phrases() {
		t.Run(phrase, func(t *testing.T) {
			rig, _ := retiredRig(t, Channel{Intents: IntentsOn, CollectReplies: true})
			rig.threadMention("U02DEF", "1729.9001", phrase)
			if n := len(rig.broker.intents); n != 0 {
				t.Fatalf("%q reached the classifier %d times", phrase, n)
			}
			if got := intentCounts(rig); len(got) != 0 {
				t.Fatalf("tier 1 counted %v for a tier 0 phrase", got)
			}
		})
	}
}

// D7: legacy intents (shadow/on) and collectReplies are no-ops: zero IntentClassify calls are made
// for either bare replies (which stay silent) or explicit @maku mentions with unknown text.
func TestTier1RetiredNeverClassifies(t *testing.T) {
	for _, tc := range []struct {
		name string
		ch   Channel
	}{
		{"shadow", Channel{Intents: IntentsShadow}},
		{"shadow+collect", Channel{Intents: IntentsShadow, CollectReplies: true}},
		{"on", Channel{Intents: IntentsOn}},
		{"on+collect", Channel{Intents: IntentsOn, CollectReplies: true}},
		{"off", Channel{Intents: IntentsOff}},
	} {
		t.Run(tc.name+"/bare reply stays silent", func(t *testing.T) {
			rig, ab := retiredRig(t, tc.ch)
			rig.replySaid("U02DEF", "1729.9001", "please stop the task")
			if len(rig.broker.intents) != 0 || len(ab.rooms) != 0 {
				t.Fatalf("intents %v, reads %v; want zero", rig.broker.intents, ab.rooms)
			}
			if len(rig.posts()) != 0 || len(intentCounts(rig)) != 0 {
				t.Fatalf("posts %+v, intent counts %v; want silence", rig.posts(), intentCounts(rig))
			}
		})
		t.Run(tc.name+"/mention unknown hints without classifying", func(t *testing.T) {
			rig, ab := retiredRig(t, tc.ch)
			rig.threadMention("U02DEF", "1729.9001", "please stop the task")
			if len(rig.broker.intents) != 0 || len(ab.rooms) != 0 {
				t.Fatalf("intents %v, reads %v; want zero", rig.broker.intents, ab.rooms)
			}
			posts := rig.posts()
			if len(posts) != 1 || !strings.Contains(posts[0].text, "I only understand these here") {
				t.Fatalf("posts = %+v, want unknown help line", posts)
			}
			if len(intentCounts(rig)) != 0 {
				t.Fatalf("intent counts = %v, want empty", intentCounts(rig))
			}
		})
	}
}

func TestAMentionWithAPullRequestIsAReview(t *testing.T) {
	rig, base := withProposals(t)
	plan := clonePlan(t, base)
	plan.Issues[0].Outcome = intake.OutcomeReview
	plan.Issues[0].OutcomeInferred = true
	plan.Issues[0].Roles = []string{"reviewer"}
	plan.Issues[0].Body = "## What is wrong\nReview https://github.com/Smana/ai-native-ref/pull/42\n## What it should be\nVerdict posted.\n## Acceptance check\nVerdict comment on PR #42."
	rig.broker.setPlan(plan, false, nil)

	rig.mention("C03", "1729.5001", "<@U0BOT> please review <https://github.com/Smana/ai-native-ref/pull/42|PR #42>")

	if len(rig.broker.handoffs) != 1 {
		t.Fatalf("expected 1 handoff call, got %d", len(rig.broker.handoffs))
	}
	gotText := rig.broker.handoffs[0].Text
	if !strings.Contains(gotText, "https://github.com/Smana/ai-native-ref/pull/42") || strings.Contains(gotText, "<https://") {
		t.Fatalf("expected unwrapped PR URL in handoff text, got %q", gotText)
	}
	if intake.InferOutcome(gotText) != intake.OutcomeReview {
		t.Fatalf("expected InferOutcome=%q for %q", intake.OutcomeReview, gotText)
	}
	posts := rig.posts()
	if len(posts) == 0 || !strings.Contains(posts[0].text, "review") {
		t.Fatalf("expected review plan posted, got %+v", posts)
	}
}
