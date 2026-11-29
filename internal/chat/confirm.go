// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/intent"
)

// A Confirm is stateless (R2): everything a click is checked against lives in the button's value and
// in the card's own post time, which the provider echoes on the click, so a confirm survives a restart
// and any replica can take its click. The broker runs the same checks again on a signed click; these
// are the adapter's, so an unsigned transport and a stale card answer before any broker call.

// DefaultConfirmTTL is how long a Confirm card stays clickable (the broker's confirmTTL default).
const DefaultConfirmTTL = 10 * time.Minute

// The refusals of a Confirm click and of a value that cannot be built.
var (
	ErrNotRequester     = errors.New("chat: only the requester may confirm")
	ErrConfirmExpired   = errors.New("chat: the confirm has expired")
	ErrTextHash         = errors.New("chat: the card's text is not the text the confirm bound")
	ErrConfirmMalformed = errors.New("chat: the button's value is not a confirm")
	ErrUnknownAction    = errors.New("chat: the action is not in the write grammar")
)

// ButtonValue is the value a grammar button carries: the target, th over text when text is not empty
// (intent.ConfirmHash, the broker's one definition), and by on every button but a decision's.
func ButtonValue(action string, target ConfirmPayload, text, by string) (string, error) {
	if !IsWriteAction(action) {
		return "", fmt.Errorf("%w: %q", ErrUnknownAction, action)
	}
	v := target
	v.TH, v.By = "", ""
	if text != "" {
		v.TH = intent.ConfirmHash(text)
	}
	if NeedsRequester(action) {
		if by == "" {
			return "", ErrNotRequester
		}
		v.By = by
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ConfirmCard is the Confirm card for action on target, posted for by: its one button carries
// ButtonValue, and the card binds text, the exact words the click will send, in its bound block.
// The adapter adds its own Cancel and renders the card.
func ConfirmCard(action string, target ConfirmPayload, text, by string) (Card, error) {
	if !NeedsRequester(action) {
		// A decision is its card's own button, never a Confirm.
		return Card{}, fmt.Errorf("%w: %q has no Confirm", ErrUnknownAction, action)
	}
	v, err := ButtonValue(action, target, text, by)
	if err != nil {
		return Card{}, err
	}
	return Card{Text: text, BoundText: text, Buttons: []Button{{ActionID: action, Label: "Confirm", Value: v, Style: StylePrimary}}}, nil
}

// CheckConfirm is a Confirm click's check, before any broker call: the value is one the adapter
// wrote, user is the requester it names, the card was posted no more than ttl before now, and the
// card still shows the text th binds. It answers the value, whose target and the card's BoundText
// are what the broker is sent. A refusal changes nothing, so the requester may still confirm.
func CheckConfirm(click ActionClick, user string, now time.Time, ttl time.Duration) (ConfirmPayload, error) {
	if !IsWriteAction(click.ActionID) {
		return ConfirmPayload{}, ErrUnknownAction
	}
	var v ConfirmPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(click.Value)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil || dec.More() {
		return ConfirmPayload{}, ErrConfirmMalformed
	}
	if NeedsRequester(click.ActionID) && (v.By == "" || subtle.ConstantTimeCompare([]byte(v.By), []byte(user)) != 1) {
		return ConfirmPayload{}, ErrNotRequester
	}
	if ttl <= 0 {
		ttl = DefaultConfirmTTL
	}
	if NeedsRequester(click.ActionID) && (click.MessageAt.IsZero() || now.Sub(click.MessageAt) > ttl) {
		return ConfirmPayload{}, ErrConfirmExpired
	}
	if v.TH != "" && subtle.ConstantTimeCompare([]byte(v.TH), []byte(intent.ConfirmHash(click.BoundText))) != 1 {
		return ConfirmPayload{}, ErrTextHash
	}
	return v, nil
}
