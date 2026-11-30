// SPDX-License-Identifier: Apache-2.0

package store_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/brief"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
)

// Every later brief quotes the task's amendments (chat v5 §4.4, SI9): the sources hold each human
// task_amended message, the newest MaxBriefAmendments, in seq order, and the brief a run started
// from the room page receives (humanapi's startrun: BriefSources, then brief.Build) quotes them
// inside its fence. An agent's message of that kind is not one.
func TestBriefSourcesIncludeTaskAmendments(t *testing.T) {
	ctx := t.Context()
	s, _ := store.OpenForTest(t)
	room := store.RoomForTest
	amend := func(n int64, text string) envelope.Draft {
		return envelope.Draft{RoomID: room, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:own"}, Type: envelope.Message,
			Origin: envelope.OriginClient, OriginClient: "human:own:amend", OriginSeq: n,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: text, Delivery: envelope.DeliveryNone})}
	}
	agent := func(n int64, typ envelope.Type, payload any) envelope.Draft {
		return envelope.Draft{RoomID: room, RunID: "7f3cq2xz",
			Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz", Role: "implementer"},
			Type:  typ, Origin: envelope.OriginClient, OriginClient: "agent:7f3cq2xz:tools", OriginSeq: n, Payload: envelope.Must(payload)}
	}
	appendOK := func(d envelope.Draft) int64 {
		t.Helper()
		ev, _, err := s.Append(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return ev.Seq
	}
	first := appendOK(amend(1, "also cover the README"))
	handoff := appendOK(agent(1, envelope.Handoff, envelope.HandoffPayload{FromRole: "implementer", ToRole: "reviewer", Summary: "done", Commit: "2222222"}))
	appendOK(agent(2, envelope.Message, envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: "agent forged", Delivery: envelope.DeliveryNone}))
	second := appendOK(amend(2, "drop the CLI change"))
	got, err := s.BriefSources(ctx, room)
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, ev := range got {
		seqs = append(seqs, ev.Seq)
	}
	if !slices.Equal(seqs, []int64{first, handoff, second}) {
		t.Fatalf("sources %v, want [%d %d %d]", seqs, first, handoff, second)
	}
	b, _ := brief.Build(room, "implementer", got, nil, "n0nce234")
	open, end := strings.Index(b, "\nROOM-DATA-n0nce234\n"), strings.LastIndex(b, "ROOM-DATA-n0nce234")
	for _, want := range []string{"also cover the README", "drop the CLI change"} {
		if i := strings.Index(b, want); i < open || i > end {
			t.Errorf("%q is not in the brief's fence:\n%s", want, b)
		}
	}
	if strings.Contains(b, "agent forged") {
		t.Errorf("an agent's task_amended message was quoted:\n%s", b)
	}
	if got, err := s.BriefSourcesThrough(ctx, room, handoff); err != nil || len(got) != 2 {
		t.Fatalf("through seq %d: %+v, %v", handoff, got, err)
	}
	for i := range store.MaxBriefAmendments {
		appendOK(amend(int64(10+i), "more"))
	}
	if got, err = s.BriefSources(ctx, room); err != nil {
		t.Fatal(err)
	}
	if n := len(got); n != store.MaxBriefAmendments+1 || got[0].Seq != handoff {
		t.Fatalf("%d sources from seq %d: want the handoff and the newest %d amendments", n, got[0].Seq, store.MaxBriefAmendments)
	}
}
