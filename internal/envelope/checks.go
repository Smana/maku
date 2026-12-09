// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Bounds for ChecksResult and ChecksStep.
const (
	ChecksMaxSteps         = 32
	ChecksMaxTailLines     = 60
	ChecksMaxTailChars     = 8000
	ChecksMaxReasonChars   = 200
	ChecksMaxListItems     = 64
	ChecksMaxListItemBytes = 256
	ChecksMaxCIBytes       = 256
)

var (
	checksStepNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	checksSHA40RE    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	checksSkippedSet = []string{"deadline", "no result", "unreadable result"}
	checksResultSet  = []string{"pass", "fail", "timeout", "skip"}
)

// ChecksResult is the structured outcome of a harness sandbox check run on an implementer's head.
type ChecksResult struct {
	Head              string       `json:"head"`
	Tree              string       `json:"tree,omitempty"`
	Declaration       string       `json:"declaration,omitempty"`
	Round             int          `json:"round"`
	Seconds           float64      `json:"seconds"`
	Skipped           string       `json:"skipped,omitempty"`
	Steps             []ChecksStep `json:"steps,omitempty"`
	DefinitionTouched []string     `json:"definitionTouched,omitempty"`
	ChangedByChecks   []string     `json:"changedByChecks,omitempty"`
	MissingTools      []string     `json:"missingTools,omitempty"`
}

// ChecksStep is one declared step's outcome inside ChecksResult.
type ChecksStep struct {
	Name    string   `json:"name"`
	CI      string   `json:"ci"`
	Result  string   `json:"result"`
	Seconds float64  `json:"seconds"`
	Reason  string   `json:"reason,omitempty"`
	Tail    []string `json:"tail,omitempty"`
}

// Validate checks all structural bounds and invariants on a ChecksResult.
func (r ChecksResult) Validate() error {
	if !checksSHA40RE.MatchString(r.Head) {
		return errors.New("checksResult: head must be a 40-hex commit sha")
	}
	if r.Round != 1 && r.Round != 2 {
		return fmt.Errorf("checksResult: round must be 1 or 2, got %d", r.Round)
	}
	if math.IsNaN(r.Seconds) || math.IsInf(r.Seconds, 0) || r.Seconds < 0 {
		return errors.New("checksResult: seconds must be a finite non-negative number")
	}
	if err := validateChecksList("definitionTouched", r.DefinitionTouched); err != nil {
		return err
	}
	if err := validateChecksList("changedByChecks", r.ChangedByChecks); err != nil {
		return err
	}
	if err := validateChecksList("missingTools", r.MissingTools); err != nil {
		return err
	}
	if r.Skipped != "" {
		if !slices.Contains(checksSkippedSet, r.Skipped) {
			return fmt.Errorf("checksResult: unknown skipped reason %q", r.Skipped)
		}
		if len(r.Steps) != 0 {
			return errors.New("checksResult: skipped run must have no steps")
		}
		if r.Tree != "" && !checksSHA40RE.MatchString(r.Tree) {
			return errors.New("checksResult: tree must be empty or a 40-hex sha")
		}
		if r.Declaration != "" && !checksSHA40RE.MatchString(r.Declaration) {
			return errors.New("checksResult: declaration must be empty or a 40-hex sha")
		}
		return nil
	}
	if !checksSHA40RE.MatchString(r.Tree) {
		return errors.New("checksResult: tree must be a 40-hex sha")
	}
	if !checksSHA40RE.MatchString(r.Declaration) {
		return errors.New("checksResult: declaration must be a 40-hex sha")
	}
	if len(r.Steps) > ChecksMaxSteps {
		return fmt.Errorf("checksResult: at most %d steps, got %d", ChecksMaxSteps, len(r.Steps))
	}
	seen := make(map[string]struct{}, len(r.Steps))
	totalTailChars := 0
	for i, s := range r.Steps {
		if !checksStepNameRE.MatchString(s.Name) {
			return fmt.Errorf("checksResult: steps[%d] invalid name %q", i, s.Name)
		}
		if _, dup := seen[s.Name]; dup {
			return fmt.Errorf("checksResult: duplicate step name %q", s.Name)
		}
		seen[s.Name] = struct{}{}
		if strings.TrimSpace(s.CI) == "" || len(s.CI) > ChecksMaxCIBytes || !utf8.ValidString(s.CI) || strings.ContainsFunc(s.CI, Control) {
			return fmt.Errorf("checksResult: steps[%d] invalid ci", i)
		}
		if !slices.Contains(checksResultSet, s.Result) {
			return fmt.Errorf("checksResult: steps[%d] invalid result %q", i, s.Result)
		}
		if math.IsNaN(s.Seconds) || math.IsInf(s.Seconds, 0) || s.Seconds < 0 {
			return fmt.Errorf("checksResult: steps[%d] seconds must be finite and non-negative", i)
		}
		if !utf8.ValidString(s.Reason) || utf8.RuneCountInString(s.Reason) > ChecksMaxReasonChars {
			return fmt.Errorf("checksResult: steps[%d] reason exceeds %d chars or is invalid UTF-8", i, ChecksMaxReasonChars)
		}
		if len(s.Tail) > 0 && s.Result != "fail" && s.Result != "timeout" {
			return fmt.Errorf("checksResult: steps[%d] tail is only allowed on fail or timeout", i)
		}
		if len(s.Tail) > ChecksMaxTailLines {
			return fmt.Errorf("checksResult: steps[%d] tail exceeds %d lines", i, ChecksMaxTailLines)
		}
		for _, line := range s.Tail {
			if !utf8.ValidString(line) {
				return fmt.Errorf("checksResult: steps[%d] tail contains invalid UTF-8", i)
			}
			totalTailChars += utf8.RuneCountInString(line)
			if totalTailChars > ChecksMaxTailChars {
				return fmt.Errorf("checksResult: total tail exceeds %d chars", ChecksMaxTailChars)
			}
		}
	}
	return nil
}

func validateChecksList(field string, items []string) error {
	if len(items) > ChecksMaxListItems {
		return fmt.Errorf("checksResult: %s exceeds %d items", field, ChecksMaxListItems)
	}
	for i, v := range items {
		if strings.TrimSpace(v) == "" || len(v) > ChecksMaxListItemBytes || !utf8.ValidString(v) || strings.ContainsFunc(v, Control) {
			return fmt.Errorf("checksResult: %s[%d] invalid entry", field, i)
		}
	}
	return nil
}
