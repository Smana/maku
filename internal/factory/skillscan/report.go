// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// ErrFailed marks a report the factory cannot take as an answer: the scan failed (S1).
var ErrFailed = errors.New("skillscan: scan failed")

// ErrSkillsOmitted marks a report that left a skill directory unscanned: the input was too large
// for the scanner (FailInputTooLarge). It wraps ErrFailed.
var ErrSkillsOmitted = fmt.Errorf("%w: skills omitted", ErrFailed)

// severities in rising order; NONE is a summary's only.
var severities = []string{"NONE", "LOW", "MEDIUM", "HIGH", "CRITICAL"}

// Finding is one issue, its strings untrusted and clipped.
type Finding struct {
	Severity, Category, File, Title string
	Line                            int
}

// Report is what the factory reads of one scan.
type Report struct {
	Version    string
	Complete   bool
	Incomplete string // the first analysis status that is not complete, and its first limitation, clipped
	Max        string // the worst severity of the report, one of severities
	Findings   []Finding
	More       int // findings beyond MaxFindings
	// Skills are the directories the report covers, each skills[].path as skillPath reads it.
	Skills []string
	LLM    bool // a model stage ran; Decode refuses such a report (SQ1), so a decoded one is false
}

// completeness is an analysis_completeness object, at the top and per skill.
type completeness struct {
	IsComplete  bool     `json:"is_complete"`
	Status      string   `json:"status"`
	Limitations []string `json:"limitations"`
}

// wire is the subset of SkillSpector's --recursive JSON the factory reads (plan 4 preflight R1,
// R2, R13); every other field is ignored.
type wire struct {
	Multi         bool         `json:"multi_skill"`
	Execution     *bool        `json:"execution_successful"`
	RiskSeverity  string       `json:"risk_severity"`
	Completeness  completeness `json:"analysis_completeness"`
	Scanned       int          `json:"skills_scanned"`
	Omitted       int          `json:"skills_omitted"`
	OutputOmitted int          `json:"skills_output_omitted"`
	Skills        []wireSkill  `json:"skills"`
}

type wireSkill struct {
	Path         string `json:"path"`
	Execution    *bool  `json:"execution_successful"`
	RiskSeverity string `json:"risk_severity"`
	Risk         struct {
		MaxIssue string `json:"max_issue_severity"`
	} `json:"risk_assessment"`
	Completeness completeness `json:"analysis_completeness"`
	Metadata     struct {
		Version      string `json:"skillspector_version"`
		LLMRequested *bool  `json:"llm_requested"`
	} `json:"metadata"`
	Issues []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Pattern  string `json:"pattern"`
		Severity string `json:"severity"`
		Location struct {
			File      string `json:"file"`
			StartLine int    `json:"start_line"`
		} `json:"location"`
	} `json:"issues"`
}

// Decode reads b, SkillSpector's --recursive JSON report, within MaxReport. Every refusal wraps
// ErrFailed and names no byte of b: another shape, a skill that failed or was left out, a model
// stage requested, a severity outside the enum. Max is the worst of every skill's summary, every
// issue and a score band of HIGH or above, so a report whose parts disagree never reads clean.
func Decode(b []byte) (Report, error) {
	if len(b) > MaxReport {
		return Report{}, fmt.Errorf("%w: report over %d bytes", ErrFailed, MaxReport)
	}
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		return Report{}, fmt.Errorf("%w: report does not decode", ErrFailed)
	}
	switch {
	case !w.Multi:
		return Report{}, fmt.Errorf("%w: not a recursive report", ErrFailed)
	case w.Execution == nil || !*w.Execution:
		return Report{}, fmt.Errorf("%w: execution_successful is not true", ErrFailed)
	case w.Omitted > 0:
		return Report{}, ErrSkillsOmitted
	case w.OutputOmitted > 0:
		return Report{}, fmt.Errorf("%w: skills left out of the output", ErrFailed)
	case len(w.Skills) == 0 || w.Scanned != len(w.Skills):
		return Report{}, fmt.Errorf("%w: skills scanned and listed differ", ErrFailed)
	}
	r := Report{Version: clip(w.Skills[0].Metadata.Version, 32), Complete: true, Max: "NONE"}
	worse := func(s string, band bool) error {
		i := slices.Index(severities, s)
		if i < 0 {
			return fmt.Errorf("%w: unknown severity", ErrFailed)
		}
		// a score band is LOW even at score 0: only HIGH and above say more than the issues do
		if (!band || i >= slices.Index(severities, "HIGH")) && i > slices.Index(severities, r.Max) {
			r.Max = s
		}
		return nil
	}
	incomplete := func(c completeness) {
		if c.IsComplete {
			return
		}
		if r.Complete {
			r.Incomplete = c.Status
			if len(c.Limitations) > 0 {
				r.Incomplete += ": " + c.Limitations[0]
			}
			r.Incomplete = clip(r.Incomplete, 120)
		}
		r.Complete = false
	}
	if err := worse(w.RiskSeverity, true); err != nil {
		return Report{}, err
	}
	incomplete(w.Completeness)
	var all []Finding
	for _, s := range w.Skills {
		if s.Execution == nil || !*s.Execution {
			return Report{}, fmt.Errorf("%w: a skill's execution_successful is not true", ErrFailed)
		}
		if s.Metadata.LLMRequested == nil || *s.Metadata.LLMRequested {
			return Report{}, fmt.Errorf("%w: llm_requested is not false", ErrFailed)
		}
		if err := worse(s.RiskSeverity, true); err != nil {
			return Report{}, err
		}
		if err := worse(cmp.Or(s.Risk.MaxIssue, "NONE"), false); err != nil {
			return Report{}, err
		}
		incomplete(s.Completeness)
		r.Skills = append(r.Skills, skillPath(s.Path))
		for _, is := range s.Issues {
			if err := worse(is.Severity, false); err != nil {
				return Report{}, err
			}
			file := is.Location.File
			if s.Path != "" {
				file = s.Path + "/" + file
			}
			all = append(all, Finding{Severity: is.Severity, Category: clip(cmp.Or(is.Category, is.ID), 64),
				File: clip(file, 200), Line: max(is.Location.StartLine, 0), Title: clip(is.Pattern, 200)})
		}
	}
	slices.SortStableFunc(all, func(a, b Finding) int {
		return slices.Index(severities, b.Severity) - slices.Index(severities, a.Severity)
	})
	if n := len(all); n > MaxFindings {
		r.More, all = n-MaxFindings, all[:MaxFindings]
	}
	r.Findings = all
	return r, nil
}

// scanRoot is where the Job's wrapper copies the input: /skills/<skill> becomes /tmp/in/<skill>.
const scanRoot = "/tmp/in/"

// skillPath is a report's skills[].path as an input directory names it: relative to the wrapper's
// copy, cleaned.
func skillPath(p string) string {
	return strings.TrimPrefix(path.Clean(strings.TrimPrefix(p, scanRoot)), "./")
}

// Covers is whether r lists every skill directory of files (an Input's, keyed <skill>/<path>): a
// report that leaves one out gave no verdict on it, whatever it says of the others.
func (r Report) Covers(files map[string][]byte) bool {
	for p := range files {
		dir, _, _ := strings.Cut(p, "/")
		if !slices.Contains(r.Skills, dir) {
			return false
		}
	}
	return true
}

// Outcome is r's verdict: high for HIGH or CRITICAL, findings for LOW or MEDIUM, clean for NONE;
// any other Max (a Report that Decode did not build) fails closed.
func (r Report) Outcome() Outcome {
	switch r.Max {
	case "HIGH", "CRITICAL":
		return OutcomeHigh
	case "LOW", "MEDIUM":
		return OutcomeFindings
	case "NONE":
		return OutcomeClean
	}
	return OutcomeFailed
}

// clip cuts s to n bytes on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
