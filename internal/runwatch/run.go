// SPDX-License-Identifier: Apache-2.0

// Package runwatch mirrors the AgentRuns that name a room (SP2 §1, S4): liveness
// for every request, and the run's lifecycle into the log.
package runwatch

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/Smana/maku/internal/envelope"
)

const (
	// RevokedAnnotation carries why a run was revoked; any value makes it not live.
	RevokedAnnotation = "agents.ogenki.io/revoked"
	// SafeOutputsAnnotation is the run's enforced output types (hardening H2, HR14), sorted and
	// comma-separated, written by the factory at CREATE: the broker serves output_<type> for each,
	// and nothing for a run without it.
	SafeOutputsAnnotation = "agents.ogenki.io/safe-outputs"
	// LabelAllowlistAnnotation is the labels the run may request with output_labels, a JSON array
	// (a label may hold a comma), written beside SafeOutputsAnnotation.
	LabelAllowlistAnnotation = "agents.ogenki.io/label-allowlist"
	// ForgeAPIAnnotation set to "deny" marks a run of a repository in hardening mode enforce (HR36): it
	// reads forge text through forge_read alone, and the run-controller gives it no api.github.com
	// egress. For any other run forge_read serves the checks alone (maku#804).
	ForgeAPIAnnotation = "agents.ogenki.io/forge-api"
	// ForgeAPIDeny is ForgeAPIAnnotation's one value.
	ForgeAPIDeny = "deny"
	// SkillsAnnotation is the commit a run's skills were pinned at, set by the factory at CREATE when
	// at least one skill was offered (skills for task runs): :8090 lists skill_list and skill_load to
	// that run alone.
	SkillsAnnotation = "agents.ogenki.io/skills"
	// HeadAnnotation is the pull request head a verifier run was given, its full 40-hex sha,
	// written by the factory at CREATE. room_verdict records it as the reviewed commit, so the
	// agent never types one.
	HeadAnnotation = "agents.ogenki.io/head"
	// ReviewChecksAnnotation is what a reviewer run was asked to check, the task's acceptance as
	// the factory quoted it, at most MaxReviewChecks bytes, written at CREATE. room_verdict carries
	// it on an approve with no summary, so the verdict's comment says what the approval covers.
	ReviewChecksAnnotation = "agents.ogenki.io/review-checks"
	// ScreenshotsAnnotation is a browser run's screenshot cap, 1 to MaxScreenshots, written by the
	// factory at CREATE beside spec.screenshots and by the run-controller on the run's pod (v5 Q16).
	// The broker takes uploads for such a run only, numbered 1 to the cap.
	ScreenshotsAnnotation = "agents.ogenki.io/screenshots"
	// MaxScreenshots is the hard ceiling of ScreenshotsAnnotation (phase A).
	MaxScreenshots = 25
	// MaxReviewChecks bounds ReviewChecksAnnotation.
	MaxReviewChecks = 2 << 10
	// VisionAnnotation set to "true" marks a screenshots run whose model accepts images (v5 Q16, C4): the
	// run-controller writes it on the run's pod, as it alone knows the vision list.
	VisionAnnotation = "agents.ogenki.io/vision"
	// OperatingModeAnnotation asks a suspendable run's Sandbox to be Suspended or Running
	// (v2 warm-sandboxes design §6). The room-broker writes it and the next two; the
	// composition reads them only when spec.suspendable is true.
	OperatingModeAnnotation = "agents.ogenki.io/operating-mode"
	// RemainingSecondsAnnotation is the running time the next pod gets as its deadline.
	RemainingSecondsAnnotation = "agents.ogenki.io/remaining-seconds"
	// ResumedAtAnnotation is when the broker last resumed the run, the start of its current
	// pod's running time. The composition ignores it.
	ResumedAtAnnotation = "agents.ogenki.io/resumed-at"
	// ReleaseTagAnnotation patched to "true" by maku-factory (on superseded/terminal Task) or
	// maku-broker (on Room seal) tells maku-run-controller to delete AgentRun.status.snapshotTag
	// in Substrate without either caller importing ateapi.
	ReleaseTagAnnotation = "agents.ogenki.io/release-tag"

	defaultMaxMinutes  = 120
	deadlineToleration = 30 * time.Second

	// RoomBusy is the end reason of a run the room never admitted (F15), the
	// same string as the bridge API's refusal.
	RoomBusy = "room_busy"
	// BusyScope prefixes the idempotency scope of a run's refusal,
	// broker:busy:<runId>, which the bridge API appends at its first room_busy.
	BusyScope = "broker:busy:"
)

// Run is the part of an AgentRun claim (C3) that SP2 relies on.
type Run struct {
	ID, Room, Role, Principal, Phase, Revoked, DataClass, Branch, Repository, TaskURL string
	StartedAt, FinishedAt                                                             time.Time
	MaxMinutes                                                                        int64
	EgressProfiles                                                                    []string
	Deleted                                                                           bool // the claim was deleted before a terminal phase (review M15)
	// Suspendable is spec.suspendable, fixed at creation; the suspend annotations
	// below are read whatever it says, and acted on only when it is true.
	Suspendable                     bool
	OperatingMode, RemainingSeconds string
	ResumedAt                       time.Time
	// ResourceVersion is the claim's, so a write decided on this read fails if the claim moved.
	ResourceVersion string
	// Unsandboxed is the run controller's Unsandboxed condition: its pod has no RuntimeClass
	// (3a R5). The controller writes it with the phase, so the Running step carries it; were
	// runwatch to see Running first, the idempotent step would omit it and only the state
	// frame would say so.
	Unsandboxed bool
	// Model is spec.model, the C5 logical model the run was given: the claim's, never the
	// sandbox's, so the room and rooms_run_info may name it. Empty when unset or outside
	// envelope.ValidModel.
	Model string
	// SafeOutputs and LabelAllowlist are SafeOutputsAnnotation and LabelAllowlistAnnotation, read:
	// empty on every run the factory does not enforce.
	SafeOutputs, LabelAllowlist []string
	// ForgeAPIDenied is ForgeAPIAnnotation set to ForgeAPIDeny: the run reads through forge_read.
	ForgeAPIDenied bool
	// SkillsCommit is SkillsAnnotation when it is a full 40-hex sha, else "": the run was offered skills.
	SkillsCommit string
	// Head is HeadAnnotation when it is a full 40-hex sha, else "" (an implementer, an adopted run).
	Head string
	// ReviewChecks is ReviewChecksAnnotation, "" past MaxReviewChecks bytes.
	ReviewChecks string
	// Screenshots is ScreenshotsAnnotation, 0 when absent or not a number from 1 to MaxScreenshots.
	Screenshots int
	// Substrate status fields written by maku-run-controller when running on Agent Substrate.
	ActorUID, Atespace, SandboxClass, SnapshotTag string
}

// ServesOutput reports whether the run requests typ through the broker's output tool.
func (r Run) ServesOutput(typ string) bool { return slices.Contains(r.SafeOutputs, typ) }

// Terminal reports whether an AgentRun phase is final.
func Terminal(phase string) bool {
	switch phase {
	case "Succeeded", "Failed", "BudgetExhausted", "Revoked":
		return true
	}
	return false
}

// Live is the broker's check on every bridge request (S4): not terminal, not revoked.
func (r Run) Live() bool { return !Terminal(r.Phase) && r.Revoked == "" }

// FromUnstructured reads exactly the C3 fields SP2 relies on. ok is false for a claim that is not
// one of k's runs: not named <prefix><C2 id>, or outside k's namespace.
func (k Kind) FromUnstructured(u *unstructured.Unstructured) (Run, bool) {
	id, ok := strings.CutPrefix(u.GetName(), k.NamePrefix)
	if !ok || !envelope.ValidID(id) || u.GetNamespace() != k.Namespace {
		return Run{}, false
	}
	str := func(path ...string) string { s, _, _ := unstructured.NestedString(u.Object, path...); return s }
	r := Run{ID: id, Room: str("spec", "roomRef"), Role: str("spec", "role"), Principal: str("spec", "principal"),
		Phase: str("status", "phase"), DataClass: str("spec", "dataClass"), Repository: str("spec", "repository"),
		Branch: str("status", "branch"), Revoked: u.GetAnnotations()[RevokedAnnotation], TaskURL: str("spec", "task", "url"),
		ActorUID: str("status", "actorUID"), Atespace: str("status", "atespace"),
		SandboxClass: str("status", "sandboxClass"), SnapshotTag: str("status", "snapshotTag")}
	if r.Phase == "" {
		r.Phase = "Pending"
	}
	if r.Branch == "" {
		r.Branch = str("spec", "branch")
	}
	r.StartedAt, _ = time.Parse(time.RFC3339, str("status", "startedAt"))
	r.FinishedAt, _ = time.Parse(time.RFC3339, str("status", "finishedAt"))
	if r.FinishedAt.IsZero() {
		r.FinishedAt = readyTransition(u)
	}
	r.MaxMinutes, _, _ = unstructured.NestedInt64(u.Object, "spec", "budget", "maxMinutes")
	if r.MaxMinutes == 0 {
		r.MaxMinutes = defaultMaxMinutes
	}
	r.EgressProfiles, _, _ = unstructured.NestedStringSlice(u.Object, "spec", "egress", "profiles")
	r.Suspendable, _, _ = unstructured.NestedBool(u.Object, "spec", "suspendable")
	ann := u.GetAnnotations()
	r.OperatingMode, r.RemainingSeconds = ann[OperatingModeAnnotation], ann[RemainingSecondsAnnotation]
	r.ResumedAt, _ = time.Parse(time.RFC3339, ann[ResumedAtAnnotation])
	r.ResourceVersion = u.GetResourceVersion()
	r.Unsandboxed = conditionTrue(u, "Unsandboxed")
	if m := str("spec", "model"); envelope.ValidModel(m) {
		r.Model = m
	}
	r.SafeOutputs, r.LabelAllowlist = readSafeOutputs(ann)
	r.ForgeAPIDenied = ann[ForgeAPIAnnotation] == ForgeAPIDeny
	if h := ann[HeadAnnotation]; fullSHA.MatchString(h) {
		r.Head = h
	}
	if c := ann[SkillsAnnotation]; fullSHA.MatchString(c) {
		r.SkillsCommit = c
	}
	if c := ann[ReviewChecksAnnotation]; len(c) <= MaxReviewChecks {
		r.ReviewChecks = c
	}
	if n, err := strconv.Atoi(ann[ScreenshotsAnnotation]); err == nil && n >= 1 && n <= MaxScreenshots {
		r.Screenshots = n
	}
	return r, true
}

// fullSHA is a commit's full 40-hex id.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// readSafeOutputs reads the two hardening annotations. An allowlist that is not a JSON array of
// strings reads as empty: output_labels then refuses every label, and the applier's T1 stays the
// authority either way.
func readSafeOutputs(ann map[string]string) (types, labels []string) {
	for _, t := range strings.Split(ann[SafeOutputsAnnotation], ",") {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if raw := ann[LabelAllowlistAnnotation]; raw != "" {
		if json.Unmarshal([]byte(raw), &labels) != nil {
			labels = nil
		}
	}
	return types, labels
}

// conditionTrue reports whether the claim's status carries condition typ with status True.
func conditionTrue(u *unstructured.Unstructured, typ string) bool {
	conds, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, c := range conds {
		if m, ok := c.(map[string]any); ok && m["type"] == typ {
			return m["status"] == "True"
		}
	}
	return false
}

// readyTransition is the Ready condition's lastTransitionTime: a stand-in for a
// missing finishedAt that, unlike the broker's clock, does not move with when the
// broker happens to observe the claim (after a restart, say). Ready only: a
// provider hiccup that flips Synced hours later would turn a lost pod into a deadline.
func readyTransition(u *unstructured.Unstructured) time.Time {
	conds, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, c := range conds {
		m, ok := c.(map[string]any)
		if !ok || m["type"] != "Ready" {
			continue
		}
		s, _ := m["lastTransitionTime"].(string)
		t, _ := time.Parse(time.RFC3339, s)
		return t
	}
	return time.Time{}
}

// EndReason says why a run ended (ruling P15). The AgentRun only ever says
// Failed/PodFailed; the room knows whether the agent itself ended its conversation.
// refused is that the broker answered the run's bridge room_busy (F15): a run that
// failed with no harness status mirrored never held the room, so it ended
// room_busy. A refused run cannot succeed, since its harness never starts: one
// that did was admitted later, and ends on what it did. loopEnd is the loop policy's end reason the
// bridge recorded (harness_end): it names a Failed run's end before the harness status does, since a
// stalled conversation is paused, not finished (loop policy harness R13). It counts on a Failed run
// only, which is what agent-run's exit 1 becomes. A recorded end outranks deadline and pod_lost on
// that run, so an agent can relabel only its own run. A Failed run never reports agent_finished
// even when the harness mirrored finished before the pod was lost or timed out: without a loop end,
// error, or stuck status it falls through to deadline or pod_lost. It is pure: a run with no end
// time (no finishedAt, no Ready transition) is never judged past its deadline.
func EndReason(r Run, harnessStatus, loopEnd string, refused bool) string {
	if r.Deleted {
		return "deleted"
	}
	switch r.Phase {
	case "BudgetExhausted":
		if r.Revoked == "" {
			return "budget-run"
		}
		return r.Revoked
	case "Revoked":
		return "revoked"
	}
	if refused && harnessStatus == "" && r.Phase == "Failed" {
		return RoomBusy
	}
	if r.Phase == "Failed" && envelope.LoopEnd(loopEnd) {
		return loopEnd
	}
	if r.Phase == "Succeeded" && loopEnd == envelope.EndNoChange {
		return loopEnd
	}
	switch harnessStatus {
	case "finished":
		if r.Phase == "Succeeded" {
			return "agent_finished"
		}
	case "error":
		return "agent_error"
	case "stuck":
		return "agent_stuck"
	}
	if !r.StartedAt.IsZero() && !r.FinishedAt.IsZero() &&
		r.FinishedAt.Sub(r.StartedAt) >= time.Duration(r.MaxMinutes)*time.Minute-deadlineToleration {
		return "deadline"
	}
	if r.Phase == "Succeeded" {
		return "agent_finished"
	}
	return "pod_lost"
}
