// SPDX-License-Identifier: Apache-2.0

package intent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
)

// LearningIntent is a closed learning control intent classified from a Slack thread reply.
// Natural-language phrasing never edits a lesson directly: write intents require explicit
// structured confirmation and map strictly to closed learning actions (PR 6 Task 12).
type LearningIntent string

// Closed learning intent vocabulary.
const (
	LearningExplain      LearningIntent = "learning_explain"
	LearningNotRelevant  LearningIntent = "learning_not_relevant"
	LearningStopLesson   LearningIntent = "learning_stop_lesson"
	LearningRollback     LearningIntent = "learning_rollback"
	LearningUnknown      LearningIntent = "unknown"
)

// AllLearningIntents lists the closed learning intent set.
var AllLearningIntents = []LearningIntent{
	LearningExplain,
	LearningNotRelevant,
	LearningStopLesson,
	LearningRollback,
	LearningUnknown,
}

// Valid reports whether i is in the closed learning intent vocabulary.
func (i LearningIntent) Valid() bool {
	for _, k := range AllLearningIntents {
		if i == k {
			return true
		}
	}
	return false
}

// RequiresConfirmation reports whether i mutates learning containment/variant state and therefore
// requires explicit structured confirmation before acting.
func (i LearningIntent) RequiresConfirmation() bool {
	switch i {
	case LearningNotRelevant, LearningStopLesson, LearningRollback:
		return true
	}
	return false
}

// LearningResult is one classified learning intent with bounded target ID (never free-form claim text).
type LearningResult struct {
	Intent     LearningIntent
	TargetID   string
	Confidence float64
}

type learningWire struct {
	Intent     *string  `json:"intent"`
	TargetID   *string  `json:"targetID"`
	Confidence *float64 `json:"confidence"`
}

// ParseLearning decodes a strict learning intent JSON response. Any unknown field (such as a raw
// edited lesson body), out-of-vocabulary intent, or low confidence returns LearningUnknown.
func ParseLearning(raw []byte, minConfidence float64) (LearningResult, Outcome) {
	invalid := LearningResult{Intent: LearningUnknown}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var w learningWire
	if err := dec.Decode(&w); err != nil {
		return invalid, OutcomeInvalidOutput
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return invalid, OutcomeInvalidOutput
	}
	if w.Intent == nil || w.TargetID == nil || w.Confidence == nil {
		return invalid, OutcomeInvalidOutput
	}
	c := *w.Confidence
	if math.IsNaN(c) || c < 0 || c > 1 {
		return invalid, OutcomeInvalidOutput
	}
	li := LearningIntent(*w.Intent)
	if !li.Valid() {
		return invalid, OutcomeInvalidOutput
	}
	if c < minConfidence {
		return LearningResult{Intent: LearningUnknown, Confidence: c}, OutcomeLowConfidence
	}
	target := *w.TargetID
	if len(target) > 128 {
		return invalid, OutcomeInvalidOutput
	}
	return LearningResult{Intent: li, TargetID: target, Confidence: c}, OutcomeOK
}
