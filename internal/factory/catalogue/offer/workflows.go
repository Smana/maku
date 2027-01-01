// SPDX-License-Identifier: Apache-2.0

package offer

// Where a setting of a workflow comes from, in a From.
const (
	FromYours   = "yours"   // the platform's own config
	FromShipped = "shipped" // Maku
	FromBudget  = "budget"  // nothing names a model: it is the one of the run's tier
	FromAgent   = "agent"   // nothing sets an effort: it is the coding agent's own
)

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
