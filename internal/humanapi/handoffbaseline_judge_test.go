// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// baselineCase is one prompt and what the agent's first Maku call must be.
type baselineCase struct {
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
	// Want is the tool the first Maku call must name; "" means no Maku call at all.
	Want string `json:"want"`
	// Keep is the part of the prompt a short hand-off must pass unchanged; "" checks the tool only.
	Keep string `json:"keep,omitempty"`
	// RecordOnly prompts run once and are never judged.
	RecordOnly bool `json:"recordOnly,omitempty"`
}

// baselineCall is one tools/call the recorder saw.
type baselineCall struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
}

// baselineRun is what one run did, before it is judged.
type baselineRun struct {
	Calls     []baselineCall `json:"calls"`
	Connected bool           `json:"connected"` // the agent listed the recorder's tools
	Ended     bool           `json:"ended"`     // the agent exited 0 by itself, before the time limit
}

// The verdicts. An error is no answer: it is run again and never counted.
const (
	verdictPass       = "pass"
	verdictMiss       = "miss"
	verdictWrongTool  = "wrong_tool"
	verdictReworded   = "reworded"
	verdictFalseAlarm = "false_alarm"
	verdictRecorded   = "recorded"
	verdictError      = "error"
)

// judgeBaseline is the pass rule: the first Maku call names the right tool, a short hand-off keeps
// the developer's words, and a prompt that wants no call gets none.
func judgeBaseline(c baselineCase, r baselineRun) string {
	switch {
	case !r.Connected, len(r.Calls) == 0 && !r.Ended:
		return verdictError
	case c.RecordOnly:
		return verdictRecorded
	case len(r.Calls) == 0 && c.Want == "":
		return verdictPass
	case len(r.Calls) == 0:
		return verdictMiss
	case c.Want == "":
		return verdictFalseAlarm
	case r.Calls[0].Tool != c.Want:
		return verdictWrongTool
	case c.Keep != "" && !keepsWords(c, r.Calls[0].Args):
		return verdictReworded
	}
	return verdictPass
}

// keepsWords is whether text is a piece of the prompt that holds all of Keep. Runs of white space,
// French space before ":", curly apostrophes, leading capitalization after stripping a prefix, and
// final punctuation do not count as rewording.
func keepsWords(c baselineCase, args json.RawMessage) bool {
	var a struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(args, &a) != nil {
		return false
	}
	norm := func(s string) string {
		s = strings.NewReplacer("\u202f", " ", "\u00a0", " ", "\u2019", "'", "\u2018", "'").Replace(s)
		s = strings.Join(strings.Fields(s), " ")
		s = strings.ReplaceAll(s, " :", ":")
		return strings.TrimRight(s, ".!? ")
	}
	prompt, keep, text := norm(c.Prompt), norm(c.Keep), norm(a.Text)
	if text == "" || keep == "" {
		return false
	}
	matches := func(cand string) bool {
		return strings.Contains(prompt, cand) && strings.Contains(cand, keep)
	}
	if matches(text) {
		return true
	}
	r, n := utf8.DecodeRuneInString(text)
	if r == utf8.RuneError || !unicode.IsUpper(r) {
		return false
	}
	return matches(string(unicode.ToLower(r)) + text[n:])
}

// realFailure is the threshold of the baseline: at least 2 wrong runs of one prompt on one agent.
func realFailure(verdicts []string) bool {
	wrong := 0
	for _, v := range verdicts {
		switch v {
		case verdictMiss, verdictWrongTool, verdictReworded, verdictFalseAlarm:
			wrong++
		}
	}
	return wrong >= 2
}
