// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/sanitize"
	summ "github.com/Smana/maku/internal/summary"
)

// PREvidenceInput is the closed-value evidence for one pull request head rendered into the
// factory-owned PR Evidence comment (D9–D11).
type PREvidenceInput struct {
	Head      string
	Checks    *envelope.ChecksResult
	Cause     string // closed cause when Checks is nil
	Shots     []PREvidenceShot
	DataClass string // "public" enables skip reasons and loopback page URLs (C7)
	RoomRef   string
	RoomsURL  string
}

// PREvidenceShot is one implementer run's screenshot count and optional loopback page URLs.
type PREvidenceShot struct {
	Run      string
	Count    int
	PageURLs []string
}

// PREvidenceSyncResult is the outcome of one SyncPREvidence call.
type PREvidenceSyncResult struct {
	ID       int64
	Body     string
	Outcome  string // "posted", "updated", "unchanged", "error"
	Inactive bool   // permanent refusal or ownership stand-down
}

var prEvidenceOwnerRE = regexp.MustCompile(`<!-- agent-factory pr-evidence task=([a-z2-7]{8}) generation=([0-9]+) -->`)

func prEvidenceMarker(t *v1alpha1.Task) string {
	return fmt.Sprintf("<!-- agent-factory pr-evidence task=%s generation=%d -->", t.Name, statusGeneration(t))
}

// PREvidence renders the factory-owned pull request Evidence comment for one head.
// Closed values come first; skip reasons and loopback page URLs are included only for the
// "public" data class after sanitization (C7). Tails and image pixels never leave the room (D11).
func PREvidence(t *v1alpha1.Task, in PREvidenceInput) string {
	short := summ.ShortHead(in.Head)
	if short == "" {
		short = "unknown"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Evidence for %s\n\n", short)

	public := in.DataClass == "public"
	switch {
	case in.Checks != nil && in.Checks.Skipped != "":
		fmt.Fprintf(&b, "Sandbox checks were skipped on this head (%s).\n", evidenceInline(in.Checks.Skipped))
	case in.Checks != nil:
		fmt.Fprintf(&b, "Sandbox checks, run by the harness after the implementer finished (round %d, %s):\n\n",
			in.Checks.Round, formatEvidenceSeconds(in.Checks.Seconds))
		b.WriteString("| Step | Result | Time | CI check |\n")
		b.WriteString("|---|---|---|---|\n")
		for _, s := range in.Checks.Steps {
			name := evidenceTableCell(s.Name)
			result := evidenceTableCell(s.Result)
			timeCol := ""
			if s.Result != "skip" {
				timeCol = formatEvidenceSeconds(s.Seconds)
			}
			ciCol := ""
			if s.Result == "skip" {
				if public && s.Reason != "" {
					if clean := evidenceReason(s.Reason); clean != "" {
						ciCol = "`" + clean + "`"
					}
				} else if s.CI != "" {
					ciCol = evidenceTableCell(s.CI)
				}
			} else if s.CI != "" {
				ciCol = evidenceTableCell(s.CI)
			}
			fmt.Fprintf(&b, "|%s|%s|%s|%s|\n",
				evidencePadCell(name),
				evidencePadCell(result),
				evidencePadCell(timeCol),
				evidencePadCell(ciCol))
		}
	default:
		cause := in.Cause
		if cause == "" {
			cause = "no sandbox check result was recorded for this head"
		}
		fmt.Fprintf(&b, "No sandbox check result for this head (%s).\n", evidenceInline(cause))
	}

	if shots := renderEvidenceShots(in.Shots, in.RoomsURL, in.RoomRef, public); shots != "" {
		b.WriteString("\n")
		b.WriteString(shots)
		b.WriteString("\n")
	}

	b.WriteString("\nEvidence, not a gate: CI and the merge policy decide. Tails and the full log are in the room.\n")
	b.WriteString(prEvidenceMarker(t))
	return b.String()
}

func renderEvidenceShots(shots []PREvidenceShot, roomsURL, roomRef string, public bool) string {
	base := strings.TrimSuffix(roomsURL, "/")
	var lines []string
	for _, s := range shots {
		if s.Count <= 0 || s.Run == "" {
			continue
		}
		var line strings.Builder
		fmt.Fprintf(&line, "Screenshots: %d by run `%s`", s.Count, evidenceInline(s.Run))
		if base != "" && roomRef != "" {
			fmt.Fprintf(&line, ", in the room: %s/r/%s#screenshots-%s", base, roomRef, s.Run)
		}
		if public && len(s.PageURLs) > 0 {
			var pages []string
			seen := make(map[string]bool, len(s.PageURLs))
			for _, u := range s.PageURLs {
				clean := evidenceReason(u)
				if clean == "" || seen[clean] {
					continue
				}
				seen[clean] = true
				pages = append(pages, "`"+clean+"`")
			}
			if len(pages) > 0 {
				fmt.Fprintf(&line, " (pages: %s)", strings.Join(pages, ", "))
			}
		}
		lines = append(lines, line.String())
	}
	return strings.Join(lines, "\n")
}

func formatEvidenceSeconds(s float64) string {
	if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
		s = 0
	}
	return fmt.Sprintf("%.0f s", math.Round(s))
}

func evidencePadCell(s string) string {
	if s == "" {
		return " "
	}
	return " " + s + " "
}

func evidenceInline(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(strings.TrimSpace(s))
}

func evidenceTableCell(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ", "|", "\\|").Replace(strings.TrimSpace(sanitize.Inert(s)))
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

func evidenceReason(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ", "|", "\\|").Replace(strings.TrimSpace(sanitize.Inert(s)))
	if r := []rune(s); len(r) > envelope.ChecksMaxReasonChars {
		s = string(r[:envelope.ChecksMaxReasonChars]) + "…"
	}
	return s
}

// SyncPREvidence creates, adopts or edits the pull request's one factory-owned Evidence comment.
// Only comments authored by n.Login carrying the pr-evidence marker are considered; a forged
// marker by any other login is ignored.
func (n Narrator) SyncPREvidence(ctx context.Context, t *v1alpha1.Task, prNumber int, recordedID int64, in PREvidenceInput) (PREvidenceSyncResult, error) {
	if prNumber <= 0 || in.Head == "" {
		return PREvidenceSyncResult{Outcome: "unchanged"}, nil
	}
	body := PREvidence(t, in)
	if n.Login == "" {
		return PREvidenceSyncResult{Outcome: "error"}, errors.New("narrate: the factory's login is required to trust a pr-evidence marker")
	}
	f, ok := n.Forge.(commenter)
	if !ok {
		return PREvidenceSyncResult{Outcome: "error"}, errors.New("narrate: pr-evidence synchronization needs comment identity and editing")
	}

	comments, err := f.AllComments(ctx, prNumber)
	if err != nil {
		if statusPermanent(err) {
			return PREvidenceSyncResult{Outcome: "error", Inactive: true}, nil
		}
		return PREvidenceSyncResult{Outcome: "error"}, fmt.Errorf("narrate: list pr-evidence comments: %w", err)
	}

	current, found := findPREvidenceComment(comments, n.Login, recordedID)
	if !found && recordedID != 0 {
		current, found = findPREvidenceComment(comments, n.Login, 0)
	}
	if !found {
		id, err := f.CommentWithID(ctx, prNumber, body)
		if err != nil {
			if statusPermanent(err) {
				return PREvidenceSyncResult{Outcome: "error", Inactive: true}, nil
			}
			return PREvidenceSyncResult{Outcome: "error"}, fmt.Errorf("narrate: create pr-evidence comment: %w", err)
		}
		return PREvidenceSyncResult{ID: id, Body: body, Outcome: "posted"}, nil
	}
	if !prEvidenceMayOwn(t, current.Body) {
		return PREvidenceSyncResult{ID: current.ID, Body: current.Body, Outcome: "unchanged", Inactive: true}, nil
	}
	if current.Body == body {
		return PREvidenceSyncResult{ID: current.ID, Body: body, Outcome: "unchanged"}, nil
	}
	if err := f.EditComment(ctx, current.ID, body); err != nil {
		if statusPermanent(err) {
			return PREvidenceSyncResult{Outcome: "error", Inactive: true}, nil
		}
		return PREvidenceSyncResult{Outcome: "error"}, fmt.Errorf("narrate: edit pr-evidence comment %d: %w", current.ID, err)
	}
	return PREvidenceSyncResult{ID: current.ID, Body: body, Outcome: "updated"}, nil
}

func findPREvidenceComment(comments []forge.Comment, login string, id int64) (forge.Comment, bool) {
	for _, comment := range comments {
		if !strings.EqualFold(comment.Author, login) || !prEvidenceOwnerRE.MatchString(comment.Body) {
			continue
		}
		if id == 0 || comment.ID == id {
			return comment, true
		}
	}
	return forge.Comment{}, false
}

func prEvidenceMayOwn(t *v1alpha1.Task, body string) bool {
	match := prEvidenceOwnerRE.FindStringSubmatch(body)
	if match == nil {
		return false
	}
	ownerGeneration, err := strconv.Atoi(match[2])
	if err != nil {
		return false
	}
	generation := statusGeneration(t)
	if ownerGeneration > generation {
		return false
	}
	return ownerGeneration < generation || match[1] == t.Name
}
