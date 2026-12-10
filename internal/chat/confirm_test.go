// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/Smana/maku/internal/intent"
)

// R2: a Confirm is pure. The button's value is the spec's one shape (the target, th, by), th is
// intent.ConfirmHash over the exact text sent, and the card binds that same text; the click is
// checked against the value alone, its age taken from the card's own post time.
func TestConfirm_BindsAuthorTTLAndTextHash(t *testing.T) {
	posted := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	text := "  use the v2 API, not <v1> & retry  "

	card, err := ConfirmCard(ActionConfirmAnswer, ConfirmPayload{Room: "26zfnuxm"}, text, "U02DEF")
	if err != nil {
		t.Fatal(err)
	}
	if card.BoundText != text {
		t.Fatalf("the card binds %q, want the exact text %q", card.BoundText, text)
	}
	if len(card.Buttons) != 1 || card.Buttons[0].ActionID != ActionConfirmAnswer {
		t.Fatalf("buttons: %+v", card.Buttons)
	}
	var value map[string]string
	if err := json.Unmarshal([]byte(card.Buttons[0].Value), &value); err != nil {
		t.Fatalf("value %q: %v", card.Buttons[0].Value, err)
	}
	want := map[string]string{"room": "26zfnuxm", "th": intent.ConfirmHash(text), "by": "U02DEF"}
	if !maps.Equal(value, want) {
		t.Fatalf("value %v, want exactly %v", value, want)
	}

	click := ActionClick{ActionID: ActionConfirmAnswer, Value: card.Buttons[0].Value, MessageAt: posted, BoundText: card.BoundText}
	ttl := 10 * time.Minute

	cases := []struct {
		name    string
		user    string
		at      time.Time
		mutate  func(*ActionClick)
		wantErr error
	}{
		{name: "another user is not the requester", user: "U09XYZ", at: posted.Add(time.Minute), wantErr: ErrNotRequester},
		{name: "a click past confirmTTL is expired", user: "U02DEF", at: posted.Add(ttl + time.Second), wantErr: ErrConfirmExpired},
		{name: "a card with no post time is expired", user: "U02DEF", at: posted, mutate: func(c *ActionClick) { c.MessageAt = time.Time{} },
			wantErr: ErrConfirmExpired},
		{name: "a card showing other text fails the hash", user: "U02DEF", at: posted.Add(time.Minute),
			mutate: func(c *ActionClick) { c.BoundText = "use the v1 API" }, wantErr: ErrTextHash},
		{name: "a value the adapter did not write is malformed", user: "U02DEF", at: posted.Add(time.Minute),
			mutate: func(c *ActionClick) { c.Value = "v1|stop|26zfnuxm" }, wantErr: ErrConfirmMalformed},
		{name: "the requester inside the window confirms, after the refusals", user: "U02DEF", at: posted.Add(ttl)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := click
			if c.mutate != nil {
				c.mutate(&k)
			}
			got, err := CheckConfirm(k, c.user, c.at, ttl)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err %v, want %v", err, c.wantErr)
			}
			if c.wantErr == nil && (got.Room != "26zfnuxm" || got.By != "U02DEF" || got.TH != intent.ConfirmHash(text)) {
				t.Fatalf("payload %+v", got)
			}
		})
	}
}

// A Confirm with no free text binds no th, and a decision button carries no by: the value holds only
// the keys that apply.
func TestConfirm_ValueHoldsOnlyTheKeysThatApply(t *testing.T) {
	cases := []struct {
		name   string
		action string
		target ConfirmPayload
		text   string
		by     string
		want   map[string]string
	}{
		{name: "a stop binds the room and the requester", action: ActionConfirmStop, target: ConfirmPayload{Room: "26zfnuxm"}, by: "U02DEF",
			want: map[string]string{"room": "26zfnuxm", "by": "U02DEF"}},
		{name: "a filing binds the handoff and the plan hash", action: ActionConfirmTask,
			target: ConfirmPayload{Handoff: "abcdefghijklmnopqrstuvwxyz", PlanHash: "sha256:00"}, text: "Smana/x: fix it", by: "U02DEF",
			want: map[string]string{"handoff": "abcdefghijklmnopqrstuvwxyz", "planHash": "sha256:00", "th": intent.ConfirmHash("Smana/x: fix it"), "by": "U02DEF"}},
		{name: "a decision binds the approval and the branch and no requester", action: ActionDecideApprove,
			target: ConfirmPayload{Room: "26zfnuxm", Approval: "01M4A1B2C3D4E5F6G7H8J9K0MN", Branch: "agent/26zfnuxm"},
			want:   map[string]string{"room": "26zfnuxm", "approval": "01M4A1B2C3D4E5F6G7H8J9K0MN", "branch": "agent/26zfnuxm"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, err := ButtonValue(c.action, c.target, c.text, c.by)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]string
			if err := json.Unmarshal([]byte(v), &got); err != nil || !maps.Equal(got, c.want) {
				t.Fatalf("value %s (%v), want %v", v, err, c.want)
			}
		})
	}
	if _, err := ButtonValue(ActionConfirmStop, ConfirmPayload{Room: "26zfnuxm"}, "", ""); !errors.Is(err, ErrNotRequester) {
		t.Fatalf("a Confirm naming no one: %v", err)
	}
	if _, err := ConfirmCard(ActionDecideApprove, ConfirmPayload{Room: "26zfnuxm", Approval: "01M4A1B2C3D4E5F6G7H8J9K0MN"}, "", "U02DEF"); !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("a decide Confirm card: %v", err)
	}
	if _, err := ButtonValue("factory_act_confirm", ConfirmPayload{Room: "26zfnuxm"}, "", "U02DEF"); !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("an adapter-local id: %v", err)
	}
}

// R3: the write grammar is the broker's closed set, and only decide:* is exempt from the requester.
func TestActions_GrammarIsClosed(t *testing.T) {
	for _, id := range WriteActions {
		if !IsWriteAction(id) {
			t.Errorf("%s is not a write action", id)
		}
		if got, want := NeedsRequester(id), id != ActionDecideApprove && id != ActionDecideDeny; got != want {
			t.Errorf("NeedsRequester(%s) = %v", id, got)
		}
	}
	for _, id := range []string{"retry:deeper", "confirm:decide", "factory_act_confirm", ""} {
		if IsWriteAction(id) {
			t.Errorf("%q is in the grammar", id)
		}
	}
	if len(WriteActions) != 16 {
		t.Fatalf("%d write actions, want 16", len(WriteActions))
	}
}
