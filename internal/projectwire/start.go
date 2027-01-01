// SPDX-License-Identifier: Apache-2.0

package projectwire

import "time"

// Amount is what a project's Starts approved, and how far it went. A running task counts at its full cap until it
// ends, so what is left may be less than what was approved and is not spent.
type Amount struct {
	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
	// SpentMicroUSD is what the tasks those Starts began have cost.
	SpentMicroUSD int64 `json:"spentMicroUSD"`
	LeftMicroUSD  int64 `json:"leftMicroUSD"`
	// MoreMicroUSD is what the issues that wait for it may still cost: what Add offers. Set once the amount is used
	// up, when no running task can give any of it back.
	MoreMicroUSD int64 `json:"moreMicroUSD,omitempty"`
}

// Act is who did something to a project, by their GitHub login, and when.
type Act struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// Start is what a Start pressed now would begin.
type Start struct {
	// Issues are those the viewer may start, in the project's order.
	Issues []StartIssue `json:"issues"`
	// AmountMicroUSD is the most they may cost together.
	AmountMicroUSD int64 `json:"amountMicroUSD"`
	// Others are the issues that somebody else has to start, as far as the viewer may read them.
	Others []StartOthers `json:"others,omitempty"`
}

// StartIssue is one issue that a Start covers.
type StartIssue struct {
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
}

// StartOthers counts a repository's issues that the viewer may not start.
type StartOthers struct {
	Repository string `json:"repository"`
	Issues     int    `json:"issues"`
}
