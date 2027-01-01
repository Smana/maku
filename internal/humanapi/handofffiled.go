// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	editedIssue     = "edited_issue"     // someone changed an issue between its filing and its start
	planFiled       = "plan_filed"
)

const planRunning = "This plan is already being started. Open it again in a moment."

// handoffFiled is one issue of a plan that is filed already, by the App or by the developer's own gh.
type handoffFiled struct {
	Index int `json:"index"`
	// Repository is where it is filed when that is not the plan's own repository.
	Repository string `json:"repository,omitempty"`
	Issue      int    `json:"issue"`
	URL        string `json:"url"`
	// ToStart: the App filed it in a project, and its start is still to come.
	ToStart bool `json:"toStart,omitempty"`
}

// ref is the issue as a sentence about its plan names it: #101, or web#7 in another repository.
func (f handoffFiled) ref() string {
	_, name, _ := strings.Cut(f.Repository, "/")
	return fmt.Sprintf("%s#%d", name, f.Issue)
}

// filedIssues are the issues of handoff id that are filed already, in the plan's order, and the umbrella
// issue of the project it makes, 0 until that is filed.
func (s *Server) filedIssues(ctx context.Context, id string, plan intake.Plan) (out []handoffFiled, umbrella int, err error) {
	if s.HandoffStarts == nil {
		return nil, 0, nil
	}
	filed, err := s.HandoffStarts.FiledSlices(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	for _, f := range filed {
		if f.Slice == store.UmbrellaSlice {
			umbrella = f.Issue
			continue
		}
		is := planIssue(plan, f.Slice)
		out = append(out, handoffFiled{Index: f.Slice, Repository: is.Repository, Issue: f.Issue,
			URL: issueURL(plan.Home(is), f.Issue), ToStart: f.ToStart})
	}
	return out, umbrella, nil
}

// planIssue is the plan's nth issue, from 1. For any other n, as the umbrella issue's, it is one that says nothing,
// whose home is the plan's own repository.
func planIssue(plan intake.Plan, n int) intake.Issue {
	if n < 1 || n > len(plan.Issues) {
		return intake.Issue{}
	}
	return plan.Issues[n-1]
}

func issueURL(repository string, n int) string {
	return fmt.Sprintf("https://github.com/%s/issues/%d", repository, n)
}

// issueRefs names issues as a sentence does: "#101", "#101 and #102", "#101, #102 and web#7".
func issueRefs(filed []handoffFiled) string {
	refs := make([]string, len(filed))
	for i, f := range filed {
		refs[i] = f.ref()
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

// errPlanFiled refuses a change to plan, which has filed issues or a filed umbrella issue.
func (s *Server) errPlanFiled(plan intake.Plan, filed []handoffFiled) error {
	if len(filed) == 0 {
		return toolError(planFiled + ": the project's umbrella issue is filed and this plan can no longer change: start it to file the rest, or send a new one")
	}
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
	plan        intake.Plan
	draft       handoffDraft
	toFile      []intake.Issue
	filed       map[int]int   // slice to issue, the umbrella issue that the plan makes included
	toStart     map[int]bool  // the slices that the App filed in a project, and that are not started yet
	work        time.Duration // how long this press files issues, in a project
}

// takes reports whether issue n of repository is filed for a slice of this plan.
func (st *planStart) takes(repository string, n int) bool {
	for i, issue := range st.filed {
		if issue == n && strings.EqualFold(st.plan.Home(planIssue(st.plan, i)), repository) {
			return true
		}
	}
	return false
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
			filed = append(filed, handoffFiled{Repository: is.Repository, Issue: n})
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
func startLabels(is intake.Issue) []string { return append(planLabels(is), "factory/ready") }

// planLabels are the labels that say what is asks for. In a project an issue is filed with these alone.
func planLabels(is intake.Issue) []string {
	labels := []string{}
	if is.Profile != "" {
		labels = append(labels, "workflow:"+is.Profile)
	}
	if is.Outcome == intake.OutcomePlanFirst || is.Outcome == intake.OutcomeReport {
		labels = append(labels, is.Outcome)
	}
	return labels
}

// takeIssue files req for the plan's slice on GitHub. A slice that was tried since since may be filed all the
// same: its issue is looked for first, and late says that the factory no longer waits for the start of the one
// found.
func (s *Server) takeIssue(ctx context.Context, st *planStart, req StartIssueRequest, since time.Time) (issue StartIssueResult, late bool, err error) {
	if !since.IsZero() {
		found, ok, err := s.IssueStarter.FindIssue(ctx, req.Repository, req.Title, since)
		if err != nil {
			return StartIssueResult{}, false, err
		}
		// Two slices may have one title: the issue of another slice is not this one's.
		if ok && !st.takes(req.Repository, found.Number) {
			return found, s.handoffNow().Sub(found.CreatedAt) >= recordGrace, nil
		}
	}
	req.Viewer, req.Principal = st.login, st.by.ID
	issue, err = s.IssueStarter.StartIssue(ctx, req)
	return issue, false, err
}

// claimSlice takes a slice for this press alone. since is when an earlier press tried it, zero before. issue is
// the one that another press filed for it since this one read the plan: then nothing is taken.
func (s *Server) claimSlice(ctx context.Context, st *planStart, n int) (since time.Time, issue int, no *startRefusal) {
	now := s.handoffNow()
	since, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, n, now, now.Add(startLease))
	switch {
	case err != nil:
		s.log().Error("handoff slice not claimed", "handoff", logSafe(st.id), "slice", n, errAttr(err))
		return time.Time{}, 0, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
	case ok:
		return since, 0, nil
	}
	if filed, err := s.HandoffStarts.FiledSlices(ctx, st.id); err == nil {
		for _, f := range filed {
			if f.Slice == n {
				return time.Time{}, f.Issue, nil
			}
		}
	}
	return time.Time{}, 0, startRefused(http.StatusConflict, startRunning, planRunning)
}

// fileSlice files one issue of the plan through the factory App, with its labels, and records it. A slice
// that is filed already is answered as it is. One press at a time files a slice.
func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal) {
	if n := st.filed[is.Index]; n > 0 {
		return st.already(is.Index, n), nil
	}
	now := s.handoffNow()
	since, filed, no := s.claimSlice(ctx, st, is.Index)
	switch {
	case no != nil:
		return handoffStartIssue{}, no
	case filed > 0:
		return st.already(is.Index, filed), nil
	}
	labels := startLabels(is)
	issue, late, err := s.takeIssue(ctx, st, StartIssueRequest{Repository: st.draft.Repository, Title: is.Title,
		Body: appendDependsOn(is.Body, st.dependsOn(is)), Labels: labels}, since)
	if err != nil {
		s.log().Warn("handoff start failed", "handoff", st.id, "repository", st.draft.Repository, "err", err)
		s.releaseSlice(ctx, st.id, is.Index)
		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
	}
	if late {
		if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, store.FiledSlice{Slice: is.Index, Issue: issue.Number}, now); err != nil {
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

// recordFiled records issue as slice n of p's handoff id, and answers what is filed of it.
func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string, n, issue int) ([]handoffFiled, error) {
	if s.Handoffs == nil || s.HandoffStarts == nil {
		return nil, errors.New("humanapi: no handoff store wired")
	}
	_, _, plan, err := s.readHandoff(ctx, p, id, "", false, intake.SurfaceSession)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(slicesToFile(handoffDraft{WholePlans: true}, plan), func(is intake.Issue) bool { return is.Index == n }) {
		return nil, toolError(badFiledArgs)
	}
	if err := s.HandoffStarts.RecordHandoffSlice(ctx, id, store.FiledSlice{Slice: n, Issue: issue}, s.handoffNow()); err != nil {
		return nil, err
	}
	filed, _, err := s.filedIssues(ctx, id, plan)
	return filed, err
}
