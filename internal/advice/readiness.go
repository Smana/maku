// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"path"
	"regexp"
	"strings"
)

// Readiness finding IDs shared between the day-one bell check (R13) and `maku repo check`.
const (
	ReadinessNoAgentsMD           = "no_agents_md"
	ReadinessNoDeclaredChecks     = "no_declared_checks"
	ReadinessNoAcceptanceTemplate = "no_acceptance_template"
)

// ReadinessInput holds the repository file signals and finished-task count evaluated by the
// day-one readiness rules (R13).
type ReadinessInput struct {
	Repository                 string
	FinishedTasks              int
	HasAgentsMD                bool
	HasDeclaredChecks          bool
	HasAcceptanceIssueTemplate bool
}

// ReadinessFinding is one actionable day-one readiness item in plain text.
type ReadinessFinding struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// CheckFiles evaluates the three repository readiness file rules unconditionally, in deterministic
// order, regardless of FinishedTasks. Used by `maku repo check` and by CheckReadiness.
func CheckFiles(in ReadinessInput) []ReadinessFinding {
	var out []ReadinessFinding
	if !in.HasAgentsMD {
		out = append(out, ReadinessFinding{
			ID:     ReadinessNoAgentsMD,
			Title:  "No AGENTS.md",
			Detail: "Add an AGENTS.md with repository conventions and boundaries.",
		})
	}
	if !in.HasDeclaredChecks {
		out = append(out, ReadinessFinding{
			ID:     ReadinessNoDeclaredChecks,
			Title:  "No declared checks",
			Detail: "Declare repository checks in .github/agent-checks.yaml so every workflow verifies changes before review.",
		})
	}
	if !in.HasAcceptanceIssueTemplate {
		out = append(out, ReadinessFinding{
			ID:     ReadinessNoAcceptanceTemplate,
			Title:  "No acceptance check issue template",
			Detail: "Add an issue template with an acceptance check field so tasks state how to verify done.",
		})
	}
	return out
}

// CheckReadiness evaluates the R13 day-one readiness check for the bell: returns nil once the
// repository has finished at least one task, otherwise returns CheckFiles(in).
func CheckReadiness(in ReadinessInput) []ReadinessFinding {
	if in.FinishedTasks > 0 {
		return nil
	}
	return CheckFiles(in)
}

var (
	// Markdown heading starting with "Acceptance" (e.g. "## Acceptance check", "### Acceptance criteria").
	templateHeadingRE = regexp.MustCompile(`(?im)^ {0,3}#{1,6}[ \t]+acceptance\b`)
	// Inline prompt or bullet/checkbox asking for an acceptance check or criteria.
	templatePromptRE = regexp.MustCompile(`(?im)^[ \t]*(?:[-*][ \t]+(?:\[[ xX]\][ \t]+)?)?(?:\*\*|__)?acceptance(?:[ \t]+(?:check|checks|criteria)\b[^\n]*|(?:\*\*|__)?[ \t]*:)`)
	// YAML issue form field id (e.g. "id: acceptance", "id: acceptance_check", "id: acceptance-criteria").
	templateYAMLIDRE = regexp.MustCompile(`(?im)^[ \t]*(?:-[ \t]+)?id[ \t]*:[ \t]*["']?acceptance(?:[_-]?(?:check|checks|criteria))?["']?[ \t]*$`)
	// YAML issue form label or checkbox option asking for an acceptance check or criteria, or bare "Acceptance".
	templateYAMLLabelRE = regexp.MustCompile(`(?im)^[ \t]*(?:-[ \t]+)?label[ \t]*:[ \t]*["']?(?:[^"'\n]*\bacceptance[ \t]+(?:check|checks|criteria)\b|acceptance[ \t]*[:?]?["']?[ \t]*$)`)
)

// TemplateHasAcceptanceCheck reports whether a GitHub issue template (Markdown or YAML form)
// prompts the author for an acceptance check or acceptance criteria.
func TemplateHasAcceptanceCheck(content string) bool {
	if content == "" {
		return false
	}
	s := strings.ReplaceAll(content, "\r\n", "\n")
	return templateHeadingRE.MatchString(s) ||
		templatePromptRE.MatchString(s) ||
		templateYAMLIDRE.MatchString(s) ||
		templateYAMLLabelRE.MatchString(s)
}

// IsIssueTemplateFile reports whether name (a filename or path under .github/ISSUE_TEMPLATE/) is a
// GitHub issue template file (.md, .yml, or .yaml), excluding config.yml and config.yaml.
func IsIssueTemplateFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	if base == "" || base == "." || base == "/" || base == "config.yml" || base == "config.yaml" {
		return false
	}
	switch path.Ext(base) {
	case ".md", ".yml", ".yaml":
		return true
	}
	return false
}
