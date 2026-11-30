// SPDX-License-Identifier: Apache-2.0

// Package notify is a narration event's notification class (Task G6), the one vocabulary narrate
// and its readers share. narrate re-exports it; the Slack adapter imports this leaf so it pulls in
// none of narrate's forge, run or Kubernetes dependencies.
package notify

// Class is a narration event's notification class (Task G6):
//   - NeedsYou: mentions the one person who can act, names one recommended action, and says
//     what happens if nothing is done.
//   - Changed: records a state change with no mention.
//   - Done: closes the task and mentions once.
type Class string

// The three notification classes a narration event may carry.
const (
	NeedsYou Class = "needs_you"
	Changed  Class = "changed"
	Done     Class = "done"
)

// Valid reports whether c is one of the three notification classes.
func (c Class) Valid() bool {
	return c == NeedsYou || c == Changed || c == Done
}

// Mentions reports whether an event of class c mentions a person.
func (c Class) Mentions() bool {
	return c == NeedsYou || c == Done
}
