// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
)

// ProjectMemberRoute shows one filed issue under a project's umbrella issue, as a GitHub
// sub-issue (Projects, phase 3). The broker calls it with the person's own token after their
// handoff's issue is filed, by their gh or by the broker's App: the factory files nothing here.
// It is a 404 while projects.label is unset, whatever Project objects are left in the cluster.
const ProjectMemberRoute = "POST /v1/projects/{project}/members"

// ProjectMemberRequest names the umbrella as the broker read it and the issue to put under it.
// The umbrella is checked against the Project object, which is the truth.
type ProjectMemberRequest struct {
	UmbrellaRepository string `json:"umbrellaRepository"`
	UmbrellaIssue      int    `json:"umbrellaIssue"`
	Repository         string `json:"repository"`
	Issue              int    `json:"issue"`
}

// ProjectMemberResult is the route's one success.
type ProjectMemberResult struct {
	Result string `json:"result"`
}

// ProjectMemberLinked is ProjectMemberResult's result: the issue is a sub-issue of the umbrella.
const ProjectMemberLinked = "linked"

// SubIssueForge is what the route asks of one repository's forge: the member's numeric id on the
// member's repository, and the link on the umbrella's. *forge.GitHub implements it.
type SubIssueForge interface {
	IssueID(ctx context.Context, number int) (int64, error)
	AddSubIssue(ctx context.Context, parent int, childID int64) error
}

// reasonProjectUnknown is one answer for a project that does not exist and for one whose
// umbrella the caller cannot read, so neither tells that a project exists.
const reasonProjectUnknown = "project_unknown"

// projectLinkWait bounds the two GitHub calls of one link. They outlive the request: a broker
// that gave up must not leave a member half linked.
const projectLinkWait = 30 * time.Second

var projectRepository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// linkProjectMember links in.Repository#in.Issue under the project's umbrella. The caller is a
// human who writes the umbrella's repository and the member's, checked here again: the broker
// asserts nothing. Reading the umbrella's repository is what shows the project, and a caller
// without it gets the answer of a project that does not exist; writing it is what adds to the
// project, since GitHub asks for triage on the parent's repository and write is the nearest
// level the check knows at or above it. The App never links for a person who could not. The Project is read live by id; it must be open, be the umbrella the
// broker named, and share its owner with the member (projectwire.SameOwner).
func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	var in ProjectMemberRequest
	p, ok := s.humanAct(w, r, &in)
	if !ok {
		return
	}
	id := r.PathValue("project")
	if !envelope.ValidID(id) || !projectRepository.MatchString(in.UmbrellaRepository) ||
		!projectRepository.MatchString(in.Repository) || in.UmbrellaIssue <= 0 || in.Issue <= 0 {
		refuse(w, http.StatusBadRequest, "bad_member")
		return
	}
	ctx := r.Context()
	project, ok := s.visibleProject(ctx, w, p, id)
	if !ok {
		return
	}
	switch {
	case !strings.EqualFold(project.Spec.Repository, in.UmbrellaRepository) || int(project.Spec.Issue) != in.UmbrellaIssue:
		refuse(w, http.StatusConflict, "project_mismatch")
		return
	case project.Status.State != factoryv1.ProjectOpen:
		refuse(w, http.StatusConflict, "project_closed")
		return
	case !projectwire.SameOwner(project.Spec.Repository, in.Repository):
		refuse(w, http.StatusForbidden, "project_other_owner")
		return
	case cfg.RepositoryFor(in.Repository) == nil:
		refuse(w, http.StatusForbidden, "repository_not_allowed")
		return
	case s.Owned == nil || !s.Owned(in.Repository): // v2 D7: another factory's, or nobody's
		refuse(w, http.StatusForbidden, "repository_not_owned")
		return
	}
	// Adding to the project: write on the umbrella's repository, then on the member's, each for
	// the caller's own login on that repository's connection.
	for _, check := range []struct{ repository, refusal string }{
		{project.Spec.Repository, "project_read_only"},
		{in.Repository, "no_write"},
	} {
		login, code, reason := s.linkedLogin(ctx, p, check.repository)
		if reason != "" {
			refuse(w, code, reason)
			return
		}
		writes, err := s.actLoginWrites(ctx, check.repository, login)
		if err != nil {
			s.failAct(ctx, w, p.ID, "access_unverified", err)
			return
		}
		if !writes {
			refuse(w, http.StatusForbidden, check.refusal)
			return
		}
	}
	var umbrella, member SubIssueForge
	if s.ProjectForges != nil {
		umbrella, member = s.ProjectForges(project.Spec.Repository), s.ProjectForges(in.Repository)
	}
	if umbrella == nil || member == nil {
		refuse(w, http.StatusServiceUnavailable, "forge_unavailable")
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), projectLinkWait)
	defer cancel()
	// Ids and a step only: never the issue's title or body.
	failed := func(step string, err error) {
		s.log().WarnContext(ctx, "project link failed", "project", id, "repository", in.Repository,
			"issue", in.Issue, "step", step, "error", err)
		refuse(w, http.StatusBadGateway, "link_failed")
	}
	memberID, err := member.IssueID(fctx, in.Issue)
	if err != nil {
		failed("issue_id", err)
		return
	}
	if err := umbrella.AddSubIssue(fctx, int(project.Spec.Issue), memberID); err != nil {
		failed("add_sub_issue", err)
		return
	}
	s.log().InfoContext(ctx, "project member linked", "project", id, "repository", in.Repository, "issue", in.Issue)
	reply(w, http.StatusOK, ProjectMemberResult{Result: ProjectMemberLinked})
}

// visibleProject is the project id, read live, for someone who may read its umbrella's repository. Anyone else gets
// the answer of a project that does not exist, before anything about it is told; a check that could not run hides it
// too.
func (s *Server) visibleProject(ctx context.Context, w http.ResponseWriter, p authn.Principal, id string) (*factoryv1.Project, bool) {
	var pr factoryv1.Project
	switch err := s.Rooms.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &pr); {
	case apierrors.IsNotFound(err):
	case err != nil:
		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
		return nil, false
	default:
		if reads, err := s.reads(ctx, p, pr.Spec.Repository); err == nil && reads {
			return &pr, true
		}
	}
	refuse(w, http.StatusNotFound, reasonProjectUnknown)
	return nil, false
}
