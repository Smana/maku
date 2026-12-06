// SPDX-License-Identifier: Apache-2.0

// Package skillscan is the security scan of a pull request that changes .agents/skills/ (skills
// design D45–D46): SkillSpector's report decoded within bounds, the verdict and the commit status
// maku/skill-scan it posts, the comment beside the reference check, the maintainer's head-bound
// override, the Job that runs the scanner with no token, no credential and no egress, and the
// watcher that drives it. A high finding or a failed scan holds; nothing here executes a skill.
package skillscan

// StatusContext is the commit status the scan posts on a head; it is the scan's only record.
const StatusContext = "maku/skill-scan"

// Outcome is a head's scan result, a closed metric label.
type Outcome string

// The outcomes.
const (
	OutcomeClean      Outcome = "clean"
	OutcomeFindings   Outcome = "findings"
	OutcomeHigh       Outcome = "high"
	OutcomeFailed     Outcome = "failed"
	OutcomeOverridden Outcome = "overridden"
)

// HoldReason is the gate's reason for a head whose status is failure (D45).
const HoldReason = "skill_security"

// MaxReport bounds the report the factory reads from the Job's log. A busy skill's report is about
// 17 KB (analyzer ledgers included), so four skills fit with room; a larger one fails closed.
const MaxReport = 1 << 20

// MaxFindings bounds the findings kept and shown; the rest are counted.
const MaxFindings = 20
