// SPDX-License-Identifier: Apache-2.0

// Package policy is SP2 §1's authorization matrix: the one enforcement point (T7).
// Allowed decides an action for a Subject; Groups admits a human and Resolves their
// standing in one room. The group names are config, never constants here (Seams).
// The matrix itself lives in policy/matrix, free of the Room CRD and token verification;
// every name of it is re-exported here.
package policy

import (
	"slices"
	"strings"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy/matrix"
)

// Groups names the identity provider's two agent groups, taken from config.
type Groups struct {
	Admin  string // owner and approver in every room
	Member string // watches every room; more where a room grants it
}

// Role is a human's cumulative standing in a room: None < Watcher < Collaborator < Owner.
type Role = matrix.Role

// The roles, in increasing order of what they allow.
const (
	None         = matrix.None
	Watcher      = matrix.Watcher
	Collaborator = matrix.Collaborator
	Owner        = matrix.Owner
)

// ParseRole maps a Room member's role to a Role; anything unknown is None.
func ParseRole(s string) Role { return matrix.ParseRole(s) }

// Subject is who acts, with their standing in one room.
type Subject = matrix.Subject

// Action is one thing a Subject may do in a room.
type Action = matrix.Action

// The §1 actions.
const (
	Read          = matrix.Read
	TeamComment   = matrix.TeamComment
	Chat          = matrix.Chat
	Queue         = matrix.Queue
	Steer         = matrix.Steer
	SteerNow      = matrix.SteerNow
	Interrupt     = matrix.Interrupt
	StartRun      = matrix.StartRun
	Decide        = matrix.Decide
	DriverRequest = matrix.DriverRequest
	DriverGive    = matrix.DriverGive
	DriverTake    = matrix.DriverTake
	Fork          = matrix.Fork
	Invite        = matrix.Invite
	Close         = matrix.Close
	PromoteQueued = matrix.PromoteQueued
	RemoveQueued  = matrix.RemoveQueued
)

// Allowed reports whether s may perform a in the room s was resolved for.
func Allowed(s Subject, a Action) bool { return matrix.Allowed(s, a) }

// in reports whether p carries the group name; an unset name never matches.
func in(p authn.Principal, name string) bool {
	return name != "" && slices.Contains(p.Groups, name)
}

// Admitted reports whether p may use the human API at all: it is in one of the two groups.
func (g Groups) Admitted(p authn.Principal) bool {
	return in(p, g.Admin) || in(p, g.Member)
}

// IsAdmin reports whether p is a human in the admin group, who sees every room whatever its
// repository's permissions say (D7).
func (g Groups) IsAdmin(p authn.Principal) bool {
	return p.Kind == envelope.ActorHuman && in(p, g.Admin)
}

// Resolve derives p's standing in one room from its groups and the Room's spec. driver
// is the current driver-token holder; webUI is whether p came through the web client.
func (g Groups) Resolve(room *v1alpha1.Room, p authn.Principal, driver string, webUI bool) Subject {
	s := Subject{Kind: p.Kind, ID: p.ID, Driver: p.ID == driver, WebUI: webUI, SystemHolder: strings.HasPrefix(driver, "system:")}
	if p.Sponsored { // R13: a watcher of the rooms it is a member of, as wire.You shows it
		s.Sponsored = true
		for _, m := range room.Spec.Members {
			if m.Principal == p.ID && ParseRole(m.Role) >= Watcher {
				s.Role = Watcher
			}
		}
		return s
	}
	if p.Kind != envelope.ActorHuman {
		return s
	}
	if in(p, g.Member) {
		s.Role = Watcher
	}
	if room.Spec.Owner == p.ID {
		s.Role = Owner
	}
	for _, m := range room.Spec.Members {
		// A member named by GitHub login is not a principal: GitHubApprovers is its one reader.
		if m.Principal == p.ID && !strings.HasPrefix(m.Principal, v1alpha1.GitHubMemberPrefix) {
			s.Role = max(s.Role, ParseRole(m.Role))
			s.Approver = s.Approver || m.Approver
		}
	}
	if in(p, g.Admin) {
		s.Role, s.Approver = Owner, true
	}
	return s
}

// GitHubApprovers is the logins room lists as approvers by GitHub account (#879), as written. Resolve
// never matches them: only a caller that has just read a human's current login may compare it to
// these, case-insensitively as GitHub compares logins, and then grants the approver flag alone.
func GitHubApprovers(room *v1alpha1.Room) []string {
	var out []string
	for _, m := range room.Spec.Members {
		if login, ok := strings.CutPrefix(m.Principal, v1alpha1.GitHubMemberPrefix); ok && m.Approver && login != "" {
			out = append(out, login)
		}
	}
	return out
}
