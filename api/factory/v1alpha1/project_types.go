// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// A Project's states: its umbrella issue's on GitHub.
const (
	ProjectOpen   = "open"
	ProjectClosed = "closed"
)

// ConditionProjectSynced is True on a Project whose last pass read GitHub. False keeps the last
// mirror, and status.observedAt says how old it is.
const ConditionProjectSynced = "Synced"

// The Synced condition's reasons: a closed set, never an error's text.
const (
	ReasonProjectSynced            = "synced"
	ReasonProjectGitHubUnavailable = "github_unavailable"
	ReasonProjectUnserved          = "repository_unserved"
	ReasonProjectOverLimit         = "over_limit"
)

// Project mirrors one GitHub umbrella issue and its sub-issue tree (projects design), and keeps what people
// decided about it: who started which issues with how much. The factory writes it and nobody edits it. Its
// name is taskid.Name(taskid.ProjectKey(repository, issue)), the project's id everywhere.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=proj
// +kubebuilder:printcolumn:name="Repository",type=string,JSONPath=`.spec.repository`
// +kubebuilder:printcolumn:name="Issue",type=integer,JSONPath=`.spec.issue`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=`.status.title`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z2-7]{8}$')",message="a Project is named with a C2 id: 8 characters of [a-z2-7]"
type Project struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ProjectSpec   `json:"spec"`
	Status            ProjectStatus `json:"status,omitempty"`
}

// ProjectList is a list of Project.
//
// +kubebuilder:object:root=true
type ProjectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Project `json:"items"`
}

// ProjectSpec names the umbrella issue. It never changes: another issue is another Project.
//
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="a Project's spec is fixed at creation"
type ProjectSpec struct {
	// Repository is the umbrella's owner/name, in the factory config's spelling.
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// Issue is the umbrella's number.
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
}

// ProjectStatus is the mirror: the umbrella, its members, and how the last pass went. record alone is not
// read from GitHub.
type ProjectStatus struct {
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Title string `json:"title,omitempty"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
	// +kubebuilder:validation:Enum=open;closed
	// +optional
	State string `json:"state,omitempty"`
	// ClosedAt is when the umbrella closed: the Project is deleted 30 days later.
	// +optional
	ClosedAt *metav1.Time `json:"closedAt,omitempty"`
	// ObservedAt is the last successful sync the factory recorded.
	// +optional
	ObservedAt *metav1.Time `json:"observedAt,omitempty"`
	// Members are the umbrella's descendants in served repositories, breadth-first.
	// +kubebuilder:validation:MaxItems=100
	// +optional
	Members []ProjectMember `json:"members,omitempty"`
	// Unserved counts the members in repositories this factory does not serve; none is stored.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Unserved int32 `json:"unserved,omitempty"`
	// Truncated counts the members found beyond the 100 kept.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Truncated int32 `json:"truncated,omitempty"`
	// Record is what people decided about the project, unset until its first Start. Only it proves that an
	// issue was started: a label, a comment or an issue's text never does.
	// +optional
	Record *ProjectRecord `json:"record,omitempty"`
	// SpentMicroUSD is what the tasks its Starts began have cost, those of a stopped Start left out.
	// +kubebuilder:validation:Minimum=0
	// +optional
	SpentMicroUSD int64 `json:"spentMicroUSD,omitempty"`
	// HeldMicroUSD is what those tasks take from the amount approved: one that runs counts at its full cap
	// until it ends, any other at what it cost.
	// +kubebuilder:validation:Minimum=0
	// +optional
	HeldMicroUSD int64 `json:"heldMicroUSD,omitempty"`
	// TasksPerDay is how many tasks the factory may start in a day (caps.tasksPerDay), for the page to say why an
	// issue starts tomorrow.
	// +kubebuilder:validation:Minimum=0
	// +optional
	TasksPerDay int32 `json:"tasksPerDay,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=4
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// ProjectRecord is what people decided about a project: its Starts, the amounts, a pause. The factory's API
// writes it. The poller only notes on it what reached GitHub.
type ProjectRecord struct {
	// Starts are each Start and each amount added since, oldest first.
	// +kubebuilder:validation:MaxItems=100
	// +optional
	Starts []ProjectStart `json:"starts,omitempty"`
	// Paused is who paused the project: nothing new starts until someone resumes it, and running work goes on.
	// +optional
	Paused *ProjectAct `json:"paused,omitempty"`
}

// ProjectAct is who did something to a project, and when.
type ProjectAct struct {
	// By is their GitHub login.
	// +kubebuilder:validation:MaxLength=64
	By string      `json:"by"`
	At metav1.Time `json:"at"`
}

// ProjectStart is one Start: the issues it approved and what they may spend. One that names no issue adds its
// amount to the project's.
type ProjectStart struct {
	// By is the GitHub login of whoever pressed it: its tasks are theirs.
	// +kubebuilder:validation:MaxLength=64
	By string `json:"by"`
	// At is when. No two Starts of a project share it, so it names this one on the tasks it began.
	At metav1.Time `json:"at"`
	// AmountMicroUSD is what it adds to the project's amount.
	// +kubebuilder:validation:Minimum=0
	AmountMicroUSD int64 `json:"amountMicroUSD"`
	// +kubebuilder:validation:MaxItems=100
	// +optional
	Issues []ProjectStartIssue `json:"issues,omitempty"`
	// Said: the umbrella issue has the comment that says so.
	// +optional
	Said bool `json:"said,omitempty"`
	// Stopped is who stopped the project after it: an issue that had not started by then needs another Start.
	// +optional
	Stopped *ProjectAct `json:"stopped,omitempty"`
}

// ProjectStartIssue is an issue that a Start approved.
type ProjectStartIssue struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
	// LabelledAt is when the factory put the start label on it. It does so once.
	// +optional
	LabelledAt *metav1.Time `json:"labelledAt,omitempty"`
}

// ProjectMember is one issue under the umbrella.
type ProjectMember struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Title string `json:"title,omitempty"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
	// +kubebuilder:validation:Enum=open;closed
	State string `json:"state"`
	// StateReason is GitHub's state_reason: completed, not_planned, duplicate, reopened or empty.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	StateReason string `json:"stateReason,omitempty"`
	// Work is what became of the issue: done once its change merged or it was closed as completed, dropped
	// once it was closed as not planned or as a duplicate, reverted once its change was taken back. Empty
	// while it is still to do, and again once it is reopened and gets a new task.
	// +kubebuilder:validation:Enum=done;dropped;reverted
	// +optional
	Work string `json:"work,omitempty"`
	// BlockedBy are the issues this one comes after, in repositories this factory serves: GitHub's
	// "blocked by" links, then those its task waits for. The project's steps come from them.
	// +kubebuilder:validation:MaxItems=50
	// +optional
	BlockedBy []ProjectBlocker `json:"blockedBy,omitempty"`
	// HiddenBlockers counts the issues that block this one without being named here: GitHub does not show
	// them to this factory, this factory does not serve their repository and they are not completed, or it
	// has not read that repository's file yet.
	// +kubebuilder:validation:Minimum=0
	// +optional
	HiddenBlockers int32 `json:"hiddenBlockers,omitempty"`
	// Project is the id of the nested project when this member is itself an umbrella: it is one
	// row here, and its own members are that project's.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	// +optional
	Project string `json:"project,omitempty"`
	// Parent: it has sub-issues of its own, and they carry its work. A Start leaves it out.
	// +optional
	Parent bool `json:"parent,omitempty"`
	// CeilingMicroUSD is the most a task on it may spend under the workflow it runs, or would run: what a Start
	// counts for it.
	// +kubebuilder:validation:Minimum=0
	// +optional
	CeilingMicroUSD int64 `json:"ceilingMicroUSD,omitempty"`
	// Tasks are the member's tasks, newest first: the first is its room.
	// +kubebuilder:validation:MaxItems=8
	// +optional
	Tasks []ProjectTask `json:"tasks,omitempty"`
	// +kubebuilder:validation:MaxItems=5
	// +optional
	PullRequests []ProjectPullRequest `json:"pullRequests,omitempty"`
}

// ProjectBlocker is an issue that another one comes after.
type ProjectBlocker struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
	// Work is what became of it, as a member's: anything but done holds the other one back.
	// +kubebuilder:validation:Enum=done;dropped;reverted
	// +optional
	Work string `json:"work,omitempty"`
	// Release is set when it is in another repository than the issue it holds back, and that repository says in
	// its own file that it publishes releases: until it is done, the release holds the other issue back too.
	// +optional
	Release *ProjectRelease `json:"release,omitempty"`
}

// ProjectRelease is how far what an issue brought is on its way into a version of its repository.
type ProjectRelease struct {
	// State is waiting while no version has it, then what the checks of the version say: running, failed, or
	// passed for their first minutes. It is done once the version counts, and unseen when this factory has no
	// merger App, which is what reads checks.
	// +kubebuilder:validation:Enum=waiting;running;failed;passed;done;unseen
	State string `json:"state"`
	// Version is the tag of the version, absent while none has it.
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Version string `json:"version,omitempty"`
	// Check is the check that failed.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Check string `json:"check,omitempty"`
}

// ProjectTask is one Task of a member, kept after the Task is gone.
type ProjectTask struct {
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	Name string `json:"name"`
	// CostMicroUSD is the Task's status.usage.costMicroUSD as last read; it never drops.
	// +kubebuilder:validation:Minimum=0
	// +optional
	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
	// Ended: the Task reached a terminal phase, or is gone.
	// +optional
	Ended bool `json:"ended,omitempty"`
	// Waiting: the Task has not started, because something it waits for is not done.
	// +optional
	Waiting bool `json:"waiting,omitempty"`
	// Reason is the Task's own code for what it waits for before a run ("waiting_dependency").
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Reason string `json:"reason,omitempty"`
	// Start is the Start that began it, by its time. Unset for a task started in any other way, which is not
	// in the project's amount.
	// +optional
	Start *metav1.Time `json:"start,omitempty"`
}

// ProjectPullRequest is a pull request that carries a member.
type ProjectPullRequest struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Number int32 `json:"number"`
	// +kubebuilder:validation:Enum=open;closed;merged
	State string `json:"state"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
}
