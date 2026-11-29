// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"time"
)

// slackProvider is the chat provider the Slack wrappers below pin.
const slackProvider = "slack"

// The Slack self-serve link's bounds (docs/superpowers/specs/2026-10-28-slack-self-serve-link-design.md).
const (
	// MaxSlackCodes bounds the live codes in all: each Slack user holds one at most.
	MaxSlackCodes = MaxChatCodes
	// MaxSlackLinks bounds the Slack users one ZITADEL account holds.
	MaxSlackLinks = MaxChatLinks
)

// SlackCode is what a code binds: the Slack user it was minted for, as the App saw them (their
// handle and display name, display only), and when it expires.
type SlackCode struct {
	Team, User, Handle, Name string
	Expires                  time.Time
}

// SlackLink is one Slack user linked to an account.
type SlackLink struct {
	Team, User, Handle, Name string
	LinkedAt                 time.Time
}

func slackCode(c ChatCode) SlackCode {
	return SlackCode{Team: c.Workspace, User: c.User, Handle: c.Handle, Name: c.Name, Expires: c.Expires}
}

// The methods below are thin wrappers over chatlinks.go with provider "slack", kept until the
// Slack callers move to the chat routes. slack_links itself is no longer read or written, except
// that an unlink also deletes its row there (see UnlinkChat).

// MintSlackCode is MintChatCode for provider "slack".
func (s *Store) MintSlackCode(ctx context.Context, codeSHA256 []byte, c SlackCode, now time.Time) error {
	return s.MintChatCode(ctx, codeSHA256, ChatCode{Provider: slackProvider, Workspace: c.Team, User: c.User, Handle: c.Handle, Name: c.Name, Expires: c.Expires}, now)
}

// SlackCode is ChatCode: ErrCodeInvalid when the code is unknown, expired or used.
func (s *Store) SlackCode(ctx context.Context, codeSHA256 []byte, now time.Time) (SlackCode, error) {
	c, err := s.ChatCode(ctx, codeSHA256, now)
	if err == nil && c.Provider != slackProvider {
		return SlackCode{}, ErrCodeInvalid
	}
	return slackCode(c), err
}

// LinkSlack is LinkChat for provider "slack" and workspace team.
func (s *Store) LinkSlack(ctx context.Context, codeSHA256 []byte, team, sub string, now time.Time) (SlackCode, error) {
	c, err := s.LinkChat(ctx, codeSHA256, slackProvider, team, sub, now)
	return slackCode(c), err
}

// SlackLink is the ZITADEL sub a Slack user is linked to; found is false when none is.
func (s *Store) SlackLink(ctx context.Context, team, user string) (sub string, found bool, err error) {
	return s.ChatLink(ctx, slackProvider, team, user)
}

// SlackLinksOf lists the account's Slack users, oldest link first.
func (s *Store) SlackLinksOf(ctx context.Context, sub string) ([]SlackLink, error) {
	links, err := s.ChatLinksOf(ctx, sub)
	var out []SlackLink
	for _, l := range links {
		if l.Provider == slackProvider {
			out = append(out, SlackLink{Team: l.Workspace, User: l.User, Handle: l.Handle, Name: l.Name, LinkedAt: l.LinkedAt})
		}
	}
	return out, err
}

// UnlinkSlack is UnlinkChat for provider "slack".
func (s *Store) UnlinkSlack(ctx context.Context, team, user, sub string) (gone bool, err error) {
	return s.UnlinkChat(ctx, slackProvider, team, user, sub)
}
