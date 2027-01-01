// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
)

// ProjectMember is one filed issue to show under a project's umbrella issue: the project's id,
// the umbrella as the broker read it, and the issue.
type ProjectMember struct {
	Project            string
	UmbrellaRepository string
	UmbrellaIssue      int
	Repository         string
	Issue              int
}

// LinkProjectMember is POST /v1/projects/{project}/members with the caller's own token: the
// factory checks the caller and the project again, then links the issue under the umbrella as a
// GitHub sub-issue. Any answer but "linked" is an error; a refusal is an ErrRefused whose reason
// is one of the route's codes, or "refused".
func (f Factory) LinkProjectMember(ctx context.Context, accessToken string, m ProjectMember) error {
	if accessToken == "" { // never an unauthenticated or asserted request (C4)
		return ErrForbidden
	}
	if !envelope.ValidID(m.Project) {
		return fmt.Errorf("runrequest: %q is no project id", m.Project)
	}
	body, err := json.Marshal(struct {
		UmbrellaRepository string `json:"umbrellaRepository"`
		UmbrellaIssue      int    `json:"umbrellaIssue"`
		Repository         string `json:"repository"`
		Issue              int    `json:"issue"`
	}{m.UmbrellaRepository, m.UmbrellaIssue, m.Repository, m.Issue})
	if err != nil {
		return fmt.Errorf("runrequest: %w", err)
	}
	var out struct {
		Result string `json:"result"`
	}
	if err := f.call(ctx, http.MethodPost, accessToken, "/v1/projects/"+m.Project+"/members", bytes.NewReader(body), &out); err != nil {
		return err
	}
	if out.Result != "linked" {
		return ErrRefused{Status: http.StatusOK, Reason: "refused"}
	}
	return nil
}

// ProjectStart is a project's Start as the person saw it: its issues, and the most they may cost together.
type ProjectStart struct {
	Issues         []projectwire.StartIssue `json:"issues"`
	AmountMicroUSD int64                    `json:"amountMicroUSD"`
}

// PlanStart is the Start of a plan's issues, by the umbrella issue of the project they are in: the factory may not know
// that project yet.
type PlanStart struct {
	Umbrella projectwire.StartIssue `json:"umbrella"`
	ProjectStart
}

// ProjectAdd adds to a project's amount, on top of the amount that the person saw approved.
type ProjectAdd struct {
	AmountMicroUSD   int64 `json:"amountMicroUSD"`
	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
}

// ActOnProject is POST /v1/projects/{project}/{act} with the caller's own token: act is start with a ProjectStart,
// add with a ProjectAdd, or pause, resume or stop with an empty struct. nil means that the project is as asked, by
// this call or by one before it; a refusal is an ErrRefused.
func (f Factory) ActOnProject(ctx context.Context, accessToken, project, act string, body any) error {
	if !envelope.ValidID(project) {
		return fmt.Errorf("runrequest: %q is no project id", project)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("runrequest: %w", err)
	}
	return f.call(ctx, http.MethodPost, accessToken, "/v1/projects/"+project+"/"+act, bytes.NewReader(raw), nil)
}

// StartPlan is POST /v1/projects with the caller's own token: the factory reads the umbrella issue, records the Start
// on its project and answers that project's id. The same Start sent again adds nothing and has the same answer; a
// refusal is an ErrRefused.
func (f Factory) StartPlan(ctx context.Context, accessToken string, start PlanStart) (project string, err error) {
	raw, err := json.Marshal(start)
	if err != nil {
		return "", fmt.Errorf("runrequest: %w", err)
	}
	var out struct {
		Project string `json:"project"`
	}
	if err := f.call(ctx, http.MethodPost, accessToken, "/v1/projects", bytes.NewReader(raw), &out); err != nil {
		return "", err
	}
	if !envelope.ValidID(out.Project) {
		return "", fmt.Errorf("runrequest: the factory answers %q, no project id", out.Project)
	}
	return out.Project, nil
}
