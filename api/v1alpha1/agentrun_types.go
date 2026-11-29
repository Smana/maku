// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// AgentRun is one agent run, for the run-controller (adoption 3a). Its spec is SP1's XRD's
// (crossplane-configuration apis/agentrun/definition.yaml), so a run manifest suits both
// runtimes. The name prefix is the controller's config, so only the id shape is checked here.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Role",type=string,JSONPath=`.spec.role`
// +kubebuilder:printcolumn:name="Room",type=string,JSONPath=`.spec.roomRef`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.reason`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z0-9][a-z0-9-]*-[a-z2-7]{8}$')",message="an AgentRun is named <prefix><runId>, runId being 8 characters of [a-z2-7]"
type AgentRun struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AgentRunSpec   `json:"spec"`
	Status            AgentRunStatus `json:"status,omitempty"`
}

// AgentRunList is a list of AgentRuns.
// +kubebuilder:object:root=true
type AgentRunList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentRun `json:"items"`
}

// AgentRunSpec is what the run does, on which repository, for whom.
// +kubebuilder:validation:XValidation:rule="self.role != 'reviewer' || (has(self.task.url) && self.task.url.matches('^https://github\\\\.com/[^/]+/[^/]+/pull/[0-9]+$'))",message="a reviewer run needs a pull request URL as its task"
// +kubebuilder:validation:XValidation:rule="self.role == 'reviewer' || !has(self.task.text) || !has(self.task.url)",message="only a reviewer run carries both task.text and task.url"
// +kubebuilder:validation:XValidation:rule="!has(self.task.url) || self.task.url.startsWith('https://github.com/' + self.repository + '/')",message="task.url must point into spec.repository"
// +kubebuilder:validation:XValidation:rule="self.dataClass != 'internal' || !has(self.egress) || !has(self.egress.profiles) || size(self.egress.profiles) == 0",message="an internal run takes no egress profiles"
// +kubebuilder:validation:XValidation:rule="has(self.branch) == has(oldSelf.branch) && (!has(self.branch) || self.branch == oldSelf.branch)",message="branch is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="has(self.roomRef) == has(oldSelf.roomRef) && (!has(self.roomRef) || self.roomRef == oldSelf.roomRef)",message="roomRef is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="has(self.queueName) == has(oldSelf.queueName) && (!has(self.queueName) || self.queueName == oldSelf.queueName)",message="queueName is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="has(self.suspendable) == has(oldSelf.suspendable) && (!has(self.suspendable) || self.suspendable == oldSelf.suspendable)",message="suspendable is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="has(self.prDraft) == has(oldSelf.prDraft) && (!has(self.prDraft) || self.prDraft == oldSelf.prDraft)",message="prDraft is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="has(self.meteredBy) == has(oldSelf.meteredBy) && (!has(self.meteredBy) || self.meteredBy == oldSelf.meteredBy)",message="meteredBy is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="self.dataClass != 'internal' || !has(self.__loop__) || !has(self.__loop__.checks) || !self.__loop__.checks",message="an internal run runs no repository checks"
// +kubebuilder:validation:XValidation:rule="has(self.__loop__) == has(oldSelf.__loop__) && (!has(self.__loop__) || (has(self.__loop__.checks) == has(oldSelf.__loop__.checks) && (!has(self.__loop__.checks) || self.__loop__.checks == oldSelf.__loop__.checks) && has(self.__loop__.search) == has(oldSelf.__loop__.search) && (!has(self.__loop__.search) || self.__loop__.search == oldSelf.__loop__.search)))",message="loop is immutable and cannot be added or removed after creation"
// +kubebuilder:validation:XValidation:rule="self.dataClass == 'public' || !has(self.model) || !(self.model in ['kimi-frontier', 'mistral-standard', 'mistral-light', 'gemini-standard', 'gemini-light'])",message="an internal run never names a provider alias"
// +kubebuilder:validation:XValidation:rule="has(self.learning) == has(oldSelf.learning) && (!has(self.learning) || self.learning == oldSelf.learning)",message="learning is immutable and cannot be added, removed, or modified after creation"
// +kubebuilder:validation:XValidation:rule="!has(self.learning) || !has(self.learning.candidateBranch) || (self.principal == 'system:learning' && !has(self.roomRef))",message="learning.candidateBranch is only allowed for system:learning runs with no roomRef"
// +kubebuilder:validation:XValidation:rule="!has(self.learning) || !has(self.learning.artifactOutputOnly) || !self.learning.artifactOutputOnly || self.principal == 'system:learning'",message="learning.artifactOutputOnly is only allowed for system:learning runs"
type AgentRunSpec struct {
	// +kubebuilder:validation:Enum=implementer;reviewer;tester;triager
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="role is immutable"
	Role string `json:"role"`
	// +kubebuilder:validation:MaxLength=140
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="repository is immutable"
	Repository string `json:"repository"`
	// +kubebuilder:default=main
	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]+(?:(?:[_/-]+(?:\.[_/-]*)?|\.[_/-]*)[A-Za-z0-9]+)*$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="baseRef is immutable"
	// +optional
	BaseRef string `json:"baseRef,omitempty"`
	// +kubebuilder:validation:Pattern=`^agent/[a-z0-9][a-z0-9._/-]{0,100}$`
	// +optional
	Branch string       `json:"branch,omitempty"`
	Task   AgentRunTask `json:"task"`
	// +kubebuilder:validation:MaxLength=128
	// +kubebuilder:validation:Pattern=`^(human:[A-Za-z0-9@._-]+|system:[a-z0-9-]+)$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="principal is immutable"
	Principal string `json:"principal"`
	// A gateway alias: a C5 tier name, or a provider alias (v3 F15), which the gateway serves public
	// runs only. The run-controller calls it in model.mode gateway, on the run's data class's listener
	// with a token for this alias; in model.mode secret it ignores it (3a R7).
	// +kubebuilder:validation:Enum=agent-default;tier-light;tier-standard;tier-frontier;kimi-frontier;mistral-standard;mistral-light;gemini-standard;gemini-light
	// +kubebuilder:default=agent-default
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="model is immutable"
	// +optional
	Model string `json:"model,omitempty"`
	// Effort is the harness's reasoning effort (CP9); empty keeps its default, high.
	// +kubebuilder:validation:Enum=low;medium;high
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="effort is immutable"
	// +optional
	Effort string `json:"effort,omitempty"`
	// +kubebuilder:validation:Enum=public;internal
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="dataClass is immutable"
	DataClass string `json:"dataClass"`
	// +kubebuilder:default={}
	// +optional
	Budget AgentRunBudget `json:"budget,omitzero"`
	// +kubebuilder:validation:Enum=openhands;opencode
	// +kubebuilder:default=openhands
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="harness is immutable"
	Harness string `json:"harness,omitempty"`
	// +kubebuilder:validation:Enum=small;medium;large
	// +kubebuilder:default=small
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="size is immutable"
	Size string `json:"size,omitempty"`
	// +kubebuilder:default={}
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="egress is immutable"
	// +optional
	Egress AgentRunEgress `json:"egress,omitzero"`
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +optional
	RoomRef string `json:"roomRef,omitempty"`
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +optional
	QueueName string `json:"queueName,omitempty"`
	// +optional
	Suspendable bool `json:"suspendable,omitempty"`
	// +optional
	Loop AgentRunLoop `json:"loop,omitzero"`
	// MeteredBy gateway says the factory prices this run from the model gateway's per-run identity
	// (its runs.gatewayIdentity): only a run-controller in model.mode gateway may start it, since in
	// model.mode secret the run makes no ar_agent series and would be metered at $0. Set at creation.
	// +kubebuilder:validation:Enum=gateway
	// +optional
	MeteredBy string `json:"meteredBy,omitempty"`
	// Screenshots gives an implementer or tester run a loopback-only browser sidecar (v5 Q16). The
	// factory stamps it from the Repository's opt-in; the run-controller refuses it on any other
	// role. Set at creation.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="screenshots is immutable"
	// +optional
	Screenshots *AgentRunScreenshots `json:"screenshots,omitempty"`
	// PRDraft instructs the harness (AGENT_PR_DRAFT=1) to pass --draft when opening a pull
	// request for a draft-mode upkeep routine (UP14, P2-R3). Immutable once set.
	// +optional
	PRDraft bool `json:"prDraft,omitempty"`
	// Image replaces the OpenHands harness image, pinned by digest: the repository's runtime image
	// (developer review gap 2). The run-controller places it only under its runtime.allowedImages.
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9._/:-]*@sha256:[a-f0-9]{64}$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="image is immutable"
	// +optional
	Image string `json:"image,omitempty"`
	// Services are loopback-only service sidecars the run's tests reach on 127.0.0.1 (developer
	// review gap 3): postgres on 5432, redis on 6379. Set at creation.
	// +kubebuilder:validation:MaxItems=2
	// +listType=set
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="services is immutable"
	// +optional
	Services []AgentRunService `json:"services,omitempty"`
	// Learning pins CREATE-only learning provenance and isolated adaptation sandbox bounds (PR 7 Task 2).
	// +optional
	Learning *AgentRunLearning `json:"learning,omitempty"`
}

// AgentRunLearning carries CREATE-only learning provenance and adaptation sandbox confinement.
type AgentRunLearning struct {
	// JobID uniquely identifies an isolated learning adaptation or evaluation job.
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9._-]{1,63}$`
	// +optional
	JobID string `json:"jobId,omitempty"`
	// VariantSHA pins the exact immutable factory variant hash served to this run.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	VariantSHA string `json:"variantSha,omitempty"`
	// ManifestSHA pins the exact immutable recall snapshot hash served to this run.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	ManifestSHA string `json:"manifestSha,omitempty"`
	// Arm records the experiment arm (stable, canary, control) fixed at creation.
	// +kubebuilder:validation:Enum=stable;canary;control
	// +optional
	Arm string `json:"arm,omitempty"`
	// CandidateBranch confines a write-capable adaptation sandbox strictly to learning/candidates/<id>.
	// +kubebuilder:validation:MaxLength=128
	// +kubebuilder:validation:Pattern=`^learning/candidates/[a-z0-9][a-z0-9._-]{1,63}$`
	// +optional
	CandidateBranch string `json:"candidateBranch,omitempty"`
	// ArtifactOutputOnly confines an adaptation job to exporting bounded diff/result artifacts only.
	// +optional
	ArtifactOutputOnly bool `json:"artifactOutputOnly,omitempty"`
}

// AgentRunService is one loopback service sidecar.
// +kubebuilder:validation:Enum=postgres;redis
type AgentRunService string

// AgentRunScreenshots is a run's browser opt-in and its screenshot cap (v5 Q16).
type AgentRunScreenshots struct {
	// +optional
	Enabled bool `json:"enabled,omitempty"`
	// MaxScreenshots caps the screenshots the browser takes; empty: the gate's default, 10.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=25
	// +optional
	MaxScreenshots int32 `json:"maxScreenshots,omitempty"`
}

// AgentRunLoop is the run's loop policy, fixed at creation (v3: the loop policy's claim object).
type AgentRunLoop struct {
	// Checks runs the repository's checks in the sandbox (v3 feature 3): the harness gets
	// AGENT_CHECKS=1 and the pod's deadline as AGENT_RUN_SECONDS. A public run only.
	// +optional
	Checks bool `json:"checks,omitempty"`
	// Search offers the search tool (v3 feature 5) to an implementer only: the harness and the room
	// bridge both get AGENT_SEARCH=1, the bridge so it classes the harness's own search as plain.
	// +optional
	Search bool `json:"search,omitempty"`
	// StallSteps, Continuations and JudgeModel are the harness's loop policy (AGENT_LOOP): the
	// run-controller writes AGENT_LOOP when any is set.

	// StallSteps is the steps an implementer may take before its first commit (harness default 80).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=500
	// +optional
	StallSteps *int32 `json:"stallSteps,omitempty"`
	// Continuations is the messages sent to a run that finished unmet (harness default 2); a pointer,
	// so an explicit 0 survives.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=5
	// +optional
	Continuations *int32 `json:"continuations,omitempty"`
	// JudgeModel switches the completion judge on; empty: no judge. In the run-controller's model.mode
	// gateway it is the judge's alias, called with a token of its own; in model.mode secret the judge
	// calls the run's own model endpoint (JUDGE_BASE_URL and JUDGE_MODEL on the harness).
	// +kubebuilder:validation:Enum=agent-default;tier-light;tier-standard;tier-frontier;mistral-light;gemini-light
	// +optional
	JudgeModel string `json:"judgeModel,omitempty"`
}

// AgentRunTask is text or url. A reviewer's carries both, the factory's brief beside the pull request
// (harness roles HR4); every other role's exactly one, which AgentRunSpec's rule holds.
// +kubebuilder:validation:XValidation:rule="has(self.text) || has(self.url)",message="set task.text, task.url, or both for a reviewer"
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="task is immutable"
type AgentRunTask struct {
	// +kubebuilder:validation:MaxLength=16384
	// +optional
	Text string `json:"text,omitempty"`
	// +kubebuilder:validation:MaxLength=256
	// +kubebuilder:validation:Pattern=`^https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/(issues|pull)/[0-9]+$`
	// +optional
	URL string `json:"url,omitempty"`
}

// AgentRunBudget bounds the run. Without a gateway, only maxMinutes is enforced.
type AgentRunBudget struct {
	// +kubebuilder:default=2000000
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=5000000
	// +optional
	MaxTokens int64 `json:"maxTokens,omitempty"`
	// +kubebuilder:default=120
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=480
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="budget.maxMinutes is immutable"
	// +optional
	MaxMinutes int64 `json:"maxMinutes,omitempty"`
}

// AgentRunEgress adds package registries to the always-on github profile.
type AgentRunEgress struct {
	// +kubebuilder:default={}
	// +kubebuilder:validation:MaxItems=4
	// +listType=set
	// +optional
	Profiles []AgentRunEgressProfile `json:"profiles,omitempty"`
}

// AgentRunEgressProfile is one registry profile; github is not one, it is always on.
// +kubebuilder:validation:Enum=pypi;npm;golang;crates;maven;node
type AgentRunEgressProfile string

// AgentRunStatus is what runwatch and the factory read (C3), as the composition writes it.
type AgentRunStatus struct {
	// +kubebuilder:validation:Enum=Pending;Running;Suspended;Succeeded;Failed;BudgetExhausted;Revoked
	// +optional
	Phase          string `json:"phase,omitempty"`
	RunID          string `json:"runId,omitempty"`
	Branch         string `json:"branch,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
	StartedAt      string `json:"startedAt,omitempty"`
	FinishedAt     string `json:"finishedAt,omitempty"`
	Reason         string `json:"reason,omitempty"`
	PullRequest    string `json:"pullRequest,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
