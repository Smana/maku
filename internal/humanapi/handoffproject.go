// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/runrequest"
)

// ProjectLinker shows a filed issue under a project's umbrella issue: the factory's link route,
// called with the person's own token. runrequest.Factory implements it.
type ProjectLinker interface {
	LinkProjectMember(ctx context.Context, accessToken string, m runrequest.ProjectMember) error
}

// handoffProject is the project a handoff files into, as its results name it: enough to find the
// umbrella issue and to link an issue under it by hand. Title is GitHub's text: it is data in a
// structured result and never part of a tool's text.
type handoffProject struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Repository string `json:"repository"`
	Issue      int    `json:"issue"`
}

// The refusals of a handoff's project. errProjectUnknown is one answer, word for word, for a
// project that does not exist, one the caller may not see, one whose access check could not run,
// a sponsored caller and a broker with the Projects view off: none tells that a project exists.
const (
	errProjectUnknown     = toolError("project_unknown: there is no such project, or you may not see it; maku projects lists the ones you may")
	errProjectClosed      = toolError("project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project")
	errProjectPaused      = toolError("project_paused: someone paused this project: resume it on its page, then try again")
	errProjectOtherOwner  = toolError("project_other_owner: a project's issues share its umbrella's GitHub owner; hand off without project, or name a project of that owner")
	errProjectUnavailable = toolError("project_unavailable: projects cannot be read or linked right now; try again, or hand off without project")
	errProjectsOff        = toolError("projects_off: Maku makes no project here: projects are off, or a plan files one issue only")
	errMeterUnpriced      = toolError("meter_unpriced: a project starts within an amount, and this factory has no model prices to count one with: ask whoever runs Maku to set them, or hand off the issues of one repository at a time without newProject")
)

// errUpdateMaku refuses an older client a plan that makes a project or spans repositories: it files with the
// developer's own gh, and knows one repository. page is where the plan starts without it.
func errUpdateMaku(page string) toolError {
	return toolError("update_maku: this plan makes a project or spans repositories, and this maku is too old to start it: update maku, or start it on " + page)
}

// errProjectReadOnly refuses a caller who sees the project and may not add to it: adding changes
// the umbrella issue, for which GitHub asks triage on its repository, and write is the nearest
// level the check knows at or above it. It names the umbrella's repository, which the caller
// reads already; a caller who cannot read it never gets this far (errProjectUnknown).
func errProjectReadOnly(repository string) toolError {
	return toolError("project_read_only: you can see this project but cannot add to it: you need write access to " + repository)
}

// handoffProjectStatus is the HTTP status of a project refusal on the handoff routes, by its
// code, 0 for any other refusal.
func handoffProjectStatus(e toolError) int {
	code, _, _ := strings.Cut(string(e), ":")
	switch code {
	case "project_unknown":
		return http.StatusNotFound
	case "project_closed", "project_paused", "projects_off", "update_maku":
		return http.StatusConflict
	case "project_other_owner":
		return http.StatusBadRequest
	case "project_read_only":
		return http.StatusForbidden
	case "project_unavailable", "meter_unpriced":
		return http.StatusServiceUnavailable
	}
	return 0
}

// handoffProjectID is the id of the project a caller spelled: its id as it is, or the project
// whose umbrella issue the reference or the URL names. It decides nothing about visibility:
// handoffProjectFor does, on the id.
func (s *Server) handoffProjectID(ctx context.Context, p authn.Principal, spelled string) (string, error) {
	sel, err := projectwire.ParseSelector(spelled)
	if err != nil {
		return "", toolError("invalid_arguments: project is a project's id, owner/name#N or its umbrella issue's URL")
	}
	if p.Sponsored || s.Projects == nil {
		return "", errProjectUnknown
	}
	if sel.ID != "" {
		return sel.ID, nil
	}
	all, err := s.projects(ctx)
	if err != nil {
		return "", errProjectUnavailable
	}
	for i := range all {
		if sel.Matches(all[i].Name, all[i].Spec.Repository, int(all[i].Spec.Issue)) {
			return all[i].Name, nil
		}
	}
	return "", errProjectUnknown
}

// makesProjects is whether a handoff of p may make a project: the factory mirrors umbrella issues
// (projects.label), the broker reads what it mirrors, and a plan is filed whole. It returns the
// factory's projects label when allowed.
func (s *Server) makesProjects(ctx context.Context, p authn.Principal) (string, error) {
	switch {
	case p.Sponsored, s.Projects == nil, s.FactoryInstall == nil, !s.wholePlans():
		return "", errProjectsOff
	case s.ProjectLinks == nil, p.AccessToken == "":
		return "", errProjectUnavailable
	}
	info, ok := s.factoryInstallInfo(ctx, p.AccessToken)
	switch {
	case !ok:
		return "", errProjectUnavailable
	case info.ProjectsLabel == "":
		return "", errProjectsOff
	}
	return info.ProjectsLabel, nil
}

// handoffProjectFor is project id as a handoff of p may file into it, nil for no id. It must be
// an open project p may see and whose umbrella repository p writes on GitHub (writesRepository:
// no admin shortcut, so an admin without that write is refused as anyone is), in the GitHub
// owner of repository when the plan has one (projectwire.SameOwner), and the broker must be
// able to ask the factory for the link as p: a caller with no token of their own (human.mode
// local) files into no project. Seeing comes first: a project p may not see is unknown, whatever
// p writes. The project is read live, never from the list's memo.
func (s *Server) handoffProjectFor(ctx context.Context, p authn.Principal, id, repository string) (*handoffProject, error) {
	if id == "" {
		return nil, nil
	}
	if p.Sponsored || s.Projects == nil {
		return nil, errProjectUnknown
	}
	if s.ProjectLinks == nil || p.AccessToken == "" {
		return nil, errProjectUnavailable
	}
	view, _, err := s.projectFor(ctx, id, p)
	switch {
	case errors.Is(err, errProjectsUnavailable):
		return nil, errProjectUnavailable
	case err != nil: // none, invisible, or a check that could not run: one answer
		return nil, errProjectUnknown
	case view.State != factoryv1.ProjectOpen:
		return nil, errProjectClosed
	case view.Paused != nil:
		return nil, errProjectPaused
	}
	adds, err := s.writesRepository(ctx, view.Repository, p)
	switch {
	case err != nil: // the check could not run: transient, and the project is one p sees
		return nil, errProjectUnavailable
	case !adds:
		return nil, errProjectReadOnly(view.Repository)
	case repository != "" && !projectwire.SameOwner(view.Repository, repository):
		return nil, errProjectOtherOwner
	}
	return &handoffProject{ID: view.ID, Title: view.Title, URL: view.URL, Repository: view.Repository, Issue: view.Issue}, nil
}

// handoffWithProject names the project in handoff's answer, once the plan and so its repository
// exist: the stored project is resolved again against it, so a plan that landed in another owner
// is refused here as it will be at every later check. A handoff that names no project is
// returned as it is. The line added to the text carries ids only. A plan that is ready, and that is
// started as a project is, is answered by step (planAnswer).
func (s *Server) handoffWithProject(ctx context.Context, p authn.Principal, a handoffArgs, out any) (any, error) {
	if a.ID == "" && a.Project == "" && a.NewProject == nil {
		return out, nil
	}
	var (
		res     handoffResult
		vr      viewResult
		br      blockResult
		isBlock bool
	)
	switch v := out.(type) {
	case viewResult:
		r, ok := v.data.(handoffResult)
		if !ok || r.ID == "" {
			return out, nil
		}
		vr, res = v, r
	case blockResult:
		r, ok := v.data.(handoffResult)
		if !ok || r.ID == "" {
			return out, nil
		}
		br, res, isBlock = v, r, true
	default:
		return out, nil
	}
	surface := intake.SurfaceSession
	if p.Sponsored {
		surface = intake.SurfaceSlack
	}
	_, stored, plan, err := s.readHandoff(ctx, p, res.ID, a.OnBehalfOf, false, surface)
	if err != nil {
		return nil, err
	}
	if stored.Project == "" && !makesProject(plan) {
		return out, nil
	}
	if res.Ready {
		if _, draft, err := s.handoffCheckFor(ctx, p, res.ID, handoffChange{}, a.OnBehalfOf); err != nil {
			return nil, err
		} else if draft.Approval != nil {
			return s.planAnswer(res, draft)
		}
	}
	if stored.Project == "" {
		return out, nil
	}
	project, err := s.handoffProjectFor(ctx, p, stored.Project, plan.Repository)
	if err != nil {
		return nil, err
	}
	line := "\nProject: " + project.Repository + "#" + strconv.Itoa(project.Issue) + " (" + project.ID + "). Each issue is linked under it when it is filed."
	res.Project = project
	res.Text += line
	if isBlock {
		br.block += line
		br.data = res
		return br, nil
	}
	vr.text, vr.data = vr.text+line, res
	return vr, nil
}

// A filed issue's link under its handoff's project, in every result that lists the issue.
const (
	projectLinked     = "linked"
	projectLinkFailed = "project_link_failed"
)

// linkToProject asks the factory to show repository#issue under project's umbrella, as p: ""
// for no project, projectLinked, or projectLinkFailed. The issue stays filed either way. The
// log carries ids and the factory's reason code only.
func (s *Server) linkToProject(ctx context.Context, p authn.Principal, project *handoffProject, repository string, issue int) string {
	if project == nil {
		return ""
	}
	reason := "not_configured"
	if s.ProjectLinks != nil && issue > 0 {
		err := s.ProjectLinks.LinkProjectMember(ctx, p.AccessToken, runrequest.ProjectMember{Project: project.ID,
			UmbrellaRepository: project.Repository, UmbrellaIssue: project.Issue, Repository: repository, Issue: issue})
		if err == nil {
			return projectLinked
		}
		reason = "unreachable"
		var ref runrequest.ErrRefused
		if errors.As(err, &ref) {
			reason = ref.Reason
		}
	}
	s.log().Warn("project link failed", "project", project.ID, "repository", repository, "issue", issue, "reason", reason)
	return projectLinkFailed
}

// maxHandoffLinks bounds one handoff_link call: a plan has at most five issues.
const maxHandoffLinks = 5

type handoffLinkArgs struct {
	ID     string `json:"id"`
	Issues []int  `json:"issues"`
}

// handoffLinkIssue is one issue's link under the project: linked or project_link_failed.
type handoffLinkIssue struct {
	Issue int    `json:"issue"`
	Link  string `json:"link"`
}

// handoffLinks is handoff_link's answer: the handoff's project, the plan's repository, and each
// issue's link in the order asked.
type handoffLinks struct {
	Project    *handoffProject    `json:"project"`
	Repository string             `json:"repository"`
	Issues     []handoffLinkIssue `json:"issues"`
}

var errHandoffLinkArgs = toolError("invalid_arguments: handoff_link takes {id, issues}: the handoff's id and 1 to 5 distinct issue numbers")

// handoffLink shows issues, filed on the plan's repository by the developer's own gh, under the
// project stored with their handoff. The caller names issue numbers only: the project is the
// stored one, resolved again here, and the repository is the stored plan's. The factory checks
// the caller once more before it links.
func (s *Server) handoffLink(ctx context.Context, p authn.Principal, a handoffLinkArgs) (handoffLinks, error) {
	id := strings.TrimSpace(a.ID)
	if id == "" || len(id) > 128 || len(a.Issues) == 0 || len(a.Issues) > maxHandoffLinks {
		return handoffLinks{}, errHandoffLinkArgs
	}
	for i, n := range a.Issues {
		if n <= 0 || slices.Contains(a.Issues[:i], n) {
			return handoffLinks{}, errHandoffLinkArgs
		}
	}
	if s.Handoffs == nil {
		return handoffLinks{}, errors.New("humanapi: no handoff store wired")
	}
	_, stored, plan, err := s.readHandoff(ctx, p, id, "", false, intake.SurfaceSession)
	if err != nil {
		return handoffLinks{}, err
	}
	if stored.Project == "" {
		return handoffLinks{}, toolError("invalid_arguments: this handoff names no project")
	}
	project, err := s.handoffProjectFor(ctx, p, stored.Project, plan.Repository)
	if err != nil {
		return handoffLinks{}, err
	}
	out := handoffLinks{Project: project, Repository: plan.Repository, Issues: make([]handoffLinkIssue, 0, len(a.Issues))}
	for _, n := range a.Issues {
		out.Issues = append(out.Issues, handoffLinkIssue{Issue: n, Link: s.linkToProject(ctx, p, project, plan.Repository, n)})
	}
	return out, nil
}

// handoffLinkTool is handoff_link on /mcp: maku mcp's own, called after its start filed with gh,
// and never listed. Its text is one line per issue, of numbers and the two link words.
func (s *Server) handoffLinkTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a handoffLinkArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, errHandoffLinkArgs
	}
	out, err := s.handoffLink(ctx, p, a)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(out.Issues))
	for _, is := range out.Issues {
		lines = append(lines, "#"+strconv.Itoa(is.Issue)+": "+is.Link)
	}
	return viewResult{text: strings.Join(lines, "\n"), data: out}, nil
}

// handoffLinksRoute is POST /api/handoffs/{id}/links: handoff_link for the terminal's maku start.
func (s *Server) handoffLinksRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok {
		return
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		writeHandoffRefusal(w, http.StatusTooManyRequests, rejectRateLimited, "rate_limited: 10 requests a second, burst 20")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", string(errHandoffLinkArgs))
		return
	}
	var in struct {
		Issues []int `json:"issues"`
	}
	if mcpwire.DecodeArgs(raw, &in) != nil {
		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", string(errHandoffLinkArgs))
		return
	}
	ctx, cancel := mcpContext(r)
	defer cancel()
	out, err := s.handoffLink(ctx, p, handoffLinkArgs{ID: r.PathValue("id"), Issues: in.Issues})
	if err != nil {
		s.writeHandoffError(w, err)
		return
	}
	writeJSON(w, out)
}
