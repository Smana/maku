// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/skilllint"
)

// Failure is a scan that gave no answer, by closed code.
type Failure struct{ Code string }

// The failure codes.
const (
	FailJobFailed       = "job_failed"
	FailTimeout         = "timeout"
	FailLogUnreadable   = "log_unreadable"
	FailInputTooLarge   = "input_too_large"
	FailInputUnreadable = "input_unreadable"
	FailNotRun          = "not_run"
)

const overrideCmd = "/factory skill-override"

// maxLint bounds the lint notes shown across directories; maxCell, one untrusted cell's bytes.
const (
	maxLint = 40
	maxCell = 200
)

// hexRE: at least 12 hex, so an override cannot be carried to a new head ground to share a short
// prefix (review 2, I1); the watcher also requires the comment to be unedited and newer than the scan.
var hexRE = regexp.MustCompile(`^[0-9a-f]{12,40}$`)

// Required is whether the base branch's rules require maku/skill-scan from the merger App: the hold
// binds a merge only then (S3).
type Required int

// The Required states.
const (
	RequiredUnknown Required = iota // the rules could not be read
	RequiredPinned                  // required, and pinned to the merger App
	RequiredNo                      // no ruleset requires it from the merger App (classic protection is not read)
)

// Marker is the hidden first line of head's comment, so a restart posts it once.
func Marker(head string) string { return "<!-- maku:skill-scan " + head + " -->" }

// Status is the state and description (at most 140 bytes) of maku/skill-scan for o: success unless
// high or failed.
func Status(o Outcome, code, login string) (state, description string) {
	switch o {
	case OutcomeHigh:
		return "failure", "high finding: a maintainer overrides with /factory skill-override"
	case OutcomeFailed:
		return "failure", clip("scan failed: "+code, 140)
	case OutcomeOverridden:
		return "success", clip("overridden by "+login, 140)
	case OutcomeFindings:
		return "success", "findings, none high"
	}
	return "success", "no finding"
}

// ParseOverride reads a /factory skill-override command on body's first line: the head prefix it
// names (12 to 40 lowercase hex) and an optional reason.
func ParseOverride(body string) (prefix, reason string, ok bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	rest, found := strings.CutPrefix(line, overrideCmd)
	if !found || (rest != "" && rest[0] != ' ') {
		return "", "", false
	}
	f := strings.Fields(rest)
	if len(f) == 0 || !hexRE.MatchString(f[0]) {
		return "", "", false
	}
	return f[0], strings.Join(f[1:], " "), true
}

// Comment renders the scan of head (rep, or fail when the scan gave no answer), whether the hold
// binds on base (req), and the lint's notes per skill directory. Scanner strings and lint notes are
// untrusted: sanitized, clipped, and stripped of what Markdown would act on. At most MaxFindings
// findings and maxLint notes are shown; the rest are counted.
func Comment(head string, rep *Report, fail *Failure, lint map[string][]skilllint.Note, req Required, base string) string {
	var b strings.Builder
	b.WriteString(Marker(head) + "\n### Skill security scan\n\n")
	short := head[:min(len(head), 12)]
	switch req {
	case RequiredNo:
		fmt.Fprintf(&b, "Note: this hold is advisory: no ruleset on `%s` requires `%s` from the merger App, so nothing stops a merge. Classic branch protection is not read: require the check in a ruleset.\n\n", cell(base), StatusContext)
	case RequiredUnknown:
		fmt.Fprintf(&b, "Note: the hold binds only where branch protection requires `%s` from the merger App; the factory could not read `%s`'s rules.\n\n", StatusContext, cell(base))
	}
	hold := fmt.Sprintf("Held (`%s`): a maintainer who has read it overrides with `%s %s <reason>`.\n", HoldReason, overrideCmd, short)
	switch {
	case fail != nil:
		fmt.Fprintf(&b, "SkillSpector did not answer at `%s`: scan failed: `%s`.\n\n%s", short, cell(fail.Code), hold)
	case rep == nil || rep.Outcome() == OutcomeFailed: // no answer, or a report Decode did not build
		fmt.Fprintf(&b, "SkillSpector gave no verdict at `%s`: scan failed.\n\n%s", short, hold)
	default:
		fmt.Fprintf(&b, "SkillSpector %s, static analysis, at `%s`: highest severity **%s**.\n\n", cell(rep.Version), short, cell(rep.Max))
		if rep.Outcome() == OutcomeHigh {
			b.WriteString(hold)
		}
		if !rep.Complete {
			fmt.Fprintf(&b, "Some analysers did not complete (%s): the Job has no network, so dependency advisories use SkillSpector's built-in list.\n", cell(rep.Incomplete))
		}
		if len(rep.Findings) > 0 {
			b.WriteString("\n| Severity | Where | Category | Finding |\n|---|---|---|---|\n")
			shown := rep.Findings[:min(len(rep.Findings), MaxFindings)]
			for _, f := range shown {
				fmt.Fprintf(&b, "| %s | %s:%d | %s | %s |\n", cell(f.Severity), cell(f.File), f.Line, cell(f.Category), cell(f.Title))
			}
			if more := rep.More + len(rep.Findings) - len(shown); more > 0 {
				fmt.Fprintf(&b, "\n%d more findings not shown.\n", more)
			}
		}
	}
	if len(lint) > 0 {
		b.WriteString("\n### Lint (informs only)\n\n")
		dirs := make([]string, 0, len(lint))
		for d := range lint {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		shown, total := 0, 0
		for _, d := range dirs {
			for _, n := range lint[d] {
				total++
				if shown < maxLint {
					shown++
					fmt.Fprintf(&b, "- %s %s: %s\n", cell(n.Rule), cell(d+"/"+n.Path), cell(n.Msg))
				}
			}
		}
		if total > shown {
			fmt.Fprintf(&b, "\n%d more lint notes not shown.\n", total-shown)
		}
	}
	return b.String()
}

// inert removes or escapes what Markdown or GitHub would act on in a table cell or list item:
// code spans, cell separators, tags, links, mentions (an entity such as &#64; included) and
// cross-references, bare autolinks ("://" made ":⁄⁄", see wwwRE for "www."). Backslashes are escaped so none can undo a bracket's escape; the sanitiser's own
// "&lt;" and "&gt;" match before "&", whose escape keeps every other entity literal.
var inert = strings.NewReplacer("&lt;", "‹", "&gt;", "›", "\\", `\\`, "&", "&amp;", "`", "", "|", "/", "<", "‹", ">", "›",
	"\n", " ", "[", `\[`, "]", `\]`, "@", "＠", "#", "＃", "://", ":⁄⁄")

// wwwRE finds what GitHub would autolink without a scheme; its dot becomes U+2024.
var wwwRE = regexp.MustCompile(`(?i)(www)\.`)

// cell makes an untrusted string inert and bounded.
func cell(s string) string {
	s, _ = sanitize.Text(clip(s, 4*maxCell)) // bounded before the sanitiser; its Report is not ours
	return clip(wwwRE.ReplaceAllString(inert.Replace(s), "${1}․"), maxCell)
}
