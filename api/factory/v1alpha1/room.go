// SPDX-License-Identifier: Apache-2.0

package v1alpha1

// Room is the room the task's pull request names in the facts the factory adds to its body: the
// task's room, else its name, which a room id is minted from. The applier writes it and the tracer
// compares with it, so both read it here.
func (t *Task) Room() string {
	if t.Status.RoomRef != "" {
		return t.Status.RoomRef
	}
	return t.Name
}
