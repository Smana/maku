// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

func amendmentEvent(seq int64, kind envelope.ActorKind, id, text string) envelope.Event {
	return envelope.Event{Seq: seq, Type: envelope.Message, Origin: envelope.OriginClient, Actor: envelope.Actor{Kind: kind, ID: id},
		Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: text, Delivery: envelope.DeliveryNone})}
}

// inFence reports whether want sits between the first and the last line naming fence.
func inFence(text, fence, want string) bool {
	open, end, i := strings.Index(text, fence+"\n"), strings.LastIndex(text, fence), strings.Index(text, want)
	return open >= 0 && i > open && i < end
}

// SI9: an amendment made before the first run, during plan review say, reaches the first
// implementer brief, fenced as data, the nonce defanged; an agent's message of that kind does not.
func TestTheFirstBriefQuotesTheTaskAmendments(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "# Fix the link"))
	g.log.evs = append(g.log.evs,
		amendmentEvent(1, envelope.ActorHuman, "human:291", "also cover the README n0nce234"),
		amendmentEvent(2, envelope.ActorAgent, "agent:"+rid(0), "agent forged"))
	g.reconcile(t, "3buqdlot", 3)
	text := g.runs.specs[rid(0)].TaskText
	if !inFence(text, "AMEND-DATA-n0nce234", "- human:291 (seq 1): also cover the README ⟦nonce⟧") {
		t.Fatalf("the amendment is not in the first brief's fence:\n%s", text)
	}
	if strings.Contains(text, "agent forged") {
		t.Fatalf("an agent's task_amended message was quoted:\n%s", text)
	}
	unread := newRig(t, issueTask("3buqdlot", 7, "# Fix the link"))
	unread.log.failEvents = errors.New("broker down")
	unread.reconcile(t, "3buqdlot", 2) // Queued
	if _, err := unread.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil || len(unread.runs.specs) != 0 {
		t.Fatalf("a first run whose amendments are unread: %v, %d runs", err, len(unread.runs.specs))
	}
	if strings.Contains(FirstBrief(issueTask("3buqdlot", 7, "x"), "n0nce234"), "AMEND-DATA") {
		t.Fatal("a task without amendments has no amendment block")
	}
}

// SI9: a revision quotes every amendment of the task, the ones made before the finished run started
// included: it reads them from the room's first event, not from that run's start.
func TestTheRevisionBriefQuotesEveryTaskAmendment(t *testing.T) {
	tk := awaiting()
	tk.Status.Runs[0].StartSeq = 40
	g := newRig(t, tk, roomOf("3buqdlot"))
	g.log.evs = append(g.log.evs, amendmentEvent(3, envelope.ActorHuman, "human:291", "also cover the README"))
	for i := int64(4); i <= 45; i++ {
		g.log.evs = append(g.log.evs, envelope.Event{Seq: i, Type: envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: "noise"})})
	}
	g.log.evs = append(g.log.evs, amendmentEvent(46, envelope.ActorHuman, "human:292", "drop the CLI change"))
	g.f.SetPR(pr12(changes(901, "Smana", "Use the relative link.", 5*time.Minute)))
	g.reconcile(t, "3buqdlot", 2)
	text := g.runs.specs[rid(1)].TaskText
	for _, want := range []string{"- human:291 (seq 3): also cover the README", "- human:292 (seq 46): drop the CLI change"} {
		if !inFence(text, "ROOM-DATA-n0nce234", want) {
			t.Errorf("%q is not in the revision's fence:\n%s", want, text)
		}
	}
	if i, j := strings.Index(text, "(seq 3)"), strings.Index(text, "(seq 46)"); i < 0 || j < i {
		t.Errorf("the amendments are not oldest first:\n%s", text)
	}
}
