// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
)

// Bounds (review I3). etcd stores every Task, and the API server costs each CEL rule against
// the declared bounds, so every free-form string carries a maxLength and every list a maxItems.
// Each bound sits well above the largest legitimate value:
//
//   - 8, 64: a C2 id; a sha256 in hex, which also holds a SHA-256 Git object id (SHA-1 is 40).
//   - 16, 32, 64: short vocabularies (confidence, fit, verdict, tier); names from the config or
//     C5 (predicted class, model, AgentRun phase); GitHub logins (39) with a "[bot]" suffix.
//   - 128: a classifier name, a GitHub node id (~30 today), requestedBy (github:<login>).
//   - 140: owner/name, from GitHub's own limits: 39 for an owner, 100 for a repository.
//   - 253: a room name, a Kubernetes object name.
//   - 512: source.key and source.ref, which can hold an alert and a namespaced resource.
//   - 1024: a reason, one human-readable sentence; the log of record is the room.
//   - 2048: a URL, the de-facto limit browsers and proxies accept.
//   - 65536: the text snapshot (R6 caps it far lower at admission).
//   - Lists: narrated and handled grow with every comment over a task's life, so they hold 512
//     and their writers trim the oldest (narrate, for narrated); runs holds 256, far above
//     review rounds, fix runs and retries combined; shadow holds 16 classifiers.

// Task is one unit of factory work (SP3 §4). The factory creates it at runtime and never
// commits it to Git. Its name derives from the idempotency key, so AlreadyExists is the dedup.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Source",type=string,JSONPath=`.spec.source.ref`
// +kubebuilder:printcolumn:name="Class",type=string,JSONPath=`.spec.predictedClass`
// +kubebuilder:printcolumn:name="Template",type=string,JSONPath=`.spec.template`
// +kubebuilder:printcolumn:name="PR",type=string,JSONPath=`.status.pullRequest.url`
// +kubebuilder:printcolumn:name="Tokens",type=integer,JSONPath=`.status.usage.tokens`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z2-7]{8}$')",message="a Task is named with a C2 id: 8 characters of [a-z2-7]"
// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'coordination' || !has(self.status) || (!has(self.status.nextRole) && !has(self.status.nextTrigger) && !has(self.status.pullRequest) && !has(self.status.runs))",message="a coordination parent has no run, pull request, next role or next trigger (MR2)"
// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'integration' || !has(self.status) || !has(self.status.pullRequest)",message="an integration task has no implementation pull request (MR10)"
// +kubebuilder:validation:XValidation:rule="!has(self.spec.kind) || self.spec.kind != 'integration' || !has(self.status) || !has(self.status.runs) || self.status.runs.all(r, r.role == 'triager')",message="an integration task runs only triager (MR10, MR17)"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.phase) || self.status.phase != 'Coordinating' || (has(self.spec.kind) && self.spec.kind == 'coordination')",message="only a coordination parent is Coordinating"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.coordination) || (has(self.status.coordination.childID) ? (!has(self.spec.kind) && has(self.spec.coordinationParent) && has(self.spec.coordinationParent.childID) && self.status.coordination.childID == self.spec.coordinationParent.childID) : (has(self.spec.kind) && self.spec.kind == 'coordination'))",message="status.coordination is a parent's record, or a child's lineage under its own childID"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || !has(self.status.result) || (has(self.spec.kind) && self.spec.kind == 'integration')",message="status.result is an integration task's"
type Task struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              TaskSpec   `json:"spec"`
	Status            TaskStatus `json:"status,omitempty"`
}

// TaskList is a list of Tasks.
// +kubebuilder:object:root=true
type TaskList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Task `json:"items"`
}

// TaskSpec is what the task was asked to do, fixed at admission.
// +kubebuilder:validation:XValidation:rule="has(self.parent) == has(oldSelf.parent) && (!has(self.parent) || self.parent == oldSelf.parent)",message="spec.parent is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.origin) == has(oldSelf.origin)",message="spec.origin is fixed at creation"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.scope) || (has(self.scope) && self.scope == oldSelf.scope)",message="spec.scope never changes once set"
// +kubebuilder:validation:XValidation:rule="has(self.intake) == has(oldSelf.intake) && (!has(self.intake) || self.intake == oldSelf.intake)",message="spec.intake is fixed at creation"
// +kubebuilder:validation:XValidation:rule="self.source.kind != 'api' || (has(self.maxMicroUSD) && self.maxMicroUSD > 0)",message="an api task carries maxMicroUSD"
// +kubebuilder:validation:XValidation:rule="self.source.kind != 'api' || !has(self.budget) || (has(self.maxMicroUSD) && (!has(self.budget.runMicroUSD) || self.budget.runMicroUSD <= self.maxMicroUSD) && (!has(self.budget.taskMicroUSD) || self.budget.taskMicroUSD <= self.maxMicroUSD))",message="an api task's budget stays under its ceiling"
// +kubebuilder:validation:XValidation:rule="has(self.routine) == has(oldSelf.routine) && (!has(self.routine) || self.routine == oldSelf.routine)",message="spec.routine is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.routine) == (self.source.kind == 'routine')",message="a routine task, and only one, has spec.routine"
// +kubebuilder:validation:XValidation:rule="self.source.kind != 'routine' || (has(self.maxMicroUSD) && self.maxMicroUSD > 0)",message="a routine task carries maxMicroUSD"
// +kubebuilder:validation:XValidation:rule="self.source.kind != 'routine' || !has(self.budget) || (has(self.maxMicroUSD) && (!has(self.budget.runMicroUSD) || self.budget.runMicroUSD <= self.maxMicroUSD) && (!has(self.budget.taskMicroUSD) || self.budget.taskMicroUSD <= self.maxMicroUSD))",message="a routine task's budget stays under its ceiling"
// +kubebuilder:validation:XValidation:rule="!has(self.__loop__) || !has(self.__loop__.judgeModel) || self.__loop__.judgeModel != 'mistral-light' || self.dataClass == 'public'",message="a provider judgeModel is a public task's only"
// +kubebuilder:validation:XValidation:rule="has(self.kind) == has(oldSelf.kind) && (!has(self.kind) || self.kind == oldSelf.kind)",message="spec.kind is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.coordinationParent) == has(oldSelf.coordinationParent) && (!has(self.coordinationParent) || self.coordinationParent == oldSelf.coordinationParent)",message="spec.coordinationParent is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.coordination) == has(oldSelf.coordination) && (!has(self.coordination) || self.coordination == oldSelf.coordination)",message="spec.coordination is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.integration) == has(oldSelf.integration) && (!has(self.integration) || self.integration == oldSelf.integration)",message="spec.integration is fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.coordinationArtifacts) == has(oldSelf.coordinationArtifacts) && (!has(self.coordinationArtifacts) || self.coordinationArtifacts == oldSelf.coordinationArtifacts)",message="spec.coordinationArtifacts are fixed at creation"
// +kubebuilder:validation:XValidation:rule="has(self.kind) == (self.source.kind == 'coordination')",message="a coordination or integration task, and only one, has source kind coordination (MR2)"
// +kubebuilder:validation:XValidation:rule="has(self.coordination) == (has(self.kind) && self.kind == 'coordination')",message="a coordination parent, and only one, has spec.coordination"
// +kubebuilder:validation:XValidation:rule="has(self.integration) == (has(self.kind) && self.kind == 'integration')",message="an integration task, and only one, has spec.integration"
// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'coordination' || (!has(self.template) && (!has(self.budget) || (!has(self.budget.tier) && !has(self.budget.model) && !has(self.budget.runTokens) && !has(self.budget.taskTokens) && !has(self.budget.runMinutes) && !has(self.budget.runMicroUSD) && !has(self.budget.taskMicroUSD))))",message="a coordination parent has no template, tier or implementation budget (MR2)"
// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'coordination' || (!has(self.coordinationParent) && !has(self.parent) && !has(self.split) && !has(self.scope))",message="a coordination parent has no lineage or scope of its own (MR2)"
// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || has(self.coordinationParent.childID)",message="a coordination child names its childID"
// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || (!has(self.parent) && !has(self.split))",message="a coordination child is never a splitter part: no spec.parent, no spec.split (MR2)"
// +kubebuilder:validation:XValidation:rule="!has(self.coordinationParent) || has(self.kind) || self.source.kind == 'issue'",message="a coordination child is an issue task"
// +kubebuilder:validation:XValidation:rule="!has(self.kind) || self.kind != 'integration' || (has(self.coordinationParent) && !has(self.coordinationParent.childID) && !has(self.parent) && !has(self.split) && !has(self.scope))",message="an integration task names its parent and no childID (MR10)"
// +kubebuilder:validation:XValidation:rule="!has(self.coordinationArtifacts) || (has(self.coordinationParent) && !has(self.kind))",message="only a coordination child consumes landed artifacts (MR7)"
// +kubebuilder:validation:XValidation:rule="(!has(self.kind) && !has(self.coordinationParent)) || self.dataClass == 'public'",message="a coordination family is public only (MR16)"
type TaskSpec struct {
	// Intake is what a planned api task brought from intake (P7): the plan's class and the
	// planner's suggested profile, and the sponsor's resolved login. Fixed at creation.
	// +optional
	Intake *TaskIntake `json:"intake,omitempty"`
	// Kind is coordination for a parent and integration for an integration attempt (MR2); absent,
	// the Task is an ordinary work Task, a coordination child included.
	// +kubebuilder:validation:Enum=coordination;integration
	// +optional
	Kind   string `json:"kind,omitempty"`
	Source Source `json:"source"`
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// The issue the factory narrates on; 0 for a task without one (R28).
	// +kubebuilder:validation:Minimum=0
	// +optional
	Issue int `json:"issue,omitempty"`
	// DependsOn lists earlier GitHub issue numbers in the same repository whose work must be done before
	// this task starts (phase H2): merged, or closed as completed. Empty for an independent task.
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:Minimum=1
	// +optional
	DependsOn []int32 `json:"dependsOn,omitempty"`
	// The issue's author on GitHub, for the room list's "mine" filter.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	IssueAuthor string `json:"issueAuthor,omitempty"`
	// The snapshot. Admission caps it at caps.maxTextBytes (R6); this bound only protects etcd.
	// +kubebuilder:validation:MaxLength=65536
	Text string `json:"text"`
	// Every run of the task gets it as spec.dataClass (C3, OD-13).
	// +kubebuilder:validation:Enum=public;internal
	DataClass string `json:"dataClass"`
	// Outcome is what the task produces (phase F): unset is change (a pull request).
	// +kubebuilder:validation:Enum=change;plan-first;review;report
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Outcome string `json:"outcome,omitempty"`
	// Intent, not authority: it picks team and budget; only policy-bot merges (§2).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	PredictedClass string `json:"predictedClass,omitempty"`
	// +kubebuilder:validation:Enum=solo;pair;investigate;review
	// +optional
	Template string `json:"template,omitempty"`
	// +optional
	Budget Budget `json:"budget,omitempty"`
	// The loop policy its implementer runs get as spec.loop, resolved from its workflow's loops row
	// at triage so a config change never moves a task already triaged (loops design L2, L3). Unset:
	// the loop is off for the task's workflow.
	// +optional
	Loop *Loop `json:"loop,omitempty"`
	// The findings an oracle class's probe made this task of (merge gate classes MC6): what the
	// run is asked to fix, and what the gate's oracle checks the head no longer holds.
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Findings []Finding `json:"findings,omitempty"`
	// The class's scope mode (scoper design SC2), fixed at triage so a config change never moves a
	// task already triaged. Empty: triaged before the scoper existed, which reads as off.
	// +kubebuilder:validation:Enum=off;steering;scoper
	// +optional
	ScopeMode string `json:"scopeMode,omitempty"`
	// The class's steering note, read on the default branch at triage (SC3); unset for none.
	// +optional
	Steering *Steering `json:"steering,omitempty"`
	// The request's ceiling in micro-USD (F4, R5): triage caps the task and each run under it. Set
	// on api tasks only; 0 elsewhere.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1000000000
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="maxMicroUSD never changes"
	// +optional
	MaxMicroUSD int64 `json:"maxMicroUSD,omitempty"`
	// Search offers its implementer runs the search tool (v3 feature 5, ST9), read from
	// loops.<class>.search at triage so a config change never moves a task already triaged; every
	// implementer claim of the task carries spec.loop.search.
	// +optional
	Search bool `json:"search,omitempty"`
	// The split the scoper may offer (splitter design SL3), recorded at triage when the class's row
	// has one and C7's own tier is frontier; unset: no split offered.
	// +optional
	Split *SplitSpec `json:"split,omitempty"`
	// The parent this task is a part of (SL5), fixed at creation; unset for any other task.
	// +optional
	Parent *Parent `json:"parent,omitempty"`
	// This child's part of its parent's task (SL5): one scope of the approved split, fixed once set.
	// +optional
	Scope *TaskScope `json:"scope,omitempty"`
	// Origin is the investigate task whose published issue this task was started from (RunLore
	// agent-to-agent RA9): set by the issue poller from that task's status.published, never from
	// issue text, so nothing a person or an agent writes can forge one.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="origin never changes"
	// +optional
	Origin string `json:"origin,omitempty"`
	// Coordination is a parent's switch values (MR1, MR16), fixed at creation.
	// +optional
	Coordination *CoordinationSpec `json:"coordination,omitempty"`
	// CoordinationParent is a child's or an integration Task's parent (MR2), fixed at creation.
	// +optional
	CoordinationParent *CoordinationParent `json:"coordinationParent,omitempty"`
	// Integration is an integration Task's exact subjects (MR10), fixed at creation.
	// +optional
	Integration *IntegrationSpec `json:"integration,omitempty"`
	// CoordinationArtifacts are the landed references a dependent child was created with (MR7).
	// +kubebuilder:validation:MaxItems=8
	// +optional
	CoordinationArtifacts []LandedArtifact `json:"coordinationArtifacts,omitempty"`
	// Routine is the upkeep routine provenance and resolved parameters, fixed at creation when
	// source.kind is routine.
	// +optional
	Routine *TaskRoutine `json:"routine,omitempty"`
	// SkillRequest is a maintainer's request for a repository skill, read at intake from the
	// issue's first lines (skills design D15). Set, the task is of the built-in class skill.
	// +optional
	SkillRequest *TaskSkillRequest `json:"skillRequest,omitempty"`
}

// SkillRequestGenerate is TaskSkillRequest.Kind for a generated skill (skills design D14).
const SkillRequestGenerate = "generate"

// SkillRequestImport is TaskSkillRequest.Kind for a verbatim import from a trusted source (R14).
const SkillRequestImport = "import"

// SkillRequestRemove is TaskSkillRequest.Kind for a removal (run skills plan 4, D44).
const SkillRequestRemove = "remove"

// TaskSkillSource is an import skill request's source on GitHub.
type TaskSkillSource struct {
	// Repository is owner/name of a configured trusted skill source.
	// +kubebuilder:validation:MaxLength=201
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`
	Repository string `json:"repository"`
	// Path is the skill directory path relative to the source repository's root.
	// +kubebuilder:validation:MaxLength=256
	Path string `json:"path"`
	// Ref is an optional branch, tag or commit SHA; empty uses the trusted source's configured ref
	// or default branch.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Ref string `json:"ref,omitempty"`
}

// TaskSkillRequest is a skill request as intake parsed it (internal/factory/skillrequest).
type TaskSkillRequest struct {
	// Kind is generate, import or remove.
	// +kubebuilder:validation:Enum=generate;import;remove
	Kind string `json:"kind"`
	// The maintainer's sentence, for generate.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Sentence string `json:"sentence,omitempty"`
	// Name is the skill to remove, for remove.
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`
	// +optional
	Name string `json:"name,omitempty"`
	// Source is the trusted repository, path and optional ref to import from, for import.
	// +optional
	Source *TaskSkillSource `json:"source,omitempty"`
	// Roles are the run roles the imported skill is marked for, for import.
	// +kubebuilder:validation:MaxItems=3
	// +kubebuilder:validation:items:Enum=implementer;tester;reviewer
	// +optional
	Roles []string `json:"roles,omitempty"`
}

// SourceKindRoutine is Source.Kind for a scheduled or manual upkeep routine task.
const SourceKindRoutine = "routine"

// Routine trigger kinds recorded on TaskRoutine.Trigger (D13-D15).
const (
	RoutineTriggerCron             = "cron"
	RoutineTriggerManual           = "manual"
	RoutineTriggerDefaultBranchRed = "default_branch_red"
	RoutineTriggerRunLore          = "runlore"
)

// TaskRoutine records the Routine and prompt provenance that started a routine Task.
type TaskRoutine struct {
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`
	// +kubebuilder:validation:MaxLength=40
	Name string `json:"name"`
	// +kubebuilder:validation:Enum=propose;draft;pr
	Mode string `json:"mode"`
	// Trigger records what fired this routine task: cron, manual, default_branch_red, or runlore.
	// +kubebuilder:validation:Enum=cron;manual;default_branch_red;runlore
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Trigger string `json:"trigger,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +optional
	RoutineGeneration int64 `json:"routineGeneration,omitempty"`
	// +kubebuilder:validation:Enum=routine;repo
	PromptSource string `json:"promptSource"`
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{64}$`
	// +kubebuilder:validation:MaxLength=64
	PromptSHA string `json:"promptSHA"`
	// +kubebuilder:validation:MaxLength=256
	// +optional
	PromptPath string `json:"promptPath,omitempty"`
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Skill string `json:"skill,omitempty"`
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{40,64}$`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	SkillSHA string `json:"skillSHA,omitempty"`
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MaxLength=160
	// +optional
	FindingIDs []string `json:"findingIds,omitempty"`
}

// Published records the issue the factory filed from an investigate task's proposal (RA9): once
// per task, by a maintainer's factory/publish.
type Published struct {
	// The number of the issue the factory created.
	// +kubebuilder:validation:Minimum=1
	Issue int `json:"issue"`
	// The maintainer login whose label asked for it, lowercased.
	// +kubebuilder:validation:MaxLength=64
	By string `json:"by"`
	// When the issue was filed.
	At metav1.Time `json:"at"`
	// The verdict evidence of the fix task named by EvidenceFor, internal like this task (R11).
	// +kubebuilder:validation:MaxLength=16384
	// +optional
	Evidence string `json:"evidence,omitempty"`
	// The fix task the evidence is for.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	// +optional
	EvidenceFor string `json:"evidenceFor,omitempty"`
	// The class inferred from the proposal's paths at publish (K4), which the fix task's
	// spec.predictedClass copies.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Class string `json:"class,omitempty"`
}

// Finding is one dead external link two consecutive detector runs on main reported (MC5).
type Finding struct {
	// The Markdown file on main that holds the link.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	File string `json:"file"`
	// The link target, an https URL.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https://`
	URL string `json:"url"`
	// The Wayback Machine's closest snapshot of URL, an https://web.archive.org/web/ URL; empty
	// when it has none.
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https://web\.archive\.org/web/`
	// +optional
	Archive string `json:"archive,omitempty"`
}

// Steering is a steering note as triage read it: every run of the task sees these bytes.
type Steering struct {
	// +kubebuilder:validation:MaxLength=256
	Path string `json:"path"`
	// The note's git blob sha on the default branch.
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{40}$`
	// +kubebuilder:validation:MaxLength=40
	SHA string `json:"sha"`
	// +kubebuilder:validation:MaxLength=2048
	Text string `json:"text"`
	// Fallback is true when the default branch's steering note failed validation and triage fell
	// back to the last valid blob recorded on the Repository (D6d).
	// +optional
	Fallback bool `json:"fallback,omitempty"`
}

// Loop is a task's loop policy, every value resolved at triage.
type Loop struct {
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=500
	StallSteps int32 `json:"stallSteps"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=5
	Continuations int32 `json:"continuations"`
	// The judge's alias; empty: no judge. mistral-light, the one provider alias a judge may take
	// (v3 F15, F3), is a public task's only.
	// +kubebuilder:validation:Enum=agent-default;tier-light;tier-standard;tier-frontier;mistral-light
	// +optional
	JudgeModel string `json:"judgeModel,omitempty"`
}

// SplitSpec is the split a task's scoper is offered (SL3), resolved at triage.
type SplitSpec struct {
	// +kubebuilder:validation:Minimum=2
	// +kubebuilder:validation:Maximum=5
	MaxChildren int32 `json:"maxChildren"`
	// The family's cap in micro-dollars (SL10): the parent's and every child's runs together.
	// +kubebuilder:validation:Minimum=1
	FamilyMicroUSD int64 `json:"familyMicroUSD"`
	// +kubebuilder:validation:Enum=light;standard;frontier
	ChildTier string `json:"childTier"`
	// Parallel is how many independent parts may be open at once: 1 (default) or 2 (phase H3).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=2
	// +optional
	Parallel int32 `json:"parallel,omitempty"`
}

// Parent names a child's parent task and issue, and which part of how many it is (SL5).
// +kubebuilder:validation:XValidation:rule="self.index <= self.of",message="a part's index is at most its count"
type Parent struct {
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	Task string `json:"task"`
	// +kubebuilder:validation:Minimum=1
	Issue int `json:"issue"`
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=5
	Index int32 `json:"index"`
	// +kubebuilder:validation:Minimum=2
	// +kubebuilder:validation:Maximum=5
	Of int32 `json:"of"`
}

// ContractStatus is the tester's commit, its files and the test ids it names.
type ContractStatus struct {
	// +kubebuilder:validation:MaxLength=253
	RunID string `json:"runId"`
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{40}$`
	// +kubebuilder:validation:MaxLength=40
	Commit string `json:"commit"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=50
	// +kubebuilder:validation:items:MaxLength=512
	Files []string `json:"files"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=50
	// +kubebuilder:validation:items:MaxLength=512
	IDs []string `json:"ids"`
}

// TaskScope mirrors envelope.Scope, with its bounds, in state ready (a part never asks): the CRD
// cannot import the envelope.
type TaskScope struct {
	// +kubebuilder:validation:Enum=ready
	State string `json:"state"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1000
	Task string `json:"task"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MaxLength=200
	Touches []string `json:"touches"`
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MaxLength=200
	// +optional
	Leave []string `json:"leave,omitempty"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=7
	// +kubebuilder:validation:items:MaxLength=300
	Plan []string `json:"plan"`
	// +kubebuilder:validation:MaxItems=5
	// +kubebuilder:validation:items:MaxLength=300
	// +optional
	Assumptions []string `json:"assumptions,omitempty"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=5
	Acceptance []TaskAcceptance `json:"acceptance"`
	// Files are the path globs this part is allowed to touch (phase H3).
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:items:MaxLength=200
	// +optional
	Files []string `json:"files,omitempty"`
	// Checks are the repository check names that verify this part (phase H3).
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:items:MaxLength=200
	// +optional
	Checks []string `json:"checks,omitempty"`
}

// TaskAcceptance is one acceptance check of a part.
type TaskAcceptance struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=300
	Check string `json:"check"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Proves string `json:"proves"`
}

// Source is where the task came from and how far its text is trusted. No rule holds the whole
// source: the splitter's inherit() rewrites contentSHA256 of a re-labelled part, so only the
// fields F4 adds, and the kind, are held (C1).
// +kubebuilder:validation:XValidation:rule="self.kind != 'api' || (has(self.sponsor) && size(self.sponsor) > 0)",message="an api task names its sponsor"
// +kubebuilder:validation:XValidation:rule="self.kind == 'api' || (!has(self.sponsor) && !has(self.onBehalfOf))",message="only an api task has a sponsor"
// +kubebuilder:validation:XValidation:rule="self.kind == oldSelf.kind",message="a task's source kind never changes"
// +kubebuilder:validation:XValidation:rule="has(self.sponsor) == has(oldSelf.sponsor) && (!has(self.sponsor) || self.sponsor == oldSelf.sponsor)",message="source.sponsor never changes"
// +kubebuilder:validation:XValidation:rule="has(self.onBehalfOf) == has(oldSelf.onBehalfOf) && (!has(self.onBehalfOf) || self.onBehalfOf == oldSelf.onBehalfOf)",message="source.onBehalfOf never changes"
type Source struct {
	// adopt: another author's pull request the factory decides (merge gate MC10).
	// coordination: a coordination parent or integration Task (MR2); a child is an issue.
	// review: a pull request the factory did not write, reviewed read-only (phase F4).
	// +kubebuilder:validation:Enum=issue;runlore;schedule;routine;api;adopt;coordination;review
	Kind string `json:"kind"`
	// Smana/cloud-native-ref#2112 (owner/name#<n>), runlore:<alert>/<resource>, or the schedule name.
	// +kubebuilder:validation:MaxLength=512
	Ref string `json:"ref"`
	// +kubebuilder:validation:MaxLength=512
	Key string `json:"key"`
	// github:<login> (an adopted pull request's author too), system:runlore or system:scheduler.
	// +kubebuilder:validation:MaxLength=128
	RequestedBy string `json:"requestedBy"`
	// untrusted text is fenced as data for the harness (T1).
	// +kubebuilder:validation:Enum=untrusted;trusted
	Trust string `json:"trust"`
	// +kubebuilder:validation:Pattern=`^[a-f0-9]{64}$`
	// +kubebuilder:validation:MaxLength=64
	ContentSHA256 string `json:"contentSHA256"`
	// The maintainer accountable for an api task, as a ledger key (F4, R8): github:<login>.
	// +kubebuilder:validation:Pattern=`^github:[a-z0-9][a-z0-9-]{0,38}$`
	// +kubebuilder:validation:MaxLength=46
	// +optional
	Sponsor string `json:"sponsor,omitempty"`
	// The external user a link made the sponsor (R9): chat:<provider>:<workspace>/<user>, or its
	// slack:<team>/<user> alias (internal/sponsored.ParseChatIdentity is the one parser).
	// +kubebuilder:validation:Pattern=`^(slack:T[A-Z0-9]{2,20}/[UW][A-Z0-9]{2,20}|chat:(slack:T[A-Z0-9]{2,20}/[UW][A-Z0-9]{2,20}|(teams|matrix):[A-Za-z0-9._=@+-]{1,128}/[A-Za-z0-9._=@+-]{1,128}))$`
	// +kubebuilder:validation:MaxLength=300
	// +optional
	OnBehalfOf string `json:"onBehalfOf,omitempty"`
}

// Budget is the task's tier and caps, resolved at triage.
type Budget struct {
	// +kubebuilder:validation:Enum=light;standard;frontier
	// +optional
	Tier string `json:"tier,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Model string `json:"model,omitempty"`
	// The per-run cap; SP1's XRD refuses more than the gateway ceiling (C3).
	// +kubebuilder:validation:Maximum=5000000
	// +optional
	RunTokens int64 `json:"runTokens,omitempty"`
	// +optional
	TaskTokens int64 `json:"taskTokens,omitempty"`
	// +kubebuilder:validation:Maximum=480
	// +optional
	RunMinutes int64 `json:"runMinutes,omitempty"`
	// The USD caps in micro-dollars (OD-6 (b)): a run's, and the task's in place of TaskTokens
	// while every run of the task is priced. 0: the token caps.
	// +kubebuilder:validation:Minimum=0
	// +optional
	RunMicroUSD int64 `json:"runMicroUSD,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +optional
	TaskMicroUSD int64 `json:"taskMicroUSD,omitempty"`
}

// ProfileStatus is the workflow a task runs under and how it was chosen. Checks and TestFirst are
// frozen here: a workflow removed from config later changes nothing.
type ProfileStatus struct {
	// +kubebuilder:validation:MaxLength=63
	Name string `json:"name"`
	// Source is where the workflow came from (WF3, WF4): a maintainer's label, the task's source
	// (schedule, revert, oracle), the repository's default, an arm of the measurement (control,
	// treatment), the scoper or an escalation. floor is a task triaged before the workflow left
	// the class.
	// +kubebuilder:validation:Enum=label;schedule;revert;oracle;repository;floor;control;treatment;scoper;escalation
	Source string `json:"source"`
	// +kubebuilder:validation:Enum=labeled;control;treatment;rescue
	Cohort string `json:"cohort"`
	// Harness is the task's frozen harness (openhands, opencode or codex); set at triage and changed only
	// by an explicit maintainer rescue command.
	// +kubebuilder:validation:Enum=openhands;opencode;codex
	// +optional
	Harness string `json:"harness,omitempty"`
	// Model is the gateway alias frozen at triage for ModelRoles: a maintainer's model:<alias> label
	// (Gemini plan A7: the implementer and the reviewer, or a review's reviewer or a report's triager), or evaluation.treatmentModel for a
	// treatment task (A8, evaluation.treatmentRoles). Empty: every role keeps its own model.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Model string `json:"model,omitempty"`
	// ModelRoles are the roles Model moves; unset with a Model, the implementer and the reviewer.
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:MaxLength=32
	// +optional
	ModelRoles []string `json:"modelRoles,omitempty"`
	// ModelSource is why Model was chosen: a maintainer's label or the evaluation's treatment.
	// +kubebuilder:validation:Enum=label;treatment
	// +optional
	ModelSource string `json:"modelSource,omitempty"`
	// HarnessSource records why Harness was chosen: labeled, treatment, default, or rescue.
	// +kubebuilder:validation:Enum=labeled;treatment;default;rescue
	// +optional
	HarnessSource string `json:"harnessSource,omitempty"`
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Reason string `json:"reason,omitempty"`
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Recommended string `json:"recommended,omitempty"`
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Why string `json:"why,omitempty"`
	// +optional
	Checks bool `json:"checks,omitempty"`
	// +optional
	TestFirst bool `json:"testFirst,omitempty"`
	// +optional
	Resolved bool `json:"resolved,omitempty"`
	// +optional
	Counted bool `json:"counted,omitempty"`
	// Requested is the profile a person pinned (a profile: label or the intake's), honoured or not.
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Requested string `json:"requested,omitempty"`
	// Refused is why the pin was not applied, a code of intake's closed list; empty when honoured.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Refused string `json:"refused,omitempty"`
	// StepUp records the one step this task took or was offered (WR4).
	// +optional
	StepUp *StepUpStatus `json:"stepUp,omitempty"`
	// Requires records workflow stages added or unmet from MergePolicy.spec.requires (WR6).
	// +optional
	Requires *ClassRequiresStatus `json:"requires,omitempty"`
	// Screenshots is the Repository's browser opt-in, frozen at triage (v5 Q16): a later change to
	// the Repository changes no run of this task.
	// +optional
	Screenshots *config.Screenshots `json:"screenshots,omitempty"`
}

// ClassRequiresStatus records workflow stages required by a MergePolicy class (WR6).
type ClassRequiresStatus struct {
	// By names the MergePolicy class whose spec.requires added stages to this task.
	// +kubebuilder:validation:MaxLength=63
	// +optional
	By string `json:"by,omitempty"`
	// Stages are the stages By added to this task.
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:MaxLength=16
	// +optional
	Stages []string `json:"stages,omitempty"`
	// Unmet are stages required by a class that this repository could not run (e.g. tests
	// without tests.paths or merge.contractCheck); a policy that requires one does not merge (required_stage_missing).
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:MaxLength=16
	// +optional
	Unmet []string `json:"unmet,omitempty"`
	// DiffChecked records that class requires were evaluated against the diff once.
	// +optional
	DiffChecked bool `json:"diffChecked,omitempty"`
}

// StepUpStatus records the one workflow step-up a task took or was offered (WR4).
type StepUpStatus struct {
	// +kubebuilder:validation:MaxLength=63
	From string `json:"from"`
	// +kubebuilder:validation:MaxLength=63
	To string `json:"to"`
	// +kubebuilder:validation:MaxLength=32
	Trigger string `json:"trigger"`
	// +kubebuilder:validation:Enum=auto;manual;offered
	Mode string `json:"mode"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	By string `json:"by,omitempty"`
	// +kubebuilder:validation:Minimum=0
	CeilingMicroUSD int64 `json:"ceilingMicroUSD"`
}

// TaskStatus is the task's audit record: the whole §4 record, including the fields later
// phases fill.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.trace) || has(self.trace)",message="a task's trace is never removed: its runs are parented on it"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.usageSettled) || !oldSelf.usageSettled || (has(self.usageSettled) && self.usageSettled)",message="settled usage stays settled"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.overlap) || has(self.overlap)",message="a task's overlap evaluation is never removed"
type TaskStatus struct {
	// +kubebuilder:validation:Enum=Received;Rejected;Triaged;Queued;Implementing;NoOp;Reviewing;AwaitingCI;AutoMerging;AwaitingHuman;Merged;Verifying;Done;Reverted;Escalated;Closed;Stopped;Split;Coordinating
	// +optional
	Phase string `json:"phase,omitempty"`
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Reason string `json:"reason,omitempty"`
	// +optional
	PhaseSince *metav1.Time `json:"phaseSince,omitempty"`
	// The issue the task waits for before it starts (spec.dependsOn), the most pressing of them, or the
	// lost part its split asks about. Unset once nothing holds the task back.
	// +optional
	WaitsFor *WaitsFor `json:"waitsFor,omitempty"`
	// A maintainer started the task anyway: spec.dependsOn holds it back no longer.
	// +optional
	StartAnyway bool `json:"startAnyway,omitempty"`
	// The scoper's outcome (scoper design SC8): set when the scoper ends, cleared on a plan revision.
	// +optional
	Plan *PlanGateStatus `json:"plan,omitempty"`
	// The C7 answer, recorded as-is (§2).
	// +optional
	Classification *Classification `json:"classification,omitempty"`
	// The bounded outcome-overlap evaluation, persisted before implementation starts.
	// +optional
	Overlap *OverlapStatus `json:"overlap,omitempty"`
	// The harness profile frozen at triage and the evaluation cohort; absent for a class without a harness.
	// +optional
	Profile *ProfileStatus `json:"profile,omitempty"`
	// The once-mark of a task with no profile, set on the same write that counts its outcome:
	// the counter counts every ended task, profile or none (cache-costs review CP3).
	// +optional
	OutcomeCounted bool `json:"outcomeCounted,omitempty"`
	// OutcomeCountedCohorts records each cohort already counted for this task's outcome metrics,
	// preventing double-counting across crashes or an explicit OpenHands rescue transition.
	// +listType=set
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:Enum=labeled;control;treatment;rescue;none
	// +optional
	OutcomeCountedCohorts []string `json:"outcomeCountedCohorts,omitempty"`
	// RescueBaselineMicroUSD is the spend already counted under the original failed cohort when an
	// escalated OpenCode task is rescued onto OpenHands, so the rescue cohort counts only its own spend.
	// +kubebuilder:validation:Minimum=0
	// +optional
	RescueBaselineMicroUSD int64 `json:"rescueBaselineMicroUSD,omitempty"`
	// What the task's runs read, by source kind and author trust, never by content (hardening
	// UH7). Recorded only while the repository's hardening mode is audit or enforce.
	// +optional
	InputTrust *InputTrust `json:"inputTrust,omitempty"`
	// +kubebuilder:validation:MaxItems=256
	// +optional
	Runs []RunRecord `json:"runs,omitempty"`
	// +kubebuilder:validation:MaxLength=253
	// +optional
	RoomRef string `json:"roomRef,omitempty"`
	// +optional
	PullRequest *PullRequestRef `json:"pullRequest,omitempty"`
	// The post-merge monitor (merge gate classes MC7), for a class that declares one: each signal's
	// reading and the verdict, the worst of them. Unset until the task ends merged.
	// +optional
	Monitor *MonitorStatus `json:"monitor,omitempty"`
	// The issue the factory filed from this investigate task's proposal (RA9), once.
	// +optional
	Published *Published `json:"published,omitempty"`
	// +optional
	Usage Usage `json:"usage,omitempty"`
	// The task's usage has settled (R49): the meter's late readings have had their window, and
	// the total is final. Written once, with the one TaskTokens the settle records.
	// +optional
	UsageSettled bool `json:"usageSettled,omitempty"`
	// The task's first end (R34): the settle window counts from it, and Outcome is what it ended
	// as. A later Reverted revises neither.
	// +optional
	EndedAt *metav1.Time `json:"endedAt,omitempty"`
	// +kubebuilder:validation:Enum=accepted;merged_human;no_op;closed;stopped;rejected;reverted;failed
	// +optional
	Outcome string `json:"outcome,omitempty"`
	// A split's part whose outcome the team evaluation counts, under its parent's profile (R32):
	// written at its triage when the parent has one. Its merge's provenance is read for the mark
	// (R39), never for the parent.
	// +optional
	Evaluated bool `json:"evaluated,omitempty"`
	// Reviews of every role that asked for changes or gave no verdict, since the task last stepped up. Each
	// role's own maxRounds is counted from runs[].
	// +optional
	ReviewRounds int32 `json:"reviewRounds,omitempty"`
	// How many runs the task had when it stepped up: a role's review rounds are counted after them.
	// +optional
	RunsBeforeStep int32 `json:"runsBeforeStep,omitempty"`
	// +optional
	FixRuns int32 `json:"fixRuns,omitempty"`
	// FixRuns when the escalation step queued the task's run under its richer profile: the step
	// grants a fresh allowance, so merge.fixRuns counts from here (R33).
	// +optional
	FixRunsBeforeStep int32 `json:"fixRunsBeforeStep,omitempty"`
	// Re-runs of a cancelled required check, capped by merge.checkReruns. A cancelled check is
	// not a failure, so it never spends a fix run.
	// +optional
	CheckReruns int32 `json:"checkReruns,omitempty"`
	// The head CheckReruns counts against: a new head resets it.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	CheckRerunsHead string `json:"checkRerunsHead,omitempty"`
	// +optional
	Retries int32 `json:"retries,omitempty"`
	// RetriedBy is the maintainer whose /factory retry sent the task back, github:<login>: the
	// person its later runs are charged to (v2 per-person caps D2). Empty: the labeller.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	RetriedBy string `json:"retriedBy,omitempty"`
	// Automatic resumes of runs lost to their infrastructure (disruption design §4), every role
	// counted; capped by the config's resume.maxPerTask.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Resumes int32 `json:"resumes,omitempty"`
	// Consecutive runs the model provider refused (billing, authentication, quota): each holds the
	// task in Queued until ModelHoldUntil, and past the reconciler's bound it escalates. A run that
	// ends any other way clears it.
	// +kubebuilder:validation:Minimum=0
	// +optional
	ModelHolds int32 `json:"modelHolds,omitempty"`
	// The instant the task's next run may start after a model provider refusal.
	// +optional
	ModelHoldUntil *metav1.Time `json:"modelHoldUntil,omitempty"`
	// Returns from a transient AwaitingHuman hand-off to the merge gate (N1), every cause
	// counted; capped by the reconciler, so a flapping input cannot loop the gate.
	// +kubebuilder:validation:Minimum=0
	// +optional
	GateReentries int32 `json:"gateReentries,omitempty"`
	// The effective verdict of the last review: approve, changes or none.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Verdict string `json:"verdict,omitempty"`
	// Idempotency keys of the comments already posted (R22), and of the room messages
	// (room/<seq>/<key>). narrate trims the oldest: a display list, not a ledger (ruling SK).
	// +listType=set
	// +kubebuilder:validation:MaxItems=512
	// +kubebuilder:validation:items:MaxLength=512
	// +optional
	Narrated []string `json:"narrated,omitempty"`
	// Comments the task owes its issue or PR (ruling SO): written with the transition that caused
	// them, removed once posted. A task with any left is reconciled even after it ends.
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Outbox []Narration `json:"outbox,omitempty"`
	// StatusComment is the issue's one live status comment and its last successful remote body.
	// +optional
	StatusComment *StatusComment `json:"statusComment,omitempty"`
	// The last clientSeq the task took for a task_state message or its facts in its room (ruling
	// SK). The broker keeps one message per clientSeq, so the ledger is its own field, never trimmed
	// like narrated, and only rises: the next message is roomSeq + 1, persisted before it is posted.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:XValidation:rule="self >= oldSelf",message="roomSeq never goes down: the broker would drop a reused clientSeq"
	// +optional
	RoomSeq int64 `json:"roomSeq,omitempty"`
	// The task facts last written to the room: their seq comes from the roomSeq ledger (ruling SK).
	// +optional
	Facts *FactsLedger `json:"facts,omitempty"`
	// The trigger of the next implementer run, set when the task goes back to Queued (Δ5) and
	// cleared once that run exists.
	// +kubebuilder:validation:Enum=initial;review;human;ci;retry;resume;escalation;plan_revise
	// +optional
	NextTrigger string `json:"nextTrigger,omitempty"`
	// The scoper's outcome (scoper design SC12), set once when its run ends and kept when the task
	// later stops: ready, question, assumed, missing or failed, and the seq of the handoff that
	// carries the scope (0 for none). Unset: no scoper ran, or it has not ended.
	// +optional
	Scope *ScopeStatus `json:"scope,omitempty"`
	// The test contract (v3 feature 4, TF4, R14): the tester run's commit on agent/<task> as GitHub
	// recorded it, its test files and ids. Set once, when the tester's push is read; every implementer
	// run is held to it and the merge gate requires merge.contractCheck (rows 2b, 2c).
	// +optional
	Contract *ContractStatus `json:"contract,omitempty"`
	// The split's record on its parent (splitter design SL14): set when the scoper hands one off.
	// +optional
	Split *SplitStatus `json:"split,omitempty"`
	// The verifier the task went back to Queued for (§3): the next reviewer or tester run starts
	// NextRole is the verifier role Queued will start next (reviewer or a declared custom read role).
	// Set when a run finishes and hands off to the next verifier so it passes through Queued,
	// behind the caps and the human-driver rule (C4). Cleared once that run exists.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern="^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$"
	// +optional
	NextRole string `json:"nextRole,omitempty"`
	// GitHub review and comment ids already acted on (Δ5, commands). The reconciler trims the oldest.
	// +listType=set
	// +kubebuilder:validation:MaxItems=512
	// +optional
	Handled []int64 `json:"handled,omitempty"`
	// Maintainers' slash commands posted before the task reached the phase they apply in, held to
	// be applied once when it does (or, for a plan command, mentioned on the next plan). Each is
	// removed when applied or expired; the newest of a kind replaces an older one.
	// +listType=map
	// +listMapKey=id
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Held []HeldCommand `json:"held,omitempty"`
	// The last "not acted on" reply to each person whose command or review the factory refused,
	// at most one per person an hour. The reconciler keeps the newest.
	// +listType=map
	// +listMapKey=login
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Refusals []RefusalReply `json:"refusals,omitempty"`
	// The config that triaged the task: the circuit breaker resets with a new one (§6.4).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ConfigHash string `json:"configHash,omitempty"`
	// The generations of the factory's resources the task was triaged under (factory resources
	// D5): recorded, not pinned. Unset when every generation is zero (the file served it).
	// +optional
	ConfigGenerations *ConfigGenerations `json:"configGenerations,omitempty"`
	// The last room event seen for the running run (stuck detection, §6.3).
	// +optional
	LastActivity *metav1.Time `json:"lastActivity,omitempty"`
	// The task's root span (R46): minted at acceptance, exported once when the task ends.
	// +optional
	Trace *TraceRef `json:"trace,omitempty"`
	// Coordination is a parent's family record or a child's lineage (MR2).
	// +optional
	Coordination *CoordinationStatus `json:"coordination,omitempty"`
	// Result is an integration Task's outcome (MR10).
	// +optional
	Result *IntegrationResult `json:"result,omitempty"`
	// Stages is what each stage of the task cost and changed (WR5), filled as the task goes and
	// counted into the metrics once, at its end.
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Stages []StageRecord `json:"stages,omitempty"`
	// LatestSnapshotTag records the latest implementer VOLUMES Snapshot Tag retained for this
	// active Task (at most one per Task; released when superseded or when the Task ends).
	// +optional
	LatestSnapshotTag *SnapshotTagRef `json:"latestSnapshotTag,omitempty"`
}

// SnapshotTagRef names the latest Substrate VOLUMES Snapshot Tag captured from a clean
// implementer run on this Task for hot PR revision reuse.
type SnapshotTagRef struct {
	// +kubebuilder:validation:MaxLength=63
	Tag string `json:"tag"`
	// +kubebuilder:validation:MaxLength=63
	Atespace string `json:"atespace"`
	// +kubebuilder:validation:MaxLength=32
	RunID     string      `json:"runID"`
	CreatedAt metav1.Time `json:"createdAt"`
}

// StageRecord is one stage's runs, spend, and effect on a Task (WR5).
type StageRecord struct {
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern="^[a-z0-9]([-_a-z0-9]{0,61}[a-z0-9])?$"
	Stage string `json:"stage"`
	// +kubebuilder:validation:Minimum=0
	Runs int32 `json:"runs"`
	// +kubebuilder:validation:Minimum=0
	MicroUSD int64 `json:"microUSD"`
	// Seconds is the sum of the stage's finished runs (finish minus start), in whole seconds.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Seconds int64 `json:"seconds,omitempty"`
	// Effect is what the stage changed, a word of the stage's closed list.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Effect string `json:"effect,omitempty"`
	// Result is how the stage last ended, on a plan, tests, judge or review stage. The merge gate reads it for
	// the stages a MergePolicy requires, and reads nothing else.
	// +kubebuilder:validation:Enum=passed;failed;skipped
	// +optional
	Result string `json:"result,omitempty"`
	// Run is the run that produced the result; empty when a person answered.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	Run string `json:"run,omitempty"`
	// Commit is the head the result speaks about; empty for a plan, which has none.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Commit string `json:"commit,omitempty"`
	// +optional
	Counted bool `json:"counted,omitempty"`
}

// ResultOnly reports that the record holds a result and no run of the task ran the stage, as an approved split's plan on a part.
func (s StageRecord) ResultOnly() bool { return s.Runs == 0 && s.Effect == "" }

// StatusComment is the durable identity, last successful body and activity of a task's issue status comment.
type StatusComment struct {
	// +optional
	ID int64 `json:"id,omitempty"`
	// +kubebuilder:validation:MaxLength=4096
	// +optional
	Body string `json:"body,omitempty"`
	// Inactive means this Task no longer owes status updates after a permanent refusal or an
	// ownership stand-down. It does not mean the last remote write succeeded; ID and Body keep
	// their last successful values.
	// +optional
	Inactive bool `json:"inactive,omitempty"`
}

// ScopeStatus is the scoper's outcome on its task.
type ScopeStatus struct {
	// +kubebuilder:validation:Enum=ready;question;assumed;missing;failed
	State string `json:"state"`
	// +kubebuilder:validation:Minimum=0
	// +optional
	Seq int64 `json:"seq,omitempty"`
}

// PlanGateStatus tracks the plan gate on a plan-first task (phase F3).
type PlanGateStatus struct {
	// +kubebuilder:validation:Enum=proposed;approved;revised;split;escalated;skipped
	// +optional
	State string `json:"state,omitempty"`
	// SkippedBy is the maintainer whose /factory plan skip started the work without a plan, github:<login>.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	SkippedBy string `json:"skippedBy,omitempty"`
	// Revisions counts the answers that sent a plan back (/factory plan revise). It never goes down: a decision
	// names the plan it answers by it. Bounded as status.runs is.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=256
	// +optional
	Revisions int32 `json:"revisions,omitempty"`
	// Parked is true once the plan waited past workflow.planGateHours without an answer.
	// +optional
	Parked bool `json:"parked,omitempty"`
	// RevisionNote is the one note passed to the scoper on a revision run.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	RevisionNote string `json:"revisionNote,omitempty"`
}

// What became of an issue a task waits for (WaitsFor.Why), in the words the task's room carries.
const (
	WaitOpen     = envelope.WaitOpen
	WaitReverted = envelope.WaitReverted
	WaitDropped  = envelope.WaitDropped
	WaitMissing  = envelope.WaitMissing
)

// WaitsFor is an issue a task waits for, as the factory last read it.
type WaitsFor struct {
	// The issue's number, in the task's repository.
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
	// +kubebuilder:validation:Enum=open;reverted;dropped;missing
	Why string `json:"why"`
	// How many tasks that never ran wait behind this one, directly or through one another, while it asks
	// about a dropped or a missing issue: a discard drops them with it.
	// +optional
	Behind int32 `json:"behind,omitempty"`
}

// Waits reports that t only waits for another issue before it starts: a retry starts it anyway.
func (t *Task) Waits() bool { return t.Status.Phase == PhaseTriaged && t.Status.WaitsFor != nil }

// Fact is w as the task's room reads it.
func (w WaitsFor) Fact() *envelope.WaitsForFact {
	return &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why, Behind: int(w.Behind)}
}

// SplitStatus is a split as its parent keeps it (SL14).
type SplitStatus struct {
	// +kubebuilder:validation:Enum=proposed;approved;declined;superseded;expired;ignored
	State string `json:"state"`
	// The room seq of the handoff that carries the split.
	// +kubebuilder:validation:Minimum=1
	Seq int64 `json:"seq"`
	// How many parts the proposed split holds; 0 for an ignored one.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=5
	// +optional
	Of int32 `json:"of,omitempty"`
	// The maintainer whose /factory split approved it, github:<login>: every child's payer (SL11).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`
	// The parts opened so far, in order, each with its newest generation's task.
	// +kubebuilder:validation:MaxItems=5
	// +optional
	Children []SplitChild `json:"children,omitempty"`
	// Serialised records that a part touched a file outside its declared files, returning the
	// family to one part at a time for the remainder of the split (phase H3).
	// +optional
	Serialised bool `json:"serialised,omitempty"`
}

// SplitChild is one opened part.
type SplitChild struct {
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=5
	Index int32 `json:"index"`
	// +kubebuilder:validation:Minimum=1
	Issue int `json:"issue"`
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	Task string `json:"task"`
	// +kubebuilder:validation:Enum=landed;dropped;reverted
	// +optional
	Outcome string `json:"outcome,omitempty"`
	// A maintainer let the split go on without this part, which was dropped or reverted.
	// +optional
	Without bool `json:"without,omitempty"`
}

// FactsLedger is which facts a room seq carries, and whether the broker has them.
type FactsLedger struct {
	// +kubebuilder:validation:Minimum=1
	Seq int64 `json:"seq"`
	// +kubebuilder:validation:MaxLength=16
	Hash string `json:"hash"`
	// +optional
	Posted bool `json:"posted,omitempty"`
}

// TraceRef names the task's root span; the factory exports it from these ids at the end (R46).
// The ids never change once minted: every run of the task is parented on them.
// +kubebuilder:validation:XValidation:rule="self.traceID == oldSelf.traceID && self.spanID == oldSelf.spanID",message="a task's trace ids never change"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.exported) || !oldSelf.exported || (has(self.exported) && self.exported)",message="an exported span stays exported"
type TraceRef struct {
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{32}$`
	// +kubebuilder:validation:MaxLength=32
	// +kubebuilder:validation:XValidation:rule="self != '00000000000000000000000000000000'",message="an all-zero trace id is invalid W3C"
	TraceID string `json:"traceID"`
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{16}$`
	// +kubebuilder:validation:MaxLength=16
	// +kubebuilder:validation:XValidation:rule="self != '0000000000000000'",message="an all-zero span id is invalid W3C"
	SpanID string `json:"spanID"`
	// +optional
	Exported bool `json:"exported,omitempty"`
	// The collector refused the span for a day after the task ended: given up, never retried (ST2).
	// +optional
	ExportAbandoned bool `json:"exportAbandoned,omitempty"`
}

// Classification is the complexity classifier's verdict on the task (C7).
type Classification struct {
	// +kubebuilder:validation:Enum=light;standard;frontier
	Tier string `json:"tier"`
	// 0.0–1.0, as a string: CRDs avoid floats.
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Confidence string `json:"confidence,omitempty"`
	// +kubebuilder:validation:MaxLength=128
	Classifier string `json:"classifier"`
	// +kubebuilder:validation:Enum=none;default;static
	Fallback string `json:"fallback"`
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Shadow []ShadowVerdict `json:"shadow,omitempty"`
	// OD-14: forced to tier-frontier whatever the classifier said.
	// +optional
	Control bool `json:"control,omitempty"`
	// Scored when the task ends (§7): under, over or fit.
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Fit string `json:"fit,omitempty"`
	// Deterministic size-rule verdict at triage (D4, D6); nil when workflow.small.mode is off.
	// +optional
	Size *SizeVerdict `json:"size,omitempty"`
}

// SizeVerdict is the deterministic size-rule evaluation recorded at triage (D4, D6), together with
// the one-shot diff and budget outcome latches counted in shadow and live modes.
type SizeVerdict struct {
	// Mode is the repository's workflow.small.mode at triage: shadow or live.
	// +kubebuilder:validation:Enum=shadow;live
	// +kubebuilder:validation:MaxLength=6
	Mode string `json:"mode"`
	// Small is whether the size rule held at triage.
	Small bool `json:"small"`
	// Reason is the closed-set reason for the verdict (small, pinned, source, no_files,
	// too_many_files, no_acceptance, requires, protected, reviewer_earned).
	// +kubebuilder:validation:MaxLength=32
	Reason string `json:"reason"`
	// DiffOutcome is the first-diff check result once counted: held or outgrew.
	// +kubebuilder:validation:Enum=held;outgrew
	// +kubebuilder:validation:MaxLength=16
	// +optional
	DiffOutcome string `json:"diffOutcome,omitempty"`
	// BudgetOutcome is the end-of-task light-cap check result once counted: fits or exceeds.
	// +kubebuilder:validation:Enum=fits;exceeds
	// +kubebuilder:validation:MaxLength=16
	// +optional
	BudgetOutcome string `json:"budgetOutcome,omitempty"`
}

// ShadowVerdict is a classifier consulted in shadow: recorded, never acted on.
type ShadowVerdict struct {
	// +kubebuilder:validation:MaxLength=128
	Classifier string `json:"classifier"`
	// +kubebuilder:validation:MaxLength=16
	Tier string `json:"tier"`
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Confidence string `json:"confidence,omitempty"`
}

// RunRecord is one AgentRun the task started.
type RunRecord struct {
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	ID string `json:"id"`
	// +kubebuilder:validation:Enum=implementer;reviewer;tester;triager
	Role string `json:"role"`
	// Persona is the run's human-facing role when it differs from Role (e.g. scoper on a triager run,
	// or a custom read role on a reviewer run).
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Persona string `json:"persona,omitempty"`
	// Why the run exists.
	// +kubebuilder:validation:Enum=initial;review;human;ci;retry;resume;escalation;plan_revise
	Trigger string `json:"trigger"`
	// +optional
	Round int32 `json:"round,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Phase string `json:"phase,omitempty"`
	// The room's end reason (SP2 P15), else the AgentRun's.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Reason string `json:"reason,omitempty"`
	// +kubebuilder:validation:MaxLength=32
	// +optional
	Verdict string `json:"verdict,omitempty"`
	// +optional
	Tokens int64 `json:"tokens,omitempty"`
	// The run's cost in micro-dollars, cache reads at their own rate, as the meter priced it.
	// +optional
	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
	// The completion judge's part of costMicroUSD, priced from the tokens the harness reported: a split
	// for people, which no cap reads.
	// +kubebuilder:validation:Minimum=0
	// +optional
	JudgeMicroUSD int64 `json:"judgeMicroUSD,omitempty"`
	// Why the meter could not price the run: its task is then held to TaskTokens.
	// +kubebuilder:validation:Enum=unpriced;untyped
	// +optional
	Unpriced string `json:"unpriced,omitempty"`
	// The person the run was charged to beside the fleet (v2 per-person caps D2), github:<login>;
	// empty when per-person caps were off or no person caused it.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ChargedTo string `json:"chargedTo,omitempty"`
	// The room's lastSeq when the run was created: verdicts are read after it.
	// +optional
	StartSeq int64 `json:"startSeq,omitempty"`
	// The pull request's head a reviewer or tester run was given: its approve counts for that
	// commit only, and only while the head has not moved. On an implementer run started on an
	// existing pull request, the head it started from: a revision's narration lists what it changed.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	HeadSHA string `json:"headSHA,omitempty"`
	// VouchedHeadSHA is the head of an implementer run that stopped with its pull request open,
	// vouched for by the factory itself: every commit claims one of the task's implementer runs and
	// every push of the branch is the agents App's (D13). It stands for the report the stopped run
	// never made; any later push moves the head away from it.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	VouchedHeadSHA string `json:"vouchedHeadSHA,omitempty"`
	// +optional
	Started *metav1.Time `json:"started,omitempty"`
	// +optional
	Finished *metav1.Time `json:"finished,omitempty"`
	// EndedAt is the run's own finish time, from its AgentRun's status: finished is when the factory
	// saw the end, which a factory outage delays. Unset when the run reported none.
	// +optional
	EndedAt *metav1.Time `json:"endedAt,omitempty"`
	// What the run ran on (R10), each field filled once as it becomes known.
	// +optional
	Provenance RunProvenance `json:"provenance,omitempty"`
	// The hardening shadow pass has recorded this run's GitHub writes (H1): set once, so the pass
	// never runs twice for one run.
	// +optional
	Shadowed bool `json:"shadowed,omitempty"`
	// The run started under hardening audit (H1): only such a run is shadowed, so turning audit on
	// never backfills runs that started before it.
	// +optional
	Audited bool `json:"audited,omitempty"`
	// The shadow pass's failed attempts on this run, each retried after a doubling wait; at the cap
	// the run is marked shadowed and reported incomplete.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=16
	// +optional
	ShadowAttempts int32 `json:"shadowAttempts,omitempty"`
	// Timings is the harness's numeric-only phase breakdown, check run count, and step count.
	// +optional
	Timings *RunTimings `json:"timings,omitempty"`
}

// RunTimings is a run's phase durations in whole seconds, harness check run count, and step count.
type RunTimings struct {
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Boot *int32 `json:"boot,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Clone *int32 `json:"clone,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Install *int32 `json:"install,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Conversation *int32 `json:"conversation,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Checks *int32 `json:"checks,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Fix *int32 `json:"fix,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=86400
	// +optional
	Other *int32 `json:"other,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=8
	// +optional
	CheckRuns *int32 `json:"checkRuns,omitempty"`
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=10000
	// +optional
	Steps *int32 `json:"steps,omitempty"`
}

// InputTrust is status.inputTrust (hardening UH7, HR8): the lowest author trust a task's runs read,
// the items withheld per source kind, and each distinct source kind and level. Under audit nothing
// is withheld: Withheld counts what enforcement would have kept out, and Min includes that text,
// since the run could read it.
type InputTrust struct {
	// +kubebuilder:validation:Enum=blocked;none;unapproved;approved;merged
	Min string `json:"min"`
	// +kubebuilder:validation:MaxProperties=16
	// +optional
	Withheld map[string]InputCount `json:"withheld,omitempty"`
	// +kubebuilder:validation:MaxItems=16
	// +optional
	Sources []TrustSource `json:"sources,omitempty"`
	// The hardening mode the record was taken under.
	// +kubebuilder:validation:Enum=audit;enforce
	Mode string `json:"mode"`
}

// InputCount is a number of withheld items.
// +kubebuilder:validation:Minimum=0
type InputCount int32

// TrustSource is one input's kind and level: never its content.
type TrustSource struct {
	// +kubebuilder:validation:Enum=default_branch;steering;factory;issue;comment;own_ci;foreign_ci;room;parent;runlore;tool_result
	Kind string `json:"kind"`
	// +kubebuilder:validation:Enum=blocked;none;unapproved;approved;merged
	Level string `json:"level"`
}

// RunProvenance is what a run ran on (R10). The reconciler fills each field once, from the
// run's claim or the meter, and never changes it; ServedModels only grows. Empty: not known
// yet, or the claim predates the field — never a guess.
type RunProvenance struct {
	// The factory build that created the claim (version.Version), from its CREATE-only annotation.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	FactoryVersion string `json:"factoryVersion,omitempty"`
	// The CompositionRevision Crossplane bound the claim to, as first read.
	// +kubebuilder:validation:MaxLength=253
	// +optional
	CompositionRevision string `json:"compositionRevision,omitempty"`
	// The harness container's imageID, <repository>@sha256:<digest>, as the composition read it
	// from the run's pod.
	// +kubebuilder:validation:MaxLength=320
	// +optional
	HarnessImage string `json:"harnessImage,omitempty"`
	// The models that served the run, as the meter read gen_ai_request_model; sorted.
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=64
	// +optional
	ServedModels []string `json:"servedModels,omitempty"`
	// Which config chose the run's model (v3 F15, F3): the tier's model, the template's
	// reviewerModel, or the class's loops.<class>.models (a public task only), set at creation.
	// +kubebuilder:validation:Enum=tier;reviewerModel;classModels;label;treatment
	// +optional
	ModelSource string `json:"modelSource,omitempty"`
	// Harness is the harness recorded on the run's AgentRun claim (openhands, opencode or codex).
	// +kubebuilder:validation:Enum=openhands;opencode;codex
	// +optional
	Harness string `json:"harness,omitempty"`
	// Screenshots says the run's claim asked for the browser sidecar (v5 Q16), set at creation.
	// +optional
	Screenshots bool `json:"screenshots,omitempty"`
}

// The sources of a run's model (RunProvenance.ModelSource).
const (
	ModelSourceTier          = "tier"
	ModelSourceReviewerModel = "reviewerModel"
	ModelSourceClassModels   = "classModels"
	// ModelSourceLabel is a maintainer's model:<alias> label pin (Gemini plan A7).
	ModelSourceLabel = "label"
	// ModelSourceTreatment is evaluation.treatmentModel on a treatment task (Gemini plan A8).
	ModelSourceTreatment = "treatment"
)

// IsZero reports whether no fact the room shows is known yet: ModelSource is the factory's own
// record, set at creation, and never makes a run's provenance a room fact on its own.
func (p RunProvenance) IsZero() bool {
	return p.FactoryVersion == "" && p.CompositionRevision == "" && p.HarnessImage == "" && len(p.ServedModels) == 0 && p.Harness == ""
}

// MonitorStatus is one merge's watch. A signal is "" while open, then healthy, regression or
// inconclusive; Verdict is set at the first regression, or when every signal is final.
type MonitorStatus struct {
	Since metav1.Time `json:"since"`
	// +kubebuilder:validation:Enum="";healthy;regression;inconclusive
	// +optional
	Main string `json:"main,omitempty"`
	// +kubebuilder:validation:Enum="";healthy;regression;inconclusive
	// +optional
	Oracle string `json:"oracle,omitempty"`
	// +kubebuilder:validation:Enum="";healthy;regression;inconclusive
	// +optional
	Flux string `json:"flux,omitempty"`
	// +kubebuilder:validation:Enum="";healthy;regression;inconclusive
	// +optional
	Verdict string `json:"verdict,omitempty"`
	// Later pull requests that fixed this merge (MC8).
	// +kubebuilder:validation:MaxItems=16
	// +optional
	FollowUps []int `json:"followUps,omitempty"`
	// The last follow-up read could not say (a failed read, no blame, an omitted patch, a
	// truncated search): the watch cannot end healthy while it holds.
	// +optional
	FollowUpsUnread bool `json:"followUpsUnread,omitempty"`
	// The detector runs read after the merge (R37).
	// +kubebuilder:validation:MaxItems=8
	// +optional
	OracleRuns []int64 `json:"oracleRuns,omitempty"`
	// The Flux source's fetch time the first pass that saw it hold the merge commit (R33): an upper
	// bound on when the merge was applied. The blame window and the settle time end `within` later.
	// +optional
	Applied *metav1.Time `json:"applied,omitempty"`
	// Where the Flux blame window starts: the source's fetch time when the first observed revision
	// is the merge commit, else the merge's own time (the merge was fetched somewhere before Applied).
	// +optional
	BlameFrom *metav1.Time `json:"blameFrom,omitempty"`
	// The Flux objects found not Ready in the window, kind/namespace/name, the first five.
	// +kubebuilder:validation:MaxItems=5
	// +kubebuilder:validation:items:MaxLength=320
	// +optional
	FluxBlamed []string `json:"fluxBlamed,omitempty"`
	// The verdict comment is on the pull request.
	// +optional
	Posted bool `json:"posted,omitempty"`
	// RunLore's verdict on this fix (RA11), recorded by POST /v1/tasks/{task}/verification.
	// +optional
	Verification *Verification `json:"verification,omitempty"`
	// The verification signal: healthy for resolved, regression for persisting, inconclusive when
	// the window closed with no verdict. Set only for a merge whose origin is an internal
	// principal that verifies (R12).
	// +kubebuilder:validation:Enum="";healthy;regression;inconclusive
	// +optional
	Verified string `json:"verified,omitempty"`
	// The follow-up issue filed when RunLore's verdict was persisting (RA12), filed once.
	// +optional
	FollowUpIssue int `json:"followUpIssue,omitempty"`
}

// Verification is an internal principal's verdict on the fix its proposal led to (RA11).
type Verification struct {
	// +kubebuilder:validation:Enum=resolved;persisting
	Verdict string        `json:"verdict"`
	Alert   VerifiedAlert `json:"alert"`
	// When the principal checked.
	CheckedAt metav1.Time `json:"checkedAt"`
	// When the factory recorded it.
	RecordedAt metav1.Time `json:"recordedAt"`
	// The principal that sent it, system:<name>.
	// +kubebuilder:validation:MaxLength=64
	By string `json:"by"`
}

// VerifiedAlert is the alert a verdict is about.
type VerifiedAlert struct {
	// +kubebuilder:validation:MaxLength=256
	Name          string `json:"name"`
	FiringAtMerge bool   `json:"firingAtMerge"`
	FiringNow     bool   `json:"firingNow"`
}

// PolicyNone is PullRequestRef.Policy of a pull request whose last decision named no policy. No policy
// can be called that; the decision record writes class=- for it too.
const PolicyNone = "-"

// PullRequestRef is the task's pull request and what happened to it.
type PullRequestRef struct {
	Number int `json:"number"`
	// +kubebuilder:validation:MaxLength=2048
	URL string `json:"url"`
	// +kubebuilder:validation:MaxLength=128
	// +optional
	NodeID string `json:"nodeID,omitempty"`
	// The head when the pull request was found, then the head the merge gate last acted on: merged,
	// or handed to a human (N1: a push after the hand-off keeps it with the human).
	// +kubebuilder:validation:MaxLength=64
	// +optional
	HeadSHA string `json:"headSHA,omitempty"`
	// The head the merge gate last decided "arm" or "shadow" on. An adopted merge of any other
	// head (Renovate's automerge of a head the gate refused or never read) is not watched.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	DecidedHeadSHA string `json:"decidedHeadSHA,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	MergeCommitSHA string `json:"mergeCommitSHA,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	MergedBy string `json:"mergedBy,omitempty"`
	// +optional
	AutoMerged bool `json:"autoMerged,omitempty"`
	// WasDraft records that this PR was observed as a draft at least once, so marking it Ready for
	// review early does not trigger draft_mode_mismatch (UP14).
	// +optional
	WasDraft bool `json:"wasDraft,omitempty"`
	// HumanCommits is never cleared: one human commit makes the merge merged_human, not accepted.
	// +optional
	HumanCommits bool `json:"humanCommits,omitempty"`
	// Edited is HumanCommits for a merge the evaluation does not count: read at best effort for the
	// room's facts alone, never for an outcome.
	// +optional
	Edited bool `json:"edited,omitempty"`
	// ChangedFiles is how many files the pull request changed when it ended.
	// +kubebuilder:validation:Minimum=0
	// +optional
	ChangedFiles int `json:"changedFiles,omitempty"`
	// MergedHow says who judged the merge the merger made (human path AM1): "class", the class's
	// own conditions (AutoMerged), or "approved", a maintainer's approval of the head, named in
	// ApprovedBy. Empty for a merge the merger did not make.
	// +kubebuilder:validation:Enum=class;approved
	// +optional
	MergedHow string `json:"mergedHow,omitempty"`
	// ApprovedBy is the maintainer whose approval of the head the merger merged on (AM1); empty
	// unless MergedHow is "approved".
	// +kubebuilder:validation:MaxLength=64
	// +optional
	ApprovedBy string `json:"approvedBy,omitempty"`
	// MergePath is how the pull request was merged, as pr_outcomes_total counts it: auto (the
	// merger, on the class's conditions), approved (the merger, on a maintainer's approval), human
	// (a person merged a head a maintainer approved), by_hand (a path the gate never merges: a run
	// skill, a gate path, an upkeep or steering path), bypass (a person merged a head no maintainer
	// approved) or agent (the agents App merged it). Empty until merged, and on Tasks merged before
	// it was recorded.
	// +kubebuilder:validation:Enum=auto;approved;human;by_hand;bypass;agent
	// +optional
	MergePath string `json:"mergePath,omitempty"`
	// Policy is the merge policy the gate last decided the pull request under, chosen from its diff
	// (merge policies MR1): the merge, the breaker, the day's count and the monitor read it. Empty
	// before a decision, and then the task's predictedClass stands for it; "-" when the last decision
	// named no policy, and then no policy counts a maintainer's merge.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Policy string `json:"policy,omitempty"`
	// Decision is the readable form of the decision record: measured values and each policy's refusal.
	// +kubebuilder:validation:MaxLength=2048
	// +optional
	Decision string `json:"decision,omitempty"`
	// +optional
	ArmedAt *metav1.Time `json:"armedAt,omitempty"`
	// +optional
	MergedAt *metav1.Time `json:"mergedAt,omitempty"`
	// HandedOffAt is the first hand-off to a human (AM9): the start of the hand-off to merge
	// histogram. Set once, by the first entry to AwaitingHuman with a pull request.
	// +optional
	HandedOffAt *metav1.Time `json:"handedOffAt,omitempty"`
	// ReadyAt is the first instant the pull request was ready for its human: the earlier of a valid
	// reviewer approve or the first hand-off to a maintainer. Set once; latches time_to_ready_seconds.
	// +optional
	ReadyAt *metav1.Time `json:"readyAt,omitempty"`
	// HandedOffReason is the reason of the first hand-off to a human (AM9), the histogram's label.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	HandedOffReason string `json:"handedOffReason,omitempty"`
	// +optional
	RevertNumber int `json:"revertNumber,omitempty"`
	// RevertHeadSHA is the head GitHub created with the revert pull request. Only this exact head
	// may be merged automatically; a later push leaves the revert with a maintainer.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	RevertHeadSHA string `json:"revertHeadSHA,omitempty"`
	// Drill: the revert was a maintainer's drill (AM6); the breaker does not count it.
	// +optional
	Drill bool `json:"drill,omitempty"`
	// Grant is the saved approval grant the merger's merge was authorized under, "<id>:<version>"
	// (merge policy stage 5): a revert of the merge disables it. Empty when no grant was used.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{26}:[1-9][0-9]{0,8}$`
	// +kubebuilder:validation:MaxLength=36
	// +optional
	Grant string `json:"grant,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Author string `json:"author,omitempty"`
	// Everyone who has submitted a review, oldest first.
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MaxLength=64
	// +optional
	Reviewers []string `json:"reviewers,omitempty"`
	// Approval is a maintainer's approval an AwaitingHuman agents pull request shows with
	// merge.approveToMerge off, for the room's facts and narration. It never changes the reason, so
	// every return and by-hand guidance stands. Cleared when no maintainer's approval stands (a
	// dismissal, a veto) and by the task's next transition.
	// +optional
	Approval *ApprovalRef `json:"approval,omitempty"`
}

// ApprovalRef is a maintainer's APPROVED review as the room shows it and as the merge gate binds
// it: who, the commit approved, why it is stale (older_commit, newer commits landed since;
// before_runs_ended, it names the head but came before the task's last pushing run ended; empty
// while current), and the binding metadata (reviewID, boundAt, reused) for deterministic approval
// reuse.
type ApprovalRef struct {
	// +kubebuilder:validation:MaxLength=64
	By string `json:"by"`
	// +kubebuilder:validation:MaxLength=64
	Commit string `json:"commit"`
	// +kubebuilder:validation:Enum=older_commit;before_runs_ended
	// +optional
	Stale string `json:"stale,omitempty"`
	// ReviewID is the GitHub review id of the approval that bound to Commit.
	// +kubebuilder:validation:Minimum=0
	// +optional
	ReviewID int64 `json:"reviewID,omitempty"`
	// BoundAt is when the merge gate first bound this approval to Commit.
	// +optional
	BoundAt *metav1.Time `json:"boundAt,omitempty"`
	// Reused is how many times this bound approval has carried to a descendant head, at most maxPushes.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Reused int `json:"reused,omitempty"`
}

// Usage is the task's token spend.
type Usage struct {
	// Σ of the task's run usage; it never drops (SP1 §2).
	// +optional
	Tokens int64 `json:"tokens,omitempty"`
	// Σ of the task's run costs, in micro-dollars.
	// +optional
	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
}

// Narration is one pending comment. Its key is the comment's idempotency key: in status.narrated
// once posted, and in the comment's marker, which a retry finds when a post landed but failed.
type Narration struct {
	// +kubebuilder:validation:MaxLength=128
	Key string `json:"key"`
	// The issue or PR it goes to; 0 waits for the task's first target (a profile announcement
	// queued before a schedule's task has a pull request).
	// +kubebuilder:validation:Minimum=0
	Number int `json:"number"`
	// The factory's own words, never text a user wrote.
	// +kubebuilder:validation:MaxLength=4096
	Body string `json:"body"`
}

// HeldCommand is a maintainer's slash command held until the task reaches the phase it applies in.
type HeldCommand struct {
	// The GitHub comment id that carried it.
	// +kubebuilder:validation:Minimum=1
	ID int64 `json:"id"`
	// The command, without its /factory prefix.
	// +kubebuilder:validation:Enum=retry;retry-deeper;retry-openhands;split;skip-plan;fix;plan-approve;plan-revise;plan-split
	Command string `json:"command"`
	// The maintainer's GitHub login.
	// +kubebuilder:validation:MaxLength=39
	Author string `json:"author"`
	// When the comment was posted, by GitHub's clock.
	At metav1.Time `json:"at"`
}

// RefusalReply is when the factory last told a person their input was not acted on.
type RefusalReply struct {
	// The GitHub login, as it was written.
	// +kubebuilder:validation:MaxLength=39
	Login string      `json:"login"`
	At    metav1.Time `json:"at"`
}

// ConfigGenerations are the generations of the factory's resources a task was triaged under
// (factory resources D5): recorded, not pinned. Zero means the file.
type ConfigGenerations struct {
	Factory     int64 `json:"factory,omitempty"`
	Repository  int64 `json:"repository,omitempty"`
	MergePolicy int64 `json:"mergePolicy,omitempty"`
}

// TaskIntake is a planned task's intake record (P5, P7, P13). Class is a declared class and Profile
// a pin only when Login maintains the repository at triage; Suggested is read by the agreement metric alone, never by a
// brief; Login is the sponsor the factory resolved, never a value from the request.
type TaskIntake struct {
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]{0,62}$`
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Class string `json:"class,omitempty"`
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]{0,62}$`
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Suggested string `json:"suggested,omitempty"`
	// Profile is the profile the plan pinned (P5): a pin only when Login maintains the repository at
	// triage, which checks it again (P6).
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9-]{0,62}$`
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Profile string `json:"profile,omitempty"`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Login string `json:"login,omitempty"`
	// StepUpShown is true when the confirmed plan carried the "if it steps up" cost figure (WR4).
	// +optional
	StepUpShown bool `json:"stepUpShown,omitempty"`
	// Outcome is the outcome the confirmed plan carried (phase F); unset is change.
	// +kubebuilder:validation:Enum=change;plan-first;review;report
	// +kubebuilder:validation:MaxLength=16
	// +optional
	Outcome string `json:"outcome,omitempty"`
	// Harness is an optional maintainer harness selection pinned at intake (openhands, opencode or codex).
	// +kubebuilder:validation:Enum=openhands;opencode;codex
	// +optional
	Harness string `json:"harness,omitempty"`
}
