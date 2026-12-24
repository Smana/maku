// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/evidence"
)

// DecisionRows are the measured values a decision record carries. Counts is false when the diff was
// not read, so an API consumer never presents an unread zero as a measurement.
type DecisionRows struct {
	Counted  bool   `json:"counted"`
	Files    int    `json:"files"`
	MaxFiles int    `json:"maxFiles"`
	Lines    int    `json:"lines"`
	MaxLines int    `json:"maxLines"`
	Shape    string `json:"shape,omitempty"`
	Holdout  string `json:"holdout,omitempty"`
	Oracle   string `json:"oracle,omitempty"`
	Age      string `json:"age,omitempty"`
	Proof    string `json:"proof,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
	Capped   bool   `json:"capped,omitempty"`
	Gated    bool   `json:"gated,omitempty"`
	Reviewer string `json:"reviewer,omitempty"`
}

// RecentDecision is one per-policy decision line on a merged pull request.
type RecentDecision struct {
	At          time.Time    `json:"at"`
	PullRequest int          `json:"pullRequest"`
	Head        string       `json:"head"`
	Outcome     string       `json:"outcome"`
	Policy      string       `json:"policy"`
	Reason      string       `json:"reason"`
	Rows        DecisionRows `json:"rows"`
	Considered  string       `json:"considered,omitempty"`
	// Signal is the record's signal=: what judged the meaning of a decision that held
	// (correctness signals CS1), "" on a refusal or a record from before it.
	Signal string `json:"signal,omitempty"`
	// Resolved is the record's resolved=: the hash of the policy that decided (B13).
	Resolved   string `json:"resolved,omitempty"`
	CommentURL string `json:"commentURL"`
}

// Recent is a repository's recorded decisions, newest first.
type Recent struct {
	Repository string           `json:"repository"`
	Since      string           `json:"since"`
	Decisions  []RecentDecision `json:"decisions"`
	// Unread are the pull requests with a comment that cannot be read (evidence.PR's CommentsCut): a
	// decision of theirs may be missing.
	Unread       []int `json:"unread,omitempty"`
	pullRequests []evidence.PR
}

// ReadRecent reads every per-policy decision line in merged pull requests since a date accepted by
// GitHub's merged:>= search. Only the configured factory's own comments count.
func ReadRecent(repository, since, factory string, prs []evidence.PR) Recent {
	out := Recent{Repository: repository, Since: since, Decisions: []RecentDecision{}, pullRequests: prs}
	for _, pr := range prs {
		if pr.CommentsCut {
			out.Unread = append(out.Unread, pr.Number)
		}
		for _, comment := range pr.Comments {
			if !sameFactory(comment.Author.Login, factory) {
				continue
			}
			for _, match := range record.FindAllStringSubmatch(comment.Body, -1) {
				rows := fields(match[5])
				d := RecentDecision{At: decidedAt(rows, comment.CreatedAt), PullRequest: pr.Number, Head: match[1], Outcome: match[3],
					Policy: match[2], Reason: match[4], CommentURL: fmt.Sprintf("https://github.com/%s/pull/%d", repository, pr.Number)}
				d.Rows = recentRows(rows)
				d.Considered = rows["considered"]
				d.Signal = rows["signal"]
				d.Resolved = rows["resolved"]
				out.Decisions = append(out.Decisions, d)
			}
		}
	}
	sort.SliceStable(out.Decisions, func(i, j int) bool { return out.Decisions[i].At.After(out.Decisions[j].At) })
	return out
}

func sameFactory(author, factory string) bool {
	if strings.EqualFold(author, factory) {
		return true
	}
	if strings.HasSuffix(factory, "[bot]") {
		return false
	}
	normalize := func(s string) string {
		return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(s), "app/"), "[bot]")
	}
	return normalize(author) == normalize(factory)
}

func recentRows(fields map[string]string) DecisionRows {
	r := DecisionRows{
		Shape:    fields["shape"],
		Holdout:  fields["holdout"],
		Oracle:   fields["oracle"],
		Age:      fields["age"],
		Proof:    fields["proof"],
		Evidence: fields["evidence"],
		Reviewer: fields["reviewer"],
	}
	if p := fields["paused"]; p != "" && p != "-" {
		r.Gated = true
		r.Paused = p == "true"
	}
	if c := fields["capped"]; c != "" && c != "-" {
		r.Gated = true
		r.Capped = c == "true"
	}
	files, maxFiles := recentPair(fields["files"])
	lines, maxLines := recentPair(fields["lines"])
	r.Files, r.MaxFiles, r.Lines, r.MaxLines = recentCount(files), recentCount(maxFiles), recentCount(lines), recentCount(maxLines)
	r.Counted = files != "" && files != "-" && lines != "" && lines != "-"
	return r
}

func recentPair(value string) (string, string) {
	value, limit, _ := strings.Cut(value, "/")
	return value, limit
}

func recentCount(value string) int {
	n, _ := strconv.Atoi(value)
	return n
}
