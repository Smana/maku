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

// Project mirrors one GitHub umbrella issue and its sub-issue tree (projects design): the factory
// writes it, nobody edits it, and it groups and reports only. Its name is
// taskid.Name(taskid.ProjectKey(repository, issue)), the project's id everywhere.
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

// ProjectStatus is the mirror: the umbrella, its members, and how the last pass went.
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
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=4
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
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
	// them to this factory, or this factory does not serve their repository and they are not completed.
	// +kubebuilder:validation:Minimum=0
	// +optional
	HiddenBlockers int32 `json:"hiddenBlockers,omitempty"`
	// Project is the id of the nested project when this member is itself an umbrella: it is one
	// row here, and its own members are that project's.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	// +optional
	Project string `json:"project,omitempty"`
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
	// Waiting: the Task has not started, because an issue it depends on is not done.
	// +optional
	Waiting bool `json:"waiting,omitempty"`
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
