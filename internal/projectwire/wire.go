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

// View is GET /api/projects/{id}: one project as one viewer may read it. Progress, NeedsYou, the
// steps and the groups cover the members the viewer sees; Restricted counts those they do not.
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
	Following bool `json:"following,omitempty"`
	// Amount is absent before the first Start, once the project was stopped, and for a viewer who may not read
	// every member, unless they MayControl it.
	Amount *Amount `json:"amount,omitempty"`
	// Paused is who paused the project, absent while it is not.
	Paused *Act `json:"paused,omitempty"`
	// Pending counts the issues that a Start approved and no work has begun on: a pause holds them back.
	Pending int `json:"pending,omitempty"`
	// Start is absent when there is nothing to start, and while the umbrella issue is closed.
	Start *Start `json:"start,omitempty"`
	// MayControl: the viewer may start tasks in the project's own repository, so they may pause it, add to its
	// amount and stop it.
	MayControl bool `json:"mayControl,omitempty"`
	// Steps are the members in the order of their "blocked by" links, as every surface shows them.
	Steps []Step `json:"steps"`
	// NotStarted are, once the project runs, the members that the next Start would cover. They are in no step.
	NotStarted []Member `json:"notStarted,omitempty"`
	// Groups are the same members by repository, for a reader from before the steps.
	Groups []Group `json:"groups,omitempty"`
}

// A step's states. Now is the first step with work left in it.
const (
	StepDone  = "done"
	StepNow   = "now"
	StepLater = "later"
)

// Step is the issues that come after one of the step before, and after nothing later: the first step's come
// after none. Its number and its state are the same whoever reads the project.
type Step struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	// Releases are what other repositories have to release before the step: a step comes after them.
	Releases []Release `json:"releases,omitempty"`
	// Members keep the factory's order, those that are finished last.
	Members []Member `json:"members"`
	// Restricted counts the step's issues the viewer may not read.
	Restricted int `json:"restricted,omitempty"`
}

// Release is a version that a repository has to publish before issues of the others can start. A person makes it,
// outside Maku. Title and Text are one sentence. Once there is a version, Title and Need start with the
// repository's name, a space and the version or versions: the web page links each to what GitHub ran for its tag.
type Release struct {
	Repository string `json:"repository"`
	// State is how far it is: waiting or unseen until a version has all it gathers, then running, failed or
	// passed as the version's checks say, and done once the version counts.
	State string `json:"state"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// WaitedBy is how many of the issues the viewer sees wait for it: those that someone has started.
	WaitedBy int `json:"waitedBy,omitempty"`
	// Need is what it asks of a viewer who can make it, once an issue waits. Absent when it asks nothing.
	Need string `json:"need,omitempty"`
}

// Group is the visible members of one repository.
type Group struct {
	Repository string   `json:"repository"`
	Members    []Member `json:"members"`
}

// Member is one issue below the umbrella. Room is its newest task's room, absent without a task.
// Project is the id of a nested project when the member is itself an umbrella.
type Member struct {
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	State      string `json:"state"` // open or closed
	Room       string `json:"room,omitempty"`
	// Author is the GitHub login that started the member's newest task, absent when unknown.
	Author string `json:"author,omitempty"`
	// Status says where the issue stands: its room's status line while a task works on it, else Reason in words.
	Status *Status `json:"status,omitempty"`
	// Reason is why it stands there, one of the Reason words.
	Reason   string `json:"reason,omitempty"`
	NeedsYou bool   `json:"needsYou"`
	// Need is what it asks of the viewer, absent when it asks nothing.
	Need *Need `json:"need,omitempty"`
	// WaitedBy is how many of the issues the viewer sees wait for this one.
	WaitedBy     int           `json:"waitedBy,omitempty"`
	PullRequests []PullRequest `json:"pullRequests,omitempty"`
	CostMicroUSD int64         `json:"costMicroUSD"`
	Project      string        `json:"project,omitempty"`
}

// Status is a status line as the room list gives it: fixed words, issue numbers, and the names of repositories, of
// versions and of their checks, never agent text. Kind is a room's status kind, or not-started.
type Status struct {
	Kind string `json:"kind"`
	Icon string `json:"icon"`
	Text string `json:"text"`
}

// Need is what a member's room asks of the viewer: the room, what names the need's card on its page, and the
// broker's fixed words for it.
type Need struct {
	Room  string `json:"room"`
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label"` // for the link to it: Review
	Text  string `json:"text"`  // what it asks: Approve pull request #420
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

// Progress is the finished members, done or dropped, over all the visible ones.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Ref names a room's project: roomRow.project and summary/v1's status.project.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
