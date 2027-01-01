// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/store"
)

// startLease is how long one press holds the slice it files. It outlasts the request (mcpTimeout), so
// a broker that dies in the middle holds the next press back for this long at most.
const startLease = mcpTimeout + 5*time.Second

// releaseWait bounds the write that ends a claim.
const releaseWait = 3 * time.Second

// recordGrace is how long the factory waits for the start record of an issue the App labelled
// (intake's handoffGrace). A record that comes later starts nothing: the label is refused by then.
const recordGrace = 2 * time.Minute

// The reasons a start stops for, and a change to a plan that has filed issues.
const (
	startFailed     = "start_failed"     // GitHub did not take an issue
	startUnrecorded = "start_unrecorded" // an issue is filed, and the factory does not know its start
	startRunning    = "start_running"    // another press is filing this plan
	planFiled       = "plan_filed"
)

// handoffFiled is one issue of a plan that is filed already, by the App or by the developer's own gh.
type handoffFiled struct {
	Index int    `json:"index"`
	Issue int    `json:"issue"`
	URL   string `json:"url"`
}

// filedIssues are the issues of handoff id that are filed already, in the plan's order.
func (s *Server) filedIssues(ctx context.Context, id, repository string) ([]handoffFiled, error) {
	if s.HandoffStarts == nil {
		return nil, nil
	}
	filed, err := s.HandoffStarts.FiledSlices(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]handoffFiled, len(filed))
	for i, f := range filed {
		out[i] = handoffFiled{Index: f.Slice, Issue: f.Issue, URL: issueURL(repository, f.Issue)}
	}
	return out, nil
}

func issueURL(repository string, n int) string {
	return fmt.Sprintf("https://github.com/%s/issues/%d", repository, n)
}

// issueRefs names issues as a sentence does: "#101", "#101 and #102", "#101, #102 and #103".
func issueRefs(filed []handoffFiled) string {
	refs := make([]string, len(filed))
	for i, f := range filed {
		refs[i] = fmt.Sprintf("#%d", f.Issue)
	}
	if len(refs) < 2 {
		return strings.Join(refs, "")
	}
	last := len(refs) - 1
	return strings.Join(refs[:last], ", ") + " and " + refs[last]
}

// filedCount says how much of a plan of all issues is filed.
func filedCount(filed []handoffFiled, all int) string {
	return fmt.Sprintf("%d of %d issues are filed: %s.", len(filed), all, issueRefs(filed))
}

// errPlanFiled refuses a change to plan, which has filed issues.
func (s *Server) errPlanFiled(plan intake.Plan, filed []handoffFiled) error {
	if all := len(slicesToFile(handoffDraft{WholePlans: s.wholePlans()}, plan)); len(filed) < all {
		return toolError(planFiled + ": " + filedCount(filed, all) + " This plan can no longer change: start it to file the rest, or send a new one")
	}
	return toolError(planFiled + ": this plan is filed as " + issueRefs(filed) + " and can no longer change: send a new one")
}

// slicesToFile are the plan's issues that a start files: every one under wholePlans, else the first.
// Each has its index.
func slicesToFile(draft handoffDraft, plan intake.Plan) []intake.Issue {
	n := min(1, len(plan.Issues))
	if draft.WholePlans {
		n = len(plan.Issues)
	}
	out := slices.Clone(plan.Issues[:n])
	for i := range out {
		if out[i].Index == 0 {
			out[i].Index = i + 1
		}
	}
	return out
}

// planStart is one press of Start on a checked plan: whose it is, what it showed them, what it files, and
// what is filed so far, by an earlier press too.
type planStart struct {
	id          string // the handoff's
	by          authn.Principal
	login       string // by's, on GitHub
	stepUpShown bool
	draft       handoffDraft
	toFile      []intake.Issue
	filed       map[int]int // slice to issue
}

// already is slice's result when it was filed before this press.
func (st *planStart) already(slice, issue int) handoffStartIssue {
	return handoffStartIssue{Index: slice, Issue: issue, URL: issueURL(st.draft.Repository, issue), Labels: []string{}}
}

// failedText says what is filed once GitHub has stopped a start, and what the next one does.
func (st *planStart) failedText() string {
	var filed []handoffFiled
	for _, is := range st.toFile {
		if n := st.filed[is.Index]; n > 0 {
			filed = append(filed, handoffFiled{Issue: n})
		}
	}
	if len(filed) == 0 {
		return "Could not file the issue on GitHub right now."
	}
	return filedCount(filed, len(st.toFile)) + " GitHub did not take the next one. Start again to file the rest."
}

// dependsOn are the filed issues that is waits for.
func (st *planStart) dependsOn(is intake.Issue) []int32 {
	var deps []int32
	for _, dep := range is.DependsOn {
		if n := st.filed[dep]; n > 0 && n <= math.MaxInt32 && !slices.Contains(deps, int32(n)) && len(deps) < 4 {
			deps = append(deps, int32(n))
		}
	}
	return deps
}

// startLabels are the labels is is filed with: factory/ready, last, starts the task.
func startLabels(is intake.Issue) []string {
	var labels []string
	if is.Profile != "" {
		labels = append(labels, "workflow:"+is.Profile)
	}
	if is.Outcome == intake.OutcomePlanFirst || is.Outcome == intake.OutcomeReport {
		labels = append(labels, is.Outcome)
	}
	return append(labels, "factory/ready")
}

// takeIssue files is on GitHub with labels. A slice that was tried since since may be filed all the same: its
// issue is looked for first, and late says that the factory no longer waits for the start of the one found.
func (s *Server) takeIssue(ctx context.Context, st *planStart, is intake.Issue, labels []string, since time.Time) (issue StartIssueResult, late bool, err error) {
	if !since.IsZero() {
		found, ok, err := s.IssueStarter.FindIssue(ctx, st.draft.Repository, is.Title, since)
		if err != nil {
			return StartIssueResult{}, false, err
		}
		// Two slices may have one title: the issue of another slice is not this one's.
		if ok && !slices.Contains(slices.Collect(maps.Values(st.filed)), found.Number) {
			return found, s.handoffNow().Sub(found.CreatedAt) >= recordGrace, nil
		}
	}
	issue, err = s.IssueStarter.StartIssue(ctx, StartIssueRequest{
		Repository: st.draft.Repository,
		Title:      is.Title,
		Body:       appendDependsOn(is.Body, st.dependsOn(is)),
		Labels:     labels,
		Viewer:     st.login,
		Principal:  st.by.ID,
	})
	return issue, false, err
}

// fileSlice files one issue of the plan through the factory App, with its labels, and records it. A slice
// that is filed already is answered as it is. One press at a time files a slice.
func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal) {
	if n := st.filed[is.Index]; n > 0 {
		return st.already(is.Index, n), nil
	}
	now := s.handoffNow()
	since, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, is.Index, now, now.Add(startLease))
	if err != nil {
		s.log().Error("handoff slice not claimed", "handoff", st.id, "slice", is.Index, "err", err)
		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
	}
	if !ok { // another press holds the slice, or has filed it since this one read the plan
		if filed, err := s.filedIssues(ctx, st.id, st.draft.Repository); err == nil {
			for _, f := range filed {
				if f.Index == is.Index {
					return st.already(f.Index, f.Issue), nil
				}
			}
		}
		return handoffStartIssue{}, startRefused(http.StatusConflict, startRunning, "This plan is already being started. Open it again in a moment.")
	}
	labels := startLabels(is)
	issue, late, err := s.takeIssue(ctx, st, is, labels, since)
	if err != nil {
		s.log().Warn("handoff start failed", "handoff", st.id, "repository", st.draft.Repository, "err", err)
		s.releaseSlice(ctx, st.id, is.Index)
		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
	}
	if late {
		if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, is.Index, issue.Number, now); err != nil {
			s.log().Error("handoff slice not recorded", "handoff", st.id, "slice", is.Index, "issue", issue.Number, "err", err)
			s.releaseSlice(ctx, st.id, is.Index)
		}
		text := "The issue was filed at " + issue.URL + " by an earlier start, and the factory no longer starts it by itself: a maintainer can label it factory/ready."
		if is.Index != st.toFile[len(st.toFile)-1].Index {
			text += " Start again to file the rest."
		}
		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startUnrecorded, text)
	}
	// The App applied factory/ready, so the factory's intake starts the task only against this record:
	// who the broker filed the issue for, never a marker in the issue (broker-confirmed handoff).
	if err := s.HandoffStarts.RecordHandoffStart(ctx, store.HandoffStart{Repository: st.draft.Repository, Issue: issue.Number, Slice: is.Index,
		Handoff: st.id, Principal: st.by.ID, Sub: st.by.Sub, Login: st.login, Labels: labels, StepUpShown: st.stepUpShown,
		StartedAt: now, ExpiresAt: now.Add(store.HandoffStartTTL)}); err != nil {
		s.log().Error("handoff start not recorded", "handoff", st.id, "repository", st.draft.Repository, "issue", issue.Number, "err", err)
		s.releaseSlice(ctx, st.id, is.Index)
		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startUnrecorded, "The issue was filed at "+issue.URL+
			", but its start could not be recorded. Start again: it is not filed twice.")
	}
	return handoffStartIssue{Index: is.Index, Issue: issue.Number, URL: issue.URL, Labels: labels,
		Link: s.linkToProject(ctx, st.by, st.draft.Project, st.draft.Repository, issue.Number)}, nil
}

// releaseSlice ends a claim that filed nothing, even when the request itself is over. A claim it cannot
// end lapses with startLease.
func (s *Server) releaseSlice(ctx context.Context, id string, slice int) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWait)
	defer cancel()
	if err := s.HandoffStarts.ReleaseHandoffSlice(rctx, id, slice, s.handoffNow()); err != nil {
		s.log().Warn("handoff slice not released", "handoff", id, "slice", slice, "err", err)
	}
}

const badFiledArgs = "invalid_arguments: filed takes {slice, issue}: a slice of the plan and the issue it was filed as"

// handoffFiledRoute is POST /api/handoffs/{id}/filed: maku start names the issue that the developer's own
// gh filed for a slice of their plan, so that a later start, from anywhere, files only the rest. It is
// their word about their own plan: it starts nothing, and the factory never reads it.
func (s *Server) handoffFiledRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
	var in struct {
		Slice int `json:"slice"`
		Issue int `json:"issue"`
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err != nil || mcpwire.DecodeArgs(raw, &in) != nil || in.Issue <= 0 || in.Issue > math.MaxInt32 || id == "" || len(id) > 128 {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", badFiledArgs)
		return
	}
	ctx, cancel := mcpContext(r)
	defer cancel()
	filed, err := s.recordFiled(ctx, p, id, in.Slice, in.Issue)
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	writeJSON(w, map[string]any{"filed": filed})
}

// recordFiled records issue as slice of p's handoff id, and answers what is filed of it.
func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string, slice, issue int) ([]handoffFiled, error) {
	if s.Handoffs == nil || s.HandoffStarts == nil {
		return nil, errors.New("humanapi: no handoff store wired")
	}
	_, _, plan, err := s.readHandoff(ctx, p, id, "", false, intake.SurfaceSession)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(slicesToFile(handoffDraft{WholePlans: true}, plan), func(is intake.Issue) bool { return is.Index == slice }) {
		return nil, toolError(badFiledArgs)
	}
	if err := s.HandoffStarts.RecordHandoffSlice(ctx, id, slice, issue, s.handoffNow()); err != nil {
		return nil, err
	}
	return s.filedIssues(ctx, id, plan.Repository)
}
