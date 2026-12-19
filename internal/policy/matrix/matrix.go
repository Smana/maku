// SPDX-License-Identifier: Apache-2.0

// Package matrix is SP2 §1's permission matrix without its inputs: who acts (Subject), what they
// may do (Action) and the one decision (Allowed). policy re-exports every name here and adds the
// parts that read a Room and a verified token; read models such as summary import this leaf so
// they pull in no Kubernetes package.
package matrix

import "github.com/Smana/maku/internal/envelope"

// policyEngine is the broker's approval-policy principal, the only system caller that
// decides an approval (S10).
const policyEngine = "system:policy"

// Role is a human's cumulative standing in a room: None < Watcher < Collaborator < Owner.
type Role int

// The roles, in increasing order of what they allow.
const (
	None Role = iota
	Watcher
	Collaborator
	Owner
)

// ParseRole maps a Room member's role to a Role; anything unknown is None.
func ParseRole(s string) Role {
	switch s {
	case "watcher":
		return Watcher
	case "collaborator":
		return Collaborator
	case "owner":
		return Owner
	}
	return None
}

// Subject is who acts, with their standing in one room.
type Subject struct {
	Kind         envelope.ActorKind
	ID           string
	Role         Role
	Approver     bool // the room's approver flag
	Driver       bool // holds the driver token
	WebUI        bool // came through the web client, not a CLI token (ruling P18)
	SignedChat   bool // the act came through a chat route whose proof verified as signed (v5 §3.1)
	SystemHolder bool // the room's driver token is held by a system principal
	// Sponsored marks a sponsored principal (R13): it reads, whatever else its kind is granted.
	Sponsored bool
}

// Action is one thing a Subject may do in a room.
type Action string

// The §1 actions.
const (
	Read          Action = "read"
	TeamComment   Action = "team_comment" // human-only discussion, never delivered to agents (D4, D5)
	Chat          Action = "chat"
	Queue         Action = "queue"
	Steer         Action = "steer"
	SteerNow      Action = "steer_now" // a person's note promoted on the system holder's fence (D1)
	Interrupt     Action = "interrupt"
	StartRun      Action = "start_run"
	Decide        Action = "decide"
	DriverRequest Action = "driver_request"
	DriverGive    Action = "driver_give"
	DriverTake    Action = "driver_take"
	Fork          Action = "fork"
	Invite        Action = "invite"
	Close         Action = "close"
	PromoteQueued Action = "promote_queued"
	RemoveQueued  Action = "remove_queued" // the author check is the caller's
)

// uiOnly is never allowed from a CLI token, which a local agent can drive (§8, ruling P18).
func uiOnly(a Action) bool {
	switch a {
	case Steer, Interrupt, Decide, DriverRequest, DriverGive, DriverTake, PromoteQueued:
		return true
	}
	return false
}

// Allowed reports whether s may perform a in the room s was resolved for.
func Allowed(s Subject, a Action) bool {
	if s.Sponsored { // R13: a sponsored principal reads rooms it watches, whatever its kind is granted
		return a == Read && s.Role >= Watcher
	}
	switch s.Kind {
	case envelope.ActorAgent:
		return a == Read || a == Chat // room_read, room_post; handoff and verdict are gated per tool
	case envelope.ActorSystem:
		switch a {
		case Decide:
			return s.ID == policyEngine // never an agent, never the factory (S10)
		case Steer, Interrupt, PromoteQueued, DriverGive:
			// A give from a non-holder is a take, and promoting a queued message
			// is steering (review I1).
			return s.Driver
		case DriverRequest, DriverTake:
			return false // a system holder gives, and yields to humans
		case Read, Chat, Queue, StartRun, Fork, Invite, Close:
			// The section 1 matrix's system grants, kept explicit: the system API's
			// reads, posts and queued messages, the factory's run request, and the
			// matrix's fork, invite and close. A new Action is not granted by omission.
			return true
		default:
			return false
		}
	case envelope.ActorHuman:
	default:
		return false
	}
	if uiOnly(a) && !s.WebUI {
		return false
	}
	switch a {
	case Read, Fork, TeamComment:
		return s.Role >= Watcher || s.Driver
	case Chat, Queue, RemoveQueued:
		return s.Role >= Collaborator || s.Driver
	case Steer, Interrupt, PromoteQueued, DriverGive:
		return s.Driver
	case SteerNow:
		return s.Role >= Collaborator && s.SystemHolder && (s.WebUI || s.SignedChat)
	case StartRun:
		return s.Driver || s.Role == Owner
	case Decide:
		return s.Approver || s.Role == Owner
	case DriverRequest:
		return s.Role >= Collaborator && !s.Driver
	case DriverTake, Invite, Close:
		return s.Role == Owner
	}
	return false
}
