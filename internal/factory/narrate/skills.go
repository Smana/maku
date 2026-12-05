// SPDX-License-Identifier: Apache-2.0

package narrate

// SkillReferences is the reference check of a skill request's pull request at head (skills design
// D14), posted once per head.
func SkillReferences(head, body string) Event {
	short := head
	if len(short) > 12 {
		short = short[:12]
	}
	return Event{Key: "skill-references-" + short, Class: ClassChanged, Body: body}
}
