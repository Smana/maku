// SPDX-License-Identifier: Apache-2.0

package projectwire

// NotMaintainer is a PlanRepository's CanStartWhy when its tasks are someone else's to start: its Starters'.
const NotMaintainer = "not_maintainer"

// Plan is a project before it starts, as the person who approves it reads it: the steps of its page, from the plan
// alone. An issue has its place in the plan for a number until it is filed, and its text is the plan's. The steps,
// the amounts and the words are the broker's, so the page, the terminal and the coding agent say one thing.
type Plan struct {
	Project PlanProject `json:"project"`
	Steps   []PlanStep  `json:"steps"`
	// Repositories are those the plan files in, in its order.
	Repositories []PlanRepository `json:"repositories"`
	// Issues and MicroUSD are what Start starts, and the most that may cost: an issue that is not the person's to
	// start is filed and not counted.
	Issues   int   `json:"issues"`
	MicroUSD int64 `json:"microUSD"`
	// Does says what Start does, a sentence each. Label is the button's, absent when there is nothing to press.
	Does  []string `json:"does,omitempty"`
	Label string   `json:"label,omitempty"`
	// Started: nothing of it is left for the person to start, and the project has a page of its own.
	Started bool `json:"started,omitempty"`
}

// PlanProject is the project that the issues go into: one that exists has its ID, and one that the plan makes its
// Body, then its umbrella issue once that is filed.
type PlanProject struct {
	ID         string `json:"id,omitempty"`
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	Repository string `json:"repository"`
	URL        string `json:"url,omitempty"`
	Issue      int    `json:"issue,omitempty"`
}

// PlanStep is the issues that come after one of the step before, and what other repositories release before them.
type PlanStep struct {
	Number   int         `json:"number"`
	Releases []Release   `json:"releases,omitempty"`
	Issues   []PlanIssue `json:"issues"`
}

// PlanIssue is an issue of a plan, by its place there.
type PlanIssue struct {
	Index      int    `json:"index"`
	Repository string `json:"repository"`
	Title      string `json:"title"`
	// Workflow is the one that runs, its repository's default included. MicroUSD is the most it may cost.
	Workflow string `json:"workflow"`
	MicroUSD int64  `json:"microUSD"`
	// Outcome is what the issue asks for, absent for a change.
	Outcome string `json:"outcome,omitempty"`
	// Waits is what has to happen before it starts, absent for an issue that starts at once.
	Waits string     `json:"waits,omitempty"`
	Filed *PlanFiled `json:"filed,omitempty"`
}

// PlanFiled is the issue on GitHub.
type PlanFiled struct {
	Issue int    `json:"issue"`
	URL   string `json:"url"`
}

// PlanRepository is what the person may do with the plan's issues in one repository.
type PlanRepository struct {
	Repository string `json:"repository"`
	CanStart   bool   `json:"canStart"`
	// CanStartWhy is why not, and Starters are the GitHub logins of those who may when it is NotMaintainer.
	CanStartWhy string   `json:"canStartWhy,omitempty"`
	Starters    []string `json:"starters,omitempty"`
	// Workflows are those the person may give an issue, the repository's default first. Empty: it is a maintainer's
	// choice.
	Workflows []PlanWorkflow `json:"workflows,omitempty"`
}

// PlanWorkflow is a workflow, and the most an issue may cost with it.
type PlanWorkflow struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MicroUSD    int64  `json:"microUSD"`
}
