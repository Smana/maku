// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// IssueFiler files a confirmed draft as the developer and returns the issue's URL. GH is the one
// maku mcp uses.
type IssueFiler func(ctx context.Context, repo, title, body string) (string, error)

// Labeler puts a label on an issue as the developer. GHLabel is the one maku mcp uses.
type Labeler func(ctx context.Context, repo string, issue int, label string) error

// planShape is handoff_check's validated plan envelope: the plan the broker re-validated, the hash
// it recomputed over it, and whether this developer may start the factory on it.
type planShape struct {
	Plan        json.RawMessage `json:"plan"`
	Hash        string          `json:"hash"`
	CanStart    bool            `json:"canStart"`
	CanStartWhy string          `json:"canStartWhy"`
	Maintainer  *bool           `json:"maintainer"`
	Status      string          `json:"status"`
}

// planView is what the form shows of a validated plan: the repository it files into, the issue it
// files first, and the ceiling its work is charged against.
type planView struct {
	Repository string `json:"repository"`
	Issues     []struct {
		Index           int    `json:"index"`
		Title           string `json:"title"`
		Body            string `json:"body"`
		Class           string `json:"class"`
		Profile         string `json:"profile"`
		Outcome         string `json:"outcome,omitempty"`
		OutcomeInferred bool   `json:"outcomeInferred,omitempty"`
		OutcomeNote     string `json:"outcomeNote,omitempty"`
		DependsOn       []int  `json:"dependsOn,omitempty"`
		Suggestion      *struct {
			Profile string   `json:"profile"`
			Roles   []string `json:"roles"`
			Merge   struct {
				Outcome string `json:"outcome"`
			} `json:"merge"`
			Why string `json:"why"`
		} `json:"suggestion"`
	} `json:"issues"`
	Budget struct {
		CeilingUSD float64 `json:"ceilingUSD"`
		Source     string  `json:"source"`
	} `json:"budget"`
}

// governed is a plan the broker re-validated and the view of it the form shows.
type governed struct {
	planShape
	view planView
}

// planLabelsFor are the labels start applies to issue i before factory/ready: workflow:<p> when
// the plan pins one (unless the catalogue says this developer does not maintain the repository),
// plus an outcome label when the confirmed plan carries plan-first or report.
func (g *governed) planLabelsFor(i int) []string {
	is := g.view.Issues[i]
	var out []string
	if is.Profile != "" && (g.Maintainer == nil || *g.Maintainer) {
		out = append(out, "workflow:"+is.Profile)
	}
	if is.Outcome == "plan-first" || is.Outcome == "report" {
		out = append(out, is.Outcome)
	}
	return out
}

// draftShape is the issue the form shows and start files as it stands.
type draftShape struct {
	Repo        string `json:"repo"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	CanStart    bool   `json:"canStart"`
	CanStartWhy string `json:"canStartWhy"`
}

// repoRE checks the issue's repository before it becomes a gh argument.
var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// ValidRepository is whether s is an owner/name.
func ValidRepository(s string) bool { return repoRE.MatchString(s) }

func withDependsOn(body string, deps []int) string {
	if len(deps) == 0 {
		return body
	}
	refs := make([]string, len(deps))
	for i, d := range deps {
		refs[i] = fmt.Sprintf("#%d", d)
	}
	list := strings.Join(refs, ", ")
	return strings.TrimRight(body, "\n") + "\n\nWaits for " + list + "\n\n<!-- maku depends-on: " + list + " -->\n"
}

// FiledIssue is one issue of a whole plan as start filed it: its plan index, its URL and number,
// and the filed issues it waits for.
type FiledIssue struct {
	Index     int    `json:"index"`
	URL       string `json:"url"`
	Issue     int    `json:"issue,omitempty"`
	DependsOn []int  `json:"dependsOn,omitempty"`
	// Link is the issue's link under the handoff's project: linked or project_link_failed.
	// Absent when the handoff names no project.
	Link string `json:"link,omitempty"`
	// Before says an earlier start filed it, and Started that it has had factory/ready.
	Before  bool `json:"-"`
	Started bool `json:"-"`
}

// FileInOrder files issues on repo in the plan's order, each body naming the filed issues it waits for,
// and tells told each one as soon as GitHub has it. An issue of before, filed by an earlier start, is
// not filed again. On an error it returns the issues filed until then.
func FileInOrder(ctx context.Context, repo string, issues []HandoffIssue, before []FiledIssue, file IssueFiler, told func(FiledIssue)) ([]FiledIssue, error) {
	filedByIdx := make(map[int]int, len(issues))
	entries := make([]FiledIssue, 0, len(issues))
	for _, is := range issues {
		idx := is.Index
		if at := slices.IndexFunc(before, func(f FiledIssue) bool { return f.Index == idx }); at >= 0 {
			filedByIdx[idx] = before[at].Issue
			entries = append(entries, before[at])
			continue
		}
		var deps []int
		for _, depIdx := range is.DependsOn {
			if num := filedByIdx[depIdx]; num > 0 && !slices.Contains(deps, num) && len(deps) < 4 {
				deps = append(deps, num)
			}
		}
		u, err := file(ctx, repo, is.Title, withDependsOn(is.Body, deps))
		if err != nil {
			return entries, err
		}
		num, _ := issueNumber(u, repo)
		if num > 0 {
			filedByIdx[idx] = num
		}
		entries = append(entries, FiledIssue{Index: idx, URL: u, Issue: num, DependsOn: deps})
		if num > 0 {
			told(entries[len(entries)-1])
		}
	}
	return entries, nil
}

// GHIssueStarted reports whether the issue has ever had factory/ready, read with the developer's gh. It reads
// the issue's events, not its labels: the factory takes the label off when it takes the issue.
func GHIssueStarted(ctx context.Context, repo string, issue int) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "--paginate", "repos/"+repo+"/issues/"+strconv.Itoa(issue)+"/events?per_page=100", //nolint:gosec // gh, with a checked repository and a number, never through a shell
		"--jq", `any(.[]; .event == "labeled" and .label.name == "factory/ready")`) // one answer a page
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &capped{b: &out}, &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("gh api events: %w: %s", err, OneLine(errOut.String()))
	}
	return slices.Contains(strings.Fields(out.String()), "true"), nil
}

// issueURL is the shape of the URL gh prints for an issue.
var issueURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/issues/([1-9][0-9]{0,8})$`)

// issueNumber is the number in https://github.com/<repo>/issues/<n>; any other shape, or another
// repository, is refused: the number becomes gh's argument.
func issueNumber(url, repo string) (int, error) {
	m := issueURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil || !strings.EqualFold(m[1], repo) {
		return 0, fmt.Errorf("gh printed %q, not an issue of %s", OneLine(url), repo)
	}
	return strconv.Atoi(m[2])
}

// GHLabel labels the issue with the developer's gh: each value joined to its flag, never a shell.
func GHLabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "edit", strconv.Itoa(issue), "--repo="+repo, "--add-label="+label) //nolint:gosec // gh, with a checked repository, a number and a fixed label, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh issue edit: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHUnlabel removes a label from the issue with the developer's gh before GHLabel re-applies it:
// each value joined to its flag, never a shell.
func GHUnlabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "edit", strconv.Itoa(issue), "--repo="+repo, "--remove-label="+label) //nolint:gosec // gh, with a checked repository, a number and a fixed label, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh issue edit: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHAddLabel adds a label with the developer's gh through the REST route, which creates a label the
// repository does not have yet (G5; gh issue edit --add-label refuses one): each value its own
// argument, never a shell.
func GHAddLabel(ctx context.Context, repo string, issue int, label string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "-X", "POST", "repos/"+repo+"/issues/"+strconv.Itoa(issue)+"/labels", "-f", "labels[]="+label) //nolint:gosec // gh, with a checked repository, a number and the plan's class, never through a shell
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh api labels: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// GHApprove posts the developer's own APPROVE review of the exact head they were shown, through
// their gh (D10): gh reads its own stored login, so no credential is on argv.
func GHApprove(ctx context.Context, repo string, pr int, head string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "-X", "POST", "repos/"+repo+"/pulls/"+strconv.Itoa(pr)+"/reviews", //nolint:gosec // gh, with a checked repository, a number and a checked sha, never through a shell
		"-f", "commit_id="+head, "-f", "event=APPROVE")
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh api reviews: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}

// ghTimeout bounds one gh call.
var ghTimeout = 60 * time.Second

// maxGHOutput bounds what gh's stdout and stderr keep.
const maxGHOutput = 4 << 10

// GH files the issue with the developer's gh: their identity, the body on stdin, never a label.
func GH(ctx context.Context, repo, title, body string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", ghArgs(repo, title)...) //nolint:gosec // gh, with a checked repository and title, never through a shell
	cmd.Stdin = strings.NewReader(body)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &capped{b: &out}, &capped{b: &errOut}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gh issue create: %w: %s", err, OneLine(errOut.String()))
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}

// GHAuthStatus is whether the developer's gh is signed in: `gh auth status`, by its exit code alone.
// Nothing gh prints is kept.
func GHAuthStatus(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "status")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh auth status: %w", err)
	}
	return nil
}

// ghArgs are gh's arguments: each value joined to its flag, so none reads as a flag of its own.
func ghArgs(repo, title string) []string {
	return []string{"issue", "create", "--repo=" + repo, "--title=" + title, "--body-file=-"}
}

// capped keeps the first maxGHOutput bytes written to it and drops the rest.
type capped struct{ b *bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := maxGHOutput - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// startWhyFixes is the one-line fix for each canStartWhy reason that is the operator's to fix (#621).
var startWhyFixes = map[string]string{
	"repository_not_offered": "the broker does not offer start here; serve the repository from the factory catalog or list it in human.intake.plan.repositories, and keep it out of human.mcp.start.except",
	"access_unwired":         "set human.access and human.githubLink in the broker config so it can check who writes the repository",
	"sponsored":              "a sponsored caller never starts work; start it from your own session",
}

// StartWhy is a canStartWhy reason on one line, followed by its fix when there is one: what the
// start form and maku doctor show. An older broker's reason, such as off, is shown as it is.
func StartWhy(why string) string {
	why = OneLine(why)
	if fix, ok := startWhyFixes[why]; ok {
		return why + ": " + fix
	}
	return why
}
