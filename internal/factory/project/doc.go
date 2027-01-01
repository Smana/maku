// SPDX-License-Identifier: Apache-2.0

// Package project mirrors GitHub umbrella issues into Project objects (projects design, phase 1).
//
// An issue carrying projects.label in a served, owned repository is a project. The leader's
// Poller walks its sub-issue tree, joins each member to the Tasks that work on it and writes the
// result to a Project's status: one object the broker later reads instead of GitHub. Each member keeps
// what became of it and the issues it comes after, from GitHub's "blocked by" links (blockers.go), and
// internal/projectorder makes the steps from them. Membership is this join, made every pass.
//
// The status also holds what GitHub does not know: the record of the project's Starts, its amount and
// its pause (internal/projectstart), which the factory's API writes. Both write through Change
// (record.go), so a pass never loses a Start and a Start never loses a pass.
//
// The walk (tree.go), the join (join.go) and the status rule (status.go) are pure; the Poller
// (poller.go) does the reads and the writes. Titles and URLs are GitHub's untrusted text, stored
// bounded and stripped of control characters: whatever renders them makes them inert.
package project

import "time"

// The bounds of a mirror. Past one, the mirror says so and stops: it never grows.
const (
	// MaxOpenProjects is how many open projects one factory mirrors; the rest are refused.
	MaxOpenProjects = 20
	// MaxMembers is how many members one Project stores; the rest are counted as truncated.
	MaxMembers = 100
	// MaxDepth is how far under the umbrella a member may sit.
	MaxDepth = 8
	// ClosedRetention is how long a closed project is kept after its umbrella closed.
	ClosedRetention = 30 * 24 * time.Hour
	// LinkedPRFloor is the longest a member's linked pull requests go without being read again.
	LinkedPRFloor = 10 * time.Minute
)

// The stored bounds of GitHub's text, the Project CRD's.
const (
	maxTitle       = 256
	maxURL         = 512
	maxStateReason = 32
	maxTasks       = 8
	maxPRs         = 5
	// labelledPage is the size of the labelled list's one page: a full page may hide more.
	labelledPage = 100
)
