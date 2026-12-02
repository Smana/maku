// SPDX-License-Identifier: Apache-2.0

// Package lessons defines the domain vocabulary, state transitions, text cleaning rules,
// and recall selection logic for repository-scoped lessons.
package lessons

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Domain bounds shared across storage, APIs, and recall selection.
const (
	MaxTextBytes         = 500
	MaxRecallLessons     = 8
	MaxRecallBytes       = 2048
	MaxOpenPerRepository = 200
)

// State is the lifecycle state of a repository lesson.
type State string

// Valid lesson states.
const (
	Active    State = "active"
	Proposed  State = "proposed"
	Stopped   State = "stopped"
	Suspended State = "suspended"
	Dormant   State = "dormant"
	Codified  State = "codified"
	Dismissed State = "dismissed"
)

// States returns all valid lesson states.
func States() []State {
	return []State{Active, Proposed, Stopped, Suspended, Dormant, Codified, Dismissed}
}

// Action is a typed gesture or lifecycle event recorded on a lesson.
type Action string

// Valid lesson actions.
const (
	Teach       Action = "teach"
	Accept      Action = "accept"
	Edit        Action = "edit"
	Stop        Action = "stop"
	Resume      Action = "resume"
	NotRelevant Action = "not_relevant"
	Dismiss     Action = "dismiss"
	Codify      Action = "codify"
	Suspend     Action = "suspend"
	MakeDormant Action = "dormant"
)

// Actions returns all valid lesson actions.
func Actions() []Action {
	return []Action{Teach, Accept, Edit, Stop, Resume, NotRelevant, Dismiss, Codify, Suspend, MakeDormant}
}

// ErrBadTransition reports a state transition not permitted by the lesson lifecycle diagram.
var ErrBadTransition = errors.New("lesson transition not permitted")

// Transition applies action a to state from and returns the resulting state, or ErrBadTransition
// if the move is not permitted. Teach creates a lesson and NotRelevant keeps its state.
func Transition(from State, a Action) (State, error) {
	switch {
	case from == Active && a == Stop:
		return Stopped, nil
	case (from == Stopped || from == Suspended || from == Dormant) && a == Resume:
		return Active, nil
	case from == Proposed && a == Accept:
		return Active, nil
	case from == Proposed && a == Dismiss:
		return Dismissed, nil
	case from == Active && a == Suspend:
		return Suspended, nil
	case from == Active && a == MakeDormant:
		return Dormant, nil
	case from == Active && a == Codify:
		return Codified, nil
	default:
		return "", fmt.Errorf("%w: %s + %s", ErrBadTransition, from, a)
	}
}

// Refusal is the closed error code for a refused lesson operation.
type Refusal string

// Closed refusal codes.
const (
	TextEmpty     Refusal = "text_empty"
	TextTooLong   Refusal = "text_too_long"
	TextHasSecret Refusal = "text_has_secret"
	TextHasMarkup Refusal = "text_has_markup"
	LimitReached  Refusal = "limit_reached"
	NotPermitted  Refusal = "not_permitted"
	Disabled      Refusal = "disabled"
	NoSuchLesson  Refusal = "no_such_lesson"
	BadTransition Refusal = "bad_transition"
)

// RefusedError explains why a lesson operation was refused using a closed Refusal code.
type RefusedError struct {
	Code   Refusal
	Detail string
}

// Error implements error.
func (e *RefusedError) Error() string {
	if e.Detail != "" {
		return string(e.Code) + ": " + e.Detail
	}
	return string(e.Code)
}

// ID formats a per-repository lesson sequence number as "L-<n>".
func ID(n int) string {
	return "L-" + strconv.Itoa(n)
}

// ParseID parses a strict "L-<n>" identifier matching ^L-[1-9][0-9]*$.
func ParseID(s string) (int, bool) {
	rest, ok := strings.CutPrefix(s, "L-")
	if !ok || rest == "" || rest[0] < '1' || rest[0] > '9' {
		return 0, false
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
