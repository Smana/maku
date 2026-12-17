// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/envelope"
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
