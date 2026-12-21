// SPDX-License-Identifier: Apache-2.0

// Package wire holds the frames of Appendix B: the types both ends of a
// connection share, so the bridge and the broker cannot drift apart.
package wire

import (
	"encoding/json"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

// Stream separates the two idempotency scopes of a run: its harness events
// (agent:<runId>) and the status transitions the bridge synthesises (agent:<runId>:status).
type Stream string

// The two streams of a run.
const (
	StreamEvents Stream = "events"
	StreamStatus Stream = "status"
)

// ApprovalPolicy is the room's approval profile, handed to the bridge at hello
// (phase 5; empty until then).
type ApprovalPolicy struct {
	Profile   string            `json:"profile"`
	Overrides map[string]string `json:"overrides,omitempty"`
	TTL       string            `json:"ttl,omitempty"`
}

// Resume answers the bridge's hello: where the log already is.
type Resume struct {
	RoomID          string         `json:"roomId"`
	AfterHarnessSeq int64          `json:"afterHarnessSeq"`
	AfterStatusSeq  int64          `json:"afterStatusSeq"`
	Approvals       ApprovalPolicy `json:"approvals"`
}

// Item is one event a bridge pushes. Seq is its idempotency key within Stream.
type Item struct {
	Stream  Stream          `json:"stream"`
	Seq     int64           `json:"seq"`
	Type    envelope.Type   `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// Batch is the body of POST /v1/bridge/events.
type Batch struct {
	Items []Item `json:"items"`
}

// BatchAck is the highest seq of each stream the log now holds from the batch.
type BatchAck struct {
	AfterHarnessSeq int64 `json:"afterHarnessSeq"`
	AfterStatusSeq  int64 `json:"afterStatusSeq"`
}

// Error is the body of every refusal on :8443. Reason is one of the Reason
// constants: stable strings a client may branch on, unlike the status text.
type Error struct {
	Reason string `json:"error"`
}

// The refusal reasons of :8443. A bridge never drops its buffer on a 409: both
// room_busy and lease_lost mean another run holds the room (Ruling Y), and the
// bridge says hello again later.
const (
	ReasonUnauthenticated = "unauthenticated"     // 401: no valid token for this API
	ReasonNotPermitted    = "not_permitted"       // 403: a valid token outside the allowlist
	ReasonRunNotLive      = "run_not_live"        // 403: the run ended, was revoked, or is not watched
	ReasonRunHasNoRoom    = "run_has_no_room"     // 403: the run names no room
	ReasonRoomBusy        = "room_busy"           // 409 on hello: another live run holds the room
	ReasonLeaseLost       = "lease_lost"          // 409 on events: another run took the room's bridge lease
	ReasonSealed          = "sealed"              // 410: the room's log is sealed
	ReasonBadBatch        = "bad_batch"           // 400: the body is not a batch
	ReasonBatchTooLarge   = "batch_too_large"     // 413: over the byte or item cap; split it
	ReasonBadItem         = "bad_item"            // 400: an item a bridge may not push (review M5), or keys spelled two ways
	ReasonBadPayload      = "bad_payload"         // 400: a payload that is not a JSON object
	ReasonBadRoom         = "bad_room"            // 400: not a C2 room id
	ReasonBadMessage      = "bad_message"         // 400: not a task_state message, or not a message to queue
	ReasonBadStream       = "bad_stream"          // 400: a queue stream that is not [a-z]{1,16}
	ReasonBadConsume      = "bad_consume"         // 400: a consume without a C2 run id, or over 100 refs
	ReasonNoQueue         = "no_queue"            // 501: this broker serves no queue routes
	ReasonBadApproval     = "bad_approval"        // 400: not an approval request: no eventId or callId, or an unknown class
	ReasonBadAction       = "bad_action"          // 400: an approval's action that is not a JSON object, or over the cap
	ReasonNoRoom          = "no_room"             // 404 (system API) or 503 (hello, before the Room's first reconcile)
	ReasonRateLimited     = "rate_limited"        // 429: over the principal's request rate or requests in flight; retry after Retry-After
	ReasonLogUnavailable  = "log_unavailable"     // 503: the log could not be read or written; retry
	ReasonTimedOut        = "timed_out"           // 503: the request's deadline passed before it was written; retry
	ReasonStreamingFailed = "streaming_refused"   // 500: the connection cannot stream
	ReasonBadSlackUser    = "bad_slack_user"      // 400: a Slack link read without a T… team and a U…/W… user
	ReasonBadChatUser     = "bad_chat_user"       // 400: a chat link read with no valid provider, workspace and user
	ReasonNotLinked       = "not_linked"          // 404: the Slack user has no self-serve link, or the sub no GitHub link
	ReasonBadSub          = "bad_sub"             // 400: a GitHub link read without a sub of 1 to 128 bytes
	ReasonBadGrant        = "bad_grant"           // 400: a grant lookup or move that is not one: a bad id, repository, class, hash or version
	ReasonNoGrant         = "no_grant"            // 404: no approval grant has that id
	ReasonGrantState      = "grant_state"         // 409: the grant's status or version does not allow the move
	ReasonBadBundle       = "bad_bundle"          // 400: a bundle read without a 64-hex digest and a C2 run id
	ReasonNoBundle        = "no_bundle"           // 404: the room holds no bundle for that run and digest
	ReasonNoApproval      = "no_approval"         // 404: no approval has that id
	ReasonBindingConflict = "binding_conflict"    // 409: the output's approval already binds another digest or branch
	ReasonBadDrill        = "bad_drill"           // 400: a drill report or read that is not one: a bad id, version, hash, time or report
	ReasonDrillExists     = "drill_exists"        // 409: a report for that drill id is already stored
	ReasonNoDrill         = "no_drill"            // 404: no drill passed for that version and configuration hash
	ReasonBadHandoffStart = "bad_handoff_start"   // 400: a handoff start read without an owner/name repository and a positive issue
	ReasonBadCapability   = "bad_capability"      // 400: malformed capability ledger request or finding bytes
	ReasonNoCapability    = "no_capability"       // 404: no capability grant has that id
	ReasonCapabilityState = "capability_conflict" // 409: capability digest, replay, budget, or state conflict
	ReasonNoHandoffStart  = "no_handoff_start"    // 404: the broker filed no web start for that issue

	// The screenshot upload's refusals (harness screenshots phase B).
	ReasonScreenshotsOff     = "screenshots_off"     // 403: the run carries no screenshots annotation
	ReasonBadScreenshot      = "bad_screenshot"      // 400: no n from 1 to the run's cap, or a bad vision or run
	ReasonNotAnImage         = "not_an_image"        // 422: not a whole PNG or JPEG
	ReasonDimensions         = "dimensions"          // 422: wider or taller than 1920x1080, or empty
	ReasonScreenshotTooLarge = "too_large"           // 413: a body over 1 MiB; 422: still over once re-encoded
	ReasonScreenshotQuota    = "screenshot_quota"    // 429: the run or room holds all the screenshots it may
	ReasonScreenshotConflict = "screenshot_conflict" // 409: another image is stored under that run and n
	ReasonNoScreenshots      = "no_screenshots"      // 501: this broker stores no screenshots

	// Repository lessons (teach-first learning slice 1).
	ReasonLearningDisabled = "learning_disabled" // 404: learning is off on this broker
	ReasonLessonRefused    = "lesson_refused"    // 422: lesson text or repository limit refused
	ReasonNoLesson         = "no_lesson"         // 404: no lesson with that repository and number
)

// SSE event names, broker → bridge.
const (
	EventDeliver   = "deliver"
	EventDecision  = "decision"
	EventInterrupt = "interrupt"
)

// Deliver hands a queued human message to the run (phase 4).
type Deliver struct {
	Ref  int64  `json:"ref"`
	Text string `json:"text"`
}

// Decision answers an approval the harness is waiting on (phase 5). Ref is the
// approval_decided event's seq, which the bridge acknowledges as decision_applied.
type Decision struct {
	ApprovalID string `json:"approvalId"`
	Allow      bool   `json:"allow"`
	Reason     string `json:"reason,omitempty"`
	Ref        int64  `json:"ref"`
}

// ApprovalRequest is the body of POST /v1/bridge/approvals: a pending action
// whose class the room's policy sends to its approvers (phase 5). EventID, the
// harness event's id, keys the request's idempotency: a model provider may
// reuse a tool call id (review I2).
type ApprovalRequest struct {
	EventID string          `json:"eventId"`
	CallID  string          `json:"callId"`
	Class   string          `json:"class"`
	Action  json.RawMessage `json:"action"`
}

// ApprovalAck answers an ApprovalRequest: the approval's id, which a later
// decision names, and when the broker expires it.
type ApprovalAck struct {
	ApprovalID string    `json:"approvalId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// Interrupt stops the run's current turn (phase 4).
type Interrupt struct {
	Ref int64 `json:"ref"`
}
