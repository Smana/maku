// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// startWork is how long one press of Start files and links a plan in a project before it answers that there is more
// to do. The call that runs by then still has time to end within the request (mcpTimeout).
const startWork = 15 * time.Second

// pageWork is how long a press from a page or a terminal files issues before it says how far it is: someone looks
// at it. A coding agent's call takes startWork, since each one costs it a turn.
const pageWork = 3 * time.Second

// ProjectStarter has the factory record the Start of a plan's issues, made by the person whose token it is, and
// answers their project's id. The factory makes the project when it has not seen the umbrella issue yet, and then
// starts the issues itself. An issue that a Start covers already adds nothing, its amount neither: the same Start can
// be asked for again when its answer was lost. runrequest.Factory implements it.
type ProjectStarter interface {
	StartPlan(ctx context.Context, accessToken string, start runrequest.PlanStart) (project string, err error)
}

// makesProject reports whether a plan makes the project that its issues go into.
func makesProject(plan intake.Plan) bool { return plan.NewProject != (intake.NewProject{}) }

// madeProject is the project that plan made, once its umbrella issue is filed. Its id comes with its Start.
func madeProject(plan intake.Plan, umbrella int) *handoffProject {
	return &handoffProject{Title: plan.NewProject.Title, URL: issueURL(plan.Repository, umbrella), Repository: plan.Repository, Issue: umbrella}
}

// startInProject is one press of Start on a plan whose issues go into a project. It files the umbrella issue when
// the plan makes the project, then the issues, links them, and has the factory start them last: no task starts
// before its order is on GitHub. Each step reads what an earlier press did and adds the rest, so a press goes on
// where GitHub, or the time of one request, stopped the last one.
func (s *Server) startInProject(ctx context.Context, st *planStart) (handoffStartResponse, *startRefusal) {
	if s.ProjectStarts == nil {
		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "Starting a plan in a project is not configured on this broker.")
	}
	stop, until := s.handoffNow().Add(st.work), s.handoffNow().Add(startWork)
	filedAny := false
	hadUmbrella := st.draft.Project != nil
	if no := s.fileUmbrella(ctx, st); no != nil {
		return handoffStartResponse{}, no
	}
	if !hadUmbrella && st.draft.Project != nil {
		filedAny = true
	}
	for _, is := range st.toFile {
		if s.handoffNow().After(stop) {
			return st.answer("", true), nil
		}
		wasFiled := st.filed[is.Index] > 0
		if no := s.fileToStart(ctx, st, is.Index, StartIssueRequest{Repository: st.plan.Home(is), Title: is.Title, Body: is.Body, Labels: planLabels(is)}); no != nil {
			return handoffStartResponse{}, no
		}
		if !wasFiled && st.filed[is.Index] > 0 {
			filedAny = true
		}
	}
	// One that the developer's own gh filed is linked with the rest and not started: a number that a caller names
	// says nothing of the issue's text. Nor is one that is someone else's to start (PJ13).
	begin := slices.DeleteFunc(slices.Clone(st.toFile), func(is intake.Issue) bool { return !st.toStart[is.Index] || !st.mayStart(is) })
	if len(begin) == 0 && !filedAny {
		return st.answer(projectLinked, false), nil
	}
	if s.handoffNow().After(stop) {
		return st.answer("", true), nil
	}
	if no, more := s.linkFiled(ctx, st, until); no != nil || more {
		return st.answer("", more), no
	}
	if len(begin) == 0 {
		return st.answer(projectLinked, false), nil
	}
	if no := s.startFiled(ctx, st, begin); no != nil {
		return handoffStartResponse{}, no
	}
	return st.answer(projectLinked, false), nil
}

// fileUmbrella files the umbrella issue of the project that the plan makes, with the label by which the factory
// knows a project.
func (s *Server) fileUmbrella(ctx context.Context, st *planStart) *startRefusal {
	if st.draft.Project != nil {
		return nil
	}
	label, err := s.makesProjects(ctx, st.by)
	if err != nil {
		return &startRefusal{err: err}
	}
	d, err := s.checkDraftWith(ctx, st.plan.NewProject.Title, st.plan.NewProject.Body, sanitize.CheckProject)
	if err != nil {
		return &startRefusal{err: err}
	}
	if no := s.fileToStart(ctx, st, store.UmbrellaSlice, StartIssueRequest{Repository: st.plan.Repository, Title: d.Title, Body: d.Body, Labels: []string{label}}); no != nil {
		return no
	}
	st.draft.Project = madeProject(st.plan, st.filed[store.UmbrellaSlice])
	return nil
}

// fileToStart files one slice of a plan in a project, and records that its start is still to come. The umbrella
// issue never starts.
func (s *Server) fileToStart(ctx context.Context, st *planStart, n int, req StartIssueRequest) *startRefusal {
	if st.filed[n] > 0 {
		return nil
	}
	since, filed, no := s.claimSlice(ctx, st, n)
	switch {
	case no != nil:
		return no
	case filed > 0: // since this press read the plan
		return startRefused(http.StatusConflict, startRunning, planRunning)
	}
	umbrella := n == store.UmbrellaSlice
	issue, _, err := s.takeIssue(ctx, st, req, since)
	if err != nil {
		s.log().Warn("handoff start failed", "handoff", logSafe(st.id), "repository", logSafe(req.Repository), "slice", n, errAttr(err))
		s.releaseSlice(ctx, st.id, n)
		if umbrella {
			return startRefused(http.StatusServiceUnavailable, startFailed, "GitHub did not take the project's umbrella issue, so nothing is filed. Start again.")
		}
		return startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
	}
	if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, store.FiledSlice{Slice: n, Issue: issue.Number, ToStart: !umbrella}, s.handoffNow()); err != nil {
		s.log().Error("handoff slice not recorded", "handoff", logSafe(st.id), "repository", logSafe(req.Repository), "slice", n, "issue", issue.Number, errAttr(err))
		s.releaseSlice(ctx, st.id, n)
		return startRefused(http.StatusServiceUnavailable, startUnrecorded, "The issue was filed at "+issue.URL+
			", but Maku could not note it. Start again: it is not filed twice.")
	}
	st.filed[n], st.toStart[n] = issue.Number, !umbrella
	return nil
}

// linkFiled puts the plan's issues under the project's umbrella issue and marks what each one waits for. more:
// until came first.
func (s *Server) linkFiled(ctx context.Context, st *planStart, until time.Time) (no *startRefusal, more bool) {
	links := make([]IssueLinks, len(st.toFile))
	for i, is := range st.toFile {
		links[i].IssueRef = st.ref(is.Index)
		for _, dep := range is.DependsOn {
			links[i].BlockedBy = append(links[i].BlockedBy, st.ref(dep))
		}
	}
	lctx, cancel := context.WithTimeout(ctx, until.Sub(s.handoffNow()))
	defer cancel()
	umbrella := st.umbrella()
	err := s.IssueStarter.LinkIssues(lctx, umbrella, links)
	switch {
	case err == nil:
		return nil, false
	case lctx.Err() != nil && ctx.Err() == nil:
		return nil, true
	}
	s.log().Warn("handoff links failed", "handoff", logSafe(st.id), "repository", logSafe(umbrella.Repository), "issue", umbrella.Number, errAttr(err))
	return startRefused(http.StatusServiceUnavailable, startFailed, "Every issue is filed. GitHub did not take a link between them. Start again to link and start them."), false
}

// notStarted says why the factory started none of a plan's issues, by its refusal.
var notStarted = map[string]string{
	"may_not_start":               "you may not start tasks in one of these repositories.",
	"meter_unpriced":              "this factory has no model prices any more. Whoever runs Maku sets them.",
	"private_code_unacknowledged": "one of these repositories is private, and whoever runs Maku has not allowed private code there.",
	"project_changed":             "GitHub does not list every one of them under the project yet. Start again in a moment.",
	"project_closed":              "the project's umbrella issue is closed. Reopen it on GitHub, then start again.",
	"project_full":                "the project has no room for more.",
	"project_paused":              "someone paused the project. Resume it on its page, then start again.",
	"projects_full":               "this factory follows 20 open projects at most, and has them. Close one, then start again.",
}

// startFiled has the factory start the issues begin, for the most that they may cost together. Their text must be
// what the person approved: one that someone changed since it was filed stops the Start.
func (s *Server) startFiled(ctx context.Context, st *planStart, begin []intake.Issue) *startRefusal {
	const nothing = "Every issue is filed and linked, and nothing is started: "
	umbrella := st.umbrella()
	start := runrequest.PlanStart{Umbrella: projectwire.StartIssue{Repository: umbrella.Repository, Issue: umbrella.Number}}
	indexes, refs := make([]int, len(begin)), make([]IssueRef, len(begin))
	for i, is := range begin {
		indexes[i], refs[i] = is.Index, st.ref(is.Index)
		start.Issues = append(start.Issues, projectwire.StartIssue{Repository: refs[i].Repository, Issue: refs[i].Number})
		start.AmountMicroUSD += config.MicroUSD(is.CeilingUSD)
	}
	failed := func(err error, what string) *startRefusal {
		s.log().Warn("handoff start failed", "handoff", logSafe(st.id), "repository", logSafe(umbrella.Repository), "issue", umbrella.Number, errAttr(err))
		return startRefused(http.StatusServiceUnavailable, startFailed, nothing+what+". Start again.")
	}
	switch changed, ok, err := s.IssueStarter.EditedIssue(ctx, refs); {
	case err != nil:
		return failed(err, "GitHub did not answer")
	case ok:
		name := handoffFiled{Repository: begin[slices.Index(refs, changed)].Repository, Issue: changed.Number}.ref()
		return startRefused(http.StatusConflict, editedIssue, nothing+name+
			" was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page.")
	}
	id, err := s.ProjectStarts.StartPlan(ctx, st.by.AccessToken, start)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused) && notStarted[refused.Reason] != "":
		return startRefused(refused.Status, refused.Reason, nothing+notStarted[refused.Reason])
	case refused.Reason != "":
		return failed(err, "the factory refused it ("+refused.Reason+")")
	case err != nil:
		return failed(err, "the factory did not answer")
	}
	st.draft.Project.ID = id
	if err := s.HandoffStarts.RecordSlicesStarted(ctx, st.id, indexes); err != nil { // they are started: a press that asks again adds nothing
		s.log().Warn("handoff start not noted", "handoff", logSafe(st.id), errAttr(err))
	}
	return nil
}

// mayStart reports whether the person may start is, as the plan that they approved says.
func (st *planStart) mayStart(is intake.Issue) bool {
	return slices.ContainsFunc(st.draft.Approval.Repositories, func(r projectwire.PlanRepository) bool {
		return r.CanStart && strings.EqualFold(r.Repository, st.plan.Home(is))
	})
}

// ref is the issue that slice n is filed as.
func (st *planStart) ref(n int) IssueRef {
	return IssueRef{Repository: st.plan.Home(planIssue(st.plan, n)), Number: st.filed[n]}
}

// umbrella is the umbrella issue of the project that the plan's issues go into.
func (st *planStart) umbrella() IssueRef {
	return IssueRef{Repository: st.draft.Project.Repository, Number: st.draft.Project.Issue}
}

// answer is a press's answer: the issues filed so far.
func (st *planStart) answer(link string, more bool) handoffStartResponse {
	resp := handoffStartResponse{Repository: st.draft.Repository, Labels: []string{}, Viewer: st.login, Link: link, Project: st.draft.Project, More: more}
	for _, is := range st.toFile {
		if st.filed[is.Index] == 0 {
			continue
		}
		ref := st.ref(is.Index)
		resp.Issues = append(resp.Issues, handoffStartIssue{Index: is.Index, Repository: is.Repository, Issue: ref.Number,
			URL: issueURL(ref.Repository, ref.Number), Labels: planLabels(is), Link: link})
	}
	if len(resp.Issues) > 0 {
		first := resp.Issues[0]
		resp.Issue, resp.URL, resp.Labels = first.Issue, first.URL, first.Labels
	}
	if more {
		done, all := len(resp.Issues), len(st.toFile)
		if makesProject(st.plan) { // its umbrella issue is the first to be filed
			done, all = done+1, all+1
		}
		resp.Text = fmt.Sprintf("%d of %d filed", done, all)
		if done == all {
			resp.Text += ". Linking them."
		}
	}
	return resp
}
