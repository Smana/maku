// SPDX-License-Identifier: Apache-2.0

package offer

import "time"

// Where a setting of a workflow comes from, in a From.
const (
	FromYours   = "yours"   // the platform's own config
	FromShipped = "shipped" // Maku
	FromBudget  = "budget"  // nothing names a model: it is the one of the run's tier
	FromAgent   = "agent"   // nothing sets an effort: it is the coding agent's own
)

// WorkflowList is GET /v1/workflows's answer.
type WorkflowList struct {
	Workflows []Workflow `json:"workflows"`
	// Choices are what a change to a stage may name; a factory that tries no change has none.
	Choices *Choices `json:"choices,omitempty"`
}

// Choices are the models that the factory's config accepts for a stage, and for an implementer's judge.
type Choices struct {
	Models []string `json:"models"`
	Judges []string `json:"judges"`
	// ModelLabels maps model aliases in Models and Judges to short human-readable descriptions (underlying served model
	// and public-code scope, or tier meaning).
	ModelLabels map[string]string `json:"modelLabels,omitempty"`
}

// Workflow is one of the factory's workflows, as the Workflows page shows it to one person.
type Workflow struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// CeilingUSD, StepUp, StepUpCeilingUSD and Escalation are a Profile's, before a repository's own say in them.
	CeilingUSD       float64     `json:"ceilingUSD"`
	StepUp           string      `json:"stepUp,omitempty"`
	StepUpCeilingUSD float64     `json:"stepUpCeilingUSD,omitempty"`
	Escalation       *Escalation `json:"escalation,omitempty"`
	// Stages are in run order, an implementer's judge as one of its own; none when triage chooses them for each task.
	Stages []WorkflowStage `json:"stages,omitempty"`
	// DefaultIn are the repositories that run it when nothing names another, of those the person can read.
	DefaultIn []string `json:"defaultIn,omitempty"`
	// Results is how it has done in the repositories the person can read, when the factory knows all of them.
	Results *Results `json:"results,omitempty"`
	// From is where each setting of the whole workflow comes from, by its name in the config; stages is their list.
	From map[string]string `json:"from"`
}

// WorkflowStage is a stage with what its runs get in a public task at the workflow's own budget: Model and Effort are
// always the ones they run on.
type WorkflowStage struct {
	Stage
	// Tier is the budget tier of its runs; none for a judge, which is no run.
	Tier string `json:"tier,omitempty"`
	// PrivateModel is what private code runs on instead, which no provider's model may read.
	PrivateModel string `json:"privateModel,omitempty"`
	// Checks is whether the harness runs the checks a repository declares after the implementer. StallSteps ends its
	// run after that many steps without a commit; 0 is never.
	Checks     bool  `json:"checks,omitempty"`
	StallSteps int32 `json:"stallSteps,omitempty"`
	// From is where each of its settings comes from, by its name in the config.
	From map[string]string `json:"from"`
}

// Results is how a workflow has done.
type Results struct {
	Figures
	// LastChange parts them at the last change of its settings, when its tasks show one that a task had ended before.
	LastChange *LastChange `json:"lastChange,omitempty"`
}

// LastChange is the last time a workflow's settings changed, and how it did before and since.
type LastChange struct {
	// From is who changed it: FromYours is the platform's own config, FromShipped an upgrade of Maku.
	From string `json:"from"`
	// FirstUsed is when a task first ran on the settings it has now, a little after the change; zero when none has.
	FirstUsed time.Time `json:"firstUsed,omitzero"`
	Before    Figures   `json:"before"`
	Since     Figures   `json:"since"`
}

// Figures count a workflow's tasks, each once it has ended after at least one run, in the workflow it ended in. A split
// is one task, and a review or a report, which has nothing to merge, is none.
type Figures struct {
	Tasks  int `json:"tasks"`
	Merged int `json:"merged"`
	// SteppedIn are those of Tasks that had failed in another workflow first.
	SteppedIn int `json:"steppedIn,omitempty"`
	// SteppedUp are the tasks that failed here and moved on, which are not in Tasks. SteppedUpTo is where they went, ""
	// for more than one workflow.
	SteppedUp   int    `json:"steppedUp,omitempty"`
	SteppedUpTo string `json:"steppedUpTo,omitempty"`
	// TypicalUSD and TypicalMinutes are the median of the merged tasks: all that one cost, and its time from its first
	// run to its merge. 0 is not known, or fewer than ten tasks to tell it from.
	TypicalUSD     float64 `json:"typicalUSD,omitempty"`
	TypicalMinutes int     `json:"typicalMinutes,omitempty"`
}
