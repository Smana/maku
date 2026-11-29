// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// The chat link's bounds, for every provider (docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md §1.1).
const (
	// MaxChatCodes bounds the live codes in all: each chat user holds one at most.
	MaxChatCodes = 1000
	// MaxChatLinks bounds the chat users one ZITADEL account holds.
	MaxChatLinks = 5
)

// The link's refusals, each a reason the page names.
var (
	ErrCodeInvalid  = errors.New("the link code is unknown, expired or used")
	ErrTooManyCodes = errors.New("too many link codes are waiting")
	ErrTooManyLinks = errors.New("the account holds the most chat users it may")
	// ErrAlreadyLinked is a chat user linked to another account: a link is never moved silently,
	// it is unlinked first.
	ErrAlreadyLinked = errors.New("the chat user is linked to another account")
)

// ChatCode is what a code binds: the chat user it was minted for, as the adapter saw them (their
// handle and display name, display only), and when it expires.
type ChatCode struct {
	Provider, Workspace, User, Handle, Name string
	Expires                                 time.Time
}

// ChatLink is one chat user linked to an account.
type ChatLink struct {
	Provider, Workspace, User, Handle, Name string
	LinkedAt                                time.Time
}

// MintChatCode stores a code by its hash for c's chat user, replacing that user's earlier code,
// after purging every expired or used one. It refuses once MaxChatCodes are live.
func (s *Store) MintChatCode(ctx context.Context, codeSHA256 []byte, c ChatCode, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// One mint at a time, so the bound holds against concurrent mints.
	if _, err := tx.Exec(ctx, `LOCK TABLE chat_link_codes IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chat_link_codes WHERE expires_at <= $1 OR consumed_at IS NOT NULL
		OR (provider = $2 AND workspace_id = $3 AND user_id = $4)`, now, c.Provider, c.Workspace, c.User); err != nil {
		return err
	}
	var live int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_link_codes`).Scan(&live); err != nil {
		return err
	}
	if live >= MaxChatCodes {
		return ErrTooManyCodes
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_link_codes (code_hash, provider, workspace_id, user_id, handle, display_name, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, codeSHA256, c.Provider, c.Workspace, c.User, c.Handle, c.Name, now, c.Expires); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ChatCode reads a live code without using it: ErrCodeInvalid when it is unknown, expired or used.
func (s *Store) ChatCode(ctx context.Context, codeSHA256 []byte, now time.Time) (ChatCode, error) {
	var c ChatCode
	err := s.pool.QueryRow(ctx, `SELECT provider, workspace_id, user_id, handle, display_name, expires_at FROM chat_link_codes
		WHERE code_hash = $1 AND consumed_at IS NULL AND expires_at > $2`, codeSHA256, now).
		Scan(&c.Provider, &c.Workspace, &c.User, &c.Handle, &c.Name, &c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrCodeInvalid
	}
	return c, err
}

// LinkChat uses a live code of provider and workspace once and links its chat user to sub. A chat
// user linked to another account is ErrAlreadyLinked, and an account past MaxChatLinks
// ErrTooManyLinks; either leaves the code unused. A link to the same account is refreshed.
func (s *Store) LinkChat(ctx context.Context, codeSHA256 []byte, provider, workspace, sub string, now time.Time) (ChatCode, error) {
	var c ChatCode
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return c, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx, `UPDATE chat_link_codes SET consumed_at = $4
		WHERE code_hash = $1 AND provider = $2 AND workspace_id = $3 AND consumed_at IS NULL AND expires_at > $4
		RETURNING provider, workspace_id, user_id, handle, display_name, expires_at`, codeSHA256, provider, workspace, now).
		Scan(&c.Provider, &c.Workspace, &c.User, &c.Handle, &c.Name, &c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrCodeInvalid
	}
	if err != nil {
		return c, err
	}
	// The account's row lock: two confirms for one account count each other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('chat_links:' || $1, 0))`, sub); err != nil {
		return c, err
	}
	var holder string
	err = tx.QueryRow(ctx, `SELECT sub FROM chat_links WHERE provider = $1 AND workspace_id = $2 AND user_id = $3 FOR UPDATE`,
		c.Provider, c.Workspace, c.User).Scan(&holder)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return c, err
	case holder != sub:
		return c, ErrAlreadyLinked
	}
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_links WHERE sub = $1
		AND NOT (provider = $2 AND workspace_id = $3 AND user_id = $4)`, sub, c.Provider, c.Workspace, c.User).Scan(&others); err != nil {
		return c, err
	}
	if others >= MaxChatLinks {
		return c, ErrTooManyLinks
	}
	// The conflict is the same account's only (checked above, under the row lock); a racing first
	// link to another account loses on the primary key and the confirm is refused.
	tag, err := tx.Exec(ctx, `INSERT INTO chat_links (provider, workspace_id, user_id, sub, handle, display_name, linked_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
		ON CONFLICT (provider, workspace_id, user_id) DO UPDATE SET handle = EXCLUDED.handle,
			display_name = EXCLUDED.display_name, linked_at = EXCLUDED.linked_at, updated_at = EXCLUDED.updated_at
		WHERE chat_links.sub = EXCLUDED.sub`,
		c.Provider, c.Workspace, c.User, sub, c.Handle, c.Name, now)
	if err != nil {
		return c, err
	}
	if tag.RowsAffected() == 0 {
		return c, ErrAlreadyLinked
	}
	return c, tx.Commit(ctx)
}

// ChatLink is the ZITADEL sub a chat user is linked to; found is false when none is.
func (s *Store) ChatLink(ctx context.Context, provider, workspace, user string) (sub string, found bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT sub FROM chat_links WHERE provider = $1 AND workspace_id = $2 AND user_id = $3`,
		provider, workspace, user).Scan(&sub)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return sub, err == nil, err
}

// ChatLinksOf lists the account's chat users, oldest link first.
func (s *Store) ChatLinksOf(ctx context.Context, sub string) ([]ChatLink, error) {
	rows, err := s.pool.Query(ctx, `SELECT provider, workspace_id, user_id, handle, display_name, linked_at FROM chat_links
		WHERE sub = $1 ORDER BY linked_at, provider, workspace_id, user_id`, sub)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatLink, error) {
		var l ChatLink
		return l, r.Scan(&l.Provider, &l.Workspace, &l.User, &l.Handle, &l.Name, &l.LinkedAt)
	})
}

// UnlinkChat removes a chat user's link: only when it is sub's, or whoever's it is when sub is ""
// (the chat user's own request, through the adapter). gone is false when there was nothing to remove.
//
// For provider slack it also removes the user's legacy slack_links row, in the same transaction:
// the next minor's cleanup migration copies slack_links into chat_links once more before dropping
// it, and a stale row would bring back a link removed after the upgrade. That release, which drops
// slack_links, removes the second statement.
func (s *Store) UnlinkChat(ctx context.Context, provider, workspace, user, sub string) (gone bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM chat_links WHERE provider = $1 AND workspace_id = $2 AND user_id = $3
		AND ($4 = '' OR sub = $4)`, provider, workspace, user, sub)
	if err != nil {
		return false, err
	}
	gone = tag.RowsAffected() > 0
	if provider == slackProvider {
		legacy, err := tx.Exec(ctx, `DELETE FROM slack_links WHERE team_id = $1 AND user_id = $2 AND ($3 = '' OR sub = $3)`,
			workspace, user, sub)
		if err != nil {
			return false, err
		}
		gone = gone || legacy.RowsAffected() > 0
	}
	return gone, tx.Commit(ctx)
}

// PurgeChatLinkCodes deletes the codes that expired more than a day before now: what the
// retention job calls, as rooms_retention. It returns how many it deleted.
func (s *Store) PurgeChatLinkCodes(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_link_codes WHERE expires_at < $1::timestamptz - interval '1 day'`, now)
	return tag.RowsAffected(), err
}
