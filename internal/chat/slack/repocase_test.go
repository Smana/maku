// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
)

func TestCanonicalRepo(t *testing.T) {
	list := []string{"Smana/ai-native-ref", "Smana/cloud-native-ref"}
	for name, tc := range map[string]struct {
		repo, want string
		ok         bool
	}{
		"exact":              {"Smana/ai-native-ref", "Smana/ai-native-ref", true},
		"the planner's form": {"smana/ai-native-ref", "Smana/ai-native-ref", true},
		"shouting":           {"SMANA/CLOUD-NATIVE-REF", "Smana/cloud-native-ref", true},
		"not served":         {"smana/other", "", false},
		"empty":              {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := canonicalRepo(list, tc.repo)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("canonicalRepo(%q) = %q, %v; want %q, %v", tc.repo, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// The live case on gcp-0 (v0.43.0): the planner lowercases the repository, the channel lists it as
// GitHub spells it, and the Confirm was refused as "isn't served in this channel any more". The plan
// keeps the planner's form (its hash and the bound line cover it); the Filed marker is the channel's
// spelling.
func TestProposalConfirmRepositoryCase(t *testing.T) {
	for name, listed := range map[string]string{
		"canonical in the channel": "Smana/ai-native-ref",
		"lowercase in the channel": "smana/ai-native-ref",
	} {
		t.Run(name, func(t *testing.T) {
			rig := newAppRig(t, Channel{Repositories: []string{listed}, MaxCostUSD: 2})
			plan := planFixture(t, "slack-one-issue")
			plan.Repository = "smana/ai-native-ref" // what Compose answers with
			rig.slack.seed(Message{TS: proposalThreadTS, User: proposalAuthor, Text: "<@U0BOT> " + mentionWords})
			p, err := newProposal(plan, intake.Hash(plan), proposalAuthor, 1)
			if err != nil {
				t.Fatalf("newProposal: %v", err)
			}
			ts := "1729.0002"
			rig.slack.seed(Message{TS: ts, ThreadTS: proposalThreadTS, User: "U0BOT",
				Text: "Proposal v1 · " + p.Hash, Metadata: metaOf(t, proposalEventType, p)})
			rig.broker.room = "26zfnuxm"
			rig.broker.setPlan(plan, false, nil)
			card := openConfirm(t, rig, ts, plan, 1)
			if got := makuText(t, card); got != intent.TaskLine(plan.Repository, plan.Issues[0].Title) {
				t.Fatalf("maku_text %q: the bound line is the stored plan's own", got)
			}
			if got := pressTask(t, rig, card, proposalAuthor); got != "filed" {
				t.Fatalf("confirm:task: %q; the presser saw %+v", got, rig.slack.whispers())
			}
			rig.broker.mu.Lock()
			tasks := slices.Clone(rig.broker.tasks)
			rig.broker.mu.Unlock()
			if len(tasks) != 1 || tasks[0].PlanHash != p.Hash {
				t.Fatalf("filings %+v; want one under the plan's own hash", tasks)
			}
			edits := rig.slack.proposalEdits()
			if len(edits) != 1 || edits[0].meta == nil {
				t.Fatalf("edits: %+v", edits)
			}
			if mark, ok := edits[0].meta.markerPayload(); !ok || mark.Repo != listed || strings.Contains(edits[0].text, "isn't served") {
				t.Fatalf("marker %+v %v, text %q", mark, ok, edits[0].text)
			}
		})
	}
}
