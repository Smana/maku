// SPDX-License-Identifier: Apache-2.0

// Package projectwire is a maku project as its JSON reads once the broker has filtered it for one
// viewer: project/v1 (View), a row of the index (Row) and the reference a room row and summary/v1
// carry (Ref). It imports the standard library only, so the web UI's contract, the CLI and the MCP
// relay share one shape without linking the Project CRD's types. The unfiltered object is
// api/factory/v1alpha1's; internal/projectview turns one into the other.
package projectwire

import "time"

// Schema is View's schema field.
const Schema = "project/v1"

// View is GET /api/projects/{id}: one project as one viewer may read it. Progress, NeedsYou and
// the groups cover the members the viewer sees; Restricted counts those they do not.
type View struct {
	Schema     string     `json:"schema"`
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	URL        string     `json:"url"`
	Repository string     `json:"repository"`
	Issue      int        `json:"issue"`
	State      string     `json:"state"` // open or closed
	ClosedAt   *time.Time `json:"closedAt,omitempty"`
	// ObservedAt is the factory's last successful sync: the page says when it is old.
	ObservedAt *time.Time `json:"observedAt,omitempty"`
	Progress   Progress   `json:"progress"`
	NeedsYou   int        `json:"needsYou"`
	// CostMicroUSD is the visible members' cost. Nil, and so absent, while Restricted is above
	// zero: a total that leaves members out would read as the feature's cost.
	CostMicroUSD *int64 `json:"costMicroUSD,omitempty"`
	Restricted   int    `json:"restricted"`
	Unserved     int    `json:"unserved"`
	Truncated    int    `json:"truncated"`
	// Following is true when the caller explicitly follows this project.
	Following bool    `json:"following,omitempty"`
	Groups    []Group `json:"groups"`
}

// Group is the visible members of one repository.
type Group struct {
	Repository string   `json:"repository"`
	Members    []Member `json:"members"`
}

// Member is one issue below the umbrella. Room is its newest task's room, absent without a task;
// Status is that room's status line, absent once the room is gone. Project is the id of a nested
// project when the member is itself an umbrella.
type Member struct {
	Issue int    `json:"issue"`
	Title string `json:"title"`
	URL   string `json:"url"`
	State string `json:"state"` // open or closed
	Room  string `json:"room,omitempty"`
	// Author is the GitHub login that started the member's newest task, absent when unknown.
	Author       string        `json:"author,omitempty"`
	Status       *Status       `json:"status,omitempty"`
	NeedsYou     bool          `json:"needsYou"`
	PullRequests []PullRequest `json:"pullRequests,omitempty"`
	CostMicroUSD int64         `json:"costMicroUSD"`
	Project      string        `json:"project,omitempty"`
}

// Status is a room's status line as the room list gives it: fixed words, never agent text.
type Status struct {
	Kind string `json:"kind"`
	Icon string `json:"icon"`
	Text string `json:"text"`
}

// PullRequest is a pull request that carries a member. State is open, closed or merged.
type PullRequest struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	State      string `json:"state"`
	URL        string `json:"url"`
}

// Row is one project of GET /api/projects. Repositories is how many the visible members span;
// Open is how many of them are open.
type Row struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	URL          string   `json:"url"`
	Repository   string   `json:"repository"`
	Issue        int      `json:"issue"`
	State        string   `json:"state"`
	Repositories int      `json:"repositories"`
	Progress     Progress `json:"progress"`
	NeedsYou     int      `json:"needsYou"`
	Open         int      `json:"open"`
	// Following is true when the caller explicitly follows this project.
	Following bool `json:"following,omitempty"`
}

// Progress is the closed members over all the visible ones.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Ref names a room's project: roomRow.project and summary/v1's status.project.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
