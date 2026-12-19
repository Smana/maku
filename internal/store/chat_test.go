// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/store/migrations"
)

func chatRetention(t *testing.T, dsn string) *Store {
	t.Helper()
	r, err := Open(context.Background(), dsn, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

// The migration copies slack_links into chat_links as provider slack and leaves both legacy
// tables in place for one release (ruling R1 reversed): replicas of the previous release keep
// minting and redeeming codes in slack_link_codes during the rolling update. slack_link_codes is
// not copied: its codes live 10 minutes. The next minor's cleanup migration drops both.
func TestChatSeamMigrationCopiesSlackLinks(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	files, err := migrations.Files()
	if err != nil {
		t.Fatal(err)
	}
	// Located by name and migrated up to, so a later migration never skips this test.
	seam := slices.IndexFunc(files, func(f migrations.File) bool { return strings.HasSuffix(f.Name, "_chat_seam.sql") })
	if seam < 0 {
		t.Fatal("no chat_seam migration")
	}
	dsn := emptyOwnedDB(t)
	if _, err := migrate(t.Context(), dsn, files[:seam], log); err != nil {
		t.Fatal(err)
	}
	exec(t, dsn, `INSERT INTO slack_links (team_id, user_id, handle, display_name, sub, linked_at)
		VALUES ('T01ABC', 'U02DEF', 'dana', 'Dana', 'zsub1', '2026-11-01T10:00:00Z')`)
	exec(t, dsn, `INSERT INTO slack_link_codes (code_sha256, team_id, user_id, expires_at)
		VALUES (sha256('x'::bytea), 'T01ABC', 'U02DEF', now() + interval '5 minutes')`)
	if _, err := migrate(t.Context(), dsn, files[:seam+1], log); err != nil {
		t.Fatal(err)
	}
	if got := query(t, dsn, `SELECT provider || '/' || workspace_id || '/' || user_id || '/' || sub || '/' || handle || '/' || display_name
		FROM chat_links`); got != "slack/T01ABC/U02DEF/zsub1/dana/Dana" {
		t.Fatalf("copied link: %q", got)
	}
	if got := query(t, dsn, `SELECT count(*)::text FROM slack_links`); got != "1" {
		t.Fatalf("slack_links rows: %s", got)
	}
	if got := query(t, dsn, `SELECT count(*)::text FROM slack_link_codes`); got != "1" {
		t.Fatalf("slack_link_codes rows: %s", got)
	}
	if got := query(t, dsn, `SELECT count(*)::text FROM chat_link_codes`); got != "0" {
		t.Fatalf("chat_link_codes rows: %s, want no copy", got)
	}
}

// An unlink on the new broker also removes the user's legacy slack_links row (v5 §1.1): the next
// minor's cleanup migration copies slack_links into chat_links once more, and a stale row would
// bring back a link its user or an admin removed after the upgrade.
func TestStore_UnlinkChat_RemovesTheLegacySlackRow(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	seed := func(team, user, sub string) {
		t.Helper()
		exec(t, super, `INSERT INTO slack_links (team_id, user_id, handle, display_name, sub, linked_at)
			VALUES ('`+team+`', '`+user+`', 'h', 'N', '`+sub+`', now()) ON CONFLICT DO NOTHING`)
		exec(t, super, `INSERT INTO chat_links (provider, workspace_id, user_id, sub, linked_at, updated_at)
			VALUES ('slack', '`+team+`', '`+user+`', '`+sub+`', now(), now()) ON CONFLICT DO NOTHING`)
	}
	legacy := func(team, user string) string {
		return query(t, super, `SELECT count(*)::text FROM slack_links WHERE team_id = '`+team+`' AND user_id = '`+user+`'`)
	}
	seed("T01ABC", "U01", "dana")
	seed("T01ABC", "U02", "dana")
	seed("T01ABC", "U03", "eve")

	// Another account's unlink removes neither row.
	if gone, err := s.UnlinkChat(ctx, "slack", "T01ABC", "U03", "dana"); err != nil || gone || legacy("T01ABC", "U03") != "1" {
		t.Fatalf("another account's: %v %v, legacy %s", gone, err, legacy("T01ABC", "U03"))
	}
	// The account's own, and the chat user's own (sub ""), remove both.
	if gone, err := s.UnlinkChat(ctx, "slack", "T01ABC", "U01", "dana"); err != nil || !gone || legacy("T01ABC", "U01") != "0" {
		t.Fatalf("account unlink: %v %v, legacy %s", gone, err, legacy("T01ABC", "U01"))
	}
	if gone, err := s.UnlinkSlack(ctx, "T01ABC", "U02", ""); err != nil || !gone || legacy("T01ABC", "U02") != "0" {
		t.Fatalf("user unlink: %v %v, legacy %s", gone, err, legacy("T01ABC", "U02"))
	}
	// A link made on an old replica during the rolling update lives in slack_links only: unlinking
	// it on the new broker removes it too.
	exec(t, super, `INSERT INTO slack_links (team_id, user_id, handle, display_name, sub, linked_at) VALUES ('T01ABC', 'U04', '', '', 'eve', now())`)
	if gone, err := s.UnlinkChat(ctx, "slack", "T01ABC", "U04", "eve"); err != nil || !gone || legacy("T01ABC", "U04") != "0" {
		t.Fatalf("legacy-only unlink: %v %v, legacy %s", gone, err, legacy("T01ABC", "U04"))
	}
	// Another provider never touches slack_links.
	if _, err := s.UnlinkChat(ctx, "teams", "T01ABC", "U03", ""); err != nil || legacy("T01ABC", "U03") != "1" {
		t.Fatalf("teams unlink touched slack_links: %v %s", err, legacy("T01ABC", "U03"))
	}
}

func TestStore_ChatLinks_UpsertLookupUnlink(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	mint := func(code, provider, ws, user string) {
		t.Helper()
		c := ChatCode{Provider: provider, Workspace: ws, User: user, Handle: "h", Name: "N", Expires: now.Add(10 * time.Minute)}
		if err := s.MintChatCode(ctx, codeHash(code), c, now); err != nil {
			t.Fatal(err)
		}
	}
	mint("a", "teams", "tenant1", "u1")
	if _, err := s.LinkChat(ctx, codeHash("a"), "slack", "tenant1", "zsub", now); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a code links under another provider: %v", err)
	}
	if _, err := s.SlackCode(ctx, codeHash("a"), now); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a teams code reads as slack: %v", err)
	}
	if c, err := s.LinkChat(ctx, codeHash("a"), "teams", "tenant1", "zsub", now); err != nil || c.User != "u1" || c.Handle != "h" {
		t.Fatalf("link: %+v %v", c, err)
	}
	mint("b", "slack", "T01ABC", "u1")
	if _, err := s.LinkChat(ctx, codeHash("b"), "slack", "T01ABC", "zsub", now); err != nil {
		t.Fatal(err)
	}
	// The same user id in another provider is another link.
	if sub, found, err := s.ChatLink(ctx, "teams", "tenant1", "u1"); err != nil || !found || sub != "zsub" {
		t.Fatalf("lookup: %q %v %v", sub, found, err)
	}
	if _, found, _ := s.ChatLink(ctx, "teams", "tenant1", "nobody"); found {
		t.Fatal("an unknown user is linked")
	}
	links, err := s.ChatLinksOf(ctx, "zsub")
	if err != nil || len(links) != 2 {
		t.Fatalf("by sub: %+v %v", links, err)
	}
	if sl, _ := s.SlackLinksOf(ctx, "zsub"); len(sl) != 1 || sl[0].Team != "T01ABC" {
		t.Fatalf("slack view: %+v", sl)
	}
	if gone, err := s.UnlinkChat(ctx, "teams", "tenant1", "u1", "other"); err != nil || gone {
		t.Fatalf("another account unlinked: %v %v", gone, err)
	}
	if gone, err := s.UnlinkChat(ctx, "teams", "tenant1", "u1", "zsub"); err != nil || !gone {
		t.Fatalf("unlink: %v %v", gone, err)
	}
	if _, found, _ := s.ChatLink(ctx, "teams", "tenant1", "u1"); found {
		t.Fatal("still linked")
	}
	if _, found, _ := s.ChatLink(ctx, "slack", "T01ABC", "u1"); !found {
		t.Fatal("the slack link went with it")
	}
}

func TestStore_ChatLinkCodes_MintConsumeExpire(t *testing.T) {
	ctx := t.Context()
	s, _, retention, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	c := ChatCode{Provider: "slack", Workspace: "T01ABC", User: "U02DEF", Expires: now.Add(10 * time.Minute)}
	if err := s.MintChatCode(ctx, codeHash("one"), c, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkChat(ctx, codeHash("one"), "slack", "T01ABC", "zsub", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkChat(ctx, codeHash("one"), "slack", "T01ABC", "zsub", now); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("a consumed code links again: %v", err)
	}
	if err := s.MintChatCode(ctx, codeHash("two"), c, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChatCode(ctx, codeHash("two"), now.Add(11*time.Minute)); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("an expired code reads: %v", err)
	}
	if _, err := s.LinkChat(ctx, codeHash("two"), "slack", "T01ABC", "zsub", now.Add(11*time.Minute)); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("an expired code links: %v", err)
	}
	// Purge: within a day of expiry keeps the rows (the consumed one too: it expired 10 minutes on).
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatLinkCodes(ctx, now); err != nil || n != 0 {
		t.Fatalf("purge too early: %d %v", n, err)
	}
}

func TestStore_ChatThreads_UpsertGetByThreadAndRoom(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	th := ChatThread{Provider: "slack", Workspace: "T01ABC", Channel: "D01", Thread: "1700000000.000100", RoomID: "room-1",
		Repository: "Smana/maku", AuthorUser: "U1", FilerUser: "U2", IsDM: true, FeedChannelID: "C9", FeedMessageID: "m1",
		PinnedMessageID: "p1", TaskID: "t1", RootMessageID: "1700000000.000050", ProjectID: "p234567a"}
	if err := s.UpsertChatThread(ctx, th, now); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ChatThreads(ctx, "slack", "T01ABC", "D01", "1700000000.000100", now)
	if err != nil || len(rows) != 1 {
		t.Fatalf("by thread: %+v %v", rows, err)
	}
	if got := rows[0]; got.RoomID != "room-1" || !got.IsDM || got.AuthorUser != "U1" || got.FilerUser != "U2" ||
		got.FeedChannelID != "C9" || got.FeedMessageID != "m1" || got.PinnedMessageID != "p1" || got.TaskID != "t1" ||
		got.EndMessageID != "" || got.DoneMentioned || got.Coordination != "" ||
		got.RootMessageID != "1700000000.000050" || got.ProjectID != "p234567a" ||
		!got.ExpiresAt.Equal(now.Add(ChatThreadTTL)) {
		t.Fatalf("by thread: %+v", got)
	}
	if got, found, err := s.ChatThreadByRoom(ctx, "slack", "T01ABC", "room-1", now); err != nil || !found || got.Thread != "1700000000.000100" {
		t.Fatalf("by room: %+v %v %v", got, found, err)
	}
	if _, found, _ := s.ChatThreadByRoom(ctx, "teams", "T01ABC", "room-1", now); found {
		t.Fatal("a room reads under another provider")
	}
	if rows, err := s.ChatThreads(ctx, "slack", "T01ABC", "D01", "nope", now); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("an unbound thread: %#v %v, want an empty list", rows, err)
	}
	// Patch sets only the non-nil fields and refreshes the expiry.
	pin, end, coord, root, proj, done := "p2", "1700000000.000900", "parent", "1700000000.000099", "p234567b", true
	later := now.Add(24 * time.Hour)
	if ok, err := s.PatchChatThread(ctx, "slack", "T01ABC", "room-1",
		ChatThreadPatch{PinnedMessageID: &pin, EndMessageID: &end, DoneMentioned: &done, Coordination: &coord,
			RootMessageID: &root, ProjectID: &proj}, later); err != nil || !ok {
		t.Fatalf("patch: %v %v", ok, err)
	}
	got, _, _ := s.ChatThreadByRoom(ctx, "slack", "T01ABC", "room-1", later)
	if got.PinnedMessageID != "p2" || got.FeedMessageID != "m1" || got.EndMessageID != end || !got.DoneMentioned ||
		got.Coordination != "parent" || got.RootMessageID != root || got.ProjectID != proj ||
		!got.ExpiresAt.Equal(later.Add(ChatThreadTTL)) || !got.CreatedAt.Equal(now) {
		t.Fatalf("patched: %+v", got)
	}
	if ok, err := s.PatchChatThread(ctx, "slack", "T01ABC", "room-nope", ChatThreadPatch{}, later); err != nil || ok {
		t.Fatalf("patch of nothing: %v %v", ok, err)
	}
	// An expired binding reads as absent.
	if rows, _ := s.ChatThreads(ctx, "slack", "T01ABC", "D01", "1700000000.000100", later.Add(ChatThreadTTL+time.Second)); len(rows) != 0 {
		t.Fatal("an expired thread reads")
	}
	// Retention deletes the expired and keeps the live (RLS compares with the server clock).
	live := th
	live.Thread, live.RoomID = "live", "room-2"
	if err := s.UpsertChatThread(ctx, live, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	exec(t, super, `UPDATE chat_threads SET expires_at = now() - interval '1 minute' WHERE room_id = 'room-1'`)
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatThreads(ctx, time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if got := query(t, super, `SELECT string_agg(room_id, ',') FROM chat_threads`); got != "room-2" {
		t.Fatalf("left: %s", got)
	}
}

// One thread hosts several rooms (R-B2): a wholePlans plan's secondary rooms and a coordination
// family are followed in the thread their request was made in, and an upkeep row names no author or
// filer. Reading the thread answers every live room, oldest first.
func TestStore_ChatThreads_ManyRoomsPerThread(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	for i, room := range []string{"room-a", "room-b", "room-c"} {
		th := ChatThread{Provider: "slack", Workspace: "T01ABC", Channel: "C01", Thread: "1.1", RoomID: room,
			Repository: "Smana/maku", AuthorUser: "U1", FilerUser: "U1"}
		if room == "room-c" { // an upkeep row: nobody asked for it
			th.AuthorUser, th.FilerUser = "", ""
		}
		if err := s.UpsertChatThread(ctx, th, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("%s: %v", room, err)
		}
	}
	rows, err := s.ChatThreads(ctx, "slack", "T01ABC", "C01", "1.1", now.Add(time.Minute))
	if err != nil || len(rows) != 3 {
		t.Fatalf("thread rows: %+v %v", rows, err)
	}
	for i, want := range []string{"room-a", "room-b", "room-c"} {
		if rows[i].RoomID != want {
			t.Errorf("row %d: %s, want %s", i, rows[i].RoomID, want)
		}
	}
	if rows[2].AuthorUser != "" || rows[2].FilerUser != "" {
		t.Errorf("upkeep row: %+v", rows[2])
	}
}

// A room is bound to its thread at its first write (v5 §1.1): a second write that names the same
// room with another identity (thread, repository, author or filer) is ErrChatThreadConflict, never
// a raw driver error; the same binding again only refreshes the expiry, and never rewrites the
// presentation columns, which are PATCH's. Another room in the same thread is no conflict. An
// expired row no longer binds anything.
func TestStore_ChatThreads_BoundAtFirstWrite(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	first := ChatThread{Provider: "slack", Workspace: "T01ABC", Channel: "D01", Thread: "1.1", RoomID: "room-1",
		Repository: "Smana/maku", AuthorUser: "U1", FilerUser: "U1", IsDM: true, FeedMessageID: "m1"}
	if err := s.UpsertChatThread(ctx, first, now); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*ChatThread){
		"same room, another thread":  func(c *ChatThread) { c.Thread = "2.2" },
		"same room, another channel": func(c *ChatThread) { c.Channel = "D02" },
		"another repository":         func(c *ChatThread) { c.Repository = "Smana/other" },
		"another author":             func(c *ChatThread) { c.AuthorUser = "U9" },
		"another filer":              func(c *ChatThread) { c.FilerUser = "U9" },
	} {
		c := first
		mut(&c)
		if err := s.UpsertChatThread(ctx, c, now); !errors.Is(err, ErrChatThreadConflict) {
			t.Errorf("%s: %v, want ErrChatThreadConflict", name, err)
		}
	}
	sibling := first
	sibling.RoomID = "room-9"
	if err := s.UpsertChatThread(ctx, sibling, now); err != nil {
		t.Fatalf("another room in the same thread: %v", err)
	}
	later := now.Add(time.Hour)
	again := first
	again.FeedMessageID = "m2"
	if err := s.UpsertChatThread(ctx, again, later); err != nil {
		t.Fatalf("same binding again: %v", err)
	}
	got, found, err := s.ChatThreadByRoom(ctx, "slack", "T01ABC", "room-1", later)
	if err != nil || !found || got.Thread != "1.1" || got.FeedMessageID != "m1" || !got.ExpiresAt.Equal(later.Add(ChatThreadTTL)) {
		t.Fatalf("after the same binding: %+v %v %v", got, found, err)
	}
	// Expired, the room may be bound anew, to another thread, its presentation columns reset.
	exec(t, super, `UPDATE chat_threads SET expires_at = now() - interval '1 minute' WHERE room_id = 'room-1'`)
	fresh := time.Now().UTC()
	moved := first
	moved.Thread, moved.FeedMessageID = "3.3", ""
	if err := s.UpsertChatThread(ctx, moved, fresh); err != nil {
		t.Fatalf("room of an expired row: %v", err)
	}
	if got, _, _ := s.ChatThreadByRoom(ctx, "slack", "T01ABC", "room-1", fresh); got.Thread != "3.3" || got.FeedMessageID != "" {
		t.Fatalf("rebound room: %+v", got)
	}
}

// The per-room migration keeps every row the chat_seam schema held, its new columns at their
// defaults, and re-keys the table by room.
func TestChatThreadsPerRoomMigrationKeepsRows(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	files, err := migrations.Files()
	if err != nil {
		t.Fatal(err)
	}
	perRoom := slices.IndexFunc(files, func(f migrations.File) bool { return strings.HasSuffix(f.Name, "_chat_threads_per_room.sql") })
	if perRoom < 0 {
		t.Fatal("no chat_threads_per_room migration")
	}
	dsn := emptyOwnedDB(t)
	if _, err := migrate(t.Context(), dsn, files[:perRoom], log); err != nil {
		t.Fatal(err)
	}
	exec(t, dsn, `INSERT INTO chat_threads (provider, workspace_id, channel_id, thread_id, room_id, repository, author_user_id,
		filer_user_id, created_at, updated_at, expires_at) VALUES ('slack', 'T01ABC', 'C01', '1.1', 'room-1', 'Smana/maku', 'U1', 'U1',
		now(), now(), now() + interval '1 day')`)
	if _, err := migrate(t.Context(), dsn, files[:perRoom+1], log); err != nil {
		t.Fatal(err)
	}
	if got := query(t, dsn, `SELECT room_id || '/' || end_message_id || '/' || done_mentioned::text || '/' || coordination FROM chat_threads`); got != "room-1//false/" {
		t.Fatalf("kept row: %q", got)
	}
	if got := query(t, dsn, `SELECT string_agg(a.attname, ',' ORDER BY array_position(i.indkey::smallint[], a.attnum))
		FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = 'chat_threads'::regclass AND i.indisprimary`); got != "provider,workspace_id,room_id" {
		t.Fatalf("primary key: %q", got)
	}
}

// A fence row outlives the last instant its payload would still verify (v5 §1.1): expires_at is the
// later of seen_at + 10m and the signed timestamp + 6m, whatever the skew between replicas.
func TestStore_ChatReplayFence_ExpiryFollowsSignedTimestamp(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		key      string
		signedAt time.Time
		want     time.Time
	}{
		{"past", now.Add(-5 * time.Minute), now.Add(ChatReplayTTL)},
		{"now", now, now.Add(ChatReplayTTL)},
		{"ahead", now.Add(5 * time.Minute), now.Add(11 * time.Minute)},
	} {
		if ok, err := s.RecordChatReplay(ctx, "slack", "T01ABC", tc.key, tc.signedAt, now); err != nil || !ok {
			t.Fatalf("%s: %v %v", tc.key, ok, err)
		}
		got := query(t, super, `SELECT to_char(expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS') FROM chat_replay_fence WHERE replay_key = '`+tc.key+`'`)
		if want := tc.want.Format("2006-01-02T15:04:05"); got != want {
			t.Fatalf("%s: expires_at %s, want %s", tc.key, got, want)
		}
	}
}

func TestStore_ChatReplayFence_RejectsDuplicate(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	if ok, err := s.RecordChatReplay(ctx, "slack", "T01ABC", "k1", now, now); err != nil || !ok {
		t.Fatalf("first: %v %v", ok, err)
	}
	if ok, err := s.RecordChatReplay(ctx, "slack", "T01ABC", "k1", now, now.Add(time.Minute)); err != nil || ok {
		t.Fatalf("replay: %v %v", ok, err)
	}
	if ok, err := s.RecordChatReplay(ctx, "slack", "T02XYZ", "k1", now, now); err != nil || !ok {
		t.Fatalf("another workspace: %v %v", ok, err)
	}
	// After the TTL the insert prunes the old row and the key is fresh again.
	if ok, err := s.RecordChatReplay(ctx, "slack", "T01ABC", "k1", now.Add(ChatReplayTTL+time.Second), now.Add(ChatReplayTTL+time.Second)); err != nil || !ok {
		t.Fatalf("after expiry: %v %v", ok, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_replay_fence`); got != "1" {
		t.Fatalf("rows after the opportunistic prune: %s", got)
	}
	// The retention job prunes the rest.
	exec(t, super, `UPDATE chat_replay_fence SET expires_at = now() - interval '1 minute'`)
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatReplayFence(ctx, time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

// The broker may not touch more than the spec grants it, and retention reaches only expired rows.
func TestChatTablesGrants(t *testing.T) {
	_, broker, retention, super := open(t)
	exec(t, super, `INSERT INTO chat_link_codes (code_hash, provider, workspace_id, user_id, created_at, expires_at)
		VALUES (sha256('old'::bytea), 'slack', 'T01ABC', 'U1', now() - interval '3 days', now() - interval '2 days'),
		       (sha256('new'::bytea), 'slack', 'T01ABC', 'U2', now(), now() + interval '5 minutes')`)
	exec(t, super, `INSERT INTO chat_links (provider, workspace_id, user_id, sub, linked_at, updated_at)
		VALUES ('slack', 'T01ABC', 'U1', 's', now(), now())`)
	if err := run(t.Context(), broker, `UPDATE chat_replay_fence SET seen_at = now()`); err == nil {
		t.Fatal("the broker updates the replay fence")
	}
	if err := run(t.Context(), retention, `DELETE FROM chat_links`); err != nil {
		t.Fatalf("retention delete is inert, not an error: %v", err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_links`); got != "1" {
		t.Fatalf("retention deleted a link: %s", got)
	}
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatLinkCodes(t.Context(), time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("purge codes: %d %v", n, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_link_codes`); got != "1" {
		t.Fatalf("codes left: %s", got)
	}
	if err := run(t.Context(), broker, `UPDATE events SET seq = seq`); err == nil {
		t.Fatal("the broker updates events")
	}
}
