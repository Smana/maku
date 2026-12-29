// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// FixThreshold is the minimum number of distinct tasks with the same pain in one repository
	// within FixWindow before a repository fix is proposed (R11).
	FixThreshold = 3
	// FixWindow is the rolling window over which recurring pains are counted (R11).
	FixWindow = 30 * 24 * time.Hour
	// DismissedFor is how long a maintainer's Dismiss hides a suggestion from everyone on its repository.
	DismissedFor = 90 * 24 * time.Hour

	// FixKindRule proposes a rule in the repository's AGENTS.md pull request.
	FixKindRule = "rule"
	// FixKindIssue opens a plain GitHub issue without the factory/ready label.
	FixKindIssue = "issue"

	// MaxFixTasks bounds the tasks a fix links: the latest ones. Its count is of all of them.
	MaxFixTasks = 20
)

// Fix is one built-in stage-2 repository fix proposed when a pain recurs (R11).
type Fix struct {
	ID        string
	Pain      string
	Kind      string
	Title     string
	Summary   string
	RuleText  string
	IssueBody string
	Source    string
}

// Text is what a fix puts in front of the maintainers: the rule, or the issue's advice.
func (f Fix) Text() string {
	if f.Kind == FixKindRule {
		return f.RuleText
	}
	return f.IssueBody
}

// FixMarker names, in an issue Maku filed, the fix it is for: a second press finds it by this.
func FixMarker(id string) string { return "<!-- maku:advice-fix " + id + " -->" }

var builtInFixes = []Fix{
	{
		ID:       "agents-scope",
		Pain:     OffCourse,
		Kind:     FixKindRule,
		Title:    "Add scope and boundary guidance to AGENTS.md",
		Summary:  "Propose a rule in AGENTS.md so runs confirm scope and leave unrelated paths untouched.",
		RuleText: "Before editing files, confirm the task's stated scope and leave unrelated paths, refactors, and behavior untouched.",
		Source:   "https://maku.build/docs/use/workflow/writing-a-good-task/",
	},
	{
		ID:      "declared-checks",
		Pain:    NotDone,
		Kind:    FixKindIssue,
		Title:   "Add declared checks and an acceptance check to the issue template",
		Summary: "Open an issue suggesting declared checks (.github/agent-checks.yaml) and an acceptance check prompt in the issue template.",
		IssueBody: "Tasks on this repository have repeatedly finished with missing or broken pieces. " +
			"Consider adding declared checks in `.github/agent-checks.yaml` so every run verifies the right build and test commands before handing back, " +
			"and adding an acceptance check field to the repository's issue template so each request names one command or behavior that must pass.",
		Source: "https://maku.build/docs/use/workflow/writing-a-good-task/",
	},
	{
		ID:       "agents-small-diffs",
		Pain:     HardToReview,
		Kind:     FixKindRule,
		Title:    "Add small-diff and decision-explanation guidance to AGENTS.md",
		Summary:  "Propose a rule in AGENTS.md so runs keep pull request diffs focused and explain key decisions.",
		RuleText: "Keep pull request diffs small and focused on one change, and explain non-obvious design decisions in the pull request description.",
		Source:   "https://maku.build/docs/use/workflow/writing-a-good-task/",
	},
	{
		ID:      "budget-scoping",
		Pain:    Stopped,
		Kind:    FixKindIssue,
		Title:   "Review task scoping and budget defaults for this repository",
		Summary: "Open an issue suggesting tighter task scoping guidance or higher class budget defaults in .github/maku.yaml.",
		IssueBody: "Tasks on this repository have repeatedly stopped on budget or stalled before finishing. " +
			"Consider reviewing the repository's default workflow budgets in `.github/maku.yaml` and adding scoping guidance to the issue template so larger changes are split into smaller steps.",
		Source: "https://maku.build/docs/use/workflow/writing-a-good-task/",
	},
}

// FixCatalogue returns a copy of the built-in stage-2 repository fixes.
func FixCatalogue() []Fix {
	return slices.Clone(builtInFixes)
}

// FixForPain returns the built-in repository fix for pain, or false when pain has none.
func FixForPain(pain string) (Fix, bool) {
	for _, f := range builtInFixes {
		if f.Pain == pain {
			return f, true
		}
	}
	return Fix{}, false
}

// FixByID returns the built-in repository fix with id, or false when unknown.
func FixByID(id string) (Fix, bool) {
	for _, f := range builtInFixes {
		if f.ID == id {
			return f, true
		}
	}
	return Fix{}, false
}

// IsRecurring reports whether count meets the recurring-pain threshold (R11).
func IsRecurring(count int) bool {
	return count >= FixThreshold
}

// PainLabel is the human-readable name for a pain code.
func PainLabel(pain string) string {
	switch pain {
	case OffCourse:
		return "Off course"
	case NotDone:
		return "Not really done"
	case HardToReview:
		return "Hard to review"
	case Stopped:
		return "Stopped"
	default:
		return pain
	}
}

func painClause(pain string) string {
	switch pain {
	case OffCourse:
		return "went off course"
	case NotDone:
		return "were not really done"
	case HardToReview:
		return "were hard to review"
	case Stopped:
		return "stopped before finishing"
	default:
		return "hit a recurring issue"
	}
}

// safeTaskURLs keeps only valid http(s) URLs, deduplicated and bounded.
func safeTaskURLs(raw []string) []string {
	out := make([]string, 0, min(len(raw), MaxFixTasks))
	seen := make(map[string]bool, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		seen[s] = true
		out = append(out, u.String())
		if len(out) >= MaxFixTasks {
			break
		}
	}
	return out
}

// tasksTitle introduces links tasks out of count.
func tasksTitle(links, count int) string {
	if count > links {
		return fmt.Sprintf("The latest %d", links)
	}
	return "Affected tasks"
}

// FormatRuleFixEvidence formats the anonymous evidence summary for a rules pull request (R11).
// It states how many tasks were affected and links them; it never names who was asked, who answered,
// or who sent the fix.
func FormatRuleFixEvidence(fix Fix, taskCount int, taskURLs []string) string {
	links := safeTaskURLs(taskURLs)
	var b strings.Builder
	fmt.Fprintf(&b, "%d tasks in the last 30 days %s.", taskCount, painClause(fix.Pain))
	if len(links) > 0 {
		b.WriteString(" " + tasksTitle(len(links), taskCount) + ":")
		for _, u := range links {
			fmt.Fprintf(&b, "\n  - %s", u)
		}
	}
	return b.String()
}

// BuildFixIssue renders an anonymous GitHub issue title and markdown body for a non-rule repository
// fix (R11). It states how many tasks were affected and links them, carries no "filed by" line, and
// names nobody who was asked, answered, or clicked Send.
func BuildFixIssue(fix Fix, taskCount int, taskURLs []string) (title, body string) {
	title = fix.Title
	links := safeTaskURLs(taskURLs)
	var b strings.Builder
	fmt.Fprintf(&b, "%d tasks in this repository %s over the last 30 days.\n\n", taskCount, painClause(fix.Pain))
	if fix.IssueBody != "" {
		b.WriteString(fix.IssueBody)
		b.WriteString("\n\n")
	}
	if len(links) > 0 {
		b.WriteString("### " + tasksTitle(len(links), taskCount) + "\n\n")
		for _, u := range links {
			fmt.Fprintf(&b, "- %s\n", u)
		}
		b.WriteString("\n")
	}
	b.WriteString("Maku opened this issue without a `factory/ready` label so maintainers can decide whether to adopt this change.\n\n" + FixMarker(fix.ID) + "\n")
	return title, b.String()
}
