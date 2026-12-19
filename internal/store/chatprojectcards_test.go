// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"
)

func TestStore_ChatProjectCards(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	cardA := ChatProjectCard{
		Provider:  "slack",
		Workspace: "T01ABC",
		ProjectID: "p234567a",
		ChannelID: "C02BETA",
		MessageID: "1700000010.000100",
	}
	cardB := ChatProjectCard{
		Provider:  "slack",
		Workspace: "T01ABC",
		ProjectID: "p234567a",
		ChannelID: "C01ALPHA",
		MessageID: "1700000011.000100",
	}
	otherWS := ChatProjectCard{
		Provider:  "slack",
		Workspace: "T02XYZ",
		ProjectID: "p234567a",
		ChannelID: "C01ALPHA",
		MessageID: "1700000099.000100",
	}
	for _, c := range []ChatProjectCard{cardA, cardB, otherWS} {
		if err := s.UpsertChatProjectCard(ctx, c, now); err != nil {
			t.Fatalf("UpsertChatProjectCard(%+v): %v", c, err)
		}
	}

	got, found, err := s.GetChatProjectCard(ctx, "slack", "T01ABC", "p234567a", "C01ALPHA", now)
	if err != nil || !found {
		t.Fatalf("GetChatProjectCard = (%+v, %v, %v), want found", got, found, err)
	}
	if got.MessageID != "1700000011.000100" || !got.UpdatedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(ChatProjectCardTTL)) {
		t.Fatalf("GetChatProjectCard = %+v", got)
	}

	// Upsert replaces message_id and refreshes timestamps.
	later := now.Add(2 * time.Hour)
	updated := cardB
	updated.MessageID = "1700000012.000200"
	if err := s.UpsertChatProjectCard(ctx, updated, later); err != nil {
		t.Fatalf("UpsertChatProjectCard(update): %v", err)
	}
	got, found, err = s.GetChatProjectCard(ctx, "slack", "T01ABC", "p234567a", "C01ALPHA", later)
	if err != nil || !found || got.MessageID != "1700000012.000200" || !got.ExpiresAt.Equal(later.Add(ChatProjectCardTTL)) {
		t.Fatalf("after update = (%+v, %v, %v)", got, found, err)
	}

	// List returns live cards for (provider, workspace, projectID) ordered by channel_id.
	list, err := s.ListChatProjectCards(ctx, "slack", "T01ABC", "p234567a", later)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListChatProjectCards = (%+v, %v), want 2", list, err)
	}
	if list[0].ChannelID != "C01ALPHA" || list[0].MessageID != "1700000012.000200" ||
		list[1].ChannelID != "C02BETA" || list[1].MessageID != "1700000010.000100" {
		t.Fatalf("ListChatProjectCards order/values = %+v", list)
	}

	// Scoped to (provider, workspace) and empty returns non-nil slice.
	if _, found, err := s.GetChatProjectCard(ctx, "teams", "T01ABC", "p234567a", "C01ALPHA", later); err != nil || found {
		t.Fatalf("wrong provider = (%v, %v), want (false, nil)", found, err)
	}
	empty, err := s.ListChatProjectCards(ctx, "slack", "T01ABC", "z234567z", later)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("ListChatProjectCards(empty) = (%#v, %v), want non-nil empty slice", empty, err)
	}

	// Expired reads as absent.
	pastTTL := later.Add(ChatProjectCardTTL + time.Second)
	if _, found, err := s.GetChatProjectCard(ctx, "slack", "T01ABC", "p234567a", "C01ALPHA", pastTTL); err != nil || found {
		t.Fatalf("expired GetChatProjectCard = (%v, %v), want (false, nil)", found, err)
	}
	if list, err := s.ListChatProjectCards(ctx, "slack", "T01ABC", "p234567a", pastTTL); err != nil || len(list) != 0 {
		t.Fatalf("expired ListChatProjectCards = (%+v, %v), want empty", list, err)
	}

	// Retention cannot select non-expiry columns, purges expired rows via PurgeExpired & PurgeChatProjectCards.
	if err := run(ctx, retention, `SELECT message_id FROM chat_project_cards`); err == nil {
		t.Fatal("rooms_retention selected message_id from chat_project_cards")
	}
	exec(t, super, `UPDATE chat_project_cards SET expires_at = now() - interval '1 minute' WHERE channel_id = 'C02BETA'`)
	r := chatRetention(t, retention)
	if _, _, err := r.PurgeExpired(ctx); err != nil {
		t.Fatalf("PurgeExpired: %v", err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_project_cards`); got != "2" {
		t.Fatalf("rows left after PurgeExpired = %s, want 2", got)
	}
	exec(t, super, `UPDATE chat_project_cards SET expires_at = now() - interval '1 minute' WHERE workspace_id = 'T02XYZ'`)
	if n, err := r.PurgeChatProjectCards(ctx, time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("PurgeChatProjectCards = (%d, %v), want (1, nil)", n, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_project_cards`); got != "1" {
		t.Fatalf("rows left after PurgeChatProjectCards = %s, want 1", got)
	}
}
