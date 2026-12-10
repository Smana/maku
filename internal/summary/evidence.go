// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/envelope"
)

// maxEvidenceChecks bounds how many checks_result messages the fold keeps per room.
const maxEvidenceChecks = 64

// StaleHeadMoved is the Evidence.Stale cause when the pull request head moved after the
// implementer's checks_result, matching reconciler's sandboxChecksFor.
const StaleHeadMoved = "the pull request head moved after the implementer's checks"

// Evidence is the summary/v1 status.evidence fold: sandbox check results for the pull request's
// head, per-run screenshot counts for the newest implementer chain, and the factory's Evidence PR
// comment URL when posted.
type Evidence struct {
	Head    string          `json:"head,omitempty"`
	Checks  *EvidenceChecks `json:"checks,omitempty"`
	Stale   string          `json:"stale,omitempty"`
	Shots   []EvidenceShot  `json:"shots,omitempty"`
	Comment string          `json:"comment,omitempty"`
}

// EvidenceChecks is the folded sandbox checks_result for Evidence.Head. Tails are never carried
// in summary/v1: they stay in the room log.
type EvidenceChecks struct {
	Round   int                 `json:"round"`
	Seconds float64             `json:"seconds"`
	Skipped string              `json:"skipped,omitempty"`
	Steps   []EvidenceCheckStep `json:"steps,omitempty"`
}

// EvidenceCheckStep is one declared step's outcome inside EvidenceChecks.
type EvidenceCheckStep struct {
	Name    string  `json:"name"`
	Result  string  `json:"result"`
	Seconds float64 `json:"seconds"`
	CI      string  `json:"ci"`
	Reason  string  `json:"reason,omitempty"`
}

// EvidenceShot is one run's screenshot count in the evidence fold.
type EvidenceShot struct {
	Run   string `json:"run"`
	Count int    `json:"count"`
}

// ShortHead returns at most the first 7 hex characters of a commit SHA.
func ShortHead(head string) string {
	if len(head) > 7 {
		return head[:7]
	}
	return head
}

// ChecksLine formats Evidence's check summary in one closed-vocabulary phrase for CLI and Slack
// (e.g. "checks 9 pass, 2 skip on a1b2c3d"), or "" when no check outcome or staleness applies.
func (e *Evidence) ChecksLine() string {
	if e == nil {
		return ""
	}
	suffix := ""
	if h := ShortHead(e.Head); h != "" {
		suffix = " on " + h
	}
	if e.Checks != nil {
		if e.Checks.Skipped != "" {
			return "checks skipped (" + e.Checks.Skipped + ")" + suffix
		}
		var pass, fail, timeout, skip int
		for _, s := range e.Checks.Steps {
			switch s.Result {
			case "pass":
				pass++
			case "fail":
				fail++
			case "timeout":
				timeout++
			case "skip":
				skip++
			}
		}
		var parts []string
		if pass > 0 {
			parts = append(parts, fmt.Sprintf("%d pass", pass))
		}
		if fail > 0 {
			parts = append(parts, fmt.Sprintf("%d fail", fail))
		}
		if timeout > 0 {
			parts = append(parts, fmt.Sprintf("%d timeout", timeout))
		}
		if skip > 0 {
			parts = append(parts, fmt.Sprintf("%d skip", skip))
		}
		if len(parts) == 0 {
			return "checks 0 steps" + suffix
		}
		return "checks " + strings.Join(parts, ", ") + suffix
	}
	if e.Stale != "" {
		return "checks stale" + suffix
	}
	return ""
}

type checkRecord struct {
	run    string
	result envelope.ChecksResult
}

type evidenceState struct {
	checks    []checkRecord
	shots     map[string]int
	shotOrder []string
}

func (e evidenceState) clone() evidenceState {
	return evidenceState{
		checks:    slices.Clone(e.checks),
		shots:     maps.Clone(e.shots),
		shotOrder: slices.Clone(e.shotOrder),
	}
}

func foldEvidence(st *State, ev envelope.Event) {
	switch ev.Type {
	case envelope.Message:
		if ev.Origin != envelope.OriginClient || ev.Actor.Kind != envelope.ActorAgent ||
			ev.RunID == "" || ev.Actor.ID != "agent:"+ev.RunID {
			return
		}
		var m envelope.MessagePayload
		if json.Unmarshal(ev.Payload, &m) != nil || m.Kind != envelope.KindChecksResult || m.ChecksResult == nil {
			return
		}
		if m.ChecksResult.Validate() != nil {
			return
		}
		st.evidence.checks = append(st.evidence.checks, checkRecord{
			run:    ev.RunID,
			result: *m.ChecksResult,
		})
		if len(st.evidence.checks) > maxEvidenceChecks {
			st.evidence.checks = st.evidence.checks[len(st.evidence.checks)-maxEvidenceChecks:]
		}
	case envelope.Screenshot:
		run := ev.RunID
		if run == "" {
			var p envelope.ScreenshotPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				run = p.Run
			}
		}
		if run == "" {
			return
		}
		if st.evidence.shots == nil {
			st.evidence.shots = map[string]int{}
		}
		if st.evidence.shots[run] == 0 {
			st.evidence.shotOrder = append(st.evidence.shotOrder, run)
		}
		st.evidence.shots[run]++
	}
}

func evidenceView(st State) *Evidence {
	var chainSet map[string]bool
	var chainOrder []string
	if st.Facts != nil && len(st.Facts.Runs) > 0 {
		runs := st.Facts.Runs
		i := len(runs) - 1
		for i >= 0 && runs[i].Role != "implementer" {
			i--
		}
		if i >= 0 {
			start := i
			for start > 0 && runs[start].Trigger == "resume" {
				start--
			}
			chainSet = make(map[string]bool, i-start+1)
			chainOrder = make([]string, 0, i-start+1)
			for k := start; k <= i; k++ {
				if id := runs[k].ID; id != "" && !chainSet[id] {
					chainSet[id] = true
					chainOrder = append(chainOrder, id)
				}
			}
		}
	}

	var prHead, comment string
	if st.Facts != nil && st.Facts.PR != nil {
		prHead = st.Facts.PR.Head
		comment = st.Facts.PR.EvidenceComment
	}

	var ev Evidence
	ev.Comment = comment

	// Match the newest checks_result of the newest implementer chain (or any agent run when the
	// log carries no implementer chain yet).
	var matched *envelope.ChecksResult
	sawOtherHead := false
	for j := len(st.evidence.checks) - 1; j >= 0; j-- {
		rec := st.evidence.checks[j]
		if len(chainSet) > 0 && !chainSet[rec.run] {
			continue
		}
		if prHead != "" {
			if rec.result.Head == prHead {
				cp := rec.result
				matched = &cp
				break
			}
			sawOtherHead = true
			continue
		}
		cp := rec.result
		matched = &cp
		break
	}

	if matched != nil {
		ev.Head = matched.Head
		ev.Checks = toEvidenceChecks(matched)
	} else if prHead != "" {
		ev.Head = prHead
		if sawOtherHead {
			ev.Stale = StaleHeadMoved
		}
	}

	if len(chainOrder) > 0 {
		for _, run := range chainOrder {
			if n := st.evidence.shots[run]; n > 0 {
				ev.Shots = append(ev.Shots, EvidenceShot{Run: run, Count: n})
			}
		}
	} else {
		for _, run := range st.evidence.shotOrder {
			if n := st.evidence.shots[run]; n > 0 {
				ev.Shots = append(ev.Shots, EvidenceShot{Run: run, Count: n})
			}
		}
	}

	if ev.Checks == nil && ev.Stale == "" && len(ev.Shots) == 0 && ev.Comment == "" {
		return nil
	}
	return &ev
}

func toEvidenceChecks(r *envelope.ChecksResult) *EvidenceChecks {
	ec := &EvidenceChecks{
		Round:   r.Round,
		Seconds: r.Seconds,
		Skipped: r.Skipped,
	}
	if len(r.Steps) > 0 {
		ec.Steps = make([]EvidenceCheckStep, len(r.Steps))
		for i, s := range r.Steps {
			ec.Steps[i] = EvidenceCheckStep{
				Name:    s.Name,
				Result:  s.Result,
				Seconds: s.Seconds,
				CI:      s.CI,
				Reason:  s.Reason,
			}
		}
	}
	return ec
}
