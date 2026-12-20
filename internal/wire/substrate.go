// SPDX-License-Identifier: Apache-2.0

package wire

// Substrate harness control server contract (loopback :8084 inside the Actor,
// reached by maku-run-controller and external maku-bridge over atenet-router mTLS CONNECT).
const (
	// SubstrateControlPort is the loopback HTTP control port served by substrate_bootstrap.py.
	SubstrateControlPort = 8084
	// SubstrateSentinelHost is the Phase-1-only DNS sentinel that must fail closed (NXDOMAIN)
	// after maku-run-controller removes install hosts via UpdateActorEgressPolicy.
	SubstrateSentinelHost = "install-check.maku.invalid"
	// SubstrateTrustBundlePath is the mounted Substrate MITM + system root CA bundle inside Actors.
	SubstrateTrustBundlePath = "/run/ate/egress-trust-bundle/trust-bundle.pem"
	// MaxSubstrateStartBytes caps POST /maku/start request bodies.
	MaxSubstrateStartBytes = 512 << 10
)

// Harness lifecycle phases reported by GET /maku/status.
const (
	HarnessPhaseIdle        = "idle"
	HarnessPhaseBooting     = "booting"
	HarnessPhaseInstalling  = "installing"
	HarnessPhaseInstallDone = "install_done"
	HarnessPhaseRunning     = "running"
	HarnessPhaseFinished    = "finished"
	HarnessPhaseFailed      = "failed"
)

// BootstrapLoop carries the run's loop policy inside BootstrapRequest.
type BootstrapLoop struct {
	Checks        bool   `json:"checks,omitempty"`
	Search        bool   `json:"search,omitempty"`
	StallSteps    *int32 `json:"stallSteps,omitempty"`
	Continuations *int32 `json:"continuations,omitempty"`
	JudgeModel    string `json:"judgeModel,omitempty"`
}

// BootstrapRequest is the one-shot JSON body posted by maku-run-controller to
// POST /maku/start over atenet-router mTLS. It never carries real credentials:
// real GitHub, model gateway, room-tools, and cluster-tools credentials are
// injected outside the sandbox by atenet-egress.
type BootstrapRequest struct {
	RunID            string        `json:"runID"`
	Role             string        `json:"role"`
	Persona          string        `json:"persona,omitempty"`
	Repository       string        `json:"repository"`
	BaseRef          string        `json:"baseRef,omitempty"`
	Branch           string        `json:"branch,omitempty"`
	Model            string        `json:"model,omitempty"`
	LightModel       string        `json:"lightModel,omitempty"`
	JudgeModel       string        `json:"judgeModel,omitempty"`
	Effort           string        `json:"effort,omitempty"`
	DataClass        string        `json:"dataClass"`
	ConversationID   string        `json:"conversationID,omitempty"`
	RoomID           string        `json:"roomID,omitempty"`
	TaskID           string        `json:"taskID,omitempty"`
	TaskURL          string        `json:"taskURL,omitempty"`
	Task             string        `json:"task,omitempty"`
	Rules            string        `json:"rules,omitempty"`
	Harness          string        `json:"harness,omitempty"`
	GatewayURL       string        `json:"gatewayURL,omitempty"`
	LightGatewayURL  string        `json:"lightGatewayURL,omitempty"`
	JudgeGatewayURL  string        `json:"judgeGatewayURL,omitempty"`
	RoomToolsURL     string        `json:"roomToolsURL,omitempty"`
	ClusterToolsURL  string        `json:"clusterToolsURL,omitempty"`
	OTLPEndpoint     string        `json:"otlpEndpoint,omitempty"`
	Traceparent      string        `json:"traceparent,omitempty"`
	BrowserGateURL   string        `json:"browserGateURL,omitempty"`
	Services         []string      `json:"services,omitempty"`
	Loop             BootstrapLoop `json:"loop,omitzero"`
	SafeOutputs      []string      `json:"safeOutputs,omitempty"`
	LabelAllowlist   []string      `json:"labelAllowlist,omitempty"`
	ForgeRead        bool          `json:"forgeRead,omitempty"`
	Lessons          []string      `json:"lessons,omitempty"`
	SkillsCheckout   bool          `json:"skillsCheckout,omitempty"`
	PRDraft          bool          `json:"prDraft,omitempty"`
	Routine          string        `json:"routine,omitempty"`
	RoutinePromptSHA string        `json:"routinePromptSHA,omitempty"`
	MaxTokens        int64         `json:"maxTokens,omitempty"`
	MaxMicroUSD      int64         `json:"maxMicroUSD,omitempty"`
	MaxMinutes       int64         `json:"maxMinutes,omitempty"`
	Resumed          bool          `json:"resumed,omitempty"`
	WaitInstallClose bool          `json:"waitInstallClose,omitempty"`
}

// HarnessStatus is the JSON body returned by GET /maku/status on :8084.
type HarnessStatus struct {
	RunID             string `json:"runID,omitempty"`
	Phase             string `json:"phase"`
	ExitCode          int    `json:"exitCode,omitempty"`
	EndReason         string `json:"endReason,omitempty"`
	OpenCodeSessionID string `json:"opencodeSessionID,omitempty"`
	OpenCodePassword  string `json:"opencodePassword,omitempty"`
	OpenCodeTerminal  bool   `json:"opencodeTerminal,omitempty"`
}
